package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func newCodeRowActionTestService(t *testing.T, work string) (*contextService, *revealCaptureIO) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Row actions","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_main","id":"call_diff","name":"edit","input":{"filePath":"parser.go"}}}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_main","id":"call_diff","name":"edit","content":[{"type":"text","text":"Updated parser.go"}],"metadata":{"filePath":"parser.go","diff":"@@ -3 +5 @@\n-oldA\n+newA\n@@ -20 +25 @@\n-oldC\n+newC"}}}
{"type":"permission.asked","data":{"id":"perm_1","sessionID":"ses_main","action":"edit","resources":["parser.go"]}}
{"type":"form.created","data":{"sessionID":"ses_main","form":{"id":"form_1","title":"Choose scope","fields":[{"key":"scope","title":"Scope","type":"select","options":[{"value":"all","label":"All"}]}]}}}
{"type":"session.created","data":{"sessionID":"ses_sub","parentID":"ses_main","title":"scan tests","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_sub"}}
{"type":"session.tool.called","data":{"sessionID":"ses_sub","assistantMessageID":"msg_sub","id":"call_sub_err","name":"bash","input":{"command":"ls"}}}
{"type":"session.tool.failed","data":{"sessionID":"ses_sub","assistantMessageID":"msg_sub","id":"call_sub_err","name":"bash","content":[{"type":"text","text":"exit 1"}],"error":{"message":"command failed"}}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_sub"}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-row-actions", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func TestCodeRowActionIndexValidationAndCompat(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "parser.go"),
		[]byte("line1\nline2\nline3\nline4\nline5\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newCodeRowActionTestService(t, work)

	// Baseline compatibility: activate without action_index keeps the existing
	// permission-row focus fallback and does not add additive response fields.
	seq := svc.seq
	r := revealReq(t, svc, ioc,
		`{"v":1,"id":"sel-perm","op":"code-row","action":"select","session":"ses_main","row_id":"permission:perm_1"}`)
	if r["ok"] != true || r["row_id"] != "permission:perm_1" {
		t.Fatalf("select permission row mismatch: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("select permission seq=%d want %d", svc.seq, seq+1)
	}
	seq = svc.seq
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"act-compat","op":"code-row","action":"activate","session":"ses_main"}`)
	if r["ok"] != true || r["row_action"] != "focus" || r["row_id"] != "permission:perm_1" {
		t.Fatalf("legacy activate compat mismatch: %v", r)
	}
	if _, present := r["action_index"]; present {
		t.Fatalf("legacy activate unexpectedly included action_index: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("legacy activate seq=%d want %d", svc.seq, seq+1)
	}

	// action_index validation errors never mutate or bump seq.
	beforeSeq := svc.seq
	badCases := []struct {
		name string
		line string
		code string
	}{
		{"negative", `{"v":1,"id":"aun","op":"code-row","action":"activate","session":"ses_main","action_index":-1}`, "invalid_request"},
		{"nonint", `{"v":1,"id":"aun","op":"code-row","action":"activate","session":"ses_main","action_index":"0"}`, "invalid_request"},
		{"on-select", `{"v":1,"id":"aun","op":"code-row","action":"select","session":"ses_main","row_id":"permission:perm_1","action_index":0}`, "invalid_request"},
		{"out-of-range", `{"v":1,"id":"aun","op":"code-row","action":"activate","session":"ses_main","action_index":99}`, "invalid_request"},
		{"non-activatable", `{"v":1,"id":"aun","op":"code-row","action":"activate","session":"ses_main","action_index":0}`, "no_row_action"},
	}
	for _, tc := range badCases {
		r = revealReq(t, svc, ioc, tc.line)
		if r["ok"] != false || r["code"] != tc.code {
			t.Fatalf("%s response mismatch: %v (want code %s)", tc.name, r, tc.code)
		}
		if svc.seq != beforeSeq {
			t.Fatalf("%s bumped seq: %d want %d", tc.name, svc.seq, beforeSeq)
		}
	}

	// Additive action_index 0 on an open-file row activates the exact diff line
	// and reports the additive field.
	seq = svc.seq
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"act-open","op":"code-row","action":"activate","session":"ses_main","row_id":"part:call_diff:diff:5","action_index":0}`)
	if r["ok"] != true || r["row_action"] != "open-file" ||
		r["path"] != "parser.go" || r["line"] != float64(25) || r["col"] != float64(1) ||
		r["action_index"] != float64(0) {
		t.Fatalf("action_index open-file mismatch: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("action_index open-file seq=%d want %d", svc.seq, seq+1)
	}

	// Additive focus action_index selects the explicit focus action and target.
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"sel-sub","op":"code-row","action":"select","session":"ses_sub","row_id":"part:call_sub_err:tool-error"}`)
	if r["ok"] != true {
		t.Fatalf("select sub tool-error mismatch: %v", r)
	}
	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"act-focus","op":"code-row","action":"activate","session":"ses_sub","row_id":"part:call_sub_err:tool-error","action_index":0}`)
	if r["ok"] != true || r["row_action"] != "focus" || r["action_index"] != float64(0) ||
		r["session"] != "ses_sub" {
		t.Fatalf("action_index focus mismatch: %v", r)
	}

	// Read-only role still denies action_index activate with no mutation.
	roIO := &revealCaptureIO{}
	ro := newContextService(sliceNew(work), roIO, "ctx-code-row-actions-ro", "read-only", 8)
	ro.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only"}`)
	if r := roIO.lastResponse(t); r["ok"] != true {
		t.Fatalf("ro hello failed: %v", r)
	}
	r = revealReq(t, ro, roIO,
		`{"v":1,"id":"ro-act","op":"code-row","action":"activate","session":"ses_main","action_index":0}`)
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only action_index response: %v", r)
	}
}
