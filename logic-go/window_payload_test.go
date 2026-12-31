package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWindowedViewSlimsInactiveSurfacesAndPromptPreview(t *testing.T) {
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	var md strings.Builder
	for i := 0; i < 80; i++ {
		md.WriteString("## Heading ")
		md.WriteString(strings.Repeat("H", 20))
		md.WriteString("\n\nParagraph with [link](https://example.invalid/x) text.\n\n")
	}
	if err := os.WriteFile(filepath.Join(work, "docs", "long.md"), []byte(md.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("notes body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()

	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"md","op":"markdown","action":"open","path":"docs/long.md","replace":true}`); r["ok"] != true {
		t.Fatalf("markdown open failed: %v", r)
	} else if _, ok := r["view_id"].(string); !ok {
		t.Fatalf("markdown open missing view_id: %v", r)
	}
	var mdID string
	for _, rec := range svc.vm.views {
		if rec != nil && rec.Kind == viewKindMarkdown {
			mdID = rec.ID
			break
		}
	}
	if mdID == "" {
		t.Fatal("markdown view missing")
	}
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"notes","op":"open-file","path":"notes.txt","replace":true}`); r["ok"] != true {
		t.Fatalf("open notes failed: %v", r)
	}

	longPrompt := strings.Repeat("prompt-preview-marker ", 200) + "TAIL-MUST-BE-BOUNDED"
	for _, ev := range []OpenCodeEvent{
		{Type: "session.created", Data: map[string]any{
			"sessionID": "ses_slim", "title": "Slim Code", "agent": "build",
		}},
		{Type: "session.inbox.enqueued", Data: map[string]any{
			"sessionID": "ses_slim", "inboxID": "inbox_slim",
			"item": map[string]any{"type": "user", "payload": map[string]any{"text": longPrompt}},
		}},
		{Type: "session.inbox.delivered", Data: map[string]any{
			"sessionID": "ses_slim", "inboxID": "inbox_slim",
		}},
	} {
		svc.applyOpenCodeEventQuiet(ev)
	}
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_slim")
	if rec == nil || rec.External == nil {
		t.Fatal("missing slim external view")
	}

	view := svc.buildServiceViewMode(true)
	if view.ViewSchema != 2 {
		t.Fatalf("windowed view schema=%d", view.ViewSchema)
	}
	if view.Rows != nil || view.VisibleLines != nil {
		t.Fatalf("windowed top-level legacy rows=%d visible_lines=%d want nil",
			len(view.Rows), len(view.VisibleLines))
	}
	find := func(id string) *SurfaceView {
		for i := range view.Views {
			if view.Views[i].ID == id {
				return &view.Views[i]
			}
		}
		return nil
	}
	mdEntry := find(mdID)
	if mdEntry == nil {
		t.Fatal("inactive markdown entry missing")
	}
	if len(mdEntry.Lines) != 0 || mdEntry.Markdown != nil {
		t.Fatalf("inactive windowed markdown carried full payload: lines=%d markdown=%v",
			len(mdEntry.Lines), mdEntry.Markdown != nil)
	}
	if mdEntry.LineCount <= 0 || mdEntry.ContentRevision <= 0 {
		t.Fatalf("inactive windowed markdown missing metadata: %+v", mdEntry)
	}
	extEntry := find(rec.ID)
	if extEntry == nil || extEntry.External == nil {
		t.Fatal("inactive external entry missing")
	}
	if len(extEntry.External.Parts) != 0 {
		t.Fatalf("windowed external parts=%d want 0", len(extEntry.External.Parts))
	}
	if len(extEntry.External.Prompt.Last) > windowedSummaryTextCap {
		t.Fatalf("windowed prompt preview length=%d cap=%d",
			len(extEntry.External.Prompt.Last), windowedSummaryTextCap)
	}
	if strings.Contains(extEntry.External.Prompt.Last, "TAIL-MUST-BE-BOUNDED") {
		t.Fatal("windowed prompt preview retained unbounded tail")
	}
	if extEntry.Actions != nil {
		t.Fatalf("inactive windowed external carried actions=%d", len(extEntry.Actions))
	}
	for _, sv := range view.Views {
		if sv.Kind == viewKindListing && !sv.Editable && len(sv.Actions) != 0 {
			// The active listing keeps actions; inactive listings omit them.
			if sv.ID != view.ActiveView && sv.ID != svc.vm.activePaneState().View {
				t.Fatalf("inactive windowed listing %s carried %d actions", sv.ID, len(sv.Actions))
			}
		}
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 64*1024 {
		t.Fatalf("slim windowed view too large: %d bytes", len(raw))
	}

	// Focusing the markdown view restores its full payload on the next snapshot.
	svc.vm.focus = mdID
	if p := svc.vm.activePaneState(); p != nil {
		p.View = mdID
	}
	active := svc.buildServiceViewMode(true)
	activeEntry := (*SurfaceView)(nil)
	for i := range active.Views {
		if active.Views[i].ID == mdID {
			activeEntry = &active.Views[i]
			break
		}
	}
	if activeEntry == nil || len(activeEntry.Lines) == 0 || activeEntry.Markdown == nil {
		t.Fatalf("active windowed markdown lost payload: %+v", activeEntry)
	}

	// Legacy schema still carries full markdown and full prompt text.
	legacyExt := rec.External
	if len(legacyExt.Prompt.Last) != len(longPrompt) || !strings.Contains(legacyExt.Prompt.Last, "TAIL-MUST-BE-BOUNDED") {
		t.Fatalf("legacy external prompt lost full text: len=%d want=%d",
			len(legacyExt.Prompt.Last), len(longPrompt))
	}
	legacy := svc.buildServiceViewMode(false)
	for i := range legacy.Views {
		if legacy.Views[i].ID == mdID {
			if len(legacy.Views[i].Lines) == 0 || legacy.Views[i].Markdown == nil {
				t.Fatal("legacy markdown view lost payload")
			}
			break
		}
	}
}

func TestWindowedViewScrollSkipsDuplicateOwnEvent(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"open","op":"open-file","path":"a.txt","replace":true}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	pane := svc.vm.activePaneState()
	if pane == nil {
		t.Fatal("missing active pane")
	}
	svc.stdio.windowed = true
	svc.stdio.viewOnlyEvents = true
	ownIO := &revealCaptureIO{}
	ownSub := newSubscriber("sub-own", ownIO, 8)
	ownSub.owner = svc.stdio
	ownSub.windowed = true
	ownSub.viewOnlyEvents = true
	otherIO := &revealCaptureIO{}
	otherSub := newSubscriber("sub-other", otherIO, 8)
	otherSub.windowed = true
	otherSub.viewOnlyEvents = true
	svc.subscribers = []*subscriber{ownSub, otherSub}
	defer func() {
		ownSub.stop()
		otherSub.stop()
		<-ownSub.pumpDone
		<-otherSub.pumpDone
	}()

	svc.handleLine(`{"v":1,"id":"scroll","op":"view-scroll","pane":"` + pane.ID + `","y":1}`)
	r := ioc.lastResponse(t)
	if r["ok"] != true {
		t.Fatalf("scroll failed: %v", r)
	}
	v, _ := r["view"].(map[string]any)
	if v == nil || v["view_schema"].(float64) != 2 {
		t.Fatalf("windowed scroll response missing schema 2 view: %v", r["view"])
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && otherIO.eventCount() == 0 {
		time.Sleep(time.Millisecond)
	}
	if otherIO.eventCount() != 1 {
		t.Fatalf("other subscriber events=%d want 1", otherIO.eventCount())
	}
	if ownIO.eventCount() != 0 {
		t.Fatalf("windowed requester got duplicate scroll event count=%d", ownIO.eventCount())
	}
	var ev map[string]any
	otherIO.mu.Lock()
	err := json.Unmarshal(otherIO.events[0], &ev)
	otherIO.mu.Unlock()
	if err != nil {
		t.Fatalf("other subscriber event JSON: %v", err)
	}
	if ev["seq"] != r["seq"] {
		t.Fatalf("event seq=%v response seq=%v", ev["seq"], r["seq"])
	}
}

func TestWindowedWindowApplySkipsDuplicateOwnEvent(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("line1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"open","op":"open-file","path":"a.txt","replace":true}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	svc.stdio.windowed = true
	svc.stdio.viewOnlyEvents = true
	ownIO := &revealCaptureIO{}
	ownSub := newSubscriber("sub-own", ownIO, 8)
	ownSub.owner = svc.stdio
	ownSub.windowed = true
	ownSub.viewOnlyEvents = true
	otherIO := &revealCaptureIO{}
	otherSub := newSubscriber("sub-other", otherIO, 8)
	otherSub.windowed = true
	otherSub.viewOnlyEvents = true
	svc.subscribers = []*subscriber{ownSub, otherSub}
	defer func() {
		ownSub.stop()
		otherSub.stop()
		<-ownSub.pumpDone
		<-otherSub.pumpDone
	}()

	line := `{"v":1,"id":"apply","op":"apply","event":["type","Z"],"base_seq":` +
		strconv.Itoa(svc.seq) + `,"source":"window","actor":"window"}`
	svc.handleLine(line)
	r := ioc.lastResponse(t)
	if r["ok"] != true {
		t.Fatalf("apply failed: %v", r)
	}
	v, _ := r["view"].(map[string]any)
	if v == nil || v["view_schema"].(float64) != 2 {
		t.Fatalf("windowed apply response missing schema 2 view: %v", r["view"])
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && otherIO.eventCount() == 0 {
		time.Sleep(time.Millisecond)
	}
	if otherIO.eventCount() != 1 {
		t.Fatalf("other subscriber events=%d want 1", otherIO.eventCount())
	}
	if ownIO.eventCount() != 0 {
		t.Fatalf("windowed requester got duplicate apply event count=%d", ownIO.eventCount())
	}
}

func TestExternalEventBatchDeferredDoesNotBlockOrPublishImmediately(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	defer svc.closeAsync()
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"sub","op":"subscribe"}`); r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}
	waitEventCount(t, ioc, 1)
	settleRevealEvents(ioc)
	before := ioc.eventCount()
	baseSeq := svc.seq
	svc.extEvents = newExternalEventQueue()
	svc.extEvents.push(OpenCodeEvent{Type: "session.created", Data: map[string]any{
		"sessionID": "ses_defer", "title": "Deferred", "agent": "build",
	}})
	svc.extEvents.push(OpenCodeEvent{Type: "session.text.started", Data: map[string]any{
		"sessionID": "ses_defer", "assistantMessageID": "msg_d", "ordinal": 0,
	}})
	svc.extEvents.push(OpenCodeEvent{Type: "session.text.delta", Data: map[string]any{
		"sessionID": "ses_defer", "assistantMessageID": "msg_d", "ordinal": 0,
		"delta": "hello deferred\n",
	}})
	svc.handleExternalEventBatchNonBlocking()
	if svc.seq != baseSeq+3 {
		t.Fatalf("deferred batch seq=%d want %d", svc.seq, baseSeq+3)
	}
	if ioc.eventCount() != before {
		t.Fatalf("deferred batch published immediately: events %d->%d",
			before, ioc.eventCount())
	}
	svc.flushExternalPublish()
	waitEventCount(t, ioc, before+1)
	if ioc.eventCount() != before+1 {
		t.Fatalf("deferred flush events=%d want %d", ioc.eventCount(), before+1)
	}
	raw := ioc.events[len(ioc.events)-1]
	var ev map[string]any
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatalf("deferred event JSON: %v", err)
	}
	if int(ev["seq"].(float64)) != svc.seq {
		t.Fatalf("deferred event seq=%v want %d", ev["seq"], svc.seq)
	}
	svc.stopSubscribers()
	svc.waitSubscribers()
}
