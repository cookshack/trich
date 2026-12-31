package logic

import (
	"strings"
)

/* ------------------------------------------------------------------------- */
/* Read-only point/mark navigation for shell/compile output spools            */

func (o *shellViewState) navReset(readOnlyShell bool) {
	if o == nil {
		return
	}
	o.roHasMark = false
	o.roMarkActive = false
	o.roMarkLine = 0
	o.roMarkCol = 0
	o.roPointLine = 0
	o.roPointCol = 0
	o.roFollowEnd = false
	if readOnlyShell {
		o.navMoveToEnd()
		o.roFollowEnd = true
	}
}

func (o *shellViewState) navLineCount() int {
	if o == nil {
		return 1
	}
	return o.lineCount()
}

func (o *shellViewState) navLineLen(line int) int {
	if o == nil {
		return 0
	}
	return len(o.lineAt(line))
}

func (o *shellViewState) navTextLen() int {
	if o == nil {
		return 0
	}
	if o.spool != nil {
		return int(o.spool.byteCount())
	}
	lines := o.linesCopy()
	if len(lines) <= 1 {
		if len(lines) == 1 {
			return len(lines[0])
		}
		return 0
	}
	n := 0
	for i, l := range lines {
		if i > 0 {
			n++
		}
		n += len(l)
	}
	return n
}

func (o *shellViewState) navFallbackStarts() []int {
	lines := o.linesCopy()
	starts := make([]int, len(lines))
	if len(starts) == 0 {
		return []int{0}
	}
	pos := 0
	for i, l := range lines {
		starts[i] = pos
		pos += len(l) + 1
	}
	return starts
}

func (o *shellViewState) navOffsetToLineCol(off int) (int, int) {
	if o == nil {
		return 0, 0
	}
	if o.spool != nil {
		return o.spool.offsetToLineCol(off)
	}
	lines := o.linesCopy()
	total := o.navTextLen()
	if len(lines) == 0 {
		return 0, 0
	}
	if off < 0 {
		off = 0
	}
	if off > total {
		off = total
	}
	starts := o.navFallbackStarts()
	lo, hi := 0, len(starts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if starts[mid] <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	line := lo
	col := off - starts[line]
	if col > len(lines[line]) {
		col = len(lines[line])
	}
	if col < 0 {
		col = 0
	}
	return line, col
}

func (o *shellViewState) navLineColOffset(line, col int) int {
	if o == nil {
		return 0
	}
	if o.spool != nil {
		return o.spool.lineColOffset(line, col)
	}
	lineCount := o.navLineCount()
	if line < 0 {
		return 0
	}
	if line >= lineCount {
		return o.navTextLen()
	}
	starts := o.navFallbackStarts()
	if line >= len(starts) {
		return o.navTextLen()
	}
	max := o.navLineLen(line)
	if col < 0 {
		col = 0
	}
	if col > max {
		col = max
	}
	return starts[line] + col
}

func (o *shellViewState) navClampPoint() {
	n := o.navLineCount()
	if n < 1 {
		n = 1
	}
	if o.roPointLine < 0 {
		o.roPointLine = 0
	}
	if o.roPointLine >= n {
		o.roPointLine = n - 1
	}
	maxCol := o.navLineLen(o.roPointLine)
	if o.roPointCol < 0 {
		o.roPointCol = 0
	}
	if o.roPointCol > maxCol {
		o.roPointCol = maxCol
	}
}

func (o *shellViewState) navPointAtEnd() bool {
	lineCount := o.navLineCount()
	if lineCount < 1 {
		lineCount = 1
	}
	return o.roPointLine == lineCount-1 &&
		o.roPointCol == o.navLineLen(lineCount-1)
}

func (o *shellViewState) navMoveToEnd() {
	lineCount := o.navLineCount()
	if lineCount < 1 {
		lineCount = 1
	}
	o.roPointLine = lineCount - 1
	o.roPointCol = o.navLineLen(lineCount - 1)
	o.roFollowEnd = true
}

func (o *shellViewState) navSetPoint(line, col int) {
	o.roPointLine = line
	o.roPointCol = col
	o.navClampPoint()
	o.roFollowEnd = o.navPointAtEnd()
}

func (o *shellViewState) navSetPointOffset(off int) {
	line, col := o.navOffsetToLineCol(off)
	o.navSetPoint(line, col)
}

func (o *shellViewState) navAfterOutputChange() {
	if o == nil {
		return
	}
	if o.roFollowEnd {
		o.navMoveToEnd()
		return
	}
	o.navClampPoint()
	if o.roHasMark {
		n := o.navLineCount()
		if o.roMarkLine < 0 {
			o.roMarkLine = 0
		}
		if o.roMarkLine >= n {
			o.roMarkLine = n - 1
		}
		max := o.navLineLen(o.roMarkLine)
		if o.roMarkCol > max {
			o.roMarkCol = max
		}
	}
}

func (o *shellViewState) navPointOffset() int {
	if o == nil {
		return 0
	}
	return o.navLineColOffset(o.roPointLine, o.roPointCol)
}

func (o *shellViewState) navMarkOffset() int {
	if o == nil {
		return 0
	}
	return o.navLineColOffset(o.roMarkLine, o.roMarkCol)
}

func (o *shellViewState) navPointStepCol() int {
	line := o.lineAt(o.roPointLine)
	pos := 0
	col := 0
	for pos < o.roPointCol && pos < len(line) {
		next := utf8CpNext(line, len(line), pos)
		if next <= pos {
			next = pos + 1
		}
		pos = next
		col++
	}
	return col
}

// navViewBuffer exposes the standard editable-ish buffer point/mark shape to
// the host without materializing full text (legacy lines[] still carries the
// transcript; window/range reads use the spool index).
func (o *shellViewState) navViewBuffer(name string) *viewBuffer {
	if o == nil {
		return nil
	}
	o.navClampPoint()
	vb := &viewBuffer{
		Name: name, Mode: "text", Modified: false,
		Point: o.navPointOffset(), MarkActive: o.roHasMark && o.roMarkActive,
	}
	if o.roHasMark {
		m := o.navMarkOffset()
		vb.Mark = &m
	}
	vb.omitText = true
	first := o.lineAt(0)
	if len(first) > viewWindowMaxLineBytes {
		cut := viewWindowMaxLineBytes
		for cut > 0 && !isUTF8Start(first[cut]) {
			cut--
		}
		first = first[:cut]
	}
	vb.FirstLine = first
	return vb
}

func isUTF8Start(b byte) bool { return b&0xc0 != 0x80 }

func (o *shellViewState) navPointLineColOffset() (int, int, int) {
	o.navClampPoint()
	return o.roPointLine, o.navPointStepCol(), o.navPointOffset()
}

func (o *shellViewState) navCharForward(line, col, count int) (int, int) {
	lineCount := o.navLineCount()
	for i := 0; i < count; i++ {
		l := o.lineAt(line)
		if col < len(l) {
			col = utf8NextPos(l, len(l), col)
			continue
		}
		if line+1 < lineCount {
			line++
			col = 0
			continue
		}
		col = len(l)
		break
	}
	return line, col
}

func (o *shellViewState) navCharBackward(line, col, count int) (int, int) {
	for i := 0; i < count; i++ {
		if col > 0 {
			col = utf8PrevPos(o.lineAt(line), col)
			continue
		}
		if line > 0 {
			line--
			col = o.navLineLen(line)
			continue
		}
		col = 0
		break
	}
	return line, col
}

func (o *shellViewState) navNextLine(line, col, count int) (int, int) {
	goal := col
	lineCount := o.navLineCount()
	for i := 0; i < count; i++ {
		if line+1 >= lineCount {
			col = o.navLineLen(line)
			break
		}
		line++
		l := o.navLineLen(line)
		if goal > l {
			col = l
		} else {
			col = goal
		}
	}
	return line, col
}

func (o *shellViewState) navPrevLine(line, col, count int) (int, int) {
	goal := col
	for i := 0; i < count; i++ {
		if line <= 0 {
			return 0, 0
		}
		line--
		l := o.navLineLen(line)
		if goal > l {
			col = l
		} else {
			col = goal
		}
	}
	return line, col
}

func (o *shellViewState) navWordForward(line, col, count int) (int, int) {
	lineCount := o.navLineCount()
	curLine, curCol := line, col
	for i := 0; i < count; i++ {
		moved := false
		for ln := curLine; ln < lineCount; ln++ {
			text := o.lineAt(ln)
			start := 0
			if ln == curLine {
				start = curCol
			}
			res := wordForwardPos(text, start)
			if res != start {
				curLine, curCol = ln, res
				moved = true
				break
			}
			if ln == curLine && curCol < len(text) && res == start {
				// remaining non-word run on this line; continue next line
			}
		}
		if !moved {
			return curLine, curCol
		}
	}
	return curLine, curCol
}

func (o *shellViewState) navWordBackward(line, col, count int) (int, int) {
	curLine, curCol := line, col
	for i := 0; i < count; i++ {
		moved := false
		for ln := curLine; ln >= 0; ln-- {
			text := o.lineAt(ln)
			start := len(text)
			if ln == curLine {
				start = curCol
			}
			res := wordBackwardPos(text, start)
			if res != start {
				curLine, curCol = ln, res
				moved = true
				break
			}
		}
		if !moved {
			return curLine, curCol
		}
	}
	return curLine, curCol
}

func (o *shellViewState) navTextRange(lo, hi int) string {
	if o == nil || hi <= lo {
		return ""
	}
	total := o.navTextLen()
	if lo < 0 {
		lo = 0
	}
	if hi > total {
		hi = total
	}
	if hi <= lo {
		return ""
	}
	if o.spool == nil {
		text := o.linesText()
		if hi > len(text) {
			hi = len(text)
		}
		if lo >= len(text) {
			return ""
		}
		return text[lo:hi]
	}
	var b strings.Builder
	b.Grow(hi - lo)
	line, col := o.navOffsetToLineCol(lo)
	endLine, endCol := o.navOffsetToLineCol(hi)
	for {
		lineText := o.lineAt(line)
		offsetStart := o.navLineColOffset(line, 0)
		lineEnd := offsetStart + len(lineText)
		if line == endLine && col >= endCol {
			break
		}
		partStart := col
		partEnd := len(lineText)
		if line == endLine && endCol < partEnd {
			partEnd = endCol
		}
		if partStart < partEnd && partEnd > 0 {
			if partStart < 0 {
				partStart = 0
			}
			if partStart < partEnd {
				b.WriteString(lineText[partStart:partEnd])
			}
		}
		if line == endLine {
			break
		}
		// Include the newline separator between lines when inside [lo, hi).
		if lineEnd < hi {
			b.WriteByte('\n')
		}
		line++
		if line > endLine {
			break
		}
		col = 0
	}
	out := b.String()
	if len(out) > hi-lo {
		out = out[:hi-lo]
	}
	return out
}

func normalizeOutputNavCount(u int) int {
	if u < 1 {
		return 1
	}
	if u > 1024 {
		return 1024
	}
	return u
}

func outputNavKeyCommand(seq string, u int) (string, int, bool) {
	count := normalizeOutputNavCount(u)
	switch seq {
	case "Left", "ArrowLeft", "C-b":
		return "backward char", count, true
	case "Right", "ArrowRight", "C-f":
		return "forward char", count, true
	case "Up", "ArrowUp", "C-p":
		return "previous line", count, true
	case "Down", "ArrowDown", "C-n":
		return "next line", count, true
	case "A-f":
		return "word forward", count, true
	case "A-b":
		return "word backward", count, true
	case "C-a":
		return "line start", 1, true
	case "C-e":
		return "line end", 1, true
	case "Home", "A-<":
		return "buffer start", 1, true
	case "End", "A->":
		return "buffer end", 1, true
	case "C-space", "C-@":
		return "mark-toggle", 1, true
	case "A-w":
		return "copy", 1, true
	case "C-x C-x":
		return "mark-exchange", 1, true
	}
	return "", 0, false
}

func (s *contextService) respondOutputNav(id any, audit *auditMeta, rec *serviceViewRec, extra map[string]any) {
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
	}
	for k, v := range extra {
		fields[k] = v
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handleOutputReadOnlyApply(req *JsonVal, id any, audit *auditMeta, ev SliceEvent, rec *serviceViewRec) {
	if !s.precondition(req, id, audit) {
		return
	}
	if rec == nil || rec.Output == nil {
		s.respondError(id, "view_not_found", "output view has no state", audit,
			map[string]any{"no_mutation": true})
		return
	}
	out := rec.Output
	if ev.Type == SLICE_EVENT_KEY {
		cmd, count, ok := outputNavKeyCommand(ev.S1, ev.U)
		if !ok {
			s.respondReadOnlyView(id, audit, rec, "apply")
			return
		}
		s.applyOutputNavCommand(id, audit, rec, cmd, count, nil)
		return
	}
	if ev.Type != SLICE_EVENT_COMMAND {
		s.respondReadOnlyView(id, audit, rec, "apply")
		return
	}
	cmd := ev.S1
	switch cmd {
	case "buffer end", "buffer start", "line end", "line start",
		"forward char", "backward char", "next line", "previous line",
		"word forward", "word backward":
		s.applyOutputNavCommand(id, audit, rec, cmd, 1, ev.Args)
		return
	case "set-point":
		if len(ev.Args) < 1 {
			s.respondReadOnlyView(id, audit, rec, "apply")
			return
		}
		val, ok, _ := parseStrtolExact(ev.Args[0])
		if !ok || val < 0 {
			s.respondError(id, "invalid_request", "set-point offset must be a non-negative integer", audit, nil)
			return
		}
		out.navSetPointOffset(int(val))
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "set-selection":
		if len(ev.Args) < 2 {
			s.respondError(id, "invalid_request", "set-selection needs anchor and point", audit, nil)
			return
		}
		anchor, okA, _ := parseStrtolExact(ev.Args[0])
		point, okP, _ := parseStrtolExact(ev.Args[1])
		if !okA || !okP || anchor < 0 || point < 0 {
			s.respondError(id, "invalid_request", "set-selection offsets must be non-negative integers", audit, nil)
			return
		}
		out.roMarkLine, out.roMarkCol = out.navOffsetToLineCol(int(anchor))
		out.roHasMark = true
		out.roMarkActive = true
		out.navSetPointOffset(int(point))
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "set-mark", "mark-set", "set mark":
		out.roMarkLine, out.roMarkCol = out.roPointLine, out.roPointCol
		out.roHasMark = true
		out.roMarkActive = true
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "unset-mark", "clear-mark", "mark-unset", "unset mark":
		out.roHasMark = false
		out.roMarkActive = false
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "mark-exchange", "exchange-mark", "mark exchange":
		if !out.roHasMark {
			s.respondOutputNav(id, audit, rec, map[string]any{"echo": "Set a mark first"})
			return
		}
		pl, pc := out.roPointLine, out.roPointCol
		ml, mc := out.roMarkLine, out.roMarkCol
		out.roPointLine, out.roPointCol = ml, mc
		out.roMarkLine, out.roMarkCol = pl, pc
		out.navClampPoint()
		out.roFollowEnd = out.navPointAtEnd()
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "activate-mark", "activate mark":
		if out.roHasMark {
			out.roMarkActive = true
		}
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "select all":
		out.roMarkLine, out.roMarkCol = 0, 0
		out.roHasMark = true
		out.roMarkActive = true
		out.navMoveToEnd()
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "mark-toggle":
		if out.roHasMark {
			out.roHasMark = false
			out.roMarkActive = false
		} else {
			out.roMarkLine, out.roMarkCol = out.roPointLine, out.roPointCol
			out.roHasMark = true
			out.roMarkActive = true
		}
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "copy", "copy-region":
		s.handleOutputReadOnlyCopy(id, audit, rec)
		return
	}
	s.respondReadOnlyView(id, audit, rec, "apply")
}

func (s *contextService) applyOutputNavCommand(id any, audit *auditMeta, rec *serviceViewRec, cmd string, count int, _ []string) {
	out := rec.Output
	if count < 1 {
		count = 1
	}
	switch cmd {
	case "mark-toggle":
		if out.roHasMark {
			out.roHasMark = false
			out.roMarkActive = false
		} else {
			out.roMarkLine, out.roMarkCol = out.roPointLine, out.roPointCol
			out.roHasMark = true
			out.roMarkActive = true
		}
		s.respondOutputNav(id, audit, rec, nil)
		return
	case "copy", "copy-region":
		s.handleOutputReadOnlyCopy(id, audit, rec)
		return
	case "mark-exchange":
		if !out.roHasMark {
			s.respondOutputNav(id, audit, rec, map[string]any{"echo": "Set a mark first"})
			return
		}
		pl, pc := out.roPointLine, out.roPointCol
		ml, mc := out.roMarkLine, out.roMarkCol
		out.roPointLine, out.roPointCol = ml, mc
		out.roMarkLine, out.roMarkCol = pl, pc
		out.navClampPoint()
		out.roFollowEnd = out.navPointAtEnd()
		s.respondOutputNav(id, audit, rec, nil)
		return
	}
	line, col := out.roPointLine, out.roPointCol
	switch cmd {
	case "buffer end":
		out.navMoveToEnd()
	case "buffer start":
		line, col = 0, 0
		out.navSetPoint(0, 0)
	case "line start":
		out.navSetPoint(line, 0)
	case "line end":
		out.navSetPoint(line, out.navLineLen(line))
	case "forward char":
		line, col = out.navCharForward(line, col, count)
		out.navSetPoint(line, col)
	case "backward char":
		line, col = out.navCharBackward(line, col, count)
		out.navSetPoint(line, col)
	case "next line":
		line, col = out.navNextLine(line, col, count)
		out.navSetPoint(line, col)
	case "previous line":
		line, col = out.navPrevLine(line, col, count)
		out.navSetPoint(line, col)
	case "word forward":
		line, col = out.navWordForward(line, col, count)
		out.navSetPoint(line, col)
	case "word backward":
		line, col = out.navWordBackward(line, col, count)
		out.navSetPoint(line, col)
	default:
		s.respondReadOnlyView(id, audit, rec, "apply")
		return
	}
	s.respondOutputNav(id, audit, rec, nil)
}

func (s *contextService) handleOutputReadOnlyCopy(id any, audit *auditMeta, rec *serviceViewRec) {
	out := rec.Output
	extra := map[string]any{
		"clipboard": map[string]any{"action": "copy", "text": "", "bytes": 0},
	}
	if !out.roHasMark {
		s.respondOutputNav(id, audit, rec, extra)
		return
	}
	po := out.navPointOffset()
	mo := out.navMarkOffset()
	lo, hi := mo, po
	if lo > hi {
		lo, hi = hi, lo
	}
	if hi-lo > sliceKillRingMaxEntryBytes {
		s.respondError(id, "event_failed", "region too large for kill ring", audit,
			map[string]any{"view_id": rec.ID, "no_mutation": true})
		return
	}
	text := out.navTextRange(lo, hi)
	if len(text) > sliceKillRingMaxEntryBytes {
		s.respondError(id, "event_failed", "region too large for kill ring", audit,
			map[string]any{"view_id": rec.ID, "no_mutation": true})
		return
	}
	if s.core != nil && len(text) > 0 {
		if !s.core.killRingAdd(text, false) {
			s.respondError(id, "event_failed", "region too large for kill ring", audit,
				map[string]any{"view_id": rec.ID, "no_mutation": true})
			return
		}
	}
	out.roMarkActive = false
	extra["clipboard"] = map[string]any{
		"action": "copy", "text": text, "bytes": len(text),
	}
	s.respondOutputNav(id, audit, rec, extra)
}
