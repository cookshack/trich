package logic

import (
	"encoding/json"
	"strings"
	"testing"
)

func testPaneLeaf(id string) *treeNode {
	return &treeNode{Pane: &paneState{ID: id}}
}

func testSplitTree(orientation string, ratio float64) *viewManager {
	vm := newViewManager()
	vm.root = &treeNode{
		Orientation: orientation,
		Ratio:       ratio,
		Children: []*treeNode{
			testPaneLeaf("pane-0"),
			testPaneLeaf("pane-1"),
		},
	}
	vm.nextPane = 2
	vm.activePane = "pane-0"
	return vm
}

func TestSplitFirstExtentDefaultAndClamp(t *testing.T) {
	t.Parallel()
	for _, total := range []int{1, 2, 3, 4, 9, 10, 80, 81} {
		first := splitFirstExtent(total, splitDefaultRatio)
		want := total / 2
		if want < 1 {
			want = 1
		}
		if want > total-1 && total > 1 {
			want = total - 1
		}
		if first != want {
			t.Fatalf("default extent total=%d got=%d want=%d", total, first, want)
		}
	}
	cases := []struct {
		total int
		ratio float64
		want  int
	}{
		{80, 0.25, 20},
		{80, 0.75, 60},
		{10, 0.1, 2},
		{10, 0.9, 8},
		{12, 0.9, 10},
		{12, 0.1, 2},
		{7, 0.9, 5},
		{7, 0.1, 2},
		{3, 0.9, 2},
		{3, 0.1, 1},
		{2, 0.9, 1},
		{1, 0.9, 1},
		{5, 0.999, 3},
	}
	for _, tc := range cases {
		got := splitFirstExtent(tc.total, tc.ratio)
		if got != tc.want {
			t.Fatalf("extent total=%d ratio=%.3f got=%d want=%d",
				tc.total, tc.ratio, got, tc.want)
		}
		if tc.total >= 4 && (got < splitMinCells || tc.total-got < splitMinCells) {
			t.Fatalf("extent below min cells total=%d ratio=%.3f got=%d",
				tc.total, tc.ratio, got)
		}
		if got < 1 || got >= tc.total && tc.total > 1 {
			t.Fatalf("extent non-positive/out of range total=%d got=%d",
				tc.total, got)
		}
	}
}

func TestBuildLayoutRatioGeometryAndDefaultParity(t *testing.T) {
	t.Parallel()
	core := &SliceCore{Cols: 80, Rows: 24}
	vm := testSplitTree("vertical", 0.5)
	layout, _, _ := vm.buildLayout(core)
	root := layout.Root
	if root.Rect.Cols != 80 || root.Rect.Rows != 23 {
		t.Fatalf("root rect mismatch: %+v", root.Rect)
	}
	if root.Children[0].Rect.Cols != 40 || root.Children[1].Rect.Cols != 40 ||
		root.Children[1].Rect.X != 40 {
		t.Fatalf("default vertical geometry mismatch: %+v %+v",
			root.Children[0].Rect, root.Children[1].Rect)
	}
	if root.Ratio != nil {
		t.Fatalf("default split should omit ratio: %v", *root.Ratio)
	}
	raw, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\"ratio\"") {
		t.Fatalf("default layout JSON contains ratio: %s", raw)
	}

	vm.root.Ratio = 0.25
	layout, _, _ = vm.buildLayout(core)
	root = layout.Root
	if root.Ratio == nil || *root.Ratio != 0.25 {
		t.Fatalf("non-default ratio missing: %+v", root.Ratio)
	}
	if root.Children[0].Rect.Cols != 20 || root.Children[1].Rect.Cols != 60 ||
		root.Children[1].Rect.X != 20 {
		t.Fatalf("ratio vertical geometry mismatch: %+v %+v",
			root.Children[0].Rect, root.Children[1].Rect)
	}

	hvm := testSplitTree("horizontal", 0.25)
	hlayout, _, _ := hvm.buildLayout(core)
	hroot := hlayout.Root
	if hroot.Children[0].Rect.Rows != 6 || hroot.Children[1].Rect.Rows != 17 ||
		hroot.Children[1].Rect.Y != 6 {
		// content rows = 23; round(0.25*23)=6
		t.Fatalf("ratio horizontal geometry mismatch: %+v %+v",
			hroot.Children[0].Rect, hroot.Children[1].Rect)
	}

	// Tiny window clamps both sides to at least 2 cells when room allows.
	tiny := &SliceCore{Cols: 12, Rows: 8}
	tvm := testSplitTree("vertical", 0.9)
	tlayout, _, _ := tvm.buildLayout(tiny)
	troot := tlayout.Root
	if troot.Children[0].Rect.Cols != 10 || troot.Children[1].Rect.Cols != 2 {
		t.Fatalf("tiny vertical clamp mismatch: %+v %+v",
			troot.Children[0].Rect, troot.Children[1].Rect)
	}
	thvm := testSplitTree("horizontal", 0.9)
	thlayout, _, _ := thvm.buildLayout(tiny)
	throot := thlayout.Root
	if throot.Children[0].Rect.Rows != 5 || throot.Children[1].Rect.Rows != 2 {
		t.Fatalf("tiny horizontal clamp mismatch: %+v %+v",
			throot.Children[0].Rect, throot.Children[1].Rect)
	}
}

func TestSplitAddressingResolveAndDefaults(t *testing.T) {
	t.Parallel()
	vm := testSplitTree("vertical", 0.25)
	inner := &treeNode{
		Orientation: "horizontal",
		Ratio:       0.3,
		Children: []*treeNode{
			testPaneLeaf("pane-2"),
			testPaneLeaf("pane-3"),
		},
	}
	vm.root.Children[1] = inner
	vm.nextPane = 4

	split, ok := vm.findSplitByPath("root.1")
	if !ok || split != inner {
		t.Fatalf("root.1 lookup failed")
	}
	if got := splitPathForNode(vm.root, inner); got != "root.1" {
		t.Fatalf("split path got %q", got)
	}
	if _, ok := vm.findSplitByPath("root.0"); ok {
		t.Fatalf("pane leaf path should not resolve as split")
	}
	if _, ok := vm.findSplitByPath("root.2"); ok {
		t.Fatalf("out of range path resolved")
	}
	if _, ok := vm.findSplitByPath("bogus"); ok {
		t.Fatalf("bogus path resolved")
	}

	node2, path2, code2, err2 := vm.resolveSplitTarget("", "pane-2", "horizontal", "top")
	if node2 != inner || path2 != "root.1" || code2 != "" || err2 != "" {
		t.Fatalf("pane adjacency resolve failed: %v %q %q %q",
			node2, path2, code2, err2)
	}
	if _, _, code, _ := vm.resolveSplitTarget("", "pane-2", "vertical", ""); code != "invalid_request" {
		t.Fatalf("orientation mismatch want invalid_request got %q", code)
	}
	if _, _, code, _ := vm.resolveSplitTarget("", "pane-2", "", "bottom"); code != "invalid_request" {
		t.Fatalf("edge mismatch want invalid_request got %q", code)
	}
	if _, _, code, _ := vm.resolveSplitTarget("", "pane-0", "", "right"); code != "invalid_request" {
		t.Fatalf("first child right edge want invalid_request got %q", code)
	}
	if _, _, code, _ := vm.resolveSplitTarget("", "pane-0", "", "left"); code != "" {
		t.Fatalf("first child left edge want ok got %q", code)
	}
	if _, _, code, _ := vm.resolveSplitTarget("", "pane-999", "", ""); code != "pane_not_found" {
		t.Fatalf("unknown pane want pane_not_found got %q", code)
	}
	if _, _, code, _ := vm.resolveSplitTarget("root.9", "", "", ""); code != "split_not_found" {
		t.Fatalf("unknown split want split_not_found got %q", code)
	}
}

func TestCloseAndSplitRatioInteractions(t *testing.T) {
	t.Parallel()
	vm := testSplitTree("vertical", 0.25)
	inner := &treeNode{
		Orientation: "horizontal",
		Ratio:       0.3,
		Children: []*treeNode{
			testPaneLeaf("pane-2"),
			testPaneLeaf("pane-3"),
		},
	}
	vm.root.Children[1] = inner
	vm.nextPane = 4
	core := &SliceCore{Cols: 80, Rows: 24}

	// Closing pane-0 collapses root to the sibling split, preserving its ratio.
	closed, ok := vm.closePane(core, "pane-0")
	if !ok || closed == nil {
		t.Fatalf("close pane-0 failed")
	}
	if vm.root != inner || vm.root.Ratio != 0.3 {
		t.Fatalf("sibling split ratio not preserved: root=%+v ratio=%v",
			vm.root, vm.root.Ratio)
	}
	// New split starts at the default 0.5 and omits the ratio field.
	newPane, ok := vm.splitPane("pane-2", "vertical", "", core)
	if !ok || newPane == nil {
		t.Fatalf("split pane-2 failed")
	}
	if vm.root.Pane != nil || vm.root.Orientation != "horizontal" ||
		vm.root.Ratio != 0.3 {
		t.Fatalf("existing root changed unexpectedly: %+v", vm.root)
	}
	parent, _, node, _ := vm.findPaneParent("pane-2")
	if parent == nil || parent.Orientation != "vertical" || node == nil ||
		node.Pane == nil || node.Pane.ID != "pane-2" {
		t.Fatalf("new inner split mismatch: %+v", parent)
	}
	if parent.Ratio != 0.5 {
		t.Fatalf("new split ratio want 0.5 got %v", parent.Ratio)
	}
	// maximize resets to a single leaf; no stale ratio remains.
	if _, changed, ok := vm.maximizePane(core, newPane.ID); !ok || !changed {
		t.Fatalf("maximize failed")
	}
	if vm.root.Pane == nil || vm.root.Ratio != 0 {
		t.Fatalf("maximize left split ratio/state: %+v", vm.root)
	}
}

func TestRestoreSplitRatioValidationAndDefault(t *testing.T) {
	t.Parallel()
	core := &SliceCore{Cols: 80, Rows: 24, WorkRoot: "."}
	s := &contextService{core: core, vm: newViewManager()}
	node := &restoreLayoutNode{
		Kind:        "split",
		Orientation: "vertical",
		Children: []*restoreLayoutNode{
			{Kind: "pane", ID: "pane-0"},
			{Kind: "pane", ID: "pane-1"},
		},
	}
	tn, err := s.restoreLayoutNode(node, map[string]*serviceViewRec{}, map[string]bool{}, nil)
	if err != nil {
		t.Fatalf("old restore split failed: %v", err)
	}
	if tn.Ratio != splitDefaultRatio {
		t.Fatalf("old restore default ratio want 0.5 got %v", tn.Ratio)
	}
	for _, bad := range []float64{0.01, 0.95, 1.2, -0.2} {
		r := bad
		n := &restoreLayoutNode{
			Kind:        "split",
			Orientation: "vertical",
			Ratio:       &r,
			Children: []*restoreLayoutNode{
				{Kind: "pane", ID: "pane-2"},
				{Kind: "pane", ID: "pane-3"},
			},
		}
		s2 := &contextService{core: core, vm: newViewManager()}
		if _, err := s2.restoreLayoutNode(n, map[string]*serviceViewRec{}, map[string]bool{}, nil); err == nil {
			t.Fatalf("invalid restore ratio %v accepted", bad)
		}
	}
	r := 0.4
	n := &restoreLayoutNode{
		Kind:        "split",
		Orientation: "vertical",
		Ratio:       &r,
		Children: []*restoreLayoutNode{
			{Kind: "pane", ID: "pane-4"},
			{Kind: "pane", ID: "pane-5"},
		},
	}
	s3 := &contextService{core: core, vm: newViewManager()}
	tn, err = s3.restoreLayoutNode(n, map[string]*serviceViewRec{}, map[string]bool{}, nil)
	if err != nil {
		t.Fatalf("valid restore ratio failed: %v", err)
	}
	if tn.Ratio != 0.4 {
		t.Fatalf("restore ratio want 0.4 got %v", tn.Ratio)
	}
}
