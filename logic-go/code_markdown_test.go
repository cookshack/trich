package logic

import (
	"strings"
	"testing"
)

func TestExternalAssistantMessageRendersMarkdownRows(t *testing.T) {
	t.Parallel()
	ext := newExternalViewState("view-md", "ses_md", "", "main", "", "Markdown", "build")
	ext.Parts = []*externalPart{{
		ID:   "msg_md:text:0",
		Type: "text",
		Text: "## Heading\n\nThis has **strong**, `inline` and [docs](https://example.com) text.\n\n- first\n- second\n\n```go\nfmt.Println(\"hi\")\n```",
	}}
	ext.refreshDerived()
	ext.setWrapCols(48)
	rows, lines := ext.allRowsLines()
	if len(rows) != len(lines) {
		t.Fatalf("rows=%d lines=%d", len(rows), len(lines))
	}
	foundHeading, foundStrong, foundCodeSpan, foundFence := false, false, false, false
	foundLink, foundLang := false, false
	for _, r := range rows {
		if r.Kind != "text" {
			continue
		}
		if strings.Contains(r.Text, "##") || strings.Contains(r.Text, "**") ||
			strings.Contains(r.Text, "`") || strings.Contains(r.Text, "```") {
			t.Fatalf("markdown punctuation leaked into row %q", r.Text)
		}
		if strings.Contains(r.Text, "Heading") {
			foundHeading = true
			if len(r.Spans) == 0 {
				t.Fatalf("heading row has no style spans: %+v", r)
			}
		}
		if strings.Contains(r.Text, "strong") {
			foundStrong = true
			if len(r.Spans) == 0 {
				t.Fatalf("strong row has no style spans: %+v", r)
			}
		}
		if strings.Contains(r.Text, "inline") {
			foundCodeSpan = true
			if len(r.Spans) == 0 {
				t.Fatalf("inline-code row has no style spans: %+v", r)
			}
		}
		if strings.Contains(r.Text, "docs") {
			foundLink = true
			if len(r.Links) == 0 || r.Links[0].Href != "https://example.com" ||
				r.Links[0].Kind != "external" {
				t.Fatalf("link row missing metadata: %+v", r)
			}
		}
		if strings.Contains(r.Text, "fmt.Println") {
			foundFence = true
			if len(r.Spans) == 0 {
				t.Fatalf("code-block row has no style spans: %+v", r)
			}
			if r.CodeLang != "go" {
				t.Fatalf("code-block row lang=%q want go: %+v", r.CodeLang, r)
			}
			if r.CodeLabel != "GO" {
				t.Fatalf("first code line label=%q want GO: %+v", r.CodeLabel, r)
			}
			foundLang = true
			if !r.CodeBlock || r.BlockCols <= 0 || r.CodePadCols != 2 {
				t.Fatalf("code-block row metadata mismatch: %+v", r)
			}
		}
	}
	if !foundHeading || !foundStrong || !foundCodeSpan || !foundFence ||
		!foundLink || !foundLang {
		t.Fatalf("missing rendered markdown rows: heading=%v strong=%v inline=%v code=%v link=%v lang=%v rows=%#v",
			foundHeading, foundStrong, foundCodeSpan, foundFence, foundLink,
			foundLang, lines)
	}
	// Web tool output Markdown renders in the expanded tool-result block.
	tool := newExternalViewState("view-tool", "ses_tool", "", "main", "", "Tool", "build")
	tool.Parts = []*externalPart{{
		ID: "call_web", Type: "tool", Tool: "webfetch", Status: "completed",
		Output: "## Fetched\n\nSome **bold** text.",
	}}
	tool.toolDetailState = map[string]int8{"call_web": 1}
	tool.refreshDerived()
	tool.setWrapCols(48)
	toolRows, _ := tool.allRowsLines()
	foundToolHeading := false
	for _, r := range toolRows {
		if r.Kind != "tool-output" {
			continue
		}
		if strings.Contains(r.Text, "##") || strings.Contains(r.Text, "**") {
			t.Fatalf("tool markdown punctuation leaked: %q", r.Text)
		}
		if strings.Contains(r.Text, "Fetched") {
			foundToolHeading = true
			if len(r.Spans) == 0 || !strings.HasPrefix(r.Text, "  ") {
				t.Fatalf("tool heading row missing spans/indent: %+v", r)
			}
		}
	}
	if !foundToolHeading {
		t.Fatalf("tool markdown output not rendered: %#v", toolRows)
	}
	// Plain assistant text keeps the legacy path with no style spans.
	plain := newExternalViewState("view-plain", "ses_plain", "", "main", "", "Plain", "build")
	plain.Parts = []*externalPart{{ID: "msg_p:text:0", Type: "text", Text: "alpha beta gamma"}}
	plain.refreshDerived()
	plain.setWrapCols(48)
	plainRows, _ := plain.allRowsLines()
	if len(plainRows) == 0 || plainRows[0].Text != "alpha beta gamma" || len(plainRows[0].Spans) != 0 {
		t.Fatalf("plain row changed: %+v", plainRows)
	}
	// User messages stay plain, matching Bred's user-message box.
	user := newExternalViewState("view-user", "ses_user", "", "main", "", "User", "build")
	user.Parts = []*externalPart{{ID: "msg_u:user:0", Type: "user", Text: "**literal user**"}}
	user.refreshDerived()
	user.setWrapCols(48)
	userRows, _ := user.allRowsLines()
	if len(userRows) == 0 || userRows[0].Text != "**literal user**" ||
		len(userRows[0].Spans) != 0 {
		t.Fatalf("user row changed: %+v", userRows)
	}
}

func TestCodeMessageNestedListItemSpacing(t *testing.T) {
	ext := newExternalViewState("view-md-list", "ses_md_list", "", "main", "", "Markdown", "build")
	ext.Parts = []*externalPart{{
		ID:   "msg_md_list:text:0",
		Type: "text",
		Text: "1. First\n   - alpha\n   - beta\n2. Second\n   - gamma\n",
	}}
	ext.refreshDerived()
	ext.setWrapCols(48)
	rows, _ := ext.allRowsLines()
	var got []string
	for _, r := range rows {
		if r.Kind == "text" {
			got = append(got, r.Text)
		}
	}
	want := []string{
		"1. First", "", "   \u2022 alpha", "   \u2022 beta", "",
		"2. Second", "", "   \u2022 gamma",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("code markdown list spacing mismatch:\ngot:\n%s\nwant:\n%s",
			strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCodeMessageMinimalPipeTableDetectedAndFitted(t *testing.T) {
	ext := newExternalViewState("view-md-min", "ses_md_min", "", "main", "", "Markdown", "build")
	ext.Parts = []*externalPart{{
		ID:   "msg_md_min:text:0",
		Type: "text",
		Text: "A|B\n-|-\n1|2\n",
	}}
	ext.setWrapCols(30)
	ext.refreshDerived()
	rows, _ := ext.allRowsLines()
	sawTop, sawBottom, sawCell := false, false, false
	for _, r := range rows {
		if r.Kind != "text" {
			continue
		}
		if strings.Contains(r.Text, "\u250c") {
			sawTop = true
		}
		if strings.Contains(r.Text, "\u2514") {
			sawBottom = true
		}
		if strings.Contains(r.Text, "\u2502") && strings.Contains(r.Text, "A") &&
			strings.Contains(r.Text, "B") {
			sawCell = true
		}
		if mdStringWidth(r.Text) > 30 {
			t.Fatalf("minimal table row exceeds wrap width: %q", r.Text)
		}
	}
	if !sawTop || !sawBottom || !sawCell {
		t.Fatalf("minimal pipe table not rendered as box table: %#v", rows)
	}
}
