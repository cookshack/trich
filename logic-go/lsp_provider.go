package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

/* ------------------------------------------------------------------------- */
/* Todo 069: opt-in LSP tier provider (lsp > index > tags > fallback) */

var errLSPBufferUnnamed = errorString("lsp buffer unnamed")

type lspProvider struct{}

var _ SymbolProvider = (*lspProvider)(nil)

func (p *lspProvider) ID() string { return "lsp" }
func (p *lspProvider) Tier() int  { return 0 }

func (p *lspProvider) Status(ctx *symbolQueryCtx, q SymbolQuery) ProviderStatus {
	st, _, _ := lspProviderEligibility(ctx, q, q.Op)
	return st
}

func (p *lspProvider) availability(ctx *symbolQueryCtx, q SymbolQuery, op string) (ProviderStatus, bool) {
	st, err, _ := lspProviderEligibility(ctx, q, op)
	return st, err == nil
}

func lspProviderEligibility(ctx *symbolQueryCtx, q SymbolQuery, op string) (ProviderStatus, error, []lspSelection) {
	st := ProviderStatus{ID: "lsp", Tier: 0, State: "unavailable", Reason: "not_configured", Candidates: 0}
	if ctx == nil || !ctx.lspAuthorized {
		st.State, st.Reason = "denied", "not_host_authorized"
		return st, errLSPDenied, nil
	}
	cfg := ctx.lspCfg
	if cfg == nil || !cfg.Present {
		return st, errLSPNotConfigured, nil
	}
	if !cfg.tierEnabled("lsp") || !cfg.Enabled {
		st.State, st.Reason = "unavailable", "disabled"
		return st, errLSPDisabled, nil
	}
	if len(cfg.Servers) == 0 {
		return st, errLSPNotConfigured, nil
	}
	if q.BufferUnnamed && q.PositionQuery {
		st.State, st.Reason = "skipped", "buffer_unnamed"
		return st, errLSPBufferUnnamed, nil
	}
	if ctx.lspMgr == nil {
		st.State, st.Reason = "failed", "provider_error"
		return st, errLSPFailed, nil
	}
	sels := lspSelectServers(ctx, cfg, q, op)
	if len(sels) == 0 {
		st.State, st.Reason = "unsupported", "language"
		return st, errLSPUnsupported, nil
	}
	return ProviderStatus{ID: "lsp", Tier: 0, State: "empty", Reason: "no_result", Candidates: 0}, nil, sels
}

func lspSelectServers(ctx *symbolQueryCtx, cfg *lspConfig, q SymbolQuery, op string) []lspSelection {
	if ctx == nil || cfg == nil {
		return nil
	}
	workspaceSymbol := op == "workspace-symbol" || q.Op == "workspace-symbol"
	lang := strings.TrimSpace(q.Language)
	if lang == "" && q.OriginPath != "" {
		lang = indexLanguageForPath(q.OriginPath)
	}
	if lang != "" {
		if norm, ok := lspNormalizeLanguage(lang); ok {
			lang = norm
		} else {
			lang = ""
		}
	}
	needLang := !workspaceSymbol && (q.PositionQuery || q.OriginPath != "")
	if needLang && lang == "" {
		return nil
	}
	var originAbs, originCanon string
	haveOriginRoot := false
	var targetRoot symbolRoot
	if q.OriginPath != "" {
		raw := q.OriginPath
		if filepath.IsAbs(raw) {
			originAbs = filepath.Clean(raw)
		} else {
			originAbs = filepath.Clean(filepath.Join(ctx.workAbs, filepath.FromSlash(raw)))
		}
		originCanon = originAbs
		if c, ok := resolveCanonicalAllowMissing(originAbs); ok {
			originCanon = c
		}
		rid := q.OriginRootID
		if rid == "" {
			rid = originRootID(originCanon, originAbs, ctx.roots)
		}
		if r := findRootByID(ctx.roots, rid); r != nil {
			targetRoot = *r
			haveOriginRoot = true
		}
	}
	if workspaceSymbol && q.RootFilter != "" {
		if r := findRootByID(ctx.roots, q.RootFilter); r != nil {
			targetRoot = *r
			haveOriginRoot = true
		} else {
			return nil
		}
	}
	if !haveOriginRoot {
		if r := findRootByID(ctx.roots, "root-0"); r != nil {
			targetRoot = *r
		} else if len(ctx.roots) > 0 {
			targetRoot = ctx.roots[0]
		}
	}
	rootIn := func(roots []symbolRoot, id string) bool {
		for _, r := range roots {
			if r.ID == id {
				return true
			}
		}
		return false
	}
	var out []lspSelection
	for i := range cfg.Servers {
		srv := cfg.Servers[i]
		if !workspaceSymbol && lang != "" && !srv.Languages[lang] {
			continue
		}
		allowed := lspServerAllowedRoots(&srv, ctx.roots)
		if len(allowed) == 0 {
			continue
		}
		var primary symbolRoot
		switch {
		case workspaceSymbol:
			if q.RootFilter != "" {
				if !rootIn(allowed, targetRoot.ID) {
					continue
				}
				primary = targetRoot
			} else if r := findRootByID(allowed, "root-0"); r != nil {
				primary = *r
			} else {
				primary = allowed[0]
			}
		case q.OriginPath != "":
			if haveOriginRoot && !rootIn(allowed, targetRoot.ID) {
				continue
			}
			if haveOriginRoot {
				primary = targetRoot
			} else {
				primary = allowed[0]
			}
		default:
			primary = allowed[0]
		}
		out = append(out, lspSelection{server: srv, root: primary, allowedRoots: allowed})
	}
	return out
}

func lspErrStatus(err error, prov *ProviderStatus) {
	prov.ID = "lsp"
	prov.Tier = 0
	prov.Candidates = 0
	switch {
	case errors.Is(err, errLSPDenied):
		prov.State, prov.Reason = "denied", "not_host_authorized"
	case errors.Is(err, errLSPNotConfigured):
		prov.State, prov.Reason = "unavailable", "not_configured"
	case errors.Is(err, errLSPDisabled):
		prov.State, prov.Reason = "unavailable", "disabled"
	case errors.Is(err, errLSPUnsupported):
		prov.State, prov.Reason = "unsupported", "language"
	case errors.Is(err, errLSPCancelled):
		prov.State, prov.Reason = "cancelled", "query_cancelled"
	case errors.Is(err, errLSPTimeout):
		prov.State, prov.Reason = "timed_out", "provider_timeout"
	case errors.Is(err, errLSPBufferUnnamed):
		prov.State, prov.Reason = "skipped", "buffer_unnamed"
	default:
		prov.State, prov.Reason = "failed", "provider_error"
	}
}

func lspHandleRequestError(ctx *symbolQueryCtx, sel lspSelection, proc *lspProc, err error) error {
	if ctx != nil && ctx.lspMgr != nil && proc != nil {
		switch {
		case errors.Is(err, errLSPTimeout), errors.Is(err, errLSPFailed):
			ctx.lspMgr.noteProcessFailure(proc, true)
		}
	}
	return err
}

func lspOriginAbs(ctx *symbolQueryCtx, q SymbolQuery) string {
	raw := strings.TrimSpace(q.OriginPath)
	if raw == "" || ctx == nil {
		return ""
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	return filepath.Clean(filepath.Join(ctx.workAbs, filepath.FromSlash(raw)))
}

func lspBufferAbs(ctx *symbolQueryCtx, name string) string {
	if name == "" || strings.HasPrefix(name, "*") || ctx == nil {
		return ""
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Clean(filepath.Join(ctx.workAbs, filepath.FromSlash(name)))
}

func lspPathMatches(ctx *symbolQueryCtx, bufName, abs, canon string) bool {
	babs := lspBufferAbs(ctx, bufName)
	if babs == "" {
		return false
	}
	if babs == abs {
		return true
	}
	if canon != "" && babs == canon {
		return true
	}
	if c, ok := resolveCanonicalAllowMissing(babs); ok && canon != "" && c == canon {
		return true
	}
	return false
}

func lspTextForAbs(ctx *symbolQueryCtx, abs string) (string, bool) {
	if abs == "" || servicePathHasControl(abs) {
		return "", false
	}
	canon := abs
	if c, ok := resolveCanonicalAllowMissing(abs); ok {
		canon = c
	}
	// Open editable buffers shadow disk (unsaved text overlay per 075/065).
	if ctx != nil {
		for _, b := range ctx.buffers {
			if lspPathMatches(ctx, b.Name, abs, canon) {
				if len(b.Text) <= symbolMaxSourceBytes {
					return b.Text, true
				}
				return "", false
			}
		}
	}
	data, err := readPathBounded(abs, symbolMaxSourceBytes)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func lspIsOpenBuffer(ctx *symbolQueryCtx, abs, canon string) bool {
	if ctx == nil {
		return false
	}
	for _, b := range ctx.buffers {
		if lspPathMatches(ctx, b.Name, abs, canon) {
			return true
		}
	}
	return false
}

func lspBuildDocs(ctx *symbolQueryCtx, sel lspSelection, q SymbolQuery) []lspDocEntry {
	if ctx == nil {
		return nil
	}
	byURI := map[string]lspDocEntry{}
	add := func(pathRaw, text string) {
		if pathRaw == "" || strings.HasPrefix(pathRaw, "*") || len(text) == 0 || len(text) > symbolMaxSourceBytes {
			return
		}
		lang := indexLanguageForPath(pathRaw)
		if lang == "" || !sel.server.Languages[lang] {
			return
		}
		lid := lspLanguageIDForPath(pathRaw)
		if lid == "" {
			return
		}
		abs := lspBufferAbs(ctx, pathRaw)
		if abs == "" || servicePathHasControl(abs) {
			return
		}
		uri := lspURIFromPath(abs)
		byURI[uri] = lspDocEntry{uri: uri, languageID: lid, text: text, hash: sha256Hex([]byte(text))}
	}
	for i, b := range ctx.buffers {
		if i >= 256 {
			break
		}
		add(b.Name, b.Text)
	}
	if q.OriginPath != "" {
		abs := lspOriginAbs(ctx, q)
		if abs != "" && !servicePathHasControl(abs) {
			uri := lspURIFromPath(abs)
			if _, ok := byURI[uri]; !ok {
				if text, ok := lspTextForAbs(ctx, abs); ok {
					add(q.OriginPath, text)
				}
			}
		}
	}
	out := make([]lspDocEntry, 0, len(byURI))
	for _, e := range byURI {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].uri < out[j].uri })
	if len(out) > 256 {
		out = out[:256]
	}
	return out
}

func lspSyncDocs(ctx *symbolQueryCtx, sel lspSelection, proc *lspProc, q SymbolQuery) error {
	if proc == nil {
		return errLSPFailed
	}
	docs := lspBuildDocs(ctx, sel, q)
	if err := proc.syncDocuments(ctx, docs); err != nil {
		switch {
		case errors.Is(err, errLSPTimeout), errors.Is(err, errLSPFailed):
			ctx.lspMgr.noteProcessFailure(proc, true)
		}
		return err
	}
	return nil
}

/* ------------------------------------------------------------------------- */
/* URI/path mapping and candidate enrichment */

func lspAbsToCandidatePath(ctx *symbolQueryCtx, q SymbolQuery, abs string) (pathStr, rootID, rootPath, rootRel, canon string, ok bool) {
	if ctx == nil || abs == "" || len(abs) > 4096 || servicePathHasControl(abs) {
		return "", "", "", "", "", false
	}
	abs = filepath.Clean(abs)
	if len(abs) >= 2 && isAlphaASCII(abs[0]) && abs[1] == ':' {
		return "", "", "", "", "", false
	}
	canon = abs
	if c, cok := resolveCanonicalAllowMissing(abs); cok {
		canon = c
	}
	ownerIdx := -1
	ownerLen := -1
	for i, r := range ctx.roots {
		base := r.Canon
		if base == "" {
			base = r.Abs
		}
		if pathInsideCanonical(base, canon) && len(base) > ownerLen {
			ownerIdx = i
			ownerLen = len(base)
		}
	}
	usedLexical := false
	if ownerIdx < 0 {
		for i, r := range ctx.roots {
			if pathInsideCanonical(r.Abs, abs) && len(r.Abs) > ownerLen {
				ownerIdx = i
				ownerLen = len(r.Abs)
			}
		}
		usedLexical = ownerIdx >= 0
	}
	if ownerIdx >= 0 {
		owner := ctx.roots[ownerIdx]
		baseWork, target := ctx.workCanon, canon
		if usedLexical {
			baseWork, target = ctx.workAbs, abs
		}
		if baseWork == "" {
			baseWork = ctx.workAbs
		}
		rel, err := filepath.Rel(baseWork, target)
		if err != nil || rel == "." {
			return "", "", "", "", "", false
		}
		pathStr = filepath.ToSlash(rel)
		baseRoot := owner.Canon
		if usedLexical || baseRoot == "" {
			baseRoot = owner.Abs
		}
		rrel, rerr := filepath.Rel(baseRoot, target)
		if rerr != nil || rrel == "." || strings.HasPrefix(filepath.ToSlash(rrel), "..") {
			rootRel = filepath.ToSlash(filepath.Base(abs))
		} else {
			rootRel = filepath.ToSlash(rrel)
		}
		rootID = owner.ID
		rootPath = owner.Alias
	} else {
		rid := q.OriginRootID
		if rid == "" || findRootByID(ctx.roots, rid) == nil {
			rid = originRootID(canon, abs, ctx.roots)
		}
		owner := findRootByID(ctx.roots, rid)
		if owner == nil && len(ctx.roots) > 0 {
			owner = &ctx.roots[0]
		}
		if owner == nil {
			return "", "", "", "", "", false
		}
		rootID = owner.ID
		rootPath = owner.Alias
		originAbs := lspOriginAbs(ctx, q)
		if originAbs != "" && originAbs == abs && strings.TrimSpace(q.OriginPath) != "" {
			if filepath.IsAbs(q.OriginPath) {
				pathStr = filepath.ToSlash(abs)
			} else if rel, err := filepath.Rel(ctx.workAbs, abs); err == nil {
				pathStr = filepath.ToSlash(rel)
			} else {
				pathStr = filepath.ToSlash(filepath.Clean(q.OriginPath))
			}
		} else if rel, err := filepath.Rel(ctx.workAbs, abs); err == nil && rel != "." {
			pathStr = filepath.ToSlash(rel)
		} else {
			pathStr = filepath.ToSlash(abs)
		}
		rootRel = filepath.ToSlash(filepath.Base(abs))
	}
	if pathStr == "" || pathStr == "." || len(pathStr) > 4096 || servicePathHasControl(pathStr) {
		return "", "", "", "", "", false
	}
	if len(pathStr) >= 2 && isAlphaASCII(pathStr[0]) && pathStr[1] == ':' {
		return "", "", "", "", "", false
	}
	return pathStr, rootID, rootPath, rootRel, canon, true
}

type lspFileParse struct {
	text     string
	lines    []string
	have     bool
	parsed   indexParseResult
	parsedOK bool
}

type lspParseState struct {
	ctx       *symbolQueryCtx
	q         SymbolQuery
	op        string
	sel       lspSelection
	includeD  bool
	files     map[string]*lspFileParse
	bytesRead int64
}

func newLSPParseState(ctx *symbolQueryCtx, q SymbolQuery, op string, sel lspSelection) *lspParseState {
	return &lspParseState{
		ctx: ctx, q: q, op: op, sel: sel,
		includeD: q.IncludeDeclaration,
		files:    make(map[string]*lspFileParse),
	}
}

func lspSplitLines(text string) []string {
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func (st *lspParseState) file(abs string) *lspFileParse {
	if f, ok := st.files[abs]; ok {
		return f
	}
	f := &lspFileParse{}
	st.files[abs] = f
	if st.bytesRead >= lspMaxScopeReadBytes {
		return f
	}
	text, ok := lspTextForAbs(st.ctx, abs)
	if !ok {
		return f
	}
	if int64(len(text)) > lspMaxScopeReadBytes-st.bytesRead {
		return f
	}
	st.bytesRead += int64(len(text))
	f.text = text
	f.have = true
	f.lines = lspSplitLines(text)
	if lang := indexLanguageForPath(abs); lang != "" {
		f.parsed = parseSourceIndex(lang, text)
		f.parsedOK = true
	}
	return f
}

func lspUTF16ToRuneCol(line string, utf16Pos int) int {
	if utf16Pos <= 0 {
		return 0
	}
	col := 0
	units := 0
	for _, r := range line {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > utf16Pos {
			return col
		}
		units += w
		col++
		if units == utf16Pos {
			return col
		}
	}
	return col
}

func lspIdentifierAt(text string, line1, col1 int) string {
	if text == "" || line1 < 1 || col1 < 1 {
		return ""
	}
	lines := strings.Split(text, "\n")
	if line1 > len(lines) {
		return ""
	}
	line := strings.TrimSuffix(lines[line1-1], "\r")
	runes := []rune(line)
	idx := col1 - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(runes) {
		idx = len(runes) - 1
	}
	if idx < 0 {
		return ""
	}
	isIdent := func(r rune) bool {
		return r == '_' || r == '.' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
	}
	if !isIdent(runes[idx]) {
		if idx+1 < len(runes) && isIdent(runes[idx+1]) {
			idx++
		} else if idx-1 >= 0 && isIdent(runes[idx-1]) {
			idx--
		} else {
			return ""
		}
	}
	start := idx
	for start > 0 && isIdent(runes[start-1]) {
		start--
	}
	end := idx
	for end+1 < len(runes) && isIdent(runes[end+1]) {
		end++
	}
	return safeSymbolText(string(runes[start:end+1]), symbolMaxCandidateName)
}

func lspSymbolKindFromCode(code int) string {
	switch code {
	case 2:
		return normalizeSymbolKind("module")
	case 3:
		return "namespace"
	case 4:
		return normalizeSymbolKind("package")
	case 5:
		return "class"
	case 6, 9:
		return "method"
	case 7:
		return "property"
	case 8:
		return "field"
	case 10:
		return "enum"
	case 11:
		return "interface"
	case 12:
		return "function"
	case 13:
		return "variable"
	case 14, 22:
		return "constant"
	case 23:
		return "struct"
	case 24:
		return "variable"
	case 26:
		return "type"
	}
	return "unknown"
}

func (st *lspParseState) enrichFromParse(c *SymbolCandidate, f *lspFileParse, name string, line, col int, defaultKind, defaultRole string) {
	c.Kind, c.Role, c.Scope, c.ScopeKind = defaultKind, defaultRole, "", ""
	if f == nil || !f.parsedOK {
		return
	}
	bestSym, bestSymDist := -1, 1<<30
	for i, s := range f.parsed.Symbols {
		if s.Name != name || s.Line != line {
			continue
		}
		d := s.Col - col
		if d < 0 {
			d = -d
		}
		if d < bestSymDist && d <= len(name)+2 {
			bestSymDist = d
			bestSym = i
		}
	}
	bestRef, bestRefDist := -1, 1<<30
	for i, r := range f.parsed.Refs {
		if r.Name != name || r.Line != line {
			continue
		}
		d := r.Col - col
		if d < 0 {
			d = -d
		}
		if d < bestRefDist && d <= len(name)+2 {
			bestRefDist = d
			bestRef = i
		}
	}
	if st.op == "references" {
		if bestSym >= 0 && st.includeD && (bestSymDist <= bestRefDist || bestRef < 0) {
			sym := f.parsed.Symbols[bestSym]
			if sym.Role == "definition" || sym.Role == "declaration" {
				c.Role = sym.Role
			}
		}
		if c.Role == "reference" {
			if bestRef >= 0 {
				c.Scope = safeSymbolText(f.parsed.Refs[bestRef].Scope, symbolMaxScopeBytes)
			}
			bestKind := ""
			for _, s := range f.parsed.Symbols {
				if s.Name == name {
					if s.Kind == "function" || s.Kind == "method" {
						bestKind = s.Kind
						break
					}
					if bestKind == "" && s.Kind != "" && s.Kind != "unknown" {
						bestKind = s.Kind
					}
				}
			}
			if bestKind != "" {
				c.Kind = bestKind
			} else if c.Kind == "unknown" {
				c.Kind = defaultKind
			}
		}
		return
	}
	if bestSym >= 0 {
		sym := f.parsed.Symbols[bestSym]
		if sym.Kind != "" {
			c.Kind = sym.Kind
		}
		if sym.Role == "definition" || sym.Role == "declaration" {
			c.Role = sym.Role
		}
		c.Scope = safeSymbolText(sym.Scope, symbolMaxScopeBytes)
		c.ScopeKind = normalizeSymbolKind(sym.ScopeKind)
		if c.ScopeKind == "unknown" {
			c.ScopeKind = ""
		}
		return
	}
	if bestRef >= 0 {
		if c.Kind == "unknown" {
			bestKind := ""
			for _, s := range f.parsed.Symbols {
				if s.Name == name {
					bestKind = s.Kind
					break
				}
			}
			if bestKind != "" {
				c.Kind = bestKind
			}
		}
		c.Scope = safeSymbolText(f.parsed.Refs[bestRef].Scope, symbolMaxScopeBytes)
	}
}

type lspRawLocation struct {
	uri       string
	startLine int
	startChar int
	endLine   int
	endChar   int
	hasRange  bool
}

type lspRawSymbol struct {
	name          string
	kind          int
	containerName string
	loc           lspRawLocation
}

func lspRawLocationFromObject(obj map[string]json.RawMessage) (lspRawLocation, bool) {
	var loc lspRawLocation
	if rawURI, ok := obj["uri"]; ok {
		if json.Unmarshal(rawURI, &loc.uri) != nil {
			return loc, false
		}
	} else if rawTarget, ok := obj["targetUri"]; ok {
		if json.Unmarshal(rawTarget, &loc.uri) != nil {
			return loc, false
		}
	} else {
		return loc, false
	}
	var rangeRaw json.RawMessage
	if r, ok := obj["targetSelectionRange"]; ok {
		rangeRaw = r
	} else if r, ok := obj["range"]; ok {
		rangeRaw = r
	} else if r, ok := obj["targetRange"]; ok {
		rangeRaw = r
	}
	if len(rangeRaw) > 0 && string(rangeRaw) != "null" {
		var r struct {
			Start struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"start"`
			End struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"end"`
		}
		if json.Unmarshal(rangeRaw, &r) == nil {
			loc.startLine, loc.startChar = r.Start.Line, r.Start.Character
			loc.endLine, loc.endChar = r.End.Line, r.End.Character
			loc.hasRange = true
		}
	}
	if loc.startLine < 0 || loc.startChar < 0 || loc.startLine > 10_000_000 || loc.startChar > 10_000_000 {
		return loc, false
	}
	return loc, true
}

func lspDecodeLocationResult(raw json.RawMessage) []lspRawLocation {
	if len(raw) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '[' {
		var arr []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil
		}
		out := make([]lspRawLocation, 0, len(arr))
		for i, obj := range arr {
			if i >= lspMaxResultItems {
				break
			}
			if loc, ok := lspRawLocationFromObject(obj); ok {
				out = append(out, loc)
			}
		}
		return out
	}
	if trimmed[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil
		}
		if itemsRaw, ok := obj["items"]; ok {
			return lspDecodeLocationResult(itemsRaw)
		}
		if loc, ok := lspRawLocationFromObject(obj); ok {
			return []lspRawLocation{loc}
		}
	}
	return nil
}

func lspDecodeWorkspaceSymbols(raw json.RawMessage) []lspRawSymbol {
	if len(raw) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil
		}
		if itemsRaw, ok := obj["items"]; ok {
			return lspDecodeWorkspaceSymbols(itemsRaw)
		}
		return nil
	}
	var arr []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil
	}
	out := make([]lspRawSymbol, 0, len(arr))
	for i, obj := range arr {
		if i >= lspMaxResultItems {
			break
		}
		var sym lspRawSymbol
		if n, ok := obj["name"]; ok {
			_ = json.Unmarshal(n, &sym.name)
		}
		if k, ok := obj["kind"]; ok {
			_ = json.Unmarshal(k, &sym.kind)
		}
		if cn, ok := obj["containerName"]; ok {
			_ = json.Unmarshal(cn, &sym.containerName)
		}
		locRaw, ok := obj["location"]
		if !ok {
			continue
		}
		var locObj map[string]json.RawMessage
		if json.Unmarshal(locRaw, &locObj) != nil {
			continue
		}
		loc, lok := lspRawLocationFromObject(locObj)
		if !lok {
			continue
		}
		sym.loc = loc
		out = append(out, sym)
	}
	return out
}

func (st *lspParseState) mapLocation(loc lspRawLocation, name, defaultKind, defaultRole string, kindKnown bool) (SymbolCandidate, bool) {
	abs, ok := lspPathFromURI(loc.uri)
	if !ok {
		return SymbolCandidate{}, false
	}
	pathStr, rootID, rootPath, rootRel, canon, ok := lspAbsToCandidatePath(st.ctx, st.q, abs)
	if !ok {
		return SymbolCandidate{}, false
	}
	line := loc.startLine + 1
	col := loc.startChar + 1
	f := st.file(abs)
	if f != nil && f.have {
		if loc.startLine >= 0 && loc.startLine < len(f.lines) {
			col = lspUTF16ToRuneCol(f.lines[loc.startLine], loc.startChar) + 1
		}
	}
	if name == "" {
		if f != nil && f.have {
			name = lspIdentifierAt(f.text, line, col)
		}
		if name == "" {
			name = st.q.Word
		}
	}
	name = safeSymbolText(name, symbolMaxCandidateName)
	if name == "" || line < 1 || col < 1 {
		return SymbolCandidate{}, false
	}
	c := SymbolCandidate{
		Name: name, Provider: "lsp", ProviderDetail: "lsp:" + st.sel.server.ID,
		Path: pathStr, RootID: rootID, RootPath: rootPath, RootRelPath: rootRel,
		Line: line, Col: col, Buffer: lspIsOpenBuffer(st.ctx, abs, canon),
	}
	if f != nil && f.have {
		if loc.hasRange && loc.endLine >= loc.startLine {
			endLine := loc.endLine + 1
			endCol := loc.endChar + 1
			if loc.endLine < len(f.lines) {
				endCol = lspUTF16ToRuneCol(f.lines[loc.endLine], loc.endChar) + 1
			}
			if endLine > line || (endLine == line && endCol >= col) {
				c.EndLine, c.EndCol = endLine, endCol
			}
		}
	}
	st.enrichFromParse(&c, f, name, line, col, defaultKind, defaultRole)
	if kindKnown {
		// WorkspaceSymbol carries an explicit LSP SymbolKind; keep it primary
		// while enriching scope/role from the parsed document when available.
		if defaultKind != "" && defaultKind != "unknown" {
			c.Kind = defaultKind
		}
	}
	if c.Kind == "" {
		c.Kind = "unknown"
	}
	if c.Role == "" {
		c.Role = defaultRole
	}
	if c.Scope != "" {
		c.Scope = safeSymbolText(c.Scope, symbolMaxScopeBytes)
	}
	c.absPath = canon
	c.canonPath = canon
	return c, true
}

func (st *lspParseState) parseLocations(raw json.RawMessage, name string, defaultRole string, exactName string) []SymbolCandidate {
	locs := lspDecodeLocationResult(raw)
	out := make([]SymbolCandidate, 0, len(locs))
	for _, loc := range locs {
		nm := name
		if st.op == "workspace-symbol" && exactName != "" {
			// exactName path handled separately by workspace parser
		}
		c, ok := st.mapLocation(loc, nm, "unknown", defaultRole, false)
		if !ok {
			continue
		}
		if exactName != "" && c.Name != exactName {
			continue
		}
		if st.op == "references" && !st.includeD {
			c.Role = "reference"
		}
		out = append(out, c)
	}
	if len(out) > lspMaxResultItems {
		out = out[:lspMaxResultItems]
	}
	return out
}

func (st *lspParseState) parseWorkspaceSymbols(raw json.RawMessage, exactName string) []SymbolCandidate {
	syms := lspDecodeWorkspaceSymbols(raw)
	out := make([]SymbolCandidate, 0, len(syms))
	for _, sym := range syms {
		name := safeSymbolText(sym.name, symbolMaxCandidateName)
		if name == "" {
			continue
		}
		if exactName != "" && name != exactName {
			continue
		}
		kind := lspSymbolKindFromCode(sym.kind)
		c, ok := st.mapLocation(sym.loc, name, kind, "definition", true)
		if !ok {
			continue
		}
		if c.Kind == "unknown" && sym.kind > 0 {
			c.NativeKind = fmt.Sprintf("lsp-kind-%d", sym.kind)
		}
		if cn := safeSymbolText(sym.containerName, symbolMaxScopeBytes); cn != "" && c.Scope == "" {
			c.Scope = cn
		}
		if st.q.RootFilter != "" && c.RootID != st.q.RootFilter {
			continue
		}
		if len(st.q.KindFilter) > 0 {
			okKind := false
			for _, kf := range st.q.KindFilter {
				if normalizeSymbolKind(kf) == c.Kind {
					okKind = true
					break
				}
			}
			if !okKind {
				continue
			}
		}
		if st.q.ScopeFilter != "" && !strings.Contains(strings.ToLower(c.Scope), strings.ToLower(st.q.ScopeFilter)) {
			continue
		}
		out = append(out, c)
	}
	if len(out) > lspMaxResultItems {
		out = out[:lspMaxResultItems]
	}
	return out
}

func lspApplyRanking(c *SymbolCandidate, origin symbolOrigin, op string) {
	c.impMatch = 0
	if origin.imports != nil && c.canonPath != "" {
		if m, ok := origin.imports[c.canonPath]; ok {
			c.impMatch = m
		} else {
			for k, v := range origin.imports {
				if strings.HasSuffix(k, "/") && pathInsideCanonical(strings.TrimSuffix(k, "/"), c.canonPath) && v > c.impMatch {
					c.impMatch = v
				}
			}
		}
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

func lspFinalizeCandidates(ctx *symbolQueryCtx, q SymbolQuery, op string, cands []SymbolCandidate) []SymbolCandidate {
	if len(cands) == 0 {
		return cands
	}
	origin := buildOriginContext(ctx, q)
	seen := map[string]bool{}
	out := make([]SymbolCandidate, 0, len(cands))
	for i := range cands {
		c := cands[i]
		key := candidateIdentity(c)
		if seen[key] {
			continue
		}
		seen[key] = true
		lspApplyRanking(&c, origin, op)
		out = append(out, c)
	}
	rankSymbolCandidates(out, origin)
	return out
}

/* ------------------------------------------------------------------------- */
/* Provider operations */

func lspSendRequest(ctx *symbolQueryCtx, sel lspSelection, proc *lspProc, method string, params any) (json.RawMessage, error) {
	raw, err := proc.request(ctx, method, params)
	if err != nil {
		return nil, lspHandleRequestError(ctx, sel, proc, err)
	}
	return raw, nil
}

func (p *lspProvider) Definition(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	st, err, sels := lspProviderEligibility(ctx, q, "definition")
	_ = st
	if err != nil {
		return nil, err
	}
	sel := sels[0]
	proc, err := ctx.lspMgr.ensureProc(ctx, sel)
	if err != nil {
		return nil, err
	}
	explicit := !q.PositionQuery || q.OriginPath == ""
	abs := lspOriginAbs(ctx, q)
	if !explicit {
		if !proc.caps.definition {
			return nil, errLSPUnsupported
		}
		if abs == "" || servicePathHasControl(abs) {
			return nil, errLSPUnsupported
		}
	} else {
		if !proc.caps.workspaceSymbol {
			return nil, errLSPUnsupported
		}
	}
	if err := lspSyncDocs(ctx, sel, proc, q); err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if !explicit {
		line := q.OriginLine
		col := q.OriginCol
		if line < 1 {
			line = 1
		}
		if col < 1 {
			col = 1
		}
		text, haveText := lspTextForAbs(ctx, abs)
		utf16Char := col - 1
		if haveText {
			lines := lspSplitLines(text)
			if line-1 < len(lines) {
				utf16Char = lspRuneToUTF16Col(lines[line-1], col-1)
			}
		}
		params := map[string]any{
			"textDocument": map[string]any{"uri": lspURIFromPath(abs)},
			"position":     map[string]any{"line": line - 1, "character": utf16Char},
		}
		raw, err = lspSendRequest(ctx, sel, proc, "textDocument/definition", params)
		if err != nil {
			return nil, err
		}
	} else {
		params := map[string]any{"query": q.Word}
		raw, err = lspSendRequest(ctx, sel, proc, "workspace/symbol", params)
		if err != nil {
			return nil, err
		}
	}
	ps := newLSPParseState(ctx, q, "definition", sel)
	var cands []SymbolCandidate
	if explicit {
		cands = ps.parseWorkspaceSymbols(raw, q.Word)
	} else {
		cands = ps.parseLocations(raw, q.Word, "definition", "")
	}
	return lspFinalizeCandidates(ctx, q, "definition", cands), nil
}

func lspRuneToUTF16Col(line string, runeIdx int) int {
	if runeIdx <= 0 {
		return 0
	}
	units := 0
	idx := 0
	for _, r := range line {
		if idx >= runeIdx {
			break
		}
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		idx++
	}
	return units
}

func lspFirstExactSymbolLocation(raw json.RawMessage, exact string) (lspRawLocation, bool) {
	for _, sym := range lspDecodeWorkspaceSymbols(raw) {
		if safeSymbolText(sym.name, symbolMaxCandidateName) == exact {
			return sym.loc, true
		}
	}
	return lspRawLocation{}, false
}

func (p *lspProvider) References(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	_, err, sels := lspProviderEligibility(ctx, q, "references")
	if err != nil {
		return nil, err
	}
	sel := sels[0]
	proc, err := ctx.lspMgr.ensureProc(ctx, sel)
	if err != nil {
		return nil, err
	}
	explicit := !q.PositionQuery || q.OriginPath == ""
	if !proc.caps.references {
		return nil, errLSPUnsupported
	}
	if explicit && !proc.caps.workspaceSymbol {
		return nil, errLSPUnsupported
	}
	if err := lspSyncDocs(ctx, sel, proc, q); err != nil {
		return nil, err
	}
	var uri string
	var line, char int
	includeDecl := q.IncludeDeclaration
	if !explicit {
		abs := lspOriginAbs(ctx, q)
		if abs == "" || servicePathHasControl(abs) {
			return nil, errLSPUnsupported
		}
		uri = lspURIFromPath(abs)
		line = q.OriginLine - 1
		char = q.OriginCol - 1
		if line < 0 || char < 0 {
			return nil, errLSPUnsupported
		}
		if text, ok := lspTextForAbs(ctx, abs); ok {
			lines := lspSplitLines(text)
			if line < len(lines) {
				char = lspRuneToUTF16Col(lines[line], q.OriginCol-1)
			}
		}
	} else {
		raw, werr := lspSendRequest(ctx, sel, proc, "workspace/symbol", map[string]any{"query": q.Word})
		if werr != nil {
			return nil, werr
		}
		loc, ok := lspFirstExactSymbolLocation(raw, q.Word)
		if !ok {
			return nil, nil
		}
		abs, ok := lspPathFromURI(loc.uri)
		if !ok {
			return nil, nil
		}
		uri = lspURIFromPath(abs)
		line = loc.startLine
		char = loc.startChar
		// Ensure the target document is synced before requesting references.
		if text, okT := lspTextForAbs(ctx, abs); okT {
			if lid := lspLanguageIDForPath(abs); lid != "" {
				ent := lspDocEntry{uri: uri, languageID: lid, text: text, hash: sha256Hex([]byte(text))}
				if serr := proc.syncDocuments(ctx, []lspDocEntry{ent}); serr != nil {
					return nil, lspHandleRequestError(ctx, sel, proc, serr)
				}
			}
		}
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": line, "character": char},
		"context":      map[string]any{"includeDeclaration": includeDecl},
	}
	raw, err := lspSendRequest(ctx, sel, proc, "textDocument/references", params)
	if err != nil {
		return nil, err
	}
	ps := newLSPParseState(ctx, q, "references", sel)
	cands := ps.parseLocations(raw, q.Word, "reference", "")
	if !includeDecl {
		for i := range cands {
			cands[i].Role = "reference"
		}
	} else {
		// Locations that the parse did not classify remain references.
		for i := range cands {
			if cands[i].Role != "definition" && cands[i].Role != "declaration" {
				cands[i].Role = "reference"
			}
		}
	}
	return lspFinalizeCandidates(ctx, q, "references", cands), nil
}

func (p *lspProvider) WorkspaceSymbols(ctx *symbolQueryCtx, q SymbolQuery) ([]SymbolCandidate, error) {
	_, err, sels := lspProviderEligibility(ctx, q, "workspace-symbol")
	if err != nil {
		return nil, err
	}
	var all []SymbolCandidate
	var firstErr error
	var firstTimeout bool
	successes := 0
	for _, sel := range sels {
		if ctx.cancelled() || ctx.stopped() {
			return nil, errLSPCancelled
		}
		proc, perr := ctx.lspMgr.ensureProc(ctx, sel)
		if perr != nil {
			if errors.Is(perr, errLSPCancelled) {
				return nil, perr
			}
			if firstErr == nil || errors.Is(perr, errLSPTimeout) {
				firstErr = perr
				firstTimeout = errors.Is(perr, errLSPTimeout)
			}
			ctx.lspPartial = true
			continue
		}
		if !proc.caps.workspaceSymbol {
			if firstErr == nil {
				firstErr = errLSPUnsupported
			}
			ctx.lspPartial = true
			continue
		}
		if serr := lspSyncDocs(ctx, sel, proc, q); serr != nil {
			if errors.Is(serr, errLSPCancelled) {
				return nil, serr
			}
			if firstErr == nil || errors.Is(serr, errLSPTimeout) {
				firstErr = serr
				firstTimeout = errors.Is(serr, errLSPTimeout)
			}
			ctx.lspPartial = true
			continue
		}
		raw, rerr := lspSendRequest(ctx, sel, proc, "workspace/symbol", map[string]any{"query": q.QueryText})
		if rerr != nil {
			if errors.Is(rerr, errLSPCancelled) {
				return nil, rerr
			}
			if firstErr == nil || errors.Is(rerr, errLSPTimeout) {
				firstErr = rerr
				firstTimeout = errors.Is(rerr, errLSPTimeout)
			}
			ctx.lspPartial = true
			continue
		}
		successes++
		ps := newLSPParseState(ctx, q, "workspace-symbol", sel)
		cands := ps.parseWorkspaceSymbols(raw, "")
		all = append(all, cands...)
		if len(all) >= lspMaxResultItems {
			all = all[:lspMaxResultItems]
			break
		}
	}
	if len(all) == 0 && firstErr != nil {
		return nil, firstErr
	}
	if firstErr != nil {
		ctx.lspPartial = true
		_ = firstTimeout
		_ = successes
	}
	if len(all) > lspMaxResultItems {
		all = all[:lspMaxResultItems]
	}
	return lspFinalizeCandidates(ctx, q, "workspace-symbol", all), nil
}
