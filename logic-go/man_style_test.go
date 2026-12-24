package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

const styledManScript = `#!/bin/sh
isw=0
hass=0
last=""
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
  [ "$a" = "-s" ] && hass=1
  last="$a"
done
case "$last" in
  styled)
    if [ "$isw" = 1 ]; then printf '/fake/man1/styled.1.gz\n'; exit 0; fi
    printf 'STYLE(1)                      User Commands                     STYLE(1)\n\n'
    printf 'N\bNA\bAM\bME\bE\n\n'
    printf 'D\bDE\bES\bSC\bCR\bRI\bIP\bPT\bTI\bIO\bON\bN\n'
    printf '       normal b\bbo\bol\bld\bd and _\bi_\bt_\ba_\bl and _\bb\bb_\bo\bo_\bt\bt_\bh\bh see printf(3).\n\n'
    printf 'S\bSE\bEE\bE A\bAL\bLS\bSO\bO\n'
    printf '       printf(3), https://example.com/style\n'
    exit 0
    ;;
  sgr)
    if [ "$isw" = 1 ]; then printf '/fake/man1/sgr.1.gz\n'; exit 0; fi
    printf 'SGR(1)                      User Commands                     SGR(1)\n\n'
    printf 'N\bNA\bAM\bME\bE\n'
    printf '       \033[1mbold\033[22m normal \033[3mital\033[23m \033[4munder\033[24m \033[1;4mboth\033[0m \033[31mred\033[39m link(1)\n'
    printf '\nSEE ALSO\n       link(1)\n'
    exit 0
    ;;
  *)
    exit 16
    ;;
esac
`

func manSpans(t *testing.T, r map[string]any) []map[string]any {
	t.Helper()
	raw, ok := r["spans"].([]any)
	if ok == false {
		t.Fatalf("response spans not an array: %v", r)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if ok == false {
			t.Fatalf("span item not object: %v", item)
		}
		out = append(out, m)
	}
	return out
}

func findManSpan(spans []map[string]any, line int, style string, text string, lines []string) map[string]any {
	for _, sp := range spans {
		if int(sp["line"].(float64)) != line {
			continue
		}
		if fmt.Sprint(sp["style"]) != style {
			continue
		}
		start := int(sp["start"].(float64))
		end := int(sp["end"].(float64))
		if start >= 0 && end <= len(lines[line]) && start < end &&
			lines[line][start:end] == text {
			return sp
		}
	}
	return nil
}

func TestManStyledOverstrikeSpansAndLinks(t *testing.T) {
	withFakeMan(t, styledManScript)
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")

	r := manRead(t, svc, ioc, map[string]any{"id": "styled", "op": "man", "page": "styled"})
	if r["ok"] != true || r["status"] != manStatusOK || r["spans_truncated"] != false {
		t.Fatalf("styled man response mismatch: %v", r)
	}
	lines := manLines(t, r)
	text, _ := r["text"].(string)
	if strings.Join(lines, "\n") != text || strings.ContainsRune(text, '\b') ||
		strings.ContainsRune(text, 0x1b) || utf8.ValidString(text) == false {
		t.Fatalf("styled plain text changed: %q", text)
	}
	if len(lines) != 9 || lines[2] != "NAME" || lines[4] != "DESCRIPTION" ||
		lines[7] != "SEE ALSO" {
		t.Fatalf("styled lines/title structure changed: %v", lines)
	}
	spans := manSpans(t, r)
	if len(spans) == 0 {
		t.Fatalf("styled response has no spans")
	}
	if sp := findManSpan(spans, 2, manStyleHeading, "NAME", lines); sp == nil {
		t.Fatalf("missing NAME heading span: %v", spans)
	}
	if sp := findManSpan(spans, 4, manStyleHeading, "DESCRIPTION", lines); sp == nil {
		t.Fatalf("missing DESCRIPTION heading span: %v", spans)
	}
	if sp := findManSpan(spans, 7, manStyleHeading, "SEE ALSO", lines); sp == nil {
		t.Fatalf("missing SEE ALSO heading span: %v", spans)
	}
	if sp := findManSpan(spans, 5, manStyleBold, "bold", lines); sp == nil {
		t.Fatalf("missing bold span: %v", spans)
	}
	if sp := findManSpan(spans, 5, manStyleUnderline, "ital", lines); sp == nil {
		t.Fatalf("missing italic/underline span: %v", spans)
	}
	if sp := findManSpan(spans, 5, manStyleBold+"-"+manStyleUnderline, "both", lines); sp == nil {
		t.Fatalf("missing bold-underline span: %v", spans)
	}
	if sp := findManSpan(spans, 5, manStyleLink, "printf(3)", lines); sp == nil {
		t.Fatalf("missing inline link span: %v", spans)
	}
	if sp := findManSpan(spans, 8, manStyleLink, "printf(3)", lines); sp == nil {
		t.Fatalf("missing footer link span: %v", spans)
	}
	if sp := findManSpan(spans, 8, manStyleLink, "https://example.com/style", lines); sp == nil {
		t.Fatalf("missing URL link span: %v", spans)
	}
	// Normal words are uncovered (implicit normal) and spans remain ordered,
	// non-overlapping, and aligned to line byte offsets.
	for i, sp := range spans {
		line := int(sp["line"].(float64))
		start := int(sp["start"].(float64))
		end := int(sp["end"].(float64))
		if line < 0 || line >= len(lines) || start < 0 || end <= start ||
			end > len(lines[line]) {
			t.Fatalf("span %d out of bounds: %v", i, sp)
		}
		if style := fmt.Sprint(sp["style"]); style != manStyleHeading &&
			style != manStyleLink && !strings.Contains(style, manStyleBold) &&
			!strings.Contains(style, manStyleItalic) &&
			!strings.Contains(style, manStyleUnderline) {
			t.Fatalf("unexpected span style %q", style)
		}
		if sp["color"] != nil && sp["color"] != "" {
			t.Fatalf("overstrike span unexpectedly colored: %v", sp)
		}
	}
	rawSpans, _ := json.Marshal(spans)
	if strings.Contains(string(rawSpans), "STYLE(1)") || strings.Contains(string(rawSpans), "printf(3)") {
		t.Fatalf("style spans leaked page text: %s", string(rawSpans))
	}
}

func TestManStyledSGRColorsAndReset(t *testing.T) {
	withFakeMan(t, styledManScript)
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")

	r := manRead(t, svc, ioc, map[string]any{"id": "sgr", "op": "man", "page": "sgr"})
	if r["ok"] != true || r["spans_truncated"] != false {
		t.Fatalf("sgr man response mismatch: %v", r)
	}
	lines := manLines(t, r)
	spans := manSpans(t, r)
	if sp := findManSpan(spans, 3, manStyleBold, "bold", lines); sp == nil {
		t.Fatalf("missing SGR bold span: %v", spans)
	}
	if sp := findManSpan(spans, 3, manStyleItalic, "ital", lines); sp == nil {
		t.Fatalf("missing SGR italic span: %v", spans)
	}
	if sp := findManSpan(spans, 3, manStyleUnderline, "under", lines); sp == nil {
		t.Fatalf("missing SGR underline span: %v", spans)
	}
	if sp := findManSpan(spans, 3, manStyleBold+"-"+manStyleUnderline, "both", lines); sp == nil {
		t.Fatalf("missing SGR bold-underline span: %v", spans)
	}
	if sp := findManSpan(spans, 3, manStyleNormal, "red", lines); sp == nil || sp["color"] != "red" {
		t.Fatalf("missing SGR red span: %v", spans)
	}
	if sp := findManSpan(spans, 3, manStyleLink, "link(1)", lines); sp == nil {
		t.Fatalf("missing SGR link span: %v", spans)
	}
	raw, _ := json.Marshal(spans)
	if strings.Contains(string(raw), "\x1b") || strings.ContainsRune(fmt.Sprint(r["text"]), 0x1b) {
		t.Fatalf("SGR controls leaked into response: %s", string(raw))
	}
}

func TestManStyleTruncationUTF8AndSpanCaps(t *testing.T) {
	// Direct render path: UTF-8 byte offsets, width cap, trailing style clip.
	raw := "N\bNA\bAM\bME\bE\n" +
		"       \033[1méé\033[0m normal\n"
	res := manResult{Spans: []manSpan{}}
	applyManRendered(&res, raw, false)
	if len(res.Lines) != 2 || res.Lines[0] != "NAME" || res.Lines[1] != "       éé normal" {
		t.Fatalf("direct rendered lines mismatch: %v", res.Lines)
	}
	if res.Text != manPlainText(raw) {
		t.Fatalf("direct rendered text differs from old plain text: %q vs %q",
			res.Text, manPlainText(raw))
	}
	if len(res.Spans) == 0 {
		t.Fatalf("direct render missing spans")
	}
	foundUTF8 := false
	for _, sp := range res.Spans {
		if sp.Line < 0 || sp.Line >= len(res.Lines) || sp.Start < 0 ||
			sp.End <= sp.Start || sp.End > len(res.Lines[sp.Line]) {
			t.Fatalf("direct span out of bounds: %+v", sp)
		}
		if sp.Line == 1 && sp.Style == manStyleBold {
			if res.Lines[1][sp.Start:sp.End] != "éé" {
				t.Fatalf("UTF-8 span mismatch: %q", res.Lines[1][sp.Start:sp.End])
			}
			foundUTF8 = true
		}
	}
	if foundUTF8 == false {
		t.Fatalf("missing UTF-8 bold span: %+v", res.Spans)
	}

	// Width cap clamps spans without changing plain truncation.
	longStyled := "\033[1m" + strings.Repeat("x", 300) + "\033[0m\nshort\n"
	res2 := manResult{Spans: []manSpan{}}
	applyManRendered(&res2, longStyled, false)
	if res2.TruncatedWidth != true || len(res2.Lines) != 2 ||
		len(res2.Lines[0]) != manMaxLineBytes ||
		res2.Lines[0] != truncManUTF8(strings.Repeat("x", 300), manMaxLineBytes) {
		t.Fatalf("styled width truncation mismatch: width=%v line0=%d lines=%d",
			res2.TruncatedWidth, len(res2.Lines[0]), len(res2.Lines))
	}
	for _, sp := range res2.Spans {
		if sp.End > len(res2.Lines[sp.Line]) {
			t.Fatalf("span not clipped at width cap: %+v", sp)
		}
	}

	// Per-line span cap: >32 runs on one line are bounded and flagged.
	oneLine := strings.Repeat("\033[1mX\033[0m ", 40)
	res3 := manResult{Spans: []manSpan{}}
	applyManRendered(&res3, oneLine, false)
	if res3.SpansTruncated != true || res3.Truncated != true ||
		len(res3.Spans) != manMaxSpansPerLine {
		t.Fatalf("per-line span cap mismatch: truncated=%v count=%d",
			res3.SpansTruncated, len(res3.Spans))
	}

	// Total page span cap: bounded across lines, plain lines untouched.
	var b strings.Builder
	for i := 0; i < 2500; i++ {
		b.WriteString("\033[1ma\033[0m \033[1mb\033[0m\n")
	}
	res4 := manResult{Spans: []manSpan{}}
	applyManRendered(&res4, b.String(), false)
	if res4.SpansTruncated != true || res4.Truncated != true ||
		len(res4.Spans) != manMaxSpans || len(res4.Lines) != 2500 {
		t.Fatalf("total span cap mismatch: truncated=%v spans=%d lines=%d",
			res4.SpansTruncated, len(res4.Spans), len(res4.Lines))
	}
	for _, sp := range res4.Spans {
		if sp.End > len(res4.Lines[sp.Line]) {
			t.Fatalf("capped span out of line bounds: %+v", sp)
		}
	}
	if strings.Contains(res4.Text, "\x1b") || strings.Contains(res4.Text, "[1m") {
		t.Fatalf("capped plain text contains SGR: %q", res4.Text[:80])
	}
}
