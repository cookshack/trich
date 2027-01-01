package logic

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Native happy-path fast paths for the per-buffer supervisor actions used by
// the service: stop, status, logs, and restart. Anything unsupported,
// uncertain, foreign, stale, or failing returns handled=false so the caller
// spawns the Node supervisor and reproduces its exact behavior/errors.

var (
	nativeMetaSecretKeyRe = regexp.MustCompile(`(?i)^(password|passwd|authorization|token|secret|opencode_password)$`)
	nativeMetaLoopbackRe  = regexp.MustCompile(`^http://127\.0\.0\.1:([0-9]+)$`)
	nativeMetaContainerRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{0,128}$`)
)

type nativeBufferMeta struct {
	URL                string
	Port               int
	Pid                int
	Container          string
	ContainerID        string
	Runtime            string
	RuntimeKind        string
	Context            string
	Work               string
	Image              string
	Version            string
	BufferID           string
	WorkspaceID        string
	Worktree           string
	WorktreePresent    bool
	DataDir            string
	DataDirPresent     bool
	AuthPath           string
	AuthPathPresent    bool
	Home               string
	HomePresent        bool
	OpencodeBin        string
	OpencodeBinPresent bool
	ExplicitPort       *int
	Mounts             []containerMount
	MountsPresent      bool
	MountsCanonical    string
	MountsHash         string
}

func nativeHostAuthPath() string {
	home := os.Getenv("HOME")
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "opencode", "auth.json")
}

func nativeMetaStringValue(v any, allowEmpty bool) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	if s == "" && !allowEmpty {
		return "", false
	}
	if servicePathHasControl(s) {
		return "", false
	}
	return s, true
}

func nativeMetaPathValue(v any, optional bool) (string, bool) {
	if v == nil {
		return "", optional
	}
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	if s == "" {
		return "", optional
	}
	if len(s) > 4096 || servicePathHasControl(s) || strings.Contains(s, ":") ||
		!strings.HasPrefix(s, "/") || s == "/" {
		return "", false
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", false
		}
	}
	clean := filepath.Clean(s)
	if clean == "/" || servicePathHasControl(clean) || strings.Contains(clean, ":") {
		return "", false
	}
	return clean, true
}

func nativeMetaIntValue(v any) (int, bool) {
	check := func(n int64) (int, bool) {
		if n < 0 || int64(int(n)) != n {
			return 0, false
		}
		return int(n), true
	}
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return check(n)
		}
		if f, err := x.Float64(); err == nil && f == float64(int64(f)) {
			return check(int64(f))
		}
	case float64:
		if x == float64(int64(x)) {
			return check(int64(x))
		}
	case int:
		return check(int64(x))
	}
	return 0, false
}

func nativeMetaRoValue(v any) (int, bool) {
	if v == nil {
		return 0, true
	}
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case json.Number:
		n, err := strconv.Atoi(x.String())
		if err == nil && (n == 0 || n == 1) {
			return n, true
		}
	case float64:
		if x == 0 || x == 1 {
			return int(x), true
		}
	}
	return 0, false
}

func nativeDecodeMetaObject(data []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, false
	}
	obj, ok := root.(map[string]any)
	if !ok || obj == nil {
		return nil, false
	}
	return obj, true
}

func nativeReadBufferMeta(metadataDir, expectedBufferID string) (nativeBufferMeta, bool) {
	var out nativeBufferMeta
	path := filepath.Join(metadataDir, "server.json")
	data, ok := nativeReadPrivate(path, 64*1024)
	if !ok {
		return out, false
	}
	raw, ok := nativeDecodeMetaObject(data)
	if !ok {
		return out, false
	}
	for k := range raw {
		if nativeMetaSecretKeyRe.MatchString(k) {
			return out, false
		}
	}
	urlVal, ok := nativeMetaStringValue(raw["url"], false)
	if !ok {
		return out, false
	}
	containerVal, ok := nativeMetaStringValue(raw["container"], false)
	if !ok || !containerNameValid(containerVal) {
		return out, false
	}
	runtimeVal, ok := nativeMetaStringValue(raw["runtime"], false)
	if !ok || (runtimeVal != "docker" && runtimeVal != "podman") {
		return out, false
	}
	workVal, ok := nativeMetaPathValue(raw["work"], false)
	if !ok {
		return out, false
	}
	imageVal, ok := nativeMetaStringValue(raw["image"], false)
	if !ok {
		return out, false
	}
	versionVal, ok := nativeMetaStringValue(raw["version"], true)
	if !ok {
		return out, false
	}
	portVal, ok := nativeMetaIntValue(raw["port"])
	if !ok || portVal < 1 || portVal > 65535 {
		return out, false
	}
	pidVal, ok := nativeMetaIntValue(raw["pid"])
	if !ok {
		return out, false
	}
	m := nativeMetaLoopbackRe.FindStringSubmatch(urlVal)
	if m == nil {
		return out, false
	}
	urlPort, err := strconv.Atoi(m[1])
	if err != nil || urlPort != portVal {
		return out, false
	}

	contextSet := false
	contextVal := ""
	if v, present := raw["context"]; present {
		s, ok := nativeMetaStringValue(v, true)
		if !ok {
			return out, false
		}
		contextVal = s
		contextSet = true
	}
	if v, present := raw["context_id"]; present {
		s, ok := nativeMetaStringValue(v, true)
		if !ok {
			return out, false
		}
		if !contextSet {
			contextVal = s
		}
	}
	if contextVal == "" {
		return out, false
	}

	for _, k := range []string{"buffer_id", "buffer", "workspace_id", "workspace"} {
		if v, present := raw[k]; present {
			if _, ok := v.(string); !ok {
				return out, false
			}
		}
	}
	bufferVal := ""
	if v, ok := raw["buffer_id"].(string); ok {
		bufferVal = v
	} else if v, ok := raw["buffer"].(string); ok {
		bufferVal = v
	}
	if bufferVal == "" {
		bufferVal = expectedBufferID
	}
	if !nativeBufIDRe.MatchString(bufferVal) {
		return out, false
	}
	if expectedBufferID != "" && bufferVal != expectedBufferID {
		return out, false
	}
	workspaceVal := ""
	if v, ok := raw["workspace_id"].(string); ok {
		workspaceVal = v
	} else if v, ok := raw["workspace"].(string); ok {
		workspaceVal = v
	}
	if workspaceVal == "" {
		workspaceVal = bufferVal
	}
	if !nativeBufIDRe.MatchString(workspaceVal) {
		return out, false
	}

	runtimeKind := runtimeVal
	if v, present := raw["runtime_kind"]; present {
		s, ok := nativeMetaStringValue(v, false)
		if !ok || (s != "docker" && s != "podman") || s != runtimeVal {
			return out, false
		}
		runtimeKind = s
	}

	var explicitPort *int
	if v, present := raw["explicit_port"]; present && v != nil {
		n, ok := nativeMetaIntValue(v)
		if !ok || n < 1 || n > 65535 {
			return out, false
		}
		explicitPort = &n
	}

	opencodeBin := ""
	binPresent := false
	entrypointPresent := false
	if v, present := raw["opencode_bin"]; present {
		s, ok := nativeMetaStringValue(v, true)
		if !ok {
			return out, false
		}
		opencodeBin = s
		binPresent = true
	}
	if v, present := raw["entrypoint"]; present {
		s, ok := nativeMetaStringValue(v, true)
		if !ok {
			return out, false
		}
		if binPresent && s != opencodeBin {
			return out, false
		}
		opencodeBin = s
		entrypointPresent = true
	}

	worktree := ""
	worktreePresent := false
	if v, present := raw["worktree_dir"]; present {
		s, ok := nativeMetaPathValue(v, true)
		if !ok {
			return out, false
		}
		worktree = s
		worktreePresent = true
	}
	if v, present := raw["worktree"]; present {
		s, ok := nativeMetaPathValue(v, true)
		if !ok {
			return out, false
		}
		if worktree != "" && s != "" && worktree != s {
			return out, false
		}
		if worktree == "" {
			worktree = s
		}
		worktreePresent = true
	}

	dataDir := ""
	dataDirPresent := false
	if v, present := raw["data_dir"]; present {
		s, ok := nativeMetaPathValue(v, true)
		if !ok {
			return out, false
		}
		dataDir = s
		dataDirPresent = true
	}
	authPath := ""
	authPathPresent := false
	if v, present := raw["auth_path"]; present {
		s, ok := nativeMetaPathValue(v, true)
		if !ok {
			return out, false
		}
		authPath = s
		authPathPresent = true
	}
	home := ""
	homePresent := false
	if v, present := raw["home"]; present {
		s, ok := nativeMetaPathValue(v, true)
		if !ok {
			return out, false
		}
		home = s
		homePresent = true
	}

	containerID := ""
	if v, present := raw["container_id"]; present && v != nil {
		s, ok := v.(string)
		if !ok || !nativeMetaContainerRe.MatchString(s) {
			return out, false
		}
		containerID = s
	}

	mounts := []containerMount{}
	mountsPresent := false
	if v, present := raw["mounts"]; present {
		mountsPresent = true
		if v != nil {
			arr, ok := v.([]any)
			if !ok {
				return out, false
			}
			seen := map[string]bool{}
			for _, item := range arr {
				obj, ok := item.(map[string]any)
				if !ok || obj == nil {
					return out, false
				}
				rawPath, ok := obj["path"].(string)
				if !ok || rawPath == "" {
					return out, false
				}
				p, ok := nativeMetaPathValue(rawPath, false)
				if !ok || p != rawPath {
					return out, false
				}
				ro, ok := nativeMetaRoValue(obj["ro"])
				if !ok {
					return out, false
				}
				if seen[p] {
					return out, false
				}
				seen[p] = true
				mounts = append(mounts, containerMount{Path: p, Ro: ro})
			}
		}
	}
	sort.Slice(mounts, func(i, j int) bool { return mounts[i].Path < mounts[j].Path })
	canonical := nativeMountsCanonicalJSON(mounts)
	if v, present := raw["selected_mounts"]; present {
		arr, ok := v.([]any)
		if !ok {
			return out, false
		}
		selected := make([]string, 0, len(arr))
		for _, item := range arr {
			s, ok := item.(string)
			if !ok || s == "" {
				return out, false
			}
			selected = append(selected, s)
		}
		sort.Strings(selected)
		paths := make([]string, 0, len(mounts))
		for _, mnt := range mounts {
			paths = append(paths, mnt.Path)
		}
		sort.Strings(paths)
		if strings.Join(selected, "\x00") != strings.Join(paths, "\x00") {
			return out, false
		}
	}
	if v, present := raw["mounts_canonical"]; present {
		s, ok := v.(string)
		if !ok || s != canonical {
			return out, false
		}
	}
	if v, present := raw["mounts_hash"]; present {
		s, ok := v.(string)
		if !ok || len(s) != 64 || s != sha256HexBytes([]byte(canonical)) {
			return out, false
		}
	}

	return nativeBufferMeta{
		URL:                urlVal,
		Port:               portVal,
		Pid:                pidVal,
		Container:          containerVal,
		ContainerID:        containerID,
		Runtime:            runtimeVal,
		RuntimeKind:        runtimeKind,
		Context:            contextVal,
		Work:               workVal,
		Image:              imageVal,
		Version:            versionVal,
		BufferID:           bufferVal,
		WorkspaceID:        workspaceVal,
		Worktree:           worktree,
		WorktreePresent:    worktreePresent,
		DataDir:            dataDir,
		DataDirPresent:     dataDirPresent,
		AuthPath:           authPath,
		AuthPathPresent:    authPathPresent,
		Home:               home,
		HomePresent:        homePresent,
		OpencodeBin:        opencodeBin,
		OpencodeBinPresent: binPresent || entrypointPresent,
		ExplicitPort:       explicitPort,
		Mounts:             mounts,
		MountsPresent:      mountsPresent,
		MountsCanonical:    canonical,
		MountsHash:         sha256HexBytes([]byte(canonical)),
	}, true
}

func nativeActionRuntime(req containerSupervisorRequest) (string, bool) {
	if !nativeBufIDRe.MatchString(req.BufferID) || !nativeBufIDRe.MatchString(req.WorkspaceID) {
		return "", false
	}
	if req.Runtime == "" || servicePathHasControl(req.Runtime) {
		return "", false
	}
	runtime := filepath.Clean(req.Runtime)
	if !filepath.IsAbs(runtime) || runtime == "/" || runtime == "." {
		return "", false
	}
	return runtime, true
}

func nativeCheckParentDirs(runtime, metadataDir string) bool {
	if filepath.Dir(metadataDir) != filepath.Join(runtime, "opencode", "buffers") {
		return false
	}
	for _, dir := range []string{filepath.Join(runtime, "opencode"), filepath.Join(runtime, "opencode", "buffers")} {
		fi, err := os.Lstat(dir)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return false
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
			return false
		}
	}
	return true
}

func nativeLoadActionBuffer(metadataDir, runtime string, req containerSupervisorRequest) (nativeBufferMeta, bool) {
	var meta nativeBufferMeta
	if !nativeCreateValidatePrivateDir(runtime) {
		return meta, false
	}
	if !nativeCheckParentDirs(runtime, metadataDir) {
		return meta, false
	}
	if !nativeCreateValidatePrivateDir(metadataDir) {
		return meta, false
	}
	meta, ok := nativeReadBufferMeta(metadataDir, req.BufferID)
	if !ok {
		return meta, false
	}
	if meta.BufferID != req.BufferID || meta.WorkspaceID != req.WorkspaceID {
		return meta, false
	}
	return meta, true
}

func nativeExpectedContainerForMeta(runtime string, meta nativeBufferMeta) (string, bool) {
	names := nativeExpectedBufferNames(runtime, meta.Context, meta.BufferID)
	for _, name := range names {
		if name == meta.Container {
			return names[0], true
		}
	}
	return "", false
}

func nativeStatusBuffer(req containerSupervisorRequest) (*containerSupervisorResponse, bool) {
	runtime, ok := nativeActionRuntime(req)
	if !ok {
		return nil, false
	}
	metadataDir := filepath.Join(runtime, "opencode", "buffers", req.BufferID)
	meta, ok := nativeLoadActionBuffer(metadataDir, runtime, req)
	if !ok {
		return nil, false
	}
	if _, ok := nativeExpectedContainerForMeta(runtime, meta); !ok {
		return nil, false
	}
	rtPath := nativeFindRuntime(meta.Runtime)
	if rtPath == "" || (meta.Runtime != "docker" && meta.Runtime != "podman") {
		return nil, false
	}
	info, err := nativeInspect(rtPath, meta.Container)
	if err != nil || !info.exists || !info.running || !info.labelsKnown {
		return nil, false
	}
	if !nativeLabelsOwnedBuffer(info.labels, nativeRuntimeHash(runtime), meta.Context,
		meta.Work, meta.BufferID, meta.WorkspaceID) {
		return nil, false
	}
	pwData, ok := nativeReadPrivate(filepath.Join(metadataDir, "password"), 4096)
	if !ok {
		return nil, false
	}
	password := strings.TrimSpace(string(pwData))
	if password == "" || strings.ContainsAny(password, "\r\n\x00") {
		return nil, false
	}
	version, ok := nativeHealthTimeout(meta.URL, password, 3*time.Second)
	if !ok {
		return nil, false
	}
	if version == "" {
		version = meta.Version
	}
	trueVal := true
	mounts := append([]containerMount(nil), meta.Mounts...)
	return &containerSupervisorResponse{
		Schema:        "trich-opencode-status/v1",
		State:         "running",
		Running:       &trueVal,
		Healthy:       &trueVal,
		RuntimeDir:    runtime,
		MetadataDir:   metadataDir,
		PasswordFile:  filepath.Join(metadataDir, "password"),
		Log:           filepath.Join(metadataDir, "opencode.log"),
		Container:     meta.Container,
		ContainerName: meta.Container,
		ContainerID:   meta.ContainerID,
		Runtime:       meta.Runtime,
		URL:           meta.URL,
		Port:          meta.Port,
		Pid:           meta.Pid,
		Work:          meta.Work,
		Context:       meta.Context,
		Worktree:      meta.Worktree,
		DataDir:       meta.DataDir,
		BufferID:      meta.BufferID,
		WorkspaceID:   meta.WorkspaceID,
		Image:         meta.Image,
		Version:       version,
		Mounts:        mounts,
		AuthPath:      meta.AuthPath,
		Home:          meta.Home,
		RuntimeKind:   meta.Runtime,
		OpencodeBin:   meta.OpencodeBin,
		ExplicitPort:  meta.ExplicitPort,
		Metadata:      filepath.Join(metadataDir, "server.json"),
		LogPath:       filepath.Join(metadataDir, "opencode.log"),
	}, true
}

func nativeStopRedactor(meta nativeBufferMeta, metadataDir string) *nativeCreateRedactor {
	red := &nativeCreateRedactor{}
	nativeCreateCollectAuthSecrets(red, nativeHostAuthPath())
	nativeCreateCollectAuthSecrets(red, meta.AuthPath)
	red.add(os.Getenv("EXA_API_KEY"))
	if data, ok := nativeReadPrivate(filepath.Join(metadataDir, "password"), 4096); ok {
		pw := strings.TrimSpace(string(data))
		if pw != "" && !strings.ContainsAny(pw, "\r\n\x00") {
			red.add(pw)
			red.add("opencode:" + pw)
			red.add(nativeBasicAuth(pw))
		}
	}
	return red
}

func nativeStopBuffer(req containerSupervisorRequest) (*containerSupervisorResponse, bool) {
	runtime, ok := nativeActionRuntime(req)
	if !ok {
		return nil, false
	}
	metadataDir := filepath.Join(runtime, "opencode", "buffers", req.BufferID)
	meta, ok := nativeLoadActionBuffer(metadataDir, runtime, req)
	if !ok {
		return nil, false
	}
	if _, ok := nativeExpectedContainerForMeta(runtime, meta); !ok {
		return nil, false
	}
	rtPath := nativeFindRuntime(meta.Runtime)
	if rtPath == "" || (meta.Runtime != "docker" && meta.Runtime != "podman") {
		return nil, false
	}
	info, err := nativeInspect(rtPath, meta.Container)
	if err != nil || !info.exists || !info.running || !info.labelsKnown {
		return nil, false
	}
	if !nativeLabelsOwnedBuffer(info.labels, nativeRuntimeHash(runtime), meta.Context,
		meta.Work, meta.BufferID, meta.WorkspaceID) {
		return nil, false
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	logExists := false
	if fi, err := os.Lstat(logPath); err == nil {
		if !nativeCreatePrivateFileOK(fi, true) {
			return nil, false
		}
		logExists = true
	} else if !os.IsNotExist(err) {
		return nil, false
	}
	for _, name := range []string{"server.json", "password", "password.env", "auth-placeholder.json"} {
		p := filepath.Join(metadataDir, name)
		fi, err := os.Lstat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !nativeCreatePrivateFileOK(fi, false) {
			return nil, false
		}
	}

	red := nativeStopRedactor(meta, metadataDir)
	if logExists {
		nativeCreateFetchLogs(rtPath, meta.Container, logPath, red)
	}
	code, _, _, err := nativeRun(rtPath, []string{"stop", "-t", "2", meta.Container}, 15*time.Second)
	if err != nil {
		return nil, false
	}
	if code != 0 {
		after, aerr := nativeInspect(rtPath, meta.Container)
		if aerr != nil || (after.exists && after.running) {
			return nil, false
		}
	}
	code, _, _, err = nativeRun(rtPath, []string{"rm", "-f", meta.Container}, 15*time.Second)
	if err != nil {
		return nil, false
	}
	if code != 0 {
		after, aerr := nativeInspect(rtPath, meta.Container)
		if aerr != nil || after.exists {
			return nil, false
		}
	}
	cleaned := []string{}
	for _, name := range []string{"server.json", "password", "password.env", "auth-placeholder.json"} {
		p := filepath.Join(metadataDir, name)
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			continue
		}
		if !nativeCreateRemovePrivateFile(p) {
			return nil, false
		}
		cleaned = append(cleaned, name)
	}
	if logExists {
		nativeCreateLogLine(logPath, red, "stopped container="+meta.Container+" buffer="+meta.BufferID)
	}
	falseVal := false
	trueVal := true
	return &containerSupervisorResponse{
		Schema:       "trich-opencode-stop/v1",
		Stopped:      &trueVal,
		NotRunning:   &falseVal,
		RuntimeDir:   runtime,
		MetadataDir:  metadataDir,
		PasswordFile: filepath.Join(metadataDir, "password"),
		Log:          logPath,
		BufferID:     meta.BufferID,
		WorkspaceID:  meta.WorkspaceID,
		Container:    meta.Container,
		Runtime:      meta.Runtime,
		Cleaned:      cleaned,
	}, true
}

func nativeLogsRedactor(runtime string, meta *nativeBufferMeta, metadataDir string) *nativeCreateRedactor {
	red := &nativeCreateRedactor{}
	nativeCreateCollectAuthSecrets(red, nativeHostAuthPath())
	if meta != nil {
		nativeCreateCollectAuthSecrets(red, meta.AuthPath)
	}
	red.add(os.Getenv("EXA_API_KEY"))
	if data, ok := nativeReadPrivate(filepath.Join(metadataDir, "password"), 4096); ok {
		pw := strings.TrimSpace(string(data))
		if pw != "" && !strings.ContainsAny(pw, "\r\n\x00") {
			red.add(pw)
			red.add("opencode:" + pw)
			red.add(nativeBasicAuth(pw))
		}
	}
	return red
}

func nativeTailPrivateLog(path string, lineCount int) (string, bool) {
	if lineCount == 0 {
		return "", true
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() ||
		fi.Mode().Perm()&0o077 != 0 || fi.Size() < 0 {
		return "", false
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", false
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil || fst.Mode()&os.ModeSymlink != 0 || !fst.Mode().IsRegular() ||
		fst.Mode().Perm()&0o077 != 0 || !os.SameFile(fi, fst) {
		return "", false
	}
	if st, ok := fst.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return "", false
	}
	const maxRead = int64(512 * 1024)
	size := fst.Size()
	start := int64(0)
	if size > maxRead {
		start = size - maxRead
	}
	buf := make([]byte, size-start)
	if len(buf) > 0 {
		n, rerr := f.ReadAt(buf, start)
		if rerr != nil && !(rerr == io.EOF && n == len(buf)) {
			return "", false
		}
		buf = buf[:n]
	}
	text := string(buf)
	if start > 0 {
		if idx := strings.IndexByte(text, '\n'); idx >= 0 {
			text = text[idx+1:]
		}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > lineCount {
		lines = lines[len(lines)-lineCount:]
	}
	if len(lines) == 0 {
		return "", true
	}
	return strings.Join(lines, "\n") + "\n", true
}

func nativeLogsBuffer(req containerSupervisorRequest) (*containerSupervisorResponse, bool) {
	runtime, ok := nativeActionRuntime(req)
	if !ok {
		return nil, false
	}
	if !nativeCreateValidatePrivateDir(runtime) {
		return nil, false
	}
	metadataDir := filepath.Join(runtime, "opencode", "buffers", req.BufferID)
	if !nativeCheckParentDirs(runtime, metadataDir) {
		return nil, false
	}
	var metaPtr *nativeBufferMeta
	if _, err := os.Lstat(filepath.Join(metadataDir, "server.json")); err == nil {
		meta, ok := nativeReadBufferMeta(metadataDir, req.BufferID)
		if !ok {
			return nil, false
		}
		metaPtr = &meta
	} else if !os.IsNotExist(err) {
		return nil, false
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	text, ok := nativeTailPrivateLog(logPath, 80)
	if !ok {
		return nil, false
	}
	red := nativeLogsRedactor(runtime, metaPtr, metadataDir)
	text = red.redact(text)
	workspaceID := req.WorkspaceID
	if metaPtr != nil && metaPtr.WorkspaceID != "" {
		workspaceID = metaPtr.WorkspaceID
	}
	return &containerSupervisorResponse{
		Schema:      "trich-opencode-logs/v1",
		RuntimeDir:  runtime,
		MetadataDir: metadataDir,
		Log:         logPath,
		BufferID:    req.BufferID,
		WorkspaceID: workspaceID,
		Logs:        text,
	}, true
}

func nativeMetaContains(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

func nativeRestartPreflight(meta nativeBufferMeta, metadataDir, placeholder string) ([]nativeCreateMountEntry, string, string, bool) {
	if meta.Work == "" || !meta.WorktreePresent || meta.Worktree == "" ||
		!meta.DataDirPresent || meta.DataDir == "" ||
		!meta.AuthPathPresent || meta.AuthPath == "" ||
		!meta.HomePresent || meta.Home == "" || meta.Image == "" || !meta.MountsPresent {
		return nil, "", "", false
	}
	home, exists, err := nativeCreateCanonicalPath(meta.Home, "--home", meta.Home, false, "dir")
	if err != nil || !exists || home != meta.Home {
		return nil, "", "", false
	}
	work, exists, err := nativeCreateCanonicalPath(meta.Work, "--cwd", meta.Home, true, "dir")
	if err != nil || !exists || work != meta.Work {
		return nil, "", "", false
	}
	for _, m := range meta.Mounts {
		p, exists, err := nativeCreateCanonicalPath(m.Path, "saved selected mount", meta.Home, true, "dir")
		if err != nil || !exists || p != m.Path {
			return nil, "", "", false
		}
	}
	for _, saved := range []struct {
		label      string
		path       string
		isWorktree bool
	}{
		{label: "saved worktree root", path: meta.Worktree, isWorktree: true},
		{label: "saved data dir", path: meta.DataDir},
	} {
		p, exists, err := nativeCreateCanonicalPath(saved.path, saved.label, meta.Home, false, "dir")
		if err != nil || p != saved.path {
			return nil, "", "", false
		}
		if exists {
			fi, lerr := os.Lstat(saved.path)
			if lerr != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
				return nil, "", "", false
			}
			if saved.isWorktree {
				if !nativeCreateWorktreeDirOK(fi) {
					return nil, "", "", false
				}
			} else if !nativeCreatePrivateDirOK(fi) {
				return nil, "", "", false
			}
		}
	}
	if meta.AuthPath != placeholder {
		ap, exists, err := nativeCreateCanonicalPath(meta.AuthPath, "saved auth path", meta.Home, true, "file")
		if err != nil || !exists || ap != meta.AuthPath {
			return nil, "", "", false
		}
	} else if fi, err := os.Lstat(meta.AuthPath); err == nil {
		if !nativeCreatePrivateFileOK(fi, false) {
			return nil, "", "", false
		}
	} else if !os.IsNotExist(err) {
		return nil, "", "", false
	}
	if fi, err := os.Lstat(filepath.Join(metadataDir, "password")); err == nil {
		if !nativeCreatePrivateFileOK(fi, true) {
			return nil, "", "", false
		}
	} else if !os.IsNotExist(err) {
		return nil, "", "", false
	}
	if fi, err := os.Lstat(filepath.Join(metadataDir, "opencode.log")); err == nil {
		if !nativeCreatePrivateFileOK(fi, true) {
			return nil, "", "", false
		}
	} else if !os.IsNotExist(err) {
		return nil, "", "", false
	}

	githubignore, gitignoreExists, ok := nativeCreateOptionalPath(
		filepath.Join(meta.Home, ".gitignore"), ".gitignore mount", meta.Home, "file")
	if !ok {
		return nil, "", "", false
	}
	configFile, configExists, ok := nativeCreateOptionalPath(
		filepath.Join(meta.Home, ".config", "opencode", "opencode.json"), "config mount", meta.Home, "file")
	if !ok {
		return nil, "", "", false
	}
	agentsDir, agentsExists, ok := nativeCreateOptionalPath(
		filepath.Join(meta.Work, "agents"), "agents mount", meta.Home, "dir")
	if !ok {
		return nil, "", "", false
	}
	entries := make([]nativeCreateMountEntry, 0, 5+len(meta.Mounts))
	entries = append(entries, nativeCreateMountEntry{src: meta.Work, dest: meta.Work, label: "workspace", kind: "dir"})
	for _, m := range meta.Mounts {
		entries = append(entries, nativeCreateMountEntry{
			src: m.Path, dest: m.Path, ro: m.Ro, label: "selected", kind: "dir",
		})
	}
	if gitignoreExists {
		entries = append(entries, nativeCreateMountEntry{
			src: githubignore, dest: nativeCreateContainerHome + "/.gitignore", ro: 1, label: "gitignore", kind: "file",
		})
	}
	entries = append(entries,
		nativeCreateMountEntry{src: meta.DataDir, dest: nativeCreateContainerDataDir, label: "data", kind: "dir"},
		nativeCreateMountEntry{src: meta.AuthPath, dest: nativeCreateContainerAuthPath, ro: 1, label: "auth", kind: "file"},
		nativeCreateMountEntry{src: meta.Worktree, dest: meta.Worktree, label: "worktree", kind: "dir"},
	)
	if configExists {
		entries = append(entries, nativeCreateMountEntry{
			src: configFile, dest: nativeCreateContainerHome + "/.config/opencode/opencode.json", ro: 1, label: "config", kind: "file",
		})
	}
	if agentsExists {
		entries = append(entries, nativeCreateMountEntry{
			src: agentsDir, dest: nativeCreateContainerHome + "/.config/opencode/agent", ro: 1, label: "agents", kind: "dir",
		})
	}
	if !nativeCreateValidateMountEntries(entries) {
		return nil, "", "", false
	}
	return entries, home, work, true
}

func nativeRestartBuffer(req containerSupervisorRequest, opts nativeCreateOptions) (*containerSupervisorResponse, bool) {
	runtime, ok := nativeActionRuntime(req)
	if !ok {
		return nil, false
	}
	if !nativeCreateValidatePrivateDir(runtime) {
		return nil, false
	}
	opencodeDir := filepath.Join(runtime, "opencode")
	buffersDir := filepath.Join(opencodeDir, "buffers")
	metadataDir := filepath.Join(buffersDir, req.BufferID)
	for _, dir := range []string{opencodeDir, buffersDir, metadataDir} {
		if !nativeCreateValidatePrivateDir(dir) {
			return nil, false
		}
	}
	meta, ok := nativeReadBufferMeta(metadataDir, req.BufferID)
	if !ok || meta.BufferID != req.BufferID || meta.WorkspaceID != req.WorkspaceID {
		return nil, false
	}
	name, ok := nativeExpectedContainerForMeta(runtime, meta)
	if !ok {
		return nil, false
	}
	image := nativeCreateNormalizeImage(meta.Image)
	if strings.TrimSpace(image) == "" || nativeCreateHasControl(image) {
		return nil, false
	}
	placeholder, _, perr := nativeCreateCanonicalPath(
		filepath.Join(metadataDir, "auth-placeholder.json"), "auth placeholder", meta.Home, false, "")
	if perr != nil {
		return nil, false
	}
	entries, home, work, ok := nativeRestartPreflight(meta, metadataDir, placeholder)
	if !ok {
		return nil, false
	}
	rtPath := nativeFindRuntime(meta.Runtime)
	if rtPath == "" || (meta.Runtime != "docker" && meta.Runtime != "podman") {
		return nil, false
	}
	info, err := nativeInspect(rtPath, meta.Container)
	if err != nil || !info.exists || !info.labelsKnown {
		return nil, false
	}
	if !nativeLabelsOwnedBuffer(info.labels, nativeRuntimeHash(runtime), meta.Context,
		meta.Work, meta.BufferID, meta.WorkspaceID) {
		return nil, false
	}

	if info.running {
		code, _, _, err := nativeRun(rtPath, []string{"stop", "-t", "2", meta.Container}, 15*time.Second)
		if err != nil {
			return nil, false
		}
		if code != 0 {
			after, aerr := nativeInspect(rtPath, meta.Container)
			if aerr != nil || (after.exists && after.running) {
				return nil, false
			}
		}
	}
	code, _, _, err := nativeRun(rtPath, []string{"rm", "-f", meta.Container}, 15*time.Second)
	if err != nil {
		return nil, false
	}
	if code != 0 {
		after, aerr := nativeInspect(rtPath, meta.Container)
		if aerr != nil || after.exists {
			return nil, false
		}
	}

	ensureOutput, ok := nativeCreateEnsureImage(opts, meta.Runtime, rtPath, image)
	if !ok {
		return nil, false
	}
	if !nativeCreateEnsurePrivateDir(runtime, "runtime dir") ||
		!nativeCreateEnsurePrivateDir(opencodeDir, "opencode metadata dir") ||
		!nativeCreateEnsurePrivateDir(buffersDir, "buffer metadata root") ||
		!nativeCreateEnsurePrivateDir(metadataDir, "buffer metadata dir") ||
		!nativeCreateEnsurePrivateDir(meta.DataDir, "private opencode data dir") ||
		!nativeCreateEnsureWorktreeRoot(meta.Worktree) {
		return nil, false
	}
	if meta.AuthPath == placeholder {
		if _, err := os.Lstat(placeholder); os.IsNotExist(err) {
			if err := nativeWritePrivate(placeholder, []byte("{}\n")); err != nil {
				return nil, false
			}
		} else if err != nil {
			return nil, false
		}
	}
	logPath := filepath.Join(metadataDir, "opencode.log")
	if !nativeCreateEnsureLogFile(logPath) {
		return nil, false
	}
	red := &nativeCreateRedactor{}
	nativeCreateCollectAuthSecrets(red, nativeHostAuthPath())
	nativeCreateCollectAuthSecrets(red, meta.AuthPath)
	red.add(os.Getenv("EXA_API_KEY"))
	nativeCreateLogLine(logPath, red, "restarting container="+name+" buffer="+meta.BufferID)
	for _, part := range ensureOutput {
		clean := red.redact(part)
		if strings.TrimSpace(clean) != "" {
			nativeCreateLogLine(logPath, red, strings.TrimSpace(clean))
		}
	}
	pwBytes := make([]byte, 24)
	if _, err := rand.Read(pwBytes); err != nil {
		return nil, false
	}
	password := base64.RawURLEncoding.EncodeToString(pwBytes)
	red.add(password)
	red.add("opencode:" + password)
	red.add(nativeBasicAuth(password))
	if err := nativeWritePrivate(filepath.Join(metadataDir, "password"), []byte(password)); err != nil {
		return nil, false
	}
	config := nativeBuildBufferConfig(home, work, meta.Worktree, meta.Mounts)
	rhash := nativeRuntimeHash(runtime)
	explicitPort := 0
	if meta.ExplicitPort != nil {
		explicitPort = *meta.ExplicitPort
	}
	args := nativeCreateBuildRunArgs(struct {
		name         string
		image        string
		rhash        string
		context      string
		work         string
		worktreeDir  string
		dataDir      string
		authPath     string
		explicitPort int
		bufferID     string
		workspaceID  string
		mounts       []nativeCreateMountEntry
		config       []byte
		tz           string
		opencodeBin  string
	}{
		name: name, image: image, rhash: rhash, context: meta.Context,
		work: work, worktreeDir: meta.Worktree, dataDir: meta.DataDir, authPath: meta.AuthPath,
		explicitPort: explicitPort, bufferID: meta.BufferID, workspaceID: meta.WorkspaceID,
		mounts: entries, config: config, tz: nativeCreateResolveTz(), opencodeBin: meta.OpencodeBin,
	})
	nativeCreateLogLine(logPath, red, fmt.Sprintf(
		"resuming container=%s runtime=%s image=%s work=%s buffer=%s workspace=%s context=%s data=%s mounts=%d",
		name, meta.Runtime, image, work, meta.BufferID, meta.WorkspaceID, meta.Context, meta.DataDir, len(meta.Mounts)))
	runEnv := append([]string(nil), os.Environ()...)
	replaced := false
	for i := range runEnv {
		if strings.HasPrefix(runEnv[i], "OPENCODE_PASSWORD=") {
			runEnv[i] = "OPENCODE_PASSWORD=" + password
			replaced = true
		}
	}
	if !replaced {
		runEnv = append(runEnv, "OPENCODE_PASSWORD="+password)
	}
	code, stdout, stderr, runErr := nativeCreateRunEnv(rtPath, args, runEnv, 30*time.Second)
	if strings.TrimSpace(stdout) != "" {
		nativeCreateLogLine(logPath, red, "docker run output: "+strings.TrimSpace(stdout))
	}
	if strings.TrimSpace(stderr) != "" {
		nativeCreateLogLine(logPath, red, "docker run stderr: "+strings.TrimSpace(stderr))
	}
	if runErr != nil || code != 0 {
		tail := strings.TrimSpace(stderr + " " + stdout)
		if runErr != nil {
			tail = runErr.Error()
		}
		if tail == "" {
			tail = "no output"
		}
		nativeCreateLogLine(logPath, red, "container start failed: "+tail)
		nativeCreateCleanupFailedRun(rtPath, name, stdout, rhash, meta.Context, meta.Work, meta.BufferID, meta.WorkspaceID)
		return nil, false
	}
	containerID := nativeCreateSanitizeContainerID(stdout)
	port, portWhy, portOK := nativeCreateDiscoverPort(rtPath, name)
	if !portOK {
		nativeCreateLogLine(logPath, red, "port discovery failed: "+portWhy)
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, meta.Context, meta.Work, meta.BufferID, meta.WorkspaceID, false)
		nativeCreateFetchLogs(rtPath, name, logPath, red)
		return nil, false
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	healthTimeout := nativeCreateHealthTimeout(15000, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
	nativeCreateLogLine(logPath, red, "waiting for "+url+"/api/info")
	version, healthWhy, healthOK := nativeCreateCheckHealth(url, password, healthTimeout, rtPath, name)
	if !healthOK {
		nativeCreateLogLine(logPath, red, "health check failed: "+healthWhy)
		nativeCreateFetchLogs(rtPath, name, logPath, red)
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, meta.Context, meta.Work, meta.BufferID, meta.WorkspaceID, true)
		return nil, false
	}
	pid := os.Getpid()
	if newInfo, ierr := nativeInspect(rtPath, name); ierr == nil && newInfo.pid > 0 {
		pid = newInfo.pid
	}
	selectedPaths := make([]string, 0, len(meta.Mounts))
	for _, m := range meta.Mounts {
		selectedPaths = append(selectedPaths, m.Path)
	}
	mountsCanonical := nativeMountsCanonicalJSON(meta.Mounts)
	mountsHashFull := sha256HexBytes([]byte(mountsCanonical))
	metaDoc := nativeBufferMetaDoc{
		Schema:          "trich-opencode-buffer/v1",
		URL:             url,
		Port:            port,
		Pid:             pid,
		Container:       name,
		ContainerID:     containerID,
		Runtime:         meta.Runtime,
		RuntimeKind:     meta.Runtime,
		Context:         meta.Context,
		ContextID:       meta.Context,
		Work:            meta.Work,
		Worktree:        meta.Worktree,
		WorktreeDir:     meta.Worktree,
		DataDir:         meta.DataDir,
		AuthPath:        meta.AuthPath,
		Home:            meta.Home,
		BufferID:        meta.BufferID,
		Buffer:          meta.BufferID,
		WorkspaceID:     meta.WorkspaceID,
		Workspace:       meta.WorkspaceID,
		Image:           image,
		OpencodeBin:     meta.OpencodeBin,
		Entrypoint:      meta.OpencodeBin,
		ExplicitPort:    meta.ExplicitPort,
		Version:         version,
		Mounts:          append([]containerMount(nil), meta.Mounts...),
		SelectedMounts:  selectedPaths,
		MountsCanonical: mountsCanonical,
		MountsHash:      mountsHashFull,
	}
	metaData, err := nativeCreatePrettyJSON(metaDoc)
	if err != nil {
		nativeCreateFetchLogs(rtPath, name, logPath, red)
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, meta.Context, meta.Work, meta.BufferID, meta.WorkspaceID, true)
		return nil, false
	}
	if err := nativeWritePrivate(filepath.Join(metadataDir, "server.json"), metaData); err != nil {
		nativeCreateFetchLogs(rtPath, name, logPath, red)
		nativeCreateCleanupOwnedContainer(rtPath, name, rhash, meta.Context, meta.Work, meta.BufferID, meta.WorkspaceID, true)
		return nil, false
	}
	nativeCreateLogLine(logPath, red, fmt.Sprintf(
		"container ready container=%s buffer=%s runtime=%s url=%s version=%s",
		name, meta.BufferID, meta.Runtime, url, version))
	nativeSeedCredentials(url, password, logPath, meta.AuthPath)
	nativeCreateFetchLogs(rtPath, name, logPath, red)
	trueVal := true
	respMounts := append([]containerMount(nil), meta.Mounts...)
	return &containerSupervisorResponse{
		Schema:         "trich-opencode-ensure/v1",
		Action:         "started",
		OK:             &trueVal,
		URL:            url,
		PasswordFile:   filepath.Join(metadataDir, "password"),
		MetadataDir:    metadataDir,
		Container:      name,
		ContainerName:  name,
		ContainerID:    containerID,
		BufferID:       meta.BufferID,
		WorkspaceID:    meta.WorkspaceID,
		Context:        meta.Context,
		Work:           meta.Work,
		Mounts:         respMounts,
		SelectedMounts: selectedPaths,
		MountsHash:     mountsHashFull,
		Runtime:        meta.Runtime,
		Image:          image,
		Version:        version,
		State:          "running",
		Running:        &trueVal,
		Healthy:        &trueVal,
		RuntimeDir:     runtime,
		Log:            logPath,
		LogPath:        logPath,
		Port:           port,
		Pid:            pid,
		Worktree:       meta.Worktree,
		DataDir:        meta.DataDir,
		AuthPath:       meta.AuthPath,
		Home:           meta.Home,
		RuntimeKind:    meta.Runtime,
		OpencodeBin:    meta.OpencodeBin,
		ExplicitPort:   meta.ExplicitPort,
		Metadata:       filepath.Join(metadataDir, "server.json"),
	}, true
}
