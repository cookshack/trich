package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalMessageWrapsAtWidth(t *testing.T) {
	t.Parallel()
	ext := newExternalViewState("view-wrap", "ses_wrap", "", "main", "", "Wrap", "build")
	ext.Parts = []*externalPart{
		{ID: "msg_1:text:0", Type: "text", Text: "alpha beta gamma delta epsilon zeta eta theta iota kappa lambda", Time: 1700000000000},
	}
	ext.refreshDerived()
	if !ext.setWrapCols(20) || ext.wrapCols != 15 {
		t.Fatalf("wrap width = %d, want 15 (cols 20 minus host overhead 5)", ext.wrapCols)
	}
	rows, lines := ext.allRowsLines()
	// Width 15 (cols 20 minus 5): "alpha beta" = 10 cells,
	// "gamma delta" = 11, "epsilon zeta" = 12, "eta theta iota" = 14,
	// "kappa lambda" = 12, then the text-meta row.
	want := []string{"alpha beta", "gamma delta", "epsilon zeta", "eta theta iota", "kappa lambda"}
	// Plus the text-meta footer and the trailing status row.
	if len(rows) != len(want)+2 || len(lines) != len(rows) {
		t.Fatalf("wrapped row count=%d lines=%d want=%d: %#v", len(rows), len(lines), len(want)+2, lines)
	}
	for i, w := range want {
		if rows[i].Text != w || rows[i].Kind != "text" {
			t.Fatalf("row %d = %q kind=%q want %q", i, rows[i].Text, rows[i].Kind, w)
		}
		if mdStringWidth(rows[i].Text) > ext.wrapCols {
			t.Fatalf("row %d width %d exceeds wrap %d", i, mdStringWidth(rows[i].Text), ext.wrapCols)
		}
		if rows[i].ID != "part:msg_1:text:0:"+string(rune('0'+i)) {
			t.Fatalf("row %d id=%q", i, rows[i].ID)
		}
	}
	if rows[len(want)].Kind != "text-meta" || rows[len(want)].ID != "part:msg_1:text:0:meta" {
		t.Fatalf("missing meta footer after wrapped text: %+v", rows[len(want)])
	}
	if _, ok := ext.findRowIndexByID("part:msg_1:text:0:2"); !ok {
		t.Fatal("wrapped row id lookup failed")
	}
	if id := ext.rowIDAt(3); id != "part:msg_1:text:0:3" {
		t.Fatalf("rowIDAt(3)=%q", id)
	}
	// Long unbroken tokens hard-wrap without exceeding the width.
	ext2 := newExternalViewState("view-wrap2", "ses_wrap2", "", "main", "", "Wrap", "build")
	ext2.Parts = []*externalPart{{ID: "msg_hard:text:0", Type: "text", Text: "abcdefghijklmnopqrstuvwxyz"}}
	ext2.refreshDerived()
	ext2.setWrapCols(12) // wrap width 7
	rows2, _ := ext2.allRowsLines()
	if len(rows2) != 4+2 || rows2[0].Text != "abcdefg" || rows2[1].Text != "hijklmn" ||
		rows2[2].Text != "opqrstu" || rows2[3].Text != "vwxyz" {
		t.Fatalf("hard wrap rows mismatch: %#v", rows2)
	}
	// Short messages keep their single row and legacy single-row id.
	ext3 := newExternalViewState("view-wrap3", "ses_wrap3", "", "main", "", "Wrap", "build")
	ext3.Parts = []*externalPart{{ID: "msg_short:text:0", Type: "text", Text: "short"}}
	ext3.refreshDerived()
	ext3.setWrapCols(40)
	rows3, _ := ext3.allRowsLines()
	if len(rows3) != 3 || rows3[0].ID != "part:msg_short:text:0" || rows3[0].Text != "short" {
		t.Fatalf("short message altered by wrap: %#v", rows3)
	}
	// Changing width rebuilds row count (narrower wraps more).
	before := ext3.cachedRowCount()
	ext3.setWrapCols(10) // wrap width 5: "short" still fits (5)
	if ext3.cachedRowCount() != before {
		t.Fatalf("short row count changed at width 5: %d -> %d", before, ext3.cachedRowCount())
	}
	ext3.Parts[0].Text = "short message needs wrap"
	ext3.setWrapCols(40)
	ext3.setWrapCols(12) // wrap width 7
	rows3, _ = ext3.allRowsLines()
	if len(rows3) != 4+2 || rows3[0].Text != "short" || rows3[1].Text != "message" ||
		rows3[2].Text != " needs" || rows3[3].Text != "wrap" {
		t.Fatalf("width change did not rewrap: %#v", rows3)
	}
}

func TestServiceWrapsCodeMessageToPaneCols(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	longText := strings.Repeat("wrapped assistant response words ", 6)
	longUser := strings.Repeat("long user prompt text ", 5)
	seed := `{"type":"server.connected","data":{}}` + "\n" +
		`{"type":"session.created","data":{"sessionID":"ses_main","title":"Wrap","agent":"build"}}` + "\n" +
		`{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_1","item":{"type":"user","payload":{"text":` + jsonQuote(longUser) + `}}},"created":1700000000000}` + "\n" +
		`{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_1"},"created":1700000000000}` + "\n" +
		`{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0},"created":1700000000000}` + "\n" +
		`{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":` + jsonQuote(longText) + `}}` + "\n" +
		`{"type":"session.idle","data":{"sessionID":"ses_main"}}` + "\n"
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-wrap", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing main external view")
	}
	view := svc.buildServiceView()
	var sv *SurfaceView
	for i := range view.Views {
		if view.Views[i].ID == rec.ID {
			sv = &view.Views[i]
			break
		}
	}
	if sv == nil {
		t.Fatal("missing surface view")
	}
	wrap := sv.Viewport.Cols - 5
	if wrap < 4 {
		wrap = 4
	}
	if sv.External == nil || sv.External.wrapCols != wrap {
		t.Fatalf("ext wrapCols=%d want %d (pane cols=%d)", sv.External.wrapCols, wrap, sv.Viewport.Cols)
	}
	textRows := 0
	userRows := 0
	ids := map[string]bool{}
	for _, row := range sv.Rows {
		if ids[row.ID] {
			t.Fatalf("duplicate wrapped row id %q", row.ID)
		}
		ids[row.ID] = true
		if row.Kind == "text" {
			textRows++
			if mdStringWidth(row.Text) > wrap {
				t.Fatalf("wrapped assistant row width %d > wrap %d: %q", mdStringWidth(row.Text), wrap, row.Text)
			}
		}
		if row.Kind == "user" {
			userRows++
			if mdStringWidth(row.Text) > wrap {
				t.Fatalf("wrapped user row width %d > wrap %d: %q", mdStringWidth(row.Text), wrap, row.Text)
			}
		}
	}
	if textRows < 2 || userRows < 2 {
		t.Fatalf("long Code messages did not wrap: textRows=%d userRows=%d lines=%v", textRows, userRows, sv.Lines)
	}
	// Narrowing the pane wraps into more rows and bumps the content revision.
	oldTextRows := textRows
	oldRev := rec.contentRev
	svc.core.Cols = 40
	view2 := svc.buildServiceView()
	if rec.contentRev == oldRev {
		t.Fatal("pane width change did not bump external content revision")
	}
	for i := range view2.Views {
		if view2.Views[i].ID != rec.ID {
			continue
		}
		n := 0
		for _, row := range view2.Views[i].Rows {
			if row.Kind == "text" {
				n++
				if mdStringWidth(row.Text) > 35 {
					t.Fatalf("narrow wrapped row width %d > 35: %q", mdStringWidth(row.Text), row.Text)
				}
			}
		}
		if n <= oldTextRows {
			t.Fatalf("narrow wrap did not add rows: %d -> %d", oldTextRows, n)
		}
	}
}

func jsonQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
