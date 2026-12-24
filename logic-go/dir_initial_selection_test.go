package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewDirSelectsFirstEntityNotParentRow(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "b.txt"), []byte("b\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-sub","op":"open-dir","path":"sub"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir sub failed: %v", r)
	}
	rec := svc.vm.byDirPath["sub"]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing sub dir view")
	}
	if dirParentOffset(rec.Dir) != 1 {
		t.Fatalf("sub dir parent offset = %d, want 1", dirParentOffset(rec.Dir))
	}
	if rec.Dir.Cursor != 1 {
		t.Fatalf("new dir cursor = %d, want first entity row 1", rec.Dir.Cursor)
	}
	row, ok := svc.dirSelectedRow(rec.Dir)
	if ok == false || row.Kind == "parent" || row.ID == "dir:.." {
		t.Fatalf("new dir selected row = %+v ok=%v, want first entity", row, ok)
	}
	// Creating a root listing without a parent row still selects row 0.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-root","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir root failed: %v", r)
	}
	root := svc.vm.byDirPath["."]
	if root == nil || root.Dir == nil || root.Dir.Cursor != 0 {
		t.Fatalf("root dir initial cursor mismatch: %+v", root)
	}
	// Empty nested listing clamps to its only parent row instead of an
	// out-of-range first-entity cursor.
	if err := os.MkdirAll(filepath.Join(work, "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-empty","op":"open-dir","path":"empty"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir empty failed: %v", r)
	}
	empty := svc.vm.byDirPath["empty"]
	if empty == nil || empty.Dir == nil || empty.Dir.Cursor != 0 {
		t.Fatalf("empty dir cursor mismatch: %+v", empty)
	}
}
