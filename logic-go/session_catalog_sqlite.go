//go:build cgo

package logic

/*
#include <sqlite3.h>
#include <stdlib.h>

static int trich_cat_bind_text(sqlite3_stmt *stmt, int idx, const char *s) {
	return sqlite3_bind_text(stmt, idx, s, -1, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const sessionCatalogSchema = "trich-code-session-catalog/v1"

const sessionCatalogTablesSQL = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (
  session_id TEXT PRIMARY KEY,
  entry TEXT NOT NULL
);`

const sessionCatalogUpsertSQL = `INSERT OR REPLACE INTO sessions(session_id,entry) VALUES(?,?)`

const sessionCatalogDeleteSQL = `DELETE FROM sessions WHERE session_id=?`

func sessionCatalogSQLiteLoad(path string) (map[string]*codeSessionCatalogEntry, bool) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || fi.Size() > 4*1024*1024 {
		return nil, false
	}
	db, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		return nil, false
	}
	defer db.close()
	schema, ok, err := db.queryScalarText("SELECT value FROM meta WHERE key='schema'")
	if err != nil || !ok || schema != sessionCatalogSchema {
		return nil, false
	}
	rows, err := db.queryRows("SELECT session_id, entry FROM sessions")
	if err != nil {
		return nil, false
	}
	out := map[string]*codeSessionCatalogEntry{}
	for _, row := range rows {
		var e codeSessionCatalogEntry
		if err := json.Unmarshal([]byte(row["entry"]), &e); err != nil {
			continue
		}
		if e.SessionID == "" || row["session_id"] != e.SessionID {
			continue
		}
		if len(e.Mounts) > 64 || len(e.MountRefs) > 64 {
			continue
		}
		out[e.SessionID] = sanitizeCatalogEntry(&e)
	}
	return out, true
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
	if w.upsert != nil {
		C.sqlite3_finalize(w.upsert)
		w.upsert = nil
	}
	if w.del != nil {
		C.sqlite3_finalize(w.del)
		w.del = nil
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
	if w.upsert != nil && w.del != nil {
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
	w.upsert = upsert
	w.del = del
	return nil
}

func (w *sessionCatalogSQLiteWriter) write(dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	return withSQLiteTx(w.db, func(tx *sqliteStore) error {
		if !w.initialized {
			for _, stmt := range strings.Split(sessionCatalogTablesSQL, ";") {
				if strings.TrimSpace(stmt) == "" {
					continue
				}
				if err := tx.execSQL(stmt); err != nil {
					return err
				}
			}
			if err := tx.execSQL("INSERT OR REPLACE INTO meta(key,value) VALUES(?,?)", "schema", sessionCatalogSchema); err != nil {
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
		return nil
	})
}

func (w *sessionCatalogSQLiteWriter) save(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	if len(dirty) == 0 {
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
	err := w.write(dirty, entries)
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
	if len(dirty) == 0 {
		return nil
	}
	var w sessionCatalogSQLiteWriter
	defer w.close()
	return w.save(path, dirty, entries)
}

func sessionCatalogTestRead(path string) (map[string]*codeSessionCatalogEntry, error) {
	entries, ok := sessionCatalogSQLiteLoad(path)
	if !ok {
		return nil, fmt.Errorf("session catalog unavailable")
	}
	return entries, nil
}
