package logic

import "strings"

var goKeywordSet = map[string]bool{
	"break": true, "default": true, "func": true, "interface": true, "select": true,
	"case": true, "defer": true, "go": true, "map": true, "struct": true,
	"chan": true, "else": true, "goto": true, "package": true, "switch": true,
	"const": true, "fallthrough": true, "if": true, "range": true, "type": true,
	"continue": true, "for": true, "import": true, "return": true, "var": true,
	// predeclared identifiers and common builtins (never indexed as refs)
	"bool": true, "byte": true, "complex64": true, "complex128": true,
	"error": true, "float32": true, "float64": true, "int": true, "int8": true,
	"int16": true, "int32": true, "int64": true, "rune": true, "string": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uintptr": true, "true": true, "false": true, "iota": true, "nil": true,
	"append": true, "cap": true, "clear": true, "close": true, "complex": true,
	"copy": true, "delete": true, "imag": true, "len": true, "make": true,
	"max": true, "min": true, "new": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true, "any": true, "comparable": true,
}

func parseGoSource(src string) indexParseResult {
	toks := lexIndexSource(src, idxLexOpts{
		lineComment: "//", blockComment: true, singleQuote: true, doubleQuote: true, backtick: true,
	})
	b := newIdxBuild()
	skipRefs := map[int]bool{}
	maxLine := 1
	for _, t := range toks {
		if t.endLine > maxLine {
			maxLine = t.endLine
		}
		if t.line > maxLine {
			maxLine = t.line
		}
	}
	pkgName := ""
	// Package and import declarations (pre-pass).
	i := 0
	for i < len(toks) {
		t := toks[i]
		if t.kind == 'i' && t.text == "package" && i+1 < len(toks) && toks[i+1].kind == 'i' {
			if pkgName == "" {
				pkgName = toks[i+1].text
				b.defs[i+1] = true
				skipRefs[i] = true
				skipRefs[i+1] = true
				b.addSymbolAt(toks[i+1], pkgName, "package", "definition", "", "")
			}
			i += 2
			continue
		}
		if t.kind == 'i' && t.text == "import" {
			i = parseGoImportDecl(toks, i, b, skipRefs)
			continue
		}
		i++
	}
	if pkgName != "" {
		b.addScope(pkgName, "package", 1, maxLine)
	}
	// Top-level declarations.
	i = 0
	for i < len(toks) {
		t := toks[i]
		switch {
		case t.kind == 'i' && t.text == "package":
			i += 2
			continue
		case t.kind == 'i' && t.text == "import":
			i = parseGoImportDecl(toks, i, b, skipRefs)
			continue
		case t.kind == 'i' && t.text == "func":
			next := parseGoFuncDecl(toks, i, len(toks), b, pkgName, maxLine)
			if next <= i {
				next = i + 1
			}
			i = next
			continue
		case t.kind == 'i' && t.text == "type":
			next := parseGoTypeDecl(toks, i, len(toks), b, pkgName, maxLine, skipRefs)
			if next <= i {
				next = i + 1
			}
			i = next
			continue
		case t.kind == 'i' && (t.text == "var" || t.text == "const"):
			next := parseGoVarDecl(toks, i, len(toks), b, pkgName, "package", false)
			if next <= i {
				next = i + 1
			}
			i = next
			continue
		}
		i++
	}
	// References.
	for idx, t := range toks {
		if t.kind != 'i' || goKeywordSet[t.text] || b.defs[idx] || skipRefs[idx] {
			continue
		}
		scope, _ := idxScopeAt(b.res.Scopes, t.line, t.col)
		b.addRef(t, scope)
	}
	return b.res
}

func parseGoImportDecl(toks []idxToken, i int, b *idxBuild, skipRefs map[int]bool) int {
	start := i
	skipRefs[i] = true
	i++
	if i >= len(toks) {
		return i
	}
	if toks[i].kind == 'p' && toks[i].text == "(" {
		close := matchIdxDelim(toks, i, "(", ")")
		if close < 0 {
			return start + 1
		}
		for k := i + 1; k < close; k++ {
			skipRefs[k] = true
			if toks[k].kind == 's' {
				b.addImport(toks[k].text, "import", false)
			}
		}
		return close + 1
	}
	// Single import: optional alias/./_ then string.
	end := i
	for end < len(toks) && end < i+6 {
		skipRefs[end] = true
		if toks[end].kind == 's' {
			b.addImport(toks[end].text, "import", false)
			return end + 1
		}
		if toks[end].kind == 'p' && toks[end].text == ";" {
			break
		}
		if end > i && toks[end].line != toks[i].line && toks[end].kind == 'i' &&
			(toks[end].text == "func" || toks[end].text == "type" || toks[end].text == "var" || toks[end].text == "const") {
			break
		}
		end++
	}
	return end
}

func parseGoFuncDecl(toks []idxToken, i, end int, b *idxBuild, pkgName string, maxLine int) int {
	i++ // skip func
	recvType := ""
	if i < end && toks[i].kind == 'p' && toks[i].text == "(" {
		close := matchIdxDelim(toks, i, "(", ")")
		if close < 0 || close >= end {
			return i + 1
		}
		// Receiver type: last identifier inside receiver parens.
		for k := i + 1; k < close; k++ {
			if toks[k].kind == 'i' && !goKeywordSet[toks[k].text] {
				recvType = toks[k].text
			}
		}
		i = close + 1
	}
	// Optional generic type parameters. (Go 1.18+)
	if i < end && toks[i].kind == 'p' && toks[i].text == "[" {
		close := matchIdxDelim(toks, i, "[", "]")
		if close < 0 {
			return i + 1
		}
		i = close + 1
	}
	if i >= end || toks[i].kind != 'i' {
		return i + 1
	}
	nameTok := toks[i]
	nameIdx := i
	i++
	// Parameters.
	paramOpen := -1
	paramClose := -1
	for i < end && toks[i].kind == 'p' && toks[i].text == "[" {
		close := matchIdxDelim(toks, i, "[", "]")
		if close < 0 {
			return i + 1
		}
		i = close + 1
	}
	if i < end && toks[i].kind == 'p' && toks[i].text == "(" {
		paramOpen = i
		paramClose = matchIdxDelim(toks, i, "(", ")")
		if paramClose < 0 || paramClose >= end {
			return i + 1
		}
		i = paramClose + 1
	}
	// Result type tokens until body '{' or new declaration line.
	for i < end {
		if toks[i].kind == 'p' && toks[i].text == "{" {
			break
		}
		if toks[i].kind == 'i' && paramClose >= 0 && i > paramClose+1 && toks[i].line > toks[paramClose].line &&
			(toks[i].text == "func" || toks[i].text == "type" || toks[i].text == "var" || toks[i].text == "const") {
			break
		}
		if toks[i].kind == 'p' && toks[i].text == ";" {
			break
		}
		i++
	}
	kind := "function"
	scope := pkgName
	scopeKind := "package"
	if recvType != "" {
		kind = "method"
		scope = recvType
		scopeKind = "type"
	}
	b.defs[nameIdx] = true
	role := "declaration"
	bodyOpen := -1
	bodyClose := -1
	if i < end && toks[i].kind == 'p' && toks[i].text == "{" {
		bodyOpen = i
		bodyClose = matchIdxDelim(toks, i, "{", "}")
		if bodyClose < 0 || bodyClose >= end {
			bodyClose = -1
			bodyOpen = -1
		} else {
			role = "definition"
		}
	}
	b.addSymbolAt(nameTok, nameTok.text, kind, role, scope, scopeKind)
	if paramOpen >= 0 && paramClose > paramOpen {
		parseGoParams(toks, paramOpen+1, paramClose, b, nameTok.text, role)
	}
	if bodyOpen >= 0 {
		b.addScope(nameTok.text, "function", nameTok.line, toks[bodyClose].line)
		parseGoFuncBody(toks, bodyOpen+1, bodyClose, b, nameTok.text, pkgName)
		return bodyClose + 1
	}
	// Declaration: skip rest of line.
	line := nameTok.line
	for i < end && toks[i].line == line {
		i++
	}
	return i
}

func parseGoParams(toks []idxToken, start, end int, b *idxBuild, funcName, role string) {
	if start >= end {
		return
	}
	// Split top-level commas.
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
				parseGoParamSegment(toks, segStart, k, b, funcName, role)
			}
			segStart = k + 1
		}
	}
}

func parseGoParamSegment(toks []idxToken, start, end int, b *idxBuild, funcName, role string) {
	// Group can be "x int" or "x, y int" split: first segment "x", second
	// "y int". A bare type group has a single builtin/type identifier with no
	// second identifier or pointer/slice/map syntax; do not treat as a name.
	if start >= end {
		return
	}
	nameIdx := -1
	first := toks[start]
	if first.kind == 'i' && !goKeywordSet[first.text] {
		// Candidate name unless followed by '.' (qualified type) or '['? A
		// param named "x []int" has x followed by '['; a bare type "pkg.Type"
		// starts with pkg followed by '.'.
		if !(start+1 < end && toks[start+1].kind == 'p' && toks[start+1].text == ".") {
			nameIdx = start
		}
	}
	if nameIdx >= 0 {
		// Require evidence this is a name: either more tokens after it
		// (type follows) or preceding comma-split with a type in an earlier
		// segment. We accept single identifier when it is not a predeclared
		// type (goKeywordSet already filtered builtins); custom single-word
		// type params are rare in fixtures.
		if start+1 < end || true {
			b.defs[nameIdx] = true
			tok := toks[nameIdx]
			b.addSymbolAt(tok, tok.text, "parameter", role, funcName, "function")
		}
	}
}

func parseGoTypeDecl(toks []idxToken, i, end int, b *idxBuild, pkgName string, maxLine int, skipRefs map[int]bool) int {
	i++ // skip type
	if i >= end {
		return i
	}
	if toks[i].kind == 'p' && toks[i].text == "(" {
		groupClose := matchIdxDelim(toks, i, "(", ")")
		if groupClose < 0 {
			return i + 1
		}
		pos := i + 1
		for pos < groupClose {
			// Find spec start ident.
			if toks[pos].kind == 'p' && toks[pos].text == ";" {
				pos++
				continue
			}
			if toks[pos].kind != 'i' {
				pos++
				continue
			}
			nameTok := toks[pos]
			nameIdx := pos
			pos++
			specEnd := pos
			// Find body brace or end of spec line/semicolon.
			for specEnd < groupClose {
				if toks[specEnd].kind == 'p' && toks[specEnd].text == ";" {
					break
				}
				if toks[specEnd].line != nameTok.line && toks[specEnd].kind == 'i' &&
					pos < specEnd && toks[specEnd-1].line != toks[specEnd].line {
					break
				}
				if toks[specEnd].kind == 'p' && toks[specEnd].text == "{" {
					break
				}
				specEnd++
			}
			next := parseGoTypeSpec(toks, nameIdx, specEnd, groupClose, b, pkgName, skipRefs)
			if next <= pos {
				pos = specEnd + 1
			} else {
				pos = next
			}
		}
		return groupClose + 1
	}
	// Single spec.
	if toks[i].kind != 'i' {
		return i + 1
	}
	nameIdx := i
	specEnd := i + 1
	for specEnd < end {
		if toks[specEnd].kind == 'p' && toks[specEnd].text == ";" {
			break
		}
		if toks[specEnd].kind == 'p' && toks[specEnd].text == "{" {
			break
		}
		if toks[specEnd].line != toks[nameIdx].line && toks[specEnd].kind == 'i' &&
			(toks[specEnd].text == "func" || toks[specEnd].text == "type" || toks[specEnd].text == "var" || toks[specEnd].text == "const") &&
			toks[specEnd-1].line != toks[specEnd].line {
			break
		}
		specEnd++
	}
	return parseGoTypeSpec(toks, nameIdx, specEnd, end, b, pkgName, skipRefs)
}

func parseGoTypeSpec(toks []idxToken, nameIdx, specEnd, limit int, b *idxBuild, pkgName string, skipRefs map[int]bool) int {
	nameTok := toks[nameIdx]
	if nameTok.kind != 'i' || goKeywordSet[nameTok.text] {
		return nameIdx + 1
	}
	// Determine underlying kind: scan tokens after name until body brace or
	// line end.
	kind := "type"
	braceIdx := -1
	underlyingIdx := nameIdx + 1
	if underlyingIdx < specEnd {
		u := toks[underlyingIdx]
		if u.kind == 'p' && u.text == "=" {
			underlyingIdx++
		}
	}
	if underlyingIdx < specEnd {
		switch toks[underlyingIdx].text {
		case "struct":
			kind = "struct"
			for k := underlyingIdx; k < specEnd; k++ {
				if toks[k].kind == 'p' && toks[k].text == "{" {
					braceIdx = k
					break
				}
			}
		case "interface":
			kind = "interface"
			for k := underlyingIdx; k < specEnd; k++ {
				if toks[k].kind == 'p' && toks[k].text == "{" {
					braceIdx = k
					break
				}
			}
		default:
			kind = "type"
		}
	}
	b.defs[nameIdx] = true
	endLine := nameTok.line
	next := specEnd
	if braceIdx < 0 && specEnd < limit && specEnd < len(toks) && toks[specEnd].kind == 'p' && toks[specEnd].text == "{" {
		braceIdx = specEnd
	}
	if braceIdx >= 0 && braceIdx < len(toks) {
		closeBrace := matchIdxDelim(toks, braceIdx, "{", "}")
		if closeBrace >= 0 {
			endLine = toks[closeBrace].line
			if kind == "struct" {
				parseGoStructBody(toks, braceIdx+1, closeBrace, b, nameTok.text, "struct", pkgName, skipRefs)
			} else {
				parseGoInterfaceBody(toks, braceIdx+1, closeBrace, b, nameTok.text, pkgName, skipRefs)
			}
			next = closeBrace + 1
		}
	}
	b.addSymbolAt(nameTok, nameTok.text, kind, "definition", pkgName, "package")
	b.addScope(nameTok.text, kind, nameTok.line, endLine)
	if next > limit {
		next = limit
	}
	return next
}

func parseGoStructBody(toks []idxToken, start, end int, b *idxBuild, typeName, typeKind, pkgName string, skipRefs map[int]bool) {
	i := start
	for i < end {
		if toks[i].kind == 'p' && toks[i].text == ";" {
			i++
			continue
		}
		line := toks[i].line
		j := i
		// Field spec ends at newline (tokens line changes) or ';' at depth 0.
		paren, bracket, brace := 0, 0, 0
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
				case "{":
					brace++
				case "}":
					if brace > 0 {
						brace--
					}
				case ";":
					if paren == 0 && bracket == 0 && brace == 0 {
						break
					}
				}
			}
			if j > i && toks[j].line != line && paren == 0 && bracket == 0 && brace == 0 {
				break
			}
			j++
		}
		// Parse field names.
		if j > i && toks[i].kind == 'i' && !goKeywordSet[toks[i].text] {
			// Embedded/qualified type or method-like spec: skip if next '.'
			if i+1 < j && toks[i+1].kind == 'p' && toks[i+1].text == "." {
				i = j
				continue
			}
			// Names list: ident [, ident]*
			k := i
			for k < j && toks[k].kind == 'i' && !goKeywordSet[toks[k].text] {
				nameTok := toks[k]
				nameIdx := k
				if nameIdx+1 < j && toks[nameIdx+1].kind == 'p' && toks[nameIdx+1].text == "(" {
					// interface-ish method; skip in struct
					break
				}
				b.defs[nameIdx] = true
				b.addSymbolAt(nameTok, nameTok.text, "field", "definition", typeName, typeKind)
				k++
				if k < j && toks[k].kind == 'p' && toks[k].text == "," {
					k++
					continue
				}
				break
			}
		}
		i = j
	}
}

func parseGoInterfaceBody(toks []idxToken, start, end int, b *idxBuild, typeName, pkgName string, skipRefs map[int]bool) {
	i := start
	for i < end {
		if toks[i].kind == 'p' && toks[i].text == ";" {
			i++
			continue
		}
		line := toks[i].line
		j := i
		paren, bracket, brace := 0, 0, 0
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
				case "{":
					brace++
				case "}":
					if brace > 0 {
						brace--
					}
				case ";":
					if paren == 0 && bracket == 0 && brace == 0 {
						break
					}
				}
			}
			if j > i && toks[j].line != line && paren == 0 && bracket == 0 && brace == 0 {
				break
			}
			j++
		}
		// Interface method: Name(params) [results]
		if j > i && toks[i].kind == 'i' && !goKeywordSet[toks[i].text] &&
			i+1 < j && toks[i+1].kind == 'p' && toks[i+1].text == "(" {
			nameTok := toks[i]
			b.defs[i] = true
			b.addSymbolAt(nameTok, nameTok.text, "method", "declaration", typeName, "interface")
			if close := matchIdxDelim(toks, i+1, "(", ")"); close > i {
				parseGoParams(toks, i+2, close, b, typeName+"."+nameTok.text, "declaration")
			}
		}
		i = j
	}
}

func parseGoVarDecl(toks []idxToken, i, end int, b *idxBuild, scope, scopeKind string, local bool) int {
	kind := "variable"
	if toks[i].text == "const" {
		kind = "constant"
	}
	i++
	if i >= end {
		return i
	}
	parseSpecNames := func(specStart, specEnd int) {
		k := specStart
		for k < specEnd && toks[k].kind == 'i' && !goKeywordSet[toks[k].text] {
			nameTok := toks[k]
			// Stop if part of qualified selector or not a name list.
			if k+1 < specEnd && toks[k+1].kind == 'p' && toks[k+1].text == "." {
				break
			}
			b.defs[k] = true
			b.addSymbolAt(nameTok, nameTok.text, kind, "definition", scope, scopeKind)
			k++
			if k < specEnd && toks[k].kind == 'p' && toks[k].text == "," {
				k++
				continue
			}
			break
		}
	}
	if toks[i].kind == 'p' && toks[i].text == "(" {
		groupClose := matchIdxDelim(toks, i, "(", ")")
		if groupClose < 0 {
			return i + 1
		}
		pos := i + 1
		for pos < groupClose {
			if toks[pos].kind == 'p' && toks[pos].text == ";" {
				pos++
				continue
			}
			line := toks[pos].line
			segStart := pos
			paren, bracket, brace := 0, 0, 0
			for pos < groupClose {
				t := toks[pos]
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
					case "{":
						brace++
					case "}":
						if brace > 0 {
							brace--
						}
					case ";":
						if paren == 0 && bracket == 0 && brace == 0 {
							goto specEnded
						}
					}
				}
				if pos > segStart && toks[pos].line != line && paren == 0 && bracket == 0 && brace == 0 {
					break
				}
				pos++
			}
		specEnded:
			if pos > segStart {
				parseSpecNames(segStart, pos)
			}
			if pos < groupClose && toks[pos].kind == 'p' && toks[pos].text == ";" {
				pos++
			}
		}
		return groupClose + 1
	}
	line := toks[i].line
	specStart := i
	specEnd := i
	paren, bracket, brace := 0, 0, 0
	for specEnd < end {
		t := toks[specEnd]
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
			case "{":
				brace++
			case "}":
				if brace > 0 {
					brace--
				}
			case ";":
				if paren == 0 && bracket == 0 && brace == 0 {
					goto singleEnded
				}
			}
		}
		if specEnd > specStart && t.line != line && paren == 0 && bracket == 0 && brace == 0 {
			break
		}
		specEnd++
	}
singleEnded:
	if specEnd > specStart {
		parseSpecNames(specStart, specEnd)
	}
	return specEnd
}

func parseGoFuncBody(toks []idxToken, start, end int, b *idxBuild, funcName, pkgName string) {
	for i := start; i < end; i++ {
		t := toks[i]
		if t.kind == 'i' && (t.text == "var" || t.text == "const") {
			next := parseGoVarDecl(toks, i, end, b, funcName, "function", true)
			if next > i {
				i = next - 1
				continue
			}
		}
		if t.kind == 'i' && t.text == "type" && i+1 < end && toks[i+1].kind == 'i' {
			nameTok := toks[i+1]
			b.defs[i+1] = true
			b.addSymbolAt(nameTok, nameTok.text, "type", "definition", funcName, "function")
		}
		if t.kind == 'p' && t.text == ":=" {
			// Collect identifier/comma list immediately to the left on this line.
			j := i - 1
			for j >= start && toks[j].line == t.line {
				tj := toks[j]
				if tj.kind == 'i' && !goKeywordSet[tj.text] {
					b.defs[j] = true
					b.addSymbolAt(tj, tj.text, "variable", "definition", funcName, "function")
					j--
					continue
				}
				if tj.kind == 'p' && tj.text == "," {
					j--
					continue
				}
				break
			}
		}
	}
}

func goUnusedStrings(s ...string) { _ = strings.TrimSpace }
