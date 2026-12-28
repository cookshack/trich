package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBufferSearchLinesBuffersAndSearchOpen(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("first Needle line\nsecond line\nthird needle\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "b.txt"), []byte("other needle\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "c.txt"), []byte("sub needle\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`); r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	// Workspace search recurse=false excludes subdirectories; default true.
	r := wsSearch(t, svc, ioc, map[string]any{"id": "nr", "op": "workspace-search", "query": "needle", "recurse": false})
	if r["ok"] != true || r["match_count"].(float64) != 2 {
		t.Fatalf("nonrecursive workspace search = %v", r)
	}
	r = wsSearch(t, svc, ioc, map[string]any{"id": "rec", "op": "workspace-search", "query": "needle"})
	if r["ok"] != true || r["match_count"].(float64) != 3 {
		t.Fatalf("recursive workspace search = %v", r)
	}
	// Search buffers: case-insensitive by default across open buffers.
	r = wsSearch(t, svc, ioc, map[string]any{"id": "bufs", "op": "workspace-search", "scope": "buffers", "query": "needle"})
	if r["ok"] != true || r["scope"] != "buffers" || r["match_count"].(float64) != 3 {
		t.Fatalf("buffer search = %v", r)
	}
	ms := wsMatches(t, r)
	if ms[0]["name"] != "a.txt" || ms[0]["line"] != float64(1) ||
		ms[0]["view_id"] == "" || ms[0]["buffer_id"] == float64(0) {
		t.Fatalf("buffer match metadata mismatch: %v", ms[0])
	}
	if row, _ := ms[0]["row"].(float64); row != 0 {
		t.Fatalf("buffer match row = %v want 0", ms[0]["row"])
	}
	// Search lines on focused b.txt.
	r = wsSearch(t, svc, ioc, map[string]any{"id": "lines", "op": "workspace-search", "scope": "lines", "query": "needle"})
	if r["ok"] != true || r["scope"] != "lines" || r["match_count"].(float64) != 1 {
		t.Fatalf("line search = %v", r)
	}
	lm := wsMatches(t, r)
	viewID, _ := lm[0]["view_id"].(string)
	if lm[0]["name"] != "b.txt" || lm[0]["line"] != float64(1) || viewID == "" {
		t.Fatalf("line match metadata mismatch: %v", lm[0])
	}
	// search-open jumps to the target view/offset.
	resp := revealReq(t, svc, ioc,
		`{"v":1,"id":"jump","op":"search-open","view":"`+viewID+`","offset":6}`)
	if resp["ok"] != true || resp["view_id"] != viewID || resp["line"].(float64) != 0 || resp["col"].(float64) != 6 {
		t.Fatalf("search-open response = %v", resp)
	}
	if b := curBuf(svc.core); b == nil || b.Name != "b.txt" || b.Point != 6 {
		t.Fatalf("search-open point mismatch: %+v", b)
	}
	// search-open split creates a second pane showing the target.
	resp = revealReq(t, svc, ioc,
		`{"v":1,"id":"jump-split","op":"search-open","view":"`+viewID+`","offset":0,"open_in":"split"}`)
	if resp["ok"] != true {
		t.Fatalf("search-open split failed: %v", resp)
	}
	if len(svc.vm.allPanes()) != 2 {
		t.Fatalf("search-open split panes = %d want 2", len(svc.vm.allPanes()))
	}
}
