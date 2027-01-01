package logic

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Native happy-path reuse for already-running per-buffer opencode containers.
// The full supervisor CLI remains Node; this fast path handles the common
// service ensure/resume case (existing healthy owned container) in-process and
// returns handled=false so the caller falls back to the Node supervisor for
// foreign/uncertain runs, errors, and all other actions. Owned stale/stopped
// cleanup-and-replace and stale metadata cleanup live in
// native_supervisor_stale.go/native_supervisor_create.go.

var nativeBufIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
var nativeContainerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
var nativeBufferTokenRe = regexp.MustCompile(`^buf-([0-9]{1,16})$`)
var nativeCredentialIDRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func (c *supervisorClient) isDefaultRepoSupervisor() bool {
	if c == nil || c.path == "" {
		return false
	}
	if p, _ := resolveExecutableCandidates("trich-opencode"); p != "" && filepath.Clean(p) == filepath.Clean(c.path) {
		return true
	}
	return false
}

func nativeOwnerToken(runtime, context string) string {
	sum := sha256.Sum256([]byte("trich-opencode-name:" + runtime + "\x00" + context))
	digest := hex.EncodeToString(sum[:])
	n, err := strconv.ParseInt(digest[:8], 16, 64)
	if err != nil {
		return "0000000"
	}
	return fmt.Sprintf("%07d", n%10000000)
}

func nativeBufferNameToken(bufferID string) string {
	if m := nativeBufferTokenRe.FindStringSubmatch(bufferID); m != nil {
		return m[1]
	}
	clean := []byte{}
	for _, r := range bufferID {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			clean = append(clean, byte(r))
		} else {
			clean = append(clean, '-')
		}
	}
	for len(clean) > 0 && !((clean[0] >= 'A' && clean[0] <= 'Z') || (clean[0] >= 'a' && clean[0] <= 'z') || (clean[0] >= '0' && clean[0] <= '9')) {
		clean = clean[1:]
	}
	if len(clean) == 0 {
		return "buf"
	}
	safe := string(clean)
	if len(safe) <= 12 {
		allDigits := true
		for _, ch := range safe {
			if ch < '0' || ch > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return "id-" + safe
		}
		return safe
	}
	sum := sha256.Sum256([]byte("trich-opencode-name-buffer:" + bufferID))
	return safe[:7] + "-" + hex.EncodeToString(sum[:])[:4]
}

func nativeExpectedBufferNames(runtime, context, bufferID string) []string {
	prefix := "trich-code-" + nativeOwnerToken(runtime, context) + "-"
	mainName := prefix + nativeBufferNameToken(bufferID)
	ctx := context
	if len(ctx) > 20 {
		ctx = ctx[:20]
	}
	var b strings.Builder
	for _, r := range ctx {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	ctxClean := strings.TrimLeft(b.String(), "-_.")
	if ctxClean == "" {
		ctxClean = "ctx"
	}
	if len(ctxClean) > 20 {
		ctxClean = ctxClean[:20]
	}
	sum := sha256.Sum256([]byte("trich-opencode-name:" + runtime + "\x00" + context + "\x00buffer\x00" + bufferID))
	legacy := "trich-opencode-" + ctxClean + "-" + bufferID + "-" + hex.EncodeToString(sum[:])[:12]
	return []string{mainName, legacy}
}

func nativeRuntimeHash(runtime string) string {
	sum := sha256.Sum256([]byte("trich-opencode-runtime:" + runtime))
	return hex.EncodeToString(sum[:])[:16]
}

func nativeReadPrivate(path string, max int64) ([]byte, bool) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, false
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
		return nil, false
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, false
	}
	if fi.Size() < 0 || fi.Size() > max {
		return nil, false
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, false
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	data := make([]byte, fi.Size())
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, false
	}
	return data, true
}

func nativeWritePrivate(path string, data []byte) error {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("unsafe private path")
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
			return fmt.Errorf("not owned")
		}
		_ = os.Remove(path)
	} else if !os.IsNotExist(err) {
		return err
	}
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), path)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	_ = f.Chmod(0o600)
	return f.Close()
}

func nativeRun(runtimePath string, args []string, timeout time.Duration) (int, string, string, error) {
	cmd := exec.Command(runtimePath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return -1, "", "", err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		code := 0
		if err != nil {
			var ee *exec.ExitError
			if ok := asExitError(err, &ee); ok {
				code = ee.ExitCode()
			} else {
				return -1, stdout.String(), stderr.String(), err
			}
		}
		return code, stdout.String(), stderr.String(), nil
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		return -1, stdout.String(), stderr.String(), fmt.Errorf("timed out")
	}
}

func asExitError(err error, out **exec.ExitError) bool {
	if ee, ok := err.(*exec.ExitError); ok {
		*out = ee
		return true
	}
	return false
}

var (
	nativeRuntimeLookupMu    sync.Mutex
	nativeRuntimeLookupCache = map[string]string{}
)

// nativeLookPathRuntime caches successful PATH lookups keyed by the runtime
// name and current PATH so repeated ensure/status/reuse calls do not re-walk
// PATH. Entries are revalidated on every hit and re-resolved on PATH changes,
// so tests or installed tool changes cannot leave a stale binary cached.
func nativeLookPathRuntime(name string) string {
	key := name + "\x00" + os.Getenv("PATH")
	nativeRuntimeLookupMu.Lock()
	cached := nativeRuntimeLookupCache[key]
	nativeRuntimeLookupMu.Unlock()
	if cached != "" {
		if fi, err := os.Stat(cached); err == nil && !fi.IsDir() && fi.Mode().Perm()&0o111 != 0 {
			return cached
		}
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	nativeRuntimeLookupMu.Lock()
	if len(nativeRuntimeLookupCache) >= 64 {
		nativeRuntimeLookupCache = map[string]string{}
	}
	nativeRuntimeLookupCache[key] = p
	nativeRuntimeLookupMu.Unlock()
	return p
}

func nativeFindRuntime(kind string) string {
	if kind == "docker" || kind == "podman" {
		return nativeLookPathRuntime(kind)
	}
	if p := nativeLookPathRuntime("docker"); p != "" {
		return p
	}
	return nativeLookPathRuntime("podman")
}

type nativeInspectResult struct {
	exists      bool
	running     bool
	status      string
	labelsKnown bool
	labels      map[string]string
	pid         int
}

func nativeInspectPid(raw any) int {
	text := ""
	switch v := raw.(type) {
	case json.Number:
		text = v.String()
		if strings.ContainsAny(text, ".eE") {
			if f, err := v.Float64(); err == nil && f > 0 && f == float64(int64(f)) && f <= 9007199254740991 {
				return int(f)
			}
			return 0
		}
	case float64:
		// Only accept integral JSON numbers as pids.
		if v <= 0 || v != float64(int64(v)) {
			return 0
		}
		text = strconv.FormatInt(int64(v), 10)
	case string:
		text = strings.TrimSpace(v)
	default:
		return 0
	}
	if text == "" {
		return 0
	}
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return 0
		}
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n <= 0 || n > 9007199254740991 {
		return 0
	}
	return int(n)
}

func nativeParseInspectOutput(out string) nativeInspectResult {
	res := nativeInspectResult{exists: true, labels: map[string]string{}}
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return res
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return res
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return res
	}
	if arr, ok := root.([]any); ok {
		if len(arr) != 1 {
			return res
		}
		root = arr[0]
	}
	obj, ok := root.(map[string]any)
	if !ok {
		return res
	}
	var state map[string]any
	if v, ok := obj["State"].(map[string]any); ok {
		state = v
	}
	var config map[string]any
	if v, ok := obj["Config"].(map[string]any); ok {
		config = v
	}
	if state != nil {
		if s, ok := state["Status"].(string); ok {
			res.status = strings.TrimSpace(s)
		}
		res.running = res.status == "running"
		res.pid = nativeInspectPid(state["Pid"])
	}
	var rawLabels any
	hasLabels := false
	if config != nil {
		rawLabels, hasLabels = config["Labels"]
	}
	if !hasLabels || rawLabels == nil {
		res.labels = map[string]string{}
		res.labelsKnown = true
	} else if lm, ok := rawLabels.(map[string]any); ok {
		res.labels = map[string]string{}
		for k, v := range lm {
			if v == nil {
				res.labels[k] = ""
			} else {
				res.labels[k] = fmt.Sprint(v)
			}
		}
		res.labelsKnown = true
	} else {
		res.labels = map[string]string{}
		res.labelsKnown = false
	}
	return res
}

func nativeInspect(rtPath, name string) (nativeInspectResult, error) {
	res := nativeInspectResult{labels: map[string]string{}}
	code, out, _, err := nativeRun(rtPath, []string{"inspect", "--format={{json .}}", name}, 5*time.Second)
	if err != nil {
		return res, err
	}
	if code != 0 {
		return res, nil
	}
	return nativeParseInspectOutput(out), nil
}

func nativeInspectReuse(rtPath, name string) (running bool, labels map[string]string, pid int, ok bool) {
	res, err := nativeInspect(rtPath, name)
	if err != nil || !res.exists || !res.running {
		return false, nil, 0, false
	}
	if !res.labelsKnown {
		return true, nil, 0, false
	}
	if res.labels == nil {
		res.labels = map[string]string{}
	}
	return true, res.labels, res.pid, true
}

func nativeLabelsOwnedBuffer(labels map[string]string, rhash, context, work, bufferID, workspaceID string) bool {
	return labels != nil &&
		labels["trich.opencode"] == "1" &&
		labels["trich.runtime"] == rhash &&
		labels["trich.context"] == context &&
		labels["trich.work"] == work &&
		labels["trich.buffer"] == bufferID &&
		labels["trich.workspace"] == workspaceID
}

func nativeDiscoverPort(rtPath, name string) (int, bool) {
	code, out, _, err := nativeRun(rtPath, []string{"port", name, "4096"}, 5*time.Second)
	if err != nil || code != 0 {
		return 0, false
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	found := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "127.0.0.1:") {
			return 0, false
		}
		port, perr := strconv.Atoi(strings.TrimPrefix(line, "127.0.0.1:"))
		if perr != nil || port < 1 || port > 65535 {
			return 0, false
		}
		if found != 0 && found != port {
			return 0, false
		}
		found = port
	}
	return found, found != 0
}

func nativeBasicAuth(password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("opencode:"+password))
}

func nativeHealth(url, password string) (string, bool) {
	return nativeHealthTimeout(url, password, 8*time.Second)
}

func nativeHealthTimeout(url, password string, timeout time.Duration) (string, bool) {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		req, err := http.NewRequest("GET", url+"/api/info", nil)
		if err != nil {
			return "", false
		}
		req.Header.Set("authorization", nativeBasicAuth(password))
		resp, err := client.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			resp.Body.Close()
			if resp.StatusCode == 200 {
				var info map[string]any
				_ = json.Unmarshal(body, &info)
				rawVersion, _ := info["version"].(string)
				if rawVersion == "" {
					rawVersion, _ = info["opencode_version"].(string)
				}
				if !regexp.MustCompile(`^[A-Za-z0-9._+-]{0,64}$`).MatchString(rawVersion) {
					rawVersion = ""
				}
				return rawVersion, true
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", false
}

type nativeAuthKey struct {
	IntegrationID string
	Key           string
}

// nativeParseHostAuthJSON parses host auth.json once for both secret
// collection (redactor) and API-key credential seeding. Callers no longer read
// and decode the same file twice on the fresh-create path.
func nativeParseHostAuthJSON(data []byte, red *nativeCreateRedactor) []nativeAuthKey {
	var root map[string]any
	if json.Unmarshal(data, &root) != nil || root == nil {
		return nil
	}
	if red != nil {
		skip := map[string]bool{
			"type": true, "id": true, "integrationID": true, "label": true, "providerID": true,
		}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case string:
				if x != "" {
					red.add(x)
				}
			case []any:
				for _, item := range x {
					walk(item)
				}
			case map[string]any:
				for k, item := range x {
					if skip[k] {
						continue
					}
					walk(item)
				}
			}
		}
		for _, v := range root {
			walk(v)
		}
	}
	out := []nativeAuthKey{}
	for id, v := range root {
		obj, ok := v.(map[string]any)
		if !ok || obj["type"] != "api" {
			continue
		}
		key, _ := obj["key"].(string)
		if key != "" {
			out = append(out, nativeAuthKey{IntegrationID: id, Key: key})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IntegrationID < out[j].IntegrationID })
	return out
}

func nativeReadHostAuthKeys(path string) []nativeAuthKey {
	data, ok := nativeReadPrivateLoose(path)
	if !ok {
		return nil
	}
	return nativeParseHostAuthJSON(data, nil)
}

func nativeReadPrivateLoose(path string) ([]byte, bool) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Size() > 1024*1024 {
		return nil, false
	}
	data, err := os.ReadFile(path)
	return data, err == nil
}

func nativeSeedCredentials(url, password, logPath, authPath string) {
	keys := nativeReadHostAuthKeys(authPath)
	nativeSeedCredentialsWithKeys(url, password, logPath, keys)
}

func nativeSeedCredentialsWithKeys(url, password, logPath string, keys []nativeAuthKey) {
	if len(keys) == 0 {
		return
	}
	client := &http.Client{Timeout: 5 * time.Second}
	auth := nativeBasicAuth(password)
	for _, k := range keys {
		id := "cred_legacy_" + nativeCredentialIDRe.ReplaceAllString(k.IntegrationID, "_")
		body, _ := json.Marshal(map[string]any{
			"id": id, "integrationID": k.IntegrationID, "label": "API key",
			"value": map[string]any{"type": "key", "key": k.Key},
		})
		post := func() int {
			req, _ := http.NewRequest("POST", url+"/api/credential", bytes.NewReader(body))
			req.Header.Set("content-type", "application/json")
			req.Header.Set("authorization", auth)
			resp, err := client.Do(req)
			if err != nil {
				return -1
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			return resp.StatusCode
		}
		status := post()
		if status == http.StatusConflict {
			req, _ := http.NewRequest("DELETE", url+"/api/credential/"+id, nil)
			req.Header.Set("authorization", auth)
			if resp, err := client.Do(req); err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
			status = post()
		}
		msg := "credential seeded for " + k.IntegrationID
		if status < 200 || status > 299 {
			msg = "credential seed failed for " + k.IntegrationID
		}
		if logPath != "" {
			// Append the same log line without reading and rewriting the
			// whole log file (and changing its inode) for every API key.
			if fi, err := os.Lstat(logPath); err == nil &&
				nativeCreatePrivateFileOK(fi, true) && fi.Size() <= 16<<20 {
				nativeCreateAppendLog(logPath, "[trich-opencode] "+msg+"\n")
			}
		}
	}
}

func nativeEnsureReuse(req containerSupervisorRequest, action string) (*containerSupervisorResponse, bool) {
	if req.Runtime == "" || req.BufferID == "" || req.WorkspaceID == "" || req.ContextID == "" || req.Work == "" {
		return nil, false
	}
	if !nativeBufIDRe.MatchString(req.BufferID) || !nativeBufIDRe.MatchString(req.WorkspaceID) {
		return nil, false
	}
	// Metadata and runtime path safety.
	metadataDir := filepath.Join(req.Runtime, "opencode", "buffers", req.BufferID)
	metaPath := filepath.Join(metadataDir, "server.json")
	metaData, ok := nativeReadPrivate(metaPath, 1024*1024)
	if !ok {
		return nil, false
	}
	var meta map[string]any
	if json.Unmarshal(metaData, &meta) != nil || meta == nil {
		return nil, false
	}
	strField := func(k string) string {
		v, _ := meta[k].(string)
		return v
	}
	container := strField("container")
	runtimeKind := strField("runtime")
	if !nativeContainerNameRe.MatchString(container) || (runtimeKind != "docker" && runtimeKind != "podman") {
		return nil, false
	}
	if req.RuntimeKind != "" && req.RuntimeKind != "auto" && req.RuntimeKind != runtimeKind {
		return nil, false
	}
	if req.ContextID != strField("context") && req.ContextID != strField("context_id") {
		return nil, false
	}
	if req.Work != strField("work") {
		return nil, false
	}
	metaBufferID := strField("buffer_id")
	if metaBufferID == "" {
		metaBufferID = strField("buffer")
	}
	if metaBufferID != req.BufferID {
		return nil, false
	}
	metaWorkspaceID := strField("workspace_id")
	if metaWorkspaceID == "" {
		metaWorkspaceID = strField("workspace")
	}
	if metaWorkspaceID != req.WorkspaceID {
		return nil, false
	}
	if req.Image != "" && meta["image"] != nil {
		if metaImage := strField("image"); metaImage != "" && metaImage != req.Image {
			return nil, false
		}
	}
	expected := false
	for _, n := range nativeExpectedBufferNames(req.Runtime, req.ContextID, req.BufferID) {
		if n == container {
			expected = true
			break
		}
	}
	if !expected {
		return nil, false
	}
	rtPath := nativeFindRuntime(runtimeKind)
	if rtPath == "" {
		return nil, false
	}
	running, labels, pid, ok := nativeInspectReuse(rtPath, container)
	if !ok || !running {
		return nil, false
	}
	if !nativeLabelsOwnedBuffer(labels, nativeRuntimeHash(req.Runtime), req.ContextID, req.Work, req.BufferID, req.WorkspaceID) {
		return nil, false
	}
	port, ok := nativeDiscoverPort(rtPath, container)
	if !ok {
		return nil, false
	}
	passwordData, ok := nativeReadPrivate(filepath.Join(metadataDir, "password"), 4096)
	if !ok {
		return nil, false
	}
	password := strings.TrimSpace(string(passwordData))
	if password == "" || strings.ContainsAny(password, "\r\n\x00") {
		return nil, false
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	version, ok := nativeHealth(url, password)
	if !ok {
		return nil, false
	}
	// Verify the requested mount selection matches the saved metadata.
	metaMounts := []containerMount{}
	if rawMounts, ok := meta["mounts"].([]any); ok {
		for _, item := range rawMounts {
			obj, ok := item.(map[string]any)
			if !ok {
				return nil, false
			}
			p, _ := obj["path"].(string)
			if p == "" || !filepath.IsAbs(p) {
				return nil, false
			}
			ro := 0
			if v, ok := obj["ro"].(float64); ok && v != 0 {
				ro = 1
			}
			metaMounts = append(metaMounts, containerMount{Path: filepath.Clean(p), Ro: ro})
		}
	}
	if canonicalMountsJSON(metaMounts) != canonicalMountsJSON(req.Mounts) {
		return nil, false
	}
	// Update metadata (url/port/version/pid) preserving the schema fields.
	meta["url"] = url
	meta["port"] = port
	if version != "" {
		meta["version"] = version
	}
	if pid > 0 {
		meta["pid"] = pid
	}
	if err := nativeWritePrivate(metaPath, append(mustPrettyJSON(meta), '\n')); err != nil {
		return nil, false
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	if _, ok := nativeReadPrivate(logPath, 16<<20); ok {
		_ = nativeWritePrivate(logPath, append(mustReadPrivate(logPath), []byte(fmt.Sprintf(
			"[trich-opencode] reusing container=%s buffer=%s workspace=%s runtime=%s url=%s version=%s\n",
			container, req.BufferID, req.WorkspaceID, runtimeKind, url, version))...))
	}
	authPath := strField("auth_path")
	if authPath == "" {
		home := os.Getenv("HOME")
		if home != "" {
			authPath = filepath.Join(home, ".local", "share", "opencode", "auth.json")
		}
	}
	nativeSeedCredentials(url, password, logPath, authPath)
	trueVal := true
	mounts := append([]containerMount(nil), req.Mounts...)
	for i := range mounts {
		mounts[i].Path = filepath.Clean(mounts[i].Path)
	}
	mountsHash := ""
	if h, ok := meta["mounts_hash"].(string); ok {
		mountsHash = h
	}
	selected := make([]string, 0, len(mounts))
	for _, m := range mounts {
		selected = append(selected, m.Path)
	}
	sort.Strings(selected)
	return &containerSupervisorResponse{
		Schema:         "trich-opencode-ensure/v1",
		Action:         "reused",
		OK:             &trueVal,
		URL:            url,
		PasswordFile:   filepath.Join(metadataDir, "password"),
		MetadataDir:    metadataDir,
		Container:      container,
		ContainerName:  container,
		ContainerID:    strField("container_id"),
		BufferID:       req.BufferID,
		WorkspaceID:    req.WorkspaceID,
		Context:        req.ContextID,
		Work:           req.Work,
		Mounts:         mounts,
		SelectedMounts: selected,
		MountsHash:     mountsHash,
		Runtime:        runtimeKind,
		Image:          strField("image"),
		Version:        version,
		State:          "running",
		Running:        &trueVal,
		Healthy:        &trueVal,
	}, true
}

func mustReadPrivate(path string) []byte {
	data, _ := nativeReadPrivate(path, 16<<20)
	return data
}

func mustPrettyJSON(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return b
}
