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
	ext.invalidateRenderCache()
	rows, _ = buildExternalRows(ext)
	if hasKind(rows, "reasoning", "") || hasKind(rows, "diff-add", "") ||
		hasKind(rows, "tool-output", "") {
		t.Fatalf("mid mode leaked hidden rows: %+v", rows)
	}
	if !hasKind(rows, "tool", "Tool edit") || !hasKind(rows, "text", "answer") {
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
