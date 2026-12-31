package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuryRestoresEditableViewportPlace covers the owner-visible sequence:
// read a source buffer away from its point, open an interrupting buffer, bury
// it, and return to the source buffer at the same viewport (not reset to the
// top or recentered on the point).
func TestBuryRestoresEditableViewportPlace(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	var code strings.Builder
	for i := 1; i <= 160; i++ {
		fmt.Fprintf(&code, "code line %03d\n", i)
	}
	if err := os.WriteFile(filepath.Join(work, "code.go"), []byte(code.String()), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "other.txt"), []byte("interrupt\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	svc.core.Cols = 60
	svc.core.Rows = 12

	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-code","op":"open-file","path":"code.go"}`)
	if r["ok"] != true {
		t.Fatalf("open code.go failed: %v", r)
	}
	codeID, _ := r["view_id"].(string)
	p := svc.vm.activePaneState()
	if p == nil || p.View != codeID {
		t.Fatalf("code.go not active in pane: %+v", p)
	}

	// Put the point somewhere near the top, then scroll far away from it.
	pointBefore := -1
	if rec := svc.vm.byID[codeID]; rec != nil {
		for i := range svc.core.Buffers {
			if svc.core.Buffers[i].ID == rec.BufferID {
				svc.core.Buffers[i].Point = 18
				pointBefore = svc.core.Buffers[i].Point
				break
			}
		}
	}
	if pointBefore != 18 {
		t.Fatalf("code.go point = %d, want 18", pointBefore)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(
		`{"v":1,"id":"scroll-code","op":"view-scroll","pane":%q,"y":95}`, p.ID))
	if r["ok"] != true || p.ScrollY != 95 {
		t.Fatalf("scroll code.go failed: %v y=%d", r, p.ScrollY)
	}

	// Open an interrupting buffer in the same pane: the code buffer's place
	// must be stashed rather than leaked into the new buffer.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-other","op":"open-file","path":"other.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open other.txt failed: %v", r)
	}
	otherID, _ := r["view_id"].(string)
	if otherID == "" || otherID == codeID {
		t.Fatalf("other.txt view id = %q, code id = %q", otherID, codeID)
	}
	if p.ScrollY != 0 || p.ScrollX != 0 {
		t.Fatalf("other.txt inherited code viewport: x=%d y=%d", p.ScrollX, p.ScrollY)
	}

	// Bury the interruption and return to code.go.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"bury-other","op":"bury"}`)
	if r["ok"] != true || r["focus"] != codeID {
		t.Fatalf("bury other.txt did not return to code.go: %v focus=%q", r, r["focus"])
	}
	if p.View != codeID || p.ScrollY != 95 || p.ScrollX != 0 {
		t.Fatalf("return lost code.go viewport: view=%q x=%d y=%d",
			p.View, p.ScrollX, p.ScrollY)
	}
	pointAfter := -1
	if rec := svc.vm.byID[codeID]; rec != nil {
		for _, b := range svc.core.Buffers {
			if b.ID == rec.BufferID {
				pointAfter = b.Point
				break
			}
		}
	}
	if pointAfter != pointBefore {
		t.Fatalf("return moved point: got %d, want %d", pointAfter, pointBefore)
	}
}
