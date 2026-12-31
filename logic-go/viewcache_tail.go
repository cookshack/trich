package logic

import (
	"fmt"
	"strings"
)

func renderExternalTailRows(ext *externalViewState, partsHaveRows bool) []viewRowItem {
	rows := []viewRowItem{}
	addLine := func(id, kind, text string, actions []map[string]any) {
		r := viewRowItem{
			Row: len(rows), ID: id, Kind: kind, Text: text, Actions: actions,
			Cells: []viewCell{{Text: text, Kind: kind, X: 0, Cols: len(text)}},
			Hit:   &viewHitRegion{X: 0, Y: len(rows), Cols: len(text), Rows: 1},
		}
		rows = append(rows, r)
	}
	if ext == nil {
		addLine("empty", "note", "(no output)", nil)
		return rows
	}
	for _, perm := range ext.Permissions {
		text := "Permission: " + perm.Action
		if len(perm.Resources) > 0 {
			text += " " + strings.Join(perm.Resources, " ")
		}
		text += " [id=" + perm.ID + "]"
		actions := []map[string]any{
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": perm.ID, "decision": "once", "label": "Allow once"}, ext),
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": perm.ID, "decision": "always", "label": "Always allow"}, ext),
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": perm.ID, "decision": "reject", "label": "Reject"}, ext),
		}
		addLine("permission:"+perm.ID, "permission", text, actions)
	}
	for _, q := range ext.Questions {
		text := "Question: " + q.ID
		if q.Title != "" {
			text = "Question: " + q.Title + " [id=" + q.ID + "]"
		}
		actions := []map[string]any{
			withAdapterAction(map[string]any{"op": "code-question", "session": ext.SessionID, "form_id": q.ID, "cancel": true, "label": "Skip"}, ext),
		}
		baseID := "question:" + q.ID
		addLine(baseID, "question", text, actions)
		if len(q.Fields) > 0 {
			addQuestionBodyRows(ext, addLine, baseID, &q)
		}
	}
	for _, q := range ext.Prompt.Queued {
		// Bred draws a pending steer as a normal right-aligned user message
		// with an hourglass on its date/meta line until the inbox delivers it.
		wp := &externalPart{Type: "user"}
		lines := externalMultilineDisplayLines(ext, wp, "", false, q.Text)
		base := "queued:" + q.InboxID
		for i, display := range lines {
			rid := base
			if len(lines) > 1 {
				rid = fmt.Sprintf("%s:%d", base, i)
			}
			addLine(rid, "user", display, nil)
		}
		addLine(base+":meta", "user-meta", "", nil)
		if len(rows) > 0 {
			rows[len(rows)-1].Time = q.Time
			rows[len(rows)-1].Pending = true
			rows[len(rows)-1].Agent = q.Agent
		}
	}
	/* A prompt submitted while a per-buffer container session is still
	 * starting is queued on the placeholder (todo 182). Show it immediately
	 * as the pending user message like Bred's optimistic send instead of an
	 * empty transcript while waiting for the session/events to attach. */
	if partsHaveRows == false && len(ext.Prompt.Queued) == 0 &&
		ext.Prompt.Active && ext.Prompt.Last != "" &&
		strings.HasPrefix(ext.SessionID, "pending-") {
		wp := &externalPart{Type: "user"}
		lines := externalMultilineDisplayLines(ext, wp, "", false, ext.Prompt.Last)
		base := "pending-prompt"
		for i, display := range lines {
			rid := base
			if len(lines) > 1 {
				rid = fmt.Sprintf("%s:%d", base, i)
			}
			addLine(rid, "user", display, nil)
		}
		addLine(base+":meta", "user-meta", "", nil)
		if len(rows) > 0 {
			rows[len(rows)-1].Pending = true
			rows[len(rows)-1].Agent = ext.Prompt.LastAgent
		}
	}
	if partsHaveRows == false && len(ext.Permissions) == 0 && len(ext.Questions) == 0 && len(ext.Prompt.Queued) == 0 {
		if ext.SessionID == "" && ext.Title == "" && ext.Agent == "" {
			addLine("empty", "note", "(no output)", nil)
		}
	}
	if ext.Reattach == "pending" {
		addLine("reattach", "note", "Reattaching "+ext.SessionID+"...", nil)
	}
	if ext.NetStale {
		addLine("net-stale", "note",
			"Network changed — restarting this Code container on the next prompt (interrupt to restart now)", nil)
	}
	statusText := "Status: " + ext.Status
	if ext.RetryAttempt > 0 || ext.RetryMessage != "" {
		statusText = fmt.Sprintf("🔁 retry %d", ext.RetryAttempt)
		if ext.RetryMessage != "" {
			statusText += ": " + ext.RetryMessage
		}
	}
	addLine("status", "status", statusText, nil)
	return rows
}

const (
	tailHashInit  uint64 = 14695981039346656037
	tailHashPrime uint64 = 1099511628211
)

func tailHashBytes(h uint64, s string) uint64 {
	h ^= uint64(len(s))
	h *= tailHashPrime
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= tailHashPrime
	}
	return h
}

func tailHashUint(h uint64, v uint64) uint64 {
	for i := 0; i < 8; i++ {
		h ^= v & 0xff
		h *= tailHashPrime
		v >>= 8
	}
	return h
}

func tailHashBool(h uint64, v bool) uint64 {
	if v {
		return tailHashUint(h, 1)
	}
	return tailHashUint(h, 0)
}

// externalTailHash fingerprints the non-transcript fields that can change the
// rendered tail rows (permissions/questions/queued prompts/status). It avoids
// building a large comparison string for every Code view on every snapshot.
func externalTailHash(e *externalViewState, partsHaveRows bool) uint64 {
	h := tailHashInit
	addStr := func(s string) { h = tailHashBytes(h, s) }
	addInt := func(v int64) { h = tailHashUint(h, uint64(v)) }
	addBool := func(v bool) { h = tailHashBool(h, v) }
	addBool(partsHaveRows)
	addStr(e.Adapter)
	addStr(e.AdapterID)
	addStr(e.BufferID)
	addStr(e.ContainerRef)
	addStr(e.SessionID)
	addStr(e.ParentSessionID)
	addStr(e.Lane)
	addStr(e.LaneKind)
	addStr(e.Title)
	addStr(e.Agent)
	addStr(e.Model)
	addStr(e.Provider)
	addStr(e.Variant)
	addStr(e.Status)
	addStr(e.Error)
	addStr(e.Reattach)
	addInt(int64(e.RetryAttempt))
	addStr(e.RetryMessage)
	addBool(e.NetStale)
	addBool(e.Prompt.Active)
	addStr(e.Prompt.Last)
	addStr(e.Prompt.LastID)
	addStr(e.Prompt.Blocked)
	addInt(int64(len(e.Prompt.Queued)))
	for _, q := range e.Prompt.Queued {
		addStr(q.InboxID)
		addStr(q.Text)
		addInt(q.Time)
	}
	addInt(int64(len(e.Permissions)))
	for _, p := range e.Permissions {
		addStr(p.ID)
		addStr(p.Action)
		addInt(int64(len(p.Resources)))
		for _, r := range p.Resources {
			addStr(r)
		}
		addInt(int64(len(p.Save)))
		for _, s := range p.Save {
			addStr(s)
		}
		addStr(p.CallID)
		addStr(fmt.Sprintf("%v", p.Metadata))
	}
	if e.PendingPermission != nil {
		addStr(e.PendingPermission.ID)
	} else {
		addStr("")
	}
	addInt(int64(len(e.Questions)))
	for _, q := range e.Questions {
		addStr(q.ID)
		addStr(q.Title)
		addStr(q.Session)
		addInt(int64(len(q.Fields)))
		for _, f := range q.Fields {
			addStr(f.Key)
			addStr(f.Header)
			addStr(f.Question)
			addInt(int64(len(f.Options)))
			for _, o := range f.Options {
				addStr(o.Value)
				addStr(o.Label)
				addStr(o.Description)
			}
		}
	}
	if e.PendingQuestion != nil {
		addStr(e.PendingQuestion.ID)
	} else {
		addStr("")
	}
	return h
}
