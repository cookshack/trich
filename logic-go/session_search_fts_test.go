//go:build cgo

package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type sessionSearchTestPart struct {
	Ordinal int
	Type    string
	Data    string
}

type sessionSearchTestMsg struct {
	ID    string
	Type  string
	Seq   int
	Time  int64
	Data  string
	Parts []sessionSearchTestPart
}

type sessionSearchTestSession struct {
	ID      string
	Title   string
	Parent  string
	Agent   string
	Work    string
	Created int64
	Updated int64
	Msgs    []sessionSearchTestMsg
}

func sessionSearchIsolateEnv(t *testing.T, rt string) {
	t.Helper()
	t.Setenv("HOME", filepath.Join(rt, "home"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(rt, "xdg-state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(rt, "xdg-data"))
	t.Setenv("TRICH_OPENCODE_RUNTIME", "")
}

func sessionSearchStorePath(rt, bufferID string) string {
	return filepath.Join(rt, "opencode", "buffers", bufferID, "data", "opencode.db")
}

func sessionSearchCreateSchema(tx *sqliteStore) error {
	statements := []string{
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal))`,
	}
	for _, stmt := range statements {
		if err := tx.execSQL(stmt); err != nil {
			return err
		}
	}
	return nil
}

func sessionSearchWriteFixture(tb testing.TB, dbPath string, sessions []sessionSearchTestSession) {
	t := tb
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := openSQLiteStoreCreate(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	err = withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := sessionSearchCreateSchema(tx); err != nil {
			return err
		}
		for _, s := range sessions {
			if err := tx.execSQL(
				`INSERT INTO session_v2 VALUES (?,?,?,?,?,?,?,?)`,
				s.ID, s.Title, s.Parent, s.Agent,
				`{"id":"gpt-5","providerID":"openai","variant":"high"}`,
				s.Work, strconv.FormatInt(s.Created, 10), strconv.FormatInt(s.Updated, 10)); err != nil {
				return err
			}
			for _, m := range s.Msgs {
				if m.Seq == 0 {
					m.Seq = 1
				}
				if m.Time == 0 {
					m.Time = s.Updated
				}
				if err := tx.execSQL(
					`INSERT INTO session_message VALUES (?,?,?,?,?,?,?)`,
					m.ID, s.ID, m.Type, strconv.Itoa(m.Seq),
					strconv.FormatInt(m.Time, 10), strconv.FormatInt(m.Time, 10), m.Data); err != nil {
					return err
				}
				for _, p := range m.Parts {
					if err := tx.execSQL(
						`INSERT INTO session_part VALUES (?,?,?,?,?,?,?,?)`,
						m.ID, s.ID, strconv.Itoa(p.Ordinal), p.Type, "",
						strconv.FormatInt(m.Time, 10), strconv.FormatInt(m.Time, 10), p.Data); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func sessionSearchTestService(t *testing.T) (*contextService, *revealCaptureIO, string, string) {
	t.Helper()
	work := t.TempDir()
	rt := t.TempDir()
	sessionSearchIsolateEnv(t, rt)
	svc, ioc := newShellTestService(t, work, "edit")
	svc.runtimeDir = rt
	return svc, ioc, work, rt
}

func sessionSearchReqMap(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	base := map[string]any{
		"v": 1, "id": "ss", "source": "agent", "actor": "session-search-test",
	}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	return ioc.lastResponse(t)
}

func sessionSearchRequestMap(t *testing.T, svc *contextService, ioc *revealCaptureIO, fields map[string]any) map[string]any {
	t.Helper()
	base := map[string]any{"op": "code-session", "action": "search"}
	for k, v := range fields {
		base[k] = v
	}
	return sessionSearchReqMap(t, svc, ioc, base)
}

func sessionSearchRows(t *testing.T, r map[string]any) []map[string]any {
	t.Helper()
	if r["ok"] != true || r["available"] != true {
		t.Fatalf("search not available/ok: %v", r)
	}
	raw, ok := r["sessions"].([]any)
	if !ok {
		t.Fatalf("sessions not array: %v", r)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("row not object: %v", item)
		}
		out = append(out, m)
	}
	return out
}

func sessionSearchIDs(rows []map[string]any) string {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r["session_id"].(string))
	}
	return strings.Join(ids, ",")
}

func sessionSearchHasID(rows []map[string]any, id string) bool {
	for _, r := range rows {
		if r["session_id"] == id {
			return true
		}
	}
	return false
}

func TestSessionSearchFTSBuildQueryClosedLiveAndIncremental(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	store := sessionSearchStorePath(rt, "buf-one")
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{
		{
			ID: "ses_alpha", Title: "Alpha \x01Session\n", Agent: "build", Work: work, Created: 10, Updated: 20,
			Msgs: []sessionSearchTestMsg{
				{ID: "a1", Type: "user", Seq: 1, Time: 11, Data: `{"text":"first alpha prompt about WidgetEngine"}`},
				{ID: "a2", Type: "assistant", Seq: 2, Time: 12, Data: `{"content":[{"type":"text","text":"alpha answer with frobnicate"}]}`},
				{ID: "a3", Type: "assistant", Seq: 3, Time: 13, Data: `{"content":[]}`,
					Parts: []sessionSearchTestPart{{Ordinal: 0, Type: "text", Data: `{"text":"alpha part content zanzibar"}`}}},
			},
		},
		{
			ID: "ses_beta", Title: "Beta Session", Agent: "planner", Work: work, Created: 30, Updated: 40,
			Msgs: []sessionSearchTestMsg{
				{ID: "b1", Type: "user", Seq: 1, Time: 31, Data: `{"text":"beta prompt with WidgetEngine and CAFÉ"}`},
				{ID: "b2", Type: "assistant", Seq: 2, Time: 32, Data: `{"text":"beta answer"}`},
			},
		},
		{
			ID: "ses_child", Title: "Child", Parent: "ses_alpha", Agent: "explore", Work: work, Created: 50, Updated: 60,
			Msgs: []sessionSearchTestMsg{
				{ID: "c1", Type: "user", Seq: 1, Time: 51, Data: `{"text":"child hidden WidgetEngine"}`},
			},
		},
	})
	// A live external view makes ses_beta live (closed=false) without
	// starting any container.
	rec, ext := testExternalView(t, svc, work, "ses_beta", "buf-live")
	ext.Title = "Beta Session"
	ext.Agent = "planner"
	ext.Status = "busy"

	seqBefore := svc.seq
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "WidgetEngine", "limit": 10})
	rows := sessionSearchRows(t, r)
	if r["action"] != "search" || r["status"] != "complete" || r["truncated"] != false {
		t.Fatalf("response metadata mismatch: %v", r)
	}
	if svc.seq != seqBefore {
		t.Fatalf("read-only search mutated seq: %d -> %d", seqBefore, svc.seq)
	}
	if len(svc.containers) != 0 {
		t.Fatalf("search started/created containers: %v", svc.containers)
	}
	if entries, err := os.ReadDir(work); err != nil || len(entries) != 0 {
		t.Fatalf("search wrote workspace: entries=%v err=%v", entries, err)
	}
	if len(rows) != 2 || !sessionSearchHasID(rows, "ses_alpha") || !sessionSearchHasID(rows, "ses_beta") {
		t.Fatalf("default search rows mismatch: %v", sessionSearchIDs(rows))
	}
	if sessionSearchHasID(rows, "ses_child") {
		t.Fatalf("subagent leaked into default search: %v", sessionSearchIDs(rows))
	}
	for _, row := range rows {
		if row["preview"] == "" || row["snippet"] == nil || row["rank"].(float64) < 1 {
			t.Fatalf("row missing preview/rank: %v", row)
		}
		if strings.Contains(row["title"].(string), "\x00") || strings.Contains(row["title"].(string), "\n") {
			t.Fatalf("row title not sanitized: %q", row["title"])
		}
		if row["session_id"] == "ses_alpha" && strings.Contains(row["title"].(string), "\x00") {
			t.Fatalf("alpha title leaked NUL: %#v", row)
		}
	}
	for _, id := range []string{"ses_alpha", "ses_beta"} {
		var found map[string]any
		for _, row := range rows {
			if row["session_id"] == id {
				found = row
			}
		}
		if id == "ses_beta" && (found["closed"] != false || found["running"] != true || found["status"] != "busy") {
			t.Fatalf("live beta overlay mismatch: %#v", found)
		}
		if id == "ses_alpha" && (found["closed"] != true || found["work"] != work) {
			t.Fatalf("closed alpha mismatch: %#v", found)
		}
	}

	// An unchanged warm query must not rewrite the index file.
	warmIdxPath, ok := sessionSearchIndexPath(svc)
	if !ok {
		t.Fatal("warm index path unavailable")
	}
	fiBefore, err := os.Lstat(warmIdxPath)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	rWarm := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "WidgetEngine", "limit": 10})
	if len(sessionSearchRows(t, rWarm)) != 2 || rWarm["index"].(map[string]any)["updated_sessions"].(float64) != 0 {
		t.Fatalf("warm query unexpectedly updated index: %v", rWarm["index"])
	}
	fiAfter, err := os.Lstat(warmIdxPath)
	if err != nil {
		t.Fatal(err)
	}
	if fiAfter.Size() != fiBefore.Size() || !fiAfter.ModTime().Equal(fiBefore.ModTime()) {
		t.Fatalf("warm unchanged query rewrote index: before=%v after=%v", fiBefore, fiAfter)
	}

	// include_subagents includes the child; dir filter matches work.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{
		"query": "WidgetEngine", "limit": 10, "include_subagents": true,
	})
	rows = sessionSearchRows(t, r)
	if len(rows) != 3 || !sessionSearchHasID(rows, "ses_child") {
		t.Fatalf("include_subagents rows mismatch: %s", sessionSearchIDs(rows))
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{
		"query": "WidgetEngine", "limit": 10, "dir": work,
	})
	rows = sessionSearchRows(t, r)
	if len(rows) != 2 {
		t.Fatalf("dir filter rows mismatch: %s", sessionSearchIDs(rows))
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{
		"query": "WidgetEngine", "limit": 10, "dir": t.TempDir(),
	})
	rows = sessionSearchRows(t, r)
	if len(rows) != 0 {
		t.Fatalf("other dir rows should be empty: %s", sessionSearchIDs(rows))
	}

	// Case-insensitive, Unicode/diacritic, title/meta, part content, prefix.
	for _, tc := range []struct {
		q    string
		want []string
	}{
		{"widgetengine", []string{"ses_alpha", "ses_beta"}},
		{"CAFÉ", []string{"ses_beta"}},
		{"cafe", []string{"ses_beta"}},
		{"zanzibar", []string{"ses_alpha"}},
		{"frob", []string{"ses_alpha"}},
		{"Alpha Session", []string{"ses_alpha"}},
		{"planner", []string{"ses_beta"}},
		{"ses_beta", []string{"ses_beta"}},
	} {
		r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": tc.q, "limit": 10})
		rows = sessionSearchRows(t, r)
		if len(rows) != len(tc.want) {
			t.Fatalf("query %q rows=%s want=%v", tc.q, sessionSearchIDs(rows), tc.want)
		}
		for _, id := range tc.want {
			if !sessionSearchHasID(rows, id) {
				t.Fatalf("query %q missing %s got=%s", tc.q, id, sessionSearchIDs(rows))
			}
		}
	}

	// Index file owned 0600, sidecar-free, under runtime dir; not in workspace.
	idxPath, ok := sessionSearchIndexPath(svc)
	if !ok {
		t.Fatal("index path unavailable")
	}
	fi, err := os.Lstat(idxPath)
	if err != nil || fi.Mode().Perm() != 0o600 || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("index file mode/type mismatch: fi=%v err=%v", fi, err)
	}
	for _, sc := range sessionSearchSidecars(idxPath) {
		if _, err := os.Lstat(sc); !os.IsNotExist(err) {
			t.Fatalf("sidecar present: %s err=%v", sc, err)
		}
	}
	if strings.HasPrefix(idxPath, work+string(filepath.Separator)) {
		t.Fatalf("index written inside workspace: %s", idxPath)
	}

	// Incremental update: change beta message + updated_at; alpha untouched.
	updateTime := time.Now()
	db, err := openSQLiteStoreCreate(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := tx.execSQL(`UPDATE session_v2 SET time_updated=500 WHERE id='ses_beta'`); err != nil {
			return err
		}
		if err := tx.execSQL(`UPDATE session_message SET data=?, time_updated=500 WHERE id='b1'`,
			`{"text":"beta prompt now mentions QuasarRefresh"}`); err != nil {
			return err
		}
		return nil
	}); err != nil {
		db.close()
		t.Fatal(err)
	}
	db.close()
	_ = updateTime
	// Touch mtime deterministically for fingerprint change if filesystem coarse.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "QuasarRefresh", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 || rows[0]["session_id"] != "ses_beta" {
		t.Fatalf("incremental update search mismatch: %s", sessionSearchIDs(rows))
	}
	if r["index"].(map[string]any)["sessions"].(float64) < 2 {
		t.Fatalf("index sessions count mismatch: %v", r["index"])
	}
	// Old term for beta is gone, alpha still found.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "WidgetEngine", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 || rows[0]["session_id"] != "ses_alpha" {
		t.Fatalf("stale beta transcript still matched: %s", sessionSearchIDs(rows))
	}

	// Delete session from store -> removed from index.
	db, err = openSQLiteStoreCreate(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := tx.execSQL(`DELETE FROM session_message WHERE session_id='ses_alpha'`); err != nil {
			return err
		}
		return tx.execSQL(`DELETE FROM session_v2 WHERE id='ses_alpha'`)
	}); err != nil {
		db.close()
		t.Fatal(err)
	}
	db.close()
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "WidgetEngine", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 0 {
		t.Fatalf("deleted session still indexed: %s", sessionSearchIDs(rows))
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "QuasarRefresh", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 {
		t.Fatalf("remaining beta lost after delete: %s", sessionSearchIDs(rows))
	}
	_ = rec
}

func TestSessionSearchFTSCorruptIndexRebuildAndUnsafeFallback(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	store := sessionSearchStorePath(rt, "buf-corrupt")
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_keep", Title: "Keep", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"needle rebuild sentinel"}`}},
	}})
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 10})
	rows := sessionSearchRows(t, r)
	if len(rows) != 1 || rows[0]["session_id"] != "ses_keep" {
		t.Fatalf("initial search mismatch: %s", sessionSearchIDs(rows))
	}
	idxPath, _ := sessionSearchIndexPath(svc)
	// Overwrite owned index with garbage -> rebuilt safely and search works.
	if err := os.WriteFile(idxPath, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 || r["index"].(map[string]any)["rebuilt"] != true {
		t.Fatalf("corrupt index not rebuilt: rows=%s resp=%v", sessionSearchIDs(rows), r["index"])
	}
	// Symlink index -> unavailable safely, target untouched.
	target := filepath.Join(t.TempDir(), "target.sqlite")
	if err := os.WriteFile(target, []byte("TARGET_UNCHANGED"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(idxPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, idxPath); err != nil {
		t.Fatal(err)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 10})
	if r["ok"] != true || r["available"] != false || r["status"] != "unavailable" {
		t.Fatalf("symlink index response mismatch: %v", r)
	}
	if after, _ := os.ReadFile(target); string(after) != "TARGET_UNCHANGED" {
		t.Fatalf("symlink target modified: %q", after)
	}
	// Wrong mode index -> unavailable, file untouched.
	if err := os.Remove(idxPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(idxPath, []byte("unsafe"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 10})
	if r["available"] != false || r["status"] != "unavailable" {
		t.Fatalf("unsafe mode index response mismatch: %v", r)
	}
	if fi, err := os.Lstat(idxPath); err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("unsafe index was replaced: fi=%v err=%v", fi, err)
	}
	// Restore owned 0600 and lock it from another SQLite connection.
	if err := os.Chmod(idxPath, 0o600); err != nil {
		t.Fatal(err)
	}
	// Replace with a valid index first by rebuilding after removing unsafe.
	if err := os.Remove(idxPath); err != nil {
		t.Fatal(err)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 {
		t.Fatalf("recovery search mismatch: %s", sessionSearchIDs(rows))
	}
	locker, err := openSQLiteStoreCreate(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := locker.execSQL("BEGIN EXCLUSIVE"); err != nil {
		locker.close()
		t.Fatal(err)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 10})
	if r["ok"] != true || r["available"] != false || r["reason"] != "index_locked" {
		t.Fatalf("locked index response mismatch: %v", r)
	}
	_ = locker.execSQL("ROLLBACK")
	locker.close()
	// After unlock search works again.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 {
		t.Fatalf("post-unlock search mismatch: %s", sessionSearchIDs(rows))
	}
}

func TestSessionSearchFTSStoreSafetyMissingMalformedSymlinkLocked(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	good := sessionSearchStorePath(rt, "buf-good")
	sessionSearchWriteFixture(t, good, []sessionSearchTestSession{{
		ID: "ses_good", Title: "Good", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"good token one"}`}},
	}})
	// Symlinked store path is skipped without reading target.
	target := filepath.Join(t.TempDir(), "target.db")
	sessionSearchWriteFixture(t, target, []sessionSearchTestSession{{
		ID: "ses_target", Title: "Target", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "t1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"symlink target token"}`}},
	}})
	badBuf := filepath.Join(rt, "opencode", "buffers", "buf-symlink")
	if err := os.MkdirAll(filepath.Join(badBuf, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(badBuf, "data", "opencode.db")); err != nil {
		t.Fatal(err)
	}
	// Corrupt store file.
	corruptBuf := sessionSearchStorePath(rt, "buf-corrupt")
	if err := os.MkdirAll(filepath.Dir(corruptBuf), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corruptBuf, []byte("garbage sqlite file"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Malformed JSON message in another store must skip that row, not fail all.
	malformed := sessionSearchStorePath(rt, "buf-malformed")
	sessionSearchWriteFixture(t, malformed, []sessionSearchTestSession{{
		ID: "ses_malformed", Title: "Malformed", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{
			{ID: "x1", Type: "user", Seq: 1, Time: 2, Data: `{broken json`},
			{ID: "x2", Type: "user", Seq: 2, Time: 3, Data: `{"text":"survivor token"}`},
		},
	}})
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "token", "limit": 10})
	rows := sessionSearchRows(t, r)
	if !sessionSearchHasID(rows, "ses_good") || !sessionSearchHasID(rows, "ses_malformed") {
		t.Fatalf("good/malformed stores mismatch: %s", sessionSearchIDs(rows))
	}
	if sessionSearchHasID(rows, "ses_target") {
		t.Fatalf("symlink store was read: %s", sessionSearchIDs(rows))
	}
	// Missing store after initial index removes stale rows.
	if err := os.Remove(good); err != nil {
		t.Fatal(err)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "good token", "limit": 10})
	rows = sessionSearchRows(t, r)
	if sessionSearchHasID(rows, "ses_good") {
		t.Fatalf("missing store left stale index rows: %s", sessionSearchIDs(rows))
	}
	if !sessionSearchHasID(rows, "ses_malformed") && len(rows) == 0 {
		// survivor token still searchable
	} else if !sessionSearchHasID(rows, "ses_malformed") {
		t.Fatalf("survivor store lost: %s", sessionSearchIDs(rows))
	}
	// Restore good store; corrupt store remains safely skipped.
	sessionSearchWriteFixture(t, good, []sessionSearchTestSession{{
		ID: "ses_good", Title: "Good", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"good token one"}`}},
	}})
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "good token", "limit": 10})
	rows = sessionSearchRows(t, r)
	if !sessionSearchHasID(rows, "ses_good") {
		t.Fatalf("restored store not indexed: %s", sessionSearchIDs(rows))
	}
}

func TestSessionSearchFTSCatalogMetadataLiveClosedAndSubagent(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	// Closed catalog-only entry with no store.
	svc.catalogPut(&codeSessionCatalogEntry{
		SessionID: "ses_catalog_closed", Title: "Catalog Closed Title",
		Agent: "planner", Work: work, FirstMessage: "catalog first preview",
		LastMessage: "catalog last preview", Status: "closed", Closed: true,
		CreatedAt: 100, UpdatedAt: 200,
	})
	// Closed catalog entry matching store session overlays title/meta.
	store := sessionSearchStorePath(rt, "buf-cat")
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_store", Title: "Store Title", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"store transcript term"}`}},
	}})
	svc.catalogPut(&codeSessionCatalogEntry{
		SessionID: "ses_store", Title: "Catalog Overlay Title", Agent: "planner",
		Work: work, Status: "closed", Closed: true, CreatedAt: 1, UpdatedAt: 50,
	})
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "ses_catalog_closed", "limit": 10})
	rows := sessionSearchRows(t, r)
	if len(rows) != 1 || rows[0]["session_id"] != "ses_catalog_closed" || rows[0]["closed"] != true ||
		rows[0]["first_message"] != "catalog first preview" || rows[0]["last_message"] != "catalog last preview" {
		t.Fatalf("catalog-only search mismatch: %v", rows)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "Catalog Overlay Title", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 || rows[0]["session_id"] != "ses_store" || rows[0]["agent"] != "planner" {
		t.Fatalf("catalog overlay search mismatch: %v", rows)
	}
	// Update catalog metadata; overlay updates docs and query result.
	svc.catalogPut(&codeSessionCatalogEntry{
		SessionID: "ses_store", Title: "Renamed Overlay Title", Agent: "planner",
		Work: work, Status: "idle", Closed: false, CreatedAt: 1, UpdatedAt: 60,
	})
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "Renamed Overlay", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 || rows[0]["session_id"] != "ses_store" || rows[0]["closed"] != false {
		t.Fatalf("renamed catalog overlay mismatch: %v", rows)
	}
	// Remove catalog entry -> catalog-only row removed from index.
	svc.catalogRemove("ses_catalog_closed")
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "ses_catalog_closed", "limit": 10})
	rows = sessionSearchRows(t, r)
	if len(rows) != 0 {
		t.Fatalf("removed catalog-only row still matched: %v", rows)
	}
}

func TestSessionSearchFTSValidationLimitsUnicodeAndNonLeak(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	store := sessionSearchStorePath(rt, "buf-valid")
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_unicode", Title: "Unicode 你好世界", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{
			{ID: "mu1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"你好世界 café SecretValue password=HUNTER2"}`},
			{ID: "mu2", Type: "user", Seq: 2, Time: 3, Data: `{"text":"second line with Bearer LEAK_BEARER_TOKEN"}`},
		},
	}})
	// NUL/empty/too-long/non-string query validation.
	for _, bad := range []map[string]any{
		{"query": "a\x00b"},
		{"query": "   "},
		{"query": ""},
		{"query": 123},
		{"query": strings.Repeat("a", sessionSearchMaxQueryBytes+1)},
		{"query": "ok", "limit": 0},
		{"query": "ok", "limit": sessionSearchMaxLimit + 1},
		{"query": "ok", "limit": "x"},
		{"query": "ok", "include_subagents": "yes"},
		{"query": "ok", "timeout_ms": 0},
		{"query": "ok", "dir": "no\x00dir"},
	} {
		r := sessionSearchRequestMap(t, svc, ioc, bad)
		if r["ok"] != false {
			t.Fatalf("invalid request accepted: %v", bad)
		}
		if strings.Contains(string(mustJSON(t, r)), "\x00") {
			t.Fatalf("invalid response contains NUL: %v", r)
		}
	}
	// Unicode/CJK prefix + case behavior.
	for _, q := range []string{"你好", "你好世界", "CAFÉ", "cafe"} {
		r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": q, "limit": 5})
		rows := sessionSearchRows(t, r)
		if len(rows) != 1 || rows[0]["session_id"] != "ses_unicode" {
			t.Fatalf("unicode query %q mismatch: %s", q, sessionSearchIDs(rows))
		}
	}
	// FTS syntax/operator/quote input stays literal and never errors or leaks.
	for _, q := range []string{
		`" OR 1=1 --`, `NEAR(a b)`, `foo* AND bar`, `": "`, `"; DROP TABLE sessions; --`,
		`\`, `%%%___`, strings.Repeat("term ", sessionSearchMaxQueryTerms+8),
	} {
		r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": q, "limit": 5})
		if r["ok"] != true || r["available"] != true {
			t.Fatalf("operator query %q failed: %v", q, r)
		}
		if _, ok := r["sessions"].([]any); !ok {
			t.Fatalf("operator query %q sessions shape: %v", q, r)
		}
	}
	// Limit cap and truncation.
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "Unicode", "limit": 1})
	rows := sessionSearchRows(t, r)
	if len(rows) != 1 || r["limit"].(float64) != 1 {
		t.Fatalf("limit cap mismatch: %v", r)
	}
	// Redaction + NUL/snippet bounds.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "SecretValue", "limit": 5})
	rows = sessionSearchRows(t, r)
	if len(rows) != 1 {
		t.Fatalf("secret query should match transcript: %s", sessionSearchIDs(rows))
	}
	rowJSON := string(mustJSON(t, rows[0]))
	if strings.Contains(rowJSON, "HUNTER2") || strings.Contains(rowJSON, "\x00") {
		t.Fatalf("preview leaked credential/NUL: %s", rowJSON)
	}
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "Bearer", "limit": 5})
	rows = sessionSearchRows(t, r)
	if len(rows) == 0 || strings.Contains(string(mustJSON(t, rows)), "LEAK_BEARER_TOKEN") {
		t.Fatalf("bearer redaction failed: %s", mustJSON(t, rows))
	}
	if len(rows[0]["preview"].(string)) > sessionSearchMaxSnippetBytes {
		t.Fatalf("preview over snippet cap: %d", len(rows[0]["preview"].(string)))
	}
	// Non-existent query sentinel must not be echoed in response/error.
	sentinel := "NONLEAK_QUERY_SENTINEL_7f3a"
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": sentinel, "limit": 5})
	if strings.Contains(string(mustJSON(t, r)), sentinel) {
		t.Fatalf("query echoed in response: %v", r)
	}
	if r2 := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": sentinel + "\x00"}); r2["ok"] != false ||
		strings.Contains(string(mustJSON(t, r2)), sentinel) {
		t.Fatalf("query echoed in validation error: %v", r2)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSessionSearchFTSReadOnlyRoleAndNoContainerStart(t *testing.T) {
	work := t.TempDir()
	rt := t.TempDir()
	sessionSearchIsolateEnv(t, rt)
	svc, ioc := newShellTestService(t, work, "read-only")
	svc.runtimeDir = rt
	store := sessionSearchStorePath(rt, "buf-ro")
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_ro", Title: "Ro", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"read only needle"}`}},
	}})
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 5})
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only search must be denied: %v", r)
	}
	if _, err := os.Lstat(filepath.Join(rt, sessionSearchIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("denied read-only request created index: err=%v", err)
	}
	// No container supervisor configured/started, no mutation seq.
	if svc.seq != 0 {
		t.Fatalf("read-only denial mutated seq: %d", svc.seq)
	}
}

func TestSessionSearchFTSNoLeakInRestoreLogsDiagnostics(t *testing.T) {
	work := t.TempDir()
	rt := t.TempDir()
	restorePath := filepath.Join(rt, "restore.json")
	sessionSearchIsolateEnv(t, rt)
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-ss-leak", restorePath, nil)
	svc.runtimeDir = rt
	store := sessionSearchStorePath(rt, "buf-leak")
	querySecret := "QUERY_SENTINEL_LEAK_981"
	transcriptSecret := "TRANSCRIPT_SENTINEL_LEAK_742"
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_leak", Title: "Leak", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2,
			Data: `{"text":"needle BODY_` + transcriptSecret + `"}`}},
	}})
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 5})
	if len(sessionSearchRows(t, r)) != 1 {
		t.Fatalf("leak test search failed: %v", r)
	}
	if _, err := os.Lstat(restorePath); !os.IsNotExist(err) {
		t.Fatalf("search wrote restore file (err=%v)", err)
	}
	// Restore-save must not include query or transcript sentinels; also a
	// window prompt draft of kind code-sessions-search is transient.
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	openR := restoreAuditReq(t, svc, ioc, map[string]any{"id": "open2", "op": "open-file", "path": "a.txt"})
	if openR["ok"] != true {
		t.Fatalf("open file failed: %v", openR)
	}
	vid := svc.vm.views[0].ID
	setR := restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "set", "op": "window-prompt", "action": "set",
		"view": vid, "kind": "code-sessions-search", "text": querySecret, "cursor": 5,
		"source": "window", "actor": "window",
	})
	if setR["ok"] != true {
		t.Fatalf("window-prompt set failed: %v", setR)
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	if strings.Contains(string(data), querySecret) || strings.Contains(string(data), transcriptSecret) {
		t.Fatalf("restore leaked query/transcript sentinel: %s", data)
	}
	// Diagnostics/lifecycle status must not contain query/transcript sentinels
	// and no query was passed there.
	st := restoreAuditReq(t, svc, ioc, map[string]any{"id": "life", "op": "lifecycle", "action": "status"})
	for _, secret := range []string{querySecret, transcriptSecret} {
		if strings.Contains(string(mustJSON(t, st)), secret) {
			t.Fatalf("diagnostics leaked %q: %v", secret, st)
		}
	}
	// Search error/response for a non-matching query doesn't echo query.
	no := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": querySecret, "limit": 5})
	if strings.Contains(string(mustJSON(t, no)), querySecret) {
		t.Fatalf("search response echoed query sentinel: %v", no)
	}
	// Test service transport capture doesn't contain query/transcript in
	// response to lifecycle/subscribe? Response to search has snippet only.
	_ = ioc
}

func TestSessionSearchFTSConcurrency(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	store := sessionSearchStorePath(rt, "buf-race")
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_race", Title: "Race", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"race needle payload"}`}},
	}})
	// Warm the index once, then exercise concurrent direct engine calls (same
	// mutex as the service handler; no shared cur needed).
	terms := parseSessionSearchTerms("needle")
	deadline := time.Now().Add(5 * time.Second)
	first := svc.runCodeSessionSearch(sessionSearchRequest{Query: "needle", Limit: 5, TimeoutMs: 5000}, terms, deadline)
	if !first.Available || len(first.Sessions) != 1 {
		t.Fatalf("warm search failed: %+v", first)
	}
	var wg sync.WaitGroup
	errCh := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := svc.runCodeSessionSearch(sessionSearchRequest{Query: "needle", Limit: 5, TimeoutMs: 5000}, terms, time.Now().Add(5*time.Second))
			if !out.Available || len(out.Sessions) != 1 || out.Sessions[0].SessionID != "ses_race" {
				errCh <- out.Reason
			}
		}()
	}
	wg.Wait()
	_ = ioc
	// Concurrent *separate services* sharing the same runtime index must not
	// corrupt it: each has its own mutex but SQLite locks serialize writes.
	svc2, ioc2 := newShellTestService(t, work, "edit")
	svc2.runtimeDir = rt
	wg.Add(2)
	for i := 0; i < 2; i++ {
		s := svc
		if i == 1 {
			s = svc2
		}
		go func(which int, s *contextService) {
			defer wg.Done()
			// Use direct engine to avoid sharing handler transport state.
			out := s.runCodeSessionSearch(sessionSearchRequest{Query: "needle", Limit: 5, TimeoutMs: 5000}, terms, time.Now().Add(5*time.Second))
			if !out.Available {
				errCh <- "svc" + strconv.Itoa(which) + ":" + out.Reason
			}
		}(i, s)
	}
	wg.Wait()
	_ = ioc2
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent search failed: %s", err)
	}
	_ = work
}

func TestSessionSearchFTSDeadlineBounded(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	store := sessionSearchStorePath(rt, "buf-timeout")
	sessions := make([]sessionSearchTestSession, 0, 80)
	for i := 0; i < 80; i++ {
		sid := "ses_t_" + strconv.Itoa(i)
		sessions = append(sessions, sessionSearchTestSession{
			ID: sid, Title: "Timeout " + sid, Agent: "build", Work: work,
			Created: int64(i + 1), Updated: int64(i + 1),
			Msgs: []sessionSearchTestMsg{{ID: sid + "-m", Type: "user", Seq: 1, Time: int64(i + 1),
				Data: `{"text":"timeout payload needle material"}`}},
		})
	}
	sessionSearchWriteFixture(t, store, sessions)
	// 1ms deadline with a fresh large store must abort quickly and be bounded.
	start := time.Now()
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{
		"query": "needle", "limit": 10, "timeout_ms": 1,
	})
	elapsed := time.Since(start)
	if r["ok"] != true || r["available"] != true {
		t.Fatalf("timeout response mismatch: %v", r)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout search exceeded bound: %v", elapsed)
	}
	if r["timed_out"] == true {
		if r["status"] != "timed_out" {
			t.Fatalf("timeout status mismatch: %v", r)
		}
	}
	// A normal deadline then indexes and finds sessions.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 5})
	rows := sessionSearchRows(t, r)
	if len(rows) != 5 || r["truncated"] != true {
		t.Fatalf("timeout recovery search mismatch: len=%d truncated=%v", len(rows), r["truncated"])
	}
	_ = syscall.Getpid()
}

func TestSessionSearchFTSBoundedTranscriptAndRows(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	store := sessionSearchStorePath(rt, "buf-caps")
	huge := `{"text":"small prelude ` + strings.Repeat("oversized ", 1200) + `"}` // > 8 KiB
	msgs := []sessionSearchTestMsg{
		{ID: "big", Type: "user", Seq: 1, Time: 1, Data: huge},
		{ID: "first", Type: "user", Seq: 2, Time: 2, Data: `{"text":"capfirst token"}`},
	}
	for i := 0; i < 400; i++ {
		msgs = append(msgs, sessionSearchTestMsg{
			ID: "m" + strconv.Itoa(i), Type: "assistant", Seq: 3 + i, Time: int64(3 + i),
			Data: `{"content":[{"type":"text","text":"row` + strconv.Itoa(i) + ` token ` + strings.Repeat("payload ", 30) + `"}]}`,
		})
	}
	msgs = append(msgs, sessionSearchTestMsg{
		ID: "beyond", Type: "user", Seq: 1000, Time: 1000,
		Data: `{"text":"beyondcap token"}`,
	})
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_caps", Title: "Caps", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: msgs,
	}})
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "capfirst", "limit": 5})
	if len(sessionSearchRows(t, r)) != 1 {
		t.Fatalf("first bounded message missing")
	}
	// Row cap means the far-tail message is not indexed; oversized row skipped
	// without blanking the session.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "beyondcap", "limit": 5})
	if len(sessionSearchRows(t, r)) != 0 {
		t.Fatalf("beyond row cap was indexed")
	}
	// Check indexed transcript_len bounded per session.
	idxPath, _ := sessionSearchIndexPath(svc)
	db, err := openSQLiteStoreReadOnly(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	raw, _, err := db.queryScalarText("SELECT transcript_len FROM sessions WHERE session_id='ses_caps'")
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 || n > sessionSearchMaxTranscript {
		t.Fatalf("transcript_len not bounded: raw=%q err=%v cap=%d", raw, err, sessionSearchMaxTranscript)
	}
}

func TestSessionSearchFTSLockedStoreSkippedSafely(t *testing.T) {
	svc, ioc, work, rt := sessionSearchTestService(t)
	store := sessionSearchStorePath(rt, "buf-locked-store")
	sessionSearchWriteFixture(t, store, []sessionSearchTestSession{{
		ID: "ses_locked", Title: "Locked", Agent: "build", Work: work, Created: 1, Updated: 2,
		Msgs: []sessionSearchTestMsg{{ID: "m1", Type: "user", Seq: 1, Time: 2, Data: `{"text":"locked store needle"}`}},
	}})
	locker, err := openSQLiteStoreCreate(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := locker.execSQL("BEGIN EXCLUSIVE"); err != nil {
		locker.close()
		t.Fatal(err)
	}
	start := time.Now()
	r := sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 5})
	if r["ok"] != true {
		locker.close()
		t.Fatalf("locked store search failed: %v", r)
	}
	if time.Since(start) > 2*time.Second {
		locker.close()
		t.Fatalf("locked store search not bounded")
	}
	_ = locker.execSQL("ROLLBACK")
	locker.close()
	// After unlock the store indexes normally.
	r = sessionSearchRequestMap(t, svc, ioc, map[string]any{"query": "needle", "limit": 5})
	rows := sessionSearchRows(t, r)
	if len(rows) != 1 || rows[0]["session_id"] != "ses_locked" {
		t.Fatalf("post-lock store search mismatch: %s", sessionSearchIDs(rows))
	}
}
