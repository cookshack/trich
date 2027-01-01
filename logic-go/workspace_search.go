package logic

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Bounded async workspace search                                             */

const (
	workspaceSearchDefaultLimit      = 200
	workspaceSearchMaxLimit          = 1000
	workspaceSearchMaxQueryBytes     = 1024
	workspaceSearchMaxFileBytes      = 1 << 20 // 1 MiB per searched file
	workspaceSearchMaxMatchesPerFile = 100
	workspaceSearchMaxLineBytes      = 4096
	workspaceSearchMaxFiles          = 10000
	workspaceSearchMaxScanBytes      = 64 << 20
	workspaceSearchMaxRunning        = 4
	workspaceSearchDefaultTimeoutMs  = 5000
	workspaceSearchMaxTimeoutMs      = 30000
	workspaceFTSIndexFilename        = "workspace-search-fts.sqlite"
)

type workspaceSearchMatch struct {
	Path          string `json:"path"`
	Line          int    `json:"line"`
	Col           int    `json:"col"`
	Text          string `json:"text"`
	LineTruncated bool   `json:"line_truncated,omitempty"`
	// Additive buffer-search metadata (scope buffers/lines). Omitted for
	// workspace file searches so legacy responses stay unchanged.
	Name     string `json:"name,omitempty"`
	BufferID int    `json:"buffer_id,omitempty"`
	ViewID   string `json:"view_id,omitempty"`
	Row      int    `json:"row,omitempty"`
	Offset   int    `json:"offset,omitempty"`
}

type workspaceSearchResult struct {
	SearchID            string                 `json:"search_id"`
	Path                string                 `json:"path"`
	Mode                string                 `json:"mode"`
	Scope               string                 `json:"scope,omitempty"`
	Recurse             bool                   `json:"recurse,omitempty"`
	CaseSensitive       bool                   `json:"case_sensitive"`
	Limit               int                    `json:"limit"`
	Matches             []workspaceSearchMatch `json:"matches"`
	MatchCount          int                    `json:"match_count"`
	Truncated           bool                   `json:"truncated"`
	PerFileCapped       bool                   `json:"per_file_capped"`
	ScanTruncated       bool                   `json:"scan_truncated"`
	FilesScanned        int                    `json:"files_scanned"`
	FilesSkippedBinary  int                    `json:"files_skipped_binary"`
	FilesSkippedLarge   int                    `json:"files_skipped_large"`
	FilesSkippedSymlink int                    `json:"files_skipped_symlink"`
	FilesSkippedOther   int                    `json:"files_skipped_other"`
	BytesScanned        int64                  `json:"bytes_scanned"`
	TimedOut            bool                   `json:"timed_out"`
	Cancelled           bool                   `json:"cancelled"`
	Status              string                 `json:"status"`
	TimeoutMs           int                    `json:"timeout_ms"`
	MaxFileBytes        int                    `json:"max_file_bytes"`
	MaxMatchesPerFile   int                    `json:"max_matches_per_file"`
}

type workspaceSearchJob struct {
	id              string
	client          *clientState
	reqID           any
	reqKey          string
	audit           *auditMeta
	cancel          chan struct{}
	cancelRequested bool
}

type workspaceSearchEvent struct {
	searchID string
	job      *workspaceSearchJob
	result   workspaceSearchResult
	usedFTS  bool
}

type workspaceSearchMatcher struct {
	literal       string
	caseSensitive bool
	useLiteral    bool
	re            *regexp.Regexp
	// Regex FTS candidate extraction: a literal substring (in the folded
	// index form) that every match of the regex must contain. It is used only
	// to narrow candidate files; the exact compiled regexp matcher always
	// computes results/order/columns.
	ftsRegexOK bool
	ftsQuery   string
	ftsRegexCI bool
}

// wsRegexGuaranteedLiteral is a literal substring that every match of a regex
// must contain (in the FTS index's folded representation). ci marks a literal
// compiled with case folding, where non-ASCII/invalid-UTF-8 files must stay
// candidates because the folded index cannot represent Unicode case folds.
type wsRegexGuaranteedLiteral struct {
	folded string
	ci     bool
}

func workspaceSearchRegexGuaranteedLiterals(re *syntax.Regexp) map[wsRegexGuaranteedLiteral]struct{} {
	if re == nil {
		return nil
	}
	empty := func() map[wsRegexGuaranteedLiteral]struct{} {
		return map[wsRegexGuaranteedLiteral]struct{}{}
	}
	switch re.Op {
	case syntax.OpLiteral:
		if len(re.Rune) == 0 {
			return empty()
		}
		lit := string(re.Rune)
		if strings.IndexByte(lit, 0) >= 0 || !utf8.ValidString(lit) {
			return empty()
		}
		ci := re.Flags&syntax.FoldCase != 0
		// The ASCII-lowercased index content preserves exact (case-sensitive)
		// substrings byte-for-byte, but case-folded non-ASCII literals have
		// Unicode simple-fold variants the folded index does not model.
		if ci && !workspaceFTSASCIIString(lit) {
			return empty()
		}
		return map[wsRegexGuaranteedLiteral]struct{}{
			{folded: foldWorkspaceFTSString(lit), ci: ci}: {},
		}
	case syntax.OpCapture:
		if len(re.Sub) == 1 {
			return workspaceSearchRegexGuaranteedLiterals(re.Sub[0])
		}
		return empty()
	case syntax.OpConcat:
		out := empty()
		for _, sub := range re.Sub {
			for lit := range workspaceSearchRegexGuaranteedLiterals(sub) {
				out[lit] = struct{}{}
			}
		}
		return out
	case syntax.OpAlternate:
		if len(re.Sub) == 0 {
			return empty()
		}
		out := workspaceSearchRegexGuaranteedLiterals(re.Sub[0])
		if len(out) == 0 {
			return empty()
		}
		for _, sub := range re.Sub[1:] {
			nextNode := workspaceSearchRegexGuaranteedLiterals(sub)
			for lit := range out {
				if _, ok := nextNode[lit]; !ok {
					delete(out, lit)
				}
			}
			if len(out) == 0 {
				return empty()
			}
		}
		return out
	case syntax.OpPlus:
		if len(re.Sub) == 1 {
			return workspaceSearchRegexGuaranteedLiterals(re.Sub[0])
		}
		return empty()
	case syntax.OpRepeat:
		if re.Min >= 1 && len(re.Sub) == 1 {
			return workspaceSearchRegexGuaranteedLiterals(re.Sub[0])
		}
		return empty()
	default:
		// Star/Quest/anchors/word boundaries/character classes/anything-with-
		// newline/empty/no-match: no mandatory literal.
		return empty()
	}
}

func workspaceSearchRegexFTSLiteral(pattern string) (query string, ci bool, ok bool) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", false, false
	}
	lits := workspaceSearchRegexGuaranteedLiterals(re)
	bestLen := -1
	bestCI := false
	for lit := range lits {
		q := lit.folded
		if len(q) < workspaceFTSMaxRuneFallback ||
			utf8.RuneCountInString(q) < workspaceFTSMaxRuneFallback ||
			strings.IndexByte(q, 0) >= 0 || !utf8.ValidString(q) {
			continue
		}
		if lit.ci && !workspaceFTSASCIIString(q) {
			continue
		}
		if len(q) > bestLen || (len(q) == bestLen && bestLen >= 0 && bestCI && !lit.ci) {
			bestLen = len(q)
			bestCI = lit.ci
			query = q
		}
	}
	if bestLen < 0 {
		return "", false, false
	}
	// Preserve the un-folded query string? FTS refresh folds the query again;
	// folded is already ASCII-lowercase, so passing it through is idempotent.
	return query, bestCI, true
}

func compileWorkspaceSearchMatcher(query string, regexMode, caseSensitive bool) (*workspaceSearchMatcher, error) {
	m := &workspaceSearchMatcher{literal: query, caseSensitive: caseSensitive}
	if !regexMode {
		if caseSensitive {
			m.useLiteral = true
			return m, nil
		}
		re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
		if err != nil {
			return nil, errors.New("invalid search pattern")
		}
		m.re = re
		return m, nil
	}
	pattern := query
	if !caseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		// Never echo the pattern or the compiler's pattern-bearing error.
		return nil, errors.New("invalid regex pattern")
	}
	m.re = re
	if q, ci, ok := workspaceSearchRegexFTSLiteral(pattern); ok {
		m.ftsRegexOK = true
		m.ftsQuery = q
		m.ftsRegexCI = ci
	}
	return m, nil
}

func (m *workspaceSearchMatcher) find(line string) int {
	if m.useLiteral {
		return strings.Index(line, m.literal)
	}
	loc := m.re.FindStringIndex(line)
	if loc == nil {
		return -1
	}
	return loc[0]
}

func workspaceSearchPreview(line string) (string, bool) {
	if len(line) <= workspaceSearchMaxLineBytes {
		return line, false
	}
	cut := workspaceSearchMaxLineBytes - 3
	if cut < 1 {
		cut = 1
	}
	for cut > 0 && utf8.RuneStart(line[cut]) == false {
		cut--
	}
	return line[:cut] + "...", true
}

func workspaceSearchRequestKey(id any) string {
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

// workspaceSearchControl tracks one search's stop/timeout state. Both the
// authoritative scanner and the FTS fast path use the same checks and the same
// deadline so timeout/cancel/stop semantics stay identical.
type workspaceSearchControl struct {
	cancel    <-chan struct{}
	stopCh    <-chan struct{}
	deadline  time.Time
	timer     *time.Timer
	cancelled bool
	timedOut  bool
	stopped   bool
}

func newWorkspaceSearchControl(deadline time.Time, cancel, stopCh <-chan struct{}) *workspaceSearchControl {
	remaining := time.Until(deadline)
	if remaining < 0 {
		remaining = 0
	}
	return &workspaceSearchControl{
		cancel:   cancel,
		stopCh:   stopCh,
		deadline: deadline,
		timer:    time.NewTimer(remaining),
	}
}

func (c *workspaceSearchControl) close() {
	if c != nil && c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

func (c *workspaceSearchControl) check() bool {
	if c.cancelled || c.timedOut || c.stopped {
		return true
	}
	select {
	case <-c.cancel:
		c.cancelled = true
		return true
	default:
	}
	select {
	case <-c.stopCh:
		c.stopped = true
		return true
	default:
	}
	if c.timer != nil {
		select {
		case <-c.timer.C:
			c.timedOut = true
			return true
		default:
		}
	}
	if !time.Now().Before(c.deadline) {
		c.timedOut = true
		return true
	}
	return false
}

// runWorkspaceSearch performs one bounded, cancellable walk. It never writes
// to the workspace and reads only regular non-symlink files no larger than the
// per-file cap. It returns stopped=true when the service is shutting down.
func runWorkspaceSearch(workRoot, rootRel, searchID string, matcher *workspaceSearchMatcher,
	mode string, caseSensitive, recurse bool, limit, timeoutMs int, cancel, stopCh <-chan struct{}) (workspaceSearchResult, bool) {
	root := workRoot
	if root == "" {
		root = "."
	}
	fullRoot := resolveWorkPath(root, rootRel)
	return runWorkspaceSearchAt(workRoot, rootRel, fullRoot, searchID, matcher, mode,
		caseSensitive, recurse, limit, timeoutMs, cancel, stopCh)
}

func runWorkspaceSearchAt(workRoot, rootRel, fullRoot, searchID string, matcher *workspaceSearchMatcher,
	mode string, caseSensitive, recurse bool, limit, timeoutMs int, cancel, stopCh <-chan struct{}) (workspaceSearchResult, bool) {
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	return runWorkspaceSearchAtDeadline(workRoot, rootRel, fullRoot, searchID, matcher, mode,
		caseSensitive, recurse, limit, timeoutMs, deadline, cancel, stopCh)
}

func (s *contextService) runWorkspaceSearchTask(workRoot, rootRel, fullRoot, searchID string, matcher *workspaceSearchMatcher,
	mode string, caseSensitive, recurse bool, limit, timeoutMs int, cancel, stopCh <-chan struct{}) (workspaceSearchResult, bool) {
	res, stopped, _ := s.runWorkspaceSearchTaskInfo(workRoot, rootRel, fullRoot, searchID, matcher,
		mode, caseSensitive, recurse, limit, timeoutMs, cancel, stopCh)
	return res, stopped
}

func (s *contextService) runWorkspaceSearchTaskInfo(workRoot, rootRel, fullRoot, searchID string, matcher *workspaceSearchMatcher,
	mode string, caseSensitive, recurse bool, limit, timeoutMs int, cancel, stopCh <-chan struct{}) (workspaceSearchResult, bool, bool) {
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	if s != nil {
		if res, stopped, ok := s.tryWorkspaceSearchFTS(workRoot, rootRel, fullRoot, searchID, matcher,
			mode, caseSensitive, recurse, limit, timeoutMs, deadline, cancel, stopCh); ok {
			return res, stopped, true
		}
	}
	res, stopped := runWorkspaceSearchAtDeadline(workRoot, rootRel, fullRoot, searchID, matcher, mode,
		caseSensitive, recurse, limit, timeoutMs, deadline, cancel, stopCh)
	return res, stopped, false
}

func runWorkspaceSearchAtDeadline(workRoot, rootRel, fullRoot, searchID string, matcher *workspaceSearchMatcher,
	mode string, caseSensitive, recurse bool, limit, timeoutMs int, deadline time.Time, cancel, stopCh <-chan struct{}) (workspaceSearchResult, bool) {
	res := workspaceSearchResult{
		SearchID:          searchID,
		Path:              rootRel,
		Mode:              mode,
		Recurse:           recurse,
		CaseSensitive:     caseSensitive,
		Limit:             limit,
		Matches:           make([]workspaceSearchMatch, 0),
		Status:            "complete",
		TimeoutMs:         timeoutMs,
		MaxFileBytes:      workspaceSearchMaxFileBytes,
		MaxMatchesPerFile: workspaceSearchMaxMatchesPerFile,
	}
	ctrl := newWorkspaceSearchControl(deadline, cancel, stopCh)
	defer ctrl.close()
	checkStop := ctrl.check
	scanStopped := false

	filesSeen := 0
	walkErr := filepath.WalkDir(fullRoot, func(path string, d fs.DirEntry, err error) error {
		if scanStopped || checkStop() {
			return fs.SkipAll
		}
		if err != nil {
			// Unreadable entries are skipped rather than failing the search.
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != fullRoot && (!recurse || d.Name() == ".git") {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			res.FilesSkippedSymlink++
			return nil
		}
		if d.Type()&os.ModeType != 0 {
			res.FilesSkippedOther++
			return nil
		}
		if filesSeen >= workspaceSearchMaxFiles {
			res.ScanTruncated = true
			scanStopped = true
			return fs.SkipAll
		}
		filesSeen++

		relFromRoot, rerr := filepath.Rel(fullRoot, path)
		if rerr != nil {
			res.FilesSkippedOther++
			return nil
		}
		relFromRoot = filepath.ToSlash(relFromRoot)
		rel := relFromRoot
		if rootRel != "." && rootRel != "" {
			rel = rootRel + "/" + relFromRoot
		}

		linfo, lerr := os.Lstat(path)
		if lerr != nil {
			res.FilesSkippedOther++
			return nil
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			res.FilesSkippedSymlink++
			return nil
		}
		if !linfo.Mode().IsRegular() {
			res.FilesSkippedOther++
			return nil
		}
		if binaryFileExt(rel) {
			res.FilesSkippedBinary++
			return nil
		}
		if linfo.Size() > workspaceSearchMaxFileBytes {
			res.FilesSkippedLarge++
			return nil
		}
		if res.BytesScanned+linfo.Size() > workspaceSearchMaxScanBytes {
			res.ScanTruncated = true
			scanStopped = true
			return fs.SkipAll
		}
		f, oerr := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if oerr != nil {
			if errors.Is(oerr, syscall.ELOOP) {
				res.FilesSkippedSymlink++
			} else {
				res.FilesSkippedOther++
			}
			return nil
		}
		finfo, ferr := f.Stat()
		if ferr != nil || !finfo.Mode().IsRegular() || finfo.Size() > workspaceSearchMaxFileBytes {
			_ = f.Close()
			if ferr == nil && finfo.Size() > workspaceSearchMaxFileBytes {
				res.FilesSkippedLarge++
			} else {
				res.FilesSkippedOther++
			}
			return nil
		}
		data, rerr := io.ReadAll(io.LimitReader(f, workspaceSearchMaxFileBytes+1))
		_ = f.Close()
		if rerr != nil {
			res.FilesSkippedOther++
			return nil
		}
		if len(data) > workspaceSearchMaxFileBytes {
			res.FilesSkippedLarge++
			return nil
		}
		if bytes.IndexByte(data, 0) >= 0 {
			res.FilesSkippedBinary++
			return nil
		}
		if res.BytesScanned+int64(len(data)) > workspaceSearchMaxScanBytes {
			res.ScanTruncated = true
			scanStopped = true
			return fs.SkipAll
		}
		res.FilesScanned++
		res.BytesScanned += int64(len(data))

		lines := strings.Split(string(data), "\n")
		perFile := 0
		for idx, line := range lines {
			if checkStop() {
				return fs.SkipAll
			}
			if idx == len(lines)-1 && line == "" {
				continue
			}
			line = strings.TrimSuffix(line, "\r")
			pos := matcher.find(line)
			if pos < 0 {
				continue
			}
			if perFile >= workspaceSearchMaxMatchesPerFile {
				res.PerFileCapped = true
				break
			}
			if len(res.Matches) >= limit {
				res.Truncated = true
				scanStopped = true
				return fs.SkipAll
			}
			perFile++
			text, truncated := workspaceSearchPreview(line)
			res.Matches = append(res.Matches, workspaceSearchMatch{
				Path:          rel,
				Line:          idx + 1,
				Col:           pos + 1,
				Text:          text,
				LineTruncated: truncated,
			})
		}
		return nil
	})
	_ = walkErr
	if ctrl.cancelled {
		res.Cancelled = true
		res.Status = "cancelled"
	} else if ctrl.timedOut {
		res.TimedOut = true
		res.Status = "timed_out"
	} else if ctrl.stopped {
		return res, true
	}
	res.MatchCount = len(res.Matches)
	return res, false
}

func (s *contextService) sendSearchEvent(ev workspaceSearchEvent) {
	if s == nil {
		return
	}
	select {
	case s.searchEvents <- ev:
	case <-s.stopCh:
	}
}

func (s *contextService) handleSearchEvent(ev workspaceSearchEvent) {
	if s == nil || ev.job == nil {
		return
	}
	if cur := s.searchJobs[ev.searchID]; cur != ev.job {
		// Job was already removed (cancel/disconnect); do not answer.
		return
	}
	delete(s.searchJobs, ev.searchID)
	res := ev.result
	// A worker can finish its walk just before a cancel request is handled,
	// leaving its completion event queued behind the cancel. The cancel
	// response promises the original request a cancelled:true result, so the
	// queued completion adopts the cancellation instead of reporting complete.
	select {
	case <-ev.job.cancel:
		res.Cancelled = true
		res.TimedOut = false
		res.Status = "cancelled"
	default:
	}
	fields := map[string]any{
		"ok":                    true,
		"search_id":             ev.searchID,
		"path":                  res.Path,
		"mode":                  res.Mode,
		"case_sensitive":        res.CaseSensitive,
		"limit":                 res.Limit,
		"matches":               res.Matches,
		"match_count":           res.MatchCount,
		"truncated":             res.Truncated,
		"per_file_capped":       res.PerFileCapped,
		"scan_truncated":        res.ScanTruncated,
		"files_scanned":         res.FilesScanned,
		"files_skipped_binary":  res.FilesSkippedBinary,
		"files_skipped_large":   res.FilesSkippedLarge,
		"files_skipped_symlink": res.FilesSkippedSymlink,
		"files_skipped_other":   res.FilesSkippedOther,
		"bytes_scanned":         res.BytesScanned,
		"timed_out":             res.TimedOut,
		"cancelled":             res.Cancelled,
		"status":                res.Status,
		"timeout_ms":            res.TimeoutMs,
		"limits": map[string]any{
			"max_results":          workspaceSearchMaxLimit,
			"max_file_bytes":       workspaceSearchMaxFileBytes,
			"max_matches_per_file": workspaceSearchMaxMatchesPerFile,
			"max_line_bytes":       workspaceSearchMaxLineBytes,
			"max_files":            workspaceSearchMaxFiles,
			"max_scan_bytes":       workspaceSearchMaxScanBytes,
			"max_concurrent":       workspaceSearchMaxRunning,
		},
	}
	if res.Scope != "" {
		fields["scope"] = res.Scope
	}
	s.respondTo(ev.job.client, ev.job.reqID, fields, ev.job.audit)
	if res.Scope == "" {
		// Search activity is a debounced hint that the workspace may have
		// changed since the last refresh; background maintenance coalesces and
		// throttles it (and no-ops when the fast path is unavailable/unsafe).
		s.workspaceSearchWarmKick(wsWarmReasonSearch)
	}
}

func (s *contextService) handleWorkspaceSearch(req *JsonVal, id any, audit *auditMeta) {
	// Query / pattern (one is required; both must agree if supplied).
	var query string
	qVal := jsonGet(req, "query")
	pVal := jsonGet(req, "pattern")
	haveQ := qVal != nil && qVal.Kind != JSONNull
	haveP := pVal != nil && pVal.Kind != JSONNull
	if haveQ && qVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "workspace-search query must be a string", audit, nil)
		return
	}
	if haveP && pVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "workspace-search pattern must be a string", audit, nil)
		return
	}
	if haveQ && haveP && qVal.Str != pVal.Str {
		s.respondError(id, "invalid_request", "provide either query or pattern, not conflicting values", audit, nil)
		return
	}
	if haveQ {
		query = qVal.Str
	} else if haveP {
		query = pVal.Str
	} else {
		s.respondError(id, "invalid_request", "workspace-search needs a string query or pattern", audit, nil)
		return
	}
	if strings.ContainsRune(query, 0) {
		s.respondError(id, "invalid_request", "workspace-search query contains NUL", audit, nil)
		return
	}
	if query == "" {
		s.respondError(id, "invalid_request", "workspace-search query must not be empty", audit, nil)
		return
	}
	if len(query) > workspaceSearchMaxQueryBytes {
		s.respondError(id, "invalid_request",
			fmt.Sprintf("workspace-search query is too long (max %d bytes)", workspaceSearchMaxQueryBytes), audit, nil)
		return
	}

	scope := "files"
	if v := jsonGet(req, "scope"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "files" && v.Str != "buffers" && v.Str != "lines") {
			s.respondError(id, "invalid_request", "workspace-search scope must be files, buffers, or lines", audit, nil)
			return
		}
		scope = v.Str
	}
	recurse := true
	if v := jsonGet(req, "recurse"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "workspace-search recurse must be a boolean", audit, nil)
			return
		}
		recurse = v.Boolean
	}

	// Regex vs literal (literal is the safe default).
	regexMode := false
	regexSet := false
	if v := jsonGet(req, "regex"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "workspace-search regex must be a boolean", audit, nil)
			return
		}
		regexMode = v.Boolean
		regexSet = true
	}
	if v := jsonGet(req, "mode"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "literal" && v.Str != "regex") {
			s.respondError(id, "invalid_request", "workspace-search mode must be literal or regex", audit, nil)
			return
		}
		modeRegex := v.Str == "regex"
		if regexSet && modeRegex != regexMode {
			s.respondError(id, "invalid_request", "workspace-search regex and mode conflict", audit, nil)
			return
		}
		regexMode = modeRegex
	}

	// Case sensitivity (case-sensitive by default for files; Bred buffer/line
	// searches are case-insensitive by default; ignore_case is the inverse).
	caseSensitive := scope == "files"
	caseSet := false
	if v := jsonGet(req, "case_sensitive"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "workspace-search case_sensitive must be a boolean", audit, nil)
			return
		}
		caseSensitive = v.Boolean
		caseSet = true
	}
	if v := jsonGet(req, "ignore_case"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "workspace-search ignore_case must be a boolean", audit, nil)
			return
		}
		implied := !v.Boolean
		if caseSet && implied != caseSensitive {
			s.respondError(id, "invalid_request", "workspace-search case_sensitive and ignore_case conflict", audit, nil)
			return
		}
		caseSensitive = implied
	}

	// Result limit aliases.
	limit := workspaceSearchDefaultLimit
	limitSet := false
	for _, field := range []string{"max_results", "limit"} {
		v := jsonGet(req, field)
		if v == nil || v.Kind == JSONNull {
			continue
		}
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > workspaceSearchMaxLimit {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("%s must be between 1 and %d", field, workspaceSearchMaxLimit), audit, nil)
			return
		}
		if limitSet && n != limit {
			s.respondError(id, "invalid_request",
				"provide one of max_results or limit, not conflicting values", audit, nil)
			return
		}
		limit = n
		limitSet = true
	}
	timeoutMs := workspaceSearchDefaultTimeoutMs
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > workspaceSearchMaxTimeoutMs {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("timeout_ms must be between 1 and %d", workspaceSearchMaxTimeoutMs), audit, nil)
			return
		}
		timeoutMs = n
	}
	matcher, merr := compileWorkspaceSearchMatcher(query, regexMode, caseSensitive)
	if merr != nil {
		s.respondError(id, "invalid_request", merr.Error(), audit, nil)
		return
	}
	if len(s.searchJobs) >= workspaceSearchMaxRunning {
		s.respondError(id, "event_failed",
			fmt.Sprintf("too many running workspace searches (max %d)", workspaceSearchMaxRunning), audit, nil)
		return
	}
	mode := "literal"
	if regexMode {
		mode = "regex"
	}
	if scope != "files" {
		result, code, msg := s.runBufferSearch(scope, mode, matcher, caseSensitive, limit, timeoutMs, req)
		if code != "" {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		s.nextSearchID++
		searchID := fmt.Sprintf("workspace-search-%d", s.nextSearchID)
		result.SearchID = searchID
		client := s.cur
		auditCopy := (*auditMeta)(nil)
		if audit != nil {
			c := *audit
			auditCopy = &c
		}
		job := &workspaceSearchJob{
			id: searchID, client: client, reqID: id,
			reqKey: workspaceSearchRequestKey(id), audit: auditCopy,
			cancel: make(chan struct{}),
		}
		s.searchJobs[searchID] = job
		s.searchWG.Add(1)
		go func() {
			defer s.searchWG.Done()
			s.sendSearchEvent(workspaceSearchEvent{searchID: searchID, job: job, result: result})
		}()
		return
	}
	// Optional path/prefix/subdir filter.
	rootRel := "."
	rootSet := false
	for _, field := range []string{"path", "prefix", "subdir"} {
		v := jsonGet(req, field)
		if v == nil || v.Kind == JSONNull {
			continue
		}
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "workspace-search "+field+" must be a string", audit, nil)
			return
		}
		if servicePathHasControl(v.Str) {
			s.respondError(id, "invalid_path", "invalid workspace-search path", audit, nil)
			return
		}
		norm, err := normalizeDirPath(v.Str)
		if err != nil {
			s.respondError(id, "invalid_path", "invalid workspace-search path", audit, nil)
			return
		}
		if rootSet && norm != rootRel {
			s.respondError(id, "invalid_request",
				"provide one of path, prefix, or subdir, not conflicting values", audit, nil)
			return
		}
		rootRel = norm
		rootSet = true
	}
	workRoot := "."
	if s.core != nil && s.core.WorkRoot != "" {
		workRoot = s.core.WorkRoot
	}
	baseDir, _, baseCode, baseMsg := s.requestCurrentDirBase(req)
	if baseCode != "" {
		s.respondError(id, baseCode, baseMsg, audit, nil)
		return
	}
	rootRel = joinCwdAttempt(baseDir, rootRel)
	if !pathAttemptOK(rootRel) {
		s.respondError(id, "invalid_path", "invalid workspace-search path", audit, nil)
		return
	}
	cr, oerr := openConfinedRoot(workRoot)
	if oerr != nil {
		s.respondError(id, "invalid_request", "workspace-search path is not accessible", audit, nil)
		return
	}
	searchDirFd, resolvedRoot, derr := cr.openDirNoFollow(rootRel)
	cr.Close()
	if derr != nil {
		if errors.Is(derr, syscall.ENOENT) {
			s.respondError(id, "not_found", "workspace-search path not found: "+TruncBytes(rootRel, 120), audit, nil)
		} else if errors.Is(derr, syscall.ENOTDIR) {
			s.respondError(id, "invalid_request", "workspace-search path is not a directory", audit, nil)
		} else if errors.Is(derr, syscall.ELOOP) ||
			errors.Is(derr, errConfineEscape) || errors.Is(derr, errConfineLoop) ||
			errors.Is(derr, errConfinePath) {
			s.respondError(id, "invalid_path", "workspace-search path has a symlink loop or invalid component", audit, nil)
		} else if errors.Is(derr, syscall.EACCES) || errors.Is(derr, syscall.EPERM) {
			s.respondError(id, "invalid_request", "workspace-search path is not accessible: permission denied", audit, nil)
		} else {
			s.respondError(id, "invalid_request", "workspace-search path is not accessible", audit, nil)
		}
		return
	}
	rfi, serr := fstatFd(searchDirFd)
	_ = syscall.Close(searchDirFd)
	if serr != nil {
		s.respondError(id, "invalid_request", "workspace-search path is not accessible", audit, nil)
		return
	}
	if rfi.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		s.respondError(id, "invalid_request", "workspace-search path is not a directory", audit, nil)
		return
	}
	fullRoot := resolvedRoot
	if !filepath.IsAbs(fullRoot) {
		fullRoot = resolveWorkPath(workRoot, rootRel)
	}

	s.nextSearchID++
	searchID := fmt.Sprintf("workspace-search-%d", s.nextSearchID)
	client := s.cur
	auditCopy := (*auditMeta)(nil)
	if audit != nil {
		c := *audit
		auditCopy = &c
	}
	job := &workspaceSearchJob{
		id: searchID, client: client, reqID: id,
		reqKey: workspaceSearchRequestKey(id), audit: auditCopy,
		cancel: make(chan struct{}),
	}
	s.searchJobs[searchID] = job
	cancelCh := job.cancel
	s.searchWG.Add(1)
	go func() {
		defer s.searchWG.Done()
		result, stopped, usedFTS := s.runWorkspaceSearchTaskInfo(workRoot, rootRel, fullRoot, searchID, matcher, mode,
			caseSensitive, recurse, limit, timeoutMs, cancelCh, s.stopCh)
		if stopped {
			return
		}
		s.sendSearchEvent(workspaceSearchEvent{searchID: searchID, job: job, result: result, usedFTS: usedFTS})
	}()
}

func (s *contextService) cancelSearchJob(job *workspaceSearchJob) {
	if job == nil {
		return
	}
	if job.cancelRequested == false {
		job.cancelRequested = true
		close(job.cancel)
	}
}

func (s *contextService) handleWorkspaceSearchCancel(req *JsonVal, id any, audit *auditMeta) {
	owner := s.cur
	searchVal := jsonGet(req, "search_id")
	reqVal := jsonGet(req, "request_id")
	haveSearch := searchVal != nil && searchVal.Kind != JSONNull
	haveReq := reqVal != nil && reqVal.Kind != JSONNull
	if haveSearch && searchVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "workspace-search-cancel search_id must be a string", audit, nil)
		return
	}
	if haveReq && reqVal.Kind != JSONString && reqVal.Kind != JSONNumber {
		s.respondError(id, "invalid_request", "workspace-search-cancel request_id must be a string or number", audit, nil)
		return
	}
	var targetReqKey string
	if haveReq {
		if reqVal.Kind == JSONString {
			targetReqKey = "s:" + reqVal.Str
		} else {
			targetReqKey = "n:" + reqVal.Str
		}
	}
	ids := make([]string, 0, len(s.searchJobs))
	for sid, job := range s.searchJobs {
		if job.client == nil || job.client != owner {
			continue
		}
		match := true
		if haveSearch {
			match = sid == searchVal.Str
		}
		if haveReq {
			match = match && job.reqKey == targetReqKey && targetReqKey != ""
		}
		if match {
			ids = append(ids, sid)
		}
	}
	sort.Strings(ids)
	if (haveSearch || haveReq) && len(ids) == 0 {
		s.respondError(id, "not_found", "no matching running workspace search", audit, nil)
		return
	}
	cancelled := make([]string, 0, len(ids))
	for _, sid := range ids {
		job := s.searchJobs[sid]
		if job == nil {
			continue
		}
		// Keep the job registered until its completion event is delivered so
		// the original request still receives exactly one response.
		s.cancelSearchJob(job)
		cancelled = append(cancelled, sid)
	}
	s.respond(id, map[string]any{
		"ok":              true,
		"cancelled":       len(cancelled) > 0,
		"cancelled_count": len(cancelled),
		"search_ids":      cancelled,
	}, audit)
}

// cancelSearchesForClient cancels and removes searches owned by a detached
// client so their workers stop promptly.
func (s *contextService) cancelSearchesForClient(c *clientState) {
	if s == nil || c == nil {
		return
	}
	for sid, job := range s.searchJobs {
		if job != nil && job.client == c {
			delete(s.searchJobs, sid)
			s.cancelSearchJob(job)
		}
	}
}
