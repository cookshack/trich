package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func overwriteEditableSurface(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	views, _ := v["views"].([]any)
	for _, raw := range views {
		item, _ := raw.(map[string]any)
		if item != nil && item["kind"] == "editable" {
			return item
		}
	}
	t.Fatalf("view has no editable surface: %v", v)
	return nil
}

func TestToggleOverwriteCommandKeyAndSafety(t *testing.T) {
	t.Parallel()
	core := newEditCore("abc\n")
	editPoint(core, 1)
	before := curBuf(core).Text

	res := editKey(core, "Insert")
	b := curBuf(core)
	if !res.OK || res.Command != "toggle overwrite" || !b.Overwrite {
		t.Fatalf("Insert toggle mismatch res=%+v buf=%+v", res, b)
	}
	if b.Text != before || b.Point != 1 || b.Modified || len(b.Undo) != 0 || b.HasMark {
		t.Fatalf("toggle mutated buffer outside mode: %+v", b)
	}
	foundMode := false
	for _, e := range res.Effects {
		if e.Name == "overwrite-mode" && len(e.Args) == 2 &&
			e.Args[0].S == b.Name && e.Args[1].I == 1 {
			foundMode = true
		}
	}
	foundDiff := false
	for _, d := range res.Diffs {
		if d.Key == "buffer."+b.Name+".overwrite" && d.Old.I == 0 && d.New.I == 1 {
			foundDiff = true
		}
	}
	if !foundMode || !foundDiff {
		t.Fatalf("toggle metadata missing effects=%+v diffs=%+v", res.Effects, res.Diffs)
	}

	// Command toggles back without touching text/point/mark/undo/modified.
	mustEditOK(t, core, editCommand(core, "set-point", "1"), "set point")
	editKey(core, "C-space")
	res = editCommand(core, "toggle overwrite")
	b = curBuf(core)
	if !res.OK || res.Command != "toggle overwrite" || b.Overwrite {
		t.Fatalf("command toggle mismatch res=%+v buf=%+v", res, b)
	}
	if b.Text != before || b.Point != 1 || !b.HasMark || b.Mark != 1 ||
		b.Modified || len(b.Undo) != 0 {
		t.Fatalf("command toggle mutated buffer: %+v", b)
	}

	// No open buffer is a structured failure with no state mutation.
	empty := sliceNew("")
	if res = editCommand(empty, "toggle overwrite"); res.OK ||
		!strings.Contains(res.Error, "open buffer") {
		t.Fatalf("no-buffer command response=%+v", res)
	}
	if res = editKey(empty, "Insert"); res.OK ||
		!strings.Contains(res.Error, "open buffer") {
		t.Fatalf("no-buffer Insert response=%+v", res)
	}
	if len(empty.Buffers) != 0 || empty.Quit {
		t.Fatalf("no-buffer toggle mutated core: %+v", empty)
	}
}

func TestOverwriteTypingKeyTypeEOLUndoGrouping(t *testing.T) {
	t.Parallel()
	core := newEditCore("abcdef\n")
	editPoint(core, 0)
	editKey(core, "Insert")

	// Single printable key overwrites one logical character.
	res := editKey(core, "X")
	b := curBuf(core)
	if !res.OK || res.Command != "insert" || b.Text != "Xbcdef\n" || b.Point != 1 ||
		!b.Modified || len(b.Undo) != 1 {
		t.Fatalf("key overwrite mismatch res=%+v buf=%+v", res, b)
	}

	// Multi-character type event replaces one character per typed character
	// and is one undo step.
	res = applyTypeText(core, "YZ")
	b = curBuf(core)
	if !res.OK || b.Text != "XYZdef\n" || b.Point != 3 || len(b.Undo) != 2 {
		t.Fatalf("type overwrite mismatch res=%+v buf=%+v", res, b)
	}

	// Remaining input past EOL inserts without consuming the newline.
	res = applyTypeText(core, "12345")
	b = curBuf(core)
	if !res.OK || b.Text != "XYZ12345\n" || b.Point != 8 || len(b.Undo) != 3 {
		t.Fatalf("EOL fallback mismatch res=%+v buf=%+v", res, b)
	}
	if !strings.HasSuffix(b.Text, "\n") {
		t.Fatalf("overwrite consumed newline: %q", b.Text)
	}

	// Undo/redo restore text/point/modified exactly; overwrite mode stays on.
	mustEditOK(t, core, editCommand(core, "undo"), "undo EOL")
	b = curBuf(core)
	if b.Text != "XYZdef\n" || b.Point != 3 || !b.Overwrite || !b.Modified {
		t.Fatalf("undo EOL state=%+v", b)
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo type")
	b = curBuf(core)
	if b.Text != "Xbcdef\n" || b.Point != 1 || !b.Overwrite || len(b.Undo) != 1 {
		t.Fatalf("undo type state=%+v", b)
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo key")
	b = curBuf(core)
	if b.Text != "abcdef\n" || b.Point != 0 || b.Modified || len(b.Undo) != 0 || !b.Overwrite {
		t.Fatalf("undo key state=%+v", b)
	}
	mustEditOK(t, core, editCommand(core, "redo"), "redo key")
	if curBuf(core).Text != "Xbcdef\n" || curBuf(core).Point != 1 {
		t.Fatalf("redo key state=%+v", curBuf(core))
	}

	// Single key at EOL inserts before newline; insert/insert-tab commands use
	// the same overwrite path.
	core = newEditCore("ab\ncd\n")
	editPoint(core, 2)
	editCommand(core, "toggle overwrite")
	editKey(core, "X")
	if curBuf(core).Text != "abX\ncd\n" || curBuf(core).Point != 3 {
		t.Fatalf("EOL key insert state=%+v", curBuf(core))
	}
	core = newEditCore("abc")
	editPoint(core, 1)
	editCommand(core, "toggle overwrite")
	res = editCommand(core, "insert-tab")
	if !res.OK || curBuf(core).Text != "a\tc" || curBuf(core).Point != 2 {
		t.Fatalf("insert-tab overwrite res=%+v text=%q", res, curBuf(core).Text)
	}
	res = editCommand(core, "insert", "Q")
	if !res.OK || curBuf(core).Text != "a\tQ" || curBuf(core).Point != 3 {
		t.Fatalf("insert command overwrite res=%+v text=%q", res, curBuf(core).Text)
	}
}

func TestOverwriteUTF8TabsCRLFMarkSelectionNoop(t *testing.T) {
	t.Parallel()
	// UTF-8 replacement is per code point, not per byte.
	core := newEditCore("αβγ\n")
	editPoint(core, 0)
	editCommand(core, "toggle overwrite")
	editKey(core, "x")
	if curBuf(core).Text != "xβγ\n" || curBuf(core).Point != 1 {
		t.Fatalf("UTF-8 ascii overwrite text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	applyTypeText(core, "é")
	if curBuf(core).Text != "xéγ\n" || curBuf(core).Point != 3 {
		t.Fatalf("UTF-8 é overwrite text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	applyTypeText(core, "😀")
	if curBuf(core).Text != "xé😀\n" || curBuf(core).Point != 7 {
		t.Fatalf("UTF-8 emoji overwrite text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	core = newEditCore("éa")
	editPoint(core, 0)
	editCommand(core, "toggle overwrite")
	applyTypeText(core, "z")
	if curBuf(core).Text != "za" || curBuf(core).Point != 1 {
		t.Fatalf("ascii over UTF-8 text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Tabs are one logical character and overwrite cleanly.
	core = newEditCore("a\tb\n")
	editPoint(core, 1)
	editCommand(core, "toggle overwrite")
	editKey(core, "X")
	if curBuf(core).Text != "aXb\n" || curBuf(core).Point != 2 {
		t.Fatalf("tab overwrite text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// CRLF line terminators are preserved; EOL fallback inserts before CRLF.
	core = newEditCore("ab\r\ncd\r\n")
	editPoint(core, 1)
	editCommand(core, "toggle overwrite")
	applyTypeText(core, "Y")
	if curBuf(core).Text != "aY\r\ncd\r\n" || curBuf(core).Point != 2 {
		t.Fatalf("CRLF mid overwrite text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}
	applyTypeText(core, "12")
	if curBuf(core).Text != "aY12\r\ncd\r\n" || curBuf(core).Point != 4 {
		t.Fatalf("CRLF EOL overwrite text=%q point=%d", curBuf(core).Text, curBuf(core).Point)
	}

	// Inactive persistent mark maps through a replaced range.
	core = newEditCore("abcdef")
	editPoint(core, 2)
	editCommand(core, "toggle overwrite")
	curBuf(core).HasMark = true
	curBuf(core).Mark = 5
	curBuf(core).MarkActive = false
	applyTypeText(core, "XY")
	b := curBuf(core)
	if b.Text != "abXYef" || b.Point != 4 || !b.HasMark || b.Mark != 5 || b.MarkActive {
		t.Fatalf("inactive mark overwrite state=%+v", b)
	}

	// Active selection replacement (forward and reverse orientation).
	core = newEditCore("hello world\n")
	editPoint(core, 0)
	editCommand(core, "toggle overwrite")
	mustEditOK(t, core, editCommand(core, "set-selection", "0", "5"), "forward selection")
	applyTypeText(core, "X")
	b = curBuf(core)
	if b.Text != "X world\n" || b.Point != 1 || !b.HasMark || b.Mark != 1 {
		t.Fatalf("selection overwrite state=%+v", b)
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo selection overwrite")
	b = curBuf(core)
	if b.Text != "hello world\n" || b.Mark != 0 || b.Point != 5 || b.Modified {
		t.Fatalf("undo selection overwrite state=%+v", b)
	}
	core = newEditCore("hello world\n")
	editPoint(core, 0)
	editCommand(core, "toggle overwrite")
	mustEditOK(t, core, editCommand(core, "set-selection", "6", "2"), "reverse selection")
	applyTypeText(core, "Z")
	b = curBuf(core)
	if b.Text != "heZworld\n" || b.Point != 3 || b.Mark != 3 {
		t.Fatalf("reverse selection overwrite state=%+v", b)
	}
	core = newEditCore("abc\ndef\n")
	editCommand(core, "toggle overwrite")
	editCommand(core, "select all")
	applyTypeText(core, "Q")
	if curBuf(core).Text != "Q" || curBuf(core).Point != 1 {
		t.Fatalf("select-all overwrite state=%+v", curBuf(core))
	}

	// Overwriting a character with itself is a text no-op (no undo/modified),
	// while point advances past the replaced character.
	core = newEditCore("abc\n")
	editPoint(core, 0)
	editCommand(core, "toggle overwrite")
	res := applyTypeText(core, "a")
	b = curBuf(core)
	if !res.OK || b.Text != "abc\n" || b.Point != 1 || b.Modified || len(b.Undo) != 0 {
		t.Fatalf("same-char overwrite not no-op res=%+v buf=%+v", res, b)
	}
}

func TestOverwriteNewlineAutoIndentPasteAndSelfInsert(t *testing.T) {
	t.Parallel()
	// Enter in overwrite mode inserts newline+indent without overwriting the
	// following character.
	core := editNamedCore("a.txt", "  ab\n")
	editPoint(core, 3)
	editCommand(core, "toggle overwrite")
	editKey(core, "Enter")
	b := curBuf(core)
	if b.Text != "  a\n  b\n" || b.Point != 6 {
		t.Fatalf("overwrite Enter text=%q point=%d", b.Text, b.Point)
	}
	// Selection + Enter still replaces selection in overwrite mode.
	core = editNamedCore("sel.txt", "hello world\n")
	editPoint(core, 0)
	editCommand(core, "toggle overwrite")
	mustEditOK(t, core, editCommand(core, "set-selection", "0", "5"), "enter selection")
	editKey(core, "Enter")
	if curBuf(core).Text != "\nworld\n" || curBuf(core).Point != 1 {
		t.Fatalf("overwrite selection Enter state=%+v", curBuf(core))
	}
	// C-j plain newline keeps CRLF and does not overwrite text.
	core = editNamedCore("crlf.txt", "ab\r\ncd")
	editPoint(core, 1)
	editCommand(core, "toggle overwrite")
	editKey(core, "C-j")
	if curBuf(core).Text != "a\r\nb\r\ncd" {
		t.Fatalf("overwrite C-j CRLF text=%q", curBuf(core).Text)
	}

	// Yank/paste text follows the same per-character overwrite behavior.
	core = newEditCore("abcdef")
	editPoint(core, 1)
	editCommand(core, "toggle overwrite")
	res := editCommand(core, "yank-text", "XY")
	b = curBuf(core)
	if !res.OK || b.Text != "aXYdef" || b.Point != 3 || core.killRingHead() != "XY" {
		t.Fatalf("overwrite paste state=%+v text=%q ring=%q", b, b.Text, core.killRingHead())
	}
	res = editKey(core, "/")
	b = curBuf(core)
	if !res.OK || res.Command != "insert /" || b.Text != "aXY/ef" || b.Point != 4 {
		t.Fatalf("overwrite slash state=%+v text=%q", res, b.Text)
	}
	// Self-insert-and-indent replaces the next logical char then reindents.
	core = editNamedCore("plain.txt", "ab")
	editPoint(core, 0)
	editCommand(core, "toggle overwrite")
	res = editKey(core, "}")
	if !res.OK || curBuf(core).Text != "}b" || curBuf(core).Point != 1 {
		t.Fatalf("overwrite self-insert text=%q res=%+v", curBuf(core).Text, res)
	}
}

func TestOverwriteServiceModesSafetySplitsRestore(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name     string
		windowed bool
	}{{"legacy", false}, {"windowed", true}} {
		t.Run(mode.name, func(t *testing.T) {
			work := t.TempDir()
			if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("abcdef\n"), 0666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(work, "b.txt"), []byte("xyz\n"), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newSaveAsService(t, work, "edit", mode.windowed)
			r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
			if r["ok"] != true {
				t.Fatalf("open a failed: %v", r)
			}
			aView := r["view_id"].(string)
			seq := svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"toggle-a","op":"apply","event":["key","Insert"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || svc.seq != seq+1 || !curBuf(svc.core).Overwrite {
				t.Fatalf("service Insert toggle failed: %v overwrite=%v", r, curBuf(svc.core).Overwrite)
			}
			if bufferOf(r)["overwrite"] != true {
				t.Fatalf("view buffer overwrite metadata missing: %v", bufferOf(r))
			}
			if overwriteEditableSurface(t, viewOf(r))["overwrite"] != true {
				t.Fatalf("surface overwrite metadata missing: %v", overwriteEditableSurface(t, viewOf(r)))
			}
			if curBuf(svc.core).Text != "abcdef\n" || curBuf(svc.core).Modified || len(curBuf(svc.core).Undo) != 0 {
				t.Fatalf("toggle mutated service buffer: %+v", curBuf(svc.core))
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"type-a","op":"apply","event":["type","X"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "Xbcdef\n" || curBuf(svc.core).Point != 1 {
				t.Fatalf("service overwrite type failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			// Buffer isolation: new buffer starts in insert mode and retains own mode.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`)
			if r["ok"] != true || curBuf(svc.core).Overwrite || curBuf(svc.core).Name != "b.txt" {
				t.Fatalf("open b failed: %v overwrite=%v name=%q", r, curBuf(svc.core).Overwrite, curBuf(svc.core).Name)
			}
			if bufferOf(r)["overwrite"] != nil {
				t.Fatalf("insert view unexpectedly carries overwrite: %v", bufferOf(r))
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"type-b","op":"apply","event":["type","Q"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "Qxyz\n" {
				t.Fatalf("insert buffer overwrote text: %v text=%q", r, curBuf(svc.core).Text)
			}
			// Switching back restores per-buffer overwrite state.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"focus-a","op":"focus","view":"`+aView+`"}`)
			if r["ok"] != true || !curBuf(svc.core).Overwrite {
				t.Fatalf("focus a lost overwrite mode: %v overwrite=%v", r, curBuf(svc.core).Overwrite)
			}
			// Splits share the buffer view/mode; toggling in one pane affects it.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"split-a","op":"pane","action":"split","orientation":"vertical","view":"`+aView+`"}`)
			if r["ok"] != true || r["pane"] != "pane-1" || r["focus"] != aView {
				t.Fatalf("split a failed: %v", r)
			}
			panes := svc.vm.allPanes()
			if len(panes) != 2 || panes[0].View != aView || panes[1].View != aView {
				t.Fatalf("split panes did not share view: %+v", panes)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"focus-p0","op":"pane","action":"focus","pane":"pane-0","base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("focus pane0 failed: %v", r)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"toggle-off","op":"apply","event":["command","toggle overwrite"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Overwrite {
				t.Fatalf("command toggle off failed: %v overwrite=%v", r, curBuf(svc.core).Overwrite)
			}
			if bufferOf(r)["overwrite"] != nil {
				t.Fatalf("toggled-off view still reports overwrite: %v", bufferOf(r))
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"focus-p1","op":"pane","action":"focus","pane":"pane-1","base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("focus pane1 failed: %v", r)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"mode-off-type","op":"apply","event":["type","Z"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "XZbcdef\n" {
				t.Fatalf("insert mode after split toggle: %v text=%q", r, curBuf(svc.core).Text)
			}
			// Toggle back on and save bytes; save keeps the transient mode.
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"toggle-on","op":"apply","event":["command","toggle overwrite"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || !curBuf(svc.core).Overwrite {
				t.Fatalf("toggle on failed: %v", r)
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-a","op":"save","base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("save a failed: %v", r)
			}
			got, err := os.ReadFile(filepath.Join(work, "a.txt"))
			if err != nil || string(got) != "XZbcdef\n" {
				t.Fatalf("saved bytes=%q err=%v", string(got), err)
			}
			// Restore does not persist overwrite mode or emit it in the file.
			restorePath := filepath.Join(t.TempDir(), "restore.json")
			svc.restorePath = restorePath
			rsvc, rio := newRestoreAuditService(t, work, "command", "ctx-mode-restore-"+mode.name, restorePath, nil)
			r = restoreAuditReq(t, rsvc, rio, map[string]any{"op": "open-file", "path": "a.txt"})
			if r["ok"] != true {
				t.Fatalf("restore open a failed: %v", r)
			}
			if r = restoreAuditReq(t, rsvc, rio, map[string]any{"op": "apply", "event": []any{"command", "toggle overwrite"}}); r["ok"] != true {
				t.Fatalf("restore toggle failed: %v", r)
			}
			data := saveRestoreAudit(t, rsvc, rio, restorePath)
			if strings.Contains(string(data), `"overwrite"`) {
				t.Fatalf("restore file persisted transient overwrite mode: %s", string(data))
			}
			fresh, _ := newRestoreAuditService(t, work, "command", "ctx-mode-restore-"+mode.name, "", nil)
			if _, err := fresh.loadRestoreIfExists(restorePath); err != nil {
				t.Fatalf("restore load failed: %v", err)
			}
			if len(fresh.core.Buffers) == 0 || curBuf(fresh.core).Overwrite {
				t.Fatalf("restored buffer did not start in insert mode: %+v", fresh.core.Buffers)
			}

			// Dir, Code, and read-only role reject with no mutation.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open-dir","op":"open-dir","path":"."}`)
			if r["ok"] != true {
				t.Fatalf("open-dir failed: %v", r)
			}
			dirText := curBuf(svc.core).Text
			dirOverwrite := curBuf(svc.core).Overwrite
			for _, ev := range []string{
				`["command","toggle overwrite"]`,
				`["key","Insert"]`,
			} {
				seq = svc.seq
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-dir","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != seq {
					t.Fatalf("Dir allowed %s: %v seq=%d", ev, r, svc.seq)
				}
			}
			if curBuf(svc.core).Text != dirText || curBuf(svc.core).Overwrite != dirOverwrite {
				t.Fatalf("Dir rejection mutated state: %+v", curBuf(svc.core))
			}
			ext := svc.vm.newView(viewKindExternal, "code", "Code: overwrite test")
			svc.vm.focus = ext.ID
			seq = svc.seq
			for _, ev := range []string{
				`["command","toggle overwrite"]`,
				`["key","Insert"]`,
			} {
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-code","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != seq {
					t.Fatalf("Code allowed %s: %v seq=%d", ev, r, svc.seq)
				}
			}
		})
	}

	roWork := t.TempDir()
	if err := os.WriteFile(filepath.Join(roWork, "a.txt"), []byte("abc\n"), 0666); err != nil {
		t.Fatal(err)
	}
	roSvc, roIO := newSaveAsService(t, roWork, "read-only", false)
	for _, ev := range []string{
		`["command","toggle overwrite"]`,
		`["key","Insert"]`,
		`["type","X"]`,
	} {
		r := saveAsCall(t, roSvc, roIO, `{"v":1,"id":"ro","op":"apply","event":`+ev+`,"base_seq":0}`)
		if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
			t.Fatalf("read-only allowed %s: %v seq=%d", ev, r, roSvc.seq)
		}
	}
}

func TestOverwriteViewMetadataJSONAndOutputBuffer(t *testing.T) {
	t.Parallel()
	// Direct view JSON encodes overwrite additively only when active.
	core := newEditCore("abc\n")
	legacy := buildViewMode(core, 1, false)
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"overwrite"`) {
		t.Fatalf("default insert view emitted overwrite metadata: %s", raw)
	}
	curBuf(core).Overwrite = true
	windowed := buildViewMode(core, 2, true)
	raw, err = json.Marshal(windowed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"overwrite":true`) {
		t.Fatalf("overwrite view missing metadata: %s", raw)
	}
	// Output buffer snapshot rollback preserves overwrite on failed apply.
	outBuf := &Buffer{Name: "out", Text: "x", Transient: true, Overwrite: true}
	snap := snapshotOutputBuffer(outBuf)
	outBuf.Overwrite = false
	outBuf.Text = "changed"
	restoreOutputBuffer(outBuf, snap)
	if outBuf.Text != "x" || !outBuf.Overwrite {
		t.Fatalf("output restore lost overwrite state: %+v", outBuf)
	}
}
