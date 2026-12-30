package logic

import (
	"path/filepath"
	"testing"
)

func domainSessionLastTurn(svc *contextService, id string) string {
	for _, s := range svc.buildDomain().Sessions {
		if s.ID == id {
			return s.LastTurn
		}
	}
	return ""
}

func TestCodeLastTurnSuccessPersistsAfterReadAndRestore(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-last-turn", restorePath, nil)
	rec, ext := testExternalView(t, svc, work, "ses_last", "buf-last")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_last", "assistantMessageID": "msg_last_turn",
			"ordinal": 0, "text": "Finished successfully.",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_last"},
	})
	if ext.Status != "idle" || ext.LastTurn != "ok" {
		t.Fatalf("completed turn state = status=%q last_turn=%q",
			ext.Status, ext.LastTurn)
	}
	if got := domainSessionLastTurn(svc, "ses_last"); got != "ok" {
		t.Fatalf("domain last_turn = %q, want ok", got)
	}
	if items := svc.buildAttention(); len(items) != 1 ||
		items[0].Kind != "ready" {
		t.Fatalf("completed turn attention = %s", attentionKinds(items))
	}
	// Reading/focusing clears the transient ready attention but keeps the
	// completed-turn tick on the session.
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"focus-last","op":"focus","view":"`+rec.ID+`"}`); r["ok"] != true {
		t.Fatalf("focus view failed: %v", r)
	}
	if items := svc.buildAttention(); len(items) != 0 {
		t.Fatalf("ready attention survived focus: %s", attentionKinds(items))
	}
	if ext.LastTurn != "ok" || domainSessionLastTurn(svc, "ses_last") != "ok" {
		t.Fatalf("last_turn cleared after read: ext=%q domain=%q",
			ext.LastTurn, domainSessionLastTurn(svc, "ses_last"))
	}

	data := saveRestoreAudit(t, svc, ioc, restorePath)
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-last-turn", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	rrec := restored.vm.byID[rec.ID]
	if rrec == nil || rrec.External == nil || rrec.External.LastTurn != "ok" {
		t.Fatalf("restored last_turn = %+v", rrec)
	}
}

func TestCodeLastTurnClearedByNextTurnErrorAndToolError(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-last-turn-clear", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_turns", "buf-turns")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID
	_ = rec

	endTurn := func() {
		svc.applyOpenCodeEventQuiet(OpenCodeEvent{
			AdapterID: adapterID,
			Type:      "session.execution.started",
			Data:      map[string]any{"sessionID": "ses_turns"},
		})
		svc.applyOpenCodeEventQuiet(OpenCodeEvent{
			AdapterID: adapterID,
			Type:      "session.text.ended",
			Data: map[string]any{
				"sessionID": "ses_turns", "assistantMessageID": "msg_ok",
				"ordinal": 0, "text": "Ok turn.",
			},
		})
		svc.applyOpenCodeEventQuiet(OpenCodeEvent{
			AdapterID: adapterID,
			Type:      "session.execution.succeeded",
			Data:      map[string]any{"sessionID": "ses_turns"},
		})
	}
	endTurn()
	if ext.LastTurn != "ok" {
		t.Fatalf("first successful turn last_turn=%q", ext.LastTurn)
	}

	// Starting the next turn replaces the tick with the running state.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_turns"},
	})
	if ext.Status != "busy" || ext.LastTurn != "" {
		t.Fatalf("next turn start state = status=%q last_turn=%q",
			ext.Status, ext.LastTurn)
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.failed",
		Data: map[string]any{
			"sessionID": "ses_turns",
			"error":     map[string]any{"message": "model failed"},
		},
	})
	if ext.Status != "error" || ext.LastTurn != "" {
		t.Fatalf("failed turn state = status=%q last_turn=%q",
			ext.Status, ext.LastTurn)
	}

	// Interrupted turns are stopped, not successfully done.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_turns"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.interrupted",
		Data:      map[string]any{"sessionID": "ses_turns"},
	})
	if ext.Status != "idle" || ext.LastTurn != "stopped" {
		t.Fatalf("interrupted turn state = status=%q last_turn=%q",
			ext.Status, ext.LastTurn)
	}

	// A turn that ends on an unrecovered failed tool call has no done tick.
	endTurn()
	if ext.LastTurn != "ok" {
		t.Fatalf("successful turn before tool-error last_turn=%q", ext.LastTurn)
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_turns"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.called",
		Data: map[string]any{
			"sessionID": "ses_turns", "assistantMessageID": "msg_tool",
			"id": "call_bad", "name": "bash",
			"input": map[string]any{"command": "false"},
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.tool.failed",
		Data: map[string]any{
			"sessionID": "ses_turns", "assistantMessageID": "msg_tool",
			"id": "call_bad", "name": "bash",
			"content": []any{map[string]any{"type": "text", "text": "exit 1"}},
			"error":   map[string]any{"message": "command failed"},
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.succeeded",
		Data:      map[string]any{"sessionID": "ses_turns"},
	})
	if ext.Status != "idle" || ext.LastTurn != "" {
		t.Fatalf("tool-error turn state = status=%q last_turn=%q",
			ext.Status, ext.LastTurn)
	}
	items := svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "tool-error" {
		t.Fatalf("tool-error attention = %s", attentionKinds(items))
	}
}
