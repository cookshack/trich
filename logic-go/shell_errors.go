package logic

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Compiler/tool diagnostic parsing and navigation for shell/compile output
// views. Diagnostics are derived lazily (or when a command completes) from
// the bounded output lines already held by shellViewState; they are never
// persisted to restore metadata. Counts, paths, messages and line lengths are
// all bounded deterministically.
const (
	shellDiagMaxCount        = 64
	shellDiagMaxLineBytes    = 4096
	shellDiagMaxMessageBytes = 240
	shellDiagMaxPathBytes    = 240
	shellDiagMaxNumber       = 100000000
)

// shellDiagnostic is one navigable compiler/tool diagnostic. Path is always a
// workspace-relative slash path confined to the workspace. OutputLine is the
// 0-based line index in the owning output view.
type shellDiagnostic struct {
	Path       string `json:"path"`
	Line       int    `json:"line"`
	Col        int    `json:"col"`
	Severity   string `json:"severity"`
	Message    string `json:"message"`
	OutputLine int    `json:"output_line"`
}

func truncShellDiagText(s string, max int) string {
	if max < 0 {
		max = 0
	}
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	if cut == 0 && max > 0 {
		// The first rune itself is larger than max; return a safe empty string
		// rather than splitting it.
		return ""
	}
	return s[:cut]
}

func stripShellANSI(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			out = append(out, s[i])
			i++
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		if s[i] == '[' {
			i++
			for i < len(s) {
				c := s[i]
				i++
				if c >= 0x40 && c <= 0x7e {
					break
				}
			}
			continue
		}
		if s[i] == ']' {
			i++
			for i < len(s) {
				if s[i] == 0x07 {
					i++
					break
				}
				if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
			continue
		}
		i++
	}
	return string(out)
}

func looksLikeShellDiagPath(p string) bool {
	if p == "" || p[0] == '-' || p[0] == ' ' || p[len(p)-1] == ' ' {
		return false
	}
	hasAlpha := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c <= 0x20 || c == 0x7f || c == '"' || c == '\'' ||
			c == '<' || c == '>' || c == '|' {
			return false
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			c == '_' || c == '/' || c == '.' {
			hasAlpha = true
		}
	}
	return hasAlpha
}

// parseShellDiagnosticLine recognizes common compiler/tool diagnostic lines:
//
//	path:line:col: error: msg        (gcc/clang; warning/fatal error too)
//	path:line[:col]: msg             (Go; generic file:line:col)
//
// Lines with control/whitespace paths, zero/absurd line numbers, notes and
// empty messages are ignored. Severity prefixes are split from the bounded
// message; an unprefixed generic line defaults to severity "error".
func parseShellDiagnosticLine(raw string) (shellDiagnostic, bool) {
	var d shellDiagnostic
	s := strings.TrimSpace(stripShellANSI(raw))
	if s == "" || strings.HasPrefix(s, "$ ") ||
		strings.HasPrefix(s, "### Compile") {
		return d, false
	}
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return d, false
	}
	pathRaw := s[:colon]
	if !looksLikeShellDiagPath(pathRaw) {
		return d, false
	}
	rest := s[colon+1:]
	if rest == "" {
		return d, false
	}
	i := 0
	line := 0
	digits := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		if line > shellDiagMaxNumber/10 {
			return d, false
		}
		line = line*10 + int(rest[i]-'0')
		if line > shellDiagMaxNumber {
			return d, false
		}
		i++
		digits++
	}
	if digits == 0 || line < 1 {
		return d, false
	}
	if i >= len(rest) || rest[i] != ':' {
		return d, false
	}
	i++
	col := 1
	msgStart := i
	if i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		j := i
		c := 0
		cdigits := 0
		for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			if c > shellDiagMaxNumber/10 {
				return d, false
			}
			c = c*10 + int(rest[j]-'0')
			if c > shellDiagMaxNumber {
				return d, false
			}
			j++
			cdigits++
		}
		if cdigits > 0 && j < len(rest) && rest[j] == ':' {
			if c < 1 {
				return d, false
			}
			col = c
			msgStart = j + 1
		}
	}
	msg := strings.TrimSpace(rest[msgStart:])
	if msg == "" {
		return d, false
	}
	severity := "error"
	lower := strings.ToLower(msg)
	switch {
	case strings.HasPrefix(lower, "fatal error:"):
		severity = "fatal"
		msg = strings.TrimSpace(msg[len("fatal error:"):])
	case strings.HasPrefix(lower, "fatal:"):
		severity = "fatal"
		msg = strings.TrimSpace(msg[len("fatal:"):])
	case strings.HasPrefix(lower, "error:"):
		severity = "error"
		msg = strings.TrimSpace(msg[len("error:"):])
	case strings.HasPrefix(lower, "warning:"):
		severity = "warning"
		msg = strings.TrimSpace(msg[len("warning:"):])
	case strings.HasPrefix(lower, "warn:"):
		severity = "warning"
		msg = strings.TrimSpace(msg[len("warn:"):])
	case strings.HasPrefix(lower, "note:"):
		return d, false
	}
	if msg == "" {
		return d, false
	}
	d.Path = pathRaw
	d.Line = line
	d.Col = col
	d.Severity = severity
	d.Message = msg
	return d, true
}

func shellDiagExists(root, rel string) bool {
	base := root
	if base == "" {
		base = "."
	}
	_, err := os.Stat(resolveWorkPath(base, rel))
	return err == nil
}

// resolveShellDiagPath converts a parsed diagnostic path into a path value.
// Paths inside the launch cwd stay cwd-relative; paths outside (absolute, `..`,
// or relative to an outside cwd) are returned as absolute paths so OS access
// controls whether open-file succeeds.
func resolveShellDiagPath(root, cwd, raw string) (string, bool) {
	base := root
	if base == "" {
		base = "."
	}
	if raw == "" || servicePathHasControl(raw) ||
		strings.ContainsRune(raw, 0) {
		return "", false
	}
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		baseAbs = filepath.Clean(base)
	}
	toKey := func(abs string) string {
		abs = filepath.Clean(abs)
		if rel, rerr := filepath.Rel(baseAbs, abs); rerr == nil &&
			rel != ".." && strings.HasPrefix(rel, ".."+string(filepath.Separator)) == false &&
			filepath.IsAbs(rel) == false && rel != "." {
			return filepath.ToSlash(rel)
		}
		return abs
	}
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
		return toKey(raw), true
	}
	rawClean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(raw)))
	if rawClean == "" || rawClean == "." || rawClean == "/" {
		return "", false
	}
	cwdClean := strings.TrimSpace(strings.ReplaceAll(cwd, "\\", "/"))
	if cwdClean == "." || cwdClean == "/" || cwdClean == "" {
		cwdClean = ""
	}
	if cwdClean != "" {
		var cand string
		if filepath.IsAbs(cwdClean) {
			cand = filepath.Clean(filepath.Join(cwdClean, filepath.FromSlash(raw)))
		} else {
			joined := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.FromSlash(cwdClean), filepath.FromSlash(raw))))
			cand = joined
		}
		candKey := toKey(cand)
		if filepath.IsAbs(cand) || shellDiagExists(baseAbs, candKey) {
			if filepath.IsAbs(cand) || shellDiagExists(baseAbs, toKey(resolveWorkPath(baseAbs, cand))) {
				return toKey(cand), true
			}
		}
	}
	if shellDiagExists(baseAbs, rawClean) {
		return rawClean, true
	}
	if cwdClean != "" {
		if filepath.IsAbs(cwdClean) {
			return toKey(filepath.Join(cwdClean, filepath.FromSlash(raw))), true
		}
		return filepath.ToSlash(filepath.Clean(filepath.Join(filepath.FromSlash(cwdClean), filepath.FromSlash(raw)))), true
	}
	return rawClean, true
}

func parseShellDiagnostics(lines []string, root, cwd, secret string) ([]shellDiagnostic, bool) {
	return parseShellDiagnosticsSource(len(lines), func(i int) string {
		if i < 0 || i >= len(lines) {
			return ""
		}
		return lines[i]
	}, root, cwd, secret)
}

func parseShellDiagnosticsSource(lineCount int, getLine func(int) string, root, cwd, secret string) ([]shellDiagnostic, bool) {
	out := make([]shellDiagnostic, 0)
	truncated := false
	for idx := 0; idx < lineCount; idx++ {
		if len(out) >= shellDiagMaxCount {
			truncated = true
			break
		}
		raw := getLine(idx)
		line := raw
		if len(line) > shellDiagMaxLineBytes {
			line = line[:shellDiagMaxLineBytes]
		}
		d, ok := parseShellDiagnosticLine(line)
		if !ok {
			continue
		}
		path, ok := resolveShellDiagPath(root, cwd, d.Path)
		if !ok {
			continue
		}
		d.Path = truncShellDiagText(redactShellError(path, secret), shellDiagMaxPathBytes)
		msg := redactShellError(d.Message, secret)
		d.Message = truncShellDiagText(msg, shellDiagMaxMessageBytes)
		d.OutputLine = idx
		out = append(out, d)
	}
	return out, truncated
}

// ensureDiagnostics lazily parses the output lines once per completed run (or
// on demand for navigation). It is bounded by shellDiagMaxCount and never
// touches restore/file state.
func (o *shellViewState) ensureDiagnostics(root, secret string) {
	if o == nil || o.diagParsed {
		return
	}
	o.diagParsed = true
	if o.spool != nil {
		o.Diagnostics, o.DiagnosticsTruncated = parseShellDiagnosticsSource(
			o.spool.lineCount(), func(i int) string { return o.spool.lineAt(i) },
			root, o.Cwd, secret)
	} else {
		o.Diagnostics, o.DiagnosticsTruncated = parseShellDiagnostics(o.lines, root, o.Cwd, secret)
	}
	o.DiagnosticCount = len(o.Diagnostics)
	o.DiagnosticLimit = shellDiagMaxCount
	if o.DiagnosticIndex < 0 || o.DiagnosticIndex >= o.DiagnosticCount {
		o.DiagnosticIndex = -1
	}
}

func (o *shellViewState) resetDiagnostics() {
	if o == nil {
		return
	}
	o.diagParsed = false
	o.Diagnostics = nil
	o.DiagnosticsTruncated = false
	o.DiagnosticCount = 0
	o.DiagnosticLimit = shellDiagMaxCount
	o.DiagnosticIndex = -1
}

func (s *contextService) shellDiagOpenStatus(root string, d shellDiagnostic) (string, string) {
	if d.Path == "" || !pathAttemptOK(d.Path) {
		return "invalid_path", "diagnostic path is invalid"
	}
	base := root
	if base == "" {
		base = "."
	}
	full := resolveWorkPath(base, d.Path)
	fi, err := os.Stat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return "missing_file", "diagnostic file does not exist"
		}
		if os.IsPermission(err) {
			return "unreadable", "diagnostic file cannot be read: permission denied"
		}
		return "unreadable", "diagnostic file cannot be read"
	}
	if !fi.Mode().IsRegular() {
		if fi.IsDir() {
			return "not_file", "diagnostic path is a directory"
		}
		return "not_file", "diagnostic path is not a regular file"
	}
	if binaryFileAt(full, d.Path, fi.Size()) {
		return "binary_file", "binary file not opened as text"
	}
	return "", ""
}

func shellDiagResponseFields(fields map[string]any, d shellDiagnostic) {
	fields["path"] = d.Path
	fields["line"] = d.Line
	fields["col"] = d.Col
	fields["severity"] = d.Severity
	fields["message"] = d.Message
	fields["output_line"] = d.OutputLine
	fields["diagnostic"] = d
}

// handleShellError implements the shell-error op used by the host's
// next/previous error commands. Navigation persists a 0-based diagnostic
// index on the output view and selects the next/prev openable diagnostic,
// skipping invalid/missing/directory/binary/escaping targets. It stops at the
// ends (status "end"/"start", matching Trich's "That's all" behavior) without
// wrapping. It does not open files itself; the host follows a "selected"
// response with its existing open-file replace request so point/reveal are
// identical to interactive open-file. action "line" selects a diagnostic on a
// specific 0-based output line (Enter on an output line). Non-matching and
// non-openable cases respond ok:true with a non-fatal status and no mutation.
func (s *contextService) handleShellError(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "next"
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "shell-error action must be a string", audit, nil)
			return
		}
		action = v.Str
	}
	if action != "next" && action != "prev" && action != "line" {
		s.respondError(id, "invalid_request",
			"shell-error action must be next, prev or line", audit, nil)
		return
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || v.Str == "" {
			s.respondError(id, "invalid_request", "shell-error view must be a string", audit, nil)
			return
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			s.respondError(id, "view_not_found", "unknown view: "+v.Str, audit, nil)
			return
		}
	} else if s.vm != nil && s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	}
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		s.respondError(id, "invalid_request",
			"shell-error needs a shell/compile output view", audit, nil)
		return
	}
	out := rec.Output
	root := s.shellRoot()
	out.ensureDiagnostics(root, s.authToken)
	fields := map[string]any{
		"ok":                    true,
		"error_nav":             true,
		"action":                action,
		"view_id":               rec.ID,
		"diagnostic_count":      len(out.Diagnostics),
		"diagnostic_limit":      shellDiagMaxCount,
		"diagnostic_index":      out.DiagnosticIndex,
		"diagnostics_truncated": out.DiagnosticsTruncated,
	}
	addCurrent := func() {
		fields["diagnostic_index"] = out.DiagnosticIndex
		if out.DiagnosticIndex >= 0 && out.DiagnosticIndex < len(out.Diagnostics) {
			shellDiagResponseFields(fields, out.Diagnostics[out.DiagnosticIndex])
		}
	}
	selectIndex := func(idx int, skipped int) {
		changedSel := out.DiagnosticIndex != idx
		out.DiagnosticIndex = idx
		if changedSel {
			out.touch()
		}
		fields["diagnostic_index"] = idx
		if skipped > 0 {
			fields["skipped"] = skipped
		}
		fields["status"] = "selected"
		shellDiagResponseFields(fields, out.Diagnostics[idx])
		s.seq++
		snap := s.makeSnapshot(audit)
		fields["view"] = s.snapView(&snap)
		s.respond(id, fields, audit)
		s.publish(snap)
	}
	if len(out.Diagnostics) == 0 {
		fields["status"] = "no_errors"
		s.respond(id, fields, audit)
		return
	}
	if action == "line" {
		lv := jsonGet(req, "line")
		if lv == nil || lv.Kind == JSONNull {
			s.respondError(id, "invalid_request",
				"shell-error action line needs a non-negative integer line", audit, nil)
			return
		}
		line, ok := jsonIntStrict(lv)
		if !ok || line < 0 || line > shellDiagMaxNumber {
			s.respondError(id, "invalid_request",
				"line must be a non-negative integer within range", audit, nil)
			return
		}
		idx := -1
		for i, d := range out.Diagnostics {
			if d.OutputLine == line {
				idx = i
				break
			}
		}
		if idx < 0 {
			fields["status"] = "no_diagnostic_on_line"
			s.respond(id, fields, audit)
			return
		}
		if reason, detail := s.shellDiagOpenStatus(root, out.Diagnostics[idx]); reason != "" {
			fields["status"] = reason
			fields["reason"] = detail
			shellDiagResponseFields(fields, out.Diagnostics[idx])
			s.respond(id, fields, audit)
			return
		}
		selectIndex(idx, 0)
		return
	}
	n := len(out.Diagnostics)
	dir := 1
	start := 0
	if action == "next" {
		if out.DiagnosticIndex >= n-1 {
			fields["status"] = "end"
			addCurrent()
			s.respond(id, fields, audit)
			return
		}
		if out.DiagnosticIndex < 0 {
			start = 0
		} else {
			start = out.DiagnosticIndex + 1
		}
	} else {
		dir = -1
		if out.DiagnosticIndex >= 0 && out.DiagnosticIndex <= 0 {
			fields["status"] = "start"
			addCurrent()
			s.respond(id, fields, audit)
			return
		}
		if out.DiagnosticIndex < 0 {
			start = n - 1
		} else if out.DiagnosticIndex > n-1 {
			start = n - 1
		} else {
			start = out.DiagnosticIndex - 1
		}
	}
	found := -1
	skipped := 0
	lastReason := ""
	lastDetail := ""
	lastDiag := shellDiagnostic{}
	for i := start; i >= 0 && i < n; i += dir {
		reason, detail := s.shellDiagOpenStatus(root, out.Diagnostics[i])
		if reason == "" {
			found = i
			break
		}
		skipped++
		lastReason = reason
		lastDetail = detail
		lastDiag = out.Diagnostics[i]
	}
	if found < 0 {
		if lastReason == "" {
			lastReason = "no_openable"
			lastDetail = "no openable diagnostic"
		}
		fields["status"] = lastReason
		fields["reason"] = lastDetail
		if skipped > 0 {
			fields["skipped"] = skipped
			shellDiagResponseFields(fields, lastDiag)
		}
		s.respond(id, fields, audit)
		return
	}
	selectIndex(found, skipped)
}
