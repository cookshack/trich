package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	restoreSchemaName    = "trich-restore"
	restoreSchemaVersion = 1
	// restoreMaxBytes is the explicit restore-file size policy (load and
	// restore-save both reject files/encodings over this bound). Editable
	// buffer open/save itself is deliberately uncapped so large files remain
	// editable; a modified buffer can therefore be openable but too large to
	// fit a restore file, in which case restore-save fails explicitly with
	// restore_write_failed instead of writing an unloadable file.
	restoreMaxBytes = 16 << 20
	// Structural bounds for decoded restore files. They reject corrupt or
	// adversarial layouts deterministically before recursive validation and
	// before allocating unbounded view/layout/domain state. Generous enough for
	// normal use while preventing pathological nesting or entry counts.
	restoreMaxBuffers     = 4096
	restoreMaxViews       = 512
	restoreMaxLayoutNodes = 512
	restoreMaxLayoutDepth = 64
	restoreMaxListEntries = 4096
)

/* ------------------------------------------------------------------------- */
/* Restore file schema (version 1)                                            */
/*                                                                            */
/* Store only identifiers/capability-free refs, editable buffer state, layout, */
/* and reconstructible external UI state. Capability tokens, opencode bearer  */
/* tokens and streamed external parts/tool output are never written.          */

type restoreSize struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

type restoreBuffer struct {
	Name string `json:"name"`
	// Path is the canonical workspace-relative path attempt when it differs
	// from what Name resolves to under the launch root (for example a buffer
	// display name "md" opened from another directory). It preserves file
	// identity across restore without persisting raw absolute paths.
	Path     string  `json:"path,omitempty"`
	Point    int     `json:"point"`
	Mark     *int    `json:"mark"`
	Modified bool    `json:"modified"`
	Text     *string `json:"text,omitempty"`
}

type restorePermission struct {
	ID        string   `json:"id"`
	Action    string   `json:"action"`
	Resources []string `json:"resources,omitempty"`
	Save      []string `json:"save,omitempty"`
	CallID    string   `json:"call_id,omitempty"`
	Metadata  any      `json:"metadata,omitempty"`
}

type restoreQuestion struct {
	ID      string                  `json:"id"`
	Title   string                  `json:"title,omitempty"`
	Fields  []externalQuestionField `json:"fields"`
	Session string                  `json:"session_id"`
}

type restorePromptDraft struct {
	View   string `json:"view"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Cursor int    `json:"cursor"`
}

type restorePrompt struct {
	Active  bool                   `json:"active"`
	Last    string                 `json:"last"`
	LastID  string                 `json:"last_id,omitempty"`
	Queued  []externalQueuedPrompt `json:"queued"`
	Blocked string                 `json:"blocked,omitempty"`
}

type restoreExternal struct {
	Adapter         string              `json:"adapter,omitempty"`
	AdapterID       string              `json:"adapter_id,omitempty"`
	BufferID        string              `json:"buffer_id,omitempty"`
	BufferWork      string              `json:"buffer_work,omitempty"`
	MountRefs       []string            `json:"mount_refs,omitempty"`
	SessionID       string              `json:"session_id"`
	ParentSessionID string              `json:"parent_session_id"`
	Lane            string              `json:"lane"`
	LaneKind        string              `json:"lane_kind"`
	Title           string              `json:"title"`
	Agent           string              `json:"agent,omitempty"`
	Model           string              `json:"model,omitempty"`
	Provider        string              `json:"provider,omitempty"`
	Variant         string              `json:"variant,omitempty"`
	Thinking        string              `json:"thinking,omitempty"`
	SubagentsFilter string              `json:"subagents_filter,omitempty"`
	Status          string              `json:"status"`
	LastTurn        string              `json:"last_turn,omitempty"`
	ContainerRef    string              `json:"container_ref,omitempty"`
	Permissions     []restorePermission `json:"permissions,omitempty"`
	Questions       []restoreQuestion   `json:"questions,omitempty"`
	Prompt          *restorePrompt      `json:"prompt,omitempty"`
	// Additive external Code row selection state (schema v1). Absent fields
	// preserve the default row-0 selection behavior; explicit selections only.
	Row   *int     `json:"row,omitempty"`
	RowID string   `json:"row_id,omitempty"`
	Items []string `json:"items,omitempty"`
	// Additive external attention turn-end waiting state (schema v1):
	// awaiting is "ready" or "tool-error"; absent preserves old-restore
	// behavior. Row/part IDs are validated safe row identifiers, never text.
	Awaiting      string `json:"awaiting,omitempty"`
	AwaitingRowID string `json:"awaiting_row_id,omitempty"`
	AwaitingPart  string `json:"awaiting_part_id,omitempty"`
}

type restoreListing struct {
	Path        string   `json:"path"`
	Cursor      int      `json:"cursor"`
	Sort        string   `json:"sort"`
	Filter      string   `json:"filter"`
	ShowHidden  bool     `json:"show_hidden,omitempty"`
	ShowBackups bool     `json:"show_backups,omitempty"`
	Marks       []string `json:"marks,omitempty"`
	History     []string `json:"history,omitempty"`
	Revision    int      `json:"revision,omitempty"`
	WorktreeID  string   `json:"worktree_id,omitempty"`
}

type restoreProcessSort struct {
	Key       *string `json:"key"`
	Direction *string `json:"direction"`
}

type restoreProcesses struct {
	Sort       *restoreProcessSort `json:"sort"`
	Filter     string              `json:"filter"`
	Cursor     int                 `json:"cursor"`
	SelectedID string              `json:"selected_id,omitempty"`
}

func isJSONNullRaw(raw []byte) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func (rs *restoreProcessSort) UnmarshalJSON(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid restore processes sort")
	}
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 || trim[0] != '{' {
		return fmt.Errorf("invalid restore processes sort")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(trim, &raw); err != nil {
		return fmt.Errorf("invalid restore processes sort")
	}
	for k := range raw {
		if k != "key" && k != "direction" {
			return fmt.Errorf("invalid restore processes sort")
		}
	}
	rs.Key = nil
	rs.Direction = nil
	if v, ok := raw["key"]; ok && !isJSONNullRaw(v) {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return fmt.Errorf("invalid restore processes sort key")
		}
		rs.Key = &s
	}
	if v, ok := raw["direction"]; ok && !isJSONNullRaw(v) {
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return fmt.Errorf("invalid restore processes sort direction")
		}
		rs.Direction = &s
	}
	return nil
}

func (rp *restoreProcesses) UnmarshalJSON(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid restore processes config")
	}
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 || trim[0] != '{' {
		return fmt.Errorf("invalid restore processes config")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(trim, &raw); err != nil {
		return fmt.Errorf("invalid restore processes config")
	}
	for k := range raw {
		if k != "sort" && k != "filter" && k != "cursor" && k != "selected_id" {
			return fmt.Errorf("invalid restore processes config")
		}
	}
	rp.Sort = nil
	rp.Filter = ""
	rp.Cursor = 0
	rp.SelectedID = ""
	if v, ok := raw["sort"]; ok && !isJSONNullRaw(v) {
		var sortCfg restoreProcessSort
		if err := json.Unmarshal(v, &sortCfg); err != nil {
			return err
		}
		rp.Sort = &sortCfg
	}
	if v, ok := raw["filter"]; ok {
		if isJSONNullRaw(v) {
			return fmt.Errorf("invalid restore processes filter")
		}
		var f string
		if err := json.Unmarshal(v, &f); err != nil {
			return fmt.Errorf("invalid restore processes filter")
		}
		rp.Filter = f
	}
	if v, ok := raw["cursor"]; ok {
		if isJSONNullRaw(v) {
			return fmt.Errorf("invalid restore processes cursor")
		}
		var n int64
		if err := json.Unmarshal(v, &n); err != nil {
			return fmt.Errorf("invalid restore processes cursor")
		}
		if int64(int(n)) != n {
			return fmt.Errorf("invalid restore processes cursor")
		}
		rp.Cursor = int(n)
	}
	if v, ok := raw["selected_id"]; ok {
		if isJSONNullRaw(v) {
			return fmt.Errorf("invalid restore processes selected_id")
		}
		var sid string
		if err := json.Unmarshal(v, &sid); err != nil {
			return fmt.Errorf("invalid restore processes selected_id")
		}
		rp.SelectedID = sid
	}
	return nil
}

type restoreMarkdown struct {
	SourcePath string `json:"source_path"`
}

// restoreCompare persists only the two source buffer names; diff lines and
// source text are never stored in restore files (they are rebuilt from the
// restored buffers on load).
type restoreCompare struct {
	A string `json:"a"`
	B string `json:"b"`
}

// restoreBuiltin persists only safe built-in view identity/mode/policy
// metadata (todo 098). Host-rendered content, paths, targets, secrets, and
// live selection/cursor/line_count are never encoded.
type restoreBuiltin struct {
	Surface       string `json:"surface"`
	Mode          string `json:"mode,omitempty"`
	RestorePolicy string `json:"restore_policy,omitempty"`
	// Additive New Code Session draft state (safe bounded text/paths only;
	// surface code-new). Revalidated against live code-mounts on restore.
	Draft         string   `json:"draft,omitempty"`
	DraftCursor   int      `json:"draft_cursor,omitempty"`
	Mounts        []string `json:"mounts,omitempty"`
	MountsSet     bool     `json:"mounts_set,omitempty"`
	Focus         string   `json:"focus,omitempty"`
	MountCursor   int      `json:"mount_cursor,omitempty"`
	MountScroll   int      `json:"mount_scroll,omitempty"`
	InitialPrompt bool     `json:"initial_prompt,omitempty"`
	Agent         string   `json:"agent,omitempty"`
	Thinking      string   `json:"thinking,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	Model         string   `json:"model,omitempty"`
	Variant       string   `json:"variant,omitempty"`
	Dir           string   `json:"dir,omitempty"`
}

type restoreView struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	Surface   string            `json:"surface"`
	Title     string            `json:"title"`
	Buffer    string            `json:"buffer,omitempty"`
	External  *restoreExternal  `json:"external,omitempty"`
	Listing   *restoreListing   `json:"listing,omitempty"`
	Processes *restoreProcesses `json:"processes,omitempty"`
	Markdown  *restoreMarkdown  `json:"markdown,omitempty"`
	Builtin   *restoreBuiltin   `json:"builtin,omitempty"`
	Compare   *restoreCompare   `json:"compare,omitempty"`
	// Interactive is the safe identity marker for a restored persistent Shell
	// buffer (no command/output/history is ever persisted).
	Interactive bool `json:"interactive,omitempty"`
	// CurrentDir is the additive per-view current-dir origin (todo 106) for
	// views without a file/listing/cwd source (scratch editable views). It is
	// persisted only as a canonical workspace-relative safe path.
	CurrentDir string `json:"current_dir,omitempty"`
	// Presence markers distinguish absent from `null` for `processes` and
	// `builtin` validation on non-matching views.
	processesPresent bool
	processesNull    bool
	builtinPresent   bool
	builtinNull      bool
}

func (rv *restoreView) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	present := false
	null := false
	if v, ok := raw["processes"]; ok {
		present = true
		trim := bytes.TrimSpace(v)
		if bytes.Equal(trim, []byte("null")) {
			null = true
		} else if len(trim) == 0 || trim[0] != '{' {
			return fmt.Errorf("invalid restore processes field")
		}
	}
	builtinPresent := false
	builtinNull := false
	if v, ok := raw["builtin"]; ok {
		builtinPresent = true
		trim := bytes.TrimSpace(v)
		if bytes.Equal(trim, []byte("null")) {
			builtinNull = true
		} else if len(trim) == 0 || trim[0] != '{' {
			return fmt.Errorf("invalid restore builtin field")
		}
	}
	type alias restoreView
	var a alias
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return err
	}
	*rv = restoreView(a)
	rv.processesPresent = present
	rv.processesNull = null
	rv.builtinPresent = builtinPresent
	rv.builtinNull = builtinNull
	return nil
}

type restoreTab struct {
	View  string `json:"view"`
	Title string `json:"title,omitempty"`
	Kind  string `json:"kind,omitempty"`
}

type restoreLayoutNode struct {
	Kind        string    `json:"kind"`
	ID          string    `json:"id,omitempty"`
	Rect        *viewRect `json:"rect,omitempty"`
	Orientation string    `json:"orientation,omitempty"`
	// Ratio is additive/optional for split nodes; omitted means default 0.5.
	Ratio    *float64             `json:"ratio,omitempty"`
	Children []*restoreLayoutNode `json:"children,omitempty"`
	// View is the single view shown by a pane in the area-tab model. Legacy
	// version-1 files stored per-pane Tabs/ActiveTab fields instead; those are
	// still decoded for deterministic migration to area tabs.
	View           string       `json:"view,omitempty"`
	Tabs           []restoreTab `json:"tabs,omitempty"`
	ActiveTab      string       `json:"active_tab,omitempty"`
	ActiveTabIndex *int         `json:"active_tab_index,omitempty"`
	Scroll         *viewScroll  `json:"scroll,omitempty"`
	History        []string     `json:"history,omitempty"`
	HistoryIndex   int          `json:"history_index"`
}

type restoreAreaTab struct {
	ID         string             `json:"id,omitempty"`
	View       string             `json:"view,omitempty"`
	Title      string             `json:"title,omitempty"`
	Kind       string             `json:"kind,omitempty"`
	ActivePane string             `json:"active_pane,omitempty"`
	Focus      string             `json:"focus,omitempty"`
	Root       *restoreLayoutNode `json:"root,omitempty"`
}

type restoreLayout struct {
	ActivePane string             `json:"active_pane"`
	Focus      string             `json:"focus"`
	Root       *restoreLayoutNode `json:"root"`
	// Area-tab ownership (new schema, additive in version 1). Each tab owns
	// its own split tree in Root; ActiveTab is the active tab ID and
	// ActiveTabIndex is its index. Files without Tabs are legacy per-pane-tab
	// layouts migrated deterministically on load.
	Tabs           []restoreAreaTab `json:"tabs,omitempty"`
	ActiveTab      string           `json:"active_tab,omitempty"`
	ActiveTabIndex *int             `json:"active_tab_index,omitempty"`
	// TabBarHidden is the additive hidden-bar/tabless live-area state: Tabs
	// and their roots/views stay live while only the tab-bar chrome is hidden
	// with no reserved row. Omitted/false is the normal visible bar; legacy
	// 0-tab blank files remain Tabs empty with no active tab.
	TabBarHidden bool `json:"tab_bar_hidden,omitempty"`
}

type restoreSessionRef struct {
	ID           string `json:"id"`
	ParentID     string `json:"parent_id,omitempty"`
	Lane         string `json:"lane,omitempty"`
	LaneKind     string `json:"lane_kind,omitempty"`
	Agent        string `json:"agent,omitempty"`
	Model        string `json:"model,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Variant      string `json:"variant,omitempty"`
	Title        string `json:"title,omitempty"`
	Status       string `json:"status,omitempty"`
	View         string `json:"view,omitempty"`
	ContainerRef string `json:"container_ref,omitempty"`
	AdapterID    string `json:"adapter_id,omitempty"`
	BufferID     string `json:"buffer_id,omitempty"`
}

type restoreDomain struct {
	Context   domainContext       `json:"context"`
	Workspace domainWorkspace     `json:"workspace"`
	Worktree  domainWorkspace     `json:"worktree"`
	Sessions  []restoreSessionRef `json:"sessions,omitempty"`
	Files     []domainFile        `json:"files,omitempty"`
}

type restoreContainerRef struct {
	ID      string `json:"id"`
	Session string `json:"session,omitempty"`
	Adapter string `json:"adapter,omitempty"`
}

type restoreAgentRef struct {
	Session   string `json:"session"`
	Agent     string `json:"agent,omitempty"`
	Container string `json:"container,omitempty"`
}

type restoreRefs struct {
	Adapter    string                `json:"adapter,omitempty"`
	Adapters   []string              `json:"adapters,omitempty"`
	Containers []restoreContainerRef `json:"containers,omitempty"`
	Agents     []restoreAgentRef     `json:"agents,omitempty"`
}

type restoreFile struct {
	Schema         string               `json:"schema"`
	Version        int                  `json:"version"`
	ContextID      string               `json:"context_id"`
	Seq            int                  `json:"seq"`
	Size           restoreSize          `json:"size"`
	Workspace      restoreWorkspace     `json:"workspace,omitempty"`
	Worktree       restoreWorkspace     `json:"worktree,omitempty"`
	CurrentBuffer  string               `json:"current_buffer,omitempty"`
	Echo           string               `json:"echo,omitempty"`
	Buffers        []restoreBuffer      `json:"buffers"`
	Views          []restoreView        `json:"views"`
	Layout         restoreLayout        `json:"layout"`
	Ring           []string             `json:"ring,omitempty"`
	AttentionIndex *int                 `json:"attention_index,omitempty"`
	AttentionID    string               `json:"attention_id,omitempty"`
	Domain         restoreDomain        `json:"domain,omitempty"`
	Refs           restoreRefs          `json:"refs,omitempty"`
	WindowPrompts  []restorePromptDraft `json:"window_prompts,omitempty"`
}

type restoreWorkspace struct {
	ID   string `json:"id,omitempty"`
	Kind string `json:"kind,omitempty"`
	Root string `json:"root,omitempty"`
}

// restoreSalvageReport is the bounded, safe diagnostic record for default
// per-view/entry restore salvage. It carries only fixed reason codes, counts,
// allowlisted view kinds, validated view IDs and capped event descriptions; it
// never carries raw buffer text, tokens, secrets or untrusted paths/values.
type restoreSalvageReport struct {
	ViewsSkipped      int            `json:"views_skipped,omitempty"`
	ViewsRepaired     int            `json:"views_repaired,omitempty"`
	LayoutRepairs     int            `json:"layout_repairs,omitempty"`
	RingRefsDropped   int            `json:"ring_refs_dropped,omitempty"`
	DomainRefsDropped int            `json:"domain_refs_dropped,omitempty"`
	Reasons           map[string]int `json:"reasons,omitempty"`
	Events            []string       `json:"events,omitempty"`

	repairedViews map[string]bool `json:"-"`
}

const restoreSalvageMaxEvents = 64

func (r *restoreSalvageReport) empty() bool {
	return r == nil || (r.ViewsSkipped == 0 && r.ViewsRepaired == 0 &&
		r.LayoutRepairs == 0 && r.RingRefsDropped == 0 &&
		r.DomainRefsDropped == 0 && len(r.Reasons) == 0)
}

func (r *restoreSalvageReport) note(action, detail, reason string) {
	if r == nil || reason == "" {
		return
	}
	if r.Reasons == nil {
		r.Reasons = make(map[string]int)
	}
	r.Reasons[reason]++
	if len(r.Events) < restoreSalvageMaxEvents {
		r.Events = append(r.Events, action+" "+detail+" reason="+reason)
	}
}

func restoreSafeViewKind(kind string) string {
	switch kind {
	case viewKindEditable, viewKindExternal, viewKindOutput, viewKindListing,
		viewKindProcesses, viewKindMarkdown, viewKindBuiltin, viewKindCompare:
		return kind
	}
	return "unknown"
}

func restoreSafeViewID(id string) string {
	if _, ok := parseViewIDNum(id); ok {
		return id
	}
	return "invalid-view-id"
}

func (r *restoreSalvageReport) skipView(id, kind, reason string) {
	if r == nil {
		return
	}
	r.ViewsSkipped++
	r.note("skip", "view "+restoreSafeViewID(id)+" kind="+restoreSafeViewKind(kind), reason)
}

func (r *restoreSalvageReport) repairView(id, kind, reason string) {
	if r == nil {
		return
	}
	id = restoreSafeViewID(id)
	if r.repairedViews == nil {
		r.repairedViews = make(map[string]bool)
	}
	if !r.repairedViews[id] {
		r.repairedViews[id] = true
		r.ViewsRepaired++
	}
	r.note("repair", "view "+id+" kind="+restoreSafeViewKind(kind), reason)
}

func (r *restoreSalvageReport) repairLayout(reason string) {
	if r == nil {
		return
	}
	r.LayoutRepairs++
	r.note("repair", "layout", reason)
}

func (r *restoreSalvageReport) dropRing(reason string) {
	if r == nil {
		return
	}
	r.RingRefsDropped++
	r.note("drop", "ring", reason)
}

func (r *restoreSalvageReport) dropDomain(reason string) {
	if r == nil {
		return
	}
	r.DomainRefsDropped++
	r.note("drop", "domain", reason)
}

func (r restoreSalvageReport) summaryLine() string {
	reasons := make([]string, 0, len(r.Reasons))
	for reason := range r.Reasons {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	reasonParts := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		reasonParts = append(reasonParts, fmt.Sprintf("%s:%d", reason, r.Reasons[reason]))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "trich-slice: restore: salvaged views_skipped=%d views_repaired=%d layout_repairs=%d ring_refs_dropped=%d domain_refs_dropped=%d",
		r.ViewsSkipped, r.ViewsRepaired, r.LayoutRepairs, r.RingRefsDropped, r.DomainRefsDropped)
	if len(reasonParts) > 0 {
		fmt.Fprintf(&b, " reasons=%s", strings.Join(reasonParts, ","))
	}
	if len(r.Events) > 0 {
		fmt.Fprintf(&b, " events=%s", strings.Join(r.Events, "; "))
	}
	return b.String()
}

func (s *contextService) logRestoreSalvage(out io.Writer) {
	if s == nil || out == nil || s.restoreSalvage.empty() {
		return
	}
	fmt.Fprintln(out, s.restoreSalvage.summaryLine())
}

/* ------------------------------------------------------------------------- */
/* Save                                                                       */

// restoreBufferCanonicalPath returns the workspace-relative path that resolves
// to b.AbsPath when that differs from how b.Name resolves under WorkRoot.
// Keeping this additive restore field lets a short display name survive a
// restore round trip without losing the buffer's real file identity, while
// still persisting only relative paths. It returns "" when b.Name already
// resolves to b.AbsPath (the common case) or when no safe relative path exists.
func restoreBufferCanonicalPath(core *SliceCore, b *Buffer) string {
	if core == nil || b == nil || b.AbsPath == "" || core.WorkRoot == "" {
		return ""
	}
	abs := filepath.Clean(filepath.FromSlash(b.AbsPath))
	if !filepath.IsAbs(abs) {
		return ""
	}
	rootAbs, err := filepath.Abs(filepath.FromSlash(core.WorkRoot))
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil {
		return ""
	}
	rel = filepath.ToSlash(filepath.Clean(rel))
	if rel == "" || rel == "." || !pathAttemptOK(rel) ||
		isEphemeralAliasPath(rel) || len(rel) > 4096 {
		return ""
	}
	name := b.Name
	if name == "" || !pathAttemptOK(name) || isEphemeralAliasPath(name) {
		return rel
	}
	resolved := ""
	if filepath.IsAbs(filepath.FromSlash(name)) {
		resolved = filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))
	} else {
		resolved = filepath.ToSlash(filepath.Clean(filepath.FromSlash(resolveWorkPath(core.WorkRoot, name))))
	}
	if resolved == filepath.ToSlash(abs) {
		return ""
	}
	return rel
}

func (s *contextService) buildRestoreFile() restoreFile {
	rf := restoreFile{
		Schema:    restoreSchemaName,
		Version:   restoreSchemaVersion,
		ContextID: s.contextID,
		Seq:       s.seq,
		Size:      restoreSize{Cols: s.core.Cols, Rows: s.core.Rows},
		Workspace: restoreWorkspace{ID: s.workspaceID, Kind: "workspace", Root: "."},
		Worktree:  restoreWorkspace{ID: s.worktreeID, Kind: "worktree", Root: "."},
		Echo:      s.core.Echo,
		Buffers:   []restoreBuffer{},
		Views:     []restoreView{},
	}
	if b := curBuf(s.core); b != nil && isEphemeralAliasPath(b.Name) == false {
		rf.CurrentBuffer = b.Name
	}
	for _, b := range s.core.Buffers {
		if b.Transient {
			// Transient scratch views (for example Code message JSON inspection)
			// are never persisted; their text may contain raw transcript data.
			continue
		}
		if isEphemeralAliasPath(b.Name) {
			// The bounded @samples/@home aliases are ephemeral host-opened
			// state; never persist alias buffers/content or paths in restore.
			continue
		}
		text := b.text()
		rb := restoreBuffer{
			Name:     b.Name,
			Path:     restoreBufferCanonicalPath(s.core, b),
			Point:    b.Point,
			Modified: b.Modified,
			Text:     &text,
		}
		if b.HasMark {
			m := b.Mark
			rb.Mark = &m
		}
		rf.Buffers = append(rf.Buffers, rb)
	}
	if s.vm != nil {
		refs := restoreRefs{}
		manifestMode := s.adapters != nil && s.adapters.manifest
		refsAdapters := map[string]bool{}
		dynamicMode := false
		outputTitles := map[string]string{}
		skippedAliasViews := map[string]bool{}
		for _, rec := range s.vm.views {
			rv := restoreView{
				ID:      rec.ID,
				Kind:    rec.Kind,
				Surface: rec.Surface,
				Title:   rec.Title,
			}
			attempt := s.viewCurrentDirAttempt(rec)
			if rec.Kind != viewKindEditable && rec.Kind != viewKindMarkdown &&
				rec.Kind != viewKindCompare &&
				attempt != "" && attempt != "." && !isEphemeralAliasPath(attempt) && pathAttemptOK(attempt) {
				rv.CurrentDir = attempt
			}
			switch rec.Kind {
			case viewKindEditable:
				modified := false
				var ebuf *Buffer
				for _, b := range s.core.Buffers {
					if b.ID == rec.BufferID {
						ebuf = b
						rv.Title = b.Name
						rv.Buffer = b.Name
						modified = b.Modified
						break
					}
				}
				if ebuf != nil && ebuf.Transient {
					skippedAliasViews[rec.ID] = true
					continue
				}
				if ebuf != nil && (ebuf.Name == "" || strings.HasPrefix(ebuf.Name, "*")) {
					attempt := s.viewCurrentDirAttempt(rec)
					if attempt != "." && !isEphemeralAliasPath(attempt) && pathAttemptOK(attempt) {
						rv.CurrentDir = attempt
					}
				}
				if isEphemeralAliasPath(rv.Title) || isEphemeralAliasPath(rv.Buffer) {
					skippedAliasViews[rec.ID] = true
					continue
				}
				rf.Domain.Files = append(rf.Domain.Files, domainFile{
					Path: rv.Title, View: rec.ID, Modified: modified, Editable: true,
				})
			case viewKindExternal:
				ext := rec.External
				if ext == nil {
					continue
				}
				dynamic := ext.BufferID != ""
				adapterID := s.adapterRefForExt(ext)
				if dynamic {
					dynamicMode = true
					if adapterID == "" {
						adapterID = dynamicAdapterID(ext.BufferID)
					}
				}
				ref := adapterID
				if manifestMode == false {
					ref = ext.Adapter
					if ref == "" {
						if e := s.adapterEntryForID(adapterID); e != nil {
							ref = e.displayName()
						}
					}
					if ref == "" {
						ref = s.vm.adapterName
					}
					if ref == "" {
						ref = "opencode"
					}
				} else if ref == "" {
					ref = ext.Adapter
					if ref == "" {
						ref = "opencode"
					}
				}
				containerRef := ref + ":" + ext.SessionID
				if dynamic {
					containerRef = ext.ContainerRef
					if containerRef == "" {
						containerRef = "buffer:" + ext.BufferID
					}
				}
				re := &restoreExternal{
					Adapter:         ref,
					SessionID:       ext.SessionID,
					ParentSessionID: ext.ParentSessionID,
					Lane:            ext.Lane,
					LaneKind:        ext.LaneKind,
					Title:           ext.Title,
					Agent:           ext.Agent,
					Model:           ext.Model,
					Provider:        ext.Provider,
					Variant:         ext.Variant,
					Thinking:        ext.Thinking,
					SubagentsFilter: ext.SubagentsFilter,
					Status:          ext.Status,
					LastTurn:        ext.LastTurn,
					ContainerRef:    containerRef,
					Permissions:     []restorePermission{},
					Questions:       []restoreQuestion{},
				}
				if dynamic {
					re.BufferID = ext.BufferID
					workRel := ext.bufferWork
					mountRefs := ext.mountRefs
					if e := s.containerEntry(ext.BufferID); e != nil {
						if workRel == "" {
							workRel = e.WorkRel
						}
						if len(mountRefs) == 0 {
							mountRefs = e.MountRefs
						}
					}
					if workRel == "" {
						workRel = "."
					}
					re.BufferWork = workRel
					if len(mountRefs) > 0 {
						re.MountRefs = append([]string(nil), mountRefs...)
					}
				}
				if manifestMode || dynamic {
					re.AdapterID = adapterID
				}
				for _, p := range ext.Permissions {
					re.Permissions = append(re.Permissions, restorePermission{
						ID: p.ID, Action: p.Action,
						Resources: sanitizeRestoreStringList(p.Resources),
						Save:      sanitizeRestoreStringList(p.Save),
						CallID:    p.CallID,
						Metadata:  sanitizeRestoreMetadata(p.Metadata),
					})
				}
				for _, q := range ext.Questions {
					re.Questions = append(re.Questions, restoreQuestion{
						ID: q.ID, Title: q.Title, Session: q.Session,
						Fields: copyRestoreQuestionFields(q.Fields),
					})
				}
				pr := ext.Prompt
				re.Prompt = &restorePrompt{
					Active: pr.Active, Last: pr.Last, LastID: pr.LastID,
					Queued:  copyRestoreQueuedPrompts(pr.Queued),
					Blocked: pr.Blocked,
				}
				if ext.awaitingUser &&
					(ext.awaitingKind == "ready" || ext.awaitingKind == "tool-error") &&
					ext.awaitingRowID != "" &&
					validRestoreRowID(ext.awaitingRowID) &&
					(ext.awaitingPartID == "" ||
						validRestoreRowID(ext.awaitingPartID)) &&
					(ext.awaitingKind != "tool-error" ||
						ext.awaitingPartID != "") {
					re.Awaiting = ext.awaitingKind
					re.AwaitingRowID = ext.awaitingRowID
					re.AwaitingPart = ext.awaitingPartID
				}
				if ext.rowExplicit {
					s.syncExternalWrapWidthsForRec(rec)
					rows, _ := buildExternalRows(ext)
					if idx, ok := ext.rowSelectionIndex(rows); ok {
						row := idx
						rowID := rows[idx].ID
						re.Row = &row
						re.RowID = rowID
						re.Items = []string{rowID}
					}
				}
				rv.External = re
				// Domain/ref objects are identifiers only: no URLs, tokens,
				// credentials, or environment values.
				sr := restoreSessionRef{
					ID: ext.SessionID, ParentID: ext.ParentSessionID,
					Lane: ext.Lane, LaneKind: ext.LaneKind, Agent: ext.Agent,
					Model: ext.Model, Provider: ext.Provider, Variant: ext.Variant,
					Title: ext.Title, Status: ext.Status, View: rec.ID,
					ContainerRef: containerRef,
				}
				if manifestMode || dynamic {
					sr.AdapterID = adapterID
				}
				if dynamic {
					sr.BufferID = ext.BufferID
				}
				rf.Domain.Sessions = append(rf.Domain.Sessions, sr)
				if manifestMode == false && dynamic == false {
					refs.Adapter = ref
				}
				if dynamic {
					refsAdapters[adapterID] = true
				} else {
					refsAdapters[ref] = true
				}
				refContainerAdapter := ref
				if dynamic {
					refContainerAdapter = adapterID
				}
				refs.Containers = append(refs.Containers, restoreContainerRef{
					ID: containerRef, Session: ext.SessionID, Adapter: refContainerAdapter,
				})
				refs.Agents = append(refs.Agents, restoreAgentRef{
					Session: ext.SessionID, Agent: ext.Agent, Container: containerRef,
				})
			case viewKindOutput:
				// Shell/compile output is transient: restore keeps only the
				// view identity/surface/layout with a generic title, never
				// command, output, environment, or capability tokens.
				// Restored views are read-only cleared output views that
				// cannot rerun. Interactive Shell identity is a safe boolean
				// marker only (no command/output/history).
				rv.Surface = rec.Surface
				rv.Title = restoredShellTitle(rec.Surface)
				if rec.Output != nil && rec.Output.Interactive {
					rv.Interactive = true
				}
				outputTitles[rec.ID] = rv.Title
			case viewKindListing:
				if rec.Dir != nil {
					d := rec.Dir
					if isEphemeralAliasPath(d.Path) {
						skippedAliasViews[rec.ID] = true
						continue
					}
					filter, ferr := normalizeRestoreFilter(d.Filter)
					if ferr != nil {
						filter = ""
					}
					rv.Listing = &restoreListing{
						Path: d.Path, Cursor: d.Cursor, Sort: d.Sort,
						Filter:      filter,
						ShowHidden:  d.ShowHidden,
						ShowBackups: d.ShowBackups,
						Marks:       normalizeRestoreMarksCopy(d.Marks),
						History:     append([]string(nil), d.History...),
						Revision:    d.Revision, WorktreeID: d.WorktreeID,
					}
				}
			case viewKindProcesses:
				key := "cpu_pct"
				dir := "desc"
				filter := ""
				cursor := 0
				selectedID := ""
				if st := rec.Processes; st != nil {
					if validProcessesSortKey(st.SortKey) {
						key = st.SortKey
					}
					dir = st.SortDir
					if dir != "asc" && dir != "desc" {
						dir = defaultProcessesDirection(key)
					}
					if validateProcessesFilterValue(st.Filter) {
						filter = st.Filter
					}
					cursor = st.Cursor
					if cursor < 0 {
						cursor = 0
					}
					if len(st.SelectedID) > 0 {
						selectedID = st.SelectedID
					}
				}
				k := key
				d := dir
				rv.Processes = &restoreProcesses{
					Sort:       &restoreProcessSort{Key: &k, Direction: &d},
					Filter:     filter,
					Cursor:     cursor,
					SelectedID: selectedID,
				}
			case viewKindMarkdown:
				if rec.Markdown != nil {
					path := rec.Markdown.SourcePath
					if isEphemeralAliasPath(path) || !s.restoreFilePathValid(path, 4096) {
						skippedAliasViews[rec.ID] = true
						continue
					}
					rv.Surface = viewKindMarkdown
					rv.Markdown = &restoreMarkdown{SourcePath: path}
				}
			case viewKindCompare:
				if rec.Compare == nil {
					continue
				}
				aName := ""
				bName := ""
				for _, b := range s.core.Buffers {
					if b == nil {
						continue
					}
					if b.ID == rec.Compare.ABufferID {
						aName = b.Name
					}
					if b.ID == rec.Compare.BBufferID {
						bName = b.Name
					}
				}
				if aName == "" || bName == "" ||
					isEphemeralAliasPath(aName) || isEphemeralAliasPath(bName) {
					continue
				}
				rv.Surface = viewKindCompare
				rv.Compare = &restoreCompare{A: aName, B: bName}
			case viewKindBuiltin:
				spec, ok := normalizeBuiltinSurface(rec.Surface)
				if rec.Builtin != nil {
					if s2, ok2 := normalizeBuiltinSurface(rec.Builtin.Surface); ok2 {
						spec, ok = s2, true
					}
				}
				if !ok {
					continue
				}
				rv.Kind = viewKindBuiltin
				rv.Surface = spec.Surface
				rv.Title = spec.Title
				rb := &restoreBuiltin{
					Surface:       spec.Surface,
					Mode:          builtinModeReadOnly,
					RestorePolicy: spec.RestorePolicy,
				}
				if spec.ByDir && rec.Builtin != nil &&
					restorePathAttemptOK(rec.Builtin.Dir) {
					rb.Dir = rec.Builtin.Dir
				}
				if spec.Surface == builtinSurfaceCodeNew && rec.Builtin != nil {
					if validCodeNewDraft(rec.Builtin.Draft) && rec.Builtin.Draft != "" {
						rb.Draft = rec.Builtin.Draft
					}
					if rec.Builtin.DraftCursor > 0 && rec.Builtin.DraftCursor <= codeNewDraftMaxBytes {
						rb.DraftCursor = rec.Builtin.DraftCursor
					}
					if rec.Builtin.MountsSet {
						rb.MountsSet = true
						for _, m := range rec.Builtin.Mounts {
							if len(rb.Mounts) >= codeNewMountMax {
								break
							}
							if validCodeNewMountPath(m) {
								rb.Mounts = append(rb.Mounts, m)
							}
						}
					}
					if validCodeNewFocus(rec.Builtin.Focus) && rec.Builtin.Focus != "" {
						rb.Focus = rec.Builtin.Focus
					}
					if rec.Builtin.MountCursor > 0 && rec.Builtin.MountCursor <= builtinMaxScroll {
						rb.MountCursor = rec.Builtin.MountCursor
					}
					if rec.Builtin.MountScroll > 0 && rec.Builtin.MountScroll <= builtinMaxScroll {
						rb.MountScroll = rec.Builtin.MountScroll
					}
					rb.InitialPrompt = rec.Builtin.InitialPrompt
					if validCodeNewAgent(rec.Builtin.Agent) {
						rb.Agent = rec.Builtin.Agent
					}
					if validCodeNewThinking(rec.Builtin.Thinking) && rec.Builtin.Thinking != "" {
						rb.Thinking = rec.Builtin.Thinking
					}
					if validCodeNewModelField(rec.Builtin.Provider, 128) && rec.Builtin.Provider != "" {
						rb.Provider = rec.Builtin.Provider
					}
					if validCodeNewModelField(rec.Builtin.Model, 128) && rec.Builtin.Model != "" {
						rb.Model = rec.Builtin.Model
					}
					if validCodeNewModelField(rec.Builtin.Variant, 64) && rec.Builtin.Variant != "" {
						rb.Variant = rec.Builtin.Variant
					}
				}
				rv.Builtin = rb
			}
			rf.Views = append(rf.Views, rv)
		}
		if (manifestMode || dynamicMode) && len(refsAdapters) > 0 {
			refs.Adapters = sortedStringKeys(refsAdapters)
			if manifestMode {
				if e := s.adapters.primaryEntry(); e != nil {
					refs.Adapter = e.ID
				}
			} else if refs.Adapter == "" || refsAdapters[refs.Adapter] == false {
				primaryID := s.primaryAdapterID()
				if refsAdapters[primaryID] {
					refs.Adapter = primaryID
				} else {
					refs.Adapter = refs.Adapters[0]
				}
			}
		}
		if len(refs.Containers) > 0 || len(refs.Agents) > 0 || refs.Adapter != "" || len(refs.Adapters) > 0 {
			rf.Refs = refs
		}
		layout, _, _ := s.vm.buildLayout(s.core)
		s.vm.syncActiveTab()
		if len(s.vm.tabs) == 0 {
			s.vm.installImplicitTab()
		}
		root := restoreNodeFromLayout(layout.Root)
		var replaceOutputTitles func(n *restoreLayoutNode)
		replaceOutputTitles = func(n *restoreLayoutNode) {
			if n == nil {
				return
			}
			for i := range n.Tabs {
				if title, ok := outputTitles[n.Tabs[i].View]; ok {
					n.Tabs[i].Title = title
				}
			}
			for _, c := range n.Children {
				replaceOutputTitles(c)
			}
		}
		replaceOutputTitles(root)
		areaTabs := make([]restoreAreaTab, 0, 1)
		activeTabID := implicitTabID
		idx0 := 0
		var activeTabIdx = &idx0
		tabRect := viewRect{X: 0, Y: 0, Cols: 80, Rows: 23}
		if layout.Root != nil {
			tabRect = layout.Root.Rect
		}
		// Always emit exactly one implicit area layout record at index 0 for
		// canonical restore compatibility; no user-visible tabs/multi-tab.
		t := s.vm.tabs[0]
		if t == nil {
			t = s.vm.installImplicitTab()
		}
		tabNode := restoreNodeFromLayout(s.vm.buildLayoutTree(s.core, s.vm.root, tabRect, nil, nil))
		if tabNode != nil {
			replaceOutputTitles(tabNode)
			prim := areaTabPrimaryView(&areaTab{ID: implicitTabID, Root: s.vm.root, ActivePane: s.vm.activePane, Focus: s.vm.focus})
			entry := restoreAreaTab{ID: implicitTabID, View: prim, ActivePane: s.vm.activePane, Focus: s.vm.focus, Root: tabNode}
			if rec := s.vm.byID[prim]; rec != nil {
				entry.Title = rec.Title
				entry.Kind = rec.Kind
			}
			if title, ok := outputTitles[prim]; ok {
				entry.Title = title
			}
			areaTabs = append(areaTabs, entry)
		}
		restoreLayoutValue := restoreLayout{
			ActivePane:     layout.ActivePane,
			Focus:          layout.Focus,
			Root:           root,
			Tabs:           areaTabs,
			ActiveTab:      activeTabID,
			ActiveTabIndex: activeTabIdx,
			TabBarHidden:   true,
		}
		if len(skippedAliasViews) > 0 {
			filterRestoreLayoutAll(&restoreLayoutValue, skippedAliasViews)
			if len(rf.Domain.Files) > 0 {
				files := make([]domainFile, 0, len(rf.Domain.Files))
				for _, fr := range rf.Domain.Files {
					if fr.View != "" && skippedAliasViews[fr.View] {
						continue
					}
					files = append(files, fr)
				}
				rf.Domain.Files = files
			}
		}
		rf.Layout = restoreLayoutValue
		// Shared MRU ring order is additive restore state (view IDs only); older
		// restore files without it rebuild deterministically on load.
		rf.Ring = s.vm.ringSnapshot()
		if len(skippedAliasViews) > 0 {
			ring := make([]string, 0, len(rf.Ring))
			for _, id := range rf.Ring {
				if skippedAliasViews[id] == false {
					ring = append(ring, id)
				}
			}
			rf.Ring = ring
		}
		rf.Domain.Context = domainContext{
			ID: s.contextID, Workspace: s.workspaceID, Worktree: s.worktreeID,
		}
		rf.Domain.Workspace = domainWorkspace{ID: s.workspaceID, Kind: "workspace", Root: "."}
		rf.Domain.Worktree = domainWorkspace{ID: s.worktreeID, Kind: "worktree", Root: "."}
		if s.vm.attentionIndex >= 0 || s.vm.attentionID != "" {
			if s.vm.attentionIndex >= 0 {
				idx := s.vm.attentionIndex
				rf.AttentionIndex = &idx
			}
			rf.AttentionID = s.vm.attentionID
		}
	}
	if len(s.windowPrompts) > 0 && s.vm != nil {
		keys := make([]string, 0, len(s.windowPrompts))
		for id := range s.windowPrompts {
			if s.vm.byID[id] != nil {
				keys = append(keys, id)
			}
		}
		sort.Strings(keys)
		for _, id := range keys {
			d := s.windowPrompts[id]
			if !validRestorePromptDraft(d) || s.vm.byID[d.View] == nil {
				continue
			}
			// Transcript-search queries are transient and never persisted in
			// restore files (same no-query-content rule as service logs/errors).
			if d.Kind == "code-sessions-search" {
				continue
			}
			rf.WindowPrompts = append(rf.WindowPrompts, d)
		}
	}

	return rf
}

func restoreNodeFromLayout(n *layoutNodeView) *restoreLayoutNode {
	if n == nil {
		return nil
	}
	rn := &restoreLayoutNode{
		Kind:         n.Kind,
		ID:           n.ID,
		Orientation:  n.Orientation,
		View:         n.View,
		HistoryIndex: n.HistoryIndex,
	}
	rect := n.Rect
	rn.Rect = &rect
	if n.Scroll != nil {
		sc := *n.Scroll
		rn.Scroll = &sc
	}
	if n.Ratio != nil {
		r := *n.Ratio
		rn.Ratio = &r
	}
	rn.History = append([]string(nil), n.History...)
	for _, c := range n.Children {
		rn.Children = append(rn.Children, restoreNodeFromLayout(c))
	}
	return rn
}

func validateRestoreBufferNames(rf restoreFile) error {
	seen := make(map[string]bool, len(rf.Buffers))
	for _, rb := range rf.Buffers {
		if rb.Name == "" {
			return fmt.Errorf("restore buffer name is empty")
		}
		if seen[rb.Name] {
			return fmt.Errorf("duplicate restore buffer: %s", TruncBytes(rb.Name, 120))
		}
		seen[rb.Name] = true
	}
	return nil
}

func encodeRestoreFile(rf restoreFile) ([]byte, error) {
	if err := validateRestoreBufferNames(rf); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeRestoreFileAtomic(path string, data []byte) error {
	if path == "" {
		return fmt.Errorf("empty restore file path")
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() || !fi.Mode().IsRegular() {
			return fmt.Errorf("restore file path is not a regular file: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".trich-restore-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	return nil
}

func (s *contextService) handleRestoreSave(req *JsonVal, id any, audit *auditMeta) {
	if s.restorePath == "" {
		s.respondError(id, "restore_unconfigured",
			"restore-save needs the service started with --restore-file PATH", audit, nil)
		return
	}
	// Restore-save is an explicit persistence boundary: flush any coalesced
	// catalog/scan updates synchronously so the saved snapshot and catalog
	// agree on disk.
	_ = s.flushSessionCatalog()
	rf := s.buildRestoreFile()
	data, err := encodeRestoreFile(rf)
	if err != nil {
		s.respondError(id, "restore_write_failed", err.Error(), audit, nil)
		return
	}
	if len(data) > restoreMaxBytes {
		s.respondError(id, "restore_write_failed",
			fmt.Sprintf("restore file is too large (%d bytes, max %d)", len(data), restoreMaxBytes), audit, nil)
		return
	}
	if err := writeRestoreFileAtomic(s.restorePath, data); err != nil {
		s.respondError(id, "restore_write_failed", err.Error(), audit, nil)
		return
	}
	fields := map[string]any{
		"ok":           true,
		"restore_file": s.restorePath,
		"schema":       restoreSchemaName,
		"version":      restoreSchemaVersion,
		"context_id":   s.contextID,
		"bytes":        len(data),
		"buffers":      len(rf.Buffers),
		"views":        len(rf.Views),
	}
	if s.vm != nil {
		fields["focus"] = s.vm.focus
	}
	s.respond(id, fields, audit)
}

/* ------------------------------------------------------------------------- */
/* Load / validation                                                          */

func validRestoreIdentifier(v string) bool {
	if v == "" || len(v) > 256 {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validRestoreText(v string, max int) bool {
	if len(v) > max {
		return false
	}
	for _, r := range v {
		if r == 0 {
			return false
		}
	}
	return true
}

func validRestoreControlFree(v string, max int) bool {
	if len(v) > max {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validRestoreAttentionID(v string) bool {
	if !validRestoreControlFree(v, 512) {
		return false
	}
	if strings.Contains(v, "://") {
		return false
	}
	return true
}

// validRestoreRowID bounds a restorable external row identifier and rejects
// control, URL/secret-like, and path-escape-like values without echoing them.
func validRestoreRowID(v string) bool {
	if v == "" || !validRestoreControlFree(v, 256) {
		return false
	}
	lower := strings.ToLower(v)
	if strings.Contains(lower, "://") || strings.Contains(lower, "bearer ") ||
		strings.Contains(lower, "token=") || strings.Contains(lower, "secret=") ||
		strings.Contains(lower, "password=") {
		return false
	}
	if strings.HasPrefix(v, "/") || strings.ContainsAny(v, "/\\") ||
		strings.Contains(v, "..") {
		return false
	}
	return true
}

// copyRestoreQuestionFields preserves the distinction between nil and an
// empty slice so question fields serialise and restore as [] rather than null.
func copyRestoreQuestionFields(in []externalQuestionField) []externalQuestionField {
	out := make([]externalQuestionField, len(in))
	for i, f := range in {
		out[i] = f
		if f.Options != nil {
			opts := make([]externalQuestionOption, len(f.Options))
			copy(opts, f.Options)
			out[i].Options = opts
		}
	}
	return out
}

func copyRestoreQueuedPrompts(in []externalQueuedPrompt) []externalQueuedPrompt {
	out := make([]externalQueuedPrompt, len(in))
	copy(out, in)
	return out
}

// normalizeRestoreFilter applies the same policy as the live dir filter op:
// reject control/NUL characters and bound the value to 256 bytes on a UTF-8
// boundary.
func normalizeRestoreFilter(raw string) (string, error) {
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("invalid filter")
		}
	}
	if len(raw) <= 256 {
		return raw, nil
	}
	cut := 0
	for i, r := range raw {
		size := len(string(r))
		if cut+size > 256 {
			return raw[:i], nil
		}
		cut += size
	}
	return raw, nil
}

func normalizeRestoreMarksCopy(marks []string) []string {
	out := make([]string, len(marks))
	copy(out, marks)
	sort.Strings(out)
	if len(out) > 1 {
		uniq := out[:1]
		for _, m := range out[1:] {
			if uniq[len(uniq)-1] != m {
				uniq = append(uniq, m)
			}
		}
		out = uniq
	}
	return out
}

func restoreMetadataKeySafe(k string) bool {
	if k == "" || len(k) > 64 || !validRestoreControlFree(k, 64) {
		return false
	}
	norm := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(k))
	if norm == "callid" || norm == "sessionid" {
		return false
	}
	for _, bad := range []string{
		"token", "secret", "password", "passwd", "auth", "cookie",
		"credential", "bearer", "private", "apikey", "accesskey",
		"url", "uri", "href",
	} {
		if strings.Contains(norm, bad) {
			return false
		}
	}
	return true
}

var restoreMetaAbsPathRe = regexp.MustCompile(`(^|[\s'"([{=:,])(/[A-Za-z0-9._~@%+-]+(?:/[A-Za-z0-9._~@%+-]+)*)`)

func restoreMetadataStringSafe(v string) bool {
	if !validRestoreText(v, 256) {
		return false
	}
	lower := strings.ToLower(v)
	if strings.Contains(lower, "://") || strings.Contains(lower, "bearer ") ||
		strings.Contains(lower, "token=") || strings.Contains(lower, "secret=") ||
		strings.Contains(lower, "password=") {
		return false
	}
	if strings.HasPrefix(v, "/") || strings.HasPrefix(v, "\\") ||
		strings.HasPrefix(v, "~/") || v == ".." ||
		strings.HasPrefix(v, "../") || strings.Contains(v, "/../") ||
		strings.HasSuffix(v, "/..") {
		return false
	}
	if restoreMetaAbsPathRe.MatchString(v) {
		return false
	}
	return true
}

func sanitizeRestoreMetadataValue(v any, depth int) (any, bool) {
	if depth > 4 {
		return nil, false
	}
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any)
		for _, k := range keys {
			if len(out) >= 32 {
				break
			}
			if !restoreMetadataKeySafe(k) {
				continue
			}
			if sv, ok := sanitizeRestoreMetadataValue(t[k], depth+1); ok {
				out[k] = sv
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case map[string]string:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any)
		for _, k := range keys {
			if len(out) >= 32 {
				break
			}
			if !restoreMetadataKeySafe(k) {
				continue
			}
			if sv, ok := sanitizeRestoreMetadataValue(t[k], depth+1); ok {
				out[k] = sv
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case []any:
		out := make([]any, 0, len(t))
		for _, it := range t {
			if len(out) >= 32 {
				break
			}
			if sv, ok := sanitizeRestoreMetadataValue(it, depth+1); ok {
				out = append(out, sv)
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case []string:
		out := make([]any, 0, len(t))
		for _, it := range t {
			if len(out) >= 32 {
				break
			}
			if sv, ok := sanitizeRestoreMetadataValue(it, depth+1); ok {
				out = append(out, sv)
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case string:
		if !restoreMetadataStringSafe(t) {
			return nil, false
		}
		return t, true
	case bool:
		return t, true
	case float64:
		if t != t || t-t != 0 {
			return nil, false
		}
		return t, true
	case int:
		return t, true
	case int64:
		return t, true
	default:
		return nil, false
	}
}

// sanitizeRestoreMetadata prunes permission metadata to a bounded, deterministic
// object without credentials/URLs and without duplicating call_id as callID.
// Empty/sanitised-away metadata becomes nil so `omitempty` omits it.
func sanitizeRestoreMetadata(v any) any {
	if v == nil {
		return nil
	}
	clean, ok := sanitizeRestoreMetadataValue(v, 0)
	if !ok {
		return nil
	}
	m, isMap := clean.(map[string]any)
	if !isMap || len(m) == 0 {
		return nil
	}
	data, err := json.Marshal(m)
	if err != nil || len(data) > 4096 {
		return nil
	}
	return m
}

// sanitizeRestoreStringList applies the same bounded string policy as metadata
// to permission resources/save lists: rejects URLs, secrets, absolute or
// escaping paths, control characters, and caps the list size.
func sanitizeRestoreStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, v := range in {
		if len(out) >= 32 {
			break
		}
		if v == "" || seen[v] || !restoreMetadataStringSafe(v) {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// restoreConfinePath rejects restore paths (buffers, listings, histories,
// marks, domain files) whose existing path components resolve through a symlink
// outside the workspace. Missing trailing components are allowed; subsequent
// operations fail normally without following anything outside.
func restoreConfinePath(workRoot, rel string) error {
	if rel == "" || servicePathHasControl(rel) || strings.ContainsRune(rel, 0) ||
		isEphemeralAliasPath(rel) {
		return fmt.Errorf("invalid restore path")
	}
	if !relPathOK(rel) || !sliceSafeRelPath(rel) {
		return fmt.Errorf("restore path escapes workspace")
	}
	base := workRoot
	if base == "" {
		base = "."
	}
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		baseAbs = filepath.Clean(base)
	}
	rootReal := filepath.Clean(baseAbs)
	if resolved, rerr := filepath.EvalSymlinks(baseAbs); rerr == nil {
		rootReal = filepath.Clean(resolved)
	}
	cleanRel := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if cleanRel == "." {
		return nil
	}
	cur := baseAbs
	for _, seg := range strings.Split(cleanRel, "/") {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		fi, lerr := os.Lstat(cur)
		if lerr != nil {
			if os.IsNotExist(lerr) {
				return nil
			}
			return fmt.Errorf("cannot inspect restore path")
		}
		resolved, rerr := filepath.EvalSymlinks(cur)
		if rerr != nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				link, lerr := os.Readlink(cur)
				if lerr != nil {
					return fmt.Errorf("cannot resolve restore path")
				}
				var target string
				if filepath.IsAbs(link) {
					target = link
				} else {
					target = filepath.Join(filepath.Dir(cur), link)
				}
				if !pathInsideRoot(rootReal, filepath.Clean(target)) {
					return fmt.Errorf("restore path escapes workspace")
				}
				return nil
			}
			return fmt.Errorf("cannot resolve restore path")
		}
		if !pathInsideRoot(rootReal, resolved) {
			return fmt.Errorf("restore path escapes workspace")
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			cur = resolved
		}
	}
	return nil
}

func validRestorePathValue(v string, max int) bool {
	if v == "" || len(v) > max || servicePathHasControl(v) ||
		strings.ContainsRune(v, 0) {
		return false
	}
	return relPathOK(v) && sliceSafeRelPath(v) && isEphemeralAliasPath(v) == false
}

// normalizeRestoreListingPath applies the same profile-aware normalization as
// live Dir navigation. Restore files never persist profile config values; when
// the runtime profile config is active its roots permit leading-.. paths that
// still resolve inside a configured place/root, otherwise paths stay strictly
// workspace-relative.
func (s *contextService) normalizeRestoreListingPath(raw string) (string, error) {
	if isEphemeralAliasPath(raw) {
		return "", fmt.Errorf("invalid restore listing path")
	}
	if s.profileRootsActive() {
		return normalizeDirPathWithParent(raw)
	}
	return normalizeDirPath(raw)
}

// restoreListingPathConfined verifies a normalized listing path, history entry
// or mark remains confined: to the workspace when no profile roots are active,
// or to the active runtime profile roots when they are. The restore file itself
// only carries relative paths and never persists profile config paths/options.
func (s *contextService) restoreListingPathConfined(norm string) error {
	if norm == "" || len(norm) > 4096 || servicePathHasControl(norm) {
		return fmt.Errorf("invalid restore listing path")
	}
	if !restorePathAttemptOK(norm) {
		return fmt.Errorf("invalid restore listing path")
	}
	return nil
}

func (s *contextService) validateRestoreListingMark(raw string) (string, error) {
	if raw == "" || len(raw) > 4096 || servicePathHasControl(raw) || !restorePathAttemptOK(raw) {
		return "", fmt.Errorf("invalid restore listing mark")
	}
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") {
		return filepath.ToSlash(filepath.Clean(raw)), nil
	}
	if s.profileRootsActive() {
		if !validRestoreControlFree(raw, 4096) {
			return "", fmt.Errorf("invalid restore listing mark")
		}
		norm, err := normalizeDirPathWithParent(raw)
		if err != nil || norm == "." {
			return "", fmt.Errorf("invalid restore listing mark")
		}
		if cerr := s.restoreListingPathConfined(norm); cerr != nil {
			return "", fmt.Errorf("invalid restore listing mark")
		}
		return norm, nil
	}
	norm, err := validateDirChildPath(raw)
	if err != nil || norm == "." {
		return "", fmt.Errorf("invalid restore listing mark")
	}
	if cerr := restoreConfinePath(s.core.WorkRoot, norm); cerr != nil {
		return "", fmt.Errorf("invalid restore listing mark")
	}
	return norm, nil
}

// restoreFilePathValid validates restore buffer/domain paths. When runtime
// profile roots are active, work-root-relative safe paths with leading `..`
// segments that resolve inside an active root are accepted (SYMBOLS.md §4.2);
// otherwise paths stay strictly workspace-relative.
func restorePathAttemptOK(v string) bool {
	if v == "" || !pathAttemptOK(v) || isEphemeralAliasPath(v) {
		return false
	}
	if filepath.IsAbs(v) || strings.HasPrefix(v, "/") {
		return true
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(v)))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// restoreBufferPathValid accepts editable-buffer path attempts under the
// per-buffer cwd model (todo 106): relative paths with leading `..` segments
// are valid path attempts opened from a Dir/current-dir buffer (075 semantics),
// so restore must round-trip them instead of rejecting the whole file.
func (s *contextService) restoreBufferPathValid(v string, max int) bool {
	if v == "" || len(v) > max || !validRestoreControlFree(v, max) ||
		strings.ContainsRune(v, 0) || isEphemeralAliasPath(v) {
		return false
	}
	return pathAttemptOK(v)
}

func (s *contextService) restoreFilePathValid(v string, max int) bool {
	if v == "" || len(v) > max || !validRestoreControlFree(v, max) ||
		strings.ContainsRune(v, 0) {
		return false
	}
	return restorePathAttemptOK(v)
}

// validateRestoreLayoutBounds iteratively bounds the decoded layout tree
// before any recursive walk (filter/restore/build) so a corrupt or adversarial
// restore file fails cleanly instead of recursing or allocating unboundedly.
func validateRestoreLayoutRootsBounds(roots []*restoreLayoutNode) error {
	type layoutItem struct {
		node  *restoreLayoutNode
		depth int
	}
	stack := make([]layoutItem, 0, len(roots))
	for _, r := range roots {
		stack = append(stack, layoutItem{node: r})
	}
	nodes := 0
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if it.node == nil {
			continue
		}
		nodes++
		if nodes > restoreMaxLayoutNodes {
			return fmt.Errorf("restore layout is too large")
		}
		if it.depth > restoreMaxLayoutDepth {
			return fmt.Errorf("restore layout is too deep")
		}
		if len(it.node.Tabs) > restoreMaxListEntries ||
			len(it.node.History) > restoreMaxListEntries ||
			len(it.node.Children) > restoreMaxListEntries {
			return fmt.Errorf("restore layout node is too large")
		}
		for _, child := range it.node.Children {
			stack = append(stack, layoutItem{node: child, depth: it.depth + 1})
		}
	}
	return nil
}

func validateRestoreLayoutBounds(root *restoreLayoutNode) error {
	return validateRestoreLayoutRootsBounds([]*restoreLayoutNode{root})
}

func validateRestoreLayoutFileBounds(layout restoreLayout) error {
	if len(layout.Tabs) > restoreMaxListEntries {
		return fmt.Errorf("restore layout tabs are too large")
	}
	roots := make([]*restoreLayoutNode, 0, len(layout.Tabs)+1)
	if layout.Root != nil {
		roots = append(roots, layout.Root)
	}
	for _, t := range layout.Tabs {
		if t.Root != nil {
			roots = append(roots, t.Root)
		}
	}
	return validateRestoreLayoutRootsBounds(roots)
}

func parseViewIDNum(id string) (int, bool) {
	if !strings.HasPrefix(id, "view-") {
		return 0, false
	}
	rest := strings.TrimPrefix(id, "view-")
	if rest == "" {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	if fmt.Sprintf("view-%d", n) != id {
		return 0, false
	}
	return n, true
}

func parsePaneIDNum(id string) (int, bool) {
	if !strings.HasPrefix(id, "pane-") {
		return 0, false
	}
	rest := strings.TrimPrefix(id, "pane-")
	if rest == "" {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	if fmt.Sprintf("pane-%d", n) != id {
		return 0, false
	}
	return n, true
}

func parseTabIDNum(id string) (int, bool) {
	if !strings.HasPrefix(id, "tab-") {
		return 0, false
	}
	rest := strings.TrimPrefix(id, "tab-")
	if rest == "" {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	if fmt.Sprintf("tab-%d", n) != id {
		return 0, false
	}
	return n, true
}

// normalizeRestoreListingPathSalvage repairs a stale absolute listing path
// (history entry/mark) that resolves inside the active workspace/profile root
// back to a canonical relative path, and otherwise leaves it unaccepted so the
// caller can skip/drop it. Path confinement stays strict: an outside/escaping
// or symlink-unsafe path is never accepted or followed.
func (s *contextService) normalizeRestoreListingPathSalvage(raw string) (norm string, repaired bool, reason string, ok bool) {
	if isEphemeralAliasPath(raw) {
		return "", false, "listing_path_invalid", false
	}
	if raw == "" || len(raw) > 4096 || !validRestoreControlFree(raw, 4096) ||
		strings.ContainsRune(raw, 0) || isEphemeralAliasPath(raw) || !pathAttemptOK(raw) {
		return "", false, "listing_path_invalid", false
	}
	if !restorePathAttemptOK(raw) && !s.profileRootsActive() {
		return "", false, "listing_path_invalid", false
	}
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") {
		return filepath.ToSlash(filepath.Clean(raw)), false, "", true
	}
	norm, err := s.normalizeRestoreListingPath(raw)
	if err != nil {
		return "", false, "listing_path_invalid", false
	}
	return norm, false, "", true
}

func restoreViewValid(valid map[string]*serviceViewRec, id string) bool {
	return id != "" && valid[id] != nil
}

const restoreListingReadMaxWorkers = 8

type restoreListingReadResult struct {
	entries []dirEntry
	err     error
	// shared is true when more than one restored view consumes this path, so
	// each view receives its own entries slice copy to preserve per-view
	// ownership semantics while sharing the filesystem read.
	shared bool
}

// restoreListingPrefetchPath mirrors the per-view validation performed before
// the listing case reads directory entries, returning the normalized path only
// for views that can reach that read. Views rejected earlier are skipped here
// so speculative prefetch never performs extra filesystem work for them.
func (s *contextService) restoreListingPrefetchPath(rv restoreView) (string, bool) {
	if rv.Kind != viewKindListing || rv.Listing == nil {
		return "", false
	}
	if !validRestoreText(rv.Title, 1024) || !validRestoreText(rv.Surface, 128) {
		return "", false
	}
	if rv.processesPresent || rv.Markdown != nil || rv.Compare != nil ||
		rv.builtinPresent || rv.Interactive {
		return "", false
	}
	if len(rv.Listing.History) > restoreMaxListEntries ||
		len(rv.Listing.Marks) > restoreMaxListEntries {
		return "", false
	}
	norm, _, _, ok := s.normalizeRestoreListingPathSalvage(rv.Listing.Path)
	if !ok {
		return "", false
	}
	return norm, true
}

func (s *contextService) readRestoreListingEntries(norm string) ([]dirEntry, error) {
	if s.profileRootsActive() {
		return s.dirReadEntries(norm)
	}
	return readDirEntries(s.core.WorkRoot, norm)
}

// prefetchRestoreListingEntries reads each unique restored Dir path once in
// parallel before the deterministic per-view apply loop consumes the results.
// Results are keyed by normalized path and collected under a mutex so apply
// order, skip/repair semantics and read-error fallback remain identical to
// per-view serial reads; only the independent filesystem reads overlap.
func (s *contextService) prefetchRestoreListingEntries(views []restoreView) map[string]restoreListingReadResult {
	paths := make([]string, 0, 8)
	seenIDs := make(map[string]bool, len(views))
	seenPaths := make(map[string]bool)
	useCount := make(map[string]int)
	for _, rv := range views {
		if _, ok := parseViewIDNum(rv.ID); !ok || seenIDs[rv.ID] {
			continue
		}
		seenIDs[rv.ID] = true
		norm, ok := s.restoreListingPrefetchPath(rv)
		if !ok {
			continue
		}
		useCount[norm]++
		if seenPaths[norm] {
			continue
		}
		seenPaths[norm] = true
		paths = append(paths, norm)
	}
	results := make(map[string]restoreListingReadResult, len(paths))
	if len(paths) == 0 {
		return results
	}
	if len(paths) == 1 {
		entries, err := s.readRestoreListingEntries(paths[0])
		results[paths[0]] = restoreListingReadResult{
			entries: entries, err: err, shared: useCount[paths[0]] > 1,
		}
		return results
	}
	workers := len(paths)
	if workers > restoreListingReadMaxWorkers {
		workers = restoreListingReadMaxWorkers
	}
	jobs := make(chan string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for norm := range jobs {
				entries, err := s.readRestoreListingEntries(norm)
				mu.Lock()
				results[norm] = restoreListingReadResult{
					entries: entries, err: err, shared: useCount[norm] > 1,
				}
				mu.Unlock()
			}
		}()
	}
	for _, norm := range paths {
		jobs <- norm
	}
	close(jobs)
	wg.Wait()
	return results
}

func restoreFirstValidViewID(vm *viewManager, valid map[string]*serviceViewRec) string {
	if vm != nil {
		for _, rec := range vm.views {
			if rec != nil && restoreViewValid(valid, rec.ID) {
				return rec.ID
			}
		}
	}
	ids := make([]string, 0, len(valid))
	for id := range valid {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		ni, iok := parseViewIDNum(ids[i])
		nj, jok := parseViewIDNum(ids[j])
		if iok && jok && ni != nj {
			return ni < nj
		}
		return ids[i] < ids[j]
	})
	if len(ids) > 0 {
		return ids[0]
	}
	return ""
}

func restoreFirstPaneNode(rn *restoreLayoutNode) *restoreLayoutNode {
	if rn == nil {
		return nil
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			if p := restoreFirstPaneNode(c); p != nil {
				return p
			}
		}
		return nil
	}
	if rn.Kind == "pane" {
		return rn
	}
	return nil
}

func restoreFirstEmptyPaneNode(rn *restoreLayoutNode) *restoreLayoutNode {
	if rn == nil {
		return nil
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			if p := restoreFirstEmptyPaneNode(c); p != nil {
				return p
			}
		}
		return nil
	}
	if rn.Kind == "pane" && rn.View == "" && len(rn.Tabs) == 0 {
		return rn
	}
	return nil
}

func restoreCollectPaneIDs(rn *restoreLayoutNode, out map[string]bool) {
	if rn == nil {
		return
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			restoreCollectPaneIDs(c, out)
		}
		return
	}
	if rn.Kind == "pane" && rn.ID != "" {
		out[rn.ID] = true
	}
}

// repairRestoreLayoutNode prunes stale/skipped view references from one
// layout node, repairs active-tab/history indexes, clamps pane scroll, and
// assigns the fallback view to empty pane leaves. Structural layout errors
// (bad node kind/orientation/children/ratio, missing/invalid pane IDs) are
// deliberately left for the strict builder to reject.
func repairRestoreLayoutNode(rn *restoreLayoutNode, valid map[string]*serviceViewRec, fallback string, report *restoreSalvageReport) {
	if rn == nil {
		return
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			repairRestoreLayoutNode(c, valid, fallback, report)
		}
		return
	}
	if rn.Kind != "pane" {
		return
	}
	if rn.View != "" && !restoreViewValid(valid, rn.View) {
		rn.View = ""
		report.repairLayout("layout_view_ref_dropped")
	}
	if rn.Scroll != nil && (rn.Scroll.X < 0 || rn.Scroll.Y < 0) {
		if rn.Scroll.X < 0 {
			rn.Scroll.X = 0
		}
		if rn.Scroll.Y < 0 {
			rn.Scroll.Y = 0
		}
		report.repairLayout("pane_scroll_clamped")
	}
	if len(rn.Tabs) > 0 {
		oldActiveIdx := -1
		if rn.ActiveTabIndex != nil {
			oldActiveIdx = *rn.ActiveTabIndex
		} else {
			for i, t := range rn.Tabs {
				if t.View == rn.ActiveTab {
					oldActiveIdx = i
					break
				}
			}
		}
		tabs := make([]restoreTab, 0, len(rn.Tabs))
		newActiveIdx := -1
		dropped := false
		for i, t := range rn.Tabs {
			if !restoreViewValid(valid, t.View) {
				dropped = true
				continue
			}
			if i == oldActiveIdx {
				newActiveIdx = len(tabs)
			}
			tabs = append(tabs, t)
		}
		if dropped {
			report.repairLayout("layout_pane_tab_ref_dropped")
		}
		rn.Tabs = tabs
		if len(tabs) == 0 {
			if rn.ActiveTab != "" || rn.ActiveTabIndex != nil {
				rn.ActiveTab = ""
				rn.ActiveTabIndex = nil
				report.repairLayout("layout_pane_active_tab_cleared")
			}
		} else {
			activeValid := false
			activeIdx := -1
			if rn.ActiveTab != "" {
				for i, t := range tabs {
					if t.View == rn.ActiveTab {
						activeValid = true
						activeIdx = i
						break
					}
				}
			}
			idxValid := false
			idx := -1
			if rn.ActiveTabIndex != nil {
				idx = *rn.ActiveTabIndex
				if idx >= 0 && idx < len(tabs) &&
					(rn.ActiveTab == "" || tabs[idx].View == rn.ActiveTab) {
					idxValid = true
				}
			}
			if idxValid && rn.ActiveTab == "" {
				activeValid = true
				activeIdx = idx
			}
			if !activeValid {
				if idxValid {
					rn.ActiveTab = tabs[idx].View
				} else {
					rn.ActiveTab = tabs[0].View
				}
				report.repairLayout("layout_pane_active_tab_repaired")
			}
			if rn.ActiveTabIndex != nil && !idxValid {
				if activeIdx < 0 {
					activeIdx = newActiveIdx
				}
				if activeIdx < 0 || activeIdx >= len(tabs) ||
					tabs[activeIdx].View != rn.ActiveTab {
					activeIdx = 0
					for i, t := range tabs {
						if t.View == rn.ActiveTab {
							activeIdx = i
							break
						}
					}
				}
				if activeIdx >= 0 && activeIdx < len(tabs) &&
					tabs[activeIdx].View == rn.ActiveTab {
					idxc := activeIdx
					rn.ActiveTabIndex = &idxc
				} else {
					rn.ActiveTabIndex = nil
				}
				report.repairLayout("layout_pane_active_tab_repaired")
			}
		}
	}
	if len(rn.History) > 0 {
		history := make([]string, 0, len(rn.History))
		dropped := false
		for _, h := range rn.History {
			if !restoreViewValid(valid, h) {
				dropped = true
				continue
			}
			history = append(history, h)
		}
		if dropped {
			rn.History = history
			report.repairLayout("layout_history_ref_dropped")
			if len(history) > 0 {
				rn.HistoryIndex = len(history) - 1
			} else {
				rn.HistoryIndex = 0
			}
		}
	}
	if len(rn.History) == 0 {
		if rn.HistoryIndex != 0 && rn.HistoryIndex != -1 {
			rn.HistoryIndex = 0
			report.repairLayout("layout_history_index_repaired")
		}
	} else if rn.HistoryIndex < 0 || rn.HistoryIndex >= len(rn.History) {
		rn.HistoryIndex = len(rn.History) - 1
		report.repairLayout("layout_history_index_repaired")
	}
	if rn.View == "" && len(rn.Tabs) == 0 && restoreViewValid(valid, fallback) {
		rn.View = fallback
		if len(rn.History) == 0 {
			rn.History = []string{fallback}
			rn.HistoryIndex = 0
		}
		report.repairLayout("fallback_pane_view")
	}
}

func (s *contextService) restoreEnsureFallbackView(valid map[string]*serviceViewRec, report *restoreSalvageReport) error {
	if len(s.core.Buffers) > 0 {
		b := s.core.Buffers[0]
		rec := s.vm.newView(viewKindEditable, "document", b.Name)
		rec.BufferID = b.ID
		s.vm.byBufferID[b.ID] = rec
		valid[rec.ID] = rec
		if s.core.Current < 0 {
			s.core.Current = 0
		}
		report.repairView(rec.ID, viewKindEditable, "fallback_view_created")
		return nil
	}
	name := "*scratch*"
	for n := 2; findBuffer(s.core, name) >= 0; n++ {
		name = fmt.Sprintf("*scratch*-%d", n)
	}
	b := createBuffer(s.core, name, "")
	if b == nil {
		return fmt.Errorf("cannot create restore fallback buffer")
	}
	rec := s.vm.newView(viewKindEditable, "document", name)
	rec.BufferID = b.ID
	s.vm.byBufferID[b.ID] = rec
	s.core.Current = len(s.core.Buffers) - 1
	valid[rec.ID] = rec
	report.repairView(rec.ID, viewKindEditable, "fallback_scratch_view_created")
	return nil
}

func restoreNodePaneConflict(root *restoreLayoutNode, others []restoreAreaTab, skip int) bool {
	if root == nil {
		return false
	}
	paneSet := make(map[string]bool)
	restoreCollectPaneIDs(root, paneSet)
	otherSet := make(map[string]bool)
	for i, tab := range others {
		if i == skip {
			continue
		}
		restoreCollectPaneIDs(tab.Root, otherSet)
	}
	for id := range paneSet {
		if otherSet[id] {
			return true
		}
	}
	return false
}

// restoreLayoutIsBlankArea reports the canonical blank no-view single-area
// shape: no focus, no pane/history/legacy-tab view references, and at most one
// implicit empty tab record. Such layouts round-trip as the blank area without
// synthesizing a fallback scratch view/tab (both legacy 0-tab and the
// single-implicit-tab canonical shape are accepted).
func restoreLayoutIsBlankArea(layout restoreLayout) bool {
	if layout.Focus != "" || len(layout.Tabs) > 1 {
		return false
	}
	if layout.Root == nil && (len(layout.Tabs) == 0 || layout.Tabs[0].Root == nil) {
		return false
	}
	if layout.Root != nil && restoreLayoutHasAnyView(layout.Root) {
		return false
	}
	for _, t := range layout.Tabs {
		if t.View != "" || t.Focus != "" || restoreLayoutHasAnyView(t.Root) {
			return false
		}
	}
	return true
}

// repairRestoreLayoutForLoad makes the decoded restore layout consistent after
// per-view salvage: all stale/skipped view references are removed, tabs/panes
// without a valid view receive a deterministic fallback, and active
// tab/pane/focus/current-buffer pointers are repaired so no dangling view,
// tab or pane IDs remain. The existing strict layout builder still validates
// structural integrity (node kind/split/orientation/children/ratio/pane IDs).
func (s *contextService) repairRestoreLayoutForLoad(layout *restoreLayout, valid map[string]*serviceViewRec, report *restoreSalvageReport) error {
	if layout == nil {
		return fmt.Errorf("restore file is missing layout root")
	}
	if restoreLayoutIsBlankArea(*layout) {
		root := layout.Root
		if root == nil && len(layout.Tabs) > 0 {
			root = layout.Tabs[0].Root
		}
		if root == nil {
			return fmt.Errorf("restore layout is missing layout root")
		}
		repairRestoreLayoutNode(root, valid, "", report)
		if restoreFirstPaneID(root) == "" {
			return fmt.Errorf("restore layout has no panes")
		}
		layout.Root = root
		if layout.ActivePane == "" || !restoreNodeContainsPane(root, layout.ActivePane) {
			layout.ActivePane = restoreFirstPaneID(root)
			report.repairLayout("active_pane_repaired")
		}
		layout.Focus = ""
		idx := 0
		layout.ActiveTab = implicitTabID
		layout.ActiveTabIndex = &idx
		layout.TabBarHidden = true
		layout.Tabs = []restoreAreaTab{{
			ID: implicitTabID, ActivePane: layout.ActivePane, Root: root,
		}}
		return nil
	}
	if len(valid) == 0 {
		if err := s.restoreEnsureFallbackView(valid, report); err != nil {
			return err
		}
	}
	fallback := restoreFirstValidViewID(s.vm, valid)
	if fallback == "" {
		return fmt.Errorf("restore layout has no views")
	}
	if layout.Root != nil {
		rootFallback := fallback
		if restoreViewValid(valid, layout.Focus) {
			rootFallback = layout.Focus
		}
		repairRestoreLayoutNode(layout.Root, valid, rootFallback, report)
	}
	for i := range layout.Tabs {
		if layout.Tabs[i].Root == nil {
			continue
		}
		tabFallback := fallback
		if restoreViewValid(valid, layout.Tabs[i].Focus) {
			tabFallback = layout.Tabs[i].Focus
		} else if restoreViewValid(valid, layout.Focus) {
			tabFallback = layout.Focus
		}
		repairRestoreLayoutNode(layout.Tabs[i].Root, valid, tabFallback, report)
	}

	type keptTab struct {
		tab     restoreAreaTab
		origIdx int
	}
	kept := make([]keptTab, 0, len(layout.Tabs))
	for i, tab := range layout.Tabs {
		if tab.Root == nil || restoreFirstPaneID(tab.Root) == "" {
			report.repairLayout("empty_tab_dropped")
			continue
		}
		kept = append(kept, keptTab{tab: tab, origIdx: i})
	}
	origActiveID := layout.ActiveTab
	var origActiveIdx *int
	if layout.ActiveTabIndex != nil {
		v := *layout.ActiveTabIndex
		origActiveIdx = &v
	}
	chosen := 0
	activeRepaired := false
	if len(kept) > 0 {
		byID := -1
		if origActiveID != "" {
			for i := range kept {
				if kept[i].tab.ID == origActiveID {
					byID = i
					break
				}
			}
		}
		byIdx := -1
		if origActiveIdx != nil {
			for i := range kept {
				if kept[i].origIdx == *origActiveIdx {
					byIdx = i
					break
				}
			}
		}
		if byID >= 0 {
			chosen = byID
			if origActiveIdx != nil && byIdx != byID {
				activeRepaired = true
			}
		} else if byIdx >= 0 {
			chosen = byIdx
			if origActiveID != "" {
				activeRepaired = true
			}
		} else {
			chosen = 0
			if origActiveID != "" || origActiveIdx != nil {
				activeRepaired = true
			}
		}
		// The top-level Root is the active tab's authoritative tree when
		// present; keep it only if it is structurally usable and does not
		// collide with another tab's pane IDs.
		tabs := make([]restoreAreaTab, len(kept))
		for i := range kept {
			tabs[i] = kept[i].tab
		}
		if layout.Root != nil && restoreFirstPaneID(layout.Root) != "" &&
			restoreLayoutHasAnyView(layout.Root) &&
			!restoreNodePaneConflict(layout.Root, tabs, chosen) {
			kept[chosen].tab.Root = layout.Root
			tabs[chosen] = kept[chosen].tab
		} else if layout.Root != nil {
			layout.Root = kept[chosen].tab.Root
		}
	}
	if len(kept) == 0 {
		root := layout.Root
		if root == nil {
			root = &restoreLayoutNode{Kind: "pane", ID: "pane-0"}
		}
		if restoreFirstPaneID(root) == "" {
			return fmt.Errorf("restore layout has no panes")
		}
		if !restoreLayoutHasAnyView(root) {
			if p := restoreFirstPaneNode(root); p != nil {
				p.View = fallback
				if len(p.History) == 0 {
					p.History = []string{fallback}
					p.HistoryIndex = 0
				}
				report.repairLayout("fallback_pane_view")
			} else {
				return fmt.Errorf("restore layout has no panes")
			}
		}
		usedTabs := make(map[string]bool)
		tabID := s.nextFreshTabID(usedTabs)
		view := firstRestoreLayoutView(root)
		if view == "" {
			view = fallback
		}
		kept = append(kept, keptTab{tab: restoreAreaTab{
			ID: tabID, View: view, Focus: view,
			ActivePane: restoreFirstPaneID(root), Root: root,
		}, origIdx: 0})
		layout.Root = root
		chosen = 0
		report.repairLayout("fallback_tab_created")
	}
	// Repair every kept tab's view/focus/active_pane against its final root.
	for i := range kept {
		tab := &kept[i].tab
		if !restoreViewValid(valid, tab.View) {
			tab.View = firstRestoreLayoutView(tab.Root)
			if tab.View == "" {
				tab.View = fallback
			}
			report.repairLayout("tab_view_repaired")
		}
		if !restoreViewValid(valid, tab.Focus) || !restoreNodeContainsView(tab.Root, tab.Focus) {
			tab.Focus = firstRestoreLayoutView(tab.Root)
			if tab.Focus == "" {
				tab.Focus = tab.View
			}
			if tab.Focus == "" {
				tab.Focus = fallback
			}
			report.repairLayout("tab_focus_repaired")
		}
		if tab.ActivePane == "" || !restoreNodeContainsPane(tab.Root, tab.ActivePane) {
			tab.ActivePane = restoreFirstPaneID(tab.Root)
			report.repairLayout("tab_active_pane_repaired")
		}
		if tab.ActivePane == "" {
			return fmt.Errorf("restore layout has no panes")
		}
	}
	layout.Tabs = make([]restoreAreaTab, len(kept))
	for i := range kept {
		layout.Tabs[i] = kept[i].tab
	}
	active := &layout.Tabs[chosen]
	if activeRepaired {
		report.repairLayout("active_tab_repaired")
	}
	layout.ActiveTab = active.ID
	idx := chosen
	layout.ActiveTabIndex = &idx
	if layout.ActivePane == "" || !restoreNodeContainsPane(active.Root, layout.ActivePane) {
		layout.ActivePane = active.ActivePane
		if layout.ActivePane == "" {
			layout.ActivePane = restoreFirstPaneID(active.Root)
		}
		report.repairLayout("active_pane_repaired")
	}
	if !restoreViewValid(valid, layout.Focus) || !restoreNodeContainsView(active.Root, layout.Focus) {
		layout.Focus = active.Focus
		if layout.Focus == "" {
			layout.Focus = firstRestoreLayoutView(active.Root)
		}
		if layout.Focus == "" {
			layout.Focus = fallback
		}
		report.repairLayout("focus_repaired")
	}
	// Keep the top-level active layout tree aligned with the active tab.
	layout.Root = active.Root
	return nil
}

func (s *contextService) repairRestoreLegacyLayoutForLoad(layout *restoreLayout, valid map[string]*serviceViewRec, report *restoreSalvageReport) error {
	if layout.Root == nil {
		return fmt.Errorf("restore file is missing layout root")
	}
	// Canonical 0-tab areas (blank layout root, no tabs/active-tab/focus) are
	// valid as-is: do not synthesize a fallback scratch tab/view. Detached live
	// view records may still exist in the restore file.
	if restoreLayoutIsBlankZeroTab(*layout) {
		layout.TabBarHidden = true
		if restoreFirstPaneID(layout.Root) == "" {
			return fmt.Errorf("restore layout has no panes")
		}
		repairRestoreLayoutNode(layout.Root, valid, "", report)
		if layout.ActivePane == "" || !restoreNodeContainsPane(layout.Root, layout.ActivePane) {
			layout.ActivePane = restoreFirstPaneID(layout.Root)
			report.repairLayout("active_pane_repaired")
		}
		return nil
	}
	if len(valid) == 0 {
		if err := s.restoreEnsureFallbackView(valid, report); err != nil {
			return err
		}
	}
	fallback := restoreFirstValidViewID(s.vm, valid)
	if fallback == "" {
		return fmt.Errorf("restore layout has no views")
	}
	rootFallback := fallback
	if restoreViewValid(valid, layout.Focus) {
		rootFallback = layout.Focus
	}
	repairRestoreLayoutNode(layout.Root, valid, rootFallback, report)
	if restoreFirstPaneID(layout.Root) == "" {
		return fmt.Errorf("restore layout has no panes")
	}
	if !restoreLayoutHasAnyView(layout.Root) {
		if p := restoreFirstPaneNode(layout.Root); p != nil {
			p.View = fallback
			if len(p.History) == 0 {
				p.History = []string{fallback}
				p.HistoryIndex = 0
			}
			report.repairLayout("fallback_pane_view")
		} else {
			return fmt.Errorf("restore layout has no panes")
		}
	}
	if layout.ActivePane == "" || !restoreNodeContainsPane(layout.Root, layout.ActivePane) {
		layout.ActivePane = restoreFirstPaneID(layout.Root)
		report.repairLayout("active_pane_repaired")
	}
	if !restoreViewValid(valid, layout.Focus) || !restoreNodeContainsView(layout.Root, layout.Focus) {
		layout.Focus = firstRestoreLayoutView(layout.Root)
		if layout.Focus == "" {
			layout.Focus = fallback
		}
		report.repairLayout("focus_repaired")
	}
	if layout.ActiveTab != "" || layout.ActiveTabIndex != nil {
		layout.ActiveTab = ""
		layout.ActiveTabIndex = nil
		report.repairLayout("active_tab_repaired")
	}
	layout.TabBarHidden = true
	return nil
}

func (s *contextService) loadRestoreIfExists(path string) (bool, error) {
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cannot read restore file")
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return false, fmt.Errorf("restore file is not a regular file")
	}
	if fi.Size() > restoreMaxBytes {
		return false, fmt.Errorf("restore file is too large (%d bytes)", fi.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("cannot read restore file")
	}
	if err := s.loadRestoreBytes(data); err != nil {
		return false, err
	}
	s.restoreLoaded = true
	return true, nil
}

func (s *contextService) loadRestoreBytes(data []byte) error {
	if s == nil || s.core == nil {
		return fmt.Errorf("invalid restore file: missing service core")
	}
	if len(data) > restoreMaxBytes {
		return fmt.Errorf("restore file is too large (%d bytes)", len(data))
	}
	// Build an explicit lightweight staging service rather than copying the
	// receiver (which contains sync primitives); only read-only runtime config
	// and freshly allocated core/view state are shared with the apply step.
	tmp := &contextService{
		core:             &SliceCore{WorkRoot: s.core.WorkRoot},
		vm:               newViewManager(),
		contextID:        s.contextID,
		profileConfig:    s.profileConfig,
		adapters:         s.adapters,
		workspaceID:      s.workspaceID,
		worktreeID:       s.worktreeID,
		seq:              s.seq,
		procRoot:         s.procRoot,
		procAttribRoot:   s.procAttribRoot,
		procTickMs:       s.procTickMs,
		procTickExplicit: s.procTickExplicit,
		procManualTick:   s.procManualTick,
		procAccessMode:   s.procAccessMode,
		procNotify:       make(chan struct{}, 1),
	}
	if err := tmp.applyRestoreBytes(data); err != nil {
		return err
	}
	// Commit only after complete validation/application so a malformed restore
	// load leaves the existing service state (and its workspace/buffers)
	// untouched instead of partially reset.
	s.core = tmp.core
	s.vm = tmp.vm
	s.seq = tmp.seq
	s.workspaceID = tmp.workspaceID
	s.worktreeID = tmp.worktreeID
	s.restoreSalvage = tmp.restoreSalvage
	s.windowPrompts = tmp.windowPrompts
	s.afterRestoreProcesses()
	// Baselines and modified_on_disk are runtime-only metadata, never
	// persisted in restore files. Re-stat restored files so flags are fresh
	// and modified restore text keeps a safe current-disk baseline.
	s.recomputeFileBaselines()
	return nil
}

func restorePromptDraftKindOK(kind string) bool {
	switch kind {
	case "compile", "shell", "open-file", "open-dir", "save-as",
		"dir-create", "dir-mkdir", "dir-rename", "dir-copy", "dir-filter",
		"dir-chmod", "dir-link", "code-prompt", "code-steer", "code-new",
		"top-filter", "code-sessions-search", "man-query", "apt-search",
		"search-query", "search-path", "vc-log-search", "spell-check",
		"question-answer":
		return true
	}
	return false
}

func validRestorePromptDraft(d restorePromptDraft) bool {
	if !validRestoreIdentifier(d.View) || !restorePromptDraftKindOK(d.Kind) {
		return false
	}
	if len(d.Text) > codeNewDraftMaxBytes || !utf8.ValidString(d.Text) {
		return false
	}
	for _, r := range d.Text {
		if r == 0 {
			return false
		}
	}
	if d.Cursor < 0 || d.Cursor > len(d.Text) {
		return false
	}
	return true
}

func (s *contextService) applyRestoreBytes(data []byte) error {
	s.restoreSalvage = restoreSalvageReport{}
	report := &s.restoreSalvage
	var rf restoreFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rf); err != nil {
		return fmt.Errorf("invalid restore file: %s", TruncBytes(err.Error(), 200))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("invalid restore file: trailing JSON value")
		}
		return fmt.Errorf("invalid restore file: trailing data: %s", TruncBytes(err.Error(), 160))
	}
	if rf.Schema != restoreSchemaName {
		return fmt.Errorf("unsupported restore schema (want %s)", restoreSchemaName)
	}
	if rf.Version != restoreSchemaVersion {
		return fmt.Errorf("unsupported restore version: %d (supported: %d)", rf.Version, restoreSchemaVersion)
	}
	if rf.ContextID == "" {
		return fmt.Errorf("restore file is missing context_id")
	}
	if rf.ContextID != s.contextID {
		return fmt.Errorf("restore context_id does not match context")
	}
	if rf.Seq < 0 {
		return fmt.Errorf("restore seq must be non-negative")
	}
	attentionIndex := rf.AttentionIndex
	if attentionIndex != nil && *attentionIndex < -1 {
		idx := -1
		attentionIndex = &idx
		report.dropDomain("attention_cursor_repaired")
	}
	attentionID := rf.AttentionID
	if attentionID != "" && !validRestoreAttentionID(attentionID) {
		attentionID = ""
		report.dropDomain("attention_cursor_repaired")
	}
	rf.AttentionIndex = attentionIndex
	rf.AttentionID = attentionID
	cols, rows := rf.Size.Cols, rf.Size.Rows
	if cols == 0 && rows == 0 {
		cols, rows = 80, 24
	}
	if cols < 1 || rows < 1 || cols > 10000 || rows > 10000 {
		return fmt.Errorf("invalid restore size: %dx%d", cols, rows)
	}
	wsID := "workspace-0"
	wtID := "workspace-0"
	if rf.Domain.Context.ID != "" && rf.Domain.Context.ID != s.contextID {
		return fmt.Errorf("restore domain context id does not match context")
	}
	if rf.Domain.Workspace.ID != "" {
		if !validRestoreIdentifier(rf.Domain.Workspace.ID) {
			report.dropDomain("workspace_id_repaired")
		} else {
			wsID = rf.Domain.Workspace.ID
		}
	}
	if rf.Domain.Worktree.ID != "" {
		if !validRestoreIdentifier(rf.Domain.Worktree.ID) {
			report.dropDomain("worktree_id_repaired")
		} else {
			wtID = rf.Domain.Worktree.ID
		}
	}
	for _, ref := range []restoreWorkspace{rf.Workspace, rf.Worktree} {
		if ref.ID != "" && !validRestoreIdentifier(ref.ID) {
			report.dropDomain("workspace_id_repaired")
		}
		if ref.Root != "" && ref.Root != "." {
			report.dropDomain("workspace_root_repaired")
		}
	}
	rf.Workspace.Root = "."
	rf.Worktree.Root = "."
	if rf.Domain.Workspace.Root != "" && rf.Domain.Workspace.Root != "." {
		report.dropDomain("workspace_root_repaired")
	}
	if rf.Domain.Worktree.Root != "" && rf.Domain.Worktree.Root != "." {
		report.dropDomain("workspace_root_repaired")
	}
	rf.Domain.Workspace.Root = "."
	rf.Domain.Worktree.Root = "."
	if len(rf.Buffers) > restoreMaxBuffers {
		return fmt.Errorf("restore has too many buffers (%d; max %d)", len(rf.Buffers), restoreMaxBuffers)
	}
	if len(rf.Views) > restoreMaxViews {
		return fmt.Errorf("restore has too many views")
	}
	if len(rf.Ring) > restoreMaxListEntries {
		return fmt.Errorf("restore ring is too large")
	}
	if len(rf.Domain.Sessions) > restoreMaxViews {
		return fmt.Errorf("restore has too many domain sessions")
	}
	if len(rf.Domain.Files) > restoreMaxViews {
		return fmt.Errorf("restore has too many domain files")
	}
	if err := validateRestoreLayoutFileBounds(rf.Layout); err != nil {
		return err
	}

	// Reset layout manager and core buffer state before applying restore.
	s.vm = newViewManager()
	s.vm.root = nil
	s.vm.views = nil
	s.vm.byID = make(map[string]*serviceViewRec)
	s.vm.byAdapterSession = make(map[string]*serviceViewRec)
	s.vm.byBufferID = make(map[int]*serviceViewRec)
	s.vm.byDirPath = make(map[string]*serviceViewRec)
	s.vm.byMarkdownPath = make(map[string]*serviceViewRec)
	s.vm.byBuiltin = make(map[string]*serviceViewRec)
	s.vm.byCodeNew = make(map[string]*serviceViewRec)
	s.vm.byCodeSessions = make(map[string]*serviceViewRec)
	s.vm.nextView = 0
	s.vm.nextPane = 0
	s.vm.nextTab = 0
	s.vm.tabs = nil
	s.vm.activeTab = 0
	s.vm.tabBarHidden = true
	s.vm.activePane = ""
	s.vm.focus = ""
	s.core.Buffers = nil
	s.core.Current = -1
	s.core.NextID = 1
	s.core.Echo = TruncBytes(rf.Echo, 255)
	s.core.PromptActive = false
	s.core.PromptKind = "minibuffer"
	s.core.PromptText = ""
	s.core.PromptCursor = 0
	s.core.SearchActive = false
	s.core.SearchFailed = false
	s.core.SearchOrigin = 0
	s.core.SearchAnchor = 0
	s.core.SearchBackward = false
	s.core.SearchHasMatch = false
	s.core.SearchMatchStart = 0
	s.core.SearchMatchEnd = 0
	s.core.SearchLastNeedle = ""
	// Kill-ring/clipboard/region text is transient and never restored; clear it
	// so a reload on an existing service cannot carry prior clipboard text
	// across restore isolation.
	s.core.KillRing = nil
	s.core.KillRingBytes = 0
	s.core.LastKillLine = false
	s.core.LastYank = false
	s.core.QueryReplaceActive = false
	s.core.QueryReplaceStage = ""
	s.core.QueryReplaceFrom = ""
	s.core.QueryReplaceTo = ""
	s.core.QueryReplaceMatchStart = 0
	s.core.QueryReplaceMatchEnd = 0
	s.core.Quit = false
	s.core.homeRoot = ""
	s.core.Cols = cols
	s.core.Rows = rows
	s.seq = rf.Seq
	s.workspaceID = wsID
	s.worktreeID = wtID

	byName := make(map[string]*Buffer)
	seenNames := make(map[string]bool)
	skippedBuffers := make(map[string]bool)
	for _, rb := range rf.Buffers {
		name := rb.Name
		if !s.restoreBufferPathValid(name, 512) {
			return fmt.Errorf("invalid restore buffer path")
		}
		if seenNames[name] {
			return fmt.Errorf("duplicate restore buffer")
		}
		seenNames[name] = true
		if rb.Point < 0 {
			return fmt.Errorf("invalid restore point on buffer")
		}
		if rb.Mark != nil && *rb.Mark < 0 {
			return fmt.Errorf("invalid restore mark on buffer")
		}
		var text string
		modified := rb.Modified
		var fullPath string
		if rb.Path != "" {
			if !s.restoreBufferPathValid(rb.Path, 4096) {
				return fmt.Errorf("invalid restore buffer path")
			}
			if filepath.IsAbs(filepath.FromSlash(rb.Path)) {
				fullPath = filepath.Clean(filepath.FromSlash(rb.Path))
			} else if s.core.WorkRoot != "" {
				fullPath = resolveWorkPath(s.core.WorkRoot, rb.Path)
			}
		} else if filepath.IsAbs(filepath.FromSlash(name)) {
			fullPath = filepath.Clean(filepath.FromSlash(name))
		} else if s.core.WorkRoot != "" {
			fullPath = resolveWorkPath(s.core.WorkRoot, name)
		} else {
			fullPath = ""
		}
		if rb.Modified {
			if rb.Text == nil {
				return fmt.Errorf("modified restore buffer is missing text")
			}
			text = *rb.Text
		} else {
			if data, rerr := os.ReadFile(fullPath); rerr == nil {
				text = string(data)
			} else if rb.Text != nil {
				text = *rb.Text
				modified = true
			} else {
				return fmt.Errorf("restore buffer is missing workspace file and text")
			}
		}
		if binaryTextAt(fullPath, name, text) {
			skippedBuffers[name] = true
			continue
		}
		b := createBuffer(s.core, name, text)
		if b == nil {
			return fmt.Errorf("too many restore buffers")
		}
		b.Modified = modified
		if fullPath != "" {
			b.AbsPath = filepath.ToSlash(fullPath)
			b.Cwd = pathParentAttempt(b.AbsPath)
		}
		point := rb.Point
		if point > len(text) {
			point = len(text)
		}
		b.Point = point
		if rb.Mark != nil {
			m := *rb.Mark
			if m > len(text) {
				m = len(text)
			}
			b.HasMark = true
			b.Mark = m
			b.MarkActive = true
		}
		byName[name] = b
	}

	viewIDs := make(map[string]*serviceViewRec)
	skippedViews := make(map[string]bool)
	seenBuffers := make(map[int]bool)
	seenSessions := make(map[string]bool)
	seenProcesses := false
	seenBuiltins := make(map[string]bool)
	listingReads := s.prefetchRestoreListingEntries(rf.Views)
	listingHeaderAbs := make(map[string]string, len(listingReads))
	for _, rv := range rf.Views {
		n, ok := parseViewIDNum(rv.ID)
		if !ok {
			return fmt.Errorf("invalid restore view id")
		}
		if _, dup := viewIDs[rv.ID]; dup {
			return fmt.Errorf("duplicate restore view id: %s", rv.ID)
		}
		if n >= s.vm.nextView {
			s.vm.nextView = n + 1
		}
		skipView := func(reason string) {
			skippedViews[rv.ID] = true
			report.skipView(rv.ID, rv.Kind, reason)
		}
		repairViewField := func(reason string) {
			report.repairView(rv.ID, rv.Kind, reason)
		}
		if !validRestoreText(rv.Title, 1024) || !validRestoreText(rv.Surface, 128) {
			skipView("invalid_view_fields")
			continue
		}
		rec := &serviceViewRec{ID: rv.ID, Kind: rv.Kind, Surface: rv.Surface, Title: rv.Title, contentRev: 1, dirtyFrom: -1}
		if rv.Kind != viewKindProcesses && rv.processesPresent {
			skipView("invalid_processes_field")
			continue
		}
		if rv.Kind == viewKindProcesses {
			if rv.Buffer != "" || rv.External != nil || rv.Listing != nil || rv.Markdown != nil {
				skipView("malformed_processes_view")
				continue
			}
		}
		if rv.Kind != viewKindMarkdown && rv.Markdown != nil {
			skipView("invalid_markdown_field")
			continue
		}
		if rv.Kind != viewKindCompare && rv.Compare != nil {
			skipView("invalid_compare_field")
			continue
		}
		if rv.Kind == viewKindCompare {
			if rv.Compare == nil || rv.Buffer != "" || rv.External != nil ||
				rv.Listing != nil || rv.Processes != nil || rv.Markdown != nil ||
				rv.Builtin != nil || rv.builtinPresent {
				skipView("malformed_compare_view")
				continue
			}
		}
		if rv.Kind != viewKindBuiltin && rv.builtinPresent {
			skipView("invalid_builtin_field")
			continue
		}
		if rv.Interactive && rv.Kind != viewKindOutput {
			skipView("invalid_interactive_field")
			continue
		}
		if rv.Kind == viewKindBuiltin {
			if rv.builtinNull || rv.Builtin == nil {
				skipView("malformed_builtin_view")
				continue
			}
			if rv.Buffer != "" || rv.External != nil || rv.Listing != nil || rv.Processes != nil || rv.Markdown != nil {
				skipView("malformed_builtin_view")
				continue
			}
		}
		switch rv.Kind {
		case viewKindEditable:
			name := rv.Buffer
			if name == "" {
				name = rv.Title
			}
			if skippedBuffers[name] {
				skipView("skipped_buffer_ref")
				continue
			}
			b := byName[name]
			if b == nil {
				skipView("missing_buffer_ref")
				continue
			}
			if seenBuffers[b.ID] {
				skipView("duplicate_buffer_view")
				continue
			}
			if rec.Surface == "" {
				rec.Surface = "document"
			} else if rec.Surface != "document" {
				rec.Surface = "document"
				repairViewField("editable_surface_default")
			}
			seenBuffers[b.ID] = true
			rec.Title = b.Name
			rec.BufferID = b.ID
			if b.AbsPath != "" {
				b.Cwd = pathParentAttempt(b.AbsPath)
				rec.currentDir = b.Cwd
			}
			s.vm.byBufferID[b.ID] = rec
			if rv.CurrentDir != "" {
				currentDirBad := !restorePathAttemptOK(rv.CurrentDir)
				if currentDirBad {
					repairViewField("current_dir_dropped")
				} else if rec.currentDir == "" || b.Name == "" || strings.HasPrefix(b.Name, "*") {
					rec.currentDir = rv.CurrentDir
					b.Cwd = rv.CurrentDir
				}
			}
		case viewKindExternal:
			if rv.External == nil {
				skipView("missing_external_refs")
				continue
			}
			re := rv.External
			if !validRestoreIdentifier(re.SessionID) {
				skipView("invalid_external_session")
				continue
			}
			if re.ParentSessionID != "" && !validRestoreIdentifier(re.ParentSessionID) {
				skipView("invalid_external_session")
				continue
			}
			dynamic := re.BufferID != ""
			restoreErr := ""
			if dynamic {
				if !validBufferID(re.BufferID) {
					skipView("invalid_external_buffer_ref")
					continue
				}
				if re.BufferWork != "" && !restorePathAttemptOK(re.BufferWork) {
					skipView("invalid_external_buffer_path")
					continue
				}
				if len(re.MountRefs) > 64 {
					skipView("invalid_external_mount_refs")
					continue
				}
				mountBad := false
				for _, mr := range re.MountRefs {
					if !validMountRef(mr) {
						mountBad = true
						break
					}
				}
				if mountBad {
					skipView("invalid_external_mount_refs")
					continue
				}
				if re.ContainerRef != "" && !validContainerRefValue(re.ContainerRef) {
					skipView("invalid_external_container_ref")
					continue
				}
				if re.ContainerRef != "" && restoreErr == "" {
					if strings.HasPrefix(re.ContainerRef, "buffer:") {
						if re.ContainerRef != "buffer:"+re.BufferID {
							restoreErr = "container reference does not match buffer"
						}
					} else if !containerNameValid(re.ContainerRef) {
						restoreErr = "container reference does not match buffer"
					}
				}
			}
			rawAdapterRef := re.AdapterID
			if rawAdapterRef == "" {
				rawAdapterRef = re.Adapter
			}
			if dynamic {
				derived := dynamicAdapterID(re.BufferID)
				if rawAdapterRef == "" {
					rawAdapterRef = derived
				} else if rawAdapterRef != derived {
					restoreErr = "container reference does not match buffer"
				}
			}
			sessionKey := rawAdapterRef + "\x00" + re.SessionID
			if seenSessions[sessionKey] {
				return fmt.Errorf("duplicate restore session id on view %s", rv.ID)
			}
			if !validRestoreText(re.Title, 1024) || !validRestoreText(re.Agent, 256) ||
				!validRestoreText(re.Model, 128) || !validRestoreText(re.Provider, 128) ||
				!validRestoreText(re.Variant, 64) ||
				!validRestoreText(re.Status, 64) ||
				!validRestoreText(re.LastTurn, 64) ||
				!validRestoreText(re.Adapter, 128) ||
				!validRestoreText(re.AdapterID, 128) {
				skipView("invalid_external_fields")
				continue
			}
			lane := re.Lane
			laneKind := re.LaneKind
			if re.ParentSessionID != "" && re.ParentSessionID != re.SessionID {
				if lane == "" {
					lane = "subagent"
				}
				if laneKind == "" {
					laneKind = "adopt"
				}
				if lane != "subagent" || (laneKind != "call" && laneKind != "adopt") {
					skipView("invalid_external_lane")
					continue
				}
			} else {
				if lane == "" {
					lane = "main"
				}
				if laneKind == "" {
					laneKind = "main"
				}
				if lane != "main" || laneKind != "main" {
					skipView("invalid_external_lane")
					continue
				}
			}
			defaultSurface := "code-session"
			if lane == "subagent" {
				defaultSurface = "code-subagent"
			}
			if rec.Surface == "" {
				rec.Surface = defaultSurface
			} else if rec.Surface != "code-session" && rec.Surface != "code-subagent" {
				rec.Surface = defaultSurface
				repairViewField("external_surface_default")
			}
			if rec.Title == "" {
				rec.Title = "Code: " + re.SessionID
			}
			ext := newExternalViewState(rv.ID, re.SessionID, re.ParentSessionID, lane, laneKind, re.Title, re.Agent)
			ext.Model = re.Model
			ext.Provider = re.Provider
			ext.Variant = re.Variant
			switch re.Thinking {
			case "", "mid", "full", "zen":
				ext.Thinking = re.Thinking
			default:
				repairViewField("external_thinking_default")
			}
			switch re.SubagentsFilter {
			case "", "active":
				ext.SubagentsFilter = re.SubagentsFilter
			default:
				repairViewField("external_subagents_filter_default")
			}
			ext.adapterRef = rawAdapterRef
			if dynamic {
				ext.BufferID = re.BufferID
				ext.bufferWork = re.BufferWork
				if ext.bufferWork == "" {
					ext.bufferWork = "."
				}
				if len(re.MountRefs) > 0 {
					ext.mountRefs = append([]string(nil), re.MountRefs...)
				}
				ext.ContainerRef = re.ContainerRef
				ext.restoreError = restoreErr
			}
			if re.Adapter != "" {
				ext.Adapter = re.Adapter
			} else if re.AdapterID != "" {
				ext.Adapter = re.AdapterID
			} else if dynamic {
				ext.Adapter = "opencode-" + re.BufferID
			} else if s.vm.adapterName != "" {
				ext.Adapter = s.vm.adapterName
			}
			if re.Status != "" {
				ext.Status = re.Status
			}
			ext.LastTurn = re.LastTurn
			ext.Reattach = "pending"
			permBad := false
			for _, rp := range re.Permissions {
				if rp.ID == "" || !validRestoreText(rp.ID, 256) || !validRestoreText(rp.Action, 128) {
					permBad = true
					break
				}
				callID := rp.CallID
				if callID != "" && !restoreMetadataStringSafe(callID) {
					callID = ""
				}
				ext.Permissions = append(ext.Permissions, externalPermission{
					ID: rp.ID, Action: rp.Action,
					Resources: sanitizeRestoreStringList(rp.Resources),
					Save:      sanitizeRestoreStringList(rp.Save),
					CallID:    callID,
					Metadata:  sanitizeRestoreMetadata(rp.Metadata),
				})
			}
			if permBad {
				skipView("invalid_external_permission")
				continue
			}
			questionBad := false
			for _, rq := range re.Questions {
				if rq.ID == "" || !validRestoreText(rq.ID, 256) || !validRestoreText(rq.Title, 1024) {
					questionBad = true
					break
				}
				q := externalQuestion{
					ID: rq.ID, Title: rq.Title, Session: rq.Session,
					Fields: copyRestoreQuestionFields(rq.Fields),
				}
				if q.Session == "" {
					q.Session = re.SessionID
				}
				ext.Questions = append(ext.Questions, q)
			}
			if questionBad {
				skipView("invalid_external_question")
				continue
			}
			if re.Prompt != nil {
				ext.Prompt = externalPromptPayload{
					Active: re.Prompt.Active, Last: re.Prompt.Last, LastID: re.Prompt.LastID,
					Queued:  copyRestoreQueuedPrompts(re.Prompt.Queued),
					Blocked: re.Prompt.Blocked,
				}
				for _, q := range ext.Prompt.Queued {
					if q.InboxID != "" {
						ext.heldPrompts[q.InboxID] = q.Text
						if q.Agent != "" {
							ext.heldPromptAgent[q.InboxID] = q.Agent
						}
					}
				}
			}
			rowSet := re.Row != nil || re.RowID != "" || len(re.Items) > 0
			savedRow := 0
			if re.Row != nil {
				if *re.Row < 0 {
					return fmt.Errorf("invalid restore external row on view %s", rv.ID)
				}
				savedRow = *re.Row
			}
			if re.RowID != "" && !validRestoreRowID(re.RowID) {
				return fmt.Errorf("invalid restore external row_id on view %s", rv.ID)
			}
			if len(re.Items) > 32 {
				return fmt.Errorf("invalid restore external row selection on view %s", rv.ID)
			}
			for _, item := range re.Items {
				if !validRestoreRowID(item) {
					return fmt.Errorf("invalid restore external row selection on view %s", rv.ID)
				}
			}
			if rowSet {
				ext.rowExplicit = true
				ext.rowCursor = savedRow
				ext.rowSelectedID = re.RowID
			}
			if re.Awaiting != "" {
				if re.Awaiting != "ready" && re.Awaiting != "tool-error" {
					return fmt.Errorf("invalid restore external awaiting on view %s", rv.ID)
				}
				if re.AwaitingRowID == "" || !validRestoreRowID(re.AwaitingRowID) {
					return fmt.Errorf("invalid restore external awaiting row on view %s", rv.ID)
				}
				if re.AwaitingPart != "" && !validRestoreRowID(re.AwaitingPart) {
					return fmt.Errorf("invalid restore external awaiting part on view %s", rv.ID)
				}
				if re.Awaiting == "tool-error" && re.AwaitingPart == "" {
					return fmt.Errorf("invalid restore external awaiting part on view %s", rv.ID)
				}
				ext.awaitingUser = true
				ext.awaitingKind = re.Awaiting
				ext.awaitingRowID = re.AwaitingRowID
				ext.awaitingPartID = re.AwaitingPart
				// Reattach replay parts are historical; keep this saved
				// waiting state until attach settles unless the user acts.
				ext.awaitingRestored = true
			}
			ext.refreshDerived()
			seenSessions[sessionKey] = true
			rec.External = ext
			s.vm.registerExternal(rawAdapterRef, ext.SessionID, rec)
		case viewKindOutput:
			if rv.Buffer != "" || rv.External != nil || rv.Listing != nil || rv.Markdown != nil {
				skipView("malformed_output_view")
				continue
			}
			if rec.Surface == "" {
				rec.Surface = shellSurfaceShell
			} else if rec.Surface != shellSurfaceShell && rec.Surface != shellSurfaceCompile &&
				!isAptSurface(rec.Surface) {
				rec.Surface = shellSurfaceShell
				repairViewField("output_surface_default")
			}
			// Output views restore as read-only cleared placeholders with a
			// canonical generic title; any stored title/command/diagnostic text
			// is intentionally discarded.
			rec.Title = restoredShellTitle(rec.Surface)
			rec.Output = restoredShellState(rec.Surface)
			if rv.Interactive {
				rec.Output.Interactive = true
			}
		case viewKindListing:
			if rv.Listing == nil {
				skipView("missing_listing_state")
				continue
			}
			rl := rv.Listing
			if len(rl.History) > restoreMaxListEntries || len(rl.Marks) > restoreMaxListEntries {
				skipView("listing_state_too_large")
				continue
			}
			norm, pathRepaired, pathReason, pathOK := s.normalizeRestoreListingPathSalvage(rl.Path)
			if !pathOK {
				skipView(pathReason)
				continue
			}
			if pathRepaired {
				repairViewField("listing_path_absolute_repaired")
			}
			sortMode := rl.Sort
			if sortMode == "" {
				sortMode = "time-desc"
			} else if !validDirSortMode(sortMode) {
				sortMode = "time-desc"
				repairViewField("listing_sort_default")
			} else {
				sortMode = canonicalDirSortMode(sortMode)
			}
			history := make([]string, 0, len(rl.History))
			for _, h := range rl.History {
				hn, hRepaired, _, hOK := s.normalizeRestoreListingPathSalvage(h)
				if !hOK {
					repairViewField("listing_history_dropped")
					continue
				}
				if hRepaired {
					repairViewField("listing_history_absolute_repaired")
				}
				history = append(history, hn)
			}
			marks := make([]string, 0, len(rl.Marks))
			for _, m := range rl.Marks {
				if filepath.IsAbs(m) || strings.HasPrefix(m, "/") {
					mn, mRepaired, _, mOK := s.normalizeRestoreListingPathSalvage(m)
					if !mOK || !mRepaired || mn == "." {
						repairViewField("listing_mark_dropped")
						continue
					}
					mn, merr := s.validateRestoreListingMark(mn)
					if merr != nil {
						repairViewField("listing_mark_dropped")
						continue
					}
					repairViewField("listing_mark_absolute_repaired")
					marks = append(marks, mn)
					continue
				}
				mn, merr := s.validateRestoreListingMark(m)
				if merr != nil {
					repairViewField("listing_mark_dropped")
					continue
				}
				marks = append(marks, mn)
			}
			marks = normalizeRestoreMarksCopy(marks)
			filter, ferr := normalizeRestoreFilter(rl.Filter)
			if ferr != nil {
				filter = ""
				repairViewField("listing_filter_default")
			}
			var entries []dirEntry
			if res, ok := listingReads[norm]; ok {
				if res.err != nil {
					entries = []dirEntry{}
				} else if res.shared {
					entries = make([]dirEntry, len(res.entries))
					copy(entries, res.entries)
				} else {
					entries = res.entries
				}
			} else {
				var derr error
				entries, derr = s.readRestoreListingEntries(norm)
				if derr != nil {
					entries = []dirEntry{}
				}
			}
			rev := rl.Revision
			if rev < 1 {
				rev = 1
			}
			wt := rl.WorktreeID
			if wt == "" {
				wt = wtID
			} else if !validRestoreIdentifier(wt) || (wt != wtID && wt != wsID && wt != "workspace-0") {
				wt = wtID
				repairViewField("listing_worktree_default")
			}
			if rec.Surface == "" {
				rec.Surface = "dir"
			} else if rec.Surface != "dir" {
				rec.Surface = "dir"
				repairViewField("listing_surface_default")
			}
			// Listing titles are canonical derived titles; a stale title may
			// carry an old absolute path and must never be persisted again.
			rec.Title = dirViewTitle(norm)
			headerAbs, headerCached := listingHeaderAbs[norm]
			if !headerCached {
				headerAbs = s.dirHeaderAbsPath(norm)
				listingHeaderAbs[norm] = headerAbs
			}
			d := &dirViewState{
				Path: norm, headerAbs: headerAbs,
				Entries: entries, Sort: sortMode, Filter: filter,
				ShowHidden: rl.ShowHidden, ShowBackups: rl.ShowBackups,
				Marks: marks, History: history,
				Revision: rev, Cursor: rl.Cursor, WorktreeID: wt,
			}
			s.dirUpdateParent(d)
			if d.Cursor < 0 {
				d.Cursor = 0
			}
			totalRows := dirRowCount(d)
			if totalRows > 0 && d.Cursor >= totalRows {
				d.Cursor = totalRows - 1
			} else if totalRows == 0 {
				d.Cursor = 0
			}
			rec.Dir = d
			rec.currentDir = norm
			s.vm.byDirPath[norm] = rec
		case viewKindProcesses:
			if seenProcesses {
				skipView("duplicate_processes_view")
				continue
			}
			key := "cpu_pct"
			dir := ""
			filter := ""
			cursor := 0
			selectedID := ""
			if rv.Processes != nil {
				rp := rv.Processes
				if rp.Sort != nil {
					if rp.Sort.Key != nil {
						key = *rp.Sort.Key
					}
					if rp.Sort.Direction != nil {
						dir = *rp.Sort.Direction
					}
				}
				filter = rp.Filter
				cursor = rp.Cursor
				selectedID = rp.SelectedID
			}
			if !validProcessesSortKey(key) {
				key = "cpu_pct"
				repairViewField("processes_sort_default")
			}
			if dir == "" {
				dir = defaultProcessesDirection(key)
			} else if dir != "asc" && dir != "desc" {
				dir = defaultProcessesDirection(key)
				repairViewField("processes_sort_default")
			}
			if !validateProcessesFilterValue(filter) {
				filter = ""
				repairViewField("processes_filter_default")
			}
			if cursor < 0 {
				cursor = 0
				repairViewField("processes_cursor_default")
			}
			if len(selectedID) > 64 || !utf8.ValidString(selectedID) {
				selectedID = ""
				repairViewField("processes_selected_default")
			} else {
				for _, r := range selectedID {
					if r < 0x20 || r == 0x7f {
						selectedID = ""
						repairViewField("processes_selected_default")
						break
					}
				}
			}
			if rec.Surface == "" {
				rec.Surface = "top"
			} else if rec.Surface != "top" {
				rec.Surface = "top"
				repairViewField("processes_surface_default")
			}
			if rec.Title == "" {
				rec.Title = "top"
			}
			st := s.newProcessesState()
			st.SortKey = key
			st.SortDir = dir
			st.Filter = filter
			st.Cursor = cursor
			st.SelectedID = selectedID
			seenProcesses = true
			rec.Processes = st
		case viewKindMarkdown:
			if rv.Markdown == nil || rv.Buffer != "" || rv.External != nil || rv.Listing != nil || rv.Processes != nil {
				skipView("malformed_markdown_view")
				continue
			}
			if rec.Surface == "" {
				rec.Surface = viewKindMarkdown
			} else if rec.Surface != viewKindMarkdown {
				rec.Surface = viewKindMarkdown
				repairViewField("markdown_surface_default")
			}
			norm, mdRepaired, mdReason, mdOK := s.normalizeRestoreListingPathSalvage(rv.Markdown.SourcePath)
			if !mdOK {
				skipView(mdReason)
				continue
			}
			if mdRepaired {
				repairViewField("markdown_path_absolute_repaired")
			}
			st := s.markdownStateForRestore(norm)
			rec.Markdown = st
			rec.Title = "Rich: " + st.Name
			s.vm.byMarkdownPath[norm] = rec
		case viewKindCompare:
			rc := rv.Compare
			if rc == nil || !validRestoreText(rc.A, 4096) || !validRestoreText(rc.B, 4096) ||
				rc.A == "" || rc.B == "" || rc.A == rc.B {
				skipView("malformed_compare_view")
				continue
			}
			if skippedBuffers[rc.A] || skippedBuffers[rc.B] {
				skipView("skipped_buffer_ref")
				continue
			}
			bufA := byName[rc.A]
			bufB := byName[rc.B]
			if bufA == nil || bufB == nil {
				skipView("missing_buffer_ref")
				continue
			}
			st, ok := compareStateFromBuffers(rc.A, rc.B, bufA, bufB)
			if !ok || st == nil {
				skipView("compare_diff_too_large")
				continue
			}
			if rec.Surface == "" {
				rec.Surface = viewKindCompare
			} else if rec.Surface != viewKindCompare {
				rec.Surface = viewKindCompare
				repairViewField("compare_surface_default")
			}
			rec.Title = compareTitle(st.AName, st.BName)
			rec.Compare = st
			rec.currentDir = st.CurrentDir
		case viewKindBuiltin:
			b := rv.Builtin
			if b == nil {
				skipView("malformed_builtin_view")
				continue
			}
			if !validRestoreText(b.Surface, 128) || !validRestoreText(b.Mode, 64) ||
				!validRestoreText(b.RestorePolicy, 64) {
				skipView("invalid_builtin_fields")
				continue
			}
			surfaceRaw := b.Surface
			if surfaceRaw == "" {
				surfaceRaw = rec.Surface
			}
			spec, sok := normalizeBuiltinSurface(surfaceRaw)
			if !sok {
				skipView("invalid_builtin_surface")
				continue
			}
			if rec.Surface != "" && rec.Surface != spec.Surface {
				if _, aliasOK := normalizeBuiltinSurface(rec.Surface); !aliasOK {
					skipView("invalid_builtin_surface")
					continue
				}
				rec.Surface = spec.Surface
				repairViewField("builtin_surface_default")
			}
			if b.Surface != "" && b.Surface != spec.Surface && b.Surface != surfaceRaw {
				skipView("invalid_builtin_surface")
				continue
			}
			if !spec.Multi && !spec.ByDir {
				if seenBuiltins[spec.Surface] {
					skipView("duplicate_builtin_view")
					continue
				}
			}
			if b.Mode != "" && b.Mode != builtinModeReadOnly {
				repairViewField("builtin_mode_default")
			}
			if b.RestorePolicy != "" && b.RestorePolicy != spec.RestorePolicy {
				repairViewField("builtin_restore_policy_default")
			}
			restoredDir := ""
			if spec.ByDir {
				restoredDir = b.Dir
				if restoredDir == "" {
					restoredDir = rv.CurrentDir
				}
				if restoredDir == "" {
					restoredDir = "."
				}
				if !restorePathAttemptOK(restoredDir) {
					skipView("invalid_code_sessions_dir")
					continue
				}
				if abs, ok := absCwdForAttempt(s.legacyBaseCwd(), restoredDir); ok &&
					strings.HasPrefix(abs, "/") {
					restoredDir = abs
				}
				if s.vm.byCodeSessions[restoredDir] != nil {
					skipView("duplicate_builtin_view")
					continue
				}
			}
			if spec.ByDir {
				rec.Title = spec.Title + ": " + restoredDir
				rec.currentDir = restoredDir
			} else if rec.Title != spec.Title {
				rec.Title = spec.Title
				repairViewField("builtin_title_default")
			}
			rec.Kind = viewKindBuiltin
			rec.Surface = spec.Surface
			rec.Builtin = newBuiltinViewState(spec.Surface)
			if spec.ByDir {
				rec.Builtin.Dir = restoredDir
				s.vm.byCodeSessions[restoredDir] = rec
			} else if spec.Surface == builtinSurfaceCodeNew {
				if b.Draft != "" && !validCodeNewDraft(b.Draft) {
					skipView("invalid_code_new_draft")
					continue
				}
				if b.DraftCursor < 0 || b.DraftCursor > codeNewDraftMaxBytes {
					skipView("invalid_code_new_cursor")
					continue
				}
				if !validCodeNewFocus(b.Focus) {
					skipView("invalid_code_new_focus")
					continue
				}
				if b.MountCursor < 0 || b.MountCursor > builtinMaxScroll ||
					b.MountScroll < 0 || b.MountScroll > builtinMaxScroll {
					skipView("invalid_code_new_mount_cursor")
					continue
				}
				if len(b.Mounts) > codeNewMountMax {
					skipView("invalid_code_new_mounts")
					continue
				}
				mounts := make([]string, 0, len(b.Mounts))
				badMount := false
				for _, m := range b.Mounts {
					if !validCodeNewMountPath(m) {
						badMount = true
						break
					}
					mounts = append(mounts, m)
				}
				if badMount {
					skipView("invalid_code_new_mount_path")
					continue
				}
				rec.Builtin.Draft = b.Draft
				if b.DraftCursor <= len(b.Draft) {
					rec.Builtin.DraftCursor = b.DraftCursor
				} else {
					rec.Builtin.DraftCursor = len(b.Draft)
				}
				rec.Builtin.Mounts = mounts
				rec.Builtin.MountsSet = b.MountsSet
				focus := b.Focus
				if focus == "" {
					focus = "title"
				}
				rec.Builtin.Focus = focus
				rec.Builtin.MountCursor = b.MountCursor
				rec.Builtin.MountScroll = b.MountScroll
				rec.Builtin.InitialPrompt = b.InitialPrompt
				if b.Agent != "" && !validCodeNewAgent(b.Agent) {
					skipView("invalid_code_new_agent")
					continue
				}
				if !validCodeNewThinking(b.Thinking) {
					skipView("invalid_code_new_thinking")
					continue
				}
				if !validCodeNewModelField(b.Provider, 128) {
					skipView("invalid_code_new_provider")
					continue
				}
				if !validCodeNewModelField(b.Model, 128) {
					skipView("invalid_code_new_model")
					continue
				}
				if !validCodeNewModelField(b.Variant, 64) {
					skipView("invalid_code_new_variant")
					continue
				}
				rec.Builtin.Agent = b.Agent
				rec.Builtin.Thinking = b.Thinking
				rec.Builtin.Provider = b.Provider
				rec.Builtin.Model = b.Model
				rec.Builtin.Variant = b.Variant
				s.vm.byCodeNew[rec.ID] = rec
			} else {
				seenBuiltins[spec.Surface] = true
				s.vm.byBuiltin[spec.Surface] = rec
			}
		default:
			skipView("invalid_view_kind")
			continue
		}
		if rv.CurrentDir != "" && rec.currentDir == "" && pathAttemptOK(rv.CurrentDir) &&
			!isEphemeralAliasPath(rv.CurrentDir) {
			rec.currentDir = rv.CurrentDir
		}
		s.vm.views = append(s.vm.views, rec)
		s.vm.byID[rv.ID] = rec
		viewIDs[rv.ID] = rec
	}

	hadAreaTabs := len(rf.Layout.Tabs) > 0
	if rf.Layout.Root == nil && len(rf.Layout.Tabs) == 0 {
		return fmt.Errorf("restore file is missing layout root")
	}
	var layoutRepairErr error
	if hadAreaTabs {
		layoutRepairErr = s.repairRestoreLayoutForLoad(&rf.Layout, viewIDs, report)
	} else {
		layoutRepairErr = s.repairRestoreLegacyLayoutForLoad(&rf.Layout, viewIDs, report)
	}
	if layoutRepairErr != nil {
		return layoutRepairErr
	}
	paneIDs := make(map[string]bool)
	tabs, activeIdx, err := s.restoreAreaTabs(rf.Layout, viewIDs, paneIDs)
	if err != nil {
		return err
	}
	if len(paneIDs) == 0 {
		return fmt.Errorf("restore layout has no panes")
	}
	// Single implicit area layout record (index 0) for canonical restore
	// compatibility; legacy 0-tab/blank and multi-tab files normalize here.
	_ = activeIdx
	if len(tabs) == 0 {
		return fmt.Errorf("restore layout has no panes")
	}
	s.vm.tabs = []*areaTab{tabs[0]}
	s.vm.tabs[0].ID = implicitTabID
	s.vm.activeTab = 0
	s.vm.tabBarHidden = true
	s.vm.loadActiveTab()
	s.vm.syncActiveTab()
	if rf.Layout.ActivePane == "" {
		return fmt.Errorf("restore layout is missing active_pane")
	}
	if !paneIDs[rf.Layout.ActivePane] {
		return fmt.Errorf("restore active_pane does not exist")
	}
	if rf.Layout.Focus != "" {
		if _, ok := viewIDs[rf.Layout.Focus]; !ok {
			return fmt.Errorf("restore focus does not exist")
		}
	}
	if !treeContainsPane(s.vm.root, rf.Layout.ActivePane) {
		return fmt.Errorf("restore active_pane does not exist")
	}
	if rf.Layout.ActivePane != "" {
		s.vm.activePane = rf.Layout.ActivePane
	}
	if rf.Layout.Focus != "" {
		s.vm.focus = rf.Layout.Focus
	}
	s.vm.syncActiveTab()
	s.vm.tabs[0].ID = implicitTabID
	s.vm.tabs[0].Root = s.vm.root
	s.vm.tabs[0].ActivePane = s.vm.activePane
	s.vm.tabs[0].Focus = s.vm.focus

	if rf.CurrentBuffer != "" {
		b := byName[rf.CurrentBuffer]
		idx := findBuffer(s.core, rf.CurrentBuffer)
		if b == nil || idx < 0 || skippedBuffers[rf.CurrentBuffer] {
			report.repairLayout("current_buffer_cleared")
			rf.CurrentBuffer = ""
		} else {
			s.core.Current = idx
		}
	}
	if rf.CurrentBuffer == "" && rf.Layout.Focus != "" {
		if rec := viewIDs[rf.Layout.Focus]; rec != nil && rec.Kind == viewKindEditable {
			for i, b := range s.core.Buffers {
				if b.ID == rec.BufferID {
					s.core.Current = i
					break
				}
			}
		}
	}
	if s.core.Current < 0 && len(s.core.Buffers) > 0 {
		s.core.Current = 0
	}
	s.vm.rebuildRing(s.vm.focus)
	if len(rf.Ring) > 0 {
		seen := make(map[string]bool, len(rf.Ring))
		ring := make([]string, 0, len(rf.Ring))
		for _, id := range rf.Ring {
			if id == "" || seen[id] || viewIDs[id] == nil {
				report.dropRing("ring_ref_dropped")
				continue
			}
			seen[id] = true
			ring = append(ring, id)
		}
		if len(ring) > 0 {
			s.vm.ring = ring
		} else {
			s.vm.rebuildRing(s.vm.focus)
		}
	}
	s.clampRestoredPaneScroll()

	// Domain/session/file refs are validated as identifiers (no credentials);
	// invalid/dangling entries are quarantined instead of blocking startup.
	sessions := make([]restoreSessionRef, 0, len(rf.Domain.Sessions))
	for _, sr := range rf.Domain.Sessions {
		bad := !validRestoreIdentifier(sr.ID)
		if sr.ParentID != "" && !validRestoreIdentifier(sr.ParentID) {
			bad = true
		}
		if sr.View != "" && viewIDs[sr.View] == nil {
			bad = true
		}
		if sr.BufferID != "" && !validBufferID(sr.BufferID) {
			bad = true
		}
		if sr.ContainerRef != "" && (!validRestoreIdentifier(sr.ContainerRef) || !validContainerRefValue(sr.ContainerRef)) {
			bad = true
		}
		if sr.AdapterID != "" && !validRestoreText(sr.AdapterID, 128) {
			bad = true
		}
		if bad {
			report.dropDomain("domain_session_dropped")
			continue
		}
		sessions = append(sessions, sr)
	}
	rf.Domain.Sessions = sessions
	files := make([]domainFile, 0, len(rf.Domain.Files))
	for _, fr := range rf.Domain.Files {
		bad := !s.restoreFilePathValid(fr.Path, 4096)
		if fr.View != "" && viewIDs[fr.View] == nil {
			bad = true
		}
		if bad {
			report.dropDomain("domain_file_dropped")
			continue
		}
		files = append(files, fr)
	}
	rf.Domain.Files = files
	if rf.Refs.Adapter != "" && !validRestoreText(rf.Refs.Adapter, 128) {
		rf.Refs.Adapter = ""
		report.dropDomain("adapter_ref_dropped")
	}
	adapters := make([]string, 0, len(rf.Refs.Adapters))
	for _, ad := range rf.Refs.Adapters {
		if ad == "" || !validRestoreText(ad, 128) {
			report.dropDomain("adapter_ref_dropped")
			continue
		}
		adapters = append(adapters, ad)
	}
	rf.Refs.Adapters = adapters
	containers := make([]restoreContainerRef, 0, len(rf.Refs.Containers))
	for _, cr := range rf.Refs.Containers {
		bad := !validRestoreIdentifier(cr.ID) || !validContainerRefValue(cr.ID)
		if cr.Session != "" && !validRestoreIdentifier(cr.Session) {
			bad = true
		}
		if cr.Adapter != "" && !validRestoreText(cr.Adapter, 128) {
			bad = true
		}
		if bad {
			report.dropDomain("container_ref_dropped")
			continue
		}
		containers = append(containers, cr)
	}
	rf.Refs.Containers = containers
	agents := make([]restoreAgentRef, 0, len(rf.Refs.Agents))
	for _, ar := range rf.Refs.Agents {
		bad := !validRestoreIdentifier(ar.Session)
		if ar.Agent != "" && !validRestoreText(ar.Agent, 256) {
			bad = true
		}
		if ar.Container != "" && !validRestoreIdentifier(ar.Container) {
			bad = true
		}
		if bad {
			report.dropDomain("agent_ref_dropped")
			continue
		}
		agents = append(agents, ar)
	}
	rf.Refs.Agents = agents
	drafts := make(map[string]restorePromptDraft)
	if len(rf.WindowPrompts) > restoreMaxViews {
		report.note("prompt_draft", "dropped", "prompt_draft_limit")
	} else {
		for _, d := range rf.WindowPrompts {
			if viewIDs[d.View] == nil || !validRestorePromptDraft(d) {
				report.note("prompt_draft", "dropped", "invalid_prompt_draft")
				continue
			}
			if d.Kind == "code-sessions-search" {
				report.note("prompt_draft", "dropped", "transient_search_query")
				continue
			}
			drafts[d.View] = d
		}
	}
	s.windowPrompts = drafts
	s.restoreAttentionCursor(rf.AttentionIndex, rf.AttentionID)
	return nil
}

// restoreAttentionCursor restores an optional saved attention navigation
// cursor. If the saved item still exists (by row key/id) it is selected; when
// it disappeared the stored index is deterministically clamped and the stale
// id is cleared, and when there are no items the cursor resets to -1.
func (s *contextService) restoreAttentionCursor(idx *int, id string) {
	if s.vm == nil {
		return
	}
	stored := -1
	if idx != nil {
		stored = *idx
	}
	s.vm.attentionIndex = stored
	s.vm.attentionID = ""
	items := s.buildAttention()
	if id != "" {
		matches := findAttentionMatches(items, id)
		if len(matches) == 1 {
			i := matches[0]
			s.vm.attentionIndex = i
			s.vm.attentionID = attentionItemKey(items[i])
			return
		}
	}
	if stored < 0 || len(items) == 0 {
		s.vm.attentionIndex = -1
		s.vm.attentionID = ""
		return
	}
	if s.vm.attentionIndex >= len(items) {
		s.vm.attentionIndex = len(items) - 1
	}
	s.vm.attentionID = attentionItemKey(items[s.vm.attentionIndex])
}

// clampRestoredPaneScroll clamps restored pane scroll to the current pane
// viewport/content on load so stale huge offsets never persist or resurface.
func (s *contextService) clampRestoredPaneScroll() {
	if s.vm == nil {
		return
	}
	_, viewports, _ := s.vm.buildLayout(s.core)
	for _, p := range s.vm.allAreaPanes() {
		if p.ScrollX < 0 {
			p.ScrollX = 0
		}
		if p.ScrollY < 0 {
			p.ScrollY = 0
		}
		rows := 1
		cols := 80
		if vp := viewports[p.ID]; vp != nil && vp.Rows > 0 {
			rows = vp.Rows
			if vp.Cols > 0 {
				cols = vp.Cols
			}
		}
		maxScroll := 0
		if rec := s.vm.byID[p.View]; rec != nil {
			// Processes and host-rendered built-ins have no deterministic row
			// count until the restored sampler/host renderer applies fresh
			// state; clamp built-in scroll to the bounded safety cap and keep it.
			if rec.Kind == viewKindProcesses {
				continue
			}
			if rec.Kind == viewKindExternal && rec.External != nil &&
				rec.External.Reattach == "pending" {
				// External transcript rows are not persisted; the placeholder has
				// only a couple of rows until async history replay completes.
				// Keep the saved scroll bounded so it is not clamped to 0 here.
				if p.ScrollY > builtinMaxScroll {
					p.ScrollY = builtinMaxScroll
				}
				continue
			}
			if rec.Kind == viewKindBuiltin && (rec.Builtin == nil || rec.Builtin.LineCount <= 0) {
				if p.ScrollY > builtinMaxScroll {
					p.ScrollY = builtinMaxScroll
				}
				continue
			}
			maxScroll = s.vm.viewLineCountForCols(s.core, rec, cols) - s.vm.effectiveTableRowsForPane(p.ID, rec, rows)
			if maxScroll < 0 {
				maxScroll = 0
			}
		}
		if p.ScrollY > maxScroll {
			p.ScrollY = maxScroll
		}
	}
}

func treeContainsPane(root *treeNode, paneID string) bool {
	if root == nil || paneID == "" {
		return false
	}
	_, n := findPaneNodeInRoot(root, paneID)
	return n != nil && n.Pane != nil
}

func treeHasAnyView(root *treeNode) bool {
	for _, p := range walkPanes(root) {
		if p != nil && p.View != "" {
			return true
		}
	}
	return false
}

func restoreNodeContainsPane(rn *restoreLayoutNode, paneID string) bool {
	if rn == nil || paneID == "" {
		return false
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			if restoreNodeContainsPane(c, paneID) {
				return true
			}
		}
		return false
	}
	return rn.ID == paneID
}

func restoreNodeContainsView(rn *restoreLayoutNode, viewID string) bool {
	if rn == nil || viewID == "" {
		return false
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			if restoreNodeContainsView(c, viewID) {
				return true
			}
		}
		return false
	}
	if rn.View == viewID {
		return true
	}
	for _, t := range rn.Tabs {
		if t.View == viewID {
			return true
		}
	}
	return false
}

func restoreFirstPaneID(rn *restoreLayoutNode) string {
	if rn == nil {
		return ""
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			if id := restoreFirstPaneID(c); id != "" {
				return id
			}
		}
		return ""
	}
	return rn.ID
}

func restoreLayoutHasAnyView(rn *restoreLayoutNode) bool {
	if rn == nil {
		return false
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			if restoreLayoutHasAnyView(c) {
				return true
			}
		}
		return false
	}
	if rn.View != "" {
		return true
	}
	for _, t := range rn.Tabs {
		if t.View != "" {
			return true
		}
	}
	return false
}

// restoreLayoutIsBlankZeroTab reports whether the decoded layout is the
// canonical 0-tab area shape: no area tabs, no active-tab metadata/focus, and
// a blank layout tree with no view references. Such layouts round-trip as an
// empty area instead of being salvaged into a synthetic fallback tab.
func restoreLayoutIsBlankZeroTab(layout restoreLayout) bool {
	if len(layout.Tabs) != 0 || layout.Root == nil {
		return false
	}
	if layout.ActiveTab != "" || layout.ActiveTabIndex != nil || layout.Focus != "" {
		return false
	}
	return !restoreLayoutHasAnyView(layout.Root)
}

func filterRestoreLayout(rn *restoreLayoutNode, skipped map[string]bool) {
	if rn == nil {
		return
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			filterRestoreLayout(c, skipped)
		}
		return
	}
	if rn.View != "" && skipped[rn.View] {
		rn.View = ""
	}
	if len(rn.Tabs) > 0 {
		oldActiveIdx := -1
		if rn.ActiveTabIndex != nil {
			oldActiveIdx = *rn.ActiveTabIndex
		} else {
			for i, t := range rn.Tabs {
				if t.View == rn.ActiveTab {
					oldActiveIdx = i
					break
				}
			}
		}
		tabs := make([]restoreTab, 0, len(rn.Tabs))
		newActiveIdx := -1
		for i, t := range rn.Tabs {
			if skipped[t.View] {
				continue
			}
			if i == oldActiveIdx {
				newActiveIdx = len(tabs)
			}
			tabs = append(tabs, t)
		}
		rn.Tabs = tabs
		if skipped[rn.ActiveTab] {
			if len(rn.Tabs) > 0 {
				rn.ActiveTab = rn.Tabs[0].View
			} else {
				rn.ActiveTab = ""
			}
			rn.ActiveTabIndex = nil
		} else if rn.ActiveTabIndex != nil {
			if newActiveIdx >= 0 && newActiveIdx < len(rn.Tabs) &&
				rn.Tabs[newActiveIdx].View == rn.ActiveTab {
				idx := newActiveIdx
				rn.ActiveTabIndex = &idx
			} else {
				rn.ActiveTabIndex = nil
			}
		}
	} else if skipped[rn.ActiveTab] {
		rn.ActiveTab = ""
		rn.ActiveTabIndex = nil
	}
	if len(rn.History) > 0 {
		history := make([]string, 0, len(rn.History))
		for _, h := range rn.History {
			if !skipped[h] {
				history = append(history, h)
			}
		}
		rn.History = history
		if len(history) > 0 {
			rn.HistoryIndex = len(history) - 1
		} else {
			rn.HistoryIndex = 0
		}
	}
}

func firstRestoreLayoutView(rn *restoreLayoutNode) string {
	if rn == nil {
		return ""
	}
	if rn.Kind == "split" {
		for _, c := range rn.Children {
			if v := firstRestoreLayoutView(c); v != "" {
				return v
			}
		}
		return ""
	}
	if rn.View != "" {
		return rn.View
	}
	if rn.ActiveTab != "" {
		return rn.ActiveTab
	}
	if len(rn.Tabs) > 0 {
		return rn.Tabs[0].View
	}
	return ""
}

func filterRestoreAreaTabsList(tabs []restoreAreaTab, activeID string, activeIdx *int, skipped map[string]bool) ([]restoreAreaTab, string, *int) {
	oldIdx := -1
	if activeIdx != nil {
		oldIdx = *activeIdx
	}
	if (oldIdx < 0 || oldIdx >= len(tabs)) && activeID != "" {
		oldIdx = -1
		for i, t := range tabs {
			if t.ID == activeID {
				oldIdx = i
				break
			}
		}
	}
	newTabs := make([]restoreAreaTab, 0, len(tabs))
	newActiveIdx := -1
	for i, t := range tabs {
		filterRestoreLayout(t.Root, skipped)
		if !restoreLayoutHasAnyView(t.Root) {
			continue
		}
		if t.View != "" && skipped[t.View] {
			t.View = ""
		}
		if t.View == "" {
			t.View = firstRestoreLayoutView(t.Root)
		}
		if t.Focus != "" && skipped[t.Focus] {
			t.Focus = firstRestoreLayoutView(t.Root)
		}
		if t.ActivePane == "" || !restoreNodeContainsPane(t.Root, t.ActivePane) {
			t.ActivePane = restoreFirstPaneID(t.Root)
		}
		if i == oldIdx {
			newActiveIdx = len(newTabs)
		}
		newTabs = append(newTabs, t)
	}
	if len(newTabs) == 0 {
		return nil, "", nil
	}
	if newActiveIdx < 0 {
		newActiveIdx = 0
	}
	idx := newActiveIdx
	id := newTabs[idx].ID
	if id == "" && activeID != "" && newTabs[idx].ID == "" {
		id = activeID
	}
	return newTabs, id, &idx
}

func filterRestoreLayoutAll(layout *restoreLayout, skipped map[string]bool) {
	if layout == nil {
		return
	}
	filterRestoreLayout(layout.Root, skipped)
	if len(layout.Tabs) > 0 {
		tabs, id, idx := filterRestoreAreaTabsList(layout.Tabs, layout.ActiveTab, layout.ActiveTabIndex, skipped)
		layout.Tabs = tabs
		layout.ActiveTab = id
		layout.ActiveTabIndex = idx
		if len(tabs) == 0 {
			layout.TabBarHidden = false
		}
		if len(tabs) > 0 && idx != nil && *idx >= 0 && *idx < len(tabs) {
			at := tabs[*idx]
			if layout.ActivePane == "" || !restoreNodeContainsPane(at.Root, layout.ActivePane) {
				if at.ActivePane != "" {
					layout.ActivePane = at.ActivePane
				} else {
					layout.ActivePane = restoreFirstPaneID(at.Root)
				}
			}
			if layout.Focus == "" || skipped[layout.Focus] ||
				!restoreNodeContainsView(at.Root, layout.Focus) {
				layout.Focus = firstRestoreLayoutView(at.Root)
				if layout.Focus == "" && at.Focus != "" && !skipped[at.Focus] {
					layout.Focus = at.Focus
				}
			}
		}
	} else if skipped[layout.Focus] {
		layout.Focus = firstRestoreLayoutView(layout.Root)
	}
}

// restoreLayoutNode validates and rebuilds a layout tree. The wire schema
// stays kind:"pane" leaves and kind:"split" nodes (orientation vertical for
// side-by-side Electron frames, horizontal for stacked Electron panes). New
// pane nodes carry a single View; legacy version-1 per-pane Tabs/ActiveTab
// fields are validated and collected in legacy for deterministic migration to
// area tabs after the active layout tree is built.
type legacyPaneTabs struct {
	Views     []string
	Active    string
	ActiveIdx int
}

func (s *contextService) restoreLayoutNode(rn *restoreLayoutNode, viewIDs map[string]*serviceViewRec, paneIDs map[string]bool, legacy map[string]*legacyPaneTabs) (*treeNode, error) {
	if rn == nil {
		return nil, fmt.Errorf("restore layout contains empty node")
	}
	switch rn.Kind {
	case "pane":
		if rn.ID == "" {
			return nil, fmt.Errorf("restore pane is missing id")
		}
		if !validRestoreIdentifier(rn.ID) {
			return nil, fmt.Errorf("invalid restore pane id")
		}
		n, ok := parsePaneIDNum(rn.ID)
		if !ok {
			return nil, fmt.Errorf("invalid restore pane id")
		}
		if paneIDs[rn.ID] {
			return nil, fmt.Errorf("duplicate restore pane id: %s", rn.ID)
		}
		paneIDs[rn.ID] = true
		if n >= s.vm.nextPane {
			s.vm.nextPane = n + 1
		}
		activeView := ""
		legacyViews := make([]string, 0, len(rn.Tabs))
		legacyActiveIdx := -1
		if len(rn.Tabs) > 0 || rn.ActiveTab != "" || rn.ActiveTabIndex != nil {
			seenTab := make(map[string]bool)
			for _, rt := range rn.Tabs {
				if rt.View == "" {
					return nil, fmt.Errorf("restore pane %s has empty tab", rn.ID)
				}
				if _, ok := viewIDs[rt.View]; !ok {
					return nil, fmt.Errorf("restore pane %s tab references missing view", rn.ID)
				}
				// Duplicate tabs of the same view are valid (add tab /
				// replace active tab); active_tab_index selects the
				// active occurrence.
				seenTab[rt.View] = true
				legacyViews = append(legacyViews, rt.View)
			}
			active := rn.ActiveTab
			if active == "" && len(legacyViews) > 0 {
				active = legacyViews[0]
			}
			if active != "" && !seenTab[active] {
				return nil, fmt.Errorf("restore pane %s active_tab is not in tabs", rn.ID)
			}
			legacyActiveIdx = -1
			if active != "" {
				for i, v := range legacyViews {
					if v == active {
						legacyActiveIdx = i
						break
					}
				}
			}
			if rn.ActiveTabIndex != nil {
				idx := *rn.ActiveTabIndex
				if idx < 0 || idx >= len(legacyViews) {
					return nil, fmt.Errorf("restore pane %s active_tab_index %d out of range", rn.ID, idx)
				}
				if active != "" && legacyViews[idx] != active {
					return nil, fmt.Errorf("restore pane %s active_tab_index does not match active_tab", rn.ID)
				}
				legacyActiveIdx = idx
				active = legacyViews[idx]
			}
			if len(legacyViews) > 0 && legacyActiveIdx < 0 {
				legacyActiveIdx = 0
				active = legacyViews[0]
			}
			activeView = active
			if legacy != nil && len(legacyViews) > 0 {
				legacy[rn.ID] = &legacyPaneTabs{
					Views:     append([]string(nil), legacyViews...),
					Active:    active,
					ActiveIdx: legacyActiveIdx,
				}
			}
		}
		viewID := rn.View
		if viewID == "" {
			viewID = activeView
		}
		if viewID != "" {
			if _, ok := viewIDs[viewID]; !ok {
				return nil, fmt.Errorf("restore pane %s references missing view", rn.ID)
			}
		}
		p := &paneState{ID: rn.ID, View: viewID}
		if rn.Scroll != nil {
			if rn.Scroll.X < 0 || rn.Scroll.Y < 0 {
				return nil, fmt.Errorf("restore pane %s has negative scroll", rn.ID)
			}
			p.ScrollX = rn.Scroll.X
			p.ScrollY = rn.Scroll.Y
		}
		for _, h := range rn.History {
			if _, ok := viewIDs[h]; !ok {
				return nil, fmt.Errorf("restore pane %s history references missing view", rn.ID)
			}
			p.History = append(p.History, h)
		}
		if len(p.History) == 0 {
			if rn.HistoryIndex != 0 && rn.HistoryIndex != -1 {
				return nil, fmt.Errorf("restore pane %s has history_index without history", rn.ID)
			}
			p.HistoryIndex = 0
		} else {
			if rn.HistoryIndex < 0 || rn.HistoryIndex >= len(p.History) {
				return nil, fmt.Errorf("restore pane %s history_index %d out of range", rn.ID, rn.HistoryIndex)
			}
			p.HistoryIndex = rn.HistoryIndex
		}
		return &treeNode{Pane: p}, nil
	case "split":
		if rn.Orientation != "vertical" && rn.Orientation != "horizontal" {
			return nil, fmt.Errorf("invalid restore split orientation")
		}
		if len(rn.Children) != 2 {
			return nil, fmt.Errorf("restore split node needs 2 children (got %d)", len(rn.Children))
		}
		ratio := splitDefaultRatio
		if rn.Ratio != nil {
			r := *rn.Ratio
			if math.IsNaN(r) || math.IsInf(r, 0) ||
				r < splitMinRatio || r > splitMaxRatio {
				return nil, fmt.Errorf("invalid restore split ratio")
			}
			ratio = r
		}
		a, err := s.restoreLayoutNode(rn.Children[0], viewIDs, paneIDs, legacy)
		if err != nil {
			return nil, err
		}
		b, err := s.restoreLayoutNode(rn.Children[1], viewIDs, paneIDs, legacy)
		if err != nil {
			return nil, err
		}
		return &treeNode{Orientation: rn.Orientation, Ratio: ratio,
			Children: []*treeNode{a, b}}, nil
	default:
		return nil, fmt.Errorf("invalid restore layout node kind")
	}
}

func (s *contextService) nextFreshPaneID(paneIDs map[string]bool) string {
	for {
		id := fmt.Sprintf("pane-%d", s.vm.nextPane)
		s.vm.nextPane++
		if !paneIDs[id] {
			paneIDs[id] = true
			return id
		}
	}
}

func (s *contextService) nextFreshTabID(seen map[string]bool) string {
	for {
		id := fmt.Sprintf("tab-%d", s.vm.nextTab)
		s.vm.nextTab++
		if !seen[id] {
			seen[id] = true
			return id
		}
	}
}

// restoreAreaTabs rebuilds the area tab model from either new area-level
// Tabs/Roots or a legacy version-1 per-pane-tab layout. Legacy single-pane tab
// lists migrate one-to-one to ordered area tabs (preserving duplicates and
// active_tab_index); split layouts keep their active split tree as the primary
// area tab and migrate extra per-pane tab occurrences to single-pane area tabs
// in deterministic pane/layout then tab order.
func (s *contextService) restoreAreaTabs(layout restoreLayout, viewIDs map[string]*serviceViewRec, paneIDs map[string]bool) ([]*areaTab, int, error) {
	if len(layout.Tabs) > 0 {
		// Validate every canonical/legacy area tab record, then migrate
		// deterministically to the single implicit area layout: the active
		// tab's panes/layout/focus/scroll/history become the live root; views
		// shown only by other tabs remain live in views/views map/ring for
		// buffer-ring recovery (no buffer loss, dangling refs or multi-tab
		// behavior).
		activeIdx := 0
		if layout.ActiveTabIndex != nil {
			idx := *layout.ActiveTabIndex
			if idx < 0 || idx >= len(layout.Tabs) {
				return nil, -1, fmt.Errorf("restore active_tab_index %d out of range", idx)
			}
			activeIdx = idx
		}
		if layout.ActiveTab != "" {
			found := -1
			for i, t := range layout.Tabs {
				if t.ID == layout.ActiveTab {
					found = i
					break
				}
			}
			if found < 0 {
				return nil, -1, fmt.Errorf("restore active_tab does not exist")
			}
			if layout.ActiveTabIndex != nil && *layout.ActiveTabIndex != found {
				return nil, -1, fmt.Errorf("restore active_tab_index does not match active_tab")
			}
			activeIdx = found
		}
		seenIDs := make(map[string]bool)
		tabs := make([]*areaTab, 0, len(layout.Tabs))
		for i, rt := range layout.Tabs {
			rootNode := rt.Root
			if i == activeIdx && layout.Root != nil {
				rootNode = layout.Root
			}
			if rootNode == nil {
				return nil, -1, fmt.Errorf("restore tab %d is missing root", i)
			}
			id := rt.ID
			if id == "" {
				id = s.nextFreshTabID(seenIDs)
			} else {
				if !validRestoreIdentifier(id) {
					return nil, -1, fmt.Errorf("invalid restore tab id")
				}
				if seenIDs[id] {
					return nil, -1, fmt.Errorf("duplicate restore tab id: %s", id)
				}
				seenIDs[id] = true
				if n, ok := parseTabIDNum(id); ok && n >= s.vm.nextTab {
					s.vm.nextTab = n + 1
				}
			}
			legacy := map[string]*legacyPaneTabs{}
			root, err := s.restoreLayoutNode(rootNode, viewIDs, paneIDs, legacy)
			if err != nil {
				return nil, -1, err
			}
			if len(legacy) > 0 {
				return nil, -1, fmt.Errorf("restore tab %s contains legacy per-pane tabs", id)
			}
			panes := walkPanes(root)
			if len(panes) == 0 {
				return nil, -1, fmt.Errorf("restore tab %s has no panes", id)
			}
			activePane := rt.ActivePane
			if activePane == "" {
				activePane = panes[0].ID
			} else if !treeContainsPane(root, activePane) {
				return nil, -1, fmt.Errorf("restore tab %s active_pane does not exist", id)
			}
			focus := rt.Focus
			if focus != "" {
				if _, ok := viewIDs[focus]; !ok {
					return nil, -1, fmt.Errorf("restore tab %s focus does not exist", id)
				}
			}
			tabs = append(tabs, &areaTab{ID: id, Root: root, ActivePane: activePane, Focus: focus})
		}
		at := tabs[activeIdx]
		if layout.ActivePane != "" {
			if !treeContainsPane(at.Root, layout.ActivePane) {
				return nil, -1, fmt.Errorf("restore active_pane does not exist")
			}
			at.ActivePane = layout.ActivePane
		}
		if layout.Focus != "" {
			if _, ok := viewIDs[layout.Focus]; !ok {
				return nil, -1, fmt.Errorf("restore focus does not exist")
			}
			at.Focus = layout.Focus
		}
		// Normalize to the single implicit area record at index 0. Other tabs'
		// view records remain live/detached in the shared ring.
		at.ID = implicitTabID
		return []*areaTab{at}, 0, nil
	}
	if layout.Root == nil {
		return nil, -1, fmt.Errorf("restore file is missing layout root")
	}
	legacy := map[string]*legacyPaneTabs{}
	root, err := s.restoreLayoutNode(layout.Root, viewIDs, paneIDs, legacy)
	if err != nil {
		return nil, -1, err
	}
	panes := walkPanes(root)
	if len(panes) == 0 {
		return nil, -1, fmt.Errorf("restore layout has no panes")
	}
	// Legacy per-pane tab lists (single-pane or split) migrate deterministically
	// to the single area root: each pane keeps its active tab occurrence as its
	// live view, while extra occurrences stay live as detached view records in
	// the shared buffer ring for MRU recovery.
	primaryPane := layout.ActivePane
	if primaryPane == "" {
		primaryPane = panes[0].ID
	}
	if !treeContainsPane(root, primaryPane) {
		return nil, -1, fmt.Errorf("restore active_pane does not exist")
	}
	primaryFocus := layout.Focus
	if primaryFocus != "" {
		if _, ok := viewIDs[primaryFocus]; !ok {
			return nil, -1, fmt.Errorf("restore focus does not exist")
		}
	}
	if primaryFocus == "" {
		if p := firstPaneByID(root, primaryPane); p != nil && p.View != "" {
			primaryFocus = p.View
		}
	}
	if !treeHasAnyView(root) && primaryFocus == "" {
		// Legacy canonical blank 0-tab area: keep a single empty implicit layout
		// record with no synthetic fallback view/tab.
		return []*areaTab{{
			ID: implicitTabID, Root: root, ActivePane: primaryPane, Focus: "",
		}}, 0, nil
	}
	return []*areaTab{{
		ID: implicitTabID, Root: root, ActivePane: primaryPane, Focus: primaryFocus,
	}}, 0, nil
}

/* ------------------------------------------------------------------------- */
/* Async reattach controls                                                    */

type reattachAdapter interface {
	KnownSessions() map[string]bool
	ReattachEvents() []OpenCodeEvent
}

func (a *fixtureAdapter) KnownSessions() map[string]bool {
	out := make(map[string]bool)
	for _, ev := range a.events {
		if sid := OpenCodeEventSessionID(ev); sid != "" {
			out[sid] = true
		}
	}
	for sid := range a.extraSessions {
		out[sid] = true
	}
	a.mu.Lock()
	for sid := range a.created {
		out[sid] = true
	}
	a.mu.Unlock()
	return out
}

func (a *fixtureAdapter) ReattachEvents() []OpenCodeEvent {
	return a.events
}

func filterReattachEvent(ev OpenCodeEvent, allowed map[string]bool) (OpenCodeEvent, bool) {
	sid := OpenCodeEventSessionID(ev)
	if sid == "" || !allowed[sid] {
		return ev, false
	}
	if ev.Type == "session.tool.called" {
		if md, ok := MapGet(ev.Data, "metadata"); ok {
			child := GetStr(md, "sessionID")
			if child == "" {
				child = GetStr(md, "sessionId")
			}
			if child != "" && !allowed[child] {
				newMD := make(map[string]any, len(md))
				for k, v := range md {
					if k == "sessionID" || k == "sessionId" {
						continue
					}
					newMD[k] = v
				}
				newData := make(map[string]any, len(ev.Data))
				for k, v := range ev.Data {
					newData[k] = v
				}
				newData["metadata"] = newMD
				ev.Data = newData
			}
		}
	}
	return ev, true
}

func (s *contextService) restoredPendingSessions() []string {
	var out []string
	if s.vm == nil {
		return out
	}
	for _, rec := range s.vm.views {
		if rec.Kind == viewKindExternal && rec.External != nil &&
			rec.External.Reattach == "pending" {
			out = append(out, rec.External.SessionID)
		}
	}
	return out
}

func (s *contextService) restoredPendingSessionsFor(adapterID string) []string {
	var out []string
	if s.vm == nil {
		return out
	}
	for _, rec := range s.vm.views {
		if rec.Kind == viewKindExternal && rec.External != nil &&
			rec.External.Reattach == "pending" &&
			s.adapterRefForExt(rec.External) == adapterID {
			out = append(out, rec.External.SessionID)
		}
	}
	return out
}

func (s *contextService) queueExternalEvent(ev OpenCodeEvent) bool {
	if s.extEvents == nil {
		return false
	}
	select {
	case <-s.stopCh:
		return false
	default:
	}
	s.extEvents.push(ev)
	return true
}

// startRestoredHTTPAdapter starts the HTTP/SSE adapter for a restored context
// using its native reattach completion boundary. The adapter runs discovery
// and history replay for the restored sessions before live SSE, then reports
// __reattach.done (normal replay complete) or __reattach.live (per-session
// degraded SSE-only fallback after discovery failed for every restored
// session) through the settle hook. An unreachable server emits no settle
// signal and takes the timeout path armed by scheduleAdapterReattachTimeout.
func (s *contextService) startRestoredHTTPAdapter(h restoringOpenCodeAdapter, adapterID string, restored []string, emit func(OpenCodeEvent)) {
	// Seed the restored transcript from the local opencode.db before the
	// adapter's HTTP/SSE discovery/history replay resolves, so the first
	// restored frame shows rows immediately. Missing/malformed/unsafe stores
	// leave the view untouched and fall back to HTTP replay alone.
	s.seedRestoredTranscripts(adapterID, restored)
	h.StartRestored(restored, emit, func(ev OpenCodeEvent) {
		ev.AdapterID = adapterID
		s.queueExternalEvent(ev)
	}, func() {
		s.touchAdapterReattachTimeout(adapterID)
	})
}

func (s *contextService) scheduleFixtureReattach(adapterID string, a OpenCodeAdapter, restored []string, emit func(OpenCodeEvent), delay time.Duration) {
	if len(restored) == 0 {
		return
	}
	info, ok := a.(reattachAdapter)
	if ok == false {
		return
	}
	allowed := make(map[string]bool, len(restored))
	for _, sid := range restored {
		allowed[sid] = true
	}
	known := info.KnownSessions()
	events := info.ReattachEvents()
	go func() {
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-s.stopCh:
				timer.Stop()
				return
			}
		}
		for _, ev := range events {
			if fev, ok := filterReattachEvent(ev, allowed); ok {
				fev.AdapterID = adapterID
				if !s.queueExternalEvent(fev) {
					return
				}
			}
		}
		knownList := make([]string, 0, len(known))
		for sid := range known {
			knownList = append(knownList, sid)
		}
		sort.Strings(knownList)
		s.queueExternalEvent(OpenCodeEvent{
			Type:      "__reattach.done",
			AdapterID: adapterID,
			Data:      map[string]any{"known": knownList},
		})
	}()
}

// touchAdapterReattachTimeout extends the reattach deadline for one adapter
// after restore replay progress. The timeout is an inactivity watchdog: a
// reachable container replaying many restored sessions never trips it while
// it keeps answering HTTP requests, but a silent/unreachable server still
// settles pending views to reattach error after s.reattachTimeout.
func (s *contextService) touchAdapterReattachTimeout(adapterID string) {
	s.reattachMu.Lock()
	ch := s.reattachWatchdogs[adapterID]
	s.reattachMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (s *contextService) scheduleAdapterReattachTimeout(adapterID string) {
	if s.reattachTimeout <= 0 {
		return
	}
	reset := make(chan struct{}, 1)
	s.reattachMu.Lock()
	if s.reattachWatchdogs == nil {
		s.reattachWatchdogs = make(map[string]chan struct{})
	}
	s.reattachWatchdogs[adapterID] = reset
	s.reattachMu.Unlock()
	go func() {
		timer := time.NewTimer(s.reattachTimeout)
		defer timer.Stop()
		for {
			select {
			case <-timer.C:
				s.reattachMu.Lock()
				current := s.reattachWatchdogs[adapterID] == reset
				if current {
					delete(s.reattachWatchdogs, adapterID)
				}
				s.reattachMu.Unlock()
				if current {
					s.queueExternalEvent(OpenCodeEvent{Type: "__reattach.timeout", AdapterID: adapterID})
				}
				return
			case <-reset:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(s.reattachTimeout)
			case <-s.stopCh:
				s.reattachMu.Lock()
				if s.reattachWatchdogs[adapterID] == reset {
					delete(s.reattachWatchdogs, adapterID)
				}
				s.reattachMu.Unlock()
				return
			}
		}
	}()
}

func reattachKnownFromData(data map[string]any) map[string]bool {
	out := make(map[string]bool)
	if data == nil {
		return out
	}
	switch v := data["known"].(type) {
	case []string:
		for _, sid := range v {
			out[sid] = true
		}
	case []any:
		for _, it := range v {
			if sid, ok := it.(string); ok {
				out[sid] = true
			}
		}
	}
	return out
}

func (s *contextService) markReattachAttached(rec *serviceViewRec) bool {
	if rec == nil || rec.External == nil {
		return false
	}
	ext := rec.External
	ext.clearOpenCodeSeedState()
	if ext.Reattach == "attached" && ext.Error == "" &&
		ext.activeErrorPart == "" && ext.Status != "error" {
		return false
	}
	changed := false
	if ext.Reattach != "attached" {
		ext.Reattach = "attached"
		changed = true
	}
	if ext.awaitingRestored {
		ext.awaitingRestored = false
		if ext.awaitingUser &&
			(ext.Status == "busy" || ext.Status == "running" ||
				ext.Prompt.Active) &&
			ext.clearAwaitingUser() {
			changed = true
		}
	}
	if ext.Error != "" || ext.activeErrorPart != "" || ext.Status == "error" {
		if ext.clearActiveError() {
			changed = true
		}
	}
	if !changed {
		return false
	}
	ext.refreshDerived()
	if ext.rowExplicit {
		s.syncExternalWrapWidthsForRec(rec)
		rows, _ := buildExternalRows(ext)
		ext.reconcileRowSelection(rows)
	}
	return true
}

func (s *contextService) markReattachError(rec *serviceViewRec, msg string) bool {
	if rec == nil || rec.External == nil {
		return false
	}
	ext := rec.External
	ext.clearOpenCodeSeedState()
	changed := false
	if ext.Reattach != "error" {
		ext.Reattach = "error"
		changed = true
	}
	if ext.Status != "error" {
		ext.Status = "error"
		changed = true
	}
	if ext.Error != msg || ext.activeErrorPart == "" {
		ext.setActiveError("reattach-error:"+ext.SessionID, msg, 0)
		changed = true
	}
	if ext.Prompt.Active {
		ext.Prompt.Active = false
		changed = true
	}
	if ext.clearAwaitingUser() {
		changed = true
	}
	if len(ext.Permissions) > 0 {
		ext.Permissions = []externalPermission{}
		changed = true
	}
	if len(ext.Questions) > 0 {
		ext.Questions = []externalQuestion{}
		changed = true
	}
	if len(ext.Prompt.Queued) > 0 {
		ext.Prompt.Queued = []externalQueuedPrompt{}
		ext.heldPrompts = make(map[string]string)
		ext.heldPromptAt = make(map[string]int64)
		ext.heldPromptAgent = make(map[string]string)
		changed = true
	}
	ext.refreshDerived()
	return changed
}

func (s *contextService) handleReattachControl(ev OpenCodeEvent) {
	if audit, changed := s.applyReattachControl(ev); changed {
		snap := s.makeSnapshot(audit)
		s.publish(snap)
	}
}

// applyReattachControl applies one __reattach.* control event without
// publishing; callers batch it with preceding/following adapter events.
func (s *contextService) applyReattachControl(ev OpenCodeEvent) (*auditMeta, bool) {
	changed := false
	matchesAdapter := func(rec *serviceViewRec) bool {
		if ev.AdapterID == "" {
			return true
		}
		return s.adapterRefForExt(rec.External) == ev.AdapterID
	}
	switch ev.Type {
	case "__reattach.done":
		known := reattachKnownFromData(ev.Data)
		for _, rec := range s.vm.views {
			if rec.Kind != viewKindExternal || rec.External == nil ||
				matchesAdapter(rec) == false {
				continue
			}
			ext := rec.External
			if ext.Reattach != "pending" && ext.Reattach != "error" {
				continue
			}
			sid := ext.SessionID
			if known[sid] {
				if ext.reconcileOpenCodeSeedAuthoritative() {
					changed = true
				}
				if s.markReattachAttached(rec) {
					changed = true
				}
			} else if ext.Reattach == "pending" &&
				s.markReattachError(rec,
					"opencode session "+sid+" is not available on reattach") {
				changed = true
			}
		}
	case "__reattach.live":
		// Degraded SSE-only fallback: each view settles/recovers when a live
		// event names that restored session. Other pending views stay pending
		// (until their own live event or timeout).
		sid := GetStr(ev.Data, "sessionID")
		if sid == "" {
			return nil, false
		}
		for _, rec := range s.vm.views {
			if rec.Kind != viewKindExternal || rec.External == nil ||
				matchesAdapter(rec) == false ||
				rec.External.SessionID != sid {
				continue
			}
			ext := rec.External
			if ext.Reattach != "pending" && ext.Reattach != "error" {
				continue
			}
			if s.markReattachAttached(rec) {
				changed = true
			}
		}
	case "__reattach.timeout":
		for _, rec := range s.vm.views {
			if rec.Kind != viewKindExternal || rec.External == nil ||
				rec.External.Reattach != "pending" || matchesAdapter(rec) == false {
				continue
			}
			if s.markReattachError(rec,
				"opencode session "+rec.External.SessionID+" reattach timed out; container unreachable") {
				changed = true
			}
		}
	}
	s.syncContainerReattachStates()
	if changed == false {
		return nil, false
	}
	s.seq++
	audit := &auditMeta{Source: "opencode", Actor: "reattach"}
	if ev.AdapterID != "" {
		if e := s.adapterEntryForID(ev.AdapterID); e != nil {
			audit.Actor = "adapter:" + e.displayName()
		} else if s.adapters != nil {
			audit.Actor = "adapter:" + ev.AdapterID
		}
	} else if s.adapters != nil {
		if e := s.adapters.primaryEntry(); e != nil {
			audit.Actor = "adapter:" + e.displayName()
		}
	}
	return audit, true
}

func (s *contextService) markRestoredUnconfigured() {
	if s.vm == nil {
		return
	}
	for _, rec := range s.vm.views {
		if rec.Kind == viewKindExternal && rec.External != nil &&
			rec.External.Reattach == "pending" && rec.External.BufferID == "" {
			s.markReattachError(rec,
				"opencode session "+rec.External.SessionID+" has no configured adapter to reattach")
		}
	}
}

func (s *contextService) closeAsync() {
	s.stopOnce.Do(func() {
		s.stopExtPublishTimer()
		s.stopProcessesSampler()
		if s.vm != nil {
			for _, rec := range s.vm.views {
				if rec != nil && rec.Kind == viewKindOutput && rec.Output != nil {
					if rec.Output.Interactive {
						rec.Output.terminateInteractive()
					}
					rec.Output.closeSpool()
					rec.Output.setPTY(nil)
				}
			}
		}
		close(s.stopCh)
		if s.dirWatchWorker != nil {
			s.dirWatchWorker.stop()
		}
		if s.dirAsyncWorker != nil {
			s.dirAsyncWorker.stop()
		}
		if s.dirWatchRefreshWorker != nil {
			s.dirWatchRefreshWorker.stop()
		}
		s.dirPending = nil
		s.dirQueued = nil
		s.dirWatchRefreshActive = nil
		s.dirWatchRefreshPending = nil
		done := make(chan struct{})
		s.cancelAllSymbolJobs()
		go func() {
			s.shellWG.Wait()
			s.searchWG.Wait()
			s.manWG.Wait()
			s.vcWG.Wait()
			s.dockerWG.Wait()
			s.symbolWG.Wait()
			close(done)
		}()
		// Service stop/restart must be fast: background job stop channels are
		// already closed above, so give workers a short grace period to kill
		// children and unwind, then let process exit reap anything left.
		select {
		case <-done:
		case <-time.After(150 * time.Millisecond):
		}
		s.flushSymbolIndex()
		s.closeSymbolIndex()
		s.closeSymbolLSP()
		s.closeSessionCatalogWriter()
	})
}

// afterRestoreProcesses initializes sampler state after a successful restore
// commit: stops any previous sampler, then starts live or performs the
// synchronous manual initial sample (PROCESSES.md §7).
func (s *contextService) afterRestoreProcesses() {
	s.stopProcessesSampler()
	s.procScanner = nil
	s.procStatsReset()
	rec := s.processesSingleton()
	if rec == nil || rec.Processes == nil {
		return
	}
	if s.procAccessMode == "off" {
		// No sampler in off mode; rows stay empty so clamp saved pane scroll.
		for _, p := range s.vm.allAreaPanes() {
			if p != nil && p.View == rec.ID {
				p.ScrollX = 0
				p.ScrollY = 0
			}
		}
		return
	}
	if s.procManualTick {
		out := s.manualProcessesScan(0)
		s.applyProcessesOutcome(rec, out, 0, false)
		s.processesReconcileAndClamp(rec)
	} else {
		s.startProcessesLiveSampler()
	}
}
