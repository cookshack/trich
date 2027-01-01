//go:build cgo

package logic

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func symbolShareFixture(t *testing.T) (string, string) {
	t.Helper()
	fixture := filepath.Join("fixtures", "symbols", "gvmd-gvm-libs")
	root := t.TempDir()
	work := filepath.Join(root, "gvmd")
	gvmLibs := filepath.Join(root, "gvm-libs")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	copySymbolFixture(t, filepath.Join(fixture, "gvmd"), work)
	copySymbolFixture(t, filepath.Join(fixture, "gvm-libs"), gvmLibs)
	return work, gvmLibs
}

func symbolShareQueryFoo(t *testing.T, svc *contextService, ioc *revealCaptureIO) map[string]any {
	t.Helper()
	return gotoSend(t, svc, ioc, map[string]any{
		"id": "q-foo", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
}

func symbolShareChmodTree(t *testing.T, root string, mode os.FileMode) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if os.Chmod(p, mode) == nil {
				count++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

type symbolShareFakeInfo struct {
	mode  os.FileMode
	uid   uint32
	nlink uint64
}

func (f symbolShareFakeInfo) Name() string       { return "cache.db" }
func (f symbolShareFakeInfo) Size() int64        { return 0 }
func (f symbolShareFakeInfo) Mode() os.FileMode  { return f.mode }
func (f symbolShareFakeInfo) ModTime() time.Time { return time.Unix(0, 0) }
func (f symbolShareFakeInfo) IsDir() bool        { return false }
func (f symbolShareFakeInfo) Sys() any {
	return &syscall.Stat_t{Uid: f.uid, Nlink: f.nlink}
}

func TestSymbolCacheFileValidationOwnershipModeAndLink(t *testing.T) {
	valid := symbolShareFakeInfo{mode: 0o600, uid: uint32(os.Getuid()), nlink: 1}
	if err := validateSymbolCacheFileInfo(valid); err != nil {
		t.Fatalf("valid cache info rejected: %v", err)
	}
	cases := map[string]symbolShareFakeInfo{
		"wrong_owner": {mode: 0o600, uid: uint32(os.Getuid()) + 1, nlink: 1},
		"group_read":  {mode: 0o640, uid: uint32(os.Getuid()), nlink: 1},
		"executable":  {mode: 0o700, uid: uint32(os.Getuid()), nlink: 1},
		"hardlink":    {mode: 0o600, uid: uint32(os.Getuid()), nlink: 2},
		"symlink":     {mode: 0o600 | os.ModeSymlink, uid: uint32(os.Getuid()), nlink: 1},
	}
	for name, fi := range cases {
		if err := validateSymbolCacheFileInfo(fi); !errors.Is(err, errSymbolCacheUnsafeFile) {
			t.Fatalf("%s info accepted: %v", name, err)
		}
	}
}

func TestSymbolIndexSharedCacheSameRootsAcrossContexts(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	work, gvmLibs := symbolShareFixture(t)
	gotoWriteFile(t, filepath.Join(work, "src", "share_secret.c"),
		"// SHARE_CACHE_SECRET_COMMENT\nint share_secret_fn(void) { return 0; }\n")

	svcA, iocA := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svcA.contextID = "shared-a"
	r := symbolShareQueryFoo(t, svcA, iocA)
	if r["ok"] != true || r["status"] != "ok" || findCandidate(candidateList(t, r), "../gvm-libs/src/foo.c", "definition") == nil {
		t.Fatalf("context A cold query = %v", r)
	}
	svcA.flushSymbolIndex()
	idxA := svcA.currentSymbolIndex()
	pathA, ok := idxA.cacheFilePath()
	if !ok {
		t.Fatal("context A cache path unavailable")
	}
	if fi, err := os.Lstat(pathA); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("cache file mode/lstat = %v err=%v", fi, err)
	}
	if _, _, _, entries, err := symbolCacheTestRead(pathA); err != nil || len(entries) == 0 {
		t.Fatalf("cache db invalid entries=%d err=%v", len(entries), err)
	}
	raw, err := os.ReadFile(pathA)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), work) || strings.Contains(string(raw), gvmLibs) ||
		strings.Contains(string(raw), "SHARE_CACHE_SECRET") {
		t.Fatal("shared cache leaked absolute root path or source secret")
	}

	// Make source files unreadable to prove the second context serves warm
	// cached entries instead of reparsing deep files.
	changed := symbolShareChmodTree(t, work, 0o000) + symbolShareChmodTree(t, gvmLibs, 0o000)
	if changed == 0 {
		t.Fatal("no fixture files chmodded")
	}
	t.Cleanup(func() {
		_ = symbolShareChmodTree(t, work, 0o644)
		_ = symbolShareChmodTree(t, gvmLibs, 0o644)
	})

	// Different context id (and a different profile config) with the same
	// canonical roots must reuse the exact same cache database.
	svcB, iocB := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svcB.contextID = "shared-b"
	svcB.profileConfig.Profile = "OtherProfile"
	svcB.profileConfig.Options = map[string]any{"symbols.cache.enabled": true}
	r = symbolShareQueryFoo(t, svcB, iocB)
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("context B warm query = %v", r)
	}
	if c := findCandidate(candidateList(t, r), "../gvm-libs/src/foo.c", "definition"); c == nil || c["line"].(float64) != 1 {
		t.Fatalf("context B warm candidate = %v", r)
	}
	idxB := svcB.currentSymbolIndex()
	stB := idxB.statsSnapshot()
	if stB["cache_warm"] != true {
		t.Fatalf("context B did not use shared warm cache: %v", stB)
	}
	pathB, ok := idxB.cacheFilePath()
	if !ok || pathA != pathB {
		t.Fatalf("shared cache path mismatch A=%q B=%q ok=%v", pathA, pathB, ok)
	}
	if idxB.cacheDirty {
		t.Fatal("warm shared cache context left dirty state")
	}
	entries, derr := os.ReadDir(filepath.Dir(pathA))
	if derr != nil {
		t.Fatal(derr)
	}
	cacheDBs := 0
	for _, de := range entries {
		if strings.HasSuffix(de.Name(), ".db") {
			cacheDBs++
		}
	}
	if cacheDBs != 1 {
		t.Fatalf("same root set produced %d cache databases, want 1", cacheDBs)
	}
}

func TestSymbolIndexSharedCacheDifferentRootsIsolation(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)

	workA := t.TempDir()
	workB := t.TempDir()
	gotoWriteFile(t, filepath.Join(workA, "src", "a.c"), "int alpha_only(void) { return 1; }\n")
	gotoWriteFile(t, filepath.Join(workB, "src", "b.c"), "int beta_only(void) { return 2; }\n")

	svcA, iocA := symbolTestService(t, workA, "edit", nil, nil)
	svcA.contextID = "same-context"
	r := gotoSend(t, svcA, iocA, map[string]any{
		"id": "a", "op": "definition", "symbol": "alpha_only", "path": "src/a.c",
	})
	if r["status"] != "ok" || findCandidate(candidateList(t, r), "src/a.c", "definition") == nil {
		t.Fatalf("work A query = %v", r)
	}
	svcA.flushSymbolIndex()
	pathA, _ := svcA.currentSymbolIndex().cacheFilePath()

	svcB, iocB := symbolTestService(t, workB, "edit", nil, nil)
	svcB.contextID = "same-context"
	r = gotoSend(t, svcB, iocB, map[string]any{
		"id": "b", "op": "definition", "symbol": "beta_only", "path": "src/b.c",
	})
	if r["status"] != "ok" || findCandidate(candidateList(t, r), "src/b.c", "definition") == nil {
		t.Fatalf("work B query = %v", r)
	}
	svcB.flushSymbolIndex()
	pathB, _ := svcB.currentSymbolIndex().cacheFilePath()
	if pathA == "" || pathB == "" || pathA == pathB {
		t.Fatalf("different root sets collided on cache path A=%q B=%q", pathA, pathB)
	}
	r = gotoSend(t, svcB, iocB, map[string]any{
		"id": "b-cross", "op": "definition", "symbol": "alpha_only", "path": "src/b.c",
	})
	if findCandidate(candidateList(t, r), "src/a.c", "definition") != nil {
		t.Fatalf("work B saw work A symbols: %v", r)
	}
	if _, ok, _ := sqliteSymbolCacheLoad(pathB, svcB.activeSymbolRoots()); !ok {
		t.Fatal("work B cache not valid")
	}

	// Same work root with an extra configured root is a different root set
	// and must not collide with the work-only cache.
	extraRoot := filepath.Join(workA, "extra")
	gotoWriteFile(t, filepath.Join(extraRoot, "e.c"), "int extra_only(void) { return 3; }\n")
	svcC, iocC := symbolTestService(t, workA, "edit", []string{extraRoot}, nil)
	svcC.contextID = "same-context"
	r = gotoSend(t, svcC, iocC, map[string]any{
		"id": "extra", "op": "definition", "symbol": "extra_only", "path": "extra/e.c",
	})
	if r["status"] != "ok" || findCandidate(candidateList(t, r), "extra/e.c", "definition") == nil {
		t.Fatalf("extra-root query = %v", r)
	}
	if st := svcC.currentSymbolIndex().statsSnapshot(); st["cache_warm"] == true {
		t.Fatalf("different root set unexpectedly reused another cache: %v", st)
	}
	svcC.flushSymbolIndex()
	pathC, _ := svcC.currentSymbolIndex().cacheFilePath()
	if pathC == "" || pathC == pathA || pathC == pathB {
		t.Fatalf("extra root set cache path collision A=%q B=%q C=%q", pathA, pathB, pathC)
	}
}

func TestSymbolIndexSharedCacheLegacyMigration(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	work, gvmLibs := symbolShareFixture(t)

	seed, ioc := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	seed.contextID = "seed-ctx"
	if r := symbolShareQueryFoo(t, seed, ioc); r["status"] != "ok" {
		t.Fatalf("seed query = %v", r)
	}
	seed.flushSymbolIndex()
	seedIdx := seed.currentSymbolIndex()
	primary, ok := seedIdx.cacheFilePath()
	if !ok {
		t.Fatal("seed cache path unavailable")
	}
	data, err := os.ReadFile(primary)
	if err != nil {
		t.Fatal(err)
	}
	roots := seedIdx.rootsSnapshot()
	workCanon := seedIdx.workCanon
	if err := os.Remove(primary); err != nil {
		t.Fatal(err)
	}
	legacyKey := symbolIndexContextKey(workCanon, "legacy-ctx", roots)
	legacyPath := filepath.Join(filepath.Dir(primary), legacyKey+".db")
	if err := os.WriteFile(legacyPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	svc, ioc2 := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svc.contextID = "legacy-ctx"
	r := symbolShareQueryFoo(t, svc, ioc2)
	if r["status"] != "ok" || findCandidate(candidateList(t, r), "../gvm-libs/src/foo.c", "definition") == nil {
		t.Fatalf("legacy migration query = %v", r)
	}
	idx := svc.currentSymbolIndex()
	st := idx.statsSnapshot()
	if st["cache_warm"] != true {
		t.Fatalf("legacy cache was not reused: %v", st)
	}
	if _, err := os.Lstat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("legacy cache not removed after migration: %v", err)
	}
	if fi, err := os.Lstat(primary); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("migrated primary missing/mode: fi=%v err=%v", fi, err)
	}
	if _, _, _, entries, err := symbolCacheTestRead(primary); err != nil || len(entries) == 0 {
		t.Fatalf("migrated cache invalid entries=%d err=%v", len(entries), err)
	}
	if st["cache_removed"].(int) < 1 {
		t.Fatalf("legacy removal not counted: %v", st)
	}

	// A corrupt legacy cache is discarded safely and rebuilt cold.
	if err := os.Remove(primary); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, []byte("{broken legacy cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc2, ioc3 := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svc2.contextID = "legacy-ctx"
	r = symbolShareQueryFoo(t, svc2, ioc3)
	if r["status"] != "ok" {
		t.Fatalf("corrupt legacy fallback query = %v", r)
	}
	if _, err := os.Lstat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("corrupt legacy cache not discarded: %v", err)
	}
	if _, _, _, entries, err := symbolCacheTestRead(primary); err != nil || len(entries) == 0 {
		t.Fatalf("rebuilt primary after corrupt legacy invalid entries=%d err=%v", len(entries), err)
	}
}

func TestSymbolIndexSharedCacheCorruptUnsafeAndSymlinkFallback(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	work, gvmLibs := symbolShareFixture(t)

	newSvc := func(ctxID string) (*contextService, *revealCaptureIO) {
		svc, ioc := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
		svc.contextID = ctxID
		return svc, ioc
	}
	makeCache := func(ctxID string) string {
		if err := os.RemoveAll(filepath.Join(cacheRoot, "trich")); err != nil {
			t.Fatal(err)
		}
		svc, ioc := newSvc(ctxID)
		if r := symbolShareQueryFoo(t, svc, ioc); r["status"] != "ok" {
			t.Fatalf("makeCache query = %v", r)
		}
		svc.flushSymbolIndex()
		p, ok := svc.currentSymbolIndex().cacheFilePath()
		if !ok {
			t.Fatal("makeCache path unavailable")
		}
		if _, err := os.Lstat(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	expectWarmRebuild := func(cpath, ctxID string, wantRemoved int) {
		svc, ioc := newSvc(ctxID)
		r := symbolShareQueryFoo(t, svc, ioc)
		if r["status"] != "ok" || findCandidate(candidateList(t, r), "../gvm-libs/src/foo.c", "definition") == nil {
			t.Fatalf("fallback query = %v", r)
		}
		st := svc.currentSymbolIndex().statsSnapshot()
		if st["cache_warm"] == true {
			t.Fatalf("unsafe/corrupt cache reported warm: %v", st)
		}
		if removed := st["cache_removed"].(int); removed < wantRemoved {
			t.Fatalf("cache_removed=%d want >= %d", removed, wantRemoved)
		}
	}

	t.Run("corrupt", func(t *testing.T) {
		cpath := makeCache("corrupt-1")
		if err := os.WriteFile(cpath, []byte("not a sqlite database"), 0o600); err != nil {
			t.Fatal(err)
		}
		expectWarmRebuild(cpath, "corrupt-2", 1)
		schema, version, provider, entries, err := symbolCacheTestRead(cpath)
		if err != nil || schema != symbolIndexSchema || version != symbolCacheVersionText() ||
			provider != symbolIndexProviderVersion || len(entries) == 0 {
			t.Fatalf("corrupt cache not rebuilt: err=%v schema=%q version=%q provider=%q n=%d",
				err, schema, version, provider, len(entries))
		}
	})

	t.Run("oversized", func(t *testing.T) {
		cpath := makeCache("oversized-1")
		if err := os.Truncate(cpath, symbolIndexCacheMaxFileBytes+1); err != nil {
			t.Fatal(err)
		}
		expectWarmRebuild(cpath, "oversized-2", 1)
		if fi, err := os.Lstat(cpath); err != nil || fi.Size() > symbolIndexCacheMaxFileBytes {
			t.Fatalf("oversized cache not bounded/rebuilt: fi=%v err=%v", fi, err)
		}
	})

	t.Run("wrong_mode", func(t *testing.T) {
		cpath := makeCache("mode-1")
		before, err := os.ReadFile(cpath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(cpath, 0o644); err != nil {
			t.Fatal(err)
		}
		expectWarmRebuild(cpath, "mode-2", 0)
		fi, err := os.Lstat(cpath)
		if err != nil || fi.Mode().Perm() != 0o644 {
			t.Fatalf("unsafe-mode cache was modified: fi=%v err=%v", fi, err)
		}
		after, err := os.ReadFile(cpath)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("unsafe-mode cache bytes changed: err=%v", err)
		}
		_ = os.Chmod(cpath, 0o600)
	})

	t.Run("symlink", func(t *testing.T) {
		cpath := makeCache("symlink-1")
		outside := filepath.Join(t.TempDir(), "outside.db")
		const sentinel = "OUTSIDE_SYMLINK_TARGET"
		if err := os.WriteFile(outside, []byte(sentinel), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(cpath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, cpath); err != nil {
			t.Fatal(err)
		}
		expectWarmRebuild(cpath, "symlink-2", 0)
		if lfi, err := os.Lstat(cpath); err != nil || lfi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("cache symlink changed: fi=%v err=%v", lfi, err)
		}
		if data, err := os.ReadFile(outside); err != nil || string(data) != sentinel {
			t.Fatalf("symlink target modified: data=%q err=%v", data, err)
		}
	})

	t.Run("hardlink", func(t *testing.T) {
		cpath := makeCache("hardlink-1")
		outside := filepath.Join(t.TempDir(), "outside-hard.db")
		const sentinel = "OUTSIDE_HARDLINK_TARGET"
		if err := os.WriteFile(outside, []byte(sentinel), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(cpath); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(outside, cpath); err != nil {
			t.Fatal(err)
		}
		expectWarmRebuild(cpath, "hardlink-2", 0)
		if data, err := os.ReadFile(outside); err != nil || string(data) != sentinel {
			t.Fatalf("hardlink target modified: data=%q err=%v", data, err)
		}
	})

	t.Run("symlink_cache_dirs", func(t *testing.T) {
		for _, kind := range []string{"trich", "symbols"} {
			subRoot := t.TempDir()
			t.Setenv("XDG_CACHE_HOME", subRoot)
			target := t.TempDir()
			if kind == "trich" {
				if err := os.Symlink(target, filepath.Join(subRoot, "trich")); err != nil {
					t.Fatal(err)
				}
			} else {
				trichDir := filepath.Join(subRoot, "trich")
				if err := os.MkdirAll(trichDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(trichDir, "symbols")); err != nil {
					t.Fatal(err)
				}
			}
			svc, ioc := newSvc("unsafe-dir-" + kind)
			if r := symbolShareQueryFoo(t, svc, ioc); r["status"] != "ok" {
				t.Fatalf("unsafe cache dir query = %v", r)
			}
			svc.flushSymbolIndex()
			if _, ok := svc.currentSymbolIndex().cacheFilePath(); ok {
				t.Fatalf("unsafe cache dir %s reported cache path", kind)
			}
			if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
				t.Fatalf("unsafe cache dir %s wrote into target: entries=%v err=%v", kind, entries, err)
			}
		}
	})
}

func TestSymbolIndexSharedCacheDirtyFlushReplacementAndCorrupt(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	work, gvmLibs := symbolShareFixture(t)
	svc, ioc := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svc.contextID = "dirty-ctx"
	if r := symbolShareQueryFoo(t, svc, ioc); r["status"] != "ok" {
		t.Fatalf("initial query = %v", r)
	}
	svc.flushSymbolIndex()
	idx := svc.currentSymbolIndex()
	cpath, ok := idx.cacheFilePath()
	if !ok {
		t.Fatal("cache path unavailable")
	}
	if idx.cacheDirty {
		t.Fatal("clean flush left dirty state")
	}

	gotoWriteFile(t, filepath.Join(work, "src", "dirty_new.c"), "int dirty_new_fn(void) { return 7; }\n")
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "dirty", "op": "definition", "symbol": "dirty_new_fn", "path": "src/main.c",
	})
	if r["status"] != "ok" || findCandidate(candidateList(t, r), "src/dirty_new.c", "definition") == nil {
		t.Fatalf("dirty query = %v", r)
	}
	idx.mu.Lock()
	dirtyKeyFound := false
	for key := range idx.cacheDirtyKeys {
		if strings.HasSuffix(key, "\x00src/dirty_new.c") {
			dirtyKeyFound = true
		}
	}
	dirtyBefore := idx.cacheDirty
	idx.mu.Unlock()
	if !dirtyBefore || !dirtyKeyFound {
		t.Fatal("source change did not leave bounded dirty cache state")
	}

	// Replace the cache with a symlink: the flush must refuse, keep the dirty
	// state, and leave the symlink target untouched.
	outside := filepath.Join(t.TempDir(), "sentinel.db")
	const sentinel = "DIRTY_SENTINEL_TARGET"
	if err := os.WriteFile(outside, []byte(sentinel), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cpath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, cpath); err != nil {
		t.Fatal(err)
	}
	svc.flushSymbolIndex()
	idx.mu.Lock()
	stillDirty := idx.cacheDirty
	idx.mu.Unlock()
	if !stillDirty {
		t.Fatal("unsafe symlink flush cleared dirty state")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != sentinel {
		t.Fatalf("sentinel target modified: data=%q err=%v", data, err)
	}

	// Replace the symlink with a corrupt regular inode: the next flush must
	// discard the corrupt inode, write a fresh valid shared cache, and clear
	// only the flushed dirty keys.
	if err := os.Remove(cpath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cpath, []byte("corrupt replacement inode"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc.flushSymbolIndex()
	idx.mu.Lock()
	if idx.cacheDirty || len(idx.cacheDirtyKeys) != 0 {
		idx.mu.Unlock()
		t.Fatalf("successful recovery flush left dirty state: dirty=%v keys=%d", idx.cacheDirty, len(idx.cacheDirtyKeys))
	}
	idx.mu.Unlock()
	if data, err := os.ReadFile(outside); err != nil || string(data) != sentinel {
		t.Fatalf("sentinel target modified after recovery: data=%q err=%v", data, err)
	}
	if fi, err := os.Lstat(cpath); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("recovered cache mode = %v err=%v", fi, err)
	}
	_, _, _, entries, err := symbolCacheTestRead(cpath)
	if err != nil {
		t.Fatalf("recovered cache unreadable: %v", err)
	}
	foundNew := false
	for _, ent := range entries {
		if ent.RootRelPath == "src/dirty_new.c" {
			foundNew = true
		}
	}
	if !foundNew {
		t.Fatal("recovered cache missing dirty new file entry")
	}
}

func TestSymbolIndexSharedCacheStaleDirtyOnRootsChangeCanceled(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	work := t.TempDir()
	gotoWriteFile(t, filepath.Join(work, "src", "a.c"), "int alpha_keep(void) { return 1; }\n")
	workCanon, ok := resolveCanonicalAllowMissing(work)
	if !ok {
		workCanon = work
	}
	extra := filepath.Join(work, "extra")
	gotoWriteFile(t, filepath.Join(extra, "e.c"), "int extra_keep(void) { return 2; }\n")
	extraCanon, ok := resolveCanonicalAllowMissing(extra)
	if !ok {
		extraCanon = extra
	}
	rootsOld := []symbolRoot{{ID: "root-0", Alias: ".", Abs: work, Canon: workCanon}}
	rootsNew := []symbolRoot{
		{ID: "root-0", Alias: ".", Abs: work, Canon: workCanon},
		{ID: "root-1", Alias: "extra", Abs: extra, Canon: extraCanon},
	}

	// Populate the shared root-set cache for rootsNew (another context).
	idxNew := newSymbolIndex(work, workCanon, "new-ctx", rootsNew)
	ctxNew := &symbolQueryCtx{workAbs: work, workCanon: workCanon, roots: rootsNew, contextID: "new-ctx"}
	if err := idxNew.syncDiskLocked(ctxNew); err != nil {
		t.Fatalf("seed new roots sync: %v", err)
	}
	idxNew.flushCache()
	idxNew.closeFSWatches()
	pathNew, ok := idxNew.cacheFilePath()
	if !ok {
		t.Fatal("new roots cache path unavailable")
	}
	rootKeyWork := symbolIndexRootKey(workCanon)
	wantKey := rootKeyWork + "\x00src/a.c"

	// Build an old root-set context, then make one file dirty without flushing.
	idxOld := newSymbolIndex(work, workCanon, "old-ctx", rootsOld)
	ctxOld := &symbolQueryCtx{workAbs: work, workCanon: workCanon, roots: rootsOld, contextID: "old-ctx"}
	if err := idxOld.syncDiskLocked(ctxOld); err != nil {
		t.Fatalf("old roots cold sync: %v", err)
	}
	if err := idxOld.syncDiskLocked(ctxOld); err != nil {
		t.Fatalf("old roots warm sync: %v", err)
	}
	gotoWriteFile(t, filepath.Join(work, "src", "a.c"), "int alpha_keep(void) { return 1; }\nint alpha_dirty(void) { return 3; }\n")
	if err := idxOld.syncDiskLocked(ctxOld); err != nil {
		t.Fatalf("old roots dirty sync: %v", err)
	}
	idxOld.mu.Lock()
	if !idxOld.cacheDirty || len(idxOld.cacheDirtyKeys) == 0 {
		idxOld.mu.Unlock()
		t.Fatal("expected pending dirty keys before roots change")
	}
	idxOld.mu.Unlock()

	// Switch roots to rootsNew with a cancellation that fires as soon as the
	// root-set key has changed (during cache load, before the walk commits).
	cancel := make(chan struct{})
	ctxSwitch := &symbolQueryCtx{workAbs: work, workCanon: workCanon, roots: rootsNew, contextID: "old-ctx", cancel: cancel}
	keyNew := symbolIndexCacheKey(rootsNew)
	stopWatch := make(chan struct{})
	var watchWG sync.WaitGroup
	watchWG.Add(1)
	go func() {
		defer watchWG.Done()
		for {
			idxOld.mu.Lock()
			cur := idxOld.contextKey
			idxOld.mu.Unlock()
			if cur == keyNew {
				close(cancel)
				return
			}
			select {
			case <-stopWatch:
				return
			default:
			}
		}
	}()
	err := idxOld.syncDiskLocked(ctxSwitch)
	close(stopWatch)
	watchWG.Wait()
	if !errors.Is(err, errIndexCancelled) {
		t.Fatalf("roots-change sync = %v, want cancellation", err)
	}
	idxOld.mu.Lock()
	if idxOld.cacheDirty || len(idxOld.cacheDirtyKeys) != 0 {
		idxOld.mu.Unlock()
		t.Fatalf("canceled roots change leaked dirty state: dirty=%v keys=%d", idxOld.cacheDirty, len(idxOld.cacheDirtyKeys))
	}
	idxOld.mu.Unlock()
	idxOld.flushCache()
	idxOld.closeFSWatches()

	// The shared rootsNew cache must still contain the work-root row (the
	// stale dirty key from the old root set was never flushed as a delete).
	entries, loaded, removed := sqliteSymbolCacheLoad(pathNew, rootsNew)
	if !loaded || removed != 0 {
		t.Fatalf("shared cache reload loaded=%v removed=%d", loaded, removed)
	}
	if entries[wantKey] == nil {
		t.Fatalf("stale dirty flush deleted shared cache row %q", wantKey)
	}
}

func TestSymbolCacheConcurrentWritersReaders(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	dir := filepath.Join(cacheRoot, "trich", "symbols")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "symbol-cache.db")
	root := symbolRoot{ID: "root-0", Alias: ".", Abs: "/shared/repo", Canon: "/shared/repo"}
	rootKey := symbolIndexRootKey(root.Canon)
	const writers = 4
	const perWriter = 24
	start := make(chan struct{})
	errCh := make(chan error, writers*2)
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		files := map[string]*indexFile{}
		dirty := map[string]bool{}
		for i := 0; i < perWriter; i++ {
			rel := fmt.Sprintf("src/w%d_%02d.c", w, i)
			key := rootKey + "\x00" + rel
			f := &indexFile{
				RootKey: rootKey, RootPath: ".", Path: rel, RootRelPath: rel,
				Language: "c", ParserVersion: indexParserVersionForLanguage("c"),
				ContentHash: strings.Repeat(fmt.Sprintf("%x", w), 64),
				Size:        int64(100 + i), MtimeNs: int64(w*1000 + i),
				Symbols: []indexSymbol{{Name: fmt.Sprintf("fn_w%d_%d", w, i), Kind: "function", Role: "definition", Line: 1, Col: 1}},
			}
			files[key] = f
			dirty[key] = true
		}
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			<-start
			if err := sqliteSymbolCacheWrite(path, dirty, files); err != nil {
				errCh <- fmt.Errorf("writer %d: %w", w, err)
			}
		}(w)
	}
	var readStop sync.WaitGroup
	var stopped int32
	var readRemoved int64
	for r := 0; r < 2; r++ {
		readStop.Add(1)
		go func() {
			defer readStop.Done()
			for atomic.LoadInt32(&stopped) == 0 {
				_, _, removed := sqliteSymbolCacheLoad(path, []symbolRoot{root})
				if removed > 0 {
					atomic.AddInt64(&readRemoved, int64(removed))
				}
				time.Sleep(time.Millisecond)
			}
		}()
	}
	close(start)
	wg.Wait()
	atomic.StoreInt32(&stopped, 1)
	readStop.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if readRemoved != 0 {
		t.Fatalf("concurrent readers removed cache entries/files: %d", readRemoved)
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("concurrent cache file mode/lstat = %v err=%v", fi, err)
	}
	if _, err := os.Lstat(path + "-journal"); !os.IsNotExist(err) {
		t.Fatalf("sidecar journal left behind: %v", err)
	}
	schema, version, provider, entries, err := symbolCacheTestRead(path)
	if err != nil || schema != symbolIndexSchema || version != symbolCacheVersionText() ||
		provider != symbolIndexProviderVersion {
		t.Fatalf("concurrent cache meta invalid: schema=%q version=%q provider=%q err=%v", schema, version, provider, err)
	}
	if len(entries) != writers*perWriter {
		t.Fatalf("concurrent writers lost entries: got %d want %d", len(entries), writers*perWriter)
	}
	loaded, ok, removed := sqliteSymbolCacheLoad(path, []symbolRoot{root})
	if !ok || removed != 0 || len(loaded) != writers*perWriter {
		t.Fatalf("concurrent cache load ok=%v removed=%d n=%d", ok, removed, len(loaded))
	}
}

func TestSymbolCacheCrossProcessLockHelper(t *testing.T) {
	if os.Getenv("TRICH_SYMBOL_CACHE_LOCK_HELPER") != "1" {
		return
	}
	path := os.Getenv("TRICH_SYMBOL_CACHE_LOCK_PATH")
	ready := os.Getenv("TRICH_SYMBOL_CACHE_LOCK_READY")
	db, err := openSymbolCacheSQLite(path, true)
	if err != nil {
		t.Fatalf("helper open: %v", err)
	}
	_ = db.execSQL("PRAGMA synchronous=OFF")
	if err := db.execSQL("BEGIN EXCLUSIVE"); err != nil {
		db.close()
		t.Fatalf("helper lock: %v", err)
	}
	if err := os.WriteFile(ready, []byte("ready"), 0o600); err != nil {
		db.close()
		t.Fatal(err)
	}
	if release := os.Getenv("TRICH_SYMBOL_CACHE_LOCK_RELEASE"); release != "" {
		// Hold the exclusive lock until the parent has finished its bounded
		// busy wait and creates the release file, avoiding a fixed sleep race.
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Lstat(release); err == nil {
				break
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	} else {
		time.Sleep(1300 * time.Millisecond)
	}
	_ = db.execSQL("ROLLBACK")
	db.close()
}

func TestSymbolCacheBoundedBusyAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "symbol-cache.db")
	root := symbolRoot{ID: "root-0", Alias: ".", Abs: "/shared/repo", Canon: "/shared/repo"}
	rootKey := symbolIndexRootKey(root.Canon)
	rel := "src/busy.c"
	key := rootKey + "\x00" + rel
	f := &indexFile{
		RootKey: rootKey, RootPath: ".", Path: rel, RootRelPath: rel,
		Language: "c", ParserVersion: indexParserVersionForLanguage("c"),
		ContentHash: strings.Repeat("a", 64), Size: 42, MtimeNs: 7,
		Symbols: []indexSymbol{{Name: "busy_fn", Kind: "function", Role: "definition", Line: 1, Col: 1}},
	}
	if err := sqliteSymbolCacheWrite(path, map[string]bool{key: true}, map[string]*indexFile{key: f}); err != nil {
		t.Fatalf("seed write: %v", err)
	}
	ready := filepath.Join(dir, "ready")
	release := filepath.Join(dir, "release")
	cmd := exec.Command(os.Args[0], "-test.run=^TestSymbolCacheCrossProcessLockHelper$")
	cmd.Env = append(os.Environ(),
		"TRICH_SYMBOL_CACHE_LOCK_HELPER=1",
		"TRICH_SYMBOL_CACHE_LOCK_PATH="+path,
		"TRICH_SYMBOL_CACHE_LOCK_READY="+ready,
		"TRICH_SYMBOL_CACHE_LOCK_RELEASE="+release,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		if _, err := os.Lstat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
			t.Fatalf("lock helper did not become ready: %s", out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	start := time.Now()
	entries, loaded, removed := sqliteSymbolCacheLoad(path, []symbolRoot{root})
	elapsed := time.Since(start)
	if err := os.WriteFile(release, []byte("release"), 0o600); err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		t.Fatalf("release lock helper: %v", err)
	}
	if removed != 0 {
		t.Fatalf("busy load removed cache (removed=%d)", removed)
	}
	if loaded && len(entries) > 0 {
		t.Fatalf("busy load unexpectedly read locked cache: loaded=%v n=%d", loaded, len(entries))
	}
	if elapsed < 500*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("busy load wait unbounded/too short: %v", elapsed)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("busy load removed cache file: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("lock helper failed: %v output=%s", err, out.String())
	}
	entries, loaded, removed = sqliteSymbolCacheLoad(path, []symbolRoot{root})
	if !loaded || removed != 0 || len(entries) != 1 || entries[key] == nil {
		t.Fatalf("post-busy load ok=%v removed=%d n=%d", loaded, removed, len(entries))
	}
}

func TestSymbolIndexSharedCacheDisabledReadOnlyAndSchemaMismatch(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	work, gvmLibs := symbolShareFixture(t)
	newSvc := func(ctxID, role string) (*contextService, *revealCaptureIO) {
		svc, ioc := symbolTestService(t, work, role, []string{gvmLibs}, nil)
		svc.contextID = ctxID
		return svc, ioc
	}
	svc, ioc := newSvc("shared-seed", "edit")
	if r := symbolShareQueryFoo(t, svc, ioc); r["status"] != "ok" {
		t.Fatalf("seed query = %v", r)
	}
	svc.flushSymbolIndex()
	cpath, ok := svc.currentSymbolIndex().cacheFilePath()
	if !ok {
		t.Fatal("cache path unavailable")
	}
	before, err := os.ReadFile(cpath)
	if err != nil {
		t.Fatal(err)
	}
	beforeFi, err := os.Lstat(cpath)
	if err != nil {
		t.Fatal(err)
	}

	// Read-only capability denial must not create/read/modify the shared cache.
	ro, roioc := newSvc("read-only-ctx", "read-only")
	r := gotoSend(t, ro, roioc, map[string]any{
		"id": "ro-def", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only definition = %v", r)
	}
	after, err := os.ReadFile(cpath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("read-only context modified shared cache: err=%v", err)
	}

	// Cache disabled context still builds in memory, never reads or rewrites
	// the existing shared cache, and exposes no paths/secrets.
	off, offioc := newSvc("disabled-ctx", "command")
	const optionSecret = "SHARED_CACHE_OPTION_SECRET"
	off.profileConfig.Options = map[string]any{
		"symbols.cache.enabled": false,
		"auth.secret":           optionSecret,
	}
	r = symbolShareQueryFoo(t, off, offioc)
	if r["status"] != "ok" || findCandidate(candidateList(t, r), "../gvm-libs/src/foo.c", "definition") == nil {
		t.Fatalf("disabled cache query = %v", r)
	}
	if st := off.currentSymbolIndex().statsSnapshot(); st["cache_warm"] == true || st["cache_enabled"] != false {
		t.Fatalf("disabled cache reused persistent cache: %v", st)
	}
	off.flushSymbolIndex()
	after, err = os.ReadFile(cpath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("disabled cache context modified existing shared cache: err=%v", err)
	}
	if fi, err := os.Lstat(cpath); err != nil || !os.SameFile(beforeFi, fi) {
		t.Fatalf("disabled cache context replaced shared cache inode: fi=%v err=%v", fi, err)
	}
	status := gotoSend(t, off, offioc, map[string]any{"id": "off-status", "op": "lifecycle", "action": "status"})
	if strings.Contains(fmtSprint(status), cacheRoot) || strings.Contains(fmtSprint(status), optionSecret) {
		t.Fatalf("disabled lifecycle status leaked path/secret: %v", status)
	}

	// Schema mismatch on the shared cache discards/rebuilds cold; provider
	// mismatch does the same, and both remain warm for a following context.
	db, err := openSymbolCacheSQLite(cpath, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.execSQL("UPDATE meta SET value='old-schema' WHERE key='schema'"); err != nil {
		db.close()
		t.Fatal(err)
	}
	db.close()
	svc2, ioc2 := newSvc("schema-ctx", "edit")
	if r := symbolShareQueryFoo(t, svc2, ioc2); r["status"] != "ok" {
		t.Fatalf("schema mismatch query = %v", r)
	}
	if st := svc2.currentSymbolIndex().statsSnapshot(); st["cache_warm"] == true || st["cache_removed"].(int) < 1 {
		t.Fatalf("schema mismatch status = %v", st)
	}
	if _, _, _, entries, err := symbolCacheTestRead(cpath); err != nil || len(entries) == 0 {
		t.Fatalf("schema mismatch rebuild invalid: entries=%d err=%v", len(entries), err)
	}
	db, err = openSymbolCacheSQLite(cpath, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.execSQL("UPDATE meta SET value='old-provider' WHERE key='provider_version'"); err != nil {
		db.close()
		t.Fatal(err)
	}
	db.close()
	svc3, ioc3 := newSvc("provider-ctx", "edit")
	if r := symbolShareQueryFoo(t, svc3, ioc3); r["status"] != "ok" {
		t.Fatalf("provider mismatch query = %v", r)
	}
	if st := svc3.currentSymbolIndex().statsSnapshot(); st["cache_warm"] == true || st["cache_removed"].(int) < 1 {
		t.Fatalf("provider mismatch status = %v", st)
	}
	svc4, ioc4 := newSvc("shared-after-repair", "edit")
	if r := symbolShareQueryFoo(t, svc4, ioc4); r["status"] != "ok" {
		t.Fatalf("post-repair shared query = %v", r)
	}
	if st := svc4.currentSymbolIndex().statsSnapshot(); st["cache_warm"] != true {
		t.Fatalf("repaired shared cache not warm for new context: %v", st)
	}
}
