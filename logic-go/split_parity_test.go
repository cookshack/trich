package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSplitTestFiles(t *testing.T, work string, names ...string) {
	t.Helper()
	for _, name := range names {
		lines := make([]string, 40)
		for i := range lines {
			lines[i] = name + " line " + strings.Repeat("x", i%5)
		}
		if err := os.WriteFile(filepath.Join(work, name), []byte(strings.Join(lines, "\n")+"\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
}

func splitReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, fields map[string]any) map[string]any {
	t.Helper()
	req := map[string]any{"v": 1, "id": "req"}
	for k, v := range fields {
		req[k] = v
	}
	return restoreAuditReq(t, svc, ioc, req)
}

func TestSplitDuplicationTargetingAndSurfacePublication(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeSplitTestFiles(t, work, "alpha.txt", "beta.txt", "gamma.txt")
	svc, ioc := newRevealTestService(t, work)

	r := splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "alpha.txt"})
	if r["ok"] != true {
		t.Fatalf("open alpha failed: %v", r)
	}
	aID := r["view_id"].(string)
	r = splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "beta.txt"})
	if r["ok"] != true {
		t.Fatalf("open beta failed: %v", r)
	}
	bID := r["view_id"].(string)
	r = splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "gamma.txt"})
	if r["ok"] != true {
		t.Fatalf("open gamma failed: %v", r)
	}
	cID := r["view_id"].(string)
	if len(svc.vm.tabs) != 3 {
		t.Fatalf("expected 3 area tabs, got %d", len(svc.vm.tabs))
	}
	alphaTab, betaTab, gammaTab := svc.vm.tabs[0], svc.vm.tabs[1], svc.vm.tabs[2]

	// Split alpha into the active gamma tab: source pane (gamma) is untouched,
	// new pane duplicates alpha, and other tabs' layouts are unchanged.
	r = splitReq(t, svc, ioc, map[string]any{
		"op": "pane", "action": "split", "orientation": "vertical", "view": aID,
	})
	if r["ok"] != true || r["pane"] != "pane-3" || r["focus"] != aID {
		t.Fatalf("split alpha failed: %v", r)
	}
	gammaPanes := walkPanes(gammaTab.Root)
	if len(gammaPanes) != 2 || gammaPanes[0].ID != "pane-2" ||
		gammaPanes[0].View != cID || gammaPanes[1].ID != "pane-3" ||
		gammaPanes[1].View != aID {
		t.Fatalf("gamma tab split layout mismatch: %+v", gammaPanes)
	}
	if svc.vm.focus != aID || svc.vm.activePane != "pane-3" {
		t.Fatalf("split focus/activePane mismatch focus=%q active=%q", svc.vm.focus, svc.vm.activePane)
	}
	if len(walkPanes(alphaTab.Root)) != 1 || walkPanes(alphaTab.Root)[0].View != aID ||
		len(walkPanes(betaTab.Root)) != 1 || walkPanes(betaTab.Root)[0].View != bID {
		t.Fatalf("split mutated other area tabs")
	}

	// Focus the source pane (gamma) while duplicate alpha stays active in
	// pane-3. Scrolling alpha targets pane-3; surface publication reports it.
	if r = splitReq(t, svc, ioc, map[string]any{"op": "pane", "action": "focus", "pane": "pane-2"}); r["ok"] != true {
		t.Fatalf("focus pane-2 failed: %v", r)
	}
	r = splitReq(t, svc, ioc, map[string]any{"op": "view-scroll", "view": aID, "y": 7})
	if r["ok"] != true || r["pane"] != "pane-3" ||
		r["scroll"].(map[string]any)["y"] != float64(7) {
		t.Fatalf("duplicate view-scroll response mismatch: %v", r)
	}
	if gammaPanes[0].ScrollY != 0 || gammaPanes[1].ScrollY != 7 {
		t.Fatalf("duplicate view-scroll landed in wrong pane: src=%d dst=%d",
			gammaPanes[0].ScrollY, gammaPanes[1].ScrollY)
	}
	view := svc.buildServiceViewMode(false)
	var surf *SurfaceView
	for i := range view.Views {
		if view.Views[i].ID == aID {
			surf = &view.Views[i]
			break
		}
	}
	if surf == nil || surf.Scroll.Y != 7 || surf.Viewport.FirstLine != 7 {
		t.Fatalf("non-windowed surface did not publish showing pane scroll: %+v", surf)
	}
	view = svc.buildServiceViewMode(true)
	for i := range view.Views {
		if view.Views[i].ID == aID {
			surf = &view.Views[i]
			break
		}
	}
	if surf == nil || surf.Scroll.Y != 7 || surf.Viewport.FirstLine != 7 || surf.Window == nil {
		t.Fatalf("windowed surface did not publish showing pane scroll/window: %+v", surf)
	}

	// Focus by view selects the pane actively showing alpha (pane-3).
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "view": aID})
	if r["ok"] != true || r["pane"] != "pane-3" || r["focus"] != aID ||
		svc.vm.activePane != "pane-3" || svc.vm.focus != aID {
		t.Fatalf("focus duplicate view mismatch: %v active=%q focus=%q",
			r, svc.vm.activePane, svc.vm.focus)
	}

	// Explicit pane+view targeting replaces that pane's view in place.
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "pane": "pane-2", "view": aID})
	if r["ok"] != true || r["pane"] != "pane-2" || r["focus"] != aID ||
		gammaPanes[0].View != aID || svc.vm.activePane != "pane-2" {
		t.Fatalf("explicit pane+view focus mismatch: %v panes=%+v", r, gammaPanes)
	}
	// Explicit pane+view with a missing view is a structured error and does
	// not mutate.
	seq := svc.seq
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "pane": "pane-0", "view": "view-999"})
	if r["ok"] != false || r["code"] != "view_not_found" || svc.seq != seq {
		t.Fatalf("explicit pane+missing view mismatch: %v seq=%d", r, svc.seq)
	}

	// History is per pane/tab: pane-2 back/forward changes only pane-2.
	if r = splitReq(t, svc, ioc, map[string]any{"op": "history", "action": "back", "pane": "pane-2"}); r["ok"] != true {
		t.Fatalf("pane-2 history back failed: %v", r)
	}
	if gammaPanes[0].View != cID || gammaPanes[1].View != aID || svc.vm.activePane != "pane-2" {
		t.Fatalf("history back targeted wrong pane/state: panes=%+v active=%q",
			gammaPanes, svc.vm.activePane)
	}
	r = splitReq(t, svc, ioc, map[string]any{"op": "history", "action": "forward", "pane": "pane-2"})
	if r["ok"] != true || gammaPanes[0].View != aID || gammaPanes[1].View != aID {
		t.Fatalf("pane-2 history forward mismatch: %v panes=%+v", r, gammaPanes)
	}

	// Tab select operates on area tabs; selecting a view switches to its tab.
	if r = splitReq(t, svc, ioc, map[string]any{"op": "tab", "action": "select", "view": bID}); r["ok"] != true {
		t.Fatalf("tab select beta failed: %v", r)
	}
	if svc.vm.activeTab != 1 || svc.vm.focus != bID || svc.vm.activePane != "pane-1" {
		t.Fatalf("tab select beta targeted wrong area tab: active=%d focus=%q pane=%q",
			svc.vm.activeTab, svc.vm.focus, svc.vm.activePane)
	}
	if r = splitReq(t, svc, ioc, map[string]any{"op": "tab", "action": "select", "view": aID}); r["ok"] != true {
		t.Fatalf("tab select alpha failed: %v", r)
	}
	if svc.vm.activeTab != 0 {
		t.Fatalf("tab select alpha active=%d, want tab 0", svc.vm.activeTab)
	}
	// Selecting the split tab returns to its active pane/view.
	if r = splitReq(t, svc, ioc, map[string]any{"op": "tab", "action": "select", "tab_index": 2}); r["ok"] != true {
		t.Fatalf("tab select index 2 failed: %v", r)
	}
	if svc.vm.activeTab != 2 || svc.vm.focus != aID || svc.vm.activePane != "pane-2" {
		t.Fatalf("tab select split area mismatch active=%d focus=%q pane=%q",
			svc.vm.activeTab, svc.vm.focus, svc.vm.activePane)
	}
}

func TestAreaTabLayoutsRestoreAndPaneCloseFocus(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeSplitTestFiles(t, work, "alpha.txt", "beta.txt", "gamma.txt")
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-split-dup-restore", restorePath, nil)

	r := splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "alpha.txt"})
	if r["ok"] != true {
		t.Fatalf("open alpha failed: %v", r)
	}
	aID := r["view_id"].(string)
	r = splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "beta.txt"})
	if r["ok"] != true {
		t.Fatalf("open beta failed: %v", r)
	}
	bID := r["view_id"].(string)
	r = splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "gamma.txt"})
	if r["ok"] != true {
		t.Fatalf("open gamma failed: %v", r)
	}
	cID := r["view_id"].(string)
	r = splitReq(t, svc, ioc, map[string]any{
		"op": "pane", "action": "split", "orientation": "vertical", "view": aID,
	})
	if r["ok"] != true || r["pane"] != "pane-3" {
		t.Fatalf("split alpha failed: %v", r)
	}
	if r = splitReq(t, svc, ioc, map[string]any{"op": "view-scroll", "view": aID, "y": 5}); r["ok"] != true {
		t.Fatalf("scroll alpha failed: %v", r)
	}
	// Close background beta area tab by view; its view record stays detached.
	seq := svc.seq
	r = splitReq(t, svc, ioc, map[string]any{"op": "tab", "action": "close", "view": bID})
	if r["ok"] != true || r["changed"] != true || svc.seq != seq+1 {
		t.Fatalf("close beta area tab failed: %v seq=%d", r, svc.seq)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.byID[bID] == nil {
		t.Fatalf("close beta tab state tabs=%d view=%v", len(svc.vm.tabs), svc.vm.byID[bID])
	}
	// Closing a non-last tab with mismatched explicit view/tab_index errors.
	seq = svc.seq
	r = splitReq(t, svc, ioc, map[string]any{
		"op": "tab", "action": "close", "view": cID, "tab_index": 0,
	})
	if r["ok"] != false || r["code"] != "invalid_request" || svc.seq != seq {
		t.Fatalf("mismatched close target error = %v seq=%d", r, svc.seq)
	}

	// Save/restore round-trips area tabs with independent split layouts.
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-split-dup-restore", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore area-tab split layout failed: %v", err)
	}
	if len(restored.vm.tabs) != 2 || restored.vm.activeTab != 1 ||
		restored.vm.activePane != "pane-3" || restored.vm.focus != aID {
		t.Fatalf("restored area tabs mismatch tabs=%d active=%d pane=%q focus=%q",
			len(restored.vm.tabs), restored.vm.activeTab, restored.vm.activePane, restored.vm.focus)
	}
	rp0 := restored.vm.tabs[0]
	rp1 := restored.vm.tabs[1]
	if len(walkPanes(rp0.Root)) != 1 || walkPanes(rp0.Root)[0].View != aID {
		t.Fatalf("restored alpha tab mismatch: %+v", rp0)
	}
	rPanes := walkPanes(rp1.Root)
	if len(rPanes) != 2 || rPanes[0].View != cID || rPanes[1].View != aID ||
		rPanes[1].ScrollY != 5 || rPanes[1].ID != "pane-3" {
		t.Fatalf("restored split tab mismatch: %+v panes=%+v", rp1, rPanes)
	}
	if len(restored.vm.byID) != 3 || len(restored.core.Buffers) != 3 {
		t.Fatalf("restore duplicated views/buffers: views=%d buffers=%d",
			len(restored.vm.byID), len(restored.core.Buffers))
	}
	// Restored views resolve to the showing pane and close the active pane via
	// duplicate view, focusing the surviving sibling view.
	r = splitReq(t, restored, rio, map[string]any{"op": "pane", "action": "close", "view": aID})
	if r["ok"] != true || r["closed_pane"] != "pane-3" || r["pane"] != "pane-2" ||
		r["focus"] != cID {
		t.Fatalf("restored duplicate view pane close mismatch: %v", r)
	}
	if restored.vm.byID[bID] == nil {
		t.Fatalf("closed beta view should remain detached/live")
	}
}

func TestPaneSplitSourceAndSiblingFocus(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeSplitTestFiles(t, work, "alpha.txt", "beta.txt")
	svc, ioc := newRevealTestService(t, work)

	r := splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "alpha.txt"})
	if r["ok"] != true {
		t.Fatalf("open alpha failed: %v", r)
	}
	aID := r["view_id"].(string)
	r = splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "beta.txt"})
	if r["ok"] != true {
		t.Fatalf("open beta failed: %v", r)
	}
	bID := r["view_id"].(string)
	// Select alpha's area tab and split beta into it: pane-0 keeps alpha,
	// pane-1 shows beta and becomes active; source pane stays untouched.
	if r = splitReq(t, svc, ioc, map[string]any{"op": "tab", "action": "select", "tab_index": 0}); r["ok"] != true {
		t.Fatalf("select alpha tab failed: %v", r)
	}
	r = splitReq(t, svc, ioc, map[string]any{
		"op": "pane", "action": "split", "orientation": "vertical", "view": bID,
	})
	if r["ok"] != true {
		t.Fatalf("split failed: %v", r)
	}
	if r = splitReq(t, svc, ioc, map[string]any{"op": "pane", "action": "close", "view": bID}); r["ok"] != true {
		t.Fatalf("close active pane failed: %v", r)
	}
	p0 := svc.vm.findPane("pane-0")
	if p0 == nil || p0.View != aID || svc.vm.focus != aID {
		t.Fatalf("after close duplicate view state mismatch: p0=%+v focus=%q", p0, svc.vm.focus)
	}
	if len(svc.core.Buffers) != 2 || len(svc.vm.views) != 2 {
		t.Fatalf("pane close dropped views/buffers: views=%d buffers=%d",
			len(svc.vm.views), len(svc.core.Buffers))
	}
}
