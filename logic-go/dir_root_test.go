package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirChildAndParentCanonicalPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		parent string
		name   string
		want   string
	}{
		{"/", "tmp", "/tmp"},
		{"/tmp", "x", "/tmp/x"},
		{".", "sub", "sub"},
		{"", "sub", "sub"},
		{"sub", "x", "sub/x"},
		{"..", "x", "../x"},
		{"../outside", "x", "../outside/x"},
		{"/", "dev", "/dev"},
	}
	for _, tc := range cases {
		if got := dirChildPath(tc.parent, tc.name); got != tc.want {
			t.Fatalf("dirChildPath(%q, %q) = %q, want %q", tc.parent, tc.name, got, tc.want)
		}
	}
	parentCases := []struct {
		path string
		want string
	}{
		{"/", ""},
		{"/tmp", "/"},
		{"/tmp/opencode", "/tmp"},
		{"sub", "."},
		{"sub/deep", "sub"},
		{".", ""},
		{"", ""},
		{"..", "../.."},
		{"../outside", ".."},
	}
	for _, tc := range parentCases {
		if got := dirParentPath(tc.path); got != tc.want {
			t.Fatalf("dirParentPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
	if got, err := normalizeDirPath("//"); err != nil || got != "/" {
		t.Fatalf("normalizeDirPath(//) = %q, %v", got, err)
	}
	if got, err := normalizeDirPath("/tmp/../"); err != nil || got != "/" {
		t.Fatalf("normalizeDirPath(/tmp/../) = %q, %v", got, err)
	}
}

func TestRootDirListingCanonicalNavigation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "inside.txt"), []byte("in\n"), 0644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-root","op":"open-dir","path":"/"}`)
	if r["ok"] != true || r["path"] != "/" {
		t.Fatalf("open-dir / failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	rec := svc.vm.byID[viewID]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing root Dir view")
	}
	if rec.Title != "Dir /" {
		t.Fatalf("root title = %q, want Dir /", rec.Title)
	}
	_, listing := buildDirSurface(rec.Dir)
	if listing.Path != "/" || listing.Parent != "" {
		t.Fatalf("root listing path/parent = %q/%q, want / and empty", listing.Path, listing.Parent)
	}
	if len(listing.Entries) == 0 {
		t.Fatal("root listing is blank")
	}
	for _, e := range listing.Entries {
		if e.Path != "/"+e.Name || strings.Contains(e.Path, "//") {
			t.Fatalf("root entry path not canonical: %+v", e)
		}
	}
	if listing.Selection == nil || strings.HasPrefix(listing.Selection.Path, "//") ||
		strings.HasPrefix(listing.Selection.Path, "/") == false {
		t.Fatalf("root selection not canonical: %+v", listing.Selection)
	}
	for _, row := range dirDisplayRows(rec.Dir) {
		for _, cell := range row.Cells {
			if strings.Contains(cell.Text, "//") {
				t.Fatalf("root row contains non-canonical path: %+v", row)
			}
		}
	}
	for _, row := range dirDisplayRows(rec.Dir) {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("root listing synthesized a parent row: %+v", row)
		}
	}
	if listing.Header == nil || listing.Header.Icon != "dir" ||
		len(listing.Header.Segments) != 1 ||
		listing.Header.Segments[0].Label != "/" ||
		listing.Header.Segments[0].Path != "/" ||
		listing.Header.Segments[0].Kind != "root" {
		t.Fatalf("root listing header metadata mismatch: %+v", listing.Header)
	}

	// Refresh keeps canonical paths and does not invent a workspace parent.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-refresh","op":"dir","view":%q,"action":"refresh"}`, viewID))
	if r["ok"] != true || r["path"] != "/" {
		t.Fatalf("root refresh failed: %v", r)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Parent != "" || len(listing.Entries) == 0 {
		t.Fatalf("root refresh listing mismatch: parent=%q entries=%d", listing.Parent, len(listing.Entries))
	}
	for _, e := range listing.Entries {
		if e.Path != "/"+e.Name {
			t.Fatalf("root refresh entry path not canonical: %+v", e)
		}
	}

	// Up at / is a safe deterministic no-op.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-up","op":"dir","view":%q,"action":"up"}`, viewID))
	if r["ok"] != true || r["path"] != "/" {
		t.Fatalf("up at / mismatch: %v", r)
	}

	// Navigate into /tmp (or another existing root directory), inspect canonical
	// child paths/parent metadata, then verify back/up history semantics.
	entryIndex := -1
	entryName := ""
	for i, e := range listing.Entries {
		if e.Name == "tmp" && e.Kind == "dir" {
			entryIndex = i
			entryName = e.Name
			break
		}
	}
	if entryIndex < 0 {
		for i, e := range listing.Entries {
			if e.Kind == "dir" && e.Name != "" && e.Name[0] != '.' {
				entryIndex = i
				entryName = e.Name
				break
			}
		}
	}
	if entryIndex < 0 {
		t.Fatal("no root directory entry to navigate into")
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-select","op":"dir","view":%q,"action":"select","index":%d}`, viewID, entryIndex))
	if r["ok"] != true {
		t.Fatalf("root select failed: %v", r)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Selection == nil || listing.Selection.Path != "/"+entryName {
		t.Fatalf("root selection after select = %+v, want /%s", listing.Selection, entryName)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-enter","op":"dir","view":%q,"action":"enter"}`, viewID))
	if r["ok"] != true || r["path"] != "/"+entryName {
		t.Fatalf("enter from root failed: %v", r)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Path != "/"+entryName || listing.Parent != "/" {
		t.Fatalf("child listing path/parent = %q/%q", listing.Path, listing.Parent)
	}
	for _, e := range listing.Entries {
		if e.Path != "/"+entryName+"/"+e.Name || strings.Contains(e.Path, "//") {
			t.Fatalf("child entry path not canonical: %+v", e)
		}
	}
	if listing.Selection == nil || strings.HasPrefix(listing.Selection.Path, "/") == false ||
		strings.Contains(listing.Selection.Path, "//") {
		t.Fatalf("child selection not canonical: %+v", listing.Selection)
	}
	if strings.HasPrefix(listing.Selection.Path, "/"+entryName+"/") == false {
		t.Fatalf("child selection path not under /%s: %+v", entryName, listing.Selection)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-back","op":"dir","view":%q,"action":"back"}`, viewID))
	if r["ok"] != true || r["path"] != "/" {
		t.Fatalf("back to / failed: %v", r)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Path != "/" || listing.Parent != "" || len(listing.Entries) == 0 {
		t.Fatalf("back root listing mismatch: path=%q parent=%q entries=%d", listing.Path, listing.Parent, len(listing.Entries))
	}
	for _, e := range listing.Entries {
		if e.Path != "/"+e.Name {
			t.Fatalf("back root entry path not canonical: %+v", e)
		}
	}

	// Up from the child returns to / (canonical) and back returns to the child.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-enter2","op":"dir","view":%q,"action":"enter"}`, viewID))
	if r["ok"] != true || r["path"] != "/"+entryName {
		// Selection after back may be first entry; select deterministically.
		revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-resel","op":"dir","view":%q,"action":"select","index":%d}`, viewID, entryIndex))
		r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-enter2b","op":"dir","view":%q,"action":"enter"}`, viewID))
		if r["ok"] != true || r["path"] != "/"+entryName {
			t.Fatalf("second enter from root failed: %v", r)
		}
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"child-up","op":"dir","view":%q,"action":"up"}`, viewID))
	if r["ok"] != true || r["path"] != "/" {
		t.Fatalf("up from child to / failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"child-back","op":"dir","view":%q,"action":"back"}`, viewID))
	if r["ok"] != true || r["path"] != "/"+entryName {
		t.Fatalf("back from / to child failed: %v", r)
	}

	// Absolute mark and reveal use canonical paths.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-back2","op":"dir","view":%q,"action":"back"}`, viewID))
	if r["ok"] != true || r["path"] != "/" {
		t.Fatalf("back to / second failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-mark","op":"dir","view":%q,"action":"mark","path":"/tmp"}`, viewID))
	if r["ok"] != true {
		t.Fatalf("root absolute mark failed: %v", r)
	}
	marks, _ := r["marks"].([]any)
	foundMark := false
	for _, m := range marks {
		if m == "/tmp" {
			foundMark = true
		}
	}
	if foundMark == false {
		t.Fatalf("root absolute mark missing /tmp: %v", r["marks"])
	}
	_ = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-clear","op":"dir","view":%q,"action":"clear-marks"}`, viewID))
	// Ensure root is the current listing before absolute reveal (the previous
	// mark/clear/back steps leave the view on /).
	_, listing = buildDirSurface(rec.Dir)
	if listing.Path != "/" {
		t.Fatalf("expected root listing before reveal, got %q", listing.Path)
	}
	revealTarget := filepath.ToSlash(filepath.Join(work, "sub", "inside.txt"))
	revealDir := filepath.ToSlash(filepath.Join(work, "sub"))
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-reveal","op":"dir","view":%q,"action":"reveal","path":%q}`, viewID, revealTarget))
	if r["ok"] != true || r["path"] != revealDir || r["target"] != revealTarget {
		t.Fatalf("root absolute reveal failed: path=%v target=%v want %s/%s resp=%v",
			r["path"], r["target"], revealDir, revealTarget, r)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Path != revealDir || listing.Parent != filepath.ToSlash(filepath.Dir(revealDir)) {
		t.Fatalf("absolute reveal listing path/parent = %q/%q", listing.Path, listing.Parent)
	}
	if listing.Selection == nil || listing.Selection.Path != revealTarget {
		t.Fatalf("absolute reveal selection mismatch: %+v", listing.Selection)
	}
	for _, e := range listing.Entries {
		if e.Path != dirChildPath(listing.Path, e.Name) || strings.Contains(e.Path, "//") {
			t.Fatalf("absolute reveal entry path not canonical: %+v", e)
		}
	}

	// Denied/missing/non-dir absolute paths surface structured OS errors.
	missing := filepath.Join(work, "no-such-absolute-dir")
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-missing","op":"open-dir","path":%q}`, missing))
	if r["ok"] == true || r["code"] != "event_failed" || strings.Contains(fmt.Sprint(r["error"]), "escapes workspace") {
		t.Fatalf("absolute missing error mismatch: %v", r)
	}
	filePath := filepath.Join(work, "sub", "inside.txt")
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"root-file","op":"open-dir","path":%q}`, filePath))
	if r["ok"] == true || r["code"] != "event_failed" {
		t.Fatalf("absolute non-dir error mismatch: %v", r)
	}
	if os.Getuid() != 0 {
		r = revealReq(t, svc, ioc, `{"v":1,"id":"root-denied","op":"open-dir","path":"/root"}`)
		if r["ok"] == true || r["code"] != "event_failed" {
			t.Fatalf("absolute denied error mismatch: %v", r)
		}
	}
}
