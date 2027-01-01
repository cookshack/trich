package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type nativeStaleFixture struct {
	*nativeCreateFastFixture
	container string
	metaPath  string
	logPath   string
}

func newNativeStaleFixture(t *testing.T) *nativeStaleFixture {
	t.Helper()
	fx := newNativeCreateFastFixture(t, true)
	nativeActionTestDirs(t, fx.runtimeDir, fx.metadataDir)
	container := nativeExpectedBufferNames(fx.runtimeDir, fx.req.ContextID, fx.req.BufferID)[0]
	return &nativeStaleFixture{
		nativeCreateFastFixture: fx,
		container:               container,
		metaPath:                filepath.Join(fx.metadataDir, "server.json"),
		logPath:                 filepath.Join(fx.metadataDir, "opencode.log"),
	}
}

func (fx *nativeStaleFixture) writeMeta(t *testing.T, container string, pid int) []byte {
	t.Helper()
	selection, ok := nativeCreateSelectionForMounts(fx.req.Mounts, fx.home, fx.work, "")
	if !ok {
		t.Fatal("failed to resolve stale fixture mount selection")
	}
	canonical := nativeMountsCanonicalJSON(selection.selected)
	mounts := make([]map[string]any, 0, len(selection.selected))
	selectedPaths := make([]string, 0, len(selection.selected))
	for _, m := range selection.selected {
		mounts = append(mounts, map[string]any{"path": m.Path, "ro": m.Ro})
		selectedPaths = append(selectedPaths, m.Path)
	}
	worktree := filepath.Join(fx.home, "worktrees", fx.req.WorkspaceID)
	meta := map[string]any{
		"schema":           "trich-opencode-buffer/v1",
		"url":              "http://127.0.0.1:1",
		"port":             1,
		"pid":              pid,
		"container":        container,
		"container_id":     "old-container-id",
		"runtime":          "docker",
		"runtime_kind":     "docker",
		"context":          fx.req.ContextID,
		"context_id":       fx.req.ContextID,
		"work":             fx.work,
		"worktree":         worktree,
		"worktree_dir":     worktree,
		"data_dir":         filepath.Join(fx.metadataDir, "data"),
		"auth_path":        filepath.Join(fx.home, ".local", "share", "opencode", "auth.json"),
		"home":             fx.home,
		"buffer_id":        fx.req.BufferID,
		"buffer":           fx.req.BufferID,
		"workspace_id":     fx.req.WorkspaceID,
		"workspace":        fx.req.WorkspaceID,
		"image":            "trich-code",
		"opencode_bin":     "",
		"entrypoint":       "",
		"explicit_port":    nil,
		"version":          "old-version",
		"mounts":           mounts,
		"selected_mounts":  selectedPaths,
		"mounts_canonical": canonical,
		"mounts_hash":      sha256HexBytes([]byte(canonical)),
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := nativeWritePrivate(fx.metaPath, raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func (fx *nativeStaleFixture) writeOldMetadataFiles(t *testing.T) {
	t.Helper()
	if err := nativeWritePrivate(filepath.Join(fx.metadataDir, "password"),
		[]byte("old-stale-password")); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"password.env":          "OPENCODE_PASSWORD=old-stale-password\n",
		"auth-placeholder.json": "{}\n",
	} {
		if err := nativeWritePrivate(filepath.Join(fx.metadataDir, name),
			[]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := nativeWritePrivate(fx.logPath, []byte("old container log line\n")); err != nil {
		t.Fatal(err)
	}
}

func (fx *nativeStaleFixture) checkNewMetadataAndSecrets(t *testing.T, resp *containerSupervisorResponse) {
	t.Helper()
	if resp == nil || resp.Action != "started" || resp.Version != "9.9.9" ||
		resp.Container != fx.container || resp.ContainerID != "fake-cid-123" {
		t.Fatalf("unexpected replace response: %#v", resp)
	}
	pwBytes, err := os.ReadFile(filepath.Join(fx.metadataDir, "password"))
	if err != nil {
		t.Fatal(err)
	}
	password := string(pwBytes)
	if password == "" || password == "old-stale-password" {
		t.Fatalf("old password was not replaced: %q", password)
	}
	nativeCreateTestMode(t, filepath.Join(fx.metadataDir, "password"), 0o600)
	nativeCreateTestMode(t, fx.metaPath, 0o600)
	for _, name := range []string{"password.env", "auth-placeholder.json"} {
		if _, err := os.Lstat(filepath.Join(fx.metadataDir, name)); !os.IsNotExist(err) {
			t.Fatalf("stale metadata file %s was not cleaned: %v", name, err)
		}
	}
	metaBytes, err := os.ReadFile(fx.metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(metaBytes), password) ||
		strings.Contains(string(metaBytes), "old-stale-password") {
		t.Fatalf("metadata leaked a password")
	}
	var meta map[string]any
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	if meta["version"] != "9.9.9" || meta["container_id"] != "fake-cid-123" ||
		meta["buffer_id"] != fx.req.BufferID || meta["workspace_id"] != fx.req.WorkspaceID {
		t.Fatalf("updated metadata mismatch: %s", metaBytes)
	}
	logBytes, err := os.ReadFile(fx.logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	if strings.Contains(logText, password) || strings.Contains(logText, "old-stale-password") ||
		strings.Contains(logText, "sk-fastpath-secret") {
		t.Fatalf("log leaked secret: %s", logText)
	}
}

func TestNativeEnsureCreateOwnedStoppedContainerReplace(t *testing.T) {
	for _, action := range []string{"ensure", "resume"} {
		t.Run(action, func(t *testing.T) {
			fx := newNativeStaleFixture(t)
			fx.writeMeta(t, fx.container, 99999999)
			fx.writeOldMetadataFiles(t)
			if err := os.WriteFile(filepath.Join(fx.stateDir, "running"), []byte("1"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("FAKE_DOCKER_STATUS", "exited")
			resp, handled := nativeEnsureCreate(fx.req, action, fx.opts)
			if !handled || resp == nil {
				t.Fatalf("owned stopped replace not handled for %s: %#v", action, resp)
			}
			fx.checkNewMetadataAndSecrets(t, resp)
			calls := fx.readCalls(t)
			if got := countNativeCallPrefix(calls, "rm -f "+fx.container); got != 1 {
				t.Fatalf("rm calls = %d, want 1; calls=%q", got, calls)
			}
			if got := countNativeCallPrefix(calls, "run -d --rm --name "+fx.container); got != 1 {
				t.Fatalf("run calls = %d, want 1; calls=%q", got, calls)
			}
			logBytes, _ := os.ReadFile(fx.logPath)
			wantStale := "[trich-opencode] stale container/state cleaned for " +
				fx.container + " buffer=" + fx.req.BufferID
			if !strings.Contains(string(logBytes), wantStale) ||
				!strings.Contains(string(logBytes), "old container log line") ||
				!strings.Contains(string(logBytes), "[trich-opencode] container ready container="+fx.container) {
				t.Fatalf("stale replace log mismatch: %s", logBytes)
			}
		})
	}
}

func TestNativeEnsureCreateStaleMetadataContainerGone(t *testing.T) {
	fx := newNativeStaleFixture(t)
	fx.writeMeta(t, fx.container, 99999999)
	fx.writeOldMetadataFiles(t)
	resp, handled := nativeEnsureCreate(fx.req, "resume", fx.opts)
	if !handled || resp == nil {
		t.Fatalf("stale metadata cleanup not handled: %#v", resp)
	}
	fx.checkNewMetadataAndSecrets(t, resp)
	calls := fx.readCalls(t)
	if got := countNativeCallPrefix(calls, "rm -f "); got != 0 {
		t.Fatalf("container-gone cleanup ran rm: %q", calls)
	}
	if got := countNativeCallPrefix(calls, "run -d --rm --name "+fx.container); got != 1 {
		t.Fatalf("run calls = %d, want 1; calls=%q", got, calls)
	}
	logBytes, _ := os.ReadFile(fx.logPath)
	want := "[trich-opencode] stale metadata cleaned (container " + fx.container + " gone)"
	if !strings.Contains(string(logBytes), want) ||
		!strings.Contains(string(logBytes), "old container log line") {
		t.Fatalf("stale metadata log mismatch: %s", logBytes)
	}
}

func TestNativeEnsureCreateForeignStoppedContainerFallsBack(t *testing.T) {
	fx := newNativeStaleFixture(t)
	metaBefore := fx.writeMeta(t, fx.container, 99999999)
	fx.writeOldMetadataFiles(t)
	if err := os.WriteFile(filepath.Join(fx.stateDir, "running"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DOCKER_STATUS", "exited")
	foreign := nativeActionLabels(fx.runtimeDir, "ctx-foreign", fx.work, fx.req.BufferID,
		fx.req.WorkspaceID)
	raw, _ := json.Marshal(foreign)
	t.Setenv("FAKE_DOCKER_LABELS", string(raw))
	for _, action := range []string{"ensure", "resume"} {
		if _, handled := nativeEnsureCreate(fx.req, action, fx.opts); handled {
			t.Fatalf("native %s handled foreign stopped container", action)
		}
	}
	calls := fx.readCalls(t)
	if got := countNativeCallPrefix(calls, "rm "); got != 0 {
		t.Fatalf("foreign fallback ran rm: %q", calls)
	}
	if got := countNativeCallPrefix(calls, "run "); got != 0 {
		t.Fatalf("foreign fallback ran run: %q", calls)
	}
	if _, err := os.Lstat(filepath.Join(fx.stateDir, "running")); err != nil {
		t.Fatalf("foreign fallback removed container state: %v", err)
	}
	metaAfter, err := os.ReadFile(fx.metaPath)
	if err != nil || string(metaAfter) != string(metaBefore) {
		t.Fatalf("foreign fallback modified metadata: %q err=%v", metaAfter, err)
	}
	pwBytes, err := os.ReadFile(filepath.Join(fx.metadataDir, "password"))
	if err != nil || string(pwBytes) != "old-stale-password" {
		t.Fatalf("foreign fallback modified password: %q err=%v", pwBytes, err)
	}
	logBytes, err := os.ReadFile(fx.logPath)
	if err != nil || string(logBytes) != "old container log line\n" {
		t.Fatalf("foreign fallback modified log: %q err=%v", logBytes, err)
	}
}

func TestNativeEnsureCreateUnsafeStaleMetadataFallsBackWithoutMutation(t *testing.T) {
	fx := newNativeStaleFixture(t)
	metaBefore := fx.writeMeta(t, fx.container, 99999999)
	if err := os.WriteFile(filepath.Join(fx.stateDir, "running"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DOCKER_STATUS", "exited")
	outside := filepath.Join(t.TempDir(), "outside-secret")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(fx.metadataDir, "password")); err != nil {
		t.Fatal(err)
	}
	if _, handled := nativeEnsureCreate(fx.req, "ensure", fx.opts); handled {
		t.Fatal("native create handled stale metadata with symlink password")
	}
	calls := fx.readCalls(t)
	if got := countNativeCallPrefix(calls, "rm "); got != 0 {
		t.Fatalf("unsafe metadata fallback ran rm: %q", calls)
	}
	if got := countNativeCallPrefix(calls, "run "); got != 0 {
		t.Fatalf("unsafe metadata fallback ran run: %q", calls)
	}
	metaAfter, err := os.ReadFile(fx.metaPath)
	if err != nil || string(metaAfter) != string(metaBefore) {
		t.Fatalf("unsafe metadata fallback modified metadata: %q err=%v", metaAfter, err)
	}
	fi, err := os.Lstat(filepath.Join(fx.metadataDir, "password"))
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("unsafe metadata fallback changed password symlink: %v err=%v", fi, err)
	}
	outsideAfter, err := os.ReadFile(outside)
	if err != nil || string(outsideAfter) != "outside\n" {
		t.Fatalf("unsafe metadata fallback changed symlink target: %q err=%v", outsideAfter, err)
	}
}

func TestNativeEnsureCreateUnknownLabelsFallBack(t *testing.T) {
	fx := newNativeStaleFixture(t)
	if err := os.WriteFile(filepath.Join(fx.stateDir, "running"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DOCKER_LABELS", `["not-a-label-map"]`)
	if _, handled := nativeEnsureCreate(fx.req, "ensure", fx.opts); handled {
		t.Fatal("native create handled cannot-verify labels")
	}
	calls := fx.readCalls(t)
	if got := countNativeCallPrefix(calls, "rm "); got != 0 {
		t.Fatalf("unknown-label fallback ran rm: %q", calls)
	}
	if got := countNativeCallPrefix(calls, "run "); got != 0 {
		t.Fatalf("unknown-label fallback ran run: %q", calls)
	}
	if _, err := os.Lstat(filepath.Join(fx.stateDir, "running")); err != nil {
		t.Fatalf("unknown-label fallback removed container state: %v", err)
	}
}
