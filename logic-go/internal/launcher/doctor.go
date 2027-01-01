package launcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

func regularOwnedIssue(path, label string) string {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		return "cannot inspect " + label + " path " + path + ": " + errnoCode(err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "refusing non-regular " + label + " path: " + path
	}
	if !sameUID(fi) {
		return label + " is not owned by current user: " + path
	}
	return ""
}

type doctorLine struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

type doctorNodeInfo struct {
	Required    bool   `json:"required"`
	DailyPath   string `json:"dailyPath"`
	DevTestOnly bool   `json:"devTestOnly"`
	Note        string `json:"note"`
}

type doctorJSONResult struct {
	Schema       string             `json:"schema"`
	Status       string             `json:"status"`
	OK           bool               `json:"ok"`
	Blockers     []string           `json:"blockers"`
	Warnings     []string           `json:"warnings"`
	NextSteps    []string           `json:"nextSteps"`
	Lines        []doctorLine       `json:"lines"`
	Node         doctorNodeInfo     `json:"node"`
	CacheHygiene cacheHygieneReport `json:"cacheHygiene"`
	Profile      *profileSummary    `json:"profile"`
}

func doctorNodeInfoValue() doctorNodeInfo {
	return doctorNodeInfo{
		Required:    false,
		DailyPath:   "go",
		DevTestOnly: true,
		Note:        "Node is not required for bin/trich, trich-service, trich-host, or bin/trich-opencode; dev/test scripts and JS oracle only",
	}
}

func doctorCmd(cfg *launcherConfig, stdout, stderr io.Writer) (int, error) {
	blockers := []string{}
	warnings := []string{}
	nextSteps := []string{}
	lines := []doctorLine{}
	add := func(level, text string) { lines = append(lines, doctorLine{Level: level, Text: text}) }
	addNext := func(text string) {
		for _, s := range nextSteps {
			if s == text {
				return
			}
		}
		nextSteps = append(nextSteps, text)
	}
	if cfg.generationError != "" {
		blockers = append(blockers, cfg.generationError)
		add("fail", "build generations: "+cfg.generationError)
		addNext("run bin/trich-merge-build in the dev container")
	} else if cfg.generationDir != "" {
		add("ok", "build generation: active "+cfg.generationID+" ("+cfg.generationDir+")")
		if cfg.generationNote != "" {
			warnings = append(warnings, cfg.generationNote)
			add("warn", cfg.generationNote)
		}
	}
	svcBuild := serviceBinaryRebuild(cfg)
	goBin, goWhy := findGoToolchain(cfg.env)
	if cfg.generationDir != "" {
		// Published generations are complete pairs selected independently of
		// source mtimes; source drift is reported by trich-build --check.
		add("ok", "service binary: generation ("+cfg.serviceBin+")")
		add("ok", "host binary: generation ("+cfg.hostBin+")")
		if goBin == "" {
			add("ok", "Go toolchain: not needed with a published build generation")
		} else {
			add("ok", "Go toolchain: ok ("+goBin+")")
		}
	} else if !svcBuild.rebuild {
		add("ok", "service binary: fresh ("+cfg.serviceBin+")")
	} else if goBin != "" {
		warnings = append(warnings, "service binary "+svcBuild.why)
		add("warn", "service binary is stale/missing ("+svcBuild.why+"); build needed: "+ServiceBuildCmd)
		addNext("build the service: " + ServiceBuildCmd)
	} else {
		blockers = append(blockers, "service binary "+svcBuild.why+"; "+goWhy)
		add("fail", "service binary is stale/missing ("+svcBuild.why+"); "+goWhy+"; build with: "+ServiceBuildCmd)
		addNext("build the service where Go is available: " + ServiceBuildCmd + " (or set GO=/path/to/go)")
	}
	if cfg.generationDir == "" {
		if goBin != "" {
			add("ok", "Go toolchain: ok ("+goBin+")")
		} else if svcBuild.rebuild {
			add("fail", "Go toolchain: unavailable ("+goWhy+")")
		} else {
			warnings = append(warnings, "Go toolchain unavailable: "+goWhy)
			add("warn", "Go toolchain: unavailable ("+goWhy+"); not needed while the service binary is fresh")
		}
		hostBuild := hostBuildRequired(cfg)
		if !hostBuild.rebuild {
			add("ok", "host binary: fresh ("+cfg.hostBin+")")
		} else {
			tooling := hostBuildTooling(cfg)
			if tooling.ok {
				warnings = append(warnings, "host binary "+hostBuild.why)
				add("warn", "host binary is stale/missing ("+hostBuild.why+"); build needed: "+HostBuildCmd)
				addNext("build the host: " + HostBuildCmd)
			} else {
				blockers = append(blockers, "host binary "+hostBuild.why+"; "+tooling.why)
				add("fail", "host binary is stale/missing ("+hostBuild.why+"); cannot run "+HostBuildCmd+" ("+tooling.why+")")
				addNext("build the host in the dev container: " + HostBuildCmd)
			}
		}
	}
	nodeInfo := doctorNodeInfoValue()
	add("ok", "Node: not required for the daily path (Go launcher/service/host/trich-opencode); dev/test scripts and JS oracle only")
	requestedRuntimeKind := "auto"
	if cfg.service.opencodeRuntimeKind != nil && *cfg.service.opencodeRuntimeKind != "" {
		requestedRuntimeKind = *cfg.service.opencodeRuntimeKind
	}
	containerImage := "trich-code"
	if cfg.service.opencodeImage != nil && *cfg.service.opencodeImage != "" {
		containerImage = *cfg.service.opencodeImage
	}
	dockerBin := findExecutableOnPath("docker", cfg.env)
	podmanBin := findExecutableOnPath("podman", cfg.env)
	runtimeKind := ""
	runtimeBin := ""
	if requestedRuntimeKind == "auto" {
		if dockerBin != "" {
			runtimeKind = "docker"
			runtimeBin = dockerBin
		} else if podmanBin != "" {
			runtimeKind = "podman"
			runtimeBin = podmanBin
		}
	} else {
		if requestedRuntimeKind == "docker" {
			runtimeBin = dockerBin
		} else {
			runtimeBin = podmanBin
		}
		if runtimeBin != "" {
			runtimeKind = requestedRuntimeKind
		}
	}
	sup := supervisorReadinessFor(cfg)
	if sup.State == "ok" {
		add("ok", "container supervisor: present (source="+sup.Source+", "+sup.Path+")")
	} else {
		why := sup.Reason
		if why == "" {
			why = sup.State
		}
		warnings = append(warnings, "container supervisor unavailable ("+sup.Source+"): "+why)
		add("warn", "container supervisor: unavailable (source="+sup.Source+", path="+sup.Requested+", "+why+"); Code sessions will report supervisor_unavailable until the helper is restored")
		addNext("restore the trich-opencode helper (" + sup.Requested + ") or pass a valid --opencode-supervisor PATH")
	}
	if runtimeKind != "" {
		add("ok", "container runtime: "+runtimeKind+" ("+runtimeBin+")")
	} else if requestedRuntimeKind == "auto" {
		warnings = append(warnings, "container runtime unavailable: neither docker nor podman found on PATH")
		add("warn", "container runtime: unavailable (neither docker nor podman found on PATH); install docker or podman, or pass --opencode-runtime-kind docker|podman")
		addNext("install/provide docker or podman on PATH to run opencode in a container (or pass --opencode-runtime-kind docker|podman)")
	} else {
		warnings = append(warnings, "container runtime unavailable: "+requestedRuntimeKind+" not found on PATH")
		add("warn", "container runtime: "+requestedRuntimeKind+" not found on PATH; install/provide "+requestedRuntimeKind+" or pass --opencode-runtime-kind auto|docker|podman")
		addNext("install/provide " + requestedRuntimeKind + " on PATH or pass --opencode-runtime-kind auto|docker|podman")
	}
	ocEnsure := ""
	ocCandidates := []string{
		filepath.Join(cfg.repoRoot, "bin", "oc-ensure"),
		filepath.Join(cfg.root, "bin", "oc-ensure"),
	}
	for _, candidate := range ocCandidates {
		if ocEnsure == "" && executableFile(candidate) {
			ocEnsure = candidate
		}
	}
	if ocEnsure != "" {
		add("ok", "container image helper: present ("+ocEnsure+")")
	} else {
		warnings = append(warnings, "container image helper missing: bin/oc-ensure")
		add("warn", "container image helper: missing (expected bin/oc-ensure); build image with: bin/oc-ensure")
		addNext("build the trich-code image: bin/oc-ensure (or " + runtimeKind + " build -f docker/opencode/Dockerfile -t " + containerImage + " .")
	}
	if runtimeKind != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := exec.CommandContext(ctx, runtimeBin, "image", "inspect", containerImage)
		cmd.Env = envSlice(cfg.env)
		var outb strings.Builder
		cmd.Stdout = &limitedWriter{w: &outb, max: 64 * 1024}
		cmd.Stderr = &limitedWriter{w: &outb, max: 64 * 1024}
		err := cmd.Run()
		timedOut := ctx.Err() == context.DeadlineExceeded
		cancel()
		if err == nil && !timedOut {
			add("ok", "container image: present ("+containerImage+" via "+runtimeKind+")")
		} else {
			why := "inspect failed"
			if timedOut {
				why = "timed out"
			} else if err != nil {
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
						why = "terminated by " + signalName(ws.Signal())
					} else {
						why = fmt.Sprintf("exit %d", ee.ExitCode())
					}
				} else {
					why = errnoCode(err)
				}
			}
			warnings = append(warnings, "container image "+containerImage+" not confirmed via "+runtimeKind+": "+why)
			add("warn", "container image: "+containerImage+" not confirmed via "+runtimeKind+" ("+why+"); build with: bin/oc-ensure (or "+runtimeKind+" build -f docker/opencode/Dockerfile -t "+containerImage+" .)")
			addNext("build the trich-code image: bin/oc-ensure (or " + runtimeKind + " build -f docker/opencode/Dockerfile -t " + containerImage + " .")
		}
	} else {
		add("info", "container image: not inspected (no container runtime available; default: "+containerImage+")")
	}

	rtFi, rtErr := lstatOrNil(cfg.runtime)
	if rtErr != nil {
		blockers = append(blockers, "cannot inspect runtime path "+cfg.runtime+": "+errText(rtErr))
		add("fail", "runtime: blocked (cannot inspect runtime path "+cfg.runtime+": "+errText(rtErr)+")")
		addNext("fix or move the runtime path: " + cfg.runtime)
		rtFi = nil
		// Mark unavailable by setting a sentinel below.
	} else if rtFi == nil {
		add("info", "runtime: absent ("+cfg.runtime+"); created on first launch")
	} else if rtFi.Mode()&os.ModeSymlink != 0 || !rtFi.IsDir() {
		blockers = append(blockers, "runtime path is not a directory: "+cfg.runtime)
		add("fail", "runtime: blocked (runtime path is not a directory: "+cfg.runtime+")")
		addNext("fix or move the runtime path: " + cfg.runtime)
	} else if !sameUID(rtFi) {
		blockers = append(blockers, "runtime dir is not owned by current user: "+cfg.runtime)
		add("fail", "runtime: blocked (runtime dir is not owned by current user: "+cfg.runtime+")")
		addNext("fix ownership of the runtime dir or use another --runtime: " + cfg.runtime)
	} else {
		if rtFi.Mode().Perm() != 0o700 {
			warnings = append(warnings, "runtime dir mode is not 0700: "+cfg.runtime)
			add("warn", fmt.Sprintf("runtime: directory mode %04o (launcher will set 0700): %s", rtFi.Mode().Perm(), cfg.runtime))
		}
		sockFi, serr := lstatOrNil(cfg.socket)
		var sockProbe *probeResult
		if serr == nil && sockFi != nil && sockFi.Mode()&os.ModeSocket != 0 {
			sockProbe = probeService(cfg.socket, HealthProbeMs)
		}
		if sockFi != nil && (sockFi.Mode()&os.ModeSymlink != 0 || sockFi.Mode()&os.ModeSocket == 0) {
			blockers = append(blockers, "refusing non-socket path at context socket: "+cfg.socket)
			add("fail", "runtime: blocked (socket path is not a socket: "+cfg.socket+")")
			addNext("fix or move the non-socket path: " + cfg.socket)
		} else if sockProbe != nil && sockProbe.state == "unresponsive" {
			pidNote := "unknown"
			if pid, ok := readPidMaybe(cfg.pidFile); ok {
				if v := verifyServicePid(pid, cfg); v.ok {
					pidNote = fmt.Sprintf("%d", pid)
				} else {
					pidNote = fmt.Sprintf("%d (unverified: %s)", pid, v.why)
				}
			}
			blockers = append(blockers, fmt.Sprintf("service unresponsive/wedged: socket accepts connections but gave no protocol hello response within %dms", HealthProbeMs))
			add("fail", fmt.Sprintf("runtime: unresponsive/wedged (socket accepts connections but gave no protocol hello response within %dms; pid=%s)", HealthProbeMs, pidNote))
			addNext("restart the unresponsive/wedged service: ./bin/trich restart --runtime " + shellQuote(cfg.runtime) + " (or stop then launch)")
		} else if sockProbe != nil && sockProbe.state == "healthy" {
			tokWhy := tokenAttachIssue(cfg)
			if tokWhy != "" {
				blockers = append(blockers, "runtime live but token unsafe: "+tokWhy)
				add("fail", "runtime: live but token unsafe ("+tokWhy+")")
				addNext("stop/restart to regenerate a safe token: ./bin/trich stop --runtime " + shellQuote(cfg.runtime))
			}
			pid, pidOK := readPidMaybe(cfg.pidFile)
			pidNote := "unknown"
			pidVerifiedOK := false
			if pidOK {
				v := verifyServicePid(pid, cfg)
				if v.ok {
					pidNote = fmt.Sprintf("%d", pid)
					pidVerifiedOK = true
				} else {
					pidNote = fmt.Sprintf("%d (unverified: %s)", pid, v.why)
					warnings = append(warnings, "live service pid unverified: "+v.why)
					add("warn", "runtime: live pid="+pidNote+" (pid unverified: "+v.why+")")
				}
			} else {
				warnings = append(warnings, "live service pid file missing/invalid: "+cfg.pidFile)
				add("warn", "runtime: live pid=unknown (service pid file missing/invalid: "+cfg.pidFile+")")
			}
			if tokWhy == "" && pidOK && pidVerifiedOK {
				add("ok", "runtime: live pid="+pidNote+" socket="+cfg.socket)
			}
			logIssue := regularOwnedIssue(cfg.logFile, "service log")
			if logIssue != "" {
				warnings = append(warnings, "service log unsafe: "+logIssue)
				add("warn", "runtime: service log unsafe ("+logIssue+"); logs command unavailable")
			} else if logFi, lerr := os.Lstat(cfg.logFile); lerr == nil && logFi.Mode().Perm()&0o077 != 0 {
				warnings = append(warnings, "service log mode allows group/other access: "+cfg.logFile)
				add("warn", "runtime: service log permissions allow group/other access (logs command refuses it): "+cfg.logFile)
			}
		} else {
			tokFi, _ := lstatOrNil(cfg.tokenFile)
			pidFi, _ := lstatOrNil(cfg.pidFile)
			argvFi, _ := lstatOrNil(cfg.argvFile)
			logFi, _ := lstatOrNil(cfg.logFile)
			stalePresent := sockFi != nil || tokFi != nil || pidFi != nil || argvFi != nil
			if !stalePresent {
				add("info", "runtime: absent (empty runtime dir: "+cfg.runtime+")")
			} else {
				unsafe := []string{}
				if sockFi != nil && !sameUID(sockFi) {
					unsafe = append(unsafe, "context socket not owned by current user: "+cfg.socket)
				}
				for _, item := range []struct{ path, label, kind string }{
					{cfg.tokenFile, "token", "token"},
					{cfg.pidFile, "service pid", "pid"},
					{cfg.argvFile, "service argv", "argv"},
				} {
					issue := regularOwnedIssue(item.path, item.label)
					if issue != "" {
						unsafe = append(unsafe, issue)
					} else if fi, err := os.Lstat(item.path); err == nil && item.kind == "token" && fi.Mode().Perm()&0o077 != 0 {
						warnings = append(warnings, "stale token mode allows group/other access: "+item.path)
						add("warn", "runtime: stale token permissions allow group/other access: "+item.path)
					}
				}
				logIssue := regularOwnedIssue(cfg.logFile, "service log")
				if logIssue != "" {
					unsafe = append(unsafe, logIssue)
				} else if logFi != nil && logFi.Mode().Perm()&0o077 != 0 {
					warnings = append(warnings, "service log mode allows group/other access: "+cfg.logFile)
					add("warn", "runtime: service log permissions allow group/other access (logs command refuses it): "+cfg.logFile)
				}
				if pid, ok := readPidMaybe(cfg.pidFile); ok && verifyServicePid(pid, cfg).ok {
					unsafe = append(unsafe, fmt.Sprintf("service pid %d is alive but socket %s is not answering; refusing to replace it", pid, cfg.socket))
				}
				if len(unsafe) > 0 {
					for _, issue := range unsafe {
						blockers = append(blockers, issue)
					}
					add("fail", "runtime: stale but unsafe ("+strings.Join(unsafe, "; ")+")")
					addNext("inspect/fix runtime state under: " + cfg.runtime)
				} else {
					warnings = append(warnings, "stale runtime artifacts in "+cfg.runtime)
					add("warn", "runtime: stale artifacts in "+cfg.runtime+" (cleanable: ./bin/trich stop --runtime "+shellQuote(cfg.runtime)+")")
					addNext("clean stale runtime state: ./bin/trich stop --runtime " + shellQuote(cfg.runtime))
				}
			}
		}
	}

	prof := buildProfileDiagnostics(cfg, stderr)
	for _, line := range prof.Lines {
		add(line.level, line.text)
	}
	for _, text := range prof.Blockers {
		found := false
		for _, b := range blockers {
			if b == text {
				found = true
			}
		}
		if !found {
			blockers = append(blockers, text)
		}
	}
	for _, text := range prof.Warnings {
		found := false
		for _, w := range warnings {
			if w == text {
				found = true
			}
		}
		if !found {
			warnings = append(warnings, text)
		}
	}
	for _, step := range prof.NextSteps {
		addNext(step)
	}
	wl := waylandCheck(cfg.env)
	if wl.ok {
		add("ok", "Wayland display: ok ("+wl.path+")")
	} else {
		warnings = append(warnings, "Wayland display unavailable: "+wl.why)
		add("warn", "Wayland display: unavailable ("+wl.why+"); headless: host launch unavailable (status/logs/doctor/stop work)")
		addNext("run from a Wayland session with WAYLAND_DISPLAY and XDG_RUNTIME_DIR set to launch the host")
	}
	hygiene := buildCacheHygiene(cfg)
	for _, line := range hygiene.Lines {
		add(line.level, line.text)
	}
	for _, warning := range hygiene.Warnings {
		if !containsString(warnings, warning) {
			warnings = append(warnings, warning)
			add("warn", warning)
		}
	}
	if len(blockers) == 0 {
		addNext("launch: ./bin/trich --runtime " + shellQuote(cfg.runtime))
	}
	status := "ok"
	if len(blockers) > 0 {
		status = "blocked"
	}
	if cfg.json {
		result := doctorJSONResult{
			Schema:       "trich-doctor/v0",
			Status:       status,
			OK:           len(blockers) == 0,
			Blockers:     append([]string{}, blockers...),
			Warnings:     append([]string{}, warnings...),
			NextSteps:    append([]string{}, nextSteps...),
			Lines:        append([]doctorLine{}, lines...),
			Node:         nodeInfo,
			CacheHygiene: hygiene,
			Profile:      prof.Summary,
		}
		writeJSONPretty(stdout, result)
		if len(blockers) > 0 {
			return 1, nil
		}
		return 0, nil
	}
	humanLines := make([]string, 0, len(lines))
	for _, line := range lines {
		humanLines = append(humanLines, "["+line.Level+"] "+line.Text)
	}
	fmt.Fprintln(stdout, strings.Join(humanLines, "\n"))
	fmt.Fprintln(stdout, "next steps:")
	for _, step := range nextSteps {
		fmt.Fprintln(stdout, "  - "+step)
	}
	fmt.Fprintf(stdout, "doctor: %s (blockers=%d, warnings=%d)\n", status, len(blockers), len(warnings))
	if len(blockers) > 0 {
		return 1, nil
	}
	return 0, nil
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

const (
	cacheSessionCatalogFile       = "code-sessions-catalog.sqlite"
	cacheWorkspaceFTSFile         = "workspace-search-fts.sqlite"
	cacheHygieneMaxScanNames      = 2048
	cacheHygieneMaxReportEntries  = 64
	cacheHygieneMaxBackupBuffers  = 128
	cacheHygieneMaxBackupDirNames = 64
	cacheHygieneMaxBackupFiles    = 512
)

type cacheHygieneEntry struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

type cacheHygieneCategory struct {
	Path      string              `json:"path"`
	Kind      string              `json:"kind"`
	State     string              `json:"state"`
	Present   bool                `json:"present"`
	Count     int                 `json:"count"`
	Bytes     int64               `json:"bytes"`
	Truncated bool                `json:"truncated"`
	Issue     any                 `json:"issue"`
	Entries   []cacheHygieneEntry `json:"entries"`
}

type cacheHygieneReport struct {
	ReadOnly            bool                 `json:"readOnly"`
	ContentRead         bool                 `json:"contentRead"`
	RuntimeDir          string               `json:"runtimeDir"`
	TotalFiles          int                  `json:"totalFiles"`
	TotalBytes          int64                `json:"totalBytes"`
	CodeSessionsCatalog cacheHygieneCategory `json:"codeSessionsCatalog"`
	SymbolCache         cacheHygieneCategory `json:"symbolCache"`
	WorkspaceSearchFTS  cacheHygieneCategory `json:"workspaceSearchFts"`
	OpencodeBackups     cacheHygieneCategory `json:"opencodeBackups"`
	Warnings            []string             `json:"warnings"`
	Lines               []diagLine           `json:"-"`
}

func newCacheCategory(path, kind string) cacheHygieneCategory {
	return cacheHygieneCategory{
		Path: path, Kind: kind, State: "absent", Entries: []cacheHygieneEntry{},
	}
}

func cacheIssueText(v any) string {
	s, _ := v.(string)
	return s
}

func readDirNamesBounded(dir string, limit int) ([]string, bool, string) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false, errnoCode(err)
	}
	defer f.Close()
	names := []string{}
	truncated := false
	issue := ""
	if limit <= 0 {
		limit = 1
	}
readLoop:
	for {
		batch, err := f.Readdirnames(64)
		for i, name := range batch {
			if len(names) >= limit {
				truncated = true
				break readLoop
			}
			names = append(names, name)
			if len(names) >= limit && i+1 < len(batch) {
				truncated = true
				break readLoop
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			issue = errnoCode(err)
			break
		}
		if len(names) >= limit {
			more, perr := f.Readdirnames(1)
			if len(more) > 0 {
				truncated = true
			}
			if perr != nil && perr != io.EOF {
				issue = errnoCode(perr)
			}
			break
		}
		if len(batch) == 0 {
			break
		}
	}
	return names, truncated, issue
}

type cacheRootState struct {
	state string
	issue string
}

func inspectCacheRootState(path string) cacheRootState {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cacheRootState{state: "absent"}
		}
		return cacheRootState{state: "unreadable", issue: errnoCode(err)}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return cacheRootState{state: "unsafe", issue: "runtime path is a symlink"}
	}
	if !fi.IsDir() {
		return cacheRootState{state: "unsafe", issue: "runtime path is not a directory"}
	}
	if !sameUID(fi) {
		return cacheRootState{state: "unsafe", issue: "runtime directory is not owned by current user"}
	}
	return cacheRootState{state: "ok"}
}

func inspectCacheFileCategory(path, kind string) cacheHygieneCategory {
	cat := newCacheCategory(path, kind)
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cat
		}
		cat.State = "unreadable"
		cat.Issue = errnoCode(err)
		return cat
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		cat.State = "unsafe"
		cat.Issue = "refusing symlink cache file"
		return cat
	}
	if !fi.Mode().IsRegular() {
		cat.State = "unsafe"
		cat.Issue = "cache path is not a regular file"
		return cat
	}
	cat.State = "present"
	cat.Present = true
	cat.Count = 1
	cat.Bytes = fi.Size()
	cat.Entries = []cacheHygieneEntry{{Name: filepath.Base(path), Bytes: fi.Size()}}
	return cat
}

func runtimeCacheFileCategory(runtimeRoot string, root cacheRootState, rel, kind string) cacheHygieneCategory {
	path := filepath.Join(runtimeRoot, rel)
	if root.state == "absent" {
		return newCacheCategory(path, kind)
	}
	if root.state != "ok" {
		cat := newCacheCategory(path, kind)
		cat.State = root.state
		if root.issue != "" {
			cat.Issue = root.issue
		}
		return cat
	}
	return inspectCacheFileCategory(path, kind)
}

func cacheDirRoot(path, kind string) (cacheHygieneCategory, bool) {
	cat := newCacheCategory(path, kind)
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cat, false
		}
		cat.State = "unreadable"
		cat.Issue = errnoCode(err)
		return cat, false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		cat.State = "unsafe"
		cat.Issue = "refusing symlink cache directory"
		return cat, false
	}
	if !fi.IsDir() {
		cat.State = "unsafe"
		cat.Issue = "cache path is not a directory"
		return cat, false
	}
	if !sameUID(fi) {
		cat.State = "unsafe"
		cat.Issue = "cache directory is not owned by current user"
		return cat, false
	}
	cat.State = "present"
	cat.Present = true
	return cat, true
}

func addCacheEntry(cat *cacheHygieneCategory, name string, size int64) {
	cat.Count++
	cat.Bytes += size
	if len(cat.Entries) < cacheHygieneMaxReportEntries {
		cat.Entries = append(cat.Entries, cacheHygieneEntry{Name: name, Bytes: size})
	} else {
		cat.Truncated = true
	}
}

func setCacheIssue(cat *cacheHygieneCategory, issue string) {
	if issue == "" {
		return
	}
	if cacheIssueText(cat.Issue) == "" {
		cat.Issue = issue
	}
}

func symbolCacheDirForDoctor(env map[string]string) (string, string, string) {
	if x := strings.TrimSpace(env["XDG_CACHE_HOME"]); x != "" {
		if !filepath.IsAbs(x) {
			return "", "unavailable", "XDG_CACHE_HOME is not an absolute path"
		}
		return filepath.Join(x, "trich", "symbols"), "", ""
	}
	home := strings.TrimSpace(env["HOME"])
	if home == "" || !filepath.IsAbs(home) {
		return "", "unavailable", "HOME is unset or not an absolute path"
	}
	return filepath.Join(home, ".cache", "trich", "symbols"), "", ""
}

func inspectSymbolCacheCategory(env map[string]string) cacheHygieneCategory {
	dir, state, issue := symbolCacheDirForDoctor(env)
	if state != "" {
		cat := newCacheCategory(dir, "dir")
		cat.State = state
		cat.Issue = issue
		return cat
	}
	cat, ok := cacheDirRoot(dir, "dir")
	if !ok {
		return cat
	}
	names, truncated, readIssue := readDirNamesBounded(dir, cacheHygieneMaxScanNames)
	cat.Truncated = cat.Truncated || truncated
	if readIssue != "" {
		cat.State = "unreadable"
		cat.Present = false
		cat.Issue = readIssue
		return cat
	}
	sort.Strings(names)
	for _, name := range names {
		if !strings.HasSuffix(name, ".db") {
			continue
		}
		p := filepath.Join(dir, name)
		fi, err := os.Lstat(p)
		if err != nil {
			if !os.IsNotExist(err) {
				setCacheIssue(&cat, "cannot inspect "+name+": "+errnoCode(err))
			}
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			setCacheIssue(&cat, "skipped non-regular cache entry: "+name)
			continue
		}
		addCacheEntry(&cat, name, fi.Size())
	}
	return cat
}

func inspectOpencodeBackupsCategory(runtimeRoot string, root cacheRootState) cacheHygieneCategory {
	backupsLabel := filepath.Join(runtimeRoot, "opencode", "buffers")
	if root.state == "absent" {
		return newCacheCategory(backupsLabel, "dir")
	}
	if root.state != "ok" {
		cat := newCacheCategory(backupsLabel, "dir")
		cat.State = root.state
		if root.issue != "" {
			cat.Issue = root.issue
		}
		return cat
	}
	// Never traverse a symlinked opencode or buffers component.
	for _, rel := range []string{"opencode", filepath.Join("opencode", "buffers")} {
		p := filepath.Join(runtimeRoot, rel)
		fi, err := os.Lstat(p)
		if err != nil {
			if os.IsNotExist(err) {
				return newCacheCategory(backupsLabel, "dir")
			}
			cat := newCacheCategory(backupsLabel, "dir")
			cat.State = "unreadable"
			cat.Issue = errnoCode(err)
			return cat
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			cat := newCacheCategory(backupsLabel, "dir")
			cat.State = "unsafe"
			cat.Issue = "refusing symlink opencode metadata path"
			return cat
		}
		if !fi.IsDir() {
			cat := newCacheCategory(backupsLabel, "dir")
			cat.State = "unsafe"
			cat.Issue = "opencode metadata path is not a directory"
			return cat
		}
		if !sameUID(fi) {
			cat := newCacheCategory(backupsLabel, "dir")
			cat.State = "unsafe"
			cat.Issue = "opencode metadata directory is not owned by current user"
			return cat
		}
	}
	cat, ok := cacheDirRoot(backupsLabel, "dir")
	if !ok {
		return cat
	}
	buffers, truncated, readIssue := readDirNamesBounded(backupsLabel, cacheHygieneMaxBackupBuffers)
	cat.Truncated = cat.Truncated || truncated
	if readIssue != "" {
		cat.State = "unreadable"
		cat.Present = false
		cat.Issue = readIssue
		return cat
	}
	sort.Strings(buffers)
	remaining := cacheHygieneMaxBackupFiles
	for _, bufName := range buffers {
		bufDir := filepath.Join(backupsLabel, bufName)
		fi, err := os.Lstat(bufDir)
		if err != nil {
			if !os.IsNotExist(err) {
				setCacheIssue(&cat, "cannot inspect opencode buffer metadata: "+errnoCode(err))
			}
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			continue
		}
		backupDir := filepath.Join(bufDir, "backups")
		bfi, err := os.Lstat(backupDir)
		if err != nil {
			if err != nil && !os.IsNotExist(err) {
				setCacheIssue(&cat, "cannot inspect opencode backups dir: "+errnoCode(err))
			}
			continue
		}
		if bfi.Mode()&os.ModeSymlink != 0 || !bfi.IsDir() {
			setCacheIssue(&cat, "skipped non-directory opencode backups path")
			continue
		}
		names, btrunc, bissue := readDirNamesBounded(backupDir, cacheHygieneMaxBackupDirNames)
		cat.Truncated = cat.Truncated || btrunc
		if bissue != "" {
			setCacheIssue(&cat, "cannot read opencode backups dir: "+bissue)
			continue
		}
		sort.Strings(names)
		for _, name := range names {
			if !strings.HasPrefix(name, "opencode-") || !strings.HasSuffix(name, ".db") {
				continue
			}
			if remaining <= 0 {
				cat.Truncated = true
				break
			}
			p := filepath.Join(backupDir, name)
			sfi, serr := os.Lstat(p)
			if serr != nil {
				if !os.IsNotExist(serr) {
					setCacheIssue(&cat, "cannot inspect opencode backup: "+errnoCode(serr))
				}
				continue
			}
			if sfi.Mode()&os.ModeSymlink != 0 || !sfi.Mode().IsRegular() {
				setCacheIssue(&cat, "skipped non-regular opencode backup entry")
				continue
			}
			addCacheEntry(&cat, name, sfi.Size())
			remaining--
		}
	}
	return cat
}

func buildCacheHygiene(cfg *launcherConfig) cacheHygieneReport {
	report := cacheHygieneReport{
		ReadOnly:    true,
		ContentRead: false,
		RuntimeDir:  cfg.runtime,
		Warnings:    []string{},
		Lines:       []diagLine{},
	}
	root := inspectCacheRootState(cfg.runtime)
	report.CodeSessionsCatalog = runtimeCacheFileCategory(cfg.runtime, root, cacheSessionCatalogFile, "file")
	report.WorkspaceSearchFTS = runtimeCacheFileCategory(cfg.runtime, root, cacheWorkspaceFTSFile, "file")
	report.SymbolCache = inspectSymbolCacheCategory(cfg.env)
	report.OpencodeBackups = inspectOpencodeBackupsCategory(cfg.runtime, root)

	addLine := func(level, text string) {
		report.Lines = append(report.Lines, diagLine{level: level, text: text})
	}
	addLine("ok", "cache hygiene: read-only metadata scan (no content read, no deletion)")
	emit := func(label, key string, cat cacheHygieneCategory) {
		level := "info"
		switch {
		case cat.State == "present" && cacheIssueText(cat.Issue) == "":
			level = "ok"
		case cat.State == "absent" || cat.State == "unavailable":
			level = "info"
		default:
			level = "warn"
		}
		text := fmt.Sprintf("cache %s: %s (%s; %s=%d bytes=%d", label, cat.State, cat.Path, key, cat.Count, cat.Bytes)
		if cat.Truncated {
			text += "; truncated=true"
		}
		issue := cacheIssueText(cat.Issue)
		if issue != "" {
			text += "; " + issue
		}
		text += ")"
		addLine(level, text)
		if level == "warn" {
			warning := fmt.Sprintf("cache %s %s (%s)", label, cat.State, cat.Path)
			if issue != "" {
				warning += ": " + issue
			}
			report.Warnings = append(report.Warnings, warning)
		}
	}
	emit("catalog", "files", report.CodeSessionsCatalog)
	emit("symbols", "files", report.SymbolCache)
	emit("workspace-search", "files", report.WorkspaceSearchFTS)
	emit("opencode-backups", "opencode", report.OpencodeBackups)
	report.TotalFiles = report.CodeSessionsCatalog.Count + report.SymbolCache.Count +
		report.WorkspaceSearchFTS.Count + report.OpencodeBackups.Count
	report.TotalBytes = report.CodeSessionsCatalog.Bytes + report.SymbolCache.Bytes +
		report.WorkspaceSearchFTS.Bytes + report.OpencodeBackups.Bytes
	addLine("info", fmt.Sprintf("cache total: files=%d bytes=%d (read-only; no content read or deletion)", report.TotalFiles, report.TotalBytes))
	return report
}

type limitedWriter struct {
	w   io.Writer
	max int
	n   int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.n < l.max {
		remain := l.max - l.n
		if len(p) > remain {
			p = p[:remain]
		}
		l.n += len(p)
		_, _ = l.w.Write(p)
	}
	return len(p), nil
}
