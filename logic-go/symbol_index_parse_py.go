package logic

import "strings"

var pythonKeywordSet = map[string]bool{
	"False": true, "None": true, "True": true, "and": true, "as": true,
	"assert": true, "async": true, "await": true, "break": true, "class": true,
	"continue": true, "def": true, "del": true, "elif": true, "else": true,
	"except": true, "finally": true, "for": true, "from": true, "global": true,
	"if": true, "import": true, "in": true, "is": true, "lambda": true,
	"nonlocal": true, "not": true, "or": true, "pass": true, "raise": true,
	"return": true, "try": true, "while": true, "with": true, "yield": true,
	// common builtins excluded from reference occurrence indexing
	"abs": true, "all": true, "any": true, "bool": true, "bytes": true,
	"callable": true, "chr": true, "classmethod": true, "dict": true,
	"dir": true, "divmod": true, "enumerate": true, "eval": true, "exec": true,
	"filter": true, "float": true, "format": true, "frozenset": true,
	"getattr": true, "globals": true, "hasattr": true, "hash": true,
	"id": true, "input": true, "int": true, "isinstance": true, "issubclass": true,
	"iter": true, "len": true, "list": true, "locals": true, "map": true,
	"max": true, "min": true, "next": true, "object": true, "open": true,
	"ord": true, "pow": true, "print": true, "property": true, "range": true,
	"repr": true, "reversed": true, "round": true, "set": true, "setattr": true,
	"slice": true, "sorted": true, "staticmethod": true, "str": true,
	"sum": true, "super": true, "tuple": true, "type": true, "vars": true,
	"zip": true, "self": true, "cls": true, "__name__": true,
	"Exception": true, "ValueError": true, "TypeError": true, "KeyError": true,
}

type pyLine struct {
	line  int
	start int
	end   int
	first idxToken
}

func parsePythonSource(src string) indexParseResult {
	toks := lexIndexSource(src, idxLexOpts{
		lineComment: "#", singleQuote: true, doubleQuote: true, pyTriple: true,
	})
	b := newIdxBuild()
	skipRefs := map[int]bool{}
	maxLine := 1
	lines := make([]pyLine, 0, len(toks)/4+4)
	lineIdx := map[int]int{}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.line > maxLine {
			maxLine = t.line
		}
		if t.endLine > maxLine {
			maxLine = t.endLine
		}
		if idx, ok := lineIdx[t.line]; ok {
			lines[idx].end = i + 1
		} else {
			lineIdx[t.line] = len(lines)
			lines = append(lines, pyLine{line: t.line, start: i, end: i + 1, first: t})
		}
	}
	type pyFrame struct {
		indent     int
		name       string
		kind       string
		scopeIndex int
		startLine  int
	}
	var stack []pyFrame
	closeFrame := func(endLine int) {
		if len(stack) == 0 {
			return
		}
		fr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if fr.scopeIndex > 0 && fr.scopeIndex <= len(b.res.Scopes) {
			idx := fr.scopeIndex - 1
			if endLine >= b.res.Scopes[idx].StartLine {
				b.res.Scopes[idx].EndLine = endLine
			}
		}
	}
	currentScope := func() (string, string) {
		if len(stack) == 0 {
			return "", ""
		}
		top := stack[len(stack)-1]
		return top.name, top.kind
	}
	addFrameScope := func(name, kind string, startLine int) int {
		before := len(b.res.Scopes)
		b.addScope(name, kind, startLine, maxLine)
		if len(b.res.Scopes) > before {
			return len(b.res.Scopes)
		}
		return 0
	}
	parsePyParams := func(openIdx, closeIdx int, funcName string) {
		if openIdx < 0 || closeIdx <= openIdx {
			return
		}
		segStart := openIdx + 1
		paren, bracket, brace := 0, 0, 0
		for k := openIdx + 1; k <= closeIdx; k++ {
			if k < closeIdx && toks[k].kind == 'p' {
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
			if k == closeIdx || (toks[k].kind == 'p' && toks[k].text == "," && paren == 0 && bracket == 0 && brace == 0) {
				if k > segStart {
					p := segStart
					// Skip '*' / '**' prefix.
					if toks[p].kind == 'p' && toks[p].text == "**" {
						p++
					} else if toks[p].kind == 'p' && toks[p].text == "*" {
						p++
					}
					if p < k && toks[p].kind == 'i' && !pythonKeywordSet[toks[p].text] {
						// Stop at '/' separator; group starting with '/' has no name.
						nameTok := toks[p]
						if nameTok.text != "/" && nameTok.text != "*" {
							b.defs[p] = true
							b.addSymbolAt(nameTok, nameTok.text, "parameter", "definition", funcName, "function")
						}
					}
				}
				segStart = k + 1
			}
		}
	}
	consumedLine := map[int]bool{}
	for li := 0; li < len(lines); li++ {
		pl := lines[li]
		if consumedLine[pl.line] {
			continue
		}
		first := pl.first
		indent := first.col - 1
		if indent < 0 {
			indent = 0
		}
		for len(stack) > 0 && indent <= stack[len(stack)-1].indent {
			closeFrame(pl.line - 1)
		}
		// Decorator lines are references only.
		if first.kind == 'p' && first.text == "@" {
			continue
		}
		// Determine logical line token slice.
		lineStart, lineEnd := pl.start, pl.end
		// Skip continuation lines (inside open brackets) heuristically: if the
		// previous non-empty line had unclosed brackets, mark consumed. We
		// handle def/class param signature explicitly below for parentheses.
		if first.kind == 'i' && (first.text == "def" || first.text == "class" ||
			(first.text == "async" && lineStart+1 < lineEnd && toks[lineStart+1].kind == 'i' && toks[lineStart+1].text == "def")) {
			kwPos := lineStart
			isAsync := false
			if first.text == "async" {
				kwPos++
				isAsync = true
			}
			_ = isAsync
			namePos := kwPos + 1
			if namePos < lineEnd && toks[namePos].kind == 'i' && !pythonKeywordSet[toks[namePos].text] {
				nameTok := toks[namePos]
				parentName, parentKind := currentScope()
				kind := "function"
				if toks[kwPos].text == "class" {
					kind = "class"
				}
				b.defs[namePos] = true
				b.addSymbolAt(nameTok, nameTok.text, kind, "definition", parentName, parentKind)
				scopeIdx := addFrameScope(nameTok.text, kind, nameTok.line)
				// Parameters for def (may span lines).
				if kind == "function" {
					openIdx := -1
					searchEnd := lineEnd
					if searchEnd > namePos+1 {
						searchEnd = namePos + 2
					}
					for k := namePos + 1; k < lineEnd && k < namePos+4; k++ {
						if toks[k].kind == 'p' && toks[k].text == "(" {
							openIdx = k
							break
						}
					}
					if openIdx >= 0 {
						closeIdx := matchIdxDelim(toks, openIdx, "(", ")")
						if closeIdx > openIdx {
							parsePyParams(openIdx, closeIdx, nameTok.text)
							closeLine := toks[closeIdx].line
							if closeLine > pl.line {
								for k := pl.line + 1; k <= closeLine; k++ {
									consumedLine[k] = true
								}
							}
						}
					}
				}
				// Find base class names as references later (token pass handles).
				stack = append(stack, pyFrame{indent: indent, name: nameTok.text, kind: kind, scopeIndex: scopeIdx, startLine: nameTok.line})
			}
			continue
		}
		// Imports.
		if first.kind == 'i' && (first.text == "import" || first.text == "from") {
			if first.text == "import" {
				k := lineStart + 1
				for k < lineEnd {
					// Optional leading dot(s) not typical for import.
					startSpec := k
					var sb strings.Builder
					for k < lineEnd {
						tk := toks[k]
						if tk.kind == 'i' {
							sb.WriteString(tk.text)
							skipRefs[k] = true
							k++
							if k < lineEnd && toks[k].kind == 'p' && toks[k].text == "." {
								sb.WriteByte('.')
								skipRefs[k] = true
								k++
								continue
							}
						} else if tk.kind == 'p' && tk.text == "." {
							sb.WriteByte('.')
							skipRefs[k] = true
							k++
							continue
						} else {
							break
						}
						if k < lineEnd && toks[k].kind == 'i' && toks[k].text == "as" {
							break
						}
					}
					spec := sb.String()
					if spec != "" {
						b.addImport(spec, "import", false)
					}
					// Skip "as alias".
					if k < lineEnd && toks[k].kind == 'i' && toks[k].text == "as" {
						skipRefs[k] = true
						k++
						if k < lineEnd && toks[k].kind == 'i' {
							skipRefs[k] = true
							k++
						}
					}
					if k < lineEnd && toks[k].kind == 'p' && toks[k].text == "," {
						skipRefs[k] = true
						k++
						continue
					}
					if k == startSpec {
						break
					}
				}
			} else {
				// from [dots]module import names
				k := lineStart + 1
				var sb strings.Builder
				for k < lineEnd {
					tk := toks[k]
					if tk.kind == 'i' && tk.text == "import" {
						skipRefs[k] = true
						k++
						break
					}
					if tk.kind == 'p' && tk.text == "." {
						sb.WriteByte('.')
						skipRefs[k] = true
						k++
						continue
					}
					if tk.kind == 'i' {
						sb.WriteString(tk.text)
						skipRefs[k] = true
						k++
						if k < lineEnd && toks[k].kind == 'p' && toks[k].text == "." {
							sb.WriteByte('.')
							skipRefs[k] = true
							k++
							continue
						}
						continue
					}
					break
				}
				if sb.Len() > 0 {
					b.addImport(sb.String(), "from", false)
				}
				// Remaining tokens are imported names aliases (skip refs).
				for k < lineEnd {
					skipRefs[k] = true
					k++
				}
			}
			continue
		}
		// Skip control statement keywords but parse simple for-loop target.
		if first.kind == 'i' && first.text == "for" {
			if lineStart+1 < lineEnd && toks[lineStart+1].kind == 'i' && !pythonKeywordSet[toks[lineStart+1].text] {
				parentName, parentKind := currentScope()
				b.defs[lineStart+1] = true
				b.addSymbolAt(toks[lineStart+1], toks[lineStart+1].text, "variable", "definition", parentName, parentKind)
			}
			continue
		}
		// Assignment: find top-level '='.
		eqIdx := -1
		paren, bracket, brace := 0, 0, 0
		for k := lineStart; k < lineEnd; k++ {
			tk := toks[k]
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
				case "{":
					brace++
				case "}":
					if brace > 0 {
						brace--
					}
				case "=":
					if paren == 0 && bracket == 0 && brace == 0 && eqIdx < 0 {
						eqIdx = k
					}
				}
			}
			if eqIdx >= 0 {
				break
			}
		}
		if eqIdx > lineStart {
			parentName, parentKind := currentScope()
			// Determine RHS kind: lambda/function.
			rhsKind := "variable"
			for k := eqIdx + 1; k < lineEnd; k++ {
				if toks[k].kind == 'i' && toks[k].text == "lambda" {
					rhsKind = "function"
					break
				}
			}
			// Parse LHS target groups split by comma at depth0.
			segStart := lineStart
			paren, bracket, brace = 0, 0, 0
			for k := lineStart; k <= eqIdx; k++ {
				if k < eqIdx && toks[k].kind == 'p' {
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
				if k == eqIdx || (toks[k].kind == 'p' && toks[k].text == "," && paren == 0 && bracket == 0 && brace == 0) {
					if k > segStart {
						p := segStart
						// Strip parentheses around target? skip destructuring.
						if toks[p].kind == 'i' && !pythonKeywordSet[toks[p].text] {
							// Skip attribute/subscript targets (self.x, a[0]).
							skipTarget := false
							for m := p + 1; m < k; m++ {
								if toks[m].kind == 'p' && (toks[m].text == "." || toks[m].text == "[") {
									skipTarget = true
									break
								}
								if toks[m].kind == 'p' && toks[m].text == ":" {
									break
								}
							}
							if !skipTarget {
								nameTok := toks[p]
								declKind := rhsKind
								if rhsKind == "variable" && isAllUpperName(nameTok.text) {
									declKind = "constant"
								}
								b.defs[p] = true
								b.addSymbolAt(nameTok, nameTok.text, declKind, "definition", parentName, parentKind)
							}
						}
					}
					segStart = k + 1
				}
			}
			continue
		}
	}
	for len(stack) > 0 {
		closeFrame(maxLine)
	}
	// References.
	for i, t := range toks {
		if t.kind != 'i' || pythonKeywordSet[t.text] || b.defs[i] || skipRefs[i] {
			continue
		}
		scope, _ := idxScopeAt(b.res.Scopes, t.line, t.col)
		b.addRef(t, scope)
	}
	// Avoid unused variable warnings for kwPos in older compilers.
	_ = kwPosCache
	return b.res
}

var kwPosCache = 0

func isAllUpperName(s string) bool {
	hasLetter := false
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			return false
		}
		if r >= 'A' && r <= 'Z' {
			hasLetter = true
		}
	}
	return hasLetter
}
