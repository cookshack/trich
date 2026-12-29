package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactionNoteFoldsAndWraps(t *testing.T) {
	t.Parallel()
	ext := newExternalViewState("view-0", "ses_main", "", "main", "main", "Main", "build")
	ext.Parts = []*externalPart{
		{
			ID: "c1", Type: "compaction", Status: "started",
			Description: "auto",
		},
		{
			ID: "c2", Type: "compaction", Status: "ended",
			Description: "auto",
			Text:        "  Earlier\n work\t summary  ",
		},
		{
			ID: "c3", Type: "compaction", Status: "failed",
			Description: "manual",
			Error:       "too big to fold",
		},
		{
			ID: "c4", Type: "compaction", Status: "ended",
			Text: strings.Repeat("summary ", 60),
		},
	}
	ext.refreshDerived()
	rows, _ := buildExternalRows(ext)
	var heads []viewRowItem
	for _, r := range rows {
		if r.Kind == "compaction" {
			heads = append(heads, r)
		}
		if r.Kind == "compaction" || r.Kind == "note" {
			if strings.Contains(r.Text, "Earlier work summary") ||
				strings.Contains(r.Text, "too big to fold") ||
				strings.Contains(r.Text, "summary summary") {
				t.Fatalf("folded compaction leaked detail text: %#v", r)
			}
		}
	}
	if len(heads) != 4 {
		t.Fatalf("compaction summary rows = %#v, want 4", heads)
	}
	want := []string{
		"🗜️ compacting the context (auto)",
		"🗜️ context compacted (auto)",
		"🗜️ context compaction failed (manual)",
		"🗜️ context compacted",
	}
	for i, w := range want {
		if heads[i].Text != w {
			t.Fatalf("compaction summary %d = %q, want %q", i, heads[i].Text, w)
		}
	}
	if heads[0].ToolDetails != "" || heads[1].ToolDetails != "closed" ||
		heads[2].ToolDetails != "closed" || heads[3].ToolDetails != "closed" {
		t.Fatalf("compaction disclosure = %q/%q/%q/%q",
			heads[0].ToolDetails, heads[1].ToolDetails,
			heads[2].ToolDetails, heads[3].ToolDetails)
	}
	if heads[0].ID != "part:c1" || heads[1].ID != "part:c2" ||
		heads[2].ID != "part:c3" || heads[3].ID != "part:c4" {
		t.Fatalf("compaction head ids = %q/%q/%q/%q",
			heads[0].ID, heads[1].ID, heads[2].ID, heads[3].ID)
	}
	if !ext.toggleDetails("c2") {
		t.Fatal("compaction open toggle failed")
	}
	rows, _ = buildExternalRows(ext)
	detail := ""
	for _, r := range rows {
		if r.ID == "part:c2:detail" && r.Kind == "note" {
			detail = r.Text
		}
	}
	if detail != "  -- Earlier work summary" {
		t.Fatalf("opened compaction detail = %q", detail)
	}
	for _, r := range rows {
		if r.ID == "part:c2" && r.ToolDetails != "open" {
			t.Fatalf("opened compaction disclosure = %q", r.ToolDetails)
		}
	}
	if _, ok := ext.findRowIndexByID("part:c2:detail"); !ok {
		t.Fatal("opened compaction detail row lookup failed")
	}
	if !ext.toggleDetails("c2") {
		t.Fatal("compaction close toggle failed")
	}
	if got := ext.noteDetailState["c2"]; got != 2 {
		t.Fatalf("closed compaction state = %d", got)
	}
	if !ext.toggleDetails("c3") {
		t.Fatal("failed compaction open toggle failed")
	}
	rows, _ = buildExternalRows(ext)
	foundErr := ""
	for _, r := range rows {
		if r.ID == "part:c3:detail" {
			foundErr = r.Text
		}
	}
	if foundErr != "  -- too big to fold" {
		t.Fatalf("failed compaction detail = %q", foundErr)
	}
	// Long generated text is clipped to 200 runes and wrapped at pane width.
	ext.setWrapCols(24) // wrap width 21
	ext.toggleDetails("c4")
	rows, _ = buildExternalRows(ext)
	detailRows := 0
	var body []string
	for _, r := range rows {
		if mdStringWidth(r.Text) > ext.wrapCols {
			t.Fatalf("compaction row wider than wrap %d: %d %q",
				ext.wrapCols, mdStringWidth(r.Text), r.Text)
		}
		if strings.HasPrefix(r.ID, "part:c4:detail") {
			detailRows++
			body = append(body, strings.TrimPrefix(r.Text, "  -- "))
		}
	}
	if detailRows < 2 {
		t.Fatalf("long compaction detail did not wrap: rows=%d %#v",
			detailRows, rows)
	}
	if words := strings.Count(strings.Join(body, " "), "summary"); words > 30 {
		t.Fatalf("compaction detail not clipped to 200 runes: %d words", words)
	}
	// Summary rows wrap too and continue without a leading arrow.
	ext.setWrapCols(20)
	ext.Parts = append(ext.Parts, &externalPart{
		ID: "c5", Type: "compaction", Status: "failed",
		Description: strings.Repeat("long-reason ", 30),
		Error:       "err",
	})
	ext.refreshDerived()
	rows, _ = buildExternalRows(ext)
	summaryRows := 0
	for _, r := range rows {
		if r.ID == "part:c5" || strings.HasPrefix(r.ID, "part:c5:summary:") {
			summaryRows++
			if mdStringWidth(r.Text) > ext.wrapCols {
				t.Fatalf("wrapped compaction summary wider than wrap: %q", r.Text)
			}
		}
	}
	if summaryRows < 2 {
		t.Fatalf("long compaction summary did not wrap: %d rows", summaryRows)
	}
}

func TestCompactionEventsReplacePhaseAndToggle(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Compaction","agent":"build"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-compaction", "edit", 8)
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
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.compaction.started",
		Data: map[string]any{
			"sessionID": "ses_main",
			"reason":    "auto",
		},
	})
	rows, _ := ext.allRowsLines()
	found := viewRowItem{}
	for _, r := range rows {
		if r.Kind == "compaction" {
			found = r
		}
	}
	if found.Text != "🗜️ compacting the context (auto)" ||
		found.ToolDetails != "" || found.ID != "part:compaction:0" {
		t.Fatalf("started compaction head = %+v", found)
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.compaction.ended",
		Data: map[string]any{
			"sessionID": "ses_main",
			"reason":    "auto",
			"text":      "Summary\n folded",
		},
	})
	rows, _ = ext.allRowsLines()
	compactionRows := 0
	for _, r := range rows {
		if r.Kind == "compaction" {
			compactionRows++
			found = r
		}
		if r.Kind == "note" && strings.Contains(r.Text, "Summary folded") {
			t.Fatalf("folded compaction summary text leaked: %q", r.Text)
		}
	}
	if compactionRows != 1 {
		t.Fatalf("started/ended produced %d compaction rows, want 1", compactionRows)
	}
	want := "🗜️ context compacted (auto)"
	if found.Text != want || found.ToolDetails != "closed" ||
		found.ID != "part:compaction:0" {
		t.Fatalf("ended compaction head = %+v, want %q closed", found, want)
	}
	r := revealReq(t, svc, ioc,
		`{"v":1,"id":"cmp-open","op":"code-row","action":"toggle-details","session":"ses_main","row_id":"part:compaction:0"}`)
	if r["ok"] != true || r["details"] != "open" {
		t.Fatalf("compaction toggle open response: %v", r)
	}
	rows, _ = ext.allRowsLines()
	detail := ""
	for _, row := range rows {
		if row.ID == "part:compaction:0:detail" && row.Kind == "note" {
			detail = row.Text
		}
	}
	if detail != "  -- Summary folded" {
		t.Fatalf("compaction opened detail = %q", detail)
	}
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"cmp-close","op":"code-row","action":"toggle-details","session":"ses_main","row_id":"part:compaction:0"}`)
	if r["ok"] != true || r["details"] != "closed" {
		t.Fatalf("compaction toggle close response: %v", r)
	}
	rows, _ = ext.allRowsLines()
	for _, row := range rows {
		if strings.HasPrefix(row.ID, "part:compaction:0:detail") {
			t.Fatalf("closed compaction detail row remains: %+v", row)
		}
	}
	// A new compaction cycle creates a fresh row instead of overwriting the
	// completed compaction above; failed replaces its started phase.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.compaction.started",
		Data: map[string]any{"sessionID": "ses_main", "reason": "manual"},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.compaction.failed",
		Data: map[string]any{
			"sessionID": "ses_main",
			"reason":    "manual",
			"error":     map[string]any{"message": "too big to fold"},
		},
	})
	rows, _ = ext.allRowsLines()
	compactionRows = 0
	for _, row := range rows {
		if row.Kind == "compaction" {
			compactionRows++
			if row.ID == "part:compaction:1" {
				found = row
			}
		}
	}
	if compactionRows != 2 {
		t.Fatalf("second compaction produced %d total compaction rows, want 2", compactionRows)
	}
	if found.ID != "part:compaction:1" ||
		found.Text != "🗜️ context compaction failed (manual)" ||
		found.ToolDetails != "closed" {
		t.Fatalf("failed compaction head = %+v", found)
	}
}
