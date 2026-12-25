package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirCacheReuseAndInvalidation(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"a.txt":          "a\n",
		"b.txt":          "bb\n",
		".hidden":        "h\n",
		"backup~":        "bk\n",
		"sub/nested.txt": "nested\n",
		"sub/other.txt":  "other\n",
	} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(body), 0666); err != nil {
			t.Fatal(err)
		}
	}
	svc, ioc := newRevealTestService(t, work)
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"open-dir","op":"open-dir","path":"."}`); r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing root dir view")
	}
	d := rec.Dir
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sort","op":"dir","action":"sort","value":"name-asc"}`); r["ok"] != true {
		t.Fatalf("sort failed: %v", r)
	}
	rows1 := dirDisplayRows(d)
	entries1 := displayDirEntries(d)
	if len(rows1) < 3 || len(entries1) < 3 {
		t.Fatalf("unexpected rows/entries: %d/%d", len(rows1), len(entries1))
	}
	if got := dirSortTestNames(entries1); got != "a.txt,b.txt,sub" {
		t.Fatalf("intermingled name-asc order mismatch: %q", got)
	}
	// Windowed lazy row builder matches the full cached row bytes.
	for i := range rows1 {
		r, ok := dirBuildRowAt(d, i)
		if ok == false {
			t.Fatalf("dirBuildRowAt(%d) missing", i)
		}
		if string(jsonValueBytes(r)) != string(jsonValueBytes(rows1[i])) {
			t.Fatalf("lazy row %d differs from full row:\nlazy=%s\nfull=%s",
				i, jsonValueBytes(r), jsonValueBytes(rows1[i]))
		}
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"move","op":"dir","action":"move","delta":1}`); r["ok"] != true {
		t.Fatalf("move failed: %v", r)
	}
	// Cursor movement reuses derived slices/maps.
	rows2 := dirDisplayRows(d)
	entries2 := displayDirEntries(d)
	if &rows1[0] != &rows2[0] || &entries1[0] != &entries2[0] {
		t.Fatal("cursor move rebuilt dir rows/entries")
	}
	// Marks and clear-marks bump listing Revision but not derived rows/entries.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"mark","op":"dir","action":"mark","path":"a.txt"}`); r["ok"] != true {
		t.Fatalf("mark failed: %v", r)
	}
	rows3 := dirDisplayRows(d)
	entries3 := displayDirEntries(d)
	if &rows1[0] != &rows3[0] || &entries1[0] != &entries3[0] {
		t.Fatal("mark invalidated dir rows/entries")
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"select","op":"dir","action":"select","index":1}`); r["ok"] != true {
		t.Fatalf("select failed: %v", r)
	}
	if &rows1[0] != &dirDisplayRows(d)[0] {
		t.Fatal("select invalidated dir rows")
	}
	// Filter/sort derivation state invalidates entries and rows.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"filter","op":"dir","action":"filter","value":"a.txt"}`); r["ok"] != true {
		t.Fatalf("filter failed: %v", r)
	}
	filtered := displayDirEntries(d)
	if len(filtered) != 1 || filtered[0].Name != "a.txt" {
		t.Fatalf("filter entries mismatch: %+v", filtered)
	}
	if &filtered[0] == &entries1[0] {
		t.Fatal("filter did not invalidate entry cache")
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"filter-clear","op":"dir","action":"filter","value":""}`); r["ok"] != true {
		t.Fatalf("filter clear failed: %v", r)
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sort2","op":"dir","action":"sort","value":"size"}`); r["ok"] != true {
		t.Fatalf("sort size failed: %v", r)
	}
	sorted := displayDirEntries(d)
	if &sorted[0] == &entries1[0] {
		t.Fatal("sort did not invalidate entry cache")
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sort3","op":"dir","action":"sort","value":"name-asc"}`); r["ok"] != true {
		t.Fatalf("sort name failed: %v", r)
	}
	// Visibility toggles refresh entries and additive counts.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"show-hidden","op":"dir","action":"show-hidden"}`); r["ok"] != true {
		t.Fatalf("show-hidden failed: %v", r)
	}
	hiddenEntries := displayDirEntries(d)
	hiddenFound := false
	for _, e := range hiddenEntries {
		if e.Name == ".hidden" {
			hiddenFound = true
		}
	}
	if hiddenFound == false || d.entryHiddenCount < 1 {
		t.Fatalf("show-hidden cache mismatch: found=%v hidden=%d", hiddenFound, d.entryHiddenCount)
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"show-backups","op":"dir","action":"show-backups"}`); r["ok"] != true {
		t.Fatalf("show-backups failed: %v", r)
	}
	if d.entryBackupCount < 1 {
		t.Fatalf("show-backups count mismatch: %d", d.entryBackupCount)
	}
	// External create + refresh invalidates entries/totals/lookup maps.
	if err := os.WriteFile(filepath.Join(work, "c.txt"), []byte("c\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"refresh","op":"dir","action":"refresh"}`); r["ok"] != true {
		t.Fatalf("refresh failed: %v", r)
	}
	refreshed := displayDirEntries(d)
	if _, ok := d.entryIndexByName["c.txt"]; ok == false {
		t.Fatal("refresh did not rebuild name lookup map")
	}
	if _, ok := d.entryIndexByPath["c.txt"]; ok == false {
		t.Fatal("refresh did not rebuild path lookup map")
	}
	if &refreshed[0] == &hiddenEntries[0] {
		t.Fatal("refresh did not invalidate entries")
	}
	// Metadata change (chmod) refreshes metadata and invalidates rows/entries.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"chmod","op":"dir","action":"chmod","path":"b.txt","mode":"0600"}`); r["ok"] != true {
		t.Fatalf("chmod failed: %v", r)
	}
	var bMode uint32
	for _, e := range displayDirEntries(d) {
		if e.Name == "b.txt" {
			bMode = e.Mode & 0o777
		}
	}
	if bMode != 0o600 {
		t.Fatalf("chmod metadata cache mismatch: %o", bMode)
	}
	// Watcher path refresh invalidates entries and preserves selection/marks.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sel","op":"dir","action":"reveal","path":"c.txt"}`); r["ok"] != true {
		t.Fatalf("reveal c.txt failed: %v", r)
	}
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"markc","op":"dir","action":"mark","path":"c.txt"}`); r["ok"] != true {
		t.Fatalf("mark c.txt failed: %v", r)
	}
	beforeWatch := d.contentGen
	if err := os.WriteFile(filepath.Join(work, "d.txt"), []byte("d\n"), 0666); err != nil {
		t.Fatal(err)
	}
	svc.refreshDirFromWatch(rec)
	if d.contentGen <= beforeWatch {
		t.Fatal("watcher refresh did not advance dir content generation")
	}
	watchEntries := displayDirEntries(d)
	foundD := false
	for _, e := range watchEntries {
		if e.Name == "d.txt" {
			foundD = true
		}
	}
	if foundD == false {
		t.Fatal("watcher refresh cache missing d.txt")
	}
	selID, selPath := dirSelectedIdentity(d)
	if selID != "dir:c.txt" || selPath != "c.txt" {
		t.Fatalf("watcher refresh lost selection: %q %q", selID, selPath)
	}
	if dirMarksEqual(d.Marks, []string{"a.txt", "c.txt"}) == false {
		t.Fatalf("watcher refresh lost marks: %+v", d.Marks)
	}
	// Sub directory rows are entry-only and never synthesize a parent row.
	if r := revealReq(t, svc, ioc, `{"v":1,"id":"sub","op":"dir","action":"reveal","path":"sub"}`); r["ok"] != true {
		t.Fatalf("reveal sub failed: %v", r)
	}
	if d.Path != "sub" {
		t.Fatalf("navigation path mismatch: %q", d.Path)
	}
	subRows := dirDisplayRows(d)
	if len(subRows) != 2 || subRows[0].Cells[0].Text == ".." {
		t.Fatalf("sub dir rows mismatch (want entry-only nested/other): %+v", subRows)
	}
	for _, row := range subRows {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("sub dir synthesized parent row: %+v", row)
		}
	}
}
