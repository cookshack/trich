package logic

import (
	"encoding/json"
	"fmt"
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
	text := strings.Join(out.linesCopy(), "\n")
	if !strings.Contains(text, "hello") || !strings.Contains(text, "oops") {
		t.Fatalf("combined stdout/stderr missing: %q", text)
	}
	if len(out.linesCopy()) < 2 || out.linesCopy()[0] != "$ printf 'hello\\n'; printf 'oops\\n' >&2" {
		t.Fatalf("echoed command line mismatch: %#v", out.linesCopy())
	}

	out = run(`exit 7`)
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 7 {
		t.Fatalf("exit 7 status=%s exit=%v", out.Status, out.ExitCode)
	}

	out = run(`false`)
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 1 {
		t.Fatalf("false status=%s exit=%v", out.Status, out.ExitCode)
	}

	// Stored views expose read-only full output metadata on the wire; shell
	// and compile output is not an editable buffer.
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
			if s.Kind != viewKindOutput || s.Surface != shellSurfaceCompile || s.Editable ||
				s.Buffer == nil || s.Point == nil || s.Cursor.Kind != "point" ||
				s.Point.Offset != 0 || s.Point.Line != 0 || s.Modified {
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
	text := strings.Join(rec.Output.linesCopy(), "\n")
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

func TestShellRunNoTimeoutByDefault(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	// No timeout_ms: unbounded by default (Bred scib behavior), metadata
	// reports 0 rather than the old 30s default.
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `sleep 0.2; printf done`,
	})
	out := waitShellDone(t, svc, viewID)
	if out.TimeoutMs != 0 || out.Status != shellStatusExited ||
		out.ExitCode == nil || *out.ExitCode != 0 ||
		!strings.Contains(strings.Join(out.linesCopy(), "\n"), "done") {
		t.Fatalf("default no-timeout run mismatch: %+v lines=%#v", out, out.linesCopy())
	}

	// Explicit timeout above the old 60s max is accepted, not rejected.
	bigID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "big-timeout", "op": "shell-run", "surface": "shell",
		"command": `printf big`, "timeout_ms": 1111000,
	})
	bigOut := waitShellDone(t, svc, bigID)
	if bigOut.TimeoutMs != 1111000 || bigOut.Status != shellStatusExited ||
		!strings.Contains(strings.Join(bigOut.linesCopy(), "\n"), "big") {
		t.Fatalf("large explicit timeout mismatch: %+v lines=%#v", bigOut, bigOut.linesCopy())
	}

	// Rerun without timeout_ms preserves unbounded (0).
	rr := shellReq(t, svc, ioc, map[string]any{
		"id": "rerun-default", "op": "shell-run", "action": "rerun", "view": viewID,
	})
	if rr["ok"] != true {
		t.Fatalf("rerun default failed: %v", rr)
	}
	out = waitShellDone(t, svc, viewID)
	if out.TimeoutMs != 0 || out.Status != shellStatusExited {
		t.Fatalf("rerun did not preserve no-timeout: %+v", out)
	}

	// Non-positive/non-integer explicit timeout still rejects cleanly.
	for _, bad := range []any{0, -1, "120", 1.5} {
		resp := shellReq(t, svc, ioc, map[string]any{
			"id": "bad-timeout", "op": "shell-run", "surface": "shell",
			"command": `true`, "timeout_ms": bad,
		})
		if resp["ok"] != false || resp["code"] != "invalid_request" {
			t.Fatalf("bad timeout %v response=%v", bad, resp)
		}
	}
}

func TestShellFullOutputSpool(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	// ~190 KiB, well past the old 64 KiB transcript cap: full output stays
	// available through lines/window/range without truncation.
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `seq 1 30000`,
	})
	out := waitShellDone(t, svc, viewID)
	if out.Truncated {
		t.Fatal("large output was marked truncated under spool budget")
	}
	if out.OutputBytes <= shellMaxOutputBytes || out.OutputBytes > int(shellSpoolMaxBytes) {
		t.Fatalf("output_bytes=%d want > old cap and <= spool budget", out.OutputBytes)
	}
	if out.OutputLimit != int(shellSpoolMaxBytes) {
		t.Fatalf("output_limit=%d want %d", out.OutputLimit, shellSpoolMaxBytes)
	}
	if out.lineCount() < 30001 {
		t.Fatalf("line count=%d want >= 30001", out.lineCount())
	}
	if out.lineAt(out.lineCount()-2) != "30000" ||
		!strings.Contains(out.linesText(), "29999\n30000") {
		t.Fatalf("tail output missing: last=%q", out.lineAt(out.lineCount()-2))
	}
	// Read-only view-range on output returns bounded lines from the spool.
	vresp := shellReq(t, svc, ioc, map[string]any{
		"id": "range", "op": "view-range", "view": viewID,
		"start_line": 29998, "count": 4,
	})
	if vresp["ok"] != true {
		t.Fatalf("view-range failed: %v", vresp)
	}
	lines := anyStrings(vresp["lines"])
	if len(lines) < 3 || lines[0] != "29998" || lines[1] != "29999" || lines[2] != "30000" {
		t.Fatalf("tail view-range mismatch: %v", vresp)
	}
	// ANSI control sequences render in the active line instead of leaking raw
	// escapes: CR overwrites from column 0, CSI K clears to end, colors strip.
	ansiID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'abcdef\rxy\033[K\n\033[31mred\033[0m\n'`,
	})
	ansiOut := waitShellDone(t, svc, ansiID)
	ansiText := strings.Join(ansiOut.linesCopy(), "\n")
	if strings.Contains(ansiText, "\x1b") || !strings.Contains(ansiText, "xy\n") ||
		!strings.Contains(ansiText, "red") {
		t.Fatalf("ANSI output not rendered: %q", ansiText)
	}
}

func TestShellRunPTYStdinAndControlBytes(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `read line; printf 'got:%s\n' "$line"`,
	})
	rec := shellOutputView(t, svc, viewID)
	waitOutputContains(t, svc, viewID, "$ read line")
	r := shellReq(t, svc, ioc, map[string]any{
		"op": "shell-stdin", "view": viewID, "data": "hello\r",
	})
	if r["ok"] != true || r["bytes"] != float64(6) {
		t.Fatalf("shell-stdin failed: %v", r)
	}
	out := waitShellDone(t, svc, viewID)
	if strings.Contains(out.linesText(), "hello") == false ||
		!strings.Contains(out.linesText(), "got:hello") || out.Status != shellStatusExited {
		t.Fatalf("PTY stdin output missing: %+v text=%q", out, out.linesText())
	}
	// Ctrl-D (0x04) via raw quoted-insert byte reaches the PTY line discipline
	// and closes cat's stdin; the command completes normally.
	catID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `cat; printf 'after-eof\n'`,
	})
	_ = rec
	pumpShellEvents(t, svc, func() bool {
		return strings.Contains(shellOutputView(t, svc, catID).Output.linesText(), "$ cat")
	})
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-stdin", "view": catID, "data": "\x04",
	})
	if r["ok"] != true {
		t.Fatalf("shell-stdin Ctrl-D failed: %v", r)
	}
	catOut := waitShellDone(t, svc, catID)
	if catOut.Status != shellStatusExited || !strings.Contains(catOut.linesText(), "after-eof") {
		t.Fatalf("Ctrl-D EOF output mismatch: %+v text=%q", catOut, catOut.linesText())
	}
	// Stdin to a finished command rejects without mutation.
	before := svc.seq
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-stdin", "view": catID, "data": "x",
	})
	if r["ok"] != false || r["no_mutation"] != true || svc.seq != before {
		t.Fatalf("finished stdin not rejected: %v", r)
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
	if !strings.Contains(strings.Join(out.linesCopy(), "\n"), "\nsub\n") {
		t.Fatalf("command did not run in selected dir: %q", strings.Join(out.linesCopy(), "\n"))
	}
	// Commands always run in the owning buffer cwd; request cwd overrides are
	// refused with no mutation (internal command cd is the command's business).
	before := svc.seq
	outsideCwd := shellReq(t, svc, ioc, map[string]any{
		"id": "outside-cwd", "op": "shell-run", "surface": "shell",
		"command": `pwd`, "cwd": "..",
	})
	if outsideCwd["ok"] != false || outsideCwd["code"] != "invalid_request" ||
		outsideCwd["no_mutation"] != true || svc.seq != before {
		t.Fatalf("cwd override not refused: %v", outsideCwd)
	}
	absCwd := shellReq(t, svc, ioc, map[string]any{
		"id": "abs-cwd", "op": "shell-run", "surface": "shell",
		"command": `pwd`, "cwd": filepath.Dir(work),
	})
	if absCwd["ok"] != false || absCwd["code"] != "invalid_request" {
		t.Fatalf("absolute cwd override not refused: %v", absCwd)
	}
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
	if !strings.Contains(strings.Join(out.linesCopy(), "\n"), "one") {
		t.Fatalf("first run output missing: %#v", out.linesCopy())
	}
	// Output view is a read-only file-backed log: apply edits are rejected,
	// file saves are rejected, view-point works read-only, and rerun replaces
	// the transcript.
	edit := shellReq(t, svc, ioc, map[string]any{
		"id": "edit", "op": "apply", "event": []any{"type", "Z"},
	})
	if edit["ok"] != false || edit["code"] != "read_only_view" {
		t.Fatalf("edit on read-only output view not rejected: %v", edit)
	}
	if !strings.HasPrefix(strings.Join(out.linesCopy(), "\n"), "$ cat") || out.Edited {
		t.Fatalf("read-only output changed: edited=%v lines=%#v", out.Edited, out.linesCopy())
	}
	save := shellReq(t, svc, ioc, map[string]any{"id": "save", "op": "save"})
	if save["ok"] != false || save["code"] != "read_only_view" || save["no_mutation"] != true {
		t.Fatalf("save on output view not rejected: %v", save)
	}
	point := shellReq(t, svc, ioc, map[string]any{
		"id": "point", "op": "view-point", "view": viewID, "line": 0, "col": 0,
	})
	if point["ok"] != true || point["offset"] != float64(0) || point["line"] != float64(0) ||
		point["line_count"] != float64(len(out.linesCopy())) {
		t.Fatalf("view-point on output view failed: %v", point)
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
	text := strings.Join(out.linesCopy(), "\n")
	if strings.Contains(text, "one") || !strings.Contains(text, "two") {
		t.Fatalf("rerun output not replaced: %q", text)
	}
	if out.Edited || out.buf != nil {
		t.Fatalf("rerun did not keep read-only output state: edited=%v buf=%+v", out.Edited, out.buf)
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
	if !strings.Contains(strings.Join(out.linesCopy(), "\n"), "secret-output-xyz") {
		t.Fatalf("command output missing: %#v", out.linesCopy())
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
	if strings.Contains(strings.Join(rec.Output.linesCopy(), "\n"), "secret-output-xyz") {
		t.Fatalf("restored output kept output: %#v", rec.Output.linesCopy())
	}
	rerun := shellReq(t, restored, rio, map[string]any{
		"id": "rerun", "op": "shell-run", "action": "rerun", "view": viewID,
	})
	if rerun["ok"] != false || rerun["code"] != "invalid_request" {
		t.Fatalf("restored rerun should be rejected cleanly: %v", rerun)
	}
}

func TestShellRunPaneReuseRestoreLayout(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newShellTestService(t, work, "command")
	svc.restorePath = restorePath
	open := shellReq(t, svc, ioc, map[string]any{
		"id": "open-a", "op": "open-file", "path": "a.txt",
	})
	if open["ok"] != true {
		t.Fatalf("open-file failed: %v", open)
	}
	editableID := svc.vm.focus
	if editableID == "" || len(svc.vm.tabs) != 1 {
		t.Fatalf("open setup focus=%q tabs=%d", editableID, len(svc.vm.tabs))
	}
	outID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "run-restore", "op": "shell-run", "surface": "shell",
		"command": `printf 'restore-ok\n'`,
	})
	waitShellDone(t, svc, outID)
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 ||
		svc.vm.tabs[0].Focus != outID ||
		svc.vm.activePaneState() == nil || svc.vm.activePaneState().View != outID ||
		svc.vm.focus != outID || svc.vm.byID[editableID] == nil {
		t.Fatalf("pre-restore reuse layout tabs=%d focus=%q pane=%+v editsrc=%v",
			len(svc.vm.tabs), svc.vm.focus, svc.vm.activePaneState(),
			svc.vm.byID[editableID] != nil)
	}
	rs := shellReq(t, svc, ioc, map[string]any{"id": "rs", "op": "restore-save"})
	if rs["ok"] != true {
		t.Fatalf("restore-save failed: %v", rs)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	if len(rf.Layout.Tabs) != 1 || rf.Layout.ActiveTabIndex == nil ||
		*rf.Layout.ActiveTabIndex != 0 || !rf.Layout.TabBarHidden ||
		rf.Layout.Root == nil || rf.Layout.Root.View != outID {
		t.Fatalf("restore layout duplicated/changed tabs: %+v root=%+v",
			rf.Layout, rf.Layout.Root)
	}
	seen := map[string]int{}
	for _, rv := range rf.Views {
		seen[rv.ID]++
	}
	if seen[editableID] != 1 || seen[outID] != 1 {
		t.Fatalf("restore view records mismatch editable=%d output=%d", seen[editableID], seen[outID])
	}
	restored, rio := newShellTestService(t, work, "edit")
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	if len(restored.vm.tabs) != 1 || restored.vm.activeTab != 0 ||
		restored.vm.focus != outID || !restored.vm.isTabBarHidden() ||
		restored.vm.activePaneState() == nil ||
		restored.vm.activePaneState().View != outID ||
		restored.vm.byID[editableID] == nil || restored.vm.byID[outID] == nil {
		t.Fatalf("restored layout mismatch tabs=%d active=%d focus=%q hidden=%v edit=%v out=%v",
			len(restored.vm.tabs), restored.vm.activeTab, restored.vm.focus,
			restored.vm.isTabBarHidden(), restored.vm.byID[editableID] != nil,
			restored.vm.byID[outID] != nil)
	}
	rec := shellOutputView(t, restored, outID)
	if !rec.Output.Restored || rec.Output.Status != shellStatusRestored || rec.Output.Command != "" {
		t.Fatalf("restored output state mismatch: %+v", rec.Output)
	}
	ring := restored.vm.ringSnapshot()
	foundEditable, foundOutput := false, false
	for _, id := range ring {
		if id == editableID {
			foundEditable = true
		}
		if id == outID {
			foundOutput = true
		}
	}
	if !foundEditable || !foundOutput {
		t.Fatalf("restored ring missing live views: %v", ring)
	}
	rr := shellReq(t, restored, rio, map[string]any{
		"id": "rerun-restored", "op": "shell-run", "action": "rerun", "view": outID,
	})
	if rr["ok"] != false || rr["code"] != "invalid_request" {
		t.Fatalf("restored rerun not rejected: %v", rr)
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
			"surface": "shell",
			"command": fmt.Sprintf("sleep 0.2 # distinct-%d", i),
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

func TestShellRunPanePlacementReuseConflictAndDiagnostics(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "data.txt"), []byte("one\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "diag.txt"), []byte("main.go:1:1: error: mystery\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")

	// Fresh blank implicit area: the first run fills the existing pane (no new
	// tab/bar row) and places the output there.
	viewsBefore := len(svc.vm.views)
	oneID, r := shellRun(t, svc, ioc, map[string]any{
		"id": "run-one", "op": "shell-run", "surface": "shell",
		"command": `cat data.txt`,
	})
	out := waitShellDone(t, svc, oneID)
	if out.Cwd != "." || !strings.Contains(strings.Join(out.linesCopy(), "\n"), "one") {
		t.Fatalf("first run output mismatch: %+v lines=%#v", out, out.linesCopy())
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || !svc.vm.isTabBarHidden() ||
		svc.vm.focus != oneID || len(svc.vm.views) != viewsBefore+1 {
		t.Fatalf("fresh run placement tabs=%d active=%d hidden=%v focus=%q views=%d",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.isTabBarHidden(),
			svc.vm.focus, len(svc.vm.views))
	}
	pane := svc.vm.activePaneState()
	if pane == nil || pane.View != oneID {
		t.Fatalf("fresh run active pane=%+v want %s", pane, oneID)
	}
	if oneView, _ := r["view_id"].(string); oneView != oneID {
		t.Fatalf("response view_id=%q want %q", oneView, oneID)
	}

	// Different command: new output view replacing the current pane in the
	// same tab (no new tab); the previous output stays live in views/ring.
	twoID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "run-two", "op": "shell-run", "surface": "shell",
		"command": `printf 'two\n'`,
	})
	waitShellDone(t, svc, twoID)
	if twoID == oneID || len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 ||
		svc.vm.focus != twoID || len(svc.vm.views) != viewsBefore+2 {
		t.Fatalf("different command state tabs=%d focus=%q views=%d ids=%s/%s",
			len(svc.vm.tabs), svc.vm.focus, len(svc.vm.views), oneID, twoID)
	}
	if pane := svc.vm.activePaneState(); pane == nil || pane.View != twoID {
		t.Fatalf("different command pane=%+v want %s", pane, twoID)
	}
	if svc.vm.byID[oneID] == nil || svc.vm.paneContaining(oneID) != nil {
		t.Fatalf("previous output not retained detached: rec=%v pane=%v",
			svc.vm.byID[oneID] != nil, svc.vm.paneContaining(oneID))
	}

	// Same surface+command reuses the existing idle output view: same id,
	// same view count/tab/pane, old output cleared, timeout updated.
	if err := os.WriteFile(filepath.Join(work, "data.txt"), []byte("updated\n"), 0666); err != nil {
		t.Fatal(err)
	}
	reuseID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "run-one-again", "op": "shell-run", "surface": "shell",
		"command": `cat data.txt`, "timeout_ms": 4321,
	})
	if reuseID != oneID {
		t.Fatalf("same command reuse id=%q want %q", reuseID, oneID)
	}
	out = waitShellDone(t, svc, reuseID)
	text := strings.Join(out.linesCopy(), "\n")
	if strings.Contains(text, "\none\n") || !strings.Contains(text, "updated") ||
		out.TimeoutMs != 4321 || out.OutputLimit != shellSpoolMaxBytes ||
		len(out.Diagnostics) != 0 || out.DiagnosticCount != 0 || out.DiagnosticIndex != -1 {
		t.Fatalf("reuse did not clear/update output: %+v lines=%#v", out, out.linesCopy())
	}
	if len(svc.vm.tabs) != 1 || len(svc.vm.views) != viewsBefore+2 ||
		svc.vm.focus != oneID || svc.vm.byID[twoID] == nil {
		t.Fatalf("reuse mutated layout/views tabs=%d views=%d focus=%q two=%v",
			len(svc.vm.tabs), len(svc.vm.views), svc.vm.focus, svc.vm.byID[twoID] != nil)
	}

	// Same command on the compile surface is a separate buffer (surface is
	// part of the match), still replacing the current pane without a new tab.
	compID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "run-compile-same", "op": "shell-run", "surface": "compile",
		"command": `cat data.txt`,
	})
	waitShellDone(t, svc, compID)
	if compID == oneID || len(svc.vm.tabs) != 1 || len(svc.vm.views) != viewsBefore+3 ||
		svc.vm.focus != compID {
		t.Fatalf("compile surface reused shell view or tab: id=%q one=%q tabs=%d views=%d",
			compID, oneID, len(svc.vm.tabs), len(svc.vm.views))
	}

	// Compile diagnostics are cleared/recomputed when the same output buffer
	// is reused for the same command.
	diagID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "diag-first", "op": "shell-run", "surface": "compile",
		"command": `cat diag.txt`,
	})
	diagOut := waitShellDone(t, svc, diagID)
	if diagOut.DiagnosticCount != 1 || len(diagOut.Diagnostics) != 1 ||
		diagOut.DiagnosticIndex != -1 {
		t.Fatalf("compile diagnostic setup mismatch: %+v", diagOut)
	}
	if err := os.WriteFile(filepath.Join(work, "diag.txt"), []byte("clean\n"), 0666); err != nil {
		t.Fatal(err)
	}
	diagID2, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "diag-second", "op": "shell-run", "surface": "compile",
		"command": `cat diag.txt`,
	})
	if diagID2 != diagID {
		t.Fatalf("compile reuse id=%q want %q", diagID2, diagID)
	}
	diagOut = waitShellDone(t, svc, diagID2)
	diagText := strings.Join(diagOut.linesCopy(), "\n")
	if diagOut.DiagnosticCount != 0 || len(diagOut.Diagnostics) != 0 ||
		diagOut.DiagnosticIndex != -1 || diagOut.DiagnosticsTruncated ||
		strings.Contains(diagText, "mystery") || !strings.Contains(diagText, "clean") {
		t.Fatalf("compile reuse kept stale diagnostics: %+v lines=%#v", diagOut, diagOut.linesCopy())
	}

	// Existing matching command still running: structured no-mutation
	// conflict with Bred's "Command already running" yell; no view/tab/seq
	// change and the running output keeps its state.
	longID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "run-long", "op": "shell-run", "surface": "shell",
		"command": `sleep 5`, "timeout_ms": 5000,
	})
	longRec := shellOutputView(t, svc, longID)
	if !longRec.Output.Running {
		t.Fatal("long command not running for conflict test")
	}
	seqBefore := svc.seq
	viewsBeforeConflict := len(svc.vm.views)
	tabsBeforeConflict := len(svc.vm.tabs)
	runIDBefore := longRec.Output.runID
	linesBefore := strings.Join(longRec.Output.linesCopy(), "\n")
	conflict := shellReq(t, svc, ioc, map[string]any{
		"id": "run-long-again", "op": "shell-run", "surface": "shell",
		"command": `sleep 5`, "timeout_ms": 5000,
	})
	if conflict["ok"] != false || conflict["code"] != "event_failed" ||
		conflict["error"] != "Command already running" ||
		conflict["no_mutation"] != true || conflict["view_id"] != longID ||
		conflict["status"] != shellStatusRunning {
		t.Fatalf("running reuse conflict response=%v", conflict)
	}
	if svc.seq != seqBefore || len(svc.vm.views) != viewsBeforeConflict ||
		len(svc.vm.tabs) != tabsBeforeConflict ||
		longRec.Output.runID != runIDBefore || !longRec.Output.Running ||
		strings.Join(longRec.Output.linesCopy(), "\n") != linesBefore {
		t.Fatalf("running conflict mutated state seq=%d/%d views=%d/%d tabs=%d/%d run=%d/%d",
			seqBefore, svc.seq, viewsBeforeConflict, len(svc.vm.views),
			tabsBeforeConflict, len(svc.vm.tabs), runIDBefore, longRec.Output.runID)
	}
	ir := shellReq(t, svc, ioc, map[string]any{
		"id": "interrupt-long", "op": "shell-interrupt", "view": longID,
	})
	if ir["ok"] != true || ir["interrupted"] != true {
		t.Fatalf("interrupt after conflict failed: %v", ir)
	}
	if out := waitShellDone(t, svc, longID); out.Status != shellStatusInterrupted {
		t.Fatalf("interrupt status=%s want interrupted", out.Status)
	}
}
