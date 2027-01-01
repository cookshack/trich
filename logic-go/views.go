package logic

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Split ratio (first-child fraction) bounds and default. A split node with
// Ratio <= 0 uses the historical 50/50 geometry exactly (total/2) so default
// layouts stay byte/geometry-identical to pre-ratio output.
const (
	splitDefaultRatio = 0.5
	splitMinRatio     = 0.1
	splitMaxRatio     = 0.9
	splitMinCells     = 2
)

const (
	viewKindEditable = "editable"
	viewKindExternal = "external-stream"
	viewKindListing  = "listing"
	viewKindOutput   = "output"
	// viewKindProcesses is the additive non-editable top/processes surface.
	viewKindProcesses = "processes"
	// viewKindMarkdown is the additive non-editable rendered markdown surface.
	viewKindMarkdown = "markdown"
	// viewKindBuiltin is the additive non-editable, service-owned persistent
	// host-rendered built-in surface (todo 098): About, Options, Samples, Man,
	// Buffers, Describe, Describe Command, Messages, VC, Test Buf.
	viewKindBuiltin = "builtin"
	// viewKindCompare is the additive read-only unified patch view produced by
	// the native buffer comparison op (GAP-02).
	viewKindCompare = "compare"
)

// Persistent built-in surface metadata (todo 098). The service owns identity/
// layout/ring/scroll/selection policy and restore identity only; host-rendered
// content (About/Options/Man/VC/Messages/etc.) stays host-side per record.
const (
	builtinSurfaceAbout            = "about"
	builtinSurfaceOptions          = "options"
	builtinSurfaceSamples          = "samples"
	builtinSurfaceMan              = "man"
	builtinSurfaceBuffers          = "buffers"
	builtinSurfaceDescribe         = "describe"
	builtinSurfaceDescribeCommand  = "describe-command"
	builtinSurfaceDescribeBindings = "describe-bindings"
	builtinSurfaceMessages         = "messages"
	builtinSurfaceVC               = "vc"
	builtinSurfaceSearch           = "search"
	builtinSurfaceTestBuf          = "test-buf"
	builtinSurfaceCodeSessions     = "code-sessions"
	builtinSurfaceCodeNew          = "code-new"
	builtinSurfaceAttention        = "attention"

	builtinModeReadOnly = "read-only"

	// Restore policy: identity survives restore with canonical view identity/
	// layout/ring/scroll; content is never persisted on the service side and
	// host content is rebuilt (identity) or restored cleared (cleared, for
	// transient Man/Messages/VC content).
	builtinRestoreIdentity = "identity"
	builtinRestoreCleared  = "cleared"

	builtinMaxLineCount     = 1000000
	builtinMaxScroll        = 1000000
	builtinMaxSelectedBytes = 128

	// Persistent New Code Session draft bounds (additive multi-instance
	// builtin surface). Draft text is user input bounded like the host prompt;
	// mount selections are bounded safe paths revalidated against live
	// code-mounts candidates on restore.
	codeNewDraftMaxBytes = 65536
	codeNewMountMax      = 64
	codeNewMountPathMax  = 1024
)

type builtinSurfaceSpec struct {
	Surface       string
	Title         string
	RestorePolicy string
	// Multi allows more than one live instance (unique view ID per draft)
	// instead of the singleton per-surface reuse map.
	Multi bool
	// ByDir keys instances by normalized current directory (Code Sessions).
	ByDir bool
}

var builtinSurfaceOrder = []string{
	builtinSurfaceAbout,
	builtinSurfaceOptions,
	builtinSurfaceSamples,
	builtinSurfaceMan,
	builtinSurfaceBuffers,
	builtinSurfaceDescribe,
	builtinSurfaceDescribeCommand,
	builtinSurfaceDescribeBindings,
	builtinSurfaceMessages,
	builtinSurfaceVC,
	builtinSurfaceSearch,
	builtinSurfaceTestBuf,
	builtinSurfaceCodeSessions,
	builtinSurfaceCodeNew,
	builtinSurfaceAttention,
}

var builtinSurfaceSpecs = map[string]builtinSurfaceSpec{
	builtinSurfaceAbout:            {Surface: builtinSurfaceAbout, Title: "About", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceOptions:          {Surface: builtinSurfaceOptions, Title: "Options", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceSamples:          {Surface: builtinSurfaceSamples, Title: "Samples", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceMan:              {Surface: builtinSurfaceMan, Title: "Man", RestorePolicy: builtinRestoreCleared},
	builtinSurfaceBuffers:          {Surface: builtinSurfaceBuffers, Title: "Buffers", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceDescribe:         {Surface: builtinSurfaceDescribe, Title: "Describe Buffer", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceDescribeCommand:  {Surface: builtinSurfaceDescribeCommand, Title: "Describe Cmd", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceDescribeBindings: {Surface: builtinSurfaceDescribeBindings, Title: "Key Bindings", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceMessages:         {Surface: builtinSurfaceMessages, Title: "Messages", RestorePolicy: builtinRestoreCleared},
	builtinSurfaceVC:               {Surface: builtinSurfaceVC, Title: "VC", RestorePolicy: builtinRestoreCleared},
	builtinSurfaceSearch:           {Surface: builtinSurfaceSearch, Title: "Search", RestorePolicy: builtinRestoreCleared},
	builtinSurfaceTestBuf:          {Surface: builtinSurfaceTestBuf, Title: "Test Buf", RestorePolicy: builtinRestoreIdentity},
	builtinSurfaceCodeSessions:     {Surface: builtinSurfaceCodeSessions, Title: "Code Sessions", RestorePolicy: builtinRestoreIdentity, ByDir: true},
	builtinSurfaceCodeNew:          {Surface: builtinSurfaceCodeNew, Title: "New Code Session", RestorePolicy: builtinRestoreIdentity, Multi: true},
	builtinSurfaceAttention:        {Surface: builtinSurfaceAttention, Title: "Code Overview", RestorePolicy: builtinRestoreIdentity},
}

// normalizeBuiltinSurface accepts the canonical built-in surface tokens plus
// the two host-style aliases for Describe Buffer / Describe Command.
func normalizeBuiltinSurface(raw string) (builtinSurfaceSpec, bool) {
	surface := raw
	switch raw {
	case "describe-buffer":
		surface = builtinSurfaceDescribe
	case "describe-cmd":
		surface = builtinSurfaceDescribeCommand
	case "code-overview":
		surface = builtinSurfaceAttention
	}
	spec, ok := builtinSurfaceSpecs[surface]
	return spec, ok
}

// builtinViewState is the bounded service-side metadata for one persistent
// built-in view record. It never stores host-rendered content, paths, env, or
// secrets; selection/cursor/line_count are live-only and never persisted.
type builtinViewState struct {
	Surface       string `json:"surface"`
	Mode          string `json:"mode"`
	RestorePolicy string `json:"restore_policy"`
	Cursor        int    `json:"cursor"`
	Selected      string `json:"selected,omitempty"`
	LineCount     int    `json:"line_count,omitempty"`
	// ByDir builtin surface instance key (Code Sessions current directory).
	Dir string `json:"dir,omitempty"`
	// Additive New Code Session draft state (surface code-new only). Safe
	// bounded title/initial-prompt draft, selected mount paths (revalidated
	// against live code-mounts on restore), title/mount focus + cursor/scroll
	// and the interactive initial-prompt flag. Never contains secrets.
	Draft         string   `json:"draft,omitempty"`
	DraftCursor   int      `json:"draft_cursor,omitempty"`
	Mounts        []string `json:"mounts,omitempty"`
	MountsSet     bool     `json:"mounts_set,omitempty"`
	Focus         string   `json:"focus,omitempty"`
	MountCursor   int      `json:"mount_cursor,omitempty"`
	MountScroll   int      `json:"mount_scroll,omitempty"`
	InitialPrompt bool     `json:"initial_prompt,omitempty"`
	// Per-draft agent/thinking/model controls for a new Code session.
	Agent    string `json:"agent,omitempty"`
	Thinking string `json:"thinking,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Variant  string `json:"variant,omitempty"`
}

func newBuiltinViewState(surface string) *builtinViewState {
	spec, ok := normalizeBuiltinSurface(surface)
	if !ok {
		return nil
	}
	return &builtinViewState{
		Surface:       spec.Surface,
		Mode:          builtinModeReadOnly,
		RestorePolicy: spec.RestorePolicy,
	}
}

func (b *builtinViewState) clone() *builtinViewState {
	if b == nil {
		return nil
	}
	c := *b
	if b.Mounts != nil {
		c.Mounts = append([]string(nil), b.Mounts...)
	}
	return &c
}

// processesPayloadForState is implemented in processes.go; kept here as a
// compile-time guard that the surface kind constant is shared.

// Negotiated windowed view (view_schema 2 / view-window-v1) bounds.
// Active tabs carry only viewport rows plus overscan, never the full
// lines[]/buffer.text. All limits are deterministic and reported to clients.
const (
	viewWindowOverscan     = 4
	viewWindowMaxLines     = 256
	viewWindowMaxLineBytes = 4 << 10
	viewWindowMaxBytes     = 256 << 10
	viewRangeMaxLines      = 256
	viewRangeMaxBytes      = 256 << 10
	// view-point click mapping mirrors host offset_for_text/expand_line
	// display-cell semantics (tab stops every 8 columns; control/C0 and each
	// UTF-8 rune/lead-byte step is one cell, including invalid bytes) and
	// rejects absurd/overflowing line/col counters instead of looping.
	viewPointTabWidth   = 8
	viewPointMaxCounter = 1 << 30
	// paneModelineRows is the fixed per-pane top modeline row reserved by the
	// renderer inside each pane rect for non-Dir surfaces. Pane rect/viewport
	// rows keep their raw wire meaning; scroll/reveal/window row math below
	// uses content rows (raw pane rows minus this modeline chrome) so editable
	// bottom-end scroll can reach the final line without breaking canonical
	// layout contracts. Dir panes treat their top path header as the
	// modeline-equivalent row (todo 130): they report modeline_rows=0 and
	// content_rows=rows and subtract only the fixed Dir path header row in
	// listing scroll/reveal/window math.
	paneModelineRows = 1
)

type viewRect struct {
	X    int `json:"x"`
	Y    int `json:"y"`
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

type viewPaneViewport struct {
	Cols      int `json:"cols"`
	Rows      int `json:"rows"`
	FirstLine int `json:"first_line"`
	// Additive per-pane content geometry (todo 127/130): Rows stays the raw
	// pane rect row count; ModelineRows is the top modeline chrome and
	// ContentRows the rows below it usable by pane content. Both are bounded
	// non-negative and partition Rows. Non-Dir surfaces keep the fixed
	// modeline_rows=1/content_rows=rows-1 contract; Dir surfaces use
	// modeline_rows=0/content_rows=rows because the pinned path header is the
	// top line (no separate modeline row above it). Fields are emitted even
	// when zero so Dir modeline_rows=0 is explicit on the wire; legacy/absent
	// metadata defaults to one modeline row (content rows derived).
	ModelineRows int `json:"modeline_rows"`
	ContentRows  int `json:"content_rows"`
	// BottomInset is window-owned Code prompt/steer panel height in rows.
	// It is additive, transient, never persisted, and subtracted from the
	// usable table viewport for scroll/window math without changing the raw
	// pane geometry above.
	BottomInset int `json:"bottom_inset,omitempty"`
}

// paneIsDirSurface reports whether rec is a Dir listing surface. Dir panes
// have no extra top modeline row host-side (the pinned path header is the
// top modeline-equivalent row); all other surfaces keep the 127 modeline.
func paneIsDirSurface(rec *serviceViewRec) bool {
	return rec != nil && rec.Kind == viewKindListing && rec.Dir != nil
}

// paneSurfaceModelineRows returns the top modeline rows for rec's surface.
func paneSurfaceModelineRows(rec *serviceViewRec) int {
	if paneIsDirSurface(rec) {
		return 0
	}
	return paneModelineRows
}

// paneContentGeometryFor splits raw pane rect rows into bounded top modeline
// rows and content rows below the modeline for rec's view surface. Dir
// surfaces reserve 0 modeline rows (content_rows=rows); non-Dir surfaces
// reserve one modeline row (content_rows=rows-1, bounded to 0 for one-row
// panes). Wire geometry is allowed to be 0 for a one-row pane;
// scrolling/reveal math clamps to at least one row.
func paneContentGeometryFor(rec *serviceViewRec, paneRows int) (modelineRows, contentRows int) {
	if paneRows < 1 {
		paneRows = 1
	}
	modelineRows = paneSurfaceModelineRows(rec)
	if modelineRows > paneRows {
		modelineRows = paneRows
	}
	contentRows = paneRows - modelineRows
	if contentRows < 0 {
		contentRows = 0
	}
	return modelineRows, contentRows
}

// paneContentGeometry is the non-Dir (modeline_rows=1) geometry helper.
func paneContentGeometry(paneRows int) (modelineRows, contentRows int) {
	return paneContentGeometryFor(nil, paneRows)
}

// paneContentRowsForSurface returns the usable content rows below the modeline
// row for rec's surface (at least 1 for viewport/scroll math even inside
// one-row panes). Dir surfaces use raw pane rows minus only the fixed path
// header row in paneTableRowsFor.
func paneContentRowsForSurface(rec *serviceViewRec, paneRows int) int {
	_, content := paneContentGeometryFor(rec, paneRows)
	if content < 1 {
		return 1
	}
	return content
}

// paneContentRowsFor returns the non-Dir usable content rows below the
// modeline row (at least 1 for viewport/scroll math even inside one-row
// panes).
func paneContentRowsFor(paneRows int) int {
	return paneContentRowsForSurface(nil, paneRows)
}

// paneViewportGeometryValid reports whether vp carries bounded additive
// viewport geometry matching rec's surface contract: Dir panes must expose
// modeline_rows=0/content_rows=rows; non-Dir panes keep
// modeline_rows=1/content_rows=rows-1 (bounded for one-row panes).
func paneViewportGeometryValid(rec *serviceViewRec, vp *viewPaneViewport, paneRows int) bool {
	if vp == nil {
		return false
	}
	if paneRows < 1 {
		paneRows = 1
	}
	if vp.ModelineRows < 0 || vp.ContentRows < 0 ||
		vp.ModelineRows > paneRows || vp.ContentRows > paneRows ||
		vp.ContentRows+vp.ModelineRows > paneRows {
		return false
	}
	wantModeline, wantContent := paneContentGeometryFor(rec, paneRows)
	return vp.ModelineRows == wantModeline && vp.ContentRows == wantContent
}

// paneViewportContentRows resolves content rows from validated viewport
// metadata when present, otherwise derives them from the raw pane rows.
// Bounds validation is additive: modeline_rows=0 (Dir) and 1 (non-Dir) plus
// their partition of raw pane rows are accepted.
func paneViewportContentRows(vp *viewPaneViewport, paneRows int) int {
	if vp != nil && vp.ModelineRows >= 0 && vp.ModelineRows <= paneModelineRows &&
		vp.ContentRows >= 0 && vp.ContentRows <= paneRows &&
		vp.ContentRows+vp.ModelineRows <= paneRows {
		if vp.ContentRows < 1 {
			return 1
		}
		return vp.ContentRows
	}
	return paneContentRowsFor(paneRows)
}

// paneTableRowsFor returns the scrolling rows visible in a pane's content
// area after the per-pane modeline and any fixed view-specific chrome (Dir
// path header, processes summary/header rows). Dir surfaces have
// modeline_rows=0 so their content rows equal raw pane rows and only the
// fixed path header row is subtracted (one more visible listing row than the
// old modeline+header layout). The result is always >= 1.
func paneTableRowsFor(rec *serviceViewRec, paneRows int) int {
	tableRows := paneContentRowsForSurface(rec, paneRows)
	if rec != nil {
		switch rec.Kind {
		case viewKindProcesses:
			hdr := 0
			if rec.Processes != nil {
				hdr = processesHeaderRows(&rec.Processes.Summary,
					rec.Processes.ShowPerCPU, rec.Processes.ShowMemLines)
			} else {
				hdr = processesHeaderRows(nil, true, true)
			}
			tableRows -= hdr
		case viewKindListing:
			if rec.Dir != nil {
				// Dir buffers pin a one-row Trich-style path header above the
				// scrolling entry rows.
				tableRows--
			}
		case viewKindOutput:
			// Shell/compile output panes append one host footer content line
			// (Bred .shell-exit-w) after the final output line whenever there
			// is room for modeline+body+footer. Scroll/reveal/window clamping
			// reserves that trailing row so the final output line/footer can
			// scroll into view (no one-row service/host mismatch). Interactive
			// Shell has no footer row: its busy/exit state lives on the modeline.
			if !(rec.Output != nil && rec.Output.Interactive) && tableRows >= 2 {
				tableRows--
			}
		}
	}
	if tableRows < 1 {
		tableRows = 1
	}
	return tableRows
}

// paneBottomInset returns the transient bottom inset rows for a pane.
func (vm *viewManager) paneBottomInset(paneID string) int {
	if vm == nil || paneID == "" || vm.bottomInsets == nil {
		return 0
	}
	if n := vm.bottomInsets[paneID]; n > 0 {
		return n
	}
	return 0
}

// setPaneBottomInset updates the transient bottom inset for a pane.
func (vm *viewManager) setPaneBottomInset(paneID string, rows int) {
	if vm == nil || paneID == "" {
		return
	}
	if vm.bottomInsets == nil {
		vm.bottomInsets = make(map[string]int)
	}
	if rows <= 0 {
		delete(vm.bottomInsets, paneID)
		return
	}
	vm.bottomInsets[paneID] = rows
}

// effectiveTableRowsForPane returns scrolling rows visible after subtracting a
// transient window-owned bottom inset (Code prompt/steer panel). It never goes
// below one row so a tiny pane still keeps a transcript row visible.
func (vm *viewManager) effectiveTableRowsForPane(paneID string, rec *serviceViewRec, paneRows int) int {
	rows := paneTableRowsFor(rec, paneRows)
	if inset := vm.paneBottomInset(paneID); inset > 0 {
		rows -= inset
		if rows < 1 {
			rows = 1
		}
	}
	return rows
}

// viewWindowLimits documents the deterministic caps applied to a window.
type viewWindowLimits struct {
	MaxLines     int `json:"max_lines"`
	MaxLineBytes int `json:"max_line_bytes"`
	MaxBytes     int `json:"max_bytes"`
	Overscan     int `json:"overscan"`
}

// viewWindow is the bounded display window for one surface entry in
// view_schema 2. start_line is 0-based; line_count is the full underlying line
// count; content_revision is a monotonic per-view generation that advances on
// context mutations (conservative syntax-cache invalidation). Lines are
// display-truncated at viewWindowMaxLineBytes with a UTF-8-safe ellipsis; the
// full buffer text remains editable/saveable byte-exact.
type viewWindow struct {
	StartLine       int              `json:"start_line"`
	Lines           []string         `json:"lines"`
	LineCount       int              `json:"line_count"`
	ContentRevision int              `json:"content_revision"`
	DirtyFromLine   *int             `json:"dirty_from_line,omitempty"`
	Truncated       bool             `json:"truncated,omitempty"`
	TruncatedLines  int              `json:"truncated_lines,omitempty"`
	TruncatedWindow bool             `json:"truncated_window,omitempty"`
	Limits          viewWindowLimits `json:"limits"`
}

type viewLayoutTab struct {
	ID    string `json:"id"`
	View  string `json:"view,omitempty"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

type layoutNodeView struct {
	Kind        string   `json:"kind"`
	ID          string   `json:"id,omitempty"`
	Rect        viewRect `json:"rect"`
	Orientation string   `json:"orientation,omitempty"`
	// Ratio is the additive optional first-child fraction for split nodes. It
	// is emitted only when non-default (0.5) so existing snapshots/restores
	// without resized splits stay byte-identical.
	Ratio    *float64          `json:"ratio,omitempty"`
	Children []*layoutNodeView `json:"children,omitempty"`
	// View is the single buffer/view shown by this pane. Area tabs own the
	// tab strip; panes no longer carry per-pane tabs/active_tab/tab_index.
	View         string            `json:"view,omitempty"`
	Scroll       *viewScroll       `json:"scroll,omitempty"`
	Viewport     *viewPaneViewport `json:"viewport,omitempty"`
	History      []string          `json:"history,omitempty"`
	HistoryIndex int               `json:"history_index"`
}

type ServiceLayout struct {
	ActivePane string          `json:"active_pane"`
	Focus      string          `json:"focus"`
	Tabs       []viewLayoutTab `json:"tabs,omitempty"`
	// ActiveTab is the active area tab ID; ActiveTabIndex is its index in
	// Tabs (emitted whenever the area has at least one tab).
	ActiveTab      string `json:"active_tab,omitempty"`
	ActiveTabIndex *int   `json:"active_tab_index,omitempty"`
	// TabBarHidden is the additive hidden-bar/tabless state: the live tab(s)
	// and panes stay intact but only the tab-bar chrome is hidden (no reserved
	// row: panes start at y:0, full content rows). Distinct from legacy 0-tab
	// blank layouts (tabs empty/active tab absent).
	TabBarHidden bool            `json:"tab_bar_hidden,omitempty"`
	Root         *layoutNodeView `json:"root"`
}

type viewCursorState struct {
	Kind   string `json:"kind"`
	Row    int    `json:"row"`
	RowID  string `json:"row_id,omitempty"`
	Col    int    `json:"col"`
	Line   int    `json:"line"`
	Offset int    `json:"offset"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
}

type viewSelectionState struct {
	Kind  string   `json:"kind"`
	Row   int      `json:"row"`
	RowID string   `json:"row_id,omitempty"`
	Items []string `json:"items,omitempty"`
}

type viewHitRegion struct {
	X    int `json:"x"`
	Y    int `json:"y"`
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

type viewCell struct {
	Text   string         `json:"text"`
	Kind   string         `json:"kind,omitempty"`
	X      int            `json:"x,omitempty"`
	Cols   int            `json:"cols,omitempty"`
	Action map[string]any `json:"action,omitempty"`
	// forceX keeps explicit x:0 / cols:0 for processes table cells without
	// changing existing cell encodings (processes.go MarshalJSON).
	forceX bool
}

// viewRowSpan is an additive byte-offset style span on a rendered row text.
// Code assistant-message rows reuse the Markdown parser's span tokens
// (heading/bold/italic/code/link/code-block/...) so the host can draw styled
// message text without changing the plain row text contract.
type viewRowSpan struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Style string `json:"style"`
}

type viewRowLink struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Href  string `json:"href"`
	Kind  string `json:"kind,omitempty"`
	Text  string `json:"text,omitempty"`
}

type viewRowItem struct {
	Row         int              `json:"row"`
	ID          string           `json:"id,omitempty"`
	Kind        string           `json:"kind"`
	Text        string           `json:"text"`
	Cells       []viewCell       `json:"cells,omitempty"`
	Spans       []viewRowSpan    `json:"spans,omitempty"`
	Links       []viewRowLink    `json:"links,omitempty"`
	CodeLang    string           `json:"code_lang,omitempty"`
	CodeLabel   string           `json:"code_label,omitempty"`
	CodeBlock   bool             `json:"code_block,omitempty"`
	BlockCols   int              `json:"block_cols,omitempty"`
	CodePadCols int              `json:"code_pad_cols,omitempty"`
	Mark        string           `json:"mark,omitempty"`
	Status      string           `json:"status,omitempty"`
	Time        int64            `json:"time,omitempty"`
	Pending     bool             `json:"pending,omitempty"`
	Agent       string           `json:"agent,omitempty"`
	Model       string           `json:"model,omitempty"`
	Variant     string           `json:"variant,omitempty"`
	ToolDetails string           `json:"tool_details,omitempty"`
	Actions     []map[string]any `json:"actions,omitempty"`
	Hit         *viewHitRegion   `json:"hit,omitempty"`
}

type SurfaceView struct {
	ID              string             `json:"id"`
	Kind            string             `json:"kind"`
	Surface         string             `json:"surface"`
	Title           string             `json:"title"`
	Editable        bool               `json:"editable"`
	Lines           []string           `json:"lines,omitempty"`
	LineCount       int                `json:"line_count"`
	ContentRevision int                `json:"content_revision,omitempty"`
	Window          *viewWindow        `json:"window,omitempty"`
	Rows            []viewRowItem      `json:"rows,omitempty"`
	Cursor          viewCursorState    `json:"cursor"`
	Selection       viewSelectionState `json:"selection"`
	Actions         []map[string]any   `json:"actions,omitempty"`
	Scroll          viewScroll         `json:"scroll"`
	Viewport        viewPaneViewport   `json:"viewport"`
	Buffer          *viewBuffer        `json:"buffer,omitempty"`
	Point           *viewPoint         `json:"point,omitempty"`
	Modified        bool               `json:"modified"`
	Overwrite       bool               `json:"overwrite,omitempty"`
	ModifiedOnDisk  bool               `json:"modified_on_disk,omitempty"`
	External        *externalViewState `json:"external,omitempty"`
	Listing         *dirListingState   `json:"listing,omitempty"`
	Output          *shellViewState    `json:"output,omitempty"`
	Processes       *processesPayload  `json:"processes,omitempty"`
	Markdown        map[string]any     `json:"markdown,omitempty"`
	Builtin         *builtinViewState  `json:"builtin,omitempty"`
	Compare         map[string]any     `json:"compare,omitempty"`
	// CurrentDir is the additive per-view current directory path attempt
	// (todo 106): editable file parent, Dir listing path, Code worktree,
	// output cwd, Markdown source parent, or workspace fallback ".".
	CurrentDir string `json:"current_dir"`
}

type domainContext struct {
	ID        string `json:"id"`
	Workspace string `json:"workspace"`
	Worktree  string `json:"worktree"`
}

type domainWorkspace struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Root string `json:"root"`
}

type domainSession struct {
	ID           string `json:"id"`
	ParentID     string `json:"parent_id"`
	Lane         string `json:"lane"`
	LaneKind     string `json:"lane_kind"`
	Agent        string `json:"agent,omitempty"`
	Model        string `json:"model,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Variant      string `json:"variant,omitempty"`
	Title        string `json:"title"`
	FirstMessage string `json:"first_message,omitempty"`
	LastMessage  string `json:"last_message,omitempty"`
	Status       string `json:"status"`
	LastTurn     string `json:"last_turn,omitempty"`
	PromptActive bool   `json:"prompt_active,omitempty"`
	// SubagentsFilter mirrors the root Code external view's persisted Assist
	// lane filter ("active" = running-only, omitted = all lanes).
	SubagentsFilter string `json:"subagents_filter,omitempty"`
	View            string `json:"view"`
	AdapterID       string `json:"adapter_id,omitempty"`
	BufferID        string `json:"buffer_id,omitempty"`
	Work            string `json:"work,omitempty"`
	Closed          bool   `json:"closed,omitempty"`
	Running         bool   `json:"running,omitempty"`
	CreatedAt       int64  `json:"created_at,omitempty"`
	UpdatedAt       int64  `json:"updated_at,omitempty"`
}

type domainFile struct {
	Path           string `json:"path"`
	View           string `json:"view"`
	Modified       bool   `json:"modified"`
	ModifiedOnDisk bool   `json:"modified_on_disk,omitempty"`
	Editable       bool   `json:"editable"`
}

type domainAttention struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Session   string `json:"session"`
	View      string `json:"view"`
	Action    string `json:"action,omitempty"`
	Message   string `json:"message,omitempty"`
	Title     string `json:"title,omitempty"`
	RowID     string `json:"row_id"`
	AdapterID string `json:"adapter_id,omitempty"`
}

type ServiceDomain struct {
	Context   domainContext     `json:"context"`
	Workspace domainWorkspace   `json:"workspace"`
	Worktree  domainWorkspace   `json:"worktree"`
	Sessions  []domainSession   `json:"sessions"`
	Files     []domainFile      `json:"files"`
	Attention []domainAttention `json:"attention"`
}

type serviceViewRec struct {
	ID        string
	Kind      string
	Surface   string
	Title     string
	BufferID  int
	External  *externalViewState
	Dir       *dirViewState
	Output    *shellViewState
	Processes *processesState
	Markdown  *markdownState
	Builtin   *builtinViewState
	Compare   *compareViewState
	// currentDir is an explicit runtime origin directory for views without a
	// file/listing/cwd source (for example an unsaved scratch editable view);
	// path commands resolve against this and file-backed derivations override.
	currentDir string
	// contentRev is a monotonic per-view content generation (>=1) used by
	// view_schema 2 windows; contentGen tracks the buffer textGen last
	// observed for editable views (0 = not yet synced, so newly created/
	// restored views advance once on first observation). dirtyFrom is the
	// 0-based start line of the last actual text edit (-1 when clean/unset)
	// for incremental syntax invalidation hints.
	contentRev  int
	contentGen  int
	contentMark uint64
	dirtyFrom   int
}

// paneViewPlace is the place a view occupied in a pane when the pane switched
// away from it. It is keyed by view id, not pane, so switching buffers never
// leaks one view's scroll or tail-follow state into another; returning to the
// same view in the same pane restores it. Follow fields matter for live Code
// transcripts and shell/compile output so a tail reader resumes at the newest
// end while a history reader keeps their line.
type paneViewPlace struct {
	ScrollX          int
	ScrollY          int
	codeFollowInit   bool
	codeFollowBottom bool
	codeOverscroll   bool
}

// Pane/frame terminology (Electron Bred): a window/area owns ordered tabs;
// each tab owns a split tree of frames/panes; each pane shows exactly one
// view/buffer. A frame is a vertical split (side-by-side column, vertical
// divider) and a pane is a horizontal split (stacked row, horizontal
// divider). The service wire layout schema keeps kind:"pane" leaves and
// kind:"split" nodes while tabs live at the area (layout.tabs) level.
type paneState struct {
	ID           string
	View         string
	ScrollX      int
	ScrollY      int
	History      []string
	HistoryIndex int
	// savedPlaces holds places for views previously shown in this pane.
	savedPlaces map[string]paneViewPlace
	// Code external-stream panes stay pinned to the transcript end while at the
	// bottom: new output follows the end, scrolling up unpins, being at the end
	// re-pins, and submitting a prompt pins the pane to the end again. Init is
	// per-view so restored/initial positions seed the pin from actual scroll.
	codeFollowInit   bool
	codeFollowBottom bool
	// codeOverscroll keeps a scrolled Code pane's offset when collapsing tool
	// details shortens the transcript below it, temporarily showing blank rows
	// below the end instead of jumping the clicked row to the new end.
	codeOverscroll bool
}

func (p *paneState) saveViewPlace(viewID string) {
	if p == nil || viewID == "" {
		return
	}
	if p.savedPlaces == nil {
		p.savedPlaces = make(map[string]paneViewPlace)
	}
	p.savedPlaces[viewID] = paneViewPlace{
		ScrollX: p.ScrollX, ScrollY: p.ScrollY,
		codeFollowInit: p.codeFollowInit, codeFollowBottom: p.codeFollowBottom,
		codeOverscroll: p.codeOverscroll,
	}
}

func (p *paneState) restoreViewPlace(viewID string) bool {
	if p == nil || viewID == "" || p.savedPlaces == nil {
		return false
	}
	place, ok := p.savedPlaces[viewID]
	if !ok {
		return false
	}
	p.ScrollX = place.ScrollX
	p.ScrollY = place.ScrollY
	p.codeFollowInit = place.codeFollowInit
	p.codeFollowBottom = place.codeFollowBottom
	p.codeOverscroll = place.codeOverscroll
	return true
}

type areaTab struct {
	ID         string
	Root       *treeNode
	ActivePane string
	Focus      string
}

type treeNode struct {
	Pane        *paneState
	Orientation string
	// Ratio is the first-child fraction for split nodes (0 or 0.5 = default
	// 50/50). Kept on the node so close/split/max and restore roundtrip it.
	Ratio    float64
	Children []*treeNode
}

func splitRatioOr(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return splitDefaultRatio
	}
	return v
}

func clampSplitRatio(v float64) float64 {
	if v < splitMinRatio {
		return splitMinRatio
	}
	if v > splitMaxRatio {
		return splitMaxRatio
	}
	return v
}

type viewManager struct {
	// newView inherits the current active view's stored absolute cwd (set by
	// newView from activeCwd) so every view has an explicit current dir.
	views            []*serviceViewRec
	byID             map[string]*serviceViewRec
	byAdapterSession map[string]*serviceViewRec
	byBufferID       map[int]*serviceViewRec
	byDirPath        map[string]*serviceViewRec
	byMarkdownPath   map[string]*serviceViewRec
	byBuiltin        map[string]*serviceViewRec
	byCodeNew        map[string]*serviceViewRec
	byCodeSessions   map[string]*serviceViewRec
	// root/activePane/focus are the single live area layout. tabs always holds
	// exactly one implicit layout record at index 0 for canonical restore/wire
	// compatibility; there is no user-visible multi-tab behavior.
	root       *treeNode
	activePane string
	focus      string
	tabs       []*areaTab
	activeTab  int
	// tabBarHidden mirrors the permanent no-tab-bar state: the single implicit
	// implicit layout record stays live with no reserved tab-bar row.
	tabBarHidden bool
	nextTab      int
	nextView     int
	nextPane     int
	// bottomInsets maps pane ID -> transient window-owned bottom inset rows
	// (active Code prompt/steer panel). Not restored or serialized.
	bottomInsets   map[string]int
	adapterName    string
	attentionIndex int
	attentionID    string
	// ring is the shared MRU ring of live view IDs (Electron Buf.getRing /
	// Buf.queue / Buf.top / Buf.bury semantics): newest/focused at index 0,
	// buried at the bottom. View IDs only; no paths or credentials.
	ring []string
}

func newViewManager() *viewManager {
	p := &paneState{ID: "pane-0"}
	root := &treeNode{Pane: p}
	vm := &viewManager{
		byID:             make(map[string]*serviceViewRec),
		byAdapterSession: make(map[string]*serviceViewRec),
		byBufferID:       make(map[int]*serviceViewRec),
		byDirPath:        make(map[string]*serviceViewRec),
		byMarkdownPath:   make(map[string]*serviceViewRec),
		byBuiltin:        make(map[string]*serviceViewRec),
		byCodeNew:        make(map[string]*serviceViewRec),
		byCodeSessions:   make(map[string]*serviceViewRec),
		root:             root,
		activePane:       p.ID,
		activeTab:        0,
		tabBarHidden:     true,
		nextTab:          1,
		nextPane:         1,
		bottomInsets:     make(map[string]int),
		attentionIndex:   -1,
	}
	vm.tabs = []*areaTab{{
		ID: "tab-0", Root: root, ActivePane: p.ID, Focus: "",
	}}
	return vm
}

// implicitTabID is the stable ID of the single implicit area layout record
// kept for canonical .state/restore schema compatibility. There is only ever
// one record, always at index 0; it is never user-visible and there is no tab
// bar or multi-tab operation.
const implicitTabID = "tab-0"

// installImplicitTab ensures the single implicit area layout record exists and
// points at vm.root/activePane/focus. Multi-tab state is normalized to the
// single root (used only defensively and by legacy restore migration).
func (vm *viewManager) installImplicitTab() *areaTab {
	if vm == nil {
		return nil
	}
	if vm.root == nil {
		p := &paneState{ID: fmt.Sprintf("pane-%d", vm.nextPane)}
		vm.nextPane++
		vm.root = &treeNode{Pane: p}
		vm.activePane = p.ID
	}
	if vm.activePane == "" {
		if panes := walkPanes(vm.root); len(panes) > 0 {
			vm.activePane = panes[0].ID
		}
	}
	t := &areaTab{
		ID:         implicitTabID,
		Root:       vm.root,
		ActivePane: vm.activePane,
		Focus:      vm.focus,
	}
	vm.tabs = []*areaTab{t}
	vm.activeTab = 0
	vm.tabBarHidden = true
	return t
}

// walkPanes returns pane leaves of a split tree in deterministic layout order.
func walkPanes(root *treeNode) []*paneState {
	var out []*paneState
	var walk func(n *treeNode)
	walk = func(n *treeNode) {
		if n == nil {
			return
		}
		if n.Pane != nil {
			out = append(out, n.Pane)
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return out
}

// allPanes returns the panes of the active area tab layout.
func (vm *viewManager) allPanes() []*paneState {
	if vm == nil {
		return nil
	}
	return walkPanes(vm.root)
}

// allAreaPanes returns panes of the single area root layout.
func (vm *viewManager) allAreaPanes() []*paneState {
	if vm == nil {
		return nil
	}
	return walkPanes(vm.root)
}

// syncActiveTab stores the single layout/focus fields back into the implicit
// area record at index 0. The mirrored vm fields are authoritative.
func (vm *viewManager) syncActiveTab() {
	if vm == nil || len(vm.tabs) == 0 {
		return
	}
	t := vm.tabs[0]
	if t == nil {
		return
	}
	t.ID = implicitTabID
	t.Root = vm.root
	t.ActivePane = vm.activePane
	t.Focus = vm.focus
	vm.activeTab = 0
	vm.tabBarHidden = true
}

// loadActiveTab copies the single implicit area record layout/focus into the
// mirrored vm fields.
func (vm *viewManager) loadActiveTab() {
	if vm == nil || len(vm.tabs) == 0 {
		return
	}
	t := vm.tabs[0]
	if t == nil {
		return
	}
	vm.root = t.Root
	vm.activePane = t.ActivePane
	vm.focus = t.Focus
	vm.activeTab = 0
	vm.tabBarHidden = true
}

// activateTabForPane validates that p belongs to the single live root layout;
// there are no other area layouts to switch to.
func (vm *viewManager) activateTabForPane(p *paneState) bool {
	if vm == nil || p == nil {
		return false
	}
	if _, n := findPaneNodeInRoot(vm.root, p.ID); n != nil {
		return true
	}
	return false
}

// findPaneNodeInRoot walks a specific layout tree.
func findPaneNodeInRoot(root *treeNode, id string) (*treeNode, *treeNode) {
	var walk func(parent, n *treeNode) (*treeNode, *treeNode)
	walk = func(parent, n *treeNode) (*treeNode, *treeNode) {
		if n == nil {
			return nil, nil
		}
		if n.Pane != nil {
			if n.Pane.ID == id {
				return parent, n
			}
			return nil, nil
		}
		for _, c := range n.Children {
			if p, node := walk(n, c); node != nil {
				return p, node
			}
		}
		return nil, nil
	}
	return walk(nil, root)
}

func (vm *viewManager) findPaneNode(id string) (*treeNode, *treeNode) {
	return findPaneNodeInRoot(vm.root, id)
}

// findPane finds an explicitly addressed pane in the single live layout root.
func (vm *viewManager) findPane(id string) *paneState {
	_, n := vm.findPaneNode(id)
	if n != nil {
		return n.Pane
	}
	return nil
}

func (vm *viewManager) activePaneState() *paneState {
	p := vm.findPane(vm.activePane)
	if p == nil {
		panes := vm.allPanes()
		if len(panes) == 0 {
			return nil
		}
		p = panes[0]
		vm.activePane = p.ID
	}
	return p
}

// paneContaining searches the single root layout in pane layout order.
func (vm *viewManager) paneContaining(viewID string) *paneState {
	if vm == nil || viewID == "" {
		return nil
	}
	for _, p := range vm.allPanes() {
		if p != nil && p.View == viewID {
			return p
		}
	}
	return nil
}

// paneForView resolves which pane an operation on viewID should affect: the
// active pane when it shows the view, then the first pane in layout order.
func (vm *viewManager) paneForView(viewID string) *paneState {
	if vm == nil || viewID == "" {
		return nil
	}
	if p := vm.activePaneState(); p != nil && p.View == viewID {
		return p
	}
	return vm.paneContaining(viewID)
}

// paneShowingView prefers the active pane when it shows the view, then the
// first pane showing it, then the regular paneForView resolution.
func (vm *viewManager) paneShowingView(viewID string) *paneState {
	if vm == nil || viewID == "" {
		return nil
	}
	if p := vm.activePaneState(); p != nil && p.View == viewID {
		return p
	}
	return vm.paneForView(viewID)
}

// ensureRing lazily derives a ring for restored view managers (restore builds
// views directly without newView; its ring stays nil until first use). A ring
// emptied by tab closes is a non-nil empty slice, so it stays empty.
func (vm *viewManager) ensureRing() {
	if vm != nil && vm.ring == nil && len(vm.views) > 0 {
		vm.rebuildRing(vm.focus)
	}
}

func (vm *viewManager) ringIndex(id string) int {
	if vm == nil {
		return -1
	}
	vm.ensureRing()
	for i, v := range vm.ring {
		if v == id {
			return i
		}
	}
	return -1
}

func (vm *viewManager) ringPrune() {
	if vm == nil {
		return
	}
	vm.ensureRing()
	keep := vm.ring[:0]
	seen := make(map[string]bool, len(vm.ring))
	for _, id := range vm.ring {
		if id == "" || seen[id] || vm.byID[id] == nil {
			continue
		}
		seen[id] = true
		keep = append(keep, id)
	}
	vm.ring = keep
}

func (vm *viewManager) ringMoveFront(id string) {
	if vm == nil || id == "" || vm.byID[id] == nil {
		return
	}
	vm.ringPrune()
	i := vm.ringIndex(id)
	if i == 0 {
		return
	}
	if i < 0 {
		vm.ring = append([]string{id}, vm.ring...)
		return
	}
	copy(vm.ring[1:i+1], vm.ring[0:i])
	vm.ring[0] = id
}

func (vm *viewManager) ringRemove(id string) {
	if vm == nil || id == "" {
		return
	}
	vm.ensureRing()
	keep := vm.ring[:0]
	for _, v := range vm.ring {
		if v != id {
			keep = append(keep, v)
		}
	}
	vm.ring = keep
}

func (vm *viewManager) ringRemoveSet(removed map[string]bool) {
	if vm == nil || len(removed) == 0 {
		return
	}
	keep := vm.ring[:0]
	for _, id := range vm.ring {
		if removed[id] == false {
			keep = append(keep, id)
		}
	}
	vm.ring = keep
}

// ringBury implements Electron Pane.bury + Buf.bury + Buf.top: move current
// to the bottom of the ring and pick the top other view. Sole view returns
// ("", false) without mutating the ring.
func (vm *viewManager) ringBury(currentID string) (string, bool) {
	if vm == nil || currentID == "" {
		return "", false
	}
	vm.ringPrune()
	idx := vm.ringIndex(currentID)
	if idx >= 0 {
		vm.ring = append(vm.ring[:idx], vm.ring[idx+1:]...)
	}
	if len(vm.ring) == 0 {
		if idx >= 0 {
			vm.ring = append(vm.ring, currentID)
		}
		return "", false
	}
	vm.ring = append(vm.ring, currentID)
	other := vm.ring[0]
	if other == currentID && len(vm.ring) > 1 {
		other = vm.ring[1]
	}
	return other, other != ""
}

func (vm *viewManager) ringSnapshot() []string {
	if vm == nil {
		return nil
	}
	vm.ensureRing()
	out := make([]string, 0, len(vm.ring))
	seen := make(map[string]bool, len(vm.ring))
	for _, id := range vm.ring {
		if id == "" || seen[id] || vm.byID[id] == nil {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// rebuildRing derives a deterministic MRU ring after restore (restore files
// do not carry ring order): focus at front, then the live layout panes, then
// any remaining detached views (including legacy multi-tab views) in restore
// order.
func (vm *viewManager) rebuildRing(focus string) {
	if vm == nil {
		return
	}
	vm.ring = make([]string, 0, len(vm.views))
	seen := make(map[string]bool)
	add := func(id string) {
		if id == "" || seen[id] || vm.byID[id] == nil {
			return
		}
		seen[id] = true
		vm.ring = append(vm.ring, id)
	}
	add(focus)
	for _, p := range vm.allAreaPanes() {
		if p != nil {
			add(p.View)
		}
	}
	for _, rec := range vm.views {
		if rec != nil {
			add(rec.ID)
		}
	}
}

func (vm *viewManager) activeCwd() string {
	if vm == nil {
		return ""
	}
	if vm.focus != "" {
		if rec := vm.byID[vm.focus]; rec != nil && rec.currentDir != "" {
			return rec.currentDir
		}
	}
	for _, p := range vm.allAreaPanes() {
		if p != nil && p.View != "" {
			if rec := vm.byID[p.View]; rec != nil && rec.currentDir != "" {
				return rec.currentDir
			}
		}
	}
	return ""
}

func (vm *viewManager) newView(kind, surface, title string) *serviceViewRec {
	rec := &serviceViewRec{
		ID:         fmt.Sprintf("view-%d", vm.nextView),
		Kind:       kind,
		Surface:    surface,
		Title:      title,
		currentDir: vm.activeCwd(),
		contentRev: 1,
		dirtyFrom:  -1,
	}
	vm.nextView++
	vm.views = append(vm.views, rec)
	vm.byID[rec.ID] = rec
	vm.ringMoveFront(rec.ID)
	return rec
}

// builtinView returns the single persistent record for a built-in surface,
// reusing an existing restored/focused/detached record instead of duplicating.
func (vm *viewManager) builtinView(surface string) *serviceViewRec {
	if vm == nil {
		return nil
	}
	spec, ok := normalizeBuiltinSurface(surface)
	if !ok {
		return nil
	}
	vm.ensureRing()
	if rec := vm.byBuiltin[spec.Surface]; rec != nil && vm.byID[rec.ID] == rec {
		return rec
	}
	if vm.byBuiltin == nil {
		vm.byBuiltin = make(map[string]*serviceViewRec)
	}
	if spec.ByDir {
		return nil
	}
	if spec.Multi {
		if vm.byCodeNew == nil {
			vm.byCodeNew = make(map[string]*serviceViewRec)
		}
		rec := vm.newView(viewKindBuiltin, spec.Surface, spec.Title)
		rec.Builtin = newBuiltinViewState(spec.Surface)
		vm.byCodeNew[rec.ID] = rec
		return rec
	}
	rec := vm.newView(viewKindBuiltin, spec.Surface, spec.Title)
	rec.Builtin = newBuiltinViewState(spec.Surface)
	vm.byBuiltin[spec.Surface] = rec
	return rec
}

// codeSessionsViewByDir returns the live Code Sessions view for dir, if any.
func (vm *viewManager) codeSessionsViewByDir(dir string) *serviceViewRec {
	if vm == nil || dir == "" {
		return nil
	}
	rec := vm.byCodeSessions[dir]
	if rec != nil && vm.byID[rec.ID] == rec && rec.Kind == viewKindBuiltin &&
		rec.Builtin != nil && rec.Builtin.Dir == dir {
		return rec
	}
	return nil
}

// builtinViewByDir creates a fresh keyed builtin view for dir (Code Sessions).
func (vm *viewManager) builtinViewByDir(surface, dir, title string) *serviceViewRec {
	if vm == nil || dir == "" {
		return nil
	}
	spec, ok := normalizeBuiltinSurface(surface)
	if !ok || !spec.ByDir {
		return nil
	}
	if vm.byCodeSessions == nil {
		vm.byCodeSessions = make(map[string]*serviceViewRec)
	}
	vm.ensureRing()
	rec := vm.newView(viewKindBuiltin, spec.Surface, title)
	rec.Builtin = newBuiltinViewState(spec.Surface)
	rec.Builtin.Dir = dir
	rec.currentDir = dir
	vm.byCodeSessions[dir] = rec
	return rec
}

// codeNewViewRecords returns live code-new draft records in stable view order.
func (vm *viewManager) codeNewViewRecords() []*serviceViewRec {
	if vm == nil || len(vm.byCodeNew) == 0 {
		return nil
	}
	out := make([]*serviceViewRec, 0, len(vm.byCodeNew))
	for _, rec := range vm.views {
		if rec != nil && rec.Kind == viewKindBuiltin && rec.Surface == builtinSurfaceCodeNew &&
			vm.byCodeNew[rec.ID] == rec {
			out = append(out, rec)
		}
	}
	return out
}

// removeBuiltinRecord drops one built-in view record from every index/ring
// slot (used for rollback on failed creation and close-buffer teardown).
func (vm *viewManager) removeBuiltinRecord(rec *serviceViewRec) {
	if vm == nil || rec == nil {
		return
	}
	kept := vm.views[:0]
	for _, r := range vm.views {
		if r == nil || r.ID == rec.ID {
			continue
		}
		kept = append(kept, r)
	}
	vm.views = kept
	delete(vm.byID, rec.ID)
	for surface, r := range vm.byBuiltin {
		if r == nil || r.ID == rec.ID {
			delete(vm.byBuiltin, surface)
		}
	}
	for id, r := range vm.byCodeNew {
		if r == nil || r.ID == rec.ID || id == rec.ID {
			delete(vm.byCodeNew, id)
		}
	}
	for dir, r := range vm.byCodeSessions {
		if r == nil || r.ID == rec.ID {
			delete(vm.byCodeSessions, dir)
		}
	}
	vm.ringRemove(rec.ID)
}

func (vm *viewManager) pushHistory(p *paneState, viewID string) {
	if p == nil || viewID == "" {
		return
	}
	if p.HistoryIndex >= 0 && p.HistoryIndex < len(p.History) && p.History[p.HistoryIndex] == viewID {
		return
	}
	if p.HistoryIndex >= 0 && p.HistoryIndex+1 < len(p.History) {
		p.History = p.History[:p.HistoryIndex+1]
	}
	p.History = append(p.History, viewID)
	if len(p.History) > 32 {
		p.History = p.History[len(p.History)-32:]
	}
	p.HistoryIndex = len(p.History) - 1
}

// activateView shows viewID in pane p (single-view pane), makes p active and
// focuses the view. There is one area layout root; no tab switching occurs.
func (vm *viewManager) activateView(core *SliceCore, p *paneState, viewID string, push bool) bool {
	rec := vm.byID[viewID]
	if rec == nil || p == nil {
		return false
	}
	if _, n := vm.findPaneNode(p.ID); n == nil {
		return false
	}
	viewChanged := p.View != viewID
	restoredPlace := false
	if viewChanged {
		// Stash the place of the view being left, then restore the target's
		// own place if this pane showed it before. A view new to this pane
		// starts at the top and must not inherit the previous view's offset
		// (for example a Code transcript inheriting a long source line's
		// horizontal scroll).
		p.saveViewPlace(p.View)
		restoredPlace = p.restoreViewPlace(viewID)
		if !restoredPlace {
			p.ScrollX = 0
			p.ScrollY = 0
			p.codeFollowInit = false
			p.codeFollowBottom = false
			p.codeOverscroll = false
		}
	}
	p.View = viewID
	if rec.Kind == viewKindExternal && rec.External != nil {
		// Focusing a session acknowledges a plain ready turn-end attention
		// item (reviewed / happy for now); blockers stay until acted on.
		rec.External.clearReadyAttention()
		// A newly shown Code transcript (including a new split occurrence)
		// follows its end from the start; restored panes seed their pin from
		// saved scroll on first observation. A previously shown transcript
		// keeps its saved tail-follow or scrolled-up place instead of silently
		// repinning.
		if viewChanged && !restoredPlace {
			p.codeFollowInit = true
			p.codeFollowBottom = true
			p.codeOverscroll = false
		}
	}
	vm.activePane = p.ID
	vm.focus = viewID
	vm.ringMoveFront(viewID)
	if push {
		vm.pushHistory(p, viewID)
	}
	if rec.Kind == viewKindEditable && core != nil && rec.BufferID > 0 {
		for i, b := range core.Buffers {
			if b.ID == rec.BufferID {
				core.Current = i
				break
			}
		}
	}
	vm.syncActiveTab()
	return true
}

// replaceActiveView replaces the targeted pane's current view in place (Trich
// Pane.open replaces the pane's current buffer) and activates it. The previous
// view stays live in views/ring for MRU switching.
func (vm *viewManager) replaceActiveView(core *SliceCore, p *paneState, viewID string, push bool) bool {
	if vm.byID[viewID] == nil || p == nil {
		return false
	}
	return vm.activateView(core, p, viewID, push)
}

// replaceActiveTab is the legacy name for replacing the active pane's view in
// place in the single area layout.
func (vm *viewManager) replaceActiveTab(core *SliceCore, p *paneState, viewID string, push bool) bool {
	return vm.replaceActiveView(core, p, viewID, push)
}

// installViewInActivePane places viewID without ever creating a tab:
//   - if a live pane already shows it, optionally activate that pane;
//   - when activate is true, replace the active pane's current view (or fill an
//     empty pane) and focus it; the previous view stays live in views/ring;
//   - when activate is false and the view is detached, leave it detached in
//     views/ring (background Code/subagent lanes).
func (vm *viewManager) installViewInActivePane(core *SliceCore, viewID string, activate bool) *paneState {
	if vm == nil || vm.byID[viewID] == nil {
		return nil
	}
	if p := vm.paneShowingView(viewID); p != nil {
		if activate {
			vm.activateView(core, p, viewID, true)
		}
		return p
	}
	if !activate {
		return nil
	}
	p := vm.activePaneState()
	if p == nil {
		return nil
	}
	if !vm.activateView(core, p, viewID, true) {
		return nil
	}
	return p
}

// isTabBarHidden reports the permanent no-tab-bar state for the single live
// implicit area layout record (always no reserved tab-bar row).
func (vm *viewManager) isTabBarHidden() bool {
	return vm != nil && len(vm.tabs) > 0
}

// resetBlankZeroTabArea installs a fresh blank single implicit layout record
// after the last view disappears (legacy 0-tab/blank area). nextPane is never
// rewound so closed pane IDs are not reused.
func (vm *viewManager) resetBlankZeroTabArea() {
	if vm == nil {
		return
	}
	pane := &paneState{ID: fmt.Sprintf("pane-%d", vm.nextPane)}
	vm.nextPane++
	vm.root = &treeNode{Pane: pane}
	vm.activePane = pane.ID
	vm.focus = ""
	vm.installImplicitTab()
}

// openViewCurrent displays viewID in the single area root. An existing pane
// showing the view is activated; a detached view replaces the active pane's
// current view (no new tab), leaving the previous view live in views/ring for
// MRU switching.
func (vm *viewManager) openViewCurrent(core *SliceCore, viewID string, push bool) bool {
	if vm == nil || vm.byID[viewID] == nil {
		return false
	}
	if p := vm.paneShowingView(viewID); p != nil {
		return vm.activateView(core, p, viewID, push)
	}
	p := vm.activePaneState()
	if p == nil {
		return false
	}
	return vm.activateView(core, p, viewID, push)
}

func (vm *viewManager) syncEditableViews(core *SliceCore, activateCurrent bool) *serviceViewRec {
	if core == nil {
		return nil
	}
	var out *serviceViewRec
	for _, b := range core.Buffers {
		rec := vm.byBufferID[b.ID]
		if rec == nil {
			rec = vm.newView(viewKindEditable, "document", b.Name)
			rec.BufferID = b.ID
			vm.byBufferID[b.ID] = rec
		}
		rec.Title = b.Name
		if b.Cwd != "" && (rec.currentDir == "" || filepath.IsAbs(filepath.FromSlash(b.Cwd))) {
			rec.currentDir = b.Cwd
		} else if filepath.IsAbs(filepath.FromSlash(b.Name)) {
			rec.currentDir = pathParentAttempt(b.Name)
		} else if b.Name != "" && !strings.HasPrefix(b.Name, "*") {
			// Legacy relative buffers keep their relative derived attempt.
			rec.currentDir = pathParentAttempt(b.Name)
		} else if b.Name == "" || strings.HasPrefix(b.Name, "*") {
			if rec.currentDir == "" && b.Cwd != "" {
				rec.currentDir = b.Cwd
			}
		}
	}
	if core.Current >= 0 && core.Current < len(core.Buffers) {
		b := core.Buffers[core.Current]
		out = vm.byBufferID[b.ID]
		if out != nil && activateCurrent {
			vm.openViewCurrent(core, out.ID, true)
		}
	}
	return out
}

func externalLookupKey(adapterID, sessionID string) string {
	return adapterID + "\x00" + sessionID
}

func (vm *viewManager) registerExternal(adapterID, sessionID string, rec *serviceViewRec) {
	if vm.byAdapterSession == nil {
		vm.byAdapterSession = make(map[string]*serviceViewRec)
	}
	vm.byAdapterSession[externalLookupKey(adapterID, sessionID)] = rec
}

func (vm *viewManager) findExternal(adapterID, sessionID string) *serviceViewRec {
	if vm == nil || vm.byAdapterSession == nil {
		return nil
	}
	return vm.byAdapterSession[externalLookupKey(adapterID, sessionID)]
}

func (vm *viewManager) findExternalBySession(sessionID string) []*serviceViewRec {
	var out []*serviceViewRec
	if vm == nil {
		return out
	}
	for _, rec := range vm.views {
		if rec != nil && rec.Kind == viewKindExternal && rec.External != nil &&
			rec.External.SessionID == sessionID {
			out = append(out, rec)
		}
	}
	return out
}

func (vm *viewManager) rebuildExternalIndex() {
	vm.byAdapterSession = make(map[string]*serviceViewRec)
	for _, rec := range vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		vm.registerExternal(extAdapterRef(rec.External), rec.External.SessionID, rec)
	}
}

func (vm *viewManager) createExternalView(adapterID, adapterName, sessionID, parentID, title, agent, laneKind string, core *SliceCore) *serviceViewRec {
	if rec := vm.findExternal(adapterID, sessionID); rec != nil {
		return rec
	}
	lane := "main"
	surface := "code-session"
	if parentID != "" && parentID != sessionID {
		lane = "subagent"
		surface = "code-subagent"
	}
	viewTitle := "Code: " + sessionID
	if title != "" {
		viewTitle = "Code: " + title
	}
	if lane == "subagent" {
		word := "Task"
		if laneKind == "adopt" || laneKind == "" {
			word = "Subsession"
			if laneKind == "" {
				laneKind = "adopt"
			}
		}
		if laneKind == "main" || laneKind == "" {
			laneKind = "adopt"
		}
		ag := agent
		if ag == "" {
			ag = "general"
		}
		if title != "" {
			viewTitle = word + ": " + title + " (" + ag + " agent)"
		} else {
			viewTitle = word + " (" + ag + " agent)"
		}
	}
	if lane == "main" {
		laneKind = "main"
	}
	rec := vm.newView(viewKindExternal, surface, viewTitle)
	rec.External = newExternalViewState(rec.ID, sessionID, parentID, lane, laneKind, title, agent)
	rec.External.adapterRef = adapterID
	if adapterName != "" {
		rec.External.Adapter = adapterName
	}
	if extAdapterRef(rec.External) == "" {
		rec.External.adapterRef = adapterID
	}
	vm.registerExternal(adapterID, sessionID, rec)
	if parentID != "" && parentID != sessionID {
		parent := vm.findExternal(adapterID, parentID)
		if parent == nil {
			rec.Title = viewTitle
		}
		_ = parent
	}
	// Single-area placement: main lane view takes over the active pane when
	// nothing is focused yet; a background subagent lane stays detached in
	// views/ring until selected/focused via the buffer ring or attention.
	vm.installViewInActivePane(core, rec.ID, vm.focus == "")
	return rec
}

func (vm *viewManager) createDirView(workRoot, relPath string, core *SliceCore) (*serviceViewRec, error) {
	if rec := vm.byDirPath[relPath]; rec != nil {
		return rec, nil
	}
	entries, err := readDirEntries(workRoot, relPath)
	if err != nil {
		return nil, err
	}
	workAbs := workRoot
	if converted, err := filepath.Abs(filepath.FromSlash(workRoot)); err == nil {
		workAbs = filepath.ToSlash(converted)
	}
	headerAbs := dirCanonicalAbsPath(filepath.ToSlash(filepath.Join(filepath.FromSlash(workAbs), filepath.FromSlash(relPath))))
	rec := vm.newView(viewKindListing, "dir", dirViewTitle(relPath))
	rec.Dir = &dirViewState{
		Path:       relPath,
		headerAbs:  headerAbs,
		Entries:    entries,
		Sort:       "time-desc",
		Filter:     "",
		Marks:      []string{},
		Revision:   1,
		History:    []string{},
		Cursor:     0,
		WorktreeID: "workspace-0",
	}
	vm.byDirPath[relPath] = rec
	vm.installViewInActivePane(core, rec.ID, true)
	return rec, nil
}

func (vm *viewManager) splitPane(targetID, orientation, viewID string, core *SliceCore) (*paneState, bool) {
	target := vm.findPane(targetID)
	if target == nil {
		return nil, false
	}
	// Split operates within the tab layout owning the target pane.
	if !vm.activateTabForPane(target) {
		return nil, false
	}
	_, node := vm.findPaneNode(targetID)
	if node == nil || node.Pane == nil {
		return nil, false
	}
	old := node.Pane
	pane := &paneState{ID: fmt.Sprintf("pane-%d", vm.nextPane)}
	vm.nextPane++
	// Trich Pane.split duplicates the current buffer/view into the new pane
	// inside the active tab; the source pane is left untouched. activateView
	// below establishes the new occurrence so it starts at the top (and Code
	// transcripts pin to their end). The same view ID may therefore belong to
	// multiple panes in one tab, and targeting resolves the active pane first,
	// then a pane actively showing it, then the first showing/containing pane
	// in layout order.
	node.Pane = nil
	node.Orientation = orientation
	node.Ratio = splitDefaultRatio
	node.Children = []*treeNode{
		{Pane: old},
		{Pane: pane},
	}
	if viewID != "" {
		vm.activateView(core, pane, viewID, true)
	} else {
		vm.activePane = pane.ID
		vm.focus = ""
		vm.syncActiveTab()
	}
	return pane, true
}

// firstPaneWithView walks a subtree in deterministic layout order (first
// child before second) and prefers the first pane that shows a view, falling
// back to the first pane leaf. Closing an active pane uses the collapsed
// parent split's sibling subtree to pick the next focused pane.
func firstPaneWithView(n *treeNode) *paneState {
	var first, withView *paneState
	var walk func(*treeNode)
	walk = func(cur *treeNode) {
		if cur == nil {
			return
		}
		if cur.Pane != nil {
			if first == nil {
				first = cur.Pane
			}
			if withView == nil && cur.Pane.View != "" {
				withView = cur.Pane
			}
			return
		}
		for _, child := range cur.Children {
			walk(child)
		}
	}
	walk(n)
	if withView != nil {
		return withView
	}
	return first
}

func paneHasView(p *paneState, viewID string) bool {
	return p != nil && viewID != "" && p.View == viewID
}

// focusPaneDeterministic makes p the active pane and activates its view
// without pushing history. Closed panes' views stay in vm.views so focus never
// points at a deleted view; empty panes focus "".
func (vm *viewManager) focusPaneDeterministic(core *SliceCore, p *paneState) {
	if p == nil {
		vm.focus = ""
		vm.syncActiveTab()
		return
	}
	if !vm.activateTabForPane(p) {
		if _, n := vm.findPaneNode(p.ID); n == nil {
			vm.focus = ""
			vm.syncActiveTab()
			return
		}
	}
	vm.activePane = p.ID
	vid := p.View
	if vid != "" && vm.byID[vid] != nil {
		vm.activateView(core, p, vid, false)
		return
	}
	vm.focus = ""
	vm.syncActiveTab()
}

// findSplitByPath resolves the deterministic split addressing used by the
// additive pane resize action: "root" is the root split and each child is
// addressed by a ".0"/".1" suffix ("root.1.0"). Unknown/invalid paths or paths
// landing on a pane leaf return nil,false.
func (vm *viewManager) findSplitByPath(path string) (*treeNode, bool) {
	if vm == nil || vm.root == nil || path == "" {
		return nil, false
	}
	if path != "root" && !strings.HasPrefix(path, "root.") {
		return nil, false
	}
	node := vm.root
	if path == "root" {
		if node.Pane != nil || node.Orientation == "" {
			return nil, false
		}
		return node, true
	}
	rest := strings.TrimPrefix(path, "root.")
	parts := strings.Split(rest, ".")
	for _, part := range parts {
		if (part != "0" && part != "1") || node.Pane != nil || len(node.Children) != 2 {
			return nil, false
		}
		if part == "0" {
			node = node.Children[0]
		} else {
			node = node.Children[1]
		}
		if node == nil {
			return nil, false
		}
	}
	if node.Pane != nil || node.Orientation == "" {
		return nil, false
	}
	return node, true
}

func splitPathForNode(root, target *treeNode) string {
	if root == nil || target == nil {
		return ""
	}
	var walk func(n *treeNode, path string) string
	walk = func(n *treeNode, path string) string {
		if n == nil {
			return ""
		}
		if n == target {
			if n.Pane != nil {
				return ""
			}
			return path
		}
		if n.Pane != nil {
			return ""
		}
		for i, c := range n.Children {
			var next string
			if path == "root" {
				next = fmt.Sprintf("root.%d", i)
			} else {
				next = fmt.Sprintf("%s.%d", path, i)
			}
			if got := walk(c, next); got != "" {
				return got
			}
		}
		return ""
	}
	return walk(root, "root")
}

// resolveSplitTarget resolves a resize target either by explicit split path or
// by the parent split adjacent to a pane (optionally validated against
// orientation and pane edge). Errors are structured codes for the handler.
func (vm *viewManager) resolveSplitTarget(splitPath, paneID, orientation, edge string) (*treeNode, string, string, string) {
	if splitPath != "" {
		node, ok := vm.findSplitByPath(splitPath)
		if !ok {
			return nil, "", "split_not_found", "unknown split: " + splitPath
		}
		return node, splitPathForNode(vm.root, node), "", ""
	}
	if paneID == "" {
		if p := vm.activePaneState(); p != nil {
			paneID = p.ID
		}
	}
	if paneID == "" {
		return nil, "", "pane_not_found", "no active pane"
	}
	if vm.findPane(paneID) == nil {
		return nil, "", "pane_not_found", "unknown pane: " + paneID
	}
	parent, _, node, index := vm.findPaneParent(paneID)
	if node == nil || node.Pane == nil || parent == nil || len(parent.Children) != 2 {
		return nil, "", "split_not_found", "pane " + paneID + " has no split divider"
	}
	if orientation != "" && parent.Orientation != orientation {
		return nil, "", "invalid_request",
			"pane " + paneID + " is not in a " + orientation + " split"
	}
	if edge != "" {
		implied := ""
		wantIndex := -1
		switch edge {
		case "left":
			implied = "vertical"
			wantIndex = 0
		case "right":
			implied = "vertical"
			wantIndex = 1
		case "top":
			implied = "horizontal"
			wantIndex = 0
		case "bottom":
			implied = "horizontal"
			wantIndex = 1
		default:
			return nil, "", "invalid_request", "edge must be left, right, top, or bottom"
		}
		if parent.Orientation != implied || index != wantIndex {
			return nil, "", "invalid_request",
				"pane " + paneID + " is not adjacent to the requested divider edge"
		}
	}
	path := splitPathForNode(vm.root, parent)
	if path == "" {
		return nil, "", "split_not_found", "pane " + paneID + " has no split divider"
	}
	return parent, path, "", ""
}

// findPaneParent locates a pane leaf with its parent split, grandparent, and
// index within the parent split. The root pane leaf has a nil parent.
func (vm *viewManager) findPaneParent(id string) (parent, grand, node *treeNode, index int) {
	var walk func(par, gran *treeNode, n *treeNode) bool
	walk = func(par, gran *treeNode, n *treeNode) bool {
		if n == nil {
			return false
		}
		if n.Pane != nil {
			if n.Pane.ID == id {
				parent = par
				grand = gran
				node = n
				return true
			}
			return false
		}
		for i, child := range n.Children {
			if child == nil {
				continue
			}
			if child.Pane != nil {
				if child.Pane.ID == id {
					parent = n
					grand = par
					node = child
					index = i
					return true
				}
				continue
			}
			if walk(n, par, child) {
				return true
			}
		}
		return false
	}
	walk(nil, nil, vm.root)
	return
}

// closePane removes the leaf for id, collapses its parent split to the sibling
// subtree, and deterministically focuses the sibling's active pane when the
// closed pane was active (or held the focused view). Closing the last pane is
// rejected before mutation. Views/buffers themselves stay in vm.views/core so
// editable buffers and external session state are preserved and detached
// views can be reopened through existing focus/open paths.
func (vm *viewManager) closePane(core *SliceCore, id string) (*paneState, bool) {
	target := vm.findPane(id)
	if target == nil {
		return nil, false
	}
	if !vm.activateTabForPane(target) {
		return nil, false
	}
	if len(vm.allPanes()) <= 1 {
		return nil, false
	}
	wasActive := vm.activePane == id
	parent, grand, node, index := vm.findPaneParent(id)
	if node == nil || node.Pane == nil || parent == nil || len(parent.Children) != 2 {
		return nil, false
	}
	siblingIdx := 1 - index
	if siblingIdx < 0 || siblingIdx >= len(parent.Children) {
		return nil, false
	}
	sibling := parent.Children[siblingIdx]
	if sibling == nil {
		return nil, false
	}
	neighbor := firstPaneWithView(sibling)
	if grand == nil {
		vm.root = sibling
	} else {
		replaced := false
		for i, child := range grand.Children {
			if child == parent {
				grand.Children[i] = sibling
				replaced = true
				break
			}
		}
		if !replaced {
			return nil, false
		}
	}
	if _, activeNode := vm.findPaneNode(vm.activePane); wasActive || activeNode == nil {
		vm.focusPaneDeterministic(core, neighbor)
	} else if _, node := vm.findPaneNode(vm.activePane); node != nil && node.Pane != nil {
		if vm.focus != "" && !paneHasView(node.Pane, vm.focus) {
			vm.focusPaneDeterministic(core, node.Pane)
		} else {
			vm.syncActiveTab()
		}
	}
	vm.syncActiveTab()
	return target, true
}

// maximizePane closes every pane except id, wrapping the target pane as the
// new single-pane root. Target tabs/active tab/history/scroll and (when it was
// already the active pane) focus are preserved. A single-pane layout is a
// no-op (changed=false). Returns the closed pane ids in pre-mutation layout
// order for deterministic responses.
func (vm *viewManager) maximizePane(core *SliceCore, id string) ([]string, bool, bool) {
	target := vm.findPane(id)
	if target == nil {
		return nil, false, false
	}
	if !vm.activateTabForPane(target) {
		return nil, false, false
	}
	panes := vm.allPanes()
	if len(panes) <= 1 {
		return []string{}, false, true
	}
	closed := make([]string, 0, len(panes)-1)
	for _, p := range panes {
		if p.ID != id {
			closed = append(closed, p.ID)
		}
	}
	wasActive := vm.activePane == id
	vm.root = &treeNode{Pane: target}
	vm.activePane = id
	if wasActive {
		if vm.focus == "" {
			// Preserve an explicitly empty focus as-is.
			vm.syncActiveTab()
		} else if paneHasView(target, vm.focus) && vm.byID[vm.focus] != nil {
			// Preserve the current focused view.
			vm.syncActiveTab()
		} else {
			vm.focusPaneDeterministic(core, target)
		}
	} else {
		vm.focusPaneDeterministic(core, target)
	}
	vm.syncActiveTab()
	return closed, true, true
}

func (vm *viewManager) viewLineCount(core *SliceCore, rec *serviceViewRec) int {
	return vm.viewLineCountForCols(core, rec, 80)
}

func (vm *viewManager) viewLineCountForCols(core *SliceCore, rec *serviceViewRec, cols int) int {
	if rec == nil {
		return 1
	}
	switch rec.Kind {
	case viewKindEditable:
		for _, b := range core.Buffers {
			if b.ID == rec.BufferID {
				return b.lineCount()
			}
		}
	case viewKindExternal:
		if rec.External != nil {
			return rec.External.lineCount()
		}
	case viewKindListing:
		if rec.Dir != nil {
			return dirRowCount(rec.Dir)
		}
	case viewKindOutput:
		if rec.Output != nil {
			return rec.Output.lineCount()
		}
	case viewKindProcesses:
		if rec.Processes != nil {
			return len(processesFilteredSorted(rec.Processes))
		}
		return 0
	case viewKindCompare:
		if rec.Compare != nil {
			return len(rec.Compare.Lines)
		}
		return 0
	case viewKindMarkdown:
		if rec.Markdown != nil {
			return len(rec.Markdown.renderedFor(cols).Lines)
		}
		return 0
	case viewKindBuiltin:
		if rec.Builtin != nil && rec.Builtin.LineCount > 0 {
			return rec.Builtin.LineCount
		}
		return 1
	}
	return 1
}

// splitFirstExtent returns the first child's rows/cols for a split of total
// cells at ratio. The default 0.5 reproduces legacy total/2 integer division
// exactly (including odd sizes); other ratios round to the nearest cell and
// clamp so neither side gets zero/negative or below splitMinCells (when the
// split has room for two such cells).
func splitFirstExtent(total int, ratio float64) int {
	if ratio == splitDefaultRatio {
		first := total / 2
		if first < 1 {
			first = 1
		}
		if first > total-1 && total > 1 {
			first = total - 1
		}
		return first
	}
	if total <= 1 {
		return total
	}
	first := int(math.Round(ratio * float64(total)))
	minSide := splitMinCells
	if total < splitMinCells*2 {
		minSide = 1
	}
	if first < minSide {
		first = minSide
	}
	if total-first < minSide {
		first = total - minSide
	}
	if first < 1 {
		first = 1
	}
	if first > total-1 {
		first = total - 1
	}
	return first
}

// areaTabPrimaryView derives the tab metadata view from the tab's active pane
// (falling back to the first pane that shows a view).
func areaTabPrimaryView(t *areaTab) string {
	if t == nil {
		return ""
	}
	if p := firstPaneByID(t.Root, t.ActivePane); p != nil && p.View != "" {
		return p.View
	}
	for _, p := range walkPanes(t.Root) {
		if p != nil && p.View != "" {
			return p.View
		}
	}
	return ""
}

func firstPaneByID(root *treeNode, id string) *paneState {
	if id == "" {
		return nil
	}
	_, n := findPaneNodeInRoot(root, id)
	if n == nil {
		return nil
	}
	return n.Pane
}

func (vm *viewManager) areaTabEntries() []viewLayoutTab {
	vm.syncActiveTab()
	tabs := make([]viewLayoutTab, 0, len(vm.tabs))
	for _, t := range vm.tabs {
		if t == nil {
			continue
		}
		vid := areaTabPrimaryView(t)
		rec := vm.byID[vid]
		entry := viewLayoutTab{ID: t.ID}
		if rec != nil {
			entry.View = rec.ID
			entry.Title = rec.Title
			entry.Kind = rec.Kind
		}
		tabs = append(tabs, entry)
	}
	return tabs
}

func (vm *viewManager) buildLayoutTree(core *SliceCore, rootNode *treeNode, rect viewRect, viewports map[string]*viewPaneViewport, scrolls map[string]*viewScroll) *layoutNodeView {
	var build func(n *treeNode, rect viewRect) *layoutNodeView
	build = func(n *treeNode, rect viewRect) *layoutNodeView {
		if n == nil {
			return nil
		}
		if n.Pane != nil {
			p := n.Pane
			paneRows := rect.Rows
			if paneRows < 1 {
				paneRows = 1
			}
			firstLine := 0
			rec := vm.byID[p.View]
			if rec != nil {
				if rec.Kind == viewKindBuiltin && (rec.Builtin == nil || rec.Builtin.LineCount <= 0) {
					// Host-rendered built-in content length is unknown to the
					// service; preserve per-pane scroll bounded, never clamp to 0.
					firstLine = p.ScrollY
					if firstLine < 0 {
						firstLine = 0
					}
					if firstLine > builtinMaxScroll {
						firstLine = builtinMaxScroll
					}
				} else if rec.Kind == viewKindExternal && rec.External != nil &&
					rec.External.Reattach == "pending" {
					// A restored transcript is waiting for async history replay;
					// its placeholder rows must not clamp the saved first line.
					firstLine = p.ScrollY
					if firstLine < 0 {
						firstLine = 0
					}
					if firstLine > builtinMaxScroll {
						firstLine = builtinMaxScroll
					}
				} else {
					lines := vm.viewLineCountForCols(core, rec, rect.Cols)
					tableRows := vm.effectiveTableRowsForPane(p.ID, rec, paneRows)
					maxScroll := lines - tableRows
					if maxScroll < 0 {
						maxScroll = 0
					}
					firstLine = p.ScrollY
					if firstLine < 0 {
						firstLine = 0
					}
					if firstLine > maxScroll &&
						!(p.codeOverscroll && rec.Kind == viewKindExternal &&
							rec.External != nil) {
						firstLine = maxScroll
					}
				}
			}
			modelineRows, contentRows := paneContentGeometryFor(rec, paneRows)
			vp := viewPaneViewport{
				Cols: rect.Cols, Rows: paneRows, FirstLine: firstLine,
				ModelineRows: modelineRows, ContentRows: contentRows,
				BottomInset: vm.paneBottomInset(p.ID),
			}
			sc := viewScroll{X: p.ScrollX, Y: firstLine}
			if viewports != nil {
				viewports[p.ID] = &vp
			}
			if scrolls != nil {
				scrolls[p.ID] = &sc
			}
			hist := append([]string(nil), p.History...)
			return &layoutNodeView{
				Kind:         "pane",
				ID:           p.ID,
				Rect:         rect,
				View:         p.View,
				Scroll:       &sc,
				Viewport:     &vp,
				History:      hist,
				HistoryIndex: p.HistoryIndex,
			}
		}
		node := &layoutNodeView{
			Kind:        "split",
			Rect:        rect,
			Orientation: n.Orientation,
		}
		ratio := splitRatioOr(n.Ratio)
		if ratio != splitDefaultRatio {
			r := ratio
			node.Ratio = &r
		}
		if len(n.Children) >= 2 {
			a := rect
			b := rect
			if n.Orientation == "horizontal" {
				top := splitFirstExtent(rect.Rows, ratio)
				a.Rows = top
				b.Rows = rect.Rows - top
				b.Y = rect.Y + top
			} else {
				left := splitFirstExtent(rect.Cols, ratio)
				a.Cols = left
				b.Cols = rect.Cols - left
				b.X = rect.X + left
			}
			node.Children = []*layoutNodeView{
				build(n.Children[0], a),
				build(n.Children[1], b),
			}
		}
		return node
	}
	return build(rootNode, rect)
}

func (vm *viewManager) buildLayout(core *SliceCore) (ServiceLayout, map[string]*viewPaneViewport, map[string]*viewScroll) {
	cols := 80
	rows := 24
	if core != nil {
		cols = core.Cols
		rows = core.Rows
	}
	contentRows := rows - 1
	if contentRows < 1 {
		contentRows = 1
	}
	vm.syncActiveTab()
	hiddenBar := len(vm.tabs) > 0
	// No tab bar: panes always start at y:0 and use the full content rows.
	tabRows := 0
	layoutRows := contentRows
	if layoutRows < 1 {
		layoutRows = 1
	}
	viewports := make(map[string]*viewPaneViewport)
	scrolls := make(map[string]*viewScroll)
	root := vm.buildLayoutTree(core, vm.root, viewRect{X: 0, Y: tabRows, Cols: cols, Rows: layoutRows}, viewports, scrolls)
	if len(vm.bottomInsets) > 0 {
		live := make(map[string]int, len(vm.bottomInsets))
		for _, p := range walkPanes(vm.root) {
			if p == nil {
				continue
			}
			if n := vm.bottomInsets[p.ID]; n > 0 {
				live[p.ID] = n
			}
		}
		vm.bottomInsets = live
	}
	tabs := vm.areaTabEntries()
	layout := ServiceLayout{
		ActivePane:   vm.activePane,
		Focus:        vm.focus,
		Tabs:         tabs,
		TabBarHidden: hiddenBar,
		Root:         root,
	}
	if len(tabs) > 0 {
		idx := vm.activeTab
		if idx < 0 || idx >= len(vm.tabs) {
			idx = 0
		}
		if idx < len(tabs) {
			layout.ActiveTab = tabs[idx].ID
			ti := idx
			layout.ActiveTabIndex = &ti
		}
	}
	return layout, viewports, scrolls
}

func splitContentLines(text string) []string {
	if text == "" {
		return []string{""}
	}
	return strings.Split(text, "\n")
}

// contentLinesForBuffer materializes the canonical splitContentLines view
// from the per-buffer line index (one substring slice per line, no text copy)
// instead of rescanning/splitting the buffer per surface view.
func contentLinesForBuffer(b *Buffer) []string {
	if b == nil {
		return []string{""}
	}
	starts := b.ensureLineStarts()
	lines := make([]string, len(starts))
	for i := range starts {
		lines[i] = b.lineSlice(i)
	}
	return lines
}

// bufferFirstLineForMode returns a bounded first line for windowed view
// metadata (todo 149): host first-line mode detection (shebang / Emacs
// modeline) needs line 0 while windowed views omit full buffer.text. The cap
// matches the host's 4 KiB bounded first-line helper and never splits a UTF-8
// sequence. It is derived data only; buffer text is untouched.
func bufferFirstLineForMode(b *Buffer) string {
	if b == nil {
		return ""
	}
	line := b.lineSlice(0)
	if len(line) <= viewWindowMaxLineBytes {
		return line
	}
	cut := viewWindowMaxLineBytes
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return line[:cut]
}

func makeViewBuffer(b *Buffer) *viewBuffer {
	return makeViewBufferMode(b, false)
}

func makeViewBufferMode(b *Buffer, windowed bool) *viewBuffer {
	if b == nil {
		return nil
	}
	var mark *int
	if b.HasMark {
		m := b.Mark
		mark = &m
	}
	vb := &viewBuffer{
		Name:       b.Name,
		ID:         b.ID,
		Mode:       b.Mode,
		Modified:   b.Modified,
		Point:      b.Point,
		Mark:       mark,
		MarkActive: b.HasMark && b.MarkActive,
	}
	if windowed {
		vb.omitText = true
		vb.FirstLine = bufferFirstLineForMode(b)
	} else {
		vb.Text = b.text()
	}
	return vb
}

// truncateDisplayLine caps one display line at maxBytes with a UTF-8-safe
// ellipsis. The buffer's full text is never modified; this only bounds the
// windowed view payload.
func truncateDisplayLine(line string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(line) <= maxBytes {
		return line, false
	}
	const ellipsis = "…"
	limit := maxBytes - len(ellipsis)
	if limit < 0 {
		limit = 0
	}
	// Most windowed lines are ASCII; avoid per-rune UTF-8 decoding when the
	// prefix fits entirely in ASCII (cut limit is always safe).
	ascii := true
	for i := 0; i < limit; i++ {
		if line[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return line[:limit] + ellipsis, true
	}
	cut := 0
	for cut < len(line) {
		_, size := utf8.DecodeRuneInString(line[cut:])
		if size <= 0 {
			size = 1
		}
		if cut+size > limit {
			break
		}
		cut += size
	}
	return line[:cut] + ellipsis, true
}

// jsonStringEncodedLen estimates the exact encoded JSON string length for the
// encoder settings used by jsonValueBytes (SetEscapeHTML(false), escaping
// controls, quotes/backslash, U+2028/U+2029, and invalid UTF-8 bytes). It is
// used to enforce the byte budget before serializing a window.
var jsonStringASCIIEncodedLen = func() [utf8.RuneSelf]uint8 {
	var t [utf8.RuneSelf]uint8
	for i := 0; i < utf8.RuneSelf; i++ {
		switch {
		case i == '"' || i == '\\':
			t[i] = 2
		case i == '\b' || i == '\f' || i == '\n' || i == '\r' || i == '\t':
			t[i] = 2
		case i < 0x20:
			t[i] = 6
		default:
			t[i] = 1
		}
	}
	return t
}()

func jsonStringEncodedLen(s string) int {
	n := 2 // surrounding quotes
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			n += int(jsonStringASCIIEncodedLen[c])
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			// encoding/json replaces invalid bytes with U+FFFD (3 bytes) or
			// escapes it depending on context; budget conservatively at 6.
			n += 6
			i++
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			n += 6
		} else {
			n += size
		}
		i += size
	}
	return n
}

func viewWindowLimitsFor(overscan int) viewWindowLimits {
	return viewWindowLimits{
		MaxLines:     viewWindowMaxLines,
		MaxLineBytes: viewWindowMaxLineBytes,
		MaxBytes:     viewWindowMaxBytes,
		Overscan:     overscan,
	}
}

// extractViewWindow builds a bounded window [start, end) over lineCount lines.
// getLine must be O(1) for editable buffers (line index) or an in-memory slice
// for external/listing surfaces. budget is a shared byte allowance across all
// windows in one view snapshot; it is decremented by encoded line lengths.
func extractViewWindow(lineCount, start, end, overscan, contentRev int, dirtyFrom *int, budget *int, getLine func(int) string) (viewWindow, int) {
	if lineCount < 1 {
		lineCount = 1
	}
	if start < 0 {
		start = 0
	}
	if start >= lineCount {
		start = lineCount - 1
	}
	if end > lineCount {
		end = lineCount
	}
	if end < start {
		end = start
	}
	limits := viewWindowLimitsFor(overscan)
	w := viewWindow{
		StartLine:       start,
		Lines:           make([]string, 0),
		LineCount:       lineCount,
		ContentRevision: contentRev,
		DirtyFromLine:   dirtyFrom,
		Limits:          limits,
	}
	if budget != nil && *budget < 0 {
		*budget = 0
	}
	truncatedLines := 0
	truncatedWindow := false
	included := 0
	for i := start; i < end; i++ {
		if len(w.Lines) >= viewWindowMaxLines {
			truncatedWindow = true
			break
		}
		raw := getLine(i)
		display, cut := truncateDisplayLine(raw, viewWindowMaxLineBytes)
		if cut {
			truncatedLines++
		}
		encLen := jsonStringEncodedLen(display)
		if budget != nil && encLen > *budget {
			truncatedWindow = true
			break
		}
		if budget != nil {
			*budget -= encLen
		}
		w.Lines = append(w.Lines, display)
		included++
	}
	if truncatedLines > 0 {
		w.Truncated = true
		w.TruncatedLines = truncatedLines
	}
	if truncatedWindow {
		w.Truncated = true
		w.TruncatedWindow = true
	}
	return w, included
}

func cursorPositionForBuffer(b *Buffer, cols, bufferH int) (int, int) {
	if b == nil {
		return 0, 0
	}
	line, col := b.pointLineCol(b.Point)
	y := line
	if y >= bufferH {
		y = bufferH - 1
	}
	if y < 0 {
		y = 0
	}
	x := col
	if x >= cols {
		x = cols - 1
	}
	if x < 0 {
		x = 0
	}
	return x, y
}

func (vm *viewManager) buildSurfaceViews(core *SliceCore, viewports map[string]*viewPaneViewport, scrolls map[string]*viewScroll) []SurfaceView {
	return vm.buildSurfaceViewsMode(core, viewports, scrolls, false)
}

func viewContentRev(rec *serviceViewRec) int {
	if rec == nil {
		return 1
	}
	if rec.contentRev < 1 {
		return 1
	}
	return rec.contentRev
}

func windowRowsSubset(rows []viewRowItem, start, count int) []viewRowItem {
	if count <= 0 || start < 0 || start >= len(rows) {
		return nil
	}
	end := start + count
	if end > len(rows) {
		end = len(rows)
	}
	out := make([]viewRowItem, end-start)
	copy(out, rows[start:end])
	return out
}

func (vm *viewManager) buildSurfaceViewsMode(core *SliceCore, viewports map[string]*viewPaneViewport, scrolls map[string]*viewScroll, windowed bool) []SurfaceView {
	return vm.buildSurfaceViewsModeFor(core, viewports, scrolls, windowed, true, "host")
}

func (vm *viewManager) buildSurfaceViewsModeFor(core *SliceCore, viewports map[string]*viewPaneViewport, scrolls map[string]*viewScroll, windowed bool, procGranted bool, procAccessMode string) []SurfaceView {
	return vm.buildSurfaceViewsModeForService(core, viewports, scrolls, windowed, procGranted, procAccessMode, nil)
}

func (vm *viewManager) buildSurfaceViewsModeForService(core *SliceCore, viewports map[string]*viewPaneViewport, scrolls map[string]*viewScroll, windowed bool, procGranted bool, procAccessMode string, svc *contextService) []SurfaceView {
	return vm.buildSurfaceViewsModeForServiceFilter(core, viewports, scrolls,
		windowed, procGranted, procAccessMode, svc, "")
}

func (vm *viewManager) buildSurfaceViewModeForServiceOne(core *SliceCore, viewports map[string]*viewPaneViewport, scrolls map[string]*viewScroll, windowed bool, procGranted bool, procAccessMode string, svc *contextService, viewID string) (SurfaceView, bool) {
	views := vm.buildSurfaceViewsModeForServiceFilter(core, viewports,
		scrolls, windowed, procGranted, procAccessMode, svc, viewID)
	if len(views) == 0 {
		return SurfaceView{}, false
	}
	return views[0], true
}

func (vm *viewManager) buildSurfaceViewsModeForServiceFilter(core *SliceCore, viewports map[string]*viewPaneViewport, scrolls map[string]*viewScroll, windowed bool, procGranted bool, procAccessMode string, svc *contextService, onlyID string) []SurfaceView {
	out := make([]SurfaceView, 0, len(vm.views))
	// Resolve the pane whose viewport/scroll represents each (possibly
	// duplicated) view: the active pane when it is actively showing the view,
	// then the first pane actively showing it in layout order, then the
	// active pane when it contains the view, then the first containing pane.
	// This matches paneShowingView so surface scroll/viewport summaries agree
	// with layout and view-scroll targeting.
	showingPane := make(map[string]string)
	firstPane := make(map[string]string)
	allPanes := vm.allPanes()
	activePaneID := ""
	if ap := vm.activePaneState(); ap != nil {
		activePaneID = ap.ID
	}
	for _, p := range allPanes {
		if p == nil || p.View == "" {
			continue
		}
		if _, ok := showingPane[p.View]; !ok || p.ID == activePaneID {
			showingPane[p.View] = p.ID
		}
		if _, ok := firstPane[p.View]; !ok {
			firstPane[p.View] = p.ID
		}
	}
	viewPane := make(map[string]string, len(firstPane))
	for vid, pid := range firstPane {
		viewPane[vid] = pid
	}
	for vid, pid := range showingPane {
		viewPane[vid] = pid
	}
	// Active tab of each pane: in windowed mode only these (plus focus) carry
	// viewport window lines; inactive tabs carry metadata/line_count only.
	activePane := showingPane
	budget := viewWindowMaxBytes
	for _, rec := range vm.views {
		if onlyID != "" && rec.ID != onlyID {
			continue
		}
		sv := SurfaceView{
			ID:         rec.ID,
			Kind:       rec.Kind,
			Surface:    rec.Surface,
			Title:      rec.Title,
			Editable:   rec.Kind == viewKindEditable,
			Cursor:     viewCursorState{Kind: "none"},
			Selection:  viewSelectionState{Kind: "none"},
			CurrentDir: viewCurrentDirAttemptFor(core, rec),
		}
		if !windowed {
			sv.Lines = []string{""}
		}
		cols := 80
		rows := 23
		if core != nil {
			cols = core.Cols
			rows = core.Rows - 1
			if rows < 1 {
				rows = 1
			}
		}
		displayPane := viewPane[rec.ID]
		active, isActive := activePane[rec.ID]
		if !isActive && rec.ID == vm.focus {
			isActive = true
			active = displayPane
		}
		if windowed && isActive && active != "" {
			displayPane = active
		}
		var displayVP *viewPaneViewport
		if displayPane != "" {
			if vp := viewports[displayPane]; vp != nil {
				cols = vp.Cols
				rows = vp.Rows
				displayVP = vp
			}
			if sc := scrolls[displayPane]; sc != nil {
				sv.Scroll = *sc
			}
		}
		modelineRows, contentRows := paneContentGeometryFor(rec, rows)
		if paneViewportGeometryValid(rec, displayVP, rows) {
			modelineRows = displayVP.ModelineRows
			contentRows = displayVP.ContentRows
		}
		contentViewRows := contentRows
		if inset := vm.paneBottomInset(displayPane); inset > 0 {
			contentViewRows -= inset
		}
		if contentViewRows < 1 {
			contentViewRows = 1
		}
		sv.Viewport = viewPaneViewport{
			Cols: cols, Rows: rows, FirstLine: sv.Scroll.Y,
			ModelineRows: modelineRows, ContentRows: contentRows,
			BottomInset: vm.paneBottomInset(displayPane),
		}
		if windowed {
			sv.ContentRevision = viewContentRev(rec)
		}
		switch rec.Kind {
		case viewKindEditable:
			var b *Buffer
			for _, buf := range core.Buffers {
				if buf.ID == rec.BufferID {
					b = buf
					break
				}
			}
			if b != nil {
				sv.Title = b.Name
				sv.Buffer = makeViewBufferMode(b, windowed)
				line, col := b.pointLineCol(b.Point)
				cx, cy := cursorPositionForBuffer(b, cols, contentViewRows)
				sv.Point = &viewPoint{Offset: b.Point, Line: line, Col: col}
				sv.Cursor = viewCursorState{Kind: "point", Row: line, Col: col, Line: line, Offset: b.Point, X: cx, Y: cy}
				sv.Modified = b.Modified
				sv.Overwrite = b.Overwrite
				sv.ModifiedOnDisk = b.modifiedOnDisk
				sv.Selection = viewSelectionState{Kind: "none"}
				if windowed {
					lineCount := b.lineCount()
					sv.LineCount = lineCount
					if isActive {
						first := sv.Viewport.FirstLine
						start := first - viewWindowOverscan
						end := first + contentViewRows + viewWindowOverscan
						var dirty *int
						if b.Modified && rec.dirtyFrom >= 0 {
							d := rec.dirtyFrom
							dirty = &d
						}
						w, _ := extractViewWindow(lineCount, start, end, viewWindowOverscan, sv.ContentRevision, dirty, &budget, func(i int) string {
							return b.lineSlice(i)
						})
						sv.Window = &w
					}
				} else {
					sv.Lines = contentLinesForBuffer(b)
					sv.LineCount = len(sv.Lines)
				}
			}
		case viewKindExternal:
			if windowed {
				sv.External = rec.External.windowedSummary()
			} else {
				sv.External = rec.External
			}
			if !windowed || isActive {
				sv.Actions = externalSurfaceActions(rec.External)
			}
			if rec.External == nil {
				rowsItems, lines := buildExternalRows(nil)
				sv.Rows = rowsItems
				sv.Lines = lines
				sv.LineCount = len(lines)
				break
			}
			ext := rec.External
			if windowed {
				n := ext.cachedRowCount()
				sv.LineCount = n
				// Display uses the current row without persisting a default
				// selection id; only explicit code-row ops lock selection to a
				// row_id, so restore/reattach with no explicit selection stays
				// deterministically at row 0 across pending/final updates.
				// Inactive windowed tabs resolve this from light counts/IDs
				// without materializing rows.
				if idx, rowID, ok := ext.selectionIndexLight(); ok {
					sv.Cursor = viewCursorState{Kind: "row", Row: idx, RowID: rowID, Line: idx, Y: idx}
					sv.Selection = viewSelectionState{Kind: "row", Row: idx, RowID: rowID, Items: []string{rowID}}
				}
				if isActive {
					ext.ensureRender(false)
					first := sv.Viewport.FirstLine
					start := first - viewWindowOverscan
					end := first + contentViewRows + viewWindowOverscan
					w, included := extractViewWindow(n, start, end, viewWindowOverscan, sv.ContentRevision, nil, &budget, func(i int) string {
						return ext.lineAtPrepared(i)
					})
					sv.Window = &w
					sv.Rows = ext.rowsRange(w.StartLine, included)
				}
			} else {
				rowsItems, lines := ext.allRowsLines()
				if idx, ok := ext.rowSelectionIndex(rowsItems); ok {
					rowID := rowsItems[idx].ID
					sv.Cursor = viewCursorState{Kind: "row", Row: idx, RowID: rowID, Line: idx, Y: idx}
					sv.Selection = viewSelectionState{Kind: "row", Row: idx, RowID: rowID, Items: []string{rowID}}
				}
				sv.Rows = rowsItems
				sv.Lines = lines
				sv.LineCount = len(lines)
			}
		case viewKindOutput:
			if rec.Output != nil {
				out := rec.Output
				sv.Output = out
				sv.Title = rec.Title
				// Non-interactive shell/compile output views are read-only
				// file-backed logs (PTY output spooled to disk); interactive
				// Shell and the Apt browser retain their editable transient
				// buffer behavior.
				editableOut := outputEditableSurface(rec)
				sv.Editable = editableOut
				sv.Modified = false
				sv.ModifiedOnDisk = false
				if editableOut {
					var b *Buffer
					if windowed {
						n := out.lineCount()
						sv.LineCount = n
						if isActive {
							b = out.ensureBuf()
							if b != nil {
								line, col := b.pointLineCol(b.Point)
								cx, cy := cursorPositionForBuffer(b, cols, contentViewRows)
								sv.Buffer = out.viewBuffer(true, rec.Title)
								sv.Point = &viewPoint{Offset: b.Point, Line: line, Col: col}
								sv.Cursor = viewCursorState{Kind: "point", Row: line, Col: col, Line: line, Offset: b.Point, X: cx, Y: cy}
								sv.Selection = viewSelectionState{Kind: "none"}
							}
							first := sv.Viewport.FirstLine
							start := first - viewWindowOverscan
							end := first + contentViewRows + viewWindowOverscan
							w, _ := extractViewWindow(n, start, end, viewWindowOverscan, sv.ContentRevision, nil, &budget, func(i int) string {
								return out.lineAt(i)
							})
							sv.Window = &w
						}
					} else {
						b = out.ensureBuf()
						if b != nil {
							line, col := b.pointLineCol(b.Point)
							cx, cy := cursorPositionForBuffer(b, cols, contentViewRows)
							sv.Buffer = out.viewBuffer(false, rec.Title)
							sv.Point = &viewPoint{Offset: b.Point, Line: line, Col: col}
							sv.Cursor = viewCursorState{Kind: "point", Row: line, Col: col, Line: line, Offset: b.Point, X: cx, Y: cy}
							sv.Selection = viewSelectionState{Kind: "none"}
						}
						lines := out.linesSnapshot()
						sv.Lines = lines
						sv.LineCount = len(lines)
					}
					sv.Overwrite = b != nil && b.Overwrite
				} else {
					sv.LineCount = out.lineCount()
					if windowed {
						if isActive {
							first := sv.Viewport.FirstLine
							start := first - viewWindowOverscan
							end := first + contentViewRows + viewWindowOverscan
							w, _ := extractViewWindow(sv.LineCount, start, end, viewWindowOverscan, sv.ContentRevision, nil, &budget, func(i int) string {
								return out.lineAt(i)
							})
							sv.Window = &w
						}
					} else {
						lines := out.linesSnapshot()
						sv.Lines = lines
						sv.LineCount = len(lines)
					}
					if !windowed || isActive {
						line, stepCol, off := out.navPointLineColOffset()
						cx, cy := stepCol, line
						if cx >= cols {
							cx = cols - 1
						}
						if cx < 0 {
							cx = 0
						}
						if cy >= contentViewRows {
							cy = contentViewRows - 1
						}
						if cy < 0 {
							cy = 0
						}
						sv.Buffer = out.navViewBuffer(rec.Title)
						sv.Point = &viewPoint{Offset: off, Line: line, Col: stepCol}
						sv.Cursor = viewCursorState{Kind: "point", Row: line, Col: stepCol, Line: line, Offset: off, X: cx, Y: cy}
						sv.Selection = viewSelectionState{Kind: "none"}
					}
					sv.Overwrite = false
				}
			}
		case viewKindListing:
			if rec.Dir != nil {
				sv.Title = dirViewTitle(rec.Dir.Path)
				var listing *dirListingState
				if windowed {
					rowCount := dirRowCount(rec.Dir)
					n := rowCount
					if n < 1 {
						n = 1
					}
					sv.LineCount = n
					if isActive {
						first := sv.Viewport.FirstLine
						start := first - viewWindowOverscan
						if start < 0 {
							start = 0
						}
						if start >= n {
							start = n - 1
						}
						end := first + paneTableRowsFor(rec, rows) + viewWindowOverscan
						if end > n {
							end = n
						}
						if end < start {
							end = start
						}
						var windowRows []viewRowItem
						if rowCount > 0 && end > start {
							windowRows = dirWindowRows(rec.Dir, start, end)
						}
						w, included := extractViewWindow(n, start, end, viewWindowOverscan, sv.ContentRevision, nil, &budget, func(i int) string {
							if i < start || i-start >= len(windowRows) {
								return ""
							}
							return windowRows[i-start].Text
						})
						sv.Window = &w
						if rowCount > 0 && included > 0 {
							if included > len(windowRows) {
								included = len(windowRows)
							}
							sv.Rows = windowRows[:included]
						}
						var windowEntries []dirEntry
						entryStart := 0
						if rowCount > 0 && included > 0 {
							windowEntries, entryStart = dirWindowEntries(rec.Dir, w.StartLine, w.StartLine+included)
						} else {
							windowEntries = []dirEntry{}
						}
						listing = buildDirListing(rec.Dir, true, windowEntries, entryStart)
					} else {
						listing = buildDirListing(rec.Dir, true, []dirEntry{}, 0)
					}
				} else {
					surfaceRows, legacyListing := buildDirSurface(rec.Dir)
					listing = legacyListing
					lines := make([]string, 0, len(surfaceRows))
					for _, r := range surfaceRows {
						lines = append(lines, r.Text)
					}
					if len(lines) == 0 {
						lines = []string{""}
					}
					sv.Rows = surfaceRows
					sv.Lines = lines
					sv.LineCount = len(lines)
				}
				sv.Listing = listing
				sv.Cursor = viewCursorState{Kind: "row", Row: listing.Cursor}
				items := []string{}
				if listing.Selection != nil {
					items = []string{listing.Selection.ID}
				}
				sv.Selection = viewSelectionState{Kind: "cursor", Row: listing.Cursor, Items: items}
				if !windowed || isActive {
					sv.Actions = dirSurfaceActions(rec.Dir.Path)
				}
			}
		case viewKindMarkdown:
			if rec.Markdown != nil {
				sv.Title = rec.Title
				rend := rec.Markdown.renderedFor(cols)
				sv.LineCount = len(rend.Lines)
				sv.ContentRevision = rec.contentRev
				sv.Editable = false
				sv.ModifiedOnDisk = rec.Markdown.ModifiedOnDisk
				if !windowed || isActive {
					sv.Lines = rend.Lines
					sv.Markdown = rec.Markdown.payload(rend)
					if rec.Markdown.Doc != nil && rec.Markdown.Doc.truncated {
						sv.Markdown["truncated"] = true
					}
				}
			} else {
				sv.Lines = []string{""}
				sv.LineCount = 1
			}
		case viewKindCompare:
			if rec.Compare != nil {
				lines := rec.Compare.Lines
				sv.Title = rec.Title
				sv.Editable = false
				sv.LineCount = len(lines)
				sv.ContentRevision = rec.contentRev
				sv.Compare = rec.Compare.surfacePayload()
				if windowed {
					if isActive {
						first := sv.Viewport.FirstLine
						start := first - viewWindowOverscan
						end := first + contentViewRows + viewWindowOverscan
						w, _ := extractViewWindow(len(lines), start, end, viewWindowOverscan, sv.ContentRevision, nil, &budget, func(i int) string {
							if i >= 0 && i < len(lines) {
								return lines[i]
							}
							return ""
						})
						sv.Window = &w
					}
				} else {
					sv.Lines = append([]string(nil), lines...)
					sv.LineCount = len(sv.Lines)
				}
			} else {
				sv.Lines = []string{""}
				sv.LineCount = 1
			}
		case viewKindProcesses:
			// Process tables never expose lines/full rows; only the bounded
			// processes payload and matching windowed display rows.
			sv.Lines = nil
			var payload *processesPayload
			var displayRows []viewRowItem
			var cur viewCursorState
			var sel viewSelectionState
			var rowStart, lineCount int
			if svc != nil {
				// Use the representative pane already resolved above.
				payload, displayRows, cur, sel, rowStart, lineCount = svc.buildProcessesSurfaceWithPane(rec, procGranted, procAccessMode, vm.findPane(displayPane), rows, sv.Scroll.Y)
			} else if rec.Processes != nil {
				payload = redactedProcessesPayload("capability_denied")
				cur = viewCursorState{Kind: "none"}
				sel = viewSelectionState{Kind: "none"}
			}
			sv.Processes = payload
			if procGranted && rec.Processes != nil {
				sv.Rows = displayRows
				sv.LineCount = lineCount
				sv.Cursor = cur
				sv.Selection = sel
				sv.Scroll.Y = rowStart
				sv.Viewport.FirstLine = rowStart
				sv.Viewport.Rows = rows
				sv.Viewport.Cols = cols
				if payload != nil {
					sv.ContentRevision = payload.Revision
				}
			} else {
				sv.Rows = nil
				sv.LineCount = 0
				sv.ContentRevision = 0
				sv.Cursor = cur
				sv.Selection = sel
			}
		case viewKindBuiltin:
			// Host-rendered persistent built-in: service exposes only safe
			// identity/mode/restore/selection metadata and never content.
			sv.Title = rec.Title
			sv.Editable = false
			sv.Lines = nil
			sv.ContentRevision = rec.contentRev
			if rec.Builtin != nil {
				b := rec.Builtin.clone()
				sv.Builtin = b
				sv.LineCount = b.LineCount
			} else {
				sv.Builtin = &builtinViewState{
					Surface:       rec.Surface,
					Mode:          builtinModeReadOnly,
					RestorePolicy: builtinRestoreIdentity,
				}
			}
		}
		out = append(out, sv)
	}
	return out
}

// trimExternalCaches bounds aggregate materialized external-row memory by
// dropping non-focused views back to light count/ID descriptors; content
// revisions stay exact and rows rematerialize lazily on demand.
func (vm *viewManager) trimExternalCaches(keepID string, maxRows int) {
	if vm == nil || maxRows <= 0 {
		return
	}
	total := 0
	for _, rec := range vm.views {
		if rec != nil && rec.Kind == viewKindExternal && rec.External != nil {
			total += rec.External.materializedCacheRows()
		}
	}
	if total <= maxRows {
		return
	}
	for _, rec := range vm.views {
		if total <= maxRows {
			break
		}
		if rec == nil || rec.ID == keepID || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		rows := rec.External.materializedCacheRows()
		if rows > 0 {
			rec.External.dropMaterializedCache()
			total -= rows
		}
	}
}

func liveWorkDir(s *contextService, rec *serviceViewRec, ext *externalViewState) string {
	if ext != nil && strings.TrimSpace(ext.bufferWork) != "" {
		if abs, ok := absCwdForAttempt(s.legacyBaseCwd(), ext.bufferWork); ok {
			return abs
		}
		return ext.bufferWork
	}
	if rec != nil {
		if raw := s.viewCurrentDirAttempt(rec); raw != "" {
			if abs, ok := absCwdForAttempt(s.legacyBaseCwd(), raw); ok {
				return abs
			}
			return raw
		}
	}
	if base := s.legacyBaseCwd(); base != "" {
		if abs, ok := absCwdForAttempt("", base); ok {
			return abs
		}
	}
	return ""
}

func (s *contextService) buildDomain() ServiceDomain {
	ws := s.workspaceID
	if ws == "" {
		ws = "workspace-0"
	}
	wt := s.worktreeID
	if wt == "" {
		wt = "workspace-0"
	}
	dom := ServiceDomain{
		Context: domainContext{
			ID:        s.contextID,
			Workspace: ws,
			Worktree:  wt,
		},
		Workspace: domainWorkspace{ID: ws, Kind: "workspace", Root: "."},
		Worktree:  domainWorkspace{ID: wt, Kind: "worktree", Root: "."},
		Sessions:  []domainSession{},
		Files:     []domainFile{},
		Attention: []domainAttention{},
	}
	if s.vm == nil {
		return dom
	}
	previews := len(s.vm.byCodeSessions) > 0
	seenEdit := make(map[int]bool)
	for _, rec := range s.vm.views {
		switch rec.Kind {
		case viewKindEditable:
			if rec.BufferID > 0 && seenEdit[rec.BufferID] == false {
				seenEdit[rec.BufferID] = true
				path := rec.Title
				modified := false
				modifiedOnDisk := false
				for _, b := range s.core.Buffers {
					if b.ID == rec.BufferID {
						path = b.Name
						modified = b.Modified
						modifiedOnDisk = b.modifiedOnDisk
						break
					}
				}
				dom.Files = append(dom.Files, domainFile{Path: path, View: rec.ID, Modified: modified, ModifiedOnDisk: modifiedOnDisk, Editable: true})
			}
		case viewKindExternal:
			ext := rec.External
			if ext != nil {
				adapterID := ext.AdapterID
				if adapterID != "" {
					adapterID = s.adapterRefForExt(ext)
				}
				firstMsg, lastMsg := "", ""
				if previews {
					firstMsg, lastMsg = ext.firstAndLastMessages()
				}
				dom.Sessions = append(dom.Sessions, domainSession{
					ID: ext.SessionID, ParentID: ext.ParentSessionID,
					Lane: ext.Lane, LaneKind: ext.LaneKind, Agent: ext.Agent,
					Model: ext.Model, Provider: ext.Provider, Variant: ext.Variant,
					Title: ext.Title, FirstMessage: firstMsg, LastMessage: lastMsg,
					Status:       ext.Status,
					LastTurn:     ext.LastTurn,
					PromptActive: ext.Prompt.Active, View: rec.ID,
					SubagentsFilter: ext.SubagentsFilter,
					AdapterID:       adapterID, BufferID: ext.BufferID,
					Work:    liveWorkDir(s, rec, ext),
					Running: ext.Prompt.Active || ext.Status == "busy" || ext.Status == "running",
				})
			}
		}
	}
	// While the host Code Sessions browser is open, include closed catalog
	// sessions as additive rows (closed:true, view:"") so the browser can show
	// and reopen/restart sessions whose container was stopped, without starting
	// anything. Live rows above win on duplicate session ids.
	if previews {
		live := map[string]bool{}
		for _, ds := range dom.Sessions {
			live[ds.ID] = true
		}
		for _, ce := range s.catalogSortedEntries(true) {
			if ce == nil || ce.SessionID == "" || live[ce.SessionID] {
				continue
			}
			lane := ce.Lane
			if lane == "" {
				lane = "main"
			}
			laneKind := ce.LaneKind
			if laneKind == "" {
				laneKind = "main"
			}
			status := "closed"
			dom.Sessions = append(dom.Sessions, domainSession{
				ID: ce.SessionID, ParentID: ce.ParentID,
				Lane: lane, LaneKind: laneKind, Agent: ce.Agent,
				Model: ce.Model, Provider: ce.Provider, Variant: ce.Variant,
				Title: ce.Title, FirstMessage: ce.FirstMessage,
				LastMessage: ce.LastMessage, Status: status,
				View: "", AdapterID: ce.AdapterID, BufferID: ce.BufferID,
				Work:    ce.Work,
				Running: ce.Running,
				Closed:  true, CreatedAt: ce.CreatedAt, UpdatedAt: ce.UpdatedAt,
			})
		}
	}
	dom.Attention = s.buildAttention()
	return dom
}

func attentionViewTitle(rec *serviceViewRec, ext *externalViewState) string {
	if rec != nil && rec.Title != "" {
		return rec.Title
	}
	if ext != nil {
		if ext.Title != "" {
			return ext.Title
		}
		return ext.SessionID
	}
	return ""
}

func isToolErrorPart(p *externalPart) bool {
	return p != nil && p.Type == "tool" && (p.Status == "error" || p.Error != "")
}

func toolErrorMessage(p *externalPart) string {
	if p == nil {
		return ""
	}
	if p.Error != "" {
		return p.Error
	}
	return p.Output
}

func toolErrorTitle(p *externalPart) string {
	if p == nil {
		return ""
	}
	if p.Tool != "" {
		return p.Tool
	}
	if p.Description != "" {
		return p.Description
	}
	return "tool"
}

func toolErrorAction(p *externalPart) string {
	if p != nil && p.Path != "" {
		return "open-file"
	}
	return "focus"
}

func (s *contextService) buildAttention() []domainAttention {
	out := []domainAttention{}
	if s.vm == nil {
		return out
	}
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		title := attentionViewTitle(rec, ext)
		adapterID := ""
		if ext.AdapterID != "" {
			adapterID = s.adapterRefForExt(ext)
		}
		for _, perm := range ext.Permissions {
			out = append(out, domainAttention{
				Kind: "permission", ID: perm.ID, Session: ext.SessionID,
				View: rec.ID, Action: perm.Action,
				Title: title, RowID: "permission:" + perm.ID, AdapterID: adapterID,
			})
		}
		for _, q := range ext.Questions {
			out = append(out, domainAttention{
				Kind: "question", ID: q.ID, Session: ext.SessionID, View: rec.ID,
				Title: title, RowID: "question:" + q.ID, AdapterID: adapterID,
			})
		}
		blocked := len(ext.Permissions) > 0 || len(ext.Questions) > 0 ||
			ext.Prompt.Blocked != ""
		hasError := ext.Error != "" || ext.Reattach == "error"
		if ext.Lane == "main" && ext.awaitingUser && !blocked && !hasError {
			if ext.awaitingKind == "tool-error" {
				if p := ext.findPart(ext.awaitingPartID); isToolErrorPart(p) {
					out = append(out, domainAttention{
						Kind: "tool-error", ID: "tool:" + p.ID, Session: ext.SessionID,
						View: rec.ID, Action: toolErrorAction(p),
						Message: toolErrorMessage(p), Title: toolErrorTitle(p),
						RowID: ext.awaitingRowID, AdapterID: adapterID,
					})
				}
			} else if ext.awaitingRowID != "" {
				out = append(out, domainAttention{
					Kind: "ready", ID: "ready:" + ext.SessionID,
					Session: ext.SessionID, View: rec.ID,
					Action: "focus", Title: title,
					RowID: ext.awaitingRowID, AdapterID: adapterID,
				})
			}
		}
		if hasError {
			msg := ext.Error
			if msg == "" {
				msg = "opencode session unavailable"
			}
			rowID := "reattach-error"
			if ext.activeErrorPart != "" {
				rowID = "part:" + ext.activeErrorPart
			}
			out = append(out, domainAttention{
				Kind: "error", ID: "reattach:" + ext.SessionID,
				Session: ext.SessionID, View: rec.ID,
				Action: "reattach", Message: msg,
				Title: title, RowID: rowID, AdapterID: adapterID,
			})
		}
	}
	return out
}

func (s *contextService) buildServiceView() View {
	return s.buildServiceViewMode(false)
}

// buildServiceViewMode builds the structured view. Legacy v1 (windowed=false)
// is byte-for-byte unchanged; negotiated view_schema 2 (windowed=true) omits
// full lines[]/buffer.text and attaches bounded viewport windows to active
// pane tabs while keeping layout/focus/domain/cursor/selection/actions/marks.
func (s *contextService) buildServiceViewMode(windowed bool) View {
	return s.buildServiceViewModeFor(windowed, true)
}

func (vm *viewManager) viewPaneColsFor(rec *serviceViewRec, viewports map[string]*viewPaneViewport) int {
	cols := 80
	if vm == nil || rec == nil {
		return cols
	}
	if p := vm.paneShowingView(rec.ID); p != nil {
		if vp := viewports[p.ID]; vp != nil && vp.Cols > 0 {
			cols = vp.Cols
		}
	}
	if p := vm.paneContaining(rec.ID); p != nil {
		if vp := viewports[p.ID]; vp != nil && vp.Cols > 0 {
			cols = vp.Cols
		}
	}
	return cols
}

func (s *contextService) applyExternalWrapWidths(viewports map[string]*viewPaneViewport) bool {
	if s == nil || s.vm == nil {
		return false
	}
	changed := false
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		cols := s.vm.viewPaneColsFor(rec, viewports)
		if rec.External.setWrapCols(cols) {
			changed = true
		}
	}
	return changed
}

func (s *contextService) syncExternalWrapWidthsForRec(rec *serviceViewRec) {
	if s == nil || s.vm == nil || rec == nil ||
		rec.Kind != viewKindExternal || rec.External == nil {
		return
	}
	_, viewports, _ := s.vm.buildLayout(s.core)
	cols := s.vm.viewPaneColsFor(rec, viewports)
	rec.External.setWrapCols(cols)
}

// outputIsCompile reports whether an output view is the compile surface.
func outputIsCompile(rec *serviceViewRec) bool {
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		return false
	}
	return rec.Surface == shellSurfaceCompile ||
		rec.Output.Kind == shellSurfaceCompile
}

// outputFollowsBottom reports whether an output pane participates in sticky
// tail following (interactive Shell, and non-interactive shell/compile scib
// output views once explicitly at the end or initially for shell).
func outputFollowsBottom(rec *serviceViewRec) bool {
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		return false
	}
	return rec.Output.Interactive || isShellRunSurface(rec.Surface) ||
		isShellRunSurface(rec.Output.Kind)
}

// syncCodeFollowBottom keeps Code external-stream panes and shell/compile
// output panes that are pinned to the tail at the new bottom as rows arrive or
// pane geometry changes. Unpinned panes keep their place; a restored or newly
// shown pane seeds its pin from its actual current scroll position so a reader
// who was scrolled up stays there. Returns true when any pane scroll changed
// and layout should rebuild.
func (vm *viewManager) syncCodeFollowBottom(core *SliceCore, viewports map[string]*viewPaneViewport) bool {
	if vm == nil {
		return false
	}
	changed := false
	for _, p := range vm.allPanes() {
		if p == nil || p.View == "" {
			continue
		}
		rec := vm.byID[p.View]
		if rec == nil {
			continue
		}
		follow := (rec.Kind == viewKindExternal && rec.External != nil) ||
			outputFollowsBottom(rec)
		if !follow {
			continue
		}
		if rec.Kind == viewKindExternal && rec.External.Reattach == "pending" {
			// A restored transcript is waiting for async history replay; its
			// current row count is only the placeholder. Preserve the saved
			// scroll and seed follow-bottom from the real transcript once
			// reattach settles.
			continue
		}
		vp := viewports[p.ID]
		if vp == nil || vp.Rows < 1 {
			continue
		}
		lines := vm.viewLineCountForCols(core, rec, vp.Cols)
		tableRows := vm.effectiveTableRowsForPane(p.ID, rec, vp.Rows)
		maxScroll := lines - tableRows
		if maxScroll < 0 {
			maxScroll = 0
		}
		if !p.codeFollowInit {
			p.codeFollowInit = true
			if outputIsCompile(rec) {
				// Compile output starts at the top so the first diagnostics are
				// visible; it only follows after the user explicitly scrolls to
				// the end.
				p.codeFollowBottom = false
			} else {
				p.codeFollowBottom = p.ScrollY >= maxScroll
			}
			p.codeOverscroll = false
		}
		if p.ScrollY < 0 {
			p.ScrollY = 0
			changed = true
		}
		if p.codeFollowBottom {
			p.codeOverscroll = false
			if p.ScrollY != maxScroll {
				p.ScrollY = maxScroll
				changed = true
			}
		} else if !outputIsCompile(rec) && p.ScrollY > maxScroll {
			// A detail-toggle collapse may keep the clicked row anchored past the
			// new end (blank rows below) until the reader scrolls; otherwise clamp
			// a scrolled-up pane to the new end without silently re-pinning.
			if (!p.codeOverscroll) {
				p.ScrollY = maxScroll
				changed = true
			}
		} else if p.ScrollY <= maxScroll {
			p.codeOverscroll = false
		}
	}
	return changed
}

// pinCodeViewBottom makes a successful prompt/steer jump every pane showing
// that Code view to the transcript end and keeps following subsequent output,
// even when the reader was scrolled up before sending.
func (s *contextService) pinCodeViewBottom(viewID string) {
	if s == nil || s.vm == nil || viewID == "" {
		return
	}
	for _, p := range s.vm.allPanes() {
		if p != nil && p.View == viewID {
			p.codeFollowInit = true
			p.codeFollowBottom = true
			p.codeOverscroll = false
		}
	}
}

func (s *contextService) prepareServiceViewLayout() (ServiceLayout, map[string]*viewPaneViewport, map[string]*viewScroll) {
	var layout ServiceLayout
	var viewports map[string]*viewPaneViewport
	var scrolls map[string]*viewScroll

	if s.vm != nil {
		layout, viewports, scrolls = s.vm.buildLayout(s.core)
		if s.applyExternalWrapWidths(viewports) {
			s.syncContentRevisions()
			layout, viewports, scrolls = s.vm.buildLayout(s.core)
		} else {
			s.syncContentRevisions()
		}
		if s.vm.syncCodeFollowBottom(s.core, viewports) {
			layout, viewports, scrolls = s.vm.buildLayout(s.core)
		}
	} else {
		s.syncContentRevisions()
	}
	return layout, viewports, scrolls
}

// serviceViewDelta is the compact update-event payload for view-deltas-v1
// subscribers. It carries only the changed surface entry plus the layout and
// domain state the host needs to keep panes, scroll-follow and session
// summaries current; untouched views are not rebuilt or re-serialized.
type serviceViewDelta struct {
	Seq        int           `json:"seq"`
	ActiveView string        `json:"active_view"`
	Entry      SurfaceView   `json:"entry"`
	Layout     ServiceLayout `json:"layout"`
	Domain     ServiceDomain `json:"domain"`
}

func (s *contextService) buildServiceViewDelta(seq int, viewID string, procGranted bool) (serviceViewDelta, bool) {
	if s.vm == nil || viewID == "" || s.vm.byID[viewID] == nil {
		return serviceViewDelta{}, false
	}
	layout, viewports, scrolls := s.prepareServiceViewLayout()
	entry, ok := s.vm.buildSurfaceViewModeForServiceOne(
		s.core, viewports, scrolls, true, procGranted, s.procAccessMode, s, viewID)
	if ok == false {
		return serviceViewDelta{}, false
	}
	s.vm.trimExternalCaches(s.vm.focus, externalCacheTotalMaxRows)
	return serviceViewDelta{
		Seq: seq, ActiveView: s.vm.focus, Entry: entry,
		Layout: layout, Domain: s.buildDomain(),
	}, true
}

func (s *contextService) buildServiceViewModeFor(windowed bool, procGranted bool) View {
	layout, viewports, scrolls := s.prepareServiceViewLayout()
	v := buildViewMode(s.core, s.seq, windowed)
	if s.vm == nil {
		return v
	}
	if windowed {
		v.ViewSchema = 2
	} else {
		v.ViewSchema = 1
	}
	v.ActiveView = s.vm.focus
	v.Views = s.vm.buildSurfaceViewsModeForService(s.core, viewports, scrolls, windowed, procGranted, s.procAccessMode, s)
	s.vm.trimExternalCaches(s.vm.focus, externalCacheTotalMaxRows)
	v.Layout = layout
	v.Domain = s.buildDomain()
	v.Ring = s.vm.ringSnapshot()
	// Top-level legacy scroll fields follow the focused editable pane when the
	// focus is an editable document; otherwise the canonical buffer fields and
	// scroll stay at their neutral values.
	if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind == viewKindEditable {
		if p := s.vm.paneForView(rec.ID); p != nil {
			if sc := scrolls[p.ID]; sc != nil {
				v.Scroll = *sc
				v.Viewport.FirstLine = sc.Y
			}
		}
	}
	return v
}

// handleViewRange is the explicit bounded range op for lines outside the
// viewport window (host clients use it for jumps/search reveal). It is
// read-only, clamps lines/bytes with the same display truncation as windows,
// and never returns unbounded JSON.
// resolveRangeTarget resolves read-only window ops that mirror view-range:
// explicit view/session/path/dir wins, otherwise the focused view, else the
// editable view for the current core buffer.
func (s *contextService) resolveRangeTarget(req *JsonVal, op string) (*serviceViewRec, string, string) {
	if jsonGet(req, "view") != nil || jsonGet(req, "session") != nil ||
		jsonGet(req, "path") != nil || jsonGet(req, "dir") != nil {
		return s.resolveViewTarget(req)
	}
	var rec *serviceViewRec
	if s.vm != nil {
		if s.vm.focus != "" {
			rec = s.vm.byID[s.vm.focus]
		}
		if rec == nil && s.core != nil && curBuf(s.core) != nil {
			for _, r := range s.vm.views {
				if r.Kind == viewKindEditable && r.BufferID == curBuf(s.core).ID {
					rec = r
					break
				}
			}
		}
	}
	if rec == nil {
		return nil, "view_not_found", "no target view for " + op
	}
	return rec, "", ""
}

func (s *contextService) handleViewRange(req *JsonVal, id any, audit *auditMeta) {
	rec, code, msg := s.resolveRangeTarget(req, "view-range")
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	start := 0
	if v := jsonGet(req, "start_line"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 {
			s.respondError(id, "invalid_request", "start_line must be a non-negative integer", audit, nil)
			return
		}
		start = n
	}
	count := 64
	if v := jsonGet(req, "count"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			s.respondError(id, "invalid_request", "count must be a positive integer", audit, nil)
			return
		}
		count = n
	}
	countClamped := false
	if count > viewRangeMaxLines {
		count = viewRangeMaxLines
		countClamped = true
	}
	var lineCount int
	var getLine func(int) string
	switch rec.Kind {
	case viewKindEditable:
		var b *Buffer
		for _, buf := range s.core.Buffers {
			if buf.ID == rec.BufferID {
				b = buf
				break
			}
		}
		if b == nil {
			s.respondError(id, "view_not_found", "editable view has no buffer: "+rec.ID, audit, nil)
			return
		}
		lineCount = b.lineCount()
		getLine = func(i int) string { return b.lineSlice(i) }
	case viewKindExternal:
		if rec.External == nil {
			lineCount = 1
			getLine = func(i int) string { return "" }
			break
		}
		s.syncExternalWrapWidthsForRec(rec)
		rec.External.ensureRender(false)
		lineCount = rec.External.cachedRowCount()
		getLine = func(i int) string { return rec.External.lineAtPrepared(i) }
	case viewKindListing:
		if rec.Dir == nil {
			s.respondError(id, "event_failed", "listing view has no state: "+rec.ID, audit, nil)
			return
		}
		lineCount = dirRowCount(rec.Dir)
		if lineCount < 1 {
			lineCount = 1
		}
		getLine = func(i int) string {
			if row, ok := dirBuildRowAt(rec.Dir, i); ok {
				return row.Text
			}
			return ""
		}
	case viewKindOutput:
		if rec.Output == nil {
			s.respondError(id, "event_failed", "output view has no state: "+rec.ID, audit, nil)
			return
		}
		lineCount = rec.Output.lineCount()
		getLine = func(i int) string { return rec.Output.lineAt(i) }
	case viewKindMarkdown:
		if rec.Markdown == nil {
			s.respondError(id, "event_failed", "markdown view has no state: "+rec.ID, audit, nil)
			return
		}
		rend := rec.Markdown.renderedFor(s.markdownPaneCols(rec))
		lineCount = len(rend.Lines)
		if lineCount < 1 {
			lineCount = 1
		}
		getLine = func(i int) string {
			if i >= 0 && i < len(rend.Lines) {
				return rend.Lines[i]
			}
			return ""
		}
	case viewKindCompare:
		if rec.Compare == nil {
			s.respondError(id, "event_failed", "compare view has no state: "+rec.ID, audit, nil)
			return
		}
		lines := rec.Compare.Lines
		lineCount = len(lines)
		if lineCount < 1 {
			lineCount = 1
		}
		getLine = func(i int) string {
			if i >= 0 && i < len(lines) {
				return lines[i]
			}
			return ""
		}
	default:
		s.respondError(id, "view_not_found", "unsupported view kind: "+rec.Kind, audit, nil)
		return
	}
	if lineCount < 1 {
		lineCount = 1
	}
	s.syncContentRevisions()
	rev := viewContentRev(rec)
	var w viewWindow
	if start >= lineCount {
		w = viewWindow{
			StartLine:       start,
			Lines:           make([]string, 0),
			LineCount:       lineCount,
			ContentRevision: rev,
			Limits:          viewWindowLimitsFor(0),
		}
	} else {
		budget := viewRangeMaxBytes
		end := start + count
		if end > lineCount {
			end = lineCount
		}
		w, _ = extractViewWindow(lineCount, start, end, 0, rev, nil, &budget, getLine)
	}
	if countClamped {
		w.Truncated = true
		w.TruncatedWindow = true
	}
	fields := map[string]any{
		"ok":               true,
		"view_id":          rec.ID,
		"kind":             rec.Kind,
		"title":            rec.Title,
		"start_line":       w.StartLine,
		"lines":            w.Lines,
		"line_count":       w.LineCount,
		"content_revision": w.ContentRevision,
		"limits":           w.Limits,
	}
	if w.Truncated {
		fields["truncated"] = true
	}
	if w.TruncatedLines > 0 {
		fields["truncated_lines"] = w.TruncatedLines
	}
	if w.TruncatedWindow {
		fields["truncated_window"] = true
	}
	s.respond(id, fields, audit)
}

// viewPointLineColumns maps a 0-based display cell column on one line (no
// trailing '\n') to a byte offset within that line and the effective clamped
// column. Tab stops advance to the next multiple of viewPointTabWidth; a click
// inside a tab stays at the tab start unless wantCol reaches the tab end (host
// offset_for_text semantics). Every other utf8CpNext step (valid UTF-8 rune,
// control/C0 byte, or invalid byte/lead step) occupies one display cell.
func viewPointLineColumns(line string, wantCol int) (int, int) {
	n := len(line)
	pos := 0
	col := 0
	for pos < n && col < wantCol {
		if line[pos] == '\t' {
			adv := viewPointTabWidth - (col % viewPointTabWidth)
			if col+adv > wantCol {
				return pos, wantCol
			}
			col += adv
			pos++
			continue
		}
		next := utf8CpNext(line, n, pos)
		if next <= pos {
			next = pos + 1
		}
		col++
		pos = next
	}
	if col < wantCol {
		// Reached end of line before wantCol: past EOL clamps to line_end.
		return pos, col
	}
	return pos, wantCol
}

// viewPointLineWidth returns the display-cell width of one line under the
// same offset_for_text cell rules (tabs to 8-column stops, one cell per UTF-8
// step including controls/invalid bytes).
func viewPointLineWidth(line string) int {
	n := len(line)
	pos := 0
	col := 0
	for pos < n {
		if line[pos] == '\t' {
			col += viewPointTabWidth - (col % viewPointTabWidth)
			pos++
			continue
		}
		next := utf8CpNext(line, n, pos)
		if next <= pos {
			next = pos + 1
		}
		col++
		pos = next
	}
	return col
}

// handleViewPoint is the read-only click-map op for windowed hosts: map a
// 0-based global line and display cell column to a byte offset using host
// offset_for_text semantics, O(log N + line bytes) via the M7-T15 line index
// and lineSlice (no full buffer text copy/scan). Editable views and editable
// shell/compile output views are supported (todo 154); external/listing
// targets return read_only_view with view metadata; no file/state/seq mutation
// ever occurs.
func (s *contextService) handleViewPoint(req *JsonVal, id any, audit *auditMeta) {
	rec, code, msg := s.resolveRangeTarget(req, "view-point")
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	lineVal := jsonGet(req, "line")
	if lineVal == nil || lineVal.Kind == JSONNull {
		s.respondError(id, "invalid_request", "view-point needs a non-negative integer line", audit, nil)
		return
	}
	line, ok := jsonIntStrict(lineVal)
	if !ok || line < 0 || line > viewPointMaxCounter {
		s.respondError(id, "invalid_request",
			"line must be a non-negative integer within range", audit, nil)
		return
	}
	col := 0
	if v := jsonGet(req, "col"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > viewPointMaxCounter {
			s.respondError(id, "invalid_request",
				"col must be a non-negative integer within range", audit, nil)
			return
		}
		col = n
	}
	if rec.Kind == viewKindOutput && rec.Output != nil && !outputEditableSurface(rec) {
		out := rec.Output
		s.syncContentRevisions()
		lineCount := out.lineCount()
		if lineCount < 1 {
			lineCount = 1
		}
		var text string
		var starts []int
		if out.spool != nil {
			text = "" // offsets come from the spool line index; no full read
		} else {
			text = out.linesText()
			starts = buildLineStarts(text)
			if len(starts) < 1 {
				starts = []int{0}
			}
			if len(starts) > lineCount {
				lineCount = len(starts)
			} else {
				for len(starts) < lineCount {
					starts = append(starts, len(text))
				}
			}
		}
		textLen := len(text)
		if out.spool != nil {
			textLen = int(out.spool.byteCount())
		}
		resolvedLine := line
		var offset, lineStart, lineEnd, effCol int
		if resolvedLine >= lineCount {
			resolvedLine = lineCount - 1
			if out.spool != nil {
				ls, le, _ := out.spool.lineRange(resolvedLine)
				lineStart, lineEnd = ls, le
			} else {
				lineStart = starts[resolvedLine]
				if lineStart > textLen {
					lineStart = textLen
				}
				lineEnd = textLen
			}
			offset = textLen
			effCol = viewPointLineWidth(out.lineAt(resolvedLine))
		} else {
			if out.spool != nil {
				ls, le, ok := out.spool.lineRange(resolvedLine)
				if !ok {
					ls, le = 0, 0
				}
				lineStart, lineEnd = ls, le
			} else {
				lineStart = starts[resolvedLine]
				if resolvedLine+1 < lineCount {
					lineEnd = starts[resolvedLine+1] - 1
				} else {
					lineEnd = textLen
				}
				if lineStart > textLen {
					lineStart = textLen
				}
				if lineEnd < lineStart {
					lineEnd = lineStart
				}
			}
			rel, ec := viewPointLineColumns(out.lineAt(resolvedLine), col)
			offset = lineStart + rel
			if offset > lineEnd {
				offset = lineEnd
			}
			effCol = ec
		}
		s.respond(id, map[string]any{
			"ok":               true,
			"view_id":          rec.ID,
			"line":             resolvedLine,
			"col":              effCol,
			"offset":           offset,
			"line_start":       lineStart,
			"line_end":         lineEnd,
			"line_count":       lineCount,
			"content_revision": viewContentRev(rec),
		}, audit)
		return
	}
	var b *Buffer
	if rec.Kind == viewKindOutput && rec.Output != nil {
		b = rec.Output.syncBufFromLines()
	} else if rec.Kind == viewKindEditable {
		for _, buf := range s.core.Buffers {
			if buf.ID == rec.BufferID {
				b = buf
				break
			}
		}
	} else {
		s.respondReadOnlyView(id, audit, rec, "view-point")
		return
	}
	if b == nil {
		if rec.Kind == viewKindOutput {
			s.respondError(id, "view_not_found", "output view has no editable state: "+rec.ID, audit, nil)
		} else {
			s.respondError(id, "view_not_found", "editable view has no buffer: "+rec.ID, audit, nil)
		}
		return
	}
	s.syncContentRevisions()
	starts := b.ensureLineStarts()
	lineCount := len(starts)
	if lineCount < 1 {
		lineCount = 1
	}
	textLen := len(b.text())
	resolvedLine := line
	var offset, lineStart, lineEnd, effCol int
	if resolvedLine >= lineCount {
		// Past EOF: offset_for_text returns len(text) regardless of col; the
		// response reports the last line clamped with that EOF column width.
		resolvedLine = lineCount - 1
		lineStart = starts[resolvedLine]
		if lineStart > textLen {
			lineStart = textLen
		}
		lineEnd = textLen
		offset = textLen
		effCol = viewPointLineWidth(b.lineSlice(resolvedLine))
	} else {
		lineStart = starts[resolvedLine]
		if resolvedLine+1 < lineCount {
			lineEnd = starts[resolvedLine+1] - 1
		} else {
			lineEnd = textLen
		}
		if lineStart > textLen {
			lineStart = textLen
		}
		if lineEnd < lineStart {
			lineEnd = lineStart
		}
		rel, ec := viewPointLineColumns(b.lineSlice(resolvedLine), col)
		offset = lineStart + rel
		if offset > lineEnd {
			offset = lineEnd
		}
		effCol = ec
	}
	fields := map[string]any{
		"ok":               true,
		"view_id":          rec.ID,
		"line":             resolvedLine,
		"col":              effCol,
		"offset":           offset,
		"line_start":       lineStart,
		"line_end":         lineEnd,
		"line_count":       lineCount,
		"content_revision": viewContentRev(rec),
	}
	s.respond(id, fields, audit)
}

func lineColToOffset(text string, line1, col1 int) int {
	if line1 < 1 {
		line1 = 1
	}
	if col1 < 1 {
		col1 = 1
	}
	pos := 0
	line := 1
	for line < line1 && pos < len(text) {
		if text[pos] == '\n' {
			line++
		}
		pos++
	}
	if line < line1 {
		return len(text)
	}
	col := 1
	for pos < len(text) && text[pos] != '\n' && col < col1 {
		pos = utf8CpNext(text, len(text), pos)
		col++
	}
	if pos > len(text) {
		pos = len(text)
	}
	return pos
}
