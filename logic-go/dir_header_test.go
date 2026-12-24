package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func headerAbsSegments(abs string) []dirListingHeaderSegment {
	segs := []dirListingHeaderSegment{{Label: "/", Path: "/", Kind: "root"}}
	if abs == "/" {
		return segs
	}
	acc := ""
	for _, comp := range strings.Split(strings.TrimPrefix(abs, "/"), "/") {
		if comp == "" || comp == "." {
			continue
		}
		acc += "/" + comp
		segs = append(segs, dirListingHeaderSegment{
			Label: comp, Path: acc, Kind: "segment",
		})
	}
	return segs
}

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
	workAbs := dirCanonicalAbsPath(work)
	deepAbs := workAbs + "/sub/deep"
	subAbs := workAbs + "/sub"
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
	if listing.Header.Path != workAbs {
		t.Fatalf("workspace header path = %q, want absolute %q", listing.Header.Path, workAbs)
	}
	wantSegs := headerAbsSegments(workAbs)
	if fmt.Sprint(listing.Header.Segments) != fmt.Sprint(wantSegs) {
		t.Fatalf("workspace header segments = %+v, want %+v", listing.Header.Segments, wantSegs)
	}
	if len(wantSegs) < 2 || wantSegs[0].Path != "/" || wantSegs[len(wantSegs)-1].Path != workAbs {
		t.Fatalf("absolute workspace header segment targets invalid: %+v", wantSegs)
	}

	// Navigate via the absolute deep target (last header segment) from the UI.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"nav-sub","op":"dir","view":%q,"action":"navigate","path":%q}`, viewID, deepAbs))
	if r["ok"] != true || r["path"] != deepAbs {
		t.Fatalf("dir navigate %s failed: %v", deepAbs, r)
	}
	rec := svc.vm.byID[viewID]
	if rec == nil || rec.Dir == nil || rec.Dir.Path != deepAbs || rec.Title != "Dir "+deepAbs {
		t.Fatalf("navigate state mismatch: %+v", rec)
	}
	if rec.Dir.Cursor != 0 {
		t.Fatalf("navigate cursor = %d, want 0", rec.Dir.Cursor)
	}
	if len(rec.Dir.History) != 1 || rec.Dir.History[0] != "." {
		t.Fatalf("navigate history = %v, want [.]", rec.Dir.History)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Header == nil || listing.Header.Path != deepAbs ||
		fmt.Sprint(listing.Header.Segments) != fmt.Sprint(headerAbsSegments(deepAbs)) {
		t.Fatalf("deep header segments = %+v, want %+v", listing.Header, headerAbsSegments(deepAbs))
	}
	for _, row := range dirDisplayRows(rec.Dir) {
		if row.Kind == "parent" || row.ID == "dir:.." {
			t.Fatalf("navigated listing synthesized parent row: %+v", row)
		}
	}

	// Clicking the workspace base segment (full absolute work path) navigates
	// to that exact absolute directory, not back to the relative `.` path.
	baseSeg := listing.Header.Segments[len(listing.Header.Segments)-3]
	if baseSeg.Path != workAbs || baseSeg.Label != filepath.Base(workAbs) {
		t.Fatalf("workspace base header segment mismatch: %+v", baseSeg)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"nav-work","op":"dir","view":%q,"action":"navigate","path":%q}`, viewID, baseSeg.Path))
	if r["ok"] != true || r["path"] != workAbs {
		t.Fatalf("dir navigate workspace base %s failed: %v", workAbs, r)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Header == nil || listing.Header.Path != workAbs ||
		fmt.Sprint(listing.Header.Segments) != fmt.Sprint(headerAbsSegments(workAbs)) {
		t.Fatalf("workspace base header mismatch: %+v", listing.Header)
	}

	// Clicking the root "/" segment navigates to filesystem root "/".
	rootSeg := listing.Header.Segments[0]
	if rootSeg.Label != "/" || rootSeg.Path != "/" || rootSeg.Kind != "root" {
		t.Fatalf("root header segment mismatch: %+v", rootSeg)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"nav-root","op":"dir","view":%q,"action":"navigate","path":%q}`, viewID, rootSeg.Path))
	if r["ok"] != true || r["path"] != "/" {
		t.Fatalf("dir navigate root / failed: %v", r)
	}
	if rec.Dir.Path != "/" || rec.Title != "Dir /" {
		t.Fatalf("root navigate state mismatch: path=%q title=%q", rec.Dir.Path, rec.Title)
	}
	_, listing = buildDirSurface(rec.Dir)
	if listing.Header == nil || listing.Header.Path != "/" ||
		fmt.Sprint(listing.Header.Segments) != fmt.Sprint([]dirListingHeaderSegment{{Label: "/", Path: "/", Kind: "root"}}) {
		t.Fatalf("root listing header mismatch: %+v", listing.Header)
	}

	// Back and up still navigate as before, without any parent row.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"back","op":"dir","view":%q,"action":"back"}`, viewID))
	if r["ok"] != true || r["path"] != workAbs {
		t.Fatalf("back after root header navigate failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"back2","op":"dir","view":%q,"action":"back"}`, viewID))
	if r["ok"] != true || r["path"] != deepAbs {
		t.Fatalf("back to deep failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"nav-sub2","op":"dir","view":%q,"action":"navigate","path":%q}`, viewID, subAbs))
	if r["ok"] != true || r["path"] != subAbs {
		t.Fatalf("navigate sub abs failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"up","op":"dir","view":%q,"action":"up"}`, viewID))
	if r["ok"] != true || r["path"] != workAbs {
		t.Fatalf("up from abs sub failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"select","op":"dir","view":%q,"action":"select","index":0}`, viewID))
	if r["ok"] != true {
		t.Fatalf("select sub entry failed: %v", r)
	}
	// Navigate back into "sub" then "sub/deep" with normal enter semantics.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"nav-sub3","op":"dir","view":%q,"action":"navigate","path":%q}`, viewID, subAbs))
	if r["ok"] != true || r["path"] != subAbs {
		t.Fatalf("navigate sub abs again failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"enter","op":"dir","view":%q,"action":"select","index":0}`, viewID))
	if r["ok"] != true {
		t.Fatalf("select deep entry failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"enter2","op":"dir","view":%q,"action":"enter"}`, viewID))
	if r["ok"] != true || r["path"] != deepAbs {
		t.Fatalf("enter deep failed: %v path=%q", r, rec.Dir.Path)
	}
	// Invalid navigate path is a structured error with no mutation.
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"bad","op":"dir","view":%q,"action":"navigate","path":"\\u0000bad"}`, viewID))
	if r["ok"] != false || rec.Dir.Path != deepAbs {
		t.Fatalf("invalid navigate mismatch: %v path=%q", r, rec.Dir.Path)
	}
}

func TestDirHeaderAbsoluteAndAliasSegments(t *testing.T) {
	t.Parallel()
	workAbs := "/work/root"
	cases := []struct {
		path   string
		abs    string
		want   string
		wantSg []dirListingHeaderSegment
	}{
		{"/", "/", "/", []dirListingHeaderSegment{{Label: "/", Path: "/", Kind: "root"}}},
		{"/tmp/sub", "/tmp/sub", "/tmp/sub", []dirListingHeaderSegment{
			{Label: "/", Path: "/", Kind: "root"},
			{Label: "tmp", Path: "/tmp", Kind: "segment"},
			{Label: "sub", Path: "/tmp/sub", Kind: "segment"},
		}},
		{"sub/deep", workAbs + "/sub/deep", workAbs + "/sub/deep", headerAbsSegments(workAbs + "/sub/deep")},
		{"..", "/work", "/work", headerAbsSegments("/work")},
		{"@samples", "/ignored/host/samples", "@samples", []dirListingHeaderSegment{
			{Label: "@samples", Path: "@samples", Kind: "alias"},
		}},
		{"@home", "/ignored/host/home", "@home", []dirListingHeaderSegment{
			{Label: "@home", Path: "@home", Kind: "alias"},
		}},
		{"@home/sub", "/ignored/host/home", "@home/sub", []dirListingHeaderSegment{
			{Label: "@home", Path: "@home", Kind: "alias"},
			{Label: "sub", Path: "@home/sub", Kind: "segment"},
		}},
	}
	for _, tc := range cases {
		h := dirListingHeaderForPath(tc.path, tc.abs)
		if h.Icon != "dir" || h.Path != tc.want || fmt.Sprint(h.Segments) != fmt.Sprint(tc.wantSg) {
			t.Fatalf("header(%q,%q) = %+v, want path %q segments %+v", tc.path, tc.abs, h, tc.want, tc.wantSg)
		}
	}

	// Bounded long absolute paths: cap segment count while keeping root and the
	// deepest current directory target exact; bound oversized segment labels.
	longComps := make([]string, 0, 80)
	for i := 0; i < 80; i++ {
		longComps = append(longComps, fmt.Sprintf("d%02d", i))
	}
	longAbs := "/" + strings.Join(longComps, "/")
	lh := dirListingHeaderForPath(longAbs, longAbs)
	if lh.Path != longAbs {
		t.Fatalf("long header path = %q, want exact %q", lh.Path, longAbs)
	}
	if len(lh.Segments) != dirHeaderMaxSegments {
		t.Fatalf("long header segments = %d, want cap %d", len(lh.Segments), dirHeaderMaxSegments)
	}
	if lh.Segments[0].Path != "/" || lh.Segments[0].Kind != "root" {
		t.Fatalf("long header lost root segment: %+v", lh.Segments[0])
	}
	last := lh.Segments[len(lh.Segments)-1]
	if last.Path != longAbs || last.Label != "d79" {
		t.Fatalf("long header last segment = %+v, want exact deepest %s", last, longAbs)
	}
	hugeLabel := strings.Repeat("x", 300)
	hugeAbs := "/tmp/" + hugeLabel
	hh := dirListingHeaderForPath(hugeAbs, hugeAbs)
	if len(hh.Segments) != 3 || hh.Segments[2].Path != hugeAbs ||
		len(hh.Segments[2].Label) > dirHeaderMaxLabelBytes ||
		!strings.HasSuffix(hh.Segments[2].Label, "...") {
		t.Fatalf("huge label header not bounded/exact: %+v", hh.Segments)
	}

	// Samples alias header virtual path survives a same-path navigate (safe
	// refresh) while navigating away is rejected and read-only.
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
	if listing.Header == nil || listing.Header.Path != "@samples" || len(listing.Header.Segments) != 1 ||
		listing.Header.Segments[0].Path != "@samples" || listing.Header.Segments[0].Kind != "alias" {
		t.Fatalf("@samples header mismatch: %+v", listing.Header)
	}
	if strings.Contains(fmt.Sprintf("%+v", listing.Header), samples) {
		t.Fatalf("@samples header leaked absolute samples root: %+v", listing.Header)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"samples-same","op":"dir","view":%q,"action":"navigate","path":"@samples"}`, viewID))
	if r["ok"] != true || rec.Dir.Path != "@samples" {
		t.Fatalf("@samples same-path navigate failed: %v", r)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"samples-away","op":"dir","view":%q,"action":"navigate","path":"."}`, viewID))
	if r["ok"] != false || rec.Dir.Path != "@samples" {
		t.Fatalf("@samples navigate away mismatch: %v path=%q", r, rec.Dir.Path)
	}

	// @home alias header exposes bounded alias + segment targets and stays
	// confined without leaking the absolute HOME root into the header.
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
	if homeListing.Header == nil || homeListing.Header.Path != "@home/sub" || len(homeListing.Header.Segments) != 2 ||
		homeListing.Header.Segments[0].Path != "@home" ||
		homeListing.Header.Segments[1].Path != "@home/sub" {
		t.Fatalf("@home/sub header mismatch: %+v", homeListing.Header)
	}
	if strings.Contains(fmt.Sprintf("%+v", homeListing.Header), home) {
		t.Fatalf("@home header leaked absolute home root: %+v", homeListing.Header)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"home-root","op":"dir","view":%q,"action":"navigate","path":"@home"}`, homeViewID))
	if r["ok"] != true || homeRec.Dir.Path != "@home" {
		t.Fatalf("@home alias segment navigate failed: %v path=%q", r, homeRec.Dir.Path)
	}
	_, homeListing = buildDirSurface(homeRec.Dir)
	if homeListing.Header == nil || homeListing.Header.Path != "@home" || len(homeListing.Header.Segments) != 1 ||
		homeListing.Header.Segments[0].Path != "@home" {
		t.Fatalf("@home root header mismatch: %+v", homeListing.Header)
	}
	r = revealReq(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"home-away","op":"dir","view":%q,"action":"navigate","path":"."}`, homeViewID))
	if r["ok"] != false || homeRec.Dir.Path != "@home" {
		t.Fatalf("@home navigate away mismatch: %v path=%q", r, homeRec.Dir.Path)
	}
}
