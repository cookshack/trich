package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func applyTypeText(core *SliceCore, text string) SliceResult {
	ev := SliceEvent{Type: SLICE_EVENT_TYPE, S1: text, HasS1: true}
	var res SliceResult
	sliceApply(core, ev, &res)
	return res
}

func TestNewLineAndIndentPlainBraceCRLFSelection(t *testing.T) {
	t.Parallel()
	// Plain text copies the current line's leading whitespace.
	core := editNamedCore("a.txt", "  one")
	editPoint(core, len("  one"))
	res := editKey(core, "Enter")
	if !res.OK || res.Command != "new line and indent" || curBuf(core).Text != "  one\n  " {
		t.Fatalf("plain Enter mismatch res=%+v text=%q", res, curBuf(core).Text)
	}
	if curBuf(core).Point != len("  one\n  ") || !curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("plain Enter point/undo mismatch %+v", curBuf(core))
	}
	// Line start in leading whitespace moves the existing indentation down.
	core = editNamedCore("b.txt", "  foo")
	editPoint(core, 0)
	editKey(core, "Enter")
	if curBuf(core).Text != "\n  foo" || curBuf(core).Point != 3 {
		t.Fatalf("line-start Enter text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	// Whitespace-only line inside a brace block uses enclosing context.
	core = editNamedCore("blank.js", "if (x) {\n    \n}")
	editPoint(core, len("if (x) {\n    "))
	editKey(core, "Enter")
	if curBuf(core).Text != "if (x) {\n\n  \n}" {
		t.Fatalf("blank-line Enter text=%q", curBuf(core).Text)
	}
	// Opening brace adds one level; indentation is relative to current line.
	core = editNamedCore("open.js", "if (x) {")
	editPoint(core, len("if (x) {"))
	editKey(core, "Enter")
	if curBuf(core).Text != "if (x) {\n  " || curBuf(core).Point != len("if (x) {\n  ") {
		t.Fatalf("opener Enter text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = editNamedCore("nested.go", "  if x {")
	editPoint(core, len("  if x {"))
	editKey(core, "Enter")
	if curBuf(core).Text != "  if x {\n    " {
		t.Fatalf("nested opener Enter text=%q", curBuf(core).Text)
	}
	// Inside opened paren/bracket; closing line is aligned with its opener.
	core = editNamedCore("call.js", "  foo([")
	editPoint(core, len("  foo(["))
	editKey(core, "Enter")
	if curBuf(core).Text != "  foo([\n      " {
		t.Fatalf("paren/bracket Enter text=%q", curBuf(core).Text)
	}
	core = editNamedCore("close.js", "function f() {\n  if (x) {\n    y();\n  }")
	editPoint(core, len("function f() {\n  if (x) {\n    y();\n  }"))
	editKey(core, "Enter")
	if curBuf(core).Text != "function f() {\n  if (x) {\n    y();\n  }\n  " {
		t.Fatalf("closing line Enter text=%q", curBuf(core).Text)
	}
	// Tab-indented line uses a tab unit when no explicit width is given.
	core = editNamedCore("tab.js", "\tfoo()")
	editPoint(core, len("\tfoo()"))
	editKey(core, "Enter")
	if curBuf(core).Text != "\tfoo()\n\t" {
		t.Fatalf("tab Enter text=%q", curBuf(core).Text)
	}
	// Explicit width and tabs arguments are honored.
	core = editNamedCore("width.js", "if (x) {")
	editPoint(core, len("if (x) {"))
	mustEditOK(t, core, editCommand(core, "new line and indent", "4"), "width 4")
	if curBuf(core).Text != "if (x) {\n    " {
		t.Fatalf("width 4 text=%q", curBuf(core).Text)
	}
	core = editNamedCore("tabs.js", "if (x) {")
	editPoint(core, len("if (x) {"))
	mustEditOK(t, core, editCommand(core, "new line and indent", "tabs"), "tabs")
	if curBuf(core).Text != "if (x) {\n\t" {
		t.Fatalf("tabs arg text=%q", curBuf(core).Text)
	}
	// CRLF terminator is preserved for the inserted line break.
	core = editNamedCore("crlf.txt", "  x\r\ny\r\n")
	editPoint(core, 3)
	editKey(core, "Enter")
	if curBuf(core).Text != "  x\r\n  \r\ny\r\n" || curBuf(core).Point != 7 {
		t.Fatalf("CRLF Enter text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	// Active selection is replaced (including trailing whitespace like CM).
	core = editNamedCore("sel.txt", "hello world\n")
	editPoint(core, 0)
	editKey(core, "C-space")
	editPoint(core, 5)
	editKey(core, "Enter")
	if curBuf(core).Text != "\nworld\n" || curBuf(core).Point != 1 {
		t.Fatalf("selection Enter text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	b := curBuf(core)
	if !b.HasMark || b.Mark != 1 {
		t.Fatalf("selection Enter mark mapping mark=%d active=%v", b.Mark, b.MarkActive)
	}
}

func TestNewLineKeysCommandsUndoRedoEffects(t *testing.T) {
	t.Parallel()
	core := editNamedCore("keys.js", "  foo")
	editPoint(core, len("  foo"))
	res := editKey(core, "C-j")
	if !res.OK || res.Command != "new line" || curBuf(core).Text != "  foo\n" ||
		curBuf(core).Point != len("  foo\n") {
		t.Fatalf("C-j mismatch res=%+v text=%q", res, curBuf(core).Text)
	}
	if len(res.Effects) == 0 || res.Effects[0].Name != "replace" {
		t.Fatalf("C-j effects=%+v", res.Effects)
	}
	// A-j and A-j aliases; plain newline never indents/continues comments.
	core = editNamedCore("keys.js", "/**\n * hi")
	editPoint(core, len("/**\n * hi"))
	res = editKey(core, "A-j")
	if !res.OK || res.Command != "new line" || curBuf(core).Text != "/**\n * hi\n" {
		t.Fatalf("A-j mismatch res=%+v text=%q", res, curBuf(core).Text)
	}
	core = editNamedCore("keys.js", "if (x) {")
	editPoint(core, len("if (x) {"))
	editKey(core, "A-j")
	if curBuf(core).Text != "if (x) {\n" {
		t.Fatalf("A-j text=%q", curBuf(core).Text)
	}
	// Commands and legacy newline alias share plain-newline semantics.
	for _, cmd := range []string{"new line", "new-line", "newline"} {
		core = editNamedCore("cmd.js", "if (x) {")
		editPoint(core, len("if (x) {"))
		res = editCommand(core, cmd)
		if !res.OK || curBuf(core).Text != "if (x) {\n" {
			t.Fatalf("%s mismatch ok=%v text=%q err=%s", cmd, res.OK, curBuf(core).Text, res.Error)
		}
	}
	// Enter and C-m both run new line and indent.
	cloneEnter := editNamedCore("keys.js", "if (x) {")
	editPoint(cloneEnter, len("if (x) {"))
	res = editKey(cloneEnter, "Enter")
	if !res.OK || res.Command != "new line and indent" || curBuf(cloneEnter).Text != "if (x) {\n  " {
		t.Fatalf("Enter mismatch res=%+v text=%q", res, curBuf(cloneEnter).Text)
	}
	core = editNamedCore("keys.js", "if (x) {")
	editPoint(core, len("if (x) {"))
	res = editKey(core, "C-m")
	if !res.OK || res.Command != "new line and indent" || curBuf(core).Text != "if (x) {\n  " {
		t.Fatalf("C-m mismatch res=%+v text=%q", res, curBuf(core).Text)
	}
	// One undo/redo step; diff keys include text/point/modified.
	core = editNamedCore("undo.js", "if (x) {")
	editPoint(core, len("if (x) {"))
	res = editKey(core, "Enter")
	seen := map[string]bool{}
	for _, d := range res.Diffs {
		seen[d.Key] = true
	}
	for _, key := range []string{"buffer.undo.js.text", "buffer.undo.js.point", "buffer.undo.js.modified"} {
		if !seen[key] {
			t.Fatalf("Enter diff %s missing: %+v", key, res.Diffs)
		}
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo Enter")
	if curBuf(core).Text != "if (x) {" || curBuf(core).Modified || len(curBuf(core).Undo) != 0 || len(curBuf(core).Redo) != 1 {
		t.Fatalf("undo Enter state %+v", curBuf(core))
	}
	mustEditOK(t, core, editCommand(core, "redo"), "redo Enter")
	if curBuf(core).Text != "if (x) {\n  " || !curBuf(core).Modified {
		t.Fatalf("redo Enter state %+v", curBuf(core))
	}
	// Insert slash count and errors.
	core = editNamedCore("a.txt", "x")
	res = editCommand(core, "insert /", "2")
	if !res.OK || curBuf(core).Text != "//x" || res.Command != "insert /" {
		t.Fatalf("insert slash 2 text=%q res=%+v", curBuf(core).Text, res)
	}
	for _, bad := range []string{"0", "17", "abc"} {
		core = editNamedCore("a.txt", "x")
		res = editCommand(core, "insert /", bad)
		if res.OK || curBuf(core).Text != "x" || res.Error != "insert count must be between 1 and 16" {
			t.Fatalf("insert slash bad %q res=%+v text=%q", bad, res, curBuf(core).Text)
		}
	}
	// Empty buffer and invalid width errors do not mutate.
	core = editNamedCore("e.txt", "")
	mustEditOK(t, core, editKey(core, "Enter"), "empty Enter")
	if curBuf(core).Text != "\n" || curBuf(core).Point != 1 || len(curBuf(core).Undo) != 1 {
		t.Fatalf("empty Enter state %+v", curBuf(core))
	}
	core = editNamedCore("w.txt", "x")
	res = editCommand(core, "new line and indent", "0")
	if res.OK || curBuf(core).Modified || curBuf(core).Text != "x" {
		t.Fatalf("invalid indent width accepted: %+v %q", res, curBuf(core).Text)
	}
}

func TestJsDocContinuationAndSlashClose(t *testing.T) {
	t.Parallel()
	// Moves trailing text after aligned "* " and places cursor after "* ".
	core := editNamedCore("rest.js", "/**\n * hello world\n */\n")
	editPoint(core, 9)
	res := editKey(core, "Enter")
	if !res.OK || curBuf(core).Text != "/**\n * he\n * llo world\n */\n" {
		t.Fatalf("JsDoc continuation text=%q res=%+v", curBuf(core).Text, res)
	}
	if curBuf(core).Point != 13 {
		t.Fatalf("JsDoc continuation point=%d want 13", curBuf(core).Point)
	}
	// First line opening alignment under the '*' of "/**".
	core = editNamedCore("open.js", "  /**")
	editPoint(core, len("  /**"))
	editKey(core, "Enter")
	if curBuf(core).Text != "  /**\n   * " {
		t.Fatalf("JsDoc opening continuation text=%q", curBuf(core).Text)
	}
	// Closing token falls through to normal newline+indent.
	core = editNamedCore("close.js", "/**\n * hi\n */")
	editPoint(core, len("/**\n * hi\n */"))
	editKey(core, "Enter")
	if curBuf(core).Text != "/**\n * hi\n */\n " {
		t.Fatalf("JsDoc closing Enter fell through wrong text=%q", curBuf(core).Text)
	}
	// Regular /* block (not /**) is not continued.
	core = editNamedCore("plain.js", "/*\n * hi\n */")
	editPoint(core, len("/*\n * hi"))
	editKey(core, "Enter")
	if curBuf(core).Text != "/*\n * hi\n \n */" {
		t.Fatalf("regular block comment Enter text=%q", curBuf(core).Text)
	}
	// "/" key/type replaces the trailing space on an indentation + "* " line.
	for _, viaType := range []bool{false, true} {
		core = editNamedCore("doc.js", "/**\n * hi\n * ")
		editPoint(core, len("/**\n * hi\n * "))
		if viaType {
			res = applyTypeText(core, "/")
		} else {
			res = editKey(core, "/")
		}
		if !res.OK || res.Command != "insert /" || curBuf(core).Text != "/**\n * hi\n */" {
			t.Fatalf("slash close viaType=%v res=%+v text=%q", viaType, res, curBuf(core).Text)
		}
	}
	// Guard line already contains */: slash inserts normally.
	core = editNamedCore("done.js", "/**\n * hi\n */")
	editPoint(core, len("/**\n * hi\n */"))
	res = editKey(core, "/")
	if !res.OK || res.Command != "insert /" || curBuf(core).Text != "/**\n * hi\n *//" {
		t.Fatalf("slash guarded insert res=%+v text=%q", res, curBuf(core).Text)
	}
	// Non-matching line or non-JsDoc block: slash inserts normally.
	core = editNamedCore("x.js", "code * ")
	editPoint(core, len("code * "))
	res = editKey(core, "/")
	if !res.OK || curBuf(core).Text != "code * /" {
		t.Fatalf("non-JsDoc slash text=%q", curBuf(core).Text)
	}
	// Continuation is language-gated: .txt falls through.
	core = editNamedCore("notes.txt", "/**\n * hi")
	editPoint(core, len("/**\n * hi"))
	editKey(core, "Enter")
	if curBuf(core).Text != "/**\n * hi\n " {
		t.Fatalf("txt JsDoc continuation text=%q", curBuf(core).Text)
	}
	// CSS Go C TS support JsDoc continuation/slash.
	for _, name := range []string{"s.css", "s.go", "s.c", "s.ts"} {
		core = editNamedCore(name, "/**\n * hi")
		editPoint(core, len("/**\n * hi"))
		editKey(core, "Enter")
		if curBuf(core).Text != "/**\n * hi\n * " {
			t.Fatalf("%s JsDoc continuation text=%q", name, curBuf(core).Text)
		}
	}
}

func TestSelfInsertAndIndentAndServiceSafety(t *testing.T) {
	t.Parallel()
	// Closing brace on a whitespace-only line reindents to its opener's line.
	core := editNamedCore("nested.css", ".a {\n  .b {\n      \n  }\n}\n")
	editPoint(core, len(".a {\n  .b {\n      "))
	res := editKey(core, "}")
	if !res.OK || res.Command != "self insert and indent" || curBuf(core).Text != ".a {\n  .b {\n  }\n  }\n}\n" {
		t.Fatalf("CSS self-insert text=%q res=%+v", curBuf(core).Text, res)
	}
	if curBuf(core).Point != len(".a {\n  .b {\n  }") || !curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("CSS self-insert point/undo %+v", curBuf(core))
	}
	// TYPE event path routes } in JS/Go/C/CSS/TS but plain inserts in .txt.
	core = editNamedCore("type.js", "if (x) {\n    \n}")
	editPoint(core, len("if (x) {\n    "))
	res = applyTypeText(core, "}")
	if !res.OK || res.Command != "self insert and indent" || curBuf(core).Text != "if (x) {\n}\n}" {
		t.Fatalf("type } mismatch text=%q res=%+v", curBuf(core).Text, res)
	}
	for _, name := range []string{"a.js", "a.ts", "a.c", "a.cpp", "a.go", "a.css"} {
		core = editNamedCore(name, "{\n    ")
		editPoint(core, len("{\n    "))
		res = editKey(core, "}")
		if !res.OK || res.Command != "self insert and indent" || curBuf(core).Text != "{\n}" {
			t.Fatalf("%s } routing text=%q res=%+v", name, curBuf(core).Text, res)
		}
	}
	core = editNamedCore("plain.txt", "  ")
	editPoint(core, 2)
	res = editKey(core, "}")
	if !res.OK || res.Command != "insert" || curBuf(core).Text != "  }" {
		t.Fatalf("txt } should plain insert text=%q res=%+v", curBuf(core).Text, res)
	}
	core = editNamedCore("plain.txt", "  ")
	editPoint(core, 2)
	res = editCommand(core, "self insert and indent", "}")
	if !res.OK || res.Command != "self insert and indent" || curBuf(core).Text != "  }" {
		t.Fatalf("explicit self-insert txt text=%q res=%+v", curBuf(core).Text, res)
	}
	core = editNamedCore("a.js", "x")
	res = editCommand(core, "self insert and indent", "a\nb")
	if res.OK || curBuf(core).Text != "x" {
		t.Fatalf("multi-line self insert accepted: res=%+v text=%q", res, curBuf(core).Text)
	}
	// Self-insert undo/redo and mark mapping stay one step.
	core = editNamedCore("u.js", "{\n    \n}")
	editPoint(core, len("{\n    "))
	editKey(core, "}")
	mustEditOK(t, core, editCommand(core, "undo"), "undo self insert")
	if curBuf(core).Text != "{\n    \n}" || curBuf(core).Modified {
		t.Fatalf("undo self insert state %+v", curBuf(core))
	}
	mustEditOK(t, core, editCommand(core, "redo"), "redo self insert")
	if curBuf(core).Text != "{\n}\n}" {
		t.Fatalf("redo self insert text=%q", curBuf(core).Text)
	}
	// No buffer failures.
	empty := sliceNew("")
	for _, cmd := range []string{
		"new line", "new line and indent", "insert /", "self insert and indent",
		"open line",
	} {
		res = editCommand(empty, cmd)
		if res.OK || !strings.Contains(res.Error, "open buffer") {
			t.Fatalf("%s no buffer response=%+v", cmd, res)
		}
	}
	for _, key := range []string{"Enter", "C-j", "A-j", "/", "}", "C-x o"} {
		res = editKey(empty, key)
		if res.OK || !strings.Contains(res.Error, "open buffer") {
			t.Fatalf("%s no buffer response=%+v", key, res)
		}
	}
	// Service read-only/Dir/Code safety and role denial.
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "code.js"), []byte("if (x) {\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"code.js"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"p","op":"apply","event":["command","set-point","8"],"base_seq":`+jsonIntString(svc.seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"nl","op":"apply","event":["key","Enter"],"base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || curBuf(svc.core).Text != "if (x) {\n  \n" {
		t.Fatalf("service Enter failed: %v text=%q", r, curBuf(svc.core).Text)
	}
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ty","op":"apply","event":["type","}"],"base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || curBuf(svc.core).Text != "if (x) {\n}\n" {
		t.Fatalf("service type } failed: %v text=%q", r, curBuf(svc.core).Text)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	seq = svc.seq
	dirText := curBuf(svc.core).Text
	for _, ev := range []string{
		`["command","new line"]`,
		`["command","new line and indent"]`,
		`["command","insert /"]`,
		`["command","self insert and indent"]`,
		`["command","open line"]`,
		`["key","Enter"]`,
		`["key","C-j"]`,
		`["key","C-x o"]`,
	} {
		r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
		if r["ok"] != false || r["code"] != "read_only_view" {
			t.Fatalf("Dir allowed %s: %v", ev, r)
		}
	}
	if svc.seq != seq || curBuf(svc.core).Text != dirText {
		t.Fatalf("Dir rejection mutated seq/text")
	}
	roSvc, roIO := newSaveAsService(t, work, "read-only", false)
	r = saveAsCall(t, roSvc, roIO, `{"v":1,"id":"cmd","op":"apply","event":["command","new line and indent"],"base_seq":0}`)
	if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
		t.Fatalf("read-only apply response=%v seq=%d", r, roSvc.seq)
	}
}
