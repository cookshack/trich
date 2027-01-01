package logic

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func ocBufferIdentityStart(opts *ocContainerOpts) (string, string, bool, error) {
	if opts.bufferID == nil && opts.workspaceID == nil {
		return "", "", false, nil
	}
	bufferID := ""
	if opts.bufferID != nil {
		bufferID = *opts.bufferID
	} else {
		bufferID = *opts.workspaceID
	}
	workspaceID := ""
	if opts.workspaceID != nil {
		workspaceID = *opts.workspaceID
	} else if opts.bufferID != nil {
		workspaceID = *opts.bufferID
	}
	if _, err := ocValidateIdentity(bufferID, "--buffer-id"); err != nil {
		return "", "", false, err
	}
	if _, err := ocValidateIdentity(workspaceID, "--workspace-id"); err != nil {
		return "", "", false, err
	}
	return bufferID, workspaceID, opts.workspaceID != nil, nil
}

type ocIdentityLookup struct {
	bufferID          string
	workspaceID       string
	explicitWorkspace bool
	present           bool
}

func ocBufferIdentityLookup(opts *ocContainerOpts) (*ocIdentityLookup, error) {
	if opts.bufferID == nil && opts.workspaceID == nil {
		return nil, nil
	}
	bufferID := ""
	if opts.bufferID != nil {
		bufferID = *opts.bufferID
	} else {
		bufferID = *opts.workspaceID
	}
	if _, err := ocValidateIdentity(bufferID, "--buffer-id"); err != nil {
		return nil, err
	}
	workspaceID := ""
	if opts.workspaceID != nil {
		if _, err := ocValidateIdentity(*opts.workspaceID, "--workspace-id"); err != nil {
			return nil, err
		}
		workspaceID = *opts.workspaceID
	}
	return &ocIdentityLookup{
		bufferID: bufferID, workspaceID: workspaceID,
		explicitWorkspace: opts.workspaceID != nil, present: true,
	}, nil
}

func ocResolveBufferIdentityLookup(runtime string, opts *ocContainerOpts) (*ocIdentityLookup, error) {
	ident, err := ocBufferIdentityLookup(opts)
	if err != nil {
		return nil, err
	}
	if ident == nil || opts.bufferID != nil || !ident.explicitWorkspace {
		return ident, nil
	}
	buffersDir := filepath.Join(runtime, "opencode", "buffers")
	exact := filepath.Join(buffersDir, ident.bufferID)
	if st, _ := ocLstatSafe(exact); st != nil {
		return ident, nil
	}
	matches := []string{}
	st, _ := ocLstatSafe(buffersDir)
	if st != nil && st.Mode()&os.ModeSymlink == 0 && st.IsDir() {
		names, _ := os.ReadDir(buffersDir)
		for _, entry := range names {
			name := entry.Name()
			if !ocBufferIDRe.MatchString(name) {
				continue
			}
			meta, merr := ocLoadBufferMeta(filepath.Join(buffersDir, name), runtime, name, true)
			if merr == nil && meta != nil && meta.workspaceID == ident.workspaceID {
				matches = append(matches, name)
			}
		}
	}
	if len(matches) == 1 {
		return &ocIdentityLookup{bufferID: matches[0], workspaceID: ident.workspaceID, explicitWorkspace: true, present: true}, nil
	}
	if len(matches) > 1 {
		sort.Strings(matches)
		return nil, ocNewErr("--workspace-id "+ident.workspaceID+" matches multiple buffers ("+
			strings.Join(matches, ", ")+"); pass --buffer-id", 2)
	}
	return ident, nil
}

func ocAuthRequestFor(opts *ocContainerOpts, home, metadataDir string) (string, bool, error) {
	if opts.authPath != nil {
		info, _, err := ocCanonicalizeHostPath(*opts.authPath, "--auth-path", home,
			ocCanonOpts{mustExist: true, kind: "file"})
		if err != nil {
			var ce *ocCliError
			if errors.As(err, &ce) {
				return "", false, err
			}
			return "", false, ocNewErr("--auth-path is not accessible: "+*opts.authPath+" ("+err.Error()+")", 2)
		}
		return info, false, nil
	}
	host := ocHostAuthPath(home)
	if host != "" {
		info, st, err := ocCanonicalizeHostPath(host, "--auth-path default", home, ocCanonOpts{kind: "file"})
		if err != nil {
			return "", false, err
		}
		if st != nil {
			return info, false, nil
		}
	}
	placeholder, _, err := ocCanonicalizeHostPath(filepath.Join(metadataDir, "auth-placeholder.json"),
		"auth placeholder path", home, ocCanonOpts{})
	if err != nil {
		return "", false, err
	}
	return placeholder, true, nil
}

type ocBufferSpec struct {
	runtime         string
	context         string
	image           string
	work            string
	home            string
	bufferID        string
	workspaceID     string
	metadataDir     string
	dataDir         string
	worktreeDir     string
	authPath        string
	authPlaceholder bool
	selection       ocMountSelection
	config          map[string]any
	name            string
}

func ocPrepareBufferSpec(opts *ocContainerOpts) (*ocBufferSpec, error) {
	bufferID, workspaceID, _, err := ocBufferIdentityStart(opts)
	if err != nil {
		return nil, err
	}
	runtime := ocResolveRuntimeArg(opts.runtime)
	home, err := ocResolveHomeDir(opts)
	if err != nil {
		return nil, err
	}
	work, err := ocValidateWork(opts.work, &home)
	if err != nil {
		return nil, err
	}
	context := opts.contextID
	metadataDir := filepath.Join(runtime, "opencode", "buffers", bufferID)
	dataRaw := filepath.Join(metadataDir, "data")
	dataLabel := "--data-dir default"
	if opts.dataDir != nil {
		dataRaw = *opts.dataDir
		dataLabel = "--data-dir"
	}
	dataDir, _, err := ocCanonicalizeHostPath(dataRaw, dataLabel, home, ocCanonOpts{kind: "dir"})
	if err != nil {
		return nil, err
	}
	wtRaw := filepath.Join(home, "worktrees", workspaceID)
	wtLabel := "--worktree-dir default"
	if opts.worktreeDir != nil {
		wtRaw = *opts.worktreeDir
		wtLabel = "--worktree-dir"
	}
	worktreeDir, _, err := ocCanonicalizeHostPath(wtRaw, wtLabel, home, ocCanonOpts{kind: "dir"})
	if err != nil {
		return nil, err
	}
	authPath, placeholder, err := ocAuthRequestFor(opts, home, metadataDir)
	if err != nil {
		return nil, err
	}
	selection, err := ocSelectExtraMounts(home, opts.added, opts.selected, opts.selectedProvided, work)
	if err != nil {
		return nil, err
	}
	config := ocConfigMap(work, worktreeDir, home, selection.ordered)
	name, err := ocExpectedBufferContainerName(runtime, context, bufferID)
	if err != nil {
		return nil, err
	}
	return &ocBufferSpec{
		runtime: runtime, context: context, image: opts.image, work: work,
		home: home, bufferID: bufferID, workspaceID: workspaceID,
		metadataDir: metadataDir, dataDir: dataDir, worktreeDir: worktreeDir,
		authPath: authPath, authPlaceholder: placeholder, selection: selection,
		config: config, name: name,
	}, nil
}

func ocLogPathSafe(metadataDir string) string {
	p, err := ocEnsureLogFile(metadataDir)
	if err != nil {
		return ""
	}
	return p
}

type ocEnsureResult struct {
	meta        *ocBufferMeta
	rt          ocRuntime
	runtime     string
	password    string
	url         string
	port        int
	logPath     string
	metadataDir string
	action      string
}

func ocEnsureBufferCore(opts *ocContainerOpts, spec *ocBufferSpec) (*ocEnsureResult, error) {
	runtime := spec.runtime
	context := spec.context
	image := spec.image
	work := spec.work
	home := spec.home
	bufferID := spec.bufferID
	workspaceID := spec.workspaceID
	metadataDir := spec.metadataDir
	dataDir := spec.dataDir
	worktreeDir := spec.worktreeDir
	rhash := ocRuntimeHash(runtime)
	name := spec.name
	if st, _ := ocLstatSafe(runtime); st != nil {
		if _, err := ocValidateRuntimePath(runtime, false); err != nil {
			return nil, err
		}
	}
	_ = ocReadHostAuthKeys(spec.authPath, false)
	var meta *ocBufferMeta
	if st, _ := ocLstatSafe(metadataDir); st != nil {
		if _, err := ocEnsurePrivateDir(metadataDir, "buffer metadata dir"); err != nil {
			return nil, err
		}
		m, err := ocLoadBufferMeta(metadataDir, runtime, bufferID, true)
		if err != nil {
			return nil, err
		}
		meta = m
	}
	var rt *ocRuntime
	if meta != nil {
		expectedMeta, _ := ocExpectedBufferContainerName(runtime, meta.context, meta.bufferID)
		if !ocIsExpectedBufferContainerName(meta.container, runtime, meta.context, meta.bufferID) {
			return nil, ocNewErr("server metadata container \""+meta.container+
				"\" does not match runtime/context/buffer container \""+expectedMeta+
				"\" ; refusing to reuse or stop", 2)
		}
		checkMismatches := func() error {
			if meta.bufferID != bufferID {
				return ocMetaMismatchBuffer("buffer", meta.bufferID, bufferID, runtime, bufferID)
			}
			if meta.workspaceID != workspaceID {
				return ocMetaMismatchBuffer("workspace", meta.workspaceID, workspaceID, runtime, bufferID)
			}
			if opts.runtimeKind != "auto" && opts.runtimeKind != meta.runtime {
				return ocMetaMismatchBuffer("runtime", meta.runtime, opts.runtimeKind, runtime, bufferID)
			}
			if meta.context != context {
				return ocMetaMismatchBuffer("context", meta.context, context, runtime, bufferID)
			}
			if meta.work != work {
				return ocMetaMismatchBuffer("work", meta.work, work, runtime, bufferID)
			}
			if meta.worktree != worktreeDir {
				return ocMetaMismatchBuffer("worktree", meta.worktree, worktreeDir, runtime, bufferID)
			}
			if meta.dataDir != dataDir {
				return ocMetaMismatchBuffer("data-dir", meta.dataDir, dataDir, runtime, bufferID)
			}
			if meta.authPath != spec.authPath {
				return ocMetaMismatchBuffer("auth-path", meta.authPath, spec.authPath, runtime, bufferID)
			}
			if meta.home != home {
				return ocMetaMismatchBuffer("home", meta.home, home, runtime, bufferID)
			}
			if !ocImagesEquivalent(meta.image, image) {
				return ocMetaMismatchBuffer("image", meta.image, image, runtime, bufferID)
			}
			reqBin := ""
			if opts.opencodeBin != nil {
				reqBin = *opts.opencodeBin
			}
			if meta.opencodeBinPresent && meta.opencodeBin != reqBin {
				return ocMetaMismatchBuffer("opencode-bin", meta.opencodeBin, reqBin, runtime, bufferID)
			}
			if opts.port != nil && meta.port != *opts.port {
				return ocMetaMismatchBuffer("port", strconv.Itoa(meta.port), strconv.Itoa(*opts.port), runtime, bufferID)
			}
			if ocMountsCanon(meta.mounts) != ocMountsCanon(spec.selection.selected) {
				return ocMetaMismatchBuffer("mounts", ocMountsCanon(meta.mounts),
					ocMountsCanon(spec.selection.selected), runtime, bufferID)
			}
			return nil
		}
		mismatchChecked := false
		if ocPidAlive(meta.pid) {
			if err := checkMismatches(); err != nil {
				return nil, err
			}
			mismatchChecked = true
		}
		rtVal, rerr := ocFindRecordedRuntime(meta.runtime)
		if rerr != nil {
			return nil, rerr
		}
		rt = &rtVal
		info, ierr := ocInspectContainer(*rt, meta.container)
		if ierr != nil {
			return nil, ierr
		}
		if info.exists && info.running {
			if !mismatchChecked {
				if err := checkMismatches(); err != nil {
					return nil, err
				}
			}
			if !info.labelsKnown {
				return nil, ocNewErr("cannot verify labels of container "+meta.container+"; refusing to reuse it", 2)
			}
			if !ocLabelsOwnedBuffer(info.labels, rhash, meta.context, meta.work, meta.bufferID, meta.workspaceID) {
				return nil, ocNewErr("container "+meta.container+
					" exists but is not owned by this runtime/context/buffer (foreign); refusing to reuse or stop it", 2)
			}
			port, perr := ocDiscoverPort(*rt, meta.container)
			if perr != nil {
				return nil, perr
			}
			url := "http://127.0.0.1:" + strconv.Itoa(port)
			passwordPtr, pwErr := ocReadPassword(metadataDir)
			if pwErr != nil {
				return nil, pwErr
			}
			if passwordPtr == nil {
				return nil, ocNewErr("live container "+meta.container+
					" has no valid password metadata; refusing to reuse it "+
					"(run: trich-opencode stop --runtime "+runtime+" --buffer-id "+bufferID+")", 2)
			}
			password := *passwordPtr
			timeout := ocHealthTimeoutMs(ocDefaultHealthTimeoutMs, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
			health := ocCheckHealth(url, password, timeout, rt, meta.container, ocLogPathSafe(metadataDir))
			if !health.ok {
				return nil, ocNewErr("live container "+meta.container+" failed health check: "+
					health.why+"; refusing to reuse it (run: trich-opencode stop --runtime "+
					runtime+" --buffer-id "+bufferID+")", 2)
			}
			if port != meta.port || url != meta.url {
				meta.port = port
				meta.url = url
			}
			if health.version != "" {
				meta.version = health.version
			}
			if info.pid != nil {
				meta.pid = *info.pid
			}
			if meta.explicitPort == nil && opts.port != nil && *opts.port == meta.port {
				p := *opts.port
				meta.explicitPort = &p
			}
			if !meta.runtimeKindPresent {
				meta.runtimeKind = meta.runtime
			}
			logPath, lerr := ocEnsureLogFile(metadataDir)
			if lerr != nil {
				return nil, lerr
			}
			if err := ocWriteBufferMeta(metadataDir, meta); err != nil {
				return nil, err
			}
			ocLogLine(logPath, "reusing container="+meta.container+" buffer="+bufferID+
				" workspace="+workspaceID+" runtime="+rt.kind+" url="+url+" version="+meta.version)
			ocFetchContainerLogs(*rt, meta.container, logPath)
			keys := ocReadHostAuthKeys(spec.authPath, false)
			ocSeedCredentials(url, password, logPath, keys, false)
			fmt.Fprint(ocStderr, "trich-opencode: reusing container="+meta.container+
				" buffer="+bufferID+" runtime="+rt.kind+" url="+url+" log="+logPath+"\n")
			return &ocEnsureResult{
				meta: meta, rt: *rt, runtime: runtime, password: password, url: url,
				port: port, logPath: logPath, metadataDir: metadataDir, action: "reused",
			}, nil
		}
		if info.exists {
			if !info.labelsKnown {
				return nil, ocNewErr("cannot verify labels of existing container "+meta.container+"; refusing to touch it", 2)
			}
			if !ocLabelsOwnedBuffer(info.labels, rhash, meta.context, meta.work, meta.bufferID, meta.workspaceID) {
				return nil, ocNewErr("container "+meta.container+
					" exists but is not owned by this runtime/context/buffer (foreign); refusing to reuse or stop it", 2)
			}
			rm := ocRunRuntime(rt.path, []string{"rm", "-f", meta.container}, 15000, nil)
			if rm.status != 0 {
				after, aerr := ocInspectContainer(*rt, meta.container)
				if aerr != nil || after.exists {
					return nil, ocNewErr("failed to remove stale owned container "+meta.container+
						": "+ocRuntimeTail(&rm, 500), 1)
				}
			}
			if _, err := ocCleanStaleMetadataFiles(metadataDir); err != nil {
				return nil, err
			}
			logPath, lerr := ocEnsureLogFile(metadataDir)
			if lerr != nil {
				return nil, lerr
			}
			ocLogLine(logPath, "stale container/state cleaned for "+name+" buffer="+bufferID)
			meta = nil
			rt = nil
		} else {
			if _, err := ocCleanStaleMetadataFiles(metadataDir); err != nil {
				return nil, err
			}
			logPath, lerr := ocEnsureLogFile(metadataDir)
			if lerr != nil {
				return nil, lerr
			}
			ocLogLine(logPath, "stale metadata cleaned (container "+meta.container+" gone)")
			meta = nil
			rt = nil
		}
	}
	if meta == nil {
		if rt == nil {
			r, derr := ocDetectRuntime(opts.runtimeKind)
			if derr != nil {
				return nil, derr
			}
			rt = &r
		}
		names, _ := ocExpectedBufferContainerNames(runtime, context, bufferID)
		for _, candidate := range names {
			info, ierr := ocInspectContainer(*rt, candidate)
			if ierr != nil {
				return nil, ierr
			}
			if !info.exists {
				continue
			}
			if !info.labelsKnown {
				return nil, ocNewErr("cannot verify labels of existing container "+candidate+"; refusing to stop/replace it", 2)
			}
			if !ocLabelsOwnedBuffer(info.labels, rhash, context, work, bufferID, workspaceID) {
				return nil, ocNewErr("container "+candidate+
					" exists but is not owned by this runtime/context/buffer (foreign); refusing to stop or replace it", 2)
			}
			rm := ocRunRuntime(rt.path, []string{"rm", "-f", candidate}, 15000, nil)
			if rm.status != 0 {
				after, aerr := ocInspectContainer(*rt, candidate)
				if aerr != nil || after.exists {
					return nil, ocNewErr("failed to remove stale owned container "+candidate+
						": "+ocRuntimeTail(&rm, 500), 1)
				}
			}
		}
	}
	ensureOutput := []string{}
	if err := ocEnsureImage(*rt, image, &ensureOutput); err != nil {
		return nil, err
	}
	if _, err := ocValidateRuntimePath(runtime, true); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(filepath.Join(runtime, "opencode"), "opencode metadata dir"); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(filepath.Join(runtime, "opencode", "buffers"), "buffer metadata root"); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(metadataDir, "buffer metadata dir"); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(dataDir, "private opencode data dir"); err != nil {
		return nil, err
	}
	if _, err := ocEnsureWorktreeRoot(worktreeDir, "worktree root"); err != nil {
		return nil, err
	}
	finalLogPath, err := ocEnsureLogFile(metadataDir)
	if err != nil {
		return nil, err
	}
	for _, part := range ensureOutput {
		text := ocRedact(part)
		if strings.TrimSpace(text) != "" {
			ocLogLine(finalLogPath, strings.TrimSpace(text))
		}
	}
	if _, err := ocCleanStaleMetadataFiles(metadataDir); err != nil {
		return nil, err
	}
	authSource := spec.authPath
	if spec.authPlaceholder {
		if err := ocWritePrivateFile(authSource, "{}\n", "auth placeholder"); err != nil {
			return nil, err
		}
	}
	pwBytes := make([]byte, 24)
	_, _ = rand.Read(pwBytes)
	password := base64.RawURLEncoding.EncodeToString(pwBytes)
	ocRegisterSecret(password)
	ocRegisterSecret("opencode:" + password)
	ocRegisterSecret(ocBasicAuth(password))
	if err := ocWritePrivateFile(filepath.Join(metadataDir, "password"), password, "password"); err != nil {
		return nil, err
	}
	config := ocConfigMap(work, worktreeDir, home, spec.selection.ordered)
	opencodeBin := ""
	if opts.opencodeBin != nil {
		opencodeBin = *opts.opencodeBin
	}
	args, err := ocBuildBufferRunArgs(ocBuildRunStruct{
		name: name, image: image, rhash: rhash, context: context,
		work: work, worktreeDir: worktreeDir, dataDir: dataDir, authPath: authSource,
		home: home, bufferID: bufferID, workspaceID: workspaceID, port: opts.port,
		selected: spec.selection.ordered, config: config, tz: ocResolveTz(),
		opencodeBin: opencodeBin,
	})
	if err != nil {
		return nil, err
	}
	runEnv := ocEnvWithOverrides(map[string]string{"OPENCODE_PASSWORD": password})
	ocLogLine(finalLogPath, "starting container="+name+" runtime="+rt.kind+" image="+image+
		" work="+work+" buffer="+bufferID+" workspace="+workspaceID+" context="+context+" data="+dataDir)
	run := ocRunRuntime(rt.path, args, 30000, runEnv)
	if strings.TrimSpace(run.stdout) != "" {
		ocLogLine(finalLogPath, "docker run output: "+strings.TrimSpace(run.stdout))
	}
	if strings.TrimSpace(run.stderr) != "" {
		ocLogLine(finalLogPath, "docker run stderr: "+strings.TrimSpace(run.stderr))
	}
	if run.hasErr || run.status != 0 {
		ocLogLine(finalLogPath, "container start failed: "+ocRuntimeTail(&run, 500))
		ocCleanupFailedRunContainer(*rt, name, run.stdout, func(labels map[string]string) bool {
			return ocLabelsOwnedBuffer(labels, rhash, context, work, bufferID, workspaceID)
		})
		_, _ = ocCleanStaleMetadataFiles(metadataDir)
		tail := ocRuntimeTail(&run, 500)
		if tail == "" {
			tail = "no output"
		}
		status := run.status
		if run.hasErr {
			status = 1
		}
		return nil, ocNewErr("container runtime failed to start "+name+" ("+rt.kind+" run exit "+
			strconv.Itoa(status)+"): "+tail, 1)
	}
	containerId := ocSanitizeContainerId(run.stdout)
	port, perr := ocDiscoverPort(*rt, name)
	if perr != nil {
		ocLogLine(finalLogPath, "port discovery failed: "+perr.Error())
		info, ierr := ocInspectContainer(*rt, name)
		if ierr == nil && info.exists && info.labelsKnown &&
			ocLabelsOwnedBuffer(info.labels, rhash, context, work, bufferID, workspaceID) {
			_ = ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
		}
		_, _ = ocCleanStaleMetadataFiles(metadataDir)
		ocFetchContainerLogs(*rt, name, finalLogPath)
		return nil, perr
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	timeout := ocHealthTimeoutMs(ocDefaultHealthTimeoutMs, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
	ocLogLine(finalLogPath, "waiting for "+url+"/api/info")
	health := ocCheckHealth(url, password, timeout, rt, name, finalLogPath)
	if !health.ok {
		ocLogLine(finalLogPath, "health check failed: "+health.why)
		ocFetchContainerLogs(*rt, name, finalLogPath)
		info, ierr := ocInspectContainer(*rt, name)
		if ierr == nil && info.exists && info.labelsKnown &&
			ocLabelsOwnedBuffer(info.labels, rhash, context, work, bufferID, workspaceID) {
			_ = ocRunRuntime(rt.path, []string{"stop", "-t", "2", name}, 15000, nil)
			_ = ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
		}
		_, _ = ocCleanStaleMetadataFiles(metadataDir)
		return nil, ocNewErr("opencode container "+name+" failed health check: "+health.why, 1)
	}
	pid := os.Getpid()
	if info, ierr := ocInspectContainer(*rt, name); ierr == nil && info.pid != nil {
		pid = *info.pid
	}
	meta = &ocBufferMeta{
		url: url, port: port, pid: pid, container: name, containerID: containerId,
		runtime: rt.kind, runtimeKind: rt.kind, runtimeKindPresent: true,
		context: context, work: work, image: image, version: health.version,
		bufferID: bufferID, workspaceID: workspaceID,
		worktree: worktreeDir, worktreePresent: true,
		dataDir: dataDir, dataDirPresent: true,
		authPath: authSource, authPathPresent: true,
		home: home, homePresent: true,
		opencodeBin: opencodeBin, opencodeBinPresent: opts.opencodeBin != nil,
		explicitPort: opts.port, explicitPortPresent: opts.port != nil,
		mounts:        append([]containerMount(nil), spec.selection.selected...),
		mountsPresent: true,
	}
	if err := ocWriteBufferMeta(metadataDir, meta); err != nil {
		return nil, err
	}
	ocLogLine(finalLogPath, "container ready container="+name+" buffer="+bufferID+
		" runtime="+rt.kind+" url="+url+" version="+meta.version)
	keys := ocReadHostAuthKeys(authSource, false)
	ocSeedCredentials(url, password, finalLogPath, keys, false)
	ocFetchContainerLogs(*rt, name, finalLogPath)
	fmt.Fprint(ocStderr, "trich-opencode: started container="+name+" buffer="+bufferID+
		" runtime="+rt.kind+" url="+url+" log="+finalLogPath+"\n")
	return &ocEnsureResult{
		meta: meta, rt: *rt, runtime: runtime, password: password, url: url,
		port: port, logPath: finalLogPath, metadataDir: metadataDir, action: "started",
	}, nil
}

func ocEnsureBufferInternal(opts *ocContainerOpts) (*ocEnsureResult, error) {
	ocRegisterHostAuthSecrets()
	if _, err := ocValidateRuntimeKind(opts.runtimeKind); err != nil {
		return nil, err
	}
	spec, err := ocPrepareBufferSpec(opts)
	if err != nil {
		return nil, err
	}
	lock, err := ocAcquireBufferLock(spec.runtime, spec.bufferID)
	if err != nil {
		return nil, err
	}
	defer ocReleaseBufferLock(lock)
	return ocEnsureBufferCore(opts, spec)
}

type ocEnsureSummary struct {
	Schema         string           `json:"schema"`
	Action         string           `json:"action"`
	URL            string           `json:"url"`
	Port           int              `json:"port"`
	Container      string           `json:"container"`
	ContainerName  string           `json:"container_name"`
	ContainerID    string           `json:"container_id"`
	BufferID       string           `json:"buffer_id"`
	WorkspaceID    string           `json:"workspace_id"`
	Context        string           `json:"context"`
	Runtime        string           `json:"runtime"`
	Image          string           `json:"image"`
	Work           string           `json:"work"`
	Worktree       string           `json:"worktree"`
	WorktreeDir    string           `json:"worktree_dir"`
	DataDir        string           `json:"data_dir"`
	AuthPath       string           `json:"auth_path"`
	Home           string           `json:"home"`
	RuntimeKind    string           `json:"runtime_kind"`
	OpencodeBin    string           `json:"opencode_bin"`
	ExplicitPort   *int             `json:"explicit_port"`
	Metadata       string           `json:"metadata"`
	MetadataDir    string           `json:"metadata_dir"`
	PasswordFile   string           `json:"password_file"`
	Log            string           `json:"log"`
	LogPath        string           `json:"log_path"`
	Version        string           `json:"version"`
	Mounts         []containerMount `json:"mounts"`
	SelectedMounts []string         `json:"selected_mounts"`
	MountsHash     string           `json:"mounts_hash"`
	Running        bool             `json:"running"`
	Healthy        bool             `json:"healthy"`
}

func ocBufferEnsureSummary(result *ocEnsureResult) ocEnsureSummary {
	meta := result.meta
	mounts := make([]containerMount, 0, len(meta.mounts))
	selected := make([]string, 0, len(meta.mounts))
	for _, m := range meta.mounts {
		ro := 0
		if m.Ro != 0 {
			ro = 1
		}
		mounts = append(mounts, containerMount{Path: m.Path, Ro: ro})
		selected = append(selected, m.Path)
	}
	runtimeKind := meta.runtimeKind
	if runtimeKind == "" {
		runtimeKind = meta.runtime
	}
	mountsHash := meta.mountsHash
	if mountsHash == "" {
		mountsHash = ocSha256(ocMountsCanon(meta.mounts))
	}
	return ocEnsureSummary{
		Schema: ocSchemaEnsure, Action: result.action, URL: meta.url, Port: meta.port,
		Container: meta.container, ContainerName: meta.container, ContainerID: meta.containerID,
		BufferID: meta.bufferID, WorkspaceID: meta.workspaceID, Context: meta.context,
		Runtime: meta.runtime, Image: meta.image, Work: meta.work,
		Worktree: meta.worktree, WorktreeDir: meta.worktree,
		DataDir: meta.dataDir, AuthPath: meta.authPath, Home: meta.home,
		RuntimeKind: runtimeKind, OpencodeBin: meta.opencodeBin,
		ExplicitPort: meta.explicitPort,
		Metadata:     filepath.Join(result.metadataDir, "server.json"),
		MetadataDir:  result.metadataDir,
		PasswordFile: filepath.Join(result.metadataDir, "password"),
		Log:          result.logPath, LogPath: result.logPath, Version: meta.version,
		Mounts: mounts, SelectedMounts: selected, MountsHash: mountsHash,
		Running: true, Healthy: true,
	}
}

func ocPrintJSON(v any) {
	fmt.Fprint(ocStdout, ocRedact(ocJSONPretty(v))+"\n")
}

func ocLaunchNative(opts *ocContainerOpts, runtime, work, url, password string) int {
	nativeBin := ocPathResolve(opts.nativeBin)
	st, err := os.Stat(nativeBin)
	if err != nil {
		fmt.Fprint(ocStderr, "trich-opencode: native launcher not found: "+nativeBin+" ("+err.Error()+")\n")
		return 1
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0o111 == 0 {
		fmt.Fprint(ocStderr, "trich-opencode: native launcher is not executable: "+nativeBin+"\n")
		return 1
	}
	args := []string{"--runtime", runtime, "--cwd", work, "--opencode-url", url, "--opencode-token-env", ocAuthEnv}
	args = append(args, opts.forwarded...)
	env := ocEnvWithOverrides(map[string]string{ocAuthEnv: "opencode:" + password})
	env = ocEnvWithout(env, "OPENCODE_PASSWORD")
	cmd := exec.Command(nativeBin, args...)
	cmd.Dir = ocWorkCwd()
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = ocStdout
	cmd.Stderr = ocStderr
	if err := cmd.Start(); err != nil {
		fmt.Fprint(ocStderr, "trich-opencode: cannot run native launcher: "+ocRedact(err.Error())+"\n")
		return 1
	}
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigCh)
	go func() {
		for sig := range sigCh {
			if cmd.Process != nil {
				_ = cmd.Process.Signal(sig)
			}
		}
	}()
	err = cmd.Wait()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				return 128 + int(ws.Signal())
			}
			return ee.ExitCode()
		}
		fmt.Fprint(ocStderr, "trich-opencode: cannot run native launcher: "+ocRedact(err.Error())+"\n")
		return 1
	}
	return 0
}

func ocEnvWithOverrides(overrides map[string]string) []string {
	env := append([]string(nil), os.Environ()...)
	seen := map[string]bool{}
	for i, entry := range env {
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			key := entry[:idx]
			if val, ok := overrides[key]; ok {
				env[i] = key + "=" + val
				seen[key] = true
			}
		}
	}
	for k, v := range overrides {
		if !seen[k] {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func ocEnvWithout(env []string, keys ...string) []string {
	drop := map[string]bool{}
	for _, k := range keys {
		drop[k] = true
	}
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if idx := strings.IndexByte(entry, '='); idx >= 0 && drop[entry[:idx]] {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func ocRunBufferCmd(opts *ocContainerOpts) int {
	result, err := ocEnsureBufferInternal(opts)
	if err != nil {
		return ocHandleTopError(err)
	}
	return ocLaunchNative(opts, result.runtime, result.meta.work, result.meta.url, result.password)
}

func ocEnsureCmd(opts *ocContainerOpts) int {
	if opts.bufferID == nil && opts.workspaceID == nil {
		return ocHandleTopError(ocNewErr("--buffer-id or --workspace-id is required for ensure/start/up", 2))
	}
	result, err := ocEnsureBufferInternal(opts)
	if err != nil {
		return ocHandleTopError(err)
	}
	ocPrintJSON(ocBufferEnsureSummary(result))
	return 0
}

// ---- legacy runtime run ----

func ocRunCmd(opts *ocContainerOpts) int {
	if opts.bufferID != nil || opts.workspaceID != nil {
		return ocRunBufferCmd(opts)
	}
	if opts.selectedProvided || len(opts.added) > 0 || opts.worktreeDir != nil ||
		opts.dataDir != nil || opts.authPath != nil || opts.home != nil {
		return ocHandleTopError(ocNewErr("--buffer-id or --workspace-id is required for per-buffer options "+
			"(--worktree-dir, --data-dir, --auth-path, --home, --extra, --selected)", 2))
	}
	runtime := ocResolveRuntimeArg(opts.runtime)
	work, err := ocValidateWork(opts.work, nil)
	if err != nil {
		return ocHandleTopError(err)
	}
	context := opts.contextID
	image := opts.image
	ocRegisterHostAuthSecrets()
	if _, err := ocValidateRuntimeKind(opts.runtimeKind); err != nil {
		return ocHandleTopError(err)
	}
	runtimeExists := false
	if st, _ := ocLstatSafe(runtime); st != nil {
		runtimeExists = true
		if _, err := ocValidateRuntimePath(runtime, false); err != nil {
			return ocHandleTopError(err)
		}
	}
	metadataDir := filepath.Join(runtime, "opencode")
	metadataExists := false
	var logPath string
	if runtimeExists {
		if st, _ := ocLstatSafe(metadataDir); st != nil {
			if _, err := ocEnsurePrivateDir(metadataDir, "opencode metadata dir"); err != nil {
				return ocHandleTopError(err)
			}
			metadataExists = true
		}
	}
	if metadataExists {
		lp, err := ocEnsureLogFile(metadataDir)
		if err != nil {
			return ocHandleTopError(err)
		}
		logPath = lp
	}
	var meta map[string]any
	if metadataExists {
		m, err := ocLoadServerMeta(metadataDir, runtime)
		if err != nil {
			return ocHandleTopError(err)
		}
		meta = m
	}
	var rt *ocRuntime
	if meta != nil {
		metaCtx, _ := meta["context"].(string)
		expected := ocExpectedContainerName(runtime, metaCtx)
		metaContainer, _ := meta["container"].(string)
		if !ocIsExpectedContainerName(metaContainer, runtime, metaCtx) {
			return ocHandleTopError(ocNewErr("server metadata container \""+metaContainer+
				"\" does not match runtime/context container \""+expected+"; refusing to reuse or stop", 2))
		}
		checkMismatches := func() error {
			metaRuntime, _ := meta["runtime"].(string)
			metaWork, _ := meta["work"].(string)
			metaImage, _ := meta["image"].(string)
			metaPort, _ := ocJSONInt(meta["port"])
			if opts.runtimeKind != "auto" && opts.runtimeKind != metaRuntime {
				return ocMetaMismatch("runtime", metaRuntime, opts.runtimeKind, runtime)
			}
			if metaCtx != context {
				return ocMetaMismatch("context", metaCtx, context, runtime)
			}
			if metaWork != work {
				return ocMetaMismatch("work", metaWork, work, runtime)
			}
			if !ocImagesEquivalent(metaImage, image) {
				return ocMetaMismatch("image", metaImage, image, runtime)
			}
			if opts.port != nil && metaPort != *opts.port {
				return ocMetaMismatch("port", strconv.Itoa(metaPort), strconv.Itoa(*opts.port), runtime)
			}
			return nil
		}
		mismatchChecked := false
		metaPid, _ := ocJSONInt(meta["pid"])
		if ocPidAlive(metaPid) {
			if err := checkMismatches(); err != nil {
				return ocHandleTopError(err)
			}
			mismatchChecked = true
		}
		metaRuntime, _ := meta["runtime"].(string)
		rtVal, rerr := ocFindRecordedRuntime(metaRuntime)
		if rerr != nil {
			return ocHandleTopError(rerr)
		}
		rt = &rtVal
		info, ierr := ocInspectContainer(*rt, metaContainer)
		if ierr != nil {
			return ocHandleTopError(ierr)
		}
		rhash := ocRuntimeHash(runtime)
		metaWork, _ := meta["work"].(string)
		if info.exists && !info.running {
			if !info.labelsKnown {
				return ocHandleTopError(ocNewErr("cannot verify labels of existing container "+metaContainer+"; refusing to touch it", 2))
			}
			if !ocLabelsOwned(info.labels, rhash, metaCtx, metaWork) {
				return ocHandleTopError(ocNewErr("container "+metaContainer+
					" exists but is not owned by this runtime/context (foreign); refusing to reuse or stop it", 2))
			}
			rm := ocRunRuntime(rt.path, []string{"rm", "-f", metaContainer}, 15000, nil)
			if rm.status != 0 {
				after, aerr := ocInspectContainer(*rt, metaContainer)
				if aerr != nil || after.exists {
					return ocHandleTopError(ocNewErr("failed to remove stale owned container "+metaContainer+
						": "+ocRuntimeTail(&rm, 500), 1))
				}
			}
			if _, err := ocCleanStaleMetadataFiles(metadataDir); err != nil {
				return ocHandleTopError(err)
			}
			ocLogLine(logPath, "stale container/state cleaned for "+expected)
			meta = nil
			rt = nil
		} else if info.exists {
			if !mismatchChecked {
				if err := checkMismatches(); err != nil {
					return ocHandleTopError(err)
				}
			}
			if !info.labelsKnown {
				return ocHandleTopError(ocNewErr("cannot verify labels of container "+metaContainer+"; refusing to reuse it", 2))
			}
			if !ocLabelsOwned(info.labels, rhash, metaCtx, metaWork) {
				return ocHandleTopError(ocNewErr("container "+metaContainer+
					" exists but is not owned by this runtime/context (foreign); refusing to reuse or stop it", 2))
			}
			port, perr := ocDiscoverPort(*rt, metaContainer)
			if perr != nil {
				return ocHandleTopError(perr)
			}
			url := "http://127.0.0.1:" + strconv.Itoa(port)
			passwordPtr, pwErr := ocReadPassword(metadataDir)
			if pwErr != nil {
				return ocHandleTopError(pwErr)
			}
			if passwordPtr == nil {
				return ocHandleTopError(ocNewErr("live container "+metaContainer+
					" has no valid password metadata; refusing to reuse it "+
					"(run: trich-opencode stop --runtime "+runtime+")", 2))
			}
			password := *passwordPtr
			timeout := ocHealthTimeoutMs(ocDefaultHealthTimeoutMs, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
			health := ocCheckHealth(url, password, timeout, rt, metaContainer, logPath)
			if !health.ok {
				return ocHandleTopError(ocNewErr("live container "+metaContainer+" failed health check: "+
					health.why+"; refusing to reuse it (run: trich-opencode stop --runtime "+
					runtime+")", 2))
			}
			if port != metaPortOf(meta) || url != metaString(meta, "url") {
				meta["port"] = port
				meta["url"] = url
			}
			if health.version != "" {
				meta["version"] = health.version
			}
			if info.pid != nil {
				meta["pid"] = *info.pid
			}
			if err := ocWriteServerMeta(metadataDir, meta); err != nil {
				return ocHandleTopError(err)
			}
			if logPath != "" {
				ocLogLine(logPath, "reusing container="+metaContainer+" runtime="+rt.kind+
					" url="+url+" version="+metaString(meta, "version"))
				ocFetchContainerLogs(*rt, metaContainer, logPath)
			}
			ocSeedCredentials(url, password, logPath, nil, true)
			fmt.Fprint(ocStderr, "trich-opencode: reusing container="+metaContainer+
				" runtime="+rt.kind+" url="+url+" log="+logPath+"\n")
			return ocLaunchNative(opts, runtime, work, url, password)
		} else {
			if _, err := ocCleanStaleMetadataFiles(metadataDir); err != nil {
				return ocHandleTopError(err)
			}
			ocLogLine(logPath, "stale metadata cleaned (container "+metaContainer+" gone)")
			meta = nil
			rt = nil
		}
	}
	if meta == nil {
		if rt == nil {
			r, derr := ocDetectRuntime(opts.runtimeKind)
			if derr != nil {
				return ocHandleTopError(derr)
			}
			rt = &r
		}
		rhash := ocRuntimeHash(runtime)
		for _, expected := range ocExpectedContainerNames(runtime, context) {
			info, ierr := ocInspectContainer(*rt, expected)
			if ierr != nil {
				return ocHandleTopError(ierr)
			}
			if !info.exists {
				continue
			}
			if !info.labelsKnown {
				return ocHandleTopError(ocNewErr("cannot verify labels of existing container "+expected+"; refusing to stop/replace it", 2))
			}
			if !ocLabelsOwned(info.labels, rhash, context, work) {
				return ocHandleTopError(ocNewErr("container "+expected+
					" exists but is not owned by this runtime/context (foreign); refusing to stop or replace it", 2))
			}
			rm := ocRunRuntime(rt.path, []string{"rm", "-f", expected}, 15000, nil)
			if rm.status != 0 {
				after, aerr := ocInspectContainer(*rt, expected)
				if aerr != nil || after.exists {
					return ocHandleTopError(ocNewErr("failed to remove stale owned container "+expected+
						": "+ocRuntimeTail(&rm, 500), 1))
				}
			}
		}
	}
	ensureOutput := []string{}
	if err := ocEnsureImage(*rt, image, &ensureOutput); err != nil {
		return ocHandleTopError(err)
	}
	if _, err := ocValidateRuntimePath(runtime, true); err != nil {
		return ocHandleTopError(err)
	}
	if _, err := ocEnsurePrivateDir(metadataDir, "opencode metadata dir"); err != nil {
		return ocHandleTopError(err)
	}
	finalLogPath, err := ocEnsureLogFile(metadataDir)
	if err != nil {
		return ocHandleTopError(err)
	}
	dataDir := filepath.Join(runtime, "opencode-data")
	if _, err := ocEnsurePrivateDir(dataDir, "private opencode data dir"); err != nil {
		return ocHandleTopError(err)
	}
	home := ocHomeFallback()
	slug := "opencode-" + ocSanitizeContext(context) + "-" + ocRuntimeHash(runtime)[:8]
	worktreeDir := filepath.Join(home, "worktrees", slug)
	if _, err := ocEnsureWorktreeRoot(worktreeDir, "worktree root"); err != nil {
		return ocHandleTopError(err)
	}
	for _, part := range ensureOutput {
		text := ocRedact(part)
		if strings.TrimSpace(text) != "" {
			ocLogLine(finalLogPath, strings.TrimSpace(text))
		}
	}
	if _, err := ocCleanStaleMetadataFiles(metadataDir); err != nil {
		return ocHandleTopError(err)
	}
	authSource, err := ocPrepareAuthSource(metadataDir)
	if err != nil {
		return ocHandleTopError(err)
	}
	pwBytes := make([]byte, 24)
	_, _ = rand.Read(pwBytes)
	password := base64.RawURLEncoding.EncodeToString(pwBytes)
	ocRegisterSecret(password)
	ocRegisterSecret("opencode:" + password)
	ocRegisterSecret(ocBasicAuth(password))
	if err := ocWritePrivateFile(filepath.Join(metadataDir, "password"), password, "password"); err != nil {
		return ocHandleTopError(err)
	}
	name := ocExpectedContainerName(runtime, context)
	rhash := ocRuntimeHash(runtime)
	config := ocBuildConfig(work, worktreeDir)
	opencodeBin := ""
	if opts.opencodeBin != nil {
		opencodeBin = *opts.opencodeBin
	}
	args, err := ocBuildRunArgs(ocBuildRunStruct{
		name: name, image: image, rhash: rhash, context: context, work: work,
		worktreeDir: worktreeDir, dataDir: dataDir, authSource: authSource,
		extraMounts: ocExtraMountsFor(work, opts.home), config: config,
		tz: ocResolveTz(), opencodeBin: opencodeBin, port: opts.port,
	})
	if err != nil {
		return ocHandleTopError(err)
	}
	runEnv := ocEnvWithOverrides(map[string]string{"OPENCODE_PASSWORD": password})
	ocLogLine(finalLogPath, "starting container="+name+" runtime="+rt.kind+" image="+image+
		" work="+work+" context="+context+" data="+dataDir)
	run := ocRunRuntime(rt.path, args, 30000, runEnv)
	if strings.TrimSpace(run.stdout) != "" {
		ocLogLine(finalLogPath, "docker run output: "+strings.TrimSpace(run.stdout))
	}
	if strings.TrimSpace(run.stderr) != "" {
		ocLogLine(finalLogPath, "docker run stderr: "+strings.TrimSpace(run.stderr))
	}
	if run.hasErr || run.status != 0 {
		ocLogLine(finalLogPath, "container start failed: "+ocRuntimeTail(&run, 500))
		ocCleanupFailedRunContainer(*rt, name, run.stdout, func(labels map[string]string) bool {
			return ocLabelsOwned(labels, rhash, context, work)
		})
		_, _ = ocCleanStaleMetadataFiles(metadataDir)
		tail := ocRuntimeTail(&run, 500)
		if tail == "" {
			tail = "no output"
		}
		status := run.status
		if run.hasErr {
			status = 1
		}
		return ocHandleTopError(ocNewErr("container runtime failed to start "+name+" ("+
			rt.kind+" run exit "+strconv.Itoa(status)+"): "+tail, 1))
	}
	port, perr := ocDiscoverPort(*rt, name)
	if perr != nil {
		ocLogLine(finalLogPath, "port discovery failed: "+perr.Error())
		info, ierr := ocInspectContainer(*rt, name)
		if ierr == nil && info.exists && info.labelsKnown && ocLabelsOwned(info.labels, rhash, context, work) {
			_ = ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
		}
		_, _ = ocCleanStaleMetadataFiles(metadataDir)
		ocFetchContainerLogs(*rt, name, finalLogPath)
		return ocHandleTopError(perr)
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	timeout := ocHealthTimeoutMs(ocDefaultHealthTimeoutMs, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
	ocLogLine(finalLogPath, "waiting for "+url+"/api/info")
	health := ocCheckHealth(url, password, timeout, rt, name, finalLogPath)
	if !health.ok {
		ocLogLine(finalLogPath, "health check failed: "+health.why)
		ocFetchContainerLogs(*rt, name, finalLogPath)
		info, ierr := ocInspectContainer(*rt, name)
		if ierr == nil && info.exists && info.labelsKnown && ocLabelsOwned(info.labels, rhash, context, work) {
			_ = ocRunRuntime(rt.path, []string{"stop", "-t", "2", name}, 15000, nil)
			_ = ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
		}
		_, _ = ocCleanStaleMetadataFiles(metadataDir)
		return ocHandleTopError(ocNewErr("opencode container "+name+" failed health check: "+health.why, 1))
	}
	pid := os.Getpid()
	if info, ierr := ocInspectContainer(*rt, name); ierr == nil && info.pid != nil {
		pid = *info.pid
	}
	meta = map[string]any{
		"url": url, "port": port, "pid": pid, "container": name, "runtime": rt.kind,
		"work": work, "context": context, "image": image, "version": health.version,
	}
	if err := ocWriteServerMeta(metadataDir, meta); err != nil {
		return ocHandleTopError(err)
	}
	ocLogLine(finalLogPath, "container ready container="+name+" runtime="+rt.kind+
		" url="+url+" version="+health.version)
	ocSeedCredentials(url, password, finalLogPath, nil, true)
	ocFetchContainerLogs(*rt, name, finalLogPath)
	fmt.Fprint(ocStderr, "trich-opencode: started container="+name+" runtime="+rt.kind+
		" url="+url+" log="+finalLogPath+"\n")
	return ocLaunchNative(opts, runtime, work, url, password)
}

func metaString(meta map[string]any, key string) string {
	s, _ := meta[key].(string)
	return s
}

func metaPortOf(meta map[string]any) int {
	n, _ := ocJSONInt(meta["port"])
	return n
}

// ---- resume / restart ----

func ocResumeMismatch(option, savedValue, requestedValue, runtime, bufferID string) error {
	return ocNewErrCode("resume spec mismatch for buffer "+bufferID+" option "+option+
		": saved="+savedValue+" requested="+requestedValue+
		"; refusing to mutate container/metadata", 2, "refused")
}

func ocRequireResumeSpec(meta *ocBufferMeta, metadataDir string) error {
	missing := []string{}
	if meta.work == "" {
		missing = append(missing, "work")
	}
	if !meta.worktreePresent || meta.worktree == "" {
		missing = append(missing, "worktree_dir")
	}
	if !meta.dataDirPresent || meta.dataDir == "" {
		missing = append(missing, "data_dir")
	}
	if !meta.authPathPresent || meta.authPath == "" {
		missing = append(missing, "auth_path")
	}
	if !meta.homePresent || meta.home == "" {
		missing = append(missing, "home")
	}
	if meta.image == "" {
		missing = append(missing, "image")
	}
	if !meta.mountsPresent {
		missing = append(missing, "mounts")
	}
	if len(missing) > 0 {
		return ocNewErrCode("saved server spec is incomplete (missing "+strings.Join(missing, ", ")+"): "+
			filepath.Join(metadataDir, "server.json"), 1, "not_found")
	}
	return nil
}

func ocEmitResumeError(opts *ocContainerOpts, err error) int {
	code, jsonCode := ocErrDetails(err, 1)
	msg := err.Error()
	if ce, ok := err.(*ocCliError); ok {
		msg = ce.message
	}
	payload := struct {
		Schema   string `json:"schema"`
		OK       bool   `json:"ok"`
		Command  string `json:"command"`
		Code     string `json:"code"`
		ExitCode int    `json:"exit_code"`
		Message  string `json:"message"`
	}{
		Schema: ocSchemaError, OK: false, Command: "resume", Code: jsonCode,
		ExitCode: code, Message: ocRedact(msg),
	}
	fmt.Fprint(ocStderr, ocJSONString(payload)+"\n")
	if opts != nil && opts.json {
		ocPrintJSON(payload)
	}
	return code
}

func ocPrepareResumeStart(meta *ocBufferMeta, metadataDir string) (string, error) {
	homeOpt := meta.home
	home := meta.home
	work, err := ocValidateWork(&meta.work, &homeOpt)
	if err != nil {
		return "", ocNewErrCode("saved work directory is not accessible: "+meta.work, 1, "not_found")
	}
	if work != meta.work {
		return "", ocNewErrCode("saved work path resolves differently: saved="+meta.work+
			" resolved="+work+"; refusing to start", 2, "refused")
	}
	for _, m := range meta.mounts {
		info, _, merr := ocCanonicalizeHostPath(m.Path, "saved selected mount", home,
			ocCanonOpts{mustExist: true, kind: "dir"})
		if merr != nil {
			var ce *ocCliError
			if errors.As(merr, &ce) {
				return "", ocNewErrCode("saved selected mount path is not accessible/unsafe: "+m.Path+
					" ("+merr.Error()+"); refusing to start", 2, "refused")
			}
			return "", merr
		}
		if info != m.Path {
			return "", ocNewErrCode("saved selected mount path resolves differently: saved="+m.Path+
				" resolved="+info+"; refusing to start", 2, "refused")
		}
	}
	for _, spec := range []struct{ label, saved string }{
		{"saved worktree root", meta.worktree}, {"saved data dir", meta.dataDir},
	} {
		if spec.saved == "" {
			continue
		}
		info, _, merr := ocCanonicalizeHostPath(spec.saved, spec.label, home, ocCanonOpts{kind: "dir"})
		if merr != nil {
			var ce *ocCliError
			if errors.As(merr, &ce) {
				return "", ocNewErrCode(spec.label+" is not accessible/unsafe: "+spec.saved+
					" ("+merr.Error()+"); refusing to start", 2, "refused")
			}
			return "", merr
		}
		if info != spec.saved {
			return "", ocNewErrCode(spec.label+" path resolves differently: saved="+spec.saved+
				" resolved="+info+"; refusing to start", 2, "refused")
		}
	}
	placeholder, _, perr := ocCanonicalizeHostPath(filepath.Join(metadataDir, "auth-placeholder.json"),
		"auth placeholder", home, ocCanonOpts{})
	if perr != nil {
		return "", perr
	}
	if meta.authPath != placeholder {
		info, _, aerr := ocCanonicalizeHostPath(meta.authPath, "saved auth path", home,
			ocCanonOpts{mustExist: true, kind: "file"})
		if aerr != nil {
			return "", ocNewErrCode("saved auth path is not accessible (refusing to modify host auth): "+
				meta.authPath, 2, "refused")
		}
		if info != meta.authPath {
			return "", ocNewErrCode("saved auth path resolves differently: saved="+meta.authPath+
				" resolved="+info+"; refusing to start", 2, "refused")
		}
	}
	return placeholder, nil
}

func ocStartBufferFromResumeSpec(meta *ocBufferMeta, rt ocRuntime, runtime, metadataDir, placeholder string) (*ocEnsureResult, error) {
	ocRegisterHostAuthSecrets()
	ocRegisterAuthSecretsForPath(meta.authPath)
	rhash := ocRuntimeHash(runtime)
	image := ocNormalizeImageName(meta.image)
	ensureOutput := []string{}
	if err := ocEnsureImage(rt, image, &ensureOutput); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(runtime, "runtime dir"); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(filepath.Join(runtime, "opencode"), "opencode metadata dir"); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(filepath.Join(runtime, "opencode", "buffers"), "buffer metadata root"); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(metadataDir, "buffer metadata dir"); err != nil {
		return nil, err
	}
	if _, err := ocEnsurePrivateDir(meta.dataDir, "private opencode data dir"); err != nil {
		return nil, err
	}
	if _, err := ocEnsureWorktreeRoot(meta.worktree, "worktree root"); err != nil {
		return nil, err
	}
	if meta.authPath == placeholder {
		if st, _ := ocLstatSafe(placeholder); st == nil {
			if err := ocWritePrivateFile(placeholder, "{}\n", "auth placeholder"); err != nil {
				return nil, err
			}
		}
	}
	finalLogPath, err := ocEnsureLogFile(metadataDir)
	if err != nil {
		return nil, err
	}
	for _, part := range ensureOutput {
		text := ocRedact(part)
		if strings.TrimSpace(text) != "" {
			ocLogLine(finalLogPath, strings.TrimSpace(text))
		}
	}
	pwBytes := make([]byte, 24)
	_, _ = rand.Read(pwBytes)
	password := base64.RawURLEncoding.EncodeToString(pwBytes)
	ocRegisterSecret(password)
	ocRegisterSecret("opencode:" + password)
	ocRegisterSecret(ocBasicAuth(password))
	if err := ocWritePrivateFile(filepath.Join(metadataDir, "password"), password, "password"); err != nil {
		return nil, err
	}
	name, err := ocExpectedBufferContainerName(runtime, meta.context, meta.bufferID)
	if err != nil {
		return nil, err
	}
	config := ocConfigMap(meta.work, meta.worktree, meta.home, meta.mounts)
	opencodeBin := meta.opencodeBin
	args, err := ocBuildBufferRunArgs(ocBuildRunStruct{
		name: name, image: image, rhash: rhash, context: meta.context,
		work: meta.work, worktreeDir: meta.worktree, dataDir: meta.dataDir,
		authPath: meta.authPath, home: meta.home, bufferID: meta.bufferID,
		workspaceID: meta.workspaceID, port: meta.explicitPort,
		selected: meta.mounts, config: config, tz: ocResolveTz(),
		opencodeBin: opencodeBin,
	})
	if err != nil {
		return nil, err
	}
	runEnv := ocEnvWithOverrides(map[string]string{"OPENCODE_PASSWORD": password})
	ocLogLine(finalLogPath, "resuming container="+name+" runtime="+rt.kind+" image="+image+
		" work="+meta.work+" buffer="+meta.bufferID+" workspace="+meta.workspaceID+
		" context="+meta.context+" data="+meta.dataDir+" mounts="+strconv.Itoa(len(meta.mounts)))
	run := ocRunRuntime(rt.path, args, 30000, runEnv)
	if strings.TrimSpace(run.stdout) != "" {
		ocLogLine(finalLogPath, "docker run output: "+strings.TrimSpace(run.stdout))
	}
	if strings.TrimSpace(run.stderr) != "" {
		ocLogLine(finalLogPath, "docker run stderr: "+strings.TrimSpace(run.stderr))
	}
	if run.hasErr || run.status != 0 {
		ocLogLine(finalLogPath, "container start failed: "+ocRuntimeTail(&run, 500))
		ocCleanupFailedRunContainer(rt, name, run.stdout, func(labels map[string]string) bool {
			return ocLabelsOwnedBuffer(labels, rhash, meta.context, meta.work, meta.bufferID, meta.workspaceID)
		})
		tail := ocRuntimeTail(&run, 500)
		if tail == "" {
			tail = "no output"
		}
		status := run.status
		if run.hasErr {
			status = 1
		}
		return nil, ocNewErrCode("container runtime failed to start "+name+" ("+
			rt.kind+" run exit "+strconv.Itoa(status)+"): "+tail, 1, "start_failed")
	}
	containerId := ocSanitizeContainerId(run.stdout)
	port, perr := ocDiscoverPort(rt, name)
	if perr != nil {
		ocLogLine(finalLogPath, "port discovery failed: "+perr.Error())
		info, ierr := ocInspectContainer(rt, name)
		if ierr == nil && info.exists && info.labelsKnown &&
			ocLabelsOwnedBuffer(info.labels, rhash, meta.context, meta.work, meta.bufferID, meta.workspaceID) {
			_ = ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
		}
		return nil, perr
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	timeout := ocHealthTimeoutMs(ocDefaultHealthTimeoutMs, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
	ocLogLine(finalLogPath, "waiting for "+url+"/api/info")
	health := ocCheckHealth(url, password, timeout, &rt, name, finalLogPath)
	if !health.ok {
		ocLogLine(finalLogPath, "health check failed: "+health.why)
		ocFetchContainerLogs(rt, name, finalLogPath)
		info, ierr := ocInspectContainer(rt, name)
		if ierr == nil && info.exists && info.labelsKnown &&
			ocLabelsOwnedBuffer(info.labels, rhash, meta.context, meta.work, meta.bufferID, meta.workspaceID) {
			_ = ocRunRuntime(rt.path, []string{"stop", "-t", "2", name}, 15000, nil)
			_ = ocRunRuntime(rt.path, []string{"rm", "-f", name}, 15000, nil)
		}
		return nil, ocNewErrCode("opencode container "+name+" failed health check: "+health.why, 1, "start_failed")
	}
	pid := os.Getpid()
	if info, ierr := ocInspectContainer(rt, name); ierr == nil && info.pid != nil {
		pid = *info.pid
	}
	next := &ocBufferMeta{
		url: url, port: port, pid: pid, container: name, containerID: containerId,
		runtime: rt.kind, runtimeKind: rt.kind, runtimeKindPresent: true,
		context: meta.context, work: meta.work, image: image, version: health.version,
		bufferID: meta.bufferID, workspaceID: meta.workspaceID,
		worktree: meta.worktree, worktreePresent: true,
		dataDir: meta.dataDir, dataDirPresent: true,
		authPath: meta.authPath, authPathPresent: true,
		home: meta.home, homePresent: true,
		opencodeBin: meta.opencodeBin, opencodeBinPresent: meta.opencodeBinPresent,
		explicitPort: meta.explicitPort, explicitPortPresent: meta.explicitPortPresent,
		mounts: append([]containerMount(nil), meta.mounts...), mountsPresent: true,
		mountsCanonical: ocMountsCanon(meta.mounts),
		mountsHash:      ocSha256(ocMountsCanon(meta.mounts)),
	}
	if err := ocWriteBufferMeta(metadataDir, next); err != nil {
		return nil, err
	}
	ocLogLine(finalLogPath, "container ready container="+name+" buffer="+meta.bufferID+
		" runtime="+rt.kind+" url="+url+" version="+next.version)
	keys := ocReadHostAuthKeys(meta.authPath, false)
	ocSeedCredentials(url, password, finalLogPath, keys, false)
	ocFetchContainerLogs(rt, name, finalLogPath)
	fmt.Fprint(ocStderr, "trich-opencode: started container="+name+" buffer="+meta.bufferID+
		" runtime="+rt.kind+" url="+url+" log="+finalLogPath+"\n")
	return &ocEnsureResult{
		meta: next, rt: rt, runtime: runtime, password: password, url: url,
		port: port, logPath: finalLogPath, metadataDir: metadataDir, action: "started",
	}, nil
}

func ocResumeCmdInner(opts *ocContainerOpts) (*ocEnsureResult, error) {
	if opts.bufferID == nil && opts.workspaceID == nil {
		return nil, ocNewErrCode("--buffer-id or --workspace-id is required for resume", 2, "refused")
	}
	runtime := ocResolveRuntimeArg(opts.runtime)
	if st, _ := ocLstatSafe(runtime); st == nil {
		return nil, ocNewErrCode("buffer metadata not found for runtime "+runtime, 1, "not_found")
	}
	if _, err := ocValidateRuntimePath(runtime, false); err != nil {
		return nil, err
	}
	ident, err := ocResolveBufferIdentityLookup(runtime, opts)
	if err != nil {
		return nil, err
	}
	lock, err := ocAcquireBufferLock(runtime, ident.bufferID)
	if err != nil {
		return nil, err
	}
	defer ocReleaseBufferLock(lock)
	return ocResumeCmdLocked(opts, runtime, ident)
}

func ocResumeCmdLocked(opts *ocContainerOpts, runtime string, ident *ocIdentityLookup) (*ocEnsureResult, error) {
	buffersDir := filepath.Join(runtime, "opencode", "buffers")
	for _, d := range []struct{ dir, label string }{
		{filepath.Join(runtime, "opencode"), "opencode metadata dir"},
		{buffersDir, "buffer metadata root"},
	} {
		if st, _ := ocLstatSafe(d.dir); st == nil {
			return nil, ocNewErrCode("buffer metadata not found: "+d.dir, 1, "not_found")
		}
		if _, err := ocEnsurePrivateDir(d.dir, d.label); err != nil {
			return nil, err
		}
	}
	metadataDir := filepath.Join(buffersDir, ident.bufferID)
	if st, _ := ocLstatSafe(metadataDir); st == nil {
		return nil, ocNewErrCode("buffer metadata not found for "+ident.bufferID+": "+metadataDir, 1, "not_found")
	}
	if _, err := ocEnsurePrivateDir(metadataDir, "buffer metadata dir"); err != nil {
		return nil, err
	}
	meta, err := ocLoadBufferMeta(metadataDir, runtime, ident.bufferID, true)
	if err != nil {
		return nil, err
	}
	if meta == nil {
		return nil, ocNewErrCode("server metadata not found: "+filepath.Join(metadataDir, "server.json"), 1, "not_found")
	}
	ocRegisterHostAuthSecrets()
	ocRegisterAuthSecretsForPath(meta.authPath)
	if err := ocRequireResumeSpec(meta, metadataDir); err != nil {
		return nil, err
	}
	if ident.explicitWorkspace && meta.workspaceID != ident.workspaceID {
		return nil, ocResumeMismatch("workspace", meta.workspaceID, ident.workspaceID, runtime, meta.bufferID)
	}
	if opts.contextProvided && opts.contextID != meta.context {
		return nil, ocResumeMismatch("context", meta.context, opts.contextID, runtime, meta.bufferID)
	}
	if opts.workProvided {
		work, werr := ocValidateWork(opts.work, &meta.home)
		if werr != nil {
			return nil, werr
		}
		if work != meta.work {
			return nil, ocResumeMismatch("work", meta.work, work, runtime, meta.bufferID)
		}
	}
	if opts.homeProvided {
		home, herr := ocResolveHomeDir(opts)
		if herr != nil {
			return nil, herr
		}
		if home != meta.home {
			return nil, ocResumeMismatch("home", meta.home, home, runtime, meta.bufferID)
		}
	}
	if opts.imageProvided && !ocImagesEquivalent(meta.image, opts.image) {
		return nil, ocResumeMismatch("image", meta.image, opts.image, runtime, meta.bufferID)
	}
	if opts.runtimeKindProvided && opts.runtimeKind != "auto" && opts.runtimeKind != meta.runtime {
		return nil, ocResumeMismatch("runtime-kind", meta.runtime, opts.runtimeKind, runtime, meta.bufferID)
	}
	if opts.portProvided {
		savedPort := "ephemeral"
		if meta.explicitPort != nil {
			savedPort = strconv.Itoa(*meta.explicitPort)
		}
		if meta.explicitPort == nil || *opts.port != *meta.explicitPort {
			return nil, ocResumeMismatch("port", savedPort, strconv.Itoa(*opts.port), runtime, meta.bufferID)
		}
	}
	if opts.worktreeProvided {
		wt, _, werr := ocCanonicalizeHostPath(*opts.worktreeDir, "--worktree-dir", meta.home, ocCanonOpts{kind: "dir"})
		if werr != nil {
			return nil, werr
		}
		if wt != meta.worktree {
			return nil, ocResumeMismatch("worktree-dir", meta.worktree, wt, runtime, meta.bufferID)
		}
	}
	if opts.dataProvided {
		dd, _, derr := ocCanonicalizeHostPath(*opts.dataDir, "--data-dir", meta.home, ocCanonOpts{kind: "dir"})
		if derr != nil {
			return nil, derr
		}
		if dd != meta.dataDir {
			return nil, ocResumeMismatch("data-dir", meta.dataDir, dd, runtime, meta.bufferID)
		}
	}
	if opts.authProvided {
		ap, _, aerr := ocCanonicalizeHostPath(*opts.authPath, "--auth-path", meta.home, ocCanonOpts{kind: "file"})
		if aerr != nil {
			return nil, aerr
		}
		if ap != meta.authPath {
			return nil, ocResumeMismatch("auth-path", meta.authPath, ap, runtime, meta.bufferID)
		}
	}
	reqBin := ""
	if opts.opencodeBin != nil {
		reqBin = *opts.opencodeBin
	}
	if opts.opencodeBinProvided && reqBin != meta.opencodeBin {
		return nil, ocResumeMismatch("opencode-bin", meta.opencodeBin, reqBin, runtime, meta.bufferID)
	}
	if opts.extraProvided || opts.selectedProvided {
		selection, serr := ocSelectExtraMounts(meta.home, opts.added, opts.selected, opts.selectedProvided, meta.work)
		if serr != nil {
			var ce *ocCliError
			if errors.As(serr, &ce) && ce.code == 2 {
				return nil, ocResumeMismatch("mounts", ocMountsCanon(meta.mounts),
					"invalid selection: "+serr.Error(), runtime, meta.bufferID)
			}
			return nil, serr
		}
		if ocMountsCanon(selection.selected) != ocMountsCanon(meta.mounts) {
			return nil, ocResumeMismatch("mounts", ocMountsCanon(meta.mounts),
				ocMountsCanon(selection.selected), runtime, meta.bufferID)
		}
	}
	expected, _ := ocExpectedBufferContainerName(runtime, meta.context, meta.bufferID)
	if !ocIsExpectedBufferContainerName(meta.container, runtime, meta.context, meta.bufferID) {
		return nil, ocNewErrCode("server metadata container \""+meta.container+
			"\" does not match expected container \""+expected+"; refusing to reuse or start", 2, "refused")
	}
	rhash := ocRuntimeHash(runtime)
	rt, rerr := ocFindRecordedRuntime(meta.runtime)
	if rerr != nil {
		return nil, rerr
	}
	info, ierr := ocInspectContainer(rt, meta.container)
	if ierr != nil {
		return nil, ierr
	}
	if info.exists {
		if !info.labelsKnown {
			return nil, ocNewErrCode("cannot verify labels of existing container "+meta.container+
				"; refusing to resume it", 2, "refused")
		}
		if !ocLabelsOwnedBuffer(info.labels, rhash, meta.context, meta.work, meta.bufferID, meta.workspaceID) {
			return nil, ocNewErrCode("container "+meta.container+
				" exists but is not owned by this runtime/context/buffer (foreign or mismatched labels); refusing to resume it",
				2, "refused")
		}
		if info.running && !opts.restart {
			port, perr := ocDiscoverPort(rt, meta.container)
			if perr != nil {
				return nil, perr
			}
			url := "http://127.0.0.1:" + strconv.Itoa(port)
			passwordPtr, pwErr := ocReadPassword(metadataDir)
			if pwErr != nil {
				return nil, pwErr
			}
			if passwordPtr == nil {
				return nil, ocNewErrCode("live container "+meta.container+
					" has no valid password metadata; refusing to reuse it", 2, "refused")
			}
			password := *passwordPtr
			timeout := ocHealthTimeoutMs(ocDefaultHealthTimeoutMs, "TRICH_OPENCODE_HEALTH_TIMEOUT_MS")
			health := ocCheckHealth(url, password, timeout, &rt, meta.container, "")
			if !health.ok {
				return nil, ocNewErrCode("live container "+meta.container+" failed health check: "+
					health.why+"; refusing to reuse it", 2, "refused")
			}
			if port != meta.port || url != meta.url {
				meta.port = port
				meta.url = url
			}
			if health.version != "" {
				meta.version = health.version
			}
			if info.pid != nil {
				meta.pid = *info.pid
			}
			if !meta.runtimeKindPresent {
				meta.runtimeKind = meta.runtime
			}
			if err := ocWriteBufferMeta(metadataDir, meta); err != nil {
				return nil, err
			}
			logPath, lerr := ocEnsureLogFile(metadataDir)
			if lerr != nil {
				return nil, lerr
			}
			ocLogLine(logPath, "reusing container="+meta.container+" buffer="+meta.bufferID+
				" workspace="+meta.workspaceID+" runtime="+rt.kind+" url="+url+" version="+meta.version)
			ocFetchContainerLogs(rt, meta.container, logPath)
			keys := ocReadHostAuthKeys(meta.authPath, false)
			ocSeedCredentials(url, password, logPath, keys, false)
			fmt.Fprint(ocStderr, "trich-opencode: reusing container="+meta.container+
				" buffer="+meta.bufferID+" runtime="+rt.kind+" url="+url+" log="+logPath+"\n")
			return &ocEnsureResult{
				meta: meta, rt: rt, runtime: runtime, password: password, url: url,
				port: port, logPath: logPath, metadataDir: metadataDir, action: "reused",
			}, nil
		}
		placeholder, perr := ocPrepareResumeStart(meta, metadataDir)
		if perr != nil {
			return nil, perr
		}
		if info.running {
			stop := ocRunRuntime(rt.path, []string{"stop", "-t", "2", meta.container}, 15000, nil)
			if stop.status != 0 {
				after, aerr := ocInspectContainer(rt, meta.container)
				if aerr != nil || (after.exists && after.running) {
					return nil, ocNewErrCode("failed to stop container "+meta.container+": "+
						ocRuntimeTail(&stop, 500), 1, "refused")
				}
			}
		}
		rm := ocRunRuntime(rt.path, []string{"rm", "-f", meta.container}, 15000, nil)
		if rm.status != 0 {
			after, aerr := ocInspectContainer(rt, meta.container)
			if aerr != nil || after.exists {
				label := "stale "
				if opts.restart {
					label = ""
				}
				return nil, ocNewErrCode("failed to remove "+label+"owned container "+meta.container+
					": "+ocRuntimeTail(&rm, 500), 1, "refused")
			}
		}
		logPath, lerr := ocEnsureLogFile(metadataDir)
		if lerr != nil {
			return nil, lerr
		}
		prefix := "stale container cleaned for "
		if opts.restart {
			prefix = "restarting container="
		}
		ocLogLine(logPath, prefix+expected+" buffer="+meta.bufferID)
		return ocStartBufferFromResumeSpec(meta, rt, runtime, metadataDir, placeholder)
	}
	placeholder, perr := ocPrepareResumeStart(meta, metadataDir)
	if perr != nil {
		return nil, perr
	}
	return ocStartBufferFromResumeSpec(meta, rt, runtime, metadataDir, placeholder)
}

func ocResumeCmd(opts *ocContainerOpts) int {
	result, err := ocResumeCmdInner(opts)
	if err != nil {
		return ocEmitResumeError(opts, err)
	}
	ocPrintJSON(ocBufferEnsureSummary(result))
	return 0
}

func ocRestartCmd(opts *ocContainerOpts) int {
	copyOpts := *opts
	copyOpts.restart = true
	return ocResumeCmd(&copyOpts)
}

func ocHandleTopError(err error) int {
	code, _ := ocErrDetails(err, 1)
	msg := err.Error()
	if ce, ok := err.(*ocCliError); ok {
		msg = ce.message
	}
	fmt.Fprint(ocStderr, "trich-opencode: "+ocRedact(msg)+"\n")
	return code
}

var _ = time.Second
var _ = syscall.SIGTERM
