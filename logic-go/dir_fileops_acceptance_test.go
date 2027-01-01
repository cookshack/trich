package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

// In-process port of logic-go/dir-fileops-check.mjs (stage 46).
// Drives the service handler over a recording serviceIO with t.TempDir
// fixtures. Socket transport/token/quit cleanup assertions remain covered by
// stage 7 (socket-check.mjs) and the Go socket tests; every Dir
// chmod/touch/link assertion runs here.

func dfaWriteTree(t *testing.T, work, outside string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	files := []struct {
		path string
		text string
		mode os.FileMode
	}{
		{filepath.Join(work, "a.txt"), "alpha\n", 0644},
		{filepath.Join(work, "b.txt"), "bravo\n", 0600},
		{filepath.Join(work, "sub", "inner.txt"), "inner\n", 0644},
		{filepath.Join(outside, "secret.txt"), "OUTSIDE_SECRET_FILEOPS\n", 0600},
	}
	for _, f := range files {
		if err := os.WriteFile(f.path, []byte(f.text), f.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(f.path, f.mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(work, "sub"), 0750); err != nil {
		t.Fatal(err)
	}
	links := []struct {
		name   string
		target string
	}{
		{"escape-file", filepath.Join(outside, "secret.txt")},
		{"escape-dir", outside},
		{"dangle", filepath.Join("escape-dir", "new.txt")},
		{"chain", "dangle"},
		{"loop", "loop"},
		{"in-file", "a.txt"},
		{"in-dirlink", "sub"},
	}
	for _, l := range links {
		full := filepath.Join(work, l.name)
		_ = os.Remove(full)
		if err := os.Symlink(l.target, full); err != nil {
			t.Fatal(err)
		}
	}
}

func dfaSnapshotTree(t *testing.T, root string) string {
	t.Helper()
	var out []string
	var walk func(rel string)
	walk = func(rel string) {
		full := root
		if rel != "" {
			full = filepath.Join(root, rel)
		}
		entries, err := os.ReadDir(full)
		if err != nil {
			t.Fatal(err)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			r := e.Name()
			if rel != "" {
				r = rel + "/" + e.Name()
			}
			p := filepath.Join(root, r)
			st, err := os.Lstat(p)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case st.Mode()&os.ModeSymlink != 0:
				target, err := os.Readlink(p)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, r+"|l|"+target)
			case st.IsDir():
				out = append(out, r+"|d|"+fmt.Sprintf("%o", dfaUnixMode(st)))
				walk(r)
			case st.Mode().IsRegular():
				data, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				quoted, _ := json.Marshal(string(data))
				out = append(out, fmt.Sprintf("%s|f|%o|%s", r, dfaUnixMode(st), string(quoted)))
			default:
				out = append(out, r+"|o|"+fmt.Sprintf("%o", dfaUnixMode(st)))
			}
		}
	}
	walk("")
	return strings.Join(out, "\n")
}

func dfaUnixMode(st os.FileInfo) uint32 {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint32(sys.Mode) & 07777
	}
	return uint32(st.Mode().Perm())
}

func dfaModePerm(st os.FileInfo) uint32 {
	return uint32(st.Mode().Perm())
}

func dfaListingOf(t *testing.T, r map[string]any, viewID string) map[string]any {
	t.Helper()
	views, _ := r["view"].(map[string]any)["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v != nil && v["id"] == viewID {
			listing, _ := v["listing"].(map[string]any)
			if listing == nil {
				t.Fatalf("missing listing in view %s", viewID)
			}
			return listing
		}
	}
	t.Fatalf("missing listing in view %s", viewID)
	return nil
}

func dfaRowIndexOf(t *testing.T, r map[string]any, viewID, name string) int {
	t.Helper()
	view, _ := r["view"].(map[string]any)
	views, _ := view["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v == nil || v["id"] != viewID {
			continue
		}
		rows, _ := v["rows"].([]any)
		for i, rr := range rows {
			row, _ := rr.(map[string]any)
			cells, _ := row["cells"].([]any)
			if len(cells) > 0 {
				cell, _ := cells[0].(map[string]any)
				if cell != nil && cell["text"] == name {
					return i
				}
			}
		}
		return -1
	}
	t.Fatalf("missing rows in view %s", viewID)
	return -1
}

func dfaOpenService(t *testing.T, work, role, token string, dirWatchMs int) (*contextService, *revealCaptureIO, map[string]any) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-dir-fileops-acceptance", role, 8)
	svc.dirWatchIntervalMs = dirWatchMs
	svc.fileWatchIntervalMs = 0
	if token != "" {
		svc.authToken = token
	}
	t.Cleanup(func() { svc.closeAsync() })
	hello := map[string]any{
		"v": 1, "id": "h", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	}
	if token != "" {
		hello["token"] = token
	}
	line, err := json.Marshal(hello)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	r := ioc.lastResponse(t)
	if r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc, r
}

type dfaSession struct {
	t   *testing.T
	svc *contextService
	ioc *revealCaptureIO
}

func (s *dfaSession) req(req map[string]any) map[string]any {
	s.t.Helper()
	base := map[string]any{"v": 1}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		s.t.Fatal(err)
	}
	s.svc.handleLine(string(line))
	return s.ioc.lastResponse(s.t)
}

func dfaSeqOf(r map[string]any) int {
	if n, ok := r["seq"].(float64); ok {
		return int(n)
	}
	return 0
}

func dfaWaitEventSeq(t *testing.T, ioc *revealCaptureIO, seq int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		ioc.mu.Lock()
		found := false
		for _, raw := range ioc.events {
			var ev map[string]any
			if err := json.Unmarshal(raw, &ev); err != nil {
				continue
			}
			if n, ok := ev["seq"].(float64); ok && int(n) == seq {
				found = true
				break
			}
		}
		ioc.mu.Unlock()
		if found {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for publish event seq=%d", seq)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func dfaAllText(ioc *revealCaptureIO) string {
	ioc.mu.Lock()
	defer ioc.mu.Unlock()
	var b strings.Builder
	for _, line := range ioc.responses {
		b.Write(line)
		b.WriteByte('\n')
	}
	for _, line := range ioc.events {
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func TestDirFileOpsAcceptanceStdioChmodTouchLink(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	dfaWriteTree(t, work, outside)

	const secretToken = "DIR_FILEOPS_FAKE_SECRET_TOKEN_7b2c"
	svc, ioc, hello := dfaOpenService(t, work, "command", secretToken, 50)
	s := &dfaSession{t: t, svc: svc, ioc: ioc}
	seq := dfaSeqOf(hello)

	r := s.req(map[string]any{"id": "od", "op": "open-dir", "base": "workspace", "path": ".", "base_seq": seq})
	if r["ok"] != true || r["view_id"] == nil {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "st0", "op": "lifecycle", "action": "status"})
	if r["ok"] != true {
		t.Fatalf("status failed: %v", r)
	}
	dw, _ := r["dir_watch"].(map[string]any)
	if dw == nil || dw["enabled"] != true || dw["watched"] != float64(1) {
		t.Fatalf("status dir_watch mismatch: %v", r["dir_watch"])
	}
	r = s.req(map[string]any{"id": "s0", "op": "state"})
	state0, _ := r["state"].(string)
	frame0, _ := r["frame"].(string)
	r = s.req(map[string]any{"id": "sub", "op": "subscribe", "base_seq": seq, "since_seq": seq})
	if r["ok"] != true || r["subscriber"] == nil {
		t.Fatalf("subscribe failed: %v", r)
	}
	expectErr := func(id string, fields map[string]any, code string) {
		t.Helper()
		beforeSeq := seq
		req := map[string]any{"id": id, "op": "dir", "base_seq": seq}
		for k, v := range fields {
			req[k] = v
		}
		res := s.req(req)
		if res["ok"] != false || res["code"] != code {
			t.Fatalf("%s want code %s got %v", id, code, res)
		}
		if got := dfaSeqOf(res); got != beforeSeq {
			t.Fatalf("%s error bumped seq want %d got %d", id, beforeSeq, got)
		}
	}

	// chmod octal + symbolic + in-workspace symlink target.
	r = s.req(map[string]any{"id": "chmod-oct", "op": "dir", "action": "chmod",
		"path": "a.txt", "mode": "0600", "base_seq": seq})
	lst := dfaListingOf(t, r, dirID)
	sel, _ := lst["selection"].(map[string]any)
	if r["ok"] != true || r["target"] != "a.txt" || r["mode"] != "0600" ||
		dfaSeqOf(r) != seq+1 || dfaModePerm(dfaMustStat(t, filepath.Join(work, "a.txt"))) != 0600 ||
		sel == nil || sel["path"] != "a.txt" {
		t.Fatalf("chmod octal mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	dfaWaitEventSeq(t, ioc, seq)
	r = s.req(map[string]any{"id": "chmod-sym", "op": "dir", "action": "chmod",
		"path": "a.txt", "mode": "u+x,g-w,o-r", "base_seq": seq})
	if r["ok"] != true || r["mode"] != "0700" ||
		dfaModePerm(dfaMustStat(t, filepath.Join(work, "a.txt"))) != 0700 {
		t.Fatalf("chmod symbolic mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "chmod-dir", "op": "dir", "action": "chmod",
		"path": "sub", "mode": "0750", "base_seq": seq})
	if r["ok"] != true || r["mode"] != "0750" ||
		dfaModePerm(dfaMustStat(t, filepath.Join(work, "sub"))) != 0750 {
		t.Fatalf("chmod dir mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "chmod-link", "op": "dir", "action": "chmod",
		"path": "in-file", "mode": "0640", "base_seq": seq})
	li, _ := os.Lstat(filepath.Join(work, "in-file"))
	if r["ok"] != true || r["mode"] != "0640" ||
		dfaModePerm(dfaMustStat(t, filepath.Join(work, "a.txt"))) != 0640 ||
		li == nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("chmod in-workspace symlink mismatch: %v", r)
	}
	seq = dfaSeqOf(r)

	// touch existing file, directory, and in-workspace symlink target.
	oldTimes := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{filepath.Join(work, "a.txt"), filepath.Join(work, "sub")} {
		if err := os.Chtimes(p, oldTimes, oldTimes); err != nil {
			t.Fatal(err)
		}
	}
	contentBefore, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	modeBefore := dfaModePerm(dfaMustStat(t, filepath.Join(work, "a.txt")))
	r = s.req(map[string]any{"id": "touch", "op": "dir", "action": "touch", "path": "a.txt", "base_seq": seq})
	st := dfaMustStat(t, filepath.Join(work, "a.txt"))
	afterContent, _ := os.ReadFile(filepath.Join(work, "a.txt"))
	if r["ok"] != true || r["target"] != "a.txt" || dfaSeqOf(r) != seq+1 ||
		time.Since(st.ModTime()) >= time.Minute || string(afterContent) != string(contentBefore) ||
		dfaModePerm(st) != modeBefore {
		t.Fatalf("touch mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	if err := os.Chtimes(filepath.Join(work, "sub"), oldTimes, oldTimes); err != nil {
		t.Fatal(err)
	}
	r = s.req(map[string]any{"id": "touch-dir", "op": "dir", "action": "touch", "path": "sub", "base_seq": seq})
	if r["ok"] != true || time.Since(dfaMustStat(t, filepath.Join(work, "sub")).ModTime()) >= time.Minute {
		t.Fatalf("touch dir mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	if err := os.Chtimes(filepath.Join(work, "a.txt"), oldTimes, oldTimes); err != nil {
		t.Fatal(err)
	}
	r = s.req(map[string]any{"id": "touch-link", "op": "dir", "action": "touch", "path": "in-file", "base_seq": seq})
	if r["ok"] != true || time.Since(dfaMustStat(t, filepath.Join(work, "a.txt")).ModTime()) >= time.Minute {
		t.Fatalf("touch symlink target mismatch: %v", r)
	}
	seq = dfaSeqOf(r)

	// link creation (simple, nested relative target, from/to alias, selected
	// target, and confined dangling target).
	r = s.req(map[string]any{"id": "link", "op": "dir", "action": "link",
		"target": "a.txt", "to": "linked.txt", "base_seq": seq})
	target, _ := os.Readlink(filepath.Join(work, "linked.txt"))
	linkedContent, _ := os.ReadFile(filepath.Join(work, "linked.txt"))
	if r["ok"] != true || r["target"] != "linked.txt" || r["link_target"] != "a.txt" ||
		dfaSeqOf(r) != seq+1 || target != "a.txt" || string(linkedContent) != string(contentBefore) {
		t.Fatalf("link mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "link-nested", "op": "dir", "action": "link",
		"target": "a.txt", "to": "sub/alink.txt", "base_seq": seq})
	nestedTarget, _ := os.Readlink(filepath.Join(work, "sub", "alink.txt"))
	nestedContent, _ := os.ReadFile(filepath.Join(work, "sub", "alink.txt"))
	if r["ok"] != true || nestedTarget != "../a.txt" || string(nestedContent) != string(contentBefore) {
		t.Fatalf("nested link mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "link-alias", "op": "dir", "action": "link",
		"from": "a.txt", "to": "alias.txt", "base_seq": seq})
	aliasTarget, _ := os.Readlink(filepath.Join(work, "alias.txt"))
	if r["ok"] != true || r["link_target"] != "a.txt" || aliasTarget != "a.txt" {
		t.Fatalf("from/to link mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "link-dangle-ok", "op": "dir", "action": "link",
		"target": "missing-target.txt", "to": "dangling.txt", "base_seq": seq})
	dangleLi, _ := os.Lstat(filepath.Join(work, "dangling.txt"))
	dangleTarget, _ := os.Readlink(filepath.Join(work, "dangling.txt"))
	_, dangleStatErr := os.Stat(filepath.Join(work, "dangling.txt"))
	if r["ok"] != true || dangleLi == nil || dangleLi.Mode()&os.ModeSymlink == 0 ||
		dangleTarget != "missing-target.txt" || dangleStatErr == nil {
		t.Fatalf("confined dangling link mismatch: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "view-sel", "op": "view"})
	bidx := dfaRowIndexOf(t, r, dirID, "b.txt")
	if bidx < 0 {
		t.Fatalf("b.txt row missing")
	}
	r = s.req(map[string]any{"id": "sel-b", "op": "dir", "action": "select",
		"index": bidx, "base_seq": seq})
	if r["ok"] != true {
		t.Fatalf("select b.txt failed: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "link-selected", "op": "dir", "action": "link",
		"path": "from-selected.txt", "base_seq": seq})
	selectedTarget, _ := os.Readlink(filepath.Join(work, "from-selected.txt"))
	if r["ok"] != true || r["link_target"] != "b.txt" || selectedTarget != "b.txt" {
		t.Fatalf("selected link mismatch: %v", r)
	}
	seq = dfaSeqOf(r)

	// Error paths: mode/path validation, OS-denied/missing inputs, control
	// values, and stale base_seq; OS-permitted outside paths are attempted.
	expectErr("chmod-bad-mode", map[string]any{"action": "chmod", "path": "a.txt", "mode": "u+q"}, "invalid_request")
	expectErr("chmod-bad-octal", map[string]any{"action": "chmod", "path": "a.txt", "mode": "088"}, "invalid_request")
	expectErr("chmod-ctrl-mode", map[string]any{"action": "chmod", "path": "a.txt", "mode": "u+x," + secretToken + "\u0000"}, "invalid_request")
	expectErr("chmod-missing-mode", map[string]any{"action": "chmod", "path": "a.txt"}, "invalid_request")
	expectErr("chmod-missing-path", map[string]any{"action": "chmod", "path": "missing.txt", "mode": "0777"}, "not_found")
	expectErr("chmod-dangle", map[string]any{"action": "chmod", "path": "dangle", "mode": "0777"}, "not_found")
	expectErr("chmod-loop", map[string]any{"action": "chmod", "path": "loop", "mode": "0777"}, "event_failed")
	expectErr("chmod-root", map[string]any{"action": "chmod", "path": ".", "mode": "0777"}, "invalid_path")
	expectErr("touch-missing", map[string]any{"action": "touch", "path": "missing.txt"}, "not_found")
	expectErr("touch-dangle", map[string]any{"action": "touch", "path": "dangle"}, "not_found")
	expectErr("touch-loop", map[string]any{"action": "touch", "path": "loop"}, "event_failed")
	expectErr("touch-ctrl", map[string]any{"action": "touch", "path": "bad\u0000" + secretToken}, "invalid_path")
	expectErr("touch-root", map[string]any{"action": "touch", "path": "."}, "invalid_path")
	expectErr("link-exists", map[string]any{"action": "link", "target": "a.txt", "to": "b.txt"}, "already_exists")
	expectErr("link-self", map[string]any{"action": "link", "target": "a.txt", "to": "a.txt"}, "already_exists")
	expectErr("link-exists-dangling", map[string]any{"action": "link", "target": "a.txt", "to": "dangling.txt"}, "already_exists")
	expectErr("link-dest-dangle", map[string]any{"action": "link", "target": "a.txt", "to": "dangle"}, "already_exists")
	expectErr("link-dest-ctrl", map[string]any{"action": "link", "target": "a.txt", "to": "bad\n" + secretToken}, "invalid_path")
	expectErr("link-dest-missing-parent", map[string]any{"action": "link", "target": "a.txt", "to": "nodir/x10.txt"}, "not_found")
	expectErr("link-target-missing-parent", map[string]any{"action": "link", "target": "nodir/target", "to": "x11.txt"}, "not_found")
	expectErr("link-no-dest", map[string]any{"action": "link", "target": "a.txt"}, "invalid_request")
	expectErr("link-empty-dest", map[string]any{"action": "link", "path": ""}, "invalid_request")

	expectOk := func(id string, fields map[string]any) map[string]any {
		t.Helper()
		before := seq
		req := map[string]any{"id": id, "op": "dir", "base_seq": seq}
		for k, v := range fields {
			req[k] = v
		}
		res := s.req(req)
		if res["ok"] != true || dfaSeqOf(res) != before+1 {
			t.Fatalf("%s failed: %v", id, res)
		}
		seq = dfaSeqOf(res)
		return res
	}

	// Positive outside-workspace path attempts for chmod/touch/link.
	if err := os.Chtimes(filepath.Join(outside, "secret.txt"), oldTimes, oldTimes); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id   string
		path string
	}{
		{"chmod-escape-file", "escape-file"},
		{"chmod-escape-dir", "escape-dir/secret.txt"},
		{"chmod-traversal", "../outside/secret.txt"},
		{"chmod-absolute", filepath.Join(outside, "secret.txt")},
	} {
		r = expectOk(tc.id, map[string]any{"action": "chmod", "path": tc.path, "mode": "0755"})
		if r["mode"] != "0755" {
			t.Fatalf("%s mode mismatch: %v", tc.id, r)
		}
	}
	if dfaModePerm(dfaMustStat(t, filepath.Join(outside, "secret.txt"))) != 0755 {
		t.Fatal("chmod outside target mode not updated")
	}
	for _, tc := range []struct {
		id   string
		path string
	}{
		{"touch-escape", "escape-file"},
		{"touch-escape-dir", "escape-dir/secret.txt"},
		{"touch-traversal", "../outside/secret.txt"},
		{"touch-absolute", filepath.Join(outside, "secret.txt")},
	} {
		expectOk(tc.id, map[string]any{"action": "touch", "path": tc.path})
	}
	if time.Since(dfaMustStat(t, filepath.Join(outside, "secret.txt")).ModTime()) >= time.Minute {
		t.Fatal("touch outside target mtime not updated")
	}
	for _, tc := range []struct {
		id       string
		target   string
		to       string
		expected string
	}{
		{"link-target-escape", "escape-file", "x1.txt", filepath.Join(work, "x1.txt")},
		{"link-target-escape-dir", "escape-dir/secret.txt", "x2.txt", filepath.Join(outside, "x2.txt")},
		{"link-target-dangle", "dangle", "x3.txt", filepath.Join(work, "x3.txt")},
		{"link-target-loop", "loop", "x4.txt", filepath.Join(work, "x4.txt")},
		{"link-target-traversal", "../outside/secret.txt", "x5.txt", filepath.Join(outside, "x5.txt")},
		{"link-target-absolute", filepath.Join(outside, "secret.txt"), "x6.txt", filepath.Join(outside, "x6.txt")},
	} {
		r = expectOk(tc.id, map[string]any{"action": "link", "target": tc.target, "to": tc.to})
		li, err := os.Lstat(tc.expected)
		if err != nil || li.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s symlink missing: %v err=%v", tc.id, r, err)
		}
	}
	for _, name := range []string{"x5.txt", "x6.txt"} {
		data, err := os.ReadFile(filepath.Join(outside, name))
		if err != nil || string(data) != "OUTSIDE_SECRET_FILEOPS\n" {
			t.Fatalf("outside-target symlink %s content mismatch: %q err=%v", name, string(data), err)
		}
	}
	for _, tc := range []struct {
		id       string
		to       string
		dest     string
		relative bool
	}{
		{"link-dest-escape", "escape-dir/x7.txt", filepath.Join(outside, "x7.txt"), true},
		{"link-dest-traversal", "../outside/x8.txt", filepath.Join(outside, "x8.txt"), false},
		{"link-dest-absolute", filepath.Join(outside, "x9.txt"), filepath.Join(outside, "x9.txt"), false},
	} {
		r = expectOk(tc.id, map[string]any{"action": "link", "target": "a.txt", "to": tc.to})
		li, err := os.Lstat(tc.dest)
		if err != nil || li.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s outside destination symlink missing: %v err=%v", tc.id, r, err)
		}
		if tc.relative {
			target, _ := os.Readlink(tc.dest)
			if target != "../a.txt" {
				t.Fatalf("%s lexical relative destination target mismatch: %q", tc.id, target)
			}
		} else {
			data, err := os.ReadFile(tc.dest)
			if err != nil || string(data) != "alpha\n" {
				t.Fatalf("%s outside destination link mismatch: %q err=%v", tc.id, string(data), err)
			}
		}
	}

	beforeStaleSeq := seq
	beforeMode := dfaModePerm(dfaMustStat(t, filepath.Join(work, "a.txt")))
	beforeMtime := dfaMustStat(t, filepath.Join(work, "a.txt")).ModTime()
	r = s.req(map[string]any{"id": "stale-chmod", "op": "dir", "action": "chmod",
		"path": "a.txt", "mode": "0777", "base_seq": seq - 1})
	if r["ok"] != false || r["code"] != "conflict" || dfaSeqOf(r) != beforeStaleSeq ||
		dfaModePerm(dfaMustStat(t, filepath.Join(work, "a.txt"))) != beforeMode {
		t.Fatalf("stale chmod mismatch: %v", r)
	}
	r = s.req(map[string]any{"id": "stale-touch", "op": "dir", "action": "touch",
		"path": "a.txt", "base_seq": seq - 1})
	if r["ok"] != false || r["code"] != "conflict" || dfaSeqOf(r) != beforeStaleSeq ||
		!dfaMustStat(t, filepath.Join(work, "a.txt")).ModTime().Equal(beforeMtime) {
		t.Fatalf("stale touch mismatch: %v", r)
	}
	r = s.req(map[string]any{"id": "stale-link", "op": "dir", "action": "link",
		"target": "a.txt", "to": "stale-link.txt", "base_seq": seq - 1})
	if r["ok"] != false || r["code"] != "conflict" || dfaSeqOf(r) != beforeStaleSeq {
		t.Fatalf("stale link mismatch: %v", r)
	}
	if _, err := os.Lstat(filepath.Join(work, "stale-link.txt")); err == nil {
		t.Fatalf("stale link created symlink")
	}

	// Outside target reflects the attempted chmod/touch; content/token not echoed.
	if dfaModePerm(dfaMustStat(t, filepath.Join(outside, "secret.txt"))) != 0755 {
		t.Fatal("outside secret mode changed unexpectedly")
	}
	secretData, err := os.ReadFile(filepath.Join(outside, "secret.txt"))
	if err != nil || string(secretData) != "OUTSIDE_SECRET_FILEOPS\n" {
		t.Fatalf("outside secret content changed: %q err=%v", string(secretData), err)
	}
	allRaw := dfaAllText(ioc) + "\n" + vaMustJSON(t, hello)
	if strings.Contains(allRaw, secretToken) {
		t.Fatal("secret token echoed in events/hello")
	}
	if strings.Contains(allRaw, "OUTSIDE_SECRET_FILEOPS") {
		t.Fatal("outside secret content leaked")
	}

	// Watcher baseline after the action refresh stays quiet; status remains.
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing root dir record")
	}
	watchState := svc.dirWatchWorker.ensureViewState(rec.ID, rec.Dir.Path, rec.Dir.watchGen)
	full, complete := computeDirWatchFullScanFilterEx(work, rec.Dir.Path, nil, nil,
		rec.Dir.ShowHidden, rec.Dir.ShowBackups)
	if complete == false {
		t.Fatal("quiet full scan incomplete")
	}
	imm := computeDirWatchImmediateFilterEx(work, rec.Dir.Path, nil, nil,
		rec.Dir.ShowHidden, rec.Dir.ShowBackups)
	res := dirWatchResult{
		job: dirWatchJob{
			workRoot: work, recID: rec.ID, path: rec.Dir.Path,
			gen: rec.Dir.watchGen, wantRoot: rec.Dir.watchSig == "",
			showHidden: rec.Dir.ShowHidden, showBackups: rec.Dir.ShowBackups,
		},
		sig: full.sig, topHashes: full.topHashes, entries: full.entries,
		imm: imm, rootEntries: imm.entries, rootOK: true,
		started: time.Now(), duration: time.Millisecond,
	}
	if svc.applyDirWatchFullResult(rec, watchState, res) {
		t.Fatal("watcher baseline reported duplicate change after action refresh")
	}
	dfaWaitEventSeq(t, ioc, seq)
	quietEvents := ioc.eventCount()
	r = s.req(map[string]any{"id": "quiet-view", "op": "view"})
	if dfaSeqOf(r) != seq || ioc.eventCount() != quietEvents {
		t.Fatalf("watcher emitted duplicate event after action refresh: seq=%d want=%d events=%d want=%d",
			dfaSeqOf(r), seq, ioc.eventCount(), quietEvents)
	}
	r = s.req(map[string]any{"id": "st1", "op": "lifecycle", "action": "status"})
	dw, _ = r["dir_watch"].(map[string]any)
	if r["ok"] != true || dw == nil || dw["watched"] != float64(1) || dw["enabled"] != true {
		t.Fatalf("watcher status changed after ops: %v", r["dir_watch"])
	}
	r = s.req(map[string]any{"id": "s1", "op": "state"})
	if r["state"] != state0 || r["frame"] != frame0 || dfaSeqOf(r) != seq {
		t.Fatalf("canonical state/frame/seq changed by dir file ops: seq=%d want=%d", dfaSeqOf(r), seq)
	}

	// Error responses never echo the secret sentinel/token.
	maybe := s.req(map[string]any{"id": "echo-probe", "op": "dir", "action": "chmod",
		"path": "a.txt", "mode": "u+x," + secretToken + "\u0000", "base_seq": seq})
	raw, _ := json.Marshal(maybe)
	if maybe["ok"] != false || strings.Contains(string(raw), secretToken) {
		t.Fatalf("error response echoed secret sentinel: %s", raw)
	}

	// Read-only role denial, no mutation/seq bump.
	beforeWork := dfaSnapshotTree(t, work)
	beforeOutside := dfaSnapshotTree(t, outside)
	roSvc, roIOC, roHello := dfaOpenService(t, work, "read-only", "", 0)
	ro := &dfaSession{t: t, svc: roSvc, ioc: roIOC}
	seq0 := dfaSeqOf(roHello)
	for _, tc := range []struct {
		id     string
		fields map[string]any
	}{
		{"ro-chmod", map[string]any{"action": "chmod", "path": "a.txt", "mode": "0777"}},
		{"ro-touch", map[string]any{"action": "touch", "path": "a.txt"}},
		{"ro-link", map[string]any{"action": "link", "target": "a.txt", "to": "ro-link.txt"}},
	} {
		req := map[string]any{"id": tc.id, "op": "dir"}
		for k, v := range tc.fields {
			req[k] = v
		}
		rr := ro.req(req)
		if rr["ok"] != false || rr["code"] != "capability_denied" || dfaSeqOf(rr) != seq0 {
			t.Fatalf("%s read-only denial mismatch: %v", tc.id, rr)
		}
	}
	if dfaSnapshotTree(t, work) != beforeWork || dfaSnapshotTree(t, outside) != beforeOutside {
		t.Fatal("read-only denial mutated tree")
	}
}

func dfaMustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// TestDirFileOpsAcceptanceSocketOpSemantics covers the Dir op assertions from
// the script's socket phase over the same handler (transport auth/quit runtime
// cleanup stays covered by stage 7).
func TestDirFileOpsAcceptanceSocketOpSemantics(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work-sock")
	outside := filepath.Join(root, "outside-sock")
	dfaWriteTree(t, work, outside)
	const token = "DIR_FILEOPS_SOCKET_TOKEN_9c4e"
	svc, ioc, hello := dfaOpenService(t, work, "command", token, 0)
	s := &dfaSession{t: t, svc: svc, ioc: ioc}
	seq := dfaSeqOf(hello)

	r := s.req(map[string]any{"id": "od", "op": "open-dir", "base": "workspace", "path": ".", "base_seq": seq})
	if r["ok"] != true || r["view_id"] == nil {
		t.Fatalf("socket open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "c", "op": "dir", "action": "chmod", "path": "a.txt", "mode": "0640", "base_seq": seq})
	if r["ok"] != true || r["mode"] != "0640" || dfaSeqOf(r) != seq+1 {
		t.Fatalf("socket chmod failed: %v", r)
	}
	seq = dfaSeqOf(r)
	r = s.req(map[string]any{"id": "t", "op": "dir", "action": "touch", "path": "a.txt", "base_seq": seq})
	if r["ok"] != true || dfaSeqOf(r) != seq+1 {
		t.Fatalf("socket touch failed: %v", r)
	}
	seq = dfaSeqOf(r)
	linkRes := s.req(map[string]any{"id": "l", "op": "dir", "action": "link",
		"target": "a.txt", "to": "sock-link.txt", "base_seq": seq})
	if linkRes["ok"] != true || linkRes["link_target"] != "a.txt" || dfaSeqOf(linkRes) != seq+1 {
		t.Fatalf("socket link failed: %v", linkRes)
	}
	seq = dfaSeqOf(linkRes)
	r = s.req(map[string]any{"id": "ro-check", "op": "dir", "action": "chmod",
		"path": "a.txt", "mode": "u+q", "base_seq": seq})
	if r["ok"] != false || r["code"] != "invalid_request" || dfaSeqOf(r) != seq {
		t.Fatalf("socket invalid mode mismatch: %v", r)
	}
	r = s.req(map[string]any{"id": "st", "op": "lifecycle", "action": "status"})
	if r["ok"] != true {
		t.Fatalf("socket status failed: %v", r)
	}
	all := dfaAllText(ioc) + "\n" + vaMustJSON(t, hello)
	if strings.Contains(all, token) {
		t.Fatal("capability token leaked in output/events")
	}
	if strings.Contains(all, "OUTSIDE_SECRET_FILEOPS") {
		t.Fatal("outside secret leaked in output")
	}
	listing := dfaListingOf(t, linkRes, dirID)
	entries, _ := listing["entries"].([]any)
	var le map[string]any
	for _, raw := range entries {
		e, _ := raw.(map[string]any)
		if e != nil && e["name"] == "sock-link.txt" {
			le = e
		}
	}
	if le == nil {
		t.Fatalf("socket link not listed")
	}
	mode, _ := le["mode"].(float64)
	if le["link_target"] != "a.txt" || le["link_broken"] == true || (uint32(mode)&0170000) != 0120000 {
		t.Fatalf("socket link metadata mismatch: %v", le)
	}
}
