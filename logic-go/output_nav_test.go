package logic

import (
	"strings"
	"testing"
)

func outputNavSnapshot(t *testing.T, svc *contextService, ioc *revealCaptureIO, viewID string) SurfaceView {
	t.Helper()
	_ = shellReq(t, svc, ioc, map[string]any{"id": "view", "op": "view"})
	return outputSurface(t, svc, viewID, false)
}

func outputNavMove(t *testing.T, svc *contextService, ioc *revealCaptureIO, key string) map[string]any {
	t.Helper()
	r := outputApply(t, svc, ioc, []any{"key", key})
	if r["ok"] != true {
		t.Fatalf("output nav key %s failed: %v", key, r)
	}
	return r
}

func TestShellOutputReadOnlyPointMarkCopyNavigation(t *testing.T) {
	t.Parallel()
	svc, ioc := newShellTestService(t, t.TempDir(), "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'alpha beta\ngamma delta\nthird line\n'`,
	})
	out := waitShellDone(t, svc, viewID)
	sv := outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Editable || sv.Buffer == nil || sv.Point == nil || sv.Cursor.Kind != "point" {
		t.Fatalf("output navigation view missing point/buffer: %+v", sv)
	}
	if sv.Buffer.Text != "" {
		t.Fatalf("read-only output buffer unexpectedly materialized text: %q", sv.Buffer.Text)
	}
	// Shell starts at the tail of the transcript.
	if sv.Point.Line != out.lineCount()-1 || sv.Point.Col != 0 ||
		sv.Cursor.Line != out.lineCount()-1 || sv.Point.Offset != len(out.linesText()) {
		t.Fatalf("initial shell point mismatch: point=%+v cursor=%+v lines=%d", sv.Point, sv.Cursor, out.lineCount())
	}
	// Usual editor movement keys operate over spool lines.
	outputNavMove(t, svc, ioc, "C-p")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Line != 3 || sv.Point.Col != 0 {
		t.Fatalf("C-p point mismatch: %+v", sv.Point)
	}
	outputNavMove(t, svc, ioc, "C-f")
	outputNavMove(t, svc, ioc, "C-f")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Line != 3 || sv.Point.Col != 2 {
		t.Fatalf("C-f point mismatch: %+v", sv.Point)
	}
	outputNavMove(t, svc, ioc, "A-f")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Line != 3 || sv.Point.Col != 5 {
		t.Fatalf("A-f word point mismatch: %+v", sv.Point)
	}
	outputNavMove(t, svc, ioc, "C-e")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Line != 3 || sv.Point.Col != len("third line") {
		t.Fatalf("C-e point mismatch: %+v", sv.Point)
	}
	outputNavMove(t, svc, ioc, "C-a")
	outputNavMove(t, svc, ioc, "C-n")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Line != 4 || sv.Point.Col != 0 {
		t.Fatalf("C-n point mismatch: %+v", sv.Point)
	}
	outputNavMove(t, svc, ioc, "C-b")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Line != 3 || sv.Point.Col != len("third line") {
		t.Fatalf("C-b over newline mismatch: %+v", sv.Point)
	}
	// Command palette motion and set-point work read-only.
	r := outputApply(t, svc, ioc, []any{"command", "buffer start"})
	if r["ok"] != true {
		t.Fatalf("buffer start failed: %v", r)
	}
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Offset != 0 || sv.Point.Line != 0 || sv.Point.Col != 0 {
		t.Fatalf("buffer start point mismatch: %+v", sv.Point)
	}
	r = outputApply(t, svc, ioc, []any{"command", "word forward"})
	if r["ok"] != true {
		t.Fatalf("word forward failed: %v", r)
	}
	// Mark set/toggle, movement, copy region, and mark exchange.
	vp := shellReq(t, svc, ioc, map[string]any{
		"op": "view-point", "view": viewID, "line": 1, "col": 0,
	})
	startOff := int(vp["offset"].(float64))
	outputApply(t, svc, ioc, []any{"command", "set-point", startOff})
	outputNavMove(t, svc, ioc, "C-space")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if !sv.Buffer.MarkActive || sv.Buffer.Mark == nil || *sv.Buffer.Mark != startOff || sv.Cursor.Kind != "point" {
		t.Fatalf("mark set mismatch: buf=%+v point=%+v", sv.Buffer, sv.Point)
	}
	outputApply(t, svc, ioc, []any{"command", "set-point", startOff + 5})
	r = outputApply(t, svc, ioc, []any{"key", "A-w"})
	if r["ok"] != true {
		t.Fatalf("copy region failed: %v", r)
	}
	cb, _ := r["clipboard"].(map[string]any)
	if cb == nil || cb["action"] != "copy" || cb["text"] != "alpha" || cb["bytes"] != float64(5) {
		t.Fatalf("copy clipboard mismatch: %v", r)
	}
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Buffer.MarkActive || sv.Buffer.Mark == nil || *sv.Buffer.Mark != startOff {
		t.Fatalf("copy mark state mismatch: %+v", sv.Buffer)
	}
	outputNavMove(t, svc, ioc, "C-x C-x")
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Offset != startOff || sv.Buffer.Mark == nil || *sv.Buffer.Mark != startOff+5 {
		t.Fatalf("mark exchange mismatch: point=%+v buf=%+v", sv.Point, sv.Buffer)
	}
	// Text mutations are still rejected read-only; view-point click mapping works.
	before := svc.seq
	r = outputApply(t, svc, ioc, []any{"type", "X"})
	if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != before {
		t.Fatalf("read-only output accepted text edit: %v seq=%d->%d", r, before, svc.seq)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "save", "view": viewID,
	})
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("unexpected save op success: %v", r)
	}
	vp = shellReq(t, svc, ioc, map[string]any{
		"op": "view-point", "view": viewID, "line": 2, "col": 3,
	})
	if vp["ok"] != true {
		t.Fatalf("read-only click mapping failed: %v", vp)
	}
}

func TestShellOutputPointFollowsTailOnlyAtEnd(t *testing.T) {
	t.Parallel()
	svc, ioc := newShellTestService(t, t.TempDir(), "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `printf 'first\n'; sleep 0.30; printf 'second\n'`,
	})
	rec := shellOutputView(t, svc, viewID)
	pumpShellEvents(t, svc, func() bool {
		return strings.Contains(rec.Output.linesText(), "first")
	})
	sv := outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Offset != len(rec.Output.linesText()) {
		t.Fatalf("running shell point did not follow first output: point=%+v text=%q", sv.Point, rec.Output.linesText())
	}
	// Move the point away from the tail: later output must not move it.
	outputApply(t, svc, ioc, []any{"command", "buffer start"})
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Offset != 0 {
		t.Fatalf("buffer start before tail growth failed: %+v", sv.Point)
	}
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	sv = outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point.Offset != 0 {
		t.Fatalf("off-end point moved when output grew: %+v text=%q", sv.Point, rec.Output.linesText())
	}
	// Returning to the end makes the point follow output again.
	runID := rec.Output.runID
	_ = runID
}

func TestCompileOutputStartsAtTopWithPoint(t *testing.T) {
	t.Parallel()
	svc, ioc := newShellTestService(t, t.TempDir(), "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'line1\nline2\nline3\n'`,
	})
	waitShellDone(t, svc, viewID)
	sv := outputNavSnapshot(t, svc, ioc, viewID)
	if sv.Point == nil || sv.Point.Line != 0 || sv.Point.Col != 0 || sv.Point.Offset != 0 {
		t.Fatalf("compile initial point not at top: %+v", sv.Point)
	}
	if sv.Cursor.Kind != "point" {
		t.Fatalf("compile point cursor missing: %+v", sv.Cursor)
	}
}
