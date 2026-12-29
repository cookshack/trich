//go:build cgo

package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const sessionCatalogSchema = "trich-code-session-catalog/v1"

const sessionCatalogTablesSQL = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (
  session_id TEXT PRIMARY KEY,
  entry TEXT NOT NULL
);`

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

func sessionCatalogSQLiteSave(path string, dirty map[string]bool, entries map[string]*codeSessionCatalogEntry) error {
	if len(dirty) == 0 {
		return nil
	}
	db, err := openOwnedSQLite(path, true)
	if err != nil {
		return err
	}
	defer db.close()
	return withSQLiteTx(db, func(tx *sqliteStore) error {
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
		for sid := range dirty {
			if sid == "" {
				continue
			}
			e := entries[sid]
			if e == nil {
				if err := tx.execSQL("DELETE FROM sessions WHERE session_id=?", sid); err != nil {
					return err
				}
				continue
			}
			data, err := json.Marshal(e)
			if err != nil || len(data) > 4*1024*1024 {
				return fmt.Errorf("session catalog entry too large")
			}
			if err := tx.execSQL("INSERT OR REPLACE INTO sessions(session_id,entry) VALUES(?,?)",
				sid, string(data)); err != nil {
				return err
			}
		}
		return nil
	})
}

func sessionCatalogTestRead(path string) (map[string]*codeSessionCatalogEntry, error) {
	entries, ok := sessionCatalogSQLiteLoad(path)
	if !ok {
		return nil, fmt.Errorf("session catalog unavailable")
	}
	return entries, nil
}
