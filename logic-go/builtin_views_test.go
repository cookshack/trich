package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newBuiltinTestService(t *testing.T, work, role string, extraHello string) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-builtin-098", role, 8)
	if extraHello == "" {
		extraHello = ""
	}
	hello := fmt.Sprintf(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":%q%s}`,
		role, extraHello)
	svc.handleLine(hello)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func builtinReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, line string) map[string]any {
	t.Helper()
	svc.handleLine(line)
	return ioc.lastResponse(t)
}

func builtinViewSurface(t *testing.T, view map[string]any, id string) map[string]any {
	t.Helper()
	views, _ := view["views"].([]any)
	for _, it := range views {
		sv, _ := it.(map[string]any)
		if sv["id"] == id {
			return sv
		}
	}
	t.Fatalf("view %s missing from response view", id)
	return nil
}

func builtinCountKind(view map[string]any, kind string) int {
	views, _ := view["views"].([]any)
	n := 0
	for _, it := range views {
		sv, _ := it.(map[string]any)
		if sv["kind"] == kind {
			n++
		}
	}
	return n
}

func builtinPaneScrollY(t *testing.T, view map[string]any, paneID string) float64 {
	t.Helper()
	var walk func(n map[string]any) float64
	walk = func(n map[string]any) float64 {
		if n == nil {
			return -1
		}
		if n["kind"] == "pane" && n["id"] == paneID {
			sc, _ := n["scroll"].(map[string]any)
			if sc == nil {
				return 0
			}
			v, _ := sc["y"].(float64)
			return v
		}
		children, _ := n["children"].([]any)
		for _, c := range children {
			if m, ok := c.(map[string]any); ok {
				if y := walk(m); y >= 0 {
					return y
				}
			}
		}
		return -1
	}
	layout, _ := view["layout"].(map[string]any)
	root, _ := layout["root"].(map[string]any)
	if y := walk(root); y >= 0 {
		return y
	}
	t.Fatalf("pane %s missing scroll in layout: %v", paneID, layout)
	return -1
}

func TestBuiltinSurfacesMetadataRingReuseAndPerPaneState(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "edit",
		`,"capabilities":["builtin-buffers","processes"]`)
	defer svc.closeAsync()

	// Capability negotiation advertises builtin-buffers and appends the
	// builtin surface kind before processes (keeping processes last).
	helloView := builtinReq(t, svc, ioc, `{"v":1,"id":"view","op":"view"}`)
	_ = helloView
	// Re-run hello to inspect its response fields directly.
	svc.handleLine(`{"v":1,"id":"hello2","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit","capabilities":["builtin-buffers","processes"]}`)
	h := ioc.lastResponse(t)
	caps, _ := h["capabilities"].([]any)
	foundCap := false
	for _, c := range caps {
		if c == "builtin-buffers" {
			foundCap = true
		}
	}
	if !foundCap {
		t.Fatalf("hello capabilities missing builtin-buffers: %v", caps)
	}
	kinds, _ := h["surface_kinds"].([]any)
	builtinIdx, procIdx := -1, -1
	for i, k := range kinds {
		if k == viewKindBuiltin {
			builtinIdx = i
		}
		if k == viewKindProcesses {
			procIdx = i
		}
	}
	if builtinIdx < 0 || procIdx != len(kinds)-1 || builtinIdx >= procIdx {
		t.Fatalf("surface_kinds ordering unexpected: %v", kinds)
	}

	// A default (non-processes) hello advertises the builtin kind; a
	// processes-only hello keeps the legacy list for the committed trace.
	hDefault := builtinReq(t, svc, ioc, `{"v":1,"id":"hello-default","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if hDefault["ok"] != true {
		t.Fatalf("default hello failed: %v", hDefault)
	}
	defaultKinds, _ := hDefault["surface_kinds"].([]any)
	defaultBuiltin := false
	for _, k := range defaultKinds {
		if k == viewKindBuiltin {
			defaultBuiltin = true
		}
	}
	if !defaultBuiltin {
		t.Fatalf("default hello surface_kinds missing builtin: %v", defaultKinds)
	}

	// Every listed built-in surface gets one stable persistent record with
	// canonical kind/surface/title/mode/restore policy metadata.
	ids := map[string]string{}
	for _, surface := range builtinSurfaceOrder {
		spec := builtinSurfaceSpecs[surface]
		r := builtinReq(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"open-%s","op":"builtin","surface":"%s"}`, surface, surface))
		wantTitle := spec.Title
		if spec.ByDir {
			if d, _ := r["dir"].(string); d != "" {
				wantTitle = spec.Title + ": " + d
			}
		}
		if r["ok"] != true || r["created"] != true || r["reused"] != false ||
			r["kind"] != viewKindBuiltin || r["surface"] != surface ||
			r["title"] != wantTitle || r["mode"] != builtinModeReadOnly ||
			r["restore_policy"] != spec.RestorePolicy {
			t.Fatalf("builtin open %s response = %v", surface, r)
		}
		id, _ := r["view_id"].(string)
		if id == "" {
			t.Fatalf("builtin open %s missing view_id", surface)
		}
		ids[surface] = id
		bt, _ := r["builtin"].(map[string]any)
		if bt == nil || bt["surface"] != surface || bt["mode"] != "read-only" ||
			bt["restore_policy"] != spec.RestorePolicy {
			t.Fatalf("builtin %s payload mismatch: %v", surface, bt)
		}
		view := r["view"].(map[string]any)
		sv := builtinViewSurface(t, view, id)
		if sv["kind"] != viewKindBuiltin || sv["surface"] != surface ||
			sv["title"] != wantTitle || sv["editable"] != false {
			t.Fatalf("surface %s metadata mismatch: %v", surface, sv)
		}
		if spec.ByDir {
			if bt["dir"] != r["dir"] || sv["current_dir"] != r["dir"] {
				t.Fatalf("surface %s per-dir metadata mismatch: %v %v",
					surface, sv, bt)
			}
		}
		sbt, _ := sv["builtin"].(map[string]any)
		if sbt == nil || sbt["surface"] != surface || sbt["mode"] != "read-only" ||
			sbt["restore_policy"] != spec.RestorePolicy {
			t.Fatalf("surface %s builtin payload mismatch: %v", surface, sbt)
		}
		ring := ringOf(t, r)
		if len(ring) == 0 || ring[0] != id {
			t.Fatalf("builtin %s not at ring front: %v", surface, ring)
		}
		if got := builtinCountKind(view, viewKindBuiltin); got != len(ids) {
			t.Fatalf("builtin record count after %s = %d, want %d", surface, got, len(ids))
		}
	}
	// Alias normalization reuses the canonical surface record.
	r := builtinReq(t, svc, ioc, `{"v":1,"id":"alias","op":"builtin","surface":"describe-buffer"}`)
	if r["ok"] != true || r["created"] != false || r["reused"] != true ||
		r["surface"] != builtinSurfaceDescribe || r["view_id"] != ids[builtinSurfaceDescribe] {
		t.Fatalf("builtin alias reuse response = %v", r)
	}

	// Re-running a built-in command reuses/focuses the existing record and
	// preserves live selection state instead of duplicating.
	aboutID := ids[builtinSurfaceAbout]
	r = builtinReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"about-sel","op":"builtin","action":"select","surface":"about","cursor":3,"selected":"row-007","line_count":50}`))
	if r["ok"] != true || r["changed"] != true || r["surface"] != builtinSurfaceAbout {
		t.Fatalf("builtin select response = %v", r)
	}
	bt, _ := r["builtin"].(map[string]any)
	if bt["cursor"].(float64) != 3 || bt["selected"] != "row-007" ||
		bt["line_count"].(float64) != 50 {
		t.Fatalf("builtin select payload = %v", bt)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"about-reuse","op":"builtin","surface":"about"}`)
	if r["ok"] != true || r["created"] != false || r["reused"] != true ||
		r["view_id"] != aboutID || r["focus"] != aboutID {
		t.Fatalf("builtin about reuse response = %v", r)
	}
	bt, _ = r["builtin"].(map[string]any)
	if bt["cursor"].(float64) != 3 || bt["selected"] != "row-007" {
		t.Fatalf("builtin reuse lost selection state: %v", bt)
	}
	if got := builtinCountKind(r["view"].(map[string]any), viewKindBuiltin); got != len(builtinSurfaceOrder) {
		t.Fatalf("builtin reuse duplicated view record: %d", got)
	}
	// Reusing another surface leaves the first record live in the ring.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"options-reuse","op":"builtin","surface":"options"}`)
	if r["ok"] != true || r["view_id"] != ids[builtinSurfaceOptions] || r["created"] != false {
		t.Fatalf("builtin options reuse response = %v", r)
	}
	ring := ringOf(t, r)
	aboutInRing := false
	for _, id := range ring {
		if id == aboutID {
			aboutInRing = true
		}
	}
	if !aboutInRing || svc.vm.byBuiltin[builtinSurfaceAbout] == nil {
		t.Fatalf("about record lost after options reuse: ring=%v", ring)
	}

	// Split exposes the same builtin view in two panes with independent
	// per-pane viewport scroll state.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"about","op":"builtin","surface":"about"}`)
	aboutPane1, _ := r["pane"].(string)
	r = builtinReq(t, svc, ioc,
		`{"v":1,"id":"about-split","op":"builtin","surface":"about","open_in":"split","orientation":"vertical"}`)
	if r["ok"] != true || r["created"] != false || r["view_id"] != aboutID {
		t.Fatalf("builtin split response = %v", r)
	}
	aboutPane2, _ := r["pane"].(string)
	if aboutPane1 == "" || aboutPane2 == "" || aboutPane1 == aboutPane2 {
		t.Fatalf("builtin split panes unexpected: %q / %q", aboutPane1, aboutPane2)
	}
	r = builtinReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"scroll1","op":"view-scroll","pane":"%s","y":5}`, aboutPane1))
	if r["ok"] != true || r["scroll"].(map[string]any)["y"].(float64) != 5 {
		t.Fatalf("builtin scroll pane1 response = %v", r)
	}
	r = builtinReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"scroll2","op":"view-scroll","pane":"%s","y":2}`, aboutPane2))
	if r["ok"] != true || r["scroll"].(map[string]any)["y"].(float64) != 2 {
		t.Fatalf("builtin scroll pane2 response = %v", r)
	}
	view := r["view"].(map[string]any)
	if y := builtinPaneScrollY(t, view, aboutPane1); y != 5 {
		t.Fatalf("builtin pane1 scroll = %v, want 5", y)
	}
	if y := builtinPaneScrollY(t, view, aboutPane2); y != 2 {
		t.Fatalf("builtin pane2 scroll = %v, want 2", y)
	}
	// Focusing the split view via builtin reuse preserves both pane scrolls.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"about-focus","op":"builtin","surface":"about"}`)
	if r["ok"] != true || r["view_id"] != aboutID || r["created"] != false {
		t.Fatalf("builtin focus split response = %v", r)
	}
	view = r["view"].(map[string]any)
	if y := builtinPaneScrollY(t, view, aboutPane1); y != 5 {
		t.Fatalf("builtin pane1 scroll changed after reuse: %v", y)
	}
	if y := builtinPaneScrollY(t, view, aboutPane2); y != 2 {
		t.Fatalf("builtin pane2 scroll changed after reuse: %v", y)
	}
	if got := builtinCountKind(view, viewKindBuiltin); got != len(builtinSurfaceOrder) {
		t.Fatalf("builtin split duplicated view record: %d", got)
	}
}

func TestBuiltinAboutReplaceDirBuryLifecycleAndClose(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("hello\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newBuiltinTestService(t, work, "command", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()

	// About -> replace pane with Dir listing: About stays in ring; burying Dir
	// returns to About with the same record/identity.
	r := builtinReq(t, svc, ioc, `{"v":1,"id":"about","op":"builtin","surface":"about"}`)
	if r["ok"] != true {
		t.Fatalf("open about failed: %v", r)
	}
	aboutID := r["view_id"].(string)
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":".","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	if dirID == "" || dirID == aboutID {
		t.Fatalf("open-dir did not replace about: %v", r)
	}
	ring := ringOf(t, r)
	if len(ring) < 2 || ring[0] != dirID || ring[1] != aboutID {
		t.Fatalf("about not preserved in ring after replace: %v", ring)
	}
	if svc.vm.byID[aboutID] == nil || svc.vm.byBuiltin[builtinSurfaceAbout] == nil {
		t.Fatal("about record destroyed by Dir replace")
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"bury-dir","op":"bury"}`)
	if r["ok"] != true || r["changed"] != true || r["focus"] != aboutID || r["buried"] != dirID {
		t.Fatalf("bury Dir response = %v", r)
	}
	if got := ringOf(t, r); len(got) < 2 || got[0] != aboutID {
		t.Fatalf("bury Dir ring = %v, want About front", got)
	}

	// Open edit file then close it, tab add/select/close, pane split/max/close
	// and bury/switch operations never destroy the About record.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"file","op":"open-file","path":"notes.txt","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	fileID, _ := r["view_id"].(string)
	if svc.vm.byID[aboutID] == nil {
		t.Fatal("about record destroyed by open-file replace")
	}
	for _, line := range []string{
		`{"v":1,"id":"tab-add","op":"tab","action":"add"}`,
		`{"v":1,"id":"tab-next","op":"tab","action":"next"}`,
		`{"v":1,"id":"tab-close","op":"tab","action":"close"}`,
	} {
		r = builtinReq(t, svc, ioc, line)
		if r["ok"] != false || r["code"] != "unsupported" || r["reason"] != "tabs_removed" {
			t.Fatalf("removed tab op response = %v", r)
		}
	}
	if svc.vm.byID[aboutID] == nil || len(svc.vm.tabs) != 1 ||
		svc.vm.tabs[0].ID != implicitTabID {
		t.Fatal("about record destroyed by removed tab ops")
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"close-file","op":"close-buffer","view":"`+fileID+`"}`)
	if r["ok"] != true || r["closed_kind"] != viewKindEditable {
		t.Fatalf("close file response = %v", r)
	}
	if svc.vm.byID[aboutID] == nil {
		t.Fatal("about record destroyed by closing another view")
	}

	// Save/revert guards treat built-ins as safe read-only/no-op views.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"focus-about","op":"builtin","surface":"about"}`)
	if r["ok"] != true || r["focus"] != aboutID {
		t.Fatalf("focus about failed: %v", r)
	}
	seqBefore := svc.seq
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"save","op":"save"}`)
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("save builtin response = %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"revert","op":"revert-buffer"}`)
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("revert builtin response = %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"save-all","op":"save-all"}`)
	if r["ok"] != true || r["seq"].(float64) != float64(seqBefore) {
		t.Fatalf("save-all builtin response = %v", r)
	}

	// Split then max/close pane lifecycle keeps the built-in record and view.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"split-about","op":"pane","action":"split"}`)
	if r["ok"] != true {
		t.Fatalf("pane split about failed: %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"max-about","op":"pane","action":"max"}`)
	if r["ok"] != true {
		t.Fatalf("pane max about failed: %v", r)
	}
	if svc.vm.byID[aboutID] == nil || svc.vm.byBuiltin[builtinSurfaceAbout] == nil {
		t.Fatal("about record destroyed by pane max/split")
	}

	// Replacing the active pane keeps About live detached in views/ring and
	// reopening the built-in reuses the same view ID (no tabs created).
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"file2","op":"open-file","path":"notes.txt","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("open-file replace failed: %v", r)
	}
	if svc.vm.byID[aboutID] == nil || svc.vm.byBuiltin[builtinSurfaceAbout] == nil {
		t.Fatal("open-file replace destroyed about record")
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"reopen-about","op":"builtin","surface":"about"}`)
	if r["ok"] != true || r["created"] != false || r["reused"] != true || r["view_id"] != aboutID {
		t.Fatalf("reopen about response = %v", r)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.tabs[0].ID != implicitTabID ||
		!svc.vm.isTabBarHidden() {
		t.Fatalf("builtin lifecycle created tab: tabs=%d", len(svc.vm.tabs))
	}

	// Normal close-buffer semantics remove the built-in from pane/ring/record;
	// a later open creates a fresh record.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"close-about","op":"close-buffer","view":"`+aboutID+`"}`)
	if r["ok"] != true || r["changed"] != true || r["closed_kind"] != viewKindBuiltin ||
		r["closed_builtin"] != builtinSurfaceAbout || r["closed_view_id"] != aboutID {
		t.Fatalf("close builtin response = %v", r)
	}
	if svc.vm.byID[aboutID] != nil || svc.vm.byBuiltin[builtinSurfaceAbout] != nil {
		t.Fatal("close-buffer left builtin record/index")
	}
	for _, id := range ringOf(t, r) {
		if id == aboutID {
			t.Fatalf("closed builtin still in ring: %v", ringOf(t, r))
		}
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"about-again","op":"builtin","surface":"about"}`)
	if r["ok"] != true || r["created"] != true || r["view_id"] == aboutID {
		t.Fatalf("reopen after close response = %v", r)
	}
}

func TestBuiltinRoleGuardsErrorsAndConflict(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "edit", "")
	defer svc.closeAsync()

	r := builtinReq(t, svc, ioc, `{"v":1,"id":"open","op":"builtin","surface":"about"}`)
	if r["ok"] != true {
		t.Fatalf("builtin open failed: %v", r)
	}
	aboutID := r["view_id"].(string)
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"file","op":"open-file","path":"x.txt","create":true}`)
	if r["ok"] != true {
		t.Fatalf("open created file failed: %v", r)
	}
	fileID := r["view_id"].(string)

	seq := svc.seq
	bad := []string{
		`{"v":1,"id":"bad-action","op":"builtin","action":"explode","surface":"about"}`,
		`{"v":1,"id":"missing-surface","op":"builtin"}`,
		`{"v":1,"id":"bad-surface","op":"builtin","surface":"secret-token"}`,
		`{"v":1,"id":"bad-type","op":"builtin","surface":7}`,
		`{"v":1,"id":"bad-open","op":"builtin","surface":"about","open_in":"elsewhere"}`,
		`{"v":1,"id":"bad-orient","op":"builtin","surface":"about","open_in":"split","orientation":"diagonal"}`,
		`{"v":1,"id":"bad-replace","op":"builtin","surface":"about","open_in":"split","replace":true}`,
		`{"v":1,"id":"sel-none","op":"builtin","action":"select","surface":"about"}`,
		`{"v":1,"id":"sel-cursor","op":"builtin","action":"select","surface":"about","cursor":-1}`,
		`{"v":1,"id":"sel-selected","op":"builtin","action":"select","surface":"about","selected":"bad\nvalue"}`,
		`{"v":1,"id":"sel-linecount","op":"builtin","action":"select","surface":"about","line_count":-2}`,
		`{"v":1,"id":"sel-notbuiltin","op":"builtin","action":"select","view":"` + fileID + `","cursor":1}`,
		`{"v":1,"id":"sel-missing","op":"builtin","action":"select","surface":"options","cursor":1}`,
	}
	for _, line := range bad {
		r = builtinReq(t, svc, ioc, line)
		if r["ok"] != false || r["no_mutation"] != true {
			t.Fatalf("bad builtin request %s response = %v", line, r)
		}
	}
	r = builtinReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"stale","op":"builtin","surface":"about","base_seq":%d}`, seq-1))
	if r["ok"] != false || r["code"] != "conflict" || r["current_seq"].(float64) != float64(seq) {
		t.Fatalf("stale builtin request response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("bad builtin requests mutated seq %d -> %d", seq, svc.seq)
	}
	if svc.vm.byID[aboutID] == nil || svc.vm.byID[fileID] == nil {
		t.Fatal("bad builtin requests mutated views")
	}

	// Read-only role is denied for builtin open/select with no mutation.
	ro, roioc := newBuiltinTestService(t, work, "read-only", "")
	defer ro.closeAsync()
	seq = ro.seq
	r = builtinReq(t, ro, roioc, `{"v":1,"id":"ro-open","op":"builtin","surface":"about"}`)
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only builtin response = %v", r)
	}
	if ro.seq != seq || len(ro.vm.views) != 0 {
		t.Fatalf("read-only builtin mutated state: seq=%d views=%d", ro.seq, len(ro.vm.views))
	}
}

func TestBuiltinRestorePolicyRoundTripAndValidation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "restore.txt"), []byte("restore\n"), 0666); err != nil {
		t.Fatal(err)
	}
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newBuiltinTestService(t, work, "command", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()
	svc.restorePath = restorePath

	const secretSelected = "TRICH_SECRET_SELECTED_SENTINEL"
	ids := map[string]string{}
	for _, surface := range builtinSurfaceOrder {
		r := builtinReq(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"open-%s","op":"builtin","surface":"%s"}`, surface, surface))
		if r["ok"] != true {
			t.Fatalf("open %s failed: %v", surface, r)
		}
		ids[surface] = r["view_id"].(string)
	}
	// Set live selection/cursor/line_count/scroll; selection must never persist.
	r := builtinReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"sel","op":"builtin","action":"select","surface":"about","cursor":4,"selected":"%s","line_count":80}`, secretSelected))
	if r["ok"] != true {
		t.Fatalf("select failed: %v", r)
	}
	paneID := r["view_id"].(string)
	_ = paneID
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"focus-about","op":"builtin","surface":"about"}`)
	if r["ok"] != true {
		t.Fatalf("focus about failed: %v", r)
	}
	pane := r["pane"].(string)
	r = builtinReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"scroll","op":"view-scroll","pane":"%s","y":11}`, pane))
	if r["ok"] != true {
		t.Fatalf("scroll failed: %v", r)
	}
	// Open Man/VC/Messages also gets a second split/tab layout so layout and
	// ring order restore is exercised.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"man-split","op":"builtin","surface":"man","open_in":"split","orientation":"horizontal"}`)
	if r["ok"] != true {
		t.Fatalf("man split failed: %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"open-file","op":"open-file","path":"restore.txt","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("open restore file failed: %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"rs","op":"restore-save"}`)
	if r["ok"] != true {
		t.Fatalf("restore-save failed: %v", r)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, secretSelected) {
		t.Fatal("restore persisted live builtin selection")
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	views := raw["views"].([]any)
	builtinSeen := 0
	for _, it := range views {
		rv := it.(map[string]any)
		if rv["kind"] != viewKindBuiltin {
			if _, has := rv["builtin"]; has {
				t.Fatalf("non-builtin view emitted builtin field: %v", rv)
			}
			continue
		}
		builtinSeen++
		surface := rv["surface"].(string)
		spec, ok := normalizeBuiltinSurface(surface)
		if !ok || spec.Surface != surface {
			t.Fatalf("restore builtin surface invalid: %v", rv)
		}
		if rv["title"] != spec.Title {
			t.Fatalf("restore builtin title mismatch: %v", rv)
		}
		bt, _ := rv["builtin"].(map[string]any)
		if bt == nil || bt["surface"] != surface || bt["mode"] != "read-only" ||
			bt["restore_policy"] != spec.RestorePolicy {
			t.Fatalf("restore builtin metadata mismatch: %v", rv)
		}
		for _, forbidden := range []string{"cursor", "selected", "line_count", "content", "text", "path"} {
			if _, has := bt[forbidden]; has {
				t.Fatalf("restore builtin persisted transient field %s: %v", forbidden, bt)
			}
		}
	}
	if builtinSeen != len(builtinSurfaceOrder) {
		t.Fatalf("restore builtin views = %d, want %d", builtinSeen, len(builtinSurfaceOrder))
	}
	// Save exact restored ring/scrolls before load.
	origRing := svc.vm.ringSnapshot()
	origFocus := svc.vm.focus

	// Round-trip into a fresh service with the same context/work.
	svc2, ioc2 := newBuiltinTestService(t, work, "command", `,"capabilities":["builtin-buffers"]`)
	defer svc2.closeAsync()
	svc2.restorePath = restorePath
	if loaded, lerr := svc2.loadRestoreIfExists(restorePath); lerr != nil || !loaded {
		t.Fatalf("restore load failed: loaded=%v err=%v", loaded, lerr)
	}
	r = builtinReq(t, svc2, ioc2, `{"v":1,"id":"v","op":"view"}`)
	if r["ok"] != true {
		t.Fatalf("restored view failed: %v", r)
	}
	v := r["view"].(map[string]any)
	if gotRing := ringOf(t, r); fmt.Sprint(gotRing) != fmt.Sprint(origRing) {
		t.Fatalf("restored ring = %v, want %v", gotRing, origRing)
	}
	if v["active_view"] != origFocus {
		t.Fatalf("restored focus = %v, want %v", v["active_view"], origFocus)
	}
	if got := builtinCountKind(v, viewKindBuiltin); got != len(builtinSurfaceOrder) {
		t.Fatalf("restored builtin view count = %d, want %d", got, len(builtinSurfaceOrder))
	}
	for _, surface := range builtinSurfaceOrder {
		id := ids[surface]
		sv := builtinViewSurface(t, v, id)
		spec := builtinSurfaceSpecs[surface]
		wantTitle := spec.Title
		if bt0, ok := sv["builtin"].(map[string]any); ok && spec.ByDir {
			if d, _ := bt0["dir"].(string); d != "" {
				wantTitle = spec.Title + ": " + d
			}
		}
		if sv["surface"] != surface || sv["title"] != wantTitle {
			t.Fatalf("restored builtin %s metadata mismatch: %v", surface, sv)
		}
		bt := sv["builtin"].(map[string]any)
		if bt["mode"] != "read-only" || bt["restore_policy"] != builtinSurfaceSpecs[surface].RestorePolicy {
			t.Fatalf("restored builtin %s state mismatch: %v", surface, bt)
		}
		if c, _ := bt["cursor"].(float64); c != 0 {
			t.Fatalf("restored builtin cursor should reset 0: %v", bt)
		}
		if _, has := bt["selected"]; has {
			t.Fatalf("restored builtin selection should be empty: %v", bt)
		}
	}
	// Pane scroll was restored for the host-rendered builtin.
	if y := builtinPaneScrollY(t, v, pane); y != 11 {
		t.Fatalf("restored builtin pane scroll = %v, want 11", y)
	}
	// Re-running builtin open in restored service reuses restored record.
	r = builtinReq(t, svc2, ioc2, `{"v":1,"id":"reuse","op":"builtin","surface":"about"}`)
	if r["ok"] != true || r["created"] != false || r["view_id"] != ids[builtinSurfaceAbout] {
		t.Fatalf("restored builtin reuse response = %v", r)
	}

	// Tampered restore validation: unknown surface skips safely, mode/policy/
	// title salvage to canonical defaults, duplicate skips, secrets never leak.
	mkBase := func(mut func(rf map[string]any)) []byte {
		cp := map[string]any{}
		rawBytes, _ := json.Marshal(rawRestoreMap(t, data))
		if err := json.Unmarshal(rawBytes, &cp); err != nil {
			t.Fatal(err)
		}
		mut(cp)
		out, _ := json.Marshal(cp)
		return out
	}
	// 1) Unknown surface with secret path-like value: skipped + reason only.
	badSurface := mkBase(func(rf map[string]any) {
		for _, it := range rf["views"].([]any) {
			rv := it.(map[string]any)
			if rv["kind"] == viewKindBuiltin && rv["surface"] == "about" {
				rv["surface"] = "/secret/path/TRICH_SECRET_SURFACE"
			}
		}
	})
	bs, _ := newBuiltinTestService(t, work, "command", "")
	defer bs.closeAsync()
	if err := bs.loadRestoreBytes(badSurface); err != nil {
		t.Fatalf("bad builtin surface should salvage skip, got error: %v", err)
	}
	if bs.vm.byBuiltin[builtinSurfaceAbout] != nil {
		t.Fatal("invalid builtin surface restored")
	}
	if bs.restoreSalvage.empty() || strings.Contains(bs.restoreSalvage.summaryLine(), "TRICH_SECRET_SURFACE") {
		t.Fatalf("bad builtin surface salvage mismatch/leak: %s", bs.restoreSalvage.summaryLine())
	}
	// 2) Invalid mode/policy/title salvage to canonical read-only defaults.
	badMeta := mkBase(func(rf map[string]any) {
		for _, it := range rf["views"].([]any) {
			rv := it.(map[string]any)
			if rv["kind"] == viewKindBuiltin && rv["surface"] == "options" {
				rv["title"] = "TRICH_SECRET_TITLE"
				bt := rv["builtin"].(map[string]any)
				bt["mode"] = "edit"
				bt["restore_policy"] = "trich-secret-policy"
			}
		}
	})
	bm, _ := newBuiltinTestService(t, work, "command", "")
	defer bm.closeAsync()
	if err := bm.loadRestoreBytes(badMeta); err != nil {
		t.Fatalf("bad builtin metadata should repair, got error: %v", err)
	}
	optRec := bm.vm.byBuiltin[builtinSurfaceOptions]
	if optRec == nil || optRec.Title != "Options" || optRec.Builtin.Mode != builtinModeReadOnly ||
		optRec.Builtin.RestorePolicy != builtinRestoreIdentity {
		t.Fatalf("repaired builtin metadata mismatch: %+v", optRec)
	}
	if strings.Contains(bm.restoreSalvage.summaryLine(), "TRICH_SECRET_TITLE") ||
		strings.Contains(bm.restoreSalvage.summaryLine(), "trich-secret-policy") {
		t.Fatalf("salvage echoed untrusted builtin metadata: %s", bm.restoreSalvage.summaryLine())
	}
	// 3) Duplicate builtin surface skips the second record.
	dup := mkBase(func(rf map[string]any) {
		vs := rf["views"].([]any)
		var clone map[string]any
		for _, it := range vs {
			rv := it.(map[string]any)
			if rv["kind"] == viewKindBuiltin && rv["surface"] == "about" {
				clone = map[string]any{}
				for k, v := range rv {
					clone[k] = v
				}
				clone["id"] = "view-999"
				break
			}
		}
		rf["views"] = append(vs, clone)
	})
	bd, _ := newBuiltinTestService(t, work, "command", "")
	defer bd.closeAsync()
	if err := bd.loadRestoreBytes(dup); err != nil {
		t.Fatalf("duplicate builtin view should salvage skip, got error: %v", err)
	}
	if bd.vm.byID["view-999"] != nil || bd.vm.byBuiltin[builtinSurfaceAbout] == nil {
		t.Fatal("duplicate builtin view not skipped")
	}
	// 4) Builtin field on a non-builtin view is quarantined.
	wrongTargetID := ""
	wrongField := mkBase(func(rf map[string]any) {
		for _, it := range rf["views"].([]any) {
			rv := it.(map[string]any)
			if rv["kind"] == viewKindEditable {
				wrongTargetID, _ = rv["id"].(string)
				rv["builtin"] = map[string]any{"surface": "about", "mode": "read-only"}
				break
			}
		}
	})
	wf, _ := newBuiltinTestService(t, work, "command", "")
	defer wf.closeAsync()
	if err := wf.loadRestoreBytes(wrongField); err != nil {
		t.Fatalf("wrong-kind builtin field should salvage skip, got error: %v", err)
	}
	if wrongTargetID == "" || wf.vm.byID[wrongTargetID] != nil {
		t.Fatalf("editable view with builtin field was not skipped: id=%q", wrongTargetID)
	}
	if !strings.Contains(wf.restoreSalvage.summaryLine(), "invalid_builtin_field") {
		t.Fatalf("wrong-kind builtin field missing salvage reason: %s", wf.restoreSalvage.summaryLine())
	}
	// 5) Builtin view missing builtin object is skipped.
	missing := mkBase(func(rf map[string]any) {
		for _, it := range rf["views"].([]any) {
			rv := it.(map[string]any)
			if rv["kind"] == viewKindBuiltin && rv["surface"] == "about" {
				delete(rv, "builtin")
			}
		}
	})
	ms, _ := newBuiltinTestService(t, work, "command", "")
	defer ms.closeAsync()
	if err := ms.loadRestoreBytes(missing); err != nil {
		t.Fatalf("missing builtin metadata should salvage skip, got error: %v", err)
	}
	if ms.vm.byBuiltin[builtinSurfaceAbout] != nil {
		t.Fatal("builtin view without metadata restored")
	}
	// 6) Secret/unknown content field inside builtin object rejects
	// transactionally without echoing the secret.
	const restoreSecret = "TRICH_SECRET_RESTORE_CONTENT"
	extraContent := mkBase(func(rf map[string]any) {
		for _, it := range rf["views"].([]any) {
			rv := it.(map[string]any)
			if rv["kind"] == viewKindBuiltin {
				rv["builtin"].(map[string]any)["content"] = restoreSecret
				break
			}
		}
	})
	ec, _ := newBuiltinTestService(t, work, "command", "")
	defer ec.closeAsync()
	err = ec.loadRestoreBytes(extraContent)
	if err == nil {
		t.Fatal("builtin restore content field unexpectedly accepted")
	}
	if strings.Contains(err.Error(), restoreSecret) {
		t.Fatalf("restore error leaked secret content: %v", err)
	}
	if len(ec.vm.views) != 0 {
		t.Fatal("rejected restore mutated live state")
	}
}

func rawRestoreMap(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
