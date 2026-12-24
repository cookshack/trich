package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitEventCount(t *testing.T, ioc *revealCaptureIO, want int) {
	t.Helper()
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if ioc.eventCount() >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("event count %d < %d", ioc.eventCount(), want)
}

func activeTabEntry(t *testing.T, svc *contextService) *areaTab {
	t.Helper()
	svc.vm.syncActiveTab()
	if svc.vm.activeTab < 0 || svc.vm.activeTab >= len(svc.vm.tabs) {
		t.Fatalf("activeTab out of range: %d tabs=%d", svc.vm.activeTab, len(svc.vm.tabs))
	}
	return svc.vm.tabs[svc.vm.activeTab]
}

func TestAreaTabDuplicateSelectionSplitAndClose(t *testing.T) {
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
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"edit-a","op":"apply","event":["type","EDIT"]}`); r["ok"] != true {
		t.Fatalf("edit a failed: %v", r)
	}
	bufA := curBuf(svc.core)
	if bufA == nil || bufA.Text != "EDITa.txt\n" || bufA.Modified == false || len(bufA.Undo) == 0 {
		t.Fatalf("setup buffer state mismatch: %+v", bufA)
	}
	viewsBefore := len(svc.vm.views)
	bufsBefore := len(svc.core.Buffers)
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 {
		t.Fatalf("open a tabs=%d active=%d", len(svc.vm.tabs), svc.vm.activeTab)
	}
	tab0 := activeTabEntry(t, svc)
	if tab0.ID == "" || tab0.ActivePane != "pane-0" || tab0.Focus != aID {
		t.Fatalf("initial area tab = %+v", tab0)
	}
	if p := svc.vm.activePaneState(); p == nil || p.View != aID {
		t.Fatalf("initial active pane = %+v", p)
	}

	// First add duplicates the active area tab/layout into a fresh tab with
	// fresh pane ids and activates it; source tab stays untouched.
	seq := svc.seq
	events := ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"add-1","op":"tab","action":"add"}`)
	if r["ok"] != true || r["action"] != "add" || r["focus"] != aID ||
		r["tabs"] != float64(2) || r["tab_index"] != float64(1) {
		t.Fatalf("add 1 response = %v", r)
	}
	waitEventCount(t, ioc, events+1)
	if svc.seq != seq+1 {
		t.Fatalf("add 1 seq mismatch: seq=%d want=%d", svc.seq, seq+1)
	}
	if len(svc.vm.views) != viewsBefore || len(svc.core.Buffers) != bufsBefore {
		t.Fatalf("add tab created view/buffer: views=%d buffers=%d", len(svc.vm.views), len(svc.core.Buffers))
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 1 || ring[0] != aID {
		t.Fatalf("add tab duplicated MRU ring entries: %v", ring)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 1 {
		t.Fatalf("add 1 area state tabs=%d active=%d", len(svc.vm.tabs), svc.vm.activeTab)
	}
	tab1 := activeTabEntry(t, svc)
	if tab0.ID == tab1.ID || tab1.ActivePane == tab0.ActivePane {
		t.Fatalf("cloned tab did not get fresh tab/pane ids: tab0=%+v tab1=%+v", tab0, tab1)
	}
	if p0 := firstPaneByID(tab0.Root, "pane-0"); p0 == nil || p0.View != aID {
		t.Fatalf("source tab pane mutated: %+v", p0)
	}
	if p1 := firstPaneByID(tab1.Root, tab1.ActivePane); p1 == nil || p1.View != aID {
		t.Fatalf("cloned tab pane view mismatch: %+v", p1)
	}
	layout, _, _ := svc.vm.buildLayout(svc.core)
	if len(layout.Tabs) != 2 || layout.ActiveTab != tab1.ID || layout.ActiveTabIndex == nil ||
		*layout.ActiveTabIndex != 1 || layout.Root == nil {
		t.Fatalf("layout area tabs mismatch: %+v", layout)
	}
	if layout.Tabs[0].ID == "" || layout.Tabs[1].ID == "" ||
		layout.Tabs[1].View != aID || layout.Tabs[1].Title != "a.txt" ||
		layout.Tabs[1].Kind != viewKindEditable {
		t.Fatalf("layout tab metadata mismatch: %+v", layout.Tabs)
	}
	// Panes carry no per-pane tab-strip fields on the wire.
	rootJSON, _ := json.Marshal(layout.Root)
	if strings.Contains(string(rootJSON), `"tabs"`) ||
		strings.Contains(string(rootJSON), `"active_tab"`) {
		t.Fatalf("pane layout still carries per-pane tab fields: %s", rootJSON)
	}

	// Repeated add appends another cloned area tab and keeps the last active.
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"add-2","op":"tab","action":"add"}`)
	if r["ok"] != true || r["tabs"] != float64(3) || r["tab_index"] != float64(2) {
		t.Fatalf("add 2 response = %v", r)
	}
	if len(svc.vm.tabs) != 3 || svc.vm.activeTab != 2 || svc.seq != seq+1 {
		t.Fatalf("add 2 state tabs=%d active=%d seq=%d", len(svc.vm.tabs), svc.vm.activeTab, svc.seq)
	}
	tab2 := activeTabEntry(t, svc)
	if tab2.ActivePane == tab0.ActivePane || tab2.ActivePane == tab1.ActivePane {
		t.Fatalf("third tab reused pane id: %s", tab2.ActivePane)
	}
	// Snapshot emits one surface view for the shared buffer view.
	view := svc.buildServiceView()
	if len(view.Views) != 1 || view.Views[0].ID != aID || view.Views[0].Buffer == nil ||
		view.Views[0].Buffer.Text != "EDITa.txt\n" {
		t.Fatalf("duplicate tabs changed surface view identity/share: %+v", view.Views)
	}

	// next/prev cycle the area tab list.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"next","op":"tab","action":"next"}`)
	if r["ok"] != true || svc.vm.activeTab != 0 {
		t.Fatalf("next from last = %v active=%d", r, svc.vm.activeTab)
	}
	r = revealReq(t, svc, ioc, `{"v":1,"id":"prev","op":"tab","action":"prev"}`)
	if r["ok"] != true || svc.vm.activeTab != 2 {
		t.Fatalf("prev wraps to last = %v active=%d", r, svc.vm.activeTab)
	}

	// select by tab_index, tab_id, and view metadata.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"sel-idx0","op":"tab","action":"select","tab_index":0}`)
	if r["ok"] != true || svc.vm.activeTab != 0 {
		t.Fatalf("select tab_index 0 = %v active=%d", r, svc.vm.activeTab)
	}
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"sel-id2","op":"tab","action":"select","tab_id":"`+tab2.ID+`"}`)
	if r["ok"] != true || svc.vm.activeTab != 2 {
		t.Fatalf("select tab_id %s = %v active=%d", tab2.ID, r, svc.vm.activeTab)
	}
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"sel-view1","op":"tab","action":"select","view":"`+aID+`","tab_index":1}`)
	if r["ok"] != true || svc.vm.activeTab != 1 {
		t.Fatalf("select view+tab_index1 = %v active=%d", r, svc.vm.activeTab)
	}
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"sel-bad","op":"tab","action":"select","tab_index":9}`)
	if r["ok"] != false || r["code"] != "invalid_request" || svc.seq != seq {
		t.Fatalf("bad select tab_index response=%v seq=%d", r, svc.seq)
	}
	r = revealReq(t, svc, ioc, `{"v":1,"id":"sel-neg","op":"tab","action":"select","tab_index":-1}`)
	if r["ok"] != false || r["code"] != "invalid_request" || svc.seq != seq {
		t.Fatalf("negative select tab_index response=%v seq=%d", r, svc.seq)
	}
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"sel-missing-id","op":"tab","action":"select","tab_id":"tab-99"}`)
	if r["ok"] != false || r["code"] != "tab_not_found" || svc.seq != seq {
		t.Fatalf("missing tab_id response=%v seq=%d", r, svc.seq)
	}
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"sel-wrong-view","op":"tab","action":"select","view":"`+aID+`","tab_index":9}`)
	if r["ok"] != false || r["code"] != "invalid_request" || svc.seq != seq {
		t.Fatalf("select mismatched view/tab_index response=%v seq=%d", r, svc.seq)
	}

	// Edits continue to flow through the one shared buffer/view.
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"edit-2","op":"apply","event":["type","SECOND"]}`); r["ok"] != true {
		t.Fatalf("shared edit failed: %v", r)
	}
	bufA = curBuf(svc.core)
	if bufA == nil || bufA.Text != "EDITSECONDa.txt\n" || len(svc.core.Buffers) != bufsBefore {
		t.Fatalf("duplicate tabs did not share buffer state: %+v buffers=%d", bufA, len(svc.core.Buffers))
	}

	// Close a background area tab: active tab stays selected, views stay live.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sel0","op":"tab","action":"select","tab_index":0}`); r["ok"] != true {
		t.Fatalf("select 0 failed: %v", r)
	}
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-bg","op":"tab","action":"close","tab_index":1}`)
	if r["ok"] != true || r["changed"] != true || svc.seq != seq+1 {
		t.Fatalf("close background tab = %v seq=%d", r, svc.seq)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 0 || svc.vm.tabs[0] != tab0 {
		t.Fatalf("close background tab state tabs=%d active=%d", len(svc.vm.tabs), svc.vm.activeTab)
	}
	if rec := svc.vm.byID[aID]; rec == nil || len(svc.vm.views) != viewsBefore {
		t.Fatalf("close tab deleted view: rec=%v views=%d", rec, len(svc.vm.views))
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 1 || ring[0] != aID {
		t.Fatalf("close duplicate tab changed ring: %v", ring)
	}

	// Close the active tab: deterministic neighbor becomes active.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sel-last","op":"tab","action":"select","tab_index":1}`); r["ok"] != true {
		t.Fatalf("select last failed: %v", r)
	}
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-active","op":"tab","action":"close"}`)
	if r["ok"] != true || r["changed"] != true || len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 {
		t.Fatalf("close active tab = %v state tabs=%d active=%d", r, len(svc.vm.tabs), svc.vm.activeTab)
	}
	if svc.vm.focus != aID || svc.vm.byID[aID] == nil {
		t.Fatalf("close active tab focus/view mismatch focus=%q", svc.vm.focus)
	}

	// Last remaining tab close succeeds in hidden-bar/tabless mode: the live
	// tab/layout/panes/views/focus/ring stay exactly live beneath the hidden
	// bar (always at least one implicit live tab), no blanking occurs.
	settleRevealEvents(ioc)
	seq = svc.seq
	events = ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-last","op":"tab","action":"close","view":"`+aID+`"}`)
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["active_tab_index"] != float64(0) || r["focus"] != aID ||
		r["tab_bar_hidden"] != true || r["closed_tab"] != aID ||
		r["tab_id"] == nil || r["tab"] != aID {
		t.Fatalf("close last tab response=%v", r)
	}
	waitEventCount(t, ioc, events+1)
	if svc.seq != seq+1 {
		t.Fatalf("close last tab mutated seq wrong: seq=%d want=%d", svc.seq, seq+1)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != aID ||
		svc.vm.byID[aID] == nil || !svc.vm.isTabBarHidden() ||
		len(svc.vm.ringSnapshot()) != 1 || svc.vm.ringSnapshot()[0] != aID {
		t.Fatalf("close last tab state tabs=%d active=%d focus=%q view=%v ring=%v hidden=%v",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus,
			svc.vm.byID[aID] != nil, svc.vm.ringSnapshot(), svc.vm.isTabBarHidden())
	}
	if ps := svc.vm.allPanes(); len(ps) != 1 || ps[0].View != aID {
		t.Fatalf("close last tab retained pane mismatch: %+v", ps)
	}

	// Reopening the already-live view from hidden-bar activates it in place;
	// open-file-in-current-pane must not resurrect the bar as a side effect.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"reopen-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true || r["view_id"] != aID {
		t.Fatalf("reopen a after last close failed: %v", r)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != aID ||
		!svc.vm.isTabBarHidden() {
		t.Fatalf("reopen after last close tabs=%d active=%d focus=%q hidden=%v",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus, svc.vm.isTabBarHidden())
	}

	// Add a second area tab then split inside the active tab: split duplicates
	// the current view into a new pane, leaving source pane and other tab
	// layouts untouched.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"add-3","op":"tab","action":"add"}`); r["ok"] != true {
		t.Fatalf("add 3 failed: %v", r)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 1 {
		t.Fatalf("setup split tabs=%d active=%d", len(svc.vm.tabs), svc.vm.activeTab)
	}
	srcTab := activeTabEntry(t, svc)
	srcPaneID := srcTab.ActivePane
	otherTab := svc.vm.tabs[0]
	otherPaneCount := len(walkPanes(otherTab.Root))
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"split-dup","op":"pane","action":"split","orientation":"vertical"}`)
	if r["ok"] != true || r["pane"] == srcPaneID {
		t.Fatalf("split duplicate view failed: %v", r)
	}
	panes := walkPanes(srcTab.Root)
	if len(panes) != 2 || panes[0].ID != srcPaneID || panes[0].View != aID ||
		panes[1].ID != r["pane"].(string) || panes[1].View != aID {
		t.Fatalf("split duplicate pane state = %+v src=%s", panes, srcPaneID)
	}
	if svc.vm.focus != aID || svc.vm.activePane != panes[1].ID {
		t.Fatalf("split focus/activePane mismatch focus=%q active=%q", svc.vm.focus, svc.vm.activePane)
	}
	if len(walkPanes(otherTab.Root)) != otherPaneCount ||
		walkPanes(otherTab.Root)[0].View != aID {
		t.Fatalf("split mutated other tab layout: %+v", walkPanes(otherTab.Root))
	}
	// All pane ids across area tabs stay globally unique.
	seenPane := map[string]bool{}
	for _, tab := range svc.vm.tabs {
		for _, p := range walkPanes(tab.Root) {
			if seenPane[p.ID] {
				t.Fatalf("duplicate pane id across tabs: %s", p.ID)
			}
			seenPane[p.ID] = true
		}
	}
	// Max collapses active tab to one pane, preserving view/focus.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"max","op":"pane","action":"max","pane":"`+srcPaneID+`"}`)
	if r["ok"] != true || len(walkPanes(activeTabEntry(t, svc).Root)) != 1 {
		t.Fatalf("pane max failed: %v", r)
	}
	if len(walkPanes(otherTab.Root)) != otherPaneCount {
		t.Fatalf("pane max mutated other tab")
	}
}

func TestAreaTabErrorsRestoreAndZeroTabArea(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	seq := svc.seq
	before := svc.makeSnapshot(nil)
	beforeView := svc.snapshotViewFor(&before, false)
	if len(beforeView.Layout.Tabs) != 0 || beforeView.Layout.ActiveTab != "" ||
		beforeView.Layout.ActiveTabIndex != nil || beforeView.Layout.TabBarHidden ||
		beforeView.Layout.Root == nil || beforeView.Layout.Root.Rect.Y != 0 {
		t.Fatalf("fresh layout should have 0 area tabs hidden blank geometry: %+v", beforeView.Layout)
	}
	var r map[string]any
	// 0-tab area safe structured no-ops/errors: select/next/prev/close do not
	// mutate state or bump seq.
	for _, tc := range []struct {
		id   string
		line string
	}{
		{"next-empty", `{"v":1,"id":"next-empty","op":"tab","action":"next"}`},
		{"prev-empty", `{"v":1,"id":"prev-empty","op":"tab","action":"prev"}`},
		{"select-empty", `{"v":1,"id":"select-empty","op":"tab","action":"select","tab_index":0}`},
		{"close-empty", `{"v":1,"id":"close-empty","op":"tab","action":"close"}`},
	} {
		r = revealReq(t, svc, ioc, tc.line)
		if r["ok"] != false || svc.seq != seq || len(svc.vm.tabs) != 0 {
			t.Fatalf("%s on empty area response=%v seq=%d tabs=%d",
				tc.id, r, svc.seq, len(svc.vm.tabs))
		}
	}
	// tab add on the 0-tab area creates a fresh scratch tab/view/buffer with
	// fresh tab/pane ids and normal seq/publish.
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"add-empty","op":"tab","action":"add"}`)
	if r["ok"] != true || r["action"] != "add" || r["tabs"] != float64(1) ||
		r["active_tab_index"] != float64(0) || r["tab_index"] != float64(0) ||
		r["pane"] != "pane-1" || r["focus"] == "" || svc.seq != seq+1 ||
		len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 {
		t.Fatalf("add on empty area response=%v seq=%d tabs=%d",
			r, svc.seq, len(svc.vm.tabs))
	}
	if rec := svc.vm.byID[svc.vm.focus]; rec == nil ||
		rec.Kind != viewKindEditable || rec.Title != "*scratch*" ||
		rec.BufferID == 0 || svc.vm.byBufferID[rec.BufferID] != rec {
		t.Fatalf("add on empty area scratch view mismatch: rec=%+v focus=%q",
			rec, svc.vm.focus)
	}
	// Closing that sole tab hides the bar but keeps the live scratch tab.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-empty-added","op":"tab","action":"close"}`)
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["tab_bar_hidden"] != true || len(svc.vm.tabs) != 1 ||
		svc.vm.activeTab != 0 || !svc.vm.isTabBarHidden() {
		t.Fatalf("close sole added tab response=%v tabs=%d active=%d hidden=%v",
			r, len(svc.vm.tabs), svc.vm.activeTab, svc.vm.isTabBarHidden())
	}

	// Stale base_seq is a conflict without mutation/seq/publication.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	seq = svc.seq
	stale := `{"v":1,"id":"add-stale","op":"tab","action":"add","base_seq":` +
		itoaSmall(seq-1) + `}`
	r = revealReq(t, svc, ioc, stale)
	if r["ok"] != false || r["code"] != "conflict" || svc.seq != seq ||
		len(svc.vm.tabs) != 2 {
		t.Fatalf("stale add response=%v seq=%d tabs=%d", r, svc.seq, len(svc.vm.tabs))
	}

	// Read-only role is denied before handler with no mutation/seq bump.
	roIO := &revealCaptureIO{}
	ro := newContextService(sliceNew(work), roIO, "ctx-add-tab-ro", "read-only", 8)
	ro.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only"}`)
	if hr := roIO.lastResponse(t); hr["ok"] != true {
		t.Fatalf("ro hello failed: %v", hr)
	}
	roBuf := createBuffer(ro.core, "a.txt", "alpha\n")
	ro.core.Current = 0
	roRec := ro.vm.newView(viewKindEditable, "document", "a.txt")
	roRec.BufferID = roBuf.ID
	ro.vm.byBufferID[roBuf.ID] = roRec
	ro.vm.appendViewAsTab(ro.core, roRec.ID, true)
	roSeq := ro.seq
	r = revealReq(t, ro, roIO, `{"v":1,"id":"add-ro","op":"tab","action":"add"}`)
	if r["ok"] != false || r["code"] != "capability_denied" ||
		ro.seq != roSeq || len(ro.vm.tabs) != 1 {
		t.Fatalf("read-only add response=%v seq=%d tabs=%d", r, ro.seq, len(ro.vm.tabs))
	}

	// Hidden-bar restore round-trip: a closed-last-tab area saves the live tab
	// + tab_bar_hidden:true, restores with the same retained layout/focus, and
	// tab add reveals the bar preserving the original live tab.
	zeroPath := filepath.Join(t.TempDir(), "restore-zero.json")
	zsvc, zio := newRestoreAuditService(t, work, "command", "ctx-zero-restore", zeroPath, nil)
	r = restoreAuditReq(t, zsvc, zio, map[string]any{"op": "open-file", "path": "a.txt"})
	if r["ok"] != true {
		t.Fatalf("zero restore open failed: %v", r)
	}
	zeroViewID, _ := r["view_id"].(string)
	r = restoreAuditReq(t, zsvc, zio, map[string]any{
		"op": "tab", "action": "close", "view": zeroViewID,
	})
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["tab_bar_hidden"] != true || len(zsvc.vm.tabs) != 1 ||
		!zsvc.vm.isTabBarHidden() {
		t.Fatalf("zero restore close last failed: %v", r)
	}
	zeroData := saveRestoreAudit(t, zsvc, zio, zeroPath)
	var savedZero restoreFile
	if err := json.Unmarshal(zeroData, &savedZero); err != nil {
		t.Fatal(err)
	}
	if len(savedZero.Layout.Tabs) != 1 || !savedZero.Layout.TabBarHidden ||
		savedZero.Layout.ActiveTab == "" || savedZero.Layout.ActiveTabIndex == nil ||
		*savedZero.Layout.ActiveTabIndex != 0 || savedZero.Layout.Root == nil ||
		savedZero.Layout.Focus != zeroViewID {
		t.Fatalf("saved hidden restore layout mismatch: %+v", savedZero.Layout)
	}
	zrestored, zrio := newRestoreAuditService(t, work, "command", "ctx-zero-restore", "", nil)
	if err := zrestored.loadRestoreBytes(zeroData); err != nil {
		t.Fatalf("hidden restore load failed: %v", err)
	}
	if len(zrestored.vm.tabs) != 1 || zrestored.vm.activeTab != 0 ||
		!zrestored.vm.isTabBarHidden() || zrestored.vm.focus != zeroViewID ||
		zrestored.vm.activePaneState() == nil ||
		zrestored.vm.activePaneState().View != zeroViewID {
		t.Fatalf("restored hidden area mismatch tabs=%d active=%d focus=%q hidden=%v",
			len(zrestored.vm.tabs), zrestored.vm.activeTab, zrestored.vm.focus,
			zrestored.vm.isTabBarHidden())
	}
	r = restoreAuditReq(t, zrestored, zrio, map[string]any{
		"op": "tab", "action": "add",
	})
	if r["ok"] != true || r["tabs"] != float64(2) ||
		r["active_tab_index"] != float64(1) || r["tab_id"] == nil ||
		r["tab_bar_hidden"] != false ||
		len(zrestored.vm.tabs) != 2 || zrestored.vm.activeTab != 1 ||
		zrestored.vm.isTabBarHidden() {
		t.Fatalf("tab add after hidden restore failed: %v", r)
	}

	// Restore round-trip with duplicate area tabs and a non-first active tab.
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	rsvc, rio := newRestoreAuditService(t, work, "command", "ctx-add-tab-restore", restorePath, nil)
	restoreAID := ""
	if r := restoreAuditReq(t, rsvc, rio,
		map[string]any{"op": "open-file", "path": "a.txt"}); r["ok"] != true {
		t.Fatalf("restore setup open failed: %v", r)
	} else {
		restoreAID, _ = r["view_id"].(string)
	}
	if r := restoreAuditReq(t, rsvc, rio,
		map[string]any{"op": "apply", "event": []any{"type", "X"}}); r["ok"] != true {
		t.Fatalf("restore setup edit failed: %v", r)
	}
	for i := 0; i < 2; i++ {
		if r := restoreAuditReq(t, rsvc, rio,
			map[string]any{"op": "tab", "action": "add"}); r["ok"] != true {
			t.Fatalf("restore setup add %d failed: %v", i, r)
		}
	}
	if len(rsvc.vm.tabs) != 3 || rsvc.vm.activeTab != 2 {
		t.Fatalf("restore setup tabs=%d active=%d", len(rsvc.vm.tabs), rsvc.vm.activeTab)
	}
	savedTabID := rsvc.vm.tabs[2].ID
	data := saveRestoreAudit(t, rsvc, rio, restorePath)
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Layout.Root == nil || len(saved.Layout.Tabs) != 3 ||
		saved.Layout.ActiveTabIndex == nil || *saved.Layout.ActiveTabIndex != 2 ||
		saved.Layout.ActiveTab != savedTabID {
		t.Fatalf("saved restore area tabs mismatch: %+v", saved.Layout)
	}
	for i, tab := range saved.Layout.Tabs {
		if tab.ID == "" || tab.Root == nil || tab.View != restoreAID || tab.ActivePane == "" {
			t.Fatalf("saved area tab %d mismatch: %+v", i, tab)
		}
	}
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-add-tab-restore", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore area tabs load failed: %v", err)
	}
	if len(restored.vm.tabs) != 3 || restored.vm.activeTab != 2 ||
		restored.vm.tabs[2].ID != savedTabID || restored.vm.focus != restoreAID {
		t.Fatalf("restored area tabs mismatch tabs=%d active=%d focus=%q",
			len(restored.vm.tabs), restored.vm.activeTab, restored.vm.focus)
	}
	seenPane := map[string]bool{}
	for _, tab := range restored.vm.tabs {
		panes := walkPanes(tab.Root)
		if len(panes) != 1 || panes[0].View != restoreAID {
			t.Fatalf("restored tab panes mismatch: %+v", panes)
		}
		if seenPane[panes[0].ID] {
			t.Fatalf("restored duplicate pane id %s", panes[0].ID)
		}
		seenPane[panes[0].ID] = true
	}
	if len(restored.vm.views) != 1 || len(restored.core.Buffers) != 1 ||
		curBuf(restored.core).Text != "Xalpha\n" || curBuf(restored.core).Modified == false {
		t.Fatalf("restored shared buffer/view mismatch: views=%d buffers=%d buf=%+v",
			len(restored.vm.views), len(restored.core.Buffers), curBuf(restored.core))
	}
	if r := restoreAuditReq(t, restored, rio,
		map[string]any{"op": "tab", "action": "next"}); r["ok"] != true ||
		restored.vm.activeTab != 0 {
		t.Fatalf("restored next tab failed: %v active=%d", r, restored.vm.activeTab)
	}
	if r := restoreAuditReq(t, restored, rio,
		map[string]any{"op": "tab", "action": "close", "tab_index": 0}); r["ok"] != true {
		t.Fatalf("restored close tab failed: %v", r)
	}
	if len(restored.vm.tabs) != 2 || restored.vm.activeTab != 0 {
		t.Fatalf("restored close state tabs=%d active=%d", len(restored.vm.tabs), restored.vm.activeTab)
	}

	// Restore salvage repairs out-of-range active_tab_index and missing
	// active_tab to a valid active tab; duplicate pane ids across tabs remain
	// structurally fatal.
	badIdx := 9
	bad := saved
	bad.Layout.ActiveTabIndex = &badIdx
	badData, err := json.Marshal(bad)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.loadRestoreBytes(badData); err != nil {
		t.Fatalf("bad active_tab_index salvage failed: %v", err)
	}
	if restored.vm.activeTab != 2 || restored.vm.tabs[2].ID != savedTabID {
		t.Fatalf("bad active_tab_index not repaired: active=%d tabs=%d",
			restored.vm.activeTab, len(restored.vm.tabs))
	}
	dup := saved
	dupTabs := append([]restoreAreaTab(nil), saved.Layout.Tabs...)
	// Reuse the same pane id in two tabs by cloning root with same pane id.
	rootCopy := *saved.Layout.Tabs[0].Root
	dupTabs[1] = saved.Layout.Tabs[1]
	dupTabs[1].Root = &rootCopy
	dup.Layout.Tabs = dupTabs
	dupData, err := json.Marshal(dup)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.loadRestoreBytes(dupData); err == nil ||
		!strings.Contains(err.Error(), "duplicate restore pane id") {
		t.Fatalf("duplicate pane id restore accepted or wrong error: %v", err)
	}
	missing := saved
	missing.Layout.ActiveTab = "tab-99"
	missing.Layout.ActiveTabIndex = nil
	missingData, _ := json.Marshal(missing)
	if err := restored.loadRestoreBytes(missingData); err != nil {
		t.Fatalf("missing active_tab salvage failed: %v", err)
	}
	if restored.vm.activeTab < 0 || restored.vm.activeTab >= len(restored.vm.tabs) ||
		restored.vm.tabs[restored.vm.activeTab].ID == "tab-99" {
		t.Fatalf("missing active_tab not repaired: active=%d tabs=%d",
			restored.vm.activeTab, len(restored.vm.tabs))
	}
}

func itoaSmall(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
