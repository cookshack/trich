package opencodehttp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	ocmodel "trich/internal/ocmodel"
)

var (
	redactAuthSchemeRe = regexp.MustCompile(`(?i)\b(basic|bearer)\s+[A-Za-z0-9._~+/\-=]+`)
	redactURLUserRe    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)[^/\s@]+@`)
)

// httpOpenCodeAdapter is the live opencode v2 HTTP/SSE client path. It uses
// only the Go standard library and mirrors the v2 shapes consumed by
// ext/code/event.mjs:
//   - GET    <base>/api/event                              (SSE stream of v2 events)
//   - GET    <base>/api/session                            (workspace session discovery)
//   - GET    <base>/api/session/<id>[/message|permission|form]
//   - POST   <base>/api/session/<id>/prompt                (delivery:"steer" for steer)
//   - POST   <base>/api/session/<id>/interrupt
//   - POST   <base>/api/session/<sid>/permission/<req>/reply (decision: once|always|reject)
//   - POST   <base>/api/session/<sid>/form/<fid>/reply     (answer: {...})
//   - DELETE <base>/api/session/<sid>/form/<fid>           (cancel)
//
// --opencode-token-env names an environment variable holding an HTTP
// Authorization header value ("Basic ..." or "Bearer ..."), or a raw
// user:password pair (encoded as Basic) or bare bearer token. The value is
// read from the environment only and is never logged, stored in snapshots, or
// written to restore files. Real-container validation is exercised by
// m4/real-smoke.mjs; mock-server coverage lives in
// logic-go/restore-check.mjs and m4/check.mjs.
type httpOpenCodeAdapter struct {
	name             string
	baseURL          string
	authHeader       string
	workRoot         string
	restoreSessions  []string
	reattachDelay    time.Duration
	diagMu           sync.Mutex
	diag             openCodeAdapterDiagnostics
	client           *http.Client
	streamClient     *http.Client
	ctx              context.Context
	cancel           context.CancelFunc
	callsMu          sync.Mutex
	calls            int
	stopCh           chan struct{}
	stopOnce         sync.Once
	emitMu           sync.Mutex
	emit             func(ocmodel.OpenCodeEvent)
	reattachMu       sync.Mutex
	reattachSettle   func(ocmodel.OpenCodeEvent)
	reattachProgress func()
	degradedPending  map[string]bool
	kindMu           sync.Mutex
	questionIDs      map[string]bool
	questionKeys     map[string][]string
	redactTerms      []string
	modelLimitsMu    sync.Mutex
	modelLimitsDone  bool
	modelLimitsBusy  bool
}

type openCodeAdapterDiagnostics struct {
	State           string
	LastError       string
	SSEState        string
	SSEReconnects   int
	discoveryFailed bool
	sseFailed       bool
}

func collectRedactionTerms(raw, authHeader string, u *url.URL, extras ...string) []string {
	var terms []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		terms = append(terms, s)
	}
	for _, extra := range extras {
		extra = strings.TrimSpace(extra)
		if len(extra) > 1 {
			add(extra)
		}
	}
	raw = strings.TrimSpace(raw)
	if raw != "" {
		add(raw)
		low := strings.ToLower(raw)
		switch {
		case strings.HasPrefix(low, "basic "):
			b64 := strings.TrimSpace(raw[len("basic "):])
			add(b64)
			if dec, err := base64.StdEncoding.DecodeString(b64); err == nil {
				decoded := string(dec)
				add(decoded)
				if i := strings.IndexByte(decoded, ':'); i >= 0 {
					add(decoded[i+1:])
				}
			}
		case strings.HasPrefix(low, "bearer "):
			add(strings.TrimSpace(raw[len("bearer "):]))
		default:
			if i := strings.IndexByte(raw, ':'); i >= 0 {
				add(raw[i+1:])
				add(base64.StdEncoding.EncodeToString([]byte(raw)))
			}
		}
	}
	if authHeader != "" {
		add(authHeader)
		low := strings.ToLower(authHeader)
		if strings.HasPrefix(low, "basic ") {
			b64 := strings.TrimSpace(authHeader[len("basic "):])
			add(b64)
			if dec, err := base64.StdEncoding.DecodeString(b64); err == nil {
				decoded := string(dec)
				add(decoded)
				if i := strings.IndexByte(decoded, ':'); i >= 0 {
					add(decoded[i+1:])
				}
			}
		} else if strings.HasPrefix(low, "bearer ") {
			add(strings.TrimSpace(authHeader[len("bearer "):]))
		}
	}
	if u != nil {
		add(u.String())
		if u.User != nil {
			add(u.User.String())
			add(u.User.Username())
			if pw, ok := u.User.Password(); ok {
				add(pw)
			}
		}
		if u.RawQuery != "" {
			add(u.RawQuery)
			for key, vals := range u.Query() {
				add(key)
				for _, v := range vals {
					add(v)
				}
			}
		}
		if u.Fragment != "" {
			add(u.Fragment)
		}
	}
	sort.SliceStable(terms, func(i, j int) bool {
		return len(terms[i]) > len(terms[j])
	})
	return terms
}

// AddRedactionTerms adds extra terms (container URL/password) to redact from
// diagnostics and errors, keeping longest-match order.
func (a *httpOpenCodeAdapter) AddRedactionTerms(extra []string) {
	for _, term := range extra {
		if term == "" {
			continue
		}
		found := false
		for _, existing := range a.redactTerms {
			if existing == term {
				found = true
				break
			}
		}
		if found == false {
			a.redactTerms = append(a.redactTerms, term)
		}
	}
	sort.SliceStable(a.redactTerms, func(i, j int) bool {
		return len(a.redactTerms[i]) > len(a.redactTerms[j])
	})
}

func (a *httpOpenCodeAdapter) sanitizeErrorText(s string) string {
	for _, term := range a.redactTerms {
		if term != "" {
			s = strings.ReplaceAll(s, term, "[redacted]")
		}
	}
	s = redactURLUserRe.ReplaceAllString(s, "$1[redacted]@")
	s = redactAuthSchemeRe.ReplaceAllString(s, "$1 [redacted]")
	return s
}

func newHTTPOpenCodeAdapter(baseURL, tokenEnv, workRoot string, restoreSessions []string, reattachDelayMs int) (*httpOpenCodeAdapter, error) {
	return newHTTPOpenCodeAdapterNamed(baseURL, "http-opencode", tokenEnv, workRoot, restoreSessions, reattachDelayMs)
}

func newHTTPOpenCodeAdapterNamed(baseURL, name, tokenEnv, workRoot string, restoreSessions []string, reattachDelayMs int) (*httpOpenCodeAdapter, error) {
	if _, err := ocmodel.ValidateOpenCodeURL(baseURL); err != nil {
		return nil, err
	}
	rawToken := ""
	if tokenEnv != "" {
		raw := strings.TrimSpace(os.Getenv(tokenEnv))
		if raw == "" {
			return nil, fmt.Errorf("opencode token env %s is empty or unset", tokenEnv)
		}
		rawToken = raw
	}
	return newHTTPOpenCodeAdapterWithRawToken(baseURL, name, rawToken, workRoot, restoreSessions, reattachDelayMs)
}

// newHTTPOpenCodeAdapterWithRawToken is the in-memory auth path used by
// per-buffer container adapters: the supervisor password is read from its
// 0600 file and turned into an Authorization header without mutating process
// environment variables or placing the value on argv.
func newHTTPOpenCodeAdapterWithRawToken(baseURL, name, rawToken, workRoot string, restoreSessions []string, reattachDelayMs int) (*httpOpenCodeAdapter, error) {
	if name == "" {
		name = "http-opencode"
	}
	validated, err := ocmodel.ValidateOpenCodeURL(baseURL)
	if err != nil {
		return nil, err
	}
	baseURL = strings.TrimRight(validated, "/")
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid opencode url")
	}
	auth := ""
	if tokenEnv := strings.TrimSpace(rawToken); tokenEnv != "" {
		rawToken = tokenEnv
		auth = ocmodel.AuthHeaderFromValue(rawToken)
	}
	ctx, cancel := context.WithCancel(context.Background())
	workRootClean := ocmodel.CleanDirPath(workRoot)
	return &httpOpenCodeAdapter{
		name:            name,
		baseURL:         baseURL,
		authHeader:      auth,
		workRoot:        workRootClean,
		restoreSessions: append([]string(nil), restoreSessions...),
		reattachDelay:   time.Duration(reattachDelayMs) * time.Millisecond,
		diag: openCodeAdapterDiagnostics{
			State:    "idle",
			SSEState: "idle",
		},
		client:       &http.Client{Timeout: 10 * time.Second},
		streamClient: &http.Client{},
		ctx:          ctx,
		cancel:       cancel,
		stopCh:       make(chan struct{}),
		questionIDs:  make(map[string]bool),
		questionKeys: make(map[string][]string),
		redactTerms:  collectRedactionTerms(rawToken, auth, u, workRootClean),
	}, nil
}

func (a *httpOpenCodeAdapter) Name() string                           { return a.name }
func (a *httpOpenCodeAdapter) InitialEvents() []ocmodel.OpenCodeEvent { return nil }
func (a *httpOpenCodeAdapter) Close() {
	a.stopOnce.Do(func() {
		close(a.stopCh)
		a.cancel()
		a.diagMu.Lock()
		a.diag.State = "closed"
		a.diag.SSEState = "closed"
		a.diagMu.Unlock()
		a.client.CloseIdleConnections()
		a.streamClient.CloseIdleConnections()
	})
}
func (a *httpOpenCodeAdapter) CallCount() int {
	a.callsMu.Lock()
	defer a.callsMu.Unlock()
	return a.calls
}
func (a *httpOpenCodeAdapter) countCall() {
	a.callsMu.Lock()
	a.calls++
	a.callsMu.Unlock()
}

func (d *openCodeAdapterDiagnostics) recomputeState() {
	if d.State == "closed" {
		return
	}
	if d.discoveryFailed {
		d.State = "error"
		return
	}
	if d.sseFailed {
		d.State = "degraded"
		return
	}
	d.State = "ok"
}

func (a *httpOpenCodeAdapter) setDiagnostic(fn func(*openCodeAdapterDiagnostics)) {
	a.diagMu.Lock()
	fn(&a.diag)
	a.diagMu.Unlock()
}

func (a *httpOpenCodeAdapter) recordDiscoveryError(msg string) {
	msg = ocmodel.TruncBytes(a.sanitizeErrorText(msg), 240)
	a.setDiagnostic(func(d *openCodeAdapterDiagnostics) {
		d.discoveryFailed = true
		d.LastError = msg
		d.recomputeState()
	})
}

func (a *httpOpenCodeAdapter) recordSSEError(msg string) {
	msg = ocmodel.TruncBytes(a.sanitizeErrorText(msg), 240)
	a.setDiagnostic(func(d *openCodeAdapterDiagnostics) {
		d.sseFailed = true
		d.LastError = msg
		d.recomputeState()
	})
}

func (a *httpOpenCodeAdapter) noteSSERetry() {
	a.setDiagnostic(func(d *openCodeAdapterDiagnostics) {
		d.SSEReconnects++
		d.SSEState = "reconnecting"
		d.recomputeState()
	})
}

func (a *httpOpenCodeAdapter) noteSSEConnected() {
	a.setDiagnostic(func(d *openCodeAdapterDiagnostics) {
		d.sseFailed = false
		d.SSEState = "connected"
		d.recomputeState()
	})
}

func (a *httpOpenCodeAdapter) Diagnostics() map[string]any {
	a.diagMu.Lock()
	d := a.diag
	a.diagMu.Unlock()
	return map[string]any{
		"state":          d.State,
		"last_error":     d.LastError,
		"sse_state":      d.SSEState,
		"sse_reconnects": d.SSEReconnects,
	}
}

// maybeLoadModelLimits fetches the model catalog's context-window limits in
// the background so Code views can show the under-bar context percentage
// without opening the model picker. A freshly spawned opencode server can
// publish an empty catalog until plugins/models activate, so an empty/failed
// answer is retried with bounded backoff and later session events can trigger
// another pass (matching Bred's cold-catalog lookup).
func (a *httpOpenCodeAdapter) maybeLoadModelLimits() {
	a.modelLimitsMu.Lock()
	if a.modelLimitsDone || a.modelLimitsBusy {
		a.modelLimitsMu.Unlock()
		return
	}
	a.modelLimitsBusy = true
	a.modelLimitsMu.Unlock()
	go a.loadModelLimitsWithRetry()
}

func (a *httpOpenCodeAdapter) loadModelLimitsWithRetry() {
	backoff := 150 * time.Millisecond
	for attempt := 0; attempt < 6; attempt++ {
		select {
		case <-a.stopCh:
			a.modelLimitsMu.Lock()
			a.modelLimitsBusy = false
			a.modelLimitsMu.Unlock()
			return
		default:
		}
		models, err := a.listModels(0)
		if err == nil && len(models) > 0 {
			rows := make([]any, 0, len(models))
			for _, m := range models {
				if m.ContextLimit <= 0 {
					continue
				}
				rows = append(rows, map[string]any{
					"id":            m.ID,
					"model_id":      m.ModelID,
					"provider_id":   m.ProviderID,
					"context_limit": m.ContextLimit,
				})
			}
			a.modelLimitsMu.Lock()
			a.modelLimitsBusy = false
			if len(rows) > 0 {
				a.modelLimitsDone = true
			}
			a.modelLimitsMu.Unlock()
			if len(rows) > 0 {
				select {
				case <-a.stopCh:
					return
				default:
				}
				a.sendEvent(ocmodel.OpenCodeEvent{
					Type: "adapter.model_limits",
					Data: map[string]any{"models": rows},
				})
				return
			}
		}
		if attempt == 5 || !a.sleepOrStop(backoff) {
			break
		}
		backoff *= 2
		if backoff > 2*time.Second {
			backoff = 2 * time.Second
		}
	}
	a.modelLimitsMu.Lock()
	a.modelLimitsBusy = false
	a.modelLimitsMu.Unlock()
}

func (a *httpOpenCodeAdapter) Start(emit func(ocmodel.OpenCodeEvent)) {
	a.emitMu.Lock()
	a.emit = emit
	a.emitMu.Unlock()
	a.setDiagnostic(func(d *openCodeAdapterDiagnostics) {
		d.State = "discovering"
		d.SSEState = "connecting"
	})
	a.maybeLoadModelLimits()
	go a.streamEvents()
	go a.discover()
}

// StartRestored starts the adapter for restored context views. Discovery and
// history replay for the restored sessions run to completion before live SSE
// starts, and the adapter reports the reattach boundary through settle:
//   - __reattach.done {known:[...]} after discovery/replay completes for at least
//     one restored session (pending views absent from known error out);
//   - __reattach.live {sessionID} for a restored session in degraded SSE-only
//     fallback when discovery failed for every restored session. Unrelated
//     live events never settle pending views, and each restored session
//     settles only on a live event naming that session;
//   - if nothing ever settles, restore.go's timeout control sets the error
//     state; a later live event for that session can still emit
//     __reattach.live and recover the errored view.
func (a *httpOpenCodeAdapter) StartRestored(sessions []string, emit func(ocmodel.OpenCodeEvent), settle func(ocmodel.OpenCodeEvent), progress func()) {
	if len(sessions) == 0 {
		sessions = append([]string(nil), a.restoreSessions...)
	}
	sessions = append([]string(nil), sessions...)
	a.emitMu.Lock()
	a.emit = emit
	a.emitMu.Unlock()
	a.reattachMu.Lock()
	a.reattachSettle = settle
	a.reattachProgress = progress
	a.reattachMu.Unlock()
	a.setDiagnostic(func(d *openCodeAdapterDiagnostics) {
		d.State = "restoring"
		d.SSEState = "connecting"
	})
	a.maybeLoadModelLimits()
	go a.runRestored(sessions)
}

func (a *httpOpenCodeAdapter) noteRestoreProgress() {
	a.reattachMu.Lock()
	fn := a.reattachProgress
	a.reattachMu.Unlock()
	if fn != nil {
		fn()
	}
}

func (a *httpOpenCodeAdapter) emitSettle(ev ocmodel.OpenCodeEvent) {
	a.reattachMu.Lock()
	hook := a.reattachSettle
	a.reattachMu.Unlock()
	if hook != nil {
		hook(ev)
		return
	}
	a.emitMu.Lock()
	fn := a.emit
	a.emitMu.Unlock()
	if fn != nil {
		select {
		case <-a.stopCh:
			return
		default:
			fn(ev)
		}
	}
}

func (a *httpOpenCodeAdapter) runRestored(sessions []string) {
	known := a.discoverRestored(sessions)
	select {
	case <-a.stopCh:
		return
	default:
	}
	if len(known) > 0 {
		a.emitSettle(ocmodel.OpenCodeEvent{
			Type: "__reattach.done",
			Data: map[string]any{"known": known},
		})
	} else {
		pending := make(map[string]bool, len(sessions))
		for _, sid := range sessions {
			if sid != "" {
				pending[sid] = true
			}
		}
		a.reattachMu.Lock()
		a.degradedPending = pending
		a.reattachMu.Unlock()
	}
	a.streamEvents()
}

func (a *httpOpenCodeAdapter) noteEventKind(ev ocmodel.OpenCodeEvent) {
	switch ev.Type {
	case "question.v2.asked":
		id := ocmodel.GetStr(ev.Data, "id")
		if id != "" {
			var keys []string
			if arr, ok := ev.Data["questions"].([]any); ok {
				for i, qv := range arr {
					qm, _ := qv.(map[string]any)
					key := ocmodel.GetStr(qm, "header")
					if key == "" {
						key = fmt.Sprintf("%d", i)
					}
					keys = append(keys, key)
				}
			}
			a.kindMu.Lock()
			a.questionIDs[id] = true
			a.questionKeys[id] = keys
			a.kindMu.Unlock()
		}
	}
}

func (a *httpOpenCodeAdapter) sendEvent(ev ocmodel.OpenCodeEvent) {
	a.noteEventKind(ev)
	switch ev.Type {
	case "session.created", "session.updated", "session.model.selected",
		"session.step.ended", "session.execution.started", "session.status",
		"session.idle":
		a.maybeLoadModelLimits()
	}
	a.emitMu.Lock()
	fn := a.emit
	a.emitMu.Unlock()
	if fn != nil {
		select {
		case <-a.stopCh:
			return
		default:
			fn(ev)
		}
	}
	a.noteDegradedLiveEvent(ev)
}

func (a *httpOpenCodeAdapter) noteDegradedLiveEvent(ev ocmodel.OpenCodeEvent) {
	sid := ocmodel.OpenCodeEventSessionID(ev)
	if sid == "" {
		return
	}
	a.reattachMu.Lock()
	if a.degradedPending == nil || !a.degradedPending[sid] {
		a.reattachMu.Unlock()
		return
	}
	delete(a.degradedPending, sid)
	a.reattachMu.Unlock()
	a.emitSettle(ocmodel.OpenCodeEvent{
		Type: "__reattach.live",
		Data: map[string]any{"sessionID": sid},
	})
}

func (a *httpOpenCodeAdapter) apiURL(path string) string {
	base := strings.TrimRight(a.baseURL, "/")
	if strings.HasSuffix(base, "/api") {
		if strings.HasPrefix(path, "/api/") {
			return base[:len(base)-4] + path
		}
		return base + path
	}
	if strings.HasPrefix(path, "/api/") {
		return base + path
	}
	return base + "/api" + path
}

func (a *httpOpenCodeAdapter) newRequest(method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(a.ctx, method, a.apiURL(path), body)
	if err != nil {
		return nil, err
	}
	if a.authHeader != "" {
		req.Header.Set("Authorization", a.authHeader)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func (a *httpOpenCodeAdapter) doJSON(method, path string, body any) (map[string]any, int, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := a.newRequest(method, path, reader)
	if err != nil {
		return nil, 0, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("opencode request failed: %s",
			ocmodel.TruncBytes(a.sanitizeErrorText(err.Error()), 160))
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(a.sanitizeErrorText(string(raw)))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if msg != "" {
			return nil, resp.StatusCode, fmt.Errorf("opencode HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, resp.StatusCode, fmt.Errorf("opencode HTTP %d", resp.StatusCode)
	}
	if readErr != nil {
		return nil, resp.StatusCode, fmt.Errorf("opencode response read failed: %s",
			ocmodel.TruncBytes(a.sanitizeErrorText(readErr.Error()), 160))
	}
	out := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, resp.StatusCode, fmt.Errorf("opencode invalid JSON response: %s",
				ocmodel.TruncBytes(a.sanitizeErrorText(err.Error()), 120))
		}
		if out == nil {
			return nil, resp.StatusCode, fmt.Errorf("opencode invalid JSON response: expected object")
		}
	}
	return out, resp.StatusCode, nil
}

func (a *httpOpenCodeAdapter) getJSON(path string) (map[string]any, error) {
	res, _, err := a.doJSON("GET", path, nil)
	return res, err
}

func (a *httpOpenCodeAdapter) postJSON(path string, body any) (map[string]any, error) {
	res, _, err := a.doJSON("POST", path, body)
	return res, err
}

func unwrapData(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	if d, ok := ocmodel.MapGet(m, "data"); ok {
		return d
	}
	return m
}

func nextStreamBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > 10*time.Second {
		return 10 * time.Second
	}
	return d
}

func (a *httpOpenCodeAdapter) streamEvents() {
	backoff := 500 * time.Millisecond
	for {
		select {
		case <-a.stopCh:
			return
		default:
		}
		req, err := a.newRequest("GET", "/api/event", nil)
		if err != nil {
			a.recordSSEError("opencode SSE request setup failed: " + err.Error())
			return
		}
		req.Header.Set("Accept", "text/event-stream")
		resp, err := a.streamClient.Do(req)
		if err != nil {
			a.recordSSEError("opencode SSE request failed: " + err.Error())
			a.noteSSERetry()
			if !a.sleepOrStop(backoff) {
				return
			}
			backoff = nextStreamBackoff(backoff)
			continue
		}
		if resp.StatusCode != 200 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			_ = resp.Body.Close()
			a.recordSSEError(fmt.Sprintf("opencode SSE HTTP %d", resp.StatusCode))
			a.noteSSERetry()
			if !a.sleepOrStop(backoff) {
				return
			}
			backoff = nextStreamBackoff(backoff)
			continue
		}
		backoff = 500 * time.Millisecond
		a.noteSSEConnected()
		a.emitActiveSnapshot()
		gotLine := false
		reader := bufio.NewReaderSize(resp.Body, 64*1024)
		var dataLines []string
		flush := func() {
			if len(dataLines) == 0 {
				return
			}
			payload := strings.Join(dataLines, "\n")
			dataLines = dataLines[:0]
			if strings.TrimSpace(payload) == "" {
				return
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(payload), &raw); err != nil {
				return
			}
			ev := ocmodel.OpenCodeEventFromMap(raw)
			if ev.Type != "" {
				a.sendEvent(ev)
			}
		}
		for {
			line, readErr := reader.ReadString('\n')
			if len(line) > 0 {
				gotLine = true
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed == "" {
				flush()
			} else if strings.HasPrefix(trimmed, "data:") {
				payload := strings.TrimPrefix(trimmed, "data:")
				payload = strings.TrimPrefix(payload, " ")
				dataLines = append(dataLines, payload)
			}
			if readErr != nil {
				if readErr != io.EOF {
					a.recordSSEError("opencode SSE stream read failed: " + readErr.Error())
				}
				flush()
				break
			}
		}
		_ = resp.Body.Close()
		if !gotLine {
			backoff = nextStreamBackoff(backoff)
		}
		a.noteSSERetry()
		if !a.sleepOrStop(backoff) {
			return
		}
	}
}

func (a *httpOpenCodeAdapter) sleepOrStop(d time.Duration) bool {
	select {
	case <-a.stopCh:
		return false
	case <-time.After(d):
		return true
	}
}

/* ------------------------------------------------------------------------- */
/* Discovery, history, permissions, forms (fresh attach and restore)         */

func (a *httpOpenCodeAdapter) sessionEvent(info map[string]any) ocmodel.OpenCodeEvent {
	id := ocmodel.GetStr(info, "id")
	if id == "" {
		id = ocmodel.GetStr(info, "sessionID")
	}
	data := map[string]any{
		"sessionID": id,
		"title":     ocmodel.GetStr(info, "title"),
		"agent":     ocmodel.GetStr(info, "agent"),
	}
	if ref, ok := ocmodel.ExternalModelRefFromData(info); ok {
		data["model"] = map[string]any{
			"id": ref.ID, "providerID": ref.ProviderID, "variant": ref.Variant,
		}
	}
	if parent := ocmodel.GetStr(info, "parentID"); parent != "" {
		data["parentID"] = parent
	}
	return ocmodel.OpenCodeEvent{Type: "session.created", Data: data}
}

// discoverRestored replays one restored session at a time: session metadata,
// then history in deterministic order, then pending permissions/forms/
// questions. A session only enters known after the full replay pass returns,
// which is the adapter-level completion boundary for __reattach.done.
func (a *httpOpenCodeAdapter) discoverRestored(sessions []string) []string {
	if a.reattachDelay > 0 {
		if !a.sleepOrStop(a.reattachDelay) {
			return nil
		}
	}
	known := map[string]bool{}
	seen := map[string]bool{}
	for _, sid := range sessions {
		if sid == "" || seen[sid] {
			continue
		}
		seen[sid] = true
		select {
		case <-a.stopCh:
			return nil
		default:
		}
		a.noteRestoreProgress()
		info, err := a.getJSON("/session/" + url.PathEscape(sid))
		a.noteRestoreProgress()
		if err != nil {
			continue
		}
		session := unwrapData(info)
		if ocmodel.GetStr(session, "id") == "" {
			session["id"] = sid
		}
		if loc, ok := ocmodel.MapGet(session, "location"); ok {
			if dir := ocmodel.GetStr(loc, "directory"); dir != "" &&
				!ocmodel.SameWorkspaceDir(dir, a.workRoot) {
				continue
			}
		}
		a.sendEvent(a.sessionEvent(session))
		a.loadHistory(sid)
		a.noteRestoreProgress()
		a.loadPermissions(sid)
		a.noteRestoreProgress()
		a.loadForms(sid)
		a.noteRestoreProgress()
		a.loadQuestions(sid)
		a.noteRestoreProgress()
		known[sid] = true
	}
	out := make([]string, 0, len(known))
	for sid := range known {
		out = append(out, sid)
	}
	sort.Strings(out)
	return out
}

func (a *httpOpenCodeAdapter) discover() {
	if len(a.restoreSessions) > 0 {
		a.discoverRestored(a.restoreSessions)
		return
	}
	// Fresh sessions are never auto-imported as Code buffers. Stored sessions
	// are listed/attached explicitly (code-session list/attach).
	a.setDiagnostic(func(d *openCodeAdapterDiagnostics) {
		d.discoveryFailed = false
		d.recomputeState()
	})
}

const (
	historyMessagePageLimit = 200
	historyMaxPages         = 64
)

// fetchHistoryMessages pages through the bounded opencode /message endpoint.
// A single request caps at 200 messages; sessions longer than that need the
// opaque cursor.next continuation (and must not combine cursor with order) or
// older prompts/assistant replies silently disappear on reattach/restart.
func (a *httpOpenCodeAdapter) fetchHistoryMessages(sid string) ([]map[string]any, error) {
	messages := []map[string]any{}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < historyMaxPages; page++ {
		path := "/session/" + url.PathEscape(sid) + "/message?limit=" +
			strconv.Itoa(historyMessagePageLimit)
		if cursor == "" {
			path += "&order=asc"
		} else {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		res, err := a.getJSON(path)
		a.noteRestoreProgress()
		if err != nil {
			return nil, err
		}
		rawList, _ := res["data"].([]any)
		added := 0
		for _, it := range rawList {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if id := ocmodel.GetStr(m, "id"); id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			messages = append(messages, m)
			added++
		}
		next := ""
		if cm, ok := res["cursor"].(map[string]any); ok {
			next = ocmodel.GetStr(cm, "next")
		}
		if next == "" || next == cursor || added == 0 {
			break
		}
		cursor = next
	}
	return messages, nil
}

// MessageJSON fetches one raw session message object for the Code context-menu
// View JSON action (GET /api/session/<id>/message/<messageID>, unwrapping the
// API response data envelope).
func (a *httpOpenCodeAdapter) MessageJSON(sessionID, messageID string) (map[string]any, error) {
	path := "/session/" + url.PathEscape(sessionID) + "/message/" +
		url.PathEscape(messageID)
	res, err := a.getJSON(path)
	if err != nil {
		return nil, err
	}
	return unwrapData(res), nil
}

// RevertMessage implements the Code context-menu Remove From Here action:
// stage a revert to messageID with file changes kept, commit it, then reload
// the session history as events for the service to replay into the transcript.
func (a *httpOpenCodeAdapter) RevertMessage(sessionID, messageID string) ([]ocmodel.OpenCodeEvent, error) {
	a.countCall()
	sid := strings.TrimSpace(sessionID)
	mid := strings.TrimSpace(messageID)
	if sid == "" || mid == "" {
		return nil, fmt.Errorf("%w: empty message id", ocmodel.ErrOpenCodeMessageNotFound)
	}
	stagePath := "/session/" + url.PathEscape(sid) + "/revert/stage"
	if _, status, err := a.doJSON("POST", stagePath, map[string]any{
		"messageID": mid, "files": false,
	}); err != nil {
		return nil, wrapRevertHTTPError(err, status)
	}
	commitPath := "/session/" + url.PathEscape(sid) + "/revert/commit"
	if _, status, err := a.doJSON("POST", commitPath, map[string]any{}); err != nil {
		// Commit failed after staging: best-effort clear so a staged boundary
		// does not linger on the server; the local transcript stays untouched.
		_, _, _ = a.doJSON("DELETE", "/session/"+url.PathEscape(sid)+"/revert", nil)
		return nil, wrapRevertHTTPError(err, status)
	}
	events, err := a.collectHistoryEvents(sid)
	if err != nil {
		// The server already committed the revert: tell the service so it can
		// drop the reverted suffix locally even though the full reload failed.
		return nil, fmt.Errorf("%w: transcript reload failed: %s",
			ocmodel.ErrOpenCodeRevertCommitted,
			ocmodel.TruncBytes(a.sanitizeErrorText(err.Error()), 160))
	}
	return events, nil
}

func wrapRevertHTTPError(err error, status int) error {
	if err == nil {
		return nil
	}
	msg := ocmodel.TruncBytes(err.Error(), 200)
	switch status {
	case 409:
		return fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeSessionBusy, msg)
	case 404:
		low := strings.ToLower(msg)
		if strings.Contains(low, "message") {
			return fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeMessageNotFound, msg)
		}
		return fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeSessionNotFound, msg)
	default:
		return err
	}
}

func (a *httpOpenCodeAdapter) collectHistoryEvents(sid string) ([]ocmodel.OpenCodeEvent, error) {
	messages, err := a.fetchHistoryMessages(sid)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(messages, func(i, j int) bool {
		ti, tj := mapGetTime(messages[i]), mapGetTime(messages[j])
		if ti != tj {
			return ti < tj
		}
		return ocmodel.GetStr(messages[i], "id") < ocmodel.GetStr(messages[j], "id")
	})
	events := []ocmodel.OpenCodeEvent{}
	histAgent := ""
	histModel := ocmodel.AdapterModelRef{}
	hasHistModel := false
	for _, m := range messages {
		typ := ocmodel.GetStr(m, "type")
		msgAgent := ocmodel.SanitizeCatalogText(ocmodel.GetStr(m, "agent"), ocmodel.MaxOpenCodeCatalogID)
		msgModel, msgHasModel := ocmodel.ExternalModelRefFromData(m)
		if info, ok := ocmodel.MapGet(m, "info"); ok {
			if msgAgent == "" {
				msgAgent = ocmodel.SanitizeCatalogText(ocmodel.GetStr(info, "agent"),
					ocmodel.MaxOpenCodeCatalogID)
			}
			if msgHasModel == false {
				msgModel, msgHasModel = ocmodel.ExternalModelRefFromData(info)
			}
		}
		if msgAgent != "" && msgAgent != histAgent {
			histAgent = msgAgent
			events = append(events, ocmodel.OpenCodeEvent{
				Type: "session.agent.selected",
				Data: map[string]any{"sessionID": sid, "agent": histAgent},
			})
		}
		if msgHasModel && (hasHistModel == false || msgModel != histModel) {
			histModel = msgModel
			hasHistModel = true
			events = append(events, ocmodel.OpenCodeEvent{
				Type: "session.model.selected",
				Data: map[string]any{
					"sessionID": sid,
					"model": map[string]any{
						"id": histModel.ID, "providerID": histModel.ProviderID,
						"variant": histModel.Variant,
					},
				},
			})
		}
		mid := ocmodel.GetStr(m, "id")
		msid := ocmodel.GetStr(m, "sessionID")
		if msid == "" {
			msid = sid
		}
		created := int64(mapGetTime(m))
		switch typ {
		case "user":
			payload, _ := ocmodel.MapGet(m, "payload")
			text := ocmodel.GetStr(m, "text")
			if text == "" {
				text = ocmodel.GetStr(payload, "text")
			}
			msgHistAgent := histAgent
			if msgAgent != "" {
				msgHistAgent = msgAgent
			}
			if text != "" {
				enqData := map[string]any{
					"sessionID": msid, "inboxID": mid,
					"item": map[string]any{"type": "user", "payload": map[string]any{"text": text}},
				}
				if msgHistAgent != "" {
					enqData["agent"] = msgHistAgent
				}
				events = append(events,
					ocmodel.OpenCodeEvent{Type: "session.inbox.enqueued", Created: created, Data: enqData},
					ocmodel.OpenCodeEvent{Type: "session.inbox.delivered", Created: created, Data: map[string]any{
						"sessionID": msid, "inboxID": mid,
					}})
			}
		case "synthetic":
			desc := ocmodel.GetStr(m, "description")
			text := ocmodel.GetStr(m, "text")
			events = append(events, ocmodel.OpenCodeEvent{Type: "session.synthetic", Created: created, Data: map[string]any{
				"sessionID": msid, "id": mid, "text": text, "description": desc,
			}})
		case "system":
			if text := ocmodel.GetStr(m, "text"); text != "" {
				data := map[string]any{
					"sessionID": msid, "text": text,
				}
				if mid != "" {
					data["id"] = mid
				}
				events = append(events, ocmodel.OpenCodeEvent{Type: "session.instructions.updated", Created: created, Data: data})
			}
		case "assistant":
			content, _ := m["content"].([]any)
			// Live session.text.* / session.reasoning.* events carry an ordinal
			// per content type (each starts at 0), while content[] interleaves
			// reasoning, text and tool parts. Count each type separately so
			// replayed parts use the same ids as live stream parts and a
			// reattach during an active turn does not duplicate its response.
			textOrdinal := 0
			reasoningOrdinal := 0
			for _, cv := range content {
				cm, ok := cv.(map[string]any)
				if !ok {
					continue
				}
				ctype := ocmodel.GetStr(cm, "type")
				switch ctype {
				case "text":
					events = append(events, ocmodel.OpenCodeEvent{Type: "session.text.ended", Created: created, Data: map[string]any{
						"sessionID": msid, "assistantMessageID": mid, "ordinal": textOrdinal, "text": ocmodel.GetStr(cm, "text"),
					}})
					textOrdinal++
				case "reasoning":
					events = append(events, ocmodel.OpenCodeEvent{Type: "session.reasoning.ended", Created: created, Data: map[string]any{
						"sessionID": msid, "assistantMessageID": mid, "ordinal": reasoningOrdinal, "text": ocmodel.GetStr(cm, "text"),
					}})
					reasoningOrdinal++
				case "tool":
					tid := ocmodel.GetStr(cm, "id")
					name := ocmodel.GetStr(cm, "name")
					state, _ := ocmodel.MapGet(cm, "state")
					status := ocmodel.GetStr(state, "status")
					input := state["input"]
					if input == nil {
						input = map[string]any{}
					}
					md, _ := ocmodel.MapGet(state, "metadata")
					if md == nil {
						md = map[string]any{}
					}
					events = append(events, ocmodel.OpenCodeEvent{Type: "session.tool.called", Created: created, Data: map[string]any{
						"sessionID": msid, "assistantMessageID": mid, "id": tid, "name": name,
						"input": input, "metadata": md,
					}})
					content := historyToolContent(state)
					if status == "completed" {
						events = append(events, ocmodel.OpenCodeEvent{Type: "session.tool.success", Created: created, Data: map[string]any{
							"sessionID": msid, "assistantMessageID": mid, "id": tid, "name": name,
							"content": content, "metadata": md,
						}})
					} else if status == "error" {
						events = append(events, ocmodel.OpenCodeEvent{Type: "session.tool.failed", Created: created, Data: map[string]any{
							"sessionID": msid, "assistantMessageID": mid, "id": tid, "name": name,
							"content": content, "error": state["error"], "metadata": md,
						}})
					}
				}
			}
			// Replayed history carries the assistant message's step usage; emit
			// the same session.step.ended the live stream sends so restored
			// existing Code views show T:<tokens> <pct>% before a new message.
			var tokens any
			if tv, ok := m["tokens"]; ok && tv != nil {
				tokens = tv
			} else if info, ok := ocmodel.MapGet(m, "info"); ok {
				if tv, ok := info["tokens"]; ok && tv != nil {
					tokens = tv
				}
			}
			if tokens != nil {
				events = append(events, ocmodel.OpenCodeEvent{Type: "session.step.ended", Created: created, Data: map[string]any{
					"sessionID": msid, "assistantMessageID": mid, "tokens": tokens,
				}})
			}
		}
	}
	return events, nil
}

func (a *httpOpenCodeAdapter) emitCollected(events []ocmodel.OpenCodeEvent) bool {
	for _, ev := range events {
		select {
		case <-a.stopCh:
			return false
		default:
		}
		a.sendEvent(ev)
	}
	return true
}

func (a *httpOpenCodeAdapter) loadHistory(sid string) {
	events, err := a.collectHistoryEvents(sid)
	if err != nil {
		return
	}
	a.emitCollected(events)
}

func mapGetTime(m map[string]any) int {
	if t, ok := ocmodel.MapGet(m, "time"); ok {
		return ocmodel.GetInt(t, "created")
	}
	return ocmodel.GetInt(m, "created")
}

func historyToolContent(state map[string]any) []any {
	if content, ok := state["content"].([]any); ok && len(content) > 0 {
		return content
	}
	if out := ocmodel.GetStr(state, "output"); out != "" {
		return []any{map[string]any{"type": "text", "text": out}}
	}
	if errv := state["error"]; errv != nil {
		msg := ocmodel.ErrorText(errv)
		if msg != "" {
			return []any{map[string]any{"type": "text", "text": msg}}
		}
	}
	return []any{}
}

func (a *httpOpenCodeAdapter) collectPermissionEvents(sid string) ([]ocmodel.OpenCodeEvent, error) {
	res, status, err := a.doJSON("GET", "/session/"+url.PathEscape(sid)+"/permission", nil)
	if err != nil {
		// Optional resource endpoints may be absent on older/live opencode
		// servers; a missing resource means an empty list, not attach failure.
		if status == http.StatusNotFound {
			return []ocmodel.OpenCodeEvent{}, nil
		}
		return nil, err
	}
	events := []ocmodel.OpenCodeEvent{}
	list, _ := res["data"].([]any)
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := ocmodel.GetStr(m, "id")
		if id == "" {
			continue
		}
		data := map[string]any{
			"id": id, "sessionID": sid,
			"action":    ocmodel.GetStr(m, "action"),
			"resources": m["resources"],
			"save":      m["save"],
			"metadata":  m["metadata"],
		}
		if data["metadata"] == nil {
			data["metadata"] = map[string]any{}
		}
		events = append(events, ocmodel.OpenCodeEvent{Type: "permission.asked", Data: data})
	}
	return events, nil
}

func (a *httpOpenCodeAdapter) loadPermissions(sid string) {
	events, err := a.collectPermissionEvents(sid)
	if err != nil {
		return
	}
	a.emitCollected(events)
}

func (a *httpOpenCodeAdapter) collectFormEvents(sid string) ([]ocmodel.OpenCodeEvent, error) {
	res, status, err := a.doJSON("GET", "/session/"+url.PathEscape(sid)+"/form", nil)
	if err != nil {
		// Optional resource endpoints may be absent on older/live opencode
		// servers; a missing resource means an empty list, not attach failure.
		if status == http.StatusNotFound {
			return []ocmodel.OpenCodeEvent{}, nil
		}
		return nil, err
	}
	events := []ocmodel.OpenCodeEvent{}
	list, _ := res["data"].([]any)
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		events = append(events, ocmodel.OpenCodeEvent{Type: "form.created", Data: map[string]any{
			"sessionID": sid, "form": m,
		}})
	}
	return events, nil
}

func (a *httpOpenCodeAdapter) loadForms(sid string) {
	events, err := a.collectFormEvents(sid)
	if err != nil {
		return
	}
	a.emitCollected(events)
}

func (a *httpOpenCodeAdapter) collectQuestionEvents(sid string) ([]ocmodel.OpenCodeEvent, error) {
	res, status, err := a.doJSON("GET", "/session/"+url.PathEscape(sid)+"/question", nil)
	if err != nil {
		// Optional resource endpoints may be absent on older/live opencode
		// servers; a missing resource means an empty list, not attach failure.
		if status == http.StatusNotFound {
			return []ocmodel.OpenCodeEvent{}, nil
		}
		return nil, err
	}
	events := []ocmodel.OpenCodeEvent{}
	list, _ := res["data"].([]any)
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := ocmodel.GetStr(m, "id")
		if id == "" {
			continue
		}
		data := map[string]any{
			"id": id, "sessionID": sid, "questions": m["questions"],
		}
		events = append(events, ocmodel.OpenCodeEvent{Type: "question.v2.asked", Data: data})
	}
	return events, nil
}

func (a *httpOpenCodeAdapter) loadQuestions(sid string) {
	events, err := a.collectQuestionEvents(sid)
	if err != nil {
		return
	}
	a.emitCollected(events)
}

func (a *httpOpenCodeAdapter) AttachSession(sid string) (ocmodel.AdapterResult, []ocmodel.OpenCodeEvent, error) {
	a.countCall()
	if strings.TrimSpace(sid) == "" {
		return ocmodel.AdapterResult{}, nil, fmt.Errorf("%w: empty session id", ocmodel.ErrOpenCodeSessionNotFound)
	}
	info, status, err := a.doJSON("GET", "/session/"+url.PathEscape(sid), nil)
	if err != nil {
		if status == 404 {
			return ocmodel.AdapterResult{}, nil, fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeSessionNotFound, sid)
		}
		return ocmodel.AdapterResult{}, nil, err
	}
	session := unwrapData(info)
	if ocmodel.GetStr(session, "id") == "" {
		if len(session) == 0 {
			return ocmodel.AdapterResult{}, nil, fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeSessionNotFound, sid)
		}
		session["id"] = sid
	}
	if loc, ok := ocmodel.MapGet(session, "location"); ok {
		if dir := ocmodel.GetStr(loc, "directory"); dir != "" &&
			!ocmodel.SameWorkspaceDir(dir, a.workRoot) {
			return ocmodel.AdapterResult{}, nil, fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeSessionNotFound, sid)
		}
	}
	events := []ocmodel.OpenCodeEvent{a.sessionEvent(session)}
	if history, herr := a.collectHistoryEvents(sid); herr == nil {
		events = append(events, history...)
	}
	perms, err := a.collectPermissionEvents(sid)
	if err != nil {
		return ocmodel.AdapterResult{}, nil, err
	}
	events = append(events, perms...)
	forms, err := a.collectFormEvents(sid)
	if err != nil {
		return ocmodel.AdapterResult{}, nil, err
	}
	events = append(events, forms...)
	questions, err := a.collectQuestionEvents(sid)
	if err != nil {
		return ocmodel.AdapterResult{}, nil, err
	}
	events = append(events, questions...)
	title := ocmodel.GetStr(session, "title")
	agent := ocmodel.SanitizeCatalogText(ocmodel.GetStr(session, "agent"), ocmodel.MaxOpenCodeCatalogID)
	modelRef, hasModel := ocmodel.ExternalModelRefFromData(session)
	res := ocmodel.AdapterResult{
		Adapter: a.name, Action: "session.attach", SessionID: sid, Title: title,
		Agent: agent,
	}
	if hasModel {
		res.Model = modelRef.ID
		res.Provider = modelRef.ProviderID
		res.Variant = modelRef.Variant
	}
	for _, ev := range events {
		a.noteEventKind(ev)
	}
	return res, events, nil
}

// ActiveSessions returns the server's live active-session set from the
// read-only GET /session/active endpoint (sessions missing from the set are
// idle). Used by Code Sessions history rows and live Code status reconcile.
func (a *httpOpenCodeAdapter) ActiveSessions() (map[string]bool, error) {
	a.countCall()
	return a.fetchActiveSessions(a.ctx)
}

func (a *httpOpenCodeAdapter) fetchActiveSessions(ctx context.Context) (map[string]bool, error) {
	req, err := a.newRequest("GET", "/session/active", nil)
	if err != nil {
		return nil, err
	}
	req = req.WithContext(ctx)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("opencode request failed: %s",
			ocmodel.TruncBytes(a.sanitizeErrorText(err.Error()), 160))
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(a.sanitizeErrorText(string(raw)))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if msg != "" {
			return nil, fmt.Errorf("opencode HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("opencode HTTP %d", resp.StatusCode)
	}
	if readErr != nil {
		return nil, fmt.Errorf("opencode response read failed: %s",
			ocmodel.TruncBytes(a.sanitizeErrorText(readErr.Error()), 160))
	}
	res := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &res); err != nil || res == nil {
			return nil, fmt.Errorf("opencode invalid JSON response")
		}
	}
	out := map[string]bool{}
	data, _ := res["data"].(map[string]any)
	for sid, v := range data {
		sid = ocmodel.SanitizeCatalogText(strings.TrimSpace(sid), 256)
		if sid == "" {
			continue
		}
		if m, ok := v.(map[string]any); ok {
			t := strings.ToLower(ocmodel.GetStr(m, "type"))
			if t == "idle" || t == "closed" {
				continue
			}
		}
		out[sid] = true
	}
	return out, nil
}

// emitActiveSnapshot reconciles live Code views against the server's
// authoritative active set on every SSE connect/reconnect. It runs before the
// stream read loop starts so later buffered events are ordered after the
// snapshot, and bounds the probe with a short timeout so a missing/slow active
// endpoint cannot delay SSE event consumption.
func (a *httpOpenCodeAdapter) emitActiveSnapshot() {
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	defer cancel()
	active, err := a.fetchActiveSessions(ctx)
	if err != nil {
		return
	}
	ids := make([]string, 0, len(active))
	for sid := range active {
		ids = append(ids, sid)
	}
	sort.Strings(ids)
	a.sendEvent(ocmodel.OpenCodeEvent{
		Type: "__adapter.active",
		Data: map[string]any{"complete": true, "active": ids},
	})
}

// ListSessions returns bounded metadata for stored sessions in this adapter's
// workspace. It is a read-only GET and never starts a container/server.
func (a *httpOpenCodeAdapter) ListSessions(limit int) ([]ocmodel.AdapterSessionInfo, error) {
	a.countCall()
	if limit <= 0 || limit > ocmodel.MaxCodeSessionList {
		limit = ocmodel.MaxCodeSessionList
	}
	res, err := a.getJSON("/session?limit=" + strconv.Itoa(limit))
	if err != nil {
		return nil, err
	}
	list, _ := res["data"].([]any)
	if len(list) == 0 {
		if items, ok := res["data"].([]map[string]any); ok {
			for _, m := range items {
				list = append(list, m)
			}
		}
	}
	out := make([]ocmodel.AdapterSessionInfo, 0, len(list))
	seen := map[string]bool{}
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := ocmodel.GetStr(m, "id")
		if id == "" || seen[id] {
			continue
		}
		if loc, ok := ocmodel.MapGet(m, "location"); ok {
			if dir := ocmodel.GetStr(loc, "directory"); dir != "" &&
				!ocmodel.SameWorkspaceDir(dir, a.workRoot) {
				continue
			}
		}
		seen[id] = true
		info := ocmodel.AdapterSessionInfo{
			SessionID: id,
			ParentID:  ocmodel.GetStr(m, "parentID"),
			Title:     ocmodel.SanitizeCatalogText(ocmodel.GetStr(m, "title"), 240),
			Agent:     ocmodel.SanitizeCatalogText(ocmodel.GetStr(m, "agent"), ocmodel.MaxOpenCodeCatalogID),
		}
		if info.Title == "" {
			info.Title = id
		}
		if tm, ok := ocmodel.MapGet(m, "time"); ok {
			info.CreatedAt = int64(ocmodel.GetInt(tm, "created"))
			info.UpdatedAt = int64(ocmodel.GetInt(tm, "updated"))
		}
		if info.CreatedAt == 0 {
			info.CreatedAt = int64(mapGetTime(m))
		}
		if info.UpdatedAt == 0 {
			info.UpdatedAt = info.CreatedAt
		}
		if ref, ok := ocmodel.ExternalModelRefFromData(m); ok {
			info.Model = ref.ID
			info.Provider = ref.ProviderID
			info.Variant = ref.Variant
		}
		if loc, ok := ocmodel.MapGet(m, "location"); ok {
			info.Directory = ocmodel.GetStr(loc, "directory")
		}
		out = append(out, info)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (a *httpOpenCodeAdapter) DeleteSession(sid string) error {
	a.countCall()
	if strings.TrimSpace(sid) == "" {
		return fmt.Errorf("%w: empty session id", ocmodel.ErrOpenCodeSessionNotFound)
	}
	_, status, err := a.doJSON("DELETE", "/session/"+url.PathEscape(sid), nil)
	if err != nil {
		if status == 404 {
			return fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeSessionNotFound, sid)
		}
		return err
	}
	return nil
}

/* ------------------------------------------------------------------------- */
/* Semantic operations                                                        */

func (a *httpOpenCodeAdapter) CreateSession(title, agent string) (ocmodel.AdapterResult, error) {
	a.countCall()
	if title == "" {
		title = "New session"
	}
	if agent == "" {
		agent = "build"
	}
	body := map[string]any{
		"location": map[string]any{"directory": a.workRoot},
		"title":    title,
		"agent":    agent,
	}
	res, err := a.postJSON("/session", body)
	if err != nil {
		return ocmodel.AdapterResult{}, err
	}
	data, ok := ocmodel.MapGet(res, "data")
	if !ok {
		return ocmodel.AdapterResult{}, fmt.Errorf("opencode session create response missing data")
	}
	sid := ocmodel.GetStr(data, "id")
	if sid == "" {
		return ocmodel.AdapterResult{}, fmt.Errorf("opencode session create response missing data.id")
	}
	resTitle := ocmodel.GetStr(data, "title")
	if resTitle == "" {
		resTitle = ocmodel.GetStr(res, "title")
	}
	if resTitle == "" {
		resTitle = title
	}
	return ocmodel.AdapterResult{
		Adapter: a.name, Action: "session.create",
		SessionID: sid, Title: resTitle, Agent: agent,
	}, nil
}

func (a *httpOpenCodeAdapter) ListAgents() ([]ocmodel.AdapterAgentInfo, error) {
	a.countCall()
	q := url.Values{}
	q.Set("location[directory]", a.workRoot)
	res, _, err := a.doJSON("GET", "/agent?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	list, _ := res["data"].([]any)
	out := make([]ocmodel.AdapterAgentInfo, 0, len(list))
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := ocmodel.SanitizeCatalogText(ocmodel.GetStr(m, "id"), ocmodel.MaxOpenCodeCatalogID)
		if id == "" {
			continue
		}
		out = append(out, ocmodel.AdapterAgentInfo{
			ID:          id,
			Name:        ocmodel.GetStr(m, "name"),
			Mode:        ocmodel.GetStr(m, "mode"),
			Description: ocmodel.GetStr(m, "description"),
			Hidden:      ocmodel.GetBool(m, "hidden"),
		})
		if len(out) >= ocmodel.MaxOpenCodeAgents {
			break
		}
	}
	return ocmodel.CopyAdapterAgents(out), nil
}

// ListProviders returns the available provider catalog (bounded/sanitized)
// from opencode's /api/provider endpoint.
func (a *httpOpenCodeAdapter) ListProviders() ([]ocmodel.AdapterProviderInfo, error) {
	a.countCall()
	q := url.Values{}
	q.Set("location[directory]", a.workRoot)
	res, _, err := a.doJSON("GET", "/provider?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	list, _ := res["data"].([]any)
	out := make([]ocmodel.AdapterProviderInfo, 0, len(list))
	for _, it := range list {
		p, ok := it.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, ocmodel.AdapterProviderInfo{
			ID:   ocmodel.GetStr(p, "id"),
			Name: ocmodel.GetStr(p, "name"),
		})
	}
	return ocmodel.CopyAdapterProviders(out), nil
}

// fetchModels returns the full sanitized model catalog from opencode.
func (a *httpOpenCodeAdapter) fetchModels() ([]ocmodel.AdapterModelInfo, error) {
	a.countCall()
	q := url.Values{}
	q.Set("location[directory]", a.workRoot)
	res, status, err := a.doJSON("GET", "/model?"+q.Encode(), nil)
	if err != nil {
		if status == 503 {
			return nil, fmt.Errorf("%w: opencode model catalog unavailable", ocmodel.ErrOpenCodeModelUnavailable)
		}
		return nil, err
	}
	list, _ := res["data"].([]any)
	out := make([]ocmodel.AdapterModelInfo, 0, len(list))
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		enabled := true
		if _, present := m["enabled"]; present {
			enabled = ocmodel.GetBool(m, "enabled")
		}
		variants := []string{}
		switch vv := m["variants"].(type) {
		case []any:
			for _, ev := range vv {
				switch x := ev.(type) {
				case string:
					variants = append(variants, x)
				case map[string]any:
					if id := ocmodel.GetStr(x, "id"); id != "" {
						variants = append(variants, id)
					}
				}
				if len(variants) >= ocmodel.MaxOpenCodeVariants {
					break
				}
			}
		case map[string]any:
			ks := make([]string, 0, len(vv))
			for k := range vv {
				ks = append(ks, k)
			}
			sort.Strings(ks)
			for _, k := range ks {
				variants = append(variants, k)
				if len(variants) >= ocmodel.MaxOpenCodeVariants {
					break
				}
			}
		}
		contextLimit := 0
		if limit, ok := ocmodel.MapGet(m, "limit"); ok {
			contextLimit = ocmodel.GetInt(limit, "context")
		}
		if contextLimit <= 0 {
			contextLimit = ocmodel.GetInt(m, "contextLimit")
		}
		if contextLimit <= 0 {
			contextLimit = ocmodel.GetInt(m, "context_limit")
		}
		if contextLimit <= 0 {
			contextLimit = ocmodel.GetInt(m, "context")
		}
		if contextLimit < 0 {
			contextLimit = 0
		}
		info := ocmodel.AdapterModelInfo{
			ID:           ocmodel.GetStr(m, "id"),
			ModelID:      ocmodel.GetStr(m, "modelID"),
			ProviderID:   ocmodel.GetStr(m, "providerID"),
			Name:         ocmodel.GetStr(m, "name"),
			Variants:     variants,
			Status:       ocmodel.GetStr(m, "status"),
			Enabled:      enabled,
			ContextLimit: int64(contextLimit),
		}
		if ocmodel.SanitizeCatalogText(info.ID, ocmodel.MaxOpenCodeCatalogID) == "" &&
			ocmodel.SanitizeCatalogText(info.ModelID, ocmodel.MaxOpenCodeCatalogID) == "" {
			continue
		}
		if ocmodel.SanitizeCatalogText(info.ProviderID, ocmodel.MaxOpenCodeCatalogID) == "" {
			continue
		}
		out = append(out, info)
	}
	return ocmodel.CopyAdapterModelsLimit(out, 0), nil
}

// listModels returns the bounded legacy catalog used by pickers and config ops.
// limit==0 is the internal unbounded (response-body-bounded) pass used to
// harvest context limits for models that sort past the picker cap.
func (a *httpOpenCodeAdapter) listModels(limit int) ([]ocmodel.AdapterModelInfo, error) {
	models, err := a.fetchModels()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return models, nil
	}
	return ocmodel.CopyAdapterModelsLimit(models, limit), nil
}

func (a *httpOpenCodeAdapter) ListModels() ([]ocmodel.AdapterModelInfo, error) {
	return a.listModels(ocmodel.MaxOpenCodeModels)
}

// ListProviderModels returns one provider's models (bounded by its own cap)
// without the shared catalog cap that can truncate providers sorted late.
func (a *httpOpenCodeAdapter) ListProviderModels(providerID string) ([]ocmodel.AdapterModelInfo, error) {
	providerID = ocmodel.SanitizeCatalogText(providerID, ocmodel.MaxOpenCodeCatalogID)
	if providerID == "" {
		return []ocmodel.AdapterModelInfo{}, nil
	}
	models, err := a.fetchModels()
	if err != nil {
		return nil, err
	}
	out := make([]ocmodel.AdapterModelInfo, 0)
	for _, m := range models {
		if m.ProviderID == providerID {
			out = append(out, m)
		}
	}
	return ocmodel.CopyAdapterModelsLimit(out, ocmodel.MaxOpenCodeProviderModels), nil
}

func (a *httpOpenCodeAdapter) SwitchAgent(sessionID, agent string) (ocmodel.AdapterResult, error) {
	a.countCall()
	agent = ocmodel.SanitizeCatalogText(agent, ocmodel.MaxOpenCodeCatalogID)
	if agent == "" {
		return ocmodel.AdapterResult{}, fmt.Errorf("%w: empty agent", ocmodel.ErrOpenCodeAgentNotFound)
	}
	path := "/session/" + url.PathEscape(sessionID) + "/agent"
	_, status, err := a.doJSON("POST", path, map[string]any{"agent": agent})
	if err != nil {
		if status == 404 || status == 400 {
			return ocmodel.AdapterResult{}, fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeAgentNotFound,
				ocmodel.TruncBytes(err.Error(), 180))
		}
		return ocmodel.AdapterResult{}, err
	}
	return ocmodel.AdapterResult{
		Adapter: a.name, Action: "session.agent", SessionID: sessionID, Agent: agent,
	}, nil
}

func (a *httpOpenCodeAdapter) SwitchModel(sessionID string, model ocmodel.AdapterModelRef) (ocmodel.AdapterResult, error) {
	a.countCall()
	id := ocmodel.SanitizeCatalogText(model.ID, ocmodel.MaxOpenCodeCatalogID)
	provider := ocmodel.SanitizeCatalogText(model.ProviderID, ocmodel.MaxOpenCodeCatalogID)
	variant := ocmodel.SanitizeCatalogText(model.Variant, 64)
	if id == "" {
		return ocmodel.AdapterResult{}, fmt.Errorf("%w: empty model", ocmodel.ErrOpenCodeModelNotFound)
	}
	bodyModel := map[string]any{"id": id}
	if provider != "" {
		bodyModel["providerID"] = provider
	}
	if variant != "" {
		bodyModel["variant"] = variant
	}
	path := "/session/" + url.PathEscape(sessionID) + "/model"
	_, status, err := a.doJSON("POST", path, map[string]any{"model": bodyModel})
	if err != nil {
		if status == 503 {
			return ocmodel.AdapterResult{}, fmt.Errorf("%w: opencode model unavailable",
				ocmodel.ErrOpenCodeModelUnavailable)
		}
		if status == 404 || status == 400 {
			low := strings.ToLower(err.Error())
			if strings.Contains(low, "variant") || strings.Contains(low, "unsupported") {
				return ocmodel.AdapterResult{}, fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeVariantUnsupported,
					ocmodel.TruncBytes(err.Error(), 180))
			}
			return ocmodel.AdapterResult{}, fmt.Errorf("%w: %s", ocmodel.ErrOpenCodeModelNotFound,
				ocmodel.TruncBytes(err.Error(), 180))
		}
		return ocmodel.AdapterResult{}, err
	}
	return ocmodel.AdapterResult{
		Adapter: a.name, Action: "session.model", SessionID: sessionID,
		Model: id, Provider: provider, Variant: variant,
	}, nil
}

func (a *httpOpenCodeAdapter) Prompt(sessionID, text, delivery string) (ocmodel.AdapterResult, error) {
	a.countCall()
	if delivery == "" {
		delivery = "queue"
	}
	body := map[string]any{"text": text, "delivery": delivery}
	res, err := a.postJSON("/session/"+url.PathEscape(sessionID)+"/prompt", body)
	if err != nil {
		return ocmodel.AdapterResult{}, err
	}
	data := unwrapData(res)
	subID := ocmodel.GetStr(data, "id")
	if subID == "" {
		subID = ocmodel.GetStr(res, "id")
	}
	if subID == "" {
		subID = ocmodel.GetStr(res, "messageID")
	}
	return ocmodel.AdapterResult{
		Adapter: a.name, Action: "session.prompt", SessionID: sessionID,
		SubmissionID: subID, Delivery: delivery,
	}, nil
}

func (a *httpOpenCodeAdapter) Interrupt(sessionID string) (ocmodel.AdapterResult, error) {
	a.countCall()
	res, err := a.postJSON("/session/"+url.PathEscape(sessionID)+"/interrupt", map[string]any{})
	if err != nil {
		return ocmodel.AdapterResult{}, err
	}
	data := unwrapData(res)
	src := data
	if _, ok := src["interrupted"]; !ok {
		src = res
	}
	interrupted := true
	if v, ok := src["interrupted"].(bool); ok {
		interrupted = v
	}
	return ocmodel.AdapterResult{
		Adapter: a.name, Action: "session.interrupt", SessionID: sessionID,
		Interrupted: &interrupted,
	}, nil
}

func (a *httpOpenCodeAdapter) AnswerPermission(sessionID, requestID, decision string) (ocmodel.AdapterResult, error) {
	a.countCall()
	path := "/session/" + url.PathEscape(sessionID) + "/permission/" + url.PathEscape(requestID) + "/reply"
	if _, _, err := a.doJSON("POST", path, map[string]any{"decision": decision}); err != nil {
		return ocmodel.AdapterResult{}, err
	}
	return ocmodel.AdapterResult{
		Adapter: a.name, Action: "permission.reply", SessionID: sessionID,
		RequestID: requestID, Decision: decision,
	}, nil
}

func (a *httpOpenCodeAdapter) AnswerQuestion(sessionID, formID string, answer map[string]any, cancel bool) (ocmodel.AdapterResult, error) {
	a.countCall()
	a.kindMu.Lock()
	isQuestion := a.questionIDs[formID]
	keys := append([]string(nil), a.questionKeys[formID]...)
	a.kindMu.Unlock()
	if isQuestion {
		base := "/session/" + url.PathEscape(sessionID) + "/question/" + url.PathEscape(formID)
		if cancel {
			if _, _, err := a.doJSON("POST", base+"/reject", nil); err != nil {
				return ocmodel.AdapterResult{}, err
			}
			return ocmodel.AdapterResult{
				Adapter: a.name, Action: "question.reject", SessionID: sessionID,
				RequestID: formID, Answer: answer,
			}, nil
		}
		answers := make([]any, 0, len(keys))
		if raw, ok := answer["answers"].([]any); ok {
			answers = raw
		} else {
			if len(keys) == 0 {
				ks := make([]string, 0, len(answer))
				for k := range answer {
					ks = append(ks, k)
				}
				sort.Strings(ks)
				keys = ks
			}
			for _, k := range keys {
				v := answer[k]
				switch tv := v.(type) {
				case []any:
					answers = append(answers, tv)
				case []string:
					arr := make([]any, len(tv))
					for i := range tv {
						arr[i] = tv[i]
					}
					answers = append(answers, arr)
				default:
					if v == nil {
						answers = append(answers, []any{})
					} else {
						answers = append(answers, []any{fmt.Sprintf("%v", v)})
					}
				}
			}
		}
		if _, _, err := a.doJSON("POST", base+"/reply", map[string]any{"answers": answers}); err != nil {
			return ocmodel.AdapterResult{}, err
		}
		return ocmodel.AdapterResult{
			Adapter: a.name, Action: "question.reply", SessionID: sessionID,
			RequestID: formID, Answer: answer,
		}, nil
	}
	if cancel {
		path := "/session/" + url.PathEscape(sessionID) + "/form/" + url.PathEscape(formID)
		if _, _, err := a.doJSON("DELETE", path, nil); err != nil {
			return ocmodel.AdapterResult{}, err
		}
		return ocmodel.AdapterResult{
			Adapter: a.name, Action: "session.form.cancel", SessionID: sessionID,
			RequestID: formID, Answer: answer,
		}, nil
	}
	path := "/session/" + url.PathEscape(sessionID) + "/form/" + url.PathEscape(formID) + "/reply"
	if _, _, err := a.doJSON("POST", path, map[string]any{"answer": answer}); err != nil {
		return ocmodel.AdapterResult{}, err
	}
	return ocmodel.AdapterResult{
		Adapter: a.name, Action: "session.form.reply", SessionID: sessionID,
		RequestID: formID, Answer: answer,
	}, nil
}

// NewNamed constructs the live HTTP/SSE adapter with a custom display name.
func NewNamed(baseURL, name, tokenEnv, workRoot string, restoreSessions []string, reattachDelayMs int) (ocmodel.OpenCodeAdapter, error) {
	return newHTTPOpenCodeAdapterNamed(baseURL, name, tokenEnv, workRoot, restoreSessions, reattachDelayMs)
}

// NewWithRawToken constructs the live HTTP/SSE adapter with a raw Authorization
// header value or user:password pair (per-buffer container auth).
func NewWithRawToken(baseURL, name, rawToken, workRoot string, restoreSessions []string, reattachDelayMs int) (ocmodel.OpenCodeAdapter, error) {
	return newHTTPOpenCodeAdapterWithRawToken(baseURL, name, rawToken, workRoot, restoreSessions, reattachDelayMs)
}
