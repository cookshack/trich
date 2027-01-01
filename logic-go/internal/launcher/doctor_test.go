package launcher

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type doctorTestEnv struct {
	root       string
	runtime    string
	home       string
	configHome string
	xdgCache   string
	symbolDir  string
	cfg        *launcherConfig
}

func newDoctorTestEnv(t *testing.T, runtimeRel string) doctorTestEnv {
	t.Helper()
	root := t.TempDir()
	genDir := writeTestGeneration(t, root, "gen-a", true)
	for path, body := range map[string]string{
		filepath.Join(root, "logic-go", "go.mod"):    "module trich\n\ngo 1.27\n",
		filepath.Join(root, "logic-go", "Makefile"):  "all:\n",
		filepath.Join(root, "logic-go", "main.go"):   "package main\n",
		filepath.Join(root, "bin", "oc-ensure"):      "#!/bin/sh\nexit 0\n",
		filepath.Join(root, "bin", "trich-opencode"): "#!/bin/sh\nexit 0\n",
		filepath.Join(root, "bin", "trich-session"):  "#!/bin/sh\nexit 0\n",
	} {
		writeFileTest(t, path, body, 0o755)
	}
	home := filepath.Join(root, "home")
	configHome := filepath.Join(root, "config")
	xdgCache := filepath.Join(root, "cache")
	runtimePath := filepath.Join(root, runtimeRel)
	env := map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": configHome,
		"XDG_CACHE_HOME":  xdgCache,
		"PATH":            "/nonexistent-path",
		"GO":              "/nonexistent/go",
	}
	cfg := &launcherConfig{
		cmd:            "doctor",
		runtime:        runtimePath,
		socket:         filepath.Join(runtimePath, "context.sock"),
		tokenFile:      filepath.Join(runtimePath, "token"),
		hostTokenFile:  filepath.Join(runtimePath, "host-token"),
		pidFile:        filepath.Join(runtimePath, "service.pid"),
		logFile:        filepath.Join(runtimePath, "service.log"),
		argvFile:       filepath.Join(runtimePath, "service.argv"),
		hostLog:        filepath.Join(runtimePath, "host.log"),
		restoreFile:    filepath.Join(runtimePath, "restore.json"),
		mountsExtra:    filepath.Join(runtimePath, MountsExtraFile),
		profileConfig:  filepath.Join(runtimePath, ProfileConfigFile),
		launchDir:      root,
		profile:        ProfileDefault,
		lines:          80,
		env:            env,
		repoRoot:       root,
		root:           root,
		generationID:   "gen-a",
		generationDir:  genDir,
		hostDir:        filepath.Join(root, "host-wayland"),
		hostBin:        filepath.Join(genDir, "trich-host"),
		serviceDir:     filepath.Join(root, "logic-go"),
		serviceWrapper: filepath.Join(genDir, "trich-service"),
		serviceBin:     filepath.Join(genDir, "trich-service"),
		sessionBin:     filepath.Join(root, "bin", "trich-session"),
		defaultRuntime: runtimePath,
	}
	return doctorTestEnv{
		root: root, runtime: runtimePath, home: home, configHome: configHome,
		xdgCache: xdgCache, symbolDir: filepath.Join(xdgCache, "trich", "symbols"), cfg: cfg,
	}
}

func snapshotDoctorTree(t *testing.T, root string) string {
	t.Helper()
	if _, err := os.Lstat(root); err != nil {
		if os.IsNotExist(err) {
			return "MISSING"
		}
		t.Fatal(err)
	}
	var lines []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		kind := "f"
		if info.IsDir() {
			kind = "d"
		} else if info.Mode()&os.ModeSymlink != 0 {
			kind = "l"
		}
		lines = append(lines, fmt.Sprintf("%s|%s|%s|%d|%d", kind, rel, info.Mode().String(), info.Size(), info.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func runDoctorTest(t *testing.T, cfg *launcherConfig) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code, err := doctorCmd(cfg, &out, &errOut)
	if err != nil {
		t.Fatalf("doctor returned error: %v", err)
	}
	return code, out.String(), errOut.String()
}

func TestDoctorNodeFreeAndCacheHygieneHumanJSON(t *testing.T) {
	env := newDoctorTestEnv(t, "runtime")
	const (
		catalogSecret = "SECRET-CATALOG-CONTENT-TOKEN"
		ftsSecret     = "SECRET-FTS-CONTENT-TOKEN"
		symbolSecret  = "SECRET-SYMBOL-CONTENT-TOKEN"
		backupSecret  = "SECRET-BACKUP-CONTENT-TOKEN"
	)
	writeFileTest(t, filepath.Join(env.runtime, cacheSessionCatalogFile), catalogSecret, 0o600)
	writeFileTest(t, filepath.Join(env.runtime, cacheWorkspaceFTSFile), ftsSecret, 0o600)
	writeFileTest(t, filepath.Join(env.symbolDir, "ctx-a.db"), symbolSecret, 0o600)
	writeFileTest(t, filepath.Join(env.symbolDir, "ctx-b.db"), symbolSecret+symbolSecret, 0o600)
	writeFileTest(t, filepath.Join(env.symbolDir, "notes.txt"), "ignored", 0o600)
	writeFileTest(t, filepath.Join(env.runtime, "opencode", "buffers", "buf-a", "backups", "opencode-111.db"), backupSecret, 0o600)
	writeFileTest(t, filepath.Join(env.runtime, "opencode", "buffers", "buf-b", "backups", "opencode-222.db"), backupSecret+backupSecret, 0o600)
	writeFileTest(t, filepath.Join(env.runtime, "opencode", "buffers", "buf-b", "backups", "other.txt"), "ignored", 0o600)

	beforeRuntime := snapshotDoctorTree(t, env.runtime)
	beforeSymbols := snapshotDoctorTree(t, filepath.Join(env.xdgCache, "trich"))

	code, humanOut, humanErr := runDoctorTest(t, env.cfg)
	if code != 0 {
		t.Fatalf("human doctor exit = %d, want 0\n%s\n%s", code, humanOut, humanErr)
	}
	if humanErr != "" {
		t.Fatalf("human doctor wrote stderr: %q", humanErr)
	}
	for _, needle := range []string{
		"[ok] Node: not required for the daily path",
		"[ok] cache catalog: present (" + filepath.Join(env.runtime, cacheSessionCatalogFile) + "; files=1 bytes=",
		"[ok] cache symbols: present (" + env.symbolDir + "; files=2 bytes=",
		"[ok] cache workspace-search: present (" + filepath.Join(env.runtime, cacheWorkspaceFTSFile) + "; files=1 bytes=",
		"[ok] cache opencode-backups: present (" + filepath.Join(env.runtime, "opencode", "buffers") + "; opencode=2 bytes=",
		"[info] cache total: files=6 bytes=",
		"read-only",
	} {
		if !strings.Contains(humanOut, needle) {
			t.Fatalf("human doctor output missing %q:\n%s", needle, humanOut)
		}
	}
	for _, secret := range []string{catalogSecret, ftsSecret, symbolSecret, backupSecret} {
		if strings.Contains(humanOut, secret) || strings.Contains(humanErr, secret) {
			t.Fatalf("doctor leaked cache file content %q", secret)
		}
	}

	jsonCfg := *env.cfg
	jsonCfg.json = true
	code, jsonOut, jsonErr := runDoctorTest(t, &jsonCfg)
	if code != 0 {
		t.Fatalf("json doctor exit = %d, want 0\n%s\n%s", code, jsonOut, jsonErr)
	}
	if jsonErr != "" {
		t.Fatalf("json doctor wrote stderr: %q", jsonErr)
	}
	for _, secret := range []string{catalogSecret, ftsSecret, symbolSecret, backupSecret} {
		if strings.Contains(jsonOut, secret) {
			t.Fatalf("doctor JSON leaked cache file content %q", secret)
		}
	}
	var got doctorJSONResult
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatalf("doctor JSON decode: %v\n%s", err, jsonOut)
	}
	if got.Schema != "trich-doctor/v0" || got.Status != "ok" || !got.OK {
		t.Fatalf("doctor JSON header = %+v", got)
	}
	if got.Node.Required || got.Node.DailyPath != "go" || !got.Node.DevTestOnly || !strings.Contains(got.Node.Note, "not required") {
		t.Fatalf("doctor JSON node info = %+v", got.Node)
	}
	h := got.CacheHygiene
	if !h.ReadOnly || h.ContentRead {
		t.Fatalf("cache hygiene read-only flags = readOnly:%t contentRead:%t", h.ReadOnly, h.ContentRead)
	}
	if h.CodeSessionsCatalog.State != "present" || h.CodeSessionsCatalog.Count != 1 || h.CodeSessionsCatalog.Bytes != int64(len(catalogSecret)) {
		t.Fatalf("catalog category = %+v", h.CodeSessionsCatalog)
	}
	if h.WorkspaceSearchFTS.State != "present" || h.WorkspaceSearchFTS.Count != 1 || h.WorkspaceSearchFTS.Bytes != int64(len(ftsSecret)) {
		t.Fatalf("workspace-search FTS category = %+v", h.WorkspaceSearchFTS)
	}
	if h.SymbolCache.State != "present" || h.SymbolCache.Count != 2 || h.SymbolCache.Bytes != int64(3*len(symbolSecret)) {
		t.Fatalf("symbol cache category = %+v", h.SymbolCache)
	}
	if h.OpencodeBackups.State != "present" || h.OpencodeBackups.Count != 2 || h.OpencodeBackups.Bytes != int64(3*len(backupSecret)) {
		t.Fatalf("opencode backups category = %+v", h.OpencodeBackups)
	}
	if len(h.CodeSessionsCatalog.Entries) != 1 || h.CodeSessionsCatalog.Entries[0].Name != cacheSessionCatalogFile {
		t.Fatalf("catalog entries = %+v", h.CodeSessionsCatalog.Entries)
	}
	if h.TotalFiles != 6 || h.TotalBytes != int64(len(catalogSecret)+len(ftsSecret)+3*len(symbolSecret)+3*len(backupSecret)) {
		t.Fatalf("cache totals = files:%d bytes:%d", h.TotalFiles, h.TotalBytes)
	}
	if len(h.Warnings) != 0 {
		t.Fatalf("unexpected cache hygiene warnings: %v", h.Warnings)
	}
	if got.Profile == nil || got.Profile.Name != ProfileDefault {
		t.Fatalf("doctor JSON profile summary = %+v", got.Profile)
	}
	foundNodeLine := false
	for _, line := range got.Lines {
		if line.Level == "ok" && strings.Contains(line.Text, "Node: not required") {
			foundNodeLine = true
		}
	}
	if !foundNodeLine {
		t.Fatalf("doctor JSON lines missing Node not-required line: %+v", got.Lines)
	}

	if after := snapshotDoctorTree(t, env.runtime); after != beforeRuntime {
		t.Fatalf("doctor mutated runtime cache tree\nbefore:\n%s\nafter:\n%s", beforeRuntime, after)
	}
	if after := snapshotDoctorTree(t, filepath.Join(env.xdgCache, "trich")); after != beforeSymbols {
		t.Fatalf("doctor mutated symbol cache tree\nbefore:\n%s\nafter:\n%s", beforeSymbols, after)
	}
}

func TestDoctorCacheHygieneAbsentNoCreateAndUnreadableWarn(t *testing.T) {
	env := newDoctorTestEnv(t, filepath.Join("absent", "runtime"))
	code, humanOut, _ := runDoctorTest(t, env.cfg)
	if code != 0 {
		t.Fatalf("doctor with absent runtime exit = %d, want 0\n%s", code, humanOut)
	}
	for _, needle := range []string{
		"[info] cache catalog: absent (" + filepath.Join(env.runtime, cacheSessionCatalogFile) + "; files=0 bytes=0)",
		"[info] cache symbols: absent (" + env.symbolDir + "; files=0 bytes=0)",
		"[info] cache workspace-search: absent (" + filepath.Join(env.runtime, cacheWorkspaceFTSFile) + "; files=0 bytes=0)",
		"[info] cache opencode-backups: absent (" + filepath.Join(env.runtime, "opencode", "buffers") + "; opencode=0 bytes=0)",
		"[info] cache total: files=0 bytes=0",
	} {
		if !strings.Contains(humanOut, needle) {
			t.Fatalf("absent cache doctor output missing %q:\n%s", needle, humanOut)
		}
	}
	if _, err := os.Lstat(env.runtime); !os.IsNotExist(err) {
		t.Fatalf("doctor created runtime path %s: %v", env.runtime, err)
	}
	if _, err := os.Lstat(env.symbolDir); !os.IsNotExist(err) {
		t.Fatalf("doctor created symbol cache dir %s: %v", env.symbolDir, err)
	}

	// Unreadable cache directory is a harmless warning (no blocker, exit 0).
	writeFileTest(t, filepath.Join(env.symbolDir, "ctx-x.db"), "cache-bytes", 0o600)
	if os.Geteuid() != 0 {
		if err := os.Chmod(env.symbolDir, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(env.symbolDir, 0o700) })
		cfg := *env.cfg
		cfg.runtime = filepath.Join(env.root, "runtime-unreadable")
		jsonCfg := cfg
		jsonCfg.json = true
		code, jsonOut, jsonErr := runDoctorTest(t, &jsonCfg)
		if code != 0 {
			t.Fatalf("doctor with unreadable cache dir exit = %d, want 0\n%s\n%s", code, jsonOut, jsonErr)
		}
		var got doctorJSONResult
		if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
			t.Fatalf("unreadable cache JSON decode: %v\n%s", err, jsonOut)
		}
		if got.CacheHygiene.SymbolCache.State != "unreadable" || got.CacheHygiene.SymbolCache.Count != 0 ||
			got.CacheHygiene.SymbolCache.Bytes != 0 {
			t.Fatalf("unreadable symbol category = %+v", got.CacheHygiene.SymbolCache)
		}
		if len(got.Warnings) == 0 || !strings.Contains(strings.Join(got.Warnings, "\n"), "cache symbols unreadable") {
			t.Fatalf("unreadable cache warnings = %v", got.Warnings)
		}
		for _, line := range got.Lines {
			if line.Level == "warn" && strings.Contains(line.Text, "cache symbols: unreadable") {
				goto foundWarn
			}
		}
		t.Fatalf("unreadable cache missing human warn line in JSON lines: %+v", got.Lines)
	foundWarn:
	}

	// A symlinked cache directory is reported as unsafe and never traversed.
	env2 := newDoctorTestEnv(t, "runtime")
	writeFileTest(t, filepath.Join(env2.symbolDir, "ctx-y.db"), "secret-cache-bytes", 0o600)
	env2.cfg.env = map[string]string{
		"HOME": env2.home, "XDG_CONFIG_HOME": env2.configHome,
		"XDG_CACHE_HOME": env2.xdgCache, "PATH": "/nonexistent-path", "GO": "/nonexistent/go",
	}
	// Point XDG_CACHE_HOME at a directory whose trich/symbols is a symlink.
	altCache := filepath.Join(env2.root, "alt-cache")
	if err := os.MkdirAll(filepath.Join(altCache, "trich"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(env2.symbolDir, filepath.Join(altCache, "trich", "symbols")); err != nil {
		t.Fatal(err)
	}
	env2.cfg.env["XDG_CACHE_HOME"] = altCache
	code, humanOut, _ = runDoctorTest(t, env2.cfg)
	if code != 0 {
		t.Fatalf("doctor with symlink symbol cache exit = %d, want 0\n%s", code, humanOut)
	}
	if !strings.Contains(humanOut, "[warn] cache symbols: unsafe") {
		t.Fatalf("symlink symbol cache missing unsafe warning:\n%s", humanOut)
	}
	if strings.Contains(humanOut, "secret-cache-bytes") {
		t.Fatal("symlink symbol cache leaked content")
	}
	if !strings.Contains(humanOut, "[warn] cache symbols: unsafe ("+filepath.Join(altCache, "trich", "symbols")+"; files=0 bytes=0") {
		t.Fatalf("symlink symbol cache did not report zero files/bytes:\n%s", humanOut)
	}
}

func TestDoctorCacheHygieneBoundedAndParseJSON(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 5; i++ {
		writeFileTest(t, filepath.Join(dir, fmt.Sprintf("entry-%d.txt", i)), "x", 0o600)
	}
	names, truncated, issue := readDirNamesBounded(dir, 3)
	if issue != "" || len(names) != 3 || !truncated {
		t.Fatalf("bounded dir scan = names:%v truncated:%t issue:%q", names, truncated, issue)
	}
	if _, truncated, issue := readDirNamesBounded(dir, 10); issue != "" || truncated {
		t.Fatalf("unbounded-enough dir scan = truncated:%t issue:%q", truncated, issue)
	}

	// Report entries are capped while total count/bytes remain accurate.
	env := newDoctorTestEnv(t, "runtime")
	for i := 0; i < 70; i++ {
		writeFileTest(t, filepath.Join(env.symbolDir, fmt.Sprintf("ctx-%02d.db", i)), "ab", 0o600)
	}
	cat := inspectSymbolCacheCategory(env.cfg.env)
	if cat.State != "present" || cat.Count != 70 || cat.Bytes != 140 || !cat.Truncated {
		t.Fatalf("bounded symbol report = state:%s count:%d bytes:%d truncated:%t", cat.State, cat.Count, cat.Bytes, cat.Truncated)
	}
	if len(cat.Entries) != cacheHygieneMaxReportEntries {
		t.Fatalf("bounded symbol entries = %d, want %d", len(cat.Entries), cacheHygieneMaxReportEntries)
	}
	if cat.Entries[0].Name != "ctx-00.db" || cat.Entries[len(cat.Entries)-1].Name != "ctx-63.db" {
		t.Fatalf("bounded symbol entry window = first:%s last:%s", cat.Entries[0].Name, cat.Entries[len(cat.Entries)-1].Name)
	}

	// --json is accepted for doctor (still rejected for launch).
	if opts, err := parseArgs([]string{"doctor", "--json"}, map[string]string{}); err != nil || !opts.json || opts.cmd != "doctor" {
		t.Fatalf("doctor --json parse = %+v err=%v", opts, err)
	}
	if _, err := parseArgs([]string{"--json"}, map[string]string{}); err == nil || !strings.Contains(err.Error(), "--json is only valid with status") {
		t.Fatalf("launch --json still rejected with status message: %v", err)
	}
}

func TestDoctorJSONBlockedStatusAndNoCacheWarnings(t *testing.T) {
	env := newDoctorTestEnv(t, "runtime")
	cfg := *env.cfg
	cfg.generationDir = ""
	cfg.generationError = "no complete build generation is available"
	cfg.json = true
	code, out, errOut := runDoctorTest(t, &cfg)
	if code != 1 {
		t.Fatalf("blocked doctor exit = %d, want 1\n%s\n%s", code, out, errOut)
	}
	var got doctorJSONResult
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("blocked doctor JSON decode: %v\n%s", err, out)
	}
	if got.Status != "blocked" || got.OK || len(got.Blockers) == 0 || len(got.CacheHygiene.Warnings) != 0 {
		t.Fatalf("blocked doctor JSON = %+v", got)
	}
	if got.Node.Required {
		t.Fatalf("blocked doctor JSON marked Node required: %+v", got.Node)
	}
}
