package logic

import (
	"path/filepath"
	"strings"
)

/* ------------------------------------------------------------------------- */
/* Service hooks for the live symbol index provider and new ops (todo 067) */

func (s *contextService) ensureSymbolIndex(roots []symbolRoot) *symbolIndex {
	if s == nil {
		return nil
	}
	cfg := s.symbolLSPConfigCached()
	s.symbolIndexMu.Lock()
	defer s.symbolIndexMu.Unlock()
	if s.symbolIndex == nil {
		workAbs := "."
		if s.core != nil && s.core.WorkRoot != "" {
			workAbs = s.core.WorkRoot
		}
		workAbs, _ = absCleanPath(workAbs)
		workCanon := workAbs
		for _, r := range roots {
			if r.ID == "root-0" {
				workCanon = r.Canon
				break
			}
		}
		s.symbolIndex = newSymbolIndex(workAbs, workCanon, s.contextID, roots)
		if cfg != nil {
			s.symbolIndex.cacheEnabled = cfg.CacheEnabled
		}
	}
	return s.symbolIndex
}

// symbolIndexLifecycleStatus exposes safe additive count-only diagnostics for
// the live index and cache (no paths, option values, query text or source).
func (s *contextService) symbolIndexLifecycleStatus() map[string]any {
	out := map[string]any{
		"active": false, "revision": 0, "files": 0, "symbols": 0,
		"bytes_scanned": 0, "truncated": false, "cache_enabled": true,
		"cache_warm": false, "cache_removed": 0,
	}
	if s == nil {
		return out
	}
	cfg := s.symbolLSPConfigCached()
	if cfg != nil {
		out["cache_enabled"] = cfg.CacheEnabled
	}
	idx := s.currentSymbolIndex()
	if idx == nil {
		return out
	}
	st := idx.statsSnapshot()
	for _, k := range []string{"active", "revision", "files", "symbols", "bytes_scanned",
		"truncated", "cache_enabled", "cache_warm", "cache_removed"} {
		if v, ok := st[k]; ok {
			out[k] = v
		}
	}
	if sk, ok := st["skipped"].(map[string]any); ok && len(sk) > 0 {
		out["skipped"] = sk
	}
	return out
}

func (s *contextService) currentSymbolIndexRevision() int {
	if s == nil {
		return 0
	}
	s.symbolIndexMu.Lock()
	idx := s.symbolIndex
	s.symbolIndexMu.Unlock()
	if idx == nil {
		return 0
	}
	return idx.revisionNow()
}

func (s *contextService) currentSymbolIndex() *symbolIndex {
	if s == nil {
		return nil
	}
	s.symbolIndexMu.Lock()
	idx := s.symbolIndex
	s.symbolIndexMu.Unlock()
	return idx
}

// captureSymbolBuffers snapshots open editable buffer string headers on the
// serialized service loop. Go strings are immutable so this is cheap; parsing
// happens off-loop on the query/index workers.
func (s *contextService) captureSymbolBuffers() []symbolBufferSnapshot {
	if s == nil || s.core == nil {
		return nil
	}
	out := make([]symbolBufferSnapshot, 0, len(s.core.Buffers))
	for _, b := range s.core.Buffers {
		if b == nil || b.Name == "" || strings.HasPrefix(b.Name, "*") {
			continue
		}
		if indexLanguageForPath(b.Name) == "" {
			continue
		}
		if b.textLen() > symbolIndexMaxOverlayBytes {
			continue
		}
		out = append(out, symbolBufferSnapshot{Name: b.Name, Text: b.text(), Modified: b.Modified})
		if len(out) >= 256 {
			break
		}
	}
	return out
}

func (s *contextService) scheduleSymbolIndexRefresh() {
	if s == nil {
		return
	}
	idx := s.currentSymbolIndex()
	if idx == nil {
		return
	}
	if !idx.beginWatch() {
		return
	}
	roots := s.activeSymbolRoots()
	workAbs, _ := absCleanPath(s.dirWorkAbs())
	ctx := &symbolQueryCtx{
		workAbs: workAbs, roots: roots, index: idx, contextID: s.contextID,
		stopCh: s.stopCh, buffersSet: false,
	}
	ctx.workCanon = ctx.workAbs
	for _, r := range ctx.roots {
		if r.ID == "root-0" {
			ctx.workCanon = r.Canon
			break
		}
	}
	s.symbolWG.Add(1)
	go func() {
		defer s.symbolWG.Done()
		defer idx.endWatch()
		_ = idx.ensureSynced(ctx)
	}()
}

func (s *contextService) flushSymbolIndex() {
	if s == nil {
		return
	}
	idx := s.currentSymbolIndex()
	if idx != nil {
		idx.flushCache()
	}
}

func (s *contextService) closeSymbolIndex() {
	if s == nil {
		return
	}
	idx := s.currentSymbolIndex()
	if idx != nil {
		idx.closeFSWatches()
	}
}

func absCleanPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

/* ------------------------------------------------------------------------- */
/* references / workspace-symbol request handlers */

func parseSymbolBoolField(req *JsonVal, field string, def bool) (bool, string, string) {
	v := jsonGet(req, field)
	if v == nil || v.Kind == JSONNull {
		return def, "", ""
	}
	if v.Kind != JSONBool {
		return def, "invalid_request", field + " must be a boolean"
	}
	return v.Boolean, "", ""
}

func (s *contextService) handleReferences(req *JsonVal, id any, audit *auditMeta) {
	if _, code, msg := parseSymbolLimit(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if _, code, msg := parseSymbolTimeout(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	includeDecl, code, msg := parseSymbolBoolField(req, "include_declaration", false)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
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
		_, _, _, code, msg = parseContentRevCheck(req, false, symbolPositionTarget{}, true)
		if code != "" {
			s.respondError(id, code, msg, audit, nil)
			return
		}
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
		target := symbolPositionTarget{word: word, path: origin}
		job := s.newSymbolJobFromRequest(req, id, audit, "references", false, word, target, true)
		job.includeDeclaration = includeDecl
		job.spec.includeDeclaration = includeDecl
		s.startSymbolJob(job)
		return
	}
	target, code, msg, extra := s.resolveSymbolPosition(req, "references", true)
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
		job := &symbolJob{id: qid, op: "references", client: s.cur, reqID: id,
			reqKey: symbolRequestKey(id), audit: auditCopyOf(audit), cancel: make(chan struct{}),
			word: target.word, revision: rev, includeDeclaration: includeDecl}
		job.spec.includeDeclaration = includeDecl
		s.respondStaleSymbol(job, currentRev)
		return
	}
	if target.word == "" {
		qid := s.nextSymbolQueryID()
		job := &symbolJob{id: qid, op: "references", client: s.cur, reqID: id,
			reqKey: symbolRequestKey(id), audit: auditCopyOf(audit), cancel: make(chan struct{}),
			word: "", revision: rev, includeDeclaration: includeDecl}
		job.spec.includeDeclaration = includeDecl
		var res symbolQueryResult
		s.respondSymbolImmediateQuery(job, "no_word", res)
		return
	}
	if !s.precheckQueryConcurrency(id, audit) {
		return
	}
	job := s.newSymbolJobFromRequest(req, id, audit, "references", false, target.word, target, false)
	job.includeDeclaration = includeDecl
	job.spec.includeDeclaration = includeDecl
	s.startSymbolJob(job)
}

func rejectWorkspacePositionFields(req *JsonVal) bool {
	for _, f := range []string{"view", "line", "col", "path", "symbol", "content_revision", "open", "open_in", "orientation", "candidate_id"} {
		if v := jsonGet(req, f); v != nil && v.Kind != JSONNull {
			return true
		}
	}
	return false
}

func parseWorkspaceKindFilter(req *JsonVal) ([]string, string, string) {
	v := jsonGet(req, "kind")
	if v == nil || v.Kind == JSONNull {
		return nil, "", ""
	}
	addKind := func(raw string) (string, string, string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || len(raw) > 64 || indexHasControl(raw) {
			return "", "invalid_request", "invalid kind filter"
		}
		return normalizeSymbolKind(raw), "", ""
	}
	switch v.Kind {
	case JSONString:
		k, c, m := addKind(v.Str)
		if c != "" {
			return nil, c, m
		}
		return []string{k}, "", ""
	case JSONArray:
		raw := v.Items
		if len(raw) > 32 {
			return nil, "invalid_request", "invalid kind filter"
		}
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if item.Kind != JSONString {
				return nil, "invalid_request", "invalid kind filter"
			}
			k, c, m := addKind(item.Str)
			if c != "" {
				return nil, c, m
			}
			out = append(out, k)
		}
		return out, "", ""
	default:
		return nil, "invalid_request", "invalid kind filter"
	}
}

func (s *contextService) handleWorkspaceSymbol(req *JsonVal, id any, audit *auditMeta) {
	if _, code, msg := parseSymbolLimit(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if _, code, msg := parseSymbolTimeout(req); code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if rejectWorkspacePositionFields(req) {
		s.respondError(id, "invalid_request", "workspace-symbol does not accept position fields", audit, nil)
		return
	}
	// query
	qv := jsonGet(req, "query")
	if qv == nil || qv.Kind == JSONNull || qv.Kind != JSONString {
		s.respondError(id, "invalid_request", "query must be a string", audit, nil)
		return
	}
	query := strings.TrimSpace(qv.Str)
	if query == "" || len(query) > 128 || indexHasControl(query) {
		s.respondError(id, "invalid_request", "invalid query", audit, nil)
		return
	}
	kindFilter, code, msg := parseWorkspaceKindFilter(req)
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	rootFilter := ""
	if rv := jsonGet(req, "root_id"); rv != nil && rv.Kind != JSONNull {
		if rv.Kind != JSONString || rv.Str == "" || len(rv.Str) > 64 || indexHasControl(rv.Str) {
			s.respondError(id, "invalid_request", "invalid root_id", audit, nil)
			return
		}
		found := false
		for _, r := range s.activeSymbolRoots() {
			if r.ID == rv.Str {
				found = true
				break
			}
		}
		if !found {
			s.respondError(id, "invalid_request", "unknown root_id", audit, nil)
			return
		}
		rootFilter = rv.Str
	}
	scopeFilter := ""
	if sv := jsonGet(req, "scope"); sv != nil && sv.Kind != JSONNull {
		if sv.Kind != JSONString {
			s.respondError(id, "invalid_request", "scope must be a string", audit, nil)
			return
		}
		scopeFilter = strings.TrimSpace(sv.Str)
		if len(scopeFilter) > 256 || indexHasControl(scopeFilter) {
			s.respondError(id, "invalid_request", "invalid scope filter", audit, nil)
			return
		}
	}
	if !s.precheckQueryConcurrency(id, audit) {
		return
	}
	job := s.newSymbolJobFromRequest(req, id, audit, "workspace-symbol", false, "", symbolPositionTarget{}, true)
	job.spec.op = "workspace-symbol"
	job.spec.word = ""
	job.spec.queryText = query
	job.spec.kindFilter = kindFilter
	job.spec.rootFilter = rootFilter
	job.spec.scopeFilter = scopeFilter
	job.spec.positionQuery = false
	job.spec.bufferUnnamed = false
	job.queryText = query
	job.kindFilter = kindFilter
	job.rootFilter = rootFilter
	job.scopeFilter = scopeFilter
	job.word = ""
	job.position = nil
	job.occurrence = nil
	job.revision = nil
	s.startSymbolJob(job)
}
