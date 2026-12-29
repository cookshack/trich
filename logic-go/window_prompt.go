package logic

import "sort"

/* Host-window-only transient prompt draft bridge. Prompt content/actions
 * stay window-owned; the service persists only active unsent drafts so
 * restore-save can round-trip them and the window can rehydrate them on
 * attach. Draft text never enters state/view snapshots/logs/agent replies. */
func (s *contextService) windowPromptsSlice() []restorePromptDraft {
	if s.windowPrompts == nil {
		return []restorePromptDraft{}
	}
	keys := make([]string, 0, len(s.windowPrompts))
	for view := range s.windowPrompts {
		keys = append(keys, view)
	}
	sort.Strings(keys)
	out := make([]restorePromptDraft, 0, len(keys))
	for _, view := range keys {
		d := s.windowPrompts[view]
		if s.vm != nil && s.vm.byID[view] == nil {
			continue
		}
		if validRestorePromptDraft(d) {
			out = append(out, d)
		}
	}
	return out
}

func (s *contextService) handleWindowPromptOp(req *JsonVal, id any, audit *auditMeta) {
	if audit == nil || audit.Source != "window" || audit.Actor != "window" {
		s.respondError(id, "capability_denied",
			"window-prompt is only available to the host window", audit,
			map[string]any{"op": "window-prompt", "reason": "host_window_required",
				"no_mutation": true})
		return
	}
	action := getStrReq(req, "action")
	if action == "" {
		action = "list"
	}
	if action == "list" {
		s.respond(id, map[string]any{"ok": true, "prompts": s.windowPromptsSlice()}, audit)
		return
	}
	view := getStrReq(req, "view")
	if action == "clear" {
		if view == "" || !validRestoreIdentifier(view) {
			s.respondError(id, "invalid_request", "invalid prompt view", audit,
				map[string]any{"no_mutation": true})
			return
		}
		if s.windowPrompts != nil {
			delete(s.windowPrompts, view)
		}
		s.respond(id, map[string]any{"ok": true, "action": "clear", "view": view}, audit)
		return
	}
	if action != "set" {
		s.respondError(id, "invalid_request", "invalid window-prompt action", audit,
			map[string]any{"no_mutation": true})
		return
	}
	d := restorePromptDraft{
		View:   view,
		Kind:   getStrReq(req, "kind"),
		Text:   getStrReq(req, "text"),
		Cursor: 0,
	}
	if cv := jsonGet(req, "cursor"); cv != nil && cv.Kind == JSONNumber {
		if n, ok := jsonIntStrict(cv); ok {
			d.Cursor = int(n)
		}
	}
	if !validRestorePromptDraft(d) {
		s.respondError(id, "invalid_request", "invalid prompt draft", audit,
			map[string]any{"no_mutation": true})
		return
	}
	if s.vm == nil || s.vm.byID[d.View] == nil {
		s.respondError(id, "view_not_found", "prompt owner view not found", audit,
			map[string]any{"no_mutation": true})
		return
	}
	if s.windowPrompts == nil {
		s.windowPrompts = make(map[string]restorePromptDraft)
	}
	s.windowPrompts[d.View] = d
	s.respond(id, map[string]any{"ok": true, "action": "set", "view": d.View}, audit)
}
