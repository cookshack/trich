package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAreaTabCloseLastTabHidesBarKeepsLiveTabAndReopens(t *testing.T) {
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
	oldTabID := svc.vm.tabs[0].ID
	seq := svc.seq
	events := ioc.eventCount()

	// Closing the only/last area tab succeeds and hides only the tab-bar
	// chrome: the live tab/layout/panes/views/focus/ring stay exactly intact.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-last","op":"tab","action":"close","view":"`+aID+`"}`)
	if r["ok"] != true || r["changed"] != true || r["action"] != "close" ||
		r["tabs"] != float64(1) || r["active_tab_index"] != float64(0) ||
		r["tab_bar_hidden"] != true || r["tab_id"] != oldTabID ||
		r["tab"] != aID || r["closed_tab"] != aID ||
		r["closed_tab_id"] != oldTabID || r["tab_index"] != float64(0) ||
		r["focus"] != aID {
		t.Fatalf("close last tab response = %v", r)
	}
	if r["reason"] != nil || r["last_tab"] != nil || r["no_mutation"] != nil {
		t.Fatalf("close last tab retained refusal markers: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("close last tab seq=%d want=%d", svc.seq, seq+1)
	}
	waitEventCount(t, ioc, events+1)
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != aID ||
		!svc.vm.isTabBarHidden() || svc.vm.tabs[0].ID != oldTabID {
		t.Fatalf("close last tab area state tabs=%d active=%d focus=%q hidden=%v",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus, svc.vm.isTabBarHidden())
	}
	if svc.vm.byID[aID] == nil || svc.vm.byID[aID].Title != "a.txt" {
		t.Fatalf("close last tab dropped live view record %q", aID)
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 1 || ring[0] != aID {
		t.Fatalf("close last tab changed live MRU ring: %v", ring)
	}
	if p := svc.vm.activePaneState(); p == nil || p.ID != oldPane || p.View != aID ||
		len(p.History) == 0 || p.History[len(p.History)-1] != aID {
		t.Fatalf("close last tab active pane/history mismatch: %+v", p)
	}
	layout, _, _ := svc.vm.buildLayout(svc.core)
	if len(layout.Tabs) != 1 || layout.ActiveTab != oldTabID ||
		layout.ActiveTabIndex == nil || *layout.ActiveTabIndex != 0 ||
		!layout.TabBarHidden || layout.Root == nil ||
		layout.Root.Kind != "pane" || layout.Root.View != aID ||
		layout.Root.Rect.Y != 0 || layout.Root.Rect.Rows != 23 {
		t.Fatalf("close last tab layout mismatch: %+v root=%+v", layout, layout.Root)
	}
	// View snapshot keeps live refs/layout and marks hidden-bar state.
	vresp := revealReq(t, svc, ioc, `{"v":1,"id":"view","op":"view"}`)
	vmap, _ := vresp["view"].(map[string]any)
	lay, _ := vmap["layout"].(map[string]any)
	if vresp["ok"] != true || lay["tab_bar_hidden"] != true {
		t.Fatalf("hidden-bar view missing live refs/flag: %v", vresp)
	}
	if tabsAny, _ := lay["tabs"].([]any); len(tabsAny) != 1 {
		t.Fatalf("hidden-bar view tabs mismatch: %v", lay)
	}
	if rings, _ := vmap["ring"].([]any); len(rings) != 1 || rings[0] != aID {
		t.Fatalf("hidden-bar view ring mismatch: %v", vmap["ring"])
	}

	// Repeat close and select/next/prev on hidden-bar state are safe structured
	// no-ops: no mutation, no seq bump, no event publication, layout retained.
	settleRevealEvents(ioc)
	for _, line := range []string{
		`{"v":1,"id":"close-repeat","op":"tab","action":"close"}`,
		`{"v":1,"id":"select-hidden","op":"tab","action":"select","tab_index":0}`,
		`{"v":1,"id":"next-hidden","op":"tab","action":"next"}`,
		`{"v":1,"id":"prev-hidden","op":"tab","action":"prev"}`,
	} {
		seq = svc.seq
		events = ioc.eventCount()
		r = revealReq(t, svc, ioc, line)
		if r["ok"] != false || r["code"] != "event_failed" ||
			r["reason"] != "tab_bar_hidden" || r["no_mutation"] != true ||
			svc.seq != seq || ioc.eventCount() != events ||
			!svc.vm.isTabBarHidden() || len(svc.vm.tabs) != 1 ||
			svc.vm.focus != aID {
			t.Fatalf("hidden action response=%v seq=%d events=%d", r, svc.seq, ioc.eventCount())
		}
	}

	// Opening a new file from hidden-bar creates a new area tab, clears hidden
	// state and reveals the bar; the original tab/layout stays live.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	bID, _ := r["view_id"].(string)
	if bID == "" || bID == aID {
		t.Fatalf("open b view id = %q (a=%q)", bID, aID)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 1 || svc.vm.focus != bID ||
		svc.vm.isTabBarHidden() || svc.vm.tabs[0].ID != oldTabID {
		t.Fatalf("open b from hidden tabs=%d active=%d focus=%q hidden=%v",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus, svc.vm.isTabBarHidden())
	}
	if tab := svc.vm.tabs[1]; tab.ID == oldTabID || tab.ActivePane == oldPane {
		t.Fatalf("open b reused stale tab/pane id: %+v", tab)
	}
	if svc.vm.byID[aID] == nil {
		t.Fatalf("opening b dropped hidden tab live view %q", aID)
	}
	layout, _, _ = svc.vm.buildLayout(svc.core)
	if layout.TabBarHidden || layout.Root.Rect.Y != 1 || layout.Root.Rect.Rows != 22 {
		t.Fatalf("visible bar layout after open b mismatch: %+v root=%+v", layout, layout.Root)
	}

	// Reopening an existing view activates its existing tab (no duplicate).
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-a2","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("reopen a failed: %v", r)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 0 || svc.vm.focus != aID {
		t.Fatalf("reopen a tabs=%d active=%d focus=%q", len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-b","op":"tab","action":"close","view":"`+bID+`"}`)
	if r["ok"] != true || svc.seq != seq+1 || r["changed"] != true ||
		r["tabs"] != float64(1) || r["tab_bar_hidden"] != false {
		t.Fatalf("close non-last tab failed: %v seq=%d want=%d", r, svc.seq, seq+1)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != aID ||
		svc.vm.isTabBarHidden() || svc.vm.activePaneState() == nil ||
		svc.vm.activePaneState().View != aID {
		t.Fatalf("close non-last left wrong area/focus: tabs=%d active=%d focus=%q hidden=%v",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus, svc.vm.isTabBarHidden())
	}

	// Split pane in the sole visible tab, then close the last tab: both panes
	// and both view occurrences stay live in the hidden-bar area.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"split","op":"pane","action":"split","orientation":"vertical","view":"`+aID+`"}`)
	if r["ok"] != true {
		t.Fatalf("split failed: %v", r)
	}
	splitPane := r["pane"].(string)
	seq = svc.seq
	events = ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-split-last","op":"tab","action":"close","view":"`+aID+`"}`)
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["active_tab_index"] != float64(0) || r["tab_bar_hidden"] != true ||
		r["focus"] != aID {
		t.Fatalf("close split pane last tab response = %v", r)
	}
	waitEventCount(t, ioc, events+1)
	if svc.seq != seq+1 || ioc.eventCount() < events+1 {
		t.Fatalf("close split pane last tab seq/events: seq=%d want=%d events=%d want>=%d",
			svc.seq, seq+1, ioc.eventCount(), events+1)
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 || panes[0].View != aID || panes[1].View != aID ||
		panes[1].ID != splitPane || !svc.vm.isTabBarHidden() {
		t.Fatalf("split hidden last tab panes = %+v hidden=%v", panes, svc.vm.isTabBarHidden())
	}
	if len(svc.vm.tabs) != 1 || svc.vm.byID[aID] == nil ||
		len(svc.vm.ringSnapshot()) != 1 || svc.vm.ringSnapshot()[0] != aID {
		t.Fatalf("split hidden last tab lost tab/view/ring")
	}

	// Add tab from hidden-bar clones the live split layout into a fresh tab
	// (fresh tab/pane IDs), clears hidden state and reveals the bar while
	// preserving the original hidden tab/layout/views/buffers/ring.
	tabCount := len(svc.vm.tabs)
	viewCount := len(svc.vm.views)
	bufCount := len(svc.core.Buffers)
	seq = svc.seq
	events = ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"add-hidden","op":"tab","action":"add"}`)
	if r["ok"] != true || r["action"] != "add" || r["tabs"] != float64(2) ||
		r["active_tab_index"] != float64(1) || r["tab_index"] != float64(1) ||
		r["tab_bar_hidden"] != false || r["focus"] != aID {
		t.Fatalf("add from hidden response = %v", r)
	}
	waitEventCount(t, ioc, events+1)
	if svc.seq != seq+1 || ioc.eventCount() < events+1 {
		t.Fatalf("add from hidden seq/events seq=%d want=%d events=%d want>=%d",
			svc.seq, seq+1, ioc.eventCount(), events+1)
	}
	if len(svc.vm.tabs) != tabCount+1 || svc.vm.activeTab != 1 {
		t.Fatalf("add from hidden state tabs=%d active=%d", len(svc.vm.tabs), svc.vm.activeTab)
	}
	cloned := svc.vm.tabs[1]
	if cloned.ID == svc.vm.tabs[0].ID || len(walkPanes(cloned.Root)) != 2 {
		t.Fatalf("add from hidden clone mismatch: %+v", cloned)
	}
	clonedPanes := walkPanes(cloned.Root)
	if clonedPanes[0].ID == panes[0].ID || clonedPanes[1].ID == panes[1].ID {
		t.Fatalf("add from hidden reused stale pane ids: %+v", clonedPanes)
	}
	if len(svc.vm.views) != viewCount || len(svc.core.Buffers) != bufCount {
		t.Fatalf("add from hidden created view/buffer: views=%d buffers=%d",
			len(svc.vm.views), len(svc.core.Buffers))
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 1 || ring[0] != aID {
		t.Fatalf("add from hidden duplicated ring: %v", ring)
	}
	if svc.vm.tabs[0].ID != oldTabID {
		t.Fatalf("add from hidden replaced original tab: %+v", svc.vm.tabs[0])
	}

	// Closing that added tab leaves the original live tab visible (multi-tab
	// close keeps the bar visible down to one visible tab).
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-added","op":"tab","action":"close"}`)
	if r["ok"] != true || r["tabs"] != float64(1) || r["tab_bar_hidden"] != false {
		t.Fatalf("close added tab = %v", r)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != aID ||
		svc.vm.isTabBarHidden() || len(walkPanes(svc.vm.tabs[0].Root)) != 2 {
		t.Fatalf("close added left wrong visible original state")
	}
}

func TestAreaTabErrorsRestoreAndHiddenZeroTabCompatibility(t *testing.T) {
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
	// 0-tab legacy blank area safe structured no-ops/errors: select/next/prev/
	// close do not mutate state or bump seq.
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
	// tab add on legacy 0-tab creates fresh scratch tab/view/buffer with fresh
	// ids, clears hidden state and shows the bar normally.
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"add-empty","op":"tab","action":"add"}`)
	if r["ok"] != true || r["action"] != "add" || r["tabs"] != float64(1) ||
		r["active_tab_index"] != float64(0) || r["tab_index"] != float64(0) ||
		r["pane"] != "pane-1" || r["focus"] == "" || r["tab_bar_hidden"] != false ||
		svc.seq != seq+1 || len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 {
		t.Fatalf("add on empty area response=%v seq=%d tabs=%d",
			r, svc.seq, len(svc.vm.tabs))
	}
	if rec := svc.vm.byID[svc.vm.focus]; rec == nil ||
		rec.Kind != viewKindEditable || rec.Title != "*scratch*" ||
		rec.BufferID == 0 || svc.vm.byBufferID[rec.BufferID] != rec {
		t.Fatalf("add on empty area scratch view mismatch: rec=%+v focus=%q",
			rec, svc.vm.focus)
	}
	// Closing that sole tab keeps it live in hidden-bar state (no blanking).
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-empty-added","op":"tab","action":"close"}`)
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["tab_bar_hidden"] != true || len(svc.vm.tabs) != 1 ||
		svc.vm.activeTab != 0 || svc.vm.focus == "" {
		t.Fatalf("close sole added tab response=%v tabs=%d active=%d",
			r, len(svc.vm.tabs), svc.vm.activeTab)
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

	// Hidden-bar restore round-trip: last-tab close saves tabs + live root +
	// tab_bar_hidden:true; restoring keeps same live panes/views/focus/history
	// and hidden bar, and a later new tab reveals the bar keeping original.
	hiddenPath := filepath.Join(t.TempDir(), "restore-hidden.json")
	hsvc, hio := newRestoreAuditService(t, work, "command", "ctx-hidden-restore", hiddenPath, nil)
	r = restoreAuditReq(t, hsvc, hio, map[string]any{"op": "open-file", "path": "a.txt"})
	if r["ok"] != true {
		t.Fatalf("hidden restore open failed: %v", r)
	}
	hidViewID, _ := r["view_id"].(string)
	r = restoreAuditReq(t, hsvc, hio, map[string]any{
		"op": "pane", "action": "split", "orientation": "vertical", "view": hidViewID,
	})
	if r["ok"] != true {
		t.Fatalf("hidden restore split failed: %v", r)
	}
	if r := restoreAuditReq(t, hsvc, hio, map[string]any{
		"op": "apply", "event": []any{"type", "EDIT"},
	}); r["ok"] != true {
		t.Fatalf("hidden restore edit failed: %v", r)
	}
	r = restoreAuditReq(t, hsvc, hio, map[string]any{
		"op": "tab", "action": "close", "view": hidViewID,
	})
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["tab_bar_hidden"] != true || !hsvc.vm.isTabBarHidden() {
		t.Fatalf("hidden restore close last failed: %v", r)
	}
	hLayout, _, _ := hsvc.vm.buildLayout(hsvc.core)
	hPanes := hsvc.vm.allPanes()
	if len(hLayout.Tabs) != 1 || !hLayout.TabBarHidden ||
		hLayout.Root == nil || hLayout.Root.Rect.Y != 0 ||
		len(hPanes) != 2 || hPanes[0].View != hidViewID || hPanes[1].View != hidViewID {
		t.Fatalf("hidden restore live state mismatch layout=%+v panes=%+v", hLayout, hPanes)
	}
	hiddenTabID := hsvc.vm.tabs[0].ID
	hiddenData := saveRestoreAudit(t, hsvc, hio, hiddenPath)
	var savedHidden restoreFile
	if err := json.Unmarshal(hiddenData, &savedHidden); err != nil {
		t.Fatal(err)
	}
	if len(savedHidden.Layout.Tabs) != 1 || !savedHidden.Layout.TabBarHidden ||
		savedHidden.Layout.ActiveTab != hiddenTabID ||
		savedHidden.Layout.ActiveTabIndex == nil || *savedHidden.Layout.ActiveTabIndex != 0 ||
		savedHidden.Layout.Focus != hidViewID || savedHidden.Layout.Root == nil {
		t.Fatalf("saved hidden restore layout mismatch: %+v", savedHidden.Layout)
	}
	if !strings.Contains(string(hiddenData), "tab_bar_hidden") {
		t.Fatalf("hidden restore missing tab_bar_hidden:true: %s", hiddenData)
	}
	hrestored, hrio := newRestoreAuditService(t, work, "command", "ctx-hidden-restore", "", nil)
	if err := hrestored.loadRestoreBytes(hiddenData); err != nil {
		t.Fatalf("hidden restore load failed: %v", err)
	}
	if len(hrestored.vm.tabs) != 1 || hrestored.vm.tabs[0].ID != hiddenTabID ||
		!hrestored.vm.isTabBarHidden() || hrestored.vm.focus != hidViewID ||
		len(hrestored.vm.allPanes()) != 2 || hrestored.vm.byID[hidViewID] == nil ||
		curBuf(hrestored.core).Text != "EDITalpha\n" || !curBuf(hrestored.core).Modified {
		t.Fatalf("restored hidden state mismatch tabs=%d hidden=%v focus=%q panes=%d",
			len(hrestored.vm.tabs), hrestored.vm.isTabBarHidden(), hrestored.vm.focus,
			len(hrestored.vm.allPanes()))
	}
	rhLayout, _, _ := hrestored.vm.buildLayout(hrestored.core)
	if !rhLayout.TabBarHidden || rhLayout.Root.Rect.Y != 0 || rhLayout.Root.Rect.Rows != 23 {
		t.Fatalf("restored hidden layout geometry mismatch: %+v root=%+v", rhLayout, rhLayout.Root)
	}
	r = restoreAuditReq(t, hrestored, hrio, map[string]any{"op": "tab", "action": "add"})
	if r["ok"] != true || r["tabs"] != float64(2) || r["active_tab_index"] != float64(1) ||
		r["tab_bar_hidden"] != false || len(hrestored.vm.tabs) != 2 ||
		hrestored.vm.isTabBarHidden() || hrestored.vm.tabs[0].ID != hiddenTabID {
		t.Fatalf("tab add after hidden restore failed: %v tabs=%d hidden=%v",
			r, len(hrestored.vm.tabs), hrestored.vm.isTabBarHidden())
	}
	if len(hrestored.vm.byID[hidViewID].Title) == 0 ||
		len(hrestored.vm.allAreaPanes()) != 4 {
		t.Fatalf("add after hidden restore did not keep original split live: area panes=%d",
			len(hrestored.vm.allAreaPanes()))
	}

	// Legacy 0-tab restore round-trip remains valid: tabs absent, blank root
	// heading y:0, hidden by 0-tab rule, no synthetic fallback on load, and
	// tab add creates the first visible tab normally.
	legacyPath := filepath.Join(t.TempDir(), "restore-legacy-zero.json")
	zsvc, zio := newRestoreAuditService(t, work, "command", "ctx-legacy-zero", legacyPath, nil)
	_ = zsvc
	_ = zio
	legacyZero := map[string]any{
		"schema": "trich-restore", "version": 1, "context_id": "ctx-legacy-zero",
		"layout": map[string]any{
			"active_pane": "pane-0", "focus": "",
			"root": map[string]any{"kind": "pane", "id": "pane-0"},
		},
	}
	legacyData, err := json.Marshal(legacyZero)
	if err != nil {
		t.Fatal(err)
	}
	lrestored, lrio := newRestoreAuditService(t, work, "command", "ctx-legacy-zero", "", nil)
	if err := lrestored.loadRestoreBytes(legacyData); err != nil {
		t.Fatalf("legacy 0-tab restore load failed: %v", err)
	}
	if len(lrestored.vm.tabs) != 0 || lrestored.vm.activeTab != -1 ||
		lrestored.vm.isTabBarHidden() || lrestored.vm.focus != "" ||
		lrestored.vm.activePaneState() == nil ||
		lrestored.vm.activePaneState().View != "" {
		t.Fatalf("legacy 0-tab restore state mismatch tabs=%d active=%d hidden=%v focus=%q",
			len(lrestored.vm.tabs), lrestored.vm.activeTab,
			lrestored.vm.isTabBarHidden(), lrestored.vm.focus)
	}
	llLayout, _, _ := lrestored.vm.buildLayout(lrestored.core)
	if len(llLayout.Tabs) != 0 || llLayout.TabBarHidden ||
		llLayout.Root == nil || llLayout.Root.Rect.Y != 0 || llLayout.Root.Rect.Rows != 23 {
		t.Fatalf("legacy 0-tab layout mismatch: %+v", llLayout)
	}
	r = restoreAuditReq(t, lrestored, lrio, map[string]any{"op": "tab", "action": "add"})
	if r["ok"] != true || r["tabs"] != float64(1) ||
		r["active_tab_index"] != float64(0) || r["tab_id"] == nil ||
		r["tab_bar_hidden"] != false || len(lrestored.vm.tabs) != 1 ||
		lrestored.vm.activeTab != 0 || lrestored.vm.isTabBarHidden() {
		t.Fatalf("tab add after legacy 0-tab restore failed: %v", r)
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
		saved.Layout.ActiveTab != savedTabID || saved.Layout.TabBarHidden {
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
		restored.vm.tabs[2].ID != savedTabID || restored.vm.focus != restoreAID ||
		restored.vm.isTabBarHidden() {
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

func TestTablessHiddenLastTabCloseBufferAndStartupDir(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "b.txt"), []byte("beta\n"), 0666); err != nil {
		t.Fatal(err)
	}

	// Fresh service blank 0-tab startup: hidden bar/no row by 0-tab rule.
	svc, ioc := newRevealTestService(t, work)
	if svc.vm.isTabBarHidden() || len(svc.vm.tabs) != 0 {
		t.Fatalf("fresh VM should be 0-tab legacy blank")
	}
	// Implicit startup Dir (106) is a live hidden-bar tab, not 0-tab blank.
	if err := svc.ensureStartupDirView(work); err != nil {
		t.Fatalf("ensureStartupDirView failed: %v", err)
	}
	if len(svc.vm.tabs) != 1 || !svc.vm.isTabBarHidden() ||
		svc.vm.focus == "" || svc.vm.byID[svc.vm.focus] == nil {
		t.Fatalf("startup Dir hidden state tabs=%d hidden=%v focus=%q",
			len(svc.vm.tabs), svc.vm.isTabBarHidden(), svc.vm.focus)
	}
	dirView := svc.vm.focus
	startupLayout, _, _ := svc.vm.buildLayout(svc.core)
	if !startupLayout.TabBarHidden || len(startupLayout.Tabs) != 1 ||
		startupLayout.Root == nil || startupLayout.Root.Rect.Y != 0 ||
		startupLayout.Root.Rect.Rows != 23 {
		t.Fatalf("startup hidden layout mismatch: %+v root=%+v", startupLayout, startupLayout.Root)
	}
	// Hidden startup Dir close is safe no-op; selecting/next no-op too.
	seq := svc.seq
	r := revealReq(t, svc, ioc, `{"v":1,"id":"close-startup-dir","op":"tab","action":"close"}`)
	if r["ok"] != false || r["reason"] != "tab_bar_hidden" || svc.seq != seq ||
		!svc.vm.isTabBarHidden() || svc.vm.focus != dirView {
		t.Fatalf("hidden startup Dir close response=%v", r)
	}

	// Explicit new file opens a new area tab, reveals the bar and preserves
	// the live hidden startup Dir tab/layout.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aID, _ := r["view_id"].(string)
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 1 || svc.vm.focus != aID ||
		svc.vm.isTabBarHidden() || svc.vm.tabs[0].Focus != dirView {
		t.Fatalf("with current tabs=%d active=%d focus=%q hidden=%v",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus, svc.vm.isTabBarHidden())
	}
	vLayout, _, _ := svc.vm.buildLayout(svc.core)
	if vLayout.TabBarHidden || vLayout.Root.Rect.Y != 1 || vLayout.Root.Rect.Rows != 22 {
		t.Fatalf("visible bar after startup Dir open mismatch: %+v root=%+v", vLayout, vLayout.Root)
	}

	// Split the hidden-capable live tab to hold a + Dir; hide the bar again by
	// closing the sole final tab after dropping the extra tab.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"split-a-dir","op":"open-dir","path":".","open_in":"split"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir split failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	if dirID == "" {
		t.Fatalf("open-dir split missing view_id: %v", r)
	}
	// Close non-active startup Dir tab 0, leaving one visible tab with split a+Dir.
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-startup-tab","op":"tab","action":"close","tab_index":0}`)
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["tab_bar_hidden"] != false || svc.vm.isTabBarHidden() {
		t.Fatalf("close non-last startup Dir response=%v hidden=%v", r, svc.vm.isTabBarHidden())
	}
	if len(svc.vm.tabs) != 1 || svc.vm.focus != dirID {
		t.Fatalf("after close startup tab focus=%q want=%q", svc.vm.focus, dirID)
	}
	// Close final tab hides bar keeping both split panes live.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"hide-final","op":"tab","action":"close"}`)
	if r["ok"] != true || r["changed"] != true || r["tabs"] != float64(1) ||
		r["tab_bar_hidden"] != true || !svc.vm.isTabBarHidden() {
		t.Fatalf("hide final tab response=%v hidden=%v", r, svc.vm.isTabBarHidden())
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 || panes[0].View == panes[1].View || svc.vm.byID[aID] == nil ||
		svc.vm.byID[dirID] == nil {
		t.Fatalf("hidden final tab panes mismatch: %+v", panes)
	}
	// Open-file existing a in split activates that view in place; bar stays
	// hidden, panes/buffers/ring/scroll unchanged.
	if r := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"scroll-h","op":"view-scroll","pane":"%s","dy":1}`, panes[0].ID)); r["ok"] != true {
		t.Fatalf("hidden scroll failed: %v", r)
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"focus-h","op":"focus","view":"`+aID+`"}`); r["ok"] != true {
		t.Fatalf("hidden focus failed: %v", r)
	}
	// C-t/add tab from hidden clears hidden state, shows bar and clones live
	// hidden tab with fresh IDs while keeping original layout live.
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"add-hidden","op":"tab","action":"add"}`)
	if r["ok"] != true || r["tabs"] != float64(2) || r["tab_bar_hidden"] != false ||
		r["tab_id"] == nil || r["tab_id"] == "" || svc.seq != seq+1 ||
		len(svc.vm.tabs) != 2 || svc.vm.isTabBarHidden() {
		t.Fatalf("add hidden response=%v hidden=%v", r, svc.vm.isTabBarHidden())
	}

	// close-buffer in a hidden-bar final tab: a split tab holding distinct
	// buffers a+b, bar hidden by closing the final tab. Closing a keeps the
	// fallback b view on screen with the bar still hidden; closing b remains
	// safe last_buffer refusal without blanking panes or showing the bar.
	cbSvc, cbIO := newRevealTestService(t, work)
	if r := revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("hidden close-buffer setup open a failed: %v", r)
	}
	cbA, _ := func() (string, any) {
		vr := cbSvc.vm.activePaneState()
		if vr == nil {
			return "", nil
		}
		return vr.View, nil
	}()
	if r := revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-open-b","op":"open-file","path":"b.txt","open_in":"split"}`); r["ok"] != true {
		t.Fatalf("hidden close-buffer setup split b failed: %v", r)
	}
	cbB := cbSvc.vm.activePaneState().View
	if cbA == "" || cbB == "" || cbA == cbB {
		t.Fatalf("hidden close-buffer setup views a=%q b=%q", cbA, cbB)
	}
	if r := revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-hide","op":"tab","action":"close"}`); r["ok"] != true ||
		!cbSvc.vm.isTabBarHidden() || len(cbSvc.vm.tabs) != 1 {
		t.Fatalf("hidden close-buffer setup hide failed: %v", r)
	}
	if r := revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-close-a","op":"close-buffer","view":"`+cbA+`"}`); r["ok"] != true {
		t.Fatalf("hidden close-buffer a failed: %v", r)
	}
	if cbSvc.vm.byID[cbA] != nil || cbSvc.vm.byID[cbB] == nil ||
		!cbSvc.vm.isTabBarHidden() || len(cbSvc.vm.tabs) != 1 ||
		cbSvc.vm.focus != cbB {
		t.Fatalf("hidden close-buffer state viewA=%v viewB=%v hidden=%v tabs=%d focus=%q",
			cbSvc.vm.byID[cbA] != nil, cbSvc.vm.byID[cbB] != nil,
			cbSvc.vm.isTabBarHidden(), len(cbSvc.vm.tabs), cbSvc.vm.focus)
	}
	for _, p := range cbSvc.vm.allPanes() {
		if p == nil || p.View != cbB {
			t.Fatalf("hidden close-buffer left blank/non-fallback pane: %+v", p)
		}
	}
	cbLayout, _, _ := cbSvc.vm.buildLayout(cbSvc.core)
	if !cbLayout.TabBarHidden || cbLayout.Root.Rect.Y != 0 ||
		len(cbLayout.Tabs) != 1 || cbLayout.Focus != cbB {
		t.Fatalf("hidden close-buffer layout mismatch: %+v", cbLayout)
	}
	seq = cbSvc.seq
	r = revealReq(t, cbSvc, cbIO, `{"v":1,"id":"cb-close-last","op":"close-buffer","view":"`+cbB+`"}`)
	if r["ok"] != false || r["reason"] != "last_buffer" || r["no_mutation"] != true ||
		cbSvc.seq != seq || cbSvc.vm.byID[cbB] == nil ||
		!cbSvc.vm.isTabBarHidden() || len(cbSvc.vm.tabs) != 1 {
		t.Fatalf("hidden last_buffer close response=%v", r)
	}
}
