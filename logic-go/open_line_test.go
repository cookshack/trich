package logic

import (
	"strings"
	"testing"
)

func TestOpenLineKeyCommandSemanticsUndoMarkDirty(t *testing.T) {
	t.Parallel()
	// Mid-line empty selection: insert one newline at point and leave point
	// before the break (CodeMirror splitLine / native open line semantics).
	core := newEditCore("alpha beta\n")
	editPoint(core, 5)
	res := editKey(core, "C-x o")
	if !res.OK || res.Command != "open line" {
		t.Fatalf("C-x o response=%+v", res)
	}
	b := curBuf(core)
	if b.Text != "alpha\n beta\n" || b.Point != 5 {
		t.Fatalf("C-x o mid-line text=%q point=%d", b.Text, b.Point)
	}
	if !b.Modified || len(b.Undo) != 1 {
		t.Fatalf("C-x o dirty/undo: modified=%v undo=%d", b.Modified, len(b.Undo))
	}
	if len(res.Effects) == 0 || res.Effects[0].Name != "replace" {
		t.Fatalf("C-x o effects=%+v", res.Effects)
	}
	seen := map[string]bool{}
	for _, d := range res.Diffs {
		seen[d.Key] = true
	}
	for _, key := range []string{"buffer.edit.txt.text", "buffer.edit.txt.modified"} {
		if !seen[key] {
			t.Fatalf("C-x o diff %s missing: %+v", key, res.Diffs)
		}
	}
	// One undo/redo step and dirty flag round-trip.
	mustEditOK(t, core, editCommand(core, "undo"), "undo open line")
	if curBuf(core).Text != "alpha beta\n" || curBuf(core).Point != 5 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 || len(curBuf(core).Redo) != 1 {
		t.Fatalf("undo open line state %+v", curBuf(core))
	}
	mustEditOK(t, core, editCommand(core, "redo"), "redo open line")
	if curBuf(core).Text != "alpha\n beta\n" || !curBuf(core).Modified {
		t.Fatalf("redo open line state %+v", curBuf(core))
	}

	// End of buffer and empty line.
	core = newEditCore("abc")
	editPoint(core, 3)
	res = editKey(core, "C-x o")
	if !res.OK || curBuf(core).Text != "abc\n" || curBuf(core).Point != 3 {
		t.Fatalf("C-x o end text=%q point=%d res=%+v", curBuf(core).Text, curBuf(core).Point, res)
	}
	core = newEditCore("a\n\nb\n")
	editPoint(core, 2)
	res = editKey(core, "C-x o")
	if !res.OK || curBuf(core).Text != "a\n\n\nb\n" || curBuf(core).Point != 2 {
		t.Fatalf("C-x o empty-line text=%q point=%d res=%+v", curBuf(core).Text, curBuf(core).Point, res)
	}
	// Empty buffer and point before first char.
	core = newEditCore("")
	res = editKey(core, "C-x o")
	if !res.OK || curBuf(core).Text != "\n" || curBuf(core).Point != 0 ||
		!curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("C-x o empty buffer state %+v", curBuf(core))
	}
	core = newEditCore("abc")
	editPoint(core, 0)
	editKey(core, "C-x o")
	if curBuf(core).Text != "\nabc" || curBuf(core).Point != 0 {
		t.Fatalf("C-x o start text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Active selection replacement (forward and backward): selection is
	// replaced by one newline and point/mark collapse to its start.
	core = newEditCore("hello world\n")
	mustEditOK(t, core, editCommand(core, "set-selection", "0", "5"), "forward selection")
	res = editKey(core, "C-x o")
	if !res.OK || curBuf(core).Text != "\n world\n" || curBuf(core).Point != 0 {
		t.Fatalf("selection open line text=%q point=%d res=%+v", curBuf(core).Text, curBuf(core).Point, res)
	}
	b = curBuf(core)
	if !b.HasMark || b.Mark != 0 || !b.MarkActive {
		t.Fatalf("selection open line mark state %+v", b)
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo selection open line")
	if curBuf(core).Text != "hello world\n" || curBuf(core).Mark != 0 || curBuf(core).Point != 5 {
		t.Fatalf("undo selection open line state %+v", curBuf(core))
	}
	core = newEditCore("hello world\n")
	mustEditOK(t, core, editCommand(core, "set-selection", "6", "2"), "backward selection")
	res = editKey(core, "C-x o")
	if !res.OK || curBuf(core).Text != "he\nworld\n" || curBuf(core).Point != 2 ||
		curBuf(core).Mark != 2 {
		t.Fatalf("backward selection open line text=%q point=%d mark=%d", curBuf(core).Text, curBuf(core).Point, curBuf(core).Mark)
	}

	// Non-active mark maps through insertion offsets.
	core = newEditCore("abcd")
	editPoint(core, 1)
	curBuf(core).HasMark = true
	curBuf(core).Mark = 4
	curBuf(core).MarkActive = false
	res = editKey(core, "C-x o")
	if !res.OK || curBuf(core).Text != "a\nbcd" || curBuf(core).Point != 1 ||
		curBuf(core).Mark != 5 {
		t.Fatalf("mark mapping open line state %+v", curBuf(core))
	}

	// Command aliases share the same semantics and normalized command name.
	for _, cmd := range []string{"open line", "open-line"} {
		core = newEditCore("if (x) {")
		editPoint(core, len("if (x) {"))
		res = editCommand(core, cmd)
		if !res.OK || res.Command != "open line" || curBuf(core).Text != "if (x) {\n" ||
			curBuf(core).Point != len("if (x) {") {
			t.Fatalf("%s mismatch res=%+v text=%q point=%d", cmd, res, curBuf(core).Text, curBuf(core).Point)
		}
	}

	// Existing C-x bindings stay intact (C-x t/C-x Tab/undo/redo).
	core = newEditCore("abcd\n")
	editPoint(core, 2)
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "acbd\n" {
		t.Fatalf("C-x t regression res=%+v text=%q", res, curBuf(core).Text)
	}
	core = newEditCore("x\n")
	editPoint(core, 0)
	res = editKey(core, "C-x Tab")
	if !res.OK || curBuf(core).Text != " x\n" {
		t.Fatalf("C-x Tab regression res=%+v text=%q", res, curBuf(core).Text)
	}

	// No-buffer and size-cap errors match other edit commands.
	empty := sliceNew("")
	res = editCommand(empty, "open line")
	if res.OK || !strings.Contains(res.Error, "open buffer") {
		t.Fatalf("open line no buffer response=%+v", res)
	}
	res = editKey(empty, "C-x o")
	if res.OK || !strings.Contains(res.Error, "open buffer") {
		t.Fatalf("C-x o no buffer response=%+v", res)
	}
	big := strings.Repeat("x", editMaxBytes+1)
	core = newEditCore(big)
	res = editCommand(core, "open line")
	if res.OK || curBuf(core).Text != big || curBuf(core).Modified ||
		len(curBuf(core).Undo) != 0 {
		t.Fatalf("oversize open line accepted/mutated: ok=%v err=%s", res.OK, res.Error)
	}
}
