package logic

// Native Go port of bin/trich-profile-migrate.mjs (lossless, idempotent
// migration from legacy SQLite profile.db/global.db to the versioned JSON
// profile.json/global.json store). The SQLite reader itself is provided by
// profile_migrate_sqlite.go (cgo libsqlite3 via sqlite_store.go); CGO_ENABLED=0
// builds compile with a refusing stub instead of invoking any Node process.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

type legacySQLiteCellKind int

const (
	legacyCellNull legacySQLiteCellKind = iota
	legacyCellInt
	legacyCellFloat
	legacyCellText
	legacyCellBlob
)

type legacySQLiteCell struct {
	Kind  legacySQLiteCellKind
	Int   int64
	Float float64
	Text  string
	Blob  []byte
}

type legacySQLiteDatabase struct {
	Meta             map[string]string
	Opt              map[string]json.RawMessage
	State            map[string]json.RawMessage
	Window           *StoreWindow
	Legacy           map[string]any
	LegacyTableCount int
}

type MigrationCounts struct {
	Opt          int
	State        int
	Window       bool
	LegacyTables int
}

type MigrationResult struct {
	Status    string
	Scope     string
	Profile   string
	Path      string
	Legacy    string
	Backup    string
	HasBackup bool
	Counts    MigrationCounts
	HasCounts bool
}

// Map returns the CLI/JSON summary object shape matching the Node migrator
// (paths/counts only; never option values).
func (r MigrationResult) Map() map[string]any {
	out := map[string]any{
		"status": r.Status,
		"scope":  r.Scope,
		"path":   r.Path,
		"legacy": r.Legacy,
	}
	if r.Scope == "profile" {
		out["profile"] = r.Profile
	}
	if r.Status != "absent" {
		if r.HasBackup {
			out["backup"] = r.Backup
		} else {
			out["backup"] = nil
		}
		counts := map[string]any{
			"opt":    r.Counts.Opt,
			"state":  r.Counts.State,
			"window": r.Counts.Window,
		}
		if r.Status == "migrated" {
			counts["legacy_tables"] = r.Counts.LegacyTables
		}
		out["counts"] = counts
	}
	return out
}

func MigrationLine(r MigrationResult) string {
	if r.Scope == "global" {
		if r.Status == "migrated" {
			return "migrated global store -> " + r.Path + " (backup " + r.Backup + ")"
		}
		if r.Status == "already_migrated" {
			return "global store already migrated: " + r.Path
		}
		return "global store absent (no global.db found)"
	}
	if r.Status == "migrated" {
		return "migrated profile " + r.Profile + " -> " + r.Path + " (backup " + r.Backup + ")"
	}
	if r.Status == "already_migrated" {
		return "profile " + r.Profile + " already migrated: " + r.Path
	}
	return "profile " + r.Profile + " absent (no legacy profile.db found)"
}

func migrationLabel(scope string) string {
	if scope == "global" {
		return "global option store"
	}
	return "profile database"
}

func migrationAbsent(scope, profile, storePath, legacyPath string) MigrationResult {
	return MigrationResult{
		Status:  "absent",
		Scope:   scope,
		Profile: profile,
		Path:    storePath,
		Legacy:  legacyPath,
	}
}

func validateLegacyDirGo(dir, scope string) (bool, error) {
	label := "profile directory"
	if scope == "global" {
		label = "global option store directory"
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("cannot inspect %s", label)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("%s must not be a symlink", label)
	}
	if !fi.IsDir() {
		return false, fmt.Errorf("%s must be a directory", label)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return false, fmt.Errorf("%s is not owned by the current user", label)
	}
	perm := fi.Mode().Perm()
	if perm&0o022 != 0 {
		if scope == "global" {
			return false, fmt.Errorf("%s permissions are unsafe (expected 0700)", label)
		}
		return false, fmt.Errorf("%s is group/other writable (refusing unsafe permissions)", label)
	}
	if scope == "global" && perm&0o077 != 0 {
		return false, fmt.Errorf("%s permissions are unsafe (expected 0700)", label)
	}
	return true, nil
}

func validateLegacyFileGo(path, scope, label string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot inspect legacy %s", label)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("legacy %s must not be a symlink", label)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("legacy %s must be a regular file", label)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("legacy %s is not owned by the current user", label)
	}
	perm := fi.Mode().Perm()
	if scope == "global" {
		if perm&0o077 != 0 {
			return nil, fmt.Errorf("legacy %s permissions are unsafe (expected 0600)", label)
		}
	} else if perm&0o022 != 0 {
		return nil, fmt.Errorf("legacy %s is group/other writable (refusing unsafe permissions)", label)
	}
	return fi, nil
}

func assertLegacyNoSidecarsGo(dir, scope string) error {
	names := []string{"profile.db-wal", "profile.db-shm", "profile.db-journal"}
	label := "profile database"
	if scope == "global" {
		names = []string{"global.db-wal", "global.db-shm", "global.db-journal"}
		label = "global option store"
	}
	for _, name := range names {
		_, err := os.Lstat(filepath.Join(dir, name))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("cannot inspect legacy %s sidecar files", label)
		}
		return fmt.Errorf("legacy %s is busy or incomplete (SQLite sidecar files present)", label)
	}
	return nil
}

func lstatMaybeGo(path string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, errors.New("cannot inspect legacy store")
	}
	return fi, nil
}

func migrationBackupExistsStat(backupPath string) bool {
	_, err := os.Stat(backupPath)
	return err == nil
}

func migrationBackupExistsLstat(backupPath string) bool {
	_, err := os.Lstat(backupPath)
	return err == nil
}

func alreadyMigratedResult(scope, profile, storePath, legacyPath string, doc *ProfileStoreDoc) MigrationResult {
	backupPath := legacyPath + LegacyBackupSuffix
	hasBackup := migrationBackupExistsStat(backupPath)
	res := MigrationResult{
		Status:    "already_migrated",
		Scope:     scope,
		Profile:   profile,
		Path:      storePath,
		Legacy:    legacyPath,
		HasCounts: true,
		Counts: MigrationCounts{
			Opt: len(doc.Opt),
		},
	}
	if hasBackup {
		res.HasBackup = true
		res.Backup = backupPath
	}
	if doc.Scope == "profile" {
		res.Counts.State = len(doc.State)
		res.Counts.Window = doc.Window != nil
	}
	return res
}

func migrateStore(scope, profileName, storePath, legacyPath, label string) (MigrationResult, error) {
	dir := filepath.Dir(storePath)
	if _, err := os.Lstat(dir); err != nil {
		if os.IsNotExist(err) {
			return migrationAbsent(scope, profileName, storePath, legacyPath), nil
		}
		return MigrationResult{}, errors.New("cannot inspect legacy store directory")
	}
	legacyRaw, err := lstatMaybeGo(legacyPath)
	if err != nil {
		return MigrationResult{}, err
	}
	storeRaw, err := lstatMaybeGo(storePath)
	if err != nil {
		return MigrationResult{}, err
	}
	if legacyRaw == nil && storeRaw == nil {
		return migrationAbsent(scope, profileName, storePath, legacyPath), nil
	}
	valid, err := validateLegacyDirGo(dir, scope)
	if err != nil {
		return MigrationResult{}, err
	}
	if !valid {
		return migrationAbsent(scope, profileName, storePath, legacyPath), nil
	}
	existing, err := readStoreDocumentGo(storePath, scope, profileName)
	if err != nil {
		return MigrationResult{}, err
	}
	if existing != nil {
		return alreadyMigratedResult(scope, profileName, storePath, legacyPath, existing), nil
	}
	legacyStat, err := validateLegacyFileGo(legacyPath, scope, label)
	if err != nil {
		return MigrationResult{}, err
	}
	if legacyStat == nil {
		return migrationAbsent(scope, profileName, storePath, legacyPath), nil
	}
	release, err := acquireStoreLockGo(storePath)
	if err != nil {
		return MigrationResult{}, err
	}
	defer release()

	insideExisting, err := readStoreDocumentGo(storePath, scope, profileName)
	if err != nil {
		return MigrationResult{}, err
	}
	if insideExisting != nil {
		return alreadyMigratedResult(scope, profileName, storePath, legacyPath, insideExisting), nil
	}
	if _, err := validateLegacyFileGo(legacyPath, scope, label); err != nil {
		return MigrationResult{}, err
	}
	if err := assertLegacyNoSidecarsGo(dir, scope); err != nil {
		return MigrationResult{}, err
	}
	raw, err := readLegacySQLiteDatabase(legacyPath, scope, profileName)
	if err != nil {
		return MigrationResult{}, err
	}
	meta := make(map[string]string, len(raw.Meta)+1)
	for key, value := range raw.Meta {
		meta[key] = value
	}
	meta["schema_version"] = ProfileStoreMetaVersion
	doc := &ProfileStoreDoc{
		Schema: ProfileStoreSchema,
		Scope:  scope,
		Meta:   meta,
		Opt:    raw.Opt,
	}
	if scope == "global" {
		meta["scope"] = "global"
	} else {
		meta["profile_name"] = profileName
		doc.Profile = profileName
		doc.State = raw.State
		if doc.State == nil {
			doc.State = map[string]json.RawMessage{}
		}
		doc.Window = raw.Window
	}
	if len(raw.Legacy) > 0 {
		legacyBytes, err := encodeJSONNoEscapeGo(raw.Legacy)
		if err != nil {
			return MigrationResult{}, fmt.Errorf("legacy %s could not be converted safely", label)
		}
		doc.Legacy = json.RawMessage(legacyBytes)
	}
	if _, err := SerializeStoreDocumentGo(doc, scope, profileName); err != nil {
		return MigrationResult{}, fmt.Errorf("legacy %s contains data outside store bounds", label)
	}
	backupPath := legacyPath + LegacyBackupSuffix
	if migrationBackupExistsLstat(backupPath) {
		return MigrationResult{}, errors.New("legacy backup path already exists; refusing to overwrite")
	}
	if err := assertLegacyNoSidecarsGo(dir, scope); err != nil {
		return MigrationResult{}, err
	}
	if err := atomicWriteStoreDocumentGo(storePath, doc, scope, profileName); err != nil {
		return MigrationResult{}, err
	}
	if err := os.Rename(legacyPath, backupPath); err != nil {
		_ = os.Remove(storePath)
		fsyncDirGo(dir)
		return MigrationResult{}, fmt.Errorf("cannot back up legacy %s; migration rolled back", label)
	}
	fsyncDirGo(dir)
	res := MigrationResult{
		Status:    "migrated",
		Scope:     scope,
		Profile:   profileName,
		Path:      storePath,
		Legacy:    legacyPath,
		Backup:    backupPath,
		HasBackup: true,
		HasCounts: true,
		Counts: MigrationCounts{
			Opt:          len(doc.Opt),
			Window:       scope == "profile" && doc.Window != nil,
			LegacyTables: raw.LegacyTableCount,
		},
	}
	if scope == "profile" {
		res.Counts.State = len(doc.State)
	}
	return res, nil
}

func validateMigrationProfileName(name string) error {
	if !storeProfileNamePattern.MatchString(name) {
		return errors.New("invalid profile name (expected ^[A-Z][a-z]+$)")
	}
	return nil
}

// MigrateProfileStore migrates one profile store using an already resolved
// profile directory (caller resolves default/env/explicit like the Node CLI).
func MigrateProfileStore(dir, name string) (MigrationResult, error) {
	if err := validateMigrationProfileName(name); err != nil {
		return MigrationResult{}, err
	}
	if dir == "" || strings.ContainsRune(dir, '\x00') {
		return MigrationResult{}, errors.New("invalid profile directory")
	}
	return migrateStore("profile", name,
		filepath.Join(dir, ProfileStoreProfileFilename),
		filepath.Join(dir, LegacyProfileDBFilename),
		"profile database")
}

// MigrateProfileDir migrates one profile store from an explicit directory,
// resolving it to an absolute path like Node's resolveProfileDir.
func MigrateProfileDir(dir, name string) (MigrationResult, error) {
	if err := validateMigrationProfileName(name); err != nil {
		return MigrationResult{}, err
	}
	if dir == "" || strings.ContainsRune(dir, '\x00') {
		return MigrationResult{}, errors.New("invalid profile directory")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return MigrationResult{}, errors.New("invalid profile directory")
	}
	return MigrateProfileStore(abs, name)
}

func MigrateGlobalStore(storePath string) (MigrationResult, error) {
	return migrateStore("global", "",
		storePath,
		filepath.Join(filepath.Dir(storePath), LegacyGlobalDBFilename),
		"global option store")
}

// MigrateAllStores migrates every valid named profile directory under root
// (sorted) followed by the global store, matching Node migrateAll.
func MigrateAllStores(root, globalPath string) ([]MigrationResult, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, errors.New("cannot read profile root")
		}
		entries = nil
	}
	names := make([]string, 0, len(entries))
	for _, ent := range entries {
		name := ent.Name()
		if storeProfileNamePattern.MatchString(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	results := make([]MigrationResult, 0, len(names)+1)
	for _, name := range names {
		dir := filepath.Join(root, name)
		fi, err := os.Lstat(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, errors.New("cannot inspect profile directory")
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			continue
		}
		res, err := MigrateProfileDir(dir, name)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	globalRes, err := MigrateGlobalStore(globalPath)
	if err != nil {
		return nil, err
	}
	results = append(results, globalRes)
	return results, nil
}
