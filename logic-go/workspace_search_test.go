package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func wsSend(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) {
	t.Helper()
	base := map[string]any{
		"v": 1, "id": "req", "source": "agent", "actor": "ws-test",
	}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
}

func wsResponseByID(t *testing.T, ioc *revealCaptureIO, id any) map[string]any {
	t.Helper()
	ioc.mu.Lock()
	defer ioc.mu.Unlock()
	want := fmt.Sprint(id)
	for i := len(ioc.responses) - 1; i >= 0; i-- {
		var out map[string]any
		if err := json.Unmarshal(ioc.responses[i], &out); err != nil {
			t.Fatalf("invalid response JSON: %v", err)
		}
		if fmt.Sprint(out["id"]) == want {
			return out
		}
	}
	return nil
}

func wsPumpSearch(t *testing.T, svc *contextService, ioc *revealCaptureIO, id any) map[string]any {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		if r := wsResponseByID(t, ioc, id); r != nil {
			return r
		}
		select {
		case ev := <-svc.searchEvents:
			svc.handleSearchEvent(ev)
		case <-deadline:
			t.Fatalf("timed out waiting for workspace-search response %v", id)
		}
	}
}

func wsSearch(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["id"] == nil {
		req["id"] = "ws"
	}
	wsSend(t, svc, ioc, req)
	return wsPumpSearch(t, svc, ioc, req["id"])
}

func wsImmediate(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["id"] == nil {
		req["id"] = "ws-imm"
	}
	before := ioc.responseCount()
	wsSend(t, svc, ioc, req)
	if ioc.responseCount() != before+1 {
		t.Fatalf("expected one immediate response for %v, got %d", req["op"], ioc.responseCount()-before)
	}
	return ioc.lastResponse(t)
}

func wsMatches(t *testing.T, r map[string]any) []map[string]any {
	t.Helper()
	raw, ok := r["matches"].([]any)
	if ok == false {
		t.Fatalf("response matches not an array: %v", r)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if ok == false {
			t.Fatalf("match item not object: %v", item)
		}
		out = append(out, m)
	}
	return out
}

func wsWrite(t *testing.T, work, rel, data string) {
	t.Helper()
	full := filepath.Join(work, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0666); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceSearchLiteralRegexCaseAndOrdering(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsWrite(t, work, "z.txt", "nothing\nneedle here\n")
	wsWrite(t, work, "a.txt", "needle first\nno\nneedle twice needle\n")
	wsWrite(t, work, "sub/b.txt", "Needle upper\nneedle lower\n")
	wsWrite(t, work, "regex.txt", "a.c literal\nabc regex\n")

	svc, ioc := newShellTestService(t, work, "edit")

	// Default role-based state is untouched and no events are published.
	r := wsSearch(t, svc, ioc, map[string]any{"id": "lit", "op": "workspace-search", "query": "needle"})
	if r["ok"] != true || r["status"] != "complete" || r["timed_out"] != false || r["cancelled"] != false {
		t.Fatalf("literal search response = %v", r)
	}
	if r["mode"] != "literal" || r["case_sensitive"] != true || r["match_count"].(float64) != 4 {
		t.Fatalf("literal defaults/count mismatch: %v", r)
	}
	ms := wsMatches(t, r)
	wantPaths := []string{"a.txt", "a.txt", "sub/b.txt", "z.txt"}
	wantLines := []float64{1, 3, 2, 2}
	for i := range ms {
		if ms[i]["path"] != wantPaths[i] || ms[i]["line"] != wantLines[i] {
			t.Fatalf("match %d = %v, want %s:%v", i, ms[i], wantPaths[i], wantLines[i])
		}
	}
	// One result per matching line; column is 1-based first match offset.
	if ms[0]["col"] != float64(1) || ms[0]["text"] != "needle first" ||
		ms[1]["col"] != float64(1) || ms[1]["text"] != "needle twice needle" {
		t.Fatalf("match columns/text mismatch: %v", ms)
	}
	if svc.seq != 0 || ioc.eventCount() != 0 || len(svc.vm.views) != 0 {
		t.Fatalf("search mutated service: seq=%d events=%d views=%d",
			svc.seq, ioc.eventCount(), len(svc.vm.views))
	}

	// Case-sensitive default keeps uppercase "Needle" out.
	r = wsSearch(t, svc, ioc, map[string]any{"id": "cs", "op": "workspace-search", "query": "needle", "path": "sub", "case_sensitive": true})
	if r["ok"] != true || r["match_count"].(float64) != 1 || wsMatches(t, r)[0]["line"] != float64(2) {
		t.Fatalf("case-sensitive subdir search = %v", r)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "ci", "op": "workspace-search", "pattern": "needle", "prefix": "sub", "ignore_case": true})
	if r["ok"] != true || r["match_count"].(float64) != 2 || r["case_sensitive"] != false {
		t.Fatalf("case-insensitive subdir search = %v", r)
	}
	// Alias subdir and case_sensitive:false agree.
	r = wsSearch(t, svc, ioc, map[string]any{"id": "ci2", "op": "workspace-search", "query": "needle", "subdir": "sub/", "case_sensitive": false})
	if r["ok"] != true || r["match_count"].(float64) != 2 {
		t.Fatalf("subdir alias search = %v", r)
	}

	// Literal mode treats regex metacharacters safely; regex mode is opted in.
	r = wsSearch(t, svc, ioc, map[string]any{"id": "reg-literal", "op": "workspace-search", "query": "a.c"})
	if r["ok"] != true || r["match_count"].(float64) != 1 || wsMatches(t, r)[0]["text"] != "a.c literal" {
		t.Fatalf("literal metachar search = %v", r)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "reg-regex", "op": "workspace-search", "query": "a.c", "regex": true})
	if r["ok"] != true || r["mode"] != "regex" || r["match_count"].(float64) != 2 {
		t.Fatalf("regex search = %v", r)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "reg-mode", "op": "workspace-search", "query": "A.C", "mode": "regex", "case_sensitive": false})
	if r["ok"] != true || r["match_count"].(float64) != 2 {
		t.Fatalf("regex mode/case-insensitive search = %v", r)
	}
}

func TestWorkspaceSearchSkipsBinaryHugeSymlinkAndGit(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	outside := t.TempDir()
	wsWrite(t, work, "good.txt", "needle visible\n")
	wsWrite(t, work, "pic.png", "needle in png extension\n")
	wsWrite(t, work, "nul.bin", "needle\x00binary\n")
	wsWrite(t, work, "huge.txt", "needle\n"+strings.Repeat("x", workspaceSearchMaxFileBytes))
	wsWrite(t, work, "sub/inside.txt", "needle sub\n")
	wsWrite(t, work, ".git/config", "needle git\n")
	wsWrite(t, outside, "secret.txt", "needle outside secret\n")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "escape-file.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "good.txt"), filepath.Join(work, "inside-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "sub"), filepath.Join(work, "inside-dir-link")); err != nil {
		t.Fatal(err)
	}

	svc, ioc := newShellTestService(t, work, "edit")
	r := wsSearch(t, svc, ioc, map[string]any{"id": "skip", "op": "workspace-search", "query": "needle"})
	if r["ok"] != true {
		t.Fatalf("skip search failed: %v", r)
	}
	ms := wsMatches(t, r)
	if len(ms) != 2 || ms[0]["path"] != "good.txt" || ms[1]["path"] != "sub/inside.txt" {
		t.Fatalf("skip search matches = %v", ms)
	}
	if r["files_skipped_binary"].(float64) != 2 || r["files_skipped_large"].(float64) != 1 ||
		r["files_skipped_symlink"].(float64) != 4 {
		t.Fatalf("skip counters = binary %v large %v symlink %v full %v",
			r["files_skipped_binary"], r["files_skipped_large"],
			r["files_skipped_symlink"], r)
	}
	if r["files_scanned"].(float64) != 2 {
		t.Fatalf("files_scanned = %v, want 2", r["files_scanned"])
	}

	// Outside-workspace and symlink directory roots are attempted normally.
	for i, tc := range []struct {
		path  string
		path0 string
	}{
		{"escape-dir", "escape-dir/secret.txt"},
		{"inside-dir-link", "inside-dir-link/inside.txt"},
		{"../", "/"},
	} {
		r = wsSearch(t, svc, ioc, map[string]any{
			"id": "okpath" + fmt.Sprint(i), "op": "workspace-search", "query": "needle", "path": tc.path,
		})
		if r["ok"] != true {
			t.Fatalf("outside/symlink path %q response = %v", tc.path, r)
		}
		if tc.path != "../" {
			ms := wsMatches(t, r)
			if len(ms) != 1 || ms[0]["path"] != tc.path0 {
				t.Fatalf("outside/symlink path %q matches = %v", tc.path, ms)
			}
		}
	}
	// Syntactically invalid paths are rejected without starting a job.
	for i, path := range []string{"bad\x00name", "C:bad"} {
		r = wsImmediate(t, svc, ioc, map[string]any{
			"id": "badpath" + fmt.Sprint(i), "op": "workspace-search", "query": "needle", "path": path,
		})
		if r["ok"] != false || r["code"] != "invalid_path" {
			t.Fatalf("bad path %q response = %v", path, r)
		}
	}
	r = wsImmediate(t, svc, ioc, map[string]any{"id": "missing", "op": "workspace-search", "query": "needle", "path": "missing-dir"})
	if r["ok"] != false || r["code"] != "not_found" {
		t.Fatalf("missing path response = %v", r)
	}
	r = wsImmediate(t, svc, ioc, map[string]any{"id": "filepath", "op": "workspace-search", "query": "needle", "path": "good.txt"})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("file path response = %v", r)
	}
}

func TestWorkspaceSearchCapsValidationAndNoQueryLeak(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	var many strings.Builder
	for i := 0; i < workspaceSearchMaxMatchesPerFile+50; i++ {
		many.WriteString("needle line\n")
	}
	wsWrite(t, work, "many.txt", many.String())
	wsWrite(t, work, "other.txt", "needle other\n")

	svc, ioc := newShellTestService(t, work, "edit")
	// Per-file cap hits at 100 matches even with a large result limit.
	r := wsSearch(t, svc, ioc, map[string]any{"id": "perfile", "op": "workspace-search", "query": "needle", "max_results": 500})
	if r["ok"] != true || r["per_file_capped"] != true || r["match_count"].(float64) != workspaceSearchMaxMatchesPerFile+1 {
		t.Fatalf("per-file cap response count=%v capped=%v", r["match_count"], r["per_file_capped"])
	}
	// Total result cap stops deterministically at the requested limit.
	r = wsSearch(t, svc, ioc, map[string]any{"id": "limit", "op": "workspace-search", "query": "needle", "limit": 3})
	if r["ok"] != true || r["truncated"] != true || r["match_count"].(float64) != 3 || r["limit"].(float64) != 3 {
		t.Fatalf("limit cap response = %v", r)
	}
	if len(wsMatches(t, r)) != 3 {
		t.Fatalf("limit matches len mismatch: %v", r["matches"])
	}

	secretPattern := "SECRET_QUERY_TOKEN_["
	for i, req := range []map[string]any{
		{"id": "badregex", "op": "workspace-search", "query": secretPattern, "regex": true},
		{"id": "badtype", "op": "workspace-search", "query": 5},
		{"id": "missingq", "op": "workspace-search"},
		{"id": "empty", "op": "workspace-search", "query": ""},
		{"id": "long", "op": "workspace-search", "query": strings.Repeat("Q", workspaceSearchMaxQueryBytes+1)},
		{"id": "nul", "op": "workspace-search", "query": "a\x00b"},
		{"id": "conflict-mode", "op": "workspace-search", "query": "x", "regex": true, "mode": "literal"},
		{"id": "badmode", "op": "workspace-search", "query": "x", "mode": "glob"},
		{"id": "conflict-case", "op": "workspace-search", "query": "x", "case_sensitive": true, "ignore_case": true},
		{"id": "badlimit", "op": "workspace-search", "query": "x", "max_results": 0},
		{"id": "biglimit", "op": "workspace-search", "query": "x", "max_results": workspaceSearchMaxLimit + 1},
		{"id": "badtmo", "op": "workspace-search", "query": "x", "timeout_ms": workspaceSearchMaxTimeoutMs + 1},
		{"id": "conflict-path", "op": "workspace-search", "query": "x", "path": "sub", "prefix": "other"},
	} {
		r = wsImmediate(t, svc, ioc, req)
		if r["ok"] != false || r["code"] != "invalid_request" {
			t.Fatalf("invalid request %d (%v) response = %v", i, req["id"], r)
		}
		text, _ := json.Marshal(r)
		if strings.Contains(string(text), "SECRET_QUERY_TOKEN_") || strings.Contains(string(text), strings.Repeat("Q", 32)) {
			t.Fatalf("error leaked query content: %s", string(text))
		}
	}
}

func TestWorkspaceSearchAsyncBoundCancelTimeoutAndReadOnly(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for i := 0; i < 600; i++ {
		wsWrite(t, work, fmt.Sprintf("bulk/f%04d.txt", i), strings.Repeat("no match on this line\n", 40))
	}
	wsWrite(t, work, "hit.txt", "needle\n")
	// A near-limit file with many lines guarantees timeout/cancel work even on
	// a fast host and even though the bulk query above hits the result cap
	// after only a few files.
	wsWrite(t, work, "slow/huge.txt", strings.Repeat("no match\n", 100000))

	svc, ioc := newShellTestService(t, work, "edit")

	// Fill the concurrency bound without pumping completion events.
	for i := 0; i < workspaceSearchMaxRunning; i++ {
		wsSend(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("run%d", i), "op": "workspace-search", "query": "no match on this line",
		})
	}
	// The loop is not wedged: a normal read op answers synchronously.
	before := ioc.responseCount()
	wsSend(t, svc, ioc, map[string]any{"id": "view-during", "op": "view"})
	if ioc.responseCount() != before+1 {
		t.Fatalf("view during search did not respond immediately")
	}
	if r := ioc.lastResponse(t); r["ok"] != true || r["id"] != "view-during" {
		t.Fatalf("view during search response = %v", r)
	}
	// One more search is rejected by the concurrency bound.
	r := wsImmediate(t, svc, ioc, map[string]any{"id": "run-over", "op": "workspace-search", "query": "needle"})
	if r["ok"] != false || r["code"] != "event_failed" {
		t.Fatalf("over-bound search response = %v", r)
	}
	deadline := time.After(8 * time.Second)
	for i := 0; i < workspaceSearchMaxRunning; i++ {
		id := fmt.Sprintf("run%d", i)
		for wsResponseByID(t, ioc, id) == nil {
			select {
			case ev := <-svc.searchEvents:
				svc.handleSearchEvent(ev)
			case <-deadline:
				t.Fatalf("timed out draining %s", id)
			}
		}
	}

	// Cancel by original request id stops a large search and still responds.
	wsSend(t, svc, ioc, map[string]any{
		"id": "slow", "op": "workspace-search", "query": "never-present-token", "path": "slow",
	})
	r = wsImmediate(t, svc, ioc, map[string]any{
		"id": "cancel1", "op": "workspace-search-cancel", "request_id": "slow",
	})
	if r["ok"] != true || r["cancelled"] != true || r["cancelled_count"].(float64) != 1 {
		t.Fatalf("cancel response = %v", r)
	}
	r = wsPumpSearch(t, svc, ioc, "slow")
	if r["ok"] != true || r["cancelled"] != true || r["status"] != "cancelled" {
		t.Fatalf("cancelled search response = %v", r)
	}
	// Cancelling an unknown/complete search is not_found.
	r = wsImmediate(t, svc, ioc, map[string]any{"id": "cancel-none", "op": "workspace-search-cancel", "search_id": "workspace-search-9999"})
	if r["ok"] != false || r["code"] != "not_found" {
		t.Fatalf("unknown cancel response = %v", r)
	}

	// Timeout returns bounded partial state with timed_out/status.
	r = wsSearch(t, svc, ioc, map[string]any{
		"id": "timeout", "op": "workspace-search", "query": "never-present-token", "path": "slow", "timeout_ms": 1,
	})
	if r["ok"] != true || r["timed_out"] != true || r["status"] != "timed_out" {
		t.Fatalf("timeout search response = %v", r)
	}

	// Read-only role and cancel are denied with no state/seq change.
	roSvc, roIO := newShellTestService(t, work, "read-only")
	r = wsImmediate(t, roSvc, roIO, map[string]any{"id": "ro", "op": "workspace-search", "query": "needle"})
	if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
		t.Fatalf("read-only search response = %v", r)
	}
	r = wsImmediate(t, roSvc, roIO, map[string]any{"id": "roc", "op": "workspace-search-cancel"})
	if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
		t.Fatalf("read-only cancel response = %v", r)
	}
}

func TestWorkspaceSearchNoRestorePersistence(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsWrite(t, work, "a.txt", "needle secret line\n")
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-ws-restore", "command", 8)
	svc.restorePath = restorePath
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	r := wsImmediate(t, svc, ioc, map[string]any{"id": "save0", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save before search failed: %v", r)
	}
	before, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "search", "op": "workspace-search", "query": "needle"})
	if r["ok"] != true || r["match_count"].(float64) != 1 {
		t.Fatalf("search failed: %v", r)
	}
	r = wsImmediate(t, svc, ioc, map[string]any{"id": "save1", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save after search failed: %v", r)
	}
	after, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, after) == false {
		t.Fatalf("workspace search changed restore file")
	}
	if bytes.Contains(after, []byte("needle")) || bytes.Contains(after, []byte("workspace-search-")) {
		t.Fatalf("restore file contains search query/result/id")
	}
}
