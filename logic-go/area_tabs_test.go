package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyRestoreSinglePaneTabsMigrateToSingleAreaRoot(t *testing.T) {
	work := t.TempDir()
	for name, text := range map[string]string{"a.txt": "alpha\n" + strings.Repeat("line\n", 40), "b.txt": "beta\n"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0666); err != nil {
			t.Fatal(err)
		}
	}
	raw := `{
		"schema":"trich-restore","version":1,"context_id":"ctx-legacy-tabs","seq":4,
		"size":{"cols":80,"rows":24},
		"buffers":[
			{"name":"a.txt","point":0,"modified":false,"text":"alpha\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\nline\\n"},
			{"name":"b.txt","point":0,"modified":false,"text":"beta\n"}
		],
		"views":[
			{"id":"view-0","kind":"editable","surface":"document","title":"a.txt","buffer":"a.txt"},
			{"id":"view-1","kind":"editable","surface":"document","title":"b.txt","buffer":"b.txt"}
		],
		"layout":{"active_pane":"pane-0","focus":"view-0",
			"root":{"kind":"pane","id":"pane-0",
				"tabs":[
					{"view":"view-0","title":"a.txt","kind":"editable"},
					{"view":"view-1","title":"b.txt","kind":"editable"},
					{"view":"view-0","title":"a.txt","kind":"editable"}
				],
				"active_tab":"view-0","active_tab_index":2,
				"scroll":{"x":0,"y":2},"history":["view-0","view-1","view-0"],"history_index":2}}
	}`
	svc, _ := newRestoreAuditService(t, work, "command", "ctx-legacy-tabs", "", nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("legacy single-pane tabs restore failed: %v", err)
	}
	assertSingleImplicitArea(t, svc, "legacy single-pane tabs")
	if svc.vm.activePane != "pane-0" || svc.vm.focus != "view-0" {
		t.Fatalf("migrated active pane/focus = %q/%q", svc.vm.activePane, svc.vm.focus)
	}
	pane := svc.vm.activePaneState()
	if pane == nil || pane.View != "view-0" || pane.ScrollY != 2 ||
		len(pane.History) != 3 || pane.HistoryIndex != 2 {
		t.Fatalf("migrated active pane state mismatch: %+v", pane)
	}
	// Extra legacy tab occurrences remain live as detached view records in the
	// shared ring (no buffer/view loss) and no multi-tab layout exists.
	if len(svc.vm.byID) != 2 || len(svc.core.Buffers) != 2 ||
		svc.vm.byID["view-1"] == nil || svc.vm.paneContaining("view-1") != nil {
		t.Fatalf("legacy extra tab views mismatch views=%d buffers=%d view-1=%v pane=%v",
			len(svc.vm.byID), len(svc.core.Buffers), svc.vm.byID["view-1"] != nil,
			svc.vm.paneContaining("view-1"))
	}
	ring := svc.vm.ringSnapshot()
	if len(ring) != 2 || ring[0] != "view-0" || ring[1] != "view-1" {
		t.Fatalf("migrated ring mismatch: %v want [view-0 view-1]", ring)
	}

	// Resave in canonical single implicit area schema and round-trip.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatal(err)
	}
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Layout.Tabs) != 1 || saved.Layout.ActiveTabIndex == nil ||
		*saved.Layout.ActiveTabIndex != 0 || saved.Layout.ActiveTab != implicitTabID ||
		!saved.Layout.TabBarHidden {
		t.Fatalf("resaved single-area tabs mismatch: %+v", saved.Layout)
	}
	for i, tab := range saved.Layout.Tabs {
		if tab.Root == nil || tab.Root.View != "view-0" ||
			tab.Root.Tabs != nil || tab.Root.ActiveTab != "" {
			t.Fatalf("resaved tab %d mismatch: %+v", i, tab)
		}
	}
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-legacy-tabs", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("single-area restore reload failed: %v", err)
	}
	assertSingleImplicitArea(t, restored, "legacy roundtrip")
	if restored.vm.focus != "view-0" || len(restored.vm.byID) != 2 ||
		restored.vm.paneContaining("view-1") != nil {
		t.Fatalf("restored single-area mismatch focus=%q views=%d extraPane=%v",
			restored.vm.focus, len(restored.vm.byID), restored.vm.paneContaining("view-1"))
	}
}

func TestLegacyRestoreSplitPerPaneTabsMigrateToSingleRoot(t *testing.T) {
	work := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	raw := `{
		"schema":"trich-restore","version":1,"context_id":"ctx-legacy-split-tabs","seq":2,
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
		"layout":{"active_pane":"pane-1","focus":"view-1",
			"root":{"kind":"split","orientation":"vertical","ratio":0.4,"children":[
				{"kind":"pane","id":"pane-0",
					"tabs":[{"view":"view-0"},{"view":"view-1"}],
					"active_tab":"view-0","history":["view-0"],"history_index":0},
				{"kind":"pane","id":"pane-1",
					"tabs":[{"view":"view-1"},{"view":"view-2"}],
					"active_tab":"view-1","history":["view-1"],"history_index":0}
			]}}
	}`
	svc, _ := newRestoreAuditService(t, work, "command", "ctx-legacy-split-tabs", "", nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("legacy split per-pane tabs restore failed: %v", err)
	}
	assertSingleImplicitArea(t, svc, "legacy split")
	primary := svc.vm.allPanes()
	if len(primary) != 2 || primary[0].ID != "pane-0" || primary[0].View != "view-0" ||
		primary[1].ID != "pane-1" || primary[1].View != "view-1" {
		t.Fatalf("migrated split layout mismatch: %+v", primary)
	}
	if svc.vm.root.Orientation != "vertical" || svc.vm.root.Ratio != 0.4 {
		t.Fatalf("migrated ratio/orientation mismatch: %+v", svc.vm.root)
	}
	// Extra legacy per-pane tab occurrences (view-1 in pane-0, view-2 in pane-1)
	// remain live/detached in views/ring without pane/tab metadata loss.
	if svc.vm.activePane != "pane-1" || svc.vm.focus != "view-1" ||
		len(svc.vm.byID) != 3 || len(svc.core.Buffers) != 3 ||
		svc.vm.paneContaining("view-2") != nil {
		t.Fatalf("migrated split state mismatch active=%q focus=%q views=%d buffers=%d cPane=%v",
			svc.vm.activePane, svc.vm.focus, len(svc.vm.byID), len(svc.core.Buffers),
			svc.vm.paneContaining("view-2"))
	}
	ring := svc.vm.ringSnapshot()
	found := map[string]bool{}
	for _, id := range ring {
		found[id] = true
	}
	for _, id := range []string{"view-0", "view-1", "view-2"} {
		if !found[id] {
			t.Fatalf("migrated split ring lost %s: %v", id, ring)
		}
	}
	// Resave/reload preserves active split layout and all views.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatal(err)
	}
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-legacy-split-tabs", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("split single-area reload failed: %v", err)
	}
	assertSingleImplicitArea(t, restored, "legacy split roundtrip")
	if len(restored.vm.allPanes()) != 2 || len(restored.vm.byID) != 3 ||
		restored.vm.activePane != "pane-1" || restored.vm.focus != "view-1" {
		t.Fatalf("restored split single-area mismatch panes=%d views=%d active=%q focus=%q",
			len(restored.vm.allPanes()), len(restored.vm.byID),
			restored.vm.activePane, restored.vm.focus)
	}
}
