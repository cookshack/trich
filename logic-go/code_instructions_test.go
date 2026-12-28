package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestInstructionsNoteMatchesBredFormat(t *testing.T) {
	t.Parallel()
	ext := newExternalViewState("view-0", "ses_main", "", "main", "main", "Main", "build")
	ext.Parts = []*externalPart{
		{
			ID: "i1", Type: "instructions",
			Description: "AGENTS.md,CLAUDE.md,docs/RULES.md",
			Text:        "  guidance\n updated\twith   spaces  ",
		},
		{
			ID: "i2", Type: "instructions",
			Description: "a,b,c,d,e,f",
			Text:        strings.Repeat("word ", 80),
		},
		{
			ID: "i3", Type: "instructions",
			Description: "AGENTS.md",
		},
	}
	rows, _ := buildExternalRows(ext)
	var notes []string
	for _, r := range rows {
		if r.Kind == "note" {
			notes = append(notes, r.Text)
		}
	}
	if len(notes) != 3 {
		t.Fatalf("instructions note rows = %#v, want 3", notes)
	}
	want := "📜 instructions updated: AGENTS.md, CLAUDE.md, docs/RULES.md -- guidance updated with spaces"
	if notes[0] != want {
		t.Fatalf("instructions note = %q, want %q", notes[0], want)
	}
	if notes[1] == "" || !strings.HasPrefix(notes[1], "📜 instructions updated: a, b, c, d, e -- ") {
		t.Fatalf("instructions five-file cap = %q", notes[1])
	}
	body := strings.TrimPrefix(notes[1], "📜 instructions updated: a, b, c, d, e -- ")
	if utf8.RuneCountInString(body) > 200 {
		t.Fatalf("instructions text not clipped to 200 runes: %d", utf8.RuneCountInString(body))
	}
	if notes[2] != "📜 instructions updated: AGENTS.md" {
		t.Fatalf("instructions silent-text note = %q", notes[2])
	}
}

func TestInstructionsUpdatedEventDeltaAndQuietSkip(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Instructions","agent":"build"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-instructions", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing main external view")
	}
	ext := rec.External
	// Delta-only updates stay silent, matching Bred event.mjs.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.instructions.updated",
		Data: map[string]any{
			"sessionID": "ses_main",
			"delta":     map[string]any{"B.md": true},
		},
	})
	rows, _ := ext.allRowsLines()
	for _, r := range rows {
		if strings.Contains(r.Text, "instructions updated") {
			t.Fatalf("delta-only instructions update rendered: %q", r.Text)
		}
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.instructions.updated",
		Data: map[string]any{
			"sessionID": "ses_main",
			"text":      "New\n rule",
			"delta": map[string]any{
				"z.md": true, "a.md": true, "m.md": true, "b.md": true,
				"c.md": true, "d.md": true,
			},
		},
	})
	rows, _ = ext.allRowsLines()
	found := ""
	for _, r := range rows {
		if r.Kind == "note" && strings.Contains(r.Text, "instructions updated") {
			found = r.Text
		}
	}
	want := "📜 instructions updated: a.md, b.md, c.md, d.md, m.md -- New rule"
	if found != want {
		t.Fatalf("instructions event row = %q, want %q", found, want)
	}
}
