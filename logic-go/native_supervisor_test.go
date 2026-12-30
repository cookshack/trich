package logic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeEnsureReuseHappyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/info" || !strings.HasPrefix(r.Header.Get("authorization"), "Basic ") {
			http.Error(w, "no", 401)
			return
		}
		_, _ = w.Write([]byte(`{"version":"9.9.9"}`))
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port := u.Port()
	runtimeDir := filepath.Join(t.TempDir(), "rt")
	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-1")
	if err := os.MkdirAll(metadataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(metadataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	context := "ctx-native"
	work := t.TempDir()
	container := nativeExpectedBufferNames(runtimeDir, context, "buf-1")[0]
	rhash := nativeRuntimeHash(runtimeDir)
	mounts := []containerMount{{Path: work, Ro: 0}}
	hash := mountsHash(mounts)
	meta := map[string]any{
		"url": "http://127.0.0.1:1", "port": 1, "pid": 1,
		"container": container, "container_id": "cid-1",
		"runtime": "docker", "runtime_kind": "docker",
		"context": context, "context_id": context, "work": work,
		"buffer_id": "buf-1", "buffer": "buf-1",
		"workspace_id": "ws-1", "workspace": "ws-1",
		"image": "opencode-bred", "version": "", "auth_path": filepath.Join(metadataDir, "auth-placeholder.json"),
		"mounts":      []map[string]any{{"path": work, "ro": 0}},
		"mounts_hash": hash,
	}
	raw, _ := json.Marshal(meta)
	if err := nativeWritePrivate(filepath.Join(metadataDir, "server.json"), raw); err != nil {
		t.Fatal(err)
	}
	if err := nativeWritePrivate(filepath.Join(metadataDir, "password"), []byte("pw-1")); err != nil {
		t.Fatal(err)
	}
	fakeBin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	inspectJSON, _ := json.Marshal(map[string]any{
		"State": map[string]any{"Status": "running", "Pid": 4321},
		"Config": map[string]any{"Labels": map[string]string{
			"trich.opencode": "1", "trich.runtime": rhash, "trich.context": context,
			"trich.work": work, "trich.buffer": "buf-1", "trich.workspace": "ws-1",
		}},
	})
	callsPath := filepath.Join(t.TempDir(), "calls.txt")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "` + callsPath + `"
case "$1" in
  inspect)
    if [ "$2" = "--format={{json .}}" ]; then
      printf '%s\n' '` + string(inspectJSON) + `'
    else
      echo "unsupported inspect format: $2" >&2
      exit 1
    fi ;;
  port) echo "127.0.0.1:` + port + `" ;;
esac
`
	dockerPath := filepath.Join(fakeBin, "docker")
	if err := os.WriteFile(dockerPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+":"+os.Getenv("PATH"))
	req := containerSupervisorRequest{
		Runtime: runtimeDir, ContextID: context, BufferID: "buf-1",
		WorkspaceID: "ws-1", Work: work, Image: "opencode-bred",
		Mounts: mounts, MountsHash: hash,
	}
	resp, handled := nativeEnsureReuse(req, "resume")
	if !handled || resp == nil {
		t.Fatalf("native reuse not handled: %#v", resp)
	}
	if resp.URL != "http://127.0.0.1:"+port || resp.Container != container ||
		resp.Version != "9.9.9" || resp.PasswordFile != filepath.Join(metadataDir, "password") ||
		resp.Context != context || resp.BufferID != "buf-1" || resp.WorkspaceID != "ws-1" {
		t.Fatalf("native reuse response mismatch: %#v", resp)
	}
	metaAfter, _ := os.ReadFile(filepath.Join(metadataDir, "server.json"))
	if !strings.Contains(string(metaAfter), "\"port\": "+port) || !strings.Contains(string(metaAfter), "9.9.9") {
		t.Fatalf("metadata not updated: %s", metaAfter)
	}
	// Wrong context must fall back to the Node supervisor rather than reuse.
	req.ContextID = "other"
	req.Work = work
	if _, handled := nativeEnsureReuse(req, "resume"); handled {
		t.Fatal("native reuse accepted mismatched context")
	}
	callBytes, err := os.ReadFile(callsPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(callBytes)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "inspect --format={{json .}} ") ||
		!strings.HasPrefix(lines[1], "port ") {
		t.Fatalf("expected one inspect and one port call, got: %q", callBytes)
	}
}
