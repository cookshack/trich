package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceDeltaViewResponseForWindowedType(t *testing.T) {
	work := t.TempDir()
	path := filepath.Join(work, "doc.txt")
	text := editBenchText(1200) // > textStoreThreshold: exercise piece table + delta
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	ioc := &saveAsCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-delta", "edit", 8)
	hello := `{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit","capabilities":["view-window-v1","view-only-events","view-deltas-v1"]}`
	svc.handleLine(hello)
	svc.handleLine(`{"v":1,"id":"o","op":"open-file","path":"doc.txt"}`)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	svc.handleLine(`{"v":1,"id":"p","op":"apply","event":["command","goto-line",600]}`)
	seq := svc.seq
	svc.handleLine(`{"v":1,"id":"t","op":"apply","event":["type","X"],"base_seq":` + intBenchStr(seq) + `,"source":"window","actor":"window"}`)
	r := ioc.last(t)
	if r["ok"] != true {
		t.Fatalf("type failed: %v", r)
	}
	if _, has := r["view"]; has {
		t.Fatalf("delta-capable apply response still carried full view")
	}
	vd, ok := r["view_delta"].(map[string]any)
	if !ok {
		t.Fatalf("missing view_delta: %v", r)
	}
	if int(vd["seq"].(float64)) != svc.seq {
		t.Fatalf("delta seq=%v want %d", vd["seq"], svc.seq)
	}
	entry, ok := vd["entry"].(map[string]any)
	if !ok || entry["kind"] != "editable" {
		t.Fatalf("delta entry invalid: %v", vd["entry"])
	}
	win, ok := entry["window"].(map[string]any)
	if !ok || win["lines"] == nil {
		t.Fatalf("delta entry missing window lines: %v", entry["window"])
	}
	if int(entry["line_count"].(float64)) < 1200 {
		t.Fatalf("delta entry line_count wrong: %v", entry["line_count"])
	}
	if !strings.Contains(string(jsonValueBytes(entry)), "X") {
		// The typed X is at line 600, visible in the active window.
		t.Fatalf("delta entry did not reflect typed text: %s", jsonValueBytes(entry))
	}
	// A non-delta client still receives the full authoritative view.
	ioc2 := &saveAsCaptureIO{}
	svc2 := newContextService(sliceNew(work), ioc2, "ctx-full", "edit", 8)
	svc2.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit","capabilities":["view-window-v1","view-only-events"]}`)
	svc2.handleLine(`{"v":1,"id":"o","op":"open-file","path":"doc.txt"}`)
	svc2.handleLine(`{"v":1,"id":"t","op":"apply","event":["type","Y"],"source":"window","actor":"window"}`)
	r2 := ioc2.last(t)
	if r2["ok"] != true || r2["view"] == nil || r2["view_delta"] != nil {
		t.Fatalf("full-view client response changed: %v", r2)
	}
}

func TestTextStoreLargeEditsUndoAndLines(t *testing.T) {
	core := sliceNew(t.TempDir())
	lines := 1200
	text := editBenchText(lines)
	b := createBuffer(core, "big.txt", text)
	core.Current = 0
	b.Point = len(text) / 2
	expected := text
	apply := func(ev SliceEvent) {
		t.Helper()
		var res SliceResult
		res.SkipTextDiffs = true
		if !sliceApply(core, ev, &res) {
			t.Fatalf("apply %v failed: %s", ev.Type, res.Error)
		}
	}
	insert := SliceEvent{Type: SLICE_EVENT_TYPE, S1: "X", HasS1: true}
	apply(insert)
	pos := len(text)/2 + 1
	expected = expected[:pos-1] + "X" + expected[pos-1:]
	if b.store == nil {
		t.Fatal("large SkipTextDiffs edit did not activate piece-table store")
	}
	if got := b.text(); got != expected {
		t.Fatalf("text after insert mismatch (len got=%d want=%d)", len(got), len(expected))
	}
	// Backspace/delete through the store path.
	apply(SliceEvent{Type: SLICE_EVENT_KEY, S1: "Backspace", HasS1: true})
	expected = expected[:pos-1] + expected[pos:]
	if got := b.text(); got != expected {
		t.Fatalf("text after backspace mismatch")
	}
	// Line slices still match the expected text without whole-buffer copy.
	wantLines := len(strings.Split(expected, "\n"))
	if b.lineCount() != wantLines {
		t.Fatalf("line count=%d want %d", b.lineCount(), wantLines)
	}
	if got, want := b.lineSlice(0), strings.Split(expected, "\n")[0]; got != want {
		t.Fatalf("line 0=%q want %q", got, want)
	}
	// Undo restores the pre-edit text and line index.
	apply(SliceEvent{Type: SLICE_EVENT_KEY, S1: "undo", HasS1: true})
	if got := b.text(); got != text {
		t.Fatalf("undo mismatch got len=%d want len=%d", len(got), len(text))
	}
	if b.lineCount() != len(strings.Split(text, "\n")) {
		t.Fatalf("undo line count=%d want %d", b.lineCount(), len(strings.Split(text, "\n")))
	}
	// Redo restores backspace state and line metrics.
	apply(SliceEvent{Type: SLICE_EVENT_KEY, S1: "redo", HasS1: true})
	if got := b.text(); got != expected {
		t.Fatalf("redo mismatch")
	}
	// Full view builders can read text via text() safely.
	sv := buildViewMode(core, 1, false)
	if sv.Buffer == nil || sv.Buffer.Text != expected {
		t.Fatalf("legacy view did not read store text")
	}
}

func TestProcessesVisibilityDetectsBuriedTop(t *testing.T) {
	svc, ioc := newProcTestService(t, t.TempDir(), procFixturePath(t, "basic"), "edit", "host", true)
	defer svc.closeAsync()
	if r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`); r["ok"] != true {
		t.Fatalf("top open failed: %v", r)
	}
	if !svc.processesVisibleOnScreen() {
		t.Fatal("active top pane not reported visible")
	}
	ap := svc.vm.activePaneState()
	if ap == nil {
		t.Fatal("missing active pane")
	}
	cur := ap.View
	ap.View = "view-other"
	if svc.processesVisibleOnScreen() {
		t.Fatal("buried top view still reported visible")
	}
	ap.View = cur
	if !svc.processesVisibleOnScreen() {
		t.Fatal("restored top pane not reported visible")
	}
}
