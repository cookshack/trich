package launcher

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func sessionTestRuntime(t *testing.T, token string) (runtime, socketPath, tokenPath string) {
	t.Helper()
	root := t.TempDir()
	runtime = filepath.Join(root, "runtime")
	if err := os.Mkdir(runtime, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(runtime, 0o700); err != nil {
		t.Fatal(err)
	}
	socketPath = filepath.Join(runtime, "context.sock")
	tokenPath = filepath.Join(runtime, "token")
	if err := os.WriteFile(tokenPath, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tokenPath, 0o600); err != nil {
		t.Fatal(err)
	}
	return runtime, socketPath, tokenPath
}

func sessionTestListen(t *testing.T, socketPath string) net.Listener {
	t.Helper()
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		ln.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func sessionTestServe(t *testing.T, ln net.Listener, handle func(req map[string]any) (map[string]any, bool)) {
	t.Helper()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				rd := bufio.NewReader(c)
				for {
					line, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					trimmed := strings.TrimSpace(line)
					if trimmed == "" {
						continue
					}
					var req map[string]any
					if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
						return
					}
					resp, closeAfter := handle(req)
					if resp != nil {
						raw, err := json.Marshal(resp)
						if err != nil {
							return
						}
						if _, err := c.Write(append(raw, '\n')); err != nil {
							return
						}
					}
					if closeAfter {
						return
					}
				}
			}(conn)
		}
	}()
}

func sessionTestRun(args []string, env []string) (int, string, string) {
	var out, errBuf bytes.Buffer
	code := SessionMain(args, env, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func sessionTestResponse(id any, fields map[string]any) map[string]any {
	resp := map[string]any{"v": 1, "type": "response", "id": id}
	for k, v := range fields {
		resp[k] = v
	}
	return resp
}

func TestSessionCLIStatusSaveHumanJSONAndRedaction(t *testing.T) {
	token := "session-token-sentinel-status-save-1234567890"
	runtime, socketPath, _ := sessionTestRuntime(t, token)
	ln := sessionTestListen(t, socketPath)
	var mu sync.Mutex
	helloSeen := 0
	sessionTestServe(t, ln, func(req map[string]any) (map[string]any, bool) {
		switch req["op"] {
		case "hello":
			if req["token"] != token || req["role"] != "command" ||
				req["protocol"] != "trich-context" || req["protocol_version"] != float64(1) {
				return sessionTestResponse(req["id"], map[string]any{
					"ok": false, "code": "auth_failed", "error": "bad hello " + token,
				}), true
			}
			mu.Lock()
			helloSeen++
			mu.Unlock()
			return sessionTestResponse(req["id"], map[string]any{"ok": true}), false
		case "lifecycle":
			return sessionTestResponse(req["id"], map[string]any{
				"ok":               true,
				"lifecycle":        "running",
				"context_id":       "ctx-demo",
				"role":             "command",
				"subscribers":      2,
				"restore_file":     "/tmp/restore-" + token + ".json",
				"restore_loaded":   false,
				"reattach_pending": []any{"view-1", "prefix-" + token, token},
			}), false
		case "restore-save":
			return sessionTestResponse(req["id"], map[string]any{
				"ok":           true,
				"restore_file": "/tmp/restore-" + token + ".json",
				"bytes":        42,
				"buffers":      2,
				"views":        3,
				"focus":        nil,
			}), false
		}
		return nil, true
	})

	code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--json", "status"}, nil)
	if code != 0 || errOut != "" {
		t.Fatalf("status json exit=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, token) || strings.Contains(errOut, token) {
		t.Fatalf("token leaked in status output: %q", out)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status json parse: %v (%q)", err, out)
	}
	if st["ok"] != true || st["lifecycle"] != "running" || st["context_id"] != "ctx-demo" ||
		st["role"] != "command" || st["subscribers"] != float64(2) ||
		st["restore_file"] != "/tmp/restore-[redacted].json" || st["restore_loaded"] != false {
		t.Fatalf("status fields mismatch: %v", st)
	}
	pending, ok := st["reattach_pending"].([]any)
	if !ok || len(pending) != 3 || pending[0] != "view-1" ||
		pending[1] != "prefix-[redacted]" || pending[2] != "[redacted]" {
		t.Fatalf("status reattach_pending mismatch: %#v", st["reattach_pending"])
	}

	code, out, errOut = sessionTestRun([]string{"--runtime", runtime, "status"}, nil)
	if code != 0 || errOut != "" {
		t.Fatalf("status human exit=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, token) {
		t.Fatalf("token leaked in human status: %q", out)
	}
	for _, want := range []string{
		"ok: true\n",
		"lifecycle: running\n",
		"context_id: ctx-demo\n",
		"role: command\n",
		"subscribers: 2\n",
		"restore_file: /tmp/restore-[redacted].json\n",
		"restore_loaded: false\n",
		"reattach_pending: view-1,prefix-[redacted],[redacted]\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("human status missing %q: %q", want, out)
		}
	}

	code, out, errOut = sessionTestRun([]string{"--runtime", runtime, "--json", "save-restore"}, nil)
	if code != 0 || errOut != "" {
		t.Fatalf("save json exit=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, token) {
		t.Fatalf("token leaked in save output: %q", out)
	}
	var save map[string]any
	if err := json.Unmarshal([]byte(out), &save); err != nil {
		t.Fatalf("save json parse: %v (%q)", err, out)
	}
	if save["ok"] != true || save["restore_file"] != "/tmp/restore-[redacted].json" ||
		save["bytes"] != float64(42) || save["buffers"] != float64(2) ||
		save["views"] != float64(3) {
		t.Fatalf("save fields mismatch: %v", save)
	}
	if focus, present := save["focus"]; !present || focus != nil {
		t.Fatalf("save focus want explicit null, got present=%v value=%#v", present, focus)
	}

	code, out, errOut = sessionTestRun([]string{"--runtime", runtime, "save"}, nil)
	if code != 0 || errOut != "" {
		t.Fatalf("save human exit=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{
		"ok: true\n",
		"restore_file: /tmp/restore-[redacted].json\n",
		"bytes: 42\n",
		"buffers: 2\n",
		"views: 3\n",
		"focus: -\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("human save missing %q: %q", want, out)
		}
	}
	mu.Lock()
	if helloSeen != 4 {
		t.Fatalf("hello count = %d, want 4", helloSeen)
	}
	mu.Unlock()
}

func TestSessionCLIHelloFailureAndServiceRejection(t *testing.T) {
	t.Run("hello failure", func(t *testing.T) {
		token := "session-token-hello-fail-sentinel"
		runtime, socketPath, _ := sessionTestRuntime(t, token)
		ln := sessionTestListen(t, socketPath)
		sessionTestServe(t, ln, func(req map[string]any) (map[string]any, bool) {
			return sessionTestResponse(req["id"], map[string]any{
				"ok": false, "code": "auth_failed", "error": "denied " + token,
			}), true
		})
		code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--json", "status"}, nil)
		if code != 2 {
			t.Fatalf("exit = %d, want 2 (stderr=%q)", code, errOut)
		}
		if strings.Contains(out, token) || strings.Contains(errOut, token) {
			t.Fatalf("token leaked: out=%q err=%q", out, errOut)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(out), &obj); err != nil {
			t.Fatalf("stdout not JSON: %v (%q)", err, out)
		}
		if obj["ok"] != false || obj["code"] != "auth_failed" || obj["error"] != "denied [redacted]" {
			t.Fatalf("error JSON mismatch: %v", obj)
		}
		if !strings.Contains(errOut, "trich-session: auth_failed: denied [redacted]") {
			t.Fatalf("stderr mismatch: %q", errOut)
		}
	})

	t.Run("service rejection", func(t *testing.T) {
		token := "session-token-reject-sentinel"
		runtime, socketPath, _ := sessionTestRuntime(t, token)
		ln := sessionTestListen(t, socketPath)
		sessionTestServe(t, ln, func(req map[string]any) (map[string]any, bool) {
			if req["op"] == "hello" {
				return sessionTestResponse(req["id"], map[string]any{"ok": true}), false
			}
			return sessionTestResponse(req["id"], map[string]any{
				"ok": false, "code": "restore_unconfigured", "error": "cannot save " + token,
			}), false
		})
		code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--json", "save"}, nil)
		if code != 3 {
			t.Fatalf("exit = %d, want 3 (stderr=%q)", code, errOut)
		}
		if strings.Contains(out, token) || strings.Contains(errOut, token) {
			t.Fatalf("token leaked: out=%q err=%q", out, errOut)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(out), &obj); err != nil {
			t.Fatalf("stdout not JSON: %v (%q)", err, out)
		}
		if obj["ok"] != false || obj["code"] != "restore_unconfigured" ||
			obj["error"] != "cannot save [redacted]" {
			t.Fatalf("error JSON mismatch: %v", obj)
		}
	})
}

func TestSessionCLITransportTimeout(t *testing.T) {
	token := "session-token-timeout-sentinel"
	runtime, socketPath, _ := sessionTestRuntime(t, token)
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		ln.Close()
		t.Fatal(err)
	}
	done := make(chan struct{})
	var mu sync.Mutex
	var accepted net.Conn
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		mu.Lock()
		accepted = conn
		mu.Unlock()
		_, _ = bufio.NewReader(conn).ReadString('\n')
		<-done
	}()
	t.Cleanup(func() {
		close(done)
		_ = ln.Close()
		mu.Lock()
		if accepted != nil {
			_ = accepted.Close()
		}
		mu.Unlock()
	})
	start := time.Now()
	code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--timeout", "120", "--json", "status"}, nil)
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (out=%q err=%q)", code, out, errOut)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
	if strings.Contains(out, token) || strings.Contains(errOut, token) {
		t.Fatalf("token leaked: out=%q err=%q", out, errOut)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		t.Fatalf("stdout not JSON: %v (%q)", err, out)
	}
	if obj["ok"] != false || obj["code"] != "transport_error" ||
		!strings.Contains(obj["error"].(string), "timeout") {
		t.Fatalf("timeout JSON mismatch: %v", obj)
	}
	if !strings.Contains(errOut, "trich-session: transport_error:") ||
		!strings.Contains(errOut, "timeout") {
		t.Fatalf("timeout stderr mismatch: %q", errOut)
	}
}

func TestSessionCLIQuitWaitsForCleanup(t *testing.T) {
	token := "session-token-quit-sentinel"
	runtime, socketPath, tokenPath := sessionTestRuntime(t, token)
	ln := sessionTestListen(t, socketPath)
	sessionTestServe(t, ln, func(req map[string]any) (map[string]any, bool) {
		if req["op"] == "hello" {
			return sessionTestResponse(req["id"], map[string]any{"ok": true}), false
		}
		if req["op"] != "lifecycle" || req["action"] != "quit" {
			return nil, true
		}
		_ = os.Remove(socketPath)
		_ = os.Remove(tokenPath)
		return sessionTestResponse(req["id"], map[string]any{
			"ok": true, "lifecycle": "quitting", "quitting": true,
		}), true
	})
	code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--json", "quit"}, nil)
	if code != 0 || errOut != "" {
		t.Fatalf("quit exit=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, token) {
		t.Fatalf("token leaked in quit output: %q", out)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		t.Fatalf("quit JSON parse: %v (%q)", err, out)
	}
	if obj["ok"] != true || obj["lifecycle"] != "quitting" || obj["quitting"] != true {
		t.Fatalf("quit JSON mismatch: %v", obj)
	}
	if _, err := os.Lstat(socketPath); !os.IsNotExist(err) {
		t.Fatalf("socket still exists after quit: %v", err)
	}
	if _, err := os.Lstat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("token still exists after quit: %v", err)
	}
}

func TestSessionCLIUsageErrorsHelpAndTokenSafety(t *testing.T) {
	root := filepath.Join(t.TempDir(), "trich-root")
	env := []string{"TRICH_SESSION_ROOT=" + root}
	code, out, errOut := sessionTestRun([]string{"--help"}, env)
	if code != 0 || errOut != "" {
		t.Fatalf("--help exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "usage: trich-session") ||
		!strings.Contains(out, "--runtime") ||
		!strings.Contains(out, "save-restore") ||
		!strings.Contains(out, "(default: "+root+"/out/session)") ||
		!strings.Contains(out, "--timeout MS") {
		t.Fatalf("--help missing fields: %q", out)
	}

	cases := []struct {
		args []string
		want string
	}{
		{nil, "missing command"},
		{[]string{"--bogus"}, "unknown option: --bogus"},
		{[]string{"--timeout", "0", "status"}, "--timeout must be >= 1"},
		{[]string{"--timeout", "abc", "status"}, "--timeout must be a positive integer"},
		{[]string{"--json=1", "status"}, "--json takes no value"},
		{[]string{"--runtime"}, "missing value for --runtime"},
		{[]string{"--runtime", "", "status"}, "--runtime requires a non-empty value"},
		{[]string{"--runtime", "/x", "--socket", "/y", "--token-file", "/z", "status"},
			"--runtime cannot be combined"},
		{[]string{"--socket", "/x", "status"}, "--socket needs --token-file or --token-env"},
		{[]string{"--token-file", "/x", "status"}, "--token-file needs --socket"},
		{[]string{"--socket", "/x", "--token-file", "/a", "--token-env", "B", "status"},
			"choose one of --token-file or --token-env"},
		{[]string{"nope"}, "unknown command: nope"},
		{[]string{"status", "extra"}, "unexpected argument: extra"},
	}
	for _, tc := range cases {
		code, out, errOut := sessionTestRun(tc.args, env)
		if code != 2 {
			t.Fatalf("args %v exit=%d want 2 (out=%q err=%q)", tc.args, code, out, errOut)
		}
		if out != "" {
			t.Fatalf("args %v unexpected stdout %q", tc.args, out)
		}
		if !strings.Contains(errOut, "trich-session: usage_error: "+tc.want) {
			t.Fatalf("args %v stderr=%q want %q", tc.args, errOut, tc.want)
		}
	}

	code, out, errOut = sessionTestRun([]string{"--json", "--runtime", "/x", "--socket", "/y", "status"}, env)
	if code != 2 {
		t.Fatalf("json usage error exit=%d want 2", code)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		t.Fatalf("usage JSON parse: %v (%q)", err, out)
	}
	if obj["ok"] != false || obj["code"] != "usage_error" ||
		!strings.Contains(obj["error"].(string), "--runtime cannot be combined") {
		t.Fatalf("usage JSON mismatch: %v", obj)
	}
	if !strings.Contains(errOut, "trich-session: usage_error:") {
		t.Fatalf("usage stderr missing prefix: %q", errOut)
	}
}

func TestSessionCLITokenAndRuntimeRefusals(t *testing.T) {
	token := "session-token-refusal-sentinel"
	t.Run("symlink token", func(t *testing.T) {
		runtime, socketPath, tokenPath := sessionTestRuntime(t, token)
		ln := sessionTestListen(t, socketPath)
		t.Cleanup(func() { _ = ln.Close() })
		sessionTestServe(t, ln, func(req map[string]any) (map[string]any, bool) {
			t.Errorf("service received request despite invalid token: %v", req)
			return nil, true
		})
		link := filepath.Join(runtime, "token-link")
		if err := os.Symlink(tokenPath, link); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(tokenPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(link, tokenPath); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--json", "status"}, nil)
		if code != 2 || !strings.Contains(errOut, "symlink") || !strings.Contains(out, `"token_invalid"`) {
			t.Fatalf("symlink token exit=%d out=%q err=%q", code, out, errOut)
		}
		if strings.Contains(out, token) || strings.Contains(errOut, token) {
			t.Fatal("token leaked in symlink refusal")
		}
	})
	t.Run("world readable token", func(t *testing.T) {
		runtime, socketPath, tokenPath := sessionTestRuntime(t, token)
		ln := sessionTestListen(t, socketPath)
		t.Cleanup(func() { _ = ln.Close() })
		sessionTestServe(t, ln, func(req map[string]any) (map[string]any, bool) {
			t.Errorf("service received request despite unsafe token mode: %v", req)
			return nil, true
		})
		if err := os.Chmod(tokenPath, 0o644); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--json", "status"}, nil)
		if code != 2 || !strings.Contains(out, `"token_invalid"`) ||
			!strings.Contains(errOut, "permissions") || !strings.Contains(errOut, "0600") {
			t.Fatalf("world-readable token exit=%d out=%q err=%q", code, out, errOut)
		}
	})
	t.Run("symlink runtime", func(t *testing.T) {
		runtime, socketPath, tokenPath := sessionTestRuntime(t, token)
		ln := sessionTestListen(t, socketPath)
		t.Cleanup(func() { _ = ln.Close() })
		link := filepath.Join(t.TempDir(), "runtime-link")
		if err := os.Symlink(runtime, link); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := sessionTestRun([]string{"--runtime", link, "--json", "status"}, nil)
		if code != 2 || !strings.Contains(out, `"runtime_invalid"`) || !strings.Contains(errOut, "symlink") {
			t.Fatalf("symlink runtime exit=%d out=%q err=%q", code, out, errOut)
		}
		if _, err := os.Lstat(tokenPath); err != nil {
			t.Fatalf("runtime token unexpectedly changed: %v", err)
		}
	})
	t.Run("non socket path", func(t *testing.T) {
		runtime, socketPath, _ := sessionTestRuntime(t, token)
		if err := os.WriteFile(socketPath, []byte("not a socket\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := sessionTestRun([]string{"--runtime", runtime, "--json", "status"}, nil)
		if code != 2 || !strings.Contains(out, `"socket_invalid"`) ||
			!strings.Contains(errOut, "not a Unix socket") {
			t.Fatalf("non-socket exit=%d out=%q err=%q", code, out, errOut)
		}
	})
	t.Run("direct socket token-env", func(t *testing.T) {
		runtime, socketPath, tokenPath := sessionTestRuntime(t, token)
		_ = runtime
		_ = tokenPath
		ln := sessionTestListen(t, socketPath)
		sessionTestServe(t, ln, func(req map[string]any) (map[string]any, bool) {
			if req["op"] == "hello" && req["token"] == token {
				return sessionTestResponse(req["id"], map[string]any{"ok": true}), false
			}
			return sessionTestResponse(req["id"], map[string]any{
				"ok": true, "lifecycle": "running", "context_id": "ctx-env", "role": "command",
				"subscribers": 0, "restore_file": nil, "restore_loaded": nil, "reattach_pending": []any{},
			}), false
		})
		env := []string{"TEST_SESSION_TOKEN=" + token}
		code, out, errOut := sessionTestRun([]string{
			"--socket", socketPath, "--token-env", "TEST_SESSION_TOKEN", "--json", "status",
		}, env)
		if code != 0 || errOut != "" {
			t.Fatalf("token-env status exit=%d stderr=%q", code, errOut)
		}
		if strings.Contains(out, token) {
			t.Fatal("token leaked in token-env output")
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(out), &obj); err != nil {
			t.Fatalf("token-env JSON: %v (%q)", err, out)
		}
		if obj["ok"] != true || obj["context_id"] != "ctx-env" || obj["restore_file"] != nil ||
			obj["restore_loaded"] != nil {
			t.Fatalf("token-env status mismatch: %v", obj)
		}

		code, out, errOut = sessionTestRun([]string{
			"--socket", socketPath, "--token-env", "MISSING_TOKEN_ENV", "--json", "status",
		}, env)
		if code != 2 || !strings.Contains(out, `"token_env_invalid"`) ||
			!strings.Contains(errOut, "unset or empty") {
			t.Fatalf("unset token env exit=%d out=%q err=%q", code, out, errOut)
		}
	})
}
