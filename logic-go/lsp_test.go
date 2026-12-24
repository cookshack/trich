package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func lspTestNode(t *testing.T) string {
	t.Helper()
	if p, err := exec.LookPath("node"); err == nil {
		return p
	}
	for _, p := range []string{"/usr/local/bin/node", "/usr/bin/node"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	t.Skip("node not present for mock LSP fixture")
	return ""
}

func lspTestMockPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("fixtures", "mock-lsp", "server.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("mock lsp fixture missing: %v", err)
	}
	return p
}

func lspTestOptions(node, mock string, mode string, extraArgs ...any) map[string]any {
	args := []any{mock, "--mode", mode}
	args = append(args, extraArgs...)
	return map[string]any{
		"symbols.lsp": map[string]any{
			"enabled": true,
			"servers": []any{
				map[string]any{
					"id":                 "mock",
					"languages":          []any{"c", "go", "js", "python"},
					"command":            node,
					"args":               args,
					"roots":              []any{"root-0"},
					"init_timeout_ms":    json.Number("3000"),
					"request_timeout_ms": json.Number("3000"),
					"idle_stop_ms":       json.Number("60000"),
				},
			},
		},
	}
}

func lspTestService(t *testing.T, work, role, transport, hostToken string, options map[string]any) (*contextService, *revealCaptureIO) {
	return lspTestServiceAuth(t, work, role, transport, hostToken, false, options)
}

func lspTestServiceAuth(t *testing.T, work, role, transport, hostToken string, sendHostToken bool, options map[string]any) (*contextService, *revealCaptureIO) {
	t.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-lsp", role, 8)
	svc.dirWatchIntervalMs = 0
	svc.profileConfig = &ProfileConfig{Options: options, Roots: []string{}}
	svc.hostToken = hostToken
	svc.stdio = &clientState{ioc: ioc, role: role, transport: transport, strictRole: transport == "stdio"}
	hello := map[string]any{
		"v": 1, "id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role,
	}
	if sendHostToken && hostToken != "" {
		hello["host_token"] = hostToken
	}
	body, _ := json.Marshal(hello)
	svc.handleLine(string(body))
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	t.Cleanup(func() { svc.closeAsync() })
	return svc, ioc
}

func lspTestWork(t *testing.T) string {
	t.Helper()
	work := t.TempDir()
	gotoWriteFile(t, filepath.Join(work, "src", "lsp_target.c"), "int lsp_target(int x) {\n  return x;\n}\n")
	gotoWriteFile(t, filepath.Join(work, "src", "main.c"), "int lsp_target(int);\nint main(void) {\n  return lsp_target(1);\n}\n")
	return work
}

func lspTestProviders(t *testing.T, r map[string]any) map[string]map[string]any {
	t.Helper()
	raw, ok := r["providers"].([]any)
	if !ok || len(raw) != 4 {
		t.Fatalf("providers want 4 got %v", r["providers"])
	}
	out := map[string]map[string]any{}
	for _, it := range raw {
		m, ok := it.(map[string]any)
		if !ok {
			t.Fatalf("provider not object: %v", it)
		}
		out[m["id"].(string)] = m
	}
	return out
}

func lspTestWaitPidGone(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pid <= 0 {
			return true
		}
		if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
			s := string(data)
			if i := strings.LastIndexByte(s, ')'); i >= 0 && i+2 < len(s) {
				state := s[i+2]
				if state == 'Z' || state == 'X' {
					return true
				}
			}
		} else {
			return true
		}
		if err := syscall.Kill(pid, 0); err != nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func lspTestPIDFromFile(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var pid int
	_, _ = fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &pid)
	return pid
}

func TestLSPConfigDefaultsValidationAndEnvFilter(t *testing.T) {
	cfg := parseLSPConfig(nil)
	if cfg.Present || cfg.Enabled || len(cfg.Servers) != 0 {
		t.Fatalf("default lsp config must be disabled/unconfigured: %+v", cfg)
	}
	if !cfg.CacheEnabled {
		t.Fatalf("default cache config must be enabled")
	}
	for _, id := range []string{"lsp", "index", "tags", "fallback"} {
		if !cfg.tierEnabled(id) {
			t.Fatalf("default tier %s disabled", id)
		}
	}
	nodemock := "/usr/bin/example-lsp"
	pc := &ProfileConfig{Options: map[string]any{
		"symbols.lsp": map[string]any{
			"enabled": true,
			"servers": []any{
				map[string]any{"id": "../bad", "languages": []any{"c"}, "command": nodemock},
				map[string]any{"id": "relcmd", "languages": []any{"c"}, "command": "clangd"},
				map[string]any{"id": "shellcmd", "languages": []any{"c"}, "command": "/usr/bin/clangd; rm -rf /"},
				map[string]any{"id": "shellsub", "languages": []any{"c"}, "command": "/usr/bin/$(touch x)"},
				map[string]any{"id": "good", "languages": []any{"typescript", "py", "c"}, "command": nodemock,
					"args": []any{"--stdio", "--x=y"}, "roots": []any{"root-0", "../lib"},
					"env":             map[string]any{"MOCK_OK": "yes", "LSP_SECRET_TOKEN": "DROP", "BAD-NAME": "x"},
					"init_timeout_ms": json.Number("999999"), "request_timeout_ms": json.Number("250"),
					"idle_stop_ms": json.Number("50"), "max_rss_bytes": json.Number("1048576")},
				map[string]any{"id": "good", "languages": []any{"go"}, "command": nodemock},
			},
		},
		"symbols.lsp.request_timeout_ms": json.Number("300"),
		"symbols.providers":              []any{"tags", "index"},
	}}
	cfg = parseLSPConfig(pc)
	if !cfg.Present || !cfg.Enabled || len(cfg.Servers) != 1 {
		t.Fatalf("expected one valid server, got %+v", cfg)
	}
	srv := cfg.Servers[0]
	if srv.ID != "good" || !srv.Languages["js"] || !srv.Languages["python"] || !srv.Languages["c"] {
		t.Fatalf("languages normalized wrong: %+v", srv)
	}
	if len(srv.Args) != 2 || srv.Args[0] != "--stdio" {
		t.Fatalf("args not separate argv: %+v", srv.Args)
	}
	if srv.InitTimeoutMs != lspDefaultInitTimeoutMs {
		t.Fatalf("out of range init timeout should default, got %d", srv.InitTimeoutMs)
	}
	if srv.RequestTimeoutMs != 250 {
		t.Fatalf("server request timeout override = %d", srv.RequestTimeoutMs)
	}
	if srv.IdleStopMs != lspDefaultIdleStopMs {
		t.Fatalf("idle stop below range should default, got %d", srv.IdleStopMs)
	}
	if srv.MaxRSSBytes != 1048576 {
		t.Fatalf("max rss = %d", srv.MaxRSSBytes)
	}
	if _, has := srv.Env["LSP_SECRET_TOKEN"]; has {
		t.Fatalf("secret-like config env must be dropped")
	}
	if _, has := srv.Env["BAD-NAME"]; has {
		t.Fatalf("invalid env name must be dropped")
	}
	if srv.Env["MOCK_OK"] != "yes" {
		t.Fatalf("safe env missing: %v", srv.Env)
	}
	if cfg.tierEnabled("lsp") || !cfg.tierEnabled("index") || !cfg.tierEnabled("tags") || cfg.tierEnabled("fallback") {
		t.Fatalf("provider order/disable config normalized wrong: %v", cfg.Providers)
	}
	// Flat keys override object fields.
	flat := parseLSPConfig(&ProfileConfig{Options: map[string]any{
		"symbols.lsp":         map[string]any{"enabled": false},
		"symbols.lsp.enabled": true,
		"symbols.lsp.servers": []any{map[string]any{
			"id": "flat", "languages": []any{"go"}, "command": nodemock,
		}},
		"symbols.lsp.idle_stop_ms": json.Number("1234"),
	}})
	if !flat.Enabled || len(flat.Servers) != 1 || flat.Servers[0].ID != "flat" || flat.IdleStopMs != 1234 {
		t.Fatalf("flat option override failed: %+v", flat)
	}
	// Cache disable option: flat overrides object, invalid values keep default.
	flatCache := parseLSPConfig(&ProfileConfig{Options: map[string]any{
		"symbols.cache": map[string]any{"enabled": false},
	}})
	if flatCache.CacheEnabled {
		t.Fatalf("symbols.cache.enabled object false ignored: %+v", flatCache)
	}
	flatOverride := parseLSPConfig(&ProfileConfig{Options: map[string]any{
		"symbols.cache":         map[string]any{"enabled": false},
		"symbols.cache.enabled": true,
	}})
	if !flatOverride.CacheEnabled {
		t.Fatalf("symbols.cache.enabled flat override ignored: %+v", flatOverride)
	}
	badCache := parseLSPConfig(&ProfileConfig{Options: map[string]any{
		"symbols.cache.enabled": "no",
	}})
	if !badCache.CacheEnabled {
		t.Fatalf("invalid cache option must keep enabled default: %+v", badCache)
	}
	// Disable via providers list while server is configured.
	dis := parseLSPConfig(&ProfileConfig{Options: map[string]any{
		"symbols.lsp":       lspTestOptions("node", "m.js", "ok")["symbols.lsp"],
		"symbols.providers": []any{"index", "tags", "fallback"},
	}})
	if dis.tierEnabled("lsp") || !dis.tierEnabled("index") {
		t.Fatalf("providers disable lsp failed: %v", dis.Providers)
	}

	// Environment filtering: secret/token-like inherited values dropped;
	// safe explicit env kept.
	t.Setenv("LSP_SECRET_SENTINEL", "SECRET_VALUE_069")
	t.Setenv("TRICH_TOKEN_SENTINEL", "TOKEN_VALUE_069")
	t.Setenv("LSP_PASSWORD_SENTINEL", "PASSWORD_VALUE_069")
	t.Setenv("MOCK_SAFE_ENV", "safe")
	env := lspFilteredEnv(map[string]string{
		"MOCK_OK":          "yes",
		"LSP_SECRET_TOKEN": "SHOULD_NOT_PASS",
		"BAD-NAME":         "x",
	})
	joined := strings.Join(env, "\n")
	for _, bad := range []string{"SECRET_VALUE_069", "TOKEN_VALUE_069", "PASSWORD_VALUE_069", "SHOULD_NOT_PASS"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("filtered env leaked %q", bad)
		}
	}
	if !strings.Contains(joined, "MOCK_OK=yes") || !strings.Contains(joined, "MOCK_SAFE_ENV=safe") {
		t.Fatalf("filtered env missing safe entries")
	}
}

func TestLSPURIPathMappingAndProviderStatus(t *testing.T) {
	uri := lspURIFromPath("/tmp/a b/ü.c")
	if got, ok := lspPathFromURI(uri); !ok || got != "/tmp/a b/ü.c" {
		t.Fatalf("uri roundtrip %q -> %q ok=%v", uri, got, ok)
	}
	for _, bad := range []string{"http://x/a.c", "file://remotehost/a.c", "file:///tmp/a%00b.c", "", "file://"} {
		if _, ok := lspPathFromURI(bad); ok {
			t.Fatalf("expected invalid uri %q rejected", bad)
		}
	}
	root := t.TempDir()
	work := filepath.Join(root, "work")
	dep := filepath.Join(root, "dep")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{filepath.Join(work, "src"), filepath.Join(dep, "src"), outside} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(work, "linkout")); err != nil {
		t.Fatal(err)
	}
	ctx := &symbolQueryCtx{
		workAbs: work, workCanon: work, contextID: "ctx",
		roots: []symbolRoot{
			{ID: "root-0", Alias: ".", Abs: work, Canon: work},
			{ID: "root-1", Alias: "../dep", Abs: dep, Canon: dep},
		},
	}
	q := SymbolQuery{Op: "definition", PositionQuery: true, OriginPath: "src/main.c"}
	if p, rid, rpath, rrel, _, ok := lspAbsToCandidatePath(ctx, q, filepath.Join(dep, "src", "x.c")); !ok ||
		p != "../dep/src/x.c" || rid != "root-1" || rpath != "../dep" || rrel != "src/x.c" {
		t.Fatalf("dep path mapping = %q %q %q %q ok=%v", p, rid, rpath, rrel, ok)
	}
	// Symlink/outside path attempt relative to origin keeps attempted path.
	outAbs := filepath.Join(outside, "x.c")
	q2 := SymbolQuery{Op: "definition", PositionQuery: true, OriginPath: "linkout/main.c"}
	if p, _, _, _, _, ok := lspAbsToCandidatePath(ctx, q2, outAbs); !ok || p != "../outside/x.c" {
		t.Fatalf("outside relative attempt path = %q ok=%v", p, ok)
	}
	// Outside absolute origin keeps absolute attempted path.
	q3 := SymbolQuery{Op: "definition", PositionQuery: true, OriginPath: outAbs}
	if p, _, _, _, _, ok := lspAbsToCandidatePath(ctx, q3, outAbs); !ok || p != outAbs {
		t.Fatalf("outside absolute attempt path = %q ok=%v", p, ok)
	}
	// Invalid control path rejected before candidate creation.
	if _, _, _, _, _, ok := lspAbsToCandidatePath(ctx, q, "/tmp/bad\x00.c"); ok {
		t.Fatal("control path should be rejected")
	}

	// Status precedence: default deny for non-host (agent/container) always
	// wins (no spawn); unconfigured host = not_configured; disabled = disabled;
	// unsupported language = unsupported/language.
	opts := map[string]any{"symbols.lsp": map[string]any{
		"enabled": true,
		"servers": []any{map[string]any{"id": "mock", "languages": []any{"go"}, "command": "/usr/bin/true"}},
	}}
	mk := func(auth bool, cfgOpts map[string]any) *symbolQueryCtx {
		cfg := parseLSPConfig(&ProfileConfig{Options: cfgOpts})
		return &symbolQueryCtx{
			workAbs: root, workCanon: root, lspCfg: cfg, lspAuthorized: auth,
			lspMgr: newLSPManager(cfg),
		}
	}
	prov := &lspProvider{}
	st, ok := prov.availability(mk(false, opts), SymbolQuery{Op: "definition", PositionQuery: true, OriginPath: "src/main.c", Language: "c"}, "definition")
	if ok || st.State != "denied" || st.Reason != "not_host_authorized" {
		t.Fatalf("agent status = %+v ok=%v", st, ok)
	}
	st, ok = prov.availability(mk(true, nil), SymbolQuery{Op: "definition", PositionQuery: true, OriginPath: "src/main.c", Language: "c"}, "definition")
	if ok || st.State != "unavailable" || st.Reason != "not_configured" {
		t.Fatalf("unconfigured host status = %+v ok=%v", st, ok)
	}
	disabled := map[string]any{"symbols.lsp": map[string]any{"enabled": false, "servers": []any{}}}
	st, ok = prov.availability(mk(true, disabled), SymbolQuery{Op: "definition", PositionQuery: true, OriginPath: "src/main.c", Language: "go"}, "definition")
	if ok || st.State != "unavailable" || st.Reason != "disabled" {
		t.Fatalf("disabled status = %+v ok=%v", st, ok)
	}
	st, ok = prov.availability(mk(true, opts), SymbolQuery{Op: "definition", PositionQuery: true, OriginPath: "src/main.c", Language: "c"}, "definition")
	if ok || st.State != "unsupported" || st.Reason != "language" {
		t.Fatalf("unsupported lang status = %+v ok=%v", st, ok)
	}
	st, ok = prov.availability(mk(true, opts), SymbolQuery{Op: "definition", PositionQuery: true, BufferUnnamed: true}, "definition")
	if ok || st.State != "skipped" || st.Reason != "buffer_unnamed" {
		t.Fatalf("unnamed buffer status = %+v ok=%v", st, ok)
	}
}

func TestLSPDefinitionWorkspaceReferencesUnsavedMock(t *testing.T) {
	node := lspTestNode(t)
	mock := lspTestMockPath(t)
	work := lspTestWork(t)
	opts := lspTestOptions(node, mock, "ok")
	svc, ioc := lspTestService(t, work, "command", "stdio", "", opts)
	h := ioc.lastResponse(t)
	caps, _ := h["capabilities"].([]any)
	foundNav, foundLSP := false, false
	for _, c := range caps {
		if c == "symbol-navigation" {
			foundNav = true
		}
		if c == "symbol-lsp" {
			foundLSP = true
		}
	}
	if !foundNav || !foundLSP {
		t.Fatalf("hello capabilities missing symbol nav/lsp: %v", h["capabilities"])
	}

	// Position definition via LSP.
	symbolTestOpen(t, svc, ioc, "src/main.c", 3, 12)
	r := gotoSend(t, svc, ioc, map[string]any{"id": "def-pos", "op": "definition", "open": false, "timeout_ms": 4000})
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("definition pos = %v", r)
	}
	cands := candidateList(t, r)
	if len(cands) == 0 || cands[0]["provider"] != "lsp" || cands[0]["provider_detail"] != "lsp:mock" ||
		cands[0]["path"] != "src/lsp_target.c" || cands[0]["line"].(float64) != 1 ||
		cands[0]["col"].(float64) != 5 || cands[0]["kind"] != "function" || cands[0]["role"] != "definition" {
		t.Fatalf("definition lsp candidate = %v", cands)
	}
	provs := lspTestProviders(t, r)
	if provs["lsp"]["state"] != "used" || provs["lsp"]["reason"] != "ok" ||
		provs["index"]["state"] != "skipped" || provs["index"]["reason"] != "higher_tier" ||
		provs["tags"]["reason"] != "higher_tier" {
		t.Fatalf("definition provider states = %v", provs)
	}
	if r["seq"].(float64) != 1 {
		t.Fatalf("definition query bumped seq: %v", r["seq"])
	}

	// Explicit-symbol definition via workspace/symbol (exact name).
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def-explicit", "op": "definition", "symbol": "lsp_target", "path": "src/main.c"})
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("definition explicit = %v", r)
	}
	cands = candidateList(t, r)
	foundLSPDef := false
	for _, c := range cands {
		if c["provider"] == "lsp" && c["role"] == "definition" && c["path"] == "src/lsp_target.c" {
			foundLSPDef = true
		}
	}
	if !foundLSPDef {
		t.Fatalf("explicit lsp definition = %v", cands)
	}

	// References position-based, references role + include_declaration.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "refs-pos", "op": "references", "timeout_ms": 4000})
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("references pos = %v", r)
	}
	cands = candidateList(t, r)
	if len(cands) != 1 || cands[0]["provider"] != "lsp" || cands[0]["role"] != "reference" ||
		cands[0]["path"] != "src/main.c" || cands[0]["line"].(float64) != 3 {
		t.Fatalf("references lsp candidates = %v", cands)
	}
	provs = lspTestProviders(t, r)
	if provs["lsp"]["state"] != "used" || provs["index"]["state"] != "skipped" || provs["tags"]["reason"] != "unsupported" {
		t.Fatalf("references provider states = %v", provs)
	}
	r = gotoSend(t, svc, ioc, map[string]any{
		"id": "refs-decl", "op": "references", "path": "src/main.c", "line": 3, "col": 12,
		"include_declaration": true, "timeout_ms": 4000,
	})
	cands = candidateList(t, r)
	foundDecl := false
	for _, c := range cands {
		if (c["role"] == "definition" || c["role"] == "declaration") && c["path"] == "src/lsp_target.c" {
			foundDecl = true
		}
	}
	if !foundDecl {
		t.Fatalf("include_declaration missing definition candidate: %v", cands)
	}

	// Workspace symbols merge LSP + index with provenance/also_from.
	r = gotoSend(t, svc, ioc, map[string]any{"id": "ws", "op": "workspace-symbol", "query": "lsp_target", "timeout_ms": 4000})
	if r["ok"] != true || r["status"] != "ok" {
		t.Fatalf("workspace-symbol = %v", r)
	}
	cands = candidateList(t, r)
	if len(cands) == 0 || cands[0]["provider"] != "lsp" || cands[0]["name"] != "lsp_target" {
		t.Fatalf("workspace lsp merge = %v", cands)
	}
	hasAlso := false
	rawAlso, _ := cands[0]["also_from"].([]any)
	for _, a := range rawAlso {
		if a == "index" {
			hasAlso = true
		}
	}
	if !hasAlso {
		t.Fatalf("workspace lsp candidate missing also_from index: %v", cands[0])
	}
	provs = lspTestProviders(t, r)
	if provs["lsp"]["state"] != "used" || provs["index"]["state"] != "used" {
		t.Fatalf("workspace provider states = %v", provs)
	}
	if _, has := r["query"]; has {
		t.Fatalf("workspace-symbol echoed query")
	}

	// Unsaved buffer overlay: didOpen/didChange carries unsaved text so LSP
	// returns the moved definition line; no disk write.
	symbolTestOpen(t, svc, ioc, "src/lsp_target.c", 1, 1)
	gotoSend(t, svc, ioc, map[string]any{"id": "sp", "op": "apply", "event": []any{"command", "set-point", "0"}})
	ins := gotoSend(t, svc, ioc, map[string]any{"id": "ins", "op": "apply", "event": []any{"type", "// unsaved line\n"}})
	if ins["ok"] != true {
		t.Fatalf("unsaved insert failed: %v", ins)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def-unsaved", "op": "definition", "symbol": "lsp_target", "path": "src/main.c", "timeout_ms": 4000})
	cands = candidateList(t, r)
	foundMoved := false
	for _, c := range cands {
		if c["provider"] == "lsp" && c["path"] == "src/lsp_target.c" && c["line"].(float64) == 2 && c["buffer"] == true {
			foundMoved = true
		}
	}
	if !foundMoved {
		t.Fatalf("unsaved didChange LSP candidate = %v", cands)
	}
	disk, _ := os.ReadFile(filepath.Join(work, "src", "lsp_target.c"))
	if !strings.HasPrefix(string(disk), "int lsp_target") {
		t.Fatalf("unsaved LSP query modified disk file")
	}
	// Revert + close restore disk result.
	rv := gotoSend(t, svc, ioc, map[string]any{"id": "rev", "op": "revert-buffer"})
	if rv["ok"] != true {
		t.Fatalf("revert failed: %v", rv)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def-rev", "op": "definition", "symbol": "lsp_target", "path": "src/main.c"})
	cands = candidateList(t, r)
	if len(cands) == 0 || cands[0]["line"].(float64) != 1 {
		t.Fatalf("revert LSP result = %v", cands)
	}
	cl := gotoSend(t, svc, ioc, map[string]any{"id": "cl", "op": "close-buffer"})
	if cl["ok"] != true {
		t.Fatalf("close failed: %v", cl)
	}
	r = gotoSend(t, svc, ioc, map[string]any{"id": "def-closed", "op": "definition", "symbol": "lsp_target", "path": "src/main.c"})
	cands = candidateList(t, r)
	foundClosedDef := false
	for _, c := range cands {
		if c["provider"] == "lsp" && c["path"] == "src/lsp_target.c" && c["line"].(float64) == 1 && c["buffer"] == false {
			foundClosedDef = true
		}
	}
	if !foundClosedDef {
		t.Fatalf("closed LSP result = %v", cands)
	}

	// Unsupported language path falls back cleanly to tags (no LSP spawn error).
	gotoWriteFile(t, filepath.Join(work, "use.txt"), "text_symbol\n")
	r = gotoSend(t, svc, ioc, map[string]any{"id": "txt", "op": "definition", "symbol": "text_symbol", "path": "use.txt"})
	if r["ok"] != true || r["status"] != "no_result" {
		t.Fatalf("unsupported lang query = %v", r)
	}
	provs = lspTestProviders(t, r)
	if provs["lsp"]["state"] != "unsupported" || provs["lsp"]["reason"] != "language" {
		t.Fatalf("unsupported lang lsp state = %v", provs["lsp"])
	}
}

func TestLSPTimeoutCrashFallbackAndCleanup(t *testing.T) {
	node := lspTestNode(t)
	mock := lspTestMockPath(t)
	for _, tc := range []struct {
		name        string
		mode        string
		extraArgs   []any
		status      string
		lspState    string
		lspReason   string
		initTO      string
		reqTO       string
		maxRSS      string
		wantPartial bool
	}{
		{name: "empty", mode: "empty", status: "ok", lspState: "empty", lspReason: "no_result"},
		{name: "unsupported", mode: "unsupported", status: "ok", lspState: "unsupported", lspReason: "language"},
		{name: "deny", mode: "deny", status: "partial", lspState: "failed", lspReason: "provider_error", wantPartial: true},
		{name: "crash-init", mode: "crash", extraArgs: []any{"--crash-stage", "init"}, status: "partial", lspState: "failed", lspReason: "provider_error", wantPartial: true},
		{name: "crash-request", mode: "crash", extraArgs: []any{"--crash-stage", "request"}, status: "partial", lspState: "failed", lspReason: "provider_error", wantPartial: true},
		{name: "hang-init", mode: "hang", extraArgs: []any{"--hang-stage", "init"}, status: "partial", lspState: "timed_out", lspReason: "provider_timeout", wantPartial: true},
		{name: "hang-request", mode: "hang", extraArgs: []any{"--hang-stage", "request"}, status: "partial", lspState: "timed_out", lspReason: "provider_timeout", wantPartial: true},
		{name: "rss-cap", mode: "ok", status: "partial", lspState: "failed", lspReason: "provider_error", maxRSS: "1", wantPartial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := lspTestWork(t)
			pidFile := filepath.Join(t.TempDir(), "lsp.pid")
			args := append([]any{mock, "--mode", tc.mode, "--pid-file", pidFile}, tc.extraArgs...)
			initMs, reqMs := "3000", "3000"
			if tc.name == "hang-init" {
				initMs, reqMs = "600", "3000"
			} else if tc.name == "hang-request" {
				initMs, reqMs = "3000", "150"
			}
			srv := map[string]any{
				"id":                 "mock",
				"languages":          []any{"c"},
				"command":            node,
				"args":               args,
				"roots":              []any{"root-0"},
				"init_timeout_ms":    json.Number(initMs),
				"request_timeout_ms": json.Number(reqMs),
				"idle_stop_ms":       json.Number("60000"),
			}
			if tc.maxRSS != "" {
				srv["max_rss_bytes"] = json.Number(tc.maxRSS)
			}
			opts := map[string]any{"symbols.lsp": map[string]any{"enabled": true, "servers": []any{srv}}}
			svc, ioc := lspTestService(t, work, "command", "stdio", "", opts)
			symbolTestOpen(t, svc, ioc, "src/main.c", 3, 12)
			t0 := time.Now()
			r := gotoSend(t, svc, ioc, map[string]any{"id": "q", "op": "definition", "open": false, "timeout_ms": 3000})
			wall := time.Since(t0)
			if r["ok"] != true || r["status"] != tc.status {
				t.Fatalf("%s response = %v", tc.name, r)
			}
			cands := candidateList(t, r)
			foundIndex := false
			for _, c := range cands {
				if c["provider"] == "index" && c["path"] == "src/lsp_target.c" && c["role"] == "definition" {
					foundIndex = true
				}
			}
			if !foundIndex || len(cands) == 0 || cands[0]["provider"] != "index" {
				t.Fatalf("%s fallback candidates = %v", tc.name, cands)
			}
			provs := lspTestProviders(t, r)
			if provs["lsp"]["state"] != tc.lspState || provs["lsp"]["reason"] != tc.lspReason {
				t.Fatalf("%s lsp provider = %v", tc.name, provs["lsp"])
			}
			if provs["index"]["state"] != "used" {
				t.Fatalf("%s index provider = %v", tc.name, provs["index"])
			}
			if wall > 2500*time.Millisecond {
				t.Fatalf("%s fallback exceeded deadline: %v", tc.name, wall)
			}
			if svc.seq != 1 {
				t.Fatalf("%s fallback query bumped seq: %d", tc.name, svc.seq)
			}
			svc.closeAsync()
			if pid := lspTestPIDFromFile(pidFile); pid > 0 && !lspTestWaitPidGone(pid, 2*time.Second) {
				t.Fatalf("%s mock process %d still alive", tc.name, pid)
			}
		})
	}
}

func TestLSPWholeQueryTimeoutAndCancel(t *testing.T) {
	node := lspTestNode(t)
	mock := lspTestMockPath(t)
	work := lspTestWork(t)
	pidFile := filepath.Join(t.TempDir(), "lsp.pid")
	opts := lspTestOptions(node, mock, "hang", "--hang-stage", "request", "--pid-file", pidFile)
	// Raise server request timeout so the whole-query deadline is what fires.
	lspObj := opts["symbols.lsp"].(map[string]any)
	srv := lspObj["servers"].([]any)[0].(map[string]any)
	srv["request_timeout_ms"] = json.Number("5000")
	svc, ioc := lspTestService(t, work, "command", "stdio", "", opts)
	svc.symbolLoop = true
	svc.tagCache = newTagIndexCache()
	symbolTestOpen(t, svc, ioc, "src/main.c", 3, 12)
	seq := svc.seq
	// Whole-query timeout at deadline: timeout_ms=80 < init? init timeout 150 -> init succeeds? set init timeout 5000 so init completes then request hangs; timeout_ms=80 may expire during init -> timed_out either way.
	srv["init_timeout_ms"] = json.Number("5000")
	r := symbolSendAsync(t, svc, ioc, map[string]any{"id": "tmo", "op": "definition", "timeout_ms": 120, "open": true})
	if r["ok"] != true || r["status"] != "timed_out" || r["timed_out"] != true || r["opened"] != false {
		t.Fatalf("whole-query timeout response = %v", r)
	}
	provs := lspTestProviders(t, r)
	if provs["lsp"]["state"] != "timed_out" || provs["lsp"]["reason"] != "provider_timeout" {
		t.Fatalf("whole-query timeout lsp provider = %v", provs["lsp"])
	}
	if svc.seq != seq {
		t.Fatalf("timed_out query bumped seq")
	}
	if pid := lspTestPIDFromFile(pidFile); pid > 0 && !lspTestWaitPidGone(pid, 2*time.Second) {
		t.Fatalf("timed-out mock process %d still alive", pid)
	}

	// Cancel during a hanging request: one cancelled response, no fallback, no seq bump.
	_ = os.Remove(pidFile)
	svc2, ioc2 := lspTestService(t, work, "command", "stdio", "", opts)
	svc2.symbolLoop = true
	svc2.tagCache = newTagIndexCache()
	symbolTestOpen(t, svc2, ioc2, "src/main.c", 3, 12)
	seq2 := svc2.seq
	symbolSendRaw(t, svc2, map[string]any{"id": "q-cancel", "op": "definition", "timeout_ms": 5000, "open": true})
	// Wait until the job is registered, then cancel.
	deadline := time.Now().Add(2 * time.Second)
	for len(svc2.symbolJobs) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel := gotoSend(t, svc2, ioc2, map[string]any{"id": "cancel", "op": "symbol-cancel", "request_id": "q-cancel"})
	if cancel["ok"] != true || cancel["cancelled"] != true {
		t.Fatalf("symbol-cancel = %v", cancel)
	}
	ev := drainSymbolEvent(t, svc2, 5*time.Second)
	svc2.handleSymbolEvent(ev)
	resp := ioc2.lastResponse(t)
	if resp["id"] != "q-cancel" || resp["ok"] != true || resp["status"] != "cancelled" ||
		resp["cancelled"] != true || resp["opened"] != false || resp["selected"] != nil {
		t.Fatalf("cancelled LSP query response = %v", resp)
	}
	if len(candidateList(t, resp)) != 0 {
		t.Fatalf("cancelled response has candidates")
	}
	provs = lspTestProviders(t, resp)
	if provs["lsp"]["state"] != "cancelled" || provs["lsp"]["reason"] != "query_cancelled" {
		t.Fatalf("cancelled lsp provider = %v", provs["lsp"])
	}
	if svc2.seq != seq2 {
		t.Fatalf("cancelled query bumped seq")
	}
}

func TestLSPSocketAuthorizationDefaultDenyAndHostToken(t *testing.T) {
	node := lspTestNode(t)
	mock := lspTestMockPath(t)
	work := lspTestWork(t)
	pidFile := filepath.Join(t.TempDir(), "lsp.pid")
	opts := lspTestOptions(node, mock, "ok", "--pid-file", pidFile)

	// Agent/container socket connection without host_token: default-deny,
	// no symbol-lsp capability, denied provider status, and NO spawn.
	agent, ioc := lspTestServiceAuth(t, work, "edit", "socket", "host-secret", false, opts)
	h := ioc.lastResponse(t)
	caps, _ := h["capabilities"].([]any)
	for _, c := range caps {
		if c == "symbol-lsp" {
			t.Fatalf("agent hello advertised symbol-lsp: %v", h["capabilities"])
		}
	}
	r := gotoSend(t, agent, ioc, map[string]any{
		"id": "agent-def", "op": "definition", "symbol": "lsp_target", "path": "src/main.c", "timeout_ms": 2000,
	})
	if r["ok"] != true {
		t.Fatalf("agent definition failed: %v", r)
	}
	cands := candidateList(t, r)
	if len(cands) == 0 || cands[0]["provider"] != "index" {
		t.Fatalf("agent query saw lsp candidates: %v", cands)
	}
	provs := lspTestProviders(t, r)
	if provs["lsp"]["state"] != "denied" || provs["lsp"]["reason"] != "not_host_authorized" {
		t.Fatalf("agent lsp provider = %v", provs["lsp"])
	}
	if _, err := os.Stat(pidFile); err == nil {
		t.Fatalf("agent query spawned configured server")
	}

	// Host-window socket connection with the host token is authorized.
	host, hioc := lspTestServiceAuth(t, work, "command", "socket", "host-secret", true, opts)
	hh := hioc.lastResponse(t)
	hcaps, _ := hh["capabilities"].([]any)
	foundLSP := false
	for _, c := range hcaps {
		if c == "symbol-lsp" {
			foundLSP = true
		}
	}
	if !foundLSP {
		t.Fatalf("host socket hello missing symbol-lsp: %v", hh["capabilities"])
	}
	r = gotoSend(t, host, hioc, map[string]any{
		"id": "host-def", "op": "definition", "symbol": "lsp_target", "path": "src/main.c", "timeout_ms": 2000,
	})
	provs = lspTestProviders(t, r)
	if provs["lsp"]["state"] != "used" || provs["lsp"]["reason"] != "ok" {
		t.Fatalf("host socket lsp provider = %v", provs["lsp"])
	}
	cands = candidateList(t, r)
	if len(cands) == 0 || cands[0]["provider"] != "lsp" {
		t.Fatalf("host socket lsp candidates = %v", cands)
	}
	pid := lspTestPIDFromFile(pidFile)
	if pid <= 0 {
		t.Fatalf("host query did not spawn mock server")
	}
	host.closeAsync()
	if !lspTestWaitPidGone(pid, 3*time.Second) {
		t.Fatalf("mock process %d still alive after closeAsync", pid)
	}

	// Read-only stdio: op denied; no symbol-lsp capability.
	ro, rioc := lspTestService(t, work, "read-only", "stdio", "", opts)
	rh := rioc.lastResponse(t)
	rcaps, _ := rh["capabilities"].([]any)
	for _, c := range rcaps {
		if c == "symbol-lsp" {
			t.Fatalf("read-only hello advertised symbol-lsp")
		}
	}
	rr := gotoSend(t, ro, rioc, map[string]any{"id": "ro", "op": "definition", "symbol": "lsp_target"})
	if rr["ok"] != false || rr["code"] != "capability_denied" {
		t.Fatalf("read-only symbol op = %v", rr)
	}
}

func TestLSPProviderOrderDisableAndNoSpawn(t *testing.T) {
	node := lspTestNode(t)
	mock := lspTestMockPath(t)
	work := lspTestWork(t)
	pidFile := filepath.Join(t.TempDir(), "lsp.pid")
	base := lspTestOptions(node, mock, "ok", "--pid-file", pidFile)

	// Tier disabled via providers config: no spawn, lsp unavailable/disabled.
	disabledTier := map[string]any{
		"symbols.lsp":       base["symbols.lsp"],
		"symbols.providers": []any{"index", "tags", "fallback"},
	}
	svc, ioc := lspTestService(t, work, "command", "stdio", "", disabledTier)
	r := gotoSend(t, svc, ioc, map[string]any{"id": "dis", "op": "definition", "symbol": "lsp_target", "path": "src/main.c"})
	provs := lspTestProviders(t, r)
	if provs["lsp"]["state"] != "unavailable" || provs["lsp"]["reason"] != "disabled" {
		t.Fatalf("disabled tier lsp = %v", provs["lsp"])
	}
	if provs["index"]["state"] != "used" {
		t.Fatalf("disabled tier index = %v", provs["index"])
	}
	if _, err := os.Stat(pidFile); err == nil {
		t.Fatalf("disabled LSP tier spawned server")
	}

	// enabled:false: no spawn, unavailable/disabled.
	disabledCfg := map[string]any{"symbols.lsp": map[string]any{
		"enabled": false, "servers": base["symbols.lsp"].(map[string]any)["servers"],
	}}
	svc2, ioc2 := lspTestService(t, work, "command", "stdio", "", disabledCfg)
	r = gotoSend(t, svc2, ioc2, map[string]any{"id": "dis2", "op": "definition", "symbol": "lsp_target", "path": "src/main.c"})
	provs = lspTestProviders(t, r)
	if provs["lsp"]["state"] != "unavailable" || provs["lsp"]["reason"] != "disabled" {
		t.Fatalf("disabled config lsp = %v", provs["lsp"])
	}
	if _, err := os.Stat(pidFile); err == nil {
		t.Fatalf("disabled config spawned server")
	}

	// Unknown/relative command config ignored -> not_configured, no spawn.
	badCfg := map[string]any{"symbols.lsp": map[string]any{
		"enabled": true,
		"servers": []any{
			map[string]any{"id": "bad", "languages": []any{"c"}, "command": "clangd"},
		},
	}}
	svc3, ioc3 := lspTestService(t, work, "command", "stdio", "", badCfg)
	r = gotoSend(t, svc3, ioc3, map[string]any{"id": "bad", "op": "definition", "symbol": "lsp_target", "path": "src/main.c"})
	provs = lspTestProviders(t, r)
	if provs["lsp"]["state"] != "unavailable" || provs["lsp"]["reason"] != "not_configured" {
		t.Fatalf("invalid command config lsp = %v", provs["lsp"])
	}
	if provs["index"]["state"] != "used" {
		t.Fatalf("invalid command fallback index = %v", provs["index"])
	}
}
