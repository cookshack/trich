package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuiltinTestBufSurfaceMetadata validates the todo 173 service slice:
// test-buf is a canonical read-only persistent built-in titled "Test Buf" with
// deterministic identity restore semantics and normal builtin lifecycle.
func TestBuiltinTestBufSurfaceMetadata(t *testing.T) {
	t.Parallel()
	spec, ok := normalizeBuiltinSurface("test-buf")
	if !ok {
		t.Fatal("normalizeBuiltinSurface(test-buf) rejected canonical surface")
	}
	if builtinSurfaceTestBuf != "test-buf" {
		t.Fatalf("test-buf constant mismatch: %q", builtinSurfaceTestBuf)
	}
	if spec.Surface != builtinSurfaceTestBuf ||
		spec.Title != "Test Buf" || spec.RestorePolicy != builtinRestoreIdentity {
		t.Fatalf("test-buf spec mismatch: %+v", spec)
	}
	found := false
	for _, surface := range builtinSurfaceOrder {
		if surface == builtinSurfaceTestBuf {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("test-buf missing from builtinSurfaceOrder: %v", builtinSurfaceOrder)
	}

	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()

	r := builtinReq(t, svc, ioc, `{"v":1,"id":"bad","op":"builtin","surface":"test-buffer"}`)
	if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true {
		t.Fatalf("rejected test-buffer alias response = %v", r)
	}
	supported, _ := r["supported"].([]any)
	seenTestBuf := false
	for _, s := range supported {
		if s == builtinSurfaceTestBuf {
			seenTestBuf = true
		}
	}
	if !seenTestBuf {
		t.Fatalf("supported surfaces missing test-buf: %v", supported)
	}
	if msg, _ := r["error"].(string); !strings.Contains(msg, "test-buf") {
		t.Fatalf("supported error message missing test-buf: %q", msg)
	}
}

func TestBuiltinTestBufLifecycleAndRestore(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newBuiltinTestService(t, work, "command", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()
	svc.restorePath = restorePath

	r := builtinReq(t, svc, ioc, `{"v":1,"id":"open","op":"builtin","surface":"test-buf"}`)
	if r["ok"] != true || r["created"] != true || r["reused"] != false ||
		r["kind"] != viewKindBuiltin || r["surface"] != "test-buf" ||
		r["title"] != "Test Buf" || r["mode"] != builtinModeReadOnly ||
		r["restore_policy"] != builtinRestoreIdentity {
		t.Fatalf("test-buf open response = %v", r)
	}
	viewID := r["view_id"].(string)
	pane := r["pane"].(string)
	sv := builtinViewSurface(t, r["view"].(map[string]any), viewID)
	if sv["kind"] != viewKindBuiltin || sv["surface"] != "test-buf" ||
		sv["title"] != "Test Buf" || sv["editable"] != false {
		t.Fatalf("test-buf surface metadata = %v", sv)
	}
	if ring := ringOf(t, r); len(ring) == 0 || ring[0] != viewID {
		t.Fatalf("test-buf not at ring front: %v", ring)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.tabs[0].ID != implicitTabID || !svc.vm.isTabBarHidden() {
		t.Fatalf("test-buf open created a tab: %v", svc.vm.tabs)
	}

	// Live selection state is bounded and preserved across singleton reuse.
	r = builtinReq(t, svc, ioc,
		`{"v":1,"id":"sel","op":"builtin","action":"select","surface":"test-buf","cursor":7,"selected":"The End.","line_count":120}`)
	if r["ok"] != true || r["changed"] != true || r["surface"] != "test-buf" {
		t.Fatalf("test-buf select response = %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"reuse","op":"builtin","surface":"test-buf"}`)
	if r["ok"] != true || r["created"] != false || r["reused"] != true || r["view_id"] != viewID {
		t.Fatalf("test-buf reuse response = %v", r)
	}
	bt := r["builtin"].(map[string]any)
	if bt["cursor"].(float64) != 7 || bt["selected"] != "The End." ||
		bt["line_count"].(float64) != 120 || bt["mode"] != builtinModeReadOnly ||
		bt["restore_policy"] != builtinRestoreIdentity {
		t.Fatalf("test-buf reuse lost state: %v", bt)
	}

	// Split duplicates the same view ID with independent pane scroll.
	r = builtinReq(t, svc, ioc,
		`{"v":1,"id":"split","op":"builtin","surface":"test-buf","open_in":"split","orientation":"vertical"}`)
	if r["ok"] != true || r["created"] != false || r["view_id"] != viewID {
		t.Fatalf("test-buf split response = %v", r)
	}
	pane2 := r["pane"].(string)
	if pane2 == "" || pane2 == pane {
		t.Fatalf("test-buf split pane unexpected: %q / %q", pane, pane2)
	}
	r = builtinReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"scroll","op":"view-scroll","pane":"%s","y":9}`, pane))
	if r["ok"] != true {
		t.Fatalf("test-buf scroll failed: %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"focus","op":"builtin","surface":"test-buf"}`)
	if r["ok"] != true || r["view_id"] != viewID {
		t.Fatalf("test-buf focus response = %v", r)
	}
	view := r["view"].(map[string]any)
	if y := builtinPaneScrollY(t, view, pane); y != 9 {
		t.Fatalf("test-buf scroll changed after split/focus: %v", y)
	}
	if builtinCountKind(view, viewKindBuiltin) != 1 {
		t.Fatalf("test-buf duplicated view record: %v", view["views"])
	}

	// Read-only guards: save/revert refuse without mutating state.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"save","op":"save"}`)
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("test-buf save response = %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"revert","op":"revert-buffer"}`)
	if r["ok"] != false || r["code"] != "read_only_view" {
		t.Fatalf("test-buf revert response = %v", r)
	}

	// Restore persists canonical identity/metadata only (no live selection).
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"rs","op":"restore-save"}`)
	if r["ok"] != true {
		t.Fatalf("test-buf restore-save failed: %v", r)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "The End.") {
		t.Fatal("test-buf restore persisted live selection")
	}
	svc2, ioc2 := newBuiltinTestService(t, work, "command", `,"capabilities":["builtin-buffers"]`)
	defer svc2.closeAsync()
	svc2.restorePath = restorePath
	if loaded, lerr := svc2.loadRestoreIfExists(restorePath); lerr != nil || !loaded {
		t.Fatalf("test-buf restore load failed: loaded=%v err=%v", loaded, lerr)
	}
	r = builtinReq(t, svc2, ioc2, `{"v":1,"id":"reopen","op":"builtin","surface":"test-buf"}`)
	if r["ok"] != true || r["created"] != false || r["reused"] != true ||
		r["view_id"] != viewID || r["title"] != "Test Buf" ||
		r["restore_policy"] != builtinRestoreIdentity {
		t.Fatalf("test-buf restored reuse response = %v", r)
	}

	// Keep another live view so close-buffer can remove test-buf
	// record/index/ring; reopening then creates a fresh ID.
	r = builtinReq(t, svc2, ioc2, `{"v":1,"id":"file","op":"open-file","path":"keep.txt","create":true}`)
	if r["ok"] != true {
		t.Fatalf("open file before close failed: %v", r)
	}
	r = builtinReq(t, svc2, ioc2,
		fmt.Sprintf(`{"v":1,"id":"close","op":"close-buffer","view":"%s"}`, viewID))
	if r["ok"] != true || r["changed"] != true || r["closed_kind"] != viewKindBuiltin ||
		r["closed_builtin"] != "test-buf" || r["closed_view_id"] != viewID {
		t.Fatalf("test-buf close response = %v", r)
	}
	if svc2.vm.byID[viewID] != nil || svc2.vm.byBuiltin[builtinSurfaceTestBuf] != nil {
		t.Fatal("test-buf close left record/index")
	}
	r = builtinReq(t, svc2, ioc2, `{"v":1,"id":"again","op":"builtin","surface":"test-buf"}`)
	if r["ok"] != true || r["created"] != true || r["view_id"] == viewID {
		t.Fatalf("test-buf reopen after close response = %v", r)
	}
}

func TestBuiltinTestBufRoleAndSelectValidation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "read-only", "")
	defer svc.closeAsync()
	seq := svc.seq
	r := builtinReq(t, svc, ioc, `{"v":1,"id":"ro","op":"builtin","surface":"test-buf"}`)
	if r["ok"] != false || r["code"] != "capability_denied" {
		t.Fatalf("read-only test-buf open response = %v", r)
	}
	if svc.seq != seq || len(svc.vm.views) != 0 {
		t.Fatalf("read-only test-buf open mutated state: seq=%d views=%d", svc.seq, len(svc.vm.views))
	}

	editSvc, editIOC := newBuiltinTestService(t, work, "edit", "")
	defer editSvc.closeAsync()
	r = builtinReq(t, editSvc, editIOC, `{"v":1,"id":"open","op":"builtin","surface":"test-buf"}`)
	if r["ok"] != true {
		t.Fatalf("edit test-buf open failed: %v", r)
	}
	seq = editSvc.seq
	r = builtinReq(t, editSvc, editIOC,
		`{"v":1,"id":"bad-select","op":"builtin","action":"select","surface":"test-buf","cursor":1000001}`)
	if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true {
		t.Fatalf("out-of-range test-buf select response = %v", r)
	}
	if editSvc.seq != seq {
		t.Fatalf("bad test-buf select mutated seq: %d -> %d", seq, editSvc.seq)
	}
}
