package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompleteBasicSameLineBeforeAndAfter(t *testing.T) {
	t.Parallel()
	// Current line before point is searched nearest-backwards; suffix only.
	core := newEditCore("foobar foo\nfoo")
	editPoint(core, len("foobar foo\nfoo"))
	res := editKey(core, "A-/")
	if !res.OK || res.Command != "complete" {
		t.Fatalf("A-/ failed: %+v", res)
	}
	b := curBuf(core)
	if b.Text != "foobar foo\nfoobar" || b.Point != len("foobar foo\nfoobar") ||
		!b.Modified || len(b.Undo) != 1 {
		t.Fatalf("A-/ basic state mismatch: text=%q point=%d mod=%v undo=%d",
			b.Text, b.Point, b.Modified, len(b.Undo))
	}

	// Same-line candidate after point when nothing before matches.
	core = newEditCore("foo foobar")
	editPoint(core, 3)
	res = editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "foobar foobar" || curBuf(core).Point != 6 {
		t.Fatalf("A-/ after candidate mismatch: ok=%v text=%q point=%d",
			res.OK, curBuf(core).Text, curBuf(core).Point)
	}

	// Command equivalence and idempotent key/command state.
	byCmd := newEditCore("foobar foo\nfoo")
	editPoint(byCmd, len("foobar foo\nfoo"))
	rc := editCommand(byCmd, "complete")
	if !rc.OK || curBuf(byCmd).Text != b.Text || curBuf(byCmd).Point != b.Point ||
		byCmd.Echo != core.Echo {
		t.Fatalf("complete command diverged: res=%+v text=%q point=%d",
			rc, curBuf(byCmd).Text, curBuf(byCmd).Point)
	}
}

func TestCompleteCyclingDuplicatesExhaustionNoMutation(t *testing.T) {
	t.Parallel()
	core := newEditCore("foo foobar foobaz\nfoo")
	editPoint(core, len("foo foobar foobaz\nfoo"))
	res := editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "foo foobar foobaz\nfoobaz" {
		t.Fatalf("first complete nearest-backwards mismatch: ok=%v text=%q",
			res.OK, curBuf(core).Text)
	}
	if len(curBuf(core).Undo) != 1 || !curBuf(core).Modified {
		t.Fatalf("first complete undo/modified mismatch: %+v", curBuf(core))
	}
	// Second press replaces the previous suffix with the next unique candidate.
	res = editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "foo foobar foobaz\nfoobar" ||
		curBuf(core).Point != len("foo foobar foobaz\nfoobar") {
		t.Fatalf("second complete cycle mismatch: ok=%v text=%q point=%d",
			res.OK, curBuf(core).Text, curBuf(core).Point)
	}
	if len(curBuf(core).Undo) != 2 {
		t.Fatalf("cycle undo snapshots=%d want 2", len(curBuf(core).Undo))
	}
	// Third press exhausts candidates: echo That's all, no mutation, state reset.
	before := curBuf(core).Text
	point := curBuf(core).Point
	undo := len(curBuf(core).Undo)
	res = editKey(core, "A-/")
	if !res.OK || core.Echo != "That's all" ||
		curBuf(core).Text != before || curBuf(core).Point != point ||
		len(curBuf(core).Undo) != undo || core.CompleteActive {
		t.Fatalf("exhaustion mismatch: res=%+v echo=%q text=%q point=%d undo=%d active=%v",
			res, core.Echo, curBuf(core).Text, curBuf(core).Point,
			len(curBuf(core).Undo), core.CompleteActive)
	}
	// Since state reset, a fresh complete treats the expanded word as prefix.
	res = editKey(core, "A-/")
	if !res.OK || core.Echo == "" && curBuf(core).Text == before {
		t.Fatalf("post-exhaustion fresh complete should report no candidates: %+v", res)
	}
	if core.Echo != "That's all" || curBuf(core).Text != before {
		t.Fatalf("post-exhaustion fresh complete unexpected: echo=%q text=%q",
			core.Echo, curBuf(core).Text)
	}
	// Undo steps undo each accepted completion/cycle insertion.
	editCommand(core, "undo")
	editCommand(core, "undo")
	if curBuf(core).Text != "foo foobar foobaz\nfoo" || curBuf(core).Modified {
		t.Fatalf("undo completions mismatch: text=%q mod=%v",
			curBuf(core).Text, curBuf(core).Modified)
	}
	// Redo fragment, then C-x C-r still redoes (existing alias).
	editCommand(core, "redo")
	if curBuf(core).Text != "foo foobar foobaz\nfoobaz" {
		t.Fatalf("redo completion mismatch: %q", curBuf(core).Text)
	}
	core2 := newEditCore("abc\n")
	editKey(core2, "A-d")
	editKey(core2, "C-x u")
	if curBuf(core2).Text != "abc\n" {
		t.Fatalf("undo setup mismatch: %q", curBuf(core2).Text)
	}
	editKey(core2, "C-x C-r")
	if curBuf(core2).Text != "\n" || !curBuf(core2).Modified {
		t.Fatalf("C-x C-r redo regression: text=%q mod=%v",
			curBuf(core2).Text, curBuf(core2).Modified)
	}
}

func TestCompleteWordEmptyAndPointEdges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text string
		pos  int
	}{
		{"abc\n", 0}, {"hello\n", len("hello ")}, {"   \n", 3},
		{"hello world\n", 6}, {"\n", 0}, {"", 0},
	} {
		core := newEditCore(tc.text)
		editPoint(core, tc.pos)
		res := editKey(core, "A-/")
		if !res.OK || core.Echo != "word empty" ||
			curBuf(core).Text != tc.text || curBuf(core).Point != tc.pos ||
			curBuf(core).Modified || len(curBuf(core).Undo) != 0 ||
			res.Diffs != nil && func() bool {
				for _, d := range res.Diffs {
					if d.Key != "echo" {
						return true
					}
				}
				return false
			}() {
			t.Fatalf("word empty mismatch text=%q pos=%d res=%+v echo=%q buf=%+v",
				tc.text, tc.pos, res, core.Echo, curBuf(core))
		}
	}
	// UTF-8 word extraction and suffix insertion byte-exact.
	core := newEditCore("αβγδ αβ\nαβ")
	editPoint(core, len("αβγδ αβ\nαβ"))
	res := editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "αβγδ αβ\nαβγδ" ||
		curBuf(core).Point != len("αβγδ αβ\nαβγδ") ||
		!utf8.ValidString(curBuf(core).Text) {
		t.Fatalf("UTF-8 completion mismatch: ok=%v text=%q point=%d",
			res.OK, curBuf(core).Text, curBuf(core).Point)
	}
	// NUL/control hazards do not match across barriers.
	core = newEditCore("foo\x00bar foo\nfoo")
	editPoint(core, len("foo\x00bar foo\nfoo"))
	res = editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "foo\x00bar foo\nfoo" ||
		core.Echo != "That's all" {
		t.Fatalf("NUL hazard completion mismatch: ok=%v echo=%q text=%q",
			res.OK, core.Echo, curBuf(core).Text)
	}
}

func TestCompleteOtherBufferStableOrderAndReset(t *testing.T) {
	t.Parallel()
	core := sliceNew("")
	createBuffer(core, "a.txt", "prefOne pref\n")
	createBuffer(core, "b.txt", "prefTwo pref\n")
	createBuffer(core, "c.txt", "pref\n")
	core.Current = 2
	curBuf(core).Point = len("pref")
	// Other buffers are searched in stable buffer order (a then b), not current.
	res := editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "prefOne\n" || curBuf(core).Point != 7 {
		t.Fatalf("other-buffer first candidate mismatch: ok=%v text=%q point=%d",
			res.OK, curBuf(core).Text, curBuf(core).Point)
	}
	res = editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "prefTwo\n" {
		t.Fatalf("other-buffer second candidate mismatch: ok=%v text=%q",
			res.OK, curBuf(core).Text)
	}
	// Any other key/command resets the cycle: move point then complete fresh.
	editKey(core, "C-b")
	editKey(core, "C-f")
	// After reset, the expanded word is now "prefTwo"; delete suffix back to pref
	// via undo so fresh completion starts again at pref.
	editCommand(core, "undo")
	editCommand(core, "undo")
	if curBuf(core).Text != "pref\n" {
		t.Fatalf("undo reset setup mismatch: %q", curBuf(core).Text)
	}
	curBuf(core).Point = len("pref")
	res = editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "prefOne\n" {
		t.Fatalf("reset completion mismatch: ok=%v text=%q",
			res.OK, curBuf(core).Text)
	}
	// Switching buffer via open resets state.
	core2 := newEditCore("foo foobar\nfoo")
	editPoint(core2, len("foo foobar\nfoo"))
	editKey(core2, "A-/")
	if curBuf(core2).Text != "foo foobar\nfoobar" {
		t.Fatalf("setup completion mismatch: %q", curBuf(core2).Text)
	}
	createBuffer(core2, "other.txt", "foo foobaz\nfoo")
	core2.Current = len(core2.Buffers) - 1
	curBuf(core2).Point = len(curBuf(core2).Text)
	res = editKey(core2, "A-/")
	if !res.OK || curBuf(core2).Text != "foo foobaz\nfoobaz" {
		t.Fatalf("buffer-switch fresh completion mismatch: ok=%v text=%q",
			res.OK, curBuf(core2).Text)
	}
	// Switching back to the original buffer must not resume the old cycle.
	core2.Current = 0
	res = editKey(core2, "A-/")
	if !res.OK || curBuf(core2).Text != "foo foobar\nfoobar" ||
		curBuf(core2).Point != len("foo foobar\nfoobar") {
		t.Fatalf("buffer-switch-back fresh completion mismatch: ok=%v text=%q point=%d",
			res.OK, curBuf(core2).Text, curBuf(core2).Point)
	}
}

func TestCompleteUndoMarkDirtyAndSizeBounds(t *testing.T) {
	t.Parallel()
	core := newEditCore("foobar foo\nfoo")
	editPoint(core, 0)
	editCommand(core, "set-mark")
	editPoint(core, len(curBuf(core).Text))
	// Mark at 0 stays at 0 through insertion at end.
	res := editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "foobar foo\nfoobar" ||
		curBuf(core).Mark != 0 || curBuf(core).Point != len(curBuf(core).Text) ||
		!curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("undo/mark/dirty mismatch res=%+v buf=%+v", res, curBuf(core))
	}
	// Mark after insertion anchor shifts by inserted suffix length.
	core = newEditCore("foobar foo\nfoo")
	editPoint(core, len("foobar foo\nfoo"))
	editCommand(core, "set-mark")
	curBuf(core).HasMark = true
	curBuf(core).Mark = len(curBuf(core).Text)
	// Mark at point stays before insertion (mapOffsetReplace off<=start).
	res = editKey(core, "A-/")
	if !res.OK || curBuf(core).Mark != len("foobar foo\nfoo") {
		t.Fatalf("mark at point mapping mismatch mark=%d text=%q",
			curBuf(core).Mark, curBuf(core).Text)
	}
	// Undo restores text/point/mark/modified.
	editCommand(core, "undo")
	if b := curBuf(core); b.Text != "foobar foo\nfoo" ||
		b.Point != len("foobar foo\nfoo") || b.Modified || !b.HasMark ||
		b.Mark != len("foobar foo\nfoo") {
		t.Fatalf("undo completion mismatch: %+v", b)
	}
	// No buffer failures consistent with edit commands.
	for _, fn := range []func() SliceResult{
		func() SliceResult { return editKey(sliceNew(""), "A-/") },
		func() SliceResult { return editCommand(sliceNew(""), "complete") },
	} {
		empty := sliceNew("")
		_ = empty
		res := fn()
		if res.OK || !strings.Contains(res.Error, "open buffer") {
			t.Fatalf("no-buffer complete response=%+v", res)
		}
	}
	// Oversized current buffer rejects closed with no mutation.
	core = newEditCore(strings.Repeat("x", editMaxBytes+1))
	res = editKey(core, "A-/")
	if res.OK || !strings.Contains(res.Error, "too large") ||
		len(curBuf(core).Text) != editMaxBytes+1 || curBuf(core).Modified {
		t.Fatalf("oversized complete not rejected cleanly: %+v", res)
	}
}

func TestCompleteServiceGatingAndRevisions(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name     string
		windowed bool
	}{{"legacy", false}, {"windowed", true}} {
		t.Run(mode.name, func(t *testing.T) {
			work := t.TempDir()
			content := "foobar foo\nfoo"
			if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newSaveAsService(t, work, "edit", mode.windowed)
			r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
			if r["ok"] != true {
				t.Fatalf("open failed: %v", r)
			}
			seq := svc.seq
			saveAsCall(t, svc, ioc, `{"v":1,"id":"p","op":"apply","event":["command","set-point","`+itoa10(len(content))+`"],"base_seq":`+jsonIntString(seq)+`}`)
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"c","op":"apply","event":["key","A-/"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "foobar foo\nfoobar" {
				t.Fatalf("service A-/ failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			if !svc.core.CompleteActive {
				t.Fatal("service completion state not active")
			}
			// Undo clears runtime completion state and restores exact content.
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"u","op":"apply","event":["command","undo"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != content ||
				svc.core.CompleteActive {
				t.Fatalf("service undo completion mismatch: %v text=%q active=%v",
					r, curBuf(svc.core).Text, svc.core.CompleteActive)
			}
			// Dir/Code focus and read-only deny with no mutation/seq bump.
			if r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`); r["ok"] != true {
				t.Fatalf("open-dir failed: %v", r)
			}
			seq = svc.seq
			text := curBuf(svc.core).Text
			for _, ev := range []string{
				`["key","A-/"]`, `["command","complete"]`,
			} {
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != seq {
					t.Fatalf("Dir allowed %s: %v seq=%d", ev, r, svc.seq)
				}
			}
			if curBuf(svc.core).Text != text {
				t.Fatalf("Dir rejection mutated text: %q", curBuf(svc.core).Text)
			}
		})
	}
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("foobar foo\nfoo"), 0666); err != nil {
		t.Fatal(err)
	}
	roSvc, roIO := newSaveAsService(t, work, "read-only", false)
	for _, ev := range []string{`["key","A-/"]`, `["command","complete"]`} {
		r := saveAsCall(t, roSvc, roIO, `{"v":1,"id":"ro","op":"apply","event":`+ev+`,"base_seq":0}`)
		if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
			t.Fatalf("read-only allowed %s: %v seq=%d", ev, r, roSvc.seq)
		}
	}
}

func TestCompleteDuplicateSuffixSkip(t *testing.T) {
	t.Parallel()
	core := newEditCore("foo fooBar fooBar\nfoo")
	editPoint(core, len("foo fooBar fooBar\nfoo"))
	res := editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "foo fooBar fooBar\nfooBar" {
		t.Fatalf("duplicate-suffix first complete mismatch: ok=%v text=%q",
			res.OK, curBuf(core).Text)
	}
	before := curBuf(core).Text
	point := curBuf(core).Point
	undo := len(curBuf(core).Undo)
	res = editKey(core, "A-/")
	if !res.OK || core.Echo != "That's all" || curBuf(core).Text != before ||
		curBuf(core).Point != point || len(curBuf(core).Undo) != undo {
		t.Fatalf("duplicate-suffix skip/exhaustion mismatch: ok=%v echo=%q text=%q undo=%d",
			res.OK, core.Echo, curBuf(core).Text, len(curBuf(core).Undo))
	}
}

func TestCompleteSuccessClearsStaleEcho(t *testing.T) {
	t.Parallel()
	core := newEditCore("foobar foo\nfoo")
	editPoint(core, len("foobar foo\nfoo"))
	seed := &SliceResult{OK: true}
	echoSet(core, "Saved", seed)
	if core.Echo != "Saved" {
		t.Fatalf("echo seed failed: %q", core.Echo)
	}
	res := editKey(core, "A-/")
	if !res.OK || curBuf(core).Text != "foobar foo\nfoobar" {
		t.Fatalf("complete with stale echo failed: ok=%v text=%q echo=%q",
			res.OK, curBuf(core).Text, core.Echo)
	}
	if core.Echo != "" {
		t.Fatalf("successful completion kept stale echo: %q", core.Echo)
	}
	found := false
	for _, d := range res.Diffs {
		if d.Key == "echo" && d.Old.Kind == ValueString && d.Old.S == "Saved" &&
			d.New.Kind == ValueString && d.New.S == "" {
			found = true
		}
	}
	if found == false {
		t.Fatalf("successful completion missing echo clear diff: %+v", res.Diffs)
	}
}
