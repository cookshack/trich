//go:build cgo

package logic

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTrichDevWatchSQLiteParity(t *testing.T) {
	root := t.TempDir()
	writeTrichDevTestFile(t, root, "LEDGER.md", `Statuses: `+"`proposed`, `ready`, `active`, `blocked`, `done`, `cut`"+`

## Milestones

| Milestone | Goal | Gate |
| --- | --- | --- |
| M0 Test | goal | gate |

## Tasks

| ID | Status | Owner | Task | Gate / evidence |
| --- | --- | --- | --- | --- |
| M0-T2 | active | alice | active task | gate |
| M0-T4 | done | bob | stale task | gate |
`, 0o644)
	db := filepath.Join(root, "opencode.db")
	now := time.Now().UnixMilli()
	secret := "trich-dev-secret-sentinel-test-only"
	metadata := fmt.Sprintf(`{"token":"%s","api_key":"%s"}`, secret, secret)
	think := "active recent thought " + strings.Repeat("x", 60)
	stmts := []string{
		`CREATE TABLE session_v2 (
			id text PRIMARY KEY, parent_id text, title text, directory text NOT NULL,
			agent text, model text, time_created integer NOT NULL,
			time_updated integer NOT NULL, time_idle integer, time_busy integer,
			idle_outcome text, metadata text, tokens_input integer, tokens_output integer)`,
		`CREATE TABLE session_part (
			message_id text NOT NULL, session_id text NOT NULL, ordinal integer NOT NULL,
			type text NOT NULL, time_created integer NOT NULL,
			time_updated integer NOT NULL, data text NOT NULL,
			PRIMARY KEY (message_id, ordinal))`,
		fmt.Sprintf(`INSERT INTO session_v2 VALUES
			('ses_active', 'ses_parent', 'M0-T2 active recent', '%s', 'general',
			 '{"id":"test/model","variant":"high"}', %d, %d, NULL, %d, NULL,
			 '%s', 987654321, 123456789)`,
			root, now-60000, now-5000, now-5000, metadata),
		fmt.Sprintf(`INSERT INTO session_part VALUES
			('m1', 'ses_active', 0, 'reasoning', %d, %d, '%s')`,
			now-6000, now-6000, `{"text":"`+think+`"}`),
		fmt.Sprintf(`INSERT INTO session_part VALUES
			('m2', 'ses_active', 0, 'tool', %d, %d, '%s')`,
			now-5000, now-5000, `{"name":"shell","state":{"status":"completed","input":{"command":"echo safe"}}}`),
		fmt.Sprintf(`INSERT INTO session_v2 VALUES
			('ses_stale', NULL, 'M0-T4 stale completed', '%s', 'general', NULL,
			 %d, %d, NULL, %d, NULL, '{}', 1, 2)`,
			root, now-7200000, now-3600000, now-3600000),
		fmt.Sprintf(`INSERT INTO session_part VALUES
			('m3', 'ses_stale', 0, 'tool', %d, %d, '%s')`,
			now-3600000, now-3600000, `{"name":"shell","state":{"status":"running","input":{"command":"sleep 999"}}}`),
		fmt.Sprintf(`INSERT INTO session_v2 VALUES
			('ses_done', NULL, 'M0-T5 idle done', '%s', 'general', 'null',
			 %d, %d, %d, %d, 'succeeded', '{}', 1, 2)`,
			root, now-600000, now-120000, now-120000, now-500000),
		fmt.Sprintf(`INSERT INTO session_part VALUES
			('m4', 'ses_done', 0, 'tool', %d, %d, '%s')`,
			now-120000, now-120000, `{"name":"shell","state":{"status":"completed","input":{"command":"echo done"}}}`),
	}
	createTestStore(t, db, stmts...)
	before, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	beforeSum := sha256.Sum256(before)
	beforeStat, err := os.Stat(db)
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		full := append([]string{"watch"}, args...)
		return runTrichDevMain(full, "TRICH_DEV_DEFAULT_ROOT="+root)
	}
	code, out, errOut := run("--json", "--db", db, "--any-dir", "--all", "--chars", "30")
	if code != 0 || errOut != "" {
		t.Fatalf("watch --all code=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, secret) {
		t.Fatalf("secret sentinel leaked into watch JSON")
	}
	var res trichDevWatchResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("invalid watch json: %v", err)
	}
	if res.Schema != "trich-dev-watch/v1" || res.DB != db || res.Filters.Limit != 10 ||
		res.Filters.Chars != 30 || res.Filters.StaleAfter != 600 || res.Filters.HideStale {
		t.Fatalf("watch envelope mismatch: %+v", res)
	}
	if len(res.Sessions) != 3 || res.ActiveCount != 1 || res.StaleCount != 1 {
		t.Fatalf("sessions=%d active=%d stale=%d", len(res.Sessions), res.ActiveCount, res.StaleCount)
	}
	byID := map[string]trichDevWatchSession{}
	for _, s := range res.Sessions {
		byID[s.ID] = s
	}
	active := byID["ses_active"]
	if active.Status != "running" || active.Stale || active.TaskID == nil || *active.TaskID != "M0-T2" ||
		active.Task == nil || active.Task.Status != "active" || active.Task.Owner != "alice" ||
		active.Parts.Reasoning != 1 || active.Parts.Tool != 1 ||
		active.LastThought == nil || utf8.RuneCountInString(active.LastThought.Text) > 30 || !strings.HasSuffix(active.LastThought.Text, "…") ||
		active.LastTool == nil || active.LastTool.Name != "shell" || active.LastTool.Status != "completed" ||
		active.LastTool.Input != "echo safe" || active.ParentID == nil || *active.ParentID != "ses_parent" ||
		active.Model == nil || active.Model.ID != "test/model" || active.Model.Variant != "high" {
		t.Fatalf("active session mismatch (taskID=%v ledgerErrors=%v): %+v", active.TaskID, res.LedgerErrors, active)
	}
	stale := byID["ses_stale"]
	if stale.Status != "stale" || !stale.Stale || stale.Task == nil || stale.Task.Status != "done" ||
		stale.LastTool == nil || stale.LastTool.Name != "shell" || stale.LastTool.Status != "running" {
		t.Fatalf("stale session mismatch: %+v", stale)
	}
	done := byID["ses_done"]
	if done.Status != "succeeded" || done.Stale || done.LastTool == nil || done.LastTool.Input != "echo done" {
		t.Fatalf("idle session mismatch: %+v", done)
	}

	code, out, errOut = run("--json", "--db", db, "--any-dir")
	if code != 0 || errOut != "" {
		t.Fatalf("watch active code=%d stderr=%q", code, errOut)
	}
	var activeOnly trichDevWatchResult
	if err := json.Unmarshal([]byte(out), &activeOnly); err != nil {
		t.Fatal(err)
	}
	if len(activeOnly.Sessions) != 2 || activeOnly.Filters.All || activeOnly.ActiveCount != 1 || activeOnly.StaleCount != 1 {
		t.Fatalf("default watch mismatch: %+v", activeOnly)
	}
	for _, s := range activeOnly.Sessions {
		if s.ID == "ses_done" {
			t.Fatalf("idle session included without --all")
		}
	}

	code, out, _ = run("--json", "--db", db, "--any-dir", "--all", "--stale-after", "0")
	if code != 0 {
		t.Fatalf("watch stale-after 0 code=%d", code)
	}
	var staleOff trichDevWatchResult
	if err := json.Unmarshal([]byte(out), &staleOff); err != nil {
		t.Fatal(err)
	}
	if staleOff.Filters.StaleAfter != 0 || staleOff.ActiveCount != 2 || staleOff.StaleCount != 0 {
		t.Fatalf("stale-after 0 mismatch: %+v", staleOff)
	}
	for _, s := range staleOff.Sessions {
		if s.Stale || s.Status == "stale" {
			t.Fatalf("stale-off left stale session: %+v", s)
		}
	}

	code, out, _ = run("--json", "--db", db, "--any-dir", "--all", "--hide-stale")
	if code != 0 {
		t.Fatalf("watch hide-stale code=%d", code)
	}
	var hide trichDevWatchResult
	if err := json.Unmarshal([]byte(out), &hide); err != nil {
		t.Fatal(err)
	}
	if len(hide.Sessions) != 2 || hide.StaleCount != 0 || hide.ActiveCount != 1 || !hide.Filters.HideStale {
		t.Fatalf("hide-stale mismatch: %+v", hide)
	}
	for _, s := range hide.Sessions {
		if s.ID == "ses_stale" {
			t.Fatalf("hide-stale retained stale session")
		}
	}

	code, out, _ = run("--json", "--db", db, "--session", "ses_stale")
	if code != 0 {
		t.Fatalf("watch session code=%d", code)
	}
	var one trichDevWatchResult
	if err := json.Unmarshal([]byte(out), &one); err != nil {
		t.Fatal(err)
	}
	if one.Filters.Dir != nil || len(one.Sessions) != 1 || one.Sessions[0].Status != "stale" {
		t.Fatalf("session filter mismatch: %+v", one)
	}

	code, out, _ = run("--json", "--db", db, "--dir", root, "--all")
	if code != 0 {
		t.Fatalf("watch dir code=%d", code)
	}
	var dirRes trichDevWatchResult
	if err := json.Unmarshal([]byte(out), &dirRes); err != nil {
		t.Fatal(err)
	}
	if dirRes.Filters.Dir == nil || *dirRes.Filters.Dir != root || len(dirRes.Sessions) != 3 {
		t.Fatalf("dir filter mismatch: %+v", dirRes)
	}

	code, human, errOut := run("--db", db, "--any-dir", "--all", "--chars", "30")
	if code != 0 || errOut != "" {
		t.Fatalf("watch human code=%d err=%q", code, errOut)
	}
	if strings.Contains(human, secret) {
		t.Fatalf("secret sentinel leaked into human output")
	}
	for _, want := range []string{
		"Trich — agents",
		"DB: " + db,
		"Showing active and idle/recent sessions.",
		"Active: 1  Stale: 1  Shown: 3",
		"[running] M0-T2 active recent",
		"  task: M0-T2 (active, owner alice): active task",
		"  model: test/model (high)",
		"  last tool: shell (completed): echo safe",
		"[stale] M0-T4 stale completed",
		"[succeeded] M0-T5 idle done",
	} {
		if !strings.Contains(human, want) {
			t.Fatalf("watch human missing %q:\n%s", want, human)
		}
	}

	// Read-only DB: no content/mtime/sidecar mutation.
	after, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	afterStat, err := os.Stat(db)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) != beforeSum || !afterStat.ModTime().Equal(beforeStat.ModTime()) {
		t.Fatalf("watch mutated the SQLite DB")
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(db + suffix); err == nil {
			t.Fatalf("watch created sidecar %s%s", db, suffix)
		}
	}
}

func TestTrichDevWatchPreflightsSessionPartTable(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "opencode.db")
	createTestStore(t, db,
		`CREATE TABLE session_v2 (id text PRIMARY KEY, parent_id text, title text,
		 directory text NOT NULL, agent text, model text,
		 time_created integer NOT NULL, time_updated integer NOT NULL,
		 time_idle integer, time_busy integer, idle_outcome text)`)
	code, out, errOut := runTrichDevMain([]string{"watch", "--db", db, "--any-dir", "--root", root})
	if code != 2 || out != "" || !strings.Contains(errOut, "trich-dev: watch: no such table: session_part") {
		t.Fatalf("missing session_part code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestTrichDevQueryWatchBatchedParityDetails(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "opencode.db")
	stmts := []string{
		`CREATE TABLE session_v2 (
			id text PRIMARY KEY, parent_id text, title text, directory text NOT NULL,
			agent text, model text, time_created integer NOT NULL,
			time_updated integer NOT NULL, time_idle integer, time_busy integer,
			idle_outcome text)`,
		`CREATE TABLE session_part (
			message_id text NOT NULL, session_id text NOT NULL, ordinal integer NOT NULL,
			type text, time_created integer NOT NULL,
			time_updated integer NOT NULL, data text NOT NULL,
			PRIMARY KEY (message_id, ordinal))`,
		`INSERT INTO session_v2 VALUES ('ses_many', NULL, 'Many', '/w', 'general', NULL, 1, 10, NULL, 20, NULL)`,
		`INSERT INTO session_v2 VALUES ('ses_idle', NULL, 'Idle', '/w', 'general', NULL, 2, 9, 10, 5, 'done')`,
		`INSERT INTO session_v2 VALUES ('ses_none', 'ses_many', 'None', '/w', 'general', NULL, 3, 5, 5, 1, NULL)`,
	}
	for i := 0; i < 10; i++ {
		stmts = append(stmts, fmt.Sprintf(
			`INSERT INTO session_part VALUES ('r%d', 'ses_many', 0, 'reasoning', %d, %d, '{"text":"r%d"}')`,
			i, 100+i, 200+i, i))
	}
	// Same time_created tie: rowid desc must put the later row first, and only
	// the top 8 reasoning parts are returned.
	stmts = append(stmts,
		`INSERT INTO session_part VALUES ('r10', 'ses_many', 0, 'reasoning', 109, 309, '{"text":"r10"}')`,
		`INSERT INTO session_part VALUES ('tnull', 'ses_many', 0, NULL, 50, 150, '{"text":"untyped"}')`,
		`INSERT INTO session_part VALUES ('t1', 'ses_many', 0, 'tool', 200, 300, '{"name":"old"}')`,
		`INSERT INTO session_part VALUES ('t2', 'ses_many', 0, 'tool', 200, 300, '{"name":"new"}')`,
		`INSERT INTO session_part VALUES ('idle-r', 'ses_idle', 0, 'reasoning', 90, 95, '{"text":"idle"}')`,
	)
	createTestStore(t, db, stmts...)
	rows, err := trichDevQueryWatch(trichDevWatchQuery{DBPath: db, All: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows=%d want 3", len(rows))
	}
	byID := map[string]trichDevSQLRaw{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	many := byID["ses_many"]
	if many.Counts["reasoning"] != 11 || many.Counts["tool"] != 2 || many.Counts["null"] != 1 {
		t.Fatalf("counts mismatch: %#v", many.Counts)
	}
	if len(many.Reasons) != 8 {
		t.Fatalf("reasons=%d want 8", len(many.Reasons))
	}
	wantOrder := []string{"r10", "r9", "r8", "r7", "r6", "r5", "r4", "r3"}
	for i, want := range wantOrder {
		if many.Reasons[i].Data != `{"text":"`+want+`"}` {
			t.Fatalf("reason %d=%q want %q", i, many.Reasons[i].Data, want)
		}
	}
	if many.Tool == nil || many.Tool.Data != `{"name":"new"}` || many.Tool.At != 200 {
		t.Fatalf("tool mismatch: %#v", many.Tool)
	}
	if many.MaxPartCreated == nil || *many.MaxPartCreated != 200 ||
		many.MaxPartUpdated == nil || *many.MaxPartUpdated != 309 {
		t.Fatalf("part time mismatch: created=%v updated=%v", many.MaxPartCreated, many.MaxPartUpdated)
	}
	none := byID["ses_none"]
	if len(none.Counts) != 0 || len(none.Reasons) != 0 || none.Tool != nil ||
		none.MaxPartCreated != nil || none.MaxPartUpdated != nil {
		t.Fatalf("no-part session mismatch: %+v", none)
	}

	// Session filter bypasses the non-All stale filter like the original SQL.
	single, err := trichDevQueryWatch(trichDevWatchQuery{DBPath: db, FilterSession: true, Session: "ses_idle", Limit: 10})
	if err != nil || len(single) != 1 || single[0].ID != "ses_idle" ||
		single[0].Counts["reasoning"] != 1 || len(single[0].Reasons) != 1 {
		t.Fatalf("session filter mismatch: err=%v rows=%#v", err, single)
	}
	// Without --all only busy sessions (time_busy > time_idle or time_idle NULL) remain.
	activeOnly, err := trichDevQueryWatch(trichDevWatchQuery{DBPath: db, Limit: 10})
	if err != nil || len(activeOnly) != 1 || activeOnly[0].ID != "ses_many" {
		t.Fatalf("active filter mismatch: err=%v rows=%#v", err, activeOnly)
	}
}

func TestTrichDevQueryWatchBatchedChunks(t *testing.T) {
	sessions := trichDevWatchBatchChunk + 5
	db := buildTrichDevWatchFixture(t, sessions, 2)
	rows, err := trichDevQueryWatch(trichDevWatchQuery{DBPath: db, All: true, Limit: sessions})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != sessions {
		t.Fatalf("rows=%d want %d", len(rows), sessions)
	}
	for _, r := range rows {
		if r.Counts["reasoning"] != 1 || r.Counts["tool"] != 1 ||
			len(r.Reasons) != 1 || r.Tool == nil ||
			r.MaxPartCreated == nil || r.MaxPartUpdated == nil {
			t.Fatalf("chunked session mismatch: %+v", r)
		}
	}
}

func TestTrichDevWatchSingleSessionNoSidecarsAfterRead(t *testing.T) {
	// Existing helper preserves absolute DB paths and read-only opening; this
	// also exercises a symlink rejection from the shared store helper.
	dir := t.TempDir()
	db := filepath.Join(dir, "real.db")
	createTestStore(t, db,
		`CREATE TABLE session_v2 (id text PRIMARY KEY, parent_id text, title text,
		 directory text NOT NULL, agent text, model text,
		 time_created integer NOT NULL, time_updated integer NOT NULL,
		 time_idle integer, time_busy integer, idle_outcome text)`,
		`CREATE TABLE session_part (message_id text NOT NULL, session_id text NOT NULL,
		 ordinal integer NOT NULL, type text NOT NULL, time_created integer NOT NULL,
		 time_updated integer NOT NULL, data text NOT NULL, PRIMARY KEY (message_id, ordinal))`)
	link := filepath.Join(dir, "link.db")
	if err := os.Symlink(db, link); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runTrichDevMain([]string{"watch", "--db", link, "--any-dir", "--json", "--root", dir})
	if code != 2 || !strings.Contains(errOut, "trich-dev: watch: ") {
		t.Fatalf("symlink db code=%d err=%q", code, errOut)
	}
}
