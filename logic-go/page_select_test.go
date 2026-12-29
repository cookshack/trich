package logic

import "testing"

func TestPageForwardBackwardCore(t *testing.T) {
	t.Parallel()
	text := "one\n\ftwo\nthree\n\ffour\nfive"
	core := newEditCore(text)
	editPoint(core, 0)

	res := editCommand(core, "page forward")
	if !res.OK || curBuf(core).Point != 4 {
		t.Fatalf("first page forward: %+v point=%d", res, curBuf(core).Point)
	}
	res = editCommand(core, "page forward")
	if !res.OK || curBuf(core).Point != 15 {
		t.Fatalf("second page forward: %+v point=%d", res, curBuf(core).Point)
	}
	// No later form-feed page falls back to buffer end.
	res = editCommand(core, "page forward")
	if !res.OK || curBuf(core).Point != len(text) {
		t.Fatalf("fallback page forward: %+v point=%d", res, curBuf(core).Point)
	}
	res = editCommand(core, "page backward")
	if !res.OK || curBuf(core).Point != 15 {
		t.Fatalf("first page backward: %+v point=%d", res, curBuf(core).Point)
	}
	res = editCommand(core, "page backward")
	if !res.OK || curBuf(core).Point != 4 {
		t.Fatalf("second page backward: %+v point=%d", res, curBuf(core).Point)
	}
	// No earlier form-feed page falls back to buffer start.
	res = editCommand(core, "page backward")
	if !res.OK || curBuf(core).Point != 0 {
		t.Fatalf("fallback page backward: %+v point=%d", res, curBuf(core).Point)
	}
}

func TestSelectAllCore(t *testing.T) {
	t.Parallel()
	text := "alpha\nbeta\n"
	core := newEditCore(text)
	editPoint(core, 3)

	res := editCommand(core, "select all")
	b := curBuf(core)
	if !res.OK || !b.HasMark || b.Mark != 0 || b.Point != len(text) || !b.MarkActive {
		t.Fatalf("select all mismatch: %+v buf=%+v", res, b)
	}
	if b.Text != text || b.Modified {
		t.Fatalf("select all mutated text: %+v", b)
	}
}
