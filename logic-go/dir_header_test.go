package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDirHeaderMetadataSegmentsAndNavigate(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for _, d := range []string{"sub", "sub/deep"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "sub", "deep", "leaf.txt"), []byte("leaf\n"), 0644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir . failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	_, listing := buildDirSurface(svc.vm.byDirPath["."].Dir)
	if listing.Header == nil || listing.Header.Icon != "dir" {
		t.Fatalf("workspace header missing: %+v", listing.Header)
	}
	wantSegs := []dirListingHeaderSegment{{Label: "/", Path: ".", Kind: "root"}}
	if fmt.Sprint(listing.Header.Segments) != fmt.Sprint(wantSegs) {
		t.Fatalf("workspace header segments = %+v, want %+v", listing.Header.Segments, wantSegs)
	}
	// Navigate via the header path target for the first workspace segment.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"nav-sub","op":"dir","view":%q,"action":"navigate","path":"sub/deep"}`, viewID))
	if r["ok"] != true || r["path"] != "sub/deep" {
		t.Fatalf("dir navigate sub/deep failed: %v", r)
	}
	rec := svc.vm.byID[viewID]
	if rec == nil || rec.Dir == nil || rec.Dir.Path != "sub/deep" || rec.Title != "Dir sub/deep" {
		t.Fatalf("navigate state mismatch: %+v", rec)
	}
	if rec.Dir.Cursor != 0 {
		t.Fatalf("navigate cursor = %d, want 0", rec.Dir.Cursor)
	}
	if len(rec.Dir.History) != 1 || rec.Dir.History[0] != "." {
		t.Fatalf("navigate history = %v, want [.]", rec.Dir.History)
	}
	_, listing = buildDirSurface(rec.Dir)
	wantDeep := []dirListingHeaderSegment{
		{Label: "/", Path: ".", Kind: "root"},
		{Label: "sub", Path: "sub", Kind: "segment"},
		{Label: "deep", Path: "sub/deep", Kind: "segment"},
	}
	if listing.Header == nil || fmt.Sprint(listing.Header.Segments) != fmt.Sprint(wantDeep) {
		t.Fatalf("deep header segments = %+v, want %+v", listing.Header, wantDeep)
	}
	for _, row := range dirDisplayRows(rec.Dir) {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("navigated listing synthesized parent row: %+v", row)
		}
	}
	// Clicking the root segment targets the workspace base ".".
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"nav-root","op":"dir","view":%q,"action":"navigate","path":"."}`, viewID))
	if r["ok"] != true || r["path"] != "." {
		t.Fatalf("dir navigate root failed: %v", r)
	}
	if len(rec.Dir.History) != 2 || rec.Dir.History[1] != "sub/deep" {
		t.Fatalf("root nav history = %v", rec.Dir.History)
	}
	// Back and up still navigate as before, without any parent row.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"back","op":"dir","view":%q,"action":"back"}`, viewID))
	if r["ok"] != true || r["path"] != "sub/deep" {
		t.Fatalf("back after header navigate failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"up","op":"dir","view":%q,"action":"up"}`, viewID))
	if r["ok"] != true || r["path"] != "sub" {
		t.Fatalf("up from sub/deep failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"enter","op":"dir","view":%q,"action":"select","index":0}`, viewID))
	if r["ok"] != true {
		t.Fatalf("select sub entry failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"enter2","op":"dir","view":%q,"action":"enter"}`, viewID))
	if r["ok"] != true || r["path"] != "sub/deep" {
		t.Fatalf("enter sub/deep failed: %v", r)
	}
	// Invalid navigate path is a structured error with no mutation.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"bad","op":"dir","view":%q,"action":"navigate","path":"\\u0000bad"}`, viewID))
	if r["ok"] != false || rec.Dir.Path != "sub/deep" {
		t.Fatalf("invalid navigate mismatch: %v path=%q", r, rec.Dir.Path)
	}
}

func TestDirHeaderAbsoluteAndAliasSegments(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path string
		want []dirListingHeaderSegment
	}{
		{"/", []dirListingHeaderSegment{{Label: "/", Path: "/", Kind: "root"}}},
		{"/tmp/sub", []dirListingHeaderSegment{
			{Label: "/", Path: "/", Kind: "root"},
			{Label: "tmp", Path: "/tmp", Kind: "segment"},
			{Label: "sub", Path: "/tmp/sub", Kind: "segment"},
		}},
		{"..", []dirListingHeaderSegment{
			{Label: "/", Path: ".", Kind: "root"},
			{Label: "..", Path: "..", Kind: "segment"},
		}},
		{"@samples", []dirListingHeaderSegment{{Label: "@samples", Path: "@samples", Kind: "alias"}}},
		{"@home/sub", []dirListingHeaderSegment{
			{Label: "@home", Path: "@home", Kind: "alias"},
			{Label: "sub", Path: "@home/sub", Kind: "segment"},
		}},
	}
	for _, tc := range cases {
		h := dirListingHeaderForPath(tc.path)
		if h.Icon != "dir" || h.Path != tc.path || fmt.Sprint(h.Segments) != fmt.Sprint(tc.want) {
			t.Fatalf("header(%q) = %+v, want segments %+v", tc.path, h, tc.want)
		}
	}

	// Samples alias header survives a same-path navigate (safe refresh) while
	// navigating away is rejected and read-only.
	work := t.TempDir()
	samples := t.TempDir()
	if err := os.WriteFile(filepath.Join(samples, "go.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	svc, ioc := newRevealTestService(t, work)
	svc.core.samplesRoot = samples
	r := revealReq(t, svc, ioc, `{"v":1,"id":"open-samples","op":"open-dir","path":"@samples"}`)
	if r["ok"] != true {
		t.Fatalf("open @samples failed: %v", r)
	}
	viewID, _ := r["view_id"].(string)
	rec := svc.vm.byID[viewID]
	if rec == nil || rec.Dir == nil || rec.Dir.Path != "@samples" {
		t.Fatalf("missing @samples view: %+v", rec)
	}
	_, listing := buildDirSurface(rec.Dir)
	if listing.Header == nil || len(listing.Header.Segments) != 1 ||
		listing.Header.Segments[0].Path != "@samples" {
		t.Fatalf("@samples header mismatch: %+v", listing.Header)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"samples-same","op":"dir","view":%q,"action":"navigate","path":"@samples"}`, viewID))
	if r["ok"] != true || rec.Dir.Path != "@samples" {
		t.Fatalf("@samples same-path navigate failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"samples-away","op":"dir","view":%q,"action":"navigate","path":"."}`, viewID))
	if r["ok"] != false || rec.Dir.Path != "@samples" {
		t.Fatalf("@samples navigate away mismatch: %v path=%q", r, rec.Dir.Path)
	}

	// @home alias header exposes alias + segment targets and stays confined.
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sub", "home.txt"), []byte("home\n"), 0644); err != nil {
		t.Fatal(err)
	}
	svc.core.homeRoot = home
	r = revealReq(t, svc, ioc, `{"v":1,"id":"open-home","op":"open-dir","path":"@home/sub"}`)
	if r["ok"] != true {
		t.Fatalf("open @home/sub failed: %v", r)
	}
	homeViewID, _ := r["view_id"].(string)
	homeRec := svc.vm.byID[homeViewID]
	if homeRec == nil || homeRec.Dir == nil || homeRec.Dir.Path != "@home/sub" {
		t.Fatalf("missing @home/sub view: %+v", homeRec)
	}
	_, homeListing := buildDirSurface(homeRec.Dir)
	if homeListing.Header == nil || len(homeListing.Header.Segments) != 2 ||
		homeListing.Header.Segments[0].Path != "@home" ||
		homeListing.Header.Segments[1].Path != "@home/sub" {
		t.Fatalf("@home/sub header mismatch: %+v", homeListing.Header)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"home-root","op":"dir","view":%q,"action":"navigate","path":"@home"}`, homeViewID))
	if r["ok"] != true || homeRec.Dir.Path != "@home" {
		t.Fatalf("@home alias segment navigate failed: %v path=%q", r, homeRec.Dir.Path)
	}
	_, homeListing = buildDirSurface(homeRec.Dir)
	if homeListing.Header == nil || len(homeListing.Header.Segments) != 1 ||
		homeListing.Header.Segments[0].Path != "@home" {
		t.Fatalf("@home root header mismatch: %+v", homeListing.Header)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"home-away","op":"dir","view":%q,"action":"navigate","path":"."}`, homeViewID))
	if r["ok"] != false || homeRec.Dir.Path != "@home" {
		t.Fatalf("@home navigate away mismatch: %v path=%q", r, homeRec.Dir.Path)
	}
}
