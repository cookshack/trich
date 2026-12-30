package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	DefaultContainerTimeoutMs = 120000
	maxSupervisorStdout       = 2 << 20
	maxSupervisorStderr       = 8 << 10
	maxMountsFixtureBytes     = 1 << 20
	maxMountCandidates        = 1024
)

type containerConfig struct {
	supervisorPath  string
	runtimeKind     string
	image           string
	mountsExtra     string
	timeout         time.Duration
	timeoutMs       int
	mountsFixture   string
	reattachDelayMs int
}

type containerMount struct {
	Path string `json:"path"`
	Ro   int    `json:"ro"`
}

type containerSupervisorRequest struct {
	Schema      string           `json:"schema"`
	Action      string           `json:"action"`
	Runtime     string           `json:"runtime"`
	RuntimeKind string           `json:"runtime_kind,omitempty"`
	ContextID   string           `json:"context_id,omitempty"`
	BufferID    string           `json:"buffer_id,omitempty"`
	WorkspaceID string           `json:"workspace_id,omitempty"`
	Work        string           `json:"work,omitempty"`
	Mounts      []containerMount `json:"mounts"`
	MountsHash  string           `json:"mounts_hash,omitempty"`
	Image       string           `json:"image,omitempty"`
}

type containerSupervisorResponse struct {
	Schema         string            `json:"schema"`
	Action         string            `json:"action"`
	OK             *bool             `json:"ok"`
	URL            string            `json:"url"`
	PasswordFile   string            `json:"password_file"`
	MetadataDir    string            `json:"metadata_dir"`
	Container      string            `json:"container"`
	ContainerName  string            `json:"container_name"`
	ContainerID    string            `json:"container_id"`
	BufferID       string            `json:"buffer_id"`
	WorkspaceID    string            `json:"workspace_id"`
	Context        string            `json:"context"`
	Work           string            `json:"work"`
	Mounts         []containerMount  `json:"mounts"`
	SelectedMounts []string          `json:"selected_mounts"`
	MountsHash     string            `json:"mounts_hash"`
	Runtime        string            `json:"runtime"`
	Image          string            `json:"image"`
	Version        string            `json:"version"`
	State          string            `json:"state"`
	Stopped        *bool             `json:"stopped"`
	NotRunning     *bool             `json:"not_running"`
	Running        *bool             `json:"running"`
	Healthy        *bool             `json:"healthy"`
	Error          string            `json:"error"`
	Reason         string            `json:"reason"`
	Message        string            `json:"message"`
	Logs           string            `json:"logs"`
	Candidates     []json.RawMessage `json:"candidates"`
	RuntimeDir     string            `json:"runtime_dir"`
	Log            string            `json:"log"`
	Port           int               `json:"port"`
	Pid            int               `json:"pid"`
	Worktree       string            `json:"worktree"`
	DataDir        string            `json:"data_dir"`
	Cleaned        []string          `json:"cleaned"`
	AuthPath       string            `json:"auth_path"`
	Home           string            `json:"home"`
	RuntimeKind    string            `json:"runtime_kind"`
	OpencodeBin    string            `json:"opencode_bin"`
	ExplicitPort   *int              `json:"explicit_port"`
	Metadata       string            `json:"metadata"`
	LogPath        string            `json:"log_path"`
}

type supervisorError struct {
	code    string
	message string
	timeout bool
}

func (e *supervisorError) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

func newSupervisorError(code, msg string) *supervisorError {
	return &supervisorError{code: code, message: sanitizeContainerText(msg, 255)}
}

var (
	supURLRe      = regexp.MustCompile(`(?i)https?://[^\s"'<>]+`)
	supAbsPathRe  = regexp.MustCompile(`(^|[\s'"(\[{=:,])(/[A-Za-z0-9._~@%+-]+(?:/[A-Za-z0-9._~@%+-]+)*)`)
	supPasswordRe = regexp.MustCompile(`(?i)(opencode_password=)[^\s'"]+`)
	supAuthRe     = regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?)[^\s"',}]+`)
	supCredRe     = regexp.MustCompile(`(?i)\b(basic|bearer)\s+[A-Za-z0-9+/=._-]+`)
	supSecretKVRe = regexp.MustCompile(`(?i)\b(password|token|secret|auth)(["']?\s*[:=]\s*["']?)[^\s"',}]+`)
)

func redactContainerSensitive(s string) string {
	s = supPasswordRe.ReplaceAllString(s, "${1}[redacted]")
	s = supAuthRe.ReplaceAllString(s, "${1}[redacted]")
	s = supCredRe.ReplaceAllString(s, "$1 [redacted]")
	s = supSecretKVRe.ReplaceAllString(s, "${1}${2}[redacted]")
	s = supURLRe.ReplaceAllString(s, "[url]")
	s = supAbsPathRe.ReplaceAllString(s, "${1}[path]")
	return s
}

func sanitizeContainerText(s string, max int) string {
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		if r == ' ' {
			if lastSpace || b.Len() == 0 {
				continue
			}
			lastSpace = true
		} else {
			lastSpace = false
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(redactContainerSensitive(b.String()))
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	return out
}

func verifySupervisorExecutable(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("empty path")
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("not accessible")
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("is a symlink")
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file")
	}
	if fi.Mode().Perm()&0111 == 0 {
		return "", fmt.Errorf("not executable")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("invalid path")
	}
	return abs, nil
}

// resolveExecutableCandidatesFrom resolves a helper relative to the repo
// layout. The Go service binary lives in logic-go/.build/trich-service (or
// .build/trich), so the repo helper is the ../../bin sibling
// (bin/trich-opencode) while ../bin is kept for installed layouts.
// Symlinks and non-regular/non-executable candidates are refused explicitly.
func resolveExecutableCandidatesFrom(exe string, names ...string) (string, string) {
	checked := []string{}
	if exe != "" {
		dir := filepath.Dir(exe)
		for _, name := range names {
			checked = append(checked,
				filepath.Join(dir, "..", "bin", name),
				filepath.Join(dir, "..", "..", "bin", name))
		}
	}
	for _, cand := range checked {
		fi, err := os.Lstat(cand)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", sanitizeContainerText("cannot inspect helper: "+err.Error(), 160)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", sanitizeContainerText("helper is a symlink: "+cand, 160)
		}
		path, verr := verifySupervisorExecutable(cand)
		if verr != nil {
			return "", sanitizeContainerText("helper is invalid ("+verr.Error()+"): "+cand, 160)
		}
		return path, ""
	}
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			path, verr := verifySupervisorExecutable(p)
			if verr != nil {
				return "", sanitizeContainerText("helper on PATH is invalid ("+verr.Error()+"): "+p, 160)
			}
			return path, ""
		}
	}
	return "", ""
}

func resolveExecutableCandidates(names ...string) (string, string) {
	exe, _ := os.Executable()
	return resolveExecutableCandidatesFrom(exe, names...)
}

type supervisorClient struct {
	path        string
	unavailable string
	configured  bool
	cfg         containerConfig
}

func newSupervisorClient(cfg containerConfig) *supervisorClient {
	c := &supervisorClient{cfg: cfg}
	requested := strings.TrimSpace(cfg.supervisorPath)
	if requested == "" {
		requested = strings.TrimSpace(os.Getenv("TRICH_OPENCODE_SUPERVISOR"))
	}
	if requested != "" {
		c.configured = true
		if strings.ContainsAny(requested, "\x00\r\n") {
			c.unavailable = "container supervisor path is invalid"
			return c
		}
		path, err := verifySupervisorExecutable(requested)
		if err != nil {
			c.unavailable = sanitizeContainerText("container supervisor is unavailable ("+err.Error()+")", 160)
			return c
		}
		c.path = path
		return c
	}
	if path, reason := resolveExecutableCandidates("trich-opencode"); path != "" {
		c.path = path
		return c
	} else if reason != "" {
		// A broken default helper is an explicit supervisor failure, not a
		// silent fallback to the static/no-adapter path.
		c.configured = true
		c.unavailable = reason
		return c
	}
	c.unavailable = "trich-opencode supervisor is not available"
	return c
}

func (c *supervisorClient) available() bool {
	return c != nil && c.path != ""
}

func (c *supervisorClient) runtimeDir() string {
	if env := strings.TrimSpace(os.Getenv("TRICH_OPENCODE_RUNTIME")); env != "" {
		return env
	}
	if c == nil || c.path == "" {
		return ""
	}
	// Code container metadata lives in per-user state outside any buffer cwd
	// (a buffer cwd may be the checkout, $HOME, or /). Explicit runtime flags
	// and TRICH_OPENCODE_RUNTIME still override.
	root := strings.TrimSpace(os.Getenv("XDG_STATE_HOME"))
	if root == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			root = filepath.Join(home, ".local", "state")
		}
	}
	if root == "" {
		return ""
	}
	return filepath.Join(root, "trich", "opencode")
}

func (c *supervisorClient) looksLikeTrichOpencode() bool {
	if c == nil {
		return false
	}
	base := filepath.Base(c.path)
	return base == "trich-opencode" || base == "trich-opencode.mjs"
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.limit <= 0 {
		return len(p), nil
	}
	remain := l.limit - l.buf.Len()
	if remain > 0 {
		if len(p) > remain {
			l.buf.Write(p[:remain])
			l.truncated = true
		} else {
			l.buf.Write(p)
		}
	} else if len(p) > 0 {
		l.truncated = true
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return l.buf.String() }
func (l *limitedBuffer) Bytes() []byte  { return l.buf.Bytes() }

func (c *supervisorClient) selectedJSON(mounts []containerMount) string {
	paths := make([]string, 0, len(mounts))
	for _, m := range mounts {
		paths = append(paths, m.Path)
	}
	data, _ := json.Marshal(paths)
	return string(data)
}

func (c *supervisorClient) buildArgs(action string, req containerSupervisorRequest) []string {
	runtime := req.Runtime
	if runtime == "" {
		runtime = c.runtimeDir()
	}
	args := []string{}
	withRuntime := func(a []string) []string {
		if runtime != "" {
			a = append(a, "--runtime", runtime)
		}
		return a
	}
	switch action {
	case "ensure", "resume":
		cmd := action
		if action == "resume" && c.looksLikeTrichOpencode() {
			cmd = "ensure"
		}
		args = append(args, cmd)
		args = withRuntime(args)
		args = append(args,
			"--cwd", req.Work,
			"--context-id", req.ContextID,
			"--buffer-id", req.BufferID,
			"--workspace-id", req.WorkspaceID,
			"--runtime-kind", req.RuntimeKind,
			"--image", req.Image,
			"--selected", c.selectedJSON(req.Mounts),
			"--json")
		if c.cfg.mountsExtra != "" {
			args = append(args, "--extra-json", c.cfg.mountsExtra)
		}
	case "restart":
		args = append(args, "restart")
		args = withRuntime(args)
		args = append(args,
			"--buffer-id", req.BufferID,
			"--workspace-id", req.WorkspaceID,
			"--json")
	case "stop", "status":
		args = append(args, action)
		args = withRuntime(args)
		args = append(args,
			"--buffer-id", req.BufferID,
			"--workspace-id", req.WorkspaceID,
			"--json")
	case "logs":
		args = append(args, "logs")
		args = withRuntime(args)
		args = append(args,
			"--buffer-id", req.BufferID,
			"--workspace-id", req.WorkspaceID,
			"-n", strconv.Itoa(80))
	case "candidates":
		// trich-opencode calls its file-backed extra option --extra-json
		// (trich-mounts uses --extra-file); passing the wrong flag makes the
		// supervisor reject the profile mounts config.
		args = append(args, "candidates", "--cwd", req.Work, "--json")
		if c.cfg.mountsExtra != "" {
			args = append(args, "--extra-json", c.cfg.mountsExtra)
		}
	default:
		args = append(args, action)
	}
	return args
}

func (c *supervisorClient) invoke(parent context.Context, action string, req containerSupervisorRequest) (*containerSupervisorResponse, *supervisorError) {
	if c == nil || c.path == "" {
		msg := "container supervisor is not available"
		if c != nil && c.unavailable != "" {
			msg = c.unavailable
		}
		return nil, newSupervisorError("supervisor_unavailable", msg)
	}
	if parent == nil {
		parent = context.Background()
	}
	if req.Schema == "" {
		req.Schema = "trich-opencode-buffer-request/v1"
	}
	if req.Action == "" {
		req.Action = action
	}
	if req.Runtime == "" {
		req.Runtime = c.runtimeDir()
	}
	if req.RuntimeKind == "" {
		req.RuntimeKind = c.cfg.runtimeKind
	}
	if req.Image == "" {
		req.Image = c.cfg.image
	}
	timeout := c.cfg.timeout
	if timeout <= 0 {
		timeout = time.Duration(DefaultContainerTimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if req.Mounts == nil {
		req.Mounts = []containerMount{}
	}
	if c.isDefaultRepoSupervisor() {
		switch action {
		case "ensure", "resume":
			if resp, handled := nativeEnsureReuse(req, action); handled {
				return resp, nil
			}
			if resp, handled := nativeEnsureCreate(req, action, nativeCreateOptions{
				mountsExtra: c.cfg.mountsExtra,
				repoRoot:    c.nativeRepoRoot(),
				timeout:     c.cfg.timeout,
			}); handled {
				return resp, nil
			}
		case "stop":
			if resp, handled := nativeStopBuffer(req); handled {
				return resp, nil
			}
		case "status":
			if resp, handled := nativeStatusBuffer(req); handled {
				return resp, nil
			}
		case "logs":
			if resp, handled := nativeLogsBuffer(req); handled {
				return resp, nil
			}
		case "restart":
			if resp, handled := nativeRestartBuffer(req, nativeCreateOptions{
				repoRoot: c.nativeRepoRoot(),
				timeout:  c.cfg.timeout,
			}); handled {
				return resp, nil
			}
		}
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, newSupervisorError("supervisor_error", "cannot encode container supervisor request")
	}
	cmd := exec.CommandContext(ctx, c.path, c.buildArgs(action, req)...)
	cmd.Stdin = bytes.NewReader(append(payload, '\n'))
	stdout := &limitedBuffer{limit: maxSupervisorStdout}
	stderr := &limitedBuffer{limit: maxSupervisorStderr}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	runErr := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		se := newSupervisorError("supervisor_error",
			fmt.Sprintf("container supervisor timed out after %dms", int(timeout/time.Millisecond)))
		se.timeout = true
		return nil, se
	}
	if parent.Err() == context.Canceled || errors.Is(ctx.Err(), context.Canceled) {
		return nil, newSupervisorError("supervisor_error", "container supervisor request canceled")
	}
	if runErr != nil {
		msg := "container supervisor failed"
		if stderr.String() != "" {
			msg = "container supervisor failed: " + stderr.String()
		} else if runErr.Error() != "" {
			msg = "container supervisor failed: " + runErr.Error()
		}
		return nil, newSupervisorError("supervisor_error", msg)
	}
	if action == "logs" {
		// `trich-opencode logs` writes redacted plain text (no --json).
		return &containerSupervisorResponse{Logs: stdout.String()}, nil
	}
	raw := bytes.TrimSpace(stdout.Bytes())
	if len(raw) == 0 {
		return nil, newSupervisorError("supervisor_error", "container supervisor returned no output")
	}
	var resp containerSupervisorResponse
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&resp); err != nil {
		return nil, newSupervisorError("supervisor_error", "container supervisor returned invalid JSON")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, newSupervisorError("supervisor_error", "container supervisor returned trailing output")
	}
	schema := strings.TrimSpace(resp.Schema)
	if schema != "" &&
		!strings.HasPrefix(schema, "trich-opencode-") &&
		!strings.HasPrefix(schema, "trich-mounts") {
		return nil, newSupervisorError("supervisor_error", "container supervisor returned an unsupported schema")
	}
	if resp.OK != nil && !*resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = resp.Reason
		}
		if msg == "" {
			msg = resp.Message
		}
		if msg == "" {
			msg = "container supervisor reported failure"
		}
		return nil, newSupervisorError("supervisor_error", msg)
	}
	if action != "logs" && action != "candidates" && resp.Error != "" {
		return nil, newSupervisorError("supervisor_error", resp.Error)
	}
	if action == "stop" && resp.Stopped != nil && !*resp.Stopped &&
		(resp.NotRunning == nil || !*resp.NotRunning) && resp.OK == nil {
		return nil, newSupervisorError("supervisor_error", "container supervisor did not stop the container")
	}
	return &resp, nil
}

type mountCandidate struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Ro    int    `json:"ro"`
	Value int    `json:"value"`
}

func parseCandidateRaw(raw json.RawMessage) (mountCandidate, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return mountCandidate{}, fmt.Errorf("invalid mount candidate")
	}
	c := mountCandidate{}
	if v, ok := m["path"].(string); ok {
		c.Path = v
	}
	if c.Path == "" {
		if v, ok := m["src"].(string); ok {
			c.Path = v
		}
	}
	if c.Path == "" || servicePathHasControl(c.Path) || len(c.Path) > 4096 {
		return mountCandidate{}, fmt.Errorf("invalid mount candidate path")
	}
	for _, seg := range strings.Split(filepath.ToSlash(filepath.FromSlash(c.Path)), "/") {
		if seg == ".." {
			return mountCandidate{}, fmt.Errorf("invalid mount candidate path")
		}
	}
	c.Path = filepath.Clean(c.Path)
	if filepath.IsAbs(c.Path) == false || c.Path == "/" ||
		strings.ContainsAny(c.Path, "\x00\r\n") {
		return mountCandidate{}, fmt.Errorf("invalid mount candidate path")
	}
	if v, ok := m["label"].(string); ok {
		c.Label = v
	}
	if c.Label == "" {
		c.Label = c.Path
	}
	if servicePathHasControl(c.Label) || len(c.Label) > 4096 {
		return mountCandidate{}, fmt.Errorf("invalid mount candidate label")
	}
	switch v := m["ro"].(type) {
	case bool:
		if v {
			c.Ro = 1
		}
	case float64:
		if v != 0 {
			c.Ro = 1
		}
	case string:
		if v == "1" || strings.EqualFold(v, "true") {
			c.Ro = 1
		}
	}
	// Trich's starting-mount rule: an omitted value starts checked (1);
	// value:0 candidates are offered but unticked.
	c.Value = 1
	if rawValue, ok := m["value"]; ok && rawValue != nil {
		switch v := rawValue.(type) {
		case bool:
			if v {
				c.Value = 1
			} else {
				c.Value = 0
			}
		case float64:
			if v == 0 {
				c.Value = 0
			} else {
				c.Value = 1
			}
		case string:
			if v == "0" || strings.EqualFold(v, "false") {
				c.Value = 0
			} else if v == "1" || strings.EqualFold(v, "true") {
				c.Value = 1
			} else {
				return mountCandidate{}, fmt.Errorf("invalid mount candidate value")
			}
		default:
			return mountCandidate{}, fmt.Errorf("invalid mount candidate value")
		}
	}
	return c, nil
}

func parseCandidatesText(data []byte) ([]mountCandidate, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty mount candidate response")
	}
	var raw any
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, fmt.Errorf("invalid mount candidate JSON")
	}
	var list []any
	switch v := raw.(type) {
	case []any:
		list = v
	case map[string]any:
		arr, ok := v["candidates"].([]any)
		if ok == false {
			return nil, fmt.Errorf("mount candidate response is missing candidates")
		}
		list = arr
	default:
		return nil, fmt.Errorf("invalid mount candidate response")
	}
	if len(list) > maxMountCandidates {
		return nil, fmt.Errorf("too many mount candidates")
	}
	seen := map[string]bool{}
	out := make([]mountCandidate, 0, len(list))
	for _, it := range list {
		m, ok := it.(map[string]any)
		if ok == false {
			return nil, fmt.Errorf("invalid mount candidate entry")
		}
		rawEntry, _ := json.Marshal(m)
		c, err := parseCandidateRaw(rawEntry)
		if err != nil {
			return nil, err
		}
		if seen[c.Path] {
			continue
		}
		seen[c.Path] = true
		out = append(out, c)
	}
	return out, nil
}

// openBoundedRegularFile opens a regular file without following a symlink and
// verifies the opened inode matches the initial lstat so a concurrent swap
// (TOCTOU) is rejected before any bytes are read.
func openBoundedRegularFile(path string, maxBytes int64) (*os.File, os.FileInfo, error) {
	lfi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("file is missing")
		}
		return nil, nil, fmt.Errorf("cannot inspect file")
	}
	if lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("not a regular file")
	}
	if lfi.Size() < 0 || lfi.Size() > maxBytes {
		return nil, nil, fmt.Errorf("file is too large")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot open file")
	}
	f := os.NewFile(uintptr(fd), path)
	fst, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("cannot inspect file")
	}
	if fst.Mode()&os.ModeSymlink != 0 || !fst.Mode().IsRegular() {
		f.Close()
		return nil, nil, fmt.Errorf("not a regular file")
	}
	if fst.Size() < 0 || fst.Size() > maxBytes {
		f.Close()
		return nil, nil, fmt.Errorf("file is too large")
	}
	if !os.SameFile(lfi, fst) {
		f.Close()
		return nil, nil, fmt.Errorf("file changed during validation")
	}
	return f, fst, nil
}

func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	f, _, err := openBoundedRegularFile(path, maxBytes)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read file")
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file is too large")
	}
	return data, nil
}

func readMountsFixture(path string) ([]mountCandidate, error) {
	data, err := readBoundedRegularFile(path, maxMountsFixtureBytes)
	if err != nil {
		if err.Error() == "not a regular file" {
			return nil, fmt.Errorf("mounts fixture is not a regular file")
		}
		if err.Error() == "file is too large" {
			return nil, fmt.Errorf("mounts fixture is too large")
		}
		return nil, fmt.Errorf("cannot read mounts fixture")
	}
	return parseCandidatesText(data)
}

func (c *supervisorClient) resolveMountsHelper() (string, string) {
	candidates := []string{}
	if c != nil && c.path != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(c.path), "trich-mounts"))
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "..", "bin", "trich-mounts"),
			filepath.Join(dir, "..", "..", "bin", "trich-mounts"))
	}
	for _, cand := range candidates {
		fi, err := os.Lstat(cand)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", sanitizeContainerText("cannot inspect mounts helper: "+err.Error(), 160)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		path, verr := verifySupervisorExecutable(cand)
		if verr != nil {
			return "", sanitizeContainerText("mounts helper is invalid: "+verr.Error(), 160)
		}
		return path, ""
	}
	if p, err := exec.LookPath("trich-mounts"); err == nil {
		path, verr := verifySupervisorExecutable(p)
		if verr == nil {
			return path, ""
		}
		return "", sanitizeContainerText("mounts helper on PATH is invalid: "+verr.Error(), 160)
	}
	return "", ""
}

func (c *supervisorClient) listMountCandidates(parent context.Context, workAbs string) ([]mountCandidate, *supervisorError) {
	if c != nil && c.cfg.mountsFixture != "" {
		cands, err := readMountsFixture(c.cfg.mountsFixture)
		if err != nil {
			return nil, newSupervisorError("supervisor_error", err.Error())
		}
		return cands, nil
	}
	// Production candidates are pure filesystem work; resolve them in-process
	// instead of spawning Node (trich-mounts) or the supervisor CLI.
	if c != nil {
		return nativeMountCandidates(workAbs, c.cfg.mountsExtra)
	}
	helper, herr := c.resolveMountsHelper()
	if herr != "" {
		return nil, newSupervisorError("supervisor_unavailable", herr)
	}
	if helper != "" {
		timeout := c.cfg.timeout
		if timeout <= 0 {
			timeout = time.Duration(DefaultContainerTimeoutMs) * time.Millisecond
		}
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		args := []string{"candidates", "--json", "--cwd", workAbs}
		if c.cfg.mountsExtra != "" {
			args = append(args, "--extra-file", c.cfg.mountsExtra)
		}
		cmd := exec.CommandContext(ctx, helper, args...)
		stdout := &limitedBuffer{limit: maxSupervisorStdout}
		stderr := &limitedBuffer{limit: maxSupervisorStderr}
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		cmd.Env = os.Environ()
		err := cmd.Run()
		if ctx.Err() == context.DeadlineExceeded {
			return nil, newSupervisorError("supervisor_error", "mount candidate helper timed out")
		}
		if err != nil {
			msg := "mount candidate helper failed"
			if stderr.String() != "" {
				msg += ": " + stderr.String()
			}
			return nil, newSupervisorError("supervisor_error", msg)
		}
		cands, perr := parseCandidatesText(stdout.Bytes())
		if perr != nil {
			return nil, newSupervisorError("supervisor_error", perr.Error())
		}
		return cands, nil
	}
	if c != nil && c.path != "" {
		resp, serr := c.invoke(parent, "candidates", containerSupervisorRequest{
			Schema: "trich-opencode-buffer-request/v1",
			Action: "candidates",
			Work:   workAbs,
		})
		if serr != nil {
			return nil, serr
		}
		seen := map[string]bool{}
		out := make([]mountCandidate, 0, len(resp.Candidates))
		for _, raw := range resp.Candidates {
			cand, err := parseCandidateRaw(raw)
			if err != nil {
				return nil, newSupervisorError("supervisor_error", err.Error())
			}
			if seen[cand.Path] {
				continue
			}
			seen[cand.Path] = true
			out = append(out, cand)
		}
		return out, nil
	}
	return nil, newSupervisorError("supervisor_unavailable", "mount candidate helper is not available")
}

func mountsHash(mounts []containerMount) string {
	cp := append([]containerMount(nil), mounts...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].Path < cp[j].Path })
	data, _ := json.Marshal(cp)
	sum := sha256HexBytes(data)
	return sum[:32]
}
