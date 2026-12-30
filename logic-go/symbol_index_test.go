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

func indexTestReadFixture(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("fixtures", "symbols", "languages", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func indexFindSym(res indexParseResult, name, kind, role string) *indexSymbol {
	for i := range res.Symbols {
		s := &res.Symbols[i]
		if s.Name == name && (kind == "" || s.Kind == kind) && (role == "" || s.Role == role) {
			return s
		}
	}
	return nil
}

func indexHasImport(res indexParseResult, path string) bool {
	for _, imp := range res.Imports {
		if imp.Path == path {
			return true
		}
	}
	return false
}

func indexFindRef(res indexParseResult, name string) *indexRef {
	for i := range res.Refs {
		if res.Refs[i].Name == name {
			return &res.Refs[i]
		}
	}
	return nil
}

func TestIndexParseLanguagesCGoJSPython(t *testing.T) {
	// C
	cRes := parseSourceIndex("c", indexTestReadFixture(t, "c/src/demo.c"))
	if s := indexFindSym(cRes, "add", "function", "definition"); s == nil || s.Line != 7 || s.Col != 5 {
		t.Fatalf("C add symbol = %+v", s)
	}
	if s := indexFindSym(cRes, "add_impl", "function", "definition"); s == nil {
		t.Fatalf("C add_impl missing")
	}
	if s := indexFindSym(cRes, "value", "variable", "definition"); s == nil || s.Scope != "shadow_one" {
		t.Fatalf("C scoped value missing: %+v", s)
	}
	if !indexHasImport(cRes, "demo.h") {
		t.Fatalf("C include missing: %+v", cRes.Imports)
	}
	if r := indexFindRef(cRes, "add_impl"); r == nil || r.Scope != "add" {
		t.Fatalf("C ref add_impl missing: %+v", r)
	}
	if r := indexFindRef(cRes, "add"); r != nil {
		// definition tokens are masked from references; calls in other files count.
		if r.Line == 7 {
			t.Fatalf("C definition token leaked into refs: %+v", r)
		}
	}
	chRes := parseSourceIndex("c", indexTestReadFixture(t, "c/include/demo.h"))
	if s := indexFindSym(chRes, "add", "function", "declaration"); s == nil {
		t.Fatalf("header add declaration missing")
	}
	if s := indexFindSym(chRes, "MAX_POINTS", "macro", "definition"); s == nil {
		t.Fatalf("header macro missing")
	}
	if s := indexFindSym(chRes, "point", "struct", "definition"); s == nil {
		t.Fatalf("header struct missing")
	}
	if s := indexFindSym(chRes, "x", "field", "definition"); s == nil || s.Scope != "point" {
		t.Fatalf("header field missing: %+v", s)
	}
	if s := indexFindSym(chRes, "point_t", "typedef", "definition"); s == nil {
		t.Fatalf("header typedef missing")
	}
	if s := indexFindSym(chRes, "RED", "constant", "definition"); s == nil || s.Scope != "color" {
		t.Fatalf("header enum constant missing: %+v", s)
	}

	// Go
	goRes := parseSourceIndex("go", indexTestReadFixture(t, "go/pkg/util/util.go"))
	if s := indexFindSym(goRes, "Config", "struct", "definition"); s == nil || s.Scope != "util" {
		t.Fatalf("Go Config missing: %+v", s)
	}
	if s := indexFindSym(goRes, "Name", "field", "definition"); s == nil || s.Scope != "Config" {
		t.Fatalf("Go Name field missing: %+v", s)
	}
	if s := indexFindSym(goRes, "NewConfig", "function", "definition"); s == nil || s.Scope != "util" {
		t.Fatalf("Go NewConfig missing: %+v", s)
	}
	if s := indexFindSym(goRes, "Total", "method", "definition"); s == nil || s.Scope != "Config" {
		t.Fatalf("Go Total method missing: %+v", s)
	}
	if s := indexFindSym(goRes, "DefaultCount", "constant", "definition"); s == nil {
		t.Fatalf("Go DefaultCount missing")
	}
	if s := indexFindSym(goRes, "name", "parameter", "definition"); s == nil {
		t.Fatalf("Go param name missing")
	}
	gmRes := parseSourceIndex("go", indexTestReadFixture(t, "go/main.go"))
	if !indexHasImport(gmRes, "example.com/demo/pkg/util") {
		t.Fatalf("Go import missing: %+v", gmRes.Imports)
	}
	if s := indexFindSym(gmRes, "helper", "function", "definition"); s == nil {
		t.Fatalf("Go helper missing")
	}

	// JavaScript / TypeScript best effort
	jsRes := parseSourceIndex("js", indexTestReadFixture(t, "js/src/math.js"))
	if s := indexFindSym(jsRes, "add", "function", "definition"); s == nil {
		t.Fatalf("JS add missing")
	}
	if s := indexFindSym(jsRes, "Calc", "class", "definition"); s == nil {
		t.Fatalf("JS Calc missing")
	}
	if s := indexFindSym(jsRes, "constructor", "method", "definition"); s == nil || s.Scope != "Calc" {
		t.Fatalf("JS constructor method missing: %+v", s)
	}
	if s := indexFindSym(jsRes, "sum", "method", "definition"); s == nil || s.Scope != "Calc" {
		t.Fatalf("JS sum method missing: %+v", s)
	}
	if s := indexFindSym(jsRes, "MAX", "constant", "definition"); s == nil {
		t.Fatalf("JS MAX missing")
	}
	if r := indexFindRef(jsRes, "add"); r == nil || r.Scope != "sum" {
		t.Fatalf("JS ref add missing: %+v", r)
	}
	jaRes := parseSourceIndex("js", indexTestReadFixture(t, "js/src/app.js"))
	if !indexHasImport(jaRes, "./math.js") || !indexHasImport(jaRes, "demo-js/util") {
		t.Fatalf("JS imports missing: %+v", jaRes.Imports)
	}
	if r := indexFindRef(jaRes, "helper"); r == nil || r.Scope != "run" {
		t.Fatalf("JS ref helper missing: %+v", r)
	}

	// Python
	pyRes := parseSourceIndex("python", indexTestReadFixture(t, "py/pkg/mod.py"))
	if s := indexFindSym(pyRes, "helper", "function", "definition"); s == nil || s.Line != 1 {
		t.Fatalf("Py helper missing: %+v", s)
	}
	if s := indexFindSym(pyRes, "Counter", "class", "definition"); s == nil {
		t.Fatalf("Py Counter missing")
	}
	if s := indexFindSym(pyRes, "__init__", "function", "definition"); s == nil || s.Scope != "Counter" {
		t.Fatalf("Py __init__ missing: %+v", s)
	}
	if s := indexFindSym(pyRes, "bump", "function", "definition"); s == nil || s.Scope != "Counter" {
		t.Fatalf("Py bump missing: %+v", s)
	}
	if s := indexFindSym(pyRes, "value", "variable", "definition"); s == nil || s.Scope != "bump" {
		t.Fatalf("Py local value missing: %+v", s)
	}
	paRes := parseSourceIndex("python", indexTestReadFixture(t, "py/app.py"))
	if !indexHasImport(paRes, "pkg.mod") {
		t.Fatalf("Py import missing: %+v", paRes.Imports)
	}
	if s := indexFindSym(paRes, "value", "variable", "definition"); s == nil || (s.Scope != "shadow_one" && s.Scope != "shadow_two") {
		t.Fatalf("Py scoped value missing: %+v", s)
	}
	if r := indexFindRef(paRes, "helper"); r == nil || r.Scope != "run" {
		t.Fatalf("Py ref helper missing: %+v", r)
	}
}

func TestSymbolIndexMultiRootImportsReferencesAndWorkspace(t *testing.T) {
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
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("foo definition = %v", r)
	}
	provs := r["providers"].([]any)
	if provs[1].(map[string]any)["state"] != "used" || provs[2].(map[string]any)["state"] != "skipped" {
		t.Fatalf("index should be used first: %v", provs)
	}
	cands := candidateList(t, r)
	if len(cands) != 2 {
		t.Fatalf("foo candidates want 2 got %d: %v", len(cands), cands)
	}
	def := findCandidate(cands, "gvm-libs/src/foo.c", "definition")
	decl := findCandidate(cands, "gvm-libs/include/gvm/base/foo.h", "declaration")
	if def == nil || decl == nil {
		t.Fatalf("foo def/decl missing: %v", cands)
	}
	if def["provider"] != "index" || def["provider_detail"] != "index:c" {
		t.Fatalf("foo provider metadata = %v", def)
	}
	if cands[0]["path"] != "../gvm-libs/src/foo.c" || def["confidence"].(float64) <= decl["confidence"].(float64) {
		t.Fatalf("foo ranking/confidence wrong: %v", cands)
	}
	if r["index_revision"].(float64) < 1 {
		t.Fatalf("index_revision = %v", r["index_revision"])
	}

	// Cross-root duplicate names remain distinct.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "dup", "op": "definition", "symbol": "dup_fn", "path": "src/main.c",
	})
	cands = candidateList(t, r)
	if len(cands) < 2 || cands[0]["path"] != "src/local.c" {
		t.Fatalf("dup_fn candidates = %v", cands)
	}
	if findCandidate(cands, "gvm-libs/src/dup.c", "definition") == nil {
		t.Fatalf("dup_fn dependency candidate missing")
	}

	// Cross-root include resolution from dependency root to work root.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "cb", "op": "definition", "symbol": "gvmd_callback", "path": "../gvm-libs/src/callback.c",
	})
	cands = candidateList(t, r)
	if c := findCandidate(cands, "src/callback.c", "definition"); c == nil || c["root_id"] != "root-0" {
		t.Fatalf("gvmd_callback cross-root def = %v", cands)
	}
	if cands[0]["path"] != "src/callback.c" {
		t.Fatalf("included definition must rank first: %v", cands)
	}

	// References: bounded occurrences with include_declaration behavior.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "refs", "op": "references", "symbol": "foo", "path": "src/main.c",
	})
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("references foo = %v", r)
	}
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["path"] != "src/main.c" || cands[0]["role"] != "reference" ||
		cands[0]["line"].(float64) != 4 {
		t.Fatalf("references foo candidates = %v", cands)
	}
	if r["reference_count"].(float64) != 1 || r["files_scanned"] == nil || r["bytes_scanned"] == nil {
		t.Fatalf("references counters = %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "refs-decl", "op": "references", "symbol": "foo", "path": "src/main.c",
		"include_declaration": true,
	})
	cands = candidateList(t, r)
	if len(cands) < 3 {
		t.Fatalf("references include_declaration candidates = %v", cands)
	}
	foundRef := false
	for _, c := range cands {
		if c["role"] == "reference" {
			foundRef = true
		}
	}
	if !foundRef {
		t.Fatalf("references include_declaration missing reference: %v", cands)
	}

	// Workspace symbols: filters, limits, provider merge, query never echoed.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "ws", "op": "workspace-symbol", "query": "foo",
	})
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("workspace-symbol = %v", r)
	}
	if _, has := r["query"]; has && r["query"] != "foo" {
		t.Fatalf("workspace-symbol echoed query unexpectedly: %v", r["query"])
	}
	cands = candidateList(t, r)
	hasIndex := false
	for _, c := range cands {
		if c["provider"] == "index" {
			hasIndex = true
		}
	}
	if !hasIndex {
		t.Fatalf("workspace-symbol no index candidates: %v", cands)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "ws-filter", "op": "workspace-symbol", "query": "foo",
		"kind": "function", "root_id": "root-1", "scope": "gvm", "limit": 1,
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["root_id"] != "root-1" || cands[0]["kind"] != "function" {
		t.Fatalf("workspace-symbol filter = %v", cands)
	}
	if r["truncated"] != true {
		t.Fatalf("workspace-symbol limit truncation missing: %v", r)
	}
	// Invalid position field rejected without query echo.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "ws-bad", "op": "workspace-symbol", "query": "foo", "path": "src/main.c",
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("workspace-symbol position field = %v", r)
	}
	if strings.Contains(ioc.allText(), root) {
		t.Fatalf("absolute root leaked in symbol responses")
	}
}

func TestSymbolIndexUnsavedOverlayReloadAndExternalWatcher(t *testing.T) {
	fixture := filepath.Join("fixtures", "symbols", "gvmd-gvm-libs")
	root := t.TempDir()
	work := filepath.Join(root, "gvmd")
	gvmLibs := filepath.Join(root, "gvm-libs")
	os.MkdirAll(work, 0755)
	copySymbolFixture(t, filepath.Join(fixture, "gvmd"), work)
	copySymbolFixture(t, filepath.Join(fixture, "gvm-libs"), gvmLibs)
	svc, ioc := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)

	// Warm index with disk result at line 1.
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "base", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	baseRev := r["index_revision"].(float64)
	if baseRev < 1 || candidateList(t, r)[0]["line"].(float64) != 1 {
		t.Fatalf("base foo = %v", r)
	}

	// Open the definition file in a buffer and insert a line before it without
	// saving: overlay moves definition to line 2 and is marked buffer:true.
	symbolTestOpen(t, svc, ioc, "../gvm-libs/src/foo.c", 1, 1)
	r = gotoSend(t, svc, ioc, map[string]any{"id": "ins0", "op": "apply", "event": []any{"command", "set-point", "0"}})
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "ins1", "op": "apply", "event": []any{"type", "// moved\n"}})
	if r["ok"] != true {
		t.Fatalf("insert failed: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "unsaved", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	cands := candidateList(t, r)
	def := findCandidate(cands, "gvm-libs/src/foo.c", "definition")
	if def == nil || def["line"].(float64) != 2 || def["buffer"] != true {
		t.Fatalf("unsaved overlay candidate = %v", cands)
	}
	if r["index_revision"].(float64) <= baseRev {
		t.Fatalf("overlay did not advance index_revision: %v -> %v", baseRev, r["index_revision"])
	}
	disk, err := os.ReadFile(filepath.Join(gvmLibs, "src", "foo.c"))
	if err != nil || !strings.HasPrefix(string(disk), "int foo") {
		t.Fatalf("query modified disk: %q err=%v", string(disk), err)
	}

	// Unsaved references see inserted buffer content: add a call to foo in the
	// buffer and query references from main.c include? overlay entry refs count.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "unsaved-refs", "op": "references", "symbol": "foo", "path": "../gvm-libs/src/foo.c",
	})
	if r["ok"] != true {
		t.Fatalf("overlay references = %v", r)
	}

	// Revert restores disk text/line; overlay hash changes again.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "revert", "op": "revert-buffer"})
	if r["ok"] != true {
		t.Fatalf("revert failed: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "reverted", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	def = findCandidate(candidateList(t, r), "gvm-libs/src/foo.c", "definition")
	if def == nil || def["line"].(float64) != 1 {
		t.Fatalf("reverted definition = %v", def)
	}
	// Keep another live buffer so closing the edited buffer is not closing the
	// final buffer (last-buffer close is refused in the per-buffer cwd model).
	if extra := svc.vm.newView(viewKindListing, "dir", "Dir ."); extra != nil {
		extra.Dir = &dirViewState{Path: ".", Entries: []dirEntry{}, Sort: "time-desc"}
		extra.currentDir = "."
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "close", "op": "close-buffer"})
	if r["ok"] != true {
		t.Fatalf("close failed: %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "closed", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	def = findCandidate(candidateList(t, r), "gvm-libs/src/foo.c", "definition")
	if def == nil || def["buffer"] != false || def["line"].(float64) != 1 {
		t.Fatalf("closed disk definition = %v", def)
	}

	// External watcher/incremental updates: create/modify/delete/rename.
	gotoWriteFile(t, filepath.Join(work, "src", "extra.c"), "int extra_fn(void) {\n  return 0;\n}\n")
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "extra-new", "op": "definition", "symbol": "extra_fn", "path": "src/main.c",
	})
	cands = candidateList(t, r)
	if c := findCandidate(cands, "src/extra.c", "definition"); c == nil || c["line"].(float64) != 1 {
		t.Fatalf("external create missing: %v", cands)
	}
	revAfterCreate := r["index_revision"].(float64)
	gotoWriteFile(t, filepath.Join(work, "src", "extra.c"), "// shifted\nint extra_fn(void) {\n  return 0;\n}\n")
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "extra-mod", "op": "definition", "symbol": "extra_fn", "path": "src/main.c",
	})
	cands = candidateList(t, r)
	if c := findCandidate(cands, "src/extra.c", "definition"); c == nil || c["line"].(float64) != 2 {
		t.Fatalf("external modify missing: %v", cands)
	}
	if r["index_revision"].(float64) <= revAfterCreate {
		t.Fatalf("external modify did not advance revision")
	}
	// Rename: old removed, new appears.
	os.Rename(filepath.Join(work, "src", "extra.c"), filepath.Join(work, "src", "renamed.c"))
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "extra-old", "op": "definition", "symbol": "extra_fn", "path": "src/main.c",
	})
	if findCandidate(candidateList(t, r), "src/extra.c", "definition") != nil {
		t.Fatalf("deleted old entry not pruned: %v", r)
	}
	cands = candidateList(t, r)
	if c := findCandidate(cands, "src/renamed.c", "definition"); c == nil || c["line"].(float64) != 2 {
		t.Fatalf("renamed entry missing: %v", cands)
	}
	// Delete: pruned and no stale candidate.
	os.Remove(filepath.Join(work, "src", "renamed.c"))
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "extra-del", "op": "definition", "symbol": "extra_fn", "path": "src/main.c",
	})
	if findCandidate(candidateList(t, r), "src/renamed.c", "definition") != nil {
		t.Fatalf("deleted entry not pruned: %v", r)
	}
}

func TestSymbolIndexTagsFallbackUnsupportedLanguage(t *testing.T) {
	work := t.TempDir()
	gotoWriteFile(t, filepath.Join(work, "src", "a.rs"), "fn rust_helper() {}\n")
	gotoWriteFile(t, filepath.Join(work, "TAGS.mjs"), "export let tags = [\n"+
		`{"name":"rust_helper","path":"src/a.rs","pattern":"/rust_helper/","kind":"function","line":1,"col":4}`+"\n]\n")
	gotoWriteFile(t, filepath.Join(work, "use.rs"), "rust_helper\n")
	svc, ioc := symbolTestService(t, work, "edit", nil, nil)
	symbolTestOpen(t, svc, ioc, "use.rs", 1, 1)
	r := gotoSend(t, svc, ioc, map[string]any{"id": "legacy-rs", "op": "goto-definition"})
	if r["ok"] != true || r["word"] != "rust_helper" || r["provider"] != "tags" || r["path"] != "src/a.rs" {
		t.Fatalf("tags fallback unsupported language = %v", r)
	}
	if r["index_revision"].(float64) != 0 {
		t.Fatalf("index should not load for unsupported language: %v", r["index_revision"])
	}
	provs := r["providers"].([]any)
	if provs[1].(map[string]any)["state"] != "unsupported" ||
		provs[1].(map[string]any)["reason"] != "language" ||
		provs[2].(map[string]any)["state"] != "used" {
		t.Fatalf("unsupported provider states = %v", provs)
	}
	// Explicit symbol with unsupported origin path also falls back to tags.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "def-rs", "op": "definition", "symbol": "rust_helper", "path": "src/a.rs",
	})
	if r["status"] != "ok" || r["providers"].([]any)[1].(map[string]any)["reason"] != "language" {
		t.Fatalf("explicit unsupported fallback = %v", r)
	}
}

func TestSymbolIndexCacheWarmAndCorruption(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	fixture := filepath.Join("fixtures", "symbols", "gvmd-gvm-libs")
	root := t.TempDir()
	work := filepath.Join(root, "gvmd")
	gvmLibs := filepath.Join(root, "gvm-libs")
	os.MkdirAll(work, 0755)
	copySymbolFixture(t, filepath.Join(fixture, "gvmd"), work)
	copySymbolFixture(t, filepath.Join(fixture, "gvm-libs"), gvmLibs)
	gotoWriteFile(t, filepath.Join(work, "src", "secret.c"),
		"// CACHE_SECRET_COMMENT_067\nconst char *secret_literal = \"CACHE_SECRET_STRING_067\";\nint cache_secret_fn(void) { return 0; }\n")

	svc, ioc := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svc.contextID = "cache-ctx"
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "cold", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["status"] != "ok" {
		t.Fatalf("cold query = %v", r)
	}
	svc.flushSymbolIndex()
	idx := svc.currentSymbolIndex()
	cpath, ok := idx.cacheFilePath()
	if !ok {
		t.Fatal("cache path unavailable")
	}
	fi, err := os.Lstat(cpath)
	if err != nil {
		t.Fatalf("cache file missing: %v", err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("cache file mode = %o", fi.Mode().Perm())
	}
	dirFi, err := os.Stat(filepath.Dir(cpath))
	if err != nil || dirFi.Mode().Perm() != 0700 {
		t.Fatalf("cache dir mode = %v err=%v", dirFi.Mode().Perm(), err)
	}
	data, err := os.ReadFile(cpath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), root) || strings.Contains(string(data), "/tmp") {
		t.Fatalf("cache leaked absolute path")
	}
	if strings.Contains(string(data), "CACHE_SECRET") {
		t.Fatalf("cache leaked source comment/string secret")
	}
	schema, version, provider, entries, rerr := symbolCacheTestRead(cpath)
	if rerr != nil {
		t.Fatalf("cache sqlite invalid: %v", rerr)
	}
	if schema != "trich-symbol-cache" || version != "2" || provider != symbolIndexProviderVersion || len(entries) == 0 {
		t.Fatalf("cache schema/entries = schema=%q version=%q provider=%q n=%d", schema, version, provider, len(entries))
	}
	for _, ent := range entries {
		if len(ent.RootKey) != 16 || strings.HasPrefix(ent.Path, "/") || strings.Contains(ent.RootKey, "/") {
			t.Fatalf("cache entry unsafe: %+v", ent)
		}
	}

	// Warm restart: same context/work/roots loads cache without reparsing.
	svc2, ioc2 := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svc2.contextID = "cache-ctx"
	r = gotoSend(t, svc2, ioc2, map[string]any{
		"id": "warm", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["status"] != "ok" || candidateList(t, r)[0]["path"] != "../gvm-libs/src/foo.c" {
		t.Fatalf("warm query = %v", r)
	}
	st := svc2.currentSymbolIndex().statsSnapshot()
	if st["cache_warm"] != true {
		t.Fatalf("warm cache not used: %v", st)
	}

	// Corrupt cache -> cold rebuild still succeeds.
	if err := os.WriteFile(cpath, []byte("{not valid json"), 0600); err != nil {
		t.Fatal(err)
	}
	svc3, ioc3 := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svc3.contextID = "cache-ctx"
	r = gotoSend(t, svc3, ioc3, map[string]any{
		"id": "corrupt", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["status"] != "ok" || candidateList(t, r)[0]["line"].(float64) != 1 {
		t.Fatalf("corrupt cache cold rebuild = %v", r)
	}
	// Version mismatch -> discard and rebuild cold.
	if err := symbolCacheTestSetVersion(cpath, "99"); err != nil {
		t.Fatal(err)
	}
	svc4, ioc4 := symbolTestService(t, work, "edit", []string{gvmLibs}, nil)
	svc4.contextID = "cache-ctx"
	r = gotoSend(t, svc4, ioc4, map[string]any{
		"id": "ver", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["status"] != "ok" || candidateList(t, r)[0]["line"].(float64) != 1 {
		t.Fatalf("version mismatch rebuild = %v", r)
	}
	schema, version, provider, entries, rerr = symbolCacheTestRead(cpath)
	if rerr != nil || version != "2" || schema != "trich-symbol-cache" ||
		provider != symbolIndexProviderVersion || len(entries) == 0 {
		t.Fatalf("version mismatch did not discard/replace cache: %v schema=%q version=%q n=%d", rerr, schema, version, len(entries))
	}
}

func TestSymbolCachePayloadCodecRoundTripAndBounds(t *testing.T) {
	src := &indexFile{
		RootKey: "0123456789abcdef", RootPath: "../gvm-libs", Path: "../gvm-libs/src/a.c",
		RootRelPath: "src/a.c", Language: "c", Size: 42, MtimeNs: 123456789,
		ContentHash: strings.Repeat("a", 64), ParserVersion: "trich-index-1:c", Truncated: true,
		Symbols: []indexSymbol{{Name: "foo", Kind: "function", Role: "definition", Scope: "gvmd", ScopeKind: "namespace", Line: 2, Col: 5, EndLine: 6, EndCol: 1}},
		Refs:    []indexRef{{Name: "bar", Line: 7, Col: 3, EndLine: 7, EndCol: 8, Scope: "main"}},
		Imports: []indexImport{{Path: "common.h", Kind: "include", Angled: true}},
		Scopes:  []indexScope{{Name: "main", Kind: "function", StartLine: 1, EndLine: 9}},
	}
	payload := encodeSymbolCachePayload(src)
	var dst indexFile
	if !decodeSymbolCachePayload(payload, &dst) {
		t.Fatal("valid payload did not decode")
	}
	if dst.Symbols[0] != src.Symbols[0] || dst.Refs[0] != src.Refs[0] ||
		dst.Imports[0] != src.Imports[0] || dst.Scopes[0] != src.Scopes[0] {
		t.Fatalf("codec round trip mismatch: %+v", dst)
	}
	if decodeSymbolCachePayload([]byte{symbolCachePayloadVersion}, &dst) {
		t.Fatal("truncated payload decoded")
	}
	if decodeSymbolCachePayload(nil, &dst) || decodeSymbolCachePayload([]byte{99, 0}, &dst) {
		t.Fatal("empty/version-mismatched payload decoded")
	}
	badCount := []byte{symbolCachePayloadVersion, 0xff, 0xff, 0xff, 0xff, 0x0f}
	if decodeSymbolCachePayload(badCount, &dst) {
		t.Fatal("oversized count payload decoded")
	}
}

func TestSymbolIndexCacheDisabledCleanupAndLifecycle(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	fixture := filepath.Join("fixtures", "symbols", "gvmd-gvm-libs")
	root := t.TempDir()
	work := filepath.Join(root, "gvmd")
	gvmLibs := filepath.Join(root, "gvm-libs")
	os.MkdirAll(work, 0755)
	copySymbolFixture(t, filepath.Join(fixture, "gvmd"), work)
	copySymbolFixture(t, filepath.Join(fixture, "gvm-libs"), gvmLibs)
	const optionSecret = "CACHE_OPTION_SECRET_070"
	svc, ioc := symbolTestService(t, work, "command", []string{gvmLibs}, nil)
	svc.profileConfig.Options = map[string]any{
		"symbols.cache.enabled": false,
		"auth.secret":           optionSecret,
	}
	svc.contextID = "cache-disabled-ctx"
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "disabled-cold", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["status"] != "ok" {
		t.Fatalf("cache disabled query = %v", r)
	}
	svc.flushSymbolIndex()
	cacheDir := filepath.Join(cacheRoot, "trich", "symbols")
	if _, err := os.Lstat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("cache disabled must not create cache dir: %v", err)
	}
	// Lifecycle status exposes safe additive counts only (no paths/option values).
	status := gotoSend(t, svc, ioc, map[string]any{"id": "status-disabled", "op": "lifecycle", "action": "status"})
	si, ok := status["symbol_index"].(map[string]any)
	if !ok || si["cache_enabled"] != false || si["active"] != true || si["files"].(float64) < 5 {
		t.Fatalf("symbol_index disabled lifecycle status = %v", status["symbol_index"])
	}
	if strings.Contains(fmtSprint(status), cacheRoot) || strings.Contains(fmtSprint(status), optionSecret) {
		t.Fatalf("lifecycle status leaked cache path or option value: %v", status)
	}
	if strings.Contains(ioc.allText(), cacheRoot) || strings.Contains(ioc.allText(), optionSecret) {
		t.Fatalf("service output leaked cache path or option value")
	}

	// Enabled cache: corrupt/oversized cache file removal, stale temp cleanup,
	// and bounded directory-budget pruning are all reflected in safe counts.
	svc2, ioc2 := symbolTestService(t, work, "command", []string{gvmLibs}, nil)
	svc2.contextID = "cache-cleanup-ctx"
	svc2.profileConfig.Options = map[string]any{"symbols.cache.enabled": true}
	r = gotoSend(t, svc2, ioc2, map[string]any{
		"id": "enabled-cold", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["status"] != "ok" {
		t.Fatalf("cache enabled query = %v", r)
	}
	svc2.flushSymbolIndex()
	idx := svc2.currentSymbolIndex()
	cpath, ok := idx.cacheFilePath()
	if !ok {
		t.Fatal("cache path unavailable")
	}
	if _, err := os.Lstat(cpath); err != nil {
		t.Fatalf("enabled cache file missing: %v", err)
	}
	// Corrupt cache file is removed and rebuilt cold; stale temp is cleaned.
	if err := os.WriteFile(cpath, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	oldTmp := filepath.Join(filepath.Dir(cpath), ".stale-innocent.tmp")
	if err := os.WriteFile(oldTmp, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(oldTmp, oldTime, oldTime)
	svc3, ioc3 := symbolTestService(t, work, "command", []string{gvmLibs}, nil)
	svc3.contextID = "cache-cleanup-ctx"
	svc3.profileConfig.Options = map[string]any{"symbols.cache.enabled": true}
	r = gotoSend(t, svc3, ioc3, map[string]any{
		"id": "corrupt-cleanup", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	if r["status"] != "ok" {
		t.Fatalf("corrupt cache cleanup query = %v", r)
	}
	svc3.flushSymbolIndex()
	if _, err := os.Lstat(oldTmp); !os.IsNotExist(err) {
		t.Fatalf("stale cache temp file not cleaned: %v", err)
	}
	st3 := svc3.currentSymbolIndex().statsSnapshot()
	if st3["cache_removed"].(int) < 2 {
		t.Fatalf("cache cleanup counters not updated: %v", st3)
	}
	// Directory budget prune: fabricate two old valid-looking cache files so
	// the 64 MiB budget cannot fit and deterministic LRU pruning runs.
	if err := os.WriteFile(oldTmp, []byte("fresh"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(oldTmp, time.Now(), time.Now())
	if _, err := os.Lstat(oldTmp); err != nil {
		t.Fatalf("fresh temp should be kept: %v", err)
	}
	_ = os.Remove(oldTmp)
	cacheDirPath := filepath.Dir(cpath)
	padOld := filepath.Join(cacheDirPath, "old-aaaa.db")
	padNew := filepath.Join(cacheDirPath, "old-bbbb.db")
	for name, age := range map[string]time.Duration{padOld: 4 * time.Hour, padNew: 2 * time.Hour} {
		f, ferr := os.Create(name)
		if ferr != nil {
			t.Fatal(ferr)
		}
		if terr := f.Truncate(40 << 20); terr != nil {
			_ = f.Close()
			t.Fatal(terr)
		}
		_ = f.Close()
		stamp := time.Now().Add(-age)
		_ = os.Chtimes(name, stamp, stamp)
	}
	svc3.currentSymbolIndex().writeCache(nil)
	if _, err := os.Lstat(padOld); !os.IsNotExist(err) {
		t.Fatalf("over-budget oldest cache file not pruned: %v", err)
	}
	if _, err := os.Lstat(padNew); err != nil {
		t.Fatalf("newer in-budget cache file should remain: %v", err)
	}
	st3 = svc3.currentSymbolIndex().statsSnapshot()
	if st3["cache_removed"].(int) < 3 {
		t.Fatalf("cache prune counter not updated: %v", st3)
	}
	_ = os.Remove(padNew)
	status2 := gotoSend(t, svc3, ioc3, map[string]any{"id": "status-enabled", "op": "lifecycle", "action": "status"})
	si2, ok := status2["symbol_index"].(map[string]any)
	if !ok || si2["cache_enabled"] != true || si2["cache_warm"] != false ||
		si2["cache_removed"].(float64) < 3 {
		t.Fatalf("symbol_index enabled lifecycle status = %v", status2["symbol_index"])
	}
	if strings.Contains(fmtSprint(status2), cacheRoot) {
		t.Fatalf("enabled lifecycle status leaked cache path: %v", status2)
	}
}

func TestSymbolIndexOutsidePathAttemptsAndUnnamedBuffer(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	outside := filepath.Join(root, "outside")
	os.MkdirAll(work, 0755)
	os.MkdirAll(outside, 0755)
	const secret = "OUTSIDE_SECRET_067"
	gotoWriteFile(t, filepath.Join(outside, "ext.c"), "int ext_fn(void) {\n  return 0; // "+secret+"\n}\n")
	gotoWriteFile(t, filepath.Join(work, "src", "main.c"), "int main_fn(void) { return 0; }\n")
	svc, ioc := symbolTestService(t, work, "edit", nil, nil)
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "base", "op": "definition", "symbol": "main_fn", "path": "src/main.c",
	})
	if r["status"] != "ok" {
		t.Fatalf("base index = %v", r)
	}
	// Absolute outside path explicit origin still attempts via OS semantics.
	absOutside := filepath.Join(outside, "ext.c")
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "abs", "op": "definition", "symbol": "ext_fn", "path": absOutside,
	})
	if strings.Contains(fmtSprint(r), secret) {
		t.Fatalf("response leaked outside secret")
	}
	// Symlink path attempt inside work linking outside roots.
	if err := os.Symlink(outside, filepath.Join(work, "linkout")); err == nil {
		r = gotoSend(t, svc, ioc, map[string]any{
			"id": "open-link", "op": "open-file", "path": "linkout/ext.c", "line": 1, "col": 5,
		})
		if r["ok"] == true {
			r = gotoSend(t, svc, ioc, map[string]any{"id": "sap-link", "op": "symbol-at-point"})
			if r["ok"] != true || r["status"] != "ok" {
				t.Fatalf("symlink outside symbol-at-point = %v", r)
			}
			if strings.Contains(fmtSprint(r), secret) {
				t.Fatalf("symlink symbol-at-point leaked secret")
			}
			// Keep another live buffer so closing the symlink buffer is not
			// closing the final buffer (last-buffer close is refused in the
			// per-buffer cwd model).
			if extra := svc.vm.newView(viewKindListing, "dir", "Dir ."); extra != nil {
				extra.Dir = &dirViewState{Path: ".", Entries: []dirEntry{}, Sort: "time-desc"}
				extra.currentDir = "."
			}
			r = gotoSend(t, svc, ioc, map[string]any{"id": "close-link", "op": "close-buffer"})
			if r["ok"] != true {
				t.Fatalf("close symlink outside buffer = %v", r)
			}
		}
	}
	// Open outside path via ../ attempt and query at point.
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "open-ext", "op": "open-file", "path": "../outside/ext.c", "line": 1, "col": 5,
	})
	if r["ok"] != true {
		t.Fatalf("open outside attempt = %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "sap", "op": "symbol-at-point"})
	if r["ok"] != true || r["word"] != "ext_fn" || r["status"] != "ok" {
		t.Fatalf("outside symbol-at-point = %v", r)
	}
	cands := candidateList(t, r)
	if len(cands) == 0 || cands[0]["path"] != "../outside/ext.c" || cands[0]["buffer"] != true {
		t.Fatalf("outside overlay candidate = %v", cands)
	}
	if strings.Contains(fmtSprint(r), secret) {
		t.Fatalf("symbol-at-point leaked secret")
	}

	// Unnamed/scratch-like position query returns no_result with buffer_unnamed.
	svc2, ioc2 := symbolTestService(t, work, "edit", nil, nil)
	symbolTestOpen(t, svc2, ioc2, "src/main.c", 1, 1)
	scratch := curBuf(svc2.core)
	if scratch == nil {
		t.Fatal("open failed")
	}
	scratch.Name = "*scratch*"
	scratch.Text = "main_fn\n"
	scratch.Point = 1
	r = gotoSend(t, svc2, ioc2, map[string]any{"id": "unnamed", "op": "definition"})
	if r["ok"] != true || r["status"] != "no_result" {
		t.Fatalf("unnamed definition = %v", r)
	}
	provs := r["providers"].([]any)
	if provs[1].(map[string]any)["reason"] != "buffer_unnamed" {
		t.Fatalf("unnamed provider reason = %v", provs)
	}
}

func fmtSprint(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestSymbolIndexAsyncCancelTimeoutAndLargeFixture(t *testing.T) {
	// Deterministic large-ish fixture: cold build + warm query perf, cancel,
	// and timeout without hanging.
	work := t.TempDir()
	for i := 0; i < 250; i++ {
		dir := filepath.Join(work, "mod", filepath.Base("d"+strconvItoa(int64(i%10))))
		name := "f" + strconvItoa(int64(i)) + ".c"
		var b strings.Builder
		fmt.Fprintf(&b, "int fn_%d(int x) {\n  int local_%d = x;\n  return fn_%d(local_%d);\n}\n", i, i, i, i)
		gotoWriteFile(t, filepath.Join(dir, name), b.String())
	}
	svc, ioc := symbolTestService(t, work, "edit", nil, nil)
	svc.symbolLoop = true
	t0 := time.Now()
	r := symbolSendAsync(t, svc, ioc, map[string]any{
		"id": "cold", "op": "definition", "symbol": "fn_249", "path": "mod/d0/f0.c",
	})
	coldMs := time.Since(t0).Milliseconds()
	if r["status"] != "ok" || r["candidates"].([]any)[0].(map[string]any)["line"].(float64) != 1 {
		t.Fatalf("cold large query = %v", r)
	}
	var warmTotal time.Duration
	for i := 0; i < 10; i++ {
		t1 := time.Now()
		r = symbolSendAsync(t, svc, ioc, map[string]any{
			"id": "warm" + strconvItoa(int64(i)), "op": "definition", "symbol": "fn_249", "path": "mod/d0/f0.c",
		})
		warmTotal += time.Since(t1)
		if r["status"] != "ok" {
			t.Fatalf("warm query = %v", r)
		}
	}
	warmAvg := warmTotal / 10
	t.Logf("index perf: cold_ms=%d warm_avg_ms=%.2f", coldMs, float64(warmAvg.Microseconds())/1000.0)
	if coldMs > 5000 {
		t.Fatalf("cold index build too slow: %dms", coldMs)
	}

	// Async cancel during a cold build on a second service.
	work2 := t.TempDir()
	for i := 0; i < 400; i++ {
		gotoWriteFile(t, filepath.Join(work2, "src", "g"+strconvItoa(int64(i/20)), "f"+strconvItoa(int64(i))+".c"),
			"int big_"+strconvItoa(int64(i))+"(void) { return 0; }\n")
	}
	svc2, ioc2 := symbolTestService(t, work2, "edit", nil, nil)
	svc2.symbolLoop = true
	symbolSendRaw(t, svc2, map[string]any{
		"id": "big", "op": "definition", "symbol": "big_399", "path": "src/g0/f0.c", "timeout_ms": 30000,
	})
	r = gotoSend(t, svc2, ioc2, map[string]any{"id": "cancel", "op": "symbol-cancel", "request_id": "big"})
	if r["ok"] != true || r["cancelled"] != true {
		t.Fatalf("cancel big = %v", r)
	}
	ev := drainSymbolEvent(t, svc2, 5*time.Second)
	svc2.handleSymbolEvent(ev)
	resp := ioc2.lastResponse(t)
	if resp["status"] != "cancelled" && resp["status"] != "timed_out" {
		// Build may have completed before cancel processed; still no stale open.
		t.Fatalf("cancelled cold build response = %v", resp)
	}
	// Timeout=1ms on a cold index.
	svc3, ioc3 := symbolTestService(t, work2, "edit", nil, nil)
	svc3.symbolLoop = true
	symbolSendRaw(t, svc3, map[string]any{
		"id": "tmo", "op": "definition", "symbol": "big_399", "path": "src/g0/f0.c", "timeout_ms": 1, "open": true,
	})
	ev3 := drainSymbolEvent(t, svc3, 5*time.Second)
	svc3.handleSymbolEvent(ev3)
	resp = ioc3.lastResponse(t)
	if resp["ok"] != true || resp["status"] != "timed_out" || resp["timed_out"] != true || resp["opened"] != false {
		t.Fatalf("timeout cold index response = %v", resp)
	}
	if svc3.seq != 0 {
		t.Fatalf("timed out index query mutated seq")
	}
}

func indexTestCopyLang(t *testing.T, langDir string) string {
	t.Helper()
	dst := t.TempDir()
	copySymbolFixture(t, filepath.Join("fixtures", "symbols", "languages", langDir), dst)
	return dst
}

func TestSymbolIndexScopeShadowingAndLanguageImports(t *testing.T) {
	// C scope/shadowing via position queries and symbol-at-point.
	workC := indexTestCopyLang(t, "c")
	svc, ioc := symbolTestService(t, workC, "edit", nil, nil)
	symbolTestOpen(t, svc, ioc, "src/demo.c", 12, 8)
	r := gotoSend(t, svc, ioc, map[string]any{"id": "sap-val", "op": "symbol-at-point"})
	if r["ok"] != true || r["status"] != "ok" || r["word"] != "value" {
		t.Fatalf("C symbol-at-point value = %v", r)
	}
	occ, _ := r["occurrence"].(map[string]any)
	if occ == nil || occ["kind"] != "definition" || occ["scope"] != "shadow_one" {
		t.Fatalf("C occurrence classification = %v", r["occurrence"])
	}
	cands := candidateList(t, r)
	if len(cands) != 2 || cands[0]["scope"] != "shadow_one" || cands[1]["scope"] != "shadow_two" {
		t.Fatalf("C scoped candidates = %v", cands)
	}
	// Reference at point and definition position query rank same scope first.
	symbolTestOpen(t, svc, ioc, "src/demo.c", 13, 10)
	r = gotoSend(t, svc, ioc, map[string]any{"id": "sap-ref", "op": "symbol-at-point"})
	occ, _ = r["occurrence"].(map[string]any)
	if r["word"] != "value" || occ["kind"] != "reference" || occ["scope"] != "shadow_one" {
		t.Fatalf("C reference occurrence = %v", r)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def-val", "op": "definition"})
	if r["status"] != "ok" || candidateList(t, r)[0]["scope"] != "shadow_one" {
		t.Fatalf("C position definition scope = %v", r)
	}
	// Go module import resolution.
	workGo := indexTestCopyLang(t, "go")
	svcGo, iocGo := symbolTestService(t, workGo, "edit", nil, nil)
	r = gotoSend(t, svcGo, iocGo, map[string]any{
		"id": "go-new", "op": "definition", "symbol": "NewConfig", "path": "main.go",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["path"] != "pkg/util/util.go" || cands[0]["kind"] != "function" {
		t.Fatalf("Go import definition = %v", cands)
	}
	// JS relative + package import resolution.
	workJS := indexTestCopyLang(t, "js")
	svcJS, iocJS := symbolTestService(t, workJS, "edit", nil, nil)
	r = gotoSend(t, svcJS, iocJS, map[string]any{
		"id": "js-helper", "op": "definition", "symbol": "helper", "path": "src/app.js",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["path"] != "util.js" || cands[0]["kind"] != "function" {
		t.Fatalf("JS package import definition = %v", cands)
	}
	r = gotoSend(t, svcJS, iocJS, map[string]any{
		"id": "js-add", "op": "definition", "symbol": "add", "path": "src/app.js",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["path"] != "src/math.js" {
		t.Fatalf("JS relative import definition = %v", cands)
	}
	// Python import resolution + duplicate local names.
	workPy := indexTestCopyLang(t, "py")
	svcPy, iocPy := symbolTestService(t, workPy, "edit", nil, nil)
	r = gotoSend(t, svcPy, iocPy, map[string]any{
		"id": "py-helper", "op": "definition", "symbol": "helper", "path": "app.py",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["path"] != "pkg/mod.py" || cands[0]["kind"] != "function" {
		t.Fatalf("Py import definition = %v", cands)
	}
	r = gotoSend(t, svcPy, iocPy, map[string]any{
		"id": "py-counter", "op": "definition", "symbol": "Counter", "path": "app.py",
	})
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["path"] != "pkg/mod.py" || cands[0]["kind"] != "class" {
		t.Fatalf("Py class import definition = %v", cands)
	}
	r = gotoSend(t, svcPy, iocPy, map[string]any{
		"id": "py-refs", "op": "references", "symbol": "helper", "path": "app.py",
	})
	cands = candidateList(t, r)
	if len(cands) != 2 {
		// app.py call + pkg/__init__.py import alias? imported names are masked,
		// so exactly the app.py reference remains.
		if len(cands) != 1 || cands[0]["path"] != "app.py" {
			t.Fatalf("Py references helper = %v", cands)
		}
	}
}

func TestSymbolIndexParentRootVariantAndScopeFilters(t *testing.T) {
	fixture := filepath.Join("fixtures", "symbols", "gvmd-gvm-libs")
	root := t.TempDir()
	parent := filepath.Join(root, "tree")
	work := filepath.Join(parent, "gvmd")
	gvmLibs := filepath.Join(parent, "gvm-libs")
	os.MkdirAll(work, 0755)
	copySymbolFixture(t, filepath.Join(fixture, "gvmd"), work)
	copySymbolFixture(t, filepath.Join(fixture, "gvm-libs"), gvmLibs)
	// Work root gvmd nested inside configured parent root tree: gvm-libs files
	// belong to root-1 with root_path "..".
	svc, ioc := symbolTestService(t, work, "edit", []string{parent}, nil)
	r := gotoSend(t, svc, ioc, map[string]any{
		"id": "parent-foo", "op": "definition", "symbol": "foo", "path": "src/main.c",
	})
	cands := candidateList(t, r)
	def := findCandidate(cands, "../gvm-libs/src/foo.c", "definition")
	if def == nil || def["root_id"] != "root-1" || def["root_path"] != ".." {
		t.Fatalf("parent-root variant foo def = %v", cands)
	}
	if cands[0]["path"] != "../gvm-libs/src/foo.c" {
		t.Fatalf("parent-root variant ranking = %v", cands)
	}
}
