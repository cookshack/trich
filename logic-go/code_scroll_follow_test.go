package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newCodeScrollFollowTestService(t *testing.T, work string) (*contextService, *revealCaptureIO, *serviceViewRec, *paneState) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_scroll","title":"Scroll follow","agent":"build"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-scroll-follow", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	svc.core.Cols = 40
	svc.core.Rows = 12
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_scroll")
	if rec == nil || rec.External == nil {
		t.Fatal("missing external Code view")
	}
	p := svc.vm.paneShowingView(rec.ID)
	if p == nil {
		t.Fatal("Code view is not in a pane")
	}
	return svc, ioc, rec, p
}

func codeScrollMax(svc *contextService, rec *serviceViewRec, p *paneState) int {
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil || vp.Rows < 1 {
		return 0
	}
	maxScroll := svc.vm.viewLineCountForCols(svc.core, rec, vp.Cols) -
		paneTableRowsFor(rec, vp.Rows)
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func codeScrollLayoutNode(n *layoutNodeView, paneID string) *layoutNodeView {
	if n == nil {
		return nil
	}
	if n.Kind == "pane" && n.ID == paneID {
		return n
	}
	for _, c := range n.Children {
		if got := codeScrollLayoutNode(c, paneID); got != nil {
			return got
		}
	}
	return nil
}

func buildCodeScrollView(t *testing.T, svc *contextService, rec *serviceViewRec, p *paneState) (int, int) {
	t.Helper()
	view := svc.buildServiceViewMode(true)
	node := codeScrollLayoutNode(view.Layout.Root, p.ID)
	if node == nil || node.Scroll == nil {
		t.Fatalf("missing layout pane %s/scroll in view", p.ID)
	}
	var surfaceScroll int = -1
	for i := range view.Views {
		if view.Views[i].ID == rec.ID {
			surfaceScroll = view.Views[i].Scroll.Y
			break
		}
	}
	if surfaceScroll < 0 {
		t.Fatalf("missing surface view %s", rec.ID)
	}
	if node.Scroll.Y != p.ScrollY || surfaceScroll != p.ScrollY {
		t.Fatalf("view scroll mismatch: layout=%d surface=%d pane=%d",
			node.Scroll.Y, surfaceScroll, p.ScrollY)
	}
	return p.ScrollY, codeScrollMax(svc, rec, p)
}

func TestCodeToggleDetailsKeepsScrolledUpPosition(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, rec, p := newCodeScrollFollowTestService(t, work)
	emitCodeScrollText(svc, strings.Repeat("assistant line\n", 30))
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.tool.input.started",
		Data: map[string]any{"sessionID": "ses_scroll", "assistantMessageID": "msg_1", "id": "call_1", "name": "bash"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.tool.called",
		Data: map[string]any{"sessionID": "ses_scroll", "assistantMessageID": "msg_1", "id": "call_1", "name": "bash", "input": map[string]any{"command": "echo hi"}},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.tool.success",
		Data: map[string]any{"sessionID": "ses_scroll", "assistantMessageID": "msg_1", "id": "call_1", "name": "bash", "content": []any{map[string]any{"type": "text", "text": strings.Repeat("output line\n", 20)}}},
	})
	scroll, maxScroll := buildCodeScrollView(t, svc, rec, p)
	if maxScroll <= 3 || scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("initial bottom state scroll=%d max=%d follow=%v", scroll, maxScroll, p.codeFollowBottom)
	}
	rows, _ := rec.External.allRowsLines()
	var toolID string
	for _, row := range rows {
		if row.Kind == "tool" {
			toolID = row.ID
			break
		}
	}
	if toolID == "" {
		t.Fatal("missing tool row")
	}
	toggle := func(id string) {
		svc.handleLine(fmt.Sprintf(`{"v":1,"id":%q,"op":"code-row","action":"toggle-details","session":"ses_scroll","row_id":%q}`, id, toolID))
		if r := ioc.lastResponse(t); r["ok"] != true {
			t.Fatalf("%s toggle failed: %v", id, r)
		}
	}
	// Closing details shortens the transcript below the header; keep the
	// pane's offset (temporary blank rows below the end) so the toggled row
	// stays anchored instead of jumping to the new end, and unpin follow.
	before := p.ScrollY
	toggle("close1")
	closedMax := codeScrollMax(svc, rec, p)
	if closedMax >= before {
		t.Fatalf("close did not shrink transcript: closedMax=%d before=%d", closedMax, before)
	}
	if p.ScrollY != before || p.codeFollowBottom {
		t.Fatalf("close jumped/unpinned wrong: scroll=%d want=%d follow=%v", p.ScrollY, before, p.codeFollowBottom)
	}
	// Scrolling up from the overscrolled viewport moves smoothly instead of
	// snapping straight to the new end.
	svc.handleLine(fmt.Sprintf(`{"v":1,"id":"up1","op":"view-scroll","pane":%q,"dy":-1}`, p.ID))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("scroll up from overscroll failed: %v", r)
	}
	if p.ScrollY != before-1 || p.codeFollowBottom {
		t.Fatalf("overscroll up snapped: scroll=%d want=%d follow=%v", p.ScrollY, before-1, p.codeFollowBottom)
	}
	// Reopening adds rows below the header; keep the current viewport.
	held := p.ScrollY
	toggle("open2")
	if p.ScrollY != held || p.codeFollowBottom {
		t.Fatalf("reopen jumped to end: scroll=%d want=%d follow=%v", p.ScrollY, held, p.codeFollowBottom)
	}
	toggle("close3")
	if p.ScrollY != held || p.codeFollowBottom {
		t.Fatalf("second close moved pane: scroll=%d want=%d follow=%v", p.ScrollY, held, p.codeFollowBottom)
	}
	// Scrolling up to the real end fills the viewport again and re-pins.
	svc.handleLine(fmt.Sprintf(`{"v":1,"id":"upend","op":"view-scroll","pane":%q,"dy":%d}`, p.ID, closedMax-held))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("scroll to end failed: %v", r)
	}
	if p.ScrollY != closedMax || !p.codeFollowBottom {
		t.Fatalf("overscroll did not settle at end: scroll=%d want=%d follow=%v", p.ScrollY, closedMax, p.codeFollowBottom)
	}
	// Scrolled up: toggling must also leave the offset alone.
	svc.handleLine(fmt.Sprintf(`{"v":1,"id":"up","op":"view-scroll","pane":%q,"y":2}`, p.ID))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("scroll up failed: %v", r)
	}
	toggle("open4")
	if p.ScrollY != 2 || p.codeFollowBottom {
		t.Fatalf("scrolled-up open moved pane: scroll=%d follow=%v", p.ScrollY, p.codeFollowBottom)
	}
	toggle("close5")
	if p.ScrollY != 2 || p.codeFollowBottom {
		t.Fatalf("scrolled-up close moved pane: scroll=%d follow=%v", p.ScrollY, p.codeFollowBottom)
	}
}

func emitCodeScrollText(svc *contextService, text string) {
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.text.delta",
		Data: map[string]any{
			"sessionID":          "ses_scroll",
			"assistantMessageID": "msg_scroll",
			"ordinal":            0,
			"delta":              text,
		},
	})
}

func TestCodeViewStickyBottomFollowsNewOutput(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, rec, p := newCodeScrollFollowTestService(t, work)

	// The short initial transcript is at the end, so the first streamed rows
	// pin to and follow the new end.
	scroll, maxScroll := buildCodeScrollView(t, svc, rec, p)
	if scroll != 0 || maxScroll != 0 || !p.codeFollowBottom {
		t.Fatalf("initial pane scroll=%d max=%d pin=%v, want at bottom/pinned",
			scroll, maxScroll, p.codeFollowBottom)
	}
	emitCodeScrollText(svc, strings.Repeat("first line\n", 40))
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if maxScroll <= 0 || scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("growth did not follow end: scroll=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}

	// A second append keeps following the newer end.
	prevMax := maxScroll
	emitCodeScrollText(svc, strings.Repeat("second line\n", 20))
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if maxScroll <= prevMax || scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("second growth did not follow end: scroll=%d max=%d prev=%d pin=%v",
			scroll, maxScroll, prevMax, p.codeFollowBottom)
	}

	// Scrolling up unpins; later output must not yank the pane back down.
	svc.handleLine(fmt.Sprintf(`{"v":1,"id":"up","op":"view-scroll","pane":%q,"y":1}`, p.ID))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("scroll up failed: %v", r)
	}
	if p.ScrollY != 1 || p.codeFollowBottom {
		t.Fatalf("scroll up state: y=%d pin=%v", p.ScrollY, p.codeFollowBottom)
	}
	emitCodeScrollText(svc, strings.Repeat("unpinned line\n", 20))
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if scroll != 1 || maxScroll <= prevMax || p.codeFollowBottom {
		t.Fatalf("unpinned growth moved scroll: y=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}

	// Returning to the end re-pins and follows subsequent output.
	svc.handleLine(fmt.Sprintf(`{"v":1,"id":"bottom","op":"view-scroll","pane":%q,"dy":100000}`, p.ID))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("scroll bottom failed: %v", r)
	}
	if p.ScrollY != maxScroll || !p.codeFollowBottom {
		t.Fatalf("scroll bottom state: y=%d max=%d pin=%v",
			p.ScrollY, maxScroll, p.codeFollowBottom)
	}
	emitCodeScrollText(svc, "repinned line\n")
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("repinned growth did not follow: y=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}

	// A width change while pinned keeps the bottom visible after rewrapping.
	svc.core.Cols = 28
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if maxScroll < 0 || scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("pinned width change lost bottom: y=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}
}

func TestCodePromptAndSteerJumpToEnd(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, rec, p := newCodeScrollFollowTestService(t, work)
	emitCodeScrollText(svc, strings.Repeat("transcript line\n", 40))
	buildCodeScrollView(t, svc, rec, p)

	scrollUp := func(id string) {
		svc.handleLine(fmt.Sprintf(`{"v":1,"id":%q,"op":"view-scroll","pane":%q,"y":1}`, id, p.ID))
		if r := ioc.lastResponse(t); r["ok"] != true || p.ScrollY != 1 || p.codeFollowBottom {
			t.Fatalf("%s scroll up failed: %v y=%d pin=%v", id, r, p.ScrollY, p.codeFollowBottom)
		}
	}

	scrollUp("prompt-up")
	svc.handleLine(`{"v":1,"id":"prompt","op":"code-prompt","session":"ses_scroll","text":"please continue"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("code-prompt failed: %v", r)
	}
	scroll, maxScroll := buildCodeScrollView(t, svc, rec, p)
	if maxScroll <= 0 || scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("prompt did not jump to end: y=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}
	emitCodeScrollText(svc, "after prompt\n")
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("prompt output did not follow: y=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}

	scrollUp("steer-up")
	svc.handleLine(`{"v":1,"id":"steer","op":"code-steer","session":"ses_scroll","text":"steer now"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("code-steer failed: %v", r)
	}
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("steer did not jump to end: y=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}

	// Invalid prompt does not mutate scroll.
	scrollUp("bad-up")
	svc.handleLine(`{"v":1,"id":"bad","op":"code-prompt","session":"ses_scroll","text":""}`)
	if r := ioc.lastResponse(t); r["ok"] != false {
		t.Fatalf("empty prompt unexpectedly succeeded: %v", r)
	}
	if p.ScrollY != 1 || p.codeFollowBottom {
		t.Fatalf("failed prompt mutated scroll: y=%d pin=%v", p.ScrollY, p.codeFollowBottom)
	}
}

func TestCodeTranscriptPlaceSurvivesInterruptingBuffer(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, rec, p := newCodeScrollFollowTestService(t, work)
	emitCodeScrollText(svc, strings.Repeat("initial transcript line\n", 40))
	_, prevMax := buildCodeScrollView(t, svc, rec, p)
	if prevMax <= 0 || !p.codeFollowBottom {
		t.Fatalf("initial transcript not pinned at tail: max=%d pin=%v",
			prevMax, p.codeFollowBottom)
	}

	write := func(name string) {
		if err := os.WriteFile(filepath.Join(work, name), []byte("interrupt\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	openInterrupt := func(id, name string) {
		r := revealReq(t, svc, ioc, fmt.Sprintf(
			`{"v":1,"id":%q,"op":"open-file","path":%q}`, id, name))
		if r["ok"] != true {
			t.Fatalf("open %s failed: %v", name, r)
		}
		if p.View == rec.ID || p.ScrollY != 0 {
			t.Fatalf("interrupt %s inherited Code place: view=%q y=%d",
				name, p.View, p.ScrollY)
		}
	}
	buryInterrupt := func(id string) {
		r := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":%q,"op":"bury"}`, id))
		if r["ok"] != true || r["focus"] != rec.ID {
			t.Fatalf("%s bury did not return to Code: %v focus=%q", id, r, r["focus"])
		}
	}

	// A tail follower returns at the newest end after output arrived while
	// another buffer was in front. Use the Code buffer's own N action (a
	// New Code Session draft) as the exact interrupting buffer.
	r := revealReq(t, svc, ioc,
		`{"v":1,"id":"open-code-new","op":"builtin","action":"open","surface":"code-new"}`)
	if r["ok"] != true {
		t.Fatalf("open code-new failed: %v", r)
	}
	if p.View == rec.ID || p.ScrollY != 0 {
		t.Fatalf("code-new inherited Code place: view=%q y=%d", p.View, p.ScrollY)
	}
	emitCodeScrollText(svc, strings.Repeat("hidden tail line\n", 20))
	buryInterrupt("bury-code-new")
	scroll, maxScroll := buildCodeScrollView(t, svc, rec, p)
	if maxScroll <= prevMax || scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("tail place lost across interrupt: scroll=%d max=%d prev=%d pin=%v",
			scroll, maxScroll, prevMax, p.codeFollowBottom)
	}

	// A reader scrolled up keeps the same line, is not repinned, and later
	// output does not yank the viewport to the tail.
	svc.handleLine(fmt.Sprintf(
		`{"v":1,"id":"code-up","op":"view-scroll","pane":%q,"y":1}`, p.ID))
	if r := ioc.lastResponse(t); r["ok"] != true || p.ScrollY != 1 || p.codeFollowBottom {
		t.Fatalf("scroll Code up failed: %v y=%d pin=%v", r, p.ScrollY, p.codeFollowBottom)
	}
	prevMax = maxScroll
	write("two.txt")
	openInterrupt("open-two", "two.txt")
	emitCodeScrollText(svc, strings.Repeat("more hidden output\n", 20))
	buryInterrupt("bury-two")
	scroll, maxScroll = buildCodeScrollView(t, svc, rec, p)
	if maxScroll <= prevMax || scroll != 1 || p.codeFollowBottom {
		t.Fatalf("scrolled-up place lost across interrupt: scroll=%d max=%d prev=%d pin=%v",
			scroll, maxScroll, prevMax, p.codeFollowBottom)
	}
}
