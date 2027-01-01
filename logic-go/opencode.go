package logic

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func fixtureDefaultAgents() []AdapterAgentInfo {
	return []AdapterAgentInfo{
		{ID: "build", Name: "Build", Mode: "primary", Description: "Default coding agent"},
		{ID: "planner", Name: "Planner", Mode: "primary", Description: "Plan changes before editing"},
		{ID: "explore", Name: "Explore", Mode: "subagent", Description: "Read-only exploration", Hidden: true},
		{ID: "general", Name: "General", Mode: "subagent", Description: "General subagent", Hidden: true},
	}
}

func fixtureDefaultProviders() []AdapterProviderInfo {
	return []AdapterProviderInfo{
		{ID: "openai", Name: "OpenAI"},
		{ID: "anthropic", Name: "Anthropic"},
	}
}

func fixtureDefaultModels() []AdapterModelInfo {
	return []AdapterModelInfo{
		{ID: "gpt-5", ModelID: "gpt-5", ProviderID: "openai", Name: "GPT-5",
			Variants: []string{"low", "medium", "high"}, Status: "active", Enabled: true,
			ContextLimit: 128000},
		{ID: "claude-sonnet-4", ModelID: "claude-sonnet-4", ProviderID: "anthropic",
			Name: "Claude Sonnet 4", Variants: []string{"low", "high"},
			Status: "active", Enabled: true, ContextLimit: 200000},
	}
}

type OpenCodeAdapterOptions struct {
	FixturePath        string
	URL                string
	TokenEnv           string
	workRoot           string
	restoreSessions    []string
	reattachDelayMs    int
	ManifestPath       string
	SupervisorPath     string
	RuntimeKind        string
	Image              string
	MountsExtra        string
	ContainerTimeoutMs int
	MountsFixture      string
}

type fixtureAdapter struct {
	name          string
	events        []OpenCodeEvent
	extraSessions map[string]bool
	created       map[string]bool
	deleted       map[string]bool
	agents        []AdapterAgentInfo
	providers     []AdapterProviderInfo
	models        []AdapterModelInfo
	emit          func(OpenCodeEvent)
	mu            sync.Mutex
	calls         int
}

func newFixtureAdapter(path string) (*fixtureAdapter, error) {
	return newFixtureAdapterWithOptions(path, "fake-opencode", nil)
}

func newFixtureAdapterWithOptions(path, name string, extraSessions []string) (*fixtureAdapter, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open opencode fixture: %s", StrerrorLike(err))
	}
	defer f.Close()
	events := []OpenCodeEvent{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return nil, fmt.Errorf("opencode fixture line %d: invalid JSON: %s", lineNo, TruncBytes(err.Error(), 120))
		}
		ev := OpenCodeEventFromMap(raw)
		if ev.Type == "" {
			return nil, fmt.Errorf("opencode fixture line %d: missing event type", lineNo)
		}
		events = append(events, ev)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("cannot read opencode fixture: %s", StrerrorLike(err))
	}
	if name == "" {
		name = "fake-opencode"
	}
	extra := make(map[string]bool)
	for _, sid := range extraSessions {
		if sid != "" {
			extra[sid] = true
		}
	}
	return &fixtureAdapter{
		name: name, events: events, extraSessions: extra,
		created: make(map[string]bool), deleted: make(map[string]bool),
		agents: fixtureDefaultAgents(), providers: fixtureDefaultProviders(), models: fixtureDefaultModels(),
	}, nil
}

func (a *fixtureAdapter) Name() string                   { return a.name }
func (a *fixtureAdapter) InitialEvents() []OpenCodeEvent { return a.events }
func (a *fixtureAdapter) Start(emit func(OpenCodeEvent)) {
	a.mu.Lock()
	a.emit = emit
	a.mu.Unlock()
}
func (a *fixtureAdapter) Close() {}
func (a *fixtureAdapter) CallCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

func (a *fixtureAdapter) CreateSession(title, agent string) (AdapterResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if title == "" {
		title = "New session"
	}
	if agent == "" {
		agent = "build"
	}
	sid := fmt.Sprintf("ses_created_%d", a.calls)
	if a.created != nil {
		a.created[sid] = true
	}
	return AdapterResult{
		Adapter: a.name, Action: "session.create",
		SessionID: sid, Title: title, Agent: agent,
	}, nil
}

func (a *fixtureAdapter) sessionKnownLocked(sessionID string) bool {
	if sessionID == "" || (a.deleted != nil && a.deleted[sessionID]) {
		return false
	}
	if a.created != nil && a.created[sessionID] {
		return true
	}
	if a.extraSessions[sessionID] {
		return true
	}
	for _, ev := range a.events {
		if OpenCodeEventSessionID(ev) == sessionID {
			return true
		}
	}
	return false
}

func (a *fixtureAdapter) AttachSession(sessionID string) (AdapterResult, []OpenCodeEvent, error) {
	a.mu.Lock()
	a.calls++
	known := a.sessionKnownLocked(sessionID)
	a.mu.Unlock()
	if sessionID == "" || known == false {
		return AdapterResult{}, nil, fmt.Errorf("%w: %s",
			ErrOpenCodeSessionNotFound, TruncBytes(sessionID, 120))
	}
	events := []OpenCodeEvent{}
	title := ""
	agent := ""
	modelID := ""
	provider := ""
	variant := ""
	for _, ev := range a.events {
		if OpenCodeEventSessionID(ev) != sessionID {
			continue
		}
		events = append(events, ev)
		if title == "" && (ev.Type == "session.created" || ev.Type == "session.renamed" ||
			ev.Type == "session.updated") {
			title = GetStr(ev.Data, "title")
		}
		switch ev.Type {
		case "session.created", "session.updated":
			if a := SanitizeCatalogText(GetStr(ev.Data, "agent"),
				MaxOpenCodeCatalogID); a != "" {
				agent = a
			}
		case "session.agent.selected":
			if a := SanitizeCatalogText(GetStr(ev.Data, "agent"),
				MaxOpenCodeCatalogID); a != "" {
				agent = a
			}
		}
		if ref, ok := ExternalModelRefFromData(ev.Data); ok &&
			(ev.Type == "session.created" || ev.Type == "session.updated" ||
				ev.Type == "session.model.selected") {
			modelID = ref.ID
			provider = ref.ProviderID
			variant = ref.Variant
		}
	}
	if title == "" {
		title = sessionID
	}
	hasCreated := false
	for _, ev := range events {
		if ev.Type == "session.created" {
			hasCreated = true
			break
		}
	}
	if hasCreated == false {
		events = append([]OpenCodeEvent{{
			Type: "session.created",
			Data: map[string]any{"sessionID": sessionID, "title": title},
		}}, events...)
	}
	return AdapterResult{
		Adapter: a.name, Action: "session.attach", SessionID: sessionID, Title: title,
		Agent: agent, Model: modelID, Provider: provider, Variant: variant,
	}, events, nil
}

func fixtureEventReferencesMessage(ev OpenCodeEvent, messageID string) bool {
	if messageID == "" || ev.Data == nil {
		return false
	}
	for _, key := range []string{"assistantMessageID", "messageID", "inboxID", "inboxId"} {
		if GetStr(ev.Data, key) == messageID {
			return true
		}
	}
	return false
}

// RevertMessage emulates opencode's revert-to-message for fixture-backed host
// tests: the server history after commit is the fixture's session events
// before the clicked message, which the service replays into a fresh view.
func (a *fixtureAdapter) RevertMessage(sessionID, messageID string) ([]OpenCodeEvent, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if sessionID == "" || !a.sessionKnownLocked(sessionID) {
		return nil, fmt.Errorf("%w: %s", ErrOpenCodeSessionNotFound,
			TruncBytes(sessionID, 120))
	}
	cut := -1
	for i, ev := range a.events {
		if OpenCodeEventSessionID(ev) != sessionID {
			continue
		}
		if fixtureEventReferencesMessage(ev, messageID) {
			cut = i
			break
		}
	}
	if cut < 0 {
		return nil, fmt.Errorf("%w: %s", ErrOpenCodeMessageNotFound,
			TruncBytes(messageID, 120))
	}
	events := []OpenCodeEvent{}
	for i, ev := range a.events {
		if i >= cut {
			break
		}
		if OpenCodeEventSessionID(ev) == sessionID {
			events = append(events, ev)
		}
	}
	return events, nil
}

// ActiveSessions derives fixture live status from session.status /
// session.execution events in order (last event wins).
func (a *fixtureAdapter) ActiveSessions() (map[string]bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]bool{}
	for _, ev := range a.events {
		sid := OpenCodeEventSessionID(ev)
		if sid == "" {
			continue
		}
		switch ev.Type {
		case "session.status":
			if st, ok := MapGet(ev.Data, "status"); ok {
				t := strings.ToLower(GetStr(st, "type"))
				if t == "busy" || t == "running" {
					out[sid] = true
				} else if t == "idle" {
					delete(out, sid)
				}
			}
		case "session.execution.started":
			out[sid] = true
		case "session.execution.succeeded", "session.execution.failed",
			"session.execution.interrupted", "session.idle":
			delete(out, sid)
		}
	}
	return out, nil
}

// ListSessions returns bounded metadata for every stored fixture session,
// including sessions that are not currently open as views. It never starts a
// server or container.
func (a *fixtureAdapter) ListSessions(limit int) ([]AdapterSessionInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if limit <= 0 || limit > MaxCodeSessionList {
		limit = MaxCodeSessionList
	}
	seen := map[string]bool{}
	order := []string{}
	titles := map[string]string{}
	agents := map[string]string{}
	parents := map[string]string{}
	models := map[string]AdapterModelRef{}
	for _, ev := range a.events {
		sid := OpenCodeEventSessionID(ev)
		if sid == "" || (a.deleted != nil && a.deleted[sid]) {
			continue
		}
		if seen[sid] == false {
			seen[sid] = true
			order = append(order, sid)
		}
		switch ev.Type {
		case "session.created", "session.renamed", "session.updated":
			if t := GetStr(ev.Data, "title"); t != "" {
				titles[sid] = SanitizeCatalogText(t, 240)
			}
			if p := GetStr(ev.Data, "parentID"); p != "" {
				parents[sid] = p
			}
			if ag := SanitizeCatalogText(GetStr(ev.Data, "agent"), MaxOpenCodeCatalogID); ag != "" {
				agents[sid] = ag
			}
		case "session.agent.selected":
			if ag := SanitizeCatalogText(GetStr(ev.Data, "agent"), MaxOpenCodeCatalogID); ag != "" {
				agents[sid] = ag
			}
		}
		if ref, ok := ExternalModelRefFromData(ev.Data); ok &&
			(ev.Type == "session.created" || ev.Type == "session.updated" ||
				ev.Type == "session.model.selected") {
			models[sid] = ref
		}
	}
	for sid := range a.created {
		if sid == "" || (a.deleted != nil && a.deleted[sid]) || seen[sid] {
			continue
		}
		seen[sid] = true
		order = append(order, sid)
	}
	for sid := range a.extraSessions {
		if sid == "" || (a.deleted != nil && a.deleted[sid]) || seen[sid] {
			continue
		}
		seen[sid] = true
		order = append(order, sid)
	}
	sort.Strings(order)
	out := make([]AdapterSessionInfo, 0, len(order))
	for _, sid := range order {
		title := titles[sid]
		if title == "" {
			title = sid
		}
		ref := models[sid]
		out = append(out, AdapterSessionInfo{
			SessionID: sid, ParentID: parents[sid], Title: title,
			Agent: agents[sid], Model: ref.ID, Provider: ref.ProviderID,
			Variant: ref.Variant,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (a *fixtureAdapter) DeleteSession(sessionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if a.sessionKnownLocked(sessionID) == false {
		return fmt.Errorf("%w: %s", ErrOpenCodeSessionNotFound,
			TruncBytes(sessionID, 120))
	}
	if a.deleted == nil {
		a.deleted = make(map[string]bool)
	}
	a.deleted[sessionID] = true
	delete(a.created, sessionID)
	delete(a.extraSessions, sessionID)
	return nil
}

func (a *fixtureAdapter) Diagnostics() map[string]any {
	return map[string]any{
		"state":          "ok",
		"last_error":     "",
		"sse_state":      "not_applicable",
		"sse_reconnects": 0,
	}
}

func (a *fixtureAdapter) Prompt(sessionID, text, delivery string) (AdapterResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if delivery == "" {
		delivery = "queue"
	}
	return AdapterResult{
		Adapter: a.name, Action: "session.prompt", SessionID: sessionID,
		SubmissionID: fmt.Sprintf("fake-inbox-%d", a.calls), Delivery: delivery,
	}, nil
}

func (a *fixtureAdapter) Interrupt(sessionID string) (AdapterResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	yes := true
	return AdapterResult{
		Adapter: a.name, Action: "session.interrupt", SessionID: sessionID,
		Interrupted: &yes,
	}, nil
}

func (a *fixtureAdapter) AnswerPermission(sessionID, requestID, decision string) (AdapterResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return AdapterResult{
		Adapter: a.name, Action: "permission.reply", SessionID: sessionID,
		RequestID: requestID, Decision: decision,
	}, nil
}

func (a *fixtureAdapter) AnswerQuestion(sessionID, formID string, answer map[string]any, cancel bool) (AdapterResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	action := "session.form.reply"
	if cancel {
		action = "session.form.cancel"
	}
	return AdapterResult{
		Adapter: a.name, Action: action, SessionID: sessionID,
		RequestID: formID, Answer: answer,
	}, nil
}

func (a *fixtureAdapter) ListAgents() ([]AdapterAgentInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return CopyAdapterAgents(a.agents), nil
}

func (a *fixtureAdapter) ListModels() ([]AdapterModelInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return CopyAdapterModels(a.models), nil
}

func (a *fixtureAdapter) ListProviders() ([]AdapterProviderInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return CopyAdapterProviders(a.providers), nil
}

func (a *fixtureAdapter) ListProviderModels(providerID string) ([]AdapterModelInfo, error) {
	providerID = SanitizeCatalogText(providerID, MaxOpenCodeCatalogID)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if providerID == "" {
		return []AdapterModelInfo{}, nil
	}
	out := make([]AdapterModelInfo, 0)
	for _, m := range a.models {
		if m.ProviderID == providerID {
			out = append(out, m)
		}
	}
	return CopyAdapterModelsLimit(out, MaxOpenCodeProviderModels), nil
}

func (a *fixtureAdapter) SwitchAgent(sessionID, agent string) (AdapterResult, error) {
	agent = SanitizeCatalogText(agent, MaxOpenCodeCatalogID)
	if agent == "" {
		return AdapterResult{}, fmt.Errorf("%w: empty agent", ErrOpenCodeAgentNotFound)
	}
	a.mu.Lock()
	a.calls++
	if a.sessionKnownLocked(sessionID) == false {
		a.mu.Unlock()
		return AdapterResult{}, fmt.Errorf("%w: %s",
			ErrOpenCodeSessionNotFound, TruncBytes(sessionID, 120))
	}
	found := false
	for _, ai := range a.agents {
		if ai.ID == agent {
			found = true
			break
		}
	}
	if found == false {
		a.mu.Unlock()
		return AdapterResult{}, fmt.Errorf("%w: %s", ErrOpenCodeAgentNotFound, agent)
	}
	emit := a.emit
	name := a.name
	a.mu.Unlock()
	if emit != nil {
		emit(OpenCodeEvent{Type: "session.agent.selected", Data: map[string]any{
			"sessionID": sessionID, "agent": agent,
		}})
	}
	return AdapterResult{
		Adapter: name, Action: "session.agent", SessionID: sessionID, Agent: agent,
	}, nil
}

func (a *fixtureAdapter) SwitchModel(sessionID string, model AdapterModelRef) (AdapterResult, error) {
	model.ID = SanitizeCatalogText(model.EffectiveID(), MaxOpenCodeCatalogID)
	model.ProviderID = SanitizeCatalogText(model.ProviderID, MaxOpenCodeCatalogID)
	model.Variant = SanitizeCatalogText(model.Variant, 64)
	a.mu.Lock()
	a.calls++
	if a.sessionKnownLocked(sessionID) == false {
		a.mu.Unlock()
		return AdapterResult{}, fmt.Errorf("%w: %s",
			ErrOpenCodeSessionNotFound, TruncBytes(sessionID, 120))
	}
	var matched *AdapterModelInfo
	for i := range a.models {
		m := &a.models[i]
		if m.ID == model.ID && (model.ProviderID == "" || m.ProviderID == model.ProviderID) {
			matched = m
			break
		}
	}
	if matched == nil {
		a.mu.Unlock()
		return AdapterResult{}, fmt.Errorf("%w: %s/%s",
			ErrOpenCodeModelNotFound, TruncBytes(model.ProviderID, 64),
			TruncBytes(model.ID, 64))
	}
	if matched.ProviderID != model.ProviderID {
		if model.ProviderID == "" {
			model.ProviderID = matched.ProviderID
		}
	}
	if model.Variant != "" {
		ok := false
		for _, v := range matched.Variants {
			if v == model.Variant {
				ok = true
				break
			}
		}
		if ok == false {
			a.mu.Unlock()
			return AdapterResult{}, fmt.Errorf("%w: %s", ErrOpenCodeVariantUnsupported,
				TruncBytes(model.Variant, 64))
		}
	}
	model.ID = matched.ID
	model.ProviderID = matched.ProviderID
	emit := a.emit
	name := a.name
	a.mu.Unlock()
	if emit != nil {
		emit(OpenCodeEvent{Type: "session.model.selected", Data: map[string]any{
			"sessionID": sessionID,
			"model": map[string]any{
				"id": model.ID, "providerID": model.ProviderID, "variant": model.Variant,
			},
		}})
	}
	return AdapterResult{
		Adapter: name, Action: "session.model", SessionID: sessionID,
		Model: model.ID, Provider: model.ProviderID, Variant: model.Variant,
	}, nil
}

func newOpenCodeAdapter(opts OpenCodeAdapterOptions) (OpenCodeAdapter, error) {
	if opts.FixturePath != "" && opts.URL != "" {
		return nil, fmt.Errorf("choose one of --opencode-fixture or --opencode-url")
	}
	if opts.FixturePath != "" {
		a, err := newFixtureAdapter(opts.FixturePath)
		if err != nil {
			return nil, err
		}
		return a, nil
	}
	if opts.URL != "" {
		return newHTTPOpenCodeAdapter(opts.URL, opts.TokenEnv, opts.workRoot, opts.restoreSessions,
			opts.reattachDelayMs)
	}
	return nil, nil
}

func (s *contextService) configureAdapter(opts OpenCodeAdapterOptions) error {
	if opts.workRoot == "" && s.core != nil {
		opts.workRoot = s.core.WorkRoot
	}
	if len(opts.restoreSessions) == 0 {
		opts.restoreSessions = s.restoredPendingSessions()
	}
	opts.reattachDelayMs = int(s.reattachDelay / time.Millisecond)
	if opts.ManifestPath != "" {
		return s.configureManifestAdapters(opts)
	}
	a, err := newOpenCodeAdapter(opts)
	if err != nil {
		return err
	}
	if a == nil {
		if s.restoreLoaded {
			s.markRestoredUnconfigured()
		}
		return nil
	}
	reg := newAdapterRegistry()
	reg.primary = legacyPrimaryAdapterID
	entry := &adapterEntry{
		ID: legacyPrimaryAdapterID, Name: a.Name(), Adapter: a,
		Legacy: true, ReattachDelay: s.reattachDelay,
	}
	reg.add(entry)
	s.adapters = reg
	s.seedAdapterModelLimits(entry)
	s.vm.adapterName = a.Name()
	s.extEvents = newExternalEventQueue()
	emit := s.adapterEmitFunc(legacyPrimaryAdapterID)
	if s.restoreLoaded {
		if err := s.rebindRestoredExternalAdapters(); err != nil {
			return err
		}
		restored := s.restoredPendingSessionsFor(legacyPrimaryAdapterID)
		if len(restored) > 0 {
			if h, ok := a.(restoringOpenCodeAdapter); ok {
				s.startRestoredHTTPAdapter(h, legacyPrimaryAdapterID, restored, emit)
			} else {
				a.Start(emit)
				s.scheduleFixtureReattach(legacyPrimaryAdapterID, a, restored, emit, s.reattachDelay)
			}
			s.scheduleAdapterReattachTimeout(legacyPrimaryAdapterID)
		} else {
			a.Start(emit)
		}
	} else {
		initial := a.InitialEvents()
		for _, ev := range initial {
			ev.AdapterID = legacyPrimaryAdapterID
			s.applyOpenCodeEvent(ev, false)
		}
		a.Start(emit)
	}
	return nil
}

func (s *contextService) handleExternalEvent(ev OpenCodeEvent) {
	s.applyExternalEventBatch([]OpenCodeEvent{ev})
}

func (s *contextService) handleExternalEventBatch() {
	if s.extEvents == nil {
		return
	}
	window := time.Duration(externalEventBatchWindow) * time.Millisecond
	events := s.extEvents.drain(externalEventBatchMax, window)
	if len(events) == 0 {
		return
	}
	s.applyExternalEventBatch(events)
}

// handleExternalEventBatchNonBlocking drains already-queued adapter events
// without sleeping in the serialized service loop and defers the coalesced
// snapshot publish to a timer handled by the event-loop select. Requests such
// as view-scroll/typing are never stuck behind the coalescing window.
func (s *contextService) handleExternalEventBatchNonBlocking() {
	if s.extEvents == nil {
		return
	}
	events := s.extEvents.drain(externalEventBatchMax, 0)
	if len(events) == 0 {
		return
	}
	s.applyExternalEventBatchDeferred(events)
}

func (s *contextService) extPublishTimerCh() <-chan time.Time {
	return s.extPublishCh
}

// externalBackgroundPublishMs is the coalescing window for delta-only stream
// updates targeting a Code view that is not shown in any pane. Keeping hidden
// sessions' line counts/status fresh at ~8 Hz avoids full redraw/publish churn
// while focused or visible Code panes keep the frame-scale batch window.
const externalBackgroundPublishMs = 120

func (s *contextService) externalPublishDelay(viewID string) time.Duration {
	base := time.Duration(externalEventBatchWindow) * time.Millisecond
	if viewID == "" || s.vm == nil {
		return base
	}
	if rec := s.vm.byID[viewID]; rec == nil || s.vm.paneShowingView(viewID) == nil {
		return time.Duration(externalBackgroundPublishMs) * time.Millisecond
	}
	return base
}

func (s *contextService) scheduleExternalPublish(audit *auditMeta) {
	s.scheduleExternalPublishDelta(audit, "", false)
}

func (s *contextService) scheduleExternalPublishDelta(audit *auditMeta, deltaViewID string, deltaOK bool) {
	if audit != nil && (audit.Source != "" || audit.Actor != "") {
		s.extPublishAudit = audit
	}
	if deltaOK == false || deltaViewID == "" {
		deltaViewID = ""
		deltaOK = false
	}
	if s.extPublishTimer == nil {
		s.extPublishDeltaView = deltaViewID
		s.extPublishDeltaOK = deltaOK
	} else if deltaOK == false || s.extPublishDeltaOK == false ||
		s.extPublishDeltaView != deltaViewID {
		// A mix of changed views/events still needs the authoritative full
		// snapshot; only a batch of deltas confined to one entry is compacted.
		s.extPublishDeltaView = ""
		s.extPublishDeltaOK = false
	}
	s.extPublishPending = true
	if s.extPublishTimer == nil {
		s.extPublishTimer = time.NewTimer(s.externalPublishDelay(deltaViewID))
		s.extPublishCh = s.extPublishTimer.C
	}
}

func (s *contextService) stopExtPublishTimer() {
	if s.extPublishTimer != nil {
		if !s.extPublishTimer.Stop() {
			select {
			case <-s.extPublishTimer.C:
			default:
			}
		}
		s.extPublishTimer = nil
		s.extPublishCh = nil
	}
}

func (s *contextService) flushExternalPublish() {
	s.stopExtPublishTimer()
	if !s.extPublishPending {
		return
	}
	audit := s.extPublishAudit
	deltaViewID := ""
	if s.extPublishDeltaOK {
		deltaViewID = s.extPublishDeltaView
	}
	s.extPublishPending = false
	s.extPublishAudit = nil
	s.extPublishDeltaView = ""
	s.extPublishDeltaOK = false
	snap := s.makeSnapshot(audit)
	snap.deltaViewID = deltaViewID
	s.publish(snap)
}

// externalDeltaTargetViewID classifies a stream delta event before it is
// applied. Only existing external views are eligible for compact update-event
// deltas; events that create/replace views or change focus/status keep the
// authoritative full snapshot path.
func (s *contextService) externalDeltaTargetViewID(ev OpenCodeEvent) (string, bool) {
	switch ev.Type {
	case "session.text.delta", "session.reasoning.delta", "session.tool.input.delta":
	default:
		return "", false
	}
	if s.vm == nil {
		return "", false
	}
	adapterID := ev.AdapterID
	if adapterID == "" {
		adapterID = s.primaryAdapterID()
	}
	data := ev.Data
	sessionID := GetStr(data, "sessionID")
	if sessionID == "" {
		sessionID = GetStr(data, "sessionId")
	}
	if sessionID == "" {
		return "", false
	}
	rec := s.vm.findExternal(adapterID, sessionID)
	if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
		return "", false
	}
	return rec.ID, true
}

// applyExternalEventBatchDeferred applies events in order without blocking the
// serialized loop on additional arrivals; a single coalesced snapshot publish
// is scheduled for the batch window. Reattach controls remain publication
// barriers and force any pending snapshot out before the transition.
func (s *contextService) applyExternalEventBatchDeferred(events []OpenCodeEvent) {
	changed := false
	var lastAudit *auditMeta
	deltaViewID := ""
	deltaOK := len(events) > 0
	s.extBatchDepth++
	defer func() { s.extBatchDepth-- }()
	flush := func() {
		if !changed {
			return
		}
		s.flushExternalPendingTexts()
		s.scheduleExternalPublishDelta(lastAudit, deltaViewID, deltaOK)
		changed = false
		lastAudit = nil
		deltaViewID = ""
		deltaOK = false
	}
	for i := range events {
		ev := events[i]
		if ev.AdapterID == "" {
			ev.AdapterID = s.primaryAdapterID()
		}
		if strings.HasPrefix(ev.Type, "__reattach.") {
			deltaOK = false
			deltaViewID = ""
			flush()
			s.flushExternalPublish()
			if audit, ch := s.applyReattachControl(ev); ch {
				snap := s.makeSnapshot(audit)
				s.publish(snap)
			}
			continue
		}
		if deltaOK {
			if vid, ok := s.externalDeltaTargetViewID(ev); ok && (deltaViewID == "" || deltaViewID == vid) {
				deltaViewID = vid
			} else {
				deltaOK = false
				deltaViewID = ""
			}
		}
		if s.applyOpenCodeEvent(ev, true) {
			changed = true
			lastAudit = &auditMeta{Source: "opencode", Actor: "adapter:" + s.adapterDisplayNameForID(ev.AdapterID)}
		}
	}
	flush()
}

// applyExternalEventBatch applies every event in order (preserving per-event
// seq increments for determinism) and publishes one coalesced snapshot for the
// whole batch when any event changed state. Audit carries the last changed
// event's source/actor. Control __reattach.* events are applied in order; only
// the batch's final state is published.
func (s *contextService) applyExternalEventBatch(events []OpenCodeEvent) {
	changed := false
	var lastAudit *auditMeta
	s.extBatchDepth++
	defer func() { s.extBatchDepth-- }()
	flush := func() {
		if changed == false {
			return
		}
		s.flushExternalPendingTexts()
		snap := s.makeSnapshot(lastAudit)
		s.publish(snap)
		changed = false
		lastAudit = nil
	}
	for i := range events {
		ev := events[i]
		if ev.AdapterID == "" {
			ev.AdapterID = s.primaryAdapterID()
		}
		if strings.HasPrefix(ev.Type, "__reattach.") {
			// Reattach controls are publication barriers: a pending replay
			// snapshot is observable before the attached/error transition.
			flush()
			if audit, ch := s.applyReattachControl(ev); ch {
				snap := s.makeSnapshot(audit)
				s.publish(snap)
			}
			continue
		}
		if s.applyOpenCodeEvent(ev, true) {
			changed = true
			lastAudit = &auditMeta{Source: "opencode", Actor: "adapter:" + s.adapterDisplayNameForID(ev.AdapterID)}
		}
	}
	flush()
}

/* ------------------------------------------------------------------------- */
/* External-line view state */

type externalDiffLine struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Line int    `json:"line,omitempty"`
}

type externalPart struct {
	ID          string             `json:"id"`
	Type        string             `json:"type"`
	Path        string             `json:"path,omitempty"`
	Line        int                `json:"line,omitempty"`
	Diff        []externalDiffLine `json:"diff,omitempty"`
	Additions   int                `json:"additions,omitempty"`
	Deletions   int                `json:"deletions,omitempty"`
	Hunks       int                `json:"hunks,omitempty"`
	Text        string             `json:"text,omitempty"`
	Tool        string             `json:"tool,omitempty"`
	Status      string             `json:"status,omitempty"`
	Input       any                `json:"input,omitempty"`
	Output      string             `json:"output,omitempty"`
	Error       string             `json:"error,omitempty"`
	Description string             `json:"description,omitempty"`
	Metadata    any                `json:"metadata,omitempty"`
	Time        int64              `json:"time,omitempty"`
	// Per-message historical metadata for the Code transcript meta rows:
	// Agent on user messages, Model/Variant on assistant messages. Runtime
	// captures them at message creation so later session switches never
	// rewrite earlier metadata rows.
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Variant string `json:"variant,omitempty"`

	lineAuto     bool
	childSession string
	// laneStatus mirrors a subagent child's live lane status on the parent
	// tool part (Bred updates the Task/Subsession line mark in place), and
	// lanePrompt marks the user message seeded from a subagent tool's prompt.
	laneStatus string
	lanePrompt bool

	// Cache/revision bookkeeping (never serialized). gen/textGen identify the
	// exact part state an external-row cache block was built from; appendOnly
	// marks a running delta-append sequence over Text so the row cache can
	// append only the new suffix instead of re-rendering the whole part.
	gen        uint64
	textGen    uint64
	appendOnly bool
	// pendingText batches consecutive streaming deltas into one byte slice;
	// flushExternalPendingTexts appends them to Text once per published batch
	// instead of copying the whole running text into the pending buffer first.
	// pendingBase snapshots the pre-delta Text so a non-delta event that
	// overwrites Text in the same batch wins over pending deltas.
	pendingText        []byte
	pendingBase        string
	appendStartTextGen uint64
	dirtyQueued        bool

	// Parsed/latest rendered Markdown cache for assistant text rows. Keyed by
	// the exact source text and wrap width so repeated snapshot/window reads
	// and width toggles avoid reparsing unchanged Markdown; stale entries are
	// replaced on text change.
	mdDocText       string
	mdDoc           *mdDocument
	mdRenderedText  string
	mdRenderedWidth int
	mdRendered      *mdRendered
	mdWidths        map[int]*mdRendered
	mdWidthOrder    []int

	// Settled Code question transcript record (Type "question-record"):
	// display-only history row data, never serialized to restore.
	question       *externalQuestion
	questionStatus string

	// messageID associates assistant parts (text/reasoning/tool/etc.) with the
	// server message that owns them; user parts use their inbox/message id.
	// Used by the Code context-menu View JSON action; runtime-only.
	messageID string
}

type externalPermission struct {
	ID        string   `json:"id"`
	Action    string   `json:"action"`
	Resources []string `json:"resources,omitempty"`
	Save      []string `json:"save,omitempty"`
	CallID    string   `json:"call_id,omitempty"`
	Metadata  any      `json:"metadata,omitempty"`
}

type externalQuestionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type externalQuestionField struct {
	Key      string                   `json:"key"`
	Header   string                   `json:"header,omitempty"`
	Question string                   `json:"question,omitempty"`
	Custom   bool                     `json:"custom,omitempty"`
	Multiple bool                     `json:"multiple,omitempty"`
	Options  []externalQuestionOption `json:"options,omitempty"`
}

type externalQuestion struct {
	ID      string                  `json:"id"`
	Title   string                  `json:"title,omitempty"`
	Fields  []externalQuestionField `json:"fields"`
	Session string                  `json:"session_id"`
}

type externalQueuedPrompt struct {
	InboxID string `json:"inbox_id"`
	Text    string `json:"text"`
	Time    int64  `json:"time,omitempty"`
	Agent   string `json:"agent,omitempty"`
}

type externalPromptPayload struct {
	Active    bool                   `json:"active"`
	Last      string                 `json:"last"`
	LastID    string                 `json:"last_id,omitempty"`
	LastAgent string                 `json:"last_agent,omitempty"`
	Queued    []externalQueuedPrompt `json:"queued"`
	Blocked   string                 `json:"blocked,omitempty"`
}

type externalViewState struct {
	Adapter         string `json:"adapter"`
	AdapterID       string `json:"adapter_id,omitempty"`
	BufferID        string `json:"buffer_id,omitempty"`
	ContainerRef    string `json:"container_ref,omitempty"`
	SessionID       string `json:"session_id"`
	ParentSessionID string `json:"parent_session_id"`
	Lane            string `json:"lane"`
	LaneKind        string `json:"lane_kind"`
	Title           string `json:"title"`
	Agent           string `json:"agent,omitempty"`
	Model           string `json:"model,omitempty"`
	Provider        string `json:"provider,omitempty"`
	Variant         string `json:"variant,omitempty"`
	Thinking        string `json:"thinking,omitempty"`
	// SubagentsFilter is the persisted per-Code-buffer Assist lane filter:
	// "active" shows running-only lanes, empty/omitted shows all lanes. It is
	// stored on the root Code session's external view so it survives restart.
	SubagentsFilter string `json:"subagents_filter,omitempty"`
	Status          string `json:"status"`
	// LastTurn records the outcome of the last completed turn ("ok",
	// "stopped"), so the sessions list can keep a done tick after the user
	// has read a session. Cleared when the next turn starts or fails.
	LastTurn          string                `json:"last_turn,omitempty"`
	Error             string                `json:"error,omitempty"`
	Reattach          string                `json:"reattach,omitempty"`
	Parts             []*externalPart       `json:"parts"`
	Permissions       []externalPermission  `json:"permissions"`
	PendingPermission *externalPermission   `json:"pending_permission,omitempty"`
	Questions         []externalQuestion    `json:"questions"`
	PendingQuestion   *externalQuestion     `json:"pending_question,omitempty"`
	Prompt            externalPromptPayload `json:"prompt"`
	LastTokens        int64                 `json:"last_tokens,omitempty"`
	ContextLimit      int64                 `json:"context_limit,omitempty"`
	// Transient provider retry state (opencode session.retry.scheduled /
	// session.status retry). Displayed in the Code status strip, not as
	// permanent transcript rows, and never persisted to restore.
	RetryAttempt int    `json:"retry_attempt,omitempty"`
	RetryMessage string `json:"retry_message,omitempty"`
	// NetStale marks a container-backed view whose container was spawned
	// under an older host network identity (Docker bakes /etc/resolv.conf at
	// container start). Cleared when the container is respawned.
	NetStale bool `json:"net_stale,omitempty"`

	contextModelKey string
	adapterRef      string
	bufferWork      string
	mountRefs       []string
	restoreError    string
	partIdx         map[string]int
	toolNames       map[string]string
	toolInputs      map[string]any
	toolStreaming   map[string]bool
	toolFragments   map[string]string
	heldPrompts     map[string]string
	heldPromptAt    map[string]int64
	heldPromptAgent map[string]string
	toolDetailState map[string]int8
	noteDetailState map[string]int8

	// Incremented on transcript part structure or content mutations so
	// unchanged snapshots can skip the full part/block sync loop and reuse
	// derived preview/open-file caches.
	partsRev        uint64
	partsContentRev uint64
	previewFirst    string
	previewLast     string
	previewRev      uint64
	previewValid    bool
	previewPartsLen int
	openPart        *externalPart
	openPartRev     uint64
	openPartValid   bool
	openPartLen     int
	// activeCompaction links started/ended/failed events of one compaction
	// cycle onto a single replaceable transcript row.
	activeCompaction string
	stopped          bool

	// activeErrorPart links the transient external error state to its
	// chronological transcript error part. Cleared when the session resumes
	// activity; the historical part stays in the transcript.
	activeErrorPart string

	// Runtime-only local opencode.db transcript seed reconciliation state
	// (never serialized/persisted). When set, later HTTP history replay events
	// for older messages are inserted in chronological order and unseen seeded
	// parts can be reconciled against the authoritative replay.
	seedReconcile  bool
	seedPartOrders map[string]openCodeSeedOrder
	seedInitial    map[string]bool
	seedSeen       map[string]bool

	// Turn-end waiting state for attention: a main session that finished a
	// turn and is waiting on the user (ready) or that ended on an unrecovered
	// failed tool call (tool-error). Cleared when the session becomes busy,
	// the user acts, or an error/reattach state takes over. Never persisted;
	// derived from live/replay transitions.
	awaitingUser     bool
	awaitingKind     string
	awaitingPartID   string
	awaitingRowID    string
	awaitingRestored bool

	// External-stream row cursor/selection (view JSON only, never canonical
	// .state/.frame). Selection is tracked by row_id so live stream updates can
	// preserve it while the row still exists, else clamp deterministically.
	// rowExplicit distinguishes a user/restore selection from the default row-0
	// display so default views stay non-persistent across restore/reattach.
	rowCursor     int
	rowSelectedID string
	rowExplicit   bool

	// Per-view derived render cache and revision tracking (unexported).
	renderCache  *externalRenderCache
	dirtyParts   []*externalPart
	pendingParts []*externalPart
	viewGen      uint64
	// wrapCols is the pane-aware wrap width for regular message text; 0
	// disables wrapping (direct/unit use). Set by the service from pane cols.
	wrapCols int
}

func newExternalViewState(viewID, sessionID, parentID, lane, laneKind, title, agent string) *externalViewState {
	return &externalViewState{
		Adapter:         "fake-opencode",
		SessionID:       sessionID,
		ParentSessionID: parentID,
		Lane:            lane,
		LaneKind:        laneKind,
		Title:           title,
		Agent:           agent,
		Status:          "idle",
		Parts:           []*externalPart{},
		Permissions:     []externalPermission{},
		Questions:       []externalQuestion{},
		Prompt:          externalPromptPayload{Queued: []externalQueuedPrompt{}},
		partIdx:         make(map[string]int),
		toolNames:       make(map[string]string),
		toolInputs:      make(map[string]any),
		toolStreaming:   make(map[string]bool),
		toolFragments:   make(map[string]string),
		heldPrompts:     make(map[string]string),
		heldPromptAt:    make(map[string]int64),
		heldPromptAgent: make(map[string]string),
	}
}

// emptyExternalParts is the shared empty parts array emitted by negotiated
// windowed view entries. Full streamed transcripts stay in legacy view_schema
// 1 snapshots and are delivered to v2 clients through bounded windows/rows;
// shipping every part's text/input/output/diff on every snapshot made a live
// Code session response multi-megabyte.
var emptyExternalParts = []*externalPart{}

// windowedSummaryTextCap bounds prompt preview strings in negotiated windowed
// view entries. Full prompt text remains in legacy view_schema 1 snapshots,
// restore state, and the service's own model; windowed clients only display a
// compact preview/label and should not re-serialize every session's last
// prompt on each stream/scroll update.
const windowedSummaryTextCap = 240

// windowedSummary returns a shallow copy of the external state for negotiated
// windowed view entries with the heavy streamed parts omitted and long prompt
// preview text bounded. Metadata (identity, status, prompt active/blocked,
// permissions, questions) is unchanged.
func (e *externalViewState) windowedSummary() *externalViewState {
	if e == nil {
		return nil
	}
	c := *e
	c.Parts = emptyExternalParts
	if len(c.Prompt.Last) > windowedSummaryTextCap {
		c.Prompt.Last = TruncBytes(c.Prompt.Last, windowedSummaryTextCap)
	}
	if len(c.Prompt.Queued) > 0 {
		queued := make([]externalQueuedPrompt, len(c.Prompt.Queued))
		copy(queued, c.Prompt.Queued)
		for i := range queued {
			if len(queued[i].Text) > windowedSummaryTextCap {
				queued[i].Text = TruncBytes(queued[i].Text, windowedSummaryTextCap)
			}
		}
		c.Prompt.Queued = queued
	}
	return &c
}

func compactSessionMessage(raw string, max int) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	out := strings.Join(fields, " ")
	if len(out) > max {
		out = TruncBytes(out, max)
	}
	return strings.TrimSpace(out)
}

// firstAndLastMessages returns bounded one-line previews of the first user
// message and the most recent user/assistant text message in this session's
// transcript (falling back to any text part when a lane has no typed
// messages). They are derived metadata only: never persisted to restore.
func (e *externalViewState) firstAndLastMessages() (string, string) {
	if e == nil {
		return "", ""
	}
	if e.previewValid && e.previewRev == e.partsContentRev &&
		e.previewPartsLen == len(e.Parts) {
		return e.previewFirst, e.previewLast
	}
	// First = first non-empty user message, else first non-empty text message.
	// Last = last non-empty user/text message. Scan from both ends instead of
	// compacting every transcript part on each streaming delta.
	first := ""
	firstText := ""
	for _, p := range e.Parts {
		if p == nil {
			continue
		}
		switch p.Type {
		case "user":
			if text := compactSessionMessage(p.Text, 240); text != "" {
				first = text
			}
			if first != "" {
				break
			}
		case "text":
			if firstText == "" {
				firstText = compactSessionMessage(p.Text, 240)
			}
		}
		if first != "" {
			break
		}
	}
	if first == "" {
		first = firstText
	}
	last := ""
	for i := len(e.Parts) - 1; i >= 0; i-- {
		p := e.Parts[i]
		if p == nil || (p.Type != "user" && p.Type != "text") {
			continue
		}
		if text := compactSessionMessage(p.Text, 240); text != "" {
			last = text
			break
		}
	}
	if first == "" {
		first = last
	}
	if last == "" {
		last = first
	}
	e.previewFirst = first
	e.previewLast = last
	e.previewRev = e.partsContentRev
	e.previewPartsLen = len(e.Parts)
	e.previewValid = true
	return first, last
}

// settleQuestion moves one pending question into a transcript record part
// (answered/cancelled/skipped) at the current transcript position so later
// messages append after it and scrolling treats it like any other message.
func (e *externalViewState) settleQuestion(id, status string) bool {
	for i, q := range e.Questions {
		if q.ID != id {
			continue
		}
		if status == "" {
			status = "cancelled"
		}
		qcopy := q
		pid := "question-record:" + q.ID
		p := e.findPart(pid)
		if p == nil {
			p = e.upsertPart(pid, "question-record", 0)
		} else {
			e.touchPart(p)
		}
		p.question = &qcopy
		p.questionStatus = status
		e.Questions = append(e.Questions[:i], e.Questions[i+1:]...)
		e.refreshDerived()
		return true
	}
	return false
}

func (e *externalViewState) refreshDerived() {
	if e.Parts == nil {
		e.Parts = []*externalPart{}
	}
	if e.Permissions == nil {
		e.Permissions = []externalPermission{}
	}
	if e.Questions == nil {
		e.Questions = []externalQuestion{}
	}
	if e.Prompt.Queued == nil {
		e.Prompt.Queued = []externalQueuedPrompt{}
	}
	if len(e.Permissions) > 0 {
		p := e.Permissions[0]
		e.PendingPermission = &p
	} else {
		e.PendingPermission = nil
	}
	if len(e.Questions) > 0 {
		q := e.Questions[0]
		e.PendingQuestion = &q
	} else {
		e.PendingQuestion = nil
	}
	if len(e.Permissions) > 0 {
		e.Prompt.Blocked = "permission"
	} else if len(e.Questions) > 0 {
		e.Prompt.Blocked = "question"
	} else {
		e.Prompt.Blocked = ""
	}
}

// rowSelectionIndex returns the current selected row index without mutating
// selection state. A stored row_id wins when that row is still present; else
// the stored index is clamped into the current row list.
func (e *externalViewState) rowSelectionIndex(rows []viewRowItem) (int, bool) {
	n := len(rows)
	if n == 0 {
		return 0, false
	}
	if e != nil && e.rowSelectedID != "" {
		for _, r := range rows {
			if r.ID == e.rowSelectedID {
				return r.Row, true
			}
		}
	}
	idx := 0
	if e != nil {
		idx = e.rowCursor
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return idx, true
}

// reconcileRowSelection resolves and persists the selected row index/row_id
// against the current rows after stream updates or navigation.
func (e *externalViewState) reconcileRowSelection(rows []viewRowItem) (int, bool) {
	if e == nil {
		return 0, false
	}
	idx, ok := e.rowSelectionIndex(rows)
	if !ok {
		e.rowCursor = 0
		e.rowSelectedID = ""
		return 0, false
	}
	changed := e.rowCursor != idx || e.rowSelectedID != rows[idx].ID
	e.rowCursor = idx
	e.rowSelectedID = rows[idx].ID
	if changed {
		e.markSelectionChanged()
	}
	return idx, true
}

func (e *externalViewState) setRowSelection(rows []viewRowItem, idx int) bool {
	if len(rows) == 0 {
		return false
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(rows) {
		idx = len(rows) - 1
	}
	e.rowCursor = idx
	e.rowSelectedID = rows[idx].ID
	e.rowExplicit = true
	e.markSelectionChanged()
	return true
}

func externalPartSetMessageID(part *externalPart, data map[string]any) {
	if part == nil || data == nil {
		return
	}
	if mid := GetStr(data, "assistantMessageID"); mid != "" {
		part.messageID = mid
	}
}

func (e *externalViewState) upsertPart(id, typ string, created int64) *externalPart {
	if e.partIdx == nil {
		e.partIdx = make(map[string]int)
	}
	if e.seedReconcile {
		if e.seedSeen == nil {
			e.seedSeen = make(map[string]bool)
		}
		e.seedSeen[id] = true
	}
	// Real transcript work (text/tool/reasoning/note/inbox) proves a pending
	// retry wait is over (Bred clearRetry); drop the transient status.
	e.clearRetry()
	if typ != "error" {
		// Any real transcript activity means a previous execution/reattach
		// error is no longer active. Keep its chronological transcript part.
		e.clearActiveError()
		// New work also ends any previous turn-end waiting state; a later
		// idle/completion transition re-derives it from the new transcript.
		// Reattach history replay is historical, not new work: preserve a
		// restored ready/tool-error item until attach settles.
		if !(e.Reattach == "pending" && e.awaitingRestored) {
			e.clearAwaitingUser()
		}
	}
	if idx, ok := e.partIdx[id]; ok && idx >= 0 && idx < len(e.Parts) {
		return e.Parts[idx]
	}
	p := &externalPart{ID: id, Type: typ, Time: created, gen: 1, textGen: 1}
	e.Parts = append(e.Parts, p)
	e.partIdx[id] = len(e.Parts) - 1
	e.partsRev++
	e.partsContentRev++
	e.markPartDirty(p)
	return p
}

func (e *externalViewState) removePart(id string) bool {
	if e == nil || id == "" || e.partIdx == nil {
		return false
	}
	idx, ok := e.partIdx[id]
	if !ok || idx < 0 || idx >= len(e.Parts) {
		return false
	}
	e.Parts = append(e.Parts[:idx], e.Parts[idx+1:]...)
	e.partIdx = make(map[string]int, len(e.Parts))
	for i, p := range e.Parts {
		if p != nil {
			e.partIdx[p.ID] = i
		}
	}
	e.partsRev++
	e.partsContentRev++
	e.invalidateRenderCache()
	return true
}

func (e *externalViewState) hasLanePrompt(text string) bool {
	if e == nil || text == "" {
		return false
	}
	for _, p := range e.Parts {
		if p != nil && p.lanePrompt && p.Text == text {
			return true
		}
	}
	return false
}

// ensureLanePrompt draws the task prompt a subagent tool passed in its input
// as the child lane's first user message, like Bred's child transcript. If the
// child already has a user prompt (from inbox delivery or history) keep it.
func (e *externalViewState) ensureLanePrompt(text string, created int64, agent string) bool {
	if e == nil || strings.TrimSpace(text) == "" {
		return false
	}
	for _, p := range e.Parts {
		if p != nil && p.Type == "user" && strings.TrimSpace(p.Text) != "" {
			if p.lanePrompt && p.Text != text {
				p.Text = text
				if p.Agent == "" && agent != "" {
					p.Agent = SanitizeCatalogText(agent, MaxOpenCodeCatalogID)
				}
				e.touchPart(p)
				return true
			}
			return false
		}
	}
	id := "lane-prompt:" + e.SessionID
	p := e.upsertPart(id, "user", created)
	p.Type = "user"
	p.Text = text
	if agent != "" {
		p.Agent = SanitizeCatalogText(agent, MaxOpenCodeCatalogID)
	}
	p.lanePrompt = true
	e.touchPart(p)
	return true
}

// clearAwaitingUser drops the turn-end waiting attention state. It returns
// true when the state changed so callers can mark the view dirty.
func (e *externalViewState) clearAwaitingUser() bool {
	if e == nil || (!e.awaitingUser && e.awaitingKind == "" &&
		e.awaitingPartID == "" && e.awaitingRowID == "") {
		return false
	}
	e.awaitingUser = false
	e.awaitingKind = ""
	e.awaitingPartID = ""
	e.awaitingRowID = ""
	e.awaitingRestored = false
	return true
}

func (e *externalViewState) lastTurnPart() *externalPart {
	if e == nil {
		return nil
	}
	for i := len(e.Parts) - 1; i >= 0; i-- {
		if p := e.Parts[i]; p != nil {
			return p
		}
	}
	return nil
}

// setTurnEndedAwaiting records that a main-session turn ended and is waiting
// on the user. A turn whose latest work part is an unrecovered failed tool
// call is the only case that keeps a tool-error attention item; otherwise the
// session is simply ready for review/next prompt. Subagent lanes are internal
// work and never emit turn-end waiting attention.
func (e *externalViewState) setTurnEndedAwaiting() bool {
	if e == nil || e.Lane != "main" {
		return e.clearAwaitingUser()
	}
	last := e.lastTurnPart()
	if last == nil || last.Type == "user" {
		return e.clearAwaitingUser()
	}
	kind := "ready"
	partID := ""
	rowID := "part:" + last.ID
	if isToolErrorPart(last) {
		kind = "tool-error"
		partID = last.ID
		rowID = "part:" + last.ID + ":tool-error"
	}
	changed := !e.awaitingUser || e.awaitingKind != kind ||
		e.awaitingPartID != partID || e.awaitingRowID != rowID
	e.awaitingUser = true
	e.awaitingKind = kind
	e.awaitingPartID = partID
	e.awaitingRowID = rowID
	e.awaitingRestored = false
	return changed
}

// clearReadyAttention acknowledges a turn-end waiting item when its session is
// focused/selected. Permission, question, stopped tool-error, and error items
// stay until acted on or recovered; only a plain ready turn end clears on
// focus because the user has seen the response and may be happy for now.
func (e *externalViewState) clearReadyAttention() bool {
	if e == nil || !e.awaitingUser || e.awaitingKind != "ready" {
		return false
	}
	return e.clearAwaitingUser()
}

// clearActiveError drops the transient error/reattach-error status once the
// session resumes work or attaches. The error part remains in transcript
// order so later messages stay below it.
func (e *externalViewState) clearActiveError() bool {
	if e == nil {
		return false
	}
	changed := false
	if e.Error != "" {
		e.Error = ""
		changed = true
	}
	if e.activeErrorPart != "" {
		e.activeErrorPart = ""
		changed = true
	}
	if e.Reattach == "error" {
		e.Reattach = "attached"
		changed = true
	}
	if e.Status == "error" {
		if e.Lane == "subagent" {
			if e.Prompt.Active {
				e.Status = "running"
			} else {
				e.Status = "done"
			}
		} else if e.Prompt.Active {
			e.Status = "busy"
		} else {
			e.Status = "idle"
		}
		changed = true
	}
	return changed
}

// setActiveError records the current transient error and makes sure it has a
// chronological transcript error part (never a permanently pinned tail row).
func (e *externalViewState) setActiveError(prefix, msg string, created int64) *externalPart {
	if e == nil || strings.TrimSpace(msg) == "" {
		return nil
	}
	e.Error = msg
	if e.activeErrorPart != "" {
		if p := e.findPart(e.activeErrorPart); p != nil && p.Type == "error" {
			if p.Text != msg {
				p.Text = msg
				e.touchPart(p)
			}
			return p
		}
	}
	id := prefix
	for n := 1; e.findPart(id) != nil; n++ {
		id = fmt.Sprintf("%s:%d", prefix, n)
	}
	p := e.upsertPart(id, "error", created)
	p.Type = "error"
	p.Text = msg
	e.touchPart(p)
	e.activeErrorPart = id
	return p
}

// markPartDirty records p for the next cache sync without bumping its
// content generations (used for freshly created parts).
func (e *externalViewState) markPartDirty(p *externalPart) {
	if e == nil || p == nil {
		return
	}
	if p.dirtyQueued == false {
		p.dirtyQueued = true
		e.dirtyParts = append(e.dirtyParts, p)
	}
}

// touchPart marks a non-append mutation of p: it invalidates any cached
// rendering of that part, bumps its generations, and bumps the view's
// content version so windowed content_revision advances on actual changes.
func (e *externalViewState) touchPart(p *externalPart) {
	if e == nil || p == nil {
		return
	}
	p.gen++
	p.textGen++
	p.appendOnly = false
	p.appendStartTextGen = p.textGen
	e.partsContentRev++
	e.markPartDirty(p)
}

// finalizeStreamingParts ends any in-progress delta-append part (large live
// Markdown renders as wrapped plain text while streaming; turn end switches it
// to full Markdown even if no explicit text.ended event arrived).
func (e *externalViewState) finalizeStreamingParts() bool {
	if e == nil {
		return false
	}
	changed := false
	for _, p := range e.Parts {
		if p == nil || !p.appendOnly {
			continue
		}
		e.touchPart(p)
		changed = true
	}
	return changed
}

// appendPartText appends delta to p's Text while preserving an in-progress
// append sequence so the row cache can incrementally split only the suffix.
func (e *externalViewState) appendPartText(p *externalPart, delta string) {
	if e == nil || p == nil {
		return
	}
	if p.appendOnly == false {
		p.appendOnly = true
		p.appendStartTextGen = p.textGen
	}
	p.Text += delta
	p.gen++
	p.textGen++
	e.partsContentRev++
	e.markPartDirty(p)
}

// appendPartTextDeferred batches streamed deltas into pendingText during a
// service event batch; flushExternalPendingTexts materializes Text once.
func (e *externalViewState) appendPartTextDeferred(p *externalPart, delta string) {
	if e == nil || p == nil {
		return
	}
	if p.appendOnly == false {
		p.appendOnly = true
		p.appendStartTextGen = p.textGen
	}
	if p.pendingText == nil {
		p.pendingBase = p.Text
		p.pendingText = make([]byte, 0, len(delta))
		e.pendingParts = append(e.pendingParts, p)
	}
	p.pendingText = append(p.pendingText, delta...)
	p.textGen++
	p.gen++
	e.partsContentRev++
	e.markPartDirty(p)
}

// flushExternalPendingTexts materializes batched streaming deltas once per
// batch. If a non-delta event overwrote Text while deltas were pending,
// pendingBase differs and the explicit full text wins.
func (s *contextService) flushExternalPendingTexts() {
	if s == nil || s.vm == nil {
		return
	}
	for _, rec := range s.vm.views {
		if rec == nil || rec.External == nil || len(rec.External.pendingParts) == 0 {
			continue
		}
		ext := rec.External
		for _, p := range ext.pendingParts {
			if p == nil || p.pendingText == nil {
				continue
			}
			if p.Text == p.pendingBase {
				p.Text += string(p.pendingText)
			}
			p.pendingText = nil
			p.pendingBase = ""
		}
		ext.pendingParts = ext.pendingParts[:0]
	}
}

func (e *externalViewState) findPart(id string) *externalPart {
	if e.partIdx == nil {
		return nil
	}
	idx, ok := e.partIdx[id]
	if !ok || idx < 0 || idx >= len(e.Parts) {
		return nil
	}
	return e.Parts[idx]
}

func (e *externalViewState) setQueued(inboxID, text, agent string, at int64) {
	e.holdQueued(inboxID, text, agent, at, true)
}

// holdQueued remembers an admitted prompt until session.inbox.delivered. Only
// steers draw the pending hourglass row up front: Bred holds ordinary/queued
// prompts silently until delivery turns them into messages, so an idle prompt
// is never shown as a pending steer. agent is the session agent at prompt
// submission time and stays attached to the message's meta row even after a
// later session agent switch.
func (e *externalViewState) holdQueued(inboxID, text, agent string, at int64, pending bool) {
	if e.heldPrompts == nil {
		e.heldPrompts = make(map[string]string)
	}
	if e.heldPromptAt == nil {
		e.heldPromptAt = make(map[string]int64)
	}
	if e.heldPromptAgent == nil {
		e.heldPromptAgent = make(map[string]string)
	}
	if inboxID == "" {
		return
	}
	if at == 0 {
		at = time.Now().UnixMilli()
	}
	agent = SanitizeCatalogText(agent, MaxOpenCodeCatalogID)
	if _, exists := e.heldPrompts[inboxID]; !exists {
		if pending {
			e.Prompt.Queued = append(e.Prompt.Queued, externalQueuedPrompt{
				InboxID: inboxID, Text: text, Time: at, Agent: agent,
			})
		}
		e.heldPromptAt[inboxID] = at
		e.heldPromptAgent[inboxID] = agent
	} else {
		if pending {
			for i := range e.Prompt.Queued {
				if e.Prompt.Queued[i].InboxID == inboxID {
					e.Prompt.Queued[i].Text = text
					if e.Prompt.Queued[i].Time == 0 {
						e.Prompt.Queued[i].Time = at
					}
					if e.Prompt.Queued[i].Agent == "" {
						e.Prompt.Queued[i].Agent = agent
					}
				}
			}
		}
		if e.heldPromptAt[inboxID] == 0 {
			e.heldPromptAt[inboxID] = at
		}
		if e.heldPromptAgent[inboxID] == "" {
			e.heldPromptAgent[inboxID] = agent
		}
	}
	e.heldPrompts[inboxID] = text
}

func (e *externalViewState) takeQueued(inboxID string) (string, int64, string, bool) {
	if e.heldPrompts == nil {
		return "", 0, "", false
	}
	text, ok := e.heldPrompts[inboxID]
	if !ok {
		return "", 0, "", false
	}
	at := e.heldPromptAt[inboxID]
	agent := e.heldPromptAgent[inboxID]
	if at == 0 || agent == "" {
		for _, q := range e.Prompt.Queued {
			if q.InboxID == inboxID {
				if at == 0 {
					at = q.Time
				}
				if agent == "" {
					agent = q.Agent
				}
				break
			}
		}
	}
	delete(e.heldPrompts, inboxID)
	delete(e.heldPromptAt, inboxID)
	delete(e.heldPromptAgent, inboxID)
	keep := e.Prompt.Queued[:0]
	for _, q := range e.Prompt.Queued {
		if q.InboxID != inboxID {
			keep = append(keep, q)
		}
	}
	e.Prompt.Queued = keep
	return text, at, agent, true
}

func (e *externalViewState) applyPromptQueue(inboxID, text, agent string) {
	e.setQueued(inboxID, text, agent, 0)
}

// externalStampPartMeta captures the session's current agent/model/variant on
// a transcript part the first time that metadata is available. Existing values
// are never overwritten, so a later session agent/model switch cannot rewrite
// older message metadata rows.
func externalStampPartMeta(ext *externalViewState, p *externalPart) {
	if ext == nil || p == nil {
		return
	}
	if p.Agent == "" && ext.Agent != "" {
		p.Agent = SanitizeCatalogText(ext.Agent, MaxOpenCodeCatalogID)
	}
	if p.Model == "" && ext.Model != "" {
		p.Model = ext.Model
	}
	if p.Variant == "" && ext.Variant != "" {
		p.Variant = ext.Variant
	}
}

/* ------------------------------------------------------------------------- */
/* Adapter event ingestion */

func extApplyAgentModel(ext *externalViewState, agent string, model AdapterModelRef, hasModel bool) bool {
	if ext == nil {
		return false
	}
	changed := false
	agent = SanitizeCatalogText(agent, MaxOpenCodeCatalogID)
	if agent != "" && ext.Agent != agent {
		ext.Agent = agent
		changed = true
	}
	if hasModel {
		if model.ID != "" && ext.Model != model.ID {
			ext.Model = model.ID
			changed = true
		}
		if model.ProviderID != "" && ext.Provider != model.ProviderID {
			ext.Provider = model.ProviderID
			changed = true
		}
		if ext.Variant != model.Variant {
			ext.Variant = model.Variant
			changed = true
		}
	}
	return changed
}

func externalTokenNumber(v any) int64 {
	switch x := v.(type) {
	case float64:
		if x > 0 && x < 1e15 {
			return int64(x)
		}
	case float32:
		if x > 0 && x < 1e15 {
			return int64(x)
		}
	case int:
		if x > 0 {
			return int64(x)
		}
	case int64:
		if x > 0 {
			return x
		}
	case int32:
		if x > 0 {
			return int64(x)
		}
	case json.Number:
		if n, err := x.Int64(); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func externalTokensTotal(v any) int64 {
	m, ok := v.(map[string]any)
	if !ok {
		return 0
	}
	total := externalTokenNumber(m["input"]) +
		externalTokenNumber(m["output"]) +
		externalTokenNumber(m["reasoning"])
	if cache, ok := m["cache"].(map[string]any); ok {
		total += externalTokenNumber(cache["read"]) +
			externalTokenNumber(cache["write"])
	}
	return total
}

func modelContextLimitKey(provider, model string) string {
	return provider + "\x00" + model
}

func (s *contextService) rememberAdapterModelLimits(entry *adapterEntry, models []AdapterModelInfo) {
	if entry == nil {
		return
	}
	if entry.modelContextLimits == nil {
		entry.modelContextLimits = make(map[string]int64)
	}
	for _, m := range models {
		if m.ContextLimit <= 0 {
			continue
		}
		for _, id := range []string{m.ID, m.ModelID} {
			if id == "" {
				continue
			}
			if m.ProviderID != "" {
				entry.modelContextLimits[modelContextLimitKey(m.ProviderID, id)] = m.ContextLimit
			}
			entry.modelContextLimits[modelContextLimitKey("", id)] = m.ContextLimit
		}
	}
}

func (s *contextService) seedAdapterModelLimits(entry *adapterEntry) {
	if entry == nil || entry.Adapter == nil {
		return
	}
	if a, ok := entry.Adapter.(*fixtureAdapter); ok {
		a.mu.Lock()
		models := append([]AdapterModelInfo(nil), a.models...)
		a.mu.Unlock()
		s.rememberAdapterModelLimits(entry, models)
	}
}

func (s *contextService) applyExternalContextLimit(adapterID string, ext *externalViewState) bool {
	if ext == nil {
		return false
	}
	key := ""
	if ext.Model != "" {
		key = modelContextLimitKey(ext.Provider, ext.Model)
	}
	entry := s.adapterEntryForID(adapterID)
	if entry != nil && entry.modelContextLimits == nil {
		s.seedAdapterModelLimits(entry)
	}
	var limit int64
	if ext.Model != "" && entry != nil && entry.modelContextLimits != nil {
		limit = entry.modelContextLimits[key]
		if limit <= 0 {
			limit = entry.modelContextLimits[modelContextLimitKey("", ext.Model)]
		}
	}
	if ext.contextModelKey != key {
		ext.contextModelKey = key
		if ext.ContextLimit != limit {
			ext.ContextLimit = limit
			return true
		}
		return false
	}
	if limit > 0 && ext.ContextLimit != limit {
		ext.ContextLimit = limit
		return true
	}
	return false
}

func getStringSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, it := range x {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return append([]string(nil), x...)
	}
	return nil
}

// sanitizeLivePermissionMetadata applies the same bounded M6-T7 sanitizer as
// restore save/load to live permission metadata so secrets, URLs, credential
// keys/values and unsafe callIDs never enter views/frames/logs. The adapter's
// metadata.callID is retained only as a documented duplicate of the canonical
// top-level call_id (fixture compatibility); restore strips it.
func sanitizeLivePermissionMetadata(raw any, callID string) any {
	clean, _ := sanitizeRestoreMetadata(raw).(map[string]any)
	if callID != "" {
		if clean == nil {
			clean = map[string]any{}
		}
		clean["callID"] = callID
	}
	if len(clean) == 0 {
		return nil
	}
	return clean
}

// sanitizeLiveToolMetadata applies the bounded restore metadata sanitizer to
// live tool metadata on every ingest (fixture, history replay, SSE) so secrets,
// URLs, credentials, absolute paths and oversized shapes never enter live
// views/frames/snapshots. Structural child-session linkage is kept separately
// on the part (childSession) rather than exposed in metadata.
func sanitizeLiveToolMetadata(raw any) any {
	return sanitizeRestoreMetadata(raw)
}

func textOfContent(content any) string {
	arr, ok := content.([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if GetStr(m, "type") == "text" {
			parts = append(parts, GetStr(m, "text"))
		}
	}
	return strings.Join(parts, "\n")
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func (s *contextService) ensureExternalRecord(adapterID, sessionID, parentID, title, agent, laneKind string) (*serviceViewRec, bool) {
	if adapterID == "" {
		adapterID = s.primaryAdapterID()
	}
	if rec := s.vm.findExternal(adapterID, sessionID); rec != nil {
		s.exposeAdapterID(rec.External)
		s.syncDynamicExternalFields(adapterID, rec)
		return rec, false
	}
	if parentID != "" && parentID != sessionID && s.vm.findExternal(adapterID, parentID) == nil {
		// Ensure the parent main view exists first so layout order is stable.
		parentRec := s.vm.createExternalView(adapterID, s.adapterDisplayNameForID(adapterID), parentID, "", parentID, "", "main", s.core)
		s.syncDynamicExternalFields(adapterID, parentRec)
	}
	rec := s.vm.createExternalView(adapterID, s.adapterDisplayNameForID(adapterID), sessionID, parentID, title, agent, laneKind, s.core)
	s.exposeAdapterID(rec.External)
	s.syncDynamicExternalFields(adapterID, rec)
	return rec, true
}

func (s *contextService) applyOpenCodeEvent(ev OpenCodeEvent, publish bool) bool {
	changed := s.applyOpenCodeEventCore(ev, publish, true)
	if s.extBatchDepth == 0 {
		s.flushExternalPendingTexts()
	}
	return changed
}

func (s *contextService) applyOpenCodeEventQuiet(ev OpenCodeEvent) bool {
	changed := s.applyOpenCodeEventCore(ev, false, false)
	if s.extBatchDepth == 0 {
		s.flushExternalPendingTexts()
	}
	return changed
}

func (s *contextService) applyOpenCodeEventCore(ev OpenCodeEvent, publish bool, bumpSeq bool) bool {
	if ev.Type == "" || ev.Type == "server.connected" {
		return false
	}
	adapterID := ev.AdapterID
	if adapterID == "" {
		adapterID = s.primaryAdapterID()
	}
	switch ev.Type {
	case "permission.v2.asked":
		ev.Type = "permission.asked"
	case "permission.v2.replied":
		ev.Type = "permission.replied"
	}
	data := ev.Data
	if data == nil {
		data = map[string]any{}
	}
	if ev.Type == "__adapter.active" {
		active, ok := activeSnapshotFromData(data)
		if !ok {
			return false
		}
		changed := s.reconcileLiveCodeActive(adapterID, active)
		if changed && bumpSeq {
			s.seq++
		}
		return changed
	}
	sessionID := GetStr(data, "sessionID")
	if sessionID == "" {
		sessionID = GetStr(data, "sessionId")
	}
	if sessionID == "" && ev.Type == "form.created" {
		if form, ok := MapGet(data, "form"); ok {
			sessionID = GetStr(form, "sessionID")
		}
	}
	if sessionID == "" && (ev.Type == "session.created" || ev.Type == "session.renamed" || ev.Type == "session.updated") {
		if info, ok := MapGet(data, "info"); ok {
			sessionID = GetStr(info, "id")
		}
	}
	// A per-buffer container is mid-create: its view still carries the
	// pending-<buffer> placeholder until handleContainerSessionDone assigns
	// the real session id. Ignore events for the not-yet-registered session so
	// session.created/model.selected cannot spawn a duplicate view.
	if sessionID != "" && s.vm != nil && s.vm.findExternal(adapterID, sessionID) == nil {
		if entry := s.adapterEntryForID(adapterID); entry != nil && entry.Dynamic {
			if ce := s.containerEntry(entry.BufferID); ce != nil && ce.Creating {
				return false
			}
		}
	}
	if ev.Type == "adapter.model_limits" {
		arr, _ := data["models"].([]any)
		models := make([]AdapterModelInfo, 0, len(arr))
		for _, it := range arr {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			info := AdapterModelInfo{
				ID:           GetStr(m, "id"),
				ModelID:      GetStr(m, "model_id"),
				ProviderID:   GetStr(m, "provider_id"),
				ContextLimit: int64(GetInt(m, "context_limit")),
			}
			if (info.ID == "" && info.ModelID == "") || info.ProviderID == "" {
				continue
			}
			models = append(models, info)
		}
		changed := false
		if entry := s.adapterEntryForID(adapterID); entry != nil {
			s.rememberAdapterModelLimits(entry, models)
			if s.vm != nil {
				for _, r := range s.vm.views {
					if r == nil || r.Kind != viewKindExternal || r.External == nil ||
						s.adapterRefForExt(r.External) != adapterID {
						continue
					}
					if s.applyExternalContextLimit(adapterID, r.External) {
						r.External.refreshDerived()
						changed = true
					}
				}
			}
		}
		if changed && bumpSeq {
			s.seq++
		}
		return changed
	}
	changed := false
	var rec *serviceViewRec
	seedBeforeParts := -1
	if s.vm != nil && sessionID != "" {
		if tr := s.vm.findExternal(adapterID, sessionID); tr != nil &&
			tr.External != nil && tr.External.seedReconcile {
			seedBeforeParts = len(tr.External.Parts)
		}
	}
	switch ev.Type {
	case "session.created":
		parentID := GetStr(data, "parentID")
		title := GetStr(data, "title")
		agent := GetStr(data, "agent")
		modelRef, hasModel := ExternalModelRefFromData(data)
		laneKind := "main"
		if parentID != "" && parentID != sessionID {
			laneKind = "adopt"
		}
		var created bool
		rec, created = s.ensureExternalRecord(adapterID, sessionID, parentID, title, agent, laneKind)
		ext := rec.External
		if created {
			changed = true
		}
		if title != "" && ext.Title != title {
			ext.Title = title
			changed = true
		}
		if extApplyAgentModel(ext, agent, modelRef, hasModel) {
			changed = true
		}
		if s.applyExternalContextLimit(adapterID, ext) {
			changed = true
		}
		if parentID != "" && parentID != sessionID {
			if ext.ParentSessionID != parentID {
				ext.ParentSessionID = parentID
				ext.Lane = "subagent"
				ext.LaneKind = laneKind
				changed = true
			}
			word := "Subsession"
			if ext.LaneKind == "call" {
				word = "Task"
			}
			ag := ext.Agent
			if ag == "" {
				ag = "general"
			}
			label := word + " (" + ag + " agent)"
			if ext.Title != "" {
				label = word + ": " + ext.Title + " (" + ag + " agent)"
			}
			rec.Title = label
			rec.Surface = "code-subagent"
		} else {
			if ext.Title != "" {
				rec.Title = "Code: " + ext.Title
			} else {
				rec.Title = "Code: " + sessionID
			}
			rec.Surface = "code-session"
		}
		if !created && changed {
			// still publish a state update for title/agent changes
		}
	case "session.renamed", "session.updated":
		if sessionID == "" {
			// An info-only event without any session id cannot target an
			// existing session; ignore it instead of creating an empty view.
			return false
		}
		rec = s.vm.findExternal(adapterID, sessionID)
		if rec == nil {
			rec, _ = s.ensureExternalRecord(adapterID, sessionID, "", sessionID, "", "main")
			changed = true
		}
		title := GetStr(data, "title")
		if title == "" {
			if info, ok := MapGet(data, "info"); ok {
				title = GetStr(info, "title")
			}
		}
		if title != "" && rec.External.Title != title {
			rec.External.Title = title
			if rec.External.Lane == "subagent" {
				word := "Subsession"
				if rec.External.LaneKind == "call" {
					word = "Task"
				}
				ag := rec.External.Agent
				if ag == "" {
					ag = "general"
				}
				rec.Title = word + ": " + title + " (" + ag + " agent)"
			} else {
				rec.Title = "Code: " + title
			}
			changed = true
		}
		agent := GetStr(data, "agent")
		if agent == "" {
			if info, ok := MapGet(data, "info"); ok {
				agent = GetStr(info, "agent")
			}
		}
		modelRef, hasModel := ExternalModelRefFromData(data)
		if hasModel == false {
			if info, ok := MapGet(data, "info"); ok {
				modelRef, hasModel = ExternalModelRefFromData(info)
			}
		}
		if extApplyAgentModel(rec.External, agent, modelRef, hasModel) {
			changed = true
		}
		if s.applyExternalContextLimit(adapterID, rec.External) {
			changed = true
		}
	case "session.agent.selected":
		if sessionID == "" {
			return false
		}
		rec = s.existingOrMain(adapterID, sessionID)
		agent := GetStr(data, "agent")
		if agent == "" {
			agent = GetStr(data, "selected")
		}
		if extApplyAgentModel(rec.External, agent, AdapterModelRef{}, false) {
			changed = true
		}
	case "session.model.selected":
		if sessionID == "" {
			return false
		}
		rec = s.existingOrMain(adapterID, sessionID)
		if modelRef, ok := ExternalModelRefFromData(data); ok {
			if extApplyAgentModel(rec.External, "", modelRef, true) {
				changed = true
			}
			if s.applyExternalContextLimit(adapterID, rec.External) {
				changed = true
			}
		}
	case "session.status":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		status, _ := MapGet(data, "status")
		st := GetStr(status, "type")
		switch st {
		case "busy":
			changed = extSetBusy(ext) || changed
		case "idle":
			changed = extSetIdle(ext, false) || changed
		case "retry":
			changed = extSetBusy(ext) || changed
			attempt := GetInt(status, "attempt")
			msg := GetStr(status, "message")
			if msg == "" {
				if em, ok := MapGet(status, "error"); ok {
					msg = ErrorText(em)
				}
			}
			msg = cleanRetryMessage(msg)
			if ext.RetryAttempt != attempt || ext.RetryMessage != msg {
				ext.RetryAttempt = attempt
				ext.RetryMessage = msg
				changed = true
			}
		default:
			if st != "" && ext.Status != st {
				ext.Status = st
				changed = true
			}
		}
	case "session.execution.started":
		rec = s.existingOrMain(adapterID, sessionID)
		changed = extSetBusy(rec.External) || changed
	case "session.execution.succeeded":
		rec = s.existingOrMain(adapterID, sessionID)
		changed = extSetIdle(rec.External, false) || changed
	case "session.execution.interrupted":
		rec = s.existingOrMain(adapterID, sessionID)
		changed = extSetIdle(rec.External, true) || changed
	case "session.execution.failed":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		if ext.finalizeStreamingParts() {
			changed = true
		}
		if ext.clearRetry() {
			changed = true
		}
		if ext.clearAwaitingUser() {
			changed = true
		}
		if ext.LastTurn != "" {
			ext.LastTurn = ""
			changed = true
		}
		if msg := ErrorText(data["error"]); msg != "" {
			ext.setActiveError("error:"+ext.SessionID, msg, ev.Created)
			ext.Status = "error"
			ext.Prompt.Active = false
			changed = true
		}
	case "session.idle":
		rec = s.existingOrMain(adapterID, sessionID)
		changed = extSetIdle(rec.External, false) || changed
	case "session.step.ended":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		if total := externalTokensTotal(data["tokens"]); total > 0 &&
			ext.LastTokens != total {
			ext.LastTokens = total
			changed = true
		}
		if s.applyExternalContextLimit(adapterID, ext) {
			changed = true
		}
	case "session.step.failed":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		msg := ErrorText(data["error"])
		if msg != "" {
			part := ext.upsertPart(fmt.Sprintf("steperr:%d", len(ext.Parts)), "error", ev.Created)
			part.Text = msg
			ext.touchPart(part)
			changed = true
		}
	case "session.synthetic":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		if id == "" {
			id = fmt.Sprintf("synthetic:%d", len(ext.Parts))
		}
		part := ext.upsertPart(id, "synthetic", ev.Created)
		part.Text = GetStr(data, "text")
		part.Description = GetStr(data, "description")
		ext.touchPart(part)
		changed = true
	case "session.skill.activated":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		if id == "" {
			id = "skill:" + GetStr(data, "name")
		}
		part := ext.upsertPart(id, "skill", ev.Created)
		part.Text = GetStr(data, "text")
		part.Description = GetStr(data, "name")
		ext.touchPart(part)
		changed = true
	case "session.instructions.updated":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		if _, has := data["text"]; !has {
			return false
		}
		id := GetStr(data, "id")
		if id == "" {
			id = fmt.Sprintf("instructions:%d", len(ext.Parts))
		}
		part := ext.upsertPart(id, "instructions", ev.Created)
		part.Text = GetStr(data, "text")
		if delta, ok := MapGet(data, "delta"); ok {
			files := make([]string, 0, len(delta))
			for k := range delta {
				files = append(files, k)
			}
			sort.Strings(files)
			part.Description = strings.Join(files, ",")
		}
		ext.touchPart(part)
		changed = true
	case "session.compaction.started", "session.compaction.ended", "session.compaction.failed":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		phase := strings.TrimPrefix(ev.Type, "session.compaction.")
		id := ext.activeCompaction
		if phase == "started" {
			if id == "" {
				id = fmt.Sprintf("compaction:%d", len(ext.Parts))
				ext.activeCompaction = id
			}
		} else {
			if id == "" {
				id = fmt.Sprintf("compaction:%d", len(ext.Parts))
			}
			ext.activeCompaction = ""
		}
		part := ext.upsertPart(id, "compaction", ev.Created)
		part.Status = phase
		if text := GetStr(data, "text"); text != "" {
			part.Text = text
		}
		if reason := GetStr(data, "reason"); reason != "" {
			part.Description = reason
		}
		if msg := ErrorText(data["error"]); msg != "" {
			part.Error = msg
		}
		ext.touchPart(part)
		changed = true
	case "session.retry.scheduled":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		attempt := GetInt(data, "attempt")
		msg := ""
		if em, ok := MapGet(data, "error"); ok {
			msg = ErrorText(em)
		}
		msg = cleanRetryMessage(msg)
		changed = extSetBusy(ext) || changed
		if ext.RetryAttempt != attempt || ext.RetryMessage != msg {
			ext.RetryAttempt = attempt
			ext.RetryMessage = msg
			changed = true
		}
	case "session.text.started":
		rec = s.existingOrMain(adapterID, sessionID)
		mid := GetStr(data, "assistantMessageID")
		ord := GetInt(data, "ordinal")
		id := fmt.Sprintf("%s:text:%d", mid, ord)
		part := rec.External.upsertPart(id, "text", ev.Created)
		part.Type = "text"
		if part.Text == "" {
			part.Text = ""
		}
		externalStampPartMeta(rec.External, part)
		externalPartSetMessageID(part, data)
		rec.External.touchPart(part)
		changed = true
	case "session.text.delta":
		rec = s.existingOrMain(adapterID, sessionID)
		mid := GetStr(data, "assistantMessageID")
		ord := GetInt(data, "ordinal")
		id := fmt.Sprintf("%s:text:%d", mid, ord)
		part := rec.External.upsertPart(id, "text", ev.Created)
		part.Type = "text"
		externalStampPartMeta(rec.External, part)
		if s.extBatchDepth > 0 {
			rec.External.appendPartTextDeferred(part, GetStr(data, "delta"))
		} else {
			rec.External.appendPartText(part, GetStr(data, "delta"))
		}
		externalPartSetMessageID(part, data)
		changed = true
	case "session.text.ended":
		rec = s.existingOrMain(adapterID, sessionID)
		mid := GetStr(data, "assistantMessageID")
		ord := GetInt(data, "ordinal")
		id := fmt.Sprintf("%s:text:%d", mid, ord)
		part := rec.External.upsertPart(id, "text", ev.Created)
		part.Type = "text"
		part.Text = GetStr(data, "text")
		externalStampPartMeta(rec.External, part)
		externalPartSetMessageID(part, data)
		rec.External.touchPart(part)
		changed = true
	case "session.reasoning.started":
		rec = s.existingOrMain(adapterID, sessionID)
		mid := GetStr(data, "assistantMessageID")
		ord := GetInt(data, "ordinal")
		id := fmt.Sprintf("%s:reason:%d", mid, ord)
		part := rec.External.upsertPart(id, "reasoning", ev.Created)
		part.Type = "reasoning"
		externalStampPartMeta(rec.External, part)
		externalPartSetMessageID(part, data)
		rec.External.touchPart(part)
		changed = true
	case "session.reasoning.delta":
		rec = s.existingOrMain(adapterID, sessionID)
		mid := GetStr(data, "assistantMessageID")
		ord := GetInt(data, "ordinal")
		id := fmt.Sprintf("%s:reason:%d", mid, ord)
		part := rec.External.upsertPart(id, "reasoning", ev.Created)
		part.Type = "reasoning"
		externalStampPartMeta(rec.External, part)
		externalPartSetMessageID(part, data)
		if s.extBatchDepth > 0 {
			rec.External.appendPartTextDeferred(part, GetStr(data, "delta"))
		} else {
			rec.External.appendPartText(part, GetStr(data, "delta"))
		}
		changed = true
	case "session.reasoning.ended":
		rec = s.existingOrMain(adapterID, sessionID)
		mid := GetStr(data, "assistantMessageID")
		ord := GetInt(data, "ordinal")
		id := fmt.Sprintf("%s:reason:%d", mid, ord)
		part := rec.External.upsertPart(id, "reasoning", ev.Created)
		part.Type = "reasoning"
		externalStampPartMeta(rec.External, part)
		externalPartSetMessageID(part, data)
		part.Text = GetStr(data, "text")
		rec.External.touchPart(part)
		changed = true
	case "session.tool.input.started":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		name := GetStr(data, "name")
		part := ext.upsertPart(id, "tool", ev.Created)
		externalPartSetMessageID(part, data)
		part.Type = "tool"
		part.Tool = name
		part.Status = "pending"
		ext.toolNames[id] = name
		ext.toolStreaming[id] = true
		ext.toolFragments[id] = ""
		ext.touchPart(part)
		changed = true
	case "session.tool.input.delta":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		if ext.toolStreaming[id] {
			ext.toolFragments[id] += GetStr(data, "delta")
			part := ext.upsertPart(id, "tool", ev.Created)
			externalPartSetMessageID(part, data)
			part.Tool = ext.toolNames[id]
			part.Status = "pending"
			part.Input = ext.toolFragments[id]
			ext.touchPart(part)
			changed = true
		}
	case "session.tool.input.ended":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		delete(ext.toolStreaming, id)
		var parsed any
		text := GetStr(data, "text")
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			parsed = map[string]any{}
		}
		ext.toolInputs[id] = parsed
		part := ext.upsertPart(id, "tool", ev.Created)
		externalPartSetMessageID(part, data)
		part.Tool = ext.toolNames[id]
		part.Status = "pending"
		part.Input = parsed
		ext.touchPart(part)
		changed = true
	case "session.tool.called":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		name := GetStr(data, "name")
		if name == "" {
			name = ext.toolNames[id]
		}
		if name != "" {
			ext.toolNames[id] = name
		}
		part := ext.upsertPart(id, "tool", ev.Created)
		externalPartSetMessageID(part, data)
		part.Type = "tool"
		if name != "" {
			part.Tool = name
		}
		part.Status = "running"
		input := data["input"]
		if input == nil {
			input = ext.toolInputs[id]
		}
		ext.toolInputs[id] = input
		part.Input = input
		part.Metadata = sanitizeLiveToolMetadata(data["metadata"])
		ext.touchPart(part)
		if name == "subagent" || name == "task" {
			md, _ := MapGet(data, "metadata")
			childID := GetStr(md, "sessionID")
			if childID == "" {
				childID = GetStr(md, "sessionId")
			}
			if childID != "" {
				part.childSession = childID
				part.laneStatus = "running"
				in, _ := MapGet(data, "input")
				desc := GetStr(in, "description")
				agent := GetStr(in, "agent")
				if agent == "" {
					agent = GetStr(in, "subagent_type")
				}
				if agent == "" {
					agent = "general"
				}
				child, created := s.ensureExternalRecord(adapterID, childID, sessionID, desc, agent, "call")
				cex := child.External
				cex.Lane = "subagent"
				cex.LaneKind = "call"
				cex.ParentSessionID = sessionID
				if desc != "" {
					cex.Title = desc
				}
				if agent != "" {
					cex.Agent = agent
				}
				if prompt := GetStr(in, "prompt"); prompt != "" {
					if cex.Prompt.Last == "" {
						cex.Prompt.Last = prompt
						cex.Prompt.LastAgent = cex.Agent
					}
					if cex.ensureLanePrompt(prompt, ev.Created, cex.Agent) {
						changed = true
					}
				}
				ext.touchPart(part)
				ag := cex.Agent
				if ag == "" {
					ag = "general"
				}
				label := "Task (" + ag + " agent)"
				if cex.Title != "" {
					label = "Task: " + cex.Title + " (" + ag + " agent)"
				}
				child.Title = label
				child.Surface = "code-subagent"
				if created || true {
					changed = true
				}
			}
		}
	case "session.tool.progress":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		part := ext.upsertPart(id, "tool", ev.Created)
		externalPartSetMessageID(part, data)
		if n := ext.toolNames[id]; n != "" {
			part.Tool = n
		} else if n := GetStr(data, "name"); n != "" {
			part.Tool = n
		}
		part.Status = "running"
		if data["metadata"] != nil {
			part.Metadata = sanitizeLiveToolMetadata(data["metadata"])
		}
		ext.touchPart(part)
		changed = true
	case "session.tool.success":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		part := ext.upsertPart(id, "tool", ev.Created)
		externalPartSetMessageID(part, data)
		if n := ext.toolNames[id]; n != "" {
			part.Tool = n
		} else if n := GetStr(data, "name"); n != "" {
			part.Tool = n
		}
		part.Status = "completed"
		part.Output = textOfContent(data["content"])
		part.Error = ""
		if data["metadata"] != nil {
			part.Metadata = sanitizeLiveToolMetadata(data["metadata"])
		}
		ext.touchPart(part)
		changed = true
		if part.Tool == "subagent" || part.Tool == "task" {
			s.finishChildLane(adapterID, part, "done", "")
		}
	case "session.tool.failed":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		part := ext.upsertPart(id, "tool", ev.Created)
		externalPartSetMessageID(part, data)
		if n := ext.toolNames[id]; n != "" {
			part.Tool = n
		} else if n := GetStr(data, "name"); n != "" {
			part.Tool = n
		}
		part.Status = "error"
		part.Output = textOfContent(data["content"])
		part.Error = ErrorText(data["error"])
		if data["metadata"] != nil {
			part.Metadata = sanitizeLiveToolMetadata(data["metadata"])
		}
		ext.touchPart(part)
		changed = true
		if part.Tool == "subagent" || part.Tool == "task" {
			s.finishChildLane(adapterID, part, "error", part.Error)
		}
	case "session.inbox.enqueued":
		rec = s.existingOrMain(adapterID, sessionID)
		item, _ := MapGet(data, "item")
		if GetStr(item, "type") == "user" {
			payload, _ := MapGet(item, "payload")
			text := GetStr(payload, "text")
			inboxID := GetStr(data, "inboxID")
			if inboxID == "" {
				inboxID = GetStr(data, "inboxId")
			}
			agent := GetStr(data, "agent")
			if agent == "" {
				agent = GetStr(item, "agent")
			}
			if agent == "" {
				agent = GetStr(payload, "agent")
			}
			if agent == "" {
				agent = rec.External.Agent
			}
			delivery := GetStr(item, "delivery")
			if delivery == "" {
				delivery = "steer"
			}
			if inboxID != "" && text != "" && rec.External.heldPrompts[inboxID] == "" {
				rec.External.holdQueued(inboxID, text, agent, ev.Created,
					delivery == "steer")
				changed = true
			}
		}
	case "session.inbox.delivered":
		rec = s.existingOrMain(adapterID, sessionID)
		inboxID := GetStr(data, "inboxID")
		if inboxID == "" {
			inboxID = GetStr(data, "inboxId")
		}
		if text, at, agent, ok := rec.External.takeQueued(inboxID); ok {
			created := ev.Created
			if at != 0 {
				created = at
			}
			if rec.External.hasLanePrompt(text) {
				rec.External.Prompt.Last = text
				rec.External.Prompt.LastID = inboxID
				rec.External.Prompt.LastAgent = agent
				changed = true
			} else {
				part := rec.External.upsertPart(inboxID, "user", created)
				part.Type = "user"
				part.Text = text
				if agent != "" {
					part.Agent = SanitizeCatalogText(agent, MaxOpenCodeCatalogID)
				}
				part.messageID = inboxID
				rec.External.touchPart(part)
				rec.External.Prompt.Last = text
				rec.External.Prompt.LastID = inboxID
				rec.External.Prompt.LastAgent = agent
				changed = true
			}
		}
	case "session.inbox.cancelled":
		rec = s.existingOrMain(adapterID, sessionID)
		inboxID := GetStr(data, "inboxID")
		if inboxID == "" {
			inboxID = GetStr(data, "inboxId")
		}
		if _, _, _, ok := rec.External.takeQueued(inboxID); ok {
			changed = true
		}
	case "permission.asked":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		if id == "" {
			return false
		}
		action := GetStr(data, "action")
		if action == "" {
			action = "?"
		}
		save := sanitizeRestoreStringList(getStringSlice(data, "save"))
		md, _ := MapGet(data, "metadata")
		callID := GetStr(md, "callID")
		if callID != "" && !restoreMetadataStringSafe(callID) {
			callID = ""
		}
		perm := externalPermission{
			ID: id, Action: action,
			Resources: sanitizeRestoreStringList(getStringSlice(data, "resources")),
			Save:      save,
			CallID:    callID,
			Metadata:  sanitizeLivePermissionMetadata(data["metadata"], callID),
		}
		if len(perm.Resources) == 0 {
			perm.Resources = sanitizeRestoreStringList(getStringSlice(data, "patterns"))
		}
		found := false
		for _, existing := range ext.Permissions {
			if existing.ID == id {
				found = true
				break
			}
		}
		if !found {
			ext.Permissions = append(ext.Permissions, perm)
			changed = true
		}
	case "permission.replied":
		rec = s.vm.findExternal(adapterID, sessionID)
		if rec == nil {
			return false
		}
		ext := rec.External
		rid := GetStr(data, "requestID")
		if rid == "" {
			rid = GetStr(data, "id")
		}
		keep := ext.Permissions[:0]
		removed := false
		for _, p := range ext.Permissions {
			if p.ID == rid {
				removed = true
				continue
			}
			keep = append(keep, p)
		}
		ext.Permissions = keep
		if removed {
			changed = true
		}
	case "form.created":
		rec = s.existingOrMain(adapterID, sessionID)
		if form, ok := MapGet(data, "form"); ok {
			ext := rec.External
			id := GetStr(form, "id")
			if id == "" {
				return false
			}
			q := externalQuestion{ID: id, Title: GetStr(form, "title"), Session: sessionID, Fields: []externalQuestionField{}}
			if fields, ok := form["fields"].([]any); ok {
				for _, fv := range fields {
					fm, ok := fv.(map[string]any)
					if !ok {
						continue
					}
					qf := externalQuestionField{
						Key:      GetStr(fm, "key"),
						Header:   GetStr(fm, "title"),
						Question: GetStr(fm, "description"),
						Custom:   GetBool(fm, "custom"),
						Multiple: GetStr(fm, "type") == "multiselect",
					}
					if opts, ok := fm["options"].([]any); ok {
						for _, ov := range opts {
							om, ok := ov.(map[string]any)
							if !ok {
								continue
							}
							label := GetStr(om, "label")
							value := GetStr(om, "value")
							if value == "" {
								value = label
							}
							qf.Options = append(qf.Options, externalQuestionOption{
								Value: value, Label: label,
								Description: GetStr(om, "description"),
							})
						}
					}
					q.Fields = append(q.Fields, qf)
				}
			}
			found := false
			for _, existing := range ext.Questions {
				if existing.ID == id {
					found = true
					break
				}
			}
			if !found {
				ext.Questions = append(ext.Questions, q)
				changed = true
			}
		}
	case "form.cancelled", "form.replied":
		rec = s.vm.findExternal(adapterID, sessionID)
		if rec == nil {
			return false
		}
		ext := rec.External
		id := GetStr(data, "id")
		status := "cancelled"
		if ev.Type == "form.replied" {
			status = "answered"
		}
		if ext.settleQuestion(id, status) {
			changed = true
		}
	case "question.v2.asked":
		rec = s.existingOrMain(adapterID, sessionID)
		ext := rec.External
		id := GetStr(data, "id")
		if id == "" {
			return false
		}
		q := externalQuestion{ID: id, Session: sessionID, Fields: []externalQuestionField{}}
		if arr, ok := data["questions"].([]any); ok {
			for i, qv := range arr {
				qm, ok := qv.(map[string]any)
				if !ok {
					continue
				}
				header := GetStr(qm, "header")
				question := GetStr(qm, "question")
				if q.Title == "" {
					if header != "" {
						q.Title = header
					} else {
						q.Title = question
					}
				}
				key := header
				if key == "" {
					key = fmt.Sprintf("%d", i)
				}
				qf := externalQuestionField{
					Key: key, Header: header, Question: question,
					Custom: GetBool(qm, "custom"), Multiple: GetBool(qm, "multiple"),
				}
				if opts, ok := qm["options"].([]any); ok {
					for _, ov := range opts {
						om, ok := ov.(map[string]any)
						if !ok {
							continue
						}
						label := GetStr(om, "label")
						value := GetStr(om, "value")
						if value == "" {
							value = label
						}
						qf.Options = append(qf.Options, externalQuestionOption{
							Value: value, Label: label, Description: GetStr(om, "description"),
						})
					}
				}
				q.Fields = append(q.Fields, qf)
			}
		}
		found := false
		for _, existing := range ext.Questions {
			if existing.ID == id {
				found = true
				break
			}
		}
		if !found {
			ext.Questions = append(ext.Questions, q)
			changed = true
		}
	case "question.v2.replied", "question.v2.rejected":
		rec = s.vm.findExternal(adapterID, sessionID)
		if rec == nil {
			return false
		}
		ext := rec.External
		id := GetStr(data, "requestID")
		if id == "" {
			id = GetStr(data, "id")
		}
		status := "cancelled"
		if ev.Type == "question.v2.replied" {
			status = "answered"
		}
		if ext.settleQuestion(id, status) {
			changed = true
		}
	default:
		return false
	}
	if rec == nil {
		rec = s.vm.findExternal(adapterID, sessionID)
	}
	if rec != nil && rec.External != nil {
		if rec.External.seedReconcile && seedBeforeParts >= 0 {
			if rec.External.reconcileOpenCodeSeedNewParts(ev, seedBeforeParts) {
				changed = true
			}
		}
		s.populateExternalPartFiles(rec)
		// Reattach settles only on __reattach.done / timeout / error control
		// events, never on the first replayed event.
		before := extDerivedSignature(rec.External)
		rec.External.refreshDerived()
		if before != extDerivedSignature(rec.External) {
			changed = true
		}
		if rec.External.Lane == "subagent" &&
			s.syncChildLaneStatus(adapterID, rec.External) {
			changed = true
		}
	}
	if changed && bumpSeq {
		s.seq++
	}
	return changed
}

func (s *contextService) workspaceRelPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || servicePathHasControl(raw) {
		return ""
	}
	for _, seg := range strings.Split(filepath.ToSlash(raw), "/") {
		if seg == ".." {
			return ""
		}
	}
	clean := filepath.Clean(raw)
	if filepath.IsAbs(clean) {
		root := "."
		if s.core != nil && s.core.WorkRoot != "" {
			root = filepath.Clean(s.core.WorkRoot)
		}
		rel, err := filepath.Rel(root, clean)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return ""
		}
		clean = rel
	}
	clean = filepath.ToSlash(clean)
	if clean == "." || !relPathOK(clean) || !sliceSafeRelPath(clean) || strings.ContainsAny(clean, "\r\n\x00") {
		return ""
	}
	return clean
}

func mapString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func mapIntPositive(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if n := GetInt(m, k); n > 0 {
			return n
		}
	}
	return 0
}

func parseHunkNewStart(ln string) (int, bool) {
	s := strings.TrimSpace(ln)
	if !strings.HasPrefix(s, "@@") {
		return 0, false
	}
	for _, field := range strings.Fields(s) {
		if !strings.HasPrefix(field, "+") {
			continue
		}
		num := strings.TrimPrefix(field, "+")
		if i := strings.IndexByte(num, ','); i >= 0 {
			num = num[:i]
		}
		n, err := strconv.Atoi(num)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

func parseToolDiffLines(text string) []externalDiffLine {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]externalDiffLine, 0, len(lines))
	curLine := 0
	inHunk := false
	for _, ln := range lines {
		if start, ok := parseHunkNewStart(ln); ok {
			curLine = start
			inHunk = true
			out = append(out, externalDiffLine{Kind: "context", Text: ln})
			continue
		}
		switch {
		case strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++"):
			dl := externalDiffLine{Kind: "add", Text: ln}
			if inHunk {
				dl.Line = curLine
				curLine++
			}
			out = append(out, dl)
		case strings.HasPrefix(ln, "-") && !strings.HasPrefix(ln, "---"):
			dl := externalDiffLine{Kind: "del", Text: ln}
			if inHunk {
				dl.Line = curLine
			}
			out = append(out, dl)
		default:
			dl := externalDiffLine{Kind: "context", Text: ln}
			if inHunk {
				dl.Line = curLine
				curLine++
			}
			out = append(out, dl)
		}
	}
	return out
}

func prefixDiffLines(prefix, text string) []externalDiffLine {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]externalDiffLine, 0, len(lines))
	for _, ln := range lines {
		out = append(out, externalDiffLine{Kind: map[string]string{"+": "add", "-": "del"}[prefix], Text: prefix + ln})
	}
	return out
}

func (s *contextService) populateExternalPartFiles(rec *serviceViewRec) {
	if rec == nil || rec.External == nil {
		return
	}
	dirty := rec.External.dirtyParts
	for _, p := range dirty {
		if p == nil || p.Type != "tool" {
			continue
		}
		oldPath, oldLine, oldLineAuto := p.Path, p.Line, p.lineAuto
		oldAdds, oldDels, oldHunks, oldDiff := p.Additions, p.Deletions, p.Hunks, len(p.Diff)
		in, _ := p.Input.(map[string]any)
		md, _ := p.Metadata.(map[string]any)
		if p.Path == "" {
			raw := mapString(in, "filePath", "filepath", "path", "file", "filename")
			if raw == "" {
				raw = mapString(md, "filePath", "filepath", "path", "file")
			}
			if raw == "" {
				if files, ok := md["files"].([]any); ok {
					for _, fv := range files {
						if fm, ok := fv.(map[string]any); ok {
							raw = mapString(fm, "file", "path", "filePath")
							if raw != "" {
								break
							}
						}
					}
				}
			}
			if rel := s.workspaceRelPath(raw); rel != "" {
				p.Path = rel
			}
		}
		if len(p.Diff) == 0 {
			if diffText := mapString(md, "diff"); diffText != "" {
				p.Diff = parseToolDiffLines(diffText)
			}
			if len(p.Diff) == 0 {
				if files, ok := md["files"].([]any); ok {
					for _, fv := range files {
						if fm, ok := fv.(map[string]any); ok {
							if patch := mapString(fm, "patch", "diff"); patch != "" {
								p.Diff = append(p.Diff, parseToolDiffLines(patch)...)
							}
						}
					}
				}
			}
			if len(p.Diff) == 0 && in != nil {
				oldS := mapString(in, "oldString", "old_string")
				newS := mapString(in, "newString", "new_string")
				if oldS != "" || newS != "" {
					if oldS != "" {
						p.Diff = append(p.Diff, prefixDiffLines("-", oldS)...)
					}
					if newS != "" {
						p.Diff = append(p.Diff, prefixDiffLines("+", newS)...)
					}
				}
			}
		}
		p.Additions = 0
		p.Deletions = 0
		p.Hunks = 0
		for _, dl := range p.Diff {
			switch dl.Kind {
			case "add":
				p.Additions++
			case "del":
				p.Deletions++
			}
			if strings.HasPrefix(strings.TrimSpace(dl.Text), "@@") {
				p.Hunks++
			}
		}
		explicitLine := mapIntPositive(in, "line", "offset", "startLine")
		if explicitLine == 0 {
			explicitLine = mapIntPositive(md, "line", "offset")
		}
		if explicitLine > 0 {
			p.Line = explicitLine
			p.lineAuto = false
		} else if p.Line == 0 || p.lineAuto {
			derivedLine := 0
			for _, dl := range p.Diff {
				if dl.Line > 0 {
					derivedLine = dl.Line
					break
				}
			}
			if derivedLine > 0 {
				p.Line = derivedLine
				p.lineAuto = true
			} else if p.Path != "" {
				p.Line = 1
				p.lineAuto = true
			} else {
				p.Line = 0
				p.lineAuto = true
			}
		}
		if p.Path != oldPath || p.Line != oldLine || p.lineAuto != oldLineAuto ||
			p.Additions != oldAdds || p.Deletions != oldDels || p.Hunks != oldHunks ||
			len(p.Diff) != oldDiff {
			rec.External.touchPart(p)
		}
	}
}

func findOpenPart(ext *externalViewState) *externalPart {
	if ext == nil {
		return nil
	}
	if ext.openPartValid && ext.openPartRev == ext.partsContentRev &&
		ext.openPartLen == len(ext.Parts) {
		return ext.openPart
	}
	var best *externalPart
	var bestNonErr *externalPart
	for _, p := range ext.Parts {
		if p != nil && p.Type == "tool" && p.Path != "" {
			best = p
			if !isToolErrorPart(p) {
				bestNonErr = p
			}
		}
	}
	out := best
	if bestNonErr != nil {
		out = bestNonErr
	}
	ext.openPart = out
	ext.openPartRev = ext.partsContentRev
	ext.openPartLen = len(ext.Parts)
	ext.openPartValid = true
	return out
}

func openFileAction(path string, line int) map[string]any {
	if line < 1 {
		line = 1
	}
	return map[string]any{
		"op": "open-file", "path": path, "line": line, "col": 1,
		"label": "Open " + path + " at line " + fmt.Sprintf("%d", line),
	}
}

func extDerivedSignature(e *externalViewState) string {
	pid, qid := "", ""
	if e.PendingPermission != nil {
		pid = e.PendingPermission.ID
	}
	if e.PendingQuestion != nil {
		qid = e.PendingQuestion.ID
	}
	return fmt.Sprintf("%s|%s|%s", e.Prompt.Blocked, pid, qid)
}

func (s *contextService) existingOrMain(adapterID, sessionID string) *serviceViewRec {
	if rec := s.vm.findExternal(adapterID, sessionID); rec != nil {
		return rec
	}
	rec, _ := s.ensureExternalRecord(adapterID, sessionID, "", sessionID, "", "main")
	return rec
}

// syncChildLaneStatus mirrors a child lane's status onto the parent tool part
// that started it, so the Task line mark updates in place (running ◌, done ✔,
// error ✘, stopped ▪) like Bred's redrawCall/updateToolLabel.
func (s *contextService) syncChildLaneStatus(adapterID string, child *externalViewState) bool {
	if child == nil || child.Lane != "subagent" || child.SessionID == "" ||
		child.ParentSessionID == "" {
		return false
	}
	parent := s.vm.findExternal(adapterID, child.ParentSessionID)
	if parent == nil || parent.External == nil {
		return false
	}
	changed := false
	for _, p := range parent.External.Parts {
		if p == nil || p.Type != "tool" || p.childSession != child.SessionID {
			continue
		}
		if p.laneStatus != child.Status {
			p.laneStatus = child.Status
			parent.External.touchPart(p)
			changed = true
		}
	}
	return changed
}

func (s *contextService) finishChildLane(adapterID string, part *externalPart, status, errMsg string) {
	childID := ""
	if part != nil {
		childID = part.childSession
	}
	if childID == "" {
		var metadata map[string]any
		if part != nil {
			if m, ok := part.Metadata.(map[string]any); ok {
				metadata = m
			}
		}
		if metadata != nil {
			childID = GetStr(metadata, "sessionID")
			if childID == "" {
				childID = GetStr(metadata, "sessionId")
			}
		}
	}
	if childID == "" {
		return
	}
	child := s.vm.findExternal(adapterID, childID)
	if child == nil || child.External == nil {
		return
	}
	ext := child.External
	if status == "done" {
		// A background call's completion is only its launch; its own idle ends it.
		// Async subagent launches report it via input.background or a running/pending
		// tool metadata status (the tool returns the session id immediately).
		background := false
		if in, ok := part.Input.(map[string]any); ok {
			background = GetBool(in, "background")
		}
		if !background {
			if meta, ok := part.Metadata.(map[string]any); ok {
				switch GetStr(meta, "status") {
				case "running", "pending":
					background = true
				}
			}
		}
		if !background && ext.Status == "running" {
			ext.Status = "done"
		}
	} else {
		ext.Status = "error"
		ext.LastTurn = ""
		if errMsg != "" {
			ext.setActiveError("error:"+childID, errMsg, 0)
		}
		ext.Prompt.Active = false
	}
	s.syncChildLaneStatus(adapterID, ext)
}

func cleanRetryMessage(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return ""
	}
	// Status strip is single-line and bounded; keep the reason readable.
	msg = strings.Join(strings.Fields(msg), " ")
	return TruncBytes(msg, 500)
}

func (e *externalViewState) clearRetry() bool {
	if e == nil || (e.RetryAttempt == 0 && e.RetryMessage == "") {
		return false
	}
	e.RetryAttempt = 0
	e.RetryMessage = ""
	return true
}

func extSetBusy(e *externalViewState) bool {
	if e == nil {
		return false
	}
	status := "busy"
	if e.Lane == "subagent" {
		status = "running"
	}
	wasActive := e.Status == "busy" || e.Status == "running" || e.Prompt.Active
	changed := e.clearRetry()
	if !wasActive && e.finalizeStreamingParts() {
		changed = true
	}
	if e.clearActiveError() {
		changed = true
	}
	if !(e.Reattach == "pending" && e.awaitingRestored) {
		if e.clearAwaitingUser() {
			changed = true
		}
	}
	if e.LastTurn != "" {
		e.LastTurn = ""
		changed = true
	}
	if e.Status != status {
		e.Status = status
		changed = true
	}
	if !e.Prompt.Active {
		e.Prompt.Active = true
		changed = true
	}
	if e.Lane == "subagent" && e.stopped {
		e.stopped = false
		changed = true
	}
	return changed
}

func extSetIdle(e *externalViewState, interrupted bool) bool {
	if e == nil {
		return false
	}
	wasActive := e.Status == "busy" || e.Status == "running" || e.Prompt.Active
	changed := e.clearRetry()
	if e.finalizeStreamingParts() {
		changed = true
	}
	if interrupted {
		if !e.stopped {
			e.stopped = true
			changed = true
		}
	}
	status := "idle"
	if e.Lane == "subagent" {
		if e.stopped {
			status = "stopped"
		} else {
			status = "done"
		}
	}
	if e.Status != status {
		e.Status = status
		changed = true
	}
	if e.Prompt.Active {
		e.Prompt.Active = false
		changed = true
	}
	lastTurn := e.LastTurn
	if interrupted {
		lastTurn = "stopped"
		if e.clearAwaitingUser() {
			changed = true
		}
	} else if wasActive {
		if e.setTurnEndedAwaiting() {
			changed = true
		}
		if e.awaitingKind == "tool-error" {
			lastTurn = ""
		} else {
			lastTurn = "ok"
		}
	}
	if e.LastTurn != lastTurn {
		e.LastTurn = lastTurn
		changed = true
	}
	return changed
}

// activeSnapshotFromData parses an adapter.__active snapshot control event
// carrying the adapter's authoritative live-session set. Only complete
// snapshots are applied so a malformed/truncated event cannot clear fleet
// state.
func activeSnapshotFromData(data map[string]any) (map[string]bool, bool) {
	if data == nil || !GetBool(data, "complete") {
		return nil, false
	}
	out := map[string]bool{}
	add := func(sid string) {
		sid = strings.TrimSpace(SanitizeCatalogText(sid, 256))
		if sid != "" && len(out) < 4096 {
			out[sid] = true
		}
	}
	switch v := data["active"].(type) {
	case []string:
		for _, sid := range v {
			add(sid)
		}
	case []any:
		for _, it := range v {
			if sid, ok := it.(string); ok {
				add(sid)
			}
		}
	default:
		return nil, false
	}
	return out, true
}

// reconcileLiveCodeActive applies an adapter's authoritative active-session
// set to live Code views. It clears stale busy/prompt-active state left by a
// missed SSE completion event or a restore saved mid-turn, and promotes an
// idle view when the server still reports the session active. Pending
// placeholders and error/stopped views keep their explicit terminal state.
func (s *contextService) reconcileLiveCodeActive(adapterID string, active map[string]bool) bool {
	if s == nil || s.vm == nil {
		return false
	}
	changed := false
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		if adapterID != "" && s.adapterRefForExt(ext) != adapterID {
			continue
		}
		sid := ext.SessionID
		if sid == "" || strings.HasPrefix(sid, "pending-") {
			continue
		}
		wantActive := active[sid]
		localActive := ext.Prompt.Active || ext.Status == "busy" ||
			ext.Status == "running"
		if wantActive == localActive {
			continue
		}
		if !wantActive {
			if ext.Status == "error" || ext.Status == "failed" ||
				ext.Status == "stopped" || ext.Reattach == "error" {
				ch := ext.clearRetry()
				if ext.Prompt.Active {
					ext.Prompt.Active = false
					ch = true
				}
				if ch {
					ext.refreshDerived()
					if ext.Lane == "subagent" &&
						s.syncChildLaneStatus(adapterID, ext) {
						changed = true
					}
					changed = true
				}
				continue
			}
			if extSetIdle(ext, false) {
				ext.refreshDerived()
				if ext.Lane == "subagent" {
					_ = s.syncChildLaneStatus(adapterID, ext)
				}
				changed = true
			}
			continue
		}
		if ext.Reattach == "pending" {
			continue
		}
		switch ext.Status {
		case "", "idle", "done", "completed":
		default:
			continue
		}
		if extSetBusy(ext) {
			ext.refreshDerived()
			if ext.Lane == "subagent" {
				_ = s.syncChildLaneStatus(adapterID, ext)
			}
			changed = true
		}
	}
	return changed
}

/* ------------------------------------------------------------------------- */
/* Rendering external views into generic rows/lines and actions */

func renderExternalLines(ext *externalViewState) []string {
	_, lines := buildExternalRows(ext)
	return lines
}

func withAdapterAction(m map[string]any, ext *externalViewState) map[string]any {
	if ext != nil && ext.AdapterID != "" {
		m["adapter_id"] = ext.AdapterID
	}
	return m
}

func splitNormalizedLines(text string) []string {
	if text == "" {
		return []string{""}
	}
	return strings.Split(text, "\n")
}

func buildExternalRows(ext *externalViewState) ([]viewRowItem, []string) {
	if ext == nil {
		rows := []viewRowItem{{
			Row: 0, ID: "empty", Kind: "note", Text: "(no output)",
			Cells: []viewCell{{Text: "(no output)", Kind: "note", Cols: 11}},
			Hit:   &viewHitRegion{X: 0, Y: 0, Cols: 11, Rows: 1},
		}}
		return rows, []string{"(no output)"}
	}
	return ext.allRowsLines()
}

func externalSurfaceActions(ext *externalViewState) []map[string]any {
	return ext.surfaceActionsCached()
}

func strIndent(s, prefix string) string {
	if s == "" {
		return prefix
	}
	return prefix + s
}
