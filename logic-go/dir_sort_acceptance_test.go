package logic

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// In-process port of logic-go/dir-sort-check.mjs (stage 34, M7-T6).
// Drives the Dir listing sort assertions over the service handler:
// legacy/explicit asc+desc ordering, intermingled dirs/files, tie breaks,
// toggles, invalid/stale/read-only/confine, restore roundtrip validation,
// and watcher refresh preservation. Socket transport/cleanup/timeout
// boundaries stay covered by stage 7, watcher delivery by stages 25/30, and
// the canonical C parity fixtures by stage 4/19.

var dsaAllSorts = []string{
	"name", "name-asc", "name-desc",
	"size", "size-asc", "size-desc",
	"time", "time-asc", "time-desc",
}

type dsaSortFixtureFile struct {
	name  string
	size  int
	mtime int64
}

type dsaSortFixtureDir struct {
	name  string
	mtime int64
}

var dsaSortFixtureDirs = []dsaSortFixtureDir{
	{"dirA", 1700000300},
	{"dirB", 1700000100},
	{"dirC", 1700000200},
}

var dsaSortFixtureFiles = []dsaSortFixtureFile{
	{"tiny.txt", 1, 1700000400},
	{"a.txt", 10, 1700000400},
	{"b.txt", 30, 1700000100},
	{"c.txt", 20, 1700000300},
	{"tie-a.txt", 15, 1700000200},
	{"tie-b.txt", 15, 1700000200},
	{"big.txt", 9000, 1700000100},
}

func dsaWriteSortedWork(t *testing.T, work string) map[string]int64 {
	t.Helper()
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	for _, d := range dsaSortFixtureDirs {
		if err := os.MkdirAll(filepath.Join(work, d.name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range dsaSortFixtureFiles {
		text := make([]byte, f.size)
		for i := range text {
			text[i] = byte('a' + (i % 26))
		}
		if err := os.WriteFile(filepath.Join(work, f.name), text, 0666); err != nil {
			t.Fatal(err)
		}
	}
	dirSizes := make(map[string]int64)
	for _, d := range dsaSortFixtureDirs {
		p := filepath.Join(work, d.name)
		mt := time.Unix(d.mtime, 0)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		dirSizes[d.name] = st.Size()
	}
	for _, f := range dsaSortFixtureFiles {
		mt := time.Unix(f.mtime, 0)
		p := filepath.Join(work, f.name)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	return dirSizes
}

func dsaCanonicalSortValue(sortValue string) string {
	switch sortValue {
	case "name":
		return "name-asc"
	case "size":
		return "size-asc"
	case "time":
		return "time-desc"
	}
	return sortValue
}

func dsaCompareSortNames(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func dsaExpectedSortNames(sortValue string, dirSizes map[string]int64) []string {
	canon := dsaCanonicalSortValue(sortValue)
	parts := strings.SplitN(canon, "-", 2)
	field := parts[0]
	desc := len(parts) > 1 && parts[1] == "desc"
	type item struct {
		name  string
		path  string
		kind  string
		size  int64
		mtime int64
	}
	items := make([]item, 0, len(dsaSortFixtureDirs)+len(dsaSortFixtureFiles))
	for _, d := range dsaSortFixtureDirs {
		items = append(items, item{
			name: d.name, path: d.name, kind: "dir",
			size: dirSizes[d.name], mtime: d.mtime * 1e9,
		})
	}
	for _, f := range dsaSortFixtureFiles {
		items = append(items, item{
			name: f.name, path: f.name, kind: "file",
			size: int64(f.size), mtime: f.mtime * 1e9,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if field == "size" && a.size != b.size {
			if desc {
				return a.size > b.size
			}
			return a.size < b.size
		}
		if field == "time" && a.mtime != b.mtime {
			if desc {
				return a.mtime > b.mtime
			}
			return a.mtime < b.mtime
		}
		if field == "name" && a.name != b.name {
			c := dsaCompareSortNames(a.name, b.name)
			if desc {
				return c > 0
			}
			return c < 0
		}
		if n := dsaCompareSortNames(a.name, b.name); n != 0 {
			return n < 0
		}
		return dsaCompareSortNames(a.path, b.path) < 0
	})
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.name)
	}
	return out
}

func dsaListingEntries(listing map[string]any) []map[string]any {
	raw, _ := listing["entries"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if e, ok := item.(map[string]any); ok {
			out = append(out, e)
		}
	}
	return out
}

func dsaEntryNames(listing map[string]any) string {
	entries := dsaListingEntries(listing)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if s, ok := e["name"].(string); ok {
			names = append(names, s)
		}
	}
	return strings.Join(names, ",")
}

func dsaAssertOrdering(t *testing.T, r map[string]any, viewID, sortValue, label string, dirSizes map[string]int64) map[string]any {
	t.Helper()
	listing := visListingField(t, r, viewID)
	canon := dsaCanonicalSortValue(sortValue)
	expectNames := dsaExpectedSortNames(canon, dirSizes)
	entries := dsaListingEntries(listing)
	gotNames := dsaEntryNames(listing)
	if len(entries) != len(expectNames) {
		t.Fatalf("%s: entry count want %d got %d (%s)", label, len(expectNames), len(entries), gotNames)
	}
	if gotNames != strings.Join(expectNames, ",") {
		t.Fatalf("%s: order want %s got %s", label, strings.Join(expectNames, ","), gotNames)
	}
	if strings.HasPrefix(canon, "size-") {
		fileBeforeDir := false
		dirBeforeFile := false
		for i, e := range entries {
			kind, _ := e["kind"].(string)
			for _, later := range entries[i+1:] {
				lk, _ := later["kind"].(string)
				if kind == "file" && lk == "dir" {
					fileBeforeDir = true
				}
				if kind == "dir" && lk == "file" {
					dirBeforeFile = true
				}
			}
		}
		if !fileBeforeDir {
			t.Fatalf("%s: no file before directory in size sort: %s", label, gotNames)
		}
		if !dirBeforeFile {
			t.Fatalf("%s: no file after directory in size sort: %s", label, gotNames)
		}
	}
	for _, e := range entries {
		m, ok := e["mtime"].(float64)
		if !ok || math.Trunc(m) != m || m <= 0 {
			t.Fatalf("%s: entry mtime missing/invalid: %v", label, e)
		}
		path, _ := e["path"].(string)
		if strings.HasPrefix(path, "/") || strings.Contains(path, "/../") {
			t.Fatalf("%s: entry path not workspace-relative: %v", label, e)
		}
	}
	if sortWant, _ := listing["sort"].(string); sortWant != canon {
		t.Fatalf("%s: listing.sort want %s got %v", label, canon, listing["sort"])
	}
	return listing
}

func dsaAssertRowsMatchEntries(t *testing.T, r map[string]any, viewID string, listing map[string]any, label string) {
	t.Helper()
	view, _ := r["view"].(map[string]any)
	views, _ := view["views"].([]any)
	var rows []any
	found := false
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v != nil && v["id"] == viewID {
			rows, _ = v["rows"].([]any)
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("%s: missing view rows", label)
	}
	entries := dsaListingEntries(listing)
	if len(rows) != len(entries) {
		t.Fatalf("%s: rows/entries count mismatch %d/%d", label, len(rows), len(entries))
	}
	for i, raw := range rows {
		row, _ := raw.(map[string]any)
		kind, _ := row["kind"].(string)
		wantKind, _ := entries[i]["kind"].(string)
		cells, _ := row["cells"].([]any)
		var cellText string
		if len(cells) > 0 {
			cell, _ := cells[0].(map[string]any)
			cellText, _ = cell["text"].(string)
		}
		if kind != wantKind || cellText != entries[i]["name"] {
			t.Fatalf("%s: row %d mismatch: %v", label, i, row)
		}
	}
}

type dsaSession struct {
	t   *testing.T
	svc *contextService
	ioc *revealCaptureIO
	seq int
}

func (s *dsaSession) req(op string, fields map[string]any) map[string]any {
	s.t.Helper()
	base := map[string]any{"v": 1, "id": fmt.Sprintf("r%d", len(s.ioc.responses)+1), "op": op}
	for k, v := range fields {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		s.t.Fatal(err)
	}
	s.svc.handleLine(string(line))
	r := s.ioc.lastResponse(s.t)
	if n, ok := r["seq"].(float64); ok {
		s.seq = int(n)
	}
	return r
}

func dsaNewService(t *testing.T, work, role, contextID, restorePath, token string, loadRestore bool) (*contextService, *revealCaptureIO, map[string]any) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, contextID, role, 8)
	svc.dirWatchIntervalMs = 0
	svc.fileWatchIntervalMs = 0
	svc.restorePath = restorePath
	if token != "" {
		svc.authToken = token
	}
	t.Cleanup(func() { svc.closeAsync() })
	if loadRestore && restorePath != "" {
		if _, err := svc.loadRestoreIfExists(restorePath); err != nil {
			t.Fatalf("restore load failed: %v", err)
		}
	}
	hello := map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	}
	if token != "" {
		hello["token"] = token
	}
	line, err := json.Marshal(hello)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	r := ioc.lastResponse(t)
	if r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc, r
}

func dsaRestoredListingView(t *testing.T, r map[string]any) (string, map[string]any) {
	t.Helper()
	view, _ := r["view"].(map[string]any)
	views, _ := view["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v == nil || v["kind"] != "listing" {
			continue
		}
		if listing, ok := v["listing"].(map[string]any); ok {
			id, _ := v["id"].(string)
			return id, listing
		}
	}
	t.Fatalf("restored listing view missing: %v", r)
	return "", nil
}

func dsaParseRestoreListing(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	views, _ := saved["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v != nil && v["kind"] == "listing" {
			if listing, ok := v["listing"].(map[string]any); ok {
				return listing
			}
		}
	}
	t.Fatalf("saved listing missing from restore file")
	return nil
}

func dsaMarksJoin(listing map[string]any) string {
	raw, _ := listing["marks"].([]any)
	marks := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			marks = append(marks, s)
		}
	}
	return strings.Join(marks, ",")
}

func dsaCloneMap(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func dsaRestoreListingInMap(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	views, _ := m["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v != nil && v["kind"] == "listing" {
			if listing, ok := v["listing"].(map[string]any); ok {
				return listing
			}
		}
	}
	t.Fatalf("restore map listing missing")
	return nil
}

func TestDirSortAcceptanceStdioOrderingTogglesValidationCanonical(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "sort-work")
	dirSizes := dsaWriteSortedWork(t, work)
	svc, ioc, hello := dsaNewService(t, work, "command", "ctx-dir-sort-stdio", "", "", false)
	s := &dsaSession{t: t, svc: svc, ioc: ioc, seq: dfaSeqOf(hello)}

	r := s.req("state", nil)
	state0, _ := r["state"].(string)
	frame0, _ := r["frame"].(string)
	vaAssertCanonicalContract(t, "sort-baseline", state0, frame0)
	r = s.req("open-dir", map[string]any{"base": "workspace", "path": "."})
	if r["ok"] != true || r["view_id"] == nil {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	listing := visListingField(t, r, dirID)
	if listing["sort"] != "time-desc" {
		t.Fatalf("default sort want time-desc got %v", listing["sort"])
	}
	dsaAssertOrdering(t, r, dirID, "time-desc", "default time-desc", dirSizes)
	dsaAssertRowsMatchEntries(t, r, dirID, listing, "default time-desc")

	// Every legacy and explicit sort value, with entries/rows ordering.
	for _, value := range dsaAllSorts {
		before := s.seq
		r = s.req("dir", map[string]any{
			"view": dirID, "action": "sort", "value": value, "base_seq": before,
		})
		if r["ok"] != true || dfaSeqOf(r) != before+1 {
			t.Fatalf("sort %s failed: %v", value, r)
		}
		listing = dsaAssertOrdering(t, r, dirID, value, "sort "+value, dirSizes)
		dsaAssertRowsMatchEntries(t, r, dirID, listing, "sort "+value)
	}

	getNames := func(value string) string {
		t.Helper()
		r := s.req("dir", map[string]any{
			"view": dirID, "action": "sort", "value": value, "base_seq": s.seq,
		})
		if r["ok"] != true {
			t.Fatalf("alias sort %s failed: %v", value, r)
		}
		return dsaEntryNames(visListingField(t, r, dirID))
	}
	if getNames("size") != getNames("size-asc") {
		t.Fatal("legacy size != size-asc")
	}
	if getNames("name") != getNames("name-asc") {
		t.Fatal("legacy name != name-asc")
	}
	if getNames("time") != getNames("time-desc") {
		t.Fatal("legacy time != time-desc")
	}

	// Toggle: same field flips current direction; switching fields adopts the
	// requested/default direction and stores the canonical explicit value.
	r = s.req("dir", map[string]any{
		"view": dirID, "action": "sort", "value": "name", "base_seq": s.seq,
	})
	if r["ok"] != true || visListingField(t, r, dirID)["sort"] != "name-asc" {
		t.Fatalf("reset name failed: %v", r)
	}
	toggleSteps := []struct {
		value  string
		toggle bool
		want   string
	}{
		{"name", true, "name-desc"},
		{"name", true, "name-asc"},
		{"size", true, "size-asc"},
		{"size", true, "size-desc"},
		{"time", true, "time-desc"},
		{"time", true, "time-asc"},
		{"time-desc", true, "time-desc"},
		{"time-desc", true, "time-asc"},
	}
	for _, step := range toggleSteps {
		before := s.seq
		r = s.req("dir", map[string]any{
			"view": dirID, "action": "sort", "value": step.value,
			"toggle": step.toggle, "base_seq": before,
		})
		if r["ok"] != true || dfaSeqOf(r) != before+1 {
			t.Fatalf("toggle %s failed: %v", step.value, r)
		}
		listing = visListingField(t, r, dirID)
		if listing["sort"] != step.want {
			t.Fatalf("toggle %s want %s got %v", step.value, step.want, listing["sort"])
		}
		dsaAssertOrdering(t, r, dirID, step.want, "toggle "+step.value, dirSizes)
	}

	// Invalid sort/toggle values: structured error, no mutation, no seq bump.
	r = s.req("view", nil)
	badBefore := visListingField(t, r, dirID)
	sortBefore := badBefore["sort"]
	revBefore := badBefore["revision"]
	badCases := []struct {
		label  string
		fields map[string]any
	}{
		{"bogus", map[string]any{"value": "bogus"}},
		{"numeric", map[string]any{"value": 7}},
		{"missing", map[string]any{}},
		{"bad-toggle-type", map[string]any{"value": "name", "toggle": "yes"}},
		{"bad-toggle-with-bogus", map[string]any{"value": "bogus", "toggle": true}},
	}
	for _, tc := range badCases {
		before := s.seq
		req := map[string]any{
			"view": dirID, "action": "sort", "base_seq": before,
		}
		for k, v := range tc.fields {
			req[k] = v
		}
		r = s.req("dir", req)
		if r["ok"] != false || r["code"] != "invalid_request" || dfaSeqOf(r) != before {
			t.Fatalf("invalid sort %s mismatch: %v", tc.label, r)
		}
	}
	r = s.req("view", nil)
	listing = visListingField(t, r, dirID)
	if dfaSeqOf(r) != s.seq {
		t.Fatal("invalid sort bumped seq")
	}
	if listing["sort"] != sortBefore || listing["revision"] != revBefore {
		t.Fatalf("invalid sort mutated listing: sort=%v rev=%v", listing["sort"], listing["revision"])
	}

	// Stale base_seq: conflict, no mutation, no seq bump.
	stale := s.seq - 1
	r = s.req("dir", map[string]any{
		"view": dirID, "action": "sort", "value": "name-desc", "base_seq": stale,
	})
	if r["ok"] != false || r["code"] != "conflict" || dfaSeqOf(r) != s.seq ||
		int(r["current_seq"].(float64)) != s.seq || int(r["base_seq"].(float64)) != stale {
		t.Fatalf("stale sort mismatch: %v", r)
	}
	r = s.req("view", nil)
	listing = visListingField(t, r, dirID)
	if dfaSeqOf(r) != s.seq || listing["sort"] != sortBefore || listing["revision"] != revBefore {
		t.Fatalf("stale sort mutated listing")
	}

	// Canonical v0 state/frame unchanged by all Dir listing sort ops.
	r = s.req("state", nil)
	if r["state"] != state0 || r["frame"] != frame0 || dfaSeqOf(r) != s.seq {
		t.Fatalf("dir sort ops changed canonical state/frame seq=%d want=%d", dfaSeqOf(r), s.seq)
	}
	vaAssertCanonicalContract(t, "sort-after", state0, frame0)
}

func TestDirSortAcceptanceReadOnlyConfineRestore(t *testing.T) {
	t.Parallel()
	t.Run("read-only", func(t *testing.T) {
		t.Parallel()
		work := filepath.Join(t.TempDir(), "sort-work")
		dsaWriteSortedWork(t, work)
		svc, ioc, hello := dsaNewService(t, work, "read-only", "ctx-dir-sort-ro", "", "", false)
		s := &dsaSession{t: t, svc: svc, ioc: ioc, seq: dfaSeqOf(hello)}
		r := s.req("state", nil)
		seq := s.seq
		r = s.req("dir", map[string]any{"action": "sort", "value": "time-asc", "base_seq": seq})
		if r["ok"] != false || r["code"] != "capability_denied" || dfaSeqOf(r) != seq {
			t.Fatalf("read-only sort denial mismatch: %v", r)
		}
		r = s.req("dir", map[string]any{"action": "sort", "value": "name", "toggle": true, "base_seq": seq})
		if r["ok"] != false || r["code"] != "capability_denied" || dfaSeqOf(r) != seq {
			t.Fatalf("read-only toggle denial mismatch: %v", r)
		}
		r = s.req("state", nil)
		if dfaSeqOf(r) != seq {
			t.Fatalf("read-only sort denial bumped seq")
		}
	})
	t.Run("confine", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		work := filepath.Join(base, "work")
		outside := filepath.Join(base, "outside")
		if err := os.MkdirAll(filepath.Join(work, "live"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(outside, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "live", "one.txt"), []byte("one\n"), 0666); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "live", "two.txt"), []byte("two-two\n"), 0666); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside\n"), 0666); err != nil {
			t.Fatal(err)
		}
		svc, ioc, hello := dsaNewService(t, work, "command", "ctx-dir-sort-confine", "", "", false)
		s := &dsaSession{t: t, svc: svc, ioc: ioc, seq: dfaSeqOf(hello)}
		r := s.req("open-dir", map[string]any{"base": "workspace", "path": "live"})
		dirID, _ := r["view_id"].(string)
		seq := s.seq
		r = s.req("dir", map[string]any{"view": dirID, "action": "sort", "value": "time-asc", "base_seq": seq})
		if r["ok"] != true {
			t.Fatalf("confine setup sort failed: %v", r)
		}
		rev := visListingField(t, r, dirID)["revision"]
		if err := os.RemoveAll(filepath.Join(work, "live")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(work, "live")); err != nil {
			t.Fatal(err)
		}
		before := s.seq
		r = s.req("dir", map[string]any{"view": dirID, "action": "sort", "value": "name-desc", "base_seq": before})
		if r["ok"] != true || dfaSeqOf(r) != before+1 {
			t.Fatalf("symlinked dir sort failed: %v", r)
		}
		listing := visListingField(t, r, dirID)
		entries := dsaListingEntries(listing)
		if listing["sort"] != "name-desc" || listing["revision"] == rev ||
			len(entries) != 2 || entries[0]["name"] != "two.txt" {
			t.Fatalf("symlinked dir sort listing mismatch: %v", listing)
		}
		before = s.seq
		r = s.req("dir", map[string]any{"view": dirID, "action": "refresh", "base_seq": before})
		if r["ok"] != true || dfaSeqOf(r) != before+1 {
			t.Fatalf("symlinked dir refresh failed: %v", r)
		}
		if !visListingHas(visListingField(t, r, dirID), "secret.txt") {
			t.Fatal("symlinked dir refresh did not read outside directory")
		}
		if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
			t.Fatalf("symlinked dir sort mutated outside directory: %v", err)
		}
	})
	t.Run("restore", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		work := filepath.Join(root, "restore-work")
		restoreFile := filepath.Join(root, "restore-sort.json")
		const contextID = "ctx-dir-sort-restore"
		dirSizes := dsaWriteSortedWork(t, work)

		svc, ioc, hello := dsaNewService(t, work, "command", contextID, restoreFile, "", true)
		s := &dsaSession{t: t, svc: svc, ioc: ioc, seq: dfaSeqOf(hello)}
		r := s.req("open-dir", map[string]any{"base": "workspace", "path": "."})
		dirID, _ := r["view_id"].(string)
		r = s.req("dir", map[string]any{"view": dirID, "action": "sort", "value": "time-asc", "base_seq": s.seq})
		if r["ok"] != true {
			t.Fatalf("restore setup time-asc failed: %v", r)
		}
		r = s.req("dir", map[string]any{"view": dirID, "action": "mark", "path": "a.txt", "base_seq": s.seq})
		if r["ok"] != true {
			t.Fatalf("restore setup mark failed: %v", r)
		}
		r = s.req("restore-save", nil)
		if r["ok"] != true {
			t.Fatalf("restore-save failed: %v", r)
		}
		restoreText, err := os.ReadFile(restoreFile)
		if err != nil {
			t.Fatal(err)
		}
		savedListing := dsaParseRestoreListing(t, restoreText)
		if savedListing["sort"] != "time-asc" || dsaMarksJoin(savedListing) != "a.txt" {
			t.Fatalf("restore-save sort/marks mismatch: %v", savedListing)
		}
		svc.closeAsync()

		// Reload preserves the saved time-asc sort and marks.
		svc2, ioc2, hello2 := dsaNewService(t, work, "command", contextID, restoreFile, "", true)
		s2 := &dsaSession{t: t, svc: svc2, ioc: ioc2, seq: dfaSeqOf(hello2)}
		r = s2.req("view", nil)
		if r["ok"] != true {
			t.Fatalf("restore reload view failed: %v", r)
		}
		dirID2, listingView := dsaRestoredListingView(t, r)
		dsaAssertOrdering(t, r, dirID2, "time-asc", "restore reload time-asc", dirSizes)
		if dsaMarksJoin(listingView) != "a.txt" {
			t.Fatalf("restore reload marks lost: %v", listingView["marks"])
		}
		r = s2.req("dir", map[string]any{"view": dirID2, "action": "sort", "value": "time-desc", "base_seq": s2.seq})
		if r["ok"] != true {
			t.Fatalf("restore reload time-desc sort failed: %v", r)
		}
		r = s2.req("restore-save", nil)
		if r["ok"] != true {
			t.Fatalf("restore reload save failed: %v", r)
		}
		svc2.closeAsync()
		svc3, ioc3, hello3 := dsaNewService(t, work, "command", contextID, restoreFile, "", true)
		s3 := &dsaSession{t: t, svc: svc3, ioc: ioc3, seq: dfaSeqOf(hello3)}
		r = s3.req("view", nil)
		dirID3, _ := dsaRestoredListingView(t, r)
		dsaAssertOrdering(t, r, dirID3, "time-desc", "restore reload time-desc", dirSizes)
		svc3.closeAsync()

		var base map[string]any
		if err := json.Unmarshal(restoreText, &base); err != nil {
			t.Fatal(err)
		}
		loadRestoreSort := func(restorePath, expectedSort, label string) {
			t.Helper()
			rs, rio, rhello := dsaNewService(t, work, "command", contextID, restorePath, "", true)
			rsess := &dsaSession{t: t, svc: rs, ioc: rio, seq: dfaSeqOf(rhello)}
			rv := rsess.req("view", nil)
			if rv["ok"] != true {
				t.Fatalf("%s: restored view failed: %v", label, rv)
			}
			rid, _ := dsaRestoredListingView(t, rv)
			dsaAssertOrdering(t, rv, rid, expectedSort, label, dirSizes)
			if rv2 := rsess.req("restore-save", nil); rv2["ok"] != true {
				t.Fatalf("%s: restore-save after load failed: %v", label, rv2)
			}
			data, err := os.ReadFile(restorePath)
			if err != nil {
				t.Fatal(err)
			}
			rl := dsaParseRestoreListing(t, data)
			canon := dsaCanonicalSortValue(expectedSort)
			if rl["sort"] != canon {
				t.Fatalf("%s: re-saved sort want %s got %v", label, canon, rl["sort"])
			}
			rs.closeAsync()
		}

		for _, value := range dsaAllSorts {
			clone := dsaCloneMap(t, base)
			dsaRestoreListingInMap(t, clone)["sort"] = value
			p := filepath.Join(root, "restore-"+value+".json")
			data, _ := json.MarshalIndent(clone, "", "  ")
			if err := os.WriteFile(p, data, 0600); err != nil {
				t.Fatal(err)
			}
			loadRestoreSort(p, value, "restore sort "+value)
		}
		{
			clone := dsaCloneMap(t, base)
			delete(dsaRestoreListingInMap(t, clone), "sort")
			p := filepath.Join(root, "restore-old-absent-sort.json")
			data, _ := json.MarshalIndent(clone, "", "  ")
			if err := os.WriteFile(p, data, 0600); err != nil {
				t.Fatal(err)
			}
			loadRestoreSort(p, "time-desc", "restore absent sort default")
		}
		{
			clone := dsaCloneMap(t, base)
			dsaRestoreListingInMap(t, clone)["sort"] = "bogus"
			p := filepath.Join(root, "restore-bad-sort.json")
			data, _ := json.MarshalIndent(clone, "", "  ")
			if err := os.WriteFile(p, data, 0600); err != nil {
				t.Fatal(err)
			}
			rs, rio, rhello := dsaNewService(t, work, "command", contextID, p, "", true)
			rsess := &dsaSession{t: t, svc: rs, ioc: rio, seq: dfaSeqOf(rhello)}
			summary := strings.ToLower(rs.restoreSalvage.summaryLine())
			if strings.Contains(summary, "salvaged") == false ||
				strings.Contains(summary, "listing_sort_default") == false {
				t.Fatalf("bad restore sort missing safe salvage diagnostic: %s", summary)
			}
			rv := rsess.req("view", nil)
			rid, _ := dsaRestoredListingView(t, rv)
			dsaAssertOrdering(t, rv, rid, "time-desc", "restore bad sort salvage default", dirSizes)
			if rv2 := rsess.req("restore-save", nil); rv2["ok"] != true {
				t.Fatalf("bad restore sort save failed: %v", rv2)
			}
			saved, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if dsaParseRestoreListing(t, saved)["sort"] != "time-desc" {
				t.Fatalf("bad restore sort re-saved not time-desc")
			}
			rs.closeAsync()
		}
	})
}

func dfaEventViewListing(t *testing.T, ev map[string]any, viewID string) map[string]any {
	t.Helper()
	view, _ := ev["view"].(map[string]any)
	views, _ := view["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v != nil && v["id"] == viewID {
			listing, _ := v["listing"].(map[string]any)
			if listing == nil {
				t.Fatalf("event view %s missing listing", viewID)
			}
			return listing
		}
	}
	t.Fatalf("event view %s missing", viewID)
	return nil
}

func dsaEventHasRow(t *testing.T, ev map[string]any, viewID, kind, text string) bool {
	t.Helper()
	view, _ := ev["view"].(map[string]any)
	views, _ := view["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v == nil || v["id"] != viewID {
			continue
		}
		rows, _ := v["rows"].([]any)
		for _, rr := range rows {
			row, _ := rr.(map[string]any)
			if row == nil || row["kind"] != kind {
				continue
			}
			cells, _ := row["cells"].([]any)
			if len(cells) > 0 {
				cell, _ := cells[0].(map[string]any)
				if cell != nil && cell["text"] == text {
					return true
				}
			}
		}
	}
	return false
}

func dsaWaitWatchEvent(t *testing.T, ioc *revealCaptureIO, afterSeq int, dirID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		ioc.mu.Lock()
		for _, raw := range ioc.events {
			var ev map[string]any
			if err := json.Unmarshal(raw, &ev); err != nil {
				continue
			}
			if ev["type"] != "event" {
				continue
			}
			seq, _ := ev["seq"].(float64)
			if int(seq) <= afterSeq {
				continue
			}
			audit, _ := ev["audit"].(map[string]any)
			if audit == nil || audit["source"] != "dir-watch" || audit["actor"] != "watcher" {
				continue
			}
			view, _ := ev["view"].(map[string]any)
			views, _ := view["views"].([]any)
			hasNew := false
			for _, rv := range views {
				v, _ := rv.(map[string]any)
				if v == nil || v["id"] != dirID {
					continue
				}
				listing, _ := v["listing"].(map[string]any)
				if listing != nil && visListingHas(listing, "new.txt") {
					hasNew = true
				}
			}
			if hasNew {
				ioc.mu.Unlock()
				return ev
			}
		}
		ioc.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for dir-watch event after seq=%d", afterSeq)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestDirSortAcceptanceWatcherPreserveTokens(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "watch-work")
	restoreFile := filepath.Join(root, "watch-restore.json")
	const token = "DIR_SORT_SOCKET_TOKEN_SECRET_4a1f"
	const secretText = "DIR_SORT_SECRET_FILE_CONTENT"
	dirSizes := dsaWriteSortedWork(t, work)
	svc, ioc, hello := dsaNewService(t, work, "command", "ctx-dir-sort-watch", restoreFile, token, true)
	svc.dirWatchIntervalMs = 50
	s := &dsaSession{t: t, svc: svc, ioc: ioc, seq: dfaSeqOf(hello)}

	r := s.req("open-dir", map[string]any{"base": "workspace", "path": "."})
	if r["ok"] != true || r["view_id"] == nil {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	r = s.req("dir", map[string]any{"view": dirID, "action": "sort", "value": "time-desc", "base_seq": s.seq})
	if r["ok"] != true {
		t.Fatalf("sort failed: %v", r)
	}
	dsaAssertOrdering(t, r, dirID, "time-desc", "watch setup time-desc", dirSizes)
	r = s.req("dir", map[string]any{"view": dirID, "action": "mark", "path": "a.txt", "base_seq": s.seq})
	if r["ok"] != true || dsaMarksJoin(map[string]any{"marks": r["marks"]}) != "a.txt" {
		t.Fatalf("mark failed: %v", r)
	}
	wantOrder := dsaExpectedSortNames("time-desc", dirSizes)
	selIndex := -1
	for i, name := range wantOrder {
		if name == "c.txt" {
			selIndex = i
		}
	}
	if selIndex < 0 {
		t.Fatal("c.txt missing from time-desc expectation")
	}
	r = s.req("dir", map[string]any{"view": dirID, "action": "select", "index": selIndex, "base_seq": s.seq})
	if r["ok"] != true {
		t.Fatalf("select c.txt failed: %v", r)
	}
	sel, _ := visListingField(t, r, dirID)["selection"].(map[string]any)
	if sel == nil || sel["path"] != "c.txt" {
		t.Fatalf("select c.txt listing mismatch: %v", r)
	}
	r = s.req("subscribe", map[string]any{"since_seq": s.seq})
	if r["ok"] != true {
		t.Fatalf("subscribe failed: %v", r)
	}

	// Establish the watcher baseline at the current listing state.
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing root listing record")
	}
	watchState := svc.dirWatchWorker.ensureViewState(rec.ID, rec.Dir.Path, rec.Dir.watchGen)
	applyWatch := func() bool {
		t.Helper()
		full, complete := computeDirWatchFullScanFilterEx(work, rec.Dir.Path, nil, nil,
			rec.Dir.ShowHidden, rec.Dir.ShowBackups)
		if complete == false {
			t.Fatal("watch full scan incomplete")
		}
		imm := computeDirWatchImmediateFilterEx(work, rec.Dir.Path, nil, nil,
			rec.Dir.ShowHidden, rec.Dir.ShowBackups)
		res := dirWatchResult{
			job: dirWatchJob{
				workRoot: work, recID: rec.ID, path: rec.Dir.Path,
				gen: rec.Dir.watchGen, wantRoot: rec.Dir.watchSig == "",
				showHidden: rec.Dir.ShowHidden, showBackups: rec.Dir.ShowBackups,
			},
			sig: full.sig, topHashes: full.topHashes, entries: full.entries,
			imm: imm, rootEntries: imm.entries, rootOK: true,
			started: time.Now(), duration: time.Millisecond,
		}
		changed := svc.applyDirWatchFullResult(rec, watchState, res)
		svc.dirWatchScheduleAfterFull(watchState, res)
		return changed
	}
	if applyWatch() {
		t.Fatal("watch baseline reported change")
	}
	// External file creation (atomic rename with final mtime) triggers a watch
	// refresh that preserves sort, marks and selection by path.
	tmpNew := filepath.Join(root, "watch-new.tmp")
	if err := os.WriteFile(tmpNew, []byte(secretText+"\n"), 0666); err != nil {
		t.Fatal(err)
	}
	mt := time.Unix(1700000500, 0)
	if err := os.Chtimes(tmpNew, mt, mt); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpNew, filepath.Join(work, "new.txt")); err != nil {
		t.Fatal(err)
	}
	beforeWatchSeq := s.seq
	if !applyWatch() {
		t.Fatal("external new.txt not detected by watcher scan")
	}
	svc.dirWatchChanged = true
	svc.flushDirWatchPublish()
	ev := dsaWaitWatchEvent(t, ioc, beforeWatchSeq, dirID)
	evSeq, _ := ev["seq"].(float64)
	s.seq = int(evSeq)
	watched := dfaEventViewListing(t, ev, dirID)
	inval, _ := watched["invalidation"].(map[string]any)
	if inval == nil || inval["mode"] != "watch" {
		t.Fatalf("watch invalidation mode mismatch: %v", watched["invalidation"])
	}
	if watched["sort"] != "time-desc" {
		t.Fatalf("watch did not preserve sort: %v", watched["sort"])
	}
	if dsaMarksJoin(watched) != "a.txt" {
		t.Fatalf("watch did not preserve marks: %v", watched["marks"])
	}
	sel, _ = watched["selection"].(map[string]any)
	if sel == nil || sel["path"] != "c.txt" {
		t.Fatalf("watch did not preserve selection: %v", watched["selection"])
	}
	wantWatch := "new.txt," + strings.Join(dsaExpectedSortNames("time-desc", dirSizes), ",")
	if got := dsaEntryNames(watched); got != wantWatch {
		t.Fatalf("watch time-desc order mismatch: %s want %s", got, wantWatch)
	}
	if !dsaEventHasRow(t, ev, dirID, "file", "new.txt") {
		t.Fatal("watch event rows missing new.txt")
	}

	// Token/secret non-leak across responses, events, logs, view/state/frame,
	// and restore-save.
	r = s.req("restore-save", nil)
	if r["ok"] != true {
		t.Fatalf("watch restore-save failed: %v", r)
	}
	restoreBytes, err := os.ReadFile(restoreFile)
	if err != nil {
		t.Fatal(err)
	}
	restoreText := string(restoreBytes)
	stateResp := s.req("state", nil)
	if stateResp["ok"] != true {
		t.Fatalf("watch state failed: %v", stateResp)
	}
	viewJSON, _ := json.Marshal(stateResp["view"])
	stateStr, _ := stateResp["state"].(string)
	frameStr, _ := stateResp["frame"].(string)
	allText := strings.Join([]string{
		dfaAllText(ioc), string(viewJSON), stateStr, frameStr, restoreText,
	}, "\n")
	if strings.Contains(allText, token) {
		t.Fatal("capability token leaked in watcher output")
	}
	if strings.Contains(allText, secretText) {
		t.Fatal("file content leaked in watcher output")
	}
	restoredListing := dsaParseRestoreListing(t, restoreBytes)
	if restoredListing["sort"] != "time-desc" {
		t.Fatalf("watch restore-save sort mismatch: %v", restoredListing["sort"])
	}
}
