package logic

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTrichDevTestFile(t *testing.T, root, rel, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func runTrichDevMain(args []string, env ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	if env == nil {
		env = []string{}
	}
	code := TrichDevMain(append([]string{"trich-dev"}, args...), env, nil, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestTrichDevStatusDigestAndCheck(t *testing.T) {
	root := t.TempDir()
	writeTrichDevTestFile(t, root, "LEDGER.md", `Statuses: `+"`proposed`, `ready`, `active`, `blocked`, `done`, `cut`"+`

## Milestones

| Milestone | Goal | Gate |
| --- | --- | --- |
| M0 Test milestone | ship parity | parity gate |

## M0 tasks

| ID | Status | Owner | Task | Gate / evidence |
| --- | --- | --- | --- | --- |
| M0-T1 | done | agent | finished task | gate |
| M0-T2 | ready | agent | ready task | gate |
| M0-T3 | active | alice | active task | gate |
| M0-T4 | blocked | bob | blocked task | needs input |
| M0-T5 | proposed | lead | proposed task | |
| M0-T6 | cut | lead | cut task | |
`, 0o644)
	writeTrichDevTestFile(t, root, "STATUS.md", `# Status

Updated: 2026-12-30 (test fixture)

## Current milestone

**M0 — Declared milestone**

## Decisions needed from owner

- choose the next slice

## Blocked

None
`, 0o644)
	writeTrichDevTestFile(t, root, "bench/baseline.json", `{
  "date": "2026-12-30",
  "machine": "test-host",
  "metrics": {
    "cold": { "median_ms": 180.555, "min_ms": 170, "max_ms": "200.5" },
    "warm": "40.444",
    "restore": 60,
    "rebuild": 800,
    "host_load": 7
  }
}`, 0o644)
	writeTrichDevTestFile(t, root, "scenarios/results/latest.json", `{
  "results": [
    { "name": "open-edit-save", "status": "pass" },
    { "name": "search-forward", "status": "failed", "error": "bad search" },
    { "name": "pending-case", "status": "pending" }
  ]
}`, 0o644)

	code, out, errOut := runTrichDevMain([]string{"status", "--json", "--root", root}, "HOME="+root)
	if code != 0 || errOut != "" {
		t.Fatalf("status --json code=%d stderr=%q", code, errOut)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatalf("invalid status json: %v", err)
	}
	if raw["schema"] != "trich-dev-status/v0" {
		t.Fatalf("schema=%v", raw["schema"])
	}
	counts := raw["counts"].(map[string]any)
	if counts["done"].(float64) != 1 || counts["ready"].(float64) != 1 ||
		counts["active"].(float64) != 1 || counts["blocked"].(float64) != 1 ||
		counts["proposed"].(float64) != 1 || counts["cut"].(float64) != 1 {
		t.Fatalf("counts=%v", counts)
	}
	cm := raw["currentMilestone"].(map[string]any)
	if cm["id"] != "M0" || cm["label"] != "M0 — Declared milestone" ||
		cm["gate"] != "parity gate" || cm["declaredInStatus"] != true {
		t.Fatalf("currentMilestone=%v", cm)
	}
	sc := raw["scenarios"].(map[string]any)
	if sc["passed"].(float64) != 1 || sc["failed"].(float64) != 1 || sc["other"].(float64) != 1 {
		t.Fatalf("scenarios=%v", sc)
	}
	metrics := raw["benchmarks"].(map[string]any)["metrics"].(map[string]any)
	cold := metrics["cold"].(map[string]any)
	if cold["value"].(float64) != 180.555 || cold["min"].(float64) != 170 ||
		cold["max"].(float64) != 200.5 || cold["unit"] != "ms" ||
		cold["machine"] != "test-host" || cold["date"] != "2026-12-30" {
		t.Fatalf("cold metric=%v", cold)
	}
	if metrics["rebuild"].(map[string]any)["value"].(float64) != 800 ||
		metrics["hostLoad"].(map[string]any)["value"].(float64) != 7 {
		t.Fatalf("metrics=%v", metrics)
	}
	check := raw["check"].(map[string]any)
	if check["ok"] != true {
		t.Fatalf("check=%v", check)
	}

	code, human, errOut := runTrichDevMain([]string{"status", "--root", root}, "HOME="+root)
	if code != 0 || errOut != "" {
		t.Fatalf("status human code=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"Trich — status",
		"Updated: 2026-12-30 (test fixture)",
		"Current milestone: M0 — Declared milestone",
		"  Gate: parity gate",
		"  - M0-T2 (owner: agent): ready task",
		"  - M0-T4 (owner: bob): blocked task",
		"      gate: needs input",
		"Scenarios: 1 passed, 1 failed, 1 pending/other (0 script(s) available)",
		"  FAIL search-forward: bad search [scenarios/results/latest.json]",
		"  cold: 180.56 ms (min 170, max 200.5) [bench/baseline.json] machine=test-host",
		"  rebuild/test: 800 ms [bench/baseline.json] machine=test-host",
		"  host load: 7 ms [bench/baseline.json] machine=test-host",
		"  - choose the next slice",
		"Checks: ok",
	} {
		if !strings.Contains(human, want) {
			t.Fatalf("human output missing %q:\n%s", want, human)
		}
	}
	if strings.Contains(human, "  STATUS.md notes:") {
		t.Fatalf("human output should suppress blocked None note:\n%s", human)
	}

	code, checkOut, errOut := runTrichDevMain([]string{"status", "--check", "--root", root}, "HOME="+root)
	if code != 0 || errOut != "" || !strings.Contains(checkOut, "check: ok (0 warning(s))") {
		t.Fatalf("status --check code=%d out=%q err=%q", code, checkOut, errOut)
	}
}

func TestTrichDevStatusCheckErrorsAndWarnings(t *testing.T) {
	root := t.TempDir()
	writeTrichDevTestFile(t, root, "LEDGER.md", `Statuses: `+"`done`"+`

## Milestones

| Milestone | Goal | Gate |
| --- | --- | --- |
| M0 Base | goal | gate |

## Tasks

| ID | Status | Owner | Task | Gate / evidence |
| --- | --- | --- | --- | --- |
| M0-T1 | done | agent | ok | gate |
| M0-T9/bad id | mystery | agent | bad | gate |
`, 0o644)
	code, out, errOut := runTrichDevMain([]string{"status", "--check", "--root", root})
	if code != 1 {
		t.Fatalf("malformed ledger check exit=%d out=%q err=%q", code, out, errOut)
	}
	for _, want := range []string{
		`ERROR LEDGER.md:14: malformed task ID "M0-T9/bad id"`,
		`ERROR LEDGER.md:14: task M0-T9/bad id has unknown status "mystery"`,
		"WARN STATUS.md: file not found; status digest will omit updated/decisions",
		"check: failed (2 error(s), 1 warning(s))",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("check output missing %q:\n%s", want, out)
		}
	}
	code, out, _ = runTrichDevMain([]string{"status", "--check", "--json", "--root", root})
	if code != 1 {
		t.Fatalf("malformed ledger --check --json exit=%d", code)
	}
	var digest map[string]any
	if err := json.Unmarshal([]byte(out), &digest); err != nil {
		t.Fatalf("invalid check json: %v", err)
	}
	if digest["check"].(map[string]any)["ok"] != false {
		t.Fatalf("check.ok should be false: %s", out)
	}
}

func TestTrichDevCLIArgsHelpAndErrors(t *testing.T) {
	code, out, errOut := runTrichDevMain([]string{"--help"})
	if code != 0 || errOut != "" || !strings.Contains(out, "Usage: trich-dev status [options]") ||
		!strings.Contains(out, "--stale-after SEC") || !strings.Contains(out, "--hide-stale") {
		t.Fatalf("--help code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.HasSuffix(out, "\n") || strings.HasSuffix(out, "\n\n") {
		t.Fatalf("--help trailing newline mismatch: %q", out)
	}
	cases := []struct {
		args    []string
		wantErr string
	}{
		{[]string{"watch", "--stale-after", "nope"}, "--stale-after must be a non-negative number"},
		{[]string{"watch", "--stale-after", "-1"}, "--stale-after must be a non-negative number"},
		{[]string{"--root"}, "--root requires a directory"},
		{[]string{"--limit", "0"}, "--limit must be a positive number"},
		{[]string{"--chars=abc"}, "--chars must be a positive number"},
		{[]string{"--session"}, "--session requires a value"},
		{[]string{"--bogus"}, "unknown argument: --bogus"},
		{[]string{"bogus"}, "unknown command: bogus"},
	}
	for _, tc := range cases {
		code, out, errOut := runTrichDevMain(tc.args)
		if code != 2 || out != "" || !strings.Contains(errOut, tc.wantErr) ||
			!strings.Contains(errOut, "Usage: trich-dev status [options]") {
			t.Fatalf("args=%v code=%d out=%q err=%q want %q", tc.args, code, out, errOut, tc.wantErr)
		}
	}
	// --help wins over command validation, but parse errors still win over --help.
	code, out, errOut = runTrichDevMain([]string{"bogus", "--help"})
	if code != 0 || !strings.Contains(out, "Usage: trich-dev status") || errOut != "" {
		t.Fatalf("bogus --help code=%d out=%q err=%q", code, out, errOut)
	}
	code, _, errOut = runTrichDevMain([]string{"--help", "--bogus"})
	if code != 2 || !strings.Contains(errOut, "unknown argument: --bogus") {
		t.Fatalf("--help --bogus code=%d err=%q", code, errOut)
	}
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	code, _, errOut = runTrichDevMain([]string{"status", "--root", missing})
	if code != 2 || !strings.Contains(errOut, "trich root not found: "+missing) {
		t.Fatalf("missing root code=%d err=%q", code, errOut)
	}
	code, _, errOut = runTrichDevMain([]string{"watch", "--db", filepath.Join(missing, "opencode.db")})
	if code != 2 || !strings.Contains(errOut, "trich-dev: watch: opencode DB not found: ") {
		t.Fatalf("missing db code=%d err=%q", code, errOut)
	}
}

func TestTrichDevEnvRootAndDBDefaults(t *testing.T) {
	root := t.TempDir()
	writeTrichDevTestFile(t, root, "LEDGER.md", "Statuses: `done`\n", 0o644)
	writeTrichDevTestFile(t, root, "STATUS.md", "# Status\nUpdated: env-test\n", 0o644)
	code, out, errOut := runTrichDevMain([]string{"status", "--json"}, "TRICH_NEXT_ROOT="+root)
	if code != 0 || errOut != "" || !strings.Contains(out, `"root": "`+root+`"`) ||
		!strings.Contains(out, `"updated": "env-test"`) {
		t.Fatalf("env root code=%d out=%q err=%q", code, out, errOut)
	}
	// TRICH_OPENCODE_DB empty means unset; a missing default path errors.
	code, _, errOut = runTrichDevMain([]string{"watch", "--any-dir"},
		"TRICH_NEXT_ROOT="+root, "XDG_DATA_HOME="+root, "TRICH_OPENCODE_DB=")
	if code != 2 || !strings.Contains(errOut, filepath.Join(root, "opencode", "opencode.db")) {
		t.Fatalf("default db missing code=%d err=%q", code, errOut)
	}
}

func TestTrichDevJSONParseErrorParity(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{`{bad`, `Expected property name or '}' in JSON at position 1 (line 1 column 2)`},
		{`{"a":1,}`, `Expected double-quoted property name in JSON at position 7 (line 1 column 8)`},
		{`{"a"}`, `Expected ':' after property name in JSON at position 4 (line 1 column 5)`},
		{`{"a":1`, `Expected ',' or '}' after property value in JSON at position 6 (line 1 column 7)`},
		{`[1 2]`, `Expected ',' or ']' after array element in JSON at position 3 (line 1 column 4)`},
		{`[1,]`, `Unexpected token ']', "[1,]" is not valid JSON`},
		{`foo`, `Unexpected token 'o', "foo" is not valid JSON`},
		{`tru`, `Unexpected end of JSON input`},
		{`"abc`, `Unterminated string in JSON at position 4 (line 1 column 5)`},
		{`1e+`, `Exponent part is missing a number in JSON at position 3 (line 1 column 4)`},
		{`01`, `Unexpected number in JSON at position 1 (line 1 column 2)`},
		{`{"a": 1} trailing`, `Unexpected non-whitespace character after JSON at position 9 (line 1 column 10)`},
		{"\uFEFF{}", "Unexpected token '\uFEFF', \"\uFEFF{}\" is not valid JSON"},
		{`undefined`, `"undefined" is not valid JSON`},
		{" undefined", `Unexpected token 'u', " undefined" is not valid JSON`},
	}
	for _, tc := range cases {
		_, err := parseJSONValue(tc.input)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("input=%q err=%v want=%q", tc.input, err, tc.want)
		}
	}
	// Valid unicode, escapes, duplicate keys, numbers, and ordering.
	v, err := parseJSONValue(`{"b":2,"a":1,"b":3}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.obj) != 2 || v.obj[0].Key != "b" || v.obj[0].Val.num != 3 || v.obj[1].Key != "a" {
		t.Fatalf("duplicate key/order mismatch: %+v", v.obj)
	}
	v, err = parseJSONValue(`"\uD83D\uDE00"`)
	if err != nil || v.str != "😀" {
		t.Fatalf("unicode escape mismatch err=%v str=%q", err, v.str)
	}
}
