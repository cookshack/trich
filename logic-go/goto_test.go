package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (c *revealCaptureIO) allText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var b strings.Builder
	for _, r := range c.responses {
		b.Write(r)
		b.WriteByte('\n')
	}
	for _, e := range c.events {
		b.Write(e)
		b.WriteByte('\n')
	}
	return b.String()
}

func gotoTestService(t *testing.T, work string) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-goto", "edit", 8)
	svc.dirWatchIntervalMs = 0
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func gotoSend(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["base"] == nil {
		// Legacy symbol tests use workspace-relative fixtures/origin paths as
		// before todo 106; per-buffer current-dir defaults are covered by the
		// dedicated current-dir tests.
		cp := make(map[string]any, len(req)+1)
		for k, v := range req {
			cp[k] = v
		}
		cp["base"] = "workspace"
		req = cp
	}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(body))
	return ioc.lastResponse(t)
}

func gotoWriteFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func gotoListing(t *testing.T, r map[string]any, viewID string) map[string]any {
	t.Helper()
	view, _ := r["view"].(map[string]any)
	if view == nil {
		t.Fatalf("response missing view: %v", r)
	}
	views, _ := view["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v != nil && v["id"] == viewID {
			listing, _ := v["listing"].(map[string]any)
			if listing == nil {
				t.Fatalf("view %s missing listing: %v", viewID, v)
			}
			return listing
		}
	}
	t.Fatalf("view %s missing from response", viewID)
	return nil
}

func gotoEntryIndex(t *testing.T, listing map[string]any, name string, offset int) int {
	t.Helper()
	entries, _ := listing["entries"].([]any)
	for i, raw := range entries {
		e, _ := raw.(map[string]any)
		if e != nil && e["name"] == name {
			return i + offset
		}
	}
	t.Fatalf("entry %q missing from listing: %v", name, listing)
	return -1
}

func TestGotoHomeOrdinaryDirBrowseOpenSave(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	home := filepath.Join(root, "home")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{work, filepath.Join(home, "sub"), outside} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	gotoWriteFile(t, filepath.Join(work, "w.txt"), "work\n")
	gotoWriteFile(t, filepath.Join(home, "homefile.txt"), "home\n")
	gotoWriteFile(t, filepath.Join(home, "sub", "child.txt"), "child\n")
	gotoWriteFile(t, filepath.Join(outside, "secret.txt"), "OUTSIDE_SECRET\n")
	if err := os.Symlink(outside, filepath.Join(home, "link-out")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	homeAbs := dirCanonicalAbsPath(home)
	svc, ioc := gotoTestService(t, work)

	r := gotoSend(t, svc, ioc, map[string]any{"id": "gh", "op": "goto-home"})
	if r["ok"] != true || r["path"] != homeAbs {
		t.Fatalf("goto-home failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	listing := gotoListing(t, r, dirID)
	entries, _ := listing["entries"].([]any)
	names := []string{}
	for _, raw := range entries {
		e, _ := raw.(map[string]any)
		if e != nil {
			names = append(names, e["name"].(string))
		}
	}
	joined := strings.Join(names, ",")
	if strings.Contains(joined, "homefile.txt") == false ||
		strings.Contains(joined, "sub") == false {
		t.Fatalf("home listing missing entries: %v", names)
	}

	// Navigate into sub through the Dir protocol, then open child.txt.
	idx := gotoEntryIndex(t, listing, "sub", 0)
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "sel-sub", "op": "dir", "view": dirID, "action": "select", "index": idx,
	})
	if r["ok"] != true {
		t.Fatalf("select sub failed: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "open-sub", "op": "dir", "view": dirID, "action": "open",
	})
	if r["ok"] != true || r["path"] != homeAbs+"/sub" {
		t.Fatalf("navigate home/sub failed: %v", r)
	}
	subID, _ := r["view_id"].(string)
	subListing := gotoListing(t, r, subID)
	parentOffset := 0
	if parent, _ := subListing["parent"].(string); parent != "" && parent != "." {
		parentOffset = 1
	}
	childIdx := gotoEntryIndex(t, subListing, "child.txt", parentOffset)
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "sel-child", "op": "dir", "view": subID, "action": "select", "index": childIdx,
	})
	if r["ok"] != true {
		t.Fatalf("select child failed: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "open-child", "op": "dir", "view": subID, "action": "open",
	})
	if r["ok"] != true {
		t.Fatalf("open home child failed: %v", r)
	}
	b := curBuf(svc.core)
	if b == nil || b.Name != homeAbs+"/sub/child.txt" || b.Text != "child\n" {
		t.Fatalf("opened home buffer mismatch: %+v", b)
	}

	// Edit and save the opened home file.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "edit", "op": "apply", "event": []any{"type", "!"},
	})
	if r["ok"] != true {
		t.Fatalf("edit home buffer failed: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "save", "op": "save"})
	if r["ok"] != true {
		t.Fatalf("save home buffer failed: %v", r)
	}
	saved, err := os.ReadFile(filepath.Join(home, "sub", "child.txt"))
	if err != nil || string(saved) != "!child\n" {
		t.Fatalf("home save bytes = %q err=%v", string(saved), err)
	}

	// Ordinary absolute home buffers/views restore like any other path.
	rf := svc.buildRestoreFile()
	rfBytes, _ := json.Marshal(rf)
	if !strings.Contains(string(rfBytes), homeAbs) {
		t.Fatalf("restore did not persist ordinary home path: %s", string(rfBytes))
	}
	if len(rf.Buffers) != 1 || rf.Buffers[0].Name != homeAbs+"/sub/child.txt" {
		t.Fatalf("restore home buffers mismatch: %+v", rf.Buffers)
	}

	// Outside-home/outside-workspace path attempts are allowed with OS truth.
	outsideFile := filepath.Join(outside, "secret.txt")
	for _, req := range []map[string]any{
		{"id": "abs-dir", "op": "open-dir", "path": outside},
		{"id": "esc-dir", "op": "open-dir", "path": "../outside"},
		{"id": "abs-home-file", "op": "open-file", "path": filepath.Join(home, "sub", "child.txt")},
		{"id": "sym-file", "op": "open-file", "path": filepath.Join(home, "link-out", "secret.txt")},
		{"id": "link-dir", "op": "open-dir", "path": filepath.Join(home, "link-out")},
	} {
		r = gotoSend(t, svc, ioc, req)
		if r["ok"] != true {
			t.Fatalf("%v failed: %v", req["id"], r)
		}
	}
	if data, err := os.ReadFile(outsideFile); err != nil || string(data) != "OUTSIDE_SECRET\n" {
		t.Fatalf("outside file unavailable: %q err=%v", string(data), err)
	}
	seq := svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "abs-work", "op": "open-dir", "path": "/etc"})
	if r["ok"] != true || svc.seq != seq+1 {
		t.Fatalf("absolute outside open-dir failed: %v", r)
	}

	// @ paths are not magic aliases anymore.
	for _, req := range []map[string]any{
		{"id": "at-home", "op": "open-dir", "path": "@home"},
		{"id": "at-home-file", "op": "open-file", "path": "@home/sub/child.txt"},
		{"id": "at-samples", "op": "samples-open", "dir": "@samples"},
	} {
		seq = svc.seq
		r = gotoSend(t, svc, ioc, req)
		if r["ok"] != false || svc.seq != seq {
			t.Fatalf("literal @ path accepted: %v", r)
		}
	}
}

func TestGotoHomeRejectsInvalidHome(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	realHome := filepath.Join(root, "realhome")
	if err := os.MkdirAll(realHome, 0755); err != nil {
		t.Fatal(err)
	}
	linkHome := filepath.Join(root, "linkhome")
	if err := os.Symlink(realHome, linkHome); err != nil {
		t.Fatal(err)
	}
	fileHome := filepath.Join(root, "filehome")
	if err := os.WriteFile(fileHome, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		home string
		code string
	}{
		{"symlink", linkHome, "dir_symlink"},
		{"missing", filepath.Join(root, "missing"), "dir_missing"},
		{"notdir", fileHome, "dir_not_dir"},
		{"empty", "", "home_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", tc.home)
			svc, ioc := gotoTestService(t, work)
			seq := svc.seq
			r := gotoSend(t, svc, ioc, map[string]any{"id": "gh", "op": "goto-home"})
			if r["ok"] != false || r["code"] != tc.code {
				t.Fatalf("goto-home %s = %v, want code %s", tc.name, r, tc.code)
			}
			if svc.seq != seq {
				t.Fatalf("rejected home %s mutated state (seq %d->%d)",
					tc.name, seq, svc.seq)
			}
			if tc.home != "" && strings.Contains(ioc.allText(), tc.home) {
				t.Fatalf("rejected home %s leaked absolute path", tc.name)
			}
		})
	}
}

func TestGotoDefinitionTagsMjsAndClassic(t *testing.T) {
	work := t.TempDir()
	gotoWriteFile(t, filepath.Join(work, "TAGS.mjs"), `export let tags = [
{"_type": "tag", "name": "alpha", "path": "src/a.go", "pattern": "/^func alpha() {$/", "kind": "function"},
{"_type": "tag", "name": "divW", "path": "js/ed.mjs", "pattern": "/^export function divW$/", "kind": "function"},
{"_type": "tag", "name": "escapeMe", "path": "../outside/secret.txt", "pattern": "/^OUTSIDE_SECRET$/", "kind": "variable"},
]
`)
	gotoWriteFile(t, filepath.Join(work, "src", "a.go"), "package main\n\nfunc alpha() {\n}\n")
	gotoWriteFile(t, filepath.Join(work, "js", "ed.mjs"), "// header\nexport function divW\n")
	gotoWriteFile(t, filepath.Join(work, "use.txt"), "alpha\n")
	gotoWriteFile(t, filepath.Join(work, "use2.txt"), "Ed.divW\n")
	gotoWriteFile(t, filepath.Join(work, "use3.txt"), "notatag\n")
	gotoWriteFile(t, filepath.Join(work, "use4.txt"), "()\n")
	gotoWriteFile(t, filepath.Join(work, "use5.txt"), "escapeMe\n")
	outside := filepath.Join(filepath.Dir(work), "outside")
	gotoWriteFile(t, filepath.Join(outside, "secret.txt"), "OUTSIDE_SECRET\n")
	svc, ioc := gotoTestService(t, work)

	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "open-use", "op": "open-file", "path": "use.txt", "line": 1, "col": 1,
	})
	if r["ok"] != true {
		t.Fatalf("open use.txt failed: %v", r)
	}
	seq := svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def", "op": "goto-definition"})
	if r["ok"] != true || r["word"] != "alpha" || r["path"] != "src/a.go" ||
		r["line"].(float64) != 3 || r["col"].(float64) != 6 {
		t.Fatalf("goto-definition alpha = %v", r)
	}
	if svc.seq <= seq {
		t.Fatalf("goto-definition success did not bump seq")
	}
	b := curBuf(svc.core)
	if b == nil || b.Name != "src/a.go" {
		t.Fatalf("active buffer after goto-definition = %+v", b)
	}
	pl, pc := pointLineCol(b.Text, b.Point)
	if pl != 2 || pc != 5 {
		t.Fatalf("point line/col = %d/%d, want 2/5 (1-based line/col 3/6)", pl, pc)
	}
	if strings.Contains(ioc.allText(), work) ||
		strings.Contains(ioc.allText(), outside) {
		t.Fatalf("goto-definition leaked absolute path: %s", ioc.allText())
	}

	// Trich dotted-name heuristic Ed.divW resolves divW in js/ed.mjs.
	gotoSend(t, svc, ioc, map[string]any{
		"id": "open-use2", "op": "open-file", "path": "use2.txt", "line": 1, "col": 1,
	})
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def2", "op": "goto-definition"})
	if r["ok"] != true || r["word"] != "Ed.divW" || r["path"] != "js/ed.mjs" ||
		r["line"].(float64) != 2 {
		t.Fatalf("goto-definition Ed.divW = %v", r)
	}

	// Missing tag is a structured error with the Trich-like message and no seq.
	gotoSend(t, svc, ioc, map[string]any{
		"id": "open-use3", "op": "open-file", "path": "use3.txt", "line": 1, "col": 1,
	})
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def3", "op": "goto-definition"})
	if r["ok"] != false || r["code"] != "missing_tag" || r["word"] != "notatag" ||
		r["error"] != "Missing: notatag" {
		t.Fatalf("missing tag response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("missing tag changed seq")
	}

	// Empty identifier at point.
	gotoSend(t, svc, ioc, map[string]any{
		"id": "open-use4", "op": "open-file", "path": "use4.txt", "line": 1, "col": 1,
	})
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def4", "op": "goto-definition"})
	if r["ok"] != false || r["code"] != "no_word" || svc.seq != seq {
		t.Fatalf("no-word response = %v", r)
	}

	// Tag target outside the workspace is attempted and opened where OS permits.
	gotoSend(t, svc, ioc, map[string]any{
		"id": "open-use5", "op": "open-file", "path": "use5.txt", "line": 1, "col": 1,
	})
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def5", "op": "goto-definition"})
	if r["ok"] != true || r["path"] != "../outside/secret.txt" || svc.seq != seq+1 {
		t.Fatalf("outside tag target response = %v", r)
	}
	if b := curBuf(svc.core); b == nil || b.Name != "../outside/secret.txt" {
		t.Fatalf("outside tag target not opened: %+v", b)
	}

	// Dir/Code/non-editable target is rejected with no mutation.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "dir", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def-dir", "op": "goto-definition"})
	if r["ok"] != false || r["code"] != "not_editable" || svc.seq != seq {
		t.Fatalf("Dir goto-definition response = %v", r)
	}

	// Classic TAGS format (pattern and line-number commands).
	work2 := t.TempDir()
	gotoWriteFile(t, filepath.Join(work2, "TAGS"),
		"beta\tsrc/b.go\t/^func beta() {$/\tkind:function\n"+
			"gamma\tsrc/b.go\t4\tkind:function\n")
	gotoWriteFile(t, filepath.Join(work2, "src", "b.go"),
		"package main\n\nfunc beta() {\nfunc gamma() {\n")
	gotoWriteFile(t, filepath.Join(work2, "use.txt"), "beta\ngamma\n")
	svc2, ioc2 := gotoTestService(t, work2)
	gotoSend(t, svc2, ioc2, map[string]any{
		"id": "open-b", "op": "open-file", "path": "use.txt", "line": 1, "col": 1,
	})
	r = gotoSend(t, svc2, ioc2, map[string]any{"id": "def-b", "op": "goto-definition"})
	if r["ok"] != true || r["word"] != "beta" || r["path"] != "src/b.go" ||
		r["line"].(float64) != 3 {
		t.Fatalf("classic TAGS pattern lookup = %v", r)
	}
	// Move to gamma (line 2) and resolve the line-number ex command.
	gotoSend(t, svc2, ioc2, map[string]any{
		"id": "open-g", "op": "open-file", "path": "use.txt", "line": 2, "col": 1,
	})
	r = gotoSend(t, svc2, ioc2, map[string]any{"id": "def-g", "op": "goto-definition"})
	if r["ok"] != true || r["word"] != "gamma" || r["line"].(float64) != 4 {
		t.Fatalf("classic TAGS line-number lookup = %v", r)
	}

	// No tags file at all.
	work3 := t.TempDir()
	gotoWriteFile(t, filepath.Join(work3, "use.txt"), "alpha\n")
	svc3, ioc3 := gotoTestService(t, work3)
	gotoSend(t, svc3, ioc3, map[string]any{
		"id": "open-n", "op": "open-file", "path": "use.txt", "line": 1, "col": 1,
	})
	seq3 := svc3.seq
	r = gotoSend(t, svc3, ioc3, map[string]any{"id": "def-n", "op": "goto-definition"})
	if r["ok"] != false || r["code"] != "no_tags" || r["word"] != "alpha" ||
		svc3.seq != seq3 {
		t.Fatalf("no-tags response = %v", r)
	}
}
