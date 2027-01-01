//go:build cgo

package logic

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLegacyDB(t *testing.T, path string, fn func(*sqliteStore)) {
	t.Helper()
	db, err := openSQLiteStoreCreate(path)
	if err != nil {
		t.Fatalf("open legacy sqlite: %v", err)
	}
	defer db.close()
	if err := db.legacyExec("PRAGMA journal_mode=DELETE"); err != nil {
		t.Fatalf("journal mode: %v", err)
	}
	// Seed DDL/rows in one transaction so fixture setup pays one SQLite commit
	// instead of one per statement.
	if err := db.execSQL("BEGIN"); err != nil {
		t.Fatalf("begin legacy seed: %v", err)
	}
	fn(db)
	if err := db.execSQL("COMMIT"); err != nil {
		t.Fatalf("commit legacy seed: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod legacy db: %v", err)
	}
}

func execLegacySQL(t *testing.T, db *sqliteStore, query string, bind ...string) {
	t.Helper()
	if err := db.execSQL(query, bind...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func seedLegacyProfileDB(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, LegacyProfileDBFilename)
	writeLegacyDB(t, dbPath, func(db *sqliteStore) {
		execLegacySQL(t, db, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		execLegacySQL(t, db, `CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL, extra TEXT)`)
		execLegacySQL(t, db, `CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		execLegacySQL(t, db, `CREATE TABLE window (id INTEGER PRIMARY KEY CHECK (id = 1), width INTEGER NOT NULL, height INTEGER NOT NULL, maximized INTEGER NOT NULL, fullscreen INTEGER NOT NULL, bounds TEXT, extra TEXT)`)
		execLegacySQL(t, db, `CREATE TABLE urls (id INTEGER PRIMARY KEY, url TEXT NOT NULL UNIQUE, title TEXT)`)
		execLegacySQL(t, db, `CREATE TABLE hidden_blobs (id INTEGER PRIMARY KEY, data BLOB)`)
		execLegacySQL(t, db, `INSERT INTO meta(key,value) VALUES (?,?)`, "schema_version", "1")
		execLegacySQL(t, db, `INSERT INTO meta(key,value) VALUES (?,?)`, "profile_name", name)
		execLegacySQL(t, db, `INSERT INTO meta(key,value) VALUES (?,?)`, "custom_meta", "keep-me")
		execLegacySQL(t, db, `INSERT INTO opt(key,value,extra) VALUES (?,?,?)`, "core.fontSize", "18", "extra-col-"+name)
		execLegacySQL(t, db, `INSERT INTO opt(key,value,extra) VALUES (?,?,?)`, "code.mounts.extra", `[{"path":"~/src","value":0},{"path":"/mnt/ro","ro":1}]`, "extra-mounts")
		execLegacySQL(t, db, `INSERT INTO opt(key,value,extra) VALUES (?,?,?)`, "nested.option", `{"z":1,"a":[true,null,"x"]}`, "")
		execLegacySQL(t, db, `INSERT INTO state(key,value) VALUES (?,?)`, "selection", `{"line":4,"col":2}`)
		execLegacySQL(t, db, `INSERT INTO window(id,width,height,maximized,fullscreen,bounds) VALUES (1,1280,800,1,0,?)`, `{"x":-10,"y":20,"width":1280,"height":800}`)
		execLegacySQL(t, db, `INSERT INTO urls(id,url,title) VALUES (1,?,?)`, "https://example.invalid/x", "Example")
		execLegacySQL(t, db, `INSERT INTO hidden_blobs(id,data) VALUES (1,x'00ff')`)
	})
	return dbPath
}

func seedLegacyGlobalDB(t *testing.T, root string) string {
	t.Helper()
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(root, LegacyGlobalDBFilename)
	writeLegacyDB(t, dbPath, func(db *sqliteStore) {
		execLegacySQL(t, db, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		execLegacySQL(t, db, `CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		execLegacySQL(t, db, `CREATE TABLE hidden_global (id INTEGER PRIMARY KEY, data TEXT)`)
		execLegacySQL(t, db, `INSERT INTO meta(key,value) VALUES (?,?)`, "schema_version", "1")
		execLegacySQL(t, db, `INSERT INTO meta(key,value) VALUES (?,?)`, "scope", "global")
		execLegacySQL(t, db, `INSERT INTO meta(key,value) VALUES (?,?)`, "global_meta", "keep")
		execLegacySQL(t, db, `INSERT INTO opt(key,value) VALUES (?,?)`, "core.fontSize", "17")
		execLegacySQL(t, db, `INSERT INTO opt(key,value) VALUES (?,?)`, "global.only", `{"from":"global"}`)
		execLegacySQL(t, db, `INSERT INTO hidden_global(id,data) VALUES (1,?)`, "global-hidden")
	})
	return dbPath
}

func TestMigrateProfileStoreLossless(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "Main")
	dbPath := seedLegacyProfileDB(t, dir, "Main")
	original, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	res, err := MigrateProfileDir(dir, "Main")
	if err != nil {
		t.Fatalf("MigrateProfileDir: %v", err)
	}
	if res.Status != "migrated" || res.Scope != "profile" || res.Profile != "Main" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Path != filepath.Join(dir, ProfileStoreProfileFilename) || res.Backup != filepath.Join(dir, LegacyProfileDBFilename+LegacyBackupSuffix) {
		t.Fatalf("unexpected paths: %+v", res)
	}
	if res.Counts.Opt != 3 || res.Counts.State != 1 || !res.Counts.Window || res.Counts.LegacyTables != 2 {
		t.Fatalf("unexpected counts: %+v", res.Counts)
	}
	if _, err := os.Stat(filepath.Join(dir, LegacyProfileDBFilename)); !os.IsNotExist(err) {
		t.Fatalf("legacy db still active: %v", err)
	}
	backupBytes, err := os.ReadFile(res.Backup)
	if err != nil || !bytes.Equal(original, backupBytes) {
		t.Fatalf("backup bytes mismatch err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ProfileStoreProfileFilename) + StoreLockSuffix); !os.IsNotExist(err) {
		t.Fatalf("migration left lock: %v", err)
	}
	fi, err := os.Stat(res.Path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("profile.json mode=%v err=%v", fi.Mode().Perm(), err)
	}
	doc, err := ReadProfileStore(dir, "Main")
	if err != nil || doc == nil {
		t.Fatalf("ReadProfileStore doc=%v err=%v", doc, err)
	}
	if doc.Meta["schema_version"] != "1" || doc.Meta["profile_name"] != "Main" || doc.Meta["custom_meta"] != "keep-me" {
		t.Fatalf("meta mismatch: %#v", doc.Meta)
	}
	if string(doc.Opt["core.fontSize"]) != "18" {
		t.Fatalf("opt fontSize = %s", doc.Opt["core.fontSize"])
	}
	if string(doc.State["selection"]) != `{"col":2,"line":4}` {
		t.Fatalf("state selection = %s", doc.State["selection"])
	}
	if doc.Window == nil || doc.Window.Width != 1280 || doc.Window.Height != 800 || !doc.Window.Maximized || doc.Window.Fullscreen || doc.Window.Bounds == nil || doc.Window.Bounds.X != -10 {
		t.Fatalf("window mismatch: %#v", doc.Window)
	}
	var legacy map[string]any
	if err := json.Unmarshal(doc.Legacy, &legacy); err != nil {
		t.Fatalf("legacy json: %v", err)
	}
	tables, ok := legacy["tables"].(map[string]any)
	if !ok {
		t.Fatalf("legacy tables missing: %#v", legacy)
	}
	urls, ok := tables["urls"].(map[string]any)
	if !ok {
		t.Fatalf("urls table missing")
	}
	rows, ok := urls["rows"].([]any)
	if !ok || len(rows) != 1 || rows[0].(map[string]any)["url"] != "https://example.invalid/x" {
		t.Fatalf("urls rows mismatch: %#v", urls["rows"])
	}
	blobs := tables["hidden_blobs"].(map[string]any)
	blobRows := blobs["rows"].([]any)
	blobData := blobRows[0].(map[string]any)["data"].(map[string]any)["base64"]
	if blobData != "AP8=" {
		t.Fatalf("blob base64 = %v", blobData)
	}
	coreExtra, ok := legacy["core_extra"].(map[string]any)
	if !ok || coreExtra["opt"] == nil || coreExtra["window"] == nil {
		t.Fatalf("core_extra missing: %#v", legacy["core_extra"])
	}

	hashBytes, _ := os.ReadFile(res.Path)
	before, _ := os.Stat(res.Path)
	again, err := MigrateProfileDir(dir, "Main")
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if again.Status != "already_migrated" || !again.HasBackup || again.Backup != res.Backup {
		t.Fatalf("rerun result: %+v", again)
	}
	if again.Counts.Opt != 3 || again.Counts.State != 1 || !again.Counts.Window {
		t.Fatalf("rerun counts: %+v", again.Counts)
	}
	afterBytes, _ := os.ReadFile(res.Path)
	after, _ := os.Stat(res.Path)
	if !bytes.Equal(hashBytes, afterBytes) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("rerun rewrote profile.json")
	}
	if _, err := os.Stat(res.Backup); err != nil {
		t.Fatalf("rerun removed backup: %v", err)
	}
	if line := MigrationLine(res); !strings.HasPrefix(line, "migrated profile Main -> ") {
		t.Fatalf("line = %q", line)
	}
	if line := MigrationLine(again); line != "profile Main already migrated: "+res.Path {
		t.Fatalf("already line = %q", line)
	}
}

func TestMigrateGlobalStoreLossless(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	root := filepath.Join(base, "trich")
	dbPath := seedLegacyGlobalDB(t, root)
	storePath := filepath.Join(root, ProfileStoreGlobalFilename)
	res, err := MigrateGlobalStore(storePath)
	if err != nil {
		t.Fatalf("MigrateGlobalStore: %v", err)
	}
	if res.Status != "migrated" || res.Scope != "global" || res.Profile != "" {
		t.Fatalf("result: %+v", res)
	}
	if res.Counts.Opt != 2 || res.Counts.State != 0 || res.Counts.Window || res.Counts.LegacyTables != 1 {
		t.Fatalf("counts: %+v", res.Counts)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("global.db still active: %v", err)
	}
	if _, err := os.Stat(res.Backup); err != nil {
		t.Fatalf("global backup missing: %v", err)
	}
	doc, err := ReadGlobalStore(storePath)
	if err != nil || doc == nil {
		t.Fatalf("ReadGlobalStore doc=%v err=%v", doc, err)
	}
	if doc.Meta["schema_version"] != "1" || doc.Meta["scope"] != "global" || doc.Meta["global_meta"] != "keep" {
		t.Fatalf("global meta: %#v", doc.Meta)
	}
	if string(doc.Opt["global.only"]) != `{"from":"global"}` {
		t.Fatalf("global opt = %s", doc.Opt["global.only"])
	}
	var legacy map[string]any
	if err := json.Unmarshal(doc.Legacy, &legacy); err != nil {
		t.Fatalf("legacy: %v", err)
	}
	if legacy["tables"].(map[string]any)["hidden_global"] == nil {
		t.Fatalf("hidden_global missing")
	}
	again, err := MigrateGlobalStore(storePath)
	if err != nil || again.Status != "already_migrated" || !again.HasBackup {
		t.Fatalf("global rerun: %+v err=%v", again, err)
	}
	if line := MigrationLine(res); !strings.HasPrefix(line, "migrated global store -> ") {
		t.Fatalf("line = %q", line)
	}
}

func TestMigrateProfileRefusals(t *testing.T) {
	t.Parallel()
	base := t.TempDir()

	t.Run("corrupt", func(t *testing.T) {
		dir := filepath.Join(base, "corrupt")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(dir, 0o700)
		dbPath := filepath.Join(dir, LegacyProfileDBFilename)
		secret := "CORRUPT_LEGACY_SECRET_91"
		if err := os.WriteFile(dbPath, []byte("not sqlite "+secret), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "corrupt or unreadable") {
			t.Fatalf("err = %v", err)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("corrupt error leaked content: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, ProfileStoreProfileFilename)); !os.IsNotExist(err) {
			t.Fatalf("json created on refusal")
		}
	})

	badSeed := func(t *testing.T, dir, version, profileName, optValue string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(dir, 0o700)
		writeLegacyDB(t, filepath.Join(dir, LegacyProfileDBFilename), func(db *sqliteStore) {
			execLegacySQL(t, db, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
			execLegacySQL(t, db, `CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
			execLegacySQL(t, db, `CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
			execLegacySQL(t, db, `CREATE TABLE window (id INTEGER PRIMARY KEY, width INTEGER NOT NULL, height INTEGER NOT NULL, maximized INTEGER NOT NULL, fullscreen INTEGER NOT NULL, bounds TEXT)`)
			execLegacySQL(t, db, `INSERT INTO meta VALUES (?,?)`, "schema_version", version)
			execLegacySQL(t, db, `INSERT INTO meta VALUES (?,?)`, "profile_name", profileName)
			execLegacySQL(t, db, `INSERT INTO opt VALUES (?,?)`, "keep", optValue)
		})
	}

	for _, tc := range []struct {
		name     string
		version  string
		profile  string
		optValue string
		want     string
	}{
		{"version", "2", "Main", "1", "unsupported schema version"},
		{"profile", "1", "Other", "1", "different profile"},
		{"json", "1", "Main", "{bad", "invalid stored JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(base, "bad-"+tc.name)
			badSeed(t, dir, tc.version, tc.profile, tc.optValue)
			_, err := MigrateProfileDir(dir, "Main")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v want %q", err, tc.want)
			}
			if _, err := os.Stat(filepath.Join(dir, ProfileStoreProfileFilename)); !os.IsNotExist(err) {
				t.Fatalf("json created")
			}
			if _, err := os.Stat(filepath.Join(dir, LegacyProfileDBFilename)); err != nil {
				t.Fatalf("db removed: %v", err)
			}
		})
	}

	t.Run("sidecar", func(t *testing.T) {
		dir := filepath.Join(base, "sidecar")
		badSeed(t, dir, "1", "Main", "1")
		wal := filepath.Join(dir, LegacyProfileDBFilename+"-wal")
		if err := os.WriteFile(wal, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "sidecar") {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, ProfileStoreProfileFilename)); !os.IsNotExist(err) {
			t.Fatalf("json created")
		}
	})

	t.Run("symlink", func(t *testing.T) {
		dir := filepath.Join(base, "symlink")
		src := filepath.Join(base, "symlink-src")
		badSeed(t, src, "1", "Main", "1")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(dir, 0o700)
		target := filepath.Join(src, LegacyProfileDBFilename)
		if err := os.Symlink(target, filepath.Join(dir, LegacyProfileDBFilename)); err != nil {
			t.Fatal(err)
		}
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("err = %v", err)
		}
		if fi, lerr := os.Lstat(filepath.Join(dir, LegacyProfileDBFilename)); lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("symlink altered: %v", lerr)
		}
	})

	t.Run("writable db", func(t *testing.T) {
		dir := filepath.Join(base, "mode")
		badSeed(t, dir, "1", "Main", "1")
		dbPath := filepath.Join(dir, LegacyProfileDBFilename)
		if err := os.Chmod(dbPath, 0o666); err != nil {
			t.Fatal(err)
		}
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "writable") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("unsafe dir", func(t *testing.T) {
		dir := filepath.Join(base, "unsafe")
		badSeed(t, dir, "1", "Main", "1")
		if err := os.Chmod(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		_, err := MigrateProfileDir(dir, "Main")
		_ = os.Chmod(dir, 0o700)
		if err == nil || !strings.Contains(err.Error(), "writable") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("backup conflict", func(t *testing.T) {
		dir := filepath.Join(base, "backup")
		badSeed(t, dir, "1", "Main", "1")
		backup := filepath.Join(dir, LegacyProfileDBFilename+LegacyBackupSuffix)
		if err := os.WriteFile(backup, []byte("existing backup"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "backup path already exists") {
			t.Fatalf("err = %v", err)
		}
		data, _ := os.ReadFile(backup)
		if string(data) != "existing backup" {
			t.Fatalf("backup overwritten: %q", data)
		}
		if _, err := os.Stat(filepath.Join(dir, ProfileStoreProfileFilename)); !os.IsNotExist(err) {
			t.Fatalf("json created")
		}
	})

	t.Run("existing corrupt json", func(t *testing.T) {
		dir := filepath.Join(base, "existing")
		badSeed(t, dir, "1", "Main", "1")
		storePath := filepath.Join(dir, ProfileStoreProfileFilename)
		if err := os.WriteFile(storePath, []byte("{bad existing json"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "corrupt or invalid") {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, LegacyProfileDBFilename)); err != nil {
			t.Fatalf("legacy db removed: %v", err)
		}
		data, _ := os.ReadFile(storePath)
		if string(data) != "{bad existing json" {
			t.Fatalf("corrupt json changed: %q", data)
		}
	})

	t.Run("outside store bounds", func(t *testing.T) {
		dir := filepath.Join(base, "bounds")
		bigValue := `"` + strings.Repeat("x", ProfileStoreMaxString+1) + `"`
		badSeed(t, dir, "1", "Main", bigValue)
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "outside store bounds") {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, ProfileStoreProfileFilename)); !os.IsNotExist(err) {
			t.Fatalf("json created")
		}
	})

	t.Run("empty tree", func(t *testing.T) {
		root := filepath.Join(base, "empty")
		res, err := MigrateProfileStore(root, "Main")
		if err != nil || res.Status != "absent" {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if _, err := os.Stat(root); !os.IsNotExist(err) {
			t.Fatalf("absent migration created dir: %v", err)
		}
		if res.Map()["backup"] != nil {
			t.Fatalf("absent result has backup/counts: %#v", res.Map())
		}
		globalRes, err := MigrateGlobalStore(filepath.Join(root, ProfileStoreGlobalFilename))
		if err != nil || globalRes.Status != "absent" {
			t.Fatalf("global res=%+v err=%v", globalRes, err)
		}
	})
}

func TestMigrateWindowValidation(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	seed := func(t *testing.T, dir, bounds string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(dir, 0o700)
		writeLegacyDB(t, filepath.Join(dir, LegacyProfileDBFilename), func(db *sqliteStore) {
			execLegacySQL(t, db, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
			execLegacySQL(t, db, `CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
			execLegacySQL(t, db, `CREATE TABLE window (id INTEGER PRIMARY KEY, width INTEGER NOT NULL, height INTEGER NOT NULL, maximized INTEGER NOT NULL, fullscreen INTEGER NOT NULL, bounds TEXT)`)
			execLegacySQL(t, db, `INSERT INTO meta VALUES (?,?)`, "schema_version", "1")
			execLegacySQL(t, db, `INSERT INTO meta VALUES (?,?)`, "profile_name", "Main")
			execLegacySQL(t, db, `INSERT INTO window VALUES (1,1280,800,1,0,?)`, bounds)
		})
	}
	t.Run("bad bounds shape", func(t *testing.T) {
		dir := filepath.Join(base, "shape")
		seed(t, dir, `{"x":1}`)
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "window state is invalid") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("bad bounds json", func(t *testing.T) {
		dir := filepath.Join(base, "json")
		seed(t, dir, `{bad`)
		_, err := MigrateProfileDir(dir, "Main")
		if err == nil || !strings.Contains(err.Error(), "invalid stored JSON") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestMigrateAllStoresAndLines(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	root := filepath.Join(base, "profile")
	mainDB := seedLegacyProfileDB(t, filepath.Join(root, "Main"), "Main")
	workDB := seedLegacyProfileDB(t, filepath.Join(root, "Work"), "Work")
	lowerDir := filepath.Join(root, "lower")
	if err := os.MkdirAll(lowerDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(lowerDir, 0o700)
	writeLegacyDB(t, filepath.Join(lowerDir, LegacyProfileDBFilename), func(db *sqliteStore) {
		execLegacySQL(t, db, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		execLegacySQL(t, db, `CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	})
	linkTarget := filepath.Join(base, "link-target")
	seedLegacyGlobalDB(t, linkTarget)
	if err := os.Symlink(linkTarget, filepath.Join(root, "Link")); err != nil {
		t.Fatal(err)
	}
	globalRoot := filepath.Join(base, "trich")
	seedLegacyGlobalDB(t, globalRoot)
	globalStore := filepath.Join(globalRoot, ProfileStoreGlobalFilename)
	results, err := MigrateAllStores(root, globalStore)
	if err != nil {
		t.Fatalf("MigrateAllStores: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("results len=%d %+v", len(results), results)
	}
	if results[0].Profile != "Main" || results[0].Status != "migrated" {
		t.Fatalf("results[0]=%+v", results[0])
	}
	if results[1].Profile != "Work" || results[1].Status != "migrated" {
		t.Fatalf("results[1]=%+v", results[1])
	}
	if results[2].Scope != "global" || results[2].Status != "migrated" {
		t.Fatalf("results[2]=%+v", results[2])
	}
	for _, path := range []string{mainDB, workDB} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("legacy db still active: %s", path)
		}
	}
	if line := MigrationLine(MigrationResult{Status: "absent", Scope: "global"}); line != "global store absent (no global.db found)" {
		t.Fatalf("global absent line = %q", line)
	}
	if line := MigrationLine(MigrationResult{Status: "absent", Scope: "profile", Profile: "Main"}); line != "profile Main absent (no legacy profile.db found)" {
		t.Fatalf("profile absent line = %q", line)
	}
	if line := MigrationLine(MigrationResult{Status: "already_migrated", Scope: "global", Path: "/x/global.json"}); line != "global store already migrated: /x/global.json" {
		t.Fatalf("global already line = %q", line)
	}
}

func TestMigrateProfileCoreExtraAndTableSql(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "Main")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dir, 0o700)
	writeLegacyDB(t, filepath.Join(dir, LegacyProfileDBFilename), func(db *sqliteStore) {
		execLegacySQL(t, db, `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		execLegacySQL(t, db, `CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL, Extra TEXT)`)
		execLegacySQL(t, db, `CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		execLegacySQL(t, db, `CREATE TABLE prompts (id INTEGER PRIMARY KEY, text TEXT NOT NULL)`)
		execLegacySQL(t, db, `INSERT INTO meta VALUES (?,?)`, "schema_version", "1")
		execLegacySQL(t, db, `INSERT INTO opt(key,value,Extra) VALUES (?,?,?)`, "a", "1", "x")
		execLegacySQL(t, db, `INSERT INTO prompts(id,text) VALUES (1,?)`, "hello")
	})
	res, err := MigrateProfileDir(dir, "Main")
	if err != nil || res.Counts.Opt != 1 || res.Counts.LegacyTables != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	doc, err := ReadProfileStore(dir, "Main")
	if err != nil || doc == nil {
		t.Fatal(err)
	}
	var legacy map[string]any
	if err := json.Unmarshal(doc.Legacy, &legacy); err != nil {
		t.Fatal(err)
	}
	prompts := legacy["tables"].(map[string]any)["prompts"].(map[string]any)
	if prompts["sql"] == "" {
		t.Fatalf("prompts sql not preserved: %#v", prompts)
	}
	if _, ok := legacy["core_extra"].(map[string]any)["opt"]; !ok {
		t.Fatalf("extra column opt not preserved: %#v", legacy["core_extra"])
	}
}
