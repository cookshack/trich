package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type revealCaptureIO struct {
	mu        sync.Mutex
	responses [][]byte
	events    [][]byte
}

func (c *revealCaptureIO) writeResponse(line []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.responses = append(c.responses, append([]byte(nil), line...))
	return nil
}

func (c *revealCaptureIO) writeEvent(line []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, append([]byte(nil), line...))
	return nil
}

func (c *revealCaptureIO) lastResponse(t *testing.T) map[string]any {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.responses) == 0 {
		t.Fatal("no response captured")
	}
	var out map[string]any
	if err := json.Unmarshal(c.responses[len(c.responses)-1], &out); err != nil {
		t.Fatalf("invalid response JSON: %v", err)
	}
	return out
}

func (c *revealCaptureIO) responseCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.responses)
}

func (c *revealCaptureIO) eventCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events)
}

func newRevealTestService(t *testing.T, work string) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-parent-reveal", "edit", 8)
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func revealReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, line string) map[string]any {
	t.Helper()
	var req map[string]any
	if err := json.Unmarshal([]byte(line), &req); err == nil && req != nil && req["base"] == nil {
		switch req["op"] {
		case "open-file", "open-dir", "save-as":
			// Legacy fixtures use workspace-relative paths as before todo 106;
			// dedicated current-dir tests exercise the per-buffer default.
			req["base"] = "workspace"
			if b, err := json.Marshal(req); err == nil {
				line = string(b)
			}
		}
	}
	svc.handleLine(line)
	return ioc.lastResponse(t)
}

func listingSelectionPath(t *testing.T, svc *contextService, path string) string {
	t.Helper()
	rec := svc.vm.byDirPath[path]
	if rec == nil || rec.Dir == nil {
		t.Fatalf("missing listing %q", path)
	}
	_, listing := buildDirSurface(rec.Dir)
	if listing.Selection == nil {
		return ""
	}
	return listing.Selection.Path
}

func TestOpenDirRevealSelectsAndScrolls(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "util.go"), []byte("package sub\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("notes\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(work, "splitdir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "splitdir", "child.txt"), []byte("child\n"), 0666); err != nil {
		t.Fatal(err)
	}
	many := filepath.Join(work, "many")
	if err := os.MkdirAll(many, 0755); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 80; i++ {
		p := filepath.Join(many, "f"+pad3(i)+".txt")
		if err := os.WriteFile(p, []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
		// Newest first for default time-desc: f000 is row 0, f079 is last.
		mt := base.Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)

	// Legacy open-dir (no reveal) is unchanged: no reveal field, one seq bump.
	seq0 := svc.seq
	legacy := revealReq(t, svc, ioc, `{"v":1,"id":"legacy","op":"open-dir","path":"."}`)
	if legacy["ok"] != true {
		t.Fatalf("legacy open-dir failed: %v", legacy)
	}
	if _, hasReveal := legacy["reveal"]; hasReveal {
		t.Fatalf("legacy open-dir unexpectedly included reveal: %v", legacy)
	}
	if svc.seq != seq0+1 {
		t.Fatalf("legacy open-dir seq = %d, want %d", svc.seq, seq0+1)
	}

	// Directory reveal selects the matching entry in the opened listing.
	seq1 := svc.seq
	dirResp := revealReq(t, svc, ioc,
		`{"v":1,"id":"dir-reveal","op":"open-dir","path":".","reveal":"sub"}`)
	if dirResp["ok"] != true || dirResp["reveal"] != "sub" {
		t.Fatalf("directory reveal response = %v", dirResp)
	}
	if got := listingSelectionPath(t, svc, "."); got != "sub" {
		t.Fatalf("directory reveal selection = %q, want sub", got)
	}
	if svc.seq != seq1+1 {
		t.Fatalf("directory reveal seq = %d, want %d", svc.seq, seq1+1)
	}

	// Editable parent reveal selects the child file (including nested path).
	fileResp := revealReq(t, svc, ioc,
		`{"v":1,"id":"file-reveal","op":"open-dir","path":"sub","reveal":"sub/util.go"}`)
	if fileResp["ok"] != true || fileResp["reveal"] != "sub/util.go" {
		t.Fatalf("file reveal response = %v", fileResp)
	}
	if got := listingSelectionPath(t, svc, "sub"); got != "sub/util.go" {
		t.Fatalf("file reveal selection = %q, want sub/util.go", got)
	}

	// Reveal beyond the viewport makes the pane viewport follow and publishes
	// the selected entry in the same snapshot (one seq bump).
	before := svc.seq
	scrollResp := revealReq(t, svc, ioc,
		`{"v":1,"id":"scroll-reveal","op":"open-dir","path":"many","reveal":"many/f000.txt"}`)
	if scrollResp["ok"] != true || scrollResp["reveal"] != "many/f000.txt" {
		t.Fatalf("scroll reveal response = %v", scrollResp)
	}
	if svc.seq != before+1 {
		t.Fatalf("scroll reveal seq = %d, want %d", svc.seq, before+1)
	}
	rec := svc.vm.byDirPath["many"]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing many listing")
	}
	if got := listingSelectionPath(t, svc, "many"); got != "many/f000.txt" {
		t.Fatalf("scroll reveal selection = %q, want many/f000.txt", got)
	}
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	pane := svc.vm.activePaneState()
	if pane == nil {
		t.Fatal("no active pane")
	}
	vp := viewports[pane.ID]
	if vp == nil {
		t.Fatal("missing pane viewport")
	}
	if rec.Dir.Cursor != 79 {
		t.Fatalf("cursor = %d, want 79 (f000 last by time-desc with no parent row)", rec.Dir.Cursor)
	}
	if vp.FirstLine <= 0 || pane.ScrollY != vp.FirstLine {
		t.Fatalf("viewport did not follow selection: first_line=%d scroll_y=%d cursor=%d rows=%d",
			vp.FirstLine, pane.ScrollY, rec.Dir.Cursor, vp.Rows)
	}
	if vp.ModelineRows != paneModelineRows || vp.ContentRows != vp.Rows-paneModelineRows {
		t.Fatalf("pane content/modeline geometry mismatch: %+v", vp)
	}
	visibleRows := paneTableRowsFor(rec, vp.Rows)
	if rec.Dir.Cursor < vp.FirstLine || rec.Dir.Cursor >= vp.FirstLine+visibleRows {
		t.Fatalf("selected cursor %d outside viewport [%d,%d)",
			rec.Dir.Cursor, vp.FirstLine, vp.FirstLine+visibleRows)
	}

	// Split open-dir reveal targets the new pane of the active tab and leaves
	// the source pane's view/layout untouched.
	srcPane := svc.vm.activePaneState()
	srcView := srcPane.View
	srcTabs := len(svc.vm.tabs)
	splitResp := revealReq(t, svc, ioc,
		`{"v":1,"id":"split-reveal","op":"open-dir","path":"splitdir","reveal":"splitdir/child.txt","open_in":"split","orientation":"vertical"}`)
	if splitResp["ok"] != true {
		t.Fatalf("split reveal failed: %v", splitResp)
	}
	if len(svc.vm.allPanes()) != 2 {
		t.Fatalf("split reveal panes = %d, want 2", len(svc.vm.allPanes()))
	}
	if srcPane.View != srcView || len(svc.vm.tabs) != srcTabs {
		t.Fatalf("split reveal mutated source pane view=%q tabs=%d", srcPane.View, len(svc.vm.tabs))
	}
	if got := svc.vm.activePaneState().View; got == "" || got == srcView {
		t.Fatalf("split reveal active pane view = %q, want new listing view", got)
	}
	if got := listingSelectionPath(t, svc, "splitdir"); got != "splitdir/child.txt" {
		t.Fatalf("split reveal selection = %q, want splitdir/child.txt", got)
	}

	// Reopening an existing listing with reveal refreshes it so a new file is
	// selected even without dir watcher activity.
	if err := os.WriteFile(filepath.Join(work, "fresh.txt"), []byte("new\n"), 0666); err != nil {
		t.Fatal(err)
	}
	freshResp := revealReq(t, svc, ioc,
		`{"v":1,"id":"fresh-reveal","op":"open-dir","path":".","reveal":"fresh.txt"}`)
	if freshResp["ok"] != true {
		t.Fatalf("fresh reveal failed: %v", freshResp)
	}
	if got := listingSelectionPath(t, svc, "."); got != "fresh.txt" {
		t.Fatalf("fresh reveal selection = %q, want fresh.txt", got)
	}
}

func TestOpenDirBadRevealNoMutation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "util.go"), []byte("package sub\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "escape")); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	// Create one baseline listing/pane so mutation is observable.
	baseResp := revealReq(t, svc, ioc, `{"v":1,"id":"base","op":"open-dir","path":"."}`)
	if baseResp["ok"] != true {
		t.Fatalf("baseline open-dir failed: %v", baseResp)
	}
	seq := svc.seq
	panes := len(svc.vm.allPanes())
	views := len(svc.vm.views)
	focus := svc.vm.focus
	events := ioc.eventCount()
	baseRec := svc.vm.byDirPath["."]
	baseCursor := baseRec.Dir.Cursor
	baseTabs := len(svc.vm.tabs)

	cases := []struct {
		name string
		line string
		code string
	}{
		{"missing-absolute", `{"v":1,"id":"bad1","op":"open-dir","path":"sub","reveal":"/no/such/trich-path"}`, "not_found"},
		{"missing-traversal", `{"v":1,"id":"bad2","op":"open-dir","path":"sub","reveal":"../no-such-outside"}`, "not_found"},
		{"nonexistent", `{"v":1,"id":"bad3","op":"open-dir","path":"sub","reveal":"sub/nope.txt"}`, "not_found"},
		{"non-string", `{"v":1,"id":"bad4","op":"open-dir","path":"sub","reveal":42}`, "invalid_request"},
		{"control", `{"v":1,"id":"bad5","op":"open-dir","path":".","reveal":"escape/bad\u0001path"}`, "invalid_path"},
		{"empty", `{"v":1,"id":"bad6","op":"open-dir","path":".","reveal":""}`, "invalid_path"},
	}
	for _, tc := range cases {
		r := revealReq(t, svc, ioc, tc.line)
		if r["ok"] != false {
			t.Fatalf("%s reveal unexpectedly succeeded: %v", tc.name, r)
		}
		if r["code"] != tc.code {
			t.Fatalf("%s reveal code = %v, want %s (%v)", tc.name, r["code"], tc.code, r)
		}
		if svc.seq != seq {
			t.Fatalf("%s reveal changed seq %d -> %d", tc.name, seq, svc.seq)
		}
		if len(svc.vm.allPanes()) != panes || len(svc.vm.views) != views ||
			svc.vm.focus != focus {
			t.Fatalf("%s reveal mutated layout: panes=%d views=%d focus=%q",
				tc.name, len(svc.vm.allPanes()), len(svc.vm.views), svc.vm.focus)
		}
		if _, created := svc.vm.byDirPath["sub"]; created {
			t.Fatalf("%s reveal created target listing", tc.name)
		}
		if len(svc.vm.tabs) != baseTabs {
			t.Fatalf("%s reveal mutated area tabs", tc.name)
		}
		if got := svc.vm.byDirPath["."].Dir.Cursor; got != baseCursor {
			t.Fatalf("%s reveal mutated existing listing cursor %d -> %d", tc.name, baseCursor, got)
		}
		if ioc.eventCount() != events {
			t.Fatalf("%s reveal published events", tc.name)
		}
	}
	// The bad reveal responses must not be malformed or omit error details.
	r := revealReq(t, svc, ioc, `{"v":1,"id":"bad-final","op":"open-dir","path":"sub","reveal":"../x"}`)
	if msg, _ := r["error"].(string); !strings.Contains(msg, "invalid path") && !strings.Contains(msg, "path") {
		t.Fatalf("bad reveal error message missing path context: %v", r)
	}
	// Existing listing remains usable and listed after rejected reveals.
	okResp := revealReq(t, svc, ioc, `{"v":1,"id":"ok-after","op":"open-dir","path":"sub","reveal":"sub/util.go"}`)
	if okResp["ok"] != true {
		t.Fatalf("valid reveal after rejections failed: %v", okResp)
	}
	if got := listingSelectionPath(t, svc, "sub"); got != "sub/util.go" {
		t.Fatalf("selection after rejections = %q, want sub/util.go", got)
	}
}

func TestOpenDirRevealReadOnlyDenied(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-parent-ro", "read-only", 8)
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only"}`)
	_ = ioc.lastResponse(t)
	seq := svc.seq
	r := revealReq(t, svc, ioc,
		`{"v":1,"id":"ro","op":"open-dir","path":".","reveal":"a.txt"}`)
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only reveal response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("read-only reveal changed seq %d -> %d", seq, svc.seq)
	}
	if len(ioc.responses) == 0 {
		t.Fatal("missing read-only response")
	}
}

func pad3(n int) string {
	if n < 10 {
		return "00" + string(rune('0'+n))
	}
	if n < 100 {
		return "0" + string(rune('0'+n/10)) + string(rune('0'+n%10))
	}
	return string(rune('0'+n/100)) + string(rune('0'+(n/10)%10)) + string(rune('0'+n%10))
}

func TestOpenDirRevealLargeTreeBounded(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	base := time.Now().Add(-2 * time.Hour)
	count := 0
	for i := 0; i < 12; i++ {
		for j := 0; j < 5; j++ {
			dirRel := "d" + pad3(i) + "/sub" + pad3(j)
			dirFull := filepath.Join(work, filepath.FromSlash(dirRel))
			if err := os.MkdirAll(dirFull, 0755); err != nil {
				t.Fatal(err)
			}
			for k := 0; k < 10; k++ {
				name := "f" + pad3(k) + ".txt"
				full := filepath.Join(dirFull, name)
				if err := os.WriteFile(full, []byte("x\n"), 0666); err != nil {
					t.Fatal(err)
				}
				mt := base.Add(time.Duration(count) * time.Second)
				if err := os.Chtimes(full, mt, mt); err != nil {
					t.Fatal(err)
				}
				count++
			}
		}
	}
	svc, ioc := newRevealTestService(t, work)
	start := time.Now()
	before := svc.seq
	resp := revealReq(t, svc, ioc,
		`{"v":1,"id":"large-nested","op":"open-dir","path":"d007/sub003","reveal":"d007/sub003/f009.txt"}`)
	elapsed := time.Since(start)
	if resp["ok"] != true || resp["reveal"] != "d007/sub003/f009.txt" {
		t.Fatalf("large nested reveal response = %v", resp)
	}
	if svc.seq != before+1 {
		t.Fatalf("large nested reveal seq = %d, want %d", svc.seq, before+1)
	}
	if got := listingSelectionPath(t, svc, "d007/sub003"); got != "d007/sub003/f009.txt" {
		t.Fatalf("large nested reveal selection = %q", got)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("large nested reveal took %v, want bounded <5s", elapsed)
	}
	raw := ioc.responses[len(ioc.responses)-1]
	if len(raw) > 20000 {
		t.Fatalf("large nested reveal response grew to %d bytes, want bounded nested listing", len(raw))
	}
}
