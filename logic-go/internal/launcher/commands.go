package launcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func checkLogStat(path string, fi os.FileInfo) error {
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return cliErr("refusing non-regular service log path: "+path, 1)
	}
	if !sameUID(fi) {
		return cliErr("service log is not owned by current user: "+path, 1)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return cliErr("service log permissions must not allow group/other access: "+path, 1)
	}
	return nil
}

func openServiceLogForRead(path string) (*os.File, os.FileInfo, error) {
	fi, err := lstatOrNil(path)
	if err != nil {
		return nil, nil, cliErr("cannot inspect service log "+path+": "+errText(err), 1)
	}
	if fi == nil {
		return nil, nil, cliErr("service log missing: "+path, 1)
	}
	if err := checkLogStat(path, fi); err != nil {
		return nil, nil, err
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, cliErr("cannot read service log "+path+": "+errnoCode(err), 1)
	}
	f := os.NewFile(uintptr(fd), path)
	fst, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, cliErr("cannot stat service log "+path+": "+errnoCode(err), 1)
	}
	same := true
	if st1, ok1 := fi.Sys().(*syscall.Stat_t); ok1 {
		if st2, ok2 := fst.Sys().(*syscall.Stat_t); ok2 {
			same = st1.Dev == st2.Dev && st1.Ino == st2.Ino
		}
	}
	if !same || !fst.Mode().IsRegular() || !sameUID(fst) || fst.Mode().Perm()&0o077 != 0 {
		f.Close()
		return nil, nil, cliErr("service log changed or became unsafe while opening: "+path, 1)
	}
	return f, fst, nil
}

const tailChunkSize = 8192

func readExactAt(f *os.File, buf []byte, off int64) int {
	got := 0
	for got < len(buf) {
		n, err := f.ReadAt(buf[got:], off+int64(got))
		if n > 0 {
			got += n
		}
		if err != nil || n <= 0 {
			break
		}
	}
	return got
}

// readTailText scans backward from EOF in bounded chunks and reads only the
// selected tail range, matching the legacy Node launcher's semantics.
func readTailText(f *os.File, size int64, lines int) string {
	if lines <= 0 || size <= 0 {
		return ""
	}
	end := size
	var last [1]byte
	if readExactAt(f, last[:], end-1) == 1 && last[0] == '\n' {
		end--
	}
	if end <= 0 {
		return ""
	}
	pos := end
	found := 0
	var start int64
	done := false
	for pos > 0 && !done {
		n := int64(tailChunkSize)
		if n > pos {
			n = pos
		}
		pos -= n
		buf := make([]byte, n)
		got := readExactAt(f, buf, pos)
		for i := got - 1; i >= 0; i-- {
			if buf[i] == '\n' {
				found++
				if found == lines {
					start = pos + int64(i) + 1
					done = true
					break
				}
			}
		}
	}
	if !done {
		start = 0
	}
	outLen := end - start
	if outLen <= 0 {
		return ""
	}
	out := make([]byte, outLen)
	got := readExactAt(f, out, start)
	return string(out[:got])
}

func writeTail(out io.Writer, f *os.File, size int64, lines int) {
	text := readTailText(f, size, lines)
	if len(text) > 0 {
		fmt.Fprint(out, text+"\n")
	} else if size > 0 && lines > 0 {
		fmt.Fprint(out, "\n")
	}
}

func followLog(cfg *launcherConfig, f *os.File, initialSt os.FileInfo, out io.Writer) (int, error) {
	sigCh := make(chan os.Signal, 2)
	signalNotify(sigCh)
	defer signalStop(sigCh)
	return followLogLoop(cfg, f, initialSt, out, sigCh, 60*time.Millisecond)
}

func followLogLoop(cfg *launcherConfig, f *os.File, initialSt os.FileInfo, out io.Writer, sigCh <-chan os.Signal, interval time.Duration) (int, error) {
	initialText := readTailText(f, initialSt.Size(), cfg.lines)
	if len(initialText) > 0 {
		fmt.Fprint(out, initialText+"\n")
	} else if initialSt.Size() > 0 && cfg.lines > 0 {
		fmt.Fprint(out, "\n")
	}
	offset := initialSt.Size()
	st := initialSt
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-sigCh:
			f.Close()
			return 0, nil
		case <-ticker.C:
		}
		fi, err := lstatOrNil(cfg.logFile)
		if err != nil {
			return 1, cliErr("cannot inspect service log "+cfg.logFile+": "+errText(err), 1)
		}
		if fi == nil {
			return 1, cliErr("service log missing while following: "+cfg.logFile, 1)
		}
		if err := checkLogStat(cfg.logFile, fi); err != nil {
			return 1, err
		}
		same := true
		if st1, ok1 := fi.Sys().(*syscall.Stat_t); ok1 {
			if st2, ok2 := st.Sys().(*syscall.Stat_t); ok2 {
				same = st1.Dev == st2.Dev && st1.Ino == st2.Ino
			}
		}
		if !same {
			nextFile, nextSt, err := openServiceLogForRead(cfg.logFile)
			if err != nil {
				return 1, err
			}
			f.Close()
			f = nextFile
			st = nextSt
			fi = st
			offset = 0
		}
		if fi.Size() < offset {
			offset = 0
		}
		remaining := fi.Size() - offset
		for remaining > 0 {
			take := remaining
			if take > 65536 {
				take = 65536
			}
			buf := make([]byte, take)
			n, rerr := f.ReadAt(buf, offset)
			if n > 0 {
				_, _ = out.Write(buf[:n])
				offset += int64(n)
				remaining -= int64(n)
			}
			if rerr != nil || n <= 0 {
				break
			}
		}
	}
}

func logsCmd(cfg *launcherConfig, out io.Writer) (int, error) {
	rtFi, err := inspectRuntime(cfg.runtime)
	if err != nil {
		return 1, err
	}
	if rtFi == nil {
		return 1, cliErr("service log missing (runtime missing: "+cfg.runtime+"): "+cfg.logFile, 1)
	}
	if !sameUID(rtFi) {
		return 1, cliErr("runtime dir is not owned by current user: "+cfg.runtime, 1)
	}
	f, st, err := openServiceLogForRead(cfg.logFile)
	if err != nil {
		return 1, err
	}
	if cfg.follow {
		return followLog(cfg, f, st, out)
	}
	defer f.Close()
	writeTail(out, f, st.Size(), cfg.lines)
	return 0, nil
}

func writeJSONPretty(out io.Writer, obj any) {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(obj)
}

func statusJsonBase(cfg *launcherConfig) map[string]any {
	sup := supervisorReadinessFor(cfg)
	return map[string]any{
		"schema": "trich-status/v0", "state": "not-running",
		"running": false, "responsive": nil, "runtime": cfg.runtime,
		"pid": nil, "pidVerified": false, "pidNote": nil,
		"socket": cfg.socket, "tokenFile": cfg.tokenFile,
		"logFile": cfg.logFile, "argvFile": cfg.argvFile,
		"work": nil, "restore": cfg.restoreFile,
		"context": cfg.service.contextId, "argv": []string{},
		"argvSource": nil, "reason": nil, "profile": nil,
		"supervisor": supervisorStatusSummary(sup),
	}
}

func statusJsonCmd(cfg *launcherConfig, out io.Writer, stderr io.Writer) (int, error) {
	obj := statusJsonBase(cfg)
	prof := buildProfileDiagnostics(cfg, stderr)
	obj["profile"] = prof.Summary
	rtFi, err := inspectRuntime(cfg.runtime)
	if err != nil {
		// JS statusJsonCmd doesn't throw on inspectRuntime? inspectRuntime throws on
		// non-directory; main catch prints error. Preserve error.
		return 1, err
	}
	if rtFi == nil {
		obj["reason"] = "runtime missing: " + cfg.runtime
		writeJSONPretty(out, obj)
		return 1, nil
	}
	sockFi, serr := lstatOrNil(cfg.socket)
	if serr != nil {
		return 1, cliErr("cannot inspect context socket: "+errText(serr), 1)
	}
	if sockFi != nil && (sockFi.Mode()&os.ModeSymlink != 0 || sockFi.Mode()&os.ModeSocket == 0) {
		obj["reason"] = "socket path is not a socket: " + cfg.socket
		writeJSONPretty(out, obj)
		return 1, nil
	}
	var probe *probeResult
	if sockFi != nil && sockFi.Mode()&os.ModeSocket != 0 {
		probe = probeService(cfg.socket, HealthProbeMs)
	}
	live := probe != nil && probe.state == "healthy"
	if !live && (probe == nil || probe.state != "unresponsive") {
		obj["reason"] = "socket not answering"
		writeJSONPretty(out, obj)
		return 1, nil
	}
	pid, pidOK := readPidMaybe(cfg.pidFile)
	var pidVal any = nil
	if pidOK {
		pidVal = pid
	}
	pidVerified := false
	pidNote := "unknown"
	if pidOK {
		v := verifyServicePid(pid, cfg)
		if v.ok {
			pidVerified = true
			pidNote = fmt.Sprintf("%d", pid)
		} else {
			pidNote = fmt.Sprintf("%d(unverified: %s)", pid, v.why)
		}
	}
	pidForArgv := 0
	if pidOK {
		pidForArgv = pid
	}
	argv, argvSource := readArgvInfo(cfg, pidForArgv)
	obj["pid"] = pidVal
	obj["pidVerified"] = pidVerified
	obj["pidNote"] = pidNote
	obj["work"] = nil
	if r, ok := findArgValue(argv, "--restore-file"); ok && r != "" {
		obj["restore"] = r
	} else {
		obj["restore"] = cfg.restoreFile
	}
	if c, ok := findArgValue(argv, "--context-id"); ok && c != "" {
		obj["context"] = c
	} else {
		obj["context"] = "ctx"
	}
	obj["argv"] = redactArgv(argv)
	if argvSource == "" {
		obj["argvSource"] = nil
	} else {
		obj["argvSource"] = argvSource
	}
	if !live {
		obj["state"] = "unresponsive"
		obj["running"] = false
		obj["responsive"] = false
		obj["reason"] = fmt.Sprintf("service unresponsive/wedged: socket accepts connections but gave no protocol hello response within %dms", HealthProbeMs)
		writeJSONPretty(out, obj)
		return 2, nil
	}
	obj["state"] = "running"
	obj["running"] = true
	obj["responsive"] = true
	obj["reason"] = nil
	writeJSONPretty(out, obj)
	return 0, nil
}

func statusSupervisorLine(cfg *launcherConfig) string {
	sup := supervisorReadinessFor(cfg)
	if sup.State == "ok" {
		return "present (source=" + sup.Source + ", " + sup.Path + ")"
	}
	why := sup.Reason
	if why == "" {
		why = sup.State
	}
	return "unavailable (source=" + sup.Source + ", " + why + ", expected " + sup.Requested + ")"
}

func statusCmd(cfg *launcherConfig, out io.Writer, stderr io.Writer) (int, error) {
	if cfg.json {
		return statusJsonCmd(cfg, out, stderr)
	}
	prof := buildProfileDiagnostics(cfg, stderr)
	printProfile := func() {
		fmt.Fprintln(out, "  supervisor: "+statusSupervisorLine(cfg))
		fmt.Fprintln(out, "  profile: "+profileStatusSummaryText(prof.Summary))
		for _, text := range prof.Summary.Blockers {
			fmt.Fprintln(out, "  profile fail: "+text)
		}
		for _, text := range prof.Summary.Warnings {
			fmt.Fprintln(out, "  profile warn: "+text)
		}
	}
	rtFi, err := inspectRuntime(cfg.runtime)
	if err != nil {
		return 1, err
	}
	if rtFi == nil {
		fmt.Fprintln(out, "not running (runtime missing: "+cfg.runtime+")")
		printProfile()
		return 1, nil
	}
	sockFi, serr := lstatOrNil(cfg.socket)
	if serr != nil {
		return 1, cliErr("cannot inspect context socket: "+errText(serr), 1)
	}
	if sockFi != nil && (sockFi.Mode()&os.ModeSymlink != 0 || sockFi.Mode()&os.ModeSocket == 0) {
		fmt.Fprintln(out, "not running (socket path is not a socket: "+cfg.socket+")")
		printProfile()
		return 1, nil
	}
	var probe *probeResult
	if sockFi != nil && sockFi.Mode()&os.ModeSocket != 0 {
		probe = probeService(cfg.socket, HealthProbeMs)
	}
	if probe != nil && probe.state == "unresponsive" {
		pid, ok := readPidMaybe(cfg.pidFile)
		if !ok {
			pid = 0
		}
		pidNote := "unknown"
		if pid > 0 {
			pidNote = fmt.Sprintf("%d", pid)
			if v := verifyServicePid(pid, cfg); !v.ok {
				pidNote = fmt.Sprintf("%d(unverified: %s)", pid, v.why)
			}
		}
		fmt.Fprintf(out, "unresponsive/wedged pid=%s runtime=%s socket=%s (socket accepts connections but gave no protocol hello response within %dms; run: trich stop --runtime %s or trich restart --runtime %s)\n",
			pidNote, cfg.runtime, cfg.socket, HealthProbeMs, shellQuote(cfg.runtime), shellQuote(cfg.runtime))
		printProfile()
		return 2, nil
	}
	live := probe != nil && probe.state == "healthy"
	if !live {
		fmt.Fprintln(out, "not running runtime="+cfg.runtime+" socket="+cfg.socket)
		printProfile()
		return 1, nil
	}
	pid, ok := readPidMaybe(cfg.pidFile)
	if !ok {
		pid = 0
	}
	pidNote := "unknown"
	if pid > 0 {
		pidNote = fmt.Sprintf("%d", pid)
		if v := verifyServicePid(pid, cfg); !v.ok {
			pidNote = fmt.Sprintf("%d(unverified: %s)", pid, v.why)
		}
	}
	argv := readArgv(cfg, pid)
	work := "-"
	restore := cfg.restoreFile
	if r, ok := findArgValue(argv, "--restore-file"); ok && r != "" {
		restore = r
	}
	context := "ctx"
	if c, ok := findArgValue(argv, "--context-id"); ok && c != "" {
		context = c
	}
	fmt.Fprintf(out, "running pid=%s runtime=%s socket=%s token-file=%s log=%s work=%s restore=%s context=%s\n",
		pidNote, cfg.runtime, cfg.socket, cfg.tokenFile, cfg.logFile, work, restore, context)
	redacted := redactArgv(argv)
	quoted := make([]string, 0, len(redacted))
	for _, a := range redacted {
		quoted = append(quoted, shellQuote(a))
	}
	fmt.Fprintln(out, "  argv: "+strings.Join(quoted, " "))
	printProfile()
	return 0, nil
}

type reuseInfo struct {
	live  bool
	probe *probeResult
}

func serviceReuseProbe(cfg *launcherConfig) *reuseInfo {
	fi, err := lstatOrNil(cfg.runtime)
	if err != nil || fi == nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return &reuseInfo{}
	}
	sockFi, err := lstatOrNil(cfg.socket)
	if err == nil && sockFi != nil && sockFi.Mode()&os.ModeSocket != 0 {
		probe := probeService(cfg.socket, HealthProbeMs)
		if probeIsLive(probe) {
			return &reuseInfo{live: true, probe: probe}
		}
	}
	if pid, ok := readPidMaybe(cfg.pidFile); ok && verifyServicePid(pid, cfg).ok {
		return &reuseInfo{live: true, probe: nil}
	}
	return &reuseInfo{}
}

func runLauncher(cfg *launcherConfig, state *launcherState, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	isRestart := cfg.cmd == "restart" || cfg.internalRestart
	switch cfg.cmd {
	case "status":
		return statusCmd(cfg, stdout, stderr)
	case "logs":
		return logsCmd(cfg, stdout)
	case "doctor":
		return doctorCmd(cfg, stdout, stderr)
	case "stop":
		return stopCmd(cfg, func(line string) { fmt.Fprintln(stdout, line) }, "warn", stderr, state)
	}
	if cfg.generationError != "" {
		return 1, cliErr(cfg.generationError, 1)
	}
	if cfg.generationNote != "" {
		stderrLine(stderr)(cfg.generationNote)
	}
	if err := requireLaunchGlobalInit(cfg); err != nil {
		return 2, err
	}
	if err := requireLaunchProfileInit(cfg); err != nil {
		return 2, err
	}
	state.timingLog("cli_ready", "")
	if err := ensureWayland(cfg.env); err != nil {
		return 1, err
	}
	state.timingLog("wayland_check", "")
	build, err := buildHost(cfg, state)
	if err != nil {
		return 1, err
	}
	state.timingLog("build_host", fmt.Sprintf("rebuilt=%d reason=%s", boolInt(build.rebuilt), jsonString(build.why)))

	var reuseCh chan *reuseInfo
	if !isRestart {
		reuseCh = make(chan *reuseInfo, 1)
		go func() { reuseCh <- serviceReuseProbe(cfg) }()
	}
	launchProfile, err := loadLaunchProfileState(cfg, stderr)
	if err != nil {
		return 1, err
	}
	state.timingLog("profile_state", "")
	if err := configureMountsExtra(cfg, launchProfile.mounts); err != nil {
		return 1, err
	}
	state.timingLog("mounts_config", "")
	reuse := &reuseInfo{}
	if reuseCh != nil {
		reuse = <-reuseCh
	}
	state.timingLog("service_probe", fmt.Sprintf("live=%d", boolInt(reuse.live)))
	if isRestart || !reuse.live {
		if err := servicePreflight(cfg); err != nil {
			return 1, err
		}
	}
	state.timingLog("service_preflight", "")
	if err := prepareRuntime(cfg.runtime); err != nil {
		return 1, err
	}
	state.timingLog("runtime_prepare", "")
	if isRestart {
		if cfg.internalRestart {
			stderrLine(stderr)(fmt.Sprintf("host requested restart (exit %d); auto-saving restore and restarting service", HostRestartExitCode))
		}
		if _, err := stopCmd(cfg, stderrLine(stderr), "abort", stderr, state); err != nil {
			return 1, err
		}
		state.timingLog("restart_stop", "")
	}
	var cachedProbe *probeResult
	if !isRestart && reuse.probe != nil && reuse.probe.state == "healthy" {
		cachedProbe = reuse.probe
	}
	reloadProfile := isRestart
	return launchLoop(cfg, state, launchProfile, reloadProfile, cachedProbe, stdout, stderr)
}

/* Re-exec the launcher binary on in-app Restart instead of looping in the
 * already-running process. That makes Restart take the same launch path as a
 * fresh `trich` invocation: init.json/global-init safety checks, host/service
 * rebuild/preflight, fresh log flags and profile state. The process image is
 * replaced, so all args/env and cwd are preserved. */
var launcherExecSelf = syscall.Exec

func launcherSelfPath() string {
	exe, err := os.Executable()
	candidates := []string{}
	if err == nil && exe != "" {
		candidates = append(candidates, exe)
		if strings.HasSuffix(exe, " (deleted)") {
			candidates = append(candidates, strings.TrimSuffix(exe, " (deleted)"))
		}
	}
	if len(os.Args) > 0 && strings.Contains(os.Args[0], "/") {
		if abs, aerr := filepath.Abs(os.Args[0]); aerr == nil {
			candidates = append(candidates, abs)
		}
	}
	for _, path := range candidates {
		if fi, serr := os.Stat(path); serr == nil && fi.Mode().IsRegular() {
			return path
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

func launcherRestartPath() string {
	return launcherRestartPathFor(launcherSelfPath())
}

func launcherRestartPathFor(self string) string {
	if self == "" {
		return ""
	}
	root := ""
	if _, _, r, ok := generationFromExe(self); ok {
		root = r
	} else {
		abs := absClean(self)
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		buildDir := filepath.Dir(abs)
		logicDir := filepath.Dir(buildDir)
		if filepath.Base(logicDir) == "logic-go" {
			root = filepath.Dir(logicDir)
		}
	}
	// Restart re-execs the active published generation when present, so a
	// completed merge-build is picked up without a fresh external invocation.
	// While a newer build is still staging, active remains the previous
	// complete pair and Restart keeps working against it.
	if root != "" {
		if active := activeGenerationLauncher(root); active != "" {
			return active
		}
	}
	return self
}

func reexecLauncher() error {
	exe := launcherRestartPath()
	if exe == "" {
		return cliErr("cannot locate launcher binary for Restart", 1)
	}
	argv := append([]string{}, os.Args...)
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, InternalRestartEnv+"=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, InternalRestartEnv+"=1")
	if err := launcherExecSelf(exe, argv, env); err != nil {
		return cliErr("cannot re-exec launcher for Restart: "+err.Error(), 1)
	}
	return nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func launchLoop(cfg *launcherConfig, state *launcherState, launchProfile *launchProfileState, reloadProfile bool, cachedProbe *probeResult, stdout, stderr io.Writer) (int, error) {
	defer removeProfileConfigFile(cfg, stderr)
	for {
		if reloadProfile {
			var err error
			launchProfile, err = loadLaunchProfileState(cfg, stderr)
			if err != nil {
				return 1, err
			}
			state.timingLog("profile_reload", "")
		}
		reloadProfile = false
		savedWindow := launchProfile.window
		savedZoom := launchProfile.zoom
		prepareProfileConfig(cfg, launchProfile, stderr)
		state.timingLog("profile_config", "")
		res, err := ensureService(cfg, cachedProbe, state, stderr)
		if err != nil {
			return 1, err
		}
		cachedProbe = nil
		state.timingLog("service_ready", fmt.Sprintf("started=%d", boolInt(res.started)))
		if res.started {
			stderrLine(stderr)(fmt.Sprintf("started service pid=%d socket=%s log=%s", res.pid, cfg.socket, cfg.logFile))
		} else {
			pidText := "unknown"
			if res.pid > 0 {
				pidText = fmt.Sprintf("%d", res.pid)
			}
			stderrLine(stderr)("reusing service pid=" + pidText + " socket=" + cfg.socket)
		}
		if err := writeLaunchMountsConfig(cfg); err != nil {
			return 1, err
		}
		state.timingLog("mounts_config", "")
		if cfg.open == "top" {
			if err := openTopOnService(cfg); err != nil {
				return 1, err
			}
		}
		if cfg.profileText != nil {
			if err := writeProfileConfigFile(cfg, state); err != nil {
				return 1, err
			}
		}
		state.timingLog("profile_config_write", "")
		saveWindow := hostShouldSaveWindow(cfg)
		bridgeFile := filepath.Join(cfg.runtime, fmt.Sprintf("window-state.%d.json", os.Getpid()))
		bridgePath := &bridgeFile
		removeBridgeFile(*bridgePath, stderr)
		seed := seedWindowStateBridge(*bridgePath, savedWindow, stderr)
		hostArgs := buildHostArgs(cfg, savedWindow, savedZoom, bridgePath)
		if histFile := profileHistoryFileArg(cfg, launchProfile); histFile != "" {
			hostArgs = append(hostArgs, "--history-file", histFile)
		}
		state.timingLog("host_spawn", "")
		code := 1
		hostCode, hostErr := runHost(cfg, hostArgs, os.Stdin, stdout, stderr, state)
		if hostErr == nil {
			code = hostCode
		}
		if saveWindow {
			syncWindowStateBridge(cfg, *bridgePath, code, launchProfile, seed, stderr)
		} else {
			removeBridgeFile(*bridgePath, stderr)
		}
		if hostErr != nil {
			return 1, hostErr
		}
		state.timingLog("host_exit", fmt.Sprintf("code=%d", code))
		if code != HostRestartExitCode {
			return code, nil
		}
		/* Do not stop the service or loop in this process: re-exec the
		 * on-disk launcher so Restart runs the full launch checks/build/
		 * preflight path (including init.json and global-init validation)
		 * and picks up any rebuilt launcher/host binaries and log defaults.
		 * The new process stops the old service after validation. */
		removeProfileConfigFile(cfg, stderr)
		if err := reexecLauncher(); err != nil {
			return 1, err
		}
		return 1, nil
	}
}

var _ = errors.Is
