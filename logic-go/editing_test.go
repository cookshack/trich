package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func editKey(core *SliceCore, seq string) SliceResult {
	ev := SliceEvent{Type: SLICE_EVENT_KEY, S1: seq, HasS1: true}
	var res SliceResult
	sliceApply(core, ev, &res)
	return res
}

func editCommand(core *SliceCore, cmd string, args ...string) SliceResult {
	ev := SliceEvent{Type: SLICE_EVENT_COMMAND, S1: cmd, HasS1: true, Args: args}
	var res SliceResult
	sliceApply(core, ev, &res)
	return res
}

func newEditCore(text string) *SliceCore {
	core := sliceNew("")
	createBuffer(core, "edit.txt", text)
	core.Current = 0
	return core
}

func TestRegionMarkCopyCutYankUndoRedo(t *testing.T) {
	t.Parallel()
	core := newEditCore("alpha\nbeta\n")
	res := editKey(core, "C-space")
	if !res.OK || !curBuf(core).HasMark || curBuf(core).Mark != 0 {
		t.Fatalf("C-space did not set mark: %+v", curBuf(core))
	}
	editCommand(core, "set-point", "5")
	res = editKey(core, "A-w")
	if !res.OK || res.ClipboardAction != "copy" || res.Clipboard != "alpha" {
		t.Fatalf("copy result mismatch: %+v", res)
	}
	if curBuf(core).Text != "alpha\nbeta\n" {
		t.Fatalf("copy mutated text: %q", curBuf(core).Text)
	}
	res = editKey(core, "C-w")
	if !res.OK || res.ClipboardAction != "cut" || res.Clipboard != "alpha" {
		t.Fatalf("cut result mismatch: %+v", res)
	}
	if b := curBuf(core); b.Text != "\nbeta\n" || b.Point != 0 || b.HasMark {
		t.Fatalf("cut state mismatch text=%q point=%d hasMark=%v", b.Text, b.Point, b.HasMark)
	}
	res = editKey(core, "C-y")
	if !res.OK || curBuf(core).Text != "alpha\nbeta\n" {
		t.Fatalf("yank failed: %q", curBuf(core).Text)
	}
	if b := curBuf(core); !b.HasMark || b.Mark != 0 || b.Point != 5 {
		t.Fatalf("yank mark/point mismatch %+v", b)
	}
	editKey(core, "C-/")
	if curBuf(core).Text != "\nbeta\n" {
		t.Fatalf("undo yank mismatch: %q", curBuf(core).Text)
	}
	editKey(core, "C-/")
	if curBuf(core).Text != "alpha\nbeta\n" {
		t.Fatalf("undo cut mismatch: %q", curBuf(core).Text)
	}
	editKey(core, "C-x C-r")
	if curBuf(core).Text != "\nbeta\n" {
		t.Fatalf("redo cut mismatch: %q", curBuf(core).Text)
	}
}

func TestMarkToggleUnsetExchangeAndCg(t *testing.T) {
	t.Parallel()
	core := newEditCore("one\ntwo\n")
	editKey(core, "C-space")
	if !curBuf(core).HasMark {
		t.Fatal("mark not set")
	}
	editKey(core, "C-space")
	if curBuf(core).HasMark {
		t.Fatal("C-space did not unset active mark")
	}
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "2")
	res := editCommand(core, "mark-exchange")
	if !res.OK || curBuf(core).Point != 0 || curBuf(core).Mark != 2 {
		t.Fatalf("mark exchange mismatch point=%d mark=%d", curBuf(core).Point, curBuf(core).Mark)
	}
	editKey(core, "C-g")
	if curBuf(core).HasMark {
		t.Fatal("C-g did not clear mark")
	}
}

func TestSetSelectionAtomicAndPointerSemantics(t *testing.T) {
	t.Parallel()
	core := newEditCore("alpha beta\nsecond line\n")
	res := editCommand(core, "set-selection", "6", "4")
	if !res.OK || res.Command != "set-selection" {
		t.Fatalf("set-selection failed: %+v", res)
	}
	b := curBuf(core)
	if !b.HasMark || !b.MarkActive || b.Mark != 6 || b.Point != 4 {
		t.Fatalf("direction selection state mismatch: %+v", b)
	}
	// Copy/cut operate on the exact anchor..point region in either direction.
	res = editCommand(core, "copy")
	if !res.OK || res.ClipboardAction != "copy" || res.Clipboard != "a " {
		t.Fatalf("copy after backwards selection mismatch: %+v", res)
	}
	if b.MarkActive {
		t.Fatal("copy did not clear active selection visibility")
	}
	// Shift-click extends from previous point when no mark is active.
	res = editCommand(core, "set-selection", "4", "9")
	if !res.OK || b.Mark != 4 || b.Point != 9 || !b.MarkActive {
		t.Fatalf("shift selection mismatch: %+v", b)
	}
	res = editCommand(core, "set-selection", "4", "9")
	if !res.OK || b.Mark != 4 || b.Point != 9 {
		t.Fatalf("repeat selection mismatch: %+v", b)
	}
	// Clamp stale pointer offsets to buffer length and keep mark/point atomic.
	res = editCommand(core, "set-selection", "999", "999")
	if !res.OK || b.Mark != len(b.Text) || b.Point != len(b.Text) || !b.MarkActive {
		t.Fatalf("clamped selection mismatch: %+v", b)
	}
	if res := editCommand(core, "set-selection", "3"); res.OK {
		t.Fatal("set-selection accepted missing point")
	}
	if res := editCommand(core, "set-selection", "-1", "2"); res.OK {
		t.Fatal("set-selection accepted negative anchor")
	}
	if res := editCommand(core, "set-selection", "2", "x"); res.OK {
		t.Fatal("set-selection accepted non-numeric point")
	}
	// Keyboard quit clears the selection.
	res = editKey(core, "C-g")
	if !res.OK || b.HasMark || b.MarkActive {
		t.Fatalf("C-g did not clear selection: %+v", b)
	}
}

func TestKillLineCoalesceAndYankRoll(t *testing.T) {
	t.Parallel()
	core := newEditCore("one\ntwo\nthree\n")
	editKey(core, "C-k")
	if curBuf(core).Text != "\ntwo\nthree\n" || core.killRingHead() != "one" {
		t.Fatalf("first kill mismatch text=%q ring=%q", curBuf(core).Text, core.killRingHead())
	}
	editKey(core, "C-k")
	if curBuf(core).Text != "two\nthree\n" || core.killRingHead() != "one\n" {
		t.Fatalf("coalesced kill mismatch text=%q ring=%q", curBuf(core).Text, core.killRingHead())
	}
	editKey(core, "C-y")
	if curBuf(core).Text != "one\ntwo\nthree\n" {
		t.Fatalf("yank killed lines mismatch: %q", curBuf(core).Text)
	}

	core = newEditCore("AB\n")
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "1")
	editCommand(core, "copy")
	editCommand(core, "set-point", "1")
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "2")
	editCommand(core, "copy")
	editCommand(core, "set-point", "0")
	editKey(core, "C-y")
	if curBuf(core).Text != "BAB\n" {
		t.Fatalf("yank B mismatch: %q", curBuf(core).Text)
	}
	res := editKey(core, "A-y")
	if !res.OK || curBuf(core).Text != "AAB\n" || curBuf(core).Point != 1 || curBuf(core).Mark != 0 {
		t.Fatalf("yank roll mismatch text=%q point=%d mark=%d", curBuf(core).Text, curBuf(core).Point, curBuf(core).Mark)
	}
}

func TestYankTextExternalAndSaveExact(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\nbeta\n"), 0666); err != nil {
		t.Fatal(err)
	}
	core := sliceNew(work)
	var res SliceResult
	openNode := sxList()
	sxAddAtom(openNode, "open")
	sxAddString(openNode, "a.txt")
	ev, msg := eventFromNode(openNode)
	if msg != "" || !sliceApply(core, ev, &res) {
		t.Fatalf("open failed: %s %+v", msg, res)
	}
	editKey(core, "C-space")
	editCommand(core, "set-point", "5")
	editKey(core, "C-w")
	editKey(core, "C-x C-s")
	got, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "\nbeta\n" {
		t.Fatalf("saved bytes mismatch: %q", string(got))
	}
	res = editCommand(core, "set-point", "0")
	if !res.OK {
		t.Fatal("set-point failed")
	}
	res = editCommand(core, "yank-text", "xyz")
	if !res.OK || curBuf(core).Text != "xyz\nbeta\n" || core.killRingHead() != "xyz" {
		t.Fatalf("yank-text mismatch text=%q ring=%q", curBuf(core).Text, core.killRingHead())
	}
}

func TestKillRingBoundsAndNoMarkSafety(t *testing.T) {
	t.Parallel()
	core := newEditCore(strings.Repeat("x", 300*1024) + "\n")
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "300001")
	res := editCommand(core, "copy")
	if res.OK {
		t.Fatal("oversize copy unexpectedly succeeded")
	}
	if curBuf(core).Text == "" {
		t.Fatal("oversize copy mutated text")
	}

	core = newEditCore(strings.Repeat("abcdefghij", 50))
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "10")
	for i := 0; i < 100; i++ {
		res = editCommand(core, "copy")
		if !res.OK {
			t.Fatalf("bounded copy %d failed: %s", i, res.Error)
		}
	}
	if len(core.KillRing) > sliceKillRingMaxEntries {
		t.Fatalf("kill ring entries = %d, cap %d", len(core.KillRing), sliceKillRingMaxEntries)
	}
	if core.KillRingBytes > sliceKillRingMaxBytes {
		t.Fatalf("kill ring bytes = %d, cap %d", core.KillRingBytes, sliceKillRingMaxBytes)
	}

	core = newEditCore("plain\n")
	res = editKey(core, "C-w")
	if !res.OK {
		t.Fatalf("cut without mark should echo-only: %s", res.Error)
	}
	if curBuf(core).Text != "plain\n" || curBuf(core).HasMark {
		t.Fatalf("cut without mark changed state: %q mark=%v", curBuf(core).Text, curBuf(core).HasMark)
	}
	res = editKey(core, "C-y")
	if !res.OK || curBuf(core).Text != "plain\n" {
		t.Fatalf("empty yank changed state: %q", curBuf(core).Text)
	}
}

type captureIO struct {
	mu   sync.Mutex
	line []byte
}

func (c *captureIO) writeResponse(line []byte) error {
	c.mu.Lock()
	c.line = append([]byte(nil), line...)
	c.mu.Unlock()
	return nil
}

func (c *captureIO) writeEvent(line []byte) error { return nil }

func TestServiceApplyReturnsBoundedClipboardPayload(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\nbeta\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ioc := &captureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-clip", "edit", 4)
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1}`)
	svc.handleLine(`{"v":1,"id":"o","op":"open","path":"a.txt","base_seq":0}`)
	svc.handleLine(`{"v":1,"id":"m","op":"apply","event":["key","C-space"],"base_seq":1}`)
	svc.handleLine(`{"v":1,"id":"p","op":"apply","event":["command","set-point",5],"base_seq":2}`)
	svc.handleLine(`{"v":1,"id":"c","op":"apply","event":["command","copy"],"base_seq":3}`)
	var obj map[string]any
	if err := json.Unmarshal(ioc.line, &obj); err != nil {
		t.Fatalf("response JSON invalid: %v", err)
	}
	clip, ok := obj["clipboard"].(map[string]any)
	if !ok {
		t.Fatalf("copy response missing clipboard payload: %s", string(ioc.line))
	}
	if clip["action"] != "copy" || clip["text"] != "alpha" || clip["bytes"] != float64(5) {
		t.Fatalf("clipboard payload mismatch: %+v", clip)
	}
	if obj["ok"] != true {
		t.Fatalf("copy response not ok: %s", string(ioc.line))
	}
}

func TestRegionActiveCopyClearsSelectionKeepsMark(t *testing.T) {
	t.Parallel()
	core := newEditCore("alpha\nbeta\n")
	editKey(core, "C-space")
	if b := curBuf(core); !b.HasMark || b.Mark != 0 || !b.MarkActive {
		t.Fatalf("mark not active at point 0: %+v", b)
	}
	editCommand(core, "set-point", "5")
	if b := curBuf(core); !b.MarkActive || b.Point != 5 {
		t.Fatalf("active selection lost after point move: %+v", b)
	}
	beforeUndo := len(curBuf(core).Undo)

	// Active-region A-w copies mark..point, clears visible selection
	// (MarkActive false) while keeping the persistent mark and not editing.
	res := editKey(core, "A-w")
	if !res.OK || res.Command != "copy" || res.ClipboardAction != "copy" ||
		res.Clipboard != "alpha" || core.killRingHead() != "alpha" {
		t.Fatalf("active copy result mismatch: %+v ring=%q", res, core.killRingHead())
	}
	if b := curBuf(core); b.Text != "alpha\nbeta\n" || b.Point != 5 ||
		b.HasMark != true || b.Mark != 0 || b.MarkActive ||
		b.Modified || len(b.Undo) != beforeUndo {
		t.Fatalf("active copy state mismatch: %+v", b)
	}
	view := buildView(core, 0)
	if view.Buffer == nil || view.Buffer.Mark == nil || *view.Buffer.Mark != 0 ||
		view.Buffer.MarkActive {
		t.Fatalf("view mark_active mismatch: %+v", view.Buffer)
	}

	// Inactive mark still copies point..last mark without reactivating it.
	res = editKey(core, "A-w")
	if !res.OK || res.Clipboard != "alpha" {
		t.Fatalf("inactive copy result mismatch: %+v", res)
	}
	if b := curBuf(core); b.Text != "alpha\nbeta\n" || b.Point != 5 ||
		!b.HasMark || b.Mark != 0 || b.MarkActive {
		t.Fatalf("inactive copy state mismatch: %+v", b)
	}

	// Inactive mark exchange still swaps point/mark and stays inactive.
	editCommand(core, "mark-exchange")
	if b := curBuf(core); b.Point != 0 || b.Mark != 5 || !b.HasMark || b.MarkActive {
		t.Fatalf("inactive mark exchange mismatch: %+v", b)
	}
	res = editKey(core, "A-w")
	if !res.OK || res.Clipboard != "alpha" {
		t.Fatalf("post-exchange copy result mismatch: %+v", res)
	}

	// C-w cuts the persistent mark region and clears mark/selection.
	editCommand(core, "mark-exchange")
	res = editKey(core, "C-w")
	if !res.OK || res.Command != "cut" || res.ClipboardAction != "cut" ||
		res.Clipboard != "alpha" {
		t.Fatalf("cut result mismatch: %+v", res)
	}
	if b := curBuf(core); b.Text != "\nbeta\n" || b.Point != 0 ||
		b.HasMark || b.MarkActive || !b.Modified {
		t.Fatalf("cut state mismatch: %+v", b)
	}

	// C-y inserts at point and leaves an inactive persistent mark; A-y rolls
	// the kill ring over the just-yanked region as before.
	res = editKey(core, "C-y")
	if !res.OK || curBuf(core).Text != "alpha\nbeta\n" {
		t.Fatalf("yank failed: %+v text=%q", res, curBuf(core).Text)
	}
	if b := curBuf(core); !b.HasMark || b.Mark != 0 || b.Point != 5 || b.MarkActive {
		t.Fatalf("yank mark/point mismatch: %+v", b)
	}
	res = editKey(core, "A-y")
	if !res.OK || res.Command != "yank-roll" {
		t.Fatalf("yank-roll result mismatch: %+v", res)
	}
}

func TestRegionCopyNoMarkEchoNoMutation(t *testing.T) {
	t.Parallel()
	core := newEditCore("plain\n")
	editCommand(core, "set-point", "2")
	beforeUndo := len(curBuf(core).Undo)
	res := editKey(core, "A-w")
	if !res.OK || res.Command != "copy" || res.ClipboardAction != "copy" ||
		res.Clipboard != "" || core.Echo != "Set a mark first" {
		t.Fatalf("no-mark copy result mismatch: %+v echo=%q", res, core.Echo)
	}
	if b := curBuf(core); b.Text != "plain\n" || b.Point != 2 ||
		b.HasMark || b.MarkActive || b.Modified ||
		len(b.Undo) != beforeUndo {
		t.Fatalf("no-mark copy mutated state: %+v", b)
	}
	if core.killRingHead() != "" {
		t.Fatalf("no-mark copy changed kill ring: %q", core.killRingHead())
	}
}
