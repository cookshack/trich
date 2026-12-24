package logic

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func assertNoSaveTemps(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), saveTempPrefix) {
			t.Fatalf("save temp left behind: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func writeSaveTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestSaveAtomicPreservesModeAndCleansTemp(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeSaveTestFile(t, filepath.Join(work, "a.txt"), "old\n", 0640)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","X"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save","op":"save","base_seq":2}`)
	if r["ok"] != true || r["seq"].(float64) != 3 || r["view"].(map[string]any)["echo"] != "Saved" {
		t.Fatalf("save failed: %v", r)
	}
	if bufferOf(r)["modified"] != false || bufferOf(r)["text"] != "Xold\n" {
		t.Fatalf("saved buffer mismatch: %v", bufferOf(r))
	}
	data, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil || string(data) != "Xold\n" {
		t.Fatalf("saved content=%q err=%v", string(data), err)
	}
	fi, err := os.Stat(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0640 {
		t.Fatalf("saved mode=%o want 640", fi.Mode().Perm())
	}
	assertNoSaveTemps(t, work)
	// Nested new target still creates missing parents and uses 0644.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-new","op":"save","path":"out/new.txt","base_seq":3}`)
	if r["ok"] != true {
		t.Fatalf("nested save failed: %v", r)
	}
	data, err = os.ReadFile(filepath.Join(work, "out", "new.txt"))
	if err != nil || string(data) != "Xold\n" {
		t.Fatalf("nested saved content=%q err=%v", string(data), err)
	}
	nfi, err := os.Stat(filepath.Join(work, "out", "new.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if nfi.Mode().Perm() != 0644 {
		t.Fatalf("new file mode=%o want 644", nfi.Mode().Perm())
	}
	assertNoSaveTemps(t, work)
}

func TestSaveWritesThroughInWorkspaceSymlinkAndRejectsSwap(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	writeSaveTestFile(t, filepath.Join(work, "inside.txt"), "INSIDE\n", 0600)
	writeSaveTestFile(t, filepath.Join(outside, "secret.txt"), "OUTSIDE-SECRET\n", 0600)
	writeSaveTestFile(t, filepath.Join(work, "swap.txt"), "OLD\n", 0640)
	if err := os.Symlink("inside.txt", filepath.Join(work, "inside-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "new.txt"), filepath.Join(work, "dangle-out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loop", filepath.Join(work, "loop")); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"inside-link","base_seq":0}`)
	if r["ok"] != true {
		t.Fatalf("open link failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","ED:"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("edit link failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save","op":"save","base_seq":2}`)
	if r["ok"] != true {
		t.Fatalf("save link failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "inside.txt")); string(data) != "ED:INSIDE\n" {
		t.Fatalf("inside target=%q", string(data))
	}
	li, err := os.Lstat(filepath.Join(work, "inside-link"))
	if err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("inside-link no longer symlink: fi=%v err=%v", li, err)
	}
	if link, _ := os.Readlink(filepath.Join(work, "inside-link")); link != "inside.txt" {
		t.Fatalf("inside-link target=%q", link)
	}
	if fi, _ := os.Stat(filepath.Join(work, "inside.txt")); fi.Mode().Perm() != 0600 {
		t.Fatalf("inside target mode=%o want 600", fi.Mode().Perm())
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "OUTSIDE-SECRET\n" {
		t.Fatal("outside secret changed")
	}
	assertNoSaveTemps(t, work)

	// Open regular swap.txt, edit, then swap the path to an escaping symlink.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open-swap","op":"open-file","path":"swap.txt","base_seq":3}`)
	if r["ok"] != true {
		t.Fatalf("open swap failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit-swap","op":"apply","event":["type","EDIT"],"base_seq":4}`)
	if r["ok"] != true {
		t.Fatalf("edit swap failed: %v", r)
	}
	if err := os.Remove(filepath.Join(work, "swap.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "swap.txt")); err != nil {
		t.Fatal(err)
	}
	seq := svc.seq
	for i, line := range []string{
		`{"v":1,"id":"save-swap","op":"save","base_seq":5}`,
		`{"v":1,"id":"key-swap","op":"apply","event":["key","C-x C-s"],"base_seq":5}`,
		`{"v":1,"id":"cmd-swap","op":"apply","event":["command","save"],"base_seq":5}`,
	} {
		r = saveAsCall(t, svc, ioc, line)
		if r["ok"] != false || r["seq"].(float64) != float64(seq) {
			t.Fatalf("save swap case %d = %v seq=%d", i, r, svc.seq)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "OUTSIDE-SECRET\n" {
		t.Fatal("escaping symlink swap modified outside target")
	}
	if b := curBuf(svc.core); b.Name != "swap.txt" || b.Modified != true ||
		!strings.Contains(b.Text, "EDIT") || b.Text == "" {
		t.Fatalf("failed swap save mutated buffer: name=%q mod=%v text=%q", b.Name, b.Modified, b.Text)
	}
	assertNoSaveTemps(t, work)

	// Direct helper follows normal OS symlink semantics: existing outside
	// targets update atomically, dangling links create their target, loops fail.
	if _, _, err := writeSaveFileAtomic(work, "escape", "NOPE"); err != nil {
		t.Fatalf("outside symlink err=%v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "NOPE" {
		t.Fatalf("outside symlink target=%q", string(data))
	}
	if _, _, err := writeSaveFileAtomic(work, "dangle-out", "NEWOUT"); err != nil {
		t.Fatalf("dangling outside symlink err=%v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "new.txt")); string(data) != "NEWOUT" {
		t.Fatalf("dangling outside target=%q", string(data))
	}
	if _, _, err := writeSaveFileAtomic(work, "loop", "NOPE"); !errors.Is(err, errSaveEscapes) && !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("loop symlink err=%v", err)
	}

	// Deterministic symlink swap between resolution and rename: recheck must
	// reject, leave outside untouched, clean the temp, and leave the link.
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET\n"), 0666); err != nil {
		t.Fatal(err)
	}
	writeSaveTestFile(t, filepath.Join(work, "race.txt"), "ORIGINAL\n", 0640)
	hook := func(step string) error {
		if step == "before-rename" {
			if err := os.Remove(filepath.Join(work, "race.txt")); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "race.txt"))
		}
		return nil
	}
	if _, _, err := writeSaveFileAtomicHook(work, "race.txt", "REPLACEMENT\n", hook); !errors.Is(err, errSaveSymlinkSwap) {
		t.Fatalf("symlink swap err=%v want symlink swap", err)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "OUTSIDE-SECRET\n" {
		t.Fatal("symlink swap helper modified outside target")
	}
	if li, err := os.Lstat(filepath.Join(work, "race.txt")); err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("race.txt after rejected swap = %v err=%v (want symlink untouched)", li, err)
	}
	assertNoSaveTemps(t, work)
}

func TestSaveFailureInjectionLeavesOriginalIntactAndCleansTemp(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"before-write", "after-write", "before-sync", "before-rename"} {
		t.Run(step, func(t *testing.T) {
			work := t.TempDir()
			writeSaveTestFile(t, filepath.Join(work, "a.txt"), "ORIGINAL\n", 0640)
			hook := func(s string) error {
				if s == step {
					return syscall.EIO
				}
				return nil
			}
			if _, _, err := writeSaveFileAtomicHook(work, "a.txt", "REPLACEMENT\n", hook); !errors.Is(err, syscall.EIO) {
				t.Fatalf("existing target err=%v want EIO", err)
			}
			if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "ORIGINAL\n" {
				t.Fatalf("existing target after %s = %q, want original", step, string(data))
			}
			if fi, _ := os.Stat(filepath.Join(work, "a.txt")); fi.Mode().Perm() != 0640 {
				t.Fatalf("mode after failed save = %o", fi.Mode().Perm())
			}
			if _, _, err := writeSaveFileAtomicHook(work, "new.txt", "NEW\n", hook); !errors.Is(err, syscall.EIO) {
				t.Fatalf("new target err=%v want EIO", err)
			}
			if _, err := os.Stat(filepath.Join(work, "new.txt")); !os.IsNotExist(err) {
				t.Fatalf("new target created despite %s: %v", step, err)
			}
			assertNoSaveTemps(t, work)
		})
	}
	if os.Geteuid() != 0 {
		t.Run("permission", func(t *testing.T) {
			work := t.TempDir()
			writeSaveTestFile(t, filepath.Join(work, "a.txt"), "ORIGINAL\n", 0644)
			if err := os.Chmod(filepath.Join(work, "a.txt"), 0444); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(filepath.Join(work, "a.txt"), 0644) })
			if _, _, err := writeSaveFileAtomic(work, "a.txt", "REPLACEMENT\n"); !errors.Is(err, syscall.EACCES) {
				t.Fatalf("read-only target err=%v want EACCES", err)
			}
			if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "ORIGINAL\n" {
				t.Fatalf("read-only target changed: %q", string(data))
			}
			assertNoSaveTemps(t, work)
			if err := os.Chmod(filepath.Join(work, "a.txt"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(work, 0555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(work, 0755) })
			if _, _, err := writeSaveFileAtomic(work, "a.txt", "REPLACEMENT\n"); !errors.Is(err, syscall.EACCES) {
				t.Fatalf("read-only dir err=%v want EACCES", err)
			}
			if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "ORIGINAL\n" {
				t.Fatalf("read-only dir changed target: %q", string(data))
			}
			assertNoSaveTemps(t, work)
			if err := os.Chmod(work, 0755); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSaveBinaryGuard(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeSaveTestFile(t, filepath.Join(work, "a.txt"), "text\n", 0644)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00binary")
	if err := os.WriteFile(filepath.Join(work, "image.png"), png, 0644); err != nil {
		t.Fatal(err)
	}
	big := append([]byte("HEAD\x00"), bytes.Repeat([]byte("A"), 70<<10)...)
	if err := os.WriteFile(filepath.Join(work, "big.bin"), big, 0644); err != nil {
		t.Fatal(err)
	}
	weird := []byte("A\xffB\x00C\n")
	if err := os.WriteFile(filepath.Join(work, "small.bin"), weird, 0644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt","base_seq":0}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","Z"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	seq := svc.seq
	for _, path := range []string{"image.png", "new.png", "big.bin"} {
		body, _ := json.Marshal(map[string]any{
			"v": 1, "id": "bin-" + path, "op": "save", "path": path, "base_seq": seq,
		})
		r = saveAsCall(t, svc, ioc, string(body))
		if r["ok"] != false || r["code"] != "binary_file" || r["seq"].(float64) != float64(seq) {
			t.Fatalf("save binary %q = %v seq=%d", path, r, svc.seq)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(work, "image.png")); !bytes.Equal(data, png) {
		t.Fatal("binary image.png modified")
	}
	if _, err := os.Stat(filepath.Join(work, "new.png")); !os.IsNotExist(err) {
		t.Fatalf("new.png created despite binary guard: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "big.bin")); !bytes.Equal(data, big) {
		t.Fatal("large binary big.bin modified")
	}
	if b := curBuf(svc.core); b.Name != "a.txt" || !b.Modified || b.Text != "Ztext\n" {
		t.Fatalf("rejected binary save mutated buffer: %v", b)
	}
	assertNoSaveTemps(t, work)
	// Text with NUL past the binary sample threshold is refused for a new target.
	if _, _, err := writeSaveFileAtomic(work, "nul.txt", "\x00"+strings.Repeat("A", 70<<10)); !errors.Is(err, errSaveBinary) {
		t.Fatalf("large NUL text err=%v want binary", err)
	}
	if _, err := os.Stat(filepath.Join(work, "nul.txt")); !os.IsNotExist(err) {
		t.Fatal("nul.txt created despite binary guard")
	}
	// Small legacy binary fixtures keep byte-exact edit/save behavior.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open-small","op":"open-file","path":"small.bin","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("open small.bin failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"small-save","op":"save","base_seq":`+jsonIntString(svc.seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("small.bin save failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "small.bin")); !bytes.Equal(data, weird) {
		t.Fatalf("small.bin changed: %q", string(data))
	}
	assertNoSaveTemps(t, work)
}

func TestSaveByteExactCRLFUTF8EmptyUnchanged(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeSaveTestFile(t, filepath.Join(work, "crlf.txt"), "one\r\ntwo\r\n", 0640)
	writeSaveTestFile(t, filepath.Join(work, "empty.txt"), "", 0600)
	if err := os.WriteFile(filepath.Join(work, "weird.bin"), []byte("A\xffB\x00C\n"), 0600); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open-crlf","op":"open-file","path":"crlf.txt","base_seq":0}`)
	if r["ok"] != true {
		t.Fatalf("open crlf failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"type-utf8","op":"apply","event":["type","café\r\n"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("type utf8 failed: %v", r)
	}
	b := curBuf(svc.core)
	beforeTextGen := b.textGen
	beforeUndo := len(b.Undo)
	beforeRedo := len(b.Redo)
	beforePoint := b.Point
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-crlf","op":"save","base_seq":2}`)
	if r["ok"] != true {
		t.Fatalf("save crlf failed: %v", r)
	}
	want := "café\r\none\r\ntwo\r\n"
	if data, _ := os.ReadFile(filepath.Join(work, "crlf.txt")); string(data) != want {
		t.Fatalf("crlf/utf8 saved=%q want %q", string(data), want)
	}
	if fi, _ := os.Stat(filepath.Join(work, "crlf.txt")); fi.Mode().Perm() != 0640 {
		t.Fatalf("crlf mode=%o want 640", fi.Mode().Perm())
	}
	b = curBuf(svc.core)
	if b.Modified || b.textGen != beforeTextGen || len(b.Undo) != beforeUndo ||
		len(b.Redo) != beforeRedo || b.Point != beforePoint {
		t.Fatalf("save altered buffer state: mod=%v gen=%d/%d undo=%d/%d redo=%d/%d point=%d/%d",
			b.Modified, b.textGen, beforeTextGen, len(b.Undo), beforeUndo,
			len(b.Redo), beforeRedo, b.Point, beforePoint)
	}
	// Undo still operates after save (save did not clear or add undo steps).
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"undo","op":"apply","event":["command","undo"],"base_seq":3}`)
	if r["ok"] != true || bufferOf(r)["text"] != "one\r\ntwo\r\n" {
		t.Fatalf("undo after save failed: %v", r)
	}
	// Empty existing file save preserves empty bytes and mode.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open-empty","op":"open-file","path":"empty.txt","base_seq":4}`)
	if r["ok"] != true {
		t.Fatalf("open empty failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-empty","op":"save","base_seq":5}`)
	if r["ok"] != true {
		t.Fatalf("save empty failed: %v", r)
	}
	if fi, err := os.Stat(filepath.Join(work, "empty.txt")); err != nil || fi.Size() != 0 || fi.Mode().Perm() != 0600 {
		t.Fatalf("empty save stat=%v err=%v", fi, err)
	}
	// Empty buffer saved to a new path creates a zero-byte file.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-empty2","op":"save","path":"empty2.txt","base_seq":6}`)
	if r["ok"] != true {
		t.Fatalf("save empty new failed: %v", r)
	}
	if fi, err := os.Stat(filepath.Join(work, "empty2.txt")); err != nil || fi.Size() != 0 || fi.Mode().Perm() != 0644 {
		t.Fatalf("empty new stat=%v err=%v", fi, err)
	}
	// Unchanged save of invalid UTF-8/NUL small binary is byte-exact, clears
	// modified, sets echo, and does not bump text generation.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open-weird","op":"open-file","path":"weird.bin","base_seq":7}`)
	if r["ok"] != true {
		t.Fatalf("open weird failed: %v", r)
	}
	b = curBuf(svc.core)
	gen := b.textGen
	undoLen := len(b.Undo)
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-weird","op":"save","base_seq":8}`)
	if r["ok"] != true || r["seq"].(float64) != float64(seq+1) || r["view"].(map[string]any)["echo"] != "Saved" {
		t.Fatalf("unchanged weird save = %v seq=%d", r, svc.seq)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "weird.bin")); !bytes.Equal(data, []byte("A\xffB\x00C\n")) {
		t.Fatalf("weird bytes=%q", string(data))
	}
	b = curBuf(svc.core)
	if b.Modified || b.textGen != gen || len(b.Undo) != undoLen {
		t.Fatalf("unchanged save changed state: mod=%v gen=%d/%d undo=%d/%d",
			b.Modified, b.textGen, gen, len(b.Undo), undoLen)
	}
	assertNoSaveTemps(t, work)
}

func TestSavePreservesPointUndoAndContentRevision(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeSaveTestFile(t, filepath.Join(work, "a.txt"), "abc\n", 0600)
	svc, ioc := newSaveAsService(t, work, "edit", true)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt","base_seq":0}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"pt","op":"apply","event":["command","set-point","2"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","X"],"base_seq":2}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	act := activeEditable(t, viewOf(r))
	win, _ := act["window"].(map[string]any)
	rev, _ := win["content_revision"].(float64)
	if rev < 1 || win["dirty_from_line"] == nil {
		t.Fatalf("expected content_revision/dirty_from_line after edit: %v", win)
	}
	b := curBuf(svc.core)
	gen := b.textGen
	undoLen := len(b.Undo)
	redoLen := len(b.Redo)
	point := b.Point
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save","op":"save","base_seq":3}`)
	if r["ok"] != true {
		t.Fatalf("save failed: %v", r)
	}
	act = activeEditable(t, viewOf(r))
	win, _ = act["window"].(map[string]any)
	if win["content_revision"] != rev {
		t.Fatalf("save changed content_revision: %v -> %v", rev, win["content_revision"])
	}
	if _, hasDirty := win["dirty_from_line"]; hasDirty {
		t.Fatalf("save did not clear dirty_from_line: %v", win)
	}
	b = curBuf(svc.core)
	if b.Modified || b.textGen != gen || len(b.Undo) != undoLen || len(b.Redo) != redoLen || b.Point != point {
		t.Fatalf("save state changed: mod=%v gen=%d/%d undo=%d/%d redo=%d/%d point=%d/%d",
			b.Modified, b.textGen, gen, len(b.Undo), undoLen, len(b.Redo), redoLen, b.Point, point)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "abXc\n" {
		t.Fatalf("saved content=%q", string(data))
	}
	assertNoSaveTemps(t, work)
}

func TestSaveRoleNonEditableAndErrorSanitization(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	writeSaveTestFile(t, filepath.Join(work, "a.txt"), "alpha\n", 0644)
	writeSaveTestFile(t, filepath.Join(work, "secret.png"), "SECRET-CONTENT", 0644)
	if err := os.Mkdir(filepath.Join(work, "adir"), 0755); err != nil {
		t.Fatal(err)
	}
	// Read-only role denied before any handler runs.
	roSvc, roIO := newSaveAsService(t, work, "read-only", false)
	r := saveAsCall(t, roSvc, roIO, `{"v":1,"id":"ro-save","op":"save","path":"new.txt","base_seq":0}`)
	if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
		t.Fatalf("read-only save = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "new.txt")); !os.IsNotExist(err) {
		t.Fatal("read-only save wrote a file")
	}
	// Dir and Code (external-stream) focus reject save ops/keys with
	// read_only_view and no mutation.
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt","base_seq":0}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","Z"],"base_seq":1}`)
	if r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":".","base_seq":2}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	seq := svc.seq
	for i, line := range []string{
		`{"v":1,"id":"dir-save","op":"save","path":"dir-out.txt","base_seq":3}`,
		`{"v":1,"id":"dir-key","op":"apply","event":["key","C-x C-s"],"base_seq":3}`,
	} {
		r = saveAsCall(t, svc, ioc, line)
		if r["ok"] != false || r["code"] != "read_only_view" || r["editable"] != false ||
			r["seq"].(float64) != float64(seq) || svc.seq != seq {
			t.Fatalf("Dir save case %d = %v seq=%d", i, r, svc.seq)
		}
	}
	ext := svc.vm.newView(viewKindExternal, "code", "Code: test")
	svc.vm.focus = ext.ID
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"code-save","op":"save","path":"code-out.txt","base_seq":3}`)
	if r["ok"] != false || r["code"] != "read_only_view" || r["editable"] != false || svc.seq != seq {
		t.Fatalf("Code save = %v", r)
	}
	for _, p := range []string{"dir-out.txt", "code-out.txt"} {
		if _, err := os.Stat(filepath.Join(work, p)); !os.IsNotExist(err) {
			t.Fatalf("non-editable save wrote %s", p)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "alpha\n" {
		t.Fatalf("non-editable save changed a.txt: %q", string(data))
	}
	// Error messages/rv output do not echo absolute workspace paths, temp names,
	// binary target contents, or capability tokens.
	svc2IO := &saveAsCaptureIO{}
	svc2 := newContextService(sliceNew(work), svc2IO, "ctx-save-audit", "edit", 8)
	token := "tok-save-audit-secret-1234567890"
	svc2.requireToken = true
	svc2.authToken = token
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit","token":"` + token + `"}`
	svc2.handleLine(hello)
	if r := svc2IO.last(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	svc2.handleLine(`{"v":1,"id":"open","op":"open-file","path":"a.txt","base_seq":0}`)
	svc2.handleLine(`{"v":1,"id":"edit","op":"apply","event":["type","Z"],"base_seq":1}`)
	for i, target := range []string{"secret.png", "adir", "bad\x00name", ""} {
		body, _ := json.Marshal(map[string]any{
			"v": 1, "id": "err-" + string(rune('a'+i)), "op": "save",
			"path": target, "base_seq": 2,
		})
		svc2.handleLine(string(body))
		r = svc2IO.last(t)
		if r["ok"] != false {
			t.Fatalf("sanitize probe %q unexpectedly ok: %v", target, r)
		}
		msg, _ := r["error"].(string)
		if strings.Contains(msg, work) || strings.Contains(msg, ".trich-save-") ||
			strings.Contains(msg, "SECRET-CONTENT") {
			t.Fatalf("save error leaked path/content/temp for %q: %q", target, msg)
		}
	}
	all := svc2IO.allText()
	for _, secret := range []string{token, work, "SECRET-CONTENT", ".trich-save-"} {
		if strings.Contains(all, secret) {
			t.Fatalf("service output leaked %q", secret)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(work, "secret.png")); string(data) != "SECRET-CONTENT" {
		t.Fatal("binary secret target modified")
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "alpha\n" {
		t.Fatal("failed saves changed a.txt")
	}
	assertNoSaveTemps(t, work)
}
