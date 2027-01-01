package contextscli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func contextsOraclePaths(t *testing.T) (string, string, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable for JS reference parity")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(repoRoot, "bin", "trich-contexts.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Skipf("JS reference %s unavailable: %v", script, err)
	}
	return node, script, repoRoot
}

func mergeEnv(base []string, extra []string) []string {
	m := map[string]string{}
	order := []string{}
	set := func(kv string) {
		idx := strings.IndexByte(kv, '=')
		if idx < 0 {
			return
		}
		key := kv[:idx]
		if _, ok := m[key]; !ok {
			order = append(order, key)
		}
		m[key] = kv[idx+1:]
	}
	for _, kv := range base {
		set(kv)
	}
	for _, kv := range extra {
		set(kv)
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, k+"="+m[k])
	}
	return out
}

func runContextsGo(t *testing.T, args, env []string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Main(append([]string{"trich-contexts"}, args...), env, &bytes.Buffer{}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func runContextsNode(t *testing.T, node, script string, args, env []string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(node, append([]string{script}, args...)...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("run node oracle: %v", err)
	return 0, "", ""
}

func assertContextsParity(t *testing.T, node, script, name string, args, env []string) (string, string) {
	t.Helper()
	goCode, goOut, goErr := runContextsGo(t, args, env)
	jsCode, jsOut, jsErr := runContextsNode(t, node, script, args, env)
	if goCode != jsCode || goOut != jsOut || goErr != jsErr {
		t.Fatalf("%s parity mismatch:\nargs=%q\n go: exit=%d out=%q err=%q\n js: exit=%d out=%q err=%q",
			name, args, goCode, goOut, goErr, jsCode, jsOut, jsErr)
	}
	return goOut, goErr
}

func writeCtxFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func mkdirCtx(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Mkdir(path, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

type contextsFixture struct {
	tmp           string
	root          string
	live          string
	stale         string
	stopped       string
	badSock       string
	linkRoot      string
	fixture       string
	sentinel      string
	metaSecret    string
	managedSecret string
	closeLive     func()
}

func buildContextsFixture(t *testing.T) contextsFixture {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	mkdirCtx(t, home, 0o700)
	root := filepath.Join(tmp, "root")
	mkdirCtx(t, root, 0o700)
	fx := contextsFixture{
		tmp: tmp, root: root, sentinel: "ctx-test-token-sentinel",
		metaSecret: "ctx-test-meta-secret", managedSecret: "ctx-test-managed-secret",
	}
	live := filepath.Join(root, "session")
	stale := filepath.Join(root, "old")
	stopped := filepath.Join(root, "stopped")
	badSock := filepath.Join(root, "bad-socket")
	linkRoot := filepath.Join(tmp, "root-link")
	fx.live, fx.stale, fx.stopped, fx.badSock, fx.linkRoot = live, stale, stopped, badSock, linkRoot
	fixtureFile := filepath.Join(root, "fixture.events.jsonl")
	fx.fixture = fixtureFile
	writeCtxFile(t, fixtureFile, `{"events":[]}`+"\n", 0o600)

	// Live runtime with Unix socket (no pid file -> live + pid missing note).
	mkdirCtx(t, live, 0o700)
	writeCtxFile(t, filepath.Join(live, "token"), fx.sentinel, 0o600)
	writeCtxFile(t, filepath.Join(live, "restore.json"), `{"version":1,"context_id":"live-ctx"}`+"\n", 0o600)
	writeCtxFile(t, filepath.Join(live, "service.log"), "live log\n", 0o600)
	argvLive, _ := json.Marshal([]string{
		"/home/matt/src/trich/logic-go/trich-service",
		"--service", "socket", "--runtime-dir", live,
		"--role", "command", "--context-id", "live-ctx",
		"--restore-file", filepath.Join(live, "restore.json"),
		"--opencode-fixture", fixtureFile,
	})
	writeCtxFile(t, filepath.Join(live, "service.argv"), string(argvLive)+"\n", 0o600)
	listener, err := net.Listen("unix", filepath.Join(live, "context.sock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(live, "context.sock"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	fx.closeLive = func() {
		close(done)
		_ = listener.Close()
	}
	t.Cleanup(func() {
		fx.closeLive()
	})

	// Stale runtime: dead socket leftover + pid + argv with credential URL.
	mkdirCtx(t, stale, 0o700)
	staleListener, err := net.Listen("unix", filepath.Join(stale, "context.sock"))
	if err != nil {
		t.Fatal(err)
	}
	_ = staleListener.Close()
	writeCtxFile(t, filepath.Join(stale, "service.pid"), "9999999\n", 0o600)
	writeCtxFile(t, filepath.Join(stale, "restore.json"), `{"version":1,"context_id":"stale-ctx"}`+"\n", 0o600)
	writeCtxFile(t, filepath.Join(stale, "service.log"), "old log line\n", 0o600)
	argvStale, _ := json.Marshal([]string{
		"/home/matt/src/trich/logic-go/trich-service",
		"--service", "socket", "--runtime-dir", stale,
		"--role", "command", "--context-id", "stale-ctx",
		"--restore-file", filepath.Join(stale, "restore.json"),
		"--opencode-url", "http://alice:" + fx.sentinel + "@127.0.0.1:4096/session",
		"--opencode-token-env", "TRICH_OPENCODE_TOKEN",
	})
	writeCtxFile(t, filepath.Join(stale, "service.argv"), string(argvStale)+"\n", 0o600)

	// Stopped runtime with managed configs and opencode metadata.
	mkdirCtx(t, stopped, 0o700)
	writeCtxFile(t, filepath.Join(stopped, "restore.json"), `{"version":1,"context_id":"stopped-ctx"}`+"\n", 0o600)
	writeCtxFile(t, filepath.Join(stopped, "service.log"), "stopped log line\n", 0o600)
	profileCfg := `{
  "schema": "trich-init/v1",
  "profile": "Main",
  "options": {
    "core.fontSize": 19,
    "auth.secret": "` + fx.managedSecret + `"
  },
  "commands": [{"name":"go alpha","kind":"go","path":"a.txt"}],
  "bindings": [{"key":"C-c a","command":"go alpha"},{"key":"C-c n","command":"go notes"}],
  "places": [{"name":"Notes","path":"notes"}],
  "roots": ["/work/live-project", "/work/` + fx.managedSecret + `"],
  "warnings": [{"code":"init_missing"}]
}
`
	writeCtxFile(t, filepath.Join(stopped, "profile-config.json"), profileCfg, 0o600)
	mountsCfg := `[
  "~/src/extra-str",
  {"path": "/work/` + fx.managedSecret + `-disabled", "value": 0},
  {"path": "/work/` + fx.managedSecret + `-ro", "ro": 1, "value": 1},
  {"path": "/work/disabled-ro-` + fx.managedSecret + `", "ro": true, "value": 0}
]` + "\n"
	writeCtxFile(t, filepath.Join(stopped, "opencode-mounts-extra.json"), mountsCfg, 0o600)
	mkdirCtx(t, filepath.Join(stopped, "opencode"), 0o700)
	mkdirCtx(t, filepath.Join(stopped, "opencode", "buffers"), 0o700)
	authSentinel := filepath.Join(tmp, "auth-sentinel.json")
	writeCtxFile(t, authSentinel, fx.metaSecret, 0o600)
	validDir := filepath.Join(stopped, "opencode", "buffers", "valid-buf")
	mkdirCtx(t, validDir, 0o700)
	writeCtxFile(t, filepath.Join(validDir, "password"), fx.metaSecret, 0o600)
	writeCtxFile(t, filepath.Join(validDir, "auth-placeholder.json"), fx.metaSecret, 0o600)
	validServer := map[string]any{
		"schema": "trich-opencode-buffer/v1", "url": "http://127.0.0.1:4096",
		"port": 4096, "pid": 12346,
		"container":    "trich-opencode-stopped-ctx-valid-buf-abc123",
		"container_id": "stoppedcontainerid456", "runtime": "docker",
		"context": "stopped-ctx", "work": "/work/stopped-project",
		"worktree":     "/home/matt/worktrees/stopped-ws",
		"worktree_dir": "/home/matt/worktrees/stopped-ws",
		"data_dir":     filepath.Join(validDir, "data"),
		"auth_path":    authSentinel, "home": "/home/matt",
		"buffer_id": "valid-buf", "buffer": "valid-buf",
		"workspace_id": "ws-1", "workspace": "ws-1",
		"image": "opencode-bred", "version": "1.2.3",
		"mounts": []any{
			map[string]any{"path": "/work/stopped-extra", "ro": 1},
			map[string]any{"path": "/work/stopped-project", "ro": 0},
		},
		"selected_mounts": []string{"/work/stopped-extra", "/work/stopped-project"},
		"password_file":   filepath.Join(validDir, "password"),
		"secret_payload":  fx.metaSecret,
	}
	validJSON, _ := json.MarshalIndent(validServer, "", "  ")
	writeCtxFile(t, filepath.Join(validDir, "server.json"), string(validJSON)+"\n", 0o600)

	malformedDir := filepath.Join(stopped, "opencode", "buffers", "malformed-json")
	mkdirCtx(t, malformedDir, 0o700)
	writeCtxFile(t, filepath.Join(malformedDir, "server.json"), `{"broken":"`+fx.metaSecret, 0o600)

	wrongModeDir := filepath.Join(stopped, "opencode", "buffers", "wrong-mode")
	mkdirCtx(t, wrongModeDir, 0o700)
	writeCtxFile(t, filepath.Join(wrongModeDir, "server.json"),
		`{"schema":"trich-opencode-buffer/v1","url":"http://127.0.0.1:4096","port":4096,"pid":1,"container":"wrong-mode-container","runtime":"docker","work":"/work/x","context":"ctx","image":"img","version":"1","buffer_id":"wrong-mode","workspace_id":"wrong-mode"}`+"\n", 0o644)

	missingDir := filepath.Join(stopped, "opencode", "buffers", "missing-meta")
	mkdirCtx(t, missingDir, 0o700)

	tooLargeDir := filepath.Join(stopped, "opencode", "buffers", "too-large")
	mkdirCtx(t, tooLargeDir, 0o700)
	writeCtxFile(t, filepath.Join(tooLargeDir, "server.json"), strings.Repeat("x", 65537), 0o600)

	legacyServer := map[string]any{
		"url": "http://127.0.0.1:4097", "port": 4097, "pid": 12347,
		"container": "trich-opencode-stopped-ctx-legacy-abc",
		"runtime":   "podman", "work": "/work/stopped-project",
		"context": "stopped-ctx", "image": "opencode-bred", "version": "0.9.0",
		"secret_payload": fx.metaSecret,
	}
	legacyJSON, _ := json.MarshalIndent(legacyServer, "", "  ")
	writeCtxFile(t, filepath.Join(stopped, "opencode", "server.json"), string(legacyJSON)+"\n", 0o600)

	// Bad socket artifact runtime.
	mkdirCtx(t, badSock, 0o700)
	writeCtxFile(t, filepath.Join(badSock, "context.sock"), "not a socket\n", 0o600)

	// Symlink entry in scan root.
	if err := os.Symlink(live, filepath.Join(root, "link-runtime")); err != nil {
		t.Fatal(err)
	}
	// Symlink scan root for fatal path test.
	if err := os.Symlink(root, linkRoot); err != nil {
		t.Fatal(err)
	}
	// Not a runtime dir (ignored).
	notRuntime := filepath.Join(root, "not-a-runtime")
	mkdirCtx(t, notRuntime, 0o700)
	writeCtxFile(t, filepath.Join(notRuntime, "notes.txt"), "not a runtime\n", 0o600)
	return fx
}

func TestContextsParityWithNodeOracle(t *testing.T) {
	node, script, repoRoot := contextsOraclePaths(t)
	fx := buildContextsFixture(t)
	baseEnv := mergeEnv(os.Environ(), []string{
		"HOME=" + filepath.Join(fx.tmp, "home"),
		"TRICH_CONTEXTS_ROOT=" + repoRoot,
		"TRICH_OPENCODE_TOKEN=ctx-test-token-sentinel",
	})
	missingRoot := filepath.Join(fx.tmp, "missing-root")
	missingRuntime := filepath.Join(fx.tmp, "missing-runtime")

	jsonOut, _ := assertContextsParity(t, node, script, "help", []string{"--help"}, baseEnv)
	if !strings.Contains(jsonOut, "usage: trich-contexts [options]") ||
		!strings.Contains(jsonOut, filepath.Join(repoRoot, "out")) {
		t.Fatalf("help output mismatch: %q", jsonOut)
	}
	_, _ = assertContextsParity(t, node, script, "help-h", []string{"-h"}, baseEnv)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"unknown-option", []string{"--bogus"}},
		{"unexpected-arg", []string{"something"}},
		{"missing-root-value", []string{"--root"}},
		{"runtime-twice", []string{"--runtime", fx.live, "--runtime", fx.stopped}},
		{"root-and-runtime", []string{"--root", fx.root, "--runtime", fx.live}},
		{"help-with-bogus", []string{"--bogus", "--help"}},
	} {
		_, _ = assertContextsParity(t, node, script, tc.name, tc.args, baseEnv)
	}
	fullJSON, _ := assertContextsParity(t, node, script, "full-json",
		[]string{"--root", fx.root, "--json"}, baseEnv)
	for _, secret := range []string{fx.sentinel, fx.metaSecret, fx.managedSecret, "wrong-mode-container"} {
		if strings.Contains(fullJSON, secret) {
			t.Fatalf("secret %q leaked in JSON output", secret)
		}
	}
	if !strings.Contains(fullJSON, `"schema": "trich-contexts/v1"`) ||
		!strings.Contains(fullJSON, `"state": "live"`) ||
		!strings.Contains(fullJSON, `"state": "stale"`) ||
		!strings.Contains(fullJSON, `"state": "stopped"`) ||
		!strings.Contains(fullJSON, `"state": "invalid"`) {
		t.Fatalf("expected states missing from JSON: %s", fullJSON)
	}
	if !strings.Contains(fullJSON, "http://redacted@127.0.0.1:4096/session") {
		t.Fatalf("credential URL not redacted in JSON: %s", fullJSON)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(fullJSON), &parsed); err != nil {
		t.Fatalf("invalid Go JSON: %v", err)
	}
	fullHuman, _ := assertContextsParity(t, node, script, "full-human", []string{"--root", fx.root}, baseEnv)
	for _, secret := range []string{fx.sentinel, fx.metaSecret, fx.managedSecret} {
		if strings.Contains(fullHuman, secret) {
			t.Fatalf("secret %q leaked in human output", secret)
		}
	}
	_, _ = assertContextsParity(t, node, script, "live-json", []string{"--root", fx.root, "--live", "--json"}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "live-human", []string{"--root", fx.root, "--live"}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "runtime-json", []string{"--runtime", fx.stopped, "--json"}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "runtime-human", []string{"--runtime", fx.stopped}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "runtime-live-json", []string{"--runtime", fx.live, "--live", "--json"}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "missing-root-json", []string{"--root", missingRoot, "--json"}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "missing-root-human", []string{"--root", missingRoot}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "missing-runtime-json", []string{"--runtime", missingRuntime, "--json"}, baseEnv)
	_, _ = assertContextsParity(t, node, script, "symlink-root", []string{"--root", fx.linkRoot, "--json"}, baseEnv)
}

func TestContextsWrapperNoNodeAndOptions(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(repoRoot, "bin", "trich-contexts")
	data, err := os.ReadFile(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("#!/bin/sh")) {
		t.Fatalf("trich-contexts wrapper is not a POSIX sh script")
	}
	if bytes.Contains(data, []byte("trich-contexts.mjs")) && bytes.Contains(data, []byte("exec node")) {
		t.Fatalf("wrapper invokes node/reference mjs")
	}
	// --help through the wrapper with a poisoned node on PATH must not spawn it.
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(fakeBin, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(tmp, "node-spawned")
	fakeNode := filepath.Join(fakeBin, "node")
	if err := os.WriteFile(fakeNode, []byte("#!/bin/sh\nprintf spawned >> \"$NODE_MARKER\"\nexit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper, "--help")
	cmd.Env = mergeEnv(os.Environ(), []string{
		"PATH=" + fakeBin + ":" + os.Getenv("PATH"),
		"NODE_MARKER=" + marker,
	})
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("wrapper --help failed: %v (stderr=%q)", err, errBuf.String())
	}
	if !strings.Contains(out.String(), "usage: trich-contexts") {
		t.Fatalf("wrapper --help output = %q", out.String())
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("trich-contexts wrapper spawned fake node")
	}
	if errBuf.Len() != 0 {
		t.Fatalf("wrapper --help stderr = %q", errBuf.String())
	}
}

func TestContextsInvalidJSONArgsAndHelpers(t *testing.T) {
	// Direct unit coverage for helper semantics independent of Node.
	if got := redactURL(strPtr("")); got == nil || *got != "" {
		t.Fatalf("empty URL: got %v", got)
	}
	if got := redactURL(nil); got != nil {
		t.Fatalf("nil URL: got %v", got)
	}
	if got := redactURL(strPtr("http://127.0.0.1:4096/session")); got == nil ||
		*got != "http://127.0.0.1:4096/session" {
		t.Fatalf("loopback URL changed: %v", got)
	}
	if !validManagedMountPath("/work/x", map[string]string{"HOME": "/home/matt"}) {
		t.Fatal("valid mount path rejected")
	}
	for _, bad := range []any{"/", "relative", "/work/../x", "/work:a", "", 123} {
		if validManagedMountPath(bad, map[string]string{"HOME": "/home/matt"}) {
			t.Fatalf("invalid mount path accepted: %v", bad)
		}
	}
	if got := fmt.Sprintf("%v", parseArgvText("[]")); got != "{true [] }" {
		t.Fatalf("argv empty array: %v", parseArgvText("[]"))
	}
	if parseArgvText("").ok || parseArgvText("[1]").ok || parseArgvText("{").ok {
		t.Fatal("invalid argv accepted")
	}
}

func strPtr(s string) *string { return &s }
