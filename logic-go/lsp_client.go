package logic

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

/* ------------------------------------------------------------------------- */
/* Todo 069: bounded host-authorized stdio LSP client and lifecycle manager */

var (
	errLSPDenied        = errorString("lsp denied")
	errLSPNotConfigured = errorString("lsp not configured")
	errLSPDisabled      = errorString("lsp disabled")
	errLSPUnsupported   = errorString("lsp unsupported")
	errLSPTimeout       = errorString("lsp timeout")
	errLSPCancelled     = errorString("lsp cancelled")
	errLSPFailed        = errorString("lsp failed")
)

type lspSelection struct {
	server       lspServerConfig
	root         symbolRoot
	allowedRoots []symbolRoot
}

func (s lspSelection) key() string {
	return s.server.ID + "\x00" + s.root.ID
}

type lspCapabilities struct {
	definition      bool
	references      bool
	workspaceSymbol bool
	positionEnc     string
}

type lspDocState struct {
	version int
	hash    string
}

type lspDocEntry struct {
	uri        string
	languageID string
	text       string
	hash       string
}

type lspResponse struct {
	result  json.RawMessage
	hasErr  bool
	errCode int
	errMsg  string
	dead    bool
}

type lspSlot struct {
	mu             sync.Mutex
	key            string
	proc           *lspProc
	everSpawned    bool
	restartTimes   []time.Time
	unhealthyUntil time.Time
}

type lspManager struct {
	cfg      *lspConfig
	mu       sync.Mutex
	slots    map[string]*lspSlot
	procs    map[*lspProc]bool
	reserved map[string]bool
	closed   bool
	wg       sync.WaitGroup
}

func newLSPManager(cfg *lspConfig) *lspManager {
	return &lspManager{
		cfg:      cfg,
		slots:    make(map[string]*lspSlot),
		procs:    make(map[*lspProc]bool),
		reserved: make(map[string]bool),
	}
}

func (m *lspManager) slot(key string) *lspSlot {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.slots[key]
	if s == nil {
		s = &lspSlot{key: key}
		m.slots[key] = s
	}
	return s
}

func (m *lspManager) reserveProc(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	max := lspMaxProcessesDefault
	if m.cfg != nil && m.cfg.MaxProcesses > 0 {
		max = m.cfg.MaxProcesses
	}
	if max > lspMaxProcessesCap {
		max = lspMaxProcessesCap
	}
	if len(m.procs)+len(m.reserved) >= max {
		return false
	}
	m.reserved[key] = true
	return true
}

func (m *lspManager) releaseReserved(key string) {
	m.mu.Lock()
	delete(m.reserved, key)
	m.mu.Unlock()
}

func (m *lspManager) activateProc(key string, p *lspProc) {
	m.mu.Lock()
	delete(m.reserved, key)
	if !m.closed {
		m.procs[p] = true
	}
	m.mu.Unlock()
}

func (m *lspManager) liveCount() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for p := range m.procs {
		if !p.isDead() {
			n++
		}
	}
	for range m.reserved {
		n++
	}
	return n
}

func (m *lspManager) unregisterProc(p *lspProc) {
	m.mu.Lock()
	delete(m.procs, p)
	for k, v := range m.reserved {
		if v && k == p.key {
			delete(m.reserved, k)
		}
	}
	m.mu.Unlock()
}

func (m *lspManager) noteProcessFailure(p *lspProc, backoff bool) {
	if p == nil {
		return
	}
	slot := p.slot
	if slot != nil {
		slot.mu.Lock()
		if slot.proc == p {
			slot.proc = nil
		}
		if backoff {
			slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
		}
		slot.mu.Unlock()
	}
	if backoff {
		p.kill()
	}
}

func (m *lspManager) noteIdleStop(p *lspProc) {
	if p == nil {
		return
	}
	slot := p.slot
	if slot == nil {
		return
	}
	slot.mu.Lock()
	if slot.proc == p {
		slot.proc = nil
		slot.everSpawned = false
		slot.restartTimes = nil
	} else {
		slot.mu.Unlock()
		return
	}
	slot.mu.Unlock()
	p.gracefulStop()
}

// close stops every server process gracefully (shutdown/exit) then kills the
// process group within a bounded wait; no goroutines/processes remain.
func (m *lspManager) close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	procs := make([]*lspProc, 0, len(m.procs))
	for p := range m.procs {
		procs = append(procs, p)
	}
	slots := make([]*lspSlot, 0, len(m.slots))
	for _, s := range m.slots {
		slots = append(slots, s)
	}
	m.mu.Unlock()
	for _, s := range slots {
		s.mu.Lock()
		if p := s.proc; p != nil {
			found := false
			for _, q := range procs {
				if q == p {
					found = true
					break
				}
			}
			if !found {
				procs = append(procs, p)
			}
			s.proc = nil
		}
		s.mu.Unlock()
	}
	var sw sync.WaitGroup
	for _, p := range procs {
		sw.Add(1)
		go func(p *lspProc) {
			defer sw.Done()
			p.gracefulStop()
		}(p)
	}
	done := make(chan struct{})
	go func() {
		sw.Wait()
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(150 * time.Millisecond):
		for _, p := range procs {
			p.kill()
		}
	}
}

type lspProc struct {
	mgr       *lspManager
	slot      *lspSlot
	key       string
	cfg       lspServerConfig
	root      symbolRoot
	allowed   []symbolRoot
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	writeMu   sync.Mutex
	docMu     sync.Mutex
	mu        sync.Mutex
	nextID    int64
	pending   map[int64]chan lspResponse
	docs      map[string]*lspDocState
	deadFlag  int32
	done      chan struct{}
	waitDone  chan struct{}
	activity  chan struct{}
	pid       int
	caps      lspCapabilities
	stopOnce  sync.Once
	startedAt time.Time
}

func (p *lspProc) isDead() bool { return atomic.LoadInt32(&p.deadFlag) != 0 }

func lspURIFromPath(abs string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	return u.String()
}

func lspPathFromURI(uri string) (string, bool) {
	if uri == "" || len(uri) > 4096 || servicePathHasControl(uri) {
		return "", false
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	if u.Host != "" && u.Host != "localhost" {
		return "", false
	}
	p, err := url.PathUnescape(u.Path)
	if err != nil || p == "" || servicePathHasControl(p) {
		return "", false
	}
	if len(p) >= 2 && isAlphaASCII(p[0]) && p[1] == ':' {
		return "", false
	}
	return filepath.Clean(p), true
}

func lspFilteredEnv(extra map[string]string) []string {
	base := shellEnv()
	values := make(map[string]string, len(base)+len(extra))
	for _, item := range base {
		i := strings.IndexByte(item, '=')
		if i <= 0 {
			continue
		}
		name := item[:i]
		if lspSecretEnvName(name) {
			continue
		}
		values[name] = item[i+1:]
	}
	for name, val := range extra {
		if !lspEnvNameValid(name) || lspSecretEnvName(name) || strings.ContainsRune(val, 0) {
			continue
		}
		values[name] = val
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+values[k])
	}
	return out
}

func lspKillProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}

func lspProcessRSSBytes(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					return kb * 1024, true
				}
			}
		}
	}
	return 0, false
}

func lspLanguageIDForPath(p string) string {
	base := strings.ToLower(filepathBaseSlash(p))
	ext := ""
	if i := strings.LastIndexByte(base, '.'); i >= 0 {
		ext = base[i:]
	}
	switch ext {
	case ".c", ".h":
		return "c"
	case ".go":
		return "go"
	case ".ts", ".tsx":
		return "typescript"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".py", ".pyw":
		return "python"
	}
	return ""
}

func (p *lspProc) touchActivity() {
	if p == nil || p.activity == nil {
		return
	}
	select {
	case p.activity <- struct{}{}:
	default:
	}
}

func (p *lspProc) markDead() {
	if !atomic.CompareAndSwapInt32(&p.deadFlag, 0, 1) {
		return
	}
	if p.done != nil {
		close(p.done)
	}
	p.mu.Lock()
	pending := p.pending
	p.pending = map[int64]chan lspResponse{}
	p.mu.Unlock()
	for _, ch := range pending {
		ch <- lspResponse{dead: true}
		close(ch)
	}
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	if p.mgr != nil {
		p.mgr.unregisterProc(p)
	}
}

func (p *lspProc) kill() {
	if p == nil {
		return
	}
	if p.cmd != nil {
		lspKillProcessGroup(p.cmd)
	}
	p.markDead()
}

func (p *lspProc) idleLoop() {
	if p.cfg.IdleStopMs < lspMinIdleStopMs {
		return
	}
	timer := time.NewTimer(time.Duration(p.cfg.IdleStopMs) * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-p.activity:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(time.Duration(p.cfg.IdleStopMs) * time.Millisecond)
		case <-timer.C:
			if p.mgr != nil {
				p.mgr.noteIdleStop(p)
			}
			return
		}
	}
}

func (p *lspProc) gracefulStop() {
	if p == nil {
		return
	}
	p.stopOnce.Do(func() {
		if !p.isDead() {
			dummy := &symbolQueryCtx{deadline: time.Now().Add(60 * time.Millisecond)}
			_, _ = p.roundTrip(dummy, "shutdown", nil, 60*time.Millisecond, false)
			_ = p.writeNotification("exit", nil, 40*time.Millisecond)
			if p.waitDone != nil {
				select {
				case <-p.waitDone:
				case <-time.After(60 * time.Millisecond):
				}
			}
		}
		// Always kill the process group (leader may already have exited while
		// grandchildren/helper children remain in its group).
		lspKillProcessGroup(p.cmd)
		p.markDead()
	})
}

func (p *lspProc) writeFrame(data []byte, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = time.Duration(lspDefaultRequestTimeoutMs) * time.Millisecond
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if p.isDead() || p.stdin == nil {
		return errLSPFailed
	}
	frame := make([]byte, 0, len(data)+32)
	frame = append(frame, "Content-Length: "...)
	frame = strconv.AppendInt(frame, int64(len(data)), 10)
	frame = append(frame, "\r\n\r\n"...)
	frame = append(frame, data...)
	done := make(chan error, 1)
	go func() {
		_, err := p.stdin.Write(frame)
		done <- err
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			return errLSPFailed
		}
		return nil
	case <-timer.C:
		p.kill()
		return errLSPTimeout
	case <-p.done:
		return errLSPFailed
	}
}

func (p *lspProc) writeNotification(method string, params any, timeout time.Duration) error {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return errLSPFailed
	}
	return p.writeFrame(body, timeout)
}

func (p *lspProc) roundTrip(ctx *symbolQueryCtx, method string, params any, timeout time.Duration, killOnTimeout bool) (json.RawMessage, error) {
	if p.isDead() {
		return nil, errLSPFailed
	}
	if ctx != nil {
		if ctx.cancelled() || ctx.stopped() {
			return nil, errLSPCancelled
		}
	}
	if timeout <= 0 {
		return nil, errLSPTimeout
	}
	p.mu.Lock()
	p.nextID++
	id := p.nextID
	ch := make(chan lspResponse, 1)
	p.pending[id] = ch
	p.mu.Unlock()
	removePending := func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}
	msg := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	body, err := json.Marshal(msg)
	if err != nil {
		removePending()
		return nil, errLSPFailed
	}
	writeTimeout := timeout
	if writeTimeout > time.Duration(lspDefaultRequestTimeoutMs)*time.Millisecond {
		writeTimeout = time.Duration(lspDefaultRequestTimeoutMs) * time.Millisecond
	}
	if writeTimeout <= 0 {
		writeTimeout = time.Second
	}
	if werr := p.writeFrame(body, writeTimeout); werr != nil {
		removePending()
		if errors.Is(werr, errLSPTimeout) {
			p.kill()
			return nil, errLSPTimeout
		}
		return nil, errLSPFailed
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var cancelCh, stopCh <-chan struct{}
	if ctx != nil {
		cancelCh = ctx.cancel
		stopCh = ctx.stopCh
	}
	select {
	case res, ok := <-ch:
		if !ok || res.dead {
			return nil, errLSPFailed
		}
		if res.hasErr {
			if ctx != nil && (ctx.cancelled() || ctx.stopped()) {
				return nil, errLSPCancelled
			}
			switch res.errCode {
			case -32601:
				return nil, errLSPUnsupported
			default:
				return nil, errLSPFailed
			}
		}
		return res.result, nil
	case <-timer.C:
		removePending()
		if killOnTimeout {
			p.kill()
		}
		return nil, errLSPTimeout
	case <-cancelCh:
		removePending()
		_ = p.writeNotification("$/cancelRequest", map[string]any{"id": id}, 150*time.Millisecond)
		return nil, errLSPCancelled
	case <-stopCh:
		removePending()
		_ = p.writeNotification("$/cancelRequest", map[string]any{"id": id}, 150*time.Millisecond)
		return nil, errLSPCancelled
	case <-p.done:
		removePending()
		return nil, errLSPFailed
	}
}

func (p *lspProc) readLoop() {
	defer func() {
		p.markDead()
	}()
	br := bufio.NewReaderSize(p.stdout, lspMaxHeaderBytes)
	for {
		length, err := lspReadHeader(br)
		if err != nil {
			lspKillProcessGroup(p.cmd)
			return
		}
		if length < 0 || length > lspMaxMessageBytes {
			lspKillProcessGroup(p.cmd)
			return
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(br, body); err != nil {
			return
		}
		p.handleMessage(body)
	}
}

func lspReadHeader(br *bufio.Reader) (int, error) {
	total := 0
	length := -1
	for lines := 0; lines < 128; lines++ {
		line, err := br.ReadString('\n')
		if err != nil {
			return -1, err
		}
		total += len(line)
		if total > lspMaxHeaderBytes {
			return -1, errors.New("header too large")
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if length < 0 {
				return -1, errors.New("missing content-length")
			}
			return length, nil
		}
		if i := strings.IndexByte(line, ':'); i > 0 {
			name := strings.ToLower(strings.TrimSpace(line[:i]))
			val := strings.TrimSpace(line[i+1:])
			if name == "content-length" {
				n, err := strconv.Atoi(val)
				if err != nil || n < 0 {
					return -1, errors.New("invalid content-length")
				}
				length = n
			}
		}
	}
	return -1, errors.New("too many header lines")
}

func (p *lspProc) handleMessage(body []byte) {
	var msg struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code    int             `json:"code"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &msg); err != nil {
		lspKillProcessGroup(p.cmd)
		p.markDead()
		return
	}
	hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
	if msg.Method != "" && hasID {
		// Server-to-client request (e.g. workspace/configuration): answer
		// defensively with null so a server never blocks waiting on us.
		resp, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
		_ = p.writeFrame(resp, time.Duration(lspDefaultRequestTimeoutMs)*time.Millisecond)
		return
	}
	if msg.Method != "" {
		// Notification ($/progress, diagnostics, logMessage): ignored; never
		// logged or echoed.
		return
	}
	if !hasID {
		return
	}
	var id int64
	if err := json.Unmarshal(msg.ID, &id); err != nil {
		return
	}
	p.mu.Lock()
	ch := p.pending[id]
	if ch != nil {
		delete(p.pending, id)
	}
	p.mu.Unlock()
	if ch == nil {
		return
	}
	res := lspResponse{result: msg.Result}
	if msg.Error != nil {
		res.hasErr = true
		res.errCode = msg.Error.Code
		res.errMsg = msg.Error.Message
	}
	ch <- res
	close(ch)
}

func (p *lspProc) syncDocuments(ctx *symbolQueryCtx, entries []lspDocEntry) error {
	if len(entries) == 0 {
		return nil
	}
	if ctx.cancelled() || ctx.stopped() {
		return errLSPCancelled
	}
	if ctx.timedOut() {
		return errLSPTimeout
	}
	timeout := time.Duration(p.cfg.RequestTimeoutMs) * time.Millisecond
	if !ctx.deadline.IsZero() {
		if rem := time.Until(ctx.deadline); rem > 0 && rem < timeout {
			timeout = rem
		}
	}
	p.docMu.Lock()
	defer p.docMu.Unlock()
	for _, ent := range entries {
		if ent.uri == "" || ent.text == "" || len(ent.text) > symbolMaxSourceBytes {
			continue
		}
		state := p.docs[ent.uri]
		if state == nil {
			version := 1
			p.docs[ent.uri] = &lspDocState{version: version, hash: ent.hash}
			params := map[string]any{
				"textDocument": map[string]any{
					"uri": ent.uri, "languageId": ent.languageID,
					"version": version, "text": ent.text,
				},
			}
			if err := p.writeNotification("textDocument/didOpen", params, timeout); err != nil {
				return err
			}
			continue
		}
		if state.hash == ent.hash {
			continue
		}
		state.version++
		state.hash = ent.hash
		version := state.version
		params := map[string]any{
			"textDocument":   map[string]any{"uri": ent.uri, "version": version},
			"contentChanges": []any{map[string]any{"text": ent.text}},
		}
		if err := p.writeNotification("textDocument/didChange", params, timeout); err != nil {
			return err
		}
	}
	return nil
}

func (m *lspManager) ensureProc(ctx *symbolQueryCtx, sel lspSelection) (*lspProc, error) {
	if ctx == nil || m == nil {
		return nil, errLSPNotConfigured
	}
	if ctx.cancelled() || ctx.stopped() {
		return nil, errLSPCancelled
	}
	if ctx.timedOut() {
		return nil, errLSPTimeout
	}
	if m.cfg == nil || !m.cfg.Enabled {
		return nil, errLSPNotConfigured
	}
	slot := m.slot(sel.key())
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.proc != nil && !slot.proc.isDead() {
		slot.proc.touchActivity()
		return slot.proc, nil
	}
	slot.proc = nil
	if time.Now().Before(slot.unhealthyUntil) {
		return nil, errLSPFailed
	}
	now := time.Now()
	recent := slot.restartTimes[:0]
	for _, t := range slot.restartTimes {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	slot.restartTimes = recent
	if slot.everSpawned && len(slot.restartTimes) >= lspMaxRestartsPerMinute {
		return nil, errLSPFailed
	}
	if !m.reserveProc(sel.key()) {
		return nil, errLSPFailed
	}
	release := func() { m.releaseReserved(sel.key()) }
	if ctx.cancelled() || ctx.stopped() {
		release()
		return nil, errLSPCancelled
	}
	if ctx.timedOut() {
		release()
		return nil, errLSPTimeout
	}
	if slot.everSpawned {
		slot.restartTimes = append(slot.restartTimes, time.Now())
	}
	slot.everSpawned = true

	cmd := exec.Command(sel.server.Command, sel.server.Args...)
	cmd.Dir = sel.root.Abs
	cmd.Env = lspFilteredEnv(sel.server.Env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		release()
		slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
		return nil, errLSPFailed
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		release()
		slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
		return nil, errLSPFailed
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		release()
		slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
		return nil, errLSPFailed
	}
	p := &lspProc{
		mgr: m, slot: slot, key: sel.key(), cfg: sel.server, root: sel.root,
		allowed: append([]symbolRoot(nil), sel.allowedRoots...), cmd: cmd,
		stdin: stdin, stdout: stdout,
		pending: make(map[int64]chan lspResponse),
		docs:    make(map[string]*lspDocState),
		done:    make(chan struct{}), waitDone: make(chan struct{}),
		activity: make(chan struct{}, 1), pid: cmd.Process.Pid,
		startedAt: time.Now(),
	}
	m.activateProc(sel.key(), p)
	m.wg.Add(3)
	go func() {
		defer m.wg.Done()
		_ = cmd.Wait()
		// Reap any remaining grandchildren left in the server process group
		// when the server leader exits/crashes.
		if p.pid > 0 {
			_ = syscall.Kill(-p.pid, syscall.SIGKILL)
		}
		close(p.waitDone)
		p.markDead()
	}()
	go func() {
		defer m.wg.Done()
		p.readLoop()
	}()
	go func() {
		defer m.wg.Done()
		p.idleLoop()
	}()

	// Initialize/capabilities handshake bounded by init timeout + deadline.
	initTimeout := time.Duration(sel.server.InitTimeoutMs) * time.Millisecond
	if !ctx.deadline.IsZero() {
		if rem := time.Until(ctx.deadline); rem <= 0 {
			p.kill()
			slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
			return nil, errLSPTimeout
		} else if rem < initTimeout {
			initTimeout = rem
		}
	}
	folders := make([]any, 0, len(p.allowed))
	for _, r := range p.allowed {
		folders = append(folders, map[string]any{
			"uri": lspURIFromPath(r.Abs), "name": r.ID,
		})
	}
	params := map[string]any{
		"processId": nil,
		"clientInfo": map[string]any{
			"name": "trich", "version": "1",
		},
		"rootUri": lspURIFromPath(sel.root.Abs),
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"definition":      map[string]any{"linkSupport": true},
				"references":      map[string]any{},
				"synchronization": map[string]any{"didOpen": true, "didChange": true},
			},
			"workspace": map[string]any{"symbol": map[string]any{}},
		},
		"workspaceFolders": folders,
	}
	raw, ierr := p.roundTrip(ctx, "initialize", params, initTimeout, true)
	if ierr != nil {
		p.kill()
		if !errors.Is(ierr, errLSPCancelled) {
			slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
		}
		return nil, ierr
	}
	if err := p.parseInitializeResult(raw); err != nil {
		p.kill()
		slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
		return nil, errLSPFailed
	}
	_ = p.writeNotification("initialized", map[string]any{}, time.Duration(lspDefaultRequestTimeoutMs)*time.Millisecond)
	p.touchActivity()
	if p.rssExceeded() {
		p.kill()
		slot.unhealthyUntil = time.Now().Add(time.Duration(lspBackoffMs) * time.Millisecond)
		return nil, errLSPFailed
	}
	slot.proc = p
	return p, nil
}

func (p *lspProc) parseInitializeResult(raw json.RawMessage) error {
	if len(raw) == 0 {
		return errLSPFailed
	}
	var res struct {
		Capabilities map[string]json.RawMessage `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Capabilities == nil {
		return errLSPFailed
	}
	providerEnabled := func(raw json.RawMessage) bool {
		if len(raw) == 0 || string(raw) == "null" || string(raw) == "false" {
			return false
		}
		return true
	}
	p.caps.definition = providerEnabled(res.Capabilities["definitionProvider"])
	p.caps.references = providerEnabled(res.Capabilities["referencesProvider"])
	p.caps.workspaceSymbol = providerEnabled(res.Capabilities["workspaceSymbolProvider"])
	if encRaw, ok := res.Capabilities["positionEncoding"]; ok {
		var enc string
		if json.Unmarshal(encRaw, &enc) == nil {
			enc = safeSymbolText(enc, 32)
			p.caps.positionEnc = enc
		}
	}
	return nil
}

func (p *lspProc) maxRSSBytes() int64 {
	if p.cfg.MaxRSSBytes > 0 {
		return p.cfg.MaxRSSBytes
	}
	if p.mgr != nil && p.mgr.cfg != nil && p.mgr.cfg.MaxRSSBytes > 0 {
		return p.mgr.cfg.MaxRSSBytes
	}
	return lspDefaultMaxRSSBytes
}

func (p *lspProc) rssExceeded() bool {
	if p.pid <= 0 {
		return false
	}
	rss, ok := lspProcessRSSBytes(p.pid)
	if !ok {
		return false
	}
	return rss > p.maxRSSBytes()
}

func (p *lspProc) request(ctx *symbolQueryCtx, method string, params any) (json.RawMessage, error) {
	if ctx == nil {
		return nil, errLSPFailed
	}
	if ctx.cancelled() || ctx.stopped() {
		return nil, errLSPCancelled
	}
	timeout := time.Duration(p.cfg.RequestTimeoutMs) * time.Millisecond
	if !ctx.deadline.IsZero() {
		rem := time.Until(ctx.deadline)
		if rem <= 0 {
			return nil, errLSPTimeout
		}
		if rem < timeout {
			timeout = rem
		}
	}
	if timeout <= 0 {
		return nil, errLSPTimeout
	}
	p.touchActivity()
	raw, err := p.roundTrip(ctx, method, params, timeout, true)
	if err != nil {
		return nil, err
	}
	p.touchActivity()
	if p.rssExceeded() {
		return nil, errLSPFailed
	}
	return raw, nil
}
