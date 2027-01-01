//go:build cgo

package logic

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func createTestStore(t *testing.T, dbPath string, stmts ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(stmts)
	if err != nil {
		t.Fatal(err)
	}
	script := "import sqlite3,sys,json\ndb=sqlite3.connect(sys.argv[1])\nstmts=json.loads(sys.argv[2])\ndb.executescript('BEGIN;' + ';'.join(stmts) + ';COMMIT;')\ndb.commit()\ndb.close()\n"
	cmd := exec.Command("python3", "-c", script, dbPath, string(payload))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test store: %v: %s", err, out)
	}
}

func TestReadOpenCodeStoreSessionsV2(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := filepath.Join(dir, "opencode.db")
	createTestStore(t, db,
		`CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, data TEXT)`,
		`INSERT INTO session_v2 VALUES ('ses_old', 'Old session', NULL, 'build', '{"id":"gpt-5","providerID":"openai","variant":"high"}', '/home/matt/src/trich', 100, 300)`,
		`INSERT INTO session_v2 VALUES ('ses_new', 'New session', NULL, 'planner', '', '/home/matt/src/trich', 200, 400)`,
		`INSERT INTO session_v2 VALUES ('ses_child', 'Child', 'ses_old', 'explore', '', '/home/matt/src/trich', 150, 250)`,
		`INSERT INTO session_message VALUES ('m1', 'ses_old', 'user', 1, '{"text":"first prompt old"}')`,
		`INSERT INTO session_message VALUES ('m2', 'ses_old', 'assistant', 2, '{"content":[{"type":"text","text":"last answer old"}]}')`,
		`INSERT INTO session_message VALUES ('m3', 'ses_new', 'user', 1, '{"text":"first prompt new"}')`,
	)
	rows, err := readOpenCodeStoreSessions(db, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows=%d", len(rows))
	}
	if rows[0].SessionID != "ses_new" || rows[1].SessionID != "ses_old" || rows[2].SessionID != "ses_child" {
		t.Fatalf("order mismatch: %#v", []string{rows[0].SessionID, rows[1].SessionID, rows[2].SessionID})
	}
	old := rows[1]
	if old.Title != "Old session" || old.Agent != "build" ||
		old.Model != "gpt-5" || old.Provider != "openai" || old.Variant != "high" ||
		old.Directory != "/home/matt/src/trich" ||
		old.FirstMessage != "first prompt old" || old.LastMessage != "last answer old" ||
		old.CreatedAt != 100 || old.UpdatedAt != 300 {
		t.Fatalf("old row mismatch: %#v", old)
	}
	if rows[2].ParentID != "ses_old" {
		t.Fatalf("child parent mismatch: %#v", rows[2])
	}
	limited, err := readOpenCodeStoreSessions(db, 1)
	if err != nil || len(limited) != 1 || limited[0].SessionID != "ses_new" {
		t.Fatalf("limit mismatch err=%v rows=%#v", err, limited)
	}
	// Read-only open must not create missing stores and rejects symlinks.
	if _, err := readOpenCodeStoreSessions(filepath.Join(dir, "missing.db"), 10); err == nil {
		t.Fatal("missing store accepted")
	}
	link := filepath.Join(dir, "link.db")
	if err := os.Symlink(db, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readOpenCodeStoreSessions(link, 10); err == nil {
		t.Fatal("symlink store accepted")
	}
}

func TestReadOpenCodeStoreSessionsV1Fallback(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := filepath.Join(dir, "old.db")
	createTestStore(t, db,
		`CREATE TABLE session (id TEXT, title TEXT, parent_id TEXT, agent TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`,
		`INSERT INTO session VALUES ('ses_v1', 'V1 title', NULL, 'build', '/w', 10, 20)`,
	)
	rows, err := readOpenCodeStoreSessions(db, 10)
	if err != nil || len(rows) != 1 || rows[0].SessionID != "ses_v1" || rows[0].Title != "V1 title" {
		t.Fatalf("v1 fallback mismatch err=%v rows=%#v", err, rows)
	}
}

func TestRefreshSessionHistoryBackfillsCatalog(t *testing.T) {
	t.Parallel()
	runtimeDir := t.TempDir()
	db := filepath.Join(runtimeDir, "opencode", "buffers", "buf-9", "data", "opencode.db")
	createTestStore(t, db,
		`CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, data TEXT)`,
		`INSERT INTO session_v2 VALUES ('ses_disk', 'Disk session', NULL, 'build', '', '/home/matt/src/trich', 10, 20)`,
		`INSERT INTO session_message VALUES ('m1', 'ses_disk', 'user', 1, '{"text":"disk first prompt"}')`,
	)
	svc := &contextService{
		runtimeDir: runtimeDir,
		vm:         newViewManager(),
		containers: map[string]*containerBuffer{},
	}
	svc.refreshSessionHistory()
	entry := svc.catalogEntryCopy("ses_disk")
	if entry == nil || !entry.Closed || entry.BufferID != "buf-9" ||
		entry.Work != "/home/matt/src/trich" || entry.Title != "Disk session" ||
		entry.FirstMessage != "disk first prompt" ||
		entry.AdapterID != dynamicAdapterID("buf-9") {
		t.Fatalf("backfilled entry mismatch: %#v", entry)
	}
	rows, total, _ := svc.codeSessionListRows(false, 10)
	if total != 1 || len(rows) != 1 || rows[0].ID != "ses_disk" || !rows[0].Closed ||
		rows[0].FirstMessage != "disk first prompt" || rows[0].BufferID != "buf-9" {
		t.Fatalf("list rows mismatch: %#v", rows)
	}
	if err := svc.flushSessionCatalog(); err != nil {
		t.Fatalf("flush catalog: %v", err)
	}
	defer svc.closeSessionCatalogWriter()
	info, err := os.Stat(svc.sessionCatalogPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("catalog file missing/mode: %v err=%v", info, err)
	}
	// A second refresh is idempotent and preserves entries.
	svc.refreshSessionHistory()
	if copy := svc.catalogEntryCopy("ses_disk"); copy == nil || copy.Title != "Disk session" {
		t.Fatalf("second refresh lost entry: %#v", copy)
	}
}

func TestBackupOpenCodeStorePreservesReadableSnapshot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := filepath.Join(dir, "opencode.db")
	createTestStore(t, db,
		`CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`,
		`INSERT INTO session_v2 VALUES ('ses_keep', 'Keep me', NULL, 'build', '', '/w', 1, 2)`,
	)
	backups := filepath.Join(dir, "backups")
	first, err := backupOpenCodeStore(db, backups, 2)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(first)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup missing/mode: %v err=%v", fi, err)
	}
	rows, err := readOpenCodeStoreSessions(first, 10)
	if err != nil || len(rows) != 1 || rows[0].SessionID != "ses_keep" {
		t.Fatalf("backup snapshot mismatch err=%v rows=%#v", err, rows)
	}
	// Further backups prune to keep=2 while keeping newest readable.
	for i := 0; i < 3; i++ {
		if _, err := backupOpenCodeStore(db, backups, 2); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(backups)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, ent := range entries {
		if ent.Name() != "" && ent.Name()[0] != '.' {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("backup prune count=%d", count)
	}
}
