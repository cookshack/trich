package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// In-process port of the M7-T4 query-replace integration check (todo 090).
// The production service is driven through handleLine with a recording IO, so
// each assertion group runs without spawning Node or a service binary; the
// canonical scenario parity assertions remain covered by the C/Go scenario
// parity stages and existing golden fixtures.

type qrIO struct {
	mu        sync.Mutex
	responses [][]byte
	events    [][]byte
}

func (q *qrIO) writeResponse(line []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.responses = append(q.responses, append([]byte(nil), line...))
	return nil
}

func (q *qrIO) writeEvent(line []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.events = append(q.events, append([]byte(nil), line...))
	return nil
}

func (q *qrIO) last(t *testing.T) map[string]any {
	t.Helper()
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.responses) == 0 {
		t.Fatal("no response captured")
	}
	var out map[string]any
	if err := json.Unmarshal(q.responses[len(q.responses)-1], &out); err != nil {
		t.Fatalf("invalid response JSON: %v", err)
	}
	return out
}

func (q *qrIO) allText() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var b strings.Builder
	for _, line := range q.responses {
		b.Write(line)
		b.WriteByte('\n')
	}
	for _, line := range q.events {
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.String()
}

type qrSession struct {
	t   *testing.T
	svc *contextService
	io  *qrIO
	id  int
}

func newQRSession(t *testing.T, work, role, contextID, token string) *qrSession {
	t.Helper()
	ioc := &qrIO{}
	svc := newContextService(sliceNew(work), ioc, contextID, role, 8)
	svc.dirWatchIntervalMs = 0
	svc.fileWatchIntervalMs = 0
	if token != "" {
		svc.requireToken = true
		svc.authToken = token
	}
	s := &qrSession{t: t, svc: svc, io: ioc}
	hello := map[string]any{
		"v": 1, "id": s.nextID(), "op": "hello",
		"protocol": "trich-context", "protocol_version": 1, "role": role,
	}
	if token != "" {
		hello["token"] = token
	}
	r := s.call(hello)
	if r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return s
}

func (s *qrSession) nextID() string {
	s.id++
	return fmt.Sprintf("r%d", s.id)
}

func (s *qrSession) call(req map[string]any) map[string]any {
	if _, ok := req["v"]; !ok {
		req["v"] = 1
	}
	if _, ok := req["id"]; !ok {
		req["id"] = s.nextID()
	}
	line, err := json.Marshal(req)
	if err != nil {
		s.t.Fatalf("marshal request: %v", err)
	}
	s.svc.handleLine(string(line))
	return s.io.last(s.t)
}

func (s *qrSession) request(op string, fields map[string]any) map[string]any {
	req := map[string]any{"op": op}
	for k, v := range fields {
		req[k] = v
	}
	return s.call(req)
}

func (s *qrSession) apply(event []any, baseSeq *int) map[string]any {
	req := map[string]any{"op": "apply", "event": event}
	if baseSeq != nil {
		req["base_seq"] = *baseSeq
	}
	return s.call(req)
}

func (s *qrSession) applyOK(event []any) map[string]any {
	s.t.Helper()
	r := s.apply(event, nil)
	if r["ok"] != true {
		s.t.Fatalf("apply %v failed: %v", event, r)
	}
	return r
}

func (s *qrSession) openOK(path string) map[string]any {
	s.t.Helper()
	r := s.request("open", map[string]any{"path": path})
	if r["ok"] != true {
		s.t.Fatalf("open %s failed: %v", path, r)
	}
	return r
}

func qrView(r map[string]any) map[string]any {
	v, _ := r["view"].(map[string]any)
	return v
}

func qrBuffer(r map[string]any) map[string]any {
	b, _ := qrView(r)["buffer"].(map[string]any)
	return b
}

func qrPrompt(r map[string]any) map[string]any {
	p, _ := qrView(r)["prompt"].(map[string]any)
	return p
}

func qrInt(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

func qrPointOffset(r map[string]any) int {
	p, _ := qrView(r)["point"].(map[string]any)
	return qrInt(p["offset"])
}

func qrEcho(r map[string]any) string {
	s, _ := qrView(r)["echo"].(string)
	return s
}

func qrAssertPrompt(t *testing.T, r map[string]any, active bool, kind, text, label string) {
	t.Helper()
	p := qrPrompt(r)
	if p == nil {
		t.Fatalf("%s: missing prompt view: %v", label, r)
	}
	if p["active"] != active || p["kind"] != kind || p["text"] != text {
		t.Fatalf("%s: prompt mismatch got=%v want active=%v kind=%s text=%q",
			label, p, active, kind, text)
	}
	// Top-level prompt fields mirror the focused view.
	v := qrView(r)
	top, _ := v["prompt"].(map[string]any)
	if top == nil || top["active"] != active {
		t.Fatalf("%s: top-level prompt active mismatch: %v", label, top)
	}
}

func qrAssertCanonicalPrompt(t *testing.T, st map[string]any, active bool, kind, text, label string) {
	t.Helper()
	state, _ := st["state"].(string)
	kindWant := kind
	textWant := text
	if !active {
		kindWant = "minibuffer"
		textWant = ""
	}
	activeWant := 0
	if active {
		activeWant = 1
	}
	want := fmt.Sprintf(`(prompt (id 1) (kind %q) (text %q) (active %d))`, kindWant, textWant, activeWant)
	if !strings.Contains(state, want) {
		t.Fatalf("%s: canonical state prompt missing %s state=%.400s", label, want, state)
	}
}

func qrStart(t *testing.T, s *qrSession, find, replace string, key string) map[string]any {
	t.Helper()
	r := s.applyOK([]any{"key", key})
	qrAssertPrompt(t, r, true, "query-replace-from", "", "qr start "+key)
	r = s.applyOK([]any{"type", find})
	qrAssertPrompt(t, r, true, "query-replace-from", find, "qr type from")
	r = s.applyOK([]any{"key", "Enter"})
	qrAssertPrompt(t, r, true, "query-replace-to", "", "qr enter from")
	if replace != "-" {
		r = s.applyOK([]any{"type", replace})
		qrAssertPrompt(t, r, true, "query-replace-to", replace, "qr type to")
		r = s.applyOK([]any{"key", "Enter"})
	}
	return r
}

func qrWrite(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func qrRead(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestQueryReplaceTwoStepFlowSave(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	original := "foo bar foo baz foo\n"
	qrWrite(t, work, "flow.txt", original)
	s := newQRSession(t, work, "edit", "ctx-query-replace", "")
	s.openOK("flow.txt")

	r := s.applyOK([]any{"key", "A-%"})
	qrAssertPrompt(t, r, true, "query-replace-from", "", "A-% start")
	st := s.request("state", nil)
	qrAssertCanonicalPrompt(t, st, true, "query-replace-from", "", "A-% canonical")
	v := s.request("view", nil)
	if v["ok"] != true {
		t.Fatalf("view failed: %v", v)
	}
	qrAssertPrompt(t, map[string]any{"view": v["view"]}, true, "query-replace-from", "", "view A-% start")

	r = s.applyOK([]any{"type", "foo"})
	qrAssertPrompt(t, r, true, "query-replace-from", "foo", "type search")
	if qrBuffer(r)["text"] != original || qrBuffer(r)["modified"] != false || qrPointOffset(r) != 0 {
		t.Fatalf("typing search mutated buffer/point: %v", qrView(r))
	}
	r = s.applyOK([]any{"key", "Enter"})
	qrAssertPrompt(t, r, true, "query-replace-to", "", "Enter to replacement")
	st = s.request("state", nil)
	qrAssertCanonicalPrompt(t, st, true, "query-replace-to", "", "canonical to phase")
	r = s.applyOK([]any{"type", "qux"})
	qrAssertPrompt(t, r, true, "query-replace-to", "qux", "type replacement")
	if qrBuffer(r)["text"] != original || qrBuffer(r)["modified"] != false {
		t.Fatalf("typing replacement mutated buffer: %v", qrBuffer(r))
	}
	r = s.applyOK([]any{"key", "Enter"})
	qrAssertPrompt(t, r, true, "query-replace", "foo", "Enter confirm")
	if qrPointOffset(r) != 3 {
		t.Fatalf("initial match point mismatch: %d", qrPointOffset(r))
	}
	if qrBuffer(r)["text"] != original || qrBuffer(r)["modified"] != false {
		t.Fatalf("starting matches mutated buffer: %v", qrBuffer(r))
	}
	st = s.request("state", nil)
	qrAssertCanonicalPrompt(t, st, true, "query-replace", "foo", "canonical confirm")
	confirmView := s.request("view", nil)
	qrAssertPrompt(t, map[string]any{"view": confirmView["view"]}, true, "query-replace", "foo", "view confirm")
	if qrBuffer(map[string]any{"view": confirmView["view"]})["modified"] != false || qrPointOffset(map[string]any{"view": confirmView["view"]}) != 3 {
		t.Fatalf("view confirm state mismatch")
	}
	r = s.applyOK([]any{"key", "y"})
	afterY := "qux bar foo baz foo\n"
	if qrBuffer(r)["text"] != afterY || qrBuffer(r)["modified"] != true {
		t.Fatalf("y replace mismatch: %v", qrBuffer(r))
	}
	if qrPointOffset(r) != 11 {
		t.Fatalf("y next-match point mismatch: %d", qrPointOffset(r))
	}
	qrAssertPrompt(t, r, true, "query-replace", "foo", "after y")
	r = s.applyOK([]any{"key", "n"})
	if qrBuffer(r)["text"] != afterY || qrPointOffset(r) != 19 {
		t.Fatalf("n skip point mismatch: %d", qrPointOffset(r))
	}
	qrAssertPrompt(t, r, true, "query-replace", "foo", "after n")
	r = s.applyOK([]any{"key", "Enter"})
	if qrPointOffset(r) != 19 {
		t.Fatalf("Enter skip/end point mismatch: %d", qrPointOffset(r))
	}
	qrAssertPrompt(t, r, false, "minibuffer", "", "Enter final skip closes")
	if qrBuffer(r)["text"] != afterY || qrBuffer(r)["modified"] != true {
		t.Fatalf("skip changed text or modified")
	}
	r = s.applyOK([]any{"key", "C-x C-s"})
	if qrEcho(r) != "Saved" || qrBuffer(r)["modified"] != false {
		t.Fatalf("save echo/modified mismatch: echo=%q modified=%v", qrEcho(r), qrBuffer(r)["modified"])
	}
	if qrRead(t, work, "flow.txt") != afterY {
		t.Fatalf("saved flow.txt bytes mismatch: %q", qrRead(t, work, "flow.txt"))
	}
	st = s.request("state", nil)
	if st["ok"] != true || !strings.Contains(fmt.Sprint(st["state"]), `(text "qux bar foo baz foo\n")`) {
		t.Fatalf("state after save mismatch: %v", st)
	}
}

func TestQueryReplaceKeyVariantsAndCancels(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	qrWrite(t, work, "space.txt", "s s\n")
	qrWrite(t, work, "delete.txt", "x x x\n")
	qrWrite(t, work, "cg.txt", "z z z\n")
	s := newQRSession(t, work, "edit", "ctx-query-replace", "")

	s.openOK("space.txt")
	r := qrStart(t, s, "s", "t", "A-%")
	qrAssertPrompt(t, r, true, "query-replace", "s", "space confirm")
	if qrPointOffset(r) != 1 {
		t.Fatalf("space initial point mismatch: %d", qrPointOffset(r))
	}
	r = s.applyOK([]any{"key", "Space"})
	if qrBuffer(r)["text"] != "t s\n" || qrPointOffset(r) != 3 || qrBuffer(r)["modified"] != true {
		t.Fatalf("Space replace mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	qrAssertPrompt(t, r, true, "query-replace", "s", "after Space")
	r = s.applyOK([]any{"key", "c"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "c cancel")
	if qrBuffer(r)["text"] != "t s\n" || qrPointOffset(r) != 3 {
		t.Fatalf("c cancel changed buffer/point: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}

	s.openOK("delete.txt")
	r = qrStart(t, s, "x", "y", "A-%")
	if qrPointOffset(r) != 1 {
		t.Fatalf("delete initial point mismatch: %d", qrPointOffset(r))
	}
	r = s.applyOK([]any{"key", "Delete"})
	if qrBuffer(r)["text"] != "x x x\n" || qrPointOffset(r) != 3 {
		t.Fatalf("Delete skip mismatch: point=%d", qrPointOffset(r))
	}
	qrAssertPrompt(t, r, true, "query-replace", "x", "after Delete")
	r = s.applyOK([]any{"key", "y"})
	if qrBuffer(r)["text"] != "x y x\n" || qrPointOffset(r) != 5 {
		t.Fatalf("Delete then y mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	r = s.applyOK([]any{"key", "Escape"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "Escape cancel")
	if qrBuffer(r)["text"] != "x y x\n" || qrPointOffset(r) != 5 {
		t.Fatalf("Escape cancel changed buffer/point")
	}

	s.openOK("cg.txt")
	qrStart(t, s, "z", "k", "A-%")
	r = s.applyOK([]any{"key", "y"})
	if qrBuffer(r)["text"] != "k z z\n" || qrPointOffset(r) != 3 {
		t.Fatalf("cg pre-edit mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	r = s.applyOK([]any{"key", "C-g"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "C-g cancel confirm")
	if qrBuffer(r)["text"] != "k z z\n" || qrPointOffset(r) != 3 {
		t.Fatalf("C-g cancel lost prior edit or moved point")
	}
	r = s.applyOK([]any{"key", "M-%"})
	qrAssertPrompt(t, r, true, "query-replace-from", "", "M-% start")
	r = s.applyOK([]any{"key", "C-g"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "C-g from cancel")
	r = s.applyOK([]any{"key", "M-%"})
	s.applyOK([]any{"type", "z"})
	r = s.applyOK([]any{"key", "Enter"})
	qrAssertPrompt(t, r, true, "query-replace-to", "", "M-% to phase")
	r = s.applyOK([]any{"key", "Escape"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "Escape to cancel")
	if qrBuffer(r)["text"] != "k z z\n" {
		t.Fatalf("cancel phases edited buffer")
	}
	r = s.applyOK([]any{"command", "query-replace"})
	qrAssertPrompt(t, r, true, "query-replace-from", "", "command query-replace")
	r = s.applyOK([]any{"key", "C-g"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "command cancel")
}

func TestQueryReplaceAllDeletionContainsUTF8(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	qrWrite(t, work, "all.txt", "a b a b a\n")
	qrWrite(t, work, "delete.txt", "a-b-a\n")
	qrWrite(t, work, "contains.txt", "a a\n")
	qrWrite(t, work, "utf8.txt", "α-β-α-padding-text\n")
	s := newQRSession(t, work, "edit", "ctx-query-replace", "")

	s.openOK("all.txt")
	r := qrStart(t, s, "a", "X", "A-%")
	qrAssertPrompt(t, r, true, "query-replace", "a", "all confirm")
	r = s.applyOK([]any{"key", "!"})
	if qrBuffer(r)["text"] != "X b X b X\n" || qrPointOffset(r) != 9 || qrBuffer(r)["modified"] != true {
		t.Fatalf("! replace-all mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	qrAssertPrompt(t, r, false, "minibuffer", "", "! closes")

	s.openOK("delete.txt")
	qrStart(t, s, "a", "", "A-%")
	r = s.applyOK([]any{"key", "y"})
	if qrBuffer(r)["text"] != "-b-a\n" || qrPointOffset(r) != 4 {
		t.Fatalf("delete first mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	qrAssertPrompt(t, r, true, "query-replace", "a", "delete after y")
	r = s.applyOK([]any{"key", "a"})
	if qrBuffer(r)["text"] != "-b-\n" || qrPointOffset(r) != 3 || qrBuffer(r)["modified"] != true {
		t.Fatalf("delete remainder via a mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	qrAssertPrompt(t, r, false, "minibuffer", "", "delete a closes")
	r = s.applyOK([]any{"key", "C-x C-s"})
	if qrEcho(r) != "Saved" || qrBuffer(r)["modified"] != false {
		t.Fatalf("delete save mismatch")
	}
	if qrRead(t, work, "delete.txt") != "-b-\n" {
		t.Fatalf("saved delete.txt bytes mismatch")
	}

	s.openOK("contains.txt")
	qrStart(t, s, "a", "aa", "A-%")
	r = s.applyOK([]any{"key", "y"})
	if qrBuffer(r)["text"] != "aa a\n" || qrPointOffset(r) != 4 {
		t.Fatalf("contains first y mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	qrAssertPrompt(t, r, true, "query-replace", "a", "contains after y")
	r = s.applyOK([]any{"key", "y"})
	if qrBuffer(r)["text"] != "aa aa\n" || qrPointOffset(r) != 5 || qrBuffer(r)["modified"] != true {
		t.Fatalf("contains second y mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	qrAssertPrompt(t, r, false, "minibuffer", "", "contains closes")

	s.openOK("utf8.txt")
	r = qrStart(t, s, "α", "Ω", "A-%")
	if qrPrompt(r)["text"] != "α" || qrPointOffset(r) != 2 {
		t.Fatalf("utf8 prompt/initial match mismatch: %v point=%d", qrPrompt(r), qrPointOffset(r))
	}
	r = s.applyOK([]any{"key", "y"})
	if qrBuffer(r)["text"] != "Ω-β-α-padding-text\n" || qrPointOffset(r) != 8 {
		t.Fatalf("utf8 y mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	qrAssertPrompt(t, r, true, "query-replace", "α", "utf8 after y")
	r = s.applyOK([]any{"key", "a"})
	utf8Expected := "Ω-β-Ω-padding-text\n"
	if qrBuffer(r)["text"] != utf8Expected || qrPointOffset(r) != 8 {
		t.Fatalf("utf8 a mismatch: %v point=%d", qrBuffer(r), qrPointOffset(r))
	}
	r = s.applyOK([]any{"key", "C-x C-s"})
	if qrEcho(r) != "Saved" || qrBuffer(r)["modified"] != false {
		t.Fatalf("utf8 save mismatch")
	}
	if qrRead(t, work, "utf8.txt") != utf8Expected {
		t.Fatalf("saved utf8.txt bytes mismatch")
	}
}

func TestQueryReplaceEmptyNoMatchAndStale(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	text := "abc\n"
	qrWrite(t, work, "nomatch.txt", text)
	qrWrite(t, work, "stale.txt", "one\n")
	s := newQRSession(t, work, "edit", "ctx-query-replace", "")

	s.openOK("nomatch.txt")
	r := s.applyOK([]any{"key", "A-%"})
	qrAssertPrompt(t, r, true, "query-replace-from", "", "empty start")
	r = s.applyOK([]any{"key", "Enter"})
	qrAssertPrompt(t, r, true, "query-replace-from", "", "empty search stays active")
	if qrEcho(r) != "Empty" || qrBuffer(r)["text"] != text ||
		qrBuffer(r)["modified"] != false || qrPointOffset(r) != 0 {
		t.Fatalf("empty search rejection mismatch: echo=%q buf=%v point=%d",
			qrEcho(r), qrBuffer(r), qrPointOffset(r))
	}
	r = s.applyOK([]any{"key", "C-g"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "empty cancel")

	s.applyOK([]any{"command", "set-point", 2})
	s.applyOK([]any{"key", "A-%"})
	s.applyOK([]any{"type", "zzz"})
	r = s.applyOK([]any{"key", "Enter"})
	qrAssertPrompt(t, r, true, "query-replace-to", "", "nomatch to phase")
	s.applyOK([]any{"type", "Q"})
	r = s.applyOK([]any{"key", "Enter"})
	qrAssertPrompt(t, r, false, "minibuffer", "", "no match closes")
	if qrBuffer(r)["text"] != text || qrBuffer(r)["modified"] != false ||
		qrPointOffset(r) != 2 || qrEcho(r) != "Search failed" {
		t.Fatalf("no match state/echo mismatch: echo=%q buf=%v point=%d",
			qrEcho(r), qrBuffer(r), qrPointOffset(r))
	}

	open := s.openOK("stale.txt")
	current := qrInt(open["seq"])
	if open["ok"] != true || current < 1 {
		t.Fatalf("open for stale setup failed: %v", open)
	}
	conflict := s.apply([]any{"key", "A-%"}, func() *int { v := current - 1; return &v }())
	if conflict["ok"] != false || conflict["code"] != "conflict" {
		t.Fatalf("stale base_seq should conflict: %v", conflict)
	}
	st := s.request("state", nil)
	sv := qrView(st)
	prompt, _ := sv["prompt"].(map[string]any)
	buf, _ := sv["buffer"].(map[string]any)
	if prompt["active"] != false || prompt["kind"] != "minibuffer" ||
		buf["text"] != "one\n" || buf["modified"] != false || qrPointOffset(st) != 0 {
		t.Fatalf("stale base_seq mutated prompt/state: %v", st)
	}
	if qrRead(t, work, "stale.txt") != "one\n" {
		t.Fatalf("stale base_seq changed file")
	}
	good := s.apply([]any{"key", "A-%"}, &current)
	if good["ok"] != true {
		t.Fatalf("matching base_seq should apply: %v", good)
	}
	qrAssertPrompt(t, good, true, "query-replace-from", "", "matching base_seq start")
	s.applyOK([]any{"key", "C-g"})
}

func TestQueryReplaceReadOnlyAndNoSecrets(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	qrWrite(t, work, "ro.txt", "keep\n")
	ro := newQRSession(t, work, "read-only", "ctx-qr-ro", "")
	for _, tc := range []struct {
		label string
		op    string
		event []any
	}{
		{"open", "open", nil},
		{"apply A-%", "apply", []any{"key", "A-%"}},
		{"command", "apply", []any{"command", "query-replace"}},
		{"save", "save", nil},
	} {
		req := map[string]any{"op": tc.op}
		if tc.op == "open" {
			req["path"] = "ro.txt"
		}
		if tc.event != nil {
			req["event"] = tc.event
		}
		r := ro.call(req)
		if r["ok"] != false || r["code"] != "capability_denied" {
			t.Fatalf("read-only %s should be denied: %v", tc.label, r)
		}
	}
	st := ro.request("state", nil)
	sv := qrView(st)
	prompt, _ := sv["prompt"].(map[string]any)
	if st["ok"] != true || prompt["active"] != false || prompt["kind"] != "minibuffer" || sv["buffer"] != nil {
		t.Fatalf("read-only state exposed a prompt or buffer: %v", st)
	}
	if qrRead(t, work, "ro.txt") != "keep\n" {
		t.Fatalf("read-only denial changed file bytes")
	}

	secretWork := t.TempDir()
	qrWrite(t, secretWork, "secret.txt", "visible\n")
	const token = "qr-fake-secret-token-9f3a7c"
	sec := newQRSession(t, secretWork, "edit", "ctx-qr-token", token)
	if strings.Contains(sec.io.allText(), token) {
		t.Fatalf("hello/response leaked token")
	}
	sec.openOK("secret.txt")
	st = sec.request("state", nil)
	vw := sec.request("view", nil)
	ap := sec.applyOK([]any{"key", "A-%"})
	blob, _ := json.Marshal(map[string]any{"st": st, "vw": vw, "r": ap})
	if strings.Contains(string(blob), token) || strings.Contains(sec.io.allText(), token) {
		t.Fatalf("state/view/response leaked capability token")
	}
	if err := filepath.WalkDir(secretWork, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), token) {
			t.Fatalf("workspace file leaked capability token: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sec.applyOK([]any{"key", "C-g"})
}
