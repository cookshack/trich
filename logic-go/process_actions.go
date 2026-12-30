package logic

// Owner-approved process actions and host-window-only action capability
// (todo 063). Copy PID/detail is host-local; focus-session/open-log are
// read-only; signal is the explicit owner-requested process-control action
// (key k / top signal). All other destructive/deferred requests
// (stop/restart/kill/renice/attach/etc.) remain explicitly refused with
// structured no-mutation errors.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	processActionsCapability = "process-actions"
	processActionFocus       = "focus-session"
	processActionOpenLog     = "open-log"
	processActionSignal      = "signal"
)

func helloRequestsProcessActions(req *JsonVal) bool {
	if cv := jsonGet(req, "capabilities"); cv != nil && cv.Kind == JSONArray {
		for _, it := range cv.Items {
			if it != nil && it.Kind == JSONString && it.Str == processActionsCapability {
				return true
			}
		}
	}
	return false
}

// processActionsGrantFor is the separate host-window-only action capability
// matrix. The processes view capability (including --processes-access=socket)
// never grants actions: socket transports must present the per-instance host
// token, and read-only/agent/container roles are always denied.
func (s *contextService) processActionsGrantFor(role, transport string, requested, hostTokenOK bool) bool {
	if !requested {
		return false
	}
	if roleRank(role) < 2 {
		return false
	}
	if s.procAccessMode == "off" {
		return false
	}
	if transport == "stdio" {
		return true
	}
	return hostTokenOK && s.hostToken != ""
}

func isProcessActionName(action string) bool {
	if action == processActionFocus || action == processActionOpenLog ||
		action == processActionSignal {
		return true
	}
	return isDeferredProcessAction(action)
}

// isDeferredProcessAction names the owner-approved deferred/destructive
// surface. These names are recognized only so the service can return a
// structured refusal; no implementation path or syscall exists for them.
func isDeferredProcessAction(action string) bool {
	switch action {
	case "stop", "restart", "send-signal", "kill", "terminate",
		"renice", "nice", "setpriority", "attach", "detach", "control",
		"process-control", "pause", "resume", "stop-context",
		"restart-context", "stop-container", "restart-container",
		"stop-session", "restart-session":
		return true
	}
	return false
}

// procAuditToken bounds an attribution identifier for safe stderr audit logs.
func procAuditToken(s string, max int) string {
	if max <= 0 {
		max = 64
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s) && len(out) < max; i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' || c == ':' {
			out = append(out, c)
		}
	}
	return string(out)
}

func (s *contextService) logProcessAction(action, decision string, ok bool, audit *auditMeta,
	kind, profile, context, reason string, noMutation bool) {
	// Only host-window action-capable connections emit the additive safe
	// service audit log; denial responses for non-host/agent connections stay
	// structured in the reply (preserving agent-cli stdout/stderr contracts).
	if s == nil || s.cur == nil || !s.cur.procActionsGranted {
		return
	}
	source, actor := "", ""
	if audit != nil {
		source = SanitizeAudit(audit.Source)
		actor = SanitizeAudit(audit.Actor)
	}
	okv := 0
	if ok {
		okv = 1
	}
	nm := 0
	if noMutation {
		nm = 1
	}
	// Safe additive audit log: action/result/source/actor/target attribution
	// kind/profile/context/decision/reason only. Never PID, comm, cmdline,
	// env, raw paths, log contents, tokens, or secrets.
	fmt.Fprintf(os.Stderr,
		"trich-slice: info process_action action=%s decision=%s ok=%d source=%s actor=%s kind=%s profile=%s context=%s reason=%s no_mutation=%d\n",
		procAuditToken(action, 32), procAuditToken(decision, 24), okv,
		procAuditToken(source, 32), procAuditToken(actor, 32),
		procAuditToken(kind, 24), procAuditToken(profile, 64),
		procAuditToken(context, 64), procAuditToken(reason, 64), nm)
}

func processActionTargetSummary(row processesRow) (kind, profile, context string) {
	b := normalizeProcessesTrich(row.Trich)
	return b.Kind, b.Profile, b.Context
}

func (s *contextService) respondProcessActionDenied(id any, audit *auditMeta, action string) {
	s.logProcessAction(action, "denied", false, audit, "", "", "", "capability_denied", true)
	reason := "missing_action_capability"
	if s.cur != nil && roleRank(s.cur.role) < 2 {
		reason = "role_denied"
	} else if s.cur != nil && s.cur.transport != "stdio" {
		reason = "host_window_required"
	}
	s.respondError(id, "capability_denied",
		"process-actions capability denied for this connection", audit,
		map[string]any{
			"capability":  processActionsCapability,
			"op":          "processes",
			"action":      action,
			"reason":      reason,
			"policy":      "denied",
			"no_mutation": true,
		})
}

func (s *contextService) respondProcessActionUnsupported(id any, audit *auditMeta, action string) {
	s.logProcessAction(action, "deferred", false, audit, "", "", "", "unsupported", true)
	s.respondError(id, "unsupported",
		"destructive process actions are not enabled", audit,
		map[string]any{
			"capability":  processActionsCapability,
			"op":          "processes",
			"action":      action,
			"reason":      "destructive_action_deferred",
			"policy":      "deferred",
			"no_mutation": true,
		})
}

func (s *contextService) respondProcessActionOutOfScope(id any, audit *auditMeta, action string,
	row processesRow) {
	kind, profile, context := processActionTargetSummary(row)
	s.logProcessAction(action, "denied", false, audit, kind, profile, context, "action_out_of_scope", true)
	s.respondError(id, "action_out_of_scope",
		"action target is outside this instance", audit,
		map[string]any{
			"op":             "processes",
			"action":         action,
			"target_kind":    kind,
			"target_profile": profile,
			"target_context": context,
			"reason":         "other_instance",
			"policy":         "own_instance_only",
			"no_mutation":    true,
		})
}

func (s *contextService) respondProcessActionStale(id any, audit *auditMeta, action, reason string,
	row *processesRow) {
	kind, profile, context := "", "", ""
	if row != nil {
		kind, profile, context = processActionTargetSummary(*row)
	}
	s.logProcessAction(action, "stale", false, audit, kind, profile, context, reason, true)
	s.respondError(id, "stale_row",
		"selected process row is stale or no longer selected; no action taken", audit,
		map[string]any{
			"op":          "processes",
			"action":      action,
			"reason":      reason,
			"policy":      "revalidate_pid_starttime",
			"no_mutation": true,
		})
}

func (s *contextService) respondProcessActionInvalid(id any, audit *auditMeta, action, msg string) {
	s.logProcessAction(action, "denied", false, audit, "", "", "", "invalid_request", true)
	s.respondError(id, "invalid_request", msg, audit,
		map[string]any{
			"op":          "processes",
			"action":      action,
			"no_mutation": true,
		})
}

// processRowOwnScope reports whether the row is attributable to this instance.
// Rows attributed to another context/profile are out of scope; unattributed
// ("other") local rows are not treated as cross-instance but cannot focus a
// session unless one exists. Copy remains host-local on every visible row.
func (s *contextService) processRowOwnScope(row processesRow) bool {
	b := normalizeProcessesTrich(row.Trich)
	if b.Context != "" {
		return b.Context == s.contextID
	}
	if b.Profile != "" {
		own := ""
		if s.profileConfig != nil {
			own = s.profileConfig.Profile
		}
		if own != "" {
			return b.Profile == own
		}
		// No profile config: a non-empty foreign profile with no context
		// cannot be proven local.
		return false
	}
	return true
}

func (s *contextService) selectedProcessRow(st *processesState) ([]processesRow, string, *processesRow) {
	rows := processesFilteredSorted(st)
	selectedID := st.SelectedID
	if len(rows) == 0 {
		return rows, "", nil
	}
	found := -1
	for i := range rows {
		if rows[i].ID == selectedID {
			found = i
			break
		}
	}
	if found < 0 {
		idx := st.Cursor
		if idx < 0 {
			idx = 0
		}
		if idx >= len(rows) {
			idx = len(rows) - 1
		}
		found = idx
		selectedID = rows[idx].ID
	}
	return rows, selectedID, &rows[found]
}

type processActionTarget struct {
	rowID     string
	pid       int
	starttime int64
	hasPID    bool
	hasStart  bool
}

func parseProcessActionTarget(req *JsonVal, action string) (processActionTarget, string) {
	t := processActionTarget{}
	if v := jsonGet(req, "row_id"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return t, "row_id must be a string"
		}
		t.rowID = v.Str
	}
	if v := jsonGet(req, "pid"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > 1<<30 {
			return t, "pid must be a non-negative integer"
		}
		t.pid, t.hasPID = n, true
	}
	if v := jsonGet(req, "starttime"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 {
			return t, "starttime must be a non-negative integer"
		}
		t.starttime, t.hasStart = int64(n), true
	}
	if t.hasPID != t.hasStart {
		return t, "pid and starttime must be supplied together"
	}
	if t.rowID != "" {
		parts := strings.Split(t.rowID, ":")
		if len(parts) != 2 {
			return t, "row_id must be <pid>:<starttime>"
		}
		pid, err1 := strconv.Atoi(parts[0])
		start, err2 := strconv.ParseInt(parts[1], 10, 64)
		if err1 != nil || err2 != nil || pid < 0 || start < 0 {
			return t, "row_id must be <pid>:<starttime>"
		}
		if t.hasPID && (pid != t.pid || start != t.starttime) {
			return t, "row_id does not match pid/starttime"
		}
		t.pid, t.starttime, t.hasPID, t.hasStart = pid, start, true, true
	}
	return t, ""
}

// validateActionRow revalidates the selected row identity (pid+starttime) and
// own-instance scope immediately before acting. It returns nil row plus a
// structured error code/reason; never acts on a reused/stale PID.
func (s *contextService) validateActionRow(st *processesState, target processActionTarget,
	action string) (*processesRow, string, string, bool) {
	rows, selectedID, _ := s.selectedProcessRow(st)
	wantID := target.rowID
	if wantID == "" && target.hasPID && target.hasStart {
		wantID = fmt.Sprintf("%d:%d", target.pid, target.starttime)
	}
	if wantID == "" {
		if selectedID == "" {
			return nil, "stale_row", "no_selection", false
		}
		wantID = selectedID
		if target.hasPID && (target.pid != 0) {
			// Explicit pid/starttime absent row_id handled above.
		}
	}
	var found *processesRow
	for i := range rows {
		if rows[i].ID == wantID {
			found = &rows[i]
			break
		}
	}
	if found != nil {
		if selectedID != "" && found.ID != selectedID {
			return found, "stale_row", "selection_changed", false
		}
		if target.hasPID && (target.pid != found.PID || target.starttime != found.Starttime) {
			return found, "stale_row", "target_mismatch", false
		}
		if !s.processRowOwnScope(*found) {
			return found, "action_out_of_scope", "other_instance", false
		}
		return found, "", "", true
	}
	if wantID != "" {
		parts := strings.Split(wantID, ":")
		pid := -1
		var start int64 = -1
		if len(parts) == 2 {
			if p, e1 := strconv.Atoi(parts[0]); e1 == nil {
				pid = p
			}
			if stv, e2 := strconv.ParseInt(parts[1], 10, 64); e2 == nil {
				start = stv
			}
		}
		if pid >= 0 {
			for i := range rows {
				if rows[i].PID == pid && (start < 0 || rows[i].Starttime != start) {
					return &rows[i], "stale_row", "reused", false
				}
			}
		}
		return nil, "stale_row", "vanished", false
	}
	return nil, "stale_row", "no_selection", false
}

// findOwnSessionViewForRow maps an attributed row's safe session/buffer ref to
// an existing external Code view in this context. No new adapter/agent attach
// or cross-instance lookup is performed.
func (s *contextService) findOwnSessionViewForRow(row processesRow) (*serviceViewRec, string, string) {
	if s.vm == nil {
		return nil, "session_not_found", "no_session"
	}
	b := normalizeProcessesTrich(row.Trich)
	ref := b.Session
	if ref == "" {
		ref = b.Container
	}
	if ref == "" {
		return nil, "session_not_found", "no_session"
	}
	matches := []*serviceViewRec{}
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		if rec.External.BufferID == ref || rec.External.SessionID == ref {
			matches = append(matches, rec)
		}
	}
	if len(matches) == 0 {
		return nil, "session_not_found", "no_matching_session_view"
	}
	if len(matches) > 1 {
		for _, rec := range matches {
			if rec.ID == s.vm.focus {
				return rec, "", ""
			}
		}
		// Prefer a unique active/visible occurrence if present.
		if p := s.vm.paneShowingView(matches[0].ID); p != nil {
			for _, rec := range matches[1:] {
				if s.vm.paneShowingView(rec.ID) == p {
					continue
				}
				return nil, "session_ambiguous", "multiple_session_views"
			}
			return matches[0], "", ""
		}
		return nil, "session_ambiguous", "multiple_session_views"
	}
	return matches[0], "", ""
}

func parseProcessSignalValue(req *JsonVal) (int, string) {
	if v := jsonGet(req, "signal"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONNumber && v.Kind != JSONString {
			return 0, "signal must be an integer 1..64"
		}
		var n int
		if v.Kind == JSONNumber {
			nv, ok := jsonIntStrict(v)
			if !ok {
				return 0, "signal must be an integer 1..64"
			}
			n = nv
		} else {
			nv, err := strconv.Atoi(strings.TrimSpace(v.Str))
			if err != nil {
				return 0, "signal must be an integer 1..64"
			}
			n = nv
		}
		if n < 1 || n > 64 {
			return 0, "signal must be an integer 1..64"
		}
		return n, ""
	}
	return int(syscall.SIGTERM), ""
}

// verifySignalTarget re-reads the real local /proc entry for pid immediately
// before signalling and requires the sampled starttime to match. This keeps
// fixture/custom proc-root rows from ever signalling an unrelated local PID
// and refuses vanished/reused targets. Only the configured service process
// namespace's real /proc is consulted, never the fixture root.
func verifySignalTarget(pid int, starttime int64) (code, reason string) {
	if pid <= 0 {
		return "stale_row", "invalid_pid"
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
			return "stale_row", "vanished"
		}
		return "stale_row", "properties_unavailable"
	}
	parsed, ok := parseProcStatLine(string(data))
	if !ok || parsed.PID != pid {
		return "stale_row", "vanished"
	}
	if parsed.Starttime != starttime {
		return "stale_row", "reused"
	}
	return "", ""
}

func (s *contextService) handleApprovedProcessAction(req *JsonVal, id any, audit *auditMeta,
	rec *serviceViewRec, action string,
	finishMut func(map[string]any), finishNoSeq func(map[string]any),
	errorNoMutation func(string, string, map[string]any)) {
	st := rec.Processes
	if st == nil {
		errorNoMutation("invalid_request", "processes state unavailable", nil)
		return
	}
	target, perr := parseProcessActionTarget(req, action)
	if perr != "" {
		s.respondProcessActionInvalid(id, audit, action, perr)
		return
	}
	row, code, reason, ok := s.validateActionRow(st, target, action)
	if !ok {
		if code == "action_out_of_scope" && row != nil {
			s.respondProcessActionOutOfScope(id, audit, action, *row)
			return
		}
		s.respondProcessActionStale(id, audit, action, reason, row)
		return
	}
	kind, profile, context := processActionTargetSummary(*row)
	switch action {
	case processActionOpenLog:
		// Bounded read-only own-instance log view metadata. The host reads its
		// own runtime service.log/host.log into an ephemeral bounded overlay;
		// the service never returns or logs raw log contents and never mutates
		// context state (seq unchanged).
		s.logProcessAction(action, "allowed", true, audit, kind, profile, context, "own_logs", true)
		finishNoSeq(map[string]any{
			"action":         action,
			"mode":           "host-local",
			"sources":        []string{"service.log", "host.log"},
			"bounded":        true,
			"read_only":      true,
			"no_mutation":    true,
			"policy":         "allowed",
			"target_kind":    kind,
			"target_profile": profile,
			"target_context": context,
			"view_id":        rec.ID,
		})
		return
	case processActionSignal:
		if filepath.Clean(s.procRootPath()) != "/proc" {
			s.logProcessAction(action, "denied", false, audit, kind, profile, context, "non_live_proc_root", true)
			errorNoMutation("unsupported", "signalling requires a live /proc process namespace", map[string]any{
				"action":         action,
				"policy":         "live_proc_required",
				"reason":         "non_live_proc_root",
				"capability":     processActionsCapability,
				"target_kind":    kind,
				"target_profile": profile,
				"target_context": context,
			})
			return
		}
		sigVal, sigMsg := parseProcessSignalValue(req)
		if sigMsg != "" {
			s.logProcessAction(action, "denied", false, audit, kind, profile, context, "invalid_signal", true)
			errorNoMutation("invalid_request", sigMsg, map[string]any{
				"action":         action,
				"policy":         "allowed",
				"capability":     processActionsCapability,
				"target_kind":    kind,
				"target_profile": profile,
				"target_context": context,
			})
			return
		}
		if code, reason := verifySignalTarget(row.PID, row.Starttime); code != "" {
			s.logProcessAction(action, "stale", false, audit, kind, profile, context, reason, true)
			s.respondProcessActionStale(id, audit, action, reason, row)
			return
		}
		err := syscall.Kill(row.PID, syscall.Signal(sigVal))
		if err != nil {
			if errors.Is(err, syscall.ESRCH) {
				s.logProcessAction(action, "stale", false, audit, kind, profile, context, "vanished", true)
				s.respondProcessActionStale(id, audit, action, "vanished", row)
				return
			}
			if errors.Is(err, syscall.EPERM) {
				s.logProcessAction(action, "denied", false, audit, kind, profile, context, "permission_denied", true)
				errorNoMutation("permission_denied", "not permitted to signal selected process", map[string]any{
					"action":         action,
					"signal":         sigVal,
					"policy":         "allowed",
					"capability":     processActionsCapability,
					"target_kind":    kind,
					"target_profile": profile,
					"target_context": context,
				})
				return
			}
			s.logProcessAction(action, "failed", false, audit, kind, profile, context, "signal_failed", true)
			errorNoMutation("signal_failed", "failed to signal selected process", map[string]any{
				"action":         action,
				"signal":         sigVal,
				"policy":         "allowed",
				"capability":     processActionsCapability,
				"target_kind":    kind,
				"target_profile": profile,
				"target_context": context,
			})
			return
		}
		s.logProcessAction(action, "allowed", true, audit, kind, profile, context, "signal_sent", true)
		finishNoSeq(map[string]any{
			"action":         action,
			"signal":         sigVal,
			"delivered":      true,
			"changed":        false,
			"no_mutation":    true,
			"policy":         "allowed",
			"capability":     processActionsCapability,
			"target_kind":    kind,
			"target_profile": profile,
			"target_context": context,
			"view_id":        rec.ID,
		})
		return
	case processActionFocus:
		view, code, reason := s.findOwnSessionViewForRow(*row)
		if view == nil {
			s.logProcessAction(action, "denied", false, audit, kind, profile, context, code, true)
			errorNoMutation(code, "no existing Code session/view for selected row: "+reason, map[string]any{
				"action":         action,
				"reason":         reason,
				"policy":         "existing_view_only",
				"capability":     processActionsCapability,
				"target_kind":    kind,
				"target_profile": profile,
				"target_context": context,
			})
			return
		}
		p := s.vm.paneShowingView(view.ID)
		if p == nil {
			p = s.vm.activePaneState()
		}
		if p == nil {
			s.logProcessAction(action, "failed", false, audit, kind, profile, context, "event_failed", true)
			errorNoMutation("event_failed", "no active pane", map[string]any{
				"action": action,
			})
			return
		}
		s.vm.activateView(s.core, p, view.ID, true)
		s.logProcessAction(action, "allowed", true, audit, kind, profile, context, "focus_existing_view", false)
		finishMut(map[string]any{
			"action":         action,
			"focus":          s.vm.focus,
			"target_view":    view.ID,
			"pane":           p.ID,
			"policy":         "allowed",
			"changed":        true,
			"target_kind":    kind,
			"target_profile": profile,
			"target_context": context,
			"view_id":        rec.ID,
		})
		return
	}
	errorNoMutation("invalid_request", "unknown processes action", nil)
}
