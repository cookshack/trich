package logic

import (
	"testing"
)

func shellFollowMaxScroll(svc *contextService, rec *serviceViewRec, p *paneState) int {
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	if p == nil || viewports[p.ID] == nil {
		return 0
	}
	vp := viewports[p.ID]
	lines := svc.vm.viewLineCountForCols(svc.core, rec, vp.Cols)
	rows := svc.vm.effectiveTableRowsForPane(p.ID, rec, vp.Rows)
	max := lines - rows
	if max < 0 {
		max = 0
	}
	return max
}

func TestShellOutputFollowsBottomWhenAtEnd(t *testing.T) {
	t.Parallel()
	svc, ioc := newShellTestService(t, t.TempDir(), "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `i=0; while [ $i -lt 70 ]; do i=$((i+1)); echo line-$i; sleep 0.01; done`,
	})
	rec := shellOutputView(t, svc, viewID)
	p := svc.vm.paneForView(viewID)
	if p == nil {
		t.Fatal("shell output pane missing")
	}
	// While the initial view is at the end, streamed output follows the tail.
	pumpShellEvents(t, svc, func() bool { return rec.Output.lineCount() >= 25 })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-1", "op": "view"})
	max := shellFollowMaxScroll(svc, rec, p)
	if !p.codeFollowInit || !p.codeFollowBottom || p.ScrollY != max || max < 1 {
		t.Fatalf("initial shell output did not follow bottom: y=%d max=%d init=%v pin=%v lines=%d",
			p.ScrollY, max, p.codeFollowInit, p.codeFollowBottom, rec.Output.lineCount())
	}
	// Scrolling up unpins; later output must not yank the scroll back down.
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "scroll-up", "op": "view-scroll", "pane": p.ID, "y": 0,
	})
	if r["ok"] != true || p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("scroll up did not unpin: %v y=%d pin=%v", r, p.ScrollY, p.codeFollowBottom)
	}
	linesAtUnpin := rec.Output.lineCount()
	pumpShellEvents(t, svc, func() bool { return rec.Output.lineCount() >= linesAtUnpin+8 })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-2", "op": "view"})
	if p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("unpinned output moved scroll: y=%d pin=%v", p.ScrollY, p.codeFollowBottom)
	}
	// Returning to the end re-pins and follows subsequent output.
	r = shellReq(t, svc, ioc, map[string]any{
		"id": "scroll-bottom", "op": "view-scroll", "pane": p.ID, "dy": 100000,
	})
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-3", "op": "view"})
	max = shellFollowMaxScroll(svc, rec, p)
	if r["ok"] != true || p.ScrollY != max || !p.codeFollowBottom {
		t.Fatalf("scroll bottom did not repin: %v y=%d max=%d pin=%v",
			r, p.ScrollY, max, p.codeFollowBottom)
	}
	linesAtPin := rec.Output.lineCount()
	pumpShellEvents(t, svc, func() bool { return rec.Output.lineCount() >= linesAtPin+6 })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-4", "op": "view"})
	newMax := shellFollowMaxScroll(svc, rec, p)
	if newMax <= max || p.ScrollY != newMax || !p.codeFollowBottom {
		t.Fatalf("repinned output did not follow growth: y=%d max=%d oldmax=%d pin=%v",
			p.ScrollY, newMax, max, p.codeFollowBottom)
	}
	// Command completion keeps the tail pinned.
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-5", "op": "view"})
	doneMax := shellFollowMaxScroll(svc, rec, p)
	if p.ScrollY != doneMax || !p.codeFollowBottom {
		t.Fatalf("completed shell output lost bottom: y=%d max=%d pin=%v",
			p.ScrollY, doneMax, p.codeFollowBottom)
	}
}

func TestCompileOutputStaysAtTopUntilScrolledToEnd(t *testing.T) {
	t.Parallel()
	svc, ioc := newShellTestService(t, t.TempDir(), "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `i=0; while [ $i -lt 35 ]; do i=$((i+1)); echo c-$i; sleep 0.01; done`,
	})
	rec := shellOutputView(t, svc, viewID)
	p := svc.vm.paneForView(viewID)
	if p == nil {
		t.Fatal("compile output pane missing")
	}
	// Compile output intentionally starts at the top so the first lines stay
	// visible while more output streams in.
	pumpShellEvents(t, svc, func() bool { return rec.Output.lineCount() >= 30 })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-1", "op": "view"})
	max := shellFollowMaxScroll(svc, rec, p)
	if p.ScrollY != 0 || p.codeFollowBottom || max < 1 {
		t.Fatalf("compile output did not stay at top: y=%d max=%d pin=%v lines=%d",
			p.ScrollY, max, p.codeFollowBottom, rec.Output.lineCount())
	}
	// Scrolling to the end explicitly pins and follows subsequent output.
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "scroll-end", "op": "view-scroll", "pane": p.ID, "dy": 100000,
	})
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-2", "op": "view"})
	max = shellFollowMaxScroll(svc, rec, p)
	if r["ok"] != true || p.ScrollY != max || !p.codeFollowBottom {
		t.Fatalf("compile scroll end did not pin: %v y=%d max=%d pin=%v",
			r, p.ScrollY, max, p.codeFollowBottom)
	}
	linesAtPin := rec.Output.lineCount()
	pumpShellEvents(t, svc, func() bool { return rec.Output.lineCount() >= linesAtPin+5 })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-3", "op": "view"})
	newMax := shellFollowMaxScroll(svc, rec, p)
	if newMax <= max || p.ScrollY != newMax || !p.codeFollowBottom {
		t.Fatalf("pinned compile output did not follow: y=%d max=%d old=%d pin=%v",
			p.ScrollY, newMax, max, p.codeFollowBottom)
	}
	// Rerun resets to the top/unpinned state so the new run's first lines show.
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	r = shellReq(t, svc, ioc, map[string]any{
		"id": "rerun", "op": "shell-run", "action": "rerun", "view": viewID,
	})
	if r["ok"] != true || p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("compile rerun did not reset top: %v y=%d pin=%v",
			r, p.ScrollY, p.codeFollowBottom)
	}
	pumpShellEvents(t, svc, func() bool { return rec.Output.lineCount() >= 30 })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-4", "op": "view"})
	if p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("rerun compile output moved off top: y=%d pin=%v lines=%d",
			p.ScrollY, p.codeFollowBottom, rec.Output.lineCount())
	}
}
