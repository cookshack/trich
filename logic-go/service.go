package logic

import (
	"bufio"
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	serviceProtocolName   = "trich-context"
	ServiceProtocolVer    = 1
	DefaultSubscribeQueue = 4
)

var reservedServiceOps = []string{
	"resize", "set-point", "scroll", "attach", "detach", "propose",
}

var serviceCapabilities = []string{
	"hello", "state", "frame", "view", "open", "apply", "save",
	"save-as", "save-all", "revert-buffer", "close-buffer",
	"subscribe", "base_seq", "audit", "seq", "typed-envelope",
	"roles", "lifecycle", "quit", "layout", "surfaces", "external-stream",
	"listing", "semantic-ops", "opencode-adapter", "code-session", "code-row",
	"code-config", "code-mounts", "restore", "attention", "dir-watch", "view-window-v1",
	"view-only-events", "view-range", "view-point", "bury", "shell-run",
	"region-edit", "kill-ring", "shell-error", "workspace-search", "search-open",
	"man", "processes", "process-actions", "vc", "vc-cancel", "markdown", "markdown-link",
	"symbol-navigation", "builtin-buffers", "docker", "apt", "outline", "compare",
	"shell-open", "shell-input", "shell-interactive", "shell-stdin", "view-inset",
	"view-deltas-v1",
}

const (
	viewCapabilityWindow = "view-window-v1"
	viewCapabilityEvents = "view-only-events"
	viewCapabilityDeltas = "view-deltas-v1"
)

var deniedServiceCapabilities = []string{"shell", "lsp", "clipboard"}

var allServiceRoles = []string{"read-only", "edit", "command"}

func roleRank(role string) int {
	switch role {
	case "read-only":
		return 1
	case "edit":
		return 2
	case "command":
		return 3
	}
	return 0
}

func KnownRole(role string) bool { return roleRank(role) > 0 }

func rolesUpTo(role string) []string {
	r := roleRank(role)
	out := make([]string, 0, len(allServiceRoles))
	for _, name := range allServiceRoles {
		if roleRank(name) <= r {
			out = append(out, name)
		}
	}
	return out
}

func opAllowsRole(role, op string) bool {
	rank := roleRank(role)
	switch op {
	case "state", "view", "subscribe", "view-range", "view-point", "outline",
		"code-mounts", "man", "man-cancel", "vc", "vc-cancel":
		return rank >= 1
	case "open", "apply", "save", "save-as", "save-all", "revert-buffer", "close-buffer", "open-file", "focus", "tab", "pane", "history",
		"view-scroll", "open-dir", "dir", "top", "processes", "cuts", "insert-cut", "code-prompt", "code-steer",
		"code-interrupt", "code-permission", "code-question", "code-session",
		"code-row", "code-config", "attention", "bury", "shell-run", "shell-interrupt",
		"shell-open", "shell-input", "shell-stdin",
		"shell-error", "workspace-search", "workspace-search-cancel", "search-open", "samples-open",
		"goto-home", "goto-definition", "symbol-at-point", "definition",
		"references", "workspace-symbol", "symbol-cancel",
		"markdown", "markdown-link", "builtin", "docker", "apt", "compare",
		"window-prompt", "view-inset":
		return rank >= 2
	case "lifecycle", "quit", "restore-save":
		return rank >= 3
	}
	return false
}

func isReservedServiceOp(op string) bool {
	for _, r := range reservedServiceOps {
		if r == op {
			return true
		}
	}
	return false
}

/* ------------------------------------------------------------------------- */
/* Service transport and subscribers */

type serviceIO interface {
	writeResponse(line []byte) error
	writeEvent(line []byte) error
}

type stdioIO struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *stdioIO) writeLine(line []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.w.Write(line)
	return err
}

func (s *stdioIO) writeResponse(line []byte) error { return s.writeLine(line) }
func (s *stdioIO) writeEvent(line []byte) error    { return s.writeLine(line) }

type subscriber struct {
	id             string
	owner          *clientState
	ioc            serviceIO
	maxQueue       int
	windowed       bool
	viewOnlyEvents bool
	viewDeltas     bool
	mu             sync.Mutex
	cond           *sync.Cond
	pending        [][]byte
	dropped        int
	closed         bool
	pumpDone       chan struct{}
}

func newSubscriber(id string, ioc serviceIO, maxQueue int) *subscriber {
	if maxQueue < 1 {
		maxQueue = 1
	}
	s := &subscriber{
		id:       id,
		ioc:      ioc,
		maxQueue: maxQueue,
		pumpDone: make(chan struct{}),
	}
	s.cond = sync.NewCond(&s.mu)
	go s.pump()
	return s
}

// enqueue never blocks on the transport. When the bounded mailbox is full the
// oldest pending snapshot is dropped: updates are complete snapshots, so the
// latest queued snapshot is always sufficient.
func (s *subscriber) enqueue(line []byte) {
	s.mu.Lock()
	if !s.closed {
		if len(s.pending) >= s.maxQueue {
			drop := len(s.pending) - s.maxQueue + 1
			if drop > len(s.pending) {
				drop = len(s.pending)
			}
			s.pending = s.pending[drop:]
			s.dropped += drop
		}
		s.pending = append(s.pending, line)
		s.cond.Signal()
	}
	s.mu.Unlock()
}

func (s *subscriber) pump() {
	defer close(s.pumpDone)
	for {
		s.mu.Lock()
		for len(s.pending) == 0 && !s.closed {
			s.cond.Wait()
		}
		if len(s.pending) == 0 && s.closed {
			s.mu.Unlock()
			return
		}
		line := s.pending[0]
		s.pending = s.pending[1:]
		s.mu.Unlock()
		if err := s.ioc.writeEvent(line); err != nil {
			s.mu.Lock()
			s.closed = true
			s.pending = nil
			s.mu.Unlock()
			return
		}
	}
}

func (s *subscriber) stop() {
	s.mu.Lock()
	s.closed = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

// externalEventQueue is an unbounded non-blocking handoff between adapter
// goroutines (and synchronous request-path emits) and the serialized context
// loop. Adapters never drop events under burst load; the loop drains a
// bounded batch per turn and publishes one coalesced snapshot for it.
type externalEventQueue struct {
	mu     sync.Mutex
	events []OpenCodeEvent
	notify chan struct{}
}

func newExternalEventQueue() *externalEventQueue {
	return &externalEventQueue{notify: make(chan struct{}, 1)}
}

func (q *externalEventQueue) push(ev OpenCodeEvent) {
	if q == nil {
		return
	}
	q.mu.Lock()
	q.events = append(q.events, ev)
	q.mu.Unlock()
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *externalEventQueue) take(max int) []OpenCodeEvent {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.events)
	if n == 0 {
		return nil
	}
	if max > 0 && n > max {
		n = max
	}
	out := make([]OpenCodeEvent, n)
	copy(out, q.events[:n])
	q.events = q.events[n:]
	if len(q.events) == 0 {
		q.events = nil
	}
	return out
}

func (q *externalEventQueue) hasPending() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.events) > 0
}

func (q *externalEventQueue) signalIfPending() {
	if q == nil {
		return
	}
	if q.hasPending() {
		select {
		case q.notify <- struct{}{}:
		default:
		}
	}
}

// drain takes up to max events, optionally waiting a short frame-scale window
// when a partial burst is already available so SSE delta streams coalesce.
func (q *externalEventQueue) drain(max int, window time.Duration) []OpenCodeEvent {
	out := q.take(max)
	if len(out) == 0 || len(out) >= max {
		q.signalIfPending()
		return out
	}
	if window <= 0 {
		q.signalIfPending()
		return out
	}
	timer := time.NewTimer(window)
	defer timer.Stop()
	for len(out) < max {
		select {
		case <-q.notify:
			more := q.take(max - len(out))
			out = append(out, more...)
			if len(out) >= max {
				q.signalIfPending()
				return out
			}
		case <-timer.C:
			q.signalIfPending()
			return out
		}
	}
	q.signalIfPending()
	return out
}

/* ------------------------------------------------------------------------- */
/* Service state and JSON helpers */

type auditMeta struct {
	Source string `json:"source,omitempty"`
	Actor  string `json:"actor,omitempty"`
}

type viewSize struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

type viewViewport struct {
	Cols       int `json:"cols"`
	Rows       int `json:"rows"`
	BufferRows int `json:"buffer_rows"`
	StatusRow  int `json:"status_row"`
	FirstLine  int `json:"first_line"`
}

type viewBuffer struct {
	Name       string `json:"name"`
	ID         int    `json:"id"`
	Mode       string `json:"mode"`
	Modified   bool   `json:"modified"`
	Overwrite  bool   `json:"overwrite,omitempty"`
	Point      int    `json:"point"`
	Mark       *int   `json:"mark"`
	MarkActive bool   `json:"mark_active"`
	Text       string `json:"text"`
	// FirstLine is the bounded document first line (todo 149) for negotiated
	// windowed views, letting the host derive first-line mode detection while
	// full buffer.text stays omitted. Legacy encoding never emits it.
	FirstLine string `json:"-"`
	// omitText is set for negotiated view_schema 2 windowed views so full
	// buffer.text is not shipped; legacy encoding keeps Text and exact bytes.
	omitText bool
}

func (b viewBuffer) MarshalJSON() ([]byte, error) {
	if !b.omitText {
		type legacyBuffer viewBuffer
		return json.Marshal(legacyBuffer(b))
	}
	type windowBuffer struct {
		Name       string `json:"name"`
		ID         int    `json:"id"`
		Mode       string `json:"mode"`
		Modified   bool   `json:"modified"`
		Overwrite  bool   `json:"overwrite,omitempty"`
		Point      int    `json:"point"`
		Mark       *int   `json:"mark"`
		MarkActive bool   `json:"mark_active"`
		FirstLine  string `json:"first_line"`
	}
	return json.Marshal(windowBuffer{
		Name: b.Name, ID: b.ID, Mode: b.Mode, Modified: b.Modified, Overwrite: b.Overwrite,
		Point: b.Point, Mark: b.Mark, MarkActive: b.MarkActive, FirstLine: b.FirstLine,
	})
}

type viewPoint struct {
	Offset int `json:"offset"`
	Line   int `json:"line"`
	Col    int `json:"col"`
}

type viewCursor struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type viewScroll struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type viewPrompt struct {
	Active bool   `json:"active"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
}

// viewSearch is the additive active-search view payload (Bred-style search
// bar/highlighting): present only while prompt.kind=="search" so non-search
// views keep their exact existing JSON.
type viewSearch struct {
	Query      string `json:"query"`
	MatchStart int    `json:"match_start"`
	MatchEnd   int    `json:"match_end"`
	HasMatch   bool   `json:"has_match"`
	Failed     bool   `json:"failed"`
	Backward   bool   `json:"backward"`
}

type viewRow struct {
	Row   int    `json:"row"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Attrs string `json:"attrs"`
}

type encodedViewCache struct {
	data []byte
}

type View struct {
	Seq          int           `json:"seq"`
	Size         viewSize      `json:"size"`
	Viewport     viewViewport  `json:"viewport"`
	Buffer       *viewBuffer   `json:"buffer"`
	Point        viewPoint     `json:"point"`
	Cursor       viewCursor    `json:"cursor"`
	Scroll       viewScroll    `json:"scroll"`
	Rows         []viewRow     `json:"rows"`
	VisibleLines []string      `json:"visible_lines"`
	Prompt       viewPrompt    `json:"prompt"`
	Search       *viewSearch   `json:"search,omitempty"`
	Echo         string        `json:"echo"`
	Modified     bool          `json:"modified"`
	Overwrite    bool          `json:"overwrite,omitempty"`
	Status       string        `json:"status"`
	ViewSchema   int           `json:"view_schema"`
	ActiveView   string        `json:"active_view"`
	Views        []SurfaceView `json:"views"`
	Layout       ServiceLayout `json:"layout"`
	Domain       ServiceDomain `json:"domain"`
	Ring         []string      `json:"ring,omitempty"`
	// encodedView caches one immutable JSON encoding of this view for the
	// snapshot's response/event line so subscribers and the response share the
	// same bytes instead of re-encoding the full payload per subscriber.
	encodedView *encodedViewCache
}

type snapshotEncoding struct {
	viewLegacy       View
	viewWindowed     View
	hasLegacy        bool
	hasWindowed      bool
	viewJSONLegacy   []byte
	viewJSONWindowed []byte
	// Compact event delta for negotiated view-deltas-v1 subscribers.
	deltaViewJSON    []byte
	deltaViewBuilt   bool
	deltaViewOK      bool
	deltaProcGranted bool
	// Per-connection processes redaction caches (authorized connections reuse
	// the regular legacy/windowed entries above).
	viewLegacyNoProc       View
	viewWindowedNoProc     View
	hasLegacyNoProc        bool
	hasWindowedNoProc      bool
	viewJSONLegacyNoProc   []byte
	viewJSONWindowedNoProc []byte
	stateJSON              []byte
	frameJSON              []byte
	auditJSON              []byte
	auditDone              bool
}

type serviceSnapshot struct {
	seq         int
	state       string
	frame       string
	textReady   bool
	audit       *auditMeta
	enc         *snapshotEncoding
	deltaViewID string
}

type clientState struct {
	ioc                  serviceIO
	sock                 *socketIO
	ready                bool
	role                 string
	transport            string
	strictRole           bool
	closeAfter           bool
	windowed             bool
	viewOnlyEvents       bool
	viewDeltas           bool
	procRequested        bool
	procHostTokenOK      bool
	processesGranted     bool
	procActionsRequested bool
	procActionsGranted   bool
	dockerRequested      bool
	dockerGranted        bool
	aptRequested         bool
	aptGranted           bool
	symbolLspGranted     bool
	// insetPanes tracks transient window-owned pane insets set by this client
	// so detach/disconnect clears them.
	insetPanes map[string]bool
}

type contextService struct {
	core                   *SliceCore
	ioc                    serviceIO
	seq                    int
	contextID              string
	role                   string
	ready                  bool
	subscribers            []*subscriber
	nextSubID              int
	queueBound             int
	stdio                  *clientState
	cur                    *clientState
	requireToken           bool
	authToken              string
	quitRequested          bool
	statusExtra            func() map[string]any
	vm                     *viewManager
	adapters               *adapterRegistry
	extEvents              *externalEventQueue
	extBatchDepth          int
	extPublishPending      bool
	extPublishAudit        *auditMeta
	extPublishDeltaView    string
	extPublishDeltaOK      bool
	extPublishTimer        *time.Timer
	extPublishCh           <-chan time.Time
	restorePath            string
	restoreLoaded          bool
	restoreSkipped         bool
	restoreSalvage         restoreSalvageReport
	windowPrompts          map[string]restorePromptDraft
	reattachDelay          time.Duration
	reattachTimeout        time.Duration
	reattachMu             sync.Mutex
	reattachWatchdogs      map[string]chan struct{}
	dirAsyncReady          bool
	dirAsyncWorker         *dirAsyncWorker
	dirPending             *dirPendingRead
	dirQueued              []dirQueuedRequest
	dirWatchIntervalMs     int
	dirWatchExclude        []string
	dirWatchWorker         *dirWatchWorker
	dirWatchBusy           bool
	dirWatchActive         dirWatchJob
	dirWatchPending        map[string]dirWatchJob
	dirWatchChanged        bool
	dirWatchRefreshWorker  *dirAsyncWorker
	dirWatchRefreshActive  *dirWatchRefreshJob
	dirWatchRefreshPending map[string]*dirWatchRefreshJob
	fileWatchIntervalMs    int
	fileBaselines          map[int]*fileBaseline
	fileWatchScans         int
	fileWatchPathStats     int
	fileWatchPublishes     int
	fileWatchLastScanNanos int64
	stopCh                 chan struct{}
	stopOnce               sync.Once
	workspaceID            string
	worktreeID             string
	revSyncedSeq           int
	containerCfg           containerConfig
	supervisor             *supervisorClient
	containers             map[string]*containerBuffer
	containerEvents        chan containerEvent
	runtimeDir             string
	netEvents              chan []string
	netFingerprint         []string
	netFingerprintSet      bool
	netFingerprintFn       func() []string
	netWatchInterval       time.Duration
	netWatchStarted        bool
	nextContainerID        int
	profileConfig          *ProfileConfig
	shellEvents            chan shellEvent
	nextShellRun           uint64
	shellWG                sync.WaitGroup
	searchEvents           chan workspaceSearchEvent
	nextSearchID           uint64
	searchJobs             map[string]*workspaceSearchJob
	searchWG               sync.WaitGroup
	workspaceSearchFTSMu   sync.Mutex
	sessionSearchMu        sync.Mutex
	wsWarmMu               sync.Mutex
	wsWarmMgr              *workspaceSearchWarmManager
	wsWarmConfig           *workspaceSearchWarmConfig
	wsWarmHook             func(ok bool)
	wsWarmDisabled         bool
	manEvents              chan manEvent
	nextManID              uint64
	manJobs                map[string]*manJob
	manWG                  sync.WaitGroup
	vcEvents               chan vcEvent
	nextVCID               uint64
	vcJobs                 map[string]*vcJob
	vcWG                   sync.WaitGroup
	gh                     *ghState
	// todo 059 processes/top surface state and background sampler.
	procRoot             string
	procAttribRoot       string
	procTickMs           int
	procManualTick       bool
	procAccessMode       string
	procTickExplicit     bool
	hostToken            string
	procSampler          *procSampler
	procScanner          *procScanner
	procNotify           chan struct{}
	procMu               sync.Mutex
	procSubs             int
	procIntervalOverride int
	procPending          *procPendingSample
	procSamples          int64
	procSkipped          int64
	procCoalesced        int64
	procLastDurMs        int64
	// todo 066 cached async symbol/tags queries (off the serialized loop).
	symbolEvents chan symbolEvent
	nextQueryID  uint64
	symbolJobs   map[string]*symbolJob
	symbolWG     sync.WaitGroup
	symbolLoop   bool
	tagCache     *tagIndexCache
	// todo 067 per-context live syntactic index provider.
	symbolIndexMu sync.Mutex
	symbolIndex   *symbolIndex
	// todo 069 opt-in host-authorized LSP provider config/manager.
	lspMu  sync.Mutex
	lspCfg *lspConfig
	lspMgr *lspManager
	// todo 135 bounded host-window Docker container service op.
	dockerEvents chan dockerEvent
	nextDockerID uint64
	dockerJobs   map[string]*dockerJob
	dockerWG     sync.WaitGroup

	// Coalesced Code Sessions catalog persistence state.
	sessionCatalog            map[string]*codeSessionCatalogEntry
	sessionCatalogDirty       map[string]bool
	sessionCatalogStateMu     sync.Mutex
	sessionCatalogGenSeq      uint64
	sessionCatalogDirtyGen    map[string]uint64
	sessionCatalogDirtyPath   map[string]string
	sessionStoreScanCache     map[string]sessionStoreScanCacheEntry
	sessionStoreScanDirty     map[string]bool
	sessionStoreScanDirtyGen  map[string]uint64
	sessionStoreScanDirtyPath map[string]string
	sessionStoreScanReset     bool
	sessionStoreScanResetGen  uint64
	sessionCatalogPersist     *sessionCatalogPersister
	sessionCatalogWriter      *sessionCatalogSQLiteWriter
}

func newContextService(core *SliceCore, ioc serviceIO, contextID, role string, queueBound int) *contextService {
	if contextID == "" {
		contextID = "ctx"
	}
	if role == "" {
		role = "edit"
	}
	if queueBound < 1 {
		queueBound = DefaultSubscribeQueue
	}
	stdio := &clientState{
		ioc:        ioc,
		role:       role,
		transport:  "stdio",
		strictRole: true,
	}
	return &contextService{
		core:                   core,
		ioc:                    ioc,
		contextID:              contextID,
		role:                   role,
		queueBound:             queueBound,
		stdio:                  stdio,
		vm:                     newViewManager(),
		dirAsyncWorker:         newDirAsyncWorker(),
		dirWatchIntervalMs:     DefaultDirWatchIntervalMs,
		dirWatchWorker:         newDirWatchWorker(),
		dirWatchPending:        make(map[string]dirWatchJob),
		dirWatchRefreshWorker:  newDirAsyncWorker(),
		dirWatchRefreshPending: make(map[string]*dirWatchRefreshJob),
		fileWatchIntervalMs:    DefaultFileWatchIntervalMs,
		fileBaselines:          make(map[int]*fileBaseline),
		stopCh:                 make(chan struct{}),
		workspaceID:            "workspace-0",
		worktreeID:             "workspace-0",
		containers:             make(map[string]*containerBuffer),
		containerEvents:        make(chan containerEvent, 128),
		netEvents:              make(chan []string, 1),
		shellEvents:            make(chan shellEvent, 256),
		searchEvents:           make(chan workspaceSearchEvent, 32),
		searchJobs:             make(map[string]*workspaceSearchJob),
		manEvents:              make(chan manEvent, 32),
		manJobs:                make(map[string]*manJob),
		vcEvents:               make(chan vcEvent, 32),
		vcJobs:                 make(map[string]*vcJob),
		gh:                     newGhState(),
		procRoot:               "/proc",
		procTickMs:             1000,
		procAccessMode:         "host",
		procNotify:             make(chan struct{}, 1),
		symbolEvents:           make(chan symbolEvent, 32),
		symbolJobs:             make(map[string]*symbolJob),
		dockerEvents:           make(chan dockerEvent, 32),
		dockerJobs:             make(map[string]*dockerJob),
	}
}

func jsonLineBytes(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return buf.Bytes()
}

// jsonValueBytes encodes one JSON value with the same encoder settings as
// jsonLineBytes, without the trailing line newline. Encoding each field once
// lets responses and subscriber events share the large immutable fragments.
func jsonValueBytes(v any) []byte {
	b := jsonLineBytes(v)
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b
}

func cachedViewBytes(v any) ([]byte, bool) {
	view, ok := v.(View)
	if ok && view.encodedView != nil && view.encodedView.data != nil {
		return view.encodedView.data, true
	}
	return nil, false
}

func jsonIntStrict(v *JsonVal) (int, bool) {
	if v == nil || v.Kind != JSONNumber {
		return 0, false
	}
	n, ok, _ := parseStrtolExact(v.Str)
	if !ok || int64(int(n)) != n {
		return 0, false
	}
	return int(n), true
}

func serviceRequestID(req *JsonVal) (any, string, string) {
	v := jsonGet(req, "id")
	if v == nil || v.Kind == JSONNull {
		return nil, "", ""
	}
	if v.Kind == JSONString {
		return v.Str, "", ""
	}
	if v.Kind == JSONNumber {
		return json.RawMessage(v.Str), "", ""
	}
	return nil, "invalid_id", "request id must be a string or number"
}

func SanitizeAudit(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		if b.Len()+utf8.RuneLen(r) > 128 {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func parseServiceAudit(req *JsonVal) (*auditMeta, string, string) {
	meta := &auditMeta{}
	have := false
	if v := jsonGet(req, "source"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_audit", "source must be a string"
		}
		meta.Source = SanitizeAudit(v.Str)
		have = true
	}
	if v := jsonGet(req, "actor"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_audit", "actor must be a string"
		}
		meta.Actor = SanitizeAudit(v.Str)
		have = true
	}
	if !have || (meta.Source == "" && meta.Actor == "") {
		return nil, "", ""
	}
	return meta, "", ""
}

func parseBaseSeq(req *JsonVal) (*int, string, string) {
	v := jsonGet(req, "base_seq")
	if v == nil || v.Kind == JSONNull {
		return nil, "", ""
	}
	n, ok := jsonIntStrict(v)
	if !ok || n < 0 {
		return nil, "invalid_base_seq", "base_seq must be a non-negative integer"
	}
	return &n, "", ""
}

func parseSinceSeq(req *JsonVal) (*int, string, string) {
	v := jsonGet(req, "since_seq")
	if v == nil || v.Kind == JSONNull {
		return nil, "", ""
	}
	n, ok := jsonIntStrict(v)
	if !ok || n < 0 {
		return nil, "invalid_since_seq", "since_seq must be a non-negative integer"
	}
	return &n, "", ""
}

/* ------------------------------------------------------------------------- */
/* Workspace path confinement for service file operations */

func servicePathHasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// servicePathConfined reports whether rel is syntactically safe to attempt.
// After todo 075 it no longer checks workspace-root containment: absolute
// paths, `..` and symlinks are attempted and the OS/filesystem/mounts decide
// access.
func servicePathConfined(workRoot, rel string) bool {
	return pathAttemptOK(rel)
}

// servicePathEscapes reports a syntactically invalid path attempt (NUL/control
// bytes or drive-like prefix); workspace-root escapes are no longer rejected.
func servicePathEscapes(workRoot, rel string) bool {
	return !pathAttemptOK(rel)
}

func serviceDirChild(dPath, name string) string {
	if dPath == "." || dPath == "" {
		return name
	}
	return dPath + "/" + name
}

// preflightOpenDir/preflightDirOp are no-ops after todo 075: path attempts are
// handed to the Dir handler and the OS/filesystem reports structured errors.
func (s *contextService) preflightOpenDir(req *JsonVal, id any, audit *auditMeta) bool {
	return true
}

func (s *contextService) preflightDirOp(req *JsonVal, id any, audit *auditMeta) bool {
	return true
}

/* ------------------------------------------------------------------------- */
/* Structured view */

func pointLineCol(text string, point int) (int, int) {
	length := len(text)
	if point < 0 {
		point = 0
	}
	if point > length {
		point = length
	}
	line := 0
	lineStart := 0
	for p := 0; p < point; p++ {
		if text[p] == '\n' {
			line++
			lineStart = p + 1
		}
	}
	p := lineStart
	col := 0
	for p < point && p < length {
		p = utf8CpNext(text, length, p)
		col++
	}
	return line, col
}

func buildView(core *SliceCore, seq int) View {
	return buildViewMode(core, seq, false)
}

func buildViewMode(core *SliceCore, seq int, windowed bool) View {
	cols := core.Cols
	rows := core.Rows
	bufferH := rows - 1
	if rows <= 1 {
		bufferH = 1
	}
	statusY := rows - 1
	if rows <= 1 {
		statusY = 0
	}
	curName := sliceCurrentName(core)
	haveBuf := core.Current >= 0 && core.Current < len(core.Buffers)

	var bufView *viewBuffer
	point := viewPoint{}
	if haveBuf {
		b := curBuf(core)
		var mark *int
		if b.HasMark {
			m := b.Mark
			mark = &m
		}
		bufView = &viewBuffer{
			Name:       b.Name,
			ID:         b.ID,
			Mode:       b.Mode,
			Modified:   b.Modified,
			Overwrite:  b.Overwrite,
			Point:      b.Point,
			Mark:       mark,
			MarkActive: b.HasMark && b.MarkActive,
		}
		if windowed {
			bufView.omitText = true
			bufView.FirstLine = bufferFirstLineForMode(b)
		} else {
			bufView.Text = b.text()
		}
		line, col := b.pointLineCol(b.Point)
		point = viewPoint{Offset: b.Point, Line: line, Col: col}
	}

	status := ""
	if core.Echo != "" {
		status = "echo: " + core.Echo
	} else if haveBuf {
		status = "status: " + curName
	} else {
		status = "status: (no buffer)"
	}

	var viewRows []viewRow
	var visibleLines []string
	if !windowed {
		viewRows = make([]viewRow, 0, rows)
		visibleLines = make([]string, 0, rows)
		for i := 0; i < rows; i++ {
			if rows == 1 || i == statusY {
				text, attrs := rowBuild(status, '2', cols)
				viewRows = append(viewRows, viewRow{Row: i, Kind: "status", Text: text, Attrs: attrs})
			} else {
				line := ""
				if haveBuf {
					line = curBuf(core).lineSlice(i)
				}
				text, attrs := rowBuild(line, '0', cols)
				viewRows = append(viewRows, viewRow{Row: i, Kind: "buffer", Text: text, Attrs: attrs})
				visibleLines = append(visibleLines, line)
			}
		}
	}

	cx, cy := cursorPosition(core, cols, bufferH)
	promptKind := "minibuffer"
	promptText := ""
	var search *viewSearch
	if core.PromptActive {
		promptKind = core.PromptKind
		promptText = core.PromptText
		if core.PromptKind == "search" {
			search = &viewSearch{
				Query:      core.PromptText,
				MatchStart: core.SearchMatchStart,
				MatchEnd:   core.SearchMatchEnd,
				HasMatch:   core.SearchHasMatch,
				Failed:     core.SearchFailed,
				Backward:   core.SearchBackward,
			}
		}
	}
	return View{
		Seq:  seq,
		Size: viewSize{Cols: cols, Rows: rows},
		Viewport: viewViewport{
			Cols:       cols,
			Rows:       rows,
			BufferRows: bufferH,
			StatusRow:  statusY,
			FirstLine:  0,
		},
		Buffer:       bufView,
		Point:        point,
		Cursor:       viewCursor{X: cx, Y: cy},
		Scroll:       viewScroll{X: 0, Y: 0},
		Rows:         viewRows,
		VisibleLines: visibleLines,
		Prompt:       viewPrompt{Active: core.PromptActive, Kind: promptKind, Text: promptText},
		Search:       search,
		Echo:         core.Echo,
		Modified:     sliceCurrentModified(core),
		Overwrite:    haveBuf && curBuf(core).Overwrite,
		Status:       status,
	}
}

func (s *contextService) syncContentRevisions() {
	if s.vm == nil {
		return
	}
	for _, rec := range s.vm.views {
		if rec == nil {
			continue
		}
		if rec.Kind == viewKindEditable {
			var b *Buffer
			if s.core != nil {
				for _, buf := range s.core.Buffers {
					if buf.ID == rec.BufferID {
						b = buf
						break
					}
				}
			}
			if b == nil {
				continue
			}
			// Editable content_revision advances only when the buffer's
			// actual text generation changed (edit/undo/redo/query-replace/
			// created or restored content). Cursor movement, set-point,
			// scroll, focus/tab/pane/history/attention/dir/code ops, save
			// with unchanged text, mark/echo, and rejected/no-op events
			// never bump it. A new/restored view (contentGen 0) advances
			// once on first observation of its buffer content.
			if b.textGen != rec.contentGen {
				if rec.contentRev < 1 {
					rec.contentRev = 1
				}
				rec.contentRev++
				rec.contentGen = b.textGen
			}
			if rec.contentRev < 1 {
				rec.contentRev = 1
			}
			// dirty_from_line is only meaningful while the buffer is
			// modified; save and undo back to unmodified clear it.
			if !b.Modified {
				rec.dirtyFrom = -1
			}
			continue
		}
		// Non-editable external/listing/output views track the exact
		// generation of their own derived content, not the global seq, so
		// unrelated typing/Dir/focus ops never invalidate their revision.
		var token uint64
		switch rec.Kind {
		case viewKindExternal:
			if rec.External != nil {
				token = rec.External.ensureRender(false)
			}
		case viewKindListing:
			if rec.Dir != nil {
				token = uint64(rec.Dir.Revision)
			}
		case viewKindOutput:
			if rec.Output != nil {
				token = rec.Output.contentVersion()
			}
		case viewKindMarkdown:
			if rec.Markdown != nil {
				token = uint64(rec.Markdown.Revision)
			}
		case viewKindCompare:
			token = 1
		}
		if token != rec.contentMark {
			if rec.contentRev < 1 {
				rec.contentRev = 1
			}
			rec.contentRev++
			rec.contentMark = token
		}
		if rec.contentRev < 1 {
			rec.contentRev = 1
		}
	}
}

func (s *contextService) makeSnapshot(audit *auditMeta) serviceSnapshot {
	s.syncContentRevisions()
	// Canonical state/frame texts and per-schema view payloads are built
	// lazily: a windowed view-only subscriber never triggers a legacy
	// full-text view build, and mutation responses only build the schema
	// negotiated by the requesting client.
	return serviceSnapshot{
		seq:   s.seq,
		audit: audit,
		enc:   &snapshotEncoding{},
	}
}

func (s *contextService) snapshotViewFor(snap *serviceSnapshot, windowed bool) View {
	return s.snapshotViewForConn(snap, windowed, true)
}

func (s *contextService) snapshotViewForConn(snap *serviceSnapshot, windowed bool, procGranted bool) View {
	if snap.enc == nil {
		snap.enc = &snapshotEncoding{}
	}
	enc := snap.enc
	if !procGranted {
		if windowed {
			if enc.hasWindowedNoProc {
				return enc.viewWindowedNoProc
			}
			v := s.buildServiceViewModeFor(true, false)
			vJSON := jsonValueBytes(v)
			v.encodedView = &encodedViewCache{data: vJSON}
			enc.viewWindowedNoProc = v
			enc.hasWindowedNoProc = true
			enc.viewJSONWindowedNoProc = vJSON
			return v
		}
		if enc.hasLegacyNoProc {
			return enc.viewLegacyNoProc
		}
		v := s.buildServiceViewModeFor(false, false)
		vJSON := jsonValueBytes(v)
		v.encodedView = &encodedViewCache{data: vJSON}
		enc.viewLegacyNoProc = v
		enc.hasLegacyNoProc = true
		enc.viewJSONLegacyNoProc = vJSON
		return v
	}
	if windowed {
		if enc.hasWindowed {
			return enc.viewWindowed
		}
		v := s.buildServiceViewModeFor(true, true)
		vJSON := jsonValueBytes(v)
		v.encodedView = &encodedViewCache{data: vJSON}
		enc.viewWindowed = v
		enc.hasWindowed = true
		enc.viewJSONWindowed = vJSON
		return v
	}
	if enc.hasLegacy {
		return enc.viewLegacy
	}
	v := s.buildServiceViewModeFor(false, true)
	vJSON := jsonValueBytes(v)
	v.encodedView = &encodedViewCache{data: vJSON}
	enc.viewLegacy = v
	enc.hasLegacy = true
	enc.viewJSONLegacy = vJSON
	return v
}

func (s *contextService) snapView(snap *serviceSnapshot) View {
	windowed := s.cur != nil && s.cur.windowed
	granted := true
	if s.cur != nil {
		granted = s.cur.processesGranted
	} else {
		granted = s.procAccessMode != "off"
	}
	return s.snapshotViewForConn(snap, windowed, granted)
}

func (s *contextService) ensureSnapshotText(snap *serviceSnapshot) {
	if snap.textReady {
		return
	}
	snap.state = sxAstToText(buildState(s.core))
	snap.frame = sxAstToText(buildFrame(s.core))
	snap.textReady = true
}

func (s *contextService) snapshotViewJSON(snap *serviceSnapshot, windowed bool) []byte {
	return s.snapshotViewJSONForConn(snap, windowed, true)
}

func (s *contextService) snapshotViewJSONForConn(snap *serviceSnapshot, windowed bool, procGranted bool) []byte {
	if snap.enc == nil {
		snap.enc = &snapshotEncoding{}
	}
	enc := snap.enc
	if !procGranted {
		if windowed {
			if enc.viewJSONWindowedNoProc == nil {
				_ = s.snapshotViewForConn(snap, true, false)
			}
			return enc.viewJSONWindowedNoProc
		}
		if enc.viewJSONLegacyNoProc == nil {
			_ = s.snapshotViewForConn(snap, false, false)
		}
		return enc.viewJSONLegacyNoProc
	}
	if windowed {
		if enc.viewJSONWindowed == nil {
			_ = s.snapshotViewForConn(snap, true, true)
		}
		return enc.viewJSONWindowed
	}
	if enc.viewJSONLegacy == nil {
		_ = s.snapshotViewForConn(snap, false, true)
	}
	return enc.viewJSONLegacy
}

func (s *contextService) snapshotViewDeltaJSONForConn(snap *serviceSnapshot, procGranted bool, viewID string) ([]byte, bool) {
	if snap.enc == nil {
		snap.enc = &snapshotEncoding{}
	}
	enc := snap.enc
	if enc.deltaViewBuilt && enc.deltaProcGranted == procGranted {
		return enc.deltaViewJSON, enc.deltaViewOK
	}
	enc.deltaViewBuilt = true
	enc.deltaProcGranted = procGranted
	enc.deltaViewOK = false
	delta, ok := s.buildServiceViewDelta(snap.seq, viewID, procGranted)
	if ok == false {
		return nil, false
	}
	enc.deltaViewJSON = jsonValueBytes(delta)
	enc.deltaViewOK = true
	return enc.deltaViewJSON, true
}

func (s *contextService) eventLine(sub *subscriber, snap *serviceSnapshot) []byte {
	enc := snap.enc
	if enc == nil {
		enc = &snapshotEncoding{}
		snap.enc = enc
	}
	subProcGranted := true
	if sub.owner != nil {
		subProcGranted = sub.owner.processesGranted
	}
	var viewJSON []byte
	var deltaJSON []byte
	if sub.viewDeltas && sub.windowed && snap.deltaViewID != "" {
		if dj, ok := s.snapshotViewDeltaJSONForConn(snap, subProcGranted, snap.deltaViewID); ok {
			deltaJSON = dj
		}
	}
	if deltaJSON == nil {
		viewJSON = s.snapshotViewJSONForConn(snap, sub.windowed, subProcGranted)
	}
	if !sub.viewOnlyEvents {
		s.ensureSnapshotText(snap)
		if enc.stateJSON == nil {
			enc.stateJSON = jsonValueBytes(snap.state)
		}
		if enc.frameJSON == nil {
			enc.frameJSON = jsonValueBytes(snap.frame)
		}
	}
	if snap.audit != nil && !enc.auditDone {
		enc.auditJSON = jsonValueBytes(snap.audit)
		enc.auditDone = true
	}
	subJSON := jsonValueBytes(sub.id)
	payloadLen := len(viewJSON)
	if deltaJSON != nil {
		payloadLen = len(deltaJSON)
	}
	size := 2 + len(enc.auditJSON) + len(enc.stateJSON) + len(enc.frameJSON) +
		payloadLen + len(subJSON) + 96
	b := make([]byte, 0, size)
	b = append(b, '{')
	if snap.audit != nil {
		b = append(b, "\"audit\":"...)
		b = append(b, enc.auditJSON...)
		b = append(b, ',')
	}
	b = append(b, "\"event\":\"update\""...)
	if !sub.viewOnlyEvents {
		b = append(b, ",\"frame\":"...)
		b = append(b, enc.frameJSON...)
	}
	b = append(b, ",\"seq\":"...)
	b = strconv.AppendInt(b, int64(snap.seq), 10)
	if !sub.viewOnlyEvents {
		b = append(b, ",\"state\":"...)
		b = append(b, enc.stateJSON...)
	}
	b = append(b, ",\"subscriber\":"...)
	b = append(b, subJSON...)
	b = append(b, ",\"type\":\"event\",\"v\":"...)
	b = strconv.AppendInt(b, int64(ServiceProtocolVer), 10)
	if deltaJSON != nil {
		b = append(b, ",\"view_delta\":"...)
		b = append(b, deltaJSON...)
	} else {
		b = append(b, ",\"view\":"...)
		b = append(b, viewJSON...)
	}
	b = append(b, '}', '\n')
	return b
}

func (s *contextService) extEventCh() <-chan struct{} {
	if s.extEvents == nil {
		return nil
	}
	return s.extEvents.notify
}

func (s *contextService) publishExcept(snap serviceSnapshot, exclude *clientState) {
	if len(s.subscribers) == 0 {
		return
	}
	needText := false
	for _, sub := range s.subscribers {
		if exclude != nil && sub.owner == exclude {
			continue
		}
		if !sub.viewOnlyEvents {
			needText = true
			break
		}
	}
	if needText {
		s.ensureSnapshotText(&snap)
	}
	for _, sub := range s.subscribers {
		if exclude != nil && sub.owner == exclude {
			continue
		}
		line := s.eventLine(sub, &snap)
		sub.enqueue(line)
	}
}

func (s *contextService) publish(snap serviceSnapshot) {
	s.publishExcept(snap, nil)
}

// publishAfterViewResponse publishes an update after a synchronous response
// that already carried the authoritative view. Windowed window clients do not
// need the same full snapshot echoed back as a second update event; other
// subscribers still receive it.
func (s *contextService) publishAfterViewResponse(snap serviceSnapshot, audit *auditMeta) {
	if s.cur != nil && s.cur.windowed && audit != nil &&
		audit.Source == "window" && audit.Actor == "window" {
		s.publishExcept(snap, s.cur)
		return
	}
	s.publish(snap)
}

/* ------------------------------------------------------------------------- */
/* Responses */

func (s *contextService) respond(id any, fields map[string]any, audit *auditMeta) {
	s.respondTo(s.cur, id, fields, audit)
}

func (s *contextService) respondTo(c *clientState, id any, fields map[string]any, audit *auditMeta) {
	m := make(map[string]any, len(fields)+4)
	for k, v := range fields {
		m[k] = v
	}
	m["v"] = ServiceProtocolVer
	m["type"] = "response"
	m["id"] = id
	m["seq"] = s.seq
	if audit != nil && (audit.Source != "" || audit.Actor != "") {
		m["audit"] = audit
	}
	if c == nil || c.ioc == nil {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]byte, 0, 128)
	out = append(out, '{')
	for i, k := range keys {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, jsonValueBytes(k)...)
		out = append(out, ':')
		if raw, ok := cachedViewBytes(m[k]); ok {
			out = append(out, raw...)
		} else {
			out = append(out, jsonValueBytes(m[k])...)
		}
	}
	out = append(out, '}', '\n')
	_ = c.ioc.writeResponse(out)
}

func (s *contextService) respondError(id any, code, message string, audit *auditMeta, extra map[string]any) {
	fields := map[string]any{
		"ok":    false,
		"code":  code,
		"error": TruncBytes(message, 255),
	}
	for k, v := range extra {
		fields[k] = v
	}
	s.respond(id, fields, audit)
}

func (s *contextService) respondConflict(id any, base int, audit *auditMeta) {
	snap := s.makeSnapshot(nil)
	// Legacy v1 clients keep the full canonical state/frame conflict payload.
	// Negotiated windowed/view-only connections get the current negotiated
	// view only: their conflicts are retry/rebase signals, and on large files
	// materializing/transmitting canonical state+frame would defeat the
	// bounded view contract. No mutation or seq bump happens on conflict.
	bound := s.cur != nil && (s.cur.windowed || s.cur.viewOnlyEvents)
	fields := map[string]any{
		"ok":          false,
		"code":        "conflict",
		"error":       fmt.Sprintf("base_seq %d is stale; current seq is %d", base, s.seq),
		"base_seq":    base,
		"current_seq": s.seq,
		"view":        s.snapView(&snap),
	}
	if bound {
		fields["state_omitted"] = true
		fields["frame_omitted"] = true
	} else {
		s.ensureSnapshotText(&snap)
		fields["state"] = snap.state
		fields["frame"] = snap.frame
	}
	s.respond(id, fields, audit)
}

/* ------------------------------------------------------------------------- */
/* Request handling */

func serviceEnvelopeCheck(req *JsonVal) (string, string) {
	v := jsonGet(req, "v")
	if v == nil || v.Kind == JSONNull {
		return "", ""
	}
	n, ok := jsonIntStrict(v)
	if !ok {
		return "invalid_request", "v must be integer 1"
	}
	if n != ServiceProtocolVer {
		return "unsupported_version", fmt.Sprintf("unsupported envelope version: %d (supported: 1)", n)
	}
	return "", ""
}

// parseHelloViewCapabilities negotiates additive view capabilities. Legacy
// hello requests (no capabilities/view_schema) keep view_schema 1 unchanged.
func parseHelloViewCapabilities(req *JsonVal) (windowed, viewOnly, procRequested bool, code, errMsg string) {
	if v := jsonGet(req, "view_schema"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || (n != 1 && n != 2) {
			return false, false, false, "invalid_request", "view_schema must be 1 or 2"
		}
		if n == 2 {
			windowed = true
		}
	}
	if v := jsonGet(req, "capabilities"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONArray {
			return false, false, false, "invalid_request", "capabilities must be an array of strings"
		}
		for _, it := range v.Items {
			if it == nil || it.Kind != JSONString {
				return false, false, false, "invalid_request", "capabilities must be an array of strings"
			}
			switch it.Str {
			case viewCapabilityWindow:
				windowed = true
			case viewCapabilityEvents:
				viewOnly = true
			case "processes":
				procRequested = true
			}
		}
	}
	return windowed, viewOnly, procRequested, "", ""
}

func (s *contextService) handleHello(req *JsonVal, id any, audit *auditMeta) {
	if proto := jsonGet(req, "protocol"); proto != nil && proto.Kind != JSONNull {
		if proto.Kind != JSONString {
			s.respondError(id, "invalid_request", "protocol must be a string", audit, nil)
			return
		}
		if proto.Str != serviceProtocolName {
			s.respondError(id, "unsupported_protocol",
				fmt.Sprintf("unsupported protocol: %s (supported: %s)", proto.Str, serviceProtocolName),
				audit, map[string]any{"supported_protocols": []string{serviceProtocolName}})
			return
		}
	}
	verVal := jsonGet(req, "protocol_version")
	if verVal == nil || verVal.Kind == JSONNull {
		verVal = jsonGet(req, "version")
	}
	if verVal == nil || verVal.Kind == JSONNull {
		s.respondError(id, "invalid_request", "hello needs an integer protocol_version", audit, nil)
		return
	}
	ver, ok := jsonIntStrict(verVal)
	if !ok {
		s.respondError(id, "invalid_request", "protocol_version must be an integer", audit, nil)
		return
	}
	if ver != ServiceProtocolVer {
		extra := map[string]any{"supported_versions": []int{ServiceProtocolVer}}
		if ver == 0 {
			extra["legacy_v0"] = map[string]any{
				"flag": "--protocol-version 0",
				"note": "M2-T0 legacy JSONL op requests; default for --protocol stdio",
			}
		}
		s.respondError(id, "unsupported_version",
			fmt.Sprintf("unsupported protocol_version: %d (supported: %d)", ver, ServiceProtocolVer),
			audit, extra)
		return
	}
	if s.requireToken {
		tok := jsonGet(req, "token")
		if tok == nil || tok.Kind == JSONNull || (tok.Kind == JSONString && tok.Str == "") {
			s.respondError(id, "auth_required", "hello needs a capability token", audit, nil)
			if s.cur != nil {
				s.cur.closeAfter = true
			}
			return
		}
		if tok.Kind != JSONString {
			s.respondError(id, "invalid_request", "token must be a string", audit, nil)
			if s.cur != nil {
				s.cur.closeAfter = true
			}
			return
		}
		if subtle.ConstantTimeCompare([]byte(tok.Str), []byte(s.authToken)) != 1 {
			s.respondError(id, "auth_failed", "invalid capability token", audit, nil)
			if s.cur != nil {
				s.cur.closeAfter = true
			}
			return
		}
	}
	requestedRole := s.role
	if role := jsonGet(req, "role"); role != nil && role.Kind != JSONNull {
		if role.Kind != JSONString {
			s.respondError(id, "invalid_request", "role must be a string", audit, nil)
			return
		}
		requestedRole = role.Str
	}
	if !KnownRole(requestedRole) {
		s.respondError(id, "role_mismatch",
			fmt.Sprintf("unknown role %q (roles: read-only, edit, command)", requestedRole),
			audit, map[string]any{"role": s.role, "allowed_roles": rolesUpTo(s.role)})
		return
	}
	if s.cur != nil && s.cur.strictRole {
		if requestedRole != s.role {
			s.respondError(id, "role_mismatch",
				fmt.Sprintf("requested role %q does not match context role %q", requestedRole, s.role),
				audit, map[string]any{"role": s.role})
			return
		}
	} else if roleRank(requestedRole) > roleRank(s.role) {
		s.respondError(id, "role_mismatch",
			fmt.Sprintf("requested role %q exceeds service role %q", requestedRole, s.role),
			audit, map[string]any{"role": s.role, "allowed_roles": rolesUpTo(s.role)})
		return
	}
	windowed, viewOnly, procRequested, capCode, capErr := parseHelloViewCapabilities(req)
	procActionsRequested := helloRequestsProcessActions(req)
	mdRequested := false
	builtinRequested := false
	dockerRequested := false
	aptRequested := false
	viewDeltasRequested := false
	if cv := jsonGet(req, "capabilities"); cv != nil && cv.Kind == JSONArray {
		for _, it := range cv.Items {
			if it != nil && it.Kind == JSONString {
				switch it.Str {
				case "markdown":
					mdRequested = true
				case "builtin-buffers":
					builtinRequested = true
				case "docker":
					dockerRequested = true
				case "apt":
					aptRequested = true
				case viewCapabilityDeltas:
					viewDeltasRequested = true
				}
			}
		}
	}
	if capErr != "" {
		s.respondError(id, capCode, capErr, audit, nil)
		return
	}
	hostTokenOK := false
	if hv := jsonGet(req, "host_token"); hv != nil && hv.Kind == JSONString && s.hostToken != "" {
		if subtle.ConstantTimeCompare([]byte(hv.Str), []byte(s.hostToken)) == 1 {
			hostTokenOK = true
		}
	}
	transport := "stdio"
	if s.cur != nil && s.cur.transport != "" {
		transport = s.cur.transport
	}
	lspGranted := roleRank(requestedRole) >= 2 &&
		(transport == "stdio" || (hostTokenOK && s.hostToken != ""))
	dockerGranted := s.dockerGrantFor(requestedRole, transport, dockerRequested, hostTokenOK)
	aptGranted := s.aptGrantFor(requestedRole, transport, aptRequested, hostTokenOK)
	if s.cur != nil {
		s.cur.role = requestedRole
		s.cur.windowed = windowed
		s.cur.viewOnlyEvents = viewOnly
		s.cur.viewDeltas = viewDeltasRequested && windowed
		s.cur.procRequested = procRequested
		s.cur.procHostTokenOK = hostTokenOK
		s.cur.processesGranted = s.processesGrantFor(requestedRole, s.cur.transport, procRequested, hostTokenOK)
		s.cur.procActionsRequested = procActionsRequested
		s.cur.procActionsGranted = s.processActionsGrantFor(requestedRole, s.cur.transport, procActionsRequested, hostTokenOK)
		s.cur.dockerRequested = dockerRequested
		s.cur.dockerGranted = dockerGranted
		s.cur.aptRequested = aptRequested
		s.cur.aptGranted = aptGranted
		s.cur.symbolLspGranted = lspGranted
		s.cur.ready = true
	}
	s.ready = true
	// Startup is a debounced hint to warm/maintain the owned workspace-search
	// FTS index in the background (no-op without a safe runtimeDir/work root or
	// with CGO disabled).
	s.workspaceSearchWarmKick(wsWarmReasonStartup)
	authMode := "none"
	if s.requireToken {
		authMode = "token"
	}
	granted := s.cur != nil && s.cur.processesGranted
	actionsGranted := s.cur != nil && s.cur.procActionsGranted
	dockerAccessGranted := s.cur != nil && s.cur.dockerGranted
	aptAccessGranted := s.cur != nil && s.cur.aptGranted
	negotiated := []string{}
	if windowed {
		negotiated = append(negotiated, viewCapabilityWindow)
	}
	if viewOnly {
		negotiated = append(negotiated, viewCapabilityEvents)
	}
	if procRequested && granted {
		negotiated = append(negotiated, "processes")
	}
	if procActionsRequested && actionsGranted {
		negotiated = append(negotiated, processActionsCapability)
	}
	if dockerRequested && dockerAccessGranted {
		negotiated = append(negotiated, "docker")
	}
	if aptRequested && aptAccessGranted {
		negotiated = append(negotiated, "apt")
	}
	if builtinRequested {
		negotiated = append(negotiated, "builtin-buffers")
	}
	schema := 1
	if windowed {
		schema = 2
	}
	caps := append([]string(nil), serviceCapabilities...)
	if lspGranted && s.symbolLSPAdvertised() {
		caps = append(caps, "symbol-lsp")
	}
	if s.supervisor != nil && s.supervisor.available() {
		caps = append(caps, "code-containers")
	}
	surfaceKinds := []string{viewKindEditable, viewKindExternal, viewKindListing, viewKindOutput}
	if builtinRequested || !procRequested {
		// Advertised by default (and when requested); omitted for legacy
		// capabilities:["processes"]-only hello so the committed processes
		// trace fixture stays byte-identical. Appended before markdown/
		// processes so processes stays last for that legacy negotiation.
		surfaceKinds = append(surfaceKinds, viewKindBuiltin)
	}
	if !procRequested || mdRequested {
		surfaceKinds = append(surfaceKinds, viewKindMarkdown)
		surfaceKinds = append(surfaceKinds, viewKindCompare)
	}
	surfaceKinds = append(surfaceKinds, viewKindProcesses)
	fields := map[string]any{
		"ok":                     true,
		"protocol":               serviceProtocolName,
		"protocol_version":       ServiceProtocolVer,
		"context":                map[string]any{"id": s.contextID, "role": requestedRole, "max_role": s.role, "transport": transport},
		"auth":                   authMode,
		"allowed_roles":          rolesUpTo(s.role),
		"capabilities":           caps,
		"denied_capabilities":    deniedServiceCapabilities,
		"surface_kinds":          surfaceKinds,
		"processes_access":       map[string]any{"mode": s.procAccessMode, "granted": granted},
		"process_actions_access": map[string]any{"granted": actionsGranted},
		"docker_access": map[string]any{
			"granted": dockerAccessGranted,
			"actions": []string{"list", "details", "cancel"},
			"stop": map[string]any{
				"granted": false, "policy": "deferred", "reason": "owner_approval_required",
			},
		},
		"apt_access": map[string]any{
			"granted":          aptAccessGranted,
			"actions":          []string{"search", "info", "contents", "install", "remove"},
			"mutating_actions": []string{"install", "remove"},
			"host_window_only": true,
		},
		"view_schema":           schema,
		"reserved_ops":          reservedServiceOps,
		"subscribe_queue_bound": s.queueBound,
		"legacy_v0": map[string]any{
			"flag": "--protocol-version 0",
			"note": "M2-T0 legacy JSONL op requests; default for --protocol stdio",
		},
	}
	if len(negotiated) > 0 {
		fields["negotiated_capabilities"] = negotiated
		fields["view_schema_supported"] = []int{1, 2}
	}
	StageMark("hello")
	s.respond(id, fields, audit)
}

func (s *contextService) precondition(req *JsonVal, id any, audit *auditMeta) bool {
	base, code, errMsg := parseBaseSeq(req)
	if errMsg != "" {
		s.respondError(id, code, errMsg, audit, nil)
		return false
	}
	if base != nil && *base != s.seq {
		s.respondConflict(id, *base, audit)
		return false
	}
	return true
}

func (s *contextService) applyMutation(req *JsonVal, id any, audit *auditMeta, ev SliceEvent) {
	if !s.precondition(req, id, audit) {
		return
	}
	oldCur := s.core.Current
	oldBufs := len(s.core.Buffers)
	oldFocus := ""
	oldViews := 0
	oldPaneView := ""
	deltaRec := (*serviceViewRec)(nil)
	if s.vm != nil {
		oldFocus = s.vm.focus
		oldViews = len(s.vm.views)
		if ap := s.vm.activePaneState(); ap != nil {
			oldPaneView = ap.View
		}
		if s.cur != nil && s.cur.windowed && s.cur.viewDeltas &&
			ev.Type == SLICE_EVENT_TYPE && !s.core.PromptActive {
			if rec := s.vm.byID[oldFocus]; rec != nil &&
				rec.Kind == viewKindEditable && oldPaneView == rec.ID {
				deltaRec = rec
			}
		}
	}
	oldGens := make(map[int]int, len(s.core.Buffers))
	for _, b := range s.core.Buffers {
		oldGens[b.ID] = b.textGen
	}
	var res SliceResult
	res.SkipTextDiffs = true
	if !sliceApply(s.core, ev, &res) {
		msg := res.Error
		if msg == "" {
			msg = "event failed"
		}
		code := "event_failed"
		if res.ErrorCode != "" {
			code = res.ErrorCode
		}
		s.respondError(id, code, msg, audit, nil)
		return
	}
	if ev.Type == SLICE_EVENT_OPEN ||
		(ev.Type == SLICE_EVENT_COMMAND && ev.S1 == "open") {
		if b := curBuf(s.core); b != nil {
			s.ensureFileBaseline(b)
		}
	}
	if isSaveEvent(ev) {
		if b := curBuf(s.core); b != nil {
			if target, ok := saveEventTarget(s.core, ev); ok &&
				s.saveTargetMatchesBuffer(b, target) {
				s.refreshFileBaseline(b)
			}
		}
	}
	changedCur := s.core.Current != oldCur || len(s.core.Buffers) != oldBufs
	if s.vm != nil {
		s.vm.syncEditableViews(s.core, changedCur)
		// Dirty-line hint: update only when an existing buffer's text
		// generation actually changed in this event (edit/undo/redo/
		// query-replace). The hint is the 0-based line of the edit start
		// offset (b.lastEditLine); cursor movement/scroll/focus/tab/pane/
		// save/mark/echo/no-op/rejected events never update it. Buffer
		// creation/restore opens are not edits and keep dirtyFrom unset.
		for _, b := range s.core.Buffers {
			oldGen, existed := oldGens[b.ID]
			if !existed || b.textGen == oldGen {
				continue
			}
			for _, rec := range s.vm.views {
				if rec == nil || rec.Kind != viewKindEditable || rec.BufferID != b.ID {
					continue
				}
				if b.Modified {
					rec.dirtyFrom = b.lastEditLine
				} else {
					rec.dirtyFrom = -1
				}
			}
		}
	}
	s.seq++
	otherSubscribers := false
	for _, sub := range s.subscribers {
		if sub.owner != s.cur {
			otherSubscribers = true
			break
		}
	}
	if deltaRec != nil && !otherSubscribers && s.vm != nil &&
		s.vm.focus == oldFocus && len(s.vm.views) == oldViews &&
		s.core.Current == oldCur && len(s.core.Buffers) == oldBufs &&
		!s.core.PromptActive && !s.core.SearchActive {
		if ap := s.vm.activePaneState(); ap != nil && ap.View == deltaRec.ID {
			s.syncContentRevisions()
			_, viewports, scrolls := s.vm.buildLayout(s.core)
			entry, ok := s.vm.buildSurfaceViewModeForServiceOne(
				s.core, viewports, scrolls, true, true, s.procAccessMode,
				s, deltaRec.ID)
			if ok {
				fields := map[string]any{
					"ok": true,
					"view_delta": map[string]any{
						"seq": s.seq, "entry": entry,
					},
				}
				if res.ClipboardAction != "" {
					fields["clipboard"] = map[string]any{
						"action": res.ClipboardAction,
						"text":   res.Clipboard,
						"bytes":  len(res.Clipboard),
					}
				}
				s.respond(id, fields, audit)
				return
			}
		}
	}
	snap := s.makeSnapshot(audit)
	fields := map[string]any{"ok": true, "view": s.snapView(&snap)}
	if ev.Type == SLICE_EVENT_RESIZE && audit != nil &&
		audit.Source == "window" && audit.Actor == "window" &&
		len(s.windowPrompts) > 0 {
		/* The host combines its initial window resize with the first view
		 * request; keep the window-only restore drafts attached to that
		 * combined view response just like a plain `view` op. */
		fields["window_prompts"] = s.windowPromptsSlice()
	}
	if res.ClipboardAction != "" {
		fields["clipboard"] = map[string]any{
			"action": res.ClipboardAction,
			"text":   res.Clipboard,
			"bytes":  len(res.Clipboard),
		}
	}
	s.respond(id, fields, audit)
	s.publishAfterViewResponse(snap, audit)
}

func (s *contextService) handleSubscribe(req *JsonVal, id any, audit *auditMeta) {
	since, code, errMsg := parseSinceSeq(req)
	if errMsg != "" {
		s.respondError(id, code, errMsg, audit, nil)
		return
	}
	if since != nil && *since > s.seq {
		s.respondError(id, "invalid_since_seq",
			fmt.Sprintf("since_seq %d is ahead of current seq %d", *since, s.seq),
			audit, map[string]any{"since_seq": *since, "current_seq": s.seq})
		return
	}
	subID := fmt.Sprintf("sub-%d", s.nextSubID)
	s.nextSubID++
	sub := newSubscriber(subID, s.cur.ioc, s.queueBound)
	sub.owner = s.cur
	sub.windowed = s.cur.windowed
	sub.viewOnlyEvents = s.cur.viewOnlyEvents
	sub.viewDeltas = s.cur.viewDeltas
	s.subscribers = append(s.subscribers, sub)
	if sub.owner != nil && sub.owner.processesGranted {
		s.procSubscriberAdded()
	}
	fields := map[string]any{
		"ok":          true,
		"subscriber":  subID,
		"queue_bound": s.queueBound,
	}
	if since != nil {
		fields["since_seq"] = *since
	}
	if sub.viewOnlyEvents || sub.windowed {
		fields["view_schema"] = 1
		if sub.windowed {
			fields["view_schema"] = 2
		}
		fields["view_only_events"] = sub.viewOnlyEvents
	}
	s.respond(id, fields, audit)
	if since == nil || *since < s.seq {
		snap := s.makeSnapshot(nil)
		if !sub.viewOnlyEvents {
			s.ensureSnapshotText(&snap)
		}
		sub.enqueue(s.eventLine(sub, &snap))
	}
}

func (s *contextService) handleServiceRequest(req *JsonVal, id any, audit *auditMeta) {
	opVal := jsonGet(req, "op")
	if opVal == nil {
		s.respondError(id, "invalid_request", "missing op", audit, nil)
		return
	}
	if opVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "op must be a string", audit, nil)
		return
	}
	op := opVal.Str
	if op == "hello" {
		s.handleHello(req, id, audit)
		return
	}
	if s.cur == nil || !s.cur.ready {
		s.respondError(id, "hello_required", "hello must be negotiated before op "+op, audit, nil)
		return
	}
	if isReservedServiceOp(op) {
		s.respondError(id, "not_implemented", "op "+op+" is reserved", audit,
			map[string]any{"reserved": true, "reserved_ops": reservedServiceOps})
		return
	}
	switch op {
	case "state", "view", "view-range", "view-point", "outline", "open", "apply", "save", "save-as", "save-all", "revert-buffer", "close-buffer", "subscribe", "lifecycle", "quit",
		"restore-save", "open-file", "focus", "tab", "pane", "history", "view-scroll",
		"open-dir", "dir", "code-prompt", "code-steer", "code-interrupt",
		"code-permission", "code-question", "code-session", "code-row", "code-config", "attention", "code-mounts", "bury",
		"shell-run", "shell-interrupt", "shell-error", "shell-open", "shell-input", "shell-stdin",
		"workspace-search", "workspace-search-cancel", "search-open",
		"man", "man-cancel", "vc", "vc-cancel", "samples-open", "goto-home", "goto-definition",
		"symbol-at-point", "definition", "references", "workspace-symbol", "symbol-cancel",
		"top", "processes", "cuts", "insert-cut", "markdown", "markdown-link", "builtin", "docker", "apt", "compare", "window-prompt", "view-inset":
		if !opAllowsRole(s.cur.role, op) {
			s.respondError(id, "capability_denied",
				fmt.Sprintf("role %q cannot use op %q", s.cur.role, op), audit,
				map[string]any{"role": s.cur.role, "op": op})
			return
		}
	default:
		s.respondError(id, "unknown_op",
			fmt.Sprintf("unknown op: %s", TruncBytes(op, 159)), audit, nil)
		return
	}
	if op == "top" || op == "processes" {
		if s.cur == nil || !s.cur.processesGranted {
			respondProcessesDenied(s, id, audit, op)
			return
		}
	}
	if (op == "open-dir" || op == "dir" || op == "goto-home" ||
		(op == "close-buffer" && s.closeBufferNeedsDirQueue(req)) ||
		op == "restore-save") && s.dirPending != nil {
		if len(s.dirQueued) >= dirAsyncQueueBound {
			s.respondError(id, "queue_full", "directory request queue is full", audit,
				map[string]any{"no_mutation": true, "queue_bound": dirAsyncQueueBound})
			return
		}
		s.dirQueued = append(s.dirQueued, dirQueuedRequest{client: s.cur, req: req, id: id, audit: audit})
		return
	}
	switch op {
	case "state":
		snap := s.makeSnapshot(nil)
		s.ensureSnapshotText(&snap)
		s.respond(id, map[string]any{
			"ok":    true,
			"state": snap.state,
			"frame": snap.frame,
			"view":  s.snapView(&snap),
		}, audit)
	case "view":
		StageMark("view")
		windowed := s.cur != nil && s.cur.windowed
		granted := true
		if s.cur != nil {
			granted = s.cur.processesGranted
		} else {
			granted = s.procAccessMode != "off"
		}
		v := s.buildServiceViewModeFor(windowed, granted)
		vJSON := jsonValueBytes(v)
		v.encodedView = &encodedViewCache{data: vJSON}
		fields := map[string]any{"ok": true, "view": v}
		if audit != nil && audit.Source == "window" && audit.Actor == "window" && len(s.windowPrompts) > 0 {
			fields["window_prompts"] = s.windowPromptsSlice()
		}
		s.respond(id, fields, audit)
	case "view-inset":
		s.handleViewInset(req, id, audit)
	case "view-range":
		s.handleViewRange(req, id, audit)
	case "view-point":
		s.handleViewPoint(req, id, audit)
	case "outline":
		s.handleOutline(req, id, audit)
	case "open":
		path := jsonGet(req, "path")
		if path == nil || path.Kind != JSONString {
			s.respondError(id, "invalid_request", "open needs a string path", audit, nil)
			return
		}
		node := sxList()
		sxAddAtom(node, "open")
		sxAddString(node, path.Str)
		ev, evErr := eventFromNode(node)
		if evErr != "" {
			s.respondError(id, "invalid_event", evErr, audit, nil)
			return
		}
		s.applyMutation(req, id, audit, ev)
	case "apply":
		event := jsonGet(req, "event")
		if event == nil {
			s.respondError(id, "invalid_request", "apply needs event", audit, nil)
			return
		}
		node, errMsg := eventNodeFromJSON(event)
		if node == nil {
			if errMsg == "" {
				errMsg = "invalid event"
			}
			s.respondError(id, "invalid_event", errMsg, audit, nil)
			return
		}
		ev, evErr := eventFromNode(node)
		if evErr != "" {
			s.respondError(id, "invalid_event", evErr, audit, nil)
			return
		}
		if ev.Type == SLICE_EVENT_INJECT {
			kind := ev.S1
			s.respondError(id, "capability_denied",
				fmt.Sprintf("inject %s is denied by default (no shell/LSP/clipboard capability)", kind),
				audit, map[string]any{"role": s.cur.role, "capability": kind})
			return
		}
		// Apply targets an explicitly named shell/compile output view when a
		// `view` field is supplied, else the focused view. Interactive Shell/Apt
		// output views are editable transient buffers; non-interactive
		// shell/compile output views accept read-only point/mark/copy navigation
		// only and reject edits as read_only_view.
		if v := jsonGet(req, "view"); v != nil && v.Kind == JSONString && v.Str != "" {
			if rec := s.vm.byID[v.Str]; rec != nil &&
				rec.Kind == viewKindOutput && rec.Output != nil &&
				!windowGlobalEvent(ev) {
				if outputEditableSurface(rec) {
					s.handleOutputApply(req, id, audit, ev, rec)
				} else {
					s.handleOutputReadOnlyApply(req, id, audit, ev, rec)
				}
				return
			}
		}
		if rec := s.focusedNonEditable(); rec != nil && !windowGlobalEvent(ev) {
			if rec.Kind == viewKindOutput && rec.Output != nil {
				if outputEditableSurface(rec) {
					s.handleOutputApply(req, id, audit, ev, rec)
				} else {
					s.handleOutputReadOnlyApply(req, id, audit, ev, rec)
				}
				return
			}
			s.respondReadOnlyView(id, audit, rec, "apply")
			return
		}
		if isSaveEvent(ev) {
			if !s.precondition(req, id, audit) {
				return
			}
			overwrite, ovCode, ovMsg := parseOverwriteOption(req)
			if ovCode != "" {
				s.respondError(id, ovCode, ovMsg, audit, nil)
				return
			}
			if !s.checkSaveConflict(ev, overwrite, id, audit) {
				return
			}
		}
		s.applyMutation(req, id, audit, ev)
	case "save":
		path := jsonGet(req, "path")
		if path != nil && path.Kind != JSONString {
			s.respondError(id, "invalid_request", "save path must be a string", audit, nil)
			return
		}
		if rec := s.focusedNonEditable(); rec != nil {
			if rec.Kind == viewKindOutput && rec.Output != nil {
				if outputEditableSurface(rec) {
					s.respondNotFileBuffer(id, audit, rec, "save")
				} else {
					s.respondReadOnlyView(id, audit, rec, "save")
				}
				return
			}
			s.respondReadOnlyView(id, audit, rec, "save")
			return
		}
		overwrite, ovCode, ovMsg := parseOverwriteOption(req)
		if ovCode != "" {
			s.respondError(id, ovCode, ovMsg, audit, nil)
			return
		}
		node := sxList()
		sxAddAtom(node, "save")
		if path != nil {
			sxAddString(node, path.Str)
		}
		ev, evErr := eventFromNode(node)
		if evErr != "" {
			s.respondError(id, "invalid_event", evErr, audit, nil)
			return
		}
		if !s.precondition(req, id, audit) {
			return
		}
		if !s.checkSaveConflict(ev, overwrite, id, audit) {
			return
		}
		s.applyMutation(req, id, audit, ev)
	case "save-as":
		s.handleSaveAs(req, id, audit)
	case "save-all":
		s.handleSaveAll(req, id, audit)
	case "revert-buffer":
		s.handleRevertBuffer(req, id, audit)
	case "close-buffer":
		s.handleCloseBuffer(req, id, audit)
	case "open-file":
		if pv := jsonGet(req, "path"); pv != nil && pv.Kind == JSONString &&
			!pathAttemptOK(pv.Str) {
			s.respondError(id, "invalid_request",
				confinedPathError("invalid open-file path", pv.Str), audit, nil)
			return
		}
		s.handleOpenFile(req, id, audit)
	case "focus":
		s.handleFocus(req, id, audit)
	case "bury":
		s.handleBury(req, id, audit)
	case "tab":
		s.handleTab(req, id, audit)
	case "pane":
		s.handlePane(req, id, audit)
	case "history":
		s.handleHistory(req, id, audit)
	case "view-scroll":
		s.handleViewScroll(req, id, audit)
	case "open-dir":
		if !s.preflightOpenDir(req, id, audit) {
			return
		}
		s.handleOpenDir(req, id, audit)
	case "top":
		s.handleTop(req, id, audit)
	case "processes":
		s.handleProcessesOp(req, id, audit)
	case "builtin":
		s.handleBuiltin(req, id, audit)
	case "cuts":
		s.handleCutsOp(req, id, audit)
	case "insert-cut":
		s.handleInsertCutOp(req, id, audit)
	case "samples-open":
		s.handleSamplesOpen(req, id, audit)
	case "goto-home":
		s.handleGotoHome(req, id, audit)
	case "goto-definition":
		s.handleLegacyGotoDefinition(req, id, audit)
	case "symbol-at-point":
		s.handleSymbolAtPoint(req, id, audit)
	case "definition":
		s.handleDefinition(req, id, audit)
	case "references":
		s.handleReferences(req, id, audit)
	case "workspace-symbol":
		s.handleWorkspaceSymbol(req, id, audit)
	case "symbol-cancel":
		s.handleSymbolCancel(req, id, audit)
	case "dir":
		if !s.preflightDirOp(req, id, audit) {
			return
		}
		s.handleDirOp(req, id, audit)
	case "code-prompt", "code-steer", "code-interrupt", "code-permission", "code-question":
		s.handleCodeOp(op, req, id, audit)
	case "code-session":
		if codeSessionActionIsSearch(req) {
			s.handleCodeSessionSearch(req, id, audit)
		} else {
			s.handleCodeSessionOp(req, id, audit)
		}
	case "code-mounts":
		s.handleCodeMountsOp(req, id, audit)
	case "code-row":
		s.handleCodeRowOp(req, id, audit)
	case "code-config":
		s.handleCodeConfigOp(req, id, audit)
	case "attention":
		s.handleAttentionOp(req, id, audit)
	case "window-prompt":
		s.handleWindowPromptOp(req, id, audit)
	case "shell-run":
		s.handleShellRun(req, id, audit)
	case "shell-interrupt":
		s.handleShellInterrupt(req, id, audit)
	case "shell-error":
		s.handleShellError(req, id, audit)
	case "shell-open":
		s.handleShellOpen(req, id, audit)
	case "shell-input":
		s.handleShellInput(req, id, audit)
	case "shell-stdin":
		s.handleShellStdin(req, id, audit)
	case "workspace-search":
		s.handleWorkspaceSearch(req, id, audit)
	case "workspace-search-cancel":
		s.handleWorkspaceSearchCancel(req, id, audit)
	case "search-open":
		s.handleSearchOpen(req, id, audit)
	case "markdown":
		s.handleMarkdown(req, id, audit)
	case "compare":
		s.handleCompare(req, id, audit)
	case "markdown-link":
		s.handleMarkdownLink(req, id, audit)
	case "man":
		s.handleMan(req, id, audit)
	case "man-cancel":
		s.handleManCancel(req, id, audit)
	case "vc":
		s.handleVC(req, id, audit)
	case "vc-cancel":
		s.handleVCCancel(req, id, audit)
	case "docker":
		s.handleDocker(req, id, audit)
	case "apt":
		s.handleApt(req, id, audit)
	case "restore-save":
		s.handleRestoreSave(req, id, audit)
	case "subscribe":
		s.handleSubscribe(req, id, audit)
	case "lifecycle":
		action := "status"
		if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "lifecycle action must be a string", audit, nil)
				return
			}
			action = v.Str
		}
		switch action {
		case "status":
			fields := map[string]any{
				"ok":          true,
				"lifecycle":   "running",
				"context_id":  s.contextID,
				"role":        s.cur.role,
				"subscribers": len(s.subscribers),
			}
			if s.restorePath != "" {
				fields["restore_file"] = s.restorePath
				fields["restore_loaded"] = s.restoreLoaded
				if s.restoreSkipped {
					fields["restore_skipped"] = true
				}
				if !s.restoreSalvage.empty() {
					fields["restore_salvage"] = s.restoreSalvage
				}
			}
			if pending := s.restoredPendingSessions(); len(pending) > 0 {
				fields["reattach_pending"] = pending
			}
			fields["dir_watch"] = s.dirWatchStatus()
			fields["file_watch"] = s.fileWatchStatus()
			fields["processes"] = s.processesLifecycleStatus()
			fields["symbol_lsp"] = s.symbolLSPLifecycleStatus()
			fields["symbol_index"] = s.symbolIndexLifecycleStatus()
			fields["dir_async"] = map[string]any{
				"pending":          s.dirPending != nil,
				"queued":           len(s.dirQueued),
				"queue_bound":      dirAsyncQueueBound,
				"watch_refreshing": s.dirWatchRefreshActive != nil || len(s.dirWatchRefreshPending) > 0,
			}
			if s.adapters != nil {
				if e := s.adapters.primaryEntry(); e != nil {
					if e.Adapter != nil {
						fields["adapter"] = e.displayName()
						fields["adapter_calls"] = e.Adapter.CallCount()
					}
					if row := s.adapterStatusRow(e); row != nil {
						fields["adapter_diagnostics"] = row
						for k, v := range adapterDiagnosticsForEntry(e) {
							fields["adapter_"+k] = v
						}
					}
				}
				if list := s.adapterStatusList(); len(list) > 0 {
					fields["adapters"] = list
				}
			}
			if s.supervisor != nil || len(s.containers) > 0 {
				fields["containers"] = s.containerStatusList()
			}
			if s.statusExtra != nil {
				for k, v := range s.statusExtra() {
					fields[k] = v
				}
			}
			s.respond(id, fields, audit)
		case "quit":
			s.respond(id, map[string]any{"ok": true, "lifecycle": "quitting", "quitting": true}, audit)
			s.quitRequested = true
		default:
			s.respondError(id, "invalid_request",
				fmt.Sprintf("unknown lifecycle action: %s (supported: status, quit)", TruncBytes(action, 80)),
				audit, nil)
		}
	case "quit":
		if v := jsonGet(req, "reason"); v != nil && v.Kind != JSONNull && v.Kind != JSONString {
			s.respondError(id, "invalid_request", "quit reason must be a string", audit, nil)
			return
		}
		s.respond(id, map[string]any{"ok": true, "quitting": true}, audit)
		s.quitRequested = true
	default:
		s.respondError(id, "unknown_op",
			fmt.Sprintf("unknown op: %s", TruncBytes(op, 159)), audit, nil)
	}
}

func (s *contextService) handleLine(line string) {
	s.handleLineFor(s.stdio, line)
}

func (s *contextService) handleLineFor(c *clientState, line string) {
	s.cur = c
	defer func() {
		s.cur = nil
	}()
	if !utf8.ValidString(line) {
		s.respondError(nil, "invalid_json", "request is not valid UTF-8", nil, nil)
		return
	}
	req, parseErr := jsonParseText(line)
	if req == nil {
		msg := parseErr
		if msg == "" {
			msg = "invalid json"
		}
		s.respondError(nil, "invalid_json", TruncBytes(msg, 255), nil, nil)
		return
	}
	if req.Kind != JSONObject {
		s.respondError(nil, "invalid_request", "request must be a JSON object", nil, nil)
		return
	}
	id, idCode, idErr := serviceRequestID(req)
	if idErr != "" {
		s.respondError(nil, idCode, idErr, nil, nil)
		return
	}
	if code, errMsg := serviceEnvelopeCheck(req); errMsg != "" {
		s.respondError(id, code, errMsg, nil,
			map[string]any{"supported_versions": []int{ServiceProtocolVer}})
		return
	}
	audit, auditCode, auditErr := parseServiceAudit(req)
	if auditErr != "" {
		s.respondError(id, auditCode, auditErr, nil, nil)
		return
	}
	s.handleServiceRequest(req, id, audit)
	s.procWakeIfVisible()
}

func (s *contextService) stopSubscribers() {
	for _, sub := range s.subscribers {
		if sub.owner != nil && sub.owner.processesGranted {
			s.procSubscriberRemoved()
		}
		sub.stop()
	}
}

func (s *contextService) removeClientSubscribers(c *clientState) {
	if s.vm != nil && c != nil && len(c.insetPanes) > 0 {
		for paneID := range c.insetPanes {
			s.vm.setPaneBottomInset(paneID, 0)
		}
		c.insetPanes = nil
	}
	s.cancelSearchesForClient(c)
	s.cancelMansForClient(c)
	s.cancelVCsForClient(c)
	s.cancelSymbolsForClient(c)
	s.cancelDockerForClient(c)
	keep := s.subscribers[:0]
	for _, sub := range s.subscribers {
		if sub.owner == c {
			if sub.owner != nil && sub.owner.processesGranted {
				s.procSubscriberRemoved()
			}
			sub.stop()
		} else {
			keep = append(keep, sub)
		}
	}
	s.subscribers = keep
}

func (s *contextService) waitSubscribers() {
	for _, sub := range s.subscribers {
		<-sub.pumpDone
	}
}

func ProtocolRunV1(workArg *string, contextID, role string, queueBound int, requireToken bool, token string, ocOpts OpenCodeAdapterOptions, restorePath string, noRestore bool, reattachDelayMs, reattachTimeoutMs, dirWatchIntervalMs, fileWatchIntervalMs int, profileCfg *ProfileConfig, procOpts ProcessesOptions) int {
	work, tempWork, err := workInit(workArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: cannot create temp workspace: %s\n",
			StrerrorLike(err))
		return 2
	}
	defer workCleanup(work, tempWork)
	svc := newContextService(sliceNew(work), &stdioIO{w: os.Stdout}, contextID, role, queueBound)
	svc.requireToken = requireToken
	svc.authToken = token
	svc.restorePath = restorePath
	svc.restoreSkipped = noRestore && restorePath != ""
	svc.reattachDelay = time.Duration(reattachDelayMs) * time.Millisecond
	svc.reattachTimeout = time.Duration(reattachTimeoutMs) * time.Millisecond
	svc.dirWatchIntervalMs = dirWatchIntervalMs
	svc.fileWatchIntervalMs = fileWatchIntervalMs
	svc.profileConfig = profileCfg
	svc.symbolLoop = true
	svc.applyProcessesOptions(procOpts)
	svc.dirAsyncReady = true
	if restorePath != "" && noRestore {
		fmt.Fprintf(os.Stderr, "trich-slice: restore: skipped restore load (--no-restore)\n")
	} else if restorePath != "" {
		if _, err := svc.loadRestoreIfExists(restorePath); err != nil {
			fmt.Fprintf(os.Stderr, "trich-slice: restore: %s\n", StrerrorLike(err))
			return 2
		}
		svc.logRestoreSalvage(os.Stderr)
	}
	if err := svc.configureAdapter(ocOpts); err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: opencode adapter: %s\n", StrerrorLike(err))
		return 2
	}
	svc.startNetworkWatch()
	svc.configureContainers(ocOpts)
	defer svc.closeAdapters()
	svc.initDirWatchSignatures()
	defer svc.closeAsync()
	lines := make(chan string)
	go func() {
		reader := bufio.NewReader(os.Stdin)
		for {
			line, readErr := reader.ReadString('\n')
			if len(line) > 0 {
				for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
					line = line[:len(line)-1]
				}
				lines <- line
			}
			if readErr != nil {
				close(lines)
				return
			}
		}
	}()
	watch := startDirWatchTicker(svc.dirWatchIntervalMs)
	defer watch.stop()
	fileWatch := startFileWatchTicker(svc.fileWatchIntervalMs)
	defer fileWatch.stop()
loop:
	for {
		select {
		case <-svc.procNotifyCh():
			svc.handleProcessesPending()
		case <-svc.extEventCh():
			svc.handleExternalEventBatchNonBlocking()
		case <-svc.extPublishTimerCh():
			svc.flushExternalPublish()
		case cev := <-svc.containerEvents:
			svc.handleContainerEvent(cev)
		case fp := <-svc.netEvents:
			svc.handleNetworkChanged(fp)
		case sev := <-svc.shellEvents:
			svc.handleShellEvent(sev)
		case sev := <-svc.searchEvents:
			svc.handleSearchEvent(sev)
		case mev := <-svc.manEvents:
			svc.handleManEvent(mev)
		case vev := <-svc.vcEvents:
			svc.handleVCEvent(vev)
		case dev := <-svc.dockerEvents:
			svc.handleDockerEvent(dev)
		case sev := <-svc.symbolEvents:
			svc.handleSymbolEvent(sev)
		case <-watch.channel():
			svc.scanDirWatcher()
		case <-fileWatch.channel():
			svc.scanFileWatcher()
			svc.scanMarkdownWatch()
		case res := <-svc.dirWatchWorker.resCh:
			svc.handleDirWatchResult(res)
		case res := <-svc.dirReadResultCh():
			svc.handleDirReadResult(res)
		case res := <-svc.dirWatchRefreshResultCh():
			svc.handleDirWatchRefreshResult(res)
		case line, ok := <-lines:
			if !ok {
				break loop
			}
			svc.handleLine(line)
			if svc.quitRequested {
				break loop
			}
		}
	}
	svc.closeAsync()
	svc.stopSubscribers()
	svc.waitSubscribers()
	return 0
}
