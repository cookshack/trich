package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newShellTestService(t *testing.T, work, role string) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-shell-test", role, 8)
	t.Cleanup(func() { svc.closeAsync() })
	hello := map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	}
	line, _ := json.Marshal(hello)
	svc.handleLine(string(line))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func shellReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	base := map[string]any{
		"v": 1, "id": "req", "source": "agent", "actor": "shell-test",
	}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	return ioc.lastResponse(t)
}

func shellOutputView(t *testing.T, svc *contextService, viewID string) *serviceViewRec {
	t.Helper()
	rec := svc.vm.byID[viewID]
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		t.Fatalf("missing output view %s", viewID)
	}
	return rec
}

func pumpShellEvents(t *testing.T, svc *contextService, until func() bool) {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		if until() {
			return
		}
		select {
		case ev := <-svc.shellEvents:
			svc.handleShellEvent(ev)
		case <-deadline:
			t.Fatal("timed out waiting for shell events")
		}
	}
}

func waitShellDone(t *testing.T, svc *contextService, viewID string) *shellViewState {
	t.Helper()
	rec := shellOutputView(t, svc, viewID)
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	return rec.Output
}

func shellRun(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) (string, map[string]any) {
	t.Helper()
	r := shellReq(t, svc, ioc, req)
	if r["ok"] != true {
		t.Fatalf("shell-run failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	if viewID == "" {
		t.Fatalf("shell-run missing view_id: %v", r)
	}
	return viewID, r
}

func TestShellRunOutputsAndExitStatuses(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")

	run := func(command string) *shellViewState {
		viewID, _ := shellRun(t, svc, ioc, map[string]any{
			"op": "shell-run", "surface": "shell", "command": command,
		})
		return waitShellDone(t, svc, viewID)
	}

	out := run(`printf 'hello\n'; printf 'oops\n' >&2`)
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("echo status=%s exit=%v", out.Status, out.ExitCode)
	}
	text := strings.Join(out.lines, "\n")
	if !strings.Contains(text, "hello") || !strings.Contains(text, "oops") {
		t.Fatalf("combined stdout/stderr missing: %q", text)
	}
	if len(out.lines) < 2 || out.lines[0] != "$ printf 'hello\\n'; printf 'oops\\n' >&2" {
		t.Fatalf("echoed command line mismatch: %#v", out.lines)
	}

	out = run(`exit 7`)
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 7 {
		t.Fatalf("exit 7 status=%s exit=%v", out.Status, out.ExitCode)
	}

	out = run(`false`)
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 1 {
		t.Fatalf("false status=%s exit=%v", out.Status, out.ExitCode)
	}

	// Stored views expose output metadata and read-only lines on the wire.
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'compile-ok'`,
	})
	if out := waitShellDone(t, svc, viewID); out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("compile status=%s exit=%v", out.Status, out.ExitCode)
	}
	view := svc.buildServiceView()
	found := false
	for _, s := range view.Views {
		if s.ID == viewID {
			found = true
			if s.Kind != viewKindOutput || s.Surface != shellSurfaceCompile || s.Editable {
				t.Fatalf("output surface mismatch: %+v", s)
			}
			if s.Output == nil || s.Output.Kind != shellSurfaceCompile || s.Output.Status != shellStatusExited ||
				s.Output.ExitCode == nil || *s.Output.ExitCode != 0 || s.Output.Running {
				t.Fatalf("output metadata mismatch: %+v", s.Output)
			}
			joined := strings.Join(s.Lines, "\n")
			if !strings.Contains(joined, "compile-ok") ||
				!strings.Contains(joined, "### Compile exit with 0") {
				t.Fatalf("compile lines missing output/footer: %q", joined)
			}
		}
	}
	if !found {
		t.Fatal("output view missing from built view")
	}
}

func TestShellRunAsyncLivenessAndViewAccess(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")

	start := time.Now()
	viewID, r := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf start; sleep 0.25; printf end`,
	})
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("shell-run blocked the loop for %v", time.Since(start))
	}
	rec := shellOutputView(t, svc, viewID)
	if !rec.Output.Running || rec.Output.Status != shellStatusRunning {
		t.Fatalf("expected running view: %+v", rec.Output)
	}
	if r["shell"] == nil {
		t.Fatalf("shell-run response missing shell metadata: %v", r)
	}

	// The serialized loop stays responsive while the child is running.
	midStart := time.Now()
	vresp := shellReq(t, svc, ioc, map[string]any{"id": "view-mid", "op": "view"})
	if vresp["ok"] != true || time.Since(midStart) > 200*time.Millisecond {
		t.Fatalf("view while running failed/slow: %v (%v)", vresp["ok"], time.Since(midStart))
	}
	if !rec.Output.Running {
		t.Fatal("process completed before liveness check")
	}

	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	text := strings.Join(rec.Output.lines, "\n")
	if !strings.Contains(text, "start") || !strings.Contains(text, "end") {
		t.Fatalf("streamed output missing: %q", text)
	}
	if rec.Output.Status != shellStatusExited || rec.Output.ExitCode == nil || *rec.Output.ExitCode != 0 {
		t.Fatalf("final status=%s exit=%v", rec.Output.Status, rec.Output.ExitCode)
	}
}

func TestShellRunTimeout(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	start := time.Now()
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `sleep 5`, "timeout_ms": 120,
	})
	out := waitShellDone(t, svc, viewID)
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout took too long: %v", time.Since(start))
	}
	if out.Status != shellStatusTimedOut || out.Running {
		t.Fatalf("timeout status=%s running=%v", out.Status, out.Running)
	}
	if out.ExitCode == nil || *out.ExitCode != -1 {
		t.Fatalf("timeout exit=%v want -1", out.ExitCode)
	}
}

func TestShellRunOutputCap(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `seq 1 30000`,
	})
	out := waitShellDone(t, svc, viewID)
	if !out.Truncated {
		t.Fatal("large output was not marked truncated")
	}
	if out.OutputBytes != shellMaxOutputBytes {
		t.Fatalf("output_bytes=%d want %d", out.OutputBytes, shellMaxOutputBytes)
	}
	if out.OutputLimit != shellMaxOutputBytes {
		t.Fatalf("output_limit=%d want %d", out.OutputLimit, shellMaxOutputBytes)
	}
	total := 0
	for _, line := range out.lines[1:] {
		total += len(line) + 1
	}
	if total > shellMaxOutputBytes+200 {
		t.Fatalf("stored output too large: %d", total)
	}
	last := out.lines[len(out.lines)-1]
	if !strings.Contains(last, "output truncated at") {
		t.Fatalf("missing truncation marker: %q", last)
	}
	// Read-only view-range on output returns bounded lines.
	vresp := shellReq(t, svc, ioc, map[string]any{
		"id": "range", "op": "view-range", "view": viewID,
		"start_line": 0, "count": 5,
	})
	if vresp["ok"] != true {
		t.Fatalf("view-range failed: %v", vresp)
	}
	if lines, ok := vresp["lines"].([]any); !ok || len(lines) == 0 {
		t.Fatalf("view-range missing lines: %v", vresp)
	}
}

func TestShellRunCwdAndRoleGating(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ro, roIO := newShellTestService(t, work, "read-only")
	r := shellReq(t, ro, roIO, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `echo nope`,
	})
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only shell-run not denied: %v", r)
	}
	ir := shellReq(t, ro, roIO, map[string]any{
		"op": "shell-interrupt", "view": "view-0",
	})
	if ir["ok"] != false || ir["code"] != "capability_denied" {
		t.Fatalf("read-only shell-interrupt not denied: %v", ir)
	}

	svc, ioc := newShellTestService(t, work, "edit")
	open := shellReq(t, svc, ioc, map[string]any{
		"id": "open", "op": "open-file", "path": "sub/a.txt",
	})
	if open["ok"] != true {
		t.Fatalf("open-file failed: %v", open)
	}
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `basename "$PWD"`,
	})
	out := waitShellDone(t, svc, viewID)
	if out.Cwd != "sub" {
		t.Fatalf("selected cwd=%q want sub", out.Cwd)
	}
	if !strings.Contains(strings.Join(out.lines, "\n"), "\nsub\n") {
		t.Fatalf("command did not run in selected dir: %q", strings.Join(out.lines, "\n"))
	}
	// Outside-workspace cwd is attempted with normal OS semantics.
	parentBase := filepath.Base(filepath.Dir(work))
	outsideCwd := shellReq(t, svc, ioc, map[string]any{
		"id": "outside-cwd", "op": "shell-run", "surface": "shell",
		"command": `pwd`, "cwd": "..",
	})
	if outsideCwd["ok"] != true {
		t.Fatalf("parent cwd not attempted: %v", outsideCwd)
	}
	outSide := waitShellDone(t, svc, outsideCwd["view_id"].(string))
	if !strings.Contains(strings.Join(outSide.lines, "\n"), parentBase) {
		t.Fatalf("parent cwd did not run outside: %q", strings.Join(outSide.lines, "\n"))
	}
	absCwd := shellReq(t, svc, ioc, map[string]any{
		"id": "abs-cwd", "op": "shell-run", "surface": "shell",
		"command": `pwd`, "cwd": filepath.Dir(work),
	})
	if absCwd["ok"] != true {
		t.Fatalf("absolute cwd not attempted: %v", absCwd)
	}
	_ = waitShellDone(t, svc, absCwd["view_id"].(string))
	bad := shellReq(t, svc, ioc, map[string]any{
		"id": "bad-cwd", "op": "shell-run", "surface": "shell",
		"command": `pwd`, "cwd": "bad\x00cwd",
	})
	if bad["ok"] != false || bad["code"] != "invalid_request" {
		t.Fatalf("invalid cwd not rejected: %v", bad)
	}
	missing := shellReq(t, svc, ioc, map[string]any{
		"id": "missing-cwd", "op": "shell-run", "surface": "shell",
		"command": `pwd`, "cwd": "nope",
	})
	if missing["ok"] != false || missing["code"] != "invalid_request" {
		t.Fatalf("missing cwd not rejected: %v", missing)
	}
}

func TestShellRunReadOnlyViewScrollAndRerun(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "run.txt"), []byte("one\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `cat run.txt; seq 1 30`,
	})
	out := waitShellDone(t, svc, viewID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "one") {
		t.Fatalf("first run output missing: %#v", out.lines)
	}
	// Output view is read-only and rejects edits/saves/point mapping.
	for _, req := range []map[string]any{
		{"id": "edit", "op": "apply", "event": []any{"type", "Z"}},
		{"id": "save", "op": "save"},
		{"id": "point", "op": "view-point", "view": viewID, "line": 0, "col": 0},
	} {
		r := shellReq(t, svc, ioc, req)
		if r["ok"] != false || r["code"] != "read_only_view" {
			t.Fatalf("%s on output view not read-only: %v", req["id"], r)
		}
	}
	scroll := shellReq(t, svc, ioc, map[string]any{
		"id": "scroll", "op": "view-scroll", "y": 1,
	})
	if scroll["ok"] != true {
		t.Fatalf("view-scroll failed: %v", scroll)
	}
	if sc, ok := scroll["scroll"].(map[string]any); !ok || sc["y"] != float64(1) {
		t.Fatalf("scroll response mismatch: %v", scroll)
	}

	if err := os.WriteFile(filepath.Join(work, "run.txt"), []byte("two\n"), 0666); err != nil {
		t.Fatal(err)
	}
	rr := shellReq(t, svc, ioc, map[string]any{
		"id": "rerun", "op": "shell-run", "action": "rerun", "view": viewID,
	})
	if rr["ok"] != true {
		t.Fatalf("rerun failed: %v", rr)
	}
	if got, _ := rr["view_id"].(string); got != viewID {
		t.Fatalf("rerun view_id=%q want %q", got, viewID)
	}
	out = waitShellDone(t, svc, viewID)
	text := strings.Join(out.lines, "\n")
	if strings.Contains(text, "one") || !strings.Contains(text, "two") {
		t.Fatalf("rerun output not replaced: %q", text)
	}

	// Interrupt a long-running command.
	longID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `sleep 5`, "timeout_ms": 5000,
	})
	ir := shellReq(t, svc, ioc, map[string]any{
		"id": "interrupt", "op": "shell-interrupt", "view": longID,
	})
	if ir["ok"] != true || ir["interrupted"] != true {
		t.Fatalf("interrupt failed: %v", ir)
	}
	out = waitShellDone(t, svc, longID)
	if out.Status != shellStatusInterrupted || out.Running {
		t.Fatalf("interrupt status=%s running=%v", out.Status, out.Running)
	}
}

func TestShellRunRestoreNoSecrets(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newShellTestService(t, work, "command")
	svc.authToken = "SECRET-TOKEN-XYZ"
	svc.restorePath = restorePath
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'secret-output-xyz\n'`,
	})
	out := waitShellDone(t, svc, viewID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "secret-output-xyz") {
		t.Fatalf("command output missing: %#v", out.lines)
	}
	rs := shellReq(t, svc, ioc, map[string]any{"id": "rs", "op": "restore-save"})
	if rs["ok"] != true {
		t.Fatalf("restore-save failed: %v", rs)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"SECRET-TOKEN-XYZ", "secret-output-xyz", "printf"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("restore file leaked %q: %s", forbidden, string(data))
		}
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rv := range rf.Views {
		if rv.Kind == viewKindOutput {
			found = true
			if rv.Surface != shellSurfaceShell {
				t.Fatalf("restored output surface=%q", rv.Surface)
			}
		}
	}
	if !found {
		t.Fatal("restore file lost output view identity")
	}

	restored, rio := newShellTestService(t, work, "edit")
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	rec := shellOutputView(t, restored, viewID)
	if !rec.Output.Restored || rec.Output.Status != shellStatusRestored || rec.Output.Running {
		t.Fatalf("restored output state mismatch: %+v", rec.Output)
	}
	if rec.Output.Command != "" {
		t.Fatalf("restored output kept command: %q", rec.Output.Command)
	}
	if strings.Contains(strings.Join(rec.Output.lines, "\n"), "secret-output-xyz") {
		t.Fatalf("restored output kept output: %#v", rec.Output.lines)
	}
	rerun := shellReq(t, restored, rio, map[string]any{
		"id": "rerun", "op": "shell-run", "action": "rerun", "view": viewID,
	})
	if rerun["ok"] != false || rerun["code"] != "invalid_request" {
		t.Fatalf("restored rerun should be rejected cleanly: %v", rerun)
	}
}

func TestShellRunConcurrencyBound(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	ids := make([]string, 0, shellMaxRunning)
	for i := 0; i < shellMaxRunning; i++ {
		id, _ := shellRun(t, svc, ioc, map[string]any{
			"id": "run" + string(rune('0'+i)), "op": "shell-run",
			"surface": "shell", "command": `sleep 0.2`,
		})
		ids = append(ids, id)
	}
	fifth := shellReq(t, svc, ioc, map[string]any{
		"id": "run5", "op": "shell-run", "surface": "shell", "command": `echo no`,
	})
	if fifth["ok"] != false || fifth["code"] != "event_failed" {
		t.Fatalf("fifth concurrent command not bounded: %v", fifth)
	}
	pumpShellEvents(t, svc, func() bool {
		for _, id := range ids {
			if shellOutputView(t, svc, id).Output.Running {
				return false
			}
		}
		return true
	})
}
