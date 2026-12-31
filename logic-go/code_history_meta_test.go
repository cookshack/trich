package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func newCodeHistoryMetaService(t *testing.T, seed string) (*contextService, *serviceViewRec) {
	t.Helper()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-history-meta", "edit", 8)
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
	return svc, rec
}

func codeMetaRowByID(rows []viewRowItem, id string) *viewRowItem {
	for i := range rows {
		if rows[i].ID == id {
			return &rows[i]
		}
	}
	return nil
}

func TestCodeHistoryMetaStaysPerMessage(t *testing.T) {
	t.Parallel()
	seed := `{"type":"server.connected","data":{}}` + "\n" +
		`{"type":"session.created","data":{"sessionID":"ses_main","title":"History meta","agent":"build","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}` + "\n" +
		`{"type":"session.execution.started","data":{"sessionID":"ses_main"}}` + "\n" +
		`{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_u1","agent":"build","item":{"type":"user","payload":{"text":"first turn"}}},"created":1700000000000}` + "\n" +
		`{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_u1"},"created":1700000000000}` + "\n" +
		`{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"first answer"},"created":1700000000001}` + "\n" +
		`{"type":"session.agent.selected","data":{"sessionID":"ses_main","agent":"planner"},"created":1700000000002}` + "\n" +
		`{"type":"session.model.selected","data":{"sessionID":"ses_main","model":{"id":"gpt-5","providerID":"openai","variant":"low"}},"created":1700000000002}` + "\n" +
		`{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_u2","agent":"planner","item":{"type":"user","payload":{"text":"second turn"}}},"created":1700000000003}` + "\n" +
		`{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_u2"},"created":1700000000003}` + "\n" +
		`{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","ordinal":0,"text":"second answer"},"created":1700000000004}` + "\n" +
		`{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}` + "\n"
	svc, rec := newCodeHistoryMetaService(t, seed)
	checkMeta := func(phase string) {
		rows, _ := buildExternalRows(rec.External)
		u1 := codeMetaRowByID(rows, "part:inbox_u1:meta")
		u2 := codeMetaRowByID(rows, "part:inbox_u2:meta")
		m1 := codeMetaRowByID(rows, "part:msg_1:text:0:meta")
		m2 := codeMetaRowByID(rows, "part:msg_2:text:0:meta")
		if u1 == nil || u2 == nil || m1 == nil || m2 == nil {
			t.Fatalf("%s: missing meta rows: %#v", phase, rows)
		}
		if u1.Agent != "build" || u2.Agent != "planner" {
			t.Fatalf("%s: user meta agents = %q/%q, want build/planner",
				phase, u1.Agent, u2.Agent)
		}
		if m1.Model != "claude-sonnet-4" || m1.Variant != "high" ||
			m2.Model != "gpt-5" || m2.Variant != "low" {
			t.Fatalf("%s: assistant meta models = %s:%s / %s:%s, want claude-sonnet-4:high / gpt-5:low",
				phase, m1.Model, m1.Variant, m2.Model, m2.Variant)
		}
	}
	checkMeta("replayed")

	// Later session-wide switches must not rewrite historical rows.
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.agent.selected", Data: map[string]any{
		"sessionID": "ses_main", "agent": "build",
	}}) {
		t.Fatal("agent switch was not applied")
	}
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.model.selected", Data: map[string]any{
		"sessionID": "ses_main",
		"model":     map[string]any{"id": "claude-sonnet-4", "providerID": "anthropic", "variant": "high"},
	}}) {
		t.Fatal("model switch was not applied")
	}
	checkMeta("after session switches")

	// A steer enqueued under build keeps the build label even when the
	// session switches to planner before delivery.
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.inbox.enqueued", Created: 1700000000100, Data: map[string]any{
		"sessionID": "ses_main", "inboxID": "inbox_steer",
		"item": map[string]any{"type": "user", "payload": map[string]any{"text": "steer me"}},
	}}) {
		t.Fatal("steer enqueue was not applied")
	}
	rows, _ := buildExternalRows(rec.External)
	pending := codeMetaRowByID(rows, "queued:inbox_steer:meta")
	if pending == nil || pending.Agent != "build" {
		t.Fatalf("pending steer meta agent = %#v, want build", pending)
	}
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.agent.selected", Data: map[string]any{
		"sessionID": "ses_main", "agent": "planner",
	}}) {
		t.Fatal("steer agent switch was not applied")
	}
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.inbox.delivered", Created: 1700000000200, Data: map[string]any{
		"sessionID": "ses_main", "inboxID": "inbox_steer",
	}}) {
		t.Fatal("steer delivery was not applied")
	}
	rows, _ = buildExternalRows(rec.External)
	delivered := codeMetaRowByID(rows, "part:inbox_steer:meta")
	if delivered == nil || delivered.Agent != "build" {
		t.Fatalf("delivered steer meta agent = %#v, want build", delivered)
	}
}
