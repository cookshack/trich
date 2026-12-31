package logic

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

/* Electron-Bred-style editor key/command helpers.
 *
 * Additive to the core keymap: word deletion into the bounded kill ring,
 * word casing, word/char transposition, non-mutating region counts, and
 * parser-free line/indentation top-level navigation. Every mutating command
 * uses one undo snapshot, maps an active mark through the edit, updates
 * point/modified/text diffs, and leaves no-ops free of undo/modified/
 * kill-ring changes. Top-level navigation and count region never mutate
 * buffer text, point (for count), mark, undo, or dirty state. */

type editCaseOp int

const (
	editCaseCapitalize editCaseOp = iota
	editCaseLower
	editCaseUpper
)

func editClampPos(text string, pos int) int {
	if pos < 0 {
		return 0
	}
	if pos > len(text) {
		return len(text)
	}
	return pos
}

func editDecodeRuneAt(text string, pos int) (rune, int) {
	r, size := utf8.DecodeRuneInString(text[pos:])
	if size <= 0 {
		size = 1
	}
	return r, size
}

func editDecodeRuneSlice(s string) (rune, int) {
	r, size := utf8.DecodeRuneInString(s)
	if size <= 0 {
		size = 1
	}
	return r, size
}

func editGroupCat(r rune) int {
	if unicode.IsSpace(r) {
		return 1
	}
	// CodeMirror's charCategorizer treats Unicode Alphabetic/Number plus '_'
	// as Word; '$' is Other for group selection (unlike Trich's token regex).
	if r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) {
		return 0
	}
	return 2
}

// groupForwardEnd follows CodeMirror's moveByGroup/selectGroupRight used by
// Trich's caseWord: a word run, punctuation run, or leading whitespace followed
// by one non-whitespace run. Offsets are UTF-8 byte positions.
func groupForwardEnd(text string, pos int) int {
	pos = editClampPos(text, pos)
	if pos >= len(text) {
		return pos
	}
	r, size := editDecodeRuneAt(text, pos)
	cat := editGroupCat(r)
	i := pos + size
	if cat == 1 {
		for i < len(text) {
			r2, s2 := editDecodeRuneAt(text, i)
			if editGroupCat(r2) != 1 {
				break
			}
			i += s2
		}
		if i >= len(text) {
			return i
		}
		r2, s2 := editDecodeRuneAt(text, i)
		cat = editGroupCat(r2)
		i += s2
	}
	for i < len(text) {
		r2, s2 := editDecodeRuneAt(text, i)
		if editGroupCat(r2) != cat {
			break
		}
		i += s2
	}
	return i
}

func caseWordTransform(s string, op editCaseOp) string {
	switch op {
	case editCaseUpper:
		return strings.ToUpper(s)
	case editCaseLower:
		return strings.ToLower(s)
	case editCaseCapitalize:
		idx := -1
		for i := 0; i < len(s); {
			r, size := editDecodeRuneAt(s, i)
			if isWordRune(r) {
				idx = i
				break
			}
			i += size
		}
		if idx < 0 {
			return s
		}
		_, size := editDecodeRuneAt(s, idx)
		first := strings.ToUpper(s[idx : idx+size])
		return s[:idx] + first + strings.ToLower(s[idx+size:])
	}
	return s
}

func mapOffsetReplace(off, start, end, replLen int) int {
	if off <= start {
		return off
	}
	if off >= end {
		return off + replLen - (end - start)
	}
	rel := off - start
	if rel > replLen {
		rel = replLen
	}
	return start + rel
}

// replaceRangeMappedCore applies one undoable replacement, updating point,
// active mark (through mapMark), modified, effects, and canonical diffs. A
// text no-op still permits a pure point move without touching undo/dirty.
func replaceRangeMappedCore(core *SliceCore, b *Buffer, start, end int, repl string,
	newPoint int, mapMark func(int) int, res *SliceResult) bool {
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	length := b.textLen()
	if start < 0 {
		start = 0
	} else if start > length {
		start = length
	}
	if end < 0 {
		end = 0
	} else if end > length {
		end = length
	}
	if start > end {
		start, end = end, start
	}
	newLen := length - (end - start) + len(repl)
	if newPoint < 0 {
		newPoint = 0
	} else if newPoint > newLen {
		newPoint = newLen
	}
	oldPoint := b.Point
	oldMod := b.Modified
	removed := b.textSlice(start, end)
	if removed == repl {
		if newPoint != b.Point {
			moveTo(core, newPoint, res)
		}
		return true
	}
	fastStore := res.SkipTextDiffs && b.canUseTextStore()
	oldText := ""
	if !fastStore {
		oldText = b.text()
	}
	oldHasMark := b.HasMark
	oldMark := b.Mark
	pushUndo(b)
	if fastStore {
		b.replaceTextRangeStore(start, end, repl)
	} else {
		nextText := oldText[:start] + repl + oldText[end:]
		b.replaceTextRange(start, end, repl, nextText)
	}
	b.Point = newPoint
	b.Modified = true
	if oldHasMark && mapMark != nil {
		nm := mapMark(oldMark)
		nm = editClampPos(b.text(), nm)
		b.Mark = nm
	}
	e := addEffect(res, "replace")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(start))
		effectArg(e, valInt(end))
	}
	if !fastStore {
		resultDiff(res, "buffer."+b.Name+".text", valString(oldText), valString(b.text()))
	}
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldPoint), valInt(b.Point))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldMod)), valInt(1))
	if oldHasMark && oldMark != b.Mark {
		resultDiff(res, markDiffKey(b), valInt(oldMark), valInt(b.Mark))
	}
	return true
}
func deleteWordCore(core *SliceCore, forward bool, count int, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if count < 1 {
		count = 1
	}
	if count > 4096 {
		count = 4096
	}
	point := editClampPos(b.text(), b.Point)
	start, end := point, point
	if forward {
		pos := point
		for i := 0; i < count; i++ {
			next := wordForwardPos(b.text(), pos)
			if next == pos {
				break
			}
			pos = next
		}
		end = pos
	} else {
		pos := point
		for i := 0; i < count; i++ {
			prev := wordBackwardPos(b.text(), pos)
			if prev == pos {
				break
			}
			pos = prev
		}
		start = pos
	}
	if end <= start {
		return true
	}
	removed := b.text()[start:end]
	if len(removed) > sliceKillRingMaxEntryBytes {
		failResult(res, "word too large for kill ring")
		return false
	}
	if !core.killRingAdd(removed, false) {
		failResult(res, "word too large for kill ring")
		return false
	}
	mapMark := func(off int) int {
		if off <= start {
			return off
		}
		if off >= end {
			return off - (end - start)
		}
		return start
	}
	if !replaceRangeMappedCore(core, b, start, end, "", start, mapMark, res) {
		return false
	}
	res.ClipboardAction = "delete-word"
	res.Clipboard = core.killRingHead()
	core.LastKillLine = false
	core.LastYank = false
	return true
}

func caseWordCore(core *SliceCore, op editCaseOp, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	point := editClampPos(b.text(), b.Point)
	end := groupForwardEnd(b.text(), point)
	if end <= point {
		return true
	}
	orig := b.text()[point:end]
	next := caseWordTransform(orig, op)
	if next == orig {
		moveTo(core, end, res)
		return true
	}
	newPoint := point + len(next)
	mapMark := func(off int) int {
		return mapOffsetReplace(off, point, end, len(next))
	}
	return replaceRangeMappedCore(core, b, point, end, next, newPoint, mapMark, res)
}

func wordForwardRange(text string, pos int) (int, int, bool) {
	pos = editClampPos(text, pos)
	for i := pos; i < len(text); {
		r, size := editDecodeRuneAt(text, i)
		if isWordRune(r) {
			start := i
			j := i + size
			for j < len(text) {
				r2, s2 := editDecodeRuneAt(text, j)
				if !isWordRune(r2) {
					break
				}
				j += s2
			}
			return start, j, true
		}
		i += size
	}
	return 0, 0, false
}

func wordBackwardRange(text string, pos int) (int, int, bool) {
	pos = editClampPos(text, pos)
	for i := pos; i > 0; {
		prev := utf8PrevPos(text, i)
		r, _ := editDecodeRuneSlice(text[prev:i])
		if isWordRune(r) {
			end := i
			j := prev
			for j > 0 {
				p2 := utf8PrevPos(text, j)
				r2, _ := editDecodeRuneSlice(text[p2:j])
				if !isWordRune(r2) {
					break
				}
				j = p2
			}
			return j, end, true
		}
		i = prev
	}
	return 0, 0, false
}

func transposeWordsCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	point := editClampPos(b.text(), b.Point)
	r1Start, r1End, ok1 := wordForwardRange(b.text(), point)
	r2Start, r2End, ok2 := wordBackwardRange(b.text(), point)
	if !ok1 || !ok2 || r1End <= r1Start || r2End <= r2Start {
		return true
	}
	t1 := b.text()[r1Start:r1End]
	t2 := b.text()[r2Start:r2End]
	middle := b.text()[r2End:r1Start]
	repl := t1 + middle + t2
	nextText := b.text()[:r2Start] + repl + b.text()[r1End:]
	basePoint := r2Start + len(t1)
	finalPoint := wordForwardPos(nextText, basePoint)
	if nextText == b.text() {
		if finalPoint != b.Point {
			moveTo(core, finalPoint, res)
		}
		return true
	}
	mapMark := func(off int) int {
		if off <= r2Start {
			return off
		}
		if off >= r1End {
			return off
		}
		if off <= r2End {
			rel := off - r2Start
			if rel > len(t1) {
				rel = len(t1)
			}
			return r2Start + rel
		}
		if off < r1Start {
			return off + len(t1) - len(t2)
		}
		r1NewStart := r2Start + len(t1) + len(middle)
		rel := off - r1Start
		if rel > len(t2) {
			rel = len(t2)
		}
		return r1NewStart + rel
	}
	return replaceRangeMappedCore(core, b, r2Start, r1End, repl, finalPoint, mapMark, res)
}

func transposeCharsCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	text := b.text()
	point := editClampPos(text, b.Point)
	if point <= 0 || point >= len(text) {
		return true
	}
	if b.HasMark && b.Mark != b.Point {
		return true
	}
	lineStart := b.lineStartAt(point)
	lineEnd := b.lineEndAt(point)
	var from, to int
	if point == lineStart {
		from = point - 1
	} else {
		from = utf8PrevPos(text, point)
	}
	if point == lineEnd {
		to = point + 1
	} else {
		to = utf8NextPos(text, len(text), point)
		if to > lineEnd {
			to = lineEnd
		}
	}
	from = editClampPos(text, from)
	to = editClampPos(text, to)
	if from >= point || to <= point {
		return true
	}
	oldSeg := text[from:to]
	repl := text[point:to] + text[from:point]
	if repl == oldSeg {
		return true
	}
	oldPoint := point
	newPoint := from + len(repl)
	mapMark := func(off int) int {
		if off == oldPoint {
			return newPoint
		}
		return mapOffsetReplace(off, from, to, len(repl))
	}
	return replaceRangeMappedCore(core, b, from, to, repl, newPoint, mapMark, res)
}

func countRegionWords(text string) int {
	words := 0
	inWord := false
	for i := 0; i < len(text); {
		r, size := editDecodeRuneAt(text, i)
		if isWordRune(r) {
			if !inWord {
				words++
				inWord = true
			}
		} else {
			inWord = false
		}
		i += size
	}
	return words
}

func countRegionCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	lo, hi := 0, 0
	if b.HasMark {
		lo, hi, _ = markRegion(b)
	}
	chars := utf8.RuneCountInString(b.text()[lo:hi])
	words := countRegionWords(b.text()[lo:hi])
	lines := 0
	if hi > lo {
		startLine, _ := b.lineOfOffset(lo)
		endLine, _ := b.lineOfOffset(hi)
		lines = endLine - startLine + 1
	}
	echoSet(core, fmt.Sprintf("Region has %d lines, %d words, %d characters", lines, words, chars), res)
	return true
}

func topLevelLineClear(line string, extras []string) bool {
	line = strings.TrimSuffix(line, "\r")
	if line == "" {
		return true
	}
	if line[0] == ' ' || line[0] == '\t' {
		return true
	}
	for _, extra := range extras {
		if extra != "" && strings.HasPrefix(line, extra) {
			return true
		}
	}
	return false
}

func topLevelLine(b *Buffer, idx int, extras []string) bool {
	return topLevelLineClear(b.lineSlice(idx), extras)
}

func topLevelStartCore(core *SliceCore, res *SliceResult, extras []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	starts := b.ensureLineStarts()
	idx, _ := b.lineOfOffset(b.Point)
	for idx > 0 && !topLevelLine(b, idx, extras) {
		idx--
	}
	for idx > 0 && topLevelLine(b, idx, extras) {
		idx--
	}
	moveTo(core, starts[idx], res)
	return true
}

func topLevelEndCore(core *SliceCore, res *SliceResult, extras []string) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	starts := b.ensureLineStarts()
	last := len(starts) - 1
	idx, _ := b.lineOfOffset(b.Point)
	for idx < last && !topLevelLine(b, idx, extras) {
		idx++
	}
	for idx < last && topLevelLine(b, idx, extras) {
		idx++
	}
	moveTo(core, starts[idx], res)
	return true
}

/* ------------------------------------------------------------------------- */
/* Local dabbrev completion (Electron A-/ / complete) */

const (
	completeMaxScanBytes = 4 << 20
	completeMaxTries     = 1024
)

func (core *SliceCore) resetComplete() {
	core.CompleteActive = false
	core.CompleteBuf = nil
	core.CompleteWord = ""
	core.CompleteOrig = 0
	core.CompleteSuffixLen = 0
	core.CompleteTries = nil
}

func completeIsTokenRune(r rune) bool {
	return !unicode.IsSpace(r) && !unicode.IsControl(r)
}

// completeWordBefore mirrors Electron wode-complete getWord: take the
// whitespace-delimited word immediately before point on the current line
// (whitespace is charCode <= 32), trimmed and UTF-8 safe.
func completeWordBefore(text string, point, lineStart int) string {
	if point > len(text) {
		point = len(text)
	}
	if point <= lineStart {
		return ""
	}
	p1 := point
	for {
		if p1 >= len(text) {
			break
		}
		r, _ := utf8.DecodeRuneInString(text[p1:])
		if r > 32 {
			break
		}
		if p1 == lineStart {
			return ""
		}
		p1 = utf8PrevPos(text, p1)
		if p1 < lineStart {
			return ""
		}
	}
	for {
		if p1 == lineStart {
			break
		}
		if p1 >= len(text) {
			p1 = utf8PrevPos(text, p1)
			if p1 < lineStart {
				return ""
			}
			continue
		}
		r, _ := utf8.DecodeRuneInString(text[p1:])
		if r <= 32 {
			p1 = utf8NextPos(text, len(text), p1)
			break
		}
		if p1 == 0 {
			return ""
		}
		p1 = utf8PrevPos(text, p1)
		if p1 < lineStart {
			return ""
		}
	}
	if p1 < lineStart || p1 > point {
		return ""
	}
	return strings.TrimSpace(text[p1:point])
}

// completeLineCandidate scans one line for token-start occurrences of word
// followed by at least one non-whitespace token rune, returning the suffix
// after the word (leftmost or rightmost untried candidate).
func completeLineCandidate(line, word string, minStart, maxEnd int,
	rightmost bool, tried map[string]bool) (string, bool) {
	if maxEnd > len(line) {
		maxEnd = len(line)
	}
	if minStart < 0 {
		minStart = 0
	}
	if maxEnd <= minStart || word == "" {
		return "", false
	}
	lastSuffix := ""
	found := false
	i := 0
	for i < len(line) {
		r, size := utf8.DecodeRuneInString(line[i:])
		if !completeIsTokenRune(r) {
			i += size
			continue
		}
		prevSpace := i == 0
		if i > 0 {
			pr, _ := utf8.DecodeLastRuneInString(line[:i])
			prevSpace = unicode.IsSpace(pr)
		}
		tokStart := i
		j := i + size
		for j < len(line) {
			r2, s2 := utf8.DecodeRuneInString(line[j:])
			if !completeIsTokenRune(r2) {
				break
			}
			j += s2
		}
		tokEnd := j
		if prevSpace && tokStart >= minStart && tokEnd <= maxEnd &&
			tokEnd-tokStart > len(word) &&
			strings.HasPrefix(line[tokStart:tokEnd], word) {
			suffix := line[tokStart+len(word) : tokEnd]
			if tried == nil || !tried[suffix] {
				if !rightmost {
					return suffix, true
				}
				lastSuffix = suffix
				found = true
			}
		}
		i = j
	}
	return lastSuffix, found
}

func completeStateValid(core *SliceCore, b *Buffer) bool {
	if !core.CompleteActive || b == nil || core.CompleteBuf != b {
		return false
	}
	word := core.CompleteWord
	orig := core.CompleteOrig
	prevLen := core.CompleteSuffixLen
	if word == "" || len(core.CompleteTries) == 0 || prevLen <= 0 {
		return false
	}
	if orig < len(word) || orig > len(b.text()) || orig+prevLen > len(b.text()) {
		return false
	}
	if b.Point != orig+prevLen {
		return false
	}
	if b.text()[orig-len(word):orig] != word {
		return false
	}
	lastSuffix := core.CompleteTries[len(core.CompleteTries)-1]
	if len(lastSuffix) != prevLen || b.text()[orig:orig+prevLen] != lastSuffix {
		return false
	}
	return true
}

// completeFindCandidate searches phases mirroring Electron getRest:
// visible lines before point (backwards), visible lines after point (forward),
// whole current buffer before/after, then other open buffers in stable buffer
// order. The core has no scroll offset, so the visible window is approximated
// as core.Rows lines centered on point's line. Total scanned line bytes are
// bounded by completeMaxScanBytes; ctags/phase 7 are skipped.
func completeFindCandidate(core *SliceCore, b *Buffer, word string,
	tried map[string]bool) (string, bool) {
	if word == "" {
		return "", false
	}
	budget := completeMaxScanBytes
	stopped := false
	scanLine := func(text string, starts []int, li int,
		minAbs, maxAbs int, rightmost bool) (string, bool) {
		if stopped {
			return "", false
		}
		lineStart := starts[li]
		lineEnd := len(text)
		if li+1 < len(starts) {
			lineEnd = starts[li+1] - 1
		}
		lineLen := lineEnd - lineStart
		if lineLen > budget {
			stopped = true
			return "", false
		}
		budget -= lineLen
		if minAbs < lineStart {
			minAbs = lineStart
		}
		if maxAbs > lineEnd {
			maxAbs = lineEnd
		}
		if maxAbs <= minAbs {
			return "", false
		}
		return completeLineCandidate(text[lineStart:lineEnd], word,
			minAbs-lineStart, maxAbs-lineStart, rightmost, tried)
	}
	text := b.text()
	starts := b.ensureLineStarts()
	lineCount := len(starts)
	point := editClampPos(text, b.Point)
	lineIdx, _ := b.lineOfOffset(point)
	rows := core.Rows
	if rows < 1 {
		rows = 1
	}
	up := rows / 2
	down := rows - 1 - up
	visStart := lineIdx - up
	if visStart < 0 {
		visStart = 0
	}
	visEnd := lineIdx + down
	if visEnd >= lineCount {
		visEnd = lineCount - 1
	}
	// Phase 0: visible lines before point, nearest backwards.
	{
		lineStart := starts[lineIdx]
		lineEnd := len(text)
		if lineIdx+1 < lineCount {
			lineEnd = starts[lineIdx+1] - 1
		}
		if point > lineStart {
			maxAbs := point
			if maxAbs > lineEnd {
				maxAbs = lineEnd
			}
			if suffix, ok := scanLine(text, starts, lineIdx,
				lineStart, maxAbs, true); ok {
				return suffix, true
			}
		}
		for l := lineIdx - 1; l >= visStart && !stopped; l-- {
			if suffix, ok := scanLine(text, starts, l,
				0, len(text), true); ok {
				return suffix, true
			}
		}
	}
	// Phase 1: visible lines after point, nearest forwards.
	for l := lineIdx; l <= visEnd && !stopped; l++ {
		if l == lineIdx {
			lineEnd := len(text)
			if l+1 < lineCount {
				lineEnd = starts[l+1] - 1
			}
			if point < lineEnd {
				if suffix, ok := scanLine(text, starts, l,
					point, lineEnd, false); ok {
					return suffix, true
				}
			}
			continue
		}
		if suffix, ok := scanLine(text, starts, l, 0, len(text), false); ok {
			return suffix, true
		}
	}
	// Phase 2: rest of current buffer before the visible window, backwards.
	for l := visStart - 1; l >= 0 && !stopped; l-- {
		if suffix, ok := scanLine(text, starts, l, 0, len(text), true); ok {
			return suffix, true
		}
	}
	// Phase 3: rest of current buffer after the visible window, forwards.
	for l := visEnd + 1; l < lineCount && !stopped; l++ {
		if suffix, ok := scanLine(text, starts, l, 0, len(text), false); ok {
			return suffix, true
		}
	}
	// Phase 6: other open buffers in stable buffer order (ctags skipped).
	for _, ob := range core.Buffers {
		if stopped {
			break
		}
		if ob == nil || ob == b || len(ob.Text) > editMaxBytes {
			continue
		}
		ostarts := ob.ensureLineStarts()
		for l := 0; l < len(ostarts) && !stopped; l++ {
			if suffix, ok := scanLine(ob.Text, ostarts, l,
				0, len(ob.Text), false); ok {
				return suffix, true
			}
		}
	}
	return "", false
}

func completeCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text()) > editMaxBytes {
		failResult(res, "buffer too large for editing command")
		return false
	}
	replacing := false
	word := ""
	orig := 0
	prevLen := 0
	if core.CompleteActive {
		if completeStateValid(core, b) {
			replacing = true
			word = core.CompleteWord
			orig = core.CompleteOrig
			prevLen = core.CompleteSuffixLen
		} else {
			core.resetComplete()
		}
	}
	if !replacing {
		point := editClampPos(b.text(), b.Point)
		lineStart := lineStartPos(b, point)
		word = completeWordBefore(b.text(), point, lineStart)
		if word == "" {
			core.resetComplete()
			echoSet(core, "word empty", res)
			return true
		}
		orig = point
		prevLen = 0
		core.CompleteActive = true
		core.CompleteBuf = b
		core.CompleteWord = word
		core.CompleteOrig = orig
		core.CompleteSuffixLen = 0
		core.CompleteTries = nil
	}
	if len(core.CompleteTries) >= completeMaxTries {
		core.resetComplete()
		echoSet(core, "That's all", res)
		return true
	}
	tried := make(map[string]bool, len(core.CompleteTries))
	for _, t := range core.CompleteTries {
		tried[t] = true
	}
	suffix, ok := completeFindCandidate(core, b, word, tried)
	if !ok {
		core.resetComplete()
		echoSet(core, "That's all", res)
		return true
	}
	start := orig
	end := orig + prevLen
	if end > len(b.text()) || start > end {
		core.resetComplete()
		failResult(res, "event needs an open buffer")
		return false
	}
	if len(b.text())-(end-start)+len(suffix) > editMaxBytes {
		core.resetComplete()
		failResult(res, "buffer too large for editing command")
		return false
	}
	newPoint := orig + len(suffix)
	mapMark := func(off int) int {
		return mapOffsetReplace(off, start, end, len(suffix))
	}
	if !replaceRangeMappedCore(core, b, start, end, suffix, newPoint, mapMark, res) {
		core.resetComplete()
		return false
	}
	core.CompleteActive = true
	core.CompleteBuf = b
	core.CompleteWord = word
	core.CompleteOrig = orig
	core.CompleteSuffixLen = len(suffix)
	core.CompleteTries = append(core.CompleteTries, suffix)
	if core.Echo != "" {
		echoSet(core, "", res)
	}
	return true
}
