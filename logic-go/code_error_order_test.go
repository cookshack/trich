package logic

import (
	"strings"
	"testing"
)

func TestCodeErrorsStayInTranscriptOrderAndClearOnRecovery(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-code-error-order", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_err_order", "buf-err-order")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_err_order", "assistantMessageID": "msg_1",
			"ordinal": 0, "text": "before timeout",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.execution.failed",
		Data: map[string]any{
			"sessionID": "ses_err_order",
			"error":     map[string]any{"message": "provider timed out"},
		},
	})
	if ext.Error != "provider timed out" || ext.activeErrorPart != "error:ses_err_order" {
		t.Fatalf("execution failure active state = %q part=%q", ext.Error, ext.activeErrorPart)
	}
	attn := svc.buildAttention()
	found := false
	for _, a := range attn {
		if a.Kind == "error" && a.Session == "ses_err_order" {
			found = true
			if a.RowID != "part:error:ses_err_order" {
				t.Fatalf("error attention row_id = %q, want part:error:ses_err_order", a.RowID)
			}
		}
	}
	if !found {
		t.Fatalf("execution error attention missing: %+v", attn)
	}

	// Continuing the conversation clears the transient error state but keeps
	// the error part at its chronological transcript position (not pinned at
	// the bottom below later messages).
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_err_order"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_err_order", "assistantMessageID": "msg_2",
			"ordinal": 0, "text": "after timeout",
		},
	})
	if ext.Error != "" || ext.activeErrorPart != "" {
		t.Fatalf("execution error not cleared on new work: %q %q", ext.Error, ext.activeErrorPart)
	}
	_, lines := buildExternalRows(ext)
	errIdx, afterIdx, errCount := -1, -1, 0
	for i, line := range lines {
		if strings.Contains(line, "Error: provider timed out") {
			errCount++
			errIdx = i
		}
		if strings.Contains(line, "after timeout") {
			afterIdx = i
		}
	}
	if errCount != 1 || errIdx < 0 || afterIdx < 0 || errIdx >= afterIdx {
		t.Fatalf("error ordering mismatch count=%d err=%d after=%d lines=%q",
			errCount, errIdx, afterIdx, lines)
	}

	// Reattach timeout uses the same chronological error record and recovers
	// when a live event / late reattach proves the session is reachable.
	svc.markReattachError(rec, "opencode session ses_err_order reattach timed out; container unreachable")
	if ext.Reattach != "error" || ext.Error == "" || ext.activeErrorPart == "" {
		t.Fatalf("reattach error state missing: reattach=%q err=%q part=%q",
			ext.Reattach, ext.Error, ext.activeErrorPart)
	}
	reattachAttn := false
	for _, a := range svc.buildAttention() {
		if a.Kind == "error" && a.Session == "ses_err_order" {
			reattachAttn = true
			if a.RowID != "part:"+ext.activeErrorPart {
				t.Fatalf("reattach attention row_id = %q, want part:%s", a.RowID, ext.activeErrorPart)
			}
		}
	}
	if !reattachAttn {
		t.Fatalf("reattach error attention missing")
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_err_order", "assistantMessageID": "msg_3",
			"ordinal": 0, "text": "carried on",
		},
	})
	if ext.Reattach != "attached" || ext.Error != "" || ext.activeErrorPart != "" {
		t.Fatalf("reattach error not cleared by live work: reattach=%q err=%q part=%q",
			ext.Reattach, ext.Error, ext.activeErrorPart)
	}
	for _, a := range svc.buildAttention() {
		if a.Kind == "error" && a.Session == "ses_err_order" {
			t.Fatalf("stale error attention after recovery: %+v", a)
		}
	}
	_, lines = buildExternalRows(ext)
	reattIdx, carriedIdx, reattCount := -1, -1, 0
	for i, line := range lines {
		if strings.Contains(line, "reattach timed out; container unreachable") {
			reattCount++
			reattIdx = i
		}
		if strings.Contains(line, "carried on") {
			carriedIdx = i
		}
	}
	if reattCount != 1 || reattIdx < 0 || carriedIdx < 0 || reattIdx >= carriedIdx {
		t.Fatalf("reattach error ordering mismatch count=%d err=%d carried=%d lines=%q",
			reattCount, reattIdx, carriedIdx, lines)
	}

	// A late __reattach.live control also recovers an errored view.
	svc.markReattachError(rec, "opencode session ses_err_order reattach timed out; container unreachable")
	if _, changed := svc.applyReattachControl(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "__reattach.live",
		Data:      map[string]any{"sessionID": "ses_err_order"},
	}); !changed {
		t.Fatalf("late __reattach.live did not recover errored view")
	}
	if ext.Reattach != "attached" || ext.Error != "" || ext.activeErrorPart != "" {
		t.Fatalf("late __reattach.live state mismatch: reattach=%q err=%q part=%q",
			ext.Reattach, ext.Error, ext.activeErrorPart)
	}
}
