package logic

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// parseJSONValue parses JSON with V8/Node-compatible object key order,
// duplicate-key semantics, and JSON.parse error messages. Valid values use the
// same jsVal model as the rest of trich-dev.

type trichJSONParser struct {
	s string
	i int
}

func parseJSONValue(text string) (jsVal, error) {
	p := &trichJSONParser{s: text}
	if text == "undefined" || text == "NaN" || text == "Infinity" {
		return jsVal{}, fmt.Errorf("%q is not valid JSON", text)
	}
	p.skipWS()
	if p.i >= len(p.s) {
		return jsVal{}, jsonUnexpectedEnd()
	}
	v, err := p.parseValue()
	if err != nil {
		return jsVal{}, err
	}
	p.skipWS()
	if p.i < len(p.s) {
		return jsVal{}, jsonErrAt("Unexpected non-whitespace character after JSON", p.s, p.i)
	}
	return v, nil
}

func jsonUnexpectedEnd() error {
	return errors.New("Unexpected end of JSON input")
}

func jsonPosInfo(s string, byteOff int) (pos, line, col int) {
	if byteOff < 0 {
		byteOff = 0
	}
	if byteOff > len(s) {
		byteOff = len(s)
	}
	units := 0
	line = 1
	lineStart := 0
	for idx, r := range s {
		if idx >= byteOff {
			break
		}
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		units += w
		if r == '\n' {
			line++
			lineStart = units
		}
	}
	pos = units
	col = pos - lineStart + 1
	return pos, line, col
}

func jsonErrAt(msg, s string, byteOff int) error {
	pos, line, col := jsonPosInfo(s, byteOff)
	return fmt.Errorf("%s at position %d (line %d column %d)", msg, pos, line, col)
}

func jsonSnippetAt(s string, byteOff int) (string, bool, bool) {
	pos, _, _ := jsonPosInfo(s, byteOff)
	units := utf16.Encode([]rune(s))
	total := len(units)
	start := pos - 10
	if start < 0 {
		start = 0
	}
	end := pos + 10
	if end > total {
		end = total
	}
	if start > total {
		start = total
	}
	if end < start {
		end = start
	}
	prefix := start > 0
	suffix := end < total
	return string(utf16.Decode(units[start:end])), prefix, suffix
}

func jsonUnexpectedToken(s string, byteOff int, r rune) error {
	snip, prefix, suffix := jsonSnippetAt(s, byteOff)
	pre := ""
	if prefix {
		pre = "..."
	}
	suf := ""
	if suffix {
		suf = "..."
	}
	return fmt.Errorf("Unexpected token '%c', %s\"%s\"%s is not valid JSON", r, pre, snip, suf)
}

func (p *trichJSONParser) skipWS() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *trichJSONParser) currentRune() (rune, int) {
	if p.i >= len(p.s) {
		return 0, 0
	}
	r, size := utf8.DecodeRuneInString(p.s[p.i:])
	if r == utf8.RuneError && size == 1 {
		return rune(p.s[p.i]), 1
	}
	return r, size
}

func (p *trichJSONParser) parseValue() (jsVal, error) {
	p.skipWS()
	if p.i >= len(p.s) {
		return jsVal{}, jsonUnexpectedEnd()
	}
	switch c := p.s[p.i]; {
	case c == '{':
		return p.parseObject()
	case c == '[':
		return p.parseArray()
	case c == '"':
		s, err := p.parseString()
		if err != nil {
			return jsVal{}, err
		}
		return jsVal{kind: jsString, str: s}, nil
	case c == '-' || (c >= '0' && c <= '9'):
		f, err := p.parseNumber()
		if err != nil {
			return jsVal{}, err
		}
		return jsVal{kind: jsNumber, num: f}, nil
	case c == 't':
		if err := p.parseLiteral("true"); err != nil {
			return jsVal{}, err
		}
		return jsVal{kind: jsBool, boolv: true}, nil
	case c == 'f':
		if err := p.parseLiteral("false"); err != nil {
			return jsVal{}, err
		}
		return jsVal{kind: jsBool, boolv: false}, nil
	case c == 'n':
		if err := p.parseLiteral("null"); err != nil {
			return jsVal{}, err
		}
		return jsVal{kind: jsNull}, nil
	default:
		r, _ := p.currentRune()
		return jsVal{}, jsonUnexpectedToken(p.s, p.i, r)
	}
}

func (p *trichJSONParser) parseLiteral(want string) error {
	for j := 0; j < len(want); j++ {
		if p.i >= len(p.s) {
			return jsonUnexpectedEnd()
		}
		if p.s[p.i] != want[j] {
			r, _ := p.currentRune()
			return jsonUnexpectedToken(p.s, p.i, r)
		}
		p.i++
	}
	return nil
}

func (p *trichJSONParser) parseString() (string, error) {
	p.i++ // opening quote
	var b strings.Builder
	for {
		if p.i >= len(p.s) {
			return "", jsonErrAt("Unterminated string in JSON", p.s, p.i)
		}
		c := p.s[p.i]
		if c == '"' {
			p.i++
			return b.String(), nil
		}
		if c == '\\' {
			p.i++
			if p.i >= len(p.s) {
				return "", jsonUnexpectedEnd()
			}
			esc := p.s[p.i]
			switch esc {
			case '"', '\\', '/':
				b.WriteByte(esc)
				p.i++
			case 'b':
				b.WriteByte('\b')
				p.i++
			case 'f':
				b.WriteByte('\f')
				p.i++
			case 'n':
				b.WriteByte('\n')
				p.i++
			case 'r':
				b.WriteByte('\r')
				p.i++
			case 't':
				b.WriteByte('\t')
				p.i++
			case 'u':
				p.i++
				u, err := p.parseHex4()
				if err != nil {
					return "", err
				}
				if u >= 0xD800 && u <= 0xDBFF && p.i+6 <= len(p.s) &&
					p.s[p.i] == '\\' && p.s[p.i+1] == 'u' {
					save := p.i
					p.i += 2
					lo, lerr := p.parseHex4()
					if lerr == nil && lo >= 0xDC00 && lo <= 0xDFFF {
						r := utf16.DecodeRune(rune(u), rune(lo))
						b.WriteRune(r)
						continue
					}
					p.i = save
				}
				if u >= 0xD800 && u <= 0xDFFF {
					b.WriteRune('\uFFFD')
				} else {
					b.WriteRune(rune(u))
				}
			default:
				return "", jsonErrAt("Bad escaped character in JSON", p.s, p.i)
			}
			continue
		}
		if c < 0x20 {
			return "", jsonErrAt("Bad control character in string literal in JSON", p.s, p.i)
		}
		if c < utf8.RuneSelf {
			b.WriteByte(c)
			p.i++
			continue
		}
		r, size := p.currentRune()
		b.WriteRune(r)
		p.i += size
	}
}

func (p *trichJSONParser) parseHex4() (uint16, error) {
	var value uint16
	for k := 0; k < 4; k++ {
		if p.i >= len(p.s) {
			return 0, jsonErrAt("Bad Unicode escape in JSON", p.s, p.i)
		}
		c := p.s[p.i]
		var digit uint16
		switch {
		case c >= '0' && c <= '9':
			digit = uint16(c - '0')
		case c >= 'a' && c <= 'f':
			digit = uint16(c-'a') + 10
		case c >= 'A' && c <= 'F':
			digit = uint16(c-'A') + 10
		default:
			return 0, jsonErrAt("Bad Unicode escape in JSON", p.s, p.i)
		}
		value = value*16 + digit
		p.i++
	}
	return value, nil
}

func (p *trichJSONParser) parseNumber() (float64, error) {
	start := p.i
	if p.s[p.i] == '-' {
		p.i++
		if p.i >= len(p.s) || p.s[p.i] < '0' || p.s[p.i] > '9' {
			return 0, jsonErrAt("No number after minus sign in JSON", p.s, p.i)
		}
	}
	if p.s[p.i] == '0' {
		p.i++
		if p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			return 0, jsonErrAt("Unexpected number in JSON", p.s, p.i)
		}
	} else {
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		if p.i >= len(p.s) || p.s[p.i] < '0' || p.s[p.i] > '9' {
			return 0, jsonErrAt("Unterminated fractional number in JSON", p.s, p.i)
		}
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if p.i >= len(p.s) || p.s[p.i] < '0' || p.s[p.i] > '9' {
			return 0, jsonErrAt("Exponent part is missing a number in JSON", p.s, p.i)
		}
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
	}
	text := p.s[start:p.i]
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); !ok || ne.Err != strconv.ErrRange {
			return 0, jsonUnexpectedToken(p.s, start, rune(p.s[start]))
		}
	}
	if f == 0 || math.IsNaN(f) {
		f = 0
	}
	return f, nil
}

func (p *trichJSONParser) parseObject() (jsVal, error) {
	p.i++ // {
	obj := jsVal{kind: jsObject, obj: []jsMember{}}
	p.skipWS()
	if p.i >= len(p.s) {
		return jsVal{}, jsonErrAt("Expected property name or '}' in JSON", p.s, p.i)
	}
	if p.s[p.i] == '}' {
		p.i++
		return obj, nil
	}
	afterComma := false
	for {
		if p.s[p.i] != '"' {
			msg := "Expected property name or '}' in JSON"
			if afterComma {
				msg = "Expected double-quoted property name in JSON"
			}
			if p.i < len(p.s) && p.s[p.i] == '}' && !afterComma {
				p.i++
				return obj, nil
			}
			return jsVal{}, jsonErrAt(msg, p.s, p.i)
		}
		key, err := p.parseString()
		if err != nil {
			return jsVal{}, err
		}
		p.skipWS()
		if p.i >= len(p.s) || p.s[p.i] != ':' {
			return jsVal{}, jsonErrAt("Expected ':' after property name in JSON", p.s, p.i)
		}
		p.i++
		val, err := p.parseValue()
		if err != nil {
			return jsVal{}, err
		}
		obj.set(key, val)
		p.skipWS()
		if p.i >= len(p.s) {
			return jsVal{}, jsonErrAt("Expected ',' or '}' after property value in JSON", p.s, p.i)
		}
		if p.s[p.i] == '}' {
			p.i++
			return obj, nil
		}
		if p.s[p.i] != ',' {
			return jsVal{}, jsonErrAt("Expected ',' or '}' after property value in JSON", p.s, p.i)
		}
		p.i++
		afterComma = true
		p.skipWS()
		if p.i >= len(p.s) || p.s[p.i] != '"' {
			return jsVal{}, jsonErrAt("Expected double-quoted property name in JSON", p.s, p.i)
		}
	}
}

func (p *trichJSONParser) parseArray() (jsVal, error) {
	p.i++ // [
	arr := jsVal{kind: jsArray, arr: []jsVal{}}
	p.skipWS()
	if p.i >= len(p.s) {
		return jsVal{}, jsonUnexpectedEnd()
	}
	if p.s[p.i] == ']' {
		p.i++
		return arr, nil
	}
	for {
		val, err := p.parseValue()
		if err != nil {
			return jsVal{}, err
		}
		arr.arr = append(arr.arr, val)
		p.skipWS()
		if p.i >= len(p.s) {
			return jsVal{}, jsonErrAt("Expected ',' or ']' after array element in JSON", p.s, p.i)
		}
		if p.s[p.i] == ']' {
			p.i++
			return arr, nil
		}
		if p.s[p.i] != ',' {
			return jsVal{}, jsonErrAt("Expected ',' or ']' after array element in JSON", p.s, p.i)
		}
		p.i++
		p.skipWS()
		if p.i >= len(p.s) {
			return jsVal{}, jsonUnexpectedEnd()
		}
		if p.s[p.i] == ']' {
			r, _ := p.currentRune()
			return jsVal{}, jsonUnexpectedToken(p.s, p.i, r)
		}
	}
}
