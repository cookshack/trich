package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowPromptDraftBridgeAndRestore(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-window-prompt", restorePath, nil)
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"id": "open", "op": "open-file", "path": "a.txt"}); r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	if len(svc.vm.views) != 1 {
		t.Fatalf("unexpected views: %+v", svc.vm.views)
	}
	vid := svc.vm.views[0].ID
	// Agent/read clients cannot use the host-window draft bridge.
	r := restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "deny", "op": "window-prompt", "action": "list",
	})
	if r["ok"] == true || r["code"] != "capability_denied" {
		t.Fatalf("non-window window-prompt not denied: %v", r)
	}
	// Host-window set/clear/list round-trip.
	r = restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "set", "op": "window-prompt", "action": "set", "view": vid,
		"kind": "code-prompt", "text": "unsent draft\nline2", "cursor": 7,
		"source": "window", "actor": "window",
	})
	if r["ok"] != true {
		t.Fatalf("window-prompt set failed: %v", r)
	}
	rb, _ := json.Marshal(r)
	if strings.Contains(string(rb), "unsent draft") {
		t.Fatalf("set response echoed draft text: %s", rb)
	}
	r = restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "list", "op": "window-prompt", "action": "list",
		"source": "window", "actor": "window",
	})
	if r["ok"] != true {
		t.Fatalf("window-prompt list failed: %v", r)
	}
	arr, _ := r["prompts"].([]any)
	if len(arr) != 1 {
		t.Fatalf("window-prompt list count = %d: %v", len(arr), r)
	}
	d := arr[0].(map[string]any)
	if d["view"] != vid || d["kind"] != "code-prompt" ||
		d["text"] != "unsent draft\nline2" || d["cursor"].(float64) != 7 {
		t.Fatalf("window-prompt draft mismatch: %v", d)
	}
	// Initial window view response carries the draft; non-window view does not.
	r = restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "vieww", "op": "view", "source": "window", "actor": "window",
	})
	if r["ok"] != true || r["window_prompts"] == nil {
		t.Fatalf("window view missing window_prompts: %v", r)
	}
	r = restoreAuditReq(t, svc, ioc, map[string]any{"id": "viewa", "op": "view"})
	if r["ok"] != true || r["window_prompts"] != nil {
		t.Fatalf("agent view leaked window_prompts: %v", r)
	}
	// restore-save persists the draft; restore reload rehydrates it.
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	if len(rf.WindowPrompts) != 1 || rf.WindowPrompts[0].Text != "unsent draft\nline2" {
		t.Fatalf("restore window_prompts mismatch: %+v", rf.WindowPrompts)
	}
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-window-prompt", restorePath, nil)
	if loaded, err := restored.loadRestoreIfExists(restorePath); err != nil || !loaded {
		t.Fatalf("restore load failed: loaded=%v err=%v", loaded, err)
	}
	r = restoreAuditReq(t, restored, rio, map[string]any{
		"id": "list", "op": "window-prompt", "action": "list",
		"source": "window", "actor": "window",
	})
	arr, _ = r["prompts"].([]any)
	if len(arr) != 1 || arr[0].(map[string]any)["text"] != "unsent draft\nline2" {
		t.Fatalf("restored window_prompts mismatch: %v", r)
	}
	// Clear removes the draft and re-save drops it.
	r = restoreAuditReq(t, restored, rio, map[string]any{
		"id": "clear", "op": "window-prompt", "action": "clear", "view": vid,
		"source": "window", "actor": "window",
	})
	if r["ok"] != true {
		t.Fatalf("window-prompt clear failed: %v", r)
	}
	data = saveRestoreAudit(t, restored, rio, restorePath)
	rf = restoreFile{}
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	if len(rf.WindowPrompts) != 0 {
		t.Fatalf("cleared window_prompts persisted: %+v", rf.WindowPrompts)
	}
}
