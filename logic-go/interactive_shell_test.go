package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func interactiveOpen(t *testing.T, svc *contextService, ioc *revealCaptureIO, extra map[string]any) (string, map[string]any) {
	t.Helper()
	req := map[string]any{"id": "shell-open", "op": "shell-open"}
	for k, v := range extra {
		req[k] = v
	}
	r := shellReq(t, svc, ioc, req)
	if r["ok"] != true {
		t.Fatalf("shell-open failed: %v", r)
	}
	id, _ := r["view_id"].(string)
	if id == "" {
		t.Fatalf("shell-open missing view_id: %v", r)
	}
	return id, r
}

func interactiveInput(t *testing.T, svc *contextService, ioc *revealCaptureIO, fields map[string]any) map[string]any {
	t.Helper()
	req := map[string]any{"id": "shell-input", "op": "shell-input"}
	for k, v := range fields {
		req[k] = v
	}
	if _, ok := req["action"]; !ok {
		req["action"] = "enter"
	}
	return shellReq(t, svc, ioc, req)
}

func interactiveWaitIdle(t *testing.T, svc *contextService, viewID string) *shellViewState {
	t.Helper()
	rec := shellOutputView(t, svc, viewID)
	pumpShellEvents(t, svc, func() bool {
		return !rec.Output.Busy && !rec.Output.Running || !rec.Output.Busy
	})
	return rec.Output
}

func TestInteractiveShellFollowsOutputBottom(t *testing.T) {
	t.Parallel()
	svc, ioc := newShellTestService(t, t.TempDir(), "edit")
	viewID, _ := interactiveOpen(t, svc, ioc, nil)
	p := svc.vm.paneForView(viewID)
	if p == nil {
		t.Fatalf("interactive shell pane missing")
	}
	r := interactiveInput(t, svc, ioc, map[string]any{
		"view": viewID, "action": "enter",
		"input": "i=0; while [ $i -lt 60 ]; do i=$((i+1)); echo line-$i; done",
	})
	if r["ok"] != true {
		t.Fatalf("long shell input failed: %v", r)
	}
	rec := shellOutputView(t, svc, viewID)
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Busy })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-after-output", "op": "view"})
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	maxScroll := rec.Output.lineCount() - paneTableRowsFor(rec, viewports[p.ID].Rows)
	if maxScroll < 1 {
		maxScroll = 1
	}
	if p.ScrollY != maxScroll || !p.codeFollowBottom {
		t.Fatalf("shell output did not follow bottom: y=%d max=%d pin=%v init=%v rows=%d lines=%d view=%s paneView=%s",
			p.ScrollY, maxScroll, p.codeFollowBottom, p.codeFollowInit,
			viewports[p.ID].Rows, rec.Output.lineCount(), viewID, p.View)
	}
	// Scrolling up unpins; submitting another command re-pins to the end.
	r = shellReq(t, svc, ioc, map[string]any{
		"id": "scroll-up", "op": "view-scroll", "pane": p.ID, "y": 0,
	})
	if r["ok"] != true || p.ScrollY != 0 || p.codeFollowBottom {
		t.Fatalf("shell scroll-up did not unpin: r=%v y=%d pin=%v",
			r, p.ScrollY, p.codeFollowBottom)
	}
	r = interactiveInput(t, svc, ioc, map[string]any{
		"view": viewID, "action": "enter", "input": "echo tail",
	})
	if r["ok"] != true {
		t.Fatalf("second shell input failed: %v", r)
	}
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Busy })
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view-after-tail", "op": "view"})
	_, viewports, _ = svc.vm.buildLayout(svc.core)
	maxScroll = rec.Output.lineCount() - paneTableRowsFor(rec, viewports[p.ID].Rows)
	if maxScroll < 1 {
		maxScroll = 1
	}
	if p.ScrollY != maxScroll || !p.codeFollowBottom {
		t.Fatalf("second shell command did not re-pin bottom: y=%d max=%d pin=%v",
			p.ScrollY, maxScroll, p.codeFollowBottom)
	}
}

func TestInteractiveShellOpenReuseAndCommandLifecycle(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	open := shellReq(t, svc, ioc, map[string]any{
		"id": "open-file", "op": "open-file", "path": "sub/a.txt",
	})
	if open["ok"] != true {
		t.Fatalf("open-file failed: %v", open)
	}
	viewID, r := interactiveOpen(t, svc, ioc, nil)
	if r["reused"] != false || r["started"] != true {
		t.Fatalf("first open reuse/started mismatch: %v", r)
	}
	rec := shellOutputView(t, svc, viewID)
	out := rec.Output
	if !out.Interactive || !out.Running || out.Busy || out.Status != shellStatusRunning ||
		out.Cwd != "sub" || rec.Surface != shellSurfaceShell || rec.Title != "Shell" {
		t.Fatalf("initial interactive state mismatch: %+v title=%q", out, rec.Title)
	}
	if strings.Join(out.lines, "\n") != "$ " || out.buf == nil || out.buf.Point != 2 {
		t.Fatalf("initial prompt/buffer mismatch: lines=%#v buf=%+v", out.lines, out.buf)
	}
	pid1 := out.shellPID
	viewID2, r2 := interactiveOpen(t, svc, ioc, nil)
	if viewID2 != viewID || r2["reused"] != true || r2["started"] != false {
		t.Fatalf("reuse mismatch: id=%s r=%v", viewID2, r2)
	}
	if out.shellPID != pid1 || !out.Running || out.Busy {
		t.Fatalf("reuse restarted live shell: pid=%d -> %d", pid1, out.shellPID)
	}

	// Buffer-line entry path (type into the prompt line then Enter derives the
	// command from the editable transient buffer).
	typed := shellReq(t, svc, ioc, map[string]any{
		"id": "type-pwd", "op": "apply", "event": []any{"type", "pwd"},
	})
	if typed["ok"] != true {
		t.Fatalf("type into shell prompt failed: %v", typed)
	}
	enter := interactiveInput(t, svc, ioc, nil)
	if enter["ok"] != true || enter["submitted"] != true {
		t.Fatalf("enter failed: %v", enter)
	}
	if !out.Busy || !out.Running || out.CommandExit != nil {
		t.Fatalf("busy state after submit mismatch: %+v", out)
	}
	interactiveWaitIdle(t, svc, viewID)
	if out.Busy || !out.Running || out.CommandExit == nil || *out.CommandExit != 0 {
		t.Fatalf("command completion state mismatch: %+v", out)
	}
	text := strings.Join(out.lines, "\n")
	if !strings.Contains(text, "$ pwd") || !strings.Contains(text, "sub") ||
		!strings.HasSuffix(text, "$ ") {
		t.Fatalf("pwd transcript mismatch: %q", text)
	}
	// Explicit input, cwd update, non-zero exit status, no trailing newline.
	enter = interactiveInput(t, svc, ioc, map[string]any{"input": "cd .."})
	if enter["ok"] != true {
		t.Fatalf("cd .. failed: %v", enter)
	}
	interactiveWaitIdle(t, svc, viewID)
	if out.Cwd != "." {
		t.Fatalf("cwd after cd .. = %q want .", out.Cwd)
	}
	enter = interactiveInput(t, svc, ioc, map[string]any{"input": "false"})
	if enter["ok"] != true {
		t.Fatalf("false failed: %v", enter)
	}
	interactiveWaitIdle(t, svc, viewID)
	if out.CommandExit == nil || *out.CommandExit != 1 {
		t.Fatalf("false command exit = %v want 1", out.CommandExit)
	}
	enter = interactiveInput(t, svc, ioc, map[string]any{"input": `printf 'no-newline'`})
	if enter["ok"] != true {
		t.Fatalf("printf failed: %v", enter)
	}
	interactiveWaitIdle(t, svc, viewID)
	text = strings.Join(out.lines, "\n")
	if !strings.Contains(text, "no-newline") || !strings.HasSuffix(text, "\n$ ") {
		t.Fatalf("no-newline output/prompt mismatch: %q", text)
	}
}

func TestInteractiveShellStreamingAndAsyncFinish(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := interactiveOpen(t, svc, ioc, nil)
	rec := shellOutputView(t, svc, viewID)
	start := time.Now()
	r := interactiveInput(t, svc, ioc, map[string]any{
		"input": `printf start; sleep 0.30; printf end`,
	})
	if r["ok"] != true {
		t.Fatalf("async input failed: %v", r)
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("shell-input blocked the loop for %v", time.Since(start))
	}
	if !rec.Output.Busy || !rec.Output.Running {
		t.Fatalf("expected busy/running after submit: %+v", rec.Output)
	}
	vstart := time.Now()
	vr := shellReq(t, svc, ioc, map[string]any{"id": "mid-view", "op": "view"})
	if vr["ok"] != true || time.Since(vstart) > 200*time.Millisecond {
		t.Fatalf("view while command running failed/slow: %v %v", vr["ok"], time.Since(vstart))
	}
	pumpShellEvents(t, svc, func() bool {
		return strings.Contains(strings.Join(rec.Output.lines, "\n"), "start") && rec.Output.Busy
	})
	if !rec.Output.Busy {
		t.Fatal("command finished before streamed start check")
	}
	interactiveWaitIdle(t, svc, viewID)
	text := strings.Join(rec.Output.lines, "\n")
	if !strings.Contains(text, "start") || !strings.Contains(text, "end") ||
		rec.Output.CommandExit == nil || *rec.Output.CommandExit != 0 {
		t.Fatalf("streamed output/status mismatch: %+v lines=%q", rec.Output, text)
	}
}

func TestInteractiveShellHistoryRecall(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := interactiveOpen(t, svc, ioc, nil)
	rec := shellOutputView(t, svc, viewID)
	for _, cmd := range []string{"echo one", "echo two"} {
		r := interactiveInput(t, svc, ioc, map[string]any{"input": cmd})
		if r["ok"] != true {
			t.Fatalf("run %q failed: %v", cmd, r)
		}
		interactiveWaitIdle(t, svc, viewID)
	}
	// Type a draft, then recall newest/older and restore the draft.
	if r := shellReq(t, svc, ioc, map[string]any{
		"id": "draft", "op": "apply", "event": []any{"type", "echo draft"},
	}); r["ok"] != true {
		t.Fatalf("draft type failed: %v", r)
	}
	hist := func(action, direction string) map[string]any {
		fields := map[string]any{"action": action}
		if direction != "" {
			fields["direction"] = direction
		}
		return interactiveInput(t, svc, ioc, fields)
	}
	h := hist("history", "previous")
	if h["ok"] != true || h["changed"] != true || rec.Output.lines[len(rec.Output.lines)-1] != "$ echo two" {
		t.Fatalf("history previous 1 mismatch: %v line=%q", h, rec.Output.lines[len(rec.Output.lines)-1])
	}
	h = hist("history", "previous")
	if h["ok"] != true || rec.Output.lines[len(rec.Output.lines)-1] != "$ echo one" {
		t.Fatalf("history previous 2 mismatch: %v line=%q", h, rec.Output.lines[len(rec.Output.lines)-1])
	}
	before := svc.seq
	h = hist("history", "previous")
	if h["ok"] != true || h["changed"] != false || svc.seq != before {
		t.Fatalf("history start no-mutation mismatch: %v seq %d->%d", h, before, svc.seq)
	}
	h = hist("next", "")
	if h["ok"] != true || rec.Output.lines[len(rec.Output.lines)-1] != "$ echo two" {
		t.Fatalf("history next mismatch: %v line=%q", h, rec.Output.lines[len(rec.Output.lines)-1])
	}
	h = hist("next", "")
	if h["ok"] != true || rec.Output.lines[len(rec.Output.lines)-1] != "$ echo draft" {
		t.Fatalf("history draft restore mismatch: %v line=%q", h, rec.Output.lines[len(rec.Output.lines)-1])
	}
	before = svc.seq
	h = hist("next", "")
	if h["ok"] != true || h["changed"] != false || svc.seq != before {
		t.Fatalf("history end no-mutation mismatch: %v seq %d->%d", h, before, svc.seq)
	}
	// History entries stay out of the serialized output metadata.
	vr := shellReq(t, svc, ioc, map[string]any{"id": "view-history", "op": "view"})
	raw, _ := json.Marshal(vr)
	var view map[string]any
	_ = json.Unmarshal(raw, &view)
	vobj, _ := view["view"].(map[string]any)
	if vobj != nil {
		if views, ok := vobj["views"].([]any); ok {
			for _, item := range views {
				vm, _ := item.(map[string]any)
				if vm != nil && vm["id"] == viewID {
					if outObj, ok := vm["output"].(map[string]any); ok {
						for k := range outObj {
							if strings.Contains(strings.ToLower(k), "history") {
								t.Fatalf("view leaked history metadata field %q", k)
							}
						}
					}
				}
			}
		}
	}
}

func TestInteractiveShellClearInterruptExitAndClose(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "keep.txt"), []byte("keep\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	if r := shellReq(t, svc, ioc, map[string]any{
		"id": "open-file", "op": "open-file", "path": "keep.txt",
	}); r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	viewID, _ := interactiveOpen(t, svc, ioc, nil)
	rec := shellOutputView(t, svc, viewID)
	out := rec.Output
	r := interactiveInput(t, svc, ioc, map[string]any{"input": "echo clear-me"})
	if r["ok"] != true {
		t.Fatalf("clear setup failed: %v", r)
	}
	interactiveWaitIdle(t, svc, viewID)
	pid := out.shellPID
	r = interactiveInput(t, svc, ioc, map[string]any{"action": "clear"})
	if r["ok"] != true || out.OutputBytes != 0 || out.Truncated || len(out.lines) != 1 ||
		out.lines[0] != "$ " || out.shellPID != pid || !out.Running {
		t.Fatalf("clear mismatch: %v lines=%#v bytes=%d pid=%d", r, out.lines, out.OutputBytes, out.shellPID)
	}
	// History survives clear; clear command recall then use a long command.
	h := interactiveInput(t, svc, ioc, map[string]any{"action": "history", "direction": "previous"})
	if h["ok"] != true || out.lines[len(out.lines)-1] != "$ echo clear-me" {
		t.Fatalf("history after clear mismatch: %v line=%q", h, out.lines[len(out.lines)-1])
	}
	r = interactiveInput(t, svc, ioc, map[string]any{"input": "sleep 5"})
	if r["ok"] != true {
		t.Fatalf("sleep input failed: %v", r)
	}
	if !out.Busy {
		t.Fatal("sleep not busy")
	}
	// Running history/clear/enter reject with no mutation.
	before := svc.seq
	for _, fields := range []map[string]any{
		{"action": "enter", "input": "echo no"},
		{"action": "history", "direction": "previous"},
		{"action": "clear"},
	} {
		rr := interactiveInput(t, svc, ioc, fields)
		if rr["ok"] != false || rr["code"] != "event_failed" ||
			rr["no_mutation"] != true || svc.seq != before {
			t.Fatalf("busy %v not rejected no-mutation: %v", fields, rr)
		}
	}
	ir := shellReq(t, svc, ioc, map[string]any{"id": "interrupt", "op": "shell-interrupt", "view": viewID})
	if ir["ok"] != true || ir["interrupted"] != true {
		t.Fatalf("interrupt failed: %v", ir)
	}
	interactiveWaitIdle(t, svc, viewID)
	if !out.Running || out.Busy || out.CommandExit == nil || *out.CommandExit == 0 {
		t.Fatalf("interrupted command state mismatch: %+v", out)
	}
	if got := out.lines[len(out.lines)-1]; got != "$ " {
		t.Fatalf("prompt not restored after interrupt: %q", got)
	}
	if r := interactiveInput(t, svc, ioc, map[string]any{"input": "printf survived"}); r["ok"] != true {
		t.Fatalf("post-interrupt command failed: %v", r)
	}
	interactiveWaitIdle(t, svc, viewID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "survived") {
		t.Fatalf("shell did not survive interrupt: %q", strings.Join(out.lines, "\n"))
	}
	// Idle interrupt rejects no-mutation.
	before = svc.seq
	ir = shellReq(t, svc, ioc, map[string]any{"id": "interrupt-idle", "op": "shell-interrupt", "view": viewID})
	if ir["ok"] != false || ir["code"] != "event_failed" || ir["no_mutation"] != true || svc.seq != before {
		t.Fatalf("idle interrupt not rejected: %v", ir)
	}
	// exit ends the process and records exit status; further input/edits fail.
	r = interactiveInput(t, svc, ioc, map[string]any{"input": "exit 7"})
	if r["ok"] != true {
		t.Fatalf("exit input failed: %v", r)
	}
	pumpShellEvents(t, svc, func() bool { return !out.Running })
	if out.Running || out.Busy || out.Status != shellStatusExited ||
		out.ExitCode == nil || *out.ExitCode != 7 {
		t.Fatalf("exit state mismatch: %+v", out)
	}
	before = svc.seq
	er := interactiveInput(t, svc, ioc, map[string]any{"input": "echo no"})
	if er["ok"] != false || er["code"] != "event_failed" ||
		er["error"] != "Process has exited" || er["no_mutation"] != true || svc.seq != before {
		t.Fatalf("exited input not rejected: %v", er)
	}
	er = shellReq(t, svc, ioc, map[string]any{
		"id": "type-exited", "op": "apply", "event": []any{"type", "x"},
	})
	if er["ok"] != false || er["code"] != "event_failed" || svc.seq != before {
		t.Fatalf("exited typing not rejected: %v", er)
	}
	// shell-open restarts the same buffer with a fresh process/prompt.
	viewID2, rr := interactiveOpen(t, svc, ioc, nil)
	if viewID2 != viewID || rr["reused"] != true || rr["started"] != true {
		t.Fatalf("restart open mismatch: id=%s r=%v", viewID2, rr)
	}
	if !out.Running || out.Busy || out.ExitCode != nil || strings.Join(out.lines, "\n") != "$ " {
		t.Fatalf("restart state mismatch: %+v lines=%#v", out, out.lines)
	}
	if r := interactiveInput(t, svc, ioc, map[string]any{"input": "printf again"}); r["ok"] != true {
		t.Fatalf("restart command failed: %v", r)
	}
	interactiveWaitIdle(t, svc, viewID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "again") {
		t.Fatalf("restart command output missing: %q", strings.Join(out.lines, "\n"))
	}
	// close-buffer terminates the persistent process group and removes view.
	pid = out.shellPID
	cr := shellReq(t, svc, ioc, map[string]any{
		"id": "close-shell", "op": "close-buffer", "view": viewID,
	})
	if cr["ok"] != true || svc.vm.byID[viewID] != nil {
		t.Fatalf("close-buffer shell failed: %v", cr)
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatalf("shell process %d survived close-buffer", pid)
	}
}

func TestInteractiveShellErrorsAndRoleGating(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	ro, roIO := newShellTestService(t, work, "read-only")
	for _, req := range []map[string]any{
		{"op": "shell-open"},
		{"op": "shell-input", "action": "enter", "input": "echo no"},
		{"op": "shell-input", "action": "clear"},
		{"op": "shell-interrupt", "view": "view-0"},
	} {
		r := shellReq(t, ro, roIO, req)
		if r["ok"] != false || r["code"] != "capability_denied" || ro.seq != 0 {
			t.Fatalf("read-only %v not denied: %v", req["op"], r)
		}
	}
	svc, ioc := newShellTestService(t, work, "edit")
	// No interactive view yet.
	r := interactiveInput(t, svc, ioc, map[string]any{"input": "echo no"})
	if r["ok"] != false || r["code"] != "invalid_request" || svc.seq != 0 {
		t.Fatalf("input without shell view mismatch: %v", r)
	}
	for _, extra := range []map[string]any{
		{"cwd": "sub"},
	} {
		r = shellReq(t, svc, ioc, map[string]any{"id": "bad-open", "op": "shell-open", "cwd": extra["cwd"]})
		if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true || svc.seq != 0 {
			t.Fatalf("shell-open cwd override not rejected: %v", r)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "file.txt"), []byte("x\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if r = shellReq(t, svc, ioc, map[string]any{
		"id": "open-file", "op": "open-file", "path": "file.txt",
	}); r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	viewID, _ := interactiveOpen(t, svc, ioc, nil)
	rec := shellOutputView(t, svc, viewID)
	out := rec.Output
	// Unknown view/action/direction/input validation no mutation.
	before := svc.seq
	for _, fields := range []map[string]any{
		{"view": "view-999", "input": "echo x"},
		{"view": rec.ID, "action": "bogus"},
		{"view": rec.ID, "action": "history", "direction": "sideways"},
		{"view": rec.ID, "input": "bad\nsecond"},
		{"view": rec.ID, "input": "bad\x00x"},
		{"view": rec.ID, "input": strings.Repeat("a", shellMaxCommandBytes+1)},
		{"view": rec.ID, "input": 5},
	} {
		rr := interactiveInput(t, svc, ioc, fields)
		if rr["ok"] != false || svc.seq != before || out.Busy || out.Running != true ||
			strings.Join(out.lines, "\n") != "$ " {
			t.Fatalf("invalid shell-input %v not rejected no-mutation: %v", fields, rr)
		}
	}
	// Stale base_seq conflict no mutation.
	stale := map[string]any{
		"id": "stale", "op": "shell-input", "action": "enter",
		"input": "echo stale", "base_seq": svc.seq - 1,
	}
	rr := shellReq(t, svc, ioc, stale)
	if rr["ok"] != false || rr["code"] != "conflict" || svc.seq != before {
		t.Fatalf("stale shell-input not conflict: %v", rr)
	}
	// Blank Enter is a handled no-op returning a fresh prompt.
	bl := interactiveInput(t, svc, ioc, map[string]any{"input": "   "})
	if bl["ok"] != true || bl["submitted"] != false || out.Busy ||
		strings.Join(out.lines, "\n") != "$ " {
		t.Fatalf("blank enter mismatch: %v lines=%#v", bl, out.lines)
	}
	// Applying into a one-shot output view never treats it as interactive.
	if r = shellReq(t, svc, ioc, map[string]any{
		"id": "run-one", "op": "shell-run", "surface": "shell", "command": "printf one",
	}); r["ok"] != true {
		t.Fatalf("one-shot shell-run failed: %v", r)
	}
	oneID, _ := r["view_id"].(string)
	oneRec := shellOutputView(t, svc, oneID)
	waitShellDone(t, svc, oneID)
	if oneRec.Output.Interactive {
		t.Fatal("one-shot output marked interactive")
	}
	rr = interactiveInput(t, svc, ioc, map[string]any{"view": oneID, "input": "echo no"})
	if rr["ok"] != false || rr["code"] != "invalid_request" {
		t.Fatalf("one-shot output accepted shell-input: %v", rr)
	}
	// Close one-shot view so interactive view becomes active again.
	if r = shellReq(t, svc, ioc, map[string]any{
		"id": "close-one", "op": "close-buffer", "view": oneID,
	}); r["ok"] != true {
		t.Fatalf("close one-shot failed: %v", r)
	}
}

func TestInteractiveShellRestoreAndSecretIsolation(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	secretEnv := "interactive-env-secret-xyz"
	t.Setenv("INTERACTIVE_TEST_SECRET", secretEnv)
	t.Setenv("API_KEY", secretEnv)
	svc, ioc := newShellTestService(t, work, "command")
	svc.authToken = "SECRET-TOKEN-INTERACTIVE-XYZ"
	svc.restorePath = restorePath
	viewID, _ := interactiveOpen(t, svc, ioc, nil)
	rec := shellOutputView(t, svc, viewID)
	r := interactiveInput(t, svc, ioc, map[string]any{
		"input": `env; printf 'secret-output-xyz\n'; printf 'cut-like-secret\n'`,
	})
	if r["ok"] != true {
		t.Fatalf("secret command failed: %v", r)
	}
	interactiveWaitIdle(t, svc, viewID)
	text := strings.Join(rec.Output.lines, "\n")
	if !strings.Contains(text, "secret-output-xyz") || !strings.Contains(text, "cut-like-secret") {
		t.Fatalf("command output missing: %q", text)
	}
	if strings.Contains(text, "SECRET-TOKEN-INTERACTIVE-XYZ") ||
		strings.Contains(text, secretEnv) {
		t.Fatalf("output leaked token/env secret: %q", text)
	}
	// Run a command containing a secret-like value in history/echo too.
	r = interactiveInput(t, svc, ioc, map[string]any{"input": "printf 'cmd-secret-xyz\\n'"})
	if r["ok"] != true {
		t.Fatalf("cmd secret run failed: %v", r)
	}
	interactiveWaitIdle(t, svc, viewID)
	// Service view JSON must not contain token/env secret; output text is
	// transient view content only.
	vr := shellReq(t, svc, ioc, map[string]any{"id": "view-secret", "op": "view"})
	vraw, _ := json.Marshal(vr)
	if strings.Contains(string(vraw), "SECRET-TOKEN-INTERACTIVE-XYZ") ||
		strings.Contains(string(vraw), secretEnv) {
		t.Fatalf("service view leaked token/env secret")
	}
	// Kill-ring/cuts never ingest shell output/history.
	cuts := shellReq(t, svc, ioc, map[string]any{"id": "cuts", "op": "cuts", "action": "list"})
	craw, _ := json.Marshal(cuts)
	if strings.Contains(string(craw), "secret-output-xyz") ||
		strings.Contains(string(craw), "cut-like-secret") ||
		strings.Contains(string(craw), "cmd-secret-xyz") {
		t.Fatalf("cuts leaked shell content: %s", string(craw)[:200])
	}
	// Canonical editor state/frame stays core-only and free of shell content.
	state := shellReq(t, svc, ioc, map[string]any{"id": "state-secret", "op": "state"})
	canon, _ := json.Marshal(map[string]any{"state": state["state"], "frame": state["frame"]})
	for _, forbidden := range []string{"secret-output-xyz", "cut-like-secret", "cmd-secret-xyz", secretEnv} {
		if strings.Contains(string(canon), forbidden) {
			t.Fatalf("canonical state leaked %q", forbidden)
		}
	}
	// Restore persists only the interactive identity marker, never command/
	// output/history/secrets.
	rs := shellReq(t, svc, ioc, map[string]any{"id": "restore-save", "op": "restore-save"})
	if rs["ok"] != true {
		t.Fatalf("restore-save failed: %v", rs)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	rtext := string(data)
	for _, forbidden := range []string{
		"SECRET-TOKEN-INTERACTIVE-XYZ", secretEnv, "secret-output-xyz",
		"cut-like-secret", "cmd-secret-xyz", "printf", "env;",
	} {
		if strings.Contains(rtext, forbidden) {
			t.Fatalf("restore file leaked %q: %s", forbidden, rtext)
		}
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rv := range rf.Views {
		if rv.ID == viewID {
			found = true
			if rv.Kind != viewKindOutput || rv.Surface != shellSurfaceShell ||
				rv.Title != "Shell" || !rv.Interactive {
				t.Fatalf("restore interactive view mismatch: %+v", rv)
			}
		}
	}
	if !found {
		t.Fatal("restore file lost interactive shell view")
	}
	restored, rio := newShellTestService(t, work, "edit")
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	rrec := shellOutputView(t, restored, viewID)
	rout := rrec.Output
	if !rout.Interactive || !rout.Restored || rout.Running || rout.Busy ||
		rout.Status != shellStatusRestored || rout.CommandExit != nil ||
		len(rout.history) != 0 {
		t.Fatalf("restored interactive state mismatch: %+v", rout)
	}
	if strings.Contains(strings.Join(rout.lines, "\n"), "secret") {
		t.Fatalf("restored interactive kept output: %q", strings.Join(rout.lines, "\n"))
	}
	// Restored shell has no live process: Enter rejects, shell-open restarts a
	// fresh process and clears old text.
	er := interactiveInput(t, restored, rio, map[string]any{"input": "echo no"})
	if er["ok"] != false || er["code"] != "event_failed" {
		t.Fatalf("restored input not rejected: %v", er)
	}
	vid2, rr := interactiveOpen(t, restored, rio, nil)
	if vid2 != viewID || rr["reused"] != true || rr["started"] != true || !rout.Running {
		t.Fatalf("restored shell-open restart mismatch: %v", rr)
	}
	if r := interactiveInput(t, restored, rio, map[string]any{"input": "printf fresh"}); r["ok"] != true {
		t.Fatalf("restored fresh command failed: %v", r)
	}
	pumpShellEvents(t, restored, func() bool { return !rout.Busy })
	if !strings.Contains(strings.Join(rout.lines, "\n"), "fresh") ||
		strings.Contains(strings.Join(rout.lines, "\n"), "secret") {
		t.Fatalf("restored fresh transcript mismatch: %q", strings.Join(rout.lines, "\n"))
	}
}
