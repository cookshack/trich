package logic

import (
	"strings"
	"testing"
)

func TestAnsweredQuestionStaysAsQuestionRecord(t *testing.T) {
	work := t.TempDir()
	svc, ioc, rec, ext, _ := newAttentionQuestionService(t, work, []map[string]any{{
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
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"answer-q","op":"code-question","session":"ses_q","form_id":"q_1","answer":{"Scope":"All"}}`); r["ok"] != true {
		t.Fatalf("code-question answer failed: %v", r)
	}
	if len(ext.Questions) != 0 {
		t.Fatalf("pending questions after answer = %+v, want none", ext.Questions)
	}

	// The record part must contribute rows in the light cache too, not only
	// when a full snapshot happens to materialize the block.
	ext.ensureRender(false)
	cached := ext.cachedRowCount()
	rows, _ := buildExternalRows(ext)
	if cached != len(rows) {
		t.Fatalf("cached row count=%d, materialized rows=%d", cached, len(rows))
	}
	byID := map[string]viewRowItem{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	title, ok := byID["question-record:q_1"]
	if !ok {
		t.Fatalf("answered question record missing: %+v", rows)
	}
	if title.Kind != "question-record" || title.Text != "▣ Questions (answered)" {
		t.Fatalf("record title row = %+v, want greyed answered header", title)
	}
	if _, ok := byID["question-record:q_1:t:0"]; !ok {
		t.Fatalf("question record text row missing: %+v", rows)
	}
	if _, ok := byID["question-record:q_1:t:0:1"]; !ok {
		t.Fatalf("wrapped question record text continuation missing: %+v", rows)
	}
	if _, ok := byID["question-record:q_1:o:0:0:1"]; !ok {
		t.Fatalf("wrapped question record option continuation missing: %+v", rows)
	}
	if _, ok := byID["question-record:q_1:a"]; !ok {
		t.Fatalf("question record actions row missing: %+v", rows)
	}
	if _, ok := byID["question:q_1"]; ok {
		t.Fatalf("pending question row still present after answer: %+v", rows)
	}

	for _, id := range []string{
		"question-record:q_1",
		"question-record:q_1:t:0:1",
		"question-record:q_1:o:0:0:1",
		"question-record:q_1:a",
	} {
		want := -1
		for i, row := range rows {
			if row.ID == id {
				want = i
				break
			}
		}
		idx, ok := ext.findRowIndexByID(id)
		if !ok || idx != want {
			t.Fatalf("findRowIndexByID(%q)=%d,%v want %d,true", id, idx, ok, want)
		}
		if got := ext.rowIDAt(idx); got != id {
			t.Fatalf("rowIDAt(%d)=%q want %q", idx, got, id)
		}
	}
}
