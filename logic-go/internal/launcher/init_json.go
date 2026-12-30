package launcher

import (
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// parseInitJSON is a small JSON parser matching JSON.parse for declarative
// init.json input. encoding/json cannot represent unpaired UTF-16 surrogate
// escapes (\uD800..) because Go strings are UTF-8; this parser preserves them
// in WTF-8 bytes so validation/output matches the JS reference (JSON.stringify
// escapes them again as \udxxx).
func parseInitJSON(data []byte) (any, error) {
	p := &initJSONParser{data: data}
	p.skipWS()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.skipWS()
	if p.i != len(p.data) {
		return nil, errors.New("trailing JSON")
	}
	return v, nil
}

type initJSONParser struct {
	data []byte
	i    int
}

func (p *initJSONParser) skipWS() {
	for p.i < len(p.data) {
		switch p.data[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *initJSONParser) value() (any, error) {
	if p.i >= len(p.data) {
		return nil, errors.New("unexpected end of JSON")
	}
	switch p.data[p.i] {
	case '{':
		return p.object()
	case '[':
		return p.array()
	case '"':
		s, err := p.string()
		if err != nil {
			return nil, err
		}
		return s, nil
	case 't':
		if p.literal("true") {
			return true, nil
		}
		return nil, errors.New("invalid literal")
	case 'f':
		if p.literal("false") {
			return false, nil
		}
		return nil, errors.New("invalid literal")
	case 'n':
		if p.literal("null") {
			return nil, nil
		}
		return nil, errors.New("invalid literal")
	default:
		if p.data[p.i] == '-' || (p.data[p.i] >= '0' && p.data[p.i] <= '9') {
			return p.number()
		}
		return nil, errors.New("unexpected JSON token")
	}
}

func (p *initJSONParser) literal(lit string) bool {
	if p.i+len(lit) > len(p.data) || string(p.data[p.i:p.i+len(lit)]) != lit {
		return false
	}
	p.i += len(lit)
	return true
}

func (p *initJSONParser) object() (any, error) {
	p.i++ // {
	out := map[string]any{}
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == '}' {
		p.i++
		return out, nil
	}
	for {
		p.skipWS()
		if p.i >= len(p.data) || p.data[p.i] != '"' {
			return nil, errors.New("expected object key")
		}
		key, err := p.string()
		if err != nil {
			return nil, err
		}
		p.skipWS()
		if p.i >= len(p.data) || p.data[p.i] != ':' {
			return nil, errors.New("expected colon")
		}
		p.i++
		p.skipWS()
		val, err := p.value()
		if err != nil {
			return nil, err
		}
		out[key] = val
		p.skipWS()
		if p.i >= len(p.data) {
			return nil, errors.New("unexpected end of object")
		}
		if p.data[p.i] == ',' {
			p.i++
			continue
		}
		if p.data[p.i] == '}' {
			p.i++
			return out, nil
		}
		return nil, errors.New("expected object separator")
	}
}

func (p *initJSONParser) array() (any, error) {
	p.i++ // [
	out := []any{}
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == ']' {
		p.i++
		return out, nil
	}
	for {
		p.skipWS()
		val, err := p.value()
		if err != nil {
			return nil, err
		}
		out = append(out, val)
		p.skipWS()
		if p.i >= len(p.data) {
			return nil, errors.New("unexpected end of array")
		}
		if p.data[p.i] == ',' {
			p.i++
			continue
		}
		if p.data[p.i] == ']' {
			p.i++
			return out, nil
		}
		return nil, errors.New("expected array separator")
	}
}

func (p *initJSONParser) number() (any, error) {
	start := p.i
	if p.data[p.i] == '-' {
		p.i++
		if p.i >= len(p.data) {
			return nil, errors.New("invalid number")
		}
	}
	if p.data[p.i] == '0' {
		p.i++
	} else if p.data[p.i] >= '1' && p.data[p.i] <= '9' {
		p.i++
		for p.i < len(p.data) && p.data[p.i] >= '0' && p.data[p.i] <= '9' {
			p.i++
		}
	} else {
		return nil, errors.New("invalid number")
	}
	if p.i < len(p.data) && p.data[p.i] == '.' {
		p.i++
		if p.i >= len(p.data) || p.data[p.i] < '0' || p.data[p.i] > '9' {
			return nil, errors.New("invalid fraction")
		}
		for p.i < len(p.data) && p.data[p.i] >= '0' && p.data[p.i] <= '9' {
			p.i++
		}
	}
	if p.i < len(p.data) && (p.data[p.i] == 'e' || p.data[p.i] == 'E') {
		p.i++
		if p.i < len(p.data) && (p.data[p.i] == '+' || p.data[p.i] == '-') {
			p.i++
		}
		if p.i >= len(p.data) || p.data[p.i] < '0' || p.data[p.i] > '9' {
			return nil, errors.New("invalid exponent")
		}
		for p.i < len(p.data) && p.data[p.i] >= '0' && p.data[p.i] <= '9' {
			p.i++
		}
	}
	return json.Number(string(p.data[start:p.i])), nil
}

func (p *initJSONParser) string() (string, error) {
	p.i++ // opening quote
	out := make([]byte, 0, 32)
	for p.i < len(p.data) {
		c := p.data[p.i]
		if c == '"' {
			p.i++
			return string(out), nil
		}
		if c == '\\' {
			p.i++
			if p.i >= len(p.data) {
				return "", errors.New("unterminated escape")
			}
			esc := p.data[p.i]
			switch esc {
			case '"', '\\', '/':
				out = append(out, esc)
				p.i++
			case 'b':
				out = append(out, '\b')
				p.i++
			case 'f':
				out = append(out, '\f')
				p.i++
			case 'n':
				out = append(out, '\n')
				p.i++
			case 'r':
				out = append(out, '\r')
				p.i++
			case 't':
				out = append(out, '\t')
				p.i++
			case 'u':
				hi, ok := p.hex4(p.i + 1)
				if !ok {
					return "", errors.New("invalid unicode escape")
				}
				p.i += 5
				if hi >= 0xd800 && hi <= 0xdbff {
					if p.i+5 < len(p.data) && p.data[p.i] == '\\' && p.data[p.i+1] == 'u' {
						if lo, ok := p.hex4(p.i + 2); ok && lo >= 0xdc00 && lo <= 0xdfff {
							r := rune(0x10000 + ((hi - 0xd800) << 10) + (lo - 0xdc00))
							out = utf8.AppendRune(out, r)
							p.i += 6
							continue
						}
					}
					out = appendWTF8Surrogate(out, hi)
				} else if hi >= 0xdc00 && hi <= 0xdfff {
					out = appendWTF8Surrogate(out, hi)
				} else {
					out = utf8.AppendRune(out, rune(hi))
				}
			default:
				return "", errors.New("invalid escape")
			}
			continue
		}
		if c < 0x20 {
			return "", errors.New("unescaped control character")
		}
		if c < 0x80 {
			out = append(out, c)
			p.i++
			continue
		}
		r, size := utf8.DecodeRune(p.data[p.i:])
		if r == utf8.RuneError && size == 1 {
			out = utf8.AppendRune(out, utf8.RuneError)
			p.i++
			continue
		}
		out = append(out, p.data[p.i:p.i+size]...)
		p.i += size
	}
	return "", errors.New("unterminated string")
}

func (p *initJSONParser) hex4(from int) (int, bool) {
	if from+4 > len(p.data) {
		return 0, false
	}
	v := 0
	for j := 0; j < 4; j++ {
		c := p.data[from+j]
		v <<= 4
		switch {
		case c >= '0' && c <= '9':
			v += int(c - '0')
		case c >= 'a' && c <= 'f':
			v += int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v += int(c-'A') + 10
		default:
			return 0, false
		}
	}
	return v, true
}

func appendWTF8Surrogate(out []byte, unit int) []byte {
	return append(out,
		byte(0xe0|(unit>>12)&0x0f),
		byte(0x80|(unit>>6)&0x3f),
		byte(0x80|unit&0x3f))
}
