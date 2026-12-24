package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAreaTabCloseLastTabHidesAreaAndReopens(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sub","op":"subscribe","since_seq":0}`); r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}

	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aID, _ := r["view_id"].(string)
	if aID == "" {
		t.Fatalf("open a missing view id: %v", r)
	}
	oldPane := svc.vm.activePane
	seq := svc.seq
	events := ioc.eventCount()

	// Closing the only/last area tab succeeds: seq bump + publication, tab
	// removed, view record stays live, VM returns to blank 0-tab layout.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-last","op":"tab","action":"close","view":"`+aID+`"}`)
	if r["ok"] != true || r["changed"] != true || r["action"] != "close" ||
		r["tabs"] != float64(0) || r["active_tab_index"] != float64(-1) ||
		r["closed_tab"] != aID || r["closed_tab_id"] == "" ||
		r["tab_index"] != float64(0) || r["focus"] != "" {
		t.Fatalf("close last tab response = %v", r)
	}
	if r["reason"] != nil || r["no_mutation"] != nil || r["tab_id"] != nil || r["tab"] != nil {
		t.Fatalf("close last tab retained refusal/active tab fields: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("close last tab seq = %d, want %d", svc.seq, seq+1)
	}
	waitEventCount(t, ioc, events+1)
	if len(svc.vm.tabs) != 0 || svc.vm.activeTab != -1 || svc.vm.focus != "" {
		t.Fatalf("close last tab area state tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}
	if svc.vm.byID[aID] == nil {
		t.Fatalf("close last tab dropped live view record %q", aID)
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 0 {
		t.Fatalf("close last tab left closed view in ring: %v", ring)
	}
	if panes := svc.vm.allPanes(); len(panes) != 1 || panes[0].ID == oldPane ||
		panes[0].View != "" || len(panes[0].History) != 0 {
		t.Fatalf("close last tab blank layout mismatch: %+v", panes)
	}
	if svc.vm.activePane == "" || svc.vm.activePane != svc.vm.root.Pane.ID {
		t.Fatalf("close last tab active pane = %q root=%+v", svc.vm.activePane, svc.vm.root)
	}
	layout, _, _ := svc.vm.buildLayout(svc.core)
	if len(layout.Tabs) != 0 || layout.ActiveTab != "" || layout.ActiveTabIndex != nil ||
		layout.Root == nil || layout.Root.Kind != "pane" || layout.Root.View != "" {
		t.Fatalf("close last tab layout mismatch: %+v", layout)
	}
	// No stale tab/pane ids in the state snapshot.
	st := revealReq(t, svc, ioc, `{"v":1,"id":"state","op":"state"}`)
	stateText, _ := st["state"].(string)
	for _, stale := range []string{"tab-0", oldPane} {
		if stale != "" && strings.Contains(stateText, stale) {
			t.Fatalf("close last tab state leaked stale id %q: %s", stale, stateText)
		}
	}

	// Closing again with 0 tabs is a structured no-op/error without mutation.
	seq = svc.seq
	events = ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-empty","op":"tab","action":"close"}`)
	if r["ok"] != false || r["code"] != "event_failed" ||
		svc.seq != seq || ioc.eventCount() != events {
		t.Fatalf("close on 0-tab area response=%v seq=%d events=%d", r, svc.seq, ioc.eventCount())
	}

	// Opening a different file from the 0-tab area creates its first tab
	// normally (fresh tab/pane IDs; the live view record is reused).
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	bID, _ := r["view_id"].(string)
	if bID == "" || bID == aID {
		t.Fatalf("open b view id = %q (a=%q)", bID, aID)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != bID {
		t.Fatalf("open b from 0 tabs tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}
	if tab := svc.vm.tabs[0]; tab.ID == "tab-0" || tab.ActivePane == oldPane {
		t.Fatalf("open b reused stale tab/pane id: %+v", tab)
	}

	// Opening a creates a new area tab; closing that non-last tab removes only
	// it and returns to the remaining tab/view.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-a2","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("reopen a failed: %v", r)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 1 || svc.vm.focus != aID {
		t.Fatalf("reopen a area tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-b","op":"tab","action":"close","view":"`+bID+`"}`)
	if r["ok"] != true || svc.seq != seq+1 || r["changed"] != true {
		t.Fatalf("close non-last tab failed: %v seq=%d want=%d", r, svc.seq, seq+1)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != aID ||
		svc.vm.activePaneState() == nil || svc.vm.activePaneState().View != aID {
		t.Fatalf("close non-last left wrong area/focus: tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}

	// Split pane inside the sole area tab: closing the last area tab now
	// succeeds, drops the whole tab, keeps both view records reachable, and
	// resets to a fresh blank 0-tab pane with empty focus/ring.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"split","op":"pane","action":"split","orientation":"vertical","view":"`+aID+`"}`)
	if r["ok"] != true {
		t.Fatalf("split failed: %v", r)
	}
	splitPane := r["pane"].(string)
	seq = svc.seq
	events = ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-split-last","op":"tab","action":"close","view":"`+aID+`"}`)
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(0) ||
		r["active_tab_index"] != float64(-1) || r["focus"] != "" {
		t.Fatalf("close split pane last tab response = %v", r)
	}
	if svc.seq != seq+1 || ioc.eventCount() < events+1 {
		t.Fatalf("close split pane last tab seq/events: seq=%d want=%d events=%d want>=%d",
			svc.seq, seq+1, ioc.eventCount(), events+1)
	}
	panes := svc.vm.allPanes()
	if len(panes) != 1 || panes[0].View != "" || panes[0].ID == splitPane {
		t.Fatalf("split close last tab panes = %+v", panes)
	}
	if len(svc.vm.tabs) != 0 || svc.vm.activeTab != -1 || svc.vm.focus != "" {
		t.Fatalf("split close last tab area state tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}
	if svc.vm.byID[aID] == nil {
		t.Fatalf("split close last tab dropped live view %q", aID)
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 0 {
		t.Fatalf("split close last tab left ring: %v", ring)
	}

	// Tab add from the 0-tab area creates a fresh scratch tab/view/buffer with
	// fresh IDs, makes it active/focused and publishes normally.
	scratchBuffers := len(svc.core.Buffers)
	seq = svc.seq
	events = ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"add-zero","op":"tab","action":"add"}`)
	if r["ok"] != true || r["action"] != "add" ||
		r["tabs"] != float64(1) || r["active_tab_index"] != float64(0) ||
		r["tab_index"] != float64(0) || r["tab_id"] == nil || r["tab_id"] == "" {
		t.Fatalf("add on 0-tab area response = %v", r)
	}
	if svc.seq != seq+1 || ioc.eventCount() < events+1 {
		t.Fatalf("add on 0-tab area seq/events seq=%d want=%d events=%d want>=%d",
			svc.seq, seq+1, ioc.eventCount(), events+1)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 {
		t.Fatalf("add on 0-tab area state tabs=%d active=%d",
			len(svc.vm.tabs), svc.vm.activeTab)
	}
	tab := svc.vm.tabs[0]
	if tab.ID == "tab-0" || tab.ActivePane == oldPane || tab.ActivePane == splitPane {
		t.Fatalf("add on 0-tab area reused stale tab/pane id: %+v", tab)
	}
	if len(svc.core.Buffers) != scratchBuffers+1 {
		t.Fatalf("add on 0-tab area buffers=%d want=%d",
			len(svc.core.Buffers), scratchBuffers+1)
	}
	p := svc.vm.activePaneState()
	if p == nil || p.View == "" || p.View == aID || svc.vm.byID[p.View] == nil ||
		svc.vm.focus != p.View || tab.Focus != p.View {
		t.Fatalf("add on 0-tab area active pane/focus mismatch pane=%+v focus=%q tab=%+v",
			p, svc.vm.focus, tab)
	}
	rec := svc.vm.byID[p.View]
	if rec == nil || rec.Kind != viewKindEditable || rec.BufferID == 0 ||
		svc.vm.byBufferID[rec.BufferID] != rec || rec.Title != "*scratch*" {
		t.Fatalf("add on 0-tab area view/buffer mismatch: rec=%+v", rec)
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 1 || ring[0] != rec.ID {
		t.Fatalf("add on 0-tab area ring=%v want [%s]", ring, rec.ID)
	}
	if st := revealReq(t, svc, ioc, `{"v":1,"id":"state-added","op":"state"}`); st["ok"] != true {
		t.Fatalf("state after add failed: %v", st)
	}

	// tab select/next/prev with 0 tabs remain safe structured no-ops/errors
	// without seq mutation after closing this tab back to 0.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-scratch","op":"tab","action":"close"}`)
	if r["ok"] != true || r["tabs"] != float64(0) {
		t.Fatalf("close scratch tab failed: %v", r)
	}
	settleRevealEvents(ioc)
	seq = svc.seq
	events = ioc.eventCount()
	for _, line := range []string{
		`{"v":1,"id":"sel-empty","op":"tab","action":"select","tab_index":0}`,
		`{"v":1,"id":"next-empty","op":"tab","action":"next"}`,
		`{"v":1,"id":"prev-empty","op":"tab","action":"prev"}`,
	} {
		r = revealReq(t, svc, ioc, line)
		if r["ok"] != false || r["no_mutation"] != nil && r["no_mutation"] != true ||
			svc.seq != seq || ioc.eventCount() != events {
			t.Fatalf("0-tab action response=%v seq=%d want=%d", r, svc.seq, seq)
		}
	}
}
