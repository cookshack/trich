package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCollisionFixture(t *testing.T, work string, files map[string]string) {
	t.Helper()
	for _, dir := range []string{"sub", "other"} {
		if err := os.MkdirAll(filepath.Join(work, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(rel)), []byte(body), 0666); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenFileDisplayNameCollisionKeepsUniqueBufferNames(t *testing.T) {
	work := t.TempDir()
	writeCollisionFixture(t, work, map[string]string{
		"sub/seed.txt":   "sub seed\n",
		"sub/md":         "sub md\n",
		"other/seed.txt": "other seed\n",
		"other/md":       "other md\n",
	})
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-name-collision", restorePath, nil)
	if r := restoreAuditReq(t, svc, ioc, map[string]any{
		"op": "open-file", "path": "sub/seed.txt", "base": "workspace",
	}); r["ok"] != true {
		t.Fatalf("open sub seed failed: %v", r)
	}

	// Open sub/md with its short display name "md".
	absSubMD := filepath.Join(work, "sub", "md")
	rec, code, msg := svc.openFileInternal(absSubMD, "md", 1, 1, "current", "", false)
	if rec == nil {
		t.Fatalf("open sub/md failed: %s %s", code, msg)
	}
	viewSubMD := rec.ID
	first := curBuf(svc.core)
	if first == nil || first.Name != "md" ||
		filepath.ToSlash(first.AbsPath) != filepath.ToSlash(absSubMD) {
		t.Fatalf("first md buffer mismatch: %+v", first)
	}

	// Open other/md with the same short display name "md": it must not
	// create a second buffer named md.
	absOtherMD := filepath.Join(work, "other", "md")
	rec, code, msg = svc.openFileInternal(absOtherMD, "md", 1, 1, "current", "", false)
	if rec == nil {
		t.Fatalf("open other/md failed: %s %s", code, msg)
	}
	second := curBuf(svc.core)
	if second == nil || second.ID == first.ID {
		t.Fatalf("second md open did not create a distinct buffer: %+v", second)
	}
	if second.Name == "md" {
		t.Fatalf("second buffer reused colliding display name %q", second.Name)
	}
	if rec.Title != second.Name {
		t.Fatalf("second md view title = %q, want %q", rec.Title, second.Name)
	}
	if filepath.ToSlash(second.AbsPath) != filepath.ToSlash(absOtherMD) {
		t.Fatalf("second md abs path = %q", second.AbsPath)
	}
	seen := map[string]bool{}
	for _, b := range svc.core.Buffers {
		if seen[b.Name] {
			t.Fatalf("duplicate buffer name after open: %q", b.Name)
		}
		seen[b.Name] = true
	}
	// The first view still renders the first buffer under its original name.
	if r := svc.vm.byID[viewSubMD]; r == nil || r.BufferID != first.ID || r.Title != "md" {
		t.Fatalf("first md view mismatch: %+v", r)
	}

	// A restore save/load round trip keeps the short display name together
	// with its true absolute path, so reopening other/md switches the restored
	// buffer instead of creating another duplicate.
	saveRestoreAudit(t, svc, ioc, restorePath)
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, rio := newRestoreAuditService(t, work, "command", "ctx-name-collision", restorePath, nil)
	if err := reloaded.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore load failed after unique names: %v", err)
	}
	bufCount := len(reloaded.core.Buffers)
	var restoredFirst *Buffer
	for _, b := range reloaded.core.Buffers {
		if b.Name == "md" {
			restoredFirst = b
			break
		}
	}
	if restoredFirst == nil ||
		filepath.ToSlash(restoredFirst.AbsPath) != filepath.ToSlash(absSubMD) {
		t.Fatalf("restored md lost its absolute path: %+v", restoredFirst)
	}
	if rec, code, msg := reloaded.openFileInternal(absOtherMD, "md", 1, 1, "current", "", false); rec == nil {
		t.Fatalf("reopen other/md failed: %s %s", code, msg)
	}
	if len(reloaded.core.Buffers) != bufCount {
		t.Fatalf("reopening restored other/md created a duplicate buffer: %d -> %d",
			bufCount, len(reloaded.core.Buffers))
	}
	if curBuf(reloaded.core) == nil ||
		filepath.ToSlash(curBuf(reloaded.core).AbsPath) != filepath.ToSlash(absOtherMD) {
		t.Fatalf("reopened buffer is not other/md: %+v", curBuf(reloaded.core))
	}
	_ = rio
}

func TestRestoreSaveRejectsDuplicateBufferNames(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-dup-save", restorePath, nil)
	if err := os.WriteFile(restorePath, []byte("sentinel\n"), 0600); err != nil {
		t.Fatal(err)
	}
	createBuffer(svc.core, "dup.txt", "first\n")
	createBuffer(svc.core, "dup.txt", "second\n")
	r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "restore-save"})
	if r["ok"] != false || r["code"] != "restore_write_failed" {
		t.Fatalf("restore-save accepted duplicate buffer names: %v", r)
	}
	if msg, _ := r["error"].(string); !strings.Contains(msg, "duplicate restore buffer") {
		t.Fatalf("duplicate restore buffer error = %q", msg)
	}
	if data, err := os.ReadFile(restorePath); err != nil || string(data) != "sentinel\n" {
		t.Fatalf("failed restore-save replaced existing file: %q err=%v", string(data), err)
	}
}

func TestRestoreRejectsInvalidBufferAbsPath(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "command", "ctx-bad-abs", "", nil)
	raw := `{"schema":"trich-restore","version":1,"context_id":"ctx-bad-abs","seq":0,` +
		`"size":{"cols":80,"rows":24},"buffers":[` +
		`{"name":"a.txt","path":"a\u0001b.txt","point":0,"modified":true,"text":"x"}],` +
		`"views":[],"layout":{"active_pane":"pane-0","root":{"kind":"pane","id":"pane-0"}}}`
	if err := svc.loadRestoreBytes([]byte(raw)); err == nil ||
		!strings.Contains(err.Error(), "invalid restore buffer path") {
		t.Fatalf("invalid buffer path accepted: err=%v", err)
	}
}
