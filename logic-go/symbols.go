package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Layered symbol provider contract (todo 065/066) */

const (
	symbolMaxQueryBytes    = 256
	symbolDefaultLimit     = 50
	symbolMaxLimit         = 200
	symbolDefaultTimeoutMs = 5000
	symbolMaxTimeoutMs     = 30000
	symbolMaxConcurrent    = 4
	symbolMaxTagBytes      = 8 << 20
	symbolMaxTagEntries    = 200000
	symbolMaxSourceBytes   = 4 << 20
	symbolMaxCandidateName = 256
	symbolMaxScopeBytes    = 256
)

var symbolProviderTiers = map[string]int{
	"lsp": 0, "index": 1, "tags": 2, "fallback": 3,
}

var symbolKindAllowlist = map[string]bool{
	"function": true, "method": true, "macro": true, "type": true,
	"struct": true, "union": true, "enum": true, "class": true,
	"interface": true, "typedef": true, "variable": true, "constant": true,
	"field": true, "property": true, "member": true, "parameter": true,
	"module": true, "package": true, "namespace": true, "label": true,
	"unknown": true,
}

func normalizeSymbolKind(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	if k == "" {
		return "unknown"
	}
	switch k {
	case "func", "fn", "def", "function", "subroutine", "procedure":
		return "function"
	case "method", "meth":
		return "method"
	case "macro", "define", "d":
		return "macro"
	case "struct", "s":
		return "struct"
	case "union", "u":
		return "union"
	case "enum", "g", "e":
		return "enum"
	case "class", "c":
		return "class"
	case "interface", "i":
		return "interface"
	case "typedef", "t":
		return "typedef"
	case "var", "variable", "v", "global", "local":
		return "variable"
	case "const", "constant", "k":
		return "constant"
	case "field", "member", "m":
		return "field"
	case "property", "prop", "p":
		return "property"
	case "parameter", "arg", "argument":
		return "parameter"
	case "module", "package", "pkg":
		return "package"
	case "namespace", "ns":
		return "namespace"
	case "label", "l":
		return "label"
	case "type", "y":
		return "type"
	}
	if symbolKindAllowlist[k] {
		return k
	}
	return "unknown"
}

func safeSymbolText(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if r == 0 || r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		if b.Len()+utf8.RuneLen(r) > max {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// SymbolCandidate is the normative §2.1 candidate shape.
type SymbolCandidate struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Kind           string   `json:"kind"`
	Role           string   `json:"role"`
	Scope          string   `json:"scope"`
	ScopeKind      string   `json:"scope_kind"`
	RootID         string   `json:"root_id"`
	RootPath       string   `json:"root_path"`
	Path           string   `json:"path"`
	RootRelPath    string   `json:"root_rel_path"`
	Line           int      `json:"line"`
	Col            int      `json:"col"`
	EndLine        int      `json:"end_line,omitempty"`
	EndCol         int      `json:"end_col,omitempty"`
	Provider       string   `json:"provider"`
	ProviderDetail string   `json:"provider_detail,omitempty"`
	Confidence     float64  `json:"confidence"`
	Rank           int      `json:"rank"`
	Buffer         bool     `json:"buffer"`
	NativeKind     string   `json:"native_kind,omitempty"`
	AlsoFrom       []string `json:"also_from,omitempty"`

	absPath   string
	canonPath string
	confHund  int
	impMatch  int
	sameFile  int
	scopeRank int
	sameRoot  int
	roleRank  int
	kindRank  int
	proxDepth int
	proxLen   int
}

type ProviderStatus struct {
	ID         string `json:"id"`
	Tier       int    `json:"tier"`
	State      string `json:"state"`
	Reason     string `json:"reason"`
	Candidates int    `json:"candidates"`
	ElapsedMs  *int   `json:"elapsed_ms,omitempty"`
}

type SymbolQuery struct {
	Op                 string
	Word               string
	OriginPath         string
	OriginAbs          string
	OriginRootID       string
	OriginLine         int
	OriginCol          int
	OriginScope        string
	OriginScopeKind    string
	ExpectedKind       string
	OccurrenceKind     string
	IncludeDeclaration bool
	KindFilter         []string
	RootFilter         string
	ScopeFilter        string
	QueryText          string
	PositionQuery      bool
	BufferUnnamed      bool
	Language           string
	Limit              int
}

type SymbolProvider interface {
	ID() string
	Tier() int
	Status(ctx *symbolQueryCtx, q SymbolQuery) ProviderStatus
	Definition(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error)
	References(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error)
	WorkspaceSymbols(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error)
}

type symbolRoot struct {
	ID    string
	Alias string // work-root-relative root alias ("." or "../gvm-libs")
	Abs   string // cleaned absolute root path
	Canon string // symlink-resolved absolute root path
}

type symbolQueryCtx struct {
	workAbs           string
	workCanon         string
	roots             []symbolRoot
	cache             *tagIndexCache
	index             *symbolIndex
	contextID         string
	buffers           []symbolBufferSnapshot
	buffersSet        bool
	deadline          time.Time
	cancel            <-chan struct{}
	stopCh            <-chan struct{}
	indexFilesScanned int
	indexBytesScanned int64
	lspCfg            *lspConfig
	lspMgr            *lspManager
	lspAuthorized     bool
	lspPartial        bool
}

func (c *symbolQueryCtx) tierEnabled(id string) bool {
	if c == nil || c.lspCfg == nil {
		return true
	}
	return c.lspCfg.tierEnabled(id)
}

func (c *symbolQueryCtx) cancelled() bool {
	select {
	case <-c.cancel:
		return true
	default:
	}
	return false
}

func (c *symbolQueryCtx) stopped() bool {
	if c.stopCh == nil {
		return false
	}
	select {
	case <-c.stopCh:
		return true
	default:
	}
	return false
}

func (c *symbolQueryCtx) timedOut() bool {
	return !c.deadline.IsZero() && !time.Now().Before(c.deadline)
}

func pathInsideCanonical(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	if root == "/" {
		return strings.HasPrefix(target, "/")
	}
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+"/")
}

func (s *contextService) activeSymbolRoots() []symbolRoot {
	work := "."
	if s != nil && s.core != nil && s.core.WorkRoot != "" {
		work = s.core.WorkRoot
	}
	workAbs, err := filepath.Abs(work)
	if err != nil {
		workAbs = filepath.Clean(work)
	}
	workAbs = filepath.Clean(workAbs)
	workCanon, ok := resolveCanonicalAllowMissing(workAbs)
	if !ok {
		workCanon = workAbs
	}
	roots := []symbolRoot{{ID: "root-0", Alias: ".", Abs: workAbs, Canon: workCanon}}
	seen := map[string]bool{workCanon: true}
	var extra []symbolRoot
	if s != nil && s.profileConfig != nil {
		for _, raw := range s.profileConfig.Roots {
			norm, ok := normalizeProfileConfigPath(raw)
			if !ok || norm == "/" || len(norm) > 4096 {
				continue
			}
			// Root config validation: a configured root that is itself a
			// symlink (or resolves through a symlink) is rejected with no
			// log/path leak and does not abort other roots.
			if fi, lerr := os.Lstat(norm); lerr != nil || fi.Mode()&os.ModeSymlink != 0 {
				continue
			}
			fi, serr := os.Stat(norm)
			if serr != nil || !fi.IsDir() {
				continue
			}
			if f, oerr := os.Open(norm); oerr != nil {
				continue
			} else {
				_ = f.Close()
			}
			canon, cok := resolveCanonicalAllowMissing(norm)
			if !cok {
				continue
			}
			if seen[canon] || canon == workCanon {
				continue
			}
			seen[canon] = true
			rel, rerr := filepath.Rel(workAbs, norm)
			if rerr != nil {
				rel = norm
			}
			alias := filepath.ToSlash(rel)
			if alias == "" || alias == "." {
				continue
			}
			extra = append(extra, symbolRoot{Alias: alias, Abs: norm, Canon: canon})
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i].Canon < extra[j].Canon })
	for i := range extra {
		extra[i].ID = "root-" + strconv.Itoa(i+1)
		roots = append(roots, extra[i])
	}
	return roots
}

/* ------------------------------------------------------------------------- */
/* Cached parsed tag index (per context; lazy; off the serialized loop) */

type tagSourceCacheEntry struct {
	rootAbs string
	rootID  string
	name    string
	format  string
	dev     uint64
	ino     uint64
	size    int64
	mtimeNs int64
	hash    [32]byte
	entries []gotoTagEntry
	valid   bool
	loaded  time.Time
}

type tagCacheStats struct {
	ColdParses  int64
	WarmHits    int64
	Invalidated int64
	Rehashed    int64
	LastLoadMs  float64
}

type tagIndexCache struct {
	mu      sync.Mutex
	entries map[string]*tagSourceCacheEntry
	stats   tagCacheStats
}

func newTagIndexCache() *tagIndexCache {
	return &tagIndexCache{entries: make(map[string]*tagSourceCacheEntry)}
}

func statIdentity(fi os.FileInfo) (dev, ino uint64, size, mtimeNs int64) {
	size = fi.Size()
	mtimeNs = fi.ModTime().UnixNano()
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		dev = uint64(st.Dev)
		ino = uint64(st.Ino)
	}
	return
}

// load reads (or reuses) the single tag source for root, bounded 8 MiB.
// Callers are worker goroutines; the cache mutex only guards the map/entries.
func (c *tagIndexCache) load(root symbolRoot) (*tagSourceCacheEntry, bool, bool) {
	if c == nil {
		return nil, false, false
	}
	type srcDef struct {
		name   string
		format string
	}
	candidates := []srcDef{
		{name: "TAGS.mjs", format: "mjs"},
		{name: "tags", format: "classic"},
		{name: "TAGS", format: "classic"},
	}
	var chosen srcDef
	var full string
	var fi os.FileInfo
	found := false
	for _, cand := range candidates {
		p := filepath.Join(root.Abs, cand.name)
		st, err := os.Stat(p)
		if err == nil && st.Mode().IsRegular() {
			chosen = cand
			full = p
			fi = st
			found = true
			break
		}
	}
	key := root.ID
	c.mu.Lock()
	defer c.mu.Unlock()
	if !found {
		if ent, ok := c.entries[key]; ok && ent != nil && ent.rootAbs == root.Abs {
			delete(c.entries, key)
		}
		return nil, false, false
	}
	dev, ino, size, mtimeNs := statIdentity(fi)
	if ent := c.entries[key]; ent != nil && ent.rootAbs == root.Abs &&
		ent.name == chosen.name && ent.format == chosen.format &&
		ent.dev == dev && ent.ino == ino && ent.size == size && ent.mtimeNs == mtimeNs {
		c.stats.WarmHits++
		return ent, true, false
	}
	start := time.Now()
	data, err := readPathBounded(full, symbolMaxTagBytes)
	if err != nil {
		c.stats.LastLoadMs = float64(time.Since(start).Microseconds()) / 1000.0
		// Malformed/unreadable tag source: keep no stale entries.
		c.stats.Invalidated++
		ent := &tagSourceCacheEntry{
			rootAbs: root.Abs, rootID: root.ID, name: chosen.name,
			format: chosen.format, dev: dev, ino: ino, size: size,
			mtimeNs: mtimeNs, valid: false, loaded: time.Now(),
		}
		c.entries[key] = ent
		return ent, false, true
	}
	sum := sha256.Sum256(data)
	if ent := c.entries[key]; ent != nil && ent.rootAbs == root.Abs &&
		ent.name == chosen.name && ent.valid && ent.hash == sum {
		ent.dev, ent.ino, ent.size, ent.mtimeNs = dev, ino, size, mtimeNs
		ent.loaded = time.Now()
		c.stats.Rehashed++
		return ent, true, false
	}
	var entries []gotoTagEntry
	if chosen.format == "mjs" {
		entries = parseTagsMjs(data)
	} else {
		entries = parseClassicTags(data)
	}
	if len(entries) > symbolMaxTagEntries {
		entries = entries[:symbolMaxTagEntries]
	}
	c.stats.LastLoadMs = float64(time.Since(start).Microseconds()) / 1000.0
	ent := &tagSourceCacheEntry{
		rootAbs: root.Abs, rootID: root.ID, name: chosen.name,
		format: chosen.format, dev: dev, ino: ino, size: size,
		mtimeNs: mtimeNs, hash: sum, entries: entries, valid: true,
		loaded: time.Now(),
	}
	c.entries[key] = ent
	c.stats.ColdParses++
	if c.stats.ColdParses > 1 && c.stats.WarmHits == 0 {
		c.stats.Invalidated++
	}
	return ent, false, true
}

func (c *tagIndexCache) invalidateRoot(rootID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.entries, rootID)
	c.mu.Unlock()
}

func (c *tagIndexCache) statsSnapshot() tagCacheStats {
	if c == nil {
		return tagCacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

func readPathBounded(full string, max int64) ([]byte, error) {
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if fi.Size() < 0 || fi.Size() > max {
		return nil, errors.New("file too large")
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("file too large")
	}
	return data, nil
}

/* ------------------------------------------------------------------------- */
/* Tags++ provider */

type tagProvider struct{}

var _ SymbolProvider = (*tagProvider)(nil)

func (p *tagProvider) ID() string { return "tags" }
func (p *tagProvider) Tier() int  { return 2 }

func (p *tagProvider) Status(ctx *symbolQueryCtx, q SymbolQuery) ProviderStatus {
	st := ProviderStatus{ID: "tags", Tier: 2, State: "empty", Reason: "no_result"}
	if ctx == nil || ctx.cache == nil {
		st.State, st.Reason = "unavailable", "no_tags"
		return st
	}
	anySource := false
	for _, root := range ctx.roots {
		ent, _, _ := ctx.cache.load(root)
		if ent != nil {
			anySource = true
			if !ent.valid || len(ent.entries) == 0 {
				st.State, st.Reason = "failed", "invalid_tags"
			}
		}
	}
	if !anySource {
		st.State, st.Reason = "unavailable", "no_tags"
	}
	return st
}

func (p *tagProvider) References(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	return nil, nil
}

func (p *tagProvider) WorkspaceSymbols(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	return p.workspaceSymbolsQuery(ctx, q)
}

type tagMatchSet struct {
	candidates  []SymbolCandidate
	matched     bool
	hasSource   bool
	invalid     bool
	pathEscapes bool
	unreadable  bool
	notFound    bool
	timedOut    bool
	cancelled   bool
	partial     bool
}

func tagWordMatches(entries []gotoTagEntry, word string) (exact []gotoTagEntry, fallback []gotoTagEntry) {
	for _, t := range entries {
		if t.Name == word ||
			(t.Scope != "" && (t.Scope+"."+t.Name == word || t.Scope+"::"+t.Name == word)) {
			exact = append(exact, t)
		}
	}
	if len(exact) > 0 {
		return exact, nil
	}
	if strings.Contains(word, ".") {
		parts := strings.Split(word, ".")
		if len(parts) >= 2 {
			first := strings.ToLower(parts[0])
			last := parts[len(parts)-1]
			needle := "/" + first + "."
			for _, t := range entries {
				p := "/" + strings.ToLower(filepath.ToSlash(t.Path))
				if t.Name == last && strings.Contains(p, needle) {
					fallback = append(fallback, t)
				}
			}
			if len(fallback) == 0 {
				for _, t := range entries {
					if t.Name == last && strings.EqualFold(t.Scope, parts[0]) {
						fallback = append(fallback, t)
					}
				}
			}
		}
	}
	return nil, fallback
}

func (p *tagProvider) Definition(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	res := p.definitionDetailed(ctx, q)
	return res.candidates, nil
}

func (p *tagProvider) definitionDetailed(ctx *symbolQueryCtx, q SymbolQuery) tagMatchSet {
	out := tagMatchSet{}
	if ctx == nil || ctx.cache == nil || q.Word == "" {
		return out
	}
	var exactHits []gotoTagEntry
	var fallbackHits []gotoTagEntry
	srcEntries := make([]struct {
		root symbolRoot
		ent  *tagSourceCacheEntry
	}, 0, len(ctx.roots))
	for _, root := range ctx.roots {
		if out.cancelled || out.timedOut {
			break
		}
		if ctx.cancelled() {
			out.cancelled = true
			break
		}
		if ctx.timedOut() {
			out.timedOut = true
			break
		}
		ent, _, _ := ctx.cache.load(root)
		if ent == nil {
			continue
		}
		out.hasSource = true
		if !ent.valid || len(ent.entries) == 0 {
			out.invalid = true
			continue
		}
		srcEntries = append(srcEntries, struct {
			root symbolRoot
			ent  *tagSourceCacheEntry
		}{root, ent})
		ex, fb := tagWordMatches(ent.entries, q.Word)
		exactHits = append(exactHits, ex...)
		fallbackHits = append(fallbackHits, fb...)
	}
	hits := exactHits
	if len(hits) == 0 {
		hits = fallbackHits
	}
	if len(hits) == 0 {
		return out
	}
	out.matched = true
	// Map each hit to its source root (entries came from per-root loop order).
	// Re-walk per root so root identity is exact and deterministic.
	origin := buildOriginContext(ctx, q)
	seen := map[string]bool{}
	for _, se := range srcEntries {
		if out.cancelled || out.timedOut {
			break
		}
		if ctx.cancelled() {
			out.cancelled = true
			break
		}
		if ctx.timedOut() {
			out.timedOut = true
			break
		}
		ex, fb := tagWordMatches(se.ent.entries, q.Word)
		use := ex
		if len(use) == 0 {
			use = fb
		}
		for _, t := range use {
			if ctx.cancelled() {
				out.cancelled = true
				break
			}
			if ctx.timedOut() {
				out.timedOut = true
				break
			}
			cand, code := resolveTagCandidate(ctx, se.root, se.ent.name, t, origin)
			if code != "" {
				switch code {
				case "tag_path_escapes":
					out.pathEscapes = true
				case "tag_unreadable":
					out.unreadable = true
				case "tag_not_found":
					out.notFound = true
				}
				continue
			}
			key := candidateIdentity(cand)
			if seen[key] {
				continue
			}
			seen[key] = true
			out.candidates = append(out.candidates, cand)
		}
	}
	if out.cancelled || out.timedOut {
		out.partial = len(out.candidates) > 0
	}
	rankSymbolCandidates(out.candidates, origin)
	return out
}

/* ------------------------------------------------------------------------- */
/* Origin context, import/include matching, and ranking */

type symbolOrigin struct {
	path           string
	abs            string
	canon          string
	rootID         string
	scope          string
	scopeKind      string
	expectedKind   string
	occurrenceKind string
	imports        map[string]int // canonical target path -> 2 direct / 1 transitive
	importDirect   []string       // direct resolved include/import files
	segments       []string
}

func buildOriginContext(ctx *symbolQueryCtx, q SymbolQuery) symbolOrigin {
	o := symbolOrigin{path: strings.TrimSpace(q.OriginPath), imports: map[string]int{}}
	if o.path == "" {
		return o
	}
	raw := o.path
	if filepath.IsAbs(raw) {
		o.abs = filepath.Clean(raw)
	} else {
		o.abs = filepath.Clean(filepath.Join(ctx.workAbs, filepath.FromSlash(raw)))
	}
	o.canon = o.abs
	if c, ok := resolveCanonicalAllowMissing(o.abs); ok {
		o.canon = c
	}
	o.rootID = originRootID(o.canon, o.abs, ctx.roots)
	if q.OriginRootID != "" {
		o.rootID = q.OriginRootID
	}
	if rel, err := filepath.Rel(ctx.workAbs, o.abs); err == nil {
		o.segments = splitPathSegments(filepath.ToSlash(rel))
	}
	if ctx.index != nil && ctx.index.isActive() {
		resolveIndexOriginImports(ctx, &o)
	} else {
		resolveOriginImports(ctx, &o)
	}
	classifyIndexOrigin(ctx, &o, q)
	return o
}

func originRootID(canon, abs string, roots []symbolRoot) string {
	bestID := "root-0"
	bestLen := -1
	for _, r := range roots {
		if pathInsideCanonical(r.Canon, canon) {
			if len(r.Canon) > bestLen {
				bestLen = len(r.Canon)
				bestID = r.ID
			}
		}
	}
	if bestLen >= 0 {
		return bestID
	}
	bestID = "root-0"
	bestLen = -1
	for _, r := range roots {
		if pathInsideCanonical(r.Abs, abs) {
			if len(r.Abs) > bestLen {
				bestLen = len(r.Abs)
				bestID = r.ID
			}
		}
	}
	return bestID
}

func splitPathSegments(p string) []string {
	p = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(p)), "./")
	if p == "" || p == "." {
		return nil
	}
	return strings.Split(p, "/")
}

type includeSpec struct {
	name   string
	angled bool
}

func parseSourceIncludes(data []byte, goImports bool) []includeSpec {
	var out []includeSpec
	if len(data) > 1<<20 {
		data = data[:1<<20]
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "#") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "#"))
			if strings.HasPrefix(rest, "include") {
				rest = strings.TrimSpace(strings.TrimPrefix(rest, "include"))
				if strings.HasPrefix(rest, "\"") {
					if i := strings.Index(rest[1:], "\""); i >= 0 {
						out = append(out, includeSpec{name: rest[1 : 1+i]})
					}
				} else if strings.HasPrefix(rest, "<") {
					if i := strings.Index(rest[1:], ">"); i >= 0 {
						out = append(out, includeSpec{name: rest[1 : 1+i], angled: true})
					}
				}
			}
			continue
		}
		if goImports && (strings.HasPrefix(line, "import ") || strings.HasPrefix(line, "import(")) {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "import"))
			rest = strings.TrimPrefix(rest, "(")
			if i := strings.Index(rest, "\""); i >= 0 {
				if j := strings.Index(rest[i+1:], "\""); j >= 0 {
					out = append(out, includeSpec{name: rest[i+1 : i+1+j]})
				}
			}
		}
		if goImports && strings.HasPrefix(line, "\"") && strings.HasSuffix(line, "\"") && len(line) > 2 {
			out = append(out, includeSpec{name: line[1 : len(line)-1]})
		}
		if len(out) >= 128 {
			break
		}
	}
	return out
}

func resolveOriginImports(ctx *symbolQueryCtx, o *symbolOrigin) {
	if ctx == nil || o == nil || o.abs == "" {
		return
	}
	data, err := readPathBounded(o.abs, 1<<20)
	if err != nil {
		return
	}
	ext := strings.ToLower(filepath.Ext(o.abs))
	isGo := ext == ".go"
	specs := parseSourceIncludes(data, isGo)
	originRoot := findRootByID(ctx.roots, o.rootID)
	order := rootSearchOrder(ctx.roots, o.rootID)
	direct := make([]string, 0)
	resolve := func(spec includeSpec) []string {
		var cands []string
		originDir := filepath.Dir(o.abs)
		if !spec.angled && !isGo {
			cands = append(cands, filepath.Join(originDir, filepath.FromSlash(spec.name)))
		}
		if isGo {
			for _, r := range order {
				mod := readGoModulePath(r.Abs)
				if mod != "" && (spec.name == mod || strings.HasPrefix(spec.name, mod+"/")) {
					rel := strings.TrimPrefix(strings.TrimPrefix(spec.name, mod), "/")
					if rel == "" {
						cands = append(cands, r.Abs)
					} else {
						cands = append(cands, filepath.Join(r.Abs, filepath.FromSlash(rel)))
					}
				}
			}
		} else {
			if originRoot != nil {
				cands = append(cands, filepath.Join(originRoot.Abs, "include", filepath.FromSlash(spec.name)))
				cands = append(cands, filepath.Join(originRoot.Abs, filepath.FromSlash(spec.name)))
			}
			for _, r := range order {
				if originRoot != nil && r.ID == originRoot.ID {
					continue
				}
				cands = append(cands, filepath.Join(r.Abs, "include", filepath.FromSlash(spec.name)))
				cands = append(cands, filepath.Join(r.Abs, filepath.FromSlash(spec.name)))
			}
		}
		var resolved []string
		for _, c := range cands {
			c = filepath.Clean(c)
			if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
				canon := c
				if cc, ok := resolveCanonicalAllowMissing(c); ok {
					canon = cc
				}
				resolved = append(resolved, canon)
				if len(resolved) >= 4 {
					break
				}
			} else if isGo {
				// Go packages import directories; record directory prefixes too.
				if dirfi, derr := os.Stat(c); derr == nil && dirfi.IsDir() {
					canon := c
					if cc, ok := resolveCanonicalAllowMissing(c); ok {
						canon = cc
					}
					resolved = append(resolved, canon+"/")
					if len(resolved) >= 4 {
						break
					}
				}
			}
		}
		return resolved
	}
	for _, sp := range specs {
		for _, target := range resolve(sp) {
			if _, ok := o.imports[target]; !ok {
				o.imports[target] = 2
			}
			direct = append(direct, target)
		}
	}
	o.importDirect = append(o.importDirect, direct...)
	// One-level transitive includes from direct resolved headers.
	for _, t := range direct {
		if len(o.imports) > 256 {
			break
		}
		p := strings.TrimSuffix(t, "/")
		data, err := readPathBounded(p, 256<<10)
		if err != nil {
			continue
		}
		depth := &symbolOrigin{abs: p}
		_ = depth
		for _, sp := range parseSourceIncludes(data, false) {
			base := filepath.Dir(p)
			cands := []string{filepath.Join(base, filepath.FromSlash(sp.name))}
			for _, r := range rootSearchOrder(ctx.roots, originRootID(base, base, ctx.roots)) {
				cands = append(cands, filepath.Join(r.Abs, "include", filepath.FromSlash(sp.name)))
				cands = append(cands, filepath.Join(r.Abs, filepath.FromSlash(sp.name)))
			}
			for _, c := range cands {
				c = filepath.Clean(c)
				if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
					canon := c
					if cc, ok := resolveCanonicalAllowMissing(c); ok {
						canon = cc
					}
					if _, ok := o.imports[canon]; !ok {
						o.imports[canon] = 1
					}
					break
				}
			}
		}
	}
}

func findRootByID(roots []symbolRoot, id string) *symbolRoot {
	for i := range roots {
		if roots[i].ID == id {
			return &roots[i]
		}
	}
	return nil
}

func rootSearchOrder(roots []symbolRoot, originID string) []symbolRoot {
	out := make([]symbolRoot, 0, len(roots))
	for _, r := range roots {
		if r.ID == originID {
			out = append(out, r)
		}
	}
	for _, r := range roots {
		if r.ID == "root-0" && r.ID != originID {
			out = append(out, r)
		}
	}
	for _, r := range roots {
		if r.ID != originID && r.ID != "root-0" {
			out = append(out, r)
		}
	}
	return out
}

func sourceDeclaresName(s, name string) bool {
	if name == "" {
		return false
	}
	pos := 0
	for pos <= len(s) {
		i := strings.Index(s[pos:], name)
		if i < 0 {
			return false
		}
		bi := pos + i
		end := bi + len(name)
		before := bi == 0 || !isTagBoundaryByte(s[bi-1])
		after := end >= len(s) || !isTagBoundaryByte(s[end])
		if before && after {
			return true
		}
		pos = end
	}
	return false
}

func readGoModulePath(rootAbs string) string {
	data, err := readPathBounded(filepath.Join(rootAbs, "go.mod"), 256<<10)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "module" {
			return strings.TrimSpace(f[1])
		}
	}
	return ""
}

/* ------------------------------------------------------------------------- */
/* Tag target path resolution and accurate column resolution (todo 075) */

func resolveTagCandidate(ctx *symbolQueryCtx, srcRoot symbolRoot, srcName string, t gotoTagEntry, origin symbolOrigin) (SymbolCandidate, string) {
	raw := strings.TrimSpace(t.Path)
	if raw == "" || servicePathHasControl(raw) {
		return SymbolCandidate{}, "tag_path_escapes"
	}
	if len(raw) >= 2 && isAlphaASCII(raw[0]) && raw[1] == ':' {
		return SymbolCandidate{}, "tag_path_escapes"
	}
	clean := path.Clean(filepath.ToSlash(raw))
	if clean == "." || clean == "" || isEphemeralAliasPath(clean) {
		return SymbolCandidate{}, "tag_path_escapes"
	}
	var absTarget string
	if filepath.IsAbs(raw) {
		absTarget = filepath.Clean(raw)
	} else {
		absTarget = filepath.Clean(filepath.Join(srcRoot.Abs, filepath.FromSlash(clean)))
	}
	canonTarget := absTarget
	if c, ok := resolveCanonicalAllowMissing(absTarget); ok {
		canonTarget = c
	}
	// Determine deepest active root owning the target (canonical first, then
	// lexical for symlink targets that resolve outside active roots).
	ownerIdx := -1
	ownerLen := -1
	for i, r := range ctx.roots {
		if pathInsideCanonical(r.Canon, canonTarget) && len(r.Canon) > ownerLen {
			ownerLen = len(r.Canon)
			ownerIdx = i
		}
	}
	usedLexical := false
	if ownerIdx < 0 {
		for i, r := range ctx.roots {
			if pathInsideCanonical(r.Abs, absTarget) && len(r.Abs) > ownerLen {
				ownerLen = len(r.Abs)
				ownerIdx = i
			}
		}
		usedLexical = ownerIdx >= 0
	}
	var cand SymbolCandidate
	cand.Name = safeSymbolText(t.Name, symbolMaxCandidateName)
	if cand.Name == "" {
		return SymbolCandidate{}, "tag_path_escapes"
	}
	if ownerIdx >= 0 {
		owner := ctx.roots[ownerIdx]
		cand.RootID = owner.ID
		cand.RootPath = owner.Alias
		base := owner.Canon
		if usedLexical {
			base = owner.Abs
		}
		if rel, err := filepath.Rel(ctx.workCanon, canonTarget); err == nil && !usedLexical {
			cand.Path = filepath.ToSlash(rel)
		} else if rel, err := filepath.Rel(ctx.workAbs, absTarget); err == nil {
			cand.Path = filepath.ToSlash(rel)
		} else {
			cand.Path = filepath.ToSlash(absTarget)
		}
		if rel, err := filepath.Rel(base, canonTarget); err == nil && !strings.HasPrefix(filepath.ToSlash(rel), "..") {
			cand.RootRelPath = filepath.ToSlash(rel)
		} else if rel, err := filepath.Rel(base, absTarget); err == nil && !strings.HasPrefix(filepath.ToSlash(rel), "..") {
			cand.RootRelPath = filepath.ToSlash(rel)
		} else {
			cand.RootRelPath = filepath.ToSlash(filepath.Base(absTarget))
		}
	} else {
		// Outside-root attempt: surface attempted path (absolute only when the
		// tag explicitly supplied an absolute path; relative attempts stay
		// work-root-relative with leading ..).
		cand.RootID = srcRoot.ID
		cand.RootPath = srcRoot.Alias
		if filepath.IsAbs(raw) {
			cand.Path = filepath.ToSlash(absTarget)
		} else if rel, err := filepath.Rel(ctx.workAbs, absTarget); err == nil {
			cand.Path = filepath.ToSlash(rel)
		} else {
			cand.Path = clean
		}
		cand.RootRelPath = filepath.ToSlash(filepath.Base(absTarget))
	}
	if len(cand.Path) == 0 || len(cand.Path) > 4096 || servicePathHasControl(cand.Path) {
		return SymbolCandidate{}, "tag_path_escapes"
	}

	data, err := readPathBounded(absTarget, symbolMaxSourceBytes)
	if err != nil {
		// Preserve existing goto-definition contract: missing/unreadable or
		// non-regular/oversized targets are tag_unreadable (tag_not_found is
		// reserved for pattern/line resolution misses).
		return SymbolCandidate{}, "tag_unreadable"
	}
	text := string(data)
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	lineNo := 0
	patternMatched := false
	if t.Line > 0 && t.Line <= len(lines) {
		lineNo = t.Line
	} else if match := tagPatternMatcher(t.Pattern); match != nil {
		for i, line := range lines {
			if match(line) {
				lineNo = i + 1
				patternMatched = true
				break
			}
		}
	}
	if lineNo <= 0 || lineNo > len(lines) {
		return SymbolCandidate{}, "tag_not_found"
	}
	_ = patternMatched
	line := lines[lineNo-1]
	col := resolveTagColumn(lines, lineNo-1, line, cand.Name, t)
	ext := strings.ToLower(filepath.Ext(absTarget))
	rawKindField := t.Kind
	if strings.TrimSpace(rawKindField) == "" &&
		!strings.EqualFold(strings.TrimSpace(t.Type), "tag") {
		rawKindField = t.Type
	}
	cand.Kind = normalizeSymbolKind(rawKindField)
	if cand.Kind == "unknown" {
		rawKind := safeSymbolText(t.Type, 64)
		if rawKind == "" {
			rawKind = safeSymbolText(t.Kind, 64)
		}
		if rawKind != "" {
			cand.NativeKind = rawKind
		}
	}
	cand.Scope = safeSymbolText(t.Scope, symbolMaxScopeBytes)
	if t.ScopeKind != "" {
		cand.ScopeKind = normalizeSymbolKind(t.ScopeKind)
		if cand.ScopeKind == "unknown" {
			cand.ScopeKind = ""
		}
	}
	cand.Role = normalizeSymbolRole(t.Role, t, line, ext)
	cand.Line = lineNo
	cand.Col = col
	if t.EndLine >= lineNo && t.EndLine > 0 {
		cand.EndLine = t.EndLine
		if t.EndCol > 0 {
			if t.EndLine == lineNo {
				if t.EndCol >= col && t.EndCol <= utf8.RuneCountInString(line)+1 {
					cand.EndCol = t.EndCol
				}
			} else {
				cand.EndCol = t.EndCol
			}
		}
	}
	if cand.EndLine == 0 {
		cand.EndLine = 0
	}
	cand.Provider = "tags"
	cand.ProviderDetail = "tags:" + srcName
	if srcName == "" {
		cand.ProviderDetail = "tags:TAGS"
	}
	cand.absPath = absTarget
	cand.canonPath = canonTarget
	cand.Buffer = false
	cand.impMatch = 0
	if origin.imports != nil {
		if m, ok := origin.imports[canonTarget]; ok {
			cand.impMatch = m
		} else if m, ok := origin.imports[absTarget]; ok {
			cand.impMatch = m
		} else if m, ok := origin.imports[canonTarget+"/"]; ok {
			cand.impMatch = m
		} else {
			// Go directory import match: candidate canonical path has prefix.
			for k, v := range origin.imports {
				if strings.HasSuffix(k, "/") && pathInsideCanonical(strings.TrimSuffix(k, "/"), canonTarget) {
					if v > cand.impMatch {
						cand.impMatch = v
					}
				}
			}
		}
	}
	if cand.impMatch < 2 && cand.Role == "definition" && len(origin.importDirect) > 0 {
		// A definition whose symbol is declared in a directly included header
		// (the common gvmd/gvm-libs .c/.h pair) participates in direct import
		// ranking alongside that header declaration.
		for _, inc := range origin.importDirect {
			if data, rerr := readPathBounded(strings.TrimSuffix(inc, "/"), 256<<10); rerr == nil {
				if sourceDeclaresName(string(data), cand.Name) {
					cand.impMatch = 2
					break
				}
			}
		}
	}
	if origin.canon != "" && (origin.canon == canonTarget || origin.abs == absTarget) {
		cand.sameFile = 1
	}
	if origin.rootID != "" && origin.rootID == cand.RootID {
		cand.sameRoot = 1
	}
	cand.scopeRank = 0
	if origin.scope != "" && cand.Scope != "" {
		if cand.Scope == origin.scope {
			cand.scopeRank = 2
		} else if strings.HasPrefix(cand.Scope, origin.scope) || strings.HasPrefix(origin.scope, cand.Scope) ||
			strings.HasSuffix(cand.Scope, "."+origin.scope) || strings.HasSuffix(origin.scope, "."+cand.Scope) ||
			strings.HasSuffix(cand.Scope, "::"+origin.scope) || strings.HasSuffix(origin.scope, "::"+cand.Scope) {
			cand.scopeRank = 1
		}
	}
	cand.kindRank = 0
	if origin.expectedKind != "" && cand.Kind == origin.expectedKind {
		cand.kindRank = 1
	}
	cand.roleRank = 0
	if cand.Role == "definition" {
		cand.roleRank = 2
	} else if cand.Role == "declaration" {
		cand.roleRank = 1
	}
	cand.proxDepth = 0
	cand.proxLen = 0
	if len(origin.segments) > 0 {
		cs := splitPathSegments(cand.Path)
		shared := 0
		for shared < len(origin.segments) && shared < len(cs) && origin.segments[shared] == cs[shared] {
			shared++
		}
		cand.proxDepth = shared
		cand.proxLen = len(cs)
	} else {
		cand.proxDepth = 0
		cand.proxLen = len(splitPathSegments(cand.RootRelPath))
	}
	cand.confHund = computeCandidateConfidence(cand)
	cand.ID = candidateID(cand)
	return cand, ""
}

func normalizeSymbolRole(raw string, t gotoTagEntry, line, ext string) string {
	r := strings.ToLower(strings.TrimSpace(raw))
	switch r {
	case "declaration", "decl":
		return "declaration"
	case "definition", "def":
		return "definition"
	case "reference", "ref":
		return "reference"
	}
	kind := normalizeSymbolKind(t.Kind)
	trimmed := strings.TrimSpace(line)
	if kind == "function" || kind == "method" {
		if (strings.HasSuffix(trimmed, ";") && !strings.Contains(trimmed, "{")) ||
			strings.HasPrefix(trimmed, "extern ") {
			return "declaration"
		}
		if ext == ".h" || ext == ".hpp" || ext == ".hh" || ext == ".hxx" {
			if strings.Contains(trimmed, "(") && strings.HasSuffix(trimmed, ";") {
				return "declaration"
			}
		}
	} else if kind == "variable" || kind == "constant" {
		if strings.HasPrefix(trimmed, "extern ") || strings.Contains(line, "extern ") {
			return "declaration"
		}
		if strings.HasSuffix(trimmed, ";") && !strings.Contains(trimmed, "=") &&
			!strings.Contains(trimmed, "{") {
			return "declaration"
		}
	}
	return "definition"
}

func computeCandidateConfidence(c SymbolCandidate) int {
	h := 55 // tags base
	switch c.Provider {
	case "lsp":
		h = 90
	case "index":
		h = 75
	case "fallback":
		h = 30
	}
	switch c.impMatch {
	case 2:
		h += 8
	case 1:
		h += 4
	}
	if c.sameFile == 1 {
		h += 6
	}
	switch c.scopeRank {
	case 2:
		h += 4
	case 1:
		h += 2
	}
	if c.sameRoot == 1 {
		h += 3
	}
	if c.roleRank == 2 {
		h += 2
	}
	if c.kindRank == 1 {
		h += 2
	}
	if h < 1 {
		h = 1
	}
	if h > 100 {
		h = 100
	}
	return h
}

func candidateID(c SymbolCandidate) string {
	input := "trich-symbol-candidate-v1\x00" + c.Provider + "\x00" + c.RootID + "\x00" +
		c.Path + "\x00" + strconv.Itoa(c.Line) + "\x00" + strconv.Itoa(c.Col) + "\x00" +
		c.Name + "\x00" + c.Role + "\x00" + c.Kind + "\x00" + c.Scope
	sum := sha256.Sum256([]byte(input))
	return "cand-" + hex.EncodeToString(sum[:])[:16]
}

func candidateIdentity(c SymbolCandidate) string {
	return c.Name + "\x00" + c.Role + "\x00" + c.RootID + "\x00" + c.Path + "\x00" +
		strconv.Itoa(c.Line) + "\x00" + strconv.Itoa(c.Col) + "\x00" + c.Kind
}

func rankSymbolCandidates(cands []SymbolCandidate, origin symbolOrigin) {
	if len(cands) == 0 {
		return
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		// 1. provider tier ascending (all tags in this tier, keep general).
		ta, tb := symbolProviderTiers[a.Provider], symbolProviderTiers[b.Provider]
		if ta != tb {
			return ta < tb
		}
		// 2. import/include match descending.
		if a.impMatch != b.impMatch {
			return a.impMatch > b.impMatch
		}
		// 3. same file descending.
		if a.sameFile != b.sameFile {
			return a.sameFile > b.sameFile
		}
		// 4. scope match descending.
		if a.scopeRank != b.scopeRank {
			return a.scopeRank > b.scopeRank
		}
		// 5. same root desc, then work root preference.
		if a.sameRoot != b.sameRoot {
			return a.sameRoot > b.sameRoot
		}
		ra, rb := 1, 1
		if a.RootID == "root-0" {
			ra = 0
		}
		if b.RootID == "root-0" {
			rb = 0
		}
		if ra != rb {
			return ra < rb
		}
		// 6. role descending.
		if a.roleRank != b.roleRank {
			return a.roleRank > b.roleRank
		}
		// 7. kind match descending.
		if a.kindRank != b.kindRank {
			return a.kindRank > b.kindRank
		}
		// 8. path proximity: shared depth desc, shorter rel path, lexical.
		if a.proxDepth != b.proxDepth {
			return a.proxDepth > b.proxDepth
		}
		if a.proxLen != b.proxLen {
			return a.proxLen < b.proxLen
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.RootID != b.RootID {
			return a.RootID < b.RootID
		}
		// 9. confidence descending.
		if a.confHund != b.confHund {
			return a.confHund > b.confHund
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		return a.ID < b.ID
	})
	for i := range cands {
		cands[i].Rank = i + 1
		cands[i].Confidence = float64(cands[i].confHund) / 100.0
	}
}

/* ------------------------------------------------------------------------- */
/* Scope/kind/line-aware column resolution */

func resolveTagColumn(lines []string, lineIdx int, line, name string, t gotoTagEntry) int {
	lineRunes := utf8.RuneCountInString(line)
	if t.Col > 0 && t.Col <= lineRunes+1 {
		return t.Col
	}
	// kind/scope-aware occurrence selection on the target line.
	type occ struct {
		byteIdx int
		col     int
		score   int
	}
	var occs []occ
	mask := maskLineForLanguage(lines, lineIdx, line)
	pos := 0
	for pos <= len(line) {
		i := strings.Index(line[pos:], name)
		if i < 0 {
			break
		}
		bi := pos + i
		end := bi + len(name)
		before := bi > 0 && isTagBoundaryByte(line[bi-1])
		after := end < len(line) && isTagBoundaryByte(line[end])
		if !before && !after {
			if bi < len(mask) && mask[bi] != ' ' && mask[bi] != '\t' && mask[bi] != 0 {
				occs = append(occs, occ{byteIdx: bi, col: utf8.RuneCountInString(line[:bi]) + 1})
			}
		}
		if len(name) == 0 {
			break
		}
		pos = end
	}
	if len(occs) == 0 {
		mask = ""
		pos = 0
		for pos <= len(line) {
			i := strings.Index(line[pos:], name)
			if i < 0 {
				break
			}
			bi := pos + i
			end := bi + len(name)
			before := bi > 0 && isTagBoundaryByte(line[bi-1])
			after := end < len(line) && isTagBoundaryByte(line[end])
			if !before && !after {
				occs = append(occs, occ{byteIdx: bi, col: utf8.RuneCountInString(line[:bi]) + 1})
			}
			if len(name) == 0 {
				break
			}
			pos = end
		}
	}
	if len(occs) == 0 {
		return tagNameColumn(line, name)
	}
	kind := normalizeSymbolKind(t.Kind)
	scope := safeSymbolText(t.Scope, symbolMaxScopeBytes)
	for i := range occs {
		sc := 0
		before := strings.ToLower(line[:occs[i].byteIdx])
		// Scope match: qualified token or scope present before name.
		if scope != "" {
			lb := strings.ToLower(scope)
			if strings.Contains(before, lb+"::") || strings.Contains(before, lb+".") ||
				wordAtBoundary(before, lb) {
				sc += 4
			}
		}
		switch kind {
		case "macro":
			if strings.Contains(before, "#define") || strings.Contains(before, "# define") {
				sc += 6
			}
		case "function", "method":
			if containsKindKeyword(before, []string{"func ", "function ", "function* ", "def ", "fn "}) {
				sc += 5
			} else if strings.Contains(before, "(") == false && strings.TrimSpace(before) != "" {
				sc += 2
			}
			after := line[occs[i].byteIdx+len(name):]
			if strings.HasPrefix(strings.TrimSpace(after), "(") {
				sc += 2
			}
		case "struct", "union", "enum", "class", "interface", "type", "typedef":
			if containsKindKeyword(before, []string{"struct ", "union ", "enum ", "class ", "interface ", "type ", "typedef "}) {
				sc += 6
			}
		case "variable", "constant":
			if containsKindKeyword(before, []string{"var ", "let ", "const ", "constexpr ", "static "}) {
				sc += 4
			}
		}
		// Prefer earlier occurrence on score ties (keep stable natural order).
		occs[i].score = sc
	}
	best := occs[0]
	for _, o := range occs[1:] {
		if o.score > best.score {
			best = o
		}
	}
	return best.col
}

func wordAtBoundary(s, word string) bool {
	if word == "" {
		return false
	}
	pos := 0
	for {
		i := strings.Index(s[pos:], word)
		if i < 0 {
			return false
		}
		bi := pos + i
		end := bi + len(word)
		before := bi == 0 || !isTagBoundaryByte(s[bi-1])
		after := end >= len(s) || !isTagBoundaryByte(s[end])
		if before && after {
			return true
		}
		pos = end
	}
}

func containsKindKeyword(before string, kws []string) bool {
	for _, kw := range kws {
		i := strings.LastIndex(before, kw)
		if i >= 0 {
			// Must be reasonably close to occurrence (same declaration prefix).
			if len(before)-i <= 48 {
				return true
			}
		}
	}
	return false
}

// maskLineForLanguage masks comments and string literals on one line with
// spaces while preserving byte length. It is deliberately conservative: only
// line-local state is used (plus simple block-comment pre-scan over prior
// lines) so C/Go/JS/Python token columns avoid first-substring-in-comment.
func maskLineForLanguage(lines []string, lineIdx int, line string) string {
	ext := ""
	// Find language by scanning a few lines' context is unnecessary; caller
	// passes lines of one file. We approximate C-like masking for most files
	// and Python '#' comments using the first-line heuristics below.
	_ = ext
	inBlock := false
	python := false
	if lineIdx >= 0 && lineIdx < len(lines) {
		// Heuristic: Python files rarely use braces/semicolons; detect from
		// prior lines starting with def/class/import/#.
		for i := 0; i <= lineIdx && i < 8; i++ {
			t := strings.TrimSpace(lines[i])
			if strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "class ") ||
				strings.HasPrefix(t, "import ") || strings.HasPrefix(t, "from ") ||
				strings.HasPrefix(t, "#") {
				python = true
				break
			}
		}
	}
	if !python {
		for i := 0; i < lineIdx && i < len(lines); i++ {
			inBlock = scanBlockCommentState(lines[i], inBlock)
		}
	}
	out := []byte(line)
	masked := func(i int) bool { return out[i] == ' ' }
	_ = masked
	stateBlock := inBlock
	inStr := byte(0)
	escaped := false
	for i := 0; i < len(out); i++ {
		c := out[i]
		if stateBlock {
			if c == '*' && i+1 < len(out) && out[i+1] == '/' {
				out[i] = ' '
				out[i+1] = ' '
				i++
				stateBlock = false
				continue
			}
			if c != '\t' && c != '\n' {
				out[i] = ' '
			}
			continue
		}
		if inStr != 0 {
			if escaped {
				escaped = false
				if c != '\t' {
					out[i] = ' '
				}
				continue
			}
			if c == '\\' && inStr != '`' {
				escaped = true
				out[i] = ' '
				continue
			}
			if c == inStr {
				inStr = 0
			}
			if c != '\t' {
				out[i] = ' '
			}
			continue
		}
		if python && c == '#' {
			for j := i; j < len(out); j++ {
				if out[j] != '\t' {
					out[j] = ' '
				}
			}
			break
		}
		if c == '/' && i+1 < len(out) {
			if out[i+1] == '/' {
				for j := i; j < len(out); j++ {
					if out[j] != '\t' {
						out[j] = ' '
					}
				}
				break
			}
			if out[i+1] == '*' {
				out[i] = ' '
				out[i+1] = ' '
				i++
				stateBlock = true
				continue
			}
		}
		if c == '"' || c == '\'' || c == '`' {
			inStr = c
			out[i] = ' '
		}
	}
	return string(out)
}

func scanBlockCommentState(line string, inBlock bool) bool {
	inStr := byte(0)
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inBlock {
			if c == '*' && i+1 < len(line) && line[i+1] == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if inStr != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' && inStr != '`' {
				escaped = true
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '/' && i+1 < len(line) {
			if line[i+1] == '/' {
				break
			}
			if line[i+1] == '*' {
				inBlock = true
				i++
				continue
			}
		}
		if c == '"' || c == '\'' || c == '`' {
			inStr = c
		}
	}
	return inBlock
}

/* ------------------------------------------------------------------------- */
/* Query result / provider orchestration */

type symbolQuerySpec struct {
	op                 string
	word               string
	originPath         string
	originRootID       string
	originLine         int
	originCol          int
	limit              int
	includeDeclaration bool
	kindFilter         []string
	rootFilter         string
	scopeFilter        string
	queryText          string
	positionQuery      bool
	bufferUnnamed      bool
	language           string
}

type symbolQueryResult struct {
	op              string
	word            string
	position        map[string]any
	occurrence      map[string]any
	candidates      []SymbolCandidate
	status          string
	truncated       bool
	cancelled       bool
	timedOut        bool
	stale           bool
	revision        *int
	indexRevision   int
	elapsedMs       int
	providers       []ProviderStatus
	filesScanned    int
	bytesScanned    int64
	legacyCode      string
	legacyMessage   string
	legacyExtraWord bool
	ambiguous       bool
}

func baseProviders() []ProviderStatus {
	return []ProviderStatus{
		{ID: "lsp", Tier: 0, State: "unavailable", Reason: "not_configured"},
		{ID: "index", Tier: 1, State: "unavailable", Reason: "disabled"},
		{ID: "tags", Tier: 2, State: "skipped", Reason: "unsupported"},
		{ID: "fallback", Tier: 3, State: "unavailable", Reason: "disabled"},
	}
}

func symbolResultLimit(res *symbolQueryResult, limit int) {
	if limit < 1 {
		limit = symbolDefaultLimit
	}
	if len(res.candidates) > limit {
		res.candidates = res.candidates[:limit]
		res.truncated = true
	}
	for i := range res.candidates {
		res.candidates[i].Rank = i + 1
	}
}

func providerElapsed(start time.Time, prov *ProviderStatus) {
	if ms := int(time.Since(start).Milliseconds()); ms > 0 {
		v := ms
		prov.ElapsedMs = &v
	}
}

func setIndexErrorProvider(prov *ProviderStatus, err error) (final bool, cancelled bool, timedOut bool) {
	switch {
	case errors.Is(err, errIndexCancelled):
		prov.State = "cancelled"
		prov.Reason = "query_cancelled"
		prov.Candidates = 0
		return true, true, false
	case errors.Is(err, errIndexTimedOut):
		prov.State = "timed_out"
		prov.Reason = "index_timeout"
		return true, false, true
	case errors.Is(err, errIndexStopped):
		prov.State = "cancelled"
		prov.Reason = "query_cancelled"
		return true, true, false
	case errors.Is(err, errIndexBufferUnnamed):
		prov.State = "skipped"
		prov.Reason = "buffer_unnamed"
		return true, false, false
	case errors.Is(err, errIndexUnsupported):
		prov.State = "unsupported"
		prov.Reason = "language"
		return false, false, false
	case errors.Is(err, errIndexDisabled):
		prov.State = "unavailable"
		prov.Reason = "disabled"
		return false, false, false
	default:
		prov.State = "failed"
		prov.Reason = "provider_error"
		return false, false, false
	}
}

func executeSymbolQuery(ctx *symbolQueryCtx, spec symbolQuerySpec, timeoutMs int, cancel, stopCh <-chan struct{}) symbolQueryResult {
	start := time.Now()
	ctx.deadline = start.Add(time.Duration(timeoutMs) * time.Millisecond)
	ctx.cancel = cancel
	ctx.stopCh = stopCh
	ctx.indexFilesScanned = 0
	ctx.indexBytesScanned = 0
	ctx.lspPartial = false
	res := symbolQueryResult{
		op:         spec.op,
		word:       spec.word,
		candidates: []SymbolCandidate{},
		revision:   nil,
		providers:  baseProviders(),
		status:     "no_result",
	}
	opKey := spec.op
	if opKey == "goto-definition" {
		opKey = "definition"
	}
	q := SymbolQuery{
		Op: opKey, Word: spec.word, OriginPath: spec.originPath, OriginRootID: spec.originRootID,
		OriginLine: spec.originLine, OriginCol: spec.originCol,
		IncludeDeclaration: spec.includeDeclaration, KindFilter: spec.kindFilter,
		RootFilter: spec.rootFilter, ScopeFilter: spec.scopeFilter,
		QueryText: spec.queryText, PositionQuery: spec.positionQuery,
		BufferUnnamed: spec.bufferUnnamed, Language: spec.language, Limit: spec.limit,
	}
	idxProv := &indexProvider{}
	tagProv := &tagProvider{}
	lspProv := &lspProvider{}
	lspSt, lspEligible := lspProv.availability(ctx, q, opKey)
	res.providers[0] = lspSt

	finishCancelled := func() symbolQueryResult {
		res.cancelled = true
		res.timedOut = false
		res.status = "cancelled"
		res.candidates = []SymbolCandidate{}
		res.truncated = false
		res.providers = cancelledProviders()
		res.indexRevision = ctx.index.revisionNow()
		res.elapsedMs = int(time.Since(start).Milliseconds())
		return res
	}
	finishLSPTimeoutAtDeadline := func() symbolQueryResult {
		res.timedOut = true
		res.status = "timed_out"
		res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "skipped", Reason: "higher_tier", Candidates: 0}
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "higher_tier", Candidates: 0}
		res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier", Candidates: 0}
		res.indexRevision = ctx.index.revisionNow()
		symbolResultLimit(&res, spec.limit)
		res.elapsedMs = int(time.Since(start).Milliseconds())
		return res
	}
	lspRecordError := func(t0 time.Time, err error) (failed, timedOut, cancelled bool) {
		lspErrStatus(err, &res.providers[0])
		providerElapsed(t0, &res.providers[0])
		if errors.Is(err, errLSPCancelled) || ctx.cancelled() || ctx.stopped() {
			return false, false, true
		}
		if errors.Is(err, errLSPTimeout) {
			return true, true, false
		}
		if errors.Is(err, errLSPFailed) {
			return true, false, false
		}
		return false, false, false
	}

	switch opKey {
	case "workspace-symbol":
		var lspCands, indexCands, tagCands []SymbolCandidate
		lspFailed := false
		lspTimedOut := false
		if lspEligible {
			t0 := time.Now()
			cands, err := lspProv.WorkspaceSymbols(ctx, q)
			if err != nil {
				failed, tmo, canc := lspRecordError(t0, err)
				if canc {
					return finishCancelled()
				}
				lspFailed, lspTimedOut = failed, tmo
				if ctx.timedOut() {
					return finishLSPTimeoutAtDeadline()
				}
			} else if len(cands) > 0 {
				res.providers[0] = ProviderStatus{ID: "lsp", Tier: 0, State: "used", Reason: "ok", Candidates: len(cands)}
				providerElapsed(t0, &res.providers[0])
				lspCands = cands
			} else {
				res.providers[0] = ProviderStatus{ID: "lsp", Tier: 0, State: "empty", Reason: "no_result", Candidates: 0}
				providerElapsed(t0, &res.providers[0])
			}
		}
		lspPartial := ctx.lspPartial
		indexFailed := false
		indexTimedOut := false
		indexCancelled := false
		tagsFailed := false
		// Index tier (always eligible for workspace-symbol unless disabled).
		if !ctx.tierEnabled("index") {
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "unavailable", Reason: "disabled", Candidates: 0}
		} else {
			t0 := time.Now()
			cands, err := idxProv.WorkspaceSymbols(ctx, q)
			if err != nil {
				final, canc, tmo := setIndexErrorProvider(&res.providers[1], err)
				providerElapsed(t0, &res.providers[1])
				if canc {
					indexCancelled = true
				} else if tmo {
					indexTimedOut = true
					indexFailed = true
				} else if final {
					indexCancelled = true
				} else {
					indexFailed = true
				}
				indexCands = cands
			} else if len(cands) > 0 {
				res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "used", Reason: "ok", Candidates: len(cands)}
				providerElapsed(t0, &res.providers[1])
				indexCands = cands
			} else {
				res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "empty", Reason: "no_result", Candidates: 0}
				providerElapsed(t0, &res.providers[1])
			}
		}
		if indexCancelled || ctx.cancelled() || ctx.stopped() {
			return finishCancelled()
		}
		if indexTimedOut {
			res.timedOut = true
			res.status = "timed_out"
			if len(indexCands) > 0 || len(lspCands) > 0 {
				res.candidates = append(append([]SymbolCandidate{}, lspCands...), indexCands...)
				res.truncated = true
			}
			res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "higher_tier"}
			res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier"}
			res.indexRevision = ctx.index.revisionNow()
			symbolResultLimit(&res, spec.limit)
			res.elapsedMs = int(time.Since(start).Milliseconds())
			return res
		}
		// Tags tier (merge all eligible tiers).
		if ctx.cancelled() || ctx.stopped() {
			return finishCancelled()
		}
		if !ctx.tierEnabled("tags") {
			res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "unavailable", Reason: "disabled", Candidates: 0}
		} else {
			t1 := time.Now()
			tcands, terr := tagProv.workspaceSymbolsQuery(ctx, q)
			if terr == nil && len(tcands) > 0 {
				res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "used", Reason: "ok", Candidates: len(tcands)}
				providerElapsed(t1, &res.providers[2])
				tagCands = tcands
			} else if ctx.cancelled() || ctx.stopped() {
				return finishCancelled()
			} else if ctx.timedOut() {
				res.timedOut = true
				res.status = "timed_out"
			} else if terr != nil {
				res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "failed", Reason: "provider_error"}
				providerElapsed(t1, &res.providers[2])
				tagsFailed = true
			} else {
				res.providers[2] = tagProv.workspaceStatus(ctx)
				providerElapsed(t1, &res.providers[2])
				if res.providers[2].State == "failed" {
					tagsFailed = true
				}
			}
		}
		// Fallback tier disabled in v1.
		res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "unavailable", Reason: "disabled", Candidates: 0}
		// Merge/dedupe with provenance.
		merged := make([]SymbolCandidate, 0, len(lspCands)+len(indexCands)+len(tagCands))
		seen := map[string]int{}
		addCand := func(c SymbolCandidate, providerID string) {
			key := candidateIdentity(c)
			if at, ok := seen[key]; ok {
				if c.Provider != merged[at].Provider && providerID != merged[at].Provider {
					exists := false
					for _, a := range merged[at].AlsoFrom {
						if a == providerID {
							exists = true
						}
					}
					if !exists {
						merged[at].AlsoFrom = append(merged[at].AlsoFrom, providerID)
						sort.Slice(merged[at].AlsoFrom, func(i, j int) bool {
							return symbolProviderTiers[merged[at].AlsoFrom[i]] < symbolProviderTiers[merged[at].AlsoFrom[j]]
						})
					}
				}
				return
			}
			seen[key] = len(merged)
			merged = append(merged, c)
		}
		for _, c := range lspCands {
			addCand(c, "lsp")
		}
		for _, c := range indexCands {
			addCand(c, "index")
		}
		for _, c := range tagCands {
			addCand(c, "tags")
		}
		res.candidates = merged
		rankSymbolCandidates(res.candidates, symbolOrigin{})
		if len(res.candidates) > 0 {
			if ctx.timedOut() {
				res.timedOut = true
				res.status = "timed_out"
			} else if lspFailed || lspTimedOut || lspPartial || indexFailed || tagsFailed {
				res.status = "partial"
			} else {
				res.status = "ok"
			}
		} else {
			if ctx.timedOut() {
				res.timedOut = true
				res.status = "timed_out"
			} else {
				res.status = "no_result"
			}
		}
		symbolResultLimit(&res, spec.limit)
		res.filesScanned = ctx.indexFilesScanned
		res.bytesScanned = ctx.indexBytesScanned
		res.indexRevision = ctx.index.revisionNow()
		res.elapsedMs = int(time.Since(start).Milliseconds())
		return res
	case "references":
		lspFailed := false
		lspTimedOut := false
		lspPartial := false
		if lspEligible {
			t0 := time.Now()
			cands, err := lspProv.References(ctx, q)
			if err != nil {
				failed, tmo, canc := lspRecordError(t0, err)
				if canc {
					return finishCancelled()
				}
				lspFailed, lspTimedOut = failed, tmo
				if ctx.timedOut() {
					return finishLSPTimeoutAtDeadline()
				}
			} else if len(cands) > 0 {
				res.providers[0] = ProviderStatus{ID: "lsp", Tier: 0, State: "used", Reason: "ok", Candidates: len(cands)}
				providerElapsed(t0, &res.providers[0])
				res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "skipped", Reason: "higher_tier", Candidates: 0}
				res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "unsupported", Candidates: 0}
				res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier", Candidates: 0}
				res.candidates = cands
				res.status = "ok"
				if ctx.lspPartial {
					res.status = "partial"
				}
				symbolResultLimit(&res, spec.limit)
				res.indexRevision = ctx.index.revisionNow()
				res.elapsedMs = int(time.Since(start).Milliseconds())
				return res
			} else {
				res.providers[0] = ProviderStatus{ID: "lsp", Tier: 0, State: "empty", Reason: "no_result", Candidates: 0}
				providerElapsed(t0, &res.providers[0])
			}
		}
		lspPartial = ctx.lspPartial
		if !ctx.tierEnabled("index") {
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "unavailable", Reason: "disabled", Candidates: 0}
			res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "unsupported", Candidates: 0}
			res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "unavailable", Reason: "disabled", Candidates: 0}
			res.status = "no_result"
			if lspFailed || lspTimedOut || lspPartial {
				res.status = "partial"
			}
			symbolResultLimit(&res, spec.limit)
			res.indexRevision = ctx.index.revisionNow()
			res.elapsedMs = int(time.Since(start).Milliseconds())
			return res
		}
		t0 := time.Now()
		cands, err := idxProv.References(ctx, q)
		if err != nil {
			final, canc, tmo := setIndexErrorProvider(&res.providers[1], err)
			providerElapsed(t0, &res.providers[1])
			if canc {
				return finishCancelled()
			}
			if tmo || final {
				if tmo {
					res.timedOut = true
					res.status = "timed_out"
					res.candidates = cands
					if len(cands) > 0 {
						res.truncated = true
					}
					res.filesScanned = ctx.indexFilesScanned
					res.bytesScanned = ctx.indexBytesScanned
				}
				res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "unsupported"}
				res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "unavailable", Reason: "disabled"}
				res.indexRevision = ctx.index.revisionNow()
				symbolResultLimit(&res, spec.limit)
				res.elapsedMs = int(time.Since(start).Milliseconds())
				return res
			}
		} else {
			providerElapsed(t0, &res.providers[1])
		}
		if ctx.cancelled() || ctx.stopped() {
			return finishCancelled()
		}
		if len(cands) > 0 {
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "used", Reason: "ok", Candidates: len(cands)}
			providerElapsed(t0, &res.providers[1])
			res.candidates = cands
			res.status = "ok"
			if lspFailed || lspTimedOut || lspPartial {
				res.status = "partial"
			}
			if err == nil && ctx.timedOut() {
				res.timedOut = true
				res.status = "timed_out"
				res.truncated = true
			}
		} else if err == nil {
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "empty", Reason: "no_result", Candidates: 0}
			providerElapsed(t0, &res.providers[1])
			res.status = "no_result"
		} else {
			res.status = "no_result"
		}
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "unsupported"}
		if len(res.candidates) > 0 {
			res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier"}
		} else {
			res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "unavailable", Reason: "disabled"}
		}
		symbolResultLimit(&res, spec.limit)
		res.filesScanned = ctx.indexFilesScanned
		res.bytesScanned = ctx.indexBytesScanned
		res.indexRevision = ctx.index.revisionNow()
		res.elapsedMs = int(time.Since(start).Milliseconds())
		return res
	}
	// definition / symbol-at-point / legacy goto-definition: first productive tier.
	lspFailed := false
	lspTimedOut := false
	lspPartial := false
	if lspEligible {
		t0 := time.Now()
		cands, err := lspProv.Definition(ctx, q)
		if err != nil {
			failed, tmo, canc := lspRecordError(t0, err)
			if canc {
				return finishCancelled()
			}
			lspFailed, lspTimedOut = failed, tmo
			if ctx.timedOut() {
				return finishLSPTimeoutAtDeadline()
			}
		} else if len(cands) > 0 {
			res.providers[0] = ProviderStatus{ID: "lsp", Tier: 0, State: "used", Reason: "ok", Candidates: len(cands)}
			providerElapsed(t0, &res.providers[0])
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "skipped", Reason: "higher_tier", Candidates: 0}
			res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "higher_tier", Candidates: 0}
			res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier", Candidates: 0}
			res.candidates = cands
			res.status = "ok"
			if ctx.lspPartial {
				res.status = "partial"
			}
			if opKey == "symbol-at-point" || opKey == "definition" || opKey == "goto-definition" {
				origin := buildOriginContext(ctx, q)
				if origin.occurrenceKind != "" {
					occ := map[string]any{"kind": origin.occurrenceKind}
					if origin.scope != "" {
						occ["scope"] = origin.scope
					}
					res.occurrence = occ
				} else if opKey == "symbol-at-point" {
					res.occurrence = map[string]any{"kind": "identifier"}
				}
			}
			symbolResultLimit(&res, spec.limit)
			res.indexRevision = ctx.index.revisionNow()
			res.elapsedMs = int(time.Since(start).Milliseconds())
			return res
		} else {
			res.providers[0] = ProviderStatus{ID: "lsp", Tier: 0, State: "empty", Reason: "no_result", Candidates: 0}
			providerElapsed(t0, &res.providers[0])
		}
	}
	lspPartial = ctx.lspPartial
	lowerFailed := lspFailed || lspTimedOut || lspPartial
	if ctx.cancelled() || ctx.stopped() {
		return finishCancelled()
	}
	if !ctx.tierEnabled("index") {
		res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "unavailable", Reason: "disabled", Candidates: 0}
	} else {
		indexUsed := false
		indexSkippedUnnamed := false
		indexFailed := false
		t0 := time.Now()
		cands, err := idxProv.Definition(ctx, q)
		if err != nil {
			final, canc, tmo := setIndexErrorProvider(&res.providers[1], err)
			providerElapsed(t0, &res.providers[1])
			if canc {
				return finishCancelled()
			}
			if tmo {
				res.timedOut = true
				res.status = "timed_out"
				res.candidates = cands
				if len(cands) > 0 {
					res.truncated = true
				}
				res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "higher_tier"}
				res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier"}
				res.indexRevision = ctx.index.revisionNow()
				symbolResultLimit(&res, spec.limit)
				res.elapsedMs = int(time.Since(start).Milliseconds())
				return res
			}
			if errors.Is(err, errIndexBufferUnnamed) {
				indexSkippedUnnamed = true
			} else if errors.Is(err, errIndexUnsupported) || errors.Is(err, errIndexDisabled) {
				// continue tags/fallback
			} else if final {
				// cancelled etc handled above
			} else {
				indexFailed = true
			}
		} else if len(cands) > 0 && !indexSkippedUnnamed {
			indexUsed = true
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "used", Reason: "ok", Candidates: len(cands)}
			providerElapsed(t0, &res.providers[1])
			res.candidates = cands
			res.status = "ok"
			if lowerFailed || indexFailed {
				res.status = "partial"
			}
			if ctx.timedOut() {
				res.timedOut = true
				res.status = "timed_out"
				res.truncated = true
			}
		} else if err == nil && !indexSkippedUnnamed {
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "empty", Reason: "no_result", Candidates: 0}
			providerElapsed(t0, &res.providers[1])
		}
		if indexSkippedUnnamed {
			res.providers[1] = ProviderStatus{ID: "index", Tier: 1, State: "skipped", Reason: "buffer_unnamed"}
			res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "buffer_unnamed"}
			res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "buffer_unnamed"}
			res.status = "no_result"
			res.indexRevision = ctx.index.revisionNow()
			symbolResultLimit(&res, spec.limit)
			res.elapsedMs = int(time.Since(start).Milliseconds())
			return res
		}
		if indexUsed {
			res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "higher_tier", Candidates: 0}
			res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier", Candidates: 0}
			if opKey == "symbol-at-point" || opKey == "definition" || opKey == "goto-definition" {
				origin := buildOriginContext(ctx, q)
				if origin.occurrenceKind != "" {
					occ := map[string]any{"kind": origin.occurrenceKind}
					if origin.scope != "" {
						occ["scope"] = origin.scope
					}
					res.occurrence = occ
				}
			}
			symbolResultLimit(&res, spec.limit)
			if len(res.candidates) == 0 {
				res.status = "no_result"
			}
			res.indexRevision = ctx.index.revisionNow()
			res.elapsedMs = int(time.Since(start).Milliseconds())
			return res
		}
		if indexFailed {
			lowerFailed = true
		}
	}
	// Tags tier fallback.
	if ctx.cancelled() || ctx.stopped() {
		return finishCancelled()
	}
	if !ctx.tierEnabled("tags") {
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "unavailable", Reason: "disabled", Candidates: 0}
		res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "unavailable", Reason: "disabled", Candidates: 0}
		res.status = "no_result"
		if lowerFailed {
			res.status = "partial"
		}
		symbolResultLimit(&res, spec.limit)
		res.indexRevision = ctx.index.revisionNow()
		res.elapsedMs = int(time.Since(start).Milliseconds())
		return res
	}
	out := tagMatchSet{}
	if ctx.cancelled() || ctx.stopped() {
		return finishCancelled()
	}
	if ctx.timedOut() {
		res.timedOut = true
		res.status = "timed_out"
		out = tagMatchSet{timedOut: true}
	} else {
		t1 := time.Now()
		out = tagProv.definitionDetailed(ctx, q)
		providerElapsed(t1, &res.providers[2])
	}
	if out.cancelled {
		return finishCancelled()
	} else if out.timedOut {
		res.timedOut = true
		res.status = "timed_out"
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "timed_out", Reason: "provider_timeout", Candidates: len(out.candidates)}
		res.candidates = out.candidates
		if len(out.candidates) > 0 {
			res.truncated = true
		}
	} else if len(out.candidates) > 0 {
		res.status = "ok"
		if lowerFailed {
			res.status = "partial"
		}
		res.candidates = out.candidates
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "used", Reason: "ok", Candidates: len(out.candidates)}
		res.providers[3] = ProviderStatus{ID: "fallback", Tier: 3, State: "skipped", Reason: "higher_tier", Candidates: 0}
		if opKey == "symbol-at-point" {
			res.occurrence = map[string]any{"kind": "identifier"}
		}
	} else if out.hasSource && out.invalid {
		res.status = "no_result"
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "failed", Reason: "invalid_tags", Candidates: 0}
	} else if !out.hasSource {
		res.status = "no_result"
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "unavailable", Reason: "no_tags", Candidates: 0}
	} else {
		res.status = "no_result"
		res.providers[2] = ProviderStatus{ID: "tags", Tier: 2, State: "empty", Reason: "no_result", Candidates: 0}
	}
	if len(res.candidates) > 0 {
		symbolResultLimit(&res, spec.limit)
	}
	// Legacy error mapping.
	if len(res.candidates) == 0 && !res.cancelled && !res.timedOut {
		if !out.hasSource {
			res.legacyCode = "no_tags"
			res.legacyMessage = "goto definition: no tags"
			res.legacyExtraWord = true
		} else if !out.matched && !out.invalid {
			res.legacyCode = "missing_tag"
			res.legacyMessage = "Missing: " + spec.word
			res.legacyExtraWord = true
		} else if !out.matched && out.invalid {
			res.legacyCode = "no_tags"
			res.legacyMessage = "goto definition: no tags"
			res.legacyExtraWord = true
		} else if out.pathEscapes {
			res.legacyCode = "tag_path_escapes"
			res.legacyMessage = "goto definition: invalid tag path"
			res.legacyExtraWord = true
		} else if out.unreadable {
			res.legacyCode = "tag_unreadable"
			res.legacyMessage = "goto definition: tag target unavailable"
			res.legacyExtraWord = true
		} else if out.notFound {
			res.legacyCode = "tag_not_found"
			res.legacyMessage = "goto definition: tag target unavailable"
			res.legacyExtraWord = true
		}
	}
	res.indexRevision = ctx.index.revisionNow()
	res.elapsedMs = int(time.Since(start).Milliseconds())
	return res
}

func (p *tagProvider) workspaceStatus(ctx *symbolQueryCtx) ProviderStatus {
	st := ProviderStatus{ID: "tags", Tier: 2, State: "unavailable", Reason: "no_tags", Candidates: 0}
	if ctx == nil || ctx.cache == nil {
		return st
	}
	hasSource := false
	anyValid := false
	for _, r := range ctx.roots {
		ent, _, _ := ctx.cache.load(r)
		if ent == nil {
			continue
		}
		hasSource = true
		if ent.valid {
			anyValid = true
		}
	}
	if !hasSource {
		return st
	}
	if !anyValid {
		return ProviderStatus{ID: "tags", Tier: 2, State: "failed", Reason: "invalid_tags", Candidates: 0}
	}
	return ProviderStatus{ID: "tags", Tier: 2, State: "empty", Reason: "no_result", Candidates: 0}
}

func (p *tagProvider) anyTagSource(ctx *symbolQueryCtx) bool {
	if ctx == nil || ctx.cache == nil {
		return false
	}
	for _, r := range ctx.roots {
		if ent, _, _ := ctx.cache.load(r); ent != nil {
			return true
		}
	}
	return false
}

/* ------------------------------------------------------------------------- */
/* Service query handlers, job lifecycle, cancellation, open mapping */

type symbolJob struct {
	id                 string
	op                 string
	legacy             bool
	client             *clientState
	reqID              any
	reqKey             string
	audit              *auditMeta
	cancel             chan struct{}
	cancelRequested    bool
	spec               symbolQuerySpec
	timeoutMs          int
	limit              int
	start              time.Time
	open               bool
	openIn             string
	orientation        string
	candidateID        string
	word               string
	position           map[string]any
	occurrence         map[string]any
	revision           *int
	originLine         int
	originCol          int
	buffers            []symbolBufferSnapshot
	buffersSet         bool
	includeDeclaration bool
	kindFilter         []string
	rootFilter         string
	scopeFilter        string
	queryText          string
	positionQuery      bool
	bufferUnnamed      bool
	originLanguage     string
	lspAuthorized      bool
}

type symbolEvent struct {
	queryID string
	job     *symbolJob
	result  symbolQueryResult
}

func symbolRequestKey(id any) string {
	switch v := id.(type) {
	case string:
		if v == "" {
			return ""
		}
		return "s:" + v
	case []byte:
		return "n:" + string(v)
	case interface{ MarshalJSON() ([]byte, error) }:
		b, err := v.MarshalJSON()
		if err == nil {
			return "n:" + string(b)
		}
	}
	return ""
}

func (s *contextService) ensureSymbolState() {
	if s.symbolEvents == nil {
		s.symbolEvents = make(chan symbolEvent, 32)
	}
	if s.symbolJobs == nil {
		s.symbolJobs = make(map[string]*symbolJob)
	}
}

func (s *contextService) nextSymbolQueryID() string {
	s.nextQueryID++
	return fmt.Sprintf("symbol-%d", s.nextQueryID)
}

func (s *contextService) sendSymbolEvent(ev symbolEvent) {
	if s == nil {
		return
	}
	select {
	case s.symbolEvents <- ev:
	case <-s.stopCh:
	}
}

func (s *contextService) handleSymbolEvent(ev symbolEvent) {
	if s == nil || ev.job == nil {
		return
	}
	if cur := s.symbolJobs[ev.queryID]; cur != ev.job {
		return
	}
	delete(s.symbolJobs, ev.queryID)
	res := ev.result
	// Adopt a queued cancellation just like workspace-search.
	select {
	case <-ev.job.cancel:
		res.cancelled = true
		res.timedOut = false
		res.status = "cancelled"
		res.candidates = []SymbolCandidate{}
		res.truncated = false
		res.providers = cancelledProviders()
	default:
	}
	s.finishSymbolJob(ev.job, res)
}

func cancelledProviders() []ProviderStatus {
	p := baseProviders()
	for i := range p {
		p[i].State = "cancelled"
		p[i].Reason = "query_cancelled"
		p[i].Candidates = 0
	}
	return p
}

func staleProviders() []ProviderStatus {
	p := baseProviders()
	for i := range p {
		p[i].State = "skipped"
		p[i].Reason = "stale_revision"
		p[i].Candidates = 0
	}
	return p
}

func noWordProviders() []ProviderStatus {
	p := baseProviders()
	p[2] = ProviderStatus{ID: "tags", Tier: 2, State: "skipped", Reason: "query_too_short", Candidates: 0}
	return p
}

func (s *contextService) dispatchSymbolJob(job *symbolJob) {
	s.ensureSymbolState()
	if len(s.symbolJobs) >= symbolMaxConcurrent {
		job.cancelRequested = true
		// Concurrency rejection allocates no query_id; caller handles pre-check.
		return
	}
	if !s.symbolLoop {
		// Direct in-process tests / synchronous callers: execute bounded tag
		// work inline (the real protocol loops always use async workers).
		res := executeSymbolQuery(s.buildSymbolCtx(job), job.spec, job.timeoutMs, job.cancel, s.stopCh)
		res.op = job.op
		res.word = job.word
		res.position = job.position
		if res.occurrence == nil {
			res.occurrence = job.occurrence
		}
		res.revision = job.revision
		s.finishSymbolJob(job, res)
		return
	}
	s.symbolJobs[job.id] = job
	cancelCh := job.cancel
	s.symbolWG.Add(1)
	go func() {
		defer s.symbolWG.Done()
		ctx := s.buildSymbolCtx(job)
		res := executeSymbolQuery(ctx, job.spec, job.timeoutMs, cancelCh, s.stopCh)
		if ctx.stopped() || ctx.cancelled() && false {
			return
		}
		res.op = job.op
		res.word = job.word
		res.position = job.position
		if res.occurrence == nil {
			res.occurrence = job.occurrence
		}
		res.revision = job.revision
		s.sendSymbolEvent(symbolEvent{queryID: job.id, job: job, result: res})
	}()
}

func (s *contextService) buildSymbolCtx(job *symbolJob) *symbolQueryCtx {
	if s.tagCache == nil {
		s.tagCache = newTagIndexCache()
	}
	roots := s.activeSymbolRoots()
	idx := s.ensureSymbolIndex(roots)
	ctx := &symbolQueryCtx{
		workAbs:    s.dirWorkAbs(),
		roots:      roots,
		cache:      s.tagCache,
		index:      idx,
		contextID:  s.contextID,
		cancel:     job.cancel,
		stopCh:     s.stopCh,
		buffers:    job.buffers,
		buffersSet: job.buffersSet,
	}
	ctx.workCanon = ctx.workAbs
	for _, r := range ctx.roots {
		if r.ID == "root-0" {
			ctx.workCanon = r.Canon
			break
		}
	}
	cfg := s.symbolLSPConfigCached()
	ctx.lspCfg = cfg
	ctx.lspAuthorized = job.lspAuthorized
	ctx.lspMgr = s.currentSymbolLSPManager(cfg)
	return ctx
}

func (s *contextService) cancelSymbolJob(job *symbolJob) {
	if job == nil {
		return
	}
	if !job.cancelRequested {
		job.cancelRequested = true
		close(job.cancel)
	}
}

func (s *contextService) cancelSymbolsForClient(c *clientState) {
	if s == nil || c == nil {
		return
	}
	for qid, job := range s.symbolJobs {
		if job != nil && job.client == c {
			delete(s.symbolJobs, qid)
			s.cancelSymbolJob(job)
		}
	}
}

func (s *contextService) cancelAllSymbolJobs() {
	for qid, job := range s.symbolJobs {
		if job != nil {
			delete(s.symbolJobs, qid)
			s.cancelSymbolJob(job)
		}
	}
}

func (s *contextService) handleSymbolCancel(req *JsonVal, id any, audit *auditMeta) {
	owner := s.cur
	qVal := jsonGet(req, "query_id")
	reqVal := jsonGet(req, "request_id")
	haveQ := qVal != nil && qVal.Kind != JSONNull
	haveReq := reqVal != nil && reqVal.Kind != JSONNull
	if haveQ && qVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "symbol-cancel query_id must be a string", audit, nil)
		return
	}
	if haveReq && reqVal.Kind != JSONString && reqVal.Kind != JSONNumber {
		s.respondError(id, "invalid_request", "symbol-cancel request_id must be a string or number", audit, nil)
		return
	}
	targetReqKey := ""
	if haveReq {
		if reqVal.Kind == JSONString {
			targetReqKey = "s:" + reqVal.Str
		} else {
			targetReqKey = "n:" + reqVal.Str
		}
	}
	ids := make([]string, 0, len(s.symbolJobs))
	for qid, job := range s.symbolJobs {
		if job == nil || job.client == nil || job.client != owner {
			continue
		}
		match := true
		if haveQ {
			match = qid == qVal.Str
		}
		if haveReq {
			match = match && job.reqKey == targetReqKey && targetReqKey != ""
		}
		if match {
			ids = append(ids, qid)
		}
	}
	sort.Strings(ids)
	if (haveQ || haveReq) && len(ids) == 0 {
		s.respondError(id, "not_found", "no matching running symbol query", audit, nil)
		return
	}
	cancelled := make([]string, 0, len(ids))
	for _, qid := range ids {
		job := s.symbolJobs[qid]
		if job == nil {
			continue
		}
		s.cancelSymbolJob(job)
		cancelled = append(cancelled, qid)
	}
	s.respond(id, map[string]any{
		"ok":              true,
		"cancelled":       len(cancelled) > 0,
		"cancelled_count": len(cancelled),
		"query_ids":       cancelled,
	}, audit)
}

/* ------------------------------------------------------------------------- */
/* Request parsing helpers */

func parseSymbolLimit(req *JsonVal) (int, string, string) {
	limit := symbolDefaultLimit
	set := false
	for _, field := range []string{"limit", "max_results"} {
		v := jsonGet(req, field)
		if v == nil || v.Kind == JSONNull {
			continue
		}
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > symbolMaxLimit {
			return 0, "invalid_request", fmt.Sprintf("%s must be between 1 and %d", field, symbolMaxLimit)
		}
		if set && n != limit {
			return 0, "invalid_request", "provide one of limit or max_results, not conflicting values"
		}
		limit = n
		set = true
	}
	return limit, "", ""
}

func parseSymbolTimeout(req *JsonVal) (int, string, string) {
	timeoutMs := symbolDefaultTimeoutMs
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > symbolMaxTimeoutMs {
			return 0, "invalid_request", fmt.Sprintf("timeout_ms must be between 1 and %d", symbolMaxTimeoutMs)
		}
		timeoutMs = n
	}
	return timeoutMs, "", ""
}

var symbolIdentifierRe = regexp.MustCompile(`^[._a-zA-Z0-9]+$`)

func parseSymbolName(req *JsonVal) (string, bool, string, string) {
	v := jsonGet(req, "symbol")
	if v == nil || v.Kind == JSONNull {
		return "", false, "", ""
	}
	if v.Kind != JSONString {
		return "", false, "invalid_request", "symbol must be a string"
	}
	raw := v.Str
	if len(raw) > symbolMaxQueryBytes || strings.ContainsRune(raw, 0) {
		return "", false, "invalid_request", "invalid symbol"
	}
	name := strings.TrimSpace(raw)
	if name == "" || !symbolIdentifierRe.MatchString(name) {
		return "", false, "invalid_request", "invalid symbol"
	}
	return name, true, "", ""
}

func parseSymbolTargetPosition(req *JsonVal) (line, col int, hasLine, hasCol bool, code, msg string) {
	if v := jsonGet(req, "line"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 {
			return 0, 0, false, false, "invalid_request", "line must be a non-negative integer"
		}
		line, hasLine = n, true
	}
	if v := jsonGet(req, "col"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 {
			return 0, 0, false, false, "invalid_request", "col must be a non-negative integer"
		}
		col, hasCol = n, true
	}
	if hasLine && line == 0 {
		return 0, 0, false, false, "invalid_request", "line must be >= 1"
	}
	if hasCol && col == 0 {
		return 0, 0, false, false, "invalid_request", "col must be >= 1"
	}
	if hasLine && !hasCol {
		col = 1
	}
	if hasCol && !hasLine {
		line = 1
	}
	return line, col, hasLine, hasCol, "", ""
}

func parseSymbolOpen(req *JsonVal) (open bool, openIn, orientation string, code, msg string) {
	openIn = "current"
	orientation = "vertical"
	if v := jsonGet(req, "open"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			return false, "", "", "invalid_request", "open must be a boolean"
		}
		open = v.Boolean
	}
	if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
			return false, "", "", "invalid_request", "open_in must be current or split"
		}
		openIn = v.Str
	}
	if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
			return false, "", "", "invalid_request", "orientation must be vertical or horizontal"
		}
		orientation = v.Str
	}
	return open, openIn, orientation, "", ""
}

func parseSymbolPathField(req *JsonVal) (string, bool, string, string) {
	v := jsonGet(req, "path")
	if v == nil || v.Kind == JSONNull {
		return "", false, "", ""
	}
	if v.Kind != JSONString {
		return "", false, "invalid_request", "path must be a string"
	}
	if len(v.Str) > 4096 || servicePathHasControl(v.Str) {
		return "", false, "invalid_path", "invalid path"
	}
	if len(v.Str) >= 2 && isAlphaASCII(v.Str[0]) && v.Str[1] == ':' {
		return "", false, "invalid_path", "invalid path"
	}
	return v.Str, true, "", ""
}

func parseSymbolContentRevision(req *JsonVal, legacy bool) (val *int, code, msg string) {
	v := jsonGet(req, "content_revision")
	if v == nil || v.Kind == JSONNull {
		return nil, "", ""
	}
	if legacy {
		return nil, "invalid_request", "content_revision is not supported by goto-definition"
	}
	n, ok := jsonIntStrict(v)
	if !ok || n < 0 {
		return nil, "invalid_request", "content_revision must be a non-negative integer"
	}
	return &n, "", ""
}

/* ------------------------------------------------------------------------- */
/* Content_revision snapshot and target resolution */

func editableViewContentRevision(s *contextService, rec *serviceViewRec) int {
	if s == nil || s.vm == nil || rec == nil {
		return 0
	}
	s.syncContentRevisions()
	return rec.contentRev
}

type symbolPositionTarget struct {
	word      string
	text      string
	offset    int
	line      int
	col       int
	path      string
	revision  *int
	hasBuffer bool
	rec       *serviceViewRec
}

func (s *contextService) resolveSymbolPosition(req *JsonVal, op string, allowDisk bool) (symbolPositionTarget, string, string, map[string]any) {
	var out symbolPositionTarget
	lineArg, colArg, hasLine, hasCol, pcode, pmsg := parseSymbolTargetPosition(req)
	if pcode != "" {
		return out, pcode, pmsg, nil
	}
	pathField, hasPath, pthCode, pthMsg := parseSymbolPathField(req)
	if pthCode != "" {
		return out, pthCode, pthMsg, nil
	}
	rec, b, code, msg := s.resolveEditableTargetBuffer(req, op)
	if code == "read_only_view" {
		extra := map[string]any{}
		if rec != nil {
			extra["view_id"] = rec.ID
			extra["kind"] = rec.Kind
		}
		return out, "not_editable", op + " needs an editable buffer", extra
	}
	if code != "" || b == nil {
		if hasPath && allowDisk {
			// Disk-only position target (path supplied, no editable view).
			// Relative path defaults resolve against the active/target view
			// current dir (todo 106), preserving absolute/.. attempts per 075.
			raw, _, baseCode, baseMsg := s.requestPathAttempt(req, pathField)
			if baseCode != "" {
				return out, baseCode, baseMsg, nil
			}
			abs := filepath.Clean(filepath.Join(s.dirWorkAbs(), filepath.FromSlash(raw)))
			if filepath.IsAbs(raw) {
				abs = filepath.Clean(raw)
			}
			data, rerr := readPathBounded(abs, symbolMaxSourceBytes)
			if rerr != nil {
				if errors.Is(rerr, os.ErrNotExist) || errors.Is(rerr, syscall.ENOENT) || errors.Is(rerr, syscall.ENOTDIR) {
					return out, "not_found", "path not found", nil
				}
				return out, "invalid_path", "path not accessible", nil
			}
			out.text = string(data)
			out.path = raw
			out.hasBuffer = false
			out.revision = nil
			if hasLine || hasCol {
				if !hasLine {
					lineArg = 1
				}
				if !hasCol {
					colArg = 1
				}
				out.offset = lineColToOffset(out.text, lineArg, colArg)
			} else {
				out.offset = 0
			}
			pl, pc := pointLineCol(out.text, out.offset)
			out.line, out.col = pl+1, pc+1
			out.word = trichDefAt(out.text, out.offset)
			return out, "", "", nil
		}
		if code == "" {
			code = "event_failed"
		}
		if msg == "" {
			msg = op + " needs an editable buffer"
		}
		return out, code, msg, nil
	}
	// Editable buffer target (or path matching an open buffer).
	out.text = b.text()
	out.path = b.Name
	out.hasBuffer = true
	out.rec = rec
	if rec != nil {
		rev := editableViewContentRevision(s, rec)
		out.revision = &rev
	}
	if hasLine || hasCol {
		if !hasLine {
			lineArg = 1
		}
		if !hasCol {
			colArg = 1
		}
		out.offset = lineColToOffset(out.text, lineArg, colArg)
	} else {
		out.offset = b.Point
		if out.offset < 0 {
			out.offset = 0
		}
		if out.offset > len(out.text) {
			out.offset = len(out.text)
		}
	}
	pl, pc := pointLineCol(out.text, out.offset)
	out.line, out.col = pl+1, pc+1
	out.word = trichDefAt(out.text, out.offset)
	return out, "", "", nil
}

func symbolWordOccurrence(word string, target symbolPositionTarget) map[string]any {
	if word == "" {
		return map[string]any{"kind": ""}
	}
	return map[string]any{"kind": "identifier"}
}

/* ------------------------------------------------------------------------- */
/* Query handler entry points and response finalization */

func parseContentRevCheck(req *JsonVal, legacy bool, target symbolPositionTarget, explicitSymbol bool) (stale bool, currentRev int, revOut *int, code, msg string) {
	if legacy {
		if _, c, m := parseSymbolContentRevision(req, true); c != "" {
			return false, 0, nil, c, m
		}
		return false, 0, target.revision, "", ""
	}
	want, c, m := parseSymbolContentRevision(req, false)
	if c != "" {
		return false, 0, nil, c, m
	}
	if explicitSymbol {
		return false, 0, nil, "", ""
	}
	if target.revision != nil {
		currentRev = *target.revision
		if want != nil && *want != currentRev {
			return true, currentRev, target.revision, "", ""
		}
		return false, currentRev, target.revision, "", ""
	}
	return false, 0, nil, "", ""
}

func (s *contextService) precheckQueryConcurrency(id any, audit *auditMeta) bool {
	s.ensureSymbolState()
	if len(s.symbolJobs) >= symbolMaxConcurrent {
		s.respondError(id, "event_failed",
			fmt.Sprintf("too many running symbol queries (max %d)", symbolMaxConcurrent), audit,
			map[string]any{"limit": "symbol_queries", "max_concurrent": symbolMaxConcurrent})
		return false
	}
	return true
}

func (s *contextService) startSymbolJob(job *symbolJob) {
	s.ensureSymbolState()
	if s.tagCache == nil {
		s.tagCache = newTagIndexCache()
	}
	if len(s.symbolJobs) >= symbolMaxConcurrent {
		// Caller should have checked; preserve safe fallback.
		return
	}
	job.id = s.nextSymbolQueryID()
	job.start = time.Now()
	s.dispatchSymbolJob(job)
}

func (s *contextService) newSymbolJobFromRequest(req *JsonVal, id any, audit *auditMeta, op string, legacy bool, word string, target symbolPositionTarget, explicitSymbol bool) *symbolJob {
	limit, _, _ := parseSymbolLimit(req)
	timeoutMs, _, _ := parseSymbolTimeout(req)
	open, openIn, orientation, _, _ := parseSymbolOpen(req)
	candidateID := ""
	if v := jsonGet(req, "candidate_id"); v != nil && v.Kind != JSONNull {
		if v.Kind == JSONString {
			candidateID = v.Str
		}
	}
	auditCopy := (*auditMeta)(nil)
	if audit != nil {
		c := *audit
		auditCopy = &c
	}
	origin := target.path
	originRoot := ""
	if origin != "" {
		// Compute origin root ID for ranking when possible.
		workAbs := s.dirWorkAbs()
		abs := origin
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(workAbs, filepath.FromSlash(abs))
		}
		canon := filepath.Clean(abs)
		if c, ok := resolveCanonicalAllowMissing(canon); ok {
			canon = c
		}
		originRoot = originRootID(canon, filepath.Clean(abs), s.activeSymbolRoots())
	}
	bufs := s.captureSymbolBuffers()
	unnamed := target.hasBuffer && (target.path == "" || strings.HasPrefix(target.path, "*"))
	lang := ""
	if origin != "" {
		lang = indexLanguageForPath(origin)
	}
	posQuery := !explicitSymbol && op != "workspace-symbol"
	return &symbolJob{
		op:             op,
		legacy:         legacy,
		client:         s.cur,
		reqID:          id,
		reqKey:         symbolRequestKey(id),
		audit:          auditCopy,
		cancel:         make(chan struct{}),
		spec:           symbolQuerySpec{op: op, word: word, originPath: origin, originRootID: originRoot, originLine: target.line, originCol: target.col, limit: limit, positionQuery: posQuery, bufferUnnamed: unnamed, language: lang},
		timeoutMs:      timeoutMs,
		limit:          limit,
		open:           open,
		openIn:         openIn,
		orientation:    orientation,
		candidateID:    candidateID,
		word:           word,
		position:       map[string]any{"line": target.line, "col": target.col, "offset": target.offset},
		occurrence:     symbolWordOccurrence(word, target),
		revision:       target.revision,
		originLine:     target.line,
		originCol:      target.col,
		buffers:        bufs,
		buffersSet:     true,
		positionQuery:  posQuery,
		bufferUnnamed:  unnamed,
		originLanguage: lang,
		lspAuthorized:  s.currentLSPAuthorized(),
	}
}

func (s *contextService) respondSymbolImmediateQuery(job *symbolJob, status string, res symbolQueryResult) {
	// Build synthetic provider statuses for immediate local completions.
	switch status {
	case "stale":
		res.providers = staleProviders()
	case "no_word":
		res.providers = noWordProviders()
	default:
		res.providers = baseProviders()
	}
	res.status = status
	res.op = job.op
	res.word = job.word
	res.position = job.position
	res.occurrence = job.occurrence
	res.revision = job.revision
	res.candidates = []SymbolCandidate{}
	res.legacyCode = ""
	res.indexRevision = s.currentSymbolIndexRevision()
	s.finishSymbolJob(job, res)
}

func (s *contextService) symbolBaseFields(job *symbolJob, res symbolQueryResult) map[string]any {
	limit := job.limit
	if limit < 1 {
		limit = symbolDefaultLimit
	}
	cands := res.candidates
	if cands == nil {
		cands = []SymbolCandidate{}
	}
	provs := res.providers
	if provs == nil {
		provs = baseProviders()
	}
	fields := map[string]any{
		"ok":              true,
		"op":              job.op,
		"query_id":        job.id,
		"status":          res.status,
		"candidates":      cands,
		"candidate_count": len(cands),
		"truncated":       res.truncated,
		"cancelled":       res.cancelled,
		"timed_out":       res.timedOut,
		"stale":           res.stale,
		"revision":        res.revision,
		"index_revision":  res.indexRevision,
		"elapsed_ms":      res.elapsedMs,
		"providers":       provs,
		"limits": map[string]any{
			"max_candidates":            limit,
			"max_candidate_count":       symbolMaxLimit,
			"max_concurrent":            symbolMaxConcurrent,
			"max_timeout_ms":            symbolMaxTimeoutMs,
			"max_tag_bytes":             symbolMaxTagBytes,
			"max_tag_entries":           symbolMaxTagEntries,
			"max_source_bytes":          symbolMaxSourceBytes,
			"max_files":                 symbolIndexMaxFiles,
			"max_symbols":               symbolIndexMaxSymbols,
			"max_scan_bytes":            symbolIndexMaxScanBytes,
			"max_index_memory_estimate": symbolIndexMaxMemoryEstimate,
			"max_file_bytes":            symbolIndexMaxFileBytes,
			"max_index_workers":         2,
			"max_lsp_processes":         lspMaxProcessesCap,
			"max_lsp_servers":           lspMaxServers,
			"max_lsp_message_bytes":     lspMaxMessageBytes,
		},
	}
	return fields
}

func (s *contextService) finishSymbolJob(job *symbolJob, res symbolQueryResult) {
	if job == nil {
		return
	}
	if s.symbolJobs != nil {
		if s.symbolJobs[job.id] == job {
			delete(s.symbolJobs, job.id)
		}
	}
	if job.legacy {
		s.finishLegacyGoto(job, res)
		return
	}
	fields := s.symbolBaseFields(job, res)
	if job.op == "symbol-at-point" && !res.stale {
		fields["word"] = res.word
		pos := res.position
		if pos == nil {
			pos = map[string]any{"line": 0, "col": 0, "offset": 0}
		}
		fields["position"] = pos
		occ := res.occurrence
		if occ == nil {
			occ = map[string]any{"kind": ""}
		}
		fields["occurrence"] = occ
	}
	if job.op == "definition" {
		if job.open {
			fields["open_in"] = job.openIn
			fields["orientation"] = job.orientation
			fields["opened"] = false
			fields["selected"] = nil
		}
		// ambiguous only when open-aware
		if res.ambiguous && job.open {
			fields["status"] = "ambiguous"
			fields["ambiguous"] = true
		}
		// Resolve candidate_id selection and open when requested.
		if job.open && !res.cancelled && !res.timedOut && res.status != "no_result" {
			var chosen *SymbolCandidate
			cands := res.candidates
			if job.candidateID != "" {
				for i := range cands {
					if cands[i].ID == job.candidateID {
						c := cands[i]
						chosen = &c
						break
					}
				}
				if chosen == nil {
					// accepted query error with query_id, no open/seq bump.
					extra := map[string]any{"query_id": job.id}
					s.respondErrorTo(job.client, job.reqID, "invalid_request", "unknown candidate_id", job.audit, extra)
					return
				}
			} else {
				chosen = chooseOpenCandidate(cands)
				if chosen == nil && len(distinctCandidateLocations(cands)) > 1 {
					fields["status"] = "ambiguous"
					fields["ambiguous"] = true
				}
			}
			if chosen != nil {
				opened, ocode, omsg := s.openFileInternal(chosen.Path, chosen.Path, chosen.Line, chosen.Col, job.openIn, job.orientation, true)
				if opened == nil {
					if ocode == "" {
						ocode = "event_failed"
					}
					if omsg == "" {
						omsg = "goto definition failed"
					}
					s.respondErrorTo(job.client, job.reqID, ocode, omsg, job.audit, map[string]any{"query_id": job.id})
					return
				}
				s.seq++
				snap := s.makeSnapshot(job.audit)
				fields["status"] = "ok"
				fields["opened"] = true
				fields["selected"] = chosen
				fields["view"] = s.snapView(&snap)
				fields["view_id"] = opened.ID
				s.respondTo(job.client, job.reqID, fields, job.audit)
				s.publish(snap)
				return
			}
		}
	}
	// Pure query / no-open / cancelled / timed_out / stale.
	if job.open && job.op == "definition" {
		if fields["opened"] == nil {
			fields["opened"] = false
			fields["selected"] = nil
		}
	}
	if job.op == "references" && !res.stale {
		fields["reference_count"] = len(res.candidates)
		fields["files_scanned"] = res.filesScanned
		fields["bytes_scanned"] = res.bytesScanned
	}
	s.respondTo(job.client, job.reqID, fields, job.audit)
}

func (s *contextService) respondErrorTo(c *clientState, id any, code, message string, audit *auditMeta, extra map[string]any) {
	prev := s.cur
	s.cur = c
	s.respondError(id, code, message, audit, extra)
	s.cur = prev
}

// chooseOpenCandidate applies §1.5 open uniqueness with §4.4's declaration/
// definition preference: a single definition (even alongside declarations of
// the same name) opens directly; multiple distinct definitions/declarations
// require candidate_id/picker.
func chooseOpenCandidate(cands []SymbolCandidate) *SymbolCandidate {
	if len(cands) == 0 {
		return nil
	}
	if len(cands) == 1 {
		c := cands[0]
		return &c
	}
	type group struct {
		key  string
		best int
	}
	order := make([]group, 0, len(cands))
	seen := map[string]int{}
	for i := range cands {
		c := cands[i]
		key := c.RootID + "\x00" + c.Path + "\x00" + strconv.Itoa(c.Line) + "\x00" + strconv.Itoa(c.Col) + "\x00" + c.Name
		if idx, ok := seen[key]; ok {
			prev := cands[order[idx].best]
			// Prefer definition over declaration over reference at same location.
			if rolePriority(c.Role) > rolePriority(prev.Role) {
				order[idx].best = i
			}
			continue
		}
		seen[key] = len(order)
		order = append(order, group{key: key, best: i})
	}
	if len(order) == 1 {
		c := cands[order[0].best]
		return &c
	}
	defIdx := -1
	defCount := 0
	defName := ""
	for _, g := range order {
		c := cands[g.best]
		if c.Role == "definition" {
			defCount++
			defIdx = g.best
			defName = c.Name
		}
	}
	if defCount == 1 {
		allDeclOfSame := true
		for _, g := range order {
			c := cands[g.best]
			if c.Name != defName || (c.Role != "definition" && c.Role != "declaration") {
				allDeclOfSame = false
				break
			}
		}
		if allDeclOfSame {
			c := cands[defIdx]
			return &c
		}
	}
	return nil
}

func rolePriority(role string) int {
	switch role {
	case "definition":
		return 3
	case "declaration":
		return 2
	case "reference":
		return 1
	}
	return 0
}

func distinctCandidateLocations(cands []SymbolCandidate) []string {
	out := make([]string, 0, len(cands))
	seen := map[string]bool{}
	for _, c := range cands {
		// location ignores role/kind but keep name per §1.5.
		key := c.RootID + "\x00" + c.Path + "\x00" + strconv.Itoa(c.Line) + "\x00" + strconv.Itoa(c.Col) + "\x00" + c.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

func isDefinitionPreferredCandidate(cands []SymbolCandidate, idx int) bool {
	if idx < 0 || idx >= len(cands) {
		return false
	}
	c := cands[idx]
	key := c.RootID + "\x00" + c.Path + "\x00" + strconv.Itoa(c.Line) + "\x00" + strconv.Itoa(c.Col) + "\x00" + c.Name
	for j := range cands {
		o := cands[j]
		okey := o.RootID + "\x00" + o.Path + "\x00" + strconv.Itoa(o.Line) + "\x00" + strconv.Itoa(o.Col) + "\x00" + o.Name
		if okey != key {
			continue
		}
		// Prefer definition role over declaration at identical location.
		if o.Role == "definition" && c.Role != "definition" {
			return false
		}
		if c.Role == "definition" && o.Role != "definition" {
			return true
		}
		if j < idx {
			return false
		}
	}
	return true
}

func (s *contextService) finishLegacyGoto(job *symbolJob, res symbolQueryResult) {
	if res.cancelled || res.timedOut {
		fields := s.symbolBaseFields(job, res)
		fields["word"] = job.word
		fields["opened"] = false
		fields["selected"] = nil
		if res.status == "cancelled" {
			fields["status"] = "cancelled"
		}
		s.respondTo(job.client, job.reqID, fields, job.audit)
		return
	}
	if len(res.candidates) == 0 {
		code := res.legacyCode
		msg := res.legacyMessage
		if code == "" {
			code = "no_result"
			msg = "goto definition: no result"
		}
		extra := map[string]any{"query_id": job.id}
		if res.legacyExtraWord {
			extra["word"] = job.word
		}
		s.respondErrorTo(job.client, job.reqID, code, msg, job.audit, extra)
		return
	}
	var chosen *SymbolCandidate
	if job.candidateID != "" {
		found := false
		for i := range res.candidates {
			if res.candidates[i].ID == job.candidateID {
				c := res.candidates[i]
				chosen = &c
				found = true
				break
			}
		}
		if !found {
			s.respondErrorTo(job.client, job.reqID, "invalid_request", "unknown candidate_id", job.audit,
				map[string]any{"query_id": job.id})
			return
		}
	} else {
		chosen = chooseOpenCandidate(res.candidates)
		if chosen == nil {
			fields := s.symbolBaseFields(job, res)
			fields["word"] = job.word
			fields["status"] = "ambiguous"
			fields["ambiguous"] = true
			fields["opened"] = false
			fields["selected"] = nil
			s.respondTo(job.client, job.reqID, fields, job.audit)
			return
		}
	}
	openIn := job.openIn
	if openIn == "" {
		openIn = "current"
	}
	orientation := job.orientation
	if orientation == "" {
		orientation = "vertical"
	}
	opened, ocode, omsg := s.openFileInternal(chosen.Path, chosen.Path, chosen.Line, chosen.Col, openIn, orientation, true)
	if opened == nil {
		if ocode == "" {
			ocode = "event_failed"
		}
		if omsg == "" {
			omsg = "goto definition failed"
		}
		s.respondErrorTo(job.client, job.reqID, ocode, omsg, job.audit, map[string]any{"word": job.word, "query_id": job.id})
		return
	}
	s.seq++
	snap := s.makeSnapshot(job.audit)
	fields := map[string]any{
		"ok":      true,
		"view":    s.snapView(&snap),
		"view_id": opened.ID,
		"word":    job.word,
		"path":    chosen.Path,
		"line":    chosen.Line,
		"col":     chosen.Col,
		"tag": map[string]any{
			"name": chosen.Name, "path": chosen.Path, "line": chosen.Line, "col": chosen.Col,
		},
	}
	if b2 := curBuf(s.core); b2 != nil {
		pline, pcol := pointLineCol(b2.Text, b2.Point)
		fields["point"] = viewPoint{Offset: b2.Point, Line: pline, Col: pcol}
	}
	base := s.symbolBaseFields(job, res)
	for k, v := range base {
		if k == "ok" || k == "status" || k == "candidates" {
			continue
		}
		fields[k] = v
	}
	fields["status"] = "ok"
	fields["candidates"] = res.candidates
	fields["provider"] = chosen.Provider
	fields["provider_detail"] = chosen.ProviderDetail
	fields["confidence"] = chosen.Confidence
	fields["root_id"] = chosen.RootID
	fields["selected"] = chosen
	fields["opened"] = true
	s.respondTo(job.client, job.reqID, fields, job.audit)
	s.publish(snap)
}

func (s *contextService) respondStaleSymbol(job *symbolJob, currentRev int) {
	res := symbolQueryResult{
		op:            job.op,
		word:          job.word,
		status:        "stale",
		stale:         true,
		revision:      &currentRev,
		elapsedMs:     0,
		providers:     staleProviders(),
		candidates:    []SymbolCandidate{},
		indexRevision: s.currentSymbolIndexRevision(),
	}
	s.finishSymbolJob(job, res)
}

func (s *contextService) handleLegacyGotoDefinition(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if s.core == nil || s.vm == nil {
		s.respondError(id, "not_editable", "goto definition needs an editable buffer", audit, nil)
		return
	}
	if _, code, msg := parseSymbolContentRevision(req, true); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if _, code, msg := parseSymbolLimit(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if _, code, msg := parseSymbolTimeout(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	_, openIn, orientation, code, msg := parseSymbolOpen(req)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	candidateID := ""
	if v := jsonGet(req, "candidate_id"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "candidate_id must be a string", audit, nil)
			return
		}
		candidateID = v.Str
	}
	rec, b, code, msg := s.resolveEditableTargetBuffer(req, "goto definition")
	if code == "read_only_view" {
		extra := map[string]any{}
		if rec != nil {
			extra["view_id"] = rec.ID
			extra["kind"] = rec.Kind
		}
		s.respondError(id, "not_editable", "goto definition needs an editable buffer", audit, extra)
		return
	}
	if code != "" || b == nil {
		if code == "" {
			code = "event_failed"
		}
		if msg == "" {
			msg = "goto definition needs an editable buffer"
		}
		s.respondError(id, code, msg, audit, nil)
		return
	}
	word := trichDefAt(b.text(), b.Point)
	if word == "" {
		if !s.precheckQueryConcurrency(id, audit) {
			return
		}
		qid := s.nextSymbolQueryID()
		s.respondError(id, "no_word", "Missing definition at point", audit,
			map[string]any{"query_id": qid})
		return
	}
	if !s.precheckQueryConcurrency(id, audit) {
		return
	}
	auditCopy := (*auditMeta)(nil)
	if audit != nil {
		c := *audit
		auditCopy = &c
	}
	workAbs := s.dirWorkAbs()
	abs := b.Name
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(workAbs, filepath.FromSlash(abs))
	}
	canon := filepath.Clean(abs)
	if c, ok := resolveCanonicalAllowMissing(canon); ok {
		canon = c
	}
	limit, _, _ := parseSymbolLimit(req)
	timeoutMs, _, _ := parseSymbolTimeout(req)
	bufs := s.captureSymbolBuffers()
	pl0, pc0 := pointLineCol(b.text(), b.Point)
	originLang := ""
	if b.Name != "" {
		originLang = indexLanguageForPath(b.Name)
	}
	unnamed := b.Name == "" || strings.HasPrefix(b.Name, "*")
	job := &symbolJob{
		op:     "goto-definition",
		legacy: true,
		client: s.cur,
		reqID:  id,
		reqKey: symbolRequestKey(id),
		audit:  auditCopy,
		cancel: make(chan struct{}),
		spec: symbolQuerySpec{op: "goto-definition", word: word, originPath: b.Name,
			originRootID: originRootID(canon, filepath.Clean(abs), s.activeSymbolRoots()), originLine: pl0 + 1, originCol: pc0 + 1,
			limit: limit, positionQuery: true, bufferUnnamed: unnamed, language: originLang},
		timeoutMs:      timeoutMs,
		limit:          limit,
		openIn:         openIn,
		orientation:    orientation,
		candidateID:    candidateID,
		word:           word,
		revision:       nil,
		originLine:     pl0 + 1,
		originCol:      pc0 + 1,
		buffers:        bufs,
		buffersSet:     true,
		positionQuery:  true,
		bufferUnnamed:  unnamed,
		originLanguage: originLang,
		lspAuthorized:  s.currentLSPAuthorized(),
	}
	s.startSymbolJob(job)
}

func (s *contextService) handleSymbolAtPoint(req *JsonVal, id any, audit *auditMeta) {
	if _, code, msg := parseSymbolLimit(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if _, code, msg := parseSymbolTimeout(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if v := jsonGet(req, "symbol"); v != nil && v.Kind != JSONNull {
		s.respondError(id, "invalid_request", "symbol is not accepted by symbol-at-point", audit, nil)
		return
	}
	target, code, msg, extra := s.resolveSymbolPosition(req, "symbol-at-point", true)
	if code != "" {
		s.respondError(id, code, msg, audit, extra)
		return
	}
	stale, currentRev, rev, code, msg := parseContentRevCheck(req, false, target, false)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if stale {
		qid := s.nextSymbolQueryID()
		job := &symbolJob{id: qid, op: "symbol-at-point", client: s.cur, reqID: id,
			reqKey: symbolRequestKey(id), audit: auditCopyOf(audit), cancel: make(chan struct{}),
			word: target.word, revision: rev}
		s.respondStaleSymbol(job, currentRev)
		return
	}
	if target.word == "" {
		qid := s.nextSymbolQueryID()
		job := &symbolJob{id: qid, op: "symbol-at-point", client: s.cur, reqID: id,
			reqKey: symbolRequestKey(id), audit: auditCopyOf(audit), cancel: make(chan struct{}),
			word: "", revision: rev,
			position:   map[string]any{"line": target.line, "col": target.col, "offset": target.offset},
			occurrence: map[string]any{"kind": ""}}
		var res symbolQueryResult
		s.respondSymbolImmediateQuery(job, "no_word", res)
		return
	}
	if !s.precheckQueryConcurrency(id, audit) {
		return
	}
	job := s.newSymbolJobFromRequest(req, id, audit, "symbol-at-point", false, target.word, target, false)
	s.startSymbolJob(job)
}

func auditCopyOf(a *auditMeta) *auditMeta {
	if a == nil {
		return nil
	}
	c := *a
	return &c
}

func (s *contextService) handleDefinition(req *JsonVal, id any, audit *auditMeta) {
	limit, code, msg := parseSymbolLimit(req)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if _, code, msg := parseSymbolTimeout(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	open, openIn, orientation, code, msg := parseSymbolOpen(req)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	candidateID := ""
	if v := jsonGet(req, "candidate_id"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "candidate_id must be a string", audit, nil)
			return
		}
		candidateID = v.Str
	}
	word, explicit, code, msg := parseSymbolName(req)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	pathField, hasPath, code, msg := parseSymbolPathField(req)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if explicit {
		stale, currentRev, rev, code, msg := parseContentRevCheck(req, false, symbolPositionTarget{}, true)
		if code != "" {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		_ = stale
		_ = currentRev
		if !s.precheckQueryConcurrency(id, audit) {
			return
		}
		origin := ""
		if hasPath {
			resolved, _, baseCode, baseMsg := s.requestPathAttempt(req, pathField)
			if baseCode != "" {
				s.respondError(id, baseCode, baseMsg, audit, nil)
				return
			}
			origin = resolved
		}
		target := symbolPositionTarget{word: word, path: origin, revision: rev}
		job := s.newSymbolJobFromRequest(req, id, audit, "definition", false, word, target, true)
		job.open = open
		job.openIn = openIn
		job.orientation = orientation
		job.candidateID = candidateID
		s.startSymbolJob(job)
		return
	}
	target, code, msg, extra := s.resolveSymbolPosition(req, "definition", true)
	if code != "" {
		s.respondError(id, code, msg, audit, extra)
		return
	}
	stale, currentRev, rev, code, msg := parseContentRevCheck(req, false, target, false)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if stale {
		qid := s.nextSymbolQueryID()
		job := &symbolJob{id: qid, op: "definition", client: s.cur, reqID: id,
			reqKey: symbolRequestKey(id), audit: auditCopyOf(audit), cancel: make(chan struct{}),
			open: open, openIn: openIn, orientation: orientation, candidateID: candidateID,
			word: target.word, revision: rev}
		s.respondStaleSymbol(job, currentRev)
		return
	}
	if target.word == "" {
		qid := s.nextSymbolQueryID()
		job := &symbolJob{id: qid, op: "definition", client: s.cur, reqID: id,
			reqKey: symbolRequestKey(id), audit: auditCopyOf(audit), cancel: make(chan struct{}),
			open: open, openIn: openIn, orientation: orientation, candidateID: candidateID,
			word: "", revision: rev}
		var res symbolQueryResult
		s.respondSymbolImmediateQuery(job, "no_word", res)
		return
	}
	_ = limit
	if !s.precheckQueryConcurrency(id, audit) {
		return
	}
	job := s.newSymbolJobFromRequest(req, id, audit, "definition", false, target.word, target, false)
	job.open = open
	job.openIn = openIn
	job.orientation = orientation
	job.candidateID = candidateID
	s.startSymbolJob(job)
}
