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
	// After the run focus is the read-only output view; source line is rejected.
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
