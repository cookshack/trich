package logic

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Pure-Go syntactic index parser (todo 067, SYMBOLS.md §5/§6 option 1)      */
/*                                                                            */
/* A deterministic, bounded tokenizer + lightweight declaration/scope/import  */
/* extractor for C, Go, JavaScript/TypeScript and Python. No cgo, no external */
/* parser and no new runtime dependency. Comments/strings are masked so they */
/* never enter symbols/references; only identifiers, kinds, roles, scopes and */
/* import specifiers are retained.                                            */

const (
	indexParserVersion     = "trich-index-1"
	indexMaxFileSymbols    = 20000
	indexMaxFileRefs       = 100000
	indexMaxFileImports    = 512
	indexMaxFileScopes     = 4096
	indexMaxParseBytes     = 4 << 20
	indexMaxIdentBytes     = 256
	indexMaxImportPathByte = 512
)

type indexImport struct {
	Path   string `json:"p"`
	Kind   string `json:"k,omitempty"`
	Angled bool   `json:"a,omitempty"`
}

type indexSymbol struct {
	Name      string `json:"n"`
	Kind      string `json:"k"`
	Role      string `json:"r"`
	Scope     string `json:"s,omitempty"`
	ScopeKind string `json:"sk,omitempty"`
	Line      int    `json:"l"`
	Col       int    `json:"c"`
	EndLine   int    `json:"el,omitempty"`
	EndCol    int    `json:"ec,omitempty"`
}

type indexRef struct {
	Name    string `json:"n"`
	Line    int    `json:"l"`
	Col     int    `json:"c"`
	EndLine int    `json:"el,omitempty"`
	EndCol  int    `json:"ec,omitempty"`
	Scope   string `json:"s,omitempty"`
}

type indexScope struct {
	Name      string `json:"n"`
	Kind      string `json:"k"`
	StartLine int    `json:"a"`
	EndLine   int    `json:"b"`
}

type indexParseResult struct {
	Symbols   []indexSymbol
	Refs      []indexRef
	Imports   []indexImport
	Scopes    []indexScope
	Truncated bool
}

// idxToken is one lexical token. kind: 'i' identifier, 'p' punctuation,
// 's' string literal (text is the unquoted inner content), 'n' number,
// 'd' C preprocessor directive (text is the trimmed directive after '#').
type idxToken struct {
	kind    byte
	text    string
	line    int
	col     int
	endLine int
	endCol  int
	indent  int
}

func idxTokIs(t idxToken, s string) bool {
	return (t.kind == 'p' || t.kind == 'i') && t.text == s
}

func idxTokIdent(t idxToken) bool { return t.kind == 'i' }

func idxTokPunct(t idxToken) bool { return t.kind == 'p' }

func idxEndCol(t idxToken) int {
	if t.endCol >= t.col {
		return t.endCol
	}
	n := utf8.RuneCountInString(t.text)
	if n < 1 {
		n = 1
	}
	return t.col + n - 1
}

func idxSafeName(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) > max {
		s = s[:max]
	}
	for _, r := range s {
		if r == 0 || r < 0x20 || r == 0x7f || !utf8.ValidRune(r) {
			return ""
		}
	}
	return s
}

func indexLanguageForPath(p string) string {
	base := strings.ToLower(filepathBaseSlash(p))
	ext := ""
	if i := strings.LastIndexByte(base, '.'); i >= 0 {
		ext = base[i:]
	}
	switch ext {
	case ".c", ".h":
		return "c"
	case ".go":
		return "go"
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx":
		return "js"
	case ".py", ".pyw":
		return "python"
	}
	return ""
}

func filepathBaseSlash(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

func indexParserVersionForLanguage(lang string) string {
	switch lang {
	case "c":
		return indexParserVersion + ":c"
	case "go":
		return indexParserVersion + ":go"
	case "js":
		return indexParserVersion + ":js"
	case "python":
		return indexParserVersion + ":python"
	}
	return indexParserVersion
}

func parseSourceIndex(lang, src string) indexParseResult {
	if len(src) > indexMaxParseBytes {
		src = src[:indexMaxParseBytes]
	}
	switch lang {
	case "c":
		return parseCSource(src)
	case "go":
		return parseGoSource(src)
	case "js":
		return parseJSSource(src)
	case "python":
		return parsePythonSource(src)
	}
	return indexParseResult{Truncated: true}
}

/* ------------------------------------------------------------------------- */
/* Lexers */

type idxLexOpts struct {
	lineComment  string
	blockComment bool
	singleQuote  bool
	doubleQuote  bool
	backtick     bool
	pyTriple     bool
	cpp          bool
	jsRegex      bool
}

func lexIndexSource(src string, opts idxLexOpts) []idxToken {
	toks := make([]idxToken, 0, len(src)/8+8)
	n := len(src)
	i := 0
	line := 1
	col := 1
	lineStart := true
	prevSignificant := func() *idxToken {
		if len(toks) == 0 {
			return nil
		}
		return &toks[len(toks)-1]
	}
	advanceRune := func() rune {
		if i >= n {
			return 0
		}
		r, size := utf8.DecodeRuneInString(src[i:])
		if r == utf8.RuneError && size == 1 {
			// Invalid byte consumed opaquely.
			i++
			col++
			lineStart = false
			return r
		}
		i += size
		if r == '\n' {
			line++
			col = 1
			lineStart = true
		} else {
			col++
			if r != ' ' && r != '\t' && r != '\r' {
				lineStart = false
			}
		}
		return r
	}
	peek := func(off int) byte {
		if i+off < n {
			return src[i+off]
		}
		return 0
	}
	for i < n {
		c := src[i]
		if c == '\n' || c == '\r' || c == ' ' || c == '\t' || c == '\f' || c == '\v' {
			advanceRune()
			continue
		}
		// C preprocessor directive: consume the whole logical line.
		if opts.cpp && c == '#' && lineStart {
			startLine, startCol := line, col
			advanceRune()
			var b strings.Builder
			for i < n && src[i] != '\n' || (i < n && src[i] == '\n' && b.Len() > 0 && strings.HasSuffix(b.String(), "\\")) {
				if src[i] == '\n' {
					// backslash continuation: drop backslash+newline
					s := b.String()
					if strings.HasSuffix(s, "\\") {
						b.Reset()
						b.WriteString(strings.TrimSuffix(s, "\\"))
					}
					advanceRune()
					continue
				}
				b.WriteByte(src[i])
				advanceRune()
				if b.Len() > 4096 {
					break
				}
			}
			// handle simple single-line (the loop above already stops at newline)
			if i < n && src[i] == '\n' {
				// newline not consumed here; outer loop consumes it
			}
			toks = append(toks, idxToken{kind: 'd', text: strings.TrimSpace(b.String()),
				line: startLine, col: startCol, endLine: startLine, endCol: startCol})
			continue
		}
		// Comments
		if opts.lineComment != "" && i+len(opts.lineComment) <= n && src[i:i+len(opts.lineComment)] == opts.lineComment {
			for i < n && src[i] != '\n' {
				advanceRune()
			}
			continue
		}
		if opts.blockComment && c == '/' && peek(1) == '*' {
			advanceRune()
			advanceRune()
			for i < n {
				if src[i] == '*' && peek(1) == '/' {
					advanceRune()
					advanceRune()
					break
				}
				advanceRune()
			}
			continue
		}
		// JS regex literal masking (best effort after expression-start context).
		if opts.jsRegex && c == '/' && peek(1) != '/' && peek(1) != '*' {
			allow := true
			if p := prevSignificant(); p != nil {
				switch p.kind {
				case 'i':
					// keywords that may precede a regex
					switch p.text {
					case "return", "case", "throw", "typeof", "delete", "void", "in", "of", "new", "yield", "await", "else", "do":
						allow = true
					default:
						allow = false
					}
				case 's', 'n':
					allow = false
				case 'p':
					switch p.text {
					case ")", "]", "}":
						allow = false
					}
				}
			}
			if allow {
				startLine, startCol := line, col
				startI := i
				advanceRune()
				inClass := false
				for i < n {
					ch := src[i]
					if ch == '\\' && i+1 < n {
						advanceRune()
						advanceRune()
						continue
					}
					if ch == '[' {
						inClass = true
					} else if ch == ']' {
						inClass = false
					} else if ch == '/' && !inClass {
						advanceRune()
						break
					} else if ch == '\n' {
						break
					}
					advanceRune()
				}
				for i < n && isIdentByte(src[i]) {
					advanceRune()
				}
				_ = startI
				toks = append(toks, idxToken{kind: 's', text: "", line: startLine, col: startCol, endLine: line, endCol: col})
				continue
			}
		}
		// Python triple-quoted strings.
		if opts.pyTriple && (c == '\'' || c == '"') && i+2 < n && src[i+1] == c && src[i+2] == c {
			q := c
			startLine, startCol := line, col
			advanceRune()
			advanceRune()
			advanceRune()
			var b strings.Builder
			for i < n {
				if src[i] == '\\' && i+1 < n {
					advanceRune()
					if i < n {
						b.WriteByte(src[i])
						advanceRune()
					}
					continue
				}
				if src[i] == q && i+2 < n && src[i+1] == q && src[i+2] == q {
					advanceRune()
					advanceRune()
					advanceRune()
					break
				}
				b.WriteByte(src[i])
				if b.Len() <= indexMaxImportPathByte {
					advanceRune()
				} else {
					advanceRune()
				}
			}
			toks = append(toks, idxToken{kind: 's', text: b.String(), line: startLine, col: startCol, endLine: line, endCol: col})
			continue
		}
		// Strings
		if (c == '"' && opts.doubleQuote) || (c == '\'' && opts.singleQuote) || (c == '`' && opts.backtick) {
			q := c
			startLine, startCol := line, col
			advanceRune()
			var b strings.Builder
			for i < n {
				ch := src[i]
				if ch == '\\' && q != '`' && i+1 < n {
					advanceRune()
					if i < n {
						if b.Len() < indexMaxImportPathByte {
							b.WriteByte(src[i])
						}
						advanceRune()
					}
					continue
				}
				if ch == q {
					advanceRune()
					break
				}
				if ch == '\n' && q != '`' {
					// unterminated string: stop at newline
					break
				}
				if b.Len() < indexMaxImportPathByte {
					b.WriteByte(ch)
				}
				advanceRune()
			}
			toks = append(toks, idxToken{kind: 's', text: b.String(), line: startLine, col: startCol, endLine: line, endCol: col})
			continue
		}
		// Identifiers
		if isIdentStart(src, i) {
			startLine, startCol, startI := line, col, i
			var b strings.Builder
			for i < n && isIdentPart(src, i) {
				if b.Len() < indexMaxIdentBytes {
					b.WriteByte(src[i])
				}
				if src[i] < 0x80 {
					i++
					col++
					lineStart = false
				} else {
					r, _ := utf8.DecodeRuneInString(src[i:])
					_ = r
					advanceRune()
				}
			}
			toks = append(toks, idxToken{kind: 'i', text: b.String(), line: startLine, col: startCol, endLine: line, endCol: col - 1})
			_ = startI
			continue
		}
		// Numbers
		if c >= '0' && c <= '9' {
			startLine, startCol := line, col
			var b strings.Builder
			for i < n && (isIdentPart(src, i) || src[i] == '.' || src[i] == '_') {
				if b.Len() < 64 {
					b.WriteByte(src[i])
				}
				if src[i] < 0x80 {
					i++
					col++
					lineStart = false
				} else {
					advanceRune()
				}
			}
			toks = append(toks, idxToken{kind: 'n', text: b.String(), line: startLine, col: startCol, endLine: line, endCol: col - 1})
			continue
		}
		// Punctuation (multi-character operators kept as one token where
		// useful for scope/declaration parsing).
		startLine, startCol := line, col
		op := ""
		for _, cand := range []string{"...", ">>=", "<<=", "::", "->", "=>", "==", "!=", "<=", ">=", "&&", "||", "++", "--", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", ":=", "<-", "**", "??", "?.", "??="} {
			if i+len(cand) <= n && src[i:i+len(cand)] == cand {
				op = cand
				break
			}
		}
		if op != "" {
			for k := 0; k < len(op); k++ {
				advanceRune()
			}
		} else {
			op = string(c)
			advanceRune()
		}
		toks = append(toks, idxToken{kind: 'p', text: op, line: startLine, col: startCol, endLine: startLine, endCol: startCol + utf8.RuneCountInString(op) - 1})
	}
	return toks
}

func isIdentStart(src string, i int) bool {
	c := src[i]
	if c == '_' || c == '$' {
		return true
	}
	if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
		return true
	}
	if c >= 0x80 {
		r, _ := utf8.DecodeRuneInString(src[i:])
		return r != utf8.RuneError && unicode.IsLetter(r)
	}
	return false
}

func isIdentPart(src string, i int) bool {
	c := src[i]
	if c == '_' || c == '$' {
		return true
	}
	if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
		return true
	}
	if c >= 0x80 {
		r, _ := utf8.DecodeRuneInString(src[i:])
		return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r))
	}
	return false
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

/* ------------------------------------------------------------------------- */
/* Shared parse result builder */

type idxBuild struct {
	res  indexParseResult
	defs map[int]bool // token index -> declaration (not a reference)
}

func newIdxBuild() *idxBuild {
	return &idxBuild{defs: map[int]bool{}}
}

func (b *idxBuild) addSymbolAt(tok idxToken, name, kind, role, scope, scopeKind string) {
	name = idxSafeName(name, symbolMaxCandidateName)
	if name == "" {
		return
	}
	if len(b.res.Symbols) >= indexMaxFileSymbols {
		b.res.Truncated = true
		return
	}
	sym := indexSymbol{
		Name: name, Kind: normalizeSymbolKind(kind), Role: role,
		Scope:     idxSafeName(scope, symbolMaxScopeBytes),
		ScopeKind: normalizeSymbolKind(scopeKind),
		Line:      tok.line, Col: tok.col,
		EndLine: tok.endLine, EndCol: idxEndCol(tok),
	}
	if sym.Kind == "unknown" {
		sym.Kind = "variable"
	}
	if sym.ScopeKind == "unknown" || sym.ScopeKind == "" {
		sym.ScopeKind = ""
	}
	if sym.Scope == "" {
		sym.ScopeKind = ""
	}
	if sym.EndLine < sym.Line {
		sym.EndLine = sym.Line
	}
	if sym.EndLine == sym.Line && sym.EndCol < sym.Col {
		sym.EndCol = sym.Col
	}
	b.res.Symbols = append(b.res.Symbols, sym)
}

func (b *idxBuild) addSymbol(tok idxToken, kind, role, scope, scopeKind string) {
	b.addSymbolAt(tok, tok.text, kind, role, scope, scopeKind)
}

func (b *idxBuild) addImport(path, kind string, angled bool) {
	path = strings.TrimSpace(path)
	if path == "" || len(path) > indexMaxImportPathByte {
		return
	}
	if len(b.res.Imports) >= indexMaxFileImports {
		b.res.Truncated = true
		return
	}
	for _, imp := range b.res.Imports {
		if imp.Path == path && imp.Kind == kind && imp.Angled == angled {
			return
		}
	}
	b.res.Imports = append(b.res.Imports, indexImport{Path: path, Kind: kind, Angled: angled})
}

func (b *idxBuild) addScope(name, kind string, startLine, endLine int) {
	name = idxSafeName(name, symbolMaxScopeBytes)
	if name == "" || startLine <= 0 {
		return
	}
	if endLine < startLine {
		endLine = startLine
	}
	if len(b.res.Scopes) >= indexMaxFileScopes {
		return
	}
	b.res.Scopes = append(b.res.Scopes, indexScope{
		Name: name, Kind: normalizeSymbolKind(kind), StartLine: startLine, EndLine: endLine,
	})
}

func (b *idxBuild) addRef(tok idxToken, scope string) {
	name := idxSafeName(tok.text, symbolMaxCandidateName)
	if name == "" {
		return
	}
	if len(b.res.Refs) >= indexMaxFileRefs {
		b.res.Truncated = true
		return
	}
	b.res.Refs = append(b.res.Refs, indexRef{
		Name: name, Line: tok.line, Col: tok.col, Scope: idxSafeName(scope, symbolMaxScopeBytes),
		EndLine: tok.endLine, EndCol: idxEndCol(tok),
	})
}

func idxScopeAt(scopes []indexScope, line, col int) (string, string) {
	best := -1
	bestSpan := 1 << 30
	bestStart := -1
	for i, s := range scopes {
		if line < s.StartLine || line > s.EndLine {
			continue
		}
		span := s.EndLine - s.StartLine
		if span < bestSpan || (span == bestSpan && s.StartLine > bestStart) || (span == bestSpan && s.StartLine == bestStart && i > best) {
			best = i
			bestSpan = span
			bestStart = s.StartLine
		}
	}
	if best < 0 {
		return "", ""
	}
	return scopes[best].Name, scopes[best].Kind
}

func matchIdxDelim(toks []idxToken, openIdx int, open, close string) int {
	if openIdx < 0 || openIdx >= len(toks) || !idxTokIs(toks[openIdx], open) {
		return -1
	}
	depth := 0
	for i := openIdx; i < len(toks); i++ {
		if toks[i].kind != 'p' {
			continue
		}
		if toks[i].text == open {
			depth++
		} else if toks[i].text == close {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func idxIsKeyword(set map[string]bool, s string) bool { return set[s] }
