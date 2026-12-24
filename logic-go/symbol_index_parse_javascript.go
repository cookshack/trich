package logic

import "strings"

var jsKeywordSet = map[string]bool{
	"await": true, "break": true, "case": true, "catch": true, "class": true,
	"const": true, "continue": true, "debugger": true, "default": true, "delete": true,
	"do": true, "else": true, "enum": true, "export": true, "extends": true,
	"false": true, "finally": true, "for": true, "function": true, "if": true,
	"import": true, "in": true, "instanceof": true, "let": true, "new": true,
	"null": true, "return": true, "super": true, "switch": true, "this": true,
	"throw": true, "true": true, "try": true, "typeof": true, "var": true,
	"void": true, "while": true, "with": true, "yield": true, "async": true,
	"of": true, "static": true, "get": true, "set": true, "from": true,
	"as": true, "interface": true, "type": true, "namespace": true,
	"implements": true, "private": true, "public": true, "protected": true,
	"readonly": true, "declare": true, "abstract": true, "require": false,
	"undefined": true, "NaN": true, "Infinity": true, "arguments": true,
}

var jsTypeKeywords = map[string]bool{
	"string": true, "number": true, "boolean": true, "any": true, "unknown": true,
	"never": true, "object": true, "bigint": true, "symbol": true,
}

type jsFrame struct {
	name       string
	kind       string // function, method, class, block
	scopeIndex int
	startLine  int
	classBody  bool
	pending    bool
}

func parseJSSource(src string) indexParseResult {
	toks := lexIndexSource(src, idxLexOpts{
		lineComment: "//", blockComment: true, singleQuote: true, doubleQuote: true, backtick: true, jsRegex: true,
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
	// Imports/requires pre-pass.
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind == 'i' && t.text == "import" {
			// Dynamic import(...) is not a static module import.
			if i+1 < len(toks) && toks[i+1].kind == 'p' && toks[i+1].text == "(" {
				continue
			}
			j := i + 1
			limit := j + 64
			if limit > len(toks) {
				limit = len(toks)
			}
			found := false
			for ; j < limit; j++ {
				if toks[j].kind == 's' && len(toks[j].text) > 0 {
					b.addImport(toks[j].text, "import", false)
					skipRefs[j] = true
					for k := i; k <= j; k++ {
						skipRefs[k] = true
					}
					found = true
					break
				}
				if toks[j].kind == 'p' && toks[j].text == ";" {
					break
				}
			}
			if !found {
				skipRefs[i] = true
			}
		}
		if t.kind == 'i' && t.text == "export" {
			// export {x} from 'mod' / export * from 'mod'
			j := i + 1
			for ; j < i+16 && j < len(toks); j++ {
				if toks[j].kind == 's' && len(toks[j].text) > 0 {
					if j > 0 && toks[j-1].kind == 'i' && toks[j-1].text == "from" {
						b.addImport(toks[j].text, "import", false)
						skipRefs[j] = true
					}
					break
				}
				if toks[j].kind == 'p' && toks[j].text == ";" {
					break
				}
			}
			skipRefs[i] = true
		}
		if t.kind == 'i' && t.text == "require" && i+2 < len(toks) &&
			toks[i+1].kind == 'p' && toks[i+1].text == "(" && toks[i+2].kind == 's' {
			b.addImport(toks[i+2].text, "require", false)
			skipRefs[i] = true
			skipRefs[i+2] = true
		}
	}
	// Symbol scan.
	type pendingFrame struct {
		name, kind string
		scopeIndex int
		startLine  int
	}
	var stack []jsFrame
	var pending *pendingFrame
	classDepth := 0
	inClass := func() *jsFrame {
		for k := len(stack) - 1; k >= 0; k-- {
			if stack[k].kind == "class" {
				return &stack[k]
			}
			if stack[k].kind == "function" || stack[k].kind == "method" {
				return nil
			}
		}
		return nil
	}
	pushBlock := func() {
		stack = append(stack, jsFrame{kind: "block"})
	}
	popBlock := func(line int) {
		if len(stack) == 0 {
			return
		}
		fr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if fr.kind == "class" {
			classDepth--
		}
		if fr.kind == "function" || fr.kind == "method" || fr.kind == "class" || fr.kind == "namespace" || fr.kind == "interface" {
			if fr.scopeIndex > 0 && fr.scopeIndex <= len(b.res.Scopes) {
				idx := fr.scopeIndex - 1
				if line >= b.res.Scopes[idx].StartLine {
					b.res.Scopes[idx].EndLine = line
				}
			}
		}
	}
	currentScope := func() (string, string) {
		for k := len(stack) - 1; k >= 0; k-- {
			fr := stack[k]
			if fr.kind == "function" || fr.kind == "method" || fr.kind == "class" || fr.kind == "namespace" || fr.kind == "interface" {
				return fr.name, fr.kind
			}
		}
		return "", ""
	}
	addScopeRange := func(name, kind string, startLine int) int {
		before := len(b.res.Scopes)
		b.addScope(name, kind, startLine, maxLine)
		if len(b.res.Scopes) > before {
			return len(b.res.Scopes)
		}
		return 0
	}
	parseParamList := func(open, close int, funcName, role string) {
		if open < 0 || close <= open {
			return
		}
		segStart := open + 1
		paren, bracket, brace := 0, 0, 0
		for k := open + 1; k <= close; k++ {
			if k < close && toks[k].kind == 'p' {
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
			if k == close || (toks[k].kind == 'p' && toks[k].text == "," && paren == 0 && bracket == 0 && brace == 0) {
				if k > segStart {
					t := toks[segStart]
					if t.kind == 'p' && t.text == "..." && segStart+1 < k {
						t = toks[segStart+1]
						segStart++
					}
					if t.kind == 'i' && !jsKeywordSet[t.text] && !jsTypeKeywords[t.text] {
						// Skip destructuring/default-only groups; first ident is
						// the parameter name for identifier/with-type params.
						b.defs[segStart] = true
						b.addSymbolAt(t, t.text, "parameter", role, funcName, "function")
					}
				}
				segStart = k + 1
			}
		}
	}
	parseVarDecl := func(startIdx int, keyword string) int {
		scopeName, scopeKind := currentScope()
		kind := "variable"
		if keyword == "const" {
			kind = "constant"
		}
		i := startIdx + 1
		for i < len(toks) {
			// Destructuring declarations: skip group, no simple names.
			if toks[i].kind == 'p' && (toks[i].text == "{" || toks[i].text == "[") {
				close := matchIdxDelim(toks, i, toks[i].text, map[string]string{"{": "}", "[": "]"}[toks[i].text])
				if close < 0 {
					return i + 1
				}
				i = close + 1
				if i < len(toks) && toks[i].kind == 'p' && toks[i].text == "," {
					i++
					continue
				}
				break
			}
			if toks[i].kind != 'i' || jsKeywordSet[toks[i].text] {
				break
			}
			nameTok := toks[i]
			nameIdx := i
			// Optional TS type annotation before '='.
			i++
			if i < len(toks) && toks[i].kind == 'p' && toks[i].text == ":" {
				// skip annotation until '=' / ',' / ';' / newline at depth0
				depth := 0
				for i < len(toks) {
					tk := toks[i]
					if tk.kind == 'p' {
						if tk.text == "(" || tk.text == "[" || tk.text == "<" || tk.text == "{" {
							depth++
						} else if tk.text == ")" || tk.text == "]" || tk.text == ">" || tk.text == "}" {
							if depth > 0 {
								depth--
							}
						}
					}
					if depth == 0 && (tk.kind == 'p' && (tk.text == "=" || tk.text == "," || tk.text == ";") || tk.line != nameTok.line) {
						break
					}
					i++
				}
			}
			declKind := kind
			hasInit := false
			if i < len(toks) && toks[i].kind == 'p' && toks[i].text == "=" {
				hasInit = true
				i++
				// Determine whether initializer is function expression/arrow.
				rhs := i
				if rhs < len(toks) && toks[rhs].kind == 'i' && toks[rhs].text == "async" {
					rhs++
				}
				if rhs < len(toks) && toks[rhs].kind == 'i' && toks[rhs].text == "function" {
					declKind = "function"
				} else if rhs < len(toks) {
					// Scan forward a bounded number of tokens for '=>' before
					// statement terminator/newline.
					depth := 0
					for k := rhs; k < len(toks) && k < rhs+48; k++ {
						tk := toks[k]
						if tk.kind == 'p' {
							if tk.text == "(" || tk.text == "[" || tk.text == "{" {
								depth++
							} else if tk.text == ")" || tk.text == "]" || tk.text == "}" {
								if depth > 0 {
									depth--
								}
							} else if tk.text == ";" && depth == 0 {
								break
							}
						}
						if depth == 0 && tk.kind == 'p' && tk.text == "=>" {
							declKind = "function"
							break
						}
						if depth == 0 && tk.kind == 'p' && tk.text == ":" && k == rhs+1 {
							break
						}
						if k > rhs && tk.line != toks[rhs].line && depth == 0 && tk.kind == 'i' &&
							(tk.text == "const" || tk.text == "let" || tk.text == "var" || tk.text == "function" || tk.text == "class") {
							break
						}
					}
				}
			}
			b.defs[nameIdx] = true
			b.addSymbolAt(nameTok, nameTok.text, declKind, "definition", scopeName, scopeKind)
			_ = hasInit
			// Scan the remainder of this declaration for additional comma
			// declarators at depth zero (e.g. `const a = 1, b = 2`). The main
			// loop still walks initializer tokens for nested constructs refs.
			depth := 0
			for k := i; k < len(toks); k++ {
				tk := toks[k]
				if tk.kind == 'p' {
					switch tk.text {
					case "(", "[", "{":
						depth++
					case ")", "]", "}":
						if depth > 0 {
							depth--
						}
					case ";":
						if depth == 0 {
							k = len(toks)
						}
					case ",":
						if depth == 0 {
							if k+1 < len(toks) && toks[k+1].kind == 'i' && !jsKeywordSet[toks[k+1].text] {
								nextTok := toks[k+1]
								nextKind := kind
								j := k + 2
								if j < len(toks) && toks[j].kind == 'p' && toks[j].text == ":" {
									for j < len(toks) {
										if toks[j].kind == 'p' && (toks[j].text == "=" || toks[j].text == ";" || toks[j].text == ",") {
											break
										}
										if toks[j].line != nextTok.line && toks[j].kind != 'p' {
											break
										}
										j++
									}
								}
								if j < len(toks) && toks[j].kind == 'p' && toks[j].text == "=" {
									r := j + 1
									if r < len(toks) && toks[r].kind == 'i' && toks[r].text == "async" {
										r++
									}
									if r < len(toks) && toks[r].kind == 'i' && toks[r].text == "function" {
										nextKind = "function"
									} else {
										d2 := 0
										for m := r; m < len(toks) && m < r+32; m++ {
											mt := toks[m]
											if mt.kind == 'p' {
												switch mt.text {
												case "(", "[", "{":
													d2++
												case ")", "]", "}":
													if d2 > 0 {
														d2--
													}
												case ";":
													if d2 == 0 {
														m = len(toks)
													}
												}
											}
											if mt.kind == 'p' && mt.text == "=>" && d2 == 0 {
												nextKind = "function"
												break
											}
											if mt.kind == 'p' && mt.text == "," && d2 == 0 {
												break
											}
										}
									}
								}
								b.defs[k+1] = true
								b.addSymbolAt(nextTok, nextTok.text, nextKind, "definition", scopeName, scopeKind)
							}
						}
					}
				}
				if depth == 0 && tk.kind != 'p' && tk.line != nameTok.line && k > i {
					// Statement heuristically ended at a new line at depth 0.
					break
				}
			}
			break
		}
		return i
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind == 'p' {
			switch t.text {
			case "{":
				if pending != nil {
					fr := jsFrame{name: pending.name, kind: pending.kind, scopeIndex: pending.scopeIndex, startLine: pending.startLine}
					pending = nil
					if fr.kind == "class" {
						classDepth++
					}
					stack = append(stack, fr)
				} else {
					pushBlock()
				}
			case "}":
				popBlock(t.line)
			}
			continue
		}
		if t.kind != 'i' || skipRefs[i] {
			continue
		}
		switch t.text {
		case "function":
			// function [*] name (params) { body }
			j := i + 1
			if j < len(toks) && toks[j].kind == 'p' && toks[j].text == "*" {
				j++
			}
			if j >= len(toks) || toks[j].kind != 'i' {
				continue
			}
			nameTok := toks[j]
			if jsKeywordSet[nameTok.text] {
				continue
			}
			nameIdx := j
			openIdx := -1
			closeIdx := -1
			for k := j + 1; k < len(toks) && k < j+8; k++ {
				if toks[k].kind == 'p' && toks[k].text == "(" {
					openIdx = k
					closeIdx = matchIdxDelim(toks, k, "(", ")")
					break
				}
			}
			if openIdx < 0 || closeIdx < 0 {
				continue
			}
			scopeName, scopeKind := currentScope()
			// Inside a class body, function declarations are rare; still
			// scope to class.
			b.defs[nameIdx] = true
			b.addSymbolAt(nameTok, nameTok.text, "function", "definition", scopeName, scopeKind)
			parseParamList(openIdx, closeIdx, nameTok.text, "definition")
			scopeIdx := addScopeRange(nameTok.text, "function", nameTok.line)
			pending = &pendingFrame{name: nameTok.text, kind: "function", scopeIndex: scopeIdx, startLine: nameTok.line}
			i = closeIdx
			continue
		case "class":
			j := i + 1
			if j >= len(toks) || toks[j].kind != 'i' {
				continue
			}
			nameTok := toks[j]
			if jsKeywordSet[nameTok.text] {
				continue
			}
			scopeName, scopeKind := currentScope()
			b.defs[j] = true
			b.addSymbolAt(nameTok, nameTok.text, "class", "definition", scopeName, scopeKind)
			scopeIdx := addScopeRange(nameTok.text, "class", nameTok.line)
			pending = &pendingFrame{name: nameTok.text, kind: "class", scopeIndex: scopeIdx, startLine: nameTok.line}
			i = j
			continue
		case "interface":
			if i+1 < len(toks) && toks[i+1].kind == 'i' && !jsKeywordSet[toks[i+1].text] {
				nameTok := toks[i+1]
				scopeName, scopeKind := currentScope()
				b.defs[i+1] = true
				b.addSymbolAt(nameTok, nameTok.text, "interface", "definition", scopeName, scopeKind)
				scopeIdx := addScopeRange(nameTok.text, "interface", nameTok.line)
				pending = &pendingFrame{name: nameTok.text, kind: "interface", scopeIndex: scopeIdx, startLine: nameTok.line}
				i++
			}
			continue
		case "namespace":
			if i+1 < len(toks) && toks[i+1].kind == 'i' && !jsKeywordSet[toks[i+1].text] {
				nameTok := toks[i+1]
				scopeName, scopeKind := currentScope()
				b.defs[i+1] = true
				b.addSymbolAt(nameTok, nameTok.text, "namespace", "definition", scopeName, scopeKind)
				scopeIdx := addScopeRange(nameTok.text, "namespace", nameTok.line)
				pending = &pendingFrame{name: nameTok.text, kind: "namespace", scopeIndex: scopeIdx, startLine: nameTok.line}
				i++
			}
			continue
		case "type":
			// TS type alias: type Name = ...
			if i+1 < len(toks) && toks[i+1].kind == 'i' && !jsKeywordSet[toks[i+1].text] &&
				i+2 < len(toks) && toks[i+2].kind == 'p' && toks[i+2].text == "=" {
				nameTok := toks[i+1]
				scopeName, scopeKind := currentScope()
				b.defs[i+1] = true
				b.addSymbolAt(nameTok, nameTok.text, "type", "definition", scopeName, scopeKind)
				i++
			}
			continue
		case "enum":
			if i+1 < len(toks) && toks[i+1].kind == 'i' && !jsKeywordSet[toks[i+1].text] {
				nameTok := toks[i+1]
				scopeName, scopeKind := currentScope()
				b.defs[i+1] = true
				b.addSymbolAt(nameTok, nameTok.text, "enum", "definition", scopeName, scopeKind)
				scopeIdx := addScopeRange(nameTok.text, "enum", nameTok.line)
				pending = &pendingFrame{name: nameTok.text, kind: "enum", scopeIndex: scopeIdx, startLine: nameTok.line}
				i++
			}
			continue
		case "const", "let", "var":
			if keyword := t.text; keyword != "const" || true {
				next := parseVarDecl(i, keyword)
				if next > i {
					// Keep scanning inside initializer bodies/arrows; only skip
					// past the declaration name region.
					if next > i+1 {
						i = next - 1
					}
				}
			}
			continue
		}
		// Class body method detection: identifier followed by '(' directly
		// inside class frame at class body brace depth.
		if cf := inClass(); cf != nil {
			if i+1 < len(toks) && toks[i+1].kind == 'p' && toks[i+1].text == "(" &&
				!jsKeywordSet[t.text] {
				// Ensure previous token is not '.'/'new' etc.
				if i > 0 && toks[i-1].kind == 'p' && (toks[i-1].text == "." || toks[i-1].text == "new") {
					continue
				}
				open := i + 1
				close := matchIdxDelim(toks, open, "(", ")")
				if close > open {
					nameTok := t
					scopeName, _ := currentScope()
					b.defs[i] = true
					b.addSymbolAt(nameTok, nameTok.text, "method", "definition", scopeName, "class")
					parseParamList(open, close, nameTok.text, "definition")
					scopeIdx := addScopeRange(nameTok.text, "method", nameTok.line)
					pending = &pendingFrame{name: nameTok.text, kind: "method", scopeIndex: scopeIdx, startLine: nameTok.line}
					i = close
					continue
				}
			}
			// Class field: name followed by '=' or ';' or newline.
			if !jsKeywordSet[t.text] && t.text != "constructor" &&
				(i+1 >= len(toks) || (toks[i+1].kind == 'p' && (toks[i+1].text == "=" || toks[i+1].text == ";")) ||
					(i+1 < len(toks) && toks[i+1].line != t.line)) {
				if i > 0 && toks[i-1].kind == 'p' && toks[i-1].text == "." {
					continue
				}
				scopeName, _ := currentScope()
				b.defs[i] = true
				b.addSymbolAt(t, t.text, "field", "definition", scopeName, "class")
			}
		}
	}
	// Close any unclosed scopes at maxLine.
	for len(stack) > 0 {
		popBlock(maxLine)
	}
	// References.
	for idx, t := range toks {
		if t.kind != 'i' || jsKeywordSet[t.text] || jsTypeKeywords[t.text] || b.defs[idx] || skipRefs[idx] {
			continue
		}
		// Skip object literal property keys (ident ':' not preceded by '?' or
		// operator expression context) and import/export binding names already
		// skipped by range.
		if idx+1 < len(toks) && toks[idx+1].kind == 'p' && toks[idx+1].text == ":" {
			if idx == 0 || (toks[idx-1].kind == 'p' && (toks[idx-1].text == "{" || toks[idx-1].text == "," || toks[idx-1].text == ";")) ||
				toks[idx-1].line != t.line {
				continue
			}
		}
		scope, _ := idxScopeAt(b.res.Scopes, t.line, t.col)
		b.addRef(t, scope)
	}
	return b.res
}

func jsUnusedStrings(s ...string) { _ = strings.Join(s, "") }
