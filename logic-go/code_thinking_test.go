package logic

import (
	"strings"
	"testing"
)

func TestCodeThinkingModeFiltersRowsAndSyntheticNotes(t *testing.T) {
	ext := newExternalViewState("view-0", "ses_main", "", "main", "main", "Main", "build")
	ext.Parts = []*externalPart{
		{ID: "u", Type: "user", Text: "hello"},
		{ID: "r", Type: "reasoning", Text: "thinking hard"},
		{
			ID: "tool", Type: "tool", Tool: "edit", Status: "completed",
			Path: "a.go", Line: 3,
			Diff:   []externalDiffLine{{Kind: "add", Text: "+new"}},
			Output: "tool output",
		},
		{ID: "t", Type: "text", Text: "answer"},
		{ID: "s1", Type: "synthetic", Description: "  note   with\nspaces  ", Text: "full\nsystem\nreminder\n\nbody"},
		{ID: "s2", Type: "synthetic", Text: "<system-reminder>\n\nhidden body"},
	}

	rows, _ := buildExternalRows(ext)
	hasKind := func(rows []viewRowItem, kind, substr string) bool {
		for _, r := range rows {
			if r.Kind == kind && (substr == "" || strings.Contains(r.Text, substr)) {
				return true
			}
		}
		return false
	}
	if !hasKind(rows, "reasoning", "thinking hard") ||
		!hasKind(rows, "diff-add", "+new") ||
		!hasKind(rows, "tool-output", "tool output") {
		t.Fatalf("full mode missing rows: %+v", rows)
	}
	for _, r := range rows {
		if r.Kind == "reasoning" && r.Text != "thinking hard" {
			t.Fatalf("reasoning row should not carry a label prefix: %+v", r)
		}
	}
	if !hasKind(rows, "note", "note with spaces") || hasKind(rows, "note", "Note:") {
		t.Fatalf("synthetic note not clipped to description: %+v", rows)
	}
	for _, r := range rows {
		if strings.Contains(r.Text, "system-reminder") || strings.Contains(r.Text, "full") ||
			strings.Contains(r.Text, "body") {
			t.Fatalf("synthetic note leaked body text: %+v", r)
		}
	}

	ext.Thinking = "mid"
	ext.toolDetailState = nil
	ext.invalidateRenderCache()
	rows, _ = buildExternalRows(ext)
	if hasKind(rows, "reasoning", "") || hasKind(rows, "diff-add", "") ||
		hasKind(rows, "tool-output", "") {
		t.Fatalf("mid mode leaked hidden rows: %+v", rows)
	}
	if !hasKind(rows, "tool", "edit") || !hasKind(rows, "text", "answer") {
		t.Fatalf("mid mode missing visible rows: %+v", rows)
	}

	ext.Thinking = "zen"
	ext.invalidateRenderCache()
	rows, _ = buildExternalRows(ext)
	if hasKind(rows, "reasoning", "") || hasKind(rows, "tool", "") ||
		hasKind(rows, "diff-add", "") || hasKind(rows, "tool-output", "") {
		t.Fatalf("zen mode leaked tool/thinking rows: %+v", rows)
	}
	if !hasKind(rows, "text", "answer") {
		t.Fatalf("zen mode missing text row: %+v", rows)
	}
}

func TestCodeReasoningRowsKeepHangingIndentWithoutPrefix(t *testing.T) {
	ext := newExternalViewState("view-0", "ses_main", "", "main", "main", "Main", "build")
	ext.Parts = []*externalPart{
		{ID: "r", Type: "reasoning", Text: "first line\nsecond line"},
	}
	rows, _ := buildExternalRows(ext)
	if len(rows) < 2 || rows[0].Kind != "reasoning" || rows[1].Kind != "reasoning" {
		t.Fatalf("reasoning rows = %+v", rows)
	}
	if rows[0].Text != "first line" {
		t.Fatalf("first reasoning row = %q, want %q", rows[0].Text, "first line")
	}
	if rows[1].Text != "  second line" {
		t.Fatalf("continuation reasoning row = %q, want %q", rows[1].Text, "  second line")
	}
}

func TestExternalToolStatusMarks(t *testing.T) {
	cases := []struct {
		status string
		err    bool
		want   string
	}{
		{"completed", false, " ✔"},
		{"done", false, " ✔"},
		{"error", false, " ✘"},
		{"completed", true, " ✘"},
		{"failed", false, " ✘"},
		{"pending", false, ""},
		{"running", false, ""},
		{"stopped", false, ""},
	}
	for _, c := range cases {
		if got := externalToolMarkSuffix(c.status, c.err); got != c.want {
			t.Errorf("externalToolMarkSuffix(%q, %v) = %q, want %q",
				c.status, c.err, got, c.want)
		}
	}
	ext := newExternalViewState("view-0", "ses_main", "", "main", "", "Main", "build")
	ext.Parts = []*externalPart{
		{ID: "ok", Type: "tool", Tool: "read", Status: "completed", Input: map[string]any{"filePath": "a.go"}},
		{ID: "bad", Type: "tool", Tool: "edit", Status: "error", Path: "b.go", Line: 2},
		{ID: "run", Type: "tool", Tool: "bash", Status: "running", Input: map[string]any{"command": "go test"}},
	}
	rows, _ := buildExternalRows(ext)
	var tools []string
	for _, r := range rows {
		if r.Kind == "tool" {
			tools = append(tools, r.Text)
		}
	}
	want := []string{
		"read filePath=a.go ✔",
		"edit file=b.go:2 ✘",
		"bash command=go test",
	}
	if len(tools) != len(want) {
		t.Fatalf("tool rows = %#v, want %#v", tools, want)
	}
	for i, w := range want {
		if tools[i] != w {
			t.Fatalf("tool row %d = %q, want %q", i, tools[i], w)
		}
	}
}

func TestExternalToolDetailsToggle(t *testing.T) {
	ext := newExternalViewState("view-0", "ses_main", "", "main", "", "Main", "build")
	ext.Parts = []*externalPart{{
		ID: "call_1", Type: "tool", Tool: "bash", Status: "completed",
		Input: map[string]any{"command": "echo hi"}, Output: "hi\nthere",
	}}
	rows, _ := buildExternalRows(ext)
	if rows[0].ToolDetails != "open" || rows[0].Text != "bash command=echo hi ✔" {
		t.Fatalf("full tool head = %+v", rows[0])
	}
	if len(rows) != 4 || rows[1].Kind != "tool-output" || rows[2].Kind != "tool-output" {
		t.Fatalf("full tool details rows = %+v", rows)
	}
	if !ext.toggleToolDetails("call_1") {
		t.Fatal("toggle close failed")
	}
	rows, _ = buildExternalRows(ext)
	if len(rows) != 2 || rows[0].ToolDetails != "closed" ||
		rows[1].Kind != "status" {
		t.Fatalf("closed tool rows = %+v", rows)
	}
	if !ext.toggleToolDetails("call_1") {
		t.Fatal("toggle reopen failed")
	}
	rows, _ = buildExternalRows(ext)
	if len(rows) != 4 || rows[0].ToolDetails != "open" {
		t.Fatalf("reopened tool rows = %+v", rows)
	}
	ext.Thinking = "mid"
	ext.toolDetailState = nil
	ext.invalidateRenderCache()
	rows, _ = buildExternalRows(ext)
	if len(rows) != 2 || rows[0].ToolDetails != "closed" {
		t.Fatalf("mid auto tool rows = %+v", rows)
	}
	if !ext.toggleToolDetails("call_1") {
		t.Fatal("mid toggle open failed")
	}
	rows, _ = buildExternalRows(ext)
	if len(rows) != 4 || rows[0].ToolDetails != "open" {
		t.Fatalf("mid opened tool rows = %+v", rows)
	}
}

func TestCodePromptSteersOnlyWhenBusy(t *testing.T) {
	ext := &externalViewState{}
	if got := codePromptDelivery(ext, "code-prompt"); got != "queue" {
		t.Fatalf("idle prompt delivery = %q", got)
	}
	ext.Prompt.Active = true
	if got := codePromptDelivery(ext, "code-prompt"); got != "steer" {
		t.Fatalf("active prompt delivery = %q", got)
	}
	ext.Prompt.Active = false
	ext.Status = "busy"
	if got := codePromptDelivery(ext, "code-prompt"); got != "steer" {
		t.Fatalf("busy prompt delivery = %q", got)
	}
	ext.Status = "running"
	if got := codePromptDelivery(ext, "code-prompt"); got != "steer" {
		t.Fatalf("running prompt delivery = %q", got)
	}
	if got := codePromptDelivery(ext, "code-steer"); got != "steer" {
		t.Fatalf("explicit steer delivery = %q", got)
	}
}
