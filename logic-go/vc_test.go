package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func vcGitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=VC Test", "GIT_AUTHOR_EMAIL=vc@example.test",
		"GIT_COMMITTER_NAME=VC Test", "GIT_COMMITTER_EMAIL=vc@example.test",
		"LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func vcWrite(t *testing.T, dir, rel, data string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0666); err != nil {
		t.Fatal(err)
	}
}

func vcRepoFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	vcGitRun(t, dir, "init", "-q", "-b", "main")
	vcGitRun(t, dir, "config", "user.name", "VC Test")
	vcGitRun(t, dir, "config", "user.email", "vc@example.test")
	vcWrite(t, dir, "a.txt", "one\ntwo\nthree\nfour\nfive\n")
	vcWrite(t, dir, "b.txt", "alpha\nbeta\n")
	vcWrite(t, dir, "sub/c.txt", "nested one\nnested two\n")
	vcWrite(t, dir, "bin.dat", "abc\x00def")
	vcGitRun(t, dir, "add", "a.txt", "b.txt", "sub/c.txt", "bin.dat")
	vcGitRun(t, dir, "commit", "-q", "-m", "initial commit")
	return dir
}

func vcSend(t *testing.T, svc *contextService, req map[string]any) {
	t.Helper()
	base := map[string]any{"v": 1, "id": "vc-req", "source": "agent", "actor": "vc-test"}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
}

func vcResponseByID(t *testing.T, ioc *revealCaptureIO, id any) map[string]any {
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

func vcPump(t *testing.T, svc *contextService, ioc *revealCaptureIO, id any) map[string]any {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		if r := vcResponseByID(t, ioc, id); r != nil {
			return r
		}
		select {
		case ev := <-svc.vcEvents:
			svc.handleVCEvent(ev)
		case <-deadline:
			t.Fatalf("timed out waiting for vc response %v", id)
		}
	}
}

func vcRead(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["id"] == nil {
		req["id"] = "vc"
	}
	vcSend(t, svc, req)
	return vcPump(t, svc, ioc, req["id"])
}

func vcImmediate(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["id"] == nil {
		req["id"] = "vc-imm"
	}
	before := ioc.responseCount()
	vcSend(t, svc, req)
	if ioc.responseCount() != before+1 {
		t.Fatalf("expected one immediate response for %v, got %d", req["op"], ioc.responseCount()-before)
	}
	return ioc.lastResponse(t)
}

func vcMapList(t *testing.T, r map[string]any, key string) []map[string]any {
	t.Helper()
	raw, ok := r[key].([]any)
	if ok == false {
		t.Fatalf("response %s not an array: %v", key, r)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if ok == false {
			t.Fatalf("response %s item not an object: %v", key, item)
		}
		out = append(out, m)
	}
	return out
}

func vcLines(t *testing.T, r map[string]any) []string {
	t.Helper()
	raw, ok := r["lines"].([]any)
	if !ok {
		t.Fatalf("lines not array: %v", r)
	}
	out := make([]string, 0, len(raw))
	for _, it := range raw {
		s, ok := it.(string)
		if !ok {
			t.Fatalf("line not string: %v", it)
		}
		out = append(out, s)
	}
	return out
}

func TestVCInfoStatusLogDiffFixture(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := vcRepoFixture(t)
	vcGitRun(t, work, "remote", "add", "origin", "https://user:SUPERSECRET@example.com/repo.git")
	svc, ioc := newShellTestService(t, work, "edit")
	svc.authToken = "AUTH_VC_SECRET_TOKEN"
	svc.handleLine(`{"v":1,"id":"hello2","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	if caps, ok := ioc.lastResponse(t)["capabilities"].([]any); ok {
		found := false
		for _, c := range caps {
			if c == "vc" {
				found = true
			}
		}
		if !found {
			t.Fatalf("hello capabilities missing vc: %v", caps)
		}
	}
	before := svc.seq
	eventsBefore := ioc.eventCount()

	info := vcRead(t, svc, ioc, map[string]any{"id": "info1", "op": "vc", "action": "info", "path": "a.txt"})
	if info["ok"] != true || info["repository"] != true || info["branch"] != "main" ||
		info["head"] == "" || info["deleted"] != nil && false || info["dirty"] != false ||
		info["remote"] != "origin" || info["no_head"] != false {
		t.Fatalf("info mismatch: %v", info)
	}
	raw, _ := json.Marshal(info)
	for _, bad := range []string{"SUPERSECRET", "https://", "user:", "repo.git", "AUTH_VC_SECRET_TOKEN"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("info leaked %q: %s", bad, raw)
		}
	}

	vcWrite(t, work, "a.txt", "one\nTWO CHANGED\nthree\nfour\nfive\n")
	vcWrite(t, work, "b.txt", "alpha\nbeta changed\n")
	vcGitRun(t, work, "add", "b.txt")
	vcWrite(t, work, "new.txt", "brand new\nline two\n")
	status := vcRead(t, svc, ioc, map[string]any{"id": "st1", "op": "vc", "action": "status"})
	if status["ok"] != true || status["action"] != "status" || status["branch"] != "main" ||
		status["dirty"] != true || status["untracked_count"].(float64) != 1 ||
		status["staged_count"].(float64) < 1 || status["unstaged_count"].(float64) < 1 ||
		status["file_count"].(float64) != 3 {
		t.Fatalf("status summary mismatch: %v", status)
	}
	files := vcMapList(t, status, "files")
	states := map[string]string{}
	for _, f := range files {
		states[fmt.Sprint(f["path"])] = fmt.Sprint(f["state"])
	}
	if states["a.txt"] != "unstaged" || states["b.txt"] != "staged" ||
		states["new.txt"] != "untracked" {
		t.Fatalf("status file states mismatch: %v", states)
	}

	diff := vcRead(t, svc, ioc, map[string]any{
		"id": "diff-head", "op": "vc", "action": "diff", "path": "a.txt", "mode": "head",
	})
	if diff["ok"] != true || diff["action"] != "diff" || diff["path"] != "a.txt" ||
		diff["mode"] != "head" || diff["binary"] != false || diff["large"] != false ||
		diff["empty"] != false || diff["hunk_count"].(float64) < 1 {
		t.Fatalf("diff head mismatch: %v", diff)
	}
	lines := vcLines(t, diff)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "+TWO CHANGED") || !strings.Contains(joined, "-two") {
		t.Fatalf("diff head lines mismatch: %q", joined)
	}
	hunks := vcMapList(t, diff, "hunks")
	h0 := hunks[0]
	if h0["old_start"].(float64) < 1 || h0["new_start"].(float64) < 1 ||
		h0["open_line"].(float64) < 1 || h0["action"] != "open-file" ||
		h0["header"] == "" {
		t.Fatalf("hunk mismatch: %v", h0)
	}

	unstaged := vcRead(t, svc, ioc, map[string]any{
		"id": "diff-unstaged", "op": "vc", "action": "diff", "path": "b.txt", "mode": "unstaged",
	})
	if unstaged["ok"] != true || unstaged["empty"] != true {
		t.Fatalf("staged b.txt should have empty unstaged diff: %v", unstaged)
	}
	staged := vcRead(t, svc, ioc, map[string]any{
		"id": "diff-staged", "op": "vc", "action": "diff", "path": "b.txt", "mode": "staged",
	})
	if staged["ok"] != true || staged["empty"] != false ||
		!strings.Contains(strings.Join(vcLines(t, staged), "\n"), "+beta changed") {
		t.Fatalf("staged diff mismatch: %v", staged)
	}
	untracked := vcRead(t, svc, ioc, map[string]any{
		"id": "diff-untracked", "op": "vc", "action": "diff", "path": "new.txt", "mode": "head",
	})
	if untracked["ok"] != true || untracked["empty"] != false ||
		!strings.Contains(strings.Join(vcLines(t, untracked), "\n"), "+brand new") {
		t.Fatalf("untracked diff mismatch: %v", untracked)
	}

	log := vcRead(t, svc, ioc, map[string]any{"id": "log1", "op": "vc", "action": "log", "limit": 5})
	if log["ok"] != true || log["action"] != "log" || log["commit_count"].(float64) != 1 ||
		log["limit"].(float64) != 5 {
		t.Fatalf("log mismatch: %v", log)
	}
	commits := vcMapList(t, log, "commits")
	if len(commits) != 1 || commits[0]["subject"] != "initial commit" ||
		commits[0]["hash"] == "" || commits[0]["author"] != "VC Test" {
		t.Fatalf("commit mismatch: %v", commits)
	}

	// Nested directory path discovery and absolute attempt per todo 075.
	nested := vcRead(t, svc, ioc, map[string]any{"id": "nested", "op": "vc", "action": "status", "path": "sub/c.txt"})
	if nested["ok"] != true || nested["branch"] != "main" {
		t.Fatalf("nested status mismatch: %v", nested)
	}
	abs := filepath.Join(work, "a.txt")
	absDiff := vcRead(t, svc, ioc, map[string]any{"id": "abs", "op": "vc", "action": "diff", "path": abs})
	if absDiff["ok"] != true || absDiff["path"] != abs {
		t.Fatalf("absolute path diff mismatch: %v", absDiff)
	}

	// Binary and large-file safe handling.
	vcWrite(t, work, "bin.dat", "abc\x00xyz")
	binDiff := vcRead(t, svc, ioc, map[string]any{"id": "bin", "op": "vc", "action": "diff", "path": "bin.dat"})
	if binDiff["ok"] != true || binDiff["binary"] != true || binDiff["status"] != "binary" ||
		len(vcLines(t, binDiff)) != 0 {
		t.Fatalf("binary diff mismatch: %v", binDiff)
	}
	big := strings.Repeat("0123456789abcdef\n", 131100)
	vcWrite(t, work, "big.txt", big)
	vcGitRun(t, work, "add", "big.txt")
	vcGitRun(t, work, "commit", "-q", "-m", "big add")
	vcWrite(t, work, "big.txt", big+"changed\n")
	largeDiff := vcRead(t, svc, ioc, map[string]any{"id": "large", "op": "vc", "action": "diff", "path": "big.txt"})
	if largeDiff["ok"] != true || largeDiff["large"] != true || largeDiff["truncated"] != true ||
		largeDiff["status"] != "large" || len(vcLines(t, largeDiff)) != 0 {
		t.Fatalf("large diff mismatch: %v", largeDiff)
	}
	if svc.seq != before || ioc.eventCount() != eventsBefore ||
		len(svc.vm.views) != 0 || len(svc.vcJobs) != 0 {
		t.Fatalf("vc reads mutated state: seq=%d events=%d views=%d jobs=%d",
			svc.seq, ioc.eventCount()-eventsBefore, len(svc.vm.views), len(svc.vcJobs))
	}
}

func TestVCEmptyRepoNonGitAndPathAttempts(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")

	nonGit := vcRead(t, svc, ioc, map[string]any{"id": "nongit", "op": "vc", "action": "info"})
	if nonGit["ok"] != false || nonGit["code"] != "not_repository" || nonGit["no_mutation"] != true {
		t.Fatalf("non-git mismatch: %v", nonGit)
	}
	if raw, _ := json.Marshal(nonGit); strings.Contains(string(raw), work) || strings.Contains(string(raw), "/tmp") {
		t.Fatalf("non-git error leaked path: %s", raw)
	}

	// Empty repo (no HEAD), untracked file, log/status/info/diff.
	empty := filepath.Join(work, "empty")
	if err := os.MkdirAll(empty, 0755); err != nil {
		t.Fatal(err)
	}
	vcGitRun(t, empty, "init", "-q", "-b", "main")
	vcWrite(t, empty, "first.txt", "first line\nsecond line\n")
	info := vcRead(t, svc, ioc, map[string]any{"id": "einfo", "op": "vc", "action": "info", "path": "empty/first.txt"})
	if info["ok"] != true || info["repository"] != true || info["no_head"] != true ||
		info["head"] != "" || info["branch"] != "main" || info["dirty"] != true {
		t.Fatalf("empty info mismatch: %v", info)
	}
	log := vcRead(t, svc, ioc, map[string]any{"id": "elog", "op": "vc", "action": "log", "path": "empty/first.txt"})
	if log["ok"] != true || log["status"] != "no_head" || log["no_head"] != true ||
		log["commit_count"].(float64) != 0 {
		t.Fatalf("empty log mismatch: %v", log)
	}
	diff := vcRead(t, svc, ioc, map[string]any{"id": "ediff", "op": "vc", "action": "diff", "path": "empty/first.txt"})
	if diff["ok"] != true || diff["empty"] != false ||
		!strings.Contains(strings.Join(vcLines(t, diff), "\n"), "+first line") {
		t.Fatalf("empty repo untracked diff mismatch: %v", diff)
	}

	// Absolute / ../ / symlink path attempts follow OS/git truth (075).
	other := vcRepoFixture(t)
	vcWrite(t, other, "a.txt", "one\noutside changed\nthree\nfour\nfive\n")
	abs := filepath.Join(other, "a.txt")
	absDiff := vcRead(t, svc, ioc, map[string]any{"id": "adiff", "op": "vc", "action": "diff", "path": abs})
	if absDiff["ok"] != true || !strings.Contains(strings.Join(vcLines(t, absDiff), "\n"), "+outside changed") {
		t.Fatalf("absolute repo diff mismatch: %v", absDiff)
	}
	relToOther, err := filepath.Rel(work, other)
	if err != nil {
		t.Fatal(err)
	}
	relDiff := vcRead(t, svc, ioc, map[string]any{
		"id": "rdiff", "op": "vc", "action": "diff",
		"path": filepath.ToSlash(filepath.Join(relToOther, "a.txt")),
	})
	if relDiff["ok"] != true || !strings.Contains(strings.Join(vcLines(t, relDiff), "\n"), "+outside changed") {
		t.Fatalf("../ repo diff mismatch: %v", relDiff)
	}
	link := filepath.Join(work, "linkdir")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	linkDiff := vcRead(t, svc, ioc, map[string]any{
		"id": "ldiff", "op": "vc", "action": "diff", "path": "linkdir/a.txt",
	})
	if linkDiff["ok"] != true || !strings.Contains(strings.Join(vcLines(t, linkDiff), "\n"), "+outside changed") {
		t.Fatalf("symlink path diff mismatch: %v", linkDiff)
	}
	outsideNonGit := filepath.Join(t.TempDir(), "x.txt")
	vcWrite(t, filepath.Dir(outsideNonGit), "x.txt", "x\n")
	ng := vcRead(t, svc, ioc, map[string]any{"id": "ngabs", "op": "vc", "action": "info", "path": outsideNonGit})
	if ng["ok"] != false || ng["code"] != "not_repository" {
		t.Fatalf("outside non-git mismatch: %v", ng)
	}
	// Invalid syntax rejects control/drive paths without echoing.
	bad := vcImmediate(t, svc, ioc, map[string]any{
		"id": "badpath", "op": "vc", "action": "diff", "path": "bad\x00name.txt",
	})
	if bad["ok"] != false || bad["code"] != "invalid_path" ||
		strings.Contains(fmt.Sprint(bad["error"]), "bad") {
		t.Fatalf("invalid path mismatch: %v", bad)
	}
}

func withFakeGit(t *testing.T, script string) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	body := strings.ReplaceAll(script, "__REAL_GIT__", real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestVCDiffCapsBinaryAndNoLeak(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := vcRepoFixture(t)
	svc, ioc := newShellTestService(t, work, "edit")

	// Long line and many lines caps.
	vcWrite(t, work, "a.txt", "one\n"+strings.Repeat("x", 900)+"\n")
	diff := vcRead(t, svc, ioc, map[string]any{"id": "capsline", "op": "vc", "action": "diff", "path": "a.txt"})
	lines := vcLines(t, diff)
	if diff["ok"] != true || diff["truncated"] != true {
		t.Fatalf("line cap diff not truncated: %v", diff)
	}
	for _, l := range lines {
		if len(l) > vcMaxDiffLineBytes {
			t.Fatalf("diff line over cap: %d", len(l))
		}
	}
	var many strings.Builder
	for i := 0; i < 5200; i++ {
		fmt.Fprintf(&many, "line %05d marker\n", i)
	}
	vcWrite(t, work, "a.txt", many.String())
	diff = vcRead(t, svc, ioc, map[string]any{"id": "capsline2", "op": "vc", "action": "diff", "path": "a.txt"})
	lines = vcLines(t, diff)
	if diff["ok"] != true || diff["truncated"] != true ||
		len(lines) > vcMaxDiffLines || int(diff["output_bytes"].(float64)) > vcMaxOutputBytes ||
		int(diff["line_count"].(float64)) != len(lines) {
		t.Fatalf("diff line cap mismatch: len=%d bytes=%v", len(lines), diff["output_bytes"])
	}
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "truncated") {
		t.Fatalf("missing diff truncation marker: %v", lines)
	}

	// Status file cap.
	for i := 0; i < vcMaxStatusFiles+10; i++ {
		vcWrite(t, work, fmt.Sprintf("untracked/u%04d.txt", i), "x\n")
	}
	st := vcRead(t, svc, ioc, map[string]any{"id": "capsstatus", "op": "vc", "action": "status"})
	if st["ok"] != true || st["truncated"] != true ||
		int(st["file_count"].(float64)) > vcMaxStatusFiles ||
		len(vcMapList(t, st, "files")) > vcMaxStatusFiles {
		t.Fatalf("status file cap mismatch: count=%v", st["file_count"])
	}

	// Stderr/content secret leakage on failed git command.
	withFakeGit(t, `#!/bin/sh
for a in "$@"; do
  if [ "$a" = "diff" ]; then
    printf 'SECRET_STDERR_TOKEN /secret/path\n' >&2
    exit 128
  fi
done
exec __REAL_GIT__ "$@"
`)
	fail := vcRead(t, svc, ioc, map[string]any{"id": "fail", "op": "vc", "action": "diff", "path": "a.txt"})
	raw, _ := json.Marshal(fail)
	if fail["ok"] != false || fail["code"] != "vc_failed" ||
		strings.Contains(string(raw), "SECRET_STDERR_TOKEN") ||
		strings.Contains(string(raw), "/secret/path") {
		t.Fatalf("failed git leaked stderr: %v", fail)
	}
}

func TestVCReadOnlyMutationsStaleTimeoutCancelAndShutdown(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := vcRepoFixture(t)
	ro, ioc := newShellTestService(t, work, "read-only")
	seqBefore := ro.seq
	r := vcImmediate(t, ro, ioc, map[string]any{
		"id": "mut", "op": "vc", "action": "revert", "path": "a.txt",
	})
	if r["ok"] != false || r["code"] != "capability_denied" || r["no_mutation"] != true {
		t.Fatalf("read-only mutation mismatch: %v", r)
	}
	if ro.seq != seqBefore || len(ro.vcJobs) != 0 {
		t.Fatalf("read-only mutation changed state")
	}
	roInfo := vcRead(t, ro, ioc, map[string]any{"id": "roinfo", "op": "vc", "action": "info", "path": "a.txt"})
	if roInfo["ok"] != true {
		t.Fatalf("read-only info should succeed: %v", roInfo)
	}
	editSvc, editIoc := newShellTestService(t, work, "edit")
	unsupported := vcImmediate(t, editSvc, editIoc, map[string]any{
		"id": "mut2", "op": "vc", "action": "commit",
	})
	if unsupported["ok"] != false || unsupported["code"] != "unsupported" || unsupported["no_mutation"] != true {
		t.Fatalf("edit mutation mismatch: %v", unsupported)
	}
	if content, err := os.ReadFile(filepath.Join(work, "a.txt")); err != nil || string(content) != "one\ntwo\nthree\nfour\nfive\n" {
		t.Fatalf("mutation changed file: %q err=%v", content, err)
	}
	stale := vcImmediate(t, editSvc, editIoc, map[string]any{
		"id": "stale", "op": "vc", "action": "info", "base_seq": 999,
	})
	if stale["ok"] != false || stale["code"] != "conflict" || stale["current_seq"].(float64) != float64(seqBefore) {
		t.Fatalf("stale base_seq mismatch: %v", stale["code"])
	}
	invalid := []map[string]any{
		{"op": "vc"},
		{"op": "vc", "action": 5},
		{"op": "vc", "action": "bogus"},
		{"op": "vc", "action": "diff", "mode": "--stat"},
		{"op": "vc", "action": "diff", "path": 4},
		{"op": "vc", "action": "log", "limit": 0},
		{"op": "vc", "action": "log", "limit": vcMaxCommits + 1},
		{"op": "vc", "action": "diff", "timeout_ms": 0},
		{"op": "vc", "action": "diff", "timeout_ms": vcMaxTimeoutMs + 1},
	}
	for i, req := range invalid {
		req["id"] = fmt.Sprintf("inv%d", i)
		res := vcImmediate(t, editSvc, editIoc, req)
		if res["ok"] != false || res["code"] != "invalid_request" {
			t.Fatalf("invalid req %d response %v", i, res)
		}
	}

	// Slow/fake git log for timeout/cancel/bounds/disconnect/shutdown.
	withFakeGit(t, `#!/bin/sh
for a in "$@"; do
  if [ "$a" = "log" ]; then
    sleep 5
    exit 0
  fi
done
exec __REAL_GIT__ "$@"
`)
	slowSvc, slowIoc := newShellTestService(t, work, "edit")
	start := time.Now()
	timed := vcRead(t, slowSvc, slowIoc, map[string]any{
		"id": "timeout", "op": "vc", "action": "log", "timeout_ms": 120,
	})
	if timed["ok"] != true || timed["timed_out"] != true || timed["status"] != "timed_out" ||
		time.Since(start) > 2*time.Second {
		t.Fatalf("timeout mismatch: %v (%v)", timed, time.Since(start))
	}
	vcSend(t, slowSvc, map[string]any{"id": "slow-cancel", "op": "vc", "action": "log", "timeout_ms": 5000})
	start = time.Now()
	cr := vcImmediate(t, slowSvc, slowIoc, map[string]any{
		"id": "cancel1", "op": "vc-cancel", "request_id": "slow-cancel",
	})
	if cr["ok"] != true || cr["cancelled"] != true || cr["cancelled_count"].(float64) != 1 {
		t.Fatalf("vc-cancel mismatch: %v", cr)
	}
	cancelled := vcPump(t, slowSvc, slowIoc, "slow-cancel")
	if cancelled["ok"] != true || cancelled["cancelled"] != true ||
		cancelled["status"] != "cancelled" || time.Since(start) > 2*time.Second {
		t.Fatalf("cancelled response mismatch: %v (%v)", cancelled, time.Since(start))
	}
	if len(slowSvc.vcJobs) != 0 {
		t.Fatalf("cancelled job leaked")
	}
	for i := 0; i < vcMaxRunning; i++ {
		vcSend(t, slowSvc, map[string]any{
			"id": fmt.Sprintf("run%d", i), "op": "vc", "action": "log", "timeout_ms": 5000,
		})
	}
	over := vcImmediate(t, slowSvc, slowIoc, map[string]any{"id": "over", "op": "vc", "action": "log"})
	if over["ok"] != false || over["code"] != "event_failed" {
		t.Fatalf("over-bound response mismatch: %v", over)
	}
	// Loop stays responsive while workers run.
	viewStart := time.Now()
	vcSend(t, slowSvc, map[string]any{"id": "view-during", "op": "view"})
	if slowIoc.responseCount() == 0 || time.Since(viewStart) > 300*time.Millisecond {
		t.Fatalf("view while vc jobs run was not immediate")
	}
	cr = vcImmediate(t, slowSvc, slowIoc, map[string]any{"id": "cancel-all", "op": "vc-cancel"})
	if cr["ok"] != true || cr["cancelled_count"].(float64) != float64(vcMaxRunning) {
		t.Fatalf("cancel-all mismatch: %v", cr)
	}
	deadline := time.After(8 * time.Second)
	for i := 0; i < vcMaxRunning; i++ {
		id := fmt.Sprintf("run%d", i)
		for vcResponseByID(t, slowIoc, id) == nil {
			select {
			case ev := <-slowSvc.vcEvents:
				slowSvc.handleVCEvent(ev)
			case <-deadline:
				t.Fatalf("timed out draining %s", id)
			}
		}
	}
	unknown := vcImmediate(t, slowSvc, slowIoc, map[string]any{
		"id": "cancel-none", "op": "vc-cancel", "vc_id": "vc-9999",
	})
	if unknown["ok"] != false || unknown["code"] != "not_found" {
		t.Fatalf("unknown cancel mismatch: %v", unknown)
	}

	// Disconnect cancels jobs and shutdown kills process groups promptly.
	cioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), cioc, "ctx-vc-disc", "edit", 8)
	t.Cleanup(func() { svc.closeAsync() })
	c := &clientState{ioc: cioc, role: "edit", transport: "socket"}
	svc.handleLineFor(c, `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := cioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("disc hello failed: %v", r)
	}
	vcSendFor := func(req map[string]any) {
		base := map[string]any{"v": 1, "id": "d", "source": "agent", "actor": "vc"}
		for k, v := range req {
			base[k] = v
		}
		line, _ := json.Marshal(base)
		svc.handleLineFor(c, string(line))
	}
	vcSendFor(map[string]any{"id": "disc", "op": "vc", "action": "log", "timeout_ms": 5000})
	if len(svc.vcJobs) != 1 {
		t.Fatalf("expected one vc job before disconnect, got %d", len(svc.vcJobs))
	}
	start = time.Now()
	svc.removeClientSubscribers(c)
	if len(svc.vcJobs) != 0 {
		t.Fatalf("disconnect did not cancel vc job")
	}
	done := make(chan struct{})
	go func() { svc.vcWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("vc worker did not cancel on disconnect")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("disconnect cancel took %v", time.Since(start))
	}
	svc2, _ := newShellTestService(t, work, "edit")
	vcSend(t, svc2, map[string]any{"id": "shutdown", "op": "vc", "action": "log", "timeout_ms": 5000})
	start = time.Now()
	svc2.closeAsync()
	if time.Since(start) > 2*time.Second {
		t.Fatalf("shutdown with vc job took %v", time.Since(start))
	}
}

func vcGitAllowFail(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=VC Test", "GIT_AUTHOR_EMAIL=vc@example.test",
		"GIT_COMMITTER_NAME=VC Test", "GIT_COMMITTER_EMAIL=vc@example.test",
		"LC_ALL=C")
	out, _ := cmd.CombinedOutput()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return code, string(out)
}

func TestVCLineKindHunkContentHeaderLike(t *testing.T) {
	t.Parallel()
	res := vcResult{}
	raw := "diff --git x.txt x.txt\n" +
		"--- x.txt\n" +
		"+++ x.txt\n" +
		"@@ -1,3 +1,3 @@\n" +
		" context\n" +
		"--- old sql comment\n" +
		"+++ new plus line\n" +
		" context 2\n"
	vcApplyDiffResult(&res, raw, false)
	if len(res.Lines) != 8 || len(res.LineKinds) != 8 {
		t.Fatalf("line kinds shape: %v %v", res.Lines, res.LineKinds)
	}
	if res.LineKinds[5] != "del" || res.LineKinds[6] != "add" {
		t.Fatalf("hunk content header-like classification mismatch: %v", res.LineKinds)
	}
	if res.LineKinds[1] != "file" || res.LineKinds[2] != "file" {
		t.Fatalf("file header classification mismatch: %v", res.LineKinds)
	}
}

func TestVCApplyHunkWorktreeCommitReverseUnsavedStaleRole(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := vcRepoFixture(t)
	svc, ioc := newShellTestService(t, work, "edit")
	vcWrite(t, work, "a.txt", "one\nTWO CHANGED\nthree\nfour\nfive\n")
	diff := vcRead(t, svc, ioc, map[string]any{
		"id": "apply-diff", "op": "vc", "action": "diff", "path": "a.txt", "scope": "worktree",
	})
	hunks := vcMapList(t, diff, "hunks")
	if len(hunks) != 1 {
		t.Fatalf("apply fixture hunks mismatch: %v", hunks)
	}
	baseReq := func(id string, reverse bool, oldStart int) map[string]any {
		r := map[string]any{
			"id": id, "op": "vc", "action": "apply", "path": "a.txt",
			"scope": "worktree", "hunk": 0,
			"old_start": hunks[0]["old_start"], "new_start": hunks[0]["new_start"],
		}
		if oldStart > 0 {
			r["old_start"] = oldStart
		}
		if reverse {
			r["reverse"] = true
		}
		return r
	}
	// Worktree diff hunk is already applied on disk: reverse-check reports it.
	already := vcRead(t, svc, ioc, baseReq("apply-already", false, 0))
	if already["ok"] != true || already["action"] != "apply" ||
		already["status"] != "already_applied" || already["applied"] != false {
		t.Fatalf("apply already-applied mismatch: %v", already)
	}
	// Reverse apply reverts the hunk in the working tree.
	rev := vcRead(t, svc, ioc, baseReq("apply-rev", true, 0))
	content, _ := os.ReadFile(filepath.Join(work, "a.txt"))
	if rev["ok"] != true || rev["status"] != "ok" || rev["applied"] != true ||
		rev["reverse"] != true || string(content) != "one\ntwo\nthree\nfour\nfive\n" {
		t.Fatalf("reverse apply mismatch: %v content=%q", rev, content)
	}
	// Stale hunk identity is rejected without touching the file.
	vcWrite(t, work, "a.txt", "one\nTWO CHANGED\nthree\nfour\nfive\n")
	stale := vcRead(t, svc, ioc, baseReq("apply-stale", false, 999))
	if stale["ok"] != false || stale["code"] != "stale_hunk" {
		t.Fatalf("stale apply mismatch: %v", stale)
	}
	// Unsaved buffer guard rejects before running git.
	svc.core.Buffers = append(svc.core.Buffers, &Buffer{
		Name: filepath.Join(work, "a.txt"), Text: "dirty", Modified: true, ID: 9999,
	})
	unsaved := vcRead(t, svc, ioc, baseReq("apply-unsaved", false, 0))
	if unsaved["ok"] != false || unsaved["code"] != "unsaved_buffer" || unsaved["no_mutation"] != true {
		t.Fatalf("unsaved apply guard mismatch: %v", unsaved)
	}
	svc.core.Buffers = svc.core.Buffers[:len(svc.core.Buffers)-1]

	// Forward apply from a commit patch onto matching pre-change worktree.
	showWork := vcRepoFixture(t)
	vcWrite(t, showWork, "a.txt", "one\nCOMMIT CHANGED\nthree\nfour\nfive\n")
	vcGitRun(t, showWork, "commit", "-q", "-am", "change a")
	vcWrite(t, showWork, "a.txt", "one\ntwo\nthree\nfour\nfive\n")
	showSvc, showIoc := newShellTestService(t, showWork, "edit")
	show := vcRead(t, showSvc, showIoc, map[string]any{
		"id": "show-a", "op": "vc", "action": "show", "commit": "HEAD", "path": "a.txt",
	})
	showHunks := vcMapList(t, show, "hunks")
	if len(showHunks) != 1 {
		t.Fatalf("show fixture hunks mismatch: %v", showHunks)
	}
	applied := vcRead(t, showSvc, showIoc, map[string]any{
		"id": "apply-commit", "op": "vc", "action": "apply", "path": "a.txt",
		"scope": "commit", "commit": "HEAD", "hunk": 0,
		"old_start": showHunks[0]["old_start"], "new_start": showHunks[0]["new_start"],
	})
	content, _ = os.ReadFile(filepath.Join(showWork, "a.txt"))
	if applied["ok"] != true || applied["status"] != "ok" || applied["applied"] != true ||
		applied["reverse"] != false || !strings.Contains(string(content), "COMMIT CHANGED") {
		t.Fatalf("commit forward apply mismatch: %v content=%q", applied, content)
	}

	// Read-only role cannot apply; path/commit errors stay structured.
	ro, roIoc := newShellTestService(t, work, "read-only")
	denied := vcRead(t, ro, roIoc, baseReq("apply-denied", true, 0))
	if denied["ok"] != false || denied["code"] != "capability_denied" || denied["no_mutation"] != true {
		t.Fatalf("read-only apply denial mismatch: %v", denied)
	}
}

func TestVCStatusConflictedDeletedRenamed(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := vcRepoFixture(t)
	svc, ioc := newShellTestService(t, work, "edit")
	vcGitRun(t, work, "mv", "b.txt", "b2.txt")
	vcGitRun(t, work, "rm", "-q", "sub/c.txt")
	st := vcRead(t, svc, ioc, map[string]any{"id": "st-rd", "op": "vc", "action": "status"})
	if st["ok"] != true || st["staged_count"].(float64) != 2 {
		t.Fatalf("renamed/deleted status mismatch: %v", st)
	}
	files := vcMapList(t, st, "files")
	var sawRename, sawDelete bool
	for _, f := range files {
		if f["path"] == "b2.txt" && f["orig_path"] == "b.txt" &&
			f["state"] == "staged" && f["renamed"] == true {
			sawRename = true
		}
		if f["path"] == "sub/c.txt" && f["state"] == "staged" && f["deleted"] == true {
			sawDelete = true
		}
	}
	if !sawRename || !sawDelete {
		t.Fatalf("rename/delete records mismatch: %v", files)
	}

	// Conflict status: divergent edits merged on main produce UU conflict.
	conf := t.TempDir()
	vcGitRun(t, conf, "init", "-q", "-b", "main")
	vcGitRun(t, conf, "config", "user.name", "VC Test")
	vcGitRun(t, conf, "config", "user.email", "vc@example.test")
	vcWrite(t, conf, "f.txt", "base\n")
	vcGitRun(t, conf, "add", "f.txt")
	vcGitRun(t, conf, "commit", "-q", "-m", "base")
	vcGitRun(t, conf, "checkout", "-q", "-b", "side")
	vcWrite(t, conf, "f.txt", "side\n")
	vcGitRun(t, conf, "commit", "-q", "-am", "side")
	vcGitRun(t, conf, "checkout", "-q", "main")
	vcWrite(t, conf, "f.txt", "main\n")
	vcGitRun(t, conf, "commit", "-q", "-am", "main")
	code, out := vcGitAllowFail(t, conf, "merge", "side")
	if code == 0 {
		t.Fatalf("merge unexpectedly succeeded: %s", out)
	}
	cst := vcRead(t, svc, ioc, map[string]any{
		"id": "st-conf", "op": "vc", "action": "status", "path": filepath.Join(conf, "f.txt"),
	})
	if cst["ok"] != true || cst["conflicted_count"].(float64) != 1 {
		t.Fatalf("conflict status mismatch: %v", cst)
	}
	cfiles := vcMapList(t, cst, "files")
	if len(cfiles) != 1 || cfiles[0]["path"] != "f.txt" ||
		cfiles[0]["state"] != "conflicted" || cfiles[0]["conflicted"] != true {
		t.Fatalf("conflict file record mismatch: %v", cfiles)
	}
	// Conflict diff still returns bounded structured content for a conflicted file.
	cdiff := vcRead(t, svc, ioc, map[string]any{
		"id": "diff-conf", "op": "vc", "action": "diff", "path": filepath.Join(conf, "f.txt"),
	})
	if cdiff["ok"] != true || len(vcLines(t, cdiff)) == 0 {
		t.Fatalf("conflict diff mismatch: %v", cdiff)
	}
}

func vcFilePaths(t *testing.T, r map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, f := range vcMapList(t, r, "files") {
		out[fmt.Sprint(f["path"])] = f
	}
	return out
}

func vcHunkPaths(t *testing.T, r map[string]any) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, h := range vcMapList(t, r, "hunks") {
		p := fmt.Sprint(h["path"])
		if p != "" && p != "<nil>" {
			out[p] = true
		}
	}
	return out
}

func TestVCEqualWorktreeMultiFileFromEditableDirCodeAndCaps(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := vcRepoFixture(t)
	vcGitRun(t, work, "remote", "add", "origin", "https://user:TREE_REMOTE_SECRET@example.com/repo.git")
	vcWrite(t, work, "r.txt", "rename me\n")
	vcGitRun(t, work, "add", "r.txt")
	vcGitRun(t, work, "commit", "-q", "-m", "add rename source")
	vcGitRun(t, work, "mv", "r.txt", "r2.txt")
	vcGitRun(t, work, "mv", "b.txt", "b2.txt")
	vcWrite(t, work, "a.txt", "one\ntwo changed tree\nthree\nfour\nfive\n")
	vcWrite(t, work, "b2.txt", "alpha\nbeta staged tree\n")
	vcGitRun(t, work, "add", "b2.txt")
	vcGitRun(t, work, "rm", "-q", "sub/c.txt")
	vcWrite(t, work, "new.txt", "new tree line one\nnew tree line two TREE_SECRET_LINE\n")
	vcWrite(t, work, "sub/nested-new.txt", "nested untracked\n")
	vcWrite(t, work, "bin.dat", "abc\x00changed-tree")
	vcWrite(t, work, "big.log", strings.Repeat("untracked-big-line\n", 70000))
	svc, ioc := newShellTestService(t, work, "edit")
	before := svc.seq
	eventsBefore := ioc.eventCount()

	// Plain vc equal (scope=worktree) from an editable file path diffs the whole
	// repository tree, not only that file.
	tree := vcRead(t, svc, ioc, map[string]any{
		"id": "tree", "op": "vc", "action": "diff", "path": "a.txt", "scope": "worktree",
	})
	if tree["ok"] != true || tree["action"] != "diff" || tree["scope"] != "worktree" ||
		tree["truncated"] != false || tree["repository"] != true {
		t.Fatalf("tree summary mismatch: %v", tree)
	}
	if int(tree["untracked_skipped"].(float64)) != 1 {
		t.Fatalf("tree untracked skip count mismatch: %v", tree["untracked_skipped"])
	}
	lines := vcLines(t, tree)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{
		"diff --git a.txt a.txt", "+two changed tree",
		"diff --git new.txt new.txt", "+new tree line one",
		"diff --git sub/nested-new.txt sub/nested-new.txt", "+nested untracked",
		"# bred: not showing 1 untracked file(s) over 1 MB:",
		"#   big.log: 1 MB",
		"Binary files",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("tree diff missing %q:\n%s", want, joined[:min(len(joined), 2000)])
		}
	}
	// Bred parity: plain equal compares worktree vs index (unstaged only);
	// staged-only changes (rename/delete/b2) do not appear.
	for _, unwanted := range []string{"+beta staged tree", "diff --git b2.txt", "diff --git sub/c.txt", "rename to r2.txt"} {
		if strings.Contains(joined, unwanted) {
			t.Fatalf("tree diff included staged-only change %q:\n%s", unwanted, joined[:min(len(joined), 2000)])
		}
	}
	if strings.Contains(joined, "untracked-big-line") {
		t.Fatalf("oversized untracked file content was diffed")
	}
	raw, _ := json.Marshal(tree)
	for _, bad := range []string{"TREE_REMOTE_SECRET", "https://", "user:"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("tree diff leaked %q: %s", bad, raw[:300])
		}
	}
	files := vcFilePaths(t, tree)
	if len(files) != 4 {
		t.Fatalf("tree rendered files count mismatch (want 4 unstaged/untracked): %v", files)
	}
	for _, path := range []string{"a.txt", "new.txt", "sub/nested-new.txt", "bin.dat"} {
		if _, ok := files[path]; !ok {
			t.Fatalf("tree files missing %q: %v", path, files)
		}
	}
	for _, path := range []string{"b2.txt", "r2.txt", "sub/c.txt", "big.log"} {
		if _, ok := files[path]; ok {
			t.Fatalf("tree files included staged/skipped %q: %v", path, files)
		}
	}
	if files["new.txt"]["untracked"] != true {
		t.Fatalf("tree untracked metadata mismatch: new=%v", files["new.txt"])
	}
	if files["bin.dat"]["binary"] != true {
		t.Fatalf("tree binary metadata mismatch: %v", files["bin.dat"])
	}
	hunkPaths := vcHunkPaths(t, tree)
	for _, path := range []string{"a.txt", "new.txt", "sub/nested-new.txt"} {
		if !hunkPaths[path] {
			t.Fatalf("tree hunks missing path %q: %v", path, hunkPaths)
		}
	}
	if hunkPaths["b2.txt"] {
		t.Fatalf("tree hunks included staged path: %v", hunkPaths)
	}
	for _, h := range vcMapList(t, tree, "hunks") {
		if h["action"] != "open-file" || h["open_line"].(float64) < 1 ||
			h["line"].(float64) < 0 {
			t.Fatalf("tree hunk mapping mismatch: %v", h)
		}
	}

	// Untracked sweep disabled keeps tracked changes only.
	noUntracked := vcRead(t, svc, ioc, map[string]any{
		"id": "tree-nountracked", "op": "vc", "action": "diff", "path": "a.txt",
		"scope": "worktree", "untracked": false,
	})
	nuJoined := strings.Join(vcLines(t, noUntracked), "\n")
	if noUntracked["ok"] != true || strings.Contains(nuJoined, "new.txt") ||
		strings.Contains(nuJoined, "big.log") || int(noUntracked["untracked_skipped"].(float64)) != 0 {
		t.Fatalf("untracked=false leaked untracked tree diff: %v", noUntracked["files"])
	}
	if !strings.Contains(nuJoined, "+two changed tree") ||
		strings.Contains(nuJoined, "+beta staged tree") {
		t.Fatalf("untracked=false lost unstaged diff or included staged change")
	}

	// Explicit file scope preserves the old single-file response shape.
	single := vcRead(t, svc, ioc, map[string]any{
		"id": "single", "op": "vc", "action": "diff", "path": "a.txt", "mode": "head",
	})
	if single["ok"] != true || single["scope"] != "file" ||
		int(single["file_count"].(float64)) != 0 || len(vcMapList(t, single, "files")) != 0 ||
		!strings.Contains(strings.Join(vcLines(t, single), "\n"), "+two changed tree") ||
		strings.Contains(strings.Join(vcLines(t, single), "\n"), "+new tree line one") {
		t.Fatalf("single-file diff shape changed: %v", single)
	}

	// Dir listing active view selects its own repository, not WorkRoot.
	repoB := vcRepoFixture(t)
	vcWrite(t, repoB, "a.txt", "one\nREPO_B_DIR_CHANGE\nthree\nfour\nfive\n")
	dirRec := svc.vm.newView(viewKindListing, "dir", "dir")
	dirRec.Dir = &dirViewState{Path: repoB}
	svc.vm.focus = dirRec.ID
	activeDir := vcRead(t, svc, ioc, map[string]any{
		"id": "dir-tree", "op": "vc", "action": "diff", "scope": "worktree",
	})
	dirJoined := strings.Join(vcLines(t, activeDir), "\n")
	if activeDir["ok"] != true || fmt.Sprint(activeDir["root"]) != filepath.Clean(repoB) ||
		!strings.Contains(dirJoined, "+REPO_B_DIR_CHANGE") ||
		strings.Contains(dirJoined, "+two changed tree") {
		t.Fatalf("Dir active repo worktree mismatch root=%v", activeDir["root"])
	}

	// Code/external active view uses its worktree/bufferWork path.
	extRec := svc.vm.newView(viewKindExternal, "code", "Code: worktree")
	extRec.External = &externalViewState{bufferWork: repoB}
	svc.vm.focus = extRec.ID
	activeCode := vcRead(t, svc, ioc, map[string]any{
		"id": "code-tree", "op": "vc", "action": "diff", "scope": "worktree",
	})
	if activeCode["ok"] != true || fmt.Sprint(activeCode["root"]) != filepath.Clean(repoB) ||
		!strings.Contains(strings.Join(vcLines(t, activeCode), "\n"), "+REPO_B_DIR_CHANGE") {
		t.Fatalf("Code active repo worktree mismatch root=%v", activeCode["root"])
	}
	if svc.seq != before || ioc.eventCount() != eventsBefore {
		t.Fatalf("vc equal reads mutated seq/events: seq=%d events=%d", svc.seq, ioc.eventCount()-eventsBefore)
	}

	// Non-repo workspace scope fails structured without leak.
	nonRepoDir := t.TempDir()
	vcWrite(t, nonRepoDir, "x.txt", "x\n")
	ro, roIoc := newShellTestService(t, nonRepoDir, "edit")
	ng := vcRead(t, ro, roIoc, map[string]any{
		"id": "tree-nongit", "op": "vc", "action": "diff", "scope": "worktree",
	})
	if ng["ok"] != false || ng["code"] != "not_repository" || ng["no_mutation"] != true {
		t.Fatalf("non-repo worktree mismatch: %v", ng)
	}
	if raw, _ := json.Marshal(ng); strings.Contains(string(raw), nonRepoDir) {
		t.Fatalf("non-repo error leaked path: %s", raw)
	}

	// Complete-file boundary truncation under the shared line/byte caps.
	capRepo := t.TempDir()
	vcGitRun(t, capRepo, "init", "-q", "-b", "main")
	vcGitRun(t, capRepo, "config", "user.name", "VC Test")
	vcGitRun(t, capRepo, "config", "user.email", "vc@example.test")
	for _, name := range []string{"f1.txt", "f2.txt", "f3.txt"} {
		vcWrite(t, capRepo, name, "base\n")
	}
	vcGitRun(t, capRepo, "add", ".")
	vcGitRun(t, capRepo, "commit", "-q", "-m", "cap base")
	var many strings.Builder
	for i := 0; i < 2500; i++ {
		fmt.Fprintf(&many, "line %05d changed\n", i)
	}
	for _, name := range []string{"f1.txt", "f2.txt", "f3.txt"} {
		vcWrite(t, capRepo, name, many.String())
	}
	capSvc, capIoc := newShellTestService(t, capRepo, "edit")
	capped := vcRead(t, capSvc, capIoc, map[string]any{
		"id": "tree-cap", "op": "vc", "action": "diff", "scope": "worktree",
	})
	capLines := vcLines(t, capped)
	capJoined := strings.Join(capLines, "\n")
	if capped["ok"] != true || capped["truncated"] != true ||
		int(capped["line_count"].(float64)) != len(capLines) ||
		len(capLines) > vcMaxDiffLines ||
		int(capped["output_bytes"].(float64)) > vcMaxTreeOutputBytes+256 {
		t.Fatalf("tree caps mismatch: %v len=%d", capped["truncated"], len(capLines))
	}
	if !strings.Contains(capJoined, "diff --git f1.txt f1.txt") ||
		strings.Contains(capJoined, "diff --git f2.txt f2.txt") {
		t.Fatalf("tree cap did not stop at complete file boundary")
	}
	if !strings.Contains(capLines[len(capLines)-1], "truncated") {
		t.Fatalf("tree cap missing truncation marker: %q", capLines[len(capLines)-1])
	}
}

func TestVCBranchScopeMergeBaseAndFallback(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := t.TempDir()
	vcGitRun(t, work, "init", "-q", "-b", "main")
	vcGitRun(t, work, "config", "user.name", "VC Test")
	vcGitRun(t, work, "config", "user.email", "vc@example.test")
	vcWrite(t, work, "a.txt", "base\n")
	vcWrite(t, work, "b.txt", "b base\n")
	vcWrite(t, work, "d.txt", "d base\n")
	vcGitRun(t, work, "add", ".")
	vcGitRun(t, work, "commit", "-q", "-m", "base commit")
	baseHash := vcGitRun(t, work, "rev-parse", "HEAD")
	vcWrite(t, work, "a.txt", "main commit change\n")
	vcGitRun(t, work, "commit", "-q", "-am", "main commit")
	vcGitRun(t, work, "update-ref", "refs/remotes/origin/main", baseHash)

	vcWrite(t, work, "b.txt", "b worktree change\n")
	vcWrite(t, work, "new.txt", "branch untracked ignored\n")
	svc, ioc := newShellTestService(t, work, "edit")
	br := vcRead(t, svc, ioc, map[string]any{
		"id": "branch", "op": "vc", "action": "diff", "scope": "branch", "path": "a.txt",
	})
	brLines := strings.Join(vcLines(t, br), "\n")
	if br["ok"] != true || br["scope"] != "branch" || fmt.Sprint(br["base"]) != baseHash ||
		!strings.Contains(brLines, "+main commit change") ||
		!strings.Contains(brLines, "+b worktree change") ||
		strings.Contains(brLines, "new.txt") {
		t.Fatalf("branch merge-base diff mismatch: base=%v\n%s", br["base"], brLines)
	}
	if _, ok := vcHunkPaths(t, br)["a.txt"]; !ok {
		t.Fatalf("branch diff missing hunk path a.txt: %v", vcHunkPaths(t, br))
	}

	// No origin/main merge base: fall back to index (worktree vs index).
	vcGitRun(t, work, "update-ref", "-d", "refs/remotes/origin/main")
	vcWrite(t, work, "d.txt", "d staged only\n")
	vcGitRun(t, work, "add", "d.txt")
	vcWrite(t, work, "b.txt", "b current worktree change\n")
	fb := vcRead(t, svc, ioc, map[string]any{
		"id": "branch-fallback", "op": "vc", "action": "diff", "scope": "branch", "path": "a.txt",
	})
	fbLines := strings.Join(vcLines(t, fb), "\n")
	if fb["ok"] != true || fb["scope"] != "branch" || fmt.Sprint(fb["base"]) != "index" ||
		!strings.Contains(fbLines, "+b current worktree change") ||
		strings.Contains(fbLines, "+d staged only") {
		t.Fatalf("branch fallback diff mismatch: base=%v\n%s", fb["base"], fbLines)
	}
}

func TestVCShowCommitPatchHunksCapsBoundariesAndErrors(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := vcRepoFixture(t)
	svc, ioc := newShellTestService(t, work, "edit")
	before := svc.seq
	eventsBefore := ioc.eventCount()
	vcWrite(t, work, "a.txt", "one\nsecond commit change\nthree\nfour\nfive\n")
	vcGitRun(t, work, "commit", "-q", "-am", "second commit SECRET_COMMIT_SUBJECT")
	vcWrite(t, work, "sub/c.txt", "nested one\nthird commit change\n")
	vcGitRun(t, work, "commit", "-q", "-am", "third commit")

	show := vcRead(t, svc, ioc, map[string]any{
		"id": "show", "op": "vc", "action": "show", "commit": "HEAD~1", "path": "a.txt",
	})
	showLines := strings.Join(vcLines(t, show), "\n")
	if show["ok"] != true || show["action"] != "show" || show["scope"] != "commit" ||
		fmt.Sprint(show["commit_short"]) == "" ||
		!strings.Contains(showLines, "+second commit change") ||
		!strings.Contains(showLines, "SECRET_COMMIT_SUBJECT") ||
		strings.Contains(showLines, "third commit change") {
		t.Fatalf("show patch mismatch: %v\n%s", show, showLines[:min(len(showLines), 1200)])
	}
	if fmt.Sprint(show["commit"]) == "" || len(fmt.Sprint(show["commit"])) < 12 {
		t.Fatalf("show commit hash missing: %v", show["commit"])
	}
	hunkPaths := vcHunkPaths(t, show)
	if !hunkPaths["a.txt"] || len(vcMapList(t, show, "hunks")) < 1 {
		t.Fatalf("show hunk path mismatch: %v", hunkPaths)
	}
	sfiles := vcFilePaths(t, show)
	if _, ok := sfiles["a.txt"]; !ok {
		t.Fatalf("show files mismatch: %v", sfiles)
	}
	if show["truncated"] != false || int(show["untracked_skipped"].(float64)) != 0 {
		t.Fatalf("show flags mismatch: %v", show)
	}

	// Default commit is HEAD, and metadata commits[] carries bounded subject.
	headShow := vcRead(t, svc, ioc, map[string]any{
		"id": "show-head", "op": "vc", "action": "show",
	})
	if headShow["ok"] != true || !strings.Contains(strings.Join(vcLines(t, headShow), "\n"), "+third commit change") ||
		int(headShow["commit_count"].(float64)) != 1 {
		t.Fatalf("show default HEAD mismatch: %v", headShow)
	}

	// Missing commit is structured boundary error with no echo/leak.
	missing := vcRead(t, svc, ioc, map[string]any{
		"id": "show-missing", "op": "vc", "action": "show", "commit": "HEAD~99",
	})
	if missing["ok"] != false || missing["code"] != "not_found" || missing["no_mutation"] != true {
		t.Fatalf("show missing commit mismatch: %v", missing)
	}
	if raw, _ := json.Marshal(missing); strings.Contains(string(raw), "HEAD~99") ||
		strings.Contains(string(raw), work) {
		t.Fatalf("show missing commit leaked ref/path: %s", raw)
	}

	// Invalid commit refs and scope misuse reject before any job.
	for i, req := range []map[string]any{
		{"op": "vc", "action": "show", "commit": "--stat"},
		{"op": "vc", "action": "show", "commit": "HEAD..HEAD~1"},
		{"op": "vc", "action": "show", "commit": "bad\x00ref"},
		{"op": "vc", "action": "diff", "scope": "bogus"},
		{"op": "vc", "action": "info", "scope": "worktree"},
		{"op": "vc", "action": "diff", "untracked": "yes"},
		{"op": "vc", "action": "diff", "commit": "HEAD"},
	} {
		req["id"] = fmt.Sprintf("show-bad-%d", i)
		res := vcImmediate(t, svc, ioc, req)
		if res["ok"] != false || res["code"] != "invalid_request" {
			t.Fatalf("show validation %d mismatch: %v", i, res)
		}
	}

	// Show caps/complete-file boundary across a large commit.
	capRepo := t.TempDir()
	vcGitRun(t, capRepo, "init", "-q", "-b", "main")
	vcGitRun(t, capRepo, "config", "user.name", "VC Test")
	vcGitRun(t, capRepo, "config", "user.email", "vc@example.test")
	vcWrite(t, capRepo, "init.txt", "init\n")
	vcGitRun(t, capRepo, "add", ".")
	vcGitRun(t, capRepo, "commit", "-q", "-m", "init")
	var many strings.Builder
	for i := 0; i < 2500; i++ {
		fmt.Fprintf(&many, "show line %05d changed\n", i)
	}
	for _, name := range []string{"g1.txt", "g2.txt", "g3.txt"} {
		vcWrite(t, capRepo, name, many.String())
	}
	vcGitRun(t, capRepo, "add", ".")
	vcGitRun(t, capRepo, "commit", "-q", "-m", "big commit")
	capSvc, capIoc := newShellTestService(t, capRepo, "edit")
	bigShow := vcRead(t, capSvc, capIoc, map[string]any{
		"id": "show-big", "op": "vc", "action": "show",
	})
	bigLines := vcLines(t, bigShow)
	bigJoined := strings.Join(bigLines, "\n")
	if bigShow["ok"] != true || bigShow["truncated"] != true ||
		len(bigLines) > vcMaxDiffLines ||
		!strings.Contains(bigJoined, "diff --git g1.txt g1.txt") ||
		strings.Contains(bigJoined, "diff --git g2.txt g2.txt") ||
		!strings.Contains(bigLines[len(bigLines)-1], "truncated") {
		t.Fatalf("show caps boundary mismatch: %v len=%d", bigShow["truncated"], len(bigLines))
	}

	if svc.seq != before || ioc.eventCount() != eventsBefore {
		t.Fatalf("vc show mutated seq/events: seq=%d events=%d", svc.seq, ioc.eventCount()-eventsBefore)
	}
}

func TestVCLogFormatsAllCommitsSearchRangeShowAndNoLeak(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	work := t.TempDir()
	vcGitRun(t, work, "init", "-q", "-b", "main")
	vcGitRun(t, work, "config", "user.name", "VC Test")
	vcGitRun(t, work, "config", "user.email", "vc@example.test")
	vcWrite(t, work, "f.txt", "base line\n")
	vcGitRun(t, work, "add", "f.txt")
	vcGitRun(t, work, "commit", "-q", "-m", "commit 01")
	const pickaxeTerm = "PICKAXE_SECRET_TERM_7a2f"
	for i := 2; i <= 30; i++ {
		body := fmt.Sprintf("line %02d\n", i)
		if i >= 12 {
			body += "PICKAXE_SECRET_TERM_7a2f\n"
		}
		if i == 12 {
			vcWrite(t, work, "f.txt", body)
			vcGitRun(t, work, "commit", "-q", "-am", "commit 12 SECRET_LOG_SUBJECT",
				"-m", "body one SECRET_BODY_TOKEN\nbody two second line")
			continue
		}
		vcWrite(t, work, "f.txt", body)
		vcGitRun(t, work, "commit", "-q", "-am", fmt.Sprintf("commit %02d", i))
	}
	vcGitRun(t, work, "remote", "add", "origin", "https://user:SECRET_REMOTE_TERM@example.com/repo.git")
	svc, ioc := newShellTestService(t, work, "edit")
	before := svc.seq
	eventsBefore := ioc.eventCount()

	full := vcRead(t, svc, ioc, map[string]any{"id": "log-full", "op": "vc", "action": "log"})
	if full["ok"] != true || full["action"] != "log" || full["format"] != "full" ||
		full["limit"].(float64) != 0 || full["commit_count"].(float64) != 30 ||
		full["truncated"] != false || full["search"] != false || full["range"] != "" {
		t.Fatalf("full log default mismatch: %v", full)
	}
	commits := vcMapList(t, full, "commits")
	if len(commits) != 30 || commits[0]["subject"] != "commit 30" ||
		commits[29]["subject"] != "commit 01" ||
		commits[0]["hash"] == "" || len(fmt.Sprint(commits[0]["full_hash"])) < 12 ||
		commits[0]["author"] != "VC Test" || commits[0]["date"] == "" ||
		fmt.Sprint(commits[0]["refs"]) == "" {
		t.Fatalf("full commits mismatch: %v", len(commits))
	}
	body12 := commits[30-12]["body_lines"]
	bodyRaw, _ := json.Marshal(body12)
	if !strings.Contains(string(bodyRaw), "body one SECRET_BODY_TOKEN") ||
		!strings.Contains(string(bodyRaw), "body two second line") {
		t.Fatalf("multiline body lines missing: %s", bodyRaw)
	}
	logLines := vcMapList(t, full, "log_lines")
	lines := vcLines(t, full)
	if len(logLines) != len(lines) || int(full["log_line_count"].(float64)) != len(lines) ||
		full["line_count"].(float64) != float64(len(lines)) {
		t.Fatalf("log_lines/line_count mismatch: log_lines=%d lines=%d", len(logLines), len(lines))
	}
	kinds := map[string]int{}
	commitsSeen := map[int]bool{}
	for i, ll := range logLines {
		kinds[fmt.Sprint(ll["kind"])]++
		ci := int(ll["commit"].(float64))
		if ci >= 0 && ci < 30 {
			commitsSeen[ci] = true
		}
		if fmt.Sprint(ll["text"]) != lines[i] {
			t.Fatalf("log line text mismatch at %d", i)
		}
	}
	if kinds["commit-hash"] != 30 || kinds["author"] != 30 || kinds["date"] != 30 ||
		kinds["subject"] != 30 || kinds["body"] < 2 || kinds["refs"] < 1 || len(commitsSeen) != 30 {
		t.Fatalf("full log kinds/commit map mismatch: %v seen=%d", kinds, len(commitsSeen))
	}
	if !strings.HasPrefix(lines[0], "commit ") || !strings.HasPrefix(lines[1], "Author: ") &&
		!strings.HasPrefix(lines[1], "Refs: ") {
		t.Fatalf("full log prefix mismatch: %q %q", lines[0], lines[1])
	}

	one := vcRead(t, svc, ioc, map[string]any{"id": "log-one", "op": "vc", "action": "log", "format": "one-line"})
	oneLines := vcMapList(t, one, "log_lines")
	oneTexts := vcLines(t, one)
	if one["ok"] != true || one["format"] != "one-line" || one["commit_count"].(float64) != 30 ||
		len(oneLines) != 30 || len(oneTexts) != 30 || one["truncated"] != false {
		t.Fatalf("one-line log mismatch: %v", one)
	}
	for i, ll := range oneLines {
		want := fmt.Sprintf("commit %02d", 30-i)
		if i == 18 {
			want = "commit 12 SECRET_LOG_SUBJECT"
		}
		if fmt.Sprint(ll["kind"]) != "oneline" || int(ll["commit"].(float64)) != i ||
			!strings.HasSuffix(oneTexts[i], want) {
			t.Fatalf("one-line row %d mismatch: %v %q", i, ll, oneTexts[i])
		}
	}
	oneCommits := vcMapList(t, one, "commits")
	if oneCommits[0]["hash"] == "" || oneCommits[0]["full_hash"] == "" ||
		oneCommits[0]["subject"] != "commit 30" {
		t.Fatalf("one-line commit fields mismatch: %v", oneCommits[0])
	}

	limited := vcRead(t, svc, ioc, map[string]any{"id": "log-limit", "op": "vc", "action": "log", "limit": 7})
	limitedLines := vcLines(t, limited)
	if limited["ok"] != true || limited["limit"].(float64) != 7 ||
		limited["commit_count"].(float64) != 7 || limited["truncated"] != true ||
		len(vcMapList(t, limited, "commits")) != 7 || len(vcMapList(t, limited, "log_lines")) < 8 ||
		!strings.Contains(limitedLines[len(limitedLines)-1], "truncated") {
		t.Fatalf("explicit limit mismatch: %v", limited)
	}

	search := vcRead(t, svc, ioc, map[string]any{"id": "log-search", "op": "vc", "action": "log", "search": pickaxeTerm})
	if search["ok"] != true || search["search"] != true || search["commit_count"].(float64) != 1 ||
		search["format"] != "full" || vcMapList(t, search, "commits")[0]["subject"] != "commit 12 SECRET_LOG_SUBJECT" ||
		search["truncated"] != false {
		t.Fatalf("search full log mismatch: %v", search)
	}
	searchOne := vcRead(t, svc, ioc, map[string]any{"id": "log-search-one", "op": "vc", "action": "log",
		"format": "one-line", "search": pickaxeTerm})
	if searchOne["ok"] != true || searchOne["search"] != true || searchOne["format"] != "one-line" ||
		searchOne["commit_count"].(float64) != 1 || len(vcMapList(t, searchOne, "log_lines")) != 1 {
		t.Fatalf("search one-line log mismatch: %v", searchOne)
	}
	noHit := vcRead(t, svc, ioc, map[string]any{"id": "log-nohit", "op": "vc", "action": "log", "search": "NO_SUCH_TERM_ZZZ_9b1"})
	if noHit["ok"] != true || noHit["search"] != true || noHit["commit_count"].(float64) != 0 ||
		noHit["empty"] != true || len(vcMapList(t, noHit, "log_lines")) != 0 {
		t.Fatalf("search no-hit mismatch: %v", noHit)
	}

	rangeLog := vcRead(t, svc, ioc, map[string]any{"id": "log-range", "op": "vc", "action": "log",
		"range": "HEAD~5..HEAD", "format": "one-line"})
	rangeCommits := vcMapList(t, rangeLog, "commits")
	if rangeLog["ok"] != true || fmt.Sprint(rangeLog["range"]) != "HEAD~5..HEAD" ||
		rangeLog["commit_count"].(float64) != 5 || len(rangeCommits) != 5 ||
		rangeCommits[0]["subject"] != "commit 30" || rangeCommits[4]["subject"] != "commit 26" {
		t.Fatalf("range log mismatch: %v", rangeLog)
	}

	// Show patch opens read-only from one-line full_hash.
	oneFirst := oneCommits[0]
	show := vcRead(t, svc, ioc, map[string]any{"id": "log-show", "op": "vc", "action": "show",
		"commit": fmt.Sprint(oneFirst["full_hash"])})
	if show["ok"] != true || show["action"] != "show" || show["scope"] != "commit" ||
		!strings.Contains(strings.Join(vcLines(t, show), "\n"), "line 30") {
		t.Fatalf("show from log commit mismatch: %v", show)
	}
	if svc.seq != before || ioc.eventCount() != eventsBefore || len(svc.vcJobs) != 0 {
		t.Fatalf("vc log reads mutated seq/events/jobs")
	}

	// Search term must never be echoed in response or errors; remote URL never leaks.
	for _, r := range []map[string]any{search, searchOne, noHit} {
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), pickaxeTerm) || strings.Contains(string(raw), "SECRET_REMOTE_TERM") ||
			strings.Contains(string(raw), "https://") {
			t.Fatalf("search log response leaked input: %s", raw)
		}
	}
	fullRaw, _ := json.Marshal(full)
	if strings.Contains(string(fullRaw), "SECRET_REMOTE_TERM") ||
		strings.Contains(string(fullRaw), "https://") {
		t.Fatalf("full log response leaked remote/path: %s", fullRaw[:400])
	}
	if strings.Contains(string(fullRaw), pickaxeTerm) {
		t.Fatalf("non-search log response leaked pickaxe term")
	}

	// Invalid log requests reject synchronously without echoing search/range.
	for i, req := range []map[string]any{
		{"op": "vc", "action": "log", "format": "oneline"},
		{"op": "vc", "action": "log", "format": 5},
		{"op": "vc", "action": "diff", "format": "full"},
		{"op": "vc", "action": "log", "search": ""},
		{"op": "vc", "action": "log", "search": "   "},
		{"op": "vc", "action": "log", "search": strings.Repeat("x", vcMaxSearchBytes+1)},
		{"op": "vc", "action": "log", "search": "BADTERM_SECRET\x00x"},
		{"op": "vc", "action": "log", "search": "BADTERM_SECRET\nx"},
		{"op": "vc", "action": "status", "search": "BADTERM_SECRET"},
		{"op": "vc", "action": "log", "range": "HEAD.."},
		{"op": "vc", "action": "log", "range": "BADRANGE_A..b..c"},
		{"op": "vc", "action": "log", "range": "--BADRANGE"},
		{"op": "vc", "action": "log", "range": "BADRANGE space"},
		{"op": "vc", "action": "log", "range": strings.Repeat("a", vcMaxRangeBytes+1)},
		{"op": "vc", "action": "diff", "range": "BADRANGE~1..HEAD"},
		{"op": "vc", "action": "log", "limit": 0},
		{"op": "vc", "action": "log", "limit": vcMaxCommits + 1},
	} {
		req["id"] = fmt.Sprintf("log-bad-%d", i)
		res := vcImmediate(t, svc, ioc, req)
		if res["ok"] != false || res["code"] != "invalid_request" || res["no_mutation"] != true {
			t.Fatalf("invalid log request %d mismatch: %v", i, res)
		}
		raw, _ := json.Marshal(res)
		if strings.Contains(string(raw), "BADTERM_SECRET") || strings.Contains(string(raw), "BADRANGE") ||
			strings.Contains(string(raw), strings.Repeat("a", 20)) {
			t.Fatalf("invalid log error echoed input %d: %s", i, raw)
		}
	}

	// Large multiline body and long line caps: bounded body lines, marker.
	hugeBody := strings.Repeat("body line with SECRET_HUGE_BODY_TOKEN\n", 40)
	longLine := strings.Repeat("Z", 400)
	vcWrite(t, work, "f.txt", "line 30\nchanged again\n")
	vcGitRun(t, work, "commit", "-q", "-am", "commit 31 huge body", "-m", hugeBody+longLine)
	big := vcRead(t, svc, ioc, map[string]any{"id": "log-bigbody", "op": "vc", "action": "log"})
	bigCommits := vcMapList(t, big, "commits")
	last := bigCommits[0]
	if big["ok"] != true || big["commit_count"].(float64) != 31 || big["truncated"] != true ||
		last["body_truncated"] != true || len(last["body_lines"].([]any)) > vcMaxCommitBodyLines {
		t.Fatalf("large body log mismatch: truncated=%v body_trunc=%v", big["truncated"], last["body_truncated"])
	}
	bigLogLines := vcMapList(t, big, "log_lines")
	bigLines := vcLines(t, big)
	if len(bigLogLines) != len(bigLines) || len(bigLines) > vcMaxLogLines ||
		int(big["output_bytes"].(float64)) > vcMaxCommitBytes {
		t.Fatalf("large body log caps mismatch: lines=%d bytes=%v", len(bigLines), big["output_bytes"])
	}
	lastKind := fmt.Sprint(bigLogLines[len(bigLogLines)-1]["kind"])
	if lastKind != "truncated" || !strings.Contains(bigLines[len(bigLines)-1], "truncated") {
		t.Fatalf("large body missing truncation marker: tail=%v", bigLines[len(bigLines)-1])
	}
	for _, ln := range bigLines {
		if len(ln) > vcMaxLogLineBytes {
			t.Fatalf("log line over cap: %d", len(ln))
		}
	}

	// Unborn/empty repo supports format fields and no_head with empty arrays.
	empty := t.TempDir()
	vcGitRun(t, empty, "init", "-q", "-b", "main")
	emptySvc, emptyIoc := newShellTestService(t, empty, "edit")
	elog := vcRead(t, emptySvc, emptyIoc, map[string]any{"id": "elog", "op": "vc", "action": "log",
		"format": "one-line"})
	if elog["ok"] != true || elog["status"] != "no_head" || elog["no_head"] != true ||
		elog["format"] != "one-line" || elog["commit_count"].(float64) != 0 ||
		len(vcMapList(t, elog, "commits")) != 0 || len(vcMapList(t, elog, "log_lines")) != 0 {
		t.Fatalf("empty repo log format mismatch: %v", elog)
	}
}
