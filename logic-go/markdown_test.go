package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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

	// Watch reload: change source on disk then scanMarkdownWatch updates view.
	svc.fileWatchIntervalMs = 1000
	rec := svc.vm.byID[viewID]
	beforeRev := rec.Markdown.Revision
	if err := os.WriteFile(filepath.Join(work, "docs", "links.md"), []byte("# Changed\n\nnew text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect changed source")
	}
	if rec.Markdown.Revision <= beforeRev {
		t.Fatalf("markdown watch did not bump revision")
	}
	if !mdTestHasLine(rec.Markdown.renderedFor(80), "Changed") {
		t.Fatalf("markdown watch did not reload content: %v", rec.Markdown.renderedFor(80).Lines)
	}
	// Revert-buffer command on markdown reloads disk content.
	if err := os.WriteFile(filepath.Join(work, "docs", "links.md"), []byte("# Reverted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rev","op":"revert-buffer","view":"`+viewID+`"}`)
	if r["ok"] != true || r["reverted"] != true || r["reloaded"] != true {
		t.Fatalf("markdown revert failed: %v", r)
	}
	if !mdTestHasLine(rec.Markdown.renderedFor(80), "Reverted") {
		t.Fatalf("markdown revert did not reload: %v", rec.Markdown.renderedFor(80).Lines)
	}
	_ = otherID
}

func TestMarkdownViewServiceSamplesAliasReadOnlyAndFallback(t *testing.T) {
	work := t.TempDir()
	samples := t.TempDir()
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
	// External samples Dir uses the bounded @samples alias.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"s","op":"samples-open","dir":"`+samples+`","replace":true}`); r["ok"] != true {
		t.Fatalf("samples-open failed: %v", r)
	}
	aliasDir := svc.vm.byDirPath[samplesDirAlias]
	if aliasDir == nil {
		t.Fatalf("samples alias dir missing")
	}
	rowList := dirDisplayRows(aliasDir.Dir)
	targetIdx := -1
	for i, row := range rowList {
		if strings.Contains(row.Text, "sample.md") {
			targetIdx = i
		}
	}
	if targetIdx < 0 {
		t.Fatalf("sample.md row missing: %v", rowList)
	}
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"sel","op":"dir","action":"select","index":`+mdItoa(targetIdx)+`,"view":"`+aliasDir.ID+`"}`); r["ok"] != true {
		t.Fatalf("select sample failed: %v", r)
	}
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"dir","action":"open","replace":true,"view":"`+aliasDir.ID+`"}`)
	if r["ok"] != true {
		t.Fatalf("open sample markdown failed: %v", r)
	}
	entry := markdownActiveEntry(t, r)
	if entry["kind"] != viewKindMarkdown || entry["editable"] != false {
		t.Fatalf("sample markdown not rendered: %v", entry)
	}
	pathStr, _ := entry["markdown"].(map[string]any)["source_path"].(string)
	if pathStr == "" || strings.Contains(pathStr, work) {
		t.Fatalf("source path leaked absolute work path: %q", pathStr)
	}
	// Dir e/editable flag opens editable source even for markdown.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"dirback","op":"open-dir","path":".","replace":true}`); r["ok"] != true {
		t.Fatalf("open-dir back failed: %v", r)
	}
	// Direct markdown open on binary/oversized fallback safe.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"bin","op":"markdown","action":"open","path":"@samples/bin.md","replace":true}`)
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
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"big","op":"markdown","action":"open","path":"@samples/big.md","replace":true}`)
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

	// Watch detects delete -> missing fallback and recreate -> refreshed content.
	svc.fileWatchIntervalMs = 1000
	if err := os.WriteFile(filepath.Join(work, "docs", "restore.md"), []byte("# Watch V2\n\nnew watch body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect recreated source")
	}
	rec1 := svc.vm.byID[viewID]
	if rec1 == nil || rec1.Markdown.Status != "ok" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "Watch V2") {
		t.Fatalf("markdown watch recreate not reloaded: %+v", rec1)
	}
	if err := os.Remove(filepath.Join(work, "docs", "restore.md")); err != nil {
		t.Fatal(err)
	}
	if !svc.scanMarkdownWatch() {
		t.Fatalf("markdown watch did not detect deleted source")
	}
	if rec1.Markdown.Status != "missing" ||
		!mdTestHasLine(rec1.Markdown.renderedFor(80), "file_not_found") {
		t.Fatalf("markdown watch delete fallback wrong: %+v", rec1.Markdown)
	}
}
