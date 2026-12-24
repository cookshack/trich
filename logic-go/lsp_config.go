package logic

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

/* ------------------------------------------------------------------------- */
/* Todo 069: opt-in LSP provider configuration (profile option layers) */

const (
	lspDefaultInitTimeoutMs    = 5000
	lspMinInitTimeoutMs        = 1
	lspMaxInitTimeoutMs        = 15000
	lspDefaultRequestTimeoutMs = 2000
	lspMinRequestTimeoutMs     = 1
	lspMaxRequestTimeoutMs     = 10000
	lspDefaultIdleStopMs       = 60000
	lspMinIdleStopMs           = 1000
	lspMaxIdleStopMs           = 24 * 60 * 60 * 1000
	lspMaxProcessesDefault     = 4
	lspMaxProcessesCap         = 4
	lspMaxRestartsPerMinute    = 2
	lspDefaultMaxRSSBytes      = int64(512 << 20)
	lspMinMaxRSSBytes          = int64(1)
	lspMaxServers              = 16
	lspMaxArgs                 = 32
	lspMaxArgBytes             = 4096
	lspMaxEnvEntries           = 32
	lspMaxEnvValueBytes        = 4096
	lspBackoffMs               = 250
	lspMaxMessageBytes         = 4 << 20
	lspMaxHeaderBytes          = 64 << 10
	lspMaxResultItems          = 512
	lspMaxScopeReadBytes       = 16 << 20
)

// lspServerConfig is one explicitly configured, host-allowlisted language
// server. IDs are safe tokens used in provider_detail ("lsp:<id>"); commands
// are absolute executable paths (never shell-interpolated; no implicit PATH
// discovery); args are passed as separate argv entries.
type lspServerConfig struct {
	ID               string
	Languages        map[string]bool
	Command          string
	Args             []string
	Roots            []string
	Env              map[string]string
	InitTimeoutMs    int
	RequestTimeoutMs int
	IdleStopMs       int
	MaxRSSBytes      int64
}

type lspConfig struct {
	Present          bool
	Enabled          bool
	CacheEnabled     bool
	Servers          []lspServerConfig
	Providers        []string
	ProvidersSet     bool
	InitTimeoutMs    int
	RequestTimeoutMs int
	IdleStopMs       int
	MaxProcesses     int
	MaxRSSBytes      int64
}

func defaultLSPConfig() *lspConfig {
	return &lspConfig{
		Providers:        []string{"lsp", "index", "tags", "fallback"},
		CacheEnabled:     true,
		InitTimeoutMs:    lspDefaultInitTimeoutMs,
		RequestTimeoutMs: lspDefaultRequestTimeoutMs,
		IdleStopMs:       lspDefaultIdleStopMs,
		MaxProcesses:     lspMaxProcessesDefault,
		MaxRSSBytes:      lspDefaultMaxRSSBytes,
	}
}

func (c *lspConfig) tierEnabled(id string) bool {
	if c == nil {
		return true
	}
	if !c.ProvidersSet {
		return true
	}
	for _, p := range c.Providers {
		if p == id {
			return true
		}
	}
	return false
}

func lspNumber(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, true
		}
		if f, err := x.Float64(); err == nil && f == float64(int64(f)) {
			return int64(f), true
		}
	case float64:
		if x == float64(int64(x)) {
			return int64(x), true
		}
	case float32:
		if float64(x) == float64(int64(x)) {
			return int64(x), true
		}
	case int:
		return int64(x), true
	case int64:
		return x, true
	case int32:
		return int64(x), true
	}
	return 0, false
}

func lspIntInRange(v any, def, min, max int) int {
	n, ok := lspNumber(v)
	if !ok || n < int64(min) || n > int64(max) {
		return def
	}
	return int(n)
}

func lspNormalizeLanguage(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "c", "h", "c-lang":
		return "c", true
	case "go", "golang":
		return "go", true
	case "js", "javascript", "ts", "typescript", "jsx", "tsx":
		return "js", true
	case "py", "python", "python3":
		return "python", true
	}
	return "", false
}

func lspSafeServerID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !alnum {
				return false
			}
			continue
		}
		if !alnum && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func lspSecretEnvName(name string) bool {
	up := strings.ToUpper(name)
	for _, bad := range []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "API_KEY", "APIKEY", "PRIVATE_KEY"} {
		if strings.Contains(up, bad) {
			return true
		}
	}
	return false
}

func lspEnvNameValid(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		alpha := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
		digit := c >= '0' && c <= '9'
		if i == 0 {
			if !alpha {
				return false
			}
			continue
		}
		if !alpha && !digit {
			return false
		}
	}
	return true
}

func lspValidCommand(cmd string) bool {
	if cmd == "" || len(cmd) > 4096 || servicePathHasControl(cmd) {
		return false
	}
	if !filepath.IsAbs(cmd) {
		return false
	}
	// No shell interpolation/concatenation; argv is exec'd directly.
	if strings.ContainsAny(cmd, "`$;|&<>") {
		return false
	}
	if filepath.Clean(cmd) != cmd {
		return false
	}
	return true
}

func lspParseStringList(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		if s, ok := v.(string); ok {
			return []string{s}, true
		}
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			continue
		}
		out = append(out, s)
	}
	return out, true
}

func lspParseServerConfig(raw any, defaults *lspConfig) (lspServerConfig, bool) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return lspServerConfig{}, false
	}
	id, _ := obj["id"].(string)
	if !lspSafeServerID(id) {
		return lspServerConfig{}, false
	}
	srv := lspServerConfig{
		ID:               id,
		Languages:        map[string]bool{},
		InitTimeoutMs:    defaults.InitTimeoutMs,
		RequestTimeoutMs: defaults.RequestTimeoutMs,
		IdleStopMs:       defaults.IdleStopMs,
		MaxRSSBytes:      defaults.MaxRSSBytes,
	}
	langVal, hasLang := obj["languages"]
	if !hasLang {
		langVal, hasLang = obj["language"]
	}
	if !hasLang {
		return lspServerConfig{}, false
	}
	langs, ok := lspParseStringList(langVal)
	if !ok {
		return lspServerConfig{}, false
	}
	for _, l := range langs {
		if norm, ok := lspNormalizeLanguage(l); ok {
			srv.Languages[norm] = true
		}
	}
	if len(srv.Languages) == 0 {
		return lspServerConfig{}, false
	}
	cmd, _ := obj["command"].(string)
	if !lspValidCommand(cmd) {
		return lspServerConfig{}, false
	}
	srv.Command = cmd
	if argsVal, present := obj["args"]; present && argsVal != nil {
		args, ok := argsVal.([]any)
		if !ok || len(args) > lspMaxArgs {
			return lspServerConfig{}, false
		}
		for _, a := range args {
			s, ok := a.(string)
			if !ok || len(s) > lspMaxArgBytes || servicePathHasControl(s) {
				return lspServerConfig{}, false
			}
			srv.Args = append(srv.Args, s)
		}
	}
	if rootsVal, present := obj["roots"]; present && rootsVal != nil {
		roots, ok := lspParseStringList(rootsVal)
		if !ok {
			return lspServerConfig{}, false
		}
		validRoots := 0
		for _, r := range roots {
			r = strings.TrimSpace(r)
			if r == "" || len(r) > 4096 || servicePathHasControl(r) {
				continue
			}
			srv.Roots = append(srv.Roots, r)
			validRoots++
		}
		if len(roots) > 0 && validRoots == 0 {
			return lspServerConfig{}, false
		}
	}
	if envVal, present := obj["env"]; present && envVal != nil {
		envObj, ok := envVal.(map[string]any)
		if !ok {
			return lspServerConfig{}, false
		}
		srv.Env = map[string]string{}
		count := 0
		for k, v := range envObj {
			if count >= lspMaxEnvEntries {
				break
			}
			if !lspEnvNameValid(k) || lspSecretEnvName(k) {
				continue
			}
			s, ok := v.(string)
			if !ok || len(s) > lspMaxEnvValueBytes || strings.ContainsRune(s, 0) {
				continue
			}
			srv.Env[k] = s
			count++
		}
	}
	if v, present := obj["init_timeout_ms"]; present {
		srv.InitTimeoutMs = lspIntInRange(v, srv.InitTimeoutMs, lspMinInitTimeoutMs, lspMaxInitTimeoutMs)
	}
	if v, present := obj["request_timeout_ms"]; present {
		srv.RequestTimeoutMs = lspIntInRange(v, srv.RequestTimeoutMs, lspMinRequestTimeoutMs, lspMaxRequestTimeoutMs)
	}
	if v, present := obj["idle_stop_ms"]; present {
		srv.IdleStopMs = lspIntInRange(v, srv.IdleStopMs, lspMinIdleStopMs, lspMaxIdleStopMs)
	}
	if v, present := obj["max_rss_bytes"]; present {
		if n, ok := lspNumber(v); ok && n >= lspMinMaxRSSBytes && n <= lspDefaultMaxRSSBytes*16 {
			srv.MaxRSSBytes = n
		}
	}
	return srv, true
}

func lspParseProviderOrder(opts map[string]any) ([]string, bool) {
	for _, key := range []string{"symbols.providers", "symbols.order"} {
		v, ok := opts[key]
		if !ok || v == nil {
			continue
		}
		list, ok := lspParseStringList(v)
		if !ok {
			continue
		}
		seen := map[string]bool{}
		valid := 0
		for _, raw := range list {
			id := strings.ToLower(strings.TrimSpace(raw))
			if _, known := symbolProviderTiers[id]; !known {
				continue
			}
			seen[id] = true
			valid++
		}
		if valid == 0 && len(list) > 0 {
			continue
		}
		// Normative relative order is fixed (lsp > index > tags > fallback);
		// the configured list only enables/disables tiers.
		out := make([]string, 0, 4)
		for _, id := range []string{"lsp", "index", "tags", "fallback"} {
			if seen[id] {
				out = append(out, id)
			}
		}
		return out, true
	}
	return nil, false
}

// parseLSPConfig reads the opt-in LSP/provider configuration from profile
// options. Absent configuration preserves existing behavior (no process, no
// spawn, lsp provider unavailable/not_configured).
func parseLSPConfig(pc *ProfileConfig) *lspConfig {
	cfg := defaultLSPConfig()
	if pc == nil || len(pc.Options) == 0 {
		return cfg
	}
	opts := pc.Options
	present := false
	for k := range opts {
		if k == "symbols.lsp" || strings.HasPrefix(k, "symbols.lsp.") {
			present = true
			break
		}
	}
	if order, ok := lspParseProviderOrder(opts); ok {
		cfg.ProvidersSet = true
		cfg.Providers = order
	}
	// Cache disable is an additive profile option (never read/written when
	// false; in-memory index only). Flat form overrides the object form.
	if v, ok := opts["symbols.cache.enabled"]; ok {
		if b, isBool := v.(bool); isBool {
			cfg.CacheEnabled = b
		}
	} else if objC, ok := opts["symbols.cache"].(map[string]any); ok {
		if v, ok := objC["enabled"]; ok {
			if b, isBool := v.(bool); isBool {
				cfg.CacheEnabled = b
			}
		}
	}
	if !present {
		return cfg
	}
	cfg.Present = true
	obj, _ := opts["symbols.lsp"].(map[string]any)
	get := func(key string) (any, bool) {
		if v, ok := opts["symbols.lsp."+key]; ok {
			return v, true
		}
		if obj != nil {
			if v, ok := obj[key]; ok {
				return v, true
			}
		}
		return nil, false
	}
	if v, ok := get("enabled"); ok {
		if b, isBool := v.(bool); isBool {
			cfg.Enabled = b
		}
	}
	if v, ok := get("init_timeout_ms"); ok {
		cfg.InitTimeoutMs = lspIntInRange(v, cfg.InitTimeoutMs, lspMinInitTimeoutMs, lspMaxInitTimeoutMs)
	}
	if v, ok := get("request_timeout_ms"); ok {
		cfg.RequestTimeoutMs = lspIntInRange(v, cfg.RequestTimeoutMs, lspMinRequestTimeoutMs, lspMaxRequestTimeoutMs)
	}
	if v, ok := get("idle_stop_ms"); ok {
		cfg.IdleStopMs = lspIntInRange(v, cfg.IdleStopMs, lspMinIdleStopMs, lspMaxIdleStopMs)
	}
	if v, ok := get("max_processes"); ok {
		cfg.MaxProcesses = lspIntInRange(v, cfg.MaxProcesses, 1, lspMaxProcessesCap)
	}
	if v, ok := get("max_rss_bytes"); ok {
		if n, ok := lspNumber(v); ok && n >= lspMinMaxRSSBytes && n <= lspDefaultMaxRSSBytes*16 {
			cfg.MaxRSSBytes = n
		}
	}
	if v, ok := get("servers"); ok && v != nil {
		rawServers, ok := v.([]any)
		if ok {
			seenIDs := map[string]bool{}
			for _, raw := range rawServers {
				if len(cfg.Servers) >= lspMaxServers {
					break
				}
				srv, ok := lspParseServerConfig(raw, cfg)
				if !ok || seenIDs[srv.ID] {
					continue
				}
				seenIDs[srv.ID] = true
				cfg.Servers = append(cfg.Servers, srv)
			}
		}
	}
	return cfg
}

func profileConfigHasSymbolOptions(pc *ProfileConfig) bool {
	if pc == nil {
		return false
	}
	for k := range pc.Options {
		if k == "symbols.lsp" || strings.HasPrefix(k, "symbols.lsp.") ||
			k == "symbols.providers" || k == "symbols.order" ||
			k == "symbols.cache" || strings.HasPrefix(k, "symbols.cache.") {
			return true
		}
	}
	return false
}

func lspServerLanguageMatches(srv *lspServerConfig, lang string) bool {
	if srv == nil {
		return false
	}
	if lang == "" {
		// Explicit-symbol / workspace-symbol queries without a known language
		// may consult any allowlisted server for its configured roots.
		return true
	}
	return srv.Languages[lang]
}

func lspRootSelectorMatches(sel string, root symbolRoot) bool {
	if sel == "" {
		return false
	}
	if sel == root.ID || sel == root.Alias || sel == root.Abs || sel == root.Canon {
		return true
	}
	if filepath.IsAbs(sel) {
		clean := filepath.Clean(sel)
		return clean == root.Abs || clean == root.Canon
	}
	return false
}

func lspServerAllowedRoots(srv *lspServerConfig, roots []symbolRoot) []symbolRoot {
	if srv == nil || len(srv.Roots) == 0 {
		return append([]symbolRoot(nil), roots...)
	}
	out := make([]symbolRoot, 0, len(roots))
	for _, r := range roots {
		matched := false
		for _, sel := range srv.Roots {
			if lspRootSelectorMatches(sel, r) {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, r)
		}
	}
	return out
}

/* ------------------------------------------------------------------------- */
/* Per-context service hooks (lazy config parse, manager creation, cleanup) */

func (s *contextService) symbolLSPConfigCached() *lspConfig {
	if s == nil {
		return defaultLSPConfig()
	}
	s.lspMu.Lock()
	defer s.lspMu.Unlock()
	if s.lspCfg == nil {
		var pc *ProfileConfig
		if s.profileConfig != nil {
			pc = s.profileConfig
		}
		s.lspCfg = parseLSPConfig(pc)
	}
	return s.lspCfg
}

func (s *contextService) symbolLSPAdvertised() bool {
	if s == nil || s.profileConfig == nil || !profileConfigHasSymbolOptions(s.profileConfig) {
		return false
	}
	cfg := s.symbolLSPConfigCached()
	return cfg != nil && cfg.Present && cfg.Enabled && len(cfg.Servers) > 0 && cfg.tierEnabled("lsp")
}

func (s *contextService) ensureSymbolLSPManager(cfg *lspConfig) *lspManager {
	if s == nil || cfg == nil || !cfg.Present || !cfg.Enabled || len(cfg.Servers) == 0 || !cfg.tierEnabled("lsp") {
		return nil
	}
	s.lspMu.Lock()
	defer s.lspMu.Unlock()
	if s.lspMgr == nil {
		s.lspMgr = newLSPManager(cfg)
	}
	return s.lspMgr
}

func (s *contextService) currentSymbolLSPManager(cfg *lspConfig) *lspManager {
	if s == nil || cfg == nil || !cfg.Present || !cfg.Enabled || len(cfg.Servers) == 0 || !cfg.tierEnabled("lsp") {
		return nil
	}
	s.lspMu.Lock()
	mgr := s.lspMgr
	s.lspMu.Unlock()
	if mgr == nil {
		return s.ensureSymbolLSPManager(cfg)
	}
	return mgr
}

func (s *contextService) currentLSPAuthorized() bool {
	return s != nil && s.cur != nil && s.cur.symbolLspGranted
}

func (s *contextService) closeSymbolLSP() {
	if s == nil {
		return
	}
	s.lspMu.Lock()
	mgr := s.lspMgr
	s.lspMgr = nil
	s.lspMu.Unlock()
	if mgr != nil {
		mgr.close()
	}
}

func (s *contextService) symbolLSPLifecycleStatus() map[string]any {
	out := map[string]any{"configured": false, "enabled": false, "servers": 0, "processes": 0}
	if s == nil || s.profileConfig == nil || !profileConfigHasSymbolOptions(s.profileConfig) {
		return out
	}
	cfg := s.symbolLSPConfigCached()
	out["configured"] = cfg != nil && cfg.Present
	out["enabled"] = cfg != nil && cfg.Present && cfg.Enabled && cfg.tierEnabled("lsp") && len(cfg.Servers) > 0
	if cfg != nil {
		out["servers"] = len(cfg.Servers)
	}
	s.lspMu.Lock()
	mgr := s.lspMgr
	s.lspMu.Unlock()
	if mgr != nil {
		out["processes"] = mgr.liveCount()
	}
	return out
}
