package logic

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Native stale-state handling for the default repo supervisor ensure/resume
// path. It mirrors the Node supervisor's ensureBufferCore cleanup for owned
// stale/stopped containers and stale metadata, while keeping foreign,
// uncertain, live-mismatch, unsafe, and error cases on the Node fallback so
// its exact refusals and error text remain the contract.

var nativeStaleMetadataFiles = []string{
	"server.json", "password", "password.env", "auth-placeholder.json",
}

func nativeCreatePidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		s := string(data)
		if closeIdx := strings.LastIndex(s, ")"); closeIdx >= 0 && closeIdx+2 < len(s) {
			state := s[closeIdx+2]
			if state == 'Z' || state == 'X' {
				return false
			}
		}
	}
	return true
}

func nativeCreateStaleMetadataRemovable(metadataDir string) bool {
	for _, name := range nativeStaleMetadataFiles {
		path := filepath.Join(metadataDir, name)
		fi, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !nativeCreatePrivateFileOK(fi, false) {
			return false
		}
	}
	return true
}

func nativeCreateStaleLogPathSafe(logPath string) bool {
	fi, err := os.Lstat(logPath)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	return nativeCreatePrivateFileOK(fi, true)
}

func nativeCreateRemoveContainerForce(rtPath, name string) bool {
	code, _, _, err := nativeRun(rtPath, []string{"rm", "-f", name}, 15*time.Second)
	if err != nil || code != 0 {
		after, aerr := nativeInspect(rtPath, name)
		if aerr != nil || after.exists {
			return false
		}
	}
	return true
}

func nativeEnsureMetaMatchesRequest(meta nativeBufferMeta, req containerSupervisorRequest,
	runtimeKind, home, work, dataDir, worktreeDir, authPath, image string,
	selection nativeCreateSelection) bool {
	if meta.BufferID != req.BufferID || meta.WorkspaceID != req.WorkspaceID {
		return false
	}
	if runtimeKind != "auto" && runtimeKind != meta.Runtime {
		return false
	}
	if meta.Context != req.ContextID || meta.Work != work {
		return false
	}
	if meta.Worktree != worktreeDir || meta.DataDir != dataDir ||
		meta.AuthPath != authPath || meta.Home != home {
		return false
	}
	if nativeCreateNormalizeImage(meta.Image) != nativeCreateNormalizeImage(image) {
		return false
	}
	if meta.OpencodeBinPresent && meta.OpencodeBin != "" {
		return false
	}
	return meta.MountsCanonical == nativeMountsCanonicalJSON(selection.selected)
}

func nativeEnsureCleanupStale(req containerSupervisorRequest, runtime, runtimeKind, rtPath,
	metadataDir, home, work, dataDir, worktreeDir, authPath, image string,
	selection nativeCreateSelection, names []string) bool {
	serverPath := filepath.Join(metadataDir, "server.json")
	if fi, err := os.Lstat(serverPath); err == nil {
		if !nativeCreatePrivateFileOK(fi, true) {
			return false
		}
		meta, ok := nativeReadBufferMeta(metadataDir, req.BufferID)
		if !ok {
			return false
		}
		expectedMeta := false
		for _, name := range nativeExpectedBufferNames(runtime, meta.Context, meta.BufferID) {
			if name == meta.Container {
				expectedMeta = true
				break
			}
		}
		if !expectedMeta {
			return false
		}
		if nativeCreatePidAlive(meta.Pid) &&
			!nativeEnsureMetaMatchesRequest(meta, req, runtimeKind, home, work,
				dataDir, worktreeDir, authPath, image, selection) {
			return false
		}
		metaRT := nativeFindRuntime(meta.Runtime)
		if metaRT == "" {
			return false
		}
		info, ierr := nativeInspect(metaRT, meta.Container)
		if ierr != nil {
			return false
		}
		if info.exists && info.running {
			// A live container belongs to reuse or to Node's exact refusal
			// (mismatch/foreign/unhealthy); never replace it here.
			return false
		}
		if info.exists {
			if !info.labelsKnown {
				return false
			}
			rhash := nativeRuntimeHash(runtime)
			if !nativeLabelsOwnedBuffer(info.labels, rhash, meta.Context, meta.Work,
				meta.BufferID, meta.WorkspaceID) {
				return false
			}
		}
		// Validate every stale file and the log path before mutating so an
		// unsafe metadata/log path falls back with Node's original state.
		if !nativeCreateStaleMetadataRemovable(metadataDir) {
			return false
		}
		logPath := filepath.Join(metadataDir, "opencode.log")
		if !nativeCreateStaleLogPathSafe(logPath) {
			return false
		}
		if info.exists {
			if !nativeCreateRemoveContainerForce(metaRT, meta.Container) {
				return false
			}
			if !nativeCreateCleanStaleMetadataFiles(metadataDir) {
				return false
			}
			if !nativeCreateEnsureLogFile(logPath) {
				return false
			}
			nativeCreateLogLine(logPath, nil,
				"stale container/state cleaned for "+names[0]+" buffer="+req.BufferID)
		} else {
			if !nativeCreateCleanStaleMetadataFiles(metadataDir) {
				return false
			}
			if !nativeCreateEnsureLogFile(logPath) {
				return false
			}
			nativeCreateLogLine(logPath, nil,
				"stale metadata cleaned (container "+meta.Container+" gone)")
		}
	} else if !os.IsNotExist(err) {
		return false
	}

	// No live metadata: remove owned candidate containers (including legacy
	// names), refusing foreign/unknown labels and leaving those to Node.
	rhash := nativeRuntimeHash(runtime)
	for _, candidate := range names {
		info, ierr := nativeInspect(rtPath, candidate)
		if ierr != nil {
			return false
		}
		if !info.exists {
			continue
		}
		if !info.labelsKnown {
			return false
		}
		if !nativeLabelsOwnedBuffer(info.labels, rhash, req.ContextID, work,
			req.BufferID, req.WorkspaceID) {
			return false
		}
		if !nativeCreateRemoveContainerForce(rtPath, candidate) {
			return false
		}
	}
	return true
}
