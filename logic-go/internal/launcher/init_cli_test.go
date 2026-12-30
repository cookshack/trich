package launcher

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initOracleAvailable(t *testing.T) (string, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable for JS reference parity")
	}
	script := filepath.Join("..", "..", "..", "bin", "trich-init.mjs")
	abs, err := filepath.Abs(script)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(abs); err != nil {
		t.Skipf("JS reference %s unavailable: %v", abs, err)
	}
	return node, abs
}

func initEnvList(home, xdg string) []string {
	return []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + xdg,
		"PATH=" + os.Getenv("PATH"),
	}
}

func runInitGo(t *testing.T, args, env []string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := InitMain(args, env, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func runInitNode(t *testing.T, node, script string, args, env []string) (int, string, string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, append([]string{script}, args...)...)
	cmd.Dir = wd
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("run node oracle: %v", err)
	return 0, "", ""
}

func assertInitOracleParity(t *testing.T, node, script string, name string, args, env []string) {
	t.Helper()
	goCode, goOut, goErr := runInitGo(t, args, env)
	jsCode, jsOut, jsErr := runInitNode(t, node, script, args, env)
	if goCode != jsCode || goOut != jsOut || goErr != jsErr {
		t.Fatalf("%s parity mismatch:\nargs=%q\n go: exit=%d out=%q err=%q\n js: exit=%d out=%q err=%q",
			name, args, goCode, goOut, goErr, jsCode, jsOut, jsErr)
	}
}

func writeInitTestFile(t *testing.T, dir, content string, perm os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, DeclarativeInitFile)
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInitMainBasicAndErrors(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "xdg")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	env := initEnvList(home, xdg)

	code, out, errOut := runInitGo(t, []string{"--help"}, env)
	if code != 0 || !strings.Contains(out, "usage: trich-init [options]") ||
		!strings.Contains(out, "trich-init-input/v1") || errOut != "" {
		t.Fatalf("help: exit=%d out=%q err=%q", code, out, errOut)
	}
	code, out, _ = runInitGo(t, []string{"help"}, env)
	if code != 0 || !strings.Contains(out, "trich-init-input/v1") {
		t.Fatalf("help positional: exit=%d out=%q", code, out)
	}
	code, out, errOut = runInitGo(t, []string{"--profile", "bad", "--help"}, env)
	if code != 0 || out == "" || errOut != "" {
		t.Fatalf("help ignores invalid profile: exit=%d out=%q err=%q", code, out, errOut)
	}

	// Missing init is success with init_missing and creates nothing.
	code, out, errOut = runInitGo(t, []string{"--json"}, env)
	if code != 0 || errOut != "" {
		t.Fatalf("missing init: exit=%d out=%q err=%q", code, out, errOut)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("missing json: %v (%q)", err, out)
	}
	if parsed["schema"] != "trich-init/v1" || parsed["profile"] != "Main" ||
		!strings.HasSuffix(parsed["init_file"].(string), "/trich/profile/Main/init.json") {
		t.Fatalf("missing json fields: %v", parsed)
	}
	if _, err := os.Stat(xdg); !os.IsNotExist(err) {
		t.Fatalf("trich-init created XDG tree: %v", err)
	}
	code, out, errOut = runInitGo(t, []string{"--quiet"}, env)
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("quiet: exit=%d out=%q err=%q", code, out, errOut)
	}
	code, out, _ = runInitGo(t, nil, env)
	if code != 0 || !strings.HasPrefix(out, "profile: Main\ninit: ") ||
		!strings.Contains(out, "warning: init_missing\n") {
		t.Fatalf("human output: exit=%d out=%q", code, out)
	}

	// Argument errors and JSON error mode behavior.
	for _, tc := range []struct {
		args     []string
		wantCode string
		json     bool
		exit     int
	}{
		{[]string{"--bogus"}, "invalid_arguments", false, 2},
		{[]string{"--bogus", "--json"}, "invalid_arguments", true, 2},
		{[]string{"--json=1"}, "invalid_arguments", false, 2},
		{[]string{"--profile"}, "invalid_arguments", false, 2},
		{[]string{"--profile-dir=", "--json"}, "invalid_profile_dir", true, 2},
		{[]string{"--init=", "--json"}, "invalid_init_path", true, 2},
		{[]string{"--profile", "main", "--json"}, "invalid_profile", true, 2},
		{[]string{"--json", "extra"}, "invalid_arguments", true, 2},
		{[]string{"--json", "--", "extra"}, "invalid_arguments", true, 2},
		{[]string{"--", "--json"}, "invalid_arguments", false, 2},
	} {
		code, out, errOut := runInitGo(t, tc.args, env)
		if code != tc.exit || out != "" {
			t.Fatalf("%v: exit=%d out=%q err=%q", tc.args, code, out, errOut)
		}
		if tc.json {
			var payload map[string]any
			if err := json.Unmarshal([]byte(errOut), &payload); err != nil {
				t.Fatalf("%v json error: %v (%q)", tc.args, err, errOut)
			}
			errObj := payload["error"].(map[string]any)
			if payload["schema"] != "trich-init/v1" || errObj["code"] != tc.wantCode {
				t.Fatalf("%v error payload: %s", tc.args, errOut)
			}
		} else if !strings.Contains(errOut, "trich-init: error: "+tc.wantCode+":") ||
			!strings.Contains(errOut, "trich-init: try --help\n") {
			t.Fatalf("%v error text: %q", tc.args, errOut)
		}
	}

	// Minimal valid config and validation error.
	prof := filepath.Join(base, "profile")
	writeInitTestFile(t, prof, `{"schema":"trich-init-input/v1"}`, 0o600)
	code, out, errOut = runInitGo(t, []string{"--profile-dir", prof, "--json"}, env)
	if code != 0 || errOut != "" || !strings.Contains(out, `"schema":"trich-init/v1"`) ||
		strings.Contains(out, "init_missing") {
		t.Fatalf("minimal config: exit=%d out=%q err=%q", code, out, errOut)
	}
	writeInitTestFile(t, prof, `{"schema":"trich-init-input/v1","go":[{"key":"bad key","name":"go x","path":"~"}]}`, 0o600)
	code, out, errOut = runInitGo(t, []string{"--profile-dir", prof, "--json"}, env)
	if code != 2 || out != "" || !strings.Contains(errOut, `"code":"invalid_key"`) {
		t.Fatalf("invalid key: exit=%d out=%q err=%q", code, out, errOut)
	}
}

func TestInitMainMatchesNodeOracle(t *testing.T) {
	node, script := initOracleAvailable(t)
	base := t.TempDir()
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "xdg")
	for _, d := range []string{
		home, xdg,
		filepath.Join(home, "src", "a"), filepath.Join(home, "places", "p0"),
	} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := initEnvList(home, xdg)
	if err := os.WriteFile(filepath.Join(home, "file.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prof := filepath.Join(base, "profile")
	writeInitTestFile(t, prof, `{"schema":"trich-init-input/v1"}`, 0o600)
	richDir := filepath.Join(base, "rich")
	richRaw := `{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 17,
    "core.theme.mode": "light",
    "num.big": 1e21,
    "num.small": 1e-7,
    "fixture.nested": {"z": 9, "a": [1, 2, {"b": true, "c": null}]},
    "unicode.obj": {"\uffe0": 1, "😀": 2, "é": 3, "a": 4, "𐀀": 6},
    "lone.surrogate": "\ud800",
    "escapes": "a\u2028b\u2029c\u0000\u001f\u007f\"\\\n\t\r\b\f"
  },
  "go": [
    {"key": "F1", "name": "go one", "path": "~/src/a"},
    {"key": "C-c t", "name": "go two", "path": "~/src/missing.txt"}
  ],
  "bindings": [
    {"key": "q", "command": "quit", "surfaces": ["processes", "editable", "processes"]},
    {"key": "C-c t", "command": "toggle theme"}
  ],
  "places": [
    {"name": "PlaceA", "path": "~/places/p0", "key": "A-p a"},
    {"name": "NoKey", "path": "~/src/a/"}
  ],
  "commands": [{"name": "cmd open", "path": "~/src/a"}],
  "roots": ["~/src", "~/places", "/tmp/", "~/src"]
}`
	writeInitTestFile(t, richDir, richRaw+` trailing`, 0o600) // invalid JSON first
	writeInitTestFile(t, richDir, richRaw, 0o600)
	errDir := filepath.Join(base, "err")
	writeInitTestFile(t, errDir, `{"schema":"trich-init-input/v1","options":{"deep":[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[1]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]}}`, 0o600)
	surfErr := filepath.Join(base, "surf-err")
	writeInitTestFile(t, surfErr, `{"schema":"trich-init-input/v1","bindings":[{"key":"q","command":"quit","surfaces":["bogus"]}]}`, 0o600)
	symDir := filepath.Join(base, "sym")
	writeInitTestFile(t, symDir, `{"schema":"trich-init-input/v1"}`, 0o600)
	_ = os.Remove(filepath.Join(symDir, DeclarativeInitFile))
	if err := os.Symlink(filepath.Join(prof, DeclarativeInitFile), filepath.Join(symDir, DeclarativeInitFile)); err != nil {
		t.Fatal(err)
	}
	unsafeDir := filepath.Join(base, "unsafe")
	writeInitTestFile(t, unsafeDir, `{"schema":"trich-init-input/v1"}`, 0o600)
	if err := os.Chmod(unsafeDir, 0o777); err != nil {
		t.Fatal(err)
	}
	writableDir := filepath.Join(base, "writable")
	writeInitTestFile(t, writableDir, `{"schema":"trich-init-input/v1"}`, 0o666)

	cases := []struct {
		name string
		args []string
	}{
		{"help", []string{"--help"}},
		{"help-h", []string{"-h"}},
		{"help-positional", []string{"help"}},
		{"help-invalid-profile", []string{"--profile", "bad", "--help"}},
		{"missing-json", []string{"--json"}},
		{"missing-human", nil},
		{"missing-quiet", []string{"--quiet"}},
		{"missing-check-json", []string{"--check", "--json"}},
		{"minimal-json", []string{"--profile-dir", prof, "--json"}},
		{"minimal-human", []string{"--profile-dir", prof}},
		{"minimal-quiet-json", []string{"--profile-dir", prof, "--json", "--quiet"}},
		{"rich-json", []string{"--profile-dir", richDir, "--json"}},
		{"rich-human", []string{"--profile-dir", richDir}},
		{"rich-profile", []string{"--profile", "Work", "--profile-dir", richDir, "--json"}},
		{"rich-init-override", []string{"--profile-dir", prof, "--init", filepath.Join(richDir, DeclarativeInitFile), "--json"}},
		{"missing-init-override", []string{"--init", filepath.Join(prof, "missing.json"), "--json"}},
		{"bad-json", []string{"--profile-dir", errDir, "--json"}},
		{"bad-surfaces", []string{"--profile-dir", surfErr, "--json"}},
		{"symlink-init", []string{"--profile-dir", symDir, "--json"}},
		{"unsafe-dir", []string{"--profile-dir", unsafeDir, "--json"}},
		{"writable-init", []string{"--profile-dir", writableDir, "--json"}},
		{"unknown-option", []string{"--bogus"}},
		{"unknown-option-json", []string{"--bogus", "--json"}},
		{"double-json-eq", []string{"--json=1"}},
		{"missing-profile-val", []string{"--profile"}},
		{"profile-dir-empty", []string{"--profile-dir=", "--json"}},
		{"init-empty", []string{"--init=", "--json"}},
		{"invalid-profile", []string{"--profile", "main", "--json"}},
		{"unexpected-positional", []string{"--json", "extra"}},
		{"double-dash-positional", []string{"--json", "--", "extra"}},
		{"double-dash-json-positional", []string{"--", "--json"}},
	}
	for _, tc := range cases {
		assertInitOracleParity(t, node, script, tc.name, tc.args, env)
	}
}

func setupInitWrapperSandbox(t *testing.T) (root, wrapper, fakeBin, nodeMarker string) {
	t.Helper()
	root = t.TempDir()
	wrapper = filepath.Join(root, "bin", "trich-init")
	if err := os.MkdirAll(filepath.Dir(wrapper), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "bin", "trich-init"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("#!/bin/sh")) {
		t.Fatalf("trich-init wrapper is not a POSIX sh wrapper")
	}
	if bytes.Contains(data, []byte("exec node")) || bytes.Contains(data, []byte("trich-init.mjs")) {
		t.Fatalf("trich-init wrapper still references node/mjs")
	}
	if err := os.WriteFile(wrapper, data, 0o755); err != nil {
		t.Fatal(err)
	}
	logic := filepath.Join(root, "logic-go")
	if err := os.MkdirAll(filepath.Join(logic, ".build"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(logic, "cmd", "trich-init"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for path, body := range map[string]string{
		filepath.Join(logic, "go.mod"):                       "module trich\n\ngo 1.27\n",
		filepath.Join(logic, "Makefile"):                     "all:\n",
		filepath.Join(logic, "cmd", "trich-init", "main.go"): "package main\nfunc main() {}\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	fakeBin = filepath.Join(root, "fake-bin")
	if err := os.MkdirAll(fakeBin, 0o700); err != nil {
		t.Fatal(err)
	}
	nodeMarker = filepath.Join(root, "node-was-spawned")
	node := filepath.Join(fakeBin, "node")
	nodeScript := "#!/bin/sh\nprintf 'spawned\\n' >> \"$NODE_MARKER\"\nexit 99\n"
	if err := os.WriteFile(node, []byte(nodeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, wrapper, fakeBin, nodeMarker
}

func TestInitWrapperExecsFreshBinaryWithoutNode(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupInitWrapperSandbox(t)
	bin := filepath.Join(root, "logic-go", ".build", "trich-init")
	script := "#!/bin/sh\nprintf 'arg=%s\\n' \"$@\"\nexit 7\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(24 * time.Hour)
	if err := os.Chtimes(bin, future, future); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper, "alpha", "two words")
	cmd.Env = []string{
		"PATH=" + fakeBin + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + os.Getenv("HOME"),
		"NODE_MARKER=" + nodeMarker,
		"GO=/nonexistent/go",
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		t.Fatal("wrapper did not preserve non-zero exit code")
	}
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 7 {
		t.Fatalf("exit = %v, want 7 (stderr=%q)", err, errBuf.String())
	}
	if out.String() != "arg=alpha\narg=two words\n" {
		t.Fatalf("stdout = %q", out.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", errBuf.String())
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("trich-init wrapper spawned fake node")
	}
	// No Go toolchain + missing binary fails clearly and never invokes node.
	if err := os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command(wrapper, "--help")
	cmd.Env = []string{
		"PATH=" + fakeBin + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + os.Getenv("HOME"),
		"NODE_MARKER=" + nodeMarker,
		"GO=/nonexistent/go",
	}
	errBuf.Reset()
	cmd.Stderr = &errBuf
	err = cmd.Run()
	if err == nil {
		t.Fatal("wrapper succeeded without Go toolchain")
	}
	ee, ok = err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 {
		t.Fatalf("missing Go exit = %v, want 2 (stderr=%q)", err, errBuf.String())
	}
	for _, needle := range []string{"Go init CLI binary is stale/missing", "GO=/nonexistent/go", "make -C logic-go build"} {
		if !strings.Contains(errBuf.String(), needle) {
			t.Fatalf("missing Go stderr missing %q: %q", needle, errBuf.String())
		}
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("trich-init wrapper no-toolchain path spawned fake node")
	}
}
