package logic

import (
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Bounded deterministic GFM/CommonMark markdown parser and layout model      */
/*                                                                            */
/* Stdlib-only, layout-agnostic block/inline model plus a width-aware render  */
/* pass that produces plain display lines, sparse style spans, link spans and */
/* heading anchors. Every stage is bounded (source bytes/lines, nesting,      */
/* rendered lines/line bytes/spans/links/tables) so malformed, binary or      */
/* oversized inputs fall back deterministically with no panics or hangs.     */

const (
	markdownMaxSourceBytes   = 256 << 10
	markdownMaxSourceLines   = 4000
	markdownMaxSourceLineLen = 4096
	markdownMaxRenderedLines = 3000
	markdownMaxRenderedLine  = 512
	markdownMaxSpans         = 4096
	markdownMaxSpansPerLine  = 64
	markdownMaxLinks         = 512
	markdownMaxAnchors       = 512
	markdownMaxHeadings      = 512
	markdownMaxCodeBlocks    = 128
	markdownMaxTableCells    = 128
	markdownMaxTableRows     = 128
	markdownMaxTableCols     = 24
	markdownTableMaxColWidth = 48
	markdownMaxBlockDepth    = 12
	markdownMaxInlineDepth   = 12
	markdownDefaultWidth     = 72
	markdownMinWidth         = 20
	markdownMaxWidth         = 240
	markdownMaxFallbackLines = 40
)

type mdBlockKind int

const (
	mdBlockParagraph mdBlockKind = iota
	mdBlockHeading
	mdBlockCode
	mdBlockQuote
	mdBlockList
	mdBlockRule
	mdBlockTable
	mdBlockHTML
	mdBlockMath
)

type mdAlign int

const (
	mdAlignNone mdAlign = iota
	mdAlignLeft
	mdAlignCenter
	mdAlignRight
)

type mdInlineKind int

const (
	mdInlineText mdInlineKind = iota
	mdInlineCode
	mdInlineEm
	mdInlineStrong
	mdInlineStrike
	mdInlineLink
	mdInlineImage
	mdInlineSoftBreak
	mdInlineHardBreak
	mdInlineHTML
	mdInlineMath
)

type mdInline struct {
	kind     mdInlineKind
	text     string
	children []mdInline
	url      string
	title    string
	display  bool
}

type mdListItem struct {
	task        int // -1 no task, 0 unchecked, 1 checked
	blankBefore bool
	blocks      []mdBlock
}

type mdBlock struct {
	kind     mdBlockKind
	level    int
	inlines  []mdInline
	info     string
	text     string
	children []mdBlock
	ordered  bool
	start    int
	items    []mdListItem
	aligns   []mdAlign
	header   [][]mdInline
	rows     [][][]mdInline
	raw      string
}

type mdDocument struct {
	blocks    []mdBlock
	truncated bool
	lineCount int
}

type mdParseState struct {
	truncated bool
}

type mdStyledRune struct {
	r     rune
	style string
	link  *mdLinkMeta
}

type mdLinkMeta struct {
	href   string
	text   string
	kind   string
	anchor string
}

type mdSpan struct {
	Line  int    `json:"line"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Style string `json:"style"`
}

type mdLink struct {
	Line   int    `json:"line"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Text   string `json:"text"`
	Href   string `json:"href"`
	Kind   string `json:"kind"`
	Anchor string `json:"anchor,omitempty"`
}

type mdAnchor struct {
	ID    string `json:"id"`
	Line  int    `json:"line"`
	Level int    `json:"level"`
	Text  string `json:"text"`
}

type mdHeading struct {
	Level  int    `json:"level"`
	Line   int    `json:"line"`
	Text   string `json:"text"`
	Anchor string `json:"anchor"`
}

type mdCodeBlock struct {
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Lang      string `json:"lang,omitempty"`
	PadCols   int    `json:"-"`
}

type mdRendered struct {
	Lines          []string
	LineScales     []float64
	Spans          []mdSpan
	Links          []mdLink
	Anchors        []mdAnchor
	Headings       []mdHeading
	CodeBlocks     []mdCodeBlock
	Truncated      bool
	TruncatedLines int
	SpansTruncated bool
	LinksTruncated bool
	AnchorsTrunc   bool
}

/* ------------------------------------------------------------------------- */
/* Inline parsing                                                             */

var mdBareURLRe = regexp.MustCompile(`(?i)(?:https?://|mailto:)[^\s<>"']+`)
var mdBareEmailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

var mdNamedEntities = map[string]string{
	"amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'",
	"nbsp": " ", "copy": "\u00a9", "reg": "\u00ae", "trade": "\u2122",
	"mdash": "\u2014", "ndash": "\u2013", "hellip": "\u2026", "middot": "\u00b7",
	"laquo": "\u00ab", "raquo": "\u00bb", "lsquo": "\u2018", "rsquo": "\u2019",
	"ldquo": "\u201c", "rdquo": "\u201d", "larr": "\u2190", "rarr": "\u2192",
	"uarr": "\u2191", "darr": "\u2193", "check": "\u2713", "times": "\u00d7",
	"divide": "\u00f7", "plusmn": "\u00b1", "deg": "\u00b0", "sect": "\u00a7",
	"para": "\u00b6", "bull": "\u2022", "euro": "\u20ac", "pound": "\u00a3",
	"yen": "\u00a5", "cent": "\u00a2",
}

func isASCIIPunct(ch byte) bool {
	return (ch >= '!' && ch <= '/') || (ch >= ':' && ch <= '@') ||
		(ch >= '[' && ch <= '`') || (ch >= '{' && ch <= '~')
}

func mdUnescapePunct(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func mdDecodeEntityAt(s string, i int) (string, int, bool) {
	if i >= len(s) || s[i] != '&' {
		return "", 0, false
	}
	rest := s[i+1:]
	if strings.HasPrefix(rest, "#") {
		body := rest[1:]
		base := 10
		prefixLen := 0
		if strings.HasPrefix(body, "x") || strings.HasPrefix(body, "X") {
			base = 16
			prefixLen = 1
			body = body[1:]
		}
		n := 0
		j := 0
		for j < len(body) && j < 8 {
			c := body[j]
			digit := -1
			if c >= '0' && c <= '9' {
				digit = int(c - '0')
			} else if base == 16 && c >= 'a' && c <= 'f' {
				digit = int(c-'a') + 10
			} else if base == 16 && c >= 'A' && c <= 'F' {
				digit = int(c-'A') + 10
			}
			if digit < 0 || digit >= base {
				break
			}
			n = n*base + digit
			j++
		}
		if j == 0 || j >= len(body) || body[j] != ';' {
			return "", 0, false
		}
		if n <= 0 || n > 0x10ffff || (n >= 0xd800 && n <= 0xdfff) {
			n = 0xfffd
		}
		return string(rune(n)), i + 2 + prefixLen + j + 1, true
	}
	semi := strings.IndexByte(rest, ';')
	if semi <= 0 || semi > 32 {
		return "", 0, false
	}
	name := rest[:semi]
	if val, ok := mdNamedEntities[name]; ok {
		return val, i + 1 + semi + 1, true
	}
	return "", 0, false
}

func mdCountRun(s string, i int, ch byte) int {
	n := 0
	for i+n < len(s) && s[i+n] == ch {
		n++
	}
	return n
}

func mdFindCodeSpanClose(s string, start, run int) int {
	i := start
	for i < len(s) {
		if s[i] == '`' {
			j := i
			for j < len(s) && s[j] == '`' {
				j++
			}
			if j-i == run {
				return i
			}
			i = j
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		if sz <= 0 {
			sz = 1
		}
		i += sz
	}
	return -1
}

func mdFindInlineHTMLAt(s string, i int) int {
	if i >= len(s) || s[i] != '<' {
		return -1
	}
	rest := s[i:]
	if strings.HasPrefix(rest, "<!--") {
		if p := strings.Index(rest[4:], "-->"); p >= 0 {
			return i + 4 + p + 3
		}
		return -1
	}
	if strings.HasPrefix(rest, "<![CDATA[") {
		if p := strings.Index(rest[9:], "]]>"); p >= 0 {
			return i + 9 + p + 3
		}
		return -1
	}
	if strings.HasPrefix(rest, "<?") {
		if p := strings.Index(rest[2:], "?>"); p >= 0 {
			return i + 2 + p + 2
		}
		return -1
	}
	if strings.HasPrefix(rest, "<!") {
		if p := strings.IndexByte(rest, '>'); p >= 0 {
			return i + p + 1
		}
		return -1
	}
	j := i + 1
	if j < len(s) && s[j] == '/' {
		j++
	}
	if j >= len(s) || !mdIsAlphaByte(s[j]) {
		return -1
	}
	var quote byte
	for j < len(s) {
		c := s[j]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			j++
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			j++
			continue
		}
		if c == '\n' || c == '<' {
			return -1
		}
		if c == '>' {
			return j + 1
		}
		j++
	}
	return -1
}

func mdIsAlphaByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func mdIsURIAutolink(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon < 2 || colon > 32 {
		return false
	}
	scheme := s[:colon]
	for i := 0; i < len(scheme); i++ {
		c := scheme[i]
		if i == 0 {
			if !mdIsAlphaByte(c) {
				return false
			}
		} else if !(mdIsAlphaByte(c) || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	rest := s[colon+1:]
	if rest == "" {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] <= ' ' || rest[i] == 0x7f {
			return false
		}
	}
	return true
}

func mdIsEmailAutolink(s string) bool {
	at := strings.IndexByte(s, '@')
	if at <= 0 || at != strings.LastIndexByte(s, '@') || at == len(s)-1 {
		return false
	}
	local := s[:at]
	domain := s[at+1:]
	for i := 0; i < len(local); i++ {
		c := local[i]
		if !(mdIsAlphaByte(c) || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '%' || c == '+' || c == '-') {
			return false
		}
	}
	if !strings.Contains(domain, ".") || len(domain) > 253 {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(mdIsAlphaByte(c) || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

func mdParseLinkDest(s string, open int) (string, string, int, bool) {
	if open >= len(s) || s[open] != '(' {
		return "", "", 0, false
	}
	i := open + 1
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
		i++
	}
	var dest strings.Builder
	if i < len(s) && s[i] == '<' {
		i++
		closed := false
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
				dest.WriteByte(s[i+1])
				i += 2
				continue
			}
			if c == '>' {
				i++
				closed = true
				break
			}
			if c == '\n' || c == '<' {
				return "", "", 0, false
			}
			dest.WriteByte(c)
			i++
		}
		if !closed {
			return "", "", 0, false
		}
	} else {
		depth := 0
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
				dest.WriteByte(s[i+1])
				i += 2
				continue
			}
			if c == ' ' || c == '\t' || c == '\n' {
				break
			}
			if c == '(' {
				depth++
				dest.WriteByte(c)
				i++
				continue
			}
			if c == ')' {
				if depth == 0 {
					break
				}
				depth--
				dest.WriteByte(c)
				i++
				continue
			}
			if c == '<' {
				return "", "", 0, false
			}
			dest.WriteByte(c)
			i++
		}
		if depth != 0 {
			return "", "", 0, false
		}
	}
	wsStart := i
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
		i++
	}
	title := ""
	if i < len(s) && i > wsStart && (s[i] == '"' || s[i] == '\'' || s[i] == '(') {
		openCh := s[i]
		closeCh := openCh
		if openCh == '(' {
			closeCh = ')'
		}
		i++
		var tb strings.Builder
		closed := false
		for i < len(s) {
			c := s[i]
			if c == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
				tb.WriteByte(s[i+1])
				i += 2
				continue
			}
			if c == closeCh {
				i++
				closed = true
				break
			}
			tb.WriteByte(c)
			i++
		}
		if !closed {
			return "", "", 0, false
		}
		title = tb.String()
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
			i++
		}
	}
	if i >= len(s) || s[i] != ')' {
		return "", "", 0, false
	}
	return dest.String(), title, i + 1, true
}

func mdFindLabelClose(s string, open int) int {
	depth := 1
	i := open + 1
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '`' {
			run := mdCountRun(s, i, '`')
			if close := mdFindCodeSpanClose(s, i+run, run); close >= 0 {
				i = close + run
				continue
			}
			i += run
			continue
		}
		if s[i] == '[' {
			depth++
			i++
			continue
		}
		if s[i] == ']' {
			depth--
			if depth == 0 {
				return i
			}
			i++
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		if sz <= 0 {
			sz = 1
		}
		i += sz
	}
	return -1
}

func mdIsInlineSpecial(c byte) bool {
	switch c {
	case '\\', '&', '`', '!', '[', '<', '*', '_', '~', '$', '\n':
		return true
	}
	return false
}

func mdTrimTrailingSpaces(buf *strings.Builder) {
	s := buf.String()
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		end--
	}
	if end != len(s) {
		buf.Reset()
		buf.WriteString(s[:end])
	}
}

func mdTrimOutTrailingSpaces(out *[]mdInline, buf *strings.Builder) {
	mdTrimTrailingSpaces(buf)
	for len(*out) > 0 {
		last := &(*out)[len(*out)-1]
		if last.kind == mdInlineText {
			trimmed := strings.TrimRight(last.text, " ")
			if trimmed != "" {
				last.text = trimmed
				break
			}
			*out = (*out)[:len(*out)-1]
			continue
		}
		break
	}
}

func mdAppendTextWithAutolinks(out *[]mdInline, text string) {
	if text == "" {
		return
	}
	pos := 0
	for pos < len(text) {
		urlLoc := mdBareURLRe.FindStringIndex(text[pos:])
		emailLoc := mdBareEmailRe.FindStringIndex(text[pos:])
		choice := -1
		kind := ""
		if urlLoc != nil {
			choice = urlLoc[0] + pos
			kind = "url"
		}
		if emailLoc != nil {
			eloc := emailLoc[0] + pos
			if choice < 0 || eloc < choice {
				choice = eloc
				kind = "email"
			}
		}
		if choice < 0 {
			*out = append(*out, mdInline{kind: mdInlineText, text: text[pos:]})
			return
		}
		if choice > pos {
			*out = append(*out, mdInline{kind: mdInlineText, text: text[pos:choice]})
		}
		if kind == "url" {
			m := mdBareURLRe.FindString(text[choice:])
			trimmed := strings.TrimRight(m, ".,;:!?")
			for strings.HasSuffix(trimmed, ")") && strings.Count(trimmed, ")") > strings.Count(trimmed, "(") {
				trimmed = strings.TrimRight(trimmed[:len(trimmed)-1], ".,;:!?")
			}
			if trimmed == "" {
				*out = append(*out, mdInline{kind: mdInlineText, text: text[choice : choice+1]})
				pos = choice + 1
				continue
			}
			*out = append(*out, mdInline{kind: mdInlineLink, text: trimmed, url: trimmed,
				children: []mdInline{{kind: mdInlineText, text: trimmed}}})
			pos = choice + len(trimmed)
			continue
		}
		m := mdBareEmailRe.FindString(text[choice:])
		if idx := strings.IndexByte(m, '@'); idx > 0 && m[0] != '.' && m[0] != '-' {
			trimmed := strings.TrimRight(m, ".")
			*out = append(*out, mdInline{kind: mdInlineLink, text: trimmed, url: "mailto:" + trimmed,
				children: []mdInline{{kind: mdInlineText, text: trimmed}}})
			pos = choice + len(trimmed)
			continue
		}
		*out = append(*out, mdInline{kind: mdInlineText, text: text[choice : choice+1]})
		pos = choice + 1
	}
}

func mdParseInline(s string, depth int) []mdInline {
	if depth > markdownMaxInlineDepth {
		return []mdInline{{kind: mdInlineText, text: s}}
	}
	var out []mdInline
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			mdAppendTextWithAutolinks(&out, buf.String())
			buf.Reset()
		}
	}
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\\' {
			if i+1 < len(s) {
				n := s[i+1]
				if n == '(' || n == '[' {
					closeDelim := "\\)"
					openLen := 2
					if n == '[' {
						closeDelim = "\\]"
					}
					if rel := strings.Index(s[i+2:], closeDelim); rel >= 0 {
						flush()
						content := s[i+2 : i+2+rel]
						display := n == '[' || strings.Contains(content, "\n")
						out = append(out, mdInline{kind: mdInlineMath, text: content, display: display})
						i = i + 2 + rel + 2
						continue
					}
					_ = openLen
				}
				if n == '\n' {
					flush()
					out = append(out, mdInline{kind: mdInlineHardBreak})
					i += 2
					continue
				}
				if isASCIIPunct(n) {
					buf.WriteByte(n)
					i += 2
					continue
				}
			}
			buf.WriteByte('\\')
			i++
			continue
		}
		if c == '&' {
			if ent, n, ok := mdDecodeEntityAt(s, i); ok {
				buf.WriteString(ent)
				i = n
				continue
			}
			buf.WriteByte('&')
			i++
			continue
		}
		if c == '`' {
			run := mdCountRun(s, i, '`')
			if close := mdFindCodeSpanClose(s, i+run, run); close >= 0 {
				flush()
				content := strings.ReplaceAll(s[i+run:close], "\n", " ")
				if len(content) >= 2 && content[0] == ' ' &&
					content[len(content)-1] == ' ' && strings.TrimSpace(content) != "" {
					content = content[1 : len(content)-1]
				}
				out = append(out, mdInline{kind: mdInlineCode, text: content})
				i = close + run
				continue
			}
			for k := 0; k < run; k++ {
				buf.WriteByte('`')
			}
			i += run
			continue
		}
		if c == '!' && i+1 < len(s) && s[i+1] == '[' {
			if node, end, ok := mdParseLinkOrImage(s, i, true, depth); ok {
				flush()
				out = append(out, node)
				i = end
				continue
			}
			buf.WriteByte('!')
			i++
			continue
		}
		if c == '[' {
			if node, end, ok := mdParseLinkOrImage(s, i, false, depth); ok {
				flush()
				out = append(out, node)
				i = end
				continue
			}
			buf.WriteByte('[')
			i++
			continue
		}
		if c == '<' {
			if node, end, ok := mdParseAngle(s, i, depth); ok {
				flush()
				out = append(out, node)
				i = end
				continue
			}
			buf.WriteByte('<')
			i++
			continue
		}
		if c == '*' || c == '_' || c == '~' {
			if node, end, ok := mdParseEmphasis(s, i, depth); ok {
				flush()
				out = append(out, node)
				i = end
				continue
			}
			run := mdCountRun(s, i, c)
			if c == '~' && run > 2 {
				run = 2
			}
			if c != '~' && run > 3 {
				run = 3
			}
			for k := 0; k < run; k++ {
				buf.WriteByte(c)
			}
			i += run
			continue
		}
		if c == '$' && i+1 < len(s) && s[i+1] == '$' {
			if rel := strings.Index(s[i+2:], "$$"); rel >= 0 {
				flush()
				out = append(out, mdInline{kind: mdInlineMath, text: s[i+2 : i+2+rel], display: true})
				i = i + 2 + rel + 2
				continue
			}
			buf.WriteString("$$")
			i += 2
			continue
		}
		if c == '\n' {
			hard := i >= 2 && s[i-1] == ' ' && s[i-2] == ' '
			if hard {
				mdTrimOutTrailingSpaces(&out, &buf)
			}
			flush()
			if hard {
				out = append(out, mdInline{kind: mdInlineHardBreak})
			} else {
				out = append(out, mdInline{kind: mdInlineSoftBreak})
			}
			i++
			continue
		}
		j := i + 1
		for j < len(s) && !mdIsInlineSpecial(s[j]) {
			j++
		}
		buf.WriteString(s[i:j])
		i = j
	}
	flush()
	return out
}

func mdParseLinkOrImage(s string, start int, image bool, depth int) (mdInline, int, bool) {
	bracket := start
	if image {
		if start+1 >= len(s) || s[start] != '!' || s[start+1] != '[' {
			return mdInline{}, 0, false
		}
		bracket = start + 1
	}
	close := mdFindLabelClose(s, bracket)
	if close < 0 {
		return mdInline{}, 0, false
	}
	if close+1 >= len(s) || s[close+1] != '(' {
		return mdInline{}, 0, false
	}
	dest, title, end, ok := mdParseLinkDest(s, close+1)
	if !ok {
		return mdInline{}, 0, false
	}
	label := s[bracket+1 : close]
	if image {
		alt := mdInlinePlainText(mdParseInline(label, depth+1))
		return mdInline{kind: mdInlineImage, text: alt, url: dest, title: title}, end, true
	}
	children := mdParseInline(label, depth+1)
	return mdInline{kind: mdInlineLink, children: children, url: dest, title: title}, end, true
}

func mdParseAngle(s string, start int, depth int) (mdInline, int, bool) {
	if start >= len(s) || s[start] != '<' {
		return mdInline{}, 0, false
	}
	rest := s[start+1:]
	closeRel := strings.IndexByte(rest, '>')
	if closeRel > 0 {
		inner := rest[:closeRel]
		valid := inner != "" && !strings.ContainsAny(inner, "<") && !strings.ContainsAny(inner, " \t\n\r")
		if valid {
			if mdIsURIAutolink(inner) {
				return mdInline{kind: mdInlineLink, children: []mdInline{{kind: mdInlineText, text: inner}}, url: inner}, start + 1 + closeRel + 1, true
			}
			if mdIsEmailAutolink(inner) {
				return mdInline{kind: mdInlineLink, children: []mdInline{{kind: mdInlineText, text: inner}}, url: "mailto:" + inner}, start + 1 + closeRel + 1, true
			}
		}
	}
	if end := mdFindInlineHTMLAt(s, start); end > start {
		return mdInline{kind: mdInlineHTML, text: s[start:end]}, end, true
	}
	return mdInline{}, 0, false
}

func mdFindClosingDelimiter(s string, start int, ch byte, dl int) int {
	i := start
	for i < len(s) {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if c == '`' {
			run := mdCountRun(s, i, '`')
			if close := mdFindCodeSpanClose(s, i+run, run); close >= 0 {
				i = close + run
				continue
			}
			i += run
			continue
		}
		if c == ch {
			run := mdCountRun(s, i, ch)
			if run == dl {
				if i > start && s[i-1] != ' ' && s[i-1] != '\t' && s[i-1] != '\n' {
					if ch != '_' || i+run >= len(s) || !isAlnumByte(s[i+run]) {
						return i
					}
				}
			}
			i += run
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		if sz <= 0 {
			sz = 1
		}
		i += sz
	}
	return -1
}

func isAlnumByte(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') || b >= 0x80
}

func mdParseEmphasis(s string, start int, depth int) (mdInline, int, bool) {
	ch := s[start]
	run := mdCountRun(s, start, ch)
	dl := 0
	if ch == '~' {
		if run < 2 {
			return mdInline{}, 0, false
		}
		dl = 2
	} else {
		if run >= 3 {
			dl = 3
		} else if run >= 2 {
			dl = 2
		} else {
			dl = 1
		}
	}
	if ch == '_' && start > 0 && isAlnumByte(s[start-1]) {
		return mdInline{}, 0, false
	}
	if start+dl >= len(s) || s[start+dl] == ' ' || s[start+dl] == '\t' || s[start+dl] == '\n' {
		return mdInline{}, 0, false
	}
	close := mdFindClosingDelimiter(s, start+dl, ch, dl)
	if close < 0 {
		return mdInline{}, 0, false
	}
	inner := mdParseInline(s[start+dl:close], depth+1)
	switch {
	case ch == '~':
		return mdInline{kind: mdInlineStrike, children: inner}, close + dl, true
	case dl == 1:
		return mdInline{kind: mdInlineEm, children: inner}, close + dl, true
	case dl == 2:
		return mdInline{kind: mdInlineStrong, children: inner}, close + dl, true
	default:
		strong := mdInline{kind: mdInlineStrong, children: inner}
		return mdInline{kind: mdInlineEm, children: []mdInline{strong}}, close + dl, true
	}
}

func mdInlinePlainText(inlines []mdInline) string {
	var b strings.Builder
	var walk func([]mdInline)
	walk = func(list []mdInline) {
		for _, in := range list {
			switch in.kind {
			case mdInlineText, mdInlineCode, mdInlineMath, mdInlineHTML:
				b.WriteString(in.text)
			case mdInlineImage:
				b.WriteString(in.text)
			case mdInlineEm, mdInlineStrong, mdInlineStrike, mdInlineLink:
				walk(in.children)
			case mdInlineSoftBreak:
				b.WriteByte(' ')
			case mdInlineHardBreak:
				b.WriteByte('\n')
			}
		}
	}
	walk(inlines)
	return b.String()
}

func mdHeadingSlug(text string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
			lastDash = false
			continue
		}
		if r == '_' || r == '-' {
			b.WriteRune(r)
			lastDash = r == '-'
			continue
		}
		if unicode.IsSpace(r) {
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if out == "" {
		return "section"
	}
	return out
}

func mdLinkKind(href string) (string, string) {
	h := strings.TrimSpace(href)
	lower := strings.ToLower(h)
	if strings.HasPrefix(h, "#") {
		anchor := mdUnescapePunct(h[1:])
		anchor = mdPercentDecode(anchor)
		return "anchor", anchor
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "mailto:") {
		return "external", ""
	}
	if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "vbscript:") || strings.HasPrefix(lower, "file:") {
		return "unsupported", ""
	}
	if strings.Contains(h, "://") {
		return "unsupported", ""
	}
	if h == "" {
		return "invalid", ""
	}
	anchor := ""
	if idx := strings.IndexByte(h, '#'); idx >= 0 {
		anchor = mdPercentDecode(mdUnescapePunct(h[idx+1:]))
	}
	return "file", anchor
}

func mdPercentDecode(s string) string {
	if !strings.ContainsRune(s, '%') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := mdHexVal(s[i+1])
			lo, ok2 := mdHexVal(s[i+2])
			if ok1 && ok2 {
				b.WriteByte(byte(hi<<4 | lo))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func mdHexVal(c byte) (int, bool) {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0'), true
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10, true
	}
	return 0, false
}

/* ------------------------------------------------------------------------- */
/* Block parsing                                                              */

func mdPrepareLines(input string) ([]string, bool) {
	if len(input) > markdownMaxSourceBytes {
		input = input[:markdownMaxSourceBytes]
	}
	input = strings.ToValidUTF8(input, "\ufffd")
	if strings.HasPrefix(input, "\ufeff") {
		input = strings.TrimPrefix(input, "\ufeff")
	}
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	raw := strings.Split(input, "\n")
	if len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
	}
	truncated := false
	if len(raw) > markdownMaxSourceLines {
		raw = raw[:markdownMaxSourceLines]
		truncated = true
	}
	lines := make([]string, len(raw))
	for i, l := range raw {
		l = strings.ReplaceAll(l, "\x00", "\ufffd")
		if len(l) > markdownMaxSourceLineLen {
			l = l[:markdownMaxSourceLineLen]
			truncated = true
		}
		for j := 0; j < len(l); j++ {
			if l[j] < 0x20 && l[j] != '\t' {
				l = l[:j] + " " + l[j+1:]
			}
		}
		lines[i] = l
	}
	return lines, truncated
}

func mdTrimLeadingSpaces(s string, max int) (string, int) {
	n := 0
	for n < len(s) && n < max && s[n] == ' ' {
		n++
	}
	return s[n:], n
}

func mdLeadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func mdIsBlank(s string) bool {
	return strings.TrimSpace(s) == ""
}

func mdMatchATXHeading(line string) (int, string, bool) {
	if strings.HasPrefix(line, "    ") {
		return 0, "", false
	}
	trim, indent := mdTrimLeadingSpaces(line, 3)
	if indent > 3 || len(trim) == 0 || trim[0] != '#' {
		return 0, "", false
	}
	level := 0
	for level < len(trim) && level < 6 && trim[level] == '#' {
		level++
	}
	if level == 0 || (level < len(trim) && trim[level] != ' ' && trim[level] != '\t') {
		return 0, "", false
	}
	rest := strings.TrimLeft(trim[level:], " \t")
	rest = strings.TrimRight(rest, " \t")
	// Strip an optional closing sequence of #'s preceded by whitespace.
	if i := len(rest) - 1; i >= 0 {
		for i >= 0 && rest[i] == '#' {
			i--
		}
		if i < len(rest)-1 && (i < 0 || rest[i] == ' ' || rest[i] == '\t') {
			rest = strings.TrimRight(rest[:i+1], " \t")
		}
	}
	return level, rest, true
}

func mdLineIsHR(line string) bool {
	trim := strings.TrimLeft(line, " ")
	if len(line)-len(trim) > 3 || len(trim) == 0 {
		return false
	}
	ch := byte(0)
	count := 0
	for i := 0; i < len(trim); i++ {
		c := trim[i]
		if c == ' ' || c == '\t' {
			continue
		}
		if c != '*' && c != '-' && c != '_' {
			return false
		}
		if ch == 0 {
			ch = c
		} else if c != ch {
			return false
		}
		count++
	}
	return count >= 3
}

func mdIsFenceStart(line string) (byte, int, int, string, bool) {
	trim, indent := mdTrimLeadingSpaces(line, 3)
	if indent > 3 || (len(line) > 0 && strings.HasPrefix(line, "    ")) {
		return 0, 0, 0, "", false
	}
	if len(trim) < 3 || (trim[0] != '`' && trim[0] != '~') {
		return 0, 0, 0, "", false
	}
	ch := trim[0]
	n := mdCountRun(trim, 0, ch)
	if n < 3 {
		return 0, 0, 0, "", false
	}
	info := strings.TrimSpace(trim[n:])
	if ch == '`' && strings.ContainsRune(info, '`') {
		return 0, 0, 0, "", false
	}
	return ch, n, indent, info, true
}

type mdListMarker struct {
	indent      int
	ordered     bool
	start       int
	markerLen   int
	contentOff  int
	content     string
	markerWidth int
}

func mdParseListMarker(line string) (mdListMarker, bool) {
	var m mdListMarker
	indent := mdLeadingSpaces(line)
	if indent >= len(line) {
		return m, false
	}
	rest := line[indent:]
	if len(rest) >= 2 && (rest[0] == '-' || rest[0] == '+' || rest[0] == '*') &&
		(rest[1] == ' ' || rest[1] == '\t') {
		m.indent = indent
		m.ordered = false
		m.markerLen = 1
		space := 1
		if rest[1] == '\t' {
			space = 1
		}
		for space < len(rest)-1 && rest[1+space] == ' ' && space < 4 {
			space++
		}
		m.contentOff = indent + 1 + space
		if m.contentOff > len(line) {
			m.contentOff = len(line)
		}
		m.content = line[m.contentOff:]
		m.markerWidth = 2
		return m, true
	}
	digits := 0
	for digits < len(rest) && digits < 9 && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits >= len(rest) {
		return m, false
	}
	if rest[digits] != '.' && rest[digits] != ')' {
		return m, false
	}
	if digits+1 >= len(rest) || (rest[digits+1] != ' ' && rest[digits+1] != '\t') {
		return m, false
	}
	num := 0
	for i := 0; i < digits; i++ {
		num = num*10 + int(rest[i]-'0')
	}
	if num > 999999 {
		num = 999999
	}
	m.indent = indent
	m.ordered = true
	m.start = num
	m.markerLen = digits + 1
	space := 1
	for 1+space < len(rest) && rest[digits+1+space] == ' ' && space < 4 {
		space++
	}
	m.contentOff = indent + m.markerLen + 1 + space - 1
	if m.contentOff > len(line) {
		m.contentOff = len(line)
	}
	m.content = line[m.contentOff:]
	m.markerWidth = digits + 2
	return m, true
}

func mdLooksLikeHTMLBlock(line string) bool {
	trim, indent := mdTrimLeadingSpaces(line, 3)
	if indent > 3 || len(trim) == 0 || trim[0] != '<' {
		return false
	}
	lower := strings.ToLower(trim)
	if strings.HasPrefix(lower, "<!--") || strings.HasPrefix(lower, "<?") ||
		strings.HasPrefix(lower, "<![cdata[") || strings.HasPrefix(lower, "<!") {
		return true
	}
	j := 1
	if j < len(trim) && trim[j] == '/' {
		j++
	}
	if j >= len(trim) || !mdIsAlphaByte(trim[j]) {
		return false
	}
	k := j
	for k < len(trim) && (mdIsAlphaByte(trim[k]) || (trim[k] >= '0' && trim[k] <= '9') || trim[k] == '-') {
		k++
	}
	tag := strings.ToLower(trim[j:k])
	switch tag {
	case "address", "article", "aside", "base", "basefont", "blockquote", "body",
		"caption", "center", "col", "colgroup", "dd", "details", "dialog", "dir",
		"div", "dl", "dt", "fieldset", "figcaption", "figure", "footer", "form",
		"frame", "frameset", "h1", "h2", "h3", "h4", "h5", "h6", "head", "header",
		"hr", "html", "iframe", "legend", "li", "link", "main", "menu", "menuitem",
		"nav", "noframes", "ol", "optgroup", "option", "p", "param", "pre",
		"script", "section", "source", "style", "summary", "table", "tbody",
		"td", "tfoot", "th", "thead", "title", "tr", "track", "ul":
		return true
	}
	return false
}

func mdIsSetextUnderline(line string) (int, bool) {
	trim := strings.TrimSpace(line)
	if trim == "" {
		return 0, false
	}
	ch := trim[0]
	if ch != '=' && ch != '-' {
		return 0, false
	}
	for i := 0; i < len(trim); i++ {
		if trim[i] != ch {
			return 0, false
		}
	}
	if ch == '=' {
		return 1, true
	}
	return 2, true
}

func mdStartsBlock(line string) bool {
	if mdIsBlank(line) {
		return true
	}
	if _, _, ok := mdMatchATXHeading(line); ok {
		return true
	}
	if _, _, _, _, ok := mdIsFenceStart(line); ok {
		return true
	}
	if mdLineIsHR(line) {
		return true
	}
	if _, ok := mdParseListMarker(line); ok {
		return true
	}
	if trim, indent := mdTrimLeadingSpaces(line, 3); indent <= 3 && len(trim) > 0 && trim[0] == '>' {
		return true
	}
	if mdLooksLikeHTMLBlock(line) {
		return true
	}
	if strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
		return true
	}
	return false
}

func mdStripIndent(line string, n int) string {
	i := 0
	for i < len(line) && i < n && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[i:]
}

func mdSplitTableRow(line string) ([]string, bool) {
	s := strings.TrimSpace(line)
	if s == "" {
		return nil, false
	}
	if strings.HasPrefix(s, "|") {
		s = s[1:]
	}
	if strings.HasSuffix(s, "|") && !strings.HasSuffix(s, "\\|") {
		s = s[:len(s)-1]
	}
	var cells []string
	var cur strings.Builder
	inCode := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) && s[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if c == '`' {
			inCode = !inCode
			cur.WriteByte(c)
			continue
		}
		if c == '|' && !inCode {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells, true
}

func mdParseDelimiterRow(line string) ([]mdAlign, bool) {
	cells, ok := mdSplitTableRow(line)
	if !ok || len(cells) == 0 || !strings.Contains(line, "-") {
		return nil, false
	}
	aligns := make([]mdAlign, len(cells))
	for i, c := range cells {
		c = strings.TrimSpace(c)
		if c == "" {
			return nil, false
		}
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		body := strings.TrimPrefix(c, ":")
		body = strings.TrimSuffix(body, ":")
		if body == "" {
			return nil, false
		}
		for j := 0; j < len(body); j++ {
			if body[j] != '-' {
				return nil, false
			}
		}
		switch {
		case left && right:
			aligns[i] = mdAlignCenter
		case right:
			aligns[i] = mdAlignRight
		case left:
			aligns[i] = mdAlignLeft
		default:
			aligns[i] = mdAlignNone
		}
	}
	return aligns, len(aligns) > 0
}

func mdParseBlocks(lines []string, start, end, depth int) ([]mdBlock, int) {
	if depth > markdownMaxBlockDepth {
		text := strings.Join(lines[start:end], "\n")
		return []mdBlock{{kind: mdBlockParagraph, inlines: []mdInline{{kind: mdInlineText, text: text}}}}, end
	}
	var out []mdBlock
	i := start
	for i < end {
		line := lines[i]
		if mdIsBlank(line) {
			i++
			continue
		}
		// Indented code block (4 spaces or tab).
		if strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			var code []string
			for i < end {
				l := lines[i]
				if mdIsBlank(l) {
					code = append(code, "")
					i++
					continue
				}
				if strings.HasPrefix(l, "    ") {
					code = append(code, l[4:])
					i++
					continue
				}
				if strings.HasPrefix(l, "\t") {
					code = append(code, l[1:])
					i++
					continue
				}
				break
			}
			for len(code) > 0 && code[len(code)-1] == "" {
				code = code[:len(code)-1]
			}
			out = append(out, mdBlock{kind: mdBlockCode, info: "", text: strings.Join(code, "\n")})
			continue
		}
		// Fenced code.
		if fence, flen, findent, info, ok := mdIsFenceStart(line); ok {
			var code []string
			i++
			for i < end {
				l := lines[i]
				trim, ind := mdTrimLeadingSpaces(l, 3)
				if ind <= 3 && mdCountRun(trim, 0, fence) >= flen &&
					strings.TrimSpace(trim[mdCountRun(trim, 0, fence):]) == "" {
					i++
					break
				}
				code = append(code, mdStripIndent(l, findent))
				i++
			}
			infoFirst := strings.TrimSpace(info)
			if fields := strings.Fields(infoFirst); len(fields) > 0 {
				infoFirst = fields[0]
			}
			if len(infoFirst) > 32 {
				infoFirst = infoFirst[:32]
			}
			out = append(out, mdBlock{kind: mdBlockCode, info: infoFirst, text: strings.Join(code, "\n")})
			continue
		}
		// ATX heading.
		if level, content, ok := mdMatchATXHeading(line); ok {
			out = append(out, mdBlock{kind: mdBlockHeading, level: level, inlines: mdParseInline(content, 0)})
			i++
			continue
		}
		// Blockquote.
		if trim, indent := mdTrimLeadingSpaces(line, 3); indent <= 3 && len(trim) > 0 && trim[0] == '>' {
			var quoteLines []string
			for i < end {
				l := lines[i]
				t, ind := mdTrimLeadingSpaces(l, 3)
				if ind <= 3 && len(t) > 0 && t[0] == '>' {
					t = t[1:]
					if strings.HasPrefix(t, " ") {
						t = t[1:]
					} else if strings.HasPrefix(t, "\t") {
						t = t[1:]
					}
					quoteLines = append(quoteLines, t)
					i++
					continue
				}
				if mdIsBlank(l) {
					// Include blank only when next non-blank line is quoted.
					j := i + 1
					for j < end && mdIsBlank(lines[j]) {
						j++
					}
					tn, inn := "", 4
					if j < end {
						tn, inn = mdTrimLeadingSpaces(lines[j], 3)
					}
					if j < end && inn <= 3 && len(tn) > 0 && tn[0] == '>' {
						quoteLines = append(quoteLines, "")
						i++
						continue
					}
				}
				break
			}
			children, _ := mdParseBlocks(quoteLines, 0, len(quoteLines), depth+1)
			out = append(out, mdBlock{kind: mdBlockQuote, children: children})
			continue
		}
		// Horizontal rule (before list since * * * matches list marker at start).
		if mdLineIsHR(line) {
			out = append(out, mdBlock{kind: mdBlockRule})
			i++
			continue
		}
		// List.
		if first, ok := mdParseListMarker(line); ok {
			block, next := mdParseList(lines, i, end, depth, first)
			out = append(out, block)
			i = next
			continue
		}
		// HTML block.
		if mdLooksLikeHTMLBlock(line) {
			var raw []string
			trim := strings.ToLower(strings.TrimLeft(line, " "))
			startIdx := i
			if strings.HasPrefix(trim, "<!--") {
				for i < end {
					raw = append(raw, lines[i])
					done := strings.Contains(lines[i], "-->")
					i++
					if done {
						break
					}
				}
			} else if strings.HasPrefix(trim, "<![cdata[") {
				for i < end {
					raw = append(raw, lines[i])
					done := strings.Contains(strings.ToLower(lines[i]), "]]>")
					i++
					if done {
						break
					}
				}
			} else if strings.HasPrefix(trim, "<?") {
				for i < end {
					raw = append(raw, lines[i])
					done := strings.Contains(lines[i], "?>")
					i++
					if done {
						break
					}
				}
			} else {
				j := 1
				if j < len(trim) && trim[j] == '/' {
					j++
				}
				k := j
				for k < len(trim) && (mdIsAlphaByte(trim[k]) || (trim[k] >= '0' && trim[k] <= '9')) {
					k++
				}
				tag := trim[j:k]
				if tag == "script" || tag == "pre" || tag == "style" || tag == "textarea" {
					closeTag := "</" + tag
					for i < end {
						raw = append(raw, lines[i])
						done := strings.Contains(strings.ToLower(lines[i]), closeTag)
						i++
						if done {
							break
						}
					}
				} else {
					for i < end && !mdIsBlank(lines[i]) {
						raw = append(raw, lines[i])
						i++
					}
				}
			}
			_ = startIdx
			out = append(out, mdBlock{kind: mdBlockHTML, raw: strings.Join(raw, "\n")})
			continue
		}
		// Table (header + delimiter row).
		if i+1 < end {
			if aligns, ok := mdParseDelimiterRow(lines[i+1]); ok && strings.Contains(line, "|") {
				headerCells, hok := mdSplitTableRow(line)
				if hok {
					cols := len(headerCells)
					if cols < len(aligns) && len(aligns) > 0 && cols == 0 {
						cols = len(aligns)
					}
					if cols > markdownMaxTableCols {
						cols = markdownMaxTableCols
					}
					if cols == 0 {
						cols = 1
					}
					alignRow := make([]mdAlign, cols)
					for c := 0; c < cols; c++ {
						if c < len(aligns) {
							alignRow[c] = aligns[c]
						} else {
							alignRow[c] = mdAlignLeft
						}
					}
					header := make([][]mdInline, cols)
					for c := 0; c < cols; c++ {
						if c < len(headerCells) {
							header[c] = mdParseInline(headerCells[c], 0)
						}
					}
					i += 2
					var rows [][][]mdInline
					totalCells := cols
					for i < end && !mdIsBlank(lines[i]) && len(rows) < markdownMaxTableRows {
						if !strings.Contains(lines[i], "|") {
							break
						}
						cells, rok := mdSplitTableRow(lines[i])
						if !rok {
							break
						}
						if totalCells+cols > markdownMaxTableCells {
							break
						}
						row := make([][]mdInline, cols)
						for c := 0; c < cols; c++ {
							if c < len(cells) {
								row[c] = mdParseInline(cells[c], 0)
							}
						}
						rows = append(rows, row)
						totalCells += cols
						i++
					}
					out = append(out, mdBlock{kind: mdBlockTable, aligns: alignRow, header: header, rows: rows})
					continue
				}
			}
		}
		// Paragraph (possibly setext heading).
		var para []string
		for i < end {
			l := lines[i]
			if mdIsBlank(l) {
				break
			}
			if len(para) > 0 {
				if level, ok := mdIsSetextUnderline(l); ok && len(para) == 1 {
					text := strings.TrimSpace(para[0])
					out = append(out, mdBlock{kind: mdBlockHeading, level: level, inlines: mdParseInline(text, 0)})
					i++
					para = nil
					break
				}
				if mdStartsBlock(l) {
					break
				}
			}
			// Stop paragraph before a table delimiter following a single header line.
			if len(para) == 1 && i+1 < end && strings.Contains(para[0], "|") {
				if _, ok := mdParseDelimiterRow(l); ok {
					break
				}
			}
			para = append(para, l)
			i++
		}
		if len(para) > 0 {
			joined := strings.Join(para, "\n")
			out = append(out, mdBlock{kind: mdBlockParagraph, inlines: mdParseInline(joined, 0)})
		}
	}
	return out, i
}

func mdParseList(lines []string, start, end, depth int, first mdListMarker) (mdBlock, int) {
	ordered := first.ordered
	startNum := first.start
	if !ordered {
		startNum = 1
	}
	baseIndent := first.indent
	var items []mdListItem
	pendingBlank := false
	i := start
	for i < end {
		line := lines[i]
		if mdIsBlank(line) {
			// A blank followed by a sibling marker may continue the list; a
			// blank followed by indented content stays in the current item.
			j := i + 1
			for j < end && mdIsBlank(lines[j]) {
				j++
			}
			if j >= end {
				i = j
				break
			}
			if m, ok := mdParseListMarker(lines[j]); ok && m.indent <= baseIndent && m.ordered == ordered {
				pendingBlank = true
				i = j
				continue
			}
			// Loose blank inside item: keep if line indented relative to base.
			if mdLeadingSpaces(lines[j]) > baseIndent {
				// append blank to previous item's content later via gather
				break
			}
			break
		}
		itemBlankBefore := pendingBlank
		pendingBlank = false
		m, ok := mdParseListMarker(line)
		if !ok || m.indent > baseIndent+1 || m.ordered != ordered || m.indent < baseIndent {
			break
		}
		contentOff := m.contentOff
		if m.indent != baseIndent && len(items) > 0 {
			// Nested marker: should have been consumed by item content scan.
			break
		}
		var itemLines []string
		task := -1
		firstContent := m.content
		if contentOff <= len(line) {
			trimmed := strings.TrimLeft(firstContent, " ")
			if len(trimmed) >= 3 && trimmed[0] == '[' && trimmed[2] == ']' &&
				(trimmed[1] == ' ' || trimmed[1] == 'x' || trimmed[1] == 'X') &&
				(len(trimmed) == 3 || trimmed[3] == ' ' || trimmed[3] == '\t') {
				if trimmed[1] == ' ' {
					task = 0
				} else {
					task = 1
				}
				firstContent = strings.TrimLeft(trimmed[3:], " \t")
			}
		}
		itemLines = append(itemLines, firstContent)
		i++
		for i < end {
			l := lines[i]
			if mdIsBlank(l) {
				j := i + 1
				for j < end && mdIsBlank(lines[j]) {
					j++
				}
				if j >= end {
					break
				}
				if m2, ok := mdParseListMarker(lines[j]); ok && m2.indent <= baseIndent+1 && m2.ordered == ordered {
					pendingBlank = true
					i = j
					break
				}
				if mdLeadingSpaces(lines[j]) > baseIndent {
					for i < j {
						itemLines = append(itemLines, "")
						i++
					}
					continue
				}
				break
			}
			indent := mdLeadingSpaces(l)
			if m2, ok := mdParseListMarker(l); ok && indent <= baseIndent+1 && m2.ordered == ordered && indent >= baseIndent {
				break
			}
			if indent > baseIndent {
				stripped := mdStripIndent(l, contentOff)
				if len(stripped) == len(l) {
					stripped = mdStripIndent(l, baseIndent+2)
				}
				itemLines = append(itemLines, stripped)
				i++
				continue
			}
			// Lazy continuation of the item's paragraph when not a block start.
			if mdStartsBlock(l) {
				break
			}
			itemLines = append(itemLines, l)
			i++
		}
		// Trim trailing blank lines in item.
		for len(itemLines) > 0 && mdIsBlank(itemLines[len(itemLines)-1]) {
			itemLines = itemLines[:len(itemLines)-1]
		}
		blocks, _ := mdParseBlocks(itemLines, 0, len(itemLines), depth+1)
		if task >= 0 && len(blocks) > 0 && blocks[0].kind == mdBlockParagraph {
			// Markdown task marker may be followed by multiple paragraphs/lists.
		}
		items = append(items, mdListItem{task: task, blankBefore: itemBlankBefore, blocks: blocks})
		if len(items) >= 4096 {
			break
		}
	}
	return mdBlock{kind: mdBlockList, ordered: ordered, start: startNum, items: items}, i
}

func mdParseDocument(input string) *mdDocument {
	lines, truncated := mdPrepareLines(input)
	blocks, _ := mdParseBlocks(lines, 0, len(lines), 0)
	return &mdDocument{blocks: blocks, truncated: truncated, lineCount: len(lines)}
}

/* ------------------------------------------------------------------------- */
/* Rendering / layout                                                         */

func mdRuneWidth(r rune) int {
	// Printable ASCII is by far the common case in transcripts, markdown and
	// wrapping; skip the Unicode table lookups below.
	if r >= 0x20 && r <= 0x7e {
		return 1
	}
	if r == 0 {
		return 0
	}
	if r < 0x20 || r == 0x7f {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200b || r == 0xfeff {
		return 0
	}
	if (r >= 0x1100 && r <= 0x115f) || (r >= 0x2e80 && r <= 0xa4cf) ||
		(r >= 0xac00 && r <= 0xd7a3) || (r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe30 && r <= 0xfe6f) || (r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) || (r >= 0x1f300 && r <= 0x1f64f) ||
		(r >= 0x20000 && r <= 0x3fffd) {
		return 2
	}
	return 1
}

func mdStringWidth(s string) int {
	w := 0
	for i := 0; i < len(s); {
		b := s[i]
		if b >= 0x20 && b <= 0x7e {
			w++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			size = 1
		}
		w += mdRuneWidth(r)
		i += size
	}
	return w
}

func mdStyleHas(style, token string) bool {
	if token == "" || style == "" {
		return false
	}
	if style == token {
		return true
	}
	for _, f := range strings.Fields(style) {
		if f == token {
			return true
		}
	}
	return false
}

func mdAddStyle(style, token string) string {
	if token == "" || mdStyleHas(style, token) {
		return style
	}
	if style == "" {
		return token
	}
	return style + " " + token
}

type mdRenderer struct {
	width          int
	out            *mdRendered
	anchors        map[string]int
	anchorSeen     map[string]int
	full           bool
	tableStrictFit bool
}

func mdNewRenderer(width int) *mdRenderer {
	if width < markdownMinWidth {
		width = markdownMinWidth
	}
	if width > markdownMaxWidth {
		width = markdownMaxWidth
	}
	return &mdRenderer{
		width:      width,
		out:        &mdRendered{Lines: []string{}, LineScales: []float64{}, Spans: []mdSpan{}, Links: []mdLink{}, Anchors: []mdAnchor{}, Headings: []mdHeading{}, CodeBlocks: []mdCodeBlock{}},
		anchors:    map[string]int{},
		anchorSeen: map[string]int{},
	}
}

func mdHeadingScale(level int) float64 {
	switch level {
	case 1:
		return 2.0
	case 2:
		return 1.75
	case 3:
		return 1.5
	case 4:
		return 1.25
	case 5:
		return 1.125
	case 6:
		return 1.0625
	}
	return 1.0
}

func mdStyleScale(style string) float64 {
	for _, tok := range strings.Fields(style) {
		if len(tok) == 2 && tok[0] == 'h' && tok[1] >= '1' && tok[1] <= '6' {
			return mdHeadingScale(int(tok[1] - '0'))
		}
	}
	return 1.0
}

func mdScaleRows(scale float64) int {
	if scale <= 1.0 {
		return 1
	}
	rows := int(math.Ceil(scale))
	if rows < 1 {
		rows = 1
	}
	if rows > 4 {
		rows = 4
	}
	return rows
}

func (r *mdRenderer) addLine(text string) int {
	if r.full {
		return -1
	}
	if len(r.out.Lines) >= markdownMaxRenderedLines {
		r.full = true
		r.out.Truncated = true
		if r.out.TruncatedLines == 0 {
			r.out.TruncatedLines = markdownMaxRenderedLines
		}
		return -1
	}
	if len(text) > markdownMaxRenderedLine {
		cut := markdownMaxRenderedLine - 3
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + "\u2026"
		r.out.Truncated = true
	}
	r.out.Lines = append(r.out.Lines, text)
	r.out.LineScales = append(r.out.LineScales, 1.0)
	return len(r.out.Lines) - 1
}

func (r *mdRenderer) blank() int {
	if len(r.out.Lines) == 0 {
		return -1
	}
	if r.out.Lines[len(r.out.Lines)-1] == "" {
		return len(r.out.Lines) - 1
	}
	return r.addLine("")
}

func (r *mdRenderer) addSpan(line, start, end int, style string) {
	if line < 0 || style == "" || end <= start {
		return
	}
	if len(r.out.Spans) >= markdownMaxSpans {
		r.out.SpansTruncated = true
		return
	}
	perLine := 0
	for i := len(r.out.Spans) - 1; i >= 0 && r.out.Spans[i].Line == line; i-- {
		perLine++
	}
	if perLine >= markdownMaxSpansPerLine {
		r.out.SpansTruncated = true
		return
	}
	// Preserve the most recent span for this line; spans are emitted in offset order.
	r.out.Spans = append(r.out.Spans, mdSpan{Line: line, Start: start, End: end, Style: style})
}

func (r *mdRenderer) addLink(line, start, end int, meta *mdLinkMeta) {
	if line < 0 || meta == nil || end <= start {
		return
	}
	if len(r.out.Links) >= markdownMaxLinks {
		r.out.LinksTruncated = true
		return
	}
	kind, anchor := mdLinkKind(meta.href)
	r.out.Links = append(r.out.Links, mdLink{
		Line: line, Start: start, End: end, Text: meta.text,
		Href: meta.href, Kind: kind, Anchor: anchor,
	})
}

type mdAtom struct {
	r     rune
	style string
	link  *mdLinkMeta
}

func mdAppendAtoms(out *[]mdAtom, text, style string, link *mdLinkMeta) {
	for _, ru := range text {
		if ru == '\r' {
			continue
		}
		if ru == '\t' {
			ru = ' '
		}
		if ru == '\n' {
			*out = append(*out, mdAtom{r: '\n', style: style, link: link})
			continue
		}
		if ru < 0x20 || ru == 0x7f {
			ru = ' '
		}
		*out = append(*out, mdAtom{r: ru, style: style, link: link})
	}
}

func mdFlattenInlines(inlines []mdInline, style string, link *mdLinkMeta, out *[]mdAtom) {
	for _, in := range inlines {
		switch in.kind {
		case mdInlineText, mdInlineHTML:
			st := style
			if in.kind == mdInlineHTML {
				st = mdAddStyle(st, "html")
			}
			mdAppendAtoms(out, in.text, st, link)
		case mdInlineCode:
			mdAppendAtoms(out, in.text, mdAddStyle(style, "code"), link)
		case mdInlineMath:
			st := mdAddStyle(style, "math")
			if in.display {
				st = mdAddStyle(st, "math-display")
			}
			// Display math renders on its own lines.
			if in.display && len(*out) > 0 {
				*out = append(*out, mdAtom{r: '\n', style: st, link: link})
			}
			mdAppendAtoms(out, in.text, st, link)
			if in.display {
				*out = append(*out, mdAtom{r: '\n', style: st, link: link})
			}
		case mdInlineEm:
			mdFlattenInlines(in.children, mdAddStyle(style, "italic"), link, out)
		case mdInlineStrong:
			mdFlattenInlines(in.children, mdAddStyle(style, "bold"), link, out)
		case mdInlineStrike:
			mdFlattenInlines(in.children, mdAddStyle(style, "strike"), link, out)
		case mdInlineLink:
			txt := mdInlinePlainText(in.children)
			meta := &mdLinkMeta{href: in.url, text: txt}
			meta.kind, meta.anchor = mdLinkKind(in.url)
			mdFlattenInlines(in.children, mdAddStyle(style, "link"), meta, out)
		case mdInlineImage:
			alt := in.text
			if alt == "" {
				alt = "[image]"
			}
			mdAppendAtoms(out, alt, mdAddStyle(style, "image"), link)
		case mdInlineSoftBreak:
			*out = append(*out, mdAtom{r: ' ', style: style, link: link})
		case mdInlineHardBreak:
			*out = append(*out, mdAtom{r: '\n', style: style, link: link})
		}
	}
}

func mdSplitSegments(atoms []mdAtom) [][]mdAtom {
	var segs [][]mdAtom
	cur := []mdAtom{}
	for _, a := range atoms {
		if a.r == '\n' {
			segs = append(segs, cur)
			cur = []mdAtom{}
			continue
		}
		cur = append(cur, a)
	}
	segs = append(segs, cur)
	return segs
}

func mdWrapAtoms(atoms []mdAtom, firstWidth, contWidth int) [][]mdAtom {
	if firstWidth < 1 {
		firstWidth = 1
	}
	if contWidth < 1 {
		contWidth = 1
	}
	var lines [][]mdAtom
	cur := []mdAtom{}
	width := 0
	limit := firstWidth
	lastSpace := -1
	flushLine := func() {
		// Trim trailing spaces.
		for len(cur) > 0 && cur[len(cur)-1].r == ' ' {
			cur = cur[:len(cur)-1]
		}
		lines = append(lines, cur)
		cur = []mdAtom{}
		width = 0
		lastSpace = -1
		limit = contWidth
	}
	for _, a := range atoms {
		if a.r == ' ' && len(cur) == 0 {
			continue
		}
		w := mdRuneWidth(a.r)
		if width+w > limit && len(cur) > 0 {
			if a.r == ' ' {
				flushLine()
				continue
			}
			if lastSpace > 0 {
				rest := make([]mdAtom, len(cur)-lastSpace-1)
				copy(rest, cur[lastSpace+1:])
				cur = cur[:lastSpace]
				flushLine()
				if len(rest) > 0 {
					for _, ra := range rest {
						if ra.r == ' ' && len(cur) == 0 {
							continue
						}
						cur = append(cur, ra)
						width += mdRuneWidth(ra.r)
						if ra.r == ' ' {
							lastSpace = len(cur) - 1
						}
					}
				}
			} else {
				// No space: hard-wrap the long token.
				flushLine()
			}
		}
		if a.r == ' ' {
			lastSpace = len(cur)
		}
		cur = append(cur, a)
		width += w
	}
	if len(cur) > 0 || len(lines) == 0 {
		for len(cur) > 0 && cur[len(cur)-1].r == ' ' {
			cur = cur[:len(cur)-1]
		}
		lines = append(lines, cur)
	}
	return lines
}

func (r *mdRenderer) emitLineWithPrefix(prefix, prefixStyle string, atoms []mdAtom, baseStyle string) int {
	var b strings.Builder
	b.WriteString(prefix)
	prefixLen := len(prefix)
	line := r.addLine("")
	if line < 0 {
		return -1
	}
	// Build line text first so we know the line can fit the byte cap.
	var text strings.Builder
	text.WriteString(prefix)
	for _, a := range atoms {
		text.WriteRune(a.r)
	}
	content := text.String()
	if len(content) > markdownMaxRenderedLine {
		// Trim by atoms; keep prefix.
		cutLen := len(prefix)
		total := 0
		for _, a := range atoms {
			rs := string(a.r)
			if cutLen+len(rs)+3 > markdownMaxRenderedLine {
				break
			}
			cutLen += len(rs)
			total++
		}
		atoms = atoms[:total]
		content = content[:cutLen] + "\u2026"
		r.out.Truncated = true
	}
	r.out.Lines[line] = content
	r.out.LineScales[line] = mdStyleScale(baseStyle)
	// Prefix span is emitted at actual offsets (prefix bytes included).
	if prefix != "" {
		r.addSpan(line, 0, prefixLen, prefixStyle)
	}
	offset := prefixLen
	runStart := offset
	runStyle := ""
	runLink := (*mdLinkMeta)(nil)
	hasRun := false
	var linkStart int
	var linkMeta *mdLinkMeta
	flushRun := func(end int) {
		if !hasRun || end <= runStart {
			hasRun = false
			return
		}
		st := baseStyle
		if runStyle != "" {
			st = mdAddStyle(st, runStyle)
			// Composite styles are multiple tokens: add each.
			st = ""
			if baseStyle != "" {
				st = baseStyle
			}
			for _, tok := range strings.Fields(runStyle) {
				st = mdAddStyle(st, tok)
			}
		}
		r.addSpan(line, runStart, end, st)
		if runLink != nil {
			r.addLink(line, linkStart, end, runLink)
		}
		hasRun = false
	}
	for i, a := range atoms {
		off := offset
		offEnd := off + utf8.RuneLen(a.r)
		if offEnd < off {
			offEnd = off + len(string(a.r))
		}
		styleKey := a.style
		if !hasRun || styleKey != runStyle || a.link != runLink {
			if hasRun {
				flushRun(off)
			}
			runStart = off
			runStyle = styleKey
			runLink = a.link
			hasRun = true
			if a.link != nil {
				linkMeta = a.link
				linkStart = off
			} else {
				linkMeta = nil
			}
		}
		// Update link offset when link continues.
		if a.link != nil && linkMeta == nil {
			linkMeta = a.link
			linkStart = off
		}
		if i == len(atoms)-1 {
			// Flushing after loop with content length.
		}
		offset = offEnd
	}
	flushRun(offset)
	_ = linkMeta
	// Reserve contiguous grid rows for scaled heading lines; the trailing
	// empty rows both provide height for the larger glyphs and separate this
	// block from the next line.
	if rows := mdScaleRows(mdStyleScale(baseStyle)); rows > 1 {
		for i := 1; i < rows && !r.full; i++ {
			r.addLine("")
		}
	}
	return line
}

func (r *mdRenderer) renderAtomsHeadless(atoms []mdAtom, baseStyle string) (string, []mdSpan, []mdLink) {
	var text strings.Builder
	for _, a := range atoms {
		text.WriteRune(a.r)
	}
	lineText := text.String()
	if len(lineText) > markdownMaxRenderedLine {
		cut := markdownMaxRenderedLine - 3
		for cut > 0 && !utf8.RuneStart(lineText[cut]) {
			cut--
		}
		lineText = lineText[:cut] + "\u2026"
	}
	var spans []mdSpan
	var links []mdLink
	offset := 0
	runStart := 0
	runStyle := ""
	runLink := (*mdLinkMeta)(nil)
	hasRun := false
	flush := func(end int) {
		if !hasRun || end <= runStart {
			hasRun = false
			return
		}
		st := baseStyle
		if runStyle != "" {
			if st == "" {
				st = runStyle
			} else {
				st = ""
				if baseStyle != "" {
					st = baseStyle
				}
				for _, tok := range strings.Fields(runStyle) {
					st = mdAddStyle(st, tok)
				}
			}
		}
		if st != "" {
			spans = append(spans, mdSpan{Start: runStart, End: end, Style: st})
		}
		if runLink != nil {
			kind, anchor := mdLinkKind(runLink.href)
			links = append(links, mdLink{Start: runStart, End: end, Text: runLink.text, Href: runLink.href, Kind: kind, Anchor: anchor})
		}
		hasRun = false
	}
	for _, a := range atoms {
		off := offset
		offEnd := off + len(string(a.r))
		if !hasRun || a.style != runStyle || a.link != runLink {
			if hasRun {
				flush(off)
			}
			runStart = off
			runStyle = a.style
			runLink = a.link
			hasRun = true
		}
		offset = offEnd
	}
	flush(offset)
	// Trim spans/links past truncated line.
	for i := range spans {
		if spans[i].End > len(lineText) {
			spans[i].End = len(lineText)
		}
		if spans[i].Start > len(lineText) {
			spans[i].Start = len(lineText)
		}
	}
	for i := range links {
		if links[i].End > len(lineText) {
			links[i].End = len(lineText)
		}
		if links[i].Start > len(lineText) {
			links[i].Start = len(lineText)
		}
	}
	return lineText, spans, links
}

type mdCtx struct {
	first     string
	cont      string
	baseStyle string
	width     int
}

func (r *mdRenderer) emitInlines(inlines []mdInline, ctx *mdCtx) {
	var atoms []mdAtom
	mdFlattenInlines(inlines, "", nil, &atoms)
	segs := mdSplitSegments(atoms)
	scale := mdStyleScale(ctx.baseStyle)
	effWidth := ctx.width
	if scale > 1.0 {
		effWidth = int(math.Floor(float64(ctx.width) / scale))
		if effWidth < 1 {
			effWidth = 1
		}
	}
	for _, seg := range segs {
		if r.full {
			return
		}
		prefix := ctx.first
		firstW := effWidth - mdStringWidth(prefix)
		contW := effWidth - mdStringWidth(ctx.cont)
		lines := mdWrapAtoms(seg, firstW, contW)
		for li, ln := range lines {
			if r.full {
				return
			}
			p := ctx.first
			if li > 0 {
				p = ctx.cont
			}
			r.emitLineWithPrefix(p, "", ln, ctx.baseStyle)
			ctx.first = ctx.cont
		}
	}
	ctx.first = ctx.cont
}

func (r *mdRenderer) registerAnchor(level int, text string, line int) string {
	base := mdHeadingSlug(text)
	if base == "" {
		base = "section"
	}
	seen := r.anchorSeen[base]
	r.anchorSeen[base] = seen + 1
	id := base
	if seen > 0 {
		id = base + "-" + mdItoa(seen)
	}
	if len(r.out.Anchors) < markdownMaxAnchors {
		r.out.Anchors = append(r.out.Anchors, mdAnchor{ID: id, Line: line, Level: level, Text: text})
	} else {
		r.out.AnchorsTrunc = true
	}
	if len(r.out.Headings) < markdownMaxHeadings {
		r.out.Headings = append(r.out.Headings, mdHeading{Level: level, Line: line, Text: text, Anchor: id})
	} else {
		r.out.AnchorsTrunc = true
	}
	r.anchors[id] = line
	return id
}

func mdItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func (r *mdRenderer) renderBlocks(blocks []mdBlock, ctx *mdCtx, compact bool) {
	for bi, b := range blocks {
		if r.full {
			return
		}
		if !compact && bi > 0 && len(r.out.Lines) > 0 && r.out.Lines[len(r.out.Lines)-1] != "" {
			r.blank()
		}
		r.renderBlock(b, ctx)
	}
}

func (r *mdRenderer) renderBlock(b mdBlock, ctx *mdCtx) {
	if r.full {
		return
	}
	switch b.kind {
	case mdBlockHeading:
		text := mdInlinePlainText(b.inlines)
		base := "h" + mdItoa(b.level)
		style := ctx.baseStyle
		style = mdAddStyle(style, base)
		sub := *ctx
		sub.baseStyle = style
		lineStart := len(r.out.Lines)
		// Emit heading inline with style; register anchor on first emitted line.
		r.emitInlines(b.inlines, &sub)
		if len(r.out.Lines) > lineStart {
			r.registerAnchor(b.level, text, lineStart)
		} else {
			// Empty heading still occupies a line.
			p := ctx.first
			ln := r.emitLineWithPrefix(p, "", nil, style)
			if ln >= 0 {
				r.registerAnchor(b.level, text, ln)
				ctx.first = ctx.cont
			}
		}
		ctx.first = sub.cont
	case mdBlockParagraph:
		r.emitInlines(b.inlines, ctx)
	case mdBlockCode:
		lang := strings.ToLower(strings.TrimSpace(b.info))
		startLine := len(r.out.Lines)
		padCols := 0
		havePad := false
		text := strings.ReplaceAll(b.text, "\r", "")
		codeLines := strings.Split(text, "\n")
		if len(codeLines) == 1 && codeLines[0] == "" {
			codeLines = []string{}
		}
		for _, cl := range codeLines {
			if r.full {
				break
			}
			cl = strings.ReplaceAll(cl, "\t", "    ")
			var atoms []mdAtom
			// Preserve leading indentation; base code style applied.
			mdAppendAtoms(&atoms, cl, "", nil)
			lines := mdWrapAtoms(atoms, r.width-mdStringWidth(ctx.first)-2, r.width-mdStringWidth(ctx.cont)-2)
			// Code blocks do not reflow semantically, but long lines are
			// allowed horizontal overflow; keep each code line as one line.
			_ = lines
			prefix := ctx.first + "  "
			if len(ctx.first) == 0 {
				prefix = ctx.cont + "  "
			}
			if !havePad {
				padCols = mdStringWidth(prefix)
				havePad = true
			}
			ln := r.emitLineWithPrefix(prefix, "code-block-marker", atoms, mdAddStyle(ctx.baseStyle, "code-block"))
			if ln < 0 {
				break
			}
			ctx.first = ctx.cont
		}
		endLine := len(r.out.Lines)
		if endLine > startLine && len(r.out.CodeBlocks) < markdownMaxCodeBlocks {
			r.out.CodeBlocks = append(r.out.CodeBlocks, mdCodeBlock{StartLine: startLine, EndLine: endLine, Lang: lang, PadCols: padCols})
		} else if endLine > startLine {
			r.out.Truncated = true
		}
	case mdBlockQuote:
		sub := *ctx
		sub.first = ctx.first + "\u2502 "
		sub.cont = ctx.cont + "\u2502 "
		sub.baseStyle = mdAddStyle(ctx.baseStyle, "quote")
		sub.width = ctx.width
		inner := &sub
		r.renderBlocks(b.children, inner, false)
		ctx.first = sub.cont
	case mdBlockList:
		num := b.start
		if num < 1 {
			num = 1
		}
		baseFirst := ctx.first
		baseCont := ctx.cont
		for ii, item := range b.items {
			if r.full {
				break
			}
			if ii > 0 {
				prev := b.items[ii-1]
				if item.blankBefore || len(prev.blocks) > 1 {
					r.blank()
				}
			}
			marker := "\u2022 "
			markerStyle := "list-marker"
			if b.ordered {
				marker = mdItoa(num) + ". "
			}
			taskPrefix := ""
			if item.task == 0 {
				taskPrefix = "[ ] "
			} else if item.task == 1 {
				taskPrefix = "[x] "
			}
			indent := strings.Repeat(" ", 0)
			// Base indentation from existing context first/cont is already
			// present in the prefix; nested lists arrive with stripped content
			// indentation in their lines, so no extra indent is required here.
			_ = indent
			itemFirstPrefix := baseFirst
			if ii > 0 {
				itemFirstPrefix = baseCont
			}
			markerBytes := marker
			taskBytes := taskPrefix
			itemFirst := itemFirstPrefix + markerBytes + taskBytes
			pad := mdStringWidth(markerBytes) + mdStringWidth(taskBytes)
			itemCont := baseCont + strings.Repeat(" ", pad)
			sub := *ctx
			sub.first = itemFirst
			sub.cont = itemCont
			sub.baseStyle = ctx.baseStyle
			sub.width = ctx.width - pad
			if sub.width < 4 {
				sub.width = 4
			}
			if len(item.blocks) == 0 {
				// Empty list item renders just its marker line.
				ln := r.emitLineWithPrefix(itemFirst, markerStyle+func() string {
					if item.task == 1 {
						return " task-done"
					}
					if item.task == 0 {
						return " task-todo"
					}
					return ""
				}(), nil, "")
				_ = ln
				ctx.first = baseCont
				ctx.cont = baseCont
				if b.ordered {
					num++
				}
				continue
			}
			// Prefix marker style: emit marker+task as prefix span then content.
			for bi, ib := range item.blocks {
				if r.full {
					break
				}
				if bi > 0 && len(r.out.Lines) > 0 && r.out.Lines[len(r.out.Lines)-1] != "" {
					r.blank()
				}
				oldWidth := sub.width
				// First block gets marker prefix for its first line.
				if bi == 0 {
					// We need marker style spans; emit marker line prefix via
					// a temporary first prefix without style then add spans.
					sub.first = itemFirst
				} else {
					sub.first = itemCont
				}
				sub.width = oldWidth + pad
				beforeLines := len(r.out.Lines)
				r.renderBlockWithMarker(ib, &sub, markerStyle, taskPrefix,
					func() string {
						if item.task == 1 {
							return "task-done"
						}
						if item.task == 0 {
							return "task-todo"
						}
						return ""
					}(), pad, bi == 0)
				_ = beforeLines
				sub.cont = itemCont
				sub.width = oldWidth
			}
			if b.ordered {
				num++
			}
			ctx.first = baseCont
			ctx.cont = baseCont
		}
		// Ensure context after a list is baseline continuation.
		ctx.first = baseCont
	case mdBlockRule:
		width := r.width - mdStringWidth(ctx.first)
		if width > 40 {
			width = 40
		}
		if width < 3 {
			width = 3
		}
		ch := "\u2500"
		line := strings.Repeat(ch, width)
		ctx.first = ctx.cont

		var atoms []mdAtom
		mdAppendAtoms(&atoms, line, "rule", nil)
		r.emitLineWithPrefix(ctx.cont, "rule", atoms, "")
	case mdBlockTable:
		r.renderTable(b, ctx)
	case mdBlockHTML:
		rawLines := strings.Split(b.raw, "\n")
		for _, rl := range rawLines {
			if r.full {
				break
			}
			var atoms []mdAtom
			mdAppendAtoms(&atoms, rl, "html", nil)
			ln := r.emitLineWithPrefix(ctx.first, "html", atoms, "html")
			if ln < 0 {
				break
			}
			ctx.first = ctx.cont
		}
		ctx.first = ctx.cont
	case mdBlockMath:
		rawLines := strings.Split(b.raw, "\n")
		for _, rl := range rawLines {
			if r.full {
				break
			}
			var atoms []mdAtom
			mdAppendAtoms(&atoms, rl, "math math-display", nil)
			ln := r.emitLineWithPrefix(ctx.first, "math", atoms, "math")
			if ln < 0 {
				break
			}
			ctx.first = ctx.cont
		}
		ctx.first = ctx.cont
	}
}

func (r *mdRenderer) renderBlockWithMarker(b mdBlock, ctx *mdCtx, markerStyle, taskPrefix, taskStyle string, pad int, useMarker bool) {
	// Temporarily render into ctx with marker prefix. For block kinds that emit
	// a prefix, emitLineWithPrefix applies base style; marker style spans are
	// added by adjusting spans after emission when useMarker is set.
	startLine := len(r.out.Lines)
	r.renderBlock(b, ctx)
	if !useMarker || startLine >= len(r.out.Lines) || markerStyle == "" {
		return
	}
	// Add marker/task style spans on the first line covering the prefix bytes.
	line := startLine
	content := r.out.Lines[line]
	prefixBytes := 0
	for prefixBytes < len(content) && content[prefixBytes] == ' ' {
		prefixBytes++
	}
	// Find marker start: prefix before marker is whatever ctx had; determine by
	// searching bullet/number/task at line start after shared base. Simpler:
	// first line is baseFirst+marker+task; compute marker start by scanning
	// until list marker token end from the known marker/task widths.
	// Use byte lengths from rendered prefix: marker and task are ASCII except bullet.
	// Recompute from prefix: find bullet or digit sequence from line start.
	i := 0
	for i < len(content) && content[i] == ' ' && i < pad {
		i++
	}
	j := i
	if j < len(content) {
		if strings.HasPrefix(content[j:], "\u2022") {
			j += len("\u2022")
			if j < len(content) && content[j] == ' ' {
				j++
			}
		} else if content[j] >= '0' && content[j] <= '9' {
			for j < len(content) && ((content[j] >= '0' && content[j] <= '9') || content[j] == '.' || content[j] == ')' || content[j] == ' ') {
				if content[j] == ' ' {
					j++
					break
				}
				j++
			}
		}
	}
	if j > i {
		r.addSpan(line, i, j, markerStyle)
	}
	if taskPrefix != "" && j+len(taskPrefix) <= len(content) &&
		content[j:j+len(taskPrefix)] == taskPrefix {
		r.addSpan(line, j, j+len(taskPrefix), taskStyle)
	}
	_ = prefixBytes
}

func mdAtomsDisplayWidth(atoms []mdAtom) int {
	w := 0
	for _, a := range atoms {
		w += mdRuneWidth(a.r)
	}
	return w
}

func mdAtomsTrimSpaces(atoms []mdAtom) []mdAtom {
	start, end := 0, len(atoms)
	for start < end && atoms[start].r == ' ' {
		start++
	}
	for end > start && atoms[end-1].r == ' ' {
		end--
	}
	return atoms[start:end]
}

func mdCellMetrics(atoms []mdAtom) (natural, minWidth, minRune int) {
	minWidth = 1
	minRune = 1
	for _, seg := range mdSplitSegments(atoms) {
		seg = mdAtomsTrimSpaces(seg)
		if w := mdAtomsDisplayWidth(seg); w > natural {
			natural = w
		}
		token := 0
		flush := func() {
			if token > minWidth {
				minWidth = token
			}
			token = 0
		}
		for _, a := range seg {
			rw := mdRuneWidth(a.r)
			if rw > minRune {
				minRune = rw
			}
			if a.r == ' ' {
				flush()
				continue
			}
			if rw > minWidth {
				minWidth = rw
			}
			token += rw
		}
		flush()
	}
	if minWidth > markdownTableMaxColWidth {
		minWidth = markdownTableMaxColWidth
	}
	if minWidth < 1 {
		minWidth = 1
	}
	if natural < minWidth {
		natural = minWidth
	}
	return natural, minWidth, minRune
}

func mdTrimAtomsBytes(atoms []mdAtom, limit int) ([]mdAtom, bool) {
	total := 0
	for _, a := range atoms {
		n := utf8.RuneLen(a.r)
		if n < 0 {
			n = len(string(a.r))
		}
		total += n
	}
	if total <= limit {
		return atoms, false
	}
	keep := limit - 3
	if keep < 0 {
		keep = 0
	}
	out := make([]mdAtom, 0, len(atoms)+1)
	used := 0
	for _, a := range atoms {
		n := utf8.RuneLen(a.r)
		if n < 0 {
			n = len(string(a.r))
		}
		if used+n > keep {
			break
		}
		out = append(out, a)
		used += n
	}
	style := ""
	if len(out) > 0 {
		style = out[len(out)-1].style
	}
	out = append(out, mdAtom{r: '\u2026', style: style})
	return out, true
}

func mdWrapCellAtoms(atoms []mdAtom, width int) [][]mdAtom {
	if width < 1 {
		width = 1
	}
	var lines [][]mdAtom
	for _, seg := range mdSplitSegments(atoms) {
		lines = append(lines, mdWrapAtoms(seg, width, width)...)
	}
	if len(lines) == 0 {
		lines = append(lines, nil)
	}
	return lines
}

// mdFitColumnWidths shrinks natural column widths to fit avail cells while
// keeping each column at least as wide as its longest unbreakable word. If
// the words themselves do not fit, columns keep their minimum widths and the
// table overflows horizontally (the pane scrolls it, matching Bred's
// overflow-x:auto table wrapper).
func mdFitColumnWidths(natural, minWidth []int, avail int) []int {
	cols := len(natural)
	widths := make([]int, cols)
	total, minTotal := 0, 0
	for i := range natural {
		if minWidth[i] < 1 {
			minWidth[i] = 1
		}
		if natural[i] < minWidth[i] {
			natural[i] = minWidth[i]
		}
		widths[i] = natural[i]
		total += widths[i]
		minTotal += minWidth[i]
	}
	if total <= avail {
		return widths
	}
	if avail <= minTotal {
		copy(widths, minWidth)
		return widths
	}
	maxNat := 0
	for _, w := range widths {
		if w > maxNat {
			maxNat = w
		}
	}
	g := func(cap int) int {
		s := 0
		for i := range natural {
			w := natural[i]
			if w > cap {
				w = cap
			}
			if w < minWidth[i] {
				w = minWidth[i]
			}
			s += w
		}
		return s
	}
	lo, hi := 0, maxNat
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if g(mid) <= avail {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	sum := 0
	for i := range natural {
		w := natural[i]
		if w > lo {
			w = lo
		}
		if w < minWidth[i] {
			w = minWidth[i]
		}
		widths[i] = w
		sum += w
	}
	rem := avail - sum
	for rem > 0 {
		progressed := false
		for i := range widths {
			if rem == 0 {
				break
			}
			if widths[i] < natural[i] {
				widths[i]++
				rem--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return widths
}

func (r *mdRenderer) renderTable(b mdBlock, ctx *mdCtx) {
	cols := len(b.aligns)
	if cols == 0 {
		return
	}
	type rawCell struct {
		atoms    []mdAtom
		natural  int
		minWidth int
		minRune  int
	}
	buildRow := func(cells [][]mdInline, baseStyle string) []rawCell {
		out := make([]rawCell, cols)
		for c := 0; c < cols; c++ {
			var inl []mdInline
			if c < len(cells) {
				inl = cells[c]
			}
			var atoms []mdAtom
			mdFlattenInlines(inl, baseStyle, nil, &atoms)
			var trimmed bool
			atoms, trimmed = mdTrimAtomsBytes(atoms, markdownMaxRenderedLine)
			if trimmed {
				r.out.Truncated = true
			}
			nat, minw, minrune := mdCellMetrics(atoms)
			out[c] = rawCell{atoms: atoms, natural: nat, minWidth: minw,
				minRune: minrune}
		}
		return out
	}
	headerRow := buildRow(b.header, "table-header")
	bodyRows := make([][]rawCell, len(b.rows))
	for i, row := range b.rows {
		bodyRows[i] = buildRow(row, "table-cell")
	}
	natural := make([]int, cols)
	colMin := make([]int, cols)
	colMinRune := make([]int, cols)
	for c := 0; c < cols; c++ {
		colMin[c] = 1
		colMinRune[c] = 1
	}
	scanRow := func(row []rawCell) {
		for c := 0; c < cols && c < len(row); c++ {
			if row[c].natural > natural[c] {
				natural[c] = row[c].natural
			}
			if row[c].minWidth > colMin[c] {
				colMin[c] = row[c].minWidth
			}
			if row[c].minRune > colMinRune[c] {
				colMinRune[c] = row[c].minRune
			}
		}
	}
	scanRow(headerRow)
	for _, row := range bodyRows {
		scanRow(row)
	}
	prefixFirst := ctx.first
	prefixCont := ctx.cont
	prefixCols := mdStringWidth(prefixFirst)
	if w := mdStringWidth(prefixCont); w > prefixCols {
		prefixCols = w
	}
	prefixBytes := len(prefixFirst)
	if len(prefixCont) > prefixBytes {
		prefixBytes = len(prefixCont)
	}
	tableMaxCols := r.width - prefixCols
	if tableMaxCols < cols {
		tableMaxCols = cols
	}
	byteCapCols := (markdownMaxRenderedLine - prefixBytes - 4) / 3
	if byteCapCols > 0 && tableMaxCols > byteCapCols {
		tableMaxCols = byteCapCols
	}
	availContent := tableMaxCols - (3*cols + 1)
	fitMin := colMin
	if r.tableStrictFit {
		// Code transcript rows are horizontally anchored, so shrink tables all
		// the way to glyph width and hard-wrap long tokens instead of letting
		// the box overflow/clip. The Rich viewer keeps min-content widths and
		// pane horizontal scrolling.
		fitMin = colMinRune
	}
	widths := mdFitColumnWidths(natural, fitMin, availContent)

	firstLine := true
	prefixFor := func() string {
		if firstLine {
			firstLine = false
			return prefixFirst
		}
		return prefixCont
	}
	emitAtoms := func(atoms []mdAtom) bool {
		if r.full {
			return false
		}
		return r.emitLineWithPrefix(prefixFor(), "table-rule", atoms, "") >= 0
	}
	borderAtoms := func(left, mid, right rune) []mdAtom {
		atoms := []mdAtom{{r: left, style: "table-rule"}}
		for c := 0; c < cols; c++ {
			if c > 0 {
				atoms = append(atoms, mdAtom{r: mid, style: "table-rule"})
			}
			mdAppendAtoms(&atoms, strings.Repeat("\u2500", widths[c]+2), "table-rule", nil)
		}
		atoms = append(atoms, mdAtom{r: right, style: "table-rule"})
		return atoms
	}
	emitBorder := func(left, mid, right rune) bool {
		return emitAtoms(borderAtoms(left, mid, right))
	}
	emitRow := func(row []rawCell, header bool) bool {
		baseStyle := "table-cell"
		if header {
			baseStyle = "table-header"
		}
		wrapped := make([][][]mdAtom, cols)
		height := 1
		for c := 0; c < cols; c++ {
			var atoms []mdAtom
			if c < len(row) {
				atoms = row[c].atoms
			}
			lines := mdWrapCellAtoms(atoms, widths[c])
			wrapped[c] = lines
			if len(lines) > height {
				height = len(lines)
			}
		}
		for li := 0; li < height; li++ {
			if r.full {
				return false
			}
			atoms := make([]mdAtom, 0, 4*cols+16)
			atoms = append(atoms, mdAtom{r: '\u2502', style: "table-rule"})
			for c := 0; c < cols; c++ {
				var line []mdAtom
				if c < len(wrapped) && li < len(wrapped[c]) {
					line = wrapped[c][li]
				}
				lw := mdAtomsDisplayWidth(line)
				diff := widths[c] - lw
				if diff < 0 {
					diff = 0
				}
				left, rightPad := 0, diff
				switch b.aligns[c] {
				case mdAlignRight:
					left, rightPad = diff, 0
				case mdAlignCenter:
					left = diff / 2
					rightPad = diff - left
				}
				atoms = append(atoms, mdAtom{r: ' ', style: baseStyle})
				for i := 0; i < left; i++ {
					atoms = append(atoms, mdAtom{r: ' ', style: baseStyle})
				}
				atoms = append(atoms, line...)
				for i := 0; i < rightPad; i++ {
					atoms = append(atoms, mdAtom{r: ' ', style: baseStyle})
				}
				atoms = append(atoms, mdAtom{r: ' ', style: baseStyle})
				atoms = append(atoms, mdAtom{r: '\u2502', style: "table-rule"})
			}
			if !emitAtoms(atoms) {
				return false
			}
		}
		return true
	}
	if !emitBorder('\u250c', '\u252c', '\u2510') {
		return
	}
	if !emitRow(headerRow, true) {
		return
	}
	if len(bodyRows) == 0 {
		if !emitBorder('\u2514', '\u2534', '\u2518') {
			return
		}
	} else {
		if !emitBorder('\u251c', '\u253c', '\u2524') {
			return
		}
		for i, row := range bodyRows {
			if !emitRow(row, false) {
				return
			}
			if i < len(bodyRows)-1 {
				if !emitBorder('\u251c', '\u253c', '\u2524') {
					return
				}
			}
		}
		if !emitBorder('\u2514', '\u2534', '\u2518') {
			return
		}
	}
	ctx.first = ctx.cont
}

func mdRenderDocument(doc *mdDocument, width int) *mdRendered {
	return mdRenderDocumentMode(doc, width, false)
}

func mdRenderDocumentFitTables(doc *mdDocument, width int) *mdRendered {
	return mdRenderDocumentMode(doc, width, true)
}

func mdRenderDocumentMode(doc *mdDocument, width int, fitTables bool) *mdRendered {
	r := mdNewRenderer(width)
	r.tableStrictFit = fitTables
	ctx := &mdCtx{width: r.width}
	r.renderBlocks(doc.blocks, ctx, false)
	if doc.truncated {
		r.out.Truncated = true
		if r.out.TruncatedLines == 0 {
			r.out.TruncatedLines = doc.lineCount
		}
	}
	if len(r.out.Lines) == 0 {
		r.out.Lines = []string{""}
	}
	return r.out
}

func mdRenderFallback(status, reason, label string, sourceLines []string, width int) *mdRendered {
	r := mdNewRenderer(width)
	msg := "(markdown: " + reason + ")"
	if label != "" {
		msg = "(markdown: " + reason + ": " + label + ")"
	}
	line := r.addLine(msg)
	r.addSpan(line, 0, len(msg), "fallback")
	if status == "fallback" && len(sourceLines) > 0 {
		limit := len(sourceLines)
		if limit > markdownMaxFallbackLines {
			limit = markdownMaxFallbackLines
		}
		for _, l := range sourceLines[:limit] {
			if r.full {
				break
			}
			// Display raw source plainly, capped/sanitized.
			var atoms []mdAtom
			mdAppendAtoms(&atoms, l, "", nil)
			r.emitLineWithPrefix("", "", atoms, "")
			r.out.Truncated = true
		}
	}
	if len(r.out.Lines) == 0 {
		r.out.Lines = []string{""}
	}
	return r.out
}
