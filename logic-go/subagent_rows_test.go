package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubagentTaskLinePromptAndStateMarks(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Main","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_sub","name":"subagent","input":{"description":"scan tests","agent":"explore","subagent_type":"explore","prompt":"Find parser tests"},"metadata":{"sessionID":"ses_sub"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_sub","parentID":"ses_main","title":"scan tests","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_sub"}}
{"type":"session.tool.called","data":{"sessionID":"ses_sub","assistantMessageID":"msg_sub","id":"call_read","name":"read","input":{"filePath":"parser.go","line":3}},"created":1700000000001}
{"type":"session.tool.success","data":{"sessionID":"ses_sub","assistantMessageID":"msg_sub","id":"call_read","content":[{"type":"text","text":"line 3"}],"metadata":{"filePath":"parser.go","line":3}},"created":1700000000002}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-subagent-rows", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	adapterID := svc.primaryAdapterID()
	mainRec := svc.vm.findExternal(adapterID, "ses_main")
	subRec := svc.vm.findExternal(adapterID, "ses_sub")
	if mainRec == nil || mainRec.External == nil || subRec == nil || subRec.External == nil {
		t.Fatal("missing main/sub external views")
	}
	rowsText := func(rec *serviceViewRec) []string {
		t.Helper()
		_, lines := rec.External.allRowsLines()
		return lines
	}
	mustContain := func(lines []string, want string) {
		t.Helper()
		for _, l := range lines {
			if strings.Contains(l, want) {
				return
			}
		}
		t.Fatalf("missing row containing %q in %#v", want, lines)
	}
	mustNotContain := func(lines []string, bad string) {
		t.Helper()
		for _, l := range lines {
			if strings.Contains(l, bad) {
				t.Fatalf("unexpected row containing %q in %#v", bad, lines)
			}
		}
	}

	// Main Task line uses Bred's Task label + running mark, not the generic
	// subagent tool input dump.
	mainLines := rowsText(mainRec)
	mustContain(mainLines, "Task: scan tests (explore agent) ◌")
	mustNotContain(mainLines, "subagent description=")
	mustNotContain(mainLines, "prompt=Find parser tests")
	// Child lane starts with the task prompt as a user message and shows its
	// own tool line (read).
	subLines := rowsText(subRec)
	mustContain(subLines, "Find parser tests")
	mustContain(subLines, "read filePath=parser.go ✔")

	// Child lane state updates rewrite the live Task mark in place: done ✔,
	// stopped ▪, error ✘.
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.succeeded", Data: map[string]any{"sessionID": "ses_sub"}}) {
		t.Fatal("child succeeded event did not change state")
	}
	mustContain(rowsText(mainRec), "Task: scan tests (explore agent) ✔")
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.started", Data: map[string]any{"sessionID": "ses_sub"}}) {
		t.Fatal("child restart event did not change state")
	}
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.interrupted", Data: map[string]any{"sessionID": "ses_sub"}}) {
		t.Fatal("child interrupted event did not change state")
	}
	mustContain(rowsText(mainRec), "Task: scan tests (explore agent) ▪")
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.started", Data: map[string]any{"sessionID": "ses_sub"}}) {
		t.Fatal("child error-run start event did not change state")
	}
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.failed", Data: map[string]any{
		"sessionID": "ses_sub", "error": map[string]any{"message": "worker failed"},
	}}) {
		t.Fatal("child failed event did not change state")
	}
	mustContain(rowsText(mainRec), "Task: scan tests (explore agent) ✘")

	// A later inbox delivery of the same task prompt must not duplicate the
	// user message seeded from the subagent tool input.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.inbox.enqueued", Data: map[string]any{
		"sessionID": "ses_sub", "inboxID": "inbox_task",
		"item": map[string]any{"type": "user", "payload": map[string]any{"text": "Find parser tests"}},
	}})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.inbox.delivered", Data: map[string]any{
		"sessionID": "ses_sub", "inboxID": "inbox_task",
	}})
	userRows := 0
	for _, r := range func() []viewRowItem { rs, _ := subRec.External.allRowsLines(); return rs }() {
		if r.Kind == "user" && r.Text == "Find parser tests" {
			userRows++
		}
	}
	if userRows != 1 {
		t.Fatalf("task prompt duplicated in child lane: user rows=%d want 1", userRows)
	}
}

func TestSubagentBackgroundLaunchKeepsRunningLaneMark(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Main","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_sub","name":"subagent","input":{"description":"background work","agent":"explore","prompt":"Work in background"},"metadata":{"sessionID":"ses_sub"}},"created":1700000000000}
{"type":"session.created","data":{"sessionID":"ses_sub","parentID":"ses_main","title":"background work","agent":"explore"}}
{"type":"session.execution.started","data":{"sessionID":"ses_sub"}}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_sub","name":"subagent","content":[{"type":"text","text":"The subagent is working in the background."}],"metadata":{"sessionID":"ses_sub","status":"running","truncated":false}},"created":1700000000001}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-subagent-background", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	adapterID := svc.primaryAdapterID()
	mainRec := svc.vm.findExternal(adapterID, "ses_main")
	subRec := svc.vm.findExternal(adapterID, "ses_sub")
	if mainRec == nil || mainRec.External == nil || subRec == nil || subRec.External == nil {
		t.Fatal("missing main/sub external views")
	}
	if subRec.External.Status != "running" || !subRec.External.Prompt.Active ||
		subRec.External.LastTurn != "" {
		t.Fatalf("background launch marked child inactive: status=%q prompt_active=%v last_turn=%q",
			subRec.External.Status, subRec.External.Prompt.Active, subRec.External.LastTurn)
	}
	_, mainLines := mainRec.External.allRowsLines()
	foundRunning := false
	for _, l := range mainLines {
		if strings.Contains(l, "Task: background work (explore agent)") {
			foundRunning = strings.Contains(l, "◌")
			if strings.Contains(l, "✔") {
				t.Fatalf("background launch Task line shows done tick early: %q", l)
			}
		}
	}
	if !foundRunning {
		t.Fatalf("missing running Task line in %#v", mainLines)
	}
	if !svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.succeeded", Data: map[string]any{"sessionID": "ses_sub"}}) {
		t.Fatal("child succeeded event did not change state")
	}
	if subRec.External.Status != "done" || subRec.External.Prompt.Active ||
		subRec.External.LastTurn != "ok" {
		t.Fatalf("child succeeded state mismatch: status=%q prompt_active=%v last_turn=%q",
			subRec.External.Status, subRec.External.Prompt.Active, subRec.External.LastTurn)
	}
	_, mainLines = mainRec.External.allRowsLines()
	foundDone := false
	for _, l := range mainLines {
		if strings.Contains(l, "Task: background work (explore agent)") {
			foundDone = strings.Contains(l, "✔")
		}
	}
	if !foundDone {
		t.Fatalf("missing done Task line after child succeeded in %#v", mainLines)
	}
}
