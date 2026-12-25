package logic

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func mustEnsureProfileStore(t *testing.T, dir, profile string) *ProfileStore {
	t.Helper()
	store, err := EnsureProfileStore(dir, profile)
	if err != nil {
		t.Fatalf("EnsureProfileStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestProfileStoreLifecycle(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "profile", "Main")
	store := mustEnsureProfileStore(t, dir, "Main")
	if store.Name() != "Main" || store.Scope() != "profile" {
		t.Fatalf("unexpected identity: %q %q", store.Name(), store.Scope())
	}
	storePath := filepath.Join(dir, ProfileStoreProfileFilename)
	if store.Path() != storePath {
		t.Fatalf("path = %q, want %q", store.Path(), storePath)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("profile dir mode = %v err=%v", dirInfo, err)
	}
	fileInfo, err := os.Stat(storePath)
	if err != nil || fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("profile store mode = %v err=%v", fileInfo, err)
	}
	if _, ok, err := store.GetOpt("missing"); err != nil || ok {
		t.Fatalf("missing opt = ok:%v err:%v", ok, err)
	}
	if err := store.SetOpt("core.fontSize", 18); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("nested", map[string]any{"z": 1, "a": []any{true, nil}}); err != nil {
		t.Fatal(err)
	}
	v, ok, err := store.GetOpt("core.fontSize")
	if err != nil || !ok || v != float64(18) {
		t.Fatalf("get opt = %v ok=%v err=%v", v, ok, err)
	}
	v, ok, err = store.GetOpt("nested")
	if err != nil || !ok || !reflect.DeepEqual(v, map[string]any{"a": []any{true, nil}, "z": float64(1)}) {
		t.Fatalf("get nested = %#v ok=%v err=%v", v, ok, err)
	}
	list, err := store.ListOpt()
	if err != nil || len(list) != 2 {
		t.Fatalf("list opt = %#v err=%v", list, err)
	}
	deleted, err := store.DeleteOpt("nested")
	if err != nil || !deleted {
		t.Fatalf("delete opt = %v err=%v", deleted, err)
	}
	deleted, err = store.DeleteOpt("nested")
	if err != nil || deleted {
		t.Fatalf("delete absent = %v err=%v", deleted, err)
	}
	if err := store.SetState("s", "v"); err != nil {
		t.Fatal(err)
	}
	if sv, ok, err := store.GetState("s"); err != nil || !ok || sv != "v" {
		t.Fatalf("get state = %v ok=%v err=%v", sv, ok, err)
	}
	if _, err := store.DeleteState("s"); err != nil {
		t.Fatal(err)
	}
	if w, err := store.GetWindow(); err != nil || w != nil {
		t.Fatalf("fresh window = %v err=%v", w, err)
	}
	wantWindow := &StoreWindow{Width: 640, Height: 480, Maximized: true, Fullscreen: false,
		Bounds: &StoreWindowBounds{X: -1, Y: 2, Width: 640, Height: 480}}
	gotWindow, err := store.SetWindow(wantWindow)
	if err != nil || !reflect.DeepEqual(gotWindow, wantWindow) {
		t.Fatalf("set window = %#v err=%v", gotWindow, err)
	}
	gotWindow, err = store.GetWindow()
	if err != nil || !reflect.DeepEqual(gotWindow, wantWindow) {
		t.Fatalf("get window = %#v err=%v", gotWindow, err)
	}
	if cleared, err := store.ClearWindow(); err != nil || !cleared {
		t.Fatalf("clear window = %v err=%v", cleared, err)
	}
	if cleared, err := store.ClearWindow(); err != nil || cleared {
		t.Fatalf("clear window again = %v err=%v", cleared, err)
	}
	if v, ok, err := store.GetMeta("schema_version"); err != nil || !ok || v != "1" {
		t.Fatalf("meta schema_version = %q ok=%v err=%v", v, ok, err)
	}
	if v, ok, err := store.GetMeta("profile_name"); err != nil || !ok || v != "Main" {
		t.Fatalf("meta profile_name = %q ok=%v err=%v", v, ok, err)
	}
	if err := store.SetMeta("custom", "raw"); err != nil {
		t.Fatal(err)
	}
	count, err := store.SetMany(StoreManyChanges{
		Opt:   []StoreChange{{Key: "batch.a", Value: 1}, {Key: "batch.b", Value: map[string]any{"z": 2}}},
		State: []StoreChange{{Key: "batch.state", Value: map[string]any{"ok": true}}},
	})
	if err != nil || count != 3 {
		t.Fatalf("setMany count=%d err=%v", count, err)
	}
	if count, err := store.SetMany(StoreManyChanges{}); err != nil || count != 0 {
		t.Fatalf("empty setMany count=%d err=%v", count, err)
	}
	// Prevalidation refuses the whole batch without changing the store.
	if _, err := store.SetMany(StoreManyChanges{
		Opt: []StoreChange{{Key: "batch.c", Value: 3}, {Key: "bad\x00key", Value: 4}},
	}); err == nil {
		t.Fatal("invalid batch accepted")
	}
	if _, ok, err := store.GetOpt("batch.c"); err != nil || ok {
		t.Fatalf("invalid batch partially wrote: ok=%v err=%v", ok, err)
	}
	store.Close()
	store.Close()
	if _, _, err := store.GetOpt("batch.a"); err == nil {
		t.Fatal("closed store still readable")
	}
	reopened := mustEnsureProfileStore(t, dir, "Main")
	if v, ok, err := reopened.GetOpt("batch.a"); err != nil || !ok || v != float64(1) {
		t.Fatalf("reopen batch.a = %v ok=%v err=%v", v, ok, err)
	}
	if v, ok, err := reopened.GetOpt("core.fontSize"); err != nil || !ok || v != float64(18) {
		t.Fatalf("reopen fontSize = %v ok=%v err=%v", v, ok, err)
	}
	if _, err := EnsureProfileStore(dir, "Work"); err == nil {
		t.Fatal("store belonging to Main opened as Work")
	}
	// No temp or lock files left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, StoreLockSuffix) {
			t.Fatalf("leftover temp/lock file: %s", name)
		}
	}
}

func TestGlobalStoreLifecycle(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "trich")
	path := filepath.Join(dir, ProfileStoreGlobalFilename)
	if doc, err := ReadGlobalStore(path); err != nil || doc != nil {
		t.Fatalf("absent global = %v err=%v", doc, err)
	}
	store, err := EnsureGlobalStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if store.Scope() != "global" {
		t.Fatalf("scope = %q", store.Scope())
	}
	if err := store.SetOpt("core.fontSize", 18); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("core.theme.mode", "light"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := store.GetOpt("core.fontSize"); err != nil || !ok || v != float64(18) {
		t.Fatalf("global get = %v ok=%v err=%v", v, ok, err)
	}
	store.Close()
	doc, err := ReadGlobalStore(path)
	if err != nil || doc == nil || doc.Scope != "global" || doc.Meta["scope"] != "global" {
		t.Fatalf("read global doc = %#v err=%v", doc, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("global mode = %v err=%v", info, err)
	}
	if _, err := ReadProfileStore(dir, ""); err == nil {
		t.Fatal("invalid profile name accepted")
	}
}

func TestProfileStoreSafetyAndBounds(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "Main")
	store := mustEnsureProfileStore(t, dir, "Main")
	if err := store.SetOpt("keep", "original"); err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(dir, ProfileStoreProfileFilename)
	before, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	beforeSum := sha256.Sum256(before)
	// Bounds failures leave the file byte-identical.
	if err := store.SetOpt("big", strings.Repeat("x", ProfileStoreMaxString+1)); err == nil {
		t.Fatal("oversized string accepted")
	}
	if err := store.SetOpt(strings.Repeat("k", ProfileStoreMaxKey+1), 1); err == nil {
		t.Fatal("oversized key accepted")
	}
	deep := any("leaf")
	for i := 0; i < ProfileStoreMaxDepth+2; i++ {
		deep = []any{deep}
	}
	if err := store.SetOpt("deep", deep); err == nil {
		t.Fatal("oversized depth accepted")
	}
	after, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) != beforeSum {
		t.Fatal("failed write modified store")
	}
	// Corrupt JSON / wrong schema / unknown field / wrong profile.
	if err := os.WriteFile(storePath, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(dir, "Main"); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("corrupt err = %v", err)
	}
	if err := os.WriteFile(storePath, []byte(`{"schema":"trich-profile-store/v1","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":null,"extra":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(dir, "Main"); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("unknown field err = %v", err)
	}
	if err := os.WriteFile(storePath, []byte(`{"schema":"trich-profile-store/v1","scope":"profile","profile":"Other","meta":{"schema_version":"1","profile_name":"Other"},"opt":{},"state":{},"window":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(dir, "Main"); err == nil {
		t.Fatal("wrong profile accepted")
	}
	if err := os.WriteFile(storePath, []byte(`{"schema":"trich-profile-store/v1","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":{"width":-1,"height":10,"maximized":false,"fullscreen":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(dir, "Main"); err == nil {
		t.Fatal("invalid window accepted")
	}
	if err := os.WriteFile(storePath, []byte(`{"schema":"trich-profile-store/v1","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":{"width":640,"height":480,"maximized":false,"fullscreen":false,"bounds":null}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(dir, "Main"); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("null window bounds err = %v", err)
	}
	if err := os.WriteFile(storePath, []byte(`{"schema":"trich-profile-store/v2","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(dir, "Main"); err == nil {
		t.Fatal("unsupported schema accepted")
	}
	// Restore valid store, then permission/symlink checks.
	if err := os.WriteFile(storePath, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(storePath, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(dir, "Main"); err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("writable err = %v", err)
	}
	if err := os.Chmod(storePath, 0o600); err != nil {
		t.Fatal(err)
	}
	if doc, err := ReadProfileStore(dir, "Main"); err != nil || doc == nil {
		t.Fatalf("restored read = %v err=%v", doc, err)
	}
	// Too large store.
	bigPathDir := filepath.Join(base, "Big")
	if err := os.MkdirAll(bigPathDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bigPath := filepath.Join(bigPathDir, ProfileStoreProfileFilename)
	if err := os.WriteFile(bigPath, []byte(strings.Repeat(" ", ProfileStoreMaxBytes+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(bigPathDir, "Big"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("large store err = %v", err)
	}
	// Symlink store file and directory.
	realDir := filepath.Join(base, "Real")
	mustEnsureProfileStore(t, realDir, "Main")
	linkDir := filepath.Join(base, "Link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureProfileStore(linkDir, "Main"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink dir err = %v", err)
	}
	symFileDir := filepath.Join(base, "SymFile")
	if err := os.MkdirAll(symFileDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(realDir, ProfileStoreProfileFilename), filepath.Join(symFileDir, ProfileStoreProfileFilename)); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(symFileDir, "Main"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink file err = %v", err)
	}
	// Legacy database is refused until explicit migration.
	legacyDir := filepath.Join(base, "Legacy")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, LegacyProfileDBFilename), []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfileStore(legacyDir, "Main"); err == nil || !strings.Contains(err.Error(), "migration") {
		t.Fatalf("legacy read err = %v", err)
	}
	if _, err := EnsureProfileStore(legacyDir, "Main"); err == nil || !strings.Contains(err.Error(), "migration") {
		t.Fatalf("legacy ensure err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacyDir, ProfileStoreProfileFilename)); !os.IsNotExist(err) {
		t.Fatalf("legacy ensure created profile.json: %v", err)
	}
	// Global strict permissions.
	globalDir := filepath.Join(base, "Global")
	if err := os.MkdirAll(globalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	globalPath := filepath.Join(globalDir, ProfileStoreGlobalFilename)
	if _, err := EnsureGlobalStore(globalPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(globalPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadGlobalStore(globalPath); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("global loose mode err = %v", err)
	}
	if err := os.Chmod(globalPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadGlobalStore(globalPath); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("global loose dir err = %v", err)
	}
	if err := os.Chmod(globalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if doc, err := ReadGlobalStore(globalPath); err != nil || doc == nil {
		t.Fatalf("global restored dir read = %v err=%v", doc, err)
	}
}

func writeGlobalFixture(t *testing.T, dir, secret string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ProfileStoreGlobalFilename)
	data := []byte(`{"schema":"trich-profile-store/v1","scope":"global","meta":{"schema_version":"1","scope":"global"},"opt":{"test.secret":"` + secret + `"}}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGlobalStoreDirectorySafety(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	// Missing directory is an absent store and never created by reads.
	missingPath := filepath.Join(base, "missing", "trich", ProfileStoreGlobalFilename)
	if doc, err := ReadGlobalStore(missingPath); err != nil || doc != nil {
		t.Fatalf("missing global dir = %v err=%v", doc, err)
	}
	if _, err := os.Lstat(filepath.Dir(missingPath)); !os.IsNotExist(err) {
		t.Fatalf("missing global read created dir: %v", err)
	}
	// Present 0700 directory without a store file is also absent.
	emptyValidDir := filepath.Join(base, "empty-0700")
	if err := os.MkdirAll(emptyValidDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if doc, err := ReadGlobalStore(filepath.Join(emptyValidDir, ProfileStoreGlobalFilename)); err != nil || doc != nil {
		t.Fatalf("empty valid global dir = %v err=%v", doc, err)
	}

	const secret = "GLOBAL_SECRET_SENTINEL_094"
	dir := filepath.Join(base, "valid-global")
	path := writeGlobalFixture(t, dir, secret)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeHash := sha256.Sum256(before)
	if doc, err := ReadGlobalStore(path); err != nil || doc == nil || doc.Meta["scope"] != "global" {
		t.Fatalf("valid global read = %#v err=%v", doc, err)
	}
	assertRefused := func(label string, wantMode os.FileMode, wantErr string) {
		t.Helper()
		doc, rerr := ReadGlobalStore(path)
		if rerr == nil || doc != nil || !strings.Contains(rerr.Error(), wantErr) {
			t.Fatalf("%s global dir = %#v err=%v", label, doc, rerr)
		}
		if strings.Contains(rerr.Error(), base) || strings.Contains(rerr.Error(), secret) {
			t.Fatalf("%s error leaked path/value: %v", label, rerr)
		}
		after, aerr := os.ReadFile(path)
		if aerr != nil || sha256.Sum256(after) != beforeHash {
			t.Fatalf("%s modified global file: err=%v data=%q", label, aerr, after)
		}
		fi, ferr := os.Lstat(path)
		if ferr != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s global file mode = %v err=%v", label, fi, ferr)
		}
		dfi, derr := os.Lstat(dir)
		if derr != nil || dfi.Mode().Perm() != wantMode {
			t.Fatalf("%s dir mode = %v want %v err=%v", label, dfi, wantMode, derr)
		}
		entries, eerr := os.ReadDir(dir)
		if eerr != nil || len(entries) != 1 || entries[0].Name() != ProfileStoreGlobalFilename {
			t.Fatalf("%s dir entries changed: %v err=%v", label, entries, eerr)
		}
	}

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	assertRefused("0755", 0o755, "unsafe")
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	assertRefused("0777", 0o777, "unsafe")
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if doc, err := ReadGlobalStore(path); err != nil || doc == nil {
		t.Fatalf("restored valid global read = %v err=%v", doc, err)
	}

	// Symlinked global directory with a valid 0600 file in the target is refused.
	linkTarget := filepath.Join(base, "symlink-target")
	targetPath := writeGlobalFixture(t, linkTarget, secret)
	targetBefore, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	targetHash := sha256.Sum256(targetBefore)
	linkDir := filepath.Join(base, "symlink-global")
	if err := os.Symlink(linkTarget, linkDir); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(linkDir, ProfileStoreGlobalFilename)
	linkDoc, linkErr := ReadGlobalStore(linkPath)
	if linkErr == nil || linkDoc != nil || !strings.Contains(linkErr.Error(), "symlink") {
		t.Fatalf("symlink global dir = %#v err=%v", linkDoc, linkErr)
	}
	if strings.Contains(linkErr.Error(), base) || strings.Contains(linkErr.Error(), secret) {
		t.Fatalf("symlink global error leaked path/value: %v", linkErr)
	}
	targetAfter, err := os.ReadFile(targetPath)
	if err != nil || sha256.Sum256(targetAfter) != targetHash {
		t.Fatalf("symlink target modified: err=%v data=%q", err, targetAfter)
	}
	if fi, err := os.Lstat(targetPath); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("symlink target mode = %v err=%v", fi, err)
	}
	if fi, err := os.Lstat(linkDir); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("global dir symlink changed: %v err=%v", fi, err)
	}
	if entries, err := os.ReadDir(linkTarget); err != nil || len(entries) != 1 || entries[0].Name() != ProfileStoreGlobalFilename {
		t.Fatalf("symlink target entries changed: %v err=%v", entries, err)
	}

	// A non-directory parent is refused generically.
	notDir := filepath.Join(base, "global-parent-file")
	if err := os.WriteFile(notDir, []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	if doc, err := ReadGlobalStore(filepath.Join(notDir, ProfileStoreGlobalFilename)); err == nil || doc != nil || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("non-dir global parent = %v err=%v", doc, err)
	}

	// An existing unsafe directory is refused even with no store file.
	emptyUnsafeDir := filepath.Join(base, "empty-0755")
	if err := os.MkdirAll(emptyUnsafeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(emptyUnsafeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if doc, err := ReadGlobalStore(filepath.Join(emptyUnsafeDir, ProfileStoreGlobalFilename)); err == nil || doc != nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("empty unsafe global dir = %v err=%v", doc, err)
	}
	if fi, err := os.Lstat(emptyUnsafeDir); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("empty unsafe dir mode changed: %v err=%v", fi, err)
	}
	if err := os.Chmod(emptyUnsafeDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Legacy global.db is detected only after the directory passes validation.
	legacyDir := filepath.Join(base, "legacy-global")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(legacyDir, LegacyGlobalDBFilename)
	if err := os.WriteFile(legacyPath, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacyJSON := filepath.Join(legacyDir, ProfileStoreGlobalFilename)
	if _, err := ReadGlobalStore(legacyJSON); err == nil || !strings.Contains(err.Error(), "migration") {
		t.Fatalf("legacy global read err = %v", err)
	}
	if _, err := os.Stat(legacyJSON); !os.IsNotExist(err) {
		t.Fatalf("legacy global read created global.json: %v", err)
	}
	if err := os.Chmod(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if doc, err := ReadGlobalStore(legacyJSON); err == nil || doc != nil || !strings.Contains(err.Error(), "unsafe") || strings.Contains(err.Error(), "migration") {
		t.Fatalf("unsafe legacy global dir = %v err=%v", doc, err)
	}
	if _, err := os.Stat(legacyJSON); !os.IsNotExist(err) {
		t.Fatalf("unsafe legacy global read created global.json: %v", err)
	}
	if fi, err := os.Lstat(legacyDir); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("unsafe legacy dir mode changed: %v err=%v", fi, err)
	}
	if err := os.Chmod(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestProfileStoreStaleLockAndConcurrency(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "Main")
	store := mustEnsureProfileStore(t, dir, "Main")
	storePath := filepath.Join(dir, ProfileStoreProfileFilename)
	lockPath := storePath + StoreLockSuffix
	// A lock owned by a dead pid is broken safely.
	deadPID := 2147483647
	if err := os.WriteFile(lockPath, []byte("2147483647\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("after-stale-lock", 1); err != nil {
		t.Fatalf("stale lock not broken: %v (pid %d)", err, deadPID)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("lock left after write: %v", err)
	}
	// A symlink lock is refused, never followed.
	target := filepath.Join(base, "lock-target")
	if err := os.WriteFile(target, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, lockPath); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("symlink-lock", 1); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink lock err = %v", err)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "untouched" {
		t.Fatalf("symlink lock target modified: %q", data)
	}
	_ = os.Remove(lockPath)
	// Concurrent independent handles (separate locks) must not lose updates.
	store.Close()
	const workers = 6
	const perWorker = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			handle, err := EnsureProfileStore(dir, "Main")
			if err != nil {
				errs <- err
				return
			}
			defer handle.Close()
			for i := 0; i < perWorker; i++ {
				if err := handle.SetOpt("k"+string(rune('a'+worker))+"_"+string(rune('0'+i)), i); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent writer error: %v", err)
	}
	reopened := mustEnsureProfileStore(t, dir, "Main")
	opts, err := reopened.ListOpt()
	if err != nil {
		t.Fatal(err)
	}
	for w := 0; w < workers; w++ {
		for i := 0; i < perWorker; i++ {
			key := "k" + string(rune('a'+w)) + "_" + string(rune('0'+i))
			v, ok := opts[key]
			if !ok || v != float64(i) {
				t.Fatalf("missing/wrong concurrent key %s: %#v ok=%v", key, v, ok)
			}
		}
	}
	if len(opts) != workers*perWorker+1 {
		t.Fatalf("unexpected opt count %d: %#v", len(opts), opts)
	}
}

func TestProfileStoreWindowAssistState(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "Main")
	store := mustEnsureProfileStore(t, dir, "Main")
	storePath := filepath.Join(dir, ProfileStoreProfileFilename)

	// Old window state without assist keys remains valid and defaults hidden/auto.
	oldDoc := `{"schema":"trich-profile-store/v1","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":{"width":640,"height":480,"maximized":false,"fullscreen":false}}`
	if err := os.WriteFile(storePath, []byte(oldDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	oldWin, err := store.GetWindow()
	if err != nil || oldWin == nil || oldWin.Width != 640 || oldWin.Height != 480 || oldWin.Assist || oldWin.AssistWidth != 0 {
		t.Fatalf("old window defaults = %#v err=%v", oldWin, err)
	}

	// Assist true + width round-trips and persists additively in profile.json.
	want := &StoreWindow{Width: 800, Height: 400, Maximized: false, Fullscreen: false, Assist: true, AssistWidth: 26}
	got, err := store.SetWindow(want)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("set assist window = %#v err=%v", got, err)
	}
	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	var rawDoc map[string]any
	if err := json.Unmarshal(raw, &rawDoc); err != nil {
		t.Fatal(err)
	}
	rawWin, _ := rawDoc["window"].(map[string]any)
	if rawWin["assist"] != true || rawWin["assist_width"] != float64(26) {
		t.Fatalf("raw assist window = %#v", rawWin)
	}
	got, err = store.GetWindow()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("get assist window = %#v err=%v", got, err)
	}
	store.Close()
	reopened := mustEnsureProfileStore(t, dir, "Main")
	got, err = reopened.GetWindow()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("reopen assist window = %#v err=%v", got, err)
	}

	// Disabled with a retained width keeps both keys explicit.
	disabled := &StoreWindow{Width: 800, Height: 400, Assist: false, AssistWidth: 26}
	if _, err := reopened.SetWindow(disabled); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(storePath)
	rawDoc = nil
	if err := json.Unmarshal(raw, &rawDoc); err != nil {
		t.Fatal(err)
	}
	rawWin, _ = rawDoc["window"].(map[string]any)
	if rawWin["assist"] != false || rawWin["assist_width"] != float64(26) {
		t.Fatalf("raw disabled assist window = %#v", rawWin)
	}

	// Default false/auto omits assist keys for old-reader/exact-output compatibility.
	if _, err := reopened.SetWindow(&StoreWindow{Width: 800, Height: 400}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(storePath)
	rawDoc = nil
	if err := json.Unmarshal(raw, &rawDoc); err != nil {
		t.Fatal(err)
	}
	rawWin, _ = rawDoc["window"].(map[string]any)
	if _, ok := rawWin["assist"]; ok {
		t.Fatalf("default window serialized assist: %#v", rawWin)
	}
	if _, ok := rawWin["assist_width"]; ok {
		t.Fatalf("default window serialized assist_width: %#v", rawWin)
	}

	// Out-of-range widths are rejected before write and leave the store intact.
	before, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	beforeSum := sha256.Sum256(before)
	for _, width := range []int64{-1, ProfileStoreMaxAssistWidth + 1} {
		if _, err := reopened.SetWindow(&StoreWindow{Width: 800, Height: 400, Assist: true, AssistWidth: width}); err == nil {
			t.Fatalf("invalid assist width %d accepted", width)
		}
	}
	after, _ := os.ReadFile(storePath)
	if sha256.Sum256(after) != beforeSum {
		t.Fatal("invalid assist width modified store")
	}
	reopened.Close()

	// Malformed/out-of-range assist fields in stored JSON corrupt the window.
	for name, win := range map[string]string{
		"assist string":       `{"width":800,"height":400,"maximized":false,"fullscreen":false,"assist":"yes"}`,
		"assist null":         `{"width":800,"height":400,"maximized":false,"fullscreen":false,"assist":null}`,
		"assist width string": `{"width":800,"height":400,"maximized":false,"fullscreen":false,"assist_width":"26"}`,
		"assist width float":  `{"width":800,"height":400,"maximized":false,"fullscreen":false,"assist_width":1.5}`,
		"assist width neg":    `{"width":800,"height":400,"maximized":false,"fullscreen":false,"assist_width":-1}`,
		"assist width huge":   `{"width":800,"height":400,"maximized":false,"fullscreen":false,"assist_width":1001}`,
		"assist width null":   `{"width":800,"height":400,"maximized":false,"fullscreen":false,"assist_width":null}`,
	} {
		dir2 := filepath.Join(base, "Bad"+strings.Title(strings.ReplaceAll(name, " ", "")))
		sub := mustEnsureProfileStore(t, dir2, "Main")
		badPath := filepath.Join(dir2, ProfileStoreProfileFilename)
		sub.Close()
		doc := `{"schema":"trich-profile-store/v1","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":` + win + `}`
		if err := os.WriteFile(badPath, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if doc2, err := ReadProfileStore(dir2, "Main"); err == nil || doc2 != nil {
			t.Fatalf("%s accepted: %#v err=%v", name, doc2, err)
		}
	}
}

func TestProfileStoreCrossLanguage(t *testing.T) {
	t.Parallel()
	dir := os.Getenv("TRICH_GO_STORE_CHECK_DIR")
	profile := os.Getenv("TRICH_GO_STORE_CHECK_PROFILE")
	if dir == "" || profile == "" {
		t.Skip("TRICH_GO_STORE_CHECK_DIR/PROFILE not set")
	}
	store, err := EnsureProfileStore(dir, profile)
	if err != nil {
		t.Fatalf("open node-written store: %v", err)
	}
	defer store.Close()
	v, ok, err := store.GetOpt("node.seeded")
	if err != nil || !ok || v != "hello" {
		t.Fatalf("node.seeded = %#v ok=%v err=%v", v, ok, err)
	}
	if v, ok, err := store.GetMeta("profile_name"); err != nil || !ok || v != profile {
		t.Fatalf("profile_name = %q ok=%v err=%v", v, ok, err)
	}
	if w, err := store.GetWindow(); err != nil || w == nil || w.Width != 1024 || w.Height != 768 || !w.Maximized {
		t.Fatalf("node window = %#v err=%v", w, err)
	}
	if err := store.SetOpt("go.wrote", map[string]any{"ok": true, "items": []any{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOpt("go.number", 42); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState("go.state", map[string]any{"from": "go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetWindow(&StoreWindow{Width: 1280, Height: 800, Maximized: false, Fullscreen: true,
		Bounds: &StoreWindowBounds{X: 10, Y: -20, Width: 1280, Height: 800}}); err != nil {
		t.Fatal(err)
	}
	doc, err := ReadProfileStore(dir, profile)
	if err != nil || doc == nil || doc.Scope != "profile" {
		t.Fatalf("ReadProfileStore = %#v err=%v", doc, err)
	}
	raw, err := json.Marshal(doc.Opt["go.wrote"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "ok") {
		t.Fatalf("doc go.wrote = %s", raw)
	}
}

func setupBenchStore(b *testing.B) (string, string) {
	b.Helper()
	base := b.TempDir()
	dir := filepath.Join(base, "Main")
	store, err := EnsureProfileStore(dir, "Main")
	if err != nil {
		b.Fatal(err)
	}
	changes := StoreManyChanges{}
	for i := 0; i < 200; i++ {
		key := "perf.opt" + string(rune('0'+(i/100))) + string(rune('0'+((i/10)%10))) + string(rune('0'+(i%10)))
		changes.Opt = append(changes.Opt, StoreChange{Key: key, Value: map[string]any{"i": i, "s": "value"}})
	}
	changes.State = append(changes.State, StoreChange{Key: "trich-profile-config/v1", Value: map[string]any{
		"commands": []any{map[string]any{"name": "go dot", "kind": "go", "resolved_path": "/tmp"}},
		"bindings": []any{}, "places": []any{}, "roots": []any{"/tmp"},
	}})
	if _, err := store.SetMany(changes); err != nil {
		b.Fatal(err)
	}
	if _, err := store.SetWindow(&StoreWindow{Width: 1280, Height: 800}); err != nil {
		b.Fatal(err)
	}
	if err := store.Close(); err != nil {
		b.Fatal(err)
	}
	return dir, filepath.Join(dir, ProfileStoreProfileFilename)
}

func BenchmarkProfileStoreRead200(b *testing.B) {
	dir, _ := setupBenchStore(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := ReadProfileStore(dir, "Main")
		if err != nil || doc == nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProfileStoreAtomicWrite(b *testing.B) {
	dir, _ := setupBenchStore(b)
	store, err := EnsureProfileStore(dir, "Main")
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := store.SetOpt("perf.write", i); err != nil {
			b.Fatal(err)
		}
	}
}
