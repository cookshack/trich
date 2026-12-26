package logic

import (
	"strings"
	"testing"
)

func TestNewCodeViewWithoutPartsRendersPlaceholder(t *testing.T) {
	t.Parallel()
	ext := newExternalViewState("view-0", "ses_new", "", "main", "main", "New session", "build")
	rows, lines := buildExternalRows(ext)

	if len(rows) == 0 || rows[0].ID != "empty" || rows[0].Kind != "note" {
		t.Fatalf("empty new Code view rows = %+v", rows)
	}
	if len(lines) == 0 || !strings.Contains(lines[0], "No messages yet") ||
		!strings.Contains(lines[0], "Press Enter") {
		t.Fatalf("empty new Code view placeholder = %q", lines)
	}
	// Existing non-empty Code sessions keep their parts/status rendering.
	ext.Parts = []*externalPart{{ID: "u1", Type: "user", Text: "hello"}}
	rows, _ = buildExternalRows(ext)
	if len(rows) < 2 || !strings.HasPrefix(rows[0].Text, "You: hello") {
		t.Fatalf("populated Code view rows = %+v", rows)
	}
}
