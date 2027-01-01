//go:build cgo

package logic

/*
#include <sqlite3.h>
#include <stdlib.h>

static int trich_cat_bind_text(sqlite3_stmt *stmt, int idx, const char *s) {
	return sqlite3_bind_text(stmt, idx, s, -1, SQLITE_TRANSIENT);
}

static int trich_cat_bind_int(sqlite3_stmt *stmt, int idx, sqlite3_int64 v) {
	return sqlite3_bind_int64(stmt, idx, v);
}
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const sessionCatalogSchemaV1 = "trich-code-session-catalog/v1"
const sessionCatalogSchemaV2 = "trich-code-session-catalog/v2"
const sessionCatalogSchema = sessionCatalogSchemaV2

const sessionCatalogTablesSQL = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (
  session_id TEXT PRIMARY KEY,
  entry TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS store_scans (
  path TEXT PRIMARY KEY,
  db_exists INTEGER NOT NULL,
  db_dev TEXT NOT NULL,
  db_ino TEXT NOT NULL,
  db_size INTEGER NOT NULL,
  db_mtime_ns INTEGER NOT NULL,
  wal_exists INTEGER NOT NULL,
  wal_dev TEXT NOT NULL,
  wal_ino TEXT NOT NULL,
  wal_size INTEGER NOT NULL,
  wal_mtime_ns INTEGER NOT NULL,
  sessions TEXT NOT NULL
);`

const sessionCatalogUpsertSQL = `INSERT OR REPLACE INTO sessions(session_id,entry) VALUES(?,?)`

const sessionCatalogDeleteSQL = `DELETE FROM sessions WHERE session_id=?`

const sessionCatalogStoreScanUpsertSQL = `INSERT OR REPLACE INTO store_scans(path,db_exists,db_dev,db_ino,db_size,db_mtime_ns,wal_exists,wal_dev,wal_ino,wal_size,wal_mtime_ns,sessions) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`

const sessionCatalogStoreScanDeleteSQL = `DELETE FROM store_scans WHERE path=?`

func sessionCatalogSQLiteLoad(path string) (map[string]*codeSessionCatalogEntry, bool) {
	state, ok := sessionCatalogSQLiteLoadState(path)
	if !ok {
		return nil, false
	}
	return state.Entries, true
}

// sessionCatalogSQLiteLoadState strictly validates the owned 0600 catalog
// database, loads catalog v1/v2 entries, and (for v2) the bounded persisted
// per-store scan fingerprints/session metadata. v1 catalogs keep loading and
// migrate to v2 on the next save.
func sessionCatalogSQLiteLoadState(path string) (sessionCatalogSQLiteState, bool) {
	return sessionCatalogSQLiteLoadStateForCandidates(path, nil)
}

// sessionCatalogSQLiteLoadStateForCandidates is the refresh-path variant: when
// live is non-nil, store-scan session metadata is decoded only for candidate
// stores whose persisted file/WAL fingerprint matches the live fingerprint at
// load time. All other rows still load their fingerprints (so stale rows can be
// pruned and invalid fingerprints dropped) without JSON-decoding their sessions
// payloads. A nil live map preserves the full strict loader semantics used by
// catalog-only callers and tests.
func sessionCatalogSQLiteLoadStateForCandidates(path string, live map[string]openCodeStoreScanState) (sessionCatalogSQLiteState, bool) {
	var zero sessionCatalogSQLiteState
	fi, err := os.Lstat(path)
	if err != nil || validateSessionCatalogFileInfo(fi) != nil || fi.Size() > maxSessionCatalogSQLiteBytes {
		return zero, false
	}
	db, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		return zero, false
	}
	defer db.close()
	if fi2, err := os.Lstat(path); err != nil || validateSessionCatalogFileInfo(fi2) != nil || !os.SameFile(fi, fi2) {
		return zero, false
	}
	schema, ok, err := db.queryScalarText("SELECT value FROM meta WHERE key='schema'")
	if err != nil || !ok || (schema != sessionCatalogSchemaV1 && schema != sessionCatalogSchemaV2) {
		return zero, false
	}
	out := map[string]*codeSessionCatalogEntry{}
	err = db.queryDirect("SELECT session_id, entry FROM sessions", nil, false, func(sc *sqliteRowScanner) error {
		rawEntry := sc.Bytes(1)
		if len(rawEntry) == 0 || len(rawEntry) > 4*1024*1024 {
			return nil
		}
		var e codeSessionCatalogEntry
		if err := json.Unmarshal(rawEntry, &e); err != nil {
			return nil
		}
		if e.SessionID == "" || sc.Text(0) != e.SessionID {
			return nil
		}
		if len(e.Mounts) > 64 || len(e.MountRefs) > 64 {
			return nil
		}
		out[e.SessionID] = sanitizeCatalogEntry(&e)
		return nil
	})
	if err != nil {
		return zero, false
	}
	state := sessionCatalogSQLiteState{Entries: out}
	if schema == sessionCatalogSchemaV2 {
		scans, dropped, reset := sessionCatalogSQLiteLoadStoreScans(db, live)
		state.StoreScans = scans
		state.DroppedStoreScans = dropped
		state.ResetStoreScans = reset
	}
	return state, true
}

func sessionCatalogSQLiteCellInt(sc *sqliteRowScanner, col int) (int64, bool) {
	cell := sc.Cell(col)
	switch cell.Kind {
	case sqliteCellNull:
		return 0, false
	case sqliteCellInt:
		return cell.Int, true
	case sqliteCellFloat:
		return int64(cell.Float), true
	default:
		v, err := strconv.ParseInt(strings.TrimSpace(cell.Text), 10, 64)
		if err != nil {
			return 0, false
		}
		return v, true
	}
}

func sessionCatalogSQLiteCellUint(sc *sqliteRowScanner, col int) (uint64, bool) {
	cell := sc.Cell(col)
	raw := strings.TrimSpace(cell.Text)
	if cell.Kind == sqliteCellInt {
		if cell.Int < 0 {
			return 0, false
		}
		return uint64(cell.Int), true
	}
	if cell.Kind != sqliteCellText {
		return 0, false
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func sessionCatalogSQLiteValidStorePath(path string) bool {
	if path == "" || len(path) > 4096 || servicePathHasControl(path) {
		return false
	}
	return filepath.Clean(path) == path
}

func sessionCatalogSQLiteLoadStoreScans(db *sqliteStore, live map[string]openCodeStoreScanState) (map[string]sessionStoreScanCacheEntry, []string, bool) {
	out := map[string]sessionStoreScanCacheEntry{}
	dropped := []string{}
	reset := false
	sqlText := fmt.Sprintf(`SELECT path,db_exists,db_dev,db_ino,db_size,db_mtime_ns,wal_exists,wal_dev,wal_ino,wal_size,wal_mtime_ns,sessions FROM store_scans ORDER BY path LIMIT %d`,
		maxSessionStoreScanCacheEntries+1)
	count := 0
	err := db.queryDirect(sqlText, nil, false, func(sc *sqliteRowScanner) error {
		rawPath := sc.Text(0)
		count++
		if count > maxSessionStoreScanCacheEntries {
			reset = true
			if rawPath != "" {
				dropped = append(dropped, rawPath)
			}
			return nil
		}
		drop := func() {
			if rawPath != "" {
				dropped = append(dropped, rawPath)
			}
		}
		if !sessionCatalogSQLiteValidStorePath(rawPath) {
			drop()
			return nil
		}
		dbExists, ok := sessionCatalogSQLiteCellInt(sc, 1)
		if !ok || dbExists != 1 {
			drop()
			return nil
		}
		dbDev, ok := sessionCatalogSQLiteCellUint(sc, 2)
		if !ok {
			drop()
			return nil
		}
		dbIno, ok := sessionCatalogSQLiteCellUint(sc, 3)
		if !ok {
			drop()
			return nil
		}
		dbSize, ok := sessionCatalogSQLiteCellInt(sc, 4)
		if !ok {
			drop()
			return nil
		}
		dbMtime, ok := sessionCatalogSQLiteCellInt(sc, 5)
		if !ok {
			drop()
			return nil
		}
		walExists, ok := sessionCatalogSQLiteCellInt(sc, 6)
		if !ok || (walExists != 0 && walExists != 1) {
			drop()
			return nil
		}
		walDev, ok := sessionCatalogSQLiteCellUint(sc, 7)
		if !ok {
			drop()
			return nil
		}
		walIno, ok := sessionCatalogSQLiteCellUint(sc, 8)
		if !ok {
			drop()
			return nil
		}
		walSize, ok := sessionCatalogSQLiteCellInt(sc, 9)
		if !ok {
			drop()
			return nil
		}
		walMtime, ok := sessionCatalogSQLiteCellInt(sc, 10)
		if !ok {
			drop()
			return nil
		}
		state := openCodeStoreScanState{
			DB: storeFileScanState{
				Path: rawPath, Exists: true, Regular: true,
				Dev: dbDev, Ino: dbIno, Size: dbSize, MtimeNs: dbMtime,
			},
			WAL: storeFileScanState{
				Path: rawPath + "-wal", Exists: walExists == 1, Regular: walExists == 1,
				Dev: walDev, Ino: walIno, Size: walSize, MtimeNs: walMtime,
			},
		}
		decodeSessions := live == nil
		if live != nil {
			if liveState, ok := live[rawPath]; ok && liveState == state {
				decodeSessions = true
			}
		}
		var clean []storeSessionInfo
		if decodeSessions {
			rawSessions := sc.Bytes(11)
			if len(rawSessions) > maxSessionCatalogStoreScanBlobBytes {
				drop()
				return nil
			}
			var infos []storeSessionInfo
			if err := json.Unmarshal(rawSessions, &infos); err != nil || len(infos) > MaxCodeSessionList {
				drop()
				return nil
			}
			clean = make([]storeSessionInfo, 0, len(infos))
			seen := make(map[string]bool, len(infos))
			dirtySanitized := false
			for _, info := range infos {
				sanitized := sanitizeStoreSessionInfo(info)
				if sanitized != info {
					dirtySanitized = true
				}
				if sanitized.SessionID == "" || seen[sanitized.SessionID] {
					dirtySanitized = true
					continue
				}
				seen[sanitized.SessionID] = true
				clean = append(clean, sanitized)
				if len(clean) >= MaxCodeSessionList {
					dirtySanitized = dirtySanitized || len(infos) > len(clean)
					break
				}
			}
			if dirtySanitized {
				dropped = append(dropped, rawPath)
			}
		}
		out[rawPath] = sessionStoreScanCacheEntry{
			state:          state,
			sessions:       clean,
			sessionsLoaded: decodeSessions,
		}
		return nil
	})
	if err != nil {
		// Missing/malformed scan table (schema/migration invalid): keep catalog
		// entries and signal the next save to rebuild the store scan table.
		return nil, nil, true
	}
	return out, dropped, reset
}

// sessionCatalogSQLiteWriter keeps one validated owned catalog database open
// across saves for a context. Schema/meta initialization and statement
// preparation happen once per validated open; each save still commits its
// dirty upsert/delete batch in a single durable transaction. Any path change,
// replaced/unsafe path, or write failure closes and clears all handles and
// prepared statements so the next save starts from a freshly validated open.
type sessionCatalogSQLiteWriter struct {
	path        string
	db          *sqliteStore
	fileInfo    os.FileInfo
	upsert      *C.sqlite3_stmt
	del         *C.sqlite3_stmt
	scanUpsert  *C.sqlite3_stmt
	scanDel     *C.sqlite3_stmt
	initialized bool
}

func sessionCatalogPrepare(db *sqliteStore, sqlText string) (*C.sqlite3_stmt, error) {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(db.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return nil, fmt.Errorf("prepare failed")
	}
	return stmt, nil
}

func sessionCatalogBindText(stmt *C.sqlite3_stmt, idx int, s string) bool {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	return C.trich_cat_bind_text(stmt, C.int(idx), cs) == C.SQLITE_OK
}

func sessionCatalogBindInt(stmt *C.sqlite3_stmt, idx int, v int64) bool {
	return C.trich_cat_bind_int(stmt, C.int(idx), C.sqlite3_int64(v)) == C.SQLITE_OK
}

func sessionCatalogResetStmt(stmt *C.sqlite3_stmt) {
	if stmt == nil {
		return
	}
	C.sqlite3_reset(stmt)
	C.sqlite3_clear_bindings(stmt)
}

func validateSessionCatalogFileInfo(fi os.FileInfo) error {
	if fi == nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return fmt.Errorf("store is not a regular file")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("store is not owned by current user")
	}
	if fi.Mode().Perm()&0o077 != 0 || fi.Mode().Perm()&0o7000 != 0 {
		return fmt.Errorf("store has unsafe mode")
	}
	return nil
}

func (w *sessionCatalogSQLiteWriter) open(path string) error {
	w.close()
	preFi, preErr := os.Lstat(path)
	existed := preErr == nil
	db, err := openOwnedSQLite(path, true)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		db.close()
		return fmt.Errorf("store not accessible")
	}
	if err := validateSessionCatalogFileInfo(fi); err != nil {
		db.close()
		return err
	}
	if existed && !os.SameFile(preFi, fi) {
		db.close()
		return fmt.Errorf("store changed or unsafe")
	}
	w.path = path
	w.db = db
	w.fileInfo = fi
	return nil
}

func (w *sessionCatalogSQLiteWriter) validatePath() error {
	if w == nil || w.db == nil || w.path == "" {
		return fmt.Errorf("store not accessible")
	}
	fi, err := os.Lstat(w.path)
	if err != nil {
		return fmt.Errorf("store not accessible")
	}
	if err := validateSessionCatalogFileInfo(fi); err != nil {
		return err
	}
	if w.fileInfo == nil || !os.SameFile(w.fileInfo, fi) {
		return fmt.Errorf("store changed or unsafe")
	}
	return nil
}

func (w *sessionCatalogSQLiteWriter) resetStatements() {
	if w == nil {
		return
	}
	for _, stmt := range []**C.sqlite3_stmt{&w.upsert, &w.del, &w.scanUpsert, &w.scanDel} {
		if *stmt != nil {
			C.sqlite3_finalize(*stmt)
			*stmt = nil
		}
	}
}

func (w *sessionCatalogSQLiteWriter) close() {
	if w == nil {
		return
	}
	w.resetStatements()
	if w.db != nil {
		w.db.close()
		w.db = nil
	}
	w.path = ""
	w.fileInfo = nil
	w.initialized = false
}

func (w *sessionCatalogSQLiteWriter) prepareStatements() error {
	if w.upsert != nil && w.del != nil && w.scanUpsert != nil && w.scanDel != nil {
		return nil
	}
	w.resetStatements()
	upsert, err := sessionCatalogPrepare(w.db, sessionCatalogUpsertSQL)
	if err != nil {
		return err
	}
	del, err := sessionCatalogPrepare(w.db, sessionCatalogDeleteSQL)
	if err != nil {
		C.sqlite3_finalize(upsert)
		return err
	}
	scanUpsert, err := sessionCatalogPrepare(w.db, sessionCatalogStoreScanUpsertSQL)
	if err != nil {
		C.sqlite3_finalize(upsert)
		C.sqlite3_finalize(del)
		return err
	}
	scanDel, err := sessionCatalogPrepare(w.db, sessionCatalogStoreScanDeleteSQL)
	if err != nil {
		C.sqlite3_finalize(upsert)
		C.sqlite3_finalize(del)
		C.sqlite3_finalize(scanUpsert)
		return err
	}
	w.upsert = upsert
	w.del = del
	w.scanUpsert = scanUpsert
	w.scanDel = scanDel
	return nil
}

// initializeSchema creates/migrates the v2 tables on the first write of an
// open writer. v1 catalogs keep their sessions rows; invalid/unknown schemas
// and a requested scan-table reset drop stale catalog/scan tables first.
func (w *sessionCatalogSQLiteWriter) initializeSchema(tx *sqliteStore, scanReset bool) error {
	schema, _, err := tx.queryScalarText("SELECT value FROM meta WHERE key='schema'")
	if err != nil {
		schema = ""
	}
	valid := schema == sessionCatalogSchemaV1 || schema == sessionCatalogSchemaV2
	drop := func(table string) error {
		return tx.execSQL("DROP TABLE IF EXISTS " + table)
	}
	if !valid {
		for _, table := range []string{"store_scans", "sessions", "meta"} {
			if err := drop(table); err != nil {
				return err
			}
		}
	} else if schema == sessionCatalogSchemaV1 || scanReset {
		if err := drop("store_scans"); err != nil {
			return err
		}
	}
	for _, stmt := range strings.Split(sessionCatalogTablesSQL, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if err := tx.execSQL(stmt); err != nil {
			return err
		}
	}
	return tx.execSQL("INSERT OR REPLACE INTO meta(key,value) VALUES(?,?)", "schema", sessionCatalogSchema)
}

func sessionCatalogBoolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func (w *sessionCatalogSQLiteWriter) deleteStoreScan(path string) error {
	if !sessionCatalogBindText(w.scanDel, 1, path) {
		sessionCatalogResetStmt(w.scanDel)
		return fmt.Errorf("bind failed")
	}
	rc := C.sqlite3_step(w.scanDel)
	sessionCatalogResetStmt(w.scanDel)
	if rc != C.SQLITE_DONE {
		return fmt.Errorf("step failed")
	}
	return nil
}

func (w *sessionCatalogSQLiteWriter) upsertStoreScan(path string, entry sessionStoreScanCacheEntry) error {
	state := entry.state
	if !state.DB.Exists || !state.DB.Regular {
		return w.deleteStoreScan(path)
	}
	infos := sanitizeStoreSessionInfos(entry.sessions)
	data, err := json.Marshal(infos)
	if err != nil || len(data) > maxSessionCatalogStoreScanBlobBytes {
		return fmt.Errorf("store scan entry too large")
	}
	ok := sessionCatalogBindText(w.scanUpsert, 1, path) &&
		sessionCatalogBindInt(w.scanUpsert, 2, sessionCatalogBoolInt(state.DB.Exists)) &&
		sessionCatalogBindText(w.scanUpsert, 3, strconv.FormatUint(state.DB.Dev, 10)) &&
		sessionCatalogBindText(w.scanUpsert, 4, strconv.FormatUint(state.DB.Ino, 10)) &&
		sessionCatalogBindInt(w.scanUpsert, 5, state.DB.Size) &&
		sessionCatalogBindInt(w.scanUpsert, 6, state.DB.MtimeNs) &&
		sessionCatalogBindInt(w.scanUpsert, 7, sessionCatalogBoolInt(state.WAL.Exists)) &&
		sessionCatalogBindText(w.scanUpsert, 8, strconv.FormatUint(state.WAL.Dev, 10)) &&
		sessionCatalogBindText(w.scanUpsert, 9, strconv.FormatUint(state.WAL.Ino, 10)) &&
		sessionCatalogBindInt(w.scanUpsert, 10, state.WAL.Size) &&
		sessionCatalogBindInt(w.scanUpsert, 11, state.WAL.MtimeNs) &&
		sessionCatalogBindText(w.scanUpsert, 12, string(data))
	if !ok {
		sessionCatalogResetStmt(w.scanUpsert)
		return fmt.Errorf("bind failed")
	}
	rc := C.sqlite3_step(w.scanUpsert)
	sessionCatalogResetStmt(w.scanUpsert)
	if rc != C.SQLITE_DONE {
		return fmt.Errorf("step failed")
	}
	return nil
}

func (w *sessionCatalogSQLiteWriter) write(dirty map[string]bool, entries map[string]*codeSessionCatalogEntry, scanDirty map[string]bool, scans map[string]sessionStoreScanCacheEntry, scanReset bool) error {
	return withSQLiteTx(w.db, func(tx *sqliteStore) error {
		if !w.initialized {
			if err := w.initializeSchema(tx, scanReset); err != nil {
				return err
			}
		}
		if err := w.prepareStatements(); err != nil {
			return err
		}
		for sid := range dirty {
			if sid == "" {
				continue
			}
			e := entries[sid]
			if e == nil {
				if !sessionCatalogBindText(w.del, 1, sid) {
					sessionCatalogResetStmt(w.del)
					return fmt.Errorf("bind failed")
				}
				rc := C.sqlite3_step(w.del)
				sessionCatalogResetStmt(w.del)
				if rc != C.SQLITE_DONE {
					return fmt.Errorf("step failed")
				}
				continue
			}
			data, err := json.Marshal(e)
			if err != nil || len(data) > 4*1024*1024 {
				return fmt.Errorf("session catalog entry too large")
			}
			if !sessionCatalogBindText(w.upsert, 1, sid) ||
				!sessionCatalogBindText(w.upsert, 2, string(data)) {
				sessionCatalogResetStmt(w.upsert)
				return fmt.Errorf("bind failed")
			}
			rc := C.sqlite3_step(w.upsert)
			sessionCatalogResetStmt(w.upsert)
			if rc != C.SQLITE_DONE {
				return fmt.Errorf("step failed")
			}
		}
		if scanReset {
			for storePath, entry := range scans {
				if storePath == "" {
					continue
				}
				if err := w.upsertStoreScan(storePath, entry); err != nil {
					return err
				}
			}
			return nil
		}
		for storePath := range scanDirty {
			if storePath == "" {
				continue
			}
			entry, ok := scans[storePath]
			if !ok {
				if err := w.deleteStoreScan(storePath); err != nil {
					return err
				}
				continue
			}
			if err := w.upsertStoreScan(storePath, entry); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *sessionCatalogSQLiteWriter) save(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry, scanDirty map[string]bool, scans map[string]sessionStoreScanCacheEntry, scanReset bool) error {
	if len(dirty) == 0 && len(scanDirty) == 0 && !scanReset {
		return nil
	}
	if w.db == nil || w.path != path {
		if err := w.open(path); err != nil {
			w.close()
			return err
		}
	} else if err := w.validatePath(); err != nil {
		// Replaced/relocated path or no-longer-safe entry: drop the stale
		// handle and re-open through the full owned-file validation.
		w.close()
		if err := w.open(path); err != nil {
			w.close()
			return err
		}
	}
	err := w.write(dirty, entries, scanDirty, scans, scanReset)
	if err != nil {
		if w.db != nil {
			_ = w.db.execSQL("ROLLBACK")
		}
		w.close()
		return err
	}
	w.initialized = true
	return nil
}

func sessionCatalogSQLiteSave(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	return sessionCatalogSQLiteSaveState(path, dirty, entries, nil, nil, false)
}

func sessionCatalogSQLiteSaveState(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry, scanDirty map[string]bool, scans map[string]sessionStoreScanCacheEntry, scanReset bool) error {
	if len(dirty) == 0 && len(scanDirty) == 0 && !scanReset {
		return nil
	}
	var w sessionCatalogSQLiteWriter
	defer w.close()
	return w.save(path, dirty, entries, scanDirty, scans, scanReset)
}

func sessionCatalogTestRead(path string) (map[string]*codeSessionCatalogEntry, error) {
	entries, ok := sessionCatalogSQLiteLoad(path)
	if !ok {
		return nil, fmt.Errorf("session catalog unavailable")
	}
	return entries, nil
}
