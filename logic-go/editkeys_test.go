package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func editPoint(core *SliceCore, pos int) SliceResult {
	return editCommand(core, "set-point", itoa10(pos))
}

func itoa10(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestDeleteNextPreviousWordKeysKillRingUndoRedo(t *testing.T) {
	t.Parallel()
	core := newEditCore("one two three\n")
	res := editKey(core, "A-d")
	if !res.OK || res.Command != "delete next word" || res.ClipboardAction != "delete-word" ||
		res.Clipboard != "one" || curBuf(core).Text != " two three\n" ||
		curBuf(core).Point != 0 || !curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("A-d state mismatch res=%+v buf=%+v ring=%q", res, curBuf(core), core.killRingHead())
	}
	if core.killRingHead() != "one" {
		t.Fatalf("A-d kill ring=%q", core.killRingHead())
	}
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "one two three\n" || b.Point != 0 || b.Modified {
		t.Fatalf("undo A-d mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}
	editCommand(core, "redo")
	if b := curBuf(core); b.Text != " two three\n" || b.Point != 0 || !b.Modified {
		t.Fatalf("redo A-d mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}

	// A-Delete alias, A-d alias, punctuation/space skip and mid-word suffix.
	core = newEditCore("foo---bar baz\n")
	editPoint(core, 3)
	res = editKey(core, "A-Delete")
	if !res.OK || curBuf(core).Text != "foo baz\n" || core.killRingHead() != "---bar" {
		t.Fatalf("A-Delete punctuation mismatch text=%q ring=%q", curBuf(core).Text, core.killRingHead())
	}
	core = newEditCore("hello world")
	editPoint(core, 2)
	res = editKey(core, "A-d")
	if !res.OK || curBuf(core).Text != "he world" || curBuf(core).Point != 2 ||
		core.killRingHead() != "llo" {
		t.Fatalf("A-d mid-word mismatch text=%q point=%d ring=%q",
			curBuf(core).Text, curBuf(core).Point, core.killRingHead())
	}

	// Line transition: deleting from end of a word before a newline eats the
	// newline and next word (Electron token-regex search skips separators).
	core = newEditCore("abc\ndef\n")
	editPoint(core, 3)
	res = editKey(core, "A-d")
	if !res.OK || curBuf(core).Text != "abc\n" || core.killRingHead() != "\ndef" {
		t.Fatalf("A-d line transition text=%q ring=%q", curBuf(core).Text, core.killRingHead())
	}

	// No-op at end of buffer: no undo/modified/kill-ring/clipboard.
	core = newEditCore("one\n")
	editPoint(core, 3)
	res = editKey(core, "A-d")
	if !res.OK || curBuf(core).Text != "one\n" || curBuf(core).Point != 3 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 ||
		res.ClipboardAction != "" || core.killRingHead() != "" {
		t.Fatalf("A-d EOF mutated: res=%+v buf=%+v", res, curBuf(core))
	}

	// A-Backspace/A-Backspace: previous word plus intervening separators.
	core = newEditCore("one two three")
	editPoint(core, 7)
	res = editKey(core, "A-Backspace")
	if !res.OK || res.Command != "delete previous word" ||
		res.ClipboardAction != "delete-word" || res.Clipboard != "two" ||
		curBuf(core).Text != "one  three" || curBuf(core).Point != 4 ||
		core.killRingHead() != "two" {
		t.Fatalf("A-Backspace mismatch res=%+v text=%q point=%d",
			res, curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("  one two")
	editPoint(core, len("  one two"))
	res = editKey(core, "A-Backspace")
	if !res.OK || curBuf(core).Text != "  one " || curBuf(core).Point != 6 ||
		core.killRingHead() != "two" {
		t.Fatalf("A-Backspace separator mismatch text=%q point=%d ring=%q",
			curBuf(core).Text, curBuf(core).Point, core.killRingHead())
	}
	core = newEditCore("one two")
	editPoint(core, 4)
	res = editKey(core, "A-BS")
	if !res.OK || curBuf(core).Text != "two" || curBuf(core).Point != 0 ||
		core.killRingHead() != "one " {
		t.Fatalf("A-BS word+space mismatch text=%q point=%d ring=%q",
			curBuf(core).Text, curBuf(core).Point, core.killRingHead())
	}
	core = newEditCore("one\n")
	editPoint(core, 0)
	res = editKey(core, "A-Backspace")
	if !res.OK || curBuf(core).Text != "one\n" || curBuf(core).Point != 0 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 ||
		res.ClipboardAction != "" || core.killRingHead() != "" {
		t.Fatalf("A-Backspace BOF mutated: res=%+v buf=%+v", res, curBuf(core))
	}
	core = newEditCore("   ")
	editPoint(core, 3)
	res = editKey(core, "A-Backspace")
	if !res.OK || curBuf(core).Text != "   " || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("A-Backspace whitespace mutated: %q %+v", curBuf(core).Text, res)
	}

	// Unicode word tokens and UTF-8 byte offsets (never split a rune).
	core = newEditCore("αβ γδ")
	editPoint(core, 5)
	res = editKey(core, "A-d")
	if !res.OK || curBuf(core).Text != "αβ " || curBuf(core).Point != 5 ||
		core.killRingHead() != "γδ" {
		t.Fatalf("Unicode A-d mismatch text=%q point=%d ring=%q",
			curBuf(core).Text, curBuf(core).Point, core.killRingHead())
	}
	core = newEditCore("αβ_γ δ")
	editPoint(core, 8)
	res = editKey(core, "A-Backspace")
	if !res.OK || curBuf(core).Text != "δ" || curBuf(core).Point != 0 ||
		core.killRingHead() != "αβ_γ " {
		t.Fatalf("Unicode A-Backspace mismatch text=%q point=%d ring=%q",
			curBuf(core).Text, curBuf(core).Point, core.killRingHead())
	}
	core = newEditCore("a😀b c")
	editPoint(core, 1)
	res = editKey(core, "A-d")
	if !res.OK || curBuf(core).Text != "a c" || core.killRingHead() != "😀b" {
		t.Fatalf("emoji A-d split UTF-8: text=%q ring=%q", curBuf(core).Text, core.killRingHead())
	}
	core = newEditCore("a😀b c")
	editPoint(core, 7)
	res = editKey(core, "A-Backspace")
	if !res.OK || curBuf(core).Text != "a😀c" || curBuf(core).Point != 5 ||
		!utf8.ValidString(curBuf(core).Text) || core.killRingHead() != "b " {
		t.Fatalf("emoji A-Backspace mismatch text=%q point=%d ring=%q",
			curBuf(core).Text, curBuf(core).Point, core.killRingHead())
	}

	// Active mark maps through deletion; undo restores both text and mark.
	core = newEditCore("one two three")
	editPoint(core, 12)
	editCommand(core, "set-mark")
	editPoint(core, 8)
	res = editKey(core, "A-d")
	if !res.OK || curBuf(core).Text != "one two " || curBuf(core).Mark != 8 ||
		curBuf(core).Point != 8 || !curBuf(core).HasMark {
		t.Fatalf("mark mapping A-d mismatch text=%q mark=%d point=%d",
			curBuf(core).Text, curBuf(core).Mark, curBuf(core).Point)
	}
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "one two three" || b.Mark != 12 ||
		b.Point != 8 || !b.HasMark {
		t.Fatalf("undo mark mismatch text=%q mark=%d point=%d has=%v",
			b.Text, b.Mark, b.Point, b.HasMark)
	}

	// Kill ring oversized word fails closed with no mutation or undo.
	core = newEditCore(strings.Repeat("x", sliceKillRingMaxEntryBytes+1))
	res = editKey(core, "A-d")
	if res.OK || !strings.Contains(res.Error, "too large") ||
		len(curBuf(core).Text) != sliceKillRingMaxEntryBytes+1 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("oversized word delete not rejected cleanly: res=%+v", res)
	}
}

func TestCaseWordKeysGroupsUnicodeUndoRedo(t *testing.T) {
	t.Parallel()
	core := newEditCore("hello world")
	res := editKey(core, "A-c")
	if !res.OK || res.Command != "capitalize word" || curBuf(core).Text != "Hello world" ||
		curBuf(core).Point != 5 || !curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("A-c start mismatch res=%+v buf=%+v", res, curBuf(core))
	}
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "hello world" || b.Point != 0 || b.Modified {
		t.Fatalf("undo A-c mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}
	editCommand(core, "redo")
	if b := curBuf(core); b.Text != "Hello world" || b.Point != 5 || !b.Modified {
		t.Fatalf("redo A-c mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}

	// Electron capitalizeWord from inside a word cases only the suffix group.
	core = newEditCore("hello world")
	editPoint(core, 7)
	res = editKey(core, "A-c")
	if !res.OK || curBuf(core).Text != "hello wOrld" || curBuf(core).Point != 11 {
		t.Fatalf("A-c mid-word mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Leading whitespace group: case the next word, keeping the separator.
	core = newEditCore("hello world")
	editPoint(core, 5)
	res = editKey(core, "A-c")
	if !res.OK || curBuf(core).Text != "hello World" || curBuf(core).Point != 11 {
		t.Fatalf("A-c leading space mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// '$' is token punctuation in Trich's word regex but CodeMirror groups it
	// as Other, so casing from the start stops before it.
	core = newEditCore("foo$bar")
	res = editKey(core, "A-u")
	if !res.OK || curBuf(core).Text != "FOO$bar" || curBuf(core).Point != 3 {
		t.Fatalf("A-u dollar group mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("foo$bar")
	editPoint(core, 3)
	res = editKey(core, "A-u")
	if !res.OK || curBuf(core).Text != "foo$bar" || curBuf(core).Point != 4 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("A-u dollar Other no-op mismatch text=%q point=%d mod=%v undo=%d",
			curBuf(core).Text, curBuf(core).Point, curBuf(core).Modified, len(curBuf(core).Undo))
	}
	res = editKey(core, "A-u")
	if !res.OK || curBuf(core).Text != "foo$BAR" || curBuf(core).Point != 7 {
		t.Fatalf("A-u dollar second group mismatch text=%q point=%d",
			curBuf(core).Text, curBuf(core).Point)
	}

	// Punctuation group is Other: capitalize is unchanged but point advances;
	// uppercase/lowercase only change the selected group.
	core = newEditCore("a---b")
	editPoint(core, 1)
	res = editKey(core, "A-c")
	if !res.OK || curBuf(core).Text != "a---b" || curBuf(core).Point != 4 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("A-c punctuation no-op mismatch text=%q point=%d mod=%v undo=%d",
			curBuf(core).Text, curBuf(core).Point, curBuf(core).Modified, len(curBuf(core).Undo))
	}
	res = editKey(core, "A-u")
	if !res.OK || curBuf(core).Text != "a---B" || curBuf(core).Point != 5 {
		t.Fatalf("A-u after punctuation mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	core = newEditCore("HeLLo WORLD")
	res = editKey(core, "A-l")
	if !res.OK || res.Command != "lowercase word" || curBuf(core).Text != "hello WORLD" ||
		curBuf(core).Point != 5 {
		t.Fatalf("A-l mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("Hello world")
	res = editKey(core, "A-u")
	if !res.OK || res.Command != "uppercase word" || curBuf(core).Text != "HELLO world" ||
		curBuf(core).Point != 5 {
		t.Fatalf("A-u mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("hello world")
	res = editKey(core, "A-u")
	if !res.OK || curBuf(core).Text != "HELLO world" {
		t.Fatalf("A-u alias mismatch text=%q", curBuf(core).Text)
	}
	core = newEditCore("HELLO world")
	res = editKey(core, "A-l")
	if !res.OK || curBuf(core).Text != "hello world" {
		t.Fatalf("A-l alias mismatch text=%q", curBuf(core).Text)
	}

	// No-op case change still moves point to the group end without undo/dirty.
	core = newEditCore("hello")
	res = editKey(core, "A-l")
	if !res.OK || curBuf(core).Text != "hello" || curBuf(core).Point != 5 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("A-l no-op mismatch text=%q point=%d mod=%v undo=%d",
			curBuf(core).Text, curBuf(core).Point, curBuf(core).Modified, len(curBuf(core).Undo))
	}

	// Unicode case mapping and byte offsets.
	core = newEditCore("αΒΓ δ")
	res = editKey(core, "A-c")
	if !res.OK || curBuf(core).Text != "Αβγ δ" || curBuf(core).Point != 6 {
		t.Fatalf("Unicode A-c mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("über café")
	res = editKey(core, "A-u")
	if !res.OK || curBuf(core).Text != "ÜBER café" || curBuf(core).Point != 5 {
		t.Fatalf("Unicode A-u mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("über café")
	res = editKey(core, "A-c")
	if !res.OK || curBuf(core).Text != "Über café" || curBuf(core).Point != 5 {
		t.Fatalf("Unicode A-c first mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Leading whitespace then next line group (CodeMirror group skips spaces).
	core = newEditCore("a\n  bcd")
	editPoint(core, 1)
	res = editKey(core, "A-c")
	if !res.OK || curBuf(core).Text != "a\n  Bcd" || curBuf(core).Point != 7 {
		t.Fatalf("A-c newline/space group mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Active mark maps through a length-changing replacement when present.
	core = newEditCore("İx yz")
	// Lowercase U+0130 maps to a one-byte i on Go's simple case path.
	editPoint(core, 0)
	res = editKey(core, "A-l")
	if !res.OK || curBuf(core).Text != "ix yz" || curBuf(core).Point != 2 {
		t.Fatalf("length-changing A-l mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("İx yz")
	editCommand(core, "set-point", "3") // byte end of the "İx" group
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "0")
	res = editKey(core, "A-l")
	if !res.OK || curBuf(core).Text != "ix yz" || curBuf(core).Mark != 2 || curBuf(core).Point != 2 {
		t.Fatalf("mark map length-changing case mismatch text=%q mark=%d point=%d",
			curBuf(core).Text, curBuf(core).Mark, curBuf(core).Point)
	}
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "İx yz" || b.Mark != 3 || !b.HasMark {
		t.Fatalf("undo length-changing case mark=%d text=%q", b.Mark, b.Text)
	}
}

func TestTransposeWordsPunctuationLinesUnicodeUndoRedo(t *testing.T) {
	t.Parallel()
	core := newEditCore("foo bar baz")
	editPoint(core, 4)
	res := editKey(core, "A-t")
	if !res.OK || res.Command != "transpose words" ||
		curBuf(core).Text != "bar foo baz" || curBuf(core).Point != 7 ||
		!curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("A-t between words mismatch res=%+v text=%q point=%d",
			res, curBuf(core).Text, curBuf(core).Point)
	}
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "foo bar baz" || b.Point != 4 || b.Modified {
		t.Fatalf("undo A-t mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}
	editCommand(core, "redo")
	if b := curBuf(core); b.Text != "bar foo baz" || b.Point != 7 || !b.Modified {
		t.Fatalf("redo A-t mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}

	core = newEditCore("foo bar")
	editPoint(core, 3)
	res = editKey(core, "A-t")
	if !res.OK || curBuf(core).Text != "bar foo" || curBuf(core).Point != 7 {
		t.Fatalf("A-t space boundary mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Mid-word swaps the prefix/suffix split at point (Electron token search
	// truncates the backward match at point and starts the forward at point).
	core = newEditCore("hello")
	editPoint(core, 2)
	res = editKey(core, "A-t")
	if !res.OK || curBuf(core).Text != "llohe" || curBuf(core).Point != 5 {
		t.Fatalf("A-t mid-word mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	core = newEditCore("one,two")
	editPoint(core, 4)
	res = editKey(core, "A-t")
	if !res.OK || curBuf(core).Text != "two,one" || curBuf(core).Point != 7 {
		t.Fatalf("A-t punctuation mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	core = newEditCore("foo\nbar")
	editPoint(core, 4)
	res = editKey(core, "A-t")
	if !res.OK || curBuf(core).Text != "bar\nfoo" || curBuf(core).Point != 7 {
		t.Fatalf("A-t line transition mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Equal words swap to the same text; point still advances via wordForward.
	core = newEditCore("foo foo")
	editPoint(core, 4)
	res = editKey(core, "A-t")
	if !res.OK || curBuf(core).Text != "foo foo" || curBuf(core).Point != 7 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("A-t equal words mismatch text=%q point=%d mod=%v undo=%d",
			curBuf(core).Text, curBuf(core).Point, curBuf(core).Modified, len(curBuf(core).Undo))
	}

	// Missing forward/backward word is a no-op.
	for _, pos := range []int{0, 3} {
		core = newEditCore("foo")
		editPoint(core, pos)
		res = editKey(core, "A-t")
		if !res.OK || curBuf(core).Text != "foo" || curBuf(core).Point != pos ||
			curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
			t.Fatalf("A-t single word pos=%d mutated: text=%q point=%d res=%+v",
				pos, curBuf(core).Text, curBuf(core).Point, res)
		}
	}

	// Unicode/UTF-8 byte offsets.
	core = newEditCore("αβ γδ")
	editPoint(core, 5)
	res = editKey(core, "A-t")
	if !res.OK || curBuf(core).Text != "γδ αβ" || curBuf(core).Point != 9 ||
		core.killRingHead() != "" {
		t.Fatalf("Unicode A-t mismatch text=%q point=%d ring=%q",
			curBuf(core).Text, curBuf(core).Point, core.killRingHead())
	}

	// Mark maps through the two-word replacement (middle separator offset and
	// whole-span end stay consistent).
	core = newEditCore("long x q")
	editCommand(core, "set-point", "6") // after "x" before the space
	editCommand(core, "set-mark")
	editPoint(core, 5) // at "x"
	res = editKey(core, "A-t")
	if !res.OK || curBuf(core).Text != "x long q" || curBuf(core).Point != 6 {
		t.Fatalf("A-t mark setup mismatch text=%q point=%d mark=%d",
			curBuf(core).Text, curBuf(core).Point, curBuf(core).Mark)
	}
	if !curBuf(core).HasMark || curBuf(core).Mark != 6 {
		t.Fatalf("A-t mark mapping mismatch mark=%d has=%v", curBuf(core).Mark, curBuf(core).HasMark)
	}
}

func TestTransposeCharsLineEdgesUnicodeMarkUndoRedo(t *testing.T) {
	t.Parallel()
	core := newEditCore("ab")
	editPoint(core, 1)
	res := editKey(core, "C-x t")
	if !res.OK || res.Command != "transpose chars" || curBuf(core).Text != "ba" ||
		curBuf(core).Point != 2 || !curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("C-x t mismatch res=%+v text=%q point=%d",
			res, curBuf(core).Text, curBuf(core).Point)
	}
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "ab" || b.Point != 1 || b.Modified {
		t.Fatalf("undo C-x t mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}
	editCommand(core, "redo")
	if b := curBuf(core); b.Text != "ba" || b.Point != 2 || !b.Modified {
		t.Fatalf("redo C-x t mismatch text=%q point=%d mod=%v", b.Text, b.Point, b.Modified)
	}

	// Boundary no-ops at BOF/EOF and identical adjacent chars.
	for _, pos := range []int{0, 2} {
		core = newEditCore("ab")
		editPoint(core, pos)
		res = editKey(core, "C-x t")
		if !res.OK || curBuf(core).Text != "ab" || curBuf(core).Point != pos ||
			curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
			t.Fatalf("C-x t boundary pos=%d mutated: res=%+v buf=%+v", pos, res, curBuf(core))
		}
	}
	core = newEditCore("aa")
	editPoint(core, 1)
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "aa" || curBuf(core).Point != 1 ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("C-x t identical chars mutated: res=%+v buf=%+v", res, curBuf(core))
	}

	// Line end and line start swap with the newline like CodeMirror.
	core = newEditCore("ab\ncd")
	editPoint(core, 2)
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "a\nbcd" || curBuf(core).Point != 3 {
		t.Fatalf("C-x t line end mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("ab\ncd")
	editPoint(core, 3)
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "abc\nd" || curBuf(core).Point != 4 {
		t.Fatalf("C-x t line start mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// UTF-8 rune boundaries (multi-byte letters and emoji).
	core = newEditCore("αβ")
	editPoint(core, 2)
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "βα" || curBuf(core).Point != 4 ||
		!utf8.ValidString(curBuf(core).Text) {
		t.Fatalf("C-x t unicode mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("a😀b")
	editPoint(core, 1)
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "😀ab" || curBuf(core).Point != 5 ||
		!utf8.ValidString(curBuf(core).Text) {
		t.Fatalf("C-x t emoji mismatch text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Non-empty mark region is left alone; an empty mark at point tracks the
	// cursor to the new end.
	core = newEditCore("ab")
	editCommand(core, "set-mark")
	editPoint(core, 1)
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "ab" || curBuf(core).Point != 1 ||
		curBuf(core).Mark != 0 || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("C-x t active region mutated: res=%+v buf=%+v", res, curBuf(core))
	}
	core = newEditCore("ab")
	editPoint(core, 1)
	editCommand(core, "set-mark")
	res = editKey(core, "C-x t")
	if !res.OK || curBuf(core).Text != "ba" || curBuf(core).Point != 2 ||
		curBuf(core).Mark != 2 || !curBuf(core).HasMark {
		t.Fatalf("C-x t empty mark mismatch text=%q point=%d mark=%d",
			curBuf(core).Text, curBuf(core).Point, curBuf(core).Mark)
	}
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "ab" || b.Point != 1 || b.Mark != 1 || !b.HasMark {
		t.Fatalf("undo C-x t mark mismatch text=%q point=%d mark=%d", b.Text, b.Point, b.Mark)
	}
}

func TestCountRegionEchoSemanticsNoMutation(t *testing.T) {
	t.Parallel()
	core := newEditCore("one two\nTHREE\n")
	editPoint(core, 2)
	beforeText := curBuf(core).Text
	beforeUndo := len(curBuf(core).Undo)
	res := editKey(core, "A-=")
	want := "Region has 0 lines, 0 words, 0 characters"
	if !res.OK || res.Command != "count region" || core.Echo != want ||
		curBuf(core).Text != beforeText || curBuf(core).Point != 2 ||
		curBuf(core).HasMark || curBuf(core).Modified || len(curBuf(core).Undo) != beforeUndo {
		t.Fatalf("no-mark count mismatch res=%+v echo=%q buf=%+v", res, core.Echo, curBuf(core))
	}
	hasEchoDiff := false
	for _, d := range res.Diffs {
		if d.Key == "echo" && d.New.Kind == ValueString && d.New.S == want {
			hasEchoDiff = true
		}
		if strings.HasPrefix(d.Key, "buffer.") {
			t.Fatalf("count region produced buffer diff: %+v", d)
		}
	}
	if !hasEchoDiff {
		t.Fatalf("count region missing echo diff: %+v", res.Diffs)
	}

	// Mark region spanning a newline (ending at next line start) counts 2 lines.
	editCommand(core, "set-mark") // mark 2 point 2
	editPoint(core, 2)
	editCommand(core, "set-point", "2")
	// Move both mark and point: set mark at 0, point at 8.
	editCommand(core, "unset-mark")
	editCommand(core, "set-point", "0")
	editCommand(core, "set-mark")
	editPoint(core, 8)
	res = editKey(core, "A-=")
	want = "Region has 2 lines, 2 words, 8 characters"
	if !res.OK || core.Echo != want || curBuf(core).Point != 8 || curBuf(core).Mark != 0 ||
		curBuf(core).Text != beforeText || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("region count mismatch echo=%q want=%q buf=%+v", core.Echo, want, curBuf(core))
	}
	// Reversed region has identical counts.
	editCommand(core, "mark-exchange")
	res = editKey(core, "A-=")
	if !res.OK || core.Echo != want || curBuf(core).Mark != 8 || curBuf(core).Point != 0 {
		t.Fatalf("reversed region count mismatch echo=%q mark=%d point=%d",
			core.Echo, curBuf(core).Mark, curBuf(core).Point)
	}

	// Full selection including the trailing newline counts the final empty line.
	editCommand(core, "unset-mark")
	editCommand(core, "set-point", "0")
	editCommand(core, "set-mark")
	editCommand(core, "buffer end")
	res = editKey(core, "A-=")
	want = "Region has 3 lines, 3 words, 14 characters"
	if len(curBuf(core).Text) != 14 {
		t.Fatalf("test fixture length mismatch: %q", curBuf(core).Text)
	}
	if !res.OK || core.Echo != want || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("select-all count mismatch echo=%q want=%q", core.Echo, want)
	}

	// Unicode runes (not UTF-8 bytes), word runs and punctuation.
	core = newEditCore("αβ γ\n")
	editPoint(core, 0)
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "7") // excludes trailing newline
	res = editKey(core, "A-=")
	want = "Region has 1 lines, 2 words, 4 characters"
	if !res.OK || core.Echo != want || curBuf(core).Text != "αβ γ\n" ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("unicode count mismatch echo=%q want=%q", core.Echo, want)
	}
	editCommand(core, "buffer end")
	res = editKey(core, "A-=")
	want = "Region has 2 lines, 2 words, 5 characters"
	if !res.OK || core.Echo != want {
		t.Fatalf("unicode full count mismatch echo=%q want=%q", core.Echo, want)
	}

	core = newEditCore("foo_bar$1  qux!! baz_2\n")
	editPoint(core, 0)
	editCommand(core, "set-mark")
	editCommand(core, "buffer end")
	res = editKey(core, "A-=")
	want = "Region has 2 lines, 3 words, 23 characters"
	if !res.OK || core.Echo != want {
		t.Fatalf("punctuation/word count mismatch echo=%q want=%q", core.Echo, want)
	}

	// Counting leaves editing fully usable and does not dirty/save.
	core = newEditCore("abc def")
	editPoint(core, 0)
	editCommand(core, "set-mark")
	editCommand(core, "set-point", "7")
	res = editKey(core, "A-=")
	if !res.OK || core.Echo != "Region has 1 lines, 2 words, 7 characters" ||
		curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("count before edit mismatch echo=%q buf=%+v", core.Echo, curBuf(core))
	}
	editPoint(core, 0)
	res = editKey(core, "A-u")
	if !res.OK || curBuf(core).Text != "ABC def" || !curBuf(core).Modified {
		t.Fatalf("edit after count failed: %+v text=%q", res, curBuf(core).Text)
	}
}

func TestTopLevelStartEndLineHeuristicsAndMark(t *testing.T) {
	t.Parallel()
	text := "def a\n  body\n\ndef b\n  body\n"
	// Starts: 0,6,13,14,20,27,28 (final empty line after trailing newline).
	core := newEditCore(text)
	editPoint(core, 22) // inside line 4 ("  body")
	res := editKey(core, "C-A-a")
	if !res.OK || res.Command != "top level start" || curBuf(core).Point != 14 {
		t.Fatalf("C-A-a from body mismatch point=%d res=%+v", curBuf(core).Point, res)
	}
	editPoint(core, 16) // on "def b"
	res = editKey(core, "C-A-a")
	if !res.OK || curBuf(core).Point != 0 {
		t.Fatalf("C-A-a from top line mismatch point=%d", curBuf(core).Point)
	}
	editPoint(core, 8) // on indented line 1
	res = editKey(core, "C-A-a")
	if !res.OK || curBuf(core).Point != 0 {
		t.Fatalf("C-A-a from first body mismatch point=%d", curBuf(core).Point)
	}
	editPoint(core, 3) // mid line 0
	res = editKey(core, "C-A-a")
	if !res.OK || curBuf(core).Point != 0 {
		t.Fatalf("C-A-a line0 start mismatch point=%d", curBuf(core).Point)
	}

	core = newEditCore(text)
	editPoint(core, 3)
	res = editKey(core, "C-A-e")
	if !res.OK || res.Command != "top level end" || curBuf(core).Point != 14 {
		t.Fatalf("C-A-e from def a mismatch point=%d", curBuf(core).Point)
	}
	editPoint(core, 8)
	res = editKey(core, "C-A-e")
	if !res.OK || curBuf(core).Point != 14 {
		t.Fatalf("C-A-e from body mismatch point=%d", curBuf(core).Point)
	}
	editPoint(core, 16)
	res = editKey(core, "C-A-e")
	if !res.OK || curBuf(core).Point != 27 {
		t.Fatalf("C-A-e from def b to trailing EOF line mismatch point=%d", curBuf(core).Point)
	}
	if curBuf(core).Modified || len(curBuf(core).Undo) != 0 || curBuf(core).Text != text {
		t.Fatalf("top-level navigation mutated: buf=%+v", curBuf(core))
	}

	// Without a trailing newline the end stops at the next non-clear line start.
	noNL := "def a\n  body\ndef b\n  body"
	core = newEditCore(noNL)
	editPoint(core, 3)
	res = editKey(core, "C-A-e")
	if !res.OK || curBuf(core).Point != 13 {
		t.Fatalf("C-A-e no trailing NL mismatch point=%d", curBuf(core).Point)
	}
	editPoint(core, 16)
	res = editKey(core, "C-A-e")
	if !res.OK || curBuf(core).Point != 19 {
		t.Fatalf("C-A-e last top line mismatch point=%d", curBuf(core).Point)
	}

	// Mark is preserved while point navigates; no undo/dirty.
	core = newEditCore(text)
	editPoint(core, 22)
	editCommand(core, "set-mark")
	res = editKey(core, "C-A-a")
	if !res.OK || curBuf(core).Point != 14 || curBuf(core).Mark != 22 ||
		!curBuf(core).HasMark || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("C-A-a mark mismatch buf=%+v res=%+v", curBuf(core), res)
	}

	// Command extras mark matching prefixes as clear (Wode #if/#else/#end style).
	core = newEditCore("body\n  indented\n#if x\ntext\n")
	editPoint(core, len("body\n  indented\n#if x\ntext\n")-1)
	res = editCommand(core, "top level start", "#if")
	// "#if x" is clear; "  indented" is clear; "body" is text => start 0.
	if !res.OK || curBuf(core).Point != 0 {
		t.Fatalf("top-level extras mismatch point=%d res=%+v", curBuf(core).Point, res)
	}

	// CRLF clear lines, empty buffer, single line, and UTF-8 content are safe.
	core = newEditCore("def a\r\n  body\r\ndef b\r\n")
	editPoint(core, len("def a\r\n  body\r\ndef b\r\n"))
	res = editKey(core, "C-A-a")
	if !res.OK || curBuf(core).Point != 15 {
		t.Fatalf("CRLF C-A-a mismatch point=%d", curBuf(core).Point)
	}
	editPoint(core, 18)
	res = editKey(core, "C-A-e")
	if !res.OK || curBuf(core).Point != len("def a\r\n  body\r\ndef b\r\n") {
		t.Fatalf("CRLF C-A-e mismatch point=%d", curBuf(core).Point)
	}
	for _, content := range []string{"", "hello", "  日本語\n\t値\n"} {
		core = newEditCore(content)
		editPoint(core, len(content)/2)
		p0 := curBuf(core).Point
		res = editKey(core, "C-A-a")
		if !res.OK || curBuf(core).Point != 0 {
			t.Fatalf("C-A-a %q mismatch point=%d", content, curBuf(core).Point)
		}
		editPoint(core, p0)
		res = editKey(core, "C-A-e")
		if !res.OK || curBuf(core).Point < 0 || curBuf(core).Point > len(content) {
			t.Fatalf("C-A-e %q invalid point=%d", content, curBuf(core).Point)
		}
	}
}

func TestCanonicalPrinterUsesUTF16WidthLikeContract(t *testing.T) {
	t.Parallel()
	root := sxList()
	sxAddAtom(root, "state")
	child := sxList()
	sxAddAtom(child, "buffer")
	sxAddString(child, "mark.txt")
	idf := sxList()
	sxAddAtom(idf, "id")
	sxAddInt(idf, 4)
	sxAppend(child, idf)
	mf := sxList()
	sxAddAtom(mf, "mode")
	sxAddString(mf, "text")
	sxAppend(child, mf)
	modf := sxList()
	sxAddAtom(modf, "modified")
	sxAddInt(modf, 0)
	sxAppend(child, modf)
	tf := sxList()
	sxAddAtom(tf, "text")
	sxAddString(tf, "İx yz\n")
	sxAppend(child, tf)
	sxAppend(root, child)
	got := sxAstToText(root)
	wantLine := `  (buffer "mark.txt" (id 4) (mode "text") (modified 0) (text "İx yz\n"))`
	if !strings.Contains(got, wantLine+"\n") {
		t.Fatalf("unicode canonical line did not match JS width ruler:\n%s", got)
	}
	// Astral characters count as two UTF-16 code units, matching JS length.
	if sxFlatWidth([]byte("😀")) != 2 || sxFlatWidth([]byte("İx")) != 2 {
		t.Fatalf("sxFlatWidth mismatch: emoji=%d İx=%d",
			sxFlatWidth([]byte("😀")), sxFlatWidth([]byte("İx")))
	}
}

func TestEditKeysCommandDispatchEquivalence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		key  string
		cmd  string
		text string
		pos  int
	}{
		{"A-d", "delete next word", "one two", 0},
		{"A-Backspace", "delete previous word", "one two", 7},
		{"A-c", "capitalize word", "hello world", 0},
		{"A-l", "lowercase word", "HELLO world", 0},
		{"A-u", "uppercase word", "hello world", 0},
		{"A-t", "transpose words", "foo bar", 4},
		{"C-x t", "transpose chars", "abcd", 2},
		{"A-=", "count region", "one two\n", 4},
		{"C-A-a", "top level start", "a\n  b\nc\n", 6},
		{"C-A-e", "top level end", "a\n  b\nc\n", 2},
	}
	for _, tc := range cases {
		byKey := newEditCore(tc.text)
		editPoint(byKey, tc.pos)
		editCommand(byKey, "set-mark")
		resKey := editKey(byKey, tc.key)
		byCmd := newEditCore(tc.text)
		editPoint(byCmd, tc.pos)
		editCommand(byCmd, "set-mark")
		resCmd := editCommand(byCmd, tc.cmd)
		if !resKey.OK || !resCmd.OK {
			t.Fatalf("%s/%s failed key=%+v cmd=%+v", tc.key, tc.cmd, resKey, resCmd)
		}
		if curBuf(byKey).Text != curBuf(byCmd).Text ||
			curBuf(byKey).Point != curBuf(byCmd).Point ||
			curBuf(byKey).Mark != curBuf(byCmd).Mark ||
			curBuf(byKey).Modified != curBuf(byCmd).Modified ||
			byKey.Echo != byCmd.Echo ||
			coreKillRing(byKey) != coreKillRing(byCmd) {
			t.Fatalf("%s vs %s diverged: key=%+v/%q/%d echo=%q cmd=%+v/%q/%d echo=%q",
				tc.key, tc.cmd,
				curBuf(byKey), curBuf(byKey).Text, curBuf(byKey).Point, byKey.Echo,
				curBuf(byCmd), curBuf(byCmd).Text, curBuf(byCmd).Point, byCmd.Echo)
		}
		if resKey.Command != resCmd.Command {
			t.Fatalf("%s/%s command mismatch %q vs %q",
				tc.key, tc.cmd, resKey.Command, resCmd.Command)
		}
	}
}

func coreKillRing(core *SliceCore) string {
	return strings.Join(core.KillRing, "\x00")
}

func TestEditKeysNoBufferFailure(t *testing.T) {
	t.Parallel()
	keys := []string{
		"A-d", "A-Delete", "A-Backspace", "A-c", "A-l", "A-u", "A-t",
		"C-x t", "A-=", "C-A-a", "C-A-e",
	}
	for _, seq := range keys {
		core := sliceNew("")
		res := editKey(core, seq)
		if res.OK || !strings.Contains(res.Error, "open buffer") {
			t.Fatalf("key %s without buffer response=%+v", seq, res)
		}
		if core.Echo != "" || len(core.Buffers) != 0 || len(core.KillRing) != 0 {
			t.Fatalf("key %s without buffer mutated core: %+v", seq, core)
		}
	}
	cmds := []string{
		"delete next word", "delete previous word", "capitalize word",
		"lowercase word", "uppercase word", "transpose words",
		"transpose chars", "count region", "top level start", "top level end",
	}
	for _, cmd := range cmds {
		core := sliceNew("")
		res := editCommand(core, cmd)
		if res.OK || !strings.Contains(res.Error, "open buffer") {
			t.Fatalf("command %s without buffer response=%+v", cmd, res)
		}
		if core.Echo != "" || len(core.Buffers) != 0 || len(core.KillRing) != 0 {
			t.Fatalf("command %s without buffer mutated core: %+v", cmd, core)
		}
	}
}

func TestEditKeysSaveUndoRedoDirtyBytesExact(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	original := "one two\nthree four\n"
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte(original), 0666); err != nil {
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

	// A-d at 0 removes "one" and adds it to the kill ring.
	if res = editKey(core, "A-d"); !res.OK || curBuf(core).Text != " two\nthree four\n" {
		t.Fatalf("A-d failed: %+v text=%q", res, curBuf(core).Text)
	}
	// C-x t at point 1 swaps the leading space and 't' of "two".
	editPoint(core, 1)
	if res = editKey(core, "C-x t"); !res.OK || curBuf(core).Text != "t wo\nthree four\n" {
		t.Fatalf("C-x t failed: %+v text=%q", res, curBuf(core).Text)
	}
	// A-t across the line transition swaps "wo" and "three".
	editPoint(core, 4)
	if res = editKey(core, "A-t"); !res.OK || curBuf(core).Text != "t three\nwo four\n" {
		t.Fatalf("A-t failed: %+v text=%q", res, curBuf(core).Text)
	}
	// A-c on the following word and A-u inside it.
	editPoint(core, 1)
	if res = editKey(core, "A-c"); !res.OK {
		t.Fatalf("A-c failed: %+v", res)
	}
	editPoint(core, 4)
	if res = editKey(core, "A-u"); !res.OK {
		t.Fatalf("A-u failed: %+v", res)
	}
	stateBeforeSave := curBuf(core).Text
	if !curBuf(core).Modified {
		t.Fatal("buffer not modified before save")
	}
	if res = editKey(core, "C-x C-s"); !res.OK || curBuf(core).Modified {
		t.Fatalf("save failed: %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != stateBeforeSave {
		t.Fatalf("saved bytes=%q want %q", string(got), stateBeforeSave)
	}

	// Undo every edit back to the original bytes and redo forward again.
	steps := len(curBuf(core).Undo)
	for i := 0; i < steps; i++ {
		if res = editCommand(core, "undo"); !res.OK {
			t.Fatalf("undo %d failed: %+v", i, res)
		}
	}
	if curBuf(core).Text != original || curBuf(core).Modified {
		t.Fatalf("undo-all mismatch text=%q mod=%v", curBuf(core).Text, curBuf(core).Modified)
	}
	for i := 0; i < steps; i++ {
		if res = editCommand(core, "redo"); !res.OK {
			t.Fatalf("redo %d failed: %+v", i, res)
		}
	}
	if curBuf(core).Text != stateBeforeSave {
		t.Fatalf("redo-all mismatch text=%q want %q", curBuf(core).Text, stateBeforeSave)
	}
}

func TestEditKeysServiceGatingClipboardAndContentRevision(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name     string
		windowed bool
	}{{"legacy", false}, {"windowed", true}} {
		t.Run(mode.name, func(t *testing.T) {
			work := t.TempDir()
			content := "one two three\n"
			if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newSaveAsService(t, work, "edit", mode.windowed)
			r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
			if r["ok"] != true {
				t.Fatalf("open failed: %v", r)
			}
			revOf := func(view map[string]any) float64 {
				item := activeEditable(t, view)
				if mode.windowed {
					v, _ := item["content_revision"].(float64)
					return v
				}
				win, _ := item["window"].(map[string]any)
				v, _ := win["content_revision"].(float64)
				return v
			}
			rev0 := revOf(viewOf(r))
			seq := svc.seq

			// A-d applies through service, returns bounded clipboard payload,
			// bumps content_revision and marks modified; undo restores both.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"del","op":"apply","event":["key","A-d"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != " two three\n" {
				t.Fatalf("service A-d failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			clip, _ := r["clipboard"].(map[string]any)
			if clip == nil || clip["action"] != "delete-word" || clip["text"] != "one" ||
				clip["bytes"] != float64(3) {
				t.Fatalf("service A-d clipboard payload=%v", r["clipboard"])
			}
			rev1 := revOf(viewOf(r))
			if mode.windowed && rev1 <= rev0 {
				t.Fatalf("A-d content_revision did not advance: %v -> %v", rev0, rev1)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"undo","op":"apply","event":["command","undo"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != content {
				t.Fatalf("service undo failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			rev2 := revOf(viewOf(r))
			if mode.windowed && rev2 <= rev1 {
				t.Fatalf("undo content_revision did not advance: %v -> %v", rev1, rev2)
			}

			// Mouse-free count region on a marked region echoes counts and does
			// not change text/point/mark/modified/content_revision/undo.
			seq = svc.seq
			saveAsCall(t, svc, ioc, `{"v":1,"id":"m","op":"apply","event":["key","C-space"],"base_seq":`+jsonIntString(seq)+`}`)
			seq = svc.seq
			saveAsCall(t, svc, ioc, `{"v":1,"id":"p","op":"apply","event":["command","set-point","8"],"base_seq":`+jsonIntString(seq)+`}`)
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"cnt","op":"apply","event":["key","A-="],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || viewOf(r)["echo"] != "Region has 1 lines, 2 words, 8 characters" {
				t.Fatalf("service count mismatch: %v", r)
			}
			revCount := revOf(viewOf(r))
			if curBuf(svc.core).Text != content || curBuf(svc.core).Point != 8 ||
				curBuf(svc.core).Mark != 0 || curBuf(svc.core).Modified ||
				(mode.windowed && revCount != rev2) {
				t.Fatalf("service count mutated state: text=%q point=%d mark=%d mod=%v rev=%v->%v",
					curBuf(svc.core).Text, curBuf(svc.core).Point, curBuf(svc.core).Mark,
					curBuf(svc.core).Modified, rev2, revCount)
			}

			// Top-level navigation also leaves content_revision unchanged.
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"top","op":"apply","event":["key","C-A-a"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Point != 0 {
				t.Fatalf("service C-A-a failed: %v point=%d", r, curBuf(svc.core).Point)
			}
			revTop := revOf(viewOf(r))
			if mode.windowed && revTop != rev2 {
				t.Fatalf("top-level move advanced content_revision: %v -> %v", rev2, revTop)
			}

			// Dirty/save through service: word case + save writes exact bytes.
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"case","op":"apply","event":["key","A-u"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "ONE two three\n" {
				t.Fatalf("service A-u failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save","op":"save","base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("service save failed: %v", r)
			}
			got, err := os.ReadFile(filepath.Join(work, "a.txt"))
			if err != nil || string(got) != "ONE two three\n" {
				t.Fatalf("service saved bytes=%q err=%v", string(got), err)
			}

			// Dir focus rejects every new key/command with read_only_view and
			// no seq bump or mutation.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
			if r["ok"] != true {
				t.Fatalf("open-dir failed: %v", r)
			}
			seq = svc.seq
			text := curBuf(svc.core).Text
			point := curBuf(svc.core).Point
			for _, ev := range []string{
				`["key","A-d"]`, `["key","A-Backspace"]`, `["key","A-c"]`,
				`["key","A-l"]`, `["key","A-u"]`, `["key","A-t"]`,
				`["key","C-x t"]`, `["key","A-="]`, `["key","C-A-a"]`,
				`["key","C-A-e"]`, `["command","delete next word"]`,
				`["command","count region"]`, `["command","transpose words"]`,
			} {
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-dir","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" {
					t.Fatalf("Dir allowed %s: %v", ev, r)
				}
			}
			if svc.seq != seq || curBuf(svc.core).Text != text || curBuf(svc.core).Point != point {
				t.Fatalf("Dir rejection mutated: seq %d->%d text=%q point=%d",
					seq, svc.seq, curBuf(svc.core).Text, curBuf(svc.core).Point)
			}

			// Code external-stream focus likewise rejects with read_only_view.
			ext := svc.vm.newView(viewKindExternal, "code", "Code: keys")
			svc.vm.focus = ext.ID
			seq = svc.seq
			for _, ev := range []string{
				`["key","A-d"]`, `["key","A-c"]`, `["key","C-x t"]`,
				`["key","A-="]`, `["command","top level end"]`,
			} {
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-code","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != seq {
					t.Fatalf("Code allowed %s: %v seq %d->%d", ev, r, seq, svc.seq)
				}
			}
		})
	}

	// Read-only role apply is denied before core dispatch: capability_denied,
	// no seq bump, no file or buffer mutation.
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("one two\n"), 0666); err != nil {
		t.Fatal(err)
	}
	roSvc, roIO := newSaveAsService(t, work, "read-only", false)
	for _, ev := range []string{
		`["key","A-d"]`, `["key","A-Backspace"]`, `["key","A-c"]`,
		`["key","A-l"]`, `["key","A-u"]`, `["key","A-t"]`,
		`["key","C-x t"]`, `["key","A-="]`, `["key","C-A-a"]`,
		`["key","C-A-e"]`, `["command","count region"]`,
		`["command","transpose chars"]`,
	} {
		r := saveAsCall(t, roSvc, roIO, `{"v":1,"id":"ro","op":"apply","event":`+ev+`,"base_seq":0}`)
		if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
			t.Fatalf("read-only role allowed %s: %v seq=%d", ev, r, roSvc.seq)
		}
	}
	got, err := os.ReadFile(filepath.Join(work, "a.txt"))
	if err != nil || string(got) != "one two\n" {
		t.Fatalf("read-only role wrote file: %q err=%v", string(got), err)
	}
}
