package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In-process port of logic-go/duplicate-view-check.mjs (stage 54, todo 055).
// Exercises the split-duplication/duplicate-view targeting matrix over the
// service handler (focus/tab/history/scroll/pane close+max/attention/restore)
// without spawning Node or a service binary.

func vaHasViewID(view map[string]any, id string) bool {
	for _, item := range vaSlice(view, "views") {
		if v, ok := item.(map[string]any); ok && vaStr(v, "id") == id {
			return true
		}
	}
	return false
}

func vaClosedPanesJoined(v any) string {
	parts := []string{}
	for _, item := range vaSlice(v, "closed_panes") {
		if s, ok := item.(string); ok {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ",")
}

func TestDuplicateViewMatrixEditableFocusTabTargeting(t *testing.T) {
	t.Parallel()
	work := filepath.Join(t.TempDir(), "targeting-work")
	vaWriteWork(t, work, []string{"alpha.txt", "beta.txt", "gamma.txt"})
	svc := vaOpen(t, work, "command", "ctx-dup-targeting", "", "")

	r := svc.op("open-file", map[string]any{"path": "alpha.txt"})
	aID := vaStr(r, "view_id")
	r = svc.op("open-file", map[string]any{"path": "beta.txt"})
	bID := vaStr(r, "view_id")

	layout := vaLayout(r)
	tabs := vaSlice(layout, "tabs")
	if len(tabs) != 1 {
		t.Fatalf("open-file single-area setup mismatch: tabs=%v", tabs)
	}
	tab0, _ := tabs[0].(map[string]any)
	root := vaMap(layout, "root")
	if vaStr(tab0, "id") != "tab-0" || vaStr(tab0, "view") != bID ||
		vaNum(layout, "active_tab_index") != 0 || !vaBool(layout, "tab_bar_hidden") ||
		vaStr(root, "view") != bID || vaHas(root, "tabs") || !vaHasViewID(vaView(r), aID) {
		t.Fatalf("open-file single-area setup mismatch: %v", layout)
	}

	r = svc.op("pane", map[string]any{"action": "split", "orientation": "vertical", "view": aID})
	if vaStr(r, "pane") != vaStr(vaLayout(r), "active_pane") ||
		vaStr(r, "focus") != aID || vaStr(vaLayout(r), "active_pane") != vaStr(r, "pane") {
		t.Fatalf("split alpha focus/pane mismatch: %v", r)
	}
	betaBeforeSplit := vaFindPane(vaView(r), "pane-0")
	root = vaRoot(r)
	children := vaChildren(root)
	if betaBeforeSplit == nil || vaStr(betaBeforeSplit, "view") != bID ||
		vaStr(root, "kind") != "split" || vaStr(root, "orientation") != "vertical" ||
		len(children) != 2 || vaStr(children[0], "view") != bID ||
		vaStr(children[1], "view") != aID || vaHas(children[0], "tabs") ||
		len(vaSlice(vaLayout(r), "tabs")) != 1 {
		t.Fatalf("split duplication layout mismatch: %v", vaLayout(r))
	}
	p0Base := vaPaneStateOf(t, children[0])
	p1Base := vaPaneStateOf(t, children[1])
	splitPaneID := vaStr(r, "pane")

	r = svc.op("focus", map[string]any{"view": aID})
	if vaStr(r, "pane") != splitPaneID || vaStr(r, "focus") != aID ||
		vaStr(vaLayout(r), "active_pane") != splitPaneID {
		t.Fatalf("focus active-pane showing duplicate mismatch: %v", r)
	}
	vaAssertPaneUnchanged(t, vaView(r), "pane-0", p0Base, "focus showing")
	vaAssertPaneUnchanged(t, vaView(r), splitPaneID, p1Base, "focus showing")

	r = svc.op("pane", map[string]any{"action": "focus", "pane": "pane-0"})
	if vaStr(vaLayout(r), "active_pane") != "pane-0" || vaStr(r, "focus") != bID {
		t.Fatalf("pane focus pane-0 mismatch: %v", r)
	}
	r = svc.op("focus", map[string]any{"view": aID})
	if vaStr(r, "pane") != splitPaneID || vaStr(r, "focus") != aID ||
		vaStr(vaLayout(r), "active_pane") != splitPaneID {
		t.Fatalf("focus duplicate did not prefer actively showing pane: %v", r)
	}
	vaAssertPaneUnchanged(t, vaView(r), "pane-0", p0Base, "focus showing preference")
	vaAssertPaneUnchanged(t, vaView(r), splitPaneID, p1Base, "focus showing preference")

	r = svc.op("focus", map[string]any{"pane": "pane-0", "view": aID})
	if vaStr(r, "pane") != "pane-0" || vaStr(r, "focus") != aID ||
		vaStr(vaLayout(r), "active_pane") != "pane-0" ||
		vaStr(vaFindPane(vaView(r), "pane-0"), "view") != aID {
		t.Fatalf("explicit pane+view focus mismatch: %v", r)
	}
	vaAssertPaneUnchanged(t, vaView(r), splitPaneID, p1Base, "explicit pane+view")

	seqBeforeError := svc.seq
	errResp := svc.requestOp("focus", map[string]any{"pane": "pane-0", "view": "view-999"})
	if errResp["ok"] != false || vaStr(errResp, "code") != "view_not_found" ||
		vaNum(errResp, "seq") != float64(seqBeforeError) {
		t.Fatalf("explicit pane+missing view error mismatch: %v", errResp)
	}
	r = svc.op("view", nil)
	vaAssertPaneUnchanged(t, vaView(r), splitPaneID, p1Base, "explicit pane error no mutation")

	for _, tc := range []struct {
		action string
		fields map[string]any
	}{
		{"next", map[string]any{}},
		{"prev", map[string]any{}},
		{"select", map[string]any{"view": aID}},
		{"add", map[string]any{}},
		{"close", map[string]any{}},
	} {
		before := svc.op("view", nil)
		beforeSeq := vaNum(before, "seq")
		fields := map[string]any{"action": tc.action}
		for k, v := range tc.fields {
			fields[k] = v
		}
		res := svc.requestOp("tab", fields)
		if res["ok"] != false || vaStr(res, "code") != "unsupported" ||
			vaStr(res, "reason") != "tabs_removed" || res["no_mutation"] != true ||
			vaNum(res, "seq") != beforeSeq {
			t.Fatalf("removed tab %s mismatch: %v", tc.action, res)
		}
		after := svc.op("view", nil)
		if vaNum(after, "seq") != beforeSeq ||
			vaMustJSON(t, vaLayout(after)) != vaMustJSON(t, vaLayout(before)) ||
			len(vaSlice(vaLayout(after), "tabs")) != 1 {
			t.Fatalf("removed tab %s mutated layout", tc.action)
		}
	}
	r = svc.op("focus", map[string]any{"view": bID})
	if r["ok"] != true || vaStr(r, "focus") != bID ||
		len(vaSlice(vaLayout(r), "tabs")) != 1 ||
		vaStr(vaFindPane(vaView(r), "pane-0"), "view") != bID {
		t.Fatalf("focus detached beta into active pane mismatch: %v", r)
	}
	vaAssertAllViewsPresent(t, vaView(r), []string{aID, bID}, []string{"alpha.txt", "beta.txt"}, "removed tab ops")
}

func TestDuplicateViewMatrixHistoryScrollCloseMaxRestore(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	work := filepath.Join(base, "matrix-work")
	restorePath := filepath.Join(base, "duplicate-restore.json")
	contextID := "ctx-dup-matrix"
	names := []string{"alpha.txt", "beta.txt"}
	vaWriteWork(t, work, names)
	svc := vaOpen(t, work, "command", contextID, restorePath, "")

	r := svc.op("open-file", map[string]any{"path": "alpha.txt"})
	aID := vaStr(r, "view_id")
	r = svc.op("open-file", map[string]any{"path": "beta.txt", "open_in": "split", "orientation": "vertical"})
	bID := vaStr(r, "view_id")
	splitBetaID := vaStr(vaChildren(vaRoot(r))[1], "id")

	layout := vaLayout(r)
	root := vaMap(layout, "root")
	children := vaChildren(root)
	tabs := vaSlice(layout, "tabs")
	if vaStr(layout, "focus") != bID || vaStr(root, "kind") != "split" || len(children) != 2 ||
		vaStr(children[0], "view") != aID || vaStr(children[1], "view") != bID ||
		len(tabs) != 1 || vaNum(layout, "active_tab_index") != 0 ||
		!vaBool(layout, "tab_bar_hidden") {
		t.Fatalf("history/scroll split failed: %v", layout)
	}

	r = svc.op("focus", map[string]any{"pane": "pane-0", "view": bID})
	if vaStr(vaLayout(r), "focus") != bID || vaStr(vaFindPane(vaView(r), "pane-0"), "view") != bID {
		t.Fatal("explicit focus pane-0 beta failed")
	}
	r = svc.op("history", map[string]any{"action": "back", "pane": "pane-0"})
	if r["ok"] != true || vaStr(r, "focus") != aID || vaStr(vaFindPane(vaView(r), "pane-0"), "view") != aID {
		t.Fatalf("history pane-0 back mismatch: %v", r)
	}
	splitBefore := vaPaneStateOf(t, vaFindPane(vaView(r), splitBetaID))
	r = svc.op("history", map[string]any{"action": "forward", "pane": "pane-0"})
	if r["ok"] != true || vaStr(r, "focus") != bID || vaStr(vaFindPane(vaView(r), "pane-0"), "view") != bID {
		t.Fatalf("history pane-0 forward mismatch: %v", r)
	}
	vaAssertPaneUnchanged(t, vaView(r), splitBetaID, splitBefore, "history pane-0 forward")

	r = svc.op("view-scroll", map[string]any{"view": bID, "y": 7})
	if r["ok"] != true || vaStr(r, "pane") != "pane-0" || vaNum(vaMap(r, "scroll"), "y") != 7 ||
		vaNum(vaMap(vaFindPane(vaView(r), "pane-0"), "scroll"), "y") != 7 ||
		vaNum(vaMap(vaFindPane(vaView(r), splitBetaID), "scroll"), "y") != 0 {
		t.Fatalf("view-scroll duplicate view mismatch: %v", r)
	}
	r = svc.op("view-scroll", map[string]any{"pane": splitBetaID, "y": 7})
	if r["ok"] != true || vaStr(r, "pane") != splitBetaID ||
		vaNum(vaMap(vaFindPane(vaView(r), splitBetaID), "scroll"), "y") != 7 {
		t.Fatalf("view-scroll explicit split pane mismatch: %v", vaLayout(r))
	}
	r = svc.op("view-scroll", map[string]any{"pane": "pane-0", "y": 3})
	if r["ok"] != true || vaStr(r, "pane") != "pane-0" ||
		vaNum(vaMap(vaFindPane(vaView(r), "pane-0"), "scroll"), "y") != 3 ||
		vaNum(vaMap(vaFindPane(vaView(r), splitBetaID), "scroll"), "y") != 7 {
		t.Fatalf("view-scroll explicit pane mismatch: %v", vaLayout(r))
	}

	r = svc.op("focus", map[string]any{"pane": "pane-0", "view": aID})
	if vaStr(r, "focus") != aID || vaStr(vaFindPane(vaView(r), "pane-0"), "view") != aID {
		t.Fatal("pre-restore focus pane-0 alpha failed")
	}
	r = svc.op("view-scroll", map[string]any{"pane": "pane-0", "y": 3})
	if r["ok"] != true || vaStr(r, "pane") != "pane-0" ||
		vaNum(vaMap(vaFindPane(vaView(r), "pane-0"), "scroll"), "y") != 3 {
		t.Fatalf("pre-restore alpha scroll mismatch: %v", vaLayout(r))
	}
	expectedP0 := vaWantPane(aID, 0, 3, []string{aID, bID, aID}, 2)
	expectedP1 := vaWantPane(bID, 0, 7, []string{bID}, 0)
	vaAssertPaneState(t, vaFindPane(vaView(r), "pane-0"), expectedP0, "pre-restore pane-0")
	vaAssertPaneState(t, vaFindPane(vaView(r), splitBetaID), expectedP1, "pre-restore split pane")
	layout = vaLayout(r)
	if vaStr(layout, "active_pane") != "pane-0" || vaStr(layout, "focus") != aID ||
		vaNum(layout, "active_tab_index") != 0 || len(vaSlice(layout, "tabs")) != 1 {
		t.Fatalf("pre-restore layout mismatch: %v", layout)
	}

	r = svc.op("restore-save", nil)
	if r["ok"] != true {
		t.Fatalf("restore-save failed: %v", r)
	}
	if _, err := os.Stat(restorePath); err != nil {
		t.Fatalf("restore file missing: %v", err)
	}
	savedData, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(savedData, &saved); err != nil {
		t.Fatal(err)
	}
	savedLayout := vaMap(saved, "layout")
	savedTabs := vaSlice(savedLayout, "tabs")
	if len(savedTabs) != 1 {
		t.Fatalf("saved restore single-area layout mismatch: %v", savedLayout)
	}
	savedTab0, _ := savedTabs[0].(map[string]any)
	savedRoot := vaMap(savedLayout, "root")
	if vaStr(savedTab0, "id") != "tab-0" || vaNum(savedLayout, "active_tab_index") != 0 ||
		vaStr(savedLayout, "active_tab") != "tab-0" || !vaBool(savedLayout, "tab_bar_hidden") ||
		vaStr(savedRoot, "kind") != "split" || vaStr(vaMap(savedTab0, "root"), "kind") != "split" {
		t.Fatalf("saved restore single-area layout mismatch: %v", savedLayout)
	}
	vaAssertPaneState(t, vaFindPaneInLayout(savedLayout, "pane-0"), expectedP0, "saved restore pane-0")
	vaAssertPaneState(t, vaFindPaneInLayout(savedLayout, splitBetaID), expectedP1, "saved restore split pane")

	svc2 := vaOpen(t, work, "command", contextID, restorePath, "")
	r = svc2.op("view", nil)
	layout = vaLayout(r)
	if len(vaSlice(layout, "tabs")) != 1 || vaNum(layout, "active_tab_index") != 0 ||
		!vaBool(layout, "tab_bar_hidden") || vaStr(layout, "active_pane") != "pane-0" ||
		vaStr(layout, "focus") != aID {
		t.Fatalf("restored layout state mismatch: %v", layout)
	}
	vaAssertPaneState(t, vaFindPane(vaView(r), "pane-0"), expectedP0, "restored pane-0")
	vaAssertPaneState(t, vaFindPane(vaView(r), splitBetaID), expectedP1, "restored split pane")
	vaAssertAllViewsPresent(t, vaView(r), []string{aID, bID}, names, "restore round-trip")

	r = svc2.op("focus", map[string]any{"view": aID})
	if vaStr(r, "pane") != "pane-0" || vaStr(r, "focus") != aID {
		t.Fatalf("post-restore focus alpha mismatch: %v", r)
	}
	r = svc2.op("pane", map[string]any{"action": "close", "view": bID})
	root = vaRoot(r)
	tabs = vaSlice(vaLayout(r), "tabs")
	var tab0View string
	if len(tabs) == 1 {
		if tab0, ok := tabs[0].(map[string]any); ok {
			tab0View = vaStr(tab0, "view")
		}
	}
	if r["ok"] != true || vaStr(r, "closed_pane") != splitBetaID || vaStr(r, "pane") != "pane-0" ||
		vaStr(r, "focus") != aID || vaStr(root, "kind") != "pane" || vaStr(root, "view") != aID ||
		len(tabs) != 1 || tab0View != aID {
		t.Fatalf("pane close duplicate view mismatch: %v", r)
	}
	vaAssertAllViewsPresent(t, vaView(r), []string{aID, bID}, names, "pane close duplicate")

	r = svc2.op("pane", map[string]any{"action": "split", "orientation": "horizontal", "view": bID})
	maxTarget := vaStr(r, "pane")
	r = svc2.op("pane", map[string]any{"action": "max", "view": bID})
	root = vaRoot(r)
	tabs = vaSlice(vaLayout(r), "tabs")
	tab0View = ""
	if len(tabs) == 1 {
		if tab0, ok := tabs[0].(map[string]any); ok {
			tab0View = vaStr(tab0, "view")
		}
	}
	if r["ok"] != true || vaStr(r, "pane") != maxTarget || vaStr(r, "focus") != bID ||
		vaClosedPanesJoined(r) != "pane-0" || vaStr(root, "kind") != "pane" ||
		vaStr(root, "id") != maxTarget || vaStr(root, "view") != bID ||
		len(tabs) != 1 || tab0View != bID {
		t.Fatalf("pane max duplicate active view mismatch: %v", r)
	}
	vaAssertAllViewsPresent(t, vaView(r), []string{aID, bID}, names, "pane max duplicate")
}

func TestDuplicateViewMatrixAttentionTargeting(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	work := filepath.Join(base, "attention-work")
	fixture := filepath.Join(base, "attention.events.jsonl")
	vaWriteWork(t, work, []string{"alpha.txt"})
	events := []string{
		`{"type":"server.connected","data":{}}`,
		`{"type":"session.created","data":{"sessionID":"ses_main","title":"Main","agent":"build"}}`,
		`{"type":"permission.asked","data":{"id":"perm_main_1","sessionID":"ses_main","action":"edit","resources":["alpha.txt"]}}`,
		`{"type":"session.created","data":{"sessionID":"ses_sub","parentID":"ses_main","title":"Sub","agent":"explore"}}`,
		`{"type":"permission.asked","data":{"id":"perm_sub_1","sessionID":"ses_sub","action":"bash","resources":["ls"]}}`,
	}
	if err := os.WriteFile(fixture, []byte(strings.Join(events, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	svc := vaOpen(t, work, "edit", "ctx-dup-attention", "", fixture)

	r := svc.requestOp("view", nil)
	if r["ok"] != true {
		t.Fatalf("view failed: %v", r)
	}
	view := vaView(r)
	main := vaExternalView(view, "ses_main")
	sub := vaExternalView(view, "ses_sub")
	if main == nil || sub == nil {
		t.Fatalf("fixture main/sub views missing: main=%v sub=%v view=%v", main, sub, view)
	}
	attention := vaSlice(vaMap(view, "domain"), "attention")
	hasMainAtt, hasSubAtt := false, false
	for _, item := range attention {
		if a, ok := item.(map[string]any); ok {
			if vaStr(a, "id") == "perm_main_1" {
				hasMainAtt = true
			}
			if vaStr(a, "id") == "perm_sub_1" {
				hasSubAtt = true
			}
		}
	}
	if !hasMainAtt || !hasSubAtt {
		t.Fatalf("fixture attention entries missing: %v", attention)
	}
	if n, ok := vaNumOK(r, "seq"); ok {
		svc.seq = int(n)
	}
	mainID := vaStr(main, "id")
	subID := vaStr(sub, "id")
	layout := vaLayout(r)
	root := vaMap(layout, "root")
	tabs := vaSlice(layout, "tabs")
	if len(tabs) != 1 {
		t.Fatalf("fixture layout tabs mismatch: %v", layout)
	}
	tab0, _ := tabs[0].(map[string]any)
	if vaStr(tab0, "view") != mainID || vaNum(layout, "active_tab_index") != 0 ||
		!vaBool(layout, "tab_bar_hidden") || vaStr(root, "view") != mainID ||
		!vaHasViewID(view, subID) {
		t.Fatalf("fixture should create single-area main with detached sub: %v", layout)
	}

	r = svc.op("pane", map[string]any{"action": "split", "orientation": "vertical", "session": "ses_sub"})
	subPane := vaStr(r, "pane")
	root = vaRoot(r)
	children := vaChildren(root)
	if vaStr(r, "focus") != subID || vaStr(root, "kind") != "split" || len(children) != 2 ||
		vaStr(children[0], "view") != mainID || vaStr(children[1], "view") != subID ||
		len(vaSlice(vaLayout(r), "tabs")) != 1 {
		t.Fatalf("attention split sub failed: %v", vaLayout(r))
	}

	p0BeforeAtt := vaPaneStateOf(t, vaFindPane(vaView(r), "pane-0"))
	r = svc.op("attention", map[string]any{"action": "focus", "attention_id": "perm_sub_1"})
	if vaStr(r, "focus") != subID || vaStr(vaLayout(r), "active_pane") != subPane {
		t.Fatalf("attention sub did not use active showing pane: %v", r)
	}
	vaAssertPaneUnchanged(t, vaView(r), "pane-0", p0BeforeAtt, "attention sub")

	r = svc.op("pane", map[string]any{"action": "focus", "pane": "pane-0"})
	if vaStr(r, "focus") != mainID || vaStr(vaLayout(r), "active_pane") != "pane-0" {
		t.Fatal("attention focus pane-0 failed")
	}
	r = svc.op("attention", map[string]any{"action": "focus", "attention_id": "perm_main_1"})
	if vaStr(r, "focus") != mainID || vaStr(vaLayout(r), "active_pane") != "pane-0" {
		t.Fatalf("attention main active-pane preference mismatch: %v", r)
	}
	vaAssertPaneUnchanged(t, vaView(r), subPane, vaPaneStateOf(t, vaFindPane(vaView(r), subPane)), "attention main unchanged")

	r = svc.op("focus", map[string]any{"pane": "pane-0", "view": subID})
	if vaStr(r, "focus") != subID || vaStr(vaLayout(r), "active_pane") != "pane-0" ||
		vaStr(vaFindPane(vaView(r), "pane-0"), "view") != subID {
		t.Fatalf("duplicate sub into pane-0 failed: %v", r)
	}
	p1Before := vaPaneStateOf(t, vaFindPane(vaView(r), subPane))
	r = svc.op("attention", map[string]any{"action": "focus", "attention_id": "perm_sub_1"})
	if vaStr(r, "focus") != subID || vaStr(vaLayout(r), "active_pane") != "pane-0" ||
		len(vaSlice(vaLayout(r), "tabs")) != 1 {
		t.Fatalf("attention sub active duplicate preference mismatch: %v", r)
	}
	vaAssertPaneUnchanged(t, vaView(r), subPane, p1Before, "attention active duplicate")
	r = svc.op("pane", map[string]any{"action": "focus", "pane": subPane})
	if vaStr(r, "focus") != subID || vaStr(vaLayout(r), "active_pane") != subPane {
		t.Fatal("focus sub split pane failed")
	}
	r = svc.op("attention", map[string]any{"action": "focus", "attention_id": "perm_sub_1"})
	if vaStr(r, "focus") != subID || vaStr(vaLayout(r), "active_pane") != subPane {
		t.Fatalf("attention sub focused duplicate mismatch: %v", r)
	}
}
