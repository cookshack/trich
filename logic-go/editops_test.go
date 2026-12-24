package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func editNamedCore(name, text string) *SliceCore {
	core := sliceNew("")
	createBuffer(core, name, text)
	core.Current = 0
	return core
}

func mustEditOK(t *testing.T, core *SliceCore, res SliceResult, label string) {
	t.Helper()
	if !res.OK {
		t.Fatalf("%s failed: %s", label, res.Error)
	}
}

func TestIndentLineRegionBufferMixedTabsCRLFAndUndo(t *testing.T) {
	t.Parallel()
	core := newEditCore("alpha\nbeta\n\ngamma\n")
	mustEditOK(t, core, editCommand(core, "set-point", "8"), "set-point")
	res := editCommand(core, "indent line")
	mustEditOK(t, core, res, "indent line")
	b := curBuf(core)
	if b.Text != "alpha\n  beta\n\ngamma\n" {
		t.Fatalf("indent line text=%q", b.Text)
	}
	if b.Point != 10 {
		t.Fatalf("indent line point=%d want 10", b.Point)
	}
	if !b.Modified || len(b.Undo) != 1 {
		t.Fatalf("indent line undo/modified: undo=%d mod=%v", len(b.Undo), b.Modified)
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo indent")
	if curBuf(core).Text != "alpha\nbeta\n\ngamma\n" {
		t.Fatalf("undo indent text=%q", curBuf(core).Text)
	}
	mustEditOK(t, core, editCommand(core, "redo"), "redo indent")
	if curBuf(core).Text != "alpha\n  beta\n\ngamma\n" {
		t.Fatalf("redo indent text=%q", curBuf(core).Text)
	}

	// Region selection includes line 0 and line 1; blank line 2 untouched.
	core = newEditCore("a\nb\n\nc\n")
	mustEditOK(t, core, editCommand(core, "set-mark"), "set mark")
	mustEditOK(t, core, editCommand(core, "set-point", "4"), "set point")
	res = editCommand(core, "indent region")
	mustEditOK(t, core, res, "indent region")
	if curBuf(core).Text != "  a\n  b\n\nc\n" {
		t.Fatalf("indent region text=%q", curBuf(core).Text)
	}
	res = editCommand(core, "unindent region")
	mustEditOK(t, core, res, "unindent region")
	if curBuf(core).Text != "a\nb\n\nc\n" {
		t.Fatalf("unindent region text=%q", curBuf(core).Text)
	}
	if !curBuf(core).HasMark {
		t.Fatal("unindent region cleared mark")
	}

	// Widths, tab indent, unindent of mixed tabs/spaces, buffer scope, CRLF.
	core = newEditCore("  a\n\tb\n\n")
	mustEditOK(t, core, editCommand(core, "indent buffer"), "indent buffer")
	if curBuf(core).Text != "    a\n  \tb\n\n" {
		t.Fatalf("indent buffer mixed text=%q", curBuf(core).Text)
	}
	core = newEditCore("\tfoo\n  bar\n")
	mustEditOK(t, core, editCommand(core, "set-point", "0"), "point 0")
	mustEditOK(t, core, editCommand(core, "unindent line"), "unindent tab line")
	if curBuf(core).Text != "foo\n  bar\n" {
		t.Fatalf("unindent tab text=%q", curBuf(core).Text)
	}
	mustEditOK(t, core, editCommand(core, "set-point", "4"), "point line2")
	mustEditOK(t, core, editCommand(core, "unindent line", "1"), "unindent width 1")
	if curBuf(core).Text != "foo\n bar\n" {
		t.Fatalf("unindent width 1 text=%q", curBuf(core).Text)
	}
	core = newEditCore("x\n")
	res = editCommand(core, "indent line", "4")
	mustEditOK(t, core, res, "indent width 4")
	if curBuf(core).Text != "    x\n" {
		t.Fatalf("indent width 4 text=%q", curBuf(core).Text)
	}
	core = newEditCore("x\n")
	mustEditOK(t, core, editCommand(core, "indent line", "tabs"), "indent tabs")
	if curBuf(core).Text != "\tx\n" {
		t.Fatalf("indent tabs text=%q", curBuf(core).Text)
	}
	core = newEditCore("a  \r\nb\r\n")
	mustEditOK(t, core, editCommand(core, "indent buffer"), "indent crlf")
	if curBuf(core).Text != "  a  \r\n  b\r\n" {
		t.Fatalf("indent crlf preserved=%q", curBuf(core).Text)
	}
	core = newEditCore("日本語\n")
	mustEditOK(t, core, editCommand(core, "indent buffer"), "indent utf8")
	if curBuf(core).Text != "  日本語\n" {
		t.Fatalf("indent utf8=%q", curBuf(core).Text)
	}

	// Rigid indentation is one space by default, skips blank rows, and accepts
	// a count or tab.
	core = newEditCore("a\n\nb\n")
	mustEditOK(t, core, editCommand(core, "set-mark"), "rigid mark")
	mustEditOK(t, core, editCommand(core, "set-point", "4"), "rigid point")
	mustEditOK(t, core, editCommand(core, "indent rigidly"), "indent rigidly")
	if curBuf(core).Text != " a\n\n b\n" {
		t.Fatalf("indent rigidly text=%q", curBuf(core).Text)
	}
	core = newEditCore("x\n")
	mustEditOK(t, core, editCommand(core, "indent rigidly", "3"), "indent rigidly 3")
	if curBuf(core).Text != "   x\n" {
		t.Fatalf("indent rigidly 3=%q", curBuf(core).Text)
	}
	core = newEditCore("x\n")
	mustEditOK(t, core, editCommand(core, "set-point", "0"), "point 0")
	res = editKey(core, "C-x Tab")
	if !res.OK || curBuf(core).Text != " x\n" {
		t.Fatalf("C-x Tab rigid mismatch ok=%v text=%q", res.OK, curBuf(core).Text)
	}
}

func TestIndentNoOpEmptyAndWidthCaps(t *testing.T) {
	t.Parallel()
	core := newEditCore("")
	for _, cmd := range []string{"indent line", "indent region", "indent buffer", "unindent buffer"} {
		res := editCommand(core, cmd)
		mustEditOK(t, core, res, cmd)
	}
	if curBuf(core).Text != "" || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
		t.Fatalf("empty indent mutated: text=%q mod=%v undo=%d",
			curBuf(core).Text, curBuf(core).Modified, len(curBuf(core).Undo))
	}
	core = newEditCore("   \n\t\n")
	mustEditOK(t, core, editCommand(core, "indent buffer"), "blank indent")
	if curBuf(core).Text != "   \n\t\n" || len(curBuf(core).Undo) != 0 {
		t.Fatalf("blank lines indented: %q undo=%d", curBuf(core).Text, len(curBuf(core).Undo))
	}
	res := editCommand(core, "indent line", "0")
	if res.OK || curBuf(core).Text != "   \n\t\n" {
		t.Fatalf("zero width accepted or mutated: ok=%v err=%s text=%q", res.OK, res.Error, curBuf(core).Text)
	}
	res = editCommand(core, "indent line", "99")
	if res.OK || curBuf(core).Text != "   \n\t\n" {
		t.Fatalf("oversize width accepted or mutated: ok=%v err=%s", res.OK, res.Error)
	}
}

func TestCommentUncommentRoundTripPerLanguage(t *testing.T) {
	t.Parallel()
	languages := []struct {
		name  string
		token string
	}{
		{"a.sh", "#"}, {"a.py", "#"}, {"a.c", "//"}, {"a.go", "//"},
		{"a.js", "//"}, {"a.ts", "//"}, {"a.sql", "--"}, {"a.lua", "--"},
		{"notes.txt", "#"}, {"Makefile", "#"}, {"a.GO", "//"},
	}
	original := "  one\n\n    two\n"
	for _, lang := range languages {
		core := editNamedCore(lang.name, original)
		mustEditOK(t, core, editCommand(core, "set-mark"), "mark")
		mustEditOK(t, core, editCommand(core, "set-point", "15"), "point")
		res := editCommand(core, "comment region")
		mustEditOK(t, core, res, "comment "+lang.name)
		want := "  " + lang.token + " one\n\n  " + lang.token + "   two\n"
		if curBuf(core).Text != want {
			t.Fatalf("%s comment=%q want %q", lang.name, curBuf(core).Text, want)
		}
		// Mark remains active so the same region can be uncommented directly.
		res = editCommand(core, "uncomment region")
		mustEditOK(t, core, res, "uncomment "+lang.name)
		if curBuf(core).Text != original {
			t.Fatalf("%s roundtrip=%q want %q", lang.name, curBuf(core).Text, original)
		}
		// Action argument form used by C-u comment region / script hooks.
		res = editCommand(core, "comment region", "comment")
		mustEditOK(t, core, res, "comment arg")
		if curBuf(core).Text != want {
			t.Fatalf("%s action arg comment=%q", lang.name, curBuf(core).Text)
		}
		res = editCommand(core, "comment region", "uncomment")
		mustEditOK(t, core, res, "uncomment arg")
		if curBuf(core).Text != original {
			t.Fatalf("%s action arg uncomment=%q", lang.name, curBuf(core).Text)
		}
		mustEditOK(t, core, editCommand(core, "toggle comment region"), "toggle")
		if curBuf(core).Text != want {
			t.Fatalf("%s toggle comment=%q", lang.name, curBuf(core).Text)
		}
		mustEditOK(t, core, editCommand(core, "toggle comment region"), "toggle2")
		if curBuf(core).Text != original {
			t.Fatalf("%s toggle uncomment=%q", lang.name, curBuf(core).Text)
		}
	}

	// Single line and single empty line, mixed already-commented ranges.
	core := editNamedCore("x.js", "a\n")
	mustEditOK(t, core, editCommand(core, "comment region"), "single line comment")
	if curBuf(core).Text != "// a\n" {
		t.Fatalf("single line comment=%q", curBuf(core).Text)
	}
	core = editNamedCore("x.js", "   \n")
	mustEditOK(t, core, editCommand(core, "comment region"), "blank single comment")
	if curBuf(core).Text != "   // \n" {
		t.Fatalf("blank single comment=%q", curBuf(core).Text)
	}
	mustEditOK(t, core, editCommand(core, "uncomment region"), "blank single uncomment")
	if curBuf(core).Text != "   \n" {
		t.Fatalf("blank single uncomment=%q", curBuf(core).Text)
	}
	core = editNamedCore("x.js", "// a\nb\n")
	mustEditOK(t, core, editCommand(core, "set-mark"), "mixed mark")
	mustEditOK(t, core, editCommand(core, "set-point", "8"), "mixed point")
	mustEditOK(t, core, editCommand(core, "comment region", "comment"), "mixed comment")
	if curBuf(core).Text != "// // a\n// b\n" {
		t.Fatalf("mixed comment=%q", curBuf(core).Text)
	}
	mustEditOK(t, core, editCommand(core, "comment region", "uncomment"), "mixed uncomment")
	if curBuf(core).Text != "// a\nb\n" {
		t.Fatalf("mixed uncomment=%q", curBuf(core).Text)
	}
	mustEditOK(t, core, editCommand(core, "comment region", "uncomment"), "mixed uncomment again")
	if curBuf(core).Text != "a\nb\n" {
		t.Fatalf("mixed uncomment again=%q", curBuf(core).Text)
	}

	// CRLF and UTF-8 preservation, no-line-comment formats unchanged.
	core = editNamedCore("x.py", "  日本語\r\n\t値\r\n")
	mustEditOK(t, core, editCommand(core, "set-mark"), "crlf mark")
	mustEditOK(t, core, editCommand(core, "set-point", "19"), "crlf point")
	mustEditOK(t, core, editCommand(core, "comment region", "comment"), "crlf utf8 comment")
	if curBuf(core).Text != " #  日本語\r\n\t# 値\r\n" {
		t.Fatalf("crlf utf8 comment=%q", curBuf(core).Text)
	}
	mustEditOK(t, core, editCommand(core, "comment region", "uncomment"), "crlf utf8 uncomment")
	if curBuf(core).Text != "  日本語\r\n\t値\r\n" {
		t.Fatalf("crlf utf8 uncomment=%q", curBuf(core).Text)
	}
	for _, name := range []string{"a.json", "a.css", "a.html", "a.md"} {
		core = editNamedCore(name, "line\n")
		res := editCommand(core, "comment region")
		mustEditOK(t, core, res, "no-comment "+name)
		if curBuf(core).Text != "line\n" || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
			t.Fatalf("%s comment mutated: %q mod=%v undo=%d",
				name, curBuf(core).Text, curBuf(core).Modified, len(curBuf(core).Undo))
		}
	}

	// Key C-c ; routes to comment region.
	core = editNamedCore("x.c", "int x;\n")
	res := editKey(core, "C-c ;")
	if !res.OK || curBuf(core).Text != "// int x;\n" {
		t.Fatalf("C-c ; comment mismatch ok=%v text=%q", res.OK, curBuf(core).Text)
	}
}

func TestFlushTrailingWhitespaceCRLFRegionAndTrim(t *testing.T) {
	t.Parallel()
	core := newEditCore("a  \r\nb\t \r\nc  \n")
	res := editCommand(core, "flush trailing whitespace")
	mustEditOK(t, core, res, "flush trailing")
	if curBuf(core).Text != "a\r\nb\r\nc\n" {
		t.Fatalf("flush trailing crlf=%q", curBuf(core).Text)
	}
	if len(curBuf(core).Undo) != 1 || !curBuf(core).Modified {
		t.Fatalf("flush trailing undo/mod=%d/%v", len(curBuf(core).Undo), curBuf(core).Modified)
	}
	// Region: only line 1 (selection ends at column 0 of line 2 excludes it).
	core = newEditCore("a  \nb  \nc  \n")
	mustEditOK(t, core, editCommand(core, "set-point", "4"), "mark line1")
	mustEditOK(t, core, editCommand(core, "set-mark"), "set mark line1")
	mustEditOK(t, core, editCommand(core, "set-point", "8"), "point line2 col0")
	mustEditOK(t, core, editCommand(core, "flush trailing whitespace"), "region flush")
	if curBuf(core).Text != "a  \nb\nc  \n" {
		t.Fatalf("region flush trailing=%q", curBuf(core).Text)
	}
	// Unicode trailing whitespace and CRLF.
	core = newEditCore("a\u00a0 \r\nb\n")
	mustEditOK(t, core, editCommand(core, "flush trailing whitespace"), "unicode flush")
	if curBuf(core).Text != "a\r\nb\n" {
		t.Fatalf("unicode flush=%q", curBuf(core).Text)
	}
	// No-op must not add undo or mark modified.
	core = newEditCore("clean\n")
	res = editCommand(core, "flush trailing whitespace")
	mustEditOK(t, core, res, "flush clean")
	if len(curBuf(core).Undo) != 0 || curBuf(core).Modified || curBuf(core).Text != "clean\n" {
		t.Fatalf("clean flush mutated: %q mod=%v undo=%d",
			curBuf(core).Text, curBuf(core).Modified, len(curBuf(core).Undo))
	}
	// Alias and A-z trim around point.
	core = newEditCore("a  \n")
	mustEditOK(t, core, editCommand(core, "delete trailing whitespace"), "delete trailing alias")
	if curBuf(core).Text != "a\n" {
		t.Fatalf("delete trailing alias=%q", curBuf(core).Text)
	}
	core = newEditCore("a  b   c\n")
	mustEditOK(t, core, editCommand(core, "set-point", "2"), "trim point")
	res = editKey(core, "A-z")
	if !res.OK || curBuf(core).Text != "ab   c\n" || curBuf(core).Point != 1 {
		t.Fatalf("A-z trim ok=%v text=%q point=%d", res.OK, curBuf(core).Text, curBuf(core).Point)
	}
}

func TestFlushLinesKeepLinesRegexRegionAndCaps(t *testing.T) {
	t.Parallel()
	core := newEditCore("keep\nremove me\nlast\n")
	res := editCommand(core, "flush lines", "remove")
	mustEditOK(t, core, res, "flush lines")
	if curBuf(core).Text != "keep\nlast\n" {
		t.Fatalf("flush lines=%q", curBuf(core).Text)
	}
	core = newEditCore("a x\r\nb\r\nc x\r\n")
	mustEditOK(t, core, editCommand(core, "keep lines", " x"), "keep lines")
	if curBuf(core).Text != "a x\r\nc x\r\n" {
		t.Fatalf("keep crlf=%q", curBuf(core).Text)
	}
	core = newEditCore("one\ntwo\nthree\n")
	mustEditOK(t, core, editCommand(core, "flush lines regex", "^t"), "flush regex")
	if curBuf(core).Text != "one\n" {
		t.Fatalf("flush regex=%q", curBuf(core).Text)
	}
	res = editCommand(core, "flush lines regex", "[")
	if res.OK || curBuf(core).Text != "one\n" || len(curBuf(core).Undo) != 1 {
		t.Fatalf("invalid regex mutated: ok=%v err=%s text=%q undo=%d",
			res.OK, res.Error, curBuf(core).Text, len(curBuf(core).Undo))
	}
	res = editCommand(core, "flush lines")
	if res.OK || curBuf(core).Text != "one\n" {
		t.Fatalf("missing needle accepted: ok=%v", res.OK)
	}
	// Region flushing only removes matching lines in the selection.
	core = newEditCore("drop\ndrop\nkeep\ndrop\n")
	mustEditOK(t, core, editCommand(core, "set-point", "5"), "region mark")
	mustEditOK(t, core, editCommand(core, "set-mark"), "set mark")
	mustEditOK(t, core, editCommand(core, "set-point", "9"), "region end")
	mustEditOK(t, core, editCommand(core, "flush lines", "drop"), "region flush")
	if curBuf(core).Text != "drop\nkeep\ndrop\n" {
		t.Fatalf("region flush lines=%q", curBuf(core).Text)
	}

	// Oversize cap: fail closed without mutation or partial undo.
	big := strings.Repeat("x", editMaxBytes+1)
	core = newEditCore(big)
	res = editCommand(core, "indent buffer")
	if res.OK || curBuf(core).Text != big || curBuf(core).Modified ||
		len(curBuf(core).Undo) != 0 {
		t.Fatalf("oversize indent accepted or mutated: ok=%v err=%s", res.OK, res.Error)
	}
	res = editCommand(core, "flush trailing whitespace")
	if res.OK || len(curBuf(core).Undo) != 0 {
		t.Fatalf("oversize flush accepted: ok=%v", res.OK)
	}
}

func TestUntabifyAndUndoRedoByteExactSave(t *testing.T) {
	t.Parallel()
	core := newEditCore("\tfoo\n  \tbar\r\n")
	mustEditOK(t, core, editCommand(core, "untabify"), "untabify")
	if curBuf(core).Text != "        foo\n        bar\r\n" {
		t.Fatalf("untabify=%q", curBuf(core).Text)
	}
	core = newEditCore("\ta\n")
	mustEditOK(t, core, editCommand(core, "untabify", "4"), "untabify 4")
	if curBuf(core).Text != "    a\n" {
		t.Fatalf("untabify 4=%q", curBuf(core).Text)
	}

	// Byte-exact save, single-step undo/redo around mixed-tab CRLF text.
	work := t.TempDir()
	original := "one\r\n\ttwo  \r\nthree\n"
	if err := os.WriteFile(filepath.Join(work, "mixed.js"), []byte(original), 0666); err != nil {
		t.Fatal(err)
	}
	core = sliceNew(work)
	var openRes SliceResult
	if !openInto(core, "mixed.js", &openRes) {
		t.Fatalf("open mixed.js failed: %s", openRes.Error)
	}
	mustEditOK(t, core, editCommand(core, "set-point", "5"), "point line1")
	beforeUndo := len(curBuf(core).Undo)
	mustEditOK(t, core, editCommand(core, "indent line"), "indent line save")
	if len(curBuf(core).Undo) != beforeUndo+1 {
		t.Fatalf("indent not single undo step: before=%d after=%d", beforeUndo, len(curBuf(core).Undo))
	}
	mustEditOK(t, core, editCommand(core, "comment region", "comment"), "comment line save")
	mustEditOK(t, core, editCommand(core, "flush trailing whitespace", "buffer"), "flush save")
	indentedComment := "one\r\n  \t// two\r\nthree\n"
	if curBuf(core).Text != indentedComment {
		t.Fatalf("transformed text=%q want %q", curBuf(core).Text, indentedComment)
	}
	var saveRes SliceResult
	if !saveInto(core, nil, &saveRes) {
		t.Fatalf("save failed: %s", saveRes.Error)
	}
	got, err := os.ReadFile(filepath.Join(work, "mixed.js"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != indentedComment {
		t.Fatalf("saved bytes=%q want %q", string(got), indentedComment)
	}
	// Undo all three operations then redo all three; bytes return exactly.
	for i := 0; i < 3; i++ {
		mustEditOK(t, core, editCommand(core, "undo"), "undo step")
	}
	if curBuf(core).Text != original {
		t.Fatalf("undo all bytes=%q want %q", curBuf(core).Text, original)
	}
	for i := 0; i < 3; i++ {
		mustEditOK(t, core, editCommand(core, "redo"), "redo step")
	}
	if curBuf(core).Text != indentedComment {
		t.Fatalf("redo all bytes=%q want %q", curBuf(core).Text, indentedComment)
	}
}

func TestEditOpsServiceLegacyWindowedAndSafety(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name     string
		windowed bool
	}{{"legacy", false}, {"windowed", true}} {
		t.Run(mode.name, func(t *testing.T) {
			work := t.TempDir()
			content := "alpha\n  beta\n"
			if err := os.WriteFile(filepath.Join(work, "code.go"), []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newSaveAsService(t, work, "edit", mode.windowed)
			r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"code.go"}`)
			if r["ok"] != true {
				t.Fatalf("open failed: %v", r)
			}
			seq := svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"tab","op":"apply","event":["key","Tab"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "  alpha\n  beta\n" {
				t.Fatalf("Tab key indent failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"comment","op":"apply","event":["key","C-c ;"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "  // alpha\n  beta\n" {
				t.Fatalf("C-c ; comment failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			// Mark selection + indent region then unindent region round-trip.
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"m","op":"apply","event":["key","C-space"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("mark failed: %v", r)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"p","op":"apply","event":["command","set-point","20"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("set point failed: %v", r)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ir","op":"apply","event":["command","indent region"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "    // alpha\n    beta\n" {
				t.Fatalf("indent region failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			buf := curBuf(svc.core)
			if !buf.HasMark || !buf.Modified || len(buf.Undo) == 0 {
				t.Fatalf("service edit lost mark/modified/undo: %+v", buf)
			}
			// Undo once restores pre-indent text byte-exact.
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"u","op":"apply","event":["command","undo"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "  // alpha\n  beta\n" {
				t.Fatalf("undo service failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			view := viewOf(r)
			ae := activeEditable(t, view)
			if mode.windowed {
				if _, has := bufferOf(r)["text"]; has {
					t.Fatalf("windowed edit leaked full buffer text: %v", bufferOf(r))
				}
				win, _ := ae["window"].(map[string]any)
				lines, _ := win["lines"].([]any)
				joined := ""
				for _, line := range lines {
					if s, ok := line.(string); ok {
						joined += s + "\n"
					}
				}
				if !strings.Contains(joined, "  // alpha") {
					t.Fatalf("windowed window not updated: %v", win)
				}
			} else if !strings.Contains(bufferOf(r)["text"].(string), "  // alpha") {
				t.Fatalf("legacy buffer text not updated: %v", bufferOf(r))
			}

			// Dir/Code focus reject mutations with read_only_view and no seq bump.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
			if r["ok"] != true {
				t.Fatalf("open-dir failed: %v", r)
			}
			seq = svc.seq
			dirText := curBuf(svc.core).Text
			for _, ev := range []string{
				`["command","indent region"]`,
				`["command","comment region"]`,
				`["command","flush trailing whitespace"]`,
				`["key","Tab"]`,
			} {
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-dir","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" {
					t.Fatalf("Dir allowed %s: %v", ev, r)
				}
			}
			if svc.seq != seq || curBuf(svc.core).Text != dirText {
				t.Fatalf("Dir rejection mutated: seq %d->%d", seq, svc.seq)
			}
			ext := svc.vm.newView(viewKindExternal, "code", "Code: test")
			svc.vm.focus = ext.ID
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-code","op":"apply","event":["command","indent region"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != seq {
				t.Fatalf("Code allowed edit: %v seq %d->%d", r, seq, svc.seq)
			}
		})
	}

	// Read-only role is denied at apply capability check.
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	roSvc, roIO := newSaveAsService(t, work, "read-only", false)
	r := saveAsCall(t, roSvc, roIO, `{"v":1,"id":"cmd","op":"apply","event":["command","indent line"],"base_seq":0}`)
	if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
		t.Fatalf("read-only apply response=%v seq=%d", r, roSvc.seq)
	}
}

func TestEditOpsNoBufferFailureAndBoundedErrors(t *testing.T) {
	t.Parallel()
	core := sliceNew("")
	res := editCommand(core, "indent line")
	if res.OK || !strings.Contains(res.Error, "open buffer") {
		t.Fatalf("no buffer response=%+v", res)
	}
	// Error strings and diffs stay bounded for oversized needle.
	core = newEditCore("a\n")
	long := strings.Repeat("z", editMaxNeedle+10)
	res = editCommand(core, "flush lines", long)
	if res.OK || len(res.Error) > 255 || curBuf(core).Text != "a\n" {
		t.Fatalf("oversize needle response ok=%v errLen=%d text=%q", res.OK, len(res.Error), curBuf(core).Text)
	}
	// Verify canonical state JSON still serializes after edits (no invalid UTF-8
	// split when CRLF/UTF-8/mixed tabs are transformed).
	core = editNamedCore("u.py", "  日本語  \r\n\t値\t\r\n")
	mustEditOK(t, core, editCommand(core, "comment region", "comment"), "utf8 comment")
	mustEditOK(t, core, editCommand(core, "flush trailing whitespace", "buffer"), "utf8 flush")
	if !utf8.ValidString(curBuf(core).Text) {
		t.Fatalf("edit produced invalid UTF-8: %q", curBuf(core).Text)
	}
	_, err := json.Marshal(map[string]any{"text": curBuf(core).Text})
	if err != nil {
		t.Fatalf("json marshal failed: %v", err)
	}
}
