package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellDiagParseFormatsPathsBounds(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.c"), []byte("int main(){}\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n"), 0666); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.c"), []byte("x\n"), 0666); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "link")
	if err := os.Symlink(outside, link); err == nil {
		t.Cleanup(func() { _ = os.Remove(link) })
	}
	absInside := filepath.Join(work, "sub", "a.c")
	absOutside := filepath.Join(outside, "secret.c")
	longMsg := strings.Repeat("x", 1000)
	lines := []string{
		"$ make (ignored command echo)",
		"main.go:12:5: undefined: x",
		"main.go:7: missing return",
		"sub/a.c:3:7: error: expected ';'",
		"sub/a.c:4:2: warning: unused variable",
		"sub/a.c:5:1: fatal error: missing.h: No such file or directory",
		"\x1b[1msub/a.c:6:9:\x1b[0m error: colored",
		"generic/file.rs:10:20: something bad",
		"./main.go:8:1: dotted path",
		absInside + ":9:4: error: absolute inside",
		absOutside + ":1:1: error: absolute outside",
		"../outside.c:1:1: error: parent escape",
		"link/secret.c:1:1: error: symlink escape",
		"12:34:56 timestamps are not diagnostics",
		"foo.c:0:1: error: bad line",
		"foo.c:1:0: error: bad col",
		"foo.c:1:1: note: informational note",
		"foo.c:1:1:   ",
		"big.c:1:1: error: " + longMsg,
	}
	diags, truncated := parseShellDiagnostics(lines, work, ".", "")
	if truncated {
		t.Fatal("small input unexpectedly truncated")
	}
	want := []struct {
		path, severity, msg string
		line, col           int
	}{
		{"main.go", "error", "undefined: x", 12, 5},
		{"main.go", "error", "missing return", 7, 1},
		{"sub/a.c", "error", "expected ';'", 3, 7},
		{"sub/a.c", "warning", "unused variable", 4, 2},
		{"sub/a.c", "fatal", "missing.h: No such file or directory", 5, 1},
		{"sub/a.c", "error", "colored", 6, 9},
		{"generic/file.rs", "error", "something bad", 10, 20},
		{"main.go", "error", "dotted path", 8, 1},
		{"sub/a.c", "error", "absolute inside", 9, 4},
		{absOutside, "error", "absolute outside", 1, 1},
		{"../outside.c", "error", "parent escape", 1, 1},
		{"link/secret.c", "error", "symlink escape", 1, 1},
		{"big.c", "error", longMsg[:shellDiagMaxMessageBytes], 1, 1},
	}
	if len(diags) != len(want) {
		t.Fatalf("got %d diagnostics %+v, want %d", len(diags), diags, len(want))
	}
	for i, w := range want {
		d := diags[i]
		if d.Path != w.path || d.Severity != w.severity || d.Line != w.line ||
			d.Col != w.col || d.Message != w.msg {
			t.Fatalf("diag[%d] = %+v, want %+v", i, d, w)
		}
		if len(d.Message) > shellDiagMaxMessageBytes || len(d.Path) > shellDiagMaxPathBytes {
			t.Fatalf("diag[%d] over bound: %+v", i, d)
		}
		if d.OutputLine < 0 || d.OutputLine >= len(lines) {
			t.Fatalf("diag[%d] output line out of range: %d", i, d.OutputLine)
		}
	}
	if diags[12].OutputLine != len(lines)-1 {
		t.Fatalf("output_line=%d want %d", diags[12].OutputLine, len(lines)-1)
	}

	// Relative diagnostics resolve against the output cwd, falling back to the
	// workspace root when the cwd-joined path does not exist.
	byCwd, _ := parseShellDiagnostics([]string{
		"a.c:2:1: error: in cwd",
		"sub/a.c:3:1: error: from root",
	}, work, "sub", "")
	if len(byCwd) != 2 || byCwd[0].Path != "sub/a.c" || byCwd[1].Path != "sub/a.c" {
		t.Fatalf("cwd resolution mismatch: %+v", byCwd)
	}

	// Huge/many lines are bounded deterministically.
	many := make([]string, 0, 200)
	for i := 0; i < 200; i++ {
		many = append(many, fmt.Sprintf("f.go:%d:1: error: e%d", i+1, i))
	}
	bounded, trunc := parseShellDiagnostics(many, work, ".", "")
	if !trunc || len(bounded) != shellDiagMaxCount {
		t.Fatalf("bounds: len=%d truncated=%v want %d true", len(bounded), trunc, shellDiagMaxCount)
	}
	if bounded[0].Line != 1 || bounded[shellDiagMaxCount-1].Line != shellDiagMaxCount {
		t.Fatalf("order not preserved: first=%+v last=%+v", bounded[0], bounded[shellDiagMaxCount-1])
	}

	// Oversized lines are truncated before parsing and secrets are redacted.
	secret := "SECRET-TOKEN-XYZ"
	redacted, _ := parseShellDiagnostics([]string{
		"main.go:2:3: error: value " + secret + " " + strings.Repeat("z", 5000),
	}, work, ".", secret)
	if len(redacted) != 1 {
		t.Fatalf("redaction diag missing: %+v", redacted)
	}
	if strings.Contains(redacted[0].Message, secret) ||
		!strings.Contains(redacted[0].Message, "[redacted]") ||
		len(redacted[0].Message) > shellDiagMaxMessageBytes {
		t.Fatalf("redaction/bound mismatch: %+v", redacted[0])
	}
}

func shellViewEntry(t *testing.T, svc *contextService, viewID string) *shellViewState {
	t.Helper()
	rec := shellOutputView(t, svc, viewID)
	return rec.Output
}

func TestShellErrorNavigateSkipsStopsAndViewModes(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n\nfunc main() {\n\tx\n}\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.c"), []byte("int main(){\n  return 0\n}\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'main.go:4:2: undefined: x\nsub/a.c:2:3: warning: unused variable\n'`,
	})
	out := waitShellDone(t, svc, viewID)
	if out.DiagnosticCount != 2 || len(out.Diagnostics) != 2 || out.DiagnosticIndex != -1 {
		t.Fatalf("output diagnostics metadata mismatch: %+v", out)
	}
	if out.Diagnostics[0].Path != "main.go" || out.Diagnostics[0].Line != 4 ||
		out.Diagnostics[0].Col != 2 || out.Diagnostics[0].Severity != "error" ||
		out.Diagnostics[0].OutputLine != 1 {
		t.Fatalf("diag0 mismatch: %+v", out.Diagnostics[0])
	}
	if out.Diagnostics[1].Path != "sub/a.c" || out.Diagnostics[1].Severity != "warning" ||
		out.Diagnostics[1].OutputLine != 2 {
		t.Fatalf("diag1 mismatch: %+v", out.Diagnostics[1])
	}
	// Diagnostics are present in both legacy and windowed view metadata.
	for _, windowed := range []bool{false, true} {
		v := svc.buildServiceViewMode(windowed)
		found := false
		for _, sv := range v.Views {
			if sv.ID == viewID && sv.Output != nil {
				found = true
				if sv.Output.DiagnosticCount != 2 || len(sv.Output.Diagnostics) != 2 {
					t.Fatalf("windowed=%v output diagnostics mismatch: %+v", windowed, sv.Output)
				}
			}
		}
		if !found {
			t.Fatalf("output view missing in windowed=%v view", windowed)
		}
	}

	next := func(action string, extra map[string]any) map[string]any {
		req := map[string]any{
			"op": "shell-error", "action": action, "view": viewID,
		}
		for k, v := range extra {
			req[k] = v
		}
		return shellReq(t, svc, ioc, req)
	}
	r := next("next", nil)
	if r["ok"] != true || r["status"] != "selected" || r["path"] != "main.go" ||
		r["line"] != float64(4) || r["col"] != float64(2) ||
		r["diagnostic_count"] != float64(2) || r["diagnostic_index"] != float64(0) ||
		r["error_nav"] != true {
		t.Fatalf("next 0 mismatch: %v", r)
	}
	if out.DiagnosticIndex != 0 {
		t.Fatalf("persisted index=%d want 0", out.DiagnosticIndex)
	}
	seqAfter0 := svc.seq
	if r["view"] == nil {
		t.Fatal("selection response missing updated view snapshot")
	}
	r = next("next", nil)
	if r["status"] != "selected" || r["path"] != "sub/a.c" ||
		r["severity"] != "warning" || r["diagnostic_index"] != float64(1) {
		t.Fatalf("next 1 mismatch: %v", r)
	}
	seqAfter1 := svc.seq
	if seqAfter1 <= seqAfter0 {
		t.Fatal("selection did not advance seq")
	}
	// Stop semantics (Trich "That's all"): no wrap at the ends, no mutation.
	r = next("next", nil)
	if r["ok"] != true || r["status"] != "end" || r["path"] != "sub/a.c" ||
		r["diagnostic_index"] != float64(1) || r["view"] != nil ||
		svc.seq != seqAfter1 || out.DiagnosticIndex != 1 {
		t.Fatalf("end stop mismatch: %v seq=%d want %d", r, svc.seq, seqAfter1)
	}
	r = next("prev", nil)
	if r["status"] != "selected" || r["path"] != "main.go" || out.DiagnosticIndex != 0 {
		t.Fatalf("prev 0 mismatch: %v", r)
	}
	seqAtStart := svc.seq
	r = next("prev", nil)
	if r["ok"] != true || r["status"] != "start" || r["path"] != "main.go" ||
		r["diagnostic_index"] != float64(0) || r["view"] != nil ||
		svc.seq != seqAtStart {
		t.Fatalf("start stop mismatch: %v", r)
	}
	// Line action (Enter on an output line): selects only the diagnostic on
	// that 0-based output line; clean lines are a non-fatal no-op.
	r = next("line", map[string]any{"line": 2})
	if r["status"] != "selected" || r["path"] != "sub/a.c" || out.DiagnosticIndex != 1 {
		t.Fatalf("line 2 select mismatch: %v", r)
	}
	seqAtLine := svc.seq
	r = next("line", map[string]any{"line": 0})
	if r["ok"] != true || r["status"] != "no_diagnostic_on_line" || svc.seq != seqAtLine {
		t.Fatalf("clean line mismatch: %v", r)
	}
	if r := next("bogus", nil); r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("bad action not rejected: %v", r)
	}
	if r := next("line", nil); r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("missing line not rejected: %v", r)
	}

	// No errors -> non-fatal no_errors status, no seq mutation.
	okID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile", "command": `printf 'compile-ok'`,
	})
	okOut := waitShellDone(t, svc, okID)
	if okOut.DiagnosticCount != 0 {
		t.Fatalf("clean output has diagnostics: %+v", okOut.Diagnostics)
	}
	seqClean := svc.seq
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": okID,
	})
	if r["ok"] != true || r["status"] != "no_errors" || r["view"] != nil ||
		svc.seq != seqClean {
		t.Fatalf("no_errors mismatch: %v", r)
	}

	// Missing/directory diagnostics are skipped; if none are openable the
	// status stays non-fatal and selects nothing.
	if err := os.WriteFile(filepath.Join(work, "real.go"), []byte("package main\n"), 0666); err != nil {
		t.Fatal(err)
	}
	skipID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'missing.go:1:1: error: gone\nsub:1:1: error: dir\nreal.go:2:1: error: real\n'`,
	})
	skipOut := waitShellDone(t, svc, skipID)
	if skipOut.DiagnosticCount != 3 {
		t.Fatalf("skip diagnostics=%d want 3", skipOut.DiagnosticCount)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": skipID,
	})
	if r["ok"] != true || r["status"] != "selected" || r["path"] != "real.go" ||
		r["diagnostic_index"] != float64(2) || r["skipped"] != float64(2) {
		t.Fatalf("skip to real mismatch: %v", r)
	}
	seqSkip := svc.seq
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "prev", "view": skipID,
	})
	if r["ok"] != true || r["status"] != "missing_file" || r["path"] != "missing.go" ||
		r["skipped"] != float64(2) || r["view"] != nil || svc.seq != seqSkip {
		t.Fatalf("all-unopenable prev mismatch: %v", r)
	}
	missingID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'gone.go:1:1: error: missing\n'`,
	})
	waitShellDone(t, svc, missingID)
	seqMissing := svc.seq
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": missingID,
	})
	if r["ok"] != true || r["status"] != "missing_file" || r["path"] != "gone.go" ||
		r["skipped"] != float64(1) || r["view"] != nil || svc.seq != seqMissing {
		t.Fatalf("missing file mismatch: %v", r)
	}

	// Escaping paths (lexical, absolute outside, symlink) are excluded at
	// parse time so navigation can never open them.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.c"), []byte("x\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "link")); err == nil {
		t.Cleanup(func() { _ = os.Remove(filepath.Join(work, "link")) })
	}
	escapeID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": fmt.Sprintf(`printf '%%s\n' '../outside.c:1:1: error: escape' '%s/secret.c:1:1: error: abs' 'link/secret.c:1:1: error: link'`,
			outside),
	})
	escapeOut := waitShellDone(t, svc, escapeID)
	if escapeOut.DiagnosticCount == 0 {
		t.Fatalf("outside diagnostics not parsed: %+v", escapeOut.Diagnostics)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": escapeID,
	})
	if r["ok"] != true || r["status"] == "no_errors" {
		t.Fatalf("outside next mismatch: %v", r)
	}

	// Bounded count for large diagnostic output.
	fGo := "package main\n"
	if err := os.WriteFile(filepath.Join(work, "f.go"), []byte(fGo), 0666); err != nil {
		t.Fatal(err)
	}
	bigID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `seq 1 200 | sed 's/^/f.go:/;s/$/:1: error: big/'`,
	})
	bigOut := waitShellDone(t, svc, bigID)
	if bigOut.DiagnosticCount != shellDiagMaxCount ||
		len(bigOut.Diagnostics) != shellDiagMaxCount || !bigOut.DiagnosticsTruncated {
		t.Fatalf("big output bounds mismatch: count=%d len=%d trunc=%v",
			bigOut.DiagnosticCount, len(bigOut.Diagnostics), bigOut.DiagnosticsTruncated)
	}
}

func TestShellErrorRoleNonOutputAndSecrets(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n\nfunc main() {\n\tx\n}\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ro, roIO := newShellTestService(t, work, "read-only")
	r := shellReq(t, ro, roIO, map[string]any{
		"op": "shell-error", "action": "next", "view": "view-0",
	})
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only shell-error not denied: %v", r)
	}

	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newShellTestService(t, work, "command")
	svc.authToken = "SECRET-TOKEN-XYZ"
	svc.restorePath = restorePath
	open := shellReq(t, svc, ioc, map[string]any{
		"id": "open", "op": "open-file", "path": "main.go",
	})
	editable, _ := open["view_id"].(string)
	if editable == "" {
		t.Fatalf("open-file missing view id: %v", open)
	}
	r = shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": editable,
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("non-output view not rejected: %v", r)
	}
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'main.go:2:3: error: leaked SECRET-TOKEN-XYZ\n'`,
	})
	out := waitShellDone(t, svc, viewID)
	if len(out.Diagnostics) != 1 {
		t.Fatalf("secret diag missing: %+v", out.Diagnostics)
	}
	if strings.Contains(out.Diagnostics[0].Message, "SECRET-TOKEN-XYZ") ||
		!strings.Contains(out.Diagnostics[0].Message, "[redacted]") {
		t.Fatalf("diagnostic leaked secret: %+v", out.Diagnostics[0])
	}
	rs := shellReq(t, svc, ioc, map[string]any{"id": "rs", "op": "restore-save"})
	if rs["ok"] != true {
		t.Fatalf("restore-save failed: %v", rs)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"SECRET-TOKEN-XYZ", "leaked", "printf", "main.go:2:3"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("restore file leaked %q: %s", forbidden, string(data))
		}
	}
	// Diagnostics are not present in the JSON response after restore/load and
	// restored output views start with no diagnostics.
	restored, rio := newShellTestService(t, work, "command")
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	restRec := shellOutputView(t, restored, viewID)
	if restRec.Output.DiagnosticCount != 0 || len(restRec.Output.Diagnostics) != 0 {
		t.Fatalf("restored output has diagnostics: %+v", restRec.Output.Diagnostics)
	}
	r = shellReq(t, restored, rio, map[string]any{
		"op": "shell-error", "action": "next", "view": viewID,
	})
	if r["ok"] != true || r["status"] != "no_errors" {
		t.Fatalf("restored shell-error mismatch: %v", r)
	}
}

func TestShellErrorResponseJSONNoToken(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	svc.authToken = "SECRET-TOKEN-XYZ"
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'main.go:1:1: error: benign\n'`,
	})
	waitShellDone(t, svc, viewID)
	r := shellReq(t, svc, ioc, map[string]any{
		"op": "shell-error", "action": "next", "view": viewID,
	})
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "SECRET-TOKEN-XYZ") {
		t.Fatalf("response leaked token: %s", raw)
	}
}
