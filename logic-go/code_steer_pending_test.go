package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQueuedSteerRendersAsPendingUserMessage(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}` + "\n" +
		`{"type":"session.created","data":{"sessionID":"ses_main","title":"Steer pending","agent":"build"}}` + "\n" +
		`{"type":"session.execution.started","data":{"sessionID":"ses_main"}}` + "\n" +
		`{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_steer","item":{"type":"user","payload":{"text":"Steer pending\nsecond line"}}},"created":1700000000000}` + "\n"
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-steer-pending", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing main external view")
	}
	rows, lines := buildExternalRows(rec.External)
	wantText := []string{"Steer pending", "second line"}
	userRows := 0
	metaIdx := -1
	for i, row := range rows {
		if strings.Contains(row.Text, "Queued:") || row.Kind == "queued-prompt" {
			t.Fatalf("pending steer used legacy Queued row: %#v", row)
		}
		if row.Kind == "user" {
			if userRows >= len(wantText) || row.Text != wantText[userRows] {
				t.Fatalf("pending user row %d = %q, want %q", userRows, row.Text, wantText[userRows])
			}
			if row.Pending {
				t.Fatalf("pending flag belongs on the user-meta row, not text row: %#v", row)
			}
			userRows++
		}
		if row.Kind == "user-meta" {
			metaIdx = i
			if !row.Pending {
				t.Fatalf("pending steer meta row missing pending flag: %#v", row)
			}
			if row.Time != 1700000000000 {
				t.Fatalf("pending meta time = %d, want 1700000000000", row.Time)
			}
			if row.ID != "queued:inbox_steer:meta" {
				t.Fatalf("pending meta id = %q", row.ID)
			}
		}
	}
	if userRows != len(wantText) || metaIdx != userRows {
		t.Fatalf("pending steer rows = %#v lines=%q", rows, lines)
	}

	// Delivery swaps the pending tail block for a real user part, drops the
	// hourglass flag, and keeps the original queued timestamp.
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.inbox.delivered", Data: map[string]any{
		"sessionID": "ses_main", "inboxID": "inbox_steer",
	}, Created: 1700000005000}) {
		t.Fatal("delivered event was not applied")
	}
	rows, _ = buildExternalRows(rec.External)
	metaIdx = -1
	userRows = 0
	foundPart := false
	for i, row := range rows {
		if row.Kind == "user" {
			userRows++
			if strings.HasPrefix(row.ID, "part:inbox_steer:") {
				foundPart = true
			}
		}
		if row.Kind == "user-meta" {
			metaIdx = i
			if row.Pending {
				t.Fatalf("delivered meta row kept pending flag: %#v", row)
			}
			if row.Time != 1700000000000 {
				t.Fatalf("delivered meta time = %d, want queued time 1700000000000", row.Time)
			}
		}
	}
	if userRows != len(wantText) || metaIdx != userRows || !foundPart {
		t.Fatalf("delivered user rows mismatch: rows=%#v", rows)
	}
}
