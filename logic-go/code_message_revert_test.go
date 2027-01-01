package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newCodeMessageRevertTestService(t *testing.T) (*contextService, *revealCaptureIO, *serviceViewRec) {
	t.Helper()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Remove view","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"msg_user_1","item":{"type":"user","payload":{"text":"keep me"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"msg_user_1"},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"kept reply"},"created":1700000000001}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"read","input":{"filePath":"parser.go"}},"created":1700000000002}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"read","content":[{"type":"text","text":"tool output body"}]},"created":1700000000002}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"msg_user_2","item":{"type":"user","payload":{"text":"drop me"}}},"created":1700000000010}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"msg_user_2"},"created":1700000000010}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","ordinal":0,"text":"dropped reply"},"created":1700000000011}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-message-revert", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing external Code view")
	}
	return svc, ioc, rec
}

func codeRevertRowByID(t *testing.T, ext *externalViewState, id string) viewRowItem {
	t.Helper()
	rows, _ := buildExternalRows(ext)
	for _, row := range rows {
		if row.ID == id {
			return row
		}
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	t.Fatalf("missing row %q in %v", id, ids)
	return viewRowItem{}
}

func codeRevertFindPrefix(ext *externalViewState, prefix string) viewRowItem {
	rows, _ := buildExternalRows(ext)
	for _, row := range rows {
		if strings.HasPrefix(row.ID, prefix) {
			return row
		}
	}
	return viewRowItem{}
}

func codeRevertReq(t *testing.T, action, rowID string) string {
	t.Helper()
	req, _ := json.Marshal(map[string]any{
		"v": 1, "id": "revert-" + action, "op": "code-row",
		"action": action, "session": "ses_main", "row_id": rowID,
	})
	return string(req)
}

func TestCodeRowRemoveFromHereReloadsTranscript(t *testing.T) {
	svc, ioc, rec := newCodeMessageRevertTestService(t)
	ext := rec.External
	ext.Agent = "planner"
	ext.Model = "m-keep"
	ext.Provider = "prov-keep"
	ext.Variant = "high"
	ext.Thinking = "medium"
	ext.Prompt.Queued = []externalQueuedPrompt{{InboxID: "pending_queued", Text: "still queued"}}
	if ext.heldPrompts == nil {
		ext.heldPrompts = map[string]string{}
	}
	ext.heldPrompts["pending_queued"] = "still queued"
	seq := svc.seq
	// Click the user meta row: Bred offers Remove From Here on the timestamp
	// row as well as the user message bubble.
	row := codeRevertRowByID(t, ext, "part:msg_user_2:meta")
	r := revealReq(t, svc, ioc, codeRevertReq(t, "remove-from-here", row.ID))
	if r["ok"] != true || r["action"] != "remove-from-here" ||
		r["message_id"] != "msg_user_2" || r["removed_row_id"] != row.ID {
		t.Fatalf("remove-from-here response mismatch: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("remove-from-here seq=%d want %d", svc.seq, seq+1)
	}
	if _, ok := r["view"].(map[string]any); !ok {
		t.Fatalf("remove-from-here response missing view snapshot: %v", r)
	}
	rows, _ := buildExternalRows(ext)
	var ids []string
	for _, rr := range rows {
		ids = append(ids, rr.ID)
		if strings.Contains(rr.ID, "msg_user_2") || strings.Contains(rr.ID, "msg_2") {
			t.Fatalf("removed message row remained after revert: %v", ids)
		}
	}
	hasUser1 := false
	hasMsg1 := false
	for _, rr := range rows {
		if rr.ID == "part:msg_user_1" {
			hasUser1 = true
		}
		if strings.HasPrefix(rr.ID, "part:msg_1:text:") {
			hasMsg1 = true
		}
	}
	if !hasUser1 || !hasMsg1 {
		t.Fatalf("kept prefix missing after reload: %v", ids)
	}
	if ext.Agent != "planner" || ext.Model != "m-keep" ||
		ext.Provider != "prov-keep" || ext.Variant != "high" ||
		ext.Thinking != "medium" {
		t.Fatalf("remove-from-here clobbered session metadata: %+v", ext)
	}
	if len(ext.Prompt.Queued) != 1 || ext.Prompt.Queued[0].InboxID != "pending_queued" {
		t.Fatalf("queued prompts not preserved: %+v", ext.Prompt.Queued)
	}
	if ext.Status != "idle" || ext.Prompt.Active {
		t.Fatalf("removed session should stay usable/idle: status=%q active=%v",
			ext.Status, ext.Prompt.Active)
	}
}

func TestCodeRowRemoveFromHereUserRowAndValidation(t *testing.T) {
	svc, ioc, rec := newCodeMessageRevertTestService(t)
	ext := rec.External
	row := codeRevertRowByID(t, ext, "part:msg_user_2")
	r := revealReq(t, svc, ioc, codeRevertReq(t, "remove-from-here", row.ID))
	if r["ok"] != true || r["message_id"] != "msg_user_2" {
		t.Fatalf("user row remove-from-here failed: %v", r)
	}
	if len(ext.Parts) == 0 {
		t.Fatal("remove-from-here cleared the whole transcript")
	}

	// Assistant rows are not offered/removable.
	svc2, ioc2, rec2 := newCodeMessageRevertTestService(t)
	ext2 := rec2.External
	assistant := codeRevertFindPrefix(ext2, "part:msg_1:text:")
	if assistant.ID == "" {
		t.Fatalf("fixture missing assistant row: %+v", ext2.Parts)
	}
	partsBefore := len(ext2.Parts)
	seqBefore := svc2.seq
	r = revealReq(t, svc2, ioc2, codeRevertReq(t, "remove-from-here", assistant.ID))
	if r["ok"] == true || r["code"] != "not_user_message" || r["no_mutation"] != true {
		t.Fatalf("assistant remove-from-here should reject: %v", r)
	}
	if len(ext2.Parts) != partsBefore || svc2.seq != seqBefore {
		t.Fatalf("rejected assistant remove mutated state: parts %d->%d seq %d->%d",
			partsBefore, len(ext2.Parts), seqBefore, svc2.seq)
	}

	// Unknown row is rejected with no mutation.
	seqBefore = svc2.seq
	r = revealReq(t, svc2, ioc2, codeRevertReq(t, "remove-from-here", "part:missing"))
	if r["ok"] == true || r["code"] != "row_not_found" {
		t.Fatalf("unknown row remove-from-here should reject: %v", r)
	}
	if len(ext2.Parts) != partsBefore || svc2.seq != seqBefore {
		t.Fatalf("unknown row remove mutated state: parts %d->%d seq %d->%d",
			partsBefore, len(ext2.Parts), seqBefore, svc2.seq)
	}

	// Busy state rejects with agent_busy and no mutation.
	user := codeRevertRowByID(t, ext2, "part:msg_user_2")
	for _, busy := range []struct {
		name string
		set  func()
	}{
		{"status-busy", func() { ext2.Status = "busy" }},
		{"prompt-active", func() { ext2.Status = "idle"; ext2.Prompt.Active = true }},
		{"lane-running", func() { ext2.Status = "running"; ext2.Prompt.Active = false }},
	} {
		ext2.Status = "idle"
		ext2.Prompt.Active = false
		busy.set()
		partsBefore = len(ext2.Parts)
		seqBefore = svc2.seq
		r = revealReq(t, svc2, ioc2, codeRevertReq(t, "remove-from-here", user.ID))
		if r["ok"] == true || r["code"] != "agent_busy" ||
			r["error"] != "Agent is busy" || r["no_mutation"] != true {
			t.Fatalf("%s remove-from-here should reject busy: %v", busy.name, r)
		}
		if len(ext2.Parts) != partsBefore || svc2.seq != seqBefore {
			t.Fatalf("%s busy rejection mutated state: parts %d->%d seq %d->%d",
				busy.name, partsBefore, len(ext2.Parts), seqBefore, svc2.seq)
		}
	}
}

func TestFixtureAdapterRevertMessageFiltersHistory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_rev","title":"Revert"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_rev","inboxID":"u1","item":{"type":"user","payload":{"text":"one"}}},"created":1}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_rev","inboxID":"u1"},"created":1}
{"type":"session.text.ended","data":{"sessionID":"ses_rev","assistantMessageID":"a1","ordinal":0,"text":"reply one"},"created":2}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_rev","inboxID":"u2","item":{"type":"user","payload":{"text":"two"}}},"created":3}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_rev","inboxID":"u2"},"created":3}
{"type":"session.text.ended","data":{"sessionID":"ses_rev","assistantMessageID":"a2","ordinal":0,"text":"reply two"},"created":4}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := newFixtureAdapter(path)
	if err != nil {
		t.Fatal(err)
	}
	events, err := a.RevertMessage("ses_rev", "u2")
	if err != nil {
		t.Fatalf("fixture revert failed: %v", err)
	}
	for _, ev := range events {
		for _, key := range []string{"assistantMessageID", "messageID", "inboxID", "inboxId"} {
			if GetStr(ev.Data, key) == "u2" || GetStr(ev.Data, key) == "a2" {
				t.Fatalf("fixture revert kept removed message event: %+v", ev)
			}
		}
	}
	sawU1 := false
	sawA1 := false
	for _, ev := range events {
		if GetStr(ev.Data, "inboxID") == "u1" {
			sawU1 = true
		}
		if GetStr(ev.Data, "assistantMessageID") == "a1" {
			sawA1 = true
		}
	}
	if !sawU1 || !sawA1 {
		t.Fatalf("fixture revert dropped kept prefix: %+v", events)
	}
	if _, err := a.RevertMessage("ses_rev", "missing"); !strings.Contains(err.Error(), "message not found") {
		t.Fatalf("fixture revert missing message error = %v", err)
	}
}
