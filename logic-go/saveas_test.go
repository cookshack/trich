package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type saveAsCaptureIO struct {
	mu        sync.Mutex
	responses [][]byte
	events    [][]byte
}

func (c *saveAsCaptureIO) writeResponse(line []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.responses = append(c.responses, append([]byte(nil), line...))
	return nil
}

func (c *saveAsCaptureIO) writeEvent(line []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, append([]byte(nil), line...))
	return nil
}

func (c *saveAsCaptureIO) last(t *testing.T) map[string]any {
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

func (c *saveAsCaptureIO) allText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var b strings.Builder
	for _, line := range c.responses {
		b.Write(line)
		b.WriteByte('\n')
	}
	for _, line := range c.events {
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func newSaveAsService(t *testing.T, work, role string, windowed bool) (*contextService, *saveAsCaptureIO) {
	t.Helper()
	ioc := &saveAsCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-saveas", role, 8)
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"` + role + `"`
	if windowed {
		hello += `,"capabilities":["view-window-v1","view-only-events"],"view_schema":2`
	}
	hello += `}`
	svc.handleLine(hello)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func saveAsCall(t *testing.T, svc *contextService, ioc *saveAsCaptureIO, line string) map[string]any {
	t.Helper()
	var req map[string]any
	if err := json.Unmarshal([]byte(line), &req); err == nil && req != nil && req["base"] == nil {
		// Legacy fixtures expect workspace-relative paths as before todo 106;
		// dedicated current-dir tests exercise the per-buffer default without
		// this compatibility field.
		req["base"] = "workspace"
		if b, err := json.Marshal(req); err == nil {
			line = string(b)
		}
	}
	svc.handleLine(line)
	return ioc.last(t)
}

func viewOf(r map[string]any) map[string]any {
	v, _ := r["view"].(map[string]any)
	return v
}

func bufferOf(r map[string]any) map[string]any {
	v := viewOf(r)
	if v == nil {
		return nil
	}
	b, _ := v["buffer"].(map[string]any)
	return b
}

func activeEditable(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	if v == nil {
		t.Fatal("missing view")
	}
	focus, _ := v["focus"].(string)
	views, _ := v["views"].([]any)
	for _, raw := range views {
		item, _ := raw.(map[string]any)
		if item == nil {
			continue
		}
		if item["kind"] == "editable" && (focus == "" || item["id"] == focus) {
			return item
		}
	}
	t.Fatalf("no editable surface in view: %v", v["views"])
	return nil
}

func TestSaveAsNewPathUpdatesTitleEchoAndPreservesState(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one\ntwo\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","X"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"pt","op":"apply","event":["command","set-point","4"],"base_seq":2}`)
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	before := curBuf(svc.core)
	if len(before.Undo) == 0 {
		t.Fatal("expected undo history before save-as")
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sa","op":"save-as","path":"new.txt","base_seq":3}`)
	if r["ok"] != true {
		t.Fatalf("save-as failed: %v", r)
	}
	if r["path"] != "new.txt" || r["old_path"] != "a.txt" || r["created"] != true ||
		r["overwritten"] != false || r["echo"] != "Saved as new.txt" || r["modified"] != false {
		t.Fatalf("unexpected save-as response: %v", r)
	}
	if svc.seq != 4 {
		t.Fatalf("seq after save-as = %d, want 4", svc.seq)
	}
	buf := bufferOf(r)
	if buf["name"] != "new.txt" || buf["modified"] != false ||
		buf["text"] != "Xone\ntwo\n" || buf["point"] != float64(4) {
		t.Fatalf("unexpected buffer after save-as: %v", buf)
	}
	ae := activeEditable(t, viewOf(r))
	if ae["title"] != "new.txt" || ae["modified"] != false {
		t.Fatalf("editable surface title/modified not updated: %v", ae)
	}
	data, err := os.ReadFile(filepath.Join(work, "new.txt"))
	if err != nil || string(data) != "Xone\ntwo\n" {
		t.Fatalf("saved new.txt = %q err=%v", string(data), err)
	}
	data, err = os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil || string(data) != "one\ntwo\n" {
		t.Fatalf("old a.txt changed: %q err=%v", string(data), err)
	}
	after := curBuf(svc.core)
	if after != before || len(after.Undo) != len(before.Undo) || after.Point != 4 ||
		after.Modified || after.Name != "new.txt" {
		t.Fatalf("save-as lost buffer state: undo=%d point=%d mod=%v name=%q",
			len(after.Undo), after.Point, after.Modified, after.Name)
	}
	if entries, err := os.ReadDir(work); err != nil {
		t.Fatal(err)
	} else {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".trich-save-") {
				t.Fatalf("temp file left behind: %s", e.Name())
			}
		}
	}
	// Undo history survives the rename and still undoes the edit.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"undo","op":"apply","event":["command","undo"],"base_seq":4}`)
	if r["ok"] != true || bufferOf(r)["text"] != "one\ntwo\n" {
		t.Fatalf("undo after save-as failed: %v", r)
	}
}

func TestSaveAsOverwriteSemanticsAndBinaryGuard(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "existing.txt"), []byte("old\n"), 0666); err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00binary")
	if err := os.WriteFile(filepath.Join(work, "image.png"), png, 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","Z"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sa1","op":"save-as","path":"existing.txt","base_seq":2}`)
	if r["ok"] != false || r["code"] != "file_exists" ||
		r["overwrite_required"] != true || r["path"] != "existing.txt" {
		t.Fatalf("existing target response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("file_exists changed seq: %d -> %d", seq, svc.seq)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "existing.txt")); string(data) != "old\n" {
		t.Fatalf("existing.txt changed before overwrite: %q", string(data))
	}
	if curBuf(svc.core).Name != "a.txt" || curBuf(svc.core).Modified != true {
		t.Fatal("file_exists mutated buffer")
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sa2","op":"save-as","path":"existing.txt","overwrite":true,"base_seq":2}`)
	if r["ok"] != true || r["created"] != false || r["overwritten"] != true {
		t.Fatalf("overwrite save-as failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "existing.txt")); string(data) != "Zalpha\n" {
		t.Fatalf("existing.txt after overwrite = %q", string(data))
	}
	if curBuf(svc.core).Name != "existing.txt" || curBuf(svc.core).Modified != false {
		t.Fatal("overwrite did not update buffer name/modified")
	}
	// Binary extension is refused even with overwrite, before any write.
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"bin1","op":"save-as","path":"image.png","overwrite":true,"base_seq":3}`)
	if r["ok"] != false || r["code"] != "binary_file" || svc.seq != seq {
		t.Fatalf("overwrite binary response = %v seq=%d", r, svc.seq)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "image.png")); string(data) != string(png) {
		t.Fatal("binary target was modified")
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"bin2","op":"save-as","path":"new.png","base_seq":3}`)
	if r["ok"] != false || r["code"] != "binary_file" || svc.seq != seq {
		t.Fatalf("new binary target response = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "new.png")); !os.IsNotExist(err) {
		t.Fatalf("new.png created despite binary guard: %v", err)
	}
	// Save-as to the current path also requires explicit overwrite.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"same1","op":"save-as","path":"existing.txt","base_seq":3}`)
	if r["ok"] != false || r["code"] != "file_exists" {
		t.Fatalf("same-path no-overwrite response = %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"same2","op":"save-as","path":"existing.txt","overwrite":true,"base_seq":3}`)
	if r["ok"] != true || r["path"] != "existing.txt" {
		t.Fatalf("same-path overwrite failed: %v", r)
	}
}

func TestSaveAsPathConfinementAndErrors(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("SECRET\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "escape-file")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("escape-dir/new.txt", filepath.Join(work, "dangle-out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop", filepath.Join(work, "loop")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub", filepath.Join(work, "sublink")); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	// Syntactically invalid / OS-denied targets fail with structured errors.
	cases := []struct {
		path string
		code string
	}{
		{".", "invalid_request"},
		{"bad\x01name", "invalid_request"},
		{"loop", "event_failed"},
		{"sub", "event_failed"},
		{"missingdir/x.txt", "event_failed"},
	}
	for i, tc := range cases {
		body, _ := json.Marshal(map[string]any{
			"v": 1, "id": "bad" + string(rune('a'+i)), "op": "save-as",
			"path": tc.path, "overwrite": true, "base_seq": svc.seq,
		})
		r = saveAsCall(t, svc, ioc, string(body))
		if r["ok"] != false || r["code"] != tc.code {
			t.Fatalf("save-as %q = %v, want code %s", tc.path, r, tc.code)
		}
		if curBuf(svc.core).Name != "sub/abs.txt" && curBuf(svc.core).Name != "a.txt" &&
			curBuf(svc.core).Name != "../outside.txt" && curBuf(svc.core).Name != "escape-dir/new.txt" &&
			curBuf(svc.core).Name != "escape-file" {
			t.Fatalf("failed save-as %q changed buffer title unexpectedly", tc.path)
		}
	}
	// POSITIVE: attempt outside-workspace paths (traversal, absolute, symlink
	// file and dir, dangling symlink) where OS permits.
	posSeq := svc.seq
	for i, path := range []string{
		"../outside.txt",
		filepath.Join(outside, "abs-out.txt"),
		"escape-file",
		"escape-dir/new.txt",
		"dangle-out",
	} {
		body, _ := json.Marshal(map[string]any{
			"v": 1, "id": "ok" + string(rune('a'+i)), "op": "save-as",
			"path": path, "overwrite": true, "base_seq": posSeq,
		})
		r = saveAsCall(t, svc, ioc, string(body))
		if r["ok"] != true || r["path"] != path {
			t.Fatalf("positive outside save-as %q = %v", path, r)
		}
		posSeq = svc.seq
	}
	if data, _ := os.ReadFile(filepath.Join(filepath.Dir(work), "outside.txt")); string(data) != "alpha\n" {
		t.Fatalf("traversal save-as content = %q", string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "abs-out.txt")); string(data) != "alpha\n" {
		t.Fatalf("absolute outside save-as content = %q", string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "alpha\n" {
		t.Fatalf("symlink save-as did not update target = %q", string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "new.txt")); string(data) != "alpha\n" {
		t.Fatalf("dir-symlink/dangling save-as content = %q", string(data))
	}
	// Absolute paths inside the workspace are also attempted.
	absTarget := filepath.Join(work, "sub", "abs.txt")
	body, _ := json.Marshal(map[string]any{
		"v": 1, "id": "abs", "op": "save-as", "path": absTarget, "base_seq": svc.seq,
	})
	r = saveAsCall(t, svc, ioc, string(body))
	if r["ok"] != true || r["path"] != absTarget {
		t.Fatalf("absolute inside-workspace save-as failed: %v", r)
	}
	if data, _ := os.ReadFile(absTarget); string(data) != "alpha\n" {
		t.Fatalf("abs target content = %q", string(data))
	}
	seq := svc.seq
	seq = svc.seq
	// In-workspace directory symlinks stay usable.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"link","op":"save-as","path":"sublink/via-link.txt","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || r["path"] != "sublink/via-link.txt" {
		t.Fatalf("in-workspace symlink save-as failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "sub", "via-link.txt")); string(data) != "alpha\n" {
		t.Fatalf("via-link.txt content = %q", string(data))
	}
}

func jsonIntString(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestSaveAsRoleAndReadOnlySurfaceSafety(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	// Read-only role is denied before any handler runs.
	roSvc, roIO := newSaveAsService(t, work, "read-only", false)
	for _, op := range []string{"save-as", "revert-buffer"} {
		r := saveAsCall(t, roSvc, roIO, `{"v":1,"id":"`+op+`","op":"`+op+`","path":"x.txt","base_seq":0}`)
		if r["ok"] != false || r["code"] != "capability_denied" || r["op"] != op {
			t.Fatalf("read-only %s response = %v", op, r)
		}
		if roSvc.seq != 0 {
			t.Fatalf("read-only %s changed seq", op)
		}
	}
	if _, err := os.Stat(filepath.Join(work, "x.txt")); !os.IsNotExist(err) {
		t.Fatal("read-only save-as wrote a file")
	}
	// Dir and Code (external-stream) focus reject both ops with read_only_view.
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sa-dir","op":"save-as","path":"dir-out.txt","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "read_only_view" || r["editable"] != false {
		t.Fatalf("save-as on Dir response = %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-dir","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "read_only_view" || r["editable"] != false {
		t.Fatalf("revert-buffer on Dir response = %v", r)
	}
	if svc.seq != seq {
		t.Fatal("read_only_view rejection changed seq")
	}
	if _, err := os.Stat(filepath.Join(work, "dir-out.txt")); !os.IsNotExist(err) {
		t.Fatal("save-as on Dir wrote a file")
	}
	ext := svc.vm.newView(viewKindExternal, "code", "Code: test")
	svc.vm.focus = ext.ID
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sa-code","op":"save-as","path":"code-out.txt","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "read_only_view" || r["editable"] != false {
		t.Fatalf("save-as on Code response = %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-code","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "read_only_view" || r["editable"] != false {
		t.Fatalf("revert-buffer on Code response = %v", r)
	}
}

func TestRevertBufferReloadsDiskPreservesPointResetsUndo(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one\ntwo\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"pt","op":"apply","event":["command","set-point","5"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","X"],"base_seq":2}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	if !curBuf(svc.core).Modified || len(curBuf(svc.core).Undo) == 0 {
		t.Fatal("expected modified buffer with undo history")
	}
	disk := "ONE\nTWO\nEXTRA\n"
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte(disk), 0666); err != nil {
		t.Fatal(err)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv","op":"revert-buffer","base_seq":3}`)
	if r["ok"] != true {
		t.Fatalf("revert-buffer failed: %v", r)
	}
	if r["reverted"] != true || r["changed"] != true || r["discarded_modified"] != true ||
		r["modified"] != false || r["echo"] != "Reverted" || r["path"] != "a.txt" {
		t.Fatalf("unexpected revert response: %v", r)
	}
	if svc.seq != 4 {
		t.Fatalf("seq after revert = %d, want 4", svc.seq)
	}
	buf := bufferOf(r)
	if buf["text"] != disk || buf["modified"] != false || buf["point"] != float64(6) {
		t.Fatalf("unexpected buffer after revert: %v", buf)
	}
	ae := activeEditable(t, viewOf(r))
	if ae["title"] != "a.txt" || ae["modified"] != false {
		t.Fatalf("surface after revert mismatch: %v", ae)
	}
	b := curBuf(svc.core)
	if len(b.Undo) != 0 || len(b.Redo) != 0 || b.Modified || b.Point != 6 {
		t.Fatalf("revert did not reset undo/dirty: undo=%d redo=%d mod=%v point=%d",
			len(b.Undo), len(b.Redo), b.Modified, b.Point)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != disk {
		t.Fatalf("revert wrote to disk: %q", string(data))
	}
	// Clean buffer revert (no dirty confirmation semantics in service) reloads
	// the externally changed shorter file and clamps the old point.
	short := "tiny\n"
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte(short), 0666); err != nil {
		t.Fatal(err)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"pt2","op":"apply","event":["command","buffer end"],"base_seq":4}`)
	if r["ok"] != true {
		t.Fatalf("move end failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv2","op":"revert-buffer","base_seq":5}`)
	if r["ok"] != true || r["discarded_modified"] != false || r["changed"] != true {
		t.Fatalf("clean revert response = %v", r)
	}
	buf = bufferOf(r)
	if buf["text"] != short || buf["point"] != float64(len(short)) || buf["modified"] != false {
		t.Fatalf("clean revert clamp = %v, want point %d", buf, len(short))
	}
	// Missing file: structured error, no state mutation, no seq bump.
	if err := os.Remove(filepath.Join(work, "a.txt")); err != nil {
		t.Fatal(err)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit2","op":"apply","event":["type","Z"],"base_seq":6}`)
	if r["ok"] != true {
		t.Fatalf("second edit failed: %v", r)
	}
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv3","op":"revert-buffer","base_seq":7}`)
	if r["ok"] != false || r["code"] != "file_not_found" || r["path"] != "a.txt" {
		t.Fatalf("missing revert response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("missing revert changed seq: %d -> %d", seq, svc.seq)
	}
	if !curBuf(svc.core).Modified || !strings.Contains(curBuf(svc.core).Text, "Z") ||
		len(curBuf(svc.core).Undo) == 0 {
		t.Fatal("missing revert mutated buffer state")
	}
}

func TestRevertBufferErrorsAndPreconditions(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("SECRET\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	// Stale base_seq is a structured conflict with no mutation.
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-conflict","op":"revert-buffer","base_seq":0}`)
	if r["ok"] != false || r["code"] != "conflict" || svc.seq != seq {
		t.Fatalf("revert conflict response = %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sa-conflict","op":"save-as","path":"b.txt","base_seq":0}`)
	if r["ok"] != false || r["code"] != "conflict" || svc.seq != seq {
		t.Fatalf("save-as conflict response = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "b.txt")); !os.IsNotExist(err) {
		t.Fatal("conflict save-as wrote a file")
	}
	// Symlink path outside the workspace is followed with normal OS semantics.
	curBuf(svc.core).Name = "escape.txt"
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-escape","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || curBuf(svc.core).Text != "SECRET\n" {
		t.Fatalf("outside symlink revert response = %v text=%q", r, curBuf(svc.core).Text)
	}
	seq = svc.seq
	// Absolute and traversal buffer paths are attempted too.
	curBuf(svc.core).Name = "../outside/secret.txt"
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-traversal","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || curBuf(svc.core).Text != "SECRET\n" {
		t.Fatalf("traversal revert response = %v", r)
	}
	seq = svc.seq
	curBuf(svc.core).Name = filepath.Join(outside, "secret.txt")
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-abs","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || curBuf(svc.core).Text != "SECRET\n" {
		t.Fatalf("absolute revert response = %v", r)
	}
	seq = svc.seq
	// A directory buffer path is rejected.
	if err := os.Mkdir(filepath.Join(work, "dir.txt"), 0755); err != nil {
		t.Fatal(err)
	}
	curBuf(svc.core).Name = "dir.txt"
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-dir","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "event_failed" {
		t.Fatalf("directory revert response = %v", r)
	}
	// Binary extension is rejected.
	if err := os.WriteFile(filepath.Join(work, "img.png"), []byte("x"), 0666); err != nil {
		t.Fatal(err)
	}
	curBuf(svc.core).Name = "img.png"
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-bin","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "binary_file" {
		t.Fatalf("binary revert response = %v", r)
	}
}

func TestRevertBufferSymlinkCanonicalTargetWhenLinkGone(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	syncDir := filepath.Join(work, "src", "sync")
	if err := os.MkdirAll(syncDir, 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(syncDir, "invoice")
	if err := os.WriteFile(target, []byte("v1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "invoice")
	if err := os.Symlink("src/sync/invoice", link); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open-link","op":"open-file","path":"invoice"}`)
	if r["ok"] != true {
		t.Fatalf("open via symlink failed: %v", r)
	}
	// Reopening through the real target reuses the same buffer and keeps the
	// first-opened link path as the display Name.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open-real","op":"open-file","path":"src/sync/invoice"}`)
	if r["ok"] != true {
		t.Fatalf("open via real path failed: %v", r)
	}
	if len(svc.core.Buffers) != 1 {
		t.Fatalf("buffers after alternate-path open = %d, want 1", len(svc.core.Buffers))
	}
	b := curBuf(svc.core)
	if b.Name != "invoice" {
		t.Fatalf("buffer Name after real-path reopen = %q, want invoice", b.Name)
	}
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","EDIT-"],"base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	if err := os.WriteFile(target, []byte("v2\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("revert with link gone failed: %v", r)
	}
	if r["path"] != "invoice" || r["reverted"] != true || r["discarded_modified"] != true ||
		r["modified"] != false || r["echo"] != "Reverted" {
		t.Fatalf("unexpected revert response: %v", r)
	}
	if b.Text != "v2\n" || b.Modified || len(b.Undo) != 0 {
		t.Fatalf("revert did not reload canonical target: text=%q modified=%v undo=%d",
			b.Text, b.Modified, len(b.Undo))
	}
	base := svc.fileBaselines[b.ID]
	if base == nil || filepath.Clean(base.root) != filepath.Clean(syncDir) || base.rel != "invoice" {
		t.Fatalf("baseline after canonical revert = %+v, want root %q rel invoice", base, syncDir)
	}
}

func TestRevertBufferUsesCanonicalTargetNotRetargetedLink(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dirA := filepath.Join(work, "src", "sync")
	dirB := filepath.Join(work, "other")
	if err := os.MkdirAll(dirA, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0755); err != nil {
		t.Fatal(err)
	}
	targetA := filepath.Join(dirA, "invoice")
	targetB := filepath.Join(dirB, "invoice")
	if err := os.WriteFile(targetA, []byte("A1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(targetB, []byte("B1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "invoice")
	if err := os.Symlink("src/sync/invoice", link); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open-link","op":"open-file","path":"invoice"}`)
	if r["ok"] != true {
		t.Fatalf("open via symlink failed: %v", r)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other/invoice", link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(targetA, []byte("A2\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(targetB, []byte("B2\n"), 0666); err != nil {
		t.Fatal(err)
	}
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","x"],"base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("revert after link retarget failed: %v", r)
	}
	if curBuf(svc.core).Text != "A2\n" {
		t.Fatalf("revert read %q, want canonical target A2", curBuf(svc.core).Text)
	}
	if data, _ := os.ReadFile(targetB); string(data) != "B2\n" {
		t.Fatalf("revert touched unrelated retargeted file: %q", string(data))
	}
}

func TestSaveAsRevertWindowedAndLegacyViews(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name     string
		windowed bool
		schema   float64
	}{{"legacy", false, 1}, {"windowed", true, 2}} {
		t.Run(mode.name, func(t *testing.T) {
			work := t.TempDir()
			if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("old\n"), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newSaveAsService(t, work, "edit", mode.windowed)
			r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
			if r["ok"] != true {
				t.Fatalf("open failed: %v", r)
			}
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sa","op":"save-as","path":"sub-new.txt","base_seq":1}`)
			if r["ok"] != true {
				t.Fatalf("save-as failed: %v", r)
			}
			v := viewOf(r)
			if v["view_schema"] != mode.schema {
				t.Fatalf("view_schema = %v, want %v", v["view_schema"], mode.schema)
			}
			ae := activeEditable(t, v)
			if ae["title"] != "sub-new.txt" || ae["modified"] != false {
				t.Fatalf("save-as surface mismatch: %v", ae)
			}
			if mode.windowed {
				if _, hasText := bufferOf(r)["text"]; hasText {
					t.Fatalf("windowed view leaked full buffer text: %v", bufferOf(r))
				}
				if _, hasLines := ae["lines"]; hasLines {
					t.Fatalf("windowed surface unexpectedly has full lines: %v", ae)
				}
				win, _ := ae["window"].(map[string]any)
				lines, _ := win["lines"].([]any)
				found := false
				for _, line := range lines {
					if line == "old" {
						found = true
					}
				}
				if !found {
					t.Fatalf("windowed surface window missing old line: %v", win)
				}
			}
			if err := os.WriteFile(filepath.Join(work, "sub-new.txt"), []byte("new1\nnew2\n"), 0666); err != nil {
				t.Fatal(err)
			}
			seq := svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("revert-buffer failed: %v", r)
			}
			v = viewOf(r)
			if v["view_schema"] != mode.schema {
				t.Fatalf("view_schema after revert = %v, want %v", v["view_schema"], mode.schema)
			}
			ae = activeEditable(t, v)
			if ae["title"] != "sub-new.txt" || ae["modified"] != false {
				t.Fatalf("revert surface mismatch: %v", ae)
			}
			if mode.windowed {
				win, _ := ae["window"].(map[string]any)
				lines, _ := win["lines"].([]any)
				joined := ""
				for _, line := range lines {
					if s, ok := line.(string); ok {
						joined += s + "\n"
					}
				}
				if !strings.Contains(joined, "new1\nnew2\n") {
					t.Fatalf("windowed window not updated after revert: %v", win)
				}
			} else if bufferOf(r)["text"] != "new1\nnew2\n" {
				t.Fatalf("legacy buffer text not updated: %v", bufferOf(r))
			}
		})
	}
}
