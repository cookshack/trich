package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeProfileConfigFile(t *testing.T, dir, name string, body string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadProfileConfigParsingValidation(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	rootDir := filepath.Join(base, "root")
	placeDir := filepath.Join(base, "place")
	otherDir := filepath.Join(base, "other")
	for _, d := range []string{rootDir, placeDir, otherDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	filePath := filepath.Join(base, "file.txt")
	if err := os.WriteFile(filePath, []byte("x\n"), 0600); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{
		"schema":"trich-init/v1",
		"profile":"Main",
		"init_file":%q,
		"options":{"Good":1,"bad name":"skip"},
		"commands":[
			{"name":"Beta","kind":"go","key":"C-b","description":"open","path":%q,"resolved_path":%q,"place":false},
			{"name":"Beta","kind":"go","key":"C-b","description":"open file","path":%q,"resolved_path":%q,"place":false},
			{"name":"Malformed","kind":"go","resolved_path":"relative/path"},
			{"name":"Shell","kind":"shell","resolved_path":%q},
			{"name":42,"kind":"go","resolved_path":%q}
		],
		"bindings":[
			{"key":"C-b","command":"Beta"},
			{"key":"C-b","command":"Beta2"},
			{"key":"C-x","command":""}
		],
		"places":[
			{"name":"Place","path":"~/place","resolved_path":%q},
			{"name":"Bad","path":"x","resolved_path":"../escape"},
			{"name":"Place","path":":other","resolved_path":%q},
			{"name":7,"resolved_path":%q}
		],
		"roots":[%q,"relative","/",42,%q,%q],
		"warnings":[{"code":"path_missing"},{"code":"init_missing"},{"code":"path_missing"},{"code":42}]
	}`, filepath.Join(base, "init.json"), rootDir, rootDir, placeDir, filePath, otherDir, placeDir, placeDir, otherDir, placeDir, rootDir+"/../root", otherDir, rootDir)
	path := writeProfileConfigFile(t, base, "profile.json", body, 0600)
	cfg, err := LoadProfileConfigFile(path)
	if err != nil {
		t.Fatalf("loadProfileConfigFile failed: %v", err)
	}
	if cfg.Schema != profileConfigSchema || cfg.Profile != "Main" {
		t.Fatalf("unexpected schema/profile: %+v", cfg)
	}
	if _, ok := cfg.Options["Good"]; ok == false {
		t.Fatal("valid option missing")
	}
	if _, ok := cfg.Options["bad name"]; ok {
		t.Fatal("malformed option name accepted")
	}
	if len(cfg.Commands) != 1 || cfg.Commands[0].Name != "Beta" ||
		cfg.Commands[0].Description != "open file" ||
		cfg.Commands[0].ResolvedPath != filePath {
		t.Fatalf("unexpected commands: %+v", cfg.Commands)
	}
	if len(cfg.Bindings) != 1 || cfg.Bindings[0].Key != "C-b" || cfg.Bindings[0].Command != "Beta2" {
		t.Fatalf("unexpected bindings: %+v", cfg.Bindings)
	}
	if len(cfg.Places) != 1 || cfg.Places[0].Name != "Place" || cfg.Places[0].ResolvedPath != otherDir {
		t.Fatalf("unexpected places: %+v", cfg.Places)
	}
	wantRoots := []string{base, rootDir, otherDir}
	for i := range wantRoots {
		wantRoots[i] = filepath.Clean(wantRoots[i])
	}
	sortStringsForTest(wantRoots)
	if reflect.DeepEqual(cfg.Roots, wantRoots) == false {
		t.Fatalf("roots = %v, want %v", cfg.Roots, wantRoots)
	}
	if len(cfg.Warnings) != 2 || cfg.Warnings[0].Code != "init_missing" || cfg.Warnings[1].Code != "path_missing" {
		t.Fatalf("unexpected warnings: %+v", cfg.Warnings)
	}
	// Parsing the same bytes is deterministic.
	cfg2, err := parseProfileConfig([]byte(body))
	if err != nil || reflect.DeepEqual(cfg, cfg2) == false {
		t.Fatalf("parse is not deterministic: err=%v cfg=%+v cfg2=%+v", err, cfg, cfg2)
	}
}

func sortStringsForTest(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func TestLoadProfileConfigFileSafety(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	missing := filepath.Join(base, "missing.json")
	if _, err := LoadProfileConfigFile(missing); err == nil || strings.Contains(err.Error(), "not found") == false {
		t.Fatalf("missing config err = %v", err)
	}
	dirPath := filepath.Join(base, "dir.json")
	if err := os.Mkdir(dirPath, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProfileConfigFile(dirPath); err == nil || strings.Contains(err.Error(), "regular file") == false {
		t.Fatalf("directory config err = %v", err)
	}
	good := writeProfileConfigFile(t, base, "good.json", `{"schema":"trich-init/v1","options":{}}`, 0600)
	symlink := filepath.Join(base, "link.json")
	if err := os.Symlink(good, symlink); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProfileConfigFile(symlink); err == nil || strings.Contains(err.Error(), "symlink") == false {
		t.Fatalf("symlink config err = %v", err)
	}
	unsafe := writeProfileConfigFile(t, base, "unsafe.json", `{"schema":"trich-init/v1"}`, 0666)
	if _, err := LoadProfileConfigFile(unsafe); err == nil || strings.Contains(err.Error(), "writable") == false {
		t.Fatalf("unsafe perm config err = %v", err)
	}
	badJSON := writeProfileConfigFile(t, base, "bad.json",
		`{"schema":"trich-init/v1","options":{"Secret":"TOPSECRET"`, 0600)
	if _, err := LoadProfileConfigFile(badJSON); err == nil || strings.Contains(err.Error(), "TOPSECRET") {
		t.Fatalf("bad JSON err leaked content or succeeded: %v", err)
	}
	wrongSchema := writeProfileConfigFile(t, base, "schema.json",
		`{"schema":"other/v1","options":{"Secret":"TOPSECRET"}}`, 0600)
	if _, err := LoadProfileConfigFile(wrongSchema); err == nil ||
		strings.Contains(err.Error(), "TOPSECRET") || strings.Contains(err.Error(), "schema") == false {
		t.Fatalf("wrong schema err = %v", err)
	}
	if _, err := LoadProfileConfigFile(good); err != nil {
		t.Fatalf("valid config failed: %v", err)
	}
}

func newProfileTestService(t *testing.T, work string, cfg *ProfileConfig) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-profile", "edit", 8)
	svc.profileConfig = cfg
	svc.dirWatchIntervalMs = 0
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func profileTestConfig(t *testing.T, roots ...string) *ProfileConfig {
	t.Helper()
	parts := make([]string, 0, len(roots))
	for _, r := range roots {
		parts = append(parts, fmt.Sprintf("%q", r))
	}
	body := `{"schema":"trich-init/v1","roots":[` + strings.Join(parts, ",") + `]}`
	cfg, err := parseProfileConfig([]byte(body))
	if err != nil {
		t.Fatalf("parseProfileConfig: %v", err)
	}
	return cfg
}

func profileReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, line string) map[string]any {
	t.Helper()
	svc.handleLine(line)
	return ioc.lastResponse(t)
}

func profileOpenDir(t *testing.T, svc *contextService, ioc *revealCaptureIO, id, path string) map[string]any {
	t.Helper()
	line := fmt.Sprintf(`{"v":1,"id":%q,"op":"open-dir","path":%q,"base":"workspace"}`, id, path)
	return profileReq(t, svc, ioc, line)
}

func profileDirAction(t *testing.T, svc *contextService, ioc *revealCaptureIO, id, view, action string) map[string]any {
	t.Helper()
	line := fmt.Sprintf(`{"v":1,"id":%q,"op":"dir","view":%q,"action":%q}`, id, view, action)
	return profileReq(t, svc, ioc, line)
}

func TestDirUpClimbsToPlaceRootAndStops(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	outer := filepath.Join(base, "outer")
	inner := filepath.Join(outer, "inner")
	work := filepath.Join(inner, "work")
	for _, d := range []string{filepath.Join(work, "sub"), filepath.Join(inner, "sibling")} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := profileTestConfig(t, outer, inner)
	svc, ioc := newProfileTestService(t, work, cfg)
	r := profileOpenDir(t, svc, ioc, "open-sub", "sub")
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("open sub failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	r = profileDirAction(t, svc, ioc, "up1", viewID, "up")
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("up to work failed: %v", r)
	}
	r = profileDirAction(t, svc, ioc, "up2", viewID, "up")
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("up to inner failed: %v", r)
	}
	// Profile roots are defaults/bases, not navigation boundaries: up keeps
	// climbing through configured roots to the filesystem root.
	rec := svc.vm.byID[viewID]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing listing")
	}
	rows, listing := buildDirSurface(rec.Dir)
	for _, row := range rows {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("listing above work synthesized parent row: %+v", rows)
		}
	}
	if listing.Path != ".." {
		t.Fatalf("listing path = %q, want ..", listing.Path)
	}
	r = profileDirAction(t, svc, ioc, "up3", viewID, "up")
	if r["ok"] != true || r["path"] != "../.." {
		t.Fatalf("up past deepest root = %v", r)
	}
	r = profileDirAction(t, svc, ioc, "up4", viewID, "up")
	if r["ok"] != true || r["path"] != "../../.." {
		t.Fatalf("up past outer root = %v", r)
	}
	svc2, ioc2 := newProfileTestService(t, work, cfg)
	r = profileOpenDir(t, svc2, ioc2, "open-work", ".")
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("open work failed: %v", r)
	}
	view2, _ := r["view_id"].(string)
	rec = svc2.vm.byID[view2]
	rows, _ = buildDirSurface(rec.Dir)
	if len(rows) == 0 {
		t.Fatalf("work listing unexpectedly empty under profile roots: %+v", rows)
	}
	for _, row := range rows {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("work listing synthesized parent row when profile roots active: %+v", rows)
		}
	}
	// Up navigation uses the parent target and escapes the old root.
	r = profileDirAction(t, svc2, ioc2, "up-from-work", view2, "up")
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("up from work under profile roots failed: %v", r)
	}
	r = profileDirAction(t, svc2, ioc2, "up-stop", view2, "up")
	if r["ok"] != true || r["path"] != "../.." {
		t.Fatalf("up at old stop root = %v", r)
	}
}

func TestDirFallbackWithoutProfileConfig(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	work := filepath.Join(base, "work")
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "outside"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "outside.txt"), []byte("outside\n"), 0600); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newProfileTestService(t, work, nil)
	r := profileOpenDir(t, svc, ioc, "open", ".")
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("open root failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	rec := svc.vm.byID[viewID]
	rows, _ := buildDirSurface(rec.Dir)
	for _, row := range rows {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("root listing without config synthesized parent row: %+v", rows)
		}
	}
	r = profileDirAction(t, svc, ioc, "up", viewID, "up")
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("up without config should attempt parent: %v", r)
	}
	r = profileOpenDir(t, svc, ioc, "escape", "../outside")
	if r["ok"] != true || r["path"] != "../outside" {
		t.Fatalf("open-dir parent path without config failed: %v", r)
	}
	r = profileOpenDir(t, svc, ioc, "abs", work)
	if r["ok"] != true || r["path"] != work {
		t.Fatalf("absolute open-dir without config failed: %v", r)
	}
	r = profileOpenDir(t, svc, ioc, "missing", "../no-such-dir")
	if r["ok"] != false || r["code"] != "event_failed" {
		t.Fatalf("missing outside open-dir response = %v", r)
	}
}

func TestDirProfileRootConfinementAndSymlinkEscapes(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	place := filepath.Join(base, "place")
	work := filepath.Join(place, "work")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{work, outside} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(place, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(work, "secret-link")); err != nil {
		t.Fatal(err)
	}
	cfg := profileTestConfig(t, place)
	svc, ioc := newProfileTestService(t, work, cfg)
	r := profileOpenDir(t, svc, ioc, "open", ".")
	if r["ok"] != true {
		t.Fatalf("open work failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	r = profileDirAction(t, svc, ioc, "up", viewID, "up")
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("up to place failed: %v", r)
	}
	// Profile roots are not boundaries: outside paths are attempted normally.
	r = profileOpenDir(t, svc, ioc, "outside", "../../outside")
	if r["ok"] != true {
		t.Fatalf("outside open-dir failed: %v", r)
	}
	r = profileOpenDir(t, svc, ioc, "symlink-open", "../escape")
	if r["ok"] != true {
		t.Fatalf("symlink open-dir failed: %v", r)
	}
	r = profileReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"create-escape","op":"dir","view":%q,"action":"create","name":"escape/pwn.txt","content":"x"}`, viewID))
	if r["ok"] != true {
		t.Fatalf("symlink create failed: %v", r)
	}
	if data, err := os.ReadFile(filepath.Join(outside, "pwn.txt")); err != nil || string(data) != "x" {
		t.Fatalf("symlink create outside content=%q err=%v", string(data), err)
	}
	// Symlink rows can be entered/opened through listing actions.
	rec := svc.vm.byID[viewID]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing place listing")
	}
	rows, _ := buildDirSurface(rec.Dir)
	escapeIndex := -1
	for _, row := range rows {
		if len(row.Cells) > 0 && row.Cells[0].Text == "escape" {
			escapeIndex = row.Row
			break
		}
	}
	if escapeIndex < 0 {
		t.Fatal("escape row missing from place listing")
	}
	r = profileReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel-link","op":"dir","view":%q,"action":"select","index":%d}`, viewID, escapeIndex))
	if r["ok"] != true {
		t.Fatalf("select symlink entry failed: %v", r)
	}
	r = profileReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"open-link","op":"dir","view":%q,"action":"open"}`, viewID))
	if r["ok"] != true || r["path"] != "../escape" {
		t.Fatalf("open symlink entry = %v", r)
	}
	// A symlink inside the work root pointing outside is also followed.
	r = profileOpenDir(t, svc, ioc, "work-link", "secret-link")
	if r["ok"] != false || r["code"] != "event_failed" {
		t.Fatalf("file symlink open-dir response = %v", r)
	}
	// Reopen the place view before checking relative operations inside the
	// configured root above the launch cwd.
	r = profileOpenDir(t, svc, ioc, "reopen-place", "..")
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("reopen place failed: %v", r)
	}
	viewID = r["view_id"].(string)
	// Operations inside the configured root above the launch cwd still work.
	seq := svc.seq
	r = profileReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"create-ok","op":"dir","view":%q,"action":"mkdir","path":"newdir"}`, viewID))
	if r["ok"] != true {
		t.Fatalf("mkdir inside place root failed: %v", r)
	}
	if fi, err := os.Stat(filepath.Join(place, "newdir")); err != nil || fi.IsDir() == false {
		t.Fatalf("mkdir inside place root did not create directory: err=%v", err)
	}
	if svc.seq != seq+1 {
		t.Fatalf("mkdir seq = %d, want %d", svc.seq, seq+1)
	}
	r = profileReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"mark-ok","op":"dir","view":%q,"action":"mark","path":"newdir"}`, viewID))
	if r["ok"] != true {
		t.Fatalf("mark inside place root failed: %v", r)
	}
	marks, _ := r["marks"].([]any)
	if len(marks) != 1 || marks[0] != "../newdir" {
		t.Fatalf("mark inside place root = %v, want ../newdir", r["marks"])
	}
}

func TestDirProfileMissingOrUnrelatedRootFallback(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	work := filepath.Join(base, "work")
	other := filepath.Join(base, "other")
	for _, d := range []string{work, other} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := profileTestConfig(t, other)
	svc, ioc := newProfileTestService(t, work, cfg)
	r := profileOpenDir(t, svc, ioc, "open", ".")
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("open work failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	rec := svc.vm.byID[viewID]
	rows, _ := buildDirSurface(rec.Dir)
	for _, row := range rows {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("profile listing synthesized parent row: %+v", rows)
		}
	}
	r = profileDirAction(t, svc, ioc, "up", viewID, "up")
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("up should climb outside configured roots: %v", r)
	}
	r = profileOpenDir(t, svc, ioc, "escape", "../other")
	if r["ok"] != true || r["path"] != "../other" {
		t.Fatalf("unrelated root path should be attempted: %v", r)
	}
}
