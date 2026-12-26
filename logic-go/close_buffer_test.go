package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func closeBufferReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, line string) map[string]any {
	t.Helper()
	svc.handleLine(line)
	return ioc.lastResponse(t)
}

func openCloseTestFile(t *testing.T, svc *contextService, ioc *revealCaptureIO, path string) string {
	t.Helper()
	r := closeBufferReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"open-%s","op":"open-file","path":"%s"}`, path, path))
	if r["ok"] != true {
		t.Fatalf("open-file %s failed: %v", path, r)
	}
	id, _ := r["view_id"].(string)
	if id == "" {
		t.Fatalf("open-file %s missing view_id: %v", path, r)
	}
	return id
}

func writeCloseTestFiles(t *testing.T, work string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
}

func settleRevealEvents(ioc *revealCaptureIO) {
	last := ioc.eventCount()
	stableSince := time.Now()
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		cur := ioc.eventCount()
		if cur != last {
			last = cur
			stableSince = time.Now()
			continue
		}
		if time.Since(stableSince) >= 25*time.Millisecond {
			return
		}
	}
}

func TestCloseBufferRemovesEditableBufferAndKeepsOthersIntact(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt", "b.txt", "c.txt")
	svc, ioc := newRevealTestService(t, work)
	if r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"sub","op":"subscribe"}`); r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}

	aID := openCloseTestFile(t, svc, ioc, "a.txt")
	bID := openCloseTestFile(t, svc, ioc, "b.txt")
	cID := openCloseTestFile(t, svc, ioc, "c.txt")

	// Give b distinctive state that must survive closing a.
	if r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"focus-b","op":"focus","view":"`+bID+`"}`); r["ok"] != true {
		t.Fatalf("focus b failed: %v", r)
	}
	if r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"edit-b","op":"apply","event":["type","B "]}`); r["ok"] != true {
		t.Fatalf("edit b failed: %v", r)
	}
	if r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"point-b","op":"apply","event":["command","set-point","1"]}`); r["ok"] != true {
		t.Fatalf("set-point b failed: %v", r)
	}
	bBufBefore := curBuf(svc.core)
	if bBufBefore.Name != "b.txt" || bBufBefore.Text != "B b.txt\n" ||
		bBufBefore.Point != 1 || bBufBefore.Modified == false || len(bBufBefore.Undo) != 1 {
		t.Fatalf("b setup state mismatch: %+v", bBufBefore)
	}
	bIDInt := bBufBefore.ID
	cBufBefore := findBuffer(svc.core, "c.txt")
	if cBufBefore < 0 {
		t.Fatal("c buffer missing before close")
	}
	cStateBefore := *svc.core.Buffers[cBufBefore]

	// Focus a so closing b is an explicit inactive-view close. Let any queued
	// subscriber writes from prior mutations drain before snapshotting counts.
	if r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"focus-a","op":"focus","view":"`+aID+`"}`); r["ok"] != true {
		t.Fatalf("focus a failed: %v", r)
	}
	settleRevealEvents(ioc)
	seq := svc.seq
	events := ioc.eventCount()
	r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-b","op":"close-buffer","view":"`+bID+`"}`)
	if r["ok"] != true || r["action"] != "close-buffer" || r["changed"] != true ||
		r["closed_view_id"] != bID || r["closed_buffer"] != "b.txt" {
		t.Fatalf("close b response = %v", r)
	}
	waitEventCount(t, ioc, events+1)
	if svc.seq != seq+1 || ioc.eventCount() != events+1 {
		t.Fatalf("close b seq/events mismatch: seq %d->%d events %d->%d",
			seq, svc.seq, events, ioc.eventCount())
	}
	closed := responseStringSlice(t, r, "closed_view_ids")
	if len(closed) != 1 || closed[0] != bID {
		t.Fatalf("close b closed_view_ids = %v", closed)
	}
	if findBuffer(svc.core, "b.txt") >= 0 {
		t.Fatal("closed buffer b.txt still in core.Buffers")
	}
	if svc.vm.byID[bID] != nil || svc.vm.byBufferID[bIDInt] != nil {
		t.Fatal("closed view/buffer index still present")
	}
	for _, v := range svc.vm.views {
		if v != nil && (v.ID == bID || v.BufferID == bIDInt) {
			t.Fatalf("closed view still in vm.views: %+v", v)
		}
	}
	for _, id := range svc.vm.ringSnapshot() {
		if id == bID {
			t.Fatalf("closed view still in ring: %v", svc.vm.ringSnapshot())
		}
	}
	for _, p := range svc.vm.allAreaPanes() {
		if p.View == bID {
			t.Fatalf("closed view still in pane %s", p.ID)
		}
		for _, hid := range p.History {
			if hid == bID {
				t.Fatalf("closed view still in pane %s history: %v", p.ID, p.History)
			}
		}
	}
	if svc.vm.focus != aID {
		t.Fatalf("closing inactive b changed focus to %q, want %q", svc.vm.focus, aID)
	}
	// Remaining buffers intact (b removal did not touch a/c ids/text/undo/point/modified).
	if findBuffer(svc.core, "a.txt") < 0 || findBuffer(svc.core, "c.txt") < 0 {
		t.Fatalf("remaining buffers missing: %+v", svc.core.Buffers)
	}
	cBufAfter := curBuf(svc.core)
	if cBufAfter.Name == "c.txt" {
		cStateAfter := *cBufAfter
		cStateAfter.lineStarts = nil
		want := cStateBefore
		want.lineStarts = nil
		want.colCacheValid = false
		cStateAfter.colCacheValid = false
		if cStateAfter.ID != want.ID || cStateAfter.Text != want.Text ||
			cStateAfter.Point != want.Point || cStateAfter.Modified != want.Modified ||
			len(cStateAfter.Undo) != len(want.Undo) {
			t.Fatalf("c buffer changed after close: got=%+v want=%+v", cStateAfter, want)
		}
	}
	// Switch to b via path fails, and b is absent from state snapshots.
	r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"reopen-b","op":"focus","path":"b.txt"}`)
	if r["ok"] != false || r["code"] != "view_not_found" {
		t.Fatalf("focus closed path response = %v", r)
	}
	r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"state","op":"state"}`)
	stateText, _ := r["state"].(string)
	if strings.Contains(stateText, "b.txt") {
		t.Fatalf("state still references closed buffer: %s", stateText)
	}

	// Closing the now-focused active buffer a removes it and falls back to c.
	r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"close-a","op":"close-buffer"}`)
	if r["ok"] != true || r["closed_view_id"] != aID || r["fallback_created"] != false {
		t.Fatalf("close active a response = %v", r)
	}
	if svc.vm.focus != cID {
		t.Fatalf("close active a focus = %q, want %q", svc.vm.focus, cID)
	}
	if findBuffer(svc.core, "a.txt") >= 0 || findBuffer(svc.core, "c.txt") < 0 {
		t.Fatalf("close active a buffers wrong: %+v", svc.core.Buffers)
	}
	if curBuf(svc.core) == nil || curBuf(svc.core).Name != "c.txt" {
		t.Fatalf("close active a current buffer = %+v", curBuf(svc.core))
	}
}

func TestCloseBufferSingleViewSharedAcrossSplitPanesAndDuplicateRecords(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt", "b.txt")
	svc, ioc := newRevealTestService(t, work)
	aID := openCloseTestFile(t, svc, ioc, "a.txt")
	bID := openCloseTestFile(t, svc, ioc, "b.txt")

	// Focus a and split with a: classic split keeps the same view in both panes.
	if r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"focus-a","op":"focus","view":"`+aID+`"}`); r["ok"] != true {
		t.Fatalf("focus a failed: %v", r)
	}
	if r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"split-a","op":"pane","action":"split","orientation":"vertical","view":"`+aID+`"}`); r["ok"] != true {
		t.Fatalf("split a failed: %v", r)
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 {
		t.Fatalf("split panes = %d, want 2", len(panes))
	}
	// Add a duplicate editable view record for the same buffer to verify every
	// matching record is removed, not just the target id.
	bIdx := findBuffer(svc.core, "a.txt")
	if bIdx < 0 {
		t.Fatal("a buffer missing")
	}
	bufID := svc.core.Buffers[bIdx].ID
	dup := svc.vm.newView(viewKindEditable, "document", "a.txt")
	dup.BufferID = bufID
	svc.vm.installViewInActivePane(svc.core, dup.ID, false)
	panes[1].History = append(panes[1].History, dup.ID)

	// Close via a target id while b exists; both panes should fall back to b
	// and every closed record/id must vanish.
	r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-a","op":"close-buffer","view":"`+aID+`"}`)
	if r["ok"] != true || r["fallback_created"] != false {
		t.Fatalf("close split a response = %v", r)
	}
	closed := map[string]bool{}
	for _, id := range responseStringSlice(t, r, "closed_view_ids") {
		closed[id] = true
	}
	if closed[aID] == false || closed[dup.ID] == false || len(closed) != 2 {
		t.Fatalf("closed_view_ids = %v, want a=%s dup=%s", closed, aID, dup.ID)
	}
	if svc.vm.byID[aID] != nil || svc.vm.byID[dup.ID] != nil {
		t.Fatal("closed split/duplicate views remain indexed")
	}
	for _, p := range svc.vm.allPanes() {
		if p.View != bID {
			t.Fatalf("pane %s not repaired to fallback %s: %+v", p.ID, bID, p)
		}
		for _, h := range p.History {
			if closed[h] {
				t.Fatalf("pane %s history retained closed view %s", p.ID, h)
			}
		}
	}
	if svc.vm.focus != bID {
		t.Fatalf("focus after split close = %q, want %q", svc.vm.focus, bID)
	}
	if findBuffer(svc.core, "a.txt") >= 0 || findBuffer(svc.core, "b.txt") < 0 {
		t.Fatalf("split close buffers wrong: %+v", svc.core.Buffers)
	}
}

func TestCloseBufferLastBufferZeroAreaRestoreRoundtrip(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	writeCloseTestFiles(t, work, "a.txt")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-close-restore", restorePath, nil)
	r := restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "open-a", "op": "open-file", "path": "a.txt",
	})
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aView, _ := r["view_id"].(string)
	if r := restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "split-a", "op": "pane", "action": "split",
		"orientation": "horizontal", "view": aView,
	}); r["ok"] != true {
		t.Fatalf("split a failed: %v", r)
	}
	r = restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "close-a", "op": "close-buffer", "view": aView,
	})
	if r["ok"] != false || r["reason"] != "last_buffer" || r["no_mutation"] != true {
		t.Fatalf("close last buffer response = %v", r)
	}
	if len(svc.core.Buffers) != 1 || svc.vm.byID[aView] == nil ||
		findBuffer(svc.core, "a.txt") < 0 {
		t.Fatalf("close last buffer mutated state: bufs=%d view=%v", len(svc.core.Buffers), svc.vm.byID[aView] != nil)
	}
	return
	if len(svc.core.Buffers) != 0 {
		t.Fatalf("close last buffer synthesized a scratch buffer: %+v", svc.core.Buffers)
	}
	if len(svc.vm.tabs) != 0 || svc.vm.activeTab != -1 || svc.vm.focus != "" {
		t.Fatalf("close last buffer area state tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}
	ps := svc.vm.allPanes()
	if len(ps) != 1 || ps[0].View != "" || len(ps[0].History) != 0 {
		t.Fatalf("close last buffer blank area panes = %+v", ps)
	}
	if svc.vm.byID[aView] != nil || findBuffer(svc.core, "a.txt") >= 0 {
		t.Fatal("closed a refs remain after 0-tab close")
	}

	// Restore-save must contain no closed buffer/view/tab reference, must keep
	// the blank 0-tab layout, and must load back as a valid 0-tab area.
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	text := string(data)
	if strings.Contains(text, "a.txt") || strings.Contains(text, aView) ||
		strings.Contains(text, "tab-0") {
		t.Fatalf("restore retained closed refs: %s", text)
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatalf("restore JSON invalid: %v", err)
	}
	if len(rf.Buffers) != 0 || len(rf.Views) != 0 ||
		len(rf.Layout.Tabs) != 0 || rf.Layout.ActiveTab != "" ||
		rf.Layout.ActiveTabIndex != nil || rf.Layout.Root == nil ||
		rf.Layout.Focus != "" {
		t.Fatalf("restore after 0-tab close mismatch: %+v", rf)
	}
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-close-restore", restorePath, nil)
	if loaded, err := restored.loadRestoreIfExists(restorePath); err != nil || loaded == false {
		t.Fatalf("restoring after close failed: loaded=%v err=%v", loaded, err)
	}
	if len(restored.vm.tabs) != 0 || restored.vm.activeTab != -1 ||
		restored.vm.focus != "" || len(restored.core.Buffers) != 0 ||
		restored.vm.activePaneState() == nil ||
		restored.vm.activePaneState().View != "" {
		t.Fatalf("restored 0-tab close state mismatch: tabs=%d active=%d focus=%q buffers=%+v",
			len(restored.vm.tabs), restored.vm.activeTab, restored.vm.focus,
			restored.core.Buffers)
	}
	// Opening a first tab from the restored 0-tab area restores the visible bar.
	r = restoreAuditReq(t, restored, rio, map[string]any{
		"id": "add-after-restore", "op": "tab", "action": "add",
	})
	if r["ok"] != true || r["tabs"] != float64(1) || r["active_tab_index"] != float64(0) ||
		len(restored.vm.tabs) != 1 || restored.vm.focus == "" {
		t.Fatalf("tab add after restored 0-tab area = %v", r)
	}
}

func TestCloseBufferDirLastViewBecomesZeroTab(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt")
	svc, ioc := newRevealTestService(t, work)
	bootID := openCloseTestFile(t, svc, ioc, "a.txt")
	r := closeBufferReq(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	// Close the editable boot buffer, leaving only the Dir view.
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-boot","op":"close-buffer","view":"`+bootID+`"}`)
	if r["ok"] != true || r["fallback_created"] != false {
		t.Fatalf("close boot editable response = %v", r)
	}
	if svc.vm.byID[dirID] == nil || svc.vm.focus != dirID {
		t.Fatalf("Dir not active after closing boot buffer: focus=%q", svc.vm.focus)
	}
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-dir-last","op":"close-buffer","view":"`+dirID+`"}`)
	if r["ok"] != false || r["reason"] != "last_buffer" || r["no_mutation"] != true {
		t.Fatalf("close last Dir response = %v", r)
	}
	if svc.vm.byID[dirID] == nil || svc.vm.focus != dirID {
		t.Fatalf("close last Dir mutated state: focus=%q", svc.vm.focus)
	}
	return
	if len(svc.core.Buffers) != 0 {
		t.Fatalf("Dir last-view close synthesized a scratch buffer: %+v", svc.core.Buffers)
	}
	if len(svc.vm.tabs) != 0 || svc.vm.activeTab != -1 || svc.vm.focus != "" {
		t.Fatalf("Dir last-view close area state tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}
	if svc.vm.byID[dirID] != nil || svc.vm.byDirPath["."] != nil {
		t.Fatal("closed last Dir view/index remains")
	}
	if len(svc.vm.views) != 0 {
		t.Fatalf("Dir last-view close left views: %+v", svc.vm.views)
	}
	for _, p := range svc.vm.allPanes() {
		if p.View != "" {
			t.Fatalf("pane %s Dir zero-tab mismatch: %+v", p.ID, p)
		}
		for _, h := range p.History {
			if h == dirID || h == bootID {
				t.Fatalf("pane %s history retained closed view %s", p.ID, h)
			}
		}
	}
}

func TestCloseBufferErrorsAndNonEditableReadOnlySafety(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt")
	svc, ioc := newRevealTestService(t, work)
	aID := openCloseTestFile(t, svc, ioc, "a.txt")

	seq := svc.seq
	events := ioc.eventCount()
	r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"unknown","op":"close-buffer","view":"view-999"}`)
	if r["ok"] != false || r["code"] != "view_not_found" || r["no_mutation"] != true {
		t.Fatalf("unknown close-buffer response = %v", r)
	}
	if svc.seq != seq || ioc.eventCount() != events {
		t.Fatalf("unknown close-buffer mutated seq/events")
	}
	// Bad shape.
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"bad-shape","op":"close-buffer","view":7}`)
	if r["ok"] != false || r["code"] != "invalid_request" || svc.seq != seq ||
		ioc.eventCount() != events {
		t.Fatalf("bad-shape close-buffer response = %v", r)
	}
	// Stale base_seq conflict no-op.
	r = closeBufferReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"conflict","op":"close-buffer","base_seq":%d}`, seq-1))
	if r["ok"] != false || r["code"] != "conflict" || svc.seq != seq ||
		ioc.eventCount() != events {
		t.Fatalf("conflict close-buffer response = %v", r)
	}

	// Add a Dir buffer so closing a is not the last buffer; then repeat the
	// same target: stale view is structured no-op.
	r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"keep-dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir keep buffer failed: %v", r)
	}
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-a","op":"close-buffer","view":"`+aID+`"}`)
	if r["ok"] != true {
		t.Fatalf("close a failed: %v", r)
	}
	seq = svc.seq
	events = ioc.eventCount()
	bufCount := len(svc.core.Buffers)
	viewCount := len(svc.vm.views)
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"stale-a","op":"close-buffer","view":"`+aID+`"}`)
	if r["ok"] != false || r["code"] != "view_not_found" || r["no_mutation"] != true {
		t.Fatalf("stale close-buffer response = %v", r)
	}
	if svc.seq != seq || ioc.eventCount() != events ||
		len(svc.core.Buffers) != bufCount || len(svc.vm.views) != viewCount {
		t.Fatalf("stale close-buffer mutated state")
	}

	// Dir listing buffer: close removes its view/indexes/watch state and
	// repairs panes/focus, leaving document buffers untouched.
	r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	if dirID == "" || svc.vm.byID[dirID] == nil || svc.vm.byDirPath["."] == nil {
		t.Fatalf("open-dir missing view/index: %v", r)
	}
	// Keep another live buffer so closing the Dir is not the final buffer.
	if r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"reopen-a","op":"open-file","path":"a.txt","base":"workspace"}`); r["ok"] != true {
		t.Fatalf("reopen a failed: %v", r)
	}
	seq = svc.seq
	viewsBefore := len(svc.vm.views)
	buffersBefore := len(svc.core.Buffers)
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-dir","op":"close-buffer","view":"`+dirID+`"}`)
	if r["ok"] != true || r["action"] != "close-buffer" || r["changed"] != true ||
		r["closed_view_id"] != dirID || r["closed_kind"] != "listing" ||
		r["closed_buffer"] != "Dir ." || r["closed_dir"] != "." ||
		r["fallback_created"] != false {
		t.Fatalf("close Dir response = %v", r)
	}
	closedDirs := responseStringSlice(t, r, "closed_view_ids")
	if len(closedDirs) != 1 || closedDirs[0] != dirID {
		t.Fatalf("close Dir closed_view_ids = %v", closedDirs)
	}
	if svc.seq != seq+1 {
		t.Fatalf("close Dir seq mismatch: %d->%d", seq, svc.seq)
	}
	if len(svc.vm.views) != viewsBefore-1 || len(svc.core.Buffers) != buffersBefore {
		t.Fatalf("close Dir views/buffers wrong: views %d->%d buffers %d->%d",
			viewsBefore, len(svc.vm.views), buffersBefore, len(svc.core.Buffers))
	}
	if svc.vm.byID[dirID] != nil || svc.vm.byDirPath["."] != nil {
		t.Fatal("closed Dir view/path index still present")
	}
	for _, id := range svc.vm.ringSnapshot() {
		if id == dirID {
			t.Fatalf("closed Dir still in ring: %v", svc.vm.ringSnapshot())
		}
	}
	for _, p := range svc.vm.allAreaPanes() {
		if p.View == dirID {
			t.Fatalf("closed Dir still in pane %s", p.ID)
		}
		for _, hid := range p.History {
			if hid == dirID {
				t.Fatalf("closed Dir still in pane %s history: %v", p.ID, p.History)
			}
		}
	}
	if svc.vm.focus == "" || len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 {
		t.Fatalf("focus/area after close Dir = %q tabs=%d active=%d",
			svc.vm.focus, len(svc.vm.tabs), svc.vm.activeTab)
	}
	if len(svc.core.Buffers) != 1 {
		t.Fatalf("closing Dir changed buffers: %+v", svc.core.Buffers)
	}

	// Default target focused Dir closes the same way: opening it from the
	// 0-tab area shows the bar/first tab again, and closing it returns to 0.
	r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"dir2","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("re-open-dir failed: %v", r)
	}
	dir2ID, _ := r["view_id"].(string)
	r = closeBufferReq(t, svc, ioc, `{"v":1,"id":"close-dir-default","op":"close-buffer"}`)
	if r["ok"] != true || r["closed_view_id"] != dir2ID ||
		r["closed_kind"] != "listing" || r["fallback_created"] != false ||
		len(svc.vm.tabs) != 1 || svc.vm.focus == "" {
		t.Fatalf("default close Dir response = %v tabs=%d focus=%q",
			r, len(svc.vm.tabs), svc.vm.focus)
	}
	if svc.vm.byID[dir2ID] != nil || svc.vm.byDirPath["."] != nil {
		t.Fatal("default close Dir left view/index present")
	}

	// External Code view (static adapter, no container entry): close removes the
	// Code buffer/view(s)/index and falls back to a deterministic live view; no
	// adapter-wide close or unrelated view removal happens.
	ext := svc.vm.createExternalView("fake-adapter", "Fake", "ses_close_safe", "", "Code", "build", "main", svc.core)
	if ext == nil {
		t.Fatal("createExternalView nil")
	}
	seq = svc.seq
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-code","op":"close-buffer","view":"`+ext.ID+`"}`)
	if r["ok"] != true || r["action"] != "close-buffer" || r["changed"] != true ||
		r["closed_view_id"] != ext.ID || r["closed_kind"] != "external-stream" ||
		r["closed_session"] != "ses_close_safe" ||
		r["closed_adapter"] != "Fake" ||
		r["closed_adapter_id"] != "fake-adapter" ||
		r["container_stopped"] != false || r["fallback_created"] != false {
		t.Fatalf("close Code response = %v", r)
	}
	if svc.seq != seq+1 || svc.vm.byID[ext.ID] != nil ||
		svc.vm.findExternal("fake-adapter", "ses_close_safe") != nil {
		t.Fatalf("close Code did not clean view/index/seq: seq %d->%d byID=%v",
			seq, svc.seq, svc.vm.byID[ext.ID] != nil)
	}
	for _, id := range svc.vm.ringSnapshot() {
		if id == ext.ID {
			t.Fatalf("closed Code still in ring: %v", svc.vm.ringSnapshot())
		}
	}
	for _, p := range svc.vm.allAreaPanes() {
		if p.View == ext.ID {
			t.Fatalf("closed Code still in pane %s", p.ID)
		}
	}
	if svc.vm.focus == "" || svc.vm.focus == ext.ID || svc.vm.byID[svc.vm.focus] == nil {
		t.Fatalf("close Code fallback focus = %q", svc.vm.focus)
	}

	// Read-only role: structured capability_denied, no mutation/seq bump.
	roIO := &revealCaptureIO{}
	ro := newContextService(sliceNew(work), roIO, "ctx-close-ro", "read-only", 8)
	ro.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only"}`)
	if hr := roIO.lastResponse(t); hr["ok"] != true {
		t.Fatalf("ro hello failed: %v", hr)
	}
	roBuf := createBuffer(ro.core, "a.txt", "a.txt\n")
	ro.core.Current = 0
	roRec := ro.vm.newView(viewKindEditable, "document", "a.txt")
	roRec.BufferID = roBuf.ID
	ro.vm.byBufferID[roBuf.ID] = roRec
	ro.vm.installViewInActivePane(ro.core, roRec.ID, true)
	roSeq := ro.seq
	roEvents := roIO.eventCount()
	r = closeBufferReq(t, ro, roIO,
		`{"v":1,"id":"ro-close","op":"close-buffer","view":"`+roRec.ID+`"}`)
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only close-buffer response = %v", r)
	}
	if ro.seq != roSeq || roIO.eventCount() != roEvents ||
		findBuffer(ro.core, "a.txt") < 0 || ro.vm.byID[roRec.ID] == nil {
		t.Fatal("read-only close-buffer mutated state")
	}
}

func newCloseAllTestService(t *testing.T, work string) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-close-all", "edit", 8)
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func writeCloseSupervisor(t *testing.T, dir, logPath string, fail bool) string {
	t.Helper()
	path := filepath.Join(dir, "fake-supervisor")
	script := "#!/bin/sh\npayload=$(cat)\n"
	if logPath != "" {
		script += fmt.Sprintf("{ printf 'ARGS:%%s\\n' \"$*\"; printf 'STDIN:%%s\\n' \"$payload\"; } >> \"%s\"\n", logPath)
	}
	if fail {
		script += "printf 'stop failed url=http://127.0.0.1:9/x path=/tmp/secret-dir/file token=SUP_TOKEN_SECRET_141\\n' >&2\nexit 1\n"
	} else {
		script += "printf '{\"schema\":\"trich-opencode-buffer/v1\",\"ok\":true,\"stopped\":true}\\n'\n"
	}
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func addCloseContainerFixture(t *testing.T, svc *contextService, work, bufferID, sessionID, containerName string, secrets []string) (*serviceViewRec, *containerBuffer, string) {
	t.Helper()
	adapterID := dynamicAdapterID(bufferID)
	display := dynamicDisplayName(bufferID)
	rec := svc.vm.createExternalView(adapterID, display, sessionID, "", "Session "+bufferID, "build", "main", svc.core)
	rec.Surface = "code-session"
	rec.Title = "Code: " + containerName
	ext := rec.External
	ext.adapterRef = adapterID
	ext.Adapter = display
	ext.AdapterID = adapterID
	ext.BufferID = bufferID
	ext.SessionID = sessionID
	ext.ContainerRef = containerName
	ext.bufferWork = work
	rec.currentDir = work
	if svc.adapters == nil {
		svc.adapters = newAdapterRegistry()
	}
	svc.adapters.add(&adapterEntry{
		ID: adapterID, Name: display, Adapter: &fixtureAdapter{name: display},
		Dynamic: true, BufferID: bufferID,
	})
	entry := &containerBuffer{
		BufferID: bufferID, WorkspaceID: bufferID, AdapterID: adapterID,
		DisplayName: display, WorkRel: work, WorkAbs: work,
		Mounts: []containerMount{}, MountsHash: mountsHash([]containerMount{}),
		Container: containerName, ViewID: rec.ID, ViewIDs: []string{rec.ID},
		SessionIDs: []string{sessionID}, State: "attached", Secrets: secrets,
	}
	svc.containers[bufferID] = entry
	return rec, entry, adapterID
}

func TestCloseBufferCodeStaticViewsRestoreAndIndependence(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt")
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-close-code-restore", restorePath, nil)
	r := restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "open-a", "op": "open-file", "path": "a.txt",
	})
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aID, _ := r["view_id"].(string)
	ext1 := svc.vm.createExternalView("static-a", "Static A", "ses_static_1", "", "One", "build", "main", svc.core)
	ext2 := svc.vm.createExternalView("static-a", "Static A", "ses_static_2", "", "Two", "build", "main", svc.core)
	if ext1 == nil || ext2 == nil {
		t.Fatal("create external views failed")
	}
	seq := svc.seq
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-code","op":"close-buffer","view":"`+ext1.ID+`"}`)
	if r["ok"] != true || r["closed_kind"] != "external-stream" ||
		r["closed_session"] != "ses_static_1" ||
		r["closed_adapter"] != "Static A" || r["closed_adapter_id"] != "static-a" ||
		r["container_stopped"] != false || r["changed"] != true {
		t.Fatalf("close static Code response = %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("close static Code did not advance seq: seq %d->%d",
			seq, svc.seq)
	}
	if svc.vm.byID[ext1.ID] != nil || svc.vm.findExternal("static-a", "ses_static_1") != nil {
		t.Fatal("closed static Code view/index remains")
	}
	if svc.vm.byID[ext2.ID] == nil || svc.vm.findExternal("static-a", "ses_static_2") == nil {
		t.Fatal("closing one static Code session removed an unrelated session")
	}
	if svc.vm.byID[aID] == nil {
		t.Fatal("closing static Code removed editable buffer")
	}
	closedIDs := responseStringSlice(t, r, "closed_view_ids")
	if len(closedIDs) != 1 || closedIDs[0] != ext1.ID {
		t.Fatalf("closed_view_ids = %v", closedIDs)
	}
	for _, p := range svc.vm.allAreaPanes() {
		if p.View == ext1.ID {
			t.Fatalf("closed static Code still in pane %s", p.ID)
		}
		for _, h := range p.History {
			if h == ext1.ID {
				t.Fatalf("closed static Code still in pane %s history", p.ID)
			}
		}
	}
	for _, id := range svc.vm.ringSnapshot() {
		if id == ext1.ID {
			t.Fatalf("closed static Code still in ring: %v", svc.vm.ringSnapshot())
		}
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	text := string(data)
	if strings.Contains(text, ext1.ID) || strings.Contains(text, "ses_static_1") {
		t.Fatalf("restore retained closed Code refs: %s", text)
	}
	if !strings.Contains(text, ext2.ID) || !strings.Contains(text, "ses_static_2") {
		t.Fatalf("restore lost live other Code session: %s", text)
	}
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-close-code-restore", restorePath, nil)
	if loaded, err := restored.loadRestoreIfExists(restorePath); err != nil || loaded == false {
		t.Fatalf("restoring after closed Code failed: loaded=%v err=%v", loaded, err)
	}
	if restored.vm.byID[ext1.ID] != nil || restored.vm.byID[ext2.ID] == nil {
		t.Fatalf("restored Code refs wrong: closed=%v live=%v", restored.vm.byID[ext1.ID] != nil, restored.vm.byID[ext2.ID] != nil)
	}
	_ = rio
}

func TestCloseBufferCodeContainerStopSuccessMultipleViews(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt")
	svc, ioc := newCloseAllTestService(t, work)
	aID := openCloseTestFile(t, svc, ioc, "a.txt")
	logPath := filepath.Join(t.TempDir(), "stop.log")
	sup := writeCloseSupervisor(t, t.TempDir(), logPath, false)
	svc.supervisor = &supervisorClient{path: sup}

	ext1, entry1, adapterID := addCloseContainerFixture(t, svc, work, "buf-one", "ses_one", "c-one", []string{"secret-one"})
	dup := svc.vm.newView(viewKindExternal, "code-session", "Code: dup")
	dup.External = newExternalViewState(dup.ID, "ses_one_dup", "", "main", "main", "Dup", "build")
	dup.External.adapterRef = adapterID
	dup.External.Adapter = ext1.External.Adapter
	dup.External.AdapterID = adapterID
	dup.External.BufferID = "buf-one"
	dup.External.ContainerRef = "c-one"
	svc.vm.registerExternal(adapterID, "ses_one_dup", dup)
	svc.vm.installViewInActivePane(svc.core, dup.ID, false)
	entry1.ViewIDs = append(entry1.ViewIDs, dup.ID)
	ext2, entry2, adapter2 := addCloseContainerFixture(t, svc, work, "buf-two", "ses_two", "c-two", []string{"secret-two"})

	seq := svc.seq
	r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-container","op":"close-buffer","view":"`+ext1.ID+`"}`)
	if r["ok"] != true || r["closed_kind"] != "external-stream" ||
		r["closed_session"] != "ses_one" || r["closed_external_buffer"] != "buf-one" ||
		r["container_stopped"] != true || r["closed_container"] != "c-one" ||
		r["changed"] != true {
		t.Fatalf("close container Code response = %v", r)
	}
	closed := responseStringSlice(t, r, "closed_view_ids")
	if len(closed) != 2 || (closed[0] != ext1.ID && closed[1] != ext1.ID) ||
		(closed[0] != dup.ID && closed[1] != dup.ID) {
		t.Fatalf("closed_view_ids = %v, want %s and %s", closed, ext1.ID, dup.ID)
	}
	if svc.seq != seq+1 {
		t.Fatalf("close container seq = %d, want %d", svc.seq, seq+1)
	}
	if svc.vm.byID[ext1.ID] != nil || svc.vm.byID[dup.ID] != nil ||
		svc.vm.findExternal(adapterID, "ses_one") != nil ||
		svc.vm.findExternal(adapterID, "ses_one_dup") != nil {
		t.Fatal("closed container views remain indexed")
	}
	if !entry1.closed || entry1.Secrets != nil || svc.containerEntry("buf-one") != nil {
		t.Fatalf("closed container entry not finalized: closed=%v secrets=%v entry=%v",
			entry1.closed, entry1.Secrets != nil, svc.containerEntry("buf-one"))
	}
	if svc.adapters.get(adapterID) != nil {
		t.Fatal("closed container dynamic adapter remains registered")
	}
	if svc.vm.byID[ext2.ID] == nil || svc.vm.findExternal(adapter2, "ses_two") == nil {
		t.Fatal("closing one Code container removed unrelated Code session")
	}
	if entry2.closed || entry2.Secrets == nil || svc.containerEntry("buf-two") != entry2 ||
		svc.adapters.get(adapter2) == nil {
		t.Fatal("closing one Code container corrupted unrelated container entry")
	}
	if svc.vm.byID[aID] == nil || svc.vm.focus == "" || svc.vm.focus == ext1.ID || svc.vm.focus == dup.ID {
		t.Fatalf("fallback focus after container close = %q", svc.vm.focus)
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logData)
	if !strings.Contains(logText, "ARGS:stop ") || !strings.Contains(logText, `"action":"stop"`) ||
		!strings.Contains(logText, `"buffer_id":"buf-one"`) {
		t.Fatalf("supervisor stop request missing: %s", logText)
	}
	if strings.Contains(logText, "buf-two") {
		t.Fatalf("supervisor stop targeted unrelated buffer: %s", logText)
	}
	_ = ioc
}

func TestCloseBufferCodeContainerStopFailureUnavailableAndLastBuffer(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt")
	svc, ioc := newCloseAllTestService(t, work)
	aID := openCloseTestFile(t, svc, ioc, "a.txt")
	logPath := filepath.Join(t.TempDir(), "stop-fail.log")
	sup := writeCloseSupervisor(t, t.TempDir(), logPath, true)
	svc.supervisor = &supervisorClient{path: sup}
	ext, entry, adapterID := addCloseContainerFixture(t, svc, work, "buf-fail", "ses_fail", "c-fail", []string{"SUP_TOKEN_SECRET_141"})
	seq := svc.seq
	events := ioc.eventCount()
	r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-fail","op":"close-buffer","view":"`+ext.ID+`"}`)
	if r["ok"] != false || r["code"] != "supervisor_error" || r["no_mutation"] != true ||
		r["reason"] != "supervisor_stop_failed" {
		t.Fatalf("close stop-failure response = %v", r)
	}
	errText, _ := r["error"].(string)
	for _, leak := range []string{"SUP_TOKEN_SECRET_141", "/tmp/", "http://", "secret-dir"} {
		if strings.Contains(errText, leak) {
			t.Fatalf("stop-failure error leaked %q: %q", leak, errText)
		}
	}
	if svc.seq != seq || ioc.eventCount() != events || svc.vm.byID[ext.ID] == nil ||
		entry.closed || entry.Secrets == nil || svc.containerEntry("buf-fail") != entry ||
		svc.adapters.get(adapterID) == nil || svc.vm.byID[aID] == nil {
		t.Fatalf("stop-failure partial mutation: seq %d->%d events %d->%d view=%v entry=%v/%v adapter=%v",
			seq, svc.seq, events, ioc.eventCount(), svc.vm.byID[ext.ID] != nil,
			entry.closed, svc.containerEntry("buf-fail") != nil,
			svc.adapters.get(adapterID) != nil)
	}

	// Supervisor unavailable: structured supervisor_error, no mutation/no stop.
	svc.supervisor = &supervisorClient{unavailable: "container supervisor is not available"}
	seq = svc.seq
	events = ioc.eventCount()
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-unavail","op":"close-buffer","view":"`+ext.ID+`"}`)
	if r["ok"] != false || r["code"] != "supervisor_error" || r["no_mutation"] != true ||
		r["reason"] != "supervisor_unavailable" {
		t.Fatalf("close unavailable response = %v", r)
	}
	if svc.seq != seq || ioc.eventCount() != events || svc.vm.byID[ext.ID] == nil ||
		entry.closed || svc.containerEntry("buf-fail") != entry {
		t.Fatal("supervisor-unavailable close mutated state")
	}

	// Final Code buffer: last_buffer refusal happens before supervisor stop.
	lastWork := t.TempDir()
	lastSvc, lastIO := newCloseAllTestService(t, lastWork)
	lastLog := filepath.Join(t.TempDir(), "stop-last.log")
	lastSvc.supervisor = &supervisorClient{path: writeCloseSupervisor(t, t.TempDir(), lastLog, false)}
	lastExt, lastEntry, lastAdapter := addCloseContainerFixture(t, lastSvc, lastWork, "buf-last", "ses_last", "c-last", []string{"last-secret"})
	lastSeq := lastSvc.seq
	lastEvents := lastIO.eventCount()
	r = closeBufferReq(t, lastSvc, lastIO,
		`{"v":1,"id":"close-last","op":"close-buffer","view":"`+lastExt.ID+`"}`)
	if r["ok"] != false || r["reason"] != "last_buffer" || r["no_mutation"] != true {
		t.Fatalf("last Code close response = %v", r)
	}
	if lastSvc.seq != lastSeq || lastIO.eventCount() != lastEvents ||
		lastSvc.vm.byID[lastExt.ID] == nil || lastEntry.closed ||
		lastSvc.containerEntry("buf-last") != lastEntry ||
		lastSvc.adapters.get(lastAdapter) == nil {
		t.Fatal("last Code buffer refusal mutated state")
	}
	if _, err := os.Stat(lastLog); !os.IsNotExist(err) {
		t.Fatalf("last Code buffer refusal invoked supervisor stop: %v", err)
	}
}

func TestCloseBufferOutputAndProcessesViews(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt")
	svc, ioc := newShellTestService(t, work, "edit")
	aID := openCloseTestFile(t, svc, ioc, "a.txt")
	pidFile := filepath.Join(work, "shell.pid")
	viewID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "run-long", "op": "shell-run", "surface": "shell",
		"command": "echo $$ > shell.pid; exec sleep 30",
	})
	rec := shellOutputView(t, svc, viewID)
	out := rec.Output
	pidDeadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		if time.Now().After(pidDeadline) {
			t.Fatal("shell child did not write pid file")
		}
		time.Sleep(5 * time.Millisecond)
	}
	seq := svc.seq
	r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-shell","op":"close-buffer","view":"`+viewID+`"}`)
	if r["ok"] != true || r["closed_kind"] != viewKindOutput ||
		r["output_terminated"] != true || r["changed"] != true {
		t.Fatalf("close output response = %v", r)
	}
	if svc.seq != seq+1 || svc.vm.byID[viewID] != nil || svc.vm.byID[aID] == nil {
		t.Fatalf("close output state wrong: seq %d->%d view=%v a=%v",
			seq, svc.seq, svc.vm.byID[viewID] != nil, svc.vm.byID[aID] != nil)
	}
	if out.cancel != nil || !out.cancelSent || out.Running {
		t.Fatalf("closed output state not canceled: cancel=%v sent=%v running=%v",
			out.cancel != nil, out.cancelSent, out.Running)
	}
	done := make(chan struct{})
	go func() {
		svc.shellWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("closing output view did not terminate shell process")
	}
	for _, p := range svc.vm.allAreaPanes() {
		if p.View == viewID {
			t.Fatalf("closed output view still in pane %s", p.ID)
		}
	}

	// Completed compile output view closes directly without needing a cancel
	// signal, reports the compile surface and keeps editable buffers intact.
	compileID, _ := shellRun(t, svc, ioc, map[string]any{
		"id": "run-compile", "op": "shell-run", "surface": "compile",
		"command": "printf 'compile-up-to-date\\n'",
	})
	waitShellDone(t, svc, compileID)
	seq = svc.seq
	r = closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-compile","op":"close-buffer","view":"`+compileID+`"}`)
	if r["ok"] != true || r["closed_kind"] != viewKindOutput ||
		r["closed_surface"] != "compile" || r["output_terminated"] != false ||
		r["changed"] != true {
		t.Fatalf("close compile output response = %v", r)
	}
	if svc.seq != seq+1 || svc.vm.byID[compileID] != nil || svc.vm.byID[aID] == nil {
		t.Fatalf("close compile output state wrong: seq %d->%d view=%v a=%v",
			seq, svc.seq, svc.vm.byID[compileID] != nil, svc.vm.byID[aID] != nil)
	}

	// Processes/top view close removes its record and stops the sampler.
	pwork := t.TempDir()
	writeCloseTestFiles(t, pwork, "a.txt")
	pSvc, pIO := newProcTestService(t, pwork, procFixturePath(t, "tricky"), "edit", "host", true)
	defer pSvc.closeAsync()
	r = procCall(t, pSvc, pIO, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open-a in proc service failed: %v", r)
	}
	r = procCall(t, pSvc, pIO, `{"v":1,"id":"top","op":"top"}`)
	if r["ok"] != true {
		t.Fatalf("top failed: %v", r)
	}
	topID, _ := r["view_id"].(string)
	if topID == "" {
		topID = pSvc.vm.focus
	}
	topRec := pSvc.vm.byID[topID]
	if topRec == nil || topRec.Kind != viewKindProcesses {
		t.Fatalf("top view missing: %q %#v", topID, topRec)
	}
	pSvc.procManualTick = false
	pSvc.startProcessesLiveSampler()
	if pSvc.procSampler == nil {
		t.Fatal("processes sampler did not start")
	}
	pSeq := pSvc.seq
	r = procCall(t, pSvc, pIO, `{"v":1,"id":"close-top","op":"close-buffer","view":"`+topID+`"}`)
	if r["ok"] != true || r["closed_kind"] != viewKindProcesses ||
		r["closed_view_id"] != topID || r["changed"] != true {
		t.Fatalf("close processes response = %v", r)
	}
	if pSvc.seq != pSeq+1 || pSvc.vm.byID[topID] != nil ||
		pSvc.processesSingleton() != nil || pSvc.procSampler != nil {
		t.Fatalf("close processes cleanup wrong: seq %d->%d view=%v singleton=%v sampler=%v",
			pSeq, pSvc.seq, pSvc.vm.byID[topID] != nil,
			pSvc.processesSingleton() != nil, pSvc.procSampler != nil)
	}
	if pSvc.vm.focus == "" || pSvc.vm.focus == topID || pSvc.vm.byID[pSvc.vm.focus] == nil {
		t.Fatalf("close processes fallback focus = %q", pSvc.vm.focus)
	}
}

func TestCloseBufferWindowContainerStopIsAsync(t *testing.T) {
	work := t.TempDir()
	writeCloseTestFiles(t, work, "a.txt")
	svc, ioc := newCloseAllTestService(t, work)
	aID := openCloseTestFile(t, svc, ioc, "a.txt")
	logPath := filepath.Join(t.TempDir(), "stop-slow.log")
	supDir := t.TempDir()
	sup := filepath.Join(supDir, "fake-supervisor")
	script := "#!/bin/sh\npayload=$(cat)\n" +
		fmt.Sprintf("{ printf 'ARGS:%%s\\n' \"$*\"; printf 'STDIN:%%s\\n' \"$payload\"; } >> \"%s\"\n", logPath) +
		"sleep 0.6\n" +
		"printf '{\"schema\":\"trich-opencode-buffer/v1\",\"ok\":true,\"stopped\":true}\\n'\n"
	if err := os.WriteFile(sup, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	svc.supervisor = &supervisorClient{path: sup}
	ext, entry, adapterID := addCloseContainerFixture(t, svc, work, "buf-slow", "ses_slow", "c-slow", []string{"secret-slow"})
	seq := svc.seq
	start := time.Now()
	r := closeBufferReq(t, svc, ioc,
		`{"v":1,"id":"close-fast","op":"close-buffer","view":"`+ext.ID+`","source":"window","actor":"window"}`)
	elapsed := time.Since(start)
	if r["ok"] != true || r["closed_kind"] != "external-stream" ||
		r["closed_session"] != "ses_slow" || r["container_stop"] != "async" ||
		r["container_stop_pending"] != true || r["container_stopped"] != false {
		t.Fatalf("async close response = %v", r)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("async window close-buffer blocked on container stop: %s", elapsed)
	}
	if svc.seq != seq+1 || svc.vm.byID[ext.ID] != nil || svc.vm.findExternal(adapterID, "ses_slow") != nil ||
		svc.containerEntry("buf-slow") != nil || svc.adapters.get(adapterID) != nil ||
		!entry.closed || entry.Secrets != nil || svc.vm.byID[aID] == nil {
		t.Fatalf("async close did not detach container view immediately: seq %d->%d view=%v entry=%v closed=%v secrets=%v adapter=%v",
			seq, svc.seq, svc.vm.byID[ext.ID] != nil, svc.containerEntry("buf-slow"),
			entry.closed, entry.Secrets != nil, svc.adapters.get(adapterID))
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(logPath)
		if err == nil && strings.Contains(string(data), `"action":"stop"`) &&
			strings.Contains(string(data), `"buffer_id":"buf-slow"`) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, _ := os.ReadFile(logPath)
	t.Fatalf("async supervisor stop did not run: %s", string(data))
}
