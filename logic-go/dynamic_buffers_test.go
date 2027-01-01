package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func dynamicOpenEvent(t *testing.T, core *SliceCore, path string) {
	t.Helper()
	node := sxList()
	sxAddAtom(node, "open")
	sxAddString(node, path)
	ev, errMsg := eventFromNode(node)
	if errMsg != "" {
		t.Fatalf("eventFromNode(%q): %s", path, errMsg)
	}
	var res SliceResult
	if !sliceApply(core, ev, &res) {
		t.Fatalf("open %q failed: %s", path, res.Error)
	}
}

func TestCoreDynamicBufferStorageAndScenarioState(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	const coreCount = 128
	for i := 0; i < coreCount; i++ {
		name := fmt.Sprintf("f%03d.txt", i)
		writeWatchFile(t, work, name, fmt.Sprintf("first-%d\nsecond-%d\n", i, i))
	}
	core := sliceNew(work)
	for i := 0; i < coreCount; i++ {
		name := fmt.Sprintf("f%03d.txt", i)
		dynamicOpenEvent(t, core, name)
		if i == 32 {
			// Opening 33+ is the legacy cap boundary; verify current/line state
			// immediately rather than only at the end of the loop.
			if len(core.Buffers) != 33 || core.Current != 32 {
				t.Fatalf("at 33 buffers len=%d current=%d", len(core.Buffers), core.Current)
			}
		}
	}
	if len(core.Buffers) != coreCount {
		t.Fatalf("buffers=%d want %d", len(core.Buffers), coreCount)
	}
	if core.NextID != coreCount+1 {
		t.Fatalf("next id=%d want %d", core.NextID, coreCount+1)
	}
	if core.Current != coreCount-1 {
		t.Fatalf("current=%d want %d", core.Current, coreCount-1)
	}
	seenIDs := make(map[int]bool, coreCount)
	for i, b := range core.Buffers {
		if b == nil || b.ID != i+1 || b.Name != fmt.Sprintf("f%03d.txt", i) {
			t.Fatalf("buffer[%d] mismatch: %+v", i, b)
		}
		if seenIDs[b.ID] {
			t.Fatalf("duplicate buffer id %d", b.ID)
		}
		seenIDs[b.ID] = true
		if b.lineCount() != 3 || b.lineSlice(1) != fmt.Sprintf("second-%d", i) {
			t.Fatalf("buffer %q line state mismatch", b.Name)
		}
	}
	cur := curBuf(core)
	if cur == nil || cur.Name != "f127.txt" {
		t.Fatalf("current buffer = %+v", cur)
	}
	line, col := cur.pointLineCol(cur.Point)
	if line != 0 || col != 0 || cur.lineSlice(0) != "first-127" {
		t.Fatalf("current line state line=%d col=%d", line, col)
	}
	stateText := sxAstToText(buildState(core))
	if got := strings.Count(stateText, `(buffer "`); got != coreCount+1 {
		t.Fatalf("canonical state buffer entries=%d want %d", got, coreCount)
	}
	for _, want := range []string{`(buffer "f000.txt"`, `(buffer "f032.txt"`, `(buffer "f127.txt"`} {
		if !strings.Contains(stateText, want) {
			t.Fatalf("canonical state missing %s", want)
		}
	}

	// Scenario harness state/expectation handling must also scale past 32.
	const scenarioCount = 130
	var scn strings.Builder
	scn.WriteString("(scenario \"many-buffers\"\n  (version 0)\n  (description \"large dynamic buffer state\")\n")
	for i := 0; i < scenarioCount; i++ {
		fmt.Fprintf(&scn, "  (fixture file \"s%03d.txt\" \"s%03d\")\n", i, i)
	}
	scn.WriteString("  (events\n")
	for i := 0; i < scenarioCount; i++ {
		fmt.Fprintf(&scn, "    (open \"s%03d.txt\")\n", i)
	}
	scn.WriteString("  )\n  (expect\n")
	for i := 0; i < scenarioCount; i++ {
		fmt.Fprintf(&scn, "    (buffer \"s%03d.txt\" (equals \"s%03d\"))\n", i, i)
	}
	scn.WriteString("  )\n)\n")
	scnPath := filepath.Join(t.TempDir(), "many.scn")
	if err := os.WriteFile(scnPath, []byte(scn.String()), 0666); err != nil {
		t.Fatal(err)
	}
	scnWork := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "many.state")
	if rc := ScenarioRun(&ScenarioOptions{ScenarioPath: scnPath, WorkArg: &scnWork, StateArg: &statePath}); rc != 0 {
		t.Fatalf("scenario with %d buffers exited %d", scenarioCount, rc)
	}
	scnState, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(scnState), `(buffer "`); got != scenarioCount+1 {
		t.Fatalf("scenario state buffer entries=%d want %d", got, scenarioCount)
	}
}

func TestServiceOpen128BuffersAndLifecycle(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	const totalFiles = 128
	for i := 0; i < totalFiles; i++ {
		writeWatchFile(t, work, fmt.Sprintf("f%03d.go", i),
			fmt.Sprintf("package p\nfunc F%03d() {}\n", i))
	}
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	writeWatchFile(t, work, "sub/dirtarget.txt", "dir target\n")
	svc, ioc := newSaveAsService(t, work, "command", false)
	const secret = "DYN-BUFFER-SECRET-XYZ"
	svc.authToken = secret

	// 1..64 via the service open op.
	for i := 0; i < 64; i++ {
		r := saveAsCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"open-%d","op":"open","path":"f%03d.go"}`, i, i))
		if r["ok"] != true {
			t.Fatalf("service open %d failed: %v", i, r)
		}
	}
	// 65..126 via open-file current.
	for i := 64; i < 126; i++ {
		r := saveAsCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"of-%d","op":"open-file","path":"f%03d.go","open_in":"current"}`, i, i))
		if r["ok"] != true {
			t.Fatalf("open-file current %d failed: %v", i, r)
		}
	}
	// 127/128 via open-file split into a new focused pane.
	for i := 126; i < totalFiles; i++ {
		r := saveAsCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"split-%d","op":"open-file","path":"f%03d.go","open_in":"split","orientation":"vertical"}`, i, i))
		if r["ok"] != true {
			t.Fatalf("open-file split %d failed: %v", i, r)
		}
	}
	if len(svc.core.Buffers) != totalFiles {
		t.Fatalf("buffers=%d want %d", len(svc.core.Buffers), totalFiles)
	}
	if len(svc.vm.views) < totalFiles {
		t.Fatalf("views=%d want >=%d", len(svc.vm.views), totalFiles)
	}
	if cur := curBuf(svc.core); cur == nil || cur.Name != "f127.go" {
		t.Fatalf("current after 128 opens = %+v", cur)
	}
	for i, b := range svc.core.Buffers {
		if b.ID != i+1 || b.Name != fmt.Sprintf("f%03d.go", i) {
			t.Fatalf("buffer[%d] id/name mismatch: %+v", i, b)
		}
		if svc.vm.byBufferID[b.ID] == nil {
			t.Fatalf("missing editable view for buffer %d (%s)", b.ID, b.Name)
		}
	}
	if len(svc.vm.ringSnapshot()) != totalFiles {
		t.Fatalf("ring=%d want %d", len(svc.vm.ringSnapshot()), totalFiles)
	}

	// Point/line state on a 129th buffer via apply event open + create flow.
	r := saveAsCall(t, svc, ioc,
		`{"v":1,"id":"create","op":"open-file","path":"created.go","create":true}`)
	if r["ok"] != true || r["created"] != true {
		t.Fatalf("open-file create failed: %v", r)
	}
	if len(svc.core.Buffers) != totalFiles+1 {
		t.Fatalf("buffers after create=%d", len(svc.core.Buffers))
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","hello\nworld\n"]}`)
	if r["ok"] != true {
		t.Fatalf("edit created buffer failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"pt","op":"apply","event":["command","set-point","6"]}`)
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	cur := curBuf(svc.core)
	if cur == nil || cur.Name != "created.go" || cur.Point != 6 || cur.lineCount() != 3 ||
		cur.lineSlice(1) != "world" {
		t.Fatalf("created buffer state mismatch: %+v", cur)
	}

	// Dir action opening a file uses the same dynamic path.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"sub"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir sub failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	if dirID == "" {
		t.Fatalf("open-dir missing view_id: %v", r)
	}
	r = saveAsCall(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"dir-open","op":"dir","view":"%s","action":"open"}`, dirID))
	if r["ok"] != true {
		t.Fatalf("dir action open failed: %v", r)
	}
	if findBuffer(svc.core, "sub/dirtarget.txt") < 0 {
		t.Fatalf("dir action open did not add buffer: %v", r)
	}
	if len(svc.core.Buffers) != totalFiles+2 {
		t.Fatalf("buffers after dir open=%d want %d", len(svc.core.Buffers), totalFiles+2)
	}

	// Switch/focus moves current to the requested existing buffer.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"focus","op":"focus","path":"f000.go"}`)
	if r["ok"] != true {
		t.Fatalf("focus f000.go failed: %v", r)
	}
	if cur := curBuf(svc.core); cur == nil || cur.Name != "f000.go" || svc.vm.focus == "" {
		t.Fatalf("focus left current=%+v focus=%q", cur, svc.vm.focus)
	}
	// Burying a view demotes it in the ring without removing its buffer.
	focusID := svc.vm.focus
	seqBeforeBury := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"bury","op":"bury"}`)
	if r["ok"] != true || r["changed"] != true || r["buried"] != focusID {
		t.Fatalf("bury failed: %v", r)
	}
	if svc.seq != seqBeforeBury+1 || len(svc.core.Buffers) != totalFiles+2 ||
		svc.vm.byID[focusID] == nil {
		t.Fatalf("bury mutated buffer set unexpectedly")
	}

	// Watcher + symbol snapshot over >32 buffers stay dynamic and crash-free.
	if svc.scanFileWatcher() {
		t.Fatal("clean watcher scan unexpectedly flagged")
	}
	if len(svc.fileBaselines) != totalFiles+2 {
		t.Fatalf("file baselines=%d want %d", len(svc.fileBaselines), totalFiles+2)
	}
	syms := svc.captureSymbolBuffers()
	if len(syms) != totalFiles+1 {
		t.Fatalf("symbol overlay buffers=%d want %d", len(syms), totalFiles+1)
	}
	writeWatchFile(t, work, "f000.go", "package p\nfunc F000() { /* changed */ }\n")
	seqBeforeScan := svc.seq
	if !svc.scanFileWatcher() {
		t.Fatal("external change on buffer 1 was not flagged")
	}
	if svc.seq != seqBeforeScan+1 {
		t.Fatalf("watcher scan seq=%d want %d", svc.seq, seqBeforeScan+1)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"state","op":"state"}`)
	if r["ok"] != true {
		t.Fatalf("state failed: %v", r)
	}
	stateStr, _ := r["state"].(string)
	if got := strings.Count(stateStr, `(buffer "`); got != totalFiles+3 {
		t.Fatalf("service state buffer entries=%d want %d", got, totalFiles+2)
	}
	if strings.Contains(ioc.allText(), secret) {
		t.Fatal("service responses/events leaked auth token")
	}

	// close-buffer removes one dynamic buffer and reopen brings it back with
	// the current disk text; IDs stay monotonic.
	oldBuf := svc.core.Buffers[findBuffer(svc.core, "f000.go")]
	oldID := oldBuf.ID
	viewID := svc.vm.byBufferID[oldID].ID
	r = saveAsCall(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"close","op":"close-buffer","view":"%s"}`, viewID))
	if r["ok"] != true || r["closed_buffer"] != "f000.go" {
		t.Fatalf("close-buffer failed: %v", r)
	}
	if len(svc.core.Buffers) != totalFiles+1 || findBuffer(svc.core, "f000.go") >= 0 {
		t.Fatalf("close-buffer did not remove buffer")
	}
	r = saveAsCall(t, svc, ioc,
		`{"v":1,"id":"reopen","op":"open-file","path":"f000.go","open_in":"current"}`)
	if r["ok"] != true {
		t.Fatalf("reopen f000.go failed: %v", r)
	}
	reopened := curBuf(svc.core)
	if reopened == nil || reopened.Name != "f000.go" || reopened.ID <= oldID ||
		!strings.Contains(reopened.Text, "changed") {
		t.Fatalf("reopened buffer mismatch: %+v oldID=%d", reopened, oldID)
	}
	if len(svc.core.Buffers) != totalFiles+2 {
		t.Fatalf("buffers after reopen=%d want %d", len(svc.core.Buffers), totalFiles+2)
	}
	if strings.Contains(ioc.allText(), secret) {
		t.Fatal("post-close responses leaked auth token")
	}
}

func TestSaveAllDynamicBuffersFailureAndTruncation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	const dirtyCount = 40
	for i := 0; i < dirtyCount; i++ {
		writeWatchFile(t, work, fmt.Sprintf("m%03d.txt", i), fmt.Sprintf("orig-%03d\n", i))
	}
	svc, ioc := newSaveAsService(t, work, "command", false)
	const secret = "DYN-SAVEALL-SECRET-XYZ"
	svc.authToken = secret
	for i := 0; i < dirtyCount; i++ {
		name := fmt.Sprintf("m%03d.txt", i)
		r := saveAsCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"open-%d","op":"open-file","path":"%s"}`, i, name))
		if r["ok"] != true {
			t.Fatalf("open-file %s failed: %v", name, r)
		}
		r = saveAsCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"edit-%d","op":"apply","event":["type","EDIT-%03d-"]}`, i, i))
		if r["ok"] != true {
			t.Fatalf("edit %s failed: %v", name, r)
		}
	}
	writeWatchFile(t, work, "m017.txt", "EXTERNAL\n")
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"save-all","op":"save-all"}`)
	if r["ok"] != false || r["code"] != "save_all_failed" ||
		r["total"] != float64(dirtyCount) || r["saved"] != float64(dirtyCount-1) ||
		r["failed"] != float64(1) {
		t.Fatalf("save-all response mismatch: %v", r)
	}
	sa, _ := r["save_all"].(map[string]any)
	if sa == nil {
		t.Fatalf("missing save_all object: %v", r)
	}
	if _, has := sa["truncated"]; has {
		t.Fatalf("unexpected truncated flag below bound: %v", sa)
	}
	savedNames, _ := sa["saved_names"].([]any)
	savedViews, _ := sa["saved_views"].([]any)
	savedItems, _ := sa["saved_items"].([]any)
	failures, _ := sa["failures"].([]any)
	if len(savedNames) != dirtyCount-1 || len(savedViews) != dirtyCount-1 ||
		len(savedItems) != dirtyCount-1 || len(failures) != 1 {
		t.Fatalf("save-all detail counts names=%d views=%d items=%d failures=%d",
			len(savedNames), len(savedViews), len(savedItems), len(failures))
	}
	fail := failures[0].(map[string]any)
	if fail["name"] != "m017.txt" || fail["code"] != "file_changed_on_disk" ||
		fail["overwrite_required"] != true || fail["modified_on_disk"] != true {
		t.Fatalf("save-all failure metadata mismatch: %v", fail)
	}
	for i := 0; i < dirtyCount; i++ {
		name := fmt.Sprintf("m%03d.txt", i)
		data, err := os.ReadFile(filepath.Join(work, name))
		if err != nil {
			t.Fatal(err)
		}
		if i == 17 {
			if string(data) != "EXTERNAL\n" {
				t.Fatalf("conflicted file overwritten: %q", data)
			}
		} else if !strings.Contains(string(data), fmt.Sprintf("EDIT-%03d-", i)) {
			t.Fatalf("%s missing saved edit: %q", name, data)
		}
	}
	for i, b := range svc.core.Buffers {
		wantModified := i == 17
		if b.Modified != wantModified {
			t.Fatalf("buffer %s modified=%v want %v", b.Name, b.Modified, wantModified)
		}
	}
	if strings.Contains(ioc.allText(), secret) {
		t.Fatal("save-all response/events leaked auth token")
	}

	// Explicit overwrite retries the one conflicted dirty buffer and succeeds.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-all-overwrite","op":"save-all","overwrite":true}`)
	if r["ok"] != true || r["total"] != float64(1) || r["saved"] != float64(1) ||
		r["failed"] != float64(0) {
		t.Fatalf("overwrite save-all mismatch: %v", r)
	}
	data, _ := os.ReadFile(filepath.Join(work, "m017.txt"))
	if !strings.Contains(string(data), "EDIT-017-") {
		t.Fatalf("overwrite save-all did not save m017.txt: %q", data)
	}

	// Above the detail-array bound every failure is still attempted, counts
	// remain complete (1025), and the clipped array is explicitly marked.
	work2 := t.TempDir()
	svc2, ioc2 := newSaveAsService(t, work2, "command", false)
	for i := 0; i < saveAllMaxResultItems+1; i++ {
		b := createBuffer(svc2.core, fmt.Sprintf("bad\x01%04d", i), "x")
		b.Modified = true
	}
	r = saveAsCall(t, svc2, ioc2, `{"v":1,"id":"save-all-many","op":"save-all"}`)
	if r["ok"] != false || r["code"] != "save_all_failed" ||
		r["total"] != float64(saveAllMaxResultItems+1) ||
		r["saved"] != float64(0) || r["failed"] != float64(saveAllMaxResultItems+1) {
		t.Fatalf("large save-all counts mismatch: %v", r)
	}
	sa, _ = r["save_all"].(map[string]any)
	if sa == nil || sa["truncated"] != true {
		t.Fatalf("large save-all missing explicit truncated flag: %v", sa)
	}
	failures, _ = sa["failures"].([]any)
	if len(failures) != saveAllMaxResultItems {
		t.Fatalf("truncated failures=%d want %d", len(failures), saveAllMaxResultItems)
	}
}

func TestRestoreDynamicLargeRoundtripAndBufferBound(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	const count = 64
	for i := 0; i < count; i++ {
		writeWatchFile(t, work, fmt.Sprintf("r%03d.txt", i), fmt.Sprintf("orig-%03d\n", i))
	}
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-large-restore", restorePath, nil)
	const secret = "DYN-RESTORE-SECRET-XYZ"
	svc.authToken = secret
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("r%03d.txt", i)
		r := restoreAuditReq(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("open-%d", i), "op": "open-file", "path": name,
		})
		if r["ok"] != true {
			t.Fatalf("open-file %s failed: %v", name, r)
		}
	}
	if len(svc.core.Buffers) != count || len(svc.vm.views) < count {
		t.Fatalf("setup buffers=%d views=%d", len(svc.core.Buffers), len(svc.vm.views))
	}
	// Make the first 40 modified with distinct point/mark state; the rest
	// remain unmodified workspace-backed buffers.
	for i := 0; i < 40; i++ {
		b := svc.core.Buffers[i]
		b.Text = fmt.Sprintf("edited-%03d\n%s", i, b.Text)
		b.textGen++
		b.Modified = true
		b.Point = 3
		b.HasMark = true
		b.Mark = 2
		b.MarkActive = true
		b.lineStarts = nil
	}
	wantCurrent := curBuf(svc.core).Name
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	fi, err := os.Stat(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("restore file mode=%o want 0600", fi.Mode().Perm())
	}
	if strings.Contains(string(data), secret) {
		t.Fatal("restore file leaked token")
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	if len(rf.Buffers) != count || len(rf.Views) < count {
		t.Fatalf("restore payload buffers=%d views=%d", len(rf.Buffers), len(rf.Views))
	}
	if strings.Contains(ioc.allText(), secret) {
		t.Fatal("restore responses leaked token")
	}

	// Fresh service loads the >32 buffer/view snapshot and preserves text,
	// current selection, ring, views and line state.
	dst, ioc2 := newRestoreAuditService(t, work, "command", "ctx-large-restore",
		filepath.Join(t.TempDir(), "restore2.json"), nil)
	dst.authToken = secret
	if err := dst.loadRestoreBytes(data); err != nil {
		t.Fatalf("large restore load failed: %v", err)
	}
	if len(dst.core.Buffers) != count || len(dst.core.Buffers)+len(dst.vm.views) < count*2-1 {
		t.Fatalf("restored buffers=%d views=%d", len(dst.core.Buffers), len(dst.vm.views))
	}
	if cur := curBuf(dst.core); cur == nil || cur.Name != wantCurrent {
		t.Fatalf("restored current=%+v want %q", cur, wantCurrent)
	}
	if len(dst.vm.ringSnapshot()) < count || len(dst.vm.byBufferID) != count {
		t.Fatalf("restored ring=%d byBuffer=%d", len(dst.vm.ringSnapshot()), len(dst.vm.byBufferID))
	}
	for i, b := range dst.core.Buffers {
		name := fmt.Sprintf("r%03d.txt", i)
		if b.Name != name {
			t.Fatalf("restored buffer[%d]=%q want %q", i, b.Name, name)
		}
		if i < 40 {
			if !b.Modified || b.Text != fmt.Sprintf("edited-%03d\norig-%03d\n", i, i) ||
				b.Point != 3 || !b.HasMark || b.Mark != 2 {
				t.Fatalf("restored modified buffer %s mismatch: %+v", name, b)
			}
			if b.lineCount() != 3 || b.lineSlice(1) != fmt.Sprintf("orig-%03d", i) {
				t.Fatalf("restored line state mismatch for %s", name)
			}
		} else if b.Modified || b.Text != fmt.Sprintf("orig-%03d\n", i) {
			t.Fatalf("restored clean buffer %s mismatch: %+v", name, b)
		}
	}
	if got := strings.Count(sxAstToText(buildState(dst.core)), `(buffer "`); got != count+1 {
		t.Fatalf("restored canonical state buffers=%d want %d", got, count)
	}
	if strings.Contains(ioc2.allText(), secret) {
		t.Fatal("restored service responses leaked token")
	}

	// Restore payload beyond restoreMaxBuffers is rejected before mutation with
	// a clear bounded error, preserving the live service unchanged.
	beforeState := sxAstToText(buildState(dst.core))
	beforeSeq := dst.seq
	beforeBufs := len(dst.core.Buffers)
	oversize := restoreFile{
		Schema: restoreSchemaName, Version: 1, ContextID: "ctx-large-restore",
		Size:   restoreSize{Cols: 80, Rows: 24},
		Views:  []restoreView{},
		Layout: restoreLayout{ActivePane: "pane-0", Root: &restoreLayoutNode{Kind: "pane", ID: "pane-0"}},
	}
	for i := 0; i < restoreMaxBuffers+1; i++ {
		text := "x"
		oversize.Buffers = append(oversize.Buffers, restoreBuffer{
			Name: fmt.Sprintf("b%04d.txt", i), Modified: true, Text: &text,
		})
	}
	big, err := json.Marshal(oversize)
	if err != nil {
		t.Fatal(err)
	}
	if len(big) > restoreMaxBytes {
		t.Fatalf("oversize fixture unexpectedly exceeds restoreMaxBytes: %d", len(big))
	}
	err = dst.loadRestoreBytes(big)
	if err == nil || !strings.Contains(err.Error(), "too many buffers") ||
		!strings.Contains(fmt.Sprintf("%v", err), fmt.Sprintf("max %d", restoreMaxBuffers)) {
		t.Fatalf("oversize restore error=%v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("oversize restore error leaked secret: %v", err)
	}
	if got := sxAstToText(buildState(dst.core)); got != beforeState ||
		dst.seq != beforeSeq || len(dst.core.Buffers) != beforeBufs {
		t.Fatal("rejected oversize restore mutated live service")
	}
}
