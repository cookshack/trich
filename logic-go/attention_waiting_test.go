package logic

import (
	"path/filepath"
	"strings"
	"testing"
)

func attentionKinds(items []domainAttention) string {
	out := ""
	for _, a := range items {
		if out != "" {
			out += ","
		}
		out += a.Kind + ":" + a.ID
	}
	return out
}

func TestAttentionReadyOnTurnEndAndClearOnNextWork(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newRestoreAuditService(t, work, "edit", "ctx-attention-waiting", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_ready", "buf-ready")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID

	// A new/untouched idle view is not waiting on the user.
	if items := svc.buildAttention(); len(items) != 0 {
		t.Fatalf("initial idle attention = %s", attentionKinds(items))
	}

	adapterID := ext.AdapterID
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_ready", "assistantMessageID": "msg_1",
			"ordinal": 0, "text": "Done with the first turn.",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_ready"},
	})
	items := svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "ready" ||
		items[0].ID != "ready:ses_ready" || items[0].View != rec.ID ||
		items[0].RowID != "part:msg_1:text:0" {
		t.Fatalf("completed turn attention mismatch: %s %+v",
			attentionKinds(items), items)
	}
	// Focusing ready reveals the response row instead of moving focus only.
	r := revealReq(t, svc, ioc,
		`{"v":1,"id":"focus-ready","op":"attention","action":"focus","attention_id":"ready:ses_ready"}`)
	if r["ok"] != true || ext.rowSelectedID != "part:msg_1:text:0" {
		t.Fatalf("ready focus reveal mismatch: %v row=%q", r, ext.rowSelectedID)
	}
	// Focusing a plain turn-end ready item clears it: the user saw the
	// response and may be happy for now.
	if items := svc.buildAttention(); len(items) != 0 {
		t.Fatalf("ready attention survived focus: %s", attentionKinds(items))
	}

	// Starting and ending the next turn re-derives ready at the fresh row.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_ready"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_ready", "assistantMessageID": "msg_2",
			"ordinal": 0, "text": "Second turn done.",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.status",
		Data: map[string]any{
			"sessionID": "ses_ready",
			"status":    map[string]any{"type": "idle"},
		},
	})
	items = svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "ready" ||
		items[0].RowID != "part:msg_2:text:0" {
		t.Fatalf("second completed turn attention mismatch: %s %+v",
			attentionKinds(items), items)
	}

	// Any normal focus/session-focus of the owning view acknowledges ready.
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"focus-view","op":"focus","view":"`+rec.ID+`"}`)
	if r["ok"] != true {
		t.Fatalf("focus view failed: %v", r)
	}
	if items := svc.buildAttention(); len(items) != 0 {
		t.Fatalf("ready attention survived view focus: %s", attentionKinds(items))
	}

	// Starting the next turn keeps ready cleared while busy, then readiness
	// re-derives again on the following turn end.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_ready"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_ready", "assistantMessageID": "msg_3",
			"ordinal": 0, "text": "Third turn done.",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_ready"},
	})
	if items := svc.buildAttention(); len(items) != 1 ||
		items[0].RowID != "part:msg_3:text:0" {
		t.Fatalf("third completed turn attention mismatch: %s", attentionKinds(items))
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_ready"},
	})
	if items := svc.buildAttention(); len(items) != 0 {
		t.Fatalf("busy session kept ready attention: %s", attentionKinds(items))
	}

	// A plain idle status on an untouched session never creates attention.
	rec2, ext2 := testExternalView(t, svc, work, "ses_fresh", "buf-fresh2")
	_ = rec2
	ext2.Status = "idle"
	ext2.Prompt.Active = false
	ext2.Parts = nil
	ext2.partIdx = map[string]int{}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext2.AdapterID,
		Type:      "session.idle",
		Data:      map[string]any{"sessionID": "ses_fresh"},
	})
	for _, a := range svc.buildAttention() {
		if a.Session == "ses_fresh" {
			t.Fatalf("untouched idle session got attention: %+v", a)
		}
	}
}

func TestAttentionToolErrorOnlyWhenItStoppedAgent(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newRestoreAuditService(t, work, "edit", "ctx-attention-toolerr", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_tool", "buf-tool")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID

	// Tool failure followed by real recovery work and a normal turn end is
	// ready, not tool-error attention.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.called",
		Data: map[string]any{
			"sessionID": "ses_tool", "assistantMessageID": "msg_1",
			"id": "call_bad", "name": "bash",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.failed",
		Data: map[string]any{
			"sessionID": "ses_tool", "assistantMessageID": "msg_1",
			"id": "call_bad", "name": "bash",
			"error": map[string]any{"message": "exit 1"},
		},
	})
	// Busy session does not expose tool errors as attention at all.
	if items := svc.buildAttention(); len(items) != 0 {
		t.Fatalf("recovering busy tool-error attention: %s", attentionKinds(items))
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_tool", "assistantMessageID": "msg_2",
			"ordinal": 0, "text": "Recovered and finished.",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_tool"},
	})
	items := svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "ready" ||
		items[0].RowID != "part:msg_2:text:0" || items[0].View != rec.ID {
		t.Fatalf("recovered tool error attention mismatch: %s %+v",
			attentionKinds(items), items)
	}

	// Start a new turn that stops on an unrecovered failed tool call: only
	// that stopped turn keeps a tool-error item.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_tool"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.called",
		Data: map[string]any{
			"sessionID": "ses_tool", "assistantMessageID": "msg_3",
			"id": "call_stop", "name": "bash", "input": map[string]any{"command": "false"},
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.failed",
		Data: map[string]any{
			"sessionID": "ses_tool", "assistantMessageID": "msg_3",
			"id": "call_stop", "name": "bash",
			"error": map[string]any{"message": "exit 2"},
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_tool"},
	})
	items = svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "tool-error" ||
		items[0].ID != "tool:call_stop" || items[0].Message != "exit 2" ||
		items[0].RowID != "part:call_stop:tool-error" {
		t.Fatalf("stopped tool-error attention mismatch: %s %+v",
			attentionKinds(items), items)
	}
	// Focusing a stopped tool-error (like a blocker) does not acknowledge or
	// clear it; only a plain turn-end ready item clears on focus.
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"focus-toolerr","op":"focus","view":"`+rec.ID+`"}`); r["ok"] != true {
		t.Fatalf("focus stopped tool-error view failed: %v", r)
	}
	if items := svc.buildAttention(); len(items) != 1 ||
		items[0].Kind != "tool-error" || items[0].ID != "tool:call_stop" {
		t.Fatalf("focus cleared stopped tool-error attention: %s %+v",
			attentionKinds(items), items)
	}

	// An execution failure takes over as the session error attention (no
	// duplicate tool-error item).
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.failed",
		Data: map[string]any{
			"sessionID": "ses_tool",
			"error":     map[string]any{"message": "provider failed"},
		},
	})
	items = svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "error" ||
		items[0].ID != "reattach:ses_tool" {
		t.Fatalf("error takeover attention mismatch: %s %+v",
			attentionKinds(items), items)
	}
}

func TestAttentionReadySurvivesRestoreUntilFocused(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-attention-restore", restorePath, nil)
	rec, ext := testExternalView(t, svc, work, "ses_restore", "buf-restore")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_restore", "assistantMessageID": "msg_1",
			"ordinal": 0, "text": "Ready before restart.",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_restore"},
	})
	items := svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "ready" ||
		items[0].RowID != "part:msg_1:text:0" {
		t.Fatalf("pre-restore ready attention mismatch: %s %+v",
			attentionKinds(items), items)
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	if !strings.Contains(string(data), `"awaiting": "ready"`) ||
		!strings.Contains(string(data), `"awaiting_row_id": "part:msg_1:text:0"`) {
		t.Fatalf("restore did not persist awaiting ready state: %s", data)
	}
	_ = rec

	restored, rioc := newRestoreAuditService(t, work, "edit", "ctx-attention-restore", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("load restore ready state failed: %v", err)
	}
	var rRec *serviceViewRec
	for _, v := range restored.vm.views {
		if v != nil && v.Kind == viewKindExternal && v.External != nil &&
			v.External.SessionID == "ses_restore" {
			rRec = v
			break
		}
	}
	if rRec == nil || rRec.External == nil {
		t.Fatal("restored Code view missing")
	}
	items = restored.buildAttention()
	if len(items) != 1 || items[0].Kind != "ready" ||
		items[0].RowID != "part:msg_1:text:0" {
		t.Fatalf("restored ready attention missing: %s %+v",
			attentionKinds(items), items)
	}
	// Historical reattach replay parts must not clear the saved ready item.
	restored.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: restored.adapterRefForExt(rRec.External),
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_restore", "assistantMessageID": "msg_1",
			"ordinal": 0, "text": "Ready before restart.",
		},
	})
	if items := restored.buildAttention(); len(items) != 1 ||
		items[0].Kind != "ready" {
		t.Fatalf("reattach replay cleared restored ready: %s",
			attentionKinds(items))
	}
	if !restored.markReattachAttached(rRec) {
		t.Fatal("markReattachAttached did not settle restored view")
	}
	if items := restored.buildAttention(); len(items) != 1 ||
		items[0].Kind != "ready" {
		t.Fatalf("attach settle cleared restored ready: %s",
			attentionKinds(items))
	}
	// Focus after restart still acknowledges the plain turn-end item.
	r := revealReq(t, restored, rioc,
		`{"v":1,"id":"focus-restored-ready","op":"attention","action":"focus","attention_id":"ready:ses_restore"}`)
	if r["ok"] != true || rRec.External.rowSelectedID != "part:msg_1:text:0" {
		t.Fatalf("restored ready focus mismatch: %v row=%q",
			r, rRec.External.rowSelectedID)
	}
	if items := restored.buildAttention(); len(items) != 0 {
		t.Fatalf("restored ready survived focus: %s", attentionKinds(items))
	}
	// Malformed awaiting state is rejected at load without echoing values.
	for _, tc := range []struct {
		label string
		old   string
		new   string
	}{
		{"kind", `"awaiting": "ready"`, `"awaiting": "bogus"`},
		{"row", `"awaiting_row_id": "part:msg_1:text:0"`, `"awaiting_row_id": "../escape"`},
		{"secret-row", `"awaiting_row_id": "part:msg_1:text:0"`, `"awaiting_row_id": "token=SECRET_ATTN"`},
	} {
		bad := strings.Replace(string(data), tc.old, tc.new, 1)
		if bad == string(data) {
			t.Fatalf("%s malformed fixture replace failed", tc.label)
		}
		fresh, _ := newRestoreAuditService(t, work, "edit", "ctx-attention-restore", "", nil)
		err := fresh.loadRestoreBytes([]byte(bad))
		if err == nil {
			t.Fatalf("%s malformed awaiting accepted", tc.label)
		}
		if strings.Contains(err.Error(), "SECRET_ATTN") ||
			strings.Contains(err.Error(), "../escape") {
			t.Fatalf("%s error echoed untrusted awaiting value: %v", tc.label, err)
		}
	}
}

func TestAttentionStoppedToolErrorSurvivesRestore(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-attention-toolerr-restore", restorePath, nil)
	_, ext := testExternalView(t, svc, work, "ses_tool_restore", "buf-tool-restore")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.called",
		Data: map[string]any{
			"sessionID": "ses_tool_restore", "assistantMessageID": "msg_1",
			"id": "call_stop", "name": "bash",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.failed",
		Data: map[string]any{
			"sessionID": "ses_tool_restore", "assistantMessageID": "msg_1",
			"id": "call_stop", "name": "bash",
			"error": map[string]any{"message": "exit 2"},
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_tool_restore"},
	})
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	if !strings.Contains(string(data), `"awaiting": "tool-error"`) ||
		!strings.Contains(string(data), `"awaiting_part_id": "call_stop"`) {
		t.Fatalf("restore did not persist stopped tool-error state: %s", data)
	}
	restored, rioc := newRestoreAuditService(t, work, "edit", "ctx-attention-toolerr-restore", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("load restore tool-error state failed: %v", err)
	}
	var rRec *serviceViewRec
	for _, v := range restored.vm.views {
		if v != nil && v.Kind == viewKindExternal && v.External != nil &&
			v.External.SessionID == "ses_tool_restore" {
			rRec = v
			break
		}
	}
	if rRec == nil || rRec.External == nil {
		t.Fatal("restored tool-error Code view missing")
	}
	// History replay reconstructs the failed tool part; the stopped item
	// returns as tool-error and is not cleared by focusing.
	rAdapter := restored.adapterRefForExt(rRec.External)
	restored.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: rAdapter,
		Type:      "session.tool.called",
		Data: map[string]any{
			"sessionID": "ses_tool_restore", "assistantMessageID": "msg_1",
			"id": "call_stop", "name": "bash",
		},
	})
	restored.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: rAdapter,
		Type:      "session.tool.failed",
		Data: map[string]any{
			"sessionID": "ses_tool_restore", "assistantMessageID": "msg_1",
			"id": "call_stop", "name": "bash",
			"error": map[string]any{"message": "exit 2"},
		},
	})
	if !restored.markReattachAttached(rRec) {
		t.Fatal("markReattachAttached did not settle restored tool-error view")
	}
	items := restored.buildAttention()
	if len(items) != 1 || items[0].Kind != "tool-error" ||
		items[0].ID != "tool:call_stop" {
		t.Fatalf("restored tool-error attention mismatch: %s %+v",
			attentionKinds(items), items)
	}
	if r := revealReq(t, restored, rioc,
		`{"v":1,"id":"focus-restored-toolerr","op":"focus","view":"`+rRec.ID+`"}`); r["ok"] != true {
		t.Fatalf("focus restored tool-error view failed: %v", r)
	}
	if items := restored.buildAttention(); len(items) != 1 ||
		items[0].Kind != "tool-error" {
		t.Fatalf("focus cleared restored tool-error: %s", attentionKinds(items))
	}
}

func TestAttentionSubagentDoneDoesNotNag(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-attention-sub", "", nil)
	svc.vm.newView(viewKindExternal, "code-session", "Code: main")
	rec := svc.vm.views[len(svc.vm.views)-1]
	mainExt := newExternalViewState(rec.ID, "ses_main", "", "main", "main", "main", "build")
	mainExt.BufferID = "buf-main-sub"
	mainExt.AdapterID = dynamicAdapterID("buf-main-sub")
	mainExt.adapterRef = mainExt.AdapterID
	mainExt.Status = "busy"
	mainExt.Prompt.Active = true
	rec.External = mainExt
	svc.vm.registerExternal(mainExt.AdapterID, "ses_main", rec)

	subRec := svc.vm.newView(viewKindExternal, "code-subagent", "Task: sub")
	subExt := newExternalViewState(subRec.ID, "ses_sub", "ses_main", "subagent", "call", "sub", "explore")
	subExt.BufferID = "buf-sub-sub"
	subExt.AdapterID = dynamicAdapterID("buf-sub-sub")
	subExt.adapterRef = subExt.AdapterID
	subExt.Status = "running"
	subExt.Prompt.Active = true
	subRec.External = subExt
	svc.vm.registerExternal(subExt.AdapterID, "ses_sub", subRec)

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: subExt.AdapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_sub", "assistantMessageID": "msg_sub",
			"ordinal": 0, "text": "Sub done",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: subExt.AdapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_sub"},
	})
	for _, a := range svc.buildAttention() {
		if a.Kind == "ready" {
			t.Fatalf("subagent done produced ready attention: %+v", a)
		}
	}
}

func TestAttentionFocusKeepsPermissionQuestionBlockers(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newRestoreAuditService(t, work, "edit", "ctx-attention-blockers", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_block", "buf-block")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "permission.asked",
		Data: map[string]any{
			"sessionID": "ses_block", "id": "perm_1", "action": "edit",
			"resources": []any{"alpha.go"},
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "form.created",
		Data: map[string]any{
			"sessionID": "ses_block",
			"form": map[string]any{
				"id": "form_1", "title": "Question", "fields": []any{},
			},
		},
	})
	if items := svc.buildAttention(); len(items) != 2 {
		t.Fatalf("blocker attention setup mismatch: %s", attentionKinds(items))
	}
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"focus-block","op":"focus","view":"`+rec.ID+`"}`); r["ok"] != true {
		t.Fatalf("focus blocker view failed: %v", r)
	}
	items := svc.buildAttention()
	if len(items) != 2 || items[0].Kind != "permission" ||
		items[1].Kind != "question" {
		t.Fatalf("focus cleared permission/question blockers: %s",
			attentionKinds(items))
	}
}
