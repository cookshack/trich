package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSortBufferLinesTrailingEmptyDuplicatesCRLFAndUndo(t *testing.T) {
	t.Parallel()
	core := newEditCore("b\na\n")
	mustEditOK(t, core, editCommand(core, "sort buffer lines"), "sort trailing")
	if curBuf(core).Text != "a\nb\n" {
		t.Fatalf("sort trailing text=%q", curBuf(core).Text)
	}
	if !curBuf(core).Modified || len(curBuf(core).Undo) != 1 {
		t.Fatalf("sort undo/modified undo=%d mod=%v", len(curBuf(core).Undo), curBuf(core).Modified)
	}

	core = newEditCore("b\na")
	mustEditOK(t, core, editCommand(core, "sort buffer lines"), "sort no trailing")
	if curBuf(core).Text != "a\nb" {
		t.Fatalf("sort no-trailing text=%q", curBuf(core).Text)
	}

	// Internal empty lines sort as empty strings and are preserved; trailing
	// newline state stays at the end.
	core = newEditCore("b\n\na\n")
	mustEditOK(t, core, editCommand(core, "sort buffer lines"), "sort empty line")
	if curBuf(core).Text != "\na\nb\n" {
		t.Fatalf("sort empty-line text=%q", curBuf(core).Text)
	}
	core = newEditCore("b\n\na")
	mustEditOK(t, core, editCommand(core, "sort buffer lines"), "sort empty no trailing")
	if curBuf(core).Text != "\na\nb" {
		t.Fatalf("sort empty no-trailing text=%q", curBuf(core).Text)
	}

	// Duplicate lines sort stably with all copies preserved.
	core = newEditCore("b\na\nb\na\n")
	mustEditOK(t, core, editCommand(core, "sort buffer lines"), "sort duplicates")
	if curBuf(core).Text != "a\na\nb\nb\n" {
		t.Fatalf("sort duplicates text=%q", curBuf(core).Text)
	}
	if len(curBuf(core).Undo) != 1 {
		t.Fatalf("sort duplicates undo=%d", len(curBuf(core).Undo))
	}

	// CRLF terminators move with their lines and compare by content (CR
	// excluded), preserving CRLF bytes.
	core = newEditCore("b\r\na\r\n")
	mustEditOK(t, core, editCommand(core, "sort buffer lines"), "sort crlf")
	if curBuf(core).Text != "a\r\nb\r\n" {
		t.Fatalf("sort crlf text=%q", curBuf(core).Text)
	}

	// Empty already-sorted and single-line buffers are no-ops.
	for _, text := range []string{"", "\n", "a\n", "a\nb\n", "same\nsame\n"} {
		core = newEditCore(text)
		res := editCommand(core, "sort buffer lines")
		mustEditOK(t, core, res, "sort noop "+text)
		if curBuf(core).Text != text || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
			t.Fatalf("no-op sort %q mutated: text=%q mod=%v undo=%d",
				text, curBuf(core).Text, curBuf(core).Modified, len(curBuf(core).Undo))
		}
	}

	// Point/mark map with their line identity; reverse sorted point/mark flips
	// orientation naturally. One undo step restores text/point/mark exactly.
	core = newEditCore("c\nb\na\n")
	mustEditOK(t, core, editCommand(core, "set-point", "0"), "mark point")
	mustEditOK(t, core, editCommand(core, "set-mark"), "set mark")
	mustEditOK(t, core, editCommand(core, "set-point", "4"), "point a")
	mustEditOK(t, core, editCommand(core, "sort buffer lines"), "sort mapped")
	b := curBuf(core)
	if b.Text != "a\nb\nc\n" || b.Mark != 4 || b.Point != 0 || !b.HasMark {
		t.Fatalf("sort mapping text=%q mark=%d point=%d hasMark=%v",
			b.Text, b.Mark, b.Point, b.HasMark)
	}
	if len(b.Undo) != 1 {
		t.Fatalf("sort mapping undo=%d", len(b.Undo))
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo sort")
	b = curBuf(core)
	if b.Text != "c\nb\na\n" || b.Mark != 0 || b.Point != 4 || b.Modified {
		t.Fatalf("undo sort text=%q mark=%d point=%d mod=%v",
			b.Text, b.Mark, b.Point, b.Modified)
	}
	mustEditOK(t, core, editCommand(core, "redo"), "redo sort")
	b = curBuf(core)
	if b.Text != "a\nb\nc\n" || b.Mark != 4 || b.Point != 0 || !b.Modified {
		t.Fatalf("redo sort text=%q mark=%d point=%d mod=%v",
			b.Text, b.Mark, b.Point, b.Modified)
	}

	// Oversize buffers fail closed with no mutation/undo.
	big := strings.Repeat("x", editMaxBytes+1)
	core = newEditCore(big)
	res := editCommand(core, "sort buffer lines")
	if res.OK || curBuf(core).Text != big || curBuf(core).Modified ||
		len(curBuf(core).Undo) != 0 {
		t.Fatalf("oversize sort accepted or mutated: ok=%v err=%s", res.OK, res.Error)
	}

	// No open buffer is a structured failure.
	core = sliceNew("")
	res = editCommand(core, "sort lines")
	if res.OK || !strings.Contains(res.Error, "open buffer") {
		t.Fatalf("no-buffer sort response=%+v", res)
	}
}

func TestSortLinesRegionOrientationFallbackAndUndo(t *testing.T) {
	t.Parallel()
	// Region [2,8) covers complete lines c/b/a plus trailing newline inside
	// the region; trailing newline stays at the region end.
	core := newEditCore("z\nc\nb\na\ny\n")
	mustEditOK(t, core, editCommand(core, "set-point", "2"), "mark c")
	mustEditOK(t, core, editCommand(core, "set-mark"), "set mark c")
	mustEditOK(t, core, editCommand(core, "set-point", "8"), "point y")
	mustEditOK(t, core, editCommand(core, "sort lines"), "sort region")
	b := curBuf(core)
	if b.Text != "z\na\nb\nc\ny\n" {
		t.Fatalf("sort region text=%q", b.Text)
	}
	if b.Mark != 6 || b.Point != 8 {
		t.Fatalf("sort region mark=%d point=%d want 6/8", b.Mark, b.Point)
	}
	if len(b.Undo) != 1 || !b.Modified {
		t.Fatalf("sort region undo=%d mod=%v", len(b.Undo), b.Modified)
	}
	mustEditOK(t, core, editCommand(core, "undo"), "undo region sort")
	b = curBuf(core)
	if b.Text != "z\nc\nb\na\ny\n" || b.Mark != 2 || b.Point != 8 || b.Modified {
		t.Fatalf("undo region text=%q mark=%d point=%d mod=%v",
			b.Text, b.Mark, b.Point, b.Modified)
	}
	mustEditOK(t, core, editCommand(core, "redo"), "redo region sort")
	if curBuf(core).Text != "z\na\nb\nc\ny\n" {
		t.Fatalf("redo region text=%q", curBuf(core).Text)
	}

	// Reverse mark orientation produces the same sorted region and maps
	// mark/point by line identity.
	core = newEditCore("z\nc\nb\na\ny\n")
	mustEditOK(t, core, editCommand(core, "set-point", "8"), "rev mark")
	mustEditOK(t, core, editCommand(core, "set-mark"), "rev set mark")
	mustEditOK(t, core, editCommand(core, "set-point", "2"), "rev point")
	mustEditOK(t, core, editCommand(core, "sort lines"), "sort reverse region")
	b = curBuf(core)
	if b.Text != "z\na\nb\nc\ny\n" || b.Mark != 8 || b.Point != 6 {
		t.Fatalf("reverse region text=%q mark=%d point=%d",
			b.Text, b.Mark, b.Point)
	}

	// Partial-line region replaces exactly from..to without expanding lines.
	core = newEditCore("zz\nb\na\nyy")
	mustEditOK(t, core, editCommand(core, "set-point", "3"), "partial mark")
	mustEditOK(t, core, editCommand(core, "set-mark"), "partial set mark")
	mustEditOK(t, core, editCommand(core, "set-point", "6"), "partial point")
	mustEditOK(t, core, editCommand(core, "sort lines"), "sort partial region")
	b = curBuf(core)
	if b.Text != "zz\na\nb\nyy" || b.Mark != 5 || b.Point != 4 {
		t.Fatalf("partial region text=%q mark=%d point=%d",
			b.Text, b.Mark, b.Point)
	}

	// Region inside surrounding lines leaves outside lines untouched.
	core = newEditCore("q\nc\nb\na\nr\n")
	mustEditOK(t, core, editCommand(core, "set-point", "2"), "outer mark")
	mustEditOK(t, core, editCommand(core, "set-mark"), "outer set mark")
	mustEditOK(t, core, editCommand(core, "set-point", "8"), "outer point")
	mustEditOK(t, core, editCommand(core, "sort lines"), "sort outer region")
	if curBuf(core).Text != "q\na\nb\nc\nr\n" {
		t.Fatalf("outer region text=%q", curBuf(core).Text)
	}

	// No mark falls back to sorting the whole buffer.
	core = newEditCore("c\nb\na\n")
	mustEditOK(t, core, editCommand(core, "sort lines"), "sort fallback no mark")
	if curBuf(core).Text != "a\nb\nc\n" {
		t.Fatalf("fallback no mark text=%q", curBuf(core).Text)
	}
	if len(curBuf(core).Undo) != 1 {
		t.Fatalf("fallback undo=%d", len(curBuf(core).Undo))
	}

	// Empty region (mark == point) also falls back to the whole buffer.
	core = newEditCore("c\nb\na\n")
	mustEditOK(t, core, editCommand(core, "set-point", "2"), "empty mark pt")
	mustEditOK(t, core, editCommand(core, "set-mark"), "empty mark")
	mustEditOK(t, core, editCommand(core, "sort lines"), "sort fallback empty region")
	b = curBuf(core)
	if b.Text != "a\nb\nc\n" || b.Mark != 2 || b.Point != 2 {
		t.Fatalf("fallback empty region text=%q mark=%d point=%d",
			b.Text, b.Mark, b.Point)
	}

	// No-op region/whole sorted text pushes no undo and leaves modified clear.
	for _, text := range []string{"a\nb\n", "a\nb"} {
		core = newEditCore(text)
		mustEditOK(t, core, editCommand(core, "set-point", "0"), "noop mark")
		mustEditOK(t, core, editCommand(core, "set-mark"), "noop set mark")
		mustEditOK(t, core, editCommand(core, "set-point", "4"), "noop point")
		res := editCommand(core, "sort lines")
		mustEditOK(t, core, res, "noop region "+text)
		if curBuf(core).Text != text || curBuf(core).Modified || len(curBuf(core).Undo) != 0 {
			t.Fatalf("noop region %q mutated: text=%q mod=%v undo=%d",
				text, curBuf(core).Text, curBuf(core).Modified, len(curBuf(core).Undo))
		}
	}
}

func TestSortLinesServiceRolesSurfacesWindowed(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name     string
		windowed bool
	}{{"legacy", false}, {"windowed", true}} {
		t.Run(mode.name, func(t *testing.T) {
			work := t.TempDir()
			content := "z\nc\nb\na\ny\n"
			if err := os.WriteFile(filepath.Join(work, "sort.txt"), []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			svc, ioc := newSaveAsService(t, work, "edit", mode.windowed)
			r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"sort.txt"}`)
			if r["ok"] != true {
				t.Fatalf("open failed: %v", r)
			}
			seq := svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"whole","op":"apply","event":["command","sort buffer lines"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "a\nb\nc\ny\nz\n" {
				t.Fatalf("service sort buffer lines failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			if svc.seq != seq+1 || !curBuf(svc.core).Modified || len(curBuf(svc.core).Undo) == 0 {
				t.Fatalf("service sort mutation seq=%d mod=%v undo=%d",
					svc.seq, curBuf(svc.core).Modified, len(curBuf(svc.core).Undo))
			}
			// Open fresh file for region sort.
			if err := os.WriteFile(filepath.Join(work, "region.txt"), []byte(content), 0666); err != nil {
				t.Fatal(err)
			}
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"open2","op":"open-file","path":"region.txt"}`)
			if r["ok"] != true {
				t.Fatalf("open region failed: %v", r)
			}
			for _, ev := range []string{`["command","set-point",2]`, `["command","set-mark"]`, `["command","set-point",8]`} {
				seq = svc.seq
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sel","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != true {
					t.Fatalf("selection event %s failed: %v", ev, r)
				}
			}
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"region","op":"apply","event":["command","sort lines"],"base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true || curBuf(svc.core).Text != "z\na\nb\nc\ny\n" {
				t.Fatalf("service sort lines region failed: %v text=%q", r, curBuf(svc.core).Text)
			}
			// Save exact sorted bytes.
			seq = svc.seq
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save","op":"save","base_seq":`+jsonIntString(seq)+`}`)
			if r["ok"] != true {
				t.Fatalf("save failed: %v", r)
			}
			got, err := os.ReadFile(filepath.Join(work, "region.txt"))
			if err != nil || string(got) != "z\na\nb\nc\ny\n" {
				t.Fatalf("saved region bytes=%q err=%v", string(got), err)
			}

			// Dir focus rejects both commands with read_only_view, no seq bump.
			r = saveAsCall(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
			if r["ok"] != true {
				t.Fatalf("open-dir failed: %v", r)
			}
			seq = svc.seq
			dirText := curBuf(svc.core).Text
			for _, ev := range []string{
				`["command","sort buffer lines"]`,
				`["command","sort lines"]`,
			} {
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-dir","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" {
					t.Fatalf("Dir allowed %s: %v", ev, r)
				}
			}
			if svc.seq != seq || curBuf(svc.core).Text != dirText {
				t.Fatalf("Dir rejection mutated: seq %d->%d", seq, svc.seq)
			}

			// Code external-stream focus likewise rejects with read_only_view.
			ext := svc.vm.newView(viewKindExternal, "code", "Code: test")
			svc.vm.focus = ext.ID
			seq = svc.seq
			for _, ev := range []string{
				`["command","sort buffer lines"]`,
				`["command","sort lines"]`,
			} {
				r = saveAsCall(t, svc, ioc, `{"v":1,"id":"ro-code","op":"apply","event":`+ev+`,"base_seq":`+jsonIntString(seq)+`}`)
				if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != seq {
					t.Fatalf("Code allowed %s: %v seq %d->%d", ev, r, seq, svc.seq)
				}
			}
		})
	}

	// Read-only role is denied at the apply capability check.
	roWork := t.TempDir()
	if err := os.WriteFile(filepath.Join(roWork, "a.txt"), []byte("b\na\n"), 0666); err != nil {
		t.Fatal(err)
	}
	roSvc, roIO := newSaveAsService(t, roWork, "read-only", false)
	for _, ev := range []string{
		`["command","sort buffer lines"]`,
		`["command","sort lines"]`,
	} {
		r := saveAsCall(t, roSvc, roIO, `{"v":1,"id":"ro","op":"apply","event":`+ev+`,"base_seq":0}`)
		if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != 0 {
			t.Fatalf("read-only allowed %s: %v seq=%d", ev, r, roSvc.seq)
		}
	}
}
