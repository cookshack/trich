//go:build cgo

package logic

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolatePersistTestEnv(t *testing.T, runtimeDir string) {
	t.Helper()
	t.Setenv("HOME", runtimeDir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(runtimeDir, "xdg-state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(runtimeDir, "xdg-data"))
	t.Setenv("TRICH_OPENCODE_RUNTIME", "")
}

func newPersistTestService(runtimeDir string) *contextService {
	return &contextService{
		runtimeDir: runtimeDir,
		vm:         newViewManager(),
		containers: map[string]*containerBuffer{},
	}
}

func persistTestStorePath(runtimeDir, bufferID string) string {
	return filepath.Join(runtimeDir, "opencode", "buffers", bufferID, "data", "opencode.db")
}

func loadCatalogStateForTest(t *testing.T, path string) sessionCatalogSQLiteState {
	t.Helper()
	state, ok := sessionCatalogSQLiteLoadState(path)
	if !ok {
		t.Fatalf("catalog state unavailable: %s", path)
	}
	return state
}

func updatePersistedStoreScanRow(t *testing.T, catalogPath, storePath string, sessions []storeSessionInfo) {
	t.Helper()
	db, err := openSQLiteStoreCreate(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	data, err := json.Marshal(sessions)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.execSQL(`UPDATE store_scans SET sessions=? WHERE path=?`, string(data), storePath); err != nil {
		t.Fatal(err)
	}
}

func clearCatalogSessionsTable(t *testing.T, catalogPath string) {
	t.Helper()
	db, err := openSQLiteStoreCreate(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	if err := db.execSQL(`DELETE FROM sessions`); err != nil {
		t.Fatal(err)
	}
}

func injectPersistedSentinel(t *testing.T, catalogPath, storePath string) {
	t.Helper()
	updatePersistedStoreScanRow(t, catalogPath, storePath, []storeSessionInfo{{
		SessionID: "ses_persisted_sentinel", Title: "Persisted sentinel",
		Directory: "/persisted", FirstMessage: "persisted first", LastMessage: "persisted last",
		CreatedAt: 11, UpdatedAt: 22,
	}})
	clearCatalogSessionsTable(t, catalogPath)
}

func TestPersistedStoreScanCacheReusedByFreshContext(t *testing.T) {
	runtimeDir := t.TempDir()
	isolatePersistTestEnv(t, runtimeDir)
	db := persistTestStorePath(runtimeDir, "buf-persist")
	createCacheTestStore(t, db, "Initial title")
	svc1 := newPersistTestService(runtimeDir)
	svc1.refreshSessionHistory()
	if entry := svc1.catalogEntryCopy("ses_one"); entry == nil || entry.Title != "Initial title" {
		t.Fatalf("initial catalog mismatch: %#v", entry)
	}
	svc1.closeSessionCatalogWriter()

	catalogPath := svc1.sessionCatalogPath()
	state := loadCatalogStateForTest(t, catalogPath)
	cached, ok := state.StoreScans[db]
	if !ok || len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_one" ||
		cached.state != openCodeStoreScanStateFor(db) || !cached.state.DB.Exists {
		t.Fatalf("persisted scan row mismatch: ok=%v entry=%#v", ok, cached)
	}

	// Prove a fresh context does not open opencode.db: overwrite its contents
	// in place while preserving inode/size/mtime, and replace the persisted
	// session metadata with a sentinel. Only a fingerprint hit can surface the
	// sentinel; a rescan would fail on the corrupted store.
	beforeFi, err := os.Lstat(db)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(db, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(make([]byte, 32), 0); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	mtime := time.Unix(0, cached.state.DB.MtimeNs)
	if err := os.Chtimes(db, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	afterFi, err := os.Lstat(db)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(beforeFi, afterFi) || afterFi.Size() != beforeFi.Size() ||
		afterFi.ModTime().UnixNano() != beforeFi.ModTime().UnixNano() {
		t.Fatalf("in-place corruption changed fingerprint: before=%v after=%v", beforeFi, afterFi)
	}
	if live := openCodeStoreScanStateFor(db); live != cached.state {
		t.Fatalf("corruption fingerprint mismatch: live=%#v persisted=%#v", live, cached.state)
	}
	injectPersistedSentinel(t, catalogPath, db)

	svc2 := newPersistTestService(runtimeDir)
	svc2.refreshSessionHistory()
	if entry := svc2.catalogEntryCopy("ses_persisted_sentinel"); entry == nil ||
		entry.Title != "Persisted sentinel" || entry.FirstMessage != "persisted first" ||
		entry.BufferID != "buf-persist" {
		t.Fatalf("fresh context did not reuse persisted scan row: %#v", entry)
	}
	if entry := svc2.catalogEntryCopy("ses_one"); entry != nil {
		t.Fatalf("fresh context unexpectedly rescanned store: %#v", entry)
	}
	svc2.closeSessionCatalogWriter()
}

func TestPersistedStoreScanCacheRescansOnDBAndWALChanges(t *testing.T) {
	runtimeDir := t.TempDir()
	isolatePersistTestEnv(t, runtimeDir)
	db := persistTestStorePath(runtimeDir, "buf-change")
	createCacheTestStore(t, db, "Initial title")

	svc := newPersistTestService(runtimeDir)
	svc.refreshSessionHistory()
	svc.closeSessionCatalogWriter()
	catalogPath := svc.sessionCatalogPath()
	injectPersistedSentinel(t, catalogPath, db)

	// Change the database content/fingerprint: fresh context rescans real rows.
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
	svc2 := newPersistTestService(runtimeDir)
	svc2.refreshSessionHistory()
	if entry := svc2.catalogEntryCopy("ses_one"); entry == nil || entry.Title != "Updated title" {
		t.Fatalf("DB change did not rescan: %#v", entry)
	}
	if svc2.catalogEntryCopy("ses_persisted_sentinel") != nil {
		t.Fatal("DB change reused stale persisted sentinel")
	}
	svc2.closeSessionCatalogWriter()
	state := loadCatalogStateForTest(t, catalogPath)
	if state.StoreScans[db].state != openCodeStoreScanStateFor(db) {
		t.Fatalf("persisted fingerprint not updated after DB change: %#v", state.StoreScans[db].state)
	}

	// Creating the -wal sidecar changes the fingerprint and rescans.
	injectPersistedSentinel(t, catalogPath, db)
	walPath := db + "-wal"
	if err := os.WriteFile(walPath, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	svc3 := newPersistTestService(runtimeDir)
	svc3.refreshSessionHistory()
	if entry := svc3.catalogEntryCopy("ses_one"); entry == nil || entry.Title != "Updated title" {
		t.Fatalf("WAL appearance did not rescan: %#v", entry)
	}
	if svc3.catalogEntryCopy("ses_persisted_sentinel") != nil {
		t.Fatal("WAL appearance reused stale persisted sentinel")
	}
	svc3.closeSessionCatalogWriter()
	state = loadCatalogStateForTest(t, catalogPath)
	if !state.StoreScans[db].state.WAL.Exists || state.StoreScans[db].state.WAL.Size != 32 ||
		state.StoreScans[db].state != openCodeStoreScanStateFor(db) {
		t.Fatalf("persisted WAL fingerprint mismatch: %#v", state.StoreScans[db].state)
	}

	// Changing the WAL sidecar content size/mtime rescans and updates fingerprint.
	injectPersistedSentinel(t, catalogPath, db)
	if err := os.WriteFile(walPath, make([]byte, 48), 0o600); err != nil {
		t.Fatal(err)
	}
	walFuture := time.Now().Add(4 * time.Second)
	if err := os.Chtimes(walPath, walFuture, walFuture); err != nil {
		t.Fatal(err)
	}
	svc4 := newPersistTestService(runtimeDir)
	svc4.refreshSessionHistory()
	if svc4.catalogEntryCopy("ses_one") == nil || svc4.catalogEntryCopy("ses_persisted_sentinel") != nil {
		t.Fatalf("WAL change did not rescan: sentinel=%v real=%v",
			svc4.catalogEntryCopy("ses_persisted_sentinel"), svc4.catalogEntryCopy("ses_one"))
	}
	svc4.closeSessionCatalogWriter()
	state = loadCatalogStateForTest(t, catalogPath)
	if state.StoreScans[db].state.WAL.Size != 48 ||
		state.StoreScans[db].state.WAL.MtimeNs != walFuture.UnixNano() {
		t.Fatalf("persisted WAL change mismatch: %#v", state.StoreScans[db].state.WAL)
	}

	// Deleting the WAL sidecar rescans and clears persisted WAL state.
	injectPersistedSentinel(t, catalogPath, db)
	if err := os.Remove(walPath); err != nil {
		t.Fatal(err)
	}
	svc5 := newPersistTestService(runtimeDir)
	svc5.refreshSessionHistory()
	if svc5.catalogEntryCopy("ses_one") == nil || svc5.catalogEntryCopy("ses_persisted_sentinel") != nil {
		t.Fatal("WAL deletion did not rescan")
	}
	svc5.closeSessionCatalogWriter()
	state = loadCatalogStateForTest(t, catalogPath)
	if state.StoreScans[db].state.WAL.Exists || state.StoreScans[db].state != openCodeStoreScanStateFor(db) {
		t.Fatalf("persisted WAL deletion mismatch: %#v", state.StoreScans[db].state)
	}

	// Deleting the store drops its stale persisted scan row even though the
	// catalog entry itself remains as history.
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	svc6 := newPersistTestService(runtimeDir)
	svc6.refreshSessionHistory()
	svc6.closeSessionCatalogWriter()
	if _, ok := svc6.sessionStoreScanCache[db]; ok {
		t.Fatal("stale in-memory scan cache retained after store deletion")
	}
	if len(svc6.sessionStoreScanDirty) != 0 {
		t.Fatalf("scan dirty left after save: %v", svc6.sessionStoreScanDirty)
	}
	state = loadCatalogStateForTest(t, catalogPath)
	if _, ok := state.StoreScans[db]; ok || len(state.StoreScans) != 0 {
		t.Fatalf("stale persisted scan row retained after store deletion: %#v", state.StoreScans)
	}
	if entry := loadCatalogTestEntries(t, catalogPath)["ses_one"]; entry == nil || entry.Title != "Updated title" {
		t.Fatalf("catalog history entry lost on store deletion: %#v", entry)
	}
}

func TestPersistedStoreScanCacheDropsStaleAndInvalidRows(t *testing.T) {
	runtimeDir := t.TempDir()
	isolatePersistTestEnv(t, runtimeDir)
	db := persistTestStorePath(runtimeDir, "buf-valid")
	createCacheTestStore(t, db, "Valid store")
	svc := newPersistTestService(runtimeDir)
	svc.refreshSessionHistory()
	svc.closeSessionCatalogWriter()
	catalogPath := svc.sessionCatalogPath()

	// Corrupt the persisted row for the live store path and add a stale row for
	// a path that no longer exists. A fresh refresh must rescan the live store,
	// replace its invalid row and delete the disappeared path's row.
	if err := func() error {
		raw, err := openSQLiteStoreCreate(catalogPath)
		if err != nil {
			return err
		}
		defer raw.close()
		if err := raw.execSQL(`UPDATE store_scans SET sessions='not-json' WHERE path=?`, db); err != nil {
			return err
		}
		return raw.execSQL(`INSERT OR REPLACE INTO store_scans(path,db_exists,db_dev,db_ino,db_size,db_mtime_ns,wal_exists,wal_dev,wal_ino,wal_size,wal_mtime_ns,sessions) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			filepath.Join(runtimeDir, "gone", "opencode.db"), "1", "1", "2", "100", "200", "0", "0", "0", "0", "0", `[{"session_id":"ses_gone"}]`)
	}(); err != nil {
		t.Fatal(err)
	}
	state := loadCatalogStateForTest(t, catalogPath)
	if _, ok := state.StoreScans[db]; ok {
		t.Fatalf("invalid persisted row accepted: %#v", state.StoreScans[db])
	}
	if len(state.DroppedStoreScans) != 1 || state.DroppedStoreScans[0] != db {
		t.Fatalf("dropped paths=%v want [%s]", state.DroppedStoreScans, db)
	}
	gonePath := filepath.Join(runtimeDir, "gone", "opencode.db")
	if _, ok := state.StoreScans[gonePath]; !ok {
		t.Fatalf("stale-but-wellformed row not loaded for pruning: %#v", state.StoreScans)
	}
	svc2 := newPersistTestService(runtimeDir)
	svc2.refreshSessionHistory()
	if entry := svc2.catalogEntryCopy("ses_one"); entry == nil || entry.Title != "Valid store" {
		t.Fatalf("live store not rescanned after invalid row drop: %#v", entry)
	}
	svc2.closeSessionCatalogWriter()
	state = loadCatalogStateForTest(t, catalogPath)
	if len(state.StoreScans) != 1 || state.StoreScans[db].sessions[0].SessionID != "ses_one" {
		t.Fatalf("persisted rows not cleaned/replaced: %#v", state.StoreScans)
	}
}

func createV1CatalogTestDB(t *testing.T, path string, entries map[string]*codeSessionCatalogEntry) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	db, err := openSQLiteStoreCreate(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := tx.execSQL(`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
			return err
		}
		if err := tx.execSQL(`CREATE TABLE sessions (session_id TEXT PRIMARY KEY, entry TEXT NOT NULL)`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO meta(key,value) VALUES('schema',?)`, sessionCatalogSchemaV1); err != nil {
			return err
		}
		for sid, e := range entries {
			data, err := json.Marshal(e)
			if err != nil {
				return err
			}
			if err := tx.execSQL(`INSERT INTO sessions(session_id,entry) VALUES(?,?)`, sid, string(data)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSessionCatalogSQLiteSchemaMigration(t *testing.T) {
	runtimeDir := t.TempDir()
	isolatePersistTestEnv(t, runtimeDir)
	dbPath := persistTestStorePath(runtimeDir, "buf-migrate")
	createCacheTestStore(t, dbPath, "Store session")
	catalogPath := filepath.Join(runtimeDir, "code-sessions-catalog.sqlite")
	createV1CatalogTestDB(t, catalogPath, map[string]*codeSessionCatalogEntry{
		"ses_v1_entry": catalogTestEntry("ses_v1_entry", "V1 entry"),
	})
	entries, ok := sessionCatalogSQLiteLoad(catalogPath)
	if !ok || entries["ses_v1_entry"] == nil {
		t.Fatalf("v1 catalog failed to load: ok=%v entries=%#v", ok, entries)
	}
	state := loadCatalogStateForTest(t, catalogPath)
	if len(state.StoreScans) != 0 || state.ResetStoreScans {
		t.Fatalf("v1 catalog scan state unexpected: %#v", state)
	}

	svc := newPersistTestService(runtimeDir)
	svc.refreshSessionHistory()
	svc.closeSessionCatalogWriter()

	// The save migrated schema/meta to v2 while preserving the v1 entry and
	// persisting the new store scan row.
	raw, err := openSQLiteStoreReadOnly(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	schema, ok, err := raw.queryScalarText("SELECT value FROM meta WHERE key='schema'")
	raw.close()
	if err != nil || !ok || schema != sessionCatalogSchemaV2 {
		t.Fatalf("schema after migration=%q ok=%v err=%v", schema, ok, err)
	}
	state = loadCatalogStateForTest(t, catalogPath)
	if entry := state.Entries["ses_v1_entry"]; entry == nil || entry.Title != "V1 entry" {
		t.Fatalf("v1 entry lost in migration: %#v", state.Entries)
	}
	if entry := state.Entries["ses_one"]; entry == nil {
		t.Fatalf("migrated catalog missing scanned entry: %#v", state.Entries)
	}
	if cached, ok := state.StoreScans[dbPath]; !ok || len(cached.sessions) != 1 {
		t.Fatalf("migrated catalog missing scan row: %#v", state.StoreScans)
	}
}

func TestSessionCatalogSQLiteInvalidAndOldSchemas(t *testing.T) {
	t.Run("unknown_schema_reset_on_save", func(t *testing.T) {
		runtimeDir := t.TempDir()
		isolatePersistTestEnv(t, runtimeDir)
		catalogPath := filepath.Join(runtimeDir, "code-sessions-catalog.sqlite")
		db, err := openSQLiteStoreCreate(catalogPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(catalogPath, 0o600); err != nil {
			t.Fatal(err)
		}
		err = withSQLiteTx(db, func(tx *sqliteStore) error {
			if err := tx.execSQL(`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
				return err
			}
			if err := tx.execSQL(`CREATE TABLE sessions (session_id TEXT PRIMARY KEY, entry TEXT NOT NULL)`); err != nil {
				return err
			}
			if err := tx.execSQL(`CREATE TABLE store_scans (path TEXT PRIMARY KEY, sessions TEXT NOT NULL)`); err != nil {
				return err
			}
			if err := tx.execSQL(`INSERT INTO meta(key,value) VALUES('schema','trich-code-session-catalog/v99')`); err != nil {
				return err
			}
			entry, _ := json.Marshal(catalogTestEntry("ses_stale", "Stale"))
			if err := tx.execSQL(`INSERT INTO sessions(session_id,entry) VALUES('ses_stale',?)`, string(entry)); err != nil {
				return err
			}
			return tx.execSQL(`INSERT INTO store_scans(path,sessions) VALUES('/stale/opencode.db','[]')`)
		})
		db.close()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := sessionCatalogSQLiteLoad(catalogPath); ok {
			t.Fatal("unknown schema loaded")
		}
		svc := &contextService{
			runtimeDir:          runtimeDir,
			sessionCatalog:      map[string]*codeSessionCatalogEntry{},
			sessionCatalogDirty: map[string]bool{},
		}
		svc.catalogPut(catalogTestEntry("ses_new", "New"))
		svc.closeSessionCatalogWriter()
		state := loadCatalogStateForTest(t, catalogPath)
		if len(state.Entries) != 1 || state.Entries["ses_new"] == nil {
			t.Fatalf("unknown-schema stale entries retained: %#v", state.Entries)
		}
		if len(state.StoreScans) != 0 {
			t.Fatalf("unknown-schema stale scan rows retained: %#v", state.StoreScans)
		}
	})

	t.Run("v2_missing_scan_columns_rebuilt", func(t *testing.T) {
		runtimeDir := t.TempDir()
		isolatePersistTestEnv(t, runtimeDir)
		dbPath := persistTestStorePath(runtimeDir, "buf-rebuild")
		createCacheTestStore(t, dbPath, "Rebuilt store")
		catalogPath := filepath.Join(runtimeDir, "code-sessions-catalog.sqlite")
		db, err := openSQLiteStoreCreate(catalogPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(catalogPath, 0o600); err != nil {
			t.Fatal(err)
		}
		err = withSQLiteTx(db, func(tx *sqliteStore) error {
			if err := tx.execSQL(`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
				return err
			}
			if err := tx.execSQL(`CREATE TABLE sessions (session_id TEXT PRIMARY KEY, entry TEXT NOT NULL)`); err != nil {
				return err
			}
			if err := tx.execSQL(`CREATE TABLE store_scans (path TEXT PRIMARY KEY)`); err != nil {
				return err
			}
			if err := tx.execSQL(`INSERT INTO meta(key,value) VALUES('schema',?)`, sessionCatalogSchemaV2); err != nil {
				return err
			}
			entry, _ := json.Marshal(catalogTestEntry("ses_keep", "Keep"))
			if err := tx.execSQL(`INSERT INTO sessions(session_id,entry) VALUES('ses_keep',?)`, string(entry)); err != nil {
				return err
			}
			return tx.execSQL(`INSERT INTO store_scans(path) VALUES('/bogus')`)
		})
		db.close()
		if err != nil {
			t.Fatal(err)
		}
		state := loadCatalogStateForTest(t, catalogPath)
		if state.Entries["ses_keep"] == nil || !state.ResetStoreScans {
			t.Fatalf("corrupt scan table load mismatch: reset=%v entries=%#v", state.ResetStoreScans, state.Entries)
		}
		svc := newPersistTestService(runtimeDir)
		svc.refreshSessionHistory()
		svc.closeSessionCatalogWriter()
		state = loadCatalogStateForTest(t, catalogPath)
		if state.Entries["ses_keep"] == nil || state.Entries["ses_one"] == nil {
			t.Fatalf("entries lost rebuilding scan table: %#v", state.Entries)
		}
		if cached, ok := state.StoreScans[dbPath]; !ok || len(cached.sessions) != 1 ||
			cached.sessions[0].SessionID != "ses_one" || state.ResetStoreScans {
			t.Fatalf("rebuilt scan rows mismatch: reset=%v scans=%#v", state.ResetStoreScans, state.StoreScans)
		}
	})

	t.Run("corrupt_file_falls_back_to_legacy_json", func(t *testing.T) {
		runtimeDir := t.TempDir()
		isolatePersistTestEnv(t, runtimeDir)
		catalogPath := filepath.Join(runtimeDir, "code-sessions-catalog.sqlite")
		if err := os.WriteFile(catalogPath, []byte("not a sqlite database at all"), 0o600); err != nil {
			t.Fatal(err)
		}
		legacy := &codeSessionCatalogFile{
			Schema: "trich-code-session-catalog/v1",
			Entries: map[string]*codeSessionCatalogEntry{
				"ses_legacy": catalogTestEntry("ses_legacy", "Legacy entry"),
			},
		}
		data, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		legacyPath := filepath.Join(runtimeDir, "code-sessions-catalog.json")
		if err := os.WriteFile(legacyPath, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := sessionCatalogSQLiteLoad(catalogPath); ok {
			t.Fatal("corrupt catalog loaded")
		}
		before, err := os.ReadFile(catalogPath)
		if err != nil {
			t.Fatal(err)
		}
		svc := newPersistTestService(runtimeDir)
		svc.ensureSessionCatalogLoaded()
		if entry := svc.catalogEntryCopy("ses_legacy"); entry == nil || entry.Title != "Legacy entry" {
			t.Fatalf("legacy fallback failed: %#v", entry)
		}
		// A failed save on the corrupt file keeps dirty entries and does not
		// overwrite it with partial data.
		svc.catalogPut(catalogTestEntry("ses_new", "New"))
		if len(svc.sessionCatalogDirty) == 0 {
			t.Fatal("corrupt catalog save unexpectedly succeeded")
		}
		svc.closeSessionCatalogWriter()
		after, err := os.ReadFile(catalogPath)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("corrupt catalog modified: err=%v", err)
		}
	})
}

func TestSessionCatalogUnsafeAndSymlinkFallback(t *testing.T) {
	t.Run("symlink_catalog_rejected_with_legacy_fallback", func(t *testing.T) {
		targetDir := t.TempDir()
		targetPath := filepath.Join(targetDir, "target.sqlite")
		targetEntries := map[string]*codeSessionCatalogEntry{
			"ses_target": catalogTestEntry("ses_target", "Target"),
		}
		if err := sessionCatalogSQLiteSave(targetPath, map[string]bool{"ses_target": true}, targetEntries); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(targetPath)
		if err != nil {
			t.Fatal(err)
		}
		runtimeDir := t.TempDir()
		isolatePersistTestEnv(t, runtimeDir)
		catalogPath := filepath.Join(runtimeDir, "code-sessions-catalog.sqlite")
		if err := os.Symlink(targetPath, catalogPath); err != nil {
			t.Fatal(err)
		}
		legacy := &codeSessionCatalogFile{
			Schema: "trich-code-session-catalog/v1",
			Entries: map[string]*codeSessionCatalogEntry{
				"ses_legacy": catalogTestEntry("ses_legacy", "Legacy"),
			},
		}
		data, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(runtimeDir, "code-sessions-catalog.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := sessionCatalogSQLiteLoadState(catalogPath); ok {
			t.Fatal("symlink catalog loaded")
		}
		svc := newPersistTestService(runtimeDir)
		svc.ensureSessionCatalogLoaded()
		if entry := svc.catalogEntryCopy("ses_legacy"); entry == nil || entry.Title != "Legacy" {
			t.Fatalf("legacy fallback failed for symlink catalog: %#v", entry)
		}
		if entry := svc.catalogEntryCopy("ses_target"); entry != nil {
			t.Fatalf("symlink target was read: %#v", entry)
		}
		svc.catalogPut(catalogTestEntry("ses_new", "New"))
		if len(svc.sessionCatalogDirty) == 0 || !svc.sessionCatalogDirty["ses_new"] {
			t.Fatal("symlink save did not retain dirty entry")
		}
		svc.closeSessionCatalogWriter()
		if fi, err := os.Lstat(catalogPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("catalog symlink replaced/followed: fi=%v err=%v", fi, err)
		}
		after, err := os.ReadFile(targetPath)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("symlink target modified: err=%v", err)
		}
	})

	t.Run("unsafe_mode_rejected_with_legacy_fallback", func(t *testing.T) {
		runtimeDir := t.TempDir()
		isolatePersistTestEnv(t, runtimeDir)
		catalogPath := filepath.Join(runtimeDir, "code-sessions-catalog.sqlite")
		targetEntries := map[string]*codeSessionCatalogEntry{
			"ses_target": catalogTestEntry("ses_target", "Target"),
		}
		if err := sessionCatalogSQLiteSave(catalogPath, map[string]bool{"ses_target": true}, targetEntries); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(catalogPath, 0o644); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(catalogPath)
		if err != nil {
			t.Fatal(err)
		}
		legacy := &codeSessionCatalogFile{
			Schema: "trich-code-session-catalog/v1",
			Entries: map[string]*codeSessionCatalogEntry{
				"ses_legacy": catalogTestEntry("ses_legacy", "Legacy"),
			},
		}
		data, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(runtimeDir, "code-sessions-catalog.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := sessionCatalogSQLiteLoadState(catalogPath); ok {
			t.Fatal("unsafe-mode catalog loaded")
		}
		svc := newPersistTestService(runtimeDir)
		svc.ensureSessionCatalogLoaded()
		if entry := svc.catalogEntryCopy("ses_legacy"); entry == nil || entry.Title != "Legacy" {
			t.Fatalf("legacy fallback failed for unsafe catalog: %#v", entry)
		}
		if entry := svc.catalogEntryCopy("ses_target"); entry != nil {
			t.Fatalf("unsafe catalog was read: %#v", entry)
		}
		svc.catalogPut(catalogTestEntry("ses_new", "New"))
		if len(svc.sessionCatalogDirty) == 0 {
			t.Fatal("unsafe-mode save did not retain dirty entry")
		}
		svc.closeSessionCatalogWriter()
		after, err := os.ReadFile(catalogPath)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("unsafe-mode catalog modified: err=%v", err)
		}
		if err := os.Chmod(catalogPath, 0o600); err != nil {
			t.Fatal(err)
		}
		mustFlushCatalogForTest(t, svc)
		if len(svc.sessionCatalogDirty) != 0 || len(svc.sessionStoreScanDirty) != 0 {
			t.Fatalf("recovered save left dirty: catalog=%v scan=%v", svc.sessionCatalogDirty, svc.sessionStoreScanDirty)
		}
		svc.closeSessionCatalogWriter()
		if entry := loadCatalogTestEntries(t, catalogPath)["ses_new"]; entry == nil {
			t.Fatalf("recovered catalog missing new entry: %#v", entry)
		}
	})
}

func TestPersistedStoreScanMetadataSanitizedNoSecrets(t *testing.T) {
	runtimeDir := t.TempDir()
	isolatePersistTestEnv(t, runtimeDir)
	db := persistTestStorePath(runtimeDir, "buf-secret")
	if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := openSQLiteStoreCreate(db)
	if err != nil {
		t.Fatal(err)
	}
	longFirst := strings.Repeat("A", 300) + "SECRET_TAIL_TOKEN"
	err = withSQLiteTx(store, func(tx *sqliteStore) error {
		if err := tx.execSQL(`CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`); err != nil {
			return err
		}
		if err := tx.execSQL(`CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, data TEXT)`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO session_v2 VALUES ('ses_secret','Title control\x00newline\n','','build','{"id":"m","providerID":"p","variant":"h"}','/w/\x01dir',1,2)`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO session_message VALUES ('m1','ses_secret','user',1,?)`,
			`{"text":"`+longFirst+`"}`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO session_message VALUES ('m2','ses_secret','assistant',2,'{"text":"SECRET_MIDDLE_TOKEN"}')`); err != nil {
			return err
		}
		return tx.execSQL(`INSERT INTO session_message VALUES ('m3','ses_secret','assistant',3,'{"content":[{"type":"text","text":"public last"}]}')`)
	})
	store.close()
	if err != nil {
		t.Fatal(err)
	}
	svc := newPersistTestService(runtimeDir)
	svc.refreshSessionHistory()
	entry := svc.catalogEntryCopy("ses_secret")
	if entry == nil || entry.FirstMessage != strings.Repeat("A", 240) ||
		entry.LastMessage != "public last" || strings.ContainsAny(entry.Title, "\x00\n") ||
		strings.ContainsAny(entry.Work, "\x01") {
		t.Fatalf("sanitized catalog entry mismatch: %#v", entry)
	}
	svc.closeSessionCatalogWriter()

	catalogPath := svc.sessionCatalogPath()
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"SECRET_MIDDLE_TOKEN", "SECRET_TAIL_TOKEN"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("persisted catalog database leaked %q", secret)
		}
	}
	state := loadCatalogStateForTest(t, catalogPath)
	cached := state.StoreScans[db]
	if len(cached.sessions) != 1 || cached.sessions[0].SessionID != "ses_secret" {
		t.Fatalf("persisted scan sessions mismatch: %#v", cached.sessions)
	}
	info := cached.sessions[0]
	if info.FirstMessage != strings.Repeat("A", 240) || info.LastMessage != "public last" ||
		strings.ContainsAny(info.Title, "\x00\n") || strings.ContainsAny(info.Directory, "\x01") {
		t.Fatalf("persisted scan metadata not sanitized: %#v", info)
	}
}

func TestSessionCatalogWriterPersistsStoreScansInSameTransaction(t *testing.T) {
	runtimeDir := t.TempDir()
	isolatePersistTestEnv(t, runtimeDir)
	dbPath := persistTestStorePath(runtimeDir, "buf-tx")
	createCacheTestStore(t, dbPath, "Tx title")
	svc := newPersistTestService(runtimeDir)
	svc.ensureSessionCatalogLoaded()
	svc.catalogPut(catalogTestEntry("ses_manual", "Manual"))
	mustFlushCatalogForTest(t, svc)
	w := svc.sessionCatalogWriter
	if w == nil || w.db == nil || w.scanUpsert == nil || w.scanDel == nil || !w.initialized {
		t.Fatalf("writer scan statements not initialized: %+v", w)
	}
	dbHandle, upsert, del, scanUpsert, scanDel := w.db, w.upsert, w.del, w.scanUpsert, w.scanDel

	svc.refreshSessionHistory()
	mustFlushCatalogForTest(t, svc)
	if svc.sessionCatalogWriter != w || w.db != dbHandle || w.upsert != upsert || w.del != del ||
		w.scanUpsert != scanUpsert || w.scanDel != scanDel {
		t.Fatal("refresh reopened catalog writer or statements")
	}
	if len(svc.sessionCatalogDirty) != 0 || len(svc.sessionStoreScanDirty) != 0 {
		t.Fatalf("dirty left after refresh save: catalog=%v scan=%v",
			svc.sessionCatalogDirty, svc.sessionStoreScanDirty)
	}
	catalogPath := svc.sessionCatalogPath()
	state := loadCatalogStateForTest(t, catalogPath)
	beforeScan := state.StoreScans[dbPath]
	if len(beforeScan.sessions) != 1 || beforeScan.sessions[0].Title != "Tx title" {
		t.Fatalf("scan row missing after refresh: %#v", beforeScan)
	}

	// Force a scan-row update in the same save as an oversized catalog entry.
	// The transaction must roll back both and retain both dirty maps.
	changed := beforeScan
	changed.sessions = []storeSessionInfo{{SessionID: "ses_scan_rollback", Title: "Should roll back"}}
	svc.sessionStoreScanCache[dbPath] = changed
	svc.markStoreScanDirty(dbPath)
	svc.sessionCatalog["ses_huge"] = catalogTestEntry("ses_huge", "Huge")
	svc.sessionCatalog["ses_huge"].Title = strings.Repeat("x", 4*1024*1024+100)
	svc.markSessionCatalogDirty("ses_huge")
	if err := flushCatalogForTest(t, svc); err == nil {
		t.Fatal("oversized dual save unexpectedly succeeded")
	}
	if w := svc.sessionCatalogWriter; w != nil && w.db != nil {
		t.Fatalf("failed dual save left writer open: %+v", w)
	}
	if !svc.sessionCatalogDirty["ses_huge"] || !svc.sessionStoreScanDirty[dbPath] {
		t.Fatalf("failed dual save did not retain dirty: catalog=%v scan=%v",
			svc.sessionCatalogDirty, svc.sessionStoreScanDirty)
	}
	state = loadCatalogStateForTest(t, catalogPath)
	if got := state.StoreScans[dbPath]; len(got.sessions) != 1 || got.sessions[0].SessionID != "ses_one" {
		t.Fatalf("failed dual save committed scan row: %#v", got.sessions)
	}
	if state.Entries["ses_huge"] != nil {
		t.Fatalf("failed dual save committed oversized catalog entry: %#v", state.Entries["ses_huge"])
	}

	// Fix the oversized entry and retry: both catalog and scan rows commit.
	delete(svc.sessionCatalog, "ses_huge")
	delete(svc.sessionCatalogDirty, "ses_huge")
	mustFlushCatalogForTest(t, svc)
	if len(svc.sessionCatalogDirty) != 0 || len(svc.sessionStoreScanDirty) != 0 {
		t.Fatalf("retry save left dirty: catalog=%v scan=%v",
			svc.sessionCatalogDirty, svc.sessionStoreScanDirty)
	}
	state = loadCatalogStateForTest(t, catalogPath)
	if got := state.StoreScans[dbPath]; len(got.sessions) != 1 || got.sessions[0].SessionID != "ses_scan_rollback" {
		t.Fatalf("retry did not commit scan row update: %#v", got.sessions)
	}
	svc.closeSessionCatalogWriter()
}
