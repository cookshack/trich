//go:build cgo

package logic

/*
#include <sqlite3.h>
*/
import "C"

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	// v2 stores ASCII-lowercased content in docs (see
	// foldWorkspaceFTSContent) and tracks fts_ci_ok per file. A v1 index held
	// original-case content without that flag, so it must be rebuilt.
	workspaceFTSSchema           = "trich-workspace-search-fts/v2"
	workspaceFTSMaxIndexBytes    = int64(128 << 20)
	workspaceFTSKindText         = 0
	workspaceFTSKindBinaryNull   = 1
	workspaceFTSMaxRefreshMemory = int64(workspaceSearchMaxScanBytes)
)

type wsFTSMeta struct {
	id         int64
	rel        string
	dev        uint64
	ino        uint64
	size       int64
	mtimeNs    int64
	ctimeNs    int64
	kind       int
	contentLen int64
	ftsOK      bool
	ftsCIOK    bool
}

type wsFTSEntryKind uint8

const (
	wsFTEntrySymlink wsFTSEntryKind = iota
	wsFTEntryOther
	wsFTEntryBinaryExt
	wsFTEntryLarge
	wsFTEntryOpenSymlink
	wsFTEntryOpenOther
	wsFTEntryOpenLarge
	wsFTEntryBinaryNull
	wsFTEntryText
)

type wsFTSEntry struct {
	rel         string
	fullPath    string
	kind        wsFTSEntryKind
	lstatSize   int64
	contentLen  int64
	budgetCheck bool
}

type wsFTSUpdate struct {
	meta          wsFTSMeta
	content       []byte
	insertDocs    bool
	deleteOldDocs bool
}

func workspaceFTSStatInfo(fi os.FileInfo) (dev, ino uint64, mtimeNs, ctimeNs int64, ok bool) {
	if fi == nil {
		return 0, 0, 0, 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, 0, 0, 0, false
	}
	return uint64(st.Dev), uint64(st.Ino), st.Mtim.Sec*1e9 + int64(st.Mtim.Nsec),
		st.Ctim.Sec*1e9 + int64(st.Ctim.Nsec), true
}

func wsFTSStatMatches(meta wsFTSMeta, fi os.FileInfo) bool {
	dev, ino, mtimeNs, ctimeNs, ok := workspaceFTSStatInfo(fi)
	if !ok || meta.dev != dev || meta.ino != ino || meta.size != fi.Size() ||
		meta.mtimeNs != mtimeNs || meta.ctimeNs != ctimeNs {
		return false
	}
	if meta.kind == workspaceFTSKindText && meta.contentLen != fi.Size() {
		return false
	}
	return true
}

func wsFTSMetaFromInfo(id int64, rel string, fi os.FileInfo, kind int, contentLen int64, ftsOK, ftsCIOK bool) (wsFTSMeta, bool) {
	dev, ino, mtimeNs, ctimeNs, ok := workspaceFTSStatInfo(fi)
	if !ok {
		return wsFTSMeta{}, false
	}
	return wsFTSMeta{
		id: id, rel: rel, dev: dev, ino: ino, size: fi.Size(),
		mtimeNs: mtimeNs, ctimeNs: ctimeNs, kind: kind,
		contentLen: contentLen, ftsOK: ftsOK, ftsCIOK: ftsCIOK,
	}, true
}

func pathIsWithinRoot(root, p string) bool {
	if root == "" || p == "" {
		return false
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// workspaceFTSIndexRoot is the workspace base the shared FTS index describes.
// Paths in the index are stored relative to this root (slash-separated), so a
// subdirectory or shallow top-level search can reuse the same index by
// filtering entries to its resolved prefix.
func workspaceFTSIndexRoot(workRoot string) string {
	root := workRoot
	if root == "" {
		root = "."
	}
	return filepath.Clean(resolveWorkPath(root, "."))
}

// workspaceFTSSearchPrefix maps fullRoot into the index root's canonical tree
// and returns the slash-separated prefix ("." for the root). Searches rooted
// in a skipped .git subtree, a symlink root, or outside the workspace are
// rejected so they stay on the authoritative scanner.
func workspaceFTSSearchPrefix(indexRoot, fullRoot string) (string, bool) {
	if indexRoot == "" || fullRoot == "" {
		return "", false
	}
	indexRoot = filepath.Clean(indexRoot)
	fullRoot = filepath.Clean(fullRoot)
	if !filepath.IsAbs(indexRoot) || !filepath.IsAbs(fullRoot) {
		return "", false
	}
	if iinfo, err := os.Lstat(indexRoot); err != nil || iinfo.Mode()&os.ModeSymlink != 0 || !iinfo.IsDir() {
		return "", false
	}
	if finfo, err := os.Lstat(fullRoot); err != nil || finfo.Mode()&os.ModeSymlink != 0 || !finfo.IsDir() {
		return "", false
	}
	indexReal, err := filepath.EvalSymlinks(indexRoot)
	if err != nil {
		return "", false
	}
	fullReal, err := filepath.EvalSymlinks(fullRoot)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(filepath.Clean(indexReal), filepath.Clean(fullReal))
	if err != nil || filepath.IsAbs(rel) || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	if rel == "." {
		return ".", true
	}
	rel = filepath.ToSlash(rel)
	if !workspaceFTSValidRelPath(rel) {
		return "", false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".git" {
			return "", false
		}
	}
	return rel, true
}

// workspaceFTSSearchRel converts an index-root relative path into an entry
// relative to the search root, applying the shallow (recurse=false) top-level
// depth filter. Order is inherited unchanged from WalkDir.
func workspaceFTSSearchRel(prefix string, recurse bool, rel string) (string, bool) {
	if rel == "" || rel == "." {
		return "", false
	}
	internal := rel
	if prefix != "." {
		if !strings.HasPrefix(rel, prefix+"/") {
			return "", false
		}
		internal = rel[len(prefix)+1:]
	}
	if internal == "" {
		return "", false
	}
	if !recurse && strings.Contains(internal, "/") {
		return "", false
	}
	return internal, true
}

func workspaceFTSDisplayRel(rootRel, rel string) string {
	if rootRel != "." && rootRel != "" {
		return rootRel + "/" + rel
	}
	return rel
}

func (s *contextService) workspaceFTSIndexPath(workRoot, fullRoot string) (string, bool) {
	if s == nil || s.runtimeDir == "" || servicePathHasControl(s.runtimeDir) ||
		len(s.runtimeDir) > 4096 || strings.IndexByte(s.runtimeDir, 0) >= 0 {
		return "", false
	}
	rfi, err := os.Lstat(s.runtimeDir)
	if err != nil || rfi.Mode()&os.ModeSymlink != 0 || !rfi.Mode().IsDir() {
		return "", false
	}
	if rfi.Mode().Perm()&0o022 != 0 || rfi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return "", false
	}
	if st, ok := rfi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return "", false
	}
	runtimeReal, err := filepath.EvalSymlinks(s.runtimeDir)
	if err != nil {
		return "", false
	}
	runtimeReal = filepath.Clean(runtimeReal)
	for _, root := range []string{workRoot, fullRoot} {
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return "", false
		}
		abs = filepath.Clean(abs)
		if pathIsWithinRoot(abs, runtimeReal) {
			return "", false
		}
		if real, rerr := filepath.EvalSymlinks(abs); rerr == nil && pathIsWithinRoot(filepath.Clean(real), runtimeReal) {
			return "", false
		}
	}
	idxPath := filepath.Join(runtimeReal, workspaceFTSIndexFilename)
	if servicePathHasControl(idxPath) || len(idxPath) > 4096 {
		return "", false
	}
	return idxPath, true
}

func workspaceFTSOwnedRegular0600(path string) (os.FileInfo, bool) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, false
	}
	if fi.Mode().Perm() != 0o600 || fi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return nil, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || st.Nlink != 1 {
		return nil, false
	}
	return fi, true
}

func workspaceFTSRemoveIfSafe(path string) bool {
	if _, err := os.Lstat(path); err != nil {
		return os.IsNotExist(err)
	}
	if _, ok := workspaceFTSOwnedRegular0600(path); !ok {
		return false
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return false
	}
	return true
}

func workspaceFTSSidecars(path string) []string {
	return []string{path + "-journal", path + "-wal", path + "-shm"}
}

func workspaceFTSRemoveSidecarsSafe(path string) bool {
	for _, sc := range workspaceFTSSidecars(path) {
		if _, err := os.Lstat(sc); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return false
		}
		if _, ok := workspaceFTSOwnedRegular0600(sc); !ok {
			return false
		}
		if err := os.Remove(sc); err != nil && !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

// workspaceFTSPreflight strictly validates the index and its sidecars. It
// returns existed=true only for a safe, bounded, sidecar-free owned index file.
// Safe stale sidecars/oversized corrupt files are removed and reported as fresh.
func workspaceFTSPreflight(path string) (bool, bool) {
	anySidecar := false
	for _, sc := range workspaceFTSSidecars(path) {
		if _, err := os.Lstat(sc); err == nil {
			if _, ok := workspaceFTSOwnedRegular0600(sc); !ok {
				return false, false
			}
			anySidecar = true
		} else if !os.IsNotExist(err) {
			return false, false
		}
	}
	mainInfo, err := os.Lstat(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, false
		}
		if anySidecar && !workspaceFTSRemoveSidecarsSafe(path) {
			return false, false
		}
		return false, true
	}
	if _, ok := workspaceFTSOwnedRegular0600(path); !ok {
		return false, false
	}
	if anySidecar || mainInfo.Size() > workspaceFTSMaxIndexBytes {
		if !workspaceFTSRemoveIfSafe(path) {
			return false, false
		}
		if !workspaceFTSRemoveSidecarsSafe(path) {
			return false, false
		}
		return false, true
	}
	return true, true
}

func workspaceFTSSQLiteBusy(db *sqliteStore) bool {
	if db == nil || db.db == nil {
		return false
	}
	code := int(C.sqlite3_errcode(db.db))
	return code == int(C.SQLITE_BUSY) || code == int(C.SQLITE_LOCKED)
}

func workspaceFTSConfigureDB(db *sqliteStore) bool {
	if db == nil || db.db == nil {
		return false
	}
	if err := db.execSQL("PRAGMA busy_timeout=0"); err != nil {
		return false
	}
	if err := db.execSQL("PRAGMA synchronous=OFF"); err != nil {
		return false
	}
	if err := db.execSQL("PRAGMA journal_mode=DELETE"); err != nil {
		return false
	}
	jm, ok, err := db.queryScalarText("PRAGMA journal_mode")
	if err != nil || !ok || strings.ToLower(strings.TrimSpace(jm)) != "delete" {
		return false
	}
	pageSize := int64(4096)
	if ps, ok, err := db.queryScalarText("PRAGMA page_size"); err == nil && ok {
		if v, perr := strconv.ParseInt(strings.TrimSpace(ps), 10, 64); perr == nil && v >= 512 && v <= 65536 {
			pageSize = v
		}
	}
	maxPages := workspaceFTSMaxIndexBytes / pageSize
	if maxPages < 2 {
		maxPages = 2
	}
	if err := db.execSQL(fmt.Sprintf("PRAGMA max_page_count=%d", maxPages)); err != nil {
		return false
	}
	return true
}

func workspaceFTSInitSchema(db *sqliteStore, rootPath, rootDev, rootIno string) bool {
	statements := []string{
		"CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)",
		`CREATE TABLE IF NOT EXISTS files (
			id INTEGER PRIMARY KEY,
			rel_path TEXT NOT NULL UNIQUE,
			dev INTEGER NOT NULL,
			ino INTEGER NOT NULL,
			size INTEGER NOT NULL,
			mtime_ns INTEGER NOT NULL,
			ctime_ns INTEGER NOT NULL,
			kind INTEGER NOT NULL,
			content_len INTEGER NOT NULL,
			fts_ok INTEGER NOT NULL,
			fts_ci_ok INTEGER NOT NULL
		)`,
		"CREATE VIRTUAL TABLE IF NOT EXISTS docs USING fts5(content, tokenize='trigram case_sensitive 1')",
	}
	err := withSQLiteTx(db, func(tx *sqliteStore) error {
		for _, stmt := range statements {
			if err := tx.execSQL(stmt); err != nil {
				return err
			}
		}
		rows := [][2]string{
			{"schema", workspaceFTSSchema},
			{"root_path", rootPath},
			{"root_dev", rootDev},
			{"root_ino", rootIno},
		}
		for _, kv := range rows {
			if err := tx.execSQL("INSERT OR REPLACE INTO meta(key,value) VALUES(?,?)", kv[0], kv[1]); err != nil {
				return err
			}
		}
		return nil
	})
	return err == nil
}

// workspaceFTSValidateMeta returns (valid, corrupt, busy).
func workspaceFTSValidateMeta(db *sqliteStore, rootPath, rootDev, rootIno string) (bool, bool, bool) {
	rows, err := db.queryRowsBind("SELECT key,value FROM meta WHERE key IN ('schema','root_path','root_dev','root_ino')")
	if err != nil {
		if workspaceFTSSQLiteBusy(db) {
			return false, false, true
		}
		return false, true, false
	}
	vals := make(map[string]string, len(rows))
	for _, row := range rows {
		vals[row["key"]] = row["value"]
	}
	if vals["schema"] != workspaceFTSSchema || vals["root_path"] != rootPath ||
		vals["root_dev"] != rootDev || vals["root_ino"] != rootIno {
		return false, true, false
	}
	return true, false, false
}

func wsFTSParseInt(s string) (int64, bool) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func wsFTSParseUint(s string) (uint64, bool) {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func workspaceFTSValidRelPath(rel string) bool {
	if rel == "" || rel == "." || strings.IndexByte(rel, 0) >= 0 ||
		filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.IndexByte(seg, 0) >= 0 {
			return false
		}
	}
	return true
}

func workspaceFTSLoadFiles(db *sqliteStore) (map[string]wsFTSMeta, bool, bool) {
	rows, err := db.queryRowsBind("SELECT id, rel_path, dev, ino, size, mtime_ns, ctime_ns, kind, content_len, fts_ok, fts_ci_ok FROM files")
	if err != nil {
		if workspaceFTSSQLiteBusy(db) {
			return nil, false, true
		}
		return nil, false, false
	}
	out := make(map[string]wsFTSMeta, len(rows))
	for _, row := range rows {
		id, ok := wsFTSParseInt(row["id"])
		if !ok || id <= 0 {
			return nil, false, false
		}
		rel := row["rel_path"]
		if !workspaceFTSValidRelPath(rel) {
			return nil, false, false
		}
		dev, ok1 := wsFTSParseUint(row["dev"])
		ino, ok2 := wsFTSParseUint(row["ino"])
		size, ok3 := wsFTSParseInt(row["size"])
		mtimeNs, ok4 := wsFTSParseInt(row["mtime_ns"])
		ctimeNs, ok5 := wsFTSParseInt(row["ctime_ns"])
		kind, ok6 := wsFTSParseInt(row["kind"])
		contentLen, ok7 := wsFTSParseInt(row["content_len"])
		ftsOK, ok8 := wsFTSParseInt(row["fts_ok"])
		ftsCIOK, ok9 := wsFTSParseInt(row["fts_ci_ok"])
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 || !ok9 ||
			(kind != workspaceFTSKindText && kind != workspaceFTSKindBinaryNull) ||
			(ftsOK != 0 && ftsOK != 1) || (ftsCIOK != 0 && ftsCIOK != 1) ||
			size < 0 || contentLen < 0 ||
			(kind == workspaceFTSKindBinaryNull && (ftsOK != 0 || ftsCIOK != 0 || contentLen != 0)) ||
			(ftsCIOK == 1 && (kind != workspaceFTSKindText || ftsOK != 1)) {
			return nil, false, false
		}
		if _, dup := out[rel]; dup {
			return nil, false, false
		}
		out[rel] = wsFTSMeta{
			id: id, rel: rel, dev: dev, ino: ino, size: size,
			mtimeNs: mtimeNs, ctimeNs: ctimeNs, kind: int(kind),
			contentLen: contentLen, ftsOK: ftsOK == 1, ftsCIOK: ftsCIOK == 1,
		}
	}
	if len(out) > workspaceSearchMaxFiles {
		return nil, false, false
	}
	return out, true, false
}

func workspaceFTSValidateDocsCount(db *sqliteStore, files map[string]wsFTSMeta) (bool, bool) {
	expected := int64(0)
	for _, meta := range files {
		if meta.kind == workspaceFTSKindText && meta.ftsOK {
			expected++
		}
	}
	raw, ok, err := db.queryScalarText("SELECT count(*) FROM docs")
	if err != nil {
		return false, workspaceFTSSQLiteBusy(db)
	}
	if !ok {
		return expected == 0, false
	}
	got, perr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if perr != nil {
		return false, false
	}
	return got == expected, false
}

func workspaceFTSOpenIndex(path, rootPath, rootDev, rootIno string) (*sqliteStore, map[string]wsFTSMeta, bool) {
	for attempt := 0; attempt < 2; attempt++ {
		existed, ok := workspaceFTSPreflight(path)
		if !ok {
			return nil, nil, false
		}
		db, err := openOwnedSQLite(path, true)
		if err != nil || db == nil {
			return nil, nil, false
		}
		if !workspaceFTSConfigureDB(db) {
			busy := workspaceFTSSQLiteBusy(db)
			db.close()
			if !busy && existed {
				if !workspaceFTSRemoveIfSafe(path) || !workspaceFTSRemoveSidecarsSafe(path) {
					return nil, nil, false
				}
				continue
			}
			if !busy && !existed {
				_ = workspaceFTSRemoveIfSafe(path)
			}
			return nil, nil, false
		}
		if !existed {
			if !workspaceFTSInitSchema(db, rootPath, rootDev, rootIno) {
				db.close()
				return nil, nil, false
			}
			fi, safe := workspaceFTSOwnedRegular0600(path)
			if !safe || fi.Size() > workspaceFTSMaxIndexBytes {
				db.close()
				if safe {
					_ = workspaceFTSRemoveIfSafe(path)
				}
				return nil, nil, false
			}
			return db, map[string]wsFTSMeta{}, true
		}
		valid, corrupt, busy := workspaceFTSValidateMeta(db, rootPath, rootDev, rootIno)
		if busy {
			db.close()
			return nil, nil, false
		}
		if !valid || corrupt {
			db.close()
			if !workspaceFTSRemoveIfSafe(path) || !workspaceFTSRemoveSidecarsSafe(path) {
				return nil, nil, false
			}
			continue
		}
		files, fok, fbusy := workspaceFTSLoadFiles(db)
		if fbusy {
			db.close()
			return nil, nil, false
		}
		if !fok {
			db.close()
			if !workspaceFTSRemoveIfSafe(path) || !workspaceFTSRemoveSidecarsSafe(path) {
				return nil, nil, false
			}
			continue
		}
		docsOK, docsBusy := workspaceFTSValidateDocsCount(db, files)
		if docsBusy {
			db.close()
			return nil, nil, false
		}
		if !docsOK {
			db.close()
			if !workspaceFTSRemoveIfSafe(path) || !workspaceFTSRemoveSidecarsSafe(path) {
				return nil, nil, false
			}
			continue
		}
		fi, safe := workspaceFTSOwnedRegular0600(path)
		if !safe || fi.Size() > workspaceFTSMaxIndexBytes {
			db.close()
			if safe {
				_ = workspaceFTSRemoveIfSafe(path)
			}
			return nil, nil, false
		}
		return db, files, true
	}
	return nil, nil, false
}

func workspaceFTSApplyUpdates(db *sqliteStore, oldFiles map[string]wsFTSMeta, present map[string]bool,
	updates []wsFTSUpdate) bool {
	var deletes []wsFTSMeta
	for rel, old := range oldFiles {
		if !present[rel] {
			deletes = append(deletes, old)
		}
	}
	if len(deletes) == 0 && len(updates) == 0 {
		return true
	}
	err := withSQLiteTx(db, func(tx *sqliteStore) error {
		for _, old := range deletes {
			if old.kind == workspaceFTSKindText && old.ftsOK {
				if err := tx.execSQL(fmt.Sprintf("DELETE FROM docs WHERE rowid=%d", old.id)); err != nil {
					return err
				}
			}
			if err := tx.execSQL(fmt.Sprintf("DELETE FROM files WHERE id=%d", old.id)); err != nil {
				return err
			}
		}
		for _, u := range updates {
			if u.deleteOldDocs {
				if err := tx.execSQL(fmt.Sprintf("DELETE FROM docs WHERE rowid=%d", u.meta.id)); err != nil {
					return err
				}
			}
			ftsInt := 0
			if u.meta.ftsOK {
				ftsInt = 1
			}
			ftsCIInt := 0
			if u.meta.ftsCIOK {
				ftsCIInt = 1
			}
			sqlText := fmt.Sprintf(
				"INSERT OR REPLACE INTO files(id,rel_path,dev,ino,size,mtime_ns,ctime_ns,kind,content_len,fts_ok,fts_ci_ok) VALUES(%d,?,%d,%d,%d,%d,%d,%d,%d,%d,%d)",
				u.meta.id, u.meta.dev, u.meta.ino, u.meta.size, u.meta.mtimeNs,
				u.meta.ctimeNs, u.meta.kind, u.meta.contentLen, ftsInt, ftsCIInt)
			if err := tx.execSQL(sqlText, u.meta.rel); err != nil {
				return err
			}
			if u.insertDocs {
				if err := tx.execSQL(fmt.Sprintf("INSERT INTO docs(rowid,content) VALUES(%d,?)", u.meta.id),
					string(u.content)); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return err == nil
}

func workspaceFTSRefreshAndQuery(path, indexRoot, prefix, walkRoot, query string,
	caseInsensitive, recurse bool, ctrl *workspaceSearchControl) ([]wsFTSEntry, map[string]bool, bool) {
	entries, candidates, _, ok := workspaceFTSRefreshCore(path, indexRoot, prefix, walkRoot, query,
		caseInsensitive, recurse, true, ctrl)
	return entries, candidates, ok
}

// workspaceFTSRefreshIndex performs the same bounded incremental index
// refresh with no FTS query. It backs the background warm/maintenance path so
// the first eligible search only has to validate entries and query candidates.
func workspaceFTSRefreshIndex(path, indexRoot string, ctrl *workspaceSearchControl) bool {
	_, _, _, ok := workspaceFTSRefreshCore(path, indexRoot, ".", indexRoot, "",
		false, true, false, ctrl)
	return ok
}

func workspaceFTSRefreshCore(path, indexRoot, prefix, walkRoot, query string,
	caseInsensitive, recurse, queryMode bool, ctrl *workspaceSearchControl) ([]wsFTSEntry, map[string]bool, bool, bool) {
	rootPath := filepath.Clean(indexRoot)
	rootInfo, err := os.Stat(indexRoot)
	if err != nil {
		return nil, nil, false, false
	}
	rootDev, rootIno, _, _, ok := workspaceFTSStatInfo(rootInfo)
	if !ok {
		return nil, nil, false, false
	}
	rootDevStr := strconv.FormatUint(rootDev, 10)
	rootInoStr := strconv.FormatUint(rootIno, 10)

	db, oldFiles, ok := workspaceFTSOpenIndex(path, rootPath, rootDevStr, rootInoStr)
	if !ok {
		return nil, nil, false, false
	}
	closed := false
	closeDB := func() {
		if !closed {
			db.close()
			closed = true
		}
	}
	defer closeDB()

	maxID := int64(0)
	for _, meta := range oldFiles {
		if meta.id > maxID {
			maxID = meta.id
		}
	}
	nextID := maxID + 1
	// Only rows inside this search's scope participate in deletion. A shallow
	// top-level refresh leaves deeper cached rows untouched (they stay valid
	// and consistent with docs); a recursive refresh owns the whole subtree.
	scopedOld := make(map[string]wsFTSMeta)
	for rel, meta := range oldFiles {
		if _, inScope := workspaceFTSSearchRel(prefix, recurse, rel); inScope {
			scopedOld[rel] = meta
		}
	}
	present := make(map[string]bool)
	updates := make([]wsFTSUpdate, 0)
	entries := make([]wsFTSEntry, 0)
	memoryUsed := int64(0)
	scanBytes := int64(0)
	filesSeen := 0
	capExceeded := false
	unsupported := false

	removeOld := func(rel string, hadOld bool) {
		present[rel] = false
	}

	queueUpdate := func(meta wsFTSMeta, content []byte, insertDocs bool, deleteOld bool) bool {
		if insertDocs {
			memoryUsed += int64(len(content))
			if memoryUsed > workspaceFTSMaxRefreshMemory {
				return false
			}
		}
		updates = append(updates, wsFTSUpdate{
			meta: meta, content: content, insertDocs: insertDocs, deleteOldDocs: deleteOld,
		})
		return true
	}

	walkErr := filepath.WalkDir(walkRoot, func(cbPath string, d fs.DirEntry, walkErr error) error {
		if capExceeded || unsupported || ctrl.check() {
			return fs.SkipAll
		}
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if cbPath != walkRoot && (!recurse || d.Name() == ".git") {
				return fs.SkipDir
			}
			return nil
		}
		relFromRoot, rerr := filepath.Rel(walkRoot, cbPath)
		if rerr != nil {
			unsupported = true
			return fs.SkipAll
		}
		rel := filepath.ToSlash(relFromRoot)
		indexRel := rel
		if prefix != "." {
			indexRel = prefix + "/" + rel
		}
		if d.Type()&os.ModeSymlink != 0 {
			entries = append(entries, wsFTSEntry{rel: rel, fullPath: cbPath, kind: wsFTEntrySymlink})
			return nil
		}
		if d.Type()&os.ModeType != 0 {
			entries = append(entries, wsFTSEntry{rel: rel, fullPath: cbPath, kind: wsFTEntryOther})
			return nil
		}
		if filesSeen >= workspaceSearchMaxFiles {
			capExceeded = true
			return fs.SkipAll
		}
		filesSeen++
		linfo, lerr := os.Lstat(cbPath)
		if lerr != nil {
			entries = append(entries, wsFTSEntry{rel: rel, fullPath: cbPath, kind: wsFTEntryOther})
			return nil
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			entries = append(entries, wsFTSEntry{rel: rel, fullPath: cbPath, kind: wsFTEntrySymlink})
			return nil
		}
		if !linfo.Mode().IsRegular() {
			entries = append(entries, wsFTSEntry{rel: rel, fullPath: cbPath, kind: wsFTEntryOther})
			return nil
		}
		if binaryFileExt(indexRel) {
			entries = append(entries, wsFTSEntry{rel: rel, fullPath: cbPath, kind: wsFTEntryBinaryExt})
			return nil
		}
		if linfo.Size() > workspaceSearchMaxFileBytes {
			entries = append(entries, wsFTSEntry{rel: rel, fullPath: cbPath, kind: wsFTEntryLarge})
			return nil
		}
		if scanBytes+linfo.Size() > workspaceSearchMaxScanBytes {
			capExceeded = true
			return fs.SkipAll
		}
		linfoDev, linfoIno, linfoMtime, linfoCtime, linfoStatOK := workspaceFTSStatInfo(linfo)
		if !linfoStatOK {
			unsupported = true
			return fs.SkipAll
		}
		_ = linfoDev
		_ = linfoIno
		_ = linfoMtime
		_ = linfoCtime

		if old, exists := oldFiles[indexRel]; exists && wsFTSStatMatches(old, linfo) {
			present[indexRel] = true
			if old.kind == workspaceFTSKindText {
				if scanBytes+old.contentLen > workspaceSearchMaxScanBytes {
					capExceeded = true
					return fs.SkipAll
				}
				scanBytes += old.contentLen
				entries = append(entries, wsFTSEntry{
					rel: rel, fullPath: cbPath, kind: wsFTEntryText,
					lstatSize: linfo.Size(), contentLen: old.contentLen, budgetCheck: true,
				})
			} else {
				entries = append(entries, wsFTSEntry{
					rel: rel, fullPath: cbPath, kind: wsFTEntryBinaryNull,
					lstatSize: linfo.Size(), budgetCheck: true,
				})
			}
			return nil
		}

		old, hadOld := oldFiles[indexRel]
		// Changed/new eligible file: read it with the scanner's exact checks,
		// then update metadata and FTS content incrementally.
		f, oerr := os.OpenFile(cbPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if oerr != nil {
			kind := wsFTEntryOpenOther
			if errors.Is(oerr, syscall.ELOOP) {
				kind = wsFTEntryOpenSymlink
			}
			entries = append(entries, wsFTSEntry{
				rel: rel, fullPath: cbPath, kind: kind,
				lstatSize: linfo.Size(), budgetCheck: true,
			})
			removeOld(indexRel, hadOld)
			return nil
		}
		finfo, ferr := f.Stat()
		if ferr != nil || !finfo.Mode().IsRegular() || finfo.Size() > workspaceSearchMaxFileBytes {
			_ = f.Close()
			if ferr == nil && finfo.Size() > workspaceSearchMaxFileBytes {
				entries = append(entries, wsFTSEntry{
					rel: rel, fullPath: cbPath, kind: wsFTEntryOpenLarge,
					lstatSize: linfo.Size(), budgetCheck: true,
				})
			} else {
				entries = append(entries, wsFTSEntry{
					rel: rel, fullPath: cbPath, kind: wsFTEntryOpenOther,
					lstatSize: linfo.Size(), budgetCheck: true,
				})
			}
			removeOld(indexRel, hadOld)
			return nil
		}
		data, rerr := io.ReadAll(io.LimitReader(f, workspaceSearchMaxFileBytes+1))
		_ = f.Close()
		if rerr != nil {
			entries = append(entries, wsFTSEntry{
				rel: rel, fullPath: cbPath, kind: wsFTEntryOpenOther,
				lstatSize: linfo.Size(), budgetCheck: true,
			})
			removeOld(indexRel, hadOld)
			return nil
		}
		if len(data) > workspaceSearchMaxFileBytes {
			entries = append(entries, wsFTSEntry{
				rel: rel, fullPath: cbPath, kind: wsFTEntryOpenLarge,
				lstatSize: linfo.Size(), budgetCheck: true,
			})
			removeOld(indexRel, hadOld)
			return nil
		}
		if bytes.IndexByte(data, 0) >= 0 {
			entries = append(entries, wsFTSEntry{
				rel: rel, fullPath: cbPath, kind: wsFTEntryBinaryNull,
				lstatSize: linfo.Size(), budgetCheck: true,
			})
			present[indexRel] = true
			id := nextID
			if hadOld {
				id = old.id
			} else {
				nextID++
			}
			meta, mok := wsFTSMetaFromInfo(id, indexRel, linfo, workspaceFTSKindBinaryNull, 0, false, false)
			if !mok {
				unsupported = true
				return fs.SkipAll
			}
			oldDocs := hadOld && old.kind == workspaceFTSKindText && old.ftsOK
			if !queueUpdate(meta, nil, false, oldDocs) {
				capExceeded = true
				return fs.SkipAll
			}
			return nil
		}
		if scanBytes+int64(len(data)) > workspaceSearchMaxScanBytes {
			capExceeded = true
			return fs.SkipAll
		}
		scanBytes += int64(len(data))
		entries = append(entries, wsFTSEntry{
			rel: rel, fullPath: cbPath, kind: wsFTEntryText,
			lstatSize: linfo.Size(), contentLen: int64(len(data)), budgetCheck: true,
		})
		present[indexRel] = true
		id := nextID
		if hadOld {
			id = old.id
		} else {
			nextID++
		}
		validUTF8 := utf8.Valid(data)
		asciiOnly := validUTF8 && workspaceFTSASCIIOnly(data)
		meta, mok := wsFTSMetaFromInfo(id, indexRel, linfo, workspaceFTSKindText, int64(len(data)), validUTF8, asciiOnly)
		if !mok {
			unsupported = true
			return fs.SkipAll
		}
		oldDocs := hadOld && old.kind == workspaceFTSKindText && old.ftsOK
		var content []byte
		if validUTF8 {
			content = foldWorkspaceFTSContent(data)
		}
		if !queueUpdate(meta, content, validUTF8, oldDocs) {
			capExceeded = true
			return fs.SkipAll
		}
		return nil
	})
	_ = walkErr
	if capExceeded || unsupported || ctrl.check() {
		return nil, nil, false, false
	}
	changed := len(updates) > 0
	if !changed {
		for rel := range scopedOld {
			if !present[rel] {
				changed = true
				break
			}
		}
	}
	if !workspaceFTSApplyUpdates(db, scopedOld, present, updates) {
		return nil, nil, false, false
	}
	if ctrl.check() {
		return nil, nil, false, false
	}
	if fi, safe := workspaceFTSOwnedRegular0600(path); !safe || fi.Size() > workspaceFTSMaxIndexBytes {
		closeDB()
		if safe {
			_ = workspaceFTSRemoveIfSafe(path)
		}
		return nil, nil, false, false
	}
	if !queryMode {
		closeDB()
		if ctrl.check() {
			return nil, nil, false, false
		}
		return entries, nil, changed, true
	}
	matchExpr := `"` + strings.ReplaceAll(foldWorkspaceFTSString(query), `"`, `""`) + `"`
	where := "fts_ok=0"
	if caseInsensitive {
		where = "fts_ci_ok=0"
	}
	rows, qerr := db.queryRowsBind(
		"SELECT rel_path FROM files WHERE "+where+" OR id IN (SELECT rowid FROM docs WHERE docs MATCH ?)",
		matchExpr)
	if qerr != nil {
		return nil, nil, false, false
	}
	candidates := make(map[string]bool, len(rows))
	for _, row := range rows {
		rel := row["rel_path"]
		if rel == "" {
			continue
		}
		if internal, ok := workspaceFTSSearchRel(prefix, recurse, rel); ok {
			candidates[internal] = true
		}
	}
	closeDB()
	if ctrl.check() {
		return nil, nil, false, false
	}
	return entries, candidates, changed, true
}

// workspaceFTSMatchCandidateFile mirrors the scanner from os.OpenFile onward
// and returns true when the outer walk must stop (limit hit or stop/timeout).
func workspaceFTSMatchCandidateFile(fullPath, rel string, res *workspaceSearchResult,
	matcher *workspaceSearchMatcher, limit int, checkStop func() bool) bool {
	f, oerr := os.OpenFile(fullPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if oerr != nil {
		if errors.Is(oerr, syscall.ELOOP) {
			res.FilesSkippedSymlink++
		} else {
			res.FilesSkippedOther++
		}
		return false
	}
	finfo, ferr := f.Stat()
	if ferr != nil || !finfo.Mode().IsRegular() || finfo.Size() > workspaceSearchMaxFileBytes {
		_ = f.Close()
		if ferr == nil && finfo.Size() > workspaceSearchMaxFileBytes {
			res.FilesSkippedLarge++
		} else {
			res.FilesSkippedOther++
		}
		return false
	}
	data, rerr := io.ReadAll(io.LimitReader(f, workspaceSearchMaxFileBytes+1))
	_ = f.Close()
	if rerr != nil {
		res.FilesSkippedOther++
		return false
	}
	if len(data) > workspaceSearchMaxFileBytes {
		res.FilesSkippedLarge++
		return false
	}
	if bytes.IndexByte(data, 0) >= 0 {
		res.FilesSkippedBinary++
		return false
	}
	if res.BytesScanned+int64(len(data)) > workspaceSearchMaxScanBytes {
		res.ScanTruncated = true
		return true
	}
	res.FilesScanned++
	res.BytesScanned += int64(len(data))
	lines := strings.Split(string(data), "\n")
	perFile := 0
	for idx, line := range lines {
		if checkStop() {
			return true
		}
		if idx == len(lines)-1 && line == "" {
			continue
		}
		line = strings.TrimSuffix(line, "\r")
		pos := matcher.find(line)
		if pos < 0 {
			continue
		}
		if perFile >= workspaceSearchMaxMatchesPerFile {
			res.PerFileCapped = true
			break
		}
		if len(res.Matches) >= limit {
			res.Truncated = true
			return true
		}
		perFile++
		text, truncated := workspaceSearchPreview(line)
		res.Matches = append(res.Matches, workspaceSearchMatch{
			Path: rel, Line: idx + 1, Col: pos + 1,
			Text: text, LineTruncated: truncated,
		})
	}
	return false
}

func runWorkspaceSearchFromFTSEntries(rootRel, searchID string, matcher *workspaceSearchMatcher,
	mode string, caseSensitive, recurse bool, limit, timeoutMs int, ctrl *workspaceSearchControl,
	entries []wsFTSEntry, candidates map[string]bool) (workspaceSearchResult, bool) {
	res := workspaceSearchResult{
		SearchID:          searchID,
		Path:              rootRel,
		Mode:              mode,
		Recurse:           recurse,
		CaseSensitive:     caseSensitive,
		Limit:             limit,
		Matches:           make([]workspaceSearchMatch, 0),
		Status:            "complete",
		TimeoutMs:         timeoutMs,
		MaxFileBytes:      workspaceSearchMaxFileBytes,
		MaxMatchesPerFile: workspaceSearchMaxMatchesPerFile,
	}
	checkStop := ctrl.check
simLoop:
	for _, e := range entries {
		if checkStop() {
			break
		}
		if e.budgetCheck && res.BytesScanned+e.lstatSize > workspaceSearchMaxScanBytes {
			res.ScanTruncated = true
			break
		}
		switch e.kind {
		case wsFTEntrySymlink:
			res.FilesSkippedSymlink++
		case wsFTEntryOther:
			res.FilesSkippedOther++
		case wsFTEntryBinaryExt:
			res.FilesSkippedBinary++
		case wsFTEntryLarge:
			res.FilesSkippedLarge++
		case wsFTEntryOpenSymlink:
			res.FilesSkippedSymlink++
		case wsFTEntryOpenOther:
			res.FilesSkippedOther++
		case wsFTEntryOpenLarge:
			res.FilesSkippedLarge++
		case wsFTEntryBinaryNull:
			res.FilesSkippedBinary++
		case wsFTEntryText:
			if candidates[e.rel] {
				if workspaceFTSMatchCandidateFile(e.fullPath, workspaceFTSDisplayRel(rootRel, e.rel),
					&res, matcher, limit, checkStop) {
					break simLoop
				}
			} else {
				if res.BytesScanned+e.contentLen > workspaceSearchMaxScanBytes {
					res.ScanTruncated = true
					break simLoop
				}
				res.FilesScanned++
				res.BytesScanned += e.contentLen
			}
		}
	}
	if ctrl.cancelled {
		res.Cancelled = true
		res.Status = "cancelled"
	} else if ctrl.timedOut {
		res.TimedOut = true
		res.Status = "timed_out"
	} else if ctrl.stopped {
		return res, true
	}
	res.MatchCount = len(res.Matches)
	return res, false
}

func (s *contextService) tryWorkspaceSearchFTS(workRoot, rootRel, fullRoot, searchID string,
	matcher *workspaceSearchMatcher, mode string, caseSensitive, recurse bool, limit, timeoutMs int,
	deadline time.Time, cancel, stopCh <-chan struct{}) (workspaceSearchResult, bool, bool) {
	if s == nil || matcher == nil || matcher.caseSensitive != caseSensitive {
		return workspaceSearchResult{}, false, false
	}
	var query string
	var candidateCI bool
	switch mode {
	case "literal":
		if caseSensitive {
			if !matcher.useLiteral {
				return workspaceSearchResult{}, false, false
			}
		} else {
			// Case-insensitive literal mode compiles (?i)+QuoteMeta(query).
			if matcher.useLiteral || matcher.re == nil {
				return workspaceSearchResult{}, false, false
			}
		}
		query = matcher.literal
		candidateCI = !caseSensitive
		// ASCII-lowercase folding is only guaranteed to mirror Go's (?i)
		// matcher for pure-ASCII queries; Unicode queries stay on the scanner.
		if !caseSensitive && !workspaceFTSASCIIString(query) {
			return workspaceSearchResult{}, false, false
		}
	case "regex":
		if matcher.useLiteral || matcher.re == nil || matcher.ftsRegexOK == false {
			return workspaceSearchResult{}, false, false
		}
		query = matcher.ftsQuery
		candidateCI = matcher.ftsRegexCI
	default:
		return workspaceSearchResult{}, false, false
	}
	if len(query) < workspaceFTSMaxRuneFallback || strings.IndexByte(query, 0) >= 0 ||
		!utf8.ValidString(query) || utf8.RuneCountInString(query) < workspaceFTSMaxRuneFallback {
		return workspaceSearchResult{}, false, false
	}
	// The shared index is rooted at the workspace base with workspace-relative
	// paths and is refreshed only over the searched subtree. WalkDir order,
	// caps, skips, and .git/recurse rules therefore mirror the scanner; entries
	// keep search-root-relative rels for candidate filtering and output paths.
	indexRoot := workspaceFTSIndexRoot(workRoot)
	prefix, ok := workspaceFTSSearchPrefix(indexRoot, fullRoot)
	if !ok {
		return workspaceSearchResult{}, false, false
	}
	idxPath, ok := s.workspaceFTSIndexPath(workRoot, fullRoot)
	if !ok {
		return workspaceSearchResult{}, false, false
	}
	if !s.workspaceSearchFTSMu.TryLock() {
		return workspaceSearchResult{}, false, false
	}
	locked := true
	defer func() {
		if locked {
			s.workspaceSearchFTSMu.Unlock()
		}
	}()
	ctrl := newWorkspaceSearchControl(deadline, cancel, stopCh)
	defer ctrl.close()
	entries, candidates, ok := workspaceFTSRefreshAndQuery(idxPath, indexRoot, prefix, fullRoot, query,
		candidateCI, recurse, ctrl)
	s.workspaceSearchFTSMu.Unlock()
	locked = false
	if !ok {
		return workspaceSearchResult{}, false, false
	}
	res, stopped := runWorkspaceSearchFromFTSEntries(rootRel, searchID, matcher, mode,
		caseSensitive, recurse, limit, timeoutMs, ctrl, entries, candidates)
	return res, stopped, true
}

func (s *contextService) workspaceFTSWarmAvailable() bool {
	if s == nil || s.core == nil || s.runtimeDir == "" || s.wsWarmDisabled {
		return false
	}
	workRoot := s.core.WorkRoot
	if workRoot == "" {
		workRoot = "."
	}
	indexRoot := workspaceFTSIndexRoot(workRoot)
	prefix, ok := workspaceFTSSearchPrefix(indexRoot, indexRoot)
	if !ok || prefix != "." {
		return false
	}
	_, ok = s.workspaceFTSIndexPath(workRoot, indexRoot)
	return ok
}

// workspaceFTSWarmRefresh runs one bounded background index refresh over the
// whole workspace root. It uses the same TryLock as searches so a concurrent
// search falls back to the scanner instead of waiting; it never touches
// workspace files and validates the runtime dir/root/index with the same
// safety rules as the search fast path.
func (s *contextService) workspaceFTSWarmRefresh(ctrl *workspaceSearchControl) wsWarmResult {
	if s == nil || s.core == nil || ctrl == nil || ctrl.check() {
		return wsWarmSkipped
	}
	workRoot := s.core.WorkRoot
	if workRoot == "" {
		workRoot = "."
	}
	indexRoot := workspaceFTSIndexRoot(workRoot)
	prefix, ok := workspaceFTSSearchPrefix(indexRoot, indexRoot)
	if !ok || prefix != "." {
		return wsWarmSkipped
	}
	idxPath, ok := s.workspaceFTSIndexPath(workRoot, indexRoot)
	if !ok {
		return wsWarmSkipped
	}
	if !s.workspaceSearchFTSMu.TryLock() {
		return wsWarmBusy
	}
	defer s.workspaceSearchFTSMu.Unlock()
	if ctrl.check() {
		return wsWarmSkipped
	}
	if !workspaceFTSRefreshIndex(idxPath, indexRoot, ctrl) {
		if ctrl.check() {
			return wsWarmSkipped
		}
		return wsWarmFailed
	}
	return wsWarmOK
}
