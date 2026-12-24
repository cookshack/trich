package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// gateIO is a deterministic test transport: responses always succeed, while
// event writes block until release is closed and signal eventStarted on entry.
type gateIO struct {
	mu           sync.Mutex
	responses    [][]byte
	events       [][]byte
	eventStarted chan struct{}
	release      chan struct{}
}

func newGateIO() *gateIO {
	return &gateIO{
		eventStarted: make(chan struct{}, 64),
		release:      make(chan struct{}),
	}
}

func (g *gateIO) writeResponse(line []byte) error {
	g.mu.Lock()
	g.responses = append(g.responses, append([]byte(nil), line...))
	g.mu.Unlock()
	return nil
}

func (g *gateIO) writeEvent(line []byte) error {
	g.eventStarted <- struct{}{}
	<-g.release
	g.mu.Lock()
	g.events = append(g.events, append([]byte(nil), line...))
	g.mu.Unlock()
	return nil
}

func (g *gateIO) responseCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.responses)
}

func (g *gateIO) eventsCopy() [][]byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([][]byte, len(g.events))
	copy(out, g.events)
	return out
}

func lineSeq(t *testing.T, line []byte) int {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(line, &obj); err != nil {
		t.Fatalf("invalid event JSON: %v", err)
	}
	seq, ok := obj["seq"].(float64)
	if !ok {
		t.Fatalf("event has no numeric seq: %s", string(line))
	}
	return int(seq)
}

func waitSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestSlowSubscriberNonBlocking(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	ioc := newGateIO()
	svc := newContextService(sliceNew(work), ioc, "ctx-test", "edit", 2)
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1}`)
	svc.handleLine(`{"v":1,"id":"o","op":"open","path":"a.txt","base_seq":0}`)
	svc.handleLine(`{"v":1,"id":"s","op":"subscribe","since_seq":0}`)

	// The initial snapshot event is taken by the pump and blocks in writeEvent.
	waitSignal(t, ioc.eventStarted, "initial snapshot event write")
	baseResponses := ioc.responseCount()
	if baseResponses != 3 {
		t.Fatalf("responses after hello/open/subscribe = %d, want 3", baseResponses)
	}

	// Keep mutating while the subscriber transport is blocked. The serialized
	// service loop must continue to answer every request synchronously.
	for i := 1; i <= 5; i++ {
		line := `{"v":1,"id":"m` + string(rune('0'+i)) + `","op":"apply","event":["type","x"]}`
		svc.handleLine(line)
	}
	if got := ioc.responseCount(); got != baseResponses+5 {
		t.Fatalf("responses while subscriber blocked = %d, want %d", got, baseResponses+5)
	}
	if got := len(ioc.eventsCopy()); got != 0 {
		t.Fatalf("events written while write blocked = %d, want 0", got)
	}
	if svc.seq != 6 {
		t.Fatalf("seq after mutations = %d, want 6", svc.seq)
	}

	sub := svc.subscribers[0]
	sub.mu.Lock()
	pendingCount := len(sub.pending)
	dropped := sub.dropped
	if pendingCount > 2 {
		sub.mu.Unlock()
		t.Fatalf("pending queue = %d, exceeds bound 2", pendingCount)
	}
	if pendingCount != 2 {
		sub.mu.Unlock()
		t.Fatalf("pending queue = %d, want 2", pendingCount)
	}
	if dropped != 3 {
		sub.mu.Unlock()
		t.Fatalf("dropped = %d, want 3", dropped)
	}
	lastPending := sub.pending[len(sub.pending)-1]
	sub.mu.Unlock()
	if seq := lineSeq(t, lastPending); seq != 6 {
		t.Fatalf("latest queued snapshot seq = %d, want 6", seq)
	}

	// Release the slow transport: the pump drains the bounded mailbox (latest
	// two snapshots) and exits after the service stops subscribers.
	close(ioc.release)
	svc.stopSubscribers()
	svc.waitSubscribers()
	events := ioc.eventsCopy()
	if len(events) != 3 {
		t.Fatalf("delivered events = %d, want 3 (initial + 2 queued)", len(events))
	}
	wantSeqs := []int{1, 5, 6}
	for i, want := range wantSeqs {
		if got := lineSeq(t, events[i]); got != want {
			t.Fatalf("delivered event %d seq = %d, want %d", i, got, want)
		}
	}
}

func TestViewRowsMatchFrame(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\nbeta\n"), 0666); err != nil {
		t.Fatal(err)
	}
	core := sliceNew(work)
	var res SliceResult
	openNode := sxList()
	sxAddAtom(openNode, "open")
	sxAddString(openNode, "a.txt")
	ev, errMsg := eventFromNode(openNode)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if !sliceApply(core, ev, &res) {
		t.Fatal(res.Error)
	}
	typeNode := sxList()
	sxAddAtom(typeNode, "type")
	sxAddString(typeNode, "x")
	ev, errMsg = eventFromNode(typeNode)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if !sliceApply(core, ev, &res) {
		t.Fatal(res.Error)
	}
	view := buildView(core, 7)
	frame := buildFrame(core)
	var rows []*SxNode
	for _, item := range frame.Items {
		if item.Kind == SXList && len(item.Items) > 0 && item.Items[0].Kind == SXAtom && item.Items[0].Value == "row" {
			rows = append(rows, item)
		}
	}
	if len(rows) != len(view.Rows) {
		t.Fatalf("frame rows = %d, view rows = %d", len(rows), len(view.Rows))
	}
	for i, row := range rows {
		if len(row.Items) != 4 {
			t.Fatalf("row %d malformed", i)
		}
		text := row.Items[2].Value
		attrs := row.Items[3].Value
		if view.Rows[i].Text != text || view.Rows[i].Attrs != attrs {
			t.Fatalf("row %d view differs from frame", i)
		}
	}
	if view.Seq != 7 || view.Buffer == nil || view.Buffer.Point != 1 || view.Point.Offset != 1 {
		t.Fatalf("unexpected view snapshot: %+v", view)
	}
	if view.Point.Line != 0 || view.Point.Col != 1 {
		t.Fatalf("point line/col = %d/%d, want 0/1", view.Point.Line, view.Point.Col)
	}
	if view.Modified != true || view.Prompt.Active || len(view.VisibleLines) != 23 {
		t.Fatalf("unexpected view fields: modified=%v prompt=%+v visible=%d",
			view.Modified, view.Prompt, len(view.VisibleLines))
	}
}

func TestAuditSanitize(t *testing.T) {
	got := SanitizeAudit("agent:ses_1\n\x7f{\"x\":1}" + strings.Repeat("a", 200))
	if strings.ContainsAny(got, "\n\r\t\x7f") {
		t.Fatalf("sanitized audit still has control characters: %q", got)
	}
	if len(got) > 128 {
		t.Fatalf("sanitized audit length = %d, want <= 128", len(got))
	}
	if !strings.HasPrefix(got, "agent:ses_1 ") {
		t.Fatalf("sanitized audit prefix changed unexpectedly: %q", got)
	}
}
