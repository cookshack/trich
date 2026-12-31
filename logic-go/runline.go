package logic

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Native run-this-line / run-code / run-region source extraction             */

const (
	shellSourceCommand = "command"
	shellSourceLine    = "line"
	shellSourceRegion  = "region"
	shellSourceCode    = "code"
)

func shellRunSourceFrom(req *JsonVal) (string, string) {
	v := jsonGet(req, "command_source")
	if v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return "", "command_source must be a string"
		}
	}
	// Backward/script-friendly alias: a top-level "source" value that names a
	// runline source is accepted; envelope audit source values (agent/window/...)
	// are ignored and keep the default command mode.
	if v == nil || v.Kind == JSONNull {
		v = jsonGet(req, "source")
		if v == nil || v.Kind == JSONNull || v.Kind != JSONString {
			return shellSourceCommand, ""
		}
	}
	switch v.Str {
	case shellSourceCommand, shellSourceLine, shellSourceRegion, shellSourceCode:
		return v.Str, ""
	}
	if jsonGet(req, "command_source") != nil {
		return "", "command_source must be command, line, region, or code"
	}
	return shellSourceCommand, ""
}

func shellSourceIntField(req *JsonVal, key string) (int, bool, string) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return 0, false, ""
	}
	n, ok := jsonIntStrict(v)
	if !ok || n < 0 {
		return 0, false, key + " must be a non-negative integer"
	}
	return n, true, ""
}

func shellLineText(b *Buffer, line int) string {
	if b == nil {
		return ""
	}
	return strings.TrimSuffix(b.lineSlice(line), "\r")
}

func shellCwdForBuffer(root string, b *Buffer) string {
	if b != nil && b.Cwd != "" && pathAttemptOK(b.Cwd) {
		return b.Cwd
	}
	if b == nil || b.Name == "" {
		return "."
	}
	dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(b.Name)))
	if dir == "." || dir == "" {
		return "."
	}
	if c, err := normalizeShellCwd(root, dir); err == nil {
		return c
	}
	return "."
}

// shellSourceTarget resolves the editable view/buffer a source run reads from.
// An explicit view target (script/agent extension point) wins; otherwise the
// focused view must be editable so Code/Dir/output views are never interpreted
// as shell commands.
func (s *contextService) shellSourceTarget(req *JsonVal, source string) (*Buffer, *serviceViewRec, string, string) {
	if s.vm == nil || s.core == nil {
		return nil, nil, "event_failed", "no view manager"
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, nil, "invalid_request", "view must be a string"
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			return nil, nil, "view_not_found", "unknown view: " + v.Str
		}
	} else if s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	} else if s.core.Current >= 0 && s.core.Current < len(s.core.Buffers) {
		// Initial/legacy core state without a focused view still has a current
		// buffer; keep it usable without weakening non-editable focus safety.
		return s.core.Buffers[s.core.Current], nil, "", ""
	}
	if rec == nil {
		return nil, nil, "invalid_request", "no focused editable view for shell-run source " + source
	}
	if rec.Kind == viewKindExternal && rec.External != nil &&
		(source == shellSourceLine || source == shellSourceCode) {
		// Code buffers are live external-stream transcript views. Their
		// context menu can run the clicked rendered line or Markdown code
		// block/span; resolve it from the transcript model without treating
		// the view as editable text.
		return nil, rec, "", ""
	}
	if rec.Kind != viewKindEditable {
		return nil, rec, "read_only_view",
			fmt.Sprintf("view %s (%s) is not editable; shell-run source %s is rejected", rec.ID, rec.Kind, source)
	}
	for _, b := range s.core.Buffers {
		if b.ID == rec.BufferID {
			return b, rec, "", ""
		}
	}
	return nil, rec, "view_not_found", "editable view has no buffer: " + rec.ID
}

func shellSourceLineInRange(line, lineCount int) string {
	if line < 0 || line >= lineCount {
		return fmt.Sprintf("line out of range: %d (line_count %d)", line, lineCount)
	}
	return ""
}

func (s *contextService) resolveShellRunSource(req *JsonVal, source string) (command, cwd string, rec *serviceViewRec, code, msg string) {
	b, rec, code, msg := s.shellSourceTarget(req, source)
	if msg != "" {
		return "", "", rec, code, msg
	}
	if v := jsonGet(req, "command"); v != nil && v.Kind != JSONNull {
		return "", "", rec, "invalid_request",
			"shell-run source " + source + " does not take command"
	}
	line, hasLine, errMsg := shellSourceIntField(req, "line")
	if errMsg != "" {
		return "", "", rec, "invalid_request", errMsg
	}
	col, hasCol, errMsg := shellSourceIntField(req, "col")
	if errMsg != "" {
		return "", "", rec, "invalid_request", errMsg
	}
	startLine, hasStart, errMsg := shellSourceIntField(req, "start_line")
	if errMsg != "" {
		return "", "", rec, "invalid_request", errMsg
	}
	endLine, hasEnd, errMsg := shellSourceIntField(req, "end_line")
	if errMsg != "" {
		return "", "", rec, "invalid_request", errMsg
	}
	if hasStart != hasEnd {
		return "", "", rec, "invalid_request",
			"start_line and end_line must be provided together"
	}
	if hasStart && hasLine {
		return "", "", rec, "invalid_request",
			"line cannot be combined with start_line/end_line"
	}
	if b == nil && rec != nil && rec.Kind == viewKindExternal && rec.External != nil {
		if hasStart || hasEnd {
			return "", "", rec, "invalid_request",
				"source code range is not supported for Code view"
		}
		return s.resolveCodeViewShellRunSource(rec, source, line, hasLine, col, hasCol)
	}
	lineCount := b.lineCount()
	if lineCount < 1 {
		lineCount = 1
	}
	switch source {
	case shellSourceLine:
		if hasCol {
			return "", "", rec, "invalid_request", "source line does not take col"
		}
		if hasStart || hasEnd {
			return "", "", rec, "invalid_request",
				"source line does not take start_line/end_line"
		}
		if !hasLine {
			line, _ = b.pointLineCol(b.Point)
		}
		if errMsg := shellSourceLineInRange(line, lineCount); errMsg != "" {
			return "", "", rec, "invalid_request", errMsg
		}
		command = shellLineText(b, line)
		if strings.TrimSpace(command) == "" {
			return "", "", rec, "invalid_request", "line is empty"
		}
	case shellSourceRegion:
		if hasCol {
			return "", "", rec, "invalid_request", "source region does not take col"
		}
		if hasStart {
			if startLine > endLine {
				return "", "", rec, "invalid_request",
					"start_line must not exceed end_line"
			}
			if errMsg := shellSourceLineInRange(endLine, lineCount); errMsg != "" {
				return "", "", rec, "invalid_request", errMsg
			}
			lines := make([]string, 0, endLine-startLine+1)
			for i := startLine; i <= endLine; i++ {
				lines = append(lines, shellLineText(b, i))
			}
			command = strings.Join(lines, "\n")
		} else if hasLine {
			if errMsg := shellSourceLineInRange(line, lineCount); errMsg != "" {
				return "", "", rec, "invalid_request", errMsg
			}
			command = shellLineText(b, line)
		} else {
			if !b.HasMark || b.Mark == b.Point {
				return "", "", rec, "invalid_request", "no region selected"
			}
			lo, hi := b.Mark, b.Point
			if lo > hi {
				lo, hi = hi, lo
			}
			if lo < 0 {
				lo = 0
			}
			if hi > len(b.text()) {
				hi = len(b.text())
			}
			if lo > hi {
				lo = hi
			}
			command = b.text()[lo:hi]
		}
		if strings.TrimSpace(command) == "" {
			return "", "", rec, "invalid_request", "region is empty"
		}
	case shellSourceCode:
		if hasStart {
			if hasLine || hasCol {
				return "", "", rec, "invalid_request",
					"source code range cannot be combined with line/col"
			}
			if startLine > endLine {
				return "", "", rec, "invalid_request",
					"start_line must not exceed end_line"
			}
			if errMsg := shellSourceLineInRange(endLine, lineCount); errMsg != "" {
				return "", "", rec, "invalid_request", errMsg
			}
			var found bool
			command, found = markdownCodeInRange(b, startLine, endLine)
			if !found {
				return "", "", rec, "invalid_request", "no code in selected range"
			}
		} else if !b.HasMark || b.Mark == b.Point {
			cursorLine, cursorCol := b.pointLineCol(b.Point)
			if !hasLine {
				line = cursorLine
			}
			if !hasCol {
				if hasLine {
					// An explicit line without a column means "code on this
					// line": fenced blocks win, then the first inline span.
					if errMsg := shellSourceLineInRange(line, lineCount); errMsg != "" {
						return "", "", rec, "invalid_request", errMsg
					}
					if text, _, _, ok := markdownFencedBlockAt(b, line); ok {
						command = text
					} else if text, ok := markdownInlineAt(shellLineText(b, line), 0, false); ok {
						command = text
					} else {
						return "", "", rec, "invalid_request", "no code at point"
					}
				} else {
					col = cursorCol
					if errMsg := shellSourceLineInRange(line, lineCount); errMsg != "" {
						return "", "", rec, "invalid_request", errMsg
					}
					var found bool
					command, found = markdownCodeAt(b, line, col)
					if !found {
						return "", "", rec, "invalid_request", "no code at point"
					}
				}
			} else {
				if errMsg := shellSourceLineInRange(line, lineCount); errMsg != "" {
					return "", "", rec, "invalid_request", errMsg
				}
				var found bool
				command, found = markdownCodeAt(b, line, col)
				if !found {
					return "", "", rec, "invalid_request", "no code at point"
				}
			}
		} else {
			lo, hi := b.Mark, b.Point
			if lo > hi {
				lo, hi = hi, lo
			}
			if lo < 0 {
				lo = 0
			}
			if hi > len(b.text()) {
				hi = len(b.text())
			}
			start, _ := b.lineOfOffset(lo)
			end, _ := b.lineOfOffset(hi)
			if end > start && hi > 0 && hi == b.lineStartAt(hi) {
				end--
			}
			var found bool
			command, found = markdownCodeInRange(b, start, end)
			if !found {
				return "", "", rec, "invalid_request", "no code in selected range"
			}
		}
		if strings.TrimSpace(command) == "" {
			return "", "", rec, "invalid_request", "code is empty"
		}
	}
	return command, shellCwdForBuffer(s.shellRoot(), b), rec, "", ""
}

// displayColToByte maps a 0-based display column in a rendered transcript
// row to a byte offset. It is used only to hit inline code spans (byte ranges)
// in external Code views.
func displayColToByte(s string, col int) int {
	if col <= 0 {
		return 0
	}
	w := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			size = 1
		}
		rw := mdRuneWidth(r)
		if w+rw > col {
			return i
		}
		w += rw
		i += size
	}
	return len(s)
}

func stripDisplayCols(s string, cols int) string {
	if cols <= 0 {
		return s
	}
	w := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			size = 1
		}
		rw := mdRuneWidth(r)
		if w+rw > cols {
			break
		}
		w += rw
		i += size
		if w >= cols {
			return s[i:]
		}
	}
	return ""
}

func (e *externalViewState) rowItemAt(idx int) (viewRowItem, bool) {
	if e == nil || idx < 0 {
		return viewRowItem{}, false
	}
	e.ensureRender(false)
	rows := e.rowsRange(idx, 1)
	if len(rows) == 0 {
		return viewRowItem{}, false
	}
	return rows[0], true
}

// codeViewCodeBlock extracts the contiguous rendered Markdown code block that
// contains row. Fence lines are already removed by the Markdown renderer; each
// row carries the display padding of the code box, which is stripped so the
// shell receives the code itself.
func codeViewCodeBlock(ext *externalViewState, line int, row viewRowItem) (string, bool) {
	if ext == nil || !row.CodeBlock {
		return "", false
	}
	const maxBlockRows = 2048
	lo := line
	hi := line
	for lo > 0 && line-lo < maxBlockRows {
		r, ok := ext.rowItemAt(lo - 1)
		if !ok || !r.CodeBlock || r.Kind != row.Kind ||
			r.CodePadCols != row.CodePadCols {
			break
		}
		lo--
	}
	for hi+1 < line+maxBlockRows {
		r, ok := ext.rowItemAt(hi + 1)
		if !ok || !r.CodeBlock || r.Kind != row.Kind ||
			r.CodePadCols != row.CodePadCols {
			break
		}
		hi++
	}
	lines := make([]string, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		r, ok := ext.rowItemAt(i)
		if !ok {
			break
		}
		lines = append(lines, stripDisplayCols(r.Text, r.CodePadCols))
	}
	if len(lines) == 0 {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}

// codeViewRawFenceBlock handles raw Markdown transcript rows when the view is
// not rendered as Markdown (for example a narrow pane). It mirrors the
// editable fence scan but operates on transcript rows.
func codeViewRawFenceBlock(ext *externalViewState, line int) (string, bool) {
	const maxScanRows = 2048
	if ext == nil || line < 0 {
		return "", false
	}
	row, ok := ext.rowItemAt(line)
	if !ok {
		return "", false
	}
	total := ext.cachedRowCount()
	start := line - maxScanRows
	if start < 0 {
		start = 0
	}
	limit := line + maxScanRows
	if limit > total {
		limit = total
	}
	i := start
	for i < limit {
		r, ok := ext.rowItemAt(i)
		if !ok {
			break
		}
		ch, run, isOpen := markdownFenceOpen(r.Text)
		if !isOpen {
			i++
			continue
		}
		open := i
		closeLine := -1
		j := i + 1
		for j < limit {
			cr, cok := ext.rowItemAt(j)
			if !cok {
				break
			}
			if markdownFenceClose(cr.Text, ch, run) {
				closeLine = j
				break
			}
			j++
		}
		contentEnd := limit
		blockEnd := limit - 1
		if closeLine >= 0 {
			contentEnd = closeLine
			blockEnd = closeLine
		}
		if line >= open && line <= blockEnd {
			lines := make([]string, 0, contentEnd-open-1)
			for k := open + 1; k < contentEnd; k++ {
				kr, kok := ext.rowItemAt(k)
				if !kok {
					break
				}
				lines = append(lines, kr.Text)
			}
			return strings.Join(lines, "\n"), true
		}
		if closeLine >= 0 {
			i = closeLine + 1
		} else {
			break
		}
	}
	_ = row
	return "", false
}

func codeViewInlineCodeAt(row viewRowItem, col int, hasCol bool) (string, bool) {
	for _, sp := range row.Spans {
		if !mdStyleHas(sp.Style, "code") || sp.Start < 0 || sp.End <= sp.Start ||
			sp.End > len(row.Text) {
			continue
		}
		if !hasCol {
			return row.Text[sp.Start:sp.End], true
		}
		b := displayColToByte(row.Text, col)
		if b >= sp.Start && b < sp.End {
			return row.Text[sp.Start:sp.End], true
		}
	}
	if !hasCol {
		return markdownInlineAt(row.Text, 0, false)
	}
	return markdownInlineAt(row.Text, col, true)
}

func (s *contextService) resolveCodeViewShellRunSource(rec *serviceViewRec,
	source string, line int, hasLine bool, col int, hasCol bool) (string, string, *serviceViewRec, string, string) {
	ext := rec.External
	total := ext.cachedRowCount()
	if total < 1 {
		total = 1
	}
	if !hasLine {
		if idx, _, ok := ext.selectionIndexLight(); ok {
			line = idx
		} else {
			line = 0
		}
	}
	if msg := shellSourceLineInRange(line, total); msg != "" {
		return "", "", rec, "invalid_request", msg
	}
	row, ok := ext.rowItemAt(line)
	if !ok {
		return "", "", rec, "invalid_request", "line out of range: " + fmt.Sprintf("%d", line)
	}
	var command string
	switch source {
	case shellSourceLine:
		if hasCol {
			return "", "", rec, "invalid_request", "source line does not take col"
		}
		command = row.Text
		if row.CodeBlock {
			command = stripDisplayCols(row.Text, row.CodePadCols)
		}
		command = strings.TrimSuffix(command, "\r")
		if strings.TrimSpace(command) == "" {
			return "", "", rec, "invalid_request", "line is empty"
		}
	case shellSourceCode:
		found := false
		if row.CodeBlock {
			command, found = codeViewCodeBlock(ext, line, row)
		}
		if !found {
			command, found = codeViewInlineCodeAt(row, col, hasCol)
		}
		if !found {
			command, found = codeViewRawFenceBlock(ext, line)
		}
		if !found {
			return "", "", rec, "invalid_request", "no code at point"
		}
		command = strings.ReplaceAll(command, "\r", "")
		if strings.TrimSpace(command) == "" {
			return "", "", rec, "invalid_request", "code is empty"
		}
	default:
		return "", "", rec, "read_only_view", "unsupported source for Code view"
	}
	cwd := s.viewCurrentDirAttempt(rec)
	if cwd == "" {
		cwd = s.selectedShellCwd()
	}
	if c, err := normalizeShellCwd(s.shellRoot(), cwd); err == nil {
		cwd = c
	}
	return command, cwd, rec, "", ""
}

/* ------------------------------------------------------------------------- */
/* Markdown-ish code-at-point extraction (mirrors native/src/shell.rs)         */

func markdownFenceOpen(line string) (byte, int, bool) {
	trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
	if trimmed == "" {
		return 0, 0, false
	}
	indent := utf8.RuneCountInString(line) - utf8.RuneCountInString(trimmed)
	if indent > 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	run := 0
	for run < len(trimmed) && trimmed[run] == ch {
		run++
	}
	if run < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(trimmed[run:], '`') {
		return 0, 0, false
	}
	return ch, run, true
}

func markdownFenceClose(line string, ch byte, run int) bool {
	trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
	if trimmed == "" {
		return false
	}
	indent := utf8.RuneCountInString(line) - utf8.RuneCountInString(trimmed)
	if indent > 3 {
		return false
	}
	r := 0
	for r < len(trimmed) && trimmed[r] == ch {
		r++
	}
	if r < run {
		return false
	}
	for i := r; i < len(trimmed); i++ {
		if trimmed[i] != ' ' && trimmed[i] != '\t' {
			return false
		}
	}
	return true
}

func markdownFencedBlockAt(b *Buffer, row int) (string, int, int, bool) {
	if b == nil || row < 0 || row >= b.lineCount() {
		return "", 0, -1, false
	}
	lineCount := b.lineCount()
	for i := 0; i < lineCount; {
		ch, run, ok := markdownFenceOpen(shellLineText(b, i))
		if !ok {
			i++
			continue
		}
		open := i
		closeLine := -1
		for j := i + 1; j < lineCount; j++ {
			if markdownFenceClose(shellLineText(b, j), ch, run) {
				closeLine = j
				break
			}
		}
		rowEnd := lineCount - 1
		contentEnd := lineCount
		if closeLine >= 0 {
			rowEnd = closeLine
			contentEnd = closeLine
		}
		if row >= open && row <= rowEnd {
			lines := make([]string, 0, contentEnd-open-1)
			for k := open + 1; k < contentEnd; k++ {
				lines = append(lines, shellLineText(b, k))
			}
			return strings.Join(lines, "\n"), open, closeLine, true
		}
		if closeLine >= 0 {
			i = closeLine + 1
		} else {
			break
		}
	}
	return "", 0, -1, false
}

func markdownInlineAt(line string, col int, requireCol bool) (string, bool) {
	chars := []rune(line)
	for i := 0; i < len(chars); {
		if chars[i] != '`' {
			i++
			continue
		}
		start := i
		run := 0
		for i < len(chars) && chars[i] == '`' {
			run++
			i++
		}
		contentStart := i
		j := i
		closeStart, closeEnd := -1, -1
		for j < len(chars) {
			if chars[j] == '`' {
				cs := j
				cr := 0
				for j < len(chars) && chars[j] == '`' {
					cr++
					j++
				}
				if cr == run {
					closeStart = cs
					closeEnd = j
					break
				}
			} else {
				j++
			}
		}
		if closeStart >= 0 {
			if !requireCol || (col >= start && col < closeEnd) {
				return string(chars[contentStart:closeStart]), true
			}
			i = closeEnd
		} else {
			break
		}
	}
	return "", false
}

func markdownCodeAt(b *Buffer, row, col int) (string, bool) {
	if b == nil || row < 0 || row >= b.lineCount() {
		return "", false
	}
	if text, _, _, ok := markdownFencedBlockAt(b, row); ok {
		return text, true
	}
	return markdownInlineAt(shellLineText(b, row), col, true)
}

func markdownCodeInRange(b *Buffer, startLine, endLine int) (string, bool) {
	if b == nil || startLine < 0 || endLine < startLine || endLine >= b.lineCount() {
		return "", false
	}
	lineCount := b.lineCount()
	for i := 0; i < lineCount; {
		ch, run, ok := markdownFenceOpen(shellLineText(b, i))
		if !ok {
			i++
			continue
		}
		open := i
		closeLine := -1
		for j := i + 1; j < lineCount; j++ {
			if markdownFenceClose(shellLineText(b, j), ch, run) {
				closeLine = j
				break
			}
		}
		blockEnd := lineCount - 1
		contentEnd := lineCount
		if closeLine >= 0 {
			blockEnd = closeLine
			contentEnd = closeLine
		}
		if open <= endLine && blockEnd >= startLine {
			lines := make([]string, 0, contentEnd-open-1)
			for k := open + 1; k < contentEnd; k++ {
				lines = append(lines, shellLineText(b, k))
			}
			return strings.Join(lines, "\n"), true
		}
		if closeLine >= 0 {
			i = closeLine + 1
		} else {
			break
		}
	}
	if startLine == endLine {
		return markdownInlineAt(shellLineText(b, startLine), 0, false)
	}
	return "", false
}
