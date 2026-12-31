package logic

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
)

/* ------------------------------------------------------------------------- */
/* Native buffer comparison (`compare` op; Bred js/compare.mjs equivalent)    */
/*                                                                            */
/* Two editable/text buffers are compared with a bounded Myers line diff and  */
/* rendered into a read-only service-owned `compare` view (unified two-file   */
/* patch, context 3).  Source buffers are never mutated (text/undo/modified); */
/* only navigation (point) on compare goto changes, matching Bred's           */
/* Pane.setBuf(lineNum).  Patch lines and hunk mapping are kept service-side  */
/* so windowed clients only receive bounded viewport windows.                 */

const (
	compareSurfaceName = "compare"

	compareContextLines     = 3
	compareMaxInputBytes    = 2 << 20
	compareMaxInputLines    = 20000
	compareMaxEditLength    = 4000
	compareMaxDiffLines     = 4000
	compareMaxDiffLineBytes = 512
	compareMaxOutputBytes   = 256 << 10
	compareMaxHunks         = 512
	compareMaxModes         = 4
	compareHeaderLineCap    = 160
	compareMessageIdentical = "Compare: buffers are identical"
	compareMessageNotText   = "Compare: not a text buffer"
	compareMessageNoChange  = "No change on this line"
	compareMessageTooLarge  = "Compare: diff is too large"
	compareActionOpen       = "open"
	compareActionGoto       = "goto"
)

var compareModes = []string{"patch", "view", "equal", "compare"}

type compareBufferRef struct {
	BufferID int    `json:"buffer_id"`
	ViewID   string `json:"view_id,omitempty"`
	Name     string `json:"name"`
}

type compareViewState struct {
	ABufferID  int
	BBufferID  int
	AViewID    string
	BViewID    string
	AName      string
	BName      string
	Lines      []string
	Kinds      []string
	HunkCount  int
	Truncated  bool
	ReadOnly   bool
	CurrentDir string
}

type compareJumpTarget struct {
	Side string
	Line int
	OK   bool
}

type diffComponent struct {
	count   int
	added   bool
	removed bool
	prev    *diffComponent
}

type diffPath struct {
	oldPos int
	last   *diffComponent
}

type diffBlock struct {
	added   bool
	removed bool
	lines   []string
}

type diffHunk struct {
	oldStart int
	oldLines int
	newStart int
	newLines int
	lines    []string
}

func compareSafeName(raw string) string {
	name := strings.ToValidUTF8(raw, "?")
	var b strings.Builder
	for _, r := range name {
		if r == '\t' || r == '\n' || r == '\r' || r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > compareHeaderLineCap {
		out = TruncBytes(out, compareHeaderLineCap-3) + "..."
	}
	return out
}

func compareTitle(nameA, nameB string) string {
	return "Compare: " + compareSafeName(nameA) + " \u2194 " + compareSafeName(nameB)
}

func compareViewText(rec *serviceViewRec, core *SliceCore) (text, name, dir string, ok bool) {
	if rec == nil {
		return "", "", "", false
	}
	switch rec.Kind {
	case viewKindEditable:
		var b *Buffer
		if core != nil {
			for _, cand := range core.Buffers {
				if cand != nil && cand.ID == rec.BufferID {
					b = cand
					break
				}
			}
		}
		if b == nil {
			return "", "", "", false
		}
		dir = ""
		if b.AbsPath != "" {
			abs := filepath.Clean(filepath.FromSlash(b.AbsPath))
			dir = filepath.ToSlash(filepath.Dir(abs))
		}
		if dir == "" && b.Cwd != "" {
			dir = b.Cwd
		}
		name = b.Name
		if name == "" {
			name = rec.Title
		}
		return b.text(), name, dir, true
	case viewKindOutput:
		if rec.Output == nil {
			return "", "", "", false
		}
		if !outputEditableSurface(rec) {
			text := rec.Output.linesText()
			if text == "" && rec.Output.lineCount() > 1 {
				text = strings.Repeat("\n", rec.Output.lineCount()-1)
			}
			return text, rec.Title, rec.Output.Cwd, true
		}
		b := rec.Output.syncBufFromLines()
		if b == nil {
			return "", "", "", false
		}
		return b.text(), rec.Title, rec.Output.Cwd, true
	}
	return "", "", "", false
}

func compareBufferFile(b *Buffer) (dir, base string, ok bool) {
	if b == nil || b.AbsPath == "" {
		return "", "", false
	}
	abs := filepath.Clean(filepath.FromSlash(b.AbsPath))
	base = filepath.Base(abs)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "", "", false
	}
	return filepath.ToSlash(filepath.Dir(abs)), base, true
}

func compareEditableBuffer(core *SliceCore, rec *serviceViewRec) *Buffer {
	if core == nil || rec == nil || rec.Kind != viewKindEditable {
		return nil
	}
	for _, b := range core.Buffers {
		if b != nil && b.ID == rec.BufferID {
			return b
		}
	}
	return nil
}

func compareHeaderNames(core *SliceCore, recA, recB *serviceViewRec, fallbackA, fallbackB string) (string, string) {
	nameA := fallbackA
	nameB := fallbackB
	dirA := ""
	if b := compareEditableBuffer(core, recA); b != nil {
		if d, base, ok := compareBufferFile(b); ok {
			dirA = d
			nameA = base
		} else if b.Name != "" {
			nameA = b.Name
		}
		if dirA == "" && b.Cwd != "" {
			dirA = b.Cwd
		}
	}
	if b := compareEditableBuffer(core, recB); b != nil {
		if d, base, ok := compareBufferFile(b); ok && dirA != "" && d == dirA {
			nameB = base
		} else if b.Name != "" {
			nameB = b.Name
		}
	}
	if nameA == "" {
		nameA = "a"
	}
	if nameB == "" {
		nameB = "b"
	}
	return nameA, nameB
}

func (s *contextService) resolveCompareSource(req *JsonVal, key string, fallbackFocused bool) (*serviceViewRec, string, string) {
	if s == nil || s.vm == nil {
		return nil, "event_failed", "compare requires a view manager"
	}
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		if !fallbackFocused {
			return nil, "invalid_request", "compare needs a second buffer (b)"
		}
		if rec := s.vm.byID[s.vm.focus]; rec != nil {
			return rec, "", ""
		}
		if p := s.vm.activePaneState(); p != nil && p.View != "" {
			if rec := s.vm.byID[p.View]; rec != nil {
				return rec, "", ""
			}
		}
		return nil, "view_not_found", "no focused view for compare"
	}
	if v.Kind == JSONNumber {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			return nil, "invalid_request", key + " must be a view id, buffer id, or buffer name"
		}
		rec := s.vm.byBufferID[int(n)]
		if rec == nil {
			return nil, "view_not_found", fmt.Sprintf("no open view for buffer %d", n)
		}
		return rec, "", ""
	}
	if v.Kind != JSONString {
		return nil, "invalid_request", key + " must be a view id, buffer id, or buffer name"
	}
	if rec := s.vm.byID[v.Str]; rec != nil {
		return rec, "", ""
	}
	if n, err := strconv.Atoi(v.Str); err == nil && n > 0 {
		if rec := s.vm.byBufferID[n]; rec != nil {
			return rec, "", ""
		}
	}
	for _, rec := range s.vm.views {
		if rec == nil || (rec.Kind != viewKindEditable && rec.Kind != viewKindOutput) {
			continue
		}
		_, name, _, ok := compareViewText(rec, s.core)
		if !ok {
			continue
		}
		if name == v.Str || rec.Title == v.Str || filepath.Base(filepath.FromSlash(name)) == v.Str {
			return rec, "", ""
		}
	}
	return nil, "view_not_found", "unknown compare buffer: " + TruncBytes(v.Str, 120)
}

// splitDiffTokens mirrors jsdiff lineDiff.tokenize (lines include their
// trailing \n or \r\n; a trailing newline does not create an empty token).
func splitDiffTokens(text string) ([]string, bool) {
	if text == "" {
		return nil, true
	}
	out := make([]string, 0, strings.Count(text, "\n")+1)
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '\n' {
			continue
		}
		out = append(out, text[start:i+1])
		start = i + 1
	}
	if start < len(text) {
		out = append(out, text[start:])
	}
	if len(out) > compareMaxInputLines {
		return nil, false
	}
	return out, true
}

func myersAddToPath(path *diffPath, added, removed bool, oldPosInc int) *diffPath {
	if path == nil {
		return nil
	}
	next := &diffPath{oldPos: path.oldPos + oldPosInc}
	if path.last != nil && path.last.added == added && path.last.removed == removed {
		next.last = &diffComponent{
			count: path.last.count + 1, added: added, removed: removed,
			prev: path.last.prev,
		}
		return next
	}
	next.last = &diffComponent{count: 1, added: added, removed: removed, prev: path.last}
	return next
}

func myersExtractCommon(base *diffPath, newTokens, oldTokens []string, diagonal int) int {
	oldPos := base.oldPos
	newPos := oldPos - diagonal
	common := 0
	for newPos+1 < len(newTokens) && oldPos+1 < len(oldTokens) &&
		oldTokens[oldPos+1] == newTokens[newPos+1] {
		newPos++
		oldPos++
		common++
	}
	if common > 0 {
		base.last = &diffComponent{
			count: common, added: false, removed: false, prev: base.last,
		}
	}
	base.oldPos = oldPos
	return newPos
}

func myersBuildBlocks(last *diffComponent, newTokens, oldTokens []string) []diffBlock {
	components := make([]*diffComponent, 0, 16)
	for c := last; c != nil; c = c.prev {
		components = append(components, c)
	}
	for i, j := 0, len(components)-1; i < j; i, j = i+1, j-1 {
		components[i], components[j] = components[j], components[i]
	}
	blocks := make([]diffBlock, 0, len(components))
	newPos, oldPos := 0, 0
	for _, c := range components {
		if c.added {
			lines := append([]string(nil), newTokens[newPos:newPos+c.count]...)
			blocks = append(blocks, diffBlock{added: true, lines: lines})
			newPos += c.count
		} else if c.removed {
			lines := append([]string(nil), oldTokens[oldPos:oldPos+c.count]...)
			blocks = append(blocks, diffBlock{removed: true, lines: lines})
			oldPos += c.count
		} else {
			lines := append([]string(nil), newTokens[newPos:newPos+c.count]...)
			blocks = append(blocks, diffBlock{lines: lines})
			newPos += c.count
			oldPos += c.count
		}
	}
	return blocks
}

// myersDiffBlocks is a direct port of jsdiff's Myers path selection/tie-break
// so unified patch hunks match Bred's Diff.createTwoFilesPatch output.
func myersDiffBlocks(oldTokens, newTokens []string) ([]diffBlock, bool) {
	best := map[int]*diffPath{0: {oldPos: -1}}
	newPos := myersExtractCommon(best[0], newTokens, oldTokens, 0)
	if best[0].oldPos+1 >= len(oldTokens) && newPos+1 >= len(newTokens) {
		return myersBuildBlocks(best[0].last, newTokens, oldTokens), true
	}
	minDiag := math.MinInt / 2
	maxDiag := math.MaxInt / 2
	maxEdit := len(oldTokens) + len(newTokens)
	if maxEdit > compareMaxEditLength {
		maxEdit = compareMaxEditLength
	}
	for editLength := 1; editLength <= maxEdit; editLength++ {
		lo := -editLength
		if minDiag > lo {
			lo = minDiag
		}
		hi := editLength
		if maxDiag < hi {
			hi = maxDiag
		}
		for diagonal := lo; diagonal <= hi; diagonal += 2 {
			removePath := best[diagonal-1]
			addPath := best[diagonal+1]
			if removePath != nil {
				delete(best, diagonal-1)
			}
			canAdd := false
			if addPath != nil {
				addPos := addPath.oldPos - diagonal
				canAdd = addPos >= 0 && addPos < len(newTokens)
			}
			canRemove := removePath != nil && removePath.oldPos+1 < len(oldTokens)
			if !canAdd && !canRemove {
				delete(best, diagonal)
				continue
			}
			var base *diffPath
			if !canRemove || (canAdd && removePath.oldPos < addPath.oldPos) {
				base = myersAddToPath(addPath, true, false, 0)
			} else {
				base = myersAddToPath(removePath, false, true, 1)
			}
			if base == nil {
				delete(best, diagonal)
				continue
			}
			newPos = myersExtractCommon(base, newTokens, oldTokens, diagonal)
			if base.oldPos+1 >= len(oldTokens) && newPos+1 >= len(newTokens) {
				return myersBuildBlocks(base.last, newTokens, oldTokens), true
			}
			best[diagonal] = base
			if base.oldPos+1 >= len(oldTokens) && diagonal-1 < maxDiag {
				maxDiag = diagonal - 1
			}
			if newPos+1 >= len(newTokens) && diagonal+1 > minDiag {
				minDiag = diagonal + 1
			}
		}
	}
	return nil, false
}

func compareSanitizeDiffLine(raw string) (string, bool) {
	line := strings.ToValidUTF8(raw, "\uFFFD")
	var b strings.Builder
	for _, r := range line {
		if r == '\t' {
			b.WriteRune('\t')
		} else if r < 0x20 || r == 0x7f {
			b.WriteRune('?')
		} else {
			b.WriteRune(r)
		}
	}
	line = b.String()
	if len(line) > compareMaxDiffLineBytes {
		return TruncBytes(line, compareMaxDiffLineBytes-3) + "...", true
	}
	return line, false
}

func compareBuildHunks(blocks []diffBlock) []diffHunk {
	// Append an empty sentinel block so the final context range closes exactly
	// like jsdiff structuredPatch's diffLinesResultToPatch.
	blocks = append(blocks, diffBlock{})
	ctx := compareContextLines
	hunks := make([]diffHunk, 0, 8)
	oldRangeStart, newRangeStart := 0, 0
	var curRange []string
	oldLine, newLine := 1, 1
	contextLines := func(lines []string) []string {
		out := make([]string, 0, len(lines))
		for _, l := range lines {
			out = append(out, " "+l)
		}
		return out
	}
	for i := 0; i < len(blocks); i++ {
		cur := blocks[i]
		lines := cur.lines
		if cur.added || cur.removed {
			if oldRangeStart == 0 {
				oldRangeStart = oldLine
				newRangeStart = newLine
				if i > 0 {
					prev := blocks[i-1].lines
					start := len(prev) - ctx
					if start < 0 {
						start = 0
					}
					curRange = contextLines(prev[start:])
					oldRangeStart -= len(curRange)
					newRangeStart -= len(curRange)
				} else {
					curRange = nil
				}
			}
			prefix := "+"
			if cur.removed {
				prefix = "-"
			}
			for _, l := range lines {
				curRange = append(curRange, prefix+l)
			}
			if cur.added {
				newLine += len(lines)
			} else {
				oldLine += len(lines)
			}
		} else {
			if oldRangeStart != 0 {
				if len(lines) <= ctx*2 && i < len(blocks)-2 {
					curRange = append(curRange, contextLines(lines)...)
				} else {
					contextSize := len(lines)
					if contextSize > ctx {
						contextSize = ctx
					}
					curRange = append(curRange, contextLines(lines[:contextSize])...)
					hunks = append(hunks, diffHunk{
						oldStart: oldRangeStart,
						oldLines: oldLine - oldRangeStart + contextSize,
						newStart: newRangeStart,
						newLines: newLine - newRangeStart + contextSize,
						lines:    curRange,
					})
					oldRangeStart = 0
					newRangeStart = 0
					curRange = nil
				}
			}
			oldLine += len(lines)
			newLine += len(lines)
		}
	}
	return hunks
}

func compareFormatPatch(nameA, nameB string, hunks []diffHunk) []string {
	lines := make([]string, 0, 16)
	if nameA == nameB {
		lines = append(lines, "Index: "+nameA)
	}
	lines = append(lines, "===================================================================")
	// Bred passes '' headers (defined), so jsdiff formatPatch appends a tab.
	lines = append(lines, "--- "+nameA+"\t")
	lines = append(lines, "+++ "+nameB+"\t")
	for _, h := range hunks {
		oldStart, newStart := h.oldStart, h.newStart
		if h.oldLines == 0 {
			oldStart--
		}
		if h.newLines == 0 {
			newStart--
		}
		lines = append(lines, fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, h.oldLines, newStart, h.newLines))
		for _, raw := range h.lines {
			if strings.HasSuffix(raw, "\n") {
				lines = append(lines, raw[:len(raw)-1])
			} else {
				lines = append(lines, raw)
				lines = append(lines, "\\ No newline at end of file")
			}
		}
	}
	return lines
}

// compareUnifiedPatch returns sanitized display lines + line kinds + hunk
// count for the two texts. ok=false means input/diff exceeded bounds.
func compareUnifiedPatch(nameA, nameB, textA, textB string) (lines, kinds []string, hunkCount int, truncated bool, ok bool) {
	if len(textA) > compareMaxInputBytes || len(textB) > compareMaxInputBytes {
		return nil, nil, 0, false, false
	}
	oldTokens, okA := splitDiffTokens(textA)
	newTokens, okB := splitDiffTokens(textB)
	if !okA || !okB {
		return nil, nil, 0, false, false
	}
	blocks, okDiff := myersDiffBlocks(oldTokens, newTokens)
	if !okDiff {
		return nil, nil, 0, false, false
	}
	hunks := compareBuildHunks(blocks)
	if len(hunks) > compareMaxHunks {
		return nil, nil, 0, false, false
	}
	rawLines := compareFormatPatch(nameA, nameB, hunks)

	// Sanitize display lines (strip a trailing \n left from CRLF hunk lines
	// is unnecessary; raw hunk lines may carry a trailing \r from CRLF).
	clean := make([]string, 0, len(rawLines))
	cleanKinds := make([]string, 0, len(rawLines))
	inHunk := false
	totalBytes := 0
	widthTrunc := false
	trunc := false
	lineLimit := compareMaxDiffLines
	for _, raw := range rawLines {
		raw = strings.TrimSuffix(raw, "\r")
		line, wtrunc := compareSanitizeDiffLine(raw)
		if wtrunc {
			widthTrunc = true
		}
		if len(clean) >= lineLimit {
			trunc = true
			break
		}
		sep := 0
		if len(clean) > 0 {
			sep = 1
		}
		if totalBytes+sep+len(line) > compareMaxOutputBytes {
			trunc = true
			break
		}
		kind := vcLineKind(line, inHunk)
		if kind == "hunk" {
			inHunk = true
		}
		clean = append(clean, line)
		cleanKinds = append(cleanKinds, kind)
		totalBytes += sep + len(line)
	}
	if widthTrunc {
		trunc = true
	}
	if trunc {
		marker := "... (diff truncated)"
		if len(clean) >= lineLimit || totalBytes+1+len(marker) > compareMaxOutputBytes {
			if len(clean) > 0 {
				clean[len(clean)-1] = marker
				cleanKinds[len(cleanKinds)-1] = "truncated"
			}
		} else {
			clean = append(clean, marker)
			cleanKinds = append(cleanKinds, "truncated")
		}
	}
	count := 0
	for _, k := range cleanKinds {
		if k == "hunk" {
			count++
		}
	}
	return clean, cleanKinds, count, trunc, true
}

// compareLineTarget maps one 0-based compare patch row to its source side/line
// using the nearest preceding unified hunk header (Bred linesAt semantics).
func compareLineTarget(lines []string, row int) compareJumpTarget {
	if row < 0 || row >= len(lines) {
		return compareJumpTarget{}
	}
	hunk := row
	for hunk >= 0 && !strings.HasPrefix(lines[hunk], "@@") {
		hunk--
	}
	if hunk < 0 {
		return compareJumpTarget{}
	}
	m := vcHunkRe.FindStringSubmatch(lines[hunk])
	if m == nil {
		return compareJumpTarget{}
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[3])
	for r := hunk + 1; r < row; r++ {
		line := lines[r]
		if strings.HasPrefix(line, "-") {
			a++
		} else if strings.HasPrefix(line, "+") {
			b++
		} else if strings.HasPrefix(line, " ") {
			a++
			b++
		}
	}
	if strings.HasPrefix(lines[row], "-") {
		return compareJumpTarget{Side: "a", Line: a, OK: true}
	}
	return compareJumpTarget{Side: "b", Line: b, OK: true}
}

func (st *compareViewState) surfacePayload() map[string]any {
	if st == nil {
		return nil
	}
	return map[string]any{
		"read_only":  true,
		"modes":      append([]string(nil), compareModes...),
		"line_count": len(st.Lines),
		"hunk_count": st.HunkCount,
		"truncated":  st.Truncated,
		"line_kinds": append([]string(nil), st.Kinds...),
		"a":          compareBufferRef{BufferID: st.ABufferID, ViewID: st.AViewID, Name: st.AName},
		"b":          compareBufferRef{BufferID: st.BBufferID, ViewID: st.BViewID, Name: st.BName},
	}
}

func (st *compareViewState) payload(action string, identical, changed bool, message, side string, targetLine int, other bool, targetView, targetBuffer string) map[string]any {
	out := map[string]any{
		"action":     action,
		"identical":  identical,
		"changed":    changed,
		"message":    message,
		"read_only":  true,
		"modes":      append([]string(nil), compareModes...),
		"line_count": len(st.Lines),
		"hunk_count": st.HunkCount,
		"truncated":  st.Truncated,
		"line_kinds": append([]string(nil), st.Kinds...),
		"a":          compareBufferRef{BufferID: st.ABufferID, ViewID: st.AViewID, Name: st.AName},
		"b":          compareBufferRef{BufferID: st.BBufferID, ViewID: st.BViewID, Name: st.BName},
	}
	if action == compareActionGoto {
		out["side"] = side
		out["line"] = targetLine
		out["other"] = other
		out["target_view"] = targetView
		out["target_buffer"] = targetBuffer
	}
	return out
}

func (s *contextService) compareRespondIdentical(id any, audit *auditMeta, recA, recB *serviceViewRec, nameA, nameB string, extra map[string]any) {
	snap := s.makeSnapshot(audit)
	comp := &compareViewState{
		ABufferID: recA.BufferID, BBufferID: recB.BufferID,
		AViewID: recA.ID, BViewID: recB.ID, AName: nameA, BName: nameB,
		ReadOnly: true,
	}
	stPayload := comp.payload(compareActionOpen, true, false, compareMessageIdentical, "", 0, false, "", "")
	fields := map[string]any{
		"ok":          true,
		"action":      compareActionOpen,
		"identical":   true,
		"changed":     false,
		"no_mutation": true,
		"message":     compareMessageIdentical,
		"view":        s.snapView(&snap),
		"compare":     stPayload,
		"a":           map[string]any{"buffer_id": recA.BufferID, "view_id": recA.ID, "name": nameA},
		"b":           map[string]any{"buffer_id": recB.BufferID, "view_id": recB.ID, "name": nameB},
		"modes":       append([]string(nil), compareModes...),
	}
	for k, v := range extra {
		fields[k] = v
	}
	s.respond(id, fields, audit)
}

func (s *contextService) handleCompareOpen(req *JsonVal, id any, audit *auditMeta) {
	recA, code, msg := s.resolveCompareSource(req, "a", true)
	if recA == nil {
		s.respondError(id, code, msg, audit, map[string]any{"op": "compare", "action": compareActionOpen, "no_mutation": true})
		return
	}
	recB, code, msg := s.resolveCompareSource(req, "b", false)
	if recB == nil {
		s.respondError(id, code, msg, audit, map[string]any{"op": "compare", "action": compareActionOpen, "no_mutation": true})
		return
	}
	textA, rawA, dirA, okA := compareViewText(recA, s.core)
	textB, rawB, _, okB := compareViewText(recB, s.core)
	if !okA || !okB || recA.Kind == viewKindCompare || recB.Kind == viewKindCompare {
		bad := recA
		if okA && recA.Kind != viewKindCompare {
			bad = recB
		}
		code := "not_text_buffer"
		fields := map[string]any{
			"op": "compare", "action": compareActionOpen, "no_mutation": true,
			"message": compareMessageNotText,
		}
		if bad != nil {
			fields["view_id"] = bad.ID
			fields["kind"] = bad.Kind
		}
		s.respondError(id, code, compareMessageNotText, audit, fields)
		return
	}
	nameA, nameB := compareHeaderNames(s.core, recA, recB, rawA, rawB)
	if recA.Kind == viewKindOutput && recA.Output != nil && dirA == "" {
		dirA = recA.Output.Cwd
	}
	if textA == textB {
		s.compareRespondIdentical(id, audit, recA, recB, nameA, nameB, nil)
		return
	}
	lines, kinds, hunkCount, truncated, ok := compareUnifiedPatch(nameA, nameB, textA, textB)
	if !ok {
		s.respondError(id, "diff_too_large", compareMessageTooLarge, audit, map[string]any{
			"op": "compare", "action": compareActionOpen, "no_mutation": true,
		})
		return
	}
	if len(lines) == 0 {
		// Defensive: no hunk lines despite differing text -> identical report.
		s.compareRespondIdentical(id, audit, recA, recB, nameA, nameB, nil)
		return
	}
	st := &compareViewState{
		ABufferID: recA.BufferID, BBufferID: recB.BufferID,
		AViewID: recA.ID, BViewID: recB.ID,
		AName: nameA, BName: nameB,
		Lines: lines, Kinds: kinds, HunkCount: hunkCount,
		Truncated: truncated, ReadOnly: true,
		CurrentDir: dirA,
	}
	title := compareTitle(nameA, nameB)
	rec := s.vm.newView(viewKindCompare, compareSurfaceName, title)
	rec.Compare = st
	rec.currentDir = dirA
	if !s.vm.openViewCurrent(s.core, rec.ID, true) {
		s.vm.ringRemove(rec.ID)
		delete(s.vm.byID, rec.ID)
		kept := s.vm.views[:0]
		for _, v := range s.vm.views {
			if v != nil && v.ID != rec.ID {
				kept = append(kept, v)
			}
		}
		s.vm.views = kept
		s.respondError(id, "event_failed", "cannot place compare view", audit, map[string]any{
			"op": "compare", "action": compareActionOpen, "no_mutation": true,
		})
		return
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	payload := st.payload(compareActionOpen, false, true, "", "", 0, false, "", "")
	fields := map[string]any{
		"ok":         true,
		"action":     compareActionOpen,
		"identical":  false,
		"changed":    true,
		"view":       s.snapView(&snap),
		"view_id":    rec.ID,
		"kind":       viewKindCompare,
		"surface":    compareSurfaceName,
		"title":      title,
		"modes":      append([]string(nil), compareModes...),
		"line_count": len(lines),
		"hunk_count": hunkCount,
		"truncated":  truncated,
		"compare":    payload,
		"a":          map[string]any{"buffer_id": st.ABufferID, "view_id": st.AViewID, "name": st.AName},
		"b":          map[string]any{"buffer_id": st.BBufferID, "view_id": st.BViewID, "name": st.BName},
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func compareClampLine(line, lineCount int) int {
	if line < 1 {
		line = 1
	}
	if lineCount < 1 {
		lineCount = 1
	}
	if line > lineCount {
		line = lineCount
	}
	return line
}

func compareSetViewPointLine(rec *serviceViewRec, line int) (int, bool) {
	if rec == nil {
		return 0, false
	}
	switch rec.Kind {
	case viewKindEditable:
		// Caller passes core via closure in compareSetTargetPointLine.
		return 0, false
	case viewKindOutput:
		if rec.Output == nil || !rec.Output.Interactive {
			return 0, false
		}
		b := rec.Output.syncBufFromLines()
		if b == nil {
			return 0, false
		}
		line = compareClampLine(line, b.lineCount())
		b.Point = lineColToOffset(b.text(), line, 1)
		b.invalidatePointCache()
		rec.Output.buf = b
		return line, true
	}
	return 0, false
}

func (s *contextService) compareSetTargetPointLine(rec *serviceViewRec, line int) (int, bool) {
	if rec == nil {
		return 0, false
	}
	if rec.Kind == viewKindEditable {
		b := compareEditableBuffer(s.core, rec)
		if b == nil {
			return 0, false
		}
		line = compareClampLine(line, b.lineCount())
		b.Point = lineColToOffset(b.text(), line, 1)
		b.invalidatePointCache()
		if s.core != nil {
			for i, cand := range s.core.Buffers {
				if cand != nil && cand.ID == b.ID {
					s.core.Current = i
					break
				}
			}
		}
		return line, true
	}
	return compareSetViewPointLine(rec, line)
}

func (s *contextService) compareRevealLine(p *paneState, line int) {
	if s == nil || s.vm == nil || p == nil {
		return
	}
	if line < 1 {
		line = 1
	}
	_, viewports, _ := s.vm.buildLayout(s.core)
	rows := 1
	if vp := viewports[p.ID]; vp != nil {
		if vp.ContentRows > 0 {
			rows = vp.ContentRows
		} else if vp.Rows > 1 {
			rows = vp.Rows - 1
		} else {
			rows = vp.Rows
		}
	}
	if rows < 1 {
		rows = 1
	}
	target := line - 1
	if target < p.ScrollY {
		p.ScrollY = target
	} else if target >= p.ScrollY+rows {
		p.ScrollY = target - rows + 1
	}
	if p.ScrollY < 0 {
		p.ScrollY = 0
	}
}

func (s *contextService) handleCompareGoto(req *JsonVal, id any, audit *auditMeta) {
	var rec *serviceViewRec
	if jsonFieldPresent(req, "view") {
		v := jsonGet(req, "view")
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "view must be a string", audit, map[string]any{"op": "compare", "action": compareActionGoto, "no_mutation": true})
			return
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			s.respondError(id, "view_not_found", "unknown view: "+TruncBytes(v.Str, 120), audit, map[string]any{"op": "compare", "action": compareActionGoto, "no_mutation": true})
			return
		}
		if rec.Kind != viewKindCompare || rec.Compare == nil {
			s.respondError(id, "not_compare_view", "view "+rec.ID+" is not a compare view", audit, map[string]any{
				"op": "compare", "action": compareActionGoto, "view_id": rec.ID,
				"kind": rec.Kind, "no_mutation": true,
			})
			return
		}
	} else if s.vm.focus != "" && s.vm.byID[s.vm.focus] != nil && s.vm.byID[s.vm.focus].Kind == viewKindCompare && s.vm.byID[s.vm.focus].Compare != nil {
		rec = s.vm.byID[s.vm.focus]
	} else if p := s.vm.activePaneState(); p != nil && p.View != "" && s.vm.byID[p.View] != nil && s.vm.byID[p.View].Kind == viewKindCompare && s.vm.byID[p.View].Compare != nil {
		rec = s.vm.byID[p.View]
	}
	if rec == nil {
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "action": compareActionGoto, "changed": false,
			"message": compareMessageNoChange, "no_mutation": true,
			"view": s.snapView(&snap),
		}
		s.respond(id, fields, audit)
		return
	}
	st := rec.Compare
	line := 0
	if v := jsonGet(req, "line"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > viewPointMaxCounter {
			s.respondError(id, "invalid_request", "line must be a non-negative integer", audit, map[string]any{"op": "compare", "action": compareActionGoto, "no_mutation": true})
			return
		}
		line = int(n)
	}
	other := false
	if v := jsonGet(req, "other"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "other must be a boolean", audit, map[string]any{"op": "compare", "action": compareActionGoto, "no_mutation": true})
			return
		}
		other = v.Boolean
	}
	noChange := func(reason string) {
		snap := s.makeSnapshot(audit)
		payload := st.payload(compareActionGoto, false, false, compareMessageNoChange, "", 0, other, "", "")
		fields := map[string]any{
			"ok": true, "action": compareActionGoto, "changed": false,
			"message": compareMessageNoChange, "reason": reason, "no_mutation": true,
			"view": s.snapView(&snap), "view_id": rec.ID, "compare": payload,
		}
		s.respond(id, fields, audit)
	}
	if line >= len(st.Lines) {
		noChange("no_change")
		return
	}
	target := compareLineTarget(st.Lines, line)
	if !target.OK || target.Line < 1 {
		noChange("no_hunk")
		return
	}
	var srcRec *serviceViewRec
	if target.Side == "a" {
		if rec := s.vm.byBufferID[st.ABufferID]; rec != nil && (rec.Kind == viewKindEditable || rec.Kind == viewKindOutput) {
			srcRec = rec
		} else if rec := s.vm.byID[st.AViewID]; rec != nil && (rec.Kind == viewKindEditable || rec.Kind == viewKindOutput) {
			srcRec = rec
		}
	} else {
		if rec := s.vm.byBufferID[st.BBufferID]; rec != nil && (rec.Kind == viewKindEditable || rec.Kind == viewKindOutput) {
			srcRec = rec
		} else if rec := s.vm.byID[st.BViewID]; rec != nil && (rec.Kind == viewKindEditable || rec.Kind == viewKindOutput) {
			srcRec = rec
		}
	}
	if srcRec == nil {
		s.respondError(id, "view_not_found", "compare source buffer is no longer open", audit, map[string]any{
			"op": "compare", "action": compareActionGoto, "view_id": rec.ID,
			"side": target.Side, "line": target.Line, "no_mutation": true,
		})
		return
	}
	actualLine, okPoint := s.compareSetTargetPointLine(srcRec, target.Line)
	if !okPoint {
		s.respondError(id, "event_failed", "compare source buffer cannot position point", audit, map[string]any{
			"op": "compare", "action": compareActionGoto, "view_id": rec.ID,
			"side": target.Side, "line": target.Line, "no_mutation": true,
		})
		return
	}
	active := s.vm.activePaneState()
	if active == nil {
		s.respondError(id, "event_failed", "no active pane", audit, map[string]any{"op": "compare", "action": compareActionGoto, "no_mutation": true})
		return
	}
	var pane *paneState
	if other {
		panes := s.vm.allPanes()
		if len(panes) > 1 {
			idx := 0
			for i, p := range panes {
				if p != nil && p.ID == active.ID {
					idx = i
					break
				}
			}
			pane = panes[(idx+1)%len(panes)]
			if !s.vm.activateView(s.core, pane, srcRec.ID, true) {
				pane = nil
			}
		} else {
			var ok bool
			pane, ok = s.vm.splitPane(active.ID, "horizontal", srcRec.ID, s.core)
			if !ok {
				pane = nil
			}
		}
	} else {
		if s.vm.activateView(s.core, active, srcRec.ID, true) {
			pane = active
		}
	}
	if pane == nil {
		s.respondError(id, "event_failed", "cannot open compare source pane", audit, map[string]any{
			"op": "compare", "action": compareActionGoto, "no_mutation": true,
		})
		return
	}
	s.compareRevealLine(pane, actualLine)
	_, srcName, _, _ := compareViewText(srcRec, s.core)
	s.cleanupUnreferencedProcessesViews()
	s.seq++
	snap := s.makeSnapshot(audit)
	payload := st.payload(compareActionGoto, false, true, "", target.Side, actualLine, other, srcRec.ID, srcName)
	fields := map[string]any{
		"ok":            true,
		"action":        compareActionGoto,
		"changed":       true,
		"message":       "",
		"side":          target.Side,
		"line":          actualLine,
		"other":         other,
		"target_view":   srcRec.ID,
		"target_buffer": TruncBytes(srcName, 200),
		"pane":          pane.ID,
		"focus":         s.vm.focus,
		"pane_count":    len(s.vm.allPanes()),
		"view":          s.snapView(&snap),
		"compare":       payload,
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handleCompare(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := compareActionOpen
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, map[string]any{"op": "compare", "no_mutation": true})
		return
	} else if v != nil {
		action = *v
	}
	switch action {
	case compareActionOpen:
		s.handleCompareOpen(req, id, audit)
	case compareActionGoto:
		s.handleCompareGoto(req, id, audit)
	default:
		s.respondError(id, "invalid_request",
			"unknown compare action: "+TruncBytes(action, 40)+" (supported: open, goto)",
			audit, map[string]any{"op": "compare", "no_mutation": true})
	}
}

// compareStateFromBuffers rebuilds runtime compare state for restore using
// restored buffer names (diff text is never persisted in restore files).
func compareStateFromBuffers(nameA, nameB string, bufA, bufB *Buffer) (*compareViewState, bool) {
	if bufA == nil || bufB == nil {
		return nil, false
	}
	dirA := ""
	if d, base, ok := compareBufferFile(bufA); ok {
		dirA = d
		nameA = base
	} else if bufA.Name != "" {
		nameA = bufA.Name
	}
	if d, base, ok := compareBufferFile(bufB); ok && dirA != "" && d == dirA {
		nameB = base
	} else if bufB.Name != "" {
		nameB = bufB.Name
	}
	textA, textB := bufA.Text, bufB.Text
	if textA == textB {
		return &compareViewState{
			ABufferID: bufA.ID, BBufferID: bufB.ID,
			AViewID: "", BViewID: "",
			AName: nameA, BName: nameB,
			Lines: []string{}, Kinds: []string{},
			ReadOnly: true, CurrentDir: dirA,
		}, true
	}
	lines, kinds, hunks, truncated, ok := compareUnifiedPatch(nameA, nameB, textA, textB)
	if !ok {
		return nil, false
	}
	return &compareViewState{
		ABufferID: bufA.ID, BBufferID: bufB.ID,
		AName: nameA, BName: nameB,
		Lines: lines, Kinds: kinds, HunkCount: hunks,
		Truncated: truncated, ReadOnly: true, CurrentDir: dirA,
	}, true
}
