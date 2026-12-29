package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newCompareTestService(t *testing.T, role, extraHello string) (*contextService, *revealCaptureIO) {
	t.Helper()
	work := t.TempDir()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-compare", role, 8)
	t.Cleanup(func() { svc.closeAsync() })
	hello := fmt.Sprintf(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":%q%s}`, role, extraHello)
	svc.handleLine(hello)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func compareReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, payload map[string]any) map[string]any {
	t.Helper()
	if _, ok := payload["v"]; !ok {
		payload["v"] = 1
	}
	line, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	return ioc.lastResponse(t)
}

func compareWrite(t *testing.T, svc *contextService, name, text string) {
	t.Helper()
	root := svc.core.WorkRoot
	if root == "" {
		t.Fatal("no work root")
	}
	if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}

func compareOpenFile(t *testing.T, svc *contextService, ioc *revealCaptureIO, name string) string {
	t.Helper()
	r := compareReq(t, svc, ioc, map[string]any{
		"id": "open-" + name, "op": "open-file", "path": name, "line": 1, "col": 1,
	})
	if r["ok"] != true {
		t.Fatalf("open-file %s failed: %v", name, r)
	}
	return r["view_id"].(string)
}

func compareBufferByName(svc *contextService, name string) *Buffer {
	for _, b := range svc.core.Buffers {
		if b != nil && b.Name == name {
			return b
		}
	}
	return nil
}

func TestCompareOpenDiffHunkMappingAndGoto(t *testing.T) {
	t.Parallel()
	svc, ioc := newCompareTestService(t, "edit", `,"capabilities":["markdown"]`)
	compareWrite(t, svc, "a.txt", "one\ntwo\nthree\nfour\nfive\n")
	compareWrite(t, svc, "b.txt", "one\nTWO\nthree\nfour\nfive\nsix\n")
	aID := compareOpenFile(t, svc, ioc, "a.txt")
	bID := compareOpenFile(t, svc, ioc, "b.txt")
	aBuf := compareBufferByName(svc, "a.txt")
	bBuf := compareBufferByName(svc, "b.txt")
	if aBuf == nil || bBuf == nil {
		t.Fatalf("source buffers missing")
	}
	aText, aPoint, aMod := aBuf.Text, aBuf.Point, aBuf.Modified
	bText, bPoint, bMod := bBuf.Text, bBuf.Point, bBuf.Modified
	seqBefore := svc.seq

	r := compareReq(t, svc, ioc, map[string]any{
		"id": "cmp", "op": "compare", "action": "open", "a": aID, "b": bID,
	})
	if r["ok"] != true || r["identical"] != false || r["changed"] != true {
		t.Fatalf("compare open failed: %v", r)
	}
	if r["title"] != "Compare: a.txt \u2194 b.txt" || r["kind"] != viewKindCompare {
		t.Fatalf("compare title/kind mismatch: %v", r)
	}
	if svc.seq != seqBefore+1 {
		t.Fatalf("seq = %d want %d", svc.seq, seqBefore+1)
	}
	cmpView := r["view_id"].(string)
	cmp := r["compare"].(map[string]any)
	modes, _ := cmp["modes"].([]any)
	if len(modes) != 4 || modes[0] != "patch" || modes[1] != "view" ||
		modes[2] != "equal" || modes[3] != "compare" {
		t.Fatalf("compare modes mismatch: %v", modes)
	}
	if cmp["hunk_count"].(float64) != 1 {
		t.Fatalf("hunk count mismatch: %v", cmp)
	}
	views, _ := r["view"].(map[string]any)["views"].([]any)
	var found *SurfaceViewEntry
	for _, it := range views {
		vm, _ := it.(map[string]any)
		if vm["id"] == cmpView {
			raw, _ := json.Marshal(vm)
			var sv SurfaceView
			_ = json.Unmarshal(raw, &sv)
			found = &SurfaceViewEntry{sv: sv}
			lines := sv.Lines
			if lines[0] != "===================================================================" {
				t.Fatalf("compare missing jsdiff separator line: %v", lines)
			}
			wantPrefixes := []string{"--- a.txt\t", "+++ b.txt\t", "@@ -1,5 +1,6 @@", " one", "-two", "+TWO"}
			if len(lines) < len(wantPrefixes)+1 {
				t.Fatalf("compare lines too short: %v", lines)
			}
			for i, want := range wantPrefixes {
				if lines[i+1] != want {
					t.Fatalf("compare line %d = %q want %q (all=%v)", i+1, lines[i+1], want, lines)
				}
			}
			if lines[len(lines)-1] != "+six" {
				t.Fatalf("compare last line = %q want +six (all=%v)", lines[len(lines)-1], lines)
			}
			if sv.ReadOnlyCompareLines() != len(lines) {
				t.Fatalf("compare line_count = %d len=%d", sv.LineCount, len(lines))
			}
			if sv.Compare == nil || sv.Editable {
				t.Fatalf("compare surface metadata mismatch: %+v", sv)
			}
		}
	}
	if found == nil {
		t.Fatalf("compare view %s missing from snapshot", cmpView)
	}

	// Header line 0 -> no change, no seq bump.
	seqBefore = svc.seq
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-hdr", "op": "compare", "action": "goto", "view": cmpView, "line": 0,
	})
	if r["ok"] != true || r["changed"] != false || r["message"] != compareMessageNoChange ||
		r["no_mutation"] != true {
		t.Fatalf("compare goto header mismatch: %v", r)
	}
	if svc.seq != seqBefore {
		t.Fatalf("no-change goto bumped seq: %d -> %d", seqBefore, svc.seq)
	}

	// '-' row maps to A line 2 (0-based cursor_line 1).
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-a", "op": "compare", "action": "goto", "view": cmpView, "line": 5,
	})
	if r["ok"] != true || r["changed"] != true || r["side"] != "a" ||
		r["line"].(float64) != 2 || r["target_view"] != aID || r["focus"] != aID {
		t.Fatalf("compare goto A mismatch: %v", r)
	}
	line, col := aBuf.pointLineCol(aBuf.Point)
	if line != 1 || col != 0 {
		t.Fatalf("A point line/col = %d/%d want 1/0", line, col)
	}
	if aBuf.Text != aText || aBuf.Modified != aMod || len(aBuf.Undo) != 0 {
		t.Fatalf("source A mutated by goto/compare: %+v", aBuf)
	}

	// '+' row maps to B line 2 (1-based).
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-b", "op": "compare", "action": "goto", "view": cmpView, "line": 6,
	})
	if r["ok"] != true || r["changed"] != true || r["side"] != "b" ||
		r["line"].(float64) != 2 || r["target_view"] != bID || r["focus"] != bID {
		t.Fatalf("compare goto B mismatch: %v", r)
	}
	line, _ = bBuf.pointLineCol(bBuf.Point)
	if line != 1 {
		t.Fatalf("B point line = %d want 1", line)
	}

	// Context line " three" maps to B line 3.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-ctx", "op": "compare", "action": "goto", "view": cmpView, "line": 7,
	})
	if r["ok"] != true || r["side"] != "b" || r["line"].(float64) != 3 {
		t.Fatalf("compare goto context mismatch: %v", r)
	}
	// Last '+' row maps to B line 6.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-last", "op": "compare", "action": "goto", "view": cmpView, "line": 10,
	})
	if r["ok"] != true || r["side"] != "b" || r["line"].(float64) != 6 {
		t.Fatalf("compare goto last line mismatch: %v", r)
	}
	if bBuf.Text != bText || bBuf.Modified != bMod || len(bBuf.Undo) != 0 {
		t.Fatalf("source B mutated: %+v", bBuf)
	}
	// compare open never changed source buffers.
	if aBuf.Text != aText || aBuf.Modified != aMod || bBuf.Text != bText || bBuf.Modified != bMod {
		t.Fatalf("compare open mutated source buffers")
	}
	_ = aPoint
	_ = bPoint
}

// SurfaceViewEntry is a tiny wrapper so the test can hold a decoded copy.
type SurfaceViewEntry struct{ sv SurfaceView }

func (s SurfaceView) ReadOnlyCompareLines() int { return s.LineCount }

func TestCompareIdenticalEmptyAndOtherPane(t *testing.T) {
	t.Parallel()
	svc, ioc := newCompareTestService(t, "edit", "")
	compareWrite(t, svc, "a.txt", "alpha\nbeta\n")
	compareWrite(t, svc, "same.txt", "alpha\nbeta\n")
	compareWrite(t, svc, "empty.txt", "")
	aID := compareOpenFile(t, svc, ioc, "a.txt")
	sameID := compareOpenFile(t, svc, ioc, "same.txt")
	emptyID := compareOpenFile(t, svc, ioc, "empty.txt")
	bBuf := compareBufferByName(svc, "a.txt")

	// Identical: no view, no seq bump, message.
	viewCount := len(svc.vm.views)
	seqBefore := svc.seq
	r := compareReq(t, svc, ioc, map[string]any{
		"id": "ident", "op": "compare", "action": "open", "a": aID, "b": sameID,
	})
	if r["ok"] != true || r["identical"] != true || r["changed"] != false ||
		r["message"] != compareMessageIdentical || r["no_mutation"] != true {
		t.Fatalf("identical compare mismatch: %v", r)
	}
	if len(svc.vm.views) != viewCount || svc.seq != seqBefore {
		t.Fatalf("identical compare mutated views/seq: %d->%d seq %d->%d",
			viewCount, len(svc.vm.views), seqBefore, svc.seq)
	}

	// Empty vs non-empty: insertion hunk with -0,0 header and B mapping.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "empty-a", "op": "compare", "action": "open", "a": emptyID, "b": aID,
	})
	if r["ok"] != true || r["identical"] != false {
		t.Fatalf("empty compare failed: %v", r)
	}
	cmpEmpty := r["view_id"].(string)
	lines := svc.vm.byID[cmpEmpty].Compare.Lines
	if len(lines) < 5 || lines[3] != "@@ -0,0 +1,2 @@" || lines[4] != "+alpha" {
		t.Fatalf("empty insertion patch mismatch: %v", lines)
	}
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-empty", "op": "compare", "action": "goto", "view": cmpEmpty, "line": 4,
	})
	if r["ok"] != true || r["side"] != "b" || r["line"].(float64) != 1 {
		t.Fatalf("empty insertion goto mismatch: %v", r)
	}

	// Non-empty vs empty: deletion hunk with +0,0 header and A mapping.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "empty-b", "op": "compare", "action": "open", "a": aID, "b": emptyID,
	})
	if r["ok"] != true || r["identical"] != false {
		t.Fatalf("empty B compare failed: %v", r)
	}
	cmpDel := r["view_id"].(string)
	lines = svc.vm.byID[cmpDel].Compare.Lines
	if len(lines) < 5 || lines[3] != "@@ -1,2 +0,0 @@" || lines[4] != "-alpha" {
		t.Fatalf("empty deletion patch mismatch: %v", lines)
	}
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-del", "op": "compare", "action": "goto", "view": cmpDel, "line": 5,
	})
	if r["ok"] != true || r["side"] != "a" || r["line"].(float64) != 2 {
		t.Fatalf("empty deletion goto mismatch: %v", r)
	}

	// Empty vs empty is identical.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "both-empty", "op": "compare", "action": "open", "a": emptyID, "b": emptyID,
	})
	if r["ok"] != true || r["identical"] != true || r["message"] != compareMessageIdentical {
		t.Fatalf("both empty compare mismatch: %v", r)
	}

	// Goto other pane from a single pane splits horizontally and focuses source.
	compareWrite(t, svc, "b.txt", "alpha\nBETA\n")
	bID := compareOpenFile(t, svc, ioc, "b.txt")
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "cmp-other", "op": "compare", "action": "open", "a": aID, "b": bID,
	})
	if r["ok"] != true || r["identical"] != false {
		t.Fatalf("other-pane setup compare failed: %v", r)
	}
	cmpOther := r["view_id"].(string)
	if len(svc.vm.allPanes()) != 1 {
		t.Fatalf("expected 1 pane before goto other, got %d", len(svc.vm.allPanes()))
	}
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-other", "op": "compare", "action": "goto", "view": cmpOther,
		"line": 6, "other": true,
	})
	if r["ok"] != true || r["changed"] != true || r["side"] != "b" ||
		r["line"].(float64) != 2 || r["focus"] != bID || r["other"] != true ||
		r["pane_count"].(float64) != 2 {
		t.Fatalf("compare goto other pane mismatch: %v", r)
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 {
		t.Fatalf("panes = %d want 2", len(panes))
	}
	seenCompare, seenB := false, false
	for _, p := range panes {
		if p.View == cmpOther {
			seenCompare = true
		}
		if p.View == bID {
			seenB = true
		}
	}
	if !seenCompare || !seenB {
		t.Fatalf("split panes lost compare/source: compare=%v b=%v panes=%+v",
			seenCompare, seenB, panes)
	}
	// With two panes, goto other switches to the next pane instead of splitting.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-other2", "op": "compare", "action": "goto", "view": cmpOther,
		"line": 5, "other": true,
	})
	if r["ok"] != true || r["focus"] != aID || r["pane_count"].(float64) != 2 {
		t.Fatalf("compare goto other existing pane mismatch: %v", r)
	}
	_ = bBuf
}

func TestCompareErrorsCancelNoMutationAndRestore(t *testing.T) {
	t.Parallel()
	svc, ioc := newCompareTestService(t, "command", "")
	compareWrite(t, svc, "a.txt", "alpha\nbeta\n")
	compareWrite(t, svc, "b.txt", "alpha\ngamma\n")
	aID := compareOpenFile(t, svc, ioc, "a.txt")
	bID := compareOpenFile(t, svc, ioc, "b.txt")
	dirR := compareReq(t, svc, ioc, map[string]any{"id": "dir", "op": "open-dir", "path": "."})
	if dirR["ok"] != true {
		t.Fatalf("open-dir failed: %v", dirR)
	}
	dirID := dirR["view_id"].(string)

	seqBefore := svc.seq
	viewCount := len(svc.vm.views)
	// Missing b -> structured no mutation.
	r := compareReq(t, svc, ioc, map[string]any{
		"id": "missing", "op": "compare", "action": "open", "a": aID, "b": "view-missing",
	})
	if r["ok"] != false || r["code"] != "view_not_found" || r["no_mutation"] != true {
		t.Fatalf("missing compare mismatch: %v", r)
	}
	// Non-text b -> not_text_buffer message (Bred yell text).
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "nontext-b", "op": "compare", "action": "open", "a": aID, "b": dirID,
	})
	if r["ok"] != false || r["code"] != "not_text_buffer" ||
		r["message"] != compareMessageNotText || r["no_mutation"] != true {
		t.Fatalf("non-text b compare mismatch: %v", r)
	}
	// Missing a / focused non-text -> not_text_buffer.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "nontext-a", "op": "compare", "action": "open", "a": dirID, "b": bID,
	})
	if r["ok"] != false || r["code"] != "not_text_buffer" || r["message"] != compareMessageNotText {
		t.Fatalf("non-text a compare mismatch: %v", r)
	}
	if svc.seq != seqBefore || len(svc.vm.views) != viewCount {
		t.Fatalf("failed compares mutated state: seq %d->%d views %d->%d",
			seqBefore, svc.seq, viewCount, len(svc.vm.views))
	}
	// Invalid action/goto on non-compare view.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "bad-action", "op": "compare", "action": "bogus",
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("bad compare action mismatch: %v", r)
	}
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-noncmp", "op": "compare", "action": "goto", "view": aID, "line": 0,
	})
	if r["ok"] != false || r["code"] != "not_compare_view" || r["no_mutation"] != true {
		t.Fatalf("goto non-compare mismatch: %v", r)
	}

	// Valid compare, then missing source after close-buffer -> view_not_found no mutation.
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "cmp", "op": "compare", "action": "open", "a": aID, "b": bID,
	})
	if r["ok"] != true {
		t.Fatalf("compare setup failed: %v", r)
	}
	cmpID := r["view_id"].(string)
	lines := svc.vm.byID[cmpID].Compare.Lines
	if len(lines) < 6 || lines[3] != "@@ -1,2 +1,2 @@" {
		t.Fatalf("compare patch unexpected: %v", lines)
	}
	closeR := compareReq(t, svc, ioc, map[string]any{
		"id": "close-b", "op": "close-buffer", "view": bID,
	})
	if closeR["ok"] != true {
		t.Fatalf("close b failed: %v", closeR)
	}
	seqBefore = svc.seq
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "goto-missing-src", "op": "compare", "action": "goto", "view": cmpID, "line": 6,
	})
	if r["ok"] != false || r["code"] != "view_not_found" || svc.seq != seqBefore {
		t.Fatalf("goto missing source mismatch: %v", r)
	}

	// Restore-save/load rebuilds compare view from restored buffers without diff text.
	compareWrite(t, svc, "c.txt", "alpha\ndelta\n")
	cID := compareOpenFile(t, svc, ioc, "c.txt")
	r = compareReq(t, svc, ioc, map[string]any{
		"id": "cmp-restore", "op": "compare", "action": "open", "a": aID, "b": cID,
	})
	if r["ok"] != true {
		t.Fatalf("compare restore setup failed: %v", r)
	}
	restoreCmpID := r["view_id"].(string)
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc.restorePath = restorePath
	rs := compareReq(t, svc, ioc, map[string]any{"id": "rsave", "op": "restore-save"})
	if rs["ok"] != true {
		t.Fatalf("restore-save failed: %v", rs)
	}
	raw, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	savedText := string(raw)
	if strings.Contains(savedText, "@@ -1,2 +1,2 @@") || strings.Contains(savedText, "+gamma") {
		t.Fatalf("restore file persisted compare diff text")
	}
	restoredIOC := &revealCaptureIO{}
	restored := newContextService(sliceNew(svc.core.WorkRoot), restoredIOC, "ctx-compare", "command", 8)
	t.Cleanup(func() { restored.closeAsync() })
	restored.restorePath = restorePath
	if loaded, err := restored.loadRestoreIfExists(restorePath); err != nil || !loaded {
		t.Fatalf("restore load failed: loaded=%v err=%v", loaded, err)
	}
	restored.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`)
	if rr := restoredIOC.lastResponse(t); rr["ok"] != true {
		t.Fatalf("restored hello failed: %v", rr)
	}
	rec := restored.vm.byID[restoreCmpID]
	if rec == nil || rec.Kind != viewKindCompare || rec.Compare == nil ||
		len(rec.Compare.Lines) == 0 || rec.Title != "Compare: a.txt \u2194 c.txt" {
		t.Fatalf("restored compare view mismatch: %+v", rec)
	}
	rr := compareReq(t, restored, restoredIOC, map[string]any{
		"id": "goto-restored", "op": "compare", "action": "goto",
		"view": restoreCmpID, "line": 5,
	})
	if rr["ok"] != true || rr["side"] != "a" || rr["line"].(float64) != 2 {
		t.Fatalf("restored compare goto mismatch: %v", rr)
	}
}

func TestCompareReadOnlyAndWindowedSurface(t *testing.T) {
	t.Parallel()
	svc, ioc := newCompareTestService(t, "read-only", "")
	// Read-only role cannot compare (op is edit-role).
	r := compareReq(t, svc, ioc, map[string]any{
		"id": "ro", "op": "compare", "action": "open", "b": "view-1",
	})
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only compare mismatch: %v", r)
	}

	svc2, ioc2 := newCompareTestService(t, "edit",
		`,"capabilities":["view-window-v1","view-only-events"],"view_schema":2`)
	compareWrite(t, svc2, "a.txt", "one\ntwo\nthree\nfour\nfive\n")
	compareWrite(t, svc2, "b.txt", "one\ntwo\nTHREE\nfour\nfive\n")
	aID := compareOpenFile(t, svc2, ioc2, "a.txt")
	bID := compareOpenFile(t, svc2, ioc2, "b.txt")
	r = compareReq(t, svc2, ioc2, map[string]any{
		"id": "cmpw", "op": "compare", "action": "open", "a": aID, "b": bID,
	})
	if r["ok"] != true {
		t.Fatalf("windowed compare open failed: %v", r)
	}
	cmpID := r["view_id"].(string)
	vr := compareReq(t, svc2, ioc2, map[string]any{
		"id": "range", "op": "view-range", "view": cmpID, "start_line": 0, "count": 64,
	})
	if vr["ok"] != true || vr["kind"] != viewKindCompare {
		t.Fatalf("compare view-range failed: %v", vr)
	}
	vrLines, _ := vr["lines"].([]any)
	if len(vrLines) < 2 || !strings.HasPrefix(fmt.Sprint(vrLines[1]), "--- a.txt") {
		t.Fatalf("compare view-range lines mismatch: %v", vrLines)
	}
	vp := compareReq(t, svc2, ioc2, map[string]any{
		"id": "vp", "op": "view-point", "view": cmpID, "line": 0, "col": 0,
	})
	if vp["ok"] != false || vp["code"] != "read_only_view" {
		t.Fatalf("compare view-point should be read_only_view: %v", vp)
	}
}
