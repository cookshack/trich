package logic

/* ------------------------------------------------------------------------- */
/* Bounded read-only Docker container service op (todo 135)                  */

// The docker op is a host-window-only, bounded, argv-only runtime query for
// Bred's Docker Containers/Details commands. The service never invokes a
// shell, never accepts user-supplied docker arguments/formats/filters, never
// runs a destructive stop action without an explicit owner-approved policy,
// and never persists container data to restore files or canonical state.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	dockerDefaultTimeoutMs = 5000
	dockerMaxTimeoutMs     = 30000
	dockerMaxStdoutBytes   = 256 << 10
	dockerMaxStderrBytes   = 8 << 10
	dockerMaxRows          = 256
	dockerMaxRunning       = 4
	dockerMaxRefBytes      = 64
	dockerMaxIDBytes       = 64
	dockerMaxNameBytes     = 128
	dockerMaxImageBytes    = 256
	dockerMaxStatusBytes   = 128
	dockerMaxPortsBytes    = 512
	dockerMaxCreatedBytes  = 128
	dockerMaxCommandBytes  = 512

	dockerListFormat    = "{{.ID}}\t{{.Names}}\t{{.Image}}"
	dockerDetailsFormat = "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}\t{{.CreatedAt}}\t{{.Command}}"

	dockerStatusOK        = "ok"
	dockerStatusTimedOut  = "timed_out"
	dockerStatusCancelled = "cancelled"
)

// dockerListContainer is one bounded Docker Containers list row (exact Bred
// `docker ps --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}'` fields).
type dockerListContainer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Image      string `json:"image"`
	ImageShort string `json:"image_short"`
}

// dockerContainerDetail is one bounded Docker Details row (exact Bred
// `docker ps --no-trunc --filter id=<id> --format` seven fields).
type dockerContainerDetail struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Image      string `json:"image"`
	ImageShort string `json:"image_short"`
	Status     string `json:"status"`
	Ports      string `json:"ports"`
	Created    string `json:"created"`
	Command    string `json:"command"`
}

type dockerJob struct {
	id              string
	client          *clientState
	reqID           any
	reqKey          string
	audit           *auditMeta
	action          string
	container       string
	timeoutMs       int
	runtimeKind     string
	runtimePath     string
	cancel          chan struct{}
	cancelRequested bool
}

type dockerEvent struct {
	dockerID string
	job      *dockerJob
	outcome  dockerOutcome
}

type dockerResult struct {
	Action          string
	RuntimeKind     string
	Status          string
	Containers      []dockerListContainer
	Container       *dockerContainerDetail
	TimedOut        bool
	Cancelled       bool
	Truncated       bool
	OutputTruncated bool
	RowsTruncated   bool
	FieldsTruncated bool
	OutputBytes     int
	TimeoutMs       int
}

type dockerOutcome struct {
	result  dockerResult
	code    string
	message string
	extra   map[string]any
	stopped bool
}

// dockerGrantFor is the host-window-only capability matrix for the docker
// op. Edit/command host-window connections (stdio or socket with the
// per-instance host token) may request it; read-only/agent/container clients
// are denied host-wide container data by default (same boundary as 058/063).
func (s *contextService) dockerGrantFor(role, transport string, requested, hostTokenOK bool) bool {
	if !requested || roleRank(role) < 2 {
		return false
	}
	if transport == "stdio" {
		return true
	}
	return hostTokenOK && s.hostToken != ""
}

func (s *contextService) dockerRuntimeKind() string {
	kind := strings.TrimSpace(s.containerCfg.runtimeKind)
	if kind == "" {
		return "auto"
	}
	return kind
}

// validDockerContainerRef strictly validates a container id or name ref before
// it is ever placed in argv. Leading '-' (option injection), whitespace,
// control bytes, shell metacharacters, path separators and over-long values
// are rejected; only [A-Za-z0-9][A-Za-z0-9_.-]{0,63} is accepted.
func validDockerContainerRef(ref string) bool {
	if ref == "" || len(ref) > dockerMaxRefBytes {
		return false
	}
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !alnum {
				return false
			}
			continue
		}
		if !alnum && c != '_' && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

// dockerRuntimeArgv builds the only three argv shapes this backend supports.
// No user-supplied format/filters or additional flags are possible.
func dockerRuntimeArgv(action, container string) []string {
	switch action {
	case "list":
		return []string{"ps", "--no-trunc", "--format", dockerListFormat}
	case "details":
		return []string{"ps", "--no-trunc", "--filter", "id=" + container, "--format", dockerDetailsFormat}
	case "stop":
		return []string{"stop", container}
	}
	return nil
}

func dockerEnvSensitiveName(name string) bool {
	up := strings.ToUpper(name)
	if strings.HasPrefix(up, "TRICH_") {
		return true
	}
	for _, bad := range []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "API_KEY", "PRIVATE_KEY"} {
		if strings.Contains(up, bad) {
			return true
		}
	}
	return false
}

// dockerEnv is a small allow-list of non-secret runtime environment variables
// (PATH/HOME/XDG and Docker/Podman client connection settings). Service
// tokens, TRICH_* variables, API keys and all other environment values are
// never passed to the runtime child.
func dockerEnv() []string {
	allow := map[string]bool{
		"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "TMPDIR": true,
		"LANG": true, "LC_ALL": true, "LC_CTYPE": true, "TZ": true, "NO_COLOR": true,
		"XDG_RUNTIME_DIR": true, "XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true,
		"XDG_CACHE_HOME": true, "XDG_STATE_HOME": true,
		"DOCKER_HOST": true, "DOCKER_CONFIG": true, "DOCKER_CONTEXT": true,
		"DOCKER_TLS_VERIFY": true, "DOCKER_CERT_PATH": true, "DOCKER_MACHINE_NAME": true,
		"CONTAINER_HOST": true, "CONTAINER_CONNECTION": true,
		"CONTAINERS_CONF": true, "CONTAINERS_STORAGE_CONF": true,
	}
	out := make([]string, 0, 16)
	for _, item := range os.Environ() {
		name := item
		if i := strings.IndexByte(item, '='); i >= 0 {
			name = item[:i]
		}
		if !allow[name] || dockerEnvSensitiveName(name) {
			continue
		}
		out = append(out, item)
	}
	return out
}

type dockerBoundedBuffer struct {
	mu        sync.Mutex
	buf       strings.Builder
	limit     int
	truncated bool
}

func (b *dockerBoundedBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		b.truncated = true
		return len(p), nil
	}
	remain := b.limit - b.buf.Len()
	if remain > 0 {
		if len(p) > remain {
			b.buf.Write(p[:remain])
			b.truncated = true
		} else {
			b.buf.Write(p)
		}
	} else {
		b.truncated = true
	}
	// Always consume the full write so the child never blocks on a full pipe.
	return len(p), nil
}

func (b *dockerBoundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *dockerBoundedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

type dockerCmdResult struct {
	stdout    string
	stderr    string
	exitCode  int
	truncated bool
	status    string
}

func killDockerProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}

func runDockerCommand(exePath string, argv []string, timeout time.Duration, cancelCh, stopCh <-chan struct{}) dockerCmdResult {
	if timeout <= 0 {
		return dockerCmdResult{exitCode: -1, status: "timed_out"}
	}
	outBuf := &dockerBoundedBuffer{limit: dockerMaxStdoutBytes}
	errBuf := &dockerBoundedBuffer{limit: dockerMaxStderrBytes}
	cmd := exec.Command(exePath, argv...)
	cmd.Env = dockerEnv()
	cmd.Dir = "/"
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return dockerCmdResult{exitCode: -1, status: "error"}
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	status := "ok"
	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-timer.C:
		status = "timed_out"
		killDockerProcessGroup(cmd)
		waitErr = <-waitCh
	case <-cancelCh:
		status = "cancelled"
		killDockerProcessGroup(cmd)
		waitErr = <-waitCh
	case <-stopCh:
		status = "stopped"
		killDockerProcessGroup(cmd)
		waitErr = <-waitCh
	}
	code := -1
	if cmd.ProcessState != nil {
		if c := cmd.ProcessState.ExitCode(); c >= 0 {
			code = c
		}
	}
	_ = waitErr
	return dockerCmdResult{
		stdout:    outBuf.String(),
		stderr:    errBuf.String(),
		exitCode:  code,
		truncated: outBuf.Truncated(),
		status:    status,
	}
}

// resolveDockerRuntime selects the configured runtime executable on PATH:
// auto tries docker then podman, explicit docker/podman never falls back.
func resolveDockerRuntime(kind string) (resolvedKind, path, code, message, reason string) {
	switch kind {
	case "auto":
		for _, name := range []string{"docker", "podman"} {
			if p, err := exec.LookPath(name); err == nil {
				abs, aerr := filepath.Abs(p)
				if aerr != nil {
					continue
				}
				return name, abs, "", "", ""
			}
		}
		return "", "", "runtime_unavailable",
			"no container runtime available: neither docker nor podman found on PATH",
			"runtime_not_found"
	case "docker", "podman":
		if p, err := exec.LookPath(kind); err == nil {
			abs, aerr := filepath.Abs(p)
			if aerr == nil {
				return kind, abs, "", "", ""
			}
		}
		return "", "", "runtime_unavailable",
			fmt.Sprintf("container runtime %q not found on PATH", kind),
			"runtime_not_found"
	}
	return "", "", "invalid_request", "invalid docker runtime kind", "invalid_runtime_kind"
}

func dockerSanitizeField(raw string, max int) (string, bool) {
	full := sanitizeContainerText(raw, 0)
	if max > 0 && len(full) > max {
		return TruncBytes(full, max), true
	}
	return full, false
}

func dockerImageShort(image string) string {
	if strings.HasPrefix(image, "sha256:") && len(image) >= 19 {
		return image[7:19]
	}
	return image
}

func dockerTrimTruncatedOutput(raw string, truncated bool) string {
	if !truncated || strings.HasSuffix(raw, "\n") {
		return raw
	}
	idx := strings.LastIndexByte(raw, '\n')
	if idx < 0 {
		return ""
	}
	return raw[:idx+1]
}

func parseDockerList(raw string, truncated bool) ([]dockerListContainer, bool, bool) {
	raw = dockerTrimTruncatedOutput(raw, truncated)
	out := make([]dockerListContainer, 0)
	rowsTruncated := false
	fieldsTruncated := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(out) >= dockerMaxRows {
			rowsTruncated = true
			break
		}
		parts := strings.Split(line, "\t")
		if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
			continue
		}
		id, t1 := dockerSanitizeField(parts[0], dockerMaxIDBytes)
		if id == "" {
			continue
		}
		nameRaw, imageRaw := "", ""
		if len(parts) > 1 {
			nameRaw = parts[1]
		}
		if len(parts) > 2 {
			imageRaw = parts[2]
		}
		name, t2 := dockerSanitizeField(nameRaw, dockerMaxNameBytes)
		image, t3 := dockerSanitizeField(imageRaw, dockerMaxImageBytes)
		if t1 || t2 || t3 {
			fieldsTruncated = true
		}
		out = append(out, dockerListContainer{
			ID: id, Name: name, Image: image, ImageShort: dockerImageShort(image),
		})
	}
	return out, rowsTruncated, fieldsTruncated
}

func parseDockerDetails(raw string, truncated bool) (*dockerContainerDetail, bool, bool) {
	raw = dockerTrimTruncatedOutput(raw, truncated)
	rows := make([]dockerContainerDetail, 0, 1)
	rowsTruncated := false
	fieldsTruncated := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(rows) >= dockerMaxRows {
			rowsTruncated = true
			break
		}
		parts := strings.SplitN(line, "\t", 7)
		if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
			continue
		}
		get := func(i, max int) (string, bool) {
			rawField := ""
			if i < len(parts) {
				rawField = parts[i]
			}
			return dockerSanitizeField(rawField, max)
		}
		id, t0 := get(0, dockerMaxIDBytes)
		if id == "" {
			continue
		}
		name, t1 := get(1, dockerMaxNameBytes)
		image, t2 := get(2, dockerMaxImageBytes)
		status, t3 := get(3, dockerMaxStatusBytes)
		ports, t4 := get(4, dockerMaxPortsBytes)
		created, t5 := get(5, dockerMaxCreatedBytes)
		command, t6 := get(6, dockerMaxCommandBytes)
		if t0 || t1 || t2 || t3 || t4 || t5 || t6 {
			fieldsTruncated = true
		}
		rows = append(rows, dockerContainerDetail{
			ID: id, Name: name, Image: image, ImageShort: dockerImageShort(image),
			Status: status, Ports: ports, Created: created, Command: command,
		})
	}
	if len(rows) == 0 {
		return nil, rowsTruncated, fieldsTruncated
	}
	// Runtime filter output is normally a single row; for ambiguous prefixes
	// select deterministically by id (then name) instead of depending on line
	// order.
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].ID != rows[j].ID {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].Name < rows[j].Name
	})
	row := rows[0]
	return &row, rowsTruncated, fieldsTruncated
}

func dockerRuntimeFailed(stderr string) (reason, message string) {
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "cannot connect to the docker daemon") ||
		strings.Contains(lower, "is the docker daemon running") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "cannot connect to podman") ||
		strings.Contains(lower, "no such file or directory") && strings.Contains(lower, "docker.sock") {
		return "daemon_unavailable", "container runtime is unavailable"
	}
	return "runtime_command_failed", "container runtime command failed"
}

func dockerStderrNotFound(stderr string) bool {
	lower := strings.ToLower(stderr)
	return strings.Contains(lower, "no such container") ||
		strings.Contains(lower, "no such object") ||
		strings.Contains(lower, "no container with name or id")
}

func dockerErrorOutcome(action, runtimeKind, code, message, reason string) dockerOutcome {
	return dockerOutcome{
		code:    code,
		message: message,
		extra: map[string]any{
			"op":           "docker",
			"action":       action,
			"runtime_kind": runtimeKind,
			"reason":       reason,
			"no_mutation":  true,
		},
	}
}

func runDockerList(runtimeKind, runtimePath string, timeoutMs int, cancelCh, stopCh <-chan struct{}) dockerOutcome {
	res := dockerResult{
		Action:      "list",
		RuntimeKind: runtimeKind,
		Status:      dockerStatusOK,
		Containers:  []dockerListContainer{},
		TimeoutMs:   timeoutMs,
	}
	cr := runDockerCommand(runtimePath, dockerRuntimeArgv("list", ""),
		time.Duration(timeoutMs)*time.Millisecond, cancelCh, stopCh)
	switch cr.status {
	case "stopped":
		return dockerOutcome{stopped: true}
	case "error":
		return dockerErrorOutcome("list", runtimeKind, "docker_unavailable",
			"container runtime could not be started", "runtime_start_failed")
	case "timed_out":
		res.Status = dockerStatusTimedOut
		res.TimedOut = true
		res.OutputBytes = len(cr.stdout)
		return dockerOutcome{result: res}
	case "cancelled":
		res.Status = dockerStatusCancelled
		res.Cancelled = true
		res.OutputBytes = len(cr.stdout)
		return dockerOutcome{result: res}
	}
	if cr.exitCode != 0 {
		reason, message := dockerRuntimeFailed(cr.stderr)
		return dockerErrorOutcome("list", runtimeKind, "docker_unavailable", message, reason)
	}
	rows, rowsTrunc, fieldsTrunc := parseDockerList(cr.stdout, cr.truncated)
	res.Containers = rows
	res.OutputBytes = len(cr.stdout)
	res.OutputTruncated = cr.truncated
	res.RowsTruncated = rowsTrunc
	res.FieldsTruncated = fieldsTrunc
	res.Truncated = cr.truncated || rowsTrunc || fieldsTrunc
	return dockerOutcome{result: res}
}

func runDockerDetails(runtimeKind, runtimePath, container string, timeoutMs int, cancelCh, stopCh <-chan struct{}) dockerOutcome {
	res := dockerResult{
		Action:      "details",
		RuntimeKind: runtimeKind,
		Status:      dockerStatusOK,
		TimeoutMs:   timeoutMs,
	}
	cr := runDockerCommand(runtimePath, dockerRuntimeArgv("details", container),
		time.Duration(timeoutMs)*time.Millisecond, cancelCh, stopCh)
	switch cr.status {
	case "stopped":
		return dockerOutcome{stopped: true}
	case "error":
		return dockerErrorOutcome("details", runtimeKind, "docker_unavailable",
			"container runtime could not be started", "runtime_start_failed")
	case "timed_out":
		res.Status = dockerStatusTimedOut
		res.TimedOut = true
		res.OutputBytes = len(cr.stdout)
		return dockerOutcome{result: res}
	case "cancelled":
		res.Status = dockerStatusCancelled
		res.Cancelled = true
		res.OutputBytes = len(cr.stdout)
		return dockerOutcome{result: res}
	}
	if cr.exitCode != 0 {
		if dockerStderrNotFound(cr.stderr) {
			return dockerErrorOutcome("details", runtimeKind, "not_found",
				"container not found", "not_found")
		}
		reason, message := dockerRuntimeFailed(cr.stderr)
		return dockerErrorOutcome("details", runtimeKind, "docker_unavailable", message, reason)
	}
	row, rowsTrunc, fieldsTrunc := parseDockerDetails(cr.stdout, cr.truncated)
	if row == nil {
		return dockerErrorOutcome("details", runtimeKind, "not_found",
			"container not found", "not_found")
	}
	res.Container = row
	res.OutputBytes = len(cr.stdout)
	res.OutputTruncated = cr.truncated
	res.RowsTruncated = rowsTrunc
	res.FieldsTruncated = fieldsTrunc
	res.Truncated = cr.truncated || rowsTrunc || fieldsTrunc
	return dockerOutcome{result: res}
}

func dockerRequestKey(id any) string {
	switch v := id.(type) {
	case string:
		if v == "" {
			return ""
		}
		return "s:" + v
	case []byte:
		return "n:" + string(v)
	case interface{ MarshalJSON() ([]byte, error) }:
		b, err := v.MarshalJSON()
		if err == nil {
			return "n:" + string(b)
		}
	}
	return ""
}

func (s *contextService) respondDockerDenied(id any, audit *auditMeta, action string) {
	reason := "capability_required"
	if s.cur != nil && roleRank(s.cur.role) < 2 {
		reason = "role_denied"
	} else if s.cur != nil && s.cur.transport != "stdio" {
		reason = "host_window_required"
	}
	s.respondError(id, "capability_denied",
		"docker capability denied for this connection", audit,
		map[string]any{
			"op":          "docker",
			"action":      action,
			"capability":  "docker",
			"reason":      reason,
			"policy":      "denied",
			"no_mutation": true,
		})
}

func (s *contextService) respondDockerStopDeferred(id any, audit *auditMeta, container string) {
	_ = container
	s.respondError(id, "capability_denied",
		"container stop is deferred pending owner-approved action policy", audit,
		map[string]any{
			"op":           "docker",
			"action":       "stop",
			"capability":   "docker-stop",
			"reason":       "owner_approval_required",
			"policy":       "deferred",
			"stop_enabled": false,
			"read_only":    true,
			"no_mutation":  true,
		})
}

func parseDockerTimeout(req *JsonVal) (int, string) {
	timeoutMs := dockerDefaultTimeoutMs
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > dockerMaxTimeoutMs {
			return 0, fmt.Sprintf("timeout_ms must be between 1 and %d", dockerMaxTimeoutMs)
		}
		timeoutMs = n
	}
	return timeoutMs, ""
}

func parseDockerContainerRef(req *JsonVal, action string) (string, string, string) {
	ref := ""
	have := false
	for _, key := range []string{"container", "container_id"} {
		v := jsonGet(req, key)
		if v == nil || v.Kind == JSONNull {
			continue
		}
		if v.Kind != JSONString {
			return "", "invalid_request", "docker " + action + " " + key + " must be a string"
		}
		if have && v.Str != ref {
			return "", "invalid_request", "conflicting container id fields"
		}
		ref = v.Str
		have = true
	}
	if !have {
		return "", "invalid_request", "docker " + action + " needs a container id"
	}
	if !validDockerContainerRef(ref) {
		return "", "invalid_container", "invalid container id/ref"
	}
	return ref, "", ""
}

func (s *contextService) dockerErrorExtra(action string) map[string]any {
	return map[string]any{"op": "docker", "action": action, "no_mutation": true}
}

func (s *contextService) startDockerJob(action, container string, timeoutMs int,
	runtimeKind, runtimePath string, id any, audit *auditMeta) {
	if len(s.dockerJobs) >= dockerMaxRunning {
		s.respondError(id, "event_failed",
			fmt.Sprintf("too many running docker requests (max %d)", dockerMaxRunning), audit,
			map[string]any{
				"op": "docker", "action": action,
				"reason": "max_concurrent", "max_concurrent": dockerMaxRunning,
				"no_mutation": true,
			})
		return
	}
	s.nextDockerID++
	dockerID := fmt.Sprintf("docker-%d", s.nextDockerID)
	auditCopy := (*auditMeta)(nil)
	if audit != nil {
		c := *audit
		auditCopy = &c
	}
	job := &dockerJob{
		id: dockerID, client: s.cur, reqID: id, reqKey: dockerRequestKey(id),
		audit: auditCopy, action: action, container: container,
		timeoutMs: timeoutMs, runtimeKind: runtimeKind, runtimePath: runtimePath,
		cancel: make(chan struct{}),
	}
	if s.dockerJobs == nil {
		s.dockerJobs = make(map[string]*dockerJob)
	}
	s.dockerJobs[dockerID] = job
	cancelCh := job.cancel
	s.dockerWG.Add(1)
	go func() {
		defer s.dockerWG.Done()
		var outcome dockerOutcome
		if action == "list" {
			outcome = runDockerList(runtimeKind, runtimePath, timeoutMs, cancelCh, s.stopCh)
		} else {
			outcome = runDockerDetails(runtimeKind, runtimePath, container, timeoutMs, cancelCh, s.stopCh)
		}
		if outcome.stopped {
			return
		}
		s.sendDockerEvent(dockerEvent{dockerID: dockerID, job: job, outcome: outcome})
	}()
}

func (s *contextService) sendDockerEvent(ev dockerEvent) {
	if s == nil {
		return
	}
	if s.dockerEvents == nil {
		return
	}
	select {
	case s.dockerEvents <- ev:
	case <-s.stopCh:
	}
}

func (s *contextService) handleDockerEvent(ev dockerEvent) {
	if s == nil || ev.job == nil {
		return
	}
	if cur := s.dockerJobs[ev.dockerID]; cur != ev.job {
		return
	}
	delete(s.dockerJobs, ev.dockerID)
	if ev.outcome.code != "" {
		fields := map[string]any{
			"ok":    false,
			"code":  ev.outcome.code,
			"error": ev.outcome.message,
		}
		for k, v := range ev.outcome.extra {
			fields[k] = v
		}
		if _, has := fields["no_mutation"]; !has {
			fields["no_mutation"] = true
		}
		s.respondTo(ev.job.client, ev.job.reqID, fields, ev.job.audit)
		return
	}
	res := ev.outcome.result
	// A cancel that raced with a worker completing still settles once as
	// cancelled for the original request, discarding the container data.
	select {
	case <-ev.job.cancel:
		if res.Status == dockerStatusOK {
			res.Status = dockerStatusCancelled
			res.Cancelled = true
			res.TimedOut = false
			res.Containers = []dockerListContainer{}
			res.Container = nil
		}
	default:
	}
	fields := map[string]any{
		"ok":               true,
		"docker_id":        ev.dockerID,
		"action":           res.Action,
		"runtime_kind":     res.RuntimeKind,
		"status":           res.Status,
		"timed_out":        res.TimedOut,
		"cancelled":        res.Cancelled,
		"no_mutation":      true,
		"read_only":        true,
		"truncated":        res.Truncated,
		"output_truncated": res.OutputTruncated,
		"rows_truncated":   res.RowsTruncated,
		"fields_truncated": res.FieldsTruncated,
		"output_bytes":     res.OutputBytes,
		"output_limit":     dockerMaxStdoutBytes,
		"rows_limit":       dockerMaxRows,
		"timeout_ms":       res.TimeoutMs,
		"limits": map[string]any{
			"max_output_bytes": dockerMaxStdoutBytes,
			"max_rows":         dockerMaxRows,
			"max_timeout_ms":   dockerMaxTimeoutMs,
			"max_concurrent":   dockerMaxRunning,
		},
	}
	if res.Action == "details" {
		fields["container"] = res.Container
		if res.Container != nil {
			fields["count"] = 1
		} else {
			fields["count"] = 0
		}
	} else {
		containers := res.Containers
		if containers == nil {
			containers = []dockerListContainer{}
		}
		fields["containers"] = containers
		fields["count"] = len(containers)
	}
	s.respondTo(ev.job.client, ev.job.reqID, fields, ev.job.audit)
}

func (s *contextService) handleDockerCancel(req *JsonVal, id any, audit *auditMeta) {
	owner := s.cur
	dockerVal := jsonGet(req, "docker_id")
	reqVal := jsonGet(req, "request_id")
	haveDocker := dockerVal != nil && dockerVal.Kind != JSONNull
	haveReq := reqVal != nil && reqVal.Kind != JSONNull
	if haveDocker && dockerVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "docker cancel docker_id must be a string", audit,
			s.dockerErrorExtra("cancel"))
		return
	}
	if haveReq && reqVal.Kind != JSONString && reqVal.Kind != JSONNumber {
		s.respondError(id, "invalid_request",
			"docker cancel request_id must be a string or number", audit, s.dockerErrorExtra("cancel"))
		return
	}
	targetReqKey := ""
	if haveReq {
		if reqVal.Kind == JSONString {
			targetReqKey = "s:" + reqVal.Str
		} else {
			targetReqKey = "n:" + reqVal.Str
		}
	}
	ids := make([]string, 0, len(s.dockerJobs))
	for did, job := range s.dockerJobs {
		if job == nil || job.client == nil || job.client != owner {
			continue
		}
		match := true
		if haveDocker {
			match = did == dockerVal.Str
		}
		if haveReq {
			match = match && job.reqKey == targetReqKey && targetReqKey != ""
		}
		if match {
			ids = append(ids, did)
		}
	}
	sort.Strings(ids)
	if (haveDocker || haveReq) && len(ids) == 0 {
		s.respondError(id, "not_found", "no matching running docker request", audit,
			s.dockerErrorExtra("cancel"))
		return
	}
	cancelled := make([]string, 0, len(ids))
	for _, did := range ids {
		job := s.dockerJobs[did]
		if job == nil {
			continue
		}
		s.cancelDockerJob(job)
		cancelled = append(cancelled, did)
	}
	s.respond(id, map[string]any{
		"ok":              true,
		"action":          "cancel",
		"cancelled":       len(cancelled) > 0,
		"cancelled_count": len(cancelled),
		"docker_ids":      cancelled,
		"no_mutation":     true,
	}, audit)
}

func (s *contextService) cancelDockerJob(job *dockerJob) {
	if job == nil {
		return
	}
	if !job.cancelRequested {
		job.cancelRequested = true
		close(job.cancel)
	}
}

func (s *contextService) cancelDockerForClient(c *clientState) {
	if s == nil || c == nil {
		return
	}
	for did, job := range s.dockerJobs {
		if job != nil && job.client == c {
			delete(s.dockerJobs, did)
			s.cancelDockerJob(job)
		}
	}
}

func (s *contextService) handleDocker(req *JsonVal, id any, audit *auditMeta) {
	action := "list"
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "docker action must be a string", audit,
				s.dockerErrorExtra(action))
			return
		}
		action = v.Str
	}
	if action == "" {
		s.respondError(id, "invalid_request",
			"docker action must be list, details, stop, or cancel", audit,
			s.dockerErrorExtra(""))
		return
	}
	if s.cur == nil || !s.cur.dockerGranted {
		s.respondDockerDenied(id, audit, action)
		return
	}
	switch action {
	case "list":
		timeoutMs, msg := parseDockerTimeout(req)
		if msg != "" {
			s.respondError(id, "invalid_request", msg, audit, s.dockerErrorExtra("list"))
			return
		}
		kind, path, code, message, reason := resolveDockerRuntime(s.dockerRuntimeKind())
		if code != "" {
			s.respondDockerRuntimeError(id, audit, "list", s.dockerRuntimeKind(), code, message, reason)
			return
		}
		s.startDockerJob("list", "", timeoutMs, kind, path, id, audit)
	case "details":
		container, code, msg := parseDockerContainerRef(req, "details")
		if code != "" {
			s.respondError(id, code, msg, audit, s.dockerErrorExtra("details"))
			return
		}
		timeoutMs, tmsg := parseDockerTimeout(req)
		if tmsg != "" {
			s.respondError(id, "invalid_request", tmsg, audit, s.dockerErrorExtra("details"))
			return
		}
		kind, path, rcode, rmsg, reason := resolveDockerRuntime(s.dockerRuntimeKind())
		if rcode != "" {
			s.respondDockerRuntimeError(id, audit, "details", s.dockerRuntimeKind(), rcode, rmsg, reason)
			return
		}
		s.startDockerJob("details", container, timeoutMs, kind, path, id, audit)
	case "stop":
		container, code, msg := parseDockerContainerRef(req, "stop")
		if code != "" {
			s.respondError(id, code, msg, audit, s.dockerErrorExtra("stop"))
			return
		}
		// Owner policy for destructive container stop is not yet approved;
		// no runtime process is started and no container/state is mutated.
		s.respondDockerStopDeferred(id, audit, container)
	case "cancel":
		s.handleDockerCancel(req, id, audit)
	default:
		s.respondError(id, "invalid_request",
			"docker action must be list, details, stop, or cancel", audit,
			s.dockerErrorExtra(""))
	}
}

func (s *contextService) respondDockerRuntimeError(id any, audit *auditMeta,
	action, configuredKind, code, message, reason string) {
	if code == "invalid_request" {
		s.respondError(id, code, message, audit, s.dockerErrorExtra(action))
		return
	}
	extra := s.dockerErrorExtra(action)
	extra["runtime_kind"] = configuredKind
	extra["reason"] = reason
	s.respondError(id, code, message, audit, extra)
}
