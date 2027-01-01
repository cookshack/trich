package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func copySymbolFixture(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, 0644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func symbolTestService(t *testing.T, work, role string, roots []string, ioc *revealCaptureIO) (*contextService, *revealCaptureIO) {
	t.Helper()
	if ioc == nil {
		ioc = &revealCaptureIO{}
	}
	svc := newContextService(sliceNew(work), ioc, "ctx-symbols", role, 8)
	svc.dirWatchIntervalMs = 0
	if len(roots) > 0 {
		svc.profileConfig = &ProfileConfig{Roots: roots}
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"` + role + `"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func symbolSendRaw(t *testing.T, svc *contextService, req map[string]any) {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(body))
}

func symbolTestOpen(t *testing.T, svc *contextService, ioc *revealCaptureIO, path string, line, col int) {
	t.Helper()
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "open-" + path, "op": "open-file", "path": path, "line": line, "col": col,
		"base": "workspace",
	})
	if r["ok"] != true {
		t.Fatalf("open-file %s failed: %v", path, r)
	}
}

func candidateList(t *testing.T, r map[string]any) []map[string]any {
	t.Helper()
	raw, ok := r["candidates"].([]any)
	if !ok {
		t.Fatalf("response missing candidates array: %v", r)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		m, ok := it.(map[string]any)
		if !ok {
			t.Fatalf("candidate not object: %v", it)
		}
		out = append(out, m)
	}
	return out
}

func findCandidate(cands []map[string]any, pathSub string, role string) map[string]any {
	for _, c := range cands {
		p, _ := c["path"].(string)
		rl, _ := c["role"].(string)
		if strings.Contains(p, pathSub) && (role == "" || rl == role) {
			return c
		}
	}
	return nil
}

func TestSymbolsTagsFieldsScopeColumnsAndClassic(t *testing.T) {
	t.Parallel()
	fixture := filepath.Join("fixtures", "symbols", "gvmd-gvm-libs")
	root := t.TempDir()
	work := filepath.Join(root, "gvmd")
	gvmLibs := filepath.Join(root, "gvm-libs")
	// Copy each fixture root to sibling temp dirs with gvm-libs configured.
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	copySymbolFixture(t, filepath.Join(fixture, "gvmd"), work)
	copySymbolFixture(t, filepath.Join(fixture, "gvm-libs"), gvmLibs)
	svc, ioc := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)

	// Scope-aware column resolution for duplicate same-line occurrences.
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "flux", "op": "definition", "symbol": "flux", "path": "src/main.c",
	})
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("flux definition = %v", r)
	}
	cands := candidateList(t, r)
	byScope := map[string]map[string]any{}
	for _, c := range cands {
		if s, _ := c["scope"].(string); s != "" {
			byScope[s] = c
		}
	}
	if byScope["alpha"] == nil || byScope["beta"] == nil {
		t.Fatalf("scope candidates missing: %v", cands)
	}
	if byScope["alpha"]["col"].(float64) != 20 || byScope["beta"]["col"].(float64) != 7 {
		t.Fatalf("scope-aware columns alpha/beta = %v / %v", byScope["alpha"]["col"], byScope["beta"]["col"])
	}
	if byScope["alpha"]["scope_kind"] != "namespace" || byScope["alpha"]["kind"] != "function" {
		t.Fatalf("scope/kind fields not parsed: %v", byScope["alpha"])
	}

	// Comment masking: prefer declaration occurrence outside /* ... */.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "trap", "op": "definition", "symbol": "comment_trap", "path": "src/main.c",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["col"].(float64) != 24 || cands[0]["line"].(float64) != 3 {
		t.Fatalf("comment_trap candidate = %v", cands)
	}
	if cands[0]["kind"] != "variable" || cands[0]["role"] != "definition" {
		t.Fatalf("comment_trap fields = %v", cands[0])
	}

	// Pattern-only line resolution + kind/scope metadata.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "pat", "op": "definition", "symbol": "pattern_only", "path": "src/main.c",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["line"].(float64) != 1 || cands[0]["col"].(float64) != 6 ||
		cands[0]["scope"] != "" || cands[0]["kind"] != "function" {
		t.Fatalf("pattern_only candidate = %v", cands)
	}
	if cands[0]["provider"] != "index" || cands[0]["provider_detail"] != "index:c" {
		t.Fatalf("provider metadata = %v", cands[0])
	}

	// Explicit col field takes precedence over pattern/column heuristics.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "col", "op": "definition", "symbol": "explicit_col", "path": "src/main.c",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["col"].(float64) != 2 {
		t.Fatalf("explicit col candidate = %v", cands)
	}

	// Classic tags: pattern form + line-number form + extension scope/kind/col.
	classicRoot := t.TempDir()
	copySymbolFixture(t, filepath.Join("fixtures", "symbols", "classic-tags"), classicRoot)
	gotoWriteFile(t, filepath.Join(classicRoot, "use.rs"), "beta\ngamma\n")
	svc2, ioc2 := symbolTestService(t, classicRoot, "edit", nil, nil)
	r = gotoSend(t, svc2, ioc2, map[string]any{
		"id": "beta", "op": "definition", "symbol": "beta", "path": "use.rs",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["line"].(float64) != 2 || cands[0]["col"].(float64) != 5 ||
		cands[0]["kind"] != "function" || cands[0]["scope"] != "gvm" ||
		cands[0]["scope_kind"] != "namespace" {
		t.Fatalf("classic beta candidate = %v", cands)
	}
	r = gotoSend(t, svc2, ioc2, map[string]any{
		"id": "gamma", "op": "definition", "symbol": "gamma", "path": "use.rs",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["line"].(float64) != 3 || cands[0]["col"].(float64) != 5 {
		t.Fatalf("classic gamma candidate = %v", cands)
	}
}

func TestSymbolsMultiRootGvmdGvmLibsAndAmbiguity(t *testing.T) {
	t.Parallel()
	fixture := filepath.Join("fixtures", "symbols", "gvmd-gvm-libs")
	root := t.TempDir()
	work := filepath.Join(root, "gvmd")
	gvmLibs := filepath.Join(root, "gvm-libs")
	os.MkdirAll(work, 0755)
	copySymbolFixture(t, filepath.Join(fixture, "gvmd"), work)
	copySymbolFixture(t, filepath.Join(fixture, "gvm-libs"), gvmLibs)

	svc, ioc := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "foo", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["ok"] != true || r["status"] != "ok" || r["revision"] != nil {
		t.Fatalf("foo query = %v", r)
	}
	cands := candidateList(t, r)
	if len(cands) != 2 {
		t.Fatalf("foo candidates want 2, got %v", cands)
	}
	def := findCandidate(cands, "gvm-libs/src/foo.c", "definition")
	decl := findCandidate(cands, "gvm-libs/include/gvm/base/foo.h", "declaration")
	if def == nil || decl == nil {
		t.Fatalf("foo candidates missing definition/declaration: %v", cands)
	}
	if def["root_id"] != "root-1" || def["root_path"] != "../gvm-libs" ||
		def["path"] != "../gvm-libs/src/foo.c" || def["root_rel_path"] != "src/foo.c" {
		t.Fatalf("foo definition metadata = %v", def)
	}
	if decl["root_id"] != "root-1" || decl["path"] != "../gvm-libs/include/gvm/base/foo.h" {
		t.Fatalf("foo declaration metadata = %v", decl)
	}
	if cands[0]["rank"].(float64) != 1 || cands[0]["path"] != "../gvm-libs/src/foo.c" {
		t.Fatalf("definition must rank before declaration: %v", cands)
	}
	if def["confidence"].(float64) <= decl["confidence"].(float64) {
		t.Fatalf("definition confidence %v not > declaration %v", def["confidence"], decl["confidence"])
	}
	if id, _ := def["id"].(string); !strings.HasPrefix(id, "cand-") || len(id) != 21 {
		t.Fatalf("candidate id malformed: %q", id)
	}

	// Open-aware definition opens unique top-ranked definition and bumps seq once.
	seq := svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "foo-open", "op": "definition", "symbol": "foo", "path": "src/main.c",
		"open": true, "open_in": "current",
	})
	if r["ok"] != true || r["status"] != "ok" || r["opened"] != true {
		t.Fatalf("foo open = %v", r)
	}
	if r["status"] == "ambiguous" {
		t.Fatalf("foo open must be unique definition: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("definition open seq want %d, got %d", seq+1, svc.seq)
	}
	sel, _ := r["selected"].(map[string]any)
	if sel == nil || sel["path"] != "../gvm-libs/src/foo.c" {
		t.Fatalf("selected candidate = %v", r["selected"])
	}
	if b := curBuf(svc.core); b == nil || b.Name != "../gvm-libs/src/foo.c" {
		t.Fatalf("opened buffer = %+v", b)
	}
	if strings.Contains(ioc.allText(), root) {
		t.Fatalf("symbol response leaked absolute fixture path: %s", ioc.allText())
	}

	// Custom candidate_id selection across roots opens the dependency dup_fn.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "dup-list", "op": "definition", "symbol": "dup_fn", "path": "src/main.c",
	})
	cands = candidateList(t, r)
	local := findCandidate(cands, "gvmd/src/local.c", "definition")
	dep := findCandidate(cands, "gvmd/src/dup.c", "definition")
	if local == nil || dep == nil {
		// Resolve via basename coverage as well.
		for _, c := range cands {
			p := c["path"].(string)
			if strings.HasSuffix(p, "src/local.c") {
				local = c
			}
			if strings.HasSuffix(p, "src/dup.c") {
				dep = c
			}
		}
	}
	if local == nil || dep == nil {
		t.Fatalf("dup_fn cross-root candidates missing: %v", cands)
	}
	if cands[0]["path"] != "src/local.c" {
		t.Fatalf("local dup_fn should rank first: %v", cands)
	}
	if local["root_id"] != "root-0" || local["root_path"] != "." ||
		dep["root_id"] != "root-1" || dep["root_path"] != "../gvm-libs" ||
		dep["path"] != "../gvm-libs/src/dup.c" {
		t.Fatalf("dup_fn root metadata local=%v dep=%v", local, dep)
	}

	// get of new op returns ambiguous without open/seq.
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "dup-open", "op": "definition", "symbol": "dup_fn", "path": "src/main.c",
		"open": true,
	})
	if r["ok"] != true || r["status"] != "ambiguous" || r["ambiguous"] != true ||
		r["opened"] != false || r["selected"] != nil {
		t.Fatalf("dup_fn open-aware ambiguous = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("ambiguous query bumped seq %d -> %d", seq, svc.seq)
	}
	// legacy goto-definition from buffer returns ambiguous and no open.
	symbolTestOpen(t, svc, ioc, "src/main.c", 5, 3)
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "legacy-dup", "op": "goto-definition"})
	if r["ok"] != true || r["status"] != "ambiguous" || r["opened"] != false ||
		r["word"] != "dup_fn" || r["view"] != nil || r["path"] != nil {
		t.Fatalf("legacy ambiguous = %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("legacy ambiguous bumped seq")
	}
	if qid, _ := r["query_id"].(string); !strings.HasPrefix(qid, "symbol-") {
		t.Fatalf("legacy ambiguous missing query_id: %v", r)
	}

	// candidate_id opens selected dependency candidate.
	depID, _ := dep["id"].(string)
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "dup-open-id", "op": "definition", "symbol": "dup_fn", "path": "src/main.c",
		"open": true, "candidate_id": depID,
	})
	if r["ok"] != true || r["opened"] != true || svc.seq != seq+1 {
		t.Fatalf("candidate_id open = %v seq=%d", r, svc.seq)
	}
	if b := curBuf(svc.core); b == nil || b.Name != "../gvm-libs/src/dup.c" {
		t.Fatalf("candidate_id opened buffer = %+v", b)
	}

	// Cross-root include resolution: gvm-libs buffer includes gvmd header.
	svc3, ioc3 := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	r = gotoSend(t, svc3, ioc3, map[string]any{
		"id": "cb", "op": "definition", "symbol": "gvmd_callback",
		"path": "../gvm-libs/src/callback.c",
	})
	cands = candidateList(t, r)
	cbDef := findCandidate(cands, "src/callback.c", "definition")
	if cbDef == nil || cbDef["root_id"] != "root-0" || cbDef["path"] != "src/callback.c" {
		t.Fatalf("gvmd_callback cross-root definition = %v", cands)
	}
	if len(cands) < 2 || cands[0]["path"] != "src/callback.c" {
		t.Fatalf("gvmd_callback definition should rank first: %v", cands)
	}
}

func TestSymbolsCacheInvalidationAndLargePerf(t *testing.T) {
	work := t.TempDir()
	var b strings.Builder
	b.WriteString("export let tags = [\n")
	for i := 0; i < 55000; i++ {
		fmt.Fprintf(&b, "{\"_type\": \"tag\", \"name\": \"sym_%d\", \"path\": \"src/big.c\", \"pattern\": \"/^int sym_%d(void) {$/\", \"kind\": \"function\", \"line\": 1, \"col\": %d},\n", i, i, 5)
	}
	b.WriteString("{\"_type\": \"tag\", \"name\": \"alpha\", \"path\": \"src/a.c\", \"pattern\": \"/^func alpha() {$/\", \"kind\": \"function\", \"line\": 3},\n")
	b.WriteString("]\n")
	tagsPath := filepath.Join(work, "TAGS.mjs")
	gotoWriteFile(t, tagsPath, b.String())
	gotoWriteFile(t, filepath.Join(work, "src", "a.c"), "package main\n\nfunc alpha() {\n}\n")
	gotoWriteFile(t, filepath.Join(work, "src", "big.c"), "int sym_0(void) {\n}\n")
	gotoWriteFile(t, filepath.Join(work, "use.txt"), "alpha\n")

	svc, ioc := symbolTestService(t, work, "edit", nil, nil)
	symbolTestOpen(t, svc, ioc, "use.txt", 1, 1)
	seq := svc.seq

	coldStart := time.Now()
	r := gotoSend(t, svc, ioc, map[string]any{"id": "cold", "op": "goto-definition"})
	coldMs := time.Since(coldStart).Milliseconds()
	if r["ok"] != true || r["word"] != "alpha" || r["path"] != "src/a.c" || r["line"].(float64) != 3 {
		t.Fatalf("cold goto = %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("legacy success seq bump missing")
	}
	st := svc.tagCache.statsSnapshot()
	if st.ColdParses != 1 {
		t.Fatalf("cold parse count want 1 got %d", st.ColdParses)
	}

	// Warm queries: each definition query uses cached parsed index (no re-read).
	// Reopen use.txt each time because goto opens alpha.
	var totalWarm time.Duration
	for i := 0; i < 20; i++ {
		symbolTestOpen(t, svc, ioc, "use.txt", 1, 1)
		start := time.Now()
		r = gotoSend(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("warm-%d", i), "op": "definition", "symbol": "alpha", "path": "use.txt",
		})
		totalWarm += time.Since(start)
		if r["ok"] != true || r["status"] != "ok" {
			t.Fatalf("warm query %d = %v", i, r)
		}
		candidateList(t, r)
	}
	warmAvg := totalWarm / 20
	st2 := svc.tagCache.statsSnapshot()
	if st2.ColdParses != 1 {
		t.Fatalf("warm queries reparsed tags: cold=%d warmHits=%d", st2.ColdParses, st2.WarmHits)
	}
	if st2.WarmHits < 20 {
		t.Fatalf("warm cache hits too low: %d", st2.WarmHits)
	}

	// Invalidation after rewrite (size/content changes, mtime updates).
	gotoWriteFile(t, filepath.Join(work, "src", "a.c"), "package main\n\n// moved\nfunc alpha() {\n}\n")
	gotoWriteFile(t, tagsPath, strings.Replace(b.String(),
		`{"_type": "tag", "name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 3},`,
		`{"_type": "tag", "name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 4},`, 1)+"// rewrite\n")
	invStart := time.Now()
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "invalidate", "op": "definition", "symbol": "alpha", "path": "use.txt",
	})
	invMs := time.Since(invStart).Milliseconds()
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("post-rewrite query = %v", r)
	}
	cands := candidateList(t, r)
	if len(cands) != 1 || cands[0]["line"].(float64) != 4 {
		t.Fatalf("post-rewrite candidate stale: %v", cands)
	}
	st3 := svc.tagCache.statsSnapshot()
	if st3.ColdParses != 2 {
		t.Fatalf("rewrite did not reparse tags: cold=%d", st3.ColdParses)
	}

	// Baseline comparison: current legacy-style per-query parse for 5 queries.
	data, err := os.ReadFile(tagsPath)
	if err != nil {
		t.Fatal(err)
	}
	baseStart := time.Now()
	var n int
	for i := 0; i < 5; i++ {
		n += len(parseTagsMjs(data))
	}
	basePerQuery := time.Since(baseStart) / 5
	if n == 0 {
		t.Fatal("baseline parse yielded no entries")
	}
	if warmAvg >= basePerQuery {
		t.Fatalf("cached warm query %v not faster than per-query parse %v", warmAvg, basePerQuery)
	}
	t.Logf("perf: tag_bytes=%d cold_load_ms=%d cache_cold_parse_ms=%.2f warm_avg_ms=%.3f invalidation_reparse_ms=%d baseline_parse_per_query_ms=%d",
		len(b.String()), coldMs, st3.LastLoadMs, float64(warmAvg.Microseconds())/1000.0,
		invMs, basePerQuery.Milliseconds())
	if coldMs > 2000 {
		t.Fatalf("cold tag load too slow: %dms", coldMs)
	}
}

func TestSymbolsOutsidePathPolicyAndErrors(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	os.MkdirAll(filepath.Join(work, "sub"), 0755)
	os.MkdirAll(outside, 0755)
	const secret = "OUTSIDE_SECRET_TOKEN_066"
	gotoWriteFile(t, filepath.Join(outside, "abs.c"), "int abs_fn(void) { return 0; } // "+secret+"\n")
	gotoWriteFile(t, filepath.Join(outside, "rel.c"), "int rel_fn(void) { return 0; } // "+secret+"\n")
	gotoWriteFile(t, filepath.Join(outside, "link.c"), "int link_fn(void) { return 0; } // "+secret+"\n")
	gotoWriteFile(t, filepath.Join(outside, "secret.txt"), "int secret_fn(void) { return 0; } // "+secret+"\n")
	if err := os.Symlink(outside, filepath.Join(work, "linkout")); err != nil {
		t.Fatal(err)
	}
	gotoWriteFile(t, filepath.Join(work, "big.txt"), strings.Repeat("big ", 1100000)) // >4 MiB
	tags := "export let tags = [\n" +
		fmt.Sprintf("{\"name\":\"abs_fn\",\"path\":%q,\"pattern\":\"/abs_fn/\",\"kind\":\"function\",\"line\":1},\n", filepath.Join(outside, "abs.c")) +
		"{\"name\":\"rel_fn\",\"path\":\"../outside/rel.c\",\"pattern\":\"/rel_fn/\",\"kind\":\"function\",\"line\":1},\n" +
		"{\"name\":\"link_fn\",\"path\":\"linkout/link.c\",\"pattern\":\"/link_fn/\",\"kind\":\"function\",\"line\":1},\n" +
		"{\"name\":\"secret_fn\",\"path\":\"../outside/secret.txt\",\"pattern\":\"/secret_fn/\",\"kind\":\"function\",\"line\":1},\n" +
		"{\"name\":\"missing_fn\",\"path\":\"nope.c\",\"pattern\":\"/missing_fn/\",\"kind\":\"function\",\"line\":1},\n" +
		"{\"name\":\"dir_fn\",\"path\":\"sub\",\"pattern\":\"/dir_fn/\",\"kind\":\"function\",\"line\":1},\n" +
		"{\"name\":\"big_fn\",\"path\":\"big.txt\",\"pattern\":\"/big_fn/\",\"kind\":\"function\",\"line\":1},\n" +
		"{\"name\":\"bad_drive\",\"path\":\"C:evil.c\",\"pattern\":\"/bad_drive/\",\"kind\":\"function\",\"line\":1}\n" +
		"]\n"
	gotoWriteFile(t, filepath.Join(work, "TAGS.mjs"), tags)
	gotoWriteFile(t, filepath.Join(work, "use.txt"), "abs_fn\nrel_fn\nlink_fn\nsecret_fn\nmissing_fn\ndir_fn\nbig_fn\nbad_drive\n")

	svc, ioc := symbolTestService(t, work, "edit", nil, nil)
	var r map[string]any
	// Successful outside-root attempts: absolute, .., and symlink.
	for i, tc := range []struct {
		word string
		path string
	}{
		{"abs_fn", filepath.Join(outside, "abs.c")},
		{"rel_fn", "../outside/rel.c"},
		{"link_fn", "linkout/link.c"},
	} {
		symbolTestOpen(t, svc, ioc, "use.txt", i+1, 1)
		r := gotoSend(t, svc, ioc, map[string]any{"id": "goto-" + tc.word, "op": "goto-definition"})
		if r["ok"] != true || r["word"] != tc.word || r["path"] != tc.path {
			t.Fatalf("outside attempt %s = %v", tc.word, r)
		}
		if b := curBuf(svc.core); b == nil || b.Name != tc.path {
			t.Fatalf("outside attempt %s opened %+v", tc.word, b)
		}
	}
	// Outside secret target succeeds via path attempt; a missing-pattern target
	// pointing at the same secret file returns a structured error that never
	// leaks content/secrets or echoes the rejected value.
	gotoWriteFile(t, filepath.Join(outside, "secret_missing.txt"), "SECRET_NO_MATCH "+secret+"\n")
	gotoWriteFile(t, filepath.Join(work, "TAGS.mjs"), tags+
		"export let tags2 = [\n{\"name\":\"secret_missing\",\"path\":\"../outside/secret_missing.txt\",\"pattern\":\"/^NEVER_MATCHES$/\",\"kind\":\"function\",\"line\":0}\n]\n")
	// Use a dedicated service so tag-source replacement is read fresh.
	gotoWriteFile(t, filepath.Join(work, "use_secret.txt"), "secret_missing\n")
	svcS, iocS := symbolTestService(t, work, "edit", nil, nil)
	symbolTestOpen(t, svcS, iocS, "use_secret.txt", 1, 1)
	r = gotoSend(t, svcS, iocS, map[string]any{"id": "goto-secret-missing", "op": "goto-definition"})
	if r["ok"] != false || r["code"] != "tag_not_found" {
		t.Fatalf("secret missing-pattern target = %v", r)
	}
	if strings.Contains(fmt.Sprint(r), secret) || strings.Contains(fmt.Sprint(r), "SECRET_NO_MATCH") {
		t.Fatalf("error response leaked secret content: %v", r)
	}

	// Structured target errors (missing/unreadable/invalid syntax), no seq bump.
	cases := []struct {
		line int
		word string
		code string
	}{
		{5, "missing_fn", "tag_unreadable"},
		{6, "dir_fn", "tag_unreadable"},
		{7, "big_fn", "tag_unreadable"},
		{8, "bad_drive", "tag_path_escapes"},
	}
	for _, tc := range cases {
		symbolTestOpen(t, svc, ioc, "use.txt", tc.line, 1)
		seq := svc.seq
		r = gotoSend(t, svc, ioc, map[string]any{"id": "err-" + tc.word, "op": "goto-definition"})
		if r["ok"] != false || r["code"] != tc.code {
			t.Fatalf("%s error want %s got %v", tc.word, tc.code, r)
		}
		if svc.seq != seq {
			t.Fatalf("%s error bumped seq", tc.word)
		}
		if qid, _ := r["query_id"].(string); !strings.HasPrefix(qid, "symbol-") {
			t.Fatalf("%s legacy error missing query_id: %v", tc.word, r)
		}
		if strings.Contains(fmt.Sprint(r), secret) {
			t.Fatalf("%s error leaked secret", tc.word)
		}
	}
	// OS permission denial where non-root.
	if os.Geteuid() != 0 {
		denied := filepath.Join(outside, "denied.c")
		gotoWriteFile(t, denied, "int denied_fn(void) { return 0; }\n")
		os.Chmod(denied, 0000)
		defer os.Chmod(denied, 0600)
		gotoWriteFile(t, filepath.Join(work, "TAGS.mjs"), "export let tags = [\n"+
			"{\"name\":\"denied_fn\",\"path\":\"../outside/denied.c\",\"pattern\":\"/denied_fn/\",\"kind\":\"function\",\"line\":1}\n]\n")
		gotoWriteFile(t, filepath.Join(work, "denied_use.txt"), "denied_fn\n")
		symbolTestOpen(t, svc, ioc, "denied_use.txt", 1, 1)
		r = gotoSend(t, svc, ioc, map[string]any{"id": "denied", "op": "goto-definition"})
		if r["ok"] != false || r["code"] != "tag_unreadable" {
			t.Fatalf("OS-denied target = %v", r)
		}
	}
	// Secret/token non-leak in error messages for invalid symbol/path queries.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "bad-sym", "op": "definition", "symbol": "SECRET_SYMBOL_066!"})
	if r["ok"] != false || r["code"] != "invalid_request" || strings.Contains(fmt.Sprint(r), "SECRET_SYMBOL") {
		t.Fatalf("invalid symbol error echoed input: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "bad-path", "op": "definition", "symbol": "alpha", "path": "bad\x00SECRET_PATH"})
	if r["ok"] != false || r["code"] != "invalid_path" || strings.Contains(fmt.Sprint(r), "SECRET_PATH") {
		t.Fatalf("invalid path error echoed input: %v", r)
	}
}

func TestSymbolsRoleDenialAndLegacyParity(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	gotoWriteFile(t, filepath.Join(work, "TAGS.mjs"), `export let tags = [
{"name":"alpha","path":"src/a.go","pattern":"/^func alpha() {$/","kind":"function"},
{"name":"dup","path":"src/a.go","line":3,"pattern":"/^func dup/","kind":"function"},
{"name":"dup","path":"src/b.go","line":1,"pattern":"/^func dup/","kind":"function"}
]
`)
	gotoWriteFile(t, filepath.Join(work, "src", "a.go"), "package main\n\nfunc alpha() {\n}\nfunc dup() {\n}\n")
	gotoWriteFile(t, filepath.Join(work, "src", "b.go"), "package other\nfunc dup() {\n}\n")
	gotoWriteFile(t, filepath.Join(work, "use.txt"), "alpha\ndup\n")
	gotoWriteFile(t, filepath.Join(work, "empty.txt"), "nothere\n")

	// Read-only denies all symbol ops without query_id or seq mutation.
	ro, roioc := symbolTestService(t, work, "read-only", nil, nil)
	seq := ro.seq
	for _, op := range []string{"definition", "references", "workspace-symbol", "symbol-at-point", "symbol-cancel", "goto-definition"} {
		req := map[string]any{"id": "ro-" + op, "op": op}
		if op == "definition" || op == "references" {
			req["symbol"] = "alpha"
		}
		if op == "workspace-symbol" {
			req["query"] = "alpha"
		}
		r := gotoSend(t, ro, roioc, req)
		if r["ok"] != false || r["code"] != "capability_denied" ||
			r["role"] != "read-only" || r["op"] != op {
			t.Fatalf("read-only %s = %v", op, r)
		}
		if _, has := r["query_id"]; has {
			t.Fatalf("read-only %s allocated query_id: %v", op, r)
		}
	}
	if ro.seq != seq {
		t.Fatalf("read-only symbol ops mutated seq")
	}

	// Edit role legacy parity: exact legacy fields + additive candidates.
	svc, ioc := symbolTestService(t, work, "edit", nil, nil)
	symbolTestOpen(t, svc, ioc, "use.txt", 1, 1)
	seq = svc.seq
	r := gotoSend(t, svc, ioc, map[string]any{"id": "legacy-ok", "op": "goto-definition"})
	if r["ok"] != true || r["word"] != "alpha" || r["path"] != "src/a.go" ||
		r["line"].(float64) != 3 || r["col"].(float64) != 6 {
		t.Fatalf("legacy success = %v", r)
	}
	tag, _ := r["tag"].(map[string]any)
	if tag == nil || tag["name"] != "alpha" || tag["path"] != "src/a.go" ||
		tag["line"].(float64) != 3 || tag["col"].(float64) != 6 {
		t.Fatalf("legacy tag field = %v", r["tag"])
	}
	if r["view"] == nil || r["view_id"] == nil || r["point"] == nil ||
		r["provider"] != "tags" || r["root_id"] != "root-0" || r["opened"] != true {
		t.Fatalf("legacy additive fields = %v", r)
	}
	if r["status"] != "ok" || r["provider_detail"] != "tags:TAGS.mjs" {
		t.Fatalf("legacy status/provider detail = %v", r)
	}
	if _, ok := r["confidence"].(float64); !ok {
		t.Fatalf("legacy confidence missing: %v", r)
	}
	if qid, _ := r["query_id"].(string); !strings.HasPrefix(qid, "symbol-") {
		t.Fatalf("legacy query_id missing: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("legacy success did not bump seq once")
	}
	// Missing tag legacy error keeps fields and no seq bump.
	symbolTestOpen(t, svc, ioc, "empty.txt", 1, 1)
	seq = svc.seq
	r = gotoSend(t, svc, ioc, map[string]any{"id": "legacy-miss", "op": "goto-definition"})
	if r["ok"] != false || r["code"] != "missing_tag" || r["error"] != "Missing: nothere" || r["word"] != "nothere" {
		t.Fatalf("legacy missing = %v", r)
	}
	if _, has := r["candidates"]; has {
		t.Fatalf("legacy error should keep legacy fields only + query_id: %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("legacy missing bumped seq")
	}

	// Provider status contract on success/ok and no tags.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def-alpha", "op": "definition", "symbol": "alpha"})
	provs, _ := r["providers"].([]any)
	if len(provs) != 4 {
		t.Fatalf("providers want 4 got %v", r["providers"])
	}
	byID := map[string]map[string]any{}
	for _, raw := range provs {
		m := raw.(map[string]any)
		byID[m["id"].(string)] = m
	}
	if byID["lsp"]["state"] != "unavailable" || byID["index"]["state"] != "used" ||
		byID["tags"]["state"] != "skipped" || byID["tags"]["reason"] != "higher_tier" ||
		byID["fallback"]["state"] != "skipped" ||
		byID["fallback"]["reason"] != "higher_tier" {
		t.Fatalf("provider states = %v", byID)
	}
	limits, _ := r["limits"].(map[string]any)
	if limits["max_candidates"].(float64) != 50 || limits["max_concurrent"].(float64) != 4 ||
		limits["max_candidate_count"].(float64) != 200 || limits["max_timeout_ms"].(float64) != 30000 {
		t.Fatalf("limits = %v", limits)
	}

	workNoTags := t.TempDir()
	gotoWriteFile(t, filepath.Join(workNoTags, "use.txt"), "alpha\n")
	svc2, ioc2 := symbolTestService(t, workNoTags, "edit", nil, nil)
	// explicit-symbol definition needs no buffer.
	r = gotoSend(t, svc2, ioc2, map[string]any{"id": "def-notags", "op": "definition", "symbol": "alpha"})
	if r["ok"] != true || r["status"] != "no_result" || len(candidateList(t, r)) != 0 {
		t.Fatalf("definition no tags = %v", r)
	}
	provs = r["providers"].([]any)
	if provs[2].(map[string]any)["state"] != "unavailable" || provs[2].(map[string]any)["reason"] != "no_tags" {
		t.Fatalf("no-tags provider state = %v", provs)
	}
	// malformed tags -> failed/invalid_tags status.
	gotoWriteFile(t, filepath.Join(workNoTags, "TAGS.mjs"), "not json\n{broken\n")
	r = gotoSend(t, svc2, ioc2, map[string]any{"id": "def-invalid", "op": "definition", "symbol": "alpha"})
	provs = r["providers"].([]any)
	if r["status"] != "no_result" || provs[2].(map[string]any)["state"] != "failed" ||
		provs[2].(map[string]any)["reason"] != "invalid_tags" {
		t.Fatalf("malformed tags = %v", r)
	}
}

func drainSymbolEvent(t *testing.T, svc *contextService, timeout time.Duration) symbolEvent {
	t.Helper()
	select {
	case ev := <-svc.symbolEvents:
		return ev
	case <-time.After(timeout):
		t.Fatal("timed out waiting for symbol event")
	}
	return symbolEvent{}
}

func symbolSendAsync(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	symbolSendRaw(t, svc, req)
	ev := drainSymbolEvent(t, svc, 5*time.Second)
	svc.handleSymbolEvent(ev)
	return ioc.lastResponse(t)
}

func TestSymbolsAsyncCancelTimeoutConcurrencyAndStale(t *testing.T) {
	work := t.TempDir()
	var b strings.Builder
	b.WriteString("export let tags = [\n")
	for i := 0; i < 30000; i++ {
		fmt.Fprintf(&b, "{\"_type\":\"tag\",\"name\":\"sym_%d\",\"path\":\"src/big.c\",\"pattern\":\"/sym_%d/\",\"kind\":\"function\",\"line\":1},\n", i, i)
	}
	b.WriteString("{\"name\":\"alpha\",\"path\":\"src/a.go\",\"pattern\":\"/func alpha/\",\"kind\":\"function\",\"line\":2}\n]\n")
	gotoWriteFile(t, filepath.Join(work, "TAGS.mjs"), b.String())
	gotoWriteFile(t, filepath.Join(work, "src", "a.go"), "package main\n\nfunc alpha() {\n}\n")
	gotoWriteFile(t, filepath.Join(work, "src", "big.c"), "int sym_0(void) { return 0; }\n")
	gotoWriteFile(t, filepath.Join(work, "use.txt"), "alpha\n")

	svc, ioc := symbolTestService(t, work, "edit", nil, nil)
	svc.symbolLoop = true
	svc.tagCache = newTagIndexCache()
	symbolTestOpen(t, svc, ioc, "use.txt", 1, 1)
	seq := svc.seq

	// Async accepted query: handleLine returns before response; state request
	// remains immediately responsive while worker parses off-loop.
	symbolSendRaw(t, svc, map[string]any{"id": "q-cancel", "op": "definition", "symbol": "alpha", "path": "use.txt", "timeout_ms": 5000, "open": true})
	r := gotoSend(t, svc, ioc, map[string]any{"id": "state-during", "op": "state"})
	if r["ok"] != true || r["id"] != "state-during" {
		t.Fatalf("state during symbol query failed: %v", r)
	}
	// Cancel the running query; ack returned immediately, original response gets cancelled status.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "cancel-1", "op": "symbol-cancel", "request_id": "q-cancel"})
	if r["ok"] != true || r["cancelled"] != true || r["cancelled_count"].(float64) != 1 {
		t.Fatalf("symbol-cancel = %v", r)
	}
	if ids, _ := r["query_ids"].([]any); len(ids) != 1 {
		t.Fatalf("cancel query_ids = %v", r["query_ids"])
	}
	ev := drainSymbolEvent(t, svc, 5*time.Second)
	svc.handleSymbolEvent(ev)
	resp := ioc.lastResponse(t)
	if resp["id"] != "q-cancel" || resp["ok"] != true || resp["status"] != "cancelled" ||
		resp["cancelled"] != true || resp["opened"] != false || resp["selected"] != nil {
		t.Fatalf("cancelled original response = %v", resp)
	}
	if cands := candidateList(t, resp); len(cands) != 0 {
		t.Fatalf("cancelled response has candidates: %v", cands)
	}
	provs := resp["providers"].([]any)
	if provs[2].(map[string]any)["state"] != "cancelled" {
		t.Fatalf("cancelled provider state = %v", provs)
	}
	if svc.seq != seq {
		t.Fatalf("cancelled query mutated seq")
	}

	// Cancelled acknowledgement unknown target -> not_found.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "cancel-missing", "op": "symbol-cancel", "query_id": "symbol-999"})
	if r["ok"] != false || r["code"] != "not_found" {
		t.Fatalf("cancel unknown = %v", r)
	}

	// Timeout query on cold large tags (timeout_ms=1).
	svc2, ioc2 := symbolTestService(t, work, "edit", nil, nil)
	svc2.symbolLoop = true
	svc2.tagCache = newTagIndexCache()
	symbolSendRaw(t, svc2, map[string]any{"id": "q-timeout", "op": "definition", "symbol": "alpha", "path": "use.txt", "timeout_ms": 1, "open": true})
	ev2 := drainSymbolEvent(t, svc2, 5*time.Second)
	svc2.handleSymbolEvent(ev2)
	resp = ioc2.lastResponse(t)
	if resp["id"] != "q-timeout" || resp["ok"] != true || resp["status"] != "timed_out" ||
		resp["timed_out"] != true || resp["opened"] != false {
		t.Fatalf("timeout response = %v", resp)
	}
	if svc2.seq != 0 {
		t.Fatalf("timed_out query mutated seq")
	}

	// Stale content_revision check consumes query_id, no provider work.
	gotoWriteFile(t, filepath.Join(work, "src", "use2.txt"), "alpha\n")
	symbolTestOpen(t, svc, ioc, "src/use2.txt", 1, 1)
	// Capture current buffer revision via symbol-at-point response.
	r = symbolSendAsync(t, svc, ioc, map[string]any{"id": "sap", "op": "symbol-at-point"})
	if r["ok"] != true || r["word"] != "alpha" || r["status"] != "ok" {
		t.Fatalf("symbol-at-point = %v", r)
	}
	rev := r["revision"].(float64)
	seq = svc.seq
	symbolSendRaw(t, svc, map[string]any{"id": "stale", "op": "definition", "content_revision": int(rev) + 7})
	// Stale completes immediately synchronously; reading last response directly.
	resp = ioc.lastResponse(t)
	if resp["id"] != "stale" || resp["ok"] != true || resp["status"] != "stale" ||
		resp["stale"] != true || resp["candidates"] == nil || resp["elapsed_ms"].(float64) != 0 {
		t.Fatalf("stale response = %v", resp)
	}
	if _, has := resp["word"]; has {
		t.Fatalf("stale response must omit op-specific fields: %v", resp)
	}
	provs = resp["providers"].([]any)
	for _, p := range provs {
		pm := p.(map[string]any)
		if pm["state"] != "skipped" || pm["reason"] != "stale_revision" {
			t.Fatalf("stale provider entry = %v", pm)
		}
	}
	if svc.seq != seq {
		t.Fatalf("stale query mutated seq")
	}

	// Concurrency limit: 4 running jobs accepted; 5th synchronous event_failed no query_id.
	svc3, ioc3 := symbolTestService(t, work, "edit", nil, nil)
	svc3.symbolLoop = true
	svc3.tagCache = newTagIndexCache()
	for i := 0; i < 4; i++ {
		symbolSendRaw(t, svc3, map[string]any{
			"id": fmt.Sprintf("conc-%d", i), "op": "definition", "symbol": "alpha", "path": "use.txt", "timeout_ms": 5000,
		})
	}
	r = gotoSend(t, svc3, ioc3, map[string]any{"id": "conc-fifth", "op": "definition", "symbol": "alpha", "path": "use.txt"})
	if r["ok"] != false || r["code"] != "event_failed" || r["limit"] != "symbol_queries" ||
		r["max_concurrent"].(float64) != 4 {
		t.Fatalf("5th concurrent query = %v", r)
	}
	if _, has := r["query_id"]; has {
		t.Fatalf("concurrency rejection allocated query_id: %v", r)
	}
	// Drain all 4 accepted jobs (cancel them first to finish promptly).
	r = gotoSend(t, svc3, ioc3, map[string]any{"id": "cancel-all", "op": "symbol-cancel"})
	if r["ok"] != true || r["cancelled_count"].(float64) != 4 {
		t.Fatalf("cancel all = %v", r)
	}
	for i := 0; i < 4; i++ {
		ev3 := drainSymbolEvent(t, svc3, 5*time.Second)
		svc3.handleSymbolEvent(ev3)
	}
}
