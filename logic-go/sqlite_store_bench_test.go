//go:build cgo

package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// buildSessionStoreFixture creates an opencode-style store with distinct
// sessions/messages for session-history scan benchmarks and tests.
func buildSessionStoreFixture(tb testing.TB, sessions, msgsPer int) string {
	tb.Helper()
	dir := tb.TempDir()
	dbPath := filepath.Join(dir, "opencode.db")
	db, err := openSQLiteStoreCreate(dbPath)
	if err != nil {
		tb.Fatalf("create store: %v", err)
	}
	if err := withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := tx.execSQL(`CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`); err != nil {
			return err
		}
		if err := tx.execSQL(`CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, data TEXT)`); err != nil {
			return err
		}
		for s := 0; s < sessions; s++ {
			sid := fmt.Sprintf("ses_%04d", s)
			model := `{"id":"gpt-5","providerID":"openai","variant":"high"}`
			if err := tx.execSQL(`INSERT INTO session_v2 VALUES (?,?,?,?,?,?,?,?)`,
				sid, "Session "+sid, "", "build", model, "/workspace/dir", fmt.Sprint(s+1), fmt.Sprint(s+1)); err != nil {
				return err
			}
			for m := 0; m < msgsPer; m++ {
				seq := m + 1
				typ := "user"
				data := fmt.Sprintf(`{"text":"prompt %d for %s with some payload words"}`, seq, sid)
				if m > 0 && m == msgsPer-1 {
					typ = "assistant"
					data = fmt.Sprintf(`{"content":[{"type":"text","text":"answer %d for %s"}]}`, seq, sid)
				} else if m > 0 {
					typ = "assistant"
					data = fmt.Sprintf(`{"part":%d}`, seq)
				}
				if err := tx.execSQL(`INSERT INTO session_message VALUES (?,?,?,?,?)`,
					fmt.Sprintf("%s-m%d", sid, seq), sid, typ, fmt.Sprint(seq), data); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		db.close()
		tb.Fatalf("fill store: %v", err)
	}
	db.close()
	return dbPath
}

func TestReadOpenCodeStoreSessionsBulkFirstLast(t *testing.T) {
	db := buildSessionStoreFixture(t, 12, 5)
	rows, err := readOpenCodeStoreSessions(db, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 12 {
		t.Fatalf("rows=%d want 12", len(rows))
	}
	for _, r := range rows {
		wantFirst := "prompt 1 for " + r.SessionID + " with some payload words"
		wantLast := "answer 5 for " + r.SessionID
		if r.FirstMessage != wantFirst {
			t.Fatalf("%s first=%q want %q", r.SessionID, r.FirstMessage, wantFirst)
		}
		if r.LastMessage != wantLast {
			t.Fatalf("%s last=%q want %q", r.SessionID, r.LastMessage, wantLast)
		}
	}
}

func TestReadOpenCodeStoreSessionsMalformedMessageFallback(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "opencode.db")
	db, err := openSQLiteStoreCreate(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	err = withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := tx.execSQL(`CREATE TABLE session_v2 (id TEXT, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)`); err != nil {
			return err
		}
		if err := tx.execSQL(`CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, data TEXT)`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO session_v2 VALUES ('ses_good','Good','','build','','/w','1','2')`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO session_v2 VALUES ('ses_bad','Bad','','build','','/w','3','4')`); err != nil {
			return err
		}
		if err := tx.execSQL(`INSERT INTO session_message VALUES ('g1','ses_good','user','1','{"text":"good prompt"}')`); err != nil {
			return err
		}
		return tx.execSQL(`INSERT INTO session_message VALUES ('b1','ses_bad','user','1','{malformed')`)
	})
	db.close()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readOpenCodeStoreSessions(dbPath, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%#v err=%v", rows, err)
	}
	var good, bad *storeSessionInfo
	for i := range rows {
		if rows[i].SessionID == "ses_good" {
			good = &rows[i]
		}
		if rows[i].SessionID == "ses_bad" {
			bad = &rows[i]
		}
	}
	if good == nil || good.FirstMessage != "good prompt" {
		t.Fatalf("valid session preview lost with malformed neighbor: %#v", good)
	}
	if bad == nil || bad.FirstMessage != "" {
		t.Fatalf("malformed session preview should be blank: %#v", bad)
	}
}

func BenchmarkReadOpenCodeStoreSessions(b *testing.B) {
	for _, tc := range []struct {
		name     string
		sessions int
		msgs     int
	}{
		{"sessions_50_msgs_20", 50, 20},
		{"sessions_300_msgs_20", 300, 20},
	} {
		b.Run(tc.name, func(b *testing.B) {
			db := buildSessionStoreFixture(b, tc.sessions, tc.msgs)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rows, err := readOpenCodeStoreSessions(db, MaxCodeSessionList)
				if err != nil || len(rows) != tc.sessions {
					b.Fatalf("read rows=%d err=%v", len(rows), err)
				}
			}
		})
	}
}

func BenchmarkRefreshSessionHistoryStoreFixture(b *testing.B) {
	db := buildSessionStoreFixture(b, 300, 20)
	dir := filepath.Dir(db)
	runtimeDir := filepath.Join(dir, "runtime")
	bufferDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-bench", "data")
	if err := os.MkdirAll(bufferDir, 0o700); err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile(db)
	if err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bufferDir, "opencode.db"), data, 0o600); err != nil {
		b.Fatal(err)
	}
	svc := &contextService{
		runtimeDir: runtimeDir,
		vm:         newViewManager(),
		containers: map[string]*containerBuffer{},
	}
	defer svc.closeSessionCatalogWriter()
	svc.refreshSessionHistory()
	if err := svc.flushSessionCatalog(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		svc.refreshSessionHistory()
	}
	b.StopTimer()
	if n := len(svc.sessionCatalog); n != 300 {
		b.Fatalf("catalog=%d want 300", n)
	}
}

func BenchmarkRefreshSessionHistoryColdWarm(b *testing.B) {
	db := buildSessionStoreFixture(b, 300, 20)
	dir := filepath.Dir(db)
	runtimeDir := filepath.Join(dir, "runtime")
	bufferDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-bench", "data")
	if err := os.MkdirAll(bufferDir, 0o700); err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile(db)
	if err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bufferDir, "opencode.db"), data, 0o600); err != nil {
		b.Fatal(err)
	}
	b.Setenv("HOME", dir)
	b.Setenv("XDG_STATE_HOME", filepath.Join(dir, "xdg-state"))
	b.Setenv("XDG_DATA_HOME", filepath.Join(dir, "xdg-data"))
	b.Setenv("TRICH_OPENCODE_RUNTIME", "")

	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			svc := &contextService{
				runtimeDir: runtimeDir,
				vm:         newViewManager(),
				containers: map[string]*containerBuffer{},
				// Start as a fresh in-memory catalog so every iteration takes
				// the full scan plus catalog-save path.
				sessionCatalog: map[string]*codeSessionCatalogEntry{},
			}
			b.StartTimer()
			svc.refreshSessionHistory()
			if err := svc.flushSessionCatalog(); err != nil {
				b.StopTimer()
				b.Fatal(err)
			}
			b.StopTimer()
			if n := len(svc.sessionCatalog); n != 300 {
				b.Fatalf("catalog=%d want 300", n)
			}
			svc.closeSessionCatalogWriter()
		}
	})

	b.Run("warm", func(b *testing.B) {
		svc := &contextService{
			runtimeDir: runtimeDir,
			vm:         newViewManager(),
			containers: map[string]*containerBuffer{},
		}
		defer svc.closeSessionCatalogWriter()
		// Prime the scan cache and catalog once before timing.
		svc.refreshSessionHistory()
		if err := svc.flushSessionCatalog(); err != nil {
			b.Fatal(err)
		}
		if n := len(svc.sessionCatalog); n != 300 {
			b.Fatalf("catalog=%d want 300", n)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			svc.refreshSessionHistory()
		}
		b.StopTimer()
		if n := len(svc.sessionCatalog); n != 300 {
			b.Fatalf("catalog=%d want 300", n)
		}
	})
}
