package logic

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func hotpathTextEvents(sessionID string, lines int) []OpenCodeEvent {
	events := []OpenCodeEvent{
		{Type: "session.created", Data: map[string]any{
			"sessionID": sessionID, "title": "Long transcript", "agent": "build",
		}},
		{Type: "session.text.started", Data: map[string]any{
			"sessionID": sessionID, "assistantMessageID": "msg_long", "ordinal": 0,
		}},
	}
	for i := 0; i < lines; i++ {
		delta := "line " + strconv.Itoa(i) + " payload\n"
		events = append(events, OpenCodeEvent{Type: "session.text.delta", Data: map[string]any{
			"sessionID": sessionID, "assistantMessageID": "msg_long", "ordinal": 0,
			"delta": delta,
		}})
	}
	return events
}

func hotpathRichEvents() []OpenCodeEvent {
	events := []OpenCodeEvent{
		{Type: "session.created", Data: map[string]any{
			"sessionID": "ses_main", "title": "Main", "agent": "build",
		}},
		{Type: "session.text.started", Data: map[string]any{
			"sessionID": "ses_main", "assistantMessageID": "m1", "ordinal": 0,
		}},
	}
	// Start as one line then cross the single->multi line ID transition.
	for _, d := range []string{"hello", " world", "\nsecond", "\nthird", " tail\n"} {
		events = append(events, OpenCodeEvent{Type: "session.text.delta", Data: map[string]any{
			"sessionID": "ses_main", "assistantMessageID": "m1", "ordinal": 0, "delta": d,
		}})
	}
	events = append(events,
		OpenCodeEvent{Type: "session.text.ended", Data: map[string]any{
			"sessionID": "ses_main", "assistantMessageID": "m1", "ordinal": 0,
			"text": "hello world\nsecond\nthird tail\n",
		}},
		OpenCodeEvent{Type: "session.reasoning.started", Data: map[string]any{
			"sessionID": "ses_main", "assistantMessageID": "m2", "ordinal": 0,
		}},
		OpenCodeEvent{Type: "session.reasoning.delta", Data: map[string]any{
			"sessionID": "ses_main", "assistantMessageID": "m2", "ordinal": 0,
			"delta": "think\nmore",
		}},
		OpenCodeEvent{Type: "session.tool.called", Data: map[string]any{
			"sessionID": "ses_main", "id": "call_diff", "name": "edit",
			"input": map[string]any{"filePath": "alpha.go", "line": 3},
			"metadata": map[string]any{
				"diff": "@@ -1,2 +1,2 @@\n-old\n+new\n context",
			},
		}},
		OpenCodeEvent{Type: "session.tool.success", Data: map[string]any{
			"sessionID": "ses_main", "id": "call_diff", "name": "edit",
			"content": []any{map[string]any{"type": "text", "text": "out line 1\nout line 2"}},
		}},
		OpenCodeEvent{Type: "session.tool.called", Data: map[string]any{
			"sessionID": "ses_main", "id": "call_err", "name": "bash",
			"input": map[string]any{"command": "false"},
		}},
		OpenCodeEvent{Type: "session.tool.failed", Data: map[string]any{
			"sessionID": "ses_main", "id": "call_err", "name": "bash",
			"error":   map[string]any{"message": "failed hard"},
			"content": []any{map[string]any{"type": "text", "text": "err line"}},
		}},
		OpenCodeEvent{Type: "permission.asked", Data: map[string]any{
			"sessionID": "ses_main", "id": "perm_1", "action": "edit",
			"resources": []any{"alpha.go"},
		}},
		OpenCodeEvent{Type: "question.v2.asked", Data: map[string]any{
			"sessionID": "ses_main", "id": "q_1",
			"questions": []any{map[string]any{
				"header": "Choice", "question": "Pick", "options": []any{
					map[string]any{"value": "a", "label": "A"},
				},
			}},
		}},
		OpenCodeEvent{Type: "session.inbox.enqueued", Created: 1700000000000,
			Data: map[string]any{
				"sessionID": "ses_main", "inboxID": "inbox_1",
				"item": map[string]any{"type": "user", "payload": map[string]any{"text": "queued\ntext"}},
			}},
		OpenCodeEvent{Type: "session.inbox.delivered", Data: map[string]any{
			"sessionID": "ses_main", "inboxID": "inbox_1",
		}},
		OpenCodeEvent{Type: "session.execution.succeeded", Data: map[string]any{
			"sessionID": "ses_main",
		}},
	)
	return events
}

func TestExternalRenderCacheIncrementalMatchesFresh(t *testing.T) {
	work := t.TempDir()
	svcA, _ := newRevealTestService(t, work)
	svcB, _ := newRevealTestService(t, work)
	events := hotpathRichEvents()

	// A: apply the whole sequence without observing any snapshot/cache.
	for _, ev := range events {
		svcA.applyOpenCodeEventQuiet(ev)
	}
	recA := svcA.vm.findExternal(legacyPrimaryAdapterID, "ses_main")
	if recA == nil || recA.External == nil {
		t.Fatal("missing main external view A")
	}
	if recA.External.renderCache != nil {
		t.Fatal("unexpected cache before first render A")
	}

	// B: observe/render between events so blocks are materialized and later
	// deltas exercise the incremental append path (including 1->2 line IDs).
	for i, ev := range events {
		svcB.applyOpenCodeEventQuiet(ev)
		rec := svcB.vm.findExternal(legacyPrimaryAdapterID, "ses_main")
		if rec == nil || rec.External == nil {
			continue
		}
		if i%3 == 0 {
			rec.External.ensureRender(false)
		}
		if i%5 == 0 {
			_ = svcB.buildServiceViewMode(true)
		}
		if i%7 == 0 {
			_ = svcB.buildServiceViewMode(false)
		}
	}
	recB := svcB.vm.findExternal(legacyPrimaryAdapterID, "ses_main")
	if recB == nil || recB.External == nil {
		t.Fatal("missing main external view B")
	}
	rowsA, linesA := buildExternalRows(recA.External)
	rowsB, linesB := buildExternalRows(recB.External)
	if string(jsonValueBytes(rowsA)) != string(jsonValueBytes(rowsB)) {
		t.Fatalf("incremental cache rows differ:\nA=%s\nB=%s",
			string(jsonValueBytes(rowsA))[:minInt(600, len(jsonValueBytes(rowsA)))],
			string(jsonValueBytes(rowsB))[:minInt(600, len(jsonValueBytes(rowsB)))])
	}
	if strings.Join(linesA, "\x00") != strings.Join(linesB, "\x00") {
		t.Fatalf("incremental cache lines differ: A=%q B=%q", linesA, linesB)
	}
	// Selection lookup from light descriptors must match full row IDs.
	for _, idx := range []int{0, 1, len(rowsB) / 2, len(rowsB) - 1} {
		if idx < 0 || idx >= len(rowsB) {
			continue
		}
		id := recB.External.rowIDAt(idx)
		if id != rowsB[idx].ID {
			t.Fatalf("rowIDAt(%d)=%q want %q", idx, id, rowsB[idx].ID)
		}
		if got, ok := recB.External.findRowIndexByID(id); ok == false || got != idx {
			t.Fatalf("findRowIndexByID(%q)=%d,%v want %d", id, got, ok, idx)
		}
	}
	viewA := svcA.buildServiceViewMode(false)
	viewB := svcB.buildServiceViewMode(false)
	if string(jsonValueBytes(viewA)) != string(jsonValueBytes(viewB)) {
		t.Fatal("legacy view differs between one-shot and incrementally cached renders")
	}
	winA := svcA.buildServiceViewMode(true)
	winB := svcB.buildServiceViewMode(true)
	if normalizedViewJSON(t, winA) != normalizedViewJSON(t, winB) {
		t.Fatal("windowed view differs between one-shot and incrementally cached renders")
	}
}

func TestExternalMultilineDisplayCountMatchesLines(t *testing.T) {
	ext := &externalViewState{wrapCols: 24}
	cases := []struct {
		name   string
		typ    string
		prefix string
		indent bool
		text   string
	}{
		{name: "plain-wrap", typ: "user", text: "one two three four five six seven eight nine ten eleven twelve"},
		{name: "wide-and-combining", typ: "text", text: "é e\u0301 漢字漢字 plain\twords"},
		{name: "long-token", typ: "text", text: "prefix " + strings.Repeat("x", 70) + " tail"},
		{name: "reasoning-no-prefix", typ: "reasoning", indent: true, text: "alpha beta gamma " + strings.Repeat("delta ", 12)},
		{name: "prefixed-wrap", typ: "reasoning", prefix: "Label: ", indent: true, text: "alpha beta gamma " + strings.Repeat("delta ", 12)},
		{name: "markdown", typ: "text", text: "# Heading\n\nParagraph **bold** and `code` with " +
			strings.Repeat("many words ", 12) + "\n\n- item one\n- item two\n\n```go\nfunc f() int { return 1 }\n```\n"},
	}
	for _, tc := range cases {
		p := &externalPart{ID: "p-" + tc.name, Type: tc.typ, Text: tc.text}
		for _, cols := range []int{0, 12, 24, 60} {
			ext.wrapCols = cols
			lines := externalMultilineDisplayLines(ext, p, tc.prefix, tc.indent, tc.text)
			count := externalMultilineDisplayCount(ext, p, tc.prefix, tc.indent, tc.text)
			if count != len(lines) {
				t.Fatalf("%s wrapCols=%d count=%d want %d", tc.name, cols, count, len(lines))
			}
		}
	}
	for _, line := range []string{
		"", "short", "one two three four five six seven", strings.Repeat("x", 40),
		"wide 漢字 and combining e\u0301 tail", "  indented\twords  with   spaces",
	} {
		for _, width := range []int{1, 4, 10, 24} {
			got := wrapExternalMessageLineCount(line, width)
			want := len(wrapExternalMessageLine(line, width))
			if got != want {
				t.Fatalf("wrap count width=%d line=%q got %d want %d", width, line, got, want)
			}
		}
	}
}

func TestLightRowSelectionLookupMatchesMaterializedIDs(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRevealTestService(t, work)
	events := []OpenCodeEvent{
		{Type: "session.created", Data: map[string]any{
			"sessionID": "ses_light", "title": "Light", "agent": "build",
		}},
		{Type: "session.text.ended", Data: map[string]any{
			"sessionID": "ses_light", "assistantMessageID": "m1", "ordinal": 0,
			"text": "plain " + strings.Repeat("word ", 30) + "\nsecond line\n",
		}},
		{Type: "session.text.ended", Data: map[string]any{
			"sessionID": "ses_light", "assistantMessageID": "m2", "ordinal": 0,
			"text": "# Head\n\n**bold** and `code` text\n\n- one\n- two\n",
		}},
	}
	for _, ev := range events {
		svc.applyOpenCodeEventQuiet(ev)
	}
	rec := svc.vm.findExternal(legacyPrimaryAdapterID, "ses_light")
	if rec == nil || rec.External == nil {
		t.Fatal("missing light external view")
	}
	ext := rec.External
	ext.setWrapCols(24)
	ext.ensureRender(false)
	for i := range ext.renderCache.blocks {
		if ext.renderCache.blocks[i].materialized {
			t.Fatalf("block %d unexpectedly materialized", i)
		}
	}
	selected := "part:m2:text:0:1"
	ext.rowSelectedID = selected
	idx, id, ok := ext.selectionIndexLight()
	if !ok || id != selected {
		t.Fatalf("light selection lookup failed: idx=%d id=%q ok=%v", idx, id, ok)
	}
	if got := ext.rowIDAt(idx); got != selected {
		t.Fatalf("light rowIDAt(%d)=%q want %q", idx, got, selected)
	}
	if _, found := ext.findRowIndexByID("part:missing:text:0:0"); found {
		t.Fatal("missing row ID unexpectedly found")
	}
	// Materializing must keep every row ID/index identical to the light path.
	rows, _ := ext.allRowsLines()
	if idx < 0 || idx >= len(rows) || rows[idx].ID != selected {
		t.Fatalf("materialized row %d=%q want %q", idx, rows[idx].ID, selected)
	}
	for i := range rows {
		if got := ext.rowIDAt(i); got != rows[i].ID {
			t.Fatalf("rowIDAt(%d)=%q want %q", i, got, rows[i].ID)
		}
		if found, ok := ext.findRowIndexByID(rows[i].ID); !ok || found != i {
			t.Fatalf("findRowIndexByID(%q)=%d,%v want %d,true", rows[i].ID, found, ok, i)
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func stripJSONRevisions(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if k == "content_revision" {
				continue
			}
			out[k] = stripJSONRevisions(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = stripJSONRevisions(x[i])
		}
		return out
	}
	return v
}

func normalizedViewJSON(t *testing.T, v View) string {
	t.Helper()
	var m any
	if err := json.Unmarshal(jsonValueBytes(v), &m); err != nil {
		t.Fatalf("view JSON decode: %v", err)
	}
	return string(jsonValueBytes(stripJSONRevisions(m)))
}

func hotpathRevOf(t *testing.T, svc *contextService, kind, id string) int {
	t.Helper()
	svc.syncContentRevisions()
	for _, rec := range svc.vm.views {
		if rec == nil {
			continue
		}
		if rec.ID == id && rec.Kind == kind {
			return viewContentRev(rec)
		}
	}
	t.Fatalf("missing view %s %s", kind, id)
	return 0
}

func TestNonEditableContentRevisionsTrackActualChanges(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\nbeta\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "b.txt"), []byte("bee\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	// Create a Code external view and a Dir listing view.
	for _, ev := range []OpenCodeEvent{
		{Type: "session.created", Data: map[string]any{"sessionID": "ses_rev", "title": "Rev", "agent": "build"}},
		{Type: "session.text.started", Data: map[string]any{"sessionID": "ses_rev", "assistantMessageID": "m1", "ordinal": 0}},
		{Type: "session.text.delta", Data: map[string]any{"sessionID": "ses_rev", "assistantMessageID": "m1", "ordinal": 0, "delta": "one\ntwo\n"}},
	} {
		svc.applyOpenCodeEventQuiet(ev)
	}
	extRec := svc.vm.findExternal(legacyPrimaryAdapterID, "ses_rev")
	if extRec == nil {
		t.Fatal("missing external revision view")
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-dir","op":"open-dir","path":"."}`); r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirRec := svc.vm.byDirPath["."]
	if dirRec == nil {
		t.Fatal("missing dir view")
	}
	// Return focus to the editable document so apply targets it.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"focus-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("focus a failed: %v", r)
	}
	outRec := svc.vm.newView(viewKindOutput, "shell", "Shell: test")
	outRec.Output = &shellViewState{Kind: "shell", OutputLimit: 1024, TimeoutMs: 1000}
	outRec.Output.appendLine("out-1")

	var edRec *serviceViewRec
	for _, rec := range svc.vm.views {
		if rec != nil && rec.Kind == viewKindEditable && rec.BufferID == curBuf(svc.core).ID {
			edRec = rec
			break
		}
	}
	if edRec == nil {
		t.Fatal("missing editable view")
	}
	svc.syncContentRevisions()
	edRev := viewContentRev(edRec)
	extRev := viewContentRev(extRec)
	dirRev := viewContentRev(dirRec)
	outRev := viewContentRev(outRec)

	// Editing the editable buffer bumps only the editable view revision.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","Z"]}`); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	svc.syncContentRevisions()
	if viewContentRev(edRec) != edRev+1 {
		t.Fatalf("editable revision did not advance once: %d -> %d", edRev, viewContentRev(edRec))
	}
	if viewContentRev(extRec) != extRev || viewContentRev(dirRec) != dirRev || viewContentRev(outRec) != outRev {
		t.Fatalf("editable edit changed non-editable revisions: ext %d->%d dir %d->%d out %d->%d",
			extRev, viewContentRev(extRec), dirRev, viewContentRev(dirRec), outRev, viewContentRev(outRec))
	}

	// Dir cursor navigation is not content: listing revision stays stable.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"dir-move","op":"dir","view":"`+dirRec.ID+`","action":"move","delta":1}`); r["ok"] != true {
		t.Fatalf("dir move failed: %v", r)
	}
	svc.syncContentRevisions()
	if viewContentRev(edRec) != edRev+1 || viewContentRev(extRec) != extRev ||
		viewContentRev(dirRec) != dirRev || viewContentRev(outRec) != outRev {
		t.Fatalf("dir cursor move advanced revisions: ed=%d ext=%d dir=%d out=%d",
			viewContentRev(edRec), viewContentRev(extRec), viewContentRev(dirRec), viewContentRev(outRec))
	}

	// Dir filter/mark content changes bump the listing revision (and only it).
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"dir-sort","op":"dir","view":"`+dirRec.ID+`","action":"sort","value":"name-asc"}`); r["ok"] != true {
		t.Fatalf("dir sort failed: %v", r)
	}
	svc.syncContentRevisions()
	dirRev2 := viewContentRev(dirRec)
	if dirRev2 != dirRev+1 {
		t.Fatalf("dir sort revision want %d got %d", dirRev+1, dirRev2)
	}
	if viewContentRev(edRec) != edRev+1 || viewContentRev(extRec) != extRev || viewContentRev(outRec) != outRev {
		t.Fatal("dir sort changed unrelated revisions")
	}

	// External stream delta/status changes bump only the external view.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.text.delta", Data: map[string]any{
		"sessionID": "ses_rev", "assistantMessageID": "m1", "ordinal": 0, "delta": "three\n",
	}})
	svc.syncContentRevisions()
	extRev2 := viewContentRev(extRec)
	if extRev2 != extRev+1 {
		t.Fatalf("external delta revision want %d got %d", extRev+1, extRev2)
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.started", Data: map[string]any{
		"sessionID": "ses_rev",
	}})
	svc.syncContentRevisions()
	extRev3 := viewContentRev(extRec)
	if extRev3 != extRev2+1 {
		t.Fatalf("external started status revision want %d got %d", extRev2+1, extRev3)
	}
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.execution.succeeded", Data: map[string]any{
		"sessionID": "ses_rev",
	}})
	svc.syncContentRevisions()
	extRev4 := viewContentRev(extRec)
	if extRev4 != extRev3+1 {
		t.Fatalf("external idle status revision want %d got %d", extRev3+1, extRev4)
	}
	if viewContentRev(edRec) != edRev+1 || viewContentRev(dirRec) != dirRev2 || viewContentRev(outRec) != outRev {
		t.Fatal("external update changed unrelated revisions")
	}

	// Output append bumps only the output view.
	outRec.Output.appendLine("out-2")
	svc.syncContentRevisions()
	if viewContentRev(outRec) != outRev+1 {
		t.Fatalf("output revision want %d got %d", outRev+1, viewContentRev(outRec))
	}
	if viewContentRev(edRec) != edRev+1 || viewContentRev(dirRec) != dirRev2 || viewContentRev(extRec) != extRev4 {
		t.Fatal("output update changed unrelated revisions")
	}

	// Row selection is selection-relevant external state: code-row move bumps
	// the external revision once and leaves content/editable revisions alone.
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"row-move","op":"code-row","session":"ses_rev","action":"move","delta":1}`); r["ok"] != true {
		t.Fatalf("code-row move failed: %v", r)
	}
	svc.syncContentRevisions()
	if viewContentRev(extRec) != extRev4+1 {
		t.Fatalf("code-row selection revision want %d got %d", extRev4+1, viewContentRev(extRec))
	}
	if viewContentRev(edRec) != edRev+1 || viewContentRev(dirRec) != dirRev2 || viewContentRev(outRec) != outRev+1 {
		t.Fatal("code-row selection changed unrelated revisions")
	}
}

func TestExternalEventBatchCoalescesPublishesWithoutLoss(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sub","op":"subscribe","since_seq":0}`); r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}
	baseEvents := ioc.eventCount()
	svc.extEvents = newExternalEventQueue()
	const deltas = 600
	events := []OpenCodeEvent{
		{Type: "session.created", Data: map[string]any{
			"sessionID": "ses_burst", "title": "Burst", "agent": "build",
		}},
		{Type: "session.text.started", Data: map[string]any{
			"sessionID": "ses_burst", "assistantMessageID": "msg_b", "ordinal": 0,
		}},
	}
	var wantText strings.Builder
	for i := 0; i < deltas; i++ {
		chunk := "d" + strconv.Itoa(i) + "\n"
		wantText.WriteString(chunk)
		events = append(events, OpenCodeEvent{Type: "session.text.delta", Data: map[string]any{
			"sessionID": "ses_burst", "assistantMessageID": "msg_b", "ordinal": 0,
			"delta": chunk,
		}})
	}
	for _, ev := range events {
		svc.extEvents.push(ev)
	}
	batches := 0
	for svc.extEvents.hasPending() {
		svc.handleExternalEventBatch()
		batches++
		if batches > 100 {
			t.Fatal("batch drain did not converge")
		}
	}
	if batches < 2 {
		t.Fatalf("expected batched drain across bounded batches, got %d", batches)
	}
	rec := svc.vm.findExternal(legacyPrimaryAdapterID, "ses_burst")
	if rec == nil || rec.External == nil {
		t.Fatal("missing burst external view")
	}
	part := rec.External.findPart("msg_b:text:0")
	if part == nil || part.Text != wantText.String() {
		t.Fatalf("coalesced final text mismatch: got %d bytes want %d",
			len(func() string {
				if part == nil {
					return ""
				}
				return part.Text
			}()), wantText.Len())
	}
	if svc.seq != len(events) {
		t.Fatalf("deterministic per-event seq: got %d want %d", svc.seq, len(events))
	}
	deadline := time.Now().Add(time.Second)
	var published [][]byte
	for time.Now().Before(deadline) {
		ioc.mu.Lock()
		published = append([][]byte(nil), ioc.events...)
		ioc.mu.Unlock()
		published = published[baseEvents:]
		if len(published) > 0 {
			var last map[string]any
			if json.Unmarshal(published[len(published)-1], &last) == nil &&
				int(last["seq"].(float64)) == svc.seq {
				break
			}
		}
		time.Sleep(time.Millisecond)
	}
	if len(published) == 0 || len(published) >= len(events)/2 {
		t.Fatalf("publishes not coalesced: %d events for %d input events", len(published), len(events))
	}
	var last map[string]any
	if err := json.Unmarshal(published[len(published)-1], &last); err != nil {
		t.Fatalf("invalid event JSON: %v", err)
	}
	if int(last["seq"].(float64)) != svc.seq {
		t.Fatalf("final published seq %v want %d", last["seq"], svc.seq)
	}
	view, _ := last["view"].(map[string]any)
	foundExact := false
	for _, rv := range view["views"].([]any) {
		v := rv.(map[string]any)
		if v["kind"] != viewKindExternal {
			continue
		}
		ext := v["external"].(map[string]any)
		if ext["session_id"] != "ses_burst" {
			continue
		}
		for _, pv := range ext["parts"].([]any) {
			p := pv.(map[string]any)
			if p["id"] == "msg_b:text:0" && p["text"] == wantText.String() {
				foundExact = true
			}
		}
	}
	if foundExact == false {
		t.Fatal("final published snapshot missing exact coalesced text")
	}
}

func TestSnapshotViewsBuiltPerNegotiatedSubscriberSchema(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\nbeta\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	snap := svc.makeSnapshot(nil)
	win := svc.snapshotViewFor(&snap, true)
	if win.ViewSchema != 2 {
		t.Fatalf("windowed view schema %d", win.ViewSchema)
	}
	if snap.enc.hasLegacy {
		t.Fatal("building windowed view also built legacy view")
	}
	j := svc.snapshotViewJSON(&snap, true)
	if len(j) == 0 || snap.enc.hasLegacy {
		t.Fatal("windowed JSON built legacy payload")
	}
	leg := svc.snapshotViewFor(&snap, false)
	if leg.ViewSchema != 1 || !snap.enc.hasLegacy || !snap.enc.hasWindowed {
		t.Fatalf("legacy view build mismatch: schema=%d legacy=%v windowed=%v",
			leg.ViewSchema, snap.enc.hasLegacy, snap.enc.hasWindowed)
	}
	if string(jsonValueBytes(snap.enc.viewJSONLegacy)) == string(jsonValueBytes(snap.enc.viewJSONWindowed)) {
		t.Fatal("legacy/windowed payloads unexpectedly identical")
	}

	// Publishing to only a windowed view-only subscriber must never build the
	// legacy full view; a legacy subscriber still gets state/frame/view.
	iocW := &revealCaptureIO{}
	subW := newSubscriber("sub-w", iocW, 8)
	subW.windowed = true
	subW.viewOnlyEvents = true
	svc.subscribers = []*subscriber{subW}
	snap2 := svc.makeSnapshot(&auditMeta{Source: "opencode", Actor: "adapter:fake-opencode"})
	svc.publish(snap2)
	if snap2.enc.hasLegacy {
		t.Fatal("publishing only to windowed subscriber built legacy view")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && iocW.eventCount() == 0 {
		time.Sleep(time.Millisecond)
	}
	if iocW.eventCount() != 1 {
		t.Fatalf("windowed subscriber events=%d want 1", iocW.eventCount())
	}
	var evW map[string]any
	iocW.mu.Lock()
	err := json.Unmarshal(iocW.events[0], &evW)
	iocW.mu.Unlock()
	if err != nil {
		t.Fatalf("windowed event JSON: %v", err)
	}
	if _, has := evW["state"]; has {
		t.Fatal("windowed view-only event carries state")
	}
	if _, has := evW["frame"]; has {
		t.Fatal("windowed view-only event carries frame")
	}
	if evW["view"].(map[string]any)["view_schema"].(float64) != 2 {
		t.Fatalf("windowed event view schema mismatch")
	}
	subW.stop()
	<-subW.pumpDone

	iocL := &revealCaptureIO{}
	subL := newSubscriber("sub-l", iocL, 8)
	svc.subscribers = []*subscriber{subL}
	snap3 := svc.makeSnapshot(&auditMeta{Source: "opencode", Actor: "adapter:fake-opencode"})
	svc.publish(snap3)
	if !snap3.enc.hasLegacy {
		t.Fatal("legacy subscriber did not get legacy view")
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && iocL.eventCount() == 0 {
		time.Sleep(time.Millisecond)
	}
	var evL map[string]any
	iocL.mu.Lock()
	err = json.Unmarshal(iocL.events[0], &evL)
	iocL.mu.Unlock()
	if err != nil {
		t.Fatalf("legacy event JSON: %v", err)
	}
	if _, has := evL["state"]; !has {
		t.Fatal("legacy event missing state")
	}
	if _, has := evL["frame"]; !has {
		t.Fatal("legacy event missing frame")
	}
	if evL["view"].(map[string]any)["view_schema"].(float64) != 1 {
		t.Fatal("legacy event view schema mismatch")
	}
	subL.stop()
	<-subL.pumpDone
}

func TestInactiveWindowedExternalUsesLightDescriptorsAndCacheBounds(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	const lines = 4000
	for _, ev := range hotpathTextEvents("ses_long", lines) {
		svc.applyOpenCodeEventQuiet(ev)
	}
	rec := svc.vm.findExternal(legacyPrimaryAdapterID, "ses_long")
	if rec == nil || rec.External == nil {
		t.Fatal("missing long external view")
	}
	// The editable view keeps focus/active pane; the external view is an
	// inactive tab. Windowed snapshot must use light counts only.
	view := svc.buildServiceViewMode(true)
	if rec.External.renderCache == nil {
		t.Fatal("light render cache missing")
	}
	for i := range rec.External.renderCache.blocks {
		if rec.External.renderCache.blocks[i].materialized {
			t.Fatalf("inactive windowed block %d materialized rows=%d",
				i, len(rec.External.renderCache.blocks[i].rows))
		}
	}
	var extEntry *SurfaceView
	for i := range view.Views {
		if view.Views[i].ID == rec.ID {
			extEntry = &view.Views[i]
			break
		}
	}
	if extEntry == nil {
		t.Fatal("missing windowed external entry")
	}
	if extEntry.Window != nil || extEntry.Rows != nil {
		t.Fatal("inactive windowed external entry carries window/rows")
	}
	if extEntry.LineCount != lines+3 {
		t.Fatalf("inactive external line_count=%d want %d", extEntry.LineCount, lines+3)
	}
	if extEntry.Cursor.Kind != "row" || extEntry.Selection.Kind != "row" {
		t.Fatalf("inactive external missing row cursor/selection: %+v %+v",
			extEntry.Cursor, extEntry.Selection)
	}

	// Streaming update keeps the inactive view light (count/IDs only).
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{Type: "session.text.delta", Data: map[string]any{
		"sessionID": "ses_long", "assistantMessageID": "msg_long", "ordinal": 0,
		"delta": "extra line\n",
	}})
	svc.syncContentRevisions()
	for i := range rec.External.renderCache.blocks {
		if rec.External.renderCache.blocks[i].materialized {
			t.Fatalf("inactive streaming update materialized block %d", i)
		}
	}
	if rec.External.cachedRowCount() != lines+4 {
		t.Fatalf("inactive stream line_count=%d want %d", rec.External.cachedRowCount(), lines+4)
	}

	// Making it active materializes rows and yields a bounded window.
	svc.vm.focus = rec.ID
	activeView := svc.buildServiceViewMode(true)
	var activeEntry *SurfaceView
	for i := range activeView.Views {
		if activeView.Views[i].ID == rec.ID {
			activeEntry = &activeView.Views[i]
			break
		}
	}
	if activeEntry == nil || activeEntry.Window == nil || len(activeEntry.Rows) == 0 {
		t.Fatalf("active windowed external entry missing window/rows: %+v", activeEntry)
	}
	if activeEntry.LineCount != lines+4 || activeEntry.Window.LineCount != lines+4 {
		t.Fatalf("active line_count mismatch: %d / %d", activeEntry.LineCount, activeEntry.Window.LineCount)
	}
	if len(activeEntry.Window.Lines) > viewWindowMaxLines {
		t.Fatalf("window exceeded max lines: %d", len(activeEntry.Window.Lines))
	}
	lastLine := activeEntry.Window.Lines[len(activeEntry.Window.Lines)-1]
	if lastLine != "Status: busy" && lastLine != "Status: idle" {
		// The window defaults to top rows; just verify it starts with content.
		if len(activeEntry.Window.Lines[0]) == 0 {
			t.Fatal("active window unexpectedly empty")
		}
	}

	// Dropping materialized cache keeps exact line count/IDs and rematerializes.
	beforeRows := rec.External.cachedRowCount()
	rec.External.dropMaterializedCache()
	for i := range rec.External.renderCache.blocks {
		if rec.External.renderCache.blocks[i].materialized {
			t.Fatal("dropMaterializedCache left materialized block")
		}
	}
	if rec.External.cachedRowCount() != beforeRows {
		t.Fatalf("line count changed after cache drop: %d -> %d", beforeRows, rec.External.cachedRowCount())
	}
	again := svc.buildServiceViewMode(true)
	var againEntry *SurfaceView
	for i := range again.Views {
		if again.Views[i].ID == rec.ID {
			againEntry = &again.Views[i]
			break
		}
	}
	if againEntry == nil || againEntry.Window == nil || len(againEntry.Rows) == 0 {
		t.Fatal("rematerialized active window missing rows")
	}
	// Trim helper drops non-focused caches above the aggregate soft cap.
	svc.vm.trimExternalCaches("other-view", 1)
	if rec.External.materializedCacheRows() != 0 {
		t.Fatalf("trim did not drop non-focused cache: %d", rec.External.materializedCacheRows())
	}
	if rec.External.cachedRowCount() != beforeRows {
		t.Fatal("trim changed light line count")
	}
}

func TestDirAndOutputDerivedCachesReuseSlices(t *testing.T) {
	work := t.TempDir()
	for i := 0; i < 20; i++ {
		name := "f" + strconv.Itoa(i) + ".txt"
		if err := os.WriteFile(filepath.Join(work, name), []byte("x\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-dir","op":"open-dir","path":"."}`); r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing dir")
	}
	rows1 := dirDisplayRows(rec.Dir)
	entries1 := displayDirEntries(rec.Dir)
	if len(rows1) == 0 || len(entries1) == 0 {
		t.Fatal("empty dir rows/entries")
	}
	// Moving cursor changes no content and must reuse cached slices.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"move","op":"dir","action":"move","delta":2}`); r["ok"] != true {
		t.Fatalf("dir move failed: %v", r)
	}
	rows2 := dirDisplayRows(rec.Dir)
	entries2 := displayDirEntries(rec.Dir)
	if &rows1[0] != &rows2[0] || &entries1[0] != &entries2[0] {
		t.Fatal("dir cursor move rebuilt rows/entries")
	}
	// Sort changes content and invalidates cache.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sort","op":"dir","action":"sort","value":"name-asc"}`); r["ok"] != true {
		t.Fatalf("dir sort failed: %v", r)
	}
	rows3 := dirDisplayRows(rec.Dir)
	if &rows1[0] == &rows3[0] {
		t.Fatal("dir sort reused stale cached rows")
	}

	out := &shellViewState{Kind: "shell", OutputLimit: 1024, TimeoutMs: 1000}
	out.appendLine("one")
	out.appendLine("two")
	ls1 := out.linesSnapshot()
	ls2 := out.linesSnapshot()
	if &ls1[0] != &ls2[0] {
		t.Fatal("output snapshot copy not cached")
	}
	out.appendLine("three")
	ls3 := out.linesSnapshot()
	if len(ls3) != 3 || &ls1[0] == &ls3[0] {
		t.Fatal("output content change did not invalidate snapshot copy")
	}
}

func TestConflictPayloadBoundedForWindowedAndLegacyShapeUnchanged(t *testing.T) {
	work := t.TempDir()
	var b strings.Builder
	b.WriteString("line 0000 payload that is repeated\n")
	for i := 1; i < 12000; i++ {
		b.WriteString("line ")
		b.WriteString(strconv.Itoa(i))
		b.WriteString(" payload that is repeated\n")
	}
	if err := os.WriteFile(filepath.Join(work, "big.txt"), []byte(b.String()), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"big.txt"}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	seq := svc.seq
	svc.stdio.windowed = true
	svc.stdio.viewOnlyEvents = true
	before := ioc.responseCount()
	svc.handleLine(`{"v":1,"id":"wconf","op":"apply","event":["type","X"],"base_seq":` +
		strconv.Itoa(seq-1) + `}`)
	if ioc.responseCount() != before+1 {
		t.Fatal("windowed conflict did not produce a response")
	}
	ioc.mu.Lock()
	rawW := append([]byte(nil), ioc.responses[len(ioc.responses)-1]...)
	ioc.mu.Unlock()
	var rw map[string]any
	if err := json.Unmarshal(rawW, &rw); err != nil {
		t.Fatalf("windowed conflict JSON: %v", err)
	}
	if rw["ok"] != false || rw["code"] != "conflict" || svc.seq != seq {
		t.Fatalf("windowed conflict mismatch: %v seq=%d", rw, svc.seq)
	}
	if _, has := rw["state"]; has {
		t.Fatal("windowed conflict included canonical state")
	}
	if _, has := rw["frame"]; has {
		t.Fatal("windowed conflict included canonical frame")
	}
	if rw["state_omitted"] != true || rw["frame_omitted"] != true {
		t.Fatalf("windowed conflict omitted flags missing: %v", rw)
	}
	vw, _ := rw["view"].(map[string]any)
	if vw == nil || vw["view_schema"].(float64) != 2 {
		t.Fatalf("windowed conflict view missing/schema: %v", rw["view"])
	}
	if len(rawW) > 64*1024 {
		t.Fatalf("windowed large-file conflict payload too large: %d bytes", len(rawW))
	}

	// Legacy v1 connection keeps the canonical state/frame conflict response.
	svc.stdio.windowed = false
	svc.stdio.viewOnlyEvents = false
	before = ioc.responseCount()
	svc.handleLine(`{"v":1,"id":"lconf","op":"apply","event":["type","Y"],"base_seq":` +
		strconv.Itoa(seq-1) + `}`)
	if ioc.responseCount() != before+1 {
		t.Fatal("legacy conflict did not produce a response")
	}
	rl := ioc.lastResponse(t)
	if rl["ok"] != false || rl["code"] != "conflict" || svc.seq != seq {
		t.Fatalf("legacy conflict mismatch: %v seq=%d", rl, svc.seq)
	}
	if _, has := rl["state"]; has == false {
		t.Fatal("legacy conflict missing canonical state")
	}
	if _, has := rl["frame"]; has == false {
		t.Fatal("legacy conflict missing canonical frame")
	}
	if _, has := rl["state_omitted"]; has {
		t.Fatal("legacy conflict unexpectedly set state_omitted")
	}
	if _, has := rl["frame_omitted"]; has {
		t.Fatal("legacy conflict unexpectedly set frame_omitted")
	}
	vl, _ := rl["view"].(map[string]any)
	if vl == nil || vl["view_schema"].(float64) != 1 {
		t.Fatalf("legacy conflict view missing/schema: %v", rl["view"])
	}
}

func TestWindowedExternalSnapshotOmitsTranscriptParts(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open-a failed: %v", r)
	}
	bigText := strings.Repeat("tool-output-transcript-marker line payload\n", 12000)
	for _, ev := range []OpenCodeEvent{
		{Type: "session.created", Data: map[string]any{
			"sessionID": "ses_big", "title": "Big transcript", "agent": "build",
		}},
		{Type: "session.text.started", Data: map[string]any{
			"sessionID": "ses_big", "assistantMessageID": "msg_big", "ordinal": 0,
		}},
		{Type: "session.text.ended", Data: map[string]any{
			"sessionID": "ses_big", "assistantMessageID": "msg_big", "ordinal": 0,
			"text": bigText,
		}},
	} {
		svc.applyOpenCodeEventQuiet(ev)
	}
	rec := svc.vm.findExternal(legacyPrimaryAdapterID, "ses_big")
	if rec == nil || rec.External == nil || len(rec.External.Parts) == 0 {
		t.Fatal("missing big external view")
	}
	findExt := func(v View) *SurfaceView {
		for i := range v.Views {
			if v.Views[i].ID == rec.ID {
				return &v.Views[i]
			}
		}
		return nil
	}
	win := svc.buildServiceViewMode(true)
	winExt := findExt(win)
	if winExt == nil || winExt.External == nil {
		t.Fatal("windowed view missing external entry")
	}
	if len(winExt.External.Parts) != 0 {
		t.Fatalf("windowed external parts=%d want 0", len(winExt.External.Parts))
	}
	winJSON := jsonValueBytes(win)
	if len(winJSON) > 128*1024 {
		t.Fatalf("windowed view with big external transcript too large: %d bytes", len(winJSON))
	}
	if bytes.Contains(winJSON, []byte("tool-output-transcript-marker")) {
		t.Fatal("windowed view leaked external transcript part text")
	}
	legacy := svc.buildServiceViewMode(false)
	legExt := findExt(legacy)
	if legExt == nil || legExt.External == nil || len(legExt.External.Parts) == 0 {
		t.Fatal("legacy view lost external parts")
	}
	if !bytes.Contains(jsonValueBytes(legacy), []byte("tool-output-transcript-marker")) {
		t.Fatal("legacy view missing external transcript text")
	}
}
