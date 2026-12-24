package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPaneContentRowsGeometryAndEditableBottomScroll verifies the additive
// per-pane content/modeline geometry and that editable scroll clamps against
// rows below the pane modeline so bottom-end scroll reaches the final line.
func TestPaneContentRowsGeometryAndEditableBottomScroll(t *testing.T) {
	work := t.TempDir()
	var lines []string
	for i := 0; i < 36; i++ {
		lines = append(lines, fmt.Sprintf("line-%03d", i))
	}
	if err := os.WriteFile(filepath.Join(work, "many.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()

	r := revealReq(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"many.txt","base":"workspace"}`)
	if r["ok"] != true {
		t.Fatalf("open fail: %v", r)
	}
	view := r["view"].(map[string]any)
	root := view["layout"].(map[string]any)["root"].(map[string]any)
	paneID := root["id"].(string)
	rect := root["rect"].(map[string]any)
	rawRows := int(rect["rows"].(float64))
	vp := root["viewport"].(map[string]any)
	if int(vp["rows"].(float64)) != rawRows {
		t.Fatalf("raw viewport rows changed: %v", vp)
	}
	if got := int(vp["modeline_rows"].(float64)); got != paneModelineRows {
		t.Fatalf("modeline_rows = %d want %d: %v", got, paneModelineRows, vp)
	}
	contentRows := int(vp["content_rows"].(float64))
	if contentRows != rawRows-paneModelineRows || contentRows < 1 {
		t.Fatalf("content_rows = %d want %d: %v", contentRows, rawRows-paneModelineRows, vp)
	}
	lineCount := 37 // 36 lines joined + trailing newline
	scroll := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"bottom","op":"view-scroll","pane":"%s","y":100000}`, paneID))
	if scroll["ok"] != true {
		t.Fatalf("scroll fail: %v", scroll)
	}
	wantBottom := lineCount - contentRows
	gotY := int(scroll["scroll"].(map[string]any)["y"].(float64))
	if gotY != wantBottom {
		t.Fatalf("editable bottom clamp y=%d want %d (raw rows would be %d)",
			gotY, wantBottom, lineCount-rawRows)
	}
	if wantBottom <= lineCount-rawRows {
		t.Fatalf("fixture does not distinguish content-row clamp: %d", wantBottom)
	}
	sv2 := scroll["view"].(map[string]any)
	root2 := sv2["layout"].(map[string]any)["root"].(map[string]any)
	if got := int(root2["scroll"].(map[string]any)["y"].(float64)); got != wantBottom {
		t.Fatalf("layout scroll y=%d want %d", got, wantBottom)
	}
	if got := int(root2["viewport"].(map[string]any)["first_line"].(float64)); got != wantBottom {
		t.Fatalf("layout first_line=%d want %d", got, wantBottom)
	}
	for _, raw := range sv2["views"].([]any) {
		sv := raw.(map[string]any)
		if sv["kind"] != viewKindEditable {
			continue
		}
		vvp := sv["viewport"].(map[string]any)
		if int(vvp["content_rows"].(float64)) != contentRows ||
			int(vvp["modeline_rows"].(float64)) != paneModelineRows {
			t.Fatalf("surface viewport metadata mismatch: %v", vvp)
		}
		if int(sv["scroll"].(map[string]any)["y"].(float64)) != wantBottom ||
			int(vvp["first_line"].(float64)) != wantBottom {
			t.Fatalf("surface scroll/viewport mismatch: scroll=%v viewport=%v",
				sv["scroll"], vvp)
		}
	}
	// Windowed snapshots keep the same geometry and include the final line.
	win := svc.buildServiceViewMode(true)
	for _, ev := range win.Views {
		if ev.Kind != viewKindEditable || ev.Window == nil {
			continue
		}
		if ev.Viewport.ContentRows != contentRows || ev.Viewport.ModelineRows != paneModelineRows {
			t.Fatalf("windowed viewport metadata mismatch: %+v", ev.Viewport)
		}
		if ev.Window.StartLine > wantBottom || ev.Window.LineCount != lineCount {
			t.Fatalf("windowed view missing bottom range: %+v", ev.Window)
		}
		foundFinal := false
		for _, l := range ev.Window.Lines {
			if l == "line-035" {
				foundFinal = true
				break
			}
		}
		if !foundFinal {
			t.Fatalf("windowed bottom missing final content line: %+v", ev.Window)
		}
	}
}

// TestPaneContentRowsSplitIndependence checks that horizontal split panes of
// different heights clamp the same view independently using their own content
// rows (raw rect rows minus the modeline row).
func TestPaneContentRowsSplitIndependence(t *testing.T) {
	work := t.TempDir()
	writeSplitTestFiles(t, work, "shared.txt")
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()

	r := splitReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "shared.txt", "base": "workspace"})
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	viewID := r["view_id"].(string)
	lineCount := 41 // 40 lines + trailing newline
	r = splitReq(t, svc, ioc, map[string]any{
		"op": "pane", "action": "split", "orientation": "horizontal", "view": viewID,
	})
	if r["ok"] != true {
		t.Fatalf("split failed: %v", r)
	}
	r = splitReq(t, svc, ioc, map[string]any{
		"op": "pane", "action": "resize", "split": "root", "ratio": 0.75,
	})
	if r["ok"] != true {
		t.Fatalf("resize failed: %v", r)
	}
	root := r["view"].(map[string]any)["layout"].(map[string]any)["root"].(map[string]any)
	children := root["children"].([]any)
	if len(children) != 2 {
		t.Fatalf("split children=%d", len(children))
	}
	p0 := children[0].(map[string]any)
	p1 := children[1].(map[string]any)
	id0, id1 := p0["id"].(string), p1["id"].(string)
	rows0 := int(p0["rect"].(map[string]any)["rows"].(float64))
	rows1 := int(p1["rect"].(map[string]any)["rows"].(float64))
	if rows0 == rows1 {
		t.Fatalf("resize fixture did not create different pane heights: %d/%d", rows0, rows1)
	}
	want0 := lineCount - (rows0 - paneModelineRows)
	want1 := lineCount - (rows1 - paneModelineRows)
	scroll0 := splitReq(t, svc, ioc, map[string]any{"op": "view-scroll", "pane": id0, "y": 100000})
	if scroll0["ok"] != true || int(scroll0["scroll"].(map[string]any)["y"].(float64)) != want0 {
		t.Fatalf("pane0 clamp got %v want %d", scroll0["scroll"], want0)
	}
	scroll1 := splitReq(t, svc, ioc, map[string]any{"op": "view-scroll", "pane": id1, "y": 5})
	if scroll1["ok"] != true || int(scroll1["scroll"].(map[string]any)["y"].(float64)) != 5 {
		t.Fatalf("pane1 independent scroll got %v want 5", scroll1["scroll"])
	}
	scroll1 = splitReq(t, svc, ioc, map[string]any{"op": "view-scroll", "pane": id1, "y": 100000})
	if scroll1["ok"] != true || int(scroll1["scroll"].(map[string]any)["y"].(float64)) != want1 {
		t.Fatalf("pane1 clamp got %v want %d", scroll1["scroll"], want1)
	}
	root = scroll1["view"].(map[string]any)["layout"].(map[string]any)["root"].(map[string]any)
	children = root["children"].([]any)
	c0 := children[0].(map[string]any)
	c1 := children[1].(map[string]any)
	if int(c0["scroll"].(map[string]any)["y"].(float64)) != want0 ||
		int(c1["scroll"].(map[string]any)["y"].(float64)) != want1 {
		t.Fatalf("split scroll not independent: %v %v", c0["scroll"], c1["scroll"])
	}
}

// TestPaneContentRowsDirMarkdownBuiltinBounds verifies Dir header chrome,
// rendered Markdown, and known-count built-in surfaces subtract modeline rows
// consistently for both view-scroll and reveal/reveal-like clamp paths.
func TestPaneContentRowsDirMarkdownBuiltinBounds(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(work, "many")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 70; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d.txt", i)), []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	mdDir := filepath.Join(work, "docs")
	if err := os.MkdirAll(mdDir, 0755); err != nil {
		t.Fatal(err)
	}
	var md strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&md, "Paragraph %d line.\n\n", i)
	}
	if err := os.WriteFile(filepath.Join(mdDir, "long.md"), []byte(md.String()), 0644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()

	// Dir: visible listing rows exclude both modeline and pinned path header.
	r := revealReq(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"many"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir fail: %v", r)
	}
	root := r["view"].(map[string]any)["layout"].(map[string]any)["root"].(map[string]any)
	paneID := root["id"].(string)
	rawRows := int(root["rect"].(map[string]any)["rows"].(float64))
	vp := root["viewport"].(map[string]any)
	contentRows := int(vp["content_rows"].(float64))
	if contentRows != rawRows-paneModelineRows {
		t.Fatalf("Dir content_rows=%d want %d", contentRows, rawRows-paneModelineRows)
	}
	listRows := contentRows - 1 // Dir pinned path header
	wantDir := 70 - listRows
	scroll := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"dbottom","op":"view-scroll","pane":"%s","y":100000}`, paneID))
	if scroll["ok"] != true || int(scroll["scroll"].(map[string]any)["y"].(float64)) != wantDir {
		t.Fatalf("Dir bottom clamp got %v want %d", scroll["scroll"], wantDir)
	}
	// Reveal last entry via dir select keeps cursor inside content-row viewport.
	sel := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"dsel","op":"dir","action":"select","index":69,"view":"%s"}`, svc.vm.activePaneState().View))
	if sel["ok"] != true {
		t.Fatalf("dir select fail: %v", sel)
	}
	pane := svc.vm.activePaneState()
	if pane.ScrollY != wantDir {
		t.Fatalf("Dir reveal scroll=%d want %d", pane.ScrollY, wantDir)
	}

	// Markdown: content rows below modeline, no pinned header.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"md","op":"markdown","action":"open","path":"../docs/long.md","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("markdown open fail: %v", r)
	}
	entry := markdownActiveEntry(t, r)
	mdLines := int(entry["line_count"].(float64))
	mdView := entry["id"].(string)
	scroll = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"mdbottom","op":"view-scroll","view":"%s","y":100000}`, mdView))
	if scroll["ok"] != true {
		t.Fatalf("markdown scroll fail: %v", scroll)
	}
	wantMD := mdLines - contentRows
	if got := int(scroll["scroll"].(map[string]any)["y"].(float64)); got != wantMD {
		t.Fatalf("markdown bottom clamp=%d want %d", got, wantMD)
	}

	// Built-in with a known line_count uses the same content-row clamp.
	bsvc, bio := newBuiltinTestService(t, work, "command", `,"capabilities":["builtin-buffers"]`)
	defer bsvc.closeAsync()
	br := builtinReq(t, bsvc, bio, `{"v":1,"id":"bopen","op":"builtin","surface":"about"}`)
	if br["ok"] != true {
		t.Fatalf("builtin open fail: %v", br)
	}
	builtinPane := br["pane"].(string)
	br = builtinReq(t, bsvc, bio, `{"v":1,"id":"bsel","op":"builtin","action":"select","surface":"about","line_count":100}`)
	if br["ok"] != true {
		t.Fatalf("builtin select fail: %v", br)
	}
	br = builtinReq(t, bsvc, bio, fmt.Sprintf(`{"v":1,"id":"bscroll","op":"view-scroll","pane":"%s","y":1000}`, builtinPane))
	if br["ok"] != true {
		t.Fatalf("builtin scroll fail: %v", br)
	}
	wantBuiltin := 100 - contentRows
	if got := int(br["scroll"].(map[string]any)["y"].(float64)); got != wantBuiltin {
		t.Fatalf("builtin bottom clamp=%d want %d", got, wantBuiltin)
	}
}
