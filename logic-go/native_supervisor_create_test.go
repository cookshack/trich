package logic

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeNativeCreateFakeDocker(t testing.TB, port int, labelsJSON string) (fakeBin, stateDir, argsPath, passwordPath string) {
	t.Helper()
	base := t.TempDir()
	fakeBin = filepath.Join(base, "bin")
	stateDir = filepath.Join(base, "state")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	argsPath = filepath.Join(base, "args.txt")
	passwordPath = filepath.Join(base, "password.env")
	script := `#!/bin/sh
set -eu
if [ -n "${FAKE_DOCKER_DELAY-}" ]; then sleep "$FAKE_DOCKER_DELAY"; fi
state="$FAKE_DOCKER_DIR"
if [ -n "${FAKE_DOCKER_CALL_LOG-}" ]; then
  printf '%s\n' "$*" >> "$FAKE_DOCKER_CALL_LOG"
fi
case "$1" in
  run)
    : > "$FAKE_DOCKER_ARGS"
    for a in "$@"; do printf '%s\n' "$a" >> "$FAKE_DOCKER_ARGS"; done
    printf '%s' "${OPENCODE_PASSWORD-}" > "$FAKE_DOCKER_PASSWORD_FILE"
    chmod 600 "$FAKE_DOCKER_PASSWORD_FILE"
    name=""
    want_name=0
    for a in "$@"; do
      if [ "$want_name" = 1 ]; then name="$a"; want_name=0; fi
      if [ "$a" = "--name" ]; then want_name=1; fi
    done
    printf '%s' "$name" > "$state/name"
    touch "$state/running"
    echo "fake-cid-123"
    ;;
  inspect)
    fmt="$2"
    name="$3"
    if [ ! -f "$state/running" ]; then
      echo "Error: No such object: $name" >&2
      exit 1
    fi
    if [ "$fmt" != "--format={{json .}}" ]; then
      echo "unsupported inspect format: $fmt" >&2
      exit 1
    fi
    pid="${FAKE_DOCKER_PID_JSON:-${FAKE_DOCKER_PID:-4321}}"
    printf '{"State":{"Status":"%s","Pid":%s},"Config":{"Labels":%s}}\n' \
      "${FAKE_DOCKER_STATUS:-running}" "$pid" "$FAKE_DOCKER_LABELS"
    ;;
  port)
    if [ ! -f "$state/running" ]; then exit 1; fi
    echo "127.0.0.1:$FAKE_DOCKER_PORT"
    ;;
  logs)
    printf '%s\n' "${FAKE_DOCKER_LOGS:-fake container log line}"
    ;;
  image)
    if [ "${2-}" != "inspect" ]; then
      echo "unexpected image subcommand: $*" >&2
      exit 1
    fi
    exit "${FAKE_DOCKER_IMAGE_INSPECT_STATUS:-0}"
    ;;
  stop)
    printf '%s\n' "${FAKE_DOCKER_STOP_OUTPUT:-stopped}"
    ;;
  rm)
    rm -f "$state/running"
    echo removed
    ;;
  *)
    echo "unexpected docker $*" >&2
    exit 1
    ;;
esac
`
	dockerPath := filepath.Join(fakeBin, "docker")
	if err := os.WriteFile(dockerPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_DOCKER_DIR", stateDir)
	t.Setenv("FAKE_DOCKER_PORT", fmt.Sprintf("%d", port))
	t.Setenv("FAKE_DOCKER_ARGS", argsPath)
	t.Setenv("FAKE_DOCKER_PASSWORD_FILE", passwordPath)
	t.Setenv("FAKE_DOCKER_LABELS", labelsJSON)
	t.Setenv("FAKE_DOCKER_CALL_LOG", filepath.Join(base, "calls.txt"))
	return fakeBin, stateDir, argsPath, passwordPath
}

func nativeCreateTestPaths(t testing.TB) string {
	t.Helper()
	raw := t.TempDir()
	real, err := filepath.EvalSymlinks(raw)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func nativeCreateTestMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != want {
		t.Fatalf("%s mode = %v, want %04o", path, fi.Mode(), want)
	}
}

func TestNativeEnsureCreateHappyPath(t *testing.T) {
	home := nativeCreateTestPaths(t)
	t.Setenv("HOME", home)
	t.Setenv("TZ", "UTC")
	t.Setenv("TRICH_CODE_MEMORY", "")
	t.Setenv("TRICH_CODE_SWAP", "")
	t.Setenv("TRICH_CODE_PIDS", "")
	t.Setenv("OPENCODE_WEBSEARCH_PROVIDER", "")
	t.Setenv("OPENCODE_ENABLE_EXA", "")
	t.Setenv("OPENCODE_LOG_LEVEL", "")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("TRICH_OPENCODE_HEALTH_TIMEOUT_MS", "5000")

	reviewDir := filepath.Join(home, "src", "review")
	sessionsDir := filepath.Join(home, "sessions")
	for _, dir := range []string{reviewDir, sessionsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	work := nativeCreateTestPaths(t)
	agentsDir := filepath.Join(work, "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitignorePath := filepath.Join(home, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte("ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		t.Fatal(err)
	}
	authRaw := []byte(`{"providerA":{"type":"api","key":"sk-secret-key-123"}}`)
	if err := os.WriteFile(authPath, authRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	healthAuth := ""
	postCount := 0
	type credPost struct {
		auth string
		body map[string]any
	}
	var posts []credPost
	var deleteAuths []string
	var deletePaths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("authorization")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/info":
			if !strings.HasPrefix(auth, "Basic ") {
				http.Error(w, "no", 401)
				return
			}
			mu.Lock()
			healthAuth = auth
			mu.Unlock()
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"version":"9.9.9"}`))
		case r.Method == "POST" && r.URL.Path == "/api/credential":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			postCount++
			n := postCount
			posts = append(posts, credPost{auth: auth, body: body})
			mu.Unlock()
			if n == 1 {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusCreated)
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/credential/"):
			mu.Lock()
			deleteAuths = append(deleteAuths, auth)
			deletePaths = append(deletePaths, r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(serverURL.Port())
	if err != nil {
		t.Fatal(err)
	}

	runtimeBase := nativeCreateTestPaths(t)
	runtimeDir := filepath.Join(runtimeBase, "rt")
	context := "ctx-create"
	bufferID := "buf-1"
	workspaceID := "ws-1"
	image := "trich-code-test"
	rhash := nativeRuntimeHash(runtimeDir)
	containerName := nativeExpectedBufferNames(runtimeDir, context, bufferID)[0]
	labels := map[string]string{
		"trich.code":      "1",
		"trich.opencode":  "1",
		"trich.component": "opencode",
		"trich.runtime":   rhash,
		"trich.context":   context,
		"trich.work":      work,
		"trich.buffer":    bufferID,
		"trich.workspace": workspaceID,
	}
	labelsJSONBytes, _ := json.Marshal(labels)
	_, stateDir, argsPath, passwordEnvPath := writeNativeCreateFakeDocker(t, port, string(labelsJSONBytes))

	mounts := []containerMount{
		{Path: sessionsDir, Ro: 0},
		{Path: reviewDir, Ro: 0},
	}
	mountsReqHash := mountsHash(mounts)
	req := containerSupervisorRequest{
		Schema:      "trich-opencode-buffer-request/v1",
		Action:      "ensure",
		Runtime:     runtimeDir,
		RuntimeKind: "docker",
		ContextID:   context,
		BufferID:    bufferID,
		WorkspaceID: workspaceID,
		Work:        work,
		Mounts:      mounts,
		MountsHash:  mountsReqHash,
		Image:       image,
	}

	resp, handled := nativeEnsureCreate(req, "ensure", nativeCreateOptions{
		mountsExtra: "",
		repoRoot:    "",
		timeout:     5 * time.Second,
	})
	if !handled || resp == nil {
		t.Fatalf("native fresh create not handled: resp=%#v", resp)
	}

	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", bufferID)
	dataDir := filepath.Join(metadataDir, "data")
	worktreeDir := filepath.Join(home, "worktrees", workspaceID)
	metaPath := filepath.Join(metadataDir, "server.json")
	passwordPath := filepath.Join(metadataDir, "password")
	logPath := filepath.Join(metadataDir, "opencode.log")

	// Response contract expected by contextService.validateContainerResponse.
	if resp.Schema != "trich-opencode-ensure/v1" || resp.Action != "started" ||
		resp.OK == nil || !*resp.OK || resp.State != "running" ||
		resp.Running == nil || !*resp.Running || resp.Healthy == nil || !*resp.Healthy {
		t.Fatalf("unexpected response status: %#v", resp)
	}
	wantURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if resp.URL != wantURL || resp.MetadataDir != metadataDir || resp.PasswordFile != passwordPath ||
		resp.Container != containerName || resp.ContainerName != containerName ||
		resp.ContainerID != "fake-cid-123" || resp.BufferID != bufferID ||
		resp.WorkspaceID != workspaceID || resp.Context != context || resp.Work != work ||
		resp.Runtime != "docker" || resp.Image != image || resp.Version != "9.9.9" {
		t.Fatalf("unexpected response fields: %#v", resp)
	}
	wantCanonicalBytes, _ := json.Marshal([]containerMount{
		{Path: sessionsDir, Ro: 0},
		{Path: reviewDir, Ro: 0},
	})
	wantCanonical := string(wantCanonicalBytes)
	sum := sha256.Sum256([]byte(wantCanonical))
	wantFullHash := hex.EncodeToString(sum[:])
	if resp.MountsHash != wantFullHash || !strings.HasPrefix(wantFullHash, mountsReqHash) {
		t.Fatalf("mounts hash mismatch: resp=%s want=%s req=%s", resp.MountsHash, wantFullHash, mountsReqHash)
	}
	if len(resp.Mounts) != 2 || resp.Mounts[0].Path != sessionsDir || resp.Mounts[0].Ro != 0 ||
		resp.Mounts[1].Path != reviewDir || resp.Mounts[1].Ro != 0 {
		t.Fatalf("response mounts mismatch: %#v", resp.Mounts)
	}
	if len(resp.SelectedMounts) != 2 || resp.SelectedMounts[0] != sessionsDir ||
		resp.SelectedMounts[1] != reviewDir {
		t.Fatalf("response selected mounts mismatch: %#v", resp.SelectedMounts)
	}

	// Metadata schema and file safety.
	nativeCreateTestMode(t, metaPath, 0o600)
	nativeCreateTestMode(t, passwordPath, 0o600)
	nativeCreateTestMode(t, logPath, 0o600)
	for _, dir := range []string{
		runtimeDir,
		filepath.Join(runtimeDir, "opencode"),
		filepath.Join(runtimeDir, "opencode", "buffers"),
		metadataDir,
		dataDir,
		worktreeDir,
	} {
		nativeCreateTestMode(t, dir, 0o700)
	}
	if _, err := os.Lstat(filepath.Join(metadataDir, "auth-placeholder.json")); !os.IsNotExist(err) {
		t.Fatalf("host auth should avoid placeholder: %v", err)
	}
	pwBytes, err := os.ReadFile(passwordPath)
	if err != nil {
		t.Fatal(err)
	}
	password := string(pwBytes)
	if password == "" || len(password) != 32 || strings.ContainsAny(password, "\r\n\x00 \t") {
		t.Fatalf("unexpected generated password shape: %q", password)
	}
	metaBytes, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatalf("metadata JSON: %v", err)
	}
	if meta["schema"] != "trich-opencode-buffer/v1" || meta["url"] != wantURL ||
		meta["port"] != float64(port) || meta["pid"] != float64(4321) ||
		meta["container"] != containerName || meta["container_id"] != "fake-cid-123" ||
		meta["runtime"] != "docker" || meta["runtime_kind"] != "docker" ||
		meta["context"] != context || meta["context_id"] != context ||
		meta["work"] != work || meta["worktree"] != worktreeDir || meta["worktree_dir"] != worktreeDir ||
		meta["data_dir"] != dataDir || meta["auth_path"] != authPath || meta["home"] != home ||
		meta["buffer_id"] != bufferID || meta["buffer"] != bufferID ||
		meta["workspace_id"] != workspaceID || meta["workspace"] != workspaceID ||
		meta["image"] != image || meta["opencode_bin"] != "" || meta["entrypoint"] != "" ||
		meta["version"] != "9.9.9" || meta["mounts_canonical"] != wantCanonical ||
		meta["mounts_hash"] != wantFullHash {
		t.Fatalf("metadata mismatch: %s", metaBytes)
	}
	if v, ok := meta["explicit_port"]; !ok || v != nil {
		t.Fatalf("metadata explicit_port = %#v (present=%v), want null", v, ok)
	}
	metaMounts, ok := meta["mounts"].([]any)
	if !ok || len(metaMounts) != 2 {
		t.Fatalf("metadata mounts = %#v", meta["mounts"])
	}
	if m0, _ := metaMounts[0].(map[string]any); m0["path"] != sessionsDir || m0["ro"] != float64(0) {
		t.Fatalf("metadata mount 0 = %#v", metaMounts[0])
	}
	if m1, _ := metaMounts[1].(map[string]any); m1["path"] != reviewDir || m1["ro"] != float64(0) {
		t.Fatalf("metadata mount 1 = %#v", metaMounts[1])
	}
	selectedMeta, ok := meta["selected_mounts"].([]any)
	if !ok || len(selectedMeta) != 2 || selectedMeta[0] != sessionsDir || selectedMeta[1] != reviewDir {
		t.Fatalf("metadata selected_mounts = %#v", meta["selected_mounts"])
	}

	// Credential seeding: first POST 409, DELETE, then successful retry.
	mu.Lock()
	gotHealthAuth := healthAuth
	gotPosts := append([]credPost(nil), posts...)
	gotDeletePaths := append([]string(nil), deletePaths...)
	gotDeleteAuths := append([]string(nil), deleteAuths...)
	mu.Unlock()
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(gotHealthAuth, "Basic "))
	if err != nil || string(decoded) != "opencode:"+password {
		t.Fatalf("health auth mismatch: %q decode=%q err=%v", gotHealthAuth, decoded, err)
	}
	if len(gotPosts) != 2 || len(gotDeletePaths) != 1 {
		t.Fatalf("credential sequence posts=%d deletes=%v", len(gotPosts), gotDeletePaths)
	}
	if gotDeletePaths[0] != "/api/credential/cred_legacy_providerA" || gotDeleteAuths[0] != gotHealthAuth {
		t.Fatalf("credential delete mismatch: %v auth=%q", gotDeletePaths, gotDeleteAuths)
	}
	for i, p := range gotPosts {
		if p.auth != gotHealthAuth {
			t.Fatalf("credential post %d auth mismatch", i)
		}
		if p.body["id"] != "cred_legacy_providerA" || p.body["integrationID"] != "providerA" ||
			p.body["label"] != "API key" {
			t.Fatalf("credential post %d body mismatch: %#v", i, p.body)
		}
		val, _ := p.body["value"].(map[string]any)
		if val["type"] != "key" || val["key"] != "sk-secret-key-123" {
			t.Fatalf("credential post %d value mismatch: %#v", i, p.body["value"])
		}
	}

	// Docker run argv parity: labels, limits, mount order, env/config, tail.
	argsBytes, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatalf("docker args not captured: %v", err)
	}
	argsText := string(argsBytes)
	if strings.Contains(argsText, password) || strings.Contains(argsText, "sk-secret-key-123") {
		t.Fatalf("secret leaked into docker argv file")
	}
	argsLines := strings.Split(strings.TrimSuffix(argsText, "\n"), "\n")
	if len(argsLines) < 10 || strings.Join(argsLines[:5], " ") !=
		"run -d --rm --name "+containerName {
		t.Fatalf("unexpected docker run prefix: %v", argsLines[:minInt(len(argsLines), 8)])
	}
	getFlagValue := func(flag string) []string {
		out := []string{}
		for i := 0; i+1 < len(argsLines); i++ {
			if argsLines[i] == flag {
				out = append(out, argsLines[i+1])
			}
		}
		return out
	}
	if ports := getFlagValue("-p"); len(ports) != 1 || ports[0] != "127.0.0.1::4096" {
		t.Fatalf("unexpected -p args: %v", ports)
	}
	// Collect labels and verify required ownership labels.
	gotLabels := map[string]string{}
	for i := 0; i+1 < len(argsLines); i++ {
		if argsLines[i] == "--label" {
			parts := strings.SplitN(argsLines[i+1], "=", 2)
			if len(parts) == 2 {
				gotLabels[parts[0]] = parts[1]
			}
		}
	}
	for k, want := range labels {
		if gotLabels[k] != want {
			t.Fatalf("label %s = %q, want %q", k, gotLabels[k], want)
		}
	}
	if gotLabels["trich.pid"] == "" {
		t.Fatalf("missing trich.pid label: %#v", gotLabels)
	}
	if vals := getFlagValue("--memory"); len(vals) != 1 || vals[0] != "8g" {
		t.Fatalf("unexpected --memory: %v", vals)
	}
	if vals := getFlagValue("--memory-swap"); len(vals) != 1 || vals[0] != "8g" {
		t.Fatalf("unexpected --memory-swap: %v", vals)
	}
	if vals := getFlagValue("--pids-limit"); len(vals) != 1 || vals[0] != "4096" {
		t.Fatalf("unexpected --pids-limit: %v", vals)
	}
	wantV := []string{
		work + ":" + work,
		reviewDir + ":" + reviewDir,
		sessionsDir + ":" + sessionsDir,
		gitignorePath + ":" + nativeCreateContainerHome + "/.gitignore:ro",
		dataDir + ":" + nativeCreateContainerDataDir,
		authPath + ":" + nativeCreateContainerAuthPath + ":ro",
		worktreeDir + ":" + worktreeDir,
		configPath + ":" + nativeCreateContainerHome + "/.config/opencode/opencode.json:ro",
		agentsDir + ":" + nativeCreateContainerHome + "/.config/opencode/agent:ro",
	}
	gotV := getFlagValue("-v")
	if strings.Join(gotV, "\x00") != strings.Join(wantV, "\x00") {
		t.Fatalf("-v mount args mismatch:\n got: %v\nwant: %v", gotV, wantV)
	}
	wantE := []string{
		"BRED_WORKTREE_ROOT=" + worktreeDir,
		"BRED_WORKSPACE=" + workspaceID,
		"TRICH_BUFFER_ID=" + bufferID,
		"EXA_API_KEY",
		"OPENCODE_WEBSEARCH_PROVIDER=exa",
		"OPENCODE_ENABLE_EXA=true",
		"OPENCODE_LOG_LEVEL=DEBUG",
		"OPENCODE_PASSWORD",
	}
	gotE := getFlagValue("-e")
	if len(gotE) != len(wantE)+2 {
		t.Fatalf("unexpected -e count: %v", gotE)
	}
	for i, want := range wantE {
		if gotE[i] != want {
			t.Fatalf("-e[%d] = %q, want %q", i, gotE[i], want)
		}
	}
	if !strings.HasPrefix(gotE[len(wantE)], "OPENCODE_CONFIG_CONTENT=") ||
		gotE[len(wantE)+1] != "TZ=UTC" {
		t.Fatalf("unexpected trailing -e args: %v", gotE[len(wantE):])
	}
	configJSON := strings.TrimPrefix(gotE[len(wantE)], "OPENCODE_CONFIG_CONTENT=")
	var cfg map[string]any
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		t.Fatalf("config JSON: %v", err)
	}
	web, _ := cfg["websearch"].(map[string]any)
	if web["provider"] != "exa" {
		t.Fatalf("config websearch = %#v", cfg["websearch"])
	}
	refs, _ := cfg["references"].(map[string]any)
	wsRef, _ := refs["workspace"].(map[string]any)
	wtRef, _ := refs["worktrees"].(map[string]any)
	reviewRef, _ := refs["src-review"].(map[string]any)
	sessionsRef, _ := refs["sessions"].(map[string]any)
	if wsRef["path"] != work || !strings.Contains(wsRef["description"].(string), "Writable workspace") ||
		wtRef["path"] != worktreeDir || reviewRef["path"] != reviewDir ||
		sessionsRef["path"] != sessionsDir {
		t.Fatalf("config references mismatch: %#v", refs)
	}
	if !strings.Contains(reviewRef["description"].(string), "Writable directory") ||
		!strings.Contains(sessionsRef["description"].(string), "Writable directory") {
		t.Fatalf("config reference descriptions mismatch: %#v", refs)
	}
	if strings.Index(configJSON, `"workspace"`) > strings.Index(configJSON, `"worktrees"`) ||
		strings.Index(configJSON, `"worktrees"`) > strings.Index(configJSON, `"src-review"`) ||
		strings.Index(configJSON, `"src-review"`) > strings.Index(configJSON, `"sessions"`) {
		t.Fatalf("config references key order mismatch: %s", configJSON)
	}
	perm, _ := cfg["permission"].(map[string]any)
	readPerm, _ := perm["read"].(map[string]any)
	editPerm, _ := perm["edit"].(map[string]any)
	bashPerm, _ := perm["bash"].(map[string]any)
	if perm["external_directory"] != "allow" || perm["websearch"] != "allow" ||
		readPerm[nativeCreateContainerAuthPath] != "deny" ||
		editPerm[nativeCreateContainerAuthPath] != "deny" ||
		bashPerm["docker *"] != "deny" || bashPerm["podman *"] != "deny" ||
		bashPerm["docker-compose *"] != "deny" || bashPerm["nerdctl *"] != "deny" {
		t.Fatalf("config permission mismatch: %#v", perm)
	}
	providers, _ := cfg["providers"].(map[string]any)
	goat, _ := providers["goat"].(map[string]any)
	goatSettings, _ := goat["settings"].(map[string]any)
	if goatSettings["headerTimeout"] != float64(60000) || goatSettings["chunkTimeout"] != float64(60000) {
		t.Fatalf("config providers mismatch: %#v", providers)
	}
	for _, name := range []string{"ollama", "openrouter", "deepinfra", "synthetic"} {
		p, _ := providers[name].(map[string]any)
		s, _ := p["settings"].(map[string]any)
		if s["headerTimeout"] != float64(60000) {
			t.Fatalf("config provider %s mismatch: %#v", name, p)
		}
	}
	if got := argsLines[len(argsLines)-4:]; strings.Join(got, "\x00") !=
		strings.Join([]string{image, "serve", "--hostname=0.0.0.0", "--port=4096"}, "\x00") {
		t.Fatalf("unexpected container tail args: %v", got)
	}

	envPw, err := os.ReadFile(passwordEnvPath)
	if err != nil || string(envPw) != password {
		t.Fatalf("OPENCODE_PASSWORD env mismatch: %q err=%v", envPw, err)
	}
	nativeCreateTestMode(t, passwordEnvPath, 0o600)

	// Log content and redaction.
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	for _, want := range []string{
		"[trich-opencode] starting container=" + containerName,
		"[trich-opencode] container ready container=" + containerName,
		"[trich-opencode] credential seeded for providerA",
		"fake container log line",
	} {
		if !strings.Contains(logText, want) {
			t.Fatalf("log missing %q: %s", want, logText)
		}
	}
	if strings.Contains(logText, password) || strings.Contains(logText, "sk-secret-key-123") ||
		strings.Contains(logText, gotHealthAuth) {
		t.Fatalf("secret leaked into log: %s", logText)
	}
	if strings.Contains(string(metaBytes), password) || strings.Contains(string(metaBytes), "sk-secret-key-123") {
		t.Fatalf("secret leaked into metadata")
	}
	respJSON, _ := json.Marshal(resp)
	if strings.Contains(string(respJSON), password) || strings.Contains(string(respJSON), "sk-secret-key-123") {
		t.Fatalf("secret leaked into response")
	}
	hostAuthAfter, err := os.ReadFile(authPath)
	if err != nil || string(hostAuthAfter) != string(authRaw) {
		t.Fatalf("host auth file changed: %q err=%v", hostAuthAfter, err)
	}
	nativeCreateTestMode(t, authPath, 0o600)
	if stateBytes, err := os.ReadFile(filepath.Join(stateDir, "name")); err != nil || string(stateBytes) != containerName {
		t.Fatalf("fake docker ran container %q err=%v", stateBytes, err)
	}
}

func TestNativeEnsureCreateFallbackExistingMetadata(t *testing.T) {
	home := nativeCreateTestPaths(t)
	t.Setenv("HOME", home)
	t.Setenv("TZ", "UTC")
	work := nativeCreateTestPaths(t)
	runtimeBase := nativeCreateTestPaths(t)
	runtimeDir := filepath.Join(runtimeBase, "rt")
	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-1")
	if err := os.MkdirAll(metadataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{
		runtimeDir,
		filepath.Join(runtimeDir, "opencode"),
		filepath.Join(runtimeDir, "opencode", "buffers"),
		metadataDir,
	} {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	metaPath := filepath.Join(metadataDir, "server.json")
	metaBefore := []byte(`{"existing":true}`)
	if err := nativeWritePrivate(metaPath, metaBefore); err != nil {
		t.Fatal(err)
	}

	_, _, argsPath, _ := writeNativeCreateFakeDocker(t, 1, `{}`)
	req := containerSupervisorRequest{
		Runtime: runtimeDir, RuntimeKind: "docker", ContextID: "ctx",
		BufferID: "buf-1", WorkspaceID: "ws-1", Work: work,
		Mounts: []containerMount{}, MountsHash: mountsHash([]containerMount{}),
		Image: "trich-code-test",
	}
	if _, handled := nativeEnsureCreate(req, "ensure"); handled {
		t.Fatal("native create accepted existing metadata; should fall back to Node")
	}
	if _, err := os.Lstat(argsPath); !os.IsNotExist(err) {
		t.Fatalf("fallback ran docker before side-effect boundary: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(metadataDir, "password")); !os.IsNotExist(err) {
		t.Fatalf("fallback created password file: %v", err)
	}
	metaAfter, err := os.ReadFile(metaPath)
	if err != nil || string(metaAfter) != string(metaBefore) {
		t.Fatalf("fallback modified metadata: %q err=%v", metaAfter, err)
	}
}

func TestNativeEnsureCreateFallbackExistingContainer(t *testing.T) {
	home := nativeCreateTestPaths(t)
	t.Setenv("HOME", home)
	t.Setenv("TZ", "UTC")
	work := nativeCreateTestPaths(t)
	runtimeBase := nativeCreateTestPaths(t)
	runtimeDir := filepath.Join(runtimeBase, "rt")
	_, stateDir, argsPath, _ := writeNativeCreateFakeDocker(t, 1, `{}`)
	if err := os.WriteFile(filepath.Join(stateDir, "running"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	req := containerSupervisorRequest{
		Runtime: runtimeDir, RuntimeKind: "docker", ContextID: "ctx",
		BufferID: "buf-1", WorkspaceID: "ws-1", Work: work,
		Mounts: []containerMount{}, MountsHash: mountsHash([]containerMount{}),
		Image: "trich-code-test",
	}
	if _, handled := nativeEnsureCreate(req, "ensure"); handled {
		t.Fatal("native create accepted pre-existing container; should fall back to Node")
	}
	if _, err := os.Lstat(argsPath); !os.IsNotExist(err) {
		t.Fatalf("fallback ran docker run: %v", err)
	}
	if _, err := os.Lstat(runtimeDir); !os.IsNotExist(err) {
		t.Fatalf("fallback created runtime dir: %v", err)
	}
}

func writeNativeCreateTestRepo(t testing.TB, fresh bool) (repoRoot, ensureMarker string) {
	t.Helper()
	repo := filepath.Join(nativeCreateTestPaths(t), "repo")
	for _, dir := range []string{
		filepath.Join(repo, "bin"),
		filepath.Join(repo, "docker", "opencode"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join("docker", "opencode", "Dockerfile"): "FROM scratch\n",
		filepath.Join("bin", "trich-subsession.mjs"):      "// subsession\n",
		filepath.Join("bin", "trich-subsession-lib.mjs"):  "// subsession lib\n",
		".dockerignore": "docker/opencode\n",
	}
	old := time.Now().Add(-time.Hour)
	for rel, body := range files {
		p := filepath.Join(repo, rel)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{
		filepath.Join(repo, "docker", "opencode"),
		filepath.Join(repo, "docker"),
	} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	stamp := filepath.Join(repo, ".oc-stamp")
	if err := os.WriteFile(stamp, []byte("stamp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !fresh {
		older := old.Add(-time.Hour)
		if err := os.Chtimes(stamp, older, older); err != nil {
			t.Fatal(err)
		}
	}
	ensureMarker = filepath.Join(repo, "oc-ensure-called")
	script := `#!/bin/sh
set -eu
if [ -n "${FAKE_OC_ENSURE_DELAY-}" ]; then sleep "$FAKE_OC_ENSURE_DELAY"; fi
printf 'called\n' >> "` + ensureMarker + `"
exit "${FAKE_OC_ENSURE_STATUS:-0}"
`
	if err := os.WriteFile(filepath.Join(repo, "bin", "oc-ensure"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return repo, ensureMarker
}

type nativeCreateFastFixture struct {
	home        string
	work        string
	runtimeDir  string
	repoRoot    string
	metadataDir string
	logPath     string
	markerPath  string
	callsPath   string
	stateDir    string
	req         containerSupervisorRequest
	opts        nativeCreateOptions
}

func newNativeCreateFastFixture(t testing.TB, freshStamp bool) *nativeCreateFastFixture {
	t.Helper()
	home := nativeCreateTestPaths(t)
	t.Setenv("HOME", home)
	t.Setenv("TZ", "UTC")
	t.Setenv("TRICH_CODE_MEMORY", "")
	t.Setenv("TRICH_CODE_SWAP", "")
	t.Setenv("TRICH_CODE_PIDS", "")
	t.Setenv("OPENCODE_WEBSEARCH_PROVIDER", "")
	t.Setenv("OPENCODE_ENABLE_EXA", "")
	t.Setenv("OPENCODE_LOG_LEVEL", "")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("TRICH_OPENCODE_HEALTH_TIMEOUT_MS", "5000")

	reviewDir := filepath.Join(home, "src", "review")
	sessionsDir := filepath.Join(home, "sessions")
	for _, dir := range []string{reviewDir, sessionsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	work := nativeCreateTestPaths(t)
	authPath := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(`{"providerA":{"type":"api","key":"sk-fastpath-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/info":
			if !strings.HasPrefix(r.Header.Get("authorization"), "Basic ") {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"version":"9.9.9"}`))
		case r.Method == "POST" && r.URL.Path == "/api/credential":
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}

	runtimeDir := filepath.Join(nativeCreateTestPaths(t), "rt")
	context := "ctx-fast"
	bufferID := "buf-1"
	workspaceID := "ws-1"
	rhash := nativeRuntimeHash(runtimeDir)
	labels := map[string]string{
		"trich.code":      "1",
		"trich.opencode":  "1",
		"trich.component": "opencode",
		"trich.runtime":   rhash,
		"trich.context":   context,
		"trich.work":      work,
		"trich.buffer":    bufferID,
		"trich.workspace": workspaceID,
	}
	labelsJSONBytes, _ := json.Marshal(labels)
	_, stateDir, _, _ := writeNativeCreateFakeDocker(t, port, string(labelsJSONBytes))
	repoRoot, markerPath := writeNativeCreateTestRepo(t, freshStamp)
	mounts := []containerMount{
		{Path: sessionsDir, Ro: 0},
		{Path: reviewDir, Ro: 0},
	}
	metadataDir := filepath.Join(runtimeDir, "opencode", "buffers", bufferID)
	return &nativeCreateFastFixture{
		home:        home,
		work:        work,
		runtimeDir:  runtimeDir,
		repoRoot:    repoRoot,
		metadataDir: metadataDir,
		logPath:     filepath.Join(metadataDir, "opencode.log"),
		markerPath:  markerPath,
		callsPath:   filepath.Join(filepath.Dir(stateDir), "calls.txt"),
		stateDir:    stateDir,
		req: containerSupervisorRequest{
			Schema:      "trich-opencode-buffer-request/v1",
			Action:      "ensure",
			Runtime:     runtimeDir,
			RuntimeKind: "docker",
			ContextID:   context,
			BufferID:    bufferID,
			WorkspaceID: workspaceID,
			Work:        work,
			Mounts:      mounts,
			MountsHash:  mountsHash(mounts),
			Image:       "trich-code",
		},
		opts: nativeCreateOptions{repoRoot: repoRoot, timeout: 5 * time.Second},
	}
}

func (fx *nativeCreateFastFixture) readCalls(t testing.TB) []string {
	t.Helper()
	data, err := os.ReadFile(fx.callsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func countNativeCallPrefix(calls []string, prefix string) int {
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func TestNativeEnsureCreateImageFastPathAndTiming(t *testing.T) {
	fx := newNativeCreateFastFixture(t, true)
	t.Setenv("TRICH_OPENCODE_NATIVE_TIMING", "1")
	t.Setenv("FAKE_DOCKER_DELAY", "0.005")
	timing := &nativeCreateTiming{}
	resp, handled := nativeEnsureCreateWithTiming(fx.req, "ensure", timing, fx.opts)
	if !handled || resp == nil || resp.Action != "started" || resp.Version != "9.9.9" {
		t.Fatalf("fast path create not handled: resp=%#v", resp)
	}
	if _, err := os.Lstat(fx.markerPath); !os.IsNotExist(err) {
		t.Fatalf("fresh-stamp fast path invoked oc-ensure: %v", err)
	}
	calls := fx.readCalls(t)
	if got := countNativeCallPrefix(calls, "image inspect trich-code"); got != 1 {
		t.Fatalf("direct image inspect calls = %d, want 1; calls=%q", got, calls)
	}
	if got := countNativeCallPrefix(calls, "inspect --format={{json .}} "); got != 3 {
		t.Fatalf("inspect calls = %d, want 3 (two candidate + pid); calls=%q", got, calls)
	}
	if got := countNativeCallPrefix(calls, "run -d --rm "); got != 1 {
		t.Fatalf("run calls = %d, want 1; calls=%q", got, calls)
	}
	if timing.imagePath != "direct" {
		t.Fatalf("timing image_path = %q, want direct", timing.imagePath)
	}
	if timing.total <= 0 || len(timing.stages) == 0 {
		t.Fatalf("timing not recorded: %#v", timing)
	}
	seenStage := map[string]bool{}
	for _, st := range timing.stages {
		seenStage[st.name] = true
	}
	for _, want := range []string{"paths", "mounts", "runtime_detect", "inspect_candidates",
		"image_ensure", "dirs", "secrets", "config_args", "run", "port", "health",
		"metadata", "credentials", "logs"} {
		if !seenStage[want] {
			t.Fatalf("timing missing stage %q: %#v", want, timing.stages)
		}
	}
	logBytes, err := os.ReadFile(fx.logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	if !strings.Contains(logText, "[trich-opencode] native timing total_ms=") ||
		!strings.Contains(logText, "image_path=direct") {
		t.Fatalf("timing log line missing: %s", logText)
	}
	pw, _ := os.ReadFile(filepath.Join(fx.metadataDir, "password"))
	if strings.Contains(logText, string(pw)) || strings.Contains(logText, "sk-fastpath-secret") {
		t.Fatalf("timing/startup log leaked secret: %s", logText)
	}
}

func TestNativeEnsureCreateImageStaleStampUsesEnsureScript(t *testing.T) {
	fx := newNativeCreateFastFixture(t, false)
	t.Setenv("TRICH_OPENCODE_NATIVE_TIMING", "1")
	timing := &nativeCreateTiming{}
	resp, handled := nativeEnsureCreateWithTiming(fx.req, "ensure", timing, fx.opts)
	if !handled || resp == nil || resp.Action != "started" {
		t.Fatalf("stale-stamp create not handled: resp=%#v", resp)
	}
	if _, err := os.Lstat(fx.markerPath); err != nil {
		t.Fatalf("stale stamp did not run oc-ensure script: %v", err)
	}
	if timing.imagePath != "oc-ensure" {
		t.Fatalf("timing image_path = %q, want oc-ensure", timing.imagePath)
	}
	logBytes, err := os.ReadFile(fx.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logBytes), "image_path=oc-ensure") {
		t.Fatalf("timing log missing oc-ensure path: %s", logBytes)
	}
}

func TestNativeEnsureCreateImageDirectInspectFailureFallsBackToEnsureScript(t *testing.T) {
	fx := newNativeCreateFastFixture(t, true)
	t.Setenv("FAKE_DOCKER_IMAGE_INSPECT_STATUS", "1")
	timing := &nativeCreateTiming{}
	resp, handled := nativeEnsureCreateWithTiming(fx.req, "ensure", timing, fx.opts)
	if !handled || resp == nil || resp.Action != "started" {
		t.Fatalf("fixed image inspect failure fallback not handled: resp=%#v", resp)
	}
	if _, err := os.Lstat(fx.markerPath); err != nil {
		t.Fatalf("failed direct inspect did not fall back to oc-ensure: %v", err)
	}
	if timing.imagePath != "oc-ensure" {
		t.Fatalf("timing image_path = %q, want oc-ensure", timing.imagePath)
	}

	// If the fallback oc-ensure build also fails, native create must fall back
	// before any side effects.
	fx2 := newNativeCreateFastFixture(t, true)
	t.Setenv("FAKE_DOCKER_IMAGE_INSPECT_STATUS", "1")
	t.Setenv("FAKE_OC_ENSURE_STATUS", "1")
	if _, handled := nativeEnsureCreate(fx2.req, "ensure", fx2.opts); handled {
		t.Fatal("native create handled failing image ensure")
	}
	if _, err := os.Lstat(fx2.runtimeDir); !os.IsNotExist(err) {
		t.Fatalf("failing image ensure created runtime dir: %v", err)
	}
}

func TestNativeEnsureCreateFastPathForeignExistingContainerFallsBackWithoutEnsureScript(t *testing.T) {
	fx := newNativeCreateFastFixture(t, true)
	if err := os.WriteFile(filepath.Join(fx.stateDir, "running"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	foreign := nativeActionLabels(fx.runtimeDir, "ctx-foreign", fx.work, "buf-1", "ws-1")
	raw, _ := json.Marshal(foreign)
	t.Setenv("FAKE_DOCKER_LABELS", string(raw))
	if _, handled := nativeEnsureCreate(fx.req, "ensure", fx.opts); handled {
		t.Fatal("native create accepted pre-existing foreign container")
	}
	if _, handled := nativeEnsureCreate(fx.req, "resume", fx.opts); handled {
		t.Fatal("native resume accepted pre-existing foreign container")
	}
	if _, err := os.Lstat(fx.markerPath); !os.IsNotExist(err) {
		t.Fatalf("foreign-container fallback ran oc-ensure: %v", err)
	}
	if _, err := os.Lstat(fx.runtimeDir); !os.IsNotExist(err) {
		t.Fatalf("foreign-container fallback created runtime dir: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(fx.stateDir, "running")); err != nil {
		t.Fatalf("foreign-container fallback removed container state: %v", err)
	}
}

func TestNativeCreateImageStampFreshEdges(t *testing.T) {
	repo, _ := writeNativeCreateTestRepo(t, true)
	if !nativeCreateImageStampFresh(repo) {
		t.Fatal("fresh stamp reported stale")
	}
	// Any nested input newer than the stamp invalidates the fast path.
	nested := filepath.Join(repo, "docker", "opencode", "nested.txt")
	if err := os.WriteFile(nested, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(nested, future, future); err != nil {
		t.Fatal(err)
	}
	if nativeCreateImageStampFresh(repo) {
		t.Fatal("newer nested input reported fresh")
	}
	// Missing stamp or missing required input must fall back to oc-ensure.
	repo2, _ := writeNativeCreateTestRepo(t, true)
	if err := os.Remove(filepath.Join(repo2, ".oc-stamp")); err != nil {
		t.Fatal(err)
	}
	if nativeCreateImageStampFresh(repo2) {
		t.Fatal("missing stamp reported fresh")
	}
	repo3, _ := writeNativeCreateTestRepo(t, true)
	if err := os.Remove(filepath.Join(repo3, ".dockerignore")); err != nil {
		t.Fatal(err)
	}
	if nativeCreateImageStampFresh(repo3) {
		t.Fatal("missing input reported fresh")
	}
	repo4, _ := writeNativeCreateTestRepo(t, true)
	if err := os.Symlink(filepath.Join(repo4, "docker", "opencode", "Dockerfile"),
		filepath.Join(repo4, "docker", "opencode", "link")); err != nil {
		t.Fatal(err)
	}
	if nativeCreateImageStampFresh(repo4) {
		t.Fatal("symlink input reported fresh")
	}
}

func BenchmarkNativeEnsureCreateFakeRuntime(b *testing.B) {
	fx := newNativeCreateFastFixture(b, true)
	b.Setenv("FAKE_DOCKER_DELAY", "0.002")
	stageTotals := map[string]time.Duration{}
	var total time.Duration
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if err := os.RemoveAll(fx.runtimeDir); err != nil {
			b.Fatal(err)
		}
		_ = os.Remove(filepath.Join(fx.stateDir, "running"))
		_ = os.Remove(fx.callsPath)
		timing := &nativeCreateTiming{}
		b.StartTimer()
		resp, handled := nativeEnsureCreateWithTiming(fx.req, "ensure", timing, fx.opts)
		b.StopTimer()
		if !handled || resp == nil || resp.Action != "started" {
			b.Fatalf("iter %d not handled: %#v", i, resp)
		}
		if timing.imagePath != "direct" {
			b.Fatalf("iter %d image_path=%q", i, timing.imagePath)
		}
		total += timing.total
		for _, st := range timing.stages {
			stageTotals[st.name] += st.dur
		}
	}
	b.StartTimer()
	n := float64(b.N)
	b.ReportMetric(float64(total.Nanoseconds())/n/1e6, "native_total_ms")
	for _, name := range []string{"paths", "mounts", "runtime_detect", "inspect_candidates",
		"image_ensure", "dirs", "secrets", "config_args", "run", "port", "health",
		"inspect_pid", "metadata", "credentials", "logs"} {
		b.ReportMetric(float64(stageTotals[name].Nanoseconds())/n/1e6, name+"_ms")
	}
}
