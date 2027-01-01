package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newRestoreAuditService(t *testing.T, work, role, contextID string, restorePath string, cfg *ProfileConfig) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, contextID, role, 8)
	svc.restorePath = restorePath
	svc.profileConfig = cfg
	t.Cleanup(func() { svc.closeAsync() })
	hello := map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	}
	line, _ := json.Marshal(hello)
	svc.handleLine(string(line))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func restoreAuditReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	base := map[string]any{"v": 1, "id": "req", "source": "agent", "actor": "restore-test"}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	return ioc.lastResponse(t)
}

func saveRestoreAudit(t *testing.T, svc *contextService, ioc *revealCaptureIO, path string) []byte {
	t.Helper()
	r := restoreAuditReq(t, svc, ioc, map[string]any{"id": "save", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save failed: %v", r)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertRestoreNoSecret(t *testing.T, payload []byte, secrets []string, label string) {
	t.Helper()
	text := string(payload)
	for _, secret := range secrets {
		if secret != "" && strings.Contains(text, secret) {
			t.Fatalf("%s leaked %q", label, secret)
		}
	}
}

func TestRestoreEditableSaveAsRevertRoundtripAndUndoConstraints(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	oldPath := filepath.Join(work, "a.txt")
	if err := os.WriteFile(oldPath, []byte("one\ntwo\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-editable", restorePath, nil)
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "a.txt"}); r["ok"] != true {
		t.Fatalf("open-file failed: %v", r)
	}
	// Modify, set a non-default point/mark/undo stack, then save-as to a new
	// workspace path; the buffer path/title/domain should follow the rename.
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"type", "X"}}); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-point", "4"}}); r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-mark"}}); r["ok"] != true {
		t.Fatalf("set-mark failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-point", "7"}}); r["ok"] != true {
		t.Fatalf("set-point 7 failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"id": "save-as", "op": "save-as", "path": "saved.txt"}); r["ok"] != true {
		t.Fatalf("save-as failed: %v", r)
	}
	// Make the renamed path modified again and set distinct mark/point values.
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"type", "Y"}}); r["ok"] != true {
		t.Fatalf("post-rename edit failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-point", "2"}}); r["ok"] != true {
		t.Fatalf("set-point 2 failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-point", "6"}}); r["ok"] != true {
		t.Fatalf("set-point 6 failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "mark-exchange"}}); r["ok"] != true {
		t.Fatalf("mark-exchange failed: %v", r)
	}
	wantBuf := curBuf(svc.core)
	if wantBuf.Name != "saved.txt" || wantBuf.Modified == false || len(wantBuf.Undo) == 0 ||
		wantBuf.HasMark == false || wantBuf.Point == 0 || wantBuf.Mark == 0 {
		t.Fatalf("setup buffer state mismatch: %+v", wantBuf)
	}
	wantPoint, wantMark, wantText := wantBuf.Point, wantBuf.Mark, wantBuf.Text
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	saved := string(data)
	// The old path must not remain as a buffer entry; undo/redo are not
	// approved restore fields and must never be present in the schema.
	if strings.Contains(saved, `"name": "a.txt"`) {
		t.Fatalf("restore retained old save-as path: %s", saved)
	}
	for _, forbidden := range []string{`"undo"`, `"redo"`, `"kill_ring"`, `"clipboard"`} {
		if strings.Contains(saved, forbidden) {
			t.Fatalf("restore leaked transient field %s: %s", forbidden, saved)
		}
	}
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	if len(rf.Buffers) != 1 || rf.Buffers[0].Name != "saved.txt" ||
		rf.Buffers[0].Modified == false || rf.Buffers[0].Text == nil ||
		*rf.Buffers[0].Text != wantText || rf.Buffers[0].Point != wantPoint ||
		rf.Buffers[0].Mark == nil || *rf.Buffers[0].Mark != wantMark {
		t.Fatalf("restore buffer schema mismatch: %+v", rf.Buffers)
	}
	if len(rf.Domain.Files) != 1 || rf.Domain.Files[0].Path != "saved.txt" ||
		rf.Domain.Files[0].Modified == false || rf.Domain.Files[0].Editable == false {
		t.Fatalf("restore domain file did not track save-as: %+v", rf.Domain.Files)
	}

	restored, rio := newRestoreAuditService(t, work, "command", "ctx-restore-editable", restorePath, nil)
	if loaded, err := restored.loadRestoreIfExists(restorePath); err != nil || loaded == false {
		t.Fatalf("restore load failed: loaded=%v err=%v", loaded, err)
	}
	rb := curBuf(restored.core)
	if rb == nil || rb.Name != "saved.txt" || rb.Text != wantText ||
		rb.Modified == false || rb.Point != wantPoint || rb.HasMark == false ||
		rb.Mark != wantMark || len(rb.Undo) != 0 || len(rb.Redo) != 0 {
		t.Fatalf("restored buffer mismatch: %+v", rb)
	}
	if len(restored.core.Buffers) != 1 || restored.vm.byBufferID[rb.ID] == nil ||
		restored.vm.byBufferID[rb.ID].Title != "saved.txt" {
		t.Fatalf("restored view/title mismatch")
	}
	// Re-saving the normalized restore is deterministic and keeps the new path.
	data2 := saveRestoreAudit(t, restored, rio, restorePath)
	if string(data2) != string(data) {
		t.Fatalf("restored save-as roundtrip is not byte-identical")
	}

	// Revert-buffer reloads disk truth; a later restore also uses the current
	// workspace file for an unmodified buffer.
	disk := "reverted\ncontent\n"
	if err := os.WriteFile(filepath.Join(work, "saved.txt"), []byte(disk), 0666); err != nil {
		t.Fatal(err)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"id": "revert", "op": "revert-buffer"}); r["ok"] != true {
		t.Fatalf("revert-buffer failed: %v", r)
	}
	reverted := curBuf(svc.core)
	if reverted.Modified || len(reverted.Undo) != 0 || reverted.Text != disk {
		t.Fatalf("reverted buffer state mismatch: %+v", reverted)
	}
	saveRestoreAudit(t, svc, ioc, restorePath)
	newer := "newer-on-disk\n"
	if err := os.WriteFile(filepath.Join(work, "saved.txt"), []byte(newer), 0666); err != nil {
		t.Fatal(err)
	}
	restored2, _ := newRestoreAuditService(t, work, "command", "ctx-restore-editable", restorePath, nil)
	if _, err := restored2.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("reverted restore load failed: %v", err)
	}
	rb2 := curBuf(restored2.core)
	if rb2 == nil || rb2.Name != "saved.txt" || rb2.Text != newer || rb2.Modified {
		t.Fatalf("reverted restore did not use disk truth: %+v", rb2)
	}
}

func TestRestoreKillRingClipboardNotPersistedOrLeaked(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	region := "TOPSECRET-REGION-DATA"
	if err := os.WriteFile(filepath.Join(work, "secret.txt"), []byte(region+"\nsecond\n"), 0666); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRICH_RESTORE_AUDIT_SECRET", "ENV-RESTORE-SECRET-XYZ")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-clip", restorePath, nil)
	svc.authToken = "RESTORE-AUTH-TOKEN-XYZ"
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "secret.txt"}); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-mark"}}); r["ok"] != true {
		t.Fatalf("set-mark failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "set-point", fmt.Sprint(len(region))}}); r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"key", "C-w"}}); r["ok"] != true {
		t.Fatalf("cut region failed: %v", r)
	}
	if len(svc.core.KillRing) == 0 || svc.core.KillRing[0] != region {
		t.Fatalf("setup kill ring mismatch: %#v", svc.core.KillRing)
	}
	if strings.Contains(curBuf(svc.core).Text, region) {
		t.Fatalf("cut did not remove region from buffer: %q", curBuf(svc.core).Text)
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	assertRestoreNoSecret(t, data, []string{region, svc.authToken, "ENV-RESTORE-SECRET-XYZ"}, "restore file")
	if strings.Contains(string(data), "kill_ring") || strings.Contains(string(data), "clipboard") {
		t.Fatalf("restore file contains transient clipboard keys: %s", string(data))
	}
	// Loading on an existing service must clear any prior in-memory kill ring.
	if svc.core.killRingAdd(region, false) == false {
		t.Fatal("failed to seed kill ring")
	}
	svc.core.LastKillLine = true
	svc.core.LastYank = true
	if err := svc.loadRestoreBytes(data); err != nil {
		t.Fatalf("reload restore failed: %v", err)
	}
	if len(svc.core.KillRing) != 0 || svc.core.KillRingBytes != 0 ||
		svc.core.LastKillLine || svc.core.LastYank {
		t.Fatalf("restore load retained transient kill-ring state: ring=%#v bytes=%d lastKill=%v lastYank=%v",
			svc.core.KillRing, svc.core.KillRingBytes, svc.core.LastKillLine, svc.core.LastYank)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"command", "yank"}}); r["ok"] != true {
		t.Fatalf("yank after restore failed: %v", r)
	}
	if strings.Contains(curBuf(svc.core).Text, region) {
		t.Fatalf("restored yank leaked prior kill-ring text: %q", curBuf(svc.core).Text)
	}
	state := sxAstToText(buildState(svc.core))
	if strings.Contains(state, region) || strings.Contains(state, svc.authToken) {
		t.Fatalf("restored canonical state leaked transient secret")
	}
}

func TestRestoreProfileConfigNotPersisted(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	rootDir := filepath.Join(base, "profile-root")
	if err := os.MkdirAll(rootDir, 0755); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(base, "work")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{
		"schema":"trich-init/v1",
		"profile":"PROFILE-NAME-SECRET",
		"init_file":%q,
		"options":{"SecretOption":"PROFILE-OPTION-SECRET","Nested":{"value":"PROFILE-NESTED-SECRET"}},
		"commands":[{"name":"CmdSecret","kind":"go","key":"C-z","description":"PROFILE-DESC-SECRET","path":%q,"resolved_path":%q}],
		"bindings":[{"key":"C-z","command":"CmdSecret"}],
		"places":[{"name":"PlaceSecret","path":%q,"resolved_path":%q}],
		"roots":[%q]
	}`, filepath.Join(base, "init.json"), rootDir, rootDir, rootDir, rootDir, rootDir)
	cfg, err := parseProfileConfig([]byte(body))
	if err != nil {
		t.Fatalf("parseProfileConfig: %v", err)
	}
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-profile", restorePath, cfg)
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "a.txt"}); r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"type", "X"}}); r["ok"] != true {
		t.Fatalf("edit failed: %v", r)
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	forbidden := []string{
		"PROFILE-NAME-SECRET", "PROFILE-OPTION-SECRET", "SecretOption",
		"PROFILE-NESTED-SECRET", "PROFILE-DESC-SECRET", "CmdSecret",
		"PlaceSecret", "init.json", rootDir, base,
	}
	assertRestoreNoSecret(t, data, forbidden, "restore file")
	var top map[string]any
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"profile", "profile_config", "options", "commands", "bindings", "places", "roots", "init_file"} {
		if _, exists := top[key]; exists {
			t.Fatalf("restore file persisted profile config field %q", key)
		}
	}
	// Loading does not inject the saved service's profile config into a fresh
	// service; its runtime profile config remains authoritative (none here).
	fresh, _ := newRestoreAuditService(t, work, "command", "ctx-restore-profile", "", nil)
	if _, err := fresh.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("profile restore load failed: %v", err)
	}
	if fresh.profileConfig != nil || fresh.profileRootsActive() {
		t.Fatalf("restore load injected profile config")
	}
}

func TestRestoreProfileDirPathsWithinRoots(t *testing.T) {
	t.Parallel()
	t.Skip("superseded by per-buffer absolute cwd restore model")
	base := t.TempDir()
	outer := filepath.Join(base, "outer")
	inner := filepath.Join(outer, "inner")
	work := filepath.Join(inner, "work")
	sibling := filepath.Join(inner, "sibling")
	for _, d := range []string{work, sibling} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	cfg := profileTestConfig(t, outer, inner)
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-profile-dir", restorePath, cfg)
	r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	r = restoreAuditReq(t, svc, ioc, map[string]any{"op": "dir", "view": viewID, "action": "up"})
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("dir up to profile root failed: %v", r)
	}
	r = restoreAuditReq(t, svc, ioc, map[string]any{"op": "dir", "view": viewID, "action": "mark", "path": "sibling"})
	if r["ok"] != true {
		t.Fatalf("dir profile mark failed: %v", r)
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	var listing *restoreListing
	for _, rv := range saved.Views {
		if rv.Kind == viewKindListing {
			listing = rv.Listing
		}
	}
	if listing == nil || listing.Path != ".." || len(listing.Marks) != 1 || listing.Marks[0] != "../sibling" {
		t.Fatalf("profile listing restore state mismatch: %+v", listing)
	}
	assertRestoreNoSecret(t, data, []string{base, outer, inner, work, sibling}, "profile restore file")
	// Without the runtime profile config the same restore file salvages the
	// invalid leading-.. listing view (drop/quarantine, never escape).
	noProfile, _ := newRestoreAuditService(t, work, "command", "ctx-restore-profile-dir", "", nil)
	if err := noProfile.loadRestoreBytes(data); err != nil {
		t.Fatalf("profile-relative Dir restore without profile roots failed: %v", err)
	}
	if noProfile.vm.byID[viewID] != nil {
		t.Fatal("profile-relative Dir view accepted without profile roots")
	}
	if noProfile.restoreSalvage.ViewsSkipped == 0 {
		t.Fatal("profile-relative Dir skip missing salvage diagnostic")
	}
	// With the same runtime profile config the listing path/marks restore and
	// parent navigation stops at the configured root boundary.
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-restore-profile-dir", "", cfg)
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("profile Dir restore failed: %v", err)
	}
	rec := restored.vm.byID[viewID]
	if rec == nil || rec.Dir == nil || rec.Dir.Path != ".." ||
		len(rec.Dir.Marks) != 1 || rec.Dir.Marks[0] != "../sibling" ||
		rec.Title != "Dir .." {
		t.Fatalf("restored profile listing mismatch: rec=%+v", rec)
	}
	rows, _ := buildDirSurface(rec.Dir)
	for _, row := range rows {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("restored profile listing synthesized parent row: %+v", rows)
		}
	}
	// Traversal outside configured roots is dropped/skipped on load, never
	// accepted or followed.
	bad := saved
	bad.Views = append([]restoreView(nil), saved.Views...)
	for i := range bad.Views {
		if bad.Views[i].Kind != viewKindListing {
			continue
		}
		cl := *bad.Views[i].Listing
		cl.Path = "../../../outside"
		bad.Views[i].Listing = &cl
	}
	badData, err := json.Marshal(bad)
	if err != nil {
		t.Fatal(err)
	}
	dst, _ := newRestoreAuditService(t, work, "command", "ctx-restore-profile-dir", "", cfg)
	if err := dst.loadRestoreBytes(badData); err != nil {
		t.Fatalf("profile listing path escape salvage failed: %v", err)
	}
	if dst.vm.byID[viewID] != nil {
		t.Fatal("profile listing path escaping configured roots accepted")
	}
	if dst.restoreSalvage.ViewsSkipped == 0 ||
		strings.Contains(dst.restoreSalvage.summaryLine(), base) {
		t.Fatalf("profile listing escape salvage diagnostic mismatch: %s",
			dst.restoreSalvage.summaryLine())
	}
}

func TestRestoreShellCompileOutputRunningCompletedAndSecrets(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte("package main\n"), 0666); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRICH_RESTORE_SHELL_SECRET", "SHELL-ENV-SECRET-XYZ")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-shell", restorePath, nil)
	svc.authToken = "SHELL-AUTH-TOKEN-XYZ"
	compileID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "compile",
		"command": `printf 'main.go:2:3: error: DIAG-SECRET-XYZ\n'; printf 'OUT-SECRET-XYZ\n'`,
	})
	compileOut := waitShellDone(t, svc, compileID)
	if len(compileOut.Diagnostics) != 1 || !strings.Contains(strings.Join(compileOut.linesCopy(), "\n"), "OUT-SECRET-XYZ") {
		t.Fatalf("compile setup mismatch: diag=%+v lines=%#v", compileOut.Diagnostics, compileOut.linesCopy())
	}
	runningID, _ := shellRun(t, svc, ioc, map[string]any{
		"op": "shell-run", "surface": "shell",
		"command": `sleep 5 # RUNNING-CMD-SECRET-XYZ`,
	})
	runningRec := shellOutputView(t, svc, runningID)
	if runningRec.Output.Running == false {
		t.Fatalf("expected running shell view for restore-save")
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	forbidden := []string{
		"DIAG-SECRET-XYZ", "OUT-SECRET-XYZ", "RUNNING-CMD-SECRET-XYZ",
		"main.go:2:3", "printf", "sleep 5",
		"SHELL-AUTH-TOKEN-XYZ", "SHELL-ENV-SECRET-XYZ",
	}
	assertRestoreNoSecret(t, data, forbidden, "shell restore file")
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, rv := range saved.Views {
		if rv.Kind == viewKindOutput {
			if rv.Buffer != "" || rv.External != nil || rv.Listing != nil {
				t.Fatalf("restore output view persisted extra state: %+v", rv)
			}
			seen[rv.ID] = rv.Title
		}
	}
	if seen[compileID] != "Compile" || seen[runningID] != "Shell" {
		t.Fatalf("restore output titles not generic: %#v", seen)
	}
	for _, tab := range saved.Layout.Tabs {
		if tab.View == compileID && tab.Title != "Compile" {
			t.Fatalf("layout tab leaked compile title: %+v", tab)
		}
		if tab.View == runningID && tab.Title != "Shell" {
			t.Fatalf("layout tab leaked shell title: %+v", tab)
		}
	}
	// Stop the running command before restarting/loading.
	svc.closeAsync()
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-restore-shell", "", nil)
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("shell restore load failed: %v", err)
	}
	for _, id := range []string{compileID, runningID} {
		rec := shellOutputView(t, restored, id)
		wantTitle := "Shell"
		if id == compileID {
			wantTitle = "Compile"
		}
		if rec.Title != wantTitle || rec.Output.Restored == false ||
			rec.Output.Status != shellStatusRestored || rec.Output.Running ||
			rec.Output.Command != "" || rec.Output.Cwd != "" ||
			rec.Output.ExitCode != nil || rec.Output.OutputBytes != 0 ||
			rec.Output.Truncated || rec.Output.Error != "" ||
			len(rec.Output.Diagnostics) != 0 || rec.Output.DiagnosticCount != 0 ||
			rec.Output.DiagnosticIndex != -1 ||
			strings.Join(rec.Output.linesCopy(), "\n") != "" {
			t.Fatalf("restored output state mismatch for %s: %+v", id, rec.Output)
		}
		rerun := restoreAuditReq(t, restored, rio, map[string]any{
			"id": "rerun", "op": "shell-run", "action": "rerun", "view": id,
		})
		if rerun["ok"] != false || rerun["code"] != "invalid_request" {
			t.Fatalf("restored output rerun not rejected: %v", rerun)
		}
		errNav := restoreAuditReq(t, restored, rio, map[string]any{
			"id": "errnav", "op": "shell-error", "action": "next", "view": id,
		})
		if errNav["ok"] != true || errNav["status"] != "no_errors" {
			t.Fatalf("restored output shell-error mismatch: %v", errNav)
		}
	}
	// A malicious/legacy output view title carrying command/secret text is
	// normalized to the generic placeholder on load and never resaved.
	var hacked restoreFile
	if err := json.Unmarshal(data, &hacked); err != nil {
		t.Fatal(err)
	}
	for i := range hacked.Views {
		if hacked.Views[i].ID == runningID {
			hacked.Views[i].Title = "Shell: LEGACY-CMD-SECRET"
		}
	}
	hackedData, _ := json.Marshal(hacked)
	legacy, _ := newRestoreAuditService(t, work, "command", "ctx-restore-shell", "", nil)
	if err := legacy.loadRestoreBytes(hackedData); err != nil {
		t.Fatalf("legacy titled output restore load failed: %v", err)
	}
	if rec := shellOutputView(t, legacy, runningID); rec.Title != "Shell" {
		t.Fatalf("malicious output title not normalized: %q", rec.Title)
	}
	for _, field := range []string{"buffer", "external", "listing"} {
		var bad restoreFile
		if err := json.Unmarshal(data, &bad); err != nil {
			t.Fatal(err)
		}
		for i := range bad.Views {
			if bad.Views[i].ID != runningID {
				continue
			}
			switch field {
			case "buffer":
				bad.Views[i].Buffer = "main.go"
			case "external":
				bad.Views[i].External = &restoreExternal{SessionID: "ses_x"}
			case "listing":
				bad.Views[i].Listing = &restoreListing{Path: "."}
			}
		}
		badData, _ := json.Marshal(bad)
		dst, _ := newRestoreAuditService(t, work, "command", "ctx-restore-shell", "", nil)
		if err := dst.loadRestoreBytes(badData); err != nil {
			t.Fatalf("malformed output view with %s field aborted restore: %v", field, err)
		}
		if dst.vm.byID[runningID] != nil {
			t.Fatalf("output view with %s field accepted", field)
		}
		if dst.restoreSalvage.ViewsSkipped == 0 {
			t.Fatalf("output view with %s field missing salvage diagnostic", field)
		}
	}
}

func TestRestoreContainerMountExtrasPrivacyAndValidation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-mounts", restorePath, nil)
	adapterID := dynamicAdapterID("buf-one")
	svc.containers["buf-one"] = &containerBuffer{
		BufferID: "buf-one", WorkRel: "sub",
		WorkAbs:      filepath.Join(work, "sub"),
		MountRefs:    []string{"l:alpha", "h:beta"},
		Mounts:       []containerMount{{Path: "/host/secret/mount", Ro: 1}},
		ContainerRef: "buffer:buf-one",
		Secrets:      []string{"CONTAINER-SECRET-XYZ", "opencode:CONTAINER-SECRET-XYZ"},
		WorkspaceID:  "ctx-restore-mounts",
		Container:    "trich-secret-container",
		ContainerID:  "cid-secret",
	}
	rec := svc.vm.newView(viewKindExternal, "code-session", "Code: x")
	ext := newExternalViewState(rec.ID, "ses_mount", "", "main", "main", "Mount Session", "build")
	ext.BufferID = "buf-one"
	ext.adapterRef = adapterID
	ext.Adapter = "opencode-buf-one"
	ext.AdapterID = adapterID
	ext.bufferWork = "sub"
	ext.mountRefs = []string{"l:alpha", "h:beta"}
	ext.ContainerRef = "buffer:buf-one"
	ext.Status = "idle"
	rec.External = ext
	svc.vm.registerExternal(adapterID, "ses_mount", rec)
	svc.vm.installViewInActivePane(svc.core, rec.ID, true)
	svc.vm.focus = rec.ID
	svc.vm.syncActiveTab()
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	forbidden := []string{
		"CONTAINER-SECRET-XYZ", "trich-secret-container", "cid-secret",
		"/host/secret/mount", work, "opencode:CONTAINER-SECRET-XYZ",
	}
	assertRestoreNoSecret(t, data, forbidden, "container/mount restore file")
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	var got *restoreExternal
	for _, rv := range saved.Views {
		if rv.ID == rec.ID {
			got = rv.External
		}
	}
	if got == nil || got.BufferID != "buf-one" || got.BufferWork != "sub" ||
		strings.Join(got.MountRefs, ",") != "l:alpha,h:beta" ||
		got.ContainerRef != "buffer:buf-one" || got.AdapterID != adapterID {
		t.Fatalf("container/mount restore refs mismatch: %+v", got)
	}
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-restore-mounts", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("container/mount restore load failed: %v", err)
	}
	rrec := restored.vm.byID[rec.ID]
	if rrec == nil || rrec.External == nil || rrec.External.BufferID != "buf-one" ||
		rrec.External.bufferWork != "sub" ||
		strings.Join(rrec.External.mountRefs, ",") != "l:alpha,h:beta" ||
		rrec.External.ContainerRef != "buffer:buf-one" || rrec.External.restoreError != "" {
		t.Fatalf("restored container/mount state mismatch: %+v", rrec)
	}
	for _, mutate := range []func(*restoreExternal){
		func(e *restoreExternal) { e.MountRefs = []string{"/etc/passwd"} },
		func(e *restoreExternal) { e.MountRefs = []string{"l:../escape"} },
		func(e *restoreExternal) { e.BufferWork = "../outside" },
	} {
		var bad restoreFile
		if err := json.Unmarshal(data, &bad); err != nil {
			t.Fatal(err)
		}
		for i := range bad.Views {
			if bad.Views[i].ID == rec.ID {
				mutate(bad.Views[i].External)
			}
		}
		badData, _ := json.Marshal(bad)
		dst, _ := newRestoreAuditService(t, work, "command", "ctx-restore-mounts", "", nil)
		if err := dst.loadRestoreBytes(badData); err != nil {
			t.Fatalf("unsafe container/mount restore extras aborted restore: %v", err)
		}
		if dst.vm.byID[rec.ID] != nil {
			t.Fatalf("unsafe container/mount restore extras accepted")
		}
		if dst.restoreSalvage.ViewsSkipped == 0 ||
			strings.Contains(dst.restoreSalvage.summaryLine(), "/etc/passwd") ||
			strings.Contains(dst.restoreSalvage.summaryLine(), "../outside") ||
			strings.Contains(dst.restoreSalvage.summaryLine(), "/tmp/abs") {
			t.Fatalf("container/mount salvage diagnostic mismatch: %s",
				dst.restoreSalvage.summaryLine())
		}
	}
}

func TestRestoreRelativeDotDotBufferPathFromCwdModel(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	raw := `{
		"schema":"trich-restore","version":1,"context_id":"ctx-restore-relbuf","seq":1,
		"size":{"cols":80,"rows":24},
		"current_buffer":"../outside/note.txt",
		"buffers":[{"name":"../outside/note.txt","point":2,"modified":true,"text":"hi\n"}],
		"views":[
			{"id":"view-0","kind":"editable","surface":"document","title":"../outside/note.txt","buffer":"../outside/note.txt"}
		],
		"layout":{"active_pane":"pane-0","focus":"view-0",
			"active_tab":"tab-0","active_tab_index":0,
			"tabs":[{"id":"tab-0","view":"view-0","title":"../outside/note.txt","kind":"editable","active_pane":"pane-0","focus":"view-0",
				"root":{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0}}],
			"root":{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0}},
		"ring":["view-0"]
	}`
	svc, _ := newRestoreAuditService(t, work, "command", "ctx-restore-relbuf", filepath.Join(t.TempDir(), "restore.json"), nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("relative .. editable buffer restore failed: %v", err)
	}
	b := curBuf(svc.core)
	if b == nil || b.Name != "../outside/note.txt" || !b.Modified || b.Text != "hi\n" ||
		len(svc.restoreSalvage.Reasons) != 0 {
		t.Fatalf("relative .. editable buffer mismatch: buf=%+v salvage=%+v", b, svc.restoreSalvage)
	}
	if svc.vm.byID["view-0"] == nil {
		t.Fatalf("relative .. editable view missing")
	}
}

func TestRestoreOldSchemaCompatibilityAndTransactionalIsolation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "old.txt"), []byte("old-disk\n"), 0666); err != nil {
		t.Fatal(err)
	}
	// Pre-domain/ring minimal v1 restore file still loads and resaves in the
	// canonical v1 shape.
	old := `{
		"schema":"trich-restore","version":1,"context_id":"ctx-restore-old","seq":7,
		"size":{"cols":80,"rows":24},
		"buffers":[{"name":"old.txt","point":2,"mark":1,"modified":false,"text":"stale-persisted\n"}],
		"views":[{"id":"view-0","kind":"editable","surface":"document","title":"old.txt","buffer":"old.txt"}],
		"layout":{"active_pane":"pane-0","focus":"view-0",
			"root":{"kind":"pane","id":"pane-0",
				"tabs":[{"view":"view-0","title":"old.txt","kind":"editable"}],
				"active_tab":"view-0","history":["view-0"],"history_index":0}}
	}`
	oldSvc, oldIO := newRestoreAuditService(t, work, "command", "ctx-restore-old", filepath.Join(t.TempDir(), "restore.json"), nil)
	if err := oldSvc.loadRestoreBytes([]byte(old)); err != nil {
		t.Fatalf("old schema restore load failed: %v", err)
	}
	b := curBuf(oldSvc.core)
	if b == nil || b.Name != "old.txt" || b.Text != "old-disk\n" ||
		b.Point != 2 || b.HasMark == false || b.Mark != 1 || b.Modified {
		t.Fatalf("old schema buffer mismatch: %+v", b)
	}
	if oldSvc.seq != 7 || oldSvc.vm.focus != "view-0" ||
		oldSvc.vm.byID["view-0"] == nil {
		t.Fatalf("old schema canonical fields mismatch: seq=%d focus=%q", oldSvc.seq, oldSvc.vm.focus)
	}
	resaved := saveRestoreAudit(t, oldSvc, oldIO, oldSvc.restorePath)
	var canon restoreFile
	if err := json.Unmarshal(resaved, &canon); err != nil {
		t.Fatal(err)
	}
	if canon.Schema != restoreSchemaName || canon.Version != 1 ||
		canon.ContextID != "ctx-restore-old" || canon.Domain.Context.ID != "ctx-restore-old" ||
		canon.Layout.ActivePane != "pane-0" || canon.CurrentBuffer != "old.txt" {
		t.Fatalf("canonical resave mismatch: %+v", canon)
	}

	// Mutating/invalid restore loads must leave an existing live service
	// completely untouched (no partial reset, no token/secret echo).
	if err := os.WriteFile(filepath.Join(work, "keep.txt"), []byte("keep\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-iso", filepath.Join(t.TempDir(), "restore.json"), nil)
	svc.authToken = "RESTORE-ISOLATION-TOKEN-XYZ"
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "keep.txt"}); r["ok"] != true {
		t.Fatalf("keep open failed: %v", r)
	}
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "apply", "event": []any{"type", "EDITED"}}); r["ok"] != true {
		t.Fatalf("keep edit failed: %v", r)
	}
	beforeState := sxAstToText(buildState(svc.core))
	beforeSeq := svc.seq
	beforeView := svc.vm.byID["view-0"]
	beforeBuf := curBuf(svc.core)
	beforeBufText := beforeBuf.Text
	beforeBufPoint := beforeBuf.Point
	beforeBufMark := beforeBuf.Mark
	beforeBufHasMark := beforeBuf.HasMark
	beforeBufModified := beforeBuf.Modified
	beforeBufUndo := len(beforeBuf.Undo)
	beforeBufRedo := len(beforeBuf.Redo)

	badCases := map[string]string{}
	badCases["bad-json"] = `{ not json`
	badCases["wrong-version"] = `{"schema":"trich-restore","version":2,"context_id":"ctx-restore-iso"}`
	badCases["unknown-field"] = `{"schema":"trich-restore","version":1,"context_id":"ctx-restore-iso","kill_ring":["RESTORE-ISOLATION-TOKEN-XYZ"]}`
	badCases["control-buffer-path"] = `{"schema":"trich-restore","version":1,"context_id":"ctx-restore-iso","seq":0,"size":{"cols":80,"rows":24},"buffers":[{"name":"a\u0001b.txt","point":0,"modified":true,"text":"x"}],"views":[],"layout":{"active_pane":"pane-0","root":{"kind":"pane","id":"pane-0"}}}`
	badCases["duplicate-buffer"] = `{"schema":"trich-restore","version":1,"context_id":"ctx-restore-iso","seq":0,"size":{"cols":80,"rows":24},"buffers":[{"name":"a.txt","point":0,"modified":true,"text":"x"},{"name":"a.txt","point":0,"modified":true,"text":"y"}],"views":[],"layout":{"active_pane":"pane-0","root":{"kind":"pane","id":"pane-0"}}}`
	deep := &restoreLayoutNode{Kind: "pane", ID: "pane-0"}
	for i := 0; i < restoreMaxLayoutDepth+5; i++ {
		deep = &restoreLayoutNode{
			Kind: "split", Orientation: "vertical",
			Children: []*restoreLayoutNode{deep, {Kind: "pane", ID: fmt.Sprintf("pane-%d", i+1)}},
		}
	}
	deepFile := restoreFile{
		Schema: restoreSchemaName, Version: 1, ContextID: "ctx-restore-iso",
		Size:    restoreSize{Cols: 80, Rows: 24},
		Buffers: []restoreBuffer{}, Views: []restoreView{},
		Layout: restoreLayout{ActivePane: "pane-0", Root: deep},
	}
	deepBytes, err := json.Marshal(deepFile)
	if err != nil {
		t.Fatal(err)
	}
	badCases["deep-layout"] = string(deepBytes)

	for name, raw := range badCases {
		err := svc.loadRestoreBytes([]byte(raw))
		if err == nil {
			t.Fatalf("invalid restore %s accepted", name)
		}
		if strings.Contains(err.Error(), "RESTORE-ISOLATION-TOKEN-XYZ") {
			t.Fatalf("invalid restore %s error leaked token: %v", name, err)
		}
		if got := sxAstToText(buildState(svc.core)); got != beforeState {
			t.Fatalf("invalid restore %s mutated canonical state", name)
		}
		if svc.seq != beforeSeq {
			t.Fatalf("invalid restore %s mutated seq: %d -> %d", name, beforeSeq, svc.seq)
		}
		if svc.vm.byID["view-0"] != beforeView || curBuf(svc.core) != beforeBuf ||
			beforeBuf.Text != beforeBufText || beforeBuf.Point != beforeBufPoint ||
			beforeBuf.Mark != beforeBufMark || beforeBuf.HasMark != beforeBufHasMark ||
			beforeBuf.Modified != beforeBufModified ||
			len(beforeBuf.Undo) != beforeBufUndo || len(beforeBuf.Redo) != beforeBufRedo {
			t.Fatalf("invalid restore %s mutated live service state", name)
		}
	}
}

func TestRestoreSkippedBinaryRemovedFromRingAndLayout(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "shot.png"), []byte("\x89PNG\r\n\x1a\n\x00\x00binary"), 0666); err != nil {
		t.Fatal(err)
	}
	raw := `{
		"schema":"trich-restore","version":1,"context_id":"ctx-restore-binary-ring","seq":5,
		"size":{"cols":80,"rows":24},
		"current_buffer":"shot.png",
		"buffers":[
			{"name":"a.txt","point":1,"modified":false,"text":"alpha\n"},
			{"name":"shot.png","point":0,"modified":false,"text":"\u0089PNG\r\n\u001a\n\u0000\u0000binary"}
		],
		"views":[
			{"id":"view-0","kind":"editable","surface":"document","title":"a.txt","buffer":"a.txt"},
			{"id":"view-1","kind":"editable","surface":"document","title":"shot.png","buffer":"shot.png"}
		],
		"layout":{"active_pane":"pane-0","focus":"view-1",
			"root":{"kind":"pane","id":"pane-0",
				"tabs":[
					{"view":"view-0","title":"a.txt","kind":"editable"},
					{"view":"view-1","title":"shot.png","kind":"editable"}
				],
				"active_tab":"view-1","history":["view-1","view-0"],"history_index":1}},
		"ring":["view-1","view-0"]
	}`
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-binary-ring", restorePath, nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("restore with skipped binary in ring failed: %v", err)
	}
	if svc.vm.byID["view-1"] != nil {
		t.Fatalf("skipped binary view was restored")
	}
	if got := svc.vm.ring; len(got) != 1 || got[0] != "view-0" {
		t.Fatalf("restore ring after skipped binary = %#v, want [view-0]", got)
	}
	if svc.vm.focus != "view-0" {
		t.Fatalf("restore focus after skipped binary = %q, want view-0", svc.vm.focus)
	}
	if curBuf(svc.core) == nil || curBuf(svc.core).Name != "a.txt" {
		t.Fatalf("restore current buffer after skipped binary = %#v, want a.txt", curBuf(svc.core))
	}
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	var canon restoreFile
	if err := json.Unmarshal(data, &canon); err != nil {
		t.Fatal(err)
	}
	if len(canon.Ring) != 1 || canon.Ring[0] != "view-0" {
		t.Fatalf("canonical resave ring after skipped binary = %#v", canon.Ring)
	}
}

func restoreSavedViewIDs(rf restoreFile) map[string]bool {
	ids := make(map[string]bool, len(rf.Views))
	for _, rv := range rf.Views {
		ids[rv.ID] = true
	}
	return ids
}

func assertRestoreLayoutNodeValid(t *testing.T, rn *restoreLayoutNode, views map[string]bool, label string) {
	t.Helper()
	if rn == nil {
		return
	}
	if rn.Kind == "split" {
		if rn.Orientation != "vertical" && rn.Orientation != "horizontal" {
			t.Fatalf("%s: invalid saved split orientation %q", label, rn.Orientation)
		}
		if len(rn.Children) != 2 {
			t.Fatalf("%s: invalid saved split children %d", label, len(rn.Children))
		}
		for _, c := range rn.Children {
			assertRestoreLayoutNodeValid(t, c, views, label)
		}
		return
	}
	if rn.Kind != "pane" {
		t.Fatalf("%s: invalid saved layout node kind %q", label, rn.Kind)
	}
	if rn.ID == "" {
		t.Fatalf("%s: saved pane missing id", label)
	}
	if rn.View != "" && !views[rn.View] {
		t.Fatalf("%s: saved pane %s dangling view %q", label, rn.ID, rn.View)
	}
	for _, tab := range rn.Tabs {
		if tab.View == "" || !views[tab.View] {
			t.Fatalf("%s: saved pane %s dangling tab view %q", label, rn.ID, tab.View)
		}
	}
	if rn.ActiveTab != "" && !views[rn.ActiveTab] {
		t.Fatalf("%s: saved pane %s dangling active_tab %q", label, rn.ID, rn.ActiveTab)
	}
	for _, h := range rn.History {
		if h == "" || !views[h] {
			t.Fatalf("%s: saved pane %s dangling history view %q", label, rn.ID, h)
		}
	}
	if len(rn.History) > 0 && (rn.HistoryIndex < 0 || rn.HistoryIndex >= len(rn.History)) {
		t.Fatalf("%s: saved pane %s history_index %d out of range", label, rn.ID, rn.HistoryIndex)
	}
}

func validateSavedRestore(t *testing.T, data []byte, contextID, label string) restoreFile {
	t.Helper()
	var rf restoreFile
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatalf("%s: saved restore is invalid JSON: %v", label, err)
	}
	if rf.Schema != restoreSchemaName || rf.Version != restoreSchemaVersion ||
		rf.ContextID != contextID {
		t.Fatalf("%s: saved restore header mismatch: %+v", label, rf)
	}
	views := restoreSavedViewIDs(rf)
	if len(views) != len(rf.Views) {
		t.Fatalf("%s: saved restore has duplicate view ids", label)
	}
	for _, rv := range rf.Views {
		if _, ok := parseViewIDNum(rv.ID); !ok {
			t.Fatalf("%s: saved restore has invalid view id %q", label, rv.ID)
		}
	}
	for _, id := range rf.Ring {
		if id == "" || !views[id] {
			t.Fatalf("%s: saved restore ring dangling view %q", label, id)
		}
	}
	if rf.CurrentBuffer != "" {
		found := false
		for _, rb := range rf.Buffers {
			if rb.Name == rf.CurrentBuffer {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%s: saved restore current_buffer %q missing", label, rf.CurrentBuffer)
		}
	}
	if rf.Layout.Root != nil {
		assertRestoreLayoutNodeValid(t, rf.Layout.Root, views, label+" root")
	}
	paneSeen := map[string]bool{}
	for _, tab := range rf.Layout.Tabs {
		if tab.Root == nil {
			t.Fatalf("%s: saved area tab %q missing root", label, tab.ID)
		}
		if tab.View != "" && !views[tab.View] {
			t.Fatalf("%s: saved area tab %q dangling view %q", label, tab.ID, tab.View)
		}
		if tab.Focus != "" && !views[tab.Focus] {
			t.Fatalf("%s: saved area tab %q dangling focus %q", label, tab.ID, tab.Focus)
		}
		if tab.ActivePane == "" || !restoreNodeContainsPane(tab.Root, tab.ActivePane) {
			t.Fatalf("%s: saved area tab %q dangling active_pane %q", label, tab.ID, tab.ActivePane)
		}
		if tab.Focus != "" && !restoreNodeContainsView(tab.Root, tab.Focus) {
			t.Fatalf("%s: saved area tab %q focus %q not in root", label, tab.ID, tab.Focus)
		}
		assertRestoreLayoutNodeValid(t, tab.Root, views, label+" tab "+tab.ID)
		var walk func(*restoreLayoutNode)
		walk = func(rn *restoreLayoutNode) {
			if rn == nil {
				return
			}
			if rn.Kind == "pane" {
				if paneSeen[rn.ID] {
					t.Fatalf("%s: saved restore duplicate pane id %q", label, rn.ID)
				}
				paneSeen[rn.ID] = true
			}
			for _, c := range rn.Children {
				walk(c)
			}
		}
		walk(tab.Root)
	}
	if len(rf.Layout.Tabs) > 0 {
		active := -1
		for i, tab := range rf.Layout.Tabs {
			if tab.ID == rf.Layout.ActiveTab {
				active = i
				break
			}
		}
		if active < 0 || (rf.Layout.ActiveTabIndex != nil && *rf.Layout.ActiveTabIndex != active) {
			t.Fatalf("%s: saved restore active tab/index mismatch: %q %v", label,
				rf.Layout.ActiveTab, rf.Layout.ActiveTabIndex)
		}
		if !paneSeen[rf.Layout.ActivePane] {
			t.Fatalf("%s: saved restore active_pane %q missing", label, rf.Layout.ActivePane)
		}
	}
	if rf.Layout.Focus != "" && !views[rf.Layout.Focus] {
		t.Fatalf("%s: saved restore dangling focus %q", label, rf.Layout.Focus)
	}
	for _, sr := range rf.Domain.Sessions {
		if sr.View != "" && !views[sr.View] {
			t.Fatalf("%s: saved restore domain session dangling view %q", label, sr.View)
		}
	}
	for _, fr := range rf.Domain.Files {
		if fr.View != "" && !views[fr.View] {
			t.Fatalf("%s: saved restore domain file dangling view %q", label, fr.View)
		}
	}
	return rf
}

func TestRestoreSalvageStaleAbsoluteListingPathInsideWorkspace(t *testing.T) {
	t.Parallel()
	t.Skip("superseded by per-buffer absolute cwd restore model")
	work := t.TempDir()
	workAbs, err := filepath.Abs(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("disk\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "child.txt"), []byte("child\n"), 0666); err != nil {
		t.Fatal(err)
	}
	const contextID = "ctx-restore-salvage-abs"
	const token = "SALVAGE-AUTH-TOKEN-XYZ"
	const unsaved = "line1\nUNSAVED-SALVAGE-TEXT\n"
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	raw := fmt.Sprintf(`{
		"schema":"trich-restore","version":1,"context_id":%q,"seq":9,
		"size":{"cols":90,"rows":30},
		"current_buffer":"notes.txt",
		"buffers":[
			{"name":"notes.txt","point":4,"mark":2,"modified":true,"text":%q}
		],
		"views":[
			{"id":"view-0","kind":"editable","surface":"document","title":"notes.txt","buffer":"notes.txt"},
			{"id":"view-1","kind":"listing","surface":"dir","title":%q,
				"listing":{"path":%q,"cursor":0,"sort":"time-desc","filter":"","revision":3,"worktree_id":"workspace-0"}},
			{"id":"view-2","kind":"listing","surface":"dir","title":%q,
				"listing":{"path":%q,"cursor":0,"sort":"name-asc","filter":"","revision":1,"worktree_id":"workspace-0"}}
		],
		"layout":{
			"active_pane":"pane-1","focus":"view-1",
			"active_tab":"tab-1","active_tab_index":1,
			"tabs":[
				{"id":"tab-0","view":"view-0","title":"notes.txt","kind":"editable","active_pane":"pane-0","focus":"view-0",
					"root":{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0}},
				{"id":"tab-1","view":"view-1","title":%q,"kind":"listing","active_pane":"pane-1","focus":"view-1",
					"root":{"kind":"split","orientation":"vertical","ratio":0.4,"children":[
						{"kind":"pane","id":"pane-1","view":"view-1","history":["view-1"],"history_index":0},
						{"kind":"pane","id":"pane-2","view":"view-2","history":["view-2"],"history_index":0}
					]}}
			],
			"root":{"kind":"split","orientation":"vertical","ratio":0.4,"children":[
				{"kind":"pane","id":"pane-1","view":"view-1","history":["view-1"],"history_index":0},
				{"kind":"pane","id":"pane-2","view":"view-2","history":["view-2"],"history_index":0}
			]}
		},
		"ring":["view-1","view-2","view-0"],
		"domain":{
			"context":{"id":%q,"workspace":"workspace-0","worktree":"workspace-0"},
			"workspace":{"id":"workspace-0","kind":"workspace","root":"."},
			"worktree":{"id":"workspace-0","kind":"worktree","root":"."},
			"files":[{"path":"notes.txt","view":"view-0","modified":true,"editable":true}]
		}
	}`, contextID, unsaved, "Dir "+workAbs, workAbs, "Dir "+filepath.Join(workAbs, "sub"), filepath.Join(workAbs, "sub"), "Dir "+workAbs, contextID)
	if err := os.WriteFile(restorePath, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	svc.authToken = token
	loaded, err := svc.loadRestoreIfExists(restorePath)
	if err != nil || loaded == false {
		t.Fatalf("stale absolute listing restore failed: loaded=%v err=%v", loaded, err)
	}
	// The absolute workspace listing paths are repaired to canonical relative
	// paths and the stale absolute title is not retained.
	rec1 := svc.vm.byID["view-1"]
	if rec1 == nil || rec1.Dir == nil || rec1.Dir.Path != "." ||
		rec1.Title != "Dir ." || strings.Contains(rec1.Title, workAbs) {
		t.Fatalf("absolute workspace listing view-1 repair mismatch: %+v", rec1)
	}
	rec2 := svc.vm.byID["view-2"]
	if rec2 == nil || rec2.Dir == nil || rec2.Dir.Path != "sub" ||
		rec2.Title != "Dir sub" || strings.Contains(rec2.Title, workAbs) {
		t.Fatalf("absolute subdirectory listing view-2 repair mismatch: %+v", rec2)
	}
	b := curBuf(svc.core)
	if b == nil || b.Name != "notes.txt" || b.Text != unsaved ||
		!b.Modified || b.Point != 4 || !b.HasMark || b.Mark != 2 {
		t.Fatalf("valid editable buffer not preserved through salvage: %+v", b)
	}
	if svc.restoreSalvage.ViewsRepaired < 2 ||
		svc.restoreSalvage.Reasons["listing_path_absolute_repaired"] < 2 {
		t.Fatalf("absolute listing salvage diagnostic mismatch: %+v", svc.restoreSalvage)
	}
	summary := svc.restoreSalvage.summaryLine()
	for _, forbidden := range []string{workAbs, "Dir " + workAbs, unsaved, token} {
		if strings.Contains(summary, forbidden) {
			t.Fatalf("salvage diagnostic leaked %q: %s", forbidden, summary)
		}
	}
	status := restoreAuditReq(t, svc, ioc, map[string]any{"op": "lifecycle", "action": "status"})
	if status["restore_loaded"] != true {
		t.Fatalf("lifecycle status restore_loaded mismatch: %v", status)
	}
	salvageVal, ok := status["restore_salvage"]
	if !ok {
		t.Fatalf("lifecycle status missing restore_salvage diagnostic: %v", status)
	}
	salvageJSON, _ := json.Marshal(salvageVal)
	for _, forbidden := range []string{workAbs, unsaved, token} {
		if strings.Contains(string(salvageJSON), forbidden) {
			t.Fatalf("status restore_salvage leaked %q: %s", forbidden, salvageJSON)
		}
	}
	// A subsequent restore-save writes a canonical, loadable file with no
	// stale absolute listing path/title.
	savedData := saveRestoreAudit(t, svc, ioc, restorePath)
	if strings.Contains(string(savedData), workAbs) {
		t.Fatalf("canonical restore save retained stale absolute workspace path")
	}
	saved := validateSavedRestore(t, savedData, contextID, "stale-abs salvage")
	if len(saved.Views) != 3 || len(saved.Layout.Tabs) != 2 {
		t.Fatalf("canonical restore views/tabs mismatch: views=%d tabs=%d",
			len(saved.Views), len(saved.Layout.Tabs))
	}
	fresh, _ := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if _, err := fresh.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("canonical salvage restore reload failed: %v", err)
	}
	if !fresh.restoreSalvage.empty() {
		t.Fatalf("canonical salvage restore reload still required salvage: %+v", fresh.restoreSalvage)
	}
	freshBuf := curBuf(fresh.core)
	if freshBuf == nil || freshBuf.Text != unsaved || !freshBuf.Modified ||
		freshBuf.Point != 4 || !freshBuf.HasMark || freshBuf.Mark != 2 {
		t.Fatalf("canonical salvage restore content mismatch: %+v", freshBuf)
	}
	freshRec := fresh.vm.byID["view-1"]
	if freshRec == nil || freshRec.Dir == nil || freshRec.Dir.Path != "." ||
		freshRec.Title != "Dir ." {
		t.Fatalf("canonical salvage listing reload mismatch: %+v", freshRec)
	}
}

func TestRestoreSalvageInvalidListingPathsSkippedWithoutEscape(t *testing.T) {
	t.Parallel()
	t.Skip("superseded by per-buffer absolute cwd restore model")
	base := t.TempDir()
	work := filepath.Join(base, "work")
	workAbs, _ := filepath.Abs(work)
	outside := filepath.Join(base, "outside")
	outsideAbs, _ := filepath.Abs(outside)
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	const outsideSecret = "OUTSIDE-LISTING-SECRET-XYZ"
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte(outsideSecret), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("disk\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	const contextID = "ctx-restore-salvage-outside"
	const text = "notes\nESCAPE-GUARD-TEXT\n"
	raw := fmt.Sprintf(`{
		"schema":"trich-restore","version":1,"context_id":%q,"seq":2,
		"size":{"cols":80,"rows":24},
		"current_buffer":"notes.txt",
		"buffers":[{"name":"notes.txt","point":2,"mark":1,"modified":true,"text":%q}],
		"views":[
			{"id":"view-0","kind":"editable","surface":"document","title":"notes.txt","buffer":"notes.txt"},
			{"id":"view-1","kind":"listing","surface":"dir","title":"Dir ../outside",
				"listing":{"path":"../outside","cursor":0,"sort":"time-desc","filter":""}},
			{"id":"view-2","kind":"listing","surface":"dir","title":"Dir outside",
				"listing":{"path":%q,"cursor":0,"sort":"time-desc","filter":""}},
			{"id":"view-3","kind":"listing","surface":"dir","title":"Dir escape",
				"listing":{"path":"escape-dir","cursor":0,"sort":"time-desc","filter":""}},
			{"id":"view-4","kind":"listing","surface":"dir","title":"Dir samples",
				"listing":{"path":"@samples","cursor":0,"sort":"time-desc","filter":""}},
			{"id":"view-5","kind":"listing","surface":"dir","title":"Dir passwd",
				"listing":{"path":"/etc/passwd","cursor":0,"sort":"time-desc","filter":""}},
			{"id":"view-6","kind":"listing","surface":"dir","title":"Dir traversal",
				"listing":{"path":"notes.txt/../escape-dir","cursor":0,"sort":"time-desc","filter":""}}
		],
		"layout":{"active_pane":"pane-1","focus":"view-1",
			"active_tab":"tab-0","active_tab_index":0,
			"tabs":[{"id":"tab-0","view":"view-0","title":"notes.txt","kind":"editable",
				"active_pane":"pane-1","focus":"view-1",
				"root":{"kind":"split","orientation":"vertical","children":[
					{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0},
					{"kind":"pane","id":"pane-1","view":"view-1","history":["view-1","view-0"],"history_index":0}
				]}}],
			"root":{"kind":"split","orientation":"vertical","children":[
				{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0},
				{"kind":"pane","id":"pane-1","view":"view-1","history":["view-1","view-0"],"history_index":0}
			]}},
		"ring":["view-5","view-1","view-0","view-4","view-3"],
		"domain":{
			"context":{"id":%q,"workspace":"workspace-0","worktree":"workspace-0"},
			"workspace":{"id":"workspace-0","kind":"workspace","root":"."},
			"worktree":{"id":"workspace-0","kind":"worktree","root":"."},
			"sessions":[{"id":"ses_bad","view":"view-1"}],
			"files":[
				{"path":"notes.txt","view":"view-0","modified":true,"editable":true},
				{"path":"../outside/secret.txt","view":"view-0"},
				{"path":%q,"view":"view-0"},
				{"path":"notes.txt","view":"view-1"}
			]
		}
	}`, contextID, text, outsideAbs, contextID, filepath.ToSlash(filepath.Join("..", "outside", "secret.txt")))
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("invalid listing paths aborted restore: %v", err)
	}
	for _, id := range []string{"view-1", "view-2", "view-3", "view-4", "view-5", "view-6"} {
		if svc.vm.byID[id] != nil {
			t.Fatalf("unsafe listing view %s was restored", id)
		}
	}
	rec := svc.vm.byID["view-0"]
	if rec == nil || curBuf(svc.core) == nil || curBuf(svc.core).Text != text ||
		!curBuf(svc.core).Modified || curBuf(svc.core).Point != 2 || curBuf(svc.core).Mark != 1 {
		t.Fatalf("valid state lost after listing path skip: rec=%+v buf=%+v", rec, curBuf(svc.core))
	}
	if svc.vm.focus != "view-0" {
		t.Fatalf("focus not repaired after skipped listing views: %q", svc.vm.focus)
	}
	if got := svc.vm.ring; len(got) != 1 || got[0] != "view-0" {
		t.Fatalf("ring not repaired after skipped views: %#v", got)
	}
	if svc.restoreSalvage.ViewsSkipped < 6 || svc.restoreSalvage.RingRefsDropped < 4 ||
		svc.restoreSalvage.DomainRefsDropped < 4 {
		t.Fatalf("invalid listing salvage counts mismatch: %+v", svc.restoreSalvage)
	}
	summary := svc.restoreSalvage.summaryLine()
	for _, forbidden := range []string{outsideAbs, workAbs, outsideSecret, text,
		"../outside", "escape-dir", "@samples", "/etc/passwd"} {
		if strings.Contains(summary, forbidden) {
			t.Fatalf("salvage summary leaked %q: %s", forbidden, summary)
		}
	}
	if data, err := os.ReadFile(filepath.Join(outside, "secret.txt")); err != nil ||
		string(data) != outsideSecret {
		t.Fatalf("outside secret file was modified/unreadable: %q err=%v", string(data), err)
	}
	savedData := saveRestoreAudit(t, svc, ioc, restorePath)
	for _, forbidden := range []string{outsideAbs, outsideSecret, "escape-dir", "../outside", "@samples", "/etc/passwd"} {
		if strings.Contains(string(savedData), forbidden) {
			t.Fatalf("saved canonical restore retained invalid listing path %q", forbidden)
		}
	}
	saved := validateSavedRestore(t, savedData, contextID, "outside listing skip")
	if len(saved.Domain.Files) != 1 || saved.Domain.Files[0].Path != "notes.txt" ||
		saved.Domain.Files[0].View != "view-0" || len(saved.Domain.Sessions) != 0 {
		t.Fatalf("domain refs after salvage mismatch: files=%+v sessions=%+v",
			saved.Domain.Files, saved.Domain.Sessions)
	}
	fresh, _ := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if _, err := fresh.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("canonical outside-skip restore reload failed: %v", err)
	}
	if !fresh.restoreSalvage.empty() || curBuf(fresh.core) == nil || curBuf(fresh.core).Text != text {
		t.Fatalf("canonical outside-skip reload mismatch: salvage=%+v buf=%+v",
			fresh.restoreSalvage, curBuf(fresh.core))
	}
}

func TestRestoreSalvageFieldsLayoutDomainAndMultipleBadViews(t *testing.T) {
	t.Parallel()
	t.Skip("superseded by per-buffer absolute cwd restore model")
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("disk\n"), 0666); err != nil {
		t.Fatal(err)
	}
	workAbs, _ := filepath.Abs(work)
	const contextID = "ctx-restore-salvage-mixed"
	const text = "VALID\nUNSAVED-MIXED\n"
	const longSelected = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	raw := fmt.Sprintf(`{
		"schema":"trich-restore","version":1,"context_id":%q,"seq":11,
		"size":{"cols":80,"rows":24},
		"current_buffer":"missing.txt",
		"buffers":[{"name":"notes.txt","point":2,"mark":1,"modified":true,"text":%q}],
		"views":[
			{"id":"view-0","kind":"editable","surface":"document","title":"notes.txt","buffer":"notes.txt"},
			{"id":"view-1","kind":"editable","surface":"document","title":"missing.txt","buffer":"missing.txt"},
			{"id":"view-2","kind":"external-stream","surface":"code-session","title":"Code: missing"},
			{"id":"view-3","kind":"processes","surface":"bogus","title":"top",
				"processes":{"sort":{"key":"bogus","direction":"bogus"},"filter":"bad\u0001","cursor":-3,"selected_id":%q}},
			{"id":"view-4","kind":"listing","surface":"bogus","title":"Dir /stale/absolute/title",
				"listing":{"path":".","cursor":-5,"sort":"bogus","filter":"bad\u0001","revision":0,"worktree_id":"bogus-wt",
					"history":["../escape","sub",%q],"marks":["../escape","/etc/passwd","notes.txt"]}},
			{"id":"view-5","kind":"markdown","surface":"markdown","title":"Rich: escape",
				"markdown":{"source_path":"../outside"}},
			{"id":"view-6","kind":"listing","surface":"dir","title":"Dir missing state"},
			{"id":"view-7","kind":"unknown-kind","surface":"document","title":"bad kind"},
			{"id":"view-8","kind":"output","surface":"shell","title":"Shell","buffer":"notes.txt"}
		],
		"layout":{"active_pane":"pane-999","focus":"view-999",
			"active_tab":"tab-1","active_tab_index":0,
			"tabs":[
				{"id":"tab-0","view":"view-0","title":"notes.txt","kind":"editable","active_pane":"pane-0","focus":"view-0",
					"root":{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0}},
				{"id":"tab-1","view":"view-1","title":"stale","kind":"editable","active_pane":"pane-1","focus":"view-1",
					"root":{"kind":"split","orientation":"vertical","ratio":0.5,"children":[
						{"kind":"pane","id":"pane-1","view":"view-1","history":["view-1","view-999"],"history_index":0,"scroll":{"x":-2,"y":-3}},
						{"kind":"pane","id":"pane-2","view":"view-3","history":["view-3"],"history_index":0}
					]}}
			],
			"root":{"kind":"split","orientation":"vertical","ratio":0.5,"children":[
				{"kind":"pane","id":"pane-1","view":"view-1","history":["view-1","view-999"],"history_index":0,"scroll":{"x":-2,"y":-3}},
				{"kind":"pane","id":"pane-2","view":"view-3","history":["view-3"],"history_index":0}
			]}},
		"ring":["view-0","view-1","view-4","view-999","view-0","view-3"],
		"domain":{
			"context":{"id":%q,"workspace":"workspace-0","worktree":"workspace-0"},
			"workspace":{"id":"workspace-0","kind":"workspace","root":"."},
			"worktree":{"id":"workspace-0","kind":"worktree","root":"."},
			"sessions":[
				{"id":"ses_valid","view":"view-0"},
				{"id":"ses_bad_view","view":"view-1"},
				{"id":"","view":"view-0"}
			],
			"files":[
				{"path":"notes.txt","view":"view-0","modified":true,"editable":true},
				{"path":"../MIXED-OUTSIDE-SECRET","view":"view-0"},
				{"path":"notes.txt","view":"view-1"}
			]
		},
		"refs":{"adapter":"fake","adapters":["fake","bad\u0001"],
			"containers":[{"id":"fake:ses","session":"ses","adapter":"fake"},{"id":"/etc/passwd"}],
			"agents":[{"session":"ses","agent":"build","container":"fake:ses"},{"session":""}]}
	}`, contextID, text, longSelected, workAbs, contextID)
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("multiple bad views restore failed: %v", err)
	}
	for _, id := range []string{"view-1", "view-2", "view-5", "view-6", "view-7", "view-8"} {
		if svc.vm.byID[id] != nil {
			t.Fatalf("bad view %s unexpectedly restored", id)
		}
	}
	if svc.vm.byID["view-0"] == nil || curBuf(svc.core) == nil ||
		curBuf(svc.core).Name != "notes.txt" || curBuf(svc.core).Text != text ||
		!curBuf(svc.core).Modified || curBuf(svc.core).Point != 2 || curBuf(svc.core).Mark != 1 {
		t.Fatalf("valid editable state lost in mixed salvage: buf=%+v", curBuf(svc.core))
	}
	procRec := svc.vm.byID["view-3"]
	if procRec == nil || procRec.Processes == nil ||
		procRec.Surface != "top" || procRec.Processes.SortKey != "cpu_pct" ||
		procRec.Processes.SortDir != "desc" || procRec.Processes.Filter != "" ||
		procRec.Processes.Cursor != 0 || procRec.Processes.SelectedID != "" {
		t.Fatalf("malformed processes view not repaired to defaults: %+v", procRec)
	}
	listRec := svc.vm.byID["view-4"]
	if listRec == nil || listRec.Dir == nil || listRec.Dir.Path != "." ||
		listRec.Surface != "dir" || listRec.Title != "Dir ." ||
		listRec.Dir.Sort != "time-desc" || listRec.Dir.Filter != "" ||
		listRec.Dir.WorktreeID != "workspace-0" ||
		len(listRec.Dir.Marks) != 1 || listRec.Dir.Marks[0] != "notes.txt" ||
		len(listRec.Dir.History) != 2 || listRec.Dir.History[1] != "." {
		t.Fatalf("malformed listing view-4 not repaired: %+v %+v", listRec, listRec.Dir)
	}
	if svc.vm.focus != "view-0" {
		t.Fatalf("stale focus not repaired: %q", svc.vm.focus)
	}
	if svc.vm.activeTab != 1 || len(svc.vm.tabs) != 2 {
		t.Fatalf("active tab repair mismatch: active=%d tabs=%d", svc.vm.activeTab, len(svc.vm.tabs))
	}
	if len(svc.vm.ring) != 3 || svc.vm.ring[0] != "view-0" ||
		svc.vm.ring[1] != "view-4" || svc.vm.ring[2] != "view-3" {
		t.Fatalf("ring repair mismatch: %#v", svc.vm.ring)
	}
	if curBuf(svc.core) == nil || curBuf(svc.core).Name != "notes.txt" {
		t.Fatalf("stale current_buffer not repaired: %+v", curBuf(svc.core))
	}
	if svc.restoreSalvage.ViewsSkipped < 6 ||
		svc.restoreSalvage.ViewsRepaired < 2 ||
		svc.restoreSalvage.LayoutRepairs == 0 ||
		svc.restoreSalvage.RingRefsDropped < 3 ||
		svc.restoreSalvage.DomainRefsDropped < 5 {
		t.Fatalf("mixed salvage diagnostic counts mismatch: %+v", svc.restoreSalvage)
	}
	summary := svc.restoreSalvage.summaryLine()
	for _, forbidden := range []string{workAbs, text, "MIXED-OUTSIDE-SECRET", "/etc/passwd",
		"../escape", "bad\u0001", "stale/absolute"} {
		if strings.Contains(summary, forbidden) {
			t.Fatalf("mixed salvage summary leaked %q: %s", forbidden, summary)
		}
	}
	savedData := saveRestoreAudit(t, svc, ioc, restorePath)
	saved := validateSavedRestore(t, savedData, contextID, "mixed salvage")
	if len(saved.Domain.Sessions) != 0 ||
		len(saved.Domain.Files) != 1 || saved.Domain.Files[0].Path != "notes.txt" ||
		len(saved.Refs.Adapters) != 0 || len(saved.Refs.Containers) != 0 ||
		len(saved.Refs.Agents) != 0 {
		t.Fatalf("saved domain/refs after mixed salvage mismatch: %+v %+v",
			saved.Domain, saved.Refs)
	}
	for _, forbidden := range []string{workAbs, "MIXED-OUTSIDE-SECRET", "/etc/passwd", "bad\u0001"} {
		if strings.Contains(string(savedData), forbidden) {
			t.Fatalf("saved canonical mixed restore retained %q", forbidden)
		}
	}
	fresh, _ := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if _, err := fresh.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("canonical mixed salvage reload failed: %v", err)
	}
	if !fresh.restoreSalvage.empty() {
		t.Fatalf("canonical mixed salvage reload required salvage: %+v", fresh.restoreSalvage)
	}
	if curBuf(fresh.core) == nil || curBuf(fresh.core).Text != text ||
		curBuf(fresh.core).Point != 2 || curBuf(fresh.core).Mark != 1 {
		t.Fatalf("canonical mixed reload content mismatch: %+v", curBuf(fresh.core))
	}
	if fresh.vm.byID["view-3"] == nil || fresh.vm.byID["view-3"].Processes == nil ||
		fresh.vm.byID["view-4"] == nil || fresh.vm.byID["view-4"].Dir == nil ||
		fresh.vm.byID["view-4"].Dir.Path != "." {
		t.Fatalf("canonical mixed reload repaired views mismatch: %+v", fresh.vm.byID)
	}
}

func TestRestoreSalvageAllViewsBadCreatesValidFallback(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("disk\n"), 0666); err != nil {
		t.Fatal(err)
	}
	const contextID = "ctx-restore-salvage-fallback"
	const text = "ONLY-VALID-BUFFER-TEXT\n"
	raw := fmt.Sprintf(`{
		"schema":"trich-restore","version":1,"context_id":%q,"seq":1,
		"size":{"cols":80,"rows":24},
		"current_buffer":"notes.txt",
		"buffers":[{"name":"notes.txt","point":3,"mark":1,"modified":true,"text":%q}],
		"views":[
			{"id":"view-0","kind":"listing","surface":"dir","title":"Dir escape",
				"listing":{"path":"../outside","cursor":0,"sort":"time-desc","filter":""}}
		],
		"layout":{"active_pane":"pane-0","focus":"view-0",
			"active_tab":"tab-0","active_tab_index":0,
			"tabs":[{"id":"tab-0","view":"view-0","title":"Dir escape","kind":"listing","active_pane":"pane-0","focus":"view-0",
				"root":{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0}}],
			"root":{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0}},
		"ring":["view-0"]
	}`, contextID, text)
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if err := svc.loadRestoreBytes([]byte(raw)); err != nil {
		t.Fatalf("all-bad-views restore failed: %v", err)
	}
	if svc.vm.byID["view-0"] != nil {
		t.Fatalf("skipped view-0 id was unexpectedly reused")
	}
	if len(svc.vm.views) != 1 || len(svc.core.Buffers) != 1 ||
		curBuf(svc.core) == nil || curBuf(svc.core).Text != text ||
		curBuf(svc.core).Point != 3 || curBuf(svc.core).Mark != 1 {
		t.Fatalf("fallback view/buffer mismatch: views=%d bufs=%+v", len(svc.vm.views), svc.core.Buffers)
	}
	fb := svc.vm.views[0]
	if fb == nil || fb.Kind != viewKindEditable || fb.BufferID != curBuf(svc.core).ID ||
		svc.vm.focus != fb.ID || len(svc.vm.tabs) != 1 ||
		!treeHasAnyView(svc.vm.tabs[0].Root) ||
		walkPanes(svc.vm.tabs[0].Root)[0].View != fb.ID {
		t.Fatalf("fallback editable view not wired into layout/focus: fb=%+v focus=%q tabs=%d",
			fb, svc.vm.focus, len(svc.vm.tabs))
	}
	if svc.restoreSalvage.ViewsSkipped != 1 || svc.restoreSalvage.LayoutRepairs == 0 {
		t.Fatalf("fallback salvage diagnostic mismatch: %+v", svc.restoreSalvage)
	}
	savedData := saveRestoreAudit(t, svc, ioc, restorePath)
	saved := validateSavedRestore(t, savedData, contextID, "fallback")
	if len(saved.Views) != 1 || saved.Views[0].ID != fb.ID ||
		len(saved.Buffers) != 1 {
		t.Fatalf("fallback saved restore mismatch: %+v", saved)
	}
	fresh, _ := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if _, err := fresh.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("fallback saved restore reload failed: %v", err)
	}
	if !fresh.restoreSalvage.empty() || curBuf(fresh.core) == nil ||
		curBuf(fresh.core).Text != text {
		t.Fatalf("fallback saved restore reload mismatch: %+v", fresh.restoreSalvage)
	}

	// With no valid buffers, all-skipped views fall back to a fresh scratch
	// editable buffer/view and still produce a valid canonical restore file.
	rawScratch := fmt.Sprintf(`{
		"schema":"trich-restore","version":1,"context_id":%q,"seq":0,
		"size":{"cols":80,"rows":24},
		"buffers":[],
		"views":[
			{"id":"view-0","kind":"listing","surface":"dir","title":"Dir escape",
				"listing":{"path":"../outside","cursor":0,"sort":"time-desc","filter":""}}
		],
		"layout":{"active_pane":"pane-0","focus":"view-0",
			"root":{"kind":"pane","id":"pane-0","view":"view-0","history":["view-0"],"history_index":0}}
	}`, contextID)
	scratchSvc, scratchIO := newRestoreAuditService(t, work, "command", contextID, restorePath, nil)
	if err := scratchSvc.loadRestoreBytes([]byte(rawScratch)); err != nil {
		t.Fatalf("scratch fallback restore failed: %v", err)
	}
	if len(scratchSvc.vm.views) != 1 || len(scratchSvc.core.Buffers) != 1 ||
		curBuf(scratchSvc.core).Name != "*scratch*" ||
		scratchSvc.vm.views[0].Kind != viewKindEditable || scratchSvc.vm.focus != scratchSvc.vm.views[0].ID {
		t.Fatalf("scratch fallback state mismatch: bufs=%+v views=%+v focus=%q",
			scratchSvc.core.Buffers, scratchSvc.vm.views, scratchSvc.vm.focus)
	}
	scratchData := saveRestoreAudit(t, scratchSvc, scratchIO, restorePath)
	validateSavedRestore(t, scratchData, contextID, "scratch fallback")
}

func TestRestoreLoadFatalOversizeAndNonRegularStayTransactional(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "keep.txt"), []byte("keep\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-fatal", "", nil)
	if r := restoreAuditReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "keep.txt"}); r["ok"] != true {
		t.Fatalf("keep open failed: %v", r)
	}
	beforeState := sxAstToText(buildState(svc.core))
	beforeSeq := svc.seq
	big := make([]byte, restoreMaxBytes+1)
	for i := range big {
		big[i] = ' '
	}
	err := svc.loadRestoreBytes(big)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversize restore error mismatch: %v", err)
	}
	if sxAstToText(buildState(svc.core)) != beforeState || svc.seq != beforeSeq {
		t.Fatal("oversize restore mutated live service")
	}
	// Oversized/non-regular restore files remain fatal but diagnostics are
	// safe (no extractable path) and transactional.
	dir := t.TempDir()
	bigPath := filepath.Join(dir, "big.json")
	if err := os.WriteFile(bigPath, big, 0660); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.loadRestoreIfExists(bigPath); err == nil ||
		!strings.Contains(err.Error(), "too large") || strings.Contains(err.Error(), dir) {
		t.Fatalf("oversize file error unsafe/mismatch: %v", err)
	}
	linkPath := filepath.Join(dir, "link.json")
	validPath := filepath.Join(dir, "valid.json")
	if err := os.WriteFile(validPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(validPath, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.loadRestoreIfExists(linkPath); err == nil ||
		!strings.Contains(err.Error(), "not a regular file") || strings.Contains(err.Error(), dir) {
		t.Fatalf("symlink restore file error unsafe/mismatch: %v", err)
	}
	if sxAstToText(buildState(svc.core)) != beforeState || svc.seq != beforeSeq {
		t.Fatal("fatal restore file errors mutated live service")
	}
}

func TestRestoreCodeThinkingPerBufferRoundtrip(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-restore-thinking", restorePath, nil)
	mk := func(session, mode string) *serviceViewRec {
		rec := svc.vm.newView(viewKindExternal, "code-session", "Code: "+session)
		ext := newExternalViewState(rec.ID, session, "", "main", "main", session, "build")
		ext.Thinking = mode
		rec.External = ext
		svc.vm.registerExternal("", session, rec)
		return rec
	}
	recA := mk("ses_a", "full")
	recB := mk("ses_b", "zen")
	svc.vm.installViewInActivePane(svc.core, recA.ID, true)
	if _, ok := svc.vm.splitPane(svc.vm.activePane, "vertical", recB.ID, svc.core); !ok {
		t.Fatal("splitPane failed")
	}
	svc.vm.focus = recA.ID
	svc.vm.syncActiveTab()
	data := saveRestoreAudit(t, svc, ioc, restorePath)
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, rv := range saved.Views {
		if rv.External != nil {
			got[rv.External.SessionID] = rv.External.Thinking
		}
	}
	if got["ses_a"] != "full" || got["ses_b"] != "zen" {
		t.Fatalf("saved per-view thinking = %#v", got)
	}
	restored, _ := newRestoreAuditService(t, work, "command", "ctx-restore-thinking", "", nil)
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	got = map[string]string{}
	for _, rec := range restored.vm.byID {
		if rec.Kind == viewKindExternal && rec.External != nil {
			got[rec.External.SessionID] = rec.External.Thinking
		}
	}
	if got["ses_a"] != "full" || got["ses_b"] != "zen" {
		t.Fatalf("restored per-view thinking = %#v", got)
	}
	// Invalid/legacy thinking does not abort restore; it repairs to service
	// default (empty -> full display mode).
	var bad restoreFile
	if err := json.Unmarshal(data, &bad); err != nil {
		t.Fatal(err)
	}
	for i := range bad.Views {
		if bad.Views[i].External != nil && bad.Views[i].External.SessionID == "ses_a" {
			bad.Views[i].External.Thinking = "loud"
		}
	}
	badData, _ := json.Marshal(bad)
	dst, _ := newRestoreAuditService(t, work, "command", "ctx-restore-thinking", "", nil)
	if err := dst.loadRestoreBytes(badData); err != nil {
		t.Fatalf("invalid thinking aborted restore: %v", err)
	}
	okA := false
	for _, rec := range dst.vm.byID {
		if rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		if rec.External.SessionID == "ses_a" {
			okA = rec.External.Thinking == "" && externalThinkingMode(rec.External) == "full"
		}
		if rec.External.SessionID == "ses_b" && rec.External.Thinking != "zen" {
			t.Fatalf("invalid sibling thinking changed: %+v", rec.External)
		}
	}
	if !okA {
		t.Fatalf("invalid thinking was not repaired: %+v", dst.restoreSalvage.summaryLine())
	}
}

func TestRestoreListingPrefetchSharedPathsAndMissingEntries(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, d := range []string{"alpha", "beta"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"alpha/alpha.txt", "alpha/beta.txt", "alpha/.hidden", "beta/one.txt"} {
		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(name)), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	const contextID = "ctx-restore-listing-prefetch"
	views := []restoreView{
		{ID: "view-0", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "alpha", Cursor: 1, Sort: "name-asc", Revision: 2, WorktreeID: "workspace-0"}},
		{ID: "view-1", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "alpha", Cursor: 0, Sort: "time-desc", Filter: "beta", ShowHidden: true, Revision: 3, WorktreeID: "workspace-0"}},
		{ID: "view-2", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "beta", Cursor: 0, Sort: "name-asc", Revision: 1, WorktreeID: "workspace-0"}},
		{ID: "view-3", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "missing", Cursor: 9, Sort: "name-asc", Revision: 1, WorktreeID: "workspace-0"}},
		{ID: "view-4", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "alpha", Cursor: 99, Sort: "name-desc", Revision: 4, WorktreeID: "workspace-0"}},
		{ID: "view-5", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "../escape", Cursor: 0, Sort: "name-asc", Revision: 1, WorktreeID: "workspace-0"}},
	}
	rf := restoreFile{
		Schema: restoreSchemaName, Version: restoreSchemaVersion,
		ContextID: contextID, Seq: 1, Size: restoreSize{Cols: 100, Rows: 30},
		Workspace: restoreWorkspace{ID: "workspace-0", Kind: "workspace", Root: "."},
		Worktree:  restoreWorkspace{ID: "workspace-0", Kind: "worktree", Root: "."},
		Buffers:   []restoreBuffer{}, Views: views,
		Layout: restoreLayout{
			ActivePane: "pane-0", Focus: "view-0",
			Root: &restoreLayoutNode{Kind: "pane", ID: "pane-0", View: "view-0", History: []string{"view-0"}, HistoryIndex: 0},
		},
		Ring: []string{"view-0"},
		Domain: restoreDomain{
			Context:   domainContext{ID: contextID, Workspace: "workspace-0", Worktree: "workspace-0"},
			Workspace: domainWorkspace{ID: "workspace-0", Kind: "workspace", Root: "."},
			Worktree:  domainWorkspace{ID: "workspace-0", Kind: "worktree", Root: "."},
		},
	}
	data, err := json.Marshal(rf)
	if err != nil {
		t.Fatal(err)
	}
	svc, _ := newRestoreAuditService(t, work, "command", contextID, "", nil)
	if err := svc.loadRestoreBytes(data); err != nil {
		t.Fatalf("listing prefetch restore failed: %v", err)
	}
	rec0 := svc.vm.byID["view-0"]
	rec1 := svc.vm.byID["view-1"]
	rec2 := svc.vm.byID["view-2"]
	rec3 := svc.vm.byID["view-3"]
	rec4 := svc.vm.byID["view-4"]
	if rec0 == nil || rec0.Dir == nil || len(rec0.Dir.Entries) != 3 ||
		rec0.Title != "Dir alpha" || rec0.Dir.Cursor != 1 || rec0.Dir.Sort != "name-asc" {
		t.Fatalf("view-0 restored listing mismatch: %+v", rec0)
	}
	if rec1 == nil || rec1.Dir == nil || len(rec1.Dir.Entries) != 3 ||
		!rec1.Dir.ShowHidden || rec1.Dir.Filter != "beta" || rec1.Title != "Dir alpha" {
		t.Fatalf("view-1 restored listing mismatch: %+v", rec1)
	}
	_, listing1 := buildDirSurface(rec1.Dir)
	if len(listing1.Entries) != 1 || listing1.Entries[0].Name != "beta.txt" {
		t.Fatalf("view-1 filtered rows mismatch: %+v", listing1.Entries)
	}
	if rec2 == nil || rec2.Dir == nil || len(rec2.Dir.Entries) != 1 ||
		rec2.Dir.Entries[0].Name != "one.txt" || rec2.Title != "Dir beta" {
		t.Fatalf("view-2 restored listing mismatch: %+v", rec2)
	}
	if rec3 == nil || rec3.Dir == nil || rec3.Dir.Entries == nil ||
		len(rec3.Dir.Entries) != 0 || rec3.Dir.Cursor != 0 || rec3.Title != "Dir missing" {
		t.Fatalf("view-3 missing-dir listing mismatch: %+v", rec3)
	}
	if rec4 == nil || rec4.Dir == nil || len(rec4.Dir.Entries) != 3 ||
		rec4.Dir.Cursor != 1 || rec4.Dir.Sort != "name-desc" {
		t.Fatalf("view-4 duplicate-path listing mismatch: %+v", rec4)
	}
	if &rec0.Dir.Entries[0] == &rec1.Dir.Entries[0] || &rec0.Dir.Entries[0] == &rec4.Dir.Entries[0] {
		t.Fatal("restored duplicate-path listings share mutable entries backing array")
	}
	wantHeader := svc.dirHeaderAbsPath("alpha")
	if wantHeader == "" || rec0.Dir.headerAbs != wantHeader ||
		rec1.Dir.headerAbs != wantHeader || rec4.Dir.headerAbs != wantHeader {
		t.Fatalf("shared headerAbs mismatch: want=%q got=%q/%q/%q",
			wantHeader, rec0.Dir.headerAbs, rec1.Dir.headerAbs, rec4.Dir.headerAbs)
	}
	if svc.vm.byID["view-5"] != nil || svc.restoreSalvage.ViewsSkipped != 1 {
		t.Fatalf("invalid listing path not skipped deterministically: salvage=%+v", svc.restoreSalvage)
	}
}

func TestRestoreListingPrefetchProfileRootsRelativePaths(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	work := filepath.Join(base, "work")
	sibling := filepath.Join(base, "sibling")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sibling, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "base.txt"), []byte("b"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sibling, "note.txt"), []byte("n"), 0644); err != nil {
		t.Fatal(err)
	}
	const contextID = "ctx-restore-listing-profile-prefetch"
	views := []restoreView{
		{ID: "view-0", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "..", Cursor: 0, Sort: "name-asc", Revision: 1, WorktreeID: "workspace-0"}},
		{ID: "view-1", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "..", Cursor: 0, Sort: "time-desc", Revision: 2, WorktreeID: "workspace-0"}},
		{ID: "view-2", Kind: "listing", Surface: "dir", Title: "stale",
			Listing: &restoreListing{Path: "../sibling", Cursor: 0, Sort: "name-asc", Revision: 1, WorktreeID: "workspace-0"}},
	}
	rf := restoreFile{
		Schema: restoreSchemaName, Version: restoreSchemaVersion,
		ContextID: contextID, Seq: 1, Size: restoreSize{Cols: 100, Rows: 30},
		Workspace: restoreWorkspace{ID: "workspace-0", Kind: "workspace", Root: "."},
		Worktree:  restoreWorkspace{ID: "workspace-0", Kind: "worktree", Root: "."},
		Buffers:   []restoreBuffer{}, Views: views,
		Layout: restoreLayout{
			ActivePane: "pane-0", Focus: "view-0",
			Root: &restoreLayoutNode{Kind: "pane", ID: "pane-0", View: "view-0", History: []string{"view-0"}, HistoryIndex: 0},
		},
		Ring: []string{"view-0"},
		Domain: restoreDomain{
			Context:   domainContext{ID: contextID, Workspace: "workspace-0", Worktree: "workspace-0"},
			Workspace: domainWorkspace{ID: "workspace-0", Kind: "workspace", Root: "."},
			Worktree:  domainWorkspace{ID: "workspace-0", Kind: "worktree", Root: "."},
		},
	}
	data, err := json.Marshal(rf)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ProfileConfig{Roots: []string{base}}
	svc, _ := newRestoreAuditService(t, work, "command", contextID, "", cfg)
	if err := svc.loadRestoreBytes(data); err != nil {
		t.Fatalf("profile listing prefetch restore failed: %v", err)
	}
	rec0 := svc.vm.byID["view-0"]
	rec1 := svc.vm.byID["view-1"]
	rec2 := svc.vm.byID["view-2"]
	if rec0 == nil || rec0.Dir == nil || rec0.Dir.Path != ".." ||
		rec0.Title != "Dir .." || len(rec0.Dir.Entries) != 3 {
		t.Fatalf("profile view-0 restored listing mismatch: %+v", rec0)
	}
	names := map[string]bool{}
	for _, e := range rec0.Dir.Entries {
		names[e.Name] = true
	}
	for _, want := range []string{"work", "sibling", "base.txt"} {
		if !names[want] {
			t.Fatalf("profile listing missing entry %q: %+v", want, rec0.Dir.Entries)
		}
	}
	if rec1 == nil || rec1.Dir == nil || len(rec1.Dir.Entries) != 3 ||
		&rec0.Dir.Entries[0] == &rec1.Dir.Entries[0] {
		t.Fatalf("profile duplicate-path listing mismatch: %+v", rec1)
	}
	if rec2 == nil || rec2.Dir == nil || rec2.Dir.Path != "../sibling" ||
		len(rec2.Dir.Entries) != 1 || rec2.Dir.Entries[0].Name != "note.txt" {
		t.Fatalf("profile relative sibling listing mismatch: %+v", rec2)
	}
	if svc.restoreSalvage.ViewsSkipped != 0 {
		t.Fatalf("profile listing unexpectedly skipped: %+v", svc.restoreSalvage)
	}
}
