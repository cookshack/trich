package trichcontract

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	// logic-go/internal/trichcontract/<file> -> repository root
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

const validState = `(state
  (version 0)
  (buffer "a.txt" (id 1) (mode "ed") (modified 0) (text ""))
)
`

const validFrame = `(frame
  (version 0)
  (frame-id 0)
  (size 1 1)
  (cursor 0 0)
  (scroll 0 0)
  (style 0 "default" "default" "default" "-")
  (layout pane 0 (rect 0 0 1 1))
  (row 0 " " "0")
)
`

const validTrace = `(trace
  (version 0)
  (scenario "x")
  (step (seq 1) (input key "C-e") (command "line end") (effect "move"))
)
`

func TestCheckMinimalFixturesAndErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	state := filepath.Join(dir, "a.state")
	frame := filepath.Join(dir, "a.frame")
	trace := filepath.Join(dir, "a.trace")
	writeFile(t, state, validState)
	writeFile(t, frame, validFrame)
	writeFile(t, trace, validTrace)

	res := Check([]string{state, frame, trace})
	if res.ExitCode != 0 {
		t.Fatalf("valid check exit=%d stderr=%s", res.ExitCode, res.Stderr())
	}
	want := "ok " + state + " (state)\nok " + frame + " (frame)\nok " + trace + " (trace)\n"
	if res.Stdout() != want || res.Stderr() != "" {
		t.Fatalf("stdout=%q stderr=%q want=%q", res.Stdout(), res.Stderr(), want)
	}

	// Non-canonical whitespace fails E_FMT_NOT_CANONICAL.
	noncanon := filepath.Join(dir, "noncanon.state")
	writeFile(t, noncanon, strings.ReplaceAll(validState, "\n  ", " "))
	res = Check([]string{noncanon})
	if res.ExitCode != 1 {
		t.Fatalf("noncanonical exit=%d out=%q err=%q", res.ExitCode, res.Stdout(), res.Stderr())
	}
	if !strings.Contains(res.Stderr(), "error[E_FMT_NOT_CANONICAL]: file is not canonically formatted; run fmt --write ") {
		t.Fatalf("noncanonical stderr=%q", res.Stderr())
	}

	// Malformed schema fails with structured error.
	badState := filepath.Join(dir, "bad.state")
	writeFile(t, badState, "(state\n  (version 9)\n)\n")
	res = Check([]string{badState})
	if res.ExitCode != 1 {
		t.Fatalf("bad state exit=%d out=%q err=%q", res.ExitCode, res.Stdout(), res.Stderr())
	}
	if !strings.Contains(res.Stderr(), "error[E_VERSION]: unsupported state version 9; supported: 0") ||
		!strings.Contains(res.Stderr(), "error[E_STATE_EMPTY]: state snapshot has no records") {
		t.Fatalf("bad state stderr=%q", res.Stderr())
	}

	// Unknown format and usage errors.
	res = Check([]string{"--format", "nope", state})
	if res.ExitCode != 1 || !strings.Contains(res.Stderr(), "error[E_CLI_USAGE]: unknown --format \"nope\"; expected one of scenario, state, frame, trace") {
		t.Fatalf("unknown format exit=%d err=%q", res.ExitCode, res.Stderr())
	}
	res = Check(nil)
	if res.ExitCode != 2 || !strings.HasPrefix(res.Stderr(), "error[E_CLI_USAGE]: check needs at least one path\nusage: trich-contract.mjs <command>") {
		t.Fatalf("usage exit=%d err=%q", res.ExitCode, res.Stderr())
	}
	unknownExt := filepath.Join(dir, "foo.txt")
	writeFile(t, unknownExt, validState)
	res = Check([]string{unknownExt})
	if res.ExitCode != 1 || !strings.Contains(res.Stderr(), "error[E_FORMAT_UNKNOWN]: cannot infer format from extension; use --format scenario|state|frame|trace") {
		t.Fatalf("unknown ext exit=%d err=%q", res.ExitCode, res.Stderr())
	}
	res = Check([]string{"--format", "state", unknownExt})
	if res.ExitCode != 0 {
		t.Fatalf("format override exit=%d err=%q", res.ExitCode, res.Stderr())
	}
	res = Check([]string{filepath.Join(dir, "missing.state")})
	if res.ExitCode != 1 || !strings.Contains(res.Stderr(), "error[E_IO]: ENOENT: no such file or directory, stat '") {
		t.Fatalf("missing exit=%d err=%q", res.ExitCode, res.Stderr())
	}
}

func runOracle(t *testing.T, root string, args []string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("node", append([]string{filepath.Join(root, "contracts", "trich-contract.mjs")}, args...)...)
	cmd.Dir = root
	var out, errOut strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			t.Skipf("node oracle unavailable: %v", err)
		}
	}
	return out.String(), errOut.String(), code
}

func TestCheckParityWithNodeOracle(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available for oracle parity")
	}
	root := repoRoot(t)
	args := []string{
		"check",
		filepath.Join(root, "scenarios", "open-edit-save.scn"),
		filepath.Join(root, "scenarios", "examples"),
	}
	wantOut, wantErr, wantCode := runOracle(t, root, args)
	res := Check(args[1:])
	if res.ExitCode != wantCode || res.Stdout() != wantOut || res.Stderr() != wantErr {
		t.Fatalf("valid examples parity mismatch\ncode: go=%d node=%d\ngostdout=%q\nnodestdout=%q\ngoerr=%q\nnodeerr=%q",
			res.ExitCode, wantCode, res.Stdout(), wantOut, res.Stderr(), wantErr)
	}

	// Malformed fixtures (syntax + schema) parity.
	args = []string{
		"check",
		filepath.Join(root, "scenarios", "malformed", "bad.scn"),
		filepath.Join(root, "scenarios", "malformed", "bad-syntax.state"),
	}
	wantOut, wantErr, wantCode = runOracle(t, root, args)
	res = Check(args[1:])
	if res.ExitCode != wantCode || res.Stdout() != wantOut {
		t.Fatalf("malformed parity mismatch code go=%d node=%d stdout go=%q node=%q", res.ExitCode, wantCode, res.Stdout(), wantOut)
	}
	if res.ExitCode != 1 || !strings.Contains(res.Stderr(), "error[E_PARSE_UNEXPECTED_EOF]") ||
		!strings.Contains(res.Stderr(), "error[E_VERSION]") {
		t.Fatalf("malformed Go stderr=%q node stderr=%q", res.Stderr(), wantErr)
	}
	// Usage and CLI errors parity.
	args = []string{"check"}
	wantOut, wantErr, wantCode = runOracle(t, root, args)
	res = Check(args[1:])
	if res.ExitCode != wantCode || res.Stdout() != wantOut || res.Stderr() != wantErr {
		t.Fatalf("usage parity mismatch code go=%d node=%d\ngo=%q\nnode=%q", res.ExitCode, wantCode, res.Stderr(), wantErr)
	}

	// JSON.parse messages are Node-version-specific; everything else should be
	// line-for-line identical.
	stripJSONMessage := func(s string) string {
		parts := strings.Split(s, "\n")
		for i, line := range parts {
			if idx := strings.Index(line, "lsp payload is not valid JSON: "); idx >= 0 {
				parts[i] = line[:idx] + "lsp payload is not valid JSON: <message>"
			}
		}
		return strings.Join(parts, "\n")
	}
	if stripJSONMessage(res.Stderr()) != stripJSONMessage(wantErr) {
		t.Fatalf("malformed stderr mismatch\ngo=%q\nnode=%q", stripJSONMessage(res.Stderr()), stripJSONMessage(wantErr))
	}
}

func TestCheckParityGeneratedFixtures(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available for oracle parity")
	}
	root := repoRoot(t)
	dir := t.TempDir()
	files := map[string]string{
		"ok.state":       validState,
		"ok.frame":       validFrame,
		"ok.trace":       validTrace,
		"night.state":    "(state (version 0) (buffer \"a.txt\" (id 1) (mode \"ed\") (modified 0) (text \"a\")))\n",
		"night.frame":    "(frame (version 0) (frame-id 0) (size 1 1) (cursor 0 0) (scroll 0 0) (style 0 \"d\" \"d\" \"d\" \"-\") (layout pane 0 (rect 0 0 1 1)) (row 0 \" \" \"0\"))\n",
		"night.trace":    "(trace (version 0) (scenario \"x\") (step (seq 1) (input key \"C-e\") (command \"c\") (effect \"e\")))\n",
		"no.state":       "(state (version 0))\n",
		"no.frame":       "(frame\n  (version 0)\n  (frame-id 0)\n)\n",
		"no.trace":       "(trace\n  (version 0)\n  (scenario \"x\")\n)\n",
		"bad1.state":     "(state\n  (version 0)\n  (buffer \"a.txt\" (id 1) (mode \"ed\") (modified 2) (text 5))\n  (tab (id 1) (active 1))\n  (tab (id 2) (active 1))\n  (pane (id 1) (tab 9) (buffer \"missing\") (active 0) (point 0) (mark nil) (scroll 0) (rect 0 0 1 1))\n)\n",
		"bad1.frame":     "(frame\n  (version 0)\n  (frame-id 0)\n  (size 2 1)\n  (cursor 5 0)\n  (scroll 0 0)\n  (style 2 \"b\" \"x\" \"y\" \"bogus\")\n  (style 0 \"default\" \"default\" \"default\" \"-\")\n  (layout pane 1 (rect 0 0 3 1))\n  (widget 2 \"w\" (rect 0 0 1 1))\n  (hit 1 (rect 0 0 2 1) 9 \"act\" \"t\")\n  (row 0 \"x\" \"2\")\n)\n",
		"bad1.trace":     "(trace\n  (version 0)\n  (scenario \"Bad Name\")\n  (step (seq 2) (input jump \"x\") (command \"\") (diff \"a b\" 1 1))\n  (step (seq 1) (input key \"C-e\") (command \"x\") (effect \"\" 1.5))\n)\n",
		"bad2.state":     "(state\n  (version 0)\n  (buffer \"a.txt\" (id 1) (mode \"ed\") (modified 0) (text \"$HOME/x\"))\n  (option \"api_key\" \"hunter2\")\n  (option \"api_key\" \"REDACTED\")\n)\n",
		"bad2.frame":     "(frame\n  (version 0)\n  (frame-id 0)\n  (size 1 1)\n  (cursor 0 0)\n  (scroll 0 0)\n  (style 0 \"default\" \"default\" \"default\" \"-\")\n  (layout pane 0 (rect 0 0 1 1))\n  (row 0 \" \" \"0\")\n  (row 1 \" \" \"0\")\n  (row 0 \" \" \"1\")\n)\n",
		"bad2.trace":     "(trace\n  (version 0)\n  (scenario \"x\")\n  (step (seq 1) (input open \"/abs\" \"extra\") (command \"c\") (effect \"e\") (diff \"k\" \"ghp_abcdefghijklmnop\" \"ghp_abcdefghijklmnop\"))\n)\n",
		"parse.state":    "(state\n  (version 0)\n  (buffer \"unterminated))\n",
		"toplevel.state": "(state (version 0)) (state (version 0))\n",
	}
	names := make([]string, 0, len(files))
	for name, body := range files {
		path := filepath.Join(dir, name)
		writeFile(t, path, body)
		names = append(names, path)
	}
	sort.Strings(names)
	args := append([]string{"check"}, names...)
	wantOut, wantErr, wantCode := runOracle(t, root, args)
	res := Check(args[1:])
	if res.ExitCode != wantCode || res.Stdout() != wantOut || res.Stderr() != wantErr {
		t.Fatalf("generated parity mismatch\ncode go=%d node=%d\ngostdout=%q\nnodestdout=%q\ngoerr:\n%s\nnodeerr:\n%s",
			res.ExitCode, wantCode, res.Stdout(), wantOut, res.Stderr(), wantErr)
	}
}

func TestCheckParityEdgeCases(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available for oracle parity")
	}
	root := repoRoot(t)
	dir := t.TempDir()
	cases := map[string]string{
		"state-version.state":         "(state\n  (version 1)\n  (option \"a\" \"b\")\n)\n",
		"state-version-missing.state": "(state\n  (option \"a\" \"b\")\n)\n",
		"state-version-bad.state":     "(state\n  (version x)\n  (option \"a\" \"b\")\n)\n",
		"state-version-extra.state":   "(state\n  (version 0 1)\n  (option \"a\" \"b\")\n)\n",
		"state-dup-version.state":     "(state\n  (version 0)\n  (version 0)\n  (option \"a\" \"b\")\n)\n",
		"state-unknown.state":         "(state\n  (version 0)\n  (mystery 1)\n  (option \"a\" \"b\")\n)\n",
		"state-order.state":           "(state\n  (version 0)\n  (option \"a\" \"b\")\n  (tab (id 1) (active 0))\n)\n",
		"state-buf-schema.state":      "(state\n  (version 0)\n  (buffer \"a\" (id 1) (mode \"ed\") (modified 0))\n  (buffer \"\" (id 2) (mode \"ed\") (modified 0) (text \"\"))\n)\n",
		"state-buf-order.state":       "(state\n  (version 0)\n  (buffer \"b\" (id 1) (mode \"ed\") (modified 0) (text \"\"))\n  (buffer \"a\" (id 1) (mode \"\" ) (modified 0) (text 3))\n)\n",
		"state-tab.state":             "(state\n  (version 0)\n  (tab (id 1) (active 0))\n  (tab (id 1) (active 1))\n  (tab (id 0) (active 2))\n  (tab (id x) (active 1))\n)\n",
		"state-pane.state":            "(state\n  (version 0)\n  (buffer \"a.txt\" (id 1) (mode \"ed\") (modified 0) (text \"\"))\n  (tab (id 1) (active 0))\n  (pane (id 1) (tab 1) (buffer \"a.txt\") (active 1) (point -1) (mark -2) (scroll x) (rect 0 0 1))\n  (pane (id 1) (tab 7) (buffer \"none\") (active 1) (point 0) (mark nil) (scroll 0) (rect 9 0 1 1))\n  (pane (id 0) (tab 1) (buffer 5) (active 0) (point 0) (mark nil) (scroll 0) (rect x 0 1 1))\n)\n",
		"state-prompt.state":          "(state\n  (version 0)\n  (prompt (id 1) (kind \"bogus\") (text 5) (active 1))\n  (prompt (id 1) (kind \"ask\") (text \"ok\") (active 1))\n  (prompt (id 0) (kind 5) (text \"t\") (active 2))\n)\n",
		"state-option.state":          "(state\n  (version 0)\n  (option \"b\" \"1\")\n  (option \"a\" \"2\")\n  (option \"a\" \"3\")\n  (option \"bad key\" \"v\")\n  (option 5 \"v\")\n  (option \"k\" 5)\n  (option \"k\")\n)\n",
		"state-redact.state":          "(state\n  (version 0)\n  (buffer \"a\" (id 1) (mode \"ed\") (modified 0) (text \"/home/me/secret ghp_abcdefghijklmnop xoxb-1234567890\"))\n  (option \"token\" \"abc\")\n  (option \"password\" \"REDACTED\")\n)\n",
		"frame-version.frame":         "(frame\n  (version 2)\n  (frame-id 0)\n  (size 1 1)\n  (cursor 0 0)\n  (scroll 0 0)\n  (style 0 \"d\" \"d\" \"d\" \"-\")\n  (layout pane 0 (rect 0 0 1 1))\n  (row 0 \" \" \"0\")\n)\n",
		"frame-order.frame":           "(frame\n  (version 0)\n  (size 1 1)\n  (frame-id 0)\n  (frame-id 1)\n  (cursor 0 0)\n  (scroll 0 0)\n  (mystery 1)\n  (style 1 \"a\" \"a\" \"a\" \"-\")\n  (style 1 \"b\" \"b\" \"b\" \"bold,italic\")\n  (style 0 \"\" \"\" \"\" \"\")\n  (style ! \"d\" \"d\" \"d\" \"-\")\n  (style 2 \"d\" \"d\" \"d\" \"-\")\n)\n",
		"frame-layout.frame":          "(frame\n  (version 0)\n  (frame-id 0)\n  (size 2 2)\n  (cursor 0 0)\n  (scroll 0 0)\n  (style 0 \"d\" \"d\" \"d\" \"-\")\n  (layout bogus 0 (rect 0 0 1 1))\n  (layout pane 1 (rect 1 1 2 1))\n  (layout pane 1 (rect 0 0 1 1))\n  (layout pane x (rect 0 0 1 1))\n)\n",
		"frame-widget-hit.frame":      "(frame\n  (version 0)\n  (frame-id 0)\n  (size 2 2)\n  (cursor 0 0)\n  (scroll 0 0)\n  (style 0 \"d\" \"d\" \"d\" \"-\")\n  (layout pane 0 (rect 0 0 1 1))\n  (widget 1 \"\" (rect 0 0 1 1))\n  (widget 1 \"w\" (rect 0 0 1 1))\n  (widget 0 \"w\" (rect 0 0 0 0))\n  (widget x \"w\" (rect 0 0 1 1))\n  (hit 1 (rect 0 0 2 1) 1 \"act\" \"t\")\n  (hit 1 (rect 0 0 1 1) 9 \"\" 5)\n  (hit 0 (rect 0 0 1 1) x \"a\" \"b\")\n)\n",
		"frame-row.frame":             "(frame\n  (version 0)\n  (frame-id 0)\n  (size 2 2)\n  (cursor 0 0)\n  (scroll 0 0)\n  (style 0 \"d\" \"d\" \"d\" \"-\")\n  (layout pane 0 (rect 0 0 1 1))\n  (row 0 \"abc\" \"0\")\n  (row 0 \"ab\" \"01\")\n  (row x \"ab\" \"00\")\n  (row 3 \"ab\" \"-\")\n)\n",
		"frame-empty.frame":           "(frame\n  (version 0)\n  (cursor 0 0)\n)\n",
		"trace-version.trace":         "(trace\n  (version 3)\n  (scenario \"x\")\n  (step (seq 1) (input key \"C-e\") (command \"c\") (effect \"e\"))\n)\n",
		"trace-order.trace":           "(trace\n  (version 0)\n  (scenario \"x\")\n  (version 0)\n  (scenario \"y\")\n  (step (seq 1) (input key \"C-e\") (command \"c\") (effect \"e\"))\n)\n",
		"trace-steps.trace":           "(trace\n  (version 0)\n  (scenario \"bad name\")\n  (mystery 1)\n  (step (seq 1))\n  (step (seq 2) (input key \"C-e\") (command \"c\") (effect \"e\"))\n  (step (seq 1) (input key \"C-e\") (command \"c\") (effect \"e\"))\n)\n",
		"trace-step-fields.trace":     "(trace\n  (version 0)\n  (scenario \"x\")\n  (step (seq 1) (input key \"C-e\") (command \"c\"))\n  (step (seq 4) (input key \"C-x  C-s\") (command 5) (effect \"e\") (diff \"k\" 1 1))\n  (step (seq x) (input jump) (command \"\") (effect \"e\") (bad 1))\n  (step (seq 1) (input key \"C-e\") (command \"c\") (effect \"e\" 1.5 \"ok\" bad_atom))\n  (step (seq 2) (input key \"C-e\") (command \"c\") (diff \"\" 1 2) (diff \"k\" 1 2) (effect \"too late\"))\n)\n",
		"trace-inputs.trace":          "(trace\n  (version 0)\n  (scenario \"x\")\n  (step (seq 1) (input key \"\") (command \"c\") (effect \"e\"))\n  (step (seq 2) (input command \"\") (command \"c\") (effect \"e\"))\n  (step (seq 3) (input command \"c\" \"a\" (bad)) (command \"c\") (effect \"e\"))\n  (step (seq 4) (input type 5) (command \"c\") (effect \"e\"))\n  (step (seq 5) (input open \"../x\") (command \"c\") (effect \"e\"))\n  (step (seq 6) (input save 5) (command \"c\") (effect \"e\"))\n  (step (seq 7) (input resize 0 1) (command \"c\") (effect \"e\"))\n  (step (seq 8) (input inject shell \"\" \"out\") (command \"c\") (effect \"e\"))\n  (step (seq 9) (input inject shell \"id\" \"out\" \"extra\") (command \"c\") (effect \"e\"))\n  (step (seq 10) (input inject lsp \"id\" \"method\" \"{\\\"a\\\":1}\") (command \"c\") (effect \"e\"))\n  (step (seq 11) (input inject lsp \"\" \"\" \"not json\") (command \"c\") (effect \"e\"))\n  (step (seq 12) (input inject bogus \"x\") (command \"c\") (effect \"e\"))\n  (step (seq 13) (input bogus \"x\") (command \"c\") (effect \"e\"))\n  (step (seq 14) (input) (command \"c\") (effect \"e\"))\n)\n",
		"parse-string.state":          "(state\n  (version 0)\n  (buffer \"a\nb\" (id 1) (mode \"ed\") (modified 0) (text \"\"))\n)\n",
		"parse-escape.state":          "(state\n  (version 0)\n  (buffer \"a\" (id 1) (mode \"ed\") (modified 0) (text \"\\q\"))\n)\n",
		"parse-u.state":               "(state\n  (version 0)\n  (buffer \"a\" (id 1) (mode \"ed\") (modified 0) (text \"\\u12x4\"))\n)\n",
		"parse-close.state":           "(state\n  (version 0)\n)\n)\n",
		"parse-char.state":            "(state\n  (version 0)\n  (buffer \"a\" '\n)\n",
		"root-atom.state":             "x\n",
		"empty.state":                 "  ; comment\n",
		"scenario-many.scn":           "(scenario \"bad name\"\n  (description \"d\")\n  (version 0)\n  (env \"bad-key\" \"value\")\n  (env \"API_KEY\" \"secret\")\n  (fixture file \"../x\" \"body\")\n  (fixture file \"a\" \"1\")\n  (fixture file \"a\" \"2\")\n  (fixture kind \"b\" \"c\")\n  (events (key \"\") (key \"C-e\" \"x\") (command) (command \"\" (bad)) (type 5) (open \"../y\") (save 5) (save \"a\" \"b\") (resize 0 0) (inject shell \"\" \"o\") (inject lsp \"id\" \"m\" \"{bad}\") (inject bogus \"x\") (unknown 1))\n  (expect (buffer \"a\" (exists)) (buffer \"\" (contains 5)) (file \"/x\" (exists 1)) (file \"a\" (matches \"x\")) (nope 1))\n  (expect)\n)\n",
	}
	names := make([]string, 0, len(cases))
	for name, body := range cases {
		path := filepath.Join(dir, name)
		writeFile(t, path, body)
		names = append(names, path)
	}
	sort.Strings(names)
	args := append([]string{"check"}, names...)
	wantOut, wantErr, wantCode := runOracle(t, root, args)
	res := Check(args[1:])
	normalizeJSONMessage := func(s string) string {
		const marker = "lsp payload is not valid JSON: "
		lines := strings.Split(s, "\n")
		for i, line := range lines {
			if idx := strings.Index(line, marker); idx >= 0 {
				lines[i] = line[:idx+len(marker)] + "<message>"
			}
		}
		return strings.Join(lines, "\n")
	}
	if res.ExitCode != wantCode || res.Stdout() != wantOut || normalizeJSONMessage(res.Stderr()) != normalizeJSONMessage(wantErr) {
		t.Fatalf("edge parity mismatch\ncode go=%d node=%d\ngostdout=%q\nnodestdout=%q\ngoerr:\n%s\nnodeerr:\n%s",
			res.ExitCode, wantCode, res.Stdout(), wantOut, res.Stderr(), wantErr)
	}
}

func TestFormatParityWithNodeOracle(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available for oracle parity")
	}
	root := repoRoot(t)
	dir := t.TempDir()
	// Valid documents with comments/whitespace/Unicode/escapes; fmt validates
	// first and then prints canonical bytes.
	docs := map[string]string{
		"wrap.state": `; comment
(state   (version 0)
  (buffer "a.txt" (id 1) (mode "ed") (modified 0) (text "alpha\nbeta\t\"quoted\" \\ slash \u0001"))
  (buffer "界 😀" (id 2) (mode "ed") (modified 1) (text "é"))
  (tab (id 1) (active 1))
  (pane (id 1) (tab 1) (buffer "a.txt") (active 1) (point 0) (mark nil) (scroll 0) (rect 0 0 80 23))
  (prompt (id 1) (kind "minibuffer") (text "") (active 0))
  (option "mode-line" "1")
  (option "tab-width" "4")
)
`,
		"wrap.frame": `(frame
  (version 0)
  (frame-id 0)
  (size 2 1)
  (cursor 0 0)
  (scroll 0 0)
  (style 0 "default" "default" "default" "-")
  (layout pane 0 (rect 0 0 2 1))
  (widget 1 "buffer:😀" (rect 0 0 2 1))
  (hit 1 (rect 0 0 2 1) 1 "place-cursor" "a.txt")
  (row 0 "😀 " "00")
)
`,
		"wrap.trace": `; trace
(trace
  (version 0)
  (scenario "x")
  (step
    (seq 1)
    (input key "C-x C-s")
    (command "save")
    (effect "save" "a.txt" "a.txt")
    (diff "file.a.txt.text" nil "a\nb\n")
  )
)
`,
		"wrap.scn": `(scenario "x"
  (version 0)
  (description "a long description that might wrap or not because it has no nested lists")
  (env "TERM" "dumb")
  (fixture file "a.txt" "line\n")
  (events
    (open "a.txt")
    (type "hi")
    (command "line end")
  )
  (expect
    (buffer "a.txt" (contains "hi"))
    (file "a.txt" (exists))
  )
)
`,
	}
	for name, body := range docs {
		path := filepath.Join(dir, name)
		writeFile(t, path, body)
		cmd := exec.Command("node", filepath.Join(root, "contracts", "trich-contract.mjs"), "fmt", path)
		cmd.Dir = root
		want, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("oracle fmt %s failed: %v\n%s", name, err, want)
		}
		forms, perr := ParseSexpr(body)
		if perr != nil {
			t.Fatalf("Go parse %s: %v", name, perr)
		}
		if len(forms) != 1 {
			t.Fatalf("Go forms %s = %d", name, len(forms))
		}
		got := FormatSexpr(forms[0])
		if got != string(want) {
			t.Fatalf("format parity %s mismatch\ngo=%q\nnode=%q", name, got, string(want))
		}
		formattedPath := filepath.Join(dir, "formatted-"+name)
		writeFile(t, formattedPath, string(want))
		result := Check([]string{formattedPath})
		if result.ExitCode != 0 {
			t.Fatalf("Go check formatted %s failed: %d %s", name, result.ExitCode, result.Stderr())
		}
	}
}
