//go:build cgo

package logic

import (
	"encoding/json"
	"os"
	"strings"
)

const symbolCacheTablesSQL = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS files (
  root_key TEXT NOT NULL,
  rel_path TEXT NOT NULL,
  entry TEXT NOT NULL,
  PRIMARY KEY (root_key, rel_path)
);`

func removeSymbolCacheFile(path string) int {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return 0
	}
	if os.Remove(path) == nil {
		return 1
	}
	return 0
}

// sqliteSymbolCacheLoad reads the per-context symbol cache database. Corrupt,
// oversized, or version-mismatched files are removed safely and rebuilt cold.
func sqliteSymbolCacheLoad(path string, roots []symbolRoot) (map[string]*indexFile, bool, int) {
	out := map[string]*indexFile{}
	fi, err := os.Lstat(path)
	if err != nil {
		return out, false, 0
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return out, false, 0
	}
	if fi.Size() > symbolIndexCacheMaxFileBytes {
		return out, false, removeSymbolCacheFile(path)
	}
	db, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		return out, false, removeSymbolCacheFile(path)
	}
	defer db.close()
	schema, ok1, err1 := db.queryScalarText("SELECT value FROM meta WHERE key='schema'")
	version, ok2, err2 := db.queryScalarText("SELECT value FROM meta WHERE key='version'")
	provider, ok3, err3 := db.queryScalarText("SELECT value FROM meta WHERE key='provider_version'")
	if err1 != nil || err2 != nil || err3 != nil || !ok1 || !ok2 || !ok3 ||
		schema != symbolIndexSchema || version != "1" || provider != symbolIndexProviderVersion {
		return out, false, removeSymbolCacheFile(path)
	}
	rows, err := db.queryRows("SELECT root_key, rel_path, entry FROM files")
	if err != nil {
		return out, false, removeSymbolCacheFile(path)
	}
	rootsByKey := make(map[string]symbolRoot, len(roots))
	for _, r := range roots {
		rootsByKey[symbolIndexRootKey(rootKeyCanon(r))] = r
	}
	for _, row := range rows {
		var ent indexFile
		if err := json.Unmarshal([]byte(row["entry"]), &ent); err != nil {
			continue
		}
		valid := validateCachedFileEntry(&ent, rootsByKey)
		if valid == nil {
			continue
		}
		if valid.RootKey != row["root_key"] || valid.RootRelPath != row["rel_path"] {
			continue
		}
		out[valid.RootKey+"\x00"+valid.RootRelPath] = valid
	}
	return out, true, 0
}

func sqliteSymbolCacheWrite(path string, dirty map[string]bool, files map[string]*indexFile) error {
	db, err := openOwnedSQLite(path, true)
	if err != nil {
		return err
	}
	defer db.close()
	return withSQLiteTx(db, func(tx *sqliteStore) error {
		for _, stmt := range strings.Split(symbolCacheTablesSQL, ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if err := tx.execSQL(stmt); err != nil {
				return err
			}
		}
		for key, val := range map[string]string{
			"schema": symbolIndexSchema, "version": "1",
			"provider_version": symbolIndexProviderVersion,
		} {
			if err := tx.execSQL("INSERT OR REPLACE INTO meta(key,value) VALUES(?,?)", key, val); err != nil {
				return err
			}
		}
		for key := range dirty {
			rootKey, rel, ok := strings.Cut(key, "\x00")
			if !ok {
				continue
			}
			f := files[key]
			if f == nil {
				if err := tx.execSQL("DELETE FROM files WHERE root_key=? AND rel_path=?", rootKey, rel); err != nil {
					return err
				}
				continue
			}
			data, err := json.Marshal(f)
			if err != nil || len(data) > symbolIndexCacheMaxFileBytes {
				return errOrTooLarge(err)
			}
			if err := tx.execSQL("INSERT OR REPLACE INTO files(root_key,rel_path,entry) VALUES(?,?,?)",
				rootKey, rel, string(data)); err != nil {
				return err
			}
		}
		return nil
	})
}

// symbolCacheTestRead returns the cache metadata and entries for tests without
// requiring tests to import cgo helpers directly.
func symbolCacheTestRead(path string) (string, string, string, []*indexFile, error) {
	db, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		return "", "", "", nil, err
	}
	defer db.close()
	schema, _, _ := db.queryScalarText("SELECT value FROM meta WHERE key='schema'")
	version, _, _ := db.queryScalarText("SELECT value FROM meta WHERE key='version'")
	provider, _, _ := db.queryScalarText("SELECT value FROM meta WHERE key='provider_version'")
	rows, err := db.queryRows("SELECT entry FROM files ORDER BY root_key, rel_path")
	if err != nil {
		return schema, version, provider, nil, err
	}
	entries := make([]*indexFile, 0, len(rows))
	for _, row := range rows {
		var ent indexFile
		if err := json.Unmarshal([]byte(row["entry"]), &ent); err != nil {
			return schema, version, provider, nil, err
		}
		entries = append(entries, &ent)
	}
	return schema, version, provider, entries, nil
}

func symbolCacheTestSetVersion(path, version string) error {
	db, err := openOwnedSQLite(path, true)
	if err != nil {
		return err
	}
	defer db.close()
	if err := db.execSQL("CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)"); err != nil {
		return err
	}
	if err := db.execSQL("CREATE TABLE IF NOT EXISTS files (root_key TEXT NOT NULL, rel_path TEXT NOT NULL, entry TEXT NOT NULL, PRIMARY KEY(root_key, rel_path))"); err != nil {
		return err
	}
	rows := [][2]string{
		{"schema", symbolIndexSchema}, {"version", version},
		{"provider_version", symbolIndexProviderVersion},
	}
	for _, kv := range rows {
		if err := db.execSQL("INSERT OR REPLACE INTO meta(key,value) VALUES(?,?)", kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func errOrTooLarge(err error) error {
	if err != nil {
		return err
	}
	return errSymbolCacheTooLarge
}

var errSymbolCacheTooLarge = &symbolCacheError{"symbol cache entry too large"}

type symbolCacheError struct{ msg string }

func (e *symbolCacheError) Error() string { return e.msg }
