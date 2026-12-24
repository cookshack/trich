package logic

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
)

func auditSnapshot(t *testing.T, root string) string {
	t.Helper()
	out := make([]string, 0)
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		info, lerr := os.Lstat(p)
		if lerr != nil {
			return lerr
		}
		mode := info.Mode().Perm()
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			out = append(out, fmt.Sprintf("%s|l|%s", rel, target))
		case info.IsDir():
			out = append(out, fmt.Sprintf("%s|d|%o", rel, mode))
		case info.Mode().IsRegular():
			data, _ := os.ReadFile(p)
			out = append(out, fmt.Sprintf("%s|f|%o|%q", rel, mode, string(data)))
		default:
			out = append(out, fmt.Sprintf("%s|o|%o", rel, mode))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func auditReq(t *testing.T, svc *contextService, ioc *saveAsCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["v"] == nil {
		req["v"] = 1
	}
	if req["id"] == nil {
		req["id"] = "audit-req"
	}
	if (req["op"] == "open-file" || req["op"] == "save-as" || req["op"] == "open-dir") && req["base"] == nil {
		req["base"] = "workspace"
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(b))
	return ioc.last(t)
}

func auditAssertDenied(t *testing.T, svc *contextService, ioc *saveAsCaptureIO, work, outside string,
	secrets []string, label string, req map[string]any, codes ...string) map[string]any {
	t.Helper()
	beforeWork := auditSnapshot(t, work)
	beforeOut := auditSnapshot(t, outside)
	beforeSeq := svc.seq
	r := auditReq(t, svc, ioc, req)
	if r["ok"] != false {
		t.Fatalf("%s: expected denial, got %v", label, r)
	}
	code, _ := r["code"].(string)
	found := false
	for _, c := range codes {
		if code == c {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("%s: code = %q, want %v (%v)", label, code, codes, r)
	}
	if svc.seq != beforeSeq {
		t.Fatalf("%s: denied op changed seq %d -> %d", label, beforeSeq, svc.seq)
	}
	if got := auditSnapshot(t, work); got != beforeWork {
		t.Fatalf("%s: denied op changed workspace\nbefore:\n%s\nafter:\n%s", label, beforeWork, got)
	}
	if got := auditSnapshot(t, outside); got != beforeOut {
		t.Fatalf("%s: denied op changed outside tree\nbefore:\n%s\nafter:\n%s", label, beforeOut, got)
	}
	raw, _ := json.Marshal(r)
	text := string(raw)
	for _, secret := range secrets {
		if secret != "" && strings.Contains(text, secret) {
			t.Fatalf("%s: response leaked secret %q: %s", label, secret, text)
		}
	}
	return r
}

func auditMakeTree(t *testing.T, work, outside string) {
	t.Helper()
	for _, d := range []string{
		filepath.Join(work, "sub"),
		filepath.Join(work, "srcdir", "inner"),
		filepath.Join(work, "plain", "nested"),
		filepath.Join(work, "nonempty"),
		filepath.Join(work, "emptydir"),
		filepath.Join(work, "tree"),
		filepath.Join(work, "destdir"),
		filepath.Join(work, "dirtarget"),
		filepath.Join(outside, "outdir"),
	} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(work, "a.txt"):                    "alpha\n",
		filepath.Join(work, "sub", "inner.txt"):         "inner\n",
		filepath.Join(work, "srcdir", "inner", "f.txt"): "F\n",
		filepath.Join(work, "plain", "nested", "p.txt"): "P\n",
		filepath.Join(work, "nonempty", "x.txt"):        "X\n",
		filepath.Join(work, "tree", "ok.txt"):           "OK\n",
		filepath.Join(outside, "secret.txt"):            "OUTSIDE_FILEOPS_SECRET\n",
		filepath.Join(outside, "target.txt"):            "OUTSIDE_FILEOPS_TARGET\n",
	}
	for p, body := range files {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(work, "a.txt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(work, "srcdir"), 0750); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		filepath.Join(work, "escape-file"):    filepath.Join(outside, "secret.txt"),
		filepath.Join(work, "rel-escape"):     "../outside/secret.txt",
		filepath.Join(work, "rel-escape-dir"): "../outside",
		filepath.Join(work, "escape-dir"):     outside,
		filepath.Join(work, "dangle"):         "escape-dir/new.txt",
		filepath.Join(work, "chain"):          "dangle",
		filepath.Join(work, "loop"):           "loop",
		filepath.Join(work, "in-file"):        "a.txt",
		filepath.Join(work, "in-dirlink"):     "sub",
		filepath.Join(work, "srcdir-alias"):   "srcdir",
		filepath.Join(work, "tree", "escape"): filepath.Join(outside, "secret.txt"),
	}
	for link, target := range links {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFileOpsPathAttemptsAndOSDenied(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	auditMakeTree(t, work, outside)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := auditReq(t, svc, ioc, map[string]any{"id": "dir-open", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	// Syntactically invalid and OS-denied attempts fail without mutation.
	invalid := []struct {
		id     string
		action string
		fields map[string]any
		codes  []string
	}{
		{"create-nul", "create", map[string]any{"name": "bad\x00name"}, []string{"invalid_path"}},
		{"create-control", "create", map[string]any{"name": "bad\nname"}, []string{"invalid_path"}},
		{"create-dot", "create", map[string]any{"name": "."}, []string{"invalid_path"}},
		{"create-exists", "create", map[string]any{"name": "a.txt"}, []string{"already_exists"}},
		{"create-missing-parent", "create", map[string]any{"name": "missingdir/x.txt"}, []string{"not_found"}},
		{"create-file-parent", "create", map[string]any{"name": "escape-file/x"}, []string{"invalid_path"}},
		{"mkdir-exists", "mkdir", map[string]any{"name": "sub"}, []string{"already_exists"}},
		{"mkdir-missing-parent", "mkdir", map[string]any{"name": "missingdir/x"}, []string{"not_found"}},
		{"delete-missing", "delete", map[string]any{"path": "missing.txt"}, []string{"not_found"}},
		{"delete-root", "delete", map[string]any{"path": "."}, []string{"invalid_path"}},
		{"delete-nonempty", "delete", map[string]any{"path": "nonempty"}, []string{"not_empty"}},
		{"rename-missing", "rename", map[string]any{"from": "missing.txt", "to": "x.txt"}, []string{"not_found"}},
		{"rename-self", "rename", map[string]any{"from": "a.txt", "to": "a.txt"}, []string{"already_exists"}},
		{"rename-cycle", "rename", map[string]any{"from": "srcdir", "to": "srcdir/newinner"}, []string{"invalid_path"}},
		{"copy-missing", "copy", map[string]any{"from": "missing.txt", "to": "stolen.txt"}, []string{"not_found"}},
		{"copy-exists", "copy", map[string]any{"from": "a.txt", "to": "a.txt"}, []string{"already_exists"}},
		{"copy-self", "copy", map[string]any{"from": "srcdir", "to": "srcdir/copy", "recursive": true}, []string{"invalid_path"}},
		{"mark-missing", "mark", map[string]any{"path": "missing.txt"}, []string{"not_found"}},
		{"mark-root", "mark", map[string]any{"path": "."}, []string{"invalid_path"}},
		{"reveal-loop", "reveal", map[string]any{"path": "loop"}, []string{"event_failed"}},
		{"reveal-missing", "reveal", map[string]any{"path": "missing.txt"}, []string{"not_found"}},
	}
	beforeWork := auditSnapshot(t, work)
	beforeOut := auditSnapshot(t, outside)
	for _, tc := range invalid {
		req := map[string]any{"id": tc.id, "op": "dir", "view": dirID, "action": tc.action, "base_seq": svc.seq}
		for k, v := range tc.fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] == true {
			t.Fatalf("%s unexpectedly succeeded: %v", tc.id, res)
		}
		matched := false
		for _, c := range tc.codes {
			if res["code"] == c {
				matched = true
			}
		}
		if matched == false {
			t.Fatalf("%s code = %v want %v", tc.id, res["code"], tc.codes)
		}
	}
	if auditSnapshot(t, work) != beforeWork || auditSnapshot(t, outside) != beforeOut {
		t.Fatal("invalid/OS-denied dir ops mutated filesystem")
	}
	// open-dir OS-denied cases surface structured errors.
	for _, tc := range []struct {
		id   string
		path string
		code string
	}{
		{"od-missing", "missing-dir", "event_failed"},
		{"od-file", "a.txt", "event_failed"},
		{"od-loop", "loop", "event_failed"},
	} {
		res := auditReq(t, svc, ioc, map[string]any{"id": tc.id, "op": "open-dir", "path": tc.path, "base_seq": svc.seq})
		if res["ok"] != false || res["code"] != tc.code {
			t.Fatalf("%s response = %v want %s", tc.id, res, tc.code)
		}
	}

	// POSITIVE: outside-workspace attempts through symlink file/dir, traversal
	// and absolute paths succeed when the OS permits them.
	pos := []struct {
		id     string
		action string
		fields map[string]any
	}{
		{"create-sym-dir", "create", map[string]any{"name": "escape-dir/pwn.txt", "content": "PWN"}},
		{"create-traversal", "create", map[string]any{"name": "../outside-traversal.txt", "content": "TRAV"}},
		{"create-absolute", "create", map[string]any{"name": filepath.Join(outside, "abs.txt"), "content": "ABS"}},
		{"mkdir-sym-dir", "mkdir", map[string]any{"name": "escape-dir/pwn-dir"}},
		{"mark-escape-file", "mark", map[string]any{"path": "escape-file"}},
		{"mark-traversal", "mark", map[string]any{"path": "../outside"}},
	}
	for _, tc := range pos {
		req := map[string]any{"id": tc.id, "op": "dir", "view": dirID, "action": tc.action, "base_seq": svc.seq}
		for k, v := range tc.fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] != true {
			t.Fatalf("%s failed: %v", tc.id, res)
		}
	}
	if data, err := os.ReadFile(filepath.Join(outside, "pwn.txt")); err != nil || string(data) != "PWN" {
		t.Fatalf("outside create content=%q err=%v", string(data), err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "outside-traversal.txt")); err != nil || string(data) != "TRAV" {
		t.Fatalf("traversal create content=%q err=%v", string(data), err)
	}
	if data, err := os.ReadFile(filepath.Join(outside, "abs.txt")); err != nil || string(data) != "ABS" {
		t.Fatalf("absolute create content=%q err=%v", string(data), err)
	}
	if fi, err := os.Stat(filepath.Join(outside, "pwn-dir")); err != nil || fi.IsDir() == false {
		t.Fatalf("outside mkdir missing: %v", err)
	}
	// Copy/rename/delete through outside paths and symlink entries.
	for _, tc := range []struct {
		id     string
		action string
		fields map[string]any
	}{
		{"copy-outside", "copy", map[string]any{"from": "../outside/abs.txt", "to": "stolen.txt"}},
		{"rename-outside", "rename", map[string]any{"from": "escape-dir/pwn.txt", "to": "escape-dir/moved.txt"}},
		{"delete-outside", "delete", map[string]any{"path": "escape-dir/pwn-dir"}},
		{"delete-outside-abs", "delete", map[string]any{"path": filepath.Join(outside, "moved.txt")}},
		{"delete-symlink", "delete", map[string]any{"path": "dangle"}},
	} {
		req := map[string]any{"id": tc.id, "op": "dir", "view": dirID, "action": tc.action, "base_seq": svc.seq}
		for k, v := range tc.fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] != true {
			t.Fatalf("%s failed: %v", tc.id, res)
		}
	}
	if data, err := os.ReadFile(filepath.Join(work, "stolen.txt")); err != nil || string(data) != "ABS" {
		t.Fatalf("copied outside content=%q err=%v", string(data), err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "moved.txt")); !os.IsNotExist(err) {
		t.Fatalf("outside delete left file: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(work, "dangle")); !os.IsNotExist(err) {
		t.Fatalf("symlink delete left link: %v", err)
	}
	// Outside and symlinked directory views open normally.
	for _, tc := range []struct {
		id   string
		path string
	}{
		{"od-sym-dir", "escape-dir"},
		{"od-absolute", outside},
		{"od-traversal", "../outside"},
		{"od-loop-dir", "rel-escape-dir"},
	} {
		res := auditReq(t, svc, ioc, map[string]any{"id": tc.id, "op": "open-dir", "path": tc.path, "base_seq": svc.seq})
		if res["ok"] != true {
			t.Fatalf("%s failed: %v", tc.id, res)
		}
	}
	// Tampered marks that are syntactically valid operate on existing paths.
	rec := svc.vm.byDirPath["."]
	rec.Dir.Marks = []string{"in-file"}
	res := auditReq(t, svc, ioc, dirBaseForTest(dirID, "copy-marks", map[string]any{"to": "destdir"}))
	if res["ok"] != false || res["code"] != "invalid_path" {
		t.Fatalf("copy-marks symlink mark response = %v", res)
	}
	rec.Dir.Marks = []string{"../outside/abs.txt"}
	res = auditReq(t, svc, ioc, dirBaseForTest(dirID, "copy-marks", map[string]any{"to": "destdir"}))
	if res["ok"] != true {
		t.Fatalf("copy-marks tampered outside mark failed: %v", res)
	}
	rec.Dir.Marks = []string{}
	res = auditReq(t, svc, ioc, dirBaseForTest(dirID, "reveal", map[string]any{"path": "escape-dir/secret.txt"}))
	if res["ok"] != true {
		t.Fatalf("reveal outside file failed: %v", res)
	}
}

func dirBaseForTest(view, action string, fields map[string]any) map[string]any {
	req := map[string]any{"op": "dir", "view": view, "action": action}
	for k, v := range fields {
		req[k] = v
	}
	return req
}

func TestFileOpsAllowedSemanticsModesAndMarks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	auditMakeTree(t, work, outside)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	oldUmask := syscall.Umask(0o022)
	defer syscall.Umask(oldUmask)
	r := auditReq(t, svc, ioc, map[string]any{"id": "od", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		req := map[string]any{"id": id, "op": "dir", "view": dirID, "action": action}
		for k, v := range fields {
			req[k] = v
		}
		return auditReq(t, svc, ioc, req)
	}
	r = dirReq("create", "create", map[string]any{"name": "created.txt", "content": "hello\n"})
	if r["ok"] != true || r["target"] != "created.txt" {
		t.Fatalf("create failed: %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "created.txt")); err != nil || st.Mode().Perm() != 0644 {
		t.Fatalf("create mode = %v err=%v", st, err)
	}
	r = dirReq("create-link", "create", map[string]any{"name": "in-dirlink/via.txt", "content": "via\n"})
	if r["ok"] != true {
		t.Fatalf("create via in-workspace dir symlink failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "sub", "via.txt")); string(data) != "via\n" {
		t.Fatalf("create via dir symlink content = %q", string(data))
	}
	r = dirReq("mkdir", "mkdir", map[string]any{"name": "newdir"})
	if r["ok"] != true {
		t.Fatalf("mkdir failed: %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "newdir")); err != nil || st.Mode().Perm() != 0755 {
		t.Fatalf("mkdir mode = %v err=%v", st, err)
	}
	r = dirReq("mkdir-child", "mkdir", map[string]any{"name": "sub/childdir"})
	if r["ok"] != true {
		t.Fatalf("mkdir nested existing parent failed: %v", r)
	}
	r = dirReq("mkdir-missing-parent", "mkdir", map[string]any{"name": "no-such-parent/dir"})
	if r["ok"] != false || r["code"] != "not_found" {
		t.Fatalf("mkdir missing parent response = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "no-such-parent")); !os.IsNotExist(err) {
		t.Fatalf("mkdir missing parent created something: %v", err)
	}
	r = dirReq("rename", "rename", map[string]any{"from": "created.txt", "to": "renamed.txt"})
	if r["ok"] != true || r["target"] != "renamed.txt" {
		t.Fatalf("rename failed: %v", r)
	}
	if err := os.Chmod(filepath.Join(work, "sub", "inner.txt"), 0640); err != nil {
		t.Fatal(err)
	}
	r = dirReq("copy-file", "copy", map[string]any{"from": "sub/inner.txt", "to": "copy.txt"})
	if r["ok"] != true {
		t.Fatalf("copy file failed: %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "copy.txt")); err != nil || st.Mode().Perm() != 0640 {
		t.Fatalf("copy file mode = %v err=%v", st, err)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "copy.txt")); string(data) != "inner\n" {
		t.Fatalf("copy file content = %q", string(data))
	}
	if err := os.Chmod(filepath.Join(work, "plain"), 0750); err != nil {
		t.Fatal(err)
	}
	r = dirReq("copy-dir", "copy", map[string]any{"from": "plain", "to": "plain-copy", "recursive": true})
	if r["ok"] != true {
		t.Fatalf("copy dir failed: %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "plain-copy")); err != nil || st.Mode().Perm() != 0750 {
		t.Fatalf("copy dir mode = %v err=%v", st, err)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "plain-copy", "nested", "p.txt")); string(data) != "P\n" {
		t.Fatalf("copy dir nested content = %q", string(data))
	}
	r = dirReq("delete-empty", "delete", map[string]any{"path": "emptydir"})
	if r["ok"] != true {
		t.Fatalf("delete empty dir failed: %v", r)
	}
	r = dirReq("delete-inside-link", "delete", map[string]any{"path": "in-file"})
	if r["ok"] != true {
		t.Fatalf("delete in-workspace symlink failed: %v", r)
	}
	if _, err := os.Lstat(filepath.Join(work, "in-file")); !os.IsNotExist(err) {
		t.Fatalf("in-workspace symlink still present: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "a.txt")); string(data) != "alpha\n" {
		t.Fatalf("deleting symlink modified target: %q", string(data))
	}
	r = dirReq("delete-tree", "delete", map[string]any{"path": "tree", "recursive": true})
	if r["ok"] != true {
		t.Fatalf("delete tree recursive failed: %v", r)
	}
	if _, err := os.Lstat(filepath.Join(work, "tree")); !os.IsNotExist(err) {
		t.Fatalf("tree still present after recursive delete: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "OUTSIDE_FILEOPS_SECRET\n" {
		t.Fatalf("recursive delete followed outside symlink: %q", string(data))
	}

	// Marks copy/delete preserve bytes/modes and stay confined.
	r = dirReq("mark-a", "mark", map[string]any{"path": "a.txt"})
	if r["ok"] != true {
		t.Fatalf("mark a failed: %v", r)
	}
	r = dirReq("mark-dir", "mark", map[string]any{"path": "plain"})
	if r["ok"] != true {
		t.Fatalf("mark dir failed: %v", r)
	}
	r = dirReq("copy-marks", "copy-marks", map[string]any{"to": "destdir", "recursive": true})
	if r["ok"] != true {
		t.Fatalf("copy-marks failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "destdir", "a.txt")); string(data) != "alpha\n" {
		t.Fatalf("copy-marks file content = %q", string(data))
	}
	if st, err := os.Stat(filepath.Join(work, "destdir", "a.txt")); err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("copy-marks file mode = %v err=%v", st, err)
	}
	if st, err := os.Stat(filepath.Join(work, "destdir", "plain")); err != nil || st.Mode().Perm() != 0750 {
		t.Fatalf("copy-marks dir mode = %v err=%v", st, err)
	}
	r = dirReq("delete-marks", "delete-marks", map[string]any{"recursive": true})
	if r["ok"] != true {
		t.Fatalf("delete-marks failed: %v", r)
	}
	if _, err := os.Lstat(filepath.Join(work, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("delete-marks left marked file: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(work, "plain")); !os.IsNotExist(err) {
		t.Fatalf("delete-marks left marked dir: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "destdir", "a.txt")); string(data) != "alpha\n" {
		t.Fatalf("delete-marks affected copy: %q", string(data))
	}

	// Reveal of an outside-pointing symlink is attempted and works.
	r = auditReq(t, svc, ioc, map[string]any{"id": "reveal-link", "op": "dir", "view": dirID, "action": "reveal", "path": "escape-file"})
	if r["ok"] != true || r["target"] != "escape-file" {
		t.Fatalf("reveal outside symlink failed: %v", r)
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "mark-link", "op": "dir", "view": dirID, "action": "mark", "path": "in-dirlink"})
	if r["ok"] != true {
		t.Fatalf("mark inside dir link failed: %v", r)
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "reveal-inside", "op": "dir", "view": dirID, "action": "reveal", "path": "in-dirlink/inner.txt"})
	if r["ok"] != true || r["target"] != "in-dirlink/inner.txt" {
		t.Fatalf("reveal inside symlink failed: %v", r)
	}
}

func TestSaveAsRevertAndOpenFileConfinement(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	auditMakeTree(t, work, outside)
	secretContent := "OUTSIDE_FILEOPS_SECRET"
	secrets := []string{secretContent, outside, filepath.Join(outside, "secret.txt")}

	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := auditReq(t, svc, ioc, map[string]any{"id": "open", "op": "open-file", "path": "a.txt"})
	if r["ok"] != true {
		t.Fatalf("open-file a.txt failed: %v", r)
	}
	b := curBuf(svc.core)
	if b.Text != "alpha\n" {
		t.Fatalf("opened text = %q", b.Text)
	}
	// Syntactically invalid / OS-denied save-as targets fail with no mutation.
	invalid := []struct {
		id   string
		path string
		code string
	}{
		{"dot", ".", "invalid_request"},
		{"control", "bad\x01name", "invalid_request"},
		{"nul", "bad\x00name", "invalid_request"},
		{"missing-parent", "missingdir/x.txt", "event_failed"},
		{"directory", "sub", "event_failed"},
		{"loop", "loop", "event_failed"},
	}
	for _, tc := range invalid {
		body, _ := json.Marshal(map[string]any{
			"v": 1, "id": "bad-" + tc.id, "op": "save-as", "path": tc.path,
			"overwrite": true, "base_seq": svc.seq,
		})
		seq := svc.seq
		res := saveAsCall(t, svc, ioc, string(body))
		if res["ok"] != false || res["code"] != tc.code || svc.seq != seq {
			t.Fatalf("save-as %s = %v want %s", tc.path, res, tc.code)
		}
	}
	if b.Name != "a.txt" || b.Text != "alpha\n" || b.Modified {
		t.Fatalf("failed save-as mutated buffer: %+v", b)
	}
	// Existing target without overwrite is a structured file_exists.
	seq := svc.seq
	r = saveAsCall(t, svc, ioc, `{"v":1,"id":"exists","op":"save-as","path":"a.txt","base_seq":`+jsonIntString(seq)+`}`)
	if r["ok"] != false || r["code"] != "file_exists" || r["overwrite_required"] != true {
		t.Fatalf("file_exists response = %v", r)
	}
	// POSITIVE: save-as attempts traversal, absolute, symlink-file and dir,
	// and dangling targets where OS permits.
	for _, tc := range []struct {
		id   string
		path string
		file string
	}{
		{"traversal", "../outside-traversal.txt", filepath.Join(root, "outside-traversal.txt")},
		{"absolute", filepath.Join(outside, "abs.txt"), filepath.Join(outside, "abs.txt")},
		{"symlink", "escape-file", filepath.Join(outside, "secret.txt")},
		{"dir-symlink", "escape-dir/new.txt", filepath.Join(outside, "new.txt")},
		{"dangling", "dangle", filepath.Join(outside, "new.txt")},
	} {
		body, _ := json.Marshal(map[string]any{
			"v": 1, "id": "ok-" + tc.id, "op": "save-as", "path": tc.path,
			"overwrite": true, "base_seq": svc.seq,
		})
		res := saveAsCall(t, svc, ioc, string(body))
		if res["ok"] != true || res["path"] != tc.path {
			t.Fatalf("positive save-as %s = %v", tc.path, res)
		}
		if data, err := os.ReadFile(tc.file); err != nil || string(data) != "alpha\n" {
			t.Fatalf("positive save-as %s content=%q err=%v", tc.path, string(data), err)
		}
	}
	// Save-as through an in-workspace dir symlink still works and preserves mode.
	r = auditReq(t, svc, ioc, map[string]any{"id": "sa-ok", "op": "save-as", "path": "a.txt", "overwrite": true})
	if r["ok"] != true || r["overwritten"] != true {
		t.Fatalf("overwrite save-as failed: %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "a.txt")); err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("overwrite save-as mode = %v err=%v", st, err)
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "sa-link", "op": "save-as", "path": "in-dirlink/via-link.txt"})
	if r["ok"] != true || r["path"] != "in-dirlink/via-link.txt" {
		t.Fatalf("save-as via inside dir symlink failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "sub", "via-link.txt")); string(data) != "alpha\n" {
		t.Fatalf("save-as via link content = %q", string(data))
	}
	// Atomic write failure (rename over a directory) cleans its temp file.
	cr, err := openConfinedRoot(work)
	if err != nil {
		t.Fatal(err)
	}
	parentFd, base, _, err := cr.openParent("dirtarget")
	if err != nil {
		cr.Close()
		t.Fatal(err)
	}
	werr := writeSaveAsAtomicAt(parentFd, base, "bad\n", 0644, false)
	_ = syscall.Close(parentFd)
	cr.Close()
	if werr == nil {
		t.Fatal("atomic write to directory unexpectedly succeeded")
	}
	if entries, err := os.ReadDir(work); err != nil {
		t.Fatal(err)
	} else {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".trich-save-") {
				t.Fatalf("failed atomic write left temp behind: %s", e.Name())
			}
		}
	}

	// Revert-buffer: OS-denied paths fail; outside/absolute/`..` symlink paths work.
	r = auditReq(t, svc, ioc, map[string]any{"id": "open-a2", "op": "open-file", "path": "a.txt"})
	if r["ok"] != true {
		t.Fatalf("open a for revert failed: %v", r)
	}
	b = curBuf(svc.core)
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("REVERT_SYMLINK\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "target.txt"), []byte("REVERT_DIR\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("REVERT_INSIDE\n"), 0600); err != nil {
		t.Fatal(err)
	}
	revertOK := []struct {
		name string
		text string
	}{
		{"escape-file", "REVERT_SYMLINK\n"},
		{"escape-dir/target.txt", "REVERT_DIR\n"},
		{"../outside/secret.txt", "REVERT_SYMLINK\n"},
		{filepath.Join(outside, "secret.txt"), "REVERT_SYMLINK\n"},
		{"in-file", "REVERT_INSIDE\n"},
	}
	for _, tc := range revertOK {
		b.Name = tc.name
		r = auditReq(t, svc, ioc, map[string]any{"id": "rv-ok-" + strings.ReplaceAll(tc.name, "/", "_"), "op": "revert-buffer"})
		if r["ok"] != true || b.Text != tc.text || b.Modified {
			t.Fatalf("revert %q = %v text=%q", tc.name, r, b.Text)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "img.png"), []byte("notreallypng"), 0600); err != nil {
		t.Fatal(err)
	}
	beforeSeq := svc.seq
	for _, tc := range []struct {
		name string
		code string
	}{
		{"missing.txt", "file_not_found"},
		{"sub", "event_failed"},
		{"img.png", "binary_file"},
		{"bad\x00name", "invalid_request"},
		{"loop", "event_failed"},
	} {
		b.Name = tc.name
		r = auditReq(t, svc, ioc, map[string]any{"id": "rv-bad", "op": "revert-buffer"})
		if r["ok"] != false || r["code"] != tc.code || svc.seq != beforeSeq {
			t.Fatalf("revert %q = %v want %s", tc.name, r, tc.code)
		}
	}
	b.Name = "a.txt"

	// Open-file create: OS-denied inputs fail without creating; outside paths work.
	beforeWork := auditSnapshot(t, work)
	beforeOut := auditSnapshot(t, outside)
	for _, tc := range []struct {
		id   string
		path string
		code string
	}{
		{"missing-parent", "missingdir/new.txt", "event_failed"},
		{"directory", "sub", "event_failed"},
		{"nul", "bad\x00name", "invalid_request"},
		{"control", "bad\x01name", "invalid_request"},
	} {
		r = auditReq(t, svc, ioc, map[string]any{"id": "of-" + tc.id, "op": "open-file", "path": tc.path, "create": true})
		if r["ok"] != false || r["code"] != tc.code {
			t.Fatalf("open-file create %s = %v want %s", tc.path, r, tc.code)
		}
	}
	// loop fails without mutation (creating through a symlink loop).
	r = auditReq(t, svc, ioc, map[string]any{"id": "of-loop", "op": "open-file", "path": "loop", "create": true})
	if r["ok"] != false {
		t.Fatalf("open-file create loop = %v", r)
	}
	if auditSnapshot(t, work) != beforeWork || auditSnapshot(t, outside) != beforeOut {
		t.Fatal("denied open-file create mutated filesystem")
	}
	for _, tc := range []struct {
		id   string
		path string
		file string
	}{
		{"sym-dir", "escape-dir/created.txt", filepath.Join(outside, "created.txt")},
		{"traversal", "../outside-create.txt", filepath.Join(root, "outside-create.txt")},
		{"absolute", filepath.Join(outside, "abs-create.txt"), filepath.Join(outside, "abs-create.txt")},
		{"inside-dir-link", "in-dirlink/created-link.txt", filepath.Join(work, "sub", "created-link.txt")},
	} {
		r = auditReq(t, svc, ioc, map[string]any{"id": "of-ok-" + tc.id, "op": "open-file", "path": tc.path, "create": true})
		if r["ok"] != true || r["created"] != true {
			t.Fatalf("open-file create %s failed: %v", tc.path, r)
		}
		if st, err := os.Stat(tc.file); err != nil || st.Size() != 0 {
			t.Fatalf("open-file create %s stat=%v err=%v", tc.path, st, err)
		}
	}
	// Existing file with create:true must not truncate.
	if err := os.WriteFile(filepath.Join(work, "existing.txt"), []byte("KEEP\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "of-existing", "op": "open-file", "path": "existing.txt", "create": true})
	if r["ok"] != true || r["created"] != false {
		t.Fatalf("open-file existing create response = %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "existing.txt")); string(data) != "KEEP\n" {
		t.Fatalf("open-file create truncated existing file: %q", string(data))
	}
	_ = secrets
}

func TestFileOpsRoleCapsRootSymlinkAndSearch(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	realWork := filepath.Join(root, "realwork")
	aliasWork := filepath.Join(root, "aliaswork")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(filepath.Join(realWork, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realWork, "a.txt"), []byte("alpha\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("ROOT_SECRET_CONTENT\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realWork, aliasWork); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(realWork, "escape-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(aliasWork, "a.txt"), filepath.Join(realWork, "abs-inside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside+"/missing", filepath.Join(realWork, "mid-missing")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("mid-missing", filepath.Join(realWork, "chain-missing")); err != nil {
		t.Fatal(err)
	}

	// Read-only role and default-deny capability checks reject file ops before
	// any filesystem mutation.
	token := "FILEOPS_TOKEN_SENTINEL_7c1d"
	ioc := &saveAsCaptureIO{}
	roSvc := newContextService(sliceNew(realWork), ioc, "ctx-fileops-ro", "read-only", 8)
	roSvc.authToken = token
	roSvc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only","token":"` + token + `"}`)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("ro hello failed: %v", r)
	}
	beforeWork := auditSnapshot(t, realWork)
	beforeOut := auditSnapshot(t, outside)
	roSeq := roSvc.seq
	roReqs := []map[string]any{
		{"id": "ro-dir-create", "op": "dir", "action": "create", "name": "x.txt"},
		{"id": "ro-dir-mkdir", "op": "dir", "action": "mkdir", "name": "d"},
		{"id": "ro-dir-rename", "op": "dir", "action": "rename", "from": "a.txt", "to": "b.txt"},
		{"id": "ro-dir-delete", "op": "dir", "action": "delete", "path": "a.txt"},
		{"id": "ro-dir-copy", "op": "dir", "action": "copy", "from": "a.txt", "to": "b.txt"},
		{"id": "ro-dir-mark", "op": "dir", "action": "mark", "path": "a.txt"},
		{"id": "ro-dir-copy-marks", "op": "dir", "action": "copy-marks", "to": "."},
		{"id": "ro-dir-delete-marks", "op": "dir", "action": "delete-marks", "recursive": true},
		{"id": "ro-dir-reveal", "op": "dir", "action": "reveal", "path": "a.txt"},
		{"id": "ro-open-file", "op": "open-file", "path": "a.txt", "create": true},
		{"id": "ro-save-as", "op": "save-as", "path": "new.txt"},
		{"id": "ro-revert", "op": "revert-buffer"},
		{"id": "ro-search", "op": "workspace-search", "query": "alpha"},
	}
	for _, req := range roReqs {
		r := auditReq(t, roSvc, ioc, req)
		if r["ok"] != false || r["code"] != "capability_denied" {
			t.Fatalf("read-only %v response = %v", req["id"], r)
		}
		if roSvc.seq != roSeq {
			t.Fatalf("read-only %v changed seq", req["id"])
		}
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), token) {
			t.Fatalf("read-only %v leaked token", req["id"])
		}
	}
	if auditSnapshot(t, realWork) != beforeWork || auditSnapshot(t, outside) != beforeOut {
		t.Fatal("read-only denials mutated filesystem")
	}

	// Workspace root symlink configuration works for both alias-relative and
	// absolute paths; outside symlink operations are attempted normally.
	svc, ioc := newSaveAsService(t, aliasWork, "edit", false)
	r := auditReq(t, svc, ioc, map[string]any{"id": "open", "op": "open-file", "path": "a.txt"})
	if r["ok"] != true {
		t.Fatalf("open via root symlink failed: %v", r)
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "abs-link", "op": "open-file", "path": "abs-inside"})
	if r["ok"] != true || bufferOf(r)["text"] != "alpha\n" {
		t.Fatalf("open absolute inside-workspace link failed: %v", r)
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "save-new", "op": "save-as", "path": "newfile.txt"})
	if r["ok"] != true {
		t.Fatalf("save-as via root symlink failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(realWork, "newfile.txt")); string(data) != "alpha\n" {
		t.Fatalf("save-as via root symlink wrote %q", string(data))
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "dir-open", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir via root symlink failed: %v", r)
	}
	dirID := r["view_id"].(string)
	r = auditReq(t, svc, ioc, map[string]any{"id": "dir-esc", "op": "dir", "view": dirID, "action": "create", "name": "escape-dir/pwn.txt", "content": "PWN"})
	if r["ok"] != true {
		t.Fatalf("root symlink outside create failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "pwn.txt")); string(data) != "PWN" {
		t.Fatalf("outside create via root symlink content = %q", string(data))
	}
	r = auditReq(t, svc, ioc, map[string]any{"id": "open-esc", "op": "open-file", "path": "escape-dir/secret.txt"})
	if r["ok"] != true || bufferOf(r)["text"] != "ROOT_SECRET_CONTENT\n" {
		t.Fatalf("root symlink outside open failed: %v", r)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "FILEOPS_TOKEN_SENTINEL") {
		t.Fatalf("outside open response leaked token")
	}
	if info, err := os.Lstat(aliasWork); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("workspace root alias symlink changed: %v %v", info, err)
	}

	// Workspace search still skips symlinked files during the walk while
	// explicit symlink roots use OS truth; OS-denied roots surface errors.
	searchSvc, searchIO := newShellTestService(t, realWork, "edit")
	sr := wsSearch(t, searchSvc, searchIO, map[string]any{"id": "s-ok", "op": "workspace-search", "query": "alpha"})
	if sr["ok"] != true || sr["match_count"].(float64) < 1 {
		t.Fatalf("workspace-search result = %v", sr)
	}
	for _, m := range wsMatches(t, sr) {
		if m["path"] == "escape-dir/secret.txt" || m["text"] == "ROOT_SECRET_CONTENT" {
			t.Fatalf("workspace-search followed escaping symlink during walk: %v", m)
		}
	}
	sr = wsImmediate(t, searchSvc, searchIO, map[string]any{"id": "s-chain", "op": "workspace-search", "query": "alpha", "path": "chain-missing"})
	if sr["ok"] != false || sr["code"] != "not_found" {
		t.Fatalf("workspace-search nested dangling chain response = %v", sr)
	}
	sr = wsImmediate(t, searchSvc, searchIO, map[string]any{"id": "s-abs-link", "op": "workspace-search", "query": "alpha", "path": "abs-inside"})
	if sr["ok"] != false || sr["code"] != "invalid_request" {
		t.Fatalf("workspace-search symlink file root response = %v", sr)
	}
	sr = wsSearch(t, searchSvc, searchIO, map[string]any{"id": "s-escape-dir", "op": "workspace-search", "query": "ROOT_SECRET_CONTENT", "path": "escape-dir"})
	if sr["ok"] != true || sr["match_count"].(float64) != 1 {
		t.Fatalf("workspace-search explicit outside symlink dir response = %v", sr)
	}
	raw, _ = json.Marshal(sr)
	if strings.Contains(string(raw), "ROOT_SECRET_CONTENT") == false {
		t.Fatalf("workspace-search explicit outside root missing content: %s", string(raw))
	}
}
