package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func outputSurface(t *testing.T, svc *contextService, viewID string, windowed bool) SurfaceView {
	t.Helper()
	v := svc.buildServiceViewMode(windowed)
	for _, sv := range v.Views {
		if sv.ID == viewID {
			return sv
		}
	}
	t.Fatalf("output view %s missing from built view", viewID)
	return SurfaceView{}
}

func outputApply(t *testing.T, svc *contextService, ioc *revealCaptureIO, ev []any) map[string]any {
	t.Helper()
	return shellReq(t, svc, ioc, map[string]any{"op": "apply", "event": ev})
}

func waitOutputContains(t *testing.T, svc *contextService, viewID, needle string) {
	t.Helper()
	rec := shellOutputView(t, svc, viewID)
	pumpShellEvents(t, svc, func() bool {
		return strings.Contains(strings.Join(rec.Output.lines, "\n"), needle)
	})
}

func TestOutputEditableShellAndCompileBufferOps(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")

	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'hello world\nmain.go:1:1: error: bad\nlast\n'`,
	})
	out := waitShellDone(t, svc, viewID)
	if out.Edited {
		t.Fatal("fresh output marked edited")
	}
	sv := outputSurface(t, svc, viewID, false)
	if sv.Kind != viewKindOutput || !sv.Editable || sv.Buffer == nil || sv.Point == nil ||
		sv.Modified || sv.Selection.Kind != "none" || sv.Cursor.Kind != "point" {
		t.Fatalf("editable output fields missing: %+v", sv)
	}
	if sv.Buffer.Name == "" || sv.Buffer.Modified || sv.Buffer.Mark != nil ||
		sv.Buffer.Point != 0 || sv.Point.Offset != 0 {
		t.Fatalf("fresh output buffer/point mismatch: buf=%+v point=%+v", sv.Buffer, sv.Point)
	}
	if !strings.Contains(sv.Buffer.Text, "hello world") ||
		!strings.Contains(sv.Buffer.Text, "main.go:1:1: error: bad") {
		t.Fatalf("output buffer text missing: %q", sv.Buffer.Text)
	}
	if sv.Output == nil || sv.Output.Kind != shellSurfaceCompile || sv.Output.Edited {
		t.Fatalf("output metadata mismatch: %+v", sv.Output)
	}

	// Point/mark/selection endpoints and view-point mapping.
	r := outputApply(t, svc, ioc, []any{"command", "set-point", 2})
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "set-mark"})
	if r["ok"] != true {
		t.Fatalf("set-mark failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "set-point", 5})
	if r["ok"] != true {
		t.Fatalf("second set-point failed: %v", r)
	}
	sv = outputSurface(t, svc, viewID, false)
	if sv.Buffer.Mark == nil || *sv.Buffer.Mark != 2 || sv.Buffer.Point != 5 ||
		!sv.Buffer.MarkActive || sv.Point.Offset != 5 {
		t.Fatalf("mark/selection endpoints mismatch: buf=%+v point=%+v", sv.Buffer, sv.Point)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "view-point", "view": viewID, "line": 0, "col": 5,
	})
	if r["ok"] != true || r["offset"] != float64(5) || r["line"] != float64(0) {
		t.Fatalf("view-point on editable output failed: %v", r)
	}
	line1Start := out.buf.lineStartAt(out.buf.lineEndAt(0) + 1)
	if out.buf.lineSlice(1) != "hello world" {
		t.Fatalf("compile output line 1=%q", out.buf.lineSlice(1))
	}
	r = outputApply(t, svc, ioc, []any{"command", "set-selection", line1Start, line1Start + 5})
	if r["ok"] != true {
		t.Fatalf("set-selection failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "copy"})
	if r["ok"] != true {
		t.Fatalf("copy failed: %v", r)
	}
	clip, _ := r["clipboard"].(map[string]any)
	if clip == nil || clip["action"] != "copy" || clip["text"] != "hello" {
		t.Fatalf("copy clipboard mismatch: %v", r["clipboard"])
	}
	// cut/yank/undo/redo on the shared editor core.
	r = outputApply(t, svc, ioc, []any{"command", "cut"})
	if r["ok"] != true {
		t.Fatalf("cut failed: %v", r)
	}
	if out.buf.lineSlice(1) != " world" {
		t.Fatalf("cut did not edit output text: line1=%q", out.buf.lineSlice(1))
	}
	r = outputApply(t, svc, ioc, []any{"command", "undo"})
	if r["ok"] != true || out.buf.lineSlice(1) != "hello world" {
		t.Fatalf("undo failed: %v lines=%#v", r, out.lines)
	}
	r = outputApply(t, svc, ioc, []any{"command", "redo"})
	if r["ok"] != true || out.buf.lineSlice(1) != " world" {
		t.Fatalf("redo failed: %v lines=%#v", r, out.lines)
	}
	r = outputApply(t, svc, ioc, []any{"command", "yank"})
	if r["ok"] != true || out.buf.lineSlice(1) != "hello world" {
		t.Fatalf("yank failed: %v lines=%#v", r, out.lines)
	}

	// Key motion, type insert, newline, editops, deletion.
	r = outputApply(t, svc, ioc, []any{"command", "set-point", 0})
	if r["ok"] != true {
		t.Fatalf("set-point 0 failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"key", "Right"})
	if r["ok"] != true {
		t.Fatalf("Right failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"type", "Z"})
	if r["ok"] != true {
		t.Fatalf("type on output failed: %v", r)
	}
	if out.buf.lineSlice(0) != "$Z printf 'hello world\\nmain.go:1:1: error: bad\\nlast\\n'" || !out.Edited {
		t.Fatalf("type insert mismatch: edited=%v line0=%q", out.Edited, out.buf.lineSlice(0))
	}
	r = outputApply(t, svc, ioc, []any{"key", "Backspace"})
	if r["ok"] != true || !strings.HasPrefix(out.buf.lineSlice(0), "$ printf") {
		t.Fatalf("Backspace mismatch: %v line0=%q", r, out.buf.lineSlice(0))
	}
	r = outputApply(t, svc, ioc, []any{"command", "new line"})
	if r["ok"] != true {
		t.Fatalf("new line failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "indent line"})
	if r["ok"] != true {
		t.Fatalf("indent line on output failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "unindent line"})
	if r["ok"] != true {
		t.Fatalf("unindent line on output failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"key", "C-a"})
	if r["ok"] != true {
		t.Fatalf("C-a failed: %v", r)
	}
	if r = outputApply(t, svc, ioc, []any{"command", "unset-mark"}); r["ok"] != true {
		t.Fatalf("unset-mark before keyboard mark failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"key", "C-space"})
	if r["ok"] != true {
		t.Fatalf("C-space failed: %v", r)
	}
	sv = outputSurface(t, svc, viewID, false)
	if sv.Buffer.Mark == nil || !sv.Buffer.MarkActive {
		t.Fatalf("keyboard mark not exposed: %+v", sv.Buffer)
	}

	// Compile diagnostics navigation still works and edits refresh diagnostics.
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": viewID,
	})
	if r["ok"] != true || r["status"] != "selected" || r["path"] != "main.go" {
		t.Fatalf("compile diagnostics navigation failed: %v", r)
	}
	// Clear the active keyboard mark so flush lines filters the whole buffer.
	if r = outputApply(t, svc, ioc, []any{"command", "unset-mark"}); r["ok"] != true {
		t.Fatalf("unset-mark before flush failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "flush lines", "main.go:1:1"})
	if r["ok"] != true || out.DiagnosticCount != 0 {
		t.Fatalf("flush lines did not refresh diagnostics: %v count=%d", r, out.DiagnosticCount)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": viewID,
	})
	if r["ok"] != true || r["status"] != "no_errors" {
		t.Fatalf("edited compile output should have no diagnostics: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "undo"})
	if r["ok"] != true || out.DiagnosticCount != 1 {
		t.Fatalf("undo did not restore diagnostics: %v count=%d", r, out.DiagnosticCount)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": viewID,
	})
	if r["ok"] != true || r["status"] != "selected" || r["path"] != "main.go" {
		t.Fatalf("restored diagnostics navigation failed: %v", r)
	}

	// No-op file operations are rejected without bumping seq or writing disk.
	seq := svc.seq
	for _, req := range []map[string]any{
		{"op": "save"},
		{"op": "save-as", "path": "out.txt"},
		{"op": "revert-buffer", "view": viewID},
	} {
		rr := shellReq(t, svc, ioc, req)
		if rr["ok"] != false || rr["code"] != "not_file_buffer" ||
			rr["editable"] != true || rr["file"] != false || rr["no_mutation"] != true {
			t.Fatalf("output file op %v not rejected as non-file: %v", req["op"], rr)
		}
		if svc.seq != seq {
			t.Fatalf("output file op %v bumped seq", req["op"])
		}
	}
	if _, err := os.Stat(filepath.Join(work, "out.txt")); !os.IsNotExist(err) {
		t.Fatalf("save-as on output created file: %v", err)
	}
	// Save event/command/key on apply are rejected with no mutation.
	for _, ev := range [][]any{
		{"save"},
		{"command", "save"},
		{"key", "C-x C-s"},
		{"open", "main.go"},
	} {
		seq = svc.seq
		linesBefore := strings.Join(out.lines, "\n")
		rr := outputApply(t, svc, ioc, ev)
		if rr["ok"] != false || rr["code"] != "not_file_buffer" || rr["no_mutation"] != true {
			t.Fatalf("output apply file event %v not rejected: %v", ev, rr)
		}
		if svc.seq != seq || strings.Join(out.lines, "\n") != linesBefore {
			t.Fatalf("output apply file event %v mutated state", ev)
		}
	}
}

func TestOutputEditableReadOnlyRoleAndExplicitTarget(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "src.txt"), []byte("source-line\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	open := shellReq(t, svc, ioc, map[string]any{
		"op": "open-file", "path": "src.txt", "base": "workspace",
	})
	if open["ok"] != true {
		t.Fatalf("open source failed: %v", open)
	}
	outID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `printf 'out-line\n'`,
	})
	out := waitShellDone(t, svc, outID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "out-line") {
		t.Fatalf("output missing: %#v", out.lines)
	}

	// Explicit output view target applies edits without focusing it and
	// without touching the source editable buffer.
	sourceBuf := curBuf(svc.core)
	sourceBefore := sourceBuf.Text
	r := shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "view": outID, "event": []any{"command", "set-point", 0},
	})
	if r["ok"] != true {
		t.Fatalf("explicit output view apply failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "view": outID, "event": []any{"type", "Q"},
	})
	if r["ok"] != true || !strings.HasPrefix(strings.Join(out.lines, "\n"), "Q$") {
		t.Fatalf("explicit output view edit failed: %v lines=%#v", r, out.lines)
	}
	if curBuf(svc.core) != sourceBuf || sourceBuf.Text != sourceBefore {
		t.Fatalf("explicit output view edit changed source buffer: %q", sourceBuf.Text)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "view": outID, "event": []any{"type", "X"},
		"base_seq": svc.seq - 1,
	})
	if r["ok"] != false || r["code"] != "conflict" {
		t.Fatalf("stale base_seq on output apply not conflict: %v", r)
	}

	// Read-only role cannot edit/save/close output but may map view-point.
	roIO := &revealCaptureIO{}
	roClient := &clientState{ioc: roIO, role: "read-only", ready: true, transport: "stdio"}
	roReq := func(req map[string]any) map[string]any {
		base := map[string]any{"v": 1, "id": "ro", "source": "agent", "actor": "ro-test"}
		for k, v := range req {
			base[k] = v
		}
		line, err := json.Marshal(base)
		if err != nil {
			t.Fatal(err)
		}
		svc.handleLineFor(roClient, string(line))
		return roIO.lastResponse(t)
	}
	seq := svc.seq
	linesBefore := strings.Join(out.lines, "\n")
	for _, req := range []map[string]any{
		{"op": "apply", "view": outID, "event": []any{"type", "Z"}},
		{"op": "save"},
		{"op": "save-as", "path": "x.txt"},
		{"op": "revert-buffer", "view": outID},
		{"op": "close-buffer", "view": outID},
	} {
		rr := roReq(req)
		if rr["ok"] != false || rr["code"] != "capability_denied" {
			t.Fatalf("read-only %s not denied: %v", req["op"], rr)
		}
	}
	if svc.seq != seq || strings.Join(out.lines, "\n") != linesBefore {
		t.Fatalf("read-only output ops mutated state: seq %d->%d lines=%q",
			seq, svc.seq, strings.Join(out.lines, "\n"))
	}
	r = roReq(map[string]any{
		"op": "view-point", "view": outID, "line": 0, "col": 0,
	})
	if r["ok"] != true || r["offset"] != float64(0) {
		t.Fatalf("read-only view-point on output failed: %v", r)
	}
}

func TestOutputEditableStreamPreservesPointMarkEditsUndo(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'first\n'; sleep 0.35; printf 'tail\n'`,
	})
	rec := shellOutputView(t, svc, viewID)
	out := rec.Output
	waitOutputContains(t, svc, viewID, "first")
	if !out.Running {
		t.Fatal("command finished before streaming edit window")
	}
	// Select a region and insert while running.
	r := outputApply(t, svc, ioc, []any{"command", "set-selection", 2, 5})
	if r["ok"] != true {
		t.Fatalf("set-selection while running failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"type", "X"})
	if r["ok"] != true {
		t.Fatalf("edit while running failed: %v", r)
	}
	sv := outputSurface(t, svc, viewID, false)
	if sv.Buffer == nil || sv.Buffer.Mark == nil || *sv.Buffer.Mark != 2 ||
		sv.Buffer.Point != 6 || !sv.Buffer.MarkActive {
		t.Fatalf("point/mark after running edit mismatch: %+v", sv.Buffer)
	}
	pointBefore, markBefore := sv.Buffer.Point, *sv.Buffer.Mark
	if !strings.Contains(sv.Buffer.Text, "X") {
		t.Fatalf("edit text missing while running: %q", sv.Buffer.Text)
	}

	waitShellDone(t, svc, viewID)
	sv = outputSurface(t, svc, viewID, false)
	if sv.Buffer == nil || sv.Buffer.Point != pointBefore || sv.Buffer.Mark == nil ||
		*sv.Buffer.Mark != markBefore || !sv.Buffer.MarkActive {
		t.Fatalf("stream append lost user point/mark: before=%d/%d after=%+v",
			pointBefore, markBefore, sv.Buffer)
	}
	text := strings.Join(out.lines, "\n")
	if !strings.Contains(text, "tail") || !strings.Contains(text, "X") {
		t.Fatalf("streamed output/edit missing: %q", text)
	}
	if !strings.HasSuffix(text, "tail\n") && !strings.HasSuffix(text, "tail") {
		t.Fatalf("stream output not appended at end: %q", text)
	}

	// Undo preserves streamed output appended after the edit; redo restores edit.
	r = outputApply(t, svc, ioc, []any{"command", "undo"})
	if r["ok"] != true {
		t.Fatalf("undo after stream failed: %v", r)
	}
	text = strings.Join(out.lines, "\n")
	if strings.Contains(text, "X") || !strings.Contains(text, "tail") {
		t.Fatalf("undo lost streamed output or kept edit: %q", text)
	}
	r = outputApply(t, svc, ioc, []any{"command", "redo"})
	if r["ok"] != true {
		t.Fatalf("redo after stream failed: %v", r)
	}
	text = strings.Join(out.lines, "\n")
	tailLines := 0
	for _, ln := range out.lines {
		if ln == "tail" {
			tailLines++
		}
	}
	if !strings.Contains(text, "X") || tailLines != 1 {
		t.Fatalf("redo mismatch: %q", text)
	}
}

func TestOutputEditableBoundsRerunAndInterrupt(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'one\n'; sleep 0.25; printf 'late\n'`,
	})
	out := waitShellDone(t, svc, viewID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "late") {
		t.Fatalf("setup output missing: %#v", out.lines)
	}
	// Oversized edit fails closed with no mutation/seq bump.
	seq := svc.seq
	linesBefore := strings.Join(out.lines, "\n")
	r := outputApply(t, svc, ioc, []any{"type", strings.Repeat("x", shellMaxBufferBytes+1)})
	if r["ok"] != false || r["code"] != "event_failed" || r["no_mutation"] != true ||
		svc.seq != seq || strings.Join(out.lines, "\n") != linesBefore {
		t.Fatalf("oversized output edit not rejected atomically: %v seq=%d->%d", r, seq, svc.seq)
	}
	// Near-cap edit succeeds; rerun clears text/undo/point/mark/edited/diagnostics.
	r = outputApply(t, svc, ioc, []any{"type", strings.Repeat("y", shellMaxBufferBytes-len(out.buf.Text))})
	if r["ok"] != true || !out.Edited {
		t.Fatalf("near-cap output edit failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "set-point", 3})
	if r["ok"] != true {
		t.Fatalf("set-point before rerun failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"command", "set-mark"})
	if r["ok"] != true {
		t.Fatalf("set-mark before rerun failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-run", "action": "rerun", "view": viewID,
		"surface": "shell",
	})
	if r["ok"] != true {
		t.Fatalf("rerun failed: %v", r)
	}
	out = waitShellDone(t, svc, viewID)
	out = shellOutputView(t, svc, viewID).Output
	text := strings.Join(out.lines, "\n")
	if strings.Contains(text, "yyyy") || !strings.HasPrefix(out.lines[0], "$ printf") ||
		!strings.Contains(text, "\none\n") || !strings.Contains(text, "late") {
		t.Fatalf("rerun did not clear edited output: %q", text[:minInt(len(text), 120)])
	}
	if out.Edited || out.buf == nil || out.buf.Point != 0 || out.buf.HasMark ||
		len(out.buf.Undo) != 0 || len(out.buf.Redo) != 0 {
		t.Fatalf("rerun did not reset editable state: edited=%v buf=%+v", out.Edited, out.buf)
	}
	r = outputApply(t, svc, ioc, []any{"command", "undo"})
	if r["ok"] != true || strings.Join(out.lines, "\n") != text {
		t.Fatalf("undo after rerun kept stale edit: %v", r)
	}

	// Interrupt preserves edits made while running and partial output.
	longID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'start\n'; sleep 5`, "timeout_ms": 5000,
	})
	waitOutputContains(t, svc, longID, "start")
	r = shellReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-point", 0}})
	if r["ok"] != true {
		t.Fatalf("set-point long output failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"type", "KEEP"}})
	if r["ok"] != true {
		t.Fatalf("edit long output failed: %v", r)
	}
	ir := shellReq(t, svc, ioc, map[string]any{
		"op": "shell-interrupt", "view": longID,
	})
	if ir["ok"] != true || ir["interrupted"] != true {
		t.Fatalf("interrupt failed: %v", ir)
	}
	longOut := waitShellDone(t, svc, longID)
	longText := strings.Join(longOut.lines, "\n")
	if longOut.Status != shellStatusInterrupted || !strings.Contains(longText, "KEEP") ||
		!strings.Contains(longText, "start") || !longOut.Edited {
		t.Fatalf("interrupt lost output edits: status=%s edited=%v text=%q",
			longOut.Status, longOut.Edited, longText)
	}
}

func TestOutputEditableHiddenBurySplitCloseAndCanonicalStability(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "src.txt"), []byte("source\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	if r := shellReq(t, svc, ioc, map[string]any{
		"op": "open-file", "path": "src.txt", "base": "workspace",
	}); r["ok"] != true {
		t.Fatalf("open source failed: %v", r)
	}
	sourceID := svc.vm.focus
	stateBefore := shellReq(t, svc, ioc, map[string]any{"id": "st0", "op": "state"})
	frameBefore := stateBefore["frame"]

	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'top\n'; sleep 0.3; printf 'bottom\n'`,
	})
	out := shellOutputView(t, svc, viewID).Output
	waitOutputContains(t, svc, viewID, "top")
	r := outputApply(t, svc, ioc, []any{"command", "set-point", 0})
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	r = outputApply(t, svc, ioc, []any{"type", "EDIT"})
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	pointAfterEdit := out.buf.Point
	br := shellReq(t, svc, ioc, map[string]any{"op": "bury"})
	if br["ok"] != true || br["changed"] != true || svc.vm.focus != sourceID {
		t.Fatalf("bury output failed: %v focus=%q", br, svc.vm.focus)
	}
	// Streaming continues into the hidden output view.
	pumpShellEvents(t, svc, func() bool { return !out.Running })
	if !strings.Contains(strings.Join(out.lines, "\n"), "bottom") {
		t.Fatalf("hidden output missed streamed output: %#v", out.lines)
	}
	if out.buf.Point != pointAfterEdit || !strings.HasPrefix(strings.Join(out.lines, "\n"), "EDIT") {
		t.Fatalf("hidden stream lost edit/point: point=%d/%d lines=%#v",
			out.buf.Point, pointAfterEdit, out.lines)
	}
	// Re-focus output, split a duplicate pane and edit: both panes share the
	// same output buffer/point (editable buffer semantics).
	r = shellReq(t, svc, ioc, map[string]any{"op": "focus", "view": viewID})
	if r["ok"] != true || svc.vm.focus != viewID {
		t.Fatalf("focus hidden output failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "pane", "action": "split", "orientation": "vertical",
	})
	if r["ok"] != true {
		t.Fatalf("split output pane failed: %v", r)
	}
	if len(svc.vm.allPanes()) != 2 {
		t.Fatalf("split panes=%d want 2", len(svc.vm.allPanes()))
	}
	r = outputApply(t, svc, ioc, []any{"command", "set-point", 2})
	if r["ok"] != true {
		t.Fatalf("set-point split output failed: %v", r)
	}
	v := svc.buildServiceView()
	found := 0
	for _, sv := range v.Views {
		if sv.ID == viewID {
			found++
			if !sv.Editable || sv.Buffer == nil || sv.Buffer.Point != 2 || sv.Point == nil || sv.Point.Offset != 2 {
				t.Fatalf("split output view state mismatch: %+v", sv)
			}
		}
	}
	if found != 1 {
		t.Fatalf("duplicate panes should share one output view record (found %d)", found)
	}
	// Canonical .state/.frame remain slice-core only (no output text/secrets)
	// and unchanged by output focus/edit/stream.
	r = shellReq(t, svc, ioc, map[string]any{"id": "st1", "op": "state"})
	if r["ok"] != true || r["frame"] != frameBefore || r["state"] != stateBefore["state"] {
		t.Fatalf("output edit changed canonical state/frame: ok=%v stateEq=%v frameEq=%v",
			r["ok"], r["state"] == stateBefore["state"], r["frame"] == frameBefore)
	}
	stateText, _ := r["state"].(string)
	if strings.Contains(stateText, "EDIT") || strings.Contains(stateText, "bottom") ||
		strings.Contains(stateText, "printf") {
		t.Fatalf("canonical state leaked output text/command: %q", stateText)
	}
	// Closing output discards transient edits and leaves source/file intact.
	closeR := shellReq(t, svc, ioc, map[string]any{
		"op": "close-buffer", "view": viewID,
	})
	if closeR["ok"] != true || closeR["closed_kind"] != viewKindOutput ||
		closeR["changed"] != true {
		t.Fatalf("close edited output failed: %v", closeR)
	}
	if svc.vm.byID[viewID] != nil {
		t.Fatal("closed output view still registered")
	}
	if svc.vm.byID[sourceID] == nil {
		t.Fatal("closing output removed source editable view")
	}
	if data, err := os.ReadFile(filepath.Join(work, "src.txt")); err != nil || string(data) != "source\n" {
		t.Fatalf("output edit/close touched source file: %q err=%v", data, err)
	}
}

func TestOutputEditableRestoreNonPersistence(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-output-edit", restorePath, nil)
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'OUT-SECRET-XYZ\n'`,
	})
	out := waitShellDone(t, svc, viewID)
	if !strings.Contains(strings.Join(out.lines, "\n"), "OUT-SECRET-XYZ") {
		t.Fatalf("setup output missing: %#v", out.lines)
	}
	if r := outputApply(t, svc, ioc, []any{"command", "set-point", 0}); r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	if r := outputApply(t, svc, ioc, []any{"type", "RESTORE-EDIT-SECRET-XYZ"}); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	if r := outputApply(t, svc, ioc, []any{"command", "set-mark"}); r["ok"] != true {
		t.Fatalf("set-mark failed: %v", r)
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	assertRestoreNoSecret(t, data, []string{
		"RESTORE-EDIT-SECRET-XYZ", "OUT-SECRET-XYZ", "printf", "$ printf",
	}, "edited output restore file")
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rv := range saved.Views {
		if rv.ID == viewID && rv.Kind == viewKindOutput {
			found = true
			if rv.Buffer != "" || rv.Title != "Shell" {
				t.Fatalf("restore output view persisted extra state: %+v", rv)
			}
		}
	}
	if !found {
		t.Fatal("restore file lost output identity")
	}

	restored, rio := newRestoreAuditService(t, work, "command", "ctx-restore-output-edit", "", nil)
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	restored.restorePath = restorePath
	rec := shellOutputView(t, restored, viewID)
	if !rec.Output.Restored || rec.Output.Edited || rec.Output.Command != "" ||
		len(rec.Output.lines) != 1 || rec.Output.lines[0] != "" ||
		rec.Output.buf == nil || rec.Output.buf.Text != "" || rec.Output.buf.Point != 0 ||
		rec.Output.buf.HasMark {
		t.Fatalf("restored output editable state mismatch: %+v buf=%+v", rec.Output, rec.Output.buf)
	}
	sv := outputSurface(t, restored, viewID, false)
	if sv.Kind != viewKindOutput || !sv.Editable || sv.Buffer == nil || sv.Point == nil ||
		sv.Buffer.Text != "" || sv.Point.Offset != 0 || sv.Buffer.Mark != nil {
		t.Fatalf("restored output view fields mismatch: %+v", sv)
	}
	// Restored output is an editable empty transient buffer, cannot rerun,
	// edits do not persist, and save remains unavailable.
	r := restoreAuditReq(t, restored, rio, map[string]any{
		"op": "apply", "event": []any{"type", "EPHEMERAL-SECRET-XYZ"},
	})
	if r["ok"] != true || !rec.Output.Edited ||
		!strings.Contains(strings.Join(rec.Output.lines, "\n"), "EPHEMERAL-SECRET-XYZ") {
		t.Fatalf("edit restored output failed: %v", r)
	}
	r = restoreAuditReq(t, restored, rio, map[string]any{"op": "save"})
	if r["ok"] != false || r["code"] != "not_file_buffer" {
		t.Fatalf("save restored output not rejected: %v", r)
	}
	r = restoreAuditReq(t, restored, rio, map[string]any{
		"op": "shell-run", "action": "rerun", "view": viewID,
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("restored output rerun not rejected: %v", r)
	}
	data2 := saveRestoreAudit(t, restored, rio, restorePath)
	assertRestoreNoSecret(t, data2, []string{"EPHEMERAL-SECRET-XYZ", "OUT-SECRET-XYZ"},
		"restored edited output resave")
}

func TestOutputEditableWindowedViewFields(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newRunlineTestService(t, work, "edit", true)
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `printf 'win-line\n'`,
	})
	waitShellDone(t, svc, viewID)
	r := shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "event": []any{"command", "set-point", 0},
	})
	if r["ok"] != true {
		t.Fatalf("windowed output set-point failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "event": []any{"type", "W"},
	})
	if r["ok"] != true {
		t.Fatalf("windowed output edit failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "event": []any{"command", "set-selection", 0, 2},
	})
	if r["ok"] != true {
		t.Fatalf("windowed output selection failed: %v", r)
	}
	v := svc.buildServiceViewMode(true)
	for _, sv := range v.Views {
		if sv.ID != viewID {
			continue
		}
		if !sv.Editable || sv.Buffer == nil || sv.Point == nil ||
			sv.Buffer.Mark == nil || *sv.Buffer.Mark != 0 || sv.Buffer.Point != 2 ||
			!sv.Buffer.MarkActive || sv.Point.Offset != 2 {
			t.Fatalf("windowed output editable fields mismatch: %+v", sv)
		}
		if !sv.Buffer.omitText || sv.Window == nil ||
			!strings.Contains(strings.Join(sv.Window.Lines, "\n"), "W$ printf") {
			t.Fatalf("windowed output text/window mismatch: buf=%+v window=%+v", sv.Buffer, sv.Window)
		}
		raw, err := json.Marshal(sv)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"text":"W$`) {
			t.Fatalf("windowed output view leaked full buffer text: %s", raw)
		}
		return
	}
	t.Fatal("windowed output view missing")
}
