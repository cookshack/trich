package logic

import (
	"bytes"
	"fmt"
)

type JsonKind int

const (
	JSONNull JsonKind = iota
	JSONBool
	JSONNumber
	JSONString
	JSONArray
	JSONObject
)

type JsonPair struct {
	Key string
	Val *JsonVal
}

type JsonVal struct {
	Kind    JsonKind
	Str     string
	Boolean bool
	Items   []*JsonVal
	Pairs   []JsonPair
}

type jsonParser struct {
	s   string
	pos int
	err string
}

func (p *jsonParser) setErr(msg string) {
	if p.err == "" {
		p.err = msg
	}
}

func (p *jsonParser) skipWS() {
	for p.pos < len(p.s) {
		ch := p.s[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			p.pos++
		} else {
			break
		}
	}
}

func (p *jsonParser) parseHex4() (uint64, bool) {
	var cp uint64
	for i := 0; i < 4; i++ {
		if p.pos >= len(p.s) {
			return 0, false
		}
		d := hexDigit(int(p.s[p.pos]))
		if d < 0 {
			return 0, false
		}
		cp = (cp << 4) | uint64(d)
		p.pos++
	}
	return cp, true
}

func (p *jsonParser) parseStringRaw() (string, bool) {
	var b []byte
	if p.pos >= len(p.s) || p.s[p.pos] != '"' {
		p.setErr("expected string")
		return "", false
	}
	p.pos++
	for {
		if p.pos >= len(p.s) {
			p.setErr("unterminated string")
			return "", false
		}
		ch := p.s[p.pos]
		p.pos++
		if ch == '"' {
			break
		}
		if ch == '\\' {
			if p.pos >= len(p.s) {
				p.setErr("unterminated escape")
				return "", false
			}
			esc := p.s[p.pos]
			p.pos++
			switch esc {
			case '"':
				b = append(b, '"')
			case '\\':
				b = append(b, '\\')
			case '/':
				b = append(b, '/')
			case 'b':
				b = append(b, '\b')
			case 'f':
				b = append(b, '\f')
			case 'n':
				b = append(b, '\n')
			case 'r':
				b = append(b, '\r')
			case 't':
				b = append(b, '\t')
			case 'u':
				cp, ok := p.parseHex4()
				if !ok {
					p.setErr("invalid unicode escape")
					return "", false
				}
				if cp >= 0xd800 && cp <= 0xdbff {
					if p.pos+1 >= len(p.s) || p.s[p.pos] != '\\' || p.s[p.pos+1] != 'u' {
						p.setErr("lone high surrogate")
						return "", false
					}
					p.pos += 2
					lo, ok := p.parseHex4()
					if !ok || lo < 0xdc00 || lo > 0xdfff {
						p.setErr("invalid low surrogate")
						return "", false
					}
					cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
				} else if cp >= 0xdc00 && cp <= 0xdfff {
					p.setErr("lone low surrogate")
					return "", false
				}
				b = appendUTF8Bytes(b, cp)
			default:
				p.setErr("unknown string escape")
				return "", false
			}
			continue
		}
		if ch < 0x20 {
			p.setErr("control character in string")
			return "", false
		}
		b = append(b, ch)
	}
	return string(b), true
}

func (p *jsonParser) parseNumberRaw() (string, bool) {
	start := p.pos
	if p.pos < len(p.s) && p.s[p.pos] == '-' {
		p.pos++
	}
	if p.pos >= len(p.s) || p.s[p.pos] < '0' || p.s[p.pos] > '9' {
		p.setErr("invalid number")
		return "", false
	}
	for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
		p.pos++
	}
	if p.pos < len(p.s) && p.s[p.pos] == '.' {
		p.pos++
		if p.pos >= len(p.s) || p.s[p.pos] < '0' || p.s[p.pos] > '9' {
			p.setErr("invalid number")
			return "", false
		}
		for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
			p.pos++
		}
	}
	if p.pos < len(p.s) && (p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.s) && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
			p.pos++
		}
		if p.pos >= len(p.s) || p.s[p.pos] < '0' || p.s[p.pos] > '9' {
			p.setErr("invalid number")
			return "", false
		}
		for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
			p.pos++
		}
	}
	return p.s[start:p.pos], true
}

func (p *jsonParser) parseValue() *JsonVal {
	p.skipWS()
	if p.pos >= len(p.s) {
		p.setErr("unexpected end of input")
		return nil
	}
	ch := p.s[p.pos]
	if ch == '{' {
		obj := &JsonVal{Kind: JSONObject}
		p.pos++
		p.skipWS()
		if p.pos < len(p.s) && p.s[p.pos] == '}' {
			p.pos++
			return obj
		}
		for {
			p.skipWS()
			key, ok := p.parseStringRaw()
			if !ok {
				return nil
			}
			p.skipWS()
			if p.pos >= len(p.s) || p.s[p.pos] != ':' {
				p.setErr("expected ':' after object key")
				return nil
			}
			p.pos++
			val := p.parseValue()
			if val == nil {
				return nil
			}
			obj.Pairs = append(obj.Pairs, JsonPair{Key: key, Val: val})
			p.skipWS()
			if p.pos < len(p.s) && p.s[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.pos < len(p.s) && p.s[p.pos] == '}' {
				p.pos++
				return obj
			}
			p.setErr("expected ',' or '}' in object")
			return nil
		}
	}
	if ch == '[' {
		arr := &JsonVal{Kind: JSONArray}
		p.pos++
		p.skipWS()
		if p.pos < len(p.s) && p.s[p.pos] == ']' {
			p.pos++
			return arr
		}
		for {
			item := p.parseValue()
			if item == nil {
				return nil
			}
			arr.Items = append(arr.Items, item)
			p.skipWS()
			if p.pos < len(p.s) && p.s[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.pos < len(p.s) && p.s[p.pos] == ']' {
				p.pos++
				return arr
			}
			p.setErr("expected ',' or ']' in array")
			return nil
		}
	}
	if ch == '"' {
		s, ok := p.parseStringRaw()
		if !ok {
			return nil
		}
		return &JsonVal{Kind: JSONString, Str: s}
	}
	if ch == '-' || (ch >= '0' && ch <= '9') {
		raw, ok := p.parseNumberRaw()
		if !ok {
			return nil
		}
		return &JsonVal{Kind: JSONNumber, Str: raw}
	}
	if p.pos+4 <= len(p.s) && p.s[p.pos:p.pos+4] == "true" {
		p.pos += 4
		return &JsonVal{Kind: JSONBool, Boolean: true}
	}
	if p.pos+5 <= len(p.s) && p.s[p.pos:p.pos+5] == "false" {
		p.pos += 5
		return &JsonVal{Kind: JSONBool, Boolean: false}
	}
	if p.pos+4 <= len(p.s) && p.s[p.pos:p.pos+4] == "null" {
		p.pos += 4
		return &JsonVal{Kind: JSONNull}
	}
	p.setErr("unexpected character")
	return nil
}

func jsonParseText(text string) (*JsonVal, string) {
	p := &jsonParser{s: text}
	v := p.parseValue()
	if v == nil {
		return nil, p.err
	}
	p.skipWS()
	if p.pos != len(p.s) {
		p.setErr("trailing data after JSON value")
		return nil, p.err
	}
	return v, ""
}

func jsonGet(obj *JsonVal, key string) *JsonVal {
	if obj == nil || obj.Kind != JSONObject {
		return nil
	}
	for _, pair := range obj.Pairs {
		if pair.Key == key {
			return pair.Val
		}
	}
	return nil
}

func jsonStringBytes(dst []byte, s string) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '"':
			dst = append(dst, '\\', '"')
		case '\\':
			dst = append(dst, '\\', '\\')
		case '\b':
			dst = append(dst, '\\', 'b')
		case '\f':
			dst = append(dst, '\\', 'f')
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r':
			dst = append(dst, '\\', 'r')
		case '\t':
			dst = append(dst, '\\', 't')
		default:
			if ch < 0x20 {
				dst = append(dst, fmt.Sprintf("\\u%04x", int(ch))...)
			} else {
				dst = append(dst, ch)
			}
		}
	}
	dst = append(dst, '"')
	return dst
}

func jsonString(s string) string {
	var b bytes.Buffer
	b.Write(jsonStringBytes(nil, s))
	return b.String()
}

/* ------------------------------------------------------------------------- */
/* Protocol event conversion */

func eventNodeFromJSON(event *JsonVal) (*SxNode, string) {
	if event == nil || event.Kind != JSONArray {
		return nil, "event must be a JSON array"
	}
	if len(event.Items) == 0 {
		return nil, "event array is empty"
	}
	if event.Items[0].Kind != JSONString {
		return nil, "event array must start with a string name"
	}
	node := sxList()
	sxAddAtom(node, event.Items[0].Str)
	for i := 1; i < len(event.Items); i++ {
		item := event.Items[i]
		if item.Kind == JSONString {
			if i == 1 && event.Items[0].Str == "inject" {
				sxAddAtom(node, item.Str)
			} else {
				sxAddString(node, item.Str)
			}
		} else if item.Kind == JSONNumber {
			sxAddAtom(node, item.Str)
		} else {
			return nil, "event arguments must be strings or numbers"
		}
	}
	return node, ""
}
