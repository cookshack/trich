package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newRunlineTestService(t *testing.T, work, role string, windowed bool) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-runline-test", role, 8)
	t.Cleanup(func() { svc.closeAsync() })
	hello := map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	}
	if windowed {
		hello["capabilities"] = []any{"view-window-v1", "view-only-events"}
		hello["view_schema"] = 2
	}
	line, _ := json.Marshal(hello)
	svc.handleLine(string(line))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func runlineOpen(t *testing.T, svc *contextService, ioc *revealCaptureIO, path string, line, col int) {
	t.Helper()
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "open-runline", "op": "open-file", "path": path,
		"line": line, "col": col, "base": "workspace",
	})
	if r["ok"] != true {
		t.Fatalf("open-file %s failed: %v", path, r)
	}
}

func runlineSetPoint(t *testing.T, svc *contextService, ioc *revealCaptureIO, offset int) {
	t.Helper()
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "point-runline", "op": "apply",
		"event": []any{"command", "set-point", offset},
	})
	if r["ok"] != true {
		t.Fatalf("set-point %d failed: %v", offset, r)
	}
}

func runlineApplyCommand(t *testing.T, svc *contextService, ioc *revealCaptureIO, name string) {
	t.Helper()
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "cmd-runline", "op": "apply",
		"event": []any{"command", name},
	})
	if r["ok"] != true {
		t.Fatalf("command %s failed: %v", name, r)
	}
}

func runlineOutput(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) (string, *shellViewState) {
	t.Helper()
	viewID, _ := shellRun(t, svc, ioc, req)
	out := waitShellDone(t, svc, viewID)
	return viewID, out
}

func TestShellRunThisLineFromBuffer(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	content := "" +
		"printf 'line-one\\n'\n" +
		"# just a comment\n" +
		"   \n" +
		"echo line-four; exit 7\n" +
		"printf 'line-five\\n'\n"
	if err := os.WriteFile(filepath.Join(work, "sub", "lines.sh"), []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	runlineOpen(t, svc, ioc, "sub/lines.sh", 1, 1)

	viewID, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "line",
	})
	if out.Command != "printf 'line-one\\n'" {
		t.Fatalf("line command=%q", out.Command)
	}
	if out.Cwd != "sub" {
		t.Fatalf("line cwd=%q want sub", out.Cwd)
	}
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("line status=%s exit=%v", out.Status, out.ExitCode)
	}
	if !strings.Contains(strings.Join(out.lines, "\n"), "line-one") {
		t.Fatalf("line output missing: %#v", out.lines)
	}
	rec := shellOutputView(t, svc, viewID)
	if rec.Title != "Shell: printf 'line-one\\n'" {
		t.Fatalf("line title=%q", rec.Title)
	}
	if len(out.lines) == 0 || out.lines[0] != "$ printf 'line-one\\n'" {
		t.Fatalf("line echo mismatch: %#v", out.lines)
	}

	// Comment line is a valid shell command (no output, exit 0).
	runlineOpen(t, svc, ioc, "sub/lines.sh", 2, 1)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "line",
	})
	if out.Command != "# just a comment" || out.Status != shellStatusExited ||
		out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("comment line command=%q status=%s exit=%v", out.Command, out.Status, out.ExitCode)
	}

	// Whitespace-only line is rejected without creating a view or bumping seq.
	runlineOpen(t, svc, ioc, "sub/lines.sh", 3, 1)
	seqBefore := svc.seq
	viewsBefore := len(svc.vm.views)
	bad := shellReq(t, svc, ioc, map[string]any{
		"id": "blank-line", "op": "shell-run", "command_source": "line",
	})
	if bad["ok"] != false || bad["code"] != "invalid_request" {
		t.Fatalf("blank line accepted: %v", bad)
	}
	if svc.seq != seqBefore || len(svc.vm.views) != viewsBefore {
		t.Fatalf("blank line mutated seq/views: seq %d->%d views %d->%d",
			seqBefore, svc.seq, viewsBefore, len(svc.vm.views))
	}

	// Non-zero exit is preserved; rerun repeats the same resolved command.
	runlineOpen(t, svc, ioc, "sub/lines.sh", 4, 1)
	errViewID, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "line",
	})
	if out.Command != "echo line-four; exit 7" ||
		out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 7 {
		t.Fatalf("error line command=%q status=%s exit=%v", out.Command, out.Status, out.ExitCode)
	}
	if !strings.Contains(strings.Join(out.lines, "\n"), "line-four") {
		t.Fatalf("error line output missing: %#v", out.lines)
	}
	rr := shellReq(t, svc, ioc, map[string]any{
		"id": "rerun-line", "op": "shell-run", "action": "rerun", "view": errViewID,
	})
	if rr["ok"] != true || rr["rerun"] != true {
		t.Fatalf("line rerun failed: %v", rr)
	}
	out = waitShellDone(t, svc, errViewID)
	if out.Command != "echo line-four; exit 7" || out.Status != shellStatusExited ||
		out.ExitCode == nil || *out.ExitCode != 7 {
		t.Fatalf("line rerun command=%q status=%s exit=%v", out.Command, out.Status, out.ExitCode)
	}

	// Explicit line argument and the top-level source alias both work.
	runlineOpen(t, svc, ioc, "sub/lines.sh", 1, 1)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "line", "line": 4,
	})
	if out.Command != "printf 'line-five\\n'" || out.Status != shellStatusExited ||
		out.ExitCode == nil || *out.ExitCode != 0 ||
		!strings.Contains(strings.Join(out.lines, "\n"), "line-five") {
		t.Fatalf("explicit line run mismatch: %q %s %v %#v", out.Command, out.Status, out.ExitCode, out.lines)
	}
	runlineOpen(t, svc, ioc, "sub/lines.sh", 1, 1)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "source": "line", "line": 0,
	})
	if out.Command != "printf 'line-one\\n'" || out.Status != shellStatusExited {
		t.Fatalf("source alias line run mismatch: %q %s", out.Command, out.Status)
	}

	// Out-of-range and conflicting fields are structured no-ops.
	runlineOpen(t, svc, ioc, "sub/lines.sh", 1, 1)
	for _, req := range []map[string]any{
		{"id": "oor", "op": "shell-run", "command_source": "line", "line": 99},
		{"id": "neg", "op": "shell-run", "command_source": "line", "line": -1},
		{"id": "both", "op": "shell-run", "command_source": "line",
			"command": "echo nope"},
		{"id": "badsrc", "op": "shell-run", "command_source": "bogus"},
		{"id": "startonly", "op": "shell-run", "command_source": "region",
			"start_line": 0},
	} {
		r := shellReq(t, svc, ioc, req)
		if r["ok"] != false || r["code"] != "invalid_request" {
			t.Fatalf("%v accepted: %v", req["id"], r)
		}
	}
}

func TestShellRunRegionAndCode(t *testing.T) {
	work := t.TempDir()
	note := "" +
		"before\n" +
		"```sh\n" +
		"echo one\n" +
		"# comment\n" +
		"printf 'two\\n'\n" +
		"```\n" +
		"after\n" +
		"inline `printf 'inline-ok\\n'` end\n"
	if err := os.WriteFile(filepath.Join(work, "notes.md"), []byte(note), 0666); err != nil {
		t.Fatal(err)
	}
	sel := "printf 'sel-ok\\n'\n"
	if err := os.WriteFile(filepath.Join(work, "sel.sh"), []byte(sel), 0666); err != nil {
		t.Fatal(err)
	}
	blank := "   \n"
	if err := os.WriteFile(filepath.Join(work, "blank.txt"), []byte(blank), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	runlineOpen(t, svc, ioc, "notes.md", 3, 1)

	// Code at point inside a fenced Markdown block runs fence content only.
	_, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code",
	})
	wantFence := "echo one\n# comment\nprintf 'two\\n'"
	if out.Command != wantFence {
		t.Fatalf("fenced code command=%q want %q", out.Command, wantFence)
	}
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("fenced code status=%s exit=%v", out.Status, out.ExitCode)
	}
	text := strings.Join(out.lines, "\n")
	if !strings.Contains(text, "one") || !strings.Contains(text, "two") {
		t.Fatalf("fenced code output missing: %q", text)
	}

	// Inline backtick code at the cursor column runs the span content.
	runlineOpen(t, svc, ioc, "notes.md", 8, 10)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code",
	})
	if out.Command != "printf 'inline-ok\\n'" ||
		out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 ||
		!strings.Contains(strings.Join(out.lines, "\n"), "inline-ok") {
		t.Fatalf("inline code run mismatch: %q %s %v %#v", out.Command, out.Status, out.ExitCode, out.lines)
	}

	// Explicit line with no column finds fenced or first inline code.
	runlineOpen(t, svc, ioc, "notes.md", 1, 1)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code", "line": 2,
	})
	if out.Command != wantFence {
		t.Fatalf("explicit fenced line command=%q", out.Command)
	}
	runlineOpen(t, svc, ioc, "notes.md", 1, 1)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code", "line": 7,
	})
	if out.Command != "printf 'inline-ok\\n'" {
		t.Fatalf("explicit inline line command=%q", out.Command)
	}

	// Plain text has no code at point.
	runlineOpen(t, svc, ioc, "notes.md", 7, 1)
	noCode := shellReq(t, svc, ioc, map[string]any{
		"id": "nocode", "op": "shell-run", "command_source": "code",
	})
	if noCode["ok"] != false || noCode["code"] != "invalid_request" {
		t.Fatalf("plain text code run not rejected: %v", noCode)
	}

	// Explicit code range inside the fence extracts the fenced block.
	runlineOpen(t, svc, ioc, "notes.md", 1, 1)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code",
		"start_line": 2, "end_line": 4,
	})
	if out.Command != wantFence {
		t.Fatalf("code range command=%q want %q", out.Command, wantFence)
	}
	runlineOpen(t, svc, ioc, "notes.md", 1, 1)
	noRange := shellReq(t, svc, ioc, map[string]any{
		"id": "nocoderange", "op": "shell-run", "command_source": "code",
		"start_line": 6, "end_line": 6,
	})
	if noRange["ok"] != false || noRange["code"] != "invalid_request" {
		t.Fatalf("plain code range not rejected: %v", noRange)
	}

	// Explicit line range runs raw multiline region text (comments/blank kept).
	runlineOpen(t, svc, ioc, "notes.md", 1, 1)
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "region",
		"start_line": 2, "end_line": 4,
	})
	if out.Command != wantFence {
		t.Fatalf("region range command=%q want %q", out.Command, wantFence)
	}
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("region range status=%s exit=%v", out.Status, out.ExitCode)
	}

	// Mark/point selection region (no explicit line range) runs exact text.
	runlineOpen(t, svc, ioc, "sel.sh", 1, 1)
	runlineSetPoint(t, svc, ioc, 0)
	runlineApplyCommand(t, svc, ioc, "set-mark")
	runlineSetPoint(t, svc, ioc, len("printf 'sel-ok\\n'"))
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "region",
	})
	if out.Command != "printf 'sel-ok\\n'" ||
		out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 ||
		!strings.Contains(strings.Join(out.lines, "\n"), "sel-ok") {
		t.Fatalf("mark region run mismatch: %q %s %v %#v", out.Command, out.Status, out.ExitCode, out.lines)
	}

	// No mark selection is rejected; whitespace selection is empty.
	runlineOpen(t, svc, ioc, "notes.md", 1, 1)
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "nosel", "op": "shell-run", "command_source": "region",
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("no-selection region not rejected: %v", r)
	}
	runlineOpen(t, svc, ioc, "blank.txt", 1, 1)
	runlineSetPoint(t, svc, ioc, 0)
	runlineApplyCommand(t, svc, ioc, "set-mark")
	runlineSetPoint(t, svc, ioc, 3)
	r = shellReq(t, svc, ioc, map[string]any{
		"id": "emptyregion", "op": "shell-run", "command_source": "region",
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("whitespace region not rejected: %v", r)
	}

	// Region about code range conflicts / bad range types stay structured.
	for _, req := range []map[string]any{
		{"id": "rev", "op": "shell-run", "command_source": "region",
			"start_line": 3, "end_line": 1},
		{"id": "colregion", "op": "shell-run", "command_source": "region",
			"col": 1},
		{"id": "codecombo", "op": "shell-run", "command_source": "code",
			"line": 2, "start_line": 2, "end_line": 4},
		{"id": "regioncmd", "op": "shell-run", "command_source": "region",
			"start_line": 0, "end_line": 0, "command": "echo no"},
	} {
		rr := shellReq(t, svc, ioc, req)
		if rr["ok"] != false || rr["code"] != "invalid_request" {
			t.Fatalf("%v accepted: %v", req["id"], rr)
		}
	}
}

func TestShellRunSourceRoleAndSafety(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("echo alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ro, roIO := newRunlineTestService(t, work, "read-only", false)
	for _, source := range []string{"line", "region", "code"} {
		r := shellReq(t, ro, roIO, map[string]any{
			"id": "ro-" + source, "op": "shell-run", "command_source": source,
		})
		if r["ok"] != false || r["code"] != "capability_denied" || r["seq"] != float64(0) {
			t.Fatalf("read-only %s run not denied cleanly: %v", source, r)
		}
	}

	// Focused non-editable surfaces (Dir/Code/output) cannot be read as a
	// command source; explicit editable view target still works.
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	runlineOpen(t, svc, ioc, "a.txt", 1, 1)
	viewResp := shellReq(t, svc, ioc, map[string]any{"id": "v", "op": "view"})
	viewMap, _ := viewResp["view"].(map[string]any)
	editableID, _ := viewMap["active_view"].(string)
	if editableID == "" {
		t.Fatalf("missing active editable view: %v", viewResp)
	}
	dir := shellReq(t, svc, ioc, map[string]any{
		"id": "dir", "op": "open-dir", "path": ".",
	})
	if dir["ok"] != true {
		t.Fatalf("open-dir failed: %v", dir)
	}
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "dirline", "op": "shell-run", "command_source": "line",
	})
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("Dir-focused run line not rejected read-only: %v", r)
	}
	seqBefore := svc.seq
	r = shellReq(t, svc, ioc, map[string]any{
		"id": "dirline-target", "op": "shell-run", "command_source": "line",
		"view": editableID,
	})
	if r["ok"] != true {
		t.Fatalf("explicit editable target failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	if svc.seq <= seqBefore {
		t.Fatalf("explicit target run did not mutate: %d -> %d", seqBefore, svc.seq)
	}
	out := waitShellDone(t, svc, viewID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "alpha") {
		t.Fatalf("targeted run output missing: %#v", out.lines)
	}
	// After the run focus is the output view; source resolution still rejects
	// output focus with read_only_view (source must be an editable buffer).
	r = shellReq(t, svc, ioc, map[string]any{
		"id": "outline", "op": "shell-run", "command_source": "line",
	})
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("output-focused run line not rejected read-only: %v", r)
	}
}

func TestShellRunLineRestoreNoSecrets(t *testing.T) {
	work := t.TempDir()
	line := "env; printf 'out-xyz\\n'\n"
	if err := os.WriteFile(filepath.Join(work, "sec.txt"), []byte(line), 0666); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRICH_RUNLINE_SECRET", "runline-secret-env")
	t.Setenv("API_KEY", "runline-api-secret")
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRunlineTestService(t, work, "command", false)
	svc.authToken = "RUNLINE-TOKEN-XYZ"
	svc.restorePath = restorePath
	runlineOpen(t, svc, ioc, "sec.txt", 1, 1)
	viewID, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "line",
	})
	text := strings.Join(out.lines, "\n")
	if !strings.Contains(text, "out-xyz") {
		t.Fatalf("line output missing: %q", text)
	}
	for _, forbidden := range []string{"RUNLINE-TOKEN-XYZ", "runline-secret-env", "runline-api-secret"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("line output leaked %q: %q", forbidden, text)
		}
	}
	rs := shellReq(t, svc, ioc, map[string]any{"id": "rs", "op": "restore-save"})
	if rs["ok"] != true {
		t.Fatalf("restore-save failed: %v", rs)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"RUNLINE-TOKEN-XYZ", "runline-secret-env", "runline-api-secret"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("restore leaked %q", forbidden)
		}
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rv := range rf.Views {
		if rv.ID == viewID && rv.Kind == viewKindOutput {
			found = true
			if rv.Surface != shellSurfaceShell {
				t.Fatalf("restored output surface=%q", rv.Surface)
			}
		}
	}
	if !found {
		t.Fatal("restore file lost output view identity")
	}
	restored, _ := newRunlineTestService(t, work, "edit", false)
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	rec := shellOutputView(t, restored, viewID)
	if !rec.Output.Restored || rec.Output.Status != shellStatusRestored || rec.Output.Running {
		t.Fatalf("restored output state mismatch: %+v", rec.Output)
	}
	if rec.Output.Command != "" || strings.Contains(strings.Join(rec.Output.lines, "\n"), "out-xyz") {
		t.Fatalf("restored output kept command/output: %+v", rec.Output)
	}
}

func TestShellRunLineOutputEditableBuffer(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	content := "printf 'first\\n'\nprintf 'second\\n'\n"
	if err := os.WriteFile(filepath.Join(work, "lines.sh"), []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	runlineOpen(t, svc, ioc, "lines.sh", 1, 1)
	viewID, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command_source": "line",
	})
	if out.Edited || out.buf == nil || out.buf.Point != 0 {
		t.Fatalf("fresh runline output editable state mismatch: edited=%v buf=%+v", out.Edited, out.buf)
	}
	sv := outputSurface(t, svc, viewID, false)
	if sv.Kind != viewKindOutput || !sv.Editable || sv.Buffer == nil ||
		sv.Point == nil || sv.Point.Offset != 0 || sv.Output == nil ||
		sv.Output.Command != "printf 'first\\n'" {
		t.Fatalf("runline output view fields mismatch: %+v", sv)
	}
	// Edit/mark/undo/redo the runline output like a normal editable buffer.
	for _, ev := range [][]any{
		{"command", "set-point", 0},
		{"type", "EDIT"},
	} {
		r := outputApply(t, svc, ioc, ev)
		if r["ok"] != true {
			t.Fatalf("runline output edit %v failed: %v", ev, r)
		}
	}
	if !out.Edited || !strings.HasPrefix(strings.Join(out.lines, "\n"), "EDIT") {
		t.Fatalf("runline output edit not reflected: edited=%v lines=%#v", out.Edited, out.lines)
	}
	r := shellReq(t, svc, ioc, map[string]any{
		"op": "view-range", "view": viewID, "start_line": 0, "count": 2,
	})
	if r["ok"] != true || !strings.Contains(strings.Join(anyStrings(r["lines"]), "\n"), "EDIT") {
		t.Fatalf("runline edited output view-range mismatch: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "undo"}})
	if r["ok"] != true || strings.HasPrefix(strings.Join(out.lines, "\n"), "EDIT") {
		t.Fatalf("runline output undo failed: %v lines=%#v", r, out.lines)
	}
	r = shellReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "redo"}})
	if r["ok"] != true || !strings.HasPrefix(strings.Join(out.lines, "\n"), "EDIT") {
		t.Fatalf("runline output redo failed: %v lines=%#v", r, out.lines)
	}
	// Source editable focus is untouched by an explicit output-view target.
	runlineOpen(t, svc, ioc, "lines.sh", 1, 1)
	src := curBuf(svc.core)
	srcText := src.Text
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "view": viewID, "event": []any{"command", "set-point", 0},
	})
	if r["ok"] != true {
		t.Fatalf("explicit runline output set-point failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "view": viewID, "event": []any{"type", "Q"},
	})
	if r["ok"] != true || curBuf(svc.core) != src || src.Text != srcText {
		t.Fatalf("explicit runline output edit touched source: %v", r)
	}
	// Rerun clears transient edits and repeats the resolved command.
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-run", "action": "rerun", "view": viewID,
	})
	if r["ok"] != true {
		t.Fatalf("runline output rerun failed: %v", r)
	}
	out = waitShellDone(t, svc, viewID)
	text := strings.Join(out.lines, "\n")
	if out.Edited || strings.HasPrefix(text, "EDIT") || strings.HasPrefix(text, "Q") ||
		!strings.HasPrefix(text, "$ printf 'first\\n'") ||
		!strings.Contains(text, "first") {
		t.Fatalf("runline rerun did not clear edits/repeat command: edited=%v text=%q",
			out.Edited, text)
	}
}

func anyStrings(v any) []string {
	arr, _ := v.([]any)
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestShellRunLineWindowedAndLegacy(t *testing.T) {
	for _, windowed := range []bool{false, true} {
		name := "legacy"
		if windowed {
			name = "windowed"
		}
		t.Run(name, func(t *testing.T) {
			work := t.TempDir()
			content := "echo " + name + "-ok\nprintf 'region-" + name + "\\n'\n"
			if err := os.WriteFile(filepath.Join(work, "mode.txt"), []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newRunlineTestService(t, work, "edit", windowed)
			if svc.stdio.windowed != windowed {
				t.Fatalf("negotiated windowed=%v want %v", svc.stdio.windowed, windowed)
			}
			runlineOpen(t, svc, ioc, "mode.txt", 1, 1)
			viewResp := shellReq(t, svc, ioc, map[string]any{"id": "v", "op": "view"})
			if viewResp["ok"] != true {
				t.Fatalf("view failed: %v", viewResp)
			}
			viewMap, _ := viewResp["view"].(map[string]any)
			wantSchema := float64(1)
			if windowed {
				wantSchema = 2
			}
			if viewMap["view_schema"] != wantSchema {
				t.Fatalf("view_schema=%v want %v", viewMap["view_schema"], wantSchema)
			}
			viewID, out := runlineOutput(t, svc, ioc, map[string]any{
				"op": "shell-run", "command_source": "line",
			})
			if out.Command != "echo "+name+"-ok" || out.Status != shellStatusExited ||
				out.ExitCode == nil || *out.ExitCode != 0 ||
				!strings.Contains(strings.Join(out.lines, "\n"), name+"-ok") {
				t.Fatalf("%s line run mismatch: %q %s %v %#v", name, out.Command, out.Status, out.ExitCode, out.lines)
			}
			if len(svc.vm.tabs) != 1 || svc.vm.focus != viewID ||
				svc.vm.activePaneState() == nil || svc.vm.activePaneState().View != viewID {
				t.Fatalf("%s line run opened tab/kept wrong pane: tabs=%d focus=%q",
					name, len(svc.vm.tabs), svc.vm.focus)
			}
			rec := shellOutputView(t, svc, viewID)
			if !strings.HasPrefix(rec.Title, "Shell: ") {
				t.Fatalf("%s title=%q", name, rec.Title)
			}
			// Region range works under both view schemas because source
			// resolution reads the service buffer, not viewport lines.
			runlineOpen(t, svc, ioc, "mode.txt", 1, 1)
			_, out = runlineOutput(t, svc, ioc, map[string]any{
				"op": "shell-run", "command_source": "region",
				"start_line": 1, "end_line": 1,
			})
			if out.Command != "printf 'region-"+name+"\\n'" ||
				out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 ||
				!strings.Contains(strings.Join(out.lines, "\n"), "region-"+name) {
				t.Fatalf("%s region run mismatch: %q %s %v %#v", name, out.Command, out.Status, out.ExitCode, out.lines)
			}
		})
	}
}

func TestRunlineReplacesPaneAndReusesOutput(t *testing.T) {
	for _, windowed := range []bool{false, true} {
		name := "legacy"
		if windowed {
			name = "windowed"
		}
		t.Run(name, func(t *testing.T) {
			work := t.TempDir()
			if err := os.WriteFile(filepath.Join(work, "data.txt"), []byte("one\n"), 0666); err != nil {
				t.Fatal(err)
			}
			content := "cat data.txt\nprintf 'second\\n'\n"
			if err := os.WriteFile(filepath.Join(work, "lines.sh"), []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newRunlineTestService(t, work, "edit", windowed)
			runlineOpen(t, svc, ioc, "lines.sh", 1, 1)
			editableRec := svc.vm.byID[svc.vm.focus]
			if editableRec == nil || editableRec.Kind != viewKindEditable {
				t.Fatalf("%s missing editable focus: %+v", name, editableRec)
			}
			var editableBuf *Buffer
			for _, b := range svc.core.Buffers {
				if b.ID == editableRec.BufferID {
					editableBuf = b
					break
				}
			}
			if editableBuf == nil {
				t.Fatal("editable buffer missing")
			}
			// Put point on line 2; explicit line-0 runs must not disturb it.
			secondLineOffset := len("cat data.txt\n")
			runlineSetPoint(t, svc, ioc, secondLineOffset)
			bufTextBefore, bufPointBefore := editableBuf.Text, editableBuf.Point
			if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || !svc.vm.isTabBarHidden() {
				t.Fatalf("%s setup tabs=%d active=%d hidden=%v",
					name, len(svc.vm.tabs), svc.vm.activeTab, svc.vm.isTabBarHidden())
			}
			tabID := svc.vm.tabs[0].ID
			paneID := svc.vm.activePaneState().ID
			viewsBefore := len(svc.vm.views)

			oneID, out := runlineOutput(t, svc, ioc, map[string]any{
				"op": "shell-run", "command_source": "line", "line": 0,
			})
			if out.Command != "cat data.txt" || out.Cwd != "." ||
				out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 ||
				!strings.Contains(strings.Join(out.lines, "\n"), "one") {
				t.Fatalf("%s line output mismatch: %+v", name, out)
			}
			if len(svc.vm.tabs) != 1 || svc.vm.tabs[0].ID != tabID ||
				svc.vm.activeTab != 0 || !svc.vm.isTabBarHidden() ||
				svc.vm.activePaneState() == nil || svc.vm.activePaneState().ID != paneID ||
				svc.vm.activePaneState().View != oneID || svc.vm.focus != oneID ||
				len(svc.vm.views) != viewsBefore+1 {
				t.Fatalf("%s line run added tab/mutated pane: tabs=%d tab0=%s activePane=%v focus=%q views=%d",
					name, len(svc.vm.tabs), svc.vm.tabs[0].ID,
					svc.vm.activePaneState(), svc.vm.focus, len(svc.vm.views))
			}
			if svc.vm.byID[editableRec.ID] == nil ||
				editableBuf.Text != bufTextBefore || editableBuf.Point != bufPointBefore ||
				editableBuf.Modified {
				t.Fatalf("%s source buffer mutated: rec=%v text=%v point=%d/%d modified=%v",
					name, svc.vm.byID[editableRec.ID] != nil,
					editableBuf.Text == bufTextBefore, editableBuf.Point, bufPointBefore,
					editableBuf.Modified)
			}
			ring := svc.vm.ringSnapshot()
			if len(ring) < 2 || ring[0] != oneID || ring[1] != editableRec.ID {
				t.Fatalf("%s ring after run=%v want [%s %s]", name, ring, oneID, editableRec.ID)
			}

			// Bury returns to the source editable in the same pane/tab; the
			// output stays live in ring/views.
			br := shellReq(t, svc, ioc, map[string]any{"id": "bury-1", "op": "bury"})
			if br["ok"] != true || br["changed"] != true || svc.vm.focus != editableRec.ID ||
				len(svc.vm.tabs) != 1 || svc.vm.activePaneState().View != editableRec.ID ||
				svc.vm.byID[oneID] == nil {
				t.Fatalf("%s bury did not return source: %v focus=%q", name, br, svc.vm.focus)
			}

			// Same command twice while idle reuses the same output view id and
			// clears the previous output; no new view/tab.
			if err := os.WriteFile(filepath.Join(work, "data.txt"), []byte("two\n"), 0666); err != nil {
				t.Fatal(err)
			}
			viewsAfterFirst := len(svc.vm.views)
			twoID, out2 := runlineOutput(t, svc, ioc, map[string]any{
				"op": "shell-run", "command_source": "line", "line": 0,
			})
			if twoID != oneID {
				t.Fatalf("%s line reuse id=%q want %q", name, twoID, oneID)
			}
			text := strings.Join(out2.lines, "\n")
			if strings.Contains(text, "\none\n") || !strings.Contains(text, "two") ||
				len(svc.vm.views) != viewsAfterFirst || len(svc.vm.tabs) != 1 ||
				svc.vm.tabs[0].ID != tabID || svc.vm.focus != oneID {
				t.Fatalf("%s reuse mutated layout/output: views=%d/%d tabs=%d focus=%q lines=%q",
					name, viewsAfterFirst, len(svc.vm.views), len(svc.vm.tabs),
					svc.vm.focus, text)
			}

			// Bury again, move point to line 2 and run via implicit cursor line:
			// a different command creates a separate output buffer while still
			// replacing the current pane (old output stays live detached).
			br = shellReq(t, svc, ioc, map[string]any{"id": "bury-2", "op": "bury"})
			if br["ok"] != true || br["changed"] != true || svc.vm.focus != editableRec.ID {
				t.Fatalf("%s second bury failed: %v focus=%q", name, br, svc.vm.focus)
			}
			runlineSetPoint(t, svc, ioc, secondLineOffset)
			viewsBeforeSecond := len(svc.vm.views)
			threeID, out3 := runlineOutput(t, svc, ioc, map[string]any{
				"op": "shell-run", "command_source": "line",
			})
			if threeID == oneID || out3.Command != "printf 'second\\n'" ||
				!strings.Contains(strings.Join(out3.lines, "\n"), "second") ||
				len(svc.vm.views) != viewsBeforeSecond+1 ||
				len(svc.vm.tabs) != 1 || svc.vm.tabs[0].ID != tabID ||
				svc.vm.focus != threeID || svc.vm.activePaneState().View != threeID ||
				svc.vm.byID[oneID] == nil || svc.vm.paneContaining(oneID) != nil {
				t.Fatalf("%s different command state wrong: id=%q/%q views=%d/%d tabs=%d focus=%q oldPane=%v",
					name, threeID, oneID, viewsBeforeSecond, len(svc.vm.views),
					len(svc.vm.tabs), svc.vm.focus, svc.vm.paneContaining(oneID))
			}

			// Bury and run the exact mark/point region text that matches the
			// first command: it reuses that output buffer again, no new tab.
			br = shellReq(t, svc, ioc, map[string]any{"id": "bury-3", "op": "bury"})
			if br["ok"] != true || br["changed"] != true || svc.vm.focus != editableRec.ID {
				t.Fatalf("%s third bury failed: %v focus=%q", name, br, svc.vm.focus)
			}
			runlineSetPoint(t, svc, ioc, 0)
			runlineApplyCommand(t, svc, ioc, "set-mark")
			runlineSetPoint(t, svc, ioc, len("cat data.txt"))
			viewsBeforeRegion := len(svc.vm.views)
			regionID, outRegion := runlineOutput(t, svc, ioc, map[string]any{
				"op": "shell-run", "command_source": "region",
			})
			if regionID != oneID || outRegion.Command != "cat data.txt" ||
				len(svc.vm.views) != viewsBeforeRegion ||
				len(svc.vm.tabs) != 1 || svc.vm.focus != oneID {
				t.Fatalf("%s region reuse mismatch: id=%q want=%q cmd=%q views=%d/%d tabs=%d",
					name, regionID, oneID, outRegion.Command,
					viewsBeforeRegion, len(svc.vm.views), len(svc.vm.tabs))
			}
		})
	}
}

func TestShellRunPaneReuseSplitHiddenAndZeroTab(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "data.txt"), []byte("split-ok\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.sh"), []byte("cat data.txt\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "hidden.txt"), []byte("hidden-ok\n"), 0666); err != nil {
		t.Fatal(err)
	}

	t.Run("split-pane", func(t *testing.T) {
		svc, ioc := newRunlineTestService(t, work, "edit", false)
		runlineOpen(t, svc, ioc, "a.sh", 1, 1)
		sourceID := svc.vm.focus
		if len(svc.vm.tabs) != 1 {
			t.Fatalf("split setup tabs=%d", len(svc.vm.tabs))
		}
		r := shellReq(t, svc, ioc, map[string]any{
			"id": "split", "op": "pane", "action": "split", "orientation": "vertical",
		})
		if r["ok"] != true {
			t.Fatalf("pane split failed: %v", r)
		}
		panes := svc.vm.allPanes()
		if len(panes) != 2 || len(svc.vm.tabs) != 1 {
			t.Fatalf("split setup panes=%d tabs=%d", len(panes), len(svc.vm.tabs))
		}
		activeID := svc.vm.activePane
		otherID := ""
		for _, p := range panes {
			if p.ID != activeID {
				otherID = p.ID
			}
		}
		if otherID == "" {
			t.Fatalf("split missing other pane: %+v", panes)
		}
		viewID, out := runlineOutput(t, svc, ioc, map[string]any{
			"op": "shell-run", "command_source": "line",
		})
		if !strings.Contains(strings.Join(out.lines, "\n"), "split-ok") {
			t.Fatalf("split line output mismatch: %#v", out.lines)
		}
		other := svc.vm.findPane(otherID)
		active := svc.vm.findPane(activeID)
		if len(svc.vm.tabs) != 1 || len(svc.vm.allPanes()) != 2 ||
			active == nil || active.View != viewID || svc.vm.focus != viewID ||
			other == nil || other.View != sourceID || svc.vm.byID[sourceID] == nil {
			t.Fatalf("split shell-run state active=%+v other=%+v tabs=%d focus=%q src=%q",
				active, other, len(svc.vm.tabs), svc.vm.focus, sourceID)
		}
		// Burying the output restores the source only in the active pane.
		br := shellReq(t, svc, ioc, map[string]any{"id": "bury", "op": "bury"})
		if br["ok"] != true || br["changed"] != true || svc.vm.focus != sourceID ||
			svc.vm.findPane(activeID).View != sourceID ||
			svc.vm.findPane(otherID).View != sourceID || len(svc.vm.tabs) != 1 {
			t.Fatalf("split bury state active=%+v other=%+v tabs=%d",
				svc.vm.findPane(activeID), svc.vm.findPane(otherID), len(svc.vm.tabs))
		}
	})

	t.Run("hidden-tab-bar", func(t *testing.T) {
		svc, ioc := newRunlineTestService(t, work, "edit", false)
		if err := svc.ensureStartupDirView(work); err != nil {
			t.Fatalf("startup dir failed: %v", err)
		}
		if len(svc.vm.tabs) != 1 || !svc.vm.isTabBarHidden() {
			t.Fatalf("startup hidden setup tabs=%d hidden=%v", len(svc.vm.tabs), svc.vm.isTabBarHidden())
		}
		if err := os.WriteFile(filepath.Join(work, "hidden.sh"), []byte("cat hidden.txt\n"), 0666); err != nil {
			t.Fatal(err)
		}
		open := shellReq(t, svc, ioc, map[string]any{
			"id": "open-hidden", "op": "open-file", "path": "hidden.sh",
			"replace": true,
		})
		if open["ok"] != true || len(svc.vm.tabs) != 1 || !svc.vm.isTabBarHidden() {
			t.Fatalf("hidden editable setup failed: %v tabs=%d hidden=%v",
				open, len(svc.vm.tabs), svc.vm.isTabBarHidden())
		}
		sourceID := svc.vm.focus
		viewID, out := runlineOutput(t, svc, ioc, map[string]any{
			"op": "shell-run", "command_source": "line",
		})
		if !strings.Contains(strings.Join(out.lines, "\n"), "hidden-ok") {
			t.Fatalf("hidden line output mismatch: %#v", out.lines)
		}
		lay, _, _ := svc.vm.buildLayout(svc.core)
		if len(svc.vm.tabs) != 1 || !svc.vm.isTabBarHidden() || !lay.TabBarHidden ||
			lay.Root == nil || lay.Root.Rect.Y != 0 || svc.vm.focus != viewID ||
			svc.vm.activePaneState().View != viewID || svc.vm.byID[sourceID] == nil {
			t.Fatalf("hidden shell-run wrong: tabs=%d hidden=%v layout=%+v focus=%q",
				len(svc.vm.tabs), svc.vm.isTabBarHidden(), lay, svc.vm.focus)
		}
		br := shellReq(t, svc, ioc, map[string]any{"id": "bury-h", "op": "bury"})
		if br["ok"] != true || br["changed"] != true || svc.vm.focus != sourceID ||
			!svc.vm.isTabBarHidden() || len(svc.vm.tabs) != 1 {
			t.Fatalf("hidden bury wrong: %v focus=%q hidden=%v tabs=%d",
				br, svc.vm.focus, svc.vm.isTabBarHidden(), len(svc.vm.tabs))
		}
		reuseID, _ := runlineOutput(t, svc, ioc, map[string]any{
			"op": "shell-run", "command_source": "line",
		})
		if reuseID != viewID || len(svc.vm.tabs) != 1 || !svc.vm.isTabBarHidden() ||
			svc.vm.focus != viewID {
			t.Fatalf("hidden reuse wrong: id=%q/%q tabs=%d hidden=%v focus=%q",
				reuseID, viewID, len(svc.vm.tabs), svc.vm.isTabBarHidden(), svc.vm.focus)
		}
	})

	t.Run("blank-and-no-pane", func(t *testing.T) {
		svc, ioc := newRunlineTestService(t, work, "edit", false)
		if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 ||
			!svc.vm.isTabBarHidden() || svc.vm.tabs[0].ID != implicitTabID {
			t.Fatalf("fresh service blank implicit tab mismatch tabs=%d active=%d hidden=%v",
				len(svc.vm.tabs), svc.vm.activeTab, svc.vm.isTabBarHidden())
		}
		id, _ := shellRun(t, svc, ioc, map[string]any{
			"id": "zero-run", "op": "shell-run", "surface": "shell",
			"command": `printf 'zero\n'`,
		})
		waitShellDone(t, svc, id)
		if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || !svc.vm.isTabBarHidden() ||
			svc.vm.focus != id || len(svc.vm.allPanes()) != 1 ||
			svc.vm.activePaneState().View != id {
			t.Fatalf("blank shell-run wrong: tabs=%d active=%d hidden=%v focus=%q",
				len(svc.vm.tabs), svc.vm.activeTab, svc.vm.isTabBarHidden(), svc.vm.focus)
		}
		// Defensive legacy edge: no current pane/root at all still installs the
		// deterministic implicit root/pane and places output there.
		svc2, ioc2 := newRunlineTestService(t, work, "edit", false)
		svc2.vm.root = nil
		svc2.vm.activePane = ""
		svc2.vm.focus = ""
		id2, _ := shellRun(t, svc2, ioc2, map[string]any{
			"id": "nopane-run", "op": "shell-run", "surface": "shell",
			"command": `printf 'nopane\n'`,
		})
		waitShellDone(t, svc2, id2)
		if len(svc2.vm.tabs) != 1 || svc2.vm.activeTab != 0 ||
			svc2.vm.focus != id2 || len(svc2.vm.allPanes()) != 1 ||
			svc2.vm.activePaneState().View != id2 {
			t.Fatalf("no-pane shell-run wrong: tabs=%d active=%d focus=%q panes=%d",
				len(svc2.vm.tabs), svc2.vm.activeTab, svc2.vm.focus,
				len(svc2.vm.allPanes()))
		}
	})
}

func runlineCodeView(t *testing.T, svc *contextService, work, text string, wrapCols int) *serviceViewRec {
	t.Helper()
	rec := svc.vm.newView(viewKindExternal, "code-session", "Code: runline test")
	rec.External = newExternalViewState(rec.ID, "ses_runline", "", "", "main", "Runline test", "build")
	rec.External.bufferWork = "sub"
	rec.External.wrapCols = wrapCols
	rec.External.Parts = []*externalPart{{ID: "p1", Type: "text", Text: text}}
	return rec
}

func runlineFindCodeViewRow(t *testing.T, rec *serviceViewRec, pred func(viewRowItem) bool) (int, viewRowItem) {
	t.Helper()
	total := rec.External.cachedRowCount()
	for i := 0; i < total; i++ {
		rows := rec.External.rowsRange(i, 1)
		if len(rows) == 1 && pred(rows[0]) {
			return i, rows[0]
		}
	}
	t.Fatalf("no matching Code view row in %d rows", total)
	return 0, viewRowItem{}
}

func TestShellRunThisLineAndCodeFromCodeView(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	text := "Intro line\n\n```sh\nprintf 'cv-line-ok\\n'\nprintf 'cv-code-ok\\n'\n```\n\n" +
		"Inline `printf 'cv-inline-ok\\n'` tail\n\nPlain row\n"
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	rec := runlineCodeView(t, svc, work, text, 80)

	codeRow, row := runlineFindCodeViewRow(t, rec, func(r viewRowItem) bool {
		return r.CodeBlock && strings.Contains(r.Text, "cv-line-ok")
	})
	if row.CodePadCols <= 0 {
		t.Fatalf("code row missing pad cols: %+v", row)
	}
	_, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "line", "view": rec.ID,
		"line": codeRow,
	})
	if out.Command != "printf 'cv-line-ok\\n'" {
		t.Fatalf("code view line command=%q", out.Command)
	}
	if out.Cwd != "sub" {
		t.Fatalf("code view line cwd=%q want sub", out.Cwd)
	}
	if out.Status != shellStatusExited || out.ExitCode == nil || *out.ExitCode != 0 {
		t.Fatalf("code view line status=%s exit=%v", out.Status, out.ExitCode)
	}
	if !strings.Contains(strings.Join(out.lines, "\n"), "cv-line-ok") {
		t.Fatalf("code view line output missing: %#v", out.lines)
	}

	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code", "view": rec.ID,
		"line": codeRow, "col": 0,
	})
	wantBlock := "printf 'cv-line-ok\\n'\nprintf 'cv-code-ok\\n'"
	if out.Command != wantBlock {
		t.Fatalf("code view fence command=%q want %q", out.Command, wantBlock)
	}
	if !strings.Contains(strings.Join(out.lines, "\n"), "cv-code-ok") {
		t.Fatalf("code view fence output missing: %#v", out.lines)
	}

	inlineRow, irow := runlineFindCodeViewRow(t, rec, func(r viewRowItem) bool {
		return strings.Contains(r.Text, "cv-inline-ok")
	})
	inlineCol := 0
	for _, sp := range irow.Spans {
		if mdStyleHas(sp.Style, "code") && sp.Start < len(irow.Text) {
			inlineCol = mdStringWidth(irow.Text[:sp.Start])
			break
		}
	}
	if inlineCol == 0 {
		t.Fatalf("inline code span missing: %+v", irow)
	}
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code", "view": rec.ID,
		"line": inlineRow, "col": inlineCol,
	})
	if out.Command != "printf 'cv-inline-ok\\n'" {
		t.Fatalf("code view inline command=%q", out.Command)
	}
	if !strings.Contains(strings.Join(out.lines, "\n"), "cv-inline-ok") {
		t.Fatalf("code view inline output missing: %#v", out.lines)
	}

	plainRow, _ := runlineFindCodeViewRow(t, rec, func(r viewRowItem) bool {
		return r.Text == "Plain row"
	})
	_, out = runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "line", "view": rec.ID,
		"line": plainRow,
	})
	if out.Command != "Plain row" {
		t.Fatalf("plain code view line command=%q", out.Command)
	}

	// Non-code rows reject source code with no mutation.
	beforeSeq := svc.seq
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "code-view-no-code", "op": "shell-run",
		"command_source": "code", "view": rec.ID, "line": plainRow, "col": 0,
	})
	if r["ok"] == true || r["code"] != "invalid_request" {
		t.Fatalf("plain row code source should reject: %v", r)
	}
	if svc.seq != beforeSeq {
		t.Fatalf("rejected code source mutated seq: %d -> %d", beforeSeq, svc.seq)
	}
}

func TestShellRunThisCodeFromRawCodeViewFence(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	text := "before\n\n```sh\necho ok-raw\n```\n\nafter\n"
	rec := runlineCodeView(t, svc, work, text, 19)
	row, _ := runlineFindCodeViewRow(t, rec, func(r viewRowItem) bool {
		return strings.Contains(r.Text, "echo ok-raw")
	})
	_, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "command_source": "code", "view": rec.ID,
		"line": row, "col": 0,
	})
	if out.Command != "echo ok-raw" {
		t.Fatalf("raw fence command=%q", out.Command)
	}
	if !strings.Contains(strings.Join(out.lines, "\n"), "ok-raw") {
		t.Fatalf("raw fence output missing: %#v", out.lines)
	}
}

func TestShellRunCodeViewRejectsNonLineCodeSources(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	rec := runlineCodeView(t, svc, work, "echo nope\n", 10)
	before := svc.seq
	r := shellReq(t, svc, ioc, map[string]any{
		"id": "code-view-region", "op": "shell-run",
		"command_source": "region", "view": rec.ID, "line": 0,
	})
	if r["ok"] == true || r["code"] != "read_only_view" {
		t.Fatalf("Code view region should reject read_only_view: %v", r)
	}
	if svc.seq != before {
		t.Fatalf("rejected region mutated seq: %d -> %d", before, svc.seq)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"id": "code-view-command", "op": "shell-run",
		"command_source": "line", "view": rec.ID, "line": 0,
		"command": "echo injected",
	})
	if r["ok"] == true || r["code"] != "invalid_request" {
		t.Fatalf("Code view line+command should reject: %v", r)
	}
	if svc.seq != before {
		t.Fatalf("rejected command mutated seq: %d -> %d", before, svc.seq)
	}
}
