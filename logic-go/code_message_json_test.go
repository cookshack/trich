package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newCodeMessageJSONTestService(t *testing.T, work string) (*contextService, *revealCaptureIO, *serviceViewRec) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"JSON view","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"msg_user_1","item":{"type":"user","payload":{"text":"user asks JSON"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"msg_user_1"},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"assistant text body"},"created":1700000000001}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"read","input":{"filePath":"parser.go"}},"created":1700000000002}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"read","content":[{"type":"text","text":"tool output body"}],"metadata":{"filePath":"parser.go"}},"created":1700000000002}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","ordinal":0,"text":"# Heading\n\n**bold** _code_\n\n"},"created":1700000000003}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-message-json", "edit", 8)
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
	if err := os.WriteFile(filepath.Join(work, "parser.go"), []byte("package p\n"), 0666); err != nil {
		t.Fatal(err)
	}
	return svc, ioc, rec
}

func TestCodeRowViewMessageJSON(t *testing.T) {
	work := t.TempDir()
	svc, ioc, codeRec := newCodeMessageJSONTestService(t, work)

	seq := svc.seq
	r := revealReq(t, svc, ioc, `{"v":1,"id":"view-json","op":"code-row","action":"view-json","session":"ses_main","row_id":"part:msg_1:text:0"}`)
	if r["ok"] != true || r["action"] != "view-json" ||
		r["message_id"] != "msg_1" || r["json_title"] != "code-msg-1.json" {
		t.Fatalf("view-json response mismatch: %v", r)
	}
	if r["json_bytes"] == nil || r["json_view_id"] == nil {
		t.Fatalf("view-json missing additive metadata: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("view-json seq=%d want %d", svc.seq, seq+1)
	}
	jsonViewID, _ := r["json_view_id"].(string)
	jsonRec := svc.vm.byID[jsonViewID]
	if jsonRec == nil || jsonRec.Kind != viewKindEditable {
		t.Fatalf("missing editable json view %q: %+v", jsonViewID, jsonRec)
	}
	var buf *Buffer
	for _, b := range svc.core.Buffers {
		if b.ID == jsonRec.BufferID {
			buf = b
			break
		}
	}
	if buf == nil || buf.Name != "code-msg-1.json" || !buf.Transient || buf.Mode != "json" {
		t.Fatalf("scratch buffer mismatch: %+v", buf)
	}
	if !strings.Contains(buf.Text, `"id": "msg_1"`) ||
		!strings.Contains(buf.Text, "assistant text body") ||
		!strings.Contains(buf.Text, "call_1") ||
		!strings.Contains(buf.Text, "tool output body") {
		t.Fatalf("json buffer missing message content: %s", buf.Text)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(buf.Text), &decoded); err != nil {
		t.Fatalf("json buffer invalid JSON: %v", err)
	}
	if decoded["role"] != "assistant" || decoded["sessionID"] != "ses_main" {
		t.Fatalf("json message metadata mismatch: %v", decoded)
	}
	parts, _ := decoded["parts"].([]any)
	if len(parts) < 2 {
		t.Fatalf("json message parts grouped wrong: %v", decoded["parts"])
	}

	// User message row uses its inbox/message id and role user.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"view-json-user","op":"code-row","action":"view-json","session":"ses_main","row_id":"part:msg_user_1"}`)
	if r["ok"] != true || r["message_id"] != "msg_user_1" ||
		r["json_title"] != "code-msg-user_1.json" {
		t.Fatalf("user view-json response mismatch: %v", r)
	}
	if !strings.Contains(r["json_view_id"].(string), "view-") {
		t.Fatalf("unexpected user json view id: %v", r)
	}
	userView := svc.vm.byID[r["json_view_id"].(string)]
	if userView == nil {
		t.Fatal("missing user json view")
	}
	var ubuf *Buffer
	for _, b := range svc.core.Buffers {
		if b.ID == userView.BufferID {
			ubuf = b
			break
		}
	}
	if ubuf == nil || !strings.Contains(ubuf.Text, `"role": "user"`) ||
		!strings.Contains(ubuf.Text, "user asks JSON") {
		t.Fatalf("user json buffer mismatch: %+v", ubuf)
	}

	// Non-message rows reject cleanly with no mutation.
	rows, _ := buildExternalRows(codeRec.External)
	nonMessage := -1
	for _, row := range rows {
		if !strings.HasPrefix(row.ID, "part:") {
			nonMessage = row.Row
			break
		}
	}
	if nonMessage < 0 {
		t.Fatalf("fixture missing non-message row: %+v", rows)
	}
	before := svc.seq
	req, _ := json.Marshal(map[string]any{
		"v": 1, "id": "view-json-bad", "op": "code-row",
		"action": "view-json", "session": "ses_main", "row": nonMessage,
	})
	r = revealReq(t, svc, ioc, string(req))
	if r["ok"] == true || r["code"] != "no_message" || r["no_mutation"] != true {
		t.Fatalf("non-message view-json should reject: %v", r)
	}
	if svc.seq != before {
		t.Fatalf("rejected view-json mutated seq: %d -> %d", before, svc.seq)
	}

	// Transient scratch buffers/views never enter restore files.
	rf := svc.buildRestoreFile()
	for _, rb := range rf.Buffers {
		if strings.HasPrefix(rb.Name, "code-msg-") {
			t.Fatalf("transient JSON buffer leaked into restore: %+v", rb)
		}
	}
	for _, rv := range rf.Views {
		if strings.HasPrefix(rv.Title, "code-msg-") || strings.HasPrefix(rv.Buffer, "code-msg-") {
			t.Fatalf("transient JSON view leaked into restore: %+v", rv)
		}
	}
	// Save is rejected for the transient scratch buffer.
	saveReq, _ := json.Marshal(map[string]any{
		"v": 1, "id": "save-json", "op": "save",
	})
	svc.core.Current = -1
	for i, b := range svc.core.Buffers {
		if b.Name == "code-msg-1.json" {
			svc.core.Current = i
			break
		}
	}
	r = revealReq(t, svc, ioc, string(saveReq))
	if r["ok"] == true || r["code"] != "not_file_buffer" {
		t.Fatalf("scratch JSON save should reject: %v", r)
	}
}

func TestCodeRowCopyMessageMarkdown(t *testing.T) {
	work := t.TempDir()
	svc, ioc, codeRec := newCodeMessageJSONTestService(t, work)
	rows, _ := buildExternalRows(codeRec.External)
	findRow := func(prefix string) viewRowItem {
		for _, row := range rows {
			if strings.HasPrefix(row.ID, prefix) {
				return row
			}
		}
		t.Fatalf("fixture missing row prefix %q: %+v", prefix, rows)
		return viewRowItem{}
	}

	seq := svc.seq
	buffersBefore := len(svc.core.Buffers)
	viewsBefore := len(svc.vm.views)
	mdRow := findRow("part:msg_2:text:0")
	req, _ := json.Marshal(map[string]any{
		"v": 1, "id": "copy-md", "op": "code-row",
		"action": "copy-markdown", "session": "ses_main", "row_id": mdRow.ID,
	})
	r := revealReq(t, svc, ioc, string(req))
	wantMD := "# Heading\n\n**bold** _code_"
	if r["ok"] != true || r["action"] != "copy-markdown" ||
		r["message_id"] != "msg_2" ||
		int(r["markdown_bytes"].(float64)) != len(wantMD) {
		t.Fatalf("copy-markdown response mismatch: %v", r)
	}
	clip, _ := r["clipboard"].(map[string]any)
	if clip["action"] != "copy-message" || clip["text"] != wantMD ||
		int(clip["bytes"].(float64)) != len(wantMD) {
		t.Fatalf("copy-markdown clipboard mismatch: %#v", r["clipboard"])
	}
	if svc.seq != seq {
		t.Fatalf("copy-markdown mutated seq: %d -> %d", seq, svc.seq)
	}
	if len(svc.core.Buffers) != buffersBefore || len(svc.vm.views) != viewsBefore {
		t.Fatalf("copy-markdown created state: buffers %d->%d views %d->%d",
			buffersBefore, len(svc.core.Buffers), viewsBefore, len(svc.vm.views))
	}

	// User message raw text is trimmed and copied without opening a view.
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"copy-user","op":"code-row","action":"copy-markdown","session":"ses_main","row_id":"part:msg_user_1"}`)
	clip, _ = r["clipboard"].(map[string]any)
	if r["ok"] != true || r["message_id"] != "msg_user_1" ||
		clip["text"] != "user asks JSON" || r["clipboard"].(map[string]any)["action"] != "copy-message" {
		t.Fatalf("user copy-markdown mismatch: %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("user copy-markdown mutated seq: %d -> %d", seq, svc.seq)
	}

	// Tool rows fall back to the rendered head/label text.
	toolRow := findRow("part:call_1")
	req, _ = json.Marshal(map[string]any{
		"v": 1, "id": "copy-tool", "op": "code-row",
		"action": "copy-markdown", "session": "ses_main", "row_id": toolRow.ID,
	})
	r = revealReq(t, svc, ioc, string(req))
	clip, _ = r["clipboard"].(map[string]any)
	if r["ok"] != true || !strings.Contains(clip["text"].(string), "read") {
		t.Fatalf("tool copy-markdown mismatch: %v", r)
	}

	// Non-message rows reject cleanly with no mutation.
	req, _ = json.Marshal(map[string]any{
		"v": 1, "id": "copy-bad", "op": "code-row",
		"action": "copy-markdown", "session": "ses_main", "row_id": "status",
	})
	r = revealReq(t, svc, ioc, string(req))
	if r["ok"] == true || r["code"] != "no_message" || r["no_mutation"] != true {
		t.Fatalf("non-message copy-markdown should reject: %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("rejected copy-markdown mutated seq: %d -> %d", seq, svc.seq)
	}
}
