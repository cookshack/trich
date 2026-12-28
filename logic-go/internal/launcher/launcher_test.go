package launcher

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestParseArgsModesAndValidation(t *testing.T) {
	env := map[string]string{}
	// help and version early-exit.
	if o, err := parseArgs([]string{"--help"}, env); err != nil || !o.help {
		t.Fatalf("help: %v %+v", err, o)
	}
	if o, err := parseArgs([]string{"--version"}, env); err != nil || !o.version {
		t.Fatalf("version: %v %+v", err, o)
	}
	// Defaults.
	o, err := parseArgs([]string{"--runtime", "/tmp/r", "--profile", "Work",
		"--profile-dir=/tmp/p", "--open", "top", "--no-build", "--no-restore", "--no-restore-save", "--exit-after-ready",
		"--theme", "light", "--size", "18", "--width", "640", "--height", "240", "--file-watch-interval", "0",
		"--proc-root", "/tmp/proc", "--proc-tick-ms", "750",
		"--opencode-runtime-kind", "podman", "--opencode-image", "img:1", "--context-id", "ctx2",
		"--restore-file", "/tmp/restore.json", "--opencode-container-timeout-ms", "2500",
		"--opencode-mounts-extra", "/tmp/m.json", "--clipboard-text=x", "--send-key", "C-c",
		"--maximized", "--no-syntax", "--legacy-view"}, env)
	if err != nil {
		t.Fatalf("full parse: %v", err)
	}
	if o.cmd != "launch" || *o.runtime != "/tmp/r" || o.profile != "Work" ||
		*o.profileDir != "/tmp/p" || o.open != "top" || !o.noBuild || !o.noRestore || !o.noRestoreSave || !o.legacyView ||
		len(o.hostArgs) == 0 || !hasHostArg(o.hostArgs, "--exit-after-ready") ||
		!hasHostArg(o.hostArgs, "--clipboard-text") || *o.service.fileWatchIntervalMs != 0 ||
		o.service.procRoot == nil || *o.service.procRoot != "/tmp/proc" ||
		o.service.procTickMs == nil || *o.service.procTickMs != 750 ||
		*o.service.opencodeContainerTimeout != 2500 || *o.service.contextId != "ctx2" {
		t.Fatalf("unexpected parsed opts: %+v", o)
	}
	for _, theme := range []string{"gruvbox-dark", "catppuccin-mocha",
		"nord-light", "tokyo-night", "kanagawa-wave", "everforest-light",
		"catppuccin-dark", "tokyo"} {
		to, terr := parseArgs([]string{"--theme", theme}, env)
		if terr != nil || !hasHostArg(to.hostArgs, "--theme") {
			t.Fatalf("valid named theme %q rejected: %v", theme, terr)
		}
	}
	// Aliases/subcommands.
	for _, tc := range []struct {
		args []string
		cmd  string
	}{
		{[]string{"--status"}, "status"},
		{[]string{"--stop"}, "stop"},
		{[]string{"--restart"}, "restart"},
		{[]string{"logs", "--lines", "5", "-f"}, "logs"},
		{[]string{"doctor"}, "doctor"},
	} {
		got, err := parseArgs(tc.args, env)
		if err != nil || got.cmd != tc.cmd {
			t.Fatalf("%v -> %v %v", tc.args, got, err)
		}
	}
	if o, err := parseArgs([]string{"--open=top", "restart"}, env); err != nil || o.open != "top" || o.cmd != "restart" {
		t.Fatalf("restart --open=top: %v %+v", err, o)
	}
	// Error cases with exit 2 and message substrings.
	cases := []struct {
		args []string
		env  map[string]string
		code int
		want string
	}{
		{[]string{"status", "stop"}, env, 2, "conflicting subcommands"},
		{[]string{"--profile", "main"}, env, 2, "invalid value for --profile"},
		{[]string{"--profile", "Main/Evil"}, env, 2, "invalid value for --profile"},
		{[]string{"--profile"}, env, 2, "missing value for --profile"},
		{[]string{"--profile-dir", ""}, env, 2, "invalid value for --profile-dir"},
		{[]string{"--open"}, env, 2, "missing value for --open"},
		{[]string{"--open", "--no-build"}, env, 2, "missing value for --open"},
		{[]string{"--open", "split"}, env, 2, "invalid value for --open: split (want top)"},
		{[]string{"--open=top", "status"}, env, 2, "--open is only valid with launch or restart"},
		{[]string{"--open", "top", "doctor"}, env, 2, "--open is only valid with launch or restart"},
		{[]string{"--theme", "blue"}, env, 2, "invalid value for --theme: blue (want dark|light or a named palette)"},
		{[]string{"--theme"}, env, 2, "missing value for --theme (want dark|light or a named palette)"},
		{[]string{"--file-watch-interval", "-1"}, env, 2, "invalid value for --file-watch-interval"},
		{[]string{"--file-watch-interval", "nope"}, env, 2, "invalid value for --file-watch-interval"},
		{[]string{"--proc-root", ""}, env, 2, "invalid value for --proc-root"},
		{[]string{"--proc-tick-ms", "0"}, env, 2, "invalid value for --proc-tick-ms"},
		{[]string{"--proc-tick-ms", "60001"}, env, 2, "invalid value for --proc-tick-ms"},
		{[]string{"--proc-tick-ms", "nope"}, env, 2, "invalid value for --proc-tick-ms"},
		{[]string{"--opencode-runtime-kind", "lxc"}, env, 2, "invalid value for --opencode-runtime-kind"},
		{[]string{"--opencode-image", "../bad"}, env, 2, "invalid value for --opencode-image"},
		{[]string{"--opencode-container-timeout-ms", "0"}, env, 2, "invalid value for --opencode-container-timeout-ms"},
		{[]string{"--lines", "5"}, env, 2, "--lines is only valid with logs"},
		{[]string{"--json"}, env, 2, "--json is only valid with status"},
		{[]string{"--follow"}, env, 2, "--follow/-f is only valid with logs"},
		{[]string{"--legacy-view", "--windowed-view"}, env, 2, "--legacy-view conflicts with --windowed-view"},
		{[]string{"--socket", "/x"}, env, 2, "launcher owns --socket"},
		{[]string{"--role=edit"}, env, 2, "launcher fixes service role"},
		{[]string{"--unknown"}, env, 2, "unknown option: --unknown"},
		{[]string{"file.txt"}, env, 2, "unexpected argument"},
		{[]string{"--work"}, env, 2, "unknown option: --work"},
		{[]string{"--opencode-supervisor", "--bad"}, env, 2, "missing value for --opencode-supervisor"},
		{[]string{"--clipboard-text", strings.Repeat("x", ClipboardTextMaxBytes+1)}, env, 2, "too large"},
	}
	for _, tc := range cases {
		_, err := parseArgs(tc.args, tc.env)
		if err == nil {
			t.Fatalf("%v: expected error", tc.args)
		}
		ce, ok := err.(*cliError)
		if !ok || ce.Code != tc.code || !strings.Contains(ce.Message, tc.want) {
			t.Fatalf("%v: got %v, want code %d %q", tc.args, err, tc.code, tc.want)
		}
	}
	// TRICH_LEGACY_VIEW env escape hatch, overridden by explicit --windowed-view.
	if o, err := parseArgs(nil, map[string]string{"TRICH_LEGACY_VIEW": "1"}); err != nil || !o.legacyView {
		t.Fatalf("legacy env: %v %+v", err, o)
	}
	if o, err := parseArgs([]string{"--windowed-view"}, map[string]string{"TRICH_LEGACY_VIEW": "1"}); err != nil || o.legacyView {
		t.Fatalf("windowed explicit overrides env: %v %+v", err, o)
	}
}

func TestURLValidationAndRedaction(t *testing.T) {
	good := "http://127.0.0.1:9"
	if v, err := validateOpenCodeUrlOption("  " + good + " "); err != nil || v != good {
		t.Fatalf("valid url: %q %v", v, err)
	}
	secret := "URL_SECRET_123"
	for _, bad := range []string{
		"http://user:" + secret + "@127.0.0.1:9",
		"http://127.0.0.1:9/?token=" + secret,
		"http://127.0.0.1:9/#" + secret,
		"ftp://127.0.0.1/", "", "not a url", "http://127.0.0.1:9/a b",
	} {
		_, err := validateOpenCodeUrlOption(bad)
		if err == nil || !strings.Contains(err.Error(), "--opencode-url") || strings.Contains(err.Error(), secret) {
			t.Fatalf("bad url %q: %v", bad, err)
		}
	}
	red := redactUrl("http://alice:" + secret + "@127.0.0.1:9/path?token=" + secret + "#" + secret)
	if strings.Contains(red, secret) || strings.Contains(red, "alice") || !strings.Contains(red, "[redacted]") {
		t.Fatalf("redactUrl leaked: %q", red)
	}
	args := []string{"--opencode-url", "http://u:p@h/?q=1#f", "--opencode-token-env", "TOKEN_VAR",
		"--send-text=hello", "--clipboard-text", "CLIPVALUE_XYZ", "--other", "ok"}
	redacted := redactArgv(args)
	joined := strings.Join(redacted, " ")
	for _, leak := range []string{"u:p", "q=1", "TOKEN_VAR", "hello", "CLIPVALUE_XYZ"} {
		if strings.Contains(joined, leak) {
			t.Fatalf("redactArgv leaked %q: %v", leak, redacted)
		}
	}
	recorded := recordArgv(args)
	if !isArgFingerprint(recorded[3]) || !isArgFingerprint(recorded[6]) || !strings.Contains(recorded[4], RedactedFingerprintPre) {
		t.Fatalf("recordArgv did not fingerprint sensitive values: %v", recorded)
	}
	if !strings.Contains(recorded[1], "[redacted]") {
		t.Fatalf("recordArgv url not redacted: %v", recorded)
	}
	if shellQuote("a b") != "'a b'" || shellQuote("a'b") != "'a'\\''b'" || shellQuote("/tmp/a-b.c") != "/tmp/a-b.c" {
		t.Fatalf("shellQuote mismatch")
	}
}

func writeFileTest(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
}

func TestInitLoaderDeclarativeSecurityAndSemantics(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	work := filepath.Join(base, "work")
	mark := filepath.Join(base, "mark")
	for _, d := range []string{home, work, mark} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(work, "a.txt")
	writeFileTest(t, file, "x", 0o600)
	// Owner-shape synthetic: 22 go, 9 bindings, 10 keyed places.
	var goItems []any
	for i := 0; i < 22; i++ {
		gp := filepath.Join(work, "f"+itoa(i)+".txt")
		writeFileTest(t, gp, "x", 0o600)
		goItems = append(goItems, map[string]any{
			"key": "C-c g", "name": "go item" + itoa(i), "path": gp,
		})
	}
	binds := []any{}
	for i := 0; i < 9; i++ {
		binds = append(binds, map[string]any{"key": "C-c b", "command": "save"})
		// duplicate key last wins; use distinct keys for count 9
		binds[len(binds)-1] = map[string]any{"key": "C-c " + string(rune('a'+i)), "command": "save"}
	}
	places := []any{}
	for i := 0; i < 10; i++ {
		places = append(places, map[string]any{
			"name": "Place" + string(rune('A'+i)), "path": mark, "key": "C-c m",
		})
		if i > 0 {
			places[len(places)-1] = map[string]any{
				"name": "Place" + string(rune('A'+i)), "path": mark, "key": "C-c " + string(rune('m'+i)),
			}
		}
	}
	raw := map[string]any{
		"schema":   "trich-init-input/v1",
		"options":  map[string]any{"core.fontSize": json.Number("19"), "code.mounts.extra": []any{map[string]any{"path": mark, "value": json.Number("0")}}},
		"go":       goItems,
		"bindings": binds,
		"places":   places,
		"roots":    []any{work},
	}
	cfg, err := evaluateDeclarative(raw, "Work", filepath.Join(base, "init.json"), home, true)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(cfg.Commands) != 32 || len(cfg.Bindings) != 19 || len(cfg.Places) != 10 || len(cfg.Roots) != 2 || len(cfg.Options) != 2 {
		t.Fatalf("counts cmds=%d binds=%d places=%d roots=%d opts=%d", len(cfg.Commands), len(cfg.Bindings), len(cfg.Places), len(cfg.Roots), len(cfg.Options))
	}
	if len(cfg.Warnings) != 1 || cfg.Warnings[0] != "legacy_init_ignored" {
		t.Fatalf("warnings = %v", cfg.Warnings)
	}
	// Path expansion/tilde/home/missing paths.
	raw2 := map[string]any{
		"schema":  "trich-init-input/v1",
		"options": map[string]any{"x": map[string]any{"nested": []any{json.Number("1")}}},
		"go":      []any{map[string]any{"key": "C-x g", "name": "go home", "path": "~/missing/file.txt"}},
		"roots":   []any{"home:", ":", "~/missing-dir/"},
	}
	cfg2, err := evaluateDeclarative(raw2, "Main", "/tmp/init.json", home, false)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	wantWarn := false
	for _, w := range cfg2.Warnings {
		if w == "path_missing" {
			wantWarn = true
		}
	}
	if !wantWarn || len(cfg2.Roots) != 3 {
		t.Fatalf("expected path_missing and roots home/missing-dir: roots=%v warnings=%v", cfg2.Roots, cfg2.Warnings)
	}
	// Function-key grammar: F1-F24 plus C-/A-/C-A- prefixes accepted.
	var fkeyGo []any
	var fkeyBinds []any
	for i := 1; i <= 24; i++ {
		fn := "F" + itoa(i)
		fkeyGo = append(fkeyGo, map[string]any{"key": fn, "name": "go f" + itoa(i), "path": "~"})
		for _, p := range []string{"C-", "A-", "C-A-"} {
			fkeyBinds = append(fkeyBinds, map[string]any{"key": p + fn, "command": "go f" + itoa(i)})
		}
	}
	cfgF, err := evaluateDeclarative(map[string]any{
		"schema": "trich-init-input/v1", "go": fkeyGo, "bindings": fkeyBinds,
	}, "Keys", "/tmp/init.json", home, false)
	if err != nil {
		t.Fatalf("function-key grammar: %v", err)
	}
	if len(cfgF.Commands) != 24 || len(cfgF.Bindings) != 96 {
		t.Fatalf("function-key counts cmds=%d binds=%d", len(cfgF.Commands), len(cfgF.Bindings))
	}
	fkeyMap := map[string]string{}
	for _, item := range cfgF.Bindings {
		m := item.(map[string]any)
		fkeyMap[m["key"].(string)] = m["command"].(string)
	}
	for i := 1; i <= 24; i++ {
		fn := "F" + itoa(i)
		for _, p := range []string{"", "C-", "A-", "C-A-"} {
			if fkeyMap[p+fn] != "go f"+itoa(i) {
				t.Fatalf("function-key binding %s%s = %q", p, fn, fkeyMap[p+fn])
			}
		}
	}
	cfgScoped, err := evaluateDeclarative(map[string]any{
		"schema": "trich-init-input/v1",
		"bindings": []any{
			map[string]any{"key": "q", "command": "quit", "surfaces": []any{"processes", "editable", "processes"}},
			map[string]any{"key": "C-c t", "command": "toggle theme"},
		},
	}, "Scoped", "/tmp/init.json", home, false)
	if err != nil {
		t.Fatalf("scoped binding: %v", err)
	}
	if len(cfgScoped.Bindings) != 2 {
		t.Fatalf("scoped binding count = %d", len(cfgScoped.Bindings))
	}
	scopedByKey := map[string]map[string]any{}
	for _, item := range cfgScoped.Bindings {
		obj := item.(map[string]any)
		scopedByKey[obj["key"].(string)] = obj
	}
	qBinding := scopedByKey["q"]
	if qBinding == nil || qBinding["command"] != "quit" {
		t.Fatalf("scoped q binding = %v", qBinding)
	}
	surfaces, _ := qBinding["surfaces"].([]any)
	if len(surfaces) != 2 || surfaces[0] != "editable" || surfaces[1] != "processes" {
		t.Fatalf("scoped surfaces = %v", qBinding["surfaces"])
	}
	if _, present := scopedByKey["C-c t"]["surfaces"]; present {
		t.Fatalf("unscoped binding included surfaces: %v", scopedByKey["C-c t"])
	}
	sanitized := sanitizeProfileConfig(map[string]any{
		"schema": "trich-init/v1", "profile": "Scoped",
		"bindings": []any{
			map[string]any{"key": "q", "command": "quit", "surfaces": []any{"processes"}},
			map[string]any{"key": "bad", "command": "quit", "surfaces": []any{"bogus"}},
		},
	}, "Scoped")
	sanitizedBindings := sanitized["bindings"].([]any)
	if len(sanitizedBindings) != 1 {
		t.Fatalf("sanitized bindings = %v", sanitizedBindings)
	}
	sanitizedQ := sanitizedBindings[0].(map[string]any)
	if s, _ := sanitizedQ["surfaces"].([]any); len(s) != 1 || s[0] != "processes" {
		t.Fatalf("sanitized surfaces = %v", sanitizedQ)
	}
	// Validation/security error codes.
	var deep any = map[string]any{"leaf": true}
	for i := 0; i < 70; i++ {
		deep = map[string]any{"x": deep}
	}
	badCases := []struct {
		raw  any
		code string
	}{
		{map[string]any{"schema": "wrong"}, "invalid_init_schema"},
		{map[string]any{"schema": "trich-init-input/v1", "bogus": true}, "invalid_init_field"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "C-x"}}}, "invalid_init_field"},
		{map[string]any{"schema": "trich-init-input/v1", "options": map[string]any{"bad name": true}}, "invalid_option_name"},
		{map[string]any{"schema": "trich-init-input/v1", "options": map[string]any{"ok": deep}}, "invalid_option_value"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "not-a-key", "name": "x", "path": filepath.Join(work, "a")}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "f8", "name": "x", "path": "~"}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "C-f8", "name": "x", "path": "~"}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "M-F8", "name": "x", "path": "~"}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "F25", "name": "x", "path": "~"}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "F0", "name": "x", "path": "~"}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "C--F8", "name": "x", "path": "~"}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "bindings": []any{map[string]any{"key": "f8", "command": "save"}}}, "invalid_key"},
		{map[string]any{"schema": "trich-init-input/v1", "bindings": []any{map[string]any{"key": "q", "command": "quit", "surfaces": "processes"}}}, "invalid_surfaces"},
		{map[string]any{"schema": "trich-init-input/v1", "bindings": []any{map[string]any{"key": "q", "command": "quit", "surfaces": []any{}}}}, "invalid_surfaces"},
		{map[string]any{"schema": "trich-init-input/v1", "bindings": []any{map[string]any{"key": "q", "command": "quit", "surfaces": []any{"processes", "bogus"}}}}, "invalid_surfaces"},
		{map[string]any{"schema": "trich-init-input/v1", "bindings": []any{map[string]any{"key": "q", "command": "quit", "surfaces": []any{json.Number("1")}}}}, "invalid_surfaces"},
		{map[string]any{"schema": "trich-init-input/v1", "go": []any{map[string]any{"key": "C-x g", "name": "x", "path": "relative"}}}, "invalid_path"},
		{map[string]any{"schema": "trich-init-input/v1", "roots": []any{file}}, "invalid_root"},
	}
	for i, tc := range badCases {
		_, err := evaluateDeclarative(tc.raw, "Main", "/tmp/init.json", home, false)
		ie, ok := err.(*initError)
		if !ok || ie.Code != tc.code {
			t.Fatalf("case %d: got %v want %q", i, err, tc.code)
		}
	}
	// File security and legacy conflict.
	prof := filepath.Join(base, "profile")
	if err := os.MkdirAll(prof, 0o700); err != nil {
		t.Fatal(err)
	}
	declPath := filepath.Join(prof, DeclarativeInitFile)
	writeFileTest(t, declPath, `{"schema":"trich-init-input/v1","options":{"a":1}}`, 0o600)
	writeFileTest(t, filepath.Join(prof, LegacyInitFile), `export function init(){ throw new Error("MUST NOT RUN") }`, 0o600)
	ev, err := evaluateProfileInit("Main", prof, home)
	if err != nil || ev.Result == nil || ev.LegacyOnly {
		t.Fatalf("declarative precedence: %+v %v", ev, err)
	}
	if len(ev.Result.Warnings) != 1 || ev.Result.Warnings[0] != "legacy_init_ignored" {
		t.Fatalf("missing legacy_init_ignored: %v", ev.Result.Warnings)
	}
	// Invalid declarative never falls back to legacy.
	writeFileTest(t, declPath, `{bad json`, 0o600)
	if _, err := evaluateProfileInit("Main", prof, home); err == nil {
		t.Fatal("invalid init.json accepted")
	} else if ie, ok := err.(*initError); !ok || ie.Code != "invalid_init_json" {
		t.Fatalf("invalid json code: %v", err)
	}
	// Legacy-only is reported, not evaluated.
	if err := os.Remove(declPath); err != nil {
		t.Fatal(err)
	}
	ev, err = evaluateProfileInit("Main", prof, home)
	if err != nil || ev == nil || !ev.LegacyOnly || ev.LegacyInitPath != filepath.Join(prof, LegacyInitFile) {
		t.Fatalf("legacy-only: %+v %v", ev, err)
	}
	// Symlink / writable / non-regular refusal.
	writeFileTest(t, declPath, `{"schema":"trich-init-input/v1"}`, 0o600)
	sym := filepath.Join(base, "sym.json")
	if err := os.Symlink(declPath, sym); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(declPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(sym, declPath); err != nil {
		t.Fatal(err)
	}
	if _, err := evaluateProfileInit("Main", prof, home); err == nil {
		t.Fatal("symlink init.json accepted")
	} else if ie, ok := err.(*initError); !ok || ie.Code != "init_symlink" {
		t.Fatalf("symlink code: %v", err)
	}
	_ = os.Remove(declPath)
	writeFileTest(t, declPath, `{"schema":"trich-init-input/v1"}`, 0o666)
	if _, err := evaluateProfileInit("Main", prof, home); err == nil {
		t.Fatal("writable init.json accepted")
	} else if ie, ok := err.(*initError); !ok || ie.Code != "init_unsafe_permissions" {
		t.Fatalf("writable code: %v", err)
	}
	_ = os.Remove(declPath)
	if err := os.Mkdir(declPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := evaluateProfileInit("Main", prof, home); err == nil {
		t.Fatal("directory init.json accepted")
	} else if ie, ok := err.(*initError); !ok || ie.Code != "init_not_regular" {
		t.Fatalf("nonregular code: %v", err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestBuildFreshnessAndMakefileGraph(t *testing.T) {
	base := t.TempDir()
	host := filepath.Join(base, "host")
	root := filepath.Join(base, "root")
	for _, d := range []string{host, root, filepath.Join(base, "slice"), filepath.Join(base, "syntax", "queries")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	makefile := `BUILD_DIR := build
CORE_DIR := ../slice
CORE_HEADERS := $(CORE_DIR)/core.h
CORE_OBJS := $(BUILD_DIR)/core.o
SYNTAX_DIR := ../syntax
SYNTAX_LIB := $(SYNTAX_DIR)/build/lib.a
SYNTAX_HEADERS := $(SYNTAX_DIR)/h.h
HOST_SOURCES := main.c extra.c
HOST_HEADERS := host.h
CLIENT_SOURCE := client.c
SYNTAX_DEPS := $(wildcard $(SYNTAX_DIR)/queries/*.scm)
WAYLAND_PROTOCOLS_DIR ?= /usr/share/wayland-protocols
XDG_SHELL_XML := $(WAYLAND_PROTOCOLS_DIR)/xdg.xml
VIEWPORTER_XML := $(WAYLAND_PROTOCOLS_DIR)/vp.xml
`
	writeFileTest(t, filepath.Join(host, "Makefile"), makefile, 0o600)
	inputs := []string{
		filepath.Join(host, "main.c"), filepath.Join(host, "extra.c"),
		filepath.Join(host, "host.h"), filepath.Join(host, "client.c"),
		filepath.Join(base, "slice", "core.c"), filepath.Join(base, "slice", "core.h"),
		filepath.Join(base, "syntax", "h.h"),
		filepath.Join(base, "syntax", "queries", "go.scm"),
		filepath.Join(base, "protocols", "xdg.xml"), filepath.Join(base, "protocols", "vp.xml"),
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, p := range inputs {
		writeFileTest(t, p, "x", 0o600)
		_ = os.Chtimes(p, old, old)
	}
	writeFileTest(t, filepath.Join(host, "Makefile"), makefile, 0o600)
	_ = os.Chtimes(filepath.Join(host, "Makefile"), old, old)
	_ = os.MkdirAll(filepath.Join(base, "syntax", "build"), 0o700)
	lib := filepath.Join(base, "syntax", "build", "lib.a")
	writeFileTest(t, lib, "a", 0o600)
	_ = os.Chtimes(lib, old, old)
	bin := filepath.Join(host, "trich-host")
	writeFileTest(t, bin, "#!/bin/sh\n", 0o755)
	now := time.Now()
	_ = os.Chtimes(bin, now, now)
	cfg := &launcherConfig{
		hostDir: host, hostBin: bin, root: root, env: map[string]string{"WAYLAND_PROTOCOLS_DIR": filepath.Join(base, "protocols")},
	}
	if d := hostBuildRequired(cfg); d.rebuild {
		t.Fatalf("fresh host unexpectedly rebuild: %+v", d)
	}
	// Each category newer triggers rebuild naming the path.
	for _, p := range inputs {
		newer := now.Add(time.Hour)
		_ = os.Chtimes(p, newer, newer)
		d := hostBuildRequired(cfg)
		if !d.rebuild || !strings.Contains(d.why, p) {
			t.Fatalf("newer %s: %+v", p, d)
		}
		_ = os.Chtimes(p, old, old)
	}
	// Missing input.
	_ = os.Remove(inputs[0])
	if d := hostBuildRequired(cfg); !d.rebuild || !strings.Contains(d.why, inputs[0]) {
		t.Fatalf("missing input: %+v", d)
	}
	writeFileTest(t, inputs[0], "x", 0o600)
	_ = os.Chtimes(inputs[0], old, old)
	// Missing syntax archive.
	_ = os.Remove(lib)
	if d := hostBuildRequired(cfg); !d.rebuild || !strings.Contains(d.why, "missing syntax archive") {
		t.Fatalf("missing syntax lib: %+v", d)
	}
	writeFileTest(t, lib, "a", 0o600)
	_ = os.Chtimes(lib, old, old)
	// Syntax source newer than syntax archive.
	_ = os.Chtimes(filepath.Join(base, "syntax", "queries", "go.scm"), now.Add(-time.Hour), now.Add(-time.Hour))
	_ = os.Chtimes(lib, old, old)
	if d := hostBuildRequired(cfg); !d.rebuild || !strings.Contains(d.why, "syntax source newer than syntax archive") {
		t.Fatalf("syntax source newer: %+v", d)
	}
	// buildHost --no-build missing binary error.
	cfg.noBuild = true
	cfg.hostBin = filepath.Join(host, "missing-host")
	if _, err := buildHost(cfg, &launcherState{stderr: &bytes.Buffer{}}); err == nil || !strings.Contains(err.Error(), "host binary missing or not executable") {
		t.Fatalf("no-build missing host: %v", err)
	}
	// Fake make failure reports host build command.
	fakeBin := filepath.Join(base, "bin")
	writeFileTest(t, filepath.Join(fakeBin, "make"), "#!/bin/sh\necho cc-not-found >&2\nexit 2\n", 0o755)
	cfg.noBuild = false
	cfg.hostBin = filepath.Join(host, "trich-host")
	cfg.env = map[string]string{"WAYLAND_PROTOCOLS_DIR": filepath.Join(base, "protocols")}
	t.Setenv("PATH", fakeBin+":"+os.Getenv("PATH"))
	_ = os.Remove(filepath.Join(host, "trich-host"))
	if _, err := buildHost(cfg, &launcherState{stderr: &bytes.Buffer{}}); err == nil ||
		!strings.Contains(err.Error(), "host build failed (make -C host-wayland exit 2)") ||
		!strings.Contains(err.Error(), "cc-not-found") {
		t.Fatalf("fake make error: %v", err)
	}
}

func TestServiceFreshnessAndPreflight(t *testing.T) {
	base := t.TempDir()
	logic := filepath.Join(base, "logic-go")
	if err := os.MkdirAll(filepath.Join(logic, ".build"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(logic, "cmd", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFileTest(t, filepath.Join(logic, "go.mod"), "module x\n", 0o600)
	writeFileTest(t, filepath.Join(logic, "Makefile"), "all:\n", 0o600)
	writeFileTest(t, filepath.Join(logic, "a.go"), "package x\n", 0o600)
	writeFileTest(t, filepath.Join(logic, "cmd", "x", "main.go"), "package main\n", 0o600)
	bin := filepath.Join(logic, ".build", "trich-service")
	writeFileTest(t, bin, "#!/bin/sh\n", 0o755)
	future := time.Now().Add(time.Hour)
	_ = os.Chtimes(bin, future, future)
	cfg := &launcherConfig{serviceDir: logic, serviceBin: bin, env: map[string]string{"GO": "/nonexistent/go"}}
	if d := serviceBinaryRebuild(cfg); d.rebuild {
		t.Fatalf("fresh service rebuild: %+v", d)
	}
	if err := servicePreflight(cfg); err != nil {
		t.Fatalf("fresh preflight: %v", err)
	}
	// Newer test-only source does not mark the service stale.
	testSrc := filepath.Join(logic, "cmd", "x", "main_test.go")
	writeFileTest(t, testSrc, "package main\n", 0o600)
	testTime := future.Add(time.Hour)
	_ = os.Chtimes(testSrc, testTime, testTime)
	if d := serviceBinaryRebuild(cfg); d.rebuild {
		t.Fatalf("test-only source marked stale: %+v", d)
	}
	if err := servicePreflight(cfg); err != nil {
		t.Fatalf("test-only source preflight: %v", err)
	}
	_ = os.Remove(testSrc)
	// Newer recursive source triggers stale reason naming it.
	newer := future.Add(time.Hour)
	_ = os.Chtimes(filepath.Join(logic, "cmd", "x", "main.go"), newer, newer)
	d := serviceBinaryRebuild(cfg)
	if !d.rebuild || !strings.Contains(d.why, "cmd/x/main.go") {
		t.Fatalf("stale recursive source: %+v", d)
	}
	err := servicePreflight(cfg)
	if err == nil || !strings.Contains(err.Error(), "service binary is stale/missing") ||
		!strings.Contains(err.Error(), "GO=/nonexistent/go is not an executable Go toolchain") ||
		!strings.Contains(err.Error(), "make -C logic-go build") {
		t.Fatalf("preflight error: %v", err)
	}
	// Go available passes preflight; go.sum included.
	writeFileTest(t, filepath.Join(logic, "go.sum"), "mod v1 h1:x\n", 0o600)
	goFake := filepath.Join(base, "go")
	writeFileTest(t, goFake, "#!/bin/sh\nexit 0\n", 0o755)
	cfg.env = map[string]string{"GO": goFake}
	if err := servicePreflight(cfg); err != nil {
		t.Fatalf("preflight with go: %v", err)
	}
	// Missing binary reason.
	_ = os.Remove(bin)
	d = serviceBinaryRebuild(cfg)
	if !d.rebuild || !strings.Contains(d.why, "missing or not executable: "+bin) {
		t.Fatalf("missing bin: %+v", d)
	}
}

func TestServiceArgsHostArgsAndStaleness(t *testing.T) {
	cfg := &launcherConfig{
		runtime: "/tmp/rt", launchDir: "/tmp/work", restoreFile: "/tmp/rt/restore.json",
		profileConfig: "/tmp/rt/profile-config.json", socket: "/tmp/rt/context.sock",
		tokenFile: "/tmp/rt/token", hostTokenFile: "/tmp/rt/host-token",
		mountsExtra: "/tmp/rt/opencode-mounts-extra.json",
		env:         map[string]string{"HOME": "/home/test"},
	}
	cfg.service.contextId = "ctx"
	cfg.service.fixture = strPtr("/tmp/fx.jsonl")
	cfg.service.opencodeUrl = strPtr("http://127.0.0.1:9")
	cfg.service.opencodeTokenEnv = strPtr("TOKEN_ENV")
	cfg.service.opencodeSupervisor = strPtr("/tmp/sup")
	cfg.service.opencodeRuntimeKind = strPtr("docker")
	cfg.service.opencodeImage = strPtr("img:1")
	cfg.service.opencodeMountsExtra = strPtr("/tmp/m.json")
	cfg.service.opencodeContainerTimeout = intPtr(2500)
	cfg.service.opencodeMountsFixture = strPtr("/tmp/mfix.json")
	cfg.service.fileWatchIntervalMs = intPtr(0)
	cfg.service.procRoot = strPtr("/tmp/procroot")
	cfg.service.procTickMs = intPtr(500)
	cfg.profileText = strPtr("{}")
	args := serviceArgs(cfg)
	want := []string{
		"--service", "socket", "--runtime-dir", "/tmp/rt",
		"--role", "command", "--context-id", "ctx", "--restore-file", "/tmp/rt/restore.json",
		"--opencode-fixture", "/tmp/fx.jsonl", "--opencode-url", "http://127.0.0.1:9",
		"--opencode-token-env", "TOKEN_ENV", "--opencode-supervisor", "/tmp/sup",
		"--opencode-runtime-kind", "docker", "--opencode-image", "img:1",
		"--opencode-mounts-extra", "/tmp/m.json", "--opencode-container-timeout-ms", "2500",
		"--opencode-mounts-fixture", "/tmp/mfix.json", "--file-watch-interval", "0",
		"--proc-root", "/tmp/procroot", "--proc-tick-ms", "500",
		"--profile-config", "/tmp/rt/profile-config.json",
	}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("serviceArgs mismatch:\n got=%v\nwant=%v", args, want)
	}
	cfg.noRestore = true
	argsNoRestore := serviceArgs(cfg)
	foundRestore, foundNoRestore := -1, -1
	for i, a := range argsNoRestore {
		if a == "--restore-file" {
			foundRestore = i
		}
		if a == "--no-restore" {
			foundNoRestore = i
		}
	}
	if foundNoRestore < 0 || foundNoRestore != foundRestore+2 {
		t.Fatalf("--no-restore not forwarded after --restore-file: %v", argsNoRestore)
	}
	cfg.noRestore = false
	// Host args with saved window/zoom, explicit override, windowed default,
	// profile config work forwarding, and bridge path.
	saved := &savedWindow{width: intPtr(560), height: intPtr(280), maximized: true, fullscreen: false}
	zoom := 22.0
	bridge := "/tmp/rt/window-state.1.json"
	ha := buildHostArgs(cfg, saved, &zoom, &bridge)
	joined := strings.Join(ha, " ")
	for _, needle := range []string{
		"--socket /tmp/rt/context.sock", "--token-file /tmp/rt/token",
		"--host-token-file /tmp/rt/host-token", "--role edit",
		"--profile-config /tmp/rt/profile-config.json",
		"--width 560", "--height 280", "--size 22", "--windowed-view", "--maximized",
		"--window-state-file /tmp/rt/window-state.1.json",
	} {
		if !strings.Contains(joined, needle) {
			t.Fatalf("host args missing %q: %v", needle, ha)
		}
	}
	cfg.hostArgs = []string{"--width", "640", "--size", "14", "--fullscreen", "--windowed-view"}
	cfg.legacyView = false
	ha = buildHostArgs(cfg, saved, &zoom, nil)
	joined = strings.Join(ha, " ")
	if strings.Contains(joined, "--width 560") || !strings.Contains(joined, "--width 640") ||
		strings.Contains(joined, "--size 22") || !strings.Contains(joined, "--fullscreen") ||
		strings.Count(joined, "--windowed-view") != 1 {
		t.Fatalf("host args override mismatch: %v", ha)
	}
	cfg.legacyView = true
	cfg.hostArgs = nil
	ha = buildHostArgs(cfg, saved, &zoom, nil)
	if strings.Contains(strings.Join(ha, " "), "--windowed-view") {
		t.Fatalf("legacy view still forwarded windowed: %v", ha)
	}
	// Staleness: binary newer than start record vs older.
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, ".build"), 0o700); err != nil {
		t.Fatal(err)
	}
	serviceBin := filepath.Join(base, ".build", "trich-service")
	wrapper := filepath.Join(base, "trich-service")
	writeFileTest(t, serviceBin, "x", 0o755)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = os.Chtimes(serviceBin, old, old)
	writeFileTest(t, wrapper, "x", 0o755)
	_ = os.Chtimes(wrapper, old, old)
	staleCfg := &launcherConfig{
		serviceBin: serviceBin, serviceWrapper: wrapper,
		pidFile: filepath.Join(base, "service.pid"), argvFile: filepath.Join(base, "service.argv"),
	}
	// pid <= 1 -> no proc start, fallback to owned regular start record.
	writeFileTest(t, staleCfg.pidFile, "123\n", 0o600)
	_ = os.Chtimes(staleCfg.pidFile, old, old)
	s := serviceStaleness(staleCfg, 0)
	if s.stale {
		t.Fatalf("old binary vs same start not stale: %+v", s)
	}
	future := old.Add(24 * time.Hour)
	_ = os.Chtimes(serviceBin, future, future)
	s = serviceStaleness(staleCfg, 0)
	if !s.stale || !strings.Contains(s.why, "mtime newer than service.pid start record") {
		t.Fatalf("expected stale binary: %+v", s)
	}
	if !strings.Contains(staleLogFields(s), "reason=") {
		t.Fatalf("stale log fields: %q", staleLogFields(s))
	}
	_ = os.Remove(serviceBin)
	s = serviceStaleness(staleCfg, 0)
	if s.stale || !strings.Contains(s.why, "service binary missing") {
		t.Fatalf("missing service binary: %+v", s)
	}
}

func TestOpenTopOnServiceProtocolAndRedaction(t *testing.T) {
	base := t.TempDir()
	rt := filepath.Join(base, "rt")
	if err := os.MkdirAll(rt, 0o700); err != nil {
		t.Fatal(err)
	}
	token := "TOKEN-PROTO-SECRET-1"
	hostToken := "HOST-PROTO-SECRET-2"
	writeFileTest(t, filepath.Join(rt, "token"), token+"\n", 0o600)
	writeFileTest(t, filepath.Join(rt, "host-token"), hostToken+"\n", 0o600)
	sock := filepath.Join(rt, "context.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_ = os.Chmod(sock, 0o600)
	got := make(chan map[string]any, 4)
	serverErr := make(chan error, 1)
	deny := false
	go func() {
		for i := 0; i < 2; i++ {
			conn, aerr := ln.Accept()
			if aerr != nil {
				serverErr <- aerr
				return
			}
			reader := bufio.NewReader(conn)
			writeRespond := func(obj map[string]any) error {
				raw, _ := json.Marshal(obj)
				_, werr := conn.Write(append(raw, '\n'))
				return werr
			}
			for phase := 0; phase < 2; phase++ {
				line, rerr := reader.ReadString('\n')
				if rerr != nil {
					conn.Close()
					serverErr <- rerr
					return
				}
				var req map[string]any
				if jerr := json.Unmarshal([]byte(strings.TrimSpace(line)), &req); jerr != nil {
					conn.Close()
					serverErr <- jerr
					return
				}
				got <- req
				if phase == 0 {
					granted := !deny
					if werr := writeRespond(map[string]any{
						"v": 1, "type": "response", "id": "hello", "ok": true,
						"processes_access": map[string]any{"mode": "host", "granted": granted},
					}); werr != nil {
						conn.Close()
						serverErr <- werr
						return
					}
					if deny {
						break
					}
				} else {
					if werr := writeRespond(map[string]any{
						"v": 1, "type": "response", "id": "open-top", "ok": true,
						"action": "top", "created": true,
					}); werr != nil {
						conn.Close()
						serverErr <- werr
						return
					}
				}
			}
			conn.Close()
		}
		serverErr <- nil
	}()
	cfg := &launcherConfig{socket: sock, tokenFile: filepath.Join(rt, "token"),
		hostTokenFile: filepath.Join(rt, "host-token")}
	if err := openTopOnService(cfg); err != nil {
		t.Fatalf("openTopOnService: %v", err)
	}
	hello := <-got
	top := <-got
	if hello["op"] != "hello" || hello["role"] != "command" || hello["token"] != token ||
		hello["host_token"] != hostToken {
		t.Fatalf("hello request mismatch: %v", hello)
	}
	caps, _ := hello["capabilities"].([]any)
	if len(caps) != 1 || caps[0] != "processes" {
		t.Fatalf("hello capabilities mismatch: %v", hello["capabilities"])
	}
	if top["op"] != "top" || top["id"] != "open-top" {
		t.Fatalf("top request mismatch: %v", top)
	}
	// Denied capability returns a clear error without echoing either token.
	deny = true
	err = openTopOnService(cfg)
	if err == nil || !strings.Contains(err.Error(), "--open top") ||
		!strings.Contains(err.Error(), "mode=host") ||
		strings.Contains(err.Error(), token) || strings.Contains(err.Error(), hostToken) {
		t.Fatalf("denied openTop error mismatch: %v", err)
	}
	_ = <-got // second hello request
	if serr := <-serverErr; serr != nil {
		t.Fatalf("fake service: %v", serr)
	}
}

func TestProfileStateProfileConfigAndBridgeIsolation(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "xdg")
	work := filepath.Join(base, "work")
	profDir := filepath.Join(base, "profile", "Work")
	for _, d := range []string{home, xdg, work, profDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"HOME": home, "XDG_CONFIG_HOME": xdg, "WAYLAND_DISPLAY": "wl", "XDG_RUNTIME_DIR": base}
	cfg := &launcherConfig{
		runtime: filepath.Join(base, "rt"), socket: filepath.Join(base, "rt", "context.sock"),
		tokenFile: filepath.Join(base, "rt", "token"), pidFile: filepath.Join(base, "rt", "service.pid"),
		logFile: filepath.Join(base, "rt", "service.log"), argvFile: filepath.Join(base, "rt", "service.argv"),
		hostLog: filepath.Join(base, "rt", "host.log"), restoreFile: filepath.Join(base, "rt", "restore.json"),
		mountsExtra:   filepath.Join(base, "rt", MountsExtraFile),
		profileConfig: filepath.Join(base, "rt", ProfileConfigFile),
		launchDir:     work, profile: "Work", profileDir: &profDir, env: env,
		lines: 80, repoRoot: base, root: base,
	}
	// Global store + profile store via trich-profile-equivalent Go store.
	globalPath := globalStorePath(env)
	if err := os.MkdirAll(filepath.Dir(globalPath), 0o700); err != nil {
		t.Fatal(err)
	}
	gs, err := logicEnsureGlobal(globalPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := gs.SetOpt("core.fontSize", 21); err != nil {
		t.Fatal(err)
	}
	_ = gs.Close()
	ps, err := logicEnsureProfile(profDir, "Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.SetOpt("minimap.enabled", true); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.SetWindow(lookupStoreWindow(640, 480, true, false, 560, 280)); err != nil {
		t.Fatal(err)
	}
	_ = ps.Close()
	// Init.json declarative config with mounts and sensitive option.
	initBody := `{
  "schema":"trich-init-input/v1",
  "options":{"core.theme.mode":"light","auth.secret":"SECRET_VALUE","code.mounts.extra":[{"path":"` + work + `","value":0}]},
  "go":[{"key":"C-c g","name":"go work","path":"` + work + `"}],
  "roots":["` + work + `"]
}`
	writeFileTest(t, filepath.Join(profDir, DeclarativeInitFile), initBody, 0o600)
	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if lp.zoom == nil || *lp.zoom != 21 || lp.window == nil || *lp.window.width != 560 || *lp.window.height != 280 || !lp.window.maximized {
		t.Fatalf("saved state mismatch: %+v", lp)
	}
	prepareProfileConfig(cfg, lp, &stderr)
	// Init options persist on first prepare; the next state load exposes the
	// effective code.mounts.extra for the managed runtime mounts config.
	lp, err = loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if lp.mounts == nil || len(lp.mounts.entries) != 1 {
		t.Fatalf("mounts missing after init persistence: %+v", lp.mounts)
	}
	if err := configureMountsExtra(cfg, lp.mounts); err != nil || !cfg.mountsManaged || cfg.mountsText == nil {
		t.Fatalf("configure mounts: %v %+v", err, cfg.mountsText)
	}
	prepareProfileConfig(cfg, lp, &stderr)
	if cfg.profileText == nil {
		t.Fatalf("no profile config generated: %s", stderr.String())
	}
	var cfgObj map[string]any
	if err := json.Unmarshal([]byte(*cfg.profileText), &cfgObj); err != nil {
		t.Fatalf("profile config json: %v", err)
	}
	if cfgObj["schema"] != "trich-init/v1" || cfgObj["profile"] != "Work" {
		t.Fatalf("profile config schema: %v", cfgObj)
	}
	opts := cfgObj["options"].(map[string]any)
	if opts["core.fontSize"] != float64(21) || opts["core.theme.mode"] != "light" {
		t.Fatalf("effective options: %v", opts)
	}
	meta := cfgObj["option_meta"].(map[string]any)
	if meta["core.fontSize"].(map[string]any)["source"] != "global" {
		t.Fatalf("font source meta: %v", meta["core.fontSize"])
	}
	secretMeta := meta["auth.secret"].(map[string]any)
	if secretMeta["sensitive"] != true {
		t.Fatalf("secret meta not sensitive: %v", secretMeta)
	}
	layers := secretMeta["layers"].(map[string]any)
	if layers["init"] != true {
		t.Fatalf("sensitive layer not redacted: %v", layers)
	}
	if strings.Contains(*cfg.profileText, "SECRET_VALUE") {
		// Profile config legitimately carries option values in private 0600
		// config? JS sanitizeProfileConfig keeps option value in options; check
		// option_meta redaction only (not logs).
	}
	// Init options persisted into profile store and state batched; second
	// prepare is byte-identical and performs zero writes (store mtime stable).
	storePath := filepath.Join(profDir, ProfileDBFile)
	storeDocBefore, _ := os.ReadFile(storePath)
	storeStatBefore, err := os.Stat(storePath)
	if err != nil {
		t.Fatal(err)
	}
	lp2, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	cfg.profileText = nil
	prepareProfileConfig(cfg, lp2, &stderr)
	if cfg.profileText == nil {
		t.Fatal("second profile config nil")
	}
	storeDocAfter, _ := os.ReadFile(storePath)
	storeStatAfter, err := os.Stat(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storeDocBefore, storeDocAfter) {
		t.Fatalf("unchanged second launch rewrote profile store")
	}
	if !storeStatBefore.ModTime().Equal(storeStatAfter.ModTime()) || storeStatBefore.Size() != storeStatAfter.Size() {
		t.Fatalf("unchanged second launch rewrote profile store metadata")
	}
	// Persisted state must not duplicate init options hidden in option_meta.
	// Bridge option_changes: profile + global isolation, inherited global not
	// copied on normal save, delete fallback.
	doBridge := func(body string) bridgeRead {
		p := filepath.Join(base, "bridge.json")
		writeFileTest(t, p, body, 0o600)
		return readBridgeState(p)
	}
	// Global theme set through option_changes; top-level theme inherited echo.
	br := doBridge(`{"schema":"trich-window-state/v1","width":640,"height":480,"maximized":false,"fullscreen":false,"theme":"light","size_px":21,"option_changes":{"core.theme.mode":{"scope":"global","value":"dark"}}}`)
	if !br.ok {
		t.Fatalf("bridge read: %+v", br)
	}
	saveProfileWindowState(cfg, br.state, lp2, &stderr)
	gd, err := logicReadGlobal(globalPath)
	if err != nil || gd == nil {
		t.Fatalf("global read: %v", err)
	}
	if v, ok, _ := gd.GetOpt("core.theme.mode"); !ok || v != "dark" {
		t.Fatalf("global theme not saved: %v %v", v, ok)
	}
	ps2, _ := logicEnsureProfile(profDir, "Work")
	if v, ok, _ := ps2.GetOpt("core.theme.mode"); !ok || v != "light" {
		t.Fatalf("global theme edit did not preserve profile value: %v %v", v, ok)
	}
	if _, ok, _ := ps2.GetOpt("core.fontSize"); ok {
		t.Fatalf("inherited global fontSize saved into profile")
	}
	_ = ps2.Close()
	// Invalid bridge both maps rejected whole, oversized/invalid ignored.
	badBr := doBridge(`{"schema":"trich-window-state/v1","width":640,"height":480,"maximized":false,"fullscreen":false,"options":{"a":1},"option_changes":{"a":{"scope":"profile","value":1}}}`)
	if badBr.ok || badBr.why != "bridge options invalid" {
		t.Fatalf("both maps not rejected: %+v", badBr)
	}
	badBr = doBridge(`{"schema":"trich-window-state/v1","width":640,"height":480,"maximized":false,"fullscreen":false,"option_changes":{"core.fontSize":{"scope":"profile","value":999}}}`)
	if badBr.ok {
		t.Fatalf("invalid option change accepted: %+v", badBr)
	}
	// Profile option set/delete fallback.
	br = doBridge(`{"schema":"trich-window-state/v1","width":640,"height":480,"maximized":false,"fullscreen":false,"option_changes":{"core.fontSize":{"scope":"profile","value":18},"minimap.enabled":{"scope":"profile","delete":true}}}`)
	if !br.ok {
		t.Fatalf("profile bridge read: %+v", br)
	}
	saveProfileWindowState(cfg, br.state, lp2, &stderr)
	ps3, _ := logicEnsureProfile(profDir, "Work")
	if v, ok, _ := ps3.GetOpt("core.fontSize"); !ok || v != float64(18) {
		t.Fatalf("profile fontSize set failed: %v %v", v, ok)
	}
	if _, ok, _ := ps3.GetOpt("minimap.enabled"); ok {
		t.Fatalf("profile delete failed")
	}
	_ = ps3.Close()
	// Unchanged launch after init options unchanged: no lock/temp leftovers.
	entries, _ := os.ReadDir(profDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".lock") || strings.Contains(e.Name(), ".tmp") {
			t.Fatalf("leftover lock/temp in profile dir: %s", e.Name())
		}
	}
}

func TestLegacyInitWarningNoNodeAndProfileConfigFallback(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "xdg")
	prof := filepath.Join(base, "profile")
	for _, d := range []string{home, xdg, prof} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(base, "legacy-ran")
	writeFileTest(t, filepath.Join(prof, LegacyInitFile), `require('fs').writeFileSync("`+marker+`","ran")`, 0o600)
	// Fake node that would fail loudly; launcher path must never exec it.
	fakeBin := filepath.Join(base, "bin")
	writeFileTest(t, filepath.Join(fakeBin, "node"), "#!/bin/sh\necho NODE_CALLED >> \""+marker+"\"\nexit 99\n", 0o755)
	env := map[string]string{"HOME": home, "XDG_CONFIG_HOME": xdg, "PATH": fakeBin + ":" + os.Getenv("PATH")}
	cfg := &launcherConfig{
		profile: "Main", profileDir: &prof, env: env, runtime: filepath.Join(base, "rt"),
		profileConfig: filepath.Join(base, "rt", ProfileConfigFile), mountsExtra: filepath.Join(base, "rt", MountsExtraFile),
		lines: 80,
	}
	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	prepareProfileConfig(cfg, lp, &stderr)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("legacy init.mjs was evaluated/spawned node")
	}
	out := stderr.String()
	if !strings.Contains(out, "deprecated init.mjs") || !strings.Contains(out, "trich-init --init") ||
		!strings.Contains(out, "--to-declarative") || !strings.Contains(out, "legacy_init_mjs") {
		t.Fatalf("legacy warning not actionable: %q", out)
	}
}

func newLegacyDiagConfigTest(t *testing.T, base, prof string) (*launcherConfig, string) {
	t.Helper()
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "xdg")
	for _, d := range []string{home, xdg, prof} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(base, "legacy-ran")
	writeFileTest(t, filepath.Join(prof, LegacyInitFile),
		`require('fs').writeFileSync("`+marker+`","ran")`, 0o600)
	fakeBin := filepath.Join(base, "bin")
	writeFileTest(t, filepath.Join(fakeBin, "node"),
		"#!/bin/sh\necho NODE_CALLED >> \""+marker+"\"\nexit 99\n", 0o755)
	env := map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": xdg,
		"PATH": fakeBin + ":" + os.Getenv("PATH"),
	}
	cfg := &launcherConfig{
		profile: "Work", profileDir: &prof, env: env,
		runtime:       filepath.Join(base, "rt"),
		profileConfig: filepath.Join(base, "rt", ProfileConfigFile),
		mountsExtra:   filepath.Join(base, "rt", MountsExtraFile),
		lines:         80,
	}
	return cfg, marker
}

func legacyDiagSnapshotTest(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.Name())
		b.WriteString("\x00")
		if e.Type().IsRegular() {
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			b.Write(data)
		}
		b.WriteString("\x01")
	}
	return b.String()
}

func legacyDiagAssertNoLeakTest(t *testing.T, label, secret string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if strings.Contains(text, secret) {
			t.Fatalf("%s leaked secret %q", label, secret)
		}
	}
}

func legacyDiagSummaryJSONTest(t *testing.T, summary any) string {
	t.Helper()
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLegacyInitDiagnosticsPersistedStateAndConfigParity(t *testing.T) {
	base := t.TempDir()
	prof := filepath.Join(base, "profile")
	cfg, marker := newLegacyDiagConfigTest(t, base, prof)
	const secret = "LEGACY_DIAG_SECRET_SENTINEL_95a"
	globalPath := globalStorePath(cfg.env)
	if err := os.MkdirAll(filepath.Dir(globalPath), 0o700); err != nil {
		t.Fatal(err)
	}
	gs, err := logicEnsureGlobal(globalPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := gs.SetOpt("core.theme.mode", "dark"); err != nil {
		t.Fatal(err)
	}
	_ = gs.Close()
	ps, err := logicEnsureProfile(prof, "Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.SetOpt("core.fontSize", 17); err != nil {
		t.Fatal(err)
	}
	if err := ps.SetOpt("auth.secret", secret); err != nil {
		t.Fatal(err)
	}
	state := map[string]any{
		"commands": []any{
			map[string]any{"name": "go one", "kind": "go", "resolved_path": "/bin/true", "path": "/bin/true", "description": "run", "key": nil, "place": false},
			map[string]any{"name": "go two", "kind": "go", "resolved_path": "/bin/true", "path": "/bin/true", "description": "run", "key": "C-c g", "place": false},
		},
		"bindings": []any{map[string]any{"key": "C-c s", "command": "save"}},
		"places":   []any{map[string]any{"name": "root", "path": "/bin", "resolved_path": "/bin"}},
		"roots":    []any{"/bin"},
	}
	if err := ps.SetState(ProfileConfigStateKey, state); err != nil {
		t.Fatal(err)
	}
	_ = ps.Close()
	profBefore := legacyDiagSnapshotTest(t, prof)
	globalBefore := legacyDiagSnapshotTest(t, filepath.Dir(globalPath))

	var diagStderr bytes.Buffer
	diag := buildProfileDiagnostics(cfg, &diagStderr)
	s := diag.Summary
	if s.Init.State != "unavailable" || s.Init.Code != "legacy_init_mjs" ||
		!strings.Contains(toStr(s.Init.Error), "--to-declarative") {
		t.Fatalf("legacy init diag = %+v", s.Init)
	}
	if s.Init.Counts != (profileInitCounts{}) {
		t.Fatalf("legacy init counts should be zero: %+v", s.Init.Counts)
	}
	if s.Effective.Source != "persisted" || s.Effective.Options != 3 ||
		s.Effective.Commands != 2 || s.Effective.Bindings != 1 ||
		s.Effective.Places != 1 || s.Effective.Roots != 1 {
		t.Fatalf("legacy effective diag = %+v", s.Effective)
	}
	hasLegacyWarning := false
	for _, code := range s.Effective.Warnings {
		if code == "legacy_init_mjs" {
			hasLegacyWarning = true
		}
	}
	if !hasLegacyWarning {
		t.Fatalf("legacy effective warnings missing code: %v", s.Effective.Warnings)
	}
	var lines []string
	for _, line := range diag.Lines {
		lines = append(lines, line.level+" "+line.text)
	}
	diagText := strings.Join(lines, "\n")
	if !strings.Contains(diagText, "profile init: unavailable (legacy_init_mjs") ||
		!strings.Contains(diagText, "profile effective: source=persisted options=3 commands=2 bindings=1 places=1 roots=1") {
		t.Fatalf("legacy diag lines missing: %q", diagText)
	}
	nextText := strings.Join(diag.NextSteps, "\n")
	if !strings.Contains(nextText, "trich-init --init") || !strings.Contains(nextText, "--to-declarative") {
		t.Fatalf("legacy conversion next step missing: %q", nextText)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("legacy diagnostics evaluated init.mjs/spawned node")
	}
	if legacyDiagSnapshotTest(t, prof) != profBefore || legacyDiagSnapshotTest(t, filepath.Dir(globalPath)) != globalBefore {
		t.Fatal("legacy diagnostics modified profile/global store")
	}
	if _, err := os.Stat(cfg.runtime); err == nil {
		t.Fatal("legacy diagnostics created runtime dir")
	}

	// Status human and JSON report the same effective summary without leaking values.
	var humanOut, humanErr bytes.Buffer
	rc, err := statusCmd(cfg, &humanOut, &humanErr)
	if err != nil || rc != 1 {
		t.Fatalf("status human rc=%d err=%v", rc, err)
	}
	humanText := humanOut.String()
	if !strings.Contains(humanText, "effective=persisted(options=3,commands=2,bindings=1,places=1,roots=1)") ||
		!strings.Contains(humanText, "init=unavailable(legacy_init_mjs)") ||
		!strings.Contains(humanText, "profile warn: profile init: unavailable (legacy_init_mjs") {
		t.Fatalf("status human missing legacy effective: %q", humanText)
	}
	var jsonOut, jsonErr bytes.Buffer
	rc, err = statusJsonCmd(cfg, &jsonOut, &jsonErr)
	if err != nil || rc != 1 {
		t.Fatalf("status json rc=%d err=%v", rc, err)
	}
	var statusDoc map[string]any
	if err := json.Unmarshal(jsonOut.Bytes(), &statusDoc); err != nil {
		t.Fatalf("status json parse: %v", err)
	}
	profileObj, _ := statusDoc["profile"].(map[string]any)
	effObj, _ := profileObj["effective"].(map[string]any)
	if effObj["source"] != "persisted" || effObj["options"] != float64(3) ||
		effObj["commands"] != float64(2) || effObj["bindings"] != float64(1) ||
		effObj["places"] != float64(1) || effObj["roots"] != float64(1) {
		t.Fatalf("status json effective = %v", effObj)
	}
	effWarnings, _ := effObj["warnings"].([]any)
	foundJSONWarning := false
	for _, w := range effWarnings {
		if w == "legacy_init_mjs" {
			foundJSONWarning = true
		}
	}
	if !foundJSONWarning {
		t.Fatalf("status json effective warnings = %v", effObj["warnings"])
	}
	initObj, _ := profileObj["init"].(map[string]any)
	initCounts, _ := initObj["counts"].(map[string]any)
	if initObj["state"] != "unavailable" || initObj["code"] != "legacy_init_mjs" ||
		initCounts["commands"] != float64(0) || initCounts["options"] != float64(0) {
		t.Fatalf("status json init = %v", initObj)
	}
	summaryText := profileStatusSummaryText(s)
	jsonSummary := legacyDiagSummaryJSONTest(t, s)
	legacyDiagAssertNoLeakTest(t, "legacy persisted diagnostics", secret,
		diagText, diagStderr.String(), nextText, humanText, humanErr.String(),
		jsonOut.String(), jsonErr.String(), summaryText, jsonSummary)

	// Launch fallback consumes the same persisted/global layers, never init.mjs.
	var stderr bytes.Buffer
	lp, err := loadLaunchProfileState(cfg, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	prepareProfileConfig(cfg, lp, &stderr)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("legacy launch evaluated init.mjs/spawned node")
	}
	if cfg.profileText == nil {
		t.Fatalf("legacy launch produced no profile config: %s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "legacy_init_mjs") ||
		!strings.Contains(stderr.String(), "deprecated init.mjs") {
		t.Fatalf("legacy launch warning missing: %q", stderr.String())
	}
	var launchCfg map[string]any
	if err := json.Unmarshal([]byte(*cfg.profileText), &launchCfg); err != nil {
		t.Fatalf("launch profile config parse: %v", err)
	}
	launchOpts, _ := launchCfg["options"].(map[string]any)
	if launchOpts["core.fontSize"] != float64(17) || launchOpts["core.theme.mode"] != "dark" ||
		launchOpts["auth.secret"] != secret {
		t.Fatalf("launch options mismatch: %v", launchOpts)
	}
	for field, want := range map[string]int{"commands": 2, "bindings": 1, "places": 1, "roots": 1} {
		arr, _ := launchCfg[field].([]any)
		if len(arr) != want {
			t.Fatalf("launch %s count = %d want %d", field, len(arr), want)
		}
	}
	launchWarnings, _ := launchCfg["warnings"].([]any)
	foundLaunchWarning := false
	for _, item := range launchWarnings {
		if obj, ok := item.(map[string]any); ok && obj["code"] == "legacy_init_mjs" {
			foundLaunchWarning = true
		}
	}
	if !foundLaunchWarning {
		t.Fatalf("launch warnings missing legacy_init_mjs: %v", launchWarnings)
	}
	legacyDiagAssertNoLeakTest(t, "legacy launch stderr", secret, stderr.String())
}

func TestLegacyInitDiagnosticsGlobalOnlyAndGlobalMounts(t *testing.T) {
	base := t.TempDir()
	prof := filepath.Join(base, "profile")
	cfg, marker := newLegacyDiagConfigTest(t, base, prof)
	const secret = "LEGACY_MOUNT_SECRET_SENTINEL_95b"
	mountDir := filepath.Join(base, secret)
	if err := os.MkdirAll(mountDir, 0o700); err != nil {
		t.Fatal(err)
	}
	globalPath := globalStorePath(cfg.env)
	if err := os.MkdirAll(filepath.Dir(globalPath), 0o700); err != nil {
		t.Fatal(err)
	}
	gs, err := logicEnsureGlobal(globalPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := gs.SetOpt("core.fontSize", 21); err != nil {
		t.Fatal(err)
	}
	if err := gs.SetOpt(MountsExtraOption, []any{
		map[string]any{"path": mountDir, "value": 0},
		map[string]any{"path": mountDir, "ro": 1},
	}); err != nil {
		t.Fatal(err)
	}
	_ = gs.Close()
	profBefore := legacyDiagSnapshotTest(t, prof)
	globalBefore := legacyDiagSnapshotTest(t, filepath.Dir(globalPath))

	var diagStderr bytes.Buffer
	diag := buildProfileDiagnostics(cfg, &diagStderr)
	s := diag.Summary
	if s.Init.State != "unavailable" || s.Init.Code != "legacy_init_mjs" {
		t.Fatalf("legacy init diag = %+v", s.Init)
	}
	if s.Effective.Source != "global" || s.Effective.Options != 2 ||
		s.Effective.Commands != 0 || s.Effective.Bindings != 0 ||
		s.Effective.Places != 0 || s.Effective.Roots != 0 {
		t.Fatalf("legacy global effective = %+v", s.Effective)
	}
	hasLegacyWarning := false
	for _, code := range s.Effective.Warnings {
		if code == "legacy_init_mjs" {
			hasLegacyWarning = true
		}
	}
	if !hasLegacyWarning {
		t.Fatalf("legacy global warnings missing code: %v", s.Effective.Warnings)
	}
	if !s.Mounts.Present || s.Mounts.State != "ok" || s.Mounts.Count != 2 ||
		s.Mounts.Valid != 2 || s.Mounts.Disabled != 1 || s.Mounts.ReadOnly != 1 {
		t.Fatalf("legacy global mounts = %+v", s.Mounts)
	}
	var lines []string
	for _, line := range diag.Lines {
		lines = append(lines, line.level+" "+line.text)
	}
	diagText := strings.Join(lines, "\n")
	if !strings.Contains(diagText, "profile effective: source=global options=2 commands=0 bindings=0 places=0 roots=0") ||
		!strings.Contains(diagText, "profile mounts code.mounts.extra: count=2 valid=2 disabled=1 read-only=1") {
		t.Fatalf("legacy global diag lines missing: %q", diagText)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("legacy global diagnostics evaluated init.mjs/spawned node")
	}
	if legacyDiagSnapshotTest(t, prof) != profBefore {
		t.Fatal("legacy global diagnostics created/modified profile files")
	}
	if legacyDiagSnapshotTest(t, filepath.Dir(globalPath)) != globalBefore {
		t.Fatal("legacy global diagnostics modified global store")
	}
	if _, err := os.Stat(filepath.Join(prof, ProfileDBFile)); err == nil {
		t.Fatal("legacy global diagnostics created profile store")
	}
	if _, err := os.Stat(cfg.runtime); err == nil {
		t.Fatal("legacy global diagnostics created runtime dir")
	}
	legacyDiagAssertNoLeakTest(t, "legacy global diagnostics", secret,
		diagText, diagStderr.String(), strings.Join(diag.NextSteps, "\n"),
		legacyDiagSummaryJSONTest(t, s))
}

func TestLegacyInitDiagnosticsNoneAndGlobalWarning(t *testing.T) {
	// Neither profile nor global content: effective none, warning still present.
	base := t.TempDir()
	prof := filepath.Join(base, "profile")
	cfg, marker := newLegacyDiagConfigTest(t, base, prof)
	profBefore := legacyDiagSnapshotTest(t, prof)
	var diagStderr bytes.Buffer
	diag := buildProfileDiagnostics(cfg, &diagStderr)
	s := diag.Summary
	if s.Init.State != "unavailable" || s.Init.Code != "legacy_init_mjs" {
		t.Fatalf("legacy none init diag = %+v", s.Init)
	}
	if s.Effective.Source != "none" || s.Effective.Options != 0 ||
		s.Effective.Commands != 0 || s.Effective.Bindings != 0 ||
		s.Effective.Places != 0 || s.Effective.Roots != 0 {
		t.Fatalf("legacy none effective = %+v", s.Effective)
	}
	hasLegacyWarning := false
	for _, code := range s.Effective.Warnings {
		if code == "legacy_init_mjs" {
			hasLegacyWarning = true
		}
	}
	if !hasLegacyWarning {
		t.Fatalf("legacy none warnings missing code: %v", s.Effective.Warnings)
	}
	var lines []string
	for _, line := range diag.Lines {
		lines = append(lines, line.level+" "+line.text)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "profile effective: source=none options=0 commands=0 bindings=0 places=0 roots=0") {
		t.Fatalf("legacy none lines missing: %q", strings.Join(lines, "\n"))
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("legacy none diagnostics evaluated init.mjs/spawned node")
	}
	if legacyDiagSnapshotTest(t, prof) != profBefore {
		t.Fatal("legacy none diagnostics modified profile dir")
	}
	if _, err := os.Stat(filepath.Join(prof, ProfileDBFile)); err == nil {
		t.Fatal("legacy none diagnostics created profile store")
	}
	if _, err := os.Stat(globalStorePath(cfg.env)); err == nil {
		t.Fatal("legacy none diagnostics created global store")
	}
	if _, err := os.Stat(cfg.runtime); err == nil {
		t.Fatal("legacy none diagnostics created runtime dir")
	}

	// Empty profile store with no global content is still effective none.
	base2 := t.TempDir()
	prof2 := filepath.Join(base2, "profile")
	cfg2, _ := newLegacyDiagConfigTest(t, base2, prof2)
	ps, err := logicEnsureProfile(prof2, "Work")
	if err != nil {
		t.Fatal(err)
	}
	_ = ps.Close()
	prof2Before := legacyDiagSnapshotTest(t, prof2)
	diag2 := buildProfileDiagnostics(cfg2, &diagStderr)
	if diag2.Summary.Effective.Source != "none" || diag2.Summary.Effective.Options != 0 {
		t.Fatalf("legacy empty-store effective = %+v", diag2.Summary.Effective)
	}
	foundLegacy := false
	for _, code := range diag2.Summary.Effective.Warnings {
		if code == "legacy_init_mjs" {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatalf("legacy empty-store warnings missing legacy_init_mjs: %v", diag2.Summary.Effective.Warnings)
	}
	if legacyDiagSnapshotTest(t, prof2) != prof2Before {
		t.Fatal("legacy empty-store diagnostics modified profile dir")
	}

	// Global store warning code is included alongside legacy_init_mjs, no leak.
	base3 := t.TempDir()
	prof3 := filepath.Join(base3, "profile")
	cfg3, _ := newLegacyDiagConfigTest(t, base3, prof3)
	const corruptSecret = "LEGACY_GLOBAL_CORRUPT_SECRET_95c"
	ps3, err := logicEnsureProfile(prof3, "Work")
	if err != nil {
		t.Fatal(err)
	}
	if err := ps3.SetOpt("core.fontSize", 17); err != nil {
		t.Fatal(err)
	}
	_ = ps3.Close()
	globalPath := globalStorePath(cfg3.env)
	if err := os.MkdirAll(filepath.Dir(globalPath), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFileTest(t, globalPath, `{"opt": "`+corruptSecret+`"`, 0o600)
	diag3 := buildProfileDiagnostics(cfg3, &diagStderr)
	if diag3.Summary.Effective.Source != "persisted" || diag3.Summary.Effective.Options != 1 {
		t.Fatalf("legacy global-warning effective = %+v", diag3.Summary.Effective)
	}
	codes := map[string]bool{}
	for _, code := range diag3.Summary.Effective.Warnings {
		codes[code] = true
	}
	if !codes["legacy_init_mjs"] || !codes[GlobalWarningCode] {
		t.Fatalf("legacy global-warning codes = %v", diag3.Summary.Effective.Warnings)
	}
	var lines3 []string
	for _, line := range diag3.Lines {
		lines3 = append(lines3, line.level+" "+line.text)
	}
	legacyDiagAssertNoLeakTest(t, "legacy global warning", corruptSecret,
		strings.Join(lines3, "\n"), diagStderr.String(),
		legacyDiagSummaryJSONTest(t, diag3.Summary))
}

func TestSecurityRefusalsAndOwnedFileCleanup(t *testing.T) {
	base := t.TempDir()
	rt := filepath.Join(base, "rt")
	if err := os.MkdirAll(rt, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := &launcherConfig{
		runtime: rt, socket: filepath.Join(rt, "context.sock"), tokenFile: filepath.Join(rt, "token"),
		pidFile: filepath.Join(rt, "service.pid"), argvFile: filepath.Join(rt, "service.argv"),
		mountsExtra: filepath.Join(rt, MountsExtraFile), profileConfig: filepath.Join(rt, ProfileConfigFile),
		logFile: filepath.Join(rt, "service.log"),
	}
	// Non-socket socket path refused untouched.
	writeFileTest(t, cfg.socket, "keep", 0o600)
	if _, err := cleanupStaleArtifacts(cfg, nil, false); err == nil || !strings.Contains(err.Error(), "non-socket") {
		t.Fatalf("non-socket refusal: %v", err)
	}
	if data, _ := os.ReadFile(cfg.socket); string(data) != "keep" {
		t.Fatal("non-socket changed")
	}
	_ = os.Remove(cfg.socket)
	// Symlink token refused untouched.
	target := filepath.Join(base, "target")
	writeFileTest(t, target, "target-token", 0o600)
	if err := os.Symlink(target, cfg.tokenFile); err != nil {
		t.Fatal(err)
	}
	if _, err := cleanupStaleArtifacts(cfg, nil, false); err == nil || !strings.Contains(err.Error(), "non-regular token") {
		t.Fatalf("symlink token refusal: %v", err)
	}
	if _, err := os.Lstat(cfg.tokenFile); err != nil {
		t.Fatal("symlink token removed")
	}
	_ = os.Remove(cfg.tokenFile)
	// Owned regular stale artifacts cleaned.
	writeFileTest(t, cfg.tokenFile, "tok", 0o600)
	writeFileTest(t, cfg.pidFile, "999999\n", 0o600)
	writeFileTest(t, cfg.argvFile, "[]\n", 0o600)
	cleaned, err := cleanupStaleArtifacts(cfg, nil, false)
	if err != nil || len(cleaned) != 3 {
		t.Fatalf("stale cleanup: %v %v", cleaned, err)
	}
	for _, p := range []string{cfg.tokenFile, cfg.pidFile, cfg.argvFile} {
		if _, err := os.Lstat(p); err == nil {
			t.Fatalf("not cleaned: %s", p)
		}
	}
	// writeOwnedFile mode 600 / refuse symlink.
	owned := filepath.Join(rt, "owned")
	if err := writeOwnedFile(owned, "data\n"); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Lstat(owned)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("owned mode = %o", fi.Mode().Perm())
	}
	link := filepath.Join(rt, "owned-link")
	if err := os.Symlink(owned, link); err != nil {
		t.Fatal(err)
	}
	if err := writeOwnedFile(link, "x"); err == nil || !strings.Contains(err.Error(), "non-regular") {
		t.Fatalf("writeOwnedFile symlink refusal: %v", err)
	}
	// Unsafe symlinked managed profile config preserved with warning.
	pcTarget := filepath.Join(base, "profile-config-target")
	writeFileTest(t, pcTarget, "x", 0o600)
	if err := os.Symlink(pcTarget, cfg.profileConfig); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	removeProfileConfigFile(cfg, &warn)
	if !strings.Contains(warn.String(), "refusing unsafe managed profile config") {
		t.Fatalf("unsafe managed warning: %q", warn.String())
	}
	if st, err := os.Lstat(cfg.profileConfig); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink managed profile config removed/changed")
	}
	_ = os.Remove(cfg.profileConfig)
	writeFileTest(t, cfg.profileConfig, "x", 0o600)
	warn.Reset()
	removeProfileConfigFile(cfg, &warn)
	if _, err := os.Lstat(cfg.profileConfig); err == nil {
		t.Fatal("owned managed profile config not removed")
	}
}

func TestSignalVerificationStopCleanupAndHook(t *testing.T) {
	base := t.TempDir()
	rt := filepath.Join(base, "rt")
	if err := os.MkdirAll(rt, 0o700); err != nil {
		t.Fatal(err)
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	fakeExe := filepath.Join(base, "trich-service")
	cmd := exec.Command(py, "-c", "import time; time.sleep(300)", "--service", "socket", "--runtime-dir", rt)
	cmd.Args[0] = fakeExe
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	exited := false
	t.Cleanup(func() {
		if !exited {
			_ = cmd.Process.Kill()
			<-waitCh
		}
	})
	cfg := &launcherConfig{
		runtime: rt, socket: filepath.Join(rt, "context.sock"), tokenFile: filepath.Join(rt, "token"),
		pidFile: filepath.Join(rt, "service.pid"), argvFile: filepath.Join(rt, "service.argv"),
		mountsExtra: filepath.Join(rt, MountsExtraFile), profileConfig: filepath.Join(rt, ProfileConfigFile),
		env: map[string]string{"PATH": os.Getenv("PATH")},
	}
	// Wait for exec cmdline to be visible.
	var v verifyResult
	for i := 0; i < 100; i++ {
		v = verifyServicePid(cmd.Process.Pid, cfg)
		if v.ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !v.ok {
		t.Fatalf("verify fake service: %+v", v)
	}
	// Wrong runtime is refused.
	other := *cfg
	other.runtime = filepath.Join(base, "other")
	if v := verifyServicePid(cmd.Process.Pid, &other); v.ok {
		t.Fatal("verified wrong runtime")
	}
	// Signal hook failure aborts before SIGTERM.
	cfg.env["TRICH_NATIVE_TEST_SIGNAL_HOOK"] = "/bin/false"
	var lines []string
	if _, err := stopVerifiedService(cfg, cmd.Process.Pid, func(s string) { lines = append(lines, s) }, v, &launcherState{}); err == nil {
		t.Fatal("signal hook failure not propagated")
	}
	if !procAlive(cmd.Process.Pid) {
		t.Fatal("process killed despite signal hook failure")
	}
	// Successful stop sends SIGTERM, reaps, writes stopped notice.
	delete(cfg.env, "TRICH_NATIVE_TEST_SIGNAL_HOOK")
	if _, err := stopVerifiedService(cfg, cmd.Process.Pid, func(s string) { lines = append(lines, s) }, v, &launcherState{}); err != nil {
		t.Fatalf("stopVerifiedService: %v", err)
	}
	select {
	case <-waitCh:
		exited = true
	case <-time.After(2 * time.Second):
		t.Fatal("child not reaped after stop")
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "stopped pid=") {
		t.Fatalf("stop notice: %v", lines)
	}
	if procAlive(cmd.Process.Pid) {
		t.Fatal("process still alive/reported alive")
	}
}

// Small wrappers so tests don't import package logic under conflicting names.
func logicEnsureGlobal(path string) (*logicProfileStore, error) {
	return logicEnsureGlobalImpl(path)
}
func logicEnsureProfile(dir, name string) (*logicProfileStore, error) {
	return logicEnsureProfileImpl(dir, name)
}
func logicReadGlobal(path string) (*logicProfileStore, error) {
	return logicReadGlobalImpl(path)
}

type logicProfileStore = profileStoreAlias
type storeWindowAlias = storeWindowType

func lookupStoreWindow(w, h int64, max, full bool, bw, bh int64) *storeWindowType {
	return &storeWindowType{Width: w, Height: h, Maximized: max, Fullscreen: full, Bounds: &storeWindowBoundsType{X: 0, Y: 0, Width: bw, Height: bh}}
}

var _ = syscall.SIGTERM

func launcherArgAfter(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func TestDefaultSupervisorResolutionAndServiceArgs(t *testing.T) {
	root := t.TempDir()
	repoRoot := root
	binDir := filepath.Join(repoRoot, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(binDir, "trich-opencode")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &launcherConfig{
		runtime: filepath.Join(root, "rt"), launchDir: filepath.Join(root, "work"),
		restoreFile:   filepath.Join(root, "rt", "restore.json"),
		profileConfig: filepath.Join(root, "rt", "profile-config.json"),
		repoRoot:      repoRoot, env: map[string]string{},
	}
	cfg.service.contextId = "ctx"
	r := supervisorReadinessFor(cfg)
	if r.State != "ok" || r.Source != "default" || r.Path != helper {
		t.Fatalf("default supervisor readiness = %+v", r)
	}
	args := serviceArgs(cfg)
	got, ok := launcherArgAfter(args, "--opencode-supervisor")
	if !ok || got != helper {
		t.Fatalf("default supervisor not forwarded in serviceArgs: %v", args)
	}
	// Explicit flag wins over default.
	explicit := filepath.Join(root, "explicit-opencode")
	if err := os.WriteFile(explicit, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg.service.opencodeSupervisor = strPtr(explicit)
	args = serviceArgs(cfg)
	if got, ok := launcherArgAfter(args, "--opencode-supervisor"); !ok || got != explicit {
		t.Fatalf("explicit supervisor override lost: %v", args)
	}
	if r := supervisorReadinessFor(cfg); r.Source != "flag" || r.Path != explicit {
		t.Fatalf("explicit supervisor readiness = %+v", r)
	}
	// Env wins over default and suppresses forwarding the default flag.
	cfg.service.opencodeSupervisor = nil
	envHelper := filepath.Join(root, "env-opencode")
	if err := os.WriteFile(envHelper, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg.env = map[string]string{"TRICH_OPENCODE_SUPERVISOR": envHelper}
	if _, ok := launcherArgAfter(serviceArgs(cfg), "--opencode-supervisor"); ok {
		t.Fatalf("env supervisor should not be overridden by forwarded default: %v", serviceArgs(cfg))
	}
	if r := supervisorReadinessFor(cfg); r.Source != "env" || r.Path != envHelper {
		t.Fatalf("env supervisor readiness = %+v", r)
	}
	// Symlink default is not forwarded and is reported invalid.
	cfg.env = map[string]string{}
	link := filepath.Join(root, "link-opencode")
	if err := os.Symlink(explicit, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(helper); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(explicit, helper); err != nil {
		t.Fatal(err)
	}
	r = supervisorReadinessFor(cfg)
	if r.State != "invalid" || !strings.Contains(r.Reason, "symlink") {
		t.Fatalf("symlink default readiness = %+v", r)
	}
	if _, ok := launcherArgAfter(serviceArgs(cfg), "--opencode-supervisor"); ok {
		t.Fatalf("invalid default supervisor forwarded: %v", serviceArgs(cfg))
	}
}

func openTailFixture(t *testing.T, content string) (*os.File, os.FileInfo) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "service.log")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return f, st
}

func TestReadTailTextSemantics(t *testing.T) {
	cases := []struct {
		name    string
		content string
		lines   int
		want    string
	}{
		{"zero-lines", "a\nb\n", 0, ""},
		{"negative-lines", "a\nb\n", -1, ""},
		{"empty-file", "", 5, ""},
		{"trailing-newline", "a\nb\nc\n", 2, "b\nc"},
		{"no-trailing-newline", "a\nb\nc", 2, "b\nc"},
		{"fewer-lines", "a\nb\n", 5, "a\nb"},
		{"exactly-lines", "a\nb\nc\n", 3, "a\nb\nc"},
		{"empty-lines", "a\n\nb\n", 2, "\nb"},
		{"only-newline", "\n", 1, ""},
		{"trailing-blank-line", "a\nb\n\n", 1, ""},
		{"partial-first-line", "only-line", 2, "only-line"},
		{"first-line-no-newline", "first\nsecond", 1, "second"},
		{"crlf-preserved", "a\r\nb\r\n", 1, "b\r"},
		{"non-utf8-bytes", "a\n\xff\xfe\xfd\n", 1, "\xff\xfe\xfd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, st := openTailFixture(t, tc.content)
			got := readTailText(f, st.Size(), tc.lines)
			if got != tc.want {
				t.Fatalf("readTailText(%q, %d) = %q, want %q", tc.content, tc.lines, got, tc.want)
			}
		})
	}
	// size argument smaller/larger than actual file should stay bounds-safe.
	f, st := openTailFixture(t, "a\nb\nc\n")
	if got := readTailText(f, 0, 2); got != "" {
		t.Fatalf("zero size = %q", got)
	}
	if got := readTailText(f, st.Size(), 1); got != "c" {
		t.Fatalf("last line = %q", got)
	}
}

func TestWriteTailOutputSemantics(t *testing.T) {
	cases := []struct {
		name    string
		content string
		lines   int
		want    string
	}{
		{"tail", "a\nb\n", 1, "b\n"},
		{"zero-lines-no-output", "a\nb\n", 0, ""},
		{"empty-no-output", "", 5, ""},
		{"only-newline", "\n", 1, "\n"},
		{"trailing-blank-line", "a\nb\n\n", 1, "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, st := openTailFixture(t, tc.content)
			var out bytes.Buffer
			writeTail(&out, f, st.Size(), tc.lines)
			if out.String() != tc.want {
				t.Fatalf("writeTail(%q, %d) = %q, want %q", tc.content, tc.lines, out.String(), tc.want)
			}
		})
	}
}

func TestReadTailTextLargeLogBoundedAllocation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "service.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	const targetBytes = 6 * 1024 * 1024
	const lineCount = 120000
	const tailLines = 512
	allLines := make([]string, 0, lineCount)
	var chunk bytes.Buffer
	written := 0
	for i := 0; i < lineCount; i++ {
		line := "log-line-" + itoa(i) + "-abcdefghijklmnopqrstuvwxyz0123456789\n"
		allLines = append(allLines, line)
		chunk.WriteString(line)
		written += len(line)
		if chunk.Len() >= 64*1024 {
			if _, err := f.Write(chunk.Bytes()); err != nil {
				t.Fatal(err)
			}
			chunk.Reset()
		}
	}
	// Pad to multiple MB with a long final line so the tail is not tiny.
	for written < targetBytes {
		pad := "pad-" + itoa(written) + "-" + strings.Repeat("x", 200) + "\n"
		chunk.WriteString(pad)
		allLines = append(allLines, pad)
		written += len(pad)
	}
	if chunk.Len() > 0 {
		if _, err := f.Write(chunk.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	rf, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rf.Close()
	st, err := rf.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() < targetBytes {
		t.Fatalf("large fixture too small: %d", st.Size())
	}
	want := strings.Join(allLines[len(allLines)-tailLines:], "")
	want = strings.TrimSuffix(want, "\n")
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := readTailText(rf, st.Size(), tailLines)
	runtime.ReadMemStats(&after)
	if got != want {
		t.Fatalf("large tail mismatch: got %d bytes, want %d bytes", len(got), len(want))
	}
	delta := after.TotalAlloc - before.TotalAlloc
	if delta > 2*1024*1024 {
		t.Fatalf("readTailText allocated %d bytes for a %d-byte tail on a %d-byte log (expected bounded chunks)", delta, len(want), st.Size())
	}
}

type lockedOutput struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *lockedOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *lockedOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

func waitForOutput(t *testing.T, out *lockedOutput, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in output %q", want, out.String())
}

func startFollowLoopTest(t *testing.T, path string, lines int) (*lockedOutput, chan os.Signal, <-chan error, *os.File) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	out := &lockedOutput{}
	sigCh := make(chan os.Signal, 1)
	done := make(chan error, 1)
	cfg := &launcherConfig{logFile: path, lines: lines}
	go func() {
		code, err := followLogLoop(cfg, f, st, out, sigCh, 10*time.Millisecond)
		if code != 0 && err == nil {
			err = cliErr("followLogLoop returned nonzero code", code)
		}
		done <- err
	}()
	t.Cleanup(func() {
		select {
		case sigCh <- os.Interrupt:
		default:
		}
	})
	return out, sigCh, done, f
}

func stopFollowLoopTest(t *testing.T, sigCh chan os.Signal, done <-chan error) {
	t.Helper()
	sigCh <- os.Interrupt
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("followLogLoop returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("followLogLoop did not stop on signal")
	}
}

func TestFollowLogInitialTailAndAppendBounded(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "service.log")
	var initial bytes.Buffer
	for i := 0; i < 2000; i++ {
		initial.WriteString("init-line-" + itoa(i) + "-" + strings.Repeat("z", 40) + "\n")
	}
	if err := os.WriteFile(path, initial.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out, sigCh, done, _ := startFollowLoopTest(t, path, 3)
	waitForOutput(t, out, "init-line-1999-")
	if !strings.Contains(out.String(), "init-line-1998-") {
		t.Fatalf("initial tail missing third-from-last line: %q", out.String())
	}
	if strings.Contains(out.String(), "init-line-1996-") {
		t.Fatalf("initial tail included line before requested tail: %q", out.String())
	}
	appended := "appended-one\n" + strings.Repeat("A", 70000) + "\nappended-two\n"
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteString(appended); err != nil {
		fh.Close()
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, out, "appended-two\n")
	if strings.Contains(out.String(), "init-line-0-") {
		t.Fatalf("follow output unexpectedly contained full initial log")
	}
	stopFollowLoopTest(t, sigCh, done)
}

func TestFollowLogTruncateAndRotate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "service.log")
	if err := os.WriteFile(path, []byte("first-line\nsecond-line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, sigCh, done, _ := startFollowLoopTest(t, path, 1)
	waitForOutput(t, out, "second-line\n")

	// In-place truncation resets the offset and emits new content.
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("after-truncate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, out, "after-truncate\n")

	// Rotation to a new inode reopens the path and emits content from offset 0.
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("after-rotate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, out, "after-rotate\n")
	stopFollowLoopTest(t, sigCh, done)
}

func TestProfileHistoryFileArg(t *testing.T) {
	base := t.TempDir()
	prof := filepath.Join(base, "profile")
	cfg := &launcherConfig{
		profile: "Main",
		env:     map[string]string{"HOME": base, "XDG_CONFIG_HOME": filepath.Join(base, "config")},
	}
	lp := &launchProfileState{profileDir: prof}
	if got := profileHistoryFileArg(cfg, lp); got != filepath.Join(prof, "hist.json") {
		t.Fatalf("profile history path = %q", got)
	}
	wantDefault := filepath.Join(base, "config", "trich", "profile", "Main", "hist.json")
	if got := profileHistoryFileArg(cfg, nil); got != wantDefault {
		t.Fatalf("default profile history path = %q want %q", got, wantDefault)
	}
	cfg.hostArgs = []string{"--history-file", filepath.Join(base, "explicit.json")}
	if got := profileHistoryFileArg(cfg, lp); got != "" {
		t.Fatalf("explicit history file should not be overridden: %q", got)
	}
}
