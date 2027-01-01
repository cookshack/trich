package logic

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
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

// ---- runtime path validation / private files ----

func ocValidateRuntimePath(runtime string, create bool) (os.FileInfo, error) {
	st, err := ocLstatSafe(runtime)
	if err != nil {
		return nil, ocNewErr("cannot inspect runtime directory "+runtime+": "+err.Error(), 1)
	}
	if st == nil {
		if !create {
			return nil, nil
		}
		if err := os.MkdirAll(runtime, 0o700); err != nil {
			return nil, ocNewErr("cannot create runtime directory "+runtime+": "+err.Error(), 1)
		}
		if err := os.Chmod(runtime, 0o700); err != nil {
			return nil, ocNewErr("cannot create runtime directory "+runtime+": "+err.Error(), 1)
		}
		st, err = os.Lstat(runtime)
		if err != nil {
			return nil, ocNewErr("cannot create runtime directory "+runtime+": "+err.Error(), 1)
		}
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return nil, ocNewErr("runtime path is not a directory (symlinks refused): "+runtime, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr("runtime directory is not owned by current user: "+runtime, 2)
	}
	if st.Mode().Perm()&0o777 != 0o700 {
		return nil, ocNewErr("runtime directory permissions must be 0700 (got "+ocModeOct(st)+"): "+runtime+" (chmod 700 "+runtime+")", 2)
	}
	return st, nil
}

func ocEnsurePrivateDir(dir, label string) (os.FileInfo, error) {
	st, err := ocLstatSafe(dir)
	if err != nil {
		return nil, ocNewErr("cannot inspect "+label+" "+dir+": "+err.Error(), 1)
	}
	if st == nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, ocNewErr("cannot create "+label+" "+dir+": "+err.Error(), 1)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, ocNewErr("cannot create "+label+" "+dir+": "+err.Error(), 1)
		}
		st, err = os.Lstat(dir)
		if err != nil {
			return nil, ocNewErr("cannot create "+label+" "+dir+": "+err.Error(), 1)
		}
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return nil, ocNewErr(label+" is not a directory (symlinks refused): "+dir, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr(label+" is not owned by current user: "+dir, 2)
	}
	if st.Mode().Perm()&0o777 != 0o700 {
		return nil, ocNewErr(label+" permissions must be 0700 (got "+ocModeOct(st)+"): "+dir, 2)
	}
	return st, nil
}

func ocEnsureWorktreeRoot(dir, label string) (os.FileInfo, error) {
	parsed, err := ocAssertNoSymlinkComponents(ocPathResolve(dir), label)
	if err != nil {
		return nil, err
	}
	st := parsed
	if st == nil {
		st, err = ocLstatSafe(dir)
		if err != nil {
			return nil, ocNewErr("cannot inspect "+label+" "+dir+": "+err.Error(), 1)
		}
	}
	if st == nil {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, ocNewErr("cannot create "+label+" "+dir+": "+err.Error(), 1)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, ocNewErr("cannot create "+label+" "+dir+": "+err.Error(), 1)
		}
		st, err = os.Lstat(dir)
		if err != nil {
			return nil, ocNewErr("cannot create "+label+" "+dir+": "+err.Error(), 1)
		}
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return nil, ocNewErr(label+" is not a directory (symlinks refused): "+dir, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr(label+" is not owned by current user: "+dir, 2)
	}
	mode := uint32(st.Mode().Perm()) & 0o7777
	switch mode {
	case 0o700, 0o750, 0o755, 0o775:
	default:
		return nil, ocNewErr(label+" permissions must be one of 0700/0750/0755/0775 (got "+ocModeOct(st)+"): "+dir, 2)
	}
	return st, nil
}

func ocRequirePrivateFile(path, label string) (os.FileInfo, error) {
	st, err := ocLstatSafe(path)
	if err != nil {
		return nil, ocNewErr("cannot inspect "+label+" "+path+": "+err.Error(), 1)
	}
	if st == nil {
		return nil, nil
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return nil, ocNewErr("refusing non-regular "+label+" path: "+path, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr(label+" is not owned by current user: "+path, 2)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, ocNewErr(label+" permissions must not allow group/other access (got "+ocModeOct(st)+"): "+path, 2)
	}
	return st, nil
}

func ocReadPrivateFile(path, label string, maxBytes int64) (*string, error) {
	st, err := ocRequirePrivateFile(path, label)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, nil
	}
	if st.Size() > maxBytes {
		return nil, ocNewErr(label+" is too large: "+path, 2)
	}
	fd, oerr := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if oerr != nil {
		return nil, ocNewErr("cannot open "+label+" "+path+": "+oerr.Error(), 2)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, ferr := f.Stat()
	if ferr != nil {
		return nil, ocNewErr("cannot open "+label+" "+path+": "+ferr.Error(), 2)
	}
	if !fst.Mode().IsRegular() {
		return nil, ocNewErr("refusing "+label+" changed during read: "+path, 2)
	}
	if uid, ok := ocUID(fst); ok && int(uid) != os.Geteuid() {
		return nil, ocNewErr("refusing "+label+" changed during read: "+path, 2)
	}
	data, rerr := io.ReadAll(f)
	if rerr != nil {
		return nil, ocNewErr("cannot read "+label+" "+path+": "+rerr.Error(), 2)
	}
	s := string(data)
	return &s, nil
}

func ocWritePrivateFile(path, content, label string) error {
	st, err := ocLstatSafe(path)
	if err != nil {
		return ocNewErr("cannot inspect "+label+" "+path+": "+err.Error(), 1)
	}
	if st != nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return ocNewErr("refusing non-regular "+label+" path: "+path, 2)
		}
		if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
			return ocNewErr(label+" is not owned by current user: "+path, 2)
		}
		if st.Mode().Perm()&0o077 != 0 {
			return ocNewErr(label+" permissions must not allow group/other access: "+path, 2)
		}
		_ = os.Remove(path)
	}
	fd, oerr := syscall.Open(path,
		syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if oerr != nil {
		return ocNewErr("cannot create "+label+" "+path+": "+oerr.Error(), 1)
	}
	f := os.NewFile(uintptr(fd), path)
	_, werr := f.WriteString(content)
	if werr == nil {
		_ = f.Chmod(0o600)
	}
	cerr := f.Close()
	if werr != nil {
		return ocNewErr("cannot create "+label+" "+path+": "+werr.Error(), 1)
	}
	if cerr != nil {
		return ocNewErr("cannot create "+label+" "+path+": "+cerr.Error(), 1)
	}
	return nil
}

func ocRemovePrivateFile(path, label string) (bool, error) {
	st, err := ocLstatSafe(path)
	if err != nil {
		return false, ocNewErr("cannot inspect "+label+" "+path+": "+err.Error(), 1)
	}
	if st == nil {
		return false, nil
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
		return false, ocNewErr("refusing to remove non-regular "+label+" path: "+path, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return false, ocNewErr("refusing to remove "+label+" not owned by current user: "+path, 2)
	}
	if err := os.Remove(path); err != nil {
		return false, ocNewErr("cannot remove "+label+" "+path+": "+err.Error(), 1)
	}
	return true, nil
}

func ocEnsureLogFile(metadataDir string) (string, error) {
	logPath := filepath.Join(metadataDir, "opencode.log")
	st, err := ocRequirePrivateFile(logPath, "opencode log")
	if err != nil {
		return "", err
	}
	if st == nil {
		fd, oerr := syscall.Open(logPath,
			syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
		if oerr != nil {
			return "", ocNewErr("cannot create opencode log "+logPath+": "+oerr.Error(), 1)
		}
		f := os.NewFile(uintptr(fd), logPath)
		_ = f.Chmod(0o600)
		_ = f.Close()
	}
	return logPath, nil
}

func ocAppendLog(logPath, text string) error {
	clean := ocRedact(text)
	if clean == "" {
		return nil
	}
	st, err := ocRequirePrivateFile(logPath, "opencode log")
	if err != nil {
		return err
	}
	var fd int
	if st == nil {
		fd, err = syscall.Open(logPath,
			syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_APPEND, 0o600)
	} else {
		fd, err = syscall.Open(logPath,
			syscall.O_WRONLY|syscall.O_CREAT|syscall.O_APPEND|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	}
	if err != nil {
		return ocNewErr("cannot open opencode log "+logPath+": "+err.Error(), 1)
	}
	f := os.NewFile(uintptr(fd), logPath)
	_, werr := f.WriteString(clean)
	if werr == nil {
		_ = f.Chmod(0o600)
	}
	cerr := f.Close()
	if werr != nil {
		return ocNewErr("cannot write opencode log "+logPath+": "+werr.Error(), 1)
	}
	if cerr != nil {
		return ocNewErr("cannot write opencode log "+logPath+": "+cerr.Error(), 1)
	}
	return nil
}

func ocAppendLogSafe(logPath, text string) {
	if logPath == "" {
		return
	}
	_ = ocAppendLog(logPath, text)
}

func ocLogLine(logPath, text string) {
	if logPath == "" {
		return
	}
	clean := strings.TrimRight(ocRedact(text), " \t\r\n\f\v")
	ocAppendLogSafe(logPath, "[trich-opencode] "+clean+"\n")
}

// ---- runtime discovery / execution ----

func ocFindOnPath(name string) string {
	dirs := strings.Split(os.Getenv("PATH"), ":")
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		st, err := os.Stat(candidate)
		if err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return candidate
		}
	}
	return ""
}

func ocValidateRuntimeKind(kind string) (string, error) {
	if kind != "auto" && kind != "docker" && kind != "podman" {
		return "", ocNewErr("invalid --runtime-kind: "+kind+" (use auto, docker, or podman)", 2)
	}
	return kind, nil
}

type ocRuntime struct {
	kind string
	path string
}

func ocDetectRuntime(kind string) (ocRuntime, error) {
	if _, err := ocValidateRuntimeKind(kind); err != nil {
		return ocRuntime{}, err
	}
	if kind == "auto" {
		for _, name := range []string{"docker", "podman"} {
			if p := ocFindOnPath(name); p != "" {
				return ocRuntime{kind: name, path: p}, nil
			}
		}
		return ocRuntime{}, ocNewErr("no container runtime available: neither docker nor podman found on PATH "+
			"(install/provide docker or podman, or pass --runtime-kind docker|podman)", 1)
	}
	p := ocFindOnPath(kind)
	if p == "" {
		return ocRuntime{}, ocNewErr("container runtime \""+kind+"\" not found on PATH "+
			"(install/provide "+kind+" or pass --runtime-kind auto|docker|podman)", 1)
	}
	return ocRuntime{kind: kind, path: p}, nil
}

func ocFindRecordedRuntime(kind string) (ocRuntime, error) {
	if kind != "docker" && kind != "podman" {
		return ocRuntime{}, ocNewErr("invalid recorded container runtime: "+kind, 2)
	}
	p := ocFindOnPath(kind)
	if p == "" {
		return ocRuntime{}, ocNewErr("recorded container runtime \""+kind+"\" not found on PATH; "+
			"cannot inspect or verify the container", 1)
	}
	return ocRuntime{kind: kind, path: p}, nil
}

type ocRunResult struct {
	ok     bool
	status int
	stdout string
	stderr string
	err    string
	hasErr bool
}

func ocRunRuntime(runtimePath string, args []string, timeoutMs int64, env []string) ocRunResult {
	cmd := exec.Command(runtimePath, args...)
	if env != nil {
		cmd.Env = env
	} else {
		cmd.Env = os.Environ()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return ocRunResult{status: 0, stdout: stdout.String(), stderr: stderr.String(), err: err.Error(), hasErr: true}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var runErr error
	if timeoutMs > 0 {
		timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
		select {
		case runErr = <-done:
			timer.Stop()
		case <-timer.C:
			_ = cmd.Process.Kill()
			<-done
			msg := fmt.Sprintf("timed out after %dms", timeoutMs)
			return ocRunResult{status: 0, stdout: stdout.String(), stderr: stderr.String(), err: msg, hasErr: true}
		}
	} else {
		runErr = <-done
	}
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			code := ee.ExitCode()
			return ocRunResult{ok: code == 0, status: code, stdout: stdout.String(), stderr: stderr.String()}
		}
		return ocRunResult{status: 0, stdout: stdout.String(), stderr: stderr.String(), err: runErr.Error(), hasErr: true}
	}
	return ocRunResult{ok: true, status: 0, stdout: stdout.String(), stderr: stderr.String()}
}

func ocRuntimeTail(r *ocRunResult, limit int) string {
	raw := ""
	if r != nil {
		raw = r.stderr + r.stdout
	}
	compact := strings.Join(strings.Fields(ocRedact(raw)), " ")
	if len(compact) > limit {
		compact = compact[len(compact)-limit:]
	}
	return compact
}

type ocInspectInfo struct {
	exists      bool
	running     bool
	status      string
	labelsKnown bool
	labels      map[string]string
	pid         *int
}

func ocInspectContainer(rt ocRuntime, name string) (ocInspectInfo, error) {
	res := ocRunRuntime(rt.path, []string{"inspect", "--format={{json .}}", name}, 5000, nil)
	if res.hasErr {
		return ocInspectInfo{}, ocNewErr("container inspect failed: "+ocRedact(res.err), 1)
	}
	if res.status != 0 {
		return ocInspectInfo{labels: map[string]string{}}, nil
	}
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(res.stdout)))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return ocInspectInfo{exists: true, labels: map[string]string{}}, nil
	}
	if arr, ok := parsed.([]any); ok {
		if len(arr) != 1 {
			return ocInspectInfo{exists: true, labels: map[string]string{}}, nil
		}
		parsed = arr[0]
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj == nil {
		return ocInspectInfo{exists: true, labels: map[string]string{}}, nil
	}
	state, _ := obj["State"].(map[string]any)
	config, _ := obj["Config"].(map[string]any)
	status := ""
	if state != nil {
		if s, ok := state["Status"].(string); ok {
			status = strings.TrimSpace(s)
		}
	}
	labels := map[string]string{}
	labelsKnown := false
	var rawLabels any
	hasRaw := false
	if config != nil {
		rawLabels, hasRaw = config["Labels"]
	}
	if !hasRaw || rawLabels == nil {
		labelsKnown = true
	} else if lm, ok := rawLabels.(map[string]any); ok {
		for k, v := range lm {
			if v == nil {
				labels[k] = ""
			} else {
				labels[k] = fmt.Sprint(v)
			}
		}
		labelsKnown = true
	}
	var pid *int
	if state != nil {
		if n, ok := ocJSONInt(state["Pid"]); ok && n > 0 {
			pid = &n
		}
	}
	return ocInspectInfo{
		exists: true, running: status == "running", status: status,
		labelsKnown: labelsKnown, labels: labels, pid: pid,
	}, nil
}

func ocLabelsOwned(labels map[string]string, rhash, context, work string) bool {
	return labels != nil &&
		labels["trich.opencode"] == "1" &&
		labels["trich.runtime"] == rhash &&
		labels["trich.context"] == context &&
		labels["trich.work"] == work
}

func ocLabelsOwnedBuffer(labels map[string]string, rhash, context, work, bufferID, workspaceID string) bool {
	return ocLabelsOwned(labels, rhash, context, work) &&
		labels["trich.buffer"] == bufferID &&
		labels["trich.workspace"] == workspaceID
}

var ocContainerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
var ocLoopbackPortRe = regexp.MustCompile(`^127\.0\.0\.1:([0-9]+)$`)

func ocContainerNameValid(name string) bool {
	return ocContainerNameRe.MatchString(name)
}

func ocParseLoopbackPort(output string) (int, string, bool) {
	normalized := strings.ReplaceAll(output, "\r\n", "\n")
	lines := []string{}
	for _, l := range strings.Split(normalized, "\n") {
		l = strings.TrimSpace(l)
		if l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return 0, "empty port output", false
	}
	found := 0
	for _, line := range lines {
		m := ocLoopbackPortRe.FindStringSubmatch(line)
		if m == nil {
			return 0, "non-loopback or unparsable port binding: " + ocRedact(line), false
		}
		port, err := strconv.Atoi(m[1])
		if err != nil || port < 1 || port > 65535 {
			return 0, "invalid published port: " + m[1], false
		}
		if found != 0 && found != port {
			return 0, "multiple published ports returned: " + ocRedact(strings.Join(lines, ", ")), false
		}
		found = port
	}
	return found, "", true
}

func ocDiscoverPort(rt ocRuntime, name string) (int, error) {
	var last *ocRunResult
	for i := 0; i < 50; i++ {
		res := ocRunRuntime(rt.path, []string{"port", name, strconv.Itoa(ocContainerPort)}, 5000, nil)
		if res.hasErr {
			return 0, ocNewErr("container port discovery failed: "+ocRedact(res.err), 1)
		}
		if res.status == 0 && strings.TrimSpace(res.stdout) != "" {
			port, why, ok := ocParseLoopbackPort(res.stdout)
			if !ok {
				return 0, ocNewErr("refusing non-loopback container port for "+name+": "+why, 2)
			}
			return port, nil
		}
		rCopy := res
		last = &rCopy
		if i+1 < 50 {
			time.Sleep(100 * time.Millisecond)
		}
	}
	tail := ocRuntimeTail(last, 500)
	if tail == "" {
		tail = "no output"
	}
	return 0, ocNewErr("could not discover loopback port "+strconv.Itoa(ocContainerPort)+" for container "+name+": "+tail, 1)
}

func ocBasicAuth(password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("opencode:"+password))
}

func ocHealthTimeoutMs(defaultMs int, envName string) time.Duration {
	if raw := os.Getenv(envName); raw != "" && nativeCreateDigitsRe.MatchString(raw) {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 && n <= 9007199254740991 {
			return time.Duration(n) * time.Millisecond
		}
	}
	return time.Duration(defaultMs) * time.Millisecond
}

type ocHealthResult struct {
	ok      bool
	version string
	why     string
}

var ocHTTPClient = &http.Client{Timeout: 2 * time.Second}

func ocCheckHealth(urlStr, password string, timeout time.Duration, rt *ocRuntime, name, logPath string) ocHealthResult {
	deadline := time.Now().Add(timeout)
	lastErr := ""
	attempts := 0
	for time.Now().Before(deadline) || time.Now().Equal(deadline) {
		if attempts > 0 && rt != nil && name != "" && attempts%10 == 0 {
			info, err := ocInspectContainer(*rt, name)
			if err != nil {
				return ocHealthResult{why: "container inspect failed during health check"}
			}
			if !info.exists {
				return ocHealthResult{why: "container exited during health check"}
			}
			if !info.running {
				state := info.status
				if state == "" {
					state = "unknown"
				}
				return ocHealthResult{why: "container not running during health check (state: " + state + ")"}
			}
		}
		attempts++
		req, rerr := http.NewRequest("GET", urlStr+"/api/info", nil)
		if rerr == nil {
			req.Header.Set("authorization", ocBasicAuth(password))
			client := &http.Client{Timeout: 2 * time.Second}
			resp, derr := client.Do(req)
			if derr == nil {
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode == 200 {
					var info map[string]any
					_ = json.Unmarshal(body, &info)
					rawVersion := ""
					if v, ok := info["version"].(string); ok {
						rawVersion = v
					} else if v, ok := info["opencode_version"].(string); ok {
						rawVersion = v
					}
					version := ""
					if nativeCreateVersionRe.MatchString(rawVersion) {
						version = rawVersion
					}
					return ocHealthResult{ok: true, version: version}
				}
				lastErr = "HTTP " + strconv.Itoa(resp.StatusCode)
			} else {
				var ne interface{ Timeout() bool }
				if errors.As(derr, &ne) && ne.Timeout() {
					lastErr = "timeout"
				} else if ue, ok := derr.(*url.Error); ok && ue.Err != nil {
					lastErr = ue.Err.Error()
				} else {
					lastErr = derr.Error()
				}
			}
		}
		if !time.Now().Before(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	why := "timed out after " + strconv.FormatInt(int64(timeout/time.Millisecond), 10) + "ms waiting for " + urlStr + "/api/info"
	if lastErr != "" {
		why += " (last error: " + ocRedact(lastErr) + ")"
	}
	return ocHealthResult{why: why}
}

// ---- host auth + credential seeding ----

func ocHostAuthPath(homeOpt string) string {
	home := homeOpt
	if homeOpt == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "opencode", "auth.json")
}

type ocAuthKey struct {
	integrationID string
	key           string
}

var ocAuthSkipKeys = map[string]bool{
	"type": true, "id": true, "integrationID": true, "label": true, "providerID": true,
}

func ocReadHostAuthKeys(file string, useDefault bool) []ocAuthKey {
	if useDefault {
		file = ocHostAuthPath("")
	}
	if file == "" {
		return nil
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	var raw any
	if dec.Decode(&raw) != nil {
		return nil
	}
	obj, ok := raw.(map[string]any)
	if !ok || obj == nil {
		return nil
	}
	out := []ocAuthKey{}
	var registerValue func(any)
	registerValue = func(node any) {
		switch x := node.(type) {
		case string:
			if x != "" {
				ocRegisterSecret(x)
			}
		case []any:
			for _, item := range x {
				registerValue(item)
			}
		case map[string]any:
			for key, item := range x {
				if ocAuthSkipKeys[key] {
					continue
				}
				registerValue(item)
			}
		}
	}
	for id, value := range obj {
		registerValue(value)
		if m, ok := value.(map[string]any); ok && m["type"] == "api" {
			if key, ok := m["key"].(string); ok && key != "" {
				ocRegisterSecret(key)
				out = append(out, ocAuthKey{integrationID: id, key: key})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].integrationID < out[j].integrationID })
	return out
}

func ocRegisterAuthSecretsForPath(authPath string) {
	if authPath == "" {
		return
	}
	_ = ocReadHostAuthKeys(authPath, false)
}

func ocRegisterHostAuthSecrets() {
	_ = ocReadHostAuthKeys("", true)
	if key := os.Getenv("EXA_API_KEY"); key != "" {
		ocRegisterSecret(key)
	}
}

var ocCredIDRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func ocSeedCredentials(urlStr, password, logPath string, keys []ocAuthKey, useDefault bool) {
	if useDefault {
		keys = ocReadHostAuthKeys("", true)
	}
	auth := ocBasicAuth(password)
	client := &http.Client{Timeout: 10 * time.Second}
	for _, entry := range keys {
		id := "cred_legacy_" + ocCredIDRe.ReplaceAllString(entry.integrationID, "_")
		headers := map[string]string{"content-type": "application/json", "authorization": auth}
		bodyMap := map[string]any{
			"id":            id,
			"integrationID": entry.integrationID,
			"label":         "API key",
			"value":         map[string]any{"type": "key", "key": entry.key},
		}
		body := ocJSONString(bodyMap)
		post := func() (int, error) {
			req, _ := http.NewRequest("POST", urlStr+"/api/credential", strings.NewReader(body))
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			resp, err := client.Do(req)
			if err != nil {
				return 0, err
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusConflict {
				req2, _ := http.NewRequest("DELETE", urlStr+"/api/credential/"+id, nil)
				req2.Header.Set("authorization", auth)
				if resp2, err2 := client.Do(req2); err2 == nil {
					_, _ = io.Copy(io.Discard, resp2.Body)
					resp2.Body.Close()
				}
				req3, _ := http.NewRequest("POST", urlStr+"/api/credential", strings.NewReader(body))
				for k, v := range headers {
					req3.Header.Set(k, v)
				}
				resp3, err3 := client.Do(req3)
				if err3 != nil {
					return 0, err3
				}
				_, _ = io.Copy(io.Discard, resp3.Body)
				resp3.Body.Close()
				return resp3.StatusCode, nil
			}
			return resp.StatusCode, nil
		}
		status, err := post()
		if err != nil {
			msg := "trich-opencode: credential seed failed for " + entry.integrationID + "\n"
			ocAppendLogSafe(logPath, "[trich-opencode] "+strings.TrimPrefix(msg, "trich-opencode: "))
			fmt.Fprint(ocStderr, msg)
			continue
		}
		if status < 200 || status > 299 {
			msg := "trich-opencode: credential seed failed for " + entry.integrationID +
				": HTTP " + strconv.Itoa(status) + "\n"
			ocAppendLogSafe(logPath, "[trich-opencode] "+strings.TrimPrefix(msg, "trich-opencode: "))
			fmt.Fprint(ocStderr, msg)
		} else {
			ocAppendLogSafe(logPath, "[trich-opencode] credential seeded for "+entry.integrationID+"\n")
		}
	}
}

// ---- image ensure ----

func ocRepoRoot() string {
	if r := os.Getenv("TRICH_OPENCODE_ROOT"); r != "" {
		return ocNormalDir(r)
	}
	if exe, err := os.Executable(); err == nil {
		exe, _ = filepath.EvalSymlinks(exe)
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == ".build" {
			lg := filepath.Dir(dir)
			if filepath.Base(lg) == "logic-go" {
				return filepath.Dir(lg)
			}
			return lg
		}
		if filepath.Base(dir) == "bin" {
			return filepath.Dir(dir)
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func ocImageInputPaths(root string) []string {
	return []string{
		filepath.Join(root, "docker", "opencode"),
		filepath.Join(root, "bin", "trich-subsession.mjs"),
		filepath.Join(root, "bin", "trich-subsession-lib.mjs"),
		filepath.Join(root, ".dockerignore"),
	}
}

func ocPathNewerThan(path string, stamp time.Time) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	if st.ModTime().After(stamp) {
		return true
	}
	if !st.IsDir() {
		return false
	}
	stack := []string{path}
	for len(stack) > 0 {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			p := filepath.Join(dir, entry.Name())
			est, err := os.Stat(p)
			if err != nil {
				continue
			}
			if est.ModTime().After(stamp) {
				return true
			}
			if entry.IsDir() {
				stack = append(stack, p)
			}
		}
	}
	return false
}

func ocImageInputsNewerThan(stampPath string) bool {
	st, err := os.Stat(stampPath)
	if err != nil {
		return true
	}
	for _, input := range ocImageInputPaths(ocRepoRoot()) {
		if _, err := os.Stat(input); err != nil {
			return true
		}
		if ocPathNewerThan(input, st.ModTime()) {
			return true
		}
	}
	return false
}

func ocTouchFile(path string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_ = f.Close()
	}
}

func ocNormalizeImageName(image string) string {
	if image == ocLegacyDefaultImage {
		return ocDefaultImage
	}
	return image
}

func ocImagesEquivalent(a, b string) bool {
	return ocNormalizeImageName(a) == ocNormalizeImageName(b)
}

func ocEnsureImageDirect(kind, rtPath, image string, buildOutput *[]string) error {
	root := ocRepoRoot()
	stampPath := filepath.Join(root, ".oc-stamp")
	targetImage := ocNormalizeImageName(image)
	dockerfile := filepath.Join(root, "docker", "opencode", "Dockerfile")
	needs := false
	inspect := ocRunRuntime(rtPath, []string{"image", "inspect", targetImage}, 30000, nil)
	if inspect.status != 0 {
		needs = true
	} else if _, err := os.Stat(stampPath); err != nil {
		needs = true
	} else if ocImageInputsNewerThan(stampPath) {
		needs = true
	}
	if !needs {
		return nil
	}
	build := ocRunRuntime(rtPath,
		[]string{"build", "--progress=plain", "-f", dockerfile, "-t", targetImage, root}, 0, nil)
	*buildOutput = append(*buildOutput, build.stdout+build.stderr)
	if build.status != 0 || build.hasErr {
		text := strings.TrimSpace(ocRedact(build.stderr + build.stdout))
		tail := text
		if len(tail) > 800 {
			tail = tail[len(tail)-800:]
		}
		status := strconv.Itoa(build.status)
		if build.hasErr {
			status = "error"
		}
		msg := "image ensure failed: " + kind + " build -t " + targetImage +
			" -f " + dockerfile + " " + root + " (exit " + status + ")"
		if tail != "" {
			msg += ": " + tail
		}
		msg += "; build with: bin/oc-ensure (or " + kind + " build -f docker/opencode/Dockerfile -t " +
			targetImage + " .)"
		return ocNewErr(msg, 1)
	}
	ocTouchFile(stampPath)
	return nil
}

func ocEnsureImage(rt ocRuntime, image string, output *[]string) error {
	targetImage := ocNormalizeImageName(image)
	if targetImage != ocDefaultImage {
		return nil
	}
	root := ocRepoRoot()
	ensureScript := filepath.Join(root, "bin", "oc-ensure")
	if rt.kind == "docker" {
		if fi, err := os.Stat(ensureScript); err == nil && fi.Mode().IsRegular() {
			cmd := exec.Command(ensureScript)
			cmd.Dir = root
			env := append([]string(nil), os.Environ()...)
			replaced := false
			for i := range env {
				if strings.HasPrefix(env[i], "TRICH_ROOT=") {
					env[i] = "TRICH_ROOT=" + root
					replaced = true
				}
			}
			if !replaced {
				env = append(env, "TRICH_ROOT="+root)
			}
			cmd.Env = env
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err := cmd.Run()
			if stdout.String() != "" {
				*output = append(*output, stdout.String())
			}
			if stderr.String() != "" {
				*output = append(*output, stderr.String())
			}
			if err == nil {
				return nil
			}
			if _, ok := err.(*exec.ExitError); !ok {
				return ocNewErr("image ensure failed via bin/oc-ensure: "+ocRedact(err.Error())+
					"; build with: bin/oc-ensure (or docker build -f docker/opencode/Dockerfile -t "+
					targetImage+" .)", 1)
			}
			status := 1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				status = ee.ExitCode()
			}
			text := strings.TrimSpace(ocRedact(stderr.String() + stdout.String()))
			tail := text
			if len(tail) > 800 {
				tail = tail[len(tail)-800:]
			}
			msg := "image ensure failed via bin/oc-ensure (exit " + strconv.Itoa(status) + ")"
			if tail != "" {
				msg += ": " + tail
			}
			msg += "; build with: bin/oc-ensure (or docker build -f docker/opencode/Dockerfile -t " +
				targetImage + " .)"
			return ocNewErr(msg, 1)
		}
	}
	directOutput := []string{}
	if err := ocEnsureImageDirect(rt.kind, rt.path, targetImage, &directOutput); err != nil {
		return err
	}
	*output = append(*output, directOutput...)
	return nil
}

func ocResolveTz() string {
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" {
		return tz
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		mark := "/zoneinfo/"
		if idx := strings.Index(target, mark); idx >= 0 {
			return target[idx+len(mark):]
		}
	}
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

// ---- container logs / metadata ----

func ocCleanupFailedRunContainer(rt ocRuntime, name, runOutput string, verifyLabels func(map[string]string) bool) {
	if ocSanitizeContainerId(runOutput) == "" {
		return
	}
	info, err := ocInspectContainer(rt, name)
	if err != nil {
		return
	}
	if info.exists && info.labelsKnown && verifyLabels(info.labels) {
		_ = ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
	}
}

func ocFetchContainerLogs(rt ocRuntime, name, logPath string) {
	res := ocRunRuntime(rt.path, []string{"logs", "--tail", "200", name}, 5000, nil)
	if res.status != 0 {
		return
	}
	text := ocRedact(res.stdout + res.stderr)
	if text != "" {
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		ocAppendLogSafe(logPath, text)
	}
}

func ocSanitizeContainerId(output string) string {
	raw := strings.TrimSpace(output)
	if idx := strings.IndexAny(raw, "\r\n"); idx >= 0 {
		raw = strings.TrimSpace(raw[:idx])
	}
	if raw == "" {
		return ""
	}
	if nativeCreateContainerIDRe.MatchString(raw) {
		return raw
	}
	return ""
}

func ocCleanStaleMetadataFiles(metadataDir string) ([]string, error) {
	cleaned := []string{}
	files := []struct{ name, label string }{
		{"server.json", "server metadata"},
		{"password", "password"},
		{"password.env", "password env"},
		{"auth-placeholder.json", "auth placeholder"},
	}
	for _, f := range files {
		ok, err := ocRemovePrivateFile(filepath.Join(metadataDir, f.name), f.label)
		if err != nil {
			return nil, err
		}
		if ok {
			cleaned = append(cleaned, f.name)
		}
	}
	return cleaned, nil
}

func ocDecodeJSONObject(raw []byte, path string) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, ocNewErr("invalid server metadata JSON: "+path+
			"; refusing to guess (use: trich-opencode stop-all --runtime "+filepath.Dir(filepath.Dir(path))+
			" or prune)", 2)
	}
	obj, ok := v.(map[string]any)
	if !ok || obj == nil {
		return nil, ocNewErr("invalid server metadata object: "+path, 2)
	}
	return obj, nil
}

func ocLoadServerMeta(metadataDir, runtime string) (map[string]any, error) {
	path := filepath.Join(metadataDir, "server.json")
	st, err := ocRequirePrivateFile(path, "server metadata")
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, nil
	}
	rawPtr, err := ocReadPrivateFile(path, "server metadata", ocMaxMetadataBytes)
	if err != nil {
		return nil, err
	}
	raw := ""
	if rawPtr != nil {
		raw = *rawPtr
	}
	var meta map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if derr := dec.Decode(&meta); derr != nil {
		return nil, ocNewErr("invalid server metadata JSON: "+path+
			"; refusing to guess (use: trich-opencode stop-all --runtime "+runtime+" or prune)", 2)
	}
	if meta == nil {
		return nil, ocNewErr("invalid server metadata object: "+path, 2)
	}
	for _, f := range []string{"url", "container", "runtime", "work", "context", "image", "version"} {
		if _, ok := meta[f].(string); !ok {
			return nil, ocNewErr("invalid server metadata field "+f+": "+path, 2)
		}
	}
	port, ok := ocJSONInt(meta["port"])
	if !ok || port < 1 || port > 65535 {
		return nil, ocNewErr("invalid server metadata port: "+path, 2)
	}
	pid, ok := ocJSONInt(meta["pid"])
	if !ok || pid < 0 {
		return nil, ocNewErr("invalid server metadata pid: "+path, 2)
	}
	runtimeVal, _ := meta["runtime"].(string)
	if runtimeVal != "docker" && runtimeVal != "podman" {
		return nil, ocNewErr("invalid server metadata runtime: "+path, 2)
	}
	container, _ := meta["container"].(string)
	if !ocContainerNameValid(container) {
		return nil, ocNewErr("invalid server metadata container name: "+path, 2)
	}
	work, _ := meta["work"].(string)
	if !strings.HasPrefix(work, "/") {
		return nil, ocNewErr("invalid server metadata work path: "+path, 2)
	}
	urlVal, _ := meta["url"].(string)
	m := nativeMetaLoopbackRe.FindStringSubmatch(urlVal)
	if m == nil {
		return nil, ocNewErr("server metadata URL must be loopback-only and match port: "+path, 2)
	}
	urlPort, _ := strconv.Atoi(m[1])
	if urlPort != port {
		return nil, ocNewErr("server metadata URL must be loopback-only and match port: "+path, 2)
	}
	return meta, nil
}

func ocReadPassword(metadataDir string) (*string, error) {
	path := filepath.Join(metadataDir, "password")
	rawPtr, err := ocReadPrivateFile(path, "password", 4096)
	if err != nil {
		return nil, err
	}
	if rawPtr == nil {
		return nil, nil
	}
	password := strings.TrimSpace(*rawPtr)
	if password == "" {
		return nil, nil
	}
	ocRegisterSecret(password)
	ocRegisterSecret("opencode:" + password)
	ocRegisterSecret(ocBasicAuth(password))
	return &password, nil
}

func ocWriteServerMeta(metadataDir string, meta map[string]any) error {
	path := filepath.Join(metadataDir, "server.json")
	obj := struct {
		URL       any `json:"url"`
		Port      any `json:"port"`
		Pid       any `json:"pid"`
		Container any `json:"container"`
		Runtime   any `json:"runtime"`
		Work      any `json:"work"`
		Context   any `json:"context"`
		Image     any `json:"image"`
		Version   any `json:"version"`
	}{
		URL: meta["url"], Port: meta["port"], Pid: meta["pid"], Container: meta["container"],
		Runtime: meta["runtime"], Work: meta["work"], Context: meta["context"],
		Image: meta["image"], Version: meta["version"],
	}
	return ocWritePrivateFile(path, ocJSONPretty(obj)+"\n", "server metadata")
}

func ocValidateMetaString(value any, label, path string, allowEmpty bool) (string, error) {
	s, ok := value.(string)
	if !ok {
		return "", ocNewErr("invalid server metadata field "+label+": "+path, 2)
	}
	if !allowEmpty && s == "" {
		return "", ocNewErr("invalid server metadata field "+label+" (empty): "+path, 2)
	}
	if ocHasUnsafePathChars(s) {
		return "", ocNewErr("invalid/unsafe server metadata field "+label+": "+path, 2)
	}
	return s, nil
}

func ocValidateMetaPath(value any, label, path string, optional bool) (string, error) {
	if value == nil || value == "" {
		if optional {
			return "", nil
		}
		return "", ocNewErr("invalid server metadata field "+label+" (missing): "+path, 2)
	}
	s, ok := value.(string)
	if !ok {
		return "", ocNewErr("invalid server metadata field "+label+": "+path, 2)
	}
	if !strings.HasPrefix(s, "/") || s == "/" || ocUnsafePathRe.MatchString(s) {
		return "", ocNewErr("invalid/unsafe server metadata "+label+" path: "+path, 2)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", ocNewErr("invalid/unsafe server metadata "+label+" path: "+path, 2)
		}
	}
	return ocNormalDir(filepath.Clean(s)), nil
}

type ocBufferMeta struct {
	url                 string
	port                int
	pid                 int
	container           string
	containerID         string
	runtime             string
	runtimeKind         string
	runtimeKindPresent  bool
	work                string
	context             string
	image               string
	version             string
	bufferID            string
	workspaceID         string
	worktree            string
	worktreePresent     bool
	dataDir             string
	dataDirPresent      bool
	authPath            string
	authPathPresent     bool
	home                string
	homePresent         bool
	opencodeBin         string
	opencodeBinPresent  bool
	explicitPort        *int
	explicitPortPresent bool
	mounts              []containerMount
	mountsPresent       bool
	mountsCanonical     string
	mountsHash          string
}

var ocMetaSecretKeyRe = regexp.MustCompile(`(?i)^(password|passwd|authorization|token|secret|opencode_password)$`)

func ocLoadBufferMeta(metadataDir, runtime, expectedBufferID string, expectedPresent bool) (*ocBufferMeta, error) {
	path := filepath.Join(metadataDir, "server.json")
	st, err := ocRequirePrivateFile(path, "server metadata")
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, nil
	}
	rawPtr, err := ocReadPrivateFile(path, "server metadata", ocMaxMetadataBytes)
	if err != nil {
		return nil, err
	}
	raw := ""
	if rawPtr != nil {
		raw = *rawPtr
	}
	var meta map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if derr := dec.Decode(&meta); derr != nil {
		return nil, ocNewErr("invalid server metadata JSON: "+path+
			"; refusing to guess (use: trich-opencode stop-all --runtime "+runtime+" or prune)", 2)
	}
	if meta == nil {
		return nil, ocNewErr("invalid server metadata object: "+path, 2)
	}
	for key := range meta {
		if ocMetaSecretKeyRe.MatchString(key) {
			return nil, ocNewErr("refusing server metadata with secret-like field "+key+": "+path, 2)
		}
	}
	for _, f := range []string{"url", "container", "runtime", "work", "image", "version"} {
		if _, ok := meta[f].(string); !ok {
			return nil, ocNewErr("invalid server metadata field "+f+": "+path, 2)
		}
	}
	if v, present := meta["context"]; present {
		if _, ok := v.(string); !ok {
			return nil, ocNewErr("invalid server metadata field context: "+path, 2)
		}
	}
	if v, present := meta["context_id"]; present {
		if _, ok := v.(string); !ok {
			return nil, ocNewErr("invalid server metadata field context_id: "+path, 2)
		}
	}
	context := ""
	if v, ok := meta["context"].(string); ok {
		context = v
	} else if v, ok := meta["context_id"].(string); ok {
		context = v
	}
	if _, err := ocValidateMetaString(context, "context", path, false); err != nil {
		return nil, err
	}
	image, _ := meta["image"].(string)
	if _, err := ocValidateMetaString(image, "image", path, false); err != nil {
		return nil, err
	}
	if _, err := ocValidateMetaString(meta["version"], "version", path, true); err != nil {
		return nil, err
	}
	runtimeVal, err := ocValidateMetaString(meta["runtime"], "runtime", path, false)
	if err != nil {
		return nil, err
	}
	if runtimeVal != "docker" && runtimeVal != "podman" {
		return nil, ocNewErr("invalid server metadata runtime: "+path, 2)
	}
	work, err := ocValidateMetaPath(meta["work"], "work", path, false)
	if err != nil {
		return nil, err
	}
	port, ok := ocJSONInt(meta["port"])
	if !ok || port < 1 || port > 65535 {
		return nil, ocNewErr("invalid server metadata port: "+path, 2)
	}
	pid, ok := ocJSONInt(meta["pid"])
	if !ok || pid < 0 {
		return nil, ocNewErr("invalid server metadata pid: "+path, 2)
	}
	container, _ := meta["container"].(string)
	if !ocContainerNameValid(container) {
		return nil, ocNewErr("invalid server metadata container name: "+path, 2)
	}
	urlVal, _ := meta["url"].(string)
	m := nativeMetaLoopbackRe.FindStringSubmatch(urlVal)
	if m == nil {
		return nil, ocNewErr("server metadata URL must be loopback-only and match port: "+path, 2)
	}
	urlPort, _ := strconv.Atoi(m[1])
	if urlPort != port {
		return nil, ocNewErr("server metadata URL must be loopback-only and match port: "+path, 2)
	}
	for _, k := range []string{"buffer_id", "buffer", "workspace_id", "workspace"} {
		if v, present := meta[k]; present {
			if _, ok := v.(string); !ok {
				return nil, ocNewErr("invalid server metadata field "+k+": "+path, 2)
			}
		}
	}
	bufferID := ""
	if v, ok := meta["buffer_id"].(string); ok {
		bufferID = v
	} else if v, ok := meta["buffer"].(string); ok {
		bufferID = v
	} else {
		bufferID = expectedBufferID
	}
	if bufferID == "" && expectedPresent {
		bufferID = expectedBufferID
	}
	if !ocBufferIDRe.MatchString(bufferID) {
		return nil, ocNewErr("invalid server metadata buffer id: "+path, 2)
	}
	workspaceID := ""
	if v, ok := meta["workspace_id"].(string); ok {
		workspaceID = v
	} else if v, ok := meta["workspace"].(string); ok {
		workspaceID = v
	} else {
		workspaceID = bufferID
	}
	if !ocBufferIDRe.MatchString(workspaceID) {
		return nil, ocNewErr("invalid server metadata workspace id: "+path, 2)
	}
	if expectedPresent && bufferID != expectedBufferID {
		return nil, ocNewErr("server metadata buffer_id \""+bufferID+
			"\" does not match buffer dir \""+expectedBufferID+"\": "+path, 2)
	}
	runtimeKind := runtimeVal
	runtimeKindPresent := false
	if v, present := meta["runtime_kind"]; present {
		runtimeKindPresent = true
		rk, ok := v.(string)
		if !ok || (rk != "docker" && rk != "podman") {
			return nil, ocNewErr("invalid server metadata runtime_kind: "+path, 2)
		}
		if rk != runtimeVal {
			return nil, ocNewErr("server metadata runtime_kind disagrees with runtime: "+path, 2)
		}
		runtimeKind = rk
	}
	var explicitPort *int
	explicitPresent := false
	if v, present := meta["explicit_port"]; present {
		explicitPresent = true
		if v != nil {
			n, ok := ocJSONInt(v)
			if !ok || n < 1 || n > 65535 {
				return nil, ocNewErr("invalid server metadata explicit_port: "+path, 2)
			}
			explicitPort = &n
		}
	}
	opencodeBin := ""
	binPresent := false
	entryPresent := false
	if v, present := meta["opencode_bin"]; present {
		binPresent = true
		s, err := ocValidateMetaString(v, "opencode_bin", path, true)
		if err != nil {
			return nil, err
		}
		opencodeBin = s
	}
	if v, present := meta["entrypoint"]; present {
		entryPresent = true
		s, err := ocValidateMetaString(v, "entrypoint", path, true)
		if err != nil {
			return nil, err
		}
		if binPresent && s != opencodeBin {
			return nil, ocNewErr("server metadata opencode_bin/entrypoint disagree: "+path, 2)
		}
		opencodeBin = s
	}
	worktree := ""
	worktreeDirPresent := false
	worktreePresent := false
	if v, present := meta["worktree_dir"]; present {
		worktreeDirPresent = true
		s, err := ocValidateMetaPath(v, "worktree_dir", path, true)
		if err != nil {
			return nil, err
		}
		worktree = s
	}
	if v, present := meta["worktree"]; present {
		worktreePresent = true
		wt, err := ocValidateMetaPath(v, "worktree", path, true)
		if err != nil {
			return nil, err
		}
		if worktree != "" && wt != "" && worktree != wt {
			return nil, ocNewErr("server metadata worktree/worktree_dir disagree: "+path, 2)
		}
		if worktree == "" {
			worktree = wt
		}
	}
	dataDirPresent := false
	if _, present := meta["data_dir"]; present {
		dataDirPresent = true
	}
	authPathPresent := false
	if _, present := meta["auth_path"]; present {
		authPathPresent = true
	}
	homePresent := false
	if _, present := meta["home"]; present {
		homePresent = true
	}
	dataDir, err := ocValidateMetaPath(meta["data_dir"], "data_dir", path, true)
	if err != nil {
		return nil, err
	}
	authPath, err := ocValidateMetaPath(meta["auth_path"], "auth_path", path, true)
	if err != nil {
		return nil, err
	}
	home, err := ocValidateMetaPath(meta["home"], "home", path, true)
	if err != nil {
		return nil, err
	}
	containerID := ""
	if v, present := meta["container_id"]; present && v != nil {
		s, ok := v.(string)
		if !ok || !nativeMetaContainerRe.MatchString(s) {
			return nil, ocNewErr("invalid server metadata container_id: "+path, 2)
		}
		containerID = s
	}
	mounts := []containerMount{}
	mountsPresent := false
	if v, present := meta["mounts"]; present {
		mountsPresent = true
		if v != nil {
			arr, ok := v.([]any)
			if !ok {
				return nil, ocNewErr("invalid server metadata mounts: "+path, 2)
			}
			seen := map[string]bool{}
			for _, item := range arr {
				obj, ok := item.(map[string]any)
				if !ok || obj == nil {
					return nil, ocNewErr("invalid/unsafe server metadata mount entry: "+path, 2)
				}
				rawPath, ok := obj["path"].(string)
				if !ok || rawPath == "" || !strings.HasPrefix(rawPath, "/") || rawPath == "/" ||
					ocUnsafePathRe.MatchString(rawPath) || hasDotDot(rawPath) {
					return nil, ocNewErr("invalid/unsafe server metadata mount entry: "+path, 2)
				}
				roVal := 0
				if rv, present := obj["ro"]; present && rv != nil {
					switch x := rv.(type) {
					case bool:
						if x {
							roVal = 1
						}
					case json.Number:
						if x.String() == "1" {
							roVal = 1
						} else if x.String() != "0" {
							return nil, ocNewErr("invalid server metadata mount ro: "+path, 2)
						}
					default:
						return nil, ocNewErr("invalid server metadata mount ro: "+path, 2)
					}
				}
				if seen[rawPath] {
					return nil, ocNewErr("duplicate server metadata mount path: "+path, 2)
				}
				seen[rawPath] = true
				mounts = append(mounts, containerMount{Path: rawPath, Ro: roVal})
			}
		}
	}
	sort.Slice(mounts, func(i, j int) bool { return mounts[i].Path < mounts[j].Path })
	canonical := ocMountsCanon(mounts)
	if v, present := meta["selected_mounts"]; present {
		arr, ok := v.([]any)
		if !ok {
			return nil, ocNewErr("invalid server metadata selected_mounts: "+path, 2)
		}
		selected := make([]string, 0, len(arr))
		for _, item := range arr {
			s, ok := item.(string)
			if !ok || s == "" {
				return nil, ocNewErr("invalid server metadata selected_mounts entry: "+path, 2)
			}
			selected = append(selected, s)
		}
		sort.Strings(selected)
		paths := make([]string, 0, len(mounts))
		for _, mnt := range mounts {
			paths = append(paths, mnt.Path)
		}
		sort.Strings(paths)
		if ocJSONString(selected) != ocJSONString(paths) {
			return nil, ocNewErr("server metadata selected_mounts disagrees with mounts: "+path, 2)
		}
	}
	if v, present := meta["mounts_canonical"]; present {
		s, ok := v.(string)
		if !ok || s != canonical {
			return nil, ocNewErr("server metadata mounts_canonical mismatch: "+path, 2)
		}
	}
	if v, present := meta["mounts_hash"]; present {
		s, ok := v.(string)
		if !ok || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(s) || s != ocSha256(canonical) {
			return nil, ocNewErr("server metadata mounts_hash mismatch: "+path, 2)
		}
	}
	return &ocBufferMeta{
		url: urlVal, port: port, pid: pid, container: container, containerID: containerID,
		runtime: runtimeVal, runtimeKind: runtimeKind, runtimeKindPresent: runtimeKindPresent,
		work: work, context: context, image: image, version: func() string {
			v, _ := meta["version"].(string)
			return v
		}(),
		bufferID: bufferID, workspaceID: workspaceID,
		worktree: worktree, worktreePresent: worktreePresent || worktreeDirPresent,
		dataDir: dataDir, dataDirPresent: dataDirPresent,
		authPath: authPath, authPathPresent: authPathPresent,
		home: home, homePresent: homePresent,
		opencodeBin: opencodeBin, opencodeBinPresent: binPresent || entryPresent,
		explicitPort: explicitPort, explicitPortPresent: explicitPresent,
		mounts: mounts, mountsPresent: mountsPresent,
		mountsCanonical: canonical, mountsHash: ocSha256(canonical),
	}, nil
}

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func ocWriteBufferMeta(metadataDir string, meta *ocBufferMeta) error {
	path := filepath.Join(metadataDir, "server.json")
	mounts := make([]containerMount, 0, len(meta.mounts))
	for _, m := range meta.mounts {
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		mounts = append(mounts, containerMount{Path: m.Path, Ro: ro})
	}
	sort.Slice(mounts, func(i, j int) bool { return mounts[i].Path < mounts[j].Path })
	canonical := ocMountsCanon(mounts)
	opencodeBin := meta.opencodeBin
	explicitPort := meta.explicitPort
	runtimeKind := meta.runtimeKind
	if runtimeKind == "" {
		runtimeKind = meta.runtime
	}
	selected := make([]string, 0, len(mounts))
	for _, m := range mounts {
		selected = append(selected, m.Path)
	}
	doc := nativeBufferMetaDoc{
		Schema:          "trich-opencode-buffer/v1",
		URL:             meta.url,
		Port:            meta.port,
		Pid:             meta.pid,
		Container:       meta.container,
		ContainerID:     meta.containerID,
		Runtime:         meta.runtime,
		RuntimeKind:     runtimeKind,
		Context:         meta.context,
		ContextID:       meta.context,
		Work:            meta.work,
		Worktree:        meta.worktree,
		WorktreeDir:     meta.worktree,
		DataDir:         meta.dataDir,
		AuthPath:        meta.authPath,
		Home:            meta.home,
		BufferID:        meta.bufferID,
		Buffer:          meta.bufferID,
		WorkspaceID:     meta.workspaceID,
		Workspace:       meta.workspaceID,
		Image:           meta.image,
		OpencodeBin:     opencodeBin,
		Entrypoint:      opencodeBin,
		ExplicitPort:    explicitPort,
		Version:         meta.version,
		Mounts:          mounts,
		SelectedMounts:  selected,
		MountsCanonical: canonical,
		MountsHash:      ocSha256(canonical),
	}
	return ocWritePrivateFile(path, ocJSONPretty(doc)+"\n", "server metadata")
}

// ---- fs helpers from Node ----

func ocFileInRootExists(root, p string) bool {
	_, err := os.Stat(filepath.Join(root, p))
	return err == nil
}

var _ = fs.ValidPath
