package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeWatchFile(t *testing.T, work, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, name), []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
}

func surfaceNamed(t *testing.T, v map[string]any, name string) map[string]any {
	t.Helper()
	views, _ := v["views"].([]any)
	for _, raw := range views {
		item, _ := raw.(map[string]any)
		if item == nil || item["kind"] != "editable" {
			continue
		}
		buf, _ := item["buffer"].(map[string]any)
		title, _ := item["title"].(string)
		if (buf != nil && buf["name"] == name) || title == name {
			return item
		}
	}
	t.Fatalf("no editable surface for %q in %v", name, v["views"])
	return nil
}

func domainFilesOf(v map[string]any) []map[string]any {
	dom, _ := v["domain"].(map[string]any)
	rawFiles, _ := dom["files"].([]any)
	out := make([]map[string]any, 0, len(rawFiles))
	for _, rf := range rawFiles {
		if m, ok := rf.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func viewRequest(t *testing.T, svc *contextService, ioc *saveAsCaptureIO) map[string]any {
	t.Helper()
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"view","op":"view","base_seq":`+jsonIntString(svc.seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("view failed: %v", r)
	}
	return viewOf(r)
}

func TestFileWatchExternalChangeFlagsAndPublishes(t *testing.T) {
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	if len(svc.fileBaselines) != 1 {
		t.Fatalf("baseline count = %d, want 1", len(svc.fileBaselines))
	}
	ae := activeEditable(t, viewOf(r))
	if ae["modified_on_disk"] != nil {
		t.Fatalf("clean open unexpectedly flagged: %v", ae)
	}
	// Subscribe so a normal view/state update on the watcher tick is captured.
	if r = saveAsCall(t, svc, ioc, `{"v":1,"id":"sub","op":"subscribe"}`); r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		ioc.mu.Lock()
		n := len(ioc.events)
		ioc.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ioc.mu.Lock()
	ioc.events = nil
	ioc.mu.Unlock()

	// Clean external change flags the view/domain and publishes one snapshot.
	writeWatchFile(t, work, "a.txt", "external-change\n")
	seq := svc.seq
	if svc.scanFileWatcher() != true {
		t.Fatal("external change did not flag")
	}
	if svc.seq != seq+1 {
		t.Fatalf("flag scan seq = %d, want %d", svc.seq, seq+1)
	}
	v := viewRequest(t, svc, ioc)
	ae = surfaceNamed(t, v, "a.txt")
	if ae["modified_on_disk"] != true {
		t.Fatalf("surface not flagged modified_on_disk: %v", ae)
	}
	files := domainFilesOf(v)
	if len(files) != 1 || files[0]["modified_on_disk"] != true {
		t.Fatalf("domain file not flagged: %v", files)
	}
	// The subscriber received a normal update carrying the additive field.
	deadline = time.Now().Add(2 * time.Second)
	var update []byte
	for {
		ioc.mu.Lock()
		for _, ev := range ioc.events {
			if strings.Contains(string(ev), `"event":"update"`) &&
				strings.Contains(string(ev), `"modified_on_disk":true`) {
				update = ev
				break
			}
		}
		ioc.mu.Unlock()
		if len(update) > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(update) == 0 {
		t.Fatal("watcher did not publish update with modified_on_disk")
	}
	var evobj map[string]any
	if err := json.Unmarshal(update, &evobj); err != nil {
		t.Fatalf("bad update event: %v", err)
	}
	if evobj["audit"] == nil {
		t.Fatalf("watcher update missing audit: %v", evobj["audit"])
	}

	// Repeated ticks without change are a no-op (no seq bump / no spam).
	seq = svc.seq
	if svc.scanFileWatcher() {
		t.Fatal("unchanged rescan reported a change")
	}
	if svc.seq != seq {
		t.Fatalf("unchanged rescan bumped seq %d -> %d", seq, svc.seq)
	}

	// Clear via revert, then dirty buffer external change is also flagged.
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || curBuf(svc.core).modifiedOnDisk {
		t.Fatalf("revert failed: %v", r)
	}
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","LOCAL"],"base_seq":`+jsonIntString(svc.seq)+`}`)
	if r["ok"] != true || curBuf(svc.core).Modified != true {
		t.Fatalf("edit failed: %v", r)
	}
	writeWatchFile(t, work, "a.txt", "external-again-longer\n")
	if !svc.scanFileWatcher() {
		t.Fatal("dirty buffer external change did not flag")
	}
	ae = surfaceNamed(t, viewRequest(t, svc, ioc), "a.txt")
	if ae["modified_on_disk"] != true || ae["modified"] != true {
		t.Fatalf("dirty flagged surface = %v", ae)
	}
}

func TestSaveConflictGuardOverwriteApplyAndSaveAs(t *testing.T) {
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	svc, ioc := newSaveAsService(t, work, "edit", false)
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","X"],"base_seq":1}`); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"save","op":"save","base_seq":2}`); r["ok"] != true {
		t.Fatalf("initial save failed: %v", r)
	}
	if svc.scanFileWatcher() {
		t.Fatal("own save flagged modified_on_disk")
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "Xalpha\n" {
		t.Fatalf("saved disk=%q", string(data))
	}

	// Local edit + external disk change: stale save is rejected without write
	// or buffer/seq mutation.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"edit2","op":"apply","event":["type","Y"],"base_seq":3}`); r["ok"] != true {
		t.Fatalf("edit2 failed: %v", r)
	}
	writeWatchFile(t, work, "a.txt", "OTHER-EXTERNAL\n")
	if !svc.scanFileWatcher() {
		t.Fatal("second external change did not flag")
	}
	seq := svc.seq
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"save-conflict","op":"save","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "file_changed_on_disk" ||
		r["overwrite_required"] != true || r["path"] != "a.txt" {
		t.Fatalf("stale save response = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("conflict save bumped seq %d -> %d", seq, svc.seq)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "OTHER-EXTERNAL\n" {
		t.Fatalf("conflict save changed external bytes: %q", string(data))
	}
	b := curBuf(svc.core)
	if b.Text != "XYalpha\n" || b.Modified != true {
		t.Fatalf("conflict save mutated buffer: text=%q mod=%v", b.Text, b.Modified)
	}
	// Apply save/key and command save are guarded too.
	for _, line := range []string{
		`{"v":1,"id":"apply-key","op":"apply","event":["key","C-x C-s"],"base_seq":` + jsonIntString(seq) + `}`,
		`{"v":1,"id":"apply-cmd","op":"apply","event":["command","save"],"base_seq":` + jsonIntString(seq) + `}`,
		`{"v":1,"id":"apply-event","op":"apply","event":["save"],"base_seq":` + jsonIntString(seq) + `}`,
	} {
		r = saveAsCall(t, svc, ioc, line)
		if r["ok"] != false || r["code"] != "file_changed_on_disk" || svc.seq != seq {
			t.Fatalf("guarded apply = %v seq=%d", r, svc.seq)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "OTHER-EXTERNAL\n" {
		t.Fatal("guarded apply changed external bytes")
	}

	// Overwrite retry succeeds, clears indicator, and updates baseline.
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-overwrite","op":"save","overwrite":true,"base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("overwrite save failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "XYalpha\n" {
		t.Fatalf("overwrite disk=%q", string(data))
	}
	if curBuf(svc.core).Modified || curBuf(svc.core).modifiedOnDisk {
		t.Fatal("overwrite save did not clear modified/modified_on_disk")
	}
	if svc.scanFileWatcher() {
		t.Fatal("overwrite save baseline was not refreshed")
	}
	ae := surfaceNamed(t, viewRequest(t, svc, ioc), "a.txt")
	if ae["modified_on_disk"] != nil {
		t.Fatalf("overwrite surface still flagged: %v", ae)
	}

	// Second external change after overwrite re-flags; apply overwrite event
	// saves and clears.
	writeWatchFile(t, work, "a.txt", "external-two\n")
	if !svc.scanFileWatcher() {
		t.Fatal("second external change after overwrite did not re-flag")
	}
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"apply-overwrite","op":"apply","event":["key","C-x C-s"],"overwrite":true,"base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("apply overwrite save failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "XYalpha\n" {
		t.Fatalf("apply overwrite disk=%q", string(data))
	}
	if svc.scanFileWatcher() {
		t.Fatal("apply overwrite save did not refresh baseline")
	}

	// Same-process save-as updates the baseline to the new path and does not
	// flag; a later external change to the new path does flag.
	if r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit3","op":"apply","event":["type","Z"],"base_seq":`+jsonIntString(svc.seq)+`}`); r["ok"] != true {
		t.Fatalf("edit3 failed: %v", r)
	}
	if r = saveAsCall(t, svc, ioc, `{"v":1,"id":"saveas","op":"save-as","path":"b.txt","base_seq":`+jsonIntString(svc.seq)+`}`); r["ok"] != true {
		t.Fatalf("save-as failed: %v", r)
	}
	if svc.scanFileWatcher() {
		t.Fatal("save-as flagged modified_on_disk")
	}
	if curBuf(svc.core).Name != "b.txt" || len(svc.fileBaselines) != 1 {
		t.Fatalf("save-as baseline/name mismatch: name=%q baselines=%d",
			curBuf(svc.core).Name, len(svc.fileBaselines))
	}
	writeWatchFile(t, work, "a.txt", "old path ignored\n")
	if svc.scanFileWatcher() {
		t.Fatal("watcher still tracked old save-as path")
	}
	writeWatchFile(t, work, "b.txt", "new path changed\n")
	if !svc.scanFileWatcher() {
		t.Fatal("watcher did not track new save-as path")
	}

	// Invalid overwrite type is rejected as invalid_request without mutation.
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"bad-ov","op":"save","overwrite":"yes","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "invalid_request" || svc.seq != seq {
		t.Fatalf("bad overwrite response = %v seq=%d", r, svc.seq)
	}
}

func TestFileWatchDeletedRecreatedRevertAndMultipleBuffers(t *testing.T) {
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	svc, ioc := newSaveAsService(t, work, "edit", false)
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}

	// Deleted file flags; revert reloads external bytes and clears; own
	// revert does not flag.
	if err := os.Remove(filepath.Join(work, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if !svc.scanFileWatcher() {
		t.Fatal("deleted file did not flag")
	}
	ae := activeEditable(t, viewRequest(t, svc, ioc))
	if ae["modified_on_disk"] != true {
		t.Fatalf("deleted file surface = %v", ae)
	}
	// Missing target on save is treated as new file (safe recreate) without
	// requiring overwrite; baseline refresh clears the flag.
	seq := svc.seq
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"recreate-save","op":"save","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("save after external deletion failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "alpha\n" {
		t.Fatalf("recreated disk=%q", string(data))
	}
	if curBuf(svc.core).modifiedOnDisk || svc.scanFileWatcher() {
		t.Fatal("recreate save did not clear/refresh baseline")
	}

	// Recreated externally with different content flags; revert reloads and
	// clears the indicator.
	writeWatchFile(t, work, "a.txt", "recreated-long\n")
	if !svc.scanFileWatcher() {
		t.Fatal("recreated external file did not flag")
	}
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || bufferOf(r)["text"] != "recreated-long\n" {
		t.Fatalf("revert failed: %v", r)
	}
	if curBuf(svc.core).modifiedOnDisk {
		t.Fatal("revert did not clear modified_on_disk")
	}
	if svc.scanFileWatcher() {
		t.Fatal("revert baseline was not refreshed")
	}
	ae = surfaceNamed(t, viewRequest(t, svc, ioc), "a.txt")
	if ae["modified_on_disk"] != nil {
		t.Fatalf("revert surface still flagged: %v", ae)
	}

	// Dirty revert after external change also reloads and clears.
	if r = saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","LOCAL"],"base_seq":`+jsonIntString(svc.seq)+`}`); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	writeWatchFile(t, work, "a.txt", "disk-new\n")
	if !svc.scanFileWatcher() {
		t.Fatal("dirty external change did not flag")
	}
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"rv-dirty","op":"revert-buffer","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || r["discarded_modified"] != true || bufferOf(r)["text"] != "disk-new\n" {
		t.Fatalf("dirty revert failed: %v", r)
	}
	if curBuf(svc.core).modifiedOnDisk || curBuf(svc.core).Modified {
		t.Fatal("dirty revert left flags set")
	}

	// Multiple buffers for the same path are all flagged (stat once, shared
	// path) and both surfaces/domain entries carry the metadata.
	second := createBuffer(svc.core, "a.txt", "disk-new\n")
	if second == nil {
		t.Fatal("failed to create duplicate-path buffer")
	}
	svc.vm.syncEditableViews(svc.core, false)
	if svc.scanFileWatcher() {
		t.Fatal("fresh duplicate path flagged unexpectedly")
	}
	writeWatchFile(t, work, "a.txt", "both-changed\n")
	if !svc.scanFileWatcher() {
		t.Fatal("shared-path external change did not flag")
	}
	v := viewRequest(t, svc, ioc)
	views, _ := v["views"].([]any)
	flagged := 0
	for _, raw := range views {
		item, _ := raw.(map[string]any)
		if item != nil && item["kind"] == "editable" && item["modified_on_disk"] == true {
			flagged++
		}
	}
	if flagged != 2 {
		t.Fatalf("flagged editable surfaces = %d, want 2", flagged)
	}
	files := domainFilesOf(v)
	if len(files) != 2 || files[0]["modified_on_disk"] != true || files[1]["modified_on_disk"] != true {
		t.Fatalf("domain files for shared path = %v", files)
	}
}

func TestFileWatchDisabledScopeAndRestore(t *testing.T) {
	work := t.TempDir()
	writeWatchFile(t, work, "a.txt", "alpha\n")
	writeWatchFile(t, work, "unopened.txt", "one\n")
	svc, ioc := newSaveAsService(t, work, "command", false)
	svc.fileWatchIntervalMs = 0
	if svc.fileWatchEnabled() {
		t.Fatal("interval 0 reported enabled")
	}
	if startFileWatchTicker(0) != nil {
		t.Fatal("interval 0 started a ticker")
	}
	status := svc.fileWatchStatus()
	if status["enabled"] != false || status["interval_ms"] != 0 {
		t.Fatalf("disabled status = %v", status)
	}
	// Bounded/open-buffer scope: unopened file changes are not watched and the
	// watcher does not recurse.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	writeWatchFile(t, work, "unopened.txt", "two-longer\n")
	if svc.scanFileWatcher() {
		t.Fatal("watcher reacted to an unopened file")
	}
	if len(svc.fileBaselines) != 1 {
		t.Fatalf("watched baselines = %d, want 1", len(svc.fileBaselines))
	}
	// Scratch/non-file buffers are not tracked and trigger no disk work.
	svcNoFile, _ := newSaveAsService(t, work, "edit", false)
	scratch := createBuffer(svcNoFile.core, "*scratch*", "tmp\n")
	svcNoFile.core.Current = findBuffer(svcNoFile.core, "*scratch*")
	if scratch == nil {
		t.Fatal("scratch create failed")
	}
	if svcNoFile.scanFileWatcher() || len(svcNoFile.fileBaselines) != 0 {
		t.Fatal("scratch-only service tracked/watched files")
	}

	// Restore does not persist baselines/modified_on_disk and re-stats after
	// load. A modified restore buffer keeps its text and gets a current-disk
	// baseline so save is safe when the disk was unchanged.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","X"],"base_seq":`+jsonIntString(svc.seq)+`}`); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	writeWatchFile(t, work, "a.txt", "external-long\n")
	if !svc.scanFileWatcher() {
		t.Fatal("external change did not flag before restore")
	}
	rf := svc.buildRestoreFile()
	data, err := encodeRestoreFile(rf)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "modified_on_disk") {
		t.Fatal("restore file persisted modified_on_disk metadata")
	}
	svc2, ioc2 := newSaveAsService(t, work, "command", false)
	if err := svc2.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	if len(svc2.fileBaselines) != 1 {
		t.Fatalf("restore did not recompute baseline: %d", len(svc2.fileBaselines))
	}
	if curBuf(svc2.core).modifiedOnDisk || svc2.scanFileWatcher() {
		t.Fatal("restore carried stale modified_on_disk")
	}
	// Restored modified text is preserved; saving with unchanged disk succeeds.
	if curBuf(svc2.core).Text != "Xalpha\n" {
		t.Fatalf("restored modified text=%q", curBuf(svc2.core).Text)
	}
	seq := svc2.seq
	r := saveAsCall(t, svc2, ioc2, `{"v":1,"id":"save-restored","op":"save","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true {
		t.Fatalf("save restored modified buffer failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "Xalpha\n" {
		t.Fatalf("restored save disk=%q", string(data))
	}
	// Old restore files without any runtime fields still load (schema v1).
	raw := map[string]any{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"modified_on_disk", "file_baseline", "file_watch"} {
		delete(raw, k)
	}
	oldData, _ := json.Marshal(raw)
	svc3, _ := newSaveAsService(t, work, "command", false)
	if err := svc3.loadRestoreBytes(oldData); err != nil {
		t.Fatalf("old restore file load failed: %v", err)
	}
	if len(svc3.fileBaselines) != 1 {
		t.Fatalf("old restore recompute baselines = %d", len(svc3.fileBaselines))
	}
	writeWatchFile(t, work, "a.txt", "after-restore-change\n")
	if !svc3.scanFileWatcher() {
		t.Fatal("watcher did not detect change after restore")
	}
}

func TestFileWatchKeepsCanonicalContractsAndSymlinkConfinement(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	writeWatchFile(t, work, "a.txt", "alpha\n")
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"),
		[]byte("OUTSIDE-SECRET\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newSaveAsService(t, work, "edit", false)
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"open","op":"open-file","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	stateBefore := sxAstToText(buildState(svc.core))
	frameBefore := sxAstToText(buildFrame(svc.core))
	writeWatchFile(t, work, "a.txt", "external-canonical-check\n")
	if !svc.scanFileWatcher() {
		t.Fatal("external change did not flag")
	}
	if got := sxAstToText(buildState(svc.core)); got != stateBefore {
		t.Fatalf("canonical .state changed on runtime modified_on_disk:\n%s\n---\n%s",
			stateBefore, got)
	}
	if got := sxAstToText(buildFrame(svc.core)); got != frameBefore {
		t.Fatalf("canonical .frame changed on runtime modified_on_disk:\n%s\n---\n%s",
			frameBefore, got)
	}
	// Confinement stays intact: swapping the open path to an escaping symlink
	// must reject save (not report only a conflict) and leave outside bytes
	// and the buffer untouched.
	if r := saveAsCall(t, svc, ioc, `{"v":1,"id":"edit","op":"apply","event":["type","LOCAL"],"base_seq":`+jsonIntString(svc.seq)+`}`); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	if err := os.Remove(filepath.Join(work, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"),
		filepath.Join(work, "a.txt")); err != nil {
		t.Fatal(err)
	}
	seq := svc.seq
	r := saveAsCall(t, svc, ioc, `{"v":1,"id":"save-swap","op":"save","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "file_changed_on_disk" || svc.seq != seq {
		t.Fatalf("symlink swap save conflict response = %v seq=%d", r, svc.seq)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "OUTSIDE-SECRET\n" {
		t.Fatal("conflicted symlink swap save modified outside target")
	}
	// Explicit overwrite follows the OS symlink and atomically updates its target.
	seq = svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"save-swap-overwrite","op":"save","overwrite":true,"base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != true || svc.seq != seq+1 {
		t.Fatalf("overwrite symlink save response = %v seq=%d", r, svc.seq)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "LOCALalpha\n" {
		t.Fatal("overwrite save through symlink did not update target")
	}
	if li, err := os.Lstat(filepath.Join(work, "a.txt")); err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("a.txt symlink was replaced instead of followed: %v err=%v", li, err)
	}
	if b := curBuf(svc.core); b.Modified != false {
		t.Fatalf("successful save left buffer modified: %v", b.Modified)
	}
}
