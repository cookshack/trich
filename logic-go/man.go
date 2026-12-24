package logic

import (
	"bytes"
	"fmt"
	"os/exec"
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
/* Bounded async man page read                                               */

const (
	manDefaultTimeoutMs = 5000
	manMaxTimeoutMs     = 30000
	manMaxOutputBytes   = 128 << 10
	manMaxRawBytes      = 512 << 10
	manMaxStderrBytes   = 4096
	manMaxLines         = 4000
	manMaxLineBytes     = 240
	manMaxLinks         = 256
	manMaxSections      = 512
	manMaxRunning       = 4
	manMaxPageBytes     = 64
	manMaxSectionBytes  = 8
	manMaxSpans         = 4096
	manMaxSpansPerLine  = 32

	manStyleNormal    = "normal"
	manStyleHeading   = "heading"
	manStyleLink      = "link"
	manStyleBold      = "bold"
	manStyleItalic    = "italic"
	manStyleUnderline = "underline"

	manStatusOK        = "ok"
	manStatusTimedOut  = "timed_out"
	manStatusCancelled = "cancelled"
)

type manSection struct {
	Title string `json:"title"`
	Line  int    `json:"line"`
	Level int    `json:"level"`
}

type manLink struct {
	Text    string `json:"text"`
	Href    string `json:"href"`
	Page    string `json:"page,omitempty"`
	Section string `json:"section,omitempty"`
	Line    int    `json:"line"`
}

/* Sparse run-length style spans over plain UTF-8 line text. Byte offsets are
 * start-inclusive/end-exclusive in the corresponding res.Lines entry; the
 * default style for uncovered text is normal. Only non-default runs (colored
 * raw text, headings, bold/italic/underline, links) are emitted. */
type manSpan struct {
	Line  int    `json:"line"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Style string `json:"style"`
	Color string `json:"color,omitempty"`
}

type manResult struct {
	Page           string
	Section        string
	Title          string
	Path           string
	Status         string
	Text           string
	Lines          []string
	Spans          []manSpan
	Sections       []manSection
	Links          []manLink
	Truncated      bool
	TruncatedBytes bool
	TruncatedLines bool
	TruncatedWidth bool
	LinksTruncated bool
	SectionsTrunc  bool
	SpansTruncated bool
	TimedOut       bool
	Cancelled      bool
	TimeoutMs      int
	OutputBytes    int
	LineCount      int
}

type manJob struct {
	id              string
	client          *clientState
	reqID           any
	reqKey          string
	audit           *auditMeta
	cancel          chan struct{}
	cancelRequested bool
}

type manEvent struct {
	manID   string
	job     *manJob
	outcome manOutcome
}

type manOutcome struct {
	result  manResult
	code    string
	message string
	extra   map[string]any
	stopped bool
}

var manSectionRe = regexp.MustCompile(`^[1-9][a-z]*$`)
var manHeaderRe = regexp.MustCompile(`^([A-Za-z0-9._+-]+)\(([^)]+)\)`)
var manFooterRe = regexp.MustCompile(`^[A-Z0-9._+-]+\([^)]+\)\s+.*\s+[A-Z0-9._+-]+\([^)]+\)\s*$`)
var manRefRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9._+-]*)\(([1-9][a-z]*)\)`)
var manURLRe = regexp.MustCompile(`(?:https?|ftp|ftps|git|gopher|gophers|irc|ircs|sftp|ssh)://[^\s<>()"']+|mailto:[^\s<>()"']+|news:[^\s<>()"']+|nntp://[^\s<>()"']+`)

func validManPageName(page string) bool {
	if page == "" || len(page) > manMaxPageBytes {
		return false
	}
	for i := 0; i < len(page); i++ {
		c := page[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			continue
		}
		if i > 0 && (c == '-' || c == '.' || c == '_') {
			continue
		}
		return false
	}
	return true
}

func manRequestKey(id any) string {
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

func manEnv() []string {
	base := shellEnv()
	drop := map[string]bool{
		"BROWSER":             true,
		"COLUMNS":             true,
		"GROFF_SGR":           true,
		"LANG":                true,
		"LC_ALL":              true,
		"LINES":               true,
		"MANPAGER":            true,
		"MANROFFOPT":          true,
		"MANWIDTH":            true,
		"MAN_KEEP_FORMATTING": true,
		"MANOPT":              true,
		"PAGER":               true,
	}
	out := make([]string, 0, len(base)+8)
	for _, item := range base {
		name := item
		if i := strings.IndexByte(item, '='); i >= 0 {
			name = item[:i]
		}
		up := strings.ToUpper(name)
		if drop[up] || strings.HasPrefix(up, "LC_") {
			continue
		}
		out = append(out, item)
	}
	out = append(out,
		"LC_ALL=C",
		"LANG=C",
		"MANPAGER=cat",
		"PAGER=cat",
		"MANWIDTH=80",
		"COLUMNS=80",
		"LINES=24",
		"GROFF_NO_SGR=1",
	)
	return out
}

type manBoundedBuffer struct {
	mu        sync.Mutex
	limit     int
	buf       bytes.Buffer
	truncated bool
}

func (b *manBoundedBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() < b.limit {
		room := b.limit - b.buf.Len()
		if len(p) <= room {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:room])
			b.truncated = true
		}
	} else {
		b.truncated = true
	}
	// Report the full write so the child never blocks on a full pipe.
	return len(p), nil
}

func (b *manBoundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *manBoundedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

type manCmdResult struct {
	stdout    string
	stderr    string
	exitCode  int
	truncated bool
	status    string
}

func killManProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}

func runManCommand(args []string, timeout time.Duration, cancelCh, stopCh <-chan struct{}) manCmdResult {
	if timeout <= 0 {
		return manCmdResult{exitCode: -1, status: "timed_out"}
	}
	outBuf := &manBoundedBuffer{limit: manMaxRawBytes}
	errBuf := &manBoundedBuffer{limit: manMaxStderrBytes}
	cmd := exec.Command("man", args...)
	cmd.Env = manEnv()
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return manCmdResult{exitCode: -1, status: "error"}
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	status := "ok"
	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-timer.C:
		status = "timed_out"
		killManProcessGroup(cmd)
		waitErr = <-waitCh
	case <-cancelCh:
		status = "cancelled"
		killManProcessGroup(cmd)
		waitErr = <-waitCh
	case <-stopCh:
		status = "stopped"
		killManProcessGroup(cmd)
		waitErr = <-waitCh
	}
	code := -1
	if cmd.ProcessState != nil {
		if c := cmd.ProcessState.ExitCode(); c >= 0 {
			code = c
		}
	}
	_ = waitErr
	if status == "ok" && waitErr != nil {
		// Exit status is reported through ProcessState; keep the phase status
		// ok so the caller can classify missing vs failed pages.
		status = "ok"
	}
	return manCmdResult{
		stdout:    outBuf.String(),
		stderr:    errBuf.String(),
		exitCode:  code,
		truncated: outBuf.Truncated(),
		status:    status,
	}
}

func parseManCandidatePaths(raw string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, 2)
	for _, line := range strings.Split(raw, "\n") {
		p := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if p == "" || !strings.HasPrefix(p, "/") || len(p) > 4096 {
			continue
		}
		bad := false
		for _, r := range p {
			if r < 0x20 || r == 0x7f {
				bad = true
				break
			}
		}
		if bad || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func manSectionFromPath(path string) string {
	base := filepath.Base(path)
	lower := strings.ToLower(base)
	for _, suf := range []string{".gz", ".xz", ".bz2", ".zst", ".lzma", ".z"} {
		if strings.HasSuffix(lower, suf) {
			base = base[:len(base)-len(suf)]
			break
		}
	}
	idx := strings.LastIndexByte(base, '.')
	if idx >= 0 && idx+1 < len(base) {
		sec := base[idx+1:]
		if manSectionRe.MatchString(sec) {
			return sec
		}
	}
	return ""
}

func manPlainText(raw string) string {
	if raw == "" {
		return ""
	}
	s := stripShellANSI(raw)
	s = strings.ToValidUTF8(s, "\uFFFD")
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch r {
		case '\r':
			continue
		case '\b':
			if len(out) > 0 && out[len(out)-1] != '\n' {
				out = out[:len(out)-1]
			}
		case '\t', '\n':
			out = append(out, r)
		default:
			if r < 0x20 || r == 0x7f {
				continue
			}
			out = append(out, r)
		}
	}
	return strings.TrimRight(string(out), "\n")
}

func truncManUTF8(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && utf8.RuneStart(s[cut]) == false {
		cut--
	}
	return s[:cut]
}

func manHeadingTitle(line string) (string, bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' {
		return "", false
	}
	if len(line) > 64 || strings.ContainsAny(line, "()[]{}\t") {
		return "", false
	}
	hasUpper := false
	for _, r := range line {
		if r >= 'A' && r <= 'Z' {
			hasUpper = true
			continue
		}
		if r >= '0' && r <= '9' {
			continue
		}
		if r == ' ' || r == '-' || r == '/' || r == '&' || r == '.' || r == ',' || r == ':' {
			continue
		}
		return "", false
	}
	if !hasUpper {
		return "", false
	}
	t := strings.TrimRight(line, " \t")
	if len(t) < 2 {
		return "", false
	}
	return t, true
}

func parseManStructure(lines []string) ([]manSection, []manLink, bool, bool) {
	sections := make([]manSection, 0)
	links := make([]manLink, 0)
	sectionsTruncated := false
	linksTruncated := false
	for idx, line := range lines {
		if title, ok := manHeadingTitle(line); ok {
			if len(sections) >= manMaxSections {
				sectionsTruncated = true
			} else {
				sections = append(sections, manSection{Title: title, Line: idx, Level: 1})
			}
		}
		if idx == 0 || manFooterRe.MatchString(line) {
			continue
		}
		for _, m := range manRefRe.FindAllStringSubmatch(line, -1) {
			if len(links) >= manMaxLinks {
				linksTruncated = true
				break
			}
			full := m[0]
			page := strings.ToLower(m[1])
			section := m[2]
			if len(full) > 128 {
				full = truncManUTF8(full, 128)
			}
			links = append(links, manLink{
				Text:    full,
				Href:    "man:" + full,
				Page:    page,
				Section: section,
				Line:    idx,
			})
		}
		for _, m := range manURLRe.FindAllString(line, -1) {
			if len(links) >= manMaxLinks {
				linksTruncated = true
				break
			}
			u := strings.TrimRight(m, ".,;:")
			if u == "" {
				continue
			}
			if len(u) > 240 {
				u = truncManUTF8(u, 240)
			}
			links = append(links, manLink{Text: u, Href: u, Line: idx})
		}
	}
	return sections, links, sectionsTruncated, linksTruncated
}

const (
	manRuneBold uint8 = 1 << iota
	manRuneItalic
	manRuneUnderline
)

type manStyledRune struct {
	R     rune
	Flags uint8
	Color string
}

type manParseState struct {
	bold      bool
	italic    bool
	underline bool
	color     string
}

func manANSIColor(idx int, bright bool) string {
	names := [...]string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"}
	if idx < 0 || idx >= len(names) {
		return ""
	}
	if bright {
		return "bright-" + names[idx]
	}
	return names[idx]
}

func manApplySGR(st *manParseState, params string) {
	parts := strings.Split(params, ";")
	vals := make([]int, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			vals = append(vals, 0)
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			n = 0
		}
		vals = append(vals, n)
	}
	for i := 0; i < len(vals); i++ {
		v := vals[i]
		switch {
		case v == 0:
			*st = manParseState{}
		case v == 1:
			st.bold = true
		case v == 2:
			// Dim intensity: no separate native style; keep normal weight/color.
		case v == 3:
			st.italic = true
		case v == 4, v == 21:
			st.underline = true
		case v == 22:
			st.bold = false
		case v == 23:
			st.italic = false
		case v == 24:
			st.underline = false
		case v >= 30 && v <= 37:
			st.color = manANSIColor(v-30, false)
		case v == 39:
			st.color = ""
		case v >= 90 && v <= 97:
			st.color = manANSIColor(v-90, true)
		case v == 38 || v == 48:
			if i+1 < len(vals) {
				switch vals[i+1] {
				case 5:
					if i+2 < len(vals) {
						i += 2
					} else {
						i++
					}
				case 2:
					if i+4 < len(vals) {
						i += 4
					} else {
						i = len(vals)
					}
				default:
					i++
				}
			}
		}
	}
}

func manTokensText(tokens []manStyledRune) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteRune(t.R)
	}
	return strings.TrimRight(b.String(), "\n")
}

/* Convert raw man -Tutf8 output (backspace overstrike and/or SGR, including
 * ANSI color/dim/bold/italic/underline resets) into styled runes. The plain
 * text produced by this path is checked against manPlainText(raw) by the
 * caller; any mismatch falls back to unstyled tokens so plain lines never
 * change for pathological input. */
func manStyledRunes(raw string) ([]manStyledRune, string) {
	if raw == "" {
		return nil, ""
	}
	out := make([]manStyledRune, 0, len(raw))
	var st manParseState
	popped := make([]manStyledRune, 0, 2)
	lastInvalid := false
	appendRune := func(r rune) {
		flags := uint8(0)
		if st.bold {
			flags |= manRuneBold
		}
		if st.italic {
			flags |= manRuneItalic
		}
		if st.underline {
			flags |= manRuneUnderline
		}
		color := st.color
		if len(popped) > 0 {
			lp := popped[len(popped)-1]
			if lp.R == r {
				if lp.Flags&manRuneUnderline != 0 {
					flags |= manRuneUnderline
				}
				flags |= manRuneBold
				if color == "" {
					color = lp.Color
				}
			} else if lp.R == '_' && r != '_' {
				flags |= manRuneUnderline
				if color == "" {
					color = lp.Color
				}
			}
			popped = popped[:0]
		}
		out = append(out, manStyledRune{R: r, Flags: flags, Color: color})
	}
	for i := 0; i < len(raw); {
		c := raw[i]
		if c == 0x1b {
			i++
			if i >= len(raw) {
				break
			}
			if raw[i] == '[' {
				i++
				start := i
				for i < len(raw) {
					b := raw[i]
					i++
					if b >= 0x40 && b <= 0x7e {
						if b == 'm' {
							manApplySGR(&st, raw[start:i-1])
						}
						break
					}
				}
				continue
			}
			if raw[i] == ']' {
				i++
				for i < len(raw) {
					if raw[i] == 0x07 {
						i++
						break
					}
					if raw[i] == 0x1b && i+1 < len(raw) && raw[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
				continue
			}
			i++
			continue
		}
		if c < 0x80 {
			i++
			r := rune(c)
			lastInvalid = false
			switch r {
			case '\r':
				continue
			case '\b':
				if len(out) > 0 && out[len(out)-1].R != '\n' {
					popped = append(popped, out[len(out)-1])
					out = out[:len(out)-1]
				}
				continue
			case '\n':
				popped = popped[:0]
				out = append(out, manStyledRune{R: '\n'})
				continue
			case '\t':
				popped = popped[:0]
				appendRune(r)
				continue
			}
			if r < 0x20 || r == 0x7f {
				continue
			}
			appendRune(r)
			continue
		}
		r, size := utf8.DecodeRuneInString(raw[i:])
		if r == utf8.RuneError && size == 1 {
			i++
			if lastInvalid {
				continue
			}
			lastInvalid = true
			appendRune(utf8.RuneError)
			continue
		}
		i += size
		lastInvalid = false
		if r < 0x20 || r == 0x7f {
			continue
		}
		appendRune(r)
	}
	return out, manTokensText(out)
}

func manPlainTokens(s string) []manStyledRune {
	out := make([]manStyledRune, 0, len(s))
	for _, r := range s {
		out = append(out, manStyledRune{R: r})
	}
	return out
}

func manStyledTokens(raw string) []manStyledRune {
	tokens, text := manStyledRunes(raw)
	want := manPlainText(raw)
	if text != want {
		return manPlainTokens(want)
	}
	end := len(tokens)
	for end > 0 && tokens[end-1].R == '\n' {
		end--
	}
	return tokens[:end]
}

func manTruncRunes(rs []manStyledRune, max int) []manStyledRune {
	if max <= 0 {
		return nil
	}
	used := 0
	end := 0
	for i, r := range rs {
		w := utf8.RuneLen(r.R)
		if w < 0 {
			w = len(string(r.R))
		}
		if used+w > max {
			break
		}
		used += w
		end = i + 1
	}
	return rs[:end]
}

func manRunesString(rs []manStyledRune) string {
	var b strings.Builder
	for _, r := range rs {
		b.WriteRune(r.R)
	}
	return b.String()
}

func manRuneStyle(r manStyledRune) (string, string) {
	parts := make([]string, 0, 3)
	if r.Flags&manRuneBold != 0 {
		parts = append(parts, manStyleBold)
	}
	if r.Flags&manRuneItalic != 0 {
		parts = append(parts, manStyleItalic)
	}
	if r.Flags&manRuneUnderline != 0 {
		parts = append(parts, manStyleUnderline)
	}
	if len(parts) == 0 {
		return manStyleNormal, r.Color
	}
	return strings.Join(parts, "-"), r.Color
}

func buildManSpans(lines []string, lineRunes [][]manStyledRune,
	links []manLink) ([]manSpan, bool) {
	spans := make([]manSpan, 0)
	truncated := false
	linkRanges := make(map[int][][2]int)
	for _, l := range links {
		if l.Line < 0 || l.Line >= len(lines) || l.Text == "" {
			continue
		}
		line := lines[l.Line]
		p := 0
		for p < len(line) {
			idx := strings.Index(line[p:], l.Text)
			if idx < 0 {
				break
			}
			off := p + idx
			linkRanges[l.Line] = append(linkRanges[l.Line],
				[2]int{off, off + len(l.Text)})
			p = off + len(l.Text)
			if p <= off {
				break
			}
		}
	}
	type runStyle struct {
		start int
		end   int
		style string
		color string
	}
outer:
	for li, rs := range lineRunes {
		if li >= len(lines) {
			break
		}
		text := lines[li]
		_, heading := manHeadingTitle(text)
		ranges := linkRanges[li]
		lineSpans := make([]manSpan, 0, 8)
		bytePos := 0
		cur := runStyle{}
		haveCur := false
		flush := func() {
			if !haveCur {
				return
			}
			if cur.end > cur.start && (cur.style != manStyleNormal || cur.color != "") {
				lineSpans = append(lineSpans, manSpan{
					Line: li, Start: cur.start, End: cur.end,
					Style: cur.style, Color: cur.color,
				})
			}
			haveCur = false
		}
		for _, r := range rs {
			w := utf8.RuneLen(r.R)
			if w < 0 {
				w = len(string(r.R))
			}
			start := bytePos
			end := start + w
			bytePos = end
			style, color := manRuneStyle(r)
			if heading {
				style, color = manStyleHeading, ""
			}
			for _, rg := range ranges {
				if start >= rg[0] && start < rg[1] {
					style, color = manStyleLink, ""
					break
				}
			}
			if style == manStyleNormal && color == "" {
				flush()
				continue
			}
			if haveCur && cur.style == style && cur.color == color &&
				cur.end == start {
				cur.end = end
				continue
			}
			flush()
			cur = runStyle{start: start, end: end, style: style, color: color}
			haveCur = true
		}
		flush()
		if len(lineSpans) > manMaxSpansPerLine {
			lineSpans = lineSpans[:manMaxSpansPerLine]
			truncated = true
		}
		for _, sp := range lineSpans {
			if len(spans) >= manMaxSpans {
				truncated = true
				break outer
			}
			spans = append(spans, sp)
		}
	}
	return spans, truncated
}

func applyManRendered(res *manResult, raw string, rawTruncated bool) {
	tokens := manStyledTokens(raw)
	rawLines := make([][]manStyledRune, 0, 64)
	cur := make([]manStyledRune, 0, 240)
	for _, t := range tokens {
		if t.R == '\n' {
			rawLines = append(rawLines, cur)
			cur = make([]manStyledRune, 0, 240)
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		rawLines = append(rawLines, cur)
	}
	lines := make([]string, 0, len(rawLines))
	lineRunes := make([][]manStyledRune, 0, len(rawLines))
	total := 0
	widthTruncated := false
	lineTruncated := false
	bytesTruncated := false
	for _, rs := range rawLines {
		if len(lines) >= manMaxLines {
			lineTruncated = true
			break
		}
		line := manRunesString(rs)
		if len(line) > manMaxLineBytes {
			rs = manTruncRunes(rs, manMaxLineBytes)
			line = manRunesString(rs)
			widthTruncated = true
		}
		sep := 0
		if len(lines) > 0 {
			sep = 1
		}
		if total+sep+len(line) > manMaxOutputBytes {
			room := manMaxOutputBytes - total - sep
			if room > 0 {
				cut := manTruncRunes(rs, room)
				cutText := manRunesString(cut)
				lines = append(lines, cutText)
				lineRunes = append(lineRunes, cut)
				total += sep + len(cutText)
			}
			bytesTruncated = true
			break
		}
		lines = append(lines, line)
		lineRunes = append(lineRunes, rs)
		total += sep + len(line)
	}
	if rawTruncated {
		bytesTruncated = true
	}
	res.Lines = lines
	res.Text = strings.Join(lines, "\n")
	res.LineCount = len(lines)
	res.OutputBytes = len(res.Text)
	res.TruncatedWidth = widthTruncated
	res.TruncatedLines = lineTruncated
	res.TruncatedBytes = bytesTruncated
	if res.Title == "" {
		for i, line := range lines {
			if i > 8 {
				break
			}
			if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
				continue
			}
			if m := manHeaderRe.FindStringSubmatch(line); m != nil {
				res.Title = m[1]
				if res.Section == "" {
					res.Section = m[2]
				}
				break
			}
		}
	}
	if res.Title == "" {
		res.Title = strings.ToUpper(res.Page)
	}
	sections, links, sectionsTrunc, linksTrunc := parseManStructure(lines)
	spans, spansTrunc := buildManSpans(lines, lineRunes, links)
	res.Sections = sections
	res.Links = links
	res.Spans = spans
	res.SectionsTrunc = sectionsTrunc
	res.LinksTruncated = linksTrunc
	res.SpansTruncated = spansTrunc
	res.Truncated = res.TruncatedBytes || res.TruncatedLines ||
		res.TruncatedWidth || res.LinksTruncated || res.SectionsTrunc ||
		res.SpansTruncated
}

func runManPage(page, section string, timeoutMs int, cancelCh, stopCh <-chan struct{}) manOutcome {
	res := manResult{
		Page:      page,
		Section:   section,
		Status:    manStatusOK,
		Lines:     []string{},
		Spans:     []manSpan{},
		Sections:  []manSection{},
		Links:     []manLink{},
		TimeoutMs: timeoutMs,
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	remaining := func() time.Duration { return time.Until(deadline) }

	resolveArgs := []string{"-w", "-a"}
	if section != "" {
		resolveArgs = append(resolveArgs, "-s", section)
	}
	resolveArgs = append(resolveArgs, "--", page)
	rr := runManCommand(resolveArgs, remaining(), cancelCh, stopCh)
	switch rr.status {
	case "stopped":
		return manOutcome{stopped: true}
	case "timed_out":
		res.Status = manStatusTimedOut
		res.TimedOut = true
		return manOutcome{result: res}
	case "cancelled":
		res.Status = manStatusCancelled
		res.Cancelled = true
		return manOutcome{result: res}
	case "error":
		return manOutcome{code: "man_failed", message: "cannot run man"}
	}
	if rr.exitCode != 0 && strings.TrimSpace(rr.stdout) == "" {
		lower := strings.ToLower(rr.stderr)
		if rr.exitCode == 16 || strings.Contains(lower, "no manual entry") {
			return manOutcome{code: "not_found", message: "man page not found"}
		}
		return manOutcome{code: "man_failed", message: "cannot resolve man page"}
	}
	paths := parseManCandidatePaths(rr.stdout)
	if len(paths) == 0 {
		return manOutcome{code: "not_found", message: "man page not found"}
	}
	if len(paths) > 1 {
		sections := make([]string, 0, len(paths))
		seen := make(map[string]bool)
		for _, p := range paths {
			sec := manSectionFromPath(p)
			if sec == "" || seen[sec] {
				continue
			}
			seen[sec] = true
			sections = append(sections, sec)
		}
		return manOutcome{
			code:    "man_ambiguous",
			message: "man page exists in multiple sections; specify section",
			extra:   map[string]any{"sections": sections},
		}
	}
	res.Path = paths[0]
	if res.Section == "" {
		res.Section = manSectionFromPath(res.Path)
	}
	renderArgs := []string{"-Tutf8", "-P", "cat"}
	if res.Section != "" {
		renderArgs = append(renderArgs, "-s", res.Section)
	}
	renderArgs = append(renderArgs, "--", page)
	rm := runManCommand(renderArgs, remaining(), cancelCh, stopCh)
	switch rm.status {
	case "stopped":
		return manOutcome{stopped: true}
	case "timed_out":
		res.Status = manStatusTimedOut
		res.TimedOut = true
		applyManRendered(&res, rm.stdout, rm.truncated)
		return manOutcome{result: res}
	case "cancelled":
		res.Status = manStatusCancelled
		res.Cancelled = true
		applyManRendered(&res, rm.stdout, rm.truncated)
		return manOutcome{result: res}
	case "error":
		return manOutcome{code: "man_failed", message: "cannot run man"}
	}
	if rm.exitCode != 0 {
		lower := strings.ToLower(rm.stderr)
		if rm.exitCode == 16 || strings.Contains(lower, "no manual entry") {
			return manOutcome{code: "not_found", message: "man page not found"}
		}
		return manOutcome{code: "man_failed", message: "cannot render man page"}
	}
	applyManRendered(&res, rm.stdout, rm.truncated)
	return manOutcome{result: res}
}

func (s *contextService) sendManEvent(ev manEvent) {
	if s == nil {
		return
	}
	select {
	case s.manEvents <- ev:
	case <-s.stopCh:
	}
}

func (s *contextService) handleManEvent(ev manEvent) {
	if s == nil || ev.job == nil {
		return
	}
	if cur := s.manJobs[ev.manID]; cur != ev.job {
		return
	}
	delete(s.manJobs, ev.manID)
	if ev.outcome.code != "" {
		fields := map[string]any{
			"ok":    false,
			"code":  ev.outcome.code,
			"error": ev.outcome.message,
		}
		for k, v := range ev.outcome.extra {
			fields[k] = v
		}
		s.respondTo(ev.job.client, ev.job.reqID, fields, ev.job.audit)
		return
	}
	res := ev.outcome.result
	fields := map[string]any{
		"ok":                 true,
		"man_id":             ev.manID,
		"page":               res.Page,
		"section":            res.Section,
		"title":              res.Title,
		"path":               res.Path,
		"status":             res.Status,
		"text":               res.Text,
		"lines":              res.Lines,
		"spans":              res.Spans,
		"sections":           res.Sections,
		"links":              res.Links,
		"truncated":          res.Truncated,
		"truncated_bytes":    res.TruncatedBytes,
		"truncated_lines":    res.TruncatedLines,
		"truncated_width":    res.TruncatedWidth,
		"links_truncated":    res.LinksTruncated,
		"sections_truncated": res.SectionsTrunc,
		"spans_truncated":    res.SpansTruncated,
		"timed_out":          res.TimedOut,
		"cancelled":          res.Cancelled,
		"timeout_ms":         res.TimeoutMs,
		"output_bytes":       res.OutputBytes,
		"line_count":         res.LineCount,
		"limits": map[string]any{
			"max_output_bytes":   manMaxOutputBytes,
			"max_lines":          manMaxLines,
			"max_line_bytes":     manMaxLineBytes,
			"max_links":          manMaxLinks,
			"max_sections":       manMaxSections,
			"max_spans":          manMaxSpans,
			"max_spans_per_line": manMaxSpansPerLine,
			"max_concurrent":     manMaxRunning,
			"max_timeout_ms":     manMaxTimeoutMs,
		},
	}
	s.respondTo(ev.job.client, ev.job.reqID, fields, ev.job.audit)
}

func (s *contextService) handleMan(req *JsonVal, id any, audit *auditMeta) {
	pageVal := jsonGet(req, "page")
	if pageVal == nil || pageVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "man needs a string page", audit, nil)
		return
	}
	page := pageVal.Str
	if !validManPageName(page) {
		s.respondError(id, "invalid_request", "invalid man page name", audit, nil)
		return
	}
	section := ""
	if sv := jsonGet(req, "section"); sv != nil && sv.Kind != JSONNull {
		switch sv.Kind {
		case JSONString:
			if len(sv.Str) > manMaxSectionBytes || !manSectionRe.MatchString(sv.Str) {
				s.respondError(id, "invalid_request", "invalid man section", audit, nil)
				return
			}
			section = sv.Str
		case JSONNumber:
			n, ok := jsonIntStrict(sv)
			if !ok || n < 1 || n > 9 {
				s.respondError(id, "invalid_request", "invalid man section", audit, nil)
				return
			}
			section = strconv.Itoa(n)
		default:
			s.respondError(id, "invalid_request", "man section must be a string or integer", audit, nil)
			return
		}
	}
	timeoutMs := manDefaultTimeoutMs
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > manMaxTimeoutMs {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("timeout_ms must be between 1 and %d", manMaxTimeoutMs), audit, nil)
			return
		}
		timeoutMs = n
	}
	if len(s.manJobs) >= manMaxRunning {
		s.respondError(id, "event_failed",
			fmt.Sprintf("too many running man page reads (max %d)", manMaxRunning), audit, nil)
		return
	}
	s.nextManID++
	manID := fmt.Sprintf("man-%d", s.nextManID)
	client := s.cur
	auditCopy := (*auditMeta)(nil)
	if audit != nil {
		c := *audit
		auditCopy = &c
	}
	job := &manJob{
		id: manID, client: client, reqID: id,
		reqKey: manRequestKey(id), audit: auditCopy,
		cancel: make(chan struct{}),
	}
	s.manJobs[manID] = job
	cancelCh := job.cancel
	s.manWG.Add(1)
	go func() {
		defer s.manWG.Done()
		outcome := runManPage(page, section, timeoutMs, cancelCh, s.stopCh)
		if outcome.stopped {
			return
		}
		s.sendManEvent(manEvent{manID: manID, job: job, outcome: outcome})
	}()
}

func (s *contextService) cancelManJob(job *manJob) {
	if job == nil {
		return
	}
	if job.cancelRequested == false {
		job.cancelRequested = true
		close(job.cancel)
	}
}

func (s *contextService) handleManCancel(req *JsonVal, id any, audit *auditMeta) {
	owner := s.cur
	manVal := jsonGet(req, "man_id")
	reqVal := jsonGet(req, "request_id")
	haveMan := manVal != nil && manVal.Kind != JSONNull
	haveReq := reqVal != nil && reqVal.Kind != JSONNull
	if haveMan && manVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "man-cancel man_id must be a string", audit, nil)
		return
	}
	if haveReq && reqVal.Kind != JSONString && reqVal.Kind != JSONNumber {
		s.respondError(id, "invalid_request", "man-cancel request_id must be a string or number", audit, nil)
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
	ids := make([]string, 0, len(s.manJobs))
	for mid, job := range s.manJobs {
		if job.client == nil || job.client != owner {
			continue
		}
		match := true
		if haveMan {
			match = mid == manVal.Str
		}
		if haveReq {
			match = match && job.reqKey == targetReqKey && targetReqKey != ""
		}
		if match {
			ids = append(ids, mid)
		}
	}
	sort.Strings(ids)
	if (haveMan || haveReq) && len(ids) == 0 {
		s.respondError(id, "not_found", "no matching running man page read", audit, nil)
		return
	}
	cancelled := make([]string, 0, len(ids))
	for _, mid := range ids {
		job := s.manJobs[mid]
		if job == nil {
			continue
		}
		s.cancelManJob(job)
		cancelled = append(cancelled, mid)
	}
	s.respond(id, map[string]any{
		"ok":              true,
		"cancelled":       len(cancelled) > 0,
		"cancelled_count": len(cancelled),
		"man_ids":         cancelled,
	}, audit)
}

func (s *contextService) cancelMansForClient(c *clientState) {
	if s == nil || c == nil {
		return
	}
	for mid, job := range s.manJobs {
		if job != nil && job.client == c {
			delete(s.manJobs, mid)
			s.cancelManJob(job)
		}
	}
}
