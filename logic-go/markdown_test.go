package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mdTestRender(src string, width int) *mdRendered {
	doc := mdParseDocument(src)
	return mdRenderDocument(doc, width)
}

func mdTestText(src string, width int) string {
	return strings.Join(mdTestRender(src, width).Lines, "\n")
}

func mdTestSpanStyle(rend *mdRendered, style string) bool {
	if rend == nil {
		return false
	}
	for _, sp := range rend.Spans {
		if mdStyleHas(sp.Style, style) {
			return true
		}
	}
	return false
}

func mdTestHasLine(rend *mdRendered, needle string) bool {
	if rend == nil {
		return false
	}
	for _, l := range rend.Lines {
		if strings.Contains(l, needle) {
			return true
		}
	}
	return false
}

func TestMarkdownParserHeadingsEmphasisAndInline(t *testing.T) {
	src := "# Title\n\n## Sub *em* **strong** ~~strike~~ and `code`\n\n" +
		"Escaped \\*not em\\* &amp; &#65; &lt;tag&gt;.\n"
	rend := mdTestRender(src, 60)
	if !mdTestHasLine(rend, "Title") || !mdTestHasLine(rend, "Sub em strong strike and code") {
		t.Fatalf("heading/inline render missing: %v", rend.Lines)
	}
	if len(rend.Headings) < 2 || rend.Headings[0].Level != 1 ||
		rend.Headings[0].Anchor != "title" || rend.Headings[1].Anchor != "sub-em-strong-strike-and-code" {
		t.Fatalf("headings/anchors wrong: %+v", rend.Headings)
	}
	if !mdTestSpanStyle(rend, "h1") || !mdTestSpanStyle(rend, "bold") ||
		!mdTestSpanStyle(rend, "italic") || !mdTestSpanStyle(rend, "strike") ||
		!mdTestSpanStyle(rend, "code") {
		t.Fatalf("style spans missing: %+v", rend.Spans)
	}
	if !mdTestHasLine(rend, "Escaped *not em* & A <tag>.") {
		t.Fatalf("escapes/entities wrong: %v", rend.Lines)
	}
	// Setext heading.
	rend = mdTestRender("Setext\n===\n", 40)
	if len(rend.Headings) != 1 || rend.Headings[0].Level != 1 || rend.Headings[0].Text != "Setext" {
		t.Fatalf("setext heading wrong: %+v %v", rend.Headings, rend.Lines)
	}
}

func TestMarkdownParserBlocksListsTasksTablesCodeQuotes(t *testing.T) {
	src := `- one
- two
  - nested
- [x] done
- [ ] todo

1. first
2. second
3. third

Separate list:

3. start three
4. start four

> quoted text
> > nested quote

---

` + "```go\n" + `package main
fmt.Println("hi")
` + "```\n\n" + "    indented code\n\n" +
		"| Name | Count |\n| :--- | ---: |\n| a | 10 |\n| b | 2 |\n"
	rend := mdTestRender(src, 60)
	if len(rend.CodeBlocks) < 2 {
		t.Fatalf("code blocks missing: %+v", rend.CodeBlocks)
	}
	for _, want := range []string{"\u2022 one", "[x] done", "[ ] todo", "nested",
		"1. first", "3. start three", "4. start four", "quoted text",
		"\u2502 nested quote", "package main", "indented code", "Name",
		"Count", "a", "10"} {
		if !mdTestHasLine(rend, want) {
			t.Fatalf("missing rendered text %q in %v", want, rend.Lines)
		}
	}
	if !mdTestSpanStyle(rend, "table-header") || !mdTestSpanStyle(rend, "quote") ||
		!mdTestSpanStyle(rend, "list-marker") || !mdTestSpanStyle(rend, "task-done") ||
		!mdTestSpanStyle(rend, "rule") || !mdTestSpanStyle(rend, "code-block") {
		t.Fatalf("expected block style spans missing: %+v", rend.Spans)
	}
	// Ordered start preserved: no "1. start three".
	for _, l := range rend.Lines {
		if strings.Contains(l, "1. start three") || strings.Contains(l, "2. start three") {
			t.Fatalf("ordered start not honored: %v", rend.Lines)
		}
	}
	// Table alignment right-pads column values by width.
	found := false
	for _, l := range rend.Lines {
		if strings.Contains(l, "10") && strings.Contains(l, "b") && strings.Contains(l, "|") {
			_ = l
		}
		if strings.Contains(l, "a") && strings.Contains(l, " 10") {
			found = true
		}
	}
	if !found {
		t.Fatalf("right-aligned table column not padded: %v", rend.Lines)
	}
}

func TestMarkdownNestedListSpacing(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "ordered nested bullets",
			src:  "1. First\n   - alpha\n   - beta\n2. Second\n   - gamma\n",
			want: "1. First\n\n   \u2022 alpha\n   \u2022 beta\n\n2. Second\n\n   \u2022 gamma",
		},
		{
			name: "nested ordered items",
			src:  "3. Start\n4. Continue\n   1. Nested\n   2. Another\n5. Finish\n",
			want: "3. Start\n4. Continue\n\n   1. Nested\n   2. Another\n\n5. Finish",
		},
		{
			name: "unordered nested item",
			src:  "- one\n  - nested\n- two\n",
			want: "\u2022 one\n\n  \u2022 nested\n\n\u2022 two",
		},
		{
			name: "tight simple list stays compact",
			src:  "1. one\n2. two\n",
			want: "1. one\n2. two",
		},
		{
			name: "loose simple list keeps item gap",
			src:  "1. one\n\n2. two\n",
			want: "1. one\n\n2. two",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mdTestText(tc.src, 60); got != tc.want {
				t.Fatalf("rendered list spacing mismatch:\ngot:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestMarkdownLinksImagesAutolinksAndHTMLSafety(t *testing.T) {
	src := "See [Trich](https://example.invalid/trich), [Top](#sub-title), [Other](other.md#anchor), " +
		"[missing](nope.txt), ![alt text](img.png), <https://example.com/x>, user@example.com, " +
		"and bare https://example.com/bare.\n\n" +
		"## Sub Title\n\n<a href=\"x\">raw</a>\n\n<script>\nlet x = 1;\n</script>\n"
	rend := mdTestRender(src, 80)
	if !mdTestHasLine(rend, "Trich") || !mdTestHasLine(rend, "Top") ||
		!mdTestHasLine(rend, "alt text") || !mdTestHasLine(rend, "https://example.com/x") ||
		!mdTestHasLine(rend, "user@example.com") || !mdTestHasLine(rend, "https://example.com/bare") {
		t.Fatalf("links/images missing: %v", rend.Lines)
	}
	kinds := map[string]bool{}
	bareEmail, bareURL := false, false
	for _, l := range rend.Links {
		kinds[l.Kind] = true
		if l.Href == "mailto:user@example.com" && l.Text == "user@example.com" {
			bareEmail = true
		}
		if l.Href == "https://example.com/bare" && l.Text == "https://example.com/bare" {
			bareURL = true
		}
	}
	if !bareEmail || !bareURL {
		t.Fatalf("bare autolink text/link missing: %+v", rend.Links)
	}
	if !kinds["external"] || !kinds["anchor"] || !kinds["file"] {
		t.Fatalf("link kinds wrong: %+v", rend.Links)
	}
	if len(rend.Anchors) == 0 || rend.Anchors[0].ID != "sub-title" {
		t.Fatalf("anchor missing/wrong: %+v", rend.Anchors)
	}
	if !mdTestSpanStyle(rend, "link") || !mdTestSpanStyle(rend, "html") {
		t.Fatalf("link/html styles missing: %+v", rend.Spans)
	}
	if !mdTestHasLine(rend, "<script>") || !mdTestHasLine(rend, "let x = 1;") {
		t.Fatalf("raw HTML should be literal/muted, got %v", rend.Lines)
	}
}

func TestMarkdownWrapSoftHardBreaksAndCaps(t *testing.T) {
	// Soft break joins with space; hard break (two trailing spaces) starts a line.
	rend := mdTestRender("one two three four five six seven eight\nsoft line\nhard break  \nnext line\n", 24)
	if !mdTestHasLine(rend, "next line") {
		t.Fatalf("hard break missing: %v", rend.Lines)
	}
	joined := strings.Join(rend.Lines, " ")
	if !strings.Contains(joined, "soft line") {
		t.Fatalf("soft break join missing: %v", rend.Lines)
	}
	// Wide input wraps into multiple lines, capped deterministically.
	wide := strings.Repeat("word ", 400)
	rend = mdTestRender(wide, 30)
	if len(rend.Lines) < 5 {
		t.Fatalf("expected wrapped lines, got %d", len(rend.Lines))
	}
	for _, l := range rend.Lines {
		if mdStringWidth(l) > 30 {
			t.Fatalf("line exceeded wrap width: %q", l)
		}
	}
	// Oversized input (line count + byte caps) falls back/truncates safely.
	huge := strings.Repeat("line of markdown text\n", markdownMaxSourceLines+50)
	doc := mdParseDocument(huge)
	rr := mdRenderDocument(doc, 60)
	if !rr.Truncated || len(rr.Lines) > markdownMaxRenderedLines {
		t.Fatalf("line cap not enforced: truncated=%v lines=%d", rr.Truncated, len(rr.Lines))
	}
	long := strings.Repeat("x", markdownMaxSourceLineLen+100)
	rr = mdTestRender(long, 40)
	for _, l := range rr.Lines {
		if len(l) > markdownMaxRenderedLine {
			t.Fatalf("rendered line byte cap exceeded: %d", len(l))
		}
	}
	if !rr.Truncated {
		t.Fatalf("long input not marked truncated")
	}
}

func TestMarkdownHeadingScalesAndSpacerRows(t *testing.T) {
	rend := mdTestRender("# Title\n\nbody\n\n###### Six\n", 40)
	if len(rend.LineScales) != len(rend.Lines) {
		t.Fatalf("line scales not aligned: %d vs %d", len(rend.LineScales), len(rend.Lines))
	}
	title := -1
	six := -1
	for i, l := range rend.Lines {
		if l == "Title" {
			title = i
		}
		if l == "Six" {
			six = i
		}
	}
	if title < 0 || six < 0 {
		t.Fatalf("heading lines missing: %v", rend.Lines)
	}
	if rend.LineScales[title] != 2.0 {
		t.Fatalf("h1 scale = %v, want 2.0", rend.LineScales[title])
	}
	if rend.LineScales[six] != 1.0625 {
		t.Fatalf("h6 scale = %v, want 1.0625", rend.LineScales[six])
	}
	if title+1 >= len(rend.Lines) || rend.Lines[title+1] != "" ||
		rend.LineScales[title+1] != 1.0 {
		t.Fatalf("h1 spacer row missing: %v %v", rend.Lines, rend.LineScales)
	}
	if six+1 >= len(rend.Lines) || rend.Lines[six+1] != "" {
		t.Fatalf("h6 spacer row missing: %v", rend.Lines)
	}
	if body := strings.Join(rend.Lines, "|"); !strings.Contains(body, "|body|") {
		t.Fatalf("body line unexpected: %v", rend.Lines)
	}
	// Scaled headings wrap against width/scale base columns so rendered text
	// stays within the pane width.
	long := mdTestRender("# "+strings.Repeat("word ", 20)+"\n", 40)
	for i, l := range long.Lines {
		if l == "" {
			continue
		}
		scale := long.LineScales[i]
		if float64(mdStringWidth(l))*scale > 40.0001 {
			t.Fatalf("scaled heading line exceeds width: %q width=%d scale=%v",
				l, mdStringWidth(l), scale)
		}
	}
}

func TestMarkdownMalformedAndFallbackRendering(t *testing.T) {
	// Unclosed fence consumes rest safely, malformed links are literal.
	rend := mdTestRender("```go\nunclosed fence\n[bad link(\n", 40)
	if !mdTestHasLine(rend, "unclosed fence") || !mdTestHasLine(rend, "[bad link(") {
		t.Fatalf("malformed input render wrong: %v", rend.Lines)
	}
	fb := mdRenderFallback("fallback", "too_large", "big.md", []string{"plain line"}, 40)
	if !mdTestHasLine(fb, "plain line") || !mdTestHasLine(fb, "too_large") {
		t.Fatalf("fallback render wrong: %v", fb.Lines)
	}
	bin := mdRenderFallback("fallback", "binary_file", "bin.md", nil, 40)
	if len(bin.Lines) == 0 || !strings.Contains(bin.Lines[0], "binary_file") {
		t.Fatalf("binary fallback wrong: %v", bin.Lines)
	}
}

func newMarkdownTestService(t *testing.T, work, role string) (*contextService, *saveAsCaptureIO) {
	t.Helper()
	ioc := &saveAsCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-markdown-"+role, role, 8)
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"` + role + `"}`)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	svc.fileWatchIntervalMs = 0
	return svc, ioc
}

func markdownActiveEntry(t *testing.T, r map[string]any) map[string]any {
	t.Helper()
	v := viewOf(r)
	layout, _ := v["layout"].(map[string]any)
	if layout == nil {
		t.Fatalf("missing layout: %v", r)
	}
	focus, _ := layout["focus"].(string)
	views, _ := v["views"].([]any)
	for _, it := range views {
		sv, _ := it.(map[string]any)
		if sv != nil && sv["id"] == focus {
			return sv
		}
	}
	if len(views) > 0 {
		sv, _ := views[0].(map[string]any)
		return sv
	}
	t.Fatalf("no view entry: %v", r)
	return nil
}

func TestMarkdownViewServiceOpenRenderEditReadOnly(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "samples"), 0o755); err != nil {
		t.Fatal(err)
	}
	sample := "# Sample\n\n- item [Link](https://example.invalid/x)\n"
	if err := os.WriteFile(filepath.Join(work, "samples", "sample.md"), []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newMarkdownTestService(t, work, "edit")
	defer svc.closeAsync()

	// Dir open Enter-style (no editable flag) renders markdown.
	dirID := ""
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"samples","replace":true}`); r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	} else if v := viewOf(r); v != nil {
		dirID = v["active_view"].(string)
	}
	_ = dirID
	// Move cursor to sample.md (sorted by time-desc; deterministic find index).
	rec := svc.vm.byDirPath["samples"]
	for i, row := range dirDisplayRows(rec.Dir) {
		if row.ID == "file:sample.md" || strings.Contains(row.Text, "sample.md") {
			_ = i
			// select by moving from current to target via dir select index.
			r := saveAsCall(t, svc, ioc, `{"v":1,"id":"sel","op":"dir","action":"select","index":`+mdItoa(i)+`,"view":"`+rec.ID+`"}`)
			if r["ok"] != true {
				t.Fatalf("select failed: %v", r)
			}
			break
		}
	}
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"dir","action":"open","replace":true,"view":"`+rec.ID+`"}`)
	if r["ok"] != true {
		t.Fatalf("dir open markdown failed: %v", r)
	}
	entry := markdownActiveEntry(t, r)
	if entry["kind"] != viewKindMarkdown || entry["editable"] != false {
		t.Fatalf("expected read-only markdown view, got %v", entry)
	}
	if title, _ := entry["title"].(string); title != "Rich: sample.md" {
		t.Fatalf("title wrong: %q", title)
	}
	md, _ := entry["markdown"].(map[string]any)
	if md == nil || md["status"] != "ok" || md["read_only"] != true {
		t.Fatalf("markdown payload wrong: %v", entry)
	}
	lines, _ := entry["lines"].([]any)
	joined := ""
	for _, l := range lines {
		joined += l.(string) + "\n"
	}
	if !strings.Contains(joined, "Sample") || !strings.Contains(joined, "item Link") {
		t.Fatalf("rendered lines missing content: %q", joined)
	}
	if spans, _ := md["spans"].([]any); len(spans) == 0 {
		t.Fatalf("expected style spans: %v", md)
	}
	scales, _ := md["line_scales"].([]any)
	if len(scales) != len(lines) || len(scales) == 0 {
		t.Fatalf("line_scales length wrong: %d vs lines %d", len(scales), len(lines))
	}
	if first, _ := scales[0].(float64); first != 2.0 {
		t.Fatalf("expected first heading scale 2.0, got %v", scales[0])
	}
	if links, _ := md["links"].([]any); len(links) != 1 {
		t.Fatalf("expected one link: %v", md)
	}
	viewID := entry["id"].(string)

	// Read-only typing/undo/save/apply rejected with read_only_view and no seq.
	seqBefore := svc.seq
	for _, line := range []string{
		`{"v":1,"id":"type","op":"apply","event":["type","x"]}`,
		`{"v":1,"id":"undo","op":"apply","event":["key","C-x u"]}`,
		`{"v":1,"id":"save","op":"save"}`,
	} {
		rr := saveAsCall(t, svc, ioc, line)
		if rr["ok"] != false || rr["code"] != "read_only_view" {
			t.Fatalf("expected read_only_view for %s got %v", line, rr)
		}
	}
	if svc.seq != seqBefore {
		t.Fatalf("read-only rejected ops bumped seq %d -> %d", seqBefore, svc.seq)
	}

	// e/edit switches to editable source buffer.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"markdown","action":"edit","view":"`+viewID+`"}`)
	if r["ok"] != true || r["kind"] != viewKindEditable || r["path"] != "samples/sample.md" {
		t.Fatalf("markdown edit failed: %v", r)
	}
	editID := r["view_id"].(string)
	entry = markdownActiveEntry(t, r)
	if entry["kind"] != viewKindEditable || entry["editable"] != true {
		t.Fatalf("edit did not land on editable view: %v", entry)
	}

	// Dirty edit then render current buffer (rich) reflects unsaved text and
	// preserves edits when returning with edit.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ins","op":"apply","event":["type","UNSAVED "]}`)
	if r["ok"] != true {
		t.Fatalf("insert failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rich","op":"markdown","action":"render"}`)
	if r["ok"] != true || r["kind"] != viewKindMarkdown {
		t.Fatalf("rich render failed: %v", r)
	}
	entry = markdownActiveEntry(t, r)
	lines, _ = entry["lines"].([]any)
	joined = ""
	for _, l := range lines {
		joined += l.(string) + "\n"
	}
	if !strings.Contains(joined, "UNSAVED") {
		t.Fatalf("render from edited buffer did not include unsaved text: %q", joined)
	}
	richID := entry["id"].(string)
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"back","op":"markdown","action":"edit","view":"`+richID+`"}`)
	if r["ok"] != true || r["view_id"] != editID {
		t.Fatalf("edit should reuse existing editable view/buffer: %v (want %s)", r, editID)
	}
	entry = markdownActiveEntry(t, r)
	b, _ := entry["buffer"].(map[string]any)
	if b == nil || !strings.Contains(b["text"].(string), "UNSAVED") || entry["modified"] != true {
		t.Fatalf("unsaved edit lost after roundtrip: %v", entry)
	}
}

func TestMarkdownViewServiceLinksAnchorsRestoreAndWatch(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	long := "# Top\n\n" + strings.Repeat("paragraph line\n\n", 30) + "## Deep Section\n\nbody\n"
	if err := os.WriteFile(filepath.Join(work, "docs", "long.md"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "docs", "other.md"), []byte("# Other\n\nother body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "docs", "plain.txt"), []byte("plain file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	links := "# Links\n\n[Deep](#deep-section) [Ext](https://example.invalid/x) [Md](other.md) [Txt](plain.txt) [Bad](../../escape.md) [Missing](missing.md)\n\n## Deep Section\n\nbody\n"
	if err := os.WriteFile(filepath.Join(work, "docs", "links.md"), []byte(links), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newMarkdownTestService(t, work, "edit")
	defer svc.closeAsync()

	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"markdown","action":"open","path":"docs/links.md","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("markdown open failed: %v", r)
	}
	viewID := r["view_id"].(string)

	// Anchor click jumps within document (deep section link at index 0).
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"l0","op":"markdown-link","action":"activate","view":"`+viewID+`","index":0}`)
	if r["ok"] != true || r["action"] != "anchor" || r["target_line"].(float64) <= 0 {
		t.Fatalf("anchor jump failed: %v", r)
	}
	// External URL returns structured external action without state mutation.
	seqBefore := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"l1","op":"markdown-link","action":"activate","view":"`+viewID+`","index":1}`)
	if r["ok"] != true || r["action"] != "external" || r["scheme"] != "https" ||
		r["url"] != "https://example.invalid/x" {
		t.Fatalf("external link failed: %v", r)
	}
	if svc.seq != seqBefore {
		t.Fatalf("external activation bumped seq")
	}
	// Relative markdown link renders target markdown view.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"l2","op":"markdown-link","action":"activate","view":"`+viewID+`","index":2}`)
	if r["ok"] != true || r["action"] != "open-markdown" || r["opened_view_id"] == "" {
		t.Fatalf("relative markdown link failed: %v", r)
	}
	otherID := r["opened_view_id"].(string)
	// Go back to links view, open editable text target.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"back","op":"focus","view":"`+viewID+`"}`)
	// link index on links view still 3 (fresh rendered).
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"l3","op":"markdown-link","action":"activate","view":"`+viewID+`","index":3}`)
	if r["ok"] != true || r["action"] != "open-file" || r["kind"] != "file" {
		t.Fatalf("relative editable link failed: %v", r)
	}
	entry := markdownActiveEntry(t, r)
	if entry["kind"] != viewKindEditable {
		t.Fatalf("file link did not open editable: %v", entry)
	}
	// Escape/missing links return safe structured errors no mutation.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"focus-links","op":"focus","view":"`+viewID+`"}`)
	seqBefore = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"l4","op":"markdown-link","action":"activate","view":"`+viewID+`","index":4}`)
	if r["ok"] != false || r["code"] != "link_escape" {
		t.Fatalf("escaping link expected link_escape, got %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"l5","op":"markdown-link","action":"activate","view":"`+viewID+`","index":5}`)
	if r["ok"] != false || r["code"] != "link_not_found" {
		t.Fatalf("missing link expected link_not_found, got %v", r)
	}
	if svc.seq != seqBefore {
		t.Fatalf("rejected link ops bumped seq")
	}

	// Restore: markdown view restored from path, re-rendered, no raw content in file.
	rf := svc.buildRestoreFile()
	foundMD := false
	for _, rv := range rf.Views {
		if rv.Kind == viewKindMarkdown {
			foundMD = true
			if rv.Markdown == nil || rv.Markdown.SourcePath == "" {
				t.Fatalf("restore markdown missing source path: %+v", rv)
			}
		}
	}
	if !foundMD {
		t.Fatalf("restore file dropped markdown view")
	}
	data, err := encodeRestoreFile(rf)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "other body") || strings.Contains(string(data), "Links") {
		t.Fatalf("restore file leaked markdown rendered/source content")
	}

	// Watch flags changed source without silently reloading it: stale rendered
	// content stays visible/authoritative and additive modified_on_disk is set.
	svc.fileWatchIntervalMs = 1000
	rec := svc.vm.byID[viewID]
	beforeRev := rec.Markdown.Revision
	beforeContentRev := rec.contentRev
	beforeSeq := svc.seq
	beforePublishes := svc.fileWatchPublishes
	if err := os.WriteFile(filepath.Join(work, "docs", "links.md"), []byte("# Changed\n\nnew text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect changed source")
	}
	if rec.Markdown.Revision != beforeRev {
		t.Fatalf("markdown watch bumped revision for stale content: %d -> %d", beforeRev, rec.Markdown.Revision)
	}
	if rec.contentRev != beforeContentRev {
		t.Fatalf("markdown watch bumped content_revision for stale content: %d -> %d", beforeContentRev, rec.contentRev)
	}
	if !rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "changed" ||
		rec.Markdown.DiskReason != "source_changed" {
		t.Fatalf("markdown watch flag wrong: %+v", rec.Markdown)
	}
	if !mdTestHasLine(rec.Markdown.renderedFor(80), "Links") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "Changed") {
		t.Fatalf("markdown watch did not keep stale rendered content: %v", rec.Markdown.renderedFor(80).Lines)
	}
	sv := markdownSurfaceViewByID(t, svc, viewID)
	if !sv.ModifiedOnDisk || sv.Markdown["modified_on_disk"] != true ||
		sv.Markdown["disk_status"] != "changed" || sv.Markdown["disk_reason"] != "source_changed" || sv.Markdown["status"] != "ok" {
		t.Fatalf("markdown surface not flagged modified_on_disk: %+v", sv)
	}
	if sv.ContentRevision != beforeContentRev {
		t.Fatalf("markdown surface content_revision changed on stale flag: %d -> %d", beforeContentRev, sv.ContentRevision)
	}
	if svc.seq != beforeSeq+1 || svc.fileWatchPublishes != beforePublishes+1 {
		t.Fatalf("markdown watch publish counters wrong: seq %d->%d publishes %d->%d",
			beforeSeq, svc.seq, beforePublishes, svc.fileWatchPublishes)
	}
	// Repeated unchanged tick is a no-op (no publish/seq/revision churn).
	seqAfterScan := svc.seq
	pubAfterScan := svc.fileWatchPublishes
	if svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch re-fired on unchanged flagged source")
	}
	if svc.seq != seqAfterScan || svc.fileWatchPublishes != pubAfterScan {
		t.Fatalf("unchanged flagged scan churned seq/publishes")
	}
	// Explicit markdown reload re-renders the changed source and clears flag.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"mdrel","op":"markdown","action":"reload","view":"`+viewID+`"}`)
	if r["ok"] != true || r["reverted"] != true || r["reloaded"] != true || r["modified_on_disk"] != false {
		t.Fatalf("markdown reload failed: %v", r)
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "ok" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "Changed") {
		t.Fatalf("markdown reload did not clear flag/rerender: %+v %v", rec.Markdown, rec.Markdown.renderedFor(80).Lines)
	}
	if rec.Markdown.Revision <= beforeRev || rec.contentRev <= beforeContentRev {
		t.Fatalf("markdown reload did not bump revision/content_revision")
	}
	sv = markdownSurfaceViewByID(t, svc, viewID)
	if sv.ModifiedOnDisk || sv.Markdown["modified_on_disk"] != nil || sv.Markdown["disk_status"] != nil {
		t.Fatalf("markdown reload did not clear surface flag: %+v", sv)
	}
	// Revert-buffer command on markdown reloads disk content and clears flag.
	if err := os.WriteFile(filepath.Join(work, "docs", "links.md"), []byte("# Reverted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not flag second change")
	}
	if !rec.Markdown.ModifiedOnDisk || !mdTestHasLine(rec.Markdown.renderedFor(80), "Changed") {
		t.Fatalf("markdown watch second change stale flag wrong: %+v", rec.Markdown)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rev","op":"revert-buffer","view":"`+viewID+`"}`)
	if r["ok"] != true || r["reverted"] != true || r["reloaded"] != true || r["modified_on_disk"] != false {
		t.Fatalf("markdown revert failed: %v", r)
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "ok" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "Reverted") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "Changed") {
		t.Fatalf("markdown revert did not clear flag/reload: %+v %v", rec.Markdown, rec.Markdown.renderedFor(80).Lines)
	}
	_ = otherID
}

// markdownSurfaceViewByID builds the current legacy view snapshot and returns
// the surface entry for viewID (used to assert additive modified_on_disk on the
// top-level ServiceViewEntry as host clients receive it).
func markdownSurfaceViewByID(t *testing.T, svc *contextService, viewID string) *SurfaceView {
	t.Helper()
	snap := svc.makeSnapshot(nil)
	v := svc.snapView(&snap)
	for i := range v.Views {
		if v.Views[i].ID == viewID {
			return &v.Views[i]
		}
	}
	t.Fatalf("view %s missing from snapshot: %+v", viewID, v.Views)
	return nil
}

func TestMarkdownViewServiceSamplesOrdinaryFallback(t *testing.T) {
	work := t.TempDir()
	samples := t.TempDir()
	samplesAbs := dirCanonicalAbsPath(samples)
	if err := os.WriteFile(filepath.Join(samples, "sample.md"), []byte("# Samples\n\n[out](https://example.invalid/x)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(samples, "bin.md"), []byte("a\x00b\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(samples, "big.md"), []byte(strings.Repeat("a\n", markdownMaxSourceBytes/2+10)), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newMarkdownTestService(t, work, "edit")
	defer svc.closeAsync()
	// External samples Dir opens as an ordinary absolute Dir view.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"s","op":"samples-open","dir":"`+samples+`","replace":true}`); r["ok"] != true {
		t.Fatalf("samples-open failed: %v", r)
	}
	sampleDir := svc.vm.byDirPath[samplesAbs]
	if sampleDir == nil {
		t.Fatalf("samples dir view missing: %v", svc.vm.byDirPath)
	}
	rowList := dirDisplayRows(sampleDir.Dir)
	targetIdx := -1
	for i, row := range rowList {
		if strings.Contains(row.Text, "sample.md") {
			targetIdx = i
		}
	}
	if targetIdx < 0 {
		t.Fatalf("sample.md row missing: %v", rowList)
	}
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"sel","op":"dir","action":"select","index":`+mdItoa(targetIdx)+`,"view":"`+sampleDir.ID+`"}`); r["ok"] != true {
		t.Fatalf("select sample failed: %v", r)
	}
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"dir","action":"open","replace":true,"view":"`+sampleDir.ID+`"}`)
	if r["ok"] != true {
		t.Fatalf("open sample markdown failed: %v", r)
	}
	entry := markdownActiveEntry(t, r)
	if entry["kind"] != viewKindMarkdown || entry["editable"] != false {
		t.Fatalf("sample markdown not rendered: %v", entry)
	}
	pathStr, _ := entry["markdown"].(map[string]any)["source_path"].(string)
	if pathStr != samplesAbs+"/sample.md" {
		t.Fatalf("source path = %q, want ordinary absolute %q", pathStr, samplesAbs+"/sample.md")
	}
	// Dir e/editable flag opens editable source even for markdown.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"dirback","op":"open-dir","path":".","replace":true}`); r["ok"] != true {
		t.Fatalf("open-dir back failed: %v", r)
	}
	// Direct markdown open on binary/oversized fallback safe.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"bin","op":"markdown","action":"open","path":"`+samplesAbs+`/bin.md","replace":true}`)
	if r["ok"] != true || r["status"] != "fallback" || r["reason"] != "binary_file" {
		t.Fatalf("binary fallback wrong: %v", r)
	}
	entry = markdownActiveEntry(t, r)
	lines, _ := entry["lines"].([]any)
	joined := ""
	for _, l := range lines {
		joined += l.(string) + "\n"
	}
	if strings.Contains(joined, "a\x00b") || !strings.Contains(joined, "binary_file") {
		t.Fatalf("binary content leaked or fallback missing: %q", joined)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"big","op":"markdown","action":"open","path":"`+samplesAbs+`/big.md","replace":true}`)
	if r["ok"] != true || r["status"] != "fallback" || r["reason"] != "too_large" || r["truncated"] != true {
		t.Fatalf("oversized fallback wrong: %v", r)
	}
}

func TestMarkdownParserMathEntitiesAlignmentDeterminism(t *testing.T) {
	src := "Inline \\(a+b\\) math and $$c=d$$ display.\n\n" +
		"Entities &copy; &#x41; &#65; &unknown; escapes \\# \\*lit\\*.\n\n" +
		"| L | C | R |\n| :--- | :---: | ---: |\n| a | b | c |\n"
	r1 := mdTestRender(src, 60)
	r2 := mdTestRender(src, 60)
	if len(r1.Lines) != len(r2.Lines) || len(r1.Spans) != len(r2.Spans) ||
		len(r1.Links) != len(r2.Links) || len(r1.Headings) != len(r2.Headings) {
		t.Fatalf("render not deterministic: %v vs %v", r1.Lines, r2.Lines)
	}
	for i := range r1.Lines {
		if r1.Lines[i] != r2.Lines[i] {
			t.Fatalf("line %d differs: %q vs %q", i, r1.Lines[i], r2.Lines[i])
		}
	}
	if !mdTestSpanStyle(r1, "math") {
		t.Fatalf("math style missing: %+v", r1.Spans)
	}
	joined := strings.Join(r1.Lines, "\n")
	if !strings.Contains(joined, "a+b") || !strings.Contains(joined, "c=d") ||
		!strings.Contains(joined, "\u00a9 A A &unknown; escapes # *lit*.") {
		t.Fatalf("math/entities/escapes wrong: %q", joined)
	}
	if !mdTestSpanStyle(r1, "table-header") || !mdTestSpanStyle(r1, "table-cell") {
		t.Fatalf("table styles missing: %+v", r1.Spans)
	}
	// Center cell padded on both sides; right cell right aligned.
	foundC := false
	for _, l := range r1.Lines {
		if strings.Contains(l, "\u2502 b \u2502") {
			foundC = true
		}
	}
	if !foundC {
		t.Fatalf("center-aligned cell missing: %v", r1.Lines)
	}
	// Deterministic across widths and fallback render.
	for _, w := range []int{20, 30, 120} {
		a := mdTestRender(strings.Repeat("# Heading\n\n- item with some words\n", 8), w)
		b := mdTestRender(strings.Repeat("# Heading\n\n- item with some words\n", 8), w)
		if strings.Join(a.Lines, "\n") != strings.Join(b.Lines, "\n") {
			t.Fatalf("width %d render non-deterministic", w)
		}
	}
}

func TestMarkdownViewRangePointDirEditableAndRestoreFallback(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	sample := "# Restore Me\n\nbody line one\n\nbody line two\n"
	if err := os.WriteFile(filepath.Join(work, "docs", "restore.md"), []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "docs", "plain.txt"), []byte("plain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newMarkdownTestService(t, work, "edit")
	defer svc.closeAsync()

	// open-file keeps editable-buffer semantics for legacy/editor callers;
	// explicit markdown open renders, and view-range returns bounded lines.
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"of","op":"open-file","path":"docs/restore.md","replace":true}`)
	if r["ok"] != true || markdownActiveEntry(t, r)["kind"] != viewKindEditable {
		t.Fatalf("open-file markdown should remain editable: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"mdopen","op":"markdown","action":"open","path":"docs/restore.md","replace":true}`)
	if r["ok"] != true || r["kind"] != viewKindMarkdown {
		t.Fatalf("markdown open did not render: %v", r)
	}
	viewID := r["view_id"].(string)
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"vr","op":"view-range","view":"`+viewID+`","start_line":0,"count":3}`)
	if r["ok"] != true || r["kind"] != viewKindMarkdown {
		t.Fatalf("markdown view-range failed: %v", r)
	}
	lines, _ := r["lines"].([]any)
	if len(lines) == 0 || !strings.Contains(lines[0].(string), "Restore Me") {
		t.Fatalf("markdown view-range lines wrong: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"vp","op":"view-point","view":"`+viewID+`","line":1,"col":2}`)
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("markdown view-point expected read_only_view: %v", r)
	}

	// Dir open with editable:true opens source; without it renders markdown.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"docs","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("open-dir docs failed: %v", r)
	}
	dirID := svc.vm.byDirPath["docs"].ID
	rows := dirDisplayRows(svc.vm.byDirPath["docs"].Dir)
	targetIdx := -1
	for i, row := range rows {
		if strings.Contains(row.Text, "restore.md") {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		t.Fatalf("restore.md row missing: %v", rows)
	}
	saveAsCall(t, svc, ioc, `{"v":1,"id":"sel","op":"dir","action":"select","index":`+mdItoa(targetIdx)+`,"view":"`+dirID+`"}`)
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir-e","op":"dir","action":"open","editable":true,"replace":true,"view":"`+dirID+`"}`)
	if r["ok"] != true {
		t.Fatalf("dir editable open failed: %v", r)
	}
	entry := markdownActiveEntry(t, r)
	if entry["kind"] != viewKindEditable || !strings.Contains(entry["buffer"].(map[string]any)["name"].(string), "restore.md") {
		t.Fatalf("dir editable flag did not open editable source: %v", entry)
	}
	// Return to Dir and Enter renders markdown.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dirback","op":"open-dir","path":"docs","replace":true}`)
	saveAsCall(t, svc, ioc, `{"v":1,"id":"sel2","op":"dir","action":"select","index":`+mdItoa(targetIdx)+`,"view":"`+dirID+`"}`)
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir-enter","op":"dir","action":"open","replace":true,"view":"`+dirID+`"}`)
	if r["ok"] != true {
		t.Fatalf("dir enter failed: %v", r)
	}
	entry = markdownActiveEntry(t, r)
	if entry["kind"] != viewKindMarkdown {
		t.Fatalf("dir Enter did not render markdown: %v", entry)
	}

	// Restore save stores only source path (no raw content), and restore load
	// re-renders the source; missing source becomes a safe fallback. Use a
	// fresh service with only the markdown view open (no editable buffer).
	svcR, iocR := newMarkdownTestService(t, work, "edit")
	defer svcR.closeAsync()
	rOpen := saveAsCall(t, svcR, iocR, `{"v":1,"id":"r-open","op":"markdown","action":"open","path":"docs/restore.md","replace":true}`)
	if rOpen["ok"] != true {
		t.Fatalf("restore fixture open markdown failed: %v", rOpen)
	}
	restoredID := rOpen["view_id"].(string)
	rf := svcR.buildRestoreFile()
	encoded, err := encodeRestoreFile(rf)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "body line one") {
		t.Fatalf("restore file persisted markdown source text")
	}
	svc2, ioc2 := newMarkdownTestService(t, work, "edit")
	defer svc2.closeAsync()
	if err := svc2.applyRestoreBytes(encoded); err != nil {
		t.Fatalf("restore markdown load failed: %v", err)
	}
	_ = ioc2
	rec := svc2.vm.byID[restoredID]
	if rec == nil || rec.Kind != viewKindMarkdown || rec.Markdown == nil || rec.Markdown.Status != "ok" {
		t.Fatalf("restored markdown view wrong: %+v", rec)
	}
	if !mdTestHasLine(rec.Markdown.renderedFor(80), "body line two") {
		t.Fatalf("restored markdown not rendered: %v", rec.Markdown.renderedFor(80).Lines)
	}
	if err := os.Remove(filepath.Join(work, "docs", "restore.md")); err != nil {
		t.Fatal(err)
	}
	svc3, _ := newMarkdownTestService(t, work, "edit")
	defer svc3.closeAsync()
	if err := svc3.applyRestoreBytes(encoded); err != nil {
		t.Fatalf("restore markdown missing-source load should fallback not fail: %v", err)
	}
	rec3 := svc3.vm.byID[restoredID]
	if rec3 == nil || rec3.Markdown == nil || rec3.Markdown.Status != "missing" {
		t.Fatalf("missing restored markdown fallback wrong: %+v", rec3)
	}
	if !mdTestHasLine(rec3.Markdown.renderedFor(80), "file_not_found") {
		t.Fatalf("missing markdown fallback message missing: %v", rec3.Markdown.renderedFor(80).Lines)
	}

	// Watch flags changed/deleted/recreated sources as modified_on_disk while
	// keeping the stale rendered content; explicit reload/revert applies the
	// current disk state and clears the flag. restore.md was removed earlier
	// above, so observe that deletion first for a deterministic transition.
	svc.fileWatchIntervalMs = 1000
	rec1 := svc.vm.byID[viewID]
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect deleted source")
	}
	if !rec1.Markdown.ModifiedOnDisk || rec1.Markdown.DiskStatus != "deleted" ||
		rec1.Markdown.DiskReason != "file_not_found" || rec1.Markdown.Status != "ok" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "Restore Me") ||
		mdTestHasLine(rec1.Markdown.renderedFor(80), "file_not_found") {
		t.Fatalf("markdown watch delete flag/stale content wrong: %+v", rec1.Markdown)
	}
	if err := os.WriteFile(filepath.Join(work, "docs", "restore.md"), []byte("# Watch V2\n\nnew watch body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect recreated source")
	}
	if !rec1.Markdown.ModifiedOnDisk || rec1.Markdown.DiskStatus != "recreated" ||
		rec1.Markdown.Status != "ok" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "Restore Me") ||
		mdTestHasLine(rec1.Markdown.renderedFor(80), "Watch V2") {
		t.Fatalf("markdown watch recreate flag/stale content wrong: %+v", rec1.Markdown)
	}
	if err := os.Remove(filepath.Join(work, "docs", "restore.md")); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect second deleted source")
	}
	if !rec1.Markdown.ModifiedOnDisk || rec1.Markdown.DiskStatus != "deleted" ||
		rec1.Markdown.DiskReason != "file_not_found" || rec1.Markdown.Status != "ok" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "Restore Me") ||
		mdTestHasLine(rec1.Markdown.renderedFor(80), "file_not_found") {
		t.Fatalf("markdown watch delete flag/stale content wrong: %+v", rec1.Markdown)
	}
	if err := os.WriteFile(filepath.Join(work, "docs", "restore.md"), []byte("# Watch Recreated\n\nfresh body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect recreated source")
	}
	if !rec1.Markdown.ModifiedOnDisk || rec1.Markdown.DiskStatus != "recreated" ||
		rec1.Markdown.DiskReason != "source_recreated" || rec1.Markdown.Status != "ok" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "Restore Me") ||
		mdTestHasLine(rec1.Markdown.renderedFor(80), "Watch Recreated") {
		t.Fatalf("markdown watch recreate flag/stale content wrong: %+v", rec1.Markdown)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"mdrel2","op":"markdown","action":"reload","view":"`+viewID+`"}`)
	if r["ok"] != true || r["modified_on_disk"] != false {
		t.Fatalf("markdown reload after recreate failed: %v", r)
	}
	if rec1.Markdown.ModifiedOnDisk || rec1.Markdown.Status != "ok" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "Watch Recreated") {
		t.Fatalf("markdown reload did not apply recreated source: %+v", rec1.Markdown)
	}
	if err := os.Remove(filepath.Join(work, "docs", "restore.md")); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() || !rec1.Markdown.ModifiedOnDisk || rec1.Markdown.DiskStatus != "deleted" {
		t.Fatalf("markdown watch did not re-flag deleted source: %+v", rec1.Markdown)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rev2","op":"revert-buffer","view":"`+viewID+`"}`)
	if r["ok"] != true || r["reverted"] != true || r["modified_on_disk"] != false || r["status"] != "missing" {
		t.Fatalf("markdown revert missing failed: %v", r)
	}
	if rec1.Markdown.ModifiedOnDisk || rec1.Markdown.Status != "missing" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "file_not_found") {
		t.Fatalf("markdown revert missing fallback wrong: %+v", rec1.Markdown)
	}
}

func TestMarkdownWatchModifiedOnDiskLifecycleNoChurnAndSourceMatch(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "docs", "watch.md")
	if err := os.WriteFile(path, []byte("# Original\n\noriginal body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newMarkdownTestService(t, work, "edit")
	defer svc.closeAsync()
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"markdown","action":"open","path":"docs/watch.md","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("markdown open failed: %v", r)
	}
	viewID := r["view_id"].(string)
	rec := svc.vm.byID[viewID]
	svc.fileWatchIntervalMs = 1000

	capLog, cerr := startStressStderrCapture()
	if cerr != nil {
		t.Fatal(cerr)
	}
	logDone := false
	finishLogs := func() string {
		if logDone {
			return ""
		}
		logDone = true
		return capLog.finish()
	}
	defer func() { _ = finishLogs() }()

	baseRev := rec.Markdown.Revision
	baseContentRev := rec.contentRev
	seq0 := svc.seq
	pub0 := svc.fileWatchPublishes
	// Clean unchanged tick is a no-op.
	if svc.scanMarkdownWatch() {
		t.Fatalf("unchanged markdown source flagged")
	}
	if svc.seq != seq0 || svc.fileWatchPublishes != pub0 ||
		rec.Markdown.Revision != baseRev || rec.contentRev != baseContentRev {
		t.Fatalf("unchanged markdown scan churned state")
	}
	// Subscribe after the initial quiet state; watcher updates carry the flag.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sub","op":"subscribe","since_seq":`+mdItoa(svc.seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}
	if err := os.WriteFile(path, []byte("# Changed\n\nchanged body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not flag changed source")
	}
	if rec.Markdown.Revision != baseRev || rec.contentRev != baseContentRev ||
		rec.Markdown.Status != "ok" || !rec.Markdown.ModifiedOnDisk ||
		rec.Markdown.DiskStatus != "changed" || rec.Markdown.DiskReason != "source_changed" {
		t.Fatalf("markdown changed state wrong: %+v", rec.Markdown)
	}
	if !mdTestHasLine(rec.Markdown.renderedFor(80), "Original") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "Changed") {
		t.Fatalf("stale rendered content not preserved: %v", rec.Markdown.renderedFor(80).Lines)
	}
	sv := markdownSurfaceViewByID(t, svc, viewID)
	if !sv.ModifiedOnDisk || sv.Markdown["modified_on_disk"] != true || sv.ContentRevision != baseContentRev {
		t.Fatalf("top-level ServiceViewEntry flag wrong: %+v", sv)
	}
	if svc.seq != seq0+1 || svc.fileWatchPublishes != pub0+1 {
		t.Fatalf("watcher transition publish counters wrong: seq %d->%d pub %d->%d",
			seq0, svc.seq, pub0, svc.fileWatchPublishes)
	}
	deadline := time.Now().Add(2 * time.Second)
	var update []byte
	for {
		ioc.mu.Lock()
		for _, ev := range ioc.events {
			if strings.Contains(string(ev), `"event":"update"`) &&
				strings.Contains(string(ev), `"type":"event"`) &&
				strings.Contains(string(ev), `"modified_on_disk":true`) &&
				strings.Contains(string(ev), viewID) {
				update = ev
				break
			}
		}
		ioc.mu.Unlock()
		if len(update) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(update) == 0 {
		t.Fatalf("markdown watcher did not publish subscriber update with modified_on_disk")
	}

	// Repeated unchanged tick and further edits while already flagged do not
	// churn publishes/seq/revision or logs.
	seqFlag := svc.seq
	pubFlag := svc.fileWatchPublishes
	if svc.scanMarkdownWatch() {
		t.Fatalf("flagged unchanged source re-fired")
	}
	if err := os.WriteFile(path, []byte("# Changed Again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if svc.scanMarkdownWatch() {
		t.Fatalf("already-flagged source re-published")
	}
	if svc.seq != seqFlag || svc.fileWatchPublishes != pubFlag ||
		rec.Markdown.Revision != baseRev || rec.contentRev != baseContentRev {
		t.Fatalf("flagged scan churned state")
	}

	// Delete -> deterministic deleted state keeping stale content.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not flag deleted source")
	}
	if !rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "deleted" ||
		rec.Markdown.DiskReason != "file_not_found" || rec.Markdown.Status != "ok" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "Original") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "file_not_found") {
		t.Fatalf("markdown deleted state wrong: %+v", rec.Markdown)
	}
	seqDel := svc.seq
	pubDel := svc.fileWatchPublishes
	if svc.scanMarkdownWatch() || svc.seq != seqDel || svc.fileWatchPublishes != pubDel {
		t.Fatalf("deleted unchanged source re-fired")
	}

	// Recreate -> deterministic recreated state still keeping stale content.
	if err := os.WriteFile(path, []byte("# Recreated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not flag recreated source")
	}
	if !rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "recreated" ||
		rec.Markdown.DiskReason != "source_recreated" || rec.Markdown.Status != "ok" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "Original") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "Recreated") {
		t.Fatalf("markdown recreated state wrong: %+v", rec.Markdown)
	}
	// Runtime-only flag and source content are never persisted in restore.
	rf := svc.buildRestoreFile()
	encoded, err := encodeRestoreFile(rf)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"modified_on_disk", "disk_status", "disk_reason", "Original", "Recreated", "changed body"} {
		if strings.Contains(string(encoded), leak) {
			t.Fatalf("markdown restore persisted runtime/content data %q", leak)
		}
	}

	// Explicit markdown reload re-renders and clears flag, bumping revisions.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rel","op":"markdown","action":"reload","view":"`+viewID+`"}`)
	if r["ok"] != true || r["reverted"] != true || r["reloaded"] != true || r["modified_on_disk"] != false {
		t.Fatalf("markdown reload failed: %v", r)
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "ok" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "Recreated") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "Original") ||
		rec.Markdown.Revision <= baseRev || rec.contentRev <= baseContentRev {
		t.Fatalf("markdown reload did not apply/clear: %+v %v", rec.Markdown, rec.Markdown.renderedFor(80).Lines)
	}
	sv = markdownSurfaceViewByID(t, svc, viewID)
	if sv.ModifiedOnDisk || sv.Markdown["modified_on_disk"] != nil ||
		sv.Markdown["disk_status"] != nil || sv.Markdown["disk_reason"] != nil {
		t.Fatalf("markdown reload surface flag not cleared: %+v", sv)
	}

	// Deleted + revert-buffer applies missing fallback safely and clears flag.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() || !rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "deleted" {
		t.Fatalf("markdown watch did not re-flag deleted source: %+v", rec.Markdown)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rev","op":"revert-buffer","view":"`+viewID+`"}`)
	if r["ok"] != true || r["reverted"] != true || r["reloaded"] != true ||
		r["modified_on_disk"] != false || r["status"] != "missing" || r["reason"] != "file_not_found" {
		t.Fatalf("markdown revert missing failed: %v", r)
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "missing" ||
		rec.Markdown.Reason != "file_not_found" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "file_not_found") {
		t.Fatalf("markdown revert missing state wrong: %+v", rec.Markdown)
	}

	// Recreate after missing baseline flags recreated over stale missing
	// fallback; explicit markdown reload applies the new source.
	if err := os.WriteFile(path, []byte("# Back\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not flag recreation after missing")
	}
	if !rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "recreated" ||
		rec.Markdown.DiskReason != "source_recreated" || rec.Markdown.Status != "missing" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "file_not_found") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "Back") {
		t.Fatalf("markdown recreated-over-missing state wrong: %+v", rec.Markdown)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"relback","op":"markdown","action":"reload","view":"`+viewID+`"}`)
	if r["ok"] != true || r["modified_on_disk"] != false || r["status"] != "ok" {
		t.Fatalf("markdown reload back failed: %v", r)
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "ok" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "Back") {
		t.Fatalf("markdown reload back state wrong: %+v", rec.Markdown)
	}

	// Source stat matching the rendered snapshot baseline clears the flag
	// without reload/revision bump (no implicit content change).
	baseStat := rec.Markdown.Stat
	revBeforeMatch := rec.Markdown.Revision
	contentRevBeforeMatch := rec.contentRev
	if err := os.WriteFile(path, []byte("# Diff\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() || !rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "changed" {
		t.Fatalf("markdown watch did not flag diff source: %+v", rec.Markdown)
	}
	seqMatch := svc.seq
	if err := os.WriteFile(path, []byte("# Back\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := time.Unix(0, baseStat.mtimeNS)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not clear on baseline match")
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "" || rec.Markdown.DiskReason != "" ||
		rec.Markdown.Revision != revBeforeMatch || rec.contentRev != contentRevBeforeMatch ||
		rec.Markdown.Status != "ok" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "Back") ||
		mdTestHasLine(rec.Markdown.renderedFor(80), "Diff") {
		t.Fatalf("markdown baseline-match clear wrong: %+v %v", rec.Markdown, rec.Markdown.renderedFor(80).Lines)
	}
	if svc.seq != seqMatch+1 {
		t.Fatalf("baseline-match clear did not publish once: seq %d->%d", seqMatch, svc.seq)
	}
	sv = markdownSurfaceViewByID(t, svc, viewID)
	if sv.ModifiedOnDisk || sv.Markdown["modified_on_disk"] != nil {
		t.Fatalf("baseline-match clear surface flag wrong: %+v", sv)
	}
	if svc.scanMarkdownWatch() {
		t.Fatalf("source matched baseline re-fired")
	}

	logs := finishLogs()
	if got := strings.Count(logs, "trich-slice: info markdown_watch event="); got != 10 {
		t.Fatalf("markdown_watch transition log count = %d, want 10:\n%s", got, logs)
	}
	for _, want := range []string{
		"event=modified", "status=changed", "reason=source_changed",
		"status=deleted", "reason=file_not_found",
		"status=recreated", "reason=source_recreated",
		"event=cleared", "status=matched", "reason=baseline_matched",
		"event=reloaded", "path=docs/watch.md",
	} {
		if !strings.Contains(logs, want) {
			t.Fatalf("markdown_watch logs missing %q:\n%s", want, logs)
		}
	}
	for _, leak := range []string{work, "Original", "original body", "Changed", "Recreated", "Back", "Diff"} {
		if strings.Contains(logs, leak) {
			t.Fatalf("markdown_watch logs leaked %q:\n%s", leak, logs)
		}
	}
}

func TestMarkdownExplicitReloadBinaryOversizedAndFromBufferPreview(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	fallbackPath := filepath.Join(work, "docs", "fallback.md")
	if err := os.WriteFile(fallbackPath, []byte("# Text\n\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fromBufferPath := filepath.Join(work, "docs", "preview.md")
	if err := os.WriteFile(fromBufferPath, []byte("# On Disk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newMarkdownTestService(t, work, "edit")
	defer svc.closeAsync()
	svc.fileWatchIntervalMs = 1000

	// Changed source to binary marks modified_on_disk while keeping stale ok
	// rendered text; explicit reload renders safe binary fallback and clears.
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"markdown","action":"open","path":"docs/fallback.md","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("markdown open failed: %v", r)
	}
	viewID := r["view_id"].(string)
	rec := svc.vm.byID[viewID]
	if err := os.WriteFile(fallbackPath, []byte("head\x00binary-secret-token\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not flag binary source")
	}
	if !rec.Markdown.ModifiedOnDisk || rec.Markdown.DiskStatus != "changed" ||
		rec.Markdown.Status != "ok" || !mdTestHasLine(rec.Markdown.renderedFor(80), "Text") {
		t.Fatalf("binary stale state wrong: %+v", rec.Markdown)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rel-bin","op":"markdown","action":"reload","view":"`+viewID+`"}`)
	if r["ok"] != true || r["modified_on_disk"] != false ||
		r["status"] != "fallback" || r["reason"] != "binary_file" {
		t.Fatalf("binary reload response wrong: %v", r)
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "fallback" ||
		rec.Markdown.Reason != "binary_file" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "binary_file") {
		t.Fatalf("binary reload state wrong: %+v", rec.Markdown)
	}
	for _, line := range rec.Markdown.renderedFor(80).Lines {
		if strings.Contains(line, "binary-secret-token") {
			t.Fatalf("binary source content leaked into fallback: %q", line)
		}
	}

	// Oversized source flags over stale fallback; explicit reload yields safe
	// too_large fallback with truncation and clears flag.
	if err := os.WriteFile(fallbackPath, []byte(strings.Repeat("x\n", markdownMaxSourceBytes/2+10)), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not flag oversized source")
	}
	if !rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "fallback" ||
		rec.Markdown.Reason != "binary_file" ||
		!mdTestHasLine(rec.Markdown.renderedFor(80), "binary_file") {
		t.Fatalf("oversized stale state wrong: %+v", rec.Markdown)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rel-big","op":"markdown","action":"reload","view":"`+viewID+`"}`)
	if r["ok"] != true || r["modified_on_disk"] != false ||
		r["status"] != "fallback" || r["reason"] != "too_large" || r["truncated"] != true {
		t.Fatalf("oversized reload response wrong: %v", r)
	}
	if rec.Markdown.ModifiedOnDisk || rec.Markdown.Status != "fallback" ||
		rec.Markdown.Reason != "too_large" {
		t.Fatalf("oversized reload state wrong: %+v", rec.Markdown)
	}

	// From-buffer previews are left untouched by the disk watcher until an
	// explicit reload reads disk truth and clears the preview flag.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"fb-open","op":"open-file","path":"docs/preview.md","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("open-file preview.md failed: %v", r)
	}
	if r = saveAsCall(t, svc, ioc, `{"v":1,"id":"fb-type","op":"apply","event":["type","PREVIEW "]}`); r["ok"] != true {
		t.Fatalf("preview type failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"fb-render","op":"markdown","action":"render"}`)
	if r["ok"] != true || r["kind"] != viewKindMarkdown {
		t.Fatalf("markdown render from buffer failed: %v", r)
	}
	fbEntry := markdownActiveEntry(t, r)
	fbID := fbEntry["id"].(string)
	fbRec := svc.vm.byID[fbID]
	if !fbRec.Markdown.FromBuffer || fbRec.Markdown.ModifiedOnDisk ||
		!mdTestHasLine(fbRec.Markdown.renderedFor(80), "PREVIEW") {
		t.Fatalf("from-buffer preview state wrong: %+v", fbRec.Markdown)
	}
	// Disk change while previewing from a buffer is ignored (no flag/publish).
	seqBefore := svc.seq
	pubBefore := svc.fileWatchPublishes
	if err := os.WriteFile(fromBufferPath, []byte("# Changed Disk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if svc.scanMarkdownWatch() {
		t.Fatalf("disk watcher touched from-buffer preview")
	}
	if fbRec.Markdown.ModifiedOnDisk || svc.seq != seqBefore || svc.fileWatchPublishes != pubBefore {
		t.Fatalf("from-buffer preview churned or flagged: %+v seq %d->%d", fbRec.Markdown, seqBefore, svc.seq)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"fb-rel","op":"markdown","action":"reload","view":"`+fbID+`"}`)
	if r["ok"] != true || r["modified_on_disk"] != false || r["status"] != "ok" {
		t.Fatalf("preview explicit reload failed: %v", r)
	}
	if fbRec.Markdown.FromBuffer || fbRec.Markdown.ModifiedOnDisk ||
		!mdTestHasLine(fbRec.Markdown.renderedFor(80), "Changed Disk") ||
		mdTestHasLine(fbRec.Markdown.renderedFor(80), "PREVIEW") {
		t.Fatalf("preview reload did not read disk truth: %+v %v", fbRec.Markdown, fbRec.Markdown.renderedFor(80).Lines)
	}
}

func mdTestCellLineCells(line string) []string {
	return strings.Split(line, "\u2502")
}

func TestMarkdownTableBoxRenderingWrappingAlignmentAndLinks(t *testing.T) {
	src := "| Name | Align Center | Value |\n" +
		"| :--- | :---: | ---: |\n" +
		"| a\\|b | **bold** and `code` | 10 |\n" +
		"| long cell words wrap here | [Docs](https://example.invalid/d) | 200 |\n"
	rend := mdTestRender(src, 42)
	top, bottom := -1, -1
	for i, line := range rend.Lines {
		if strings.HasPrefix(line, "\u250c") {
			top = i
		}
		if strings.HasPrefix(line, "\u2514") {
			bottom = i
		}
	}
	if top < 0 || bottom <= top {
		t.Fatalf("box table borders missing: %v", rend.Lines)
	}
	tableLines := rend.Lines[top : bottom+1]
	width := mdStringWidth(rend.Lines[top])
	if width > 42 {
		t.Fatalf("table exceeds wrap width 42: %d (%q)", width, rend.Lines[top])
	}
	for i, line := range tableLines {
		if w := mdStringWidth(line); w != width {
			t.Fatalf("table line %d ragged: width=%d want %d line=%q", top+i, w, width, line)
		}
	}
	if !strings.Contains(rend.Lines[top], "\u250c") ||
		!strings.Contains(rend.Lines[top], "\u252c") ||
		!strings.Contains(rend.Lines[top], "\u2510") ||
		!strings.Contains(rend.Lines[bottom], "\u2514") ||
		!strings.Contains(rend.Lines[bottom], "\u2534") ||
		!strings.Contains(rend.Lines[bottom], "\u2518") {
		t.Fatalf("table corner/junction chars missing: %q / %q", rend.Lines[top], rend.Lines[bottom])
	}
	joined := strings.Join(tableLines, "\n")
	if !strings.Contains(joined, "Name") || !strings.Contains(joined, "Value") ||
		!strings.Contains(joined, "a|b") || !strings.Contains(joined, "200") {
		t.Fatalf("table content missing: %v", tableLines)
	}
	if strings.Contains(joined, "| ---") || strings.Contains(joined, "| :---") {
		t.Fatalf("markdown delimiter leaked into rendered table: %v", tableLines)
	}
	// Escaped pipe must be cell content, not an extra column: every bordered
	// row has exactly cols+2 segments when split on the box vertical border.
	for _, line := range tableLines {
		if !strings.HasPrefix(line, "\u2502") && !strings.HasPrefix(line, "\u251c") &&
			!strings.HasPrefix(line, "\u250c") && !strings.HasPrefix(line, "\u2514") {
			continue
		}
		if strings.HasPrefix(line, "\u2502") {
			if parts := mdTestCellLineCells(line); len(parts) != 5 {
				t.Fatalf("table row column count wrong: %q parts=%d", line, len(parts))
			}
		}
	}
	// Aligned left/center/right cells retain their markers in the padded cell.
	foundRight := false
	for _, line := range tableLines {
		if !strings.HasPrefix(line, "\u2502") {
			continue
		}
		parts := mdTestCellLineCells(line)
		if len(parts) < 5 {
			continue
		}
		c3 := parts[3]
		if strings.Contains(c3, "10") && !strings.Contains(c3, "200") {
			// Right aligned: padded on the left, one trailing pad cell space.
			trimmed := strings.TrimRight(c3, " ")
			if strings.HasPrefix(c3, "  ") && strings.HasSuffix(trimmed, "10") {
				foundRight = true
			}
		}
	}
	if !foundRight {
		t.Fatalf("right-aligned cell not padded: %v", tableLines)
	}
	// Wrapped long cell stays inside the box with vertical borders on every
	// continuation line and the whole table remains rectangular.
	wrapped := false
	for _, line := range tableLines {
		if strings.HasPrefix(line, "\u2502") && strings.Contains(line, "long") {
			wrapped = true
		}
		if strings.HasPrefix(line, "\u2502") && strings.Contains(line, "wrap") {
			wrapped = true
		}
	}
	if !wrapped {
		t.Fatalf("long cell content missing after wrap: %v", tableLines)
	}
	// Style spans and link metadata stay within their line bounds.
	sawHeader, sawCell, sawRule, sawCode, sawLink := false, false, false, false, false
	for _, sp := range rend.Spans {
		if sp.Line < 0 || sp.Line >= len(rend.Lines) || sp.Start < 0 ||
			sp.End > len(rend.Lines[sp.Line]) || sp.End <= sp.Start {
			t.Fatalf("table span out of bounds: %+v line=%q", sp, safeLine(rend.Lines, sp.Line))
		}
		if mdStyleHas(sp.Style, "table-header") {
			sawHeader = true
		}
		if mdStyleHas(sp.Style, "table-cell") {
			sawCell = true
		}
		if mdStyleHas(sp.Style, "table-rule") {
			sawRule = true
		}
		if mdStyleHas(sp.Style, "code") && mdStyleHas(sp.Style, "table-cell") {
			sawCode = true
		}
	}
	for _, ln := range rend.Links {
		if ln.Line < 0 || ln.Line >= len(rend.Lines) || ln.Start < 0 ||
			ln.End > len(rend.Lines[ln.Line]) || ln.End <= ln.Start {
			t.Fatalf("table link out of bounds: %+v", ln)
		}
		if ln.Href == "https://example.invalid/d" && ln.Kind == "external" &&
			rend.Lines[ln.Line][ln.Start:ln.End] == "Docs" {
			sawLink = true
		}
	}
	if !sawHeader || !sawCell || !sawRule || !sawCode || !sawLink {
		t.Fatalf("table styles/links missing: header=%v cell=%v rule=%v code=%v link=%v spans=%+v links=%+v",
			sawHeader, sawCell, sawRule, sawCode, sawLink, rend.Spans, rend.Links)
	}
}

func safeLine(lines []string, i int) string {
	if i < 0 || i >= len(lines) {
		return ""
	}
	return lines[i]
}

func TestMarkdownTableAlignmentAndRaggedColumns(t *testing.T) {
	src := "| L | CCCC | RRR |\n| :--- | :---: | ---: |\n| a | b | c |\n| dd | ee | ff |\n"
	rend := mdTestRender(src, 40)
	joined := strings.Join(rend.Lines, "\n")
	if !strings.Contains(joined, "L") || !strings.Contains(joined, "dd") {
		t.Fatalf("aligned table missing content: %v", rend.Lines)
	}
	for _, line := range rend.Lines {
		if !strings.HasPrefix(line, "\u2502") {
			continue
		}
		parts := mdTestCellLineCells(line)
		if len(parts) != 5 {
			t.Fatalf("aligned table row columns wrong: %q", line)
		}
		for _, cell := range parts[1:4] {
			if strings.TrimSpace(cell) == "" {
				t.Fatalf("aligned table row has empty cell: %q", line)
			}
		}
	}
	// Center cell is padded on both sides; right cell padded on the left.
	centerFound, rightFound := false, false
	for _, line := range rend.Lines {
		if !strings.HasPrefix(line, "\u2502") || strings.Contains(line, "dd") {
			continue
		}
		parts := mdTestCellLineCells(line)
		if len(parts) != 5 {
			continue
		}
		if strings.TrimSpace(parts[2]) == "b" {
			leftPad := strings.Index(parts[2], "b")
			rightPad := len(parts[2]) - leftPad - 1
			if leftPad >= 2 && rightPad >= 3 {
				centerFound = true
			}
		}
		if strings.TrimSpace(parts[3]) == "c" && strings.HasPrefix(parts[3], "  ") {
			rightFound = true
		}
	}
	if !centerFound {
		t.Fatalf("center alignment lost: %v", rend.Lines)
	}
	if !rightFound {
		t.Fatalf("right alignment lost: %v", rend.Lines)
	}
	// Header has three columns but delimiter only two: keep all three header
	// columns, with the missing alignment defaulting to left.
	ragged := mdTestRender("| A | B | C |\n| --- | --- |\n| x | y | z |\n", 40)
	row := ""
	for _, line := range ragged.Lines {
		if strings.HasPrefix(line, "\u2502") && strings.Contains(line, " A ") {
			row = line
		}
	}
	if row == "" {
		t.Fatalf("ragged table header missing: %v", ragged.Lines)
	}
	if parts := mdTestCellLineCells(row); len(parts) != 5 {
		t.Fatalf("ragged table dropped header column: %q", row)
	}
	if !strings.Contains(strings.Join(ragged.Lines, "\n"), "z") {
		t.Fatalf("ragged table body missing: %v", ragged.Lines)
	}
	// Header only (no body) closes with a bottom border.
	headOnly := mdTestRender("| Only | Header |\n| --- | --- |\n", 40)
	hj := strings.Join(headOnly.Lines, "\n")
	if !strings.Contains(hj, "\u250c") || !strings.Contains(hj, "\u2514") ||
		!strings.Contains(hj, "Only") || !strings.Contains(hj, "Header") {
		t.Fatalf("header-only table wrong: %v", headOnly.Lines)
	}
}

func TestMarkdownTableNarrowAndWideOverflowBounded(t *testing.T) {
	// A narrow pane shrinks columns and wraps words, never panicking or
	// exceeding the line byte cap or span/link bounds.
	src := "| Alpha | Beta | Gamma |\n| --- | --- | --- |\n" +
		"| one two three | four five six | [site](https://example.invalid/x) |\n"
	for _, width := range []int{20, 28, 44, 120} {
		rend := mdTestRender(src, width)
		if len(rend.Lines) == 0 {
			t.Fatalf("width %d produced no lines", width)
		}
		for _, line := range rend.Lines {
			if len(line) > markdownMaxRenderedLine {
				t.Fatalf("width %d table line exceeds byte cap: %d", width, len(line))
			}
		}
		for _, sp := range rend.Spans {
			if sp.Line < 0 || sp.Line >= len(rend.Lines) || sp.Start < 0 ||
				sp.End > len(rend.Lines[sp.Line]) {
				t.Fatalf("width %d span out of bounds: %+v", width, sp)
			}
		}
		for _, ln := range rend.Links {
			if ln.Line < 0 || ln.Line >= len(rend.Lines) || ln.Start < 0 ||
				ln.End > len(rend.Lines[ln.Line]) {
				t.Fatalf("width %d link out of bounds: %+v", width, ln)
			}
		}
	}
	// Unbreakable wide words keep their min-content width and overflow
	// horizontally (scrollable) rather than breaking mid-token or panicking.
	wide := mdTestRender("| AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA | BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB |\n"+
		"| --- | --- |\n| c | d |\n", 24)
	topW := 0
	for _, line := range wide.Lines {
		if strings.HasPrefix(line, "\u250c") {
			topW = mdStringWidth(line)
		}
	}
	if topW <= 24 {
		t.Fatalf("wide unbreakable table should overflow, width=%d lines=%v", topW, wide.Lines)
	}
}

func TestMarkdownCodeMessageRendersBoxTableRows(t *testing.T) {
	ext := newExternalViewState("view-md-table", "ses_md_table", "", "main", "", "Markdown", "build")
	ext.Parts = []*externalPart{{
		ID:   "msg_md_table:text:0",
		Type: "text",
		Text: "Intro\n\n| Tool | Result |\n| --- | :---: |\n| build | **ok** |\n| long cell words wrap cleanly | [Docs](https://example.com/table) |\n",
	}}
	ext.setWrapCols(44)
	ext.refreshDerived()
	rows, lines := ext.allRowsLines()
	if len(rows) != len(lines) {
		t.Fatalf("rows=%d lines=%d", len(rows), len(lines))
	}
	tableRows := 0
	sawHeader, sawCell, sawLink, sawWrap := false, false, false, false
	var topWidth int
	for _, r := range rows {
		if r.Kind != "text" {
			continue
		}
		if strings.Contains(r.Text, "| ---") || strings.Contains(r.Text, "| :---:") {
			t.Fatalf("raw markdown delimiter leaked into Code row: %q", r.Text)
		}
		if strings.HasPrefix(r.Text, "\u250c") || strings.HasPrefix(r.Text, "\u2514") ||
			strings.HasPrefix(r.Text, "\u2502") || strings.HasPrefix(r.Text, "\u251c") {
			tableRows++
			w := mdStringWidth(r.Text)
			if topWidth == 0 && strings.HasPrefix(r.Text, "\u250c") {
				topWidth = w
			}
			if w > 44 {
				t.Fatalf("Code table row exceeds wrap width: %q width=%d", r.Text, w)
			}
			if topWidth > 0 && w != topWidth && !strings.HasPrefix(r.Text, "Intro") {
				t.Fatalf("Code table ragged row: %q width=%d want %d", r.Text, w, topWidth)
			}
		}
		if len(r.Spans) > 0 {
			for _, sp := range r.Spans {
				if mdStyleHas(sp.Style, "table-header") {
					sawHeader = true
				}
				if mdStyleHas(sp.Style, "table-cell") {
					sawCell = true
				}
			}
		}
		for _, ln := range r.Links {
			if ln.Href == "https://example.com/table" {
				sawLink = true
			}
		}
		if strings.Contains(r.Text, "wrap") || strings.Contains(r.Text, "cleanly") {
			sawWrap = true
		}
	}
	if tableRows < 5 {
		t.Fatalf("expected bordered table rows in Code message, got %d rows=%#v", tableRows, rows)
	}
	if !sawHeader || !sawCell || !sawLink || !sawWrap {
		t.Fatalf("Code table spans/link/wrap missing: header=%v cell=%v link=%v wrap=%v rows=%#v",
			sawHeader, sawCell, sawLink, sawWrap, rows)
	}
}
