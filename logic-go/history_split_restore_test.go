package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeSplitKeepsTranscriptAtEnd(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, rec, p := newCodeScrollFollowTestService(t, work)
	emitCodeScrollText(svc, strings.Repeat("split transcript line\n", 80))
	scroll, maxScroll := buildCodeScrollView(t, svc, rec, p)
	if maxScroll <= 0 || scroll != maxScroll || !p.codeFollowBottom {
		t.Fatalf("pre-split pane not at end: scroll=%d max=%d pin=%v",
			scroll, maxScroll, p.codeFollowBottom)
	}
	for _, orientation := range []string{"vertical", "horizontal"} {
		svc.handleLine(`{"v":1,"id":"split-` + orientation +
			`","op":"pane","action":"split","orientation":"` + orientation + `"}`)
		if r := ioc.lastResponse(t); r["ok"] != true {
			t.Fatalf("%s split failed: %v", orientation, r)
		}
		panes := svc.vm.allPanes()
		if len(panes) < 2 {
			t.Fatalf("%s split panes=%d", orientation, len(panes))
		}
		active := svc.vm.activePaneState()
		for _, pp := range panes {
			if pp.View != rec.ID {
				continue
			}
			_, viewports, _ := svc.vm.buildLayout(svc.core)
			vp := viewports[pp.ID]
			if vp == nil {
				t.Fatalf("%s split missing viewport for %s", orientation, pp.ID)
			}
			wantMax := svc.vm.viewLineCountForCols(svc.core, rec, vp.Cols) -
				paneTableRowsFor(rec, vp.Rows)
			if wantMax < 0 {
				wantMax = 0
			}
			if pp.ScrollY != wantMax || !pp.codeFollowBottom {
				t.Fatalf("%s split pane %s scroll=%d max=%d pin=%v want end/pinned",
					orientation, pp.ID, pp.ScrollY, wantMax, pp.codeFollowBottom)
			}
		}
		last := rec.External.lineAt(rec.External.cachedRowCount() - 1)
		if !strings.Contains(last, "Status:") {
			t.Fatalf("%s split transcript tail = %q want final status row",
				orientation, last)
		}
		if active == nil {
			t.Fatalf("%s split missing active pane", orientation)
		}
		// Close the extra pane before testing the other orientation so each
		// orientation starts from a single pane.
		svc.handleLine(`{"v":1,"id":"close-` + orientation +
			`","op":"pane","action":"close"}`)
		if r := ioc.lastResponse(t); r["ok"] != true {
			t.Fatalf("%s pane close failed: %v", orientation, r)
		}
	}
}

func TestRestorePendingCodeKeepsSavedScrollUntilReattach(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc, rec, p := newCodeScrollFollowTestService(t, work)
	emitCodeScrollText(svc, strings.Repeat("restored transcript line\n", 80))
	buildCodeScrollView(t, svc, rec, p)
	svc.handleLine(`{"v":1,"id":"up","op":"view-scroll","pane":"` + p.ID + `","y":7}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("scroll up failed: %v", r)
	}
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatalf("build restore failed: %v", err)
	}
	if err := os.WriteFile(restorePath, data, 0600); err != nil {
		t.Fatalf("write restore failed: %v", err)
	}

	restored, _ := newRestoreAuditService(t, work, "command", "ctx-code-scroll-follow", restorePath, nil)
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("load restore failed: %v", err)
	}
	rp := restored.vm.activePaneState()
	if rp == nil || rp.ScrollY != 7 {
		t.Fatalf("pending restored Code scroll = %v want 7 preserved", rp)
	}
	// A snapshot while reattach is still pending must not clamp the saved
	// scroll against the placeholder transcript row count.
	_ = restored.buildServiceViewMode(true)
	rp = restored.vm.activePaneState()
	if rp == nil || rp.ScrollY != 7 {
		t.Fatalf("pending snapshot clobbered restored Code scroll = %v want 7", rp)
	}
}
