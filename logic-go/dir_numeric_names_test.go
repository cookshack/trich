package logic

import (
	"encoding/json"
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
