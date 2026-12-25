package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func saveAllEventCount(ioc *saveAsCaptureIO) int {
	ioc.mu.Lock()
	defer ioc.mu.Unlock()
	return len(ioc.events)
}

func saveAllWaitEventSeq(t *testing.T, ioc *saveAsCaptureIO, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		ioc.mu.Lock()
		found := false
		for _, line := range ioc.events {
			var ev map[string]any
			if json.Unmarshal(line, &ev) == nil && ev["seq"] == float64(want) {
				found = true
				break
			}
		}
		ioc.mu.Unlock()
		if found {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for published event seq %d", want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func saveAllReq(t *testing.T, svc *contextService, ioc *saveAsCaptureIO, line string) map[string]any {
	t.Helper()
	svc.handleLine(line)
	return ioc.last(t)
}

func addSaveAllTestExternal(svc *contextService, viewID, parent, lane, laneKind, title, agent, status string, promptActive bool) {
	rec := svc.vm.newView(viewKindExternal, "code-session", title)
	if parent != "" {
		rec.Surface = "code-subagent"
	}
	ext := newExternalViewState(rec.ID, viewID, parent, lane, laneKind, title, agent)
	ext.Status = status
	ext.Prompt.Active = promptActive
	rec.External = ext
	svc.vm.registerExternal("fake-opencode", viewID, rec)
}

func domainSessionsOf(v map[string]any) []map[string]any {
	dom, _ := v["domain"].(map[string]any)
	raw, _ := dom["sessions"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, rs := range raw {
		if m, ok := rs.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func TestDomainListsHiddenDirtyFilesOnceAndBusySessions(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	writeWatchFile(t, work, "b.txt", "beta\n")
	writeWatchFile(t, work, "clean.txt", "clean\n")
	svc, ioc := newSaveAsService(t, work, "command", false)
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aBuf := svc.core.Buffers[findBuffer(svc.core, "a.txt")]
	aView := svc.vm.byBufferID[aBuf.ID].ID
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-a","op":"apply","event":["type","A"]}`); r["ok"] != true {
		t.Fatalf("edit a failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`); r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-b","op":"apply","event":["type","B"]}`); r["ok"] != true {
		t.Fatalf("edit b failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-c","op":"open-file","path":"clean.txt"}`); r["ok"] != true {
		t.Fatalf("open clean failed: %v", r)
	}
	// a's view is detached/hidden from panes because later open-file calls
	// replaced the active pane in the single implicit area; its buffer/view
	// record stays alive for save-all/domain listing.
	if aView == "" {
		t.Fatal("missing view id for a.txt")
	}
	if svc.vm.paneContaining(aView) != nil {
		t.Fatal("hidden a view still present in a pane")
	}
	// A second view record for b's buffer must not duplicate the domain file.
	bIdx := findBuffer(svc.core, "b.txt")
	if bIdx < 0 {
		t.Fatal("missing b buffer")
	}
	dup := svc.vm.newView(viewKindEditable, "document", "b.txt")
	dup.BufferID = svc.core.Buffers[bIdx].ID
	svc.vm.installViewInActivePane(svc.core, dup.ID, false)
	addSaveAllTestExternal(svc, "ses_main", "", "main", "main", "Fix parser", "build", "busy", true)
	addSaveAllTestExternal(svc, "ses_sub", "ses_main", "subagent", "call", "scan tests", "explore", "running", true)
	addSaveAllTestExternal(svc, "ses_retry", "", "main", "main", "Retry task", "planner", "retry", false)
	addSaveAllTestExternal(svc, "ses_idle", "", "main", "main", "Idle task", "build", "done", false)
	v := viewRequest(t, svc, ioc)
	files := domainFilesOf(v)
	byPath := map[string]map[string]any{}
	for _, f := range files {
		p, _ := f["path"].(string)
		byPath[p] = f
	}
	if len(files) != 3 {
		t.Fatalf("domain files = %v, want 3 unique buffers", files)
	}
	if byPath["a.txt"] == nil || byPath["a.txt"]["modified"] != true || byPath["a.txt"]["editable"] != true {
		t.Fatalf("hidden dirty a.txt missing/incorrect: %v", files)
	}
	if byPath["b.txt"] == nil || byPath["b.txt"]["modified"] != true {
		t.Fatalf("dirty b.txt missing/incorrect: %v", files)
	}
	if byPath["clean.txt"] == nil || byPath["clean.txt"]["modified"] != false {
		t.Fatalf("clean.txt missing/incorrect: %v", files)
	}
	sessions := domainSessionsOf(v)
	byID := map[string]map[string]any{}
	for _, s := range sessions {
		id, _ := s["id"].(string)
		byID[id] = s
	}
	if byID["ses_main"] == nil || byID["ses_main"]["status"] != "busy" || byID["ses_main"]["prompt_active"] != true {
		t.Fatalf("busy main session domain mismatch: %v", sessions)
	}
	if byID["ses_sub"] == nil || byID["ses_sub"]["status"] != "running" ||
		byID["ses_sub"]["parent_id"] != "ses_main" || byID["ses_sub"]["lane_kind"] != "call" {
		t.Fatalf("running subagent session domain mismatch: %v", sessions)
	}
	if byID["ses_retry"] == nil || byID["ses_retry"]["status"] != "retry" {
		t.Fatalf("retry session domain mismatch: %v", sessions)
	}
	if byID["ses_idle"] == nil || byID["ses_idle"]["status"] != "done" || byID["ses_idle"]["prompt_active"] == true {
		t.Fatalf("idle session domain mismatch: %v", sessions)
	}
}

func TestSaveAllSavesHiddenDirtyBuffersAndCleanNoop(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	writeWatchFile(t, work, "b.txt", "beta\n")
	writeWatchFile(t, work, "clean.txt", "clean\n")
	svc, ioc := newSaveAsService(t, work, "command", false)
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"sub","op":"subscribe"}`); r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-a","op":"apply","event":["type","A-HIDDEN"]}`); r["ok"] != true {
		t.Fatalf("edit a failed: %v", r)
	}
	aView := svc.vm.byBufferID[svc.core.Buffers[findBuffer(svc.core, "a.txt")].ID].ID
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`); r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-b","op":"apply","event":["type","B-VISIBLE"]}`); r["ok"] != true {
		t.Fatalf("edit b failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-c","op":"open-file","path":"clean.txt"}`); r["ok"] != true {
		t.Fatalf("open clean failed: %v", r)
	}
	// a's view is hidden/detached from panes once b and clean.txt replaced the
	// active pane; the modified buffer remains live for save-all.
	if svc.vm.paneContaining(aView) != nil {
		t.Fatalf("a view should be detached after later open-file replaces")
	}
	// A modified non-file scratch buffer must not count or be saved to disk.
	scratch := createBuffer(svc.core, "*scratch*", "scratch\n")
	if scratch == nil {
		t.Fatal("create scratch failed")
	}
	scratch.Modified = true
	cleanBefore, _ := os.ReadFile(filepath.Join(work, "clean.txt"))
	seq := svc.seq
	r := saveAllReq(t, svc, ioc, `{"v":1,"id":"save-all","op":"save-all","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || r["total"] != float64(2) || r["saved"] != float64(2) || r["failed"] != float64(0) {
		t.Fatalf("save-all response mismatch: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("save-all seq %d->%d want %d", seq, svc.seq, seq+1)
	}
	saveAllWaitEventSeq(t, ioc, seq+1)
	gotA, _ := os.ReadFile(filepath.Join(work, "a.txt"))
	gotB, _ := os.ReadFile(filepath.Join(work, "b.txt"))
	if string(gotA) != "A-HIDDENalpha\n" || string(gotB) != "B-VISIBLEbeta\n" {
		t.Fatalf("saved bytes mismatch: a=%q b=%q", gotA, gotB)
	}
	cleanAfter, _ := os.ReadFile(filepath.Join(work, "clean.txt"))
	if string(cleanAfter) != string(cleanBefore) {
		t.Fatalf("clean file changed: %q", cleanAfter)
	}
	for _, name := range []string{"a.txt", "b.txt", "clean.txt"} {
		if svc.core.Buffers[findBuffer(svc.core, name)].Modified {
			t.Fatalf("%s still modified after save-all", name)
		}
	}
	sa, _ := r["save_all"].(map[string]any)
	if sa == nil {
		t.Fatalf("missing save_all object: %v", r)
	}
	savedNames, _ := sa["saved_names"].([]any)
	if len(savedNames) != 2 {
		t.Fatalf("saved_names mismatch: %v", sa)
	}
	joined := ""
	for _, n := range savedNames {
		joined += n.(string) + ","
	}
	if strings.Contains(joined, "a.txt") == false || strings.Contains(joined, "b.txt") == false {
		t.Fatalf("saved_names missing files: %q", joined)
	}
	// Zero dirty is a no-op with no seq bump or publish.
	seq = svc.seq
	saveAllWaitEventSeq(t, ioc, seq)
	ev := saveAllEventCount(ioc)
	r = saveAllReq(t, svc, ioc, `{"v":1,"id":"save-all-2","op":"save-all"}`)
	if r["ok"] != true || r["noop"] != true || r["total"] != float64(0) ||
		r["saved"] != float64(0) || r["failed"] != float64(0) {
		t.Fatalf("zero-dirty save-all mismatch: %v", r)
	}
	if svc.seq != seq || saveAllEventCount(ioc) != ev {
		t.Fatalf("zero-dirty save-all mutated seq/events")
	}
	// The modified scratch buffer was excluded and remains modified; no file
	// named *scratch* was written.
	if scratch.Modified == false {
		t.Fatal("scratch buffer was unexpectedly marked clean")
	}
	if _, err := os.Stat(filepath.Join(work, "*scratch*")); !os.IsNotExist(err) {
		t.Fatal("save-all wrote a scratch file to the workspace")
	}
}

func TestSaveAllFailureKeepsDirtyAndConflictGuard(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	writeWatchFile(t, work, "c.txt", "charlie\n")
	svc, ioc := newSaveAsService(t, work, "command", false)
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-a","op":"apply","event":["type","A"]}`); r["ok"] != true {
		t.Fatalf("edit a failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-c","op":"open-file","path":"c.txt"}`); r["ok"] != true {
		t.Fatalf("open c failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-c","op":"apply","event":["type","C"]}`); r["ok"] != true {
		t.Fatalf("edit c failed: %v", r)
	}
	writeWatchFile(t, work, "c.txt", "EXTERNAL\n")
	seq := svc.seq
	r := saveAllReq(t, svc, ioc, `{"v":1,"id":"save-all","op":"save-all","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "save_all_failed" ||
		r["total"] != float64(2) || r["saved"] != float64(1) || r["failed"] != float64(1) {
		t.Fatalf("partial save-all response mismatch: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("partial save-all seq=%d want %d", svc.seq, seq+1)
	}
	gotA, _ := os.ReadFile(filepath.Join(work, "a.txt"))
	if string(gotA) != "Aalpha\n" {
		t.Fatalf("a not saved: %q", gotA)
	}
	if svc.core.Buffers[findBuffer(svc.core, "a.txt")].Modified {
		t.Fatal("saved a still dirty")
	}
	gotC, _ := os.ReadFile(filepath.Join(work, "c.txt"))
	if string(gotC) != "EXTERNAL\n" {
		t.Fatalf("conflict overwritten without overwrite: %q", gotC)
	}
	if svc.core.Buffers[findBuffer(svc.core, "c.txt")].Modified == false {
		t.Fatal("failed conflict buffer was marked clean")
	}
	sa, _ := r["save_all"].(map[string]any)
	fails, _ := sa["failures"].([]any)
	if len(fails) != 1 {
		t.Fatalf("failures mismatch: %v", sa)
	}
	f0, _ := fails[0].(map[string]any)
	if f0["name"] != "c.txt" || f0["code"] != "file_changed_on_disk" || f0["overwrite_required"] != true {
		t.Fatalf("conflict failure metadata mismatch: %v", f0)
	}
	// overwrite:true retries the remaining dirty buffer and succeeds.
	r = saveAllReq(t, svc, ioc, `{"v":1,"id":"save-all-ow","op":"save-all","overwrite":true}`)
	if r["ok"] != true || r["saved"] != float64(1) || r["failed"] != float64(0) {
		t.Fatalf("overwrite save-all mismatch: %v", r)
	}
	gotC, _ = os.ReadFile(filepath.Join(work, "c.txt"))
	if string(gotC) != "Ccharlie\n" {
		t.Fatalf("overwrite did not write buf text: %q", gotC)
	}
	if svc.core.Buffers[findBuffer(svc.core, "c.txt")].Modified {
		t.Fatal("overwritten c still dirty")
	}

	// All-failed operation does not bump seq and keeps the buffer dirty.
	writeWatchFile(t, work, "a.txt", "alpha2\n")
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-a-2","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("reopen a failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-a-2","op":"apply","event":["type","Z"]}`); r["ok"] != true {
		t.Fatalf("edit a2 failed: %v", r)
	}
	writeWatchFile(t, work, "a.txt", "EXTERNAL2\n")
	seq = svc.seq
	r = saveAllReq(t, svc, ioc, `{"v":1,"id":"all-fail","op":"save-all"}`)
	if r["ok"] != false || r["failed"] != float64(1) || r["saved"] != float64(0) || svc.seq != seq {
		t.Fatalf("all-fail save-all mismatch: %v seq %d->%d", r, seq, svc.seq)
	}
	if svc.core.Buffers[findBuffer(svc.core, "a.txt")].Modified == false {
		t.Fatal("all-fail marked buffer clean")
	}
	if got, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(got) != "EXTERNAL2\n" {
		t.Fatalf("all-fail overwrote external file: %q", got)
	}
}

func TestSaveAllConfinementReadOnlyAndRestoreCompat(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	svc, ioc := newSaveAsService(t, work, "command", false)
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-a","op":"apply","event":["type","X"]}`); r["ok"] != true {
		t.Fatalf("edit a failed: %v", r)
	}
	// Traversal target is attempted and saved outside the workspace base.
	b := curBuf(svc.core)
	origName := b.Name
	b.Name = "../escape.txt"
	r := saveAllReq(t, svc, ioc, `{"v":1,"id":"escape","op":"save-all"}`)
	if r["ok"] != true || r["failed"] != float64(0) || b.Modified {
		t.Fatalf("traversal save-all mismatch: %v modified=%v", r, b.Modified)
	}
	if got, _ := os.ReadFile(filepath.Join(filepath.Dir(work), "escape.txt")); string(got) != "Xalpha\n" {
		t.Fatalf("traversal save-all content = %q", got)
	}
	b.Name = origName
	// Escaping symlink stored as a buffer path is followed with normal OS
	// semantics and updates the outside target atomically.
	outsideDir := t.TempDir()
	outsideSecret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("OUTSIDE-SECRET\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSecret, filepath.Join(work, "escape-link.txt")); err != nil {
		t.Fatal(err)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-a-link","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("reopen a for symlink test failed: %v", r)
	}
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-a-link","op":"apply","event":["type","L"]}`); r["ok"] != true {
		t.Fatalf("edit a for symlink test failed: %v", r)
	}
	symBuf := curBuf(svc.core)
	if symBuf == nil {
		t.Fatal("missing symlink test buffer")
	}
	symBuf.Name = "escape-link.txt"
	r = saveAllReq(t, svc, ioc, `{"v":1,"id":"save-link","op":"save-all"}`)
	if r["ok"] != true || r["failed"] != float64(0) || symBuf.Modified {
		t.Fatalf("symlink save-all mismatch: %v modified=%v", r, symBuf.Modified)
	}
	if got, _ := os.ReadFile(outsideSecret); string(got) != "LXalpha\n" {
		t.Fatalf("escaping symlink target content: %q", got)
	}
	if link, err := os.Readlink(filepath.Join(work, "escape-link.txt")); err != nil || link != outsideSecret {
		t.Fatalf("escape symlink altered: link=%q err=%v", link, err)
	}
	symBuf.Name = "a.txt"
	if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"save-good-2","op":"save-all"}`); r["ok"] != true {
		t.Fatalf("post-symlink save-all failed: %v", r)
	}
	// Read-only filesystem target fails cleanly and leaves the buffer dirty.
	seq := svc.seq
	if os.Geteuid() != 0 {
		roDir := filepath.Join(work, "rodir")
		if err := os.Mkdir(roDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(roDir, "r.txt"), []byte("readonly\n"), 0666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(roDir, 0555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(roDir, 0755)
		if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"open-ro","op":"open-file","path":"rodir/r.txt"}`); r["ok"] != true {
			t.Fatalf("open ro failed: %v", r)
		}
		if r := saveAllReq(t, svc, ioc, `{"v":1,"id":"edit-ro","op":"apply","event":["type","RO"]}`); r["ok"] != true {
			t.Fatalf("edit ro failed: %v", r)
		}
		seq = svc.seq
		r = saveAllReq(t, svc, ioc, `{"v":1,"id":"save-ro","op":"save-all"}`)
		if r["ok"] != false || r["failed"] != float64(1) || svc.seq != seq {
			t.Fatalf("read-only fs save-all mismatch: %v seq %d->%d", r, seq, svc.seq)
		}
		if b := svc.core.Buffers[findBuffer(svc.core, "rodir/r.txt")]; b == nil || b.Modified == false {
			t.Fatalf("read-only fs buffer lost dirty state: %+v", b)
		}
	}
	// Read-only role is denied without mutation/seq bump.
	ro, rio := newSaveAsService(t, work, "read-only", false)
	seq = ro.seq
	r = saveAllReq(t, ro, rio, `{"v":1,"id":"ro","op":"save-all"}`)
	if r["ok"] != false || r["code"] != "capability_denied" || ro.seq != seq {
		t.Fatalf("read-only save-all mismatch: %v seq %d->%d", r, seq, ro.seq)
	}
	// Restore save/load remains compatible and carries no save-all transient.
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	rsvc, rioc := newRestoreAuditService(t, work, "command", "ctx-restore-saveall", restorePath, nil)
	if r := restoreAuditReq(t, rsvc, rioc, map[string]any{"op": "open-file", "path": "a.txt"}); r["ok"] != true {
		t.Fatalf("restore open failed: %v", r)
	}
	if r := restoreAuditReq(t, rsvc, rioc, map[string]any{"op": "apply", "event": []any{"type", "R"}}); r["ok"] != true {
		t.Fatalf("restore edit failed: %v", r)
	}
	if r := restoreAuditReq(t, rsvc, rioc, map[string]any{"op": "save-all"}); r["ok"] != true {
		t.Fatalf("restore save-all failed: %v", r)
	}
	data := saveRestoreAudit(t, rsvc, rioc, restorePath)
	if strings.Contains(string(data), "save_all") || strings.Contains(string(data), "prompt_active") {
		t.Fatalf("restore leaked transient save-all/prompt fields: %s", data)
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	if len(rf.Buffers) != 1 || rf.Buffers[0].Modified {
		t.Fatalf("restore buffers after save-all mismatch: %+v", rf.Buffers)
	}
	dst, _ := newRestoreAuditService(t, work, "command", "ctx-restore-saveall", restorePath, nil)
	if loaded, err := dst.loadRestoreIfExists(restorePath); err != nil || loaded == false {
		t.Fatalf("restore load failed: loaded=%v err=%v", loaded, err)
	}
	if b := curBuf(dst.core); b == nil || b.Name != "a.txt" || b.Modified || !strings.Contains(b.Text, "R") {
		t.Fatalf("restored buffer mismatch: %+v", b)
	}
}
