package logic

import "testing"

// The canonical slice core has no viewport/scroll state; A-,/A-. and the
// top/bottom of pane commands are safe no-ops that still record the command
// name and never move point or edit. The host computes the visible edge line
// from pane scroll state and sends set-point.
func TestPaneEdgeKeysAndCommandsSafeNoopCore(t *testing.T) {
	t.Parallel()
	core := newEditCore("one\ntwo\nthree\n")
	editPoint(core, 5)
	before := *curBuf(core)

	for _, tc := range []struct {
		key string
		cmd string
	}{
		{"A-,", "top of pane"},
		{"M-,", "top of pane"},
		{"A-.", "bottom of pane"},
		{"M-.", "bottom of pane"},
	} {
		res := editKey(core, tc.key)
		if !res.OK || res.Command != tc.cmd {
			t.Fatalf("%s result mismatch: %+v", tc.key, res)
		}
		if len(res.Diffs) != 0 || len(res.Effects) != 0 {
			t.Fatalf("%s produced diffs/effects: %+v", tc.key, res)
		}
		b := curBuf(core)
		if b.Point != before.Point || b.Text != before.Text || b.HasMark ||
			b.MarkActive || b.Modified {
			t.Fatalf("%s mutated buffer: %+v", tc.key, b)
		}
	}
	for _, cmd := range []string{"top of pane", "bottom of pane"} {
		res := editCommand(core, cmd)
		if !res.OK || res.Command != cmd {
			t.Fatalf("%s result mismatch: %+v", cmd, res)
		}
		if len(res.Diffs) != 0 || len(res.Effects) != 0 {
			t.Fatalf("%s produced diffs/effects: %+v", cmd, res)
		}
		if b := curBuf(core); b.Point != before.Point || b.HasMark ||
			b.MarkActive || b.Modified {
			t.Fatalf("%s mutated buffer: %+v", cmd, b)
		}
	}

	// Existing buffer edge keys keep their movement semantics.
	res := editKey(core, "A->")
	if !res.OK || res.Command != "buffer end" || curBuf(core).Point != len(before.Text) {
		t.Fatalf("A-> changed: %+v point=%d", res, curBuf(core).Point)
	}
	res = editKey(core, "A-<")
	if !res.OK || res.Command != "buffer start" || curBuf(core).Point != 0 {
		t.Fatalf("A-< changed: %+v point=%d", res, curBuf(core).Point)
	}
}
