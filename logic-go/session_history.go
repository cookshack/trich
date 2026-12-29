package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// codeSessionListRow is the bounded row shape returned by
// code-session action:"list" and reused for host Code Sessions history rows.
type codeSessionListRow struct {
	ID           string `json:"id"`
	SessionID    string `json:"session_id"`
	ParentID     string `json:"parent_id,omitempty"`
	Lane         string `json:"lane,omitempty"`
	LaneKind     string `json:"lane_kind,omitempty"`
	Title        string `json:"title"`
	Agent        string `json:"agent,omitempty"`
	Model        string `json:"model,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Variant      string `json:"variant,omitempty"`
	FirstMessage string `json:"first_message,omitempty"`
	LastMessage  string `json:"last_message,omitempty"`
	Status       string `json:"status"`
	View         string `json:"view,omitempty"`
	Adapter      string `json:"adapter,omitempty"`
	AdapterID    string `json:"adapter_id,omitempty"`
	BufferID     string `json:"buffer_id,omitempty"`
	Work         string `json:"work,omitempty"`
	Closed       bool   `json:"closed,omitempty"`
	Running      bool   `json:"running,omitempty"`
	CreatedAt    int64  `json:"created_at,omitempty"`
	UpdatedAt    int64  `json:"updated_at,omitempty"`
}

func (s *contextService) codeSessionListRows(includeSubagents bool, limit int, dirFilter ...string) ([]codeSessionListRow, int, bool) {
	filterDir := ""
	if len(dirFilter) > 0 {
		filterDir = strings.TrimSpace(dirFilter[0])
	}
	if limit <= 0 || limit > MaxCodeSessionList {
		limit = MaxCodeSessionList
	}
	rows := []codeSessionListRow{}
	seen := map[string]bool{}
	key := func(adapterID, sid string) string { return adapterID + "\x00" + sid }
	// Live views first (service state is authoritative for open sessions).
	if s.vm != nil {
		for _, rec := range s.vm.views {
			if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
				continue
			}
			ext := rec.External
			if ext.SessionID == "" || strings.HasPrefix(ext.SessionID, "pending-") {
				continue
			}
			adapterID := s.adapterRefForExt(ext)
			k := key(adapterID, ext.SessionID)
			if seen[k] {
				continue
			}
			first, last := ext.firstAndLastMessages()
			row := codeSessionListRow{
				ID: ext.SessionID, SessionID: ext.SessionID,
				ParentID: ext.ParentSessionID, Lane: ext.Lane, LaneKind: ext.LaneKind,
				Title: ext.Title, Agent: ext.Agent, Model: ext.Model,
				Provider: ext.Provider, Variant: ext.Variant,
				FirstMessage: first, LastMessage: last,
				Status: ext.Status, View: rec.ID,
				Adapter: ext.Adapter, AdapterID: adapterID,
				BufferID: ext.BufferID,
				Running:  ext.Prompt.Active || ext.Status == "busy" || ext.Status == "running",
			}
			row.Work = rec.currentDir
			if row.Work == "" {
				row.Work = ext.bufferWork
			}
			if ce := s.catalogEntryCopy(ext.SessionID); ce != nil && ce.BufferID == ext.BufferID {
				if row.FirstMessage == "" {
					row.FirstMessage = ce.FirstMessage
				}
				if row.LastMessage == "" {
					row.LastMessage = ce.LastMessage
				}
				if row.UpdatedAt == 0 {
					row.UpdatedAt = ce.UpdatedAt
				}
				if row.CreatedAt == 0 {
					row.CreatedAt = ce.CreatedAt
				}
			}
			seen[k] = true
			if !includeSubagents && (row.ParentID != "" || (row.Lane == "subagent" && row.LaneKind != "adopt")) {
				continue
			}
			rows = append(rows, row)
		}
	}
	// Adapter store lists (read-only; no container/server start). Running
	// adapters can report stored sessions that are not open as views.
	if s.adapters != nil {
		for _, aid := range append([]string(nil), s.adapters.order...) {
			e := s.adapters.get(aid)
			if e == nil || e.Adapter == nil {
				continue
			}
			lister, ok := e.Adapter.(interface {
				ListSessions(limit int) ([]AdapterSessionInfo, error)
			})
			if !ok {
				continue
			}
			infos, err := lister.ListSessions(limit)
			if err != nil {
				continue
			}
			bufferID := e.BufferID
			for _, info := range infos {
				if info.SessionID == "" {
					continue
				}
				k := key(aid, info.SessionID)
				if seen[k] {
					continue
				}
				if !includeSubagents && info.ParentID != "" {
					continue
				}
				row := codeSessionListRow{
					ID: info.SessionID, SessionID: info.SessionID,
					ParentID: info.ParentID, Title: info.Title,
					Agent: info.Agent, Model: info.Model, Provider: info.Provider,
					Variant: info.Variant, Status: "closed",
					Adapter: e.displayName(), AdapterID: aid, BufferID: bufferID,
					Closed: true, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt,
				}
				if ce := s.catalogEntryCopy(info.SessionID); ce != nil {
					if row.Title == "" {
						row.Title = ce.Title
					}
					row.FirstMessage = ce.FirstMessage
					row.LastMessage = ce.LastMessage
					row.Work = ce.Work
					if row.Agent == "" {
						row.Agent = ce.Agent
					}
					if row.UpdatedAt == 0 {
						row.UpdatedAt = ce.UpdatedAt
					}
					if row.CreatedAt == 0 {
						row.CreatedAt = ce.CreatedAt
					}
					if ce.AdapterID != "" {
						row.AdapterID = ce.AdapterID
						row.Adapter = ce.Adapter
						if ce.BufferID != "" {
							row.BufferID = ce.BufferID
						}
					}
					if ce.Running {
						row.Running = true
					}
					if !ce.Closed {
						row.Closed = false
						row.Status = "idle"
					}
				}
				if row.Title == "" {
					row.Title = row.ID
				}
				seen[k] = true
				rows = append(rows, row)
			}
		}
	}
	// Catalog entries cover closed per-buffer containers (stopped) without
	// starting anything.
	if s.sessionCatalog != nil || s.sessionCatalogPath() != "" {
		for _, ce := range s.catalogSortedEntries(includeSubagents) {
			if ce == nil || ce.SessionID == "" {
				continue
			}
			if !includeSubagents && ce.ParentID != "" {
				continue
			}
			aid := ce.AdapterID
			k := key(aid, ce.SessionID)
			if seen[k] {
				continue
			}
			// Also dedupe when the live view used a fallback adapter id.
			if seen[key(dynamicAdapterID(ce.BufferID), ce.SessionID)] {
				continue
			}
			row := codeSessionListRow{
				ID: ce.SessionID, SessionID: ce.SessionID,
				ParentID: ce.ParentID, Lane: ce.Lane, LaneKind: ce.LaneKind,
				Title: ce.Title, Agent: ce.Agent, Model: ce.Model,
				Provider: ce.Provider, Variant: ce.Variant,
				FirstMessage: ce.FirstMessage, LastMessage: ce.LastMessage,
				Status: ce.Status, Adapter: ce.Adapter, AdapterID: aid,
				BufferID: ce.BufferID, Work: ce.Work,
				// A catalog row with no live view is closed from this
				// service's perspective even if the persisted record was left
				// open by an unclean stop.
				Closed: true, Running: ce.Running,
				CreatedAt: ce.CreatedAt, UpdatedAt: ce.UpdatedAt,
			}
			if row.Title == "" {
				row.Title = row.ID
			}
			row.Status = "closed"
			seen[k] = true
			rows = append(rows, row)
		}
	}
	if filterDir != "" {
		filtered := make([]codeSessionListRow, 0, len(rows))
		for _, r := range rows {
			if r.Work == "" {
				continue
			}
			if abs, ok := absCwdForAttempt(s.legacyBaseCwd(), r.Work); ok && abs == filterDir {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}
	total := len(rows)
	if total > limit {
		rows = rows[:limit]
		return rows, total, true
	}
	return rows, total, false
}

func parseOptionalBoolField(req *JsonVal, key string) (bool, bool, string) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return false, false, ""
	}
	if v.Kind != JSONBool {
		return false, false, key + " must be a boolean"
	}
	return v.Boolean, true, ""
}

func (s *contextService) handleCodeSessionList(req *JsonVal, id any, audit *auditMeta) {
	includeSubagents := false
	if v, present, errMsg := parseOptionalBoolField(req, "show_subagents"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit,
			map[string]any{"op": "code-session", "action": "list"})
		return
	} else if present {
		includeSubagents = v
	}
	limit := MaxCodeSessionList
	dirFilter := ""
	if v := jsonGet(req, "dir"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || strings.TrimSpace(v.Str) == "" ||
			len(v.Str) > 4096 || servicePathHasControl(v.Str) ||
			!pathAttemptOK(v.Str) || isEphemeralAliasPath(v.Str) {
			s.respondError(id, "invalid_request",
				"dir must be a non-empty valid directory path", audit,
				map[string]any{"op": "code-session", "action": "list"})
			return
		}
		raw := strings.TrimSpace(v.Str)
		if abs, ok := absCwdForAttempt(s.legacyBaseCwd(), raw); ok &&
			strings.HasPrefix(abs, "/") {
			dirFilter = abs
		} else {
			s.respondError(id, "invalid_request",
				"cannot resolve dir", audit,
				map[string]any{"op": "code-session", "action": "list"})
			return
		}
	}
	if n, errMsg := optIntField(req, "limit"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit,
			map[string]any{"op": "code-session", "action": "list"})
		return
	} else if n != nil {
		if *n <= 0 || *n > MaxCodeSessionList {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("limit must be an integer between 1 and %d", MaxCodeSessionList),
				audit, map[string]any{"op": "code-session", "action": "list"})
			return
		}
		limit = *n
	}
	s.refreshSessionHistory()
	rows, total, dropped := s.codeSessionListRows(includeSubagents, limit, dirFilter)
	fields := map[string]any{
		"ok": true, "action": "list", "sessions": rows,
		"total": total, "dropped": dropped,
		"show_subagents": includeSubagents,
	}
	if dirFilter != "" {
		fields["dir"] = dirFilter
	}
	if s.vm != nil {
		fields["focus"] = s.vm.focus
	}
	s.respond(id, fields, audit)
}

func (s *contextService) reopenClosedSession(req *JsonVal, id any, audit *auditMeta, ce *codeSessionCatalogEntry) {
	// The session may be closed while another session in the SAME per-buffer
	// container is open: attach into the live container adapter instead of
	// trying to start a second container for the same buffer.
	if ce.BufferID != "" {
		if entry := s.containerEntry(ce.BufferID); entry != nil {
			s.attachClosedSessionInLiveBuffer(id, audit, ce, entry)
			return
		}
	}
	if s.supervisor == nil || s.supervisor.available() == false {
		msg := "container supervisor is not available"
		if s.supervisor != nil && s.supervisor.unavailable != "" {
			msg = s.supervisor.unavailable
		}
		s.respondError(id, "supervisor_unavailable", s.sanitizeContainerError(msg), audit,
			map[string]any{"op": "code-session", "action": "attach", "session_id": ce.SessionID})
		return
	}
	workAbs, code, msg := s.canonicalCwd(ce.Work)
	if code != "" {
		s.respondError(id, code, msg, audit,
			map[string]any{"op": "code-session", "action": "attach", "session_id": ce.SessionID})
		return
	}
	mounts := append([]containerMount(nil), ce.Mounts...)
	mrefs := append([]string(nil), ce.MountRefs...)
	mhash := ce.MountsHash
	if len(mounts) == 0 && strings.TrimSpace(mhash) == "" && s.supervisor != nil && s.supervisor.available() {
		cands, serr := s.supervisor.listMountCandidates(context.Background(), workAbs)
		if serr == nil {
			selected := defaultMountCandidates(cands, workAbs)
			mounts, mrefs = s.fillMountsFromCandidates(selected)
			mhash = mountsHash(mounts)
		}
	}
	if mhash == "" {
		mhash = mountsHash(mounts)
	}
	bufferID := ce.BufferID
	if bufferID == "" {
		bufferID = s.allocateBufferID()
	}
	if entry := s.containerEntry(bufferID); entry != nil {
		s.attachClosedSessionInLiveBuffer(id, audit, ce, entry)
		return
	}
	adapterID := dynamicAdapterID(bufferID)
	displayName := dynamicDisplayName(bufferID)
	title := ce.Title
	if title == "" {
		title = ce.SessionID
	}
	agent := ce.Agent
	rec := s.vm.createExternalView(adapterID, displayName, ce.SessionID, "", title, agent, "main", s.core)
	rec.currentDir = workAbs
	rec.Surface = "code-session"
	rec.Title = "Code: " + title
	ext := rec.External
	if ext != nil {
		ext.adapterRef = adapterID
		ext.Adapter = displayName
		ext.AdapterID = adapterID
		ext.BufferID = bufferID
		ext.bufferWork = workAbs
		ext.mountRefs = append([]string(nil), mrefs...)
		ext.Title = title
		ext.Agent = agent
		ext.Model = ce.Model
		ext.Provider = ce.Provider
		ext.Variant = ce.Variant
		ext.Reattach = "pending"
		ext.Status = "idle"
		ext.refreshDerived()
	}
	p := s.vm.paneForView(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.vm.activateView(s.core, p, rec.ID, true)
	entry := &containerBuffer{
		BufferID:        bufferID,
		WorkspaceID:     bufferID,
		AdapterID:       adapterID,
		DisplayName:     displayName,
		WorkRel:         workAbs,
		WorkAbs:         workAbs,
		Mounts:          mounts,
		MountsHash:      mhash,
		MountRefs:       mrefs,
		ViewID:          rec.ID,
		ViewIDs:         []string{rec.ID},
		SessionIDs:      []string{ce.SessionID},
		SessionID:       ce.SessionID,
		Title:           title,
		Agent:           agent,
		Model:           ce.Model,
		Provider:        ce.Provider,
		Variant:         ce.Variant,
		Pending:         true,
		State:           "resuming",
		Reopening:       true,
		ReopenSessionID: ce.SessionID,
		NetFingerprint:  s.networkFingerprintKey(),
	}
	s.containers[bufferID] = entry
	ctx, cancel := context.WithCancel(context.Background())
	entry.cancel = cancel
	supervisor := s.supervisor
	cfg := s.containerCfg
	done := make(chan struct{})
	entry.opDone = done
	go func() {
		defer close(done)
		supReq := containerSupervisorRequest{
			Schema:      "trich-opencode-buffer-request/v1",
			Action:      "ensure",
			Runtime:     supervisor.runtimeDir(),
			RuntimeKind: cfg.runtimeKind,
			ContextID:   s.contextID,
			BufferID:    entry.BufferID,
			WorkspaceID: entry.WorkspaceID,
			Work:        entry.WorkAbs,
			Mounts:      entry.Mounts,
			MountsHash:  entry.MountsHash,
			Image:       cfg.image,
		}
		resp, serr := supervisor.invoke(ctx, "ensure", supReq)
		select {
		case s.containerEvents <- containerEvent{Kind: "ensure_done", Entry: entry, Resp: resp, SupErr: serr}:
		case <-s.stopCh:
		}
	}()
	// Keep its catalog row visible (open/pending) while the container starts.
	ceCopy := *ce
	ceCopy.Closed = false
	s.catalogPut(&ceCopy)
	s.seq++
	snap := s.makeSnapshot(audit)
	resp := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"focus": s.vm.focus, "session_id": ce.SessionID, "title": title,
		"agent": agent, "adapter": displayName, "adapter_id": adapterID,
		"buffer_id": bufferID, "action": "session.attach",
		"attached": false, "pending": true, "created": false, "reopened": true,
	}
	if ce.Model != "" {
		resp["model"] = ce.Model
		resp["provider"] = ce.Provider
		resp["variant"] = ce.Variant
	}
	s.respond(id, resp, audit)
	s.publish(snap)
}

// attachClosedSessionInLiveBuffer opens a closed history session inside an
// already-running per-buffer container. It never starts/restarts a container
// and reuses the live adapter so opening a '-' row whose buffer is already open
// focuses/attaches in place instead of returning session_busy.
func (s *contextService) attachClosedSessionInLiveBuffer(id any, audit *auditMeta, ce *codeSessionCatalogEntry, entry *containerBuffer) {
	if s.vm == nil || ce == nil || entry == nil {
		s.respondError(id, "event_failed", "no active view manager", audit,
			map[string]any{"op": "code-session", "action": "attach",
				"session_id": ce.SessionID, "buffer_id": ce.BufferID})
		return
	}
	adapterID := entry.AdapterID
	if adapterID == "" {
		adapterID = dynamicAdapterID(entry.BufferID)
	}
	if rec := s.vm.findExternal(adapterID, ce.SessionID); rec != nil {
		p := s.vm.paneForView(rec.ID)
		if p == nil {
			p = s.vm.activePaneState()
		}
		if p == nil {
			s.respondError(id, "event_failed", "no active pane", audit, nil)
			return
		}
		s.vm.activateView(s.core, p, rec.ID, true)
		if ceCopy := s.catalogEntryCopy(ce.SessionID); ceCopy != nil && ceCopy.Closed {
			ceCopy.Closed = false
			if ceCopy.Status == "closed" || ceCopy.Status == "" {
				ceCopy.Status = "idle"
			}
			s.catalogPut(ceCopy)
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
			"focus": s.vm.focus, "session_id": ce.SessionID, "title": ce.Title,
			"agent": ce.Agent, "adapter_id": adapterID, "buffer_id": entry.BufferID,
			"action": "session.attach", "attached": true, "created": false,
			"pane": p.ID,
		}
		if rec.External != nil {
			fields["adapter"] = rec.External.Adapter
		}
		s.respond(id, fields, audit)
		s.publish(snap)
		return
	}
	if entry.Pending || entry.Creating {
		s.respondError(id, "session_busy", "session buffer is still starting", audit,
			map[string]any{"op": "code-session", "action": "attach",
				"session_id": ce.SessionID, "buffer_id": entry.BufferID})
		return
	}
	ae := s.adapterEntryForID(adapterID)
	if ae == nil || ae.Adapter == nil {
		s.respondError(id, "adapter_unavailable", "container adapter is unavailable", audit,
			map[string]any{"op": "code-session", "action": "attach", "session_id": ce.SessionID,
				"adapter_id": adapterID, "buffer_id": entry.BufferID})
		return
	}
	result, events, err := ae.Adapter.AttachSession(ce.SessionID)
	if err != nil {
		fields := map[string]any{
			"adapter": ae.displayName(), "adapter_id": adapterID,
			"op": "code-session", "action": "attach", "session_id": ce.SessionID,
			"buffer_id": entry.BufferID,
		}
		if errors.Is(err, ErrOpenCodeSessionNotFound) {
			s.respondError(id, "session_not_found",
				"unknown opencode session: "+TruncBytes(ce.SessionID, 120), audit, fields)
			return
		}
		s.respondError(id, "adapter_error", err.Error(), audit, fields)
		return
	}
	existed := s.vm.findExternal(adapterID, ce.SessionID) != nil
	for _, ev := range events {
		if ev.AdapterID == "" {
			ev.AdapterID = adapterID
		}
		s.applyOpenCodeEventQuiet(ev)
	}
	rec := s.vm.findExternal(adapterID, ce.SessionID)
	title := ce.Title
	if strings.TrimSpace(result.Title) != "" {
		title = result.Title
	}
	if title == "" {
		title = ce.SessionID
	}
	agent := ce.Agent
	if result.Agent != "" {
		agent = SanitizeCatalogText(result.Agent, MaxOpenCodeCatalogID)
	}
	if rec == nil {
		rec, _ = s.ensureExternalRecord(adapterID, ce.SessionID, "", title, agent, "main")
	}
	if rec == nil {
		s.respondError(id, "event_failed", "cannot create session view", audit, nil)
		return
	}
	rec.currentDir = entry.WorkRel
	rec.Surface = "code-session"
	rec.Title = "Code: " + title
	ext := rec.External
	if ext != nil {
		ext.adapterRef = adapterID
		ext.Adapter = entry.DisplayName
		ext.AdapterID = adapterID
		ext.BufferID = entry.BufferID
		ext.bufferWork = entry.WorkRel
		ext.mountRefs = append([]string(nil), entry.MountRefs...)
		ext.ContainerRef = entry.Container
		ext.Lane = "main"
		ext.LaneKind = "main"
		ext.ParentSessionID = ""
		ext.Title = title
		ext.Agent = agent
		if ce.Model != "" {
			ext.Model = ce.Model
			ext.Provider = ce.Provider
			ext.Variant = ce.Variant
		}
		if result.Model != "" {
			ext.Model = SanitizeCatalogText(result.Model, MaxOpenCodeCatalogID)
		}
		if result.Provider != "" {
			ext.Provider = SanitizeCatalogText(result.Provider, MaxOpenCodeCatalogID)
		}
		if result.Variant != "" {
			ext.Variant = SanitizeCatalogText(result.Variant, 64)
		}
		ext.Reattach = "attached"
		ext.Status = "idle"
		ext.clearActiveError()
		ext.refreshDerived()
	}
	s.exposeAdapterID(ext)
	p := s.vm.paneForView(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.vm.activateView(s.core, p, rec.ID, true)
	if ceCopy := s.catalogEntryCopy(ce.SessionID); ceCopy != nil && ceCopy.Closed {
		ceCopy.Closed = false
		ceCopy.Status = "idle"
		if ceCopy.Title == "" {
			ceCopy.Title = title
		}
		s.catalogPut(ceCopy)
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	adapterName := result.Adapter
	if adapterName == "" {
		adapterName = entry.DisplayName
	}
	actionName := result.Action
	if actionName == "" {
		actionName = "session.attach"
	}
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"focus": s.vm.focus, "session_id": ce.SessionID, "title": title,
		"agent": agent, "adapter": adapterName, "adapter_id": adapterID,
		"buffer_id": entry.BufferID, "action": actionName,
		"attached": true, "created": !existed, "pane": p.ID,
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handleContainerReopenDone(e *containerBuffer, ev containerEvent) {
	if ev.SupErr != nil {
		s.failContainerBuffer(e, ev.SupErr.message, true)
		return
	}
	resp := ev.Resp
	if msg := s.validateContainerResponse(e, resp, false); msg != "" {
		s.failContainerBuffer(e, msg, true)
		return
	}
	password, pwSecrets, err := readSupervisorPassword(resp)
	if err != nil {
		s.failContainerBuffer(e, err.Error(), true)
		return
	}
	urlStr, _ := validateLoopbackURL(resp.URL)
	e.Secrets = append(e.Secrets, pwSecrets...)
	e.Container = responseContainerName(resp)
	e.ContainerID = strings.TrimSpace(resp.ContainerID)
	e.Runtime = strings.TrimSpace(resp.Runtime)
	e.Version = strings.TrimSpace(resp.Version)
	e.ContainerRef = e.Container
	adapter, aerr := newHTTPOpenCodeAdapterWithRawToken(urlStr, e.DisplayName,
		"opencode:"+password, e.WorkAbs, nil, int(s.reattachDelay/1e6))
	if aerr != nil {
		s.failContainerBuffer(e, "cannot create container adapter", true)
		return
	}
	s.addAdapterRedaction(adapter, resp, password)
	if err := s.addDynamicAdapter(e, adapter); err != nil {
		adapter.Close()
		s.failContainerBuffer(e, "cannot register container adapter", true)
		return
	}
	s.ensureExtEvents()
	s.finishContainerNetworkState(e)
	for _, vid := range e.ViewIDs {
		rec := s.vm.byID[vid]
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		ext.Adapter = e.DisplayName
		ext.AdapterID = e.AdapterID
		ext.BufferID = e.BufferID
		ext.bufferWork = e.WorkRel
		rec.currentDir = e.WorkRel
		ext.mountRefs = append([]string(nil), e.MountRefs...)
		ext.ContainerRef = e.Container
		s.exposeAdapterID(ext)
	}
	e.Pending = false
	e.State = "reattaching"
	emit := s.adapterEmitFunc(e.AdapterID)
	if h, ok := adapter.(restoringOpenCodeAdapter); ok {
		s.startRestoredHTTPAdapter(h, e.AdapterID, []string{e.ReopenSessionID}, emit)
	} else {
		adapter.Start(emit)
	}
	s.scheduleAdapterReattachTimeout(e.AdapterID)
	s.seq++
	audit := &auditMeta{Source: "container", Actor: "adapter:" + e.AdapterID}
	snap := s.makeSnapshot(audit)
	s.publish(snap)
}

func (s *contextService) deleteClosedSession(req *JsonVal, id any, audit *auditMeta, ce *codeSessionCatalogEntry) {
	if s.supervisor == nil || s.supervisor.available() == false {
		msg := "container supervisor is not available"
		if s.supervisor != nil && s.supervisor.unavailable != "" {
			msg = s.supervisor.unavailable
		}
		s.respondError(id, "supervisor_unavailable", s.sanitizeContainerError(msg), audit,
			map[string]any{"op": "code-session", "action": "delete",
				"session_id": ce.SessionID, "no_mutation": true})
		return
	}
	// Optimistically remove from the history list; a failure restores it via
	// the closed_delete_done event.
	removedCatalog := s.catalogRemove(ce.SessionID)
	entry := *ce
	entry.Mounts = append([]containerMount(nil), ce.Mounts...)
	entry.MountRefs = append([]string(nil), ce.MountRefs...)
	entry.Closed = true
	entryCopy := &entry
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "action": "delete",
		"session_id": ce.SessionID, "deleted": true, "pending": true,
		"adapter": ce.Adapter, "adapter_id": ce.AdapterID,
		"buffer_id": ce.BufferID, "deleted_view_ids": []string{},
	}
	if p := s.vm.activePaneState(); p != nil {
		fields["pane"] = p.ID
	}
	if s.vm != nil {
		fields["focus"] = s.vm.focus
	}
	s.respond(id, fields, audit)
	s.publish(snap)
	_ = removedCatalog
	supervisor := s.supervisor
	cfg := s.containerCfg
	workAbs, code, msg := s.canonicalCwd(ce.Work)
	if code != "" {
		s.catalogPut(entryCopy)
		s.containerEvents <- containerEvent{
			Kind: "closed_delete_done", ClosedDeleteEntry: entryCopy,
			ClosedDeleteErr: s.sanitizeContainerError(msg),
		}
		return
	}
	bufferID := ce.BufferID
	if bufferID == "" {
		bufferID = s.allocateBufferID()
	}
	adapterID := dynamicAdapterID(bufferID)
	displayName := dynamicDisplayName(bufferID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
		defer cancel()
		supReq := containerSupervisorRequest{
			Schema:      "trich-opencode-buffer-request/v1",
			Action:      "ensure",
			Runtime:     supervisor.runtimeDir(),
			RuntimeKind: cfg.runtimeKind,
			ContextID:   s.contextID,
			BufferID:    bufferID,
			WorkspaceID: bufferID,
			Work:        workAbs,
			Mounts:      entry.Mounts,
			MountsHash:  entry.MountsHash,
			Image:       cfg.image,
		}
		resp, serr := supervisor.invoke(ctx, "ensure", supReq)
		var derr error
		if serr != nil {
			derr = errors.New(serr.message)
		} else if resp == nil {
			derr = errors.New("container supervisor returned no response")
		} else {
			urlStr, uerr := validateLoopbackURL(resp.URL)
			if uerr != nil {
				derr = errors.New("container supervisor returned an invalid loopback url")
			} else {
				pw, _, perr := readSupervisorPassword(resp)
				if perr != nil {
					derr = perr
				} else {
					adapter, aerr := newHTTPOpenCodeAdapterWithRawToken(urlStr, displayName,
						"opencode:"+pw, workAbs, nil, 0)
					if aerr != nil {
						derr = errors.New("cannot create container adapter")
					} else if del, ok := adapter.(interface{ DeleteSession(string) error }); ok {
						derr = del.DeleteSession(ce.SessionID)
						adapter.Close()
					} else {
						adapter.Close()
						derr = errors.New("opencode adapter does not support session delete")
					}
				}
			}
		}
		// Always best-effort stop a container we started just for deletion so
		// deleting a closed history row does not leak a running container.
		stopReq := containerSupervisorRequest{
			Schema:      "trich-opencode-buffer-request/v1",
			Action:      "stop",
			RuntimeKind: cfg.runtimeKind,
			ContextID:   s.contextID,
			BufferID:    bufferID,
			WorkspaceID: bufferID,
			Work:        workAbs,
			Mounts:      entry.Mounts,
			MountsHash:  entry.MountsHash,
			Image:       cfg.image,
		}
		_, _ = supervisor.invoke(context.Background(), "stop", stopReq)
		errText := ""
		if derr != nil {
			errText = sanitizeContainerText(derr.Error(), 255)
		}
		select {
		case s.containerEvents <- containerEvent{
			Kind: "closed_delete_done", ClosedDeleteEntry: entryCopy,
			ClosedDeleteErr: errText,
		}:
		case <-s.stopCh:
		}
	}()
	_ = adapterID
}

func (s *contextService) handleClosedDeleteDone(ev containerEvent) {
	if strings.TrimSpace(ev.ClosedDeleteErr) == "" || ev.ClosedDeleteEntry == nil {
		return
	}
	e := *ev.ClosedDeleteEntry
	e.Mounts = append([]containerMount(nil), ev.ClosedDeleteEntry.Mounts...)
	e.MountRefs = append([]string(nil), ev.ClosedDeleteEntry.MountRefs...)
	e.Closed = true
	s.catalogPut(&e)
	if s.seq >= 0 {
		s.seq++
		snap := s.makeSnapshot(&auditMeta{Source: "container", Actor: "adapter"})
		s.publish(snap)
	}
}
