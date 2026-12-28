package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstructionsNoteFoldsAndWraps(t *testing.T) {
	t.Parallel()
	ext := newExternalViewState("view-0", "ses_main", "", "main", "main", "Main", "build")
	ext.Parts = []*externalPart{
		{
			ID: "i1", Type: "instructions",
			Description: "AGENTS.md,CLAUDE.md,docs/RULES.md",
			Text:        "  guidance\n updated\twith   spaces  ",
		},
		{
			ID: "i2", Type: "instructions",
			Description: "a,b,c,d,e,f",
			Text:        strings.Repeat("word ", 80),
		},
		{
			ID: "i3", Type: "instructions",
			Description: "AGENTS.md",
		},
	}
	ext.refreshDerived()
	rows, _ := buildExternalRows(ext)
	var heads []viewRowItem
	for _, r := range rows {
		if r.Kind == "instructions" {
			heads = append(heads, r)
		}
		if r.Kind == "instructions" || r.Kind == "note" {
			if strings.Contains(r.Text, "guidance") || strings.Contains(r.Text, "word word") {
				t.Fatalf("folded instructions leaked detail text: %#v", r)
			}
		}
	}
	if len(heads) != 3 {
		t.Fatalf("instructions summary rows = %#v, want 3", heads)
	}
	want := []string{
		"📜 instructions updated: AGENTS.md, CLAUDE.md, docs/RULES.md",
		"📜 instructions updated: a, b, c, d, e",
		"📜 instructions updated: AGENTS.md",
	}
	for i, w := range want {
		if heads[i].Text != w {
			t.Fatalf("instructions summary %d = %q, want %q", i, heads[i].Text, w)
		}
	}
	if heads[0].ToolDetails != "closed" || heads[1].ToolDetails != "closed" ||
		heads[2].ToolDetails != "" {
		t.Fatalf("instructions disclosure = %q/%q/%q",
			heads[0].ToolDetails, heads[1].ToolDetails, heads[2].ToolDetails)
	}
	if heads[0].ID != "part:i1" || heads[1].ID != "part:i2" || heads[2].ID != "part:i3" {
		t.Fatalf("instructions head ids = %q/%q/%q",
			heads[0].ID, heads[1].ID, heads[2].ID)
	}
	if !ext.toggleDetails("i1") {
		t.Fatal("instructions open toggle failed")
	}
	rows, _ = buildExternalRows(ext)
	var opened []viewRowItem
	for _, r := range rows {
		if r.ID == "part:i1:detail" {
			opened = append(opened, r)
		}
	}
	if len(opened) != 1 || opened[0].Kind != "note" ||
		opened[0].Text != "  -- guidance updated with spaces" {
		t.Fatalf("opened instructions detail = %#v", opened)
	}
	if got := rows[0].ToolDetails; got != "open" {
		t.Fatalf("opened instructions disclosure = %q", got)
	}
	if _, ok := ext.findRowIndexByID("part:i1:detail"); !ok {
		t.Fatal("opened instructions detail row lookup failed")
	}
	if !ext.toggleDetails("i1") {
		t.Fatal("instructions close toggle failed")
	}
	if got := ext.noteDetailState["i1"]; got != 2 {
		t.Fatalf("closed instructions state = %d", got)
	}
	// Long blurb is clipped to 200 runes and wrapped detail rows never exceed
	// the pane wrap width.
	ext.setWrapCols(24) // wrap width 21
	ext.toggleDetails("i2")
	rows, _ = buildExternalRows(ext)
	detailRows := 0
	var body []string
	for _, r := range rows {
		if mdStringWidth(r.Text) > ext.wrapCols {
			t.Fatalf("instructions row wider than wrap %d: %d %q",
				ext.wrapCols, mdStringWidth(r.Text), r.Text)
		}
		if strings.HasPrefix(r.ID, "part:i2:detail") {
			detailRows++
			body = append(body, strings.TrimPrefix(r.Text, "  -- "))
		}
	}
	if detailRows < 2 {
		t.Fatalf("long instructions detail did not wrap: rows=%d %#v",
			detailRows, rows)
	}
	if words := strings.Count(strings.Join(body, " "), "word"); words > 40 {
		t.Fatalf("instructions detail not clipped to 200 runes: %d words", words)
	}
	// Summary rows wrap too and continue without a leading arrow.
	ext.setWrapCols(20)
	rows, _ = buildExternalRows(ext)
	summaryRows := 0
	for _, r := range rows {
		if r.ID == "part:i1" || strings.HasPrefix(r.ID, "part:i1:summary:") {
			summaryRows++
			if mdStringWidth(r.Text) > ext.wrapCols {
				t.Fatalf("wrapped instructions summary wider than wrap: %q", r.Text)
			}
		}
	}
	if summaryRows < 2 {
		t.Fatalf("long instructions summary did not wrap: %d rows", summaryRows)
	}
}

func TestInstructionsUpdatedEventFoldAndToggle(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Instructions","agent":"build"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-instructions", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing main external view")
	}
	ext := rec.External
	// Delta-only updates stay silent, matching Bred event.mjs.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.instructions.updated",
		Data: map[string]any{
			"sessionID": "ses_main",
			"delta":     map[string]any{"B.md": true},
		},
	})
	rows, _ := ext.allRowsLines()
	for _, r := range rows {
		if strings.Contains(r.Text, "instructions updated") {
			t.Fatalf("delta-only instructions update rendered: %q", r.Text)
		}
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.instructions.updated",
		Data: map[string]any{
			"sessionID": "ses_main",
			"text":      "New\n rule",
			"delta": map[string]any{
				"z.md": true, "a.md": true, "m.md": true, "b.md": true,
				"c.md": true, "d.md": true,
			},
		},
	})
	rows, _ = ext.allRowsLines()
	found := viewRowItem{}
	for _, r := range rows {
		if r.Kind == "instructions" {
			found = r
		}
		if r.Kind == "note" && strings.Contains(r.Text, "New rule") {
			t.Fatalf("folded instructions event leaked detail text: %q", r.Text)
		}
	}
	want := "📜 instructions updated: a.md, b.md, c.md, d.md, m.md"
	if found.Text != want || found.ToolDetails != "closed" ||
		found.ID != "part:instructions:0" {
		t.Fatalf("instructions event head = %+v, want %q closed", found, want)
	}
	r := revealReq(t, svc, ioc,
		`{"v":1,"id":"ins-open","op":"code-row","action":"toggle-details","session":"ses_main","row_id":"part:instructions:0"}`)
	if r["ok"] != true || r["details"] != "open" {
		t.Fatalf("instructions toggle open response: %v", r)
	}
	rows, _ = ext.allRowsLines()
	detail := ""
	for _, row := range rows {
		if row.ID == "part:instructions:0:detail" && row.Kind == "note" {
			detail = row.Text
		}
	}
	if detail != "  -- New rule" {
		t.Fatalf("instructions opened detail = %q", detail)
	}
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"ins-close","op":"code-row","action":"toggle-details","session":"ses_main","row_id":"part:instructions:0"}`)
	if r["ok"] != true || r["details"] != "closed" {
		t.Fatalf("instructions toggle close response: %v", r)
	}
	rows, _ = ext.allRowsLines()
	for _, row := range rows {
		if strings.HasPrefix(row.ID, "part:instructions:0:detail") {
			t.Fatalf("closed instructions detail row remains: %+v", row)
		}
	}
}
