package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cdReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	base := map[string]any{
		"v": 1, "id": "cd-req", "source": "agent", "actor": "cd-test",
	}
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

func cdViewField(t *testing.T, r map[string]any, viewID, field string) any {
	t.Helper()
	view, _ := r["view"].(map[string]any)
	if view == nil {
		t.Fatalf("response missing view: %v", r)
	}
	views, _ := view["views"].([]any)
	for _, raw := range views {
		e, _ := raw.(map[string]any)
		if e == nil {
			continue
		}
		if viewID == "" || e["id"] == viewID {
			if field == "current_dir" {
				return e["current_dir"]
			}
			if field == "view_id" {
				return e["id"]
			}
			if field == "title" {
				return e["title"]
			}
		}
	}
	t.Fatalf("view %q not found in response: %v", viewID, r)
	return nil
}

func cdCurrentDir(t *testing.T, r map[string]any, viewID string) string {
	t.Helper()
	if viewID == "" {
		if vid, _ := r["view_id"].(string); vid != "" {
			viewID = vid
		}
	}
	v := cdViewField(t, r, viewID, "current_dir")
	s, _ := v.(string)
	return s
}

func TestPerBufferCurrentDirectoryModel(t *testing.T) {
	work := t.TempDir()
	for _, d := range []string{"sub", "sub/inner", "sub/md", "other"} {
		if err := os.MkdirAll(filepath.Join(work, filepath.FromSlash(d)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for p, body := range map[string]string{
		"root.txt":      "root\n",
		"sub/a.txt":     "alpha\n",
		"sub/b.txt":     "beta\n",
		"other/c.txt":   "other\n",
		"sub/md/doc.md": "# Doc\n\nbody\n",
	} {
		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(p)), []byte(body), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newShellTestService(t, work, "edit")

	// Editable file-backed buffer current dir is its parent; relative
	// open-file/open-file create/save-as resolve there.
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "sub/a.txt"})
	if r["ok"] != true {
		t.Fatalf("open-file sub/a.txt failed: %v", r)
	}
	viewA := r["view_id"].(string)
	if got := cdCurrentDir(t, r, viewA); got != "sub" {
		t.Fatalf("editable current_dir = %q, want sub", got)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "b.txt"})
	if r["ok"] != true || r["path"] != "sub/b.txt" {
		t.Fatalf("relative open-file from editable cwd = %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != "sub" {
		t.Fatalf("opened relative buffer current_dir = %q, want sub", got)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "created.txt", "create": true})
	if r["ok"] != true || r["path"] != "sub/created.txt" || r["created"] != true {
		t.Fatalf("relative open-file create from editable cwd = %v", r)
	}
	if data, err := os.ReadFile(filepath.Join(work, "sub", "created.txt")); err != nil || string(data) != "" {
		t.Fatalf("created file mismatch: %q err=%v", string(data), err)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "save-as", "path": "saved.txt"})
	if r["ok"] != true || r["path"] != "sub/saved.txt" {
		t.Fatalf("relative save-as from editable cwd = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "sub", "saved.txt")); err != nil {
		t.Fatalf("save-as target missing in editable cwd: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "saved.txt")); !os.IsNotExist(err) {
		t.Fatalf("save-as wrote outside editable cwd")
	}
	viewSaved := r["view_id"].(string)
	if got := cdCurrentDir(t, r, viewSaved); got != "sub" {
		t.Fatalf("saved editable current_dir = %q, want sub", got)
	}
	// Explicit workspace base preserves workspace-root semantics.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "root.txt", "base": "workspace"})
	if r["ok"] != true || r["path"] != "root.txt" {
		t.Fatalf("workspace-base open-file = %v", r)
	}
	viewRoot := r["view_id"].(string)
	if got := cdCurrentDir(t, r, viewRoot); got != "." {
		t.Fatalf("root file current_dir = %q, want .", got)
	}
	// Explicit target view selects that target's current dir while another
	// view is focused.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "explicit.txt",
		"create": true, "view": viewSaved})
	if r["ok"] != true || r["path"] != "sub/explicit.txt" {
		t.Fatalf("explicit view target open-file = %v", r)
	}

	// Dir listing buffer current dir is the exact listed directory and
	// updates on navigation (enter/up/back/navigate/root).
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "."})
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("open-dir from editable cwd should open sub: %v", r)
	}
	dirSub := r["view_id"].(string)
	if got := cdCurrentDir(t, r, dirSub); got != "sub" {
		t.Fatalf("Dir sub current_dir = %q, want sub", got)
	}
	// Relative open-file from Dir buffer resolves in listed dir.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "dirrel.txt", "create": true})
	if r["ok"] != true || r["path"] != "sub/dirrel.txt" {
		t.Fatalf("relative open-file from Dir cwd = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "sub", "dirrel.txt")); err != nil {
		t.Fatalf("Dir relative create missing: %v", err)
	}
	// Focus the Dir sub view again (open-file focus changed to editable).
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": dirSub})
	if r["ok"] != true {
		t.Fatalf("focus dir failed: %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "dir", "action": "up"})
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("dir up from sub failed: %v", r)
	}
	if got := cdCurrentDir(t, r, dirSub); got != "." {
		t.Fatalf("Dir after up current_dir = %q, want .", got)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "dir", "action": "navigate", "path": "sub"})
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("dir navigate sub failed: %v", r)
	}
	if got := cdCurrentDir(t, r, dirSub); got != "sub" {
		t.Fatalf("Dir after navigate current_dir = %q, want sub", got)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "dir", "action": "navigate", "path": "sub/inner"})
	if r["ok"] != true || r["path"] != "sub/inner" {
		t.Fatalf("dir navigate sub/inner failed: %v", r)
	}
	if got := cdCurrentDir(t, r, dirSub); got != "sub/inner" {
		t.Fatalf("Dir nested current_dir = %q, want sub/inner", got)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "dir", "action": "back"})
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("dir back failed: %v", r)
	}
	if got := cdCurrentDir(t, r, dirSub); got != "sub" {
		t.Fatalf("Dir after back current_dir = %q, want sub", got)
	}
	// Relative open-dir from Dir cwd resolves in the listed dir.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "inner"})
	if r["ok"] != true || r["path"] != "sub/inner" {
		t.Fatalf("relative open-dir from Dir sub = %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != "sub/inner" {
		t.Fatalf("Dir inner current_dir = %q, want sub/inner", got)
	}
	// Relative open-dir ".." from sub/inner climbs to sub.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": ".."})
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("relative open-dir .. from sub/inner = %v", r)
	}
	// open-dir command docs: workspace base explicit.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": ".", "base": "workspace"})
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("workspace-base open-dir = %v", r)
	}

	// Output/shell view current dir is command cwd (or shell-run default from
	// active buffer current dir); compile/runline source uses buffer parent.
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": dirSub})
	if r["ok"] != true {
		t.Fatalf("focus dir sub failed: %v", r)
	}
	outID, r := shellRun(t, svc, ioc, map[string]any{"op": "shell-run", "command": "printf ok"})
	_ = r
	out := waitShellDone(t, svc, outID)
	if out.Cwd != "sub" {
		t.Fatalf("shell-run from Dir cwd Cwd = %q, want sub", out.Cwd)
	}
	// Output view current_dir is its command cwd.
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": outID})
	if r["ok"] != true {
		t.Fatalf("focus output failed: %v", r)
	}
	if got := cdCurrentDir(t, r, outID); got != "sub" {
		t.Fatalf("output current_dir = %q, want sub", got)
	}
	// Shell from output view keeps its cwd as active current dir.
	out2ID, _ := shellRun(t, svc, ioc, map[string]any{"op": "shell-run", "command": "printf again"})
	out2 := waitShellDone(t, svc, out2ID)
	if out2.Cwd != "sub" {
		t.Fatalf("shell-run from output cwd Cwd = %q, want sub", out2.Cwd)
	}
	// Commands always use the owning buffer cwd; command cwd overrides are
	// rejected with no mutation.
	beforeSeq := svc.seq
	r = cdReq(t, svc, ioc, map[string]any{"op": "shell-run", "command": "printf cwd", "cwd": "../other"})
	if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true ||
		svc.seq != beforeSeq {
		t.Fatalf("shell-run explicit cwd override = %v seq=%d", r, svc.seq)
	}

	// Markdown current dir is the source parent (relative markdown open
	// resolves against active view current dir).
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": dirSub})
	if r["ok"] != true {
		t.Fatalf("focus dir sub failed: %v", r)
	}
	if err := os.MkdirAll(filepath.Join(work, "sub", "md"), 0755); err != nil {
		t.Fatal(err)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "markdown", "action": "open", "path": "md/doc.md"})
	if r["ok"] != true || r["path"] != "sub/md/doc.md" {
		t.Fatalf("relative markdown open from Dir cwd = %v", r)
	}
	mdID := r["view_id"].(string)
	if got := cdCurrentDir(t, r, mdID); got != "sub/md" {
		t.Fatalf("markdown current_dir = %q, want sub/md", got)
	}

	// Code/external current dir is its worktree/bufferWork when known.
	ext := newExternalViewState("ext-cd", "ses-cd", "", "main", "main", "Code cd", "build")
	ext.bufferWork = "other"
	extRec := svc.vm.newView(viewKindExternal, "code-session", "Code cd")
	extRec.External = ext
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": extRec.ID})
	if r["ok"] != true {
		t.Fatalf("focus external failed: %v", r)
	}
	if got := cdCurrentDir(t, r, extRec.ID); got != "other" {
		t.Fatalf("Code view current_dir = %q, want other", got)
	}
	// Relative open-file from Code view resolves its worktree.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "code-rel.txt", "create": true})
	if r["ok"] != true || r["path"] != "other/code-rel.txt" {
		t.Fatalf("open-file from Code cwd = %v", r)
	}

	// Scratch/unnamed editable views persist an explicit current-dir origin
	// through restore as a canonical relative safe path; default fallback is
	// the workspace root ".".
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": dirSub})
	if r["ok"] != true {
		t.Fatalf("focus dir sub failed: %v", r)
	}
	scratchBuf := createBuffer(svc.core, "*scratch-cd*", "scratch\n")
	if scratchBuf == nil {
		t.Fatal("cannot create scratch buffer")
	}
	scratchRec := svc.vm.newView(viewKindEditable, "document", scratchBuf.Name)
	scratchRec.BufferID = scratchBuf.ID
	scratchRec.currentDir = "sub"
	svc.vm.byBufferID[scratchBuf.ID] = scratchRec
	scratchID := scratchRec.ID
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": scratchID})
	if r["ok"] != true {
		t.Fatalf("focus scratch failed: %v", r)
	}
	if got := cdCurrentDir(t, r, scratchID); got != "sub" {
		t.Fatalf("scratch current_dir = %q, want sub", got)
	}
	rf := svc.buildRestoreFile()
	data, err := json.Marshal(rf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"current_dir":"sub"`) {
		t.Fatalf("restore did not persist scratch current_dir: %s", string(data))
	}
	svc2, ioc2 := newShellTestService(t, work, "edit")
	if err := svc2.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "view"})
	if got := cdCurrentDir(t, r, scratchID); got != "sub" {
		t.Fatalf("restored scratch current_dir = %q, want sub", got)
	}

	_ = viewRoot
	_ = viewA
}

func TestDirNavigationUpdatesInheritedCurrentDirForNewViews(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	parent := filepath.Join(root, "src")
	child := filepath.Join(parent, "finance")
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newBuiltinTestService(t, root, "edit", `,"capabilities":["builtin-buffers"]`)
	defer svc.closeAsync()

	r := cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": parent})
	if r["ok"] != true || r["path"] != parent {
		t.Fatalf("open-dir parent failed: %v", r)
	}
	dirView := r["view_id"].(string)

	// Navigating a Dir view must update its cached currentDir; new views
	// (such as code-new) inherit activeCwd() at creation.
	r = cdReq(t, svc, ioc, map[string]any{"op": "dir", "action": "navigate", "path": child})
	if r["ok"] != true || r["path"] != child {
		t.Fatalf("dir navigate child failed: %v", r)
	}
	if got := svc.vm.activeCwd(); got != child {
		t.Fatalf("activeCwd after Dir navigate = %q, want %q", got, child)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"cn-child","op":"builtin","action":"open","surface":"code-new"}`)
	if r["ok"] != true {
		t.Fatalf("open code-new after Dir navigate failed: %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != child {
		t.Fatalf("code-new inherited current_dir after Dir navigate = %q, want %q", got, child)
	}

	// Up/back navigation updates the cache again.
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": dirView})
	if r["ok"] != true {
		t.Fatalf("focus Dir failed: %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "dir", "action": "up"})
	if r["ok"] != true || r["path"] != parent {
		t.Fatalf("dir up failed: %v", r)
	}
	if got := svc.vm.activeCwd(); got != parent {
		t.Fatalf("activeCwd after Dir up = %q, want %q", got, parent)
	}
	r = builtinReq(t, svc, ioc, `{"v":1,"id":"cn-parent","op":"builtin","action":"open","surface":"code-new"}`)
	if r["ok"] != true {
		t.Fatalf("open code-new after Dir up failed: %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != parent {
		t.Fatalf("code-new inherited current_dir after Dir up = %q, want %q", got, parent)
	}
}

func TestCurrentDirSplitTargetsAndBuryPreserve(t *testing.T) {
	work := t.TempDir()
	for _, d := range []string{"sub", "other"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for p, body := range map[string]string{"sub/a.txt": "a\n", "other/b.txt": "b\n"} {
		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(p)), []byte(body), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newShellTestService(t, work, "edit")
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "sub/a.txt"})
	if r["ok"] != true {
		t.Fatalf("open sub/a failed: %v", r)
	}
	viewSub := r["view_id"].(string)
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "other/b.txt", "base": "workspace", "open_in": "split", "orientation": "horizontal"})
	if r["ok"] != true {
		t.Fatalf("split open other/b failed: %v", r)
	}
	viewOther := r["view_id"].(string)
	if got := cdCurrentDir(t, r, viewSub); got != "sub" {
		t.Fatalf("pane1 sub view current_dir = %q, want sub", got)
	}
	if got := cdCurrentDir(t, r, viewOther); got != "other" {
		t.Fatalf("pane2 other view current_dir = %q, want other", got)
	}
	// Focus each pane's view and verify independent relative open-file.
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": viewSub})
	if r["ok"] != true {
		t.Fatalf("focus sub failed: %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "pane1.txt", "create": true})
	if r["ok"] != true || r["path"] != "sub/pane1.txt" {
		t.Fatalf("pane1 relative open-file = %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": viewOther})
	if r["ok"] != true {
		t.Fatalf("focus other failed: %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "pane2.txt", "create": true})
	if r["ok"] != true || r["path"] != "other/pane2.txt" {
		t.Fatalf("pane2 relative open-file = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "sub", "pane1.txt")); err != nil {
		t.Fatalf("pane1 file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "other", "pane2.txt")); err != nil {
		t.Fatalf("pane2 file missing: %v", err)
	}
	// Explicit pane target selects that pane's buffer current dir even while
	// another pane is focused. The sub pane now shows the just-opened
	// sub/pane1.txt view (open-file replaces the active pane in place).
	paneSub := svc.vm.findPane("pane-0")
	if paneSub == nil || paneSub.View == "" {
		t.Fatal("missing sub pane after current-dir replaces")
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "pane-target.txt",
		"create": true, "pane": paneSub.ID})
	if r["ok"] != true || r["path"] != "sub/pane-target.txt" {
		t.Fatalf("explicit pane target open-file = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "other", "pane-target.txt")); !os.IsNotExist(err) {
		t.Fatalf("pane target resolved against focused pane instead of target")
	}
	// Bury/switch preserves each buffer's current dir.
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": viewSub})
	if r["ok"] != true {
		t.Fatalf("focus sub again failed: %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "bury"})
	if r["ok"] != true {
		t.Fatalf("bury failed: %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": viewSub})
	if r["ok"] != true {
		t.Fatalf("focus sub after bury failed: %v", r)
	}
	if got := cdCurrentDir(t, r, viewSub); got != "sub" {
		t.Fatalf("sub current_dir after bury/switch = %q, want sub", got)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": viewOther})
	if r["ok"] != true {
		t.Fatalf("focus other after bury failed: %v", r)
	}
	if got := cdCurrentDir(t, r, viewOther); got != "other" {
		t.Fatalf("other current_dir after switch = %q, want other", got)
	}
}

func TestCurrentDirWorkspaceSearchAndVCDirRepo(t *testing.T) {
	if _, err := os.Stat("/usr/bin/git"); err != nil {
		if _, lerr := exec.LookPath("git"); lerr != nil {
			t.Skip("git unavailable")
		}
	}
	root := t.TempDir()
	work := filepath.Join(root, "work")
	repoB := filepath.Join(root, "repoB")
	for _, d := range []string{filepath.Join(work, "sub"), filepath.Join(work, "other"), repoB} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.txt"), []byte("needle sub target\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "other", "c.txt"), []byte("needle other target\n"), 0666); err != nil {
		t.Fatal(err)
	}
	// repoB is the active Dir's repository; work itself is a different repo.
	vcGitRun(t, work, "init", "-q", "-b", "main")
	vcGitRun(t, work, "config", "user.name", "VC Test")
	vcGitRun(t, work, "config", "user.email", "vc@example.test")
	vcWrite(t, work, "workfile.txt", "one\ntwo\n")
	vcGitRun(t, work, "add", "workfile.txt")
	vcGitRun(t, work, "commit", "-q", "-m", "work commit")
	vcWrite(t, work, "workfile.txt", "one\nWORK_REPO_CHANGE\n")

	vcGitRun(t, repoB, "init", "-q", "-b", "main")
	vcGitRun(t, repoB, "config", "user.name", "VC Test")
	vcGitRun(t, repoB, "config", "user.email", "vc@example.test")
	vcWrite(t, repoB, "b.txt", "one\ntwo\n")
	vcGitRun(t, repoB, "add", "b.txt")
	vcGitRun(t, repoB, "commit", "-q", "-m", "repoB commit")
	vcWrite(t, repoB, "b.txt", "one\nREPO_B_DIR_CHANGE\n")

	svc, ioc := newShellTestService(t, work, "edit")
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "sub/a.txt"})
	if r["ok"] != true {
		t.Fatalf("open sub/a failed: %v", r)
	}
	subView := r["view_id"].(string)
	// workspace-search default path "." resolves against active buffer cwd.
	res := wsSearch(t, svc, ioc, map[string]any{"id": "ws-sub", "op": "workspace-search", "query": "needle"})
	if res["ok"] != true || res["path"] != "sub" {
		t.Fatalf("workspace-search from editable cwd = %v", res)
	}
	joinedMatches := ""
	for _, m := range res["matches"].([]any) {
		mm, _ := m.(map[string]any)
		if mm != nil {
			p, _ := mm["path"].(string)
			joinedMatches += p + "\n"
		}
	}
	if !strings.Contains(joinedMatches, "a.txt") || strings.Contains(joinedMatches, "other/c.txt") {
		t.Fatalf("workspace-search cwd results leaked outside sub: %q", joinedMatches)
	}
	// Explicit view target selects target's current dir while another is focused.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "other/c.txt", "base": "workspace"})
	if r["ok"] != true {
		t.Fatalf("open other/c failed: %v", r)
	}
	res = wsSearch(t, svc, ioc, map[string]any{"id": "ws-view", "op": "workspace-search", "query": "needle", "view": subView})
	if res["ok"] != true || res["path"] != "sub" {
		t.Fatalf("workspace-search explicit view cwd = %v", res)
	}
	// Default search from other/c.txt resolves other.
	res = wsSearch(t, svc, ioc, map[string]any{"id": "ws-other", "op": "workspace-search", "query": "needle"})
	if res["ok"] != true || res["path"] != "other" {
		t.Fatalf("workspace-search from other cwd = %v", res)
	}

	// Divert the active Dir to a different repository via relative open-dir
	// from the work root, then verify VC defaults query repoB not startup work.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": ".", "base": "workspace"})
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("open workspace root dir failed: %v", r)
	}
	relRepoB, err := filepath.Rel(work, repoB)
	if err != nil {
		t.Fatal(err)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": filepath.ToSlash(relRepoB)})
	if r["ok"] != true {
		t.Fatalf("open-dir repoB failed: %v", r)
	}
	dirB := r["view_id"].(string)
	if got := cdCurrentDir(t, r, dirB); got != filepath.ToSlash(relRepoB) {
		t.Fatalf("Dir repoB current_dir = %q, want %s", got, filepath.ToSlash(relRepoB))
	}
	status := vcRead(t, svc, ioc, map[string]any{"id": "vc-status", "op": "vc", "action": "status"})
	if status["ok"] != true || status["root"] != filepath.Clean(repoB) {
		t.Fatalf("vc status from active Dir repoB root=%v", status["root"])
	}
	logr := vcRead(t, svc, ioc, map[string]any{"id": "vc-log", "op": "vc", "action": "log"})
	if logr["ok"] != true || logr["root"] != filepath.Clean(repoB) ||
		!strings.Contains(strings.Join(vcLines(t, logr), "\n"), "repoB commit") {
		t.Fatalf("vc log from active Dir repoB mismatch: %v", logr)
	}
	diff := vcRead(t, svc, ioc, map[string]any{"id": "vc-diff", "op": "vc", "action": "diff", "scope": "worktree"})
	diffJoined := strings.Join(vcLines(t, diff), "\n")
	if diff["ok"] != true || diff["root"] != filepath.Clean(repoB) ||
		!strings.Contains(diffJoined, "+REPO_B_DIR_CHANGE") ||
		strings.Contains(diffJoined, "+WORK_REPO_CHANGE") {
		t.Fatalf("vc diff from active Dir repoB mismatch root=%v lines=%q", diff["root"], diffJoined)
	}
	// Explicit relative vc path resolves against active Dir cwd too.
	diffRel := vcRead(t, svc, ioc, map[string]any{"id": "vc-diff-rel", "op": "vc", "action": "diff", "path": "b.txt", "mode": "head"})
	if diffRel["ok"] != true || !strings.Contains(strings.Join(vcLines(t, diffRel), "\n"), "+REPO_B_DIR_CHANGE") {
		t.Fatalf("vc explicit relative path from Dir cwd mismatch: %v", diffRel)
	}
	// Explicit workspace base preserves startup workspace query.
	workStatus := vcRead(t, svc, ioc, map[string]any{"id": "vc-status-ws", "op": "vc", "action": "status", "base": "workspace"})
	if workStatus["ok"] != true {
		t.Fatalf("vc workspace-base status failed: %v", workStatus)
	}
	// Explicit service dir path even bypasses stale focus.
	explicitDir := vcRead(t, svc, ioc, map[string]any{"id": "vc-status-rel", "op": "vc", "action": "status", "path": filepath.ToSlash(relRepoB)})
	if explicitDir["ok"] != true || explicitDir["root"] != filepath.Clean(repoB) {
		t.Fatalf("vc explicit relative dir status mismatch: %v", explicitDir)
	}
}

func TestCurrentDirSymbolDiskPathResolution(t *testing.T) {
	work := t.TempDir()
	for _, d := range []string{"sub", "aaa"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "a.txt"), []byte("sub active\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "snippet.c"), []byte("int pick(void) { return 1; }\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "aaa", "pick.c"), []byte("int pick(void) { return 2; }\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	// Focus a Dir listing at sub so active current dir is sub, then an
	// explicit symbol query with relative origin path resolves against it.
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "sub"})
	if r["ok"] != true {
		t.Fatalf("open-dir sub failed: %v", r)
	}
	dirSub := r["view_id"].(string)
	if got := cdCurrentDir(t, r, dirSub); got != "sub" {
		t.Fatalf("Dir sub current_dir = %q, want sub", got)
	}
	req, msg := jsonParseText(`{"op":"definition","symbol":"pick","path":"snippet.c"}`)
	if req == nil {
		t.Fatalf("parse request failed: %s", msg)
	}
	resolved, _, code, emsg := svc.requestPathAttempt(req, "snippet.c")
	if code != "" || resolved != "sub/snippet.c" {
		t.Fatalf("symbol request path resolution = %q code=%s msg=%s, want sub/snippet.c", resolved, code, emsg)
	}
	beforeResp := ioc.responseCount()
	symbolSendRaw(t, svc, map[string]any{
		"id": "sym-cwd", "op": "definition", "symbol": "pick", "path": "snippet.c",
	})
	if ioc.responseCount() == beforeResp {
		ev := drainSymbolEvent(t, svc, 5*time.Second)
		svc.handleSymbolEvent(ev)
	}
	r = ioc.lastResponse(t)
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("symbol definition from Dir cwd = %v", r)
	}
	cands := candidateList(t, r)
	if len(cands) < 1 {
		t.Fatalf("symbol candidates missing: %v", r)
	}
	if p, _ := cands[0]["path"].(string); p != "sub/snippet.c" {
		t.Fatalf("symbol origin cwd rank1 path = %q, want sub/snippet.c (cands=%v)", p, cands)
	}
	// Explicit workspace base bypasses active cwd.
	req, _ = jsonParseText(`{"op":"definition","symbol":"pick","path":"snippet.c","base":"workspace"}`)
	resolved, _, code, emsg = svc.requestPathAttempt(req, "snippet.c")
	if code != "" || resolved != "snippet.c" {
		t.Fatalf("symbol workspace-base path resolution = %q code=%s msg=%s", resolved, code, emsg)
	}
}

func TestCurrentDirHomeAbsoluteOpen(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "tmp"), 0755); err != nil {
		t.Fatal(err)
	}
	prior := t.TempDir()
	target := t.TempDir()
	t.Setenv("HOME", home)
	homeAbs := dirCanonicalAbsPath(home)

	svc, ioc := newShellTestService(t, "", "edit")
	// Open a real Dir first so newView would have inherited its activeCwd.
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": prior})
	if r["ok"] != true {
		t.Fatalf("open prior Dir failed: %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != prior {
		t.Fatalf("prior Dir current_dir = %q, want %s", got, prior)
	}
	// goto-home opens HOME as an ordinary absolute Dir with its real cwd.
	r = cdReq(t, svc, ioc, map[string]any{"op": "goto-home", "replace": true})
	if r["ok"] != true || r["path"] != homeAbs {
		t.Fatalf("goto-home failed: %v", r)
	}
	homeView := r["view_id"].(string)
	if got := cdCurrentDir(t, r, homeView); got != homeAbs {
		t.Fatalf("home Dir current_dir = %q, want %s", got, homeAbs)
	}
	// Absolute open-dir from home works even with no legacy workspace root.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": target, "replace": true})
	if r["ok"] != true || r["path"] != target {
		t.Fatalf("absolute open-dir from home with empty WorkRoot = %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != target {
		t.Fatalf("opened absolute Dir current_dir = %q, want %s", got, target)
	}
	// Relative path attempts resolve against the home Dir cwd.
	svc2, ioc2 := newShellTestService(t, "", "edit")
	t.Setenv("HOME", home)
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "goto-home", "replace": true})
	if r["ok"] != true || r["path"] != homeAbs {
		t.Fatalf("goto-home svc2 failed: %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "open-dir", "path": "tmp"})
	if r["ok"] != true || r["path"] != homeAbs+"/tmp" {
		t.Fatalf("relative open-dir from home = %v", r)
	}

	// samples-open opens an external samples directory as an ordinary
	// absolute Dir with its real cwd.
	samples := t.TempDir()
	samplesAbs := dirCanonicalAbsPath(samples)
	if err := os.WriteFile(filepath.Join(samples, "go.go"), []byte("package main\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc3, ioc3 := newShellTestService(t, "", "edit")
	r = cdReq(t, svc3, ioc3, map[string]any{"op": "open-dir", "path": prior})
	if r["ok"] != true {
		t.Fatalf("open prior Dir svc3 failed: %v", r)
	}
	r = cdReq(t, svc3, ioc3, map[string]any{"op": "samples-open", "dir": samples, "replace": true})
	if r["ok"] != true || r["path"] != samplesAbs {
		t.Fatalf("samples-open failed: %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != samplesAbs {
		t.Fatalf("samples Dir current_dir = %q, want %s", got, samplesAbs)
	}
	r = cdReq(t, svc3, ioc3, map[string]any{"op": "open-dir", "path": target, "replace": true})
	if r["ok"] != true || r["path"] != target {
		t.Fatalf("absolute open-dir from samples with empty WorkRoot = %v", r)
	}
}

func TestCurrentDirRestoredRelativeAndAbsoluteDirs(t *testing.T) {
	work := t.TempDir()
	for _, d := range []string{"sub", "sub/inner"} {
		if err := os.MkdirAll(filepath.Join(work, filepath.FromSlash(d)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	absOutside := t.TempDir()
	if err := os.WriteFile(filepath.Join(absOutside, "rel.txt"), []byte("x\n"), 0666); err != nil {
		t.Fatal(err)
	}
	// Relative restored Dir: path remains workspace-relative "sub", but the
	// service still resolves children and absolute path attempts correctly.
	svc, ioc := newShellTestService(t, work, "edit")
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "sub"})
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("open relative Dir sub failed: %v", r)
	}
	rf := svc.buildRestoreFile()
	data, err := json.Marshal(rf)
	if err != nil {
		t.Fatal(err)
	}
	restored, ioc2 := newShellTestService(t, work, "edit")
	if err := restored.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore relative Dir load failed: %v", err)
	}
	r = cdReq(t, restored, ioc2, map[string]any{"op": "view"})
	dirID, _ := r["focus"].(string)
	if dirID == "" {
		dirID = restored.vm.activePaneState().View
	}
	if got := cdCurrentDir(t, r, dirID); got != "sub" {
		t.Fatalf("restored relative Dir current_dir = %q, want sub", got)
	}
	r = cdReq(t, restored, ioc2, map[string]any{"op": "open-dir", "path": "inner"})
	if r["ok"] != true || r["path"] != "sub/inner" {
		t.Fatalf("relative open-dir from restored Dir = %v", r)
	}
	r = cdReq(t, restored, ioc2, map[string]any{"op": "open-dir", "path": absOutside, "replace": true})
	if r["ok"] != true || r["path"] != absOutside {
		t.Fatalf("absolute open-dir from restored relative Dir = %v", r)
	}

	// Absolute restored Dir round-trips and resolves relative paths in place.
	svcAbs, iocAbs := newShellTestService(t, work, "edit")
	r = cdReq(t, svcAbs, iocAbs, map[string]any{"op": "open-dir", "path": absOutside})
	if r["ok"] != true || r["path"] != absOutside {
		t.Fatalf("open absolute Dir failed: %v", r)
	}
	rf = svcAbs.buildRestoreFile()
	data, err = json.Marshal(rf)
	if err != nil {
		t.Fatal(err)
	}
	restoredAbs, iocAbs2 := newShellTestService(t, work, "edit")
	if err := restoredAbs.loadRestoreBytes(data); err != nil {
		t.Fatalf("restore absolute Dir load failed: %v", err)
	}
	r = cdReq(t, restoredAbs, iocAbs2, map[string]any{"op": "open-file", "path": "rel.txt"})
	if r["ok"] != true {
		t.Fatalf("relative open-file from restored absolute Dir = %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != absOutside {
		t.Fatalf("restored absolute Dir open-file current_dir = %q, want %s", got, absOutside)
	}
}

func TestCurrentDirActivePaneBeatsMismatchedFocus(t *testing.T) {
	work := t.TempDir()
	for _, d := range []string{"a", "b"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newShellTestService(t, work, "edit")
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "a"})
	if r["ok"] != true {
		t.Fatalf("open-dir a failed: %v", r)
	}
	viewA := r["view_id"].(string)
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "../b"})
	if r["ok"] != true || r["path"] != "b" {
		t.Fatalf("open-dir ../b failed: %v", r)
	}
	viewB := r["view_id"].(string)
	p := svc.vm.activePaneState()
	if p == nil || p.View != viewB {
		t.Fatalf("active pane view = %+v, want %s", p, viewB)
	}
	// Simulate a restored/mismatched layout where focus points at another
	// pane's Dir view while the active pane shows viewB.
	svc.vm.focus = viewA
	req, msg := jsonParseText(`{"op":"open-dir","path":"."}`)
	if req == nil {
		t.Fatalf("parse request failed: %s", msg)
	}
	resolved, _, code, emsg := svc.requestPathAttempt(req, ".")
	if code != "" || resolved != "b" {
		t.Fatalf("mismatched focus path resolution = %q code=%s msg=%s, want b", resolved, code, emsg)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "created.txt", "create": true})
	if r["ok"] != true || r["path"] != "b/created.txt" {
		t.Fatalf("open-file with mismatched focus = %v, want b/created.txt", r)
	}
	if _, err := os.Stat(filepath.Join(work, "b", "created.txt")); err != nil {
		t.Fatalf("created file missing in active pane cwd b: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "a", "created.txt")); !os.IsNotExist(err) {
		t.Fatalf("created file unexpectedly in focus cwd a: %v", err)
	}
}

func TestCurrentDirTildeAbsoluteHomeAttempts(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home", "user")
	work := filepath.Join(root, "work")
	other := filepath.Join(root, "other")
	for _, d := range []string{
		home, filepath.Join(home, "tmp", "0"), work, filepath.Join(work, "sub"), other,
	} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	fruit := filepath.Join(home, "tmp", "0", "fruit")
	if err := os.WriteFile(fruit, []byte("fruit\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "tmp", "0", "new.txt"), []byte(""), 0666); err != nil {
		t.Fatal(err)
	}
	parentFile := filepath.Join(root, "home", "fruit-parent.txt")
	if err := os.WriteFile(parentFile, []byte("parent\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "cwd.txt"), []byte("cwd\n"), 0666); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)

	// Helper-level classification: `~/` is an absolute HOME attempt, not
	// relative to the base cwd; `./` still joins the base.
	if got := joinCwdAttempt("sub", "~/tmp/0/fruit"); got != filepath.ToSlash(fruit) {
		t.Fatalf("joinCwdAttempt tilde = %q, want %q", got, filepath.ToSlash(fruit))
	}
	if got := joinCwdAttempt("sub", "~"); got != filepath.ToSlash(home) {
		t.Fatalf("joinCwdAttempt bare tilde = %q, want %q", got, filepath.ToSlash(home))
	}
	if got := joinCwdAttempt("sub", "~/../fruit-parent.txt"); got != filepath.ToSlash(parentFile) {
		t.Fatalf("joinCwdAttempt tilde .. = %q, want %q", got, filepath.ToSlash(parentFile))
	}
	if got := joinCwdAttempt("sub", "./cwd.txt"); got != "sub/cwd.txt" {
		t.Fatalf("joinCwdAttempt relative = %q, want sub/cwd.txt", got)
	}
	if got := resolveWorkPath(work, "~/tmp/0/fruit"); got != fruit {
		t.Fatalf("resolveWorkPath tilde = %q, want %q", got, fruit)
	}
	if got := resolveWorkPath(work, "~"); got != home {
		t.Fatalf("resolveWorkPath bare tilde = %q, want %q", got, home)
	}
	if !requestRawIsAbsolute("~/tmp/0/fruit") || !requestRawIsAbsolute("~") ||
		requestRawIsAbsolute("~user/x") || requestRawIsAbsolute("sub/x") {
		t.Fatal("requestRawIsAbsolute tilde classification mismatch")
	}

	svc, ioc := newShellTestService(t, work, "edit")
	// Active buffer cwd is work/sub (unrelated to HOME).
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "sub/cwd.txt"})
	if r["ok"] != true {
		t.Fatalf("open sub/cwd.txt failed: %v", r)
	}
	viewWork := r["view_id"].(string)
	req, msg := jsonParseText(`{"op":"open-file","path":"~/tmp/0/fruit"}`)
	if req == nil {
		t.Fatalf("parse request failed: %s", msg)
	}
	if resolved, _, code, emsg := svc.requestPathAttempt(req, "~/tmp/0/fruit"); code != "" ||
		resolved != filepath.ToSlash(fruit) {
		t.Fatalf("requestPathAttempt tilde = %q code=%s msg=%s", resolved, code, emsg)
	}
	// open-file existing ~/... works from the unrelated active cwd.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "~/tmp/0/fruit"})
	if r["ok"] != true || r["path"] != filepath.ToSlash(fruit) {
		t.Fatalf("open-file tilde = %v", r)
	}
	if b := curBuf(svc.core); b == nil || b.Text != "fruit\n" || b.AbsPath != filepath.ToSlash(fruit) ||
		b.Cwd != filepath.ToSlash(filepath.Join(home, "tmp", "0")) {
		t.Fatalf("opened tilde buffer mismatch: %+v", b)
	}
	// The prior editable view's current dir is unchanged by opening tilde.
	if got := viewCurrentDirAttemptFor(svc.core, svc.vm.byID[viewWork]); got != "sub" {
		t.Fatalf("prior buffer cwd changed to %q, want sub", got)
	}
	// open-file create ~/... creates in the expanded HOME directory.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "~/tmp/0/created.txt", "create": true})
	if r["ok"] != true || r["created"] != true || r["path"] != filepath.ToSlash(filepath.Join(home, "tmp", "0", "created.txt")) {
		t.Fatalf("open-file create tilde = %v", r)
	}
	if _, err := os.Stat(filepath.Join(home, "tmp", "0", "created.txt")); err != nil {
		t.Fatalf("created tilde file missing under HOME: %v", err)
	}
	// ~/../x is lexically normalized as an absolute 075 attempt.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "~/../fruit-parent.txt"})
	if r["ok"] != true || r["path"] != filepath.ToSlash(parentFile) {
		t.Fatalf("open-file tilde .. = %v", r)
	}
	// Bare ~ names HOME and open-file reports the directory error rather than
	// resolving the workspace base alias ".".
	beforeSeq := svc.seq
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-file", "path": "~"})
	if r["ok"] != false || svc.seq != beforeSeq {
		t.Fatalf("open-file bare tilde = %v seq=%d", r, svc.seq)
	}
	// open-dir ~/... works from an unrelated active cwd and keeps its absolute
	// current_dir; relative open-dir still resolves against that Dir.
	r = cdReq(t, svc, ioc, map[string]any{"op": "focus", "view": viewWork})
	if r["ok"] != true {
		t.Fatalf("focus work view failed: %v", r)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "~/tmp/0"})
	if r["ok"] != true || r["path"] != filepath.ToSlash(filepath.Join(home, "tmp", "0")) {
		t.Fatalf("open-dir tilde = %v", r)
	}
	dirHome := r["view_id"].(string)
	if got := cdCurrentDir(t, r, dirHome); got != filepath.ToSlash(filepath.Join(home, "tmp", "0")) {
		t.Fatalf("open-dir tilde current_dir = %q", got)
	}
	// ~user and scheme attempts are rejected.
	for _, bad := range []string{"~user/tmp", "~user", "file:///etc/passwd", "https://example.test/x"} {
		if pathAttemptOK(bad) {
			t.Fatalf("pathAttemptOK(%q) = true, want rejected", bad)
		}
		req, _ = jsonParseText(`{"op":"open-file","path":` + fmt.Sprintf("%q", bad) + `}`)
		if _, _, code, _ := svc.requestPathAttempt(req, bad); code == "" {
			t.Fatalf("requestPathAttempt(%q) accepted invalid attempt", bad)
		}
	}
	// home: keeps its existing path attempt; @ is just a literal character.
	if !pathAttemptOK("home:/sub") || !pathAttemptOK("@home/tmp") {
		t.Fatal("home: path or literal @ path rejected by pathAttemptOK")
	}

	// ~/... is self-contained in open-dir/open-file and relative attempts
	// resolve against the home Dir cwd.
	svc2, ioc2 := newShellTestService(t, "", "edit")
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "goto-home", "replace": true})
	if r["ok"] != true {
		t.Fatalf("goto-home failed: %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "open-dir", "path": "~/tmp/0", "replace": true})
	if r["ok"] != true || r["path"] != filepath.ToSlash(filepath.Join(home, "tmp", "0")) {
		t.Fatalf("open-dir tilde from home = %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "open-file", "path": "~/tmp/0/fruit", "replace": true})
	if r["ok"] != true || r["path"] != filepath.ToSlash(fruit) {
		t.Fatalf("open-file tilde from home = %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "goto-home", "replace": true})
	if r["ok"] != true {
		t.Fatalf("goto-home reopen failed: %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "open-dir", "path": "tmp/0"})
	if r["ok"] != true || r["path"] != filepath.ToSlash(filepath.Join(home, "tmp", "0")) {
		t.Fatalf("relative open-dir from home = %v", r)
	}
}

func TestCurrentDirProfileGoTargetEquivalence(t *testing.T) {
	// Host profile go sends a relative open-dir/open-file target computed from
	// the active Dir base (or an absolute target for alias/unknown bases).
	// Relative targets from relative-base Dirs and absolute targets from
	// alias/empty-base Dirs must resolve to the exact configured place.
	work := t.TempDir()
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "placed.txt"), []byte("placed\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newShellTestService(t, work, "edit")
	r := cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "sub"})
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("open relative Dir sub = %v", r)
	}
	rel, err := filepath.Rel(filepath.Join(work, "sub"), target)
	if err != nil {
		t.Fatal(err)
	}
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": filepath.ToSlash(rel), "replace": true})
	if r["ok"] != true {
		t.Fatalf("profile-go relative open-dir from Dir sub = %v", r)
	}
	if got := resolveWorkPath(work, r["path"].(string)); got != target {
		t.Fatalf("profile-go relative open-dir resolved %q, want %s", got, target)
	}
	// Failed resolution is explicit rather than silently staying in place.
	r = cdReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": filepath.Join(target, "missing")})
	if r["ok"] != false || r["code"] != "event_failed" {
		t.Fatalf("missing profile-go Dir target = %v, want event_failed", r)
	}

	// Absolute open-dir/open-file target from an alias/empty-base context has
	// no current-dir base requirement.
	home := t.TempDir()
	t.Setenv("HOME", home)
	svc2, ioc2 := newShellTestService(t, "", "edit")
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "goto-home", "replace": true})
	if r["ok"] != true {
		t.Fatalf("goto-home svc2 = %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "open-dir", "path": target, "replace": true})
	if r["ok"] != true || r["path"] != target {
		t.Fatalf("profile-go absolute open-dir from alias = %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "goto-home", "replace": true})
	if r["ok"] != true {
		t.Fatalf("goto-home svc2 reopen = %v", r)
	}
	r = cdReq(t, svc2, ioc2, map[string]any{"op": "open-file", "path": filepath.Join(target, "placed.txt"), "replace": true})
	if r["ok"] != true || r["path"] != filepath.Join(target, "placed.txt") {
		t.Fatalf("profile-go absolute open-file from alias = %v", r)
	}
	if got := cdCurrentDir(t, r, r["view_id"].(string)); got != target {
		t.Fatalf("profile-go absolute open-file current_dir = %q, want %s", got, target)
	}
}
