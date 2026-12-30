package logic

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

// trich-dev is a Go port of the former bin/trich-dev.mjs Node CLI. This file
// contains a small ordered JSON value model and JS-compatible scalar helpers
// so status/watch parsing, iteration order, null handling, and rendering keep
// parity with the reference implementation.

type jsKind int

const (
	jsNull jsKind = iota
	jsBool
	jsNumber
	jsString
	jsArray
	jsObject
)

type jsMember struct {
	Key string
	Val jsVal
}

type jsVal struct {
	kind  jsKind
	boolv bool
	num   float64
	str   string
	arr   []jsVal
	obj   []jsMember
}

func (v jsVal) get(key string) (jsVal, bool) {
	if v.kind != jsObject {
		return jsVal{}, false
	}
	for _, m := range v.obj {
		if m.Key == key {
			return m.Val, true
		}
	}
	return jsVal{}, false
}

func (v *jsVal) set(key string, val jsVal) {
	for i := range v.obj {
		if v.obj[i].Key == key {
			v.obj[i].Val = val
			return
		}
	}
	v.obj = append(v.obj, jsMember{Key: key, Val: val})
}

func jsTruthy(v jsVal) bool {
	switch v.kind {
	case jsNull:
		return false
	case jsBool:
		return v.boolv
	case jsNumber:
		return v.num != 0 && !math.IsNaN(v.num)
	case jsString:
		return v.str != ""
	default:
		return true
	}
}

func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\uFEFF'
	})
}

func jsStringValue(v jsVal) string {
	switch v.kind {
	case jsNull:
		return "null"
	case jsBool:
		if v.boolv {
			return "true"
		}
		return "false"
	case jsNumber:
		if math.IsNaN(v.num) {
			return "NaN"
		}
		if math.IsInf(v.num, 1) {
			return "Infinity"
		}
		if math.IsInf(v.num, -1) {
			return "-Infinity"
		}
		return jsNumberString(v.num)
	case jsString:
		return v.str
	case jsArray:
		parts := make([]string, len(v.arr))
		for i, item := range v.arr {
			if item.kind == jsNull {
				parts[i] = ""
			} else {
				parts[i] = jsStringValue(item)
			}
		}
		return strings.Join(parts, ",")
	default:
		return "[object Object]"
	}
}

func jsNumberString(f float64) string {
	if math.IsNaN(f) {
		return "NaN"
	}
	if math.IsInf(f, 1) {
		return "Infinity"
	}
	if math.IsInf(f, -1) {
		return "-Infinity"
	}
	if f == 0 {
		return "0"
	}
	abs := math.Abs(f)
	if abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	// Go writes at least two exponent digits (1e-07); JS writes 1e-7.
	if i := strings.IndexByte(s, 'e'); i >= 0 {
		head, exp := s[:i], s[i+1:]
		sign := ""
		if len(exp) > 0 && (exp[0] == '+' || exp[0] == '-') {
			sign, exp = exp[:1], exp[1:]
		}
		exp = strings.TrimLeft(exp, "0")
		if exp == "" {
			exp = "0"
		}
		s = head + "e" + sign + exp
	}
	return s
}

func jsParseNumber(s string) (float64, bool) {
	text := jsTrim(s)
	if text == "" {
		return 0, true
	}
	lower := strings.ToLower(text)
	if strings.HasPrefix(lower, "0x") || strings.HasPrefix(lower, "0b") || strings.HasPrefix(lower, "0o") {
		base := 16
		switch lower[1] {
		case 'b':
			base = 2
		case 'o':
			base = 8
		}
		u, err := strconv.ParseUint(text[2:], base, 64)
		if err != nil {
			return math.NaN(), false
		}
		f := float64(u)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f, false
		}
		return math.NaN(), false
	}
	return f, !math.IsNaN(f) && !math.IsInf(f, 0)
}

func jsQuoteString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

func jsStringifyVal(v jsVal) string {
	switch v.kind {
	case jsNull:
		return "null"
	case jsBool:
		if v.boolv {
			return "true"
		}
		return "false"
	case jsNumber:
		if math.IsNaN(v.num) || math.IsInf(v.num, 0) {
			return "null"
		}
		return jsNumberString(v.num)
	case jsString:
		return jsQuoteString(v.str)
	case jsArray:
		parts := make([]string, len(v.arr))
		for i, item := range v.arr {
			parts[i] = jsStringifyVal(item)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case jsObject:
		parts := make([]string, 0, len(v.obj))
		for _, m := range v.obj {
			parts = append(parts, jsQuoteString(m.Key)+":"+jsStringifyVal(m.Val))
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	return "null"
}

func jsValToAny(v jsVal) any {
	switch v.kind {
	case jsNull:
		return nil
	case jsBool:
		return v.boolv
	case jsNumber:
		return v.num
	case jsString:
		return v.str
	case jsArray:
		out := make([]any, len(v.arr))
		for i, item := range v.arr {
			out[i] = jsValToAny(item)
		}
		return out
	case jsObject:
		out := map[string]any{}
		for _, m := range v.obj {
			out[m.Key] = jsValToAny(m.Val)
		}
		return out
	}
	return nil
}

func shrinkText(value string, maxChars int) string {
	text := strings.Join(strings.Fields(value), " ")
	units := utf16.Encode([]rune(text))
	if len(units) > maxChars {
		keep := maxChars - 1
		if keep < 0 {
			keep = 0
		}
		units = units[:keep]
		return string(utf16.Decode(units)) + "…"
	}
	return text
}
