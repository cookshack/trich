package logic

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In-process port of logic-go/pane-resize-check.mjs (stage 52, todo 022).
// All flow/validation/geometry/clamp/restore/role assertions run against the
// service handler over a recording IO. Canonical .state/.frame fixture
// formatting remains covered by stages 4/19; here the dynamic state/frame are
// additionally parsed and checked for canonical formatting.

func TestPaneResizeAcceptanceVerticalRatioDeltaAddressClamp(t *testing.T) {
	t.Parallel()
	work := filepath.Join(t.TempDir(), "work")
	vaWriteShortWork(t, work, []string{"alpha.txt", "beta.txt", "gamma.txt", "delta.txt"})
	svc := vaOpen(t, work, "command", "ctx-pane-resize-vertical", "", "")

	r := svc.op("open-file", map[string]any{"path": "alpha.txt", "base_seq": svc.seq})
	if r["ok"] != true {
		t.Fatal("open alpha failed")
	}
	r = svc.op("open-file", map[string]any{
		"path": "beta.txt", "open_in": "split", "orientation": "vertical", "base_seq": svc.seq,
	})
	if r["ok"] != true {
		t.Fatalf("vertical split failed: %v", r)
	}
	rootNode := vaRoot(r)
	if vaStr(rootNode, "kind") != "split" || vaStr(rootNode, "orientation") != "vertical" ||
		vaHas(rootNode, "ratio") {
		t.Fatalf("default split must omit ratio: %v", rootNode)
	}
	children := vaChildren(rootNode)
	if len(children) != 2 {
		t.Fatalf("split children = %d want 2", len(children))
	}
	if vaNum(vaRect(children[0]), "cols") != 40 || vaNum(vaRect(children[1]), "cols") != 40 ||
		vaNum(vaRect(children[1]), "x") != 40 {
		t.Fatalf("default vertical split geometry changed: %v %v", vaRect(children[0]), vaRect(children[1]))
	}
	if vaFindPane(vaView(r), "pane-0") == nil || vaFindPane(vaView(r), "pane-1") == nil {
		t.Fatal("default panes missing")
	}

	stateBefore := svc.requestOp("state", nil)
	seqBefore := svc.seq
	layoutBefore := vaMustJSON(t, vaLayout(svc.requestOp("view", nil)))

	bad := []struct {
		label  string
		fields map[string]any
		want   string
	}{
		{"missing-ratio-delta", map[string]any{"action": "resize", "split": "root"}, "invalid_request"},
		{"both-ratio-delta", map[string]any{"action": "resize", "split": "root", "ratio": 0.4, "delta": 0.1}, "invalid_request"},
		{"ratio-string", map[string]any{"action": "resize", "split": "root", "ratio": "0.4"}, "invalid_request"},
		{"delta-string", map[string]any{"action": "resize", "split": "root", "delta": "0.1"}, "invalid_request"},
		{"ratio-zero", map[string]any{"action": "resize", "split": "root", "ratio": 0}, "invalid_request"},
		{"ratio-one", map[string]any{"action": "resize", "split": "root", "ratio": 1}, "invalid_request"},
		{"ratio-negative", map[string]any{"action": "resize", "split": "root", "ratio": -0.2}, "invalid_request"},
		{"ratio-over", map[string]any{"action": "resize", "split": "root", "ratio": 1.2}, "invalid_request"},
		{"delta-over", map[string]any{"action": "resize", "split": "root", "delta": 2}, "invalid_request"},
		{"split-unknown", map[string]any{"action": "resize", "split": "root.9", "ratio": 0.4}, "split_not_found"},
		{"split-bogus", map[string]any{"action": "resize", "split": "nope", "ratio": 0.4}, "split_not_found"},
		{"split-leaf", map[string]any{"action": "resize", "split": "root.0", "ratio": 0.4}, "split_not_found"},
		{"split-type", map[string]any{"action": "resize", "split": 5, "ratio": 0.4}, "invalid_request"},
		{"pane-unknown", map[string]any{"action": "resize", "pane": "pane-999", "ratio": 0.4}, "pane_not_found"},
		{"pane-type", map[string]any{"action": "resize", "pane": 5, "ratio": 0.4}, "invalid_request"},
		{"orientation-mismatch", map[string]any{"action": "resize", "pane": "pane-0", "orientation": "horizontal", "ratio": 0.4}, "invalid_request"},
		{"edge-invalid", map[string]any{"action": "resize", "pane": "pane-0", "edge": "sideways", "ratio": 0.4}, "invalid_request"},
		{"edge-mismatch", map[string]any{"action": "resize", "pane": "pane-0", "edge": "right", "ratio": 0.4}, "invalid_request"},
	}
	for _, tc := range bad {
		fields := map[string]any{"base_seq": svc.seq}
		for k, v := range tc.fields {
			fields[k] = v
		}
		res := svc.requestOp("pane", fields)
		if res["ok"] != false || vaStr(res, "code") != tc.want || vaNum(res, "seq") != float64(seqBefore) {
			t.Fatalf("%s: want %s no seq bump got %v", tc.label, tc.want, res)
		}
	}
	r = svc.requestOp("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.4, "base_seq": seqBefore - 1})
	if r["ok"] != false || vaStr(r, "code") != "conflict" || vaNum(r, "seq") != float64(seqBefore) ||
		vaNum(r, "current_seq") != float64(seqBefore) || vaNum(r, "base_seq") != float64(seqBefore-1) {
		t.Fatalf("stale resize conflict mismatch: %v", r)
	}
	stateAfterBad := svc.requestOp("state", nil)
	layoutAfterBad := vaMustJSON(t, vaLayout(svc.requestOp("view", nil)))
	if vaStr(stateAfterBad, "state") != vaStr(stateBefore, "state") ||
		vaStr(stateAfterBad, "frame") != vaStr(stateBefore, "frame") ||
		vaNum(stateAfterBad, "seq") != float64(seqBefore) {
		t.Fatal("resize errors mutated canonical state/frame/seq")
	}
	if layoutAfterBad != layoutBefore {
		t.Fatal("resize errors mutated layout")
	}

	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.25, "base_seq": svc.seq})
	if r["ok"] != true || vaStr(r, "action") != "resize" || vaStr(r, "split") != "root" ||
		vaStr(r, "orientation") != "vertical" || vaNum(r, "ratio") != 0.25 ||
		vaNum(r, "previous_ratio") != 0.5 || r["changed"] != true || vaNum(r, "seq") != float64(seqBefore+1) {
		t.Fatalf("vertical ratio resize response mismatch: %v", r)
	}
	rv := vaRoot(r)
	if vaNum(rv, "ratio") != 0.25 {
		t.Fatalf("vertical ratio root mismatch: %v", rv)
	}
	rchildren := vaChildren(rv)
	if len(rchildren) != 2 || vaNum(vaRect(rchildren[0]), "cols") != 20 ||
		vaNum(vaRect(rchildren[1]), "cols") != 60 || vaNum(vaRect(rchildren[1]), "x") != 20 {
		t.Fatalf("vertical ratio geometry mismatch: %v %v", vaRect(rchildren[0]), vaRect(rchildren[1]))
	}
	stateAfter := svc.requestOp("state", nil)
	if vaStr(stateAfter, "state") != vaStr(stateBefore, "state") ||
		vaStr(stateAfter, "frame") != vaStr(stateBefore, "frame") {
		t.Fatal("resize changed canonical .state/.frame")
	}

	sameSeq := svc.seq
	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.25})
	if r["ok"] != true || r["changed"] != false || vaNum(r, "seq") != float64(sameSeq) || r["no_mutation"] != true {
		t.Fatalf("same ratio resize should no-op: %v", r)
	}

	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "delta": 0.05})
	if r["ok"] != true || r["changed"] != true || math.Abs(vaNum(r, "ratio")-0.3) >= 1e-6 {
		t.Fatalf("delta resize mismatch: %v", vaNum(r, "ratio"))
	}
	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.99})
	if r["ok"] != true || vaNum(r, "ratio") != 0.9 || vaNum(vaRoot(r), "ratio") != 0.9 {
		t.Fatalf("ratio high clamp mismatch: %v", vaNum(r, "ratio"))
	}
	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.01})
	if r["ok"] != true || vaNum(r, "ratio") != 0.1 || vaNum(vaRoot(r), "ratio") != 0.1 {
		t.Fatalf("ratio low clamp mismatch: %v", vaNum(r, "ratio"))
	}

	r = svc.op("pane", map[string]any{
		"action": "resize", "pane": "pane-0", "orientation": "vertical", "edge": "left", "ratio": 0.35,
	})
	if r["ok"] != true || vaStr(r, "split") != "root" || vaStr(r, "orientation") != "vertical" ||
		vaNum(r, "ratio") != 0.35 || vaNum(vaRoot(r), "ratio") != 0.35 {
		t.Fatalf("pane adjacency resize mismatch: %v", r)
	}
	r = svc.op("pane", map[string]any{"action": "resize", "pane": "pane-1", "edge": "right", "ratio": 0.35})
	if r["ok"] != true || r["changed"] != false {
		t.Fatalf("pane adjacency same ratio should no-op: %v", r)
	}

	r = svc.op("apply", map[string]any{"event": []any{"resize", 12, 8}})
	if r["ok"] != true {
		t.Fatalf("resize window tiny failed: %v", r)
	}
	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.9})
	child := vaChildren(vaRoot(r))
	if r["ok"] != true || vaNum(r, "ratio") != 0.9 ||
		vaNum(vaRect(child[0]), "cols") != 10 || vaNum(vaRect(child[1]), "cols") != 2 {
		t.Fatalf("tiny vertical min clamp mismatch: %v %v", vaRect(child[0]), vaRect(child[1]))
	}
	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.1})
	child = vaChildren(vaRoot(r))
	if r["ok"] != true || vaNum(vaRect(child[0]), "cols") != 2 || vaNum(vaRect(child[1]), "cols") != 10 {
		t.Fatalf("tiny vertical low clamp mismatch: %v %v", vaRect(child[0]), vaRect(child[1]))
	}

	st := svc.requestOp("state", nil)
	vaAssertCanonicalContract(t, "resize", vaStr(st, "state"), vaStr(st, "frame"))
}

func TestPaneResizeAcceptanceHorizontalGeometryClamp(t *testing.T) {
	t.Parallel()
	work := filepath.Join(t.TempDir(), "work")
	vaWriteShortWork(t, work, []string{"alpha.txt", "beta.txt", "gamma.txt", "delta.txt"})
	svc := vaOpen(t, work, "command", "ctx-pane-resize-horizontal", "", "")

	r := svc.op("apply", map[string]any{"event": []any{"resize", 60, 14}})
	if r["ok"] != true {
		t.Fatal("set window size failed")
	}
	r = svc.op("open-file", map[string]any{"path": "alpha.txt", "base_seq": svc.seq})
	if r["ok"] != true {
		t.Fatal("open alpha failed")
	}
	r = svc.op("open-file", map[string]any{
		"path": "beta.txt", "open_in": "split", "orientation": "horizontal", "base_seq": svc.seq,
	})
	if r["ok"] != true {
		t.Fatalf("horizontal split failed: %v", r)
	}
	rootNode := vaRoot(r)
	children := vaChildren(rootNode)
	if len(children) != 2 || vaStr(rootNode, "orientation") != "horizontal" ||
		vaNum(vaRect(children[0]), "y") != 0 || vaNum(vaRect(children[0]), "rows") != 6 ||
		vaNum(vaRect(children[1]), "rows") != 7 || vaNum(vaRect(children[1]), "y") != 6 {
		t.Fatalf("default horizontal geometry mismatch: %v %v", vaRect(children[0]), vaRect(children[1]))
	}

	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.3})
	rootNode = vaRoot(r)
	children = vaChildren(rootNode)
	if r["ok"] != true || vaStr(r, "orientation") != "horizontal" || vaNum(r, "ratio") != 0.3 ||
		vaNum(rootNode, "ratio") != 0.3 || vaNum(vaRect(children[0]), "rows") != 4 ||
		vaNum(vaRect(children[1]), "rows") != 9 || vaNum(vaRect(children[1]), "y") != 4 {
		t.Fatalf("horizontal ratio geometry mismatch: ratio=%v rects=%v", vaNum(r, "ratio"), children)
	}

	r = svc.op("apply", map[string]any{"event": []any{"resize", 3, 4}})
	if r["ok"] != true {
		t.Fatal("resize tiny failed")
	}
	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.9})
	rootNode = vaRoot(r)
	children = vaChildren(rootNode)
	if r["ok"] != true || len(children) != 2 ||
		vaNum(vaRect(children[0]), "rows") != 2 || vaNum(vaRect(children[1]), "rows") != 1 {
		t.Fatalf("tiny horizontal clamp mismatch: %v %v", vaRect(children[0]), vaRect(children[1]))
	}
}

func TestPaneResizeAcceptanceNestedCloseMaxRestoreReadOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	restorePath := filepath.Join(dir, "restore.json")
	contextID := "ctx-pane-resize-restore"
	vaWriteShortWork(t, work, []string{"alpha.txt", "beta.txt", "gamma.txt", "delta.txt"})
	svc := vaOpen(t, work, "command", contextID, restorePath, "")

	r := svc.op("open-file", map[string]any{"path": "alpha.txt", "base_seq": svc.seq})
	if r["ok"] != true {
		t.Fatal("open alpha failed")
	}
	r = svc.op("open-file", map[string]any{
		"path": "beta.txt", "open_in": "split", "orientation": "vertical", "base_seq": svc.seq,
	})
	if r["ok"] != true {
		t.Fatal("vertical split failed")
	}
	r = svc.op("open-file", map[string]any{
		"path": "gamma.txt", "open_in": "split", "orientation": "horizontal", "base_seq": svc.seq,
	})
	if r["ok"] != true {
		t.Fatalf("nested horizontal split failed: %v", r)
	}
	layout := vaLayout(r)
	rootNode := vaMap(layout, "root")
	rootChildren := vaChildren(rootNode)
	if vaStr(rootNode, "orientation") != "vertical" || len(rootChildren) < 2 ||
		vaStr(rootChildren[1], "kind") != "split" ||
		vaStr(rootChildren[1], "orientation") != "horizontal" {
		t.Fatal("nested split layout mismatch")
	}

	r = svc.op("pane", map[string]any{"action": "resize", "split": "root", "ratio": 0.4})
	if r["ok"] != true {
		t.Fatal("resize root failed")
	}
	r = svc.op("pane", map[string]any{"action": "resize", "split": "root.1", "ratio": 0.3})
	if r["ok"] != true || vaStr(r, "split") != "root.1" || vaStr(r, "orientation") != "horizontal" {
		t.Fatalf("resize inner split failed: %v", r)
	}
	layout = vaLayout(r)
	rootNode = vaMap(layout, "root")
	rootChildren = vaChildren(rootNode)
	innerChildren := vaChildren(rootChildren[1])
	if vaNum(rootNode, "ratio") != 0.4 || vaNum(rootChildren[1], "ratio") != 0.3 ||
		vaNum(vaRect(rootChildren[0]), "cols") != 32 || vaNum(vaRect(rootChildren[1]), "cols") != 48 ||
		len(innerChildren) != 2 || vaNum(vaRect(innerChildren[0]), "rows") != 7 ||
		vaNum(vaRect(innerChildren[1]), "rows") != 16 {
		t.Fatalf("nested ratio geometry mismatch: %v", rootNode)
	}

	r = svc.op("restore-save", nil)
	if r["ok"] != true {
		t.Fatalf("restore-save failed: %v", r)
	}
	if _, err := os.Stat(restorePath); err != nil {
		t.Fatalf("restore file missing: %v", err)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	savedLayout := vaMap(saved, "layout")
	savedRoot := vaMap(savedLayout, "root")
	savedChildren := vaChildren(savedRoot)
	if vaStr(savedRoot, "kind") != "split" || vaNum(savedRoot, "ratio") != 0.4 ||
		len(savedChildren) < 2 || vaNum(savedChildren[1], "ratio") != 0.3 ||
		vaNum(vaRect(savedChildren[0]), "cols") != 32 {
		t.Fatalf("restore file did not persist ratios/rect: root=%v", savedRoot)
	}

	r = svc.op("pane", map[string]any{"action": "close", "pane": "pane-0", "base_seq": svc.seq})
	if r["ok"] != true || r["changed"] != true || vaStr(r, "closed_pane") != "pane-0" {
		t.Fatalf("close pane-0 failed: %v", r)
	}
	layout = vaLayout(r)
	rootNode = vaMap(layout, "root")
	rootChildren = vaChildren(rootNode)
	if vaStr(rootNode, "kind") != "split" || vaStr(rootNode, "orientation") != "horizontal" ||
		vaNum(rootNode, "ratio") != 0.3 || len(rootChildren) != 2 ||
		vaNum(vaRect(rootChildren[0]), "rows") != 7 || vaNum(vaRect(rootChildren[1]), "rows") != 16 {
		t.Fatalf("close sibling split ratio not preserved: %v", rootNode)
	}

	r = svc.op("pane", map[string]any{"action": "split", "orientation": "vertical"})
	if r["ok"] != true {
		t.Fatal("split after close failed")
	}
	layout = vaLayout(r)
	rootNode = vaMap(layout, "root")
	var newSplit map[string]any
	for _, child := range vaChildren(rootNode) {
		if vaStr(child, "kind") == "split" {
			newSplit = child
			break
		}
	}
	if vaStr(rootNode, "orientation") != "horizontal" || vaNum(rootNode, "ratio") != 0.3 ||
		newSplit == nil || vaStr(newSplit, "orientation") != "vertical" || vaHas(newSplit, "ratio") {
		t.Fatalf("new split ratio default mismatch: %v", rootNode)
	}

	r = svc.op("pane", map[string]any{"action": "max", "pane": "pane-1"})
	if r["ok"] != true || vaStr(vaRoot(r), "kind") != "pane" || vaHas(vaRoot(r), "ratio") {
		t.Fatal("max layout mismatch")
	}

	// New restore loads saved ratios/rects and can resize again.
	svc2 := vaOpen(t, work, "command", contextID, restorePath, "")
	r = svc2.op("view", nil)
	layout = vaLayout(r)
	rootNode = vaMap(layout, "root")
	rootChildren = vaChildren(rootNode)
	if vaNum(rootNode, "ratio") != 0.4 || len(rootChildren) < 2 ||
		vaNum(rootChildren[1], "ratio") != 0.3 || vaNum(vaRect(rootChildren[0]), "cols") != 32 ||
		len(vaChildren(rootChildren[1])) == 0 || vaNum(vaRect(vaChildren(rootChildren[1])[0]), "rows") != 7 {
		t.Fatalf("restored ratio layout mismatch: %v", rootNode)
	}
	st := svc2.requestOp("state", nil)
	vaAssertCanonicalContract(t, "restored", vaStr(st, "state"), vaStr(st, "frame"))
	r = svc2.op("pane", map[string]any{"action": "resize", "split": "root.1", "ratio": 0.5})
	innerAfter := vaChildren(vaRoot(r))[1]
	innerChildren = vaChildren(innerAfter)
	if r["ok"] != true || vaHas(innerAfter, "ratio") ||
		len(innerChildren) != 2 || vaNum(vaRect(innerChildren[0]), "rows") != 11 ||
		vaNum(vaRect(innerChildren[1]), "rows") != 12 {
		t.Fatalf("resize after restore to default failed: %v", r)
	}

	// Old restore without ratio fields defaults to 50/50 geometry.
	var old map[string]any
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatal(err)
	}
	oldLayout := vaMap(old, "layout")
	oldRoot := vaMap(oldLayout, "root")
	delete(oldRoot, "ratio")
	oldRootChildren := vaChildren(oldRoot)
	delete(oldRootChildren[1], "ratio")
	oldPath := filepath.Join(dir, "restore-old.json")
	oldBytes, err := json.MarshalIndent(old, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldPath, oldBytes, 0600); err != nil {
		t.Fatal(err)
	}
	svc3 := vaOpen(t, work, "command", contextID, oldPath, "")
	r = svc3.op("view", nil)
	layout = vaLayout(r)
	rootNode = vaMap(layout, "root")
	rootChildren = vaChildren(rootNode)
	innerChildren = vaChildren(rootChildren[1])
	if vaHas(rootNode, "ratio") || vaHas(rootChildren[1], "ratio") ||
		vaNum(vaRect(rootChildren[0]), "cols") != 40 || vaNum(vaRect(rootChildren[1]), "cols") != 40 ||
		len(innerChildren) != 2 || vaNum(vaRect(innerChildren[0]), "rows") != 11 ||
		vaNum(vaRect(innerChildren[1]), "rows") != 12 {
		t.Fatalf("old restore without ratios did not default 50/50: %v", rootNode)
	}

	// Invalid restore ratios are rejected at load with no service start.
	for _, tc := range []struct {
		label string
		ratio float64
	}{{"low", 0.01}, {"high", 1.2}, {"zero", 0}} {
		var bad map[string]any
		if err := json.Unmarshal(data, &bad); err != nil {
			t.Fatal(err)
		}
		badRoot := vaMap(vaMap(bad, "layout"), "root")
		badRoot["ratio"] = tc.ratio
		badPath := filepath.Join(dir, "restore-bad-"+tc.label+".json")
		badBytes, err := json.MarshalIndent(bad, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(badPath, badBytes, 0600); err != nil {
			t.Fatal(err)
		}
		badSvc := newContextService(sliceNew(work), &revealCaptureIO{}, contextID, "command", 8)
		badSvc.restorePath = badPath
		_, loadErr := badSvc.loadRestoreIfExists(badPath)
		if loadErr == nil {
			t.Fatalf("invalid restore ratio %s was accepted", tc.label)
		}
		if !strings.Contains(strings.ToLower(loadErr.Error()), "restore") {
			t.Fatalf("invalid restore ratio %s error missing restore: %v", tc.label, loadErr)
		}
		badSvc.closeAsync()
	}

	// Read-only role denies resize with no mutation/seq bump.
	ro := vaOpen(t, work, "read-only", contextID, restorePath, "")
	before := ro.requestOp("view", nil)
	layoutBefore := vaMustJSON(t, vaLayout(before))
	seqBefore := ro.seq
	r = ro.requestOp("pane", map[string]any{
		"action": "resize", "split": "root", "ratio": 0.25, "base_seq": seqBefore,
	})
	if r["ok"] != false || vaStr(r, "code") != "capability_denied" || vaNum(r, "seq") != float64(seqBefore) {
		t.Fatalf("read-only resize should be capability_denied: %v", r)
	}
	after := ro.requestOp("view", nil)
	if vaNum(after, "seq") != float64(seqBefore) || vaMustJSON(t, vaLayout(after)) != layoutBefore {
		t.Fatal("read-only resize mutated layout/seq")
	}
}
