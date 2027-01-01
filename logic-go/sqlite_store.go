//go:build cgo

package logic

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>

static int trich_bind_text(sqlite3_stmt *stmt, int idx, const char *s) {
	return sqlite3_bind_text(stmt, idx, s, -1, SQLITE_TRANSIENT);
}

static int trich_backup_db(sqlite3 *dst, sqlite3 *src) {
	sqlite3_backup *b = sqlite3_backup_init(dst, "main", src, "main");
	if (!b) return SQLITE_ERROR;
	int rc;
	for (int i = 0; i < 10000; i++) {
		rc = sqlite3_backup_step(b, -1);
		if (rc == SQLITE_DONE) break;
		if (rc == SQLITE_BUSY || rc == SQLITE_LOCKED) {
			sqlite3_sleep(10);
			continue;
		}
		if (rc != SQLITE_OK) {
			sqlite3_backup_finish(b);
			return rc;
		}
	}
	if (rc != SQLITE_DONE) {
		sqlite3_backup_finish(b);
		return rc;
	}
	return sqlite3_backup_finish(b);
}
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type sqliteStore struct {
	db *C.sqlite3
}

func openSQLiteStoreReadOnly(path string) (*sqliteStore, error) {
	path = strings.TrimSpace(path)
	if path == "" || servicePathHasControl(path) || len(path) > 4096 {
		return nil, fmt.Errorf("invalid store path")
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("store not accessible")
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("store is not a regular file")
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var db *C.sqlite3
	flags := C.int(C.SQLITE_OPEN_READONLY | C.SQLITE_OPEN_FULLMUTEX)
	rc := C.sqlite3_open_v2(cpath, &db, flags, nil)
	if rc != C.SQLITE_OK {
		if db != nil {
			C.sqlite3_close(db)
		}
		return nil, fmt.Errorf("cannot open store")
	}
	C.sqlite3_busy_timeout(db, 250)
	return &sqliteStore{db: db}, nil
}

type sqliteOperationError struct {
	Code    int
	Message string
}

func (e *sqliteOperationError) Error() string { return e.Message }

func sqliteOperationCode(err error) (int, bool) {
	var op *sqliteOperationError
	if errors.As(err, &op) {
		return op.Code, true
	}
	return 0, false
}

func (s *sqliteStore) legacyError(rc C.int, fallback string) error {
	code := int(rc)
	msg := ""
	if s != nil && s.db != nil {
		if ec := int(C.sqlite3_errcode(s.db)); ec != 0 {
			code = ec
		}
		msg = strings.TrimSpace(C.GoString(C.sqlite3_errmsg(s.db)))
	}
	if code == 0 {
		code = int(C.SQLITE_ERROR)
	}
	if msg == "" {
		msg = fallback
	}
	return &sqliteOperationError{Code: code, Message: msg}
}

// openLegacySQLiteReadOnly opens a migration source database read-only without
// creating sidecars or modifying the file. Callers validate ownership/type/
// sidecars before calling.
func openLegacySQLiteReadOnly(path string) (*sqliteStore, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var db *C.sqlite3
	flags := C.int(C.SQLITE_OPEN_READONLY | C.SQLITE_OPEN_FULLMUTEX)
	rc := C.sqlite3_open_v2(cpath, &db, flags, nil)
	if rc != C.SQLITE_OK {
		op := &sqliteOperationError{Code: int(rc), Message: "cannot open database"}
		if db != nil {
			if ec := int(C.sqlite3_errcode(db)); ec != 0 {
				op.Code = ec
			}
			if msg := strings.TrimSpace(C.GoString(C.sqlite3_errmsg(db))); msg != "" {
				op.Message = msg
			}
			C.sqlite3_close(db)
		}
		return nil, op
	}
	return &sqliteStore{db: db}, nil
}

func (s *sqliteStore) legacyExec(sqlText string) error {
	if s == nil || s.db == nil {
		return &sqliteOperationError{Code: int(C.SQLITE_MISUSE), Message: "store closed"}
	}
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return s.legacyError(rc, "prepare failed")
	}
	defer C.sqlite3_finalize(stmt)
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_ROW {
			continue
		}
		if rc == C.SQLITE_DONE {
			return nil
		}
		return s.legacyError(rc, "step failed")
	}
}

// legacyQuery returns rows with exact column names (no case folding) and
// typed SQLite cells so migration can preserve lossless values, including
// blobs and big integers.
func (s *sqliteStore) legacyQuery(sqlText string) ([]map[string]legacySQLiteCell, []string, error) {
	if s == nil || s.db == nil {
		return nil, nil, &sqliteOperationError{Code: int(C.SQLITE_MISUSE), Message: "store closed"}
	}
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return nil, nil, s.legacyError(rc, "prepare failed")
	}
	defer C.sqlite3_finalize(stmt)
	ncols := int(C.sqlite3_column_count(stmt))
	names := make([]string, ncols)
	for i := 0; i < ncols; i++ {
		if name := C.sqlite3_column_name(stmt, C.int(i)); name != nil {
			names[i] = C.GoString((*C.char)(unsafe.Pointer(name)))
		}
	}
	out := []map[string]legacySQLiteCell{}
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return nil, nil, s.legacyError(rc, "step failed")
		}
		row := make(map[string]legacySQLiteCell, ncols)
		for i := 0; i < ncols; i++ {
			col := C.int(i)
			var cell legacySQLiteCell
			switch C.sqlite3_column_type(stmt, col) {
			case C.SQLITE_NULL:
				cell.Kind = legacyCellNull
			case C.SQLITE_INTEGER:
				cell.Kind = legacyCellInt
				cell.Int = int64(C.sqlite3_column_int64(stmt, col))
			case C.SQLITE_FLOAT:
				cell.Kind = legacyCellFloat
				cell.Float = float64(C.sqlite3_column_double(stmt, col))
			case C.SQLITE_BLOB:
				cell.Kind = legacyCellBlob
				n := int(C.sqlite3_column_bytes(stmt, col))
				if n > 0 {
					if ptr := C.sqlite3_column_blob(stmt, col); ptr != nil {
						cell.Blob = C.GoBytes(ptr, C.int(n))
					}
				}
				if cell.Blob == nil {
					cell.Blob = []byte{}
				}
			default:
				cell.Kind = legacyCellText
				ptr := C.sqlite3_column_text(stmt, col)
				n := int(C.sqlite3_column_bytes(stmt, col))
				if ptr != nil && n > 0 {
					cell.Text = C.GoStringN((*C.char)(unsafe.Pointer(ptr)), C.int(n))
				}
			}
			row[names[i]] = cell
		}
		out = append(out, row)
	}
	return out, names, nil
}

func (s *sqliteStore) close() {
	if s != nil && s.db != nil {
		C.sqlite3_close(s.db)
		s.db = nil
	}
}

func (s *sqliteStore) queryScalarText(sqlText string, bind ...string) (string, bool, error) {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return "", false, fmt.Errorf("prepare failed")
	}
	defer C.sqlite3_finalize(stmt)
	for i, arg := range bind {
		ca := C.CString(arg)
		rc := C.trich_bind_text(stmt, C.int(i+1), ca)
		C.free(unsafe.Pointer(ca))
		if rc != C.SQLITE_OK {
			return "", false, fmt.Errorf("bind failed")
		}
	}
	rc := C.sqlite3_step(stmt)
	if rc == C.SQLITE_DONE {
		return "", false, nil
	}
	if rc != C.SQLITE_ROW {
		return "", false, fmt.Errorf("step failed")
	}
	if C.sqlite3_column_type(stmt, 0) == C.SQLITE_NULL {
		return "", false, nil
	}
	ptr := C.sqlite3_column_text(stmt, 0)
	if ptr == nil {
		return "", false, nil
	}
	return C.GoString((*C.char)(unsafe.Pointer(ptr))), true, nil
}

func (s *sqliteStore) queryRows(sqlText string) ([]map[string]string, error) {
	return s.queryRowsBind(sqlText)
}

func (s *sqliteStore) queryRowsBind(sqlText string, bind ...string) ([]map[string]string, error) {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return nil, fmt.Errorf("prepare failed")
	}
	defer C.sqlite3_finalize(stmt)
	for i, arg := range bind {
		ca := C.CString(arg)
		rc := C.trich_bind_text(stmt, C.int(i+1), ca)
		C.free(unsafe.Pointer(ca))
		if rc != C.SQLITE_OK {
			return nil, fmt.Errorf("bind failed")
		}
	}
	ncols := int(C.sqlite3_column_count(stmt))
	names := make([]string, ncols)
	for i := 0; i < ncols; i++ {
		n := C.GoString(C.sqlite3_column_name(stmt, C.int(i)))
		names[i] = strings.ToLower(strings.TrimSpace(n))
	}
	out := []map[string]string{}
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return nil, fmt.Errorf("step failed")
		}
		row := make(map[string]string, ncols)
		for i := 0; i < ncols; i++ {
			if C.sqlite3_column_type(stmt, C.int(i)) == C.SQLITE_NULL {
				row[names[i]] = ""
				continue
			}
			ptr := C.sqlite3_column_text(stmt, C.int(i))
			if ptr == nil {
				row[names[i]] = ""
				continue
			}
			row[names[i]] = C.GoString((*C.char)(unsafe.Pointer(ptr)))
		}
		out = append(out, row)
	}
	return out, nil
}

// sqliteColumnText reads one cell as the exact string queryRowsBind produced:
// NULL and nil column_text become "", while other storage classes go through
// SQLite's text rendering and C-string semantics (truncated at the first NUL).
func sqliteColumnText(stmt *C.sqlite3_stmt, col C.int) string {
	if C.sqlite3_column_type(stmt, col) == C.SQLITE_NULL {
		return ""
	}
	ptr := C.sqlite3_column_text(stmt, col)
	if ptr == nil {
		return ""
	}
	n := int(C.sqlite3_column_bytes(stmt, col))
	if n <= 0 {
		return ""
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), n)
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

type sqliteRowScanner struct {
	stmt *C.sqlite3_stmt
}

func (r *sqliteRowScanner) Text(col int) string {
	return sqliteColumnText(r.stmt, C.int(col))
}

// Bytes returns a temporary read-only view of a cell's bytes (truncated at the
// first NUL, matching sqliteColumnText). The slice is only valid until the next
// sqlite3_step and must not be retained.
func (r *sqliteRowScanner) Bytes(col int) []byte {
	c := C.int(col)
	if C.sqlite3_column_type(r.stmt, c) == C.SQLITE_NULL {
		return nil
	}
	n := int(C.sqlite3_column_bytes(r.stmt, c))
	if n <= 0 {
		return nil
	}
	ptr := C.sqlite3_column_blob(r.stmt, c)
	if ptr == nil {
		return nil
	}
	b := unsafe.Slice((*byte)(ptr), n)
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return b
}

// Cell mirrors queryTypedRowsBind's typed cell conversion for one column.
func (r *sqliteRowScanner) Cell(col int) sqliteCell {
	c := C.int(col)
	switch C.sqlite3_column_type(r.stmt, c) {
	case C.SQLITE_NULL:
		return sqliteCell{Kind: sqliteCellNull}
	case C.SQLITE_INTEGER:
		return sqliteCell{Kind: sqliteCellInt, Int: int64(C.sqlite3_column_int64(r.stmt, c))}
	case C.SQLITE_FLOAT:
		return sqliteCell{Kind: sqliteCellFloat, Float: float64(C.sqlite3_column_double(r.stmt, c))}
	default:
		return sqliteCell{Kind: sqliteCellText, Text: sqliteColumnText(r.stmt, c)}
	}
}

func bindSQLiteText(stmt *C.sqlite3_stmt, bind []string) error {
	for i, arg := range bind {
		ca := C.CString(arg)
		rc := C.trich_bind_text(stmt, C.int(i+1), ca)
		C.free(unsafe.Pointer(ca))
		if rc != C.SQLITE_OK {
			return fmt.Errorf("bind failed")
		}
	}
	return nil
}

func (s *sqliteStore) sqliteStepError(fallback string) error {
	msg := strings.TrimSpace(C.GoString(C.sqlite3_errmsg(s.db)))
	if msg == "" {
		msg = fallback
	}
	return fmt.Errorf("%s", msg)
}

// queryDirect prepares once and invokes fn per row without materializing
// intermediate map[string]string / map[string]sqliteCell rows. errMsg selects
// queryTypedRowsBind-style SQLite error text instead of generic messages.
func (s *sqliteStore) queryDirect(sqlText string, bind []string, errMsg bool, fn func(*sqliteRowScanner) error) error {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		if errMsg {
			return s.sqliteStepError("prepare failed")
		}
		return fmt.Errorf("prepare failed")
	}
	defer C.sqlite3_finalize(stmt)
	if err := bindSQLiteText(stmt, bind); err != nil {
		return err
	}
	scanner := &sqliteRowScanner{stmt: stmt}
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_DONE {
			return nil
		}
		if rc != C.SQLITE_ROW {
			if errMsg {
				return s.sqliteStepError("step failed")
			}
			return fmt.Errorf("step failed")
		}
		if err := fn(scanner); err != nil {
			return err
		}
	}
}

// sqliteCell is one typed result value from a read-only opencode query.
// NULL is distinct from empty text so status/watch can preserve JSON nulls.
type sqliteCellKind int

const (
	sqliteCellNull sqliteCellKind = iota
	sqliteCellInt
	sqliteCellFloat
	sqliteCellText
)

type sqliteCell struct {
	Kind  sqliteCellKind
	Int   int64
	Float float64
	Text  string
}

// validateSQL prepares a statement (without executing or binding) so callers
// can surface table/column errors before iterating rows, matching Node's
// upfront db.prepare(...) behavior.
func (s *sqliteStore) validateSQL(sqlText string) error {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		msg := strings.TrimSpace(C.GoString(C.sqlite3_errmsg(s.db)))
		if msg == "" {
			msg = "prepare failed"
		}
		return fmt.Errorf("%s", msg)
	}
	C.sqlite3_finalize(stmt)
	return nil
}

func (s *sqliteStore) queryTypedRowsBind(sqlText string, bind ...string) ([]map[string]sqliteCell, error) {
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		msg := strings.TrimSpace(C.GoString(C.sqlite3_errmsg(s.db)))
		if msg == "" {
			msg = "prepare failed"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	defer C.sqlite3_finalize(stmt)
	for i, arg := range bind {
		ca := C.CString(arg)
		rc := C.trich_bind_text(stmt, C.int(i+1), ca)
		C.free(unsafe.Pointer(ca))
		if rc != C.SQLITE_OK {
			return nil, fmt.Errorf("bind failed")
		}
	}
	ncols := int(C.sqlite3_column_count(stmt))
	names := make([]string, ncols)
	for i := 0; i < ncols; i++ {
		names[i] = strings.ToLower(strings.TrimSpace(C.GoString(C.sqlite3_column_name(stmt, C.int(i)))))
	}
	out := []map[string]sqliteCell{}
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			msg := strings.TrimSpace(C.GoString(C.sqlite3_errmsg(s.db)))
			if msg == "" {
				msg = "step failed"
			}
			return nil, fmt.Errorf("%s", msg)
		}
		row := make(map[string]sqliteCell, ncols)
		for i := 0; i < ncols; i++ {
			switch C.sqlite3_column_type(stmt, C.int(i)) {
			case C.SQLITE_NULL:
				row[names[i]] = sqliteCell{Kind: sqliteCellNull}
			case C.SQLITE_INTEGER:
				row[names[i]] = sqliteCell{Kind: sqliteCellInt, Int: int64(C.sqlite3_column_int64(stmt, C.int(i)))}
			case C.SQLITE_FLOAT:
				row[names[i]] = sqliteCell{Kind: sqliteCellFloat, Float: float64(C.sqlite3_column_double(stmt, C.int(i)))}
			default:
				ptr := C.sqlite3_column_text(stmt, C.int(i))
				text := ""
				if ptr != nil {
					text = C.GoString((*C.char)(unsafe.Pointer(ptr)))
				}
				row[names[i]] = sqliteCell{Kind: sqliteCellText, Text: text}
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func (s *sqliteStore) execSQL(sqlText string, bind ...string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("store closed")
	}
	csql := C.CString(sqlText)
	defer C.free(unsafe.Pointer(csql))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, csql, -1, &stmt, nil); rc != C.SQLITE_OK {
		return fmt.Errorf("prepare failed")
	}
	defer C.sqlite3_finalize(stmt)
	for i, arg := range bind {
		ca := C.CString(arg)
		rc := C.trich_bind_text(stmt, C.int(i+1), ca)
		C.free(unsafe.Pointer(ca))
		if rc != C.SQLITE_OK {
			return fmt.Errorf("bind failed")
		}
	}
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_DONE {
			return nil
		}
		if rc == C.SQLITE_ROW {
			continue
		}
		return fmt.Errorf("step failed")
	}
}

func (s *sqliteStore) queryScalarTextBind(sqlText string, bind ...string) (string, bool, error) {
	rows, err := s.queryRowsBind(sqlText, bind...)
	if err != nil {
		return "", false, err
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	for _, v := range rows[0] {
		return v, true, nil
	}
	return "", false, nil
}

func withSQLiteTx(s *sqliteStore, fn func(*sqliteStore) error) error {
	if err := s.execSQL("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := fn(s); err != nil {
		_ = s.execSQL("ROLLBACK")
		return err
	}
	return s.execSQL("COMMIT")
}

func (s *sqliteStore) tableColumns(table string) map[string]bool {
	cols := map[string]bool{}
	if table == "" {
		return cols
	}
	_ = s.queryDirect("PRAGMA table_info("+table+")", nil, false, func(sc *sqliteRowScanner) error {
		if name := strings.ToLower(strings.TrimSpace(sc.Text(1))); name != "" {
			cols[name] = true
		}
		return nil
	})
	return cols
}

func (s *sqliteStore) firstTable(candidates ...string) (string, map[string]bool) {
	for _, t := range candidates {
		cols := s.tableColumns(t)
		if len(cols) > 0 {
			return t, cols
		}
	}
	return "", nil
}

func storeIntColumnString(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	var v int64
	if _, err := fmt.Sscanf(raw, "%d", &v); err != nil {
		return 0
	}
	return v
}

func storeIntColumn(row map[string]string, col string) int64 {
	return storeIntColumnString(row[col])
}

// sqliteColumnStoreInt matches storeIntColumn on a queryRowsBind row: integer
// cells read directly, other storage classes go through SQLite's text form.
func sqliteColumnStoreInt(stmt *C.sqlite3_stmt, col C.int) int64 {
	switch C.sqlite3_column_type(stmt, col) {
	case C.SQLITE_NULL:
		return 0
	case C.SQLITE_INTEGER:
		return int64(C.sqlite3_column_int64(stmt, col))
	default:
		return storeIntColumnString(sqliteColumnText(stmt, col))
	}
}

func parseStoreModel(raw string) (string, string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return "", "", ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return "", "", ""
	}
	get := func(k string) string {
		if v, ok := m[k].(string); ok {
			return sanitizeCatalogTextFast(v, MaxOpenCodeCatalogID)
		}
		return ""
	}
	return get("id"), get("providerID"), get("variant")
}

// readOpenCodeStoreSessions lists bounded session metadata from an opencode
// SQLite store without starting a container/server. It detects session_v2 or
// session schemas and never mutates the file.
func readOpenCodeStoreSessions(path string, limit int) ([]storeSessionInfo, error) {
	if limit <= 0 || limit > MaxCodeSessionList {
		limit = MaxCodeSessionList
	}
	st, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer st.close()
	table, cols := st.firstTable("session_v2", "session")
	if table == "" || cols["id"] == false {
		return nil, fmt.Errorf("no session table")
	}
	selectExpr := []string{"id"}
	has := func(c string) bool { return cols[c] }
	if has("title") {
		selectExpr = append(selectExpr, "title")
	} else {
		selectExpr = append(selectExpr, "'' AS title")
	}
	if has("parent_id") {
		selectExpr = append(selectExpr, "parent_id")
	} else {
		selectExpr = append(selectExpr, "'' AS parent_id")
	}
	if has("agent") {
		selectExpr = append(selectExpr, "agent")
	} else {
		selectExpr = append(selectExpr, "'' AS agent")
	}
	if has("model") {
		selectExpr = append(selectExpr, "model")
	} else {
		selectExpr = append(selectExpr, "'' AS model")
	}
	if has("directory") {
		selectExpr = append(selectExpr, "directory")
	} else {
		selectExpr = append(selectExpr, "'' AS directory")
	}
	if has("time_created") {
		selectExpr = append(selectExpr, "time_created")
	} else {
		selectExpr = append(selectExpr, "0 AS time_created")
	}
	if has("time_updated") {
		selectExpr = append(selectExpr, "time_updated")
	} else {
		selectExpr = append(selectExpr, "0 AS time_updated")
	}
	order := "id"
	if has("time_updated") {
		order = "time_updated DESC, id DESC"
	}
	sqlText := fmt.Sprintf("SELECT %s FROM %s ORDER BY %s LIMIT %d",
		strings.Join(selectExpr, ", "), table, order, limit)
	out := make([]storeSessionInfo, 0, 16)
	if limit < 16 {
		out = make([]storeSessionInfo, 0, limit)
	}
	sids := make([]string, 0, cap(out))
	err = st.queryDirect(sqlText, nil, false, func(sc *sqliteRowScanner) error {
		sid := sanitizeCatalogTextFast(strings.TrimSpace(sc.Text(0)), 256)
		if sid == "" {
			return nil
		}
		title := sanitizeCatalogTextFast(strings.TrimSpace(sc.Text(1)), 240)
		if title == "" {
			title = sid
		}
		modelID, provider, variant := parseStoreModel(sc.Text(4))
		out = append(out, storeSessionInfo{
			SessionID: sid,
			ParentID:  sanitizeCatalogTextFast(strings.TrimSpace(sc.Text(2)), 256),
			Title:     title,
			Agent:     sanitizeCatalogTextFast(strings.TrimSpace(sc.Text(3)), MaxOpenCodeCatalogID),
			Model:     modelID, Provider: provider, Variant: variant,
			Directory: sanitizeCatalogTextFast(strings.TrimSpace(sc.Text(5)), 4096),
			CreatedAt: sqliteColumnStoreInt(sc.stmt, 6),
			UpdatedAt: sqliteColumnStoreInt(sc.stmt, 7),
		})
		sids = append(sids, sid)
		return nil
	})
	if err != nil {
		return nil, err
	}
	msgTable, msgCols := st.firstTable("session_message")
	hasMsg := msgTable != "" && msgCols["session_id"] && msgCols["type"] && msgCols["data"] && msgCols["seq"]
	if hasMsg && len(sids) > 0 {
		// Batch the first/last preview lookups per returned session into
		// grouped reads instead of two prepared queries per session (N+1).
		firstExpr := "json_extract(data, '$.text')"
		// COALESCE treats NULL seq like SQLite ORDER BY: ASC first, DESC last.
		const seqKey = "COALESCE(seq, -9223372036854775807)"
		firsts := readSessionMessageBulkText(st, sids, firstExpr, "MIN("+seqKey+")",
			"type = 'user' AND "+firstExpr+" IS NOT NULL", "ASC")
		lastExpr := "COALESCE(json_extract(data, '$.text'), json_extract(data, '$.content[0].text'))"
		lasts := readSessionMessageBulkText(st, sids, lastExpr, "MAX("+seqKey+")",
			"type IN ('user', 'assistant') AND "+lastExpr+" IS NOT NULL", "DESC")
		for i := range out {
			if first, ok := firsts[out[i].SessionID]; ok {
				out[i].FirstMessage = sanitizeCatalogTextFast(strings.TrimSpace(first), 240)
			}
			if last, ok := lasts[out[i].SessionID]; ok {
				out[i].LastMessage = sanitizeCatalogTextFast(strings.TrimSpace(last), 240)
			}
		}
	}
	return out, nil
}

const sessionMessageBulkChunk = 400

// readSessionMessageBulkText runs one grouped query per bounded session-id
// chunk. Under SQLite's bare-column rule the single MIN/MAX aggregate makes
// msg_text come from the row with the minimum/maximum seq for that session,
// matching the previous ORDER BY seq ASC/DESC LIMIT 1 queries. If a grouped
// chunk fails (e.g. malformed JSON in one message row) it falls back to the
// old per-session best-effort scalar lookups so one bad row cannot blank every
// preview in the chunk.
func readSessionMessageBulkText(st *sqliteStore, sids []string, expr, agg, where, order string) map[string]string {
	out := make(map[string]string, len(sids))
	for start := 0; start < len(sids); start += sessionMessageBulkChunk {
		end := start + sessionMessageBulkChunk
		if end > len(sids) {
			end = len(sids)
		}
		chunk := sids[start:end]
		marks := make([]string, len(chunk))
		for i := range marks {
			marks[i] = "?"
		}
		sqlText := fmt.Sprintf(
			"SELECT session_id, %s AS msg_text, %s AS msg_seq FROM session_message WHERE session_id IN (%s) AND %s GROUP BY session_id",
			expr, agg, strings.Join(marks, ","), where)
		err := st.queryDirect(sqlText, chunk, false, func(sc *sqliteRowScanner) error {
			sid := sc.Text(0)
			if sid != "" {
				out[sid] = sc.Text(1)
			}
			return nil
		})
		if err != nil {
			scalarSQL := fmt.Sprintf("SELECT %s FROM session_message WHERE session_id = ? AND %s ORDER BY seq %s LIMIT 1",
				expr, where, order)
			for _, sid := range chunk {
				if v, ok, _ := st.queryScalarText(scalarSQL, sid); ok {
					out[sid] = v
				}
			}
			continue
		}
	}
	return out
}

// opencodeStoreCandidates returns candidate store paths for context-visible
// opencode data directories (per-buffer data dirs and legacy runtime stores).
func (s *contextService) opencodeStoreCandidates() []storeCandidate {
	seen := map[string]bool{}
	out := []storeCandidate{}
	add := func(path, bufferID string) {
		path = filepath.Clean(path)
		if path == "" || seen[path] {
			return
		}
		if _, err := os.Lstat(path); err != nil {
			return
		}
		seen[path] = true
		out = append(out, storeCandidate{Path: path, BufferID: bufferID})
	}
	addBufferDirs := func(runtimeDir string) {
		runtimeDir = strings.TrimSpace(runtimeDir)
		if runtimeDir == "" {
			return
		}
		buffersDir := filepath.Join(runtimeDir, "opencode", "buffers")
		entries, err := os.ReadDir(buffersDir)
		if err != nil {
			return
		}
		for _, ent := range entries {
			if !ent.IsDir() || !validBufferID(ent.Name()) {
				continue
			}
			mdDir := filepath.Join(buffersDir, ent.Name())
			add(filepath.Join(mdDir, "data", "opencode.db"), ent.Name())
			add(filepath.Join(mdDir, "opencode.db"), ent.Name())
		}
		add(filepath.Join(runtimeDir, "opencode-data", "opencode.db"), "")
	}
	if s.supervisor != nil {
		addBufferDirs(s.supervisor.runtimeDir())
	}
	addBufferDirs(s.runtimeDir)
	if s.restorePath != "" {
		addBufferDirs(filepath.Dir(s.restorePath))
	}
	if env := strings.TrimSpace(os.Getenv("TRICH_OPENCODE_RUNTIME")); env != "" {
		addBufferDirs(env)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		addBufferDirs(filepath.Join(xdg, "trich", "opencode"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		addBufferDirs(filepath.Join(home, ".local", "state", "trich", "opencode"))
		add(filepath.Join(home, ".local", "share", "opencode", "opencode.db"), "")
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		add(filepath.Join(xdg, "opencode", "opencode.db"), "")
	}
	// Stable order for deterministic tests.
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

type storeCandidate struct {
	Path     string
	BufferID string
}

// pruneStoreScanCache drops entries for stores that are no longer among the
// active candidates (deleted, hidden, or outside this context) and marks the
// dropped persisted rows dirty so the next catalog save removes them.
func (s *contextService) pruneStoreScanCache(candidates []storeCandidate) {
	if s == nil || len(s.sessionStoreScanCache) == 0 {
		return
	}
	active := make(map[string]bool, len(candidates))
	for _, cand := range candidates {
		active[cand.Path] = true
	}
	for path := range s.sessionStoreScanCache {
		if !active[path] {
			delete(s.sessionStoreScanCache, path)
			s.markStoreScanDirty(path)
		}
	}
}

// openCodeStoreSessionsCached returns the candidate store's sessions, reusing
// the previous scan when the database and its -wal sidecar keep the same
// file identity/state. Unchanged stores are not reopened or queried again;
// changed/re-scanned stores mark their persisted catalog scan row dirty.
func (s *contextService) openCodeStoreSessionsCached(path string) ([]storeSessionInfo, error) {
	before := openCodeStoreScanStateFor(path)
	if entry, ok := s.sessionStoreScanCache[path]; ok && entry.state == before && entry.sessionsLoaded {
		return entry.sessions, nil
	}
	prev, existed := s.sessionStoreScanCache[path]
	infos, err := readOpenCodeStoreSessions(path, MaxCodeSessionList)
	if err != nil {
		if existed {
			delete(s.sessionStoreScanCache, path)
			s.markStoreScanDirty(path)
		}
		return nil, err
	}
	after := openCodeStoreScanStateFor(path)
	if after != before {
		// The store changed while it was being scanned; do not cache a
		// snapshot under an uncertain file state.
		if existed {
			delete(s.sessionStoreScanCache, path)
			s.markStoreScanDirty(path)
		}
		return infos, nil
	}
	infos = sanitizeStoreSessionInfos(infos)
	if s.sessionStoreScanCache == nil {
		s.sessionStoreScanCache = make(map[string]sessionStoreScanCacheEntry)
	}
	if existed || len(s.sessionStoreScanCache) < maxSessionStoreScanCacheEntries {
		s.sessionStoreScanCache[path] = sessionStoreScanCacheEntry{state: after, sessions: infos, sessionsLoaded: true}
		if !existed || prev.state != after || !prev.sessionsLoaded || !storeSessionInfosEqual(prev.sessions, infos) {
			s.markStoreScanDirty(path)
		}
	}
	return infos, nil
}

func (s *contextService) refreshSessionHistory() {
	if s == nil {
		return
	}
	// Compute active store candidates and their live fingerprints first so a
	// fresh context only decodes persisted store-scan session payloads for
	// candidate stores whose persisted fingerprint still matches.
	candidates := s.opencodeStoreCandidates()
	liveScans := make(map[string]openCodeStoreScanState, len(candidates))
	for _, cand := range candidates {
		liveScans[cand.Path] = openCodeStoreScanStateFor(cand.Path)
	}
	s.ensureSessionCatalogLoadedForRefresh(liveScans)
	if s.sessionCatalog == nil {
		return
	}
	live := map[string]bool{}
	if s.vm != nil {
		for _, rec := range s.vm.views {
			if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
				continue
			}
			ext := rec.External
			if ext.SessionID == "" || strings.HasPrefix(ext.SessionID, "pending-") {
				continue
			}
			live[s.adapterRefForExt(ext)+"\x00"+ext.SessionID] = true
		}
	}
	changed := false
	activeByAdapter := map[string]map[string]bool{}
	if s.adapters != nil {
		for _, aid := range append([]string(nil), s.adapters.order...) {
			e := s.adapters.get(aid)
			if e == nil || e.Adapter == nil {
				continue
			}
			as, ok := e.Adapter.(interface {
				ActiveSessions() (map[string]bool, error)
			})
			if !ok {
				continue
			}
			if active, err := as.ActiveSessions(); err == nil {
				activeByAdapter[aid] = active
			}
		}
	}
	updateEntry := func(e *codeSessionCatalogEntry) {
		if e == nil || e.SessionID == "" {
			return
		}
		// Most refreshes of an already-catalogued session change nothing. Text
		// from store scans and existing catalog entries is already sanitized, so
		// compare before allocating a sanitized copy.
		if prev := s.sessionCatalog[e.SessionID]; prev != nil && catalogMetaEqual(prev, e) {
			return
		}
		clean := sanitizeCatalogEntry(e)
		prev := s.sessionCatalog[clean.SessionID]
		if prev == nil || !catalogMetaEqual(prev, clean) {
			s.sessionCatalog[clean.SessionID] = clean
			s.markSessionCatalogDirty(clean.SessionID)
			changed = true
		}
	}
	s.pruneStoreScanCache(candidates)
	for _, cand := range candidates {
		infos, err := s.openCodeStoreSessionsCached(cand.Path)
		if err != nil {
			continue
		}
		bufferID := cand.BufferID
		if bufferID != "" {
			aid := dynamicAdapterID(bufferID)
			display := dynamicDisplayName(bufferID)
			var ceBuf *containerBuffer
			if s.containers != nil {
				ceBuf = s.containers[bufferID]
			}
			for _, info := range infos {
				isLive := live[aid+"\x00"+info.SessionID]
				entry, ok := s.catalogEntryValue(info.SessionID)
				if !ok {
					if isLive {
						continue
					}
					entry = codeSessionCatalogEntry{SessionID: info.SessionID}
				}
				entry.ParentID = info.ParentID
				if info.ParentID != "" {
					if entry.Lane == "" {
						entry.Lane = "subagent"
					}
					if entry.LaneKind == "" {
						entry.LaneKind = "adopt"
					}
				} else if entry.Lane == "" {
					entry.Lane = "main"
					entry.LaneKind = "main"
				}
				if info.Title != "" {
					entry.Title = info.Title
				}
				if info.Agent != "" {
					entry.Agent = info.Agent
				}
				if info.Model != "" {
					entry.Model = info.Model
				}
				if info.Provider != "" {
					entry.Provider = info.Provider
				}
				if info.Variant != "" {
					entry.Variant = info.Variant
				}
				if info.FirstMessage != "" {
					entry.FirstMessage = info.FirstMessage
				}
				if info.LastMessage != "" {
					entry.LastMessage = info.LastMessage
				}
				if info.CreatedAt != 0 && entry.CreatedAt == 0 {
					entry.CreatedAt = info.CreatedAt
				}
				if info.UpdatedAt != 0 && info.UpdatedAt > entry.UpdatedAt {
					entry.UpdatedAt = info.UpdatedAt
				}
				if entry.BufferID == "" {
					entry.BufferID = bufferID
					entry.WorkspaceID = bufferID
				}
				if entry.AdapterID == "" {
					entry.AdapterID = aid
				}
				if entry.Adapter == "" {
					entry.Adapter = display
				}
				if entry.Work == "" && info.Directory != "" {
					entry.Work = info.Directory
				}
				if ceBuf != nil {
					if entry.Work == "" || entry.Work == "." {
						entry.Work = ceBuf.WorkRel
					}
					if len(entry.Mounts) == 0 {
						entry.Mounts = append([]containerMount(nil), ceBuf.Mounts...)
						entry.MountRefs = append([]string(nil), ceBuf.MountRefs...)
						entry.MountsHash = ceBuf.MountsHash
					}
				}
				entry.Closed = !isLive
				entry.Running = activeByAdapter[aid][info.SessionID]
				if entry.Closed {
					entry.Status = "closed"
				} else if entry.Status == "" || entry.Status == "closed" {
					entry.Status = "idle"
				}
				updateEntry(&entry)
			}
			continue
		}
		// Default/static opencode store: only surface rows when a live
		// non-dynamic adapter owns that store, filtered to this workspace.
		if s.adapters == nil {
			continue
		}
		primary := s.adapters.primaryEntry()
		if primary == nil || primary.Dynamic || primary.Adapter == nil {
			continue
		}
		workRoot := ""
		if s.core != nil {
			workRoot = s.core.WorkRoot
		}
		for _, info := range infos {
			if workRoot != "" && info.Directory != "" && !SameWorkspaceDir(info.Directory, workRoot) {
				continue
			}
			aid := primary.ID
			isLive := live[aid+"\x00"+info.SessionID]
			entry, ok := s.catalogEntryValue(info.SessionID)
			if !ok {
				if isLive {
					continue
				}
				entry = codeSessionCatalogEntry{SessionID: info.SessionID}
			}
			entry.ParentID = info.ParentID
			if entry.Title == "" {
				entry.Title = info.Title
			}
			if entry.FirstMessage == "" {
				entry.FirstMessage = info.FirstMessage
			}
			if entry.LastMessage == "" {
				entry.LastMessage = info.LastMessage
			}
			if entry.Agent == "" {
				entry.Agent = info.Agent
			}
			if entry.Work == "" {
				entry.Work = info.Directory
			}
			if entry.AdapterID == "" {
				entry.AdapterID = aid
				entry.Adapter = primary.displayName()
			}
			if info.CreatedAt != 0 && entry.CreatedAt == 0 {
				entry.CreatedAt = info.CreatedAt
			}
			if info.UpdatedAt != 0 && info.UpdatedAt > entry.UpdatedAt {
				entry.UpdatedAt = info.UpdatedAt
			}
			entry.Closed = !isLive
			entry.Running = activeByAdapter[aid][info.SessionID]
			if entry.Closed {
				entry.Status = "closed"
			} else if entry.Status == "" || entry.Status == "closed" {
				entry.Status = "idle"
			}
			updateEntry(&entry)
		}
	}
	// Running adapters may expose stored sessions over HTTP too (custom
	// manifests): fold those into the catalog without starting anything.
	if s.adapters != nil {
		for _, aid := range append([]string(nil), s.adapters.order...) {
			e := s.adapters.get(aid)
			if e == nil || e.Adapter == nil || e.Dynamic {
				continue
			}
			lister, ok := e.Adapter.(interface {
				ListSessions(limit int) ([]AdapterSessionInfo, error)
			})
			if !ok {
				continue
			}
			infos, err := lister.ListSessions(MaxCodeSessionList)
			if err != nil {
				continue
			}
			for _, info := range infos {
				if info.SessionID == "" {
					continue
				}
				isLive := live[aid+"\x00"+info.SessionID]
				entry, ok := s.catalogEntryValue(info.SessionID)
				if !ok {
					if isLive {
						continue
					}
					entry = codeSessionCatalogEntry{SessionID: info.SessionID}
				}
				if entry.Title == "" {
					entry.Title = info.Title
				}
				if entry.Agent == "" {
					entry.Agent = info.Agent
				}
				if entry.ParentID == "" {
					entry.ParentID = info.ParentID
				}
				if entry.Work == "" {
					entry.Work = info.Directory
				}
				if entry.AdapterID == "" {
					entry.AdapterID = aid
					entry.Adapter = e.displayName()
				}
				if info.CreatedAt != 0 && entry.CreatedAt == 0 {
					entry.CreatedAt = info.CreatedAt
				}
				if info.UpdatedAt != 0 && entry.UpdatedAt == 0 {
					entry.UpdatedAt = info.UpdatedAt
				}
				entry.Closed = !isLive
				entry.Running = activeByAdapter[aid][info.SessionID]
				if entry.Closed {
					entry.Status = "closed"
				} else if entry.Status == "" || entry.Status == "closed" {
					entry.Status = "idle"
				}
				updateEntry(&entry)
			}
		}
	}
	if changed || s.hasDirtyStoreScanState() {
		s.saveSessionCatalog()
	}
}

func catalogMetaEqual(a, b *codeSessionCatalogEntry) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.SessionID == b.SessionID && a.ParentID == b.ParentID &&
		a.Lane == b.Lane && a.LaneKind == b.LaneKind &&
		a.BufferID == b.BufferID && a.WorkspaceID == b.WorkspaceID &&
		a.AdapterID == b.AdapterID && a.Adapter == b.Adapter &&
		a.Work == b.Work && a.MountsHash == b.MountsHash &&
		a.Title == b.Title && a.Agent == b.Agent && a.Model == b.Model &&
		a.Provider == b.Provider && a.Variant == b.Variant &&
		a.FirstMessage == b.FirstMessage && a.LastMessage == b.LastMessage &&
		a.Status == b.Status && a.CreatedAt == b.CreatedAt &&
		a.UpdatedAt == b.UpdatedAt && a.Closed == b.Closed && a.Running == b.Running &&
		len(a.Mounts) == len(b.Mounts) && len(a.MountRefs) == len(b.MountRefs)
}

// openOwnedSQLite opens/creates an owned regular SQLite file (0600, no
// symlinks, current user) for internal caches/catalogs. It does not merge
// arbitrary paths; callers validate parent directory safety.
func openOwnedSQLite(path string, create bool) (*sqliteStore, error) {
	path = strings.TrimSpace(path)
	if path == "" || servicePathHasControl(path) || len(path) > 4096 {
		return nil, fmt.Errorf("invalid store path")
	}
	fi, err := os.Lstat(path)
	if err != nil {
		if !os.IsNotExist(err) || !create {
			return nil, fmt.Errorf("store not accessible")
		}
		f, cerr := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
		if cerr != nil {
			if os.IsExist(cerr) {
				// Another process created it first; re-validate below.
				fi, err = os.Lstat(path)
			} else {
				return nil, fmt.Errorf("cannot create store")
			}
		} else {
			_ = f.Chmod(0o600)
			_ = f.Close()
			fi, err = os.Lstat(path)
		}
	}
	if err != nil || fi == nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("store is not a regular file")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("store is not owned by current user")
	}
	if fi.Mode().Perm()&0o077 != 0 || fi.Mode().Perm()&0o7000 != 0 {
		return nil, fmt.Errorf("store has unsafe mode")
	}
	db, err := openSQLiteStoreCreate(path)
	if err != nil {
		return nil, err
	}
	// Cache/catalog writes are bounded and modify one owner process; keep
	// sidecar-free journaling and durable commits.
	_ = db.execSQL("PRAGMA journal_mode=DELETE")
	_ = db.execSQL("PRAGMA synchronous=FULL")
	_ = db.execSQL("PRAGMA busy_timeout=1000")
	if after, aerr := os.Lstat(path); aerr != nil || after.Mode()&os.ModeSymlink != 0 ||
		!after.Mode().IsRegular() || after.Mode().Perm()&0o077 != 0 ||
		!os.SameFile(fi, after) {
		db.close()
		return nil, fmt.Errorf("store changed or unsafe")
	}
	return db, nil
}

func openSQLiteStoreCreate(path string) (*sqliteStore, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var db *C.sqlite3
	flags := C.int(C.SQLITE_OPEN_READWRITE | C.SQLITE_OPEN_CREATE | C.SQLITE_OPEN_FULLMUTEX)
	rc := C.sqlite3_open_v2(cpath, &db, flags, nil)
	if rc != C.SQLITE_OK {
		if db != nil {
			C.sqlite3_close(db)
		}
		return nil, fmt.Errorf("cannot create backup store")
	}
	C.sqlite3_busy_timeout(db, 250)
	return &sqliteStore{db: db}, nil
}

// backupOpenCodeStore writes a consistent SQLite snapshot of dbPath into
// backupDir using the SQLite online backup API, keeping the newest keep
// snapshots (0600 regular files). It never mutates dbPath.
func backupOpenCodeStore(dbPath, backupDir string, keep int) (string, error) {
	if keep <= 0 {
		keep = 3
	}
	if len(dbPath) > 4096 || servicePathHasControl(dbPath) || servicePathHasControl(backupDir) {
		return "", fmt.Errorf("invalid backup path")
	}
	fi, err := os.Lstat(dbPath)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("store not accessible")
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("cannot create backup dir")
	}
	if bfi, err := os.Lstat(backupDir); err != nil || bfi.Mode()&os.ModeSymlink != 0 || !bfi.IsDir() {
		return "", fmt.Errorf("invalid backup dir")
	}
	src, err := openSQLiteStoreReadOnly(dbPath)
	if err != nil {
		return "", err
	}
	defer src.close()
	finalPath := filepath.Join(backupDir, fmt.Sprintf("opencode-%d.db", time.Now().UnixNano()))
	tmpPath := finalPath + ".tmp"
	_ = os.Remove(tmpPath)
	dst, err := openSQLiteStoreCreate(tmpPath)
	if err != nil {
		return "", err
	}
	rc := C.trich_backup_db(dst.db, src.db)
	dst.close()
	if rc != C.SQLITE_OK {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("sqlite backup failed")
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("cannot chmod backup")
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("cannot finalize backup")
	}
	// Prune old snapshots, newest first by filename timestamp.
	entries, err := os.ReadDir(backupDir)
	if err == nil {
		names := []string{}
		for _, ent := range entries {
			n := ent.Name()
			if strings.HasPrefix(n, "opencode-") && strings.HasSuffix(n, ".db") && !ent.IsDir() {
				names = append(names, n)
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		for i := keep; i < len(names); i++ {
			_ = os.Remove(filepath.Join(backupDir, names[i]))
		}
	}
	return finalPath, nil
}

// backupContainerStore snapshots a per-buffer opencode store after its
// container has stopped (upgrade/rollback preservation). Missing stores are a
// no-op.
func (s *contextService) backupContainerStore(bufferID string) {
	if s == nil || s.supervisor == nil || strings.TrimSpace(bufferID) == "" {
		return
	}
	runtime := strings.TrimSpace(s.supervisor.runtimeDir())
	if runtime == "" {
		return
	}
	md := filepath.Join(runtime, "opencode", "buffers", bufferID)
	db := filepath.Join(md, "data", "opencode.db")
	if _, err := os.Lstat(db); err != nil {
		return
	}
	_, _ = backupOpenCodeStore(db, filepath.Join(md, "backups"), 3)
}
