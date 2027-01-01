//go:build cgo

package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

func wsFTSWrite(t *testing.T, work, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(work, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o666); err != nil {
		t.Fatal(err)
	}
}

func wsFTSWriteText(t *testing.T, work, rel, data string) {
	t.Helper()
	wsFTSWrite(t, work, rel, []byte(data))
}

func newWSFTSearchService(t *testing.T, work, role, runtimeDir string) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-ws-fts", role, 8)
	svc.runtimeDir = runtimeDir
	// Legacy focused tests drive/fetch the index synchronously; background
	// warm/maintenance has its own dedicated tests and helper below.
	svc.wsWarmDisabled = true
	t.Cleanup(func() { svc.closeAsync() })
	line, _ := json.Marshal(map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	})
	svc.handleLine(string(line))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func wsFTSDirectOpts(t *testing.T, svc *contextService, work, rootRel, query string,
	caseSensitive, recurse bool, limit, timeoutMs int) (workspaceSearchResult, bool) {
	t.Helper()
	matcher, err := compileWorkspaceSearchMatcher(query, false, caseSensitive)
	if err != nil {
		t.Fatalf("compile %q: %v", query, err)
	}
	fullRoot := resolveWorkPath(work, rootRel)
	cancel := make(chan struct{})
	stop := make(chan struct{})
	return svc.runWorkspaceSearchTask(work, rootRel, fullRoot, "search-test", matcher,
		"literal", caseSensitive, recurse, limit, timeoutMs, cancel, stop)
}

func wsFTSBaselineOpts(t *testing.T, work, rootRel, query string,
	caseSensitive, recurse bool, limit, timeoutMs int) (workspaceSearchResult, bool) {
	t.Helper()
	matcher, err := compileWorkspaceSearchMatcher(query, false, caseSensitive)
	if err != nil {
		t.Fatalf("compile %q: %v", query, err)
	}
	fullRoot := resolveWorkPath(work, rootRel)
	cancel := make(chan struct{})
	stop := make(chan struct{})
	return runWorkspaceSearchAt(work, rootRel, fullRoot, "search-test", matcher,
		"literal", caseSensitive, recurse, limit, timeoutMs, cancel, stop)
}

func wsFTSDirect(t *testing.T, svc *contextService, work, rootRel, query string, limit, timeoutMs int) (workspaceSearchResult, bool) {
	t.Helper()
	return wsFTSDirectOpts(t, svc, work, rootRel, query, true, true, limit, timeoutMs)
}

func wsFTSBaseline(t *testing.T, work, rootRel, query string, limit, timeoutMs int) (workspaceSearchResult, bool) {
	t.Helper()
	return wsFTSBaselineOpts(t, work, rootRel, query, true, true, limit, timeoutMs)
}

func wsFTSAssertParityOpts(t *testing.T, svc *contextService, work, rootRel, query string,
	caseSensitive, recurse bool, limit, timeoutMs int) workspaceSearchResult {
	t.Helper()
	got, stopped := wsFTSDirectOpts(t, svc, work, rootRel, query, caseSensitive, recurse, limit, timeoutMs)
	if stopped {
		t.Fatalf("fast path stopped unexpectedly for %q", query)
	}
	want, stopped := wsFTSBaselineOpts(t, work, rootRel, query, caseSensitive, recurse, limit, timeoutMs)
	if stopped {
		t.Fatalf("baseline stopped unexpectedly for %q", query)
	}
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		t.Fatalf("fast/baseline mismatch root=%q ci=%v recurse=%v q=%q:\n got: %s\nwant: %s",
			rootRel, !caseSensitive, recurse, query, gb, wb)
	}
	return got
}

func wsFTSAssertParity(t *testing.T, svc *contextService, work, query string, limit, timeoutMs int) workspaceSearchResult {
	t.Helper()
	got, stopped := wsFTSDirect(t, svc, work, ".", query, limit, timeoutMs)
	if stopped {
		t.Fatalf("fast path stopped unexpectedly for %q", query)
	}
	want, stopped := wsFTSBaseline(t, work, ".", query, limit, timeoutMs)
	if stopped {
		t.Fatalf("baseline stopped unexpectedly for %q", query)
	}
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		t.Fatalf("fast/baseline mismatch for %q:\n got: %s\nwant: %s", query, gb, wb)
	}
	return got
}

func wsFTSSidecarPaths(path string) []string {
	return []string{path + "-journal", path + "-wal", path + "-shm"}
}

func wsFTSAssertSafeIndex(t *testing.T, runtimeDir string) string {
	t.Helper()
	path := filepath.Join(runtimeDir, workspaceFTSIndexFilename)
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("index missing: %v", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		t.Fatalf("index is not a regular file: %v", fi.Mode())
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("index mode = %o, want 0600", fi.Mode().Perm())
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		t.Fatalf("index ownership mismatch")
	}
	for _, sc := range wsFTSSidecarPaths(path) {
		if _, err := os.Lstat(sc); !os.IsNotExist(err) {
			t.Fatalf("sidecar %s present (err=%v)", sc, err)
		}
	}
	db, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		t.Fatalf("open index read-only: %v", err)
	}
	defer db.close()
	jm, ok, err := db.queryScalarText("PRAGMA journal_mode")
	if err != nil || !ok || strings.ToLower(strings.TrimSpace(jm)) != "delete" {
		t.Fatalf("journal_mode = %q ok=%v err=%v, want delete", jm, ok, err)
	}
	return path
}

func wsFTSSnapshotTree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s|%v|%d|%d\n", filepath.ToSlash(rel), fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, "%s\n", data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func wsFTSFixtureParity(t *testing.T, work string) {
	t.Helper()
	wsFTSWriteText(t, work, "a.txt", "needle first\nno\nneedle twice needle\n")
	wsFTSWriteText(t, work, "z.txt", "nothing\nneedle here\r\n")
	wsFTSWriteText(t, work, "sub/b.txt", "Needle upper\nneedle lower\n")
	wsFTSWriteText(t, work, "sub/deep/c.txt", "a.c literal\nabc regex\nquote \"x\" here\nback\\slash here\nq\"\"uote\n")
	wsFTSWriteText(t, work, "unicode.txt", "中文测试文本\nneedle unicode\n")
	wsFTSWriteText(t, work, "regex.txt", "a.c literal\nabc regex\n")
	wsFTSWriteText(t, work, "long.txt", "prefix "+strings.Repeat("x", workspaceSearchMaxLineBytes+50)+" needle\n")
	wsFTSWriteText(t, work, ".git/config", "needle git should be skipped\n")
	var many strings.Builder
	for i := 0; i < workspaceSearchMaxMatchesPerFile+50; i++ {
		many.WriteString("needle line\n")
	}
	wsFTSWriteText(t, work, "many.txt", many.String())
	wsFTSWriteText(t, work, "pic.png", "needle in png extension\n")
	wsFTSWrite(t, work, "nul.bin", []byte("needle\x00binary\n"))
	wsFTSWrite(t, work, "invalid-utf8.txt", []byte{0xff, 'n', 'e', 'e', 'd', 'l', 'e', '\n'})
	wsFTSWriteText(t, work, "huge.txt", "needle\n"+strings.Repeat("x", workspaceSearchMaxFileBytes))
	outside := t.TempDir()
	wsFTSWriteText(t, outside, "secret.txt", "needle outside secret\n")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "escape-file.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "a.txt"), filepath.Join(work, "inside-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "missing.txt"), filepath.Join(work, "broken-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(work, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceSearchFTSParityMultipleFilesLinesOrderCapsAndSkips(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsFTSFixtureParity(t, work)
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	before := wsFTSSnapshotTree(t, work)

	// Literal, case-sensitive, >=3 bytes queries exercising ordinary, special,
	// unicode, quoted, CRLF, long-line and per-file-cap paths.
	for _, tc := range []struct {
		query string
		limit int
	}{
		{"needle", workspaceSearchDefaultLimit},
		{"needle", 3},
		{"needle", 500},
		{"Needle", 50},
		{"a.c", 50},
		{`quote "x"`, 50},
		{`back\slash`, 50},
		{`q""uote`, 50},
		{"中文测", 50},
		{"abc regex", 50},
	} {
		wsFTSAssertParity(t, svc, work, tc.query, tc.limit, 5000)
	}
	wsFTSAssertSafeIndex(t, rt)
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("workspace changed during fast searches")
	}
}

func TestWorkspaceSearchFTSIncrementalUpdateAndSidecarFree(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	rt := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "needle alpha\n")
	wsFTSWriteText(t, work, "b.txt", "needle beta\n")
	wsFTSWriteText(t, work, "sub/c.txt", "connector other\n")
	svc := &contextService{runtimeDir: rt}

	got := wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	if got.MatchCount != 2 {
		t.Fatalf("initial match count = %d", got.MatchCount)
	}
	indexPath := wsFTSAssertSafeIndex(t, rt)

	// Modify an existing file (same path, changed content), add a new file,
	// and remove an old file.
	wsFTSWriteText(t, work, "b.txt", "needle beta2\nneedle beta3\n")
	wsFTSWriteText(t, work, "c.txt", "needle gamma\n")
	if err := os.Remove(filepath.Join(work, "a.txt")); err != nil {
		t.Fatal(err)
	}
	got = wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	paths := map[string]bool{}
	for _, m := range got.Matches {
		paths[m.Path] = true
	}
	if paths["a.txt"] || !paths["b.txt"] || !paths["c.txt"] || len(got.Matches) != 3 {
		t.Fatalf("incremental matches = %+v", got.Matches)
	}
	wsFTSAssertSafeIndex(t, rt)

	// Index rows reflect the incremental update (deleted file gone, new file
	// present, FTS queryable without WAL sidecars).
	wsFTSInspectIndex(t, indexPath, []string{"b.txt", "c.txt", "sub/c.txt"})

	// Add a binary-extension file and a NUL file; both skip counters still
	// match the scanner and are not left as stale FTS candidates.
	wsFTSWriteText(t, work, "pic.png", "needle png\n")
	wsFTSWrite(t, work, "nul.bin", []byte("needle\x00binary\n"))
	got = wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	if got.FilesSkippedBinary != 2 {
		t.Fatalf("binary skips = %d, want 2", got.FilesSkippedBinary)
	}
	wsFTSInspectIndex(t, indexPath, []string{"b.txt", "c.txt", "nul.bin", "sub/c.txt"})

	// Rebuildable cache: deleting the index rebuilds it and stays exact.
	if err := os.Remove(indexPath); err != nil {
		t.Fatal(err)
	}
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	wsFTSAssertSafeIndex(t, rt)
	wsFTSInspectIndex(t, indexPath, []string{"b.txt", "c.txt", "nul.bin", "sub/c.txt"})
}

func wsFTSInspectIndex(t *testing.T, path string, wantPaths []string) {
	t.Helper()
	db, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		t.Fatalf("open index: %v", err)
	}
	defer db.close()
	rows, err := db.queryRowsBind("SELECT rel_path FROM files ORDER BY rel_path")
	if err != nil {
		t.Fatalf("query index files: %v", err)
	}
	got := make([]string, 0, len(rows))
	for _, row := range rows {
		got = append(got, row["rel_path"])
	}
	if !reflect.DeepEqual(got, wantPaths) {
		t.Fatalf("index files = %v, want %v", got, wantPaths)
	}
	jm, ok, err := db.queryScalarText("PRAGMA journal_mode")
	if err != nil || !ok || strings.ToLower(strings.TrimSpace(jm)) != "delete" {
		t.Fatalf("journal_mode = %q ok=%v err=%v", jm, ok, err)
	}
}

func TestWorkspaceSearchFTSFallbackEligibility(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "needle alpha\nNeedle upper\n")
	wsFTSWriteText(t, work, "sub/b.txt", "needle sub\n")

	rt := t.TempDir()
	svc, ioc := newWSFTSearchService(t, work, "edit", rt)
	indexPath := filepath.Join(rt, workspaceFTSIndexFilename)

	// These requests must use the scanner and must not create an index.
	for _, req := range []map[string]any{
		{"id": "short", "op": "workspace-search", "query": "ne"},
		{"id": "one-rune", "op": "workspace-search", "query": "中"},
		{"id": "two-runes", "op": "workspace-search", "query": "éé"},
		{"id": "ci-unicode", "op": "workspace-search", "query": "中文测", "ignore_case": true},
		{"id": "ci-mixed", "op": "workspace-search", "query": "needle中", "ignore_case": true},
		{"id": "regex", "op": "workspace-search", "query": "n.e", "regex": true},
	} {
		id := req["id"]
		wsSend(t, svc, ioc, req)
		r := wsPumpSearch(t, svc, ioc, id)
		if r["ok"] != true {
			t.Fatalf("fallback request %v failed: %v", id, r)
		}
		if _, err := os.Lstat(indexPath); !os.IsNotExist(err) {
			t.Fatalf("fallback request %v created an index (err=%v)", id, err)
		}
	}

	// Direct invalid-UTF8 query falls back to the scanner as well.
	svcDirect := &contextService{runtimeDir: rt}
	mInvalid, err := compileWorkspaceSearchMatcher("ne\xff", false, true)
	if err != nil {
		t.Fatal(err)
	}
	got, stopped := svcDirect.runWorkspaceSearchTask(work, ".", work, "search-test", mInvalid,
		"literal", true, true, 200, 5000, make(chan struct{}), make(chan struct{}))
	if stopped {
		t.Fatal("invalid utf8 query stopped")
	}
	wantInvalid, _ := runWorkspaceSearchAt(work, ".", work, "search-test", mInvalid,
		"literal", true, true, 200, 5000, make(chan struct{}), make(chan struct{}))
	if !reflect.DeepEqual(got, wantInvalid) {
		t.Fatalf("invalid utf8 query mismatch:\ngot=%+v\nwant=%+v", got, wantInvalid)
	}
	if _, err := os.Lstat(indexPath); !os.IsNotExist(err) {
		t.Fatalf("invalid utf8 query created an index")
	}

	// An eligible literal search does create and use the index.
	r := wsSearch(t, svc, ioc, map[string]any{"id": "eligible", "op": "workspace-search", "query": "needle"})
	if r["ok"] != true || r["match_count"].(float64) != 2 {
		t.Fatalf("eligible search = %v", r)
	}
	wsFTSAssertSafeIndex(t, rt)

	// Subdirectory paths, recurse=false, and ASCII case-insensitive queries
	// are now eligible fast-path searches too.
	r = wsSearch(t, svc, ioc, map[string]any{"id": "subpath", "op": "workspace-search", "query": "needle", "path": "sub"})
	if r["ok"] != true || r["match_count"].(float64) != 1 {
		t.Fatalf("eligible subdir search = %v", r)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "norecurse", "op": "workspace-search", "query": "needle", "recurse": false})
	if r["ok"] != true || r["match_count"].(float64) != 1 {
		t.Fatalf("eligible recurse=false search = %v", r)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "ci", "op": "workspace-search", "query": "NEEDLE", "ignore_case": true})
	if r["ok"] != true || r["match_count"].(float64) != 3 {
		t.Fatalf("eligible case-insensitive search = %v", r)
	}
	wsFTSAssertSafeIndex(t, rt)
}

func TestWorkspaceSearchFTSCorruptUnsafeAndLockedIndexFallback(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "needle one\nneedle two\n")
	wsFTSWriteText(t, work, "sub/b.txt", "needle three\n")
	svc := &contextService{}

	// Corrupt owned 0600 index: result stays exact; index is rebuilt safely.
	rtCorrupt := t.TempDir()
	svc.runtimeDir = rtCorrupt
	corruptPath := wsFTSAssertSafeIndexPathAfterFirstFor(t, svc, work, rtCorrupt)
	if err := os.WriteFile(corruptPath, []byte("not a sqlite database at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	wsFTSAssertSafeIndex(t, rtCorrupt)

	// Unsafe mode (0644) index: fallback to scanner, unsafe file untouched.
	rtUnsafe := t.TempDir()
	svc.runtimeDir = rtUnsafe
	unsafePath := wsFTSAssertSafeIndexPathAfterFirstFor(t, svc, work, rtUnsafe)
	if err := os.Chmod(unsafePath, 0o644); err != nil {
		t.Fatal(err)
	}
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	fi, err := os.Lstat(unsafePath)
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("unsafe index was modified: fi=%v err=%v", fi, err)
	}

	// Symlink index to an outside file: fallback, symlink/target untouched.
	rtLink := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.db")
	if err := os.WriteFile(outside, []byte("outside data"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(rtLink, workspaceFTSIndexFilename)
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatal(err)
	}
	svc.runtimeDir = rtLink
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	if lfi, err := os.Lstat(linkPath); err != nil || lfi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("index symlink changed: fi=%v err=%v", lfi, err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "outside data" {
		t.Fatalf("outside target changed: %q err=%v", data, err)
	}

	// Hardlinked index to an outside file: reject as unsafe, fallback untouched.
	rtHardlink := t.TempDir()
	outsideHard := filepath.Join(t.TempDir(), "outside-hard.db")
	if err := os.WriteFile(outsideHard, []byte("outside hard data"), 0o600); err != nil {
		t.Fatal(err)
	}
	hardPath := filepath.Join(rtHardlink, workspaceFTSIndexFilename)
	if err := os.Link(outsideHard, hardPath); err != nil {
		t.Fatal(err)
	}
	svc.runtimeDir = rtHardlink
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	if data, err := os.ReadFile(outsideHard); err != nil || string(data) != "outside hard data" {
		t.Fatalf("hardlink target changed: %q err=%v", data, err)
	}

	// Safe stale sidecar is cleaned and rebuilt sidecar-free.
	rtSidecar := t.TempDir()
	svc.runtimeDir = rtSidecar
	scPath := wsFTSAssertSafeIndexPathAfterFirstFor(t, svc, work, rtSidecar)
	if err := os.WriteFile(scPath+"-wal", []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	wsFTSAssertSafeIndex(t, rtSidecar)

	// Runtime dir inside the workspace: no index written into workspace.
	workInside := t.TempDir()
	wsFTSWriteText(t, workInside, "a.txt", "needle inside\n")
	rtInside := filepath.Join(workInside, "runtime")
	if err := os.Mkdir(rtInside, 0o700); err != nil {
		t.Fatal(err)
	}
	svc.runtimeDir = rtInside
	before := wsFTSSnapshotTree(t, workInside)
	wsFTSAssertParity(t, svc, workInside, "needle", 200, 5000)
	if _, err := os.Lstat(filepath.Join(rtInside, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("index written inside workspace")
	}
	if got := wsFTSSnapshotTree(t, workInside); got != before {
		t.Fatalf("workspace modified when runtimeDir was inside")
	}

	// Symlink runtime dir: fallback, nothing created in target.
	rtReal := t.TempDir()
	rtLinkDir := filepath.Join(t.TempDir(), "rt-link")
	if err := os.Symlink(rtReal, rtLinkDir); err != nil {
		t.Fatal(err)
	}
	svc.runtimeDir = rtLinkDir
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	if _, err := os.Lstat(filepath.Join(rtReal, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("symlink runtimeDir created index")
	}

	// Locked usable index: fallback to scanner without hanging.
	rtLocked := t.TempDir()
	svc.runtimeDir = rtLocked
	lockedPath := wsFTSAssertSafeIndexPathAfterFirstFor(t, svc, work, rtLocked)
	locker, err := openSQLiteStoreCreate(lockedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := locker.execSQL("BEGIN EXCLUSIVE"); err != nil {
		locker.close()
		t.Fatal(err)
	}
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	_ = locker.execSQL("ROLLBACK")
	locker.close()
}

func wsFTSAssertSafeIndexPathAfterFirstFor(t *testing.T, svc *contextService, work, rt string) string {
	t.Helper()
	wsFTSAssertParity(t, svc, work, "needle", 200, 5000)
	return wsFTSAssertSafeIndex(t, rt)
}

func TestWorkspaceSearchFTSTimeoutCancelStop(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for i := 0; i < 300; i++ {
		wsFTSWriteText(t, work, fmt.Sprintf("bulk/f%04d.txt", i), strings.Repeat("no match line\n", 20))
	}
	wsFTSWriteText(t, work, "hit.txt", "needle target\n")
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	matcher, err := compileWorkspaceSearchMatcher("needle-not-here", false, true)
	if err != nil {
		t.Fatal(err)
	}

	// Timeout: bounded, reports timed_out, does not hang.
	start := time.Now()
	res, stopped := svc.runWorkspaceSearchTask(work, ".", work, "tmo", matcher, "literal", true, true,
		200, 1, make(chan struct{}), make(chan struct{}))
	if stopped {
		t.Fatal("timeout search stopped")
	}
	if !res.TimedOut || res.Status != "timed_out" {
		t.Fatalf("timeout result = %+v", res)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}

	// Pre-cancelled search matches scanner cancellation semantics.
	cancel := make(chan struct{})
	close(cancel)
	cancelRes, stopped := svc.runWorkspaceSearchTask(work, ".", work, "search-test", matcher, "literal", true, true,
		200, 5000, cancel, make(chan struct{}))
	if stopped || !cancelRes.Cancelled || cancelRes.Status != "cancelled" {
		t.Fatalf("cancel result = %+v stopped=%v", cancelRes, stopped)
	}
	baseCancel, baseStopped := runWorkspaceSearchAt(work, ".", work, "search-test", matcher, "literal", true, true,
		200, 5000, cancel, make(chan struct{}))
	if baseStopped || !reflect.DeepEqual(cancelRes, baseCancel) {
		t.Fatalf("pre-cancel fast/baseline mismatch:\n got=%+v\nwant=%+v", cancelRes, baseCancel)
	}

	// Closed stop channel returns stopped=true like the scanner.
	stop := make(chan struct{})
	close(stop)
	_, stopped = svc.runWorkspaceSearchTask(work, ".", work, "stop", matcher, "literal", true, true,
		200, 5000, make(chan struct{}), stop)
	if !stopped {
		t.Fatalf("closed stop channel did not stop fast path")
	}

	// Service-level async cancel/timeout still answer through the event loop.
	svcSvc, ioc := newWSFTSearchService(t, work, "edit", t.TempDir())
	wsSend(t, svcSvc, ioc, map[string]any{
		"id": "slow", "op": "workspace-search", "query": "never-present-token",
	})
	r := wsImmediate(t, svcSvc, ioc, map[string]any{
		"id": "cancel1", "op": "workspace-search-cancel", "request_id": "slow",
	})
	if r["ok"] != true || r["cancelled"] != true {
		t.Fatalf("cancel response = %v", r)
	}
	r = wsPumpSearch(t, svcSvc, ioc, "slow")
	if r["ok"] != true || r["cancelled"] != true || r["status"] != "cancelled" {
		t.Fatalf("cancelled search = %v", r)
	}
	r = wsSearch(t, svcSvc, ioc, map[string]any{
		"id": "timeout", "op": "workspace-search", "query": "never-present-token", "timeout_ms": 1,
	})
	if r["ok"] != true || r["timed_out"] != true || r["status"] != "timed_out" {
		t.Fatalf("timeout search = %v", r)
	}
}

func TestWorkspaceSearchFTSConcurrentSearches(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for i := 0; i < 40; i++ {
		wsFTSWriteText(t, work, fmt.Sprintf("f%02d.txt", i),
			fmt.Sprintf("needle %d\nother token %d\n", i, i))
	}
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}

	type caseReq struct {
		query string
		limit int
	}
	reqs := []caseReq{
		{"needle", 200},
		{"other token", 10},
		{"needle", 3},
		{"token", 200},
	}
	want := make([]workspaceSearchResult, len(reqs))
	for i, rq := range reqs {
		res, stopped := wsFTSBaseline(t, work, ".", rq.query, rq.limit, 5000)
		if stopped {
			t.Fatal("baseline stopped")
		}
		want[i] = res
	}
	var wg sync.WaitGroup
	errCh := make(chan string, len(reqs)*2)
	for round := 0; round < 2; round++ {
		for i, rq := range reqs {
			i, rq := i, rq
			wg.Add(1)
			go func() {
				defer wg.Done()
				got, stopped := wsFTSDirect(t, svc, work, ".", rq.query, rq.limit, 5000)
				if stopped {
					errCh <- fmt.Sprintf("stopped for %q", rq.query)
					return
				}
				if !reflect.DeepEqual(got, want[i]) {
					gb, _ := json.Marshal(got)
					wb, _ := json.Marshal(want[i])
					errCh <- fmt.Sprintf("mismatch %q:\ngot %s\nwant %s", rq.query, gb, wb)
				}
			}()
		}
	}
	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}
	wsFTSAssertSafeIndex(t, rt)
}

func TestWorkspaceSearchFTSMaxFilesCapFallsBackToScanner(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < workspaceSearchMaxFiles+2; i++ {
		name := filepath.Join(work, "sub", fmt.Sprintf("f%05d.txt", i))
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	got := wsFTSAssertParity(t, svc, work, "needle", 200, 30000)
	if !got.ScanTruncated || got.FilesScanned != workspaceSearchMaxFiles {
		t.Fatalf("max-files cap result = scan_truncated=%v files_scanned=%d", got.ScanTruncated, got.FilesScanned)
	}
	gotSub := wsFTSAssertParityOpts(t, svc, work, "sub", "needle", true, true, 200, 30000)
	if !gotSub.ScanTruncated || gotSub.FilesScanned != workspaceSearchMaxFiles {
		t.Fatalf("subdir max-files cap result = scan_truncated=%v files_scanned=%d",
			gotSub.ScanTruncated, gotSub.FilesScanned)
	}
}

func TestWorkspaceSearchFTSSpecialQueryParity(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	alphabet := []rune("abcABC ._-/:;\"\\\n\t") // simple + punctuation/whitespace
	alphabet = append(alphabet, []rune("é中😀ßΣ\u0301")...)
	// Deterministic pseudo-random content containing many tricky substrings.
	var state uint32 = 0x12345678
	next := func() int {
		state = state*1664525 + 1013904223
		return int((state >> 8) & 0x7fffffff)
	}
	for f := 0; f < 16; f++ {
		var b strings.Builder
		for line := 0; line < 8; line++ {
			for i := 0; i < 18; i++ {
				b.WriteRune(alphabet[next()%len(alphabet)])
			}
			b.WriteByte('\n')
		}
		wsFTSWriteText(t, work, fmt.Sprintf("fuzz/f%02d.txt", f), b.String())
	}
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	queries := []string{
		"a.c", " . ", ":;A", "\"\\\n", "\t\n ", "中文测", "😀😀😀", "éßA", "A B",
		"a''b", "\\A\t", " abc", "abc ", "\n\tab", "_ -",
	}
	for i := 0; i < 80; i++ {
		n := 3 + next()%5
		var q strings.Builder
		for j := 0; j < n; j++ {
			q.WriteRune(alphabet[next()%len(alphabet)])
		}
		queries = append(queries, q.String())
	}
	for _, q := range queries {
		if !utf8.ValidString(q) || strings.IndexByte(q, 0) >= 0 || len([]rune(q)) < 3 {
			continue
		}
		wsFTSAssertParity(t, svc, work, q, 200, 5000)
	}
	wsFTSAssertSafeIndex(t, rt)
}

func TestWorkspaceSearchFTSSubdirAndRecurseFalseParity(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsFTSFixtureParity(t, work)
	wsFTSWriteText(t, work, "sub/many.txt", strings.Repeat("needle sub line\n", workspaceSearchMaxMatchesPerFile+30))
	wsFTSWriteText(t, work, "sub/more/needle.txt", "needle nested more\n")
	wsFTSWriteText(t, work, "sub/upper.txt", "Needle sub upper\nneedle sub lower\n")
	wsFTSWriteText(t, work, "sub/unicode.txt", "中文测试子目录\nneedle sub unicode\n")
	wsFTSWriteText(t, work, "sub/pic.png", "needle png sub\n")
	wsFTSWrite(t, work, "sub/nul.bin", []byte("needle\x00sub binary\n"))
	wsFTSWriteText(t, work, "sub/huge.txt", "needle\n"+strings.Repeat("x", workspaceSearchMaxFileBytes))
	wsFTSWriteText(t, work, "sub/.git/config", "needle sub git skipped\n")
	wsFTSWriteText(t, work, "sub/deep/.git/config", "needle deep git skipped\n")
	outside := t.TempDir()
	wsFTSWriteText(t, outside, "secret.txt", "needle outside secret\n")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "sub", "escape-file.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "a.txt"), filepath.Join(work, "sub", "inside-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(work, "sub", "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := wsFTSSnapshotTree(t, work)

	// Each root/recurse variant proves the fast path is actually used (the
	// owned index is created) and matches the authoritative scanner exactly.
	for _, tc := range []struct {
		rootRel string
		recurse bool
		query   string
		limit   int
	}{
		{"sub", true, "needle", workspaceSearchDefaultLimit},
		{".", false, "needle", workspaceSearchDefaultLimit},
		{"sub", false, "needle", workspaceSearchDefaultLimit},
		{"sub/deep", true, "needle", workspaceSearchDefaultLimit},
		{"sub/deep", false, "needle", workspaceSearchDefaultLimit},
		{"sub", true, "Needle", workspaceSearchDefaultLimit},
		{"sub", true, "中文测", workspaceSearchDefaultLimit},
		{"sub", true, "a.c", workspaceSearchDefaultLimit},
		{"sub", true, "needle", 3},
		{"sub", false, "needle", 2},
		{"sub", true, "needle", 500},
	} {
		rt := t.TempDir()
		svc := &contextService{runtimeDir: rt}
		got := wsFTSAssertParityOpts(t, svc, work, tc.rootRel, tc.query, true, tc.recurse,
			tc.limit, 5000)
		if tc.rootRel == "sub" && tc.query == "needle" && tc.limit == workspaceSearchDefaultLimit &&
			!tc.recurse {
			// Shallow subdir: no nested matches, no nested skips.
			if got.ScanTruncated || got.Matches == nil {
				t.Fatalf("shallow subdir result malformed: %+v", got)
			}
		}
		if tc.rootRel == "sub" && tc.recurse && tc.query == "needle" &&
			tc.limit == workspaceSearchDefaultLimit {
			if got.MatchCount == 0 || got.FilesSkippedBinary < 2 || got.FilesSkippedLarge < 1 {
				t.Fatalf("subdir skips/matches unexpected: %+v", got)
			}
		}
		wsFTSAssertSafeIndex(t, rt)
	}

	// Root shallow has only top-level files; dot-git and nested dirs skipped.
	rootShallow := wsFTSAssertParityOpts(t, &contextService{runtimeDir: t.TempDir()},
		work, ".", "needle", true, false, workspaceSearchDefaultLimit, 5000)
	for _, m := range rootShallow.Matches {
		if strings.Contains(m.Path, "/") {
			t.Fatalf("recurse=false root returned nested path %q", m.Path)
		}
	}
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("workspace changed during subdir fast searches")
	}
}

func TestWorkspaceSearchFTSSubdirRootSymlinkAndGitFallback(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsFTSWriteText(t, work, "sub/inside.txt", "needle inside alias\n")
	wsFTSWriteText(t, work, "sub/deep/c.txt", "needle deep alias\n")
	wsFTSWriteText(t, work, ".git/config", "needle git explicit\n")
	wsFTSWriteText(t, work, "a.txt", "needle root\n")
	outside := t.TempDir()
	wsFTSWriteText(t, outside, "secret.txt", "needle outside secret\n")
	if err := os.Symlink(filepath.Join(work, "sub"), filepath.Join(work, "alias-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "escape-dir")); err != nil {
		t.Fatal(err)
	}

	rt := t.TempDir()
	svc, ioc := newWSFTSearchService(t, work, "edit", rt)
	// A symlink directory inside the workspace resolves to an indexed subtree;
	// display paths keep the requested alias prefix and parity holds.
	r := wsSearch(t, svc, ioc, map[string]any{
		"id": "alias", "op": "workspace-search", "query": "needle", "path": "alias-dir",
	})
	if r["ok"] != true || r["match_count"].(float64) != 2 {
		t.Fatalf("symlink subdir search = %v", r)
	}
	ms := wsMatches(t, r)
	for _, m := range ms {
		if !strings.HasPrefix(m["path"].(string), "alias-dir/") {
			t.Fatalf("symlink subdir path prefix = %v", m)
		}
	}
	wsFTSAssertSafeIndex(t, rt)

	// A symlink root escaping the workspace falls back to the scanner.
	r = wsSearch(t, svc, ioc, map[string]any{
		"id": "escape", "op": "workspace-search", "query": "needle", "path": "escape-dir",
	})
	if r["ok"] != true || r["match_count"].(float64) != 1 ||
		wsMatches(t, r)[0]["path"] != "escape-dir/secret.txt" {
		t.Fatalf("outside symlink subdir search = %v", r)
	}

	// Explicitly searching the .git root subtree is not served by the shared
	// index (which skips .git recursively) and falls back without an index.
	rtGit := t.TempDir()
	svcGit := &contextService{runtimeDir: rtGit}
	got := wsFTSAssertParityOpts(t, svcGit, work, ".git", "needle", true, true,
		workspaceSearchDefaultLimit, 5000)
	if got.MatchCount != 1 || got.Matches[0].Path != ".git/config" {
		t.Fatalf(".git root parity result = %+v", got)
	}
	if _, err := os.Lstat(filepath.Join(rtGit, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf(".git root search created an index (err=%v)", err)
	}
}

func TestWorkspaceSearchFTSCaseInsensitiveParity(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "needle first\nno\nNEEDLE twice needle\n")
	wsFTSWriteText(t, work, "z.txt", "Nothing\nnEeDlE here\r\n")
	wsFTSWriteText(t, work, "sub/b.txt", "Needle upper\nneedle lower\n")
	wsFTSWriteText(t, work, "sub/deep/c.txt", "a.c literal\nABC regex\nquote \"x\" here\nback\\slash here\n")
	wsFTSWriteText(t, work, "sub/upper.txt", "NEEDLE ONLY\n")
	wsFTSWriteText(t, work, "unicode.txt", "中文测试文本\nneedle unicode\n")
	// Unicode simple-fold traps: Kelvin sign folds to K/k, long s folds to S/s.
	wsFTSWriteText(t, work, "fold.txt", "\u212Aelvin line\n\u017Fun line\n")
	wsFTSWrite(t, work, "invalid-utf8.txt", []byte{0xff, 'n', 'e', 'e', 'd', 'l', 'e', '\n'})
	wsFTSWrite(t, work, "nul.bin", []byte("needle\x00binary\n"))
	wsFTSWriteText(t, work, "pic.png", "needle png\n")
	wsFTSWriteText(t, work, "huge.txt", "needle\n"+strings.Repeat("x", workspaceSearchMaxFileBytes))
	wsFTSWriteText(t, work, "long.txt", "prefix "+strings.Repeat("x", workspaceSearchMaxLineBytes+50)+" needle\n")
	wsFTSWriteText(t, work, ".git/config", "needle git skipped\n")
	var many strings.Builder
	for i := 0; i < workspaceSearchMaxMatchesPerFile+20; i++ {
		many.WriteString("NEEDLE line\n")
	}
	wsFTSWriteText(t, work, "many.txt", many.String())

	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	before := wsFTSSnapshotTree(t, work)
	queries := []string{
		"needle", "Needle", "NEEDLE", "nEeDlE", "a.c", "A.C", "ABC REGEX",
		`quote "x"`, `QUOTE "X"`, `back\slash`, "BACK\\SLASH",
		"kel", "KEL", "sun", "SUN", "ell", "fun", "line",
		".. ", "!! ", "   ",
	}
	for _, q := range queries {
		wsFTSAssertParityOpts(t, svc, work, ".", q, false, true, workspaceSearchDefaultLimit, 5000)
	}
	// Special-fold matches must survive via the always-candidate non-ASCII
	// rule and be positioned exactly by the authoritative matcher.
	got := wsFTSAssertParityOpts(t, svc, work, ".", "kel", false, true, workspaceSearchDefaultLimit, 5000)
	foundKelvin := false
	for _, m := range got.Matches {
		if m.Path == "fold.txt" && m.Line == 1 && m.Text == "\u212Aelvin line" {
			foundKelvin = true
		}
	}
	if !foundKelvin {
		t.Fatalf("case-insensitive Kelvin match missing: %+v", got.Matches)
	}
	wsFTSAssertSafeIndex(t, rt)

	// Subdirectory and shallow variants in case-insensitive mode.
	wsFTSAssertParityOpts(t, svc, work, "sub", "NEEDLE", false, true, 3, 5000)
	wsFTSAssertParityOpts(t, svc, work, "sub", "needle", false, false, workspaceSearchDefaultLimit, 5000)
	wsFTSAssertParityOpts(t, svc, work, ".", "NEEDLE", false, false, workspaceSearchDefaultLimit, 5000)
	wsFTSAssertParityOpts(t, svc, work, "sub/deep", `QUOTE "X"`, false, true, workspaceSearchDefaultLimit, 5000)
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("workspace changed during case-insensitive fast searches")
	}

	// Non-ASCII case-insensitive queries stay on the scanner and do not create
	// an index on their own.
	for _, q := range []string{"中文测", "needle中", "Ééx"} {
		rtFallback := t.TempDir()
		svcFallback := &contextService{runtimeDir: rtFallback}
		wsFTSAssertParityOpts(t, svcFallback, work, ".", q, false, true,
			workspaceSearchDefaultLimit, 5000)
		if _, err := os.Lstat(filepath.Join(rtFallback, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
			t.Fatalf("case-insensitive non-ASCII query %q created an index (err=%v)", q, err)
		}
	}

	// Short case-insensitive queries also fall back.
	rtShort := t.TempDir()
	svcShort := &contextService{runtimeDir: rtShort}
	wsFTSAssertParityOpts(t, svcShort, work, ".", "ab", false, true, workspaceSearchDefaultLimit, 5000)
	if _, err := os.Lstat(filepath.Join(rtShort, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("short case-insensitive query created an index (err=%v)", err)
	}
}

func TestWorkspaceSearchFTSCaseInsensitivePropertyParity(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	alphabet := []rune("aAbBcCkKsS .,_-/:\"\\\t\né中😀ßΣ\u212A\u017F\u0301")
	var state uint32 = 0x9e3779b9
	next := func() int {
		state = state*1664525 + 1013904223
		return int((state >> 8) & 0x7fffffff)
	}
	for f := 0; f < 12; f++ {
		var b strings.Builder
		for line := 0; line < 7; line++ {
			for i := 0; i < 16; i++ {
				b.WriteRune(alphabet[next()%len(alphabet)])
			}
			b.WriteByte('\n')
		}
		wsFTSWriteText(t, work, fmt.Sprintf("sub/fuzz/f%02d.txt", f), b.String())
	}
	wsFTSWrite(t, work, "sub/fuzz/invalid.bin.txt", []byte{'a', 0xff, 'B', 'c', '\n'})
	queries := []string{"abc", "ABC", "aBc", "k.s", "KKS", `a"b`, "a\\b", "\t \n"}
	for i := 0; i < 60; i++ {
		n := 3 + next()%6
		var q strings.Builder
		for j := 0; j < n; j++ {
			q.WriteRune(alphabet[next()%len(alphabet)])
		}
		queries = append(queries, q.String())
	}
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	for i, q := range queries {
		if !utf8.ValidString(q) || strings.IndexByte(q, 0) >= 0 || utf8.RuneCountInString(q) < 3 {
			continue
		}
		rootRel := "."
		recurse := true
		if i%5 == 0 {
			rootRel = "sub"
		} else if i%7 == 0 {
			rootRel = "sub/fuzz"
			recurse = false
		}
		wsFTSAssertParityOpts(t, svc, work, rootRel, q, false, recurse, 200, 5000)
	}
	wsFTSAssertSafeIndex(t, rt)
}

func TestWorkspaceSearchFTSNoQueryOrContentLeakInRestoreOrLogs(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "RESULT_SECRET_WORD_111 needle\n")
	wsFTSWriteText(t, work, "b.txt", "ordinary content without query\n")
	rt := t.TempDir()
	restoreDir := t.TempDir()
	restorePath := filepath.Join(restoreDir, "restore.json")
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-ws-leak", "command", 8)
	svc.runtimeDir = rt
	svc.restorePath = restorePath
	t.Cleanup(func() { svc.closeAsync() })
	line, _ := json.Marshal(map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": "command",
	})
	svc.handleLine(string(line))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	if r := wsImmediate(t, svc, ioc, map[string]any{"id": "save0", "op": "restore-save"}); r["ok"] != true {
		t.Fatalf("restore-save before = %v", r)
	}
	before, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	const query = "QUERY_SECRET_TOKEN_222"
	r := wsSearch(t, svc, ioc, map[string]any{"id": "search", "op": "workspace-search", "query": query})
	if r["ok"] != true || r["match_count"].(float64) != 0 {
		t.Fatalf("query-only search failed: %v", r)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "search2", "op": "workspace-search", "query": "RESULT_SECRET_WORD_111"})
	if r["ok"] != true || r["match_count"].(float64) != 1 {
		t.Fatalf("search failed: %v", r)
	}
	wsFTSAssertSafeIndex(t, rt)
	if r := wsImmediate(t, svc, ioc, map[string]any{"id": "save1", "op": "restore-save"}); r["ok"] != true {
		t.Fatalf("restore-save after = %v", r)
	}
	after, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("workspace-search changed restore file")
	}
	if strings.Contains(string(after), "RESULT_SECRET_WORD_111") || strings.Contains(string(after), query) ||
		strings.Contains(string(after), "workspace-search-") {
		t.Fatalf("restore leaked query/content/id")
	}
	// The query itself must not be stored in the index file.
	indexData, err := os.ReadFile(filepath.Join(rt, workspaceFTSIndexFilename))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(indexData), query) {
		t.Fatalf("index stored search query text")
	}
}

func BenchmarkWorkspaceSearchFTS(b *testing.B) {
	work := b.TempDir()
	var body strings.Builder
	body.WriteString("alpha beta gamma delta epsilon zeta eta theta iota kappa\n")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&body, "ordinary line %d with enough text to be realistic for scanning\n", i)
	}
	body.WriteString("warm follower line without the token\n")
	for i := 0; i < 200; i++ {
		rel := fmt.Sprintf("dir%02d/file%03d.txt", i%10, i)
		content := strings.Replace(strings.Repeat(body.String(), 1), "warm follower", "follower", 1)
		if i%20 == 0 {
			content += "benchmark needle_token appears here\n"
		}
		full := filepath.Join(work, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o666); err != nil {
			b.Fatal(err)
		}
	}
	const query = "needle_token"
	matcher, err := compileWorkspaceSearchMatcher(query, false, true)
	if err != nil {
		b.Fatal(err)
	}
	expected, stopped := runWorkspaceSearchAt(work, ".", work, "search-test", matcher,
		"literal", true, true, workspaceSearchDefaultLimit, 5000, make(chan struct{}), make(chan struct{}))
	if stopped {
		b.Fatal("baseline stopped")
	}
	if expected.MatchCount == 0 {
		b.Fatal("benchmark fixture has no matches")
	}
	runFast := func(svc *contextService) workspaceSearchResult {
		res, stopped := svc.runWorkspaceSearchTask(work, ".", work, "search-test", matcher,
			"literal", true, true, workspaceSearchDefaultLimit, 5000,
			make(chan struct{}), make(chan struct{}))
		if stopped {
			b.Fatal("fast path stopped")
		}
		if !reflect.DeepEqual(res, expected) {
			b.Fatalf("benchmark result mismatch:\ngot=%+v\nwant=%+v", res, expected)
		}
		return res
	}

	b.Run("BaselineScanner", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			res, stopped := runWorkspaceSearchAt(work, ".", work, "search-test", matcher,
				"literal", true, true, workspaceSearchDefaultLimit, 5000,
				make(chan struct{}), make(chan struct{}))
			if stopped || !reflect.DeepEqual(res, expected) {
				b.Fatal("baseline mismatch")
			}
		}
	})
	b.Run("ColdIndexBuild", func(b *testing.B) {
		base := b.TempDir()
		svc := &contextService{}
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			rt := filepath.Join(base, "rt")
			_ = os.RemoveAll(rt)
			if err := os.Mkdir(rt, 0o700); err != nil {
				b.Fatal(err)
			}
			svc.runtimeDir = rt
			b.StartTimer()
			runFast(svc)
		}
	})
	b.Run("WarmAgedIndex", func(b *testing.B) {
		rt := b.TempDir()
		svc := &contextService{runtimeDir: rt}
		runFast(svc) // warm the index once
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			runFast(svc)
		}
	})
}

func BenchmarkWorkspaceSearchFTSVariants(b *testing.B) {
	work := b.TempDir()
	writeBench := func(rel, content string) {
		full := filepath.Join(work, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o666); err != nil {
			b.Fatal(err)
		}
	}
	var body strings.Builder
	body.WriteString("alpha beta gamma delta epsilon zeta eta theta iota kappa\n")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&body, "ordinary line %d with enough text to be realistic for scanning\n", i)
	}
	for i := 0; i < 80; i++ {
		content := body.String() + fmt.Sprintf("root file %d\n", i)
		if i%8 == 0 {
			content += "benchmark needle_token appears at root\n"
		}
		writeBench(fmt.Sprintf("root%03d.txt", i), content)
	}
	for i := 0; i < 120; i++ {
		content := body.String() + fmt.Sprintf("sub file %d\n", i)
		if i%8 == 0 {
			content += "benchmark needle_token appears in sub\n"
		}
		writeBench(fmt.Sprintf("sub/file%03d.txt", i), content)
	}

	scenarios := []struct {
		name          string
		rootRel       string
		query         string
		caseSensitive bool
		recurse       bool
	}{
		{"SubdirRecursive", "sub", "needle_token", true, true},
		{"RootShallow", ".", "needle_token", true, false},
		{"CaseInsensitiveRoot", ".", "NEEDLE_TOKEN", false, true},
	}
	for _, sc := range scenarios {
		sc := sc
		matcher, err := compileWorkspaceSearchMatcher(sc.query, false, sc.caseSensitive)
		if err != nil {
			b.Fatal(err)
		}
		fullRoot := resolveWorkPath(work, sc.rootRel)
		baseline := func() workspaceSearchResult {
			res, stopped := runWorkspaceSearchAt(work, sc.rootRel, fullRoot, "search-test", matcher,
				"literal", sc.caseSensitive, sc.recurse, workspaceSearchDefaultLimit, 5000,
				make(chan struct{}), make(chan struct{}))
			if stopped {
				b.Fatal("baseline stopped")
			}
			return res
		}
		expected := baseline()
		if expected.MatchCount == 0 {
			b.Fatalf("%s benchmark fixture has no matches", sc.name)
		}
		runFast := func(svc *contextService) workspaceSearchResult {
			res, stopped := svc.runWorkspaceSearchTask(work, sc.rootRel, fullRoot, "search-test", matcher,
				"literal", sc.caseSensitive, sc.recurse, workspaceSearchDefaultLimit, 5000,
				make(chan struct{}), make(chan struct{}))
			if stopped {
				b.Fatal("fast path stopped")
			}
			if !reflect.DeepEqual(res, expected) {
				b.Fatalf("%s benchmark result mismatch:\ngot=%+v\nwant=%+v", sc.name, res, expected)
			}
			return res
		}
		b.Run(sc.name+"/BaselineScanner", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if res := baseline(); !reflect.DeepEqual(res, expected) {
					b.Fatal("baseline mismatch")
				}
			}
		})
		b.Run(sc.name+"/WarmAgedIndex", func(b *testing.B) {
			svc := &contextService{runtimeDir: b.TempDir()}
			runFast(svc) // warm the index once
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				runFast(svc)
			}
		})
	}
}
