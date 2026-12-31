package logic

import (
	"unicode"
	"unicode/utf8"
)

// Native Outline mode fold service, equivalent to Bred ext/outline's
// outlineFoldService (ext/outline/outline-fold.mjs).
//
// A heading is a line starting with one or more '*' followed by JS whitespace
// (/^(\*+)\s/). A heading is foldable when at least one following line exists
// before the next heading at the same or a shallower level; the empty final
// line produced by a trailing newline is not content. Ranges are half-open
// offsets (heading line end -> end of last included line), matching Bred's
// {from, to} foldable range on ASCII text; native offsets are byte offsets.

type outlineFoldRange struct {
	Level      int
	FromLine   int
	FromOffset int
	ToLine     int
	ToOffset   int
}

// outlineJSWhitespace matches JavaScript's \s for a rune (RegExp whitespace
// includes all Zs separators, tab/LF/CR/VT/FF, LS/PS, and BOM).
func outlineJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\r', '\v', '\f', ' ', '\u2028', '\u2029', '\ufeff':
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

// outlineHeadingLevel returns the star count of an Outline heading line, or 0
// when the line is not a heading. Unlike the Bred decorator regexes, the fold
// heading regex accepts any positive star count followed by whitespace.
func outlineHeadingLevel(line string) int {
	stars := 0
	for stars < len(line) && line[stars] == '*' {
		stars++
	}
	if stars == 0 || stars >= len(line) {
		return 0
	}
	r, size := utf8.DecodeRuneInString(line[stars:])
	if size == 0 || r == utf8.RuneError && size == 1 {
		return 0
	}
	if !outlineJSWhitespace(r) {
		return 0
	}
	return stars
}

func outlineFoldForBuffer(b *Buffer, line int) (outlineFoldRange, bool) {
	var out outlineFoldRange
	if b == nil {
		return out, false
	}
	starts := b.ensureLineStarts()
	lineCount := len(starts)
	if line < 0 || line >= lineCount {
		return out, false
	}
	text := b.lineSlice(line)
	level := outlineHeadingLevel(text)
	out.Level = level
	if level == 0 {
		return out, false
	}
	lineStart := starts[line]
	lineEnd := len(b.text())
	if line+1 < lineCount {
		lineEnd = starts[line+1] - 1
	}
	if lineEnd < lineStart {
		lineEnd = lineStart
	}
	to := lineEnd
	toLine := line
	next := line + 1
	for next < lineCount {
		lt := b.lineSlice(next)
		if len(lt) == 0 && next == lineCount-1 {
			break
		}
		if nl := outlineHeadingLevel(lt); nl > 0 && nl <= level {
			break
		}
		ns := starts[next]
		ne := len(b.text())
		if next+1 < lineCount {
			ne = starts[next+1] - 1
		}
		if ne < ns {
			ne = ns
		}
		to = ne
		toLine = next
		next++
	}
	if to <= lineEnd {
		return out, false
	}
	out.FromLine = line
	out.FromOffset = lineEnd
	out.ToLine = toLine
	out.ToOffset = to
	return out, true
}

// outlineFoldForLines is a small line-slice wrapper used by unit tests and to
// mirror Bred's foldAt() cases without constructing a full buffer. lines are
// the document lines (including the trailing empty line from a final '\n').
func outlineFoldForLines(lines []string, line int) (outlineFoldRange, bool) {
	if line < 0 || line >= len(lines) {
		return outlineFoldRange{}, false
	}
	offsets := make([]int, len(lines))
	offset := 0
	for i, l := range lines {
		offsets[i] = offset
		offset += len(l) + 1 // newline between lines
	}
	endOf := func(i int) int { return offsets[i] + len(lines[i]) }
	var out outlineFoldRange
	level := outlineHeadingLevel(lines[line])
	out.Level = level
	if level == 0 {
		return out, false
	}
	from := endOf(line)
	to := from
	toLine := line
	for next := line + 1; next < len(lines); next++ {
		if len(lines[next]) == 0 && next == len(lines)-1 {
			break
		}
		if nl := outlineHeadingLevel(lines[next]); nl > 0 && nl <= level {
			break
		}
		to = endOf(next)
		toLine = next
	}
	if to <= from {
		return out, false
	}
	out.FromLine = line
	out.FromOffset = from
	out.ToLine = toLine
	out.ToOffset = to
	return out, true
}

func (s *contextService) handleOutline(req *JsonVal, id any, audit *auditMeta) {
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "" && v.Str != "foldable") {
			s.respondError(id, "invalid_request",
				"outline action must be foldable", audit, nil)
			return
		}
	}
	rec, code, msg := s.resolveRangeTarget(req, "outline")
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if rec.Kind != viewKindEditable {
		s.respondReadOnlyView(id, audit, rec, "outline")
		return
	}
	var b *Buffer
	for _, buf := range s.core.Buffers {
		if buf.ID == rec.BufferID {
			b = buf
			break
		}
	}
	if b == nil {
		s.respondError(id, "view_not_found",
			"editable view has no buffer: "+rec.ID, audit, nil)
		return
	}
	lineCount := b.lineCount()
	line := 0
	if v := jsonGet(req, "line"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > viewPointMaxCounter {
			s.respondError(id, "invalid_request",
				"line must be a non-negative integer within range", audit, nil)
			return
		}
		if n >= lineCount {
			s.respondError(id, "invalid_request",
				"line must be within the buffer line range", audit,
				map[string]any{"no_mutation": true, "line_count": lineCount})
			return
		}
		line = n
	} else {
		line, _ = b.pointLineCol(b.Point)
		if line < 0 || line >= lineCount {
			line = 0
		}
	}
	fr, foldable := outlineFoldForBuffer(b, line)
	s.syncContentRevisions()
	fields := map[string]any{
		"ok":               true,
		"view_id":          rec.ID,
		"line":             line,
		"heading_level":    fr.Level,
		"foldable":         foldable,
		"line_count":       lineCount,
		"content_revision": viewContentRev(rec),
	}
	if foldable {
		fields["from_line"] = fr.FromLine
		fields["from_offset"] = fr.FromOffset
		fields["to_line"] = fr.ToLine
		fields["to_offset"] = fr.ToOffset
	}
	s.respond(id, fields, audit)
}
