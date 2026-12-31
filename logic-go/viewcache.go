package logic

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// External-stream row/render cache (todo 025).
//
// Each external view keeps a light per-part descriptor (row count + ID
// mapping metadata) updated only for parts that actually changed. Rows are
// materialized per block only when a view is active/legacy/queried; while
// inactive a windowed snapshot uses only line_count/cursor/selection lookups.
// Streaming text/reasoning deltas append only the new suffix to a materialized
// multiline block, so a coalesced burst is O(new bytes) instead of rebuilding
// the whole transcript.
//
// Cache layout / invariants (split across viewcache*.go):
//   - viewcache.go: cache types, style/detail toggles, block sync, ensure/render
//     lifecycle and invalidation.
//   - viewcache_markdown.go: Markdown detection/rendered caching and display rows.
//   - viewcache_rows.go: logical line counts, row IDs and part/tail row rendering.
//   - viewcache_append.go: incremental multiline row append (plain and wrapped).
//   - viewcache_tail.go: tail rows (permissions/questions/queue/status) + hash.
//   - viewcache_lookup.go: offsets/locate/line access, selection/ID lookup and
//     cached surface actions.
//
// Invariants to preserve when editing:
//   - externalRenderCache.blocks mirrors externalViewState.Parts by index;
//     e.partsRev changes only on structural Part slice mutations (append/remove)
//     and lets unchanged views skip syncPartBlocks. e.partsContentRev changes on
//     any part content/type/detail mutation and keys preview/open-file caches.
//   - A block is re-rendered only when its part generation changes or it is
//     explicitly touched (thinking mode only touches reasoning/tool parts;
//     pinning detail toggles only touch that part). setWrapCols/removePart still
//     invalidate the whole view cache because every wrapped row count can move.
//   - For a materialized wrapped streaming block, lastRaw/lastRawIdx/lastLineRows
//     describe the trailing logical line so appends replace only that line's
//     rows; mdMode blocks must stay off the incremental plain-row path.
//   - Part Markdown caches (opencode.go externalPart.md*) are keyed by exact
//     source text and wrap width; changing text clears the width map. The AST
//     survives width changes and up to three rendered widths stay cached.
//   - tailHash fingerprints all non-transcript fields that feed tail rows; any
//     change there must rebuild tailRows/tailIDMap.
//
// Regression coverage: stream_hotpath_test.go, code_thinking_test.go,
// snapshot_hotpath_test.go and snapshot-hotpath-check.mjs.

const (
	// Soft cap on total materialized external rows across views in one context.
	// Inactive non-focused caches are dropped back to light descriptors when
	// exceeded; counts/IDs remain exact and rebuild on demand.
	externalCacheTotalMaxRows = 131072
	// Upper bound for one external batch applied per serialized-loop turn.
	externalEventBatchMax = 128
	// Coalesce live stream deltas to roughly one display frame (60 Hz) so a
	// burst of adapter events publishes one bounded windowed view instead of a
	// full snapshot every couple of milliseconds.
	externalEventBatchWindow = 16 // ms
)

type externalRowBlock struct {
	part         *externalPart
	gen          uint64
	textGen      uint64
	initialized  bool
	materialized bool
	rowCount     int
	rows         []viewRowItem
	idMap        map[string]int
	text         string
	// Trailing logical line state for incremental multiline appends.
	lastRaw      string
	lastRawIdx   int
	lastLineRows int
	// mdMode marks rows currently rendered through the Markdown path (so a
	// transition to plain streaming rows takes the full re-render branch).
	mdMode bool
}

type externalRenderCache struct {
	blocks      []externalRowBlock // parallel to externalViewState.Parts
	light       []int
	offsets     []int // len(blocks)+1 cumulative starts; offsets[len(blocks)]==partRows
	tailRows    []viewRowItem
	tailIDMap   map[string]int
	tailHash    uint64
	tailValid   bool
	flatValid   bool
	flatRows    []viewRowItem
	flatLines   []string
	actionsVer  uint64
	actions     []map[string]any
	partsSynced bool
	partsRev    uint64
}

type externalMultilineStyle struct {
	kind        string
	prefix      string
	indent      bool
	baseID      string
	incremental bool
}

func externalMultilineStyleFor(p *externalPart) (externalMultilineStyle, bool) {
	if p == nil {
		return externalMultilineStyle{}, false
	}
	base := "part:" + p.ID
	switch p.Type {
	case "user":
		return externalMultilineStyle{kind: "user", baseID: base, incremental: true}, true
	case "text":
		return externalMultilineStyle{kind: "text", baseID: base, incremental: true}, true
	case "reasoning":
		return externalMultilineStyle{kind: "reasoning", indent: true, baseID: base, incremental: true}, true
	case "error":
		return externalMultilineStyle{kind: "error", prefix: "Error: ", baseID: base, incremental: true}, true
	case "synthetic":
		return externalMultilineStyle{kind: "note", baseID: base}, true
	case "skill":
		return externalMultilineStyle{kind: "note", prefix: "Skill " + p.Description + ": ", baseID: base, incremental: true}, true
	case "retry":
		return externalMultilineStyle{kind: "note", baseID: base, incremental: true}, true
	}
	return externalMultilineStyle{}, false
}

func clipExternalNote(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > 200 {
		text = string(runes[:200])
	}
	return strings.TrimSpace(text)
}

// Bred ext/code `session.instructions` note: "📜 instructions updated" plus
// up to five changed files and the clipped update text. Trich stores sorted
// file names in Description (comma-separated) and the update text in Text.
func instructionsDisplaySummary(p *externalPart) string {
	prefix := "📜 instructions updated"

	if p != nil && p.Description != "" {
		raw := strings.Split(p.Description, ",")
		files := make([]string, 0, 5)
		for _, name := range raw {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			files = append(files, name)
			if len(files) == 5 {
				break
			}
		}
		if len(files) > 0 {
			prefix += ": " + strings.Join(files, ", ")
		}
	}
	return prefix
}

// Instructions notes fold their clipped update blurb behind a disclosure
// arrow: the summary line lists the changed files, and the expanded detail
// rows wrap the blurb at the pane width so long notes never widen the
// transcript or drive horizontal scrolling.
func instructionsHasDetails(p *externalPart) bool {
	return p != nil && p.Type == "instructions" &&
		clipExternalNote(p.Text) != ""
}

func externalInstructionsDetailsOpen(ext *externalViewState,
	p *externalPart) bool {
	if ext == nil || !instructionsHasDetails(p) {
		return false
	}
	if ext.noteDetailState != nil {
		switch ext.noteDetailState[p.ID] {
		case 1:
			return true
		case 2:
			return false
		}
	}
	return false
}

func (e *externalViewState) toggleInstructionsDetails(partID string) bool {
	if e == nil || partID == "" {
		return false
	}
	idx, ok := e.partIdx[partID]
	if !ok || idx < 0 || idx >= len(e.Parts) {
		return false
	}
	p := e.Parts[idx]
	if !instructionsHasDetails(p) {
		return false
	}
	if e.noteDetailState == nil {
		e.noteDetailState = make(map[string]int8)
	}
	if externalInstructionsDetailsOpen(e, p) {
		e.noteDetailState[partID] = 2
	} else {
		e.noteDetailState[partID] = 1
	}
	// Only this note's detail rows changed; keep every other cached block.
	e.touchPart(p)
	return true
}

func (e *externalViewState) toggleDetails(partID string) bool {
	if e == nil || partID == "" {
		return false
	}
	idx, ok := e.partIdx[partID]
	if !ok || idx < 0 || idx >= len(e.Parts) {
		return false
	}
	p := e.Parts[idx]
	if p == nil {
		return false
	}
	switch p.Type {
	case "tool":
		return e.toggleToolDetails(partID)
	case "instructions":
		return e.toggleInstructionsDetails(partID)
	case "compaction":
		return e.toggleCompactionDetails(partID)
	}
	return false
}

func syntheticDisplayText(p *externalPart) string {
	if p == nil {
		return ""
	}
	// Synthetic messages are context markers, not transcript prose: like
	// Bred's Notes.synthetic, show only the clipped description on one line
	// and omit ones with no description (e.g. system reminders).
	return clipExternalNote(p.Description)
}

func externalThinkingMode(ext *externalViewState) string {
	if ext == nil {
		return "full"
	}
	switch ext.Thinking {
	case "zen", "mid", "full":
		return ext.Thinking
	default:
		return "full"
	}
}

// externalPartUsesThinking reports whether a part's rendered rows depend on
// the view's thinking detail mode. Reasoning is hidden outside full mode;
// tools are hidden in zen and default their detail rows from full vs mid.
// Every other part type renders identically in all modes.
func externalPartUsesThinking(p *externalPart) bool {
	return p != nil && (p.Type == "reasoning" || p.Type == "tool")
}

// setThinking updates the view's thinking mode and invalidates only the cached
// blocks whose row layout depends on it. Returns false when the raw mode is
// unchanged.
func (e *externalViewState) setThinking(mode string) bool {
	if e == nil || e.Thinking == mode {
		return false
	}
	oldMode := externalThinkingMode(e)
	e.Thinking = mode
	if oldMode != externalThinkingMode(e) {
		e.invalidateThinkingRenderCache()
	}
	return true
}

// invalidateThinkingRenderCache keeps the full transcript cache intact and
// refreshes only reasoning/tool blocks. This makes mid/full/zen toggles O(parts
// touched) instead of re-counting and re-parsing every historical message.
func (e *externalViewState) invalidateThinkingRenderCache() {
	if e == nil || e.renderCache == nil {
		return
	}
	for _, p := range e.Parts {
		if externalPartUsesThinking(p) {
			e.touchPart(p)
		}
	}
}

func externalMultilineDisplayText(p *externalPart) string {
	if p == nil {
		return ""
	}
	if p.Type == "synthetic" {
		return syntheticDisplayText(p)
	}
	if p.Type == "instructions" {
		return clipExternalNote(p.Text)
	}
	return p.Text
}

func externalMultilineCount(text string) int {
	return 1 + strings.Count(text, "\n")
}

func externalToolHasDetails(p *externalPart) bool {
	if p != nil && (p.Tool == "subagent" || p.Tool == "task" ||
		p.Tool == "subsession") {
		return false
	}
	return p != nil && (len(p.Diff) > 0 || p.Output != "" || p.Error != "" ||
		isToolErrorPart(p))
}

// externalToolDetailsOpen resolves a tool's detail block visibility like
// Bred's code-details-open/code-closed classes. With no explicit toggle the
// full thinking mode shows details while mid/zen collapse them; an explicit
// toggle persists until the same call is toggled again.
func externalToolDetailsOpen(ext *externalViewState, p *externalPart) bool {
	if ext == nil || !externalToolHasDetails(p) {
		return false
	}
	if ext.toolDetailState != nil {
		switch ext.toolDetailState[p.ID] {
		case 1:
			return true
		case 2:
			return false
		}
	}
	return externalThinkingMode(ext) == "full"
}

func (e *externalViewState) toggleToolDetails(partID string) bool {
	if e == nil || partID == "" {
		return false
	}
	idx, ok := e.partIdx[partID]
	if !ok || idx < 0 || idx >= len(e.Parts) {
		return false
	}
	p := e.Parts[idx]
	if p == nil || p.Type != "tool" || !externalToolHasDetails(p) {
		return false
	}
	if e.toolDetailState == nil {
		e.toolDetailState = make(map[string]int8)
	}
	if externalToolDetailsOpen(e, p) {
		e.toolDetailState[partID] = 2
	} else {
		e.toolDetailState[partID] = 1
	}
	// Only this call's detail rows changed; keep every other cached block.
	e.touchPart(p)
	return true
}

// Bred tool calls show an upright end mark suffix instead of a bracketed
// status word: a tick when completed, a cross on error, and nothing while the
// call is still pending/running (ext/code/util.mjs toolMark).
func externalToolMarkSuffix(status string, hasError bool) string {
	if hasError || status == "error" || status == "failed" {
		return " ✘"
	}
	switch status {
	case "completed", "done":
		return " ✔"
	}
	return ""
}

// Bred's subagent lane mark: running ◌, completed ✔, error ✘, stopped ▪.
func externalLaneMark(status string) string {
	switch status {
	case "done", "completed":
		return "✔"
	case "error", "failed":
		return "✘"
	case "stopped":
		return "▪"
	default:
		return "◌"
	}
}

// Bred wraps regular user/assistant/reasoning message text inside its message
// box (white-space: pre-wrap; overflow-wrap: anywhere). Service-side wrapping
// keeps row indices/selection/scroll coherent across the host.
func externalPartWrapsMessage(ext *externalViewState, p *externalPart) bool {
	if ext == nil || ext.wrapCols < 4 || p == nil {
		return false
	}
	switch p.Type {
	case "user", "text", "reasoning", "skill", "retry":
		return true
	}
	return false
}

// wrapExternalMessageSegments walks the exact greedy word-wrap used by
// wrapExternalMessageLine. When emit is non-nil it receives [start,end) byte
// slices; the return value is the number of display rows.
func wrapExternalMessageSegments(line string, width int, emit func(start, end int)) int {
	if width < 1 || mdStringWidth(line) <= width {
		if emit != nil {
			emit(0, len(line))
		}
		return 1
	}
	count := 0
	start := 0
	for start < len(line) {
		w := 0
		pos := start
		lastSpace := -1
		lastSpaceNext := -1
		for pos < len(line) {
			r, size := utf8.DecodeRuneInString(line[pos:])
			if size <= 0 {
				size = 1
			}
			rw := mdRuneWidth(r)
			if w+rw > width && pos > start {
				break
			}
			if r == ' ' || r == '\t' {
				lastSpace = pos
				lastSpaceNext = pos + size
			}
			w += rw
			pos += size
		}
		if pos >= len(line) {
			if emit != nil {
				emit(start, len(line))
			}
			count++
			break
		}
		cut := pos
		next := pos
		if lastSpace > start {
			cut = lastSpace
			next = lastSpaceNext
		}
		if cut <= start {
			_, size := utf8.DecodeRuneInString(line[start:])
			if size <= 0 {
				size = 1
			}
			cut = start + size
			next = cut
		}
		if emit != nil {
			emit(start, cut)
		}
		count++
		start = next
	}
	if count == 0 {
		if emit != nil {
			emit(0, len(line))
		}
		return 1
	}
	return count
}

func wrapExternalMessageLine(line string, width int) []string {
	out := make([]string, 0, 2)
	wrapExternalMessageSegments(line, width, func(start, end int) {
		out = append(out, line[start:end])
	})
	return out
}

func wrapExternalMessageLineCount(line string, width int) int {
	return wrapExternalMessageSegments(line, width, nil)
}

func wrapExternalMessagePrefixed(text string, width int, firstPrefix,
	restPrefix string) []string {
	if text == "" {
		return []string{firstPrefix}
	}
	avail := width - mdStringWidth(firstPrefix)
	if r := width - mdStringWidth(restPrefix); r < avail {
		avail = r
	}
	if avail < 1 {
		avail = 1
	}
	segs := wrapExternalMessageLine(text, avail)
	out := make([]string, 0, len(segs))
	for i, seg := range segs {
		prefix := restPrefix
		if i == 0 {
			prefix = firstPrefix
		}
		out = append(out, prefix+seg)
	}
	return out
}

func instructionsSummaryLines(ext *externalViewState, p *externalPart) []string {
	summary := instructionsDisplaySummary(p)
	if ext == nil || ext.wrapCols < 4 {
		return []string{summary}
	}
	// Host draws a two-column disclosure arrow before the first summary row
	// (also the no-details arrow); wrapped continuation rows carry the same
	// two-column indent.
	return wrapExternalMessagePrefixed(summary, ext.wrapCols, "", "  ")
}

// Compaction notes use Bred's clamp marker and compact phase label. The
// generated summary/error text stays behind the same disclosure arrow as a
// tool or instructions note, clipped to 200 runes like Bred's Notes.compaction.
func compactionDisplaySummary(p *externalPart) string {
	prefix := "\U0001F5DC\uFE0F "
	if p == nil {
		return prefix + "context compaction"
	}
	switch p.Status {
	case "started":
		prefix += "compacting the context"
	case "ended":
		prefix += "context compacted"
	case "failed":
		prefix += "context compaction failed"
	default:
		prefix += "context compaction"
	}
	if reason := clipExternalNote(p.Description); reason != "" {
		prefix += " (" + reason + ")"
	}
	return prefix
}

func compactionDetailText(p *externalPart) string {
	if p == nil {
		return ""
	}
	switch p.Status {
	case "ended":
		return clipExternalNote(p.Text)
	case "failed":
		return clipExternalNote(p.Error)
	}
	return ""
}

func compactionHasDetails(p *externalPart) bool {
	return p != nil && p.Type == "compaction" &&
		compactionDetailText(p) != ""
}

func externalCompactionDetailsOpen(ext *externalViewState,
	p *externalPart) bool {
	if ext == nil || !compactionHasDetails(p) {
		return false
	}
	if ext.noteDetailState != nil {
		switch ext.noteDetailState[p.ID] {
		case 1:
			return true
		case 2:
			return false
		}
	}
	return false
}

func (e *externalViewState) toggleCompactionDetails(partID string) bool {
	if e == nil || partID == "" {
		return false
	}
	idx, ok := e.partIdx[partID]
	if !ok || idx < 0 || idx >= len(e.Parts) {
		return false
	}
	p := e.Parts[idx]
	if !compactionHasDetails(p) {
		return false
	}
	if e.noteDetailState == nil {
		e.noteDetailState = make(map[string]int8)
	}
	if externalCompactionDetailsOpen(e, p) {
		e.noteDetailState[partID] = 2
	} else {
		e.noteDetailState[partID] = 1
	}
	// Only this note's detail rows changed; keep every other cached block.
	e.touchPart(p)
	return true
}

func compactionSummaryLines(ext *externalViewState, p *externalPart) []string {
	summary := compactionDisplaySummary(p)
	if ext == nil || ext.wrapCols < 4 {
		return []string{summary}
	}
	return wrapExternalMessagePrefixed(summary, ext.wrapCols, "", "  ")
}

func compactionDetailLines(ext *externalViewState, p *externalPart) []string {
	if !externalCompactionDetailsOpen(ext, p) {
		return nil
	}
	text := compactionDetailText(p)
	if text == "" {
		return nil
	}
	if ext == nil || ext.wrapCols < 4 {
		return []string{"  -- " + text}
	}
	return wrapExternalMessagePrefixed(text, ext.wrapCols, "  -- ", "     ")
}

func compactionRowIDs(ext *externalViewState, p *externalPart) []string {
	if p == nil {
		return nil
	}
	base := "part:" + p.ID
	summary := compactionSummaryLines(ext, p)
	details := compactionDetailLines(ext, p)
	ids := make([]string, 0, len(summary)+len(details))
	for i := range summary {
		if i == 0 {
			ids = append(ids, base)
		} else {
			ids = append(ids, fmt.Sprintf("%s:summary:%d", base, i))
		}
	}
	for i := range details {
		if len(details) == 1 {
			ids = append(ids, base+":detail")
		} else {
			ids = append(ids, fmt.Sprintf("%s:detail:%d", base, i))
		}
	}
	return ids
}

func instructionsDetailLines(ext *externalViewState, p *externalPart) []string {
	if !externalInstructionsDetailsOpen(ext, p) {
		return nil
	}
	text := clipExternalNote(p.Text)
	if text == "" {
		return nil
	}
	if ext == nil || ext.wrapCols < 4 {
		return []string{"  -- " + text}
	}
	return wrapExternalMessagePrefixed(text, ext.wrapCols, "  -- ", "     ")
}

func instructionsRowIDs(ext *externalViewState, p *externalPart) []string {
	if p == nil {
		return nil
	}
	base := "part:" + p.ID
	summary := instructionsSummaryLines(ext, p)
	details := instructionsDetailLines(ext, p)
	ids := make([]string, 0, len(summary)+len(details))
	for i := range summary {
		if i == 0 {
			ids = append(ids, base)
		} else {
			ids = append(ids, fmt.Sprintf("%s:summary:%d", base, i))
		}
	}
	for i := range details {
		if len(details) == 1 {
			ids = append(ids, base+":detail")
		} else {
			ids = append(ids, fmt.Sprintf("%s:detail:%d", base, i))
		}
	}
	return ids
}

// mdLooksLikeMarkdown keeps plain assistant text on the legacy row path while
// routing normal agent Markdown (fences, emphasis, headings, lists, quotes,
// tables, rules, links/images) through the bounded service Markdown renderer.

func (c *externalRenderCache) partRows() int {
	if len(c.offsets) == 0 {
		return 0
	}
	return c.offsets[len(c.blocks)]
}

func (c *externalRenderCache) totalRows() int {
	return c.partRows() + len(c.tailRows)
}

func (c *externalRenderCache) extendOffsets() {
	if len(c.offsets) == 0 {
		c.offsets = []int{0}
	}
	for len(c.offsets) < len(c.blocks)+1 {
		last := c.offsets[len(c.offsets)-1]
		c.offsets = append(c.offsets, last)
	}
	for len(c.offsets) > len(c.blocks)+1 {
		c.offsets = c.offsets[:len(c.blocks)+1]
	}
}

func (c *externalRenderCache) recomputeOffsetsFrom(idx int) {
	c.extendOffsets()
	if idx < 0 {
		idx = 0
	}
	for k := idx; k < len(c.blocks); k++ {
		c.offsets[k+1] = c.offsets[k] + c.blocks[k].rowCount
	}
}

func (c *externalRenderCache) syncPartBlocks(e *externalViewState) (changed bool, resetFrom int) {
	n := len(e.Parts)
	resetFrom = -1
	if len(c.blocks) > n {
		for j := n; j < len(c.blocks); j++ {
			if c.blocks[j].part != nil {
				e.markPartDirty(c.blocks[j].part)
			}
		}
		c.blocks = c.blocks[:n]
		c.light = nil
		for j := range c.blocks {
			if c.blocks[j].materialized == false {
				c.light = append(c.light, j)
			}
		}
		c.flatValid = false
		changed = true
		resetFrom = 0
	}
	for i := 0; i < n; i++ {
		p := e.Parts[i]
		if i < len(c.blocks) && c.blocks[i].part == p {
			continue
		}
		if i < len(c.blocks) {
			for j := i; j < len(c.blocks); j++ {
				if c.blocks[j].part != nil {
					e.markPartDirty(c.blocks[j].part)
				}
			}
			c.blocks = c.blocks[:i]
			c.light = nil
			for j := range c.blocks {
				if c.blocks[j].materialized == false {
					c.light = append(c.light, j)
				}
			}
			c.flatValid = false
			changed = true
			resetFrom = 0
		}
		for j := i; j < n; j++ {
			part := e.Parts[j]
			c.blocks = append(c.blocks, externalRowBlock{part: part})
			c.light = append(c.light, j)
			e.markPartDirty(part)
		}
		break
	}
	c.extendOffsets()
	return changed, resetFrom
}

func (c *externalRenderCache) updateBlock(e *externalViewState, p *externalPart, b *externalRowBlock) bool {
	style, styleOK := externalMultilineStyleFor(p)
	prevInit := b.initialized
	wraps := externalPartWrapsMessage(e, p)
	mdActive := externalMarkdownMessageActive(e, p, externalMultilineDisplayText(p))
	if prevInit && p.appendOnly && styleOK && style.incremental &&
		!b.mdMode &&
		!(p.Type == "reasoning" && externalThinkingMode(e) != "full") &&
		!mdActive &&
		b.textGen >= p.appendStartTextGen && len(p.Text) >= len(b.text) {
		suffix := p.Text[len(b.text):]
		oldCount := b.rowCount
		if suffix == "" {
			b.gen = p.gen
			b.textGen = p.textGen
			b.text = p.Text
			return false
		}
		if b.materialized && b.rows != nil {
			if wraps {
				appendWrappedMultilineBlockRows(b, p, style, e, suffix)
			} else {
				appendMultilineBlockRows(b, p, style, suffix)
			}
			b.rowCount = len(b.rows)
		} else if wraps {
			if oldCount < 1 {
				b.rowCount = externalPartRowCount(e, p)
				externalMultilineInitTail(e, p, style, b)
			} else {
				advanceWrappedMultilineBlockCount(b, p, style, e, suffix)
			}
		} else {
			if oldCount < 1 {
				b.rowCount = externalPartRowCount(e, p)
			} else {
				b.rowCount += strings.Count(suffix, "\n")
			}
		}
		b.gen = p.gen
		b.textGen = p.textGen
		b.text = p.Text
		return true
	}
	if b.materialized {
		b.rows = renderExternalPartRows(e, p)
		b.rowCount = len(b.rows)
		b.idMap = buildRowIDMap(b.rows)
		b.lastRaw = lastRawText(p.Text)
	} else {
		b.rowCount = externalPartRowCount(e, p)
		b.rows = nil
		b.idMap = nil
	}
	b.text = p.Text
	b.textGen = p.textGen
	b.gen = p.gen
	b.initialized = true
	b.mdMode = mdActive
	if styleOK && style.incremental && !mdActive {
		externalMultilineInitTail(e, p, style, b)
	} else {
		b.lastRaw = lastRawText(p.Text)
		b.lastRawIdx = 0
		b.lastLineRows = 0
	}
	if prevInit == false {
		return true
	}
	return true
}

func (c *externalRenderCache) materializeBlock(e *externalViewState, idx int) {
	if idx < 0 || idx >= len(c.blocks) {
		return
	}
	b := &c.blocks[idx]
	if b.materialized {
		return
	}
	p := b.part
	if p == nil {
		b.materialized = true
		b.rows = []viewRowItem{}
		return
	}
	b.rows = renderExternalPartRows(e, p)
	b.idMap = buildRowIDMap(b.rows)
	oldCount := b.rowCount
	b.rowCount = len(b.rows)
	b.text = p.Text
	b.textGen = p.textGen
	b.lastRaw = lastRawText(p.Text)
	b.gen = p.gen
	b.initialized = true
	b.materialized = true
	b.mdMode = externalMarkdownMessageActive(e, p, externalMultilineDisplayText(p))
	if style, ok := externalMultilineStyleFor(p); ok && style.incremental &&
		!b.mdMode {
		externalMultilineInitTail(e, p, style, b)
	} else {
		b.lastRawIdx = 0
		b.lastLineRows = 0
	}
	if oldCount != b.rowCount {
		c.recomputeOffsetsFrom(idx)
		c.flatValid = false
	}
}

// ensureRender syncs only changed parts/tail and returns the view generation.
// full=false keeps inactive views light (counts/IDs only); full=true also
// materializes any light blocks.
func (e *externalViewState) ensureRender(full bool) uint64 {
	if e == nil {
		return 0
	}
	if e.renderCache == nil {
		e.renderCache = &externalRenderCache{offsets: []int{0}}
	}
	c := e.renderCache
	n := len(e.Parts)
	partsFast := c.partsSynced && c.partsRev == e.partsRev &&
		len(c.blocks) == n &&
		(n == 0 || (c.blocks[0].part == e.Parts[0] &&
			c.blocks[n-1].part == e.Parts[n-1]))
	structChanged := false
	resetFrom := -1
	if !partsFast {
		structChanged, resetFrom = c.syncPartBlocks(e)
		c.partsSynced = true
		c.partsRev = e.partsRev
	}
	dirty := e.dirtyParts
	e.dirtyParts = nil
	changed := structChanged
	if resetFrom >= 0 {
		c.recomputeOffsetsFrom(resetFrom)
	}
	minIdx := -1
	for _, p := range dirty {
		p.dirtyQueued = false
		idx, ok := externalPartIndex(e, p)
		if ok == false || idx >= len(c.blocks) {
			continue
		}
		b := &c.blocks[idx]
		if b.part != p {
			continue
		}
		if b.initialized && b.gen == p.gen {
			continue
		}
		oldCount := b.rowCount
		if c.updateBlock(e, p, b) {
			changed = true
			c.flatValid = false
		}
		if b.rowCount != oldCount && (minIdx < 0 || idx < minIdx) {
			minIdx = idx
		}
	}
	if minIdx >= 0 {
		c.recomputeOffsetsFrom(minIdx)
		c.flatValid = false
	}
	partRows := c.partRows()
	hash := externalTailHash(e, partRows > 0)
	if c.tailValid == false || hash != c.tailHash {
		c.tailRows = renderExternalTailRows(e, partRows > 0)
		c.tailIDMap = buildRowIDMap(c.tailRows)
		c.tailHash = hash
		c.tailValid = true
		c.flatValid = false
		changed = true
	}
	if changed {
		e.viewGen++
	}
	if full && len(c.light) > 0 {
		idxs := c.light
		c.light = nil
		for _, idx := range idxs {
			if idx < 0 || idx >= len(c.blocks) {
				continue
			}
			if c.blocks[idx].materialized {
				continue
			}
			c.materializeBlock(e, idx)
		}
	}
	return e.viewGen
}

func (e *externalViewState) ensureRenderFull() uint64 {
	return e.ensureRender(true)
}

// setWrapCols sets the pane-derived message wrap width (in columns). A change
// invalidates materialized rows so line counts/IDs rebuild at the new width;
// the caller syncs revisions/layout afterward.
func (e *externalViewState) setWrapCols(cols int) bool {
	if e == nil {
		return false
	}
	w := 0
	if cols > 0 {
		// Host Code text starts 13px inside the pane and keeps the pane
		// right pad + scrollbar + role border/inner pad on the right;
		// reserve 5 columns.
		w = cols - 5
		if w < 4 {
			w = 4
		}
		if w > 4096 {
			w = 4096
		}
	}
	if e.wrapCols == w {
		return false
	}
	e.wrapCols = w
	e.invalidateRenderCache()
	return true
}

func (e *externalViewState) invalidateRenderCache() {
	if e == nil {
		return
	}
	for _, p := range e.Parts {
		if p != nil {
			p.dirtyQueued = false
		}
	}
	e.dirtyParts = nil
	e.renderCache = nil
	e.viewGen++
}

func (e *externalViewState) cachedRowCount() int {
	e.ensureRender(false)
	if e.renderCache == nil {
		return 1
	}
	n := e.renderCache.totalRows()
	if n < 1 {
		return 1
	}
	return n
}

func (e *externalViewState) lineCount() int {
	return e.cachedRowCount()
}
