package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestServiceExternalStreamDeltaPublishesCompactEvent(t *testing.T) {
	work := t.TempDir()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-delta-event", "command", 8)
	svc.dirWatchIntervalMs = 0
	svc.fileWatchIntervalMs = 0
	defer svc.closeAsync()
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command","capabilities":["view-window-v1","view-only-events","view-deltas-v1"],"view_schema":2}`)
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.created", Data: map[string]any{
		"sessionID": "ses_delta_ev", "title": "Delta", "agent": "build",
	}})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.text.started", Data: map[string]any{
		"sessionID": "ses_delta_ev", "assistantMessageID": "m1", "ordinal": 0,
	}})
	rec := svc.vm.findExternal(legacyPrimaryAdapterID, "ses_delta_ev")
	if rec == nil {
		t.Fatal("missing external view")
	}
	// A missing/unmounted view uses the slower background publish window;
	// a pane showing the view keeps the frame-scale coalescing window.
	if d := svc.externalPublishDelay("missing-view"); d != time.Duration(externalBackgroundPublishMs)*time.Millisecond {
		t.Fatalf("background publish delay=%s want %dms", d, externalBackgroundPublishMs)
	}
	baseDelay := time.Duration(externalEventBatchWindow) * time.Millisecond
	if svc.vm.paneShowingView(rec.ID) == nil {
		if d := svc.externalPublishDelay(rec.ID); d != time.Duration(externalBackgroundPublishMs)*time.Millisecond {
			t.Fatalf("unmounted view publish delay=%s want background", d)
		}
	} else if d := svc.externalPublishDelay(rec.ID); d != baseDelay {
		t.Fatalf("visible view publish delay=%s want base %s", d, baseDelay)
	}
	svc.handleLine(`{"v":1,"id":"focus","op":"focus","session":"ses_delta_ev"}`)
	if svc.vm.paneShowingView(rec.ID) == nil {
		t.Fatal("focus did not show Code view in a pane")
	}
	if d := svc.externalPublishDelay(rec.ID); d != baseDelay {
		t.Fatalf("focused Code publish delay=%s want %s", d, baseDelay)
	}
	svc.handleLine(`{"v":1,"id":"sub","op":"subscribe","since_seq":` + intBenchStr(svc.seq) + `}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}
	before := ioc.eventCount()
	svc.applyExternalEventBatchDeferred([]OpenCodeEvent{
		{Type: "session.text.delta", Data: map[string]any{
			"sessionID": "ses_delta_ev", "assistantMessageID": "m1", "ordinal": 0,
			"delta": "hello delta\n",
		}},
	})
	svc.flushExternalPublish()
	waitEventCount(t, ioc, before+1)
	ioc.mu.Lock()
	raw := append([]byte(nil), ioc.events[before]...)
	ioc.mu.Unlock()
	var ev map[string]any
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatalf("invalid delta event: %v", err)
	}
	if _, has := ev["view"]; has {
		t.Fatalf("delta event carried full view: %s", raw[:min(len(raw), 200)])
	}
	vd, ok := ev["view_delta"].(map[string]any)
	if !ok {
		t.Fatalf("delta event missing view_delta: %s", raw)
	}
	entry, ok := vd["entry"].(map[string]any)
	if !ok || entry["id"] != rec.ID || entry["kind"] != viewKindExternal {
		t.Fatalf("delta entry mismatch: %v", vd["entry"])
	}
	if vd["layout"] == nil || vd["domain"] == nil {
		t.Fatalf("delta event missing layout/domain: %v", vd)
	}
	if int(entry["line_count"].(float64)) != 4 {
		t.Fatalf("delta entry line_count=%v want 4", entry["line_count"])
	}

	// Non-delta state transitions still publish an authoritative full view.
	svc.applyExternalEventBatchDeferred([]OpenCodeEvent{
		{Type: "session.text.ended", Data: map[string]any{
			"sessionID": "ses_delta_ev", "assistantMessageID": "m1", "ordinal": 0,
			"text": "final text\n",
		}},
	})
	svc.flushExternalPublish()
	waitEventCount(t, ioc, before+2)
	ioc.mu.Lock()
	raw = append([]byte(nil), ioc.events[before+1]...)
	ioc.mu.Unlock()
	var ev2 map[string]any
	if err := json.Unmarshal(raw, &ev2); err != nil {
		t.Fatalf("invalid full event: %v", err)
	}
	if ev2["view"] == nil || ev2["view_delta"] != nil {
		t.Fatalf("non-delta event did not publish full view: %v", ev2)
	}
	svc.stopSubscribers()
	svc.waitSubscribers()
}

func TestDeferredTextEndedOverridesPendingDeltas(t *testing.T) {
	work := t.TempDir()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-delta-overwrite", "command", 8)
	svc.dirWatchIntervalMs = 0
	svc.fileWatchIntervalMs = 0
	defer svc.closeAsync()
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command","capabilities":["view-window-v1","view-only-events"],"view_schema":2}`)
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.created", Data: map[string]any{
		"sessionID": "ses_overwrite", "title": "Overwrite", "agent": "build",
	}})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.text.started", Data: map[string]any{
		"sessionID": "ses_overwrite", "assistantMessageID": "m1", "ordinal": 0,
	}})
	svc.applyExternalEventBatchDeferred([]OpenCodeEvent{
		{Type: "session.text.delta", Data: map[string]any{
			"sessionID": "ses_overwrite", "assistantMessageID": "m1", "ordinal": 0,
			"delta": "stale delta\n",
		}},
		{Type: "session.text.ended", Data: map[string]any{
			"sessionID": "ses_overwrite", "assistantMessageID": "m1", "ordinal": 0,
			"text": "final text\n",
		}},
	})
	svc.flushExternalPublish()
	rec := svc.vm.findExternal(legacyPrimaryAdapterID, "ses_overwrite")
	if rec == nil || rec.External == nil {
		t.Fatal("missing external view")
	}
	part := rec.External.findPart("m1:text:0")
	if part == nil || part.Text != "final text\n" {
		t.Fatalf("pending delta overrode ended text: %q", part.Text)
	}
}
