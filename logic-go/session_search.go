package logic

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Code Sessions transcript search (SQLite FTS5 sidecar-free per-context index).
// The index lives under runtimeDir and is rebuilt incrementally from local
// opencode SQLite stores plus bounded catalog metadata. The service operation
// never starts containers/servers, never writes the workspace or restore, and
// never returns/logs raw queries or transcript content in errors/diagnostics.
const (
	codeSessionSearchAction = "search"

	sessionSearchIndexFilename    = "code-session-search-fts.sqlite"
	sessionSearchIndexSchema      = "trich-code-session-search-fts/v1"
	sessionSearchMaxQueryBytes    = 1024
	sessionSearchMaxQueryTerms    = 16
	sessionSearchDefaultLimit     = 100
	sessionSearchMaxLimit         = 500
	sessionSearchDefaultTimeoutMs = 5000
	sessionSearchMaxTimeoutMs     = 30000
	sessionSearchMaxSnippetBytes  = 280
	sessionSearchMaxSessions      = 1000
	sessionSearchMaxStores        = 256
	sessionSearchMaxIndexBytes    = int64(128 << 20)
	sessionSearchMaxTranscript    = 32 << 10 // per session indexed transcript cap
	sessionSearchMaxMessageBytes  = 8 << 10  // per session_message/part JSON row cap
	sessionSearchMaxMessageText   = 4 << 10  // per extracted text chunk cap
	sessionSearchMaxMessages      = 256      // per session rows cap
	sessionSearchMaxParts         = 512      // per session part rows cap
	sessionSearchMaxSessionRaw    = 128 << 10
	sessionSearchMaxMetaBytes     = 8 << 10
)

type sessionSearchRequest struct {
	Query            string
	Limit            int
	DirFilter        string
	IncludeSubagents bool
	TimeoutMs        int
}

type codeSessionSearchRow struct {
	SessionID    string  `json:"session_id"`
	Title        string  `json:"title"`
	ParentID     string  `json:"parent_id,omitempty"`
	Agent        string  `json:"agent,omitempty"`
	Work         string  `json:"work,omitempty"`
	Status       string  `json:"status,omitempty"`
	Closed       bool    `json:"closed"`
	Running      bool    `json:"running,omitempty"`
	FirstMessage string  `json:"first_message,omitempty"`
	LastMessage  string  `json:"last_message,omitempty"`
	Preview      string  `json:"preview"`
	Snippet      string  `json:"snippet"`
	Score        float64 `json:"score,omitempty"`
	Rank         int     `json:"rank"`
	CreatedAt    int64   `json:"created_at,omitempty"`
	UpdatedAt    int64   `json:"updated_at,omitempty"`
	BufferID     string  `json:"buffer_id,omitempty"`
	AdapterID    string  `json:"adapter_id,omitempty"`
}

type sessionSearchOutcome struct {
	Available  bool
	Status     string
	Reason     string
	Sessions   []codeSessionSearchRow
	Truncated  bool
	TimedOut   bool
	Rebuilt    bool
	Updated    int
	Removed    int
	Stores     int
	Indexed    int
	Bytes      int64
	QueryTerms int
	indexOK    bool
}

func codeSessionActionIsSearch(req *JsonVal) bool {
	if req == nil {
		return false
	}
	v := jsonGet(req, "action")
	return v != nil && v.Kind == JSONString && v.Str == codeSessionSearchAction
}

// sessionSearchCleanText removes controls/NUL and bounds by UTF-8 bytes
// without splitting a rune. Newlines/tabs become spaces so indexed/returned
// text is single-line preview friendly.
func sessionSearchCleanText(raw string, max int) string {
	if max <= 0 {
		return ""
	}
	if !utf8.ValidString(raw) {
		raw = strings.ToValidUTF8(raw, "")
	}
	var b strings.Builder
	lastSpace := false
	for _, r := range raw {
		if r == 0 || r < 0x20 || r == 0x7f {
			r = ' '
		}
		if r == ' ' {
			if lastSpace || b.Len() == 0 {
				continue
			}
			lastSpace = true
		} else {
			lastSpace = false
		}
		n := utf8.RuneLen(r)
		if n < 0 {
			continue
		}
		if b.Len()+n > max {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

var (
	sessionSearchSecretKVRe = regexp.MustCompile(`(?i)\b(password|passwd|token|secret|api[_-]?key|authorization|auth)\s*([:=])\s*("[^"]*"|[^\s,;]+)`)
	sessionSearchBearerRe   = regexp.MustCompile(`(?i)\b(basic|bearer)\s+[A-Za-z0-9+/=._-]+`)
	sessionSearchURLUserRe  = regexp.MustCompile(`(?i)(https?://)[^/\s@]+@`)
	sessionSearchAPIKeyRe   = regexp.MustCompile(`\b(sk|ghp|gho|github_pat|xox[baprs])[-_][A-Za-z0-9_-]{8,}`)
)

func sessionSearchRedactSecrets(s string) string {
	if s == "" {
		return ""
	}
	s = sessionSearchSecretKVRe.ReplaceAllString(s, "${1}${2}[redacted]")
	s = sessionSearchBearerRe.ReplaceAllString(s, "$1 [redacted]")
	s = sessionSearchURLUserRe.ReplaceAllString(s, "${1}[redacted]@")
	s = sessionSearchAPIKeyRe.ReplaceAllString(s, "[redacted]")
	return s
}

// sessionSearchSafeText is the response-facing sanitizer: controls/NUL
// stripped, credential-like substrings redacted, bounded by bytes.
func sessionSearchSafeText(raw string, max int) string {
	return sessionSearchCleanText(sessionSearchRedactSecrets(raw), max)
}

func sessionSearchHasTermRune(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_' {
			return true
		}
	}
	return false
}

// parseSessionSearchTerms splits a user query into bounded FTS terms. Terms
// are always quoted/escaped before building the MATCH expression, so FTS5
// operators/quotes in the input are treated literally. Empty/punctuation-only
// terms are ignored; no query text is returned in diagnostics.
func parseSessionSearchTerms(query string) []string {
	fields := strings.FieldsFunc(query, func(r rune) bool {
		return r == 0 || r < 0x20 || r == 0x7f || unicode.IsSpace(r)
	})
	terms := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		f = sessionSearchCleanText(f, 128)
		if f == "" || !sessionSearchHasTermRune(f) {
			continue
		}
		key := strings.ToLower(f)
		if seen[key] {
			continue
		}
		seen[key] = true
		terms = append(terms, f)
		if len(terms) >= sessionSearchMaxQueryTerms {
			break
		}
	}
	return terms
}

func buildSessionSearchMatchExpr(terms []string) string {
	parts := make([]string, 0, len(terms))
	for _, t := range terms {
		if t == "" {
			continue
		}
		q := strings.ReplaceAll(t, `"`, `""`)
		parts = append(parts, `"`+q+`"*`)
	}
	return strings.Join(parts, " AND ")
}

// sessionSearchMetaText builds bounded metadata text indexed alongside the
// transcript (session id/title/first/last/agent/work/status/parent).
func sessionSearchMetaText(title, sid, parent, agent, work, status, first, last string) string {
	parts := make([]string, 0, 9)
	for _, s := range []string{title, sid, parent, agent, work, status, first, last} {
		if s = sessionSearchCleanText(s, sessionSearchMaxMetaBytes); s != "" {
			parts = append(parts, s)
		}
	}
	out := strings.Join(parts, " ")
	return sessionSearchCleanText(out, sessionSearchMaxMetaBytes)
}

// sessionSearchParseDirFilter mirrors code-session list dir validation and
// returns the resolved absolute directory filter.
func sessionSearchParseDirFilter(s *contextService, req *JsonVal) (string, string) {
	v := jsonGet(req, "dir")
	if v == nil || v.Kind == JSONNull {
		return "", ""
	}
	if v.Kind != JSONString || strings.TrimSpace(v.Str) == "" ||
		len(v.Str) > 4096 || servicePathHasControl(v.Str) ||
		!pathAttemptOK(v.Str) || isEphemeralAliasPath(v.Str) {
		return "", "dir must be a non-empty valid directory path"
	}
	raw := strings.TrimSpace(v.Str)
	if abs, ok := absCwdForAttempt(s.legacyBaseCwd(), raw); ok && strings.HasPrefix(abs, "/") {
		return abs, ""
	}
	return "", "cannot resolve dir"
}

func (s *contextService) handleCodeSessionSearch(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	opFields := map[string]any{"op": "code-session", "action": codeSessionSearchAction}
	qVal := jsonGet(req, "query")
	if qVal == nil || qVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "code-session search needs a string query", audit, opFields)
		return
	}
	query := qVal.Str
	if strings.IndexByte(query, 0) >= 0 {
		s.respondError(id, "invalid_request", "code-session search query contains NUL", audit, opFields)
		return
	}
	if !utf8.ValidString(query) {
		s.respondError(id, "invalid_request", "code-session search query is not valid UTF-8", audit, opFields)
		return
	}
	if strings.TrimSpace(query) == "" {
		s.respondError(id, "invalid_request", "code-session search query must not be empty", audit, opFields)
		return
	}
	if len(query) > sessionSearchMaxQueryBytes {
		s.respondError(id, "invalid_request",
			fmt.Sprintf("code-session search query is too long (max %d bytes)", sessionSearchMaxQueryBytes),
			audit, opFields)
		return
	}
	limit := sessionSearchDefaultLimit
	if n, errMsg := optIntField(req, "limit"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, opFields)
		return
	} else if n != nil {
		if *n <= 0 || *n > sessionSearchMaxLimit {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("limit must be an integer between 1 and %d", sessionSearchMaxLimit),
				audit, opFields)
			return
		}
		limit = *n
	}
	dirFilter, dirErr := sessionSearchParseDirFilter(s, req)
	if dirErr != "" {
		s.respondError(id, "invalid_request", dirErr, audit, opFields)
		return
	}
	includeSubagents := false
	for _, key := range []string{"include_subagents", "show_subagents"} {
		v, present, errMsg := parseOptionalBoolField(req, key)
		if errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit, opFields)
			return
		}
		if present {
			if key == "show_subagents" && jsonGet(req, "include_subagents") != nil &&
				jsonGet(req, "include_subagents").Kind != JSONNull && v != includeSubagents {
				s.respondError(id, "invalid_request",
					"include_subagents and show_subagents conflict", audit, opFields)
				return
			}
			includeSubagents = v
		}
	}
	timeoutMs := sessionSearchDefaultTimeoutMs
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > sessionSearchMaxTimeoutMs {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("timeout_ms must be between 1 and %d", sessionSearchMaxTimeoutMs),
				audit, opFields)
			return
		}
		timeoutMs = n
	}
	terms := parseSessionSearchTerms(query)
	reqOut := sessionSearchRequest{
		Query: query, Limit: limit, DirFilter: dirFilter,
		IncludeSubagents: includeSubagents, TimeoutMs: timeoutMs,
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	outcome := s.runCodeSessionSearch(reqOut, terms, deadline)
	if !outcome.Available {
		reason := outcome.Reason
		if reason == "" {
			reason = "index_unavailable"
		}
		s.respond(id, map[string]any{
			"ok": true, "action": codeSessionSearchAction,
			"status": "unavailable", "available": false,
			"reason": reason, "sessions": []codeSessionSearchRow{},
			"match_count": 0, "truncated": false, "limit": limit,
			"include_subagents": includeSubagents,
			"timed_out":         false, "no_mutation": true,
			"query_len": len(query), "query_terms": len(terms),
		}, audit)
		return
	}
	rows := outcome.Sessions
	if rows == nil {
		rows = []codeSessionSearchRow{}
	}
	status := outcome.Status
	if status == "" {
		status = "complete"
	}
	fields := map[string]any{
		"ok": true, "action": codeSessionSearchAction, "status": status,
		"available": true, "sessions": rows, "match_count": len(rows),
		"truncated": outcome.Truncated, "limit": limit,
		"include_subagents": includeSubagents,
		"timed_out":         outcome.TimedOut,
		"query_len":         len(query), "query_terms": outcome.QueryTerms,
		"index": map[string]any{
			"status": "ok", "rebuilt": outcome.Rebuilt,
			"updated_sessions": outcome.Updated, "removed_sessions": outcome.Removed,
			"stores": outcome.Stores, "sessions": outcome.Indexed,
			"bytes": outcome.Bytes,
		},
	}
	if dirFilter != "" {
		fields["dir"] = dirFilter
	}
	s.respond(id, fields, audit)
}
