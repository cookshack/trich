package launcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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

func doctorCmd(cfg *launcherConfig, stdout, stderr io.Writer) (int, error) {
	blockers := []string{}
	warnings := []string{}
	nextSteps := []string{}
	lines := []string{}
	add := func(level, text string) { lines = append(lines, "["+level+"] "+text) }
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
	if len(blockers) == 0 {
		addNext("launch: ./bin/trich --runtime " + shellQuote(cfg.runtime))
	}
	fmt.Fprintln(stdout, strings.Join(lines, "\n"))
	fmt.Fprintln(stdout, "next steps:")
	for _, step := range nextSteps {
		fmt.Fprintln(stdout, "  - "+step)
	}
	fmt.Fprintf(stdout, "doctor: %s (blockers=%d, warnings=%d)\n", map[bool]string{true: "blocked", false: "ok"}[len(blockers) > 0], len(blockers), len(warnings))
	if len(blockers) > 0 {
		return 1, nil
	}
	return 0, nil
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
