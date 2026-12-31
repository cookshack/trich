package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newAttentionQuestionService(t *testing.T, work string, questions []map[string]any) (*contextService, *revealCaptureIO, *serviceViewRec, *externalViewState, *paneState) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	before := strings.Repeat("before line\n", 30)
	events := []map[string]any{
		{"type": "server.connected", "data": map[string]any{}},
		{"type": "session.created", "data": map[string]any{"sessionID": "ses_q", "title": "Question reveal", "agent": "build"}},
		{"type": "session.execution.started", "data": map[string]any{"sessionID": "ses_q"}},
		{"type": "session.text.ended", "data": map[string]any{"sessionID": "ses_q", "assistantMessageID": "msg_0", "ordinal": 0, "text": before}},
		{"type": "question.v2.asked", "data": map[string]any{"id": "q_1", "sessionID": "ses_q", "questions": questions}},
	}
	var b strings.Builder
	for _, ev := range events {
		raw, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-attention-question-reveal", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	svc.core.Cols = 60
	svc.core.Rows = 12
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_q")
	if rec == nil || rec.External == nil {
		t.Fatal("missing external Code view")
	}
	p := svc.vm.paneShowingView(rec.ID)
	if p == nil {
		t.Fatal("Code view is not in a pane")
	}
	return svc, ioc, rec, rec.External, p
}

func questionBlockRange(t *testing.T, rows []viewRowItem) (int, int) {
	t.Helper()
	first, last := -1, -1
	for i := range rows {
		id := rows[i].ID
		if id == "question:q_1" || strings.HasPrefix(id, "question:q_1:") {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 || rows[first].ID != "question:q_1" ||
		rows[last].ID != "question:q_1:a" {
		t.Fatalf("missing question block rows: %+v", rows)
	}
	return first, last
}

func TestAttentionNextRevealsWholeShortQuestionBlock(t *testing.T) {
	work := t.TempDir()
	svc, ioc, rec, ext, p := newAttentionQuestionService(t, work, []map[string]any{{
		"header":   "Scope",
		"question": "Which targets?",
		"options": []any{
			map[string]any{"label": "All", "value": "all"},
			map[string]any{"label": "Some", "value": "some"},
		},
		"custom": true,
	}})
	items := svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "question" || items[0].RowID != "question:q_1" {
		t.Fatalf("attention items = %+v, want question for q_1", items)
	}
	rows, _ := buildExternalRows(ext)
	first, last := questionBlockRange(t, rows)
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil {
		t.Fatal("missing pane viewport")
	}
	visible := paneTableRowsFor(rec, vp.Rows)
	if last-first+1 >= visible {
		t.Fatalf("fixture question block len=%d must be shorter than visible=%d",
			last-first+1, visible)
	}
	p.ScrollY = 0
	p.codeFollowInit = true
	p.codeFollowBottom = false
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"next-question","op":"attention","action":"next"}`); r["ok"] != true {
		t.Fatalf("attention next failed: %v", r)
	}
	if p.ScrollY != last-visible+1 {
		t.Fatalf("question block scroll=%d want %d (block %d..%d visible=%d rows=%d)",
			p.ScrollY, last-visible+1, first, last, visible, len(rows))
	}
	if first < p.ScrollY || last >= p.ScrollY+visible {
		t.Fatalf("question block %d..%d not fully visible at scroll=%d visible=%d",
			first, last, p.ScrollY, visible)
	}
	if p.ScrollY+visible-1 != last {
		t.Fatalf("short question block not bottom-aligned: bottom=%d last=%d scroll=%d visible=%d",
			p.ScrollY+visible-1, last, p.ScrollY, visible)
	}
}

func TestAttentionNextLongQuestionFillsPane(t *testing.T) {
	work := t.TempDir()
	var opts []any
	for i := 0; i < 25; i++ {
		opts = append(opts, map[string]any{
			"label": "option " + string(rune('a'+i%26)),
			"value": "v",
		})
	}
	svc, ioc, rec, ext, p := newAttentionQuestionService(t, work, []map[string]any{{
		"header":   "Scope",
		"question": "Which targets?",
		"options":  opts,
		"custom":   true,
	}})
	rows, _ := buildExternalRows(ext)
	first, last := questionBlockRange(t, rows)
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil {
		t.Fatal("missing pane viewport")
	}
	visible := paneTableRowsFor(rec, vp.Rows)
	if last-first+1 <= visible {
		t.Fatalf("fixture question block len=%d must exceed visible=%d",
			last-first+1, visible)
	}
	p.ScrollY = 0
	p.codeFollowInit = true
	p.codeFollowBottom = false
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"next-long-question","op":"attention","action":"next"}`); r["ok"] != true {
		t.Fatalf("attention next failed: %v", r)
	}
	if p.ScrollY != first {
		t.Fatalf("long question scroll=%d want block start=%d (block %d..%d visible=%d max=%d)",
			p.ScrollY, first, first, last, visible, codeScrollMax(svc, rec, p))
	}
	if first < p.ScrollY || first+visible-1 > last {
		t.Fatalf("long question did not fill pane with question rows: scroll=%d visible=%d block=%d..%d",
			p.ScrollY, visible, first, last)
	}
}

func TestQuestionTextWrapsToPaneWidth(t *testing.T) {
	work := t.TempDir()
	svc, ioc, rec, ext, p := newAttentionQuestionService(t, work, []map[string]any{{
		"header":   "Scope",
		"question": strings.Repeat("alpha ", 15),
		"options": []any{
			map[string]any{
				"label":       "All",
				"value":       "all",
				"description": strings.Repeat("detail ", 12),
			},
		},
	}})
	svc.syncExternalWrapWidthsForRec(rec)
	if ext.wrapCols < 4 {
		t.Fatalf("wrapCols=%d, want wrapped rows", ext.wrapCols)
	}
	rows, _ := buildExternalRows(ext)
	byID := map[string]viewRowItem{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	textCont, ok := byID["question:q_1:t:0:1"]
	if !ok {
		t.Fatalf("long question text did not wrap: %+v", rows)
	}
	if textCont.Kind != "question-text" {
		t.Fatalf("question continuation kind=%q want question-text", textCont.Kind)
	}
	optCont, ok := byID["question:q_1:o:0:0:1"]
	if !ok {
		t.Fatalf("long option text did not wrap: %+v", rows)
	}
	if optCont.Kind != "question-text" || !strings.HasPrefix(optCont.Text, "  ") {
		t.Fatalf("option continuation row=%+v want indented question-text", optCont)
	}
	for _, row := range rows {
		if row.ID == "question:q_1" {
			continue // Host renders the question title row as a fixed label.
		}
		if w := mdStringWidth(row.Text); w > ext.wrapCols {
			t.Fatalf("question row %s width=%d exceeds wrapCols=%d: %q",
				row.ID, w, ext.wrapCols, row.Text)
		}
	}
	first, last := questionBlockRange(t, rows)
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil {
		t.Fatal("missing pane viewport")
	}
	visible := paneTableRowsFor(rec, vp.Rows)
	if last-first+1 >= visible {
		t.Fatalf("wrapped question block len=%d must be shorter than visible=%d",
			last-first+1, visible)
	}
	p.ScrollY = 0
	p.codeFollowInit = true
	p.codeFollowBottom = false
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"next-wrapped-question","op":"attention","action":"next"}`); r["ok"] != true {
		t.Fatalf("attention next failed: %v", r)
	}
	if first < p.ScrollY || last >= p.ScrollY+visible {
		t.Fatalf("wrapped question block %d..%d not fully visible at scroll=%d visible=%d",
			first, last, p.ScrollY, visible)
	}
}
