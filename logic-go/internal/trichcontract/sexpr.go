package trichcontract

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Go port of contracts/sexpr.mjs (the Node implementation remains the parity
// reference/oracle). Positions are 1-based line/column, with columns counting
// UTF-16 code units like the JavaScript reader.

type NodeKind int

const (
	KindAtom NodeKind = iota
	KindString
	KindList
)

type Node struct {
	Kind  NodeKind
	Value string
	Items []*Node
	Line  int
	Col   int
}

// ParseError mirrors contracts/sexpr.mjs ParseError.
type ParseError struct {
	Message string
	Code    string
	Line    int
	Col     int
}

func (e *ParseError) Error() string { return e.Message }

func newNode(kind NodeKind, value string, line, col int) *Node {
	return &Node{Kind: kind, Value: value, Line: line, Col: col}
}

type reader struct {
	src  string
	pos  int
	line int
	col  int
}

func newReader(src string) *reader {
	return &reader{src: src, line: 1, col: 1}
}

func (r *reader) peek() (rune, int, bool) {
	if r.pos >= len(r.src) {
		return 0, 0, false
	}
	ch, size := utf8.DecodeRuneInString(r.src[r.pos:])
	if size <= 0 {
		size = 1
	}
	return ch, size, true
}

func (r *reader) advance() (rune, bool) {
	ch, size, ok := r.peek()
	if !ok {
		return 0, false
	}
	r.pos += size
	if ch == '\n' {
		r.line++
		r.col = 1
	} else if ch >= 0x10000 {
		// JavaScript columns count UTF-16 code units.
		r.col += 2
	} else {
		r.col++
	}
	return ch, true
}

func (r *reader) skipTrivia() {
	for {
		ch, _, ok := r.peek()
		if !ok {
			return
		}
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			r.advance()
			continue
		}
		if ch == ';' {
			for {
				c, _, k := r.peek()
				if !k || c == '\n' {
					break
				}
				r.advance()
			}
			continue
		}
		return
	}
}

func hexDigit(ch rune) int {
	switch {
	case ch >= '0' && ch <= '9':
		return int(ch - '0')
	case ch >= 'a' && ch <= 'f':
		return int(ch-'a') + 10
	case ch >= 'A' && ch <= 'F':
		return int(ch-'A') + 10
	}
	return -1
}

func appendCodeUnit(buf *bytes.Buffer, unit uint16) {
	if unit >= 0xd800 && unit <= 0xdbff {
		// A valid surrogate pair is combined by readString before this call;
		// an unpaired surrogate becomes U+FFFD when encoded as UTF-8.
		buf.WriteRune(utf8.RuneError)
		return
	}
	if unit >= 0xdc00 && unit <= 0xdfff {
		buf.WriteRune(utf8.RuneError)
		return
	}
	buf.WriteRune(rune(unit))
}

func (r *reader) readString() (*Node, *ParseError) {
	startLine := r.line
	startCol := r.col
	r.advance() // opening quote

	var buf bytes.Buffer
	for {
		ch, _, ok := r.peek()
		if !ok {
			return nil, &ParseError{Message: "unterminated string literal", Code: "E_PARSE_STRING_EOF", Line: startLine, Col: startCol}
		}
		if ch == '\n' || ch == '\r' {
			return nil, &ParseError{Message: "raw newline in string; use \\n escape", Code: "E_PARSE_STRING_NEWLINE", Line: r.line, Col: r.col}
		}
		if ch == '"' {
			r.advance()
			return newNode(KindString, buf.String(), startLine, startCol), nil
		}
		if ch != '\\' {
			start := r.pos
			r.advance()
			buf.WriteString(r.src[start:r.pos])
			continue
		}

		escLine := r.line
		escCol := r.col
		r.advance() // backslash
		esc, _, ok := r.peek()
		if !ok {
			return nil, &ParseError{Message: "unterminated escape in string", Code: "E_PARSE_STRING_EOF", Line: escLine, Col: escCol}
		}
		r.advance()
		switch esc {
		case 'n':
			buf.WriteByte('\n')
		case 'r':
			buf.WriteByte('\r')
		case 't':
			buf.WriteByte('\t')
		case '\\':
			buf.WriteByte('\\')
		case '"':
			buf.WriteByte('"')
		case 'u':
			var unit uint16
			for n := 0; n < 4; n++ {
				h, _, hok := r.peek()
				d := -1
				if hok {
					d = hexDigit(h)
				}
				if !hok || d < 0 {
					return nil, &ParseError{Message: "invalid \\uXXXX escape", Code: "E_PARSE_ESCAPE", Line: escLine, Col: escCol}
				}
				r.advance()
				unit = unit<<4 | uint16(d)
			}
			// Combine a UTF-16 surrogate pair when immediately followed by
			// another \uXXXX escape, matching JavaScript's decoded value.
			if unit >= 0xd800 && unit <= 0xdbff {
				savePos, saveLine, saveCol := r.pos, r.line, r.col
				pairOK := false
				var lo uint16
				c1, _, ok1 := r.peek()
				if ok1 && c1 == '\\' && r.pos+1 < len(r.src) && r.src[r.pos+1] == 'u' {
					r.advance()
					r.advance()
					ok := true
					for n := 0; n < 4; n++ {
						h, _, hok := r.peek()
						d := -1
						if hok {
							d = hexDigit(h)
						}
						if !hok || d < 0 {
							ok = false
							break
						}
						r.advance()
						lo = lo<<4 | uint16(d)
					}
					if ok && lo >= 0xdc00 && lo <= 0xdfff {
						pairOK = true
					}
				}
				if pairOK {
					cp := utf16.DecodeRune(rune(unit), rune(lo))
					buf.WriteRune(cp)
				} else {
					r.pos, r.line, r.col = savePos, saveLine, saveCol
					buf.WriteRune(utf8.RuneError)
				}
			} else {
				appendCodeUnit(&buf, unit)
			}
		default:
			return nil, &ParseError{Message: "unknown string escape \\" + string(esc), Code: "E_PARSE_ESCAPE", Line: escLine, Col: escCol}
		}
	}
}

func isAtomDelimiter(ch rune) bool {
	return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' ||
		ch == '(' || ch == ')' || ch == '"' || ch == ';'
}

func (r *reader) readAtom() *Node {
	startLine := r.line
	startCol := r.col
	startPos := r.pos
	for {
		ch, _, ok := r.peek()
		if !ok || isAtomDelimiter(ch) {
			break
		}
		r.advance()
	}
	return newNode(KindAtom, r.src[startPos:r.pos], startLine, startCol)
}

func (r *reader) readValue() (*Node, *ParseError) {
	r.skipTrivia()
	ch, _, ok := r.peek()
	if !ok {
		return nil, nil
	}
	startLine := r.line
	startCol := r.col
	if ch == '(' {
		list := newNode(KindList, "", startLine, startCol)
		r.advance()
		for {
			r.skipTrivia()
			next, _, nok := r.peek()
			if !nok {
				return nil, &ParseError{Message: "unexpected end of file inside list", Code: "E_PARSE_UNEXPECTED_EOF", Line: startLine, Col: startCol}
			}
			if next == ')' {
				r.advance()
				return list, nil
			}
			value, perr := r.readValue()
			if perr != nil {
				return nil, perr
			}
			if value == nil {
				return nil, &ParseError{Message: "unexpected end of file inside list", Code: "E_PARSE_UNEXPECTED_EOF", Line: startLine, Col: startCol}
			}
			list.Items = append(list.Items, value)
		}
	}
	if ch == ')' {
		return nil, &ParseError{Message: "unexpected )", Code: "E_PARSE_UNEXPECTED_CLOSE", Line: startLine, Col: startCol}
	}
	if ch == '"' {
		return r.readString()
	}
	atom := r.readAtom()
	if atom.Value == "" {
		return nil, &ParseError{Message: "unexpected character " + JSONString(string(ch)), Code: "E_PARSE_UNEXPECTED_CHAR", Line: startLine, Col: startCol}
	}
	return atom, nil
}

// ParseSexpr parses all top-level S-expressions in source.
func ParseSexpr(source string) ([]*Node, *ParseError) {
	r := newReader(source)
	var forms []*Node
	for {
		value, err := r.readValue()
		if err != nil {
			return nil, err
		}
		if value == nil {
			break
		}
		forms = append(forms, value)
	}
	return forms, nil
}

// JSONString renders a string the way JavaScript's JSON.stringify does for the
// common error-message values (quotes/backslashes/control characters).
func JSONString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func atomIsBare(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || r == '\ufeff' ||
			r == '(' || r == ')' || r == '"' || r == ';' {
			return false
		}
	}
	return true
}

func escapeString(b *bytes.Buffer, value string) {
	b.WriteByte('"')
	for _, ch := range value {
		switch ch {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if ch < 0x20 {
				fmt.Fprintf(b, `\u%04x`, ch)
			} else {
				b.WriteRune(ch)
			}
		}
	}
	b.WriteByte('"')
}

func renderFlatInto(b *bytes.Buffer, node *Node) {
	if node == nil {
		return
	}
	if node.Kind == KindString {
		escapeString(b, node.Value)
		return
	}
	if node.Kind == KindAtom {
		if atomIsBare(node.Value) {
			b.WriteString(node.Value)
		} else {
			escapeString(b, node.Value)
		}
		return
	}
	b.WriteByte('(')
	for i, item := range node.Items {
		if i > 0 {
			b.WriteByte(' ')
		}
		renderFlatInto(b, item)
	}
	b.WriteByte(')')
}

// RenderFlat mirrors sexpr.mjs renderFlat.
func RenderFlat(node *Node) string {
	var b bytes.Buffer
	renderFlatInto(&b, node)
	return b.String()
}

func hasListChild(node *Node) bool {
	if node == nil || node.Kind != KindList {
		return false
	}
	for _, item := range node.Items {
		if item != nil && item.Kind == KindList {
			return true
		}
	}
	return false
}

// utf16Length counts JavaScript string length (UTF-16 code units).
func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func writePad(b *bytes.Buffer, indent int) {
	for i := 0; i < indent; i++ {
		b.WriteByte(' ')
	}
}

func printLines(b *bytes.Buffer, node *Node, indent int, forceExpand bool, maxWidth int) {
	pad := indent
	if node.Kind != KindList {
		writePad(b, pad)
		renderFlatInto(b, node)
		b.WriteByte('\n')
		return
	}
	flat := RenderFlat(node)
	if !forceExpand && (!hasListChild(node) || utf16Length(flat)+indent <= maxWidth) {
		writePad(b, pad)
		b.WriteString(flat)
		b.WriteByte('\n')
		return
	}
	if len(node.Items) == 0 {
		writePad(b, pad)
		b.WriteString("()\n")
		return
	}
	var prefix strings.Builder
	index := 0
	for index < len(node.Items) && node.Items[index].Kind != KindList {
		if index != 0 {
			prefix.WriteByte(' ')
		}
		prefix.WriteString(RenderFlat(node.Items[index]))
		index++
	}
	if prefix.Len() == 0 {
		prefix.WriteString(RenderFlat(node.Items[0]))
		index = 1
	}
	writePad(b, pad)
	b.WriteByte('(')
	b.WriteString(prefix.String())
	b.WriteByte('\n')
	for ; index < len(node.Items); index++ {
		printLines(b, node.Items[index], indent+2, false, maxWidth)
	}
	writePad(b, pad)
	b.WriteString(")\n")
}

// FormatSexpr returns the canonical pretty-printed form with trailing newline,
// matching contracts/sexpr.mjs formatSexpr (72-column heuristic).
func FormatSexpr(node *Node) string {
	var b bytes.Buffer
	printLines(&b, node, 0, true, 72)
	return b.String()
}
