package logic

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

type SxKind int

const (
	SXAtom SxKind = iota
	SXString
	SXList
)

type SxNode struct {
	Kind  SxKind
	Value string
	Items []*SxNode
	Line  int
	Col   int
}

func sxAtom(value string) *SxNode {
	return &SxNode{Kind: SXAtom, Value: value}
}

func sxString(value string) *SxNode {
	return &SxNode{Kind: SXString, Value: value}
}

func sxList() *SxNode {
	return &SxNode{Kind: SXList}
}

func sxInt(value int) *SxNode {
	return sxAtom(strconv.Itoa(value))
}

func sxAppend(list *SxNode, child *SxNode) {
	if list == nil || list.Kind != SXList {
		return
	}
	list.Items = append(list.Items, child)
}

func sxAddAtom(list *SxNode, value string) {
	sxAppend(list, sxAtom(value))
}

func sxAddString(list *SxNode, value string) {
	sxAppend(list, sxString(value))
}

func sxAddInt(list *SxNode, value int) {
	sxAppend(list, sxInt(value))
}

func sxClone(node *SxNode) *SxNode {
	if node == nil {
		return nil
	}
	var copy *SxNode
	if node.Kind == SXList {
		copy = sxList()
		for _, item := range node.Items {
			sxAppend(copy, sxClone(item))
		}
	} else {
		copy = &SxNode{Kind: node.Kind, Value: node.Value}
	}
	copy.Line = node.Line
	copy.Col = node.Col
	return copy
}

func sxIsList(node *SxNode) bool {
	return node != nil && node.Kind == SXList
}

func sxIsAtom(node *SxNode, value string) bool {
	return node != nil && node.Kind == SXAtom && node.Value == value
}

func sxIsString(node *SxNode) bool {
	return node != nil && node.Kind == SXString
}

func sxHeadOK(node *SxNode) (string, bool) {
	if node == nil || node.Kind != SXList || len(node.Items) == 0 || node.Items[0].Kind != SXAtom {
		return "", false
	}
	return node.Items[0].Value, true
}

func sxHead(node *SxNode) (string, bool) {
	return sxHeadOK(node)
}

/* ------------------------------------------------------------------------- */
/* Parser */

type sxParser struct {
	src     string
	pos     int
	line    int
	col     int
	err     string
	errLine int
	errCol  int
}

func (p *sxParser) setError(line, col int, msg string) {
	if p.err == "" {
		p.err = msg
		p.errLine = line
		p.errCol = col
	}
}

func (p *sxParser) peek() int {
	if p.pos >= len(p.src) {
		return -1
	}
	return int(p.src[p.pos])
}

func (p *sxParser) advance() int {
	if p.pos >= len(p.src) {
		return -1
	}
	ch := int(p.src[p.pos])
	p.pos++
	if ch == '\n' {
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	return ch
}

func (p *sxParser) skipTrivia() {
	for {
		ch := p.peek()
		if ch < 0 {
			return
		}
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			p.advance()
			continue
		}
		if ch == ';' {
			for p.peek() >= 0 && p.peek() != '\n' {
				p.advance()
			}
			continue
		}
		return
	}
}

func appendUTF8Bytes(dst []byte, cp uint64) []byte {
	if cp <= 0x7f {
		return append(dst, byte(cp))
	}
	if cp <= 0x7ff {
		return append(dst, byte(0xc0|(cp>>6)), byte(0x80|(cp&0x3f)))
	}
	if cp <= 0xffff {
		return append(dst, byte(0xe0|(cp>>12)), byte(0x80|((cp>>6)&0x3f)), byte(0x80|(cp&0x3f)))
	}
	return append(dst, byte(0xf0|(cp>>18)), byte(0x80|((cp>>12)&0x3f)), byte(0x80|((cp>>6)&0x3f)), byte(0x80|(cp&0x3f)))
}

func hexDigit(ch int) int {
	if ch >= '0' && ch <= '9' {
		return ch - '0'
	}
	if ch >= 'a' && ch <= 'f' {
		return ch - 'a' + 10
	}
	if ch >= 'A' && ch <= 'F' {
		return ch - 'A' + 10
	}
	return -1
}

func (p *sxParser) parseString() *SxNode {
	startLine := p.line
	startCol := p.col
	var buf []byte

	p.advance() /* opening quote */
	for {
		ch := p.peek()
		if ch < 0 {
			p.setError(startLine, startCol, "unterminated string literal")
			return nil
		}
		if ch == '\n' || ch == '\r' {
			p.setError(p.line, p.col, "raw newline in string; use \\n escape")
			return nil
		}
		if ch == '"' {
			p.advance()
			break
		}
		if ch != '\\' {
			p.advance()
			buf = append(buf, byte(ch))
			continue
		}
		escLine := p.line
		escCol := p.col

		p.advance()
		esc := p.peek()
		if esc < 0 {
			p.setError(escLine, escCol, "unterminated escape in string")
			return nil
		}
		p.advance()
		switch esc {
		case 'n':
			buf = append(buf, '\n')
		case 'r':
			buf = append(buf, '\r')
		case 't':
			buf = append(buf, '\t')
		case '\\':
			buf = append(buf, '\\')
		case '"':
			buf = append(buf, '"')
		case 'u':
			var cp uint64
			ok := true
			for n := 0; n < 4; n++ {
				h := p.peek()
				d := hexDigit(h)
				if h < 0 || d < 0 {
					p.setError(escLine, escCol, "invalid \\uXXXX escape")
					ok = false
					break
				}
				p.advance()
				cp = (cp << 4) | uint64(d)
			}
			if !ok {
				return nil
			}
			/* Handle a UTF-16 surrogate pair when present. */
			if cp >= 0xd800 && cp <= 0xdbff && p.peek() == '\\' &&
				p.pos+1 < len(p.src) && p.src[p.pos+1] == 'u' {
				savePos := p.pos
				saveLine := p.line
				saveCol := p.col
				var lo uint64
				pairOK := true

				p.advance()
				p.advance()
				for n := 0; n < 4; n++ {
					h := p.peek()
					d := hexDigit(h)
					if h < 0 || d < 0 {
						pairOK = false
						break
					}
					p.advance()
					lo = (lo << 4) | uint64(d)
				}
				if pairOK && lo >= 0xdc00 && lo <= 0xdfff {
					cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
				} else {
					p.pos = savePos
					p.line = saveLine
					p.col = saveCol
				}
			}
			buf = appendUTF8Bytes(buf, cp)
		default:
			p.setError(escLine, escCol, fmt.Sprintf("unknown string escape \\%c", esc))
			return nil
		}
	}
	return &SxNode{Kind: SXString, Value: string(buf), Line: startLine, Col: startCol}
}

func (p *sxParser) parseAtom() *SxNode {
	startLine := p.line
	startCol := p.col
	var buf []byte

	for p.peek() >= 0 {
		ch := p.peek()
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '(' ||
			ch == ')' || ch == '"' || ch == ';' {
			break
		}
		p.advance()
		buf = append(buf, byte(ch))
	}
	if len(buf) == 0 {
		p.setError(startLine, startCol, "unexpected character")
		return nil
	}
	return &SxNode{Kind: SXAtom, Value: string(buf), Line: startLine, Col: startCol}
}

func (p *sxParser) parseValue() *SxNode {
	p.skipTrivia()
	ch := p.peek()
	if ch < 0 {
		return nil
	}
	startLine := p.line
	startCol := p.col
	if ch == '(' {
		list := sxList()
		list.Line = startLine
		list.Col = startCol
		p.advance()
		for {
			p.skipTrivia()
			ch = p.peek()
			if ch < 0 {
				p.setError(startLine, startCol, "unexpected end of file inside list")
				return nil
			}
			if ch == ')' {
				p.advance()
				return list
			}
			child := p.parseValue()
			if child == nil {
				return nil
			}
			sxAppend(list, child)
		}
	}
	if ch == ')' {
		p.setError(startLine, startCol, "unexpected )")
		return nil
	}
	if ch == '"' {
		return p.parseString()
	}
	return p.parseAtom()
}

func StrerrorLike(err error) string {
	if err == nil {
		return "Success"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		s := errno.Error()
		if len(s) > 0 {
			return strings.ToUpper(s[:1]) + s[1:]
		}
	}
	s := err.Error()
	if len(s) > 0 {
		return strings.ToUpper(s[:1]) + s[1:]
	}
	return s
}

func cstr(s string) string {
	if idx := strings.IndexByte(s, 0); idx >= 0 {
		return s[:idx]
	}
	return s
}

func sxParseFile(path string) ([]*SxNode, string, int, int) {
	data, err := os.ReadFile(path)
	if err != nil {
		msg := fmt.Sprintf("cannot read %s: %s", path, StrerrorLike(err))
		return nil, TruncBytes(msg, 511), 1, 1
	}
	p := &sxParser{src: string(data), line: 1, col: 1, errLine: 1, errCol: 1}
	var forms []*SxNode
	for {
		p.skipTrivia()
		if p.peek() < 0 {
			break
		}
		form := p.parseValue()
		if form == nil {
			break
		}
		forms = append(forms, form)
	}
	if p.err != "" {
		return nil, TruncBytes(p.err, 511), p.errLine, p.errCol
	}
	return forms, "", 1, 1
}

/* ------------------------------------------------------------------------- */
/* Canonical printer */

func atomIsBare(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '(' ||
			ch == ')' || ch == '"' || ch == ';' {
			return false
		}
	}
	return true
}

func bufEscapedString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '\\':
			b.WriteString("\\\\")
		case '"':
			b.WriteString("\\\"")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			if ch < 0x20 {
				b.WriteString(fmt.Sprintf("\\u%04x", int(ch)))
			} else {
				b.WriteByte(ch)
			}
		}
	}
	b.WriteByte('"')
}

func flatInto(b *bytes.Buffer, node *SxNode) {
	if node == nil {
		return
	}
	if node.Kind == SXString {
		bufEscapedString(b, node.Value)
		return
	}
	if node.Kind == SXAtom {
		if atomIsBare(node.Value) {
			b.WriteString(node.Value)
		} else {
			bufEscapedString(b, node.Value)
		}
		return
	}
	b.WriteByte('(')
	for i, item := range node.Items {
		if i > 0 {
			b.WriteByte(' ')
		}
		flatInto(b, item)
	}
	b.WriteByte(')')
}

func hasListChild(node *SxNode) bool {
	if node == nil || node.Kind != SXList {
		return false
	}
	for _, item := range node.Items {
		if item.Kind == SXList {
			return true
		}
	}
	return false
}

func writePad(b *bytes.Buffer, indent int) {
	for i := 0; i < indent; i++ {
		b.WriteByte(' ')
	}
}

// sxFlatWidth counts the width of already-rendered S-expression text the way
// the canonical JS formatter does (UTF-16 code units), not UTF-8 bytes. ASCII
// fixtures are unaffected; Unicode states wrap at the contract's boundary.
func sxFlatWidth(text []byte) int {
	width := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRune(text[i:])
		if size <= 0 {
			size = 1
		}
		if r > 0xffff {
			width += 2
		} else {
			width++
		}
		i += size
	}
	return width
}

func printLines(b *bytes.Buffer, node *SxNode, indent int, forceExpand bool) {
	if node.Kind != SXList {
		var flat bytes.Buffer
		flatInto(&flat, node)
		writePad(b, indent)
		b.Write(flat.Bytes())
		b.WriteByte('\n')
		return
	}
	var flat bytes.Buffer
	flatInto(&flat, node)
	if !forceExpand && (!hasListChild(node) || sxFlatWidth(flat.Bytes())+indent <= 72) {
		writePad(b, indent)
		b.Write(flat.Bytes())
		b.WriteByte('\n')
		return
	}
	if len(node.Items) == 0 {
		writePad(b, indent)
		b.WriteString("()\n")
		return
	}
	var prefix bytes.Buffer
	index := 0
	for index < len(node.Items) && node.Items[index].Kind != SXList {
		if prefix.Len() > 0 {
			prefix.WriteByte(' ')
		}
		flatInto(&prefix, node.Items[index])
		index++
	}
	if prefix.Len() == 0 {
		flatInto(&prefix, node.Items[0])
		index = 1
	}
	writePad(b, indent)
	b.WriteByte('(')
	b.Write(prefix.Bytes())
	b.WriteByte('\n')
	for i := index; i < len(node.Items); i++ {
		printLines(b, node.Items[i], indent+2, false)
	}
	writePad(b, indent)
	b.WriteString(")\n")
}

func sxPrintCanonical(root *SxNode) []byte {
	var b bytes.Buffer
	printLines(&b, root, 0, true)
	return b.Bytes()
}

func sxAstToText(root *SxNode) string {
	return string(sxPrintCanonical(root))
}
