//go:build cgo

package logic

/*
#include <sqlite3.h>
#include <stdlib.h>
#include <string.h>

#ifndef SQLITE_OPEN_NOFOLLOW
#define SQLITE_OPEN_NOFOLLOW 0x01000000
#endif

static int trich_sym_open_v2(sqlite3 **out, const char *path, int flags) {
	return sqlite3_open_v2(path, out, flags, NULL);
}

static int trich_sym_busy_timeout(sqlite3 *db, int ms) {
	return sqlite3_busy_timeout(db, ms);
}

static int trich_sym_errcode(sqlite3 *db) {
	return sqlite3_errcode(db);
}

static int trich_sym_bind_text(sqlite3_stmt *stmt, int idx, const char *s, int n) {
	return sqlite3_bind_text(stmt, idx, s, n, SQLITE_TRANSIENT);
}

static int trich_sym_bind_blob(sqlite3_stmt *stmt, int idx, const void *p, int n) {
	return sqlite3_bind_blob(stmt, idx, p, n, SQLITE_TRANSIENT);
}

// Binds count consecutive text fields from one packed buffer. Each field's
// offset/length pair lives in bounds[2*i], bounds[2*i+1]. SQLITE_TRANSIENT
// copies immediately, so the caller's buffer may be reused after the call.
// Zero-length fields bind non-NULL empty text values.
static int trich_sym_bind_text_fields(sqlite3_stmt *stmt, int start_idx, int count,
	const unsigned char *text, int text_len, const unsigned int *bounds) {
	static const unsigned char empty[1] = {0};
	if (count < 0) return SQLITE_MISUSE;
	for (int i = 0; i < count; i++) {
		unsigned int off = bounds[2*i];
		unsigned int n = bounds[2*i+1];
		const char *p = (const char *)empty;
		if (n > 0) {
			if (!text || off > (unsigned int)text_len ||
				n > (unsigned int)text_len - off) return SQLITE_MISUSE;
			p = (const char *)(text + off);
		}
		int rc = sqlite3_bind_text(stmt, start_idx + i, p, (int)n, SQLITE_TRANSIENT);
		if (rc != SQLITE_OK) return rc;
	}
	return SQLITE_OK;
}

static int trich_sym_bind_row_packed(sqlite3_stmt *stmt,
	const unsigned char *text, int text_len, const unsigned int *bounds,
	const unsigned char *blob, int blob_len,
	sqlite3_int64 size, sqlite3_int64 mtime, int truncated) {
	static const unsigned char empty[1] = {0};
	int rc = trich_sym_bind_text_fields(stmt, 1, 7, text, text_len, bounds);
	if (rc != SQLITE_OK) return rc;
	const void *bp = empty;
	if (blob_len > 0) {
		if (!blob) return SQLITE_MISUSE;
		bp = blob;
	}
	if ((rc = sqlite3_bind_blob(stmt, 11, bp, blob_len, SQLITE_TRANSIENT)) != SQLITE_OK) return rc;
	if ((rc = sqlite3_bind_int64(stmt, 8, size)) != SQLITE_OK) return rc;
	if ((rc = sqlite3_bind_int64(stmt, 9, mtime)) != SQLITE_OK) return rc;
	return sqlite3_bind_int64(stmt, 10, truncated);
}

static int trich_sym_bind_delete_packed(sqlite3_stmt *stmt,
	const unsigned char *text, int text_len, const unsigned int *bounds) {
	return trich_sym_bind_text_fields(stmt, 1, 2, text, text_len, bounds);
}

static int trich_sym_step_reset(sqlite3_stmt *stmt) {
	int rc = sqlite3_step(stmt);
	sqlite3_reset(stmt);
	sqlite3_clear_bindings(stmt);
	return rc;
}

// Combined bind+step+reset in one cgo transition. Returns SQLITE_DONE on
// success, SQLITE_DONE-comparable step status on step failure, or a negative
// value encoding a bind failure so callers preserve bind/step error classes.
static int trich_sym_bind_row_step_packed(sqlite3_stmt *stmt,
	const unsigned char *text, int text_len, const unsigned int *bounds,
	const unsigned char *blob, int blob_len,
	sqlite3_int64 size, sqlite3_int64 mtime, int truncated) {
	int rc = trich_sym_bind_row_packed(stmt, text, text_len, bounds, blob, blob_len, size, mtime, truncated);
	if (rc != SQLITE_OK) {
		sqlite3_reset(stmt);
		sqlite3_clear_bindings(stmt);
		return -rc;
	}
	return trich_sym_step_reset(stmt);
}

static int trich_sym_bind_delete_step_packed(sqlite3_stmt *stmt,
	const unsigned char *text, int text_len, const unsigned int *bounds) {
	int rc = trich_sym_bind_delete_packed(stmt, text, text_len, bounds);
	if (rc != SQLITE_OK) {
		sqlite3_reset(stmt);
		sqlite3_clear_bindings(stmt);
		return -rc;
	}
	return trich_sym_step_reset(stmt);
}

static int trich_sym_text_eq(const unsigned char *v, int vn, const char *want, int wn) {
	if (!v || !want || vn != wn || wn <= 0) return 0;
	return memcmp(v, want, (size_t)vn) == 0;
}

// Checks whether the cache DB already has our exact schema meta and files
// table, without allocating Go maps/strings for the probe queries. Returns 1
// when ready, 0 when schema/meta initialization should run.
static int trich_sym_cache_schema_ready(sqlite3 *db,
	const char *schema, int schema_len,
	const char *version, int version_len,
	const char *provider, int provider_len) {
	if (!db) return 0;
	sqlite3_stmt *stmt = NULL;
	int rc = sqlite3_prepare_v2(db,
		"SELECT key, value FROM meta WHERE key IN ('schema','version','provider_version')",
		-1, &stmt, NULL);
	if (rc != SQLITE_OK) {
		if (stmt) sqlite3_finalize(stmt);
		return 0;
	}
	int have_schema = 0, have_version = 0, have_provider = 0;
	while ((rc = sqlite3_step(stmt)) == SQLITE_ROW) {
		const unsigned char *k = sqlite3_column_text(stmt, 0);
		int kn = sqlite3_column_bytes(stmt, 0);
		const unsigned char *v = sqlite3_column_text(stmt, 1);
		int vn = sqlite3_column_bytes(stmt, 1);
		if (!k || !v) continue;
		if (kn == 6 && memcmp(k, "schema", 6) == 0) {
			if (trich_sym_text_eq(v, vn, schema, schema_len)) have_schema = 1;
		} else if (kn == 7 && memcmp(k, "version", 7) == 0) {
			if (trich_sym_text_eq(v, vn, version, version_len)) have_version = 1;
		} else if (kn == 16 && memcmp(k, "provider_version", 16) == 0) {
			if (trich_sym_text_eq(v, vn, provider, provider_len)) have_provider = 1;
		}
	}
	int done = (rc == SQLITE_DONE);
	sqlite3_finalize(stmt);
	if (!done || !have_schema || !have_version || !have_provider) return 0;
	stmt = NULL;
	rc = sqlite3_prepare_v2(db,
		"SELECT 1 FROM sqlite_master WHERE type='table' AND name='files'",
		-1, &stmt, NULL);
	if (rc != SQLITE_OK) {
		if (stmt) sqlite3_finalize(stmt);
		return 0;
	}
	rc = sqlite3_step(stmt);
	sqlite3_finalize(stmt);
	return rc == SQLITE_ROW ? 1 : 0;
}

static void trich_sym_free(void *p) {
	free(p);
}

typedef struct {
	unsigned char *data;
	size_t len;
	size_t cap;
	size_t max;
} trich_sym_buf;

static void trich_sym_buf_free(trich_sym_buf *b) {
	if (b->data) free(b->data);
	b->data = NULL;
	b->len = 0;
	b->cap = 0;
}

static int trich_sym_reserve(trich_sym_buf *b, size_t extra) {
	if (extra > b->max || b->len > b->max - extra) return SQLITE_TOOBIG;
	size_t need = b->len + extra;
	if (need <= b->cap) return SQLITE_OK;
	size_t ncap = b->cap ? b->cap : 65536;
	while (ncap < need) {
		if (ncap > b->max / 2) {
			ncap = b->max;
			break;
		}
		ncap *= 2;
	}
	if (ncap < need) return SQLITE_TOOBIG;
	unsigned char *p = (unsigned char *)realloc(b->data, ncap);
	if (!p) return SQLITE_NOMEM;
	b->data = p;
	b->cap = ncap;
	return SQLITE_OK;
}

static int trich_sym_put_u8(trich_sym_buf *b, unsigned int v) {
	int rc = trich_sym_reserve(b, 1);
	if (rc != SQLITE_OK) return rc;
	b->data[b->len++] = (unsigned char)v;
	return SQLITE_OK;
}

static int trich_sym_put_u32(trich_sym_buf *b, unsigned int v) {
	int rc = trich_sym_reserve(b, 4);
	if (rc != SQLITE_OK) return rc;
	for (int i = 0; i < 4; i++) {
		b->data[b->len++] = (unsigned char)((v >> (8 * i)) & 0xff);
	}
	return SQLITE_OK;
}

static int trich_sym_put_u64(trich_sym_buf *b, unsigned long long v) {
	int rc = trich_sym_reserve(b, 8);
	if (rc != SQLITE_OK) return rc;
	for (int i = 0; i < 8; i++) {
		b->data[b->len++] = (unsigned char)((v >> (8 * i)) & 0xff);
	}
	return SQLITE_OK;
}

static int trich_sym_put_field(trich_sym_buf *b, const void *p, size_t n) {
	if (n > 0xffffffffu) return SQLITE_TOOBIG;
	int rc = trich_sym_put_u32(b, (unsigned int)n);
	if (rc != SQLITE_OK) return rc;
	rc = trich_sym_reserve(b, n);
	if (rc != SQLITE_OK) return rc;
	if (n > 0 && p) memcpy(b->data + b->len, p, n);
	b->len += n;
	return SQLITE_OK;
}

static int trich_sym_put_text_column(trich_sym_buf *b, sqlite3_stmt *stmt, int col) {
	const unsigned char *p = sqlite3_column_text(stmt, col);
	int n = sqlite3_column_bytes(stmt, col);
	if (n < 0) return SQLITE_ERROR;
	if (!p && n > 0) return SQLITE_ERROR;
	return trich_sym_put_field(b, p, (size_t)n);
}

static int trich_sym_put_blob_column(trich_sym_buf *b, sqlite3_stmt *stmt, int col) {
	const void *p = sqlite3_column_blob(stmt, col);
	int n = sqlite3_column_bytes(stmt, col);
	if (n < 0) return SQLITE_ERROR;
	if (!p && n > 0) return SQLITE_ERROR;
	return trich_sym_put_field(b, p, (size_t)n);
}

// Reads all rows from the fixed symbol-cache files projection into one packed
// buffer (7 length-prefixed text fields, 2 u64 numerics, 1 bool, 1 blob) so the
// warm load needs one cgo transition instead of per-cell map/string copies.
static int trich_sym_read_files(sqlite3 *db, const char *sql, int max_bytes,
	unsigned char **out, int *out_len) {
	*out = NULL;
	*out_len = 0;
	if (max_bytes <= 0) return SQLITE_MISUSE;
	sqlite3_stmt *stmt = NULL;
	int rc = sqlite3_prepare_v2(db, sql, -1, &stmt, NULL);
	if (rc != SQLITE_OK) return rc;
	trich_sym_buf b;
	b.data = NULL;
	b.len = 0;
	b.cap = 0;
	b.max = (size_t)max_bytes;
	for (;;) {
		rc = sqlite3_step(stmt);
		if (rc == SQLITE_DONE) {
			rc = SQLITE_OK;
			break;
		}
		if (rc != SQLITE_ROW) break;
		if ((rc = trich_sym_put_text_column(&b, stmt, 0)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_text_column(&b, stmt, 1)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_text_column(&b, stmt, 2)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_text_column(&b, stmt, 3)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_text_column(&b, stmt, 4)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_text_column(&b, stmt, 5)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_text_column(&b, stmt, 6)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_u64(&b, (unsigned long long)sqlite3_column_int64(stmt, 7))) != SQLITE_OK) break;
		if ((rc = trich_sym_put_u64(&b, (unsigned long long)sqlite3_column_int64(stmt, 8))) != SQLITE_OK) break;
		if ((rc = trich_sym_put_u8(&b, sqlite3_column_int64(stmt, 9) != 0 ? 1u : 0u)) != SQLITE_OK) break;
		if ((rc = trich_sym_put_blob_column(&b, stmt, 10)) != SQLITE_OK) break;
	}
	sqlite3_finalize(stmt);
	if (rc != SQLITE_OK) {
		trich_sym_buf_free(&b);
		return rc;
	}
	*out = b.data;
	*out_len = (int)b.len;
	return SQLITE_OK;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const symbolCacheTablesSQL = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS files (
  root_key TEXT NOT NULL,
  rel_path TEXT NOT NULL,
  language TEXT NOT NULL,
  parser_version TEXT NOT NULL,
  content_sha256 TEXT NOT NULL,
  root_path TEXT NOT NULL,
  path TEXT NOT NULL,
  size INTEGER NOT NULL,
  mtime_ns INTEGER NOT NULL,
  truncated INTEGER NOT NULL,
  payload BLOB NOT NULL,
  PRIMARY KEY (root_key, rel_path)
);`

const symbolCacheSelectSQL = `SELECT root_key, rel_path, language, parser_version, content_sha256, root_path, path, size, mtime_ns, truncated, payload FROM files`

const symbolCacheUpsertSQL = `INSERT OR REPLACE INTO files(root_key, rel_path, language, parser_version, content_sha256, root_path, path, size, mtime_ns, truncated, payload) VALUES(?,?,?,?,?,?,?,?,?,?,?)`

const symbolCacheDeleteSQL = `DELETE FROM files WHERE root_key=? AND rel_path=?`

func symbolCacheVersionText() string {
	return strconvItoa(int64(symbolIndexCacheVersion))
}

const symbolCacheBusyTimeoutMs = 1000

func symbolCacheErrCode(db *sqliteStore) int {
	if db == nil || db.db == nil {
		return 0
	}
	return int(C.trich_sym_errcode(db.db))
}

func symbolCacheBusyCode(code int) bool {
	return code == int(C.SQLITE_BUSY) || code == int(C.SQLITE_LOCKED)
}

const (
	symCacheOpenMissing = iota
	symCacheOpenUnsafe
	symCacheOpenBusy
	symCacheOpenFailed
)

type symbolCacheOpenError struct {
	kind int
	code int
	msg  string
}

func (e *symbolCacheOpenError) Error() string { return e.msg }

func symbolCacheOpenKind(err error) int {
	var oe *symbolCacheOpenError
	if errors.As(err, &oe) {
		return oe.kind
	}
	return symCacheOpenFailed
}

func symbolCacheOpenErrCode(err error) int {
	var oe *symbolCacheOpenError
	if errors.As(err, &oe) {
		return oe.code
	}
	return 0
}

func symbolCacheCorruptCode(code int) bool {
	return code == int(C.SQLITE_NOTADB) || code == int(C.SQLITE_CORRUPT)
}

func symbolCacheSchemaUninitialized(db *sqliteStore) bool {
	rows, err := db.queryRowsBind("SELECT COUNT(*) AS n FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%'")
	if err != nil || len(rows) == 0 {
		return false
	}
	n := strings.TrimSpace(rows[0]["n"])
	return n == "0" || n == ""
}

func withSymbolCacheTx(s *sqliteStore, fn func(*sqliteStore) error) (int, error) {
	if err := s.execSQL("BEGIN IMMEDIATE"); err != nil {
		return symbolCacheErrCode(s), err
	}
	if err := fn(s); err != nil {
		code := symbolCacheErrCode(s)
		_ = s.execSQL("ROLLBACK")
		return code, err
	}
	if err := s.execSQL("COMMIT"); err != nil {
		code := symbolCacheErrCode(s)
		_ = s.execSQL("ROLLBACK")
		return code, err
	}
	return 0, nil
}

// openSymbolCacheSQLite opens a symbol-cache database with strict owned-path
// checks and SQLITE_OPEN_NOFOLLOW, revalidating inode/owner/mode both before
// and after open/PRAGMA setup. Writable opens preserve DELETE rollback journal
// mode and a bounded busy timeout; callers set symbol-cache synchronous=OFF.
func openSymbolCacheSQLite(path string, writable bool) (*sqliteStore, error) {
	path = strings.TrimSpace(path)
	if path == "" || servicePathHasControl(path) || len(path) > 4096 {
		return nil, &symbolCacheOpenError{kind: symCacheOpenUnsafe, msg: "invalid symbol cache path"}
	}
	fi, err := os.Lstat(path)
	if err != nil {
		if !os.IsNotExist(err) || !writable {
			return nil, &symbolCacheOpenError{kind: symCacheOpenMissing, msg: "symbol cache store not accessible"}
		}
		f, cerr := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
		if cerr != nil {
			if os.IsExist(cerr) {
				fi, err = os.Lstat(path)
			} else {
				return nil, &symbolCacheOpenError{kind: symCacheOpenFailed, msg: "cannot create symbol cache store"}
			}
		} else {
			_ = f.Chmod(0o600)
			_ = f.Close()
			fi, err = os.Lstat(path)
		}
	}
	if err != nil || fi == nil {
		return nil, &symbolCacheOpenError{kind: symCacheOpenMissing, msg: "symbol cache store not accessible"}
	}
	if verr := validateSymbolCacheFileInfo(fi); verr != nil {
		return nil, &symbolCacheOpenError{kind: symCacheOpenUnsafe, msg: "symbol cache store is unsafe"}
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var db *C.sqlite3
	flags := C.int(C.SQLITE_OPEN_FULLMUTEX | C.SQLITE_OPEN_NOFOLLOW)
	if writable {
		flags |= C.SQLITE_OPEN_READWRITE | C.SQLITE_OPEN_CREATE
	} else {
		flags |= C.SQLITE_OPEN_READONLY
	}
	rc := C.trich_sym_open_v2(&db, cpath, flags)
	if rc != C.SQLITE_OK {
		if db != nil {
			C.sqlite3_close(db)
		}
		kind := symCacheOpenFailed
		if symbolCacheBusyCode(int(rc)) {
			kind = symCacheOpenBusy
		}
		return nil, &symbolCacheOpenError{kind: kind, msg: "cannot open symbol cache store"}
	}
	store := &sqliteStore{db: db}
	checkSame := func() bool {
		after, aerr := os.Lstat(path)
		if aerr != nil || validateSymbolCacheFileInfo(after) != nil || !os.SameFile(fi, after) {
			return false
		}
		fi = after
		return true
	}
	if !checkSame() {
		store.close()
		return nil, &symbolCacheOpenError{kind: symCacheOpenUnsafe, msg: "symbol cache store changed or unsafe"}
	}
	C.trich_sym_busy_timeout(store.db, C.int(symbolCacheBusyTimeoutMs))
	if writable {
		if err := store.execSQL("PRAGMA journal_mode=DELETE"); err != nil {
			code := symbolCacheErrCode(store)
			store.close()
			return nil, &symbolCacheOpenError{kind: symCacheOpenFailed, code: code, msg: "symbol cache journal setup failed"}
		}
		if err := store.execSQL("PRAGMA synchronous=FULL"); err != nil {
			code := symbolCacheErrCode(store)
			store.close()
			return nil, &symbolCacheOpenError{kind: symCacheOpenFailed, code: code, msg: "symbol cache durability setup failed"}
		}
		if !checkSame() {
			store.close()
			return nil, &symbolCacheOpenError{kind: symCacheOpenUnsafe, msg: "symbol cache store changed or unsafe"}
		}
	}
	return store, nil
}

func symbolCacheReadMeta(db *sqliteStore) (string, string, string, bool, error) {
	rows, err := db.queryRowsBind("SELECT key, value FROM meta WHERE key IN ('schema','version','provider_version')")
	if err != nil {
		return "", "", "", false, err
	}
	vals := make(map[string]string, len(rows))
	for _, row := range rows {
		vals[row["key"]] = row["value"]
	}
	schema, ok1 := vals["schema"]
	version, ok2 := vals["version"]
	provider, ok3 := vals["provider_version"]
	if !ok1 || !ok2 || !ok3 {
		return "", "", "", false, nil
	}
	return schema, version, provider, true, nil
}

func symbolCacheReadRowsCodeC(db *sqliteStore, sqlText string) (string, int, error) {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var out *C.uchar
	var outLen C.int
	maxBytes := C.int(symbolIndexCacheMaxFileBytes * 2)
	rc := C.trich_sym_read_files(db.db, csql, maxBytes, &out, &outLen)
	if rc != C.SQLITE_OK {
		if out != nil {
			C.trich_sym_free(unsafe.Pointer(out))
		}
		return "", int(rc), fmt.Errorf("symbol cache read failed")
	}
	if out == nil || outLen <= 0 {
		if out != nil {
			C.trich_sym_free(unsafe.Pointer(out))
		}
		return "", 0, nil
	}
	// One copy out of the C buffer; row/field slicing and payload strings below
	// are substrings of this immutable Go string (no per-column copies).
	data := C.GoStringN((*C.char)(unsafe.Pointer(out)), outLen)
	C.trich_sym_free(unsafe.Pointer(out))
	return data, 0, nil
}

func symbolCacheReadRowsC(db *sqliteStore, sqlText string) (string, error) {
	data, _, err := symbolCacheReadRowsCodeC(db, sqlText)
	return data, err
}

type symCacheByteReader struct {
	b   string
	pos int
}

func (r *symCacheByteReader) u8() (uint8, bool) {
	if r.pos >= len(r.b) {
		return 0, false
	}
	v := r.b[r.pos]
	r.pos++
	return v, true
}

func (r *symCacheByteReader) u32() (uint32, bool) {
	if r.pos > len(r.b)-4 {
		return 0, false
	}
	b := r.b[r.pos : r.pos+4]
	r.pos += 4
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24, true
}

func (r *symCacheByteReader) u64() (uint64, bool) {
	if r.pos > len(r.b)-8 {
		return 0, false
	}
	b := r.b[r.pos : r.pos+8]
	r.pos += 8
	var v uint64
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(b[i])
	}
	return v, true
}

func (r *symCacheByteReader) field() (string, bool) {
	n, ok := r.u32()
	if !ok || uint64(n) > uint64(len(r.b)-r.pos) {
		return "", false
	}
	v := r.b[r.pos : r.pos+int(n)]
	r.pos += int(n)
	return v, true
}

func (r *symCacheByteReader) str() (string, bool) {
	return r.field()
}

// forEachSymbolCacheRow walks the packed rows produced by trich_sym_read_files.
// Strings are substrings of the packed immutable buffer. It returns false when
// the row framing itself is truncated/malformed.
func forEachSymbolCacheRow(data string, fn func(*indexFile, string)) bool {
	r := &symCacheByteReader{b: data}
	for r.pos < len(data) {
		rootKey, ok := r.str()
		if !ok {
			return false
		}
		relPath, ok := r.str()
		if !ok {
			return false
		}
		language, ok := r.str()
		if !ok {
			return false
		}
		parserVersion, ok := r.str()
		if !ok {
			return false
		}
		contentSHA, ok := r.str()
		if !ok {
			return false
		}
		rootPath, ok := r.str()
		if !ok {
			return false
		}
		pathOut, ok := r.str()
		if !ok {
			return false
		}
		size, ok := r.u64()
		if !ok {
			return false
		}
		mtime, ok := r.u64()
		if !ok {
			return false
		}
		truncated, ok := r.u8()
		if !ok || truncated > 1 {
			return false
		}
		payload, ok := r.field()
		if !ok {
			return false
		}
		ent := &indexFile{
			RootKey: rootKey, RootRelPath: relPath, Language: language,
			ParserVersion: parserVersion, ContentHash: contentSHA,
			RootPath: rootPath, Path: pathOut,
			Size: int64(size), MtimeNs: int64(mtime), Truncated: truncated == 1,
		}
		fn(ent, payload)
	}
	return true
}

// sqliteSymbolCacheLoad reads the shared root-set symbol cache database.
// Corrupt, oversized, or version-mismatched owned files are removed safely and
// rebuilt cold. Unsafe paths/modes/ownership or transient SQLite busy/locked
// states are refused without removal so concurrent writers keep their cache.
func sqliteSymbolCacheLoad(path string, roots []symbolRoot) (map[string]*indexFile, bool, int) {
	out := map[string]*indexFile{}
	fi, err := os.Lstat(path)
	if err != nil {
		return out, false, 0
	}
	if validateSymbolCacheFileInfo(fi) != nil {
		return out, false, 0
	}
	if fi.Size() > symbolIndexCacheMaxFileBytes {
		return out, false, removeSymbolCacheFileIfSame(path, fi)
	}
	db, err := openSymbolCacheSQLite(path, false)
	if err != nil {
		kind := symbolCacheOpenKind(err)
		if kind == symCacheOpenMissing || kind == symCacheOpenUnsafe || kind == symCacheOpenBusy {
			return out, false, 0
		}
		return out, false, removeSymbolCacheFileIfSame(path, fi)
	}
	defer db.close()
	schema, version, provider, metaOK, metaErr := symbolCacheReadMeta(db)
	if metaErr != nil {
		if symbolCacheBusyCode(symbolCacheErrCode(db)) {
			return out, false, 0
		}
		// A concurrent cold writer creates the owned SQLite file first and
		// commits its tables/meta in one transaction; a reader that arrives
		// in that window sees an empty schema and must not delete the live
		// initializing cache. Only discard files that already contain user
		// tables/schema but fail meta validation.
		if symbolCacheSchemaUninitialized(db) {
			return out, false, 0
		}
		return out, false, removeSymbolCacheFileIfSame(path, fi)
	}
	if !metaOK ||
		schema != symbolIndexSchema || version != symbolCacheVersionText() || provider != symbolIndexProviderVersion {
		return out, false, removeSymbolCacheFileIfSame(path, fi)
	}
	rowData, rowCode, rowErr := symbolCacheReadRowsCodeC(db, symbolCacheSelectSQL)
	if rowErr != nil {
		if symbolCacheBusyCode(rowCode) || symbolCacheBusyCode(symbolCacheErrCode(db)) {
			return out, false, 0
		}
		return out, false, removeSymbolCacheFileIfSame(path, fi)
	}
	rootsByKey := make(map[string]symbolRoot, len(roots))
	for _, r := range roots {
		rootsByKey[symbolIndexRootKey(rootKeyCanon(r))] = r
	}
	framingOK := forEachSymbolCacheRow(rowData, func(ent *indexFile, payload string) {
		if !decodeSymbolCachePayloadText(payload, ent) {
			return
		}
		valid := validateCachedFileEntry(ent, rootsByKey)
		if valid == nil {
			return
		}
		if valid.RootKey != ent.RootKey || valid.RootRelPath != ent.RootRelPath {
			return
		}
		out[valid.RootKey+"\x00"+valid.RootRelPath] = valid
	})
	if !framingOK {
		return out, false, removeSymbolCacheFileIfSame(path, fi)
	}
	return out, true, 0
}

func symbolCachePrepare(db *sqliteStore, sqlText string) (*C.sqlite3_stmt, error) {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(db.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return nil, fmt.Errorf("prepare failed")
	}
	return stmt, nil
}

func symbolCacheBindText(stmt *C.sqlite3_stmt, idx int, s string) bool {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	return C.trich_sym_bind_text(stmt, C.int(idx), cs, C.int(len(s))) == C.SQLITE_OK
}

func symbolCacheBindBlob(stmt *C.sqlite3_stmt, idx int, data []byte) bool {
	if len(data) == 0 {
		empty := C.CBytes([]byte{})
		defer C.free(empty)
		return C.trich_sym_bind_blob(stmt, C.int(idx), empty, 0) == C.SQLITE_OK
	}
	p := C.CBytes(data)
	defer C.free(p)
	return C.trich_sym_bind_blob(stmt, C.int(idx), p, C.int(len(data))) == C.SQLITE_OK
}

func symbolCacheResetStmt(stmt *C.sqlite3_stmt) {
	C.sqlite3_reset(stmt)
	C.sqlite3_clear_bindings(stmt)
}

func symbolCacheBindRow(stmt *C.sqlite3_stmt, rootKey, rel string, f *indexFile, payload []byte) bool {
	return symbolCacheBindText(stmt, 1, rootKey) &&
		symbolCacheBindText(stmt, 2, rel) &&
		symbolCacheBindText(stmt, 3, f.Language) &&
		symbolCacheBindText(stmt, 4, f.ParserVersion) &&
		symbolCacheBindText(stmt, 5, f.ContentHash) &&
		symbolCacheBindText(stmt, 6, f.RootPath) &&
		symbolCacheBindText(stmt, 7, f.Path) &&
		C.sqlite3_bind_int64(stmt, 8, C.sqlite3_int64(f.Size)) == C.SQLITE_OK &&
		C.sqlite3_bind_int64(stmt, 9, C.sqlite3_int64(f.MtimeNs)) == C.SQLITE_OK &&
		C.sqlite3_bind_int64(stmt, 10, C.sqlite3_int64(boolInt(f.Truncated))) == C.SQLITE_OK &&
		symbolCacheBindBlob(stmt, 11, payload)
}

func symbolCacheBytesPtr(b []byte) *C.uchar {
	if len(b) == 0 {
		return nil
	}
	return (*C.uchar)(unsafe.Pointer(&b[0]))
}

func symbolCachePackText(dst []byte, bounds *[14]C.uint, idx int, s string) []byte {
	bounds[idx*2] = C.uint(len(dst))
	dst = append(dst, s...)
	bounds[idx*2+1] = C.uint(len(s))
	return dst
}

// symbolCacheBindRowStepPacked packs all seven row text fields into dst and
// binds/steps/resets the whole row (text fields, blob and numeric columns) in
// one cgo call, avoiding per-field C.CString/CBytes allocations and extra cgo
// transitions. SQLITE_TRANSIENT copies the buffers inside the call so
// dst/bounds can be reused for the next row. Negative results are bind
// failures; other non-SQLITE_DONE results are step failures.
func symbolCacheBindRowStepPacked(stmt *C.sqlite3_stmt, dst []byte, bounds *[14]C.uint, blob []byte, f *indexFile) C.int {
	rc := C.trich_sym_bind_row_step_packed(stmt,
		symbolCacheBytesPtr(dst), C.int(len(dst)), &bounds[0],
		symbolCacheBytesPtr(blob), C.int(len(blob)),
		C.sqlite3_int64(f.Size), C.sqlite3_int64(f.MtimeNs), C.int(boolInt(f.Truncated)))
	return rc
}

func symbolCacheBindDeleteStepPacked(stmt *C.sqlite3_stmt, dst []byte, rootKey, rel string, bounds *[4]C.uint) C.int {
	bounds[0] = 0
	bounds[1] = C.uint(len(rootKey))
	bounds[2] = C.uint(len(rootKey))
	bounds[3] = C.uint(len(rel))
	return C.trich_sym_bind_delete_step_packed(stmt,
		symbolCacheBytesPtr(dst), C.int(len(dst)), &bounds[0])
}

func symbolCacheStringPtr(s string) *C.char {
	if len(s) == 0 {
		return nil
	}
	return (*C.char)(unsafe.Pointer(unsafe.StringData(s)))
}

func symbolCacheSchemaReady(db *sqliteStore) bool {
	if db == nil || db.db == nil {
		return false
	}
	schema := symbolIndexSchema
	version := symbolCacheVersionText()
	provider := symbolIndexProviderVersion
	rc := C.trich_sym_cache_schema_ready(db.db,
		symbolCacheStringPtr(schema), C.int(len(schema)),
		symbolCacheStringPtr(version), C.int(len(version)),
		symbolCacheStringPtr(provider), C.int(len(provider)))
	return rc == 1
}

func discardCorruptSymbolCache(path string, fi os.FileInfo) bool {
	if fi == nil || validateSymbolCacheFileInfo(fi) != nil {
		return false
	}
	return removeSymbolCacheFileIfSame(path, fi) > 0
}

func sqliteSymbolCacheWrite(path string, dirty map[string]bool, files map[string]*indexFile) error {
	return sqliteSymbolCacheWriteAttempt(path, dirty, files, true, nil)
}

func sqliteSymbolCacheWriteAttempt(path string, dirty map[string]bool, files map[string]*indexFile, allowReplaceCorrupt bool, prior os.FileInfo) error {
	fi, statErr := os.Lstat(path)
	if statErr == nil {
		if validateSymbolCacheFileInfo(fi) != nil {
			return &symbolCacheOpenError{kind: symCacheOpenUnsafe, msg: "symbol cache store is unsafe"}
		}
		prior = fi
		if fi.Size() > symbolIndexCacheMaxFileBytes {
			if removeSymbolCacheFileIfSame(path, fi) == 0 {
				return &symbolCacheOpenError{kind: symCacheOpenUnsafe, msg: "cannot discard oversized symbol cache"}
			}
			prior = nil
		}
	} else if !os.IsNotExist(statErr) {
		return &symbolCacheOpenError{kind: symCacheOpenMissing, msg: "symbol cache store not accessible"}
	}
	db, err := openSymbolCacheSQLite(path, true)
	if err != nil {
		code := symbolCacheOpenErrCode(err)
		if allowReplaceCorrupt && symbolCacheCorruptCode(code) && discardCorruptSymbolCache(path, prior) {
			return sqliteSymbolCacheWriteAttempt(path, dirty, files, false, nil)
		}
		return err
	}
	closed := false
	closeDB := func() {
		if !closed {
			db.close()
			closed = true
		}
	}
	defer closeDB()
	// Symbol cache entries are rebuildable, so avoid durable-catalog fsync
	// costs while keeping the sidecar-free rollback journal for atomic
	// statement batches. Corrupt/partial caches are discarded on load.
	_ = db.execSQL("PRAGMA synchronous=OFF")
	errCode, err := withSymbolCacheTx(db, func(tx *sqliteStore) error {
		// Reuse existing schema/meta when it already matches this build; only
		// create tables and rewrite meta for a fresh or mismatched cache DB.
		if !symbolCacheSchemaReady(tx) {
			for _, stmt := range strings.Split(symbolCacheTablesSQL, ";") {
				if strings.TrimSpace(stmt) == "" {
					continue
				}
				if err := tx.execSQL(stmt); err != nil {
					return err
				}
			}
			if err := tx.execSQL(
				"INSERT OR REPLACE INTO meta(key,value) VALUES('schema',?),('version',?),('provider_version',?)",
				symbolIndexSchema, symbolCacheVersionText(), symbolIndexProviderVersion); err != nil {
				return err
			}
		}
		if len(dirty) == 0 {
			return nil
		}
		upsert, err := symbolCachePrepare(tx, symbolCacheUpsertSQL)
		if err != nil {
			return err
		}
		defer C.sqlite3_finalize(upsert)
		del, err := symbolCachePrepare(tx, symbolCacheDeleteSQL)
		if err != nil {
			return err
		}
		defer C.sqlite3_finalize(del)
		var scratch []byte
		var bounds [14]C.uint
		var delBounds [4]C.uint
		for key := range dirty {
			rootKey, rel, ok := strings.Cut(key, "\x00")
			if !ok {
				continue
			}
			f := files[key]
			if f == nil {
				scratch = append(scratch[:0], rootKey...)
				scratch = append(scratch, rel...)
				rc := symbolCacheBindDeleteStepPacked(del, scratch, rootKey, rel, &delBounds)
				if rc < 0 {
					return fmt.Errorf("bind failed")
				}
				if rc != C.SQLITE_DONE {
					return fmt.Errorf("step failed")
				}
				continue
			}
			payload := encodeSymbolCachePayload(f)
			if len(payload) > symbolIndexCacheMaxFileBytes {
				return errSymbolCacheTooLarge
			}
			scratch = scratch[:0]
			scratch = symbolCachePackText(scratch, &bounds, 0, rootKey)
			scratch = symbolCachePackText(scratch, &bounds, 1, rel)
			scratch = symbolCachePackText(scratch, &bounds, 2, f.Language)
			scratch = symbolCachePackText(scratch, &bounds, 3, f.ParserVersion)
			scratch = symbolCachePackText(scratch, &bounds, 4, f.ContentHash)
			scratch = symbolCachePackText(scratch, &bounds, 5, f.RootPath)
			scratch = symbolCachePackText(scratch, &bounds, 6, f.Path)
			rc := symbolCacheBindRowStepPacked(upsert, scratch, &bounds, payload, f)
			if rc < 0 {
				return fmt.Errorf("bind failed")
			}
			if rc != C.SQLITE_DONE {
				return fmt.Errorf("step failed")
			}
		}
		return nil
	})
	if err != nil {
		closeDB()
		if allowReplaceCorrupt && !errors.Is(err, errSymbolCacheTooLarge) &&
			symbolCacheCorruptCode(errCode) && discardCorruptSymbolCache(path, prior) {
			return sqliteSymbolCacheWriteAttempt(path, dirty, files, false, nil)
		}
		return err
	}
	if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode().IsRegular() &&
		fi.Mode()&os.ModeSymlink == 0 && symbolCacheFileInfoOwned(fi) &&
		fi.Size() > symbolIndexCacheMaxFileBytes {
		if removeSymbolCacheFileIfSame(path, fi) == 0 {
			return errSymbolCacheTooLarge
		}
		return errSymbolCacheTooLarge
	}
	return nil
}

// symbolCacheTestRead returns the cache metadata and entries for tests without
// requiring tests to import cgo helpers directly.
func symbolCacheTestRead(path string) (string, string, string, []*indexFile, error) {
	db, err := openSymbolCacheSQLite(path, false)
	if err != nil {
		return "", "", "", nil, err
	}
	defer db.close()
	schema, version, provider, ok, err := symbolCacheReadMeta(db)
	if err != nil || !ok {
		return schema, version, provider, nil, err
	}
	rowData, err := symbolCacheReadRowsC(db, symbolCacheSelectSQL+" ORDER BY root_key, rel_path")
	if err != nil {
		return schema, version, provider, nil, err
	}
	entries := []*indexFile{}
	decodeFailed := false
	framingOK := forEachSymbolCacheRow(rowData, func(ent *indexFile, payload string) {
		if !decodeSymbolCachePayloadText(payload, ent) {
			decodeFailed = true
			return
		}
		entries = append(entries, ent)
	})
	if !framingOK || decodeFailed {
		return schema, version, provider, nil, fmt.Errorf("symbol cache entry malformed")
	}
	return schema, version, provider, entries, nil
}

func symbolCacheTestSetVersion(path, version string) error {
	db, err := openSymbolCacheSQLite(path, true)
	if err != nil {
		return err
	}
	defer db.close()
	_ = db.execSQL("PRAGMA synchronous=OFF")
	for _, stmt := range strings.Split(symbolCacheTablesSQL, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if err := db.execSQL(stmt); err != nil {
			return err
		}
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
