package logic

import (
	"encoding/json"
	"fmt"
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
	if svc.vm.activeTab != 0 || len(svc.vm.tabs) != 1 {
		t.Fatalf("single implicit area invariant broken: active=%d tabs=%d",
			svc.vm.activeTab, len(svc.vm.tabs))
	}
	return svc.vm.tabs[0]
}

func assertSingleImplicitArea(t *testing.T, svc *contextService, label string) {
	t.Helper()
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 ||
		svc.vm.tabs[0] == nil || svc.vm.tabs[0].ID != implicitTabID ||
		!svc.vm.isTabBarHidden() {
		t.Fatalf("%s: single implicit area invariant broken tabs=%d active=%d hidden=%v",
			label, len(svc.vm.tabs), svc.vm.activeTab, svc.vm.isTabBarHidden())
	}
}

func TestTabsRemovedSingleImplicitAreaAndStructuredUnsupported(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	assertSingleImplicitArea(t, svc, "fresh")

	before := svc.buildServiceView()
	if len(before.Layout.Tabs) != 1 || before.Layout.Tabs[0].ID != implicitTabID ||
		before.Layout.ActiveTab != implicitTabID ||
		before.Layout.ActiveTabIndex == nil || *before.Layout.ActiveTabIndex != 0 ||
		!before.Layout.TabBarHidden || before.Layout.Root == nil ||
		before.Layout.Root.Rect.Y != 0 || before.Layout.Root.Rect.Rows != 23 {
		t.Fatalf("fresh single-area layout mismatch: %+v root=%+v", before.Layout, before.Layout.Root)
	}

	// Every tab action is a structured unsupported no-op with no mutation,
	// seq bump or publication; no tab id/action semantics execute.
	seq := svc.seq
	events := ioc.eventCount()
	ringBefore := svc.vm.ringSnapshot()
	for _, line := range []string{
		`{"v":1,"id":"tab-add","op":"tab","action":"add"}`,
		`{"v":1,"id":"tab-select","op":"tab","action":"select","tab_index":0}`,
		`{"v":1,"id":"tab-next","op":"tab","action":"next"}`,
		`{"v":1,"id":"tab-prev","op":"tab","action":"prev"}`,
		`{"v":1,"id":"tab-close","op":"tab","action":"close"}`,
		`{"v":1,"id":"tab-close-view","op":"tab","action":"close","view":"view-999"}`,
		`{"v":1,"id":"tab-bogus","op":"tab","action":"bogus"}`,
	} {
		r := revealReq(t, svc, ioc, line)
		if r["ok"] != false || r["code"] != "unsupported" ||
			r["reason"] != "tabs_removed" || r["no_mutation"] != true ||
			svc.seq != seq || ioc.eventCount() != events {
			t.Fatalf("tab op response=%v seq=%d events=%d", r, svc.seq, ioc.eventCount())
		}
		assertSingleImplicitArea(t, svc, line)
		if got := svc.vm.ringSnapshot(); len(got) != len(ringBefore) {
			t.Fatalf("tab op mutated ring: %v -> %v", ringBefore, got)
		}
	}

	// Stale base_seq remains conflict/no mutation; read-only role denied
	// before the handler.
	r := revealReq(t, svc, ioc, fmt.Sprintf(
		`{"v":1,"id":"tab-stale","op":"tab","action":"add","base_seq":%d}`, seq+99))
	if r["ok"] != false || r["code"] != "conflict" || svc.seq != seq {
		t.Fatalf("stale tab op response=%v seq=%d", r, svc.seq)
	}
	roIO := &revealCaptureIO{}
	ro := newContextService(sliceNew(work), roIO, "ctx-tab-ro", "read-only", 8)
	ro.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only"}`)
	roSeq := ro.seq
	r = revealReq(t, ro, roIO, `{"v":1,"id":"tab-ro","op":"tab","action":"add"}`)
	if r["ok"] != false || r["code"] != "capability_denied" || ro.seq != roSeq {
		t.Fatalf("read-only tab op response=%v seq=%d", r, ro.seq)
	}
}

func TestNoTabsOpenPathsUseSingleRootReplaceOrSplit(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt", "notes.md"} {
		content := name + " line\n"
		if name == "notes.md" {
			content = "# Notes\n\n- one\n"
		}
		if err := os.WriteFile(filepath.Join(work, name), []byte(content), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()

	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aID := r["view_id"].(string)
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	bID := r["view_id"].(string)
	assertSingleImplicitArea(t, svc, "open-file b")
	if bID == aID || svc.vm.activePane != "pane-0" ||
		svc.vm.activePaneState().View != bID || svc.vm.byID[aID] == nil ||
		svc.vm.paneContaining(aID) != nil {
		t.Fatalf("open-file did not replace current pane: active=%+v a=%v", svc.vm.activePaneState(), svc.vm.byID[aID] != nil)
	}
	if ring := svc.vm.ringSnapshot(); len(ring) != 2 || ring[0] != bID || ring[1] != aID {
		t.Fatalf("open-file replace ring=%v want [%s %s]", ring, bID, aID)
	}

	// Explicit split keeps source pane while adding the duplicated view.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"split-a","op":"pane","action":"split","orientation":"vertical","view":"`+aID+`"}`)
	if r["ok"] != true {
		t.Fatalf("split a failed: %v", r)
	}
	splitID := r["pane"].(string)
	panes := svc.vm.allPanes()
	if len(panes) != 2 || panes[0].View != bID || panes[1].View != aID ||
		svc.vm.focus != aID || svc.vm.activePane != splitID {
		t.Fatalf("split layout mismatch panes=%+v active=%q focus=%q", panes, svc.vm.activePane, svc.vm.focus)
	}
	assertSingleImplicitArea(t, svc, "split")

	// open_in:split adds a third pane in the same single root; no tab.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-c-split","op":"open-file","path":"c.txt","open_in":"split","orientation":"horizontal"}`)
	if r["ok"] != true {
		t.Fatalf("open-file split c failed: %v", r)
	}
	cID := r["view_id"].(string)
	if len(svc.vm.allPanes()) != 3 {
		t.Fatalf("open-file split panes=%d want 3", len(svc.vm.allPanes()))
	}
	assertSingleImplicitArea(t, svc, "open-file split")

	// Dir, builtin, markdown and external Code opens all replace the active
	// pane (no new tab/root growth); previous views remain live in ring/views.
	beforeOpenCount := len(svc.vm.views)
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	assertSingleImplicitArea(t, svc, "open-dir")
	if len(svc.vm.allPanes()) != 3 || svc.vm.activePaneState().View != dirID {
		t.Fatalf("open-dir placement mismatch active=%+v panes=%d", svc.vm.activePaneState(), len(svc.vm.allPanes()))
	}

	r = revealReq(t, svc, ioc, `{"v":1,"id":"builtin-about","op":"builtin","surface":"about"}`)
	if r["ok"] != true {
		t.Fatalf("builtin about failed: %v", r)
	}
	aboutID := r["view_id"].(string)
	assertSingleImplicitArea(t, svc, "builtin")
	if svc.vm.activePaneState().View != aboutID || len(svc.vm.views) != beforeOpenCount+2 {
		t.Fatalf("builtin placement mismatch active=%+v views=%d", svc.vm.activePaneState(), len(svc.vm.views))
	}

	r = revealReq(t, svc, ioc, `{"v":1,"id":"md","op":"markdown","path":"notes.md"}`)
	if r["ok"] != true {
		t.Fatalf("markdown open failed: %v", r)
	}
	mdID, _ := r["view_id"].(string)
	assertSingleImplicitArea(t, svc, "markdown")
	if mdID == "" || svc.vm.activePaneState().View != mdID {
		t.Fatalf("markdown placement mismatch active=%+v md=%q", svc.vm.activePaneState(), mdID)
	}

	// Main Code view takes focus when nothing else is focused? Here focus is
	// md, so a main lane stays detached in views/ring without creating a tab.
	ext := svc.vm.createExternalView("fake-adapter", "Fake", "ses_main", "", "Main", "build", "main", svc.core)
	if ext == nil {
		t.Fatal("createExternalView returned nil")
	}
	assertSingleImplicitArea(t, svc, "external")
	if svc.vm.activePaneState().View != mdID || svc.vm.byID[ext.ID] == nil {
		t.Fatalf("background Code view replaced active pane or vanished: active=%+v", svc.vm.activePaneState())
	}
	// Focusing the detached Code view installs it in the active pane without a
	// new tab.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"focus-ext","op":"focus","view":"`+ext.ID+`"}`)
	if r["ok"] != true {
		t.Fatalf("focus external failed: %v", r)
	}
	assertSingleImplicitArea(t, svc, "focus external")
	if svc.vm.focus != ext.ID || svc.vm.activePaneState().View != ext.ID {
		t.Fatalf("focus external active=%+v focus=%q", svc.vm.activePaneState(), svc.vm.focus)
	}
	for _, id := range []string{aID, bID, cID, dirID, aboutID, mdID, ext.ID} {
		if svc.vm.byID[id] == nil {
			t.Fatalf("view %s lost after no-tab replacements", id)
		}
	}
	layout, _, _ := svc.vm.buildLayout(svc.core)
	if len(layout.Tabs) != 1 || layout.Root.Rect.Y != 0 {
		t.Fatalf("layout after open paths mismatch: %+v root=%+v", layout, layout.Root)
	}
}

func TestLegacyMultiTabRestoreMigratesToSingleRootPreservingViews(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	raw := `{
		"schema":"trich-restore","version":1,"context_id":"ctx-multi-tab-migrate","seq":4,
		"size":{"cols":80,"rows":24},
		"buffers":[
			{"name":"a.txt","point":0,"modified":false,"text":"a.txt\n"},
			{"name":"b.txt","point":0,"modified":false,"text":"b.txt\n"},
			{"name":"c.txt","point":0,"modified":false,"text":"c.txt\n"}
		],
		"views":[
			{"id":"view-0","kind":"editable","surface":"document","title":"a.txt","buffer":"a.txt"},
			{"id":"view-1","kind":"editable","surface":"document","title":"b.txt","buffer":"b.txt"},
			{"id":"view-2","kind":"editable","surface":"document","title":"c.txt","buffer":"c.txt"}
		],
		"layout":{"active_pane":"pane-0","focus":"view-0",
			"root":{"kind":"split","orientation":"vertical","ratio":0.4,"children":[
				{"kind":"pane","id":"pane-0","view":"view-0","scroll":{"x":0,"y":1},
					"history":["view-0","view-2"],"history_index":1},
				{"kind":"pane","id":"pane-2","view":"view-2"}
			]},
			"tabs":[
				{"id":"tab-0","view":"view-1","active_pane":"pane-1","focus":"view-1",
					"root":{"kind":"pane","id":"pane-1","view":"view-1"}},
				{"id":"tab-1","view":"view-0","active_pane":"pane-0","focus":"view-0",
					"root":{"kind":"split","orientation":"vertical","ratio":0.4,"children":[
						{"kind":"pane","id":"pane-0","view":"view-0","scroll":{"x":0,"y":1},
							"history":["view-0","view-2"],"history_index":1},
						{"kind":"pane","id":"pane-2","view":"view-2"}
					]}},
				{"id":"tab-2","view":"view-2","active_pane":"pane-3","focus":"view-2",
					"root":{"kind":"pane","id":"pane-3","view":"view-2"}}
			],
			"active_tab":"tab-1","active_tab_index":1,"tab_bar_hidden":false}
	}`
	svc, _ := newRestoreAuditService(t, work, "command", "ctx-multi-tab-migrate", "", nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("legacy multi-tab restore failed: %v", err)
	}
	assertSingleImplicitArea(t, svc, "legacy multi-tab restore")
	if svc.vm.activePane != "pane-0" || svc.vm.focus != "view-0" ||
		len(svc.vm.byID) != 3 || len(svc.core.Buffers) != 3 {
		t.Fatalf("migrated active state mismatch pane=%q focus=%q views=%d buffers=%d",
			svc.vm.activePane, svc.vm.focus, len(svc.vm.byID), len(svc.core.Buffers))
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 || panes[0].ID != "pane-0" || panes[0].View != "view-0" ||
		panes[0].ScrollY != 0 || len(panes[0].History) != 2 ||
		panes[0].HistoryIndex != 1 || panes[1].ID != "pane-2" || panes[1].View != "view-2" {
		t.Fatalf("migrated active split layout mismatch: %+v", panes)
	}
	// Other tab's views stay live/detached and reachable through the MRU ring.
	ring := svc.vm.ringSnapshot()
	found := map[string]bool{}
	for _, id := range ring {
		found[id] = true
	}
	for _, id := range []string{"view-0", "view-1", "view-2"} {
		if !found[id] || svc.vm.byID[id] == nil {
			t.Fatalf("legacy multi-tab migration lost view %s: ring=%v views=%d", id, ring, len(svc.vm.byID))
		}
	}
	if svc.vm.byID["view-1"] == nil || svc.vm.paneContaining("view-1") != nil {
		t.Fatalf("view-1 should remain live detached: rec=%v pane=%v",
			svc.vm.byID["view-1"] != nil, svc.vm.paneContaining("view-1"))
	}

	// Resave is canonical single implicit tab at index 0 with no bar.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatal(err)
	}
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Layout.Tabs) != 1 || saved.Layout.Tabs[0].ID != implicitTabID ||
		saved.Layout.ActiveTab != implicitTabID || saved.Layout.ActiveTabIndex == nil ||
		*saved.Layout.ActiveTabIndex != 0 || !saved.Layout.TabBarHidden ||
		saved.Layout.Root == nil || saved.Layout.Root.Kind != "split" ||
		len(saved.Views) != 3 || len(saved.Buffers) != 3 {
		t.Fatalf("resaved single-area layout mismatch: %+v views=%d buffers=%d",
			saved.Layout, len(saved.Views), len(saved.Buffers))
	}
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-multi-tab-migrate", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("single-area restore reload failed: %v", err)
	}
	assertSingleImplicitArea(t, restored, "roundtrip")
	if restored.vm.focus != "view-0" || len(restored.vm.allPanes()) != 2 ||
		len(restored.vm.byID) != 3 || len(restored.core.Buffers) != 3 {
		t.Fatalf("roundtrip state mismatch focus=%q panes=%d views=%d buffers=%d",
			restored.vm.focus, len(restored.vm.allPanes()), len(restored.vm.byID), len(restored.core.Buffers))
	}

	// Invalid extra tab metadata is salvaged/normalized safely: out-of-range
	// active_tab_index still loads a single tab; duplicate pane IDs across
	// tabs remain structurally fatal.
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
	assertSingleImplicitArea(t, restored, "salvage active index")
	if restored.vm.focus != "view-0" {
		t.Fatalf("salvage active index changed focus=%q", restored.vm.focus)
	}
	legacyWithDup := strings.Replace(raw,
		`{"id":"tab-2","view":"view-2","active_pane":"pane-3","focus":"view-2",
					"root":{"kind":"pane","id":"pane-3","view":"view-2"}}`,
		`{"id":"tab-2","view":"view-2","active_pane":"pane-0","focus":"view-2",
					"root":{"kind":"pane","id":"pane-0","view":"view-2"}}`, 1)
	if legacyWithDup == raw {
		t.Fatal("test raw replacement did not apply")
	}
	dupSvc, _ := newRestoreAuditService(t, work, "command", "ctx-multi-tab-migrate", "", nil)
	if err := dupSvc.loadRestoreBytes([]byte(legacyWithDup)); err == nil ||
		!strings.Contains(err.Error(), "duplicate restore pane id") {
		t.Fatalf("duplicate pane id restore accepted or wrong error: %v", err)
	}
}

func TestLegacyBlankZeroTabAndSingleBlankAreaRestore(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	legacyZero := `{
		"schema":"trich-restore","version":1,"context_id":"ctx-blank-legacy",
		"layout":{"active_pane":"pane-0","focus":"",
			"root":{"kind":"pane","id":"pane-0"}}
	}`
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-blank-legacy", "", nil)
	if err := svc.loadRestoreBytes([]byte(legacyZero)); err != nil {
		t.Fatalf("legacy 0-tab restore failed: %v", err)
	}
	assertSingleImplicitArea(t, svc, "legacy blank")
	if len(svc.core.Buffers) != 0 || len(svc.vm.views) != 0 ||
		svc.vm.focus != "" || svc.vm.activePaneState() == nil ||
		svc.vm.activePaneState().View != "" {
		t.Fatalf("legacy blank synthesized fallback state: buffers=%d views=%d focus=%q",
			len(svc.core.Buffers), len(svc.vm.views), svc.vm.focus)
	}
	layout, _, _ := svc.vm.buildLayout(svc.core)
	if len(layout.Tabs) != 1 || layout.ActiveTab != implicitTabID ||
		layout.ActiveTabIndex == nil || *layout.ActiveTabIndex != 0 ||
		!layout.TabBarHidden || layout.Root == nil ||
		layout.Root.Rect.Y != 0 || layout.Root.Rect.Rows != 23 {
		t.Fatalf("legacy blank layout mismatch: %+v root=%+v", layout, layout.Root)
	}
	// Resave canonical single blank implicit tab and reload safely.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatal(err)
	}
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Layout.Tabs) != 1 || saved.Layout.Tabs[0].ID != implicitTabID ||
		saved.Layout.ActiveTab != implicitTabID || saved.Layout.ActiveTabIndex == nil ||
		*saved.Layout.ActiveTabIndex != 0 || !saved.Layout.TabBarHidden ||
		len(saved.Buffers) != 0 || len(saved.Views) != 0 {
		t.Fatalf("saved blank single-area mismatch: %+v buffers=%d views=%d",
			saved.Layout, len(saved.Buffers), len(saved.Views))
	}
	reloaded, _ := newRestoreAuditService(t, work, "command", "ctx-blank-legacy", "", nil)
	if err := reloaded.loadRestoreBytes(data); err != nil {
		t.Fatalf("blank single-area reload failed: %v", err)
	}
	assertSingleImplicitArea(t, reloaded, "blank reload")
	if len(reloaded.core.Buffers) != 0 || len(reloaded.vm.views) != 0 ||
		reloaded.vm.focus != "" || reloaded.vm.activePaneState().View != "" {
		t.Fatalf("blank reload synthesized fallback state: buffers=%d views=%d focus=%q",
			len(reloaded.core.Buffers), len(reloaded.vm.views), reloaded.vm.focus)
	}
	// First open fills the blank pane in the same implicit tab (no tab growth).
	r := restoreAuditReq(t, reloaded, ioc, map[string]any{"op": "open-file", "path": "a.txt"})
	if r["ok"] != true {
		t.Fatalf("open after blank restore failed: %v", r)
	}
	assertSingleImplicitArea(t, reloaded, "open after blank")
	if reloaded.vm.activePane != "pane-0" || reloaded.vm.focus == "" ||
		reloaded.vm.activePaneState().View != reloaded.vm.focus {
		t.Fatalf("open after blank placement mismatch active=%+v focus=%q",
			reloaded.vm.activePaneState(), reloaded.vm.focus)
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
