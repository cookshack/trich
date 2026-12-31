package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeNewMultiDraftUpdateRestoreAndClose(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dirA := filepath.Join(work, "alpha")
	dirB := filepath.Join(work, "beta")
	if err := os.MkdirAll(dirA, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0755); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newBuiltinTestService(t, work, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()

	// Open a draft in alpha (inherits active Dir current_dir).
	if r := builtinReq(t, svc, ioc, `{"v":1,"id":"dir-a","op":"open-dir","path":"`+dirA+`"}`); r["ok"] != true {
		t.Fatalf("open-dir alpha failed: %v", r)
	}
	r := builtinReq(t, svc, ioc, `{"v":1,"id":"cn-a","op":"builtin","action":"open","surface":"code-new"}`)
	if r["ok"] != true || r["created"] != true || r["surface"] != builtinSurfaceCodeNew {
		t.Fatalf("open code-new A failed: %v", r)
	}
	idA, _ := r["view_id"].(string)
	if idA == "" {
		t.Fatal("code-new A missing view_id")
	}
	// Update A draft/mounts/focus/initial_prompt (booleans strict true/false).
	r = builtinReq(t, svc, ioc,
		`{"v":1,"id":"upd-a","op":"builtin","action":"update","surface":"code-new","view":"`+idA+`",`+
			`"draft":"Line one\nLine two","draft_cursor":8,"focus":"mounts","mount_cursor":1,"mount_scroll":0,`+
			`"initial_prompt":true,"mounts_set":true,"mounts":["/mnt/alpha"],`+
			`"agent":"build","thinking":"zen","provider":"anthropic","model":"claude-sonnet-4","variant":"high"}`)
	if r["ok"] != true || r["changed"] != true {
		t.Fatalf("update code-new A failed: %v", r)
	}
	bt, _ := r["builtin"].(map[string]any)
	if bt["draft"] != "Line one\nLine two" || bt["focus"] != "mounts" ||
		bt["initial_prompt"] != true || bt["mounts_set"] != true ||
		bt["agent"] != "build" || bt["thinking"] != "zen" ||
		bt["provider"] != "anthropic" || bt["model"] != "claude-sonnet-4" ||
		bt["variant"] != "high" {
		t.Fatalf("code-new A state mismatch: %v", bt)
	}

	// Open a second draft in beta; must be a distinct live record.
	if r := builtinReq(t, svc, ioc, `{"v":1,"id":"dir-b","op":"open-dir","path":"`+dirB+`"}`); r["ok"] != true {
		t.Fatalf("open-dir beta failed: %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"cn-b","op":"builtin","action":"open","surface":"code-new"}`)
	if r["ok"] != true || r["created"] != true {
		t.Fatalf("open code-new B failed: %v", r)
	}
	idB, _ := r["view_id"].(string)
	if idB == "" || idB == idA {
		t.Fatalf("code-new second instance id=%q first=%q", idB, idA)
	}
	if got := builtinCountKind(r["view"].(map[string]any), viewKindBuiltin); got < 2 {
		t.Fatalf("expected at least 2 builtin views, got %d", got)
	}
	// Update B uses explicit view id; A's draft is untouched.
	r = builtinReq(t, svc, ioc,
		`{"v":1,"id":"upd-b","op":"builtin","action":"update","surface":"code-new","view":"`+idB+`",`+
			`"draft":"Beta draft","draft_cursor":4,"initial_prompt":false,"mounts_set":true,"mounts":[]}`)
	if r["ok"] != true || r["changed"] != true {
		t.Fatalf("update code-new B failed: %v", r)
	}
	foundA := false
	for _, it := range r["view"].(map[string]any)["views"].([]any) {
		sv := it.(map[string]any)
		if sv["id"] == idA {
			foundA = true
			b := sv["builtin"].(map[string]any)
			if b["draft"] != "Line one\nLine two" {
				t.Fatalf("draft A changed by B update: %v", b)
			}
		}
	}
	if !foundA {
		t.Fatal("draft A missing after B update")
	}

	// Restore-save and reload preserve both drafts, current_dir, focus/mounts.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatalf("marshal restore failed: %v", err)
	}
	svc2, _ := newBuiltinTestService(t, work, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc2.closeAsync()
	if err := svc2.loadRestoreBytes(data); err != nil {
		t.Fatalf("load restore failed: %v", err)
	}
	r = builtinReq(t, svc2, ioc, `{"v":1,"id":"v","op":"view"}`)
	view := r["view"].(map[string]any)
	restored := 0
	for _, it := range view["views"].([]any) {
		sv := it.(map[string]any)
		if sv["kind"] == viewKindBuiltin && sv["surface"] == builtinSurfaceCodeNew {
			restored++
			b, _ := sv["builtin"].(map[string]any)
			if b == nil {
				t.Fatalf("restored code-new missing builtin: %v", sv)
			}
			draft, _ := b["draft"].(string)
			if draft != "Line one\nLine two" && draft != "Beta draft" {
				t.Fatalf("restored draft mismatch: %q", draft)
			}
		}
	}
	if restored != 2 {
		t.Fatalf("restored code-new views=%d want 2", restored)
	}
	if !svc2.vm.byCodeNew[idA].Builtin.InitialPrompt ||
		svc2.vm.byCodeNew[idA].Builtin.Focus != "mounts" ||
		svc2.vm.byCodeNew[idA].Builtin.Agent != "build" ||
		svc2.vm.byCodeNew[idA].Builtin.Thinking != "zen" ||
		svc2.vm.byCodeNew[idA].Builtin.Provider != "anthropic" ||
		svc2.vm.byCodeNew[idA].Builtin.Model != "claude-sonnet-4" ||
		svc2.vm.byCodeNew[idA].Builtin.Variant != "high" {
		t.Fatalf("restored code-new A state mismatch: %+v", svc2.vm.byCodeNew[idA].Builtin)
	}
	if len(svc2.vm.byCodeNew[idA].Builtin.Mounts) != 1 ||
		svc2.vm.byCodeNew[idA].Builtin.Mounts[0] != "/mnt/alpha" {
		t.Fatalf("restored code-new A mounts mismatch: %+v", svc2.vm.byCodeNew[idA].Builtin.Mounts)
	}

	// Close one draft leaves the other live; no sequence error no-op.
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"close-a","op":"close-buffer","view":"`+idA+`"}`)
	if r["ok"] != true {
		t.Fatalf("close code-new A failed: %v", r)
	}
	if svc.vm.byID[idA] != nil || svc.vm.byID[idB] == nil {
		t.Fatalf("close A wrong live records: A=%v B=%v", svc.vm.byID[idA], svc.vm.byID[idB])
	}
	if _, ok := svc.vm.byCodeNew[idA]; ok {
		t.Fatal("closed code-new still indexed")
	}
	if _, ok := svc.vm.byCodeNew[idB]; !ok {
		t.Fatal("live code-new B missing from index")
	}
}

func TestCodeNewExplicitDirBindingAndValidation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dirA := filepath.Join(work, "alpha")
	question := filepath.Join(work, "tmp", "question")
	if err := os.MkdirAll(dirA, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(question, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(work, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	wantDir, err := filepath.EvalSymlinks(question)
	if err != nil {
		t.Fatal(err)
	}
	wantDir = filepath.ToSlash(filepath.Clean(wantDir))
	svc, ioc := newBuiltinTestService(t, work, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()

	if r := builtinReq(t, svc, ioc, `{"v":1,"id":"dir-a","op":"open-dir","path":"`+dirA+`"}`); r["ok"] != true {
		t.Fatalf("open-dir alpha failed: %v", r)
	}
	r := builtinReq(t, svc, ioc, `{"v":1,"id":"cn-q","op":"builtin","action":"open","surface":"code-new","dir":"`+question+`"}`)
	if r["ok"] != true || r["created"] != true {
		t.Fatalf("open code-new with explicit dir failed: %v", r)
	}
	id, _ := r["view_id"].(string)
	if id == "" {
		t.Fatal("explicit-dir code-new missing view_id")
	}
	sv := builtinViewSurface(t, r["view"].(map[string]any), id)
	if sv["current_dir"] != wantDir {
		t.Fatalf("code-new current_dir=%q want %q", sv["current_dir"], wantDir)
	}
	if rec := svc.vm.byID[id]; rec == nil || filepath.ToSlash(rec.currentDir) != wantDir {
		t.Fatalf("code-new rec currentDir mismatch: %+v", rec)
	}

	// Restore keeps the bound draft directory.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatalf("marshal restore: %v", err)
	}
	svc2, _ := newBuiltinTestService(t, work, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc2.closeAsync()
	if err := svc2.loadRestoreBytes(data); err != nil {
		t.Fatalf("load restore: %v", err)
	}
	r = builtinReq(t, svc2, ioc, `{"v":1,"id":"v","op":"view"}`)
	restored := builtinViewSurface(t, r["view"].(map[string]any), id)
	if restored["current_dir"] != wantDir {
		t.Fatalf("restored code-new current_dir=%q want %q", restored["current_dir"], wantDir)
	}

	seqBefore := svc.seq
	for _, line := range []string{
		`{"v":1,"id":"bad1","op":"builtin","action":"open","surface":"code-new","dir":5}`,
		`{"v":1,"id":"bad2","op":"builtin","action":"open","surface":"code-new","dir":""}`,
		`{"v":1,"id":"bad3","op":"builtin","action":"open","surface":"code-new","dir":"` + filepath.Join(work, "missing") + `"}`,
		`{"v":1,"id":"bad4","op":"builtin","action":"open","surface":"code-new","dir":"` + file + `"}`,
	} {
		if r := builtinReq(t, svc, ioc, line); r["ok"] != false {
			t.Fatalf("bad code-new dir accepted: %s -> %v", line, r)
		}
	}
	if svc.seq != seqBefore {
		t.Fatalf("invalid code-new dir bumped seq %d -> %d", seqBefore, svc.seq)
	}
}

func TestCodeNewUpdateValidationAndNoMutation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()
	r := builtinReq(t, svc, ioc, `{"v":1,"id":"open","op":"builtin","action":"open","surface":"code-new"}`)
	if r["ok"] != true {
		t.Fatalf("open failed: %v", r)
	}
	id := r["view_id"].(string)
	seqBefore := svc.seq
	bad := []string{
		`{"v":1,"id":"b1","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","draft":"bad\u0001"}`,
		`{"v":1,"id":"b2","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","draft_cursor":-1}`,
		`{"v":1,"id":"b3","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","focus":"bogus"}`,
		`{"v":1,"id":"b4","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","mounts":[""]}`,
		`{"v":1,"id":"b5","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","initial_prompt":1}`,
		`{"v":1,"id":"b6","op":"builtin","action":"update","surface":"about","draft":"x"}`,
		`{"v":1,"id":"b7","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","agent":""}`,
		`{"v":1,"id":"b8","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","thinking":"bogus"}`,
		`{"v":1,"id":"b9","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","model":"bad\u0001"}`,
		`{"v":1,"id":"b10","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","provider":"` + strings.Repeat("p", 129) + `"}`,
		`{"v":1,"id":"b11","op":"builtin","action":"update","surface":"code-new","view":"` + id + `","variant":"bad\u0001"}`,
	}
	for _, line := range bad {
		r = builtinReq(t, svc, ioc, line)
		if r["ok"] != false {
			t.Fatalf("bad update accepted: %s -> %v", line, r)
		}
	}
	if svc.seq != seqBefore {
		t.Fatalf("invalid updates bumped seq %d -> %d", seqBefore, svc.seq)
	}
}

func TestCodeNewOpenDirOverridesInheritedCurrentDir(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dirA := filepath.Join(work, "alpha")
	dirB := filepath.Join(work, "beta")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	canon := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		return filepath.ToSlash(filepath.Clean(p))
	}
	svc, ioc := newBuiltinTestService(t, work, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()
	if r := builtinReq(t, svc, ioc, `{"v":1,"id":"dir-a","op":"open-dir","path":"`+dirA+`"}`); r["ok"] != true {
		t.Fatalf("open-dir alpha failed: %v", r)
	}
	// Explicit dir overrides the active view's inherited current dir.
	r := builtinReq(t, svc, ioc,
		`{"v":1,"id":"cn-dir","op":"builtin","action":"open","surface":"code-new","dir":"`+dirB+`"}`)
	if r["ok"] != true || r["created"] != true || r["surface"] != builtinSurfaceCodeNew {
		t.Fatalf("open code-new dir failed: %v", r)
	}
	id, _ := r["view_id"].(string)
	if id == "" {
		t.Fatal("code-new missing view_id")
	}
	if got := cdCurrentDir(t, r, id); got != canon(dirB) {
		t.Fatalf("code-new explicit current_dir = %q, want %q", got, canon(dirB))
	}
	// Absent dir keeps inheriting the active view's current dir.
	if r := builtinReq(t, svc, ioc, `{"v":1,"id":"dir-a2","op":"open-dir","path":"`+dirA+`"}`); r["ok"] != true {
		t.Fatalf("open-dir alpha again failed: %v", r)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"cn-inherit","op":"builtin","action":"open","surface":"code-new"}`)
	if r["ok"] != true {
		t.Fatalf("open inherited code-new failed: %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != canon(dirA) {
		t.Fatalf("code-new inherited current_dir = %q, want %q", got, canon(dirA))
	}
	// Restore save carries the explicit draft directory.
	data, err := json.Marshal(svc.buildRestoreFile())
	if err != nil {
		t.Fatalf("marshal restore failed: %v", err)
	}
	if !strings.Contains(string(data), `"current_dir":"`+canon(dirB)+`"`) {
		t.Fatalf("restore did not carry code-new explicit dir: %s", string(data))
	}
	// Invalid dirs are rejected without seq mutation.
	seqBefore := svc.seq
	bad := []string{
		`{"v":1,"id":"bd1","op":"builtin","action":"open","surface":"code-new","dir":5}`,
		`{"v":1,"id":"bd2","op":"builtin","action":"open","surface":"code-new","dir":""}`,
		`{"v":1,"id":"bd3","op":"builtin","action":"open","surface":"code-new","dir":"` + filepath.Join(work, "missing-dir") + `"}`,
	}
	for _, line := range bad {
		r = builtinReq(t, svc, ioc, line)
		if r["ok"] != false || r["code"] != "invalid_request" {
			t.Fatalf("bad code-new dir accepted: %s -> %v", line, r)
		}
	}
	if svc.seq != seqBefore {
		t.Fatalf("invalid dirs bumped seq %d -> %d", seqBefore, svc.seq)
	}
}
