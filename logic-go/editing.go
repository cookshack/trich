package logic

/* Editable region, kill-ring, and clipboard helpers.
 *
 * The persistent mark (HasMark/Mark) is the single Trich-style region anchor
 * stored on Buffer so the canonical v0 state contract is unchanged;
 * MarkActive is transient runtime selection visibility (not persisted in
 * state/restore) and A-w clears it while keeping the mark available for later
 * copy/cut/exchange. Kill-ring entries are bounded by count, per-entry bytes,
 * and total bytes; clipboard text exposed in service responses is the newest
 * ring entry, and the host never logs its contents. */

const (
	sliceKillRingMaxEntries    = 32
	sliceKillRingMaxEntryBytes = 256 * 1024
	sliceKillRingMaxBytes      = 2 * 1024 * 1024
)

func (core *SliceCore) resetEditChain() {
	core.LastKillLine = false
	core.LastYank = false
	core.resetComplete()
}

func (core *SliceCore) resetEditChainPreserve(keepKillLine, keepYank bool) {
	if !keepKillLine {
		core.LastKillLine = false
	}
	if !keepYank {
		core.LastYank = false
	}
}

func isKillLineCommand(cmd string) bool {
	switch cmd {
	case "cut-line", "cut line", "kill-line", "kill line":
		return true
	}
	return false
}

func isYankRollCommand(cmd string) bool {
	switch cmd {
	case "yank-roll", "paste-roll", "yank roll", "paste roll":
		return true
	}
	return false
}

func (core *SliceCore) killRingTrimLocked() {
	for len(core.KillRing) > sliceKillRingMaxEntries {
		drop := len(core.KillRing) - 1
		core.KillRingBytes -= len(core.KillRing[drop])
		core.KillRing[drop] = ""
		core.KillRing = core.KillRing[:drop]
	}
	for core.KillRingBytes > sliceKillRingMaxBytes && len(core.KillRing) > 1 {
		drop := len(core.KillRing) - 1
		core.KillRingBytes -= len(core.KillRing[drop])
		core.KillRing[drop] = ""
		core.KillRing = core.KillRing[:drop]
	}
	if core.KillRingBytes < 0 {
		core.KillRingBytes = 0
	}
}

func (core *SliceCore) killRingAdd(text string, coalesce bool) bool {
	if len(text) == 0 {
		return true
	}
	if len(text) > sliceKillRingMaxEntryBytes {
		return false
	}
	if coalesce && core.LastKillLine && len(core.KillRing) > 0 {
		joined := core.KillRing[0] + text
		if len(joined) > sliceKillRingMaxEntryBytes {
			return false
		}
		core.KillRingBytes += len(text)
		core.KillRing[0] = joined
		core.killRingTrimLocked()
		return true
	}
	next := make([]string, 0, len(core.KillRing)+1)
	next = append(next, text)
	next = append(next, core.KillRing...)
	core.KillRing = next
	core.KillRingBytes += len(text)
	core.killRingTrimLocked()
	return true
}

func (core *SliceCore) killRingHead() string {
	if len(core.KillRing) == 0 {
		return ""
	}
	return core.KillRing[0]
}

func (core *SliceCore) killRingRoll() string {
	if len(core.KillRing) == 0 {
		return ""
	}
	if len(core.KillRing) == 1 {
		return core.KillRing[0]
	}
	first := core.KillRing[0]
	copy(core.KillRing, core.KillRing[1:])
	core.KillRing[len(core.KillRing)-1] = first
	return core.KillRing[0]
}

func markRegion(b *Buffer) (int, int, bool) {
	if b == nil || !b.HasMark {
		return 0, 0, false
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
	if hi < lo {
		hi = lo
	}
	return lo, hi, true
}

func markDiffKey(b *Buffer) string {
	return "buffer." + b.Name + ".mark"
}

func setMarkStateCore(core *SliceCore, b *Buffer, has bool, mark int, res *SliceResult) {
	oldHas := b.HasMark
	oldMark := b.Mark
	if oldHas == has && (!has || oldMark == mark) {
		if !has {
			b.MarkActive = false
		}
		return
	}
	b.HasMark = has
	if has {
		b.Mark = mark
		oldv := valAtom("nil")
		if oldHas {
			oldv = valInt(oldMark)
		}
		resultDiff(res, markDiffKey(b), oldv, valInt(mark))
	} else {
		b.Mark = 0
		b.MarkActive = false
		resultDiff(res, markDiffKey(b), valInt(oldMark), valAtom("nil"))
	}
}

func clearMarkCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	if !b.HasMark {
		b.MarkActive = false
		return false
	}
	oldMark := b.Mark
	name := b.Name
	setMarkStateCore(core, b, false, 0, res)
	e := addEffect(res, "unset-mark")
	if e != nil {
		effectArg(e, valString(name))
		effectArg(e, valInt(oldMark))
	}
	return true
}

func toggleMarkCore(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil {
		return
	}
	if b.HasMark {
		setCommand(res, "unset-mark")
		clearMarkCore(core, res)
		return
	}
	setCommand(res, "set-mark")
	setMarkCore(core, res)
}

// popMarkCore mirrors Bred C-u C-space `mark set` pop: with one mark slot it
// returns point to the saved mark and clears it. Without a mark it reports the
// same safe message and leaves the buffer untouched.
func popMarkCore(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil {
		return
	}
	if !b.HasMark {
		setCommand(res, "set-mark")
		echoSet(core, "Set a mark first", res)
		return
	}
	target := b.Mark
	if target < 0 {
		target = 0
	}
	if target > len(b.text()) {
		target = len(b.text())
	}
	setCommand(res, "unset-mark")
	oldPoint := b.Point
	clearMarkCore(core, res)
	b.Point = target
	addMoveEffect(res, b, oldPoint, target)
}

func markExchangeCore(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil {
		return
	}
	setCommand(res, "mark-exchange")
	if !b.HasMark {
		echoSet(core, "Set a mark first", res)
		return
	}
	oldPoint := b.Point
	oldMark := b.Mark
	b.Point = oldMark
	b.Mark = oldPoint
	e := addEffect(res, "exchange-mark")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(oldPoint))
		effectArg(e, valInt(oldMark))
	}
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldPoint), valInt(b.Point))
	resultDiff(res, markDiffKey(b), valInt(oldMark), valInt(b.Mark))
}

func copyRegionCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	res.ClipboardAction = "copy"
	res.Clipboard = ""
	if !b.HasMark {
		echoSet(core, "Set a mark first", res)
		return true
	}
	lo, hi, _ := markRegion(b)
	text := b.text()[lo:hi]
	if len(text) > sliceKillRingMaxEntryBytes {
		failResult(res, "region too large for kill ring")
		return false
	}
	if len(text) > 0 && !core.killRingAdd(text, false) {
		failResult(res, "region too large for kill ring")
		return false
	}
	// Trich clearSelection: A-w copies mark..point without editing text or
	// moving point, hides the visual selection, and keeps the mark for later
	// copy/cut/exchange (inactive-mark copy still uses point..last mark).
	b.MarkActive = false
	res.Clipboard = core.killRingHead()
	e := addEffect(res, "copy")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(lo))
		effectArg(e, valInt(hi))
	}
	core.LastKillLine = false
	core.LastYank = false
	return true
}

func cutRegionCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	res.ClipboardAction = "cut"
	res.Clipboard = ""
	if !b.HasMark {
		echoSet(core, "Set a mark first", res)
		return true
	}
	lo, hi, _ := markRegion(b)
	text := b.text()[lo:hi]
	if len(text) > sliceKillRingMaxEntryBytes {
		failResult(res, "region too large for kill ring")
		return false
	}
	if len(text) > 0 && !core.killRingAdd(text, false) {
		failResult(res, "region too large for kill ring")
		return false
	}
	if hi > lo {
		deleteRange(core, lo, hi, res)
	}
	oldHas := b.HasMark
	oldMark := b.Mark
	b.MarkActive = false
	if oldHas {
		setMarkStateCore(core, b, false, 0, res)
		e := addEffect(res, "unset-mark")
		if e != nil {
			effectArg(e, valString(b.Name))
			effectArg(e, valInt(oldMark))
		}
	}
	res.Clipboard = core.killRingHead()
	core.LastKillLine = false
	core.LastYank = false
	return true
}

func killLineCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	res.ClipboardAction = "cut-line"
	res.Clipboard = ""
	start := b.Point
	if start < 0 {
		start = 0
	}
	if start > len(b.text()) {
		start = len(b.text())
	}
	end := lineEndPos(b, start)
	if end <= start {
		if start < len(b.text()) && b.text()[start] == '\n' {
			end = start + 1
		} else {
			echoSet(core, "End of buffer", res)
			return true
		}
	}
	text := b.text()[start:end]
	if len(text) > sliceKillRingMaxEntryBytes {
		failResult(res, "line too large for kill ring")
		return false
	}
	if !core.killRingAdd(text, core.LastKillLine) {
		failResult(res, "line too large for kill ring")
		return false
	}
	deleteRange(core, start, end, res)
	core.LastKillLine = true
	core.LastYank = false
	res.Clipboard = core.killRingHead()
	return true
}

func replaceRangeAtomic(core *SliceCore, start, end int, repl string, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	if start < 0 {
		start = 0
	}
	if end > len(b.text()) {
		end = len(b.text())
	}
	if start > end {
		start, end = end, start
	}
	if start > len(b.text()) {
		start = len(b.text())
	}
	if end < start {
		end = start
	}
	oldText := b.text()
	next := b.text()[:start] + repl + b.text()[end:]
	if next == oldText {
		return false
	}
	oldPoint := b.Point
	oldMod := b.Modified
	pushUndo(b)
	b.replaceTextRange(start, end, repl, next)
	b.Point = start + len(repl)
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

func insertYankText(core *SliceCore, b *Buffer, text string, res *SliceResult) {
	oldPoint := b.Point
	oldHasMark := b.HasMark
	oldMark := b.Mark
	insertTextCore(core, text, res)
	b.HasMark = true
	b.Mark = oldPoint
	// Trich yank inserts after clearSelection/addMarkAt: the persistent mark
	// tracks the insertion start but the visual selection stays inactive.
	b.MarkActive = false
	if oldHasMark && oldMark == oldPoint {
		return
	}
	oldv := valAtom("nil")
	if oldHasMark {
		oldv = valInt(oldMark)
	}
	resultDiff(res, markDiffKey(b), oldv, valInt(oldPoint))
}

func yankCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	setCommand(res, "yank")
	head := core.killRingHead()
	if head == "" {
		echoSet(core, "Kill ring empty", res)
		return true
	}
	insertYankText(core, b, head, res)
	e := addEffect(res, "yank")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(b.Point-len(head)))
		effectArg(e, valInt(len(head)))
	}
	core.LastYank = true
	core.LastKillLine = false
	return true
}

func yankTextCore(core *SliceCore, text string, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	setCommand(res, "yank-text")
	if text == "" {
		echoSet(core, "Clipboard empty", res)
		return true
	}
	if len(text) > sliceKillRingMaxEntryBytes {
		failResult(res, "clipboard text too large")
		return false
	}
	if !core.killRingAdd(text, false) {
		failResult(res, "clipboard text too large")
		return false
	}
	insertYankText(core, b, text, res)
	e := addEffect(res, "yank-text")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(b.Point-len(text)))
		effectArg(e, valInt(len(text)))
	}
	core.LastYank = true
	core.LastKillLine = false
	return true
}

func yankRollCore(core *SliceCore, res *SliceResult) bool {
	if !core.LastYank {
		return yankCore(core, res)
	}
	b := curBuf(core)
	if b == nil {
		return false
	}
	setCommand(res, "yank-roll")
	head := core.killRingRoll()
	if head == "" {
		echoSet(core, "Kill ring empty", res)
		return true
	}
	lo, hi, ok := markRegion(b)
	if !ok || hi <= lo {
		insertYankText(core, b, head, res)
	} else {
		oldHas := b.HasMark
		oldMark := b.Mark
		oldText := b.text()
		oldPoint := b.Point
		oldMod := b.Modified
		next := b.text()[:lo] + head + b.text()[hi:]
		if next == oldText {
			core.LastYank = true
			core.LastKillLine = false
			return true
		}
		pushUndo(b)
		b.replaceTextRange(lo, hi, head, next)
		b.Point = lo + len(head)
		b.HasMark = true
		b.Mark = lo
		b.MarkActive = false
		b.Modified = true
		e := addEffect(res, "yank-roll")
		if e != nil {
			effectArg(e, valString(b.Name))
			effectArg(e, valInt(lo))
			effectArg(e, valInt(hi))
		}
		resultDiff(res, "buffer."+b.Name+".text", valString(oldText), valString(b.text()))
		resultDiff(res, "buffer."+b.Name+".point", valInt(oldPoint), valInt(b.Point))
		resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldMod)), valInt(1))
		oldv := valAtom("nil")
		if oldHas {
			oldv = valInt(oldMark)
		}
		resultDiff(res, markDiffKey(b), oldv, valInt(b.Mark))
	}
	core.LastYank = true
	core.LastKillLine = false
	return true
}
