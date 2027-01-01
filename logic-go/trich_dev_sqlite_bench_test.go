//go:build cgo

package logic

import (
	"fmt"
	"path/filepath"
	"testing"
)

func buildTrichDevWatchFixture(tb testing.TB, sessions, partsPer int) string {
	tb.Helper()
	dir := tb.TempDir()
	dbPath := filepath.Join(dir, "opencode.db")
	db, err := openSQLiteStoreCreate(dbPath)
	if err != nil {
		tb.Fatalf("create watch fixture: %v", err)
	}
	if err := withSQLiteTx(db, func(tx *sqliteStore) error {
		if err := tx.execSQL(`CREATE TABLE session_v2 (
			id text PRIMARY KEY, parent_id text, title text, directory text NOT NULL,
			agent text, model text, time_created integer NOT NULL,
			time_updated integer NOT NULL, time_idle integer, time_busy integer,
			idle_outcome text)`); err != nil {
			return err
		}
		if err := tx.execSQL(`CREATE TABLE session_part (
			message_id text NOT NULL, session_id text NOT NULL, ordinal integer NOT NULL,
			type text NOT NULL, time_created integer NOT NULL,
			time_updated integer NOT NULL, data text NOT NULL,
			PRIMARY KEY (message_id, ordinal))`); err != nil {
			return err
		}
		for s := 0; s < sessions; s++ {
			sid := fmt.Sprintf("ses_watch_%04d", s)
			updated := int64(1000000 - s)
			if err := tx.execSQL(`INSERT INTO session_v2 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
				sid, "", "Session "+sid, "/workspace/dir", "general",
				`{"id":"test/model","variant":"high"}`, fmt.Sprint(updated-100), fmt.Sprint(updated),
				"", fmt.Sprint(updated), ""); err != nil {
				return err
			}
			for p := 0; p < partsPer; p++ {
				typ := "text"
				switch {
				case p%4 == 0:
					typ = "reasoning"
				case p%4 == 1:
					typ = "tool"
				}
				data := fmt.Sprintf(`{"text":"thought %d for %s"}`, p, sid)
				if typ == "tool" {
					data = `{"name":"shell","state":{"status":"completed","input":{"command":"echo ok"}}}`
				}
				if err := tx.execSQL(`INSERT INTO session_part VALUES (?,?,?,?,?,?,?)`,
					fmt.Sprintf("%s-p%d", sid, p), sid, "0", typ,
					fmt.Sprint(updated-int64(partsPer-p)), fmt.Sprint(updated), data); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		db.close()
		tb.Fatalf("fill watch fixture: %v", err)
	}
	db.close()
	return dbPath
}

func BenchmarkTrichDevQueryWatch(b *testing.B) {
	for _, tc := range []struct {
		name     string
		sessions int
		parts    int
	}{
		{"sessions_20_parts_20", 20, 20},
		{"sessions_100_parts_20", 100, 20},
	} {
		b.Run(tc.name, func(b *testing.B) {
			db := buildTrichDevWatchFixture(b, tc.sessions, tc.parts)
			q := trichDevWatchQuery{
				DBPath: db,
				All:    true,
				Limit:  tc.sessions,
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rows, err := trichDevQueryWatch(q)
				if err != nil || len(rows) != tc.sessions {
					b.Fatalf("rows=%d err=%v", len(rows), err)
				}
				if rows[0].Counts["reasoning"] == 0 || rows[0].Tool == nil {
					b.Fatalf("fixture mismatch: %+v", rows[0])
				}
			}
		})
	}
}
