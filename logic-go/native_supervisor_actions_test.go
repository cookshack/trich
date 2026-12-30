package logic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func nativeActionTestDirs(t *testing.T, runtimeDir, metadataDir string) {
	t.Helper()
	for _, dir := range []string{
		runtimeDir,
		filepath.Join(runtimeDir, "opencode"),
		filepath.Join(runtimeDir, "opencode", "buffers"),
		metadataDir,
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func nativeActionWriteMeta(t *testing.T, metadataDir string, meta map[string]any) {
	t.Helper()
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := nativeWritePrivate(filepath.Join(metadataDir, "server.json"), raw); err != nil {
		t.Fatal(err)
	}
}

func nativeActionLabels(runtimeDir, context, work, bufferID, workspaceID string) map[string]string {
	return map[string]string{
		"trich.code":      "1",
		"trich.opencode":  "1",
		"trich.component": "opencode",
		"trich.runtime":   nativeRuntimeHash(runtimeDir),
		"trich.context":   context,
		"trich.work":      work,
		"trich.buffer":    bufferID,
		"trich.workspace": workspaceID,
	}
}

func nativeActionFakeDocker(t *testing.T, port int, labels map[string]string) (stateDir string) {
	t.Helper()
	labelsJSON, err := json.Marshal(labels)
	if err != nil {
		t.Fatal(err)
	}
	_, stateDir, _, _ = writeNativeCreateFakeDocker(t, port, string(labelsJSON))
	if err := os.WriteFile(filepath.Join(stateDir, "running"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	return stateDir
}

func nativeActionCallLines(t *testing.T) []string {
	t.Helper()
	path := os.Getenv("FAKE_DOCKER_CALL_LOG")
	if path == "" {
		t.Fatal("fake docker call log path not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func TestNativeInspectSingleCallParityEdges(t *testing.T) {
	runtimeDir := t.TempDir()
	context := "ctx-inspect"
	work := t.TempDir()
	labels := nativeActionLabels(runtimeDir, context, work, "buf-1", "ws-1")
	_ = nativeActionFakeDocker(t, 1, labels)

	parts := strings.Split(os.Getenv("PATH"), ":")
	rtPath := filepath.Join(parts[0], "docker")

	running, gotLabels, pid, ok := nativeInspectReuse(rtPath, "trich-code-x-1")
	if !running || !ok || pid != 4321 || gotLabels["trich.buffer"] != "buf-1" {
		t.Fatalf("inspect happy = running=%v labels=%v pid=%d ok=%v", running, gotLabels, pid, ok)
	}
	lines := nativeActionCallLines(t)
	if len(lines) != 1 || lines[0] != "inspect --format={{json .}} trich-code-x-1" {
		t.Fatalf("expected one full JSON inspect call, got %q", lines)
	}

	// Non-numeric/negative pid must not fail reuse, just leave pid unknown.
	t.Setenv("FAKE_DOCKER_PID_JSON", `"abc"`)
	running, _, pid, ok = nativeInspectReuse(rtPath, "trich-code-x-1")
	if !running || !ok || pid != 0 {
		t.Fatalf("non-numeric pid reuse = running=%v pid=%d ok=%v", running, pid, ok)
	}
	t.Setenv("FAKE_DOCKER_PID_JSON", "0")
	if _, _, pid, ok = nativeInspectReuse(rtPath, "trich-code-x-1"); !ok || pid != 0 {
		t.Fatalf("zero pid reuse = pid=%d ok=%v", pid, ok)
	}

	// Unknown/unparsable labels must fail reuse.
	t.Setenv("FAKE_DOCKER_PID_JSON", "4321")
	t.Setenv("FAKE_DOCKER_LABELS", `["not","a","map"]`)
	if running, labelsOut, _, ok := nativeInspectReuse(rtPath, "trich-code-x-1"); !running || ok || labelsOut != nil {
		t.Fatalf("array labels accepted: running=%v ok=%v labels=%v", running, ok, labelsOut)
	}

	// Non-running container must not be reused.
	t.Setenv("FAKE_DOCKER_LABELS", `{}`)
	t.Setenv("FAKE_DOCKER_STATUS", "exited")
	if running, _, _, ok := nativeInspectReuse(rtPath, "trich-code-x-1"); running || ok {
		t.Fatalf("exited container reused: running=%v ok=%v", running, ok)
	}
	t.Setenv("FAKE_DOCKER_STATUS", "running")

	// Missing container must fail cleanly.
	if err := os.Remove(filepath.Join(os.Getenv("FAKE_DOCKER_DIR"), "running")); err != nil {
		t.Fatal(err)
	}
	if running, _, _, ok := nativeInspectReuse(rtPath, "trich-code-x-1"); running || ok {
		t.Fatalf("missing container reused: running=%v ok=%v", running, ok)
	}
}

func TestNativeInspectParseOutputArrayAndMalformed(t *testing.T) {
	raw := `[{"State":{"Status":" running ","Pid":99},"Config":{"Labels":{"a":1,"b":null}}}]`
	res := nativeParseInspectOutput(raw)
	if !res.exists || !res.running || res.status != "running" || res.pid != 99 ||
		!res.labelsKnown || res.labels["a"] != "1" || res.labels["b"] != "" {
		t.Fatalf("array inspect parse = %#v", res)
	}
	res = nativeParseInspectOutput(`null`)
	if !res.exists || res.running || res.labelsKnown || res.labels == nil {
		t.Fatalf("null inspect parse = %#v", res)
	}
	res = nativeParseInspectOutput(`{"State":{"Status":"running"},"x":1} trailing`)
	if !res.exists || res.running || res.labelsKnown {
		t.Fatalf("trailing inspect output accepted: %#v", res)
	}
	// Config.Labels null is treated as known-empty like the Node supervisor.
	res = nativeParseInspectOutput(`{"State":{"Status":"running"},"Config":{"Labels":null}}`)
	if !res.running || !res.labelsKnown || len(res.labels) != 0 {
		t.Fatalf("null labels parse = %#v", res)
	}
}

func nativeActionStatusMeta(runtimeDir, metadataDir, container, context, work, workspace string, port int) map[string]any {
	return map[string]any{
		"schema": "trich-opencode-buffer/v1", "url": "http://127.0.0.1:" + strconv.Itoa(port),
		"port": port, "pid": 123, "container": container, "container_id": "cid-1",
		"runtime": "docker", "runtime_kind": "docker", "context": context, "context_id": context,
		"work": work, "buffer_id": "buf-1", "buffer": "buf-1",
		"workspace_id": workspace, "workspace": workspace, "image": "trich-code-test",
		"version": "1.0.0", "mounts": []map[string]any{},
		"selected_mounts":  []string{},
		"mounts_canonical": "[]",
		"mounts_hash":      sha256HexBytes([]byte("[]")),
		"auth_path":        filepath.Join(metadataDir, "auth-placeholder.json"),
	}
}

func TestNativeStatusHappyPathAndFallbacks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/info" || !strings.HasPrefix(r.Header.Get("authorization"), "Basic ") {
			http.Error(w, "no", 401)
			return
		}
		_, _ = w.Write([]byte(`{"version":"9.9.9"}`))
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(u.Port())

	runtimeDir := filepath.Join(t.TempDir(), "rt")
	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-1")
	nativeActionTestDirs(t, runtimeDir, metadataDir)
	context := "ctx-status"
	work := t.TempDir()
	workspace := "ws-1"
	container := nativeExpectedBufferNames(runtimeDir, context, "buf-1")[0]
	labels := nativeActionLabels(runtimeDir, context, work, "buf-1", workspace)
	nativeActionFakeDocker(t, 1, labels)
	meta := nativeActionStatusMeta(runtimeDir, metadataDir, container, context, work, workspace, port)
	nativeActionWriteMeta(t, metadataDir, meta)
	if err := nativeWritePrivate(filepath.Join(metadataDir, "password"), []byte("pw-status")); err != nil {
		t.Fatal(err)
	}
	req := containerSupervisorRequest{Runtime: runtimeDir, BufferID: "buf-1", WorkspaceID: workspace}

	resp, handled := nativeStatusBuffer(req)
	if !handled || resp == nil {
		t.Fatalf("native status not handled: %#v", resp)
	}
	if resp.Schema != "trich-opencode-status/v1" || resp.State != "running" ||
		resp.Running == nil || !*resp.Running || resp.Healthy == nil || !*resp.Healthy ||
		resp.URL != "http://127.0.0.1:"+strconv.Itoa(port) || resp.Port != port ||
		resp.Pid != 123 || resp.Version != "9.9.9" || resp.Container != container ||
		resp.BufferID != "buf-1" || resp.WorkspaceID != workspace || resp.Context != context ||
		resp.Work != work || resp.RuntimeDir != runtimeDir || resp.MetadataDir != metadataDir {
		t.Fatalf("status response mismatch: %#v", resp)
	}
	calls := nativeActionCallLines(t)
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "inspect --format={{json .}} ") {
		t.Fatalf("status inspect calls = %q", calls)
	}

	// Non-running container falls back.
	t.Setenv("FAKE_DOCKER_STATUS", "exited")
	if _, handled := nativeStatusBuffer(req); handled {
		t.Fatal("status handled non-running container")
	}
	t.Setenv("FAKE_DOCKER_STATUS", "running")

	// Foreign labels fall back.
	foreign := nativeActionLabels(runtimeDir, "other-ctx", work, "buf-1", workspace)
	foreignBytes, _ := json.Marshal(foreign)
	t.Setenv("FAKE_DOCKER_LABELS", string(foreignBytes))
	if _, handled := nativeStatusBuffer(req); handled {
		t.Fatal("status handled foreign labels")
	}
	labelsBytes, _ := json.Marshal(labels)
	t.Setenv("FAKE_DOCKER_LABELS", string(labelsBytes))

	// Missing metadata falls back.
	badReq := req
	badReq.BufferID = "buf-missing"
	badReq.WorkspaceID = "buf-missing"
	if _, handled := nativeStatusBuffer(badReq); handled {
		t.Fatal("status handled missing metadata")
	}

	// Unhealthy response falls back to Node.
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", 503)
	}))
	defer badServer.Close()
	bu, _ := url.Parse(badServer.URL)
	bport, _ := strconv.Atoi(bu.Port())
	badMeta := nativeActionStatusMeta(runtimeDir, metadataDir, container, context, work, workspace, bport)
	nativeActionWriteMeta(t, metadataDir, badMeta)
	if _, handled := nativeStatusBuffer(req); handled {
		t.Fatal("status handled unhealthy container")
	}
}

func TestNativeStopHappyPathCleanupRedactionAndFallbacks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	authDir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(authDir, "auth.json")
	authSecret := "sk-stop-auth-secret-123"
	if err := os.WriteFile(authPath, []byte(`{"prov":{"type":"api","key":"`+authSecret+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeDir := filepath.Join(t.TempDir(), "rt")
	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-1")
	nativeActionTestDirs(t, runtimeDir, metadataDir)
	context := "ctx-stop"
	work := t.TempDir()
	workspace := "ws-1"
	container := nativeExpectedBufferNames(runtimeDir, context, "buf-1")[0]
	labels := nativeActionLabels(runtimeDir, context, work, "buf-1", workspace)
	nativeActionFakeDocker(t, 1, labels)
	t.Setenv("FAKE_DOCKER_LOGS", "container log "+authSecret+" OPENCODE_PASSWORD=container-pw-secret")
	pwSecret := "pw-stop-secret-456"
	meta := nativeActionStatusMeta(runtimeDir, metadataDir, container, context, work, workspace, 1)
	nativeActionWriteMeta(t, metadataDir, meta)
	if err := nativeWritePrivate(filepath.Join(metadataDir, "password"), []byte(pwSecret)); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	if err := nativeWritePrivate(logPath, []byte("old log line\n")); err != nil {
		t.Fatal(err)
	}
	req := containerSupervisorRequest{Runtime: runtimeDir, BufferID: "buf-1", WorkspaceID: workspace}

	resp, handled := nativeStopBuffer(req)
	if !handled || resp == nil {
		t.Fatalf("native stop not handled: %#v", resp)
	}
	if resp.Schema != "trich-opencode-stop/v1" || resp.Stopped == nil || !*resp.Stopped ||
		resp.NotRunning == nil || *resp.NotRunning || resp.Container != container ||
		resp.Runtime != "docker" || resp.BufferID != "buf-1" || resp.WorkspaceID != workspace ||
		len(resp.Cleaned) != 2 || resp.Cleaned[0] != "server.json" || resp.Cleaned[1] != "password" {
		t.Fatalf("stop response mismatch: %#v", resp)
	}
	for _, removed := range []string{"server.json", "password"} {
		if _, err := os.Lstat(filepath.Join(metadataDir, removed)); !os.IsNotExist(err) {
			t.Fatalf("%s not cleaned: %v", removed, err)
		}
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	for _, secret := range []string{authSecret, pwSecret, "container-pw-secret"} {
		if strings.Contains(logText, secret) {
			t.Fatalf("stop log leaked secret %q: %s", secret, logText)
		}
	}
	for _, want := range []string{
		"old log line",
		"container log [redacted] OPENCODE_PASSWORD=[redacted]",
		"[trich-opencode] stopped container=" + container + " buffer=buf-1",
	} {
		if !strings.Contains(logText, want) {
			t.Fatalf("stop log missing %q: %s", want, logText)
		}
	}
	respJSON, _ := json.Marshal(resp)
	if strings.Contains(string(respJSON), authSecret) || strings.Contains(string(respJSON), pwSecret) {
		t.Fatalf("stop response leaked secret: %s", respJSON)
	}
	calls := nativeActionCallLines(t)
	inspectCalls := 0
	stopSeen, rmSeen := false, false
	for _, line := range calls {
		if strings.HasPrefix(line, "inspect ") {
			inspectCalls++
			if !strings.HasPrefix(line, "inspect --format={{json .}} ") {
				t.Fatalf("non-unified inspect: %q", line)
			}
		}
		if strings.HasPrefix(line, "stop -t 2 ") {
			stopSeen = true
		}
		if strings.HasPrefix(line, "rm -f ") {
			rmSeen = true
		}
	}
	if inspectCalls != 1 || !stopSeen || !rmSeen {
		t.Fatalf("stop calls mismatch: %q", calls)
	}

	// Fallbacks: foreign labels, non-running, missing metadata; no stop side effects.
	metadataDir2 := filepath.Join(runtimeDir, "opencode", "buffers", "buf-2")
	nativeActionTestDirs(t, runtimeDir, metadataDir2)
	container2 := nativeExpectedBufferNames(runtimeDir, context, "buf-2")[0]
	meta2 := nativeActionStatusMeta(runtimeDir, metadataDir2, container2, context, work, "buf-2", 1)
	meta2["buffer_id"] = "buf-2"
	meta2["buffer"] = "buf-2"
	meta2["workspace_id"] = "buf-2"
	meta2["workspace"] = "buf-2"
	nativeActionWriteMeta(t, metadataDir2, meta2)
	if err := nativeWritePrivate(filepath.Join(metadataDir2, "password"), []byte("pw2")); err != nil {
		t.Fatal(err)
	}
	req2 := containerSupervisorRequest{Runtime: runtimeDir, BufferID: "buf-2", WorkspaceID: "buf-2"}
	labels2 := nativeActionLabels(runtimeDir, context, work, "buf-2", "buf-2")
	foreign2 := nativeActionLabels(runtimeDir, "other", work, "buf-2", "buf-2")
	_ = labels2
	foreignBytes, _ := json.Marshal(foreign2)
	t.Setenv("FAKE_DOCKER_LABELS", string(foreignBytes))
	beforeCalls := len(nativeActionCallLines(t))
	if _, handled := nativeStopBuffer(req2); handled {
		t.Fatal("stop handled foreign labels")
	}
	if got := len(nativeActionCallLines(t)); got != beforeCalls+1 {
		t.Fatalf("stop foreign labels had side effects: calls=%q", nativeActionCallLines(t))
	}
	if _, err := os.Lstat(filepath.Join(metadataDir2, "server.json")); err != nil {
		t.Fatalf("foreign stop modified metadata: %v", err)
	}
}

func TestNativeLogsHappyPathTailRedactionAndFallbacks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	authDir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(authDir, "auth.json")
	authSecret := "sk-logs-auth-secret-789"
	if err := os.WriteFile(authPath, []byte(`{"prov":{"type":"api","key":"`+authSecret+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeDir := filepath.Join(t.TempDir(), "rt")
	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-1")
	nativeActionTestDirs(t, runtimeDir, metadataDir)
	context := "ctx-logs"
	work := t.TempDir()
	container := nativeExpectedBufferNames(runtimeDir, context, "buf-1")[0]
	meta := nativeActionStatusMeta(runtimeDir, metadataDir, container, context, work, "buf-1", 1)
	meta["auth_path"] = authPath
	nativeActionWriteMeta(t, metadataDir, meta)
	pw := "pw-logs-secret-abc"
	if err := nativeWritePrivate(filepath.Join(metadataDir, "password"), []byte(pw)); err != nil {
		t.Fatal(err)
	}
	var lines strings.Builder
	for i := 1; i <= 85; i++ {
		if i == 82 {
			lines.WriteString("line82 " + authSecret + " " + pw + " OPENCODE_PASSWORD=env-secret\n")
			continue
		}
		lines.WriteString("line" + strconv.Itoa(i) + "\n")
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	if err := nativeWritePrivate(logPath, []byte(lines.String())); err != nil {
		t.Fatal(err)
	}
	req := containerSupervisorRequest{Runtime: runtimeDir, BufferID: "buf-1", WorkspaceID: "buf-1"}

	resp, handled := nativeLogsBuffer(req)
	if !handled || resp == nil {
		t.Fatalf("native logs not handled: %#v", resp)
	}
	logText := resp.Logs
	for _, secret := range []string{authSecret, pw, "env-secret"} {
		if strings.Contains(logText, secret) {
			t.Fatalf("logs leaked secret %q: %s", secret, logText)
		}
	}
	linesOut := strings.Split(strings.TrimSuffix(logText, "\n"), "\n")
	if len(linesOut) != 80 || linesOut[0] != "line6" || linesOut[len(linesOut)-1] != "line85" {
		t.Fatalf("logs tail count/content mismatch: len=%d first=%q last=%q", len(linesOut), linesOut[0], linesOut[len(linesOut)-1])
	}
	if !strings.Contains(logText, "line82 [redacted] [redacted] OPENCODE_PASSWORD=[redacted]") {
		t.Fatalf("logs did not redact expected line: %s", logText)
	}

	// Missing log and unsafe log fall back.
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	if _, handled := nativeLogsBuffer(req); handled {
		t.Fatal("logs handled missing log")
	}
	if err := os.WriteFile(logPath, []byte("unsafe mode\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, handled := nativeLogsBuffer(req); handled {
		t.Fatal("logs handled unsafe log mode")
	}
}

func TestNativeRestartHappyPathStopStartAndFallbacks(t *testing.T) {
	home := nativeCreateTestPaths(t)
	t.Setenv("HOME", home)
	t.Setenv("TZ", "UTC")
	t.Setenv("TRICH_OPENCODE_HEALTH_TIMEOUT_MS", "5000")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/info":
			_, _ = w.Write([]byte(`{"version":"9.9.9"}`))
		case r.Method == "POST" && r.URL.Path == "/api/credential":
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(u.Port())

	authDir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(authDir, "auth.json")
	if err := os.WriteFile(authPath, []byte(`{"prov":{"type":"api","key":"sk-restart-auth-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeDir := filepath.Join(nativeCreateTestPaths(t), "rt")
	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-1")
	nativeActionTestDirs(t, runtimeDir, metadataDir)
	work := nativeCreateTestPaths(t)
	sessionsDir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	worktreeDir := filepath.Join(home, "worktrees", "ws-1")
	dataDir := filepath.Join(metadataDir, "data")
	context := "ctx-restart"
	workspace := "ws-1"
	container := nativeExpectedBufferNames(runtimeDir, context, "buf-1")[0]
	labels := nativeActionLabels(runtimeDir, context, work, "buf-1", workspace)
	nativeActionFakeDocker(t, port, labels)

	meta := map[string]any{
		"schema": "trich-opencode-buffer/v1", "url": "http://127.0.0.1:1", "port": 1,
		"pid": 1, "container": container, "container_id": "cid-old",
		"runtime": "docker", "runtime_kind": "docker", "context": context, "context_id": context,
		"work": work, "worktree": worktreeDir, "worktree_dir": worktreeDir,
		"data_dir": dataDir, "auth_path": authPath, "home": home,
		"buffer_id": "buf-1", "buffer": "buf-1", "workspace_id": workspace, "workspace": workspace,
		"image": "trich-code-test", "opencode_bin": "", "entrypoint": "", "explicit_port": nil,
		"version":          "1.0.0",
		"mounts":           []map[string]any{{"path": sessionsDir, "ro": 0}},
		"selected_mounts":  []string{sessionsDir},
		"mounts_canonical": `[{"path":"` + sessionsDir + `","ro":0}]`,
		"mounts_hash":      sha256HexBytes([]byte(`[{"path":"` + sessionsDir + `","ro":0}]`)),
	}
	nativeActionWriteMeta(t, metadataDir, meta)
	if err := nativeWritePrivate(filepath.Join(metadataDir, "password"), []byte("old-password")); err != nil {
		t.Fatal(err)
	}
	req := containerSupervisorRequest{
		Schema: "trich-opencode-buffer-request/v1", Runtime: runtimeDir,
		BufferID: "buf-1", WorkspaceID: workspace,
	}
	resp, handled := nativeRestartBuffer(req, nativeCreateOptions{timeout: 5 * time.Second})
	if !handled || resp == nil {
		t.Fatalf("native restart not handled: %#v", resp)
	}
	wantURL := "http://127.0.0.1:" + strconv.Itoa(port)
	if resp.Schema != "trich-opencode-ensure/v1" || resp.Action != "started" ||
		resp.OK == nil || !*resp.OK || resp.URL != wantURL || resp.Port != port ||
		resp.Container != container || resp.ContainerName != container ||
		resp.BufferID != "buf-1" || resp.WorkspaceID != workspace || resp.Context != context ||
		resp.Work != work || resp.Runtime != "docker" || resp.Image != "trich-code-test" ||
		resp.Version != "9.9.9" || resp.State != "running" ||
		resp.Running == nil || !*resp.Running || resp.Healthy == nil || !*resp.Healthy ||
		len(resp.Mounts) != 1 || resp.Mounts[0].Path != sessionsDir ||
		len(resp.SelectedMounts) != 1 || resp.SelectedMounts[0] != sessionsDir {
		t.Fatalf("restart response mismatch: %#v", resp)
	}
	pwAfter, err := os.ReadFile(filepath.Join(metadataDir, "password"))
	if err != nil {
		t.Fatal(err)
	}
	if string(pwAfter) == "old-password" || len(pwAfter) != 32 {
		t.Fatalf("restart password not rotated: %q", pwAfter)
	}
	metaAfterRaw, err := os.ReadFile(filepath.Join(metadataDir, "server.json"))
	if err != nil {
		t.Fatal(err)
	}
	var metaAfter map[string]any
	if err := json.Unmarshal(metaAfterRaw, &metaAfter); err != nil {
		t.Fatal(err)
	}
	if metaAfter["url"] != wantURL || metaAfter["port"] != float64(port) ||
		metaAfter["version"] != "9.9.9" || metaAfter["image"] != "trich-code-test" ||
		metaAfter["container"] != container || metaAfter["worktree"] != worktreeDir {
		t.Fatalf("restart metadata mismatch: %s", metaAfterRaw)
	}
	if strings.Contains(string(metaAfterRaw), string(pwAfter)) ||
		strings.Contains(string(metaAfterRaw), "sk-restart-auth-secret") {
		t.Fatalf("restart metadata leaked secret")
	}
	logBytes, err := os.ReadFile(filepath.Join(metadataDir, "opencode.log"))
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	for _, want := range []string{
		"[trich-opencode] restarting container=" + container + " buffer=buf-1",
		"[trich-opencode] resuming container=" + container,
		"[trich-opencode] container ready container=" + container,
	} {
		if !strings.Contains(logText, want) {
			t.Fatalf("restart log missing %q: %s", want, logText)
		}
	}
	if strings.Contains(logText, string(pwAfter)) || strings.Contains(logText, "sk-restart-auth-secret") {
		t.Fatalf("restart log leaked secret: %s", logText)
	}
	if fi, err := os.Lstat(worktreeDir); err != nil || !fi.IsDir() {
		t.Fatalf("restart did not create worktree dir: %v", err)
	}
	if fi, err := os.Lstat(dataDir); err != nil || !fi.IsDir() {
		t.Fatalf("restart did not create data dir: %v", err)
	}
	calls := nativeActionCallLines(t)
	inspectCalls := 0
	stopIdx, rmIdx, runIdx := -1, -1, -1
	for i, line := range calls {
		if strings.HasPrefix(line, "inspect ") {
			inspectCalls++
			if !strings.HasPrefix(line, "inspect --format={{json .}} ") {
				t.Fatalf("non-unified inspect: %q", line)
			}
		}
		if strings.HasPrefix(line, "stop -t 2 ") {
			stopIdx = i
		}
		if strings.HasPrefix(line, "rm -f ") {
			rmIdx = i
		}
		if strings.HasPrefix(line, "run ") {
			runIdx = i
		}
	}
	if inspectCalls != 2 || stopIdx < 0 || rmIdx < 0 || runIdx < 0 ||
		!(stopIdx < rmIdx && rmIdx < runIdx) {
		t.Fatalf("restart docker call order mismatch: %q", calls)
	}

	// Auth-placeholder restart writes the private placeholder and remains native.
	placeholder := filepath.Join(metadataDir, "auth-placeholder.json")
	meta["auth_path"] = placeholder
	nativeActionWriteMeta(t, metadataDir, meta)
	resp, handled = nativeRestartBuffer(req, nativeCreateOptions{timeout: 5 * time.Second})
	if !handled || resp == nil || resp.Action != "started" || resp.AuthPath != placeholder {
		t.Fatalf("placeholder-auth restart not handled: %#v", resp)
	}
	phBytes, err := os.ReadFile(placeholder)
	if err != nil || string(phBytes) != "{}\n" {
		t.Fatalf("placeholder auth = %q err=%v", phBytes, err)
	}
	if fi, err := os.Lstat(placeholder); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("placeholder auth mode = %v err=%v", fi, err)
	}

	// Foreign labels fall back before stop/rm side effects.
	foreign := nativeActionLabels(runtimeDir, "other", work, "buf-1", workspace)
	foreignBytes, _ := json.Marshal(foreign)
	t.Setenv("FAKE_DOCKER_LABELS", string(foreignBytes))
	before := len(nativeActionCallLines(t))
	if _, handled := nativeRestartBuffer(req, nativeCreateOptions{timeout: 5 * time.Second}); handled {
		t.Fatal("restart handled foreign labels")
	}
	after := nativeActionCallLines(t)
	if len(after) != before+1 || !strings.HasPrefix(after[before], "inspect --format={{json .}} ") {
		t.Fatalf("foreign restart side effects: %q", after[before:])
	}
}

func TestNativeActionExplicitSupervisorNotBypassed(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "fake-supervisor")
	script := "#!/bin/sh\n" +
		"cat >/dev/null\n" +
		"printf '%s\\n' '{\"schema\":\"trich-opencode-stop/v1\",\"stopped\":true,\"not_running\":false,\"runtime_dir\":\"/fake\",\"metadata_dir\":\"/fake\",\"log\":\"/fake/log\",\"buffer_id\":\"buf-1\",\"workspace_id\":\"buf-1\",\"container\":\"fake-container\",\"runtime\":\"docker\",\"cleaned\":[]}'\n"
	if err := os.WriteFile(helper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &supervisorClient{path: helper, configured: true}
	if c.isDefaultRepoSupervisor() {
		t.Fatal("fake explicit supervisor classified as default")
	}
	resp, serr := c.invoke(nil, "stop", containerSupervisorRequest{
		Runtime: "/tmp/rt", BufferID: "buf-1", WorkspaceID: "buf-1",
	})
	if serr != nil || resp == nil || resp.Stopped == nil || !*resp.Stopped ||
		resp.Container != "fake-container" {
		t.Fatalf("explicit supervisor stop = resp=%#v err=%v", resp, serr)
	}

	// Logs fallback plain text is accepted without --json.
	script = "#!/bin/sh\ncat >/dev/null\nprintf 'fake log line\\n'\n"
	if err := os.WriteFile(helper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c2 := &supervisorClient{path: helper, configured: true}
	logsResp, serr := c2.invoke(nil, "logs", containerSupervisorRequest{
		Runtime: "/tmp/rt", BufferID: "buf-1", WorkspaceID: "buf-1",
	})
	if serr != nil || logsResp == nil || logsResp.Logs != "fake log line\n" {
		t.Fatalf("explicit supervisor logs = resp=%#v err=%v", logsResp, serr)
	}
}
