package logic

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeSubagentsFilterServiceActionAndRestore(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-code-subagents-filter", restorePath, nil)
	mk := func(session, parent string) *serviceViewRec {
		rec := svc.vm.newView(viewKindExternal, "code-session", "Code: "+session)
		lane, laneKind := "main", "main"
		if parent != "" {
			lane, laneKind = "subagent", "call"
			rec.Surface = "code-subagent"
		}
		ext := newExternalViewState(rec.ID, session, parent, lane, laneKind, session, "build")
		ext.adapterRef = "test-adapter"
		rec.External = ext
		svc.vm.registerExternal("test-adapter", session, rec)
		return rec
	}
	recA := mk("ses_a", "")
	recChild := mk("ses_child", "ses_a")
	recB := mk("ses_b", "")
	svc.vm.installViewInActivePane(svc.core, recA.ID, true)
	if _, ok := svc.vm.splitPane(svc.vm.activePane, "vertical", recB.ID, svc.core); !ok {
		t.Fatal("splitPane failed")
	}
	svc.vm.focus = recA.ID
	svc.vm.syncActiveTab()

	req := func(action, mode, session string) map[string]any {
		return restoreAuditReq(t, svc, ioc, map[string]any{
			"id": "cf", "op": "code-config", "action": action,
			"mode": mode, "session": session,
		})
	}
	statusFilter := func(session string) string {
		r := restoreAuditReq(t, svc, ioc, map[string]any{
			"id": "st", "op": "code-config", "action": "status",
			"session": session,
		})
		if r["ok"] != true {
			t.Fatalf("status %s failed: %v", session, r)
		}
		s, _ := r["subagents_filter"].(string)
		return s
	}

	// Setting from a subagent lane resolves and updates its root Code view.
	r := req("subagents-filter", "active", "ses_child")
	if r["ok"] != true || r["subagents_filter"] != "active" ||
		r["session_id"] != "ses_a" || r["view_id"] != recA.ID {
		t.Fatalf("child filter request mismatch: %v", r)
	}
	if recA.External.SubagentsFilter != "active" ||
		recChild.External.SubagentsFilter != "" ||
		recB.External.SubagentsFilter != "" {
		t.Fatalf("filter state not isolated to root: A=%q child=%q B=%q",
			recA.External.SubagentsFilter, recChild.External.SubagentsFilter,
			recB.External.SubagentsFilter)
	}
	if statusFilter("ses_a") != "active" || statusFilter("ses_b") != "all" {
		t.Fatalf("status filter mismatch A=%q B=%q",
			statusFilter("ses_a"), statusFilter("ses_b"))
	}

	// Invalid mode and invalid target are no-mutation errors.
	seqBefore := svc.seq
	if bad := req("subagents-filter", "bogus", "ses_a"); bad["ok"] == true {
		t.Fatalf("invalid filter mode accepted: %v", bad)
	}
	if bad := req("subagents-filter", "all", "ses_missing"); bad["ok"] == true {
		t.Fatalf("missing filter target accepted: %v", bad)
	}
	if svc.seq != seqBefore || recA.External.SubagentsFilter != "active" {
		t.Fatalf("invalid filter request mutated state: seq=%d font=%q",
			svc.seq, recA.External.SubagentsFilter)
	}

	// Both buffers can differ; toggling one back leaves the other filtered.
	if r := req("subagents-filter", "active", "ses_b"); r["ok"] != true {
		t.Fatalf("ses_b active failed: %v", r)
	}
	if r := req("subagents-filter", "all", "ses_a"); r["ok"] != true ||
		r["subagents_filter"] != "all" {
		t.Fatalf("ses_a all failed: %v", r)
	}
	if recA.External.SubagentsFilter != "" ||
		recB.External.SubagentsFilter != "active" {
		t.Fatalf("toggle isolation mismatch: A=%q B=%q",
			recA.External.SubagentsFilter, recB.External.SubagentsFilter)
	}
	if r := req("subagents-filter", "active", "ses_a"); r["ok"] != true {
		t.Fatalf("ses_a active failed: %v", r)
	}

	data := saveRestoreAudit(t, svc, ioc, restorePath)
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, rv := range saved.Views {
		if rv.External != nil {
			got[rv.External.SessionID] = rv.External.SubagentsFilter
		}
	}
	if got["ses_a"] != "active" || got["ses_b"] != "active" ||
		got["ses_child"] != "" {
		t.Fatalf("saved filter mismatch: %#v", got)
	}

	restored, rioc := newRestoreAuditService(t, work, "command", "ctx-code-subagents-filter", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	got = map[string]string{}
	for _, rec := range restored.vm.byID {
		if rec.Kind == viewKindExternal && rec.External != nil {
			got[rec.External.SessionID] = rec.External.SubagentsFilter
		}
	}
	if got["ses_a"] != "active" || got["ses_b"] != "active" ||
		got["ses_child"] != "" {
		t.Fatalf("restored filter mismatch: %#v", got)
	}

	// Invalid persisted values repair to all-lanes default without aborting
	// restore or disturbing sibling state.
	var bad restoreFile
	if err := json.Unmarshal(data, &bad); err != nil {
		t.Fatal(err)
	}
	for i := range bad.Views {
		if bad.Views[i].External != nil && bad.Views[i].External.SessionID == "ses_a" {
			bad.Views[i].External.SubagentsFilter = "running"
		}
	}
	badData, _ := json.Marshal(bad)
	dst, _ := newRestoreAuditService(t, work, "command", "ctx-code-subagents-filter", "", nil)
	if err := dst.loadRestoreBytes(badData); err != nil {
		t.Fatalf("invalid filter aborted restore: %v", err)
	}
	okA := false
	for _, rec := range dst.vm.byID {
		if rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		if rec.External.SessionID == "ses_a" {
			okA = rec.External.SubagentsFilter == ""
		}
		if rec.External.SessionID == "ses_b" &&
			rec.External.SubagentsFilter != "active" {
			t.Fatalf("invalid sibling filter changed: %q",
				rec.External.SubagentsFilter)
		}
	}
	if !okA || !strings.Contains(dst.restoreSalvage.summaryLine(),
		"external_subagents_filter_default") {
		t.Fatalf("invalid filter not repaired: okA=%v salvage=%s",
			okA, dst.restoreSalvage.summaryLine())
	}

	// Restored service handles the same explicit requests.
	rr := restoreAuditReq(t, restored, rioc, map[string]any{
		"id": "cf2", "op": "code-config", "action": "subagents-filter",
		"mode": "all", "session": "ses_a",
	})
	if rr["ok"] != true || rr["subagents_filter"] != "all" {
		t.Fatalf("restored service filter request failed: %v", rr)
	}
}
