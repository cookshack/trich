package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func numericDirReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, fields map[string]any) map[string]any {
	t.Helper()
	req := map[string]any{"v": 1, "id": "numeric-req"}
	for k, v := range fields {
		req[k] = v
	}
	line, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	return ioc.lastResponse(t)
}

func TestDirLeadingZeroNumericNamesByteExact(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, d := range []string{"2", "parent"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"2.txt", "parent/2"} {
		if err := os.WriteFile(filepath.Join(work, f), []byte("v\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	if dirID == "" {
		t.Fatalf("open-dir missing view_id: %v", r)
	}
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		payload := map[string]any{"op": "dir", "view": dirID, "action": action, "id": id}
		for k, v := range fields {
			payload[k] = v
		}
		return numericDirReq(t, svc, ioc, payload)
	}

	// Existing exact sibling "2" must not block literal "02"/"002".
	for _, name := range []string{"02", "002"} {
		r = dirReq("mkdir-"+name, "mkdir", map[string]any{"name": name})
		if r["ok"] != true {
			t.Fatalf("mkdir %q failed: %v", name, r)
		}
		st, err := os.Lstat(filepath.Join(work, name))
		if err != nil || !st.IsDir() || st.Mode().Perm() != 0755 {
			t.Fatalf("mkdir %q mode/type = %v err=%v", name, st, err)
		}
	}
	// Exact collisions still refuse without mutation/seq bump.
	for _, name := range []string{"2", "02", "002"} {
		before := auditSnapshot(t, work)
		beforeSeq := svc.seq
		r = dirReq("mkdir-exists-"+name, "mkdir", map[string]any{"name": name})
		if r["ok"] != false || r["code"] != "already_exists" {
			t.Fatalf("mkdir existing %q = %v, want already_exists", name, r)
		}
		if got := auditSnapshot(t, work); got != before {
			t.Fatalf("mkdir existing %q mutated work", name)
		}
		if svc.seq != beforeSeq {
			t.Fatalf("mkdir existing %q changed seq", name)
		}
	}
	// path/name request variants and nested leading-zero names.
	r = dirReq("mkdir-path", "mkdir", map[string]any{"path": "parent/02"})
	if r["ok"] != true {
		t.Fatalf("mkdir parent/02 failed: %v", r)
	}
	if st, err := os.Lstat(filepath.Join(work, "parent", "02")); err != nil || !st.IsDir() {
		t.Fatalf("parent/02 missing: %v", err)
	}
	r = dirReq("create-02", "create", map[string]any{"name": "02.txt", "content": "zero-two\n"})
	if r["ok"] != true {
		t.Fatalf("create 02.txt failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "02.txt")); string(data) != "zero-two\n" {
		t.Fatalf("02.txt content = %q", string(data))
	}
	r = dirReq("create-2-exists", "create", map[string]any{"name": "2.txt"})
	if r["ok"] != false || r["code"] != "already_exists" {
		t.Fatalf("create existing 2.txt = %v", r)
	}
	// Listing must show both numeric siblings with exact bytes.
	r = dirReq("refresh", "refresh", map[string]any{})
	if r["ok"] != true {
		t.Fatalf("refresh failed: %v", r)
	}
	listing := visListingField(t, r, dirID)
	names := visListingNames(listing)
	for _, want := range []string{"2", "02", "002", "2.txt", "02.txt"} {
		if !strings.Contains(","+names+",", ","+want+",") {
			t.Fatalf("listing %q missing exact name %q", names, want)
		}
	}
}

func TestDirLeadingZeroNumericOpsAllNameCarrying(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, d := range []string{"2", "parent", filepath.Join("abs", "2"), filepath.Join("abs", "parent")} {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"2.txt", "parent/2", filepath.Join("abs", "2.txt")} {
		if err := os.WriteFile(filepath.Join(work, f), []byte("v\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"06": "06-missing",
		"04": "2",
		"05": "05-missing",
	} {
		if err := os.Symlink(target, filepath.Join(work, link)); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		payload := map[string]any{"op": "dir", "view": dirID, "action": action, "id": id}
		for k, v := range fields {
			payload[k] = v
		}
		return numericDirReq(t, svc, ioc, payload)
	}
	expectExists := func(label, action string, fields map[string]any, literal string) {
		t.Helper()
		before := auditSnapshot(t, work)
		beforeSeq := svc.seq
		res := dirReq(label, action, fields)
		if res["ok"] != false || res["code"] != "already_exists" {
			t.Fatalf("%s = %v, want already_exists", label, res)
		}
		if got := auditSnapshot(t, work); got != before {
			t.Fatalf("%s mutated work", label)
		}
		if svc.seq != beforeSeq {
			t.Fatalf("%s changed seq", label)
		}
		if msg, _ := res["error"].(string); !strings.Contains(msg, literal) {
			t.Fatalf("%s error %q missing literal %q", label, msg, literal)
		}
	}

	// name/path variants create literal leading-zero siblings of existing 2.
	for _, tc := range []struct {
		id    string
		field string
		value string
		want  string
	}{
		{"mkdir-02", "name", "02", "02"},
		{"mkdir-002", "path", "002", "002"},
		{"mkdir-abs-02", "path", filepath.Join(work, "abs", "02"), filepath.Join("abs", "02")},
		{"mkdir-abs-002", "name", filepath.Join(work, "abs", "002"), filepath.Join("abs", "002")},
		{"mkdir-nested", "path", "parent/02", "parent/02"},
	} {
		res := dirReq(tc.id, "mkdir", map[string]any{tc.field: tc.value})
		if res["ok"] != true {
			t.Fatalf("%s failed: %v", tc.id, res)
		}
		st, err := os.Lstat(filepath.Join(work, tc.want))
		if err != nil || !st.IsDir() || st.Mode().Perm() != 0755 {
			t.Fatalf("%s mode/type = %v err=%v", tc.id, st, err)
		}
	}
	expectExists("mkdir-2", "mkdir", map[string]any{"name": "2"}, "2")
	expectExists("mkdir-02-again", "mkdir", map[string]any{"name": "02"}, "02")
	expectExists("mkdir-002-again", "mkdir", map[string]any{"path": "002"}, "002")
	expectExists("mkdir-parent-2-file", "mkdir", map[string]any{"name": "parent/2"}, "parent/2")
	expectExists("mkdir-dangle-06", "mkdir", map[string]any{"name": "06"}, "06")
	expectExists("mkdir-symlink-04", "mkdir", map[string]any{"name": "04"}, "04")
	expectExists("mkdir-symlink-05", "mkdir", map[string]any{"name": "05"}, "05")

	// create files byte-exact beside numeric siblings and dangling symlink.
	for _, name := range []string{"02.txt", "002.txt", "parent/02.txt", "parent/002.txt"} {
		res := dirReq("create-"+name, "create", map[string]any{"name": name, "content": name + "\n"})
		if res["ok"] != true {
			t.Fatalf("create %q failed: %v", name, res)
		}
		if data, _ := os.ReadFile(filepath.Join(work, name)); string(data) != name+"\n" {
			t.Fatalf("create %q content = %q", name, data)
		}
	}
	expectExists("create-2.txt", "create", map[string]any{"name": "2.txt"}, "2.txt")
	expectExists("create-06-dangle", "create", map[string]any{"name": "06"}, "06")
	expectExists("create-04-symlink", "create", map[string]any{"name": "04"}, "04")

	// rename/copy destinations keep leading zeros and still refuse exact 2.
	if res := dirReq("rename-002-020", "rename", map[string]any{"from": "002", "to": "020"}); res["ok"] != true {
		t.Fatalf("rename 002->020 failed: %v", res)
	}
	expectExists("rename-020-2", "rename", map[string]any{"from": "020", "to": "2"}, "2")
	expectExists("rename-02-06-dangle", "rename", map[string]any{"from": "02", "to": "06"}, "06")
	expectExists("rename-02-04-symlink", "rename", map[string]any{"from": "02", "to": "04"}, "04")
	if res := dirReq("copy-02-0202", "copy", map[string]any{"from": "02", "to": "0202", "recursive": true}); res["ok"] != true {
		t.Fatalf("copy 02->0202 failed: %v", res)
	}
	expectExists("copy-02-2", "copy", map[string]any{"from": "02", "to": "2", "recursive": true}, "2")
	expectExists("copy-02-020", "copy", map[string]any{"from": "02", "to": "020", "recursive": true}, "020")
	expectExists("copy-02-05-symlink", "copy", map[string]any{"from": "02", "to": "05", "recursive": true}, "05")

	// Listing must include both numeric siblings with exact bytes.
	res := dirReq("refresh", "refresh", map[string]any{})
	if res["ok"] != true {
		t.Fatalf("refresh failed: %v", res)
	}
	listing := visListingField(t, res, dirID)
	names := "," + visListingNames(listing) + ","
	for _, want := range []string{"2", "02", "020", "0202", "02.txt", "002.txt", "06", "04", "05"} {
		if !strings.Contains(names, ","+want+",") {
			t.Fatalf("listing %q missing exact name %q", names, want)
		}
	}
	if strings.Contains(names, ",002,") {
		t.Fatalf("listing %q kept renamed 002 directory", names)
	}

	// Absolute Dir view behaves the same with an existing sibling 2.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-abs","op":"open-dir","path":`+fmt.Sprintf("%q", filepath.Join(work, "abs"))+`}`)
	if r["ok"] != true {
		t.Fatalf("open-dir abs failed: %v", r)
	}
	absID, _ := r["view_id"].(string)
	absReq := func(id, action string, fields map[string]any) map[string]any {
		payload := map[string]any{"op": "dir", "view": absID, "action": action, "id": id}
		for k, v := range fields {
			payload[k] = v
		}
		return numericDirReq(t, svc, ioc, payload)
	}
	res = absReq("abs-mkdir-03", "mkdir", map[string]any{"name": "03"})
	if res["ok"] != true {
		t.Fatalf("abs mkdir 03 failed: %v", res)
	}
	if st, err := os.Lstat(filepath.Join(work, "abs", "03")); err != nil || !st.IsDir() {
		t.Fatalf("abs/03 missing: %v", err)
	}
	before := auditSnapshot(t, work)
	beforeSeq := svc.seq
	res = absReq("abs-mkdir-2", "mkdir", map[string]any{"name": "2"})
	if res["ok"] != false || res["code"] != "already_exists" {
		t.Fatalf("abs mkdir 2 = %v", res)
	}
	if got := auditSnapshot(t, work); got != before || svc.seq != beforeSeq {
		t.Fatalf("abs mkdir 2 mutated work/seq")
	}
	res = absReq("abs-mkdir-02", "mkdir", map[string]any{"name": "02"})
	if res["ok"] != false || res["code"] != "already_exists" {
		t.Fatalf("abs mkdir 02 existing = %v", res)
	}
	res = absReq("abs-create-03.txt", "create", map[string]any{"name": "03.txt", "content": "abs03\n"})
	if res["ok"] != true {
		t.Fatalf("abs create 03.txt failed: %v", res)
	}
	res = absReq("abs-create-2.txt", "create", map[string]any{"name": "2.txt"})
	if res["ok"] != false || res["code"] != "already_exists" {
		t.Fatalf("abs create existing 2.txt = %v", res)
	}
}

func TestDirLeadingZeroNumericProfilePlaceRoots(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	place := filepath.Join(base, "place")
	work := filepath.Join(place, "work")
	for _, d := range []string{filepath.Join(work, "2"), filepath.Join(place, "2"), filepath.Join(place, "3")} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "2.txt"), []byte("two\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := profileTestConfig(t, place)
	svc, ioc := newProfileTestService(t, work, cfg)
	// Work-root relative Dir: existing 2 must not block literal 02.
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-work","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open work failed: %v", r)
	}
	workView, _ := r["view_id"].(string)
	r = numericDirReq(t, svc, ioc, map[string]any{"op": "dir", "view": workView, "action": "mkdir", "name": "02"})
	if r["ok"] != true {
		t.Fatalf("profile work mkdir 02 failed: %v", r)
	}
	if st, err := os.Lstat(filepath.Join(work, "02")); err != nil || !st.IsDir() {
		t.Fatalf("profile work 02 missing: %v", err)
	}
	before := auditSnapshot(t, work)
	beforeSeq := svc.seq
	r = numericDirReq(t, svc, ioc, map[string]any{"op": "dir", "view": workView, "action": "mkdir", "name": "2"})
	if r["ok"] != false || r["code"] != "already_exists" || !strings.Contains(fmt.Sprint(r["error"]), "path already exists:") {
		t.Fatalf("profile work mkdir existing 2 = %v", r)
	}
	if got := auditSnapshot(t, work); got != before || svc.seq != beforeSeq {
		t.Fatalf("profile work mkdir existing 2 mutated work/seq")
	}
	// Configured place root above launch cwd: trailing slash normalizes to
	// literal name without stripping the leading zero; exact sibling 3 refuses.
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-place","op":"open-dir","path":".."}`)
	if r["ok"] != true || r["path"] != ".." {
		t.Fatalf("open place failed: %v", r)
	}
	placeView, _ := r["view_id"].(string)
	r = numericDirReq(t, svc, ioc, map[string]any{"op": "dir", "view": placeView, "action": "mkdir", "path": "03/"})
	if r["ok"] != true {
		t.Fatalf("profile place mkdir 03/ failed: %v", r)
	}
	if st, err := os.Lstat(filepath.Join(place, "03")); err != nil || !st.IsDir() {
		t.Fatalf("profile place 03 missing: %v", err)
	}
	r = numericDirReq(t, svc, ioc, map[string]any{"op": "dir", "view": placeView, "action": "mkdir", "name": "3/"})
	if r["ok"] != false || r["code"] != "already_exists" {
		t.Fatalf("profile place mkdir existing 3/ = %v", r)
	}
	r = numericDirReq(t, svc, ioc, map[string]any{"op": "dir", "view": placeView, "action": "create", "name": "03.txt", "content": "three\n"})
	if r["ok"] != true {
		t.Fatalf("profile place create 03.txt failed: %v", r)
	}
	if data, _ := os.ReadFile(filepath.Join(place, "03.txt")); string(data) != "three\n" {
		t.Fatalf("profile place 03.txt content = %q", data)
	}
}

func TestDirLeadingZeroNumericNamesProfileRoots(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	place := filepath.Join(base, "place")
	work := filepath.Join(place, "work")
	for _, d := range []string{filepath.Join(work, "2"), filepath.Join(work, "parent"), filepath.Join(place, "2")} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "2.txt"), []byte("two\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := profileTestConfig(t, place)
	svc, ioc := newProfileTestService(t, work, cfg)
	r := profileOpenDir(t, svc, ioc, "open", ".")
	if r["ok"] != true {
		t.Fatalf("open work failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	dirReq := func(id, action string, fields map[string]any) map[string]any {
		payload := map[string]any{"v": 1, "id": id, "op": "dir", "view": viewID, "action": action}
		for k, v := range fields {
			payload[k] = v
		}
		return numericDirReq(t, svc, ioc, payload)
	}
	for _, tc := range []struct {
		id, action, field, value, want string
	}{
		{"mkdir-02", "mkdir", "name", "02", "02"},
		{"mkdir-002", "mkdir", "path", "002", "002"},
		{"mkdir-parent-02", "mkdir", "name", "parent/02", "parent/02"},
		{"create-02", "create", "name", "02.txt", "02.txt"},
	} {
		fields := map[string]any{tc.field: tc.value}
		if tc.action == "create" {
			fields["content"] = "zero-two\n"
		}
		res := dirReq(tc.id, tc.action, fields)
		if res["ok"] != true {
			t.Fatalf("%s failed: %v", tc.id, res)
		}
		if _, err := os.Lstat(filepath.Join(work, tc.want)); err != nil {
			t.Fatalf("%s did not create %s: %v", tc.id, tc.want, err)
		}
	}
	for _, tc := range []struct {
		id, action, field, value, literal string
	}{
		{"mkdir-2", "mkdir", "name", "2", "2"},
		{"mkdir-02-again", "mkdir", "name", "02", "02"},
		{"create-2.txt", "create", "name", "2.txt", "2.txt"},
	} {
		before := auditSnapshot(t, work)
		beforeSeq := svc.seq
		res := dirReq(tc.id, tc.action, map[string]any{tc.field: tc.value})
		if res["ok"] != false || res["code"] != "already_exists" {
			t.Fatalf("%s = %v, want already_exists", tc.id, res)
		}
		if got := auditSnapshot(t, work); got != before || svc.seq != beforeSeq {
			t.Fatalf("%s mutated work/seq", tc.id)
		}
		if msg, _ := res["error"].(string); !strings.Contains(msg, tc.literal) {
			t.Fatalf("%s error %q missing literal %q", tc.id, msg, tc.literal)
		}
	}
	// Operations in the configured place root above the launch cwd.
	r = profileOpenDir(t, svc, ioc, "open-place", "..")
	if r["ok"] != true {
		t.Fatalf("open place failed: %v", r)
	}
	placeID, _ := r["view_id"].(string)
	placeReq := func(id, action string, fields map[string]any) map[string]any {
		payload := map[string]any{"v": 1, "id": id, "op": "dir", "view": placeID, "action": action}
		for k, v := range fields {
			payload[k] = v
		}
		return numericDirReq(t, svc, ioc, payload)
	}
	if res := placeReq("place-mkdir-02", "mkdir", map[string]any{"path": "02"}); res["ok"] != true {
		t.Fatalf("place mkdir 02 failed: %v", res)
	}
	if st, err := os.Lstat(filepath.Join(place, "02")); err != nil || !st.IsDir() {
		t.Fatalf("place/02 missing: %v", err)
	}
	before := auditSnapshot(t, base)
	beforeSeq := svc.seq
	res := placeReq("place-mkdir-2", "mkdir", map[string]any{"path": "2"})
	if res["ok"] != false || res["code"] != "already_exists" {
		t.Fatalf("place mkdir 2 = %v", res)
	}
	if got := auditSnapshot(t, base); got != before || svc.seq != beforeSeq {
		t.Fatalf("place mkdir 2 mutated work/seq")
	}
}
