package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Shared in-process harness for the converted pane-resize and duplicate-view
// acceptance stages. Drives contextService.handleLine over a recording serviceIO
// with t.TempDir fixtures; no Node process or service binary is spawned.

type vaSession struct {
	t      *testing.T
	svc    *contextService
	ioc    *revealCaptureIO
	seq    int
	nextID int
}

func vaOpen(t *testing.T, work, role, contextID, restorePath, fixturePath string) *vaSession {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, contextID, role, 8)
	svc.dirWatchIntervalMs = 0
	svc.fileWatchIntervalMs = 0
	svc.restorePath = restorePath
	if fixturePath != "" {
		if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: fixturePath, workRoot: work}); err != nil {
			t.Fatalf("configureAdapter failed: %v", err)
		}
	}
	t.Cleanup(func() { svc.closeAsync() })
	s := &vaSession{t: t, svc: svc, ioc: ioc}
	if restorePath != "" {
		if _, err := svc.loadRestoreIfExists(restorePath); err != nil {
			t.Fatalf("restore load failed: %v", err)
		}
	}
	hello := s.requestRaw(map[string]any{
		"v": 1, "id": s.allocID(), "op": "hello",
		"protocol": "trich-context", "protocol_version": 1, "role": role,
	})
	if hello["ok"] != true {
		t.Fatalf("hello failed: %v", hello)
	}
	if n, ok := vaNumOK(hello, "seq"); ok {
		s.seq = int(n)
	}
	initial := s.requestRaw(map[string]any{"v": 1, "id": s.allocID(), "op": "view"})
	if initial["ok"] != true {
		t.Fatalf("initial view failed: %v", initial)
	}
	if n, ok := vaNumOK(initial, "seq"); ok {
		s.seq = int(n)
	}
	return s
}

func (s *vaSession) allocID() string {
	s.nextID++
	return fmt.Sprintf("va-r%d", s.nextID)
}

func (s *vaSession) requestRaw(req map[string]any) map[string]any {
	s.t.Helper()
	base := map[string]any{}
	for k, v := range req {
		base[k] = v
	}
	if _, ok := base["v"]; !ok {
		base["v"] = 1
	}
	if _, ok := base["id"]; !ok {
		base["id"] = s.allocID()
	}
	line, err := json.Marshal(base)
	if err != nil {
		s.t.Fatalf("marshal request: %v", err)
	}
	s.svc.handleLine(string(line))
	return s.ioc.lastResponse(s.t)
}

func (s *vaSession) requestOp(op string, fields map[string]any) map[string]any {
	s.t.Helper()
	req := map[string]any{"op": op}
	for k, v := range fields {
		req[k] = v
	}
	r := s.requestRaw(req)
	if r["ok"] == true {
		if n, ok := vaNumOK(r, "seq"); ok {
			s.seq = int(n)
		}
	}
	return r
}

func (s *vaSession) op(name string, fields map[string]any) map[string]any {
	s.t.Helper()
	r := s.requestOp(name, fields)
	if r["ok"] != true {
		s.t.Fatalf("%s failed: %v", name, r)
	}
	return r
}

func vaMap(v any, key string) map[string]any {
	if m, ok := v.(map[string]any); ok {
		if child, ok := m[key].(map[string]any); ok {
			return child
		}
	}
	return nil
}

func vaStr(v any, key string) string {
	if m, ok := v.(map[string]any); ok {
		if s, ok := m[key].(string); ok {
			return s
		}
	}
	return ""
}

func vaStrOK(v any, key string) (string, bool) {
	if m, ok := v.(map[string]any); ok {
		if s, ok := m[key].(string); ok {
			return s, true
		}
	}
	return "", false
}

func vaNumOK(v any, key string) (float64, bool) {
	if m, ok := v.(map[string]any); ok {
		if n, ok := m[key].(float64); ok {
			return n, true
		}
	}
	return 0, false
}

func vaNum(v any, key string) float64 {
	n, _ := vaNumOK(v, key)
	return n
}

func vaBool(v any, key string) bool {
	if m, ok := v.(map[string]any); ok {
		if b, ok := m[key].(bool); ok {
			return b
		}
	}
	return false
}

func vaBoolOK(v any, key string) (bool, bool) {
	if m, ok := v.(map[string]any); ok {
		if b, ok := m[key].(bool); ok {
			return b, true
		}
	}
	return false, false
}

func vaSlice(v any, key string) []any {
	if m, ok := v.(map[string]any); ok {
		if a, ok := m[key].([]any); ok {
			return a
		}
	}
	return nil
}

func vaSliceOK(v any, key string) ([]any, bool) {
	if m, ok := v.(map[string]any); ok {
		if a, ok := m[key].([]any); ok {
			return a, true
		}
	}
	return nil, false
}

func vaHas(v any, key string) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, exists := m[key]
	return exists
}

func vaView(r map[string]any) map[string]any {
	return vaMap(r, "view")
}

func vaLayout(r map[string]any) map[string]any {
	return vaMap(vaView(r), "layout")
}

func vaRoot(r map[string]any) map[string]any {
	return vaMap(vaLayout(r), "root")
}

func vaChildren(node map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, item := range vaSlice(node, "children") {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func vaRect(node map[string]any) map[string]any {
	return vaMap(node, "rect")
}

func vaWalkPane(node map[string]any, id string) map[string]any {
	if node == nil {
		return nil
	}
	if vaStr(node, "kind") == "pane" {
		if id == "" || vaStr(node, "id") == id {
			return node
		}
		return nil
	}
	for _, child := range vaChildren(node) {
		if found := vaWalkPane(child, id); found != nil {
			return found
		}
	}
	return nil
}

func vaFindPane(view map[string]any, id string) map[string]any {
	return vaWalkPane(vaMap(vaMap(view, "layout"), "root"), id)
}

func vaFindPaneInLayout(layout map[string]any, id string) map[string]any {
	roots := []map[string]any{}
	if root := vaMap(layout, "root"); root != nil {
		roots = append(roots, root)
	}
	for _, item := range vaSlice(layout, "tabs") {
		if tab, ok := item.(map[string]any); ok {
			if root := vaMap(tab, "root"); root != nil {
				roots = append(roots, root)
			}
		}
	}
	for _, root := range roots {
		if found := vaWalkPane(root, id); found != nil {
			return found
		}
	}
	return nil
}

type vaPaneState struct {
	View            string
	Scroll          *[2]float64
	History         []string
	HistoryIndex    float64
	HasHistoryIndex bool
}

func vaPaneStateOf(t *testing.T, pane map[string]any) vaPaneState {
	t.Helper()
	if pane == nil {
		t.Fatal("pane missing")
	}
	out := vaPaneState{View: vaStr(pane, "view")}
	if scroll := vaMap(pane, "scroll"); scroll != nil {
		v := [2]float64{vaNum(scroll, "x"), vaNum(scroll, "y")}
		out.Scroll = &v
	}
	out.History = []string{}
	for _, item := range vaSlice(pane, "history") {
		if s, ok := item.(string); ok {
			out.History = append(out.History, s)
		}
	}
	if n, ok := vaNumOK(pane, "history_index"); ok {
		out.HistoryIndex = n
		out.HasHistoryIndex = true
	}
	return out
}

func vaWantPane(view string, scrollX, scrollY float64, history []string, idx float64) vaPaneState {
	scroll := [2]float64{scrollX, scrollY}
	return vaPaneState{
		View: view, Scroll: &scroll, History: history,
		HistoryIndex: idx, HasHistoryIndex: true,
	}
}

func vaAssertPaneState(t *testing.T, pane map[string]any, want vaPaneState, label string) {
	t.Helper()
	got := vaPaneStateOf(t, pane)
	if !reflect.DeepEqual(got, want) {
		gotJ, _ := json.Marshal(got)
		wantJ, _ := json.Marshal(want)
		t.Fatalf("%s mismatch: want %s got %s", label, wantJ, gotJ)
	}
}

func vaAssertPaneUnchanged(t *testing.T, view map[string]any, id string, before vaPaneState, label string) {
	t.Helper()
	pane := vaFindPane(view, id)
	if pane == nil {
		t.Fatalf("%s: pane %s missing", label, id)
	}
	vaAssertPaneState(t, pane, before, label+" pane "+id)
}

func vaEditableView(view map[string]any, name string) map[string]any {
	for _, item := range vaSlice(view, "views") {
		v, ok := item.(map[string]any)
		if !ok || vaStr(v, "kind") != "editable" {
			continue
		}
		buf := vaMap(v, "buffer")
		if buf != nil && vaStr(buf, "name") == name {
			return v
		}
	}
	return nil
}

func vaExternalView(view map[string]any, sessionID string) map[string]any {
	for _, item := range vaSlice(view, "views") {
		v, ok := item.(map[string]any)
		if !ok || vaStr(v, "kind") != "external-stream" {
			continue
		}
		ext := vaMap(v, "external")
		if ext != nil && vaStr(ext, "session_id") == sessionID {
			return v
		}
	}
	return nil
}

func vaAssertAllViewsPresent(t *testing.T, view map[string]any, ids, names []string, label string) {
	t.Helper()
	for _, id := range ids {
		found := false
		for _, item := range vaSlice(view, "views") {
			if v, ok := item.(map[string]any); ok && vaStr(v, "id") == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s: view %s was lost", label, id)
		}
	}
	for _, name := range names {
		if vaEditableView(view, name) == nil {
			t.Fatalf("%s: buffer %s was lost", label, name)
		}
	}
}

func vaMustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func vaWriteLines(t *testing.T, path, prefix string) {
	t.Helper()
	lines := make([]string, 40)
	for i := 0; i < 40; i++ {
		lines[i] = fmt.Sprintf("%s line %d", prefix, i)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0666); err != nil {
		t.Fatal(err)
	}
}

func vaWriteWork(t *testing.T, work string, names []string) {
	t.Helper()
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		vaWriteLines(t, filepath.Join(work, name), strings.TrimSuffix(name, ".txt"))
	}
}

func vaWriteShortWork(t *testing.T, work string, names []string) {
	t.Helper()
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"-one\n"+name+"-two\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
}

func vaAssertCanonicalContract(t *testing.T, label, stateText, frameText string) {
	t.Helper()
	dir := t.TempDir()
	for _, tc := range []struct {
		ext  string
		head string
		text string
	}{
		{"state", "state", stateText},
		{"frame", "frame", frameText},
	} {
		path := filepath.Join(dir, label+"."+tc.ext)
		if err := os.WriteFile(path, []byte(tc.text), 0600); err != nil {
			t.Fatal(err)
		}
		forms, errMsg, _, _ := sxParseFile(path)
		if errMsg != "" {
			t.Fatalf("%s canonical .%s parse failed: %s", label, tc.ext, errMsg)
		}
		if len(forms) == 0 {
			t.Fatalf("%s canonical .%s has no forms", label, tc.ext)
		}
		head, ok := sxHead(forms[0])
		if !ok || head != tc.head {
			t.Fatalf("%s canonical .%s head=%q want %q", label, tc.ext, head, tc.head)
		}
		canonical := string(sxPrintCanonical(forms[0]))
		if canonical != tc.text {
			t.Fatalf("%s canonical .%s formatting mismatch", label, tc.ext)
		}
	}
}
