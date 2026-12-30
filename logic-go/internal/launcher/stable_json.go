package launcher

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// compareJSStrings mirrors JavaScript string ordering (`a < b`), which
// compares UTF-16 code units rather than UTF-8 bytes.
func jsUTF16Units(s string) []uint16 {
	units := make([]uint16, 0, len(s))
	for i := 0; i < len(s); {
		r, size := decodeWTF8Unit(s, i)
		i += size
		if r <= 0xffff {
			units = append(units, uint16(r))
		} else {
			c := uint32(r - 0x10000)
			units = append(units, uint16(0xd800+(c>>10)), uint16(0xdc00+(c&0x3ff)))
		}
	}
	return units
}

func compareJSStrings(a, b string) int {
	ua := jsUTF16Units(a)
	ub := jsUTF16Units(b)
	n := len(ua)
	if len(ub) < n {
		n = len(ub)
	}
	for i := 0; i < n; i++ {
		if ua[i] < ub[i] {
			return -1
		}
		if ua[i] > ub[i] {
			return 1
		}
	}
	if len(ua) < len(ub) {
		return -1
	}
	if len(ua) > len(ub) {
		return 1
	}
	return 0
}

func sortJSStrings(items []string) {
	sort.SliceStable(items, func(i, j int) bool {
		return compareJSStrings(items[i], items[j]) < 0
	})
}

// jsonString quotes a Go string as JSON without HTML escaping, matching
// JavaScript JSON.stringify for ordinary values.
func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x80 {
			i++
			switch c {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if c < 0x20 {
					fmt.Fprintf(&b, `\u%04x`, c)
				} else {
					b.WriteByte(c)
				}
			}
			continue
		}
		r, size := decodeWTF8Unit(s, i)
		if r == utf8.RuneError && size == 1 {
			b.WriteRune(utf8.RuneError)
			i++
			continue
		}
		if r >= 0xd800 && r <= 0xdfff {
			fmt.Fprintf(&b, `\u%04x`, r)
			i += size
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

// decodeWTF8Unit decodes one UTF-8/WTF-8 unit. WTF-8 encodes an unpaired
// surrogate code point as its 3-byte UTF-8 form (ED A0..BF 80..BF) so JSON
// strings with lone \uD800-style escapes preserve the JS string value.
func decodeWTF8Unit(s string, i int) (rune, int) {
	if i+2 < len(s) && s[i] == 0xed && s[i+1] >= 0xa0 && s[i+1] <= 0xbf &&
		s[i+2] >= 0x80 && s[i+2] <= 0xbf {
		code := 0xd000 | int(s[i]&0x0f)<<12 | int(s[i+1]&0x3f)<<6 | int(s[i+2]&0x3f)
		return rune(code), 3
	}
	return utf8.DecodeRuneInString(s[i:])
}

func jsNumberString(v any) (string, bool) {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case float32:
		f = float64(n)
	case int:
		return strconv.Itoa(n), true
	case int64:
		return strconv.FormatInt(n, 10), true
	case int32:
		return strconv.FormatInt(int64(n), 10), true
	case uint64:
		return strconv.FormatUint(n, 10), true
	case json.Number:
		parsed, err := strconv.ParseFloat(string(n), 64)
		if err != nil {
			return "", false
		}
		f = parsed
	default:
		return "", false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", false
	}
	if f == 0 {
		return "0", true
	}
	abs := math.Abs(f)
	if abs >= 1e21 || abs < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		// Go formats exponents as e-07; JavaScript uses e-7.
		if i := strings.IndexAny(s, "eE"); i >= 0 {
			mant := s[:i]
			exp := s[i+1:]
			sign := ""
			if len(exp) > 0 && (exp[0] == '+' || exp[0] == '-') {
				sign = exp[:1]
				exp = exp[1:]
			}
			exp = strings.TrimLeft(exp, "0")
			if exp == "" {
				exp = "0"
			}
			s = mant + "e" + sign + exp
		}
		return s, true
	}
	if math.Trunc(f) == f && abs < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64), true
	}
	return strconv.FormatFloat(f, 'f', -1, 64), true
}

// stableStringify matches bin/trich-init.mjs stableStringify and
// trich-profile-config.mjs: object keys sorted, JSON strings unescaped HTML,
// compact separators.
func stableStringify(v any) string {
	var b strings.Builder
	writeStable(&b, v)
	return b.String()
}

func writeStable(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		b.WriteString(jsonString(x))
	case json.Number, float64, float32, int, int64, int32, uint64:
		if s, ok := jsNumberString(x); ok {
			b.WriteString(s)
		} else {
			b.WriteString("null")
		}
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeStable(b, item)
		}
		b.WriteByte(']')
	case []string:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(jsonString(item))
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sortJSStrings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(jsonString(k))
			b.WriteByte(':')
			writeStable(b, x[k])
		}
		b.WriteByte('}')
	case map[string]string:
		m := make(map[string]any, len(x))
		for k, val := range x {
			m[k] = val
		}
		writeStable(b, m)
	default:
		// Fall back to JSON encoding for typed structs/slices; still stable
		// for launcher-produced maps.
		raw, err := json.Marshal(x)
		if err != nil {
			b.WriteString("null")
			return
		}
		var generic any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&generic); err != nil {
			b.WriteString("null")
			return
		}
		writeStable(b, generic)
	}
}

func jsonClone(v any, depth int, maxDepth int) (any, bool) {
	switch x := v.(type) {
	case nil, string, bool:
		return x, true
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		if f == 0 {
			return json.Number("0"), true
		}
		return x, true
	case float64, float32, int, int64, int32, uint64:
		return x, true
	}
	if maxDepth > 0 && depth > maxDepth {
		return nil, false
	}
	switch x := v.(type) {
	case []any:
		out := make([]any, 0, len(x))
		for _, item := range x {
			cloned, ok := jsonClone(item, depth+1, maxDepth)
			if !ok {
				return nil, false
			}
			out = append(out, cloned)
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			cloned, ok := jsonClone(val, depth+1, maxDepth)
			if !ok {
				return nil, false
			}
			out[k] = cloned
		}
		return out, true
	default:
		return nil, false
	}
}

func safeString(v any, max int) (string, bool) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > max || hasControl(s) {
		return "", false
	}
	return s, true
}

func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}

func parseJSONUseNumber(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("trailing JSON")
		}
		return nil, err
	}
	return v, nil
}
