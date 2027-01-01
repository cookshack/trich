//go:build cgo

package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newCatalogTestService(t *testing.T) *contextService {
	t.Helper()
	dir := t.TempDir()
	return &contextService{
		runtimeDir:          dir,
		sessionCatalog:      map[string]*codeSessionCatalogEntry{},
		sessionCatalogDirty: map[string]bool{},
	}
}

func catalogTestEntry(sid, title string) *codeSessionCatalogEntry {
	return &codeSessionCatalogEntry{
		SessionID: sid, Title: title, Lane: "main", LaneKind: "main",
		Work: "/home/matt/src/trich", Status: "idle",
		CreatedAt: 100, UpdatedAt: 200,
	}
}

func loadCatalogTestEntries(t *testing.T, path string) map[string]*codeSessionCatalogEntry {
	t.Helper()
	entries, err := sessionCatalogTestRead(path)
	if err != nil {
		t.Fatalf("catalog read %s: %v", path, err)
	}
	return entries
}

func flushCatalogForTest(t *testing.T, svc *contextService) error {
	t.Helper()
	return svc.flushSessionCatalog()
}

func mustFlushCatalogForTest(t *testing.T, svc *contextService) {
	t.Helper()
	if err := svc.flushSessionCatalog(); err != nil {
		t.Fatalf("catalog flush: %v", err)
	}
}

func TestSessionCatalogWriterReusesHandleAcrossSaves(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	path := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_one", "One"))
	mustFlushCatalogForTest(t, svc)
	w := svc.sessionCatalogWriter
	if w == nil || w.db == nil || w.upsert == nil || w.del == nil || !w.initialized || w.path != path {
		t.Fatalf("writer not initialized/open: %+v", w)
	}
	db, upsert, del := w.db, w.upsert, w.del
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("catalog mode: fi=%v err=%v", fi, err)
	}

	// Repeated upserts keep the same DB and prepared statements open.
	for i := 0; i < 20; i++ {
		svc.catalogPut(catalogTestEntry("ses_loop", strings.Repeat("x", i+1)))
		mustFlushCatalogForTest(t, svc)
		if svc.sessionCatalogWriter != w || w.db != db || w.upsert != upsert || w.del != del {
			t.Fatalf("save %d reopened writer/db/statements", i)
		}
	}
	if len(svc.sessionCatalogDirty) != 0 {
		t.Fatalf("dirty left after saves: %v", svc.sessionCatalogDirty)
	}
	entries := loadCatalogTestEntries(t, path)
	if len(entries) != 2 || entries["ses_one"] == nil ||
		entries["ses_loop"] == nil || entries["ses_loop"].Title != strings.Repeat("x", 20) {
		t.Fatalf("entries after repeated saves: %#v", entries)
	}

	// Deletes use the prepared delete statement without reopening.
	if !svc.catalogRemove("ses_one") {
		t.Fatal("catalogRemove returned false")
	}
	mustFlushCatalogForTest(t, svc)
	if w.db != db || w.upsert != upsert || w.del != del {
		t.Fatal("delete reopened writer")
	}
	entries = loadCatalogTestEntries(t, path)
	if len(entries) != 1 || entries["ses_one"] != nil || entries["ses_loop"] == nil {
		t.Fatalf("entries after delete: %#v", entries)
	}
}

func TestSessionCatalogWriterPathChangeResets(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	pathA := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_a", "A"))
	mustFlushCatalogForTest(t, svc)
	w := svc.sessionCatalogWriter
	if w == nil || w.db == nil || w.path != pathA {
		t.Fatalf("writer A not open: %+v", w)
	}

	dirB := t.TempDir()
	svc.runtimeDir = dirB
	pathB := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_b", "B"))
	mustFlushCatalogForTest(t, svc)
	if w.path != pathB || w.db == nil || w.upsert == nil || w.del == nil || !w.initialized {
		t.Fatalf("writer not reset to B: %+v", w)
	}
	aEntries := loadCatalogTestEntries(t, pathA)
	if len(aEntries) != 1 || aEntries["ses_a"] == nil {
		t.Fatalf("catalog A changed: %#v", aEntries)
	}
	bEntries := loadCatalogTestEntries(t, pathB)
	if len(bEntries) != 1 || bEntries["ses_b"] == nil {
		t.Fatalf("catalog B mismatch: %#v", bEntries)
	}

	// Switching back to A reopens and writes the new dirty entry.
	svc.runtimeDir = filepath.Dir(pathA)
	svc.catalogPut(catalogTestEntry("ses_a2", "A2"))
	mustFlushCatalogForTest(t, svc)
	entriesA := loadCatalogTestEntries(t, pathA)
	if entriesA["ses_a"] == nil || entriesA["ses_a2"] == nil {
		t.Fatalf("switching back lost A entries: %#v", entriesA)
	}
	if entriesB := loadCatalogTestEntries(t, pathB); entriesB["ses_a2"] != nil {
		t.Fatalf("A save leaked into B: %#v", entriesB)
	}
}

func TestSessionCatalogWriterRefusesSymlinkPath(t *testing.T) {
	t.Parallel()
	targetDir := t.TempDir()
	targetPath := filepath.Join(targetDir, "target.sqlite")
	targetEntries := map[string]*codeSessionCatalogEntry{
		"ses_target": catalogTestEntry("ses_target", "Target"),
	}
	if err := sessionCatalogSQLiteSave(targetPath, map[string]bool{"ses_target": true}, targetEntries); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	before, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}

	svc := newCatalogTestService(t)
	path := svc.sessionCatalogPath()
	if err := os.Symlink(targetPath, path); err != nil {
		t.Fatal(err)
	}
	svc.catalogPut(catalogTestEntry("ses_new", "New"))
	if err := flushCatalogForTest(t, svc); err == nil {
		t.Fatal("symlink save unexpectedly succeeded")
	}
	if len(svc.sessionCatalogDirty) == 0 || !svc.sessionCatalogDirty["ses_new"] {
		t.Fatal("failed symlink save must retain dirty entries")
	}
	if w := svc.sessionCatalogWriter; w != nil && w.db != nil {
		t.Fatalf("refused save left writer open: %+v", w)
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("catalog path symlink was replaced/followed: fi=%v err=%v", fi, err)
	}
	after, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("symlink save modified target file")
	}
	targetLoaded := loadCatalogTestEntries(t, targetPath)
	if len(targetLoaded) != 1 || targetLoaded["ses_target"] == nil {
		t.Fatalf("target entries changed: %#v", targetLoaded)
	}

	// Removing the symlink allows the next save to create and validate a fresh
	// owned catalog and clear the retained dirty entry.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	mustFlushCatalogForTest(t, svc)
	if len(svc.sessionCatalogDirty) != 0 {
		t.Fatalf("recovered save left dirty: %v", svc.sessionCatalogDirty)
	}
	entries := loadCatalogTestEntries(t, path)
	if len(entries) != 1 || entries["ses_new"] == nil {
		t.Fatalf("recovered catalog mismatch: %#v", entries)
	}
}

func TestSessionCatalogWriterRefusesUnsafeModeAndRecovers(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	path := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_a", "A"))
	mustFlushCatalogForTest(t, svc)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	// The strict loader also refuses unsafe modes; verify the failed save left
	// the file bytes untouched.
	if _, ok := sessionCatalogSQLiteLoad(path); ok {
		t.Fatal("unsafe-mode catalog loaded")
	}
	svc.catalogPut(catalogTestEntry("ses_b", "B"))
	if err := flushCatalogForTest(t, svc); err == nil {
		t.Fatal("unsafe-mode save unexpectedly succeeded")
	}
	if len(svc.sessionCatalogDirty) == 0 || !svc.sessionCatalogDirty["ses_b"] {
		t.Fatal("unsafe-mode save must retain dirty entry")
	}
	if w := svc.sessionCatalogWriter; w != nil && w.db != nil {
		t.Fatalf("unsafe-mode save left writer open: %+v", w)
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("catalog mode changed unexpectedly: fi=%v err=%v", fi, err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Fatalf("unsafe-mode save modified catalog bytes: err=%v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	mustFlushCatalogForTest(t, svc)
	if len(svc.sessionCatalogDirty) != 0 {
		t.Fatalf("recovered save left dirty: %v", svc.sessionCatalogDirty)
	}
	entries := loadCatalogTestEntries(t, path)
	if entries["ses_a"] == nil || entries["ses_b"] == nil {
		t.Fatalf("recovered entries mismatch: %#v", entries)
	}
}

func TestSessionCatalogWriterReopensReplacedFile(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	path := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_old", "Old"))
	mustFlushCatalogForTest(t, svc)
	w := svc.sessionCatalogWriter
	oldDB := w.db

	// Replace the path with a different valid owned file while the old handle
	// is still open. The save must detect the inode change, close the stale
	// handle and write into the replacement rather than the unlinked inode.
	tmp := path + ".new"
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	svc.catalogPut(catalogTestEntry("ses_new", "New"))
	mustFlushCatalogForTest(t, svc)
	if w.db == nil || w.db == oldDB || w.path != path || !w.initialized {
		t.Fatalf("writer did not reopen replacement: %+v", w)
	}
	entries := loadCatalogTestEntries(t, path)
	if len(entries) != 1 || entries["ses_new"] == nil {
		t.Fatalf("replacement catalog mismatch: %#v", entries)
	}
	// Subsequent save reuses the reopened handle.
	db := w.db
	svc.catalogPut(catalogTestEntry("ses_new2", "New2"))
	mustFlushCatalogForTest(t, svc)
	if w.db != db {
		t.Fatal("save after replacement reopened unnecessarily")
	}
	entries = loadCatalogTestEntries(t, path)
	if entries["ses_new"] == nil || entries["ses_new2"] == nil {
		t.Fatalf("entries after replacement reuse: %#v", entries)
	}
}

func TestSessionCatalogWriterDirtyBatchAndRollback(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	path := svc.sessionCatalogPath()
	for _, sid := range []string{"ses_a", "ses_b", "ses_c"} {
		svc.catalogPut(catalogTestEntry(sid, strings.ToUpper(sid)))
	}
	mustFlushCatalogForTest(t, svc)

	// One save applies deletes and upserts atomically.
	svc.sessionCatalog["ses_c"] = catalogTestEntry("ses_c", "C updated")
	svc.sessionCatalog["ses_d"] = catalogTestEntry("ses_d", "D new")
	for _, sid := range []string{"ses_a", "ses_b", "ses_c", "ses_d"} {
		if sid == "ses_a" || sid == "ses_b" {
			delete(svc.sessionCatalog, sid)
		}
		svc.markSessionCatalogDirty(sid)
	}
	mustFlushCatalogForTest(t, svc)
	if len(svc.sessionCatalogDirty) != 0 {
		t.Fatalf("dirty batch left entries: %v", svc.sessionCatalogDirty)
	}
	entries := loadCatalogTestEntries(t, path)
	if len(entries) != 2 || entries["ses_a"] != nil || entries["ses_b"] != nil ||
		entries["ses_c"] == nil || entries["ses_c"].Title != "C updated" ||
		entries["ses_d"] == nil || entries["ses_d"].Title != "D new" {
		t.Fatalf("dirty batch mismatch: %#v", entries)
	}

	// An oversized entry fails the whole transaction: prior delete/upsert in
	// the same batch must not commit, dirty must be retained and the writer reset.
	svc.sessionCatalog["ses_e"] = catalogTestEntry("ses_e", "E")
	svc.sessionCatalog["ses_huge"] = catalogTestEntry("ses_huge", "Huge")
	svc.sessionCatalog["ses_huge"].Title = strings.Repeat("x", 4*1024*1024+100)
	delete(svc.sessionCatalog, "ses_c")
	svc.markSessionCatalogDirty("ses_c")
	svc.markSessionCatalogDirty("ses_e")
	svc.markSessionCatalogDirty("ses_huge")
	if err := flushCatalogForTest(t, svc); err == nil {
		t.Fatal("oversized transaction unexpectedly succeeded")
	}
	if w := svc.sessionCatalogWriter; w != nil && w.db != nil {
		t.Fatalf("failed transaction left writer open: %+v", w)
	}
	if !svc.sessionCatalogDirty["ses_c"] || !svc.sessionCatalogDirty["ses_e"] || !svc.sessionCatalogDirty["ses_huge"] {
		t.Fatalf("failed batch did not retain dirty: %v", svc.sessionCatalogDirty)
	}
	entries = loadCatalogTestEntries(t, path)
	if entries["ses_c"] == nil || entries["ses_c"].Title != "C updated" ||
		entries["ses_d"] == nil || entries["ses_e"] != nil || entries["ses_huge"] != nil {
		t.Fatalf("failed batch partially committed: %#v", entries)
	}

	// Fix the oversized entry and retry: the next save reopens and commits the
	// remaining dirty delete/upsert batch.
	delete(svc.sessionCatalog, "ses_huge")
	delete(svc.sessionCatalogDirty, "ses_huge")
	mustFlushCatalogForTest(t, svc)
	if len(svc.sessionCatalogDirty) != 0 {
		t.Fatalf("retry save left dirty: %v", svc.sessionCatalogDirty)
	}
	entries = loadCatalogTestEntries(t, path)
	if len(entries) != 2 || entries["ses_c"] != nil ||
		entries["ses_d"] == nil || entries["ses_e"] == nil || entries["ses_e"].Title != "E" {
		t.Fatalf("retry batch mismatch: %#v", entries)
	}
}

func TestSessionCatalogWriterCloseOnShutdown(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	svc.stopCh = make(chan struct{})
	path := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_close", "Close"))
	mustFlushCatalogForTest(t, svc)
	if svc.sessionCatalogWriter == nil || svc.sessionCatalogWriter.db == nil {
		t.Fatal("writer not open before shutdown")
	}
	svc.closeAsync()
	if svc.sessionCatalogWriter != nil {
		t.Fatalf("closeAsync did not release catalog writer: %+v", svc.sessionCatalogWriter)
	}
	if entries := loadCatalogTestEntries(t, path); len(entries) != 1 || entries["ses_close"] == nil {
		t.Fatalf("catalog after close mismatch: %#v", entries)
	}
	// A later save after shutdown reopens cleanly (idempotent close path).
	svc.catalogPut(catalogTestEntry("ses_after", "After"))
	mustFlushCatalogForTest(t, svc)
	if entries := loadCatalogTestEntries(t, path); entries["ses_after"] == nil {
		t.Fatalf("save after close failed: %#v", entries)
	}
	svc.closeSessionCatalogWriter()
}
