package logic

import (
	"strings"
	"testing"
)

func TestNewCodeViewWithoutPartsHasNoHintRow(t *testing.T) {
	t.Parallel()
	ext := newExternalViewState("view-0", "ses_new", "", "main", "main", "New session", "build")
	rows, lines := buildExternalRows(ext)

	for i := range rows {
		if rows[i].ID == "empty" || strings.Contains(rows[i].Text, "No messages yet") ||
			strings.Contains(rows[i].Text, "Press Enter") {
			t.Fatalf("new Code view still has hint row: %+v", rows[i])
		}
	}
	if len(lines) == 0 {
		t.Fatalf("new Code view has no rows")
	}
	// Existing non-empty Code sessions keep their parts/status rendering.
	ext.Parts = []*externalPart{{ID: "u1", Type: "user", Text: "hello"}}
	rows, _ = buildExternalRows(ext)
	if len(rows) < 2 || !strings.HasPrefix(rows[0].Text, "You: hello") {
		t.Fatalf("populated Code view rows = %+v", rows)
	}
}
