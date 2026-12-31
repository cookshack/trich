package logic

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

/* Trich-like native editing commands: indentation, line comments, trailing
 * whitespace and line filtering.
 *
 * The transforms are pure byte-preserving line operations over the editable
 * Buffer. They share the existing mark/point region (HasMark/Mark) and undo
 * snapshot support from editing.go: every successful operation is one undo
 * step, CRLF terminators and UTF-8 bytes are preserved, blank/whitespace-only
 * lines are left alone by indentation and multi-line comments, and no-op
 * operations never push undo or mark the buffer modified.
 *
 * Defaults are documented and intentionally small: one indent level is two
 * spaces (Trich's core.tab.width default), rigid indentation defaults to one
 * space (Trich's universal-arg default), and untabify expands tabs at 8-column
 * stops (matching view-point/display tab stops in views.go). Commands may pass
 * a numeric width 1..editMaxWidth or "tab"/"tabs" where meaningful.
 *
 * Comment tokens are selected from the buffer filename/extension, matching
 * Trich's line-comment language data for the common languages (# shell/python,
 * // C/Go/JS/TS/Rust/Java, -- SQL/Lua, ; Lisp/asm). Formats with no line
 * comment in Trich (json/css/html/markdown) are unchanged; unknown plain
 * extensions fall back to '#'. */

const (
	editIndentWidth  = 2
	editTabStopWidth = 8
	editMaxWidth     = 16
	editMaxBytes     = 16 << 20
	editMaxNeedle    = 1024
)

type editLineSpan struct {
	start      int
	contentEnd int // before optional '\r'
	rawEnd     int // before '\n'
	end        int // after '\n'
	hasCR      bool
	hasNL      bool
}

type editLineMap struct {
	oldStart      int
	oldContentLen int
	newStart      int
	newContentLen int
	prefix        int
	suffix        int
	removed       bool
	boundary      int
}

type editLineResult struct {
	line    string // full line text excluding '\n' (preserving any '\r')
	removed bool
}

func editSplitLines(text string) []editLineSpan {
	out := make([]editLineSpan, 0, strings.Count(text, "\n")+1)
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '\n' {
			continue
		}
		rawEnd := i
		contentEnd := rawEnd
		hasCR := false
		if contentEnd > start && text[contentEnd-1] == '\r' {
			contentEnd--
			hasCR = true
		}
		out = append(out, editLineSpan{
			start: start, contentEnd: contentEnd, rawEnd: rawEnd,
			end: i + 1, hasCR: hasCR, hasNL: true,
		})
		start = i + 1
	}
	rawEnd := len(text)
	contentEnd := rawEnd
	hasCR := false
	if contentEnd > start && text[contentEnd-1] == '\r' {
		contentEnd--
		hasCR = true
	}
	out = append(out, editLineSpan{
		start: start, contentEnd: contentEnd, rawEnd: rawEnd,
		end: rawEnd, hasCR: hasCR, hasNL: false,
	})
	return out
}

func editSplitCR(line string) (string, bool) {
	if strings.HasSuffix(line, "\r") {
		return line[:len(line)-1], true
	}
	return line, false
}

func editJoinCR(content string, hasCR bool) string {
	if hasCR {
		return content + "\r"
	}
	return content
}

func editIsBlank(content string) bool {
	return strings.TrimSpace(content) == ""
}

func editArgWidth(args []string, def int, allowTabs bool) (int, bool, string) {
	if len(args) == 0 || args[0] == "" {
		return def, false, ""
	}
	raw := args[0]
	if allowTabs && (raw == "tab" || raw == "tabs") {
		return def, true, ""
	}
	n := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false, fmt.Sprintf("invalid width: %s", raw)
		}
		n = n*10 + int(raw[i]-'0')
		if n > editMaxWidth {
			break
		}
	}
	if n < 1 || n > editMaxWidth {
		return 0, false, fmt.Sprintf("width must be between 1 and %d", editMaxWidth)
	}
	return n, false, ""
}

func editTargetAllLines(spans []editLineSpan) (int, int, bool) {
	if len(spans) == 0 {
		return 0, 0, false
	}
	return 0, len(spans) - 1, true
}

// editSelectionLines returns the inclusive line range covered by the active
// mark/point region. A region ending at column 0 of a later line excludes that
// final line (CodeMirror lineComment/lineRange semantics).
func editSelectionLines(b *Buffer, spans []editLineSpan) (int, int, bool) {
	if b == nil || !b.HasMark || len(spans) == 0 {
		return 0, 0, false
	}
	lo, hi, _ := markRegion(b)
	startLine, _ := b.lineOfOffset(lo)
	endLine, endStart := b.lineOfOffset(hi)
	if endLine >= len(spans) {
		endLine = len(spans) - 1
	}
	if startLine >= len(spans) {
		startLine = len(spans) - 1
	}
	if endLine > startLine && hi == endStart {
		endLine--
	}
	if endLine < startLine {
		endLine = startLine
	}
	return startLine, endLine, true
}

func editPointLine(b *Buffer, spans []editLineSpan) int {
	if len(spans) == 0 {
		return 0
	}
	line, _ := b.lineOfOffset(b.Point)
	if line >= len(spans) {
		line = len(spans) - 1
	}
	return line
}

func editLineDiffMap(oldContent, newContent string) (int, int) {
	prefix := 0
	maxPrefix := len(oldContent)
	if len(newContent) < maxPrefix {
		maxPrefix = len(newContent)
	}
	for prefix < maxPrefix && oldContent[prefix] == newContent[prefix] {
		prefix++
	}
	maxSuffix := len(oldContent) - prefix
	if len(newContent)-prefix < maxSuffix {
		maxSuffix = len(newContent) - prefix
	}
	suffix := 0
	for suffix < maxSuffix &&
		oldContent[len(oldContent)-1-suffix] == newContent[len(newContent)-1-suffix] {
		suffix++
	}
	return prefix, suffix
}

func editMapOffset(off int, oldText string, spans []editLineSpan, maps []editLineMap) int {
	if off < 0 {
		off = 0
	}
	if off > len(oldText) {
		off = len(oldText)
	}
	line := len(spans) - 1
	lo, hi := 0, len(spans)
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		if spans[mid].start <= off {
			lo = mid
		} else {
			hi = mid
		}
	}
	line = lo
	if line < 0 {
		line = 0
	}
	if line >= len(spans) {
		line = len(spans) - 1
	}
	m := maps[line]
	if m.removed {
		return m.boundary
	}
	rel := off - spans[line].start
	oldLen := m.oldContentLen
	if rel <= m.prefix {
		return m.newStart + rel
	}
	if rel >= oldLen-m.suffix {
		if rel <= oldLen {
			return m.newStart + m.newContentLen - (oldLen - rel)
		}
		// Offset is on the preserved '\r' (or past content); keep the same
		// relative distance from the content end.
		return m.newStart + m.newContentLen + (rel - oldLen)
	}
	return m.newStart + m.prefix
}

func editClampOffset(off, length int) int {
	if off < 0 {
		return 0
	}
	if off > length {
		return length
	}
	return off
}

// applyEditLineResults replaces the buffer text with the transformed lines in
// one undo step, mapping point/mark through each line's content diff.
func applyEditLineResults(core *SliceCore, res *SliceResult, effect string,
	results []editLineResult, startLine, endLine int) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	oldText := b.text()
	spans := editSplitLines(oldText)
	if len(results) != len(spans) {
		failResult(res, "internal edit line mismatch")
		return false
	}
	if len(oldText) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	var builder strings.Builder
	if len(oldText) <= editMaxBytes {
		builder.Grow(len(oldText) + len(oldText)/8)
	}
	maps := make([]editLineMap, len(spans))
	for i, span := range spans {
		newLine := results[i].line
		newContent, newCR := editSplitCR(newLine)
		if results[i].removed {
			maps[i] = editLineMap{removed: true, boundary: builder.Len()}
			continue
		}
		oldContent := oldText[span.start:span.contentEnd]
		if newCR != span.hasCR {
			// CR preservation is explicit in every transform; keep the old
			// terminator if a caller passed content without it.
			newLine = editJoinCR(newContent, span.hasCR)
			newContent = editStripCRContent(newContent)
		}
		prefix, suffix := editLineDiffMap(oldContent, newContent)
		newStart := builder.Len()
		maps[i] = editLineMap{
			oldStart: span.start, oldContentLen: len(oldContent),
			newStart: newStart, newContentLen: len(newContent),
			prefix: prefix, suffix: suffix,
		}
		builder.WriteString(newLine)
		if span.hasNL {
			builder.WriteByte('\n')
		}
		if builder.Len() > editMaxBytes {
			failResult(res, "buffer too large for editing command")
			return false
		}
	}
	newText := builder.String()
	if newText == oldText {
		return true
	}
	oldPoint := b.Point
	oldMod := b.Modified
	oldHasMark := b.HasMark
	oldMark := b.Mark
	newPoint := editClampOffset(editMapOffset(oldPoint, oldText, spans, maps), len(newText))
	newMark := oldMark
	if oldHasMark {
		newMark = editClampOffset(editMapOffset(oldMark, oldText, spans, maps), len(newText))
	}
	pushUndo(b)
	b.replaceTextRange(0, len(oldText), newText, newText)
	b.Point = newPoint
	if oldHasMark {
		b.HasMark = true
		b.Mark = newMark
	}
	b.Modified = true

	startOff := 0
	endOff := len(oldText)
	if startLine >= 0 && startLine < len(spans) {
		startOff = spans[startLine].start
	}
	if endLine >= 0 && endLine < len(spans) {
		endOff = spans[endLine].end
		if len(results[endLine].line) > 0 || results[endLine].removed {
			endOff = spans[endLine].rawEnd
		}
	}
	e := addEffect(res, "replace")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(startOff))
		effectArg(e, valInt(endOff))
	}
	resultDiff(res, "buffer."+b.Name+".text", valString(oldText), valString(b.text()))
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldPoint), valInt(b.Point))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldMod)), valInt(1))
	if oldHasMark && oldMark != b.Mark {
		resultDiff(res, markDiffKey(b), valInt(oldMark), valInt(b.Mark))
	}
	return true
}

func editStripCRContent(s string) string {
	if strings.HasSuffix(s, "\r") {
		return s[:len(s)-1]
	}
	return s
}

/* ------------------------------------------------------------------------- */
/* Indentation */

func editIndentLineTransform(rawLine string, prefix string, tabs bool, width int, unindent bool) string {
	content, hasCR := editSplitCR(rawLine)
	if editIsBlank(content) {
		return rawLine
	}
	if unindent {
		if strings.HasPrefix(content, "\t") {
			return editJoinCR(content[1:], hasCR)
		}
		spaces := 0
		for spaces < width && spaces < len(content) && content[spaces] == ' ' {
			spaces++
		}
		if spaces == 0 {
			return rawLine
		}
		return editJoinCR(content[spaces:], hasCR)
	}
	if tabs {
		return editJoinCR("\t"+content, hasCR)
	}
	if width <= 0 {
		return rawLine
	}
	return editJoinCR(strings.Repeat(" ", width)+content, hasCR)
}

func editApplyIndent(core *SliceCore, res *SliceResult, startLine, endLine int,
	width int, tabs bool, unindent bool, rigid bool) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	spans := editSplitLines(b.text())
	if len(spans) == 0 {
		return true
	}
	if startLine < 0 {
		startLine = 0
	}
	if endLine >= len(spans) {
		endLine = len(spans) - 1
	}
	if startLine > endLine {
		return true
	}
	results := make([]editLineResult, len(spans))
	for i := range spans {
		line := b.text()[spans[i].start:spans[i].rawEnd]
		if i >= startLine && i <= endLine {
			if rigid && !unindent && !tabs {
				// Rigid indentation adds N spaces to non-blank rows and skips
				// empty/whitespace-only rows, matching Trich's rowLen filter.
				content, hasCR := editSplitCR(line)
				if editIsBlank(content) {
					results[i] = editLineResult{line: line}
					continue
				}
				line = editJoinCR(strings.Repeat(" ", width)+content, hasCR)
			} else {
				line = editIndentLineTransform(line, "", tabs, width, unindent)
			}
		}
		results[i] = editLineResult{line: line}
	}
	name := "indent"
	if unindent {
		name = "unindent"
	} else if rigid {
		name = "indent-rigidly"
	}
	if !applyEditLineResults(core, res, name, results, startLine, endLine) {
		return false
	}
	return true
}

func editIndentTargetRange(b *Buffer, spans []editLineSpan, regionOnly bool) (int, int, bool) {
	if regionOnly {
		if start, end, ok := editSelectionLines(b, spans); ok {
			return start, end, true
		}
	}
	line := editPointLine(b, spans)
	return line, line, true
}

func editIndentCore(core *SliceCore, res *SliceResult, mode string, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	unindent := strings.HasPrefix(mode, "unindent")
	rigid := mode == "indent rigidly"
	defWidth := editIndentWidth
	if rigid && !unindent {
		defWidth = 1
	}
	allowTabs := !rigid
	width, tabs, errMsg := editArgWidth(args, defWidth, allowTabs)
	if errMsg != "" {
		failResult(res, errMsg)
		return false
	}
	if unindent && !tabs && width <= 0 {
		width = editIndentWidth
	}
	spans := editSplitLines(b.text())
	if len(spans) == 0 {
		return true
	}
	var start, end int
	switch mode {
	case "indent line", "unindent line":
		line := editPointLine(b, spans)
		start, end = line, line
	case "indent buffer", "unindent buffer":
		start, end = 0, len(spans)-1
	default:
		start, end, _ = editIndentTargetRange(b, spans, true)
	}
	return editApplyIndent(core, res, start, end, width, tabs, unindent, rigid)
}

/* ------------------------------------------------------------------------- */
/* Comment / uncomment */

func editCommentToken(b *Buffer) (string, bool) {
	if b == nil {
		return "", false
	}
	base := filepath.Base(filepath.ToSlash(b.Name))
	switch base {
	case "Makefile", "makefile", "GNUmakefile", "Dockerfile", "CMakeLists.txt":
		return "#", true
	}
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts",
		".rs", ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx",
		".m", ".mm", ".java", ".go", ".php", ".scss", ".sass", ".less",
		".swift", ".kt", ".kts", ".scala", ".cs", ".dart", ".zig",
		".proto", ".jsonc", ".json5":
		return "//", true
	case ".sh", ".bash", ".zsh", ".ksh", ".dash", ".fish", ".mk",
		".py", ".pyw", ".pyi", ".rb", ".rake", ".gemspec", ".pl", ".pm",
		".toml", ".yml", ".yaml", ".conf", ".cfg", ".ini", ".env",
		".cmake", ".tf", ".tfvars", ".hcl", ".ex", ".exs", ".awk",
		".r", ".jl", ".nim", ".nix":
		return "#", true
	case ".sql", ".lua", ".hs", ".lhs", ".elm", ".ada", ".adb", ".ads",
		".vhd", ".vhdl":
		return "--", true
	case ".asm", ".s", ".clj", ".cljs", ".cljc", ".el", ".scm", ".ss",
		".lisp", ".lsp":
		return ";", true
	case ".json", ".css", ".html", ".htm", ".xml", ".svg", ".md", ".markdown":
		return "", false
	}
	return "#", true
}

func editCommentState(line, token string) (content string, hasCR bool, indent int, empty, commented bool) {
	content, hasCR = editSplitCR(line)
	trimmed := strings.TrimLeftFunc(content, unicode.IsSpace)
	indent = len(content) - len(trimmed)
	empty = trimmed == ""
	commented = strings.HasPrefix(content[indent:], token)
	return
}

func editCommentResults(lines []string, startLine, endLine int, token, action string) []editLineResult {
	results := make([]editLineResult, len(lines))
	for i := range lines {
		results[i] = editLineResult{line: lines[i]}
	}
	single := startLine == endLine
	minIndent := -1
	infos := make([]struct {
		content     string
		hasCR       bool
		indent      int
		empty       bool
		commented   bool
		commentedAt int
	}, endLine-startLine+1)
	for i := startLine; i <= endLine; i++ {
		content, hasCR, indent, empty, commented := editCommentState(lines[i], token)
		info := &infos[i-startLine]
		info.content = content
		info.hasCR = hasCR
		info.indent = indent
		info.empty = empty
		info.commented = commented
		info.commentedAt = indent
		if !empty && (minIndent < 0 || indent < minIndent) {
			minIndent = indent
		}
	}
	if minIndent < 0 {
		minIndent = 0
	}
	shouldComment := action != "uncomment"
	if shouldComment {
		hasUncommented := false
		for i := range infos {
			info := &infos[i]
			if !info.commented && (!info.empty || single) {
				hasUncommented = true
				break
			}
		}
		shouldComment = hasUncommented
	}
	hasComment := false
	for i := range infos {
		if infos[i].commented {
			hasComment = true
			break
		}
	}
	if action == "comment" && !shouldComment {
		// Comment action on an all-commented range is a no-op.
		return results
	}
	if shouldComment {
		for i := range infos {
			info := &infos[i]
			oldLine := lines[startLine+i]
			if !single && info.empty {
				results[startLine+i] = editLineResult{line: oldLine}
				continue
			}
			insertAt := info.indent
			if !info.empty {
				insertAt = minIndent
			}
			changed := info.content[:insertAt] + token + " " + info.content[insertAt:]
			results[startLine+i] = editLineResult{line: editJoinCR(changed, info.hasCR)}
		}
		return results
	}
	if action != "comment" && hasComment {
		for i := range infos {
			info := &infos[i]
			oldLine := lines[startLine+i]
			if !info.commented {
				results[startLine+i] = editLineResult{line: oldLine}
				continue
			}
			after := info.commentedAt + len(token)
			removeEnd := after
			if after < len(info.content) && info.content[after] == ' ' {
				removeEnd++
			}
			if removeEnd > len(info.content) {
				removeEnd = len(info.content)
			}
			changed := info.content[:info.commentedAt] + info.content[removeEnd:]
			results[startLine+i] = editLineResult{line: editJoinCR(changed, info.hasCR)}
		}
	}
	return results
}

func editCommentCore(core *SliceCore, res *SliceResult, mode string, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	action := "comment"
	switch mode {
	case "uncomment region":
		action = "uncomment"
	case "toggle comment region":
		action = "toggle"
	}
	if len(args) > 0 {
		switch args[0] {
		case "uncomment", "remove":
			action = "uncomment"
		case "toggle":
			action = "toggle"
		case "comment":
			action = "comment"
		default:
			failResult(res, "comment action must be comment, uncomment, or toggle")
			return false
		}
	}
	token, ok := editCommentToken(b)
	if !ok || token == "" {
		return true
	}
	spans := editSplitLines(b.text())
	if len(spans) == 0 {
		return true
	}
	startLine, endLine, hasSel := editSelectionLines(b, spans)
	if !hasSel {
		line := editPointLine(b, spans)
		startLine, endLine = line, line
	}
	lines := make([]string, len(spans))
	for i := range spans {
		lines[i] = b.text()[spans[i].start:spans[i].rawEnd]
	}
	results := editCommentResults(lines, startLine, endLine, token, action)
	return applyEditLineResults(core, res, "comment", results, startLine, endLine)
}

/* ------------------------------------------------------------------------- */
/* Trailing whitespace / line filtering */

func editTrimRightSpace(content string) string {
	end := len(content)
	for end > 0 {
		r, size := utf8.DecodeLastRuneInString(content[:end])
		if r == utf8.RuneError && size == 1 {
			// Preserve invalid bytes rather than mangling them.
			break
		}
		if r == '\r' || r == '\n' || !unicode.IsSpace(r) {
			break
		}
		end -= size
	}
	return content[:end]
}

func editFlushTrailingCore(core *SliceCore, res *SliceResult, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	spans := editSplitLines(b.text())
	if len(spans) == 0 {
		return true
	}
	startLine, endLine, hasSel := editSelectionLines(b, spans)
	if !hasSel {
		if len(args) > 0 && (args[0] == "buffer" || args[0] == "all") {
			startLine, endLine = 0, len(spans)-1
		} else {
			startLine = editPointLine(b, spans)
			endLine = len(spans) - 1
		}
	}
	results := make([]editLineResult, len(spans))
	for i := range spans {
		line := b.text()[spans[i].start:spans[i].rawEnd]
		if i >= startLine && i <= endLine {
			content, hasCR := editSplitCR(line)
			line = editJoinCR(editTrimRightSpace(content), hasCR)
		}
		results[i] = editLineResult{line: line}
	}
	return applyEditLineResults(core, res, "flush-trailing", results, startLine, endLine)
}

func editFilterLineText(text string, needle string, regex bool, keep bool) (string, bool, error) {
	if len(needle) > editMaxNeedle {
		return "", false, fmt.Errorf("needle too large")
	}
	var re *regexp.Regexp
	if regex {
		compiled, err := regexp.Compile(needle)
		if err != nil {
			return "", false, fmt.Errorf("invalid regex: %s", TruncBytes(err.Error(), 120))
		}
		re = compiled
	}
	matches := func(content string) bool {
		if regex {
			return re.MatchString(content)
		}
		return strings.Contains(content, needle)
	}
	trailing := strings.HasSuffix(text, "\n")
	rawLines := strings.Split(text, "\n")
	if trailing {
		rawLines = rawLines[:len(rawLines)-1]
	}
	kept := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		content, _ := editSplitCR(raw)
		if matches(content) == keep {
			kept = append(kept, raw)
		}
	}
	out := strings.Join(kept, "\n")
	if trailing && len(kept) > 0 {
		out += "\n"
	}
	return out, out != text, nil
}

func editFilterRegionLines(b *Buffer, spans []editLineSpan, startLine, endLine int,
	needle string, regex bool, keep bool) (string, bool, error) {
	if len(needle) > editMaxNeedle {
		return "", false, fmt.Errorf("needle too large")
	}
	var re *regexp.Regexp
	if regex {
		compiled, err := regexp.Compile(needle)
		if err != nil {
			return "", false, fmt.Errorf("invalid regex: %s", TruncBytes(err.Error(), 120))
		}
		re = compiled
	}
	matches := func(content string) bool {
		if regex {
			return re.MatchString(content)
		}
		return strings.Contains(content, needle)
	}
	var out strings.Builder
	for i, span := range spans {
		raw := b.text()[span.start:span.rawEnd]
		if i >= startLine && i <= endLine {
			content, _ := editSplitCR(raw)
			if matches(content) != keep {
				continue
			}
		}
		out.WriteString(raw)
		if span.hasNL {
			out.WriteByte('\n')
		}
	}
	next := out.String()
	return next, next != b.text(), nil
}

func editFilterCore(core *SliceCore, res *SliceResult, mode string, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(args) < 1 {
		failResult(res, mode+" needs a needle")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	needle := args[0]
	keep := strings.HasPrefix(mode, "keep")
	regex := strings.HasSuffix(mode, " regex")
	spans := editSplitLines(b.text())
	if len(spans) == 0 {
		return true
	}
	startLine, endLine, hasSel := editSelectionLines(b, spans)
	var next string
	var changed bool
	var err error
	if hasSel {
		next, changed, err = editFilterRegionLines(b, spans, startLine, endLine, needle, regex, keep)
	} else {
		next, changed, err = editFilterLineText(b.text(), needle, regex, keep)
		startLine, endLine = 0, len(spans)-1
	}
	if err != nil {
		failResult(res, err.Error())
		return false
	}
	if !changed || next == b.text() {
		return true
	}
	if len(next) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	oldText := b.text()
	oldPoint := b.Point
	oldMod := b.Modified
	oldHasMark := b.HasMark
	oldMark := b.Mark
	// Map using the post-filter line list. Removed lines collapse to the
	// boundary where the next surviving line starts.
	filterSpans := editSplitLines(b.text())
	newSpans := editSplitLines(next)
	// Build a simple line-level mapping for point/mark: count how many old
	// lines before the cursor survive and preserve in-line offset.
	keptOld := make([]int, 0, len(newSpans))
	{
		// Recompute which lines survive by comparing filter semantics.
		var re *regexp.Regexp
		if regex {
			re, _ = regexp.Compile(needle)
		}
		matched := func(content string) bool {
			if regex {
				return re.MatchString(content)
			}
			return strings.Contains(content, needle)
		}
		for i, span := range filterSpans {
			raw := oldText[span.start:span.rawEnd]
			content, _ := editSplitCR(raw)
			if hasSel && (i < startLine || i > endLine) {
				keptOld = append(keptOld, i)
				continue
			}
			if matched(content) == keep {
				keptOld = append(keptOld, i)
			}
		}
	}
	mapOff := func(off int) int {
		if off < 0 {
			off = 0
		}
		if off > len(oldText) {
			off = len(oldText)
		}
		oldLine := len(filterSpans) - 1
		for i := range filterSpans {
			if filterSpans[i].start <= off {
				oldLine = i
			} else {
				break
			}
		}
		// Number of surviving lines before oldLine.
		newLine := 0
		found := -1
		for j, oi := range keptOld {
			if oi < oldLine {
				newLine = j + 1
			} else if oi == oldLine {
				found = j
				break
			}
		}
		if found < 0 {
			// Removed line: map to start of the next surviving line, or end.
			if newLine >= len(newSpans) {
				return len(next)
			}
			return newSpans[newLine].start
		}
		rel := off - filterSpans[oldLine].start
		end := newSpans[found].start + rel
		lineEnd := newSpans[found].rawEnd
		if end > lineEnd {
			end = lineEnd
		}
		return end
	}
	newPoint := editClampOffset(mapOff(oldPoint), len(next))
	newMark := oldMark
	if oldHasMark {
		newMark = editClampOffset(mapOff(oldMark), len(next))
	}
	pushUndo(b)
	b.replaceTextRange(0, len(oldText), next, next)
	b.Point = newPoint
	if oldHasMark {
		b.HasMark = true
		b.Mark = newMark
	}
	b.Modified = true
	e := addEffect(res, "replace")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(0))
		effectArg(e, valInt(len(oldText)))
	}
	resultDiff(res, "buffer."+b.Name+".text", valString(oldText), valString(b.text()))
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldPoint), valInt(b.Point))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldMod)), valInt(1))
	if oldHasMark && oldMark != b.Mark {
		resultDiff(res, markDiffKey(b), valInt(oldMark), valInt(b.Mark))
	}
	return true
}

/* ------------------------------------------------------------------------- */
/* Trim / untabify / conversion */

func editTrimCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	point := editClampOffset(b.Point, len(b.text()))
	start := point
	for start > 0 {
		lineStart := b.lineStartAt(point)
		if start <= lineStart {
			break
		}
		r, size := utf8.DecodeLastRune([]byte(b.text()[lineStart:start]))
		if r == utf8.RuneError && size == 1 {
			break
		}
		if r == '\n' || r == '\r' || !unicode.IsSpace(r) {
			break
		}
		start -= size
	}
	end := point
	lineEnd := b.lineEndAt(point)
	for end < lineEnd {
		r, size := utf8.DecodeRuneInString(b.text()[end:lineEnd])
		if r == utf8.RuneError && size == 1 {
			break
		}
		if r == '\n' || r == '\r' || !unicode.IsSpace(r) {
			break
		}
		end += size
	}
	if start == end {
		return true
	}
	oldText := b.text()
	oldPoint := b.Point
	oldMod := b.Modified
	next := b.text()[:start] + b.text()[end:]
	pushUndo(b)
	b.replaceTextRange(start, end, "", next)
	b.Point = start
	b.Modified = true
	e := addEffect(res, "replace")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(start))
		effectArg(e, valInt(end))
	}
	resultDiff(res, "buffer."+b.Name+".text", valString(oldText), valString(b.text()))
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldPoint), valInt(b.Point))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldMod)), valInt(1))
	return true
}

func editUntabifyLine(line string, width int) string {
	content, hasCR := editSplitCR(line)
	if !strings.ContainsRune(content, '\t') {
		return line
	}
	var b strings.Builder
	col := 0
	for i := 0; i < len(content); {
		r, size := utf8.DecodeRuneInString(content[i:])
		if size <= 0 {
			size = 1
		}
		if r == '\t' && !(r == utf8.RuneError && size == 1) {
			adv := width - (col % width)
			if adv <= 0 {
				adv = width
			}
			for k := 0; k < adv; k++ {
				b.WriteByte(' ')
			}
			col += adv
			i += size
			continue
		}
		b.WriteString(content[i : i+size])
		if r == '\n' || r == '\r' {
			col = 0
		} else {
			col++
		}
		i += size
	}
	return editJoinCR(b.String(), hasCR)
}

func editUntabifyCore(core *SliceCore, res *SliceResult, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	width, _, errMsg := editArgWidth(args, editTabStopWidth, false)
	if errMsg != "" {
		failResult(res, errMsg)
		return false
	}
	spans := editSplitLines(b.text())
	if len(spans) == 0 {
		return true
	}
	startLine, endLine, hasSel := editSelectionLines(b, spans)
	if !hasSel {
		startLine, endLine = 0, len(spans)-1
	}
	results := make([]editLineResult, len(spans))
	for i := range spans {
		line := b.text()[spans[i].start:spans[i].rawEnd]
		if i >= startLine && i <= endLine {
			line = editUntabifyLine(line, width)
		}
		results[i] = editLineResult{line: line}
	}
	return applyEditLineResults(core, res, "untabify", results, startLine, endLine)
}

/* ------------------------------------------------------------------------- */
/* Newline / indentation / JsDoc continuation / self-insert parity */

const editMaxIndentLevels = 16

type editBraceOpen struct {
	ch         byte
	lineIndent string
}

type editBraceState struct {
	stack     []editBraceOpen
	inLine    bool
	inBlock   bool
	quote     byte
	lineLead  string
	inLeading bool
}

func (s *editBraceState) resetLine() {
	s.lineLead = ""
	s.inLeading = true
}

func editBraceOpenFor(ch byte) byte {
	switch ch {
	case '}':
		return '{'
	case ')':
		return '('
	case ']':
		return '['
	}
	return 0
}

func editBraceCloseFor(ch byte) byte {
	switch ch {
	case '{':
		return '}'
	case '(':
		return ')'
	case '[':
		return ']'
	}
	return 0
}

// editBraceStateFeed scans repl/text from start to end with a small lexical
// state machine: line/block comments, single/double/backtick strings with
// backslash escapes, and delimiter nesting. It deliberately does not parse
// regex literals, template ${} interpolation, preprocessor conditionals, or
// full language grammar; this is the bounded heuristic documented in README.
func editBraceStateFeed(s *editBraceState, text string, start, end int) {
	if start < 0 {
		start = 0
	}
	if end > len(text) {
		end = len(text)
	}
	for i := start; i < end; i++ {
		c := text[i]
		if s.inLine {
			if c == '\n' {
				s.inLine = false
				s.resetLine()
			}
			continue
		}
		if s.inBlock {
			if c == '*' && i+1 < end && text[i+1] == '/' {
				s.inBlock = false
				i++
				continue
			}
			if c == '\n' {
				s.resetLine()
			}
			continue
		}
		if s.quote != 0 {
			if c == '\\' {
				if i+1 < end {
					i++
					if text[i] == '\n' {
						s.resetLine()
					}
				}
				continue
			}
			if c == s.quote {
				s.quote = 0
				continue
			}
			if c == '\n' {
				if s.quote != '`' {
					s.quote = 0
				}
				s.resetLine()
			}
			continue
		}
		if c == '\n' {
			s.resetLine()
			continue
		}
		if s.inLeading {
			if c == ' ' || c == '\t' {
				s.lineLead += string(c)
			} else {
				s.inLeading = false
			}
		}
		if c == '/' && i+1 < end && text[i+1] == '/' {
			s.inLine = true
			i++
			continue
		}
		if c == '/' && i+1 < end && text[i+1] == '*' {
			s.inBlock = true
			i++
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			s.quote = c
			continue
		}
		if c == '{' || c == '(' || c == '[' {
			s.stack = append(s.stack, editBraceOpen{ch: c, lineIndent: s.lineLead})
			continue
		}
		if close := editBraceOpenFor(c); close != 0 {
			if n := len(s.stack); n > 0 && s.stack[n-1].ch == close {
				s.stack = s.stack[:n-1]
			}
		}
	}
}

func editBraceStacks(text string, lineStart, cursor int) ([]editBraceOpen, []editBraceOpen) {
	st := editBraceState{inLeading: true}
	if lineStart < 0 {
		lineStart = 0
	}
	if lineStart > len(text) {
		lineStart = len(text)
	}
	if cursor < lineStart {
		cursor = lineStart
	}
	if cursor > len(text) {
		cursor = len(text)
	}
	editBraceStateFeed(&st, text, 0, lineStart)
	lineStack := make([]editBraceOpen, len(st.stack))
	copy(lineStack, st.stack)
	editBraceStateFeed(&st, text, lineStart, cursor)
	cursorStack := make([]editBraceOpen, len(st.stack))
	copy(cursorStack, st.stack)
	return lineStack, cursorStack
}

func editExtLower(b *Buffer) string {
	if b == nil {
		return ""
	}
	base := filepath.Base(filepath.ToSlash(b.Name))
	return strings.ToLower(filepath.Ext(base))
}

func editExtIn(ext string, list ...string) bool {
	for _, x := range list {
		if ext == x {
			return true
		}
	}
	return false
}

func editIsJsExt(ext string) bool {
	return editExtIn(ext, ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts")
}

func editIsCssExt(ext string) bool {
	return editExtIn(ext, ".css", ".scss", ".sass", ".less")
}

func editIsCExt(ext string) bool {
	return editExtIn(ext, ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx", ".m", ".mm")
}

func editIsOtherBlockExt(ext string) bool {
	return editExtIn(ext, ".go", ".java", ".rs", ".swift", ".kt", ".kts",
		".cs", ".php", ".proto", ".dart", ".zig", ".scala")
}

func editIsJsonExt(ext string) bool {
	return editExtIn(ext, ".json", ".jsonc", ".json5")
}

func editIsBraceLang(b *Buffer) bool {
	ext := editExtLower(b)
	return editIsJsExt(ext) || editIsCssExt(ext) || editIsCExt(ext) ||
		editIsOtherBlockExt(ext) || editIsJsonExt(ext)
}

func editAllowsSelfIndent(b *Buffer) bool {
	ext := editExtLower(b)
	return editIsJsExt(ext) || editIsCssExt(ext) || editIsCExt(ext) || ext == ".go"
}

func editAllowsJsDocContinue(b *Buffer) bool {
	ext := editExtLower(b)
	return editIsJsExt(ext) || editIsCssExt(ext) || editIsCExt(ext) ||
		editIsOtherBlockExt(ext)
}

func editLineBoundsAt(text string, pos int) (int, int, int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(text) {
		pos = len(text)
	}
	start := strings.LastIndexByte(text[:pos], '\n') + 1
	rawEnd := strings.IndexByte(text[start:], '\n')
	if rawEnd < 0 {
		rawEnd = len(text)
	} else {
		rawEnd += start
	}
	contentEnd := rawEnd
	if contentEnd > start && text[contentEnd-1] == '\r' {
		contentEnd--
	}
	return start, contentEnd, rawEnd
}

func editLineBreakAt(text string, contentEnd, rawEnd int) string {
	if rawEnd > contentEnd && contentEnd < len(text) && text[contentEnd] == '\r' {
		return "\r\n"
	}
	if rawEnd > contentEnd && contentEnd < len(text) && text[contentEnd] == '\n' {
		return "\n"
	}
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func editLeadingWS(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

func editTrimLeftWS(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[i:]
}

func editIndentUnit(b *Buffer, args []string, lineLeading string) (string, string) {
	explicit := len(args) > 0 && args[0] != ""
	width, tabs, errMsg := editArgWidth(args, editIndentWidth, true)
	if errMsg != "" {
		return "", errMsg
	}
	if tabs || (!explicit && strings.ContainsRune(lineLeading, '\t')) {
		return "\t", ""
	}
	return strings.Repeat(" ", width), ""
}

// editNewlineIndentFor computes the indentation inserted by new line and
// indent at byte offset from, before any newline replacement. Plain files
// copy the current line's leading whitespace. Brace-language files copy the
// current line's leading whitespace, align a leading closing delimiter with
// its matching opener's line, add one indent unit per unclosed opener on the
// line before the break, and use the innermost opener's context for
// whitespace-only lines.
func editNewlineIndentFor(b *Buffer, args []string, from int) (string, string) {
	if from < 0 {
		from = 0
	}
	if from > len(b.text()) {
		from = len(b.text())
	}
	lineStart, contentEnd, _ := editLineBoundsAt(b.text(), from)
	lineText := b.text()[lineStart:contentEnd]
	leading := editLeadingWS(lineText)
	unit, errMsg := editIndentUnit(b, args, leading)
	if errMsg != "" {
		return "", errMsg
	}
	if !editIsBraceLang(b) {
		return leading, ""
	}
	lineStack, cursorStack := editBraceStacks(b.text(), lineStart, from)
	if editIsBlank(lineText) {
		if len(lineStack) > 0 {
			return lineStack[len(lineStack)-1].lineIndent + unit, ""
		}
		return "", ""
	}
	temp := make([]editBraceOpen, len(lineStack))
	copy(temp, lineStack)
	baseIndent := leading
	i := len(leading)
	if i < len(lineText) {
		for {
			j := i
			for j < len(lineText) && (lineText[j] == ' ' || lineText[j] == '\t') {
				j++
			}
			if j >= len(lineText) {
				break
			}
			open := editBraceOpenFor(lineText[j])
			if open == 0 {
				break
			}
			if n := len(temp); n > 0 && temp[n-1].ch == open {
				baseIndent = temp[n-1].lineIndent
				temp = temp[:n-1]
			} else {
				baseIndent = ""
			}
			i = j + 1
		}
	}
	delta := len(cursorStack) - len(temp)
	if delta > editMaxIndentLevels {
		delta = editMaxIndentLevels
	}
	for k := 0; k < delta; k++ {
		baseIndent += unit
	}
	return baseIndent, ""
}

func editDesiredLineIndent(text string, b *Buffer, lineStart, contentEnd int, args []string) string {
	lineText := text[lineStart:contentEnd]
	leading := editLeadingWS(lineText)
	if !editIsBraceLang(b) {
		return leading
	}
	unit, errMsg := editIndentUnit(b, args, leading)
	if errMsg != "" {
		return leading
	}
	_ = unit
	lineStack, _ := editBraceStacks(text, lineStart, lineStart)
	temp := make([]editBraceOpen, len(lineStack))
	copy(temp, lineStack)
	baseIndent := leading
	i := len(leading)
	consumed := false
	for i < len(lineText) {
		j := i
		for j < len(lineText) && (lineText[j] == ' ' || lineText[j] == '\t') {
			j++
		}
		if j >= len(lineText) {
			break
		}
		open := editBraceOpenFor(lineText[j])
		if open == 0 {
			break
		}
		if n := len(temp); n > 0 && temp[n-1].ch == open {
			baseIndent = temp[n-1].lineIndent
			temp = temp[:n-1]
		} else {
			baseIndent = ""
		}
		consumed = true
		i = j + 1
	}
	if !consumed {
		return leading
	}
	return baseIndent
}

func editActiveSelection(b *Buffer) (int, int, bool) {
	if b == nil {
		return 0, 0, false
	}
	if b.HasMark && b.MarkActive && b.Mark != b.Point {
		lo, hi, ok := markRegion(b)
		return lo, hi, ok
	}
	return editClampPos(b.text(), b.Point), editClampPos(b.text(), b.Point), false
}

func editReplaceActiveSelection(core *SliceCore, res *SliceResult, b *Buffer, text string) bool {
	lo, hi, sel := editActiveSelection(b)
	if lo > len(b.text()) {
		lo = len(b.text())
	}
	if hi > len(b.text()) {
		hi = len(b.text())
	}
	next := b.text()[:lo] + text + b.text()[hi:]
	if len(next) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	newPoint := lo + len(text)
	mapMark := func(off int) int {
		if sel {
			return newPoint
		}
		return mapOffsetReplace(off, lo, hi, len(text))
	}
	return replaceRangeMappedCore(core, b, lo, hi, text, newPoint, mapMark, res)
}

// editOpenLineCore inserts a single line break at point or replaces the
// active selection with one, matching CodeMirror splitLine: point stays at the
// insertion offset (on the line before the newly opened line), including after
// replacing a selection.
func editOpenLineCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	lo, hi, sel := editActiveSelection(b)
	if lo > len(b.text()) {
		lo = len(b.text())
	}
	if hi > len(b.text()) {
		hi = len(b.text())
	}
	if len(b.text())-(hi-lo)+1 > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	newPoint := lo
	oldPoint := b.Point
	oldHasMark := b.HasMark
	oldMark := b.Mark
	mapMark := func(off int) int {
		if sel || (!sel && oldHasMark && oldMark == oldPoint) {
			return newPoint
		}
		return mapOffsetReplace(off, lo, hi, 1)
	}
	return replaceRangeMappedCore(core, b, lo, hi, "\n", newPoint, mapMark, res)
}

func editNewlineCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	lo, hi, sel := editActiveSelection(b)
	if lo > len(b.text()) {
		lo = len(b.text())
	}
	if hi > len(b.text()) {
		hi = len(b.text())
	}
	lineStart, contentEnd, rawEnd := editLineBoundsAt(b.text(), lo)
	_ = lineStart
	nl := editLineBreakAt(b.text(), contentEnd, rawEnd)
	if len(b.text())-(hi-lo)+len(nl) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	newPoint := lo + len(nl)
	oldPoint := b.Point
	oldHasMark := b.HasMark
	oldMark := b.Mark
	mapMark := func(off int) int {
		if sel || (!sel && oldHasMark && oldMark == oldPoint) {
			return newPoint
		}
		return mapOffsetReplace(off, lo, hi, len(nl))
	}
	return replaceRangeMappedCore(core, b, lo, hi, nl, newPoint, mapMark, res)
}

// editFindBlockCommentAt returns the first /* ... */ block comment that
// contains pos (including pos at its closing end). It skips quoted strings,
// line comments, and escapes with the same bounded lexical rules as the
// brace scanner.
func editFindBlockCommentAt(text string, pos int) (int, int, bool) {
	if pos < 0 {
		pos = 0
	}
	var quote byte
	for i := 0; i < len(text); {
		c := text[i]
		if quote != 0 {
			if c == '\\' {
				if i+1 < len(text) {
					i += 2
					continue
				}
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			if c == '\n' && quote != '`' {
				quote = 0
			}
			i++
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '/' {
			j := strings.IndexByte(text[i+2:], '\n')
			if j < 0 {
				i = len(text)
			} else {
				i = i + 2 + j + 1
			}
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '*' {
			closeRel := strings.Index(text[i+2:], "*/")
			compEnd := len(text)
			if closeRel >= 0 {
				compEnd = i + 2 + closeRel + 2
			}
			if pos >= i && pos <= compEnd {
				return i, compEnd, true
			}
			if compEnd > i {
				i = compEnd
				continue
			}
			i += 2
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			quote = c
		}
		i++
	}
	return 0, 0, false
}

func editJsDocContinueCore(core *SliceCore, res *SliceResult, b *Buffer, indentArgs []string) bool {
	if b == nil || !editAllowsJsDocContinue(b) {
		return false
	}
	lo, hi, sel := editActiveSelection(b)
	_ = lo
	_ = hi
	if sel {
		return false
	}
	pos := editClampPos(b.text(), b.Point)
	start, end, ok := editFindBlockCommentAt(b.text(), pos)
	if !ok || start+3 > len(b.text()) || b.text()[start:start+3] != "/**" {
		return false
	}
	if end >= start+4 && strings.HasSuffix(b.text()[:end], "*/") {
		if pos >= end-2 && pos <= end {
			return false
		}
	}
	_, contentEnd, rawEnd := editLineBoundsAt(b.text(), pos)
	sStart, _, _ := editLineBoundsAt(b.text(), start)
	offset := start - sStart + 1
	if offset < 0 {
		return false
	}
	indentStr := strings.Repeat(" ", offset)
	rest := strings.TrimSpace(b.text()[pos:contentEnd])
	nl := editLineBreakAt(b.text(), contentEnd, rawEnd)
	insert := nl + indentStr + "* " + rest
	if len(b.text())-(contentEnd-pos)+len(insert) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	newPoint := pos + len(nl) + len(indentStr) + 2
	mapMark := func(off int) int {
		return mapOffsetReplace(off, pos, contentEnd, len(insert))
	}
	return replaceRangeMappedCore(core, b, pos, contentEnd, insert, newPoint, mapMark, res)
}

func editNewlineAndIndentCore(core *SliceCore, res *SliceResult, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	lo, hi, sel := editActiveSelection(b)
	indent, errMsg := editNewlineIndentFor(b, args, lo)
	if errMsg != "" {
		failResult(res, errMsg)
		return false
	}
	if !sel && editJsDocContinueCore(core, res, b, args) {
		return true
	}
	if lo > len(b.text()) {
		lo = len(b.text())
	}
	if hi > len(b.text()) {
		hi = len(b.text())
	}
	lineStart, contentEnd, rawEnd := editLineBoundsAt(b.text(), lo)
	start, end := lo, hi
	for end < contentEnd && (b.text()[end] == ' ' || b.text()[end] == '\t') {
		end++
	}
	if start > lineStart && start-lineStart < 100 {
		prefix := b.text()[lineStart:start]
		if editTrimLeftWS(prefix) == "" {
			start = lineStart
		}
	}
	nl := editLineBreakAt(b.text(), contentEnd, rawEnd)
	repl := nl + indent
	if len(b.text())-(end-start)+len(repl) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	newPoint := start + len(repl)
	oldPoint := b.Point
	oldHasMark := b.HasMark
	oldMark := b.Mark
	mapMark := func(off int) int {
		if sel || (!sel && oldHasMark && oldMark == oldPoint) {
			return newPoint
		}
		return mapOffsetReplace(off, start, end, len(repl))
	}
	return replaceRangeMappedCore(core, b, start, end, repl, newPoint, mapMark, res)
}

func editLineMatchesJsDocClose(lineText string) bool {
	leading := editLeadingWS(lineText)
	if len(leading) == 0 || len(leading) >= len(lineText) {
		return false
	}
	return lineText[len(leading):] == "* "
}

func editInsertSlashCore(core *SliceCore, res *SliceResult, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	count := 1
	if len(args) > 0 && args[0] != "" {
		w, _, errMsg := editArgWidth(args, 1, false)
		if errMsg != "" {
			failResult(res, "insert count must be between 1 and 16")
			return false
		}
		count = w
	}
	_, _, sel := editActiveSelection(b)
	if !sel && editAllowsJsDocContinue(b) {
		pos := editClampPos(b.text(), b.Point)
		lineStart, contentEnd, _ := editLineBoundsAt(b.text(), pos)
		lineText := b.text()[lineStart:contentEnd]
		rest := strings.TrimSpace(b.text()[pos:contentEnd])
		if rest == "" && !strings.Contains(lineText, "*/") &&
			editLineMatchesJsDocClose(lineText) {
			if start, end, ok := editFindBlockCommentAt(b.text(), pos); ok &&
				start+3 <= len(b.text()) && b.text()[start:start+3] == "/**" && pos <= end {
				repStart := contentEnd - 1
				repEnd := contentEnd
				if repStart >= 0 && repEnd <= len(b.text()) {
					mapMark := func(off int) int {
						return mapOffsetReplace(off, repStart, repEnd, 1)
					}
					newPoint := mapOffsetReplace(pos, repStart, repEnd, 1)
					return replaceRangeMappedCore(core, b, repStart, repEnd, "/", newPoint, mapMark, res)
				}
			}
		}
	}
	text := strings.Repeat("/", count)
	if b.Overwrite {
		return insertTextCore(core, text, res)
	}
	return editReplaceActiveSelection(core, res, b, text)
}

func editSelfInsertAndIndentCore(core *SliceCore, res *SliceResult, args []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	inserted := "}"
	indentArgs := []string(nil)
	if len(args) > 0 && args[0] != "" {
		inserted = args[0]
		if len(args) > 1 {
			indentArgs = args[1:]
		}
	}
	if inserted == "" || len(inserted) > 64 ||
		strings.ContainsAny(inserted, "\r\n") {
		failResult(res, "self insert text must be non-empty single line")
		return false
	}
	lo, hi, sel := editActiveSelection(b)
	if lo > len(b.text()) {
		lo = len(b.text())
	}
	if hi > len(b.text()) {
		hi = len(b.text())
	}
	if !sel && b.Overwrite {
		hi = overwriteConsumeEnd(b.text(), lo, inserted)
	}
	if len(b.text())-(hi-lo)+len(inserted) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	old := b.text()
	intermediate := old[:lo] + inserted + old[hi:]
	posMid := lo + len(inserted)
	lineStart, contentEnd, _ := editLineBoundsAt(intermediate, posMid)
	lineContent := intermediate[lineStart:contentEnd]
	desired := editDesiredLineIndent(intermediate, b, lineStart, contentEnd, indentArgs)
	trimmed := editTrimLeftWS(lineContent)
	finalLine := desired + trimmed
	finalText := intermediate[:lineStart] + finalLine + intermediate[contentEnd:]
	if len(finalText) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	leadLen := len(lineContent) - len(trimmed)
	mapMark := func(off int) int {
		midOff := mapOffsetReplace(off, lo, hi, len(inserted))
		return mapOffsetReplace(midOff, lineStart, lineStart+leadLen, len(desired))
	}
	newPoint := mapOffsetReplace(posMid, lineStart, lineStart+leadLen, len(desired))
	if newPoint < 0 {
		newPoint = 0
	}
	if newPoint > len(finalText) {
		newPoint = len(finalText)
	}
	prefix := 0
	maxPrefix := len(old)
	if len(finalText) < maxPrefix {
		maxPrefix = len(finalText)
	}
	for prefix < maxPrefix && old[prefix] == finalText[prefix] {
		prefix++
	}
	suffix := 0
	maxSuffix := len(old) - prefix
	if len(finalText)-prefix < maxSuffix {
		maxSuffix = len(finalText) - prefix
	}
	for suffix < maxSuffix &&
		old[len(old)-1-suffix] == finalText[len(finalText)-1-suffix] {
		suffix++
	}
	start := prefix
	end := len(old) - suffix
	repl := finalText[start : len(finalText)-suffix]
	if finalText == old {
		if newPoint != b.Point {
			moveTo(core, newPoint, res)
		}
		return true
	}
	if sel {
		mapMark = func(off int) int { return newPoint }
	}
	return replaceRangeMappedCore(core, b, start, end, repl, newPoint, mapMark, res)
}

/* ------------------------------------------------------------------------- */
/* Line sorting (GAP-06: Bred sort buffer lines / sort lines) */

// editSortLine describes one logical line inside a sortable region. rawStart
// and rawLen are relative to the region start and include a trailing '\r'
// when present; contentLen excludes that CR so CRLF files compare by line
// content while the terminator moves with its line. Sorting itself is a
// stable bytewise UTF-8/code-point ascending order (the existing native
// deterministic ordering convention, not locale-sensitive JS localeCompare).
type editSortLine struct {
	rawStart   int
	rawLen     int
	contentLen int
}

func editSortSplitRange(text string) ([]editSortLine, bool) {
	trailingNewline := strings.HasSuffix(text, "\n")
	lines := make([]editSortLine, 0, strings.Count(text, "\n")+1)
	start := 0
	appendLine := func(end int) {
		rawLen := end - start
		contentLen := rawLen
		if contentLen > 0 && text[end-1] == '\r' {
			contentLen--
		}
		lines = append(lines, editSortLine{
			rawStart: start, rawLen: rawLen, contentLen: contentLen,
		})
	}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			appendLine(i)
			start = i + 1
		}
	}
	if start < len(text) || !trailingNewline {
		appendLine(len(text))
	}
	return lines, trailingNewline
}

func editSortBuild(text string, lines []editSortLine, trailing bool) (string, []int) {
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a := lines[order[i]]
		b := lines[order[j]]
		ac := text[a.rawStart : a.rawStart+a.contentLen]
		bc := text[b.rawStart : b.rawStart+b.contentLen]
		return ac < bc
	})
	newStarts := make([]int, len(lines))
	var builder strings.Builder
	builder.Grow(len(text))
	for k, orig := range order {
		line := lines[orig]
		newStarts[orig] = builder.Len()
		builder.WriteString(text[line.rawStart : line.rawStart+line.rawLen])
		if k < len(order)-1 || trailing {
			builder.WriteByte('\n')
		}
	}
	return builder.String(), newStarts
}

func editSortOffsetMap(off, base, rangeLen int, lines []editSortLine,
	newStarts []int, trailing bool) int {
	if off < base {
		return off
	}
	if off > base+rangeLen {
		off = base + rangeLen
	}
	rel := off - base
	if trailing && rel == rangeLen {
		return base + rangeLen
	}
	for i := range lines {
		line := lines[i]
		if rel <= line.rawStart+line.rawLen {
			within := rel - line.rawStart
			if within < 0 {
				within = 0
			}
			if within > line.rawLen {
				within = line.rawLen
			}
			pos := base + newStarts[i] + within
			if pos > base+rangeLen {
				pos = base + rangeLen
			}
			return pos
		}
	}
	return base + rangeLen
}

func editSortCore(core *SliceCore, res *SliceResult, whole bool) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	start, end := 0, len(b.text())
	if !whole && b.HasMark {
		lo, hi, _ := markRegion(b)
		if hi > lo {
			start, end = lo, hi
		}
	}
	region := b.text()[start:end]
	lines, trailing := editSortSplitRange(region)
	sorted, newStarts := editSortBuild(region, lines, trailing)
	if sorted == region {
		return true
	}
	mapOffset := func(off int) int {
		return editSortOffsetMap(off, start, end-start, lines, newStarts, trailing)
	}
	newPoint := mapOffset(b.Point)
	return replaceRangeMappedCore(core, b, start, end, sorted, newPoint, mapOffset, res)
}

/* ------------------------------------------------------------------------- */
/* Command / key dispatch hooks */

func handleEditOpsCommand(core *SliceCore, cmd string, args []string, res *SliceResult) (bool, bool) {
	switch cmd {
	case "indent line", "indent region", "indent buffer",
		"unindent line", "unindent region", "unindent buffer",
		"indent rigidly":
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editIndentCore(core, res, cmd, args)
	case "comment region", "uncomment region", "toggle comment region":
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editCommentCore(core, res, cmd, args)
	case "flush trailing whitespace", "delete trailing whitespace":
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editFlushTrailingCore(core, res, args)
	case "flush lines", "flush lines regex", "keep lines", "keep lines regex":
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editFilterCore(core, res, cmd, args)
	case "trim":
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editTrimCore(core, res)
	case "untabify":
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editUntabifyCore(core, res, args)
	case "sort buffer lines", "sort lines":
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editSortCore(core, res, cmd == "sort buffer lines")
	case "new line", "new-line":
		setCommand(res, "new line")
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editNewlineCore(core, res)
	case "open line", "open-line":
		setCommand(res, "open line")
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editOpenLineCore(core, res)
	case "new line and indent", "new-line-and-indent":
		setCommand(res, "new line and indent")
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editNewlineAndIndentCore(core, res, args)
	case "insert /", "insert-slash":
		setCommand(res, "insert /")
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editInsertSlashCore(core, res, args)
	case "self insert and indent", "self-insert-and-indent":
		setCommand(res, "self insert and indent")
		if !requireBuffer(core, res) {
			return true, false
		}
		return true, editSelfInsertAndIndentCore(core, res, args)
	}
	return false, false
}

func handleEditOpsKey(core *SliceCore, seq string, toks []string, u int, res *SliceResult) (bool, bool) {
	if len(toks) == 2 && toks[0] == "C-c" && toks[1] == ";" {
		setCommand(res, "comment region")
		if !requireBuffer(core, res) {
			return true, false
		}
		mode := "comment region"
		if u == 4 {
			mode = "uncomment region"
		}
		return true, editCommentCore(core, res, mode, nil)
	}
	if len(toks) == 1 {
		switch toks[0] {
		case "A-z":
			setCommand(res, "trim")
			if !requireBuffer(core, res) {
				return true, false
			}
			return true, editTrimCore(core, res)
		case "C-j", "A-j":
			setCommand(res, "new line")
			if !requireBuffer(core, res) {
				return true, false
			}
			return true, editNewlineCore(core, res)
		}
	}
	return false, false
}
