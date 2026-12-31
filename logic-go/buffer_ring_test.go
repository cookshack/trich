package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func ringOf(t *testing.T, resp map[string]any) []string {
	t.Helper()
	view, ok := resp["view"].(map[string]any)
	if !ok {
		t.Fatalf("response missing view: %v", resp)
	}
	raw, ok := view["ring"]
	if !ok {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		t.Fatalf("view.ring is not an array: %#v", raw)
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		s, ok := it.(string)
		if !ok {
			t.Fatalf("view.ring item is not a string: %#v", it)
		}
		out = append(out, s)
	}
	return out
}

func responseStringSlice(t *testing.T, resp map[string]any, key string) []string {
	t.Helper()
	raw, ok := resp[key]
	if !ok {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		t.Fatalf("%s is not an array: %#v", key, raw)
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		s, ok := it.(string)
		if !ok {
			t.Fatalf("%s item is not a string: %#v", key, it)
		}
		out = append(out, s)
	}
	return out
}

func assertRing(t *testing.T, label string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s ring = %v, want %v", label, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s ring = %v, want %v", label, got, want)
		}
	}
}

func bufferRingReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, line string) map[string]any {
	t.Helper()
	svc.handleLine(line)
	return ioc.lastResponse(t)
}

func TestBufferRingMRUAndBury(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)

	openFile := func(path string) (string, map[string]any) {
		r := bufferRingReq(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"open-%s","op":"open-file","path":"%s"}`, path, path))
		if r["ok"] != true {
			t.Fatalf("open-file %s failed: %v", path, r)
		}
		id, _ := r["view_id"].(string)
		if id == "" {
			t.Fatalf("open-file %s missing view_id: %v", path, r)
		}
		return id, r
	}

	aID, r := openFile("a.txt")
	assertRing(t, "open a", ringOf(t, r), []string{aID})
	bID, r := openFile("b.txt")
	assertRing(t, "open b", ringOf(t, r), []string{bID, aID})
	cID, r := openFile("c.txt")
	assertRing(t, "open c", ringOf(t, r), []string{cID, bID, aID})

	// Focusing an existing view moves it to the front (Buf.queue).
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"focus-a","op":"focus","path":"a.txt"}`)
	if r["ok"] != true || r["focus"] != aID {
		t.Fatalf("focus a failed: %v", r)
	}
	assertRing(t, "focus a", ringOf(t, r), []string{aID, cID, bID})

	// Opening a Dir view enters it at the front.
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"dir", "op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	assertRing(t, "open dir", ringOf(t, r), []string{dirID, aID, cID, bID})

	// Editing an adopted/created Code view enters the ring at the front.
	ext := svc.vm.createExternalView("fake-adapter", "Fake", "ses_code", "", "Code title", "build", "main", svc.core)
	if ext == nil || ext.ID == "" {
		t.Fatal("createExternalView returned nil")
	}
	snap := svc.makeSnapshot(nil)
	svc.seq++
	viewResp := bufferRingReq(t, svc, ioc, `{"v":1,"id":"view","op":"view"}`)
	if viewResp["ok"] != true {
		t.Fatalf("view failed: %v", viewResp)
	}
	assertRing(t, "create code", ringOf(t, viewResp), []string{ext.ID, dirID, aID, cID, bID})
	_ = snap

	// Unsaved edit on b survives bury (hide/demote, not close/delete).
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"focus-b","op":"focus","path":"b.txt"}`)
	if r["ok"] != true || r["focus"] != bID {
		t.Fatalf("focus b failed: %v", r)
	}
	assertRing(t, "focus b", ringOf(t, r), []string{bID, ext.ID, dirID, aID, cID})
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"edit-b","op":"apply","event":["type","UNSAVED "]}`)
	if r["ok"] != true {
		t.Fatalf("edit b failed: %v", r)
	}
	seqBeforeBury := svc.seq
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"bury-b","op":"bury"}`)
	if r["ok"] != true || r["changed"] != true || r["buried"] != bID {
		t.Fatalf("bury b response = %v", r)
	}
	if svc.seq != seqBeforeBury+1 {
		t.Fatalf("bury b seq = %d, want %d", svc.seq, seqBeforeBury+1)
	}
	// b moves to the bottom, and the top other view (ext) becomes focused.
	assertRing(t, "bury b", ringOf(t, r), []string{ext.ID, dirID, aID, cID, bID})
	assertRing(t, "bury b response ring", responseStringSlice(t, r, "ring"),
		[]string{ext.ID, dirID, aID, cID, bID})
	if r["focus"] != ext.ID {
		t.Fatalf("bury b focus = %v, want %v", r["focus"], ext.ID)
	}
	if svc.vm.focus != ext.ID || svc.vm.byID[bID] == nil {
		t.Fatalf("bury b lost view state: focus=%q b=%v", svc.vm.focus, svc.vm.byID[bID])
	}
	if bi := findBuffer(svc.core, "b.txt"); bi < 0 || svc.core.Buffers[bi].Modified == false {
		t.Fatalf("bury b lost unsaved buffer edit: index=%d", bi)
	}

	// Refocusing b moves it back to the front with the edit intact.
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"focus-b2","op":"focus","path":"b.txt"}`)
	if r["ok"] != true || r["focus"] != bID {
		t.Fatalf("refocus b failed: %v", r)
	}
	assertRing(t, "refocus b", ringOf(t, r), []string{bID, ext.ID, dirID, aID, cID})
	viewMap := r["view"].(map[string]any)
	buf := viewMap["buffer"].(map[string]any)
	if buf["text"] != "UNSAVED b.txt\n" {
		t.Fatalf("b buffer text after refocus = %q", buf["text"])
	}
	if _, err := os.Stat(filepath.Join(work, "b.txt")); err != nil {
		t.Fatal(err)
	}
	onDisk, _ := os.ReadFile(filepath.Join(work, "b.txt"))
	if string(onDisk) != "b.txt\n" {
		t.Fatalf("bury wrote unsaved buffer to disk: %q", string(onDisk))
	}

	// Burying an explicit view switches to the top other ring view.
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"bury-dir","op":"bury","view":"`+dirID+`"}`)
	if r["ok"] != true || r["changed"] != true || r["buried"] != dirID {
		t.Fatalf("bury dir response = %v", r)
	}
	assertRing(t, "bury dir", ringOf(t, r), []string{bID, ext.ID, aID, cID, dirID})
	if r["focus"] != bID {
		t.Fatalf("bury dir focus = %v, want %v", r["focus"], bID)
	}

	// close-buffer removes the view/buffer from layout and the ring; reopening
	// the path via open-file creates a fresh view at the front without losing
	// any other ring view. (Area-tab close is removed/unsupported.)
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"close-c","op":"close-buffer","view":"`+cID+`"}`)
	if r["ok"] != true {
		t.Fatalf("close-buffer c failed: %v", r)
	}
	closedRing := ringOf(t, r)
	for _, id := range closedRing {
		if id == cID {
			t.Fatalf("closed view %s still in ring: %v", cID, closedRing)
		}
	}
	if svc.vm.byID[cID] != nil {
		t.Fatal("close-buffer retained closed view record")
	}
	if findBuffer(svc.core, "c.txt") >= 0 {
		t.Fatal("close-buffer retained closed c.txt buffer")
	}
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"reopen-c","op":"open-file","path":"c.txt"}`)
	if r["ok"] != true || r["view_id"] == nil || r["view_id"] == "" || r["view_id"] == cID {
		t.Fatalf("reopen c failed: %v", r)
	}
	newCID := r["view_id"].(string)
	assertRing(t, "reopen c", ringOf(t, r), []string{newCID, bID, ext.ID, aID, dirID})
}

func TestBuryNoopRoleAndConflict(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "b.txt"), []byte("beta\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)

	r := bufferRingReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aID, _ := r["view_id"].(string)
	seq := svc.seq
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"bury-sole","op":"bury"}`)
	if r["ok"] != true || r["changed"] != false || r["reason"] != "single_buffer" ||
		r["buried"] != aID {
		t.Fatalf("sole bury response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("sole bury changed seq %d -> %d", seq, svc.seq)
	}
	assertRing(t, "sole bury", ringOf(t, r), []string{aID})
	if svc.vm.focus != aID || findBuffer(svc.core, "a.txt") < 0 {
		t.Fatalf("sole bury mutated state: focus=%q", svc.vm.focus)
	}

	// Stale base_seq is a structured conflict/no-op with no mutation/publish.
	r = bufferRingReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	bID, _ := r["view_id"].(string)
	seq = svc.seq
	ringBefore := svc.vm.ringSnapshot()
	r = bufferRingReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"stale","op":"bury","base_seq":%d}`, seq-1))
	if r["ok"] != false || r["code"] != "conflict" || r["current_seq"].(float64) != float64(seq) {
		t.Fatalf("stale bury response = %v", r)
	}
	if svc.seq != seq || svc.vm.focus != bID {
		t.Fatalf("stale bury mutated state: seq=%d focus=%q", svc.seq, svc.vm.focus)
	}
	assertRing(t, "stale bury", svc.vm.ringSnapshot(), ringBefore)

	// Read-only role cannot bury; edit/command roles can.
	for _, tc := range []struct {
		role string
		want bool
	}{
		{"read-only", false}, {"edit", true}, {"command", true},
	} {
		if got := opAllowsRole(tc.role, "bury"); got != tc.want {
			t.Fatalf("opAllowsRole(%s, bury) = %v, want %v", tc.role, got, tc.want)
		}
	}
	roIO := &revealCaptureIO{}
	ro := newContextService(sliceNew(work), roIO, "ctx-bury-ro", "read-only", 8)
	ro.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only"}`)
	if hr := roIO.lastResponse(t); hr["ok"] != true {
		t.Fatalf("ro hello failed: %v", hr)
	}
	roSeq := ro.seq
	roResp := revealReq(t, ro, roIO, `{"v":1,"id":"ro-bury","op":"bury"}`)
	if roResp["ok"] != false || roResp["code"] != "capability_denied" || ro.seq != roSeq {
		t.Fatalf("read-only bury response = %v seq=%d", roResp, ro.seq)
	}
}

func TestBufferRingRestoreAndRemove(t *testing.T) {
	t.Parallel()
	vm := newViewManager()
	a := vm.newView(viewKindEditable, "document", "a.txt")
	b := vm.newView(viewKindEditable, "document", "b.txt")
	c := vm.newView(viewKindEditable, "document", "c.txt")
	vm.activateView(nil, vm.activePaneState(), b.ID, false)
	assertRing(t, "new/focus", vm.ringSnapshot(), []string{b.ID, c.ID, a.ID})
	vm.ring = nil
	vm.focus = c.ID
	p0 := &paneState{ID: "pane-0", View: c.ID}
	vm.root = &treeNode{Pane: p0}
	vm.activePane = "pane-0"
	vm.tabs = []*areaTab{{ID: "tab-0", Root: vm.root, ActivePane: "pane-0", Focus: c.ID}}
	vm.activeTab = 0
	assertRing(t, "restore rebuild", vm.ringSnapshot(), []string{c.ID, a.ID, b.ID})
	vm.ringRemoveSet(map[string]bool{a.ID: true})
	assertRing(t, "remove set", vm.ringSnapshot(), []string{c.ID, b.ID})
}

func TestActivateViewRestoresOwnPlaceWithoutLeaking(t *testing.T) {
	t.Parallel()
	vm := newViewManager()
	a := vm.newView(viewKindEditable, "document", "a.txt")
	b := vm.newView(viewKindEditable, "document", "b.txt")
	c := vm.newView(viewKindEditable, "document", "c.txt")
	p := vm.activePaneState()
	if p == nil {
		t.Fatal("missing active pane")
	}
	if !vm.activateView(nil, p, a.ID, false) {
		t.Fatal("activate a failed")
	}
	p.ScrollX = 7
	p.ScrollY = 3
	if !vm.activateView(nil, p, a.ID, false) || p.ScrollX != 7 || p.ScrollY != 3 {
		t.Fatalf("same-view activation lost pane scroll: x=%d y=%d", p.ScrollX, p.ScrollY)
	}
	if !vm.activateView(nil, p, b.ID, false) {
		t.Fatal("activate b failed")
	}
	if p.ScrollX != 0 || p.ScrollY != 0 {
		t.Fatalf("view switch leaked pane scroll: x=%d y=%d", p.ScrollX, p.ScrollY)
	}
	if !vm.activateView(nil, p, a.ID, false) {
		t.Fatal("reactivate a failed")
	}
	if p.ScrollX != 7 || p.ScrollY != 3 {
		t.Fatalf("return to a lost its place: x=%d y=%d", p.ScrollX, p.ScrollY)
	}
	if !vm.activateView(nil, p, c.ID, false) || p.ScrollX != 0 || p.ScrollY != 0 {
		t.Fatalf("never-shown c inherited scroll: x=%d y=%d", p.ScrollX, p.ScrollY)
	}
}
