package logic

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSessionSearchQueryTermsAndEscaping(t *testing.T) {
	terms := parseSessionSearchTerms("  Hello   WORLD\thello  ")
	if len(terms) != 2 || terms[0] != "Hello" || terms[1] != "WORLD" {
		t.Fatalf("terms mismatch: %#v", terms)
	}
	if expr := buildSessionSearchMatchExpr(terms); expr != `"Hello"* AND "WORLD"*` {
		t.Fatalf("match expr mismatch: %s", expr)
	}
	if got := buildSessionSearchMatchExpr([]string{`a"b`, `x OR y`}); got != `"a""b"* AND "x OR y"*` {
		t.Fatalf("quote/operator escaping mismatch: %s", got)
	}
	// Punctuation-only and control-only queries produce no terms; callers can
	// return an empty complete result without feeding FTS syntax.
	for _, q := range []string{"!!! ???", "\x00\x01", "   ", `"`, `* : - ^`} {
		if got := parseSessionSearchTerms(q); len(got) != 0 {
			t.Fatalf("unexpected terms for %q: %#v", q, got)
		}
	}
	// Term count cap and Unicode terms preserved.
	var many []string
	for i := 0; i < sessionSearchMaxQueryTerms+10; i++ {
		many = append(many, "term"+strings.Repeat("a", i%3))
	}
	if got := parseSessionSearchTerms(strings.Join(many, " ")); len(got) > sessionSearchMaxQueryTerms {
		t.Fatalf("term cap exceeded: %d", len(got))
	}
	if got := parseSessionSearchTerms("你好世界 café"); len(got) != 2 || got[0] != "你好世界" || got[1] != "café" {
		t.Fatalf("unicode terms mismatch: %#v", got)
	}
}

func TestSessionSearchCleanRedactAndBounds(t *testing.T) {
	clean := sessionSearchCleanText("  Alpha\x00Session\nnext\tline  ", 240)
	if clean != "Alpha Session next line" {
		t.Fatalf("clean text mismatch: %q", clean)
	}
	// Invalid UTF-8 is made valid and truncated on a rune boundary.
	trunc := sessionSearchCleanText(strings.Repeat("é", 20), 9)
	if len(trunc) > 9 || !utf8.ValidString(trunc) || utf8.RuneCountInString(trunc) != 4 {
		t.Fatalf("rune-safe truncation mismatch: %q (%d)", trunc, len(trunc))
	}
	bad := sessionSearchCleanText("ok\xff\xfetail", 80)
	if !utf8.ValidString(bad) || strings.ContainsRune(bad, utf8.RuneError) {
		t.Fatalf("invalid UTF-8 not cleaned: %q", bad)
	}
	// Response-facing redaction hides credential-like substrings while
	// preserving ordinary words/title text.
	red := sessionSearchSafeText("note password=HUNTER2 token: abc123 Bearer LEAK_BEARER https://user:pass@host/x sk-abcdefghij", 240)
	for _, bad := range []string{"HUNTER2", "abc123", "LEAK_BEARER", "user:pass", "sk-abcdefghij"} {
		if strings.Contains(red, bad) {
			t.Fatalf("redaction leaked %q in %q", bad, red)
		}
	}
	if !strings.Contains(red, "note") || !strings.Contains(red, "[redacted]") {
		t.Fatalf("redaction removed safe text: %q", red)
	}
	meta := sessionSearchMetaText("Title", "ses_1", "ses_parent", "build", "/work", "closed", "first", "last")
	if len(meta) > sessionSearchMaxMetaBytes || !strings.Contains(meta, "ses_1") || strings.ContainsRune(meta, 0) {
		t.Fatalf("meta text mismatch: %q", meta)
	}
}
