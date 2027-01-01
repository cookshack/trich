//go:build cgo

package logic

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	errSessionSearchAbort  = errors.New("session search abort")
	errSessionSearchBudget = errors.New("session search budget")
)

type sessionSearchStoreUpdate struct {
	old      *sessionSearchOldRow
	meta     sessionSearchStoreMeta
	msgSig   string
	metaOnly bool
	full     bool
	first    string
	last     string
	text     string
	docSig   string
	metaSig  string
}

type sessionSearchStoreMeta struct {
	SessionID string
	ParentID  string
	Title     string
	Agent     string
	Work      string
	CreatedAt int64
	UpdatedAt int64
}

type sessionSearchOldRow struct {
	ID            int64
	SessionID     string
	StorePath     string
	BufferID      string
	Title         string
	ParentID      string
	Agent         string
	Work          string
	Status        string
	Closed        bool
	Running       bool
	FirstMessage  string
	LastMessage   string
	CreatedAt     int64
	UpdatedAt     int64
	MsgSig        string
	DocSig        string
	MetaSig       string
	TranscriptLen int64
}

type sessionSearchLiveInfo struct {
	Title   string
	Agent   string
	Work    string
	Status  string
	Running bool
}

func sessionSearchOwnedRegular0600(path string) (os.FileInfo, bool) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, false
	}
	if fi.Mode().Perm() != 0o600 ||
		fi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return nil, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || st.Nlink != 1 {
		return nil, false
	}
	return fi, true
}

func sessionSearchSidecars(path string) []string {
	return []string{path + "-journal", path + "-wal", path + "-shm"}
}

func sessionSearchRemoveOwned(path string) bool {
	sidecars := sessionSearchSidecars(path)
	sawMain := false
	if _, err := os.Lstat(path); err == nil {
		if _, ok := sessionSearchOwnedRegular0600(path); !ok {
			return false
		}
		sawMain = true
	} else if !os.IsNotExist(err) {
		return false
	}
	for _, sc := range sidecars {
		if _, err := os.Lstat(sc); err == nil {
			if _, ok := sessionSearchOwnedRegular0600(sc); !ok {
				return false
			}
		} else if !os.IsNotExist(err) {
			return false
		}
	}
	if sawMain {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return false
		}
	}
	for _, sc := range sidecars {
		if err := os.Remove(sc); err != nil && !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

func sessionSearchPreflight(path string) (existed bool, ok bool) {
	anySidecar := false
	for _, sc := range sessionSearchSidecars(path) {
		if _, err := os.Lstat(sc); err == nil {
			if _, ok := sessionSearchOwnedRegular0600(sc); !ok {
				return false, false
			}
			anySidecar = true
		} else if !os.IsNotExist(err) {
			return false, false
		}
	}
	fi, err := os.Lstat(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, false
		}
		if anySidecar && !sessionSearchRemoveOwned(path) {
			return false, false
		}
		return false, true
	}
	if _, ok := sessionSearchOwnedRegular0600(path); !ok {
		return false, false
	}
	if anySidecar || fi.Size() > sessionSearchMaxIndexBytes {
		if !sessionSearchRemoveOwned(path) {
			return false, false
		}
		return false, true
	}
	return true, true
}

func sessionSearchConfigureDB(db *sqliteStore) bool {
	if db == nil || db.db == nil {
		return false
	}
	if err := db.execSQL("PRAGMA busy_timeout=500"); err != nil {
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
	maxPages := sessionSearchMaxIndexBytes / pageSize
	if maxPages < 2 {
		maxPages = 2
	}
	if err := db.execSQL(fmt.Sprintf("PRAGMA max_page_count=%d", maxPages)); err != nil {
		return false
	}
	return true
}

func sessionSearchInitSchema(db *sqliteStore) bool {
	statements := []string{
		"CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS stores (path TEXT PRIMARY KEY, fingerprint TEXT NOT NULL)",
		`CREATE TABLE IF NOT EXISTS sessions (
			id INTEGER PRIMARY KEY,
			session_id TEXT NOT NULL UNIQUE,
			store_path TEXT NOT NULL,
			buffer_id TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL DEFAULT '',
			parent_id TEXT NOT NULL DEFAULT '',
			agent TEXT NOT NULL DEFAULT '',
			work TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'closed',
			closed INTEGER NOT NULL DEFAULT 1,
			running INTEGER NOT NULL DEFAULT 0,
			first_message TEXT NOT NULL DEFAULT '',
			last_message TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			msg_sig TEXT NOT NULL DEFAULT '',
			doc_sig TEXT NOT NULL DEFAULT '',
			meta_sig TEXT NOT NULL DEFAULT '',
			transcript_len INTEGER NOT NULL DEFAULT 0
		)`,
		"CREATE VIRTUAL TABLE IF NOT EXISTS docs USING fts5(session_id UNINDEXED, title, meta, transcript, tokenize='unicode61 remove_diacritics 2')",
	}
	err := withSQLiteTx(db, func(tx *sqliteStore) error {
		for _, stmt := range statements {
			if err := tx.execSQL(stmt); err != nil {
				return err
			}
		}
		return tx.execSQL("INSERT OR REPLACE INTO meta(key,value) VALUES('schema',?)", sessionSearchIndexSchema)
	})
	return err == nil
}

// sessionSearchValidateGraph returns (valid, corrupt, busy). It checks the meta
// schema, bounded row counts, and that the FTS docs table is readable/counted.
func sessionSearchValidateGraph(db *sqliteStore) (bool, bool, bool) {
	schema, ok, err := db.queryScalarText("SELECT value FROM meta WHERE key='schema'")
	if err != nil {
		return false, !workspaceFTSSQLiteBusy(db), workspaceFTSSQLiteBusy(db)
	}
	if !ok || schema != sessionSearchIndexSchema {
		return false, true, false
	}
	count := func(sqlText string) (int64, bool, bool) {
		raw, ok, err := db.queryScalarText(sqlText)
		if err != nil {
			return 0, false, workspaceFTSSQLiteBusy(db)
		}
		if !ok {
			return 0, false, false
		}
		v, perr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if perr != nil || v < 0 {
			return 0, false, false
		}
		return v, true, false
	}
	stores, sok, sbusy := count("SELECT count(*) FROM stores")
	if sbusy {
		return false, false, true
	}
	if !sok || stores > sessionSearchMaxStores {
		return false, true, false
	}
	sessions, sessOK, sessBusy := count("SELECT count(*) FROM sessions")
	if sessBusy {
		return false, false, true
	}
	if !sessOK || sessions > sessionSearchMaxSessions {
		return false, true, false
	}
	docs, dok, dbusy := count("SELECT count(*) FROM docs")
	if dbusy {
		return false, false, true
	}
	if !dok || docs != sessions {
		return false, true, false
	}
	return true, false, false
}

func sessionSearchOpenIndex(path string) (db *sqliteStore, rebuilt bool, reason string) {
	for attempt := 0; attempt < 2; attempt++ {
		existed, ok := sessionSearchPreflight(path)
		if !ok {
			return nil, false, "index_unsafe"
		}
		db, err := openOwnedSQLite(path, true)
		if err != nil || db == nil {
			if existed {
				if !sessionSearchRemoveOwned(path) {
					return nil, false, "index_unsafe"
				}
				continue
			}
			return nil, false, "index_unavailable"
		}
		if !sessionSearchConfigureDB(db) {
			busy := workspaceFTSSQLiteBusy(db)
			db.close()
			if busy {
				return nil, false, "index_locked"
			}
			if existed || !existed {
				if !sessionSearchRemoveOwned(path) {
					return nil, false, "index_unsafe"
				}
			}
			continue
		}
		if !existed {
			if !sessionSearchInitSchema(db) {
				busy := workspaceFTSSQLiteBusy(db)
				db.close()
				if busy {
					return nil, false, "index_locked"
				}
				_ = sessionSearchRemoveOwned(path)
				return nil, false, "index_unavailable"
			}
			fi, safe := sessionSearchOwnedRegular0600(path)
			if !safe || fi.Size() > sessionSearchMaxIndexBytes {
				db.close()
				if safe {
					_ = sessionSearchRemoveOwned(path)
				}
				return nil, false, "index_unsafe"
			}
			return db, true, ""
		}
		valid, corrupt, busy := sessionSearchValidateGraph(db)
		if busy {
			db.close()
			return nil, false, "index_locked"
		}
		if !valid || corrupt {
			db.close()
			if !sessionSearchRemoveOwned(path) {
				return nil, false, "index_unsafe"
			}
			continue
		}
		fi, safe := sessionSearchOwnedRegular0600(path)
		if !safe || fi.Size() > sessionSearchMaxIndexBytes {
			db.close()
			if safe {
				_ = sessionSearchRemoveOwned(path)
			}
			return nil, false, "index_unsafe"
		}
		return db, false, ""
	}
	return nil, false, "index_unavailable"
}

func sessionSearchIndexPath(s *contextService) (string, bool) {
	if s == nil || s.runtimeDir == "" {
		return "", false
	}
	runtimeDir := s.runtimeDir
	if servicePathHasControl(runtimeDir) || len(runtimeDir) > 4096 ||
		strings.IndexByte(runtimeDir, 0) >= 0 {
		return "", false
	}
	rfi, err := os.Lstat(runtimeDir)
	if err != nil || rfi.Mode()&os.ModeSymlink != 0 || !rfi.Mode().IsDir() {
		return "", false
	}
	if rfi.Mode().Perm()&0o022 != 0 ||
		rfi.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return "", false
	}
	if st, ok := rfi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return "", false
	}
	runtimeReal, err := filepath.EvalSymlinks(runtimeDir)
	if err != nil {
		return "", false
	}
	runtimeReal = filepath.Clean(runtimeReal)
	if s.core != nil && strings.TrimSpace(s.core.WorkRoot) != "" {
		workRoot := strings.TrimSpace(s.core.WorkRoot)
		if servicePathHasControl(workRoot) || len(workRoot) > 4096 {
			return "", false
		}
		abs, aerr := filepath.Abs(workRoot)
		if aerr != nil {
			return "", false
		}
		abs = filepath.Clean(abs)
		if pathIsWithinRoot(abs, runtimeReal) || pathIsWithinRoot(runtimeReal, abs) {
			return "", false
		}
		if real, rerr := filepath.EvalSymlinks(abs); rerr == nil {
			real = filepath.Clean(real)
			if pathIsWithinRoot(real, runtimeReal) || pathIsWithinRoot(runtimeReal, real) {
				return "", false
			}
		}
	}
	idxPath := filepath.Join(runtimeReal, sessionSearchIndexFilename)
	if servicePathHasControl(idxPath) || len(idxPath) > 4096 {
		return "", false
	}
	return idxPath, true
}

func sessionSearchScanStateString(st storeFileScanState) string {
	return fmt.Sprintf("%t:%t:%d:%d:%d:%d", st.Exists, st.Regular, st.Dev, st.Ino, st.Size, st.MtimeNs)
}

func sessionSearchFingerprintString(st openCodeStoreScanState) string {
	return "db=" + sessionSearchScanStateString(st.DB) + ";wal=" + sessionSearchScanStateString(st.WAL)
}

func sessionSearchStoreStatus(path string) (usable bool, missing bool) {
	if path == "" || len(path) > 4096 || servicePathHasControl(path) || strings.IndexByte(path, 0) >= 0 {
		return false, false
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return false, os.IsNotExist(err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return false, false
	}
	if fi.Mode().Perm()&0o002 != 0 {
		return false, false
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return false, false
	}
	return true, false
}

func sessionSearchHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", sum[:])
}

func sessionSearchCatalogSnapshot(s *contextService) map[string]*codeSessionCatalogEntry {
	out := map[string]*codeSessionCatalogEntry{}
	if s == nil {
		return out
	}
	s.ensureSessionCatalogLoaded()
	if s.sessionCatalog == nil {
		return out
	}
	ids := make([]string, 0, len(s.sessionCatalog))
	for id, e := range s.sessionCatalog {
		if e == nil || id == "" || e.SessionID != id {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if len(out) >= sessionSearchMaxSessions {
			break
		}
		e := s.sessionCatalog[id]
		cp := *e
		cp.Mounts = nil
		cp.MountRefs = nil
		clean := sanitizeCatalogEntry(&cp)
		if clean != nil && clean.SessionID == id {
			out[id] = clean
		}
	}
	return out
}

func sessionSearchLiveSnapshot(s *contextService) map[string]sessionSearchLiveInfo {
	out := map[string]sessionSearchLiveInfo{}
	if s == nil || s.vm == nil {
		return out
	}
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		if ext.SessionID == "" || strings.HasPrefix(ext.SessionID, "pending-") {
			continue
		}
		if _, exists := out[ext.SessionID]; exists {
			continue
		}
		status := ext.Status
		running := ext.Prompt.Active || status == "busy" || status == "running"
		work := rec.currentDir
		if work == "" {
			work = ext.bufferWork
		}
		out[ext.SessionID] = sessionSearchLiveInfo{
			Title: ext.Title, Agent: ext.Agent, Work: work,
			Status: status, Running: running,
		}
	}
	return out
}

func sessionSearchCellInt(c sqliteCell) int64 {
	switch c.Kind {
	case sqliteCellInt:
		return c.Int
	case sqliteCellFloat:
		return int64(c.Float)
	case sqliteCellText:
		v, _ := strconv.ParseInt(strings.TrimSpace(c.Text), 10, 64)
		return v
	default:
		return 0
	}
}

func sessionSearchCellFloat(c sqliteCell) float64 {
	switch c.Kind {
	case sqliteCellFloat:
		return c.Float
	case sqliteCellInt:
		return float64(c.Int)
	case sqliteCellText:
		v, _ := strconv.ParseFloat(strings.TrimSpace(c.Text), 64)
		return v
	default:
		return 0
	}
}

func sessionSearchLoadRows(db *sqliteStore) (map[string]*sessionSearchOldRow, error) {
	out := map[string]*sessionSearchOldRow{}
	sqlText := `SELECT id,session_id,store_path,buffer_id,title,parent_id,agent,work,status,closed,running,first_message,last_message,created_at,updated_at,msg_sig,doc_sig,meta_sig,transcript_len FROM sessions ORDER BY id LIMIT ` + strconv.Itoa(sessionSearchMaxSessions+1)
	err := db.queryDirect(sqlText, nil, false, func(sc *sqliteRowScanner) error {
		id := sessionSearchCellInt(sc.Cell(0))
		sid := sc.Text(1)
		storePath := sc.Text(2)
		if id <= 0 || sid == "" || len(out) >= sessionSearchMaxSessions {
			return errors.New("invalid session row")
		}
		if _, dup := out[sid]; dup {
			return errors.New("duplicate session row")
		}
		closed := sessionSearchCellInt(sc.Cell(9))
		running := sessionSearchCellInt(sc.Cell(10))
		if (closed != 0 && closed != 1) || (running != 0 && running != 1) {
			return errors.New("invalid session flags")
		}
		if servicePathHasControl(sid) || len(sid) > 256 {
			return errors.New("invalid session id")
		}
		out[sid] = &sessionSearchOldRow{
			ID: id, SessionID: sid, StorePath: storePath, BufferID: sc.Text(3),
			Title: sc.Text(4), ParentID: sc.Text(5), Agent: sc.Text(6),
			Work: sc.Text(7), Status: sc.Text(8),
			Closed: closed == 1, Running: running == 1,
			FirstMessage: sc.Text(11), LastMessage: sc.Text(12),
			CreatedAt: sessionSearchCellInt(sc.Cell(13)),
			UpdatedAt: sessionSearchCellInt(sc.Cell(14)),
			MsgSig:    sc.Text(15), DocSig: sc.Text(16), MetaSig: sc.Text(17),
			TranscriptLen: sessionSearchCellInt(sc.Cell(18)),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func sessionSearchLoadStores(db *sqliteStore) (map[string]string, error) {
	out := map[string]string{}
	sqlText := "SELECT path,fingerprint FROM stores ORDER BY path LIMIT " + strconv.Itoa(sessionSearchMaxStores+1)
	err := db.queryDirect(sqlText, nil, false, func(sc *sqliteRowScanner) error {
		p := sc.Text(0)
		fp := sc.Text(1)
		if p == "" || len(p) > 4096 || servicePathHasControl(p) || strings.IndexByte(p, 0) >= 0 {
			return errors.New("invalid store row")
		}
		if fp == "" || len(out) >= sessionSearchMaxStores {
			return errors.New("invalid store fingerprint")
		}
		if _, dup := out[p]; dup {
			return errors.New("duplicate store row")
		}
		out[p] = fp
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func sessionSearchDeadlineCheck(deadline time.Time, stopCh <-chan struct{}) (timedOut bool, stopped bool) {
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return true, false
	}
	if stopCh != nil {
		select {
		case <-stopCh:
			return false, true
		default:
		}
	}
	return false, false
}

func sessionSearchReadSessionText(st *sqliteStore, msgCols map[string]bool, partCols map[string]bool, sid string,
	deadline time.Time, stopCh <-chan struct{}) (transcript, first, last string, timedOut, stopped, busy bool) {
	if msgCols == nil || !msgCols["session_id"] || !msgCols["type"] || !msgCols["data"] {
		return "", "", "", false, false, false
	}
	idExpr := "''"
	if msgCols["id"] {
		idExpr = "id"
	}
	order := "rowid"
	if msgCols["seq"] {
		order = "COALESCE(seq,0), rowid"
	} else if msgCols["time_created"] {
		order = "time_created, rowid"
	}
	dataLen := fmt.Sprintf("length(CAST(data AS BLOB))")
	rawExpr := fmt.Sprintf("CASE WHEN %s <= %d THEN data ELSE '' END", dataLen, sessionSearchMaxMessageBytes)
	sqlText := fmt.Sprintf("SELECT %s, type, %s, %s FROM session_message WHERE session_id = ? ORDER BY %s ASC LIMIT %d",
		idExpr, dataLen, rawExpr, order, sessionSearchMaxMessages)
	type msgRow struct {
		id, typ, raw string
		len          int64
	}
	msgs := make([]msgRow, 0, 16)
	rawBytes := int64(0)
	aborted := false
	stopQuery := func() error {
		t, s := sessionSearchDeadlineCheck(deadline, stopCh)
		if t {
			timedOut = true
			aborted = true
			return errSessionSearchAbort
		}
		if s {
			stopped = true
			aborted = true
			return errSessionSearchAbort
		}
		return nil
	}
	err := st.queryDirect(sqlText, []string{sid}, false, func(sc *sqliteRowScanner) error {
		if aerr := stopQuery(); aerr != nil {
			return aerr
		}
		mlen := sessionSearchCellInt(sc.Cell(2))
		if mlen < 0 || mlen > sessionSearchMaxMessageBytes {
			return nil
		}
		if rawBytes+mlen > sessionSearchMaxSessionRaw {
			return errSessionSearchBudget
		}
		rawBytes += mlen
		msgs = append(msgs, msgRow{id: sc.Text(0), typ: sc.Text(1), len: mlen, raw: sc.Text(3)})
		return nil
	})
	if err != nil {
		if errors.Is(err, errSessionSearchBudget) {
			// bounded prefix/skip; continue with collected rows
		} else if errors.Is(err, errSessionSearchAbort) {
			return "", "", "", timedOut, stopped, false
		} else {
			return "", "", "", false, false, workspaceFTSSQLiteBusy(st)
		}
	}
	parts := map[string][]string{}
	if partCols != nil && partCols["message_id"] && partCols["session_id"] && partCols["type"] && partCols["data"] {
		porder := "rowid"
		if partCols["ordinal"] {
			porder = "COALESCE(ordinal,0), rowid"
		} else if partCols["time_created"] {
			porder = "time_created, rowid"
		}
		pdataLen := fmt.Sprintf("length(CAST(data AS BLOB))")
		prawExpr := fmt.Sprintf("CASE WHEN %s <= %d THEN data ELSE '' END", pdataLen, sessionSearchMaxMessageBytes)
		pSQL := fmt.Sprintf("SELECT message_id, type, %s, %s FROM session_part WHERE session_id = ? ORDER BY %s ASC LIMIT %d",
			pdataLen, prawExpr, porder, sessionSearchMaxParts)
		pbytes := int64(0)
		perr := st.queryDirect(pSQL, []string{sid}, false, func(sc *sqliteRowScanner) error {
			if aerr := stopQuery(); aerr != nil {
				return aerr
			}
			plen := sessionSearchCellInt(sc.Cell(2))
			if plen < 0 || plen > sessionSearchMaxMessageBytes {
				return nil
			}
			if pbytes+plen > sessionSearchMaxSessionRaw {
				return errSessionSearchBudget
			}
			pbytes += plen
			ptype := strings.TrimSpace(sc.Text(1))
			if ptype != "text" && ptype != "reasoning" {
				return nil
			}
			raw := sc.Text(3)
			if raw == "" {
				return nil
			}
			var pm map[string]any
			if uerr := json.Unmarshal([]byte(raw), &pm); uerr != nil || pm == nil {
				return nil
			}
			txt := sessionSearchExtractTextFromMap(pm)
			if txt == "" {
				return nil
			}
			mid := sc.Text(0)
			if mid != "" {
				parts[mid] = append(parts[mid], txt)
			}
			return nil
		})
		if perr != nil {
			if errors.Is(perr, errSessionSearchBudget) {
				// bounded
			} else if errors.Is(perr, errSessionSearchAbort) {
				return "", "", "", timedOut, stopped, false
			} else {
				return "", "", "", false, false, workspaceFTSSQLiteBusy(st)
			}
		}
	}
	_ = aborted
	var b strings.Builder
	firstUser, firstAny, lastUA, lastAny := "", "", "", ""
	appendText := func(typ, txt string) {
		txt = sessionSearchCleanText(txt, sessionSearchMaxMessageText)
		if txt == "" {
			return
		}
		if firstAny == "" {
			firstAny = txt
		}
		if typ == "user" && firstUser == "" {
			firstUser = txt
		}
		if typ == "user" || typ == "assistant" {
			lastUA = txt
		}
		lastAny = txt
		if b.Len() < sessionSearchMaxTranscript {
			remaining := sessionSearchMaxTranscript - b.Len()
			if b.Len() > 0 && remaining > 0 {
				b.WriteByte('\n')
				remaining--
			}
			if remaining > 0 {
				if len(txt) > remaining {
					txt = sessionSearchCleanText(txt, remaining)
				}
				b.WriteString(txt)
			}
		}
	}
	for _, m := range msgs {
		if m.raw == "" || m.typ == "" {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(m.raw), &data); err != nil || data == nil {
			continue
		}
		texts := sessionSearchExtractTexts(m.typ, data)
		if len(texts) == 0 && m.id != "" {
			texts = append(texts, parts[m.id]...)
		}
		for _, txt := range texts {
			appendText(m.typ, txt)
		}
	}
	first = firstUser
	if first == "" {
		first = firstAny
	}
	last = lastUA
	if last == "" {
		last = lastAny
	}
	return b.String(), sessionSearchCleanText(first, 240), sessionSearchCleanText(last, 240), timedOut, stopped, false
}

func sessionSearchExtractTextFromMap(m map[string]any) string {
	if t := GetStr(m, "text"); t != "" {
		return t
	}
	if payload, ok := MapGet(m, "payload"); ok {
		if t := GetStr(payload, "text"); t != "" {
			return t
		}
	}
	return ""
}

func sessionSearchExtractTexts(typ string, data map[string]any) []string {
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	if t := GetStr(data, "text"); t != "" {
		add(t)
	}
	if payload, ok := MapGet(data, "payload"); ok {
		if t := GetStr(payload, "text"); t != "" {
			add(t)
		}
	}
	if content, ok := data["content"].([]any); ok {
		for _, item := range content {
			im, ok := item.(map[string]any)
			if !ok {
				if s, ok := item.(string); ok {
					add(s)
				}
				continue
			}
			if it := strings.TrimSpace(GetStr(im, "type")); it == "tool" {
				continue
			}
			if t := GetStr(im, "text"); t != "" {
				add(t)
			}
			if inner, ok := im["content"].([]any); ok {
				for _, sub := range inner {
					if sm, ok := sub.(map[string]any); ok {
						if t := GetStr(sm, "text"); t != "" {
							add(t)
						}
					}
				}
			}
		}
	}
	_ = typ
	return out
}

func sessionSearchEffective(row *sessionSearchOldRow, ce *codeSessionCatalogEntry) (title, status string, closed, running bool) {
	title = row.Title
	status = row.Status
	closed = row.Closed
	running = row.Running
	if ce != nil {
		if ce.Title != "" {
			title = ce.Title
		}
		if ce.Status != "" {
			status = ce.Status
		}
		closed = ce.Closed
		running = ce.Running
	}
	if title == "" {
		title = row.SessionID
	}
	if status == "" {
		if closed {
			status = "closed"
		} else {
			status = "idle"
		}
	}
	return
}

func sessionSearchBuildMeta(row *sessionSearchOldRow, ce *codeSessionCatalogEntry) (title, meta string) {
	title, status, _, _ := sessionSearchEffective(row, ce)
	parent, agent, work := row.ParentID, row.Agent, row.Work
	first, last := row.FirstMessage, row.LastMessage
	if ce != nil {
		if ce.ParentID != "" {
			parent = ce.ParentID
		}
		if ce.Agent != "" {
			agent = ce.Agent
		}
		if ce.Work != "" {
			work = ce.Work
		}
		if ce.FirstMessage != "" {
			first = ce.FirstMessage
		}
		if ce.LastMessage != "" {
			last = ce.LastMessage
		}
	}
	meta = sessionSearchMetaText(title, row.SessionID, parent, agent, work, status, first, last)
	return sessionSearchCleanText(title, 240), meta
}

func sessionSearchUpdateMetaSig(row *sessionSearchOldRow, ce *codeSessionCatalogEntry) (title, meta, sig string) {
	title, meta = sessionSearchBuildMeta(row, ce)
	sig = sessionSearchHash(title + "\x00" + meta)
	return
}

func sessionSearchDeleteDocTx(tx *sqliteStore, id int64) error {
	if id <= 0 {
		return nil
	}
	if err := tx.execSQL(fmt.Sprintf("DELETE FROM docs WHERE rowid=%d", id)); err != nil {
		return err
	}
	return tx.execSQL(fmt.Sprintf("DELETE FROM sessions WHERE id=%d", id))
}

func sessionSearchUpsertRowTx(tx *sqliteStore, row *sessionSearchOldRow, title, meta, transcript, metaSig, docSig string, replaceDocs bool) error {
	closed := 0
	if row.Closed {
		closed = 1
	}
	running := 0
	if row.Running {
		running = 1
	}
	if row.ID <= 0 {
		return errors.New("invalid row id")
	}
	if err := tx.execSQL(`INSERT OR REPLACE INTO sessions(id,session_id,store_path,buffer_id,title,parent_id,agent,work,status,closed,running,first_message,last_message,created_at,updated_at,msg_sig,doc_sig,meta_sig,transcript_len) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		strconv.FormatInt(row.ID, 10), row.SessionID, row.StorePath, row.BufferID,
		row.Title, row.ParentID, row.Agent, row.Work, row.Status,
		strconv.Itoa(closed), strconv.Itoa(running),
		row.FirstMessage, row.LastMessage,
		strconv.FormatInt(row.CreatedAt, 10), strconv.FormatInt(row.UpdatedAt, 10),
		row.MsgSig, docSig, metaSig, strconv.FormatInt(row.TranscriptLen, 10)); err != nil {
		return err
	}
	if replaceDocs {
		if err := tx.execSQL(fmt.Sprintf("DELETE FROM docs WHERE rowid=%d", row.ID)); err != nil {
			return err
		}
		return tx.execSQL(fmt.Sprintf("INSERT INTO docs(rowid,session_id,title,meta,transcript) VALUES(%d,?,?,?,?)", row.ID),
			row.SessionID, title, meta, transcript)
	}
	return tx.execSQL(fmt.Sprintf("UPDATE docs SET session_id=?,title=?,meta=? WHERE rowid=%d", row.ID),
		row.SessionID, title, meta)
}

func sessionSearchMetaOnlyUpdateTx(tx *sqliteStore, row *sessionSearchOldRow, ce *codeSessionCatalogEntry) error {
	title, meta, sig := sessionSearchUpdateMetaSig(row, ce)
	oldMetaSig := row.MetaSig
	closed := 0
	if row.Closed {
		closed = 1
	}
	running := 0
	if row.Running {
		running = 1
	}
	if err := tx.execSQL(`UPDATE sessions SET store_path=?,buffer_id=?,title=?,parent_id=?,agent=?,work=?,status=?,closed=?,running=?,first_message=?,last_message=?,created_at=?,updated_at=?,msg_sig=?,meta_sig=? WHERE id=?`,
		row.StorePath, row.BufferID, row.Title, row.ParentID, row.Agent, row.Work,
		row.Status, strconv.Itoa(closed), strconv.Itoa(running),
		row.FirstMessage, row.LastMessage,
		strconv.FormatInt(row.CreatedAt, 10), strconv.FormatInt(row.UpdatedAt, 10),
		row.MsgSig, sig, strconv.FormatInt(row.ID, 10)); err != nil {
		return err
	}
	if sig != oldMetaSig {
		if err := tx.execSQL(fmt.Sprintf("UPDATE docs SET session_id=?,title=?,meta=? WHERE rowid=%d", row.ID),
			row.SessionID, title, meta); err != nil {
			return err
		}
	}
	row.MetaSig = sig
	return nil
}

// sessionSearchReadStore reads bounded session metadata/signatures and only
// opens message payloads for sessions whose updated_at/message signature
// changed since the previous index refresh.
func sessionSearchReadStore(path string, oldRows map[string]*sessionSearchOldRow,
	deadline time.Time, stopCh <-chan struct{}) (metas []sessionSearchStoreMeta, sigs map[string]string,
	hasMsg bool, partCols map[string]bool, msgCols map[string]bool, timedOut, stopped, busy, errFlag bool) {
	metas = make([]sessionSearchStoreMeta, 0, 16)
	sigs = map[string]string{}
	st, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		return nil, nil, false, nil, nil, false, false, false, true
	}
	defer st.close()
	table, cols := st.firstTable("session_v2", "session")
	if table == "" || !cols["id"] {
		return nil, nil, false, nil, nil, false, false, false, true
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
		strings.Join(selectExpr, ", "), table, order, sessionSearchMaxSessions)
	err = st.queryDirect(sqlText, nil, false, func(sc *sqliteRowScanner) error {
		if t, s := sessionSearchDeadlineCheck(deadline, stopCh); t || s {
			timedOut, stopped = t, s
			return errSessionSearchAbort
		}
		sid := sessionSearchCleanText(sc.Text(0), 256)
		if sid == "" || len(metas) >= sessionSearchMaxSessions {
			return errors.New("invalid session metadata")
		}
		title := sessionSearchCleanText(sc.Text(1), 240)
		if title == "" {
			title = sid
		}
		metas = append(metas, sessionSearchStoreMeta{
			SessionID: sid,
			Title:     title,
			ParentID:  sessionSearchCleanText(sc.Text(2), 256),
			Agent:     sessionSearchCleanText(sc.Text(3), MaxOpenCodeCatalogID),
			Work:      sessionSearchCleanText(sc.Text(4), 4096),
			CreatedAt: sessionSearchCellInt(sc.Cell(5)),
			UpdatedAt: sessionSearchCellInt(sc.Cell(6)),
		})
		return nil
	})
	if err != nil {
		if errors.Is(err, errSessionSearchAbort) {
			return metas, sigs, false, nil, nil, timedOut, stopped, false, false
		}
		if workspaceFTSSQLiteBusy(st) {
			return nil, nil, false, nil, nil, false, false, true, false
		}
		return nil, nil, false, nil, nil, false, false, false, true
	}
	msgTable, mcols := st.firstTable("session_message")
	if msgTable != "" && mcols["session_id"] && mcols["type"] && mcols["data"] {
		hasMsg = true
		msgCols = mcols
	} else {
		msgCols = mcols
	}
	partTable, pcols := st.firstTable("session_part")
	if partTable != "" && pcols["message_id"] && pcols["session_id"] && pcols["type"] && pcols["data"] {
		partCols = pcols
	}
	// Bounded grouped signatures detect new/removed/edited message rows without
	// loading every message payload on unchanged stores or unchanged sessions.
	groupSig := func(table, tableAlias string, cols map[string]bool, keyCol string) (map[string]string, bool) {
		if table == "" || !cols[keyCol] || !cols["data"] {
			return map[string]string{}, true
		}
		countExpr := "COUNT(*)"
		sumExpr := "COALESCE(SUM(length(CAST(data AS BLOB))),0)"
		maxExpr := "0"
		if cols["seq"] {
			maxExpr = "COALESCE(MAX(seq),0)"
		} else if cols["ordinal"] {
			maxExpr = "COALESCE(MAX(ordinal),0)"
		}
		timeExpr := "0"
		if cols["time_updated"] {
			timeExpr = "COALESCE(MAX(time_updated),0)"
		} else if cols["time_created"] {
			timeExpr = "COALESCE(MAX(time_created),0)"
		}
		q := fmt.Sprintf("SELECT %s,%s,%s,%s,%s FROM %s GROUP BY %s LIMIT %d",
			keyCol, countExpr, maxExpr, timeExpr, sumExpr, tableAlias, keyCol, sessionSearchMaxSessions*2+1)
		out := map[string]string{}
		qerr := st.queryDirect(q, nil, false, func(sc *sqliteRowScanner) error {
			if t, s := sessionSearchDeadlineCheck(deadline, stopCh); t || s {
				timedOut, stopped = t, s
				return errSessionSearchAbort
			}
			sid := sc.Text(0)
			if sid == "" {
				return nil
			}
			out[sid] = fmt.Sprintf("%d:%s:%s:%s",
				sessionSearchCellInt(sc.Cell(1)), sc.Text(2), sc.Text(3), sc.Text(4))
			return nil
		})
		if qerr != nil {
			if errors.Is(qerr, errSessionSearchAbort) {
				return nil, false
			}
			return nil, false
		}
		return out, true
	}
	msgGroups, msgOK := groupSig(msgTable, "session_message", msgCols, "session_id")
	if timedOut || stopped {
		return metas, nil, hasMsg, partCols, msgCols, timedOut, stopped, false, false
	}
	// Busy during group query is handled through a final error check below.
	if msgOK && hasMsg {
		for k, v := range msgGroups {
			sigs[k] = "m" + v
		}
	}
	if partTable != "" && partCols != nil && partCols["session_id"] && partCols["data"] {
		partGroups, partOK := groupSig(partTable, "session_part", partCols, "session_id")
		if timedOut || stopped {
			return metas, nil, hasMsg, partCols, msgCols, timedOut, stopped, false, false
		}
		if partOK {
			for sid, v := range partGroups {
				sigs[sid] = sigs[sid] + "|p" + v
			}
		}
	}
	// Fill a deterministic empty-message signature for sessions with no rows.
	for _, m := range metas {
		if _, ok := sigs[m.SessionID]; !ok {
			if hasMsg {
				sigs[m.SessionID] = "m0:0:0:0|p0:0:0:0"
			} else {
				sigs[m.SessionID] = "nomessages"
			}
		} else if !hasMsg {
			sigs[m.SessionID] = "nomessages"
		}
	}
	return metas, sigs, hasMsg, partCols, msgCols, false, false, false, false
}

func sessionSearchReadStoreUpdates(path string, oldRows map[string]*sessionSearchOldRow,
	deadline time.Time, stopCh <-chan struct{}) (newIDs map[string]bool, updates []*sessionSearchStoreUpdate,
	timedOut, stopped, busy, errFlag bool, fpAfter openCodeStoreScanState) {
	fpBefore := openCodeStoreScanStateFor(path)
	metas, sigs, hasMsg, partCols, msgCols, t, s, b, e := sessionSearchReadStore(path, oldRows, deadline, stopCh)
	if t || s || b || e {
		return nil, nil, t, s, b, e, openCodeStoreScanStateFor(path)
	}
	newIDs = map[string]bool{}
	updates = make([]*sessionSearchStoreUpdate, 0, len(metas))
	st, oerr := openSQLiteStoreReadOnly(path)
	if oerr != nil {
		return nil, nil, false, false, false, true, openCodeStoreScanStateFor(path)
	}
	defer st.close()
	for _, meta := range metas {
		if ct, cs := sessionSearchDeadlineCheck(deadline, stopCh); ct || cs {
			return nil, nil, ct, cs, false, false, openCodeStoreScanStateFor(path)
		}
		newIDs[meta.SessionID] = true
		msgSig := sigs[meta.SessionID]
		old := oldRows[meta.SessionID]
		sameStore := old != nil && old.StorePath == path
		metaSame := sameStore && old.Title == meta.Title && old.ParentID == meta.ParentID &&
			old.Agent == meta.Agent && old.Work == meta.Work &&
			old.CreatedAt == meta.CreatedAt && old.UpdatedAt == meta.UpdatedAt
		sigSame := sameStore && old.MsgSig == msgSig
		if metaSame && sigSame {
			continue
		}
		if sigSame && sameStore && old.UpdatedAt == meta.UpdatedAt {
			updates = append(updates, &sessionSearchStoreUpdate{
				old: old, meta: meta, msgSig: msgSig, metaOnly: true,
				first: old.FirstMessage, last: old.LastMessage,
				text: "", // transcript preserved in docs
			})
			continue
		}
		transcript, first, last, rt, rs, rb := sessionSearchReadSessionText(st, msgCols, partCols, meta.SessionID, deadline, stopCh)
		if rt || rs {
			return nil, nil, rt, rs, false, false, openCodeStoreScanStateFor(path)
		}
		if rb {
			return nil, nil, false, false, true, false, openCodeStoreScanStateFor(path)
		}
		if !hasMsg {
			transcript, first, last = "", "", ""
		}
		updates = append(updates, &sessionSearchStoreUpdate{
			old: old, meta: meta, msgSig: msgSig, full: true,
			first: first, last: last, text: transcript,
		})
	}
	fpAfter = openCodeStoreScanStateFor(path)
	if !sessionSearchFingerprintEqualState(fpBefore, fpAfter) {
		return nil, nil, false, false, false, false, fpAfter
	}
	return newIDs, updates, false, false, false, false, fpAfter
}

func sessionSearchFingerprintEqualState(a, b openCodeStoreScanState) bool {
	return a == b
}

func sessionSearchRunRefresh(db *sqliteStore, s *contextService, oldRows map[string]*sessionSearchOldRow,
	stores map[string]string, catalog map[string]*codeSessionCatalogEntry, deadline time.Time,
	req sessionSearchRequest, terms []string, rebuilt bool) (out sessionSearchOutcome) {
	out.Available = true
	out.Status = "complete"
	out.Rebuilt = rebuilt
	out.QueryTerms = len(terms)
	stopped := false
	timedOut := false
	checkAbort := func() bool {
		t, st := sessionSearchDeadlineCheck(deadline, s.stopCh)
		if t {
			timedOut = true
			out.TimedOut = true
		}
		if st {
			stopped = true
		}
		if t || st {
			return true
		}
		return false
	}
	candidates := s.opencodeStoreCandidates()
	if len(candidates) > sessionSearchMaxStores {
		candidates = candidates[:sessionSearchMaxStores]
	}
	candSet := map[string]bool{}
	for _, c := range candidates {
		candSet[c.Path] = true
	}
	// Remove stores that are no longer context candidates.
	removePaths := make([]string, 0)
	for p := range stores {
		if !candSet[p] {
			removePaths = append(removePaths, p)
		}
	}
	sort.Strings(removePaths)
	for _, p := range removePaths {
		if checkAbort() {
			break
		}
		err := withSQLiteTx(db, func(tx *sqliteStore) error {
			for sid, row := range oldRows {
				if row.StorePath == p {
					if err := sessionSearchDeleteDocTx(tx, row.ID); err != nil {
						return err
					}
					delete(oldRows, sid)
					out.Removed++
				}
			}
			return tx.execSQL("DELETE FROM stores WHERE path=?", p)
		})
		if err != nil {
			if workspaceFTSSQLiteBusy(db) {
				out.Available = false
				out.Reason = "index_locked"
				return out
			}
			out.Available = false
			out.Reason = "index_write_failed"
			return out
		}
		delete(stores, p)
	}
	for _, cand := range candidates {
		path := cand.Path
		if stopAborted := checkAbort(); stopAborted {
			break
		}
		usable, missing := sessionSearchStoreStatus(path)
		if !usable || missing {
			// Missing/unsafe store: drop previously indexed rows from this
			// path without touching the store itself.
			if _, had := stores[path]; had {
				err := withSQLiteTx(db, func(tx *sqliteStore) error {
					for sid, row := range oldRows {
						if row.StorePath == path {
							if err := sessionSearchDeleteDocTx(tx, row.ID); err != nil {
								return err
							}
							delete(oldRows, sid)
							out.Removed++
						}
					}
					return tx.execSQL("DELETE FROM stores WHERE path=?", path)
				})
				if err != nil {
					if workspaceFTSSQLiteBusy(db) {
						out.Available = false
						out.Reason = "index_locked"
						return out
					}
					out.Available = false
					out.Reason = "index_write_failed"
					return out
				}
				delete(stores, path)
			}
			continue
		}
		fpBefore := openCodeStoreScanStateFor(path)
		fpStr := sessionSearchFingerprintString(fpBefore)
		if _, ok := stores[path]; ok && stores[path] == fpStr {
			continue
		}
		newIDs, updates, t, st, busy, errFlag, fpAfter := sessionSearchReadStoreUpdates(path, oldRows, deadline, s.stopCh)
		if t || st {
			if st {
				stopped = true
			}
			if t {
				timedOut = true
				out.TimedOut = true
			}
			break
		}
		if busy {
			// Keep the previous cached store rows/fingerprint; retry later.
			continue
		}
		if errFlag {
			// Malformed/corrupt store: drop its previously indexed rows and
			// retry on a future refresh after the file is repaired.
			if _, had := stores[path]; had {
				err := withSQLiteTx(db, func(tx *sqliteStore) error {
					for sid, row := range oldRows {
						if row.StorePath == path {
							if err := sessionSearchDeleteDocTx(tx, row.ID); err != nil {
								return err
							}
							delete(oldRows, sid)
							out.Removed++
						}
					}
					return tx.execSQL("DELETE FROM stores WHERE path=?", path)
				})
				if err != nil {
					if workspaceFTSSQLiteBusy(db) {
						out.Available = false
						out.Reason = "index_locked"
						return out
					}
					out.Available = false
					out.Reason = "index_write_failed"
					return out
				}
				delete(stores, path)
			}
			continue
		}
		if !sessionSearchFingerprintEqualState(fpBefore, fpAfter) {
			// Store changed while reading; let the next refresh pick it up.
			continue
		}
		// Apply one store's updates atomically.
		var maxID int64
		for _, row := range oldRows {
			if row.ID > maxID {
				maxID = row.ID
			}
		}
		err := withSQLiteTx(db, func(tx *sqliteStore) error {
			// Deletes for sessions absent from this store.
			for sid, row := range oldRows {
				if row.StorePath != path {
					continue
				}
				if !newIDs[sid] {
					if err := sessionSearchDeleteDocTx(tx, row.ID); err != nil {
						return err
					}
					delete(oldRows, sid)
					out.Removed++
				}
			}
			for _, u := range updates {
				if u.metaOnly {
					row := u.old
					if row == nil {
						continue
					}
					row.StorePath = path
					row.Title = u.meta.Title
					row.ParentID = u.meta.ParentID
					row.Agent = u.meta.Agent
					row.Work = u.meta.Work
					row.CreatedAt = u.meta.CreatedAt
					row.UpdatedAt = u.meta.UpdatedAt
					row.MsgSig = u.msgSig
					// Preserve existing transcript terms; update metadata only.
					ce := catalog[row.SessionID]
					if err := sessionSearchMetaOnlyUpdateTx(tx, row, ce); err != nil {
						return err
					}
					out.Updated++
					continue
				}
				row := &sessionSearchOldRow{
					SessionID: u.meta.SessionID, StorePath: path,
					Title: u.meta.Title, ParentID: u.meta.ParentID,
					Agent: u.meta.Agent, Work: u.meta.Work,
					Status: "closed", Closed: true, Running: false,
					FirstMessage: u.first, LastMessage: u.last,
					CreatedAt: u.meta.CreatedAt, UpdatedAt: u.meta.UpdatedAt,
					MsgSig: u.msgSig, TranscriptLen: int64(len(u.text)),
				}
				existing := oldRows[u.meta.SessionID]
				if existing != nil {
					row.ID = existing.ID
					if existing.StorePath != path {
						// Duplicate session id across stores: row moves to the
						// most recently refreshed store deterministically.
						row.BufferID = existing.BufferID
					} else {
						row.BufferID = existing.BufferID
						row.Status = existing.Status
						row.Closed = existing.Closed
						row.Running = existing.Running
					}
				}
				if row.ID == 0 {
					if len(oldRows) >= sessionSearchMaxSessions {
						continue
					}
					maxID++
					row.ID = maxID
				}
				ce := catalog[row.SessionID]
				title, meta, metaSig := sessionSearchUpdateMetaSig(row, ce)
				docSig := sessionSearchHash(title + "\x00" + meta + "\x00" + u.text)
				row.MetaSig = metaSig
				row.DocSig = docSig
				if err := sessionSearchUpsertRowTx(tx, row, title, meta, u.text, metaSig, docSig, true); err != nil {
					return err
				}
				oldRows[row.SessionID] = row
				out.Updated++
			}
			return tx.execSQL("INSERT OR REPLACE INTO stores(path,fingerprint) VALUES(?,?)", path, fpStr)
		})
		if err != nil {
			if workspaceFTSSQLiteBusy(db) {
				out.Available = false
				out.Reason = "index_locked"
				return out
			}
			out.Available = false
			out.Reason = "index_write_failed"
			return out
		}
		stores[path] = fpStr
		out.Stores = len(stores)
	}
	if !timedOut && !stopped && !checkAbort() {
		// Catalog-only rows + catalog metadata overlay. This never opens an
		// opencode store and never modifies the catalog. Skip the write
		// transaction entirely on warm unchanged searches.
		needOverlay := false
		for sid, row := range oldRows {
			if row.StorePath == "catalog" {
				if _, ok := catalog[sid]; !ok {
					needOverlay = true
					break
				}
			}
		}
		if !needOverlay {
			for sid, ce := range catalog {
				if ce == nil || sid == "" {
					continue
				}
				row := oldRows[sid]
				if row == nil {
					needOverlay = true
					break
				}
				if row.StorePath == "catalog" &&
					(row.BufferID != ce.BufferID || row.Title != ce.Title ||
						row.ParentID != ce.ParentID || row.Agent != ce.Agent ||
						row.Work != ce.Work || row.Status != ce.Status ||
						row.Closed != ce.Closed || row.Running != ce.Running ||
						row.FirstMessage != ce.FirstMessage || row.LastMessage != ce.LastMessage ||
						row.CreatedAt != ce.CreatedAt || row.UpdatedAt != ce.UpdatedAt) {
					needOverlay = true
					break
				}
				_, _, msig := sessionSearchUpdateMetaSig(row, ce)
				if msig != row.MetaSig {
					needOverlay = true
					break
				}
			}
		}
		if !needOverlay {
			for _, row := range oldRows {
				if row.StorePath == "catalog" {
					continue
				}
				_, _, msig := sessionSearchUpdateMetaSig(row, catalog[row.SessionID])
				if msig != row.MetaSig {
					needOverlay = true
					break
				}
			}
		}
		if !needOverlay {
			goto finishRefresh
		}
		var maxID int64
		for _, row := range oldRows {
			if row.ID > maxID {
				maxID = row.ID
			}
		}
		err := withSQLiteTx(db, func(tx *sqliteStore) error {
			for sid, row := range oldRows {
				if row.StorePath == "catalog" {
					if _, ok := catalog[sid]; !ok {
						if err := sessionSearchDeleteDocTx(tx, row.ID); err != nil {
							return err
						}
						delete(oldRows, sid)
						out.Removed++
					}
				}
			}
			for sid, ce := range catalog {
				if ce == nil || sid == "" {
					continue
				}
				row := oldRows[sid]
				if row == nil {
					if len(oldRows) >= sessionSearchMaxSessions {
						continue
					}
					maxID++
					row = &sessionSearchOldRow{
						ID: maxID, SessionID: sid, StorePath: "catalog",
						BufferID: ce.BufferID, Title: ce.Title, ParentID: ce.ParentID,
						Agent: ce.Agent, Work: ce.Work, Status: ce.Status,
						Closed: ce.Closed, Running: ce.Running,
						FirstMessage: ce.FirstMessage, LastMessage: ce.LastMessage,
						CreatedAt: ce.CreatedAt, UpdatedAt: ce.UpdatedAt,
						MsgSig: "catalog",
					}
					oldRows[sid] = row
					title, meta, metaSig := sessionSearchUpdateMetaSig(row, ce)
					docSig := sessionSearchHash(title + "\x00" + meta + "\x00")
					row.MetaSig = metaSig
					row.DocSig = docSig
					if err := sessionSearchUpsertRowTx(tx, row, title, meta, "", metaSig, docSig, true); err != nil {
						return err
					}
					out.Updated++
					continue
				}
				if row.StorePath == "catalog" {
					row.BufferID = ce.BufferID
					row.Title = ce.Title
					row.ParentID = ce.ParentID
					row.Agent = ce.Agent
					row.Work = ce.Work
					row.Status = ce.Status
					row.Closed = ce.Closed
					row.Running = ce.Running
					row.FirstMessage = ce.FirstMessage
					row.LastMessage = ce.LastMessage
					row.CreatedAt = ce.CreatedAt
					row.UpdatedAt = ce.UpdatedAt
					row.MsgSig = "catalog"
					row.TranscriptLen = 0
				}
				title, meta, metaSig := sessionSearchUpdateMetaSig(row, ce)
				if metaSig != row.MetaSig {
					if err := tx.execSQL(fmt.Sprintf("UPDATE docs SET session_id=?,title=?,meta=? WHERE rowid=%d", row.ID),
						row.SessionID, title, meta); err != nil {
						return err
					}
					if err := tx.execSQL(fmt.Sprintf("UPDATE sessions SET meta_sig=? WHERE id=%d", row.ID),
						metaSig); err != nil {
						return err
					}
					row.MetaSig = metaSig
					out.Updated++
				}
				if row.StorePath == "catalog" {
					closed := 0
					if row.Closed {
						closed = 1
					}
					running := 0
					if row.Running {
						running = 1
					}
					if err := tx.execSQL(`UPDATE sessions SET buffer_id=?,title=?,parent_id=?,agent=?,work=?,status=?,closed=?,running=?,first_message=?,last_message=?,created_at=?,updated_at=? WHERE id=?`,
						row.BufferID, row.Title, row.ParentID, row.Agent, row.Work,
						row.Status, strconv.Itoa(closed), strconv.Itoa(running),
						row.FirstMessage, row.LastMessage,
						strconv.FormatInt(row.CreatedAt, 10), strconv.FormatInt(row.UpdatedAt, 10),
						strconv.FormatInt(row.ID, 10)); err != nil {
						return err
					}
				}
			}
			// Recompute overlays for store-backed rows (including entries whose
			// catalog metadata was removed) so docs title/meta stay in sync.
			for _, row := range oldRows {
				if row.StorePath == "catalog" {
					continue
				}
				ce := catalog[row.SessionID]
				title, meta, metaSig := sessionSearchUpdateMetaSig(row, ce)
				if metaSig == row.MetaSig {
					continue
				}
				if err := tx.execSQL(fmt.Sprintf("UPDATE docs SET session_id=?,title=?,meta=? WHERE rowid=%d", row.ID),
					row.SessionID, title, meta); err != nil {
					return err
				}
				if err := tx.execSQL(fmt.Sprintf("UPDATE sessions SET meta_sig=? WHERE id=%d", row.ID), metaSig); err != nil {
					return err
				}
				row.MetaSig = metaSig
				out.Updated++
			}
			return nil
		})
		if err != nil {
			if workspaceFTSSQLiteBusy(db) {
				out.Available = false
				out.Reason = "index_locked"
				return out
			}
			out.Available = false
			out.Reason = "index_write_failed"
			return out
		}
	}
finishRefresh:
	out.Stores = len(stores)
	out.Indexed = len(oldRows)
	if path, ok := sessionSearchIndexPath(s); ok {
		if fi, safe := sessionSearchOwnedRegular0600(path); safe {
			out.Bytes = fi.Size()
			if fi.Size() > sessionSearchMaxIndexBytes {
				out.Available = false
				out.Reason = "index_oversize"
				return out
			}
		} else {
			out.Available = false
			out.Reason = "index_unsafe"
			return out
		}
	}
	if timedOut || stopped {
		if stopped {
			out.Status = "cancelled"
		} else {
			out.Status = "timed_out"
		}
		return out
	}
	if len(terms) == 0 {
		return out
	}
	matchExpr := buildSessionSearchMatchExpr(terms)
	if matchExpr == "" {
		return out
	}
	rowsLimit := req.Limit + 1
	if req.DirFilter != "" {
		rowsLimit = sessionSearchMaxSessions
	}
	if rowsLimit < 1 {
		rowsLimit = 1
	}
	if rowsLimit > sessionSearchMaxSessions {
		rowsLimit = sessionSearchMaxSessions
	}
	q := `SELECT s.session_id,s.title,s.parent_id,s.agent,s.work,s.status,s.closed,s.running,s.first_message,s.last_message,s.created_at,s.updated_at,snippet(docs,3,'','','…',24),bm25(docs),s.buffer_id FROM docs JOIN sessions s ON s.id=docs.rowid WHERE docs MATCH ?`
	if !req.IncludeSubagents {
		q += " AND s.parent_id = ''"
	}
	q += " ORDER BY bm25(docs) ASC, s.updated_at DESC, s.session_id ASC LIMIT " + strconv.Itoa(rowsLimit)
	live := sessionSearchLiveSnapshot(s)
	rows := make([]codeSessionSearchRow, 0, req.Limit)
	truncated := false
	scanned := 0
	qerr := db.queryDirect(q, []string{matchExpr}, false, func(sc *sqliteRowScanner) error {
		if t, st := sessionSearchDeadlineCheck(deadline, s.stopCh); t || st {
			if t {
				out.TimedOut = true
				out.Status = "timed_out"
			} else {
				out.Status = "cancelled"
			}
			return errSessionSearchAbort
		}
		scanned++
		rawWork := sc.Text(4)
		if req.DirFilter != "" {
			if rawWork == "" {
				return nil
			}
			abs, ok := absCwdForAttempt(s.legacyBaseCwd(), rawWork)
			if !ok || abs != req.DirFilter {
				return nil
			}
		}
		if len(rows) >= req.Limit {
			truncated = true
			return errSessionSearchAbort
		}
		row := codeSessionSearchRow{
			SessionID: sc.Text(0), Title: sc.Text(1), ParentID: sc.Text(2),
			Agent: sc.Text(3), Work: rawWork, Status: sc.Text(5),
			Closed:       sessionSearchCellInt(sc.Cell(6)) != 0,
			Running:      sessionSearchCellInt(sc.Cell(7)) != 0,
			FirstMessage: sc.Text(8), LastMessage: sc.Text(9),
			CreatedAt: sessionSearchCellInt(sc.Cell(10)),
			UpdatedAt: sessionSearchCellInt(sc.Cell(11)),
			Preview:   sc.Text(12), Score: sessionSearchCellFloat(sc.Cell(13)),
			BufferID: sc.Text(14),
		}
		ce := catalog[row.SessionID]
		if ce != nil {
			if ce.Title != "" {
				row.Title = ce.Title
			}
			if ce.ParentID != "" {
				row.ParentID = ce.ParentID
			}
			if ce.Agent != "" {
				row.Agent = ce.Agent
			}
			if ce.Work != "" {
				row.Work = ce.Work
			}
			if ce.Status != "" {
				row.Status = ce.Status
			}
			row.Closed = ce.Closed
			row.Running = ce.Running
			if ce.FirstMessage != "" {
				row.FirstMessage = ce.FirstMessage
			}
			if ce.LastMessage != "" {
				row.LastMessage = ce.LastMessage
			}
			if ce.BufferID != "" {
				row.BufferID = ce.BufferID
			}
			row.AdapterID = ce.AdapterID
			if ce.CreatedAt != 0 && row.CreatedAt == 0 {
				row.CreatedAt = ce.CreatedAt
			}
			if ce.UpdatedAt > row.UpdatedAt {
				row.UpdatedAt = ce.UpdatedAt
			}
		}
		if li, ok := live[row.SessionID]; ok {
			row.Closed = false
			row.Running = li.Running
			if li.Status != "" && li.Status != "closed" {
				row.Status = li.Status
			} else if row.Status == "" || row.Status == "closed" {
				row.Status = "idle"
			}
			if li.Title != "" {
				row.Title = li.Title
			}
			if li.Agent != "" {
				row.Agent = li.Agent
			}
			if li.Work != "" {
				row.Work = li.Work
			}
		}
		if row.Title == "" {
			row.Title = row.SessionID
		}
		if row.Status == "" {
			if row.Closed {
				row.Status = "closed"
			} else {
				row.Status = "idle"
			}
		}
		row.Title = sessionSearchSafeText(row.Title, 240)
		row.ParentID = sessionSearchCleanText(row.ParentID, 256)
		row.Agent = sessionSearchCleanText(row.Agent, MaxOpenCodeCatalogID)
		row.Work = sessionSearchCleanText(row.Work, 4096)
		row.Status = sessionSearchCleanText(row.Status, 32)
		row.FirstMessage = sessionSearchSafeText(row.FirstMessage, 240)
		row.LastMessage = sessionSearchSafeText(row.LastMessage, 240)
		preview := row.Preview
		if strings.TrimSpace(preview) == "" {
			if row.FirstMessage != "" {
				preview = row.FirstMessage
			} else if row.LastMessage != "" {
				preview = row.LastMessage
			} else {
				preview = row.Title
			}
		}
		row.Preview = sessionSearchSafeText(preview, sessionSearchMaxSnippetBytes)
		row.Snippet = row.Preview
		row.BufferID = sessionSearchCleanText(row.BufferID, 64)
		row.AdapterID = sessionSearchCleanText(row.AdapterID, 128)
		row.Rank = len(rows) + 1
		rows = append(rows, row)
		return nil
	})
	if qerr != nil && !errors.Is(qerr, errSessionSearchAbort) {
		if workspaceFTSSQLiteBusy(db) {
			out.Available = false
			out.Reason = "index_locked"
			return out
		}
		out.Available = false
		out.Reason = "index_query_failed"
		return out
	}
	if req.DirFilter != "" && scanned >= rowsLimit && len(rows) < req.Limit {
		truncated = true
	}
	out.Sessions = rows
	out.Truncated = truncated
	if out.TimedOut || out.Status == "timed_out" {
		out.TimedOut = true
		out.Status = "timed_out"
	}
	return out
}

func (s *contextService) runCodeSessionSearch(req sessionSearchRequest, terms []string, deadline time.Time) sessionSearchOutcome {
	if s == nil {
		return sessionSearchOutcome{Available: false, Reason: "context_unavailable"}
	}
	s.sessionSearchMu.Lock()
	defer s.sessionSearchMu.Unlock()
	path, ok := sessionSearchIndexPath(s)
	if !ok {
		return sessionSearchOutcome{Available: false, Reason: "runtime_unavailable"}
	}
	catalog := sessionSearchCatalogSnapshot(s)
	for attempt := 0; attempt < 2; attempt++ {
		db, rebuilt, reason := sessionSearchOpenIndex(path)
		if db == nil {
			if reason == "" {
				reason = "index_unavailable"
			}
			return sessionSearchOutcome{Available: false, Reason: reason}
		}
		oldRows, err := sessionSearchLoadRows(db)
		if err != nil {
			busy := workspaceFTSSQLiteBusy(db)
			db.close()
			if busy {
				return sessionSearchOutcome{Available: false, Reason: "index_locked"}
			}
			if attempt == 0 && sessionSearchRemoveOwned(path) {
				continue
			}
			return sessionSearchOutcome{Available: false, Reason: "index_unsafe"}
		}
		stores, err := sessionSearchLoadStores(db)
		if err != nil {
			busy := workspaceFTSSQLiteBusy(db)
			db.close()
			if busy {
				return sessionSearchOutcome{Available: false, Reason: "index_locked"}
			}
			if attempt == 0 && sessionSearchRemoveOwned(path) {
				continue
			}
			return sessionSearchOutcome{Available: false, Reason: "index_unsafe"}
		}
		out := sessionSearchRunRefresh(db, s, oldRows, stores, catalog, deadline, req, terms, rebuilt)
		db.close()
		return out
	}
	return sessionSearchOutcome{Available: false, Reason: "index_unavailable"}
}
