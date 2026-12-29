package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutlineHeadingRegex(t *testing.T) {
	cases := []struct {
		line string
		want int
	}{
		{"* A", 1},
		{"** A", 2},
		{"*** A", 3},
		{"**** A", 4},
		{"***** A", 5},
		{"****** A", 6},
		{"*******", 0}, // fold heading regex requires whitespace
		{"*\tA", 1},
		{"*\u00a0A", 1}, // JS \s includes NBSP (Zs)
		{"*\u3000A", 1}, // ideographic space (Zs)
		{"*\ufeffA", 1}, // BOM (JS \s)
		{"*A", 0},
		{"*", 0},
		{"******", 0},
		{" ** A", 0},
		{"text * A", 0},
		{"", 0},
		{"- item", 0},
	}
	for _, tc := range cases {
		if got := outlineHeadingLevel(tc.line); got != tc.want {
			t.Errorf("outlineHeadingLevel(%q) = %d, want %d", tc.line, got, tc.want)
		}
	}
}

func TestOutlineFoldBredParity(t *testing.T) {
	// Exact cases from Bred test/outline-fold.mjs (line numbers converted from
	// 1-based to 0-based); offsets match Bred {from,to} for ASCII documents.
	const doc = "* A\nbody\n** A1\ntext\n** A2\n* B\n"
	cases := []struct {
		name     string
		doc      string
		line     int
		foldable bool
		level    int
		fromLine int
		fromOff  int
		toLine   int
		toOff    int
	}{
		{"top level over deeper headings", doc, 0, true, 1, 0, 3, 4, 25},
		{"nested heading over body only", doc, 2, true, 2, 2, 14, 3, 19},
		{"same level heading next", "* A\n* B\n", 0, false, 1, 0, 0, 0, 0},
		{"last heading", "* A\nbody\n** A1\n** A2\n* B\n", 4, false, 1, 0, 0, 0, 0},
		{"non-heading line", "* A\nbody\n** A1\n", 1, false, 0, 0, 0, 0, 0},
		{"heading last with body", "* A\nbody\n", 0, true, 1, 0, 3, 1, 8},
		{"deeper stars than parent", "* A\n*** deep\nmore\n", 0, true, 1, 0, 3, 2, 17},
		{"five star heading", "***** five\ncontent\n* top\n", 0, true, 5, 0, 10, 1, 18},
		{"bare star run not heading", "******\nnot heading\n", 0, false, 0, 0, 0, 0, 0},
		{"heading alone at end", "* A\n", 0, false, 1, 0, 0, 0, 0},
		{"intervening blank lines", "* A\n\n\n* B\n", 0, true, 1, 0, 3, 2, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(tc.doc, "\n")
			fr, ok := outlineFoldForLines(lines, tc.line)
			if ok != tc.foldable {
				t.Fatalf("foldForLines foldable=%v want %v (%+v)", ok, tc.foldable, fr)
			}
			if fr.Level != tc.level {
				t.Fatalf("level=%d want %d", fr.Level, tc.level)
			}
			if tc.foldable &&
				(fr.FromLine != tc.fromLine || fr.FromOffset != tc.fromOff ||
					fr.ToLine != tc.toLine || fr.ToOffset != tc.toOff) {
				t.Fatalf("range=%+v want lines %d..%d offsets %d..%d", fr,
					tc.fromLine, tc.toLine, tc.fromOff, tc.toOff)
			}
			// Buffer line index implementation must agree with the line-slice
			// reference helper.
			b := &Buffer{Name: "outline.outline", Text: tc.doc}
			bf, bok := outlineFoldForBuffer(b, tc.line)
			if bok != ok || bf != fr {
				t.Fatalf("buffer fold=%+v ok=%v, want %+v ok=%v", bf, bok, fr, ok)
			}
		})
	}
}

func TestOutlineFoldEdgeCases(t *testing.T) {
	// CRLF: line content keeps the trailing CR (JS \s); offsets are native
	// byte offsets.
	crlf := "* A\r\nbody\r\n"
	fr, ok := outlineFoldForBuffer(&Buffer{Text: crlf}, 0)
	if !ok || fr.FromLine != 0 || fr.FromOffset != 4 || fr.ToLine != 1 ||
		fr.ToOffset != 10 {
		t.Fatalf("CRLF fold = %+v ok=%v", fr, ok)
	}

	// UTF-8: line numbers match Bred; offsets are native byte offsets (the
	// Bred JS oracle reports UTF-16 code-unit offsets for non-ASCII text).
	uni := "* Héllo\nbody\n"
	fr, ok = outlineFoldForBuffer(&Buffer{Text: uni}, 0)
	if !ok || fr.FromLine != 0 || fr.FromOffset != len("* Héllo") ||
		fr.ToLine != 1 || fr.ToOffset != len("* Héllo\nbody") {
		t.Fatalf("UTF-8 fold = %+v ok=%v", fr, ok)
	}

	// Multiple trailing blank lines are content except the final empty line
	// produced by the trailing newline.
	fr, ok = outlineFoldForBuffer(&Buffer{Text: "* A\n\n\n"}, 0)
	if !ok || fr.ToLine != 2 || fr.ToOffset != 5 {
		t.Fatalf("trailing blank fold = %+v ok=%v", fr, ok)
	}
	// No trailing newline: the last content line is included normally.
	fr, ok = outlineFoldForBuffer(&Buffer{Text: "* A\nbody"}, 0)
	if !ok || fr.ToLine != 1 || fr.ToOffset != 8 {
		t.Fatalf("no-newline fold = %+v ok=%v", fr, ok)
	}
	// Shallow heading stops deeper sections.
	multi := "* A\n** B\n*** C\n* D\nbody\n"
	fr, ok = outlineFoldForBuffer(&Buffer{Text: multi}, 1)
	if !ok || fr.FromLine != 1 || fr.ToLine != 2 {
		t.Fatalf("level-2 fold = %+v ok=%v", fr, ok)
	}
	fr, ok = outlineFoldForBuffer(&Buffer{Text: multi}, 3)
	if !ok || fr.FromLine != 3 || fr.ToLine != 4 {
		t.Fatalf("level-1 fold after deeper = %+v ok=%v", fr, ok)
	}
	// Out-of-range lines are not foldable and do not panic.
	if _, ok = outlineFoldForBuffer(&Buffer{Text: multi}, -1); ok {
		t.Fatal("negative line folded")
	}
	if _, ok = outlineFoldForBuffer(&Buffer{Text: multi}, 99); ok {
		t.Fatal("out-of-range line folded")
	}
}

func outlineWriteFile(t *testing.T, work, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0666); err != nil {
		t.Fatal(err)
	}
}

func TestOutlineServiceOp(t *testing.T) {
	const doc = "* A\nbody\n** A1\ntext\n** A2\n* B\n"
	work := t.TempDir()
	outlineWriteFile(t, work, "notes.outline", doc)
	if err := os.Mkdir(filepath.Join(work, "sub"), 0777); err != nil {
		t.Fatal(err)
	}

	for _, windowed := range []bool{false, true} {
		svc, ioc := newSaveAsService(t, work, "edit", windowed)
		svc.fileWatchIntervalMs = 0
		r := saveAsCall(t, svc, ioc,
			`{"v":1,"id":"open","op":"open-file","path":"notes.outline"}`)
		if r["ok"] != true {
			t.Fatalf("windowed=%v open-file failed: %v", windowed, r)
		}
		viewID, _ := r["view_id"].(string)
		if viewID == "" {
			t.Fatalf("windowed=%v missing view_id: %v", windowed, r)
		}
		seq := svc.seq
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"f0","op":"outline","view":"`+viewID+`","line":0}`)
		if r["ok"] != true || r["foldable"] != true || r["heading_level"] != float64(1) ||
			r["from_line"] != float64(0) || r["to_line"] != float64(4) ||
			r["from_offset"] != float64(3) || r["to_offset"] != float64(25) ||
			r["line_count"] != float64(7) {
			t.Fatalf("windowed=%v outline line0 = %v", windowed, r)
		}
		if svc.seq != seq {
			t.Fatalf("windowed=%v outline query bumped seq %d -> %d", windowed, seq, svc.seq)
		}
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"f2","op":"outline","view":"`+viewID+`","line":2}`)
		if r["ok"] != true || r["foldable"] != true || r["heading_level"] != float64(2) ||
			r["from_line"] != float64(2) || r["to_line"] != float64(3) ||
			r["from_offset"] != float64(14) || r["to_offset"] != float64(19) {
			t.Fatalf("windowed=%v outline line2 = %v", windowed, r)
		}
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"f5","op":"outline","view":"`+viewID+`","line":5}`)
		if r["ok"] != true || r["foldable"] != false || r["heading_level"] != float64(1) {
			t.Fatalf("windowed=%v outline line5 = %v", windowed, r)
		}
		if _, exists := r["from_offset"]; exists {
			t.Fatalf("windowed=%v non-foldable leaked range: %v", windowed, r)
		}
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"f1","op":"outline","view":"`+viewID+`","line":1}`)
		if r["ok"] != true || r["foldable"] != false || r["heading_level"] != float64(0) {
			t.Fatalf("windowed=%v outline line1 = %v", windowed, r)
		}

		// Default line is the current point line (offset 9 = line "** A1").
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"pt","op":"apply","event":["command","set-point","9"]}`)
		if r["ok"] != true {
			t.Fatalf("windowed=%v set-point failed: %v", windowed, r)
		}
		seq = svc.seq
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"fd","op":"outline","view":"`+viewID+`"}`)
		if r["ok"] != true || r["line"] != float64(2) || r["foldable"] != true ||
			r["from_offset"] != float64(14) || r["to_offset"] != float64(19) {
			t.Fatalf("windowed=%v outline default point line = %v", windowed, r)
		}
		if svc.seq != seq {
			t.Fatalf("windowed=%v default outline query bumped seq", windowed)
		}

		// Validation: negative/non-int/out-of-range/unsupported action.
		for _, line := range []string{
			`{"v":1,"id":"bad1","op":"outline","view":"` + viewID + `","line":-1}`,
			`{"v":1,"id":"bad2","op":"outline","view":"` + viewID + `","line":"0"}`,
			`{"v":1,"id":"bad3","op":"outline","view":"` + viewID + `","line":7}`,
			`{"v":1,"id":"bad4","op":"outline","view":"` + viewID + `","line":0,"action":"other"}`,
		} {
			r = saveAsCall(t, svc, ioc, line)
			if r["ok"] != false || r["code"] != "invalid_request" {
				t.Fatalf("windowed=%v invalid outline request %s = %v", windowed, line, r)
			}
		}
		if svc.seq != seq {
			t.Fatalf("windowed=%v invalid outline query bumped seq", windowed)
		}

		// Non-editable target returns read_only_view with metadata.
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"dir","op":"open-dir","path":"sub","replace":true}`)
		if r["ok"] != true {
			t.Fatalf("windowed=%v open-dir failed: %v", windowed, r)
		}
		dirID, _ := r["view_id"].(string)
		seq = svc.seq
		r = saveAsCall(t, svc, ioc,
			`{"v":1,"id":"roview","op":"outline","view":"`+dirID+`","line":0}`)
		if r["ok"] != false || r["code"] != "read_only_view" ||
			r["editable"] != false || r["op"] != "outline" {
			t.Fatalf("windowed=%v outline on dir = %v", windowed, r)
		}
		if svc.seq != seq {
			t.Fatalf("windowed=%v read_only_view outline bumped seq", windowed)
		}
	}
}

func TestOutlineRoleAllowsReadOnly(t *testing.T) {
	for _, role := range []string{"read-only", "edit", "command"} {
		if !opAllowsRole(role, "outline") {
			t.Fatalf("role %s denied outline op", role)
		}
	}
	if opAllowsRole("", "outline") {
		t.Fatal("empty role allowed outline op")
	}
}
