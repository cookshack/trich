package logic

import (
	"strings"
	"unicode/utf8"
)

var cKeywordSet = map[string]bool{
	"auto": true, "break": true, "case": true, "char": true, "const": true,
	"continue": true, "default": true, "do": true, "double": true, "else": true,
	"enum": true, "extern": true, "float": true, "for": true, "goto": true,
	"if": true, "inline": true, "int": true, "long": true, "register": true,
	"restrict": true, "return": true, "short": true, "signed": true, "sizeof": true,
	"static": true, "struct": true, "switch": true, "typedef": true, "union": true,
	"unsigned": true, "void": true, "volatile": true, "while": true,
	"_Bool": true, "_Complex": true, "_Imaginary": true, "_Atomic": true,
	"_Thread_local": true, "_Alignas": true, "_Alignof": true, "_Generic": true,
	"_Static_assert": true, "_Noreturn": true, "typeof": true, "__typeof__": true,
	"__attribute__": true, "__extension__": true, "__inline": true, "__inline__": true,
	"__restrict": true, "__restrict__": true, "__const": true, "__volatile__": true,
	"__signed__": true, "__asm__": true, "__asm": true, "asm": true,
	"size_t": true, "ssize_t": true, "ptrdiff_t": true, "intptr_t": true,
	"uintptr_t": true, "int8_t": true, "int16_t": true, "int32_t": true, "int64_t": true,
	"uint8_t": true, "uint16_t": true, "uint32_t": true, "uint64_t": true,
	"bool": true, "true": true, "false": true, "NULL": true,
	"gchar": true, "gint": true, "guint": true, "gboolean": true, "gpointer": true,
	"gconstpointer": true, "gdouble": true, "gfloat": true, "gint64": true,
	"guint64": true, "gsize": true, "gssize": true, "guchar": true, "gshort": true,
	"gushort": true, "glong": true, "gulong": true, "gint32": true, "guint32": true,
}

func cTypeStartSet() map[string]bool {
	m := make(map[string]bool, len(cKeywordSet))
	for k := range cKeywordSet {
		if k == "if" || k == "for" || k == "while" || k == "switch" || k == "return" ||
			k == "break" || k == "continue" || k == "goto" || k == "case" || k == "default" ||
			k == "do" || k == "else" || k == "sizeof" || k == "asm" || k == "__asm__" || k == "__asm" {
			continue
		}
		m[k] = true
	}
	return m
}

var cTypeStart = cTypeStartSet()

func cIndexDirective(col int, base string, sub string) int {
	idx := strings.Index(base, sub)
	if idx < 0 {
		return col
	}
	return col + 1 + utf8.RuneCountInString(base[:idx])
}

func parseCSource(src string) indexParseResult {
	raw := lexIndexSource(src, idxLexOpts{
		lineComment: "//", blockComment: true, singleQuote: true, doubleQuote: true, cpp: true,
	})
	b := newIdxBuild()
	toks := make([]idxToken, 0, len(raw))
	// Directives: preprocessor includes/macros; remove from code stream.
	for _, t := range raw {
		if t.kind == 'd' {
			d := strings.TrimSpace(t.text)
			switch {
			case strings.HasPrefix(d, "include"):
				rest := strings.TrimSpace(strings.TrimPrefix(d, "include"))
				if strings.HasPrefix(rest, "\"") {
					if i := strings.IndexByte(rest[1:], '"'); i >= 0 {
						b.addImport(rest[1:1+i], "include", false)
					}
				} else if strings.HasPrefix(rest, "<") {
					if i := strings.IndexByte(rest[1:], '>'); i >= 0 {
						b.addImport(rest[1:1+i], "include", true)
					}
				}
			case strings.HasPrefix(d, "define"):
				rest := strings.TrimSpace(strings.TrimPrefix(d, "define"))
				// Macro name: first identifier (ignore function-like '(' suffix).
				j := 0
				for j < len(rest) && (rest[j] == '_' || rest[j] >= 'A' && rest[j] <= 'Z' || rest[j] >= 'a' && rest[j] <= 'z' || j > 0 && rest[j] >= '0' && rest[j] <= '9') {
					j++
				}
				name := rest[:j]
				if name != "" && idxSafeName(name, symbolMaxCandidateName) != "" {
					col := cIndexDirective(t.col, t.text, name)
					mtok := idxToken{kind: 'i', text: name, line: t.line, col: col, endLine: t.line, endCol: col + j - 1}
					b.addSymbol(mtok, "macro", "definition", "", "")
				}
			}
			continue
		}
		toks = append(toks, t)
	}
	parseCBlockRange(toks, 0, len(toks), b, "", "", "", false)
	// References: every non-keyword identifier token not already a definition.
	for i, t := range toks {
		if t.kind != 'i' || cKeywordSet[t.text] || b.defs[i] {
			continue
		}
		scope, _ := idxScopeAt(b.res.Scopes, t.line, t.col)
		b.addRef(t, scope)
	}
	return b.res
}

func parseCBlockRange(toks []idxToken, start, end int, b *idxBuild, scopeName, scopeKind, containerKind string, inFunc bool) {
	i := start
	for i < end {
		t := toks[i]
		if t.kind == 'p' && (t.text == ";" || t.text == "}") {
			i++
			continue
		}
		// Stray brace block (initializer/compound): skip it.
		if t.kind == 'p' && t.text == "{" {
			close := matchIdxDelim(toks, i, "{", "}")
			if close >= 0 && close < end {
				i = close + 1
			} else {
				return
			}
			continue
		}
		// Control statements: parse nested body blocks.
		if t.kind == 'i' && (t.text == "if" || t.text == "for" || t.text == "while" || t.text == "switch" || t.text == "do" || t.text == "else") {
			j := i + 1
			if t.text == "else" && j < end && toks[j].kind == 'i' && toks[j].text == "if" {
				j++
			}
			if j < end && toks[j].kind == 'p' && toks[j].text == "(" {
				close := matchIdxDelim(toks, j, "(", ")")
				if close < 0 || close >= end {
					return
				}
				if t.text == "for" {
					parseCForHeader(toks, j+1, close, b, scopeName, scopeKind)
				}
				j = close + 1
			}
			for j < end && toks[j].kind == 'p' && toks[j].text == ";" {
				j++
			}
			if j < end && toks[j].kind == 'p' && toks[j].text == "{" {
				close := matchIdxDelim(toks, j, "{", "}")
				if close < 0 || close >= end {
					return
				}
				parseCBlockRange(toks, j+1, close, b, scopeName, scopeKind, containerKind, inFunc)
				i = close + 1
				if t.text == "do" && i < end && toks[i].kind == 'i' && toks[i].text == "while" {
					// skip trailing while(...);
					i++
					if i < end && toks[i].kind == 'p' && toks[i].text == "(" {
						if close2 := matchIdxDelim(toks, i, "(", ")"); close2 >= 0 {
							i = close2 + 1
							if i < end && toks[i].kind == 'p' && toks[i].text == ";" {
								i++
							}
						}
					}
				}
				continue
			}
			i = j
			continue
		}
		// Gather one statement/declaration at this brace level.
		j := i
		paren, bracket := 0, 0
		braceStart := -1
		semiEnd := -1
		for j < end {
			tk := toks[j]
			if tk.kind == 'p' {
				switch tk.text {
				case "(":
					paren++
				case ")":
					if paren > 0 {
						paren--
					}
				case "[":
					bracket++
				case "]":
					if bracket > 0 {
						bracket--
					}
				case "=":
					// handled by statement analysis
				case ";":
					if paren == 0 && bracket == 0 {
						semiEnd = j
					}
				case "{":
					if paren == 0 && bracket == 0 {
						braceStart = j
					}
				case "}":
					if paren == 0 && bracket == 0 {
						// unmatched closing of our range
						if j == i {
							return
						}
					}
				}
			}
			if semiEnd >= 0 || braceStart >= 0 {
				break
			}
			j++
		}
		if semiEnd < 0 && braceStart < 0 {
			return
		}
		if braceStart >= 0 {
			stmt := toks[i:braceStart]
			// Container definitions: struct/union/enum before '{'.
			if kwIdx, kwText := cFindContainerKeyword(stmt, true); kwIdx >= 0 {
				nameTokIdx := -1
				if kwIdx+1 < len(stmt) && stmt[kwIdx+1].kind == 'i' && !cKeywordSet[stmt[kwIdx+1].text] {
					nameTokIdx = i + kwIdx + 1
				}
				name := ""
				if nameTokIdx >= 0 {
					name = toks[nameTokIdx].text
					b.defs[nameTokIdx] = true
					b.addSymbolAt(toks[nameTokIdx], name, kwText, "definition", scopeName, scopeKind)
				}
				closeBrace := matchIdxDelim(toks, braceStart, "{", "}")
				if closeBrace < 0 || closeBrace >= end {
					return
				}
				if kwText == "enum" {
					parseCEnumBody(toks, braceStart+1, closeBrace, b, name, scopeName, scopeKind)
				} else {
					parseCStructBody(toks, braceStart+1, closeBrace, b, name, kwText, scopeName, scopeKind)
				}
				// Trailing tokens after '}' until ';': typedef alias or variable.
				after := closeBrace + 1
				semi := after
				for semi < end && !(toks[semi].kind == 'p' && toks[semi].text == ";") {
					semi++
				}
				if after < semi {
					parseCTrailingAfterContainer(toks, after, semi, stmt, b, scopeName, scopeKind, containerKind)
				}
				i = semi + 1
				if i > end {
					i = end
				}
				continue
			}
			// Function definition: find top-level function name followed by
			// parameter list closing before '{'.
			if inFunc {
				closeBrace := matchIdxDelim(toks, braceStart, "{", "}")
				if closeBrace < 0 || closeBrace >= end {
					return
				}
				parseCBlockRange(toks, braceStart+1, closeBrace, b, scopeName, scopeKind, containerKind, inFunc)
				i = closeBrace + 1
				continue
			}
			if nameIdx, openIdx, closeIdx, ok := cFindFunctionHeader(stmt); ok {
				closeBrace := matchIdxDelim(toks, braceStart, "{", "}")
				if closeBrace < 0 || closeBrace >= end {
					return
				}
				decl := stripCAttributes(stmt)
				_ = decl
				nameTok := toks[i+nameIdx]
				b.defs[i+nameIdx] = true
				role := "definition"
				b.addSymbolAt(nameTok, nameTok.text, "function", role, scopeName, scopeKind)
				cParseParams(toks, i+openIdx+1, i+closeIdx, b, nameTok.text, "definition")
				b.addScope(nameTok.text, "function", nameTok.line, toks[closeBrace].line)
				parseCBlockRange(toks, braceStart+1, closeBrace, b, nameTok.text, "function", "", true)
				i = closeBrace + 1
				continue
			}
			// Initializer brace in a declaration: skip to matching brace and
			// keep scanning for ';'.
			closeBrace := matchIdxDelim(toks, braceStart, "{", "}")
			if closeBrace < 0 || closeBrace >= end {
				return
			}
			semi := closeBrace + 1
			paren, bracket = 0, 0
			for semi < end {
				tk := toks[semi]
				if tk.kind == 'p' {
					switch tk.text {
					case "(":
						paren++
					case ")":
						if paren > 0 {
							paren--
						}
					case "[":
						bracket++
					case "]":
						if bracket > 0 {
							bracket--
						}
					case ";":
						if paren == 0 && bracket == 0 {
							goto cStmtDone
						}
					}
				}
				semi++
			}
			return
		cStmtDone:
			parseCStatement(toks, i, semi, b, scopeName, scopeKind, containerKind, inFunc)
			i = semi + 1
			continue
		}
		// Statement ending with ';'.
		if semiEnd >= 0 {
			parseCStatement(toks, i, semiEnd, b, scopeName, scopeKind, containerKind, inFunc)
			i = semiEnd + 1
			continue
		}
		return
	}
}

func cFindContainerKeyword(stmt []idxToken, beforeBrace bool) (int, string) {
	depthParen, depthBracket := 0, 0
	for i := 0; i < len(stmt); i++ {
		t := stmt[i]
		if t.kind == 'p' {
			switch t.text {
			case "(":
				depthParen++
			case ")":
				if depthParen > 0 {
					depthParen--
				}
			case "[":
				depthBracket++
			case "]":
				if depthBracket > 0 {
					depthBracket--
				}
			}
			continue
		}
		if depthParen != 0 || depthBracket != 0 || t.kind != 'i' {
			continue
		}
		if t.text == "struct" || t.text == "union" || t.text == "enum" {
			// Ignore a struct used only as a type in a function signature or
			// initializer expression; require it near the statement start
			// (after qualifiers/typedef).
			ok := true
			for k := 0; k < i; k++ {
				pt := stmt[k]
				if pt.kind == 'i' {
					switch pt.text {
					case "typedef", "static", "extern", "const", "volatile", "__extension__", "inline":
					default:
						ok = false
					}
				} else if pt.kind == 'p' && (pt.text == "(" || pt.text == "=" || pt.text == ",") {
					ok = false
				}
				if !ok {
					break
				}
			}
			if ok {
				return i, t.text
			}
		}
	}
	return -1, ""
}

func parseCTrailingAfterContainer(toks []idxToken, start, end int, stmt []idxToken, b *idxBuild, scopeName, scopeKind, containerKind string) {
	// Detect typedef in the leading statement tokens.
	isTypedef := false
	for _, t := range stmt {
		if t.kind == 'i' && t.text == "typedef" {
			isTypedef = true
			break
		}
	}
	if isTypedef {
		// Alias is the last identifier before '[' / end.
		nameIdx := -1
		for k := start; k < end; k++ {
			if toks[k].kind == 'p' && (toks[k].text == "[" || toks[k].text == "=") {
				break
			}
			if toks[k].kind == 'i' && !cKeywordSet[toks[k].text] {
				nameIdx = k
			}
		}
		if nameIdx >= 0 {
			b.defs[nameIdx] = true
			b.addSymbolAt(toks[nameIdx], toks[nameIdx].text, "typedef", "definition", scopeName, scopeKind)
		}
		return
	}
	// Variable declarators following a struct/union/enum definition.
	segStart := start
	for k := start; k <= end; k++ {
		if k == end || (toks[k].kind == 'p' && toks[k].text == ",") {
			if k > segStart {
				cParseDeclaratorSegment(toks, segStart, k, b, scopeName, scopeKind, containerKind, false)
			}
			segStart = k + 1
		}
	}
}

func parseCStructBody(toks []idxToken, start, end int, b *idxBuild, structName, kind, outerScope, outerScopeKind string) {
	containerKind := kind
	scopeName := structName
	scopeKind := kind
	if scopeName == "" {
		scopeName = outerScope
		scopeKind = outerScopeKind
	}
	// Parse struct/union body line/statement-wise.
	i := start
	for i < end {
		if toks[i].kind == 'p' && toks[i].text == ";" {
			i++
			continue
		}
		j := i
		paren, bracket := 0, 0
		for j < end {
			t := toks[j]
			if t.kind == 'p' {
				switch t.text {
				case "(":
					paren++
				case ")":
					if paren > 0 {
						paren--
					}
				case "[":
					bracket++
				case "]":
					if bracket > 0 {
						bracket--
					}
				case ";":
					if paren == 0 && bracket == 0 {
						goto fieldSemi
					}
				case "{":
					if paren == 0 && bracket == 0 {
						// nested anonymous container: skip body
						close := matchIdxDelim(toks, j, "{", "}")
						if close < 0 || close >= end {
							return
						}
						j = close
					}
				}
			}
			j++
		}
		return
	fieldSemi:
		parseCFieldStatement(toks, i, j, b, scopeName, scopeKind, containerKind, outerScope, outerScopeKind)
		i = j + 1
	}
}

func parseCFieldStatement(toks []idxToken, start, end int, b *idxBuild, scopeName, scopeKind, containerKind, outerScope, outerScopeKind string) {
	// Nested named struct/union/enum inside struct: parse recursively.
	if kwIdx, kwText := cFindContainerKeyword(toks[start:end], false); kwIdx >= 0 {
		// Find brace in this range.
		braceIdx := -1
		for k := start; k < end; k++ {
			if toks[k].kind == 'p' && toks[k].text == "{" {
				braceIdx = k
				break
			}
		}
		if braceIdx >= 0 {
			name := ""
			nameIdx := -1
			if start+kwIdx+1 < braceIdx && toks[start+kwIdx+1].kind == 'i' && !cKeywordSet[toks[start+kwIdx+1].text] {
				nameIdx = start + kwIdx + 1
				name = toks[nameIdx].text
				b.defs[nameIdx] = true
				b.addSymbolAt(toks[nameIdx], name, kwText, "definition", scopeName, scopeKind)
			}
			closeBrace := matchIdxDelim(toks, braceIdx, "{", "}")
			if closeBrace >= 0 && closeBrace < end {
				if kwText == "enum" {
					parseCEnumBody(toks, braceIdx+1, closeBrace, b, name, scopeName, scopeKind)
				} else {
					parseCStructBody(toks, braceIdx+1, closeBrace, b, name, kwText, scopeName, scopeKind)
				}
			}
			return
		}
	}
	// Regular field declarators (split by top-level commas).
	segStart := start
	paren, bracket := 0, 0
	for k := start; k <= end; k++ {
		if k < end && toks[k].kind == 'p' {
			switch toks[k].text {
			case "(":
				paren++
			case ")":
				if paren > 0 {
					paren--
				}
			case "[":
				bracket++
			case "]":
				if bracket > 0 {
					bracket--
				}
			}
		}
		if k == end || (toks[k].kind == 'p' && toks[k].text == "," && paren == 0 && bracket == 0) {
			if k > segStart {
				cParseDeclaratorSegment(toks, segStart, k, b, scopeName, scopeKind, containerKind, false)
			}
			segStart = k + 1
		}
	}
}

func parseCEnumBody(toks []idxToken, start, end int, b *idxBuild, enumName, outerScope, outerScopeKind string) {
	scopeName := enumName
	scopeKind := "enum"
	if scopeName == "" {
		scopeName = outerScope
		scopeKind = outerScopeKind
	}
	expectName := true
	paren, bracket := 0, 0
	for i := start; i < end; i++ {
		t := toks[i]
		if t.kind == 'p' {
			switch t.text {
			case "(", "[":
				paren++
			case ")":
				if paren > 0 {
					paren--
				}
			case "]":
				if bracket > 0 {
					bracket--
				}
			case ",":
				if paren == 0 && bracket == 0 {
					expectName = true
				}
			case "=":
				if paren == 0 && bracket == 0 {
					expectName = false
				}
			}
			continue
		}
		if expectName && t.kind == 'i' && !cKeywordSet[t.text] && paren == 0 {
			b.defs[i] = true
			b.addSymbolAt(t, t.text, "constant", "definition", scopeName, scopeKind)
			expectName = false
		}
	}
}

func parseCStatement(toks []idxToken, start, end int, b *idxBuild, scopeName, scopeKind, containerKind string, inFunc bool) {
	if start >= end {
		return
	}
	stmt := toks[start:end]
	// typedef
	hasTypedef := false
	hasExtern := false
	hasStatic := false
	for _, t := range stmt {
		if t.kind == 'i' {
			switch t.text {
			case "typedef":
				hasTypedef = true
			case "extern":
				hasExtern = true
			case "static":
				hasStatic = true
			}
		}
	}
	_ = hasStatic
	if hasTypedef {
		nameIdx := -1
		for k := 0; k < len(stmt); k++ {
			if stmt[k].kind == 'p' && (stmt[k].text == "[" || stmt[k].text == "=") {
				break
			}
			if stmt[k].kind == 'i' && !cKeywordSet[stmt[k].text] {
				nameIdx = k
			}
		}
		if nameIdx >= 0 {
			b.defs[start+nameIdx] = true
			b.addSymbolAt(stmt[nameIdx], stmt[nameIdx].text, "typedef", "definition", scopeName, scopeKind)
		}
		return
	}
	// Struct/union/enum forward declaration e.g. "struct Foo;".
	if kwIdx, kwText := cFindContainerKeyword(stmt, false); kwIdx >= 0 {
		braceIdx := -1
		for k := range stmt {
			if stmt[k].kind == 'p' && stmt[k].text == "{" {
				braceIdx = k
				break
			}
		}
		if braceIdx < 0 {
			// Bare forward declaration if no declarators after type name.
			if kwIdx+1 < len(stmt) && stmt[kwIdx+1].kind == 'i' && !cKeywordSet[stmt[kwIdx+1].text] &&
				kwIdx+2 == len(stmt) {
				b.defs[start+kwIdx+1] = true
				b.addSymbolAt(stmt[kwIdx+1], stmt[kwIdx+1].text, kwText, "declaration", scopeName, scopeKind)
				return
			}
			// Otherwise fall through to variable declaration (struct Foo x;).
		}
	}
	// Function prototype (file scope only; function calls in bodies are not
	// declarations).
	if nameIdx, openIdx, closeIdx, ok := cFindFunctionHeader(stmt); ok && !inFunc {
		// Reject if statement has '=' before '(' (function pointer variable).
		hasEqBefore := false
		for k := 0; k < openIdx; k++ {
			if stmt[k].kind == 'p' && stmt[k].text == "=" {
				hasEqBefore = true
				break
			}
		}
		if !hasEqBefore {
			nameTok := stmt[nameIdx]
			b.defs[start+nameIdx] = true
			b.addSymbolAt(nameTok, nameTok.text, "function", "declaration", scopeName, scopeKind)
			cParseParams(toks, start+openIdx+1, start+closeIdx, b, nameTok.text, "declaration")
			_ = closeIdx
			return
		}
	}
	// Inside function or top-level variable declarations.
	if inFunc || containerKind != "" || true {
		if !inFunc && containerKind == "" && !cLooksLikeDeclaration(stmt) {
			return
		}
		if inFunc && !cLooksLikeDeclaration(stmt) {
			return
		}
		// Split declarators by top-level commas.
		segStart := start
		paren, bracket, brace := 0, 0, 0
		for k := start; k <= end; k++ {
			if k < end && toks[k].kind == 'p' {
				switch toks[k].text {
				case "(":
					paren++
				case ")":
					if paren > 0 {
						paren--
					}
				case "[":
					bracket++
				case "]":
					if bracket > 0 {
						bracket--
					}
				case "{":
					brace++
				case "}":
					if brace > 0 {
						brace--
					}
				}
			}
			if k == end || (toks[k].kind == 'p' && toks[k].text == "," && paren == 0 && bracket == 0 && brace == 0) {
				if k > segStart {
					role := "definition"
					kind := "variable"
					if containerKind != "" {
						kind = "field"
					}
					if hasExtern {
						role = "declaration"
					}
					cParseDeclaratorSegment(toks, segStart, k, b, scopeName, scopeKind, containerKind, false)
					_ = role
					_ = kind
				}
				segStart = k + 1
			}
		}
	}
}

func cLooksLikeDeclaration(stmt []idxToken) bool {
	if len(stmt) == 0 {
		return false
	}
	first := stmt[0]
	if first.kind == 'i' {
		if cKeywordSet[first.text] {
			if cTypeStart[first.text] {
				return true
			}
			return false
		}
		// Custom type name followed by identifier / pointer declarator.
		if len(stmt) >= 2 {
			n := stmt[1]
			if n.kind == 'i' && !cKeywordSet[n.text] {
				return true
			}
			if n.kind == 'p' && n.text == "*" && len(stmt) >= 3 && stmt[2].kind == 'i' {
				return true
			}
			if n.kind == 'p' && n.text == "(" && len(stmt) >= 4 && stmt[2].kind == 'p' && stmt[2].text == "*" {
				return true
			}
		}
		return false
	}
	if first.kind == 'p' && first.text == "*" && len(stmt) >= 2 && stmt[1].kind == 'i' {
		return true
	}
	return false
}

// cParseDeclaratorSegment parses one comma segment of a declaration and adds
// symbol(s) for its declarator name.
func cParseDeclaratorSegment(toks []idxToken, start, end int, b *idxBuild, scopeName, scopeKind, containerKind string, prototype bool) {
	if start >= end {
		return
	}
	// Cut at top-level '=' (initializer), ':' bitfield.
	stop := end
	paren, bracket := 0, 0
	for k := start; k < end; k++ {
		t := toks[k]
		if t.kind != 'p' {
			continue
		}
		switch t.text {
		case "(":
			paren++
		case ")":
			if paren > 0 {
				paren--
			}
		case "[":
			bracket++
		case "]":
			if bracket > 0 {
				bracket--
			}
		case "=", ":":
			if paren == 0 && bracket == 0 {
				stop = k
				goto segmentScan
			}
		}
	}
segmentScan:
	// Find declarator name. Prefer identifier inside a '(*name)' pointer
	// declarator; otherwise the last eligible identifier before '['.
	nameIdx := -1
	// Function pointer: '(' '*' ... ident ')'
	if paren > 0 || true {
		for k := start; k+2 < stop; k++ {
			if toks[k].kind == 'p' && toks[k].text == "(" && toks[k+1].kind == 'p' && toks[k+1].text == "*" {
				depth := 1
				for m := k + 2; m < stop; m++ {
					if toks[m].kind == 'p' && toks[m].text == "(" {
						depth++
					} else if toks[m].kind == 'p' && toks[m].text == ")" {
						depth--
						if depth == 0 {
							break
						}
					} else if toks[m].kind == 'i' && !cKeywordSet[toks[m].text] {
						nameIdx = m
					}
				}
				if nameIdx >= 0 {
					break
				}
			}
		}
	}
	if nameIdx < 0 {
		for k := start; k < stop; k++ {
			if toks[k].kind == 'p' && toks[k].text == "[" {
				break
			}
			// Skip identifiers inside parameter lists of function pointer types.
			if toks[k].kind == 'i' && !cKeywordSet[toks[k].text] {
				// Skip type name right after struct/union/enum keyword.
				if k > start && toks[k-1].kind == 'i' && (toks[k-1].text == "struct" || toks[k-1].text == "union" || toks[k-1].text == "enum") {
					continue
				}
				// Skip identifiers inside parens that are parameter declarations.
				if k > start && toks[k-1].kind == 'p' && (toks[k-1].text == "(" || toks[k-1].text == ",") {
					// Could be function declarator parameter; skip if preceded by '(' that is function params.
					continue
				}
				nameIdx = k
			}
		}
	}
	if nameIdx >= start && nameIdx < stop {
		// Must be a plain declarator, not a type keyword.
		n := toks[nameIdx]
		if n.kind != 'i' || cKeywordSet[n.text] {
			return
		}
		// Skip when this looks like a function call statement rather than declaration.
		if nameIdx > start {
			// If immediately followed by '(' at top-level, this is a function
			// pointer or function declaration handled elsewhere; still accept.
		}
		kind := "variable"
		role := "definition"
		if containerKind == "struct" || containerKind == "union" {
			kind = "field"
		}
		hasExtern := false
		for k := start; k < nameIdx; k++ {
			if toks[k].kind == 'i' && toks[k].text == "extern" {
				hasExtern = true
			}
			if toks[k].kind == 'i' && toks[k].text == "const" {
				// const top-level variable may be constant
			}
		}
		if hasExtern || prototype {
			role = "declaration"
		}
		// A bare header-level `int x;` is a tentative definition in C; keep
		// definition role. Function pointers with no initializer are still
		// definitions of the variable.
		b.defs[nameIdx] = true
		b.addSymbolAt(n, n.text, kind, role, scopeName, scopeKind)
	}
}

func cFindFunctionHeader(stmt []idxToken) (nameIdx, openIdx, closeIdx int, ok bool) {
	paren, bracket := 0, 0
	for i := 0; i < len(stmt); i++ {
		t := stmt[i]
		if t.kind == 'p' {
			switch t.text {
			case "[":
				bracket++
			case "]":
				if bracket > 0 {
					bracket--
				}
			case "=":
				// Do not treat '=' expression calls as headers.
			}
			if t.text == "(" && paren == 0 && bracket == 0 {
				// Name must be the immediately preceding identifier and not a
				// keyword/attribute.
				if i == 0 || i == 1 {
					paren++
					continue
				}
				prev := stmt[i-1]
				if prev.kind != 'i' || cKeywordSet[prev.text] || strings.HasPrefix(prev.text, "__") {
					// Still may be a parenthesized declarator '(name)'.
					paren++
					continue
				}
				// Reject obvious calls preceded by operators/keywords.
				if i >= 2 {
					pp := stmt[i-2]
					if pp.kind == 'p' && (pp.text == "." || pp.text == "->" || pp.text == "=" || pp.text == "," || pp.text == "return") {
						paren++
						continue
					}
					if pp.kind == 'i' && (pp.text == "return") {
						paren++
						continue
					}
				}
				close := matchIdxDelim(stmt, i, "(", ")")
				if close < 0 {
					return 0, 0, 0, false
				}
				// After ')' allow qualifiers/attributes before end of statement
				// (definition stmt ends right before '{'; declaration at ';').
				after := close + 1
				valid := true
				for after < len(stmt) {
					at := stmt[after]
					if at.kind == 'i' && (at.text == "const" || at.text == "volatile" || at.text == "noexcept" || at.text == "override" || at.text == "__attribute__" || at.text == "__attribute") {
						after++
						if after < len(stmt) && stmt[after].kind == 'p' && stmt[after].text == "(" {
							c2 := matchIdxDelim(stmt, after, "(", ")")
							if c2 < 0 {
								valid = false
								break
							}
							after = c2 + 1
						}
						continue
					}
					if at.kind == 'p' && at.text == "(" {
						c2 := matchIdxDelim(stmt, after, "(", ")")
						if c2 < 0 {
							valid = false
							break
						}
						after = c2 + 1
						continue
					}
					valid = false
					break
				}
				if valid && after == len(stmt) {
					return i - 1, i, close, true
				}
				return 0, 0, 0, false
			}
			if t.text == "(" {
				paren++
			} else if t.text == ")" {
				if paren > 0 {
					paren--
				}
			}
		}
	}
	return 0, 0, 0, false
}

func stripCAttributes(stmt []idxToken) []idxToken { return stmt }

func cParseParams(toks []idxToken, start, end int, b *idxBuild, funcName, role string) {
	if start >= end {
		return
	}
	// Split top-level commas.
	segStart := start
	paren, bracket := 0, 0
	for k := start; k <= end; k++ {
		if k < end && toks[k].kind == 'p' {
			switch toks[k].text {
			case "(":
				paren++
			case ")":
				if paren > 0 {
					paren--
				}
			case "[":
				bracket++
			case "]":
				if bracket > 0 {
					bracket--
				}
			}
		}
		if k == end || (toks[k].kind == 'p' && toks[k].text == "," && paren == 0 && bracket == 0) {
			if k > segStart {
				cParseParamSegment(toks, segStart, k, b, funcName, role)
			}
			segStart = k + 1
		}
	}
}

func cParseParamSegment(toks []idxToken, start, end int, b *idxBuild, funcName, role string) {
	// '...' or 'void' only.
	if end-start == 1 && toks[start].kind == 'p' && toks[start].text == "..." {
		return
	}
	nameIdx := -1
	for k := start; k < end; k++ {
		t := toks[k]
		if t.kind == 'i' && !cKeywordSet[t.text] {
			if k > start && toks[k-1].kind == 'i' && (toks[k-1].text == "struct" || toks[k-1].text == "union" || toks[k-1].text == "enum") {
				continue
			}
			if k > start && toks[k-1].kind == 'p' && toks[k-1].text == "*" {
				nameIdx = k
			} else if nameIdx < 0 || k == end-1 {
				// Prefer last identifier before '[' etc.
				nameIdx = k
			} else {
				// Type name followed by declarator name.
				nameIdx = k
			}
		}
	}
	if nameIdx < 0 {
		return
	}
	nameTok := toks[nameIdx]
	if cKeywordSet[nameTok.text] {
		return
	}
	// Heuristic: single identifier parameter 'int x' -> x. Unnamed single type
	// token is keyword (skipped). Custom type 'Foo' only would wrongly create
	// symbol; require at least 2 identifiers or pointer/declarator.
	if end-start < 2 && !(nameIdx > start && toks[nameIdx-1].kind == 'p' && toks[nameIdx-1].text == "*") {
		return
	}
	b.defs[nameIdx] = true
	b.addSymbolAt(nameTok, nameTok.text, "parameter", role, funcName, "function")
}

func parseCForHeader(toks []idxToken, start, end int, b *idxBuild, scopeName, scopeKind string) {
	// Parse declarations in for(init; cond; step): up to first ';'.
	semi := -1
	paren := 0
	for k := start; k < end; k++ {
		if toks[k].kind == 'p' && toks[k].text == "(" {
			paren++
		} else if toks[k].kind == 'p' && toks[k].text == ")" && paren > 0 {
			paren--
		} else if toks[k].kind == 'p' && toks[k].text == ";" && paren == 0 {
			semi = k
			break
		}
	}
	if semi <= start {
		return
	}
	stmt := toks[start:semi]
	if cLooksLikeDeclaration(stmt) {
		parseCStatement(toks, start, semi, b, scopeName, scopeKind, "", true)
	}
}
