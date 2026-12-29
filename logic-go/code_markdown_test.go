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
		Text: "## Heading\n\nThis has **strong** and `inline` text.\n\n- first\n- second\n\n```go\nfmt.Println(\"hi\")\n```",
	}}
	ext.refreshDerived()
	ext.setWrapCols(48)
	rows, lines := ext.allRowsLines()
	if len(rows) != len(lines) {
		t.Fatalf("rows=%d lines=%d", len(rows), len(lines))
	}
	foundHeading, foundStrong, foundCodeSpan, foundFence := false, false, false, false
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
		if strings.Contains(r.Text, "fmt.Println") {
			foundFence = true
			if len(r.Spans) == 0 {
				t.Fatalf("code-block row has no style spans: %+v", r)
			}
		}
	}
	if !foundHeading || !foundStrong || !foundCodeSpan || !foundFence {
		t.Fatalf("missing rendered markdown rows: heading=%v strong=%v inline=%v code=%v rows=%#v",
			foundHeading, foundStrong, foundCodeSpan, foundFence, lines)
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
