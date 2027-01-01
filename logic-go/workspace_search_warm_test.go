//go:build cgo

package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func wsWarmFastConfig() *workspaceSearchWarmConfig {
	return &workspaceSearchWarmConfig{
		Debounce:    2 * time.Millisecond,
		MinGap:      5 * time.Millisecond,
		Timeout:     2 * time.Second,
		BackoffBase: 5 * time.Millisecond,
		BackoffMax:  20 * time.Millisecond,
	}
}

func newWSWarmServiceBase(t *testing.T, work, rt string, cfg *workspaceSearchWarmConfig, hook func(bool)) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-ws-warm", "edit", 8)
	svc.runtimeDir = rt
	svc.wsWarmConfig = cfg
	svc.wsWarmHook = hook
	t.Cleanup(func() {
		svc.closeAsync()
		done := make(chan struct{})
		go func() {
			svc.waitWorkspaceSearchWarm()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("workspace-search warm worker did not stop on shutdown")
		}
	})
	return svc, ioc
}

func wsWarmSendHello(t *testing.T, svc *contextService, ioc *revealCaptureIO, role string) {
	t.Helper()
	line, _ := json.Marshal(map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	})
	svc.handleLine(string(line))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
}

func wsWarmWaitHook(t *testing.T, ch <-chan bool) bool {
	t.Helper()
	select {
	case ok := <-ch:
		return ok
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for workspace-search warm hook")
		return false
	}
}

func wsWarmBuildFixture(t *testing.T, work string, files int) {
	t.Helper()
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("dir%02d/f%03d.txt", i%7, i)
		content := fmt.Sprintf("ordinary filler line %d\n", i)
		if i%10 == 0 {
			content += fmt.Sprintf("needle_token appears in file %d\n", i)
		}
		wsFTSWriteText(t, work, rel, content)
	}
	wsFTSWriteText(t, work, "sub/nested.txt", "nested needle_token line\n")
}

func wsWarmDirect(t *testing.T, svc *contextService, work, rootRel, query string, ci bool) (workspaceSearchResult, bool, bool) {
	t.Helper()
	matcher, err := compileWorkspaceSearchMatcher(query, false, !ci)
	if err != nil {
		t.Fatal(err)
	}
	fullRoot := resolveWorkPath(work, rootRel)
	return svc.runWorkspaceSearchTaskInfo(work, rootRel, fullRoot, "search-test", matcher,
		"literal", !ci, true, workspaceSearchDefaultLimit, 5000,
		make(chan struct{}), make(chan struct{}))
}

func TestWorkspaceSearchWarmStartupFirstSearchFastPathAndNoMutation(t *testing.T) {
	work := t.TempDir()
	wsWarmBuildFixture(t, work, 80)
	wsFTSWriteText(t, work, "sub/big.txt", strings.Repeat("Needle_TOKEN upper filler\n", 200))
	before := wsFTSSnapshotTree(t, work)
	rt := t.TempDir()
	hookCh := make(chan bool, 16)
	svc, ioc := newWSWarmServiceBase(t, work, rt, wsWarmFastConfig(), func(ok bool) { hookCh <- ok })
	wsWarmSendHello(t, svc, ioc, "edit")
	if ok := wsWarmWaitHook(t, hookCh); !ok {
		t.Fatalf("startup warm refresh did not succeed")
	}
	runs, oks := svc.workspaceSearchWarmStats()
	if runs < 1 || oks < 1 {
		t.Fatalf("warm stats after startup = runs=%d oks=%d", runs, oks)
	}
	wsFTSAssertSafeIndex(t, rt)
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("background warm mutated workspace")
	}

	// First eligible literal search after warmup uses the FTS fast path and
	// matches the authoritative scanner byte-for-byte.
	want, bstopped := wsFTSBaseline(t, work, ".", "needle_token", workspaceSearchDefaultLimit, 5000)
	if bstopped {
		t.Fatal("baseline literal search stopped")
	}
	got, stopped, used := wsWarmDirect(t, svc, work, ".", "needle_token", false)
	if stopped || !used {
		t.Fatalf("first literal search after warm: stopped=%v usedFTS=%v", stopped, used)
	}
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		t.Fatalf("first literal search mismatch:\ngot=%s\nwant=%s", gb, wb)
	}
	// Service-level async search also matches and the workspace stays read-only.
	r := wsSearch(t, svc, ioc, map[string]any{"id": "warm-first", "op": "workspace-search", "query": "needle_token"})
	if r["ok"] != true || int(r["match_count"].(float64)) != want.MatchCount {
		t.Fatalf("service first search = %v want count=%d", r, want.MatchCount)
	}
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("workspace changed during warmed searches")
	}
	wsFTSAssertSafeIndex(t, rt)
}

func TestWorkspaceSearchWarmDebounceCoalesceAndWatcherRefresh(t *testing.T) {
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "first needle_token line\n")
	rt := t.TempDir()
	cfg := &workspaceSearchWarmConfig{
		Debounce:    120 * time.Millisecond,
		MinGap:      time.Millisecond,
		Timeout:     2 * time.Second,
		BackoffBase: time.Millisecond,
		BackoffMax:  5 * time.Millisecond,
	}
	hookCh := make(chan bool, 64)
	svc, ioc := newWSWarmServiceBase(t, work, rt, cfg, func(ok bool) { hookCh <- ok })
	wsWarmSendHello(t, svc, ioc, "edit")
	// Burst of watcher-change notifications during the startup debounce must
	// coalesce into one bounded refresh, not one scan per notification.
	for i := 0; i < 40; i++ {
		svc.workspaceSearchWarmKick(wsWarmReasonWatch)
	}
	if ok := wsWarmWaitHook(t, hookCh); !ok {
		t.Fatalf("coalesced warm refresh did not succeed")
	}
	if runs, oks := svc.workspaceSearchWarmStats(); runs != 1 || oks != 1 {
		t.Fatalf("burst warm stats = runs=%d oks=%d, want 1/1", runs, oks)
	}
	if _, err := os.Lstat(filepath.Join(rt, workspaceFTSIndexFilename)); err != nil {
		t.Fatalf("expected warmed index: %v", err)
	}

	// A workspace file change + watcher notification triggers a debounced
	// refresh that makes the new literal match available via FTS.
	wsFTSWriteText(t, work, "b.txt", "fresh_needle_after_change\n")
	svc.workspaceSearchWarmKick(wsWarmReasonWatch)
	if ok := wsWarmWaitHook(t, hookCh); !ok {
		t.Fatalf("watcher-triggered warm refresh did not succeed")
	}
	if runs, _ := svc.workspaceSearchWarmStats(); runs < 2 {
		t.Fatalf("watcher change did not schedule refresh: runs=%d", runs)
	}
	want, bstopped := wsFTSBaseline(t, work, ".", "fresh_needle_after_change", workspaceSearchDefaultLimit, 5000)
	if bstopped {
		t.Fatal("baseline search stopped")
	}
	got, stopped, used := wsWarmDirect(t, svc, work, ".", "fresh_needle_after_change", false)
	if stopped || !used || !reflect.DeepEqual(got, want) || got.MatchCount != 1 {
		t.Fatalf("post-change fast search: stopped=%v used=%v got=%+v want=%+v", stopped, used, got, want)
	}
}

func TestWorkspaceSearchWarmSkipsUnsafePathsAndRoots(t *testing.T) {
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "needle_token unsafe test\n")

	// Runtime dir nested inside the workspace is excluded: no worker/index.
	rtInside := filepath.Join(work, "runtime")
	if err := os.Mkdir(rtInside, 0o700); err != nil {
		t.Fatal(err)
	}
	before := wsFTSSnapshotTree(t, work)
	hookCh := make(chan bool, 4)
	svc, ioc := newWSWarmServiceBase(t, work, rtInside, wsWarmFastConfig(), func(ok bool) { hookCh <- ok })
	wsWarmSendHello(t, svc, ioc, "edit")
	time.Sleep(15 * time.Millisecond)
	if runs, oks := svc.workspaceSearchWarmStats(); runs != 0 || oks != 0 {
		t.Fatalf("warm started for runtime-inside-workspace: runs=%d oks=%d", runs, oks)
	}
	if _, err := os.Lstat(filepath.Join(rtInside, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("warm wrote index inside workspace (err=%v)", err)
	}
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("workspace modified by skip path")
	}

	// Symlinked runtime dir and symlinked work root are rejected without
	// creating an index or spawning a worker.
	rtReal := t.TempDir()
	rtLink := filepath.Join(t.TempDir(), "rt-link")
	if err := os.Symlink(rtReal, rtLink); err != nil {
		t.Fatal(err)
	}
	hookCh2 := make(chan bool, 4)
	svc2, ioc2 := newWSWarmServiceBase(t, work, rtLink, wsWarmFastConfig(), func(ok bool) { hookCh2 <- ok })
	wsWarmSendHello(t, svc2, ioc2, "edit")
	if runs, _ := svc2.workspaceSearchWarmStats(); runs != 0 {
		t.Fatalf("warm started for symlinked runtime dir: runs=%d", runs)
	}
	if _, err := os.Lstat(filepath.Join(rtReal, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("warm created index via symlinked runtime (err=%v)", err)
	}

	workLink := filepath.Join(t.TempDir(), "work-link")
	if err := os.Symlink(work, workLink); err != nil {
		t.Fatal(err)
	}
	rtSafe := t.TempDir()
	hookCh3 := make(chan bool, 4)
	svc3, ioc3 := newWSWarmServiceBase(t, workLink, rtSafe, wsWarmFastConfig(), func(ok bool) { hookCh3 <- ok })
	wsWarmSendHello(t, svc3, ioc3, "edit")
	if runs, _ := svc3.workspaceSearchWarmStats(); runs != 0 {
		t.Fatalf("warm started for symlinked work root: runs=%d", runs)
	}
	if _, err := os.Lstat(filepath.Join(rtSafe, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("warm created index for symlinked root (err=%v)", err)
	}
}

func TestWorkspaceSearchWarmFileWatcherTriggersRefresh(t *testing.T) {
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "watcher_needle_one\n")
	rt := t.TempDir()
	hookCh := make(chan bool, 32)
	svc, ioc := newWSWarmServiceBase(t, work, rt, wsWarmFastConfig(), func(ok bool) { hookCh <- ok })
	wsWarmSendHello(t, svc, ioc, "edit")
	if ok := wsWarmWaitHook(t, hookCh); !ok {
		t.Fatalf("startup warm failed")
	}
	line, _ := json.Marshal(map[string]any{
		"v": 1, "id": "open", "source": "agent", "actor": "ws-warm", "op": "open-file", "path": "a.txt",
	})
	svc.handleLine(string(line))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	wsFTSWriteText(t, work, "a.txt", "watcher_needle_two\n")
	beforeRuns, _ := svc.workspaceSearchWarmStats()
	if !svc.scanFileWatcher() {
		t.Fatalf("file watcher did not detect external change")
	}
	if ok := wsWarmWaitHook(t, hookCh); !ok {
		t.Fatalf("file-watcher triggered warm refresh failed")
	}
	if runs, _ := svc.workspaceSearchWarmStats(); runs <= beforeRuns {
		t.Fatalf("file watcher change did not trigger warm refresh: runs=%d before=%d", runs, beforeRuns)
	}
	want, bstopped := wsFTSBaseline(t, work, ".", "watcher_needle_two", workspaceSearchDefaultLimit, 5000)
	if bstopped {
		t.Fatal("baseline search stopped")
	}
	got, stopped, used := wsWarmDirect(t, svc, work, ".", "watcher_needle_two", false)
	if stopped || !used || !reflect.DeepEqual(got, want) || got.MatchCount != 1 {
		t.Fatalf("post-watcher fast search: stopped=%v used=%v got=%+v want=%+v", stopped, used, got, want)
	}
}

func TestWorkspaceSearchWarmIndexReuseAfterRestart(t *testing.T) {
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "restart needle_token line\n")
	rt := t.TempDir()
	hookCh := make(chan bool, 16)
	svc1, ioc1 := newWSWarmServiceBase(t, work, rt, wsWarmFastConfig(), func(ok bool) { hookCh <- ok })
	wsWarmSendHello(t, svc1, ioc1, "edit")
	if ok := wsWarmWaitHook(t, hookCh); !ok {
		t.Fatalf("first warm failed")
	}
	idxPath := wsFTSAssertSafeIndex(t, rt)
	fi1, err := os.Lstat(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	svc1.closeAsync()
	svc1.waitWorkspaceSearchWarm()

	// Add a file between restarts; the second context reuses and incrementally
	// updates the same safe index file instead of rebuilding it.
	wsFTSWriteText(t, work, "b.txt", "new_file_after_restart needle_token\n")
	svc2, ioc2 := newWSWarmServiceBase(t, work, rt, wsWarmFastConfig(), func(ok bool) { hookCh <- ok })
	wsWarmSendHello(t, svc2, ioc2, "edit")
	if ok := wsWarmWaitHook(t, hookCh); !ok {
		t.Fatalf("restart warm failed")
	}
	wsFTSAssertSafeIndex(t, rt)
	fi2, err := os.Lstat(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(fi1, fi2) {
		t.Fatalf("restart recreated index instead of reusing it")
	}
	want, bstopped := wsFTSBaseline(t, work, ".", "new_file_after_restart", workspaceSearchDefaultLimit, 5000)
	if bstopped {
		t.Fatal("baseline search stopped")
	}
	got, stopped, used := wsWarmDirect(t, svc2, work, ".", "new_file_after_restart", false)
	if stopped || !used || !reflect.DeepEqual(got, want) || got.MatchCount != 1 {
		t.Fatalf("restart reused index search: stopped=%v used=%v got=%+v want=%+v", stopped, used, got, want)
	}
}

func TestWorkspaceSearchWarmStopCancelAndTryLockFallback(t *testing.T) {
	work := t.TempDir()
	wsFTSWriteText(t, work, "a.txt", "needle_token lock test\n")

	// Pre-cancelled/closed stop channel: direct warm refresh is a bounded no-op
	// and writes no index.
	rtStopped := t.TempDir()
	svcStopped := &contextService{core: sliceNew(work), runtimeDir: rtStopped}
	stop := make(chan struct{})
	close(stop)
	ctrl := newWorkspaceSearchControl(time.Now().Add(time.Second), nil, stop)
	if res := svcStopped.workspaceFTSWarmRefresh(ctrl); res != wsWarmSkipped {
		t.Fatalf("stopped warm refresh = %v, want skipped", res)
	}
	if _, err := os.Lstat(filepath.Join(rtStopped, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("stopped warm refresh created an index (err=%v)", err)
	}

	// TryLock held by a foreground search: background refresh falls back
	// (busy), does not wait/spin, and shutdown stops the worker promptly.
	rtBusy := t.TempDir()
	cfg := wsWarmFastConfig()
	cfg.BackoffBase = 50 * time.Millisecond
	cfg.BackoffMax = 100 * time.Millisecond
	hookCh := make(chan bool, 32)
	svc, ioc := newWSWarmServiceBase(t, work, rtBusy, cfg, func(ok bool) { hookCh <- ok })
	svc.workspaceSearchFTSMu.Lock()
	wsWarmSendHello(t, svc, ioc, "edit")
	if ok := wsWarmWaitHook(t, hookCh); ok {
		t.Fatalf("warm refresh unexpectedly succeeded while fast-path lock held")
	}
	if runs, oks := svc.workspaceSearchWarmStats(); runs < 1 || oks != 0 {
		t.Fatalf("busy warm stats = runs=%d oks=%d", runs, oks)
	}
	if _, err := os.Lstat(filepath.Join(rtBusy, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("busy warm refresh created index without lock (err=%v)", err)
	}
	svc.workspaceSearchFTSMu.Unlock()
	svc.closeAsync()
	done := make(chan struct{})
	go func() {
		svc.waitWorkspaceSearchWarm()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("warm worker did not exit on shutdown")
	}
}

func TestWorkspaceSearchWarmTimeoutBounded(t *testing.T) {
	work := t.TempDir()
	for i := 0; i < 1200; i++ {
		wsFTSWriteText(t, work, fmt.Sprintf("bulk/f%04d.txt", i),
			strings.Repeat("no match filler line\n", 8))
	}
	before := wsFTSSnapshotTree(t, work)
	rt := t.TempDir()
	cfg := &workspaceSearchWarmConfig{
		Debounce:    time.Millisecond,
		MinGap:      time.Millisecond,
		Timeout:     time.Millisecond,
		BackoffBase: 500 * time.Millisecond,
		BackoffMax:  time.Second,
	}
	hookCh := make(chan bool, 8)
	svc, ioc := newWSWarmServiceBase(t, work, rt, cfg, func(ok bool) { hookCh <- ok })
	start := time.Now()
	wsWarmSendHello(t, svc, ioc, "edit")
	if ok := wsWarmWaitHook(t, hookCh); ok {
		// Extremely unlikely on a 1200-file tree with a 1 ms deadline; if it
		// ever happens, the contract only requires bounded work/no mutation.
		t.Logf("warm refresh completed within 1ms deadline on this host")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout-bounded warm refresh took %v", elapsed)
	}
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("timed-out warm refresh mutated workspace")
	}
	if _, err := os.Lstat(filepath.Join(rt, workspaceFTSIndexFilename)); err == nil {
		wsFTSAssertSafeIndex(t, rt)
	}
}

func TestWorkspaceSearchWarmConcurrentRaces(t *testing.T) {
	work := t.TempDir()
	wsWarmBuildFixture(t, work, 30)
	rt := t.TempDir()
	cfg := wsWarmFastConfig()
	cfg.Debounce = time.Millisecond
	cfg.MinGap = time.Millisecond
	var hooks atomic.Int64
	svc, ioc := newWSWarmServiceBase(t, work, rt, cfg, func(ok bool) {
		hooks.Add(1)
	})
	wsWarmSendHello(t, svc, ioc, "edit")
	matcher, err := compileWorkspaceSearchMatcher("needle_token", false, true)
	if err != nil {
		t.Fatal(err)
	}
	want, stopped := wsFTSBaseline(t, work, ".", "needle_token", workspaceSearchDefaultLimit, 5000)
	if stopped {
		t.Fatal("baseline stopped")
	}
	var wg sync.WaitGroup
	errCh := make(chan string, 32)
	for g := 0; g < 4; g++ {
		g := g
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 12; i++ {
				svc.workspaceSearchWarmKick(wsWarmReasonWatch)
				if g == 0 && i%4 == 0 {
					svc.workspaceSearchWarmKick(wsWarmReasonSearch)
				}
				got, stop, _ := svc.runWorkspaceSearchTaskInfo(work, ".", work,
					"search-test", matcher, "literal", true, true,
					workspaceSearchDefaultLimit, 5000, make(chan struct{}), make(chan struct{}))
				if stop {
					errCh <- fmt.Sprintf("stop g=%d i=%d", g, i)
					return
				}
				if !reflect.DeepEqual(got, want) {
					errCh <- fmt.Sprintf("mismatch g=%d i=%d", g, i)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}
	if hooks.Load() == 0 {
		t.Fatalf("background warm never ran under concurrent load")
	}
	svc.closeAsync()
	svc.waitWorkspaceSearchWarm()
	wsFTSAssertSafeIndex(t, rt)
}
