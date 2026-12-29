package launcher

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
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

	logic "trich"
)

type probeResult struct {
	ok       bool
	state    string
	why      string
	response map[string]any
}

func errnoCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, syscall.ENOENT) {
		return "ENOENT"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "ECONNREFUSED"
	}
	if errors.Is(err, syscall.ECONNRESET) {
		return "ECONNRESET"
	}
	if errors.Is(err, syscall.EPIPE) {
		return "EPIPE"
	}
	if errors.Is(err, syscall.ENOTCONN) {
		return "ENOTCONN"
	}
	if errors.Is(err, syscall.ECONNABORTED) {
		return "ECONNABORTED"
	}
	if errors.Is(err, syscall.EACCES) {
		return "EACCES"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "ETIMEDOUT"
	}
	return err.Error()
}

func probeService(socket string, timeoutMs int) *probeResult {
	if timeoutMs <= 0 {
		timeoutMs = HealthProbeMs
	}
	timeout := time.Duration(timeoutMs) * time.Millisecond
	deadline := time.Now().Add(timeout)
	conn, err := net.DialTimeout("unix", socket, timeout)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return &probeResult{state: "down", why: "connect timed out"}
		}
		return &probeResult{state: "down", why: errnoCode(err)}
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write([]byte(HealthHello)); err != nil {
		return &probeResult{state: "unresponsive", why: "cannot send health probe: " + err.Error()}
	}
	reader := bufio.NewReader(conn)
	var buf strings.Builder
	for {
		line, rerr := reader.ReadString('\n')
		if len(line) > 0 {
			buf.WriteString(line)
		}
		if strings.HasSuffix(line, "\n") || rerr != nil {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				var parsed any
				if perr := json.Unmarshal([]byte(trimmed), &parsed); perr != nil {
					return &probeResult{state: "unresponsive", why: "health probe got non-JSON response"}
				}
				if obj, ok := parsed.(map[string]any); ok {
					return &probeResult{ok: true, state: "healthy", response: obj}
				}
				return &probeResult{state: "unresponsive", why: "health probe got non-object JSON response"}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				if strings.TrimSpace(buf.String()) != "" {
					trimmed := strings.TrimSpace(buf.String())
					var parsed any
					if perr := json.Unmarshal([]byte(trimmed), &parsed); perr == nil {
						if obj, ok := parsed.(map[string]any); ok {
							return &probeResult{ok: true, state: "healthy", response: obj}
						}
					}
				}
				return &probeResult{state: "down", why: "connection closed before health response"}
			}
			var ne net.Error
			if errors.As(rerr, &ne) && ne.Timeout() {
				return &probeResult{state: "unresponsive", why: fmt.Sprintf("no protocol hello response within %dms", timeoutMs)}
			}
			why := errnoCode(rerr)
			if why == "ECONNRESET" || why == "ECONNREFUSED" || why == "EPIPE" || why == "ENOENT" || why == "ENOTCONN" || why == "ECONNABORTED" {
				return &probeResult{state: "down", why: why}
			}
			return &probeResult{state: "unresponsive", why: "connection error during health probe: " + why}
		}
	}
}

func probeIsLive(probe *probeResult) bool {
	return probe != nil && (probe.state == "healthy" || probe.state == "unresponsive")
}

func prepareRuntime(runtimePath string) error {
	fi, err := lstatOrNil(runtimePath)
	if err != nil {
		return cliErr("cannot inspect runtime path: "+err.Error(), 1)
	}
	if fi != nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return cliErr("runtime path is not a directory: "+runtimePath, 1)
		}
		if !sameUID(fi) {
			return cliErr("runtime dir is not owned by current user: "+runtimePath, 1)
		}
		if err := os.Chmod(runtimePath, 0o700); err != nil {
			return cliErr("cannot create runtime dir: "+errText(err), 1)
		}
		return nil
	}
	if err := os.MkdirAll(runtimePath, 0o700); err != nil {
		return cliErr("cannot create runtime dir: "+errText(err), 1)
	}
	if err := os.Chmod(runtimePath, 0o700); err != nil {
		return cliErr("cannot create runtime dir: "+errText(err), 1)
	}
	fi, err = os.Lstat(runtimePath)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return cliErr("runtime path is not a directory: "+runtimePath, 1)
	}
	if !sameUID(fi) {
		return cliErr("runtime dir is not owned by current user: "+runtimePath, 1)
	}
	return nil
}

func inspectRuntime(runtimePath string) (os.FileInfo, error) {
	fi, err := lstatOrNil(runtimePath)
	if err != nil {
		return nil, cliErr("cannot inspect runtime path: "+errText(err), 1)
	}
	if fi == nil {
		return nil, nil
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return nil, cliErr("runtime path is not a directory: "+runtimePath, 1)
	}
	return fi, nil
}

type procInfo struct {
	state      byte
	startTicks int64
	valid      bool
}

func procStatInfo(pid int) *procInfo {
	if pid <= 1 {
		return nil
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return nil
	}
	text := string(data)
	close := strings.LastIndex(text, ")")
	if close < 0 {
		return nil
	}
	fields := strings.Fields(strings.TrimSpace(text[close+1:]))
	if len(fields) <= 19 {
		return nil
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return nil
	}
	return &procInfo{state: fields[0][0], startTicks: ticks, valid: true}
}

func procAlive(pid int) bool {
	if pid <= 1 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err != nil {
		if errors.Is(err, syscall.EPERM) {
			// alive
		} else {
			return false
		}
	}
	info := procStatInfo(pid)
	if info != nil && (info.state == 'Z' || info.state == 'X') {
		return false
	}
	return true
}

func procCmdline(pid int) []string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil || len(data) == 0 {
		return nil
	}
	parts := strings.Split(string(data), "\x00")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func findArgValue(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func readPidMaybe(path string) (int, bool) {
	fi, err := lstatOrNil(path)
	if err != nil || fi == nil {
		return 0, false
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || !sameUID(fi) {
		return 0, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	text := strings.TrimSpace(string(data))
	if !regexp.MustCompile(`^[0-9]+$`).MatchString(text) {
		return 0, false
	}
	pid, err := strconv.Atoi(text)
	if err != nil || pid <= 1 {
		return 0, false
	}
	return pid, true
}

type verifyResult struct {
	ok         bool
	why        string
	args       []string
	startTicks int64
	hasStart   bool
}

func verifyServicePid(pid int, cfg *launcherConfig) verifyResult {
	if !procAlive(pid) {
		return verifyResult{why: "process is not running"}
	}
	startBefore := procStatInfo(pid)
	args := procCmdline(pid)
	if len(args) == 0 {
		return verifyResult{why: "process has no readable cmdline"}
	}
	exe := filepath.Base(args[0])
	if exe != "trich-service" {
		return verifyResult{why: "process is not trich-service (" + exe + ")"}
	}
	transport, _ := findArgValue(args, "--service")
	if transport == "" {
		transport, _ = findArgValue(args, "--protocol")
	}
	if transport != "socket" {
		return verifyResult{why: "process is not a socket context service"}
	}
	rt, hasRt := findArgValue(args, "--runtime-dir")
	sock, hasSock := findArgValue(args, "--socket")
	matchRt := hasRt && absClean(rt) == absClean(cfg.runtime)
	matchSock := hasSock && absClean(sock) == absClean(cfg.socket)
	if !matchRt && !matchSock {
		return verifyResult{why: "process runtime does not match " + cfg.runtime}
	}
	startAfter := procStatInfo(pid)
	var beforeTicks, afterTicks int64
	hasBefore, hasAfter := false, false
	if startBefore != nil {
		beforeTicks, hasBefore = startBefore.startTicks, true
	}
	if startAfter != nil {
		afterTicks, hasAfter = startAfter.startTicks, true
	}
	if hasBefore != hasAfter || beforeTicks != afterTicks {
		return verifyResult{why: "process changed during identity verification"}
	}
	vr := verifyResult{ok: true, args: args}
	if hasBefore {
		vr.startTicks = beforeTicks
		vr.hasStart = true
	}
	return vr
}

func fileMtimeNs(path string) (int64, bool) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return 0, false
	}
	return fi.ModTime().UnixNano(), true
}

func ownedRegularMtimeNs(path string) (int64, bool) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || !sameUID(fi) {
		return 0, false
	}
	return fi.ModTime().UnixNano(), true
}

func procStartTimeNs(pid int) (int64, bool) {
	info := procStatInfo(pid)
	if info == nil {
		return 0, false
	}
	ticksNs := info.startTicks * 10000000
	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(strings.TrimSpace(string(data)))
		if len(fields) > 0 {
			re := regexp.MustCompile(`^([0-9]+)(?:\.([0-9]+))?$`)
			if m := re.FindStringSubmatch(fields[0]); m != nil {
				frac := m[2]
				if len(frac) > 9 {
					frac = frac[:9]
				} else {
					frac += strings.Repeat("0", 9-len(frac))
				}
				sec, _ := strconv.ParseInt(m[1], 10, 64)
				fracNs, _ := strconv.ParseInt(frac, 10, 64)
				uptimeNs := sec*1000000000 + fracNs
				nowNs := time.Now().UnixNano() / 1000000 * 1000000
				startNs := nowNs - (uptimeNs - ticksNs)
				if startNs > 0 {
					return startNs, true
				}
			}
		}
	}
	if data, err := os.ReadFile("/proc/stat"); err == nil {
		re := regexp.MustCompile(`(?m)^btime\s+([0-9]+)$`)
		if m := re.FindStringSubmatch(string(data)); m != nil {
			btime, _ := strconv.ParseInt(m[1], 10, 64)
			return btime*1000000000 + ticksNs, true
		}
	}
	return 0, false
}

type staleness struct {
	stale         bool
	why           string
	binaryPath    string
	startedSource string
	binaryMtime   int64
	hasBinMtime   bool
	startedMtime  int64
	hasStarted    bool
}

func serviceStaleness(cfg *launcherConfig, pid int) staleness {
	binMtime, hasBin := fileMtimeNs(cfg.serviceBin)
	wrapMtime, hasWrap := fileMtimeNs(cfg.serviceWrapper)
	binaryPath := cfg.serviceBin
	binaryMtime := binMtime
	hasBinaryMtime := hasBin
	if hasBin && hasWrap && wrapMtime > binMtime {
		binaryPath = cfg.serviceWrapper
		binaryMtime = wrapMtime
		hasBinaryMtime = true
	}
	startedMtime, hasStarted := procStartTimeNs(pid)
	startedSource := fmt.Sprintf("/proc/%d/stat", pid)
	if !hasStarted {
		startedSource = ""
		for _, item := range []struct{ path, label string }{
			{cfg.pidFile, "service.pid"}, {cfg.argvFile, "service.argv"},
		} {
			if ns, ok := ownedRegularMtimeNs(item.path); ok {
				startedMtime = ns
				hasStarted = true
				startedSource = item.label
				break
			}
		}
	}
	out := staleness{
		binaryPath: binaryPath, startedSource: startedSource,
		binaryMtime: binaryMtime, hasBinMtime: hasBinaryMtime,
		startedMtime: startedMtime, hasStarted: hasStarted,
	}
	if !hasBin {
		out.why = "service binary missing: " + cfg.serviceBin
		return out
	}
	if !hasStarted {
		out.why = "service start record unavailable"
		return out
	}
	if binaryMtime > startedMtime {
		out.stale = true
		out.why = binaryPath + " mtime newer than " + startedSource + " start record"
		return out
	}
	out.why = binaryPath + " mtime not newer than " + startedSource + " start record"
	return out
}

func nullableMs(v int64, ok bool) string {
	if !ok {
		return "null"
	}
	return strconv.FormatInt(v/1000000, 10)
}

func staleLogFields(s staleness) string {
	return "reason=" + jsonString(s.why) +
		" binary=" + s.binaryPath +
		" binary_mtime=" + nullableMs(s.binaryMtime, s.hasBinMtime) +
		" started_mtime=" + nullableMs(s.startedMtime, s.hasStarted)
}

func tokenAttachIssue(cfg *launcherConfig) string {
	fi, err := os.Lstat(cfg.tokenFile)
	if err != nil {
		if os.IsNotExist(err) {
			return "live service socket exists but token file is missing: " + cfg.tokenFile
		}
		return "token file is not a regular file: " + cfg.tokenFile
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "token file is not a regular file: " + cfg.tokenFile
	}
	if !sameUID(fi) {
		return "token file is not owned by current user: " + cfg.tokenFile
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return "token file permissions must not allow group/other access: " + cfg.tokenFile
	}
	return ""
}

func checkTokenForAttach(cfg *launcherConfig) error {
	if why := tokenAttachIssue(cfg); why != "" {
		return cliErr(why, 1)
	}
	return nil
}

type pendingArtifact struct {
	path  string
	kind  string
	label string
	dev   uint64
	ino   uint64
	hasID bool
}

func statDevIno(fi os.FileInfo) (uint64, uint64, bool) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev), uint64(st.Ino), true
	}
	return 0, 0, false
}

func cleanupStaleArtifacts(cfg *launcherConfig, socketFi os.FileInfo, haveSock bool) ([]string, error) {
	pending := []pendingArtifact{}
	if !haveSock {
		fi, err := lstatOrNil(cfg.socket)
		if err != nil {
			return nil, cliErr("cannot inspect context socket: "+errText(err), 1)
		}
		socketFi = fi
		haveSock = fi != nil
	}
	if haveSock {
		if socketFi.Mode()&os.ModeSymlink != 0 || socketFi.Mode()&os.ModeSocket == 0 {
			return nil, cliErr("refusing to remove non-socket path at context socket: "+cfg.socket, 1)
		}
		if !sameUID(socketFi) {
			return nil, cliErr("refusing to remove context socket not owned by current user: "+cfg.socket, 1)
		}
		probe := probeService(cfg.socket, HealthProbeMs)
		if probe.state == "healthy" {
			return nil, cliErr("context socket is live; refusing stale cleanup: "+cfg.socket, 1)
		}
		if probe.state == "unresponsive" {
			return nil, cliErr("context socket is live but unresponsive/wedged; refusing stale cleanup: "+cfg.socket+
				"; run trich stop --runtime "+shellQuote(cfg.runtime)+" or trich restart --runtime "+shellQuote(cfg.runtime), 1)
		}
		dev, ino, has := statDevIno(socketFi)
		pending = append(pending, pendingArtifact{path: cfg.socket, kind: "socket", dev: dev, ino: ino, hasID: has})
	}
	items := []struct{ path, kind, label string }{
		{cfg.tokenFile, "token", "token"},
		{cfg.hostTokenFile, "host-token", "host token"},
		{cfg.pidFile, "pid", "service pid"},
		{cfg.argvFile, "argv", "service argv"},
		{cfg.mountsExtra, "mounts", "managed mounts config"},
		{cfg.profileConfig, "profile-config", "managed profile config"},
	}
	for _, item := range items {
		fi, err := lstatOrNil(item.path)
		if err != nil {
			return nil, cliErr("cannot inspect "+item.label+": "+errText(err), 1)
		}
		if fi == nil {
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return nil, cliErr("refusing to remove non-regular "+item.label+" path: "+item.path, 1)
		}
		if !sameUID(fi) {
			return nil, cliErr("refusing to remove "+item.label+" not owned by current user: "+item.path, 1)
		}
		dev, ino, has := statDevIno(fi)
		pending = append(pending, pendingArtifact{path: item.path, kind: item.kind, dev: dev, ino: ino, hasID: has})
	}
	cleaned := []string{}
	for _, item := range pending {
		fi, err := lstatOrNil(item.path)
		if err != nil {
			return nil, cliErr("cannot inspect "+item.path+": "+errText(err), 1)
		}
		if fi == nil {
			continue
		}
		if item.hasID {
			dev, ino, has := statDevIno(fi)
			if has && (dev != item.dev || ino != item.ino) {
				return nil, cliErr("path changed during stale cleanup; refusing to remove: "+item.path, 1)
			}
		}
		if item.kind == "socket" {
			probe := probeService(cfg.socket, HealthProbeMs)
			if probe.state == "healthy" {
				return nil, cliErr("context socket became live; refusing to remove: "+cfg.socket, 1)
			}
			if probe.state == "unresponsive" {
				return nil, cliErr("context socket became live but unresponsive/wedged; refusing to remove: "+cfg.socket+
					"; stop or restart it with: trich stop --runtime "+shellQuote(cfg.runtime)+" / trich restart --runtime "+shellQuote(cfg.runtime), 1)
			}
		}
		if err := os.Remove(item.path); err != nil {
			return nil, cliErr("cannot remove "+item.path+": "+errText(err), 1)
		}
		cleaned = append(cleaned, item.kind)
	}
	return cleaned, nil
}

func serviceArgs(cfg *launcherConfig) []string {
	args := []string{
		"--service", "socket",
		"--runtime-dir", cfg.runtime,
		"--role", "command",
		"--context-id", cfg.service.contextId,
		"--restore-file", cfg.restoreFile,
	}
	if cfg.noRestore {
		args = append(args, "--no-restore")
	}
	if cfg.service.fixture != nil {
		args = append(args, "--opencode-fixture", *cfg.service.fixture)
	}
	if cfg.service.opencodeUrl != nil {
		args = append(args, "--opencode-url", *cfg.service.opencodeUrl)
	}
	if cfg.service.opencodeTokenEnv != nil {
		args = append(args, "--opencode-token-env", *cfg.service.opencodeTokenEnv)
	}
	if cfg.service.opencodeSupervisor != nil {
		args = append(args, "--opencode-supervisor", *cfg.service.opencodeSupervisor)
	} else if sp := defaultSupervisorForPass(cfg); sp != "" {
		args = append(args, "--opencode-supervisor", sp)
	}
	if cfg.service.opencodeRuntimeKind != nil {
		args = append(args, "--opencode-runtime-kind", *cfg.service.opencodeRuntimeKind)
	}
	if cfg.service.opencodeImage != nil {
		args = append(args, "--opencode-image", *cfg.service.opencodeImage)
	}
	if cfg.service.opencodeMountsExtra != nil {
		args = append(args, "--opencode-mounts-extra", *cfg.service.opencodeMountsExtra)
	}
	if cfg.service.opencodeContainerTimeout != nil {
		args = append(args, "--opencode-container-timeout-ms", strconv.Itoa(*cfg.service.opencodeContainerTimeout))
	}
	if cfg.service.opencodeMountsFixture != nil {
		args = append(args, "--opencode-mounts-fixture", *cfg.service.opencodeMountsFixture)
	}
	if cfg.service.fileWatchIntervalMs != nil {
		args = append(args, "--file-watch-interval", strconv.Itoa(*cfg.service.fileWatchIntervalMs))
	}
	if cfg.service.procRoot != nil {
		args = append(args, "--proc-root", *cfg.service.procRoot)
	}
	if cfg.service.procTickMs != nil {
		args = append(args, "--proc-tick-ms", strconv.Itoa(*cfg.service.procTickMs))
	}
	if cfg.profileText != nil {
		args = append(args, "--profile-config", cfg.profileConfig)
	}
	return args
}

func writeOwnedFile(path, content string) error {
	fi, err := lstatOrNil(path)
	if err != nil {
		return cliErr("cannot inspect launcher metadata path: "+errText(err), 1)
	}
	if fi != nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return cliErr("refusing non-regular launcher metadata path: "+path, 1)
		}
		if !sameUID(fi) {
			return cliErr("launcher metadata is not owned by current user: "+path, 1)
		}
		if err := os.Remove(path); err != nil {
			return cliErr("cannot prepare launcher metadata path: "+errText(err), 1)
		}
	}
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return cliErr("cannot create launcher metadata path: "+errText(err), 1)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		return cliErr("cannot write launcher metadata path: "+errText(err), 1)
	}
	if err := f.Chmod(0o600); err != nil {
		return cliErr("cannot fchmod launcher metadata path: "+errText(err), 1)
	}
	return nil
}

func logTail(path string, offset int64) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if offset > 0 && offset < int64(len(data)) {
		data = data[offset:]
	} else if offset >= int64(len(data)) {
		data = nil
	}
	lines := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	out := strings.Join(lines, " | ")
	if len(out) > 600 {
		out = out[:600]
	}
	return out
}

type serviceStart struct {
	started bool
	pid     int
}

func stderrLine(w io.Writer) func(string) {
	return func(line string) {
		fmt.Fprintf(w, "trich: %s\n", line)
	}
}

func startService(cfg *launcherConfig, state *launcherState, write func(string)) (*serviceStart, error) {
	if cfg.profileText != nil {
		if err := writeProfileConfigFile(cfg, state); err != nil {
			return nil, err
		}
	}
	args := serviceArgs(cfg)
	logFi, err := lstatOrNil(cfg.logFile)
	if err != nil {
		return nil, cliErr("cannot inspect service log: "+errText(err), 1)
	}
	if logFi != nil {
		if logFi.Mode()&os.ModeSymlink != 0 || !logFi.Mode().IsRegular() {
			return nil, cliErr("refusing non-regular service log path: "+cfg.logFile, 1)
		}
		if !sameUID(logFi) {
			return nil, cliErr("service log is not owned by current user: "+cfg.logFile, 1)
		}
	}
	argvFi, err := lstatOrNil(cfg.argvFile)
	if err != nil {
		return nil, cliErr("cannot inspect service argv: "+errText(err), 1)
	}
	if argvFi != nil {
		if argvFi.Mode()&os.ModeSymlink != 0 || !argvFi.Mode().IsRegular() {
			return nil, cliErr("refusing non-regular service argv path: "+cfg.argvFile, 1)
		}
		if !sameUID(argvFi) {
			return nil, cliErr("service argv is not owned by current user: "+cfg.argvFile, 1)
		}
	}
	var logOffset int64
	if logFi != nil {
		logOffset = logFi.Size()
	}
	logFd, err := syscall.Open(cfg.logFile, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_APPEND|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, cliErr("cannot open service log: "+errText(err), 1)
	}
	logFile := os.NewFile(uintptr(logFd), cfg.logFile)
	_ = logFile.Chmod(0o600)
	if cfg.mountsManaged {
		if err := writeOwnedFile(cfg.mountsExtra, *cfg.mountsText); err != nil {
			logFile.Close()
			removeManagedMountsFile(cfg, state.stderr)
			return nil, err
		}
	}
	cmd := exec.Command(cfg.serviceWrapper, args...)
	cmd.Dir = cfg.launchDir
	cmd.Env = envSlice(cfg.env)
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		if cfg.mountsManaged {
			removeManagedMountsFile(cfg, state.stderr)
		}
		return nil, cliErr("failed to start service: "+err.Error(), 1)
	}
	logFile.Close()
	childPid := cmd.Process.Pid
	exitCh := make(chan error, 1)
	go func() { exitCh <- cmd.Wait() }()
	deadline := time.Now().Add(10 * time.Second)
	ready := false
	pollMs := 5
	var earlyExit error
	hasEarlyExit := false
	for time.Now().Before(deadline) {
		select {
		case e := <-exitCh:
			earlyExit = e
			hasEarlyExit = true
		default:
		}
		if hasEarlyExit {
			break
		}
		data, rerr := os.ReadFile(cfg.logFile)
		if rerr == nil {
			if logOffset > 0 && logOffset < int64(len(data)) {
				data = data[logOffset:]
			} else if logOffset >= int64(len(data)) {
				data = nil
			}
			if strings.Contains(string(data), "trich-slice: info socket=") {
				sockFi, serr := lstatOrNil(cfg.socket)
				if serr == nil && sockFi != nil && sockFi.Mode()&os.ModeSocket != 0 {
					probe := probeService(cfg.socket, HealthProbeMs)
					if probe.state == "healthy" {
						ready = true
						break
					}
				}
			}
		}
		time.Sleep(time.Duration(pollMs) * time.Millisecond)
		if pollMs < 25 {
			pollMs += 5
		}
	}
	if !ready {
		tail := logTail(cfg.logFile, logOffset)
		if cfg.mountsManaged {
			removeManagedMountsFile(cfg, state.stderr)
		}
		if hasEarlyExit {
			if earlyExit != nil {
				var ee *exec.ExitError
				if errors.As(earlyExit, &ee) {
					code := ee.ExitCode()
					sig := "-"
					if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
						code = -1
						sig = signalName(ws.Signal())
					}
					msg := fmt.Sprintf("service exited before ready (code=%d, signal=%s)", code, sig)
					if tail != "" {
						msg += ": " + tail
					}
					if strings.Contains(strings.ToLower(tail), "restore") {
						msg += "; recovery: fix or move the restore file, or start fresh with trich --no-restore (the restore file is not loaded or modified)"
					}
					return nil, cliErr(msg, 1)
				}
				return nil, cliErr("failed to start service: "+earlyExit.Error(), 1)
			}
			return nil, cliErr("service exited before ready (code=0, signal=-)"+tailSuffix(tail), 1)
		}
		_ = syscall.Kill(childPid, syscall.SIGTERM)
		msg := "timed out waiting for service socket " + cfg.socket
		if tail != "" {
			msg += ": " + tail
		}
		return nil, cliErr(msg, 1)
	}
	pid, ok := readPidMaybe(cfg.pidFile)
	if !ok {
		return nil, cliErr("service started but service pid file is missing/invalid: "+cfg.pidFile, 1)
	}
	if pid != childPid {
		return nil, cliErr(fmt.Sprintf("service pid file says %d but launcher started pid %d", pid, childPid), 1)
	}
	argvJSON := make([]string, 0, 1+len(args))
	argvJSON = append(argvJSON, cfg.serviceWrapper)
	argvJSON = append(argvJSON, recordArgv(args)...)
	encoded, _ := json.Marshal(argvJSON)
	if err := writeOwnedFile(cfg.argvFile, string(encoded)+"\n"); err != nil {
		return nil, err
	}
	return &serviceStart{started: true, pid: childPid}, nil
}

func tailSuffix(tail string) string {
	if tail == "" {
		return ""
	}
	return ": " + tail
}

func signalName(sig syscall.Signal) string {
	switch sig {
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGSEGV:
		return "SIGSEGV"
	case syscall.SIGABRT:
		return "SIGABRT"
	case syscall.SIGPIPE:
		return "SIGPIPE"
	case syscall.SIGALRM:
		return "SIGALRM"
	case syscall.SIGUSR1:
		return "SIGUSR1"
	case syscall.SIGUSR2:
		return "SIGUSR2"
	}
	return fmt.Sprintf("SIG%d", int(sig))
}

func readArgvInfo(cfg *launcherConfig, pid int) ([]string, string) {
	fi, err := lstatOrNil(cfg.argvFile)
	if err == nil && fi != nil && fi.Mode()&os.ModeSymlink == 0 && fi.Mode().IsRegular() && sameUID(fi) {
		if data, rerr := os.ReadFile(cfg.argvFile); rerr == nil {
			var parsed any
			if perr := json.Unmarshal(data, &parsed); perr == nil {
				if list, ok := parsed.([]any); ok {
					out := make([]string, 0, len(list))
					allStr := true
					for _, x := range list {
						s, ok := x.(string)
						if !ok {
							allStr = false
							break
						}
						out = append(out, s)
					}
					if allStr {
						return out, "service.argv"
					}
				}
			}
		}
	}
	if pid > 1 {
		if args := procCmdline(pid); args != nil {
			return args, fmt.Sprintf("proc:/proc/%d/cmdline", pid)
		}
	}
	return []string{}, ""
}

func readArgv(cfg *launcherConfig, pid int) []string {
	args, _ := readArgvInfo(cfg, pid)
	return args
}

func unresponsiveMessage(cfg *launcherConfig, pid int) string {
	rt := shellQuote(cfg.runtime)
	msg := "service socket is unresponsive/wedged: socket accepts connections" +
		" but gave no protocol hello response within " + strconv.Itoa(HealthProbeMs) + "ms"
	if pid > 0 {
		msg += fmt.Sprintf(" (service pid %d is alive)", pid)
	}
	msg += "; refusing to reuse or replace it. Run: trich stop --runtime " +
		rt + " then retry, or trich restart --runtime " + rt
	return msg
}

func checkLiveReuseCompatibility(cfg *launcherConfig, pid int) error {
	argv := readArgv(cfg, pid)
	rt := shellQuote(cfg.runtime)
	hint := "; match the running service options, use a separate --runtime DIR," +
		" or restart it: trich restart --runtime " + rt
	_ = argv
	type checkSpec struct {
		explicit   bool
		flag       string
		requested  string
		path       bool
		numeric    bool
		defaultVal string
		hasDefault bool
	}
	checks := []checkSpec{
		{cfg.serviceExpl.fixture, "--opencode-fixture", derefStr(cfg.service.fixture), true, false, "", false},
		{cfg.serviceExpl.opencodeUrl, "--opencode-url", derefStr(cfg.service.opencodeUrl), false, false, "", false},
		{cfg.serviceExpl.opencodeTokenEnv, "--opencode-token-env", derefStr(cfg.service.opencodeTokenEnv), false, false, "", false},
		{cfg.serviceExpl.opencodeSupervisor, "--opencode-supervisor", derefStr(cfg.service.opencodeSupervisor), false, false, "", false},
		{cfg.serviceExpl.opencodeRuntimeKind, "--opencode-runtime-kind", derefStr(cfg.service.opencodeRuntimeKind), false, false, "", false},
		{cfg.serviceExpl.opencodeImage, "--opencode-image", derefStr(cfg.service.opencodeImage), false, false, "", false},
		{cfg.serviceExpl.opencodeContainerTimeout, "--opencode-container-timeout-ms", intStrPtr(cfg.service.opencodeContainerTimeout), false, true, "", false},
		{cfg.serviceExpl.opencodeMountsFixture, "--opencode-mounts-fixture", derefStr(cfg.service.opencodeMountsFixture), true, false, "", false},
		{cfg.serviceExpl.restoreFile, "--restore-file", cfg.restoreFile, true, false, "", false},
		{cfg.serviceExpl.contextId, "--context-id", cfg.service.contextId, false, false, "", false},
		{cfg.serviceExpl.fileWatchIntervalMs, "--file-watch-interval", intStrPtr(cfg.service.fileWatchIntervalMs), false, true, "750", true},
		{cfg.serviceExpl.procRoot, "--proc-root", derefStr(cfg.service.procRoot), true, false, "/proc", true},
		{cfg.serviceExpl.procTickMs, "--proc-tick-ms", intStrPtr(cfg.service.procTickMs), false, true, "1000", true},
	}
	for _, check := range checks {
		if !check.explicit {
			continue
		}
		runningRaw, hasRunning := findArgValue(argv, check.flag)
		running := ""
		hasRunningVal := false
		if hasRunning {
			running = runningRaw
			hasRunningVal = true
		} else if check.hasDefault {
			running = check.defaultVal
			hasRunningVal = true
		}
		if !hasRunningVal {
			if check.flag == "--opencode-supervisor" {
				// Services started before default supervisor wiring have no
				// --opencode-supervisor in argv; compare an explicit request
				// against the resolved default helper rather than silently
				// reusing the wrong supervisor identity.
				def := defaultSupervisorCandidate(cfg)
				requested := check.requested
				if def != "" && absClean(requested) == absClean(def) {
					continue
				}
				showLive := "(default " + def + ")"
				if def == "" {
					showLive = "(default unavailable)"
				}
				return cliErr("service option mismatch for "+check.flag+": refusing to reuse"+
					" live service with requested "+check.flag+"="+requested+
					" (running service uses "+showLive+")"+hint, 2)
			}
			continue
		}
		sensitive := sensitiveOptionName(check.flag) != nil
		requested := check.requested
		if check.path {
			requested = absClean(requested)
		} else if check.numeric {
			if n, ok := parseIntStrict(requested); ok {
				requested = strconv.FormatInt(n, 10)
			}
		}
		liveVal := running
		if check.path {
			liveVal = absClean(running)
		} else if check.numeric && regexp.MustCompile(`^[0-9]+$`).MatchString(running) {
			if n, err := strconv.ParseInt(running, 10, 64); err == nil {
				liveVal = strconv.FormatInt(n, 10)
			}
		}
		mismatch := false
		if sensitive && isArgFingerprint(running) {
			mismatch = fingerprintArgValue(requested) != running
		} else {
			mismatch = requested != liveVal
		}
		if mismatch {
			showRequested := requested
			showLive := liveVal
			if sensitive {
				showRequested = RedactedValue
				showLive = RedactedValue
			} else if check.flag == "--opencode-url" {
				showRequested = redactUrl(requested)
				showLive = redactUrl(liveVal)
			}
			return cliErr("service option mismatch for "+check.flag+": refusing to reuse"+
				" live service with requested "+check.flag+"="+showRequested+
				" (running service uses "+check.flag+"="+showLive+")"+hint, 2)
		}
	}
	runningMounts, hasRunningMounts := findArgValue(argv, "--opencode-mounts-extra")
	mountsHint := "; restart the service: trich restart --runtime " + rt
	if cfg.mountsManaged {
		requested := absClean(derefStr(cfg.service.opencodeMountsExtra))
		if !hasRunningMounts || absClean(runningMounts) != requested {
			showLive := "(no --opencode-mounts-extra)"
			if hasRunningMounts {
				showLive = absClean(runningMounts)
			}
			return cliErr("service option mismatch for --opencode-mounts-extra: refusing to reuse"+
				" live service with requested --opencode-mounts-extra="+requested+
				" (running service uses "+showLive+
				"); profile "+MountsExtraOption+" config changed"+mountsHint, 2)
		}
		text, why := readManagedMountsText(requested)
		if why != "" {
			return cliErr("service option mismatch for --opencode-mounts-extra: refusing to reuse"+
				" live service because the managed profile mounts config file is "+
				why+" ("+requested+"); profile "+MountsExtraOption+
				" must match the running service"+mountsHint, 2)
		}
		if cfg.mountsText == nil || text != *cfg.mountsText {
			return cliErr("service option mismatch for --opencode-mounts-extra: refusing to reuse"+
				" live service because profile "+MountsExtraOption+
				" config differs from the running service config ("+requested+"); profile "+MountsExtraOption+
				" must match the running service"+mountsHint, 2)
		}
	} else if cfg.serviceExpl.opencodeMountsExtra {
		if hasRunningMounts {
			requested := absClean(derefStr(cfg.service.opencodeMountsExtra))
			liveVal := absClean(runningMounts)
			if requested != liveVal {
				return cliErr("service option mismatch for --opencode-mounts-extra: refusing to"+
					" reuse live service with requested --opencode-mounts-extra="+
					requested+" (running service uses --opencode-mounts-extra="+
					liveVal+")"+hint, 2)
			}
		}
	} else if hasRunningMounts && absClean(runningMounts) == absClean(cfg.mountsExtra) {
		return cliErr("service option mismatch for --opencode-mounts-extra: refusing to reuse"+
			" live service because it uses profile "+MountsExtraOption+
			" config at "+absClean(cfg.mountsExtra)+
			" but this launch has no profile mounts config; match the profile"+mountsHint, 2)
	}
	return nil
}

func intStrPtr(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func reuseHealthyService(cfg *launcherConfig, pid int, state *launcherState, stderr io.Writer) (*serviceStart, error) {
	if err := checkTokenForAttach(cfg); err != nil {
		return nil, err
	}
	if err := checkLiveReuseCompatibility(cfg, pid); err != nil {
		return nil, err
	}
	stale := serviceStaleness(cfg, pid)
	if !stale.stale {
		return &serviceStart{started: false, pid: pid}, nil
	}
	var v verifyResult
	if pid > 0 {
		v = verifyServicePid(pid, cfg)
	} else {
		v = verifyResult{why: "service pid file is missing/invalid"}
	}
	if !v.ok {
		pidText := "unknown"
		if pid > 0 {
			pidText = strconv.Itoa(pid)
		}
		return nil, cliErr("stale service: "+stale.why+"; refusing to reuse it"+
			" or replace unverified service pid "+pidText+" ("+v.why+");"+
			" run: trich stop --runtime "+shellQuote(cfg.runtime)+
			" or trich restart --runtime "+shellQuote(cfg.runtime), 1)
	}
	if err := servicePreflight(cfg); err != nil {
		return nil, err
	}
	stderrLine(stderr)(fmt.Sprintf("auto-upgrade stale service pid=%d %s; replacing with current binary", pid, staleLogFields(stale)))
	if err := autoSaveRestore(cfg, "abort", stderrLine(stderr), stderr, "upgrade"); err != nil {
		return nil, err
	}
	if _, err := stopVerifiedService(cfg, pid, stderrLine(stderr), v, state); err != nil {
		return nil, err
	}
	return startService(cfg, state, stderrLine(stderr))
}

func recoverWedgedService(cfg *launcherConfig, pid int, state *launcherState, stderr io.Writer) (*serviceStart, error) {
	if err := checkLiveReuseCompatibility(cfg, pid); err != nil {
		return nil, err
	}
	var v verifyResult
	if pid > 0 {
		v = verifyServicePid(pid, cfg)
	} else {
		v = verifyResult{why: "service pid file is missing/invalid"}
	}
	if !v.ok {
		return nil, cliErr(fmt.Sprintf("wedged service pid %d is unverified (%s); refusing to stop or replace it", pid, v.why), 1)
	}
	if err := servicePreflight(cfg); err != nil {
		return nil, err
	}
	stderrLine(stderr)(fmt.Sprintf("auto-recover wedged service pid=%d reason=\"socket accepts connections but health probe timed out\"; saving if possible, stopping, and replacing with fresh service", pid))
	if err := autoSaveRestore(cfg, "warn", stderrLine(stderr), stderr, "recovery"); err != nil {
		return nil, err
	}
	if _, err := stopVerifiedService(cfg, pid, stderrLine(stderr), v, state); err != nil {
		return nil, err
	}
	return startService(cfg, state, stderrLine(stderr))
}

func ensureService(cfg *launcherConfig, cachedProbe *probeResult, state *launcherState, stderr io.Writer) (*serviceStart, error) {
	sockFi, sockErr := lstatOrNil(cfg.socket)
	if sockErr != nil {
		return nil, cliErr("cannot inspect context socket: "+errText(sockErr), 1)
	}
	if sockFi != nil && (sockFi.Mode()&os.ModeSymlink != 0 || sockFi.Mode()&os.ModeSocket == 0) {
		return nil, cliErr("refusing non-socket path at context socket: "+cfg.socket, 1)
	}
	if sockFi != nil && sockFi.Mode()&os.ModeSocket != 0 {
		probe := cachedProbe
		if probe == nil {
			probe = probeService(cfg.socket, HealthProbeMs)
		}
		if probe.state == "healthy" {
			pid, ok := readPidMaybe(cfg.pidFile)
			if !ok {
				pid = 0
			}
			return reuseHealthyService(cfg, pid, state, stderr)
		}
		if probe.state == "unresponsive" {
			pidInfo, ok := readPidMaybe(cfg.pidFile)
			verified := ok && verifyServicePid(pidInfo, cfg).ok
			if !verified {
				return nil, cliErr(unresponsiveMessage(cfg, 0), 1)
			}
			return recoverWedgedService(cfg, pidInfo, state, stderr)
		}
	}
	if pidInfo, ok := readPidMaybe(cfg.pidFile); ok {
		if v := verifyServicePid(pidInfo, cfg); v.ok {
			for tries := 0; tries < 60; tries++ {
				st2, err2 := lstatOrNil(cfg.socket)
				if err2 == nil && st2 != nil && st2.Mode()&os.ModeSocket != 0 {
					probe := probeService(cfg.socket, HealthProbeMs)
					if probe.state == "healthy" {
						return reuseHealthyService(cfg, pidInfo, state, stderr)
					}
					if probe.state == "unresponsive" {
						return recoverWedgedService(cfg, pidInfo, state, stderr)
					}
				}
				time.Sleep(50 * time.Millisecond)
			}
			return nil, cliErr(fmt.Sprintf("service pid %d is alive but socket %s did not become healthy; refusing to replace it; run: trich stop --runtime %s or trich restart --runtime %s",
				pidInfo, cfg.socket, shellQuote(cfg.runtime), shellQuote(cfg.runtime)), 1)
		}
	}
	if _, err := cleanupStaleArtifacts(cfg, sockFi, sockFi != nil); err != nil {
		return nil, err
	}
	return startService(cfg, state, stderrLine(stderr))
}

func ensureWayland(env map[string]string) error {
	display := env["WAYLAND_DISPLAY"]
	xdg := env["XDG_RUNTIME_DIR"]
	if display == "" {
		return cliErr("WAYLAND_DISPLAY is not set; run from a Wayland session (status/stop work without a display)", 2)
	}
	var path string
	if strings.HasPrefix(display, "/") {
		path = display
	} else {
		if xdg == "" {
			return cliErr("XDG_RUNTIME_DIR is not set (needed to locate WAYLAND_DISPLAY="+display+")", 2)
		}
		path = filepath.Join(xdg, display)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return cliErr("Wayland socket not found: "+path+" (WAYLAND_DISPLAY="+display+")", 2)
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return cliErr("Wayland display path is not a socket: "+path, 2)
	}
	return nil
}

type waylandState struct {
	ok   bool
	path string
	why  string
}

func waylandCheck(env map[string]string) waylandState {
	display := env["WAYLAND_DISPLAY"]
	xdg := env["XDG_RUNTIME_DIR"]
	if display == "" {
		return waylandState{why: "WAYLAND_DISPLAY is not set"}
	}
	var path string
	if strings.HasPrefix(display, "/") {
		path = display
	} else {
		if xdg == "" {
			return waylandState{why: "XDG_RUNTIME_DIR is not set (needed to locate WAYLAND_DISPLAY=" + display + ")"}
		}
		path = filepath.Join(xdg, display)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return waylandState{why: "Wayland socket not found: " + path + " (WAYLAND_DISPLAY=" + display + ")"}
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return waylandState{why: "Wayland display path is not a socket: " + path}
	}
	return waylandState{ok: true, path: path}
}

// --- restore save / stop ---------------------------------------------------

type restoreSaveResult struct {
	ok       bool
	unusable bool
	why      string
	restore  string
	hasRes   bool
	bytes    int
	buffers  int
	views    int
}

func readRuntimeTokenFile(path, label string) (string, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", cliErr(label+" is missing: "+path, 1)
		}
		return "", cliErr(label+" is not a regular file: "+path, 1)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", cliErr(label+" is not a regular file: "+path, 1)
	}
	if !sameUID(fi) {
		return "", cliErr(label+" is not owned by current user: "+path, 1)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return "", cliErr(label+" permissions must not allow group/other access: "+path, 1)
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", cliErr("cannot read "+label+": "+errnoCode(err), 1)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return "", cliErr("cannot read "+label+": "+errnoCode(err), 1)
	}
	if fst.Mode()&os.ModeSymlink != 0 || !fst.Mode().IsRegular() || !sameUID(fst) || fst.Mode().Perm()&0o077 != 0 {
		return "", cliErr(label+" became unsafe while opening: "+path, 1)
	}
	if fst.Size() > 4096 {
		return "", cliErr(label+" is too large: "+path, 1)
	}
	buf := make([]byte, fst.Size())
	got, _ := io.ReadFull(f, buf)
	tok := strings.TrimSpace(string(buf[:got]))
	if tok == "" {
		return "", cliErr(label+" is empty: "+path, 1)
	}
	if strings.ContainsAny(tok, "\r\n\x00") {
		return "", cliErr(label+" contains an invalid token: "+path, 1)
	}
	return tok, nil
}

func tokenForRestoreSave(cfg *launcherConfig) (string, error) {
	return readRuntimeTokenFile(cfg.tokenFile, "token file")
}

// openTopOnService sends an authenticated command-role hello requesting the
// processes capability (using the runtime host-token in memory only) and then
// the top op before the window host attaches. Token values are never logged,
// printed, or placed on argv.
func openTopOnService(cfg *launcherConfig) error {
	token, err := readRuntimeTokenFile(cfg.tokenFile, "token file")
	if err != nil {
		return cliErr("--open top: "+err.Error(), 1)
	}
	hostToken, err := readRuntimeTokenFile(cfg.hostTokenFile, "host token file")
	if err != nil {
		return cliErr("--open top: "+err.Error(), 1)
	}
	safe := func(text string) string {
		if token != "" {
			text = strings.ReplaceAll(text, token, RedactedValue)
		}
		if hostToken != "" {
			text = strings.ReplaceAll(text, hostToken, RedactedValue)
		}
		return text
	}
	sockFi, serr := lstatOrNil(cfg.socket)
	if serr != nil || sockFi == nil || sockFi.Mode()&os.ModeSymlink != 0 ||
		sockFi.Mode()&os.ModeSocket == 0 || !sameUID(sockFi) {
		return cliErr("--open top: context socket is missing or unsafe: "+cfg.socket, 1)
	}
	timeoutMs := 5000
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	conn, err := net.DialTimeout("unix", cfg.socket, time.Duration(timeoutMs)*time.Millisecond)
	if err != nil {
		return cliErr("--open top: socket connect failed: "+safe(errnoCode(err)), 1)
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	reader := bufio.NewReader(conn)
	writeObj := func(obj map[string]any) error {
		raw, _ := json.Marshal(obj)
		_, werr := conn.Write(append(raw, '\n'))
		return werr
	}
	failFrom := func(obj map[string]any, what string) error {
		code := "error"
		if c, ok := obj["code"].(string); ok && c != "" {
			code = c
		}
		msg := "service rejected " + what
		if e, ok := obj["error"].(string); ok && e != "" {
			msg = e
		}
		return cliErr("--open top: "+safe(code+": "+msg), 1)
	}
	waitResponse := func(wantID string) (map[string]any, error) {
		for {
			line, rerr := reader.ReadString('\n')
			if len(line) > 0 {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					var value any
					if perr := json.Unmarshal([]byte(trimmed), &value); perr != nil {
						return nil, cliErr("--open top: non-JSON response from service", 1)
					}
					if obj, ok := value.(map[string]any); ok && obj["type"] == "response" &&
						obj["id"] == wantID {
						return obj, nil
					}
				}
			}
			if rerr != nil {
				if ne, ok := rerr.(net.Error); ok && ne.Timeout() {
					return nil, cliErr("--open top: timed out waiting for service response", 1)
				}
				return nil, cliErr("--open top: service closed connection: "+safe(errnoCode(rerr)), 1)
			}
		}
	}
	if err := writeObj(map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": "command", "token": token,
		"capabilities": []string{"processes"}, "host_token": hostToken,
	}); err != nil {
		return cliErr("--open top: cannot write to service socket: "+safe(err.Error()), 1)
	}
	hello, err := waitResponse("hello")
	if err != nil {
		return err
	}
	if okv, _ := hello["ok"].(bool); !okv {
		return failFrom(hello, "hello")
	}
	if access, ok := hello["processes_access"].(map[string]any); ok {
		if granted, _ := access["granted"].(bool); !granted {
			mode, _ := access["mode"].(string)
			if mode == "" {
				mode = "unknown"
			}
			return cliErr("--open top: service denied the processes capability (mode="+mode+")", 1)
		}
	}
	if err := writeObj(map[string]any{"v": 1, "id": "open-top", "op": "top"}); err != nil {
		return cliErr("--open top: cannot write top request: "+safe(err.Error()), 1)
	}
	top, err := waitResponse("open-top")
	if err != nil {
		return err
	}
	if okv, _ := top["ok"].(bool); !okv {
		return failFrom(top, "top")
	}
	return nil
}

func fallbackRestoreSave(cfg *launcherConfig, timeoutMs int) *restoreSaveResult {
	token, err := tokenForRestoreSave(cfg)
	if err != nil {
		return &restoreSaveResult{why: err.Error()}
	}
	sockFi, serr := lstatOrNil(cfg.socket)
	if serr != nil || sockFi == nil || sockFi.Mode()&os.ModeSymlink != 0 ||
		sockFi.Mode()&os.ModeSocket == 0 || !sameUID(sockFi) {
		return &restoreSaveResult{why: "context socket is missing or unsafe: " + cfg.socket}
	}
	safe := func(text string) string {
		if token != "" {
			text = strings.ReplaceAll(text, token, RedactedValue)
		}
		return text
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	conn, err := net.DialTimeout("unix", cfg.socket, time.Duration(timeoutMs)*time.Millisecond)
	if err != nil {
		return &restoreSaveResult{why: safe("restore save socket error: " + errnoCode(err))}
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	writeObj := func(obj map[string]any) error {
		raw, _ := json.Marshal(obj)
		_, werr := conn.Write(append(raw, '\n'))
		return werr
	}
	reader := bufio.NewReader(conn)
	failFrom := func(value map[string]any, what string) *restoreSaveResult {
		code := "save_failed"
		if c, ok := value["code"].(string); ok {
			code = c
		}
		errText := "service rejected " + what
		if e, ok := value["error"].(string); ok {
			errText = e
		}
		return &restoreSaveResult{why: safe(code + ": " + errText)}
	}
	if err := writeObj(map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": "command", "token": token,
	}); err != nil {
		return &restoreSaveResult{why: safe("cannot write to service socket: " + err.Error())}
	}
	phase := 0
	for {
		line, rerr := reader.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				var value any
				if perr := json.Unmarshal([]byte(trimmed), &value); perr != nil {
					return &restoreSaveResult{why: "non-JSON response from service"}
				}
				if obj, ok := value.(map[string]any); ok && obj["type"] == "response" {
					if phase == 0 {
						if okv, _ := obj["ok"].(bool); !okv {
							return failFrom(obj, "hello")
						}
						phase = 1
						if err := writeObj(map[string]any{"v": 1, "id": "save", "op": "restore-save"}); err != nil {
							return &restoreSaveResult{why: safe("cannot write to service socket: " + err.Error())}
						}
					} else {
						if okv, _ := obj["ok"].(bool); !okv {
							return failFrom(obj, "save")
						}
						res := &restoreSaveResult{ok: true}
						if s, ok := obj["restore_file"].(string); ok {
							res.restore = s
							res.hasRes = true
						}
						if n, ok := obj["bytes"].(float64); ok {
							res.bytes = int(n)
						}
						if n, ok := obj["buffers"].(float64); ok {
							res.buffers = int(n)
						}
						if n, ok := obj["views"].(float64); ok {
							res.views = int(n)
						}
						return res
					}
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return &restoreSaveResult{why: "service socket closed before restore save response"}
			}
			var ne net.Error
			if errors.As(rerr, &ne) && ne.Timeout() {
				return &restoreSaveResult{why: fmt.Sprintf("restore save timed out after %dms", timeoutMs)}
			}
			return &restoreSaveResult{why: safe("restore save socket error: " + errnoCode(rerr))}
		}
	}
}

func siblingRestoreSave(cfg *launcherConfig) *restoreSaveResult {
	if !executableFile(cfg.sessionBin) {
		return &restoreSaveResult{unusable: true, why: "sibling trich-session is not executable: " + cfg.sessionBin}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(RestoreSaveTimeoutMs+500)*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.sessionBin, "--runtime", cfg.runtime, "--timeout", strconv.Itoa(RestoreSaveTimeoutMs), "--json", "save")
	cmd.Env = envSlice(cfg.env)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return &restoreSaveResult{unusable: true, why: "sibling trich-session exited by signal/timeout"}
		}
		var ee *exec.ExitError
		if !errors.As(runErr, &ee) {
			return &restoreSaveResult{unusable: true, why: "sibling trich-session failed to run: " + errnoCode(runErr)}
		}
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return &restoreSaveResult{unusable: true, why: "sibling trich-session exited by signal/timeout"}
		}
	}
	status := 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			status = ee.ExitCode()
		}
	}
	text := strings.TrimSpace(stdout.String())
	parsed, perr := parseJSONUseNumber([]byte(text))
	if perr != nil {
		return &restoreSaveResult{unusable: true, why: "sibling trich-session produced invalid output"}
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return &restoreSaveResult{unusable: true, why: "sibling trich-session produced invalid output"}
	}
	if okv, _ := obj["ok"].(bool); okv {
		res := &restoreSaveResult{ok: true}
		if s, ok := obj["restore_file"].(string); ok {
			res.restore = s
			res.hasRes = true
		}
		if n, ok := asFloat(obj["bytes"]); ok {
			res.bytes = int(n)
		}
		if n, ok := asFloat(obj["buffers"]); ok {
			res.buffers = int(n)
		}
		if n, ok := asFloat(obj["views"]); ok {
			res.views = int(n)
		}
		return res
	}
	if status == 0 {
		return &restoreSaveResult{unusable: true, why: "sibling trich-session reported failure with exit 0"}
	}
	code := "save_failed"
	if c, ok := obj["code"].(string); ok {
		code = c
	}
	errText := "sibling trich-session rejected save"
	if e, ok := obj["error"].(string); ok {
		errText = e
	}
	if code == "usage_error" || code == "cli_error" {
		return &restoreSaveResult{unusable: true, why: "sibling trich-session is unusable: " + code}
	}
	return &restoreSaveResult{why: code + ": " + errText}
}

func autoSaveRestore(cfg *launcherConfig, mode string, write func(string), stderr io.Writer, action string) error {
	if cfg.noRestoreSave {
		return nil
	}
	res := siblingRestoreSave(cfg)
	if res.unusable {
		res = fallbackRestoreSave(cfg, RestoreSaveTimeoutMs)
	}
	if res.ok {
		path := cfg.restoreFile
		if res.hasRes && res.restore != "" {
			path = res.restore
		}
		write(fmt.Sprintf("auto-saved restore path=%s bytes=%d buffers=%d views=%d", path, res.bytes, res.buffers, res.views))
		return nil
	}
	verb := action
	if verb == "" {
		if mode == "abort" {
			verb = "restart"
		} else {
			verb = "stop"
		}
	}
	suffix := "; continuing " + verb + " (use --no-restore-save to skip)"
	if mode == "abort" {
		suffix = "; refusing " + verb + " before stopping the service (use --no-restore-save to skip)"
	}
	msg := "restore auto-save failed: " + res.why + suffix
	if mode == "abort" {
		return cliErr(msg, 1)
	}
	fmt.Fprintf(stderr, "trich: warning: %s\n", msg)
	return nil
}

func sameArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func reverifySignalTarget(pid int, cfg *launcherConfig, expected verifyResult) verifyResult {
	v := verifyServicePid(pid, cfg)
	if !v.ok {
		return v
	}
	if expected.hasStart {
		if !v.hasStart || v.startTicks != expected.startTicks {
			return verifyResult{why: "process start identity changed"}
		}
	}
	if expected.args != nil && !sameArgs(v.args, expected.args) {
		return verifyResult{why: "process command line changed"}
	}
	return v
}

func runSignalTestHook(cfg *launcherConfig, phase string, pid int) error {
	hook := cfg.env["TRICH_NATIVE_TEST_SIGNAL_HOOK"]
	if hook == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, hook, phase, strconv.Itoa(pid))
	cmd.Env = envSlice(cfg.env)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return cliErr("test signal hook failed ("+phase+"): "+err.Error(), 1)
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = fmt.Sprintf("exit %d", ee.ExitCode())
		}
		return cliErr("test signal hook failed ("+phase+"): "+detail, 1)
	}
	return nil
}

func stopVerifiedService(cfg *launcherConfig, pid int, write func(string), expected verifyResult, state *launcherState) ([]string, error) {
	if err := runSignalTestHook(cfg, "pre-sigterm", pid); err != nil {
		return nil, err
	}
	v1 := reverifySignalTarget(pid, cfg, expected)
	if !v1.ok {
		return nil, cliErr(fmt.Sprintf("refusing to signal service pid %d: identity verification failed (%s); not sending SIGTERM", pid, v1.why), 1)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return nil, cliErr(fmt.Sprintf("cannot signal service pid %d: %s", pid, err.Error()), 1)
	}
	deadline := time.Now().Add(5 * time.Second)
	gone := false
	for time.Now().Before(deadline) {
		if !procAlive(pid) {
			gone = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !gone {
		if err := runSignalTestHook(cfg, "pre-sigkill", pid); err != nil {
			return nil, err
		}
		v2 := reverifySignalTarget(pid, cfg, expected)
		if !v2.ok {
			if procAlive(pid) {
				return nil, cliErr(fmt.Sprintf("refusing to signal service pid %d: identity verification failed (%s); not sending SIGKILL", pid, v2.why), 1)
			}
			gone = true
		} else {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			deadline2 := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline2) && procAlive(pid) {
				time.Sleep(50 * time.Millisecond)
			}
		}
		if !gone && procAlive(pid) {
			return nil, cliErr(fmt.Sprintf("service pid %d did not exit after SIGTERM", pid), 1)
		}
	}
	cleaned, err := cleanupStaleArtifacts(cfg, nil, false)
	if err != nil {
		return nil, err
	}
	line := fmt.Sprintf("stopped pid=%d runtime=%s", pid, cfg.runtime)
	if len(cleaned) > 0 {
		line += " cleaned=" + strings.Join(cleaned, ",")
	}
	write(line)
	return cleaned, nil
}

func stopCmd(cfg *launcherConfig, write func(string), saveMode string, stderr io.Writer, state *launcherState) (int, error) {
	rtFi, err := inspectRuntime(cfg.runtime)
	if err != nil {
		return 0, err
	}
	if rtFi == nil {
		write("not running (runtime missing: " + cfg.runtime + ")")
		return 0, nil
	}
	sockFi, err := lstatOrNil(cfg.socket)
	if err != nil {
		return 0, cliErr("cannot inspect context socket: "+errText(err), 1)
	}
	if sockFi != nil && (sockFi.Mode()&os.ModeSymlink != 0 || sockFi.Mode()&os.ModeSocket == 0) {
		return 0, cliErr("refusing to remove non-socket path at context socket: "+cfg.socket, 1)
	}
	var probe *probeResult
	if sockFi != nil && sockFi.Mode()&os.ModeSocket != 0 {
		probe = probeService(cfg.socket, HealthProbeMs)
	}
	if probeIsLive(probe) {
		pidInfo, ok := readPidMaybe(cfg.pidFile)
		if !ok {
			return 0, cliErr("live service socket but service pid file is missing/invalid: "+cfg.pidFile+"; refusing to guess", 1)
		}
		v := verifyServicePid(pidInfo, cfg)
		if !v.ok {
			return 0, cliErr(fmt.Sprintf("refusing to stop pid %d: %s", pidInfo, v.why), 1)
		}
		if err := autoSaveRestore(cfg, saveMode, write, stderr, ""); err != nil {
			return 0, err
		}
		if _, err := stopVerifiedService(cfg, pidInfo, write, v, state); err != nil {
			return 0, err
		}
		return 0, nil
	}
	cleaned, err := cleanupStaleArtifacts(cfg, sockFi, sockFi != nil)
	if err != nil {
		return 0, err
	}
	line := "not running runtime=" + cfg.runtime
	if len(cleaned) > 0 {
		line += " cleaned=" + strings.Join(cleaned, ",")
	}
	write(line)
	return 0, nil
}

// --- window bridge / host --------------------------------------------------

type bridgeChange struct {
	key    string
	scope  string
	delete bool
	value  any
}

type bridgeState struct {
	width         int
	height        int
	maximized     bool
	fullscreen    bool
	assist        bool
	assistWidth   int
	sizePx        any
	hasSize       bool
	theme         string
	hasTheme      bool
	optionChanges []bridgeChange
}

type bridgeRead struct {
	ok       bool
	missing  bool
	why      string
	warnings []string
	state    *bridgeState
}

func cloneBridgeJSONValue(value any, depth int, budget *int) (any, bool) {
	if *budget >= BridgeOptionsMaxNodes {
		return nil, false
	}
	*budget++
	switch x := value.(type) {
	case nil, bool:
		return x, true
	case string:
		if len(x) <= BridgeOptionsMaxString {
			return x, true
		}
		return nil, false
	case json.Number, float64, float32, int, int64, int32, uint64:
		if f, ok := asFloat(x); ok && (f != f || f > 1e308 || f < -1e308) {
			return nil, false
		}
		return x, true
	}
	if depth >= BridgeOptionsMaxDepth {
		return nil, false
	}
	switch x := value.(type) {
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			cloned, ok := cloneBridgeJSONValue(item, depth+1, budget)
			if !ok {
				return nil, false
			}
			out = append(out, cloned)
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if len(k) == 0 || len(k) > 128 || hasControl(k) ||
				k == "__proto__" || k == "constructor" || k == "prototype" {
				return nil, false
			}
			cloned, ok := cloneBridgeJSONValue(val, depth+1, budget)
			if !ok {
				return nil, false
			}
			out[k] = cloned
		}
		return out, true
	}
	return nil, false
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func parseBridgeOptions(raw any) ([]bridgeChange, string) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, "bridge options invalid"
	}
	keys := sortedMapKeys(obj)
	if len(keys) > BridgeOptionsMaxKeys {
		return nil, "bridge options too large"
	}
	budget := 0
	changes := []bridgeChange{}
	for _, key := range keys {
		cloned, ok := cloneBridgeJSONValue(obj[key], 0, &budget)
		if !profileConfigSafeOptionKey(key) || !ok {
			return nil, "bridge options invalid"
		}
		if okv, _, _ := logic.ValidateOptionValue(key, cloned); !okv {
			return nil, "bridge options invalid"
		}
		changes = append(changes, bridgeChange{key: key, scope: "profile", delete: false, value: cloned})
	}
	return changes, ""
}

func parseBridgeOptionChanges(raw any) ([]bridgeChange, string) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, "bridge options invalid"
	}
	keys := sortedMapKeys(obj)
	if len(keys) > BridgeOptionsMaxKeys {
		return nil, "bridge options too large"
	}
	budget := 0
	changes := []bridgeChange{}
	for _, key := range keys {
		if !profileConfigSafeOptionKey(key) {
			return nil, "bridge options invalid"
		}
		entry, ok := obj[key].(map[string]any)
		if !ok {
			return nil, "bridge options invalid"
		}
		for field := range entry {
			if field != "scope" && field != "value" && field != "delete" {
				return nil, "bridge options invalid"
			}
		}
		scope, _ := entry["scope"].(string)
		if scope != "profile" && scope != "global" {
			return nil, "bridge options invalid"
		}
		if delVal, hasDel := entry["delete"]; hasDel {
			if delVal != true {
				return nil, "bridge options invalid"
			}
			if _, hasVal := entry["value"]; hasVal {
				return nil, "bridge options invalid"
			}
			changes = append(changes, bridgeChange{key: key, scope: scope, delete: true})
			continue
		}
		val, hasVal := entry["value"]
		if !hasVal {
			return nil, "bridge options invalid"
		}
		cloned, ok := cloneBridgeJSONValue(val, 0, &budget)
		if !ok {
			return nil, "bridge options invalid"
		}
		if okv, _, _ := logic.ValidateOptionValue(key, cloned); !okv {
			return nil, "bridge options invalid"
		}
		changes = append(changes, bridgeChange{key: key, scope: scope, delete: false, value: cloned})
	}
	return changes, ""
}

func readBridgeState(path string) bridgeRead {
	fi, err := lstatOrNil(path)
	if err != nil {
		return bridgeRead{why: "bridge read failed: " + errnoCode(err)}
	}
	if fi == nil {
		return bridgeRead{missing: true}
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || !sameUID(fi) {
		return bridgeRead{why: "unsafe bridge file"}
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return bridgeRead{why: "bridge file permissions allow group/other access"}
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return bridgeRead{why: "bridge read failed: " + errnoCode(err)}
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return bridgeRead{why: "bridge read failed: " + errnoCode(err)}
	}
	same := true
	if st1, ok1 := fi.Sys().(*syscall.Stat_t); ok1 {
		if st2, ok2 := fst.Sys().(*syscall.Stat_t); ok2 {
			same = st1.Dev == st2.Dev && st1.Ino == st2.Ino
		}
	}
	if !fst.Mode().IsRegular() || !sameUID(fst) || fst.Mode().Perm()&0o077 != 0 || !same {
		return bridgeRead{why: "bridge file changed or unsafe while opening"}
	}
	if fst.Size() <= 0 || fst.Size() > BridgeStateMaxBytes {
		return bridgeRead{why: "bridge file size invalid"}
	}
	buf := make([]byte, fst.Size())
	got, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return bridgeRead{why: "bridge read failed: " + errnoCode(rerr)}
	}
	if got != len(buf) {
		return bridgeRead{why: "bridge file short read"}
	}
	parsed, perr := parseJSONUseNumber(buf)
	if perr != nil {
		return bridgeRead{why: "bridge file is not valid JSON"}
	}
	obj, ok := parsed.(map[string]any)
	if !ok || obj["schema"] != WindowStateSchema {
		return bridgeRead{why: "bridge schema mismatch"}
	}
	w, okW := asFloat(obj["width"])
	h, okH := asFloat(obj["height"])
	if !okW || !okH || !saneWindowWidth(w) || !saneWindowHeight(h) {
		return bridgeRead{why: "bridge bounds invalid"}
	}
	maximized, maxOk := obj["maximized"].(bool)
	fullscreen, fullOk := obj["fullscreen"].(bool)
	if !maxOk || !fullOk {
		return bridgeRead{why: "bridge state flags invalid"}
	}
	state := &bridgeState{width: int(w), height: int(h), maximized: maximized, fullscreen: fullscreen}
	warnings := []string{}
	if assistVal, present := obj["assist"]; present {
		assist, ok := assistVal.(bool)
		if !ok {
			warnings = append(warnings, "ignoring invalid window state bridge assist field (using default)")
		} else {
			state.assist = assist
		}
	}
	if assistWidthVal, present := obj["assist_width"]; present {
		f, ok := asFloat(assistWidthVal)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < 0 || f > HostAssistMaxCols {
			warnings = append(warnings, "ignoring invalid window state bridge assist_width field (using auto)")
		} else {
			state.assistWidth = int(f)
		}
	}
	if sizeVal, present := obj["size_px"]; present {
		if !saneFontSize(sizeVal) {
			return bridgeRead{why: "bridge zoom invalid"}
		}
		state.sizePx = sizeVal
		state.hasSize = true
	}
	if themeVal, present := obj["theme"]; present {
		theme, ok := themeVal.(string)
		if !ok || (theme != "dark" && theme != "light") {
			return bridgeRead{why: "bridge theme invalid"}
		}
		state.theme = theme
		state.hasTheme = true
	}
	_, hasOptions := obj["options"]
	_, hasChanges := obj["option_changes"]
	if hasOptions && hasChanges {
		return bridgeRead{why: "bridge options invalid"}
	}
	if hasOptions {
		changes, why := parseBridgeOptions(obj["options"])
		if why != "" {
			return bridgeRead{why: why}
		}
		state.optionChanges = changes
	} else if hasChanges {
		changes, why := parseBridgeOptionChanges(obj["option_changes"])
		if why != "" {
			return bridgeRead{why: why}
		}
		state.optionChanges = changes
	}
	return bridgeRead{ok: true, warnings: warnings, state: state}
}

func bridgeValueInheritsGlobal(lp *launchProfileState, key string, value any) bool {
	if lp == nil || lp.optionMeta == nil {
		return false
	}
	metaRaw, ok := lp.optionMeta[key]
	if !ok {
		return false
	}
	meta, ok := metaRaw.(map[string]any)
	if !ok {
		return false
	}
	source, _ := meta["source"].(string)
	if source != "global" && source != "global_init" {
		return false
	}
	layers, ok := meta["layers"].(map[string]any)
	if !ok {
		return false
	}
	globalVal, present := layers[source]
	if !present {
		return false
	}
	if gf, ok1 := asFloat(globalVal); ok1 {
		if vf, ok2 := asFloat(value); ok2 {
			return gf == vf
		}
	}
	return stableStringify(globalVal) == stableStringify(value)
}

func saveProfileWindowState(cfg *launcherConfig, state *bridgeState, lp *launchProfileState, stderr io.Writer) {
	keys := map[string]bool{}
	for _, c := range state.optionChanges {
		keys[c.key] = true
	}
	profileDir := ""
	if lp != nil && lp.profileDir != "" {
		profileDir = lp.profileDir
	} else if dir, err := resolveLauncherProfileDir(cfg.profile, cfg.profileDir, cfg.env); err == nil {
		profileDir = dir
	}
	if profileDir != "" {
		store, err := logic.EnsureProfileStore(profileDir, cfg.profile)
		if err != nil {
			windowWarn(stderr, "cannot save profile window state: "+err.Error())
		} else {
			failed := false
			if _, err := store.SetWindow(&logic.StoreWindow{
				Width: int64(state.width), Height: int64(state.height),
				Maximized: state.maximized, Fullscreen: state.fullscreen,
				Assist: state.assist, AssistWidth: int64(state.assistWidth),
			}); err != nil {
				windowWarn(stderr, "cannot save profile window state: "+err.Error())
				failed = true
			}
			if !failed && state.hasSize && saneFontSize(state.sizePx) &&
				!keys["core.fontSize"] && !bridgeValueInheritsGlobal(lp, "core.fontSize", state.sizePx) {
				if err := store.SetOpt("core.fontSize", state.sizePx); err != nil {
					windowWarn(stderr, "cannot save profile window state: "+err.Error())
					failed = true
				}
			}
			if !failed && state.hasTheme && (state.theme == "dark" || state.theme == "light") &&
				!keys["core.theme.mode"] && !bridgeValueInheritsGlobal(lp, "core.theme.mode", state.theme) {
				if err := store.SetOpt("core.theme.mode", state.theme); err != nil {
					windowWarn(stderr, "cannot save profile window state: "+err.Error())
					failed = true
				}
			}
			if !failed {
				for _, change := range state.optionChanges {
					if change.scope != "profile" {
						continue
					}
					var err error
					if change.delete {
						_, err = store.DeleteOpt(change.key)
					} else {
						err = store.SetOpt(change.key, change.value)
					}
					if err != nil {
						windowWarn(stderr, "cannot save profile window state: "+err.Error())
						break
					}
				}
			}
			_ = store.Close()
		}
	}
	globalChanges := []bridgeChange{}
	for _, c := range state.optionChanges {
		if c.scope == "global" {
			globalChanges = append(globalChanges, c)
		}
	}
	if len(globalChanges) == 0 {
		return
	}
	create := false
	for _, c := range globalChanges {
		if !c.delete {
			create = true
		}
	}
	globalPath := globalStorePath(cfg.env)
	var global *logic.ProfileStore
	var err error
	if create {
		global, err = logic.EnsureGlobalStore(globalPath)
	} else {
		diag := inspectGlobalPath(cfg.env)
		if diag.state == "absent" {
			return
		}
		if diag.state == "legacy" {
			err = errors.New("legacy global option database found; run trich-profile migrate --global first")
		} else if diag.state != "ok" {
			err = errors.New("global option store is unavailable or unsafe (" + GlobalWarningCode + ")")
		} else {
			global, err = logic.EnsureGlobalStore(globalPath)
		}
	}
	if err != nil {
		windowWarn(stderr, "cannot save global option store: "+err.Error())
		return
	}
	if global == nil {
		return
	}
	defer global.Close()
	for _, change := range globalChanges {
		var cerr error
		if change.delete {
			_, cerr = global.DeleteOpt(change.key)
		} else {
			cerr = global.SetOpt(change.key, change.value)
		}
		if cerr != nil {
			windowWarn(stderr, "cannot save global option store: "+cerr.Error())
			break
		}
	}
}

func removeBridgeFile(path string, stderr io.Writer) {
	fi, err := lstatOrNil(path)
	if err != nil {
		return
	}
	if fi == nil {
		return
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || !sameUID(fi) {
		windowWarn(stderr, "refusing unsafe window state bridge path: "+path)
		return
	}
	if err := os.Remove(path); err != nil {
		windowWarn(stderr, "cannot remove window state bridge: "+errnoCode(err))
	}
}

type bridgeSeed struct {
	dev       uint64
	ino       uint64
	size      int64
	mtimeSec  int64
	mtimeNsec int64
}

type seededWindowState struct {
	Schema      string `json:"schema"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Maximized   bool   `json:"maximized"`
	Fullscreen  bool   `json:"fullscreen"`
	Assist      bool   `json:"assist"`
	AssistWidth int    `json:"assist_width"`
}

func seedWindowStateBridge(path string, saved *savedWindow, stderr io.Writer) *bridgeSeed {
	width, height := HostDefaultWidth, HostDefaultHeight
	maximized, fullscreen := false, false
	assist, assistWidth := false, 0
	if saved != nil {
		if saved.width != nil {
			width = *saved.width
		}
		if saved.height != nil {
			height = *saved.height
		}
		maximized = saved.maximized
		fullscreen = saved.fullscreen
		assist = saved.assist
		assistWidth = saved.assistWidth
	}
	if assistWidth < 0 || assistWidth > HostAssistMaxCols {
		windowWarn(stderr, "ignoring invalid saved assist width (using auto)")
		assistWidth = 0
	}
	data, err := json.Marshal(seededWindowState{
		Schema: WindowStateSchema, Width: width, Height: height,
		Maximized: maximized, Fullscreen: fullscreen,
		Assist: assist, AssistWidth: assistWidth,
	})
	if err != nil || len(data)+1 > BridgeStateMaxBytes {
		windowWarn(stderr, "cannot seed window state bridge: invalid state")
		return nil
	}
	data = append(data, '\n')
	fi, err := lstatOrNil(path)
	if err != nil {
		windowWarn(stderr, "cannot seed window state bridge: "+errnoCode(err))
		return nil
	}
	if fi != nil {
		windowWarn(stderr, "refusing existing window state bridge path")
		return nil
	}
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		windowWarn(stderr, "cannot seed window state bridge: "+errnoCode(err))
		return nil
	}
	f := os.NewFile(uintptr(fd), path)
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		windowWarn(stderr, "cannot seed window state bridge: "+errnoCode(err))
		return nil
	}
	off := 0
	for off < len(data) {
		n, werr := f.Write(data[off:])
		if werr != nil {
			_ = f.Close()
			_ = os.Remove(path)
			windowWarn(stderr, "cannot seed window state bridge: "+errnoCode(werr))
			return nil
		}
		off += n
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		windowWarn(stderr, "cannot seed window state bridge: "+errnoCode(err))
		return nil
	}
	// Mark the seed with an old mtime so an unchanged bridge after host exit
	// means the host never wrote state (treat as missing, never save the seed).
	seedTime := time.Unix(1, 0)
	_ = os.Chtimes(path, seedTime, seedTime)
	seeded, err := lstatOrNil(path)
	if err != nil || seeded == nil {
		_ = os.Remove(path)
		windowWarn(stderr, "cannot verify window state bridge seed")
		return nil
	}
	st, ok := seeded.Sys().(*syscall.Stat_t)
	if !ok || !seeded.Mode().IsRegular() || !sameUID(seeded) || seeded.Mode().Perm() != 0o600 {
		_ = os.Remove(path)
		windowWarn(stderr, "cannot verify window state bridge seed")
		return nil
	}
	return &bridgeSeed{dev: st.Dev, ino: st.Ino, size: st.Size,
		mtimeSec: st.Mtim.Sec, mtimeNsec: st.Mtim.Nsec}
}

func bridgeSeedUnchanged(path string, seed *bridgeSeed) bool {
	if seed == nil {
		return false
	}
	fi, err := lstatOrNil(path)
	if err != nil || fi == nil || fi.Mode()&os.ModeSymlink != 0 ||
		!fi.Mode().IsRegular() || !sameUID(fi) || fi.Mode().Perm() != 0o600 {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return st.Dev == seed.dev && st.Ino == seed.ino && st.Size == seed.size &&
		st.Mtim.Sec == seed.mtimeSec && st.Mtim.Nsec == seed.mtimeNsec
}

func syncWindowStateBridge(cfg *launcherConfig, bridgePath string, exitCode int, lp *launchProfileState, seed *bridgeSeed, stderr io.Writer) {
	if bridgeSeedUnchanged(bridgePath, seed) {
		if exitCode == 0 {
			windowWarn(stderr, "window state bridge missing after host exit (saved state unchanged)")
		}
		removeBridgeFile(bridgePath, stderr)
		return
	}
	read := readBridgeState(bridgePath)
	if read.ok {
		for _, warning := range read.warnings {
			windowWarn(stderr, warning)
		}
		saveProfileWindowState(cfg, read.state, lp, stderr)
	} else if read.missing {
		if exitCode == 0 {
			windowWarn(stderr, "window state bridge missing after host exit (saved state unchanged)")
		}
	} else {
		windowWarn(stderr, "ignoring window state bridge: "+read.why+" (saved state unchanged)")
	}
	removeBridgeFile(bridgePath, stderr)
}

type hostArgPresence struct {
	width      *string
	height     *string
	size       *string
	maximized  bool
	fullscreen bool
}

func hostArgPresenceOf(hostArgs []string) hostArgPresence {
	out := hostArgPresence{}
	for i := 0; i < len(hostArgs); i++ {
		arg := hostArgs[i]
		if arg == "--width" || arg == "--height" || arg == "--size" {
			if i+1 < len(hostArgs) {
				v := hostArgs[i+1]
				switch arg {
				case "--width":
					out.width = &v
				case "--height":
					out.height = &v
				case "--size":
					out.size = &v
				}
				i++
			}
		} else if arg == "--maximized" {
			out.maximized = true
		} else if arg == "--fullscreen" {
			out.fullscreen = true
		}
	}
	return out
}

func hostShouldSaveWindow(cfg *launcherConfig) bool {
	return !hasHostArg(cfg.hostArgs, "--exit-after-ready")
}

func formatJSNumberAny(v any) string {
	if f, ok := asFloat(v); ok {
		if s, ok := jsNumberString(f); ok {
			return s
		}
	}
	return fmt.Sprintf("%v", v)
}

func profileHistoryFileArg(cfg *launcherConfig, lp *launchProfileState) string {
	if cfg == nil || hasHostArg(cfg.hostArgs, "--history-file") {
		return ""
	}
	dir := ""
	if lp != nil {
		dir = lp.profileDir
	}
	if dir == "" {
		if resolved, err := resolveLauncherProfileDir(cfg.profile, cfg.profileDir, cfg.env); err == nil {
			dir = resolved
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "hist.json")
}

func buildHostArgs(cfg *launcherConfig, saved *savedWindow, savedZoom *float64, bridgePath *string) []string {
	explicit := hostArgPresenceOf(cfg.hostArgs)
	args := []string{
		"--socket", cfg.socket,
		"--token-file", cfg.tokenFile,
		"--host-token-file", cfg.hostTokenFile,
		"--role", "edit",
	}
	if cfg.profileText != nil {
		args = append(args, "--profile-config", cfg.profileConfig)
	}
	if explicit.width == nil && saved != nil && saved.width != nil {
		args = append(args, "--width", strconv.Itoa(*saved.width))
	}
	if explicit.height == nil && saved != nil && saved.height != nil {
		args = append(args, "--height", strconv.Itoa(*saved.height))
	}
	if explicit.size == nil && savedZoom != nil {
		args = append(args, "--size", formatJSNumberAny(*savedZoom))
	}
	args = append(args, cfg.hostArgs...)
	if !cfg.legacyView && !hasHostArg(cfg.hostArgs, "--windowed-view") {
		args = append(args, "--windowed-view")
	}
	/* The launcher's normal path uses compact dev telemetry (session/attention
	 * changes + redraw/render timings); full per-update/per-frame diagnostics
	 * are opt-in (--verbose-log or env), strict quiet via --quiet-log. */
	if !cfg.verboseLog && !hasHostArg(cfg.hostArgs, "--quiet-log") &&
		!hasHostArg(cfg.hostArgs, "--dev-log") &&
		!hasHostArg(cfg.hostArgs, "--verbose-log") {
		args = append(args, "--dev-log")
	}
	if !explicit.maximized && saved != nil && saved.maximized {
		args = append(args, "--maximized")
	}
	if !explicit.fullscreen && saved != nil && saved.fullscreen {
		args = append(args, "--fullscreen")
	}
	if bridgePath != nil {
		args = append(args, "--window-state-file", *bridgePath)
	}
	return args
}

func openHostLog(cfg *launcherConfig, stderr io.Writer) *os.File {
	fi, err := lstatOrNil(cfg.hostLog)
	if err != nil {
		windowWarn(stderr, "cannot write host log "+cfg.hostLog+": "+errText(err))
		return nil
	}
	if fi != nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			windowWarn(stderr, "cannot write host log "+cfg.hostLog+": non-regular path: "+cfg.hostLog)
			return nil
		}
		if !sameUID(fi) {
			windowWarn(stderr, "cannot write host log "+cfg.hostLog+": not owned by current user: "+cfg.hostLog)
			return nil
		}
		if err := os.Remove(cfg.hostLog); err != nil {
			windowWarn(stderr, "cannot write host log "+cfg.hostLog+": "+errText(err))
			return nil
		}
	}
	fd, err := syscall.Open(cfg.hostLog, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		windowWarn(stderr, "cannot write host log "+cfg.hostLog+": "+errText(err))
		return nil
	}
	f := os.NewFile(uintptr(fd), cfg.hostLog)
	_ = f.Chmod(0o600)
	return f
}

type lockedTee struct {
	mu  *sync.Mutex
	out io.Writer
	log io.Writer
}

func (t *lockedTee) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n, err := t.out.Write(p)
	if t.log != nil {
		_, _ = t.log.Write(p)
	}
	return n, err
}

/* hostLogSink bounds a long-running host.log: once it reaches max bytes the
 * active file rotates to host.log.1 (owned regular 0600 only) and a fresh
 * host.log continues, so verbose debugging cannot grow without limit. */
type hostLogSink struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func newHostLogSink(path string, f *os.File, max int64) *hostLogSink {
	if f == nil {
		return nil
	}
	fi, err := f.Stat()
	var size int64
	if err == nil {
		size = fi.Size()
	}
	return &hostLogSink{path: path, max: max, f: f, size: size}
}

func (s *hostLogSink) Write(p []byte) (int, error) {
	if s == nil {
		return len(p), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return len(p), nil
	}
	if s.max > 0 && s.size >= s.max {
		s.rotateLocked()
	}
	if s.f == nil {
		return len(p), nil
	}
	n, _ := s.f.Write(p)
	s.size += int64(n)
	return len(p), nil
}

func (s *hostLogSink) WriteString(text string) {
	if s == nil {
		return
	}
	_, _ = s.Write([]byte(text))
}

func (s *hostLogSink) rotateLocked() {
	old := s.f
	s.f = nil
	if old != nil {
		_ = old.Close()
	}
	backup := s.path + ".1"
	if fi, err := lstatOrNil(backup); err != nil {
		return
	} else if fi != nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || !sameUID(fi) {
			return
		}
		if err := os.Remove(backup); err != nil {
			return
		}
	}
	if err := os.Rename(s.path, backup); err != nil {
		return
	}
	fd, err := syscall.Open(s.path, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return
	}
	f := os.NewFile(uintptr(fd), s.path)
	_ = f.Chmod(0o600)
	marker := "=== host log rotated at " + time.Now().UTC().Format("2006-01-02T15:04:05.000Z") + " (previous: host.log.1) ===\n"
	n, _ := f.WriteString(marker)
	s.f = f
	s.size = int64(n)
}

func (s *hostLogSink) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil {
		_ = s.f.Close()
		s.f = nil
	}
}

func runHost(cfg *launcherConfig, hostArgs []string, stdin io.Reader, stdout, stderr io.Writer, state *launcherState) (int, error) {
	logFd := openHostLog(cfg, stderr)
	logSink := newHostLogSink(cfg.hostLog, logFd, HostLogMaxBytes)
	writeLog := func(text string) {
		if logSink != nil {
			logSink.WriteString(text)
		}
	}
	quoted := []string{}
	for _, a := range redactArgv(append([]string{cfg.hostBin}, hostArgs...)) {
		quoted = append(quoted, shellQuote(a))
	}
	writeLog("=== host launch " + time.Now().UTC().Format("2006-01-02T15:04:05.000Z") + " ===\n" +
		"host: " + strings.Join(quoted, " ") + "\n")
	cmd := exec.Command(cfg.hostBin, hostArgs...)
	if cwd, err := os.Getwd(); err == nil {
		cmd.Dir = cwd
	}
	cmd.Env = envSlice(cfg.env)
	cmd.Stdin = stdin
	mu := &sync.Mutex{}
	cmd.Stdout = &lockedTee{mu: mu, out: stdout, log: logSink}
	cmd.Stderr = &lockedTee{mu: mu, out: stderr, log: logSink}
	if err := cmd.Start(); err != nil {
		writeLog("host spawn error: " + err.Error() + "\n")
		logSink.Close()
		return 1, cliErr("cannot run host: "+err.Error(), 1)
	}
	sigCh := make(chan os.Signal, 4)
	signalNotify(sigCh)
	defer signalStop(sigCh)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigCh:
				name := signalNameFromOS(sig)
				writeLog("host signal forwarded=" + name + "\n")
				if s, ok := sig.(syscall.Signal); ok {
					_ = cmd.Process.Signal(s)
				}
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	if logSink != nil {
		codeText := "-"
		sigText := "-"
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
					sigText = signalName(ws.Signal())
					codeText = "-"
				} else {
					codeText = strconv.Itoa(ee.ExitCode())
				}
			} else {
				codeText = "1"
			}
		} else {
			codeText = "0"
		}
		writeLog("=== host exit code=" + codeText + " signal=" + sigText + " ===\n")
		logSink.Close()
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				return 128 + int(ws.Signal()), nil
			}
			return ee.ExitCode(), nil
		}
		return 1, cliErr("cannot run host: "+err.Error(), 1)
	}
	return 0, nil
}
