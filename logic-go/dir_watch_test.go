package logic

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestDirWatchSigLimitedBudget(t *testing.T) {
	work := t.TempDir()
	for i := 0; i < 80; i++ {
		sub := filepath.Join(work, "d", filepath.Base(strings.Repeat("x", i%5+1)))
		if err := os.MkdirAll(sub, 0755); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 20; j++ {
			if err := os.WriteFile(filepath.Join(sub, "f"+formatInt64(int64(i*100+j))), []byte("x"), 0666); err != nil {
				t.Fatal(err)
			}
		}
	}
	full, complete := computeDirWatchSigLimited(work, ".", 0, 0, nil)
	if complete == false {
		t.Fatal("unbounded signature reported incomplete")
	}
	limited, complete := computeDirWatchSigLimited(work, ".", 20, 0, nil)
	if complete {
		t.Fatal("entry-limited signature reported complete")
	}
	if limited == "" || strings.HasPrefix(limited, "v1:") == false {
		t.Fatalf("limited signature malformed: %q", limited)
	}
	if full == limited {
		t.Fatal("limited signature matched full signature despite truncation")
	}
	start := time.Now()
	_, complete = computeDirWatchSigLimited(work, ".", 0, 0, closedChan())
	if complete {
		t.Fatal("cancelled signature reported complete")
	}
	if time.Since(start) > time.Second {
		t.Fatalf("cancelled signature took too long: %s", time.Since(start))
	}
}

func closedChan() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func TestDirWatchSigMissingIsComplete(t *testing.T) {
	work := t.TempDir()
	sig, complete := computeDirWatchSigLimited(work, "missing", 10, time.Millisecond, nil)
	if complete == false || strings.HasPrefix(sig, "v1:") == false {
		t.Fatalf("missing dir signature = %q complete=%v", sig, complete)
	}
}

func TestDirWatchAdaptiveDelay(t *testing.T) {
	delay, throttled := dirWatchAdaptiveDelay(300*time.Millisecond, 1*time.Millisecond)
	if throttled || delay != 300*time.Millisecond {
		t.Fatalf("small scan delay=%s throttled=%v, want interval unthrottled", delay, throttled)
	}
	delay, throttled = dirWatchAdaptiveDelay(50*time.Millisecond, 2*time.Millisecond)
	if throttled || delay != 50*time.Millisecond {
		t.Fatalf("small scan 50ms delay=%s throttled=%v, want unthrottled", delay, throttled)
	}
	delay, throttled = dirWatchAdaptiveDelay(300*time.Millisecond, 114*time.Millisecond)
	if throttled == false || delay != 114*time.Millisecond*dirWatchFullScanFactor {
		t.Fatalf("medium scan delay=%s throttled=%v, want %s", delay, throttled,
			114*time.Millisecond*dirWatchFullScanFactor)
	}
	delay, throttled = dirWatchAdaptiveDelay(300*time.Millisecond, 5*time.Second)
	if throttled == false || delay != dirWatchFullScanMaxWait {
		t.Fatalf("capped scan delay=%s throttled=%v, want %s", delay, throttled, dirWatchFullScanMaxWait)
	}
	slow := 40 * time.Second
	delay, throttled = dirWatchAdaptiveDelay(300*time.Millisecond, slow)
	if throttled == false || delay < slow+300*time.Millisecond {
		t.Fatalf("very slow scan delay=%s throttled=%v, must stay above scan duration", delay, throttled)
	}
}

func TestDirWatchAdaptiveDelayClampsLoadedScan(t *testing.T) {
	interval := 300 * time.Millisecond
	// A 12k-entry medium tree stalled to 600ms by host load must still be
	// rescheduled within the 5s nested-change budget, not 600ms*16=9.6s.
	delay, throttled := dirWatchAdaptiveDelayFor(interval, 600*time.Millisecond, 12661)
	if throttled == false || delay > 4*time.Second {
		t.Fatalf("medium loaded scan delay=%s throttled=%v, want throttled <=4s", delay, throttled)
	}
	if delay < 600*time.Millisecond+interval {
		t.Fatalf("medium loaded scan delay=%s below raw scan+interval floor", delay)
	}
	// Huge-tree scans keep their >=16x throttling when the measured duration
	// is below the entry-based cost ceiling (huge latency check relies on it).
	hugeDelay, hugeThrottled := dirWatchAdaptiveDelayFor(interval, 184*time.Millisecond, 40441)
	if hugeThrottled == false || hugeDelay != 184*time.Millisecond*dirWatchFullScanFactor {
		t.Fatalf("huge scan delay=%s throttled=%v, want %s", hugeDelay, hugeThrottled,
			184*time.Millisecond*dirWatchFullScanFactor)
	}
	// A tiny tree stalled by scheduling still floors at raw scan+interval and
	// reports throttled so quick top-level checks keep running.
	tinyDelay, tinyThrottled := dirWatchAdaptiveDelayFor(interval, 600*time.Millisecond, 10)
	if tinyThrottled == false || tinyDelay < 600*time.Millisecond+interval {
		t.Fatalf("tiny loaded scan delay=%s throttled=%v, want floor+throttled", tinyDelay, tinyThrottled)
	}
	if delay, throttled := dirWatchAdaptiveDelayFor(0, time.Second, 100); delay != 0 || throttled {
		t.Fatalf("disabled interval delay=%s throttled=%v", delay, throttled)
	}
	if cost := dirWatchScanCost(600*time.Millisecond, 0); cost != 600*time.Millisecond {
		t.Fatalf("zero-entry scan cost=%s, want raw duration", cost)
	}
}

func TestDirWatchNestedMutationsAndChurn(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "top", "mid", "deep"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "top", "mid", "deep", "seed.txt"), []byte("s\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-dir-watch-nested", "edit", 8)
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	svc.handleLine(`{"v":1,"id":"od","op":"open-dir","path":"."}`)
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("open-dir did not create listing rec")
	}
	st := svc.dirWatchWorker.ensureViewState(rec.ID, rec.Dir.Path, rec.Dir.watchGen)
	apply := func() bool {
		full, complete := computeDirWatchFullScanFilterEx(work, ".", nil, nil,
			rec.Dir.ShowHidden, rec.Dir.ShowBackups)
		if complete == false {
			t.Fatal("full scan incomplete")
		}
		imm := computeDirWatchImmediateFilterEx(work, ".", nil, nil,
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
		changed := svc.applyDirWatchFullResult(rec, st, res)
		svc.dirWatchScheduleAfterFull(st, res)
		return changed
	}
	if apply() {
		t.Fatal("baseline full scan reported a change")
	}
	rev := rec.Dir.Revision
	step := func(label string, wantChange bool, mutate func()) {
		t.Helper()
		mutate()
		changed := apply()
		if changed != wantChange {
			t.Fatalf("%s: changed=%v want=%v", label, changed, wantChange)
		}
		if wantChange {
			if rec.Dir.Revision <= rev || rec.Dir.invalidMode != "watch" {
				t.Fatalf("%s: refresh did not bump revision/watch mode: rev=%d gen=%d mode=%q",
					label, rec.Dir.Revision, rev, rec.Dir.invalidMode)
			}
			rev = rec.Dir.Revision
		} else if rec.Dir.Revision != rev {
			t.Fatalf("%s: unchanged scan bumped revision %d -> %d", label, rev, rec.Dir.Revision)
		}
	}
	step("nested create", true, func() {
		if err := os.WriteFile(filepath.Join(work, "top", "mid", "deep", "created.txt"), []byte("c\n"), 0666); err != nil {
			t.Fatal(err)
		}
	})
	step("nested modify", true, func() {
		if err := os.WriteFile(filepath.Join(work, "top", "mid", "deep", "created.txt"), []byte("created-longer\n"), 0666); err != nil {
			t.Fatal(err)
		}
	})
	step("nested mkdir", true, func() {
		if err := os.MkdirAll(filepath.Join(work, "top", "mid", "deep", "newdir"), 0755); err != nil {
			t.Fatal(err)
		}
	})
	step("mkdir under root", true, func() {
		if err := os.MkdirAll(filepath.Join(work, "fresh", "child"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "fresh", "child", "f.txt"), []byte("f\n"), 0666); err != nil {
			t.Fatal(err)
		}
	})
	step("nested rename file", true, func() {
		if err := os.Rename(filepath.Join(work, "top", "mid", "deep", "created.txt"),
			filepath.Join(work, "top", "mid", "deep", "renamed.txt")); err != nil {
			t.Fatal(err)
		}
	})
	step("nested delete", true, func() {
		if err := os.Remove(filepath.Join(work, "top", "mid", "deep", "renamed.txt")); err != nil {
			t.Fatal(err)
		}
	})
	step("rename nested dir across top", true, func() {
		if err := os.Rename(filepath.Join(work, "top", "mid", "deep", "newdir"),
			filepath.Join(work, "top", "moveddir")); err != nil {
			t.Fatal(err)
		}
	})
	step("delete root dir", true, func() {
		if err := os.RemoveAll(filepath.Join(work, "fresh")); err != nil {
			t.Fatal(err)
		}
	})
	step("quiet rescan", false, func() {})
	step("churn coalesced final state", true, func() {
		churn := filepath.Join(work, "top", "mid", "deep", "churn")
		if err := os.MkdirAll(churn, 0755); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 40; i++ {
			p := filepath.Join(churn, "f"+formatInt64(int64(i)))
			if err := os.WriteFile(p, []byte("x\n"), 0666); err != nil {
				t.Fatal(err)
			}
			if i%3 == 0 {
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			}
			if i%5 == 0 {
				next := filepath.Join(work, "top", "mid", "deep", "churn-renamed")
				if churn == next {
					next = filepath.Join(work, "top", "mid", "deep", "churn")
				}
				if err := os.Rename(churn, next); err != nil {
					t.Fatal(err)
				}
				churn = next
			}
		}
		if err := os.WriteFile(filepath.Join(churn, "final.txt"), []byte("final\n"), 0666); err != nil {
			t.Fatal(err)
		}
	})
	step("post-churn quiet rescan", false, func() {})
	if len(rec.Dir.Entries) != 1 || rec.Dir.Entries[0].Name != "top" {
		t.Fatalf("unexpected root entries after churn: %+v", rec.Dir.Entries)
	}
}

func TestDirWatchPendingQueueCoalescesLatest(t *testing.T) {
	svc := newContextService(sliceNew(t.TempDir()), &revealCaptureIO{}, "ctx-dir-pending", "edit", 8)
	svc.dirWatchBusy = true
	svc.dirWatchActive = dirWatchJob{recID: "view-1", path: ".", gen: 1}
	for i := 2; i <= 200; i++ {
		svc.enqueueDirWatchJob(dirWatchJob{recID: "view-1", path: ".", gen: i, wantRoot: i%2 == 0})
	}
	if len(svc.dirWatchPending) != 1 {
		t.Fatalf("pending queue grew unbounded: %d entries", len(svc.dirWatchPending))
	}
	job, ok := svc.dirWatchPending["view-1"]
	if ok == false || job.gen != 200 || job.wantRoot == false {
		t.Fatalf("pending job did not coalesce to latest: %+v ok=%v", job, ok)
	}
	// A duplicate of the active job is ignored instead of queued.
	svc.enqueueDirWatchJob(dirWatchJob{recID: "view-1", path: ".", gen: 1})
	if got := svc.dirWatchPending["view-1"]; got.gen != 200 {
		t.Fatalf("active duplicate overwrote newer pending job: %+v", got)
	}
}

func TestDirWatchWorkerStopDuringChurnOverflow(t *testing.T) {
	work := t.TempDir()
	for i := 0; i < 80; i++ {
		dir := filepath.Join(work, "d"+formatInt64(int64(i)))
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 20; j++ {
			if err := os.WriteFile(filepath.Join(dir, "f"+formatInt64(int64(j))), []byte("x\n"), 0666); err != nil {
				t.Fatal(err)
			}
		}
	}
	w := newDirWatchWorker()
	w.ensureStart()
	select {
	case w.reqCh <- dirWatchJob{workRoot: work, recID: "v", path: ".", gen: 1, wantRoot: true}:
	default:
		t.Fatal("reqCh unexpectedly full")
	}
	// Overflow the bounded quick queue while full scan/churn is in flight; the
	// sender must drop without blocking and stop must still join promptly.
	for i := 0; i < 50; i++ {
		select {
		case w.quickCh <- dirWatchQuickBatch{jobs: []dirWatchJob{
			{workRoot: work, recID: "v", path: ".", gen: i + 2},
		}}:
		default:
		}
	}
	done := make(chan struct{})
	go func() {
		w.stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker stop hung during churn/overflow")
	}
}

func TestDirWatchImmediateTopLevelOnly(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub", "deep"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "deep", "f.txt"), []byte("x\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(work, "link")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("s\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "outlink")); err != nil {
		t.Fatal(err)
	}
	first := computeDirWatchImmediate(work, ".", nil)
	if strings.HasPrefix(first.sig, "v1:") == false || len(first.entries) != 4 {
		t.Fatalf("immediate snapshot entries=%d sig=%q", len(first.entries), first.sig)
	}
	if strings.Contains(first.sig, "secret.txt") {
		t.Fatal("immediate snapshot followed symlinked directory")
	}
	if line := first.metas["link"]; strings.HasSuffix(line, "|l") == false && strings.Contains(line, "|a.txt") == false {
		t.Fatalf("symlink metadata missing target: %q", line)
	}
	// Changing only a nested file (without changing the immediate directory's
	// metadata) must not alter the immediate top-level signature.
	oldInfo, err := os.Stat(filepath.Join(work, "sub", "deep", "f.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "deep", "f.txt"), []byte("longer\n"), 0666); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(work, "sub", "deep", "f.txt"), oldInfo.ModTime().Add(time.Second), oldInfo.ModTime().Add(time.Second))
	second := computeDirWatchImmediate(work, ".", nil)
	if second.sig != first.sig {
		t.Fatal("immediate signature changed for nested-only modification")
	}
	// Top-level create, rename, symlink retarget and delete are detected.
	if err := os.WriteFile(filepath.Join(work, "b.txt"), []byte("b\n"), 0666); err != nil {
		t.Fatal(err)
	}
	third := computeDirWatchImmediate(work, ".", nil)
	if third.sig == second.sig {
		t.Fatal("top-level create not detected")
	}
	if err := os.Rename(filepath.Join(work, "b.txt"), filepath.Join(work, "c.txt")); err != nil {
		t.Fatal(err)
	}
	fourth := computeDirWatchImmediate(work, ".", nil)
	if fourth.sig == third.sig {
		t.Fatal("top-level rename not detected")
	}
	if err := os.Remove(filepath.Join(work, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("c.txt", filepath.Join(work, "link")); err != nil {
		t.Fatal(err)
	}
	fifth := computeDirWatchImmediate(work, ".", nil)
	if fifth.sig == fourth.sig || strings.Contains(fifth.metas["link"], "|c.txt") == false {
		t.Fatal("symlink retarget not reflected in immediate snapshot")
	}
	if err := os.Remove(filepath.Join(work, "c.txt")); err != nil {
		t.Fatal(err)
	}
	sixth := computeDirWatchImmediate(work, ".", nil)
	if sixth.sig == fifth.sig {
		t.Fatal("top-level delete not detected")
	}
	// Cancellation while scanning an existing tree returns promptly.
	if _, complete := computeDirWatchFullScan(work, ".", closedChan()); complete {
		t.Fatal("cancelled full scan reported complete")
	}
}

func TestDirWatchFullScanTopHashes(t *testing.T) {
	work := t.TempDir()
	for _, d := range []string{"d1", "d2"} {
		if err := os.MkdirAll(filepath.Join(work, d, "sub"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, d, "sub", "f.txt"), []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	first, complete := computeDirWatchFullScan(work, ".", nil)
	if complete == false || first.entries < 6 {
		t.Fatalf("first full scan complete=%v entries=%d", complete, first.entries)
	}
	if _, ok := first.topHashes["d1"]; ok == false {
		t.Fatalf("missing d1 top hash: %+v", first.topHashes)
	}
	if _, ok := first.topHashes["d2"]; ok == false {
		t.Fatalf("missing d2 top hash: %+v", first.topHashes)
	}
	// Change nested content only in d1.
	if err := os.WriteFile(filepath.Join(work, "d1", "sub", "f.txt"), []byte("changed\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(work, "d1", "sub", "f.txt"),
		time.Now().Add(time.Second), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	second, complete := computeDirWatchFullScan(work, ".", nil)
	if complete == false || second.sig == first.sig {
		t.Fatalf("nested change not detected complete=%v", complete)
	}
	if second.topHashes["d1"] == first.topHashes["d1"] {
		t.Fatal("d1 nested hash did not change")
	}
	if second.topHashes["d2"] != first.topHashes["d2"] {
		t.Fatal("d2 nested hash changed unexpectedly")
	}
	// A top-level file changes the full signature but not per-top-dir hashes.
	if err := os.WriteFile(filepath.Join(work, "top.txt"), []byte("t\n"), 0666); err != nil {
		t.Fatal(err)
	}
	third, complete := computeDirWatchFullScan(work, ".", nil)
	if complete == false || third.sig == second.sig {
		t.Fatalf("top-level file change not detected complete=%v", complete)
	}
	if third.topHashes["d1"] != second.topHashes["d1"] || third.topHashes["d2"] != second.topHashes["d2"] {
		t.Fatal("top-level file change altered nested hashes")
	}
	// Removing a top-level directory drops its hash.
	if err := os.RemoveAll(filepath.Join(work, "d1")); err != nil {
		t.Fatal(err)
	}
	fourth, complete := computeDirWatchFullScan(work, ".", nil)
	if complete == false || fourth.sig == third.sig {
		t.Fatalf("top-level dir removal not detected complete=%v", complete)
	}
	if _, ok := fourth.topHashes["d1"]; ok {
		t.Fatal("removed d1 hash still present")
	}
}

func TestDirWatchWorkerQuickAndFullStop(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	w := newDirWatchWorker()
	w.ensureStart()
	res, _ := computeDirWatchFullScan(work, ".", nil)
	if res.complete == false {
		t.Fatal("fixture full scan incomplete")
	}
	// Exercise both worker loops and ensure stop cancels/joins cleanly.
	w.quickCh <- dirWatchQuickBatch{jobs: []dirWatchJob{
		{workRoot: work, recID: "v", path: ".", gen: 1},
	}}
	select {
	case r := <-w.resCh:
		if r.quick == false || len(r.quickResults) != 1 ||
			strings.HasPrefix(r.quickResults[0].imm.sig, "v1:") == false {
			t.Fatalf("unexpected quick result: %+v", r)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for quick result")
	}
	done := make(chan struct{})
	go func() {
		w.stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker stop hung")
	}
}

func TestDirWatchExcludesRuntimeDir(t *testing.T) {
	work := t.TempDir()
	runtime := filepath.Join(work, "out", "session")
	if err := os.MkdirAll(runtime, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	hostLog := filepath.Join(runtime, "host.log")
	if err := os.WriteFile(hostLog, []byte("first\n"), 0666); err != nil {
		t.Fatal(err)
	}
	excludes := dirWatchExcludePaths(work, runtime)
	if len(excludes) != 1 {
		t.Fatalf("runtime nested under work not excluded: %#v", excludes)
	}
	beforeFull, ok1 := computeDirWatchFullScanEx(work, ".", nil, excludes)
	beforeImm := computeDirWatchImmediateEx(work, ".", nil, excludes)
	beforeDirect := computeDirWatchImmediateEx(work, "out/session", nil, excludes)
	if !ok1 {
		t.Fatalf("initial full scan incomplete")
	}
	// Appending to host.log inside the runtime directory must not change any
	// watcher signature or immediate metadata, or the host.log write caused by
	// rendering a watcher event would retrigger the watcher forever.
	for i := 0; i < 5; i++ {
		f, err := os.OpenFile(hostLog, os.O_WRONLY|os.O_APPEND, 0666)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("another log line\n"); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	afterFull, ok2 := computeDirWatchFullScanEx(work, ".", nil, excludes)
	afterImm := computeDirWatchImmediateEx(work, ".", nil, excludes)
	afterDirect := computeDirWatchImmediateEx(work, "out/session", nil, excludes)
	if !ok2 {
		t.Fatalf("followup full scan incomplete")
	}
	if beforeFull.sig != afterFull.sig {
		t.Fatalf("runtime host.log write changed full signature: %s -> %s", beforeFull.sig, afterFull.sig)
	}
	if beforeImm.sig != afterImm.sig {
		t.Fatalf("runtime host.log write changed root immediate signature")
	}
	if beforeDirect.sig != afterDirect.sig {
		t.Fatalf("runtime host.log write changed runtime immediate signature")
	}
	if dirWatchMetaDiff(beforeImm.metas, afterImm.metas) != nil &&
		len(dirWatchMetaDiff(beforeImm.metas, afterImm.metas)) != 0 {
		t.Fatalf("runtime host.log write changed root immediate metadata: %#v", dirWatchMetaDiff(beforeImm.metas, afterImm.metas))
	}
	// A real workspace change outside runtime must still change the signature.
	if err := os.WriteFile(filepath.Join(work, "b.txt"), []byte("beta\n"), 0666); err != nil {
		t.Fatal(err)
	}
	changedFull, ok3 := computeDirWatchFullScanEx(work, ".", nil, excludes)
	if !ok3 || changedFull.sig == afterFull.sig {
		t.Fatalf("workspace change missed after excluding runtime")
	}
	// When runtime is outside work it is not included as an exclude path.
	if got := dirWatchExcludePaths(work, t.TempDir()); len(got) != 0 {
		t.Fatalf("external runtime should not be excluded: %#v", got)
	}
}

func TestDirWatchFullDerivesImmediateSnapshot(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub", "deep"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a.txt", "b.txt", ".hidden", "backup~"} {
		if err := os.WriteFile(filepath.Join(work, p), []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "deep", "nested.txt"), []byte("n\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub", filepath.Join(work, "link")); err != nil {
		t.Fatal(err)
	}
	for _, showHidden := range []bool{false, true} {
		for _, showBackups := range []bool{false, true} {
			full, derived, ok := computeDirWatchFullWithImmediateFilterEx(work, ".", nil, nil, showHidden, showBackups, true)
			if !ok || !full.complete {
				t.Fatalf("full+immediate hidden=%v backups=%v incomplete", showHidden, showBackups)
			}
			want := computeDirWatchImmediateFilterEx(work, ".", nil, nil, showHidden, showBackups)
			if derived.sig != want.sig {
				t.Fatalf("derived sig=%q want %q hidden=%v backups=%v", derived.sig, want.sig, showHidden, showBackups)
			}
			if len(derived.metas) != len(want.metas) {
				t.Fatalf("derived metas=%d want %d", len(derived.metas), len(want.metas))
			}
			for k, v := range want.metas {
				if derived.metas[k] != v {
					t.Fatalf("derived meta %q=%q want %q", k, derived.metas[k], v)
				}
			}
			if len(derived.entries) != len(want.entries) {
				t.Fatalf("derived entries=%d want %d", len(derived.entries), len(want.entries))
			}
			for i := range want.entries {
				d, w := derived.entries[i], want.entries[i]
				if d.Name != w.Name || d.Path != w.Path || d.Kind != w.Kind ||
					d.Size != w.Size || d.Mtime != w.Mtime ||
					d.Hidden != w.Hidden || d.Backup != w.Backup {
					t.Fatalf("entry %d derived=%+v want %+v", i, d, w)
				}
			}
		}
	}
	// Excluded immediate entries keep the historical standalone scan path.
	exclude := filepath.Join(work, "sub")
	_, derived, ok := computeDirWatchFullWithImmediateFilterEx(work, ".", nil, []string{exclude}, false, false, true)
	if !ok {
		t.Fatal("excluded full+immediate unavailable")
	}
	want := computeDirWatchImmediateFilterEx(work, ".", nil, []string{exclude}, false, false)
	if derived.sig != want.sig || len(derived.entries) != len(want.entries) {
		t.Fatal("excluded derived immediate mismatch")
	}
}

func TestDirWatchFlatListingSkipsRecursiveScan(t *testing.T) {
	work := t.TempDir()
	for i := 0; i < 20; i++ {
		if err := os.WriteFile(filepath.Join(work, "f"+formatInt64(int64(i))+".txt"), []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc := newContextService(sliceNew(work), &revealCaptureIO{}, "ctx-flat-watch", "edit", 8)
	svc.dirWatchIntervalMs = DefaultDirWatchIntervalMs
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	svc.handleLine(`{"v":1,"id":"od","op":"open-dir","path":"."}`)
	rec := svc.vm.byDirPath["."]
	if rec == nil || !dirWatchFlatListing(rec.Dir) {
		t.Fatal("flat fixture not detected as flat")
	}
	svc.dirWatchBaseline(rec)
	if got := atomic.LoadInt64(&svc.dirWatchWorker.fullScans); got != 0 {
		t.Fatalf("flat listing queued full scan count=%d", got)
	}
	d := &dirViewState{Path: ".", Entries: []dirEntry{{Name: "sub", Kind: "dir", Mode: syscall.S_IFDIR}}}
	if dirWatchFlatListing(d) {
		t.Fatal("listing with subdirectory reported flat")
	}
}

func TestDirWatchFlatDeletedBeforeFirstQuickScan(t *testing.T) {
	work := t.TempDir()
	ephemeral := filepath.Join(work, "ephemeral")
	if err := os.MkdirAll(ephemeral, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ephemeral, "x.txt"), []byte("x\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-flat-deleted", "edit", 8)
	svc.dirWatchIntervalMs = DefaultDirWatchIntervalMs
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	svc.handleLine(`{"v":1,"id":"od","op":"open-dir","path":"ephemeral"}`)
	rec := svc.vm.byDirPath["ephemeral"]
	if rec == nil || !dirWatchFlatListing(rec.Dir) {
		t.Fatal("ephemeral fixture not detected as flat listing")
	}
	st := svc.dirWatchWorker.states[rec.ID]
	if st == nil || !st.immReady || st.immSig == "" || st.immMetas == nil ||
		st.immAt.IsZero() {
		t.Fatalf("flat baseline not established synchronously: %+v", st)
	}
	rev := rec.Dir.Revision
	if err := os.RemoveAll(ephemeral); err != nil {
		t.Fatal(err)
	}
	job := dirWatchJob{
		workRoot: work, recID: rec.ID, path: rec.Dir.Path, gen: rec.Dir.watchGen,
		showHidden: rec.Dir.ShowHidden, showBackups: rec.Dir.ShowBackups,
	}
	imm := computeDirWatchImmediateFilterEx(work, rec.Dir.Path, nil, nil,
		rec.Dir.ShowHidden, rec.Dir.ShowBackups)
	svc.handleDirWatchQuickResult(dirWatchResult{
		quick: true,
		quickResults: []dirWatchQuickResult{{
			job: job, imm: imm, duration: time.Millisecond,
		}},
	})
	if rec.Dir.Revision <= rev || rec.Dir.invalidMode != "watch" {
		t.Fatalf("deleted flat dir not refreshed: rev=%d mode=%q", rec.Dir.Revision, rec.Dir.invalidMode)
	}
	if len(rec.Dir.Entries) != 0 {
		t.Fatalf("deleted flat dir kept entries: %+v", rec.Dir.Entries)
	}
}

func TestDirWatchSyncBaselineFirstFullResultWithoutRootEntriesIsQuiet(t *testing.T) {
	work := t.TempDir()
	for _, name := range []string{"alpha.txt", "visible.txt"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	svc := newContextService(sliceNew(work), &revealCaptureIO{}, "ctx-sync-first-full", "edit", 8)
	svc.dirWatchIntervalMs = DefaultDirWatchIntervalMs
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	svc.handleLine(`{"v":1,"id":"od","op":"open-dir","path":"."}`)
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil || rec.Dir.watchSig == "" {
		t.Fatalf("sync baseline not established: %+v", rec)
	}
	st := svc.dirWatchWorker.states[rec.ID]
	if st == nil {
		t.Fatal("missing watch state")
	}
	if st.immReady {
		t.Fatal("sync baseline unexpectedly populated immediate snapshot")
	}
	// A full job with wantRoot=false carries no immediate entries; the first
	// result after a synchronous baseline must initialize quietly rather than
	// reporting every listed entry as a change.
	sig := rec.Dir.watchSig
	imm := computeDirWatchImmediateFilterEx(work, rec.Dir.Path, nil, nil,
		rec.Dir.ShowHidden, rec.Dir.ShowBackups)
	imm.entries = nil
	rev := rec.Dir.Revision
	changed := svc.applyDirWatchFullResult(rec, st, dirWatchResult{
		job: dirWatchJob{recID: rec.ID, path: rec.Dir.Path, gen: rec.Dir.watchGen},
		sig: sig, imm: imm,
	})
	if changed || rec.Dir.Revision != rev {
		t.Fatalf("first full result after sync baseline reported spurious change: changed=%v rev=%d->%d",
			changed, rev, rec.Dir.Revision)
	}
	if !st.immReady {
		t.Fatal("first full result did not initialize immediate snapshot")
	}
}
