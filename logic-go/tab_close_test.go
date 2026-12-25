package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNoTabBarAlwaysHiddenStartupDirSplitAndCloseBuffer(t *testing.T) {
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
	assertSingleImplicitArea(t, svc, "fresh blank")

	// Startup Dir (106) fills the blank pane in the single implicit area; no
	// tab bar row is ever reserved.
	if err := svc.ensureStartupDirView(work); err != nil {
		t.Fatalf("ensureStartupDirView failed: %v", err)
	}
	assertSingleImplicitArea(t, svc, "startup dir")
	if svc.vm.focus == "" || svc.vm.byID[svc.vm.focus] == nil {
		t.Fatalf("startup Dir focus missing: %q", svc.vm.focus)
	}
	dirView := svc.vm.focus
	startupLayout, _, _ := svc.vm.buildLayout(svc.core)
	if !startupLayout.TabBarHidden || len(startupLayout.Tabs) != 1 ||
		startupLayout.ActiveTab != implicitTabID ||
		startupLayout.Root == nil || startupLayout.Root.Rect.Y != 0 ||
		startupLayout.Root.Rect.Rows != 23 {
		t.Fatalf("startup no-bar layout mismatch: %+v root=%+v", startupLayout, startupLayout.Root)
	}

	// Opening a file replaces the current pane in the same single area; the
	// startup Dir view stays live detached in views/ring for MRU switching.
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aID := r["view_id"].(string)
	assertSingleImplicitArea(t, svc, "open a")
	if svc.vm.focus != aID || svc.vm.activePaneState().View != aID ||
		svc.vm.activePane != "pane-0" || svc.vm.byID[dirView] == nil ||
		svc.vm.paneContaining(dirView) != nil {
		t.Fatalf("open a placement mismatch active=%+v dirLive=%v dirPane=%v",
			svc.vm.activePaneState(), svc.vm.byID[dirView] != nil,
			svc.vm.paneContaining(dirView))
	}
	vLayout, _, _ := svc.vm.buildLayout(svc.core)
	if !vLayout.TabBarHidden || vLayout.Root.Rect.Y != 0 ||
		vLayout.Root.Rect.Rows != 23 || vLayout.Focus != aID {
		t.Fatalf("no-bar layout after open a mismatch: %+v root=%+v", vLayout, vLayout.Root)
	}
	if ring := svc.vm.ringSnapshot(); len(ring) < 2 || ring[0] != aID || ring[1] != dirView {
		t.Fatalf("open a ring mismatch: %v want [%s %s]", ring, aID, dirView)
	}

	// Split keeps both panes live in the same root; tab close is removed as a
	// structured unsupported no-op and never mutates/focuses/bar.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"split-a-dir","op":"open-dir","path":".","open_in":"split"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir split failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	if dirID == "" || len(svc.vm.allPanes()) != 2 {
		t.Fatalf("open-dir split mismatch id=%q panes=%+v", dirID, svc.vm.allPanes())
	}
	assertSingleImplicitArea(t, svc, "split")
	settleRevealEvents(ioc)
	seq := svc.seq
	events := ioc.eventCount()
	for _, line := range []string{
		`{"v":1,"id":"close-tab","op":"tab","action":"close"}`,
		`{"v":1,"id":"close-tab-view","op":"tab","action":"close","view":"` + aID + `"}`,
		`{"v":1,"id":"add-tab","op":"tab","action":"add"}`,
	} {
		r = revealReq(t, svc, ioc, line)
		if r["ok"] != false || r["code"] != "unsupported" || r["reason"] != "tabs_removed" ||
			r["no_mutation"] != true || svc.seq != seq || ioc.eventCount() != events {
			t.Fatalf("tab op after split response=%v seq=%d want=%d events=%d want=%d", r, svc.seq, seq, ioc.eventCount(), events)
		}
		assertSingleImplicitArea(t, svc, "tab op")
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 || panes[0].View != aID || panes[1].View != dirID ||
		svc.vm.byID[aID] == nil || svc.vm.byID[dirID] == nil {
		t.Fatalf("panes after removed tab op mismatch: %+v", panes)
	}

	// Reopening existing a activates its pane in place (no duplicate/tab).
	r = revealReq(t, svc, ioc, `{"v":1,"id":"focus-a","op":"focus","view":"`+aID+`"}`)
	if r["ok"] != true || r["pane"] != panes[0].ID || svc.vm.focus != aID {
		t.Fatalf("focus existing a mismatch: %v focus=%q", r, svc.vm.focus)
	}
	assertSingleImplicitArea(t, svc, "focus existing")

	// close-buffer in a split root: closing a leaves b/fallback on screen with
	// the single implicit tab still live and no tab bar; closing the final
	// remaining buffer stays a structured last_buffer refusal.
	cbSvc, cbIO := newRevealTestService(t, work)
	if r := revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("close-buffer setup open a failed: %v", r)
	}
	cbA := cbSvc.vm.activePaneState().View
	if r := revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-open-b","op":"open-file","path":"b.txt","open_in":"split"}`); r["ok"] != true {
		t.Fatalf("close-buffer setup split b failed: %v", r)
	}
	cbB := cbSvc.vm.activePaneState().View
	if cbA == "" || cbB == "" || cbA == cbB {
		t.Fatalf("close-buffer setup views a=%q b=%q", cbA, cbB)
	}
	if r := revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-close-a","op":"close-buffer","view":"`+cbA+`"}`); r["ok"] != true {
		t.Fatalf("close-buffer a failed: %v", r)
	}
	if cbSvc.vm.byID[cbA] != nil || cbSvc.vm.byID[cbB] == nil ||
		!cbSvc.vm.isTabBarHidden() || cbSvc.vm.focus != cbB {
		t.Fatalf("close-buffer state viewA=%v viewB=%v hidden=%v focus=%q",
			cbSvc.vm.byID[cbA] != nil, cbSvc.vm.byID[cbB] != nil,
			cbSvc.vm.isTabBarHidden(), cbSvc.vm.focus)
	}
	assertSingleImplicitArea(t, cbSvc, "close-buffer")
	for _, p := range cbSvc.vm.allPanes() {
		if p == nil || p.View != cbB {
			t.Fatalf("close-buffer left blank/non-fallback pane: %+v", p)
		}
	}
	cbLayout, _, _ := cbSvc.vm.buildLayout(cbSvc.core)
	if !cbLayout.TabBarHidden || cbLayout.Root.Rect.Y != 0 ||
		len(cbLayout.Tabs) != 1 || cbLayout.Focus != cbB {
		t.Fatalf("close-buffer layout mismatch: %+v", cbLayout)
	}
	seq = cbSvc.seq
	r = revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-close-last","op":"close-buffer","view":"`+cbB+`"}`)
	if r["ok"] != false || r["reason"] != "last_buffer" || r["no_mutation"] != true ||
		cbSvc.seq != seq || cbSvc.vm.byID[cbB] == nil ||
		!cbSvc.vm.isTabBarHidden() {
		t.Fatalf("last_buffer close response=%v", r)
	}
	assertSingleImplicitArea(t, cbSvc, "last buffer refusal")
}
