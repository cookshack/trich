package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestChmodModeGrammarMatchesElectronCoreutilsSemantics(t *testing.T) {
	t.Parallel()
	numeric := []struct {
		spec string
		want uint32
	}{
		{"0644", 0o644},
		{"644", 0o644},
		{"0", 0o000},
		{"4755", 0o4755},
		{"7777", 0o7777},
	}
	for _, tc := range numeric {
		got, err := parseChmodMode(tc.spec, false, 0o022)
		if err != nil {
			t.Fatalf("parseChmodMode(%q): %v", tc.spec, err)
		}
		if got != tc.want {
			t.Fatalf("parseChmodMode(%q) = %04o, want %04o", tc.spec, got, tc.want)
		}
	}
	cases := []struct {
		mode  uint32
		spec  string
		isDir bool
		umask uint32
		want  uint32
	}{
		{0o644, "u+x", false, 0o022, 0o744},
		{0o644, "a+x", false, 0o022, 0o755},
		{0o644, "+x", false, 0o022, 0o755},
		{0o644, "+x", false, 0o077, 0o744},
		{0o640, "u+r-w", false, 0o022, 0o440},
		{0o750, "u=g+o", false, 0o022, 0o550},
		{0o750, "g=u", false, 0o022, 0o770},
		{0o750, "a=r", false, 0o022, 0o444},
		{0o750, "=", false, 0o022, 0o000},
		{0o2750, "=", true, 0o022, 0o2000},
		{0o755, "u=rw,g=r,o=", false, 0o022, 0o640},
		{0o644, "u+s", false, 0o022, 0o4644},
		{0o755, "u+s", true, 0o022, 0o4755},
		{0o755, "g+s", true, 0o022, 0o2755},
		{0o644, "o+t", false, 0o022, 0o1644},
		{0o644, "+t", false, 0o022, 0o1644},
		{0o644, "o+s", false, 0o022, 0o644},
		{0o644, "u+t", false, 0o022, 0o644},
		{0o644, "u+x,go+X", false, 0o022, 0o755},
		{0o644, "go+X", false, 0o022, 0o644},
		{0o700, "a+X", true, 0o022, 0o711},
		{0o644, "u=rwX", false, 0o022, 0o644},
		{0o666, "g-w,o-r", false, 0o022, 0o642},
		{0o4755, "u=rwx,g=rx,o=rx", false, 0o022, 0o755},
		{0o644, "u+r,g+w", false, 0o022, 0o664},
		{0o644, "u+", false, 0o022, 0o644},
		{0o644, "a+", false, 0o022, 0o644},
	}
	for _, tc := range cases {
		got, err := updateChmodSymbolic(tc.mode, tc.spec, tc.isDir, tc.umask)
		if err != nil {
			t.Fatalf("updateChmodSymbolic(%q) from %04o: %v", tc.spec, tc.mode, err)
		}
		if got != tc.want {
			t.Fatalf("mode %q from %04o dir=%v umask=%04o = %04o, want %04o",
				tc.spec, tc.mode, tc.isDir, tc.umask, got, tc.want)
		}
		zero, err := parseChmodMode(tc.spec, tc.isDir, tc.umask)
		if err != nil {
			t.Fatalf("parseChmodMode(%q): %v", tc.spec, err)
		}
		fromZero, _ := updateChmodSymbolic(0, tc.spec, tc.isDir, tc.umask)
		if zero != fromZero {
			t.Fatalf("parseChmodMode(%q) = %04o, want %04o", tc.spec, zero, fromZero)
		}
	}
	bad := []string{
		"", "u", "u+q", "u+r,", ",u+r", "u+r,,g+w", "08", "888",
		"10000", "u+r;g+w", "u+\x00x", "u+\n", " ", "u+rw!",
		"u+rw!g+r",
	}
	for _, spec := range bad {
		if _, err := parseChmodMode(spec, false, 0o022); err == nil {
			t.Fatalf("parseChmodMode(%q) succeeded, want error", spec)
		}
	}
	long := strings.Repeat("u+x,", 80) + "u+x"
	if _, err := parseChmodMode(long, false, 0o022); err == nil {
		t.Fatalf("oversized mode accepted")
	}
}

func TestDirChmodTouchLinkReadOnlyDenial(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE_SECRET\n"), 0600); err != nil {
		t.Fatal(err)
	}
	token := "DIR_FILEOPS_TOKEN_SENTINEL_41ab"
	ioc := &saveAsCaptureIO{}
	roSvc := newContextService(sliceNew(work), ioc, "ctx-dir-fileops-ro", "read-only", 8)
	roSvc.authToken = token
	roSvc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only","token":"` + token + `"}`)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("ro hello failed: %v", r)
	}
	beforeWork := auditSnapshot(t, work)
	beforeOut := auditSnapshot(t, outside)
	roSeq := roSvc.seq
	roReqs := []map[string]any{
		{"id": "ro-chmod", "op": "dir", "action": "chmod", "path": "a.txt", "mode": "0777"},
		{"id": "ro-touch", "op": "dir", "action": "touch", "path": "a.txt"},
		{"id": "ro-link", "op": "dir", "action": "link", "target": "a.txt", "to": "newlink"},
	}
	for _, req := range roReqs {
		r := auditReq(t, roSvc, ioc, req)
		if r["ok"] != false || r["code"] != "capability_denied" {
			t.Fatalf("read-only %v response = %v", req["id"], r)
		}
		if roSvc.seq != roSeq {
			t.Fatalf("read-only %v changed seq", req["id"])
		}
	}
	if auditSnapshot(t, work) != beforeWork || auditSnapshot(t, outside) != beforeOut {
		t.Fatal("read-only denials mutated filesystem")
	}
	if strings.Contains(ioc.allText(), token) {
		t.Fatalf("read-only responses leaked token: %s", ioc.allText())
	}
}

func makeDirFileOpsTree(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{
		filepath.Join(work, "sub"),
		filepath.Join(work, "tree"),
		filepath.Join(outside, "outdir"),
	} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(work, "a.txt"):            "alpha\n",
		filepath.Join(work, "b.txt"):            "bravo\n",
		filepath.Join(work, "sub", "inner.txt"): "inner\n",
		filepath.Join(work, "tree", "x.txt"):    "x\n",
		filepath.Join(outside, "secret.txt"):    "OUTSIDE_SECRET\n",
	}
	for p, body := range files {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(work, "a.txt"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(work, "sub"), 0750); err != nil {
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
		filepath.Join(work, "deep"):           "sub",
	}
	for link, target := range links {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(work, "fifo"), 0644); err != nil {
		t.Logf("mkfifo unavailable: %v", err)
	}
	return work, outside
}

func TestDirChmodSemanticsErrorsNoMutationAndStale(t *testing.T) {
	t.Parallel()
	work, outside := makeDirFileOpsTree(t)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	oldUmask := syscall.Umask(0o022)
	defer syscall.Umask(oldUmask)
	r := auditReq(t, svc, ioc, map[string]any{"id": "od", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	seq := svc.seq
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		req := map[string]any{"id": id, "op": "dir", "view": dirID, "action": action, "base_seq": seq}
		for k, v := range fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] == true {
			seq = svc.seq
		}
		return res
	}
	secrets := []string{"OUTSIDE_SECRET"}
	deny := func(label string, fields map[string]any, codes ...string) map[string]any {
		beforeEvents := len(ioc.events)
		req := map[string]any{"id": label, "op": "dir", "view": dirID, "action": "chmod"}
		for k, v := range fields {
			req[k] = v
		}
		if _, ok := req["base_seq"]; ok == false {
			req["base_seq"] = seq
		}
		res := auditAssertDenied(t, svc, ioc, work, outside, secrets, label, req, codes...)
		if len(ioc.events) != beforeEvents {
			t.Fatalf("%s: denied op published events", label)
		}
		return res
	}

	r = dirReq("chmod-octal", "chmod", map[string]any{"path": "a.txt", "mode": "0640"})
	if r["ok"] != true || r["target"] != "a.txt" || r["mode"] != "0640" {
		t.Fatalf("chmod octal response = %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "a.txt")); err != nil || st.Mode().Perm() != 0640 {
		t.Fatalf("a.txt mode = %v err=%v", st, err)
	}
	r = dirReq("chmod-symbolic", "chmod", map[string]any{"path": "a.txt", "mode": "u+x,g-w,o-r"})
	if r["ok"] != true || r["mode"] != "0740" {
		t.Fatalf("chmod symbolic response = %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "a.txt")); err != nil || st.Mode().Perm() != 0740 {
		t.Fatalf("a.txt symbolic mode = %v err=%v", st, err)
	}
	r = dirReq("chmod-dir", "chmod", map[string]any{"path": "sub", "mode": "a+X"})
	if r["ok"] != true || r["mode"] != "0751" {
		t.Fatalf("chmod dir response = %v", r)
	}
	r = dirReq("chmod-in-file", "chmod", map[string]any{"path": "in-file", "mode": "0604"})
	if r["ok"] != true || r["mode"] != "0604" {
		t.Fatalf("chmod in-workspace symlink response = %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "a.txt")); err != nil || st.Mode().Perm() != 0604 {
		t.Fatalf("a.txt via symlink mode = %v err=%v", st, err)
	}
	if li, err := os.Lstat(filepath.Join(work, "in-file")); err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("in-file no longer symlink: %v err=%v", li, err)
	}
	r = dirReq("chmod-umask-explicit", "chmod", map[string]any{"path": "b.txt", "mode": "a+x"})
	if r["ok"] != true || r["mode"] != "0711" {
		t.Fatalf("chmod a+x response = %v", r)
	}

	deny("chmod-invalid-symbolic", map[string]any{"path": "a.txt", "mode": "u+q"}, "invalid_request")
	deny("chmod-invalid-octal", map[string]any{"path": "a.txt", "mode": "088"}, "invalid_request")
	deny("chmod-invalid-empty", map[string]any{"path": "a.txt", "mode": ""}, "invalid_request")
	deny("chmod-invalid-control", map[string]any{"path": "a.txt", "mode": "u+x\x00DIR_FILEOPS_TOKEN_SENTINEL_41ab"}, "invalid_request")
	deny("chmod-missing-mode", map[string]any{"path": "a.txt"}, "invalid_request")
	deny("chmod-missing-path", map[string]any{"path": "missing.txt", "mode": "0777"}, "not_found")
	// OS-denied targets fail without mutating outside files.
	deny("chmod-dangle", map[string]any{"path": "dangle", "mode": "0777"}, "not_found")
	deny("chmod-chain", map[string]any{"path": "chain", "mode": "0777"}, "not_found")
	deny("chmod-loop", map[string]any{"path": "loop", "mode": "0777"}, "event_failed")
	deny("chmod-control-path", map[string]any{"path": "bad\x00name", "mode": "0777"}, "invalid_path")
	deny("chmod-newline-path", map[string]any{"path": "bad\nname", "mode": "0777"}, "invalid_path")
	deny("chmod-root", map[string]any{"path": ".", "mode": "0777"}, "invalid_path")
	if _, err := os.Lstat(filepath.Join(work, "fifo")); err == nil {
		deny("chmod-fifo", map[string]any{"path": "fifo", "mode": "0777"}, "invalid_path")
	}
	// POSITIVE: outside-workspace paths (symlink file, symlink dir, traversal,
	// absolute) are attempted and modify the OS target.
	for _, tc := range []struct {
		id   string
		path string
	}{
		{"chmod-escape-file", "escape-file"},
		{"chmod-escape-child", "escape-dir/secret.txt"},
		{"chmod-traversal", "../outside/secret.txt"},
		{"chmod-absolute", filepath.Join(outside, "secret.txt")},
	} {
		res := dirReq(tc.id, "chmod", map[string]any{"path": tc.path, "mode": "0777"})
		if res["ok"] != true || res["mode"] != "0777" {
			t.Fatalf("%s response = %v", tc.id, res)
		}
	}
	if st, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil || st.Mode().Perm() != 0777 {
		t.Fatalf("outside secret mode = %v err=%v, want 0777", st, err)
	}
	beforeSeq := svc.seq
	beforeMode := statPerm(t, filepath.Join(work, "a.txt"))
	deny("chmod-stale", map[string]any{"path": "a.txt", "mode": "0777", "base_seq": beforeSeq - 1}, "conflict")
	if svc.seq != beforeSeq || statPerm(t, filepath.Join(work, "a.txt")) != beforeMode {
		t.Fatalf("stale chmod mutated state/mode")
	}
}

func TestDirTouchSemanticsErrorsNoMutationAndStale(t *testing.T) {
	t.Parallel()
	work, outside := makeDirFileOpsTree(t)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := auditReq(t, svc, ioc, map[string]any{"id": "od", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	seq := svc.seq
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		req := map[string]any{"id": id, "op": "dir", "view": dirID, "action": action, "base_seq": seq}
		for k, v := range fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] == true {
			seq = svc.seq
		}
		return res
	}
	secrets := []string{"OUTSIDE_SECRET"}
	deny := func(label string, fields map[string]any, codes ...string) map[string]any {
		beforeEvents := len(ioc.events)
		req := map[string]any{"id": label, "op": "dir", "view": dirID, "action": "touch"}
		for k, v := range fields {
			req[k] = v
		}
		if _, ok := req["base_seq"]; ok == false {
			req["base_seq"] = seq
		}
		res := auditAssertDenied(t, svc, ioc, work, outside, secrets, label, req, codes...)
		if len(ioc.events) != beforeEvents {
			t.Fatalf("%s: denied op published events", label)
		}
		return res
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(work, "a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	beforeContent := fileContent(t, filepath.Join(work, "a.txt"))
	beforeMode := statPerm(t, filepath.Join(work, "a.txt"))
	r = dirReq("touch", "touch", map[string]any{"path": "a.txt"})
	if r["ok"] != true || r["target"] != "a.txt" {
		t.Fatalf("touch response = %v", r)
	}
	st, err := os.Stat(filepath.Join(work, "a.txt"))
	if err != nil || st.ModTime().Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("touch did not update mtime: %v err=%v", st, err)
	}
	if st.Mode().Perm() != beforeMode || fileContent(t, filepath.Join(work, "a.txt")) != beforeContent {
		t.Fatalf("touch changed mode/content")
	}
	if err := os.Chtimes(filepath.Join(work, "sub"), old, old); err != nil {
		t.Fatal(err)
	}
	r = dirReq("touch-dir", "touch", map[string]any{"path": "sub"})
	if r["ok"] != true {
		t.Fatalf("touch dir response = %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "sub")); err != nil || st.ModTime().Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("touch dir mtime not updated: %v err=%v", st, err)
	}
	if err := os.Chtimes(filepath.Join(work, "a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	r = dirReq("touch-link", "touch", map[string]any{"path": "in-file"})
	if r["ok"] != true {
		t.Fatalf("touch in-workspace symlink response = %v", r)
	}
	if st, err := os.Stat(filepath.Join(work, "a.txt")); err != nil || st.ModTime().Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("touch via symlink did not update target mtime: %v err=%v", st, err)
	}

	outsideOld := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(filepath.Join(outside, "secret.txt"), outsideOld, outsideOld); err != nil {
		t.Fatal(err)
	}
	deny("touch-missing", map[string]any{"path": "missing.txt"}, "not_found")
	deny("touch-dangle", map[string]any{"path": "dangle"}, "not_found")
	deny("touch-chain", map[string]any{"path": "chain"}, "not_found")
	deny("touch-loop", map[string]any{"path": "loop"}, "event_failed")
	deny("touch-control", map[string]any{"path": "bad\x00name"}, "invalid_path")
	deny("touch-newline", map[string]any{"path": "bad\nname"}, "invalid_path")
	deny("touch-root", map[string]any{"path": "."}, "invalid_path")
	if _, err := os.Lstat(filepath.Join(work, "fifo")); err == nil {
		deny("touch-fifo", map[string]any{"path": "fifo"}, "invalid_path")
	}
	for _, tc := range []struct {
		id   string
		path string
	}{
		{"touch-escape-file", "escape-file"},
		{"touch-escape-child", "escape-dir/secret.txt"},
		{"touch-traversal", "../outside/secret.txt"},
		{"touch-absolute", filepath.Join(outside, "secret.txt")},
	} {
		res := dirReq(tc.id, "touch", map[string]any{"path": tc.path})
		if res["ok"] != true {
			t.Fatalf("%s response = %v", tc.id, res)
		}
	}
	if st, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil || st.ModTime().Before(outsideOld.Add(time.Minute)) {
		t.Fatalf("positive touch did not update outside mtime: %v err=%v", st, err)
	}
	if err := os.Chtimes(filepath.Join(work, "a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	beforeSeq := svc.seq
	beforeMtime := statMtime(t, filepath.Join(work, "a.txt"))
	deny("touch-stale", map[string]any{"path": "a.txt", "base_seq": beforeSeq - 1}, "conflict")
	if svc.seq != beforeSeq || !statMtime(t, filepath.Join(work, "a.txt")).Equal(beforeMtime) {
		t.Fatalf("stale touch mutated state/mtime")
	}
}

func TestDirLinkSemanticsErrorsNoMutationAndStale(t *testing.T) {
	t.Parallel()
	work, outside := makeDirFileOpsTree(t)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := auditReq(t, svc, ioc, map[string]any{"id": "od", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	seq := svc.seq
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		req := map[string]any{"id": id, "op": "dir", "view": dirID, "action": action, "base_seq": seq}
		for k, v := range fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] == true {
			seq = svc.seq
		}
		return res
	}
	secrets := []string{"OUTSIDE_SECRET"}
	deny := func(label string, fields map[string]any, codes ...string) map[string]any {
		beforeEvents := len(ioc.events)
		req := map[string]any{"id": label, "op": "dir", "view": dirID, "action": "link"}
		for k, v := range fields {
			req[k] = v
		}
		if _, ok := req["base_seq"]; ok == false {
			req["base_seq"] = seq
		}
		res := auditAssertDenied(t, svc, ioc, work, outside, secrets, label, req, codes...)
		if len(ioc.events) != beforeEvents {
			t.Fatalf("%s: denied op published events", label)
		}
		return res
	}

	r = dirReq("link", "link", map[string]any{"target": "a.txt", "to": "linked.txt"})
	if r["ok"] != true || r["target"] != "linked.txt" || r["link_target"] != "a.txt" {
		t.Fatalf("link response = %v", r)
	}
	if li, err := os.Lstat(filepath.Join(work, "linked.txt")); err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("linked.txt not symlink: %v err=%v", li, err)
	}
	if target, err := os.Readlink(filepath.Join(work, "linked.txt")); err != nil || target != "a.txt" {
		t.Fatalf("linked.txt target = %q err=%v", target, err)
	}
	if fileContent(t, filepath.Join(work, "linked.txt")) != "alpha\n" {
		t.Fatalf("linked.txt content mismatch")
	}
	r = dirReq("link-nested", "link", map[string]any{"target": "a.txt", "to": "sub/alink.txt"})
	if r["ok"] != true || r["target"] != "sub/alink.txt" {
		t.Fatalf("nestex link response = %v", r)
	}
	if target, err := os.Readlink(filepath.Join(work, "sub", "alink.txt")); err != nil || target != "../a.txt" {
		t.Fatalf("sub/alink.txt target = %q err=%v", target, err)
	}
	if fileContent(t, filepath.Join(work, "sub", "alink.txt")) != "alpha\n" {
		t.Fatalf("sub/alink.txt content mismatch")
	}
	r = dirReq("link-from-to", "link", map[string]any{"from": "a.txt", "to": "alias.txt"})
	if r["ok"] != true || r["link_target"] != "a.txt" {
		t.Fatalf("from/to link response = %v", r)
	}
	// Destination through an in-workspace directory symlink stores the relative
	// target from the link directory (Bred Path.relative lexical relation).
	r = dirReq("link-through-dir", "link", map[string]any{"target": "a.txt", "to": "deep/through.txt"})
	if r["ok"] != true || r["target"] != "deep/through.txt" {
		t.Fatalf("symlinked-dir link response = %v", r)
	}
	if target, err := os.Readlink(filepath.Join(work, "sub", "through.txt")); err != nil || target != "../a.txt" {
		t.Fatalf("deep/through.txt target = %q err=%v", target, err)
	}
	if fileContent(t, filepath.Join(work, "deep", "through.txt")) != "alpha\n" {
		t.Fatalf("deep/through.txt content mismatch")
	}
	r = dirReq("link-dangling", "link", map[string]any{"target": "missing-target.txt", "to": "dangling.txt"})
	if r["ok"] != true {
		t.Fatalf("confined dangling link response = %v", r)
	}
	if _, err := os.Stat(filepath.Join(work, "dangling.txt")); !os.IsNotExist(err) {
		t.Fatalf("dangling link unexpectedly resolved: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(work, "dangling.txt")); err != nil || target != "missing-target.txt" {
		t.Fatalf("dangling link target = %q err=%v", target, err)
	}

	// Selected existing entry as target with path as destination.
	rec := svc.vm.byDirPath["."]
	for i, e := range displayDirEntries(rec.Dir) {
		if e.Path == "b.txt" {
			r = dirReq("select-b", "select", map[string]any{"index": i})
			if r["ok"] != true {
				t.Fatalf("select b.txt failed: %v", r)
			}
			break
		}
	}
	r = dirReq("link-selected", "link", map[string]any{"path": "from-selected.txt"})
	if r["ok"] != true || r["link_target"] != "b.txt" {
		t.Fatalf("selected link response = %v", r)
	}
	if target, err := os.Readlink(filepath.Join(work, "from-selected.txt")); err != nil || target != "b.txt" {
		t.Fatalf("from-selected.txt target = %q err=%v", target, err)
	}

	deny("link-exists", map[string]any{"target": "a.txt", "to": "a.txt"}, "already_exists")
	deny("link-exists-other", map[string]any{"target": "a.txt", "to": "b.txt"}, "already_exists")
	deny("link-exists-dangling", map[string]any{"target": "a.txt", "to": "dangling.txt"}, "already_exists")
	deny("link-target-control", map[string]any{"target": "bad\x00target", "to": "new8.txt"}, "invalid_path")
	deny("link-dest-dangle", map[string]any{"target": "a.txt", "to": "dangle"}, "already_exists")
	deny("link-dest-control", map[string]any{"target": "a.txt", "to": "bad\x00link"}, "invalid_path")
	deny("link-dest-newline", map[string]any{"target": "a.txt", "to": "bad\nlink"}, "invalid_path")
	deny("link-dest-missing-parent", map[string]any{"target": "a.txt", "to": "nodir/new12.txt"}, "not_found")
	deny("link-target-missing-parent", map[string]any{"target": "nodir/target", "to": "new13.txt"}, "not_found")
	deny("link-no-dest", map[string]any{"target": "a.txt"}, "invalid_request")
	deny("link-empty-dest", map[string]any{"path": ""}, "invalid_request")
	// POSITIVE: link targets/destinations outside the workspace are attempted.
	for _, tc := range []struct {
		id     string
		fields map[string]any
	}{
		{"link-target-escape-file", map[string]any{"target": "escape-file", "to": "new1.txt"}},
		{"link-target-escape-child", map[string]any{"target": "escape-dir/secret.txt", "to": "new2.txt"}},
		{"link-target-dangle", map[string]any{"target": "dangle", "to": "new3.txt"}},
		{"link-target-chain", map[string]any{"target": "chain", "to": "new4.txt"}},
		{"link-target-loop", map[string]any{"target": "loop", "to": "new5.txt"}},
		{"link-target-traversal", map[string]any{"target": "../outside/secret.txt", "to": "new6.txt"}},
		{"link-target-absolute", map[string]any{"target": filepath.Join(outside, "secret.txt"), "to": "new7.txt"}},
	} {
		res := dirReq(tc.id, "link", tc.fields)
		if res["ok"] != true {
			t.Fatalf("%s response = %v", tc.id, res)
		}
	}
	// Relative destination joins the target's dirname (Bred file.ln), so a
	// traversal/absolute target puts the basename link beside that target.
	if data, err := os.ReadFile(filepath.Join(outside, "new6.txt")); err != nil || string(data) != "OUTSIDE_SECRET\n" {
		t.Fatalf("outside target link content = %q err=%v", string(data), err)
	}
	for _, name := range []string{"new2.txt", "new7.txt"} {
		if _, err := os.Lstat(filepath.Join(outside, name)); err != nil {
			t.Fatalf("target-dirname relative link %s missing outside: %v", name, err)
		}
	}
	for _, tc := range []struct {
		id     string
		fields map[string]any
	}{
		{"link-dest-escape", map[string]any{"target": "a.txt", "to": "escape-dir/new9.txt"}},
		{"link-dest-traversal", map[string]any{"target": "a.txt", "to": "../outside/new10.txt"}},
		{"link-dest-absolute", map[string]any{"target": "a.txt", "to": filepath.Join(outside, "new11.txt")}},
	} {
		res := dirReq(tc.id, "link", tc.fields)
		if res["ok"] != true {
			t.Fatalf("%s response = %v", tc.id, res)
		}
	}
	for _, name := range []string{"new9.txt", "new10.txt", "new11.txt"} {
		if _, err := os.Lstat(filepath.Join(outside, name)); err != nil {
			t.Fatalf("outside link %s missing: %v", name, err)
		}
	}
	// Absolute destination stores the absolute target pathname in Bred.
	if target, err := os.Readlink(filepath.Join(outside, "new11.txt")); err != nil ||
		target != filepath.ToSlash(filepath.Join(work, "a.txt")) {
		t.Fatalf("absolute-destination symlink content = %q err=%v", target, err)
	}
	beforeSeq := svc.seq
	deny("link-stale", map[string]any{"target": "a.txt", "to": "stale-link.txt", "base_seq": beforeSeq - 1}, "conflict")
	if svc.seq != beforeSeq {
		t.Fatalf("stale link changed seq")
	}
	if _, err := os.Lstat(filepath.Join(work, "stale-link.txt")); !os.IsNotExist(err) {
		t.Fatalf("stale link created symlink: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
		t.Fatalf("outside secret missing: %v", err)
	}
}

func TestDirMetaOpsNoTokenEcho(t *testing.T) {
	t.Parallel()
	work, _ := makeDirFileOpsTree(t)
	ioc := &saveAsCaptureIO{}
	token := "DIR_META_TOKEN_SENTINEL_99ef"
	svc := newContextService(sliceNew(work), ioc, "ctx-dir-meta-token", "edit", 8)
	svc.authToken = token
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit","token":"` + token + `"}`)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	r := auditReq(t, svc, ioc, map[string]any{"id": "od", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	for i, req := range []map[string]any{
		{"id": "tok-mode", "op": "dir", "view": dirID, "action": "chmod", "path": "a.txt", "mode": "u+x," + token + "\x00"},
		{"id": "tok-path", "op": "dir", "view": dirID, "action": "touch", "path": "bad\x00" + token},
		{"id": "tok-link", "op": "dir", "view": dirID, "action": "link", "target": "a.txt", "to": token[:4] + "\n" + token},
	} {
		r = auditReq(t, svc, ioc, req)
		if r["ok"] != false {
			t.Fatalf("token request %d succeeded: %v", i, r)
		}
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), token) {
			t.Fatalf("token echoed in response %d: %s", i, raw)
		}
	}
	if strings.Contains(ioc.allText(), token) {
		t.Fatalf("token leaked in captured service output")
	}
}

func statPerm(t *testing.T, path string) os.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func statMtime(t *testing.T, path string) time.Time {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime()
}

func fileContent(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDirLinkTildeHomeAttempts(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	home := filepath.Join(root, "home")
	for _, d := range []string{work, home, filepath.Join(home, "target-dir")} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := auditReq(t, svc, ioc, map[string]any{"id": "od", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	seq := svc.seq
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		req := map[string]any{"id": id, "op": "dir", "view": dirID, "action": action, "base_seq": seq}
		for k, v := range fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] == true {
			seq = svc.seq
		}
		return res
	}

	// Link destination `~/name` expands to HOME instead of a literal `~`
	// directory under the active listing.
	r = dirReq("link-home-dest", "link", map[string]any{
		"target": "a.txt", "to": "~/home-linked.txt",
	})
	if r["ok"] != true {
		t.Fatalf("link to ~/ destination failed: %v", r)
	}
	linkPath := filepath.Join(home, "home-linked.txt")
	if li, err := os.Lstat(linkPath); err != nil || li.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("~/home-linked.txt not created as symlink: %v err=%v", li, err)
	}
	// `~/...` is an absolute destination; Bred stores the absolute target.
	if target, err := os.Readlink(linkPath); err != nil ||
		target != filepath.ToSlash(filepath.Join(work, "a.txt")) {
		t.Fatalf("~/home-linked.txt target = %q err=%v", target, err)
	}
	if _, err := os.Lstat(filepath.Join(work, "~")); !os.IsNotExist(err) {
		t.Fatalf("literal ~ directory unexpectedly created: %v", err)
	}

	// `~/...` as the link target is expanded too; a relative destination is
	// anchored to that target's dirname (HOME), with a relative link target.
	r = dirReq("link-home-target", "link", map[string]any{
		"target": "~/target-dir", "to": "home-dir-link",
	})
	if r["ok"] != true {
		t.Fatalf("link from ~/ target failed: %v", r)
	}
	if target, err := os.Readlink(filepath.Join(home, "home-dir-link")); err != nil ||
		target != "target-dir" {
		t.Fatalf("home-dir-link target = %q err=%v", target, err)
	}
	if _, err := os.Lstat(filepath.Join(work, "home-dir-link")); !os.IsNotExist(err) {
		t.Fatalf("relative destination unexpectedly created in work dir: %v", err)
	}
	// `~` alone expands to HOME with Bred's trailing-slash directory meaning:
	// the link is created inside HOME named after the target (absolute dest ->
	// absolute target content).
	if err := os.WriteFile(filepath.Join(work, "tilde-target"), []byte("t\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r = dirReq("link-bare-tilde", "link", map[string]any{
		"target": "tilde-target", "to": "~",
	})
	if r["ok"] != true {
		t.Fatalf("link to bare ~ failed: %v", r)
	}
	if target, err := os.Readlink(filepath.Join(home, "tilde-target")); err != nil ||
		target != filepath.ToSlash(filepath.Join(work, "tilde-target")) {
		t.Fatalf("bare ~ destination target = %q err=%v", target, err)
	}
	r = dirReq("link-home-mkdir", "mkdir", map[string]any{"path": "~/new-dir"})
	if r["ok"] != true {
		t.Fatalf("mkdir ~/new-dir failed: %v", r)
	}
	if st, err := os.Stat(filepath.Join(home, "new-dir")); err != nil || !st.IsDir() {
		t.Fatalf("~/new-dir not created: %v err=%v", st, err)
	}
	r = dirReq("link-home-dest-missing-parent", "link", map[string]any{
		"target": "a.txt", "to": "~/missing-parent/link.txt",
	})
	if r["ok"] == true || r["code"] != "not_found" {
		t.Fatalf("link ~/missing-parent/link.txt = %v, want not_found", r)
	}
	r = dirReq("link-home-bad-user", "link", map[string]any{
		"target": "a.txt", "to": "~/../outside-link.txt",
	})
	if r["ok"] != true {
		t.Fatalf("link ~/../outside-link.txt failed: %v", r)
	}
	if target, err := os.Readlink(filepath.Join(root, "outside-link.txt")); err != nil ||
		target != filepath.ToSlash(filepath.Join(work, "a.txt")) {
		t.Fatalf("~/../outside-link.txt target = %q err=%v", target, err)
	}
}

func TestDirLinkBredPathParity(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	home := filepath.Join(root, "home")
	for _, d := range []string{
		work, filepath.Join(work, "sub"), filepath.Join(work, "~user"),
		outside, home,
	} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for p, body := range map[string]string{
		filepath.Join(work, "a.txt"):            "alpha\n",
		filepath.Join(work, "sub", "inner.txt"): "inner\n",
		filepath.Join(outside, "secret.txt"):    "outside\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	svc, ioc := newSaveAsService(t, work, "edit", false)
	r := auditReq(t, svc, ioc, map[string]any{"id": "od", "op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	seq := svc.seq
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		req := map[string]any{"id": id, "op": "dir", "view": dirID, "action": action, "base_seq": seq}
		for k, v := range fields {
			req[k] = v
		}
		res := auditReq(t, svc, ioc, req)
		if res["ok"] == true {
			seq = svc.seq
		}
		return res
	}
	readlink := func(p string) string {
		t.Helper()
		target, err := os.Readlink(p)
		if err != nil {
			t.Fatalf("Readlink(%s): %v", p, err)
		}
		return target
	}
	ok := func(id string, fields map[string]any) map[string]any {
		t.Helper()
		res := dirReq(id, "link", fields)
		if res["ok"] != true {
			t.Fatalf("%s failed: %v", id, res)
		}
		return res
	}
	deny := func(id string, fields map[string]any, code string) {
		t.Helper()
		res := dirReq(id, "link", fields)
		if res["ok"] == true || res["code"] != code {
			t.Fatalf("%s = %v, want %s", id, res, code)
		}
	}

	// Basename destination (selected entry style): link beside the target,
	// storing the target pathname relative to the link directory.
	ok("basename-dest", map[string]any{"target": "a.txt", "to": "a-link"})
	if got := readlink(filepath.Join(work, "a-link")); got != "a.txt" {
		t.Fatalf("basename dest link target = %q, want a.txt", got)
	}
	// Relative destination joins the target's dirname, not the listing root.
	ok("nested-basename-dest", map[string]any{"target": "sub/inner.txt", "to": "near"})
	if got := readlink(filepath.Join(work, "sub", "near")); got != "inner.txt" {
		t.Fatalf("nested basename dest target = %q, want inner.txt", got)
	}
	if _, err := os.Lstat(filepath.Join(work, "near")); !os.IsNotExist(err) {
		t.Fatalf("nested relative destination wrongly created at listing root: %v", err)
	}
	// Relative destination with .. also resolves from target's dirname.
	ok("nested-up-dest", map[string]any{"target": "sub/inner.txt", "to": "../up-link"})
	if got := readlink(filepath.Join(work, "up-link")); got != "sub/inner.txt" {
		t.Fatalf("nested ../ destination target = %q, want sub/inner.txt", got)
	}
	// Trailing slash appends the target basename inside that directory.
	ok("trailing-slash-dest", map[string]any{"target": "a.txt", "to": "sub/"})
	if got := readlink(filepath.Join(work, "sub", "a.txt")); got != "../a.txt" {
		t.Fatalf("trailing slash destination target = %q, want ../a.txt", got)
	}
	// Basename .. means the parent directory, then appends target basename:
	// target sub/near -> link work/near pointing back to sub/near.
	ok("dotdot-dest", map[string]any{"target": "sub/near", "to": ".."})
	if got := readlink(filepath.Join(work, "near")); got != "sub/near" {
		t.Fatalf(".. destination target = %q, want sub/near", got)
	}
	// Absolute destination stores the absolute target pathname.
	ok("absolute-dest", map[string]any{
		"target": "a.txt", "to": filepath.Join(outside, "abs-link"),
	})
	if got := readlink(filepath.Join(outside, "abs-link")); got != filepath.ToSlash(filepath.Join(work, "a.txt")) {
		t.Fatalf("absolute dest target = %q, want absolute work/a.txt", got)
	}
	// Basename . is Link to self.
	deny("dot-dest", map[string]any{"target": "a.txt", "to": "."}, "invalid_path")
	deny("sub-dot-dest", map[string]any{"target": "a.txt", "to": "sub/."}, "invalid_path")
	// Absolute destination allows a dangling target even with missing parent
	// (Bred Fs.symlink never stats the target); relative destination needs the
	// target dirname to exist (Bred chdir).
	ok("missing-target-parent-abs", map[string]any{
		"target": "missingdir/ghost.txt",
		"to":     filepath.Join(outside, "ghost-link"),
	})
	if got := readlink(filepath.Join(outside, "ghost-link")); got != filepath.ToSlash(filepath.Join(work, "missingdir", "ghost.txt")) {
		t.Fatalf("dangling absolute dest target = %q", got)
	}
	deny("missing-target-parent-rel", map[string]any{
		"target": "missingdir/ghost.txt", "to": "ghost-rel",
	}, "not_found")
	// ~user is not tilde-expanded; relative destination anchors at target dir.
	ok("tilde-user-dest", map[string]any{"target": "a.txt", "to": "~user/link"})
	if got := readlink(filepath.Join(work, "~user", "link")); got != "../a.txt" {
		t.Fatalf("~user relative destination target = %q, want ../a.txt", got)
	}
	// Absolute target with relative destination anchors in target's dirname.
	ok("absolute-target-rel-dest", map[string]any{
		"target": filepath.Join(outside, "secret.txt"), "to": "beside-secret",
	})
	if got := readlink(filepath.Join(outside, "beside-secret")); got != "secret.txt" {
		t.Fatalf("absolute target relative dest target = %q, want secret.txt", got)
	}
}
