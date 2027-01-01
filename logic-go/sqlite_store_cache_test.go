//go:build cgo

package logic

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func createCacheTestStore(t *testing.T, dbPath, title string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := openSQLiteStoreCreate(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	err = withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := tx.execSQL(`CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`); err != nil {
			return err
		}
		if err := tx.execSQL(`CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, data TEXT)`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO session_v2 VALUES ('ses_one', ?, '', 'build', '', '/workspace/cache', 100, 200)`, title); err != nil {
			return err
		}
		return tx.execSQL(`INSERT INTO session_message VALUES ('m1', 'ses_one', 'user', 1, '{"text":"cached preview"}')`)
	})
	db.close()
	if err != nil {
		t.Fatal(err)
	}
}

func tamperCachedSessions(t *testing.T, svc *contextService, path string, sessions []storeSessionInfo) {
	t.Helper()
	entry, ok := svc.sessionStoreScanCache[path]
	if !ok {
		t.Fatalf("missing cache entry for %s", path)
	}
	entry.sessions = sessions
	svc.sessionStoreScanCache[path] = entry
}

func TestRefreshSessionHistoryStoreScanCacheReuseAndInvalidation(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("HOME", runtimeDir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(runtimeDir, "xdg-state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(runtimeDir, "xdg-data"))
	t.Setenv("TRICH_OPENCODE_RUNTIME", "")
	db := filepath.Join(runtimeDir, "opencode", "buffers", "buf-cache", "data", "opencode.db")
	createCacheTestStore(t, db, "Initial title")
	svc := &contextService{
		runtimeDir: runtimeDir,
		vm:         newViewManager(),
		containers: map[string]*containerBuffer{},
	}
	svc.refreshSessionHistory()
	entry := svc.catalogEntryCopy("ses_one")
	if entry == nil || entry.Title != "Initial title" || entry.FirstMessage != "cached preview" {
		t.Fatalf("initial catalog entry mismatch: %#v", entry)
	}
	cached, ok := svc.sessionStoreScanCache[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" {
		t.Fatalf("store cache not populated: ok=%v sessions=%#v", ok, cached.sessions)
	}
	if cached.state != openCodeStoreScanStateFor(db) || !cached.state.DB.Exists || cached.state.WAL.Exists {
		t.Fatalf("store cache state mismatch: %#v", cached.state)
	}

	// Controlled reuse check: replace the cached scan result while keeping the
	// file state unchanged. An unchanged store must not be rescanned, so the
	// injected cached result is what the refresh processes.
	sentinel := []storeSessionInfo{{
		SessionID: "ses_cached", Title: "Cached sentinel", Directory: "/cached",
		CreatedAt: 1, UpdatedAt: 2,
	}}
	tamperCachedSessions(t, svc, db, sentinel)
	svc.refreshSessionHistory()
	if svc.catalogEntryCopy("ses_cached") == nil {
		t.Fatal("unchanged store was rescanned instead of reusing the cached result")
	}
	cached = svc.sessionStoreScanCache[db]
	if len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_cached" {
		t.Fatalf("cached sentinel was replaced unexpectedly: %#v", cached.sessions)
	}

	// Changing the database file invalidates the cache and rescans real data.
	dbWrite, err := openSQLiteStoreCreate(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := dbWrite.execSQL(`UPDATE session_v2 SET title='Updated title' WHERE id='ses_one'`); err != nil {
		dbWrite.close()
		t.Fatal(err)
	}
	dbWrite.close()
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(db, future, future); err != nil {
		t.Fatal(err)
	}
	svc.refreshSessionHistory()
	if entry := svc.catalogEntryCopy("ses_one"); entry == nil || entry.Title != "Updated title" {
		t.Fatalf("database change did not rescan/update catalog: %#v", entry)
	}
	cached, ok = svc.sessionStoreScanCache[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" ||
		cached.state != openCodeStoreScanStateFor(db) {
		t.Fatalf("database change did not refresh cache entry: ok=%v entry=%#v", ok, cached)
	}

	// Creating the -wal sidecar invalidates even though opencode.db is untouched.
	walPath := db + "-wal"
	walData := make([]byte, 32)
	if err := os.WriteFile(walPath, walData, 0o600); err != nil {
		t.Fatal(err)
	}
	tamperCachedSessions(t, svc, db, sentinel)
	svc.refreshSessionHistory()
	cached, ok = svc.sessionStoreScanCache[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" {
		t.Fatalf("WAL creation did not invalidate cache: ok=%v sessions=%#v", ok, cached.sessions)
	}
	if !cached.state.WAL.Exists || cached.state.WAL.Size != int64(len(walData)) {
		t.Fatalf("WAL state not cached: %#v", cached.state.WAL)
	}

	// Changing the WAL sidecar invalidates too.
	walData = make([]byte, 48)
	if err := os.WriteFile(walPath, walData, 0o600); err != nil {
		t.Fatal(err)
	}
	tamperCachedSessions(t, svc, db, sentinel)
	svc.refreshSessionHistory()
	cached, ok = svc.sessionStoreScanCache[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" ||
		cached.state.WAL.Size != int64(len(walData)) {
		t.Fatalf("WAL change did not invalidate cache: ok=%v entry=%#v", ok, cached)
	}

	// Changing only the WAL mtime (same size) invalidates too.
	walFuture := time.Now().Add(4 * time.Second)
	if err := os.Chtimes(walPath, walFuture, walFuture); err != nil {
		t.Fatal(err)
	}
	tamperCachedSessions(t, svc, db, sentinel)
	svc.refreshSessionHistory()
	cached, ok = svc.sessionStoreScanCache[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" ||
		cached.state.WAL.MtimeNs != walFuture.UnixNano() {
		t.Fatalf("WAL mtime change did not invalidate cache: ok=%v entry=%#v", ok, cached)
	}

	// Deleting the WAL sidecar invalidates as well.
	if err := os.Remove(walPath); err != nil {
		t.Fatal(err)
	}
	tamperCachedSessions(t, svc, db, sentinel)
	svc.refreshSessionHistory()
	cached, ok = svc.sessionStoreScanCache[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" ||
		cached.state.WAL.Exists {
		t.Fatalf("WAL deletion did not invalidate cache: ok=%v entry=%#v", ok, cached)
	}

	// Removing the candidate store drops its stale cache entry.
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	svc.refreshSessionHistory()
	if _, ok := svc.sessionStoreScanCache[db]; ok {
		t.Fatalf("stale cache entry retained after store deletion")
	}
	if len(svc.sessionStoreScanCache) != 0 {
		t.Fatalf("cache not cleaned after store deletion: %d entries", len(svc.sessionStoreScanCache))
	}

	// Recreating the candidate scans its fresh content.
	createCacheTestStore(t, db, "Reborn title")
	svc.refreshSessionHistory()
	cached, ok = svc.sessionStoreScanCache[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" ||
		cached.sessions[0].Title != "Reborn title" {
		t.Fatalf("recreated store not scanned: ok=%v entry=%#v", ok, cached)
	}
}

func TestRefreshSessionHistoryStoreScanCachePrunesOnlyStaleCandidates(t *testing.T) {
	runtimeDir := t.TempDir()
	t.Setenv("HOME", runtimeDir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(runtimeDir, "xdg-state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(runtimeDir, "xdg-data"))
	t.Setenv("TRICH_OPENCODE_RUNTIME", "")
	dbA := filepath.Join(runtimeDir, "opencode", "buffers", "buf-a", "data", "opencode.db")
	dbB := filepath.Join(runtimeDir, "opencode", "buffers", "buf-b", "data", "opencode.db")
	createCacheTestStore(t, dbA, "Store A")
	createCacheTestStore(t, dbB, "Store B")
	svc := &contextService{
		runtimeDir: runtimeDir,
		vm:         newViewManager(),
		containers: map[string]*containerBuffer{},
	}
	svc.refreshSessionHistory()
	if len(svc.sessionStoreScanCache) != 2 {
		t.Fatalf("cache entries=%d want 2", len(svc.sessionStoreScanCache))
	}
	if err := os.Remove(dbB); err != nil {
		t.Fatal(err)
	}
	svc.refreshSessionHistory()
	if len(svc.sessionStoreScanCache) != 1 {
		t.Fatalf("cache entries=%d want 1 after pruning", len(svc.sessionStoreScanCache))
	}
	if _, ok := svc.sessionStoreScanCache[dbA]; !ok {
		t.Fatal("live candidate cache entry was pruned")
	}
	if _, ok := svc.sessionStoreScanCache[dbB]; ok {
		t.Fatal("stale candidate cache entry was retained")
	}
}
