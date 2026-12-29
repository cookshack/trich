package logic

import (
	"strings"
	"testing"
)

func TestViewInsetShrinksCodeViewportAndFollowsBottom(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, rec, p := newCodeScrollFollowTestService(t, work)
	emitCodeScrollText(svc, strings.Repeat("line\n", 30))
	_ = svc.buildServiceViewModeFor(true, false)
	if !p.codeFollowBottom {
		t.Fatal("expected initial Code pane to follow bottom")
	}
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil {
		t.Fatal("missing pane viewport")
	}
	lines := svc.vm.viewLineCountForCols(svc.core, rec, vp.Cols)
	rawRows := paneTableRowsFor(rec, vp.Rows)
	rawMax := lines - rawRows
	if rawMax < 0 {
		rawMax = 0
	}
	if p.ScrollY != rawMax {
		t.Fatalf("initial scroll=%d want raw max=%d", p.ScrollY, rawMax)
	}

	// Opening a two-row Code prompt makes the service scroll to the true end of
	// the shrunk transcript viewport so the newest message stays above it.
	svc.handleLine(`{"v":1,"id":"inset1","op":"view-inset","pane":"pane-0","rows":2}`)
	r := ioc.lastResponse(t)
	if r["ok"] != true || r["changed"] != true {
		t.Fatalf("view-inset failed: %v", r)
	}
	insetMax := lines - (rawRows - 2)
	if insetMax < 0 {
		insetMax = 0
	}
	if p.ScrollY != insetMax {
		t.Fatalf("inset scroll=%d want %d (raw max %d)", p.ScrollY, insetMax, rawMax)
	}
	if insetMax != rawMax+2 {
		t.Fatalf("expected inset to raise max scroll by 2: raw=%d inset=%d", rawMax, insetMax)
	}
	view := svc.buildServiceViewMode(true)
	node := codeScrollLayoutNode(view.Layout.Root, p.ID)
	if node == nil || node.Viewport == nil ||
		node.Viewport.BottomInset != 2 || node.Viewport.ContentRows != vp.ContentRows {
		t.Fatalf("viewport metadata did not retain raw geometry + inset: %+v", node)
	}
	if node.Scroll == nil || node.Scroll.Y != insetMax {
		t.Fatalf("layout scroll=%v want %d", node.Scroll, insetMax)
	}

	// Scrolled-up position is preserved when the inset grows further, then the
	// full viewport is restored when the prompt closes.
	svc.handleLine(`{"v":1,"id":"scroll0","op":"view-scroll","pane":"pane-0","y":0}`)
	if p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("view-scroll y=0 left scroll=%d follow=%v", p.ScrollY, p.codeFollowBottom)
	}
	svc.handleLine(`{"v":1,"id":"inset3","op":"view-inset","pane":"pane-0","rows":3}`)
	if p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("inset changed scrolled-up pane: scroll=%d follow=%v", p.ScrollY, p.codeFollowBottom)
	}
	svc.handleLine(`{"v":1,"id":"inset0","op":"view-inset","pane":"pane-0","rows":0}`)
	if p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("clearing inset moved scrolled-up pane: scroll=%d follow=%v", p.ScrollY, p.codeFollowBottom)
	}
	svc.handleLine(`{"v":1,"id":"inset2b","op":"view-inset","pane":"pane-0","rows":2}`)
	if p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("reopening inset changed scrolled-up pane: scroll=%d follow=%v", p.ScrollY, p.codeFollowBottom)
	}
	// Jump to the bottom, then verify clearing restores the full bottom.
	svc.handleLine(`{"v":1,"id":"scrollend","op":"view-scroll","pane":"pane-0","y":999999}`)
	if p.ScrollY != insetMax || !p.codeFollowBottom {
		t.Fatalf("scroll end=%d want %d follow=%v", p.ScrollY, insetMax, p.codeFollowBottom)
	}
	svc.handleLine(`{"v":1,"id":"inset0b","op":"view-inset","pane":"pane-0","rows":0}`)
	if p.ScrollY != rawMax || !p.codeFollowBottom {
		t.Fatalf("close prompt at bottom gave scroll=%d want %d follow=%v", p.ScrollY, rawMax, p.codeFollowBottom)
	}
}

func TestViewInsetValidationLeavesSeqAndGeometryUntouched(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, _, p := newCodeScrollFollowTestService(t, work)
	seq := svc.seq
	svc.handleLine(`{"v":1,"id":"bad","op":"view-inset","pane":"pane-0","rows":-1}`)
	r := ioc.lastResponse(t)
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("negative rows accepted: %v", r)
	}
	if svc.seq != seq || svc.vm.paneBottomInset(p.ID) != 0 {
		t.Fatalf("invalid inset mutated seq/geometry: seq=%d inset=%d", svc.seq, svc.vm.paneBottomInset(p.ID))
	}
	svc.handleLine(`{"v":1,"id":"badpane","op":"view-inset","pane":"pane-nope","rows":2}`)
	r = ioc.lastResponse(t)
	if r["ok"] != false || r["code"] != "pane_not_found" {
		t.Fatalf("unknown pane accepted: %v", r)
	}
	if svc.seq != seq || svc.vm.paneBottomInset(p.ID) != 0 {
		t.Fatalf("unknown pane mutated seq/geometry: seq=%d inset=%d", svc.seq, svc.vm.paneBottomInset(p.ID))
	}
}
