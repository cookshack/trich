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

func asyncTestDir(t *testing.T, work string, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("f%04d.txt", i)
		if err := os.WriteFile(filepath.Join(work, name), []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
}

func asyncTestResponses(t *testing.T, ioc *revealCaptureIO) []map[string]any {
	t.Helper()
	ioc.mu.Lock()
	raw := append([][]byte(nil), ioc.responses...)
	ioc.mu.Unlock()
	out := make([]map[string]any, 0, len(raw))
	for _, line := range raw {
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil {
			t.Fatalf("invalid response JSON: %v", err)
		}
		out = append(out, obj)
	}
	return out
}

func asyncTestRequest(t *testing.T, svc *contextService, ioc *revealCaptureIO, id, body string) map[string]any {
	t.Helper()
	before := ioc.responseCount()
	svc.handleLine(body)
	if ioc.responseCount() != before+1 {
		t.Fatalf("%s: want 1 synchronous response, got %d", id, ioc.responseCount()-before)
	}
	return ioc.lastResponse(t)
}

func TestDirAsyncBudgetWorkerCancelAndLimits(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	asyncTestDir(t, work, 600)
	svc := newContextService(sliceNew(work), &revealCaptureIO{}, "ctx-dir-budget", "edit", 8)
	entries, complete, err := svc.dirReadEntriesBudget(".", dirSyncReadEntryBudget, dirSyncReadDurBudget)
	if err != nil || complete || len(entries) != 0 {
		t.Fatalf("budgeted read want incomplete with no partial entries: complete=%v len=%d err=%v",
			complete, len(entries), err)
	}
	all, err := svc.dirReadEntries(".")
	if err != nil || len(all) != 600 {
		t.Fatalf("full read mismatch: len=%d err=%v", len(all), err)
	}
	// Canceled worker read returns promptly with the cancellation error and
	// leaves no partial entries.
	cancel := make(chan struct{})
	close(cancel)
	canceled, complete, err := svc.dirReadEntriesBudgetCancel(".", 0, 0, cancel)
	if err == nil || complete || len(canceled) != 0 {
		t.Fatalf("canceled read mismatch: complete=%v len=%d err=%v",
			complete, len(canceled), err)
	}
	// Worker performs the full listing off the caller and stops cleanly.
	w := newDirAsyncWorker()
	w.ensureStart()
	w.reqCh <- dirReadJob{workRoot: work, rel: "."}
	select {
	case res := <-w.resCh:
		if res.err != nil || len(res.entries) != 600 {
			t.Fatalf("worker read mismatch: len=%d err=%v", len(res.entries), res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for async dir worker result")
	}
	done := make(chan struct{})
	go func() {
		w.stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("async dir worker stop hung")
	}
	svc.closeAsync()
}

func TestDirAsyncQueueBoundOrderTypingStatusAndCleanup(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	asyncTestDir(t, work, 600)
	if err := os.WriteFile(filepath.Join(work, "edit.txt"), []byte("base\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-dir-async-queue", "command", 8)
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	// Seed the listing synchronously, then focus the editable buffer and
	// enable the async path.
	if r := asyncTestRequest(t, svc, ioc, "open-dir",
		`{"v":1,"id":"open-dir","op":"open-dir","path":"."}`); r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	if r := asyncTestRequest(t, svc, ioc, "open-file",
		`{"v":1,"id":"open-file","op":"open-file","path":"edit.txt"}`); r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing root listing")
	}
	viewID := rec.ID
	svc.dirAsyncReady = true
	before := ioc.responseCount()
	svc.handleLine(`{"v":1,"id":"nav","op":"dir","view":"` + viewID + `","action":"refresh"}`)
	if svc.dirPending == nil {
		t.Fatal("large dir refresh did not enter async pending state")
	}
	if ioc.responseCount() != before {
		t.Fatal("pending dir refresh responded before its read completed")
	}
	// Typing and lifecycle status are not queued behind the dir read.
	r := asyncTestRequest(t, svc, ioc, "type",
		`{"v":1,"id":"type","op":"apply","event":["type","x"]}`)
	if r["ok"] != true {
		t.Fatalf("typing while dir pending failed: %v", r)
	}
	if svc.dirPending == nil {
		t.Fatal("typing unexpectedly completed pending dir read")
	}
	r = asyncTestRequest(t, svc, ioc, "status",
		`{"v":1,"id":"status","op":"lifecycle","action":"status"}`)
	da, ok := r["dir_async"].(map[string]any)
	if ok == false || da["pending"] != true || da["queue_bound"] != float64(dirAsyncQueueBound) {
		t.Fatalf("lifecycle dir_async status mismatch: %v", r["dir_async"])
	}
	// Queue moves behind the pending refresh: accepted up to the bound in
	// arrival order, overflow rejected structurally with no mutation.
	for i := 1; i <= dirAsyncQueueBound+6; i++ {
		svc.handleLine(fmt.Sprintf(
			`{"v":1,"id":"q%d","op":"dir","view":"%s","action":"move","delta":1}`, i, viewID))
	}
	if len(svc.dirQueued) != dirAsyncQueueBound {
		t.Fatalf("dir queue length = %d, want %d", len(svc.dirQueued), dirAsyncQueueBound)
	}
	overflowed := 0
	for _, resp := range asyncTestResponses(t, ioc) {
		if resp["code"] == "queue_full" {
			overflowed++
			if resp["no_mutation"] != true || resp["queue_bound"] != float64(dirAsyncQueueBound) {
				t.Fatalf("queue_full missing bounds fields: %v", resp)
			}
		}
	}
	if overflowed != 6 {
		t.Fatalf("queue_full responses = %d, want 6", overflowed)
	}
	// Complete the async read: the pending op responds first, then queued
	// moves drain deterministically in arrival order.
	res := <-svc.dirAsyncWorker.resCh
	svc.handleDirReadResult(res)
	if svc.dirPending != nil || len(svc.dirQueued) != 0 {
		t.Fatalf("dir async queue did not drain: pending=%v queued=%d",
			svc.dirPending != nil, len(svc.dirQueued))
	}
	responses := asyncTestResponses(t, ioc)
	navIndex := -1
	qIndexes := map[string]int{}
	for i, resp := range responses {
		id, _ := resp["id"].(string)
		if id == "nav" {
			navIndex = i
		}
		if len(id) > 1 && id[0] == 'q' && resp["ok"] == true {
			qIndexes[id] = i
		}
	}
	if navIndex < 0 {
		t.Fatal("pending refresh response missing")
	}
	for i := 1; i <= dirAsyncQueueBound; i++ {
		id := fmt.Sprintf("q%d", i)
		idx, ok := qIndexes[id]
		if ok == false || idx < navIndex {
			t.Fatalf("queued move %s missing or answered before pending refresh (idx=%d nav=%d)",
				id, idx, navIndex)
		}
		if i > 1 && idx <= qIndexes[fmt.Sprintf("q%d", i-1)] {
			t.Fatalf("queued move %s answered out of arrival order", id)
		}
	}
	if rec.Dir.Cursor != dirAsyncQueueBound {
		t.Fatalf("final cursor = %d, want deterministic %d", rec.Dir.Cursor, dirAsyncQueueBound)
	}
	// Stopping with queued/pending state clears it and joins the worker.
	svc.handleLine(`{"v":1,"id":"nav2","op":"dir","view":"` + viewID + `","action":"refresh"}`)
	if svc.dirPending == nil {
		t.Fatal("second large refresh did not enter pending state")
	}
	svc.closeAsync()
	if svc.dirPending != nil || len(svc.dirQueued) != 0 ||
		svc.dirWatchRefreshActive != nil || len(svc.dirWatchRefreshPending) != 0 {
		t.Fatal("closeAsync did not clear async dir/watcher refresh state")
	}
}

func TestDirAsyncLargeHomeOpenRefreshResponsiveAndConfined(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "edit.txt"), []byte("base\n"), 0666); err != nil {
		t.Fatal(err)
	}
	asyncTestDir(t, home, 650)
	t.Setenv("HOME", home)
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-home-async", "command", 8)
	svc.dirWatchIntervalMs = 0
	svc.dirAsyncReady = true
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	if r := asyncTestRequest(t, svc, ioc, "open-edit",
		`{"v":1,"id":"open-edit","op":"open-file","path":"edit.txt"}`); r["ok"] != true {
		t.Fatalf("open edit.txt failed: %v", r)
	}
	waitResult := func(label string) {
		t.Helper()
		select {
		case res := <-svc.dirAsyncWorker.resCh:
			svc.handleDirReadResult(res)
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: timeout waiting for async home read", label)
		}
	}
	sendPending := func(id, body, label string) {
		t.Helper()
		before := ioc.responseCount()
		svc.handleLine(body)
		if ioc.responseCount() != before {
			t.Fatalf("%s: responded synchronously instead of pending", label)
		}
		if svc.dirPending == nil {
			t.Fatalf("%s: large @home read did not enter async pending state", label)
		}
	}
	responsive := func(label string) {
		t.Helper()
		r := asyncTestRequest(t, svc, ioc, "open-"+label,
			`{"v":1,"id":"open-`+label+`","op":"open-file","path":"edit.txt"}`)
		if r["ok"] != true {
			t.Fatalf("%s: open-file while @home pending failed: %v", label, r)
		}
		if svc.dirPending == nil {
			t.Fatalf("%s: open-file unexpectedly completed pending @home read", label)
		}
		r = asyncTestRequest(t, svc, ioc, "type-"+label,
			`{"v":1,"id":"type-`+label+`","op":"apply","event":["type","x"]}`)
		if r["ok"] != true {
			t.Fatalf("%s: typing while @home pending failed: %v", label, r)
		}
		if svc.dirPending == nil {
			t.Fatalf("%s: typing unexpectedly completed pending @home read", label)
		}
		r = asyncTestRequest(t, svc, ioc, "status-"+label,
			`{"v":1,"id":"status-`+label+`","op":"lifecycle","action":"status"}`)
		if r["ok"] != true {
			t.Fatalf("%s: lifecycle status while @home pending failed: %v", label, r)
		}
		da, ok := r["dir_async"].(map[string]any)
		if ok == false || da["pending"] != true || da["queue_bound"] != float64(dirAsyncQueueBound) {
			t.Fatalf("%s: lifecycle dir_async pending status mismatch: %v", label, r["dir_async"])
		}
		if svc.dirPending == nil {
			t.Fatalf("%s: lifecycle status unexpectedly completed pending @home read", label)
		}
	}
	checkHomeLeakFree := func(label string) {
		t.Helper()
		all := ioc.allText()
		if strings.Contains(all, home) || strings.Contains(all, work) {
			t.Fatalf("%s: @home response/event leaked absolute host path: %s", label, all)
		}
		fields := ioc.lastResponse(t)
		viewRaw, _ := json.Marshal(fields["view"])
		if strings.Contains(string(viewRaw), home) {
			t.Fatalf("%s: @home view leaked absolute home path: %s", label, string(viewRaw))
		}
	}

	// goto-home on a large temporary HOME must stay off the service loop.
	sendPending("gh", `{"v":1,"id":"gh","op":"goto-home"}`, "goto-home")
	responsive("goto-home")
	waitResult("goto-home")
	gh := ioc.lastResponse(t)
	if gh["ok"] != true || gh["path"] != homeDirAlias || gh["files"] != float64(650) {
		t.Fatalf("async goto-home response mismatch: %v", gh)
	}
	viewID, _ := gh["view_id"].(string)
	if listing := gotoListing(t, gh, viewID); listing["path"] != homeDirAlias {
		t.Fatalf("goto-home listing path mismatch: %v", listing["path"])
	}
	checkHomeLeakFree("goto-home")

	// open-dir @home uses the same async path and preserves alias fields.
	sendPending("od", `{"v":1,"id":"od","op":"open-dir","path":"@home"}`, "open-dir @home")
	responsive("open-dir")
	waitResult("open-dir @home")
	od := ioc.lastResponse(t)
	if od["ok"] != true || od["path"] != homeDirAlias {
		t.Fatalf("async open-dir @home response mismatch: %v", od)
	}
	if listing := gotoListing(t, od, viewID); listing["path"] != homeDirAlias {
		t.Fatalf("open-dir @home listing path mismatch: %v", listing["path"])
	}
	checkHomeLeakFree("open-dir @home")

	// dir refresh on @home reads off-loop and observes new content.
	if err := os.WriteFile(filepath.Join(home, "new-after-open.txt"), []byte("n\n"), 0666); err != nil {
		t.Fatal(err)
	}
	sendPending("rf", `{"v":1,"id":"rf","op":"dir","view":"`+viewID+`","action":"refresh"}`, "dir refresh @home")
	responsive("refresh")
	waitResult("refresh @home")
	rf := ioc.lastResponse(t)
	if rf["ok"] != true || rf["path"] != homeDirAlias {
		t.Fatalf("async @home refresh response mismatch: %v", rf)
	}
	rfListing := gotoListing(t, rf, viewID)
	rfEntries, _ := rfListing["entries"].([]any)
	if len(rfEntries) != 651 {
		t.Fatalf("@home refresh entries len = %d, want 651", len(rfEntries))
	}
	foundNew := false
	for _, raw := range rfEntries {
		if e, _ := raw.(map[string]any); e != nil && e["name"] == "new-after-open.txt" {
			foundNew = true
		}
	}
	if foundNew == false {
		t.Fatalf("@home refresh did not include new file: %v", rfListing["entries"])
	}
	checkHomeLeakFree("dir refresh @home")

	// Visibility toggle also routes through the bounded probe/worker path.
	if err := os.WriteFile(filepath.Join(home, ".hidden-home"), []byte("h\n"), 0666); err != nil {
		t.Fatal(err)
	}
	sendPending("vis", `{"v":1,"id":"vis","op":"dir","view":"`+viewID+`","action":"show-hidden"}`, "show-hidden @home")
	responsive("visibility")
	waitResult("show-hidden @home")
	vis := ioc.lastResponse(t)
	if vis["ok"] != true || vis["show_hidden"] != true {
		t.Fatalf("async @home visibility response mismatch: %v", vis)
	}
	visListing := gotoListing(t, vis, viewID)
	visFound := false
	for _, raw := range visListing["entries"].([]any) {
		if e, _ := raw.(map[string]any); e != nil && e["name"] == ".hidden-home" {
			visFound = true
		}
	}
	if visFound == false || visListing["path"] != homeDirAlias {
		t.Fatalf("@home show-hidden listing mismatch: %v", visListing)
	}
	checkHomeLeakFree("show-hidden @home")

	// Confinement/alias validation still rejects escapes without response leak.
	seq := svc.seq
	r := asyncTestRequest(t, svc, ioc, "esc",
		`{"v":1,"id":"esc","op":"open-dir","path":"@home/../outside"}`)
	if r["ok"] != false || svc.seq != seq {
		t.Fatalf("@home escape not rejected without seq bump: %v", r)
	}

	// Pending @home work cancels and joins cleanly on shutdown.
	sendPending("rf2", `{"v":1,"id":"rf2","op":"dir","view":"`+viewID+`","action":"refresh"}`, "shutdown refresh")
	done := make(chan struct{})
	go func() {
		svc.closeAsync()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("closeAsync hung with pending @home read")
	}
	if svc.dirPending != nil || len(svc.dirQueued) != 0 {
		t.Fatalf("closeAsync did not clear pending @home state")
	}
}

func TestDirWatchRefreshAsyncBackoffAndStatus(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	asyncTestDir(t, work, 600)
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-dir-async-queue", "command", 8)
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	if r := asyncTestRequest(t, svc, ioc, "open-dir",
		`{"v":1,"id":"open-dir","op":"open-dir","path":"."}`); r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing listing")
	}
	if err := os.WriteFile(filepath.Join(work, "watched-new.txt"), []byte("w\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if svc.refreshDirFromWatchMaybe(rec) {
		t.Fatal("large watcher refresh applied synchronously")
	}
	if svc.dirWatchRefreshActive == nil {
		t.Fatal("large watcher refresh did not start async job")
	}
	res := <-svc.dirWatchRefreshWorker.resCh
	svc.handleDirWatchRefreshResult(res)
	found := false
	for _, e := range rec.Dir.Entries {
		if e.Name == "watched-new.txt" {
			found = true
		}
	}
	if found == false {
		t.Fatal("async watcher refresh did not apply new entry")
	}
	if svc.dirWatchRefreshActive != nil || len(svc.dirWatchRefreshPending) != 0 {
		t.Fatal("watcher refresh state not drained")
	}
	for _, tc := range []struct {
		base   time.Duration
		stable int
		max    time.Duration
		want   time.Duration
	}{
		{100 * time.Millisecond, 0, 2 * time.Second, 100 * time.Millisecond},
		{100 * time.Millisecond, 1, 2 * time.Second, 200 * time.Millisecond},
		{100 * time.Millisecond, 2, 2 * time.Second, 400 * time.Millisecond},
		{100 * time.Millisecond, 9, 2 * time.Second, 2 * time.Second},
		{0, 3, 2 * time.Second, 0},
	} {
		got := dirWatchIdleBackoff(tc.base, tc.stable, tc.max)
		if got != tc.want {
			t.Fatalf("idle backoff(%s,%d)=%s want %s", tc.base, tc.stable, got, tc.want)
		}
	}
	// Quick poll throttling scales large top-level listings but leaves small
	// directories on the base interval.
	if delay, throttled := dirWatchQuickDelay(300*time.Millisecond, 100*time.Millisecond, 5000); throttled == false ||
		delay <= 300*time.Millisecond || delay > dirWatchQuickScanMaxWait {
		t.Fatalf("large quick delay mismatch: %s throttled=%v", delay, throttled)
	}
	if delay, throttled := dirWatchQuickDelay(300*time.Millisecond, 100*time.Microsecond, 20); throttled ||
		delay != 300*time.Millisecond {
		t.Fatalf("small quick delay mismatch: %s throttled=%v", delay, throttled)
	}
	// Idle unchanged full schedules back off; changed scans reset the count.
	st := &dirWatchViewState{}
	resChanged := dirWatchResult{started: time.Now(), duration: 50 * time.Millisecond, entries: 1000}
	st.lastBaseline = true
	svc.dirWatchScheduleAfterFull(st, resChanged)
	first := time.Until(st.nextFull)
	if st.stableFull != 0 || first <= 0 {
		t.Fatalf("baseline schedule mismatch: stable=%d delay=%s", st.stableFull, first)
	}
	st.lastBaseline = false
	st.lastFullMoved = false
	svc.dirWatchScheduleAfterFull(st, resChanged)
	second := time.Until(st.nextFull)
	if st.stableFull != 1 || second <= first {
		t.Fatalf("unchanged backoff mismatch: stable=%d first=%s second=%s",
			st.stableFull, first, second)
	}
	st.lastFullMoved = true
	svc.dirWatchScheduleAfterFull(st, resChanged)
	if st.stableFull != 0 {
		t.Fatalf("changed scan did not reset stableFull: %d", st.stableFull)
	}
}

func TestDirAsyncCloseBufferNonDirBypassesPendingDirQueue(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	asyncTestDir(t, work, 600)
	if err := os.WriteFile(filepath.Join(work, "edit.txt"), []byte("base\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-dir-async-close", "command", 8)
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	r := asyncTestRequest(t, svc, ioc, "open-dir",
		`{"v":1,"id":"open-dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	r = asyncTestRequest(t, svc, ioc, "open-file",
		`{"v":1,"id":"open-file","op":"open-file","path":"edit.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	editID, _ := r["view_id"].(string)
	dirID := svc.vm.byDirPath["."].ID
	svc.dirAsyncReady = true
	before := ioc.responseCount()
	svc.handleLine(`{"v":1,"id":"refresh","op":"dir","view":"` + dirID + `","action":"refresh"}`)
	if svc.dirPending == nil || ioc.responseCount() != before {
		t.Fatalf("dir refresh did not enter pending state")
	}
	// Closing the focused editable buffer is not queued behind the large Dir
	// read and responds immediately while the read stays pending.
	r = asyncTestRequest(t, svc, ioc, "close-edit",
		`{"v":1,"id":"close-edit","op":"close-buffer","view":"`+editID+`","source":"window","actor":"window"}`)
	if r["ok"] != true || r["action"] != "close-buffer" || svc.dirPending == nil {
		t.Fatalf("non-Dir close-buffer blocked or failed while dir pending: %v", r)
	}
	if svc.vm.byID[editID] != nil {
		t.Fatal("closed editable view remains")
	}
	// Closing the pending Dir listing itself still queues until its read finishes.
	beforeQueued := len(svc.dirQueued)
	beforeResp := ioc.responseCount()
	svc.handleLine(`{"v":1,"id":"close-dir","op":"close-buffer","view":"` + dirID + `","source":"window","actor":"window"}`)
	if len(svc.dirQueued) != beforeQueued+1 || ioc.responseCount() != beforeResp {
		t.Fatalf("Dir close-buffer was not queued behind pending Dir read")
	}
	res := <-svc.dirAsyncWorker.resCh
	svc.handleDirReadResult(res)
	if svc.dirPending != nil || len(svc.dirQueued) != 0 {
		t.Fatalf("Dir queue did not drain after async read completion")
	}
}
