package logic

import "strings"

const (
	indexMaxQueryScanRecords = 250000
	indexMaxQueryCandidates  = 4096
)

type indexProvider struct{}

var _ SymbolProvider = (*indexProvider)(nil)

var errIndexBufferUnnamed = errorString("index buffer unnamed")

type errorString string

func (e errorString) Error() string { return string(e) }

func (p *indexProvider) ID() string { return "index" }
func (p *indexProvider) Tier() int  { return 1 }

func indexLanguageDetail(lang string) string {
	switch lang {
	case "python":
		return "python"
	default:
		return lang
	}
}

func indexUnsupportedLanguage(ctx *symbolQueryCtx, q SymbolQuery) bool {
	if ctx == nil {
		return true
	}
	if q.Op == "workspace-symbol" {
		return false
	}
	if q.OriginPath == "" {
		if q.PositionQuery {
			return true
		}
		return false
	}
	if strings.HasPrefix(q.OriginPath, "*") {
		return true
	}
	return indexLanguageForPath(q.OriginPath) == ""
}

func indexProviderEligible(ctx *symbolQueryCtx, q SymbolQuery) error {
	if ctx == nil || ctx.index == nil {
		return errIndexDisabled
	}
	if q.BufferUnnamed && q.PositionQuery {
		return errIndexBufferUnnamed
	}
	if indexUnsupportedLanguage(ctx, q) {
		return errIndexUnsupported
	}
	return nil
}

func (p *indexProvider) Status(ctx *symbolQueryCtx, q SymbolQuery) ProviderStatus {
	st := ProviderStatus{ID: "index", Tier: 1, State: "unavailable", Reason: "disabled", Candidates: 0}
	if ctx == nil || ctx.index == nil {
		return st
	}
	if q.BufferUnnamed && q.PositionQuery {
		return ProviderStatus{ID: "index", Tier: 1, State: "skipped", Reason: "buffer_unnamed", Candidates: 0}
	}
	if indexUnsupportedLanguage(ctx, q) {
		return ProviderStatus{ID: "index", Tier: 1, State: "unsupported", Reason: "language", Candidates: 0}
	}
	if ctx.index.isActive() {
		return ProviderStatus{ID: "index", Tier: 1, State: "used", Reason: "ok", Candidates: 0}
	}
	return ProviderStatus{ID: "index", Tier: 1, State: "unavailable", Reason: "no_index", Candidates: 0}
}

func (p *indexProvider) Definition(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	if err := indexProviderEligible(ctx, q); err != nil {
		return nil, err
	}
	if err := ctx.index.ensureSynced(ctx); err != nil {
		return nil, err
	}
	entries := ctx.index.combinedEntries()
	origin := buildOriginContext(ctx, q)
	direct := indexDirectDeclarations(entries, origin)
	lang := q.Language
	if lang == "" && q.OriginPath != "" {
		lang = indexLanguageForPath(q.OriginPath)
	}
	seen := map[string]bool{}
	out := make([]SymbolCandidate, 0, 8)
	scanned := 0
	var bytesScanned int64
	for _, ent := range entries {
		if ent == nil {
			continue
		}
		if lang != "" && ent.Language != lang {
			continue
		}
		if err := ctxCheckIndex(ctx); err != nil {
			return out, err
		}
		scanned++
		bytesScanned += ent.Size
		for si, sym := range ent.Symbols {
			if si&255 == 0 {
				if err := ctxCheckIndex(ctx); err != nil {
					return out, err
				}
			}
			if len(out) >= indexMaxQueryCandidates {
				return out, nil
			}
			if sym.Name != q.Word {
				continue
			}
			if sym.Role != "definition" && sym.Role != "declaration" {
				continue
			}
			if len(out) >= indexMaxQueryCandidates {
				return out, nil
			}
			c := indexCandidateFromSymbol(ent, sym)
			if seen[candidateIdentity(c)] {
				continue
			}
			seen[candidateIdentity(c)] = true
			indexApplyRanking(&c, ent, origin, q.Op, direct)
			out = append(out, c)
		}
	}
	ctx.indexFilesScanned = scanned
	ctx.indexBytesScanned = bytesScanned
	rankSymbolCandidates(out, origin)
	return out, nil
}

func indexDirectDeclarations(entries []*indexFile, origin symbolOrigin) map[string]bool {
	out := map[string]bool{}
	if len(origin.importDirect) == 0 {
		return out
	}
	directSet := map[string]bool{}
	for _, p := range origin.importDirect {
		if p != "" && !strings.HasSuffix(p, "/") {
			directSet[p] = true
		}
	}
	if len(directSet) == 0 {
		return out
	}
	for _, ent := range entries {
		if ent == nil || !directSet[ent.canonAbs] {
			continue
		}
		for _, s := range ent.Symbols {
			if s.Role == "definition" || s.Role == "declaration" {
				out[s.Name] = true
			}
		}
	}
	return out
}

func indexCandidateFromSymbol(ent *indexFile, sym indexSymbol) SymbolCandidate {
	c := SymbolCandidate{
		Name: sym.Name, Kind: sym.Kind, Role: sym.Role,
		Scope: sym.Scope, ScopeKind: sym.ScopeKind,
		RootID: ent.RootID, RootPath: ent.RootAlias,
		Path: ent.Path, RootRelPath: ent.RootRelPath,
		Line: sym.Line, Col: sym.Col, EndLine: sym.EndLine, EndCol: sym.EndCol,
		Provider: "index", ProviderDetail: "index:" + indexLanguageDetail(ent.Language),
		Buffer: ent.isBuffer(),
	}
	if c.Role == "" {
		c.Role = "definition"
	}
	if c.Kind == "" {
		c.Kind = "unknown"
	}
	c.absPath = ent.canonAbs
	c.canonPath = ent.canonAbs
	return c
}

func indexApplyRanking(c *SymbolCandidate, ent *indexFile, origin symbolOrigin, op string, direct map[string]bool) {
	c.impMatch = 0
	if origin.imports != nil && c.canonPath != "" {
		if m, ok := origin.imports[c.canonPath]; ok {
			c.impMatch = m
		} else {
			for k, v := range origin.imports {
				if strings.HasSuffix(k, "/") {
					if pathInsideCanonical(strings.TrimSuffix(k, "/"), c.canonPath) && v > c.impMatch {
						c.impMatch = v
					}
				}
			}
		}
	}
	if c.impMatch < 2 && c.Role == "definition" && direct[c.Name] {
		c.impMatch = 2
	}
	c.sameFile = 0
	if origin.canon != "" && c.canonPath != "" && (origin.canon == c.canonPath || origin.abs == c.canonPath) {
		c.sameFile = 1
	}
	c.scopeRank = 0
	if origin.scope != "" && c.Scope != "" {
		if c.Scope == origin.scope {
			c.scopeRank = 2
		} else if strings.HasPrefix(c.Scope, origin.scope) || strings.HasPrefix(origin.scope, c.Scope) ||
			strings.HasSuffix(c.Scope, "."+origin.scope) || strings.HasSuffix(origin.scope, "."+c.Scope) ||
			strings.HasSuffix(c.Scope, "::"+origin.scope) || strings.HasSuffix(origin.scope, "::"+c.Scope) {
			c.scopeRank = 1
		}
	}
	c.sameRoot = 0
	if origin.rootID != "" && origin.rootID == c.RootID {
		c.sameRoot = 1
	}
	c.roleRank = 0
	if op == "references" {
		if c.Role == "reference" {
			c.roleRank = 1
		}
	} else {
		switch c.Role {
		case "definition":
			c.roleRank = 2
		case "declaration":
			c.roleRank = 1
		}
	}
	c.kindRank = 0
	if origin.expectedKind != "" && c.Kind == origin.expectedKind {
		c.kindRank = 1
	}
	if len(origin.segments) > 0 {
		cs := splitPathSegments(c.Path)
		shared := 0
		for shared < len(origin.segments) && shared < len(cs) && origin.segments[shared] == cs[shared] {
			shared++
		}
		c.proxDepth = shared
		c.proxLen = len(cs)
	} else {
		c.proxDepth = 0
		c.proxLen = len(splitPathSegments(c.RootRelPath))
	}
	c.confHund = computeCandidateConfidence(*c)
	c.ID = candidateID(*c)
}

func indexRefCandidate(ent *indexFile, ref indexRef, kind string) SymbolCandidate {
	if kind == "" {
		kind = "unknown"
	}
	c := SymbolCandidate{
		Name: ref.Name, Kind: kind, Role: "reference",
		Scope: ref.Scope, RootID: ent.RootID, RootPath: ent.RootAlias,
		Path: ent.Path, RootRelPath: ent.RootRelPath,
		Line: ref.Line, Col: ref.Col, EndLine: ref.EndLine, EndCol: ref.EndCol,
		Provider: "index", ProviderDetail: "index:" + indexLanguageDetail(ent.Language),
		Buffer: ent.isBuffer(),
	}
	c.absPath = ent.canonAbs
	c.canonPath = ent.canonAbs
	return c
}

func indexBestKindForName(entries []*indexFile, name string) string {
	kind := ""
	for _, ent := range entries {
		if ent == nil {
			continue
		}
		for _, s := range ent.Symbols {
			if s.Name != name {
				continue
			}
			if s.Kind == "function" || s.Kind == "method" {
				return s.Kind
			}
			if kind == "" && s.Kind != "" && s.Kind != "unknown" {
				kind = s.Kind
			}
		}
	}
	return kind
}

func (p *indexProvider) References(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	if err := indexProviderEligible(ctx, q); err != nil {
		return nil, err
	}
	if err := ctx.index.ensureSynced(ctx); err != nil {
		return nil, err
	}
	entries := ctx.index.combinedEntries()
	origin := buildOriginContext(ctx, q)
	direct := indexDirectDeclarations(entries, origin)
	lang := q.Language
	if lang == "" && q.OriginPath != "" {
		lang = indexLanguageForPath(q.OriginPath)
	}
	bestKind := indexBestKindForName(entries, q.Word)
	seen := map[string]bool{}
	out := make([]SymbolCandidate, 0, 16)
	scanned := 0
	var bytesScanned int64
	for _, ent := range entries {
		if ent == nil {
			continue
		}
		if lang != "" && ent.Language != lang {
			continue
		}
		if err := ctxCheckIndex(ctx); err != nil {
			return out, err
		}
		scanned++
		bytesScanned += ent.Size
		if q.IncludeDeclaration {
			for _, sym := range ent.Symbols {
				if sym.Name != q.Word || (sym.Role != "definition" && sym.Role != "declaration") {
					continue
				}
				c := indexCandidateFromSymbol(ent, sym)
				if seen[candidateIdentity(c)] {
					continue
				}
				seen[candidateIdentity(c)] = true
				indexApplyRanking(&c, ent, origin, q.Op, direct)
				out = append(out, c)
			}
		}
		for ri, ref := range ent.Refs {
			if ri&255 == 0 {
				if err := ctxCheckIndex(ctx); err != nil {
					return out, err
				}
			}
			if ref.Name != q.Word {
				continue
			}
			if len(out) >= indexMaxQueryCandidates {
				return out, nil
			}
			kind := bestKind
			for _, s := range ent.Symbols {
				if s.Name == q.Word && (s.Role == "definition" || s.Role == "declaration") {
					kind = s.Kind
					break
				}
			}
			c := indexRefCandidate(ent, ref, kind)
			if seen[candidateIdentity(c)] {
				continue
			}
			seen[candidateIdentity(c)] = true
			indexApplyRanking(&c, ent, origin, q.Op, direct)
			out = append(out, c)
		}
		if len(out) >= indexMaxQueryCandidates {
			break
		}
	}
	ctx.indexFilesScanned = scanned
	ctx.indexBytesScanned = bytesScanned
	rankSymbolCandidates(out, origin)
	return out, nil
}

func workspaceSymbolNameMatch(name, query string) bool {
	if query == "" || name == "" {
		return false
	}
	n := strings.ToLower(name)
	q := strings.ToLower(query)
	if strings.HasPrefix(n, q) || strings.Contains(n, q) {
		return true
	}
	if len(q) > 64 {
		return false
	}
	qi := 0
	for _, r := range n {
		if qi < len(q) && r == rune(q[qi]) {
			qi++
		}
	}
	return qi == len(q)
}

func (p *indexProvider) WorkspaceSymbols(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	if ctx == nil || ctx.index == nil {
		return nil, errIndexDisabled
	}
	if err := ctx.index.ensureSynced(ctx); err != nil {
		return nil, err
	}
	entries := ctx.index.combinedEntries()
	origin := symbolOrigin{}
	if q.ScopeFilter != "" {
		origin.scope = q.ScopeFilter
	}
	query := q.QueryText
	if query == "" {
		query = q.Word
	}
	if query == "" {
		return nil, nil
	}
	kindSet := map[string]bool{}
	for _, k := range q.KindFilter {
		kindSet[normalizeSymbolKind(k)] = true
	}
	seen := map[string]bool{}
	out := make([]SymbolCandidate, 0, 32)
	scanned := 0
	var bytesScanned int64
	for _, ent := range entries {
		if ent == nil {
			continue
		}
		if q.RootFilter != "" && ent.RootID != q.RootFilter {
			continue
		}
		if err := ctxCheckIndex(ctx); err != nil {
			return out, err
		}
		scanned++
		bytesScanned += ent.Size
		for si, sym := range ent.Symbols {
			if si&255 == 0 {
				if err := ctxCheckIndex(ctx); err != nil {
					return out, err
				}
			}
			if len(out) >= indexMaxQueryCandidates {
				break
			}
			if sym.Role != "definition" && sym.Role != "declaration" {
				continue
			}
			if !workspaceSymbolNameMatch(sym.Name, query) {
				continue
			}
			if len(kindSet) > 0 && !kindSet[normalizeSymbolKind(sym.Kind)] {
				continue
			}
			if q.ScopeFilter != "" && !strings.Contains(strings.ToLower(sym.Scope), strings.ToLower(q.ScopeFilter)) {
				continue
			}
			c := indexCandidateFromSymbol(ent, sym)
			if seen[candidateIdentity(c)] {
				continue
			}
			seen[candidateIdentity(c)] = true
			indexApplyRanking(&c, ent, origin, q.Op, nil)
			if q.ScopeFilter != "" && c.Scope != "" {
				if strings.EqualFold(c.Scope, q.ScopeFilter) {
					c.scopeRank = 2
				} else {
					c.scopeRank = 1
				}
			}
			c.confHund = computeCandidateConfidence(c)
			c.ID = candidateID(c)
			out = append(out, c)
		}
	}
	ctx.indexFilesScanned = scanned
	ctx.indexBytesScanned = bytesScanned
	rankSymbolCandidates(out, origin)
	return out, nil
}

func (p *tagProvider) workspaceSymbolsQuery(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	if ctx == nil || ctx.cache == nil {
		return nil, nil
	}
	query := q.QueryText
	if query == "" {
		query = q.Word
	}
	if query == "" {
		return nil, nil
	}
	kindSet := map[string]bool{}
	for _, k := range q.KindFilter {
		kindSet[normalizeSymbolKind(k)] = true
	}
	origin := symbolOrigin{}
	if q.ScopeFilter != "" {
		origin.scope = q.ScopeFilter
	}
	var out []SymbolCandidate
	seen := map[string]bool{}
	for _, root := range ctx.roots {
		if ctx.cancelled() || ctx.timedOut() {
			break
		}
		ent, _, _ := ctx.cache.load(root)
		if ent == nil || !ent.valid {
			continue
		}
		for _, t := range ent.entries {
			if ctx.cancelled() || ctx.timedOut() {
				break
			}
			if !workspaceSymbolNameMatch(t.Name, query) {
				continue
			}
			if len(kindSet) > 0 && !kindSet[normalizeSymbolKind(t.Kind)] {
				continue
			}
			if q.RootFilter != "" && root.ID != q.RootFilter {
				continue
			}
			if q.ScopeFilter != "" && !strings.Contains(strings.ToLower(t.Scope), strings.ToLower(q.ScopeFilter)) {
				continue
			}
			cand, code := resolveTagCandidate(ctx, root, ent.name, t, origin)
			if code != "" {
				continue
			}
			if seen[candidateIdentity(cand)] {
				continue
			}
			seen[candidateIdentity(cand)] = true
			if q.ScopeFilter != "" && cand.Scope != "" {
				if strings.EqualFold(cand.Scope, q.ScopeFilter) {
					cand.scopeRank = 2
				} else {
					cand.scopeRank = 1
				}
			}
			cand.confHund = computeCandidateConfidence(cand)
			cand.ID = candidateID(cand)
			out = append(out, cand)
		}
	}
	rankSymbolCandidates(out, origin)
	return out, nil
}

func (p *indexProvider) workspaceTagStatus(ctx *symbolQueryCtx) ProviderStatus {
	has := false
	for _, r := range ctx.roots {
		if ent, _, _ := ctx.cache.load(r); ent != nil {
			has = true
			break
		}
	}
	if !has {
		return ProviderStatus{ID: "tags", Tier: 2, State: "unavailable", Reason: "no_tags", Candidates: 0}
	}
	return ProviderStatus{ID: "tags", Tier: 2, State: "empty", Reason: "no_result", Candidates: 0}
}
