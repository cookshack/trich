package logic

import (
	"fmt"
	"sort"
	"strconv"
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
	lastRaw      string
	lastRawIdx   int
	lastLineRows int
	mdMode       bool
}

type externalRenderCache struct {
	blocks      []externalRowBlock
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
func mdLooksLikeMarkdown(text string) bool {
	if text == "" {
		return false
	}
	if strings.HasPrefix(text, "#") || strings.HasPrefix(text, ">") ||
		strings.Contains(text, "`") || strings.Contains(text, "*") ||
		strings.Contains(text, "__") || strings.Contains(text, "~~") ||
		strings.Contains(text, "~~~") || strings.Contains(text, "](") ||
		strings.Contains(text, "![") ||
		strings.Contains(text, "\n#") || strings.Contains(text, "\n> ") ||
		strings.Contains(text, "\n- ") || strings.Contains(text, "\n* ") ||
		strings.Contains(text, "\n+ ") || strings.Contains(text, "\n|") ||
		strings.Contains(text, "\n---") || strings.Contains(text, "\n***") ||
		strings.Contains(text, "\n___") {
		return true
	}
	lines := strings.Split(text, "\n")
	for i, ln := range lines {
		if i+1 < len(lines) && strings.Contains(ln, "|") {
			if _, ok := mdParseDelimiterRow(lines[i+1]); ok {
				return true
			}
		}
		n := 0
		for n < len(ln) && ln[n] >= '0' && ln[n] <= '9' {
			n++
		}
		if n > 0 && n+1 < len(ln) && ln[n] == '.' && ln[n+1] == ' ' {
			return true
		}
		if len(ln) > 0 && (ln[0] == '-' || ln[0] == '*' || ln[0] == '+') &&
			len(ln) > 1 && ln[1] == ' ' {
			return true
		}
	}
	return false
}

func externalMarkdownMessageRendered(ext *externalViewState, p *externalPart,
	text string) *mdRendered {
	width := markdownDefaultWidth
	if ext != nil && ext.wrapCols > 0 {
		width = ext.wrapCols
	}
	if p == nil {
		return mdRenderDocumentFitTables(mdParseDocument(text), width)
	}
	if p.mdDoc == nil || p.mdDocText != text {
		p.mdDoc = mdParseDocument(text)
		p.mdDocText = text
		p.mdRendered = nil
		p.mdRenderedText = ""
		p.mdRenderedWidth = 0
		p.mdWidths = nil
		p.mdWidthOrder = nil
	}
	if p.mdRendered != nil && p.mdRenderedWidth == width &&
		p.mdRenderedText == text {
		return p.mdRendered
	}
	if p.mdWidths != nil {
		if r := p.mdWidths[width]; r != nil {
			p.mdRendered = r
			p.mdRenderedWidth = width
			p.mdRenderedText = text
			return r
		}
	}
	r := mdRenderDocumentFitTables(p.mdDoc, width)
	if p.mdWidths == nil {
		p.mdWidths = make(map[int]*mdRendered, externalMarkdownWidthCacheMax)
	}
	if _, exists := p.mdWidths[width]; !exists {
		if len(p.mdWidthOrder) >= externalMarkdownWidthCacheMax {
			old := p.mdWidthOrder[0]
			p.mdWidthOrder = p.mdWidthOrder[1:]
			delete(p.mdWidths, old)
		}
		p.mdWidthOrder = append(p.mdWidthOrder, width)
	}
	p.mdWidths[width] = r
	p.mdRendered = r
	p.mdRenderedWidth = width
	p.mdRenderedText = text
	return r
}

// A message's parsed Markdown AST is kept across widths, and up to this many
// recent rendered widths per part are cached (cheap back/forth resize/zoom
// toggles reuse layout without reparsing/rerendering).
const externalMarkdownWidthCacheMax = 3

// Large assistant text that is still streaming renders as incremental plain
// wrapped rows (no per-delta Markdown parse/re-render of the whole message);
// turn end or text.ended switches it to full Markdown once. Small live
// messages keep live Markdown formatting.
const streamingMarkdownPlainThreshold = 4096

func externalMarkdownMessageActive(ext *externalViewState, p *externalPart,
	text string) bool {
	if ext == nil || p == nil || p.Type != "text" ||
		ext.wrapCols < markdownMinWidth {
		return false
	}
	if p.appendOnly && len(text) > streamingMarkdownPlainThreshold {
		return false
	}
	if strings.TrimSpace(text) == "" {
		return false
	}
	return mdLooksLikeMarkdown(text)
}

func externalMarkdownRowSpans(rend *mdRendered, line, offset int) []viewRowSpan {
	if rend == nil || line < 0 {
		return nil
	}
	var spans []viewRowSpan
	for _, sp := range rend.Spans {
		if sp.Line != line || sp.End <= sp.Start || sp.Start < 0 {
			continue
		}
		spans = append(spans, viewRowSpan{
			Start: sp.Start + offset, End: sp.End + offset, Style: sp.Style,
		})
	}
	return spans
}

func externalMarkdownRowLinks(rend *mdRendered, line, offset int) []viewRowLink {
	if rend == nil || line < 0 {
		return nil
	}
	var links []viewRowLink
	for _, ln := range rend.Links {
		if ln.Line != line || ln.End <= ln.Start || ln.Start < 0 || ln.Href == "" {
			continue
		}
		kind := ln.Kind
		if kind == "" {
			kind, _ = mdLinkKind(ln.Href)
		}
		links = append(links, viewRowLink{
			Start: ln.Start + offset, End: ln.End + offset,
			Href: ln.Href, Kind: kind, Text: ln.Text,
		})
	}
	return links
}

func externalMarkdownRowCodeLang(rend *mdRendered, line int) string {
	if rend == nil || line < 0 {
		return ""
	}
	for _, cb := range rend.CodeBlocks {
		if line >= cb.StartLine && line < cb.EndLine {
			return cb.Lang
		}
	}
	return ""
}

type externalMarkdownDisplayRow struct {
	Text        string
	Spans       []viewRowSpan
	Links       []viewRowLink
	CodeLang    string
	CodeBlock   bool
	BlockCols   int
	CodePadCols int
	CodeLabel   string
}

// externalMarkdownDisplayRows turns a parsed/render Markdown document into
// transcript rows. The first line of each fenced code block carries the
// uppercase language label metadata so the host can overlay it right-aligned
// on that code line instead of consuming an extra transcript row.
func externalMarkdownDisplayRows(rend *mdRendered, prefix string) []externalMarkdownDisplayRow {
	if rend == nil {
		return nil
	}
	maxWidth := 0
	for _, line := range rend.Lines {
		if w := mdStringWidth(line); w > maxWidth {
			maxWidth = w
		}
	}
	startLang := make(map[int]string)
	inCode := make(map[int]bool)
	codePad := make(map[int]int)
	for _, cb := range rend.CodeBlocks {
		if lang := strings.TrimSpace(cb.Lang); lang != "" {
			startLang[cb.StartLine] = strings.ToUpper(lang)
		}
		for line := cb.StartLine; line < cb.EndLine; line++ {
			inCode[line] = true
			codePad[line] = cb.PadCols
		}
	}
	offset := len(prefix)
	blockCols := offset + maxWidth
	out := make([]externalMarkdownDisplayRow, 0, len(rend.Lines))
	for i, line := range rend.Lines {
		rowBlockCols := 0
		rowPadCols := 0
		if inCode[i] {
			rowBlockCols = blockCols
			rowPadCols = codePad[i]
		}
		out = append(out, externalMarkdownDisplayRow{
			Text:        prefix + line,
			Spans:       externalMarkdownRowSpans(rend, i, offset),
			Links:       externalMarkdownRowLinks(rend, i, offset),
			CodeLang:    externalMarkdownRowCodeLang(rend, i),
			CodeBlock:   inCode[i],
			BlockCols:   rowBlockCols,
			CodePadCols: rowPadCols,
			CodeLabel:   startLang[i],
		})
	}
	return out
}

func externalToolOutputMarkdownActive(ext *externalViewState, p *externalPart,
	text string) bool {
	if ext == nil || p == nil || p.Type != "tool" ||
		ext.wrapCols < markdownMinWidth+2 {
		return false
	}
	switch strings.ToLower(p.Tool) {
	case "webfetch", "web_fetch", "websearch", "web_search":
	default:
		return false
	}
	return mdLooksLikeMarkdown(text)
}

func externalToolOutputRendered(ext *externalViewState, p *externalPart,
	text string) *mdRendered {
	width := markdownDefaultWidth
	if ext != nil && ext.wrapCols > 2 {
		width = ext.wrapCols - 2
	}
	return mdRenderDocumentFitTables(mdParseDocument(text), width)
}

func externalToolOutputCount(ext *externalViewState, p *externalPart) int {
	if p == nil || p.Output == "" {
		return 0
	}
	if externalToolOutputMarkdownActive(ext, p, p.Output) {
		return len(externalToolOutputRendered(ext, p, p.Output).Lines)
	}
	return externalMultilineCount(p.Output)
}

func externalMultilineDisplayLines(ext *externalViewState, p *externalPart,
	prefix string, indent bool, text string) []string {
	if externalMarkdownMessageActive(ext, p, text) {
		rows := externalMarkdownDisplayRows(
			externalMarkdownMessageRendered(ext, p, text), prefix)
		lines := make([]string, len(rows))
		for i := range rows {
			lines[i] = rows[i].Text
		}
		return lines
	}
	rawLines := splitNormalizedLines(text)
	out := make([]string, 0, len(rawLines))
	wrap := externalPartWrapsMessage(ext, p)
	for i, raw := range rawLines {
		display := externalMultilineLine(prefix, indent, i, raw)
		if wrap {
			out = append(out, wrapExternalMessageLine(display, ext.wrapCols)...)
		} else {
			out = append(out, display)
		}
	}
	return out
}

// externalMultilineDisplayCount returns exactly the row count produced by
// externalMultilineDisplayLines without allocating the rendered strings.
func externalMultilineDisplayCount(ext *externalViewState, p *externalPart,
	prefix string, indent bool, text string) int {
	if externalMarkdownMessageActive(ext, p, text) {
		return len(externalMarkdownMessageRendered(ext, p, text).Lines)
	}
	rawLines := splitNormalizedLines(text)
	wrap := externalPartWrapsMessage(ext, p)
	n := 0
	for i, raw := range rawLines {
		display := externalMultilineLine(prefix, indent, i, raw)
		if wrap {
			n += wrapExternalMessageLineCount(display, ext.wrapCols)
		} else {
			n++
		}
	}
	if n < 1 {
		return 1
	}
	return n
}

func externalMultilineLine(prefix string, indent bool, idx int, raw string) string {
	if idx == 0 {
		if prefix != "" {
			return prefix + raw
		}
		return raw
	}
	if prefix != "" || indent {
		return "  " + raw
	}
	return raw
}

func externalPartHasMeta(ext *externalViewState, p *externalPart) bool {
	if p == nil {
		return false
	}
	switch p.Type {
	case "user", "text":
		return true
	case "reasoning":
		return externalThinkingMode(ext) == "full"
	}
	return false
}

func externalMetaKind(typ string) string {
	if typ == "" {
		return "meta"
	}
	return typ + "-meta"
}

func externalPartRowCount(ext *externalViewState, p *externalPart) int {
	if p == nil {
		return 0
	}
	mode := externalThinkingMode(ext)
	if p.Type == "reasoning" && mode != "full" {
		return 0
	}
	if p.Type == "synthetic" {
		if syntheticDisplayText(p) == "" {
			return 0
		}
		return 1
	}
	if p.Type == "instructions" {
		return len(instructionsSummaryLines(ext, p)) +
			len(instructionsDetailLines(ext, p))
	}
	if p.Type == "compaction" {
		return len(compactionSummaryLines(ext, p)) +
			len(compactionDetailLines(ext, p))
	}
	if p.Type == "tool" {
		if mode == "zen" {
			return 0
		}
		n := 1
		if externalToolDetailsOpen(ext, p) {
			n += len(p.Diff)
			if p.Output != "" {
				n += externalToolOutputCount(ext, p)
			}
			if p.Error != "" {
				n += externalMultilineCount(p.Error)
			}
			if isToolErrorPart(p) {
				n++
			}
		}
		return n
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		n := externalMultilineDisplayCount(ext, p, style.prefix, style.indent,
			externalMultilineDisplayText(p))
		if externalPartHasMeta(ext, p) {
			n++
		}
		return n
	}
	if p.Type != "tool" {
		return 0
	}
	return 0
}

func multilineIDIndex(base string, count int, id string) (int, bool) {
	if count <= 1 {
		if id == base {
			return 0, true
		}
		return 0, false
	}
	pref := base + ":"
	if strings.HasPrefix(id, pref) == false {
		return 0, false
	}
	suffix := id[len(pref):]
	idx, err := strconv.Atoi(suffix)
	if err != nil || idx < 0 || idx >= count || strconv.Itoa(idx) != suffix {
		return 0, false
	}
	return idx, true
}

func externalPartRowIDAt(ext *externalViewState, p *externalPart, local int) string {
	if p == nil {
		return ""
	}
	if p.Type == "instructions" {
		ids := instructionsRowIDs(ext, p)
		if local < 0 || local >= len(ids) {
			return ""
		}
		return ids[local]
	}
	if p.Type == "compaction" {
		ids := compactionRowIDs(ext, p)
		if local < 0 || local >= len(ids) {
			return ""
		}
		return ids[local]
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		n := externalMultilineDisplayCount(ext, p, style.prefix, style.indent,
			externalMultilineDisplayText(p))
		if local < 0 || local >= n {
			return ""
		}
		if n > 1 {
			return style.baseID + ":" + strconv.Itoa(local)
		}
		return style.baseID
	}
	if p.Type != "tool" {
		return ""
	}
	base := "part:" + p.ID
	if local == 0 {
		return base
	}
	if !externalToolDetailsOpen(ext, p) {
		return ""
	}
	offset := 1
	if local < offset+len(p.Diff) {
		return fmt.Sprintf("part:%s:diff:%d", p.ID, local-offset)
	}
	offset += len(p.Diff)
	if p.Output != "" {
		n := externalToolOutputCount(ext, p)
		if local < offset+n {
			i := local - offset
			b := base + ":out"
			if n > 1 {
				return b + ":" + strconv.Itoa(i)
			}
			return b
		}
		offset += n
	}
	if p.Error != "" {
		n := externalMultilineCount(p.Error)
		if local < offset+n {
			i := local - offset
			b := base + ":err"
			if n > 1 {
				return b + ":" + strconv.Itoa(i)
			}
			return b
		}
		offset += n
	}
	if isToolErrorPart(p) && local == offset {
		return base + ":tool-error"
	}
	return ""
}

func externalPartRowLocalIndex(ext *externalViewState, p *externalPart, id string) (int, bool) {
	if p == nil {
		return 0, false
	}
	if p.Type == "instructions" {
		for i, rid := range instructionsRowIDs(ext, p) {
			if rid == id {
				return i, true
			}
		}
		return 0, false
	}
	if p.Type == "compaction" {
		for i, rid := range compactionRowIDs(ext, p) {
			if rid == id {
				return i, true
			}
		}
		return 0, false
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		n := externalMultilineDisplayCount(ext, p, style.prefix, style.indent,
			externalMultilineDisplayText(p))
		return multilineIDIndex(style.baseID, n, id)
	}
	if p.Type != "tool" {
		return 0, false
	}
	base := "part:" + p.ID
	if id == base {
		return 0, true
	}
	if !externalToolDetailsOpen(ext, p) {
		return 0, false
	}
	offset := 1
	for di := range p.Diff {
		if id == fmt.Sprintf("part:%s:diff:%d", p.ID, di) {
			return offset + di, true
		}
	}
	offset += len(p.Diff)
	if p.Output != "" {
		n := externalToolOutputCount(ext, p)
		b := base + ":out"
		if i, ok := multilineIDIndex(b, n, id); ok {
			return offset + i, true
		}
		offset += n
	}
	if p.Error != "" {
		n := externalMultilineCount(p.Error)
		b := base + ":err"
		if i, ok := multilineIDIndex(b, n, id); ok {
			return offset + i, true
		}
		offset += n
	}
	if isToolErrorPart(p) && id == base+":tool-error" {
		return offset, true
	}
	return 0, false
}

// externalPartIDsUsePartPrefix reports whether every row ID rendered for the
// part starts with "part:<ID>" (optionally followed by ":suffix"). Multiline,
// tool, instructions/compaction and synthetic parts follow this form, which
// lets ID lookups reject unrelated light blocks before any layout work.
func externalPartIDsUsePartPrefix(p *externalPart) bool {
	if p == nil {
		return false
	}
	if _, ok := externalMultilineStyleFor(p); ok {
		return true
	}
	switch p.Type {
	case "tool", "instructions", "compaction", "synthetic":
		return true
	}
	return false
}

func multilineDisplayCountFromRowCount(ext *externalViewState, p *externalPart, rowCount int) int {
	n := rowCount
	if n < 0 {
		n = 0
	}
	if externalPartHasMeta(ext, p) {
		n--
		if n < 0 {
			n = 0
		}
	}
	return n
}

// externalPartRowIDAtWithCount resolves the row ID using the block's cached
// row count instead of re-wrapping the whole part.
func externalPartRowIDAtWithCount(ext *externalViewState, p *externalPart, local, rowCount int) string {
	if style, ok := externalMultilineStyleFor(p); ok {
		n := multilineDisplayCountFromRowCount(ext, p, rowCount)
		if local < 0 || local >= n {
			return ""
		}
		if n > 1 {
			return style.baseID + ":" + strconv.Itoa(local)
		}
		return style.baseID
	}
	return externalPartRowIDAt(ext, p, local)
}

// externalPartRowLocalIndexWithCount resolves a row ID within a block using the
// block's cached row count instead of re-wrapping the whole part.
func externalPartRowLocalIndexWithCount(ext *externalViewState, p *externalPart, id string, rowCount int) (int, bool) {
	if style, ok := externalMultilineStyleFor(p); ok {
		n := multilineDisplayCountFromRowCount(ext, p, rowCount)
		if n <= 0 {
			return 0, false
		}
		return multilineIDIndex(style.baseID, n, id)
	}
	return externalPartRowLocalIndex(ext, p, id)
}

func buildRowIDMap(rows []viewRowItem) map[string]int {
	if len(rows) == 0 {
		return nil
	}
	m := make(map[string]int, len(rows))
	for i := range rows {
		if _, exists := m[rows[i].ID]; exists == false {
			m[rows[i].ID] = i
		}
	}
	return m
}

func lastRawText(text string) string {
	if text == "" {
		return ""
	}
	if text[len(text)-1] == '\n' {
		return ""
	}
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		return text[i+1:]
	}
	return text
}

func appendMultilineBlockRows(b *externalRowBlock, p *externalPart, style externalMultilineStyle, suffix string) {
	parts := strings.Split(suffix, "\n")
	var footer viewRowItem
	hasFooter := len(b.rows) > 0 &&
		strings.HasSuffix(b.rows[len(b.rows)-1].Kind, "-meta")
	if hasFooter {
		footer = b.rows[len(b.rows)-1]
		b.rows = b.rows[:len(b.rows)-1]
	}
	oldCount := len(b.rows)
	if oldCount == 0 {
		oldCount = 1
		b.rows = []viewRowItem{{
			Row: 0, ID: style.baseID, Kind: style.kind, Text: style.prefix,
			Cells: []viewCell{{Text: style.prefix, Kind: style.kind, Cols: len(style.prefix)}},
			Hit:   &viewHitRegion{X: 0, Y: 0, Cols: len(style.prefix), Rows: 1},
		}}
	}
	newCount := oldCount + len(parts) - 1
	if oldCount == 1 && newCount > 1 {
		oldID := style.baseID
		newID := style.baseID + ":0"
		if b.rows[0].ID == oldID {
			b.rows[0].ID = newID
		}
		if b.idMap != nil {
			delete(b.idMap, oldID)
			b.idMap[newID] = 0
		}
	}
	newLastRaw := b.lastRaw + parts[0]
	lastIdx := oldCount - 1
	display := externalMultilineLine(style.prefix, style.indent, lastIdx, newLastRaw)
	r := &b.rows[lastIdx]
	r.Text = display
	r.Cells = []viewCell{{Text: display, Kind: style.kind, Cols: len(display)}}
	r.Hit = &viewHitRegion{X: 0, Y: lastIdx, Cols: len(display), Rows: 1}
	for j := 1; j < len(parts); j++ {
		idx := oldCount + j - 1
		raw := parts[j]
		disp := externalMultilineLine(style.prefix, style.indent, idx, raw)
		rid := style.baseID
		if newCount > 1 {
			rid = style.baseID + ":" + strconv.Itoa(idx)
		}
		b.rows = append(b.rows, viewRowItem{
			Row: idx, ID: rid, Kind: style.kind, Text: disp,
			Cells: []viewCell{{Text: disp, Kind: style.kind, Cols: len(disp)}},
			Hit:   &viewHitRegion{X: 0, Y: idx, Cols: len(disp), Rows: 1},
		})
		if b.idMap != nil {
			b.idMap[rid] = idx
		}
	}
	if hasFooter {
		i := len(b.rows)
		footer.Row = i
		if footer.Hit != nil {
			h := *footer.Hit
			h.Y = i
			footer.Hit = &h
		}
		b.rows = append(b.rows, footer)
		if b.idMap != nil && footer.ID != "" {
			b.idMap[footer.ID] = i
		}
	}
	if len(parts) > 1 {
		b.lastRaw = parts[len(parts)-1]
	} else {
		b.lastRaw = newLastRaw
	}
	b.rowCount = len(b.rows)
}

// externalMultilineRowDisplays expands one logical raw line into its wrapped
// display rows (plus the style prefix/indent for its logical line index).
func externalMultilineRowDisplays(ext *externalViewState, p *externalPart,
	style externalMultilineStyle, idx int, raw string) []string {
	display := externalMultilineLine(style.prefix, style.indent, idx, raw)
	if externalPartWrapsMessage(ext, p) {
		return wrapExternalMessageLine(display, ext.wrapCols)
	}
	return []string{display}
}

// externalMultilineInitTail records the row footprint of the current last
// logical line so a later streaming append only rebuilds that line's rows.
func externalMultilineInitTail(ext *externalViewState, p *externalPart,
	style externalMultilineStyle, b *externalRowBlock) {
	b.lastRaw = lastRawText(p.Text)
	b.lastRawIdx = strings.Count(p.Text, "\n")
	b.lastLineRows = len(externalMultilineRowDisplays(ext, p, style,
		b.lastRawIdx, b.lastRaw))
}

// appendWrappedMultilineBlockRows is the materialized incremental-append path
// for wrapped multiline blocks: replaces only the previous last logical line's
// rows with its updated wrap, appends new logical lines, and keeps earlier rows
// (and their IDs) untouched.
func appendWrappedMultilineBlockRows(b *externalRowBlock, p *externalPart,
	style externalMultilineStyle, ext *externalViewState, suffix string) {
	parts := strings.Split(suffix, "\n")
	var footer viewRowItem
	hasFooter := len(b.rows) > 0 &&
		strings.HasSuffix(b.rows[len(b.rows)-1].Kind, "-meta")
	if hasFooter {
		footer = b.rows[len(b.rows)-1]
		b.rows = b.rows[:len(b.rows)-1]
	}
	oldLen := len(b.rows)
	tailRows := b.lastLineRows
	if tailRows < 1 {
		tailRows = 1
	}
	if tailRows > oldLen {
		tailRows = oldLen
	}
	cut := oldLen - tailRows
	if b.idMap != nil {
		for _, r := range b.rows[cut:] {
			if r.ID != "" {
				delete(b.idMap, r.ID)
			}
		}
	}
	b.rows = b.rows[:cut]
	oldIdx := b.lastRawIdx
	newLastRaw := b.lastRaw + parts[0]
	displays := externalMultilineRowDisplays(ext, p, style, oldIdx, newLastRaw)
	extra := make([][]string, 0, len(parts)-1)
	total := cut + len(displays)
	for j := 1; j < len(parts); j++ {
		d := externalMultilineRowDisplays(ext, p, style, oldIdx+j, parts[j])
		extra = append(extra, d)
		total += len(d)
	}
	added := make([]viewRowItem, 0, total-cut)
	appendRow := func(text string) {
		idx := cut + len(added)
		rid := style.baseID
		if total > 1 {
			rid = fmt.Sprintf("%s:%d", style.baseID, idx)
		}
		added = append(added, viewRowItem{
			Row: idx, ID: rid, Kind: style.kind, Text: text,
			Cells: []viewCell{{Text: text, Kind: style.kind, Cols: len(text)}},
			Hit:   &viewHitRegion{X: 0, Y: idx, Cols: len(text), Rows: 1},
		})
	}
	for _, disp := range displays {
		appendRow(disp)
	}
	for _, ds := range extra {
		for _, disp := range ds {
			appendRow(disp)
		}
	}
	b.rows = append(b.rows, added...)
	if b.idMap != nil {
		for i := range added {
			b.idMap[added[i].ID] = cut + i
		}
	}
	if hasFooter {
		i := len(b.rows)
		footer.Row = i
		if footer.Hit != nil {
			h := *footer.Hit
			h.Y = i
			footer.Hit = &h
		}
		b.rows = append(b.rows, footer)
		if b.idMap != nil && footer.ID != "" {
			b.idMap[footer.ID] = i
		}
	}
	if len(parts) > 1 {
		b.lastRaw = parts[len(parts)-1]
		b.lastLineRows = len(extra[len(extra)-1])
	} else {
		b.lastRaw = newLastRaw
		b.lastLineRows = len(displays)
	}
	b.lastRawIdx = oldIdx + len(parts) - 1
	b.rowCount = len(b.rows)
}

// advanceWrappedMultilineBlockCount updates only the cached row count/tail
// metadata for a light (not materialized) wrapped streaming block.
func advanceWrappedMultilineBlockCount(b *externalRowBlock, p *externalPart,
	style externalMultilineStyle, ext *externalViewState, suffix string) {
	parts := strings.Split(suffix, "\n")
	oldIdx := b.lastRawIdx
	oldTail := b.lastLineRows
	if oldTail < 1 {
		oldTail = 1
	}
	newLastRaw := b.lastRaw + parts[0]
	newTail := len(externalMultilineRowDisplays(ext, p, style, oldIdx, newLastRaw))
	delta := newTail - oldTail
	lastRows := newTail
	for j := 1; j < len(parts); j++ {
		d := externalMultilineRowDisplays(ext, p, style, oldIdx+j, parts[j])
		delta += len(d)
		lastRows = len(d)
	}
	b.rowCount += delta
	if len(parts) > 1 {
		b.lastRaw = parts[len(parts)-1]
	} else {
		b.lastRaw = newLastRaw
	}
	b.lastRawIdx = oldIdx + len(parts) - 1
	b.lastLineRows = lastRows
}

// renderExternalPartRows renders one part into block-local rows (Row and
// Hit.Y are local indices; the cache offsets them when serving a snapshot).
// questionDisplayLines wraps question text to the pane width. Continuation
// rows keep full width by indenting under the host-drawn option/custom glyph
// (prefixCols columns) instead of extending past the pane edge.
func questionDisplayLines(ext *externalViewState, text string, prefixCols int) []string {
	if ext == nil || ext.wrapCols < 4 {
		return []string{text}
	}
	indent := strings.Repeat(" ", prefixCols)
	rawLines := splitNormalizedLines(text)
	out := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		out = append(out, wrapExternalMessagePrefixed(raw, ext.wrapCols, "", indent)...)
	}
	return out
}

func addQuestionBodyRows(ext *externalViewState,
	addLine func(id, kind, text string, actions []map[string]any),
	baseID string, q *externalQuestion) {
	if q == nil {
		return
	}
	addWrapped := func(id, kind, contKind, text string, prefixCols int) {
		lines := questionDisplayLines(ext, text, prefixCols)
		for i, line := range lines {
			rid := id
			rowKind := kind
			if i > 0 {
				rid = fmt.Sprintf("%s:%d", id, i)
				rowKind = contKind
			}
			addLine(rid, rowKind, line, nil)
		}
	}
	for fi, f := range q.Fields {
		if f.Header != "" {
			addWrapped(fmt.Sprintf("%s:h:%d", baseID, fi),
				"question-header", "question-header", f.Header, 0)
		}
		if f.Question != "" {
			addWrapped(fmt.Sprintf("%s:t:%d", baseID, fi),
				"question-text", "question-text", f.Question, 0)
		}
		for oi, o := range f.Options {
			label := o.Label
			if label == "" {
				label = o.Value
			}
			if o.Description != "" {
				label += ": " + o.Description
			}
			// Host draws a 2-cell selected/unselected radio glyph before the
			// option text, and continuation rows use question-text so the
			// glyph is not repeated on every wrapped line.
			addWrapped(fmt.Sprintf("%s:o:%d:%d", baseID, fi, oi),
				"question-option", "question-text", label, 2)
		}
		if f.Custom {
			addWrapped(fmt.Sprintf("%s:c:%d", baseID, fi),
				"question-custom", "question-text", "Your answer...", 2)
		}
	}
	addLine(baseID+":a", "question-actions", "[a]nswer  [s]kip", nil)
}

func renderExternalPartRows(ext *externalViewState, p *externalPart) []viewRowItem {
	rows := []viewRowItem{}
	addLine := func(id, kind, text string, actions []map[string]any) {
		r := viewRowItem{
			Row: len(rows), ID: id, Kind: kind, Text: text, Actions: actions,
			Cells: []viewCell{{Text: text, Kind: kind, X: 0, Cols: len(text)}},
			Hit:   &viewHitRegion{X: 0, Y: len(rows), Cols: len(text), Rows: 1},
		}
		rows = append(rows, r)
	}
	addMultiline := func(id, kind, prefix string, indent bool, text string, actions []map[string]any) {
		lines := externalMultilineDisplayLines(ext, p, prefix, indent, text)
		for i, display := range lines {
			rid := id
			if len(lines) > 1 {
				rid = fmt.Sprintf("%s:%d", id, i)
			}
			addLine(rid, kind, display, actions)
		}
	}
	if p == nil {
		return rows
	}
	if p.Type == "question-record" {
		status := p.questionStatus
		if status == "" {
			status = "cancelled"
		}
		qid := p.ID
		if p.question != nil && p.question.ID != "" {
			qid = "question-record:" + p.question.ID
		}
		addLine(qid, "question-record",
			"▣ Questions ("+status+")", nil)
		addQuestionBodyRows(ext, addLine, qid, p.question)
		return rows
	}
	mode := externalThinkingMode(ext)
	if p.Type == "reasoning" && mode != "full" {
		return rows
	}
	if p.Type == "synthetic" {
		text := syntheticDisplayText(p)
		if text != "" {
			addLine("part:"+p.ID, "note", text, nil)
		}
		if len(rows) > 0 {
			rows[0].Time = p.Time
		}
		return rows
	}
	if p.Type == "instructions" {
		base := "part:" + p.ID
		summary := instructionsSummaryLines(ext, p)
		details := instructionsDetailLines(ext, p)
		for i, text := range summary {
			if i == 0 {
				addLine(base, "instructions", text, nil)
			} else {
				addLine(fmt.Sprintf("%s:summary:%d", base, i), "note", text,
					nil)
			}
		}
		for i, text := range details {
			rid := base + ":detail"
			if len(details) > 1 {
				rid = fmt.Sprintf("%s:detail:%d", base, i)
			}
			addLine(rid, "note", text, nil)
		}
		if len(rows) > 0 {
			if instructionsHasDetails(p) {
				if externalInstructionsDetailsOpen(ext, p) {
					rows[0].ToolDetails = "open"
				} else {
					rows[0].ToolDetails = "closed"
				}
			}
			rows[0].Time = p.Time
		}
		return rows
	}
	if p.Type == "compaction" {
		base := "part:" + p.ID
		summary := compactionSummaryLines(ext, p)
		details := compactionDetailLines(ext, p)
		for i, text := range summary {
			if i == 0 {
				addLine(base, "compaction", text, nil)
			} else {
				addLine(fmt.Sprintf("%s:summary:%d", base, i), "note", text,
					nil)
			}
		}
		for i, text := range details {
			rid := base + ":detail"
			if len(details) > 1 {
				rid = fmt.Sprintf("%s:detail:%d", base, i)
			}
			addLine(rid, "note", text, nil)
		}
		if len(rows) > 0 {
			if compactionHasDetails(p) {
				if externalCompactionDetailsOpen(ext, p) {
					rows[0].ToolDetails = "open"
				} else {
					rows[0].ToolDetails = "closed"
				}
			}
			rows[0].Time = p.Time
		}
		return rows
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		text := externalMultilineDisplayText(p)
		if externalMarkdownMessageActive(ext, p, text) {
			mdRows := externalMarkdownDisplayRows(
				externalMarkdownMessageRendered(ext, p, text), "")
			for i, mdRow := range mdRows {
				rid := "part:" + p.ID
				if len(mdRows) > 1 {
					rid = rid + ":" + strconv.Itoa(i)
				}
				addLine(rid, style.kind, mdRow.Text, nil)
				rows[len(rows)-1].Spans = mdRow.Spans
				rows[len(rows)-1].Links = mdRow.Links
				rows[len(rows)-1].CodeLang = mdRow.CodeLang
				rows[len(rows)-1].CodeBlock = mdRow.CodeBlock
				rows[len(rows)-1].BlockCols = mdRow.BlockCols
				rows[len(rows)-1].CodePadCols = mdRow.CodePadCols
				rows[len(rows)-1].CodeLabel = mdRow.CodeLabel
			}
		} else {
			addMultiline("part:"+p.ID, style.kind, style.prefix, style.indent, text, nil)
		}
		if externalPartHasMeta(ext, p) {
			addLine("part:"+p.ID+":meta", externalMetaKind(p.Type), "", nil)
			if len(rows) > 0 {
				rows[len(rows)-1].Time = p.Time
			}
		} else if len(rows) > 0 {
			rows[0].Time = p.Time
		}
		return rows
	}
	switch p.Type {
	case "tool":
		if mode == "zen" {
			return rows
		}
		if p.Tool == "subagent" || p.Tool == "task" ||
			p.Tool == "subsession" {
			word := "Task"
			if p.Tool == "subsession" {
				word = "Subsession"
			}
			desc, agent := "", ""
			if in, ok := p.Input.(map[string]any); ok {
				desc = GetStr(in, "description")
				agent = GetStr(in, "agent")
				if agent == "" {
					agent = GetStr(in, "subagent_type")
				}
			}
			if desc == "" {
				desc = p.Description
			}
			if agent == "" {
				agent = "general"
			}
			label := word
			if desc != "" {
				label += ": " + desc
			}
			label += " (" + agent + " agent)"
			status := p.laneStatus
			if status == "" {
				status = p.Status
			}
			label += " " + externalLaneMark(status)
			addLine("part:"+p.ID, "tool", label, nil)
			if len(rows) > 0 {
				rows[0].Time = p.Time
			}
			return rows
		}
		summary := ""
		switch in := p.Input.(type) {
		case map[string]any:
			keys := []string{"filePath", "path", "command", "description", "query"}
			var bits []string
			for _, k := range keys {
				if v := GetStr(in, k); v != "" {
					bits = append(bits, k+"="+v)
				}
			}
			if len(bits) > 0 {
				summary = " " + strings.Join(bits, " ")
			}
		case string:
			if in != "" {
				summary = " " + TruncBytes(in, 80)
			}
		}
		head := p.Tool
		if summary != "" {
			if head != "" {
				head += summary
			} else {
				head = strings.TrimPrefix(summary, " ")
			}
		}
		if head == "" {
			head = "tool"
		}
		if p.Additions > 0 || p.Deletions > 0 {
			head += fmt.Sprintf(" (+%d -%d)", p.Additions, p.Deletions)
		}
		var actions []map[string]any
		if p.Path != "" {
			actions = []map[string]any{openFileAction(p.Path, p.Line)}
			if strings.Contains(head, p.Path) == false {
				head += " file=" + p.Path
				if p.Line > 1 {
					head += ":" + fmt.Sprintf("%d", p.Line)
				}
			}
		}
		head += externalToolMarkSuffix(p.Status, p.Error != "")
		addLine("part:"+p.ID, "tool", head, actions)
		if externalToolHasDetails(p) {
			if externalToolDetailsOpen(ext, p) {
				rows[0].ToolDetails = "open"
			} else {
				rows[0].ToolDetails = "closed"
			}
		}
		if !externalToolDetailsOpen(ext, p) {
			if len(rows) > 0 {
				rows[0].Time = p.Time
			}
			return rows
		}
		for di, dl := range p.Diff {
			dkind := "diff-" + dl.Kind
			if dl.Kind == "" {
				dkind = "diff-context"
			}
			var diffActions []map[string]any
			if p.Path != "" {
				line := dl.Line
				if line < 1 {
					line = p.Line
				}
				if line < 1 {
					line = 1
				}
				diffActions = []map[string]any{openFileAction(p.Path, line)}
			}
			addLine(fmt.Sprintf("part:%s:diff:%d", p.ID, di), dkind, dl.Text, diffActions)
		}
		if p.Output != "" {
			if externalToolOutputMarkdownActive(ext, p, p.Output) {
				mdRows := externalMarkdownDisplayRows(
					externalToolOutputRendered(ext, p, p.Output), "  ")
				for i, mdRow := range mdRows {
					rid := "part:" + p.ID + ":out"
					if len(mdRows) > 1 {
						rid = rid + ":" + strconv.Itoa(i)
					}
					addLine(rid, "tool-output", mdRow.Text, nil)
					rows[len(rows)-1].Spans = mdRow.Spans
					rows[len(rows)-1].Links = mdRow.Links
					rows[len(rows)-1].CodeLang = mdRow.CodeLang
					rows[len(rows)-1].CodeBlock = mdRow.CodeBlock
					rows[len(rows)-1].BlockCols = mdRow.BlockCols
					rows[len(rows)-1].CodePadCols = mdRow.CodePadCols
					rows[len(rows)-1].CodeLabel = mdRow.CodeLabel
				}
			} else {
				addMultiline("part:"+p.ID+":out", "tool-output", "  ", false,
					p.Output, nil)
			}
		}
		if p.Error != "" {
			addMultiline("part:"+p.ID+":err", "error", "  error: ", false, p.Error, nil)
		}
		if isToolErrorPart(p) {
			msg := toolErrorMessage(p)
			if msg == "" {
				msg = "tool failed"
			}
			label := "error"
			if p.Tool != "" {
				label = p.Tool + " error"
			}
			var errActions []map[string]any
			if p.Path != "" {
				errActions = []map[string]any{openFileAction(p.Path, p.Line)}
			} else {
				errActions = []map[string]any{
					withAdapterAction(map[string]any{"op": "focus", "session": ext.SessionID, "label": "Focus session"}, ext),
				}
			}
			addLine("part:"+p.ID+":tool-error", "tool-error", label+": "+msg, errActions)
		}
	}
	if len(rows) > 0 && p.Time != 0 {
		rows[0].Time = p.Time
	}
	return rows
}

// renderExternalTailRows renders permissions/questions/queued/placeholder
// rows plus the trailing status/reattach/error rows (block-local indices).
func renderExternalTailRows(ext *externalViewState, partsHaveRows bool) []viewRowItem {
	rows := []viewRowItem{}
	addLine := func(id, kind, text string, actions []map[string]any) {
		r := viewRowItem{
			Row: len(rows), ID: id, Kind: kind, Text: text, Actions: actions,
			Cells: []viewCell{{Text: text, Kind: kind, X: 0, Cols: len(text)}},
			Hit:   &viewHitRegion{X: 0, Y: len(rows), Cols: len(text), Rows: 1},
		}
		rows = append(rows, r)
	}
	if ext == nil {
		addLine("empty", "note", "(no output)", nil)
		return rows
	}
	for _, perm := range ext.Permissions {
		text := "Permission: " + perm.Action
		if len(perm.Resources) > 0 {
			text += " " + strings.Join(perm.Resources, " ")
		}
		text += " [id=" + perm.ID + "]"
		actions := []map[string]any{
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": perm.ID, "decision": "once", "label": "Allow once"}, ext),
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": perm.ID, "decision": "always", "label": "Always allow"}, ext),
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": perm.ID, "decision": "reject", "label": "Reject"}, ext),
		}
		addLine("permission:"+perm.ID, "permission", text, actions)
	}
	for _, q := range ext.Questions {
		text := "Question: " + q.ID
		if q.Title != "" {
			text = "Question: " + q.Title + " [id=" + q.ID + "]"
		}
		actions := []map[string]any{
			withAdapterAction(map[string]any{"op": "code-question", "session": ext.SessionID, "form_id": q.ID, "cancel": true, "label": "Skip"}, ext),
		}
		baseID := "question:" + q.ID
		addLine(baseID, "question", text, actions)
		if len(q.Fields) > 0 {
			addQuestionBodyRows(ext, addLine, baseID, &q)
		}
	}
	for _, q := range ext.Prompt.Queued {
		// Bred draws a pending steer as a normal right-aligned user message
		// with an hourglass on its date/meta line until the inbox delivers it.
		wp := &externalPart{Type: "user"}
		lines := externalMultilineDisplayLines(ext, wp, "", false, q.Text)
		base := "queued:" + q.InboxID
		for i, display := range lines {
			rid := base
			if len(lines) > 1 {
				rid = fmt.Sprintf("%s:%d", base, i)
			}
			addLine(rid, "user", display, nil)
		}
		addLine(base+":meta", "user-meta", "", nil)
		if len(rows) > 0 {
			rows[len(rows)-1].Time = q.Time
			rows[len(rows)-1].Pending = true
		}
	}
	/* A prompt submitted while a per-buffer container session is still
	 * starting is queued on the placeholder (todo 182). Show it immediately
	 * as the pending user message like Bred's optimistic send instead of an
	 * empty transcript while waiting for the session/events to attach. */
	if partsHaveRows == false && len(ext.Prompt.Queued) == 0 &&
		ext.Prompt.Active && ext.Prompt.Last != "" &&
		strings.HasPrefix(ext.SessionID, "pending-") {
		wp := &externalPart{Type: "user"}
		lines := externalMultilineDisplayLines(ext, wp, "", false, ext.Prompt.Last)
		base := "pending-prompt"
		for i, display := range lines {
			rid := base
			if len(lines) > 1 {
				rid = fmt.Sprintf("%s:%d", base, i)
			}
			addLine(rid, "user", display, nil)
		}
		addLine(base+":meta", "user-meta", "", nil)
		if len(rows) > 0 {
			rows[len(rows)-1].Pending = true
		}
	}
	if partsHaveRows == false && len(ext.Permissions) == 0 && len(ext.Questions) == 0 && len(ext.Prompt.Queued) == 0 {
		if ext.SessionID == "" && ext.Title == "" && ext.Agent == "" {
			addLine("empty", "note", "(no output)", nil)
		}
	}
	if ext.Reattach == "pending" {
		addLine("reattach", "note", "Reattaching "+ext.SessionID+"...", nil)
	}
	if ext.NetStale {
		addLine("net-stale", "note",
			"Network changed — restarting this Code container on the next prompt (interrupt to restart now)", nil)
	}
	statusText := "Status: " + ext.Status
	if ext.RetryAttempt > 0 || ext.RetryMessage != "" {
		statusText = fmt.Sprintf("🔁 retry %d", ext.RetryAttempt)
		if ext.RetryMessage != "" {
			statusText += ": " + ext.RetryMessage
		}
	}
	addLine("status", "status", statusText, nil)
	return rows
}

const (
	tailHashInit  uint64 = 14695981039346656037
	tailHashPrime uint64 = 1099511628211
)

func tailHashBytes(h uint64, s string) uint64 {
	h ^= uint64(len(s))
	h *= tailHashPrime
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= tailHashPrime
	}
	return h
}

func tailHashUint(h uint64, v uint64) uint64 {
	for i := 0; i < 8; i++ {
		h ^= v & 0xff
		h *= tailHashPrime
		v >>= 8
	}
	return h
}

func tailHashBool(h uint64, v bool) uint64 {
	if v {
		return tailHashUint(h, 1)
	}
	return tailHashUint(h, 0)
}

// externalTailHash fingerprints the non-transcript fields that can change the
// rendered tail rows (permissions/questions/queued prompts/status). It avoids
// building a large comparison string for every Code view on every snapshot.
func externalTailHash(e *externalViewState, partsHaveRows bool) uint64 {
	h := tailHashInit
	addStr := func(s string) { h = tailHashBytes(h, s) }
	addInt := func(v int64) { h = tailHashUint(h, uint64(v)) }
	addBool := func(v bool) { h = tailHashBool(h, v) }
	addBool(partsHaveRows)
	addStr(e.Adapter)
	addStr(e.AdapterID)
	addStr(e.BufferID)
	addStr(e.ContainerRef)
	addStr(e.SessionID)
	addStr(e.ParentSessionID)
	addStr(e.Lane)
	addStr(e.LaneKind)
	addStr(e.Title)
	addStr(e.Agent)
	addStr(e.Model)
	addStr(e.Provider)
	addStr(e.Variant)
	addStr(e.Status)
	addStr(e.Error)
	addStr(e.Reattach)
	addInt(int64(e.RetryAttempt))
	addStr(e.RetryMessage)
	addBool(e.NetStale)
	addBool(e.Prompt.Active)
	addStr(e.Prompt.Last)
	addStr(e.Prompt.LastID)
	addStr(e.Prompt.Blocked)
	addInt(int64(len(e.Prompt.Queued)))
	for _, q := range e.Prompt.Queued {
		addStr(q.InboxID)
		addStr(q.Text)
		addInt(q.Time)
	}
	addInt(int64(len(e.Permissions)))
	for _, p := range e.Permissions {
		addStr(p.ID)
		addStr(p.Action)
		addInt(int64(len(p.Resources)))
		for _, r := range p.Resources {
			addStr(r)
		}
		addInt(int64(len(p.Save)))
		for _, s := range p.Save {
			addStr(s)
		}
		addStr(p.CallID)
		addStr(fmt.Sprintf("%v", p.Metadata))
	}
	if e.PendingPermission != nil {
		addStr(e.PendingPermission.ID)
	} else {
		addStr("")
	}
	addInt(int64(len(e.Questions)))
	for _, q := range e.Questions {
		addStr(q.ID)
		addStr(q.Title)
		addStr(q.Session)
		addInt(int64(len(q.Fields)))
		for _, f := range q.Fields {
			addStr(f.Key)
			addStr(f.Header)
			addStr(f.Question)
			addInt(int64(len(f.Options)))
			for _, o := range f.Options {
				addStr(o.Value)
				addStr(o.Label)
				addStr(o.Description)
			}
		}
	}
	if e.PendingQuestion != nil {
		addStr(e.PendingQuestion.ID)
	} else {
		addStr("")
	}
	return h
}

func externalPartIndex(e *externalViewState, p *externalPart) (int, bool) {
	if e == nil || p == nil {
		return 0, false
	}
	if e.partIdx != nil {
		if idx, ok := e.partIdx[p.ID]; ok && idx >= 0 && idx < len(e.Parts) && e.Parts[idx] == p {
			return idx, true
		}
	}
	for i, q := range e.Parts {
		if q == p {
			if e.partIdx == nil {
				e.partIdx = make(map[string]int)
			}
			e.partIdx[p.ID] = i
			return i, true
		}
	}
	return 0, false
}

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

func (c *externalRenderCache) locate(idx int) (block int, local int, tail int) {
	partRows := c.partRows()
	if idx < partRows {
		i := sort.Search(len(c.blocks), func(i int) bool {
			return c.offsets[i+1] > idx
		})
		if i >= len(c.blocks) {
			i = len(c.blocks) - 1
		}
		if i < 0 {
			return -1, 0, -1
		}
		return i, idx - c.offsets[i], -1
	}
	return -1, 0, idx - partRows
}

func (e *externalViewState) lineAtPrepared(idx int) string {
	if e == nil || e.renderCache == nil {
		return ""
	}
	c := e.renderCache
	if idx < 0 || idx >= c.totalRows() {
		return ""
	}
	bi, li, ti := c.locate(idx)
	if bi >= 0 {
		b := &c.blocks[bi]
		if b.materialized == false {
			c.materializeBlock(e, bi)
		}
		if li >= 0 && li < len(b.rows) {
			return b.rows[li].Text
		}
		return ""
	}
	if ti >= 0 && ti < len(c.tailRows) {
		return c.tailRows[ti].Text
	}
	return ""
}

func (e *externalViewState) lineAt(idx int) string {
	if e == nil {
		return ""
	}
	e.ensureRender(false)
	return e.lineAtPrepared(idx)
}

func globalRowCopy(start, local int, r viewRowItem) viewRowItem {
	r.Row = start + local
	if r.Hit != nil {
		h := *r.Hit
		h.Y = r.Row
		r.Hit = &h
	}
	return r
}

func (e *externalViewState) rowsRange(start, count int) []viewRowItem {
	if e == nil || count <= 0 || start < 0 {
		return nil
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return nil
	}
	total := c.totalRows()
	if start >= total {
		return nil
	}
	end := start + count
	if end > total {
		end = total
	}
	out := make([]viewRowItem, 0, end-start)
	for idx := start; idx < end; idx++ {
		bi, li, ti := c.locate(idx)
		if bi >= 0 {
			b := &c.blocks[bi]
			if b.materialized == false {
				c.materializeBlock(e, bi)
			}
			if li >= 0 && li < len(b.rows) {
				out = append(out, globalRowCopy(c.offsets[bi], li, b.rows[li]))
			}
			continue
		}
		if ti >= 0 && ti < len(c.tailRows) {
			out = append(out, globalRowCopy(c.partRows(), ti, c.tailRows[ti]))
		}
	}
	return out
}

func (e *externalViewState) allRowsLines() ([]viewRowItem, []string) {
	if e == nil {
		if e == nil {
			rows := []viewRowItem{{
				Row: 0, ID: "empty", Kind: "note", Text: "(no output)",
				Cells: []viewCell{{Text: "(no output)", Kind: "note", Cols: 11}},
				Hit:   &viewHitRegion{X: 0, Y: 0, Cols: 11, Rows: 1},
			}}
			return rows, []string{"(no output)"}
		}
	}
	e.ensureRenderFull()
	c := e.renderCache
	if c == nil {
		return nil, []string{""}
	}
	if c.flatValid {
		return c.flatRows, c.flatLines
	}
	total := c.totalRows()
	rows := make([]viewRowItem, 0, total)
	for bi := range c.blocks {
		b := &c.blocks[bi]
		if b.materialized == false {
			c.materializeBlock(e, bi)
		}
		start := c.offsets[bi]
		for li := range b.rows {
			rows = append(rows, globalRowCopy(start, li, b.rows[li]))
		}
	}
	tailStart := c.partRows()
	for ti := range c.tailRows {
		rows = append(rows, globalRowCopy(tailStart, ti, c.tailRows[ti]))
	}
	lines := make([]string, len(rows))
	for i := range rows {
		lines[i] = rows[i].Text
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	c.flatRows = rows
	c.flatLines = lines
	c.flatValid = true
	return rows, lines
}

func (e *externalViewState) findRowIndexByID(id string) (int, bool) {
	if e == nil || id == "" {
		return 0, false
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return 0, false
	}
	// Fast path for part-prefixed row IDs (part:<partID>[:suffix]): resolve
	// the longest matching part ID through the part index instead of walking
	// every transcript block. This keeps deep selected-row snapshots O(1).
	if strings.HasPrefix(id, "part:") && e.partIdx != nil {
		rest := id[len("part:"):]
		for rest != "" {
			if idx, ok := e.partIdx[rest]; ok && idx >= 0 &&
				idx < len(e.Parts) && idx < len(c.blocks) {
				p := e.Parts[idx]
				b := &c.blocks[idx]
				if p != nil && b.part == p && externalPartIDsUsePartPrefix(p) {
					if b.materialized && b.idMap != nil {
						if li, ok := b.idMap[id]; ok && li < b.rowCount {
							return c.offsets[idx] + li, true
						}
					}
					if li, ok := externalPartRowLocalIndexWithCount(
						e, p, id, b.rowCount); ok && li < b.rowCount {
						return c.offsets[idx] + li, true
					}
				}
			}
			colon := strings.LastIndexByte(rest, ':')
			if colon <= 0 {
				break
			}
			rest = rest[:colon]
		}
	}
	for bi := range c.blocks {
		b := &c.blocks[bi]
		if b.part == nil {
			continue
		}
		if b.materialized && b.idMap != nil {
			if li, ok := b.idMap[id]; ok && li < b.rowCount {
				return c.offsets[bi] + li, true
			}
		}
		if externalPartIDsUsePartPrefix(b.part) && b.part.ID != "" {
			base := "part:" + b.part.ID
			if id != base && !strings.HasPrefix(id, base+":") {
				continue
			}
		}
		if li, ok := externalPartRowLocalIndexWithCount(e, b.part, id, b.rowCount); ok && li < b.rowCount {
			return c.offsets[bi] + li, true
		}
	}
	tailStart := c.partRows()
	if c.tailIDMap != nil {
		if li, ok := c.tailIDMap[id]; ok {
			return tailStart + li, true
		}
	}
	for li := range c.tailRows {
		if c.tailRows[li].ID == id {
			return tailStart + li, true
		}
	}
	return 0, false
}

func (e *externalViewState) rowIDAt(idx int) string {
	if e == nil {
		return ""
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return ""
	}
	if idx < 0 || idx >= c.totalRows() {
		return ""
	}
	bi, li, ti := c.locate(idx)
	if bi >= 0 {
		b := &c.blocks[bi]
		if b.materialized && li >= 0 && li < len(b.rows) {
			return b.rows[li].ID
		}
		if b.part != nil {
			return externalPartRowIDAtWithCount(e, b.part, li, b.rowCount)
		}
		return ""
	}
	if ti >= 0 && ti < len(c.tailRows) {
		return c.tailRows[ti].ID
	}
	return ""
}

// selectionIndexLight resolves the row cursor/selection without materializing
// rows. It mirrors rowSelectionIndex(rows) semantics exactly.
func (e *externalViewState) selectionIndexLight() (int, string, bool) {
	if e == nil {
		return 0, "", false
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return 0, "", false
	}
	n := c.totalRows()
	if n <= 0 {
		return 0, "", false
	}
	idx := 0
	foundID := ""
	if e.rowSelectedID != "" {
		if i, ok := e.findRowIndexByID(e.rowSelectedID); ok {
			idx = i
			foundID = e.rowSelectedID
		} else {
			idx = e.rowCursor
		}
	} else {
		idx = e.rowCursor
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
		foundID = ""
	}
	if foundID != "" {
		return idx, foundID, true
	}
	return idx, e.rowIDAt(idx), true
}

func (e *externalViewState) selectionIndex() (int, bool) {
	idx, _, ok := e.selectionIndexLight()
	return idx, ok
}

func (e *externalViewState) markSelectionChanged() {
	if e == nil {
		return
	}
	e.viewGen++
}

func (e *externalViewState) dropMaterializedCache() {
	if e == nil || e.renderCache == nil {
		return
	}
	c := e.renderCache
	for i := range c.blocks {
		b := &c.blocks[i]
		if b.materialized || b.rows != nil || b.idMap != nil {
			b.materialized = false
			b.rows = nil
			b.idMap = nil
			c.light = append(c.light, i)
		}
	}
	if c.flatRows != nil || c.flatLines != nil {
		c.flatValid = false
		c.flatRows = nil
		c.flatLines = nil
	}
}

func (e *externalViewState) materializedCacheRows() int {
	if e == nil || e.renderCache == nil {
		return 0
	}
	c := e.renderCache
	total := 0
	for i := range c.blocks {
		if c.blocks[i].materialized {
			total += len(c.blocks[i].rows)
		}
	}
	total += len(c.flatRows)
	return total
}

func externalSurfaceActionsUncached(ext *externalViewState) []map[string]any {
	if ext == nil {
		return nil
	}
	actions := []map[string]any{
		withAdapterAction(map[string]any{"op": "code-prompt", "session": ext.SessionID, "label": "Prompt"}, ext),
		withAdapterAction(map[string]any{"op": "code-steer", "session": ext.SessionID, "label": "Steer"}, ext),
		withAdapterAction(map[string]any{"op": "code-interrupt", "session": ext.SessionID, "label": "Interrupt"}, ext),
	}
	if ext.PendingPermission != nil {
		p := ext.PendingPermission
		actions = append(actions,
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": p.ID, "decision": "once", "label": "Allow once"}, ext),
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": p.ID, "decision": "reject", "label": "Reject"}, ext),
		)
	}
	if ext.PendingQuestion != nil {
		q := ext.PendingQuestion
		actions = append(actions, withAdapterAction(map[string]any{"op": "code-question", "session": ext.SessionID, "form_id": q.ID, "label": "Answer question"}, ext))
	}
	if p := findOpenPart(ext); p != nil && p.Path != "" {
		actions = append(actions, openFileAction(p.Path, p.Line))
	}
	return actions
}

func (e *externalViewState) surfaceActionsCached() []map[string]any {
	if e == nil {
		return nil
	}
	e.ensureRender(false)
	c := e.renderCache
	if c != nil && c.actionsVer == e.viewGen && c.actions != nil {
		return c.actions
	}
	actions := externalSurfaceActionsUncached(e)
	if c != nil {
		c.actions = actions
		c.actionsVer = e.viewGen
	}
	return actions
}
