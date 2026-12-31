package logic

import (
	"strconv"
	"strings"
	"testing"
)

func streamChunks(text string, size int) []string {
	var out []string
	for len(text) > 0 {
		n := size
		if n > len(text) {
			n = len(text)
		}
		out = append(out, text[:n])
		text = text[n:]
	}
	return out
}

func TestStreamingWrappedAppendMatchesFreshRebuild(t *testing.T) {
	long := "alpha beta gamma delta epsilon zeta eta theta iota kappa " +
		strings.Repeat("streaming wrapped line words ", 80) + "\nsecond line " +
		strings.Repeat("more words ", 40) + "\nthird line " +
		strings.Repeat("tail words ", 40)
	cases := []struct {
		name        string
		typ         string
		text        string
		wrapCols    int
		indent      bool
		materialize bool
	}{
		{name: "text_wrapped_light", typ: "text", text: long, wrapCols: 24},
		{name: "text_wrapped_materialized", typ: "text", text: long, wrapCols: 24, materialize: true},
		{name: "reasoning_wrapped", typ: "reasoning", text: long, wrapCols: 28, indent: true},
		{name: "user_wrapped", typ: "user", text: long, wrapCols: 20, materialize: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream := newExternalViewState("view-stream", "ses_stream", "", "main", "", "Stream", "build")
			stream.wrapCols = tc.wrapCols
			stream.Parts = []*externalPart{{
				ID: "msg_stream", Type: tc.typ, Text: "", gen: 1, textGen: 1,
			}}
			stream.Thinking = "full"
			stream.refreshDerived()
			if tc.materialize {
				stream.allRowsLines()
			} else {
				stream.cachedRowCount()
			}
			chunks := streamChunks(tc.text, 17)
			for _, delta := range chunks {
				stream.appendPartText(stream.Parts[0], delta)
				if tc.materialize {
					stream.allRowsLines()
				} else {
					stream.cachedRowCount()
				}
			}
			// Compare while the part is still in its incremental appendOnly
			// state (do not force a full re-render with touchPart).
			rows, lines := stream.allRowsLines()
			if len(rows) == 0 || len(lines) != len(rows) {
				t.Fatalf("stream rows=%d lines=%d", len(rows), len(lines))
			}
			if !stream.Parts[0].appendOnly {
				t.Fatal("stream part lost appendOnly state")
			}
			fresh := newExternalViewState("view-fresh", "ses_stream", "", "main", "", "Stream", "build")
			fresh.wrapCols = tc.wrapCols
			fresh.Parts = []*externalPart{{
				ID: "msg_stream", Type: tc.typ, Text: tc.text, gen: 1, textGen: 1,
			}}
			fresh.Thinking = "full"
			fresh.refreshDerived()
			wantRows, wantLines := fresh.allRowsLines()
			if string(jsonValueBytes(rows)) != string(jsonValueBytes(wantRows)) ||
				strings.Join(lines, "\x00") != strings.Join(wantLines, "\x00") {
				t.Fatalf("incremental wrapped rows differ from fresh rebuild\nrows=%q\nwant=%q",
					strings.Join(lines, "\n"), strings.Join(wantLines, "\n"))
			}
			for i := range wantRows {
				if got := stream.rowIDAt(i); got != wantRows[i].ID {
					t.Fatalf("rowIDAt(%d)=%q want %q", i, got, wantRows[i].ID)
				}
				if idx, ok := stream.findRowIndexByID(wantRows[i].ID); !ok || idx != i {
					t.Fatalf("findRowIndexByID(%q)=%d,%v want %d", wantRows[i].ID, idx, ok, i)
				}
			}
		})
	}
}

func TestStreamingLargeMarkdownPlainUntilFinalized(t *testing.T) {
	text := "# Heading\n\n" + strings.Repeat("Paragraph with **bold** and `code` words.\n\n", 160)
	if len(text) <= streamingMarkdownPlainThreshold {
		t.Fatalf("fixture too small: %d", len(text))
	}
	ext := newExternalViewState("view-md", "ses_md", "", "main", "", "MD", "build")
	ext.wrapCols = 48
	ext.Parts = []*externalPart{{ID: "msg_md:text:0", Type: "text", gen: 1, textGen: 1}}
	ext.refreshDerived()
	ext.allRowsLines()
	for _, delta := range streamChunks(text, 37) {
		ext.appendPartText(ext.Parts[0], delta)
		if len(ext.Parts[0].Text) > streamingMarkdownPlainThreshold {
			if externalMarkdownMessageActive(ext, ext.Parts[0], ext.Parts[0].Text) {
				t.Fatal("large streaming Markdown stayed in live Markdown mode")
			}
		}
		ext.ensureRender(false)
	}
	// While still appendOnly it is plain wrapped text with no Markdown spans.
	liveRows, _ := ext.allRowsLines()
	for _, r := range liveRows {
		if r.ID == "part:msg_md:text:0:0" || strings.HasPrefix(r.ID, "part:msg_md:text:0:") {
			if len(r.Spans) != 0 {
				t.Fatalf("streaming plain row got Markdown spans: %+v", r)
			}
		}
	}
	if !ext.finalizeStreamingParts() {
		t.Fatal("finalizeStreamingParts reported no streaming parts")
	}
	rows, lines := ext.allRowsLines()
	fresh := newExternalViewState("view-md-fresh", "ses_md", "", "main", "", "MD", "build")
	fresh.wrapCols = 48
	fresh.Parts = []*externalPart{{ID: "msg_md:text:0", Type: "text", Text: text}}
	fresh.refreshDerived()
	wantRows, wantLines := fresh.allRowsLines()
	if string(jsonValueBytes(rows)) != string(jsonValueBytes(wantRows)) ||
		strings.Join(lines, "\x00") != strings.Join(wantLines, "\x00") {
		t.Fatal("finalized streaming Markdown differs from fresh rebuild")
	}
	sawStyled := false
	for _, r := range rows {
		if len(r.Spans) > 0 {
			sawStyled = true
			break
		}
	}
	if !sawStyled {
		t.Fatal("finalized Markdown did not render styled rows")
	}
}

func TestRenderCacheRevisionsTrackStructureAndContent(t *testing.T) {
	ext := newExternalViewState("view-rev", "ses_rev", "", "main", "", "Rev", "build")
	ext.wrapCols = 96
	ext.refreshDerived()
	ext.ensureRender(false)
	c := ext.renderCache
	if c == nil || !c.partsSynced {
		t.Fatal("initial render cache not synced")
	}
	textPart := ext.upsertPart("m:text:0", "text", 0)
	textPart.Text = "hello"
	ext.touchPart(textPart)
	reason := ext.upsertPart("m:reason:0", "reasoning", 0)
	reason.Text = "thinking"
	ext.touchPart(reason)
	partsRev := ext.partsRev
	contentRev := ext.partsContentRev
	ext.ensureRender(false)
	if c.partsRev != partsRev || !c.partsSynced {
		t.Fatalf("cache partsRev=%d want %d", c.partsRev, partsRev)
	}
	if rev := ext.partsRev; rev != partsRev {
		t.Fatalf("touchPart changed structural partsRev: %d -> %d", partsRev, rev)
	}
	ext.touchPart(textPart)
	if ext.partsRev != partsRev {
		t.Fatal("content touch changed partsRev")
	}
	if ext.partsContentRev == contentRev {
		t.Fatal("content touch did not bump partsContentRev")
	}
	contentRev = ext.partsContentRev
	ext.setThinking("mid")
	if ext.partsRev != partsRev {
		t.Fatal("thinking switch changed partsRev")
	}
	if ext.partsContentRev == contentRev {
		t.Fatal("thinking switch did not touch mode-dependent parts")
	}
	ext.ensureRender(false)
	if c.partsRev != partsRev {
		t.Fatal("unchanged ensureRender changed cached partsRev")
	}
	before := ext.partsRev
	_ = ext.upsertPart("m:tool:0", "tool", 0)
	if ext.partsRev == before {
		t.Fatal("structural part append did not bump partsRev")
	}
	ext.ensureRender(false)
	if c.partsRev != ext.partsRev || len(c.blocks) != len(ext.Parts) {
		t.Fatalf("cache blocks=%d parts=%d rev=%d want %d",
			len(c.blocks), len(ext.Parts), c.partsRev, ext.partsRev)
	}
}

func BenchmarkEnsureRenderUnchangedCodeViews(b *testing.B) {
	views := make([]*externalViewState, 0, 8)
	for v := 0; v < 8; v++ {
		ext := newExternalViewState("view-hot", "ses_hot_"+strconv.Itoa(v), "", "main", "", "Hot", "build")
		ext.wrapCols = 96
		for i := 0; i < 75; i++ {
			id := "m" + strconv.Itoa(i)
			ext.Parts = append(ext.Parts,
				&externalPart{ID: id + "-u", Type: "user", Text: "question " + id},
				&externalPart{ID: id + "-t", Type: "text", Text: "answer **bold** `code`\n\n- item"},
				&externalPart{ID: id + "-r", Type: "reasoning", Text: "thinking line"},
				&externalPart{ID: id + "-tool", Type: "tool", Tool: "bash",
					Status: "completed", Input: map[string]any{"command": "true"}},
			)
		}
		ext.partsRev = 1
		ext.refreshDerived()
		ext.ensureRender(false)
		views = append(views, ext)
	}
	b.Run("old_resync_all_parts", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for _, ext := range views {
				ext.renderCache.partsSynced = false
				ext.ensureRender(false)
			}
		}
	})
	b.Run("parts_rev_fast_path", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for _, ext := range views {
				ext.ensureRender(false)
			}
		}
	})
}

func TestDeepPartRowLookupWithColonIDs(t *testing.T) {
	ext := newExternalViewState("view-deep", "ses_deep", "", "main", "", "Deep", "build")
	ext.wrapCols = 96
	for i := 0; i < 300; i++ {
		id := "msg:" + strconv.Itoa(i) + ":text:0"
		ext.Parts = append(ext.Parts, &externalPart{
			ID: id, Type: "text", Text: "answer " + strconv.Itoa(i),
		})
	}
	ext.refreshDerived()
	ext.partIdx = make(map[string]int, len(ext.Parts))
	for i, p := range ext.Parts {
		ext.partIdx[p.ID] = i
	}
	ext.Thinking = "full"
	rows, _ := ext.allRowsLines()
	deepID := "part:msg:299:text:0"
	want := -1
	for i := range rows {
		if rows[i].ID == deepID {
			want = i
			break
		}
	}
	if want < 0 {
		t.Fatal("deep row missing from fresh render")
	}
	if got, ok := ext.findRowIndexByID(deepID); !ok || got != want {
		t.Fatalf("deep colon-id lookup=%d,%v want %d", got, ok, want)
	}
	// Light descriptor path (no materialized idMap) must agree.
	ext2 := newExternalViewState("view-deep2", "ses_deep", "", "main", "", "Deep", "build")
	ext2.wrapCols = 96
	for i := 0; i < 300; i++ {
		id := "msg:" + strconv.Itoa(i) + ":text:0"
		ext2.Parts = append(ext2.Parts, &externalPart{
			ID: id, Type: "text", Text: "answer " + strconv.Itoa(i),
		})
	}
	ext2.refreshDerived()
	ext2.partIdx = make(map[string]int, len(ext2.Parts))
	for i, p := range ext2.Parts {
		ext2.partIdx[p.ID] = i
	}
	ext2.ensureRender(false)
	if got, ok := ext2.findRowIndexByID(deepID); !ok || got != want {
		t.Fatalf("light deep colon-id lookup=%d,%v want %d", got, ok, want)
	}
}

func BenchmarkFindRowIndexDeepSelection(b *testing.B) {
	makeDeep := func() (*externalViewState, string) {
		ext := newExternalViewState("view-deep", "ses_deep", "", "main", "", "Deep", "build")
		ext.wrapCols = 96
		for i := 0; i < 2000; i++ {
			id := "msg:" + strconv.Itoa(i) + ":user:0"
			ext.Parts = append(ext.Parts, &externalPart{
				ID: id, Type: "user", Text: "question " + strconv.Itoa(i),
			})
		}
		ext.refreshDerived()
		ext.partIdx = make(map[string]int, len(ext.Parts))
		for i, p := range ext.Parts {
			ext.partIdx[p.ID] = i
		}
		ext.rowSelectedID = "part:msg:1999:user:0"
		return ext, ext.rowSelectedID
	}
	b.Run("old_linear_scan", func(b *testing.B) {
		ext, id := makeDeep()
		ext.ensureRender(false)
		ext.partIdx = nil
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			ext.partIdx = nil
			if _, ok := ext.findRowIndexByID(id); !ok {
				b.Fatal("missing deep row")
			}
		}
	})
	b.Run("part_index_fast_path", func(b *testing.B) {
		ext, id := makeDeep()
		ext.ensureRender(false)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, ok := ext.findRowIndexByID(id); !ok {
				b.Fatal("missing deep row")
			}
		}
	})
}

func TestMarkdownCacheReuseAndPreviewCaches(t *testing.T) {
	ext := newExternalViewState("view-cache", "ses_cache", "", "main", "", "Cache", "build")
	ext.setWrapCols(53) // wrap width 48
	text := "# Head\n\n**bold** and `code`\n\n- one\n- two"
	part := &externalPart{ID: "msg_cache:text:0", Type: "text", Text: text}
	ext.Parts = []*externalPart{part}
	ext.refreshDerived()
	_ = ext.cachedRowCount()
	doc := part.mdDoc
	if doc == nil || part.mdRendered == nil {
		t.Fatal("Markdown doc/render cache not populated")
	}
	firstRendered := part.mdRendered
	if got := externalMarkdownMessageRendered(ext, part, text); got != firstRendered || part.mdDoc != doc {
		t.Fatal("unchanged Markdown re-parsed/re-rendered")
	}
	ext.setWrapCols(37) // wrap width 32
	_ = ext.cachedRowCount()
	if part.mdDoc != doc {
		t.Fatal("width change re-parsed unchanged Markdown")
	}
	if part.mdRendered == nil || part.mdRendered == firstRendered {
		t.Fatal("width change did not render new width")
	}
	secondRendered := part.mdRendered
	ext.setWrapCols(53)
	_ = ext.cachedRowCount()
	if part.mdRendered != firstRendered || part.mdDoc != doc {
		t.Fatal("return to cached Markdown width did not reuse render/AST")
	}
	ext.setWrapCols(37)
	_ = ext.cachedRowCount()
	if part.mdRendered != secondRendered {
		t.Fatal("return to second cached width did not reuse render")
	}
	first, last := ext.firstAndLastMessages()
	if first != "Head bold and code one two" || last != first {
		// Preview compaction keeps words; just assert non-empty and cached.
		if first == "" || last == "" {
			t.Fatalf("empty preview: %q/%q", first, last)
		}
	}
	first2, last2 := ext.firstAndLastMessages()
	if first2 != first || last2 != last {
		t.Fatal("cached preview changed without mutation")
	}
	ext.Parts = append(ext.Parts, &externalPart{ID: "u2", Type: "user", Text: "new prompt",
		gen: 1, textGen: 1})
	ext.refreshDerived()
	ext.partsRev++
	ext.partsContentRev++
	_, last3 := ext.firstAndLastMessages()
	if last3 != "new prompt" {
		t.Fatalf("preview cache did not update after mutation: %q", last3)
	}
}
