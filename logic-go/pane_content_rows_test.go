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

	// Dir: top-line-as-modeline geometry has modeline_rows=0 and
	// content_rows=rows; only the pinned path header consumes one content row.
	r := revealReq(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"many"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir fail: %v", r)
	}
	root := r["view"].(map[string]any)["layout"].(map[string]any)["root"].(map[string]any)
	paneID := root["id"].(string)
	rawRows := int(root["rect"].(map[string]any)["rows"].(float64))
	vp := root["viewport"].(map[string]any)
	if int(vp["rows"].(float64)) != rawRows {
		t.Fatalf("Dir raw viewport rows changed: %v", vp)
	}
	if got := int(vp["modeline_rows"].(float64)); got != 0 {
		t.Fatalf("Dir modeline_rows=%d want 0", got)
	}
	contentRows := int(vp["content_rows"].(float64))
	if contentRows != rawRows {
		t.Fatalf("Dir content_rows=%d want raw rows %d", contentRows, rawRows)
	}
	listRows := contentRows - 1 // Dir pinned path header only (no modeline row)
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

	// Markdown: non-Dir surface keeps modeline_rows=1/content_rows=rows-1, no
	// pinned header.
	mdContentRows := rawRows - paneModelineRows
	if mdContentRows < 1 {
		mdContentRows = 1
	}
	r = revealReq(t, svc, ioc, `{"v":1,"id":"md","op":"markdown","action":"open","path":"../docs/long.md","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("markdown open fail: %v", r)
	}
	entry := markdownActiveEntry(t, r)
	if mvp, ok := entry["viewport"].(map[string]any); ok {
		if int(mvp["modeline_rows"].(float64)) != paneModelineRows ||
			int(mvp["content_rows"].(float64)) != mdContentRows {
			t.Fatalf("markdown viewport geometry mismatch: %v", mvp)
		}
	}
	mdLines := int(entry["line_count"].(float64))
	mdView := entry["id"].(string)
	scroll = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"mdbottom","op":"view-scroll","view":"%s","y":100000}`, mdView))
	if scroll["ok"] != true {
		t.Fatalf("markdown scroll fail: %v", scroll)
	}
	wantMD := mdLines - mdContentRows
	if got := int(scroll["scroll"].(map[string]any)["y"].(float64)); got != wantMD {
		t.Fatalf("markdown bottom clamp=%d want %d", got, wantMD)
	}

	// Built-in with a known line_count uses the same non-Dir content-row clamp.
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
	wantBuiltin := 100 - mdContentRows
	if got := int(br["scroll"].(map[string]any)["y"].(float64)); got != wantBuiltin {
		t.Fatalf("builtin bottom clamp=%d want %d", got, wantBuiltin)
	}
}

// TestPaneContentRowsDirSplitAndRevealWindowed covers todo 130 top-line-as-
// modeline Dir geometry (modeline_rows=0/content_rows=rows) beside a non-Dir
// editable pane in a split, independent scroll/reveal clamping, and windowed
// Dir listing rows that reach the final entry with one fewer chrome row.
func TestPaneContentRowsDirSplitAndRevealWindowed(t *testing.T) {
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
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("edit-line-%03d", i))
	}
	if err := os.WriteFile(filepath.Join(work, "many.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()

	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-edit","op":"open-file","path":"many.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open-file fail: %v", r)
	}
	editView := r["view_id"].(string)
	editLineCount := 41 // 40 lines + trailing newline

	r = revealReq(t, svc, ioc,
		`{"v":1,"id":"open-dir-split","op":"open-dir","path":"many","open_in":"split","orientation":"horizontal"}`)
	if r["ok"] != true {
		t.Fatalf("open-dir split fail: %v", r)
	}
	dirView := r["view_id"].(string)
	root := r["view"].(map[string]any)["layout"].(map[string]any)["root"].(map[string]any)
	children := root["children"].([]any)
	if len(children) != 2 {
		t.Fatalf("split children=%d", len(children))
	}
	var editChild, dirChild map[string]any
	for _, raw := range children {
		c := raw.(map[string]any)
		switch c["view"] {
		case editView:
			editChild = c
		case dirView:
			dirChild = c
		}
	}
	if editChild == nil || dirChild == nil {
		t.Fatalf("split children missing editable/Dir: %v", children)
	}
	editPaneID := editChild["id"].(string)
	dirPaneID := dirChild["id"].(string)
	editRows := int(editChild["rect"].(map[string]any)["rows"].(float64))
	dirRows := int(dirChild["rect"].(map[string]any)["rows"].(float64))
	editVP := editChild["viewport"].(map[string]any)
	dirVP := dirChild["viewport"].(map[string]any)
	if int(editVP["modeline_rows"].(float64)) != paneModelineRows ||
		int(editVP["content_rows"].(float64)) != editRows-paneModelineRows ||
		int(editVP["rows"].(float64)) != editRows {
		t.Fatalf("editable split viewport geometry mismatch: %v", editVP)
	}
	if int(dirVP["modeline_rows"].(float64)) != 0 ||
		int(dirVP["content_rows"].(float64)) != dirRows ||
		int(dirVP["rows"].(float64)) != dirRows {
		t.Fatalf("Dir split viewport geometry mismatch: %v", dirVP)
	}

	editVisible := editRows - paneModelineRows
	if editVisible < 1 {
		editVisible = 1
	}
	dirVisible := dirRows - 1 // fixed Dir path header only
	if dirVisible < 1 {
		dirVisible = 1
	}
	wantEditMax := editLineCount - editVisible
	wantDirMax := 70 - dirVisible

	// Sort name-asc so index 69 is the deterministic final entry f069.txt.
	if r := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sort","op":"dir","view":"%s","action":"sort","value":"name-asc"}`, dirView)); r["ok"] != true {
		t.Fatalf("dir sort fail: %v", r)
	}
	scrollDir := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"dbottom","op":"view-scroll","pane":"%s","y":100000}`, dirPaneID))
	if scrollDir["ok"] != true || int(scrollDir["scroll"].(map[string]any)["y"].(float64)) != wantDirMax {
		t.Fatalf("Dir split bottom clamp got %v want %d", scrollDir["scroll"], wantDirMax)
	}
	scrollEdit := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"ebottom","op":"view-scroll","pane":"%s","y":100000}`, editPaneID))
	if scrollEdit["ok"] != true || int(scrollEdit["scroll"].(map[string]any)["y"].(float64)) != wantEditMax {
		t.Fatalf("editable split bottom clamp got %v want %d", scrollEdit["scroll"], wantEditMax)
	}
	// Dir scroll did not disturb editable scroll, and vice versa.
	scrollDirPane := svc.vm.findPane(dirPaneID)
	scrollEditPane := svc.vm.findPane(editPaneID)
	if scrollDirPane == nil || scrollEditPane == nil ||
		scrollDirPane.ScrollY != wantDirMax || scrollEditPane.ScrollY != wantEditMax {
		t.Fatalf("split scroll independence mismatch: dir=%v edit=%v",
			scrollDirPane, scrollEditPane)
	}

	// Selecting the final Dir entry reveals it at the new bottom clamp.
	sel := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"dsel","op":"dir","view":"%s","action":"select","index":69}`, dirView))
	if sel["ok"] != true {
		t.Fatalf("dir select fail: %v", sel)
	}
	if scrollDirPane.ScrollY != wantDirMax {
		t.Fatalf("Dir reveal scroll=%d want %d", scrollDirPane.ScrollY, wantDirMax)
	}
	if got := listingSelectionPath(t, svc, "many"); !strings.HasSuffix(got, "f069.txt") {
		t.Fatalf("Dir reveal selection=%q want f069.txt", got)
	}
	if scrollEditPane.ScrollY != wantEditMax {
		t.Fatalf("Dir reveal disturbed editable pane scroll=%d want %d", scrollEditPane.ScrollY, wantEditMax)
	}

	// Windowed snapshots keep Dir modeline_rows=0/content_rows=rows and include
	// the final listing entry within the rows-minus-header viewport + overscan.
	win := svc.buildServiceViewMode(true)
	var dirWin, editWin *SurfaceView
	for i := range win.Views {
		ev := &win.Views[i]
		if ev.ID == dirView {
			dirWin = ev
		}
		if ev.ID == editView {
			editWin = ev
		}
	}
	if dirWin == nil || editWin == nil {
		t.Fatalf("windowed views missing dir=%v edit=%v", dirWin, editWin)
	}
	if dirWin.Viewport.ModelineRows != 0 || dirWin.Viewport.ContentRows != dirRows ||
		dirWin.Viewport.Rows != dirRows {
		t.Fatalf("windowed Dir viewport geometry mismatch: %+v", dirWin.Viewport)
	}
	if editWin.Viewport.ModelineRows != paneModelineRows ||
		editWin.Viewport.ContentRows != editRows-paneModelineRows ||
		editWin.Viewport.Rows != editRows {
		t.Fatalf("windowed editable viewport geometry mismatch: %+v", editWin.Viewport)
	}
	if dirWin.Window == nil || dirWin.Window.LineCount != 70 {
		t.Fatalf("windowed Dir window missing: %+v", dirWin.Window)
	}
	wantStart := wantDirMax - viewWindowOverscan
	if wantStart < 0 {
		wantStart = 0
	}
	if dirWin.Window.StartLine != wantStart {
		t.Fatalf("windowed Dir start_line=%d want %d", dirWin.Window.StartLine, wantStart)
	}
	foundFinal := false
	for _, line := range dirWin.Window.Lines {
		if strings.Contains(line, "f069.txt") {
			foundFinal = true
			break
		}
	}
	if !foundFinal {
		t.Fatalf("windowed Dir bottom missing final entry f069.txt: %+v", dirWin.Window)
	}
}

// TestPaneContentRowsDirHiddenTabAliasRootAndZeroTab verifies Dir viewport
// metadata for @samples/root Dir views, a Dir view hidden in an inactive tab,
// and non-Dir 0-tab blank geometry.
func TestPaneContentRowsDirHiddenTabAliasRootAndZeroTab(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "many"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "many", "a.txt"), []byte("a\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "many.txt"), []byte("edit\n"), 0666); err != nil {
		t.Fatal(err)
	}
	samples := t.TempDir()
	if err := os.WriteFile(filepath.Join(samples, "go.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()
	svc.core.samplesRoot = samples

	// 0-tab blank area: non-Dir default geometry remains 1/rows-1.
	blank := svc.buildServiceViewMode(false)
	if blank.Layout.Root == nil || blank.Layout.Root.Viewport == nil {
		t.Fatalf("blank 0-tab layout missing root viewport: %+v", blank.Layout)
	}
	blankRows := blank.Layout.Root.Rect.Rows
	wantModeline, wantContent := paneContentGeometryFor(nil, blankRows)
	if blank.Layout.Root.Viewport.ModelineRows != wantModeline ||
		blank.Layout.Root.Viewport.ContentRows != wantContent ||
		blank.Layout.Root.Viewport.Rows != blankRows {
		t.Fatalf("0-tab blank viewport geometry mismatch: %+v", blank.Layout.Root.Viewport)
	}

	// @samples, root /, nested workspace Dir and absolute Dir paths all emit
	// Dir modeline_rows=0/content_rows=raw rows.
	absMany := filepath.ToSlash(filepath.Join(work, "many"))
	for _, tc := range []struct {
		id, path string
	}{
		{"alias", "@samples"},
		{"root", "/"},
		{"nested", "many"},
		{"absolute", absMany},
	} {
		r := revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"%s","op":"open-dir","path":%q}`, tc.id, tc.path))
		if r["ok"] != true {
			t.Fatalf("open-dir %s (%q) fail: %v", tc.id, tc.path, r)
		}
		root := r["view"].(map[string]any)["layout"].(map[string]any)["root"].(map[string]any)
		rows := int(root["rect"].(map[string]any)["rows"].(float64))
		vp := root["viewport"].(map[string]any)
		if int(vp["modeline_rows"].(float64)) != 0 ||
			int(vp["content_rows"].(float64)) != rows ||
			int(vp["rows"].(float64)) != rows {
			t.Fatalf("%s Dir viewport geometry mismatch rows=%d vp=%v", tc.id, rows, vp)
		}
	}

	// Hide a Dir view in an inactive tab: clone via tab add, then replace the
	// active tab's pane with an editable file. The inactive Dir view still
	// reports Dir modeline_rows=0/content_rows=rows.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"many"}`); r["ok"] != true {
		t.Fatalf("open-dir hidden fail: %v", r)
	}
	dirView := svc.vm.byDirPath["many"].ID
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"tab-add","op":"tab","action":"add"}`); r["ok"] != true {
		t.Fatalf("tab add fail: %v", r)
	}
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-edit","op":"open-file","path":"many.txt","replace":true}`)
	if r["ok"] != true {
		t.Fatalf("open-file replace fail: %v", r)
	}
	editView := r["view_id"].(string)
	foundDir, foundEdit := false, false
	for _, raw := range r["view"].(map[string]any)["views"].([]any) {
		v := raw.(map[string]any)
		vp := v["viewport"].(map[string]any)
		rows := int(vp["rows"].(float64))
		switch v["id"] {
		case dirView:
			foundDir = true
			if int(vp["modeline_rows"].(float64)) != 0 || int(vp["content_rows"].(float64)) != rows {
				t.Fatalf("hidden-tab Dir viewport geometry mismatch: %v", vp)
			}
		case editView:
			foundEdit = true
			if int(vp["modeline_rows"].(float64)) != paneModelineRows ||
				int(vp["content_rows"].(float64)) != rows-paneModelineRows {
				t.Fatalf("active editable viewport geometry mismatch: %v", vp)
			}
		}
	}
	if !foundDir || !foundEdit {
		t.Fatalf("views snapshot missing hidden Dir (%v) or editable (%v)", foundDir, foundEdit)
	}
}

// TestPaneContentGeometryDirBounds verifies bounded additive partition rules
// for tiny/zero raw pane rows: Dir surfaces always emit modeline_rows=0 and
// content_rows=raw rows (min 1), non-Dir surfaces keep one modeline row
// (content_rows=rows-1, >=0), and only the matching surface metadata
// validates for each view kind.
func TestPaneContentGeometryDirBounds(t *testing.T) {
	dirRec := &serviceViewRec{Kind: viewKindListing, Dir: &dirViewState{}}
	editRec := &serviceViewRec{Kind: viewKindEditable}
	for _, rawRows := range []int{0, 1, 2, 3, 24} {
		wantRows := rawRows
		if wantRows < 1 {
			wantRows = 1
		}
		dirMR, dirCR := paneContentGeometryFor(dirRec, rawRows)
		if dirMR != 0 || dirCR != wantRows || dirMR+dirCR != wantRows {
			t.Fatalf("Dir geometry rows=%d got modeline=%d content=%d want 0/%d",
				rawRows, dirMR, dirCR, wantRows)
		}
		editMR, editCR := paneContentGeometryFor(editRec, rawRows)
		if editMR != paneModelineRows || editCR != wantRows-paneModelineRows ||
			editMR+editCR != wantRows {
			t.Fatalf("non-Dir geometry rows=%d got modeline=%d content=%d want %d/%d",
				rawRows, editMR, editCR, paneModelineRows, wantRows-paneModelineRows)
		}
		dirVP := &viewPaneViewport{Rows: wantRows, ModelineRows: dirMR, ContentRows: dirCR}
		editVP := &viewPaneViewport{Rows: wantRows, ModelineRows: editMR, ContentRows: editCR}
		if !paneViewportGeometryValid(dirRec, dirVP, wantRows) ||
			paneViewportGeometryValid(dirRec, editVP, wantRows) {
			t.Fatalf("Dir viewport metadata validation mismatch rows=%d dir=%+v edit=%+v",
				rawRows, dirVP, editVP)
		}
		if !paneViewportGeometryValid(editRec, editVP, wantRows) ||
			paneViewportGeometryValid(editRec, dirVP, wantRows) {
			t.Fatalf("non-Dir viewport metadata validation mismatch rows=%d dir=%+v edit=%+v",
				rawRows, dirVP, editVP)
		}
		if got := paneViewportContentRows(dirVP, wantRows); got != wantRows {
			t.Fatalf("Dir paneViewportContentRows rows=%d got %d", rawRows, got)
		}
		wantDirTable := wantRows - 1
		if wantDirTable < 1 {
			wantDirTable = 1
		}
		if got := paneTableRowsFor(dirRec, rawRows); got != wantDirTable {
			t.Fatalf("Dir table rows=%d got %d want %d", rawRows, got, wantDirTable)
		}
	}
}
