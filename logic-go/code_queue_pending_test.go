package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQueuedDeliveryPromptStaysNormalUntilDelivered(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}` + "\n" +
		`{"type":"session.created","data":{"sessionID":"ses_main","title":"Queue prompt","agent":"build","model":{"id":"claude-sonnet-4","providerID":"anthropic"}}}` + "\n" +
		`{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_queue","item":{"type":"user","delivery":"queue","payload":{"text":"queued yes"}}},"created":1700000000000}` + "\n"
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-queue-pending", "edit", 8)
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
	if len(rec.External.Prompt.Queued) != 0 {
		t.Fatalf("queue delivery drew a pending steer row: %#v", rec.External.Prompt.Queued)
	}
	rows, _ := buildExternalRows(rec.External)
	for _, row := range rows {
		if row.Kind == "user" || row.Kind == "user-meta" || row.Pending {
			t.Fatalf("queue delivery rendered pending/user rows before delivery: %#v", rows)
		}
	}

	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.inbox.delivered", Data: map[string]any{
		"sessionID": "ses_main", "inboxID": "inbox_queue",
	}, Created: 1700000005000}) {
		t.Fatal("delivered event was not applied")
	}
	rows, _ = buildExternalRows(rec.External)
	foundText := false
	foundMeta := false
	for _, row := range rows {
		if row.Kind == "user" && row.ID == "part:inbox_queue" && row.Text == "queued yes" {
			if row.Pending {
				t.Fatalf("delivered queue user row kept pending flag: %#v", row)
			}
			foundText = true
		}
		if row.Kind == "user-meta" {
			foundMeta = true
			if row.Pending {
				t.Fatalf("delivered queue meta row kept pending flag: %#v", row)
			}
			if row.Time != 1700000000000 {
				t.Fatalf("delivered queue meta time = %d, want enqueued time 1700000000000", row.Time)
			}
		}
	}
	if !foundText || !foundMeta {
		t.Fatalf("delivered queue prompt missing rows: %#v", rows)
	}
	if _, ok := rec.External.heldPrompts["inbox_queue"]; ok {
		t.Fatal("delivered queue prompt stayed held")
	}
}
