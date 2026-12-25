package logic

import (
	"encoding/json"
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
	assertSingleImplicitArea(t, svc, "opens replace current pane")
	if len(svc.vm.allPanes()) != 1 || svc.vm.activePaneState().View != cID ||
		svc.vm.byID[aID] == nil || svc.vm.byID[bID] == nil ||
		svc.vm.paneContaining(aID) != nil || svc.vm.paneContaining(bID) != nil {
		t.Fatalf("sequential opens should replace pane-0 keeping views live: active=%+v a=%v b=%v",
			svc.vm.activePaneState(), svc.vm.byID[aID] != nil, svc.vm.byID[bID] != nil)
	}

	// Split alpha into the active gamma pane: source pane (gamma) is untouched,
	// new pane duplicates alpha, no new tab/root.
	r = splitReq(t, svc, ioc, map[string]any{
		"op": "pane", "action": "split", "orientation": "vertical", "view": aID,
	})
	if r["ok"] != true || r["pane"] != "pane-1" || r["focus"] != aID {
		t.Fatalf("split alpha failed: %v", r)
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 || panes[0].ID != "pane-0" || panes[0].View != cID ||
		panes[1].ID != "pane-1" || panes[1].View != aID {
		t.Fatalf("split layout mismatch: %+v", panes)
	}
	if svc.vm.focus != aID || svc.vm.activePane != "pane-1" {
		t.Fatalf("split focus/activePane mismatch focus=%q active=%q", svc.vm.focus, svc.vm.activePane)
	}
	if svc.vm.root.Orientation != "vertical" || svc.vm.root.Ratio != splitDefaultRatio {
		t.Fatalf("split orientation/ratio mismatch: %+v", svc.vm.root)
	}
	assertSingleImplicitArea(t, svc, "split")

	// Focus the source pane (gamma) while duplicate alpha stays active in
	// pane-1. Scrolling alpha targets pane-1; surface publication reports it.
	if r = splitReq(t, svc, ioc, map[string]any{"op": "pane", "action": "focus", "pane": "pane-0"}); r["ok"] != true {
		t.Fatalf("focus pane-0 failed: %v", r)
	}
	r = splitReq(t, svc, ioc, map[string]any{"op": "view-scroll", "view": aID, "y": 7})
	if r["ok"] != true || r["pane"] != "pane-1" ||
		r["scroll"].(map[string]any)["y"] != float64(7) {
		t.Fatalf("duplicate view-scroll response mismatch: %v", r)
	}
	if panes[0].ScrollY != 0 || panes[1].ScrollY != 7 {
		t.Fatalf("duplicate view-scroll landed in wrong pane: src=%d dst=%d",
			panes[0].ScrollY, panes[1].ScrollY)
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

	// Focus by view selects the pane actively showing alpha (pane-1).
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "view": aID})
	if r["ok"] != true || r["pane"] != "pane-1" || r["focus"] != aID ||
		svc.vm.activePane != "pane-1" || svc.vm.focus != aID {
		t.Fatalf("focus duplicate view mismatch: %v active=%q focus=%q",
			r, svc.vm.activePane, svc.vm.focus)
	}

	// Explicit pane+view targeting replaces that pane's view in place.
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "pane": "pane-0", "view": aID})
	if r["ok"] != true || r["pane"] != "pane-0" || r["focus"] != aID ||
		panes[0].View != aID || svc.vm.activePane != "pane-0" {
		t.Fatalf("explicit pane+view focus mismatch: %v panes=%+v", r, panes)
	}
	// Explicit pane+view with a missing view is a structured error and does
	// not mutate.
	seq := svc.seq
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "pane": "pane-0", "view": "view-999"})
	if r["ok"] != false || r["code"] != "view_not_found" || svc.seq != seq {
		t.Fatalf("explicit pane+missing view mismatch: %v seq=%d", r, svc.seq)
	}

	// History is per pane: pane-0 back/forward changes only pane-0 (gamma->alpha->gamma->alpha).
	if r = splitReq(t, svc, ioc, map[string]any{"op": "history", "action": "back", "pane": "pane-0"}); r["ok"] != true {
		t.Fatalf("pane-0 history back failed: %v", r)
	}
	if panes[0].View != cID || panes[1].View != aID || svc.vm.activePane != "pane-0" {
		t.Fatalf("history back targeted wrong pane/state: panes=%+v active=%q",
			panes, svc.vm.activePane)
	}
	r = splitReq(t, svc, ioc, map[string]any{"op": "history", "action": "forward", "pane": "pane-0"})
	if r["ok"] != true || panes[0].View != aID || panes[1].View != aID {
		t.Fatalf("pane-0 history forward mismatch: %v panes=%+v", r, panes)
	}

	// Removed area-tab select is a structured unsupported no-op; switching to
	// detached beta uses focus/MRU placement into the active pane instead.
	seq = svc.seq
	r = splitReq(t, svc, ioc, map[string]any{"op": "tab", "action": "select", "view": bID})
	if r["ok"] != false || r["code"] != "unsupported" || r["reason"] != "tabs_removed" ||
		svc.seq != seq {
		t.Fatalf("removed tab select response=%v seq=%d", r, svc.seq)
	}
	assertSingleImplicitArea(t, svc, "tab select removed")
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "view": bID})
	if r["ok"] != true || r["focus"] != bID || r["pane"] != "pane-0" ||
		svc.vm.activePaneState().View != bID || svc.vm.paneContaining(aID) == nil {
		t.Fatalf("focus detached beta mismatch: %v active=%+v", r, svc.vm.activePaneState())
	}
	assertSingleImplicitArea(t, svc, "focus detached beta")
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
	if r["ok"] != true || r["pane"] != "pane-1" {
		t.Fatalf("split alpha failed: %v", r)
	}
	if r = splitReq(t, svc, ioc, map[string]any{"op": "view-scroll", "view": aID, "y": 5}); r["ok"] != true {
		t.Fatalf("scroll alpha failed: %v", r)
	}
	assertSingleImplicitArea(t, svc, "pre-restore")

	// Save/restore round-trips the single root split layout with per-pane
	// history/scroll and keeps detached beta live in views/ring.
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("restore JSON invalid: %v", err)
	}
	if len(saved.Layout.Tabs) != 1 || saved.Layout.ActiveTab != implicitTabID ||
		saved.Layout.ActiveTabIndex == nil || *saved.Layout.ActiveTabIndex != 0 ||
		!saved.Layout.TabBarHidden || saved.Layout.Root == nil ||
		saved.Layout.Root.Kind != "split" || len(saved.Views) != 3 {
		t.Fatalf("saved single-area split layout mismatch: %+v views=%d",
			saved.Layout, len(saved.Views))
	}
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-split-dup-restore", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore single-area split layout failed: %v", err)
	}
	assertSingleImplicitArea(t, restored, "restored")
	if restored.vm.activePane != "pane-1" || restored.vm.focus != aID {
		t.Fatalf("restored active pane/focus mismatch pane=%q focus=%q",
			restored.vm.activePane, restored.vm.focus)
	}
	rPanes := restored.vm.allPanes()
	if len(rPanes) != 2 || rPanes[0].View != cID || rPanes[1].View != aID ||
		rPanes[1].ScrollY != 5 || rPanes[1].ID != "pane-1" {
		t.Fatalf("restored split layout mismatch: %+v", rPanes)
	}
	if len(restored.vm.byID) != 3 || len(restored.core.Buffers) != 3 {
		t.Fatalf("restore lost detached/active views buffers: views=%d buffers=%d",
			len(restored.vm.byID), len(restored.core.Buffers))
	}
	if restored.vm.byID[bID] == nil || restored.vm.paneContaining(bID) != nil {
		t.Fatalf("restored detached beta mismatch: rec=%v pane=%v",
			restored.vm.byID[bID] != nil, restored.vm.paneContaining(bID))
	}
	// Closing the pane showing alpha collapses to sibling pane-0 gamma and
	// focuses gamma; all view records remain live.
	r = splitReq(t, restored, rio, map[string]any{"op": "pane", "action": "close", "view": aID})
	if r["ok"] != true || r["closed_pane"] != "pane-0" && r["closed_pane"] != "pane-1" ||
		r["focus"] != cID {
		t.Fatalf("restored split pane close mismatch: %v", r)
	}
	if len(restored.vm.allPanes()) != 1 || restored.vm.byID[bID] == nil ||
		restored.vm.byID[aID] == nil {
		t.Fatalf("pane close dropped views or left panes: panes=%d a=%v b=%v",
			len(restored.vm.allPanes()), restored.vm.byID[aID] != nil,
			restored.vm.byID[bID] != nil)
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
	// Return the active pane to alpha (replacing beta in place, no tab), then
	// split beta into a new pane: pane-0 keeps alpha, pane-1 shows beta and
	// becomes active; source pane stays untouched.
	r = splitReq(t, svc, ioc, map[string]any{"op": "focus", "view": aID})
	if r["ok"] != true || svc.vm.activePaneState().View != aID {
		t.Fatalf("focus alpha failed: %v active=%+v", r, svc.vm.activePaneState())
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
