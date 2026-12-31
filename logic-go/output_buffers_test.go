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
		return strings.Contains(rec.Output.linesText(), needle)
	})
}

func TestOutputReadOnlyShellAndCompileBufferOps(t *testing.T) {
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
	if sv.Kind != viewKindOutput || sv.Editable || sv.Buffer == nil || sv.Point == nil ||
		sv.Modified || sv.Selection.Kind != "none" || sv.Cursor.Kind != "point" ||
		sv.Buffer.Mark != nil {
		t.Fatalf("read-only output fields mismatch: %+v", sv)
	}
	joined := strings.Join(sv.Lines, "\n")
	if !strings.Contains(joined, "hello world") ||
		!strings.Contains(joined, "main.go:1:1: error: bad") ||
		!strings.Contains(joined, "### Compile exit with 0") {
		t.Fatalf("output lines missing content: %q", joined)
	}
	if sv.Output == nil || sv.Output.Kind != shellSurfaceCompile || sv.Output.Edited {
		t.Fatalf("output metadata mismatch: %+v", sv.Output)
	}
	if sv.Output.OutputLimit != int(shellSpoolMaxBytes) || sv.Output.OutputBytes <= 0 {
		t.Fatalf("full-output metadata mismatch: %+v", sv.Output)
	}

	// Editing a read-only output rejects with no seq/buffer change.
	before := svc.seq
	r := outputApply(t, svc, ioc, []any{"type", "X"})
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("output edit not rejected read-only: %v", r)
	}
	if svc.seq != before {
		t.Fatalf("rejected edit bumped seq: %d->%d", before, svc.seq)
	}
	// view-point stays available read-only over the spool lines.
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "view-point", "view": viewID, "line": 3, "col": 0,
	})
	if r["ok"] != true || r["line"] != float64(3) || r["offset"] == nil ||
		r["line_count"] != float64(out.lineCount()) {
		t.Fatalf("read-only view-point failed: %v", r)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "view-range", "view": viewID, "start_line": 2, "count": 2,
	})
	if r["ok"] != true || !strings.Contains(strings.Join(anyStrings(r["lines"]), "\n"), "main.go:1:1: error: bad") {
		t.Fatalf("read-only view-range failed: %v", r)
	}
	// File save on output is never written to disk.
	save := shellReq(t, svc, ioc, map[string]any{"op": "save"})
	if save["ok"] != false || save["code"] != "read_only_view" || save["no_mutation"] != true {
		t.Fatalf("save on output not rejected: %v", save)
	}
	// Diagnostics still parse from the spool for compile output.
	r = shellReq(t, svc, ioc, map[string]any{"op": "shell-error", "action": "next"})
	if r["ok"] != true {
		t.Fatalf("compile diagnostics from spool failed: %v", r)
	}
}

func TestOutputReadOnlyRestoreNonPersistence(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	if err := os.WriteFile(filepath.Join(work, "src.txt"), []byte("source-line\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-output-ro", restorePath, nil)
	open := shellReq(t, svc, ioc, map[string]any{
		"op": "open-file", "path": "src.txt", "base": "workspace",
	})
	if open["ok"] != true {
		t.Fatalf("open source failed: %v", open)
	}
	outID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `printf 'restore-out-xyz\n'`,
	})
	out := waitShellDone(t, svc, outID)
	if !strings.Contains(strings.Join(out.linesCopy(), "\n"), "restore-out-xyz") {
		t.Fatalf("output missing: %#v", out.linesCopy())
	}
	rs := shellReq(t, svc, ioc, map[string]any{"op": "restore-save"})
	if rs["ok"] != true {
		t.Fatalf("restore-save failed: %v", rs)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"restore-out-xyz", "printf"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("restore leaked %q: %s", forbidden, string(data))
		}
	}
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-restore-output-ro",
		restorePath, nil)
	_ = rio
	for _, rec := range restored.vm.views {
		if rec.Kind != viewKindOutput || rec.Output == nil {
			continue
		}
		if rec.Output.Command != "" || strings.Contains(rec.Output.linesText(), "restore-out-xyz") {
			t.Fatalf("restored output kept command/output: %+v", rec.Output)
		}
		if outputEditableSurface(rec) {
			t.Fatalf("restored shell output should be read-only: %+v", rec.Output)
		}
	}
}

func TestOutputReadOnlyWindowedViewFields(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newRunlineTestService(t, work, "edit", true)
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `printf 'win-line\n'`,
	})
	waitShellDone(t, svc, viewID)
	r := shellReq(t, svc, ioc, map[string]any{
		"op": "apply", "event": []any{"type", "W"},
	})
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("windowed read-only output edit not rejected: %v", r)
	}
	v := svc.buildServiceViewMode(true)
	for _, sv := range v.Views {
		if sv.ID != viewID {
			continue
		}
		if sv.Editable || sv.Buffer == nil || sv.Point == nil || sv.Window == nil ||
			sv.Cursor.Kind != "point" {
			t.Fatalf("windowed output fields mismatch: %+v", sv)
		}
		if sv.Buffer.Text != "" {
			t.Fatalf("windowed read-only output buffer should omit full text: %+v", sv.Buffer)
		}
		if !strings.Contains(strings.Join(sv.Window.Lines, "\n"), "win-line") {
			t.Fatalf("windowed output text missing: %+v", sv.Window)
		}
		raw, err := json.Marshal(sv)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"text":"$ printf`) {
			t.Fatalf("windowed output view leaked full buffer text: %s", raw)
		}
	}
}

func TestOutputSpoolReadOnlySplitHiddenCloseCleanup(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRunlineTestService(t, work, "edit", false)
	viewID, out := runlineOutput(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell", "command": `printf 'shared-out\n'`,
	})
	_ = out
	waitShellDone(t, svc, viewID)
	rec := shellOutputView(t, svc, viewID)
	if rec.Output.spool == nil {
		t.Fatal("shell output has no spool")
	}
	spoolPath := rec.Output.spool.path
	if fi, err := os.Stat(spoolPath); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("spool path stat/mode mismatch: %v %v", fi, err)
	}
	// Keep another live view so close-buffer targets the output, then remove
	// the spool file.
	shellReq(t, svc, ioc, map[string]any{
		"op": "open-file", "path": "a.txt", "base": "workspace",
	})
	closeResp := shellReq(t, svc, ioc, map[string]any{
		"op": "close-buffer", "view": viewID,
	})
	if closeResp["ok"] != true {
		t.Fatalf("close output failed: %v", closeResp)
	}
	if _, err := os.Stat(spoolPath); !os.IsNotExist(err) {
		t.Fatalf("spool file not removed on close: %v", err)
	}
}
