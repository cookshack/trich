package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newAttentionFocusRowService(t *testing.T, work string) (*contextService, *revealCaptureIO, *serviceViewRec, *externalViewState, *paneState) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	before := strings.ReplaceAll(strings.Repeat("before line\n", 30), "\n", `\n`)
	after := strings.ReplaceAll(strings.Repeat("after line\n", 30), "\n", `\n`)
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Attention focus","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"` + before + `"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_err","name":"bash","input":{"command":"false"}}}
{"type":"session.tool.failed","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_err","name":"bash","content":[{"type":"text","text":"command failed"}],"error":{"message":"exit 1"}}}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","ordinal":0,"text":"` + after + `"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-attention-focus-row", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	svc.core.Cols = 60
	svc.core.Rows = 12
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing external Code view")
	}
	p := svc.vm.paneShowingView(rec.ID)
	if p == nil {
		t.Fatal("Code view is not in a pane")
	}
	return svc, ioc, rec, rec.External, p
}

func TestAttentionFocusSelectsAndRevealsToolErrorRow(t *testing.T) {
	work := t.TempDir()
	svc, ioc, rec, ext, p := newAttentionFocusRowService(t, work)

	// Let the Code pane settle at the transcript end so the attention jump
	// starts from the same place the user reports (end of Code buffer).
	buildCodeScrollView(t, svc, rec, p)
	if maxScroll := codeScrollMax(svc, rec, p); maxScroll <= 0 {
		t.Fatalf("test fixture is not scrollable: maxScroll=%d", maxScroll)
	}
	if !p.codeFollowBottom || p.ScrollY != codeScrollMax(svc, rec, p) {
		t.Fatalf("baseline pane not at follow-bottom: y=%d max=%d pin=%v",
			p.ScrollY, codeScrollMax(svc, rec, p), p.codeFollowBottom)
	}

	items := svc.buildAttention()
	idx := -1
	for i, a := range items {
		if a.Kind == "tool-error" && a.ID == "tool:call_err" {
			if a.RowID != "part:call_err:tool-error" {
				t.Fatalf("tool-error attention row_id=%q want part:call_err:tool-error", a.RowID)
			}
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("missing tool-error attention: %+v", items)
	}
	rows, _ := buildExternalRows(ext)
	row, ok := findRowByID(rows, "part:call_err:tool-error")
	if !ok {
		t.Fatalf("missing tool-error row in Code rows: %+v", rows)
	}

	r := revealReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"focus-row","op":"attention","action":"focus","index":%d}`, idx))
	if r["ok"] != true || r["focus"] != rec.ID {
		t.Fatalf("attention focus failed: %v", r)
	}
	if ext.rowSelectedID != "part:call_err:tool-error" {
		t.Fatalf("attention focus selected row=%q want tool-error row",
			ext.rowSelectedID)
	}
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil {
		t.Fatal("missing pane viewport after attention focus")
	}
	visible := paneTableRowsFor(rec, vp.Rows)
	if row.Row < p.ScrollY || row.Row >= p.ScrollY+visible {
		t.Fatalf("tool-error row %d not visible at scroll=%d visible=%d (max=%d)",
			row.Row, p.ScrollY, visible, codeScrollMax(svc, rec, p))
	}
	if p.ScrollY >= codeScrollMax(svc, rec, p) || p.codeFollowBottom {
		t.Fatalf("attention focus left pane at end/follow-bottom: y=%d max=%d pin=%v",
			p.ScrollY, codeScrollMax(svc, rec, p), p.codeFollowBottom)
	}

	// Collapsed tool details hide the error row; focusing the attention item
	// opens details and lands on the error row instead of failing or staying
	// at the end.
	ext.Thinking = "mid"
	ext.toolDetailState = nil
	ext.invalidateRenderCache()
	p.ScrollY = codeScrollMax(svc, rec, p)
	p.codeFollowBottom = true
	rows, _ = buildExternalRows(ext)
	if _, ok := findRowByID(rows, "part:call_err:tool-error"); ok {
		t.Fatalf("collapsed details still rendered tool-error row")
	}
	r = revealReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"focus-collapsed","op":"attention","action":"focus","index":%d}`, idx))
	if r["ok"] != true {
		t.Fatalf("collapsed attention focus failed: %v", r)
	}
	if ext.rowSelectedID != "part:call_err:tool-error" {
		t.Fatalf("collapsed focus selected row=%q want tool-error row",
			ext.rowSelectedID)
	}
	if !externalToolDetailsOpen(ext, ext.Parts[ext.partIdx["call_err"]]) {
		t.Fatalf("collapsed focus did not open tool details")
	}
}
