package logic

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	SLICE_MAX_ARGS    = 4
	SLICE_MAX_EFFECTS = 12
	SLICE_MAX_DIFFS   = 32
	SLICE_UNDO_MAX    = 256
	// SLICE_UNDO_MAX_BYTES bounds total retained undo+redo snapshot text per
	// buffer (text byte length, excluding struct metadata). Local edits store
	// full-text snapshots for undo, so without a byte cap a 10 MiB buffer
	// edited repeatedly could retain 256 * 10 MiB. Oldest snapshots are
	// dropped from the undo stack first, then redo, while always keeping at
	// least the newest snapshot even if that single text exceeds the budget.
	SLICE_UNDO_MAX_BYTES = 16 << 20
)

type SliceEventType int

const (
	SLICE_EVENT_OPEN SliceEventType = iota
	SLICE_EVENT_KEY
	SLICE_EVENT_TYPE
	SLICE_EVENT_SAVE
	SLICE_EVENT_RESIZE
	SLICE_EVENT_INJECT
	SLICE_EVENT_COMMAND
	SLICE_EVENT_QUIT
)

type SliceEvent struct {
	Type  SliceEventType
	S1    string
	HasS1 bool
	S2    string
	S3    string
	S4    string
	I1    int
	I2    int
	// U is the optional Bred-style universal argument carried by key events
	// (C-u C-f => 4). Zero/one means the normal single use.
	U    int
	Args []string
}

type ValueKind int

const (
	ValueString ValueKind = iota
	ValueInt
	ValueAtom
)

type Value struct {
	Kind ValueKind
	S    string
	I    int
}

type Effect struct {
	Name string
	Args []Value
}

type Diff struct {
	Key string
	Old Value
	New Value
}

type SliceResult struct {
	OK              bool
	Error           string
	ErrorCode       string
	Command         string
	Effects         []Effect
	Diffs           []Diff
	Clipboard       string
	ClipboardAction string
	// SkipTextDiffs omits large buffer.<name>.text old/new payloads when the
	// caller (service protocol apply) only uses the resulting view. Scenario/
	// protocol trace paths leave it false to preserve canonical diffs.
	SkipTextDiffs bool
}

type UndoEntry struct {
	Text       string
	Point      int
	Modified   bool
	HasMark    bool
	Mark       int
	MarkActive bool
	// StreamSuffixLen is runtime-only output-buffer metadata (todo 154): the
	// byte length of trailing streamed output captured in Text, so undo/redo
	// can replace it with the current live output suffix without duplication.
	StreamSuffixLen int
	// Store captures a piece-table buffer snapshot cheaply (shared immutable
	// orig/add bytes + copied piece list) for large service buffers.
	Store *textStoreSnapshot
}

type Buffer struct {
	Name string
	// Cwd is this buffer's absolute current working directory (every buffer has
	// one; there is no context-wide workspace root fallback). AbsPath is the
	// absolute file path for file-backed / saved editable buffers; Name keeps
	// the display/path-attempt form used by canonical state fixtures.
	Cwd        string
	AbsPath    string
	Text       string
	Point      int
	HasMark    bool
	Mark       int
	MarkActive bool
	Modified   bool
	// Overwrite is the transient insert/overwrite editing mode for this
	// buffer (Bred Cmd "toggle overwrite" / Insert). It is per-buffer runtime
	// state, never part of canonical v0 state/frame/trace or restore files.
	Overwrite bool
	// Transient marks a non-file-backed editable buffer (shell/compile output
	// views, todo 154). It carries editable text/point/mark/undo state but has
	// no file path or disk save semantics; saveInto rejects it with
	// not_file_buffer and it is never registered in SliceCore.Buffers.
	Transient bool
	// StreamSuffixLen is runtime-only output-buffer metadata (todo 154): byte
	// length of trailing streamed output appended after the last user edit.
	// It is never persisted and is zero for file-backed buffers.
	StreamSuffixLen int
	// modifiedOnDisk is runtime-only view/status metadata (not persisted in
	// canonical .state/.frame/.trace or restore files): set by the service
	// file watcher when the workspace file stat differs from the buffer's last
	// open/save/save-as/revert baseline.
	modifiedOnDisk bool
	ID             int
	Mode           string
	Undo           []UndoEntry
	Redo           []UndoEntry
	// lineStarts holds byte offsets of every line start (starts[0] == 0 and
	// one entry after each '\n'). It is bounded O(lines) and updated
	// incrementally for local edits so snapshots, views, and cursor/line
	// queries do not rescan or re-split the whole text per view/row/query.
	lineStarts []int
	// textGen is a lightweight monotonic generation for actual text-content
	// changes (buffer creation starts at 1; replaceTextRange/setText bump it
	// only when content changes). Service windowed content_revision compares
	// this instead of rescanning/comparing full text on large buffers.
	// lastEditLine is the 0-based line of the start offset of the most recent
	// content mutation (used as the dirty_from_line hint).
	textGen      int
	lastEditLine int
	// Single-entry cursor line/column memo for repeated pointLineCol calls
	// across the view/frame/surface builders of one snapshot.
	colCachePoint int
	colCacheLine  int
	colCacheCol   int
	colCacheValid bool
	// store switches large editable buffers to a piece table so local service
	// edits avoid rebuilding the whole string (Text stays the small-buffer /
	// restore-time backing string; production text reads use text()).
	store *textStore
}

type SliceCore struct {
	WorkRoot    string
	samplesRoot string
	homeRoot    string
	Buffers     []*Buffer
	Current     int
	NextID      int
	Cols        int
	Rows        int
	Echo        string
	// echoTouch increments on every echoSet call so user input can clear a
	// stale echo unless the handler explicitly set (or reasserted) it.
	echoTouch        uint64
	PromptActive     bool
	PromptKind       string
	PromptText       string
	PromptCursor     int
	SearchActive     bool
	SearchFailed     bool
	SearchOrigin     int
	SearchAnchor     int
	SearchBackward   bool
	SearchHasMatch   bool
	SearchMatchStart int
	SearchMatchEnd   int
	// Last completed search query (Enter / keep-point exit); pressing C-s or
	// C-r again with an empty active prompt recalls it like Electron Bred.
	SearchLastNeedle       string
	QueryReplaceActive     bool
	QueryReplaceStage      string
	QueryReplaceFrom       string
	QueryReplaceTo         string
	QueryReplaceMatchStart int
	QueryReplaceMatchEnd   int
	Quit                   bool
	// Editable region kill-ring state (bounded; not part of canonical state).
	KillRing      []string
	KillRingBytes int
	LastKillLine  bool
	LastYank      bool
	// Runtime-only dabbrev completion cycle state (not serialized/restored).
	CompleteActive    bool
	CompleteBuf       *Buffer
	CompleteWord      string
	CompleteOrig      int
	CompleteSuffixLen int
	CompleteTries     []string
}

func sliceNew(workRoot string) *SliceCore {
	return &SliceCore{
		WorkRoot:   workRoot,
		Current:    -1,
		NextID:     1,
		Cols:       80,
		Rows:       24,
		PromptKind: "minibuffer",
	}
}

/* ------------------------------------------------------------------------- */
/* Value and result helpers */

func valString(s string) Value { return Value{Kind: ValueString, S: s} }
func valAtom(s string) Value   { return Value{Kind: ValueAtom, S: s} }
func valInt(n int) Value       { return Value{Kind: ValueInt, I: n} }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func valueEqual(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == ValueInt {
		return a.I == b.I
	}
	return a.S == b.S
}

func addEffect(res *SliceResult, name string) *Effect {
	if len(res.Effects) >= SLICE_MAX_EFFECTS {
		return nil
	}
	res.Effects = append(res.Effects, Effect{Name: TruncBytes(name, 47)})
	return &res.Effects[len(res.Effects)-1]
}

func effectArg(e *Effect, v Value) {
	if e != nil && len(e.Args) < 6 {
		e.Args = append(e.Args, v)
	}
}

func resultDiff(res *SliceResult, key string, oldv, newv Value) {
	if res.SkipTextDiffs && strings.HasSuffix(key, ".text") {
		return
	}
	if valueEqual(oldv, newv) {
		return
	}
	if len(res.Diffs) >= SLICE_MAX_DIFFS {
		return
	}
	res.Diffs = append(res.Diffs, Diff{Key: TruncBytes(key, 191), Old: oldv, New: newv})
}

func setCommand(res *SliceResult, name string) {
	res.Command = TruncBytes(name, 63)
}

func failResult(res *SliceResult, msg string) {
	res.OK = false
	res.Error = TruncBytes(msg, 255)
}

/* ------------------------------------------------------------------------- */
/* Filesystem helpers */

func isAlphaASCII(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func relPathOK(p string) bool {
	if p == "" || p[0] == '/' {
		return false
	}
	if len(p) >= 2 && isAlphaASCII(p[0]) && p[1] == ':' {
		return false
	}
	for i := 0; i < len(p); {
		segStart := i
		for i < len(p) && p[i] != '/' {
			i++
		}
		if i-segStart == 2 && p[segStart] == '.' && p[segStart+1] == '.' {
			return false
		}
		if i < len(p) && p[i] == '/' {
			i++
		}
	}
	return true
}

// pathAttemptOK validates only syntactic safety (non-empty, no NUL/control
// bytes, no Windows drive prefix). Absolute paths and `..` are allowed: access
// is controlled by OS permissions, filesystem mounts and container mounts, not
// by an app-level workspace allow-list.
func pathAttemptOK(p string) bool {
	if p == "" || servicePathHasControl(p) {
		return false
	}
	if len(p) >= 2 && isAlphaASCII(p[0]) && p[1] == ':' {
		return false
	}
	// `~user` is not a HOME path attempt (only bare `~` / `~/...` expand).
	if strings.HasPrefix(p, "~") && p != "~" && !strings.HasPrefix(p, "~/") {
		return false
	}
	// Reject URL/file/alien scheme escapes (colon before the first slash)
	// while preserving the bounded `home:` alias and leading `:` workspace
	// form that host prompts normalize before submission.
	if colon := strings.IndexByte(p, ':'); colon > 0 {
		if slash := strings.IndexByte(p, '/'); slash < 0 || colon < slash {
			if !strings.HasPrefix(p, "home:") {
				return false
			}
		}
	}
	return true
}

// normalizeAttemptPath trims and normalizes a user path attempt while
// preserving absolute paths and `..`. Degenerate base targets are rejected.
func normalizeAttemptPath(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if !pathAttemptOK(raw) {
		return "", false
	}
	clean := filepath.ToSlash(filepath.Clean(raw))
	if clean == "" || clean == "." || clean == "/" {
		return "", false
	}
	return clean, true
}

// resolveWorkPath maps a path attempt to the absolute OS path used for access.
// Absolute paths and leading `~`/`~/` HOME attempts are used as-is; relative
// paths (including `..`) resolve base on workRoot.
func resolveWorkPath(workRoot, p string) string {
	if expanded, ok := expandHomePathAttempt(p); ok {
		p = expanded
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if workRoot == "" {
		workRoot = "."
	}
	abs, err := filepath.Abs(workRoot)
	if err != nil {
		abs = filepath.Clean(workRoot)
	}
	return filepath.Clean(filepath.Join(abs, filepath.FromSlash(p)))
}

func sliceSafeRelPath(p string) bool {
	if p == "" || p[0] == '/' {
		return false
	}
	for i := 0; i < len(p); {
		segStart := i
		for i < len(p) && p[i] != '/' {
			i++
		}
		if i-segStart == 2 && p[segStart] == '.' && p[segStart+1] == '.' {
			return false
		}
		if i < len(p) && p[i] == '/' {
			i++
		}
	}
	return true
}

// workspaceConfineTarget maps a symlink target that lies under the workspace
// alias path (when the launch cwd itself goes through a symlink) onto rootReal.
func workspaceConfineTarget(rootReal, baseAbs, target string) (string, bool) {
	target = filepath.Clean(target)
	if pathInsideRoot(rootReal, target) {
		return target, true
	}
	if baseAbs != rootReal && pathInsideRoot(baseAbs, target) {
		rel, err := filepath.Rel(baseAbs, target)
		if err == nil {
			mapped := filepath.Clean(filepath.Join(rootReal, rel))
			if pathInsideRoot(rootReal, mapped) {
				return mapped, true
			}
		}
	}
	return "", false
}

// workspaceConfineOK is kept as a syntax-only compatibility helper after todo
// 075 removed app-level workspace path confinement. It no longer resolves or
// compares against workRoot; absolute paths, `..` and symlinks are attempted
// using normal OS semantics.
func workspaceConfineOK(workRoot, rel string) bool {
	return pathAttemptOK(rel)
}

func joinPath(root, rel string) string {
	if root == "" {
		return rel
	}
	return root + "/" + rel
}

func joinRel(root, rel string) string {
	return root + "/" + rel
}

func mkdirP(path string) {
	_ = os.MkdirAll(path, 0777)
}

func readFileAbs(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func readFileRel(root, rel string) (string, bool) {
	if !pathAttemptOK(rel) {
		return "", false
	}
	return readFileAbs(resolveWorkPath(root, rel))
}

func writeFileRel(root, rel, text string) error {
	_, _, err := writeSaveFileAtomic(root, rel, text)
	return err
}

func mkdirParentOf(file string) {
	slash := strings.LastIndexByte(file, '/')
	if slash <= 0 {
		return
	}
	mkdirP(file[:slash])
}

func writeAbs(path, content string) error {
	mkdirParentOf(path)
	return os.WriteFile(path, []byte(content), 0666)
}

func workInit(workArg *string) (string, bool, error) {
	if workArg != nil {
		work := *workArg
		mkdirP(work)
		return work, false, nil
	}
	work, err := os.Getwd()
	if err != nil {
		return "", false, err
	}
	return filepath.Clean(work), false, nil
}

func workCleanup(work string, temp bool) {
	if temp && work != "" {
		_ = os.RemoveAll(work)
	}
}

/* ------------------------------------------------------------------------- */
/* Buffer helpers */

func curBuf(core *SliceCore) *Buffer {
	if core == nil || core.Current < 0 || core.Current >= len(core.Buffers) {
		return nil
	}
	return core.Buffers[core.Current]
}

func findBuffer(core *SliceCore, name string) int {
	for i, b := range core.Buffers {
		if b.Name == name {
			return i
		}
	}
	return -1
}

// bufferNameUsed reports whether another buffer already uses name. Buffer
// names are the canonical identity in restore files and view/domain refs, so
// callers that open or rename buffers must keep them unique.
func bufferNameUsed(core *SliceCore, name string, excludeID int) bool {
	if core == nil || name == "" {
		return false
	}
	for _, b := range core.Buffers {
		if b == nil || b.ID == excludeID {
			continue
		}
		if b.Name == name {
			return true
		}
	}
	return false
}

// uniqueBufferName returns desired when unused by another buffer, otherwise a
// deterministic suffixed display name ("desired-2", "desired-3", ...).
func uniqueBufferName(core *SliceCore, desired string, excludeID int) string {
	if !bufferNameUsed(core, desired, excludeID) {
		return desired
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d", desired, n)
		if !bufferNameUsed(core, candidate, excludeID) {
			return candidate
		}
	}
}

func pushSnapshot(stack *[]UndoEntry, entry UndoEntry) {
	if len(*stack) >= SLICE_UNDO_MAX {
		copy((*stack)[:], (*stack)[1:])
		(*stack)[len(*stack)-1] = UndoEntry{}
		*stack = (*stack)[:len(*stack)-1]
	}
	*stack = append(*stack, entry)
}

func snapshotOf(b *Buffer) UndoEntry {
	entry := UndoEntry{
		Point:           b.Point,
		Modified:        b.Modified,
		HasMark:         b.HasMark,
		Mark:            b.Mark,
		MarkActive:      b.MarkActive,
		StreamSuffixLen: b.StreamSuffixLen,
	}
	if b.store != nil {
		entry.Store = b.store.snapshot()
	} else {
		entry.Text = b.text()
	}
	return entry
}

func undoEntryBytes(entry UndoEntry) int {
	if entry.Store != nil {
		return entry.Store.length
	}
	return len(entry.Text)
}

func undoStackBytes(stack []UndoEntry) int {
	total := 0
	for _, entry := range stack {
		total += undoEntryBytes(entry)
	}
	return total
}

// trimUndoBudget enforces SLICE_UNDO_MAX_BYTES across both undo and redo
// stacks for one buffer, zeroing dropped entries so their snapshot strings
// become collectable.
func trimUndoBudget(b *Buffer) {
	total := undoStackBytes(b.Undo) + undoStackBytes(b.Redo)
	for total > SLICE_UNDO_MAX_BYTES && len(b.Undo)+len(b.Redo) > 1 {
		if len(b.Undo) > 0 {
			total -= undoEntryBytes(b.Undo[0])
			b.Undo[0] = UndoEntry{}
			b.Undo = b.Undo[1:]
		} else {
			total -= undoEntryBytes(b.Redo[0])
			b.Redo[0] = UndoEntry{}
			b.Redo = b.Redo[1:]
		}
	}
}

func pushUndo(b *Buffer) {
	pushSnapshot(&b.Undo, snapshotOf(b))
	b.Redo = nil
	trimUndoBudget(b)
}

func createBuffer(core *SliceCore, name, text string) *Buffer {
	b := &Buffer{
		Name:         name,
		Text:         text,
		ID:           core.NextID,
		Mode:         "text",
		lineStarts:   buildLineStarts(text),
		textGen:      1,
		lastEditLine: 0,
	}
	core.NextID++
	core.Buffers = append(core.Buffers, b)
	return b
}

/* ------------------------------------------------------------------------- */
/* Incremental per-buffer line index */

func buildLineStarts(text string) []int {
	starts := make([]int, 1, 1)
	starts[0] = 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func (b *Buffer) ensureLineStarts() []int {
	if len(b.lineStarts) == 0 {
		b.lineStarts = buildLineStarts(b.text())
	}
	return b.lineStarts
}

func (b *Buffer) lineCount() int {
	return len(b.ensureLineStarts())
}

func lineOffsetIn(starts []int, pos int) (int, int) {
	lo, hi := 0, len(starts)
	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		if starts[mid] <= pos {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo, starts[lo]
}

func firstLineStartAfter(starts []int, offset int) int {
	lo, hi := 0, len(starts)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if starts[mid] <= offset {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

func (b *Buffer) lineOfOffset(pos int) (int, int) {
	length := b.textLen()
	if pos < 0 {
		pos = 0
	}
	if pos > length {
		pos = length
	}
	return lineOffsetIn(b.ensureLineStarts(), pos)
}

// lineSlice returns the text of line lineIndex without its trailing '\n'.
// Out-of-range lines yield "". Semantics match the previous byte scan for
// empty buffers, trailing newlines, UTF-8, tabs, CRLF, and controls.
func (b *Buffer) lineSlice(lineIndex int) string {
	if lineIndex < 0 {
		lineIndex = 0
	}
	starts := b.ensureLineStarts()
	if lineIndex >= len(starts) {
		return ""
	}
	start := starts[lineIndex]
	length := b.textLen()
	end := length
	if lineIndex+1 < len(starts) {
		end = starts[lineIndex+1] - 1
	}
	if start > length {
		start = length
	}
	if end < start {
		end = start
	}
	return b.textSlice(start, end)
}

func (b *Buffer) lineStartAt(pos int) int {
	if pos < 0 {
		pos = 0
	}
	if length := b.textLen(); pos > length {
		pos = length
	}
	_, start := b.lineOfOffset(pos)
	return start
}

func (b *Buffer) lineEndAt(pos int) int {
	if pos < 0 {
		pos = 0
	}
	length := b.textLen()
	if pos > length {
		pos = length
	}
	line, _ := b.lineOfOffset(pos)
	starts := b.ensureLineStarts()
	if line+1 < len(starts) {
		return starts[line+1] - 1
	}
	return length
}

// pointLineCol returns zero-based line and UTF-8 step column for byte offset
// point. Column counting preserves the legacy utf8CpNext semantics for
// invalid UTF-8/control bytes. Repeated queries for the same point reuse a
// one-entry memo; text changes invalidate it.
func (b *Buffer) pointLineCol(point int) (int, int) {
	length := b.textLen()
	if point < 0 {
		point = 0
	}
	if point > length {
		point = length
	}
	if b.colCacheValid && b.colCachePoint == point {
		return b.colCacheLine, b.colCacheCol
	}
	line, lineStart := b.lineOfOffset(point)
	p := lineStart
	col := 0
	if b.store == nil {
		text := b.text()
		for p < point && p < length {
			if text[p] < utf8.RuneSelf {
				p++
				col++
				continue
			}
			p = utf8CpNext(text, length, p)
			col++
		}
	} else {
		text := b.textSlice(lineStart, point)
		rel := 0
		limit := len(text)
		for rel < limit {
			if text[rel] < utf8.RuneSelf {
				rel++
				col++
				continue
			}
			rel = utf8CpNext(text, limit, rel)
			col++
		}
	}
	b.colCachePoint = point
	b.colCacheLine = line
	b.colCacheCol = col
	b.colCacheValid = true
	return line, col
}

func (b *Buffer) lineColToOffset(line1, col1 int) int {
	if line1 < 1 {
		line1 = 1
	}
	if col1 < 1 {
		col1 = 1
	}
	length := b.textLen()
	starts := b.ensureLineStarts()
	idx := line1 - 1
	if idx >= len(starts) {
		return length
	}
	lineStart := starts[idx]
	lineEnd := length
	if idx+1 < len(starts) && starts[idx+1] > 0 {
		lineEnd = starts[idx+1] - 1
	}
	if lineEnd < lineStart {
		lineEnd = lineStart
	}
	text := b.textSlice(lineStart, lineEnd)
	pos := 0
	col := 1
	for pos < len(text) && text[pos] != '\n' && col < col1 {
		pos = utf8CpNext(text, len(text), pos)
		col++
	}
	if pos > len(text) {
		pos = len(text)
	}
	return lineStart + pos
}

func (b *Buffer) invalidatePointCache() {
	b.colCacheValid = false
}

// updateLineStartsForReplace updates line starts incrementally for replacing
// oldText[start:end] with repl. Only line starts after start are touched:
// starts in the replaced range are removed, newline starts in repl inserted,
// and kept tail starts shifted by the byte length delta.
func (b *Buffer) updateLineStartsForReplace(oldText string, start, end int, repl string) {
	starts := b.ensureLineStarts()
	line, _ := lineOffsetIn(starts, start)
	prefixLen := line + 1
	keepStart := firstLineStartAfter(starts, end)
	newLines := 0
	for i := 0; i < len(repl); i++ {
		if repl[i] == '\n' {
			newLines++
		}
	}
	keepCount := len(starts) - keepStart
	newLen := prefixLen + newLines + keepCount
	delta := len(repl) - (end - start)
	var out []int
	if cap(starts) >= newLen {
		oldStarts := starts
		oldLen := len(oldStarts)
		out = oldStarts[:newLen]
		if keepCount > 0 {
			copy(out[prefixLen+newLines:], oldStarts[keepStart:oldLen])
			if delta != 0 {
				for i := prefixLen + newLines; i < newLen; i++ {
					out[i] += delta
				}
			}
		}
	} else {
		out = make([]int, newLen)
		copy(out[:prefixLen], starts[:prefixLen])
		if keepCount > 0 {
			for i := 0; i < keepCount; i++ {
				out[prefixLen+newLines+i] = starts[keepStart+i] + delta
			}
		}
	}
	idx := prefixLen
	for i := 0; i < len(repl); i++ {
		if repl[i] == '\n' {
			out[idx] = start + i + 1
			idx++
		}
	}
	b.lineStarts = out
}

// replaceTextRange assigns newText for oldText[start:end] replaced by repl
// and incrementally updates the line index. Callers pass the already built
// replacement result to avoid an extra full-buffer copy.
func (b *Buffer) replaceTextRange(start, end int, repl, newText string) {
	oldText := b.text()
	length := len(oldText)
	if start < 0 {
		start = 0
	}
	if start > length {
		start = length
	}
	if end < start {
		end = start
	}
	if end > length {
		end = length
	}
	// Only an actual content change advances textGen/lastEditLine. Comparing
	// the replaced slice is O(edit size), never O(full buffer).
	if oldText[start:end] == repl {
		return
	}
	line, _ := lineOffsetIn(b.ensureLineStarts(), start)
	b.updateLineStartsForReplace(oldText, start, end, repl)
	b.store = nil
	b.Text = newText
	b.invalidatePointCache()
	b.textGen++
	if b.textGen < 1 {
		b.textGen = 1
	}
	b.lastEditLine = line
}

// setText replaces the whole buffer text (undo/redo/restore/set-text style).
// The line index is repaired over the minimal common-prefix/suffix changed
// byte range, and cached cursor geometry is invalidated.
func (b *Buffer) setText(newText string) {
	oldText := b.text()
	if oldText == newText {
		b.invalidatePointCache()
		return
	}
	maxPrefix := len(oldText)
	if len(newText) < maxPrefix {
		maxPrefix = len(newText)
	}
	prefix := 0
	for prefix < maxPrefix && oldText[prefix] == newText[prefix] {
		prefix++
	}
	maxSuffix := len(oldText) - prefix
	if len(newText)-prefix < maxSuffix {
		maxSuffix = len(newText) - prefix
	}
	suffix := 0
	for suffix < maxSuffix && oldText[len(oldText)-1-suffix] == newText[len(newText)-1-suffix] {
		suffix++
	}
	oldEnd := len(oldText) - suffix
	newEnd := len(newText) - suffix
	b.updateLineStartsForReplace(oldText, prefix, oldEnd, newText[prefix:newEnd])
	b.store = nil
	b.Text = newText
	b.invalidatePointCache()
	b.textGen++
	if b.textGen < 1 {
		b.textGen = 1
	}
	line, _ := lineOffsetIn(b.ensureLineStarts(), prefix)
	b.lastEditLine = line
}

/* ------------------------------------------------------------------------- */
/* UTF-8 helpers (offsets are byte positions) */

func utf8NextPos(s string, length, pos int) int {
	if pos >= length {
		return length
	}
	pos++
	for pos < length && (s[pos]&0xc0) == 0x80 {
		pos++
	}
	return pos
}

func utf8PrevPos(s string, pos int) int {
	if pos == 0 {
		return 0
	}
	if pos > len(s) {
		pos = len(s)
	}
	pos--
	for pos > 0 && (s[pos]&0xc0) == 0x80 {
		pos--
	}
	return pos
}

func isWordRune(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// Word motion follows Electron's token regex [\p{L}\p{N}_$]+: punctuation is
// skipped rather than treated as a word. Offsets are UTF-8 byte positions.
func wordForwardPos(text string, pos int) int {
	if pos < 0 {
		pos = 0
	}
	if pos > len(text) {
		pos = len(text)
	}
	i := pos
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		if isWordRune(r) {
			j := i
			for j < len(text) {
				r2, size2 := utf8.DecodeRuneInString(text[j:])
				if !isWordRune(r2) {
					break
				}
				j += size2
			}
			return j
		}
		i += size
	}
	return pos
}

func wordBackwardPos(text string, pos int) int {
	if pos < 0 {
		pos = 0
	}
	if pos > len(text) {
		pos = len(text)
	}
	i := pos
	for i > 0 {
		prev := utf8PrevPos(text, i)
		r, _ := utf8.DecodeRuneInString(text[prev:])
		if isWordRune(r) {
			j := prev
			for j > 0 {
				p2 := utf8PrevPos(text, j)
				r2, _ := utf8.DecodeRuneInString(text[p2:])
				if !isWordRune(r2) {
					break
				}
				j = p2
			}
			return j
		}
		i = prev
	}
	return pos
}

/* ------------------------------------------------------------------------- */
/* Result builders for common operations */

func addMoveEffect(res *SliceResult, b *Buffer, oldp, newp int) {
	e := addEffect(res, "move-point")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(oldp))
		effectArg(e, valInt(newp))
	}
	key := "buffer." + b.Name + ".point"
	resultDiff(res, key, valInt(oldp), valInt(newp))
}

func echoSet(core *SliceCore, value string, res *SliceResult) {
	old := TruncBytes(core.Echo, 255)
	next := TruncBytes(value, 255)
	core.echoTouch++
	core.Echo = next
	if old != next {
		resultDiff(res, "echo", valString(old), valString(next))
	}
}

/* ------------------------------------------------------------------------- */
/* Open / save */

func openInto(core *SliceCore, path string, res *SliceResult) bool {
	hadCurrent := curBuf(core) != nil
	oldcur := ""
	if hadCurrent {
		oldcur = TruncBytes(curBuf(core).Name, 255)
	}
	if !pathAttemptOK(path) {
		failResult(res, fmt.Sprintf("invalid open path: %s", path))
		return false
	}
	readRoot, readRel, confineOK := resolveCoreFilePath(core, path)
	if !confineOK {
		failResult(res, fmt.Sprintf("invalid open path: %s", path))
		return false
	}
	idx := findBuffer(core, path)
	if idx >= 0 {
		e := addEffect(res, "switch-buffer")
		if e != nil {
			effectArg(e, valString(path))
		}
		core.Current = idx
	} else {
		text, ok := readFileRel(readRoot, readRel)
		if !ok {
			failResult(res, fmt.Sprintf("open path %s has no file in workspace", path))
			return false
		}
		b := createBuffer(core, path, text)
		core.Current = len(core.Buffers) - 1
		e := addEffect(res, "open-buffer")
		if e != nil {
			effectArg(e, valString(path))
		}
		key := "buffer." + path + ".exists"
		resultDiff(res, key, valAtom("nil"), valInt(1))
		key = "buffer." + path + ".text"
		resultDiff(res, key, valAtom("nil"), valString(b.text()))
		key = "buffer." + path + ".modified"
		resultDiff(res, key, valAtom("nil"), valInt(0))
		key = "buffer." + path + ".point"
		resultDiff(res, key, valAtom("nil"), valInt(0))
	}
	if hadCurrent && oldcur == path {
		/* same buffer switched: no current-buffer diff */
	} else if hadCurrent {
		resultDiff(res, "current-buffer", valString(oldcur), valString(path))
	} else {
		resultDiff(res, "current-buffer", valAtom("nil"), valString(path))
	}
	core.SearchActive = false
	core.SearchFailed = false
	if core.QueryReplaceActive {
		queryReplaceClose(core, res)
	}
	return true
}

func saveInto(core *SliceCore, targetArg *string, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "save needs an open buffer")
		return false
	}
	target := b.Name
	if targetArg != nil && *targetArg != "" {
		target = *targetArg
	}
	if b.Transient {
		res.ErrorCode = "not_file_buffer"
		failResult(res, "transient output buffer is not a file; save is rejected")
		return false
	}
	if !pathAttemptOK(target) {
		failResult(res, "invalid save path")
		return false
	}
	var saveRoot, saveRel string
	confineOK := false
	if targetArg == nil || *targetArg == "" || *targetArg == b.Name {
		if root, rel, abs := bufferAbsTarget(b); abs {
			saveRoot, saveRel, confineOK = root, rel, true
		} else {
			saveRoot, saveRel, confineOK = resolveCoreFilePath(core, target)
		}
	} else {
		saveRoot, saveRel, confineOK = resolveCoreFilePath(core, target)
	}
	if !confineOK {
		failResult(res, "invalid save path")
		return false
	}
	oldDisk, hadOld, err := writeSaveFileAtomic(saveRoot, saveRel, b.text())
	if err != nil {
		if errors.Is(err, errSaveBinary) {
			res.ErrorCode = "binary_file"
			failResult(res, "save target is a binary file")
			return false
		}
		if errors.Is(err, errSaveEscapes) {
			failResult(res, "invalid save path")
			return false
		}
		if errors.Is(err, errSaveSymlinkSwap) {
			failResult(res, "cannot write: save target changed to a symlink")
			return false
		}
		if errors.Is(err, errSaveNotRegular) {
			failResult(res, "cannot write: save target is not a regular file")
			return false
		}
		failResult(res, fmt.Sprintf("cannot write: %s", StrerrorLike(err)))
		return false
	}
	oldModified := b.Modified
	e := addEffect(res, "save")
	if e != nil {
		effectArg(e, valString(target))
		effectArg(e, valString(b.Name))
	}
	key := "file." + target + ".text"
	if hadOld {
		resultDiff(res, key, valString(oldDisk), valString(b.text()))
	} else {
		resultDiff(res, key, valAtom("nil"), valString(b.text()))
	}
	key = "buffer." + b.Name + ".modified"
	resultDiff(res, key, valInt(boolInt(oldModified)), valInt(0))
	b.Modified = false
	echoSet(core, "Saved", res)
	return true
}

/* ------------------------------------------------------------------------- */
/* Movement and editing */

func requireBuffer(core *SliceCore, res *SliceResult) bool {
	if curBuf(core) == nil {
		failResult(res, "event needs an open buffer")
		return false
	}
	return true
}

func lineStartPos(b *Buffer, pos int) int {
	if pos > len(b.text()) {
		pos = len(b.text())
	}
	if pos <= 0 {
		return 0
	}
	return b.lineStartAt(pos)
}

func lineEndPos(b *Buffer, pos int) int {
	return b.lineEndAt(pos)
}

func nextLinePos(b *Buffer, pos int) int {
	start := lineStartPos(b, pos)
	end := lineEndPos(b, pos)
	col := pos - start
	if end >= len(b.text()) {
		return len(b.text())
	}
	nextStart := end + 1
	nextEnd := b.lineEndAt(nextStart)
	if nextStart+col > nextEnd {
		return nextEnd
	}
	return nextStart + col
}

func prevLinePos(b *Buffer, pos int) int {
	start := lineStartPos(b, pos)
	if start == 0 {
		return 0
	}
	col := pos - start
	prevEnd := start - 1
	prevStart := b.lineStartAt(prevEnd)
	target := prevStart + col
	if target > prevEnd {
		target = prevEnd
	}
	return target
}

func moveTo(core *SliceCore, target int, res *SliceResult) {
	b := curBuf(core)
	oldp := b.Point
	if target > len(b.text()) {
		target = len(b.text())
	}
	b.Point = target
	addMoveEffect(res, b, oldp, target)
}

// overwriteConsumeEnd returns the old-text offset after consuming one logical
// character per non-newline rune in typed text starting at pos (UTF-8 code
// points, matching the editor's utf8NextPos semantics). At end-of-line (or
// end-of-buffer) a typed character falls back to inserting without consuming
// text, so line breaks/CRLF are never overwritten. Newline characters in the
// typed text are inserted and do not consume an old character.
func overwriteConsumeEnd(text string, pos int, typed string) int {
	if pos < 0 {
		pos = 0
	}
	if pos > len(text) {
		pos = len(text)
	}
	cur := pos
	for i := 0; i < len(typed); {
		r, size := utf8.DecodeRuneInString(typed[i:])
		if size <= 0 {
			size = 1
		}
		if r != '\r' && r != '\n' {
			_, contentEnd, _ := editLineBoundsAt(text, cur)
			if cur < contentEnd {
				next := utf8NextPos(text, len(text), cur)
				if next > contentEnd {
					next = contentEnd
				}
				if next <= cur {
					next = cur + 1
				}
				if next > contentEnd {
					next = contentEnd
				}
				cur = next
			}
		}
		i += size
	}
	return cur
}

func toggleOverwriteCore(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	old := b.Overwrite
	b.Overwrite = !b.Overwrite
	resultDiff(res, "buffer."+b.Name+".overwrite", valInt(boolInt(old)), valInt(boolInt(b.Overwrite)))
	e := addEffect(res, "overwrite-mode")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(boolInt(b.Overwrite)))
	}
	return true
}

// insertTextCore inserts typed text at point. In overwrite mode active
// selections are replaced and each typed logical character replaces one
// logical character at point (falling back to insertion at EOL). Normal insert
// mode keeps the historical insert-at-point behavior/effect and canonical trace
// shape unchanged.
func insertTextCore(core *SliceCore, text string, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		return false
	}
	oldp := b.Point
	oldmod := b.Modified
	fastStore := res.SkipTextDiffs && b.canUseTextStore()
	oldtext := ""
	if !fastStore {
		oldtext = b.text()
	}
	if len(text) == 0 {
		e := addEffect(res, "insert")
		if e != nil {
			effectArg(e, valString(b.Name))
			effectArg(e, valInt(oldp))
			effectArg(e, valString(""))
		}
		return true
	}
	if b.Overwrite {
		activeSel := b.HasMark && b.MarkActive && b.Mark != b.Point
		start, end, newPoint := oldp, oldp, oldp+len(text)
		var mapMark func(int) int
		if activeSel {
			lo, hi, _ := editActiveSelection(b)
			start, end = lo, hi
			newPoint = start + len(text)
			mapMark = func(off int) int { return newPoint }
		} else {
			start = editClampPos(b.text(), b.Point)
			end = overwriteConsumeEnd(b.text(), start, text)
			newPoint = start + len(text)
			mapMark = func(off int) int {
				return mapOffsetReplace(off, start, end, len(text))
			}
		}
		return replaceRangeMappedCore(core, b, start, end, text, newPoint, mapMark, res)
	}
	pushUndo(b)
	oldCachePoint, oldCacheLine, oldCacheCol, hadCache :=
		b.colCachePoint, b.colCacheLine, b.colCacheCol, b.colCacheValid
	if fastStore {
		b.replaceTextRangeStore(oldp, oldp, text)
	} else {
		nextText := b.text()[:oldp] + text + b.text()[oldp:]
		b.replaceTextRange(oldp, oldp, text, nextText)
	}
	b.Point = oldp + len(text)
	if hadCache && oldCachePoint == oldp &&
		strings.IndexByte(text, '\n') < 0 {
		b.colCacheValid = true
		b.colCachePoint = b.Point
		b.colCacheLine = oldCacheLine
		b.colCacheCol = oldCacheCol + utf8.RuneCountInString(text)
	}
	b.Modified = true

	e := addEffect(res, "insert")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(oldp))
		effectArg(e, valString(text))
	}
	if !fastStore {
		resultDiff(res, "buffer."+b.Name+".text", valString(oldtext), valString(b.text()))
	}
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldmod)), valInt(1))
	return true
}

func deleteRange(core *SliceCore, start, end int, res *SliceResult) {
	b := curBuf(core)
	oldp := b.Point
	oldmod := b.Modified
	length := b.textLen()
	if start > length {
		start = length
	}
	if end > length {
		end = length
	}
	if end < start {
		end = start
	}
	removed := b.textSlice(start, end)
	fastStore := res.SkipTextDiffs && b.canUseTextStore()
	oldtext := ""
	if !fastStore {
		oldtext = b.text()
	}

	e := addEffect(res, "delete")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(start))
		effectArg(e, valString(removed))
	}
	if len(removed) == 0 {
		return
	}
	pushUndo(b)
	oldCachePoint, oldCacheLine, oldCacheCol, hadCache :=
		b.colCachePoint, b.colCacheLine, b.colCacheCol, b.colCacheValid
	if fastStore {
		b.replaceTextRangeStore(start, end, "")
	} else {
		nextText := b.text()[:start] + b.text()[end:]
		b.replaceTextRange(start, end, "", nextText)
	}
	if b.Point > end {
		b.Point -= len(removed)
	} else if b.Point > start {
		b.Point = start
	}
	if hadCache && oldCachePoint == oldp &&
		strings.IndexByte(removed, '\n') < 0 && b.Point <= oldp {
		b.colCacheValid = true
		b.colCacheLine = oldCacheLine
		b.colCachePoint = b.Point
		b.colCacheCol = oldCacheCol - utf8.RuneCountInString(removed)
		if b.colCacheCol < 0 {
			b.colCacheCol = 0
		}
	}
	b.Modified = true

	if !fastStore {
		resultDiff(res, "buffer."+b.Name+".text", valString(oldtext), valString(b.text()))
	}
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldmod)), valInt(1))
}

func deleteBackward(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b.Point == 0 {
		deleteRange(core, 0, 0, res)
		return
	}
	start := b.prevRunePos(b.Point)
	deleteRange(core, start, b.Point, res)
}

func deleteForward(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	end := b.nextRunePos(b.Point)
	deleteRange(core, b.Point, end, res)
}

func undoOrRedo(core *SliceCore, isRedo bool, res *SliceResult) {
	b := curBuf(core)
	var from *[]UndoEntry
	var to *[]UndoEntry
	if !isRedo {
		from = &b.Undo
		to = &b.Redo
	} else {
		from = &b.Redo
		to = &b.Undo
	}
	name := "undo"
	if isRedo {
		name = "redo"
	}
	e := addEffect(res, name)
	if e != nil {
		effectArg(e, valString(b.Name))
	}
	if len(*from) == 0 {
		emptyName := "no-undo"
		if isRedo {
			emptyName = "no-redo"
		}
		u := addEffect(res, emptyName)
		if u != nil {
			effectArg(u, valString(b.Name))
		}
		return
	}
	oldtext := b.text()
	oldp := b.Point
	oldmod := b.Modified
	pushSnapshot(to, snapshotOf(b))
	lastIdx := len(*from) - 1
	entry := (*from)[lastIdx]
	(*from)[lastIdx] = UndoEntry{}
	*from = (*from)[:lastIdx]
	if entry.Store != nil {
		b.store = b.store.restoreSnapshot(entry.Store)
		b.Text = ""
		// Rebuild exact line starts for the restored piece table (undo is rare;
		// avoids storing duplicate line arrays in every undo entry).
		b.lineStarts = buildLineStarts(b.text())
		b.invalidatePointCache()
		b.textGen++
		if b.textGen < 1 {
			b.textGen = 1
		}
	} else {
		b.store = nil
		b.setText(entry.Text)
	}
	trimUndoBudget(b)
	b.Point = entry.Point
	b.Modified = entry.Modified
	b.HasMark = entry.HasMark
	b.Mark = entry.Mark
	b.MarkActive = entry.MarkActive
	b.StreamSuffixLen = entry.StreamSuffixLen

	resultDiff(res, "buffer."+b.Name+".text", valString(oldtext), valString(b.text()))
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldmod)), valInt(boolInt(b.Modified)))
}

func setMarkCore(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	e := addEffect(res, "set-mark")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(b.Point))
	}
	key := "buffer." + b.Name + ".mark"
	if b.HasMark {
		resultDiff(res, key, valInt(b.Mark), valInt(b.Point))
	} else {
		resultDiff(res, key, valAtom("nil"), valInt(b.Point))
	}
	b.HasMark = true
	b.Mark = b.Point
	b.MarkActive = true
}

// setSelectionCore atomically sets the selection anchor (mark) and point for
// pointer gestures such as drag, shift-click, double-click and triple-click.
// Offsets clamp to the current buffer length so stale pointer geometry cannot
// leave an out-of-range mark/point; only existing point/mark state changes.
func setSelectionCore(core *SliceCore, anchor, point int, res *SliceResult) {
	b := curBuf(core)
	if anchor < 0 {
		anchor = 0
	}
	if point < 0 {
		point = 0
	}
	if anchor > len(b.text()) {
		anchor = len(b.text())
	}
	if point > len(b.text()) {
		point = len(b.text())
	}
	oldPoint := b.Point
	oldHas := b.HasMark
	oldMark := b.Mark
	b.Point = point
	b.HasMark = true
	b.Mark = anchor
	b.MarkActive = true
	e := addEffect(res, "set-selection")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(anchor))
		effectArg(e, valInt(point))
	}
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldPoint), valInt(point))
	oldv := valAtom("nil")
	if oldHas {
		oldv = valInt(oldMark)
	}
	resultDiff(res, "buffer."+b.Name+".mark", oldv, valInt(anchor))
}

/* ------------------------------------------------------------------------- */
/* Incremental search and prompts */

/* Search parity with Electron Bred: literal search folds ASCII case and
 * never wraps past the buffer end (forward) or start (backward). */
func searchFoldByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func searchBytesEqualFold(text, needle string) bool {
	if len(text) < len(needle) {
		return false
	}
	for i := 0; i < len(needle); i++ {
		if searchFoldByte(text[i]) != searchFoldByte(needle[i]) {
			return false
		}
	}
	return true
}

func searchIndexFold(text, needle string, start int) int {
	if start < 0 {
		start = 0
	}
	if start > len(text) {
		start = len(text)
	}
	if len(needle) == 0 {
		return start
	}
	for i := start; i+len(needle) <= len(text); i++ {
		if searchBytesEqualFold(text[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

func lastOccurrenceBefore(text, needle string, limit int) int {
	if len(needle) == 0 {
		return -1
	}
	if limit < 0 {
		limit = 0
	}
	if limit > len(text) {
		limit = len(text)
	}
	if len(needle) > limit {
		return -1
	}
	for i := limit - len(needle); i >= 0; i-- {
		if searchBytesEqualFold(text[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

func computeSearch(core *SliceCore) {
	b := curBuf(core)
	if b == nil {
		return
	}
	needle := core.PromptText
	if len(needle) == 0 {
		if core.SearchOrigin <= len(b.text()) {
			b.Point = core.SearchOrigin
		} else {
			b.Point = len(b.text())
		}
		core.SearchFailed = false
		core.SearchHasMatch = false
		return
	}
	if !core.SearchBackward {
		start := core.SearchAnchor
		if start < 0 {
			start = 0
		}
		if start > len(b.text()) {
			start = len(b.text())
		}
		found := searchIndexFold(b.text(), needle, start)
		if found < 0 {
			core.SearchFailed = true
			core.SearchHasMatch = false
			if core.SearchOrigin <= len(b.text()) {
				b.Point = core.SearchOrigin
			} else {
				b.Point = len(b.text())
			}
			return
		}
		core.SearchFailed = false
		core.SearchHasMatch = true
		core.SearchMatchStart = found
		core.SearchMatchEnd = found + len(needle)
		b.Point = core.SearchMatchEnd
		return
	}
	limit := core.SearchAnchor
	if limit < 0 {
		limit = 0
	}
	if limit > len(b.text()) {
		limit = len(b.text())
	}
	found := lastOccurrenceBefore(b.text(), needle, limit)
	if found < 0 {
		core.SearchFailed = true
		core.SearchHasMatch = false
		if core.SearchOrigin <= len(b.text()) {
			b.Point = core.SearchOrigin
		} else {
			b.Point = len(b.text())
		}
		return
	}
	core.SearchFailed = false
	core.SearchHasMatch = true
	core.SearchMatchStart = found
	core.SearchMatchEnd = found + len(needle)
	b.Point = found
}

func searchStartDirection(core *SliceCore, backward bool, res *SliceResult) {
	b := curBuf(core)
	wasActive := core.PromptActive
	oldkind := TruncBytes(core.PromptKind, 31)
	oldtext := TruncBytes(core.PromptText, 1023)
	setCommand(res, "search")
	core.SearchOrigin = b.Point
	core.SearchAnchor = b.Point
	core.SearchBackward = backward
	core.SearchHasMatch = false
	core.SearchMatchStart = 0
	core.SearchMatchEnd = 0
	core.SearchActive = true
	core.SearchFailed = false
	core.PromptActive = true
	core.PromptKind = TruncBytes("search", 31)
	core.PromptText = ""
	core.PromptCursor = 0
	e := addEffect(res, "search-start")
	if e != nil {
		effectArg(e, valString(b.Name))
	}
	if !wasActive {
		resultDiff(res, "prompt.active", valInt(0), valInt(1))
	}
	if oldkind != "search" {
		resultDiff(res, "prompt.kind", valString(oldkind), valString("search"))
	}
	if oldtext != "" {
		resultDiff(res, "prompt.text", valString(oldtext), valString(""))
	}
}

func searchStart(core *SliceCore, res *SliceResult) {
	searchStartDirection(core, false, res)
}

func searchRepeat(core *SliceCore, forward bool, res *SliceResult) {
	b := curBuf(core)
	if b == nil {
		return
	}
	oldp := b.Point
	oldtext := TruncBytes(core.PromptText, 1023)
	needle := core.PromptText
	recalled := false
	name := "search forward again"
	if !forward {
		name = "search backward again"
	}
	setCommand(res, name)
	if len(needle) == 0 && core.SearchLastNeedle != "" {
		needle = core.SearchLastNeedle
		core.PromptText = needle
		core.PromptCursor = len(needle)
		recalled = true
	}
	if len(needle) == 0 {
		e := addEffect(res, "search")
		if e != nil {
			effectArg(e, valString(""))
		}
		computeSearch(core)
		resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
		return
	}
	found := -1
	if forward {
		start := b.Point
		if core.SearchHasMatch {
			start = core.SearchMatchEnd
		}
		if start < 0 {
			start = 0
		}
		if start > len(b.text()) {
			start = len(b.text())
		}
		found = searchIndexFold(b.text(), needle, start)
		if recalled && found == start {
			/* Bred search forward again uses skipCurrent: a match starting
			 * exactly at the starting point is skipped. */
			found = searchIndexFold(b.text(), needle, found+len(needle))
		}
		core.SearchBackward = false
		if found >= 0 {
			core.SearchFailed = false
			core.SearchHasMatch = true
			core.SearchMatchStart = found
			core.SearchMatchEnd = found + len(needle)
			core.SearchAnchor = found
			b.Point = core.SearchMatchEnd
		} else {
			core.SearchFailed = true
			core.SearchHasMatch = false
		}
	} else {
		limit := b.Point
		if core.SearchHasMatch {
			limit = core.SearchMatchStart
		}
		if limit < 0 {
			limit = 0
		}
		if limit > len(b.text()) {
			limit = len(b.text())
		}
		found = lastOccurrenceBefore(b.text(), needle, limit)
		core.SearchBackward = true
		if found >= 0 {
			core.SearchFailed = false
			core.SearchHasMatch = true
			core.SearchMatchStart = found
			core.SearchMatchEnd = found + len(needle)
			core.SearchAnchor = core.SearchMatchEnd
			b.Point = found
		} else {
			core.SearchFailed = true
			core.SearchHasMatch = false
		}
	}
	e := addEffect(res, "search")
	if e != nil {
		effectArg(e, valString(core.PromptText))
	}
	if oldtext != core.PromptText {
		resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
	}
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
	if core.SearchFailed {
		echoSet(core, "Search failed", res)
	} else if core.Echo == "Search failed" {
		echoSet(core, "", res)
	}
}

func searchUpdate(core *SliceCore, nextText string, res *SliceResult) {
	b := curBuf(core)
	oldtext := TruncBytes(core.PromptText, 1023)
	oldp := b.Point
	core.PromptText = TruncBytes(nextText, 1023)
	computeSearch(core)
	e := addEffect(res, "search")
	if e != nil {
		effectArg(e, valString(core.PromptText))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
	if core.SearchFailed {
		echoSet(core, "Search failed", res)
	} else if core.Echo == "Search failed" {
		echoSet(core, "", res)
	}
}

/* searchAddWord extends the active search query like Electron Bred's
 * addWordToSearch: current needle + optional non-alnum run + one alnum word,
 * searched forward from the current match start with no wrap. It never
 * mutates buffer text and leaves failed searches unchanged. */
func searchAddWord(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil {
		return
	}
	oldtext := TruncBytes(core.PromptText, 1023)
	oldp := b.Point
	start := core.SearchOrigin
	if core.SearchHasMatch {
		start = core.SearchMatchStart
	}
	if start < 0 {
		start = 0
	}
	if start > len(b.text()) {
		start = len(b.text())
	}
	pattern := regexp.MustCompile("(?i)" + regexp.QuoteMeta(core.PromptText) + `[^a-zA-Z0-9]*[a-zA-Z0-9]+`)
	loc := pattern.FindStringIndex(b.text()[start:])
	setCommand(res, "add word to search")
	if loc != nil {
		found := start + loc[0]
		next := TruncBytes(b.text()[found:start+loc[1]], 1023)
		core.PromptText = next
		core.PromptCursor = len(next)
		core.SearchBackward = false
		core.SearchFailed = false
		core.SearchHasMatch = true
		core.SearchMatchStart = found
		core.SearchMatchEnd = found + len(next)
		core.SearchAnchor = found
		b.Point = core.SearchMatchEnd
	}
	e := addEffect(res, "search")
	if e != nil {
		effectArg(e, valString(core.PromptText))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
	resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
	if core.Echo == "Search failed" && !core.SearchFailed {
		echoSet(core, "", res)
	}
}

func searchAcceptOrCancel(core *SliceCore, cancel bool, res *SliceResult) {
	b := curBuf(core)
	oldtext := TruncBytes(core.PromptText, 1023)
	oldp := b.Point
	wasActive := core.PromptActive
	oldkind := TruncBytes(core.PromptKind, 31)
	if cancel {
		if core.SearchOrigin <= len(b.text()) {
			b.Point = core.SearchOrigin
		} else {
			b.Point = len(b.text())
		}
	} else if core.PromptText != "" {
		core.SearchLastNeedle = TruncBytes(core.PromptText, 1023)
	}
	name := "search-accept"
	if cancel {
		name = "search-cancel"
	}
	setCommand(res, name)
	e := addEffect(res, name)
	if e != nil {
		effectArg(e, valString(core.PromptText))
	}
	core.PromptActive = false
	core.SearchActive = false
	core.SearchHasMatch = false
	core.PromptKind = TruncBytes("minibuffer", 31)
	core.PromptText = ""
	core.PromptCursor = 0
	if wasActive {
		resultDiff(res, "prompt.active", valInt(1), valInt(0))
	}
	if oldkind != "minibuffer" {
		resultDiff(res, "prompt.kind", valString(oldkind), valString("minibuffer"))
	}
	if oldtext != "" {
		resultDiff(res, "prompt.text", valString(oldtext), valString(""))
	}
	if cancel {
		resultDiff(res, "buffer."+b.Name+".point", valInt(oldp), valInt(b.Point))
	}
}

/* searchExitKeepPoint ends the search prompt like Trich searchCancel(1):
 * prompt state clears, the current match point is kept (not SearchOrigin),
 * and no buffer text changes. The calling key/command then dispatches
 * normally in the same event/result. */
func searchExitKeepPoint(core *SliceCore, res *SliceResult) {
	if !core.PromptActive || core.PromptKind != "search" {
		return
	}
	oldtext := TruncBytes(core.PromptText, 1023)
	if core.PromptText != "" {
		core.SearchLastNeedle = TruncBytes(core.PromptText, 1023)
	}
	wasActive := core.PromptActive
	oldkind := TruncBytes(core.PromptKind, 31)
	e := addEffect(res, "search-exit")
	if e != nil {
		effectArg(e, valString(oldtext))
	}
	core.PromptActive = false
	core.SearchActive = false
	core.SearchHasMatch = false
	core.PromptKind = TruncBytes("minibuffer", 31)
	core.PromptText = ""
	core.PromptCursor = 0
	if wasActive {
		resultDiff(res, "prompt.active", valInt(1), valInt(0))
	}
	if oldkind != "minibuffer" {
		resultDiff(res, "prompt.kind", valString(oldkind), valString("minibuffer"))
	}
	if oldtext != "" {
		resultDiff(res, "prompt.text", valString(oldtext), valString(""))
	}
}

/* coalesceResultDiffs folds repeated diffs for one event into net old->new
 * pairs; a key that returns to its original value (for example search exits
 * and C-x C-f opens a fresh minibuffer prompt in the same event) keeps no
 * spurious transient diff. */
func coalesceResultDiffs(res *SliceResult) {
	out := res.Diffs[:0]
	for _, d := range res.Diffs {
		merged := false
		for i := range out {
			if out[i].Key != d.Key {
				continue
			}
			out[i].New = d.New
			if valueEqual(out[i].Old, out[i].New) {
				out = append(out[:i], out[i+1:]...)
			}
			merged = true
			break
		}
		if !merged {
			out = append(out, d)
		}
	}
	res.Diffs = out
}

/* ------------------------------------------------------------------------- */
/* Query-replace (A-%) */

func queryReplacePromptSet(core *SliceCore, kind, text string, cursor int, res *SliceResult) {
	wasActive := core.PromptActive
	oldkind := TruncBytes(core.PromptKind, 31)
	oldtext := TruncBytes(core.PromptText, 1023)
	core.PromptActive = true
	core.PromptKind = TruncBytes(kind, 31)
	core.PromptText = TruncBytes(text, 1023)
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(core.PromptText) {
		cursor = len(core.PromptText)
	}
	core.PromptCursor = cursor
	if !wasActive {
		resultDiff(res, "prompt.active", valInt(0), valInt(1))
	}
	if oldkind != core.PromptKind {
		resultDiff(res, "prompt.kind", valString(oldkind), valString(core.PromptKind))
	}
	if oldtext != core.PromptText {
		resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
	}
}

func queryReplaceClose(core *SliceCore, res *SliceResult) {
	wasActive := core.PromptActive
	oldkind := TruncBytes(core.PromptKind, 31)
	oldtext := TruncBytes(core.PromptText, 1023)
	core.PromptActive = false
	core.SearchActive = false
	core.SearchHasMatch = false
	core.PromptKind = TruncBytes("minibuffer", 31)
	core.PromptText = ""
	core.PromptCursor = 0
	core.QueryReplaceActive = false
	core.QueryReplaceStage = ""
	core.QueryReplaceFrom = ""
	core.QueryReplaceTo = ""
	core.QueryReplaceMatchStart = 0
	core.QueryReplaceMatchEnd = 0
	if wasActive {
		resultDiff(res, "prompt.active", valInt(1), valInt(0))
	}
	if oldkind != "minibuffer" {
		resultDiff(res, "prompt.kind", valString(oldkind), valString("minibuffer"))
	}
	if oldtext != "" {
		resultDiff(res, "prompt.text", valString(oldtext), valString(""))
	}
}

func queryReplaceStart(core *SliceCore, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil {
		failResult(res, "query-replace needs an open buffer")
		return false
	}
	setCommand(res, "query-replace")
	core.SearchActive = false
	core.SearchFailed = false
	core.SearchHasMatch = false
	core.QueryReplaceActive = true
	core.QueryReplaceStage = "from"
	core.QueryReplaceFrom = ""
	core.QueryReplaceTo = ""
	core.QueryReplaceMatchStart = 0
	core.QueryReplaceMatchEnd = 0
	e := addEffect(res, "query-replace-start")
	if e != nil {
		effectArg(e, valString(b.Name))
	}
	queryReplacePromptSet(core, "query-replace-from", "", 0, res)
	return true
}

func queryReplaceFindFrom(core *SliceCore, from int) bool {
	b := curBuf(core)
	if b == nil || core.QueryReplaceFrom == "" {
		return false
	}
	if from < 0 {
		from = 0
	}
	if from > len(b.text()) {
		return false
	}
	idx := strings.Index(b.text()[from:], core.QueryReplaceFrom)
	if idx < 0 {
		return false
	}
	start := from + idx
	core.QueryReplaceMatchStart = start
	core.QueryReplaceMatchEnd = start + len(core.QueryReplaceFrom)
	return true
}

func queryReplaceFromAccept(core *SliceCore, res *SliceResult) {
	text := TruncBytes(core.PromptText, 1023)
	if text == "" {
		setCommand(res, "query-replace-empty")
		e := addEffect(res, "query-replace-empty")
		if e != nil {
			effectArg(e, valString(""))
		}
		echoSet(core, "Empty", res)
		return
	}
	core.QueryReplaceFrom = text
	core.QueryReplaceStage = "to"
	e := addEffect(res, "query-replace-from")
	if e != nil {
		effectArg(e, valString(text))
	}
	if core.Echo == "Empty" {
		echoSet(core, "", res)
	}
	queryReplacePromptSet(core, "query-replace-to", "", 0, res)
}

func queryReplaceBeginMatch(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil {
		setCommand(res, "query-replace")
		queryReplaceClose(core, res)
		return
	}
	core.QueryReplaceTo = TruncBytes(core.PromptText, 1023)
	from := core.QueryReplaceFrom
	if from == "" {
		setCommand(res, "query-replace-empty")
		e := addEffect(res, "query-replace-empty")
		if e != nil {
			effectArg(e, valString(""))
		}
		echoSet(core, "Empty", res)
		return
	}
	if !queryReplaceFindFrom(core, b.Point) {
		setCommand(res, "query-replace-no-match")
		e := addEffect(res, "query-replace-no-match")
		if e != nil {
			effectArg(e, valString(from))
		}
		queryReplaceClose(core, res)
		echoSet(core, "Search failed", res)
		return
	}
	setCommand(res, "query-replace-match")
	e := addEffect(res, "query-replace-match")
	if e != nil {
		effectArg(e, valString(from))
		effectArg(e, valInt(core.QueryReplaceMatchStart))
		effectArg(e, valInt(core.QueryReplaceMatchEnd))
	}
	if core.Echo == "Search failed" || core.Echo == "Empty" {
		echoSet(core, "", res)
	}
	core.QueryReplaceStage = "confirm"
	queryReplacePromptSet(core, "query-replace", from, 0, res)
	moveTo(core, core.QueryReplaceMatchEnd, res)
}

func queryReplaceCancel(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	text := core.PromptText
	if core.QueryReplaceStage == "confirm" {
		text = core.QueryReplaceFrom
	}
	setCommand(res, "query-replace-cancel")
	e := addEffect(res, "query-replace-cancel")
	if e != nil {
		if b != nil {
			effectArg(e, valString(b.Name))
		} else {
			effectArg(e, valString(""))
		}
		effectArg(e, valString(text))
	}
	queryReplaceClose(core, res)
}

func queryReplaceSplice(core *SliceCore, start, end int, replacement string, res *SliceResult) bool {
	b := curBuf(core)
	if b == nil || start < 0 || end < start || end > len(b.text()) {
		return false
	}
	oldtext := b.text()
	oldmod := b.Modified
	next := b.text()[:start] + replacement + b.text()[end:]
	if next == oldtext {
		return false
	}
	pushUndo(b)
	b.replaceTextRange(start, end, replacement, next)
	b.Modified = true
	e := addEffect(res, "replace")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(start))
		effectArg(e, valString(oldtext[start:end]))
		effectArg(e, valString(replacement))
	}
	resultDiff(res, "buffer."+b.Name+".text", valString(oldtext), valString(b.text()))
	resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldmod)), valInt(1))
	return true
}

func queryReplaceReplaceOne(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil || core.QueryReplaceStage != "confirm" {
		unboundKey(res, "")
		return
	}
	start := core.QueryReplaceMatchStart
	end := core.QueryReplaceMatchEnd
	replacement := core.QueryReplaceTo
	setCommand(res, "query-replace-replace")
	e := addEffect(res, "query-replace-replace")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valInt(start))
		effectArg(e, valString(core.QueryReplaceFrom))
		effectArg(e, valString(replacement))
	}
	queryReplaceSplice(core, start, end, replacement, res)
	nextFrom := start + len(replacement)
	if queryReplaceFindFrom(core, nextFrom) {
		moveTo(core, core.QueryReplaceMatchEnd, res)
		return
	}
	moveTo(core, nextFrom, res)
	queryReplaceClose(core, res)
}

func queryReplaceSkipOne(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil || core.QueryReplaceStage != "confirm" {
		unboundKey(res, "")
		return
	}
	setCommand(res, "query-replace-skip")
	e := addEffect(res, "query-replace-skip")
	if e != nil {
		effectArg(e, valString(b.Name))
	}
	if queryReplaceFindFrom(core, core.QueryReplaceMatchEnd) {
		moveTo(core, core.QueryReplaceMatchEnd, res)
		return
	}
	queryReplaceClose(core, res)
}

func queryReplaceAll(core *SliceCore, res *SliceResult) {
	b := curBuf(core)
	if b == nil || core.QueryReplaceStage != "confirm" {
		unboundKey(res, "")
		return
	}
	from := core.QueryReplaceFrom
	to := core.QueryReplaceTo
	setCommand(res, "query-replace-all")
	e := addEffect(res, "query-replace-all")
	if e != nil {
		effectArg(e, valString(b.Name))
		effectArg(e, valString(from))
		effectArg(e, valString(to))
	}
	if from == "" {
		queryReplaceClose(core, res)
		return
	}
	oldtext := b.text()
	oldmod := b.Modified
	tailStart := core.QueryReplaceMatchStart
	if tailStart < 0 || tailStart > len(oldtext) {
		tailStart = 0
	}
	oldtail := oldtext[tailStart:]
	var sb strings.Builder
	i := 0
	lastPoint := -1
	for {
		idx := strings.Index(oldtail[i:], from)
		if idx < 0 {
			sb.WriteString(oldtail[i:])
			break
		}
		sb.WriteString(oldtail[i : i+idx])
		sb.WriteString(to)
		i = i + idx + len(from)
		lastPoint = tailStart + sb.Len()
	}
	newtail := sb.String()
	newtext := oldtext[:tailStart] + newtail
	if newtext != oldtext {
		pushUndo(b)
		b.replaceTextRange(tailStart, len(oldtext), newtail, newtext)
		b.Modified = true
		resultDiff(res, "buffer."+b.Name+".text", valString(oldtext), valString(b.text()))
		resultDiff(res, "buffer."+b.Name+".modified", valInt(boolInt(oldmod)), valInt(1))
	}
	newPoint := b.Point
	if lastPoint >= 0 {
		newPoint = lastPoint
	}
	moveTo(core, newPoint, res)
	queryReplaceClose(core, res)
}

func handleQueryReplaceConfirmKey(core *SliceCore, seq string, toks []string, res *SliceResult) bool {
	if len(toks) == 1 {
		t := toks[0]
		switch t {
		case "y", "Space", "SPC":
			queryReplaceReplaceOne(core, res)
			return true
		case "n", "Delete", "Enter", "RET", "Return", "C-m":
			queryReplaceSkipOne(core, res)
			return true
		case "a", "!":
			queryReplaceAll(core, res)
			return true
		case "c", "C-g", "Escape", "Esc":
			queryReplaceCancel(core, res)
			return true
		}
	}
	unboundKey(res, seq)
	return true
}

func promptStartOpen(core *SliceCore, res *SliceResult) {
	wasActive := core.PromptActive
	oldkind := TruncBytes(core.PromptKind, 31)
	oldtext := TruncBytes(core.PromptText, 1023)
	setCommand(res, "prompt-open")
	core.PromptActive = true
	core.SearchActive = false
	core.SearchHasMatch = false
	core.PromptKind = TruncBytes("minibuffer", 31)
	core.PromptText = ""
	core.PromptCursor = 0
	e := addEffect(res, "prompt-open")
	if e != nil {
		effectArg(e, valAtom("minibuffer"))
	}
	if !wasActive {
		resultDiff(res, "prompt.active", valInt(0), valInt(1))
	}
	if oldkind != "minibuffer" {
		resultDiff(res, "prompt.kind", valString(oldkind), valString("minibuffer"))
	}
	if oldtext != "" {
		resultDiff(res, "prompt.text", valString(oldtext), valString(""))
	}
}

func promptCancel(core *SliceCore, res *SliceResult) {
	oldtext := TruncBytes(core.PromptText, 1023)
	wasActive := core.PromptActive
	setCommand(res, "prompt-cancel")
	e := addEffect(res, "prompt-cancel")
	if e != nil {
		effectArg(e, valString(core.PromptText))
	}
	core.PromptActive = false
	core.SearchActive = false
	core.SearchHasMatch = false
	core.PromptKind = TruncBytes("minibuffer", 31)
	core.PromptText = ""
	core.PromptCursor = 0
	if wasActive {
		resultDiff(res, "prompt.active", valInt(1), valInt(0))
	}
	if oldtext != "" {
		resultDiff(res, "prompt.text", valString(oldtext), valString(""))
	}
}

func promptCursorClamp(core *SliceCore) int {
	if core.PromptCursor < 0 {
		core.PromptCursor = 0
	}
	if core.PromptCursor > len(core.PromptText) {
		core.PromptCursor = len(core.PromptText)
	}
	for core.PromptCursor > 0 && core.PromptCursor < len(core.PromptText) &&
		(core.PromptText[core.PromptCursor]&0xc0) == 0x80 {
		core.PromptCursor--
	}
	return core.PromptCursor
}

func promptInsertText(core *SliceCore, text string) (string, int) {
	pos := promptCursorClamp(core)
	next := TruncBytes(core.PromptText[:pos]+text+core.PromptText[pos:], 1023)
	cursor := pos + len(text)
	if cursor > len(next) {
		cursor = len(next)
	}
	return next, cursor
}

func promptInsert(core *SliceCore, text string, res *SliceResult) {
	if core.QueryReplaceActive && core.QueryReplaceStage == "confirm" {
		setCommand(res, "query-replace")
		return
	}
	if core.PromptKind == "search" {
		/* Trich's search bar is not a cursor-edited prompt: printable input
		 * appends to the needle (bounded like PromptText). */
		next := TruncBytes(core.PromptText+text, 1023)
		core.PromptCursor = len(next)
		setCommand(res, "search-update")
		searchUpdate(core, next, res)
		return
	}
	oldtext := TruncBytes(core.PromptText, 1023)
	next, cursor := promptInsertText(core, text)
	core.PromptText = next
	core.PromptCursor = cursor
	setCommand(res, "prompt-insert")
	e := addEffect(res, "prompt-insert")
	if e != nil {
		effectArg(e, valString(text))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(next))
}

func promptBackspace(core *SliceCore, res *SliceResult) {
	cursor := promptCursorClamp(core)
	prev := cursor
	if cursor > 0 {
		prev = utf8PrevPos(core.PromptText, cursor)
	}
	if core.PromptKind == "search" {
		next := core.PromptText
		if next != "" {
			next = next[:utf8PrevPos(next, len(next))]
		}
		core.PromptCursor = len(next)
		setCommand(res, "search-update")
		searchUpdate(core, next, res)
		return
	}
	oldtext := TruncBytes(core.PromptText, 1023)
	core.PromptText = core.PromptText[:prev] + core.PromptText[cursor:]
	core.PromptCursor = prev
	setCommand(res, "prompt-backspace")
	e := addEffect(res, "prompt-backspace")
	if e != nil {
		effectArg(e, valString(""))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
}

func promptDelete(core *SliceCore, res *SliceResult) {
	cursor := promptCursorClamp(core)
	end := cursor
	if cursor < len(core.PromptText) {
		end = utf8NextPos(core.PromptText, len(core.PromptText), cursor)
	}
	if core.PromptKind == "search" {
		next := core.PromptText[:cursor] + core.PromptText[end:]
		core.PromptCursor = cursor
		setCommand(res, "search-update")
		searchUpdate(core, next, res)
		return
	}
	oldtext := TruncBytes(core.PromptText, 1023)
	core.PromptText = core.PromptText[:cursor] + core.PromptText[end:]
	core.PromptCursor = cursor
	setCommand(res, "prompt-delete")
	e := addEffect(res, "prompt-delete")
	if e != nil {
		effectArg(e, valString(""))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
}

func promptMoveCursor(core *SliceCore, target int, command string, res *SliceResult) {
	if target < 0 {
		target = 0
	}
	if target > len(core.PromptText) {
		target = len(core.PromptText)
	}
	core.PromptCursor = target
	setCommand(res, command)
}

func promptClear(core *SliceCore, res *SliceResult) {
	oldtext := TruncBytes(core.PromptText, 1023)
	core.PromptCursor = 0
	if core.PromptKind == "search" {
		setCommand(res, "search-update")
		searchUpdate(core, "", res)
		return
	}
	core.PromptText = ""
	setCommand(res, "prompt-clear")
	e := addEffect(res, "prompt-clear")
	if e != nil {
		effectArg(e, valString(oldtext))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(""))
}

// promptKillLine deletes from the prompt cursor to the end of the line
// (Bred C-k); combined with C-a/Home it clears the prompt without consuming
// the universal argument.
func promptKillLine(core *SliceCore, res *SliceResult) {
	cursor := promptCursorClamp(core)
	if cursor >= len(core.PromptText) {
		return
	}
	oldtext := TruncBytes(core.PromptText, 1023)
	removed := core.PromptText[cursor:]
	core.PromptText = core.PromptText[:cursor]
	core.PromptCursor = cursor
	setCommand(res, "prompt-kill-line")
	e := addEffect(res, "prompt-kill-line")
	if e != nil {
		effectArg(e, valString(removed))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
}

func promptKillWord(core *SliceCore, res *SliceResult) {
	cursor := promptCursorClamp(core)
	start := wordBackwardPos(core.PromptText, cursor)
	if start > cursor {
		start = cursor
	}
	removed := core.PromptText[start:cursor]
	if core.PromptKind == "search" {
		next := core.PromptText[:start] + core.PromptText[cursor:]
		core.PromptCursor = start
		setCommand(res, "search-update")
		searchUpdate(core, next, res)
		return
	}
	oldtext := TruncBytes(core.PromptText, 1023)
	core.PromptText = core.PromptText[:start] + core.PromptText[cursor:]
	core.PromptCursor = start
	setCommand(res, "prompt-kill-word")
	e := addEffect(res, "prompt-kill-word")
	if e != nil {
		effectArg(e, valString(removed))
	}
	resultDiff(res, "prompt.text", valString(oldtext), valString(core.PromptText))
}

func promptAccept(core *SliceCore, res *SliceResult) bool {
	path := TruncBytes(core.PromptText, 1023)
	oldtext := TruncBytes(core.PromptText, 1023)
	wasActive := core.PromptActive
	setCommand(res, "prompt-accept")
	e := addEffect(res, "prompt-accept")
	if e != nil {
		effectArg(e, valString(path))
	}
	core.PromptActive = false
	core.SearchActive = false
	core.SearchHasMatch = false
	core.PromptKind = TruncBytes("minibuffer", 31)
	core.PromptText = ""
	core.PromptCursor = 0
	if wasActive {
		resultDiff(res, "prompt.active", valInt(1), valInt(0))
	}
	if oldtext != "" {
		resultDiff(res, "prompt.text", valString(oldtext), valString(""))
	}
	if path == "" {
		e2 := addEffect(res, "prompt-cancel")
		if e2 != nil {
			effectArg(e2, valString(""))
		}
		return true
	}
	return openInto(core, path, res)
}

/* ------------------------------------------------------------------------- */
/* Key and command dispatch */

func splitTokens(seq string) []string {
	var toks []string
	p := 0
	for p < len(seq) && len(toks) < 8 {
		for p < len(seq) && (seq[p] == ' ' || seq[p] == '\t' || seq[p] == '\n' || seq[p] == '\r') {
			p++
		}
		if p >= len(seq) {
			break
		}
		var b []byte
		for p < len(seq) && seq[p] != ' ' && seq[p] != '\t' && seq[p] != '\n' && seq[p] != '\r' {
			if len(b) < 63 {
				b = append(b, seq[p])
			}
			p++
		}
		toks = append(toks, string(b))
	}
	return toks
}

func isPrintableKey(tok string) bool {
	return len(tok) == 1 && tok[0] >= 32 && tok[0] < 127
}

func unboundKey(res *SliceResult, seq string) {
	setCommand(res, "none")
	e := addEffect(res, "unbound-key")
	if e != nil {
		effectArg(e, valString(seq))
	}
}

func searchAppendChar(core *SliceCore, text string, res *SliceResult) {
	next := TruncBytes(core.PromptText+text, 1023)
	core.PromptCursor = len(next)
	setCommand(res, "search-update")
	searchUpdate(core, next, res)
}

/* handleSearchPromptKey consumes only keys in Electron Bred's mapSearch key
 * map: printable chars (and Space/SPC aliases) append to the query, Backspace
 * removes the last query rune, Enter accepts at the match, C-g/Escape cancels
 * to SearchOrigin, C-s/C-r repeat forward/backward, and C-w adds a word.
 * Everything else is left to the normal key dispatch (after ending search
 * while keeping the match point) or to the unbound-key no-op. */
func handleSearchPromptKey(core *SliceCore, seq string, toks []string, res *SliceResult) bool {
	if len(toks) != 1 {
		return false
	}
	t := toks[0]
	switch t {
	case "Enter", "RET", "Return", "C-m":
		searchAcceptOrCancel(core, false, res)
		return true
	case "C-g", "Escape", "Esc":
		searchAcceptOrCancel(core, true, res)
		return true
	case "Backspace", "BS":
		promptBackspace(core, res)
		return true
	case "C-s":
		searchRepeat(core, true, res)
		return true
	case "C-r":
		searchRepeat(core, false, res)
		return true
	case "C-w":
		searchAddWord(core, res)
		return true
	case "Space", "SPC":
		searchAppendChar(core, " ", res)
		return true
	}
	if isPrintableKey(t) {
		searchAppendChar(core, t, res)
		return true
	}
	return false
}

/* normalKeyBound reports whether a key sequence has a normal (non-prompt)
 * buffer/editor binding, matching handleKeyNormal's dispatch below. Search
 * exits and dispatches only for these; keys with no binding stay active and
 * become a safe unbound-key no-op like Electron Bred's unhandled key path. */
func normalKeyBound(seq string, toks []string) bool {
	if len(toks) == 0 {
		return false
	}
	if toks[0] == "C-x" {
		/* C-x is a normal binding prefix (even if the second token is
		 * unbound); it ends search and routes the sequence normally. */
		return true
	}
	if len(toks) == 2 && toks[0] == "C-c" && toks[1] == ";" {
		return true
	}
	if len(toks) != 1 {
		return false
	}
	switch toks[0] {
	case "A->", "End", "A-<", "Home",
		"A-,", "A-.",
		"C-f", "C-b", "Right", "ArrowRight", "Left", "ArrowLeft",
		"A-f", "A-b",
		"A-d", "A-Delete",
		"A-Backspace", "A-BS",
		"A-c", "A-l", "A-u", "A-t",
		"A-=", "A-z",
		"C-A-a", "C-A-e",
		"C-n", "C-p", "C-a", "C-e", "C-k",
		"Down", "ArrowDown", "Up", "ArrowUp",
		"A-w", "C-w", "C-y", "A-y",
		"C-d", "Delete", "Backspace", "BS",
		"Enter", "RET", "Return", "C-m",
		"Tab", "C-i", "A-%",
		"C-s", "C-r",
		"C-space", "C-@", "C-/", "C-z", "A-/",
		"C-g", "Escape", "Esc",
		"C-j", "A-j":
		return true
	}
	return isPrintableKey(toks[0])
}

func handlePromptKey(core *SliceCore, seq string, toks []string, res *SliceResult) bool {
	if core.QueryReplaceActive {
		switch core.QueryReplaceStage {
		case "from", "to":
			if len(toks) == 1 {
				t := toks[0]
				if t == "Enter" || t == "RET" || t == "Return" || t == "C-m" {
					if core.QueryReplaceStage == "from" {
						queryReplaceFromAccept(core, res)
					} else {
						queryReplaceBeginMatch(core, res)
					}
					return true
				}
				if t == "C-g" || t == "Escape" || t == "Esc" {
					queryReplaceCancel(core, res)
					return true
				}
			}
		case "confirm":
			return handleQueryReplaceConfirmKey(core, seq, toks, res)
		}
	}
	if len(toks) == 1 {
		t := toks[0]
		if t == "Enter" || t == "RET" || t == "Return" || t == "C-m" {
			if core.PromptKind == "search" {
				searchAcceptOrCancel(core, false, res)
				return true
			}
			return promptAccept(core, res)
		}
		if t == "C-g" || t == "Escape" || t == "Esc" {
			if core.PromptKind == "search" {
				searchAcceptOrCancel(core, true, res)
			} else {
				promptCancel(core, res)
			}
			return true
		}
		if t == "Backspace" || t == "BS" {
			promptBackspace(core, res)
			return true
		}
		if t == "Delete" || t == "C-d" {
			promptDelete(core, res)
			return true
		}
		if t == "Left" || t == "ArrowLeft" || t == "C-b" {
			cursor := promptCursorClamp(core)
			promptMoveCursor(core, utf8PrevPos(core.PromptText, cursor), "prompt-backward-char", res)
			return true
		}
		if t == "Right" || t == "ArrowRight" || t == "C-f" {
			cursor := promptCursorClamp(core)
			promptMoveCursor(core, utf8NextPos(core.PromptText, len(core.PromptText), cursor), "prompt-forward-char", res)
			return true
		}
		if t == "Home" || t == "C-a" {
			promptMoveCursor(core, 0, "prompt-line-start", res)
			return true
		}
		if t == "End" || t == "C-e" {
			promptMoveCursor(core, len(core.PromptText), "prompt-line-end", res)
			return true
		}
		if t == "C-w" {
			promptKillWord(core, res)
			return true
		}
		if t == "C-k" {
			promptKillLine(core, res)
			return true
		}
		if core.PromptKind == "search" && t == "C-s" {
			searchRepeat(core, true, res)
			return true
		}
		if core.PromptKind == "search" && t == "C-r" {
			searchRepeat(core, false, res)
			return true
		}
		if isPrintableKey(t) {
			promptInsert(core, t, res)
			return true
		}
	}
	unboundKey(res, seq)
	return true
}

func normalizeUniversalArg(u int) int {
	if u <= 1 {
		return 1
	}
	if u > 4096 {
		return 4096
	}
	return u
}

func nextLinePosN(b *Buffer, pos, count int) int {
	goal := pos - lineStartPos(b, pos)
	cur := pos
	for i := 0; i < count; i++ {
		start := lineStartPos(b, cur)
		end := lineEndPos(b, cur)
		if end >= len(b.text()) {
			return len(b.text())
		}
		nextStart := end + 1
		nextEnd := lineEndPos(b, nextStart)
		_ = start
		if nextStart+goal > nextEnd {
			cur = nextEnd
		} else {
			cur = nextStart + goal
		}
	}
	return cur
}

func prevLinePosN(b *Buffer, pos, count int) int {
	goal := pos - lineStartPos(b, pos)
	cur := pos
	for i := 0; i < count; i++ {
		start := lineStartPos(b, cur)
		if start == 0 {
			return 0
		}
		prevEnd := start - 1
		prevStart := lineStartPos(b, prevEnd)
		target := prevStart + goal
		if target > prevEnd {
			target = prevEnd
		}
		cur = target
	}
	return cur
}

func handleKey(core *SliceCore, seq string, u int, res *SliceResult) bool {
	count := normalizeUniversalArg(u)
	toks := splitTokens(seq)
	if core.PromptActive {
		core.resetEditChain()
		if core.PromptKind == "search" && !core.QueryReplaceActive {
			if handleSearchPromptKey(core, seq, toks, res) {
				return true
			}
			if !normalKeyBound(seq, toks) {
				unboundKey(res, seq)
				return true
			}
			searchExitKeepPoint(core, res)
			ok := handleKeyNormal(core, seq, toks, count, res)
			coalesceResultDiffs(res)
			return ok
		}
		return handlePromptKey(core, seq, toks, res)
	}
	return handleKeyNormal(core, seq, toks, count, res)
}

func handleKeyNormal(core *SliceCore, seq string, toks []string, u int, res *SliceResult) bool {
	count := normalizeUniversalArg(u)
	preserveKillLine := len(toks) == 1 && toks[0] == "C-k"
	preserveYank := len(toks) == 1 && toks[0] == "A-y"
	preserveComplete := len(toks) == 1 && toks[0] == "A-/"
	core.resetEditChainPreserve(preserveKillLine, preserveYank)
	if !preserveComplete {
		core.resetComplete()
	}
	if len(toks) == 2 && toks[0] == "C-x" {
		switch toks[1] {
		case "C-s":
			setCommand(res, "save")
			return saveInto(core, nil, res)
		case "C-f":
			promptStartOpen(core, res)
			return true
		case "u":
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "undo")
			undoOrRedo(core, false, res)
			return true
		case "C-r", "r":
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "redo")
			undoOrRedo(core, true, res)
			return true
		case "C-x":
			if !requireBuffer(core, res) {
				return false
			}
			markExchangeCore(core, res)
			return true
		case "o":
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "open line")
			return editOpenLineCore(core, res)
		case "t":
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "transpose chars")
			return transposeCharsCore(core, res)
		case "Tab":
			setCommand(res, "indent rigidly")
			if !requireBuffer(core, res) {
				return false
			}
			var args []string
			if count > 1 {
				args = []string{fmt.Sprintf("%d", count)}
			}
			return editIndentCore(core, res, "indent rigidly", args)
		case "C-c":
			setCommand(res, "quit")
			e := addEffect(res, "quit")
			if e != nil {
				effectArg(e, valString(""))
			}
			core.Quit = true
			return true
		default:
			unboundKey(res, seq)
			return true
		}
	}
	if handled, ok := handleEditOpsKey(core, seq, toks, count, res); handled {
		return ok
	}
	if len(toks) == 1 {
		t := toks[0]
		if t == "A->" || t == "End" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "buffer end")
			moveTo(core, len(curBuf(core).text()), res)
			return true
		}
		if t == "A-<" || t == "Home" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "buffer start")
			moveTo(core, 0, res)
			return true
		}
		if t == "A-," {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "top of pane")
			// The canonical slice core has no viewport/scroll state; the host
			// computes the visible edge line and sends set-point. Keep the
			// command a safe no-op here for direct socket/scenario clients.
			return true
		}
		if t == "A-." {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "bottom of pane")
			return true
		}
		if t == "C-f" || t == "Right" || t == "ArrowRight" {
			if !requireBuffer(core, res) {
				return false
			}
			b := curBuf(core)
			setCommand(res, "forward char")
			pos := b.Point
			for i := 0; i < count; i++ {
				pos = utf8NextPos(b.text(), len(b.text()), pos)
			}
			moveTo(core, pos, res)
			return true
		}
		if t == "C-b" || t == "Left" || t == "ArrowLeft" {
			if !requireBuffer(core, res) {
				return false
			}
			b := curBuf(core)
			setCommand(res, "backward char")
			pos := b.Point
			for i := 0; i < count; i++ {
				pos = utf8PrevPos(b.text(), pos)
			}
			moveTo(core, pos, res)
			return true
		}
		if t == "A-f" {
			if !requireBuffer(core, res) {
				return false
			}
			b := curBuf(core)
			setCommand(res, "word forward")
			pos := b.Point
			for i := 0; i < count; i++ {
				next := wordForwardPos(b.text(), pos)
				if next == pos {
					break
				}
				pos = next
			}
			moveTo(core, pos, res)
			return true
		}
		if t == "A-b" {
			if !requireBuffer(core, res) {
				return false
			}
			b := curBuf(core)
			setCommand(res, "word backward")
			pos := b.Point
			for i := 0; i < count; i++ {
				prev := wordBackwardPos(b.text(), pos)
				if prev == pos {
					break
				}
				pos = prev
			}
			moveTo(core, pos, res)
			return true
		}
		if t == "A-d" || t == "A-Delete" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "delete next word")
			return deleteWordCore(core, true, count, res)
		}
		if t == "A-Backspace" || t == "A-BS" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "delete previous word")
			return deleteWordCore(core, false, count, res)
		}
		if t == "A-c" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "capitalize word")
			return caseWordCore(core, editCaseCapitalize, res)
		}
		if t == "A-l" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "lowercase word")
			return caseWordCore(core, editCaseLower, res)
		}
		if t == "A-u" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "uppercase word")
			return caseWordCore(core, editCaseUpper, res)
		}
		if t == "A-t" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "transpose words")
			return transposeWordsCore(core, res)
		}
		if t == "A-=" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "count region")
			return countRegionCore(core, res)
		}
		if t == "C-A-a" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "top level start")
			return topLevelStartCore(core, res, nil)
		}
		if t == "C-A-e" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "top level end")
			return topLevelEndCore(core, res, nil)
		}
		if t == "C-n" || t == "Down" || t == "ArrowDown" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "next line")
			moveTo(core, nextLinePosN(curBuf(core), curBuf(core).Point, count), res)
			return true
		}
		if t == "C-p" || t == "Up" || t == "ArrowUp" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "previous line")
			moveTo(core, prevLinePosN(curBuf(core), curBuf(core).Point, count), res)
			return true
		}
		if t == "C-a" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "line start")
			moveTo(core, lineStartPos(curBuf(core), curBuf(core).Point), res)
			return true
		}
		if t == "C-e" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "line end")
			moveTo(core, lineEndPos(curBuf(core), curBuf(core).Point), res)
			return true
		}
		if t == "C-k" {
			if !requireBuffer(core, res) {
				return false
			}
			return killLineCore(core, res)
		}
		if t == "A-w" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "copy")
			return copyRegionCore(core, res)
		}
		if t == "C-w" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "cut")
			return cutRegionCore(core, res)
		}
		if t == "C-y" {
			if !requireBuffer(core, res) {
				return false
			}
			return yankCore(core, res)
		}
		if t == "A-y" {
			if !requireBuffer(core, res) {
				return false
			}
			return yankRollCore(core, res)
		}
		if t == "C-d" || t == "Delete" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "delete-char")
			deleteForward(core, res)
			return true
		}
		if t == "Backspace" || t == "BS" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "delete-backward")
			deleteBackward(core, res)
			return true
		}
		if t == "Enter" || t == "RET" || t == "Return" || t == "C-m" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "new line and indent")
			return editNewlineAndIndentCore(core, res, nil)
		}
		if t == "Tab" || t == "C-i" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "indent region")
			return editIndentCore(core, res, "indent region", nil)
		}
		if t == "A-%" {
			if !requireBuffer(core, res) {
				return false
			}
			return queryReplaceStart(core, res)
		}
		if t == "C-s" {
			if !requireBuffer(core, res) {
				return false
			}
			searchStart(core, res)
			return true
		}
		if t == "C-r" {
			if !requireBuffer(core, res) {
				return false
			}
			searchStartDirection(core, true, res)
			return true
		}
		if t == "Insert" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "toggle overwrite")
			toggleOverwriteCore(core, res)
			return true
		}
		if t == "C-space" || t == "C-@" {
			if !requireBuffer(core, res) {
				return false
			}
			if count == 4 {
				popMarkCore(core, res)
			} else {
				toggleMarkCore(core, res)
			}
			return true
		}
		if t == "C-/" || t == "C-z" {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "undo")
			undoOrRedo(core, false, res)
			return true
		}
		if t == "A-/" {
			setCommand(res, "complete")
			if !requireBuffer(core, res) {
				return false
			}
			return completeCore(core, res)
		}
		if t == "C-g" || t == "Escape" || t == "Esc" {
			setCommand(res, "keyboard-quit")
			clearMarkCore(core, res)
			e := addEffect(res, "keyboard-quit")
			if e != nil {
				effectArg(e, valString(""))
			}
			if core.Echo != "" {
				echoSet(core, "", res)
			}
			return true
		}
		if t == "Space" || t == "SPC" || t == " " {
			if !requireBuffer(core, res) {
				return false
			}
			setCommand(res, "insert")
			return insertTextCore(core, strings.Repeat(" ", count), res)
		}
		if isPrintableKey(t) {
			if !requireBuffer(core, res) {
				return false
			}
			if t == "/" {
				setCommand(res, "insert /")
				if count > 1 && count <= 16 {
					return editInsertSlashCore(core, res, []string{fmt.Sprintf("%d", count)})
				}
				if count > 16 {
					return insertTextCore(core, strings.Repeat("/", count), res)
				}
				return editInsertSlashCore(core, res, nil)
			}
			if t == "}" && editAllowsSelfIndent(curBuf(core)) {
				setCommand(res, "self insert and indent")
				if count > 1 {
					return editSelfInsertAndIndentCore(core, res,
						[]string{strings.Repeat("}", count)})
				}
				return editSelfInsertAndIndentCore(core, res, nil)
			}
			setCommand(res, "insert")
			return insertTextCore(core, strings.Repeat(t, count), res)
		}
	}
	unboundKey(res, seq)
	return true
}

func pageMoveCore(core *SliceCore, forward bool, res *SliceResult) {
	b := curBuf(core)
	starts := b.ensureLineStarts()
	line, _ := b.lineOfOffset(b.Point)
	target := -1
	if forward {
		for i := line + 1; i < len(starts); i++ {
			if strings.HasPrefix(b.lineSlice(i), "\f") {
				target = starts[i]
				break
			}
		}
		if target < 0 {
			target = len(b.text())
		}
	} else {
		for i := line - 1; i >= 0; i-- {
			if strings.HasPrefix(b.lineSlice(i), "\f") {
				target = starts[i]
				break
			}
		}
		if target < 0 {
			target = 0
		}
	}
	moveTo(core, target, res)
}

func moveCommand(core *SliceCore, cmd string, res *SliceResult) {
	b := curBuf(core)
	target := b.Point
	switch cmd {
	case "buffer end":
		target = len(b.text())
	case "buffer start":
		target = 0
	case "line start":
		target = lineStartPos(b, b.Point)
	case "line end":
		target = lineEndPos(b, b.Point)
	case "forward char":
		target = utf8NextPos(b.text(), len(b.text()), b.Point)
	case "backward char":
		target = utf8PrevPos(b.text(), b.Point)
	case "next line":
		target = nextLinePos(b, b.Point)
	case "previous line":
		target = prevLinePos(b, b.Point)
	case "word forward":
		target = wordForwardPos(b.text(), b.Point)
	case "word backward":
		target = wordBackwardPos(b.text(), b.Point)
	}
	moveTo(core, target, res)
}

func parseCStrtol10(s string) (val int64, end int, converted bool, overflow bool) {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\v' || s[i] == '\f' || s[i] == '\r') {
		i++
	}
	sign := int64(1)
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		if s[i] == '-' {
			sign = -1
		}
		i++
	}
	start := i
	var mag uint64
	maxMag := uint64(math.MaxInt64)
	if sign < 0 {
		maxMag = uint64(math.MaxInt64) + 1
	}
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		d := uint64(s[i] - '0')
		if !overflow {
			if mag > (maxMag-d)/10 {
				overflow = true
			} else {
				mag = mag*10 + d
			}
		}
		i++
	}
	if i == start {
		return 0, 0, false, false
	}
	if overflow {
		return 0, i, true, true
	}
	if sign < 0 {
		if mag == uint64(math.MaxInt64)+1 {
			val = math.MinInt64
		} else {
			val = -int64(mag)
		}
	} else {
		val = int64(mag)
	}
	return val, i, true, false
}

func parseStrtolExact(s string) (int64, bool, bool) {
	val, end, converted, overflow := parseCStrtol10(s)
	if !converted || overflow || end != len(s) {
		return val, false, overflow
	}
	return val, true, false
}

/* commandKnown mirrors handleCommandInner + handleEditOpsCommand names so
 * an unknown command error probe leaves an active search untouched (no
 * binding resolved), while a known command ends search and runs normally. */
func commandKnown(cmd string) bool {
	switch cmd {
	case "save", "open",
		"line end", "line start", "buffer end", "buffer start",
		"page forward", "page backward", "select all",
		"forward char", "backward char", "next line", "previous line",
		"word forward", "word backward",
		"top of pane", "bottom of pane", "set-point", "set-selection",
		"undo", "redo", "complete", "newline", "insert", "insert-tab",
		"delete-backward", "delete-char", "delete next word",
		"delete previous word", "capitalize word", "lowercase word",
		"uppercase word", "transpose words", "transpose chars",
		"count region", "top level start", "top level end",
		"search", "search-exit", "query-replace", "prompt-open",
		"set-mark", "mark-set", "set mark",
		"unset-mark", "clear-mark", "mark-unset", "unset mark",
		"mark-exchange", "exchange-mark", "mark exchange",
		"activate-mark", "activate mark",
		"copy", "copy-region", "cut", "cut-region",
		"cut-line", "cut line", "kill-line", "kill line",
		"yank", "paste", "yank-roll", "paste-roll", "yank roll",
		"paste roll", "yank-text", "paste-text", "echo", "quit",
		"indent line", "indent region", "indent buffer",
		"unindent line", "unindent region", "unindent buffer",
		"indent rigidly", "comment region", "uncomment region",
		"toggle comment region", "flush trailing whitespace",
		"delete trailing whitespace", "flush lines", "flush lines regex",
		"keep lines", "keep lines regex", "trim", "untabify",
		"sort buffer lines", "sort lines",
		"new line", "new-line", "open line", "open-line",
		"new line and indent", "new-line-and-indent",
		"insert /", "insert-slash", "self insert and indent",
		"self-insert-and-indent", "toggle overwrite":
		return true
	}
	return false
}

func handleCommand(core *SliceCore, ev SliceEvent, res *SliceResult) bool {
	if core.PromptActive && core.PromptKind == "search" && !core.QueryReplaceActive &&
		commandKnown(ev.S1) {
		searchExitKeepPoint(core, res)
		ok := handleCommandInner(core, ev, res)
		coalesceResultDiffs(res)
		return ok
	}
	return handleCommandInner(core, ev, res)
}

func handleCommandInner(core *SliceCore, ev SliceEvent, res *SliceResult) bool {
	cmd := ev.S1
	setCommand(res, cmd)
	core.resetEditChainPreserve(isKillLineCommand(cmd), isYankRollCommand(cmd))
	if cmd != "complete" {
		core.resetComplete()
	}
	arg0 := func() *string {
		if len(ev.Args) > 0 {
			s := ev.Args[0]
			return &s
		}
		return nil
	}()
	switch cmd {
	case "save":
		return saveInto(core, arg0, res)
	case "open":
		if arg0 == nil {
			failResult(res, "open command needs a path")
			return false
		}
		return openInto(core, *arg0, res)
	case "line end", "line start", "buffer end", "buffer start",
		"forward char", "backward char", "next line", "previous line",
		"word forward", "word backward":
		if !requireBuffer(core, res) {
			return false
		}
		moveCommand(core, cmd, res)
		return true
	case "page forward", "page backward":
		if !requireBuffer(core, res) {
			return false
		}
		pageMoveCore(core, cmd == "page forward", res)
		return true
	case "select all":
		if !requireBuffer(core, res) {
			return false
		}
		setSelectionCore(core, 0, len(curBuf(core).text()), res)
		return true
	case "toggle overwrite":
		if !requireBuffer(core, res) {
			return false
		}
		toggleOverwriteCore(core, res)
		return true
	case "top of pane", "bottom of pane":
		if !requireBuffer(core, res) {
			return false
		}
		// No viewport exists in the canonical slice core: the host resolves
		// the visible pane edge from pane scroll state and applies set-point.
		return true
	case "set-point":
		if !requireBuffer(core, res) {
			return false
		}
		if arg0 == nil || *arg0 == "" {
			failResult(res, "set-point needs an offset")
			return false
		}
		val, ok, _ := parseStrtolExact(*arg0)
		if !ok || val < 0 {
			failResult(res, "set-point offset must be a non-negative integer")
			return false
		}
		moveTo(core, int(val), res)
		return true
	case "set-selection":
		if !requireBuffer(core, res) {
			return false
		}
		if len(ev.Args) < 2 {
			failResult(res, "set-selection needs anchor and point")
			return false
		}
		anchor, okA, _ := parseStrtolExact(ev.Args[0])
		point, okP, _ := parseStrtolExact(ev.Args[1])
		if !okA || !okP || anchor < 0 || point < 0 {
			failResult(res, "set-selection offsets must be non-negative integers")
			return false
		}
		setSelectionCore(core, int(anchor), int(point), res)
		return true
	case "undo":
		if !requireBuffer(core, res) {
			return false
		}
		undoOrRedo(core, false, res)
		return true
	case "redo":
		if !requireBuffer(core, res) {
			return false
		}
		undoOrRedo(core, true, res)
		return true
	case "complete":
		if !requireBuffer(core, res) {
			return false
		}
		return completeCore(core, res)
	case "newline":
		if !requireBuffer(core, res) {
			return false
		}
		return editNewlineCore(core, res)
	case "insert", "insert-tab":
		if !requireBuffer(core, res) {
			return false
		}
		text := ""
		if cmd == "insert-tab" {
			text = "\t"
		} else if arg0 != nil {
			text = *arg0
		}
		return insertTextCore(core, text, res)
	case "delete-backward":
		if !requireBuffer(core, res) {
			return false
		}
		deleteBackward(core, res)
		return true
	case "delete-char":
		if !requireBuffer(core, res) {
			return false
		}
		deleteForward(core, res)
		return true
	case "delete next word":
		if !requireBuffer(core, res) {
			return false
		}
		return deleteWordCore(core, true, 1, res)
	case "delete previous word":
		if !requireBuffer(core, res) {
			return false
		}
		return deleteWordCore(core, false, 1, res)
	case "capitalize word":
		if !requireBuffer(core, res) {
			return false
		}
		return caseWordCore(core, editCaseCapitalize, res)
	case "lowercase word":
		if !requireBuffer(core, res) {
			return false
		}
		return caseWordCore(core, editCaseLower, res)
	case "uppercase word":
		if !requireBuffer(core, res) {
			return false
		}
		return caseWordCore(core, editCaseUpper, res)
	case "transpose words":
		if !requireBuffer(core, res) {
			return false
		}
		return transposeWordsCore(core, res)
	case "transpose chars":
		if !requireBuffer(core, res) {
			return false
		}
		return transposeCharsCore(core, res)
	case "count region":
		if !requireBuffer(core, res) {
			return false
		}
		return countRegionCore(core, res)
	case "top level start":
		if !requireBuffer(core, res) {
			return false
		}
		return topLevelStartCore(core, res, ev.Args)
	case "top level end":
		if !requireBuffer(core, res) {
			return false
		}
		return topLevelEndCore(core, res, ev.Args)
	case "search":
		if !requireBuffer(core, res) {
			return false
		}
		searchStart(core, res)
		return true
	case "search-exit":
		for _, e := range res.Effects {
			if e.Name == "search-exit" {
				return true
			}
		}
		e := addEffect(res, "search-exit")
		if e != nil {
			effectArg(e, valString(""))
		}
		return true
	case "query-replace":
		if !requireBuffer(core, res) {
			return false
		}
		return queryReplaceStart(core, res)
	case "prompt-open":
		promptStartOpen(core, res)
		return true
	case "set-mark", "mark-set", "set mark":
		if !requireBuffer(core, res) {
			return false
		}
		setMarkCore(core, res)
		return true
	case "unset-mark", "clear-mark", "mark-unset", "unset mark":
		if !requireBuffer(core, res) {
			return false
		}
		clearMarkCore(core, res)
		return true
	case "mark-exchange", "exchange-mark", "mark exchange":
		if !requireBuffer(core, res) {
			return false
		}
		markExchangeCore(core, res)
		return true
	case "activate-mark", "activate mark":
		if !requireBuffer(core, res) {
			return false
		}
		if !curBuf(core).HasMark {
			echoSet(core, "Set a mark first", res)
		} else {
			curBuf(core).MarkActive = true
			e := addEffect(res, "activate-mark")
			if e != nil {
				effectArg(e, valString(curBuf(core).Name))
			}
		}
		return true
	case "copy", "copy-region":
		if !requireBuffer(core, res) {
			return false
		}
		return copyRegionCore(core, res)
	case "cut", "cut-region":
		if !requireBuffer(core, res) {
			return false
		}
		return cutRegionCore(core, res)
	case "cut-line", "cut line", "kill-line", "kill line":
		if !requireBuffer(core, res) {
			return false
		}
		return killLineCore(core, res)
	case "yank", "paste":
		if !requireBuffer(core, res) {
			return false
		}
		return yankCore(core, res)
	case "yank-roll", "paste-roll", "yank roll", "paste roll":
		if !requireBuffer(core, res) {
			return false
		}
		return yankRollCore(core, res)
	case "yank-text", "paste-text":
		if !requireBuffer(core, res) {
			return false
		}
		if arg0 == nil {
			failResult(res, cmd+" needs text")
			return false
		}
		return yankTextCore(core, *arg0, res)
	case "echo":
		text := ""
		if arg0 != nil {
			text = *arg0
		}
		e := addEffect(res, "echo")
		if e != nil {
			effectArg(e, valString(text))
		}
		echoSet(core, text, res)
		return true
	case "quit":
		e := addEffect(res, "quit")
		if e != nil {
			effectArg(e, valString(""))
		}
		core.Quit = true
		return true
	default:
		if handled, ok := handleEditOpsCommand(core, cmd, ev.Args, res); handled {
			return ok
		}
		failResult(res, fmt.Sprintf("unsupported command: %s", cmd))
		return false
	}
}

/* ------------------------------------------------------------------------- */
/* Event conversion */

func parseStrtolNode(node *SxNode) (int, bool) {
	if node == nil || node.Kind != SXAtom {
		return 0, false
	}
	val, ok, _ := parseStrtolExact(node.Value)
	if !ok {
		return 0, false
	}
	return int(val), true
}

func eventFromNode(node *SxNode) (SliceEvent, string) {
	var ev SliceEvent
	if node == nil || node.Kind != SXList {
		return ev, "event must be a list"
	}
	head, ok := sxHeadOK(node)
	if !ok {
		return ev, "event list is empty"
	}
	switch head {
	case "key":
		if (len(node.Items) != 2 && len(node.Items) != 3) ||
			!sxIsString(node.Items[1]) {
			return ev, "key form is (key \"<seq>\")"
		}
		ev.Type = SLICE_EVENT_KEY
		ev.HasS1 = true
		ev.S1 = node.Items[1].Value
		if len(node.Items) == 3 {
			u, okU := parseStrtolNode(node.Items[2])
			if !okU || u < 1 {
				return ev, "key universal argument must be a positive integer"
			}
			ev.U = u
		}
		return ev, ""
	case "type":
		if len(node.Items) != 2 || !sxIsString(node.Items[1]) {
			return ev, "type form is (type \"<text>\")"
		}
		ev.Type = SLICE_EVENT_TYPE
		ev.HasS1 = true
		ev.S1 = node.Items[1].Value
		return ev, ""
	case "open":
		if len(node.Items) != 2 || !sxIsString(node.Items[1]) ||
			!pathAttemptOK(node.Items[1].Value) {
			return ev, "open form needs a path string"
		}
		ev.Type = SLICE_EVENT_OPEN
		ev.HasS1 = true
		ev.S1 = node.Items[1].Value
		return ev, ""
	case "save":
		if len(node.Items) != 1 && len(node.Items) != 2 {
			return ev, "save form is (save [\"<path>\"])"
		}
		if len(node.Items) == 2 &&
			(!sxIsString(node.Items[1]) || !pathAttemptOK(node.Items[1].Value)) {
			return ev, "save path must be a path string"
		}
		ev.Type = SLICE_EVENT_SAVE
		if len(node.Items) == 2 {
			ev.HasS1 = true
			ev.S1 = node.Items[1].Value
		}
		return ev, ""
	case "resize":
		if len(node.Items) != 3 {
			return ev, "resize form is (resize <cols> <rows>)"
		}
		i1, ok1 := parseStrtolNode(node.Items[1])
		i2, ok2 := parseStrtolNode(node.Items[2])
		if !ok1 || !ok2 || i1 < 1 || i2 < 1 {
			return ev, "resize form is (resize <cols> <rows>)"
		}
		ev.Type = SLICE_EVENT_RESIZE
		ev.I1 = i1
		ev.I2 = i2
		return ev, ""
	case "inject":
		if len(node.Items) < 4 || node.Items[1].Kind != SXAtom {
			return ev, "inject form is (inject shell|lsp ...)"
		}
		ev.Type = SLICE_EVENT_INJECT
		ev.S1 = node.Items[1].Value
		if ev.S1 == "shell" {
			if len(node.Items) != 4 || !sxIsString(node.Items[2]) || !sxIsString(node.Items[3]) {
				return ev, "inject shell form is (shell \"<id>\" \"<text>\")"
			}
			ev.S2 = node.Items[2].Value
			ev.S3 = node.Items[3].Value
			return ev, ""
		}
		if ev.S1 == "lsp" {
			if len(node.Items) != 5 || !sxIsString(node.Items[2]) ||
				!sxIsString(node.Items[3]) || !sxIsString(node.Items[4]) {
				return ev, "inject lsp form is (lsp \"<id>\" \"<method>\" \"<json>\")"
			}
			ev.S2 = node.Items[2].Value
			ev.S3 = node.Items[3].Value
			ev.S4 = node.Items[4].Value
			return ev, ""
		}
		return ev, "inject kind must be shell or lsp"
	case "command":
		if len(node.Items) < 2 || !sxIsString(node.Items[1]) {
			return ev, "command form is (command \"<name>\" [args...])"
		}
		ev.Type = SLICE_EVENT_COMMAND
		ev.HasS1 = true
		ev.S1 = node.Items[1].Value
		argc := len(node.Items) - 2
		if argc > SLICE_MAX_ARGS {
			return ev, fmt.Sprintf("command has too many args (max %d)", SLICE_MAX_ARGS)
		}
		ev.Args = make([]string, argc)
		for i := 0; i < argc; i++ {
			a := node.Items[i+2]
			if a.Kind != SXAtom && a.Kind != SXString {
				return ev, "command args must be strings or integers"
			}
			ev.Args[i] = a.Value
		}
		return ev, ""
	}
	return ev, fmt.Sprintf("unknown event %s", head)
}

/* ------------------------------------------------------------------------- */
/* Apply */

func sliceApply(core *SliceCore, ev SliceEvent, res *SliceResult) bool {
	skipTextDiffs := res.SkipTextDiffs
	*res = SliceResult{OK: true, Command: "none", SkipTextDiffs: skipTextDiffs}
	if ev.Type != SLICE_EVENT_KEY && ev.Type != SLICE_EVENT_COMMAND {
		core.resetComplete()
	}
	// Todo 134: user key/text/command/save input clears a stale prior echo
	// after the handler runs (handlers can inspect/update echo as before;
	// an explicit echoSet in this apply is kept, otherwise old echo clears).
	clearEcho := ev.Type == SLICE_EVENT_KEY || ev.Type == SLICE_EVENT_TYPE ||
		ev.Type == SLICE_EVENT_COMMAND || ev.Type == SLICE_EVENT_SAVE
	oldEcho := ""
	oldTouch := uint64(0)
	if clearEcho {
		oldEcho = core.Echo
		oldTouch = core.echoTouch
	}
	ok := true
	switch ev.Type {
	case SLICE_EVENT_OPEN:
		setCommand(res, "open")
		path := ""
		if ev.HasS1 {
			path = ev.S1
		}
		ok = openInto(core, path, res)
	case SLICE_EVENT_KEY:
		seq := ""
		if ev.HasS1 {
			seq = ev.S1
		}
		ok = handleKey(core, seq, ev.U, res)
	case SLICE_EVENT_TYPE:
		core.resetEditChain()
		text := ""
		if ev.HasS1 {
			text = ev.S1
		}
		if core.PromptActive {
			promptInsert(core, text, res)
			ok = true
		} else if !requireBuffer(core, res) {
			ok = false
		} else if text == "/" {
			setCommand(res, "insert /")
			ok = editInsertSlashCore(core, res, nil)
		} else if text == "}" && editAllowsSelfIndent(curBuf(core)) {
			setCommand(res, "self insert and indent")
			ok = editSelfInsertAndIndentCore(core, res, nil)
		} else {
			setCommand(res, "insert")
			ok = insertTextCore(core, text, res)
		}
	case SLICE_EVENT_SAVE:
		setCommand(res, "save")
		if ev.HasS1 {
			path := ev.S1
			ok = saveInto(core, &path, res)
		} else {
			ok = saveInto(core, nil, res)
		}
	case SLICE_EVENT_RESIZE:
		if ev.I1 < 1 || ev.I2 < 1 {
			setCommand(res, "resize")
			failResult(res, "resize requires positive cols and rows")
			ok = false
		} else {
			setCommand(res, "resize")
			oldSize := fmt.Sprintf("%dx%d", core.Cols, core.Rows)
			newSize := fmt.Sprintf("%dx%d", ev.I1, ev.I2)
			core.Cols = ev.I1
			core.Rows = ev.I2
			e := addEffect(res, "resize")
			if e != nil {
				effectArg(e, valInt(ev.I1))
				effectArg(e, valInt(ev.I2))
			}
			resultDiff(res, "viewport.size", valString(oldSize), valString(newSize))
		}
	case SLICE_EVENT_INJECT:
		setCommand(res, "inject")
		e := addEffect(res, "inject")
		if e != nil {
			kind := ev.S1
			id := ev.S2
			effectArg(e, valString(kind))
			effectArg(e, valString(id))
			if kind == "lsp" {
				effectArg(e, valString(ev.S3))
				effectArg(e, valString(ev.S4))
			} else {
				effectArg(e, valString(ev.S3))
			}
		}
	case SLICE_EVENT_COMMAND:
		ok = handleCommand(core, ev, res)
	case SLICE_EVENT_QUIT:
		setCommand(res, "quit")
		e := addEffect(res, "quit")
		if e != nil {
			effectArg(e, valString(""))
		}
		core.Quit = true
	}
	if clearEcho && core.echoTouch == oldTouch && core.Echo == oldEcho &&
		core.Echo != "" {
		echoSet(core, "", res)
	}
	res.OK = ok
	return ok
}
