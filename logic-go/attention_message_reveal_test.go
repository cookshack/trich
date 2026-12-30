package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newAttentionMultilineRowService(t *testing.T, work, msgText string) (*contextService, *revealCaptureIO, *serviceViewRec, *externalViewState, *paneState) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	before := strings.Repeat("before line\n", 30)
	events := []map[string]any{
		{"type": "server.connected", "data": map[string]any{}},
		{"type": "session.created", "data": map[string]any{"sessionID": "ses_msg", "title": "Message reveal", "agent": "build"}},
		{"type": "session.execution.started", "data": map[string]any{"sessionID": "ses_msg"}},
		{"type": "session.text.ended", "data": map[string]any{"sessionID": "ses_msg", "assistantMessageID": "msg_0", "ordinal": 0, "text": before}},
		{"type": "session.execution.succeeded", "data": map[string]any{"sessionID": "ses_msg"}},
		{"type": "session.execution.started", "data": map[string]any{"sessionID": "ses_msg"}},
		{"type": "session.text.ended", "data": map[string]any{"sessionID": "ses_msg", "assistantMessageID": "msg_1", "ordinal": 0, "text": msgText}},
		{"type": "session.execution.succeeded", "data": map[string]any{"sessionID": "ses_msg"}},
	}
	var b strings.Builder
	for _, ev := range events {
		raw, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-attention-msg-reveal", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	svc.core.Cols = 60
	svc.core.Rows = 12
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_msg")
	if rec == nil || rec.External == nil {
		t.Fatal("missing external Code view")
	}
	p := svc.vm.paneShowingView(rec.ID)
	if p == nil {
		t.Fatal("Code view is not in a pane")
	}
	return svc, ioc, rec, rec.External, p
}

func messageBlockRange(t *testing.T, rows []viewRowItem, rowID string) (int, int) {
	t.Helper()
	first, last := -1, -1
	for i := range rows {
		if rows[i].ID == rowID || strings.HasPrefix(rows[i].ID, rowID+":") {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		t.Fatalf("missing message block rows for %q: %+v", rowID, rows)
	}
	return first, last
}

func TestAttentionFocusRevealsWholeMessageBlock(t *testing.T) {
	work := t.TempDir()
	svc, ioc, rec, ext, p := newAttentionMultilineRowService(
		t, work, "msg line 1\nmsg line 2\nmsg line 3\nmsg line 4\nmsg line 5")

	items := svc.buildAttention()
	if len(items) != 1 || items[0].Kind != "ready" || items[0].RowID != "part:msg_1:text:0" {
		t.Fatalf("attention items = %+v, want ready for msg_1", items)
	}
	rows, _ := buildExternalRows(ext)
	first, last := messageBlockRange(t, rows, "part:msg_1:text:0")
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil {
		t.Fatal("missing pane viewport")
	}
	visible := paneTableRowsFor(rec, vp.Rows)
	if last-first+1 >= visible {
		t.Fatalf("fixture message block len=%d must be shorter than visible=%d", last-first+1, visible)
	}
	// Enter from Code Overview starts from the overview pane scroll (0): the
	// full message must be visible and favored toward the bottom of the pane
	// so spare rows go to context above it, not below it.
	p.ScrollY = 0
	p.codeFollowInit = true
	p.codeFollowBottom = false
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"focus-msg","op":"attention","action":"focus","attention_id":"ready:ses_msg"}`); r["ok"] != true {
		t.Fatalf("attention focus failed: %v", r)
	}
	if p.ScrollY != last-visible+1 {
		t.Fatalf("message block scroll=%d want %d (block %d..%d visible=%d rows=%d)",
			p.ScrollY, last-visible+1, first, last, visible, len(rows))
	}
	if first < p.ScrollY || last >= p.ScrollY+visible {
		t.Fatalf("message block %d..%d not fully visible at scroll=%d visible=%d",
			first, last, p.ScrollY, visible)
	}
	if p.ScrollY+visible-1 != last {
		t.Fatalf("short block not bottom-aligned: bottom=%d last=%d scroll=%d visible=%d",
			p.ScrollY+visible-1, last, p.ScrollY, visible)
	}
}

func TestAttentionFocusLongMessageFillsPane(t *testing.T) {
	work := t.TempDir()
	var lines []string
	for i := 0; i < 25; i++ {
		lines = append(lines, fmt.Sprintf("long msg line %02d", i))
	}
	svc, ioc, rec, ext, p := newAttentionMultilineRowService(t, work, strings.Join(lines, "\n"))
	rows, _ := buildExternalRows(ext)
	first, last := messageBlockRange(t, rows, "part:msg_1:text:0")
	_, viewports, _ := svc.vm.buildLayout(svc.core)
	vp := viewports[p.ID]
	if vp == nil {
		t.Fatal("missing pane viewport")
	}
	visible := paneTableRowsFor(rec, vp.Rows)
	if last-first+1 <= visible {
		t.Fatalf("fixture message block len=%d must exceed visible=%d", last-first+1, visible)
	}
	p.ScrollY = 0
	p.codeFollowInit = true
	p.codeFollowBottom = false
	if r := revealReq(t, svc, ioc,
		`{"v":1,"id":"focus-long-msg","op":"attention","action":"focus","attention_id":"ready:ses_msg"}`); r["ok"] != true {
		t.Fatalf("attention focus failed: %v", r)
	}
	if p.ScrollY != first {
		t.Fatalf("long message scroll=%d want block start=%d (block %d..%d visible=%d max=%d)",
			p.ScrollY, first, first, last, visible, codeScrollMax(svc, rec, p))
	}
	if first < p.ScrollY || first+visible-1 > last {
		t.Fatalf("long message did not fill pane with message rows: scroll=%d visible=%d block=%d..%d",
			p.ScrollY, visible, first, last)
	}
}
