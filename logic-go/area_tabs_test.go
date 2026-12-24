package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyRestoreSinglePaneTabsMigrateToAreaTabs(t *testing.T) {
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
	if len(svc.vm.tabs) != 3 || svc.vm.activeTab != 2 {
		t.Fatalf("migrated area tabs=%d active=%d, want 3/2", len(svc.vm.tabs), svc.vm.activeTab)
	}
	wantViews := []string{"view-0", "view-1", "view-0"}
	seenPane := map[string]bool{}
	for i, tab := range svc.vm.tabs {
		panes := walkPanes(tab.Root)
		if len(panes) != 1 || panes[0].View != wantViews[i] {
			t.Fatalf("migrated tab %d panes=%+v want view %s", i, panes, wantViews[i])
		}
		if seenPane[panes[0].ID] {
			t.Fatalf("migrated tab %d reused pane id %s", i, panes[0].ID)
		}
		seenPane[panes[0].ID] = true
		if i == 2 && panes[0].ID != "pane-0" {
			t.Fatalf("active legacy occurrence should keep pane-0, got %s", panes[0].ID)
		}
	}
	if svc.vm.activePane != "pane-0" || svc.vm.focus != "view-0" {
		t.Fatalf("migrated active pane/focus = %q/%q", svc.vm.activePane, svc.vm.focus)
	}
	pane := svc.vm.activePaneState()
	if pane == nil || pane.View != "view-0" || pane.ScrollY != 2 ||
		len(pane.History) != 3 || pane.HistoryIndex != 2 {
		t.Fatalf("migrated active pane state mismatch: %+v", pane)
	}
	// Resave in new area-tab schema and round-trip.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatal(err)
	}
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Layout.Tabs) != 3 || saved.Layout.ActiveTabIndex == nil ||
		*saved.Layout.ActiveTabIndex != 2 {
		t.Fatalf("resaved area tabs mismatch: %+v", saved.Layout)
	}
	for i, tab := range saved.Layout.Tabs {
		if tab.Root == nil || tab.Root.View != wantViews[i] {
			t.Fatalf("resaved tab %d mismatch: %+v", i, tab)
		}
		if tab.Root.Tabs != nil || tab.Root.ActiveTab != "" {
			t.Fatalf("resaved tab %d still carries per-pane tab fields", i)
		}
	}
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-legacy-tabs", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("new area-tab restore reload failed: %v", err)
	}
	if len(restored.vm.tabs) != 3 || restored.vm.activeTab != 2 ||
		restored.vm.focus != "view-0" {
		t.Fatalf("restored new area tabs=%d active=%d focus=%q",
			len(restored.vm.tabs), restored.vm.activeTab, restored.vm.focus)
	}
}

func TestLegacyRestoreSplitPerPaneTabsMigrateDeterministically(t *testing.T) {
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
	// Primary tab keeps the split layout with active pane views; extra tab
	// occurrences become single-pane area tabs in deterministic pane/tab order.
	if len(svc.vm.tabs) != 3 || svc.vm.activeTab != 0 {
		t.Fatalf("migrated split tabs=%d active=%d, want 3/0",
			len(svc.vm.tabs), svc.vm.activeTab)
	}
	primary := walkPanes(svc.vm.tabs[0].Root)
	if len(primary) != 2 || primary[0].ID != "pane-0" || primary[0].View != "view-0" ||
		primary[1].ID != "pane-1" || primary[1].View != "view-1" {
		t.Fatalf("primary migrated split layout mismatch: %+v", primary)
	}
	if svc.vm.tabs[0].Root.Orientation != "vertical" || svc.vm.tabs[0].Root.Ratio != 0.4 {
		t.Fatalf("primary migrated ratio/orientation mismatch: %+v", svc.vm.tabs[0].Root)
	}
	extra1 := walkPanes(svc.vm.tabs[1].Root)
	extra2 := walkPanes(svc.vm.tabs[2].Root)
	if len(extra1) != 1 || extra1[0].View != "view-1" ||
		len(extra2) != 1 || extra2[0].View != "view-2" {
		t.Fatalf("migrated extra tabs mismatch: %+v / %+v", extra1, extra2)
	}
	if svc.vm.activePane != "pane-1" || svc.vm.focus != "view-1" ||
		len(svc.vm.byID) != 3 || len(svc.core.Buffers) != 3 {
		t.Fatalf("migrated split state mismatch active=%q focus=%q views=%d buffers=%d",
			svc.vm.activePane, svc.vm.focus, len(svc.vm.byID), len(svc.core.Buffers))
	}
}
