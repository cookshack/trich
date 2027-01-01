//go:build cgo

package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func catalogPersistStatusForTest(svc *contextService) (writes, pending, dirtyCatalog, dirtyScan int, dirtyReset bool) {
	svc.sessionCatalogStateMu.Lock()
	defer svc.sessionCatalogStateMu.Unlock()
	if p := svc.sessionCatalogPersist; p != nil {
		writes = int(p.writeAttempts)
		pending = len(p.queue)
	}
	return writes, pending, len(svc.sessionCatalogDirty), len(svc.sessionStoreScanDirty), svc.sessionStoreScanReset
}

func waitForCatalogPersist(t *testing.T, svc *contextService, desc string, cond func(writes, pending, dirtyCatalog, dirtyScan int, dirtyReset bool) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		w, p, dc, ds, dr := catalogPersistStatusForTest(svc)
		if cond(w, p, dc, ds, dr) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s: writes=%d pending=%d dirtyCatalog=%d dirtyScan=%d dirtyReset=%v",
				desc, w, p, dc, ds, dr)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSessionCatalogBurstCoalescesWrites(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	t.Cleanup(func() { svc.closeSessionCatalogWriter() })
	path := svc.sessionCatalogPath()

	// A burst of creates, updates, and closes should coalesce in the background
	// instead of doing one durable transaction per operation.
	for i := 0; i < 40; i++ {
		sid := fmt.Sprintf("ses_burst_%02d", i)
		svc.catalogPut(catalogTestEntry(sid, "initial "+sid))
	}
	updated := map[string]string{}
	for i := 0; i < 10; i++ {
		sid := fmt.Sprintf("ses_burst_%02d", i)
		title := "updated " + sid
		svc.catalogPut(catalogTestEntry(sid, title))
		updated[sid] = title
	}
	removed := []string{"ses_burst_30", "ses_burst_31", "ses_burst_32", "ses_burst_33"}
	if !svc.catalogRemove(removed...) {
		t.Fatal("catalogRemove returned false for burst closes")
	}
	removedSet := map[string]bool{}
	for _, sid := range removed {
		removedSet[sid] = true
	}

	waitForCatalogPersist(t, svc, "coalesced burst flush", func(writes, pending, dirtyCatalog, dirtyScan int, dirtyReset bool) bool {
		return writes >= 1 && pending == 0 && dirtyCatalog == 0 && dirtyScan == 0 && !dirtyReset
	})
	writes, _, _, _, _ := catalogPersistStatusForTest(svc)
	if writes > 2 {
		t.Fatalf("burst coalesced into %d writes, want <= 2", writes)
	}

	entries := loadCatalogTestEntries(t, path)
	if len(entries) != 36 {
		t.Fatalf("persisted entries=%d want 36", len(entries))
	}
	for i := 0; i < 40; i++ {
		sid := fmt.Sprintf("ses_burst_%02d", i)
		if removedSet[sid] {
			if entries[sid] != nil {
				t.Fatalf("removed entry %s retained", sid)
			}
			continue
		}
		e := entries[sid]
		if e == nil {
			t.Fatalf("created entry %s lost", sid)
		}
		want := "initial " + sid
		if title, ok := updated[sid]; ok {
			want = title
		}
		if e.Title != want {
			t.Fatalf("%s title=%q want %q", sid, e.Title, want)
		}
	}
}

func TestSessionCatalogBurstExplicitFlushCoalescesOneWrite(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	t.Cleanup(func() { svc.closeSessionCatalogWriter() })
	path := svc.sessionCatalogPath()

	for i := 0; i < 32; i++ {
		sid := fmt.Sprintf("ses_flush_%02d", i)
		svc.catalogPut(catalogTestEntry(sid, "v1 "+sid))
		svc.catalogPut(catalogTestEntry(sid, "v2 "+sid))
	}
	mustFlushCatalogForTest(t, svc)
	writes, _, _, _, _ := catalogPersistStatusForTest(svc)
	if writes != 1 {
		t.Fatalf("burst explicit flush writes=%d want 1", writes)
	}
	entries := loadCatalogTestEntries(t, path)
	if len(entries) != 32 {
		t.Fatalf("entries=%d want 32", len(entries))
	}
	for i := 0; i < 32; i++ {
		sid := fmt.Sprintf("ses_flush_%02d", i)
		if entries[sid] == nil || entries[sid].Title != "v2 "+sid {
			t.Fatalf("entry %s mismatch: %#v", sid, entries[sid])
		}
	}
}

func TestSessionCatalogAsyncFailureRetainsDirtyAndRetries(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	t.Cleanup(func() { svc.closeSessionCatalogWriter() })
	path := svc.sessionCatalogPath()

	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "target.sqlite")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	svc.catalogPut(catalogTestEntry("ses_retry", "Retry entry"))

	waitForCatalogPersist(t, svc, "failed async write retained dirty", func(writes, pending, dirtyCatalog, dirtyScan int, dirtyReset bool) bool {
		return writes >= 1 && dirtyCatalog == 1
	})
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("failed async write replaced symlink: fi=%v err=%v", fi, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("failed async write modified target: data=%q err=%v", data, err)
	}

	// Removing the symlink lets the background retry commit the retained dirty
	// entry without an explicit flush.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	waitForCatalogPersist(t, svc, "async retry commit", func(writes, pending, dirtyCatalog, dirtyScan int, dirtyReset bool) bool {
		return writes >= 2 && pending == 0 && dirtyCatalog == 0
	})
	entries := loadCatalogTestEntries(t, path)
	if entries["ses_retry"] == nil || entries["ses_retry"].Title != "Retry entry" {
		t.Fatalf("retried catalog entry missing: %#v", entries)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("retry modified symlink target: data=%q err=%v", data, err)
	}
}

func TestSessionCatalogShutdownFlushesPendingBurst(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	svc.stopCh = make(chan struct{})
	path := svc.sessionCatalogPath()

	for i := 0; i < 48; i++ {
		sid := fmt.Sprintf("ses_shutdown_%02d", i)
		svc.catalogPut(catalogTestEntry(sid, "before close "+sid))
	}
	for i := 0; i < 6; i++ {
		sid := fmt.Sprintf("ses_shutdown_%02d", i)
		svc.catalogPut(catalogTestEntry(sid, "updated before close "+sid))
	}
	if !svc.catalogRemove("ses_shutdown_46", "ses_shutdown_47") {
		t.Fatal("batch remove failed")
	}
	// No explicit flush before shutdown: closeAsync is a durability boundary.
	svc.closeAsync()
	if svc.sessionCatalogWriter != nil {
		t.Fatalf("closeAsync left catalog writer open: %+v", svc.sessionCatalogWriter)
	}
	entries := loadCatalogTestEntries(t, path)
	if len(entries) != 46 {
		t.Fatalf("shutdown catalog entries=%d want 46", len(entries))
	}
	for i := 0; i < 46; i++ {
		sid := fmt.Sprintf("ses_shutdown_%02d", i)
		want := "before close " + sid
		if i < 6 {
			want = "updated before close " + sid
		}
		if entries[sid] == nil || entries[sid].Title != want {
			t.Fatalf("shutdown entry %s mismatch: %#v", sid, entries[sid])
		}
	}
	if entries["ses_shutdown_46"] != nil || entries["ses_shutdown_47"] != nil {
		t.Fatalf("shutdown catalog retained removed rows: %#v", entries)
	}
}

func TestSessionCatalogAsyncPathChangeWritesEachCatalog(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	t.Cleanup(func() { svc.closeSessionCatalogWriter() })
	pathA := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_path_a", "A"))

	dirB := t.TempDir()
	svc.runtimeDir = dirB
	pathB := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_path_b", "B"))
	mustFlushCatalogForTest(t, svc)

	entriesA := loadCatalogTestEntries(t, pathA)
	if len(entriesA) != 1 || entriesA["ses_path_a"] == nil || entriesA["ses_path_b"] != nil {
		t.Fatalf("catalog A mismatch: %#v", entriesA)
	}
	entriesB := loadCatalogTestEntries(t, pathB)
	if len(entriesB) != 1 || entriesB["ses_path_b"] == nil || entriesB["ses_path_a"] != nil {
		t.Fatalf("catalog B mismatch: %#v", entriesB)
	}
	if w := svc.sessionCatalogWriter; w == nil || w.path != pathB || w.db == nil {
		t.Fatalf("writer not reset to path B: %+v", w)
	}
}

func TestSessionCatalogAsyncConcurrentBurstMutationAndWriter(t *testing.T) {
	t.Parallel()
	svc := newCatalogTestService(t)
	t.Cleanup(func() { svc.closeSessionCatalogWriter() })

	for round := 0; round < 8; round++ {
		for i := 0; i < 15; i++ {
			sid := fmt.Sprintf("ses_race_%02d", (round*7+i)%20)
			svc.catalogPut(catalogTestEntry(sid, fmt.Sprintf("round %d entry %d", round, i)))
		}
		if round%2 == 0 {
			svc.catalogRemove(fmt.Sprintf("ses_race_%02d", round%20))
		}
		// Let the debounce fire and the background writer start committing
		// while the next round continues mutating; wait for a real write
		// attempt instead of a fixed sleep so load cannot skip a round.
		baseWrites, _, _, _, _ := catalogPersistStatusForTest(svc)
		waitForCatalogPersist(t, svc, "round write start", func(writes, pending, dirtyCatalog, dirtyScan int, dirtyReset bool) bool {
			return writes > baseWrites
		})
	}
	mustFlushCatalogForTest(t, svc)

	expected := make(map[string]*codeSessionCatalogEntry, len(svc.sessionCatalog))
	for sid, e := range svc.sessionCatalog {
		if e != nil {
			expected[sid] = e
		}
	}
	entries := loadCatalogTestEntries(t, svc.sessionCatalogPath())
	if len(entries) != len(expected) {
		t.Fatalf("persisted entries=%d want %d", len(entries), len(expected))
	}
	for sid, e := range expected {
		got := entries[sid]
		if got == nil || got.Title != e.Title || got.UpdatedAt != e.UpdatedAt {
			t.Fatalf("entry %s mismatch: got=%#v want=%#v", sid, got, e)
		}
	}
}

func TestRestoreSaveFlushesCatalogBeforeResponse(t *testing.T) {
	t.Parallel()
	runtimeDir := t.TempDir()
	restorePath := filepath.Join(runtimeDir, "restore.json")
	svc, ioc := newRestoreAuditService(t, runtimeDir, "command", "ctx-restore-catalog", restorePath, nil)
	svc.runtimeDir = runtimeDir
	catalogPath := svc.sessionCatalogPath()
	svc.catalogPut(catalogTestEntry("ses_restore_flush", "Restore flush"))

	resp := restoreAuditReq(t, svc, ioc, map[string]any{"id": "save", "op": "restore-save"})
	if resp["ok"] != true {
		t.Fatalf("restore-save failed: %v", resp)
	}
	// handleRestoreSave flushes the catalog synchronously before responding, so
	// the entry must already be durable without any explicit test flush.
	entries := loadCatalogTestEntries(t, catalogPath)
	if entries["ses_restore_flush"] == nil || entries["ses_restore_flush"].Title != "Restore flush" {
		t.Fatalf("restore-save did not flush catalog: %#v", entries)
	}
}
