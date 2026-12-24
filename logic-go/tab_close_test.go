package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAreaTabCloseLastTabRefusal(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(name+"\n"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)

	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-a","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open a failed: %v", r)
	}
	aID, _ := r["view_id"].(string)
	if aID == "" {
		t.Fatalf("open a missing view id: %v", r)
	}
	seq := svc.seq
	events := ioc.eventCount()

	// Closing the only/last area tab is a Trich Tab.close no-op: no mutation, no
	// seq bump/publish, active view/focus intact.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-last","op":"tab","action":"close","view":"`+aID+`"}`)
	if r["ok"] != true || r["changed"] != false || r["reason"] != "last_tab" ||
		r["no_mutation"] != true || r["action"] != "close" || r["pane"] != "pane-0" ||
		r["tab"] != aID || r["focus"] != aID || r["tabs"] != float64(1) {
		t.Fatalf("close last tab response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("close last tab changed seq = %d, want %d", svc.seq, seq)
	}
	if ioc.eventCount() != events {
		t.Fatalf("close last tab published event: %d -> %d", events, ioc.eventCount())
	}
	if len(svc.vm.tabs) != 1 || svc.vm.focus != aID ||
		svc.vm.activePaneState() == nil || svc.vm.activePaneState().View != aID {
		t.Fatalf("close last tab mutated area/focus: tabs=%d focus=%q", len(svc.vm.tabs), svc.vm.focus)
	}

	// Opening a different file creates a new area tab; closing that tab removes
	// only it and returns to the remaining tab/view.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-b","op":"open-file","path":"b.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open b failed: %v", r)
	}
	bID, _ := r["view_id"].(string)
	if bID == "" || bID == aID {
		t.Fatalf("open b view id = %q (a=%q)", bID, aID)
	}
	if len(svc.vm.tabs) != 2 || svc.vm.activeTab != 1 {
		t.Fatalf("open b area tabs=%d active=%d", len(svc.vm.tabs), svc.vm.activeTab)
	}
	seq = svc.seq
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-b","op":"tab","action":"close","view":"`+bID+`"}`)
	if r["ok"] != true || svc.seq != seq+1 || r["changed"] != true {
		t.Fatalf("close non-last tab failed: %v seq=%d want=%d", r, svc.seq, seq+1)
	}
	if len(svc.vm.tabs) != 1 || svc.vm.activeTab != 0 || svc.vm.focus != aID ||
		svc.vm.activePaneState() == nil || svc.vm.activePaneState().View != aID {
		t.Fatalf("close non-last left wrong area/focus: tabs=%d active=%d focus=%q",
			len(svc.vm.tabs), svc.vm.activeTab, svc.vm.focus)
	}

	// Split pane inside the sole area tab: closing the last area tab is still
	// refused and keeps both panes and the active view intact.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"split","op":"pane","action":"split","orientation":"vertical","view":"`+aID+`"}`)
	if r["ok"] != true {
		t.Fatalf("split failed: %v", r)
	}
	seq = svc.seq
	events = ioc.eventCount()
	r = revealReq(t, svc, ioc, `{"v":1,"id":"close-split-last","op":"tab","action":"close","view":"`+aID+`"}`)
	if r["ok"] != true || r["changed"] != false || r["reason"] != "last_tab" ||
		r["no_mutation"] != true {
		t.Fatalf("close split pane last tab response = %v", r)
	}
	if svc.seq != seq || ioc.eventCount() != events {
		t.Fatalf("close split pane last tab mutated seq/events: seq=%d want=%d events=%d want=%d",
			svc.seq, seq, ioc.eventCount(), events)
	}
	panes := svc.vm.allPanes()
	if len(panes) != 2 {
		t.Fatalf("split close last tab panes = %d, want 2", len(panes))
	}
	for _, sp := range panes {
		if sp.View != aID {
			t.Fatalf("split close last tab mutated pane %s: %+v", sp.ID, sp)
		}
	}
	if svc.vm.focus != aID {
		t.Fatalf("split close last tab focus = %q, want %q", svc.vm.focus, aID)
	}
}
