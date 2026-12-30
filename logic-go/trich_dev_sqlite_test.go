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
