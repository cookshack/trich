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

func TestVCStatusConflictedDeletedRenamed(t *testing.T) {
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
