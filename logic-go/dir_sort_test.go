package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func dirSortTestNames(entries []dirEntry) string {
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name)
	}
	return strings.Join(names, ",")
}

func TestDirSortEntryComparatorInterminglesAndLegacyDefaults(t *testing.T) {
	t.Parallel()
	named := []dirEntry{
		{Name: "z", Path: "z", Kind: "file"},
		{Name: "dir", Path: "dir", Kind: "dir"},
		{Name: "a", Path: "a", Kind: "file"},
	}
	for _, tc := range []struct {
		mode string
		want string
	}{
		{"name", "a,dir,z"},
		{"name-asc", "a,dir,z"},
		{"name-desc", "z,dir,a"},
	} {
		if got := dirSortTestNames(sortDirEntries(named, tc.mode, "")); got != tc.want {
			t.Fatalf("name mode %q = %q, want %q", tc.mode, got, tc.want)
		}
	}

	// Owner fixture: file a size 2, directory 096/ size 4, file b size 18.
	// Ascending size order intermingles the directory between the files; bare
	// legacy size matches Bred's size-asc normalization.
	bySize := []dirEntry{
		{Name: "b", Path: "b", Kind: "file", Size: 18},
		{Name: "096", Path: "096", Kind: "dir", Size: 4},
		{Name: "a", Path: "a", Kind: "file", Size: 2},
	}
	for _, tc := range []struct {
		mode string
		want string
	}{
		{"size", "a,096,b"},
		{"size-asc", "a,096,b"},
		{"size-desc", "b,096,a"},
	} {
		if got := dirSortTestNames(sortDirEntries(bySize, tc.mode, "")); got != tc.want {
			t.Fatalf("size mode %q = %q, want %q", tc.mode, got, tc.want)
		}
	}

	byTime := []dirEntry{
		{Name: "old.txt", Path: "old.txt", Kind: "file", Mtime: 100},
		{Name: "midDir", Path: "midDir", Kind: "dir", Mtime: 200},
		{Name: "new.txt", Path: "new.txt", Kind: "file", Mtime: 300},
	}
	for _, tc := range []struct {
		mode string
		want string
	}{
		{"time", "new.txt,midDir,old.txt"},
		{"time-desc", "new.txt,midDir,old.txt"},
		{"time-asc", "old.txt,midDir,new.txt"},
	} {
		if got := dirSortTestNames(sortDirEntries(byTime, tc.mode, "")); got != tc.want {
			t.Fatalf("time mode %q = %q, want %q", tc.mode, got, tc.want)
		}
	}

	// Equal field keys break ties by entry name ascending regardless of
	// direction and entry kind; identical names break by path.
	ties := []dirEntry{
		{Name: "dirD", Path: "dirD", Kind: "dir", Size: 5, Mtime: 10},
		{Name: "c", Path: "c", Kind: "file", Size: 5, Mtime: 10},
		{Name: "a", Path: "a", Kind: "file", Size: 5, Mtime: 10},
		{Name: "a", Path: "dup", Kind: "dir", Size: 5, Mtime: 10},
	}
	if got := dirSortTestNames(sortDirEntries(ties, "size-asc", "")); got != "a,a,c,dirD" {
		t.Fatalf("size-asc tie order = %q", got)
	}
	if got := dirSortTestNames(sortDirEntries(ties, "size-desc", "")); got != "a,a,c,dirD" {
		t.Fatalf("size-desc tie order = %q", got)
	}
	if got := dirSortTestNames(sortDirEntries(ties, "time-desc", "")); got != "a,a,c,dirD" {
		t.Fatalf("time-desc tie order = %q", got)
	}
	tiePaths := []dirEntry{
		{Name: "a", Path: "z/a", Kind: "file"},
		{Name: "a", Path: "m/a", Kind: "dir"},
	}
	out := sortDirEntries(tiePaths, "name-asc", "")
	if len(out) != 2 || out[0].Path != "m/a" || out[1].Path != "z/a" {
		t.Fatalf("path tie-break order = %+v", out)
	}

	// Filtering composes with intermingled sort.
	filtered := sortDirEntries(bySize, "size-asc", "b")
	if got := dirSortTestNames(filtered); got != "b" {
		t.Fatalf("filtered size order = %q", got)
	}
}

func TestDirSortFieldAndCanonicalValues(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{
		"name", "name-asc", "name-desc",
		"size", "size-asc", "size-desc",
		"time", "time-asc", "time-desc",
	} {
		if !validDirSortMode(mode) {
			t.Fatalf("validDirSortMode(%q) = false", mode)
		}
	}
	if validDirSortMode("bogus") || validDirSortMode("") {
		t.Fatal("bogus mode accepted")
	}
	for _, tc := range []struct {
		mode string
		key  string
		desc bool
		can  string
	}{
		{"name", "name", false, "name-asc"},
		{"name-asc", "name", false, "name-asc"},
		{"name-desc", "name", true, "name-desc"},
		{"size", "size", false, "size-asc"},
		{"size-asc", "size", false, "size-asc"},
		{"size-desc", "size", true, "size-desc"},
		{"time", "time", true, "time-desc"},
		{"time-asc", "time", false, "time-asc"},
		{"time-desc", "time", true, "time-desc"},
		{"bogus", "name", false, "name-asc"},
	} {
		key, desc := dirSortField(tc.mode)
		if key != tc.key || desc != tc.desc {
			t.Fatalf("dirSortField(%q) = %q,%v want %q,%v", tc.mode, key, desc, tc.key, tc.desc)
		}
		if got := canonicalDirSortMode(tc.mode); got != tc.can {
			t.Fatalf("canonicalDirSortMode(%q) = %q want %q", tc.mode, got, tc.can)
		}
	}
}

func TestDirSortRequestInterminglesCanonicalizesAndToggles(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, "mid"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"a": 2, "z": 18} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(strings.Repeat("x", size)), 0666); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Unix(1700000000, 0)
	mtimes := map[string]time.Time{
		"a":   base.Add(2 * time.Second),
		"mid": base.Add(1 * time.Second),
		"z":   base,
	}
	for name, mt := range mtimes {
		if err := os.Chtimes(filepath.Join(work, name), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	fi, err := os.Stat(filepath.Join(work, "mid"))
	if err != nil {
		t.Fatal(err)
	}
	dirSize := fi.Size()
	// Independent expected size order over the real fixture with actual dir
	// stat size, intermingling the directory by size and name tie-break.
	sizeOrder := func(desc bool) string {
		items := []struct {
			name string
			size int64
		}{{"a", 2}, {"mid", dirSize}, {"z", 18}}
		sort.Slice(items, func(i, j int) bool {
			if items[i].size != items[j].size {
				if desc {
					return items[i].size > items[j].size
				}
				return items[i].size < items[j].size
			}
			return items[i].name < items[j].name
		})
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.name)
		}
		return strings.Join(out, ",")
	}

	svc, ioc := newRevealTestService(t, work)
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing root dir view")
	}
	d := rec.Dir
	sortReq := func(id, value string, toggle bool) map[string]any {
		t.Helper()
		req := `{"v":1,"id":"` + id + `","op":"dir","action":"sort","value":"` + value + `"`
		if toggle {
			req += `,"toggle":true`
		}
		req += `}`
		resp := revealReq(t, svc, ioc, req)
		if resp["ok"] != true {
			t.Fatalf("sort %s failed: %v", value, resp)
		}
		return resp
	}
	checkSort := func(resp map[string]any, wantSort, wantNames, label string) {
		t.Helper()
		listing := visListingField(t, resp, dirID)
		if listing["sort"] != wantSort {
			t.Fatalf("%s listing.sort = %v want %q", label, listing["sort"], wantSort)
		}
		if got := visListingNames(listing); got != wantNames {
			t.Fatalf("%s names = %q want %q", label, got, wantNames)
		}
		entries := displayDirEntries(d)
		if got := dirSortTestNames(entries); got != wantNames {
			t.Fatalf("%s entries = %q want %q", label, got, wantNames)
		}
		rows := dirDisplayRows(d)
		if len(rows) != len(entries) {
			t.Fatalf("%s rows/entries mismatch: %d/%d", label, len(rows), len(entries))
		}
		for i, row := range rows {
			if row.Cells[0].Text != entries[i].Name {
				t.Fatalf("%s row %d = %q want %q", label, i, row.Cells[0].Text, entries[i].Name)
			}
		}
	}

	// Default time-desc intermingles by mtime: a(2s), mid(1s), z(0s).
	checkSort(revealReq(t, svc, ioc, `{"v":1,"id":"view","op":"view"}`),
		"time-desc", "a,mid,z", "default")

	// Legacy aliases canonicalize to explicit field-direction values.
	checkSort(sortReq("name", "name", false), "name-asc", "a,mid,z", "legacy name")
	checkSort(sortReq("named", "name-desc", false), "name-desc", "z,mid,a", "explicit name-desc")
	checkSort(sortReq("size", "size", false), "size-asc", sizeOrder(false), "legacy size")
	// Repeated same-field toggle flips size-asc <-> size-desc.
	checkSort(sortReq("size2", "size", true), "size-desc", sizeOrder(true), "toggle size-desc")
	checkSort(sortReq("size3", "size", true), "size-asc", sizeOrder(false), "toggle size-asc")

	// Legacy time defaults to time-desc; toggle flips to time-asc and back.
	checkSort(sortReq("time", "time", false), "time-desc", "a,mid,z", "legacy time")
	checkSort(sortReq("timet", "time", true), "time-asc", "z,mid,a", "toggle time-asc")
	checkSort(sortReq("timet2", "time", true), "time-desc", "a,mid,z", "toggle time-desc")

	// New-field toggle adopts the requested field default direction.
	checkSort(sortReq("name2", "name", true), "name-asc", "a,mid,z", "toggle new name")
	checkSort(sortReq("name3", "name", true), "name-desc", "z,mid,a", "toggle name-desc")
	checkSort(sortReq("size4", "size", true), "size-asc", sizeOrder(false), "toggle new size")

	// Sort changes keep marks and a valid selected row while the intermingled
	// order changes.
	if resp := revealReq(t, svc, ioc, `{"v":1,"id":"mark","op":"dir","action":"mark","path":"mid"}`); resp["ok"] != true {
		t.Fatalf("mark mid failed: %v", resp)
	}
	r = sortReq("resort", "name", false)
	listing := visListingField(t, r, dirID)
	sel, _ := listing["selection"].(map[string]any)
	if sel == nil || sel["path"] == "" {
		t.Fatalf("sort lost valid selection: %v cursor=%d", listing["selection"], d.Cursor)
	}
	entries := displayDirEntries(d)
	if d.Cursor < 0 || d.Cursor >= len(entries) || sel["path"] != entries[d.Cursor].Path {
		t.Fatalf("sort selection out of range: cursor=%d entries=%v sel=%v",
			d.Cursor, dirSortTestNames(entries), sel)
	}
	marks, _ := listing["marks"].([]any)
	if len(marks) != 1 || marks[0] != "mid" {
		t.Fatalf("sort lost marks: %v", listing["marks"])
	}
	// Explicit select/index remains aligned with the intermingled list.
	midIdx := -1
	for i, e := range entries {
		if e.Name == "mid" {
			midIdx = i
		}
	}
	if midIdx < 0 {
		t.Fatalf("mid missing from entries: %v", dirSortTestNames(entries))
	}
	if resp := revealReq(t, svc, ioc, fmt.Sprintf(
		`{"v":1,"id":"sel","op":"dir","action":"select","index":%d}`, midIdx)); resp["ok"] != true {
		t.Fatalf("select mid failed: %v", resp)
	}
	if got := visListingField(t, revealReq(t, svc, ioc, `{"v":1,"id":"view2","op":"view"}`), dirID)["selection"].(map[string]any)["path"]; got != "mid" {
		t.Fatalf("select mid path = %v", got)
	}
}
