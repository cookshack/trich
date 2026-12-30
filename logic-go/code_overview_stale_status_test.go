package logic

import (
	"path/filepath"
	"testing"
)

func domainSessionRunning(svc *contextService, id string) bool {
	for _, s := range svc.buildDomain().Sessions {
		if s.ID == id {
			return s.Running
		}
	}
	return false
}

func TestAdapterActiveSnapshotClearsStaleBusyAndPromotesActive(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-active-reconcile", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_reconcile", "buf-reconcile")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_reconcile", "assistantMessageID": "msg_1",
			"ordinal": 0, "text": "Finished before reconnect.",
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_reconcile"},
	})
	if ext.Status != "busy" || !ext.Prompt.Active || !domainSessionRunning(svc, "ses_reconcile") {
		t.Fatalf("busy state setup = status=%q prompt=%v running=%v",
			ext.Status, ext.Prompt.Active, domainSessionRunning(svc, "ses_reconcile"))
	}

	// A complete authoritative snapshot omitting the session clears the
	// stale busy/prompt state left by a missed completion event.
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "__adapter.active",
		Data:      map[string]any{"complete": true, "active": []string{}},
	}) {
		t.Fatal("active snapshot did not change stale busy view")
	}
	if ext.Status != "idle" || ext.Prompt.Active || ext.LastTurn != "ok" ||
		domainSessionRunning(svc, "ses_reconcile") {
		t.Fatalf("reconciled idle state = status=%q prompt=%v last_turn=%q running=%v",
			ext.Status, ext.Prompt.Active, ext.LastTurn,
			domainSessionRunning(svc, "ses_reconcile"))
	}
	if items := svc.buildAttention(); len(items) != 1 ||
		items[0].Kind != "ready" || items[0].View != rec.ID {
		t.Fatalf("reconciled ready attention = %s", attentionKinds(items))
	}

	// Malformed/incomplete snapshots are ignored rather than clearing state.
	if svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "__adapter.active",
		Data:      map[string]any{"active": []string{}},
	}) {
		t.Fatal("incomplete active snapshot mutated state")
	}
	if svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "__adapter.active",
		Data:      map[string]any{"complete": true},
	}) {
		t.Fatal("missing active list snapshot mutated state")
	}

	// An idle local view is promoted to busy when the server still reports
	// the session active (for example after a reconnect missed the start).
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "__adapter.active",
		Data:      map[string]any{"complete": true, "active": []any{"ses_reconcile"}},
	}) {
		t.Fatal("active snapshot did not promote idle view")
	}
	if ext.Status != "busy" || !ext.Prompt.Active || ext.LastTurn != "" ||
		!domainSessionRunning(svc, "ses_reconcile") {
		t.Fatalf("promoted busy state = status=%q prompt=%v last_turn=%q running=%v",
			ext.Status, ext.Prompt.Active, ext.LastTurn,
			domainSessionRunning(svc, "ses_reconcile"))
	}
}

func TestAdapterActiveSnapshotRestoresFinishedTurnAsIdle(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-active-restore", restorePath, nil)
	_, ext := testExternalView(t, svc, work, "ses_restored", "buf-restored")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID
	adapterID := ext.AdapterID
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: adapterID,
		Type:      "session.execution.started",
		Data:      map[string]any{"sessionID": "ses_restored"},
	})
	data := saveRestoreAudit(t, svc, ioc, restorePath)

	restored, _ := newRestoreAuditService(t, work, "command", "ctx-active-restore", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	var rRec *serviceViewRec
	for _, v := range restored.vm.views {
		if v != nil && v.Kind == viewKindExternal && v.External != nil &&
			v.External.SessionID == "ses_restored" {
			rRec = v
			break
		}
	}
	if rRec == nil || rRec.External == nil {
		t.Fatal("restored Code view missing")
	}
	rExt := rRec.External
	rAdapter := restored.adapterRefForExt(rExt)
	restored.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: rAdapter,
		Type:      "session.text.ended",
		Data: map[string]any{
			"sessionID": "ses_restored", "assistantMessageID": "msg_restored",
			"ordinal": 0, "text": "Finished while Trich was closed.",
		},
	})
	// Simulate __reattach.done settling the view, then the reconnect active
	// snapshot showing the turn finished while closed.
	if _, ch := restored.applyReattachControl(OpenCodeEvent{
		AdapterID: rAdapter,
		Type:      "__reattach.done",
		Data:      map[string]any{"known": []string{"ses_restored"}},
	}); !ch {
		t.Fatal("reach attach did not settle restored view")
	}
	if rExt.Status != "busy" || !rExt.Prompt.Active {
		t.Fatalf("restored pre-snapshot state = status=%q prompt=%v",
			rExt.Status, rExt.Prompt.Active)
	}
	if !restored.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: rAdapter,
		Type:      "__adapter.active",
		Data:      map[string]any{"complete": true, "active": []string{}},
	}) {
		t.Fatal("restored active snapshot did not clear stale busy")
	}
	if rExt.Status != "idle" || rExt.Prompt.Active || rExt.LastTurn != "ok" {
		t.Fatalf("restored reconciled state = status=%q prompt=%v last_turn=%q",
			rExt.Status, rExt.Prompt.Active, rExt.LastTurn)
	}
	if items := restored.buildAttention(); len(items) != 1 ||
		items[0].Kind != "ready" {
		t.Fatalf("restored ready attention = %s", attentionKinds(items))
	}
}
