package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// Built-in top/processes surface constants (PROCESSES.md §1.2).
const (
	processesMaxRows            = 4096
	processesOverscan           = 4
	processesMaxWindowRows      = 256
	processesMaxWindowBytes     = 262144
	processesMaxCommBytes       = 64
	processesMaxFilterBytes     = 128
	processesMaxCmdlineBytes    = 256
	processesMaxTreeIndentDepth = 32
	processesUserHZ             = 100
)

// Structured error helper for processes ops.
func respondProcessesRequired(s *contextService, id any, audit *auditMeta, rec *serviceViewRec) {
	extra := map[string]any{
		"op":          "processes",
		"no_mutation": true,
		"capability":  "processes",
	}
	if rec != nil {
		extra["view_id"] = rec.ID
		extra["kind"] = rec.Kind
	}
	s.respondError(id, "processes_required",
		"processes op requires a processes view target", audit, extra)
}

func respondProcessesDenied(s *contextService, id any, audit *auditMeta, op string) {
	mode := s.procAccessMode
	if mode == "" {
		mode = "host"
	}
	s.respondError(id, "capability_denied",
		fmt.Sprintf("processes capability denied for op %s", op), audit,
		map[string]any{
			"capability":  "processes",
			"mode":        mode,
			"op":          op,
			"no_mutation": true,
		})
}

/* ------------------------------------------------------------------------- */
/* Wire payload types */

type processesColumn struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Align    string `json:"align"`
	Sortable bool   `json:"sortable"`
}

type processesRow struct {
	ID               string         `json:"id"`
	PID              int            `json:"pid"`
	PPID             int            `json:"ppid"`
	Depth            int            `json:"depth,omitempty"`
	User             string         `json:"user"`
	UID              int            `json:"uid"`
	PR               int            `json:"pr"`
	NI               int            `json:"ni"`
	Comm             string         `json:"comm"`
	State            string         `json:"state"`
	CPUPct           float64        `json:"cpu_pct"`
	CPUPctReady      bool           `json:"cpu_pct_ready"`
	VirtBytes        int64          `json:"virt_bytes"`
	RSSBytes         int64          `json:"rss_bytes"`
	SHRBytes         int64          `json:"shr_bytes"`
	MemPct           float64        `json:"mem_pct"`
	Threads          int            `json:"threads"`
	TimeTicks        int64          `json:"time_ticks"`
	Starttime        int64          `json:"starttime"`
	Cmdline          string         `json:"cmdline"`
	CmdlineTruncated bool           `json:"cmdline_truncated"`
	Trich            processesTrich `json:"trich"`
}

type processesSort struct {
	Key       string `json:"key"`
	Direction string `json:"direction"`
}

type processesCPUEntry struct {
	Index      int     `json:"index"`
	Ready      bool    `json:"ready"`
	UserPct    float64 `json:"user_pct"`
	NicePct    float64 `json:"nice_pct"`
	SystemPct  float64 `json:"system_pct"`
	IdlePct    float64 `json:"idle_pct"`
	IowaitPct  float64 `json:"iowait_pct"`
	IrqPct     float64 `json:"irq_pct"`
	SoftirqPct float64 `json:"softirq_pct"`
	StealPct   float64 `json:"steal_pct"`
	BusyPct    float64 `json:"busy_pct"`
}

type processesCPU struct {
	Count      int                 `json:"count"`
	Ready      bool                `json:"ready"`
	UserPct    float64             `json:"user_pct"`
	NicePct    float64             `json:"nice_pct"`
	SystemPct  float64             `json:"system_pct"`
	IdlePct    float64             `json:"idle_pct"`
	IowaitPct  float64             `json:"iowait_pct"`
	IrqPct     float64             `json:"irq_pct"`
	SoftirqPct float64             `json:"softirq_pct"`
	StealPct   float64             `json:"steal_pct"`
	BusyPct    float64             `json:"busy_pct"`
	PerCPU     []processesCPUEntry `json:"per_cpu"`
}

type processesMemory struct {
	TotalBytes     int64 `json:"total_bytes"`
	FreeBytes      int64 `json:"free_bytes"`
	AvailableBytes int64 `json:"available_bytes"`
	UsedBytes      int64 `json:"used_bytes"`
	BuffersBytes   int64 `json:"buffers_bytes"`
	CachedBytes    int64 `json:"cached_bytes"`
	BuffCacheBytes int64 `json:"buff_cache_bytes"`
}

type processesSwap struct {
	TotalBytes int64 `json:"total_bytes"`
	FreeBytes  int64 `json:"free_bytes"`
	UsedBytes  int64 `json:"used_bytes"`
}

type processesTasks struct {
	Total    int `json:"total"`
	Running  int `json:"running"`
	Sleeping int `json:"sleeping"`
	Stopped  int `json:"stopped"`
	Zombie   int `json:"zombie"`
}

type processesScan struct {
	PIDsSeen         int  `json:"pids_seen"`
	RowsKept         int  `json:"rows_kept"`
	SkippedDenied    int  `json:"skipped_denied"`
	SkippedMissing   int  `json:"skipped_missing"`
	SkippedMalformed int  `json:"skipped_malformed"`
	Truncated        bool `json:"truncated"`
}

type processesSummary struct {
	State         string                      `json:"state"`
	Stale         bool                        `json:"stale"`
	Error         string                      `json:"error"`
	SampledAt     int64                       `json:"sampled_at"`
	Sample        int                         `json:"sample"`
	IntervalMs    int                         `json:"interval_ms"`
	UptimeSeconds float64                     `json:"uptime_seconds"`
	ClockTime     string                      `json:"clock_time"`
	Users         int                         `json:"users"`
	Loadavg       [3]float64                  `json:"loadavg"`
	CPU           processesCPU                `json:"cpu"`
	Memory        processesMemory             `json:"memory"`
	Swap          processesSwap               `json:"swap"`
	Tasks         processesTasks              `json:"tasks"`
	Scan          processesScan               `json:"scan"`
	Attribution   processesAttributionSummary `json:"attribution"`
	UserHZ        int                         `json:"user_hz"`
	PageSizeBytes int                         `json:"page_size_bytes"`
}

type processesCursor struct {
	Row   int    `json:"row"`
	RowID string `json:"row_id,omitempty"`
}

type processesSelection struct {
	Row   int    `json:"row"`
	RowID string `json:"row_id"`
	PID   int    `json:"pid"`
}

type processesWindow struct {
	StartRow  int  `json:"start_row"`
	RowCount  int  `json:"row_count"`
	Overscan  int  `json:"overscan"`
	MaxRows   int  `json:"max_rows"`
	MaxBytes  int  `json:"max_bytes"`
	Truncated bool `json:"truncated"`
}

// processesPayload is the wire `processes` object on a SurfaceView entry.
// Redacted payloads marshal only kind/available/reason (§1.4).
type processesPayload struct {
	Kind          string              `json:"kind"`
	Available     bool                `json:"available"`
	Reason        string              `json:"reason,omitempty"`
	Summary       *processesSummary   `json:"summary,omitempty"`
	Columns       []processesColumn   `json:"columns,omitempty"`
	Rows          []processesRow      `json:"rows,omitempty"`
	RowStart      int                 `json:"row_start,omitempty"`
	RowCount      int                 `json:"row_count,omitempty"`
	FilteredCount int                 `json:"filtered_count,omitempty"`
	Revision      int                 `json:"revision,omitempty"`
	Sort          *processesSort      `json:"sort,omitempty"`
	Filter        *string             `json:"filter,omitempty"`
	Cursor        *processesCursor    `json:"cursor,omitempty"`
	Selection     *processesSelection `json:"selection,omitempty"`
	Window        *processesWindow    `json:"window,omitempty"`
	Detail        *processesDetail    `json:"detail,omitempty"`
	CommandMode   string              `json:"command_mode,omitempty"`
	ShowPerCPU    bool                `json:"show_per_cpu,omitempty"`
	ShowMemLines  bool                `json:"show_mem_lines,omitempty"`
	ShowTree      bool                `json:"show_tree,omitempty"`
	Paused        bool                `json:"paused,omitempty"`
}

// MarshalJSON emits the full payload for available views (all normative keys
// present even when zero/empty) and the minimal placeholder for redacted ones.
func (p *processesPayload) MarshalJSON() ([]byte, error) {
	if p == nil {
		return []byte("null"), nil
	}
	if !p.Available {
		type redacted struct {
			Kind      string `json:"kind"`
			Available bool   `json:"available"`
			Reason    string `json:"reason,omitempty"`
		}
		return json.Marshal(redacted{Kind: p.Kind, Available: false, Reason: p.Reason})
	}
	type full struct {
		Kind          string              `json:"kind"`
		Available     bool                `json:"available"`
		Summary       *processesSummary   `json:"summary"`
		Columns       []processesColumn   `json:"columns"`
		Rows          []processesRow      `json:"rows"`
		RowStart      int                 `json:"row_start"`
		RowCount      int                 `json:"row_count"`
		FilteredCount int                 `json:"filtered_count"`
		Revision      int                 `json:"revision"`
		Sort          *processesSort      `json:"sort"`
		Filter        string              `json:"filter"`
		Cursor        *processesCursor    `json:"cursor"`
		Selection     *processesSelection `json:"selection"`
		Window        *processesWindow    `json:"window"`
		Detail        *processesDetail    `json:"detail"`
		CommandMode   string              `json:"command_mode"`
		ShowPerCPU    bool                `json:"show_per_cpu"`
		ShowMemLines  bool                `json:"show_mem_lines"`
		ShowTree      bool                `json:"show_tree"`
		Paused        bool                `json:"paused"`
	}
	rows := p.Rows
	if rows == nil {
		rows = []processesRow{}
	}
	cols := p.Columns
	if cols == nil {
		cols = processesColumns()
	}
	filter := ""
	if p.Filter != nil {
		filter = *p.Filter
	}
	return json.Marshal(full{
		Kind: p.Kind, Available: true, Summary: p.Summary, Columns: cols,
		Rows: rows, RowStart: p.RowStart, RowCount: p.RowCount,
		FilteredCount: p.FilteredCount, Revision: p.Revision,
		Sort: p.Sort, Filter: filter, Cursor: p.Cursor, Selection: p.Selection,
		Window: p.Window, Detail: p.Detail,
		CommandMode:  processesNormalizeCommandMode(p.CommandMode),
		ShowPerCPU:   p.ShowPerCPU,
		ShowMemLines: p.ShowMemLines,
		ShowTree:     p.ShowTree,
		Paused:       p.Paused,
	})
}

func redactedProcessesPayload(reason string) *processesPayload {
	return &processesPayload{Kind: viewKindProcesses, Available: false, Reason: reason}
}

func processesColumns() []processesColumn {
	return []processesColumn{
		{Key: "pid", Title: "PID", Align: "right", Sortable: true},
		{Key: "user", Title: "USER", Align: "left", Sortable: true},
		{Key: "pr", Title: "PR", Align: "right", Sortable: true},
		{Key: "ni", Title: "NI", Align: "right", Sortable: true},
		{Key: "virt_bytes", Title: "VIRT", Align: "right", Sortable: true},
		{Key: "rss_bytes", Title: "RES", Align: "right", Sortable: true},
		{Key: "shr_bytes", Title: "SHR", Align: "right", Sortable: true},
		{Key: "state", Title: "S", Align: "left", Sortable: true},
		{Key: "cpu_pct", Title: "%CPU", Align: "right", Sortable: true},
		{Key: "mem_pct", Title: "%MEM", Align: "right", Sortable: true},
		{Key: "time", Title: "TIME+", Align: "right", Sortable: true},
		{Key: "comm", Title: "COMMAND", Align: "left", Sortable: true},
		{Key: "profile", Title: "PROFILE", Align: "left", Sortable: true},
		{Key: "context", Title: "CTX", Align: "left", Sortable: true},
		{Key: "kind", Title: "KIND", Align: "left", Sortable: true},
		{Key: "ref", Title: "REF", Align: "left", Sortable: true},
	}
}

func validProcessesSortKey(k string) bool {
	switch k {
	case "pid", "ppid", "user", "pr", "ni", "virt_bytes", "rss_bytes", "shr_bytes",
		"comm", "state", "cpu_pct", "mem_pct", "time", "threads",
		"profile", "context", "kind", "ref":
		return true
	}
	return false
}

func processesNumericKey(k string) bool {
	switch k {
	case "pid", "ppid", "pr", "ni", "virt_bytes", "rss_bytes", "shr_bytes",
		"cpu_pct", "mem_pct", "time", "threads":
		return true
	}
	return false
}

func processesNormalizeCommandMode(mode string) string {
	if mode == "comm" {
		return "comm"
	}
	return "full"
}

func processesCommandMode(st *processesState) string {
	if st == nil {
		return "full"
	}
	return processesNormalizeCommandMode(st.CommandMode)
}

// formatProcessClock renders the sample-relative wall clock deterministic in
// manual fixture mode (sampled_at 0 -> 00:00:00).
func formatProcessClock(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	sec := (ms / 1000) % 86400
	return fmt.Sprintf("%02d:%02d:%02d", sec/3600, (sec/60)%60, sec%60)
}

func defaultProcessesDirection(k string) string {
	if processesNumericKey(k) {
		return "desc"
	}
	return "asc"
}

func round2(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	if x < 0 {
		return 0
	}
	return math.Round(x*100) / 100
}

func defaultProcessesSummary(intervalMs int) processesSummary {
	return processesSummary{
		State:         "pending",
		Stale:         false,
		Error:         "",
		SampledAt:     0,
		Sample:        -1,
		IntervalMs:    intervalMs,
		UptimeSeconds: 0,
		Loadavg:       [3]float64{},
		CPU:           processesCPU{Ready: false, PerCPU: []processesCPUEntry{}},
		Memory:        processesMemory{},
		Swap:          processesSwap{},
		ClockTime:     "00:00:00",
		Users:         0,
		Tasks:         processesTasks{},
		Scan:          processesScan{},
		Attribution:   defaultProcessesAttribution(),
		UserHZ:        processesUserHZ,
		PageSizeBytes: os.Getpagesize(),
	}
}

/* ------------------------------------------------------------------------- */
/* View state and interior */

type processesState struct {
	SortKey      string
	SortDir      string
	Filter       string
	CommandMode  string
	ShowPerCPU   bool
	ShowMemLines bool
	ShowTree     bool
	Paused       bool
	Cursor       int
	SelectedID   string
	Revision     int
	Rows         []processesRow
	Summary      processesSummary
	HasSample    bool
	Sample       int
	SampledAt    int64
	VirtualMs    int64
	State        string
	ErrorCode    string
}

func newProcessesState(intervalMs int) *processesState {
	return &processesState{
		SortKey:      "cpu_pct",
		SortDir:      "desc",
		Filter:       "",
		CommandMode:  "full",
		ShowPerCPU:   true,
		ShowMemLines: true,
		ShowTree:     false,
		Paused:       false,
		Cursor:       0,
		Revision:     0,
		Sample:       -1,
		State:        "pending",
		ErrorCode:    "",
		Summary:      defaultProcessesSummary(intervalMs),
	}
}

// processesPayloadToWire converts an internal row to its wire shape.
func processesRowWire(r processesRow) processesRow { return r }

func processesRowMatchesFilter(r processesRow, filter, lower string, digits bool) bool {
	if filter == "" {
		return true
	}
	if strings.Contains(strings.ToLower(r.Comm), lower) {
		return true
	}
	b := processesRowTrich(r)
	for _, field := range []string{
		b.Profile, b.Context, b.Kind, b.Container, b.Session, processesTrichRef(r),
	} {
		if field != "" && strings.Contains(strings.ToLower(field), lower) {
			return true
		}
	}
	if digits {
		pidText := strconv.Itoa(r.PID)
		if strings.HasPrefix(pidText, filter) {
			return true
		}
	}
	return false
}

func processesRowLess(a, b processesRow, key, dir string) bool {
	var c int
	switch key {
	case "pid":
		c = cmpInt(a.PID, b.PID)
	case "ppid":
		c = cmpInt(a.PPID, b.PPID)
	case "user":
		c = strings.Compare(a.User, b.User)
		if c == 0 {
			c = cmpInt(a.UID, b.UID)
		}
	case "pr":
		c = cmpInt(a.PR, b.PR)
	case "ni":
		c = cmpInt(a.NI, b.NI)
	case "virt_bytes":
		c = cmpInt64(a.VirtBytes, b.VirtBytes)
	case "shr_bytes":
		c = cmpInt64(a.SHRBytes, b.SHRBytes)
	case "time":
		c = cmpInt64(a.TimeTicks, b.TimeTicks)
	case "comm":
		c = strings.Compare(a.Comm, b.Comm)
	case "state":
		c = strings.Compare(a.State, b.State)
	case "cpu_pct":
		c = cmpFloat(a.CPUPct, b.CPUPct)
	case "rss_bytes":
		c = cmpInt64(a.RSSBytes, b.RSSBytes)
	case "mem_pct":
		c = cmpFloat(a.MemPct, b.MemPct)
	case "threads":
		c = cmpInt(a.Threads, b.Threads)
	case "profile":
		ca, cb := processesRowTrich(a), processesRowTrich(b)
		c = strings.Compare(ca.Profile, cb.Profile)
		if c == 0 {
			c = strings.Compare(ca.Context, cb.Context)
		}
	case "context":
		c = strings.Compare(processesRowTrich(a).Context, processesRowTrich(b).Context)
	case "kind":
		c = strings.Compare(processesRowTrich(a).Kind, processesRowTrich(b).Kind)
	case "ref":
		c = strings.Compare(processesTrichRef(a), processesTrichRef(b))
	}
	if c != 0 {
		if dir == "desc" {
			return c > 0
		}
		return c < 0
	}
	// Stable id tie-break is always ascending numeric pid then starttime.
	if a.PID != b.PID {
		return a.PID < b.PID
	}
	if a.Starttime != b.Starttime {
		return a.Starttime < b.Starttime
	}
	return a.ID < b.ID
}

// processesTreeOrder builds a parent-before-child flattened row list. Matching
// rows are kept together with their ancestor chain so filtered subtrees remain
// readable; roots and siblings use the active sort key/direction. Orphans are
// roots, and PPID cycles are broken deterministically so every row appears once.
func processesTreeOrder(rows []processesRow, filter, lower string, digits bool, key, dir string) []processesRow {
	n := len(rows)
	if n == 0 {
		return []processesRow{}
	}
	byPID := make(map[int]int, n)
	for i := range rows {
		if rows[i].PID != 0 {
			byPID[rows[i].PID] = i
		}
	}
	included := make([]bool, n)
	if filter == "" {
		for i := range included {
			included[i] = true
		}
	} else {
		for i := range rows {
			if !processesRowMatchesFilter(rows[i], filter, lower, digits) {
				continue
			}
			cur := i
			for steps := 0; steps <= n; steps++ {
				if included[cur] {
					break
				}
				included[cur] = true
				ppid := rows[cur].PPID
				if ppid == 0 || ppid == rows[cur].PID {
					break
				}
				parent, ok := byPID[ppid]
				if !ok || parent == cur || included[parent] {
					break
				}
				cur = parent
			}
		}
	}
	idxs := make([]int, 0, n)
	for i := range rows {
		if included[i] {
			idxs = append(idxs, i)
		}
	}
	if len(idxs) == 0 {
		return []processesRow{}
	}
	inSet := make([]bool, n)
	for _, idx := range idxs {
		inSet[idx] = true
	}
	children := make(map[int][]int, len(idxs))
	roots := make([]int, 0)
	for _, idx := range idxs {
		parentPID := rows[idx].PPID
		parent, ok := byPID[parentPID]
		if ok && parent != idx && inSet[parent] {
			children[parent] = append(children[parent], idx)
		} else {
			roots = append(roots, idx)
		}
	}
	sortIdxs := func(list []int) {
		sort.SliceStable(list, func(i, j int) bool {
			return processesRowLess(rows[list[i]], rows[list[j]], key, dir)
		})
	}
	sortIdxs(roots)
	for parent := range children {
		sortIdxs(children[parent])
	}
	// Cycles have no real root; order the remainder by the active sort and
	// treat the first unvisited row as a synthetic root.
	allSorted := append([]int(nil), idxs...)
	sortIdxs(allSorted)
	out := make([]processesRow, 0, len(idxs))
	visited := make([]bool, n)
	type treeItem struct{ idx, depth int }
	processRoot := func(root int) {
		stack := []treeItem{{idx: root, depth: 0}}
		for len(stack) > 0 {
			item := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if visited[item.idx] {
				continue
			}
			visited[item.idx] = true
			row := rows[item.idx]
			row.Depth = item.depth
			out = append(out, row)
			kids := children[item.idx]
			for k := len(kids) - 1; k >= 0; k-- {
				if !visited[kids[k]] {
					stack = append(stack, treeItem{idx: kids[k], depth: item.depth + 1})
				}
			}
		}
	}
	for _, root := range roots {
		processRoot(root)
	}
	for _, idx := range allSorted {
		if !visited[idx] {
			processRoot(idx)
		}
	}
	return out
}

func processesFilteredSorted(st *processesState) []processesRow {
	if st == nil || len(st.Rows) == 0 {
		return []processesRow{}
	}
	key := st.SortKey
	if !validProcessesSortKey(key) {
		key = "cpu_pct"
	}
	dir := st.SortDir
	if dir != "asc" && dir != "desc" {
		dir = defaultProcessesDirection(key)
	}
	filter := st.Filter
	lower := strings.ToLower(filter)
	digits := filter != "" && isAllDecimalDigits(filter)
	if st.ShowTree {
		return processesTreeOrder(st.Rows, filter, lower, digits, key, dir)
	}
	out := make([]processesRow, 0, len(st.Rows))
	for _, r := range st.Rows {
		if !processesRowMatchesFilter(r, filter, lower, digits) {
			continue
		}
		r.Depth = 0
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return processesRowLess(out[i], out[j], key, dir)
	})
	return out
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func cmpInt64(a, b int64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func cmpFloat(a, b float64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func (st *processesState) reconcileCursor(rows []processesRow) {
	if len(rows) == 0 {
		st.Cursor = 0
		st.SelectedID = ""
		return
	}
	if st.SelectedID != "" {
		for i := range rows {
			if rows[i].ID == st.SelectedID {
				st.Cursor = i
				return
			}
		}
	}
	if st.Cursor < 0 {
		st.Cursor = 0
	}
	if st.Cursor >= len(rows) {
		st.Cursor = len(rows) - 1
	}
	st.SelectedID = rows[st.Cursor].ID
}

func (st *processesState) bumpRevision() {
	if st.Revision < 1 {
		st.Revision = 1
	} else {
		st.Revision++
	}
}

func processesStateRefresh(st *processesState) []processesRow {
	rows := processesFilteredSorted(st)
	st.reconcileCursor(rows)
	return rows
}

// observableProcessesSignature captures the sample payload excluding the
// volatile summary.sample/sampled_at fields (§3).
func observableProcessesSignature(st *processesState) []byte {
	if st == nil {
		return nil
	}
	sum := st.Summary
	sum.SampledAt = 0
	sum.Sample = -1
	rows := st.Rows
	if rows == nil {
		rows = []processesRow{}
	}
	b, _ := json.Marshal(struct {
		State        string           `json:"state"`
		Summary      processesSummary `json:"summary"`
		Rows         []processesRow   `json:"rows"`
		CommandMode  string           `json:"command_mode"`
		ShowPerCPU   bool             `json:"show_per_cpu"`
		ShowMemLines bool             `json:"show_mem_lines"`
		ShowTree     bool             `json:"show_tree"`
		Paused       bool             `json:"paused"`
	}{State: st.State, Summary: sum, Rows: rows, CommandMode: processesCommandMode(st),
		ShowPerCPU: st.ShowPerCPU, ShowMemLines: st.ShowMemLines, ShowTree: st.ShowTree,
		Paused: st.Paused})
	return b
}

/* ------------------------------------------------------------------------- */
/* Fixture/real procfs scanner */

type procProcBaseline struct {
	Ticks  int64
	TimeMs int64
}

type procCpuBaseline struct {
	Fields [8]int64
	PerCPU map[int][8]int64
	TimeMs int64
}

type procScanOutcome struct {
	OK        bool
	ErrorCode string
	Rows      []processesRow
	Summary   processesSummary
	Baselines map[string]procProcBaseline
	CpuBase   *procCpuBaseline
	Canceled  bool
}

type procScanner struct {
	root        string
	attribRoot  string
	intervalMs  int
	pageSize    int
	realProc    bool
	baselines   map[string]procProcBaseline
	cpuBase     *procCpuBaseline
	lastTimeMs  int64
	hasLastTime bool
	// Production /proc only: cache slow-changing per-process metadata so each
	// tick mostly reads stat/statm instead of status/cgroup/cmdline every time.
	staticCache  map[string]procStaticCache
	attribCache  *attribIndex
	attribAtMs   int64
	attribCached bool
}

type procStaticCache struct {
	comm             string
	statusName       string
	statusRSSKiB     int64
	statusRSSOK      bool
	statusUID        int
	statusUIDOK      bool
	cgroup           string
	cmdline          string
	cmdlineTruncated bool
	fetchedAtMs      int64
}

func newProcScanner(root, attribRoot string, intervalMs int) *procScanner {
	if root == "" {
		root = "/proc"
	}
	if intervalMs < 1 || intervalMs > 60000 {
		intervalMs = 1000
	}
	return &procScanner{
		root:        root,
		attribRoot:  attribRoot,
		intervalMs:  intervalMs,
		pageSize:    os.Getpagesize(),
		realProc:    root == "/proc",
		baselines:   make(map[string]procProcBaseline),
		staticCache: make(map[string]procStaticCache),
	}
}

// procOpenObserver is a test-only hook notified for every procfs child path
// the scanner attempts to open (never a production output/log channel).
var procOpenObserver func(string)

func procNotifyOpen(rel string) {
	if procOpenObserver != nil {
		procOpenObserver(rel)
	}
}

type procReadResult struct {
	Data    []byte
	Missing bool
	Denied  bool
	Err     error
}

// procReadAtBounded opens a regular file relative to dirfd with O_NOFOLLOW and
// reads at most maxBytes. Never follows symlinks out of the proc root.
func procReadAtBounded(dirfd int, name string, maxBytes int, rel string) procReadResult {
	procNotifyOpen(rel)
	fd, err := syscall.Openat(dirfd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if err == syscall.ENOENT || err == syscall.ENOTDIR {
			return procReadResult{Missing: true, Err: err}
		}
		return procReadResult{Denied: true, Err: err}
	}
	f := os.NewFile(uintptr(fd), name)
	if f == nil {
		_ = syscall.Close(fd)
		return procReadResult{Denied: true, Err: syscall.EBADF}
	}
	defer f.Close()
	buf, rerr := io.ReadAll(io.LimitReader(f, int64(maxBytes)))
	if rerr != nil {
		// Reading a directory (EISDIR) is a deterministic denied/read error.
		return procReadResult{Denied: true, Err: rerr}
	}
	return procReadResult{Data: buf}
}

func parseDecimalNonNeg(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseSignedDecimal(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	start := 0
	if s[0] == '-' {
		if len(s) == 1 {
			return 0, false
		}
		start = 1
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func isAllDecimalDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func sanitizeProcText(s string, maxBytes int) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			r = '?'
			size = 1
		} else if r == 0 || r < 0x20 || r == 0x7f {
			r = '?'
		}
		if maxBytes > 0 && b.Len()+utf8.RuneLen(r) > maxBytes {
			break
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

type procStatParsed struct {
	PID           int
	Comm          string
	State         string
	PPID          int
	PR            int
	NI            int
	UTime         int64
	STime         int64
	Threads       int
	Starttime     int64
	VirtBytes     int64
	VirtOK        bool
	RSSPages      int64
	RSSFromStatOK bool
}

func parseProcStatLine(line string) (procStatParsed, bool) {
	var out procStatParsed
	line = strings.TrimRight(line, "\r\n")
	sp := strings.IndexByte(line, ' ')
	if sp <= 0 {
		return out, false
	}
	pid64, ok := parseDecimalNonNeg(line[:sp])
	if !ok || pid64 < 0 || pid64 > 1<<30 {
		return out, false
	}
	if sp+1 >= len(line) || line[sp+1] != '(' {
		return out, false
	}
	lp := strings.LastIndexByte(line, ')')
	if lp < sp+2 {
		return out, false
	}
	commRaw := line[sp+2 : lp]
	rest := strings.Fields(line[lp+1:])
	if len(rest) < 20 {
		return out, false
	}
	if len(rest[0]) != 1 {
		return out, false
	}
	stateByte := rest[0][0]
	if stateByte < 0x21 || stateByte >= 0x7f {
		return out, false
	}
	ppid64, ok := parseDecimalNonNeg(rest[1])
	if !ok || ppid64 > 1<<30 {
		return out, false
	}
	pr64, ok := parseSignedDecimal(rest[15])
	if !ok || pr64 < -100000 || pr64 > 100000 {
		return out, false
	}
	ni64, ok := parseSignedDecimal(rest[16])
	if !ok || ni64 < -100000 || ni64 > 100000 {
		return out, false
	}
	utime, ok := parseDecimalNonNeg(rest[11])
	if !ok {
		return out, false
	}
	stime, ok := parseDecimalNonNeg(rest[12])
	if !ok {
		return out, false
	}
	threads64, ok := parseDecimalNonNeg(rest[17])
	if !ok || threads64 > 1<<30 {
		return out, false
	}
	start64, ok := parseDecimalNonNeg(rest[19])
	if !ok {
		return out, false
	}
	out = procStatParsed{
		PID: int(pid64), Comm: commRaw, State: rest[0], PPID: int(ppid64),
		PR: int(pr64), NI: int(ni64),
		UTime: utime, STime: stime, Threads: int(threads64), Starttime: start64,
	}
	if len(rest) >= 22 {
		rss64, ok := parseDecimalNonNeg(rest[21])
		if !ok {
			return out, false
		}
		out.RSSPages = rss64
		out.RSSFromStatOK = true
	}
	if len(rest) >= 21 {
		if vs, ok := parseDecimalNonNeg(rest[20]); ok {
			out.VirtBytes = int64(vs)
			out.VirtOK = true
		}
	}
	return out, true
}

func parseProcStatmStats(data []byte) (sizePages, residentPages, sharedPages int64, ok bool) {
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return 0, 0, 0, false
	}
	sz, ok1 := parseDecimalNonNeg(fields[0])
	res, ok2 := parseDecimalNonNeg(fields[1])
	shr, ok3 := parseDecimalNonNeg(fields[2])
	if !ok2 || !ok1 || !ok3 {
		return 0, 0, 0, false
	}
	return sz, res, shr, true
}

func parseProcStatus(data []byte) (name string, vmRSSKiB int64, rssOK bool, uid int, uidOK bool) {
	uid = -1
	lines := strings.Split(string(data), "\n")
	for _, ln := range lines {
		ln = strings.TrimRight(ln, "\r")
		if strings.HasPrefix(ln, "Name:") {
			name = strings.TrimSpace(strings.TrimPrefix(ln, "Name:"))
			continue
		}
		if strings.HasPrefix(ln, "VmRSS:") {
			rest := strings.TrimSpace(strings.TrimPrefix(ln, "VmRSS:"))
			fields := strings.Fields(rest)
			if len(fields) >= 1 {
				if v, ok := parseDecimalNonNeg(fields[0]); ok {
					vmRSSKiB = v
					rssOK = true
				}
			}
		}
		if strings.HasPrefix(ln, "Uid:") {
			fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(ln, "Uid:")))
			if len(fields) >= 1 {
				if v, ok := parseDecimalNonNeg(fields[0]); ok && v <= 1<<30 {
					uid = int(v)
					uidOK = true
				}
			}
		}
	}
	return name, vmRSSKiB, rssOK, uid, uidOK
}

func parseProcMeminfo(data []byte) (memTotal, memFree, memAvail, buffers, cached, swapTotal, swapFree int64, hasAvail bool, ok bool) {
	seenTotal := false
	seen := map[string]int64{}
	for _, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
		if ln == "" {
			continue
		}
		colon := strings.IndexByte(ln, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(ln[:colon])
		rest := strings.Fields(strings.TrimSpace(ln[colon+1:]))
		if len(rest) == 0 {
			continue
		}
		v, vok := parseDecimalNonNeg(rest[0])
		if !vok {
			switch key {
			case "MemTotal", "MemFree", "MemAvailable", "Buffers", "Cached", "SwapTotal", "SwapFree":
				return 0, 0, 0, 0, 0, 0, 0, false, false
			}
			continue
		}
		switch key {
		case "MemTotal":
			seenTotal = true
		case "MemFree", "MemAvailable", "Buffers", "Cached", "SwapTotal", "SwapFree":
		default:
			continue
		}
		seen[key] = v
	}
	if !seenTotal {
		return 0, 0, 0, 0, 0, 0, 0, false, false
	}
	const kib = int64(1024)
	memTotal = seen["MemTotal"] * kib
	memFree = seen["MemFree"] * kib
	buffers = seen["Buffers"] * kib
	cached = seen["Cached"] * kib
	if v, present := seen["MemAvailable"]; present {
		memAvail = v * kib
		hasAvail = true
	} else {
		memAvail = memFree + buffers + cached
		if memAvail > memTotal {
			memAvail = memTotal
		}
	}
	if memAvail < 0 {
		memAvail = 0
	}
	if memAvail > memTotal {
		memAvail = memTotal
	}
	swapTotal = seen["SwapTotal"] * kib
	swapFree = seen["SwapFree"] * kib
	return memTotal, memFree, memAvail, buffers, cached, swapTotal, swapFree, hasAvail, true
}

func parseProcLoadavg(data []byte) ([3]float64, bool) {
	var out [3]float64
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return out, false
	}
	for i := 0; i < 3; i++ {
		f, err := strconv.ParseFloat(fields[i], 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			return out, false
		}
		out[i] = round2(f)
	}
	return out, true
}

func parseProcUptime(data []byte) (float64, bool) {
	fields := strings.Fields(string(data))
	if len(fields) < 1 {
		return 0, false
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, false
	}
	return round2(f), true
}

var procPasswdOnce struct {
	once  sync.Once
	users map[int]string
}

// procUserName maps a uid through bounded /etc/passwd parsing (64 KiB cap,
// 4096 entries, safe charset) with numeric fallback. Only uid 0 is assumed to
// be root for deterministic fixtures when /etc/passwd is unavailable.
func procUserName(uid int) string {
	if uid < 0 {
		return "-"
	}
	procPasswdOnce.once.Do(func() {
		procPasswdOnce.users = map[int]string{}
		f, err := os.Open("/etc/passwd")
		if err != nil {
			return
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, 65536))
		if err != nil {
			return
		}
		for _, ln := range strings.Split(string(data), "\n") {
			if len(procPasswdOnce.users) >= 4096 {
				break
			}
			parts := strings.Split(ln, ":")
			if len(parts) < 4 {
				continue
			}
			name := parts[0]
			if !validProcUserName(name) {
				continue
			}
			v, ok := parseDecimalNonNeg(parts[2])
			if !ok || v > 1<<30 {
				continue
			}
			if _, exists := procPasswdOnce.users[int(v)]; !exists {
				procPasswdOnce.users[int(v)] = name
			}
		}
	})
	if name, ok := procPasswdOnce.users[uid]; ok && name != "" {
		return name
	}
	if uid == 0 {
		return "root"
	}
	return strconv.Itoa(uid)
}

func validProcUserName(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func validProcNameChars(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func procSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.TrimLeft(k, "-")
	k = strings.ReplaceAll(k, "_", "-")
	if k == "" {
		return false
	}
	// Strong markers are unlikely to occur in ordinary flag/file names.
	for _, needle := range []string{
		"password", "passwd", "passphrase", "secret", "token",
		"credential", "api-key", "apikey",
	} {
		if k == needle || strings.Contains(k, needle) {
			return true
		}
	}
	// Short markers must match a whole delimited key component so ordinary
	// words (author, monkey, bypass) and paths are not over-redacted.
	for _, seg := range strings.FieldsFunc(k, func(r rune) bool {
		return r == '-' || r == '.' || r == '/'
	}) {
		switch seg {
		case "pass", "auth", "key", "session", "cookie", "bearer", "private":
			return true
		}
	}
	return false
}

// procLooksLikePath reports whether v is a recognizable filesystem path rather
// than a credential token. Absolute paths, dot/tilde-prefixed paths, and
// multi-segment relative paths are never treated as high-entropy secrets.
func procLooksLikePath(v string) bool {
	if v == "" {
		return false
	}
	if strings.HasPrefix(v, "/") || strings.HasPrefix(v, "./") ||
		strings.HasPrefix(v, "../") || strings.HasPrefix(v, "~/") {
		return true
	}
	// Padded base64 may legitimately contain '/'; everything else with a
	// path separator is treated as a path for the entropy heuristic.
	return strings.Contains(v, "/") && !strings.HasSuffix(v, "=")
}

func procValueLooksSecret(val string) (redacted bool) {
	v := strings.TrimSpace(val)
	if len(v) < 8 {
		return false
	}
	lower := strings.ToLower(v)
	if strings.Contains(v, "://") {
		rest := v[strings.Index(v, "://")+3:]
		authority := rest
		if i := strings.IndexAny(authority, "/?#"); i >= 0 {
			authority = authority[:i]
		}
		if strings.Contains(authority, "@") {
			return true
		}
	}
	if strings.Contains(lower, "bearer ") && len(v) > 7 {
		return true
	}
	// JWT: three dot-separated base64url segments.
	if strings.Count(v, ".") == 2 {
		parts := strings.Split(v, ".")
		if len(parts[0]) >= 4 && len(parts[1]) >= 4 && len(parts[2]) >= 4 {
			if isProcBase64URLChars(parts[0]) && isProcBase64URLChars(parts[1]) && isProcBase64URLChars(parts[2]) {
				return true
			}
		}
	}
	// Hex credential.
	if len(v) >= 16 && len(v)%2 == 0 {
		hex := true
		hasAlpha := false
		for i := 0; i < len(v); i++ {
			c := v[i]
			if (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
				hasAlpha = true
			} else if !(c >= '0' && c <= '9') {
				hex = false
				break
			}
		}
		if hex && hasAlpha {
			return true
		}
	}
	if procLooksLikePath(v) {
		return false
	}
	// Padded standard base64 credential.
	if len(v) >= 16 && len(v)%4 == 0 && strings.HasSuffix(v, "=") {
		padded := strings.TrimRight(v, "=")
		if len(padded) >= 14 && len(v)-len(padded) <= 2 && isProcBase64Chars(padded) {
			return true
		}
	}
	// Unpadded base64/base64url high-entropy token.
	if len(v) >= 20 && (isProcBase64Chars(v) || isProcBase64URLChars(v)) {
		var hasUpper, hasLower, hasDigit bool
		counts := [256]int{}
		for i := 0; i < len(v); i++ {
			c := v[i]
			counts[c]++
			if c >= 'A' && c <= 'Z' {
				hasUpper = true
			} else if c >= 'a' && c <= 'z' {
				hasLower = true
			} else if c >= '0' && c <= '9' {
				hasDigit = true
			}
		}
		if (hasUpper && hasLower && hasDigit) || strings.ContainsAny(v, "+/=") {
			entropy := 0.0
			n := float64(len(v))
			for _, c := range counts {
				if c > 0 {
					p := float64(c) / n
					entropy -= p * math.Log2(p)
				}
			}
			if entropy >= 3.0 {
				return true
			}
		}
	}
	return false
}

func isProcBase64Chars(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '+' || c == '/' {
			continue
		}
		return false
	}
	return true
}

func isProcBase64URLChars(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func truncateProcUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := 0
	for i := 0; i < len(s); {
		_, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			size = 1
		}
		if i+size > maxBytes {
			break
		}
		i += size
		cut = i
	}
	return s[:cut], true
}

// redactProcCmdline implements the normative PROCESSES.md §6.2 bounded/redacted
// command-line transform. Raw bytes are never logged or persisted.
func redactProcCmdline(data []byte) (string, bool) {
	truncated := len(data) > processesMaxCmdlineBytes
	raw := bytes.TrimRight(data, "\x00\r\n")
	if len(raw) == 0 {
		return "", truncated
	}
	pieces := bytes.Split(raw, []byte{0})
	args := make([]string, 0, len(pieces))
	for _, piece := range pieces {
		args = append(args, sanitizeProcText(string(piece), 0))
	}
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "" {
			continue
		}
		if eq := strings.IndexByte(arg, '='); eq > 0 {
			key := arg[:eq]
			val := arg[eq+1:]
			keyLike := validProcNameChars(key)
			if keyLike && len(key) >= 16 && strings.ContainsAny(key, "abcdefghijklmnopqrstuvwxyz") &&
				strings.ContainsAny(key, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") &&
				!strings.ContainsAny(key, "-_") {
				keyLike = false
			}
			if keyLike {
				if procSensitiveKey(key) || (val != "" && procValueLooksSecret(val)) {
					out = append(out, key+"=[redacted]")
				} else {
					out = append(out, arg)
				}
				continue
			}
		}
		if !procLooksLikePath(arg) && procSensitiveKey(arg) {
			if strings.HasPrefix(arg, "-") {
				out = append(out, arg)
				if i+1 < len(args) && args[i+1] != "" {
					out = append(out, "[redacted]")
					i++
				}
				continue
			}
			out = append(out, "[redacted]")
			continue
		}
		if procValueLooksSecret(arg) {
			out = append(out, "[redacted]")
			continue
		}
		out = append(out, arg)
	}
	joined := strings.Join(out, " ")
	joined, cut := truncateProcUTF8(joined, processesMaxCmdlineBytes)
	if cut {
		truncated = true
	}
	return joined, truncated
}

func parseProcStatCPU(data []byte) (fields [8]int64, cpuCount int, perCPU map[int][8]int64, ok bool) {
	hasCPU := false
	seenN := 0
	perCPU = map[int][8]int64{}
	for _, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
		if ln == "" {
			continue
		}
		f := strings.Fields(ln)
		if len(f) == 0 {
			continue
		}
		if f[0] == "cpu" {
			if len(f) < 5 {
				return fields, 0, nil, false
			}
			for i := 0; i < 8; i++ {
				idx := i + 1
				if idx >= len(f) {
					fields[i] = 0
					continue
				}
				v, vok := parseDecimalNonNeg(f[idx])
				if !vok {
					return fields, 0, nil, false
				}
				fields[i] = v
			}
			hasCPU = true
			continue
		}
		if strings.HasPrefix(f[0], "cpu") && len(f[0]) > 3 {
			if isAllDecimalDigits(f[0][3:]) {
				seenN++
				idxVal, perr := strconv.Atoi(f[0][3:])
				if perr != nil || idxVal < 0 || idxVal > 4096 || len(f) < 5 {
					continue
				}
				var cf [8]int64
				valid := true
				for i := 0; i < 8; i++ {
					fi := i + 1
					if fi >= len(f) {
						cf[i] = 0
						continue
					}
					v, vok := parseDecimalNonNeg(f[fi])
					if !vok {
						valid = false
						break
					}
					cf[i] = v
				}
				if valid {
					perCPU[idxVal] = cf
				}
			}
		}
	}
	if !hasCPU {
		return fields, 0, nil, false
	}
	if seenN == 0 {
		seenN = runtime.NumCPU()
		if seenN < 1 {
			seenN = 1
		}
	}
	return fields, seenN, perCPU, true
}

func round2MaybeNeg(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 {
		return 0
	}
	return math.Round(x*100) / 100
}

// scan performs one bounded procfs scan. It mutates scanner baselines only on
// a successful system-file scan (per-PID problems never fail the scan).
func (sc *procScanner) scan(sampleTimeMs int64, stopCh <-chan struct{}) procScanOutcome {
	canceled := func() bool {
		if stopCh == nil {
			return false
		}
		select {
		case <-stopCh:
			return true
		default:
			return false
		}
	}
	if canceled() {
		return procScanOutcome{OK: false, Canceled: true}
	}
	sysOutcome, ok := sc.scanSystem(sampleTimeMs)
	if !ok {
		return sysOutcome
	}
	rootFd, err := syscall.Open(sc.root, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return procScanOutcome{OK: false, ErrorCode: "proc_root_unreadable"}
	}
	defer syscall.Close(rootFd)
	procNotifyOpen(".")
	dup, derr := syscall.Dup(rootFd)
	if derr != nil {
		return procScanOutcome{OK: false, ErrorCode: "proc_root_unreadable"}
	}
	dirFile := os.NewFile(uintptr(dup), "proc-root")
	names, rerr := dirFile.Readdirnames(-1)
	_ = dirFile.Close()
	if rerr != nil && rerr != io.EOF {
		return procScanOutcome{OK: false, ErrorCode: "proc_root_unreadable"}
	}
	type pidEntry struct {
		pid  int
		name string
	}
	pids := make([]pidEntry, 0, len(names))
	for _, name := range names {
		if !isAllDecimalDigits(name) {
			continue
		}
		v, perr := strconv.ParseInt(name, 10, 64)
		if perr != nil || v < 0 || v > 1<<30 {
			continue
		}
		pids = append(pids, pidEntry{pid: int(v), name: name})
	}
	sort.Slice(pids, func(i, j int) bool {
		if pids[i].pid != pids[j].pid {
			return pids[i].pid < pids[j].pid
		}
		return pids[i].name < pids[j].name
	})
	scan := processesScan{PIDsSeen: len(pids)}
	truncated := len(pids) > processesMaxRows
	if len(pids) > processesMaxRows {
		pids = pids[:processesMaxRows]
	}
	newBaselines := make(map[string]procProcBaseline, len(pids))
	newRows := make([]processesRow, 0, len(pids))
	tasks := processesTasks{}
	var attrIdx *attribIndex
	if sc.realProc && sc.attribCached && sampleTimeMs >= sc.attribAtMs &&
		sampleTimeMs-sc.attribAtMs < 5000 {
		attrIdx = sc.attribCache
	} else {
		attrIdx = scanAttribution(sc.attribRoot)
		if sc.realProc {
			sc.attribCache = attrIdx
			sc.attribAtMs = sampleTimeMs
			sc.attribCached = true
		}
	}
	var newStatic map[string]procStaticCache
	if sc.realProc {
		newStatic = make(map[string]procStaticCache, len(pids))
	}
	totalBytes := sysOutcome.Summary.Memory.TotalBytes
	for _, pe := range pids {
		if canceled() {
			return procScanOutcome{OK: false, Canceled: true}
		}
		procNotifyOpen(pe.name)
		dirfd, oerr := syscall.Openat(rootFd, pe.name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if oerr != nil {
			if oerr == syscall.ENOENT || oerr == syscall.ENOTDIR {
				scan.SkippedMissing++
			} else {
				scan.SkippedDenied++
			}
			continue
		}
		res := procReadAtBounded(dirfd, "stat", 4096, pe.name+"/stat")
		if res.Missing {
			_ = syscall.Close(dirfd)
			scan.SkippedMissing++
			continue
		}
		if res.Denied {
			_ = syscall.Close(dirfd)
			scan.SkippedDenied++
			continue
		}
		line := string(res.Data)
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		parsed, pok := parseProcStatLine(line)
		if !pok {
			_ = syscall.Close(dirfd)
			scan.SkippedMalformed++
			continue
		}
		// Optional files: failures/fallbacks never fail the row.
		comm := sanitizeProcText(parsed.Comm, processesMaxCommBytes)
		id := fmt.Sprintf("%d:%d", parsed.PID, parsed.Starttime)
		var st procStaticCache
		staticHit := false
		if sc.realProc {
			if prev, ok := sc.staticCache[id]; ok && prev.comm == comm &&
				sampleTimeMs >= prev.fetchedAtMs &&
				sampleTimeMs-prev.fetchedAtMs < 8000 {
				st = prev
				staticHit = true
			}
		}
		if !staticHit {
			st = procStaticCache{
				comm: comm, statusUID: -1, fetchedAtMs: sampleTimeMs,
			}
			sr := procReadAtBounded(dirfd, "status", 4096, pe.name+"/status")
			if !sr.Missing && !sr.Denied {
				n, v, vok, uid, uidok := parseProcStatus(sr.Data)
				st.statusName = n
				st.statusRSSKiB = v
				st.statusRSSOK = vok
				st.statusUID = uid
				st.statusUIDOK = uidok
			}
			if !sc.realProc || (attrIdx != nil && attrIdx.hasContainers) {
				if cgres := procReadAtBounded(dirfd, "cgroup", 4096, pe.name+"/cgroup"); !cgres.Missing && !cgres.Denied {
					st.cgroup = string(cgres.Data)
				}
			}
			if cres := procReadAtBounded(dirfd, "cmdline", processesMaxCmdlineBytes+1, pe.name+"/cmdline"); !cres.Missing && !cres.Denied {
				st.cmdline, st.cmdlineTruncated = redactProcCmdline(cres.Data)
			}
		}
		if sc.realProc {
			newStatic[id] = st
		}
		statusUID := st.statusUID
		statusUIDOK := st.statusUIDOK
		statusRSSKiB := st.statusRSSKiB
		statusRSSOK := st.statusRSSOK
		if comm == "" {
			cr := procReadAtBounded(dirfd, "comm", 4096, pe.name+"/comm")
			if !cr.Missing && !cr.Denied {
				cv := strings.TrimRight(string(cr.Data), "\r\n")
				comm = sanitizeProcText(cv, processesMaxCommBytes)
			}
		}
		if comm == "" {
			comm = sanitizeProcText(st.statusName, processesMaxCommBytes)
		}
		var rssPages, virtPages, shrPages int64
		virtAvailable := false
		shrAvailable := false
		rssAvailable := false
		if mres := procReadAtBounded(dirfd, "statm", 4096, pe.name+"/statm"); !mres.Missing && !mres.Denied {
			if sz, res, shr, vok := parseProcStatmStats(mres.Data); vok {
				rssPages = res
				rssAvailable = true
				virtPages = sz
				virtAvailable = true
				shrPages = shr
				shrAvailable = true
			}
		}
		if !rssAvailable && parsed.RSSFromStatOK {
			rssPages = parsed.RSSPages
			rssAvailable = true
		}
		var rssBytes int64
		if rssAvailable {
			rssBytes = rssPages * int64(sc.pageSize)
		} else if statusRSSOK {
			rssBytes = statusRSSKiB * 1024
		}
		var virtBytes int64
		if virtAvailable {
			virtBytes = virtPages * int64(sc.pageSize)
		} else if parsed.VirtOK {
			virtBytes = parsed.VirtBytes
		}
		var shrBytes int64
		if shrAvailable {
			shrBytes = shrPages * int64(sc.pageSize)
		}
		cgroup := st.cgroup
		cmdline := st.cmdline
		cmdlineTruncated := st.cmdlineTruncated
		_ = syscall.Close(dirfd)
		ticks := parsed.UTime + parsed.STime
		prev, hadPrev := sc.baselines[id]
		cpuPct := 0.0
		cpuReady := false
		dtMs := sampleTimeMs - prev.TimeMs
		if hadPrev && dtMs > 0 {
			delta := ticks - prev.Ticks
			if delta < 0 {
				delta = 0
			}
			cpuReady = true
			dtSec := float64(dtMs) / 1000.0
			if dtSec > 0 {
				cpuPct = round2(100.0 * float64(delta) / float64(processesUserHZ) / dtSec)
			}
		}
		newBaselines[id] = procProcBaseline{Ticks: ticks, TimeMs: sampleTimeMs}
		memPct := 0.0
		if totalBytes > 0 {
			memPct = round2(100.0 * float64(rssBytes) / float64(totalBytes))
		}
		uid := statusUID
		if !statusUIDOK {
			uid = -1
		}
		row := processesRow{
			ID: id, PID: parsed.PID, PPID: parsed.PPID,
			User: procUserName(uid), UID: uid, PR: parsed.PR, NI: parsed.NI,
			Comm: comm, State: parsed.State, CPUPct: cpuPct, CPUPctReady: cpuReady,
			VirtBytes: virtBytes, RSSBytes: rssBytes, SHRBytes: shrBytes,
			MemPct: memPct, Threads: parsed.Threads,
			TimeTicks: ticks, Starttime: parsed.Starttime,
			Cmdline: cmdline, CmdlineTruncated: cmdlineTruncated,
			Trich: attrIdx.match(parsed.PID, comm, cgroup),
		}
		newRows = append(newRows, row)
		switch parsed.State {
		case "R":
			tasks.Running++
		case "S", "D", "I":
			tasks.Sleeping++
		case "T", "t":
			tasks.Stopped++
		case "Z":
			tasks.Zombie++
		}
	}
	tasks.Total = len(newRows)
	scan.RowsKept = len(newRows)
	scan.Truncated = truncated
	usersSet := map[int]bool{}
	for _, r := range newRows {
		if r.UID >= 0 {
			usersSet[r.UID] = true
		}
	}
	out := sysOutcome
	out.OK = true
	out.Rows = newRows
	out.Summary.Tasks = tasks
	out.Summary.Users = len(usersSet)
	out.Summary.Scan = scan
	out.Summary.Attribution = computeProcessesAttribution(newRows, attrIdx.meta)
	out.Summary.IntervalMs = sc.intervalMs
	out.Summary.UserHZ = processesUserHZ
	out.Summary.PageSizeBytes = sc.pageSize
	if sc.realProc {
		sc.staticCache = newStatic
	}
	out.Baselines = newBaselines
	sc.baselines = newBaselines
	return out
}

// scanSystem parses the system-wide files and computes summary CPU/memory.
func (sc *procScanner) scanSystem(sampleTimeMs int64) (procScanOutcome, bool) {
	rootFd, err := syscall.Open(sc.root, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return procScanOutcome{OK: false, ErrorCode: "proc_root_unreadable"}, false
	}
	defer syscall.Close(rootFd)
	readReq := func(name string) ([]byte, string) {
		res := procReadAtBounded(rootFd, name, 4096, name)
		if res.Missing || res.Denied {
			return nil, "proc_root_unreadable"
		}
		return res.Data, ""
	}
	loadData, code := readReq("loadavg")
	if code != "" {
		return procScanOutcome{OK: false, ErrorCode: code}, false
	}
	upData, code := readReq("uptime")
	if code != "" {
		return procScanOutcome{OK: false, ErrorCode: code}, false
	}
	memData, code := readReq("meminfo")
	if code != "" {
		return procScanOutcome{OK: false, ErrorCode: code}, false
	}
	statData, code := readReq("stat")
	if code != "" {
		return procScanOutcome{OK: false, ErrorCode: code}, false
	}
	loadavg, lok := parseProcLoadavg(loadData)
	if !lok {
		return procScanOutcome{OK: false, ErrorCode: "proc_stat_malformed"}, false
	}
	uptime, uok := parseProcUptime(upData)
	if !uok {
		return procScanOutcome{OK: false, ErrorCode: "proc_stat_malformed"}, false
	}
	memTotal, memFree, memAvail, buffers, cached, swapTotal, swapFree, _, mok := parseProcMeminfo(memData)
	if !mok {
		return procScanOutcome{OK: false, ErrorCode: "proc_stat_malformed"}, false
	}
	cpuFields, cpuCount, perCPUFields, cok := parseProcStatCPU(statData)
	if !cok {
		return procScanOutcome{OK: false, ErrorCode: "proc_stat_malformed"}, false
	}
	summary := defaultProcessesSummary(sc.intervalMs)
	summary.State = "ok"
	summary.SampledAt = sampleTimeMs
	summary.Sample = -1
	summary.IntervalMs = sc.intervalMs
	summary.PageSizeBytes = sc.pageSize
	summary.UserHZ = processesUserHZ
	summary.UptimeSeconds = uptime
	summary.ClockTime = formatProcessClock(sampleTimeMs)
	summary.Loadavg = loadavg
	cpu := processesCPU{Count: cpuCount, Ready: false, PerCPU: []processesCPUEntry{}}
	if sc.cpuBase != nil {
		var d [8]int64
		var total int64
		var anyDelta bool
		for i := 0; i < 8; i++ {
			d[i] = cpuFields[i] - sc.cpuBase.Fields[i]
			if d[i] < 0 {
				d[i] = 0
			}
			if d[i] > 0 {
				anyDelta = true
			}
			total += d[i]
		}
		if anyDelta && total > 0 {
			pct := func(v int64) float64 { return round2(100.0 * float64(v) / float64(total)) }
			cpu.Ready = true
			cpu.UserPct = round2(100.0 * float64(d[0]+d[1]) / float64(total))
			cpu.NicePct = pct(d[1])
			cpu.SystemPct = pct(d[2])
			cpu.IdlePct = pct(d[3])
			cpu.IowaitPct = pct(d[4])
			cpu.IrqPct = pct(d[5])
			cpu.SoftirqPct = pct(d[6])
			cpu.StealPct = pct(d[7])
			cpu.BusyPct = 100.0 - cpu.IdlePct
			if cpu.BusyPct < 0 {
				cpu.BusyPct = 0
			}
			if cpu.BusyPct > 100 {
				cpu.BusyPct = 100
			}
			cpu.BusyPct = round2(cpu.BusyPct)
		}
	}
	indices := make([]int, 0, len(perCPUFields))
	for idx := range perCPUFields {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	for _, idx := range indices {
		entry := processesCPUEntry{Index: idx, Ready: false}
		if sc.cpuBase != nil {
			if prev, ok := sc.cpuBase.PerCPU[idx]; ok {
				var d [8]int64
				var total int64
				var anyDelta bool
				for i := 0; i < 8; i++ {
					d[i] = perCPUFields[idx][i] - prev[i]
					if d[i] < 0 {
						d[i] = 0
					}
					if d[i] > 0 {
						anyDelta = true
					}
					total += d[i]
				}
				if anyDelta && total > 0 {
					pct := func(v int64) float64 { return round2(100.0 * float64(v) / float64(total)) }
					entry.Ready = true
					entry.UserPct = pct(d[0])
					entry.NicePct = pct(d[1])
					entry.SystemPct = pct(d[2])
					entry.IdlePct = pct(d[3])
					entry.IowaitPct = pct(d[4])
					entry.IrqPct = pct(d[5])
					entry.SoftirqPct = pct(d[6])
					entry.StealPct = pct(d[7])
					entry.BusyPct = 100.0 - entry.IdlePct
					if entry.BusyPct < 0 {
						entry.BusyPct = 0
					}
					if entry.BusyPct > 100 {
						entry.BusyPct = 100
					}
					entry.BusyPct = round2(entry.BusyPct)
				}
			}
		}
		cpu.PerCPU = append(cpu.PerCPU, entry)
	}
	summary.CPU = cpu
	sc.cpuBase = &procCpuBaseline{
		Fields: cpuFields, PerCPU: perCPUFields, TimeMs: sampleTimeMs,
	}
	memUsed := memTotal - memAvail
	if memUsed < 0 {
		memUsed = 0
	}
	swapUsed := swapTotal - swapFree
	if swapUsed < 0 {
		swapUsed = 0
	}
	buffCache := buffers + cached
	if buffCache > memTotal && memTotal > 0 {
		buffCache = memTotal
	}
	summary.Memory = processesMemory{
		TotalBytes: memTotal, FreeBytes: memFree, AvailableBytes: memAvail,
		UsedBytes: memUsed, BuffersBytes: buffers, CachedBytes: cached,
		BuffCacheBytes: buffCache,
	}
	summary.Swap = processesSwap{TotalBytes: swapTotal, FreeBytes: swapFree, UsedBytes: swapUsed}
	out := procScanOutcome{OK: true, Summary: summary}
	return out, true
}

/* ------------------------------------------------------------------------- */
/* Live sampler */

type procSampler struct {
	svc        *contextService
	intervalMs int
	root       string
	attribRoot string
	stopCh     chan struct{}
	refreshCh  chan struct{}
	wakeCh     chan struct{}
	done       chan struct{}
	start      time.Time
	pauseMu    sync.Mutex
	paused     bool
	hidden     bool
}

func (ps *procSampler) setPaused(p bool) {
	if ps == nil {
		return
	}
	ps.pauseMu.Lock()
	changed := ps.paused != p
	ps.paused = p
	ps.pauseMu.Unlock()
	if !changed {
		return
	}
	select {
	case ps.wakeCh <- struct{}{}:
	default:
	}
}

func (ps *procSampler) isPaused() bool {
	if ps == nil {
		return false
	}
	ps.pauseMu.Lock()
	p := ps.paused
	ps.pauseMu.Unlock()
	return p
}

func (ps *procSampler) setHidden(hidden bool) {
	if ps == nil {
		return
	}
	ps.pauseMu.Lock()
	ps.hidden = hidden
	ps.pauseMu.Unlock()
}

func (ps *procSampler) isHidden() bool {
	if ps == nil {
		return false
	}
	ps.pauseMu.Lock()
	v := ps.hidden
	ps.pauseMu.Unlock()
	return v
}

// processesVisibleOnScreen reports whether the singleton top view is currently
// placed in a live pane of the active layout (buried ring/history views and
// top covered by another builtin count as hidden so the sampler can back off).
func (s *contextService) processesVisibleOnScreen() bool {
	rec := s.processesSingleton()
	if rec == nil {
		return false
	}
	if s.vm == nil {
		return true
	}
	for _, p := range s.vm.allAreaPanes() {
		if p != nil && p.View == rec.ID {
			return true
		}
	}
	return false
}

// procWakeIfVisible wakes a hidden/backed-off sampler immediately when a
// request brings the top view back into a live pane. It is a no-op while the
// top pane is already visible so ordinary typing/focus requests do not force
// extra /proc scans.
func (s *contextService) procWakeIfVisible() {
	if s == nil || s.procSampler == nil || !s.procSampler.isHidden() {
		return
	}
	if !s.procHasSubscribers() || !s.processesVisibleOnScreen() {
		return
	}
	select {
	case s.procSampler.wakeCh <- struct{}{}:
	default:
	}
}

func (s *contextService) procIntervalMs() int {
	if !s.procTickExplicit {
		s.procMu.Lock()
		override := s.procIntervalOverride
		s.procMu.Unlock()
		if override >= 100 && override <= 60000 {
			return override
		}
		if s.profileConfig != nil {
			if _, present := s.profileConfig.Options["top.intervalMs"]; present {
				if n := s.topOptionInt("top.intervalMs", 0, 100, 60000); n > 0 {
					return n
				}
			}
		}
	}
	if s.procTickMs < 1 || s.procTickMs > 60000 {
		return 1000
	}
	return s.procTickMs
}

func (s *contextService) setProcIntervalOverride(ms int) bool {
	if s == nil || s.procTickExplicit {
		return false
	}
	if ms < 100 || ms > 60000 {
		return false
	}
	s.procMu.Lock()
	changed := s.procIntervalOverride != ms
	s.procIntervalOverride = ms
	s.procMu.Unlock()
	if changed {
		if rec := s.processesSingleton(); rec != nil && rec.Processes != nil {
			rec.Processes.Summary.IntervalMs = ms
		}
		if s.procSampler != nil {
			select {
			case s.procSampler.wakeCh <- struct{}{}:
			default:
			}
		}
	}
	return changed
}

func (s *contextService) procRootPath() string {
	if s.procRoot == "" {
		return "/proc"
	}
	return s.procRoot
}

func (s *contextService) procAttribRootPath() string {
	return s.procAttribRoot
}

func (s *contextService) startProcessesLiveSampler() {
	if s.procManualTick || s.procAccessMode == "off" {
		return
	}
	if s.procSampler != nil {
		return
	}
	ps := &procSampler{
		svc:        s,
		intervalMs: s.procIntervalMs(),
		root:       s.procRootPath(),
		attribRoot: s.procAttribRootPath(),
		stopCh:     make(chan struct{}),
		refreshCh:  make(chan struct{}, 1),
		wakeCh:     make(chan struct{}, 1),
		done:       make(chan struct{}),
		start:      time.Now(),
	}
	s.procSampler = ps
	s.procStatsReset()
	go ps.run()
}

func (s *contextService) stopProcessesSampler() {
	ps := s.procSampler
	if ps == nil {
		return
	}
	s.procSampler = nil
	select {
	case <-ps.stopCh:
	default:
		close(ps.stopCh)
	}
	select {
	case <-ps.done:
	case <-time.After(150 * time.Millisecond):
	}
	// Discard any pending handoff for the stopped view.
	s.procMu.Lock()
	s.procPending = nil
	s.procMu.Unlock()
}

func (ps *procSampler) run() {
	defer close(ps.done)
	sc := newProcScanner(ps.root, ps.attribRoot, ps.intervalMs)
	for {
		intervalMs := ps.svc.procIntervalMs()
		ps.intervalMs = intervalMs
		sc.intervalMs = intervalMs
		forceRefresh := false
		if ps.isPaused() {
			// Paused: block automatic sampling until resume, explicit refresh,
			// or stop. A refresh performs one one-shot scan while staying paused.
			select {
			case <-ps.stopCh:
				return
			case <-ps.wakeCh:
				continue
			case <-ps.refreshCh:
				forceRefresh = true
			}
		} else {
			// Consume any queued refresh trigger together with this scan.
			select {
			case <-ps.refreshCh:
				forceRefresh = true
			default:
			}
		}
		if ps.isPaused() && !forceRefresh {
			continue
		}
		select {
		case <-ps.stopCh:
			return
		default:
		}
		scanStart := time.Now()
		sampleTime := int64(time.Since(ps.start) / time.Millisecond)
		out := sc.scan(sampleTime, ps.stopCh)
		dur := time.Since(scanStart)
		if out.Canceled {
			select {
			case <-ps.stopCh:
				return
			default:
			}
		}
		durMs := dur.Milliseconds()
		if durMs < 0 {
			durMs = 0
		}
		ps.svc.procRecordScanStat(durMs, durMs >= int64(intervalMs))
		if durMs >= int64(intervalMs) {
			// Approximate skipped automatic ticks while this scan ran long.
			skipped := durMs / int64(intervalMs)
			if skipped > 0 {
				ps.svc.procAddSkipped(skipped)
			}
		}
		if !ps.svc.procHandoff(out, sampleTime, forceRefresh) {
			return
		}
		if ps.isPaused() {
			continue
		}
		// With no processes-authorized subscriber (for example a detached old
		// service generation with a restored top view), the list cannot be on
		// screen; back off to a slow cadence instead of scanning /proc every
		// tick. A new authorized subscriber wakes refreshCh immediately.
		visible := ps.svc.processesVisibleOnScreen()
		ps.setHidden(!visible)
		wait := time.Duration(intervalMs) * time.Millisecond
		if !ps.svc.procHasSubscribers() || !visible {
			waitMs := int64(intervalMs) * 4
			if waitMs < 4000 {
				waitMs = 4000
			}
			if waitMs > 30000 {
				waitMs = 30000
			}
			if waitMs > int64(wait/time.Millisecond) {
				wait = time.Duration(waitMs) * time.Millisecond
			}
		}
		if durMs >= int64(intervalMs) {
			backoffMs := durMs
			if backoffMs < int64(intervalMs) {
				backoffMs = int64(intervalMs)
			}
			if capMs := int64(5 * intervalMs); backoffMs > capMs {
				backoffMs = capMs
			}
			if backoffMs > int64(wait/time.Millisecond) {
				wait = time.Duration(backoffMs) * time.Millisecond
			}
		}
		timer := time.NewTimer(wait)
		select {
		case <-ps.stopCh:
			timer.Stop()
			return
		case <-ps.wakeCh:
			timer.Stop()
		case <-ps.refreshCh:
			timer.Stop()
		case <-timer.C:
			timer.Stop()
		}
	}
}

/* ------------------------------------------------------------------------- */
/* Sample application and handoff stats */

type procPendingSample struct {
	outcome    procScanOutcome
	sampleTime int64
	refresh    bool
}

func (s *contextService) procHandoff(out procScanOutcome, sampleTime int64, refresh bool) bool {
	select {
	case <-s.stopCh:
		return false
	default:
	}
	s.procMu.Lock()
	if s.procPending != nil {
		s.procCoalesced++
	}
	s.procPending = &procPendingSample{outcome: out, sampleTime: sampleTime, refresh: refresh}
	s.procMu.Unlock()
	select {
	case s.procNotify <- struct{}{}:
	default:
	}
	return true
}

func (s *contextService) procNotifyCh() <-chan struct{} {
	if s.procNotify == nil {
		return nil
	}
	return s.procNotify
}

// procSubscriberAdded/Removed track processes-authorized subscribers under
// procMu so the sampler goroutine can back off safely when no window can see
// the top list. A new subscriber wakes an idle/backed-off sampler immediately.
func (s *contextService) procSubscriberAdded() {
	if s == nil {
		return
	}
	s.procMu.Lock()
	s.procSubs++
	s.procMu.Unlock()
	if s.procSampler != nil {
		select {
		case s.procSampler.refreshCh <- struct{}{}:
		default:
		}
	}
}

func (s *contextService) procSubscriberRemoved() {
	if s == nil {
		return
	}
	s.procMu.Lock()
	if s.procSubs > 0 {
		s.procSubs--
	}
	s.procMu.Unlock()
}

func (s *contextService) procHasSubscribers() bool {
	if s == nil {
		return false
	}
	s.procMu.Lock()
	v := s.procSubs > 0
	s.procMu.Unlock()
	return v
}

func (s *contextService) handleProcessesPending() {
	s.procMu.Lock()
	p := s.procPending
	s.procPending = nil
	s.procMu.Unlock()
	if p == nil {
		return
	}
	rec := s.processesSingleton()
	if rec == nil || rec.Processes == nil {
		return
	}
	if rec.Processes.Paused && !p.refresh {
		return
	}
	s.applyProcessesOutcome(rec, p.outcome, p.sampleTime, true)
}

func (s *contextService) procStatsReset() {
	s.procMu.Lock()
	s.procSamples = 0
	s.procSkipped = 0
	s.procCoalesced = 0
	s.procLastDurMs = 0
	s.procMu.Unlock()
}

func (s *contextService) procRecordScanStat(durMs int64, over bool) {
	s.procMu.Lock()
	s.procLastDurMs = durMs
	s.procSamples++
	s.procMu.Unlock()
	_ = over
}

func (s *contextService) procAddSkipped(n int64) {
	s.procMu.Lock()
	s.procSkipped += n
	s.procMu.Unlock()
}

func (s *contextService) processesSingleton() *serviceViewRec {
	if s.vm == nil {
		return nil
	}
	for _, rec := range s.vm.views {
		if rec != nil && rec.Kind == viewKindProcesses {
			return rec
		}
	}
	return nil
}

// applyProcessesOutcome applies one successful or failed sample to rec.
func (s *contextService) applyProcessesOutcome(rec *serviceViewRec, out procScanOutcome, sampleTimeMs int64, emitEvent bool) bool {
	if rec == nil || rec.Processes == nil || out.Canceled {
		return false
	}
	st := rec.Processes
	oldSig := observableProcessesSignature(st)
	pageSize := os.Getpagesize()
	interval := s.procIntervalMs()
	if out.OK {
		st.HasSample = true
		st.Sample++
		st.SampledAt = sampleTimeMs
		st.State = "ok"
		st.ErrorCode = ""
		st.Rows = out.Rows
		st.Summary = out.Summary
		st.Summary.State = "ok"
		st.Summary.Stale = false
		st.Summary.Error = ""
		st.Summary.Sample = st.Sample
		st.Summary.SampledAt = sampleTimeMs
		st.Summary.IntervalMs = interval
		st.Summary.UserHZ = processesUserHZ
		st.Summary.PageSizeBytes = pageSize
	} else {
		code := out.ErrorCode
		if code == "" {
			code = "proc_root_unreadable"
		}
		st.ErrorCode = code
		if !st.HasSample {
			st.State = "error"
			if st.Sample < 0 {
				st.Sample = 0
			}
			st.SampledAt = sampleTimeMs
			st.Rows = []processesRow{}
			sum := defaultProcessesSummary(interval)
			sum.State = "error"
			sum.Stale = false
			sum.Error = code
			sum.Sample = st.Sample
			sum.SampledAt = sampleTimeMs
			sum.ClockTime = formatProcessClock(sampleTimeMs)
			sum.Users = 0
			sum.PageSizeBytes = pageSize
			st.Summary = sum
		} else {
			st.State = "stale"
			st.Summary.State = "stale"
			st.Summary.Stale = true
			st.Summary.Error = code
			st.Summary.IntervalMs = interval
			st.Summary.UserHZ = processesUserHZ
			st.Summary.PageSizeBytes = pageSize
			// Keep last successful rows/summary and sample/sampled_at.
		}
	}
	s.processesReconcileAndClamp(rec)
	newSig := observableProcessesSignature(st)
	changed := !bytes.Equal(oldSig, newSig)
	if changed {
		st.bumpRevision()
		if emitEvent {
			s.publishProcessesUpdate(rec.ID)
		}
	}
	return changed
}

// resetProcessesPaneScroll returns every pane occurrence of the processes
// view to the top of its table and reports whether any pane scroll changed.
func (s *contextService) resetProcessesPaneScroll(viewID string) bool {
	if s == nil || s.vm == nil || viewID == "" {
		return false
	}
	changed := false
	for _, p := range s.vm.allAreaPanes() {
		if p == nil || p.View != viewID {
			continue
		}
		if p.ScrollY != 0 {
			p.ScrollY = 0
			changed = true
		}
	}
	return changed
}

// processesReconcileAndClamp reconciles cursor/selection and clamps every
// pane showing rec to the current filtered row count.
func (s *contextService) processesReconcileAndClamp(rec *serviceViewRec) {
	if rec == nil || rec.Processes == nil || s.vm == nil {
		return
	}
	rows := processesFilteredSorted(rec.Processes)
	rec.Processes.reconcileCursor(rows)
	N := len(rows)
	if N < 0 {
		N = 0
	}
	_, viewports, _ := s.vm.buildLayout(s.core)
	for _, p := range s.vm.allAreaPanes() {
		if p == nil || p.View != rec.ID {
			continue
		}
		paneRows := 1
		if vp := viewports[p.ID]; vp != nil && vp.Rows > 0 {
			paneRows = vp.Rows
		}
		tableRows := paneTableRowsFor(rec, paneRows)
		maxScroll := N - tableRows
		if maxScroll < 0 {
			maxScroll = 0
		}
		if p.ScrollY > maxScroll {
			p.ScrollY = maxScroll
		}
		if p.ScrollY < 0 {
			p.ScrollY = 0
		}
	}
}

// publishProcessesUpdate sends the additive coalesced processes-update event
// to authorized subscribers only; unauthorized subscribers never receive it.
func (s *contextService) publishProcessesUpdate(viewID string) {
	rec := s.vm.byID[viewID]
	if rec == nil || rec.Kind != viewKindProcesses || rec.Processes == nil {
		return
	}
	if len(s.subscribers) == 0 {
		return
	}
	var payloadJSON []byte
	for _, sub := range s.subscribers {
		if sub == nil || sub.owner == nil || !sub.owner.processesGranted {
			continue
		}
		if payloadJSON == nil {
			p, _, _, _, _, _ := s.buildProcessesSurface(rec, true, s.procAccessMode)
			payloadJSON = jsonValueBytes(p)
		}
		subJSON := jsonValueBytes(sub.id)
		idJSON := jsonValueBytes(viewID)
		st := rec.Processes
		rev := st.Revision
		sampled := st.SampledAt
		b := make([]byte, 0, len(payloadJSON)+len(subJSON)+len(idJSON)+128)
		b = append(b, `{"v":1,"type":"event","event":"processes-update","subscriber":`...)
		b = append(b, subJSON...)
		b = append(b, `,"seq":`...)
		b = strconv.AppendInt(b, int64(s.seq), 10)
		b = append(b, `,"view_id":`...)
		b = append(b, idJSON...)
		b = append(b, `,"revision":`...)
		b = strconv.AppendInt(b, int64(rev), 10)
		b = append(b, `,"sampled_at":`...)
		b = strconv.AppendInt(b, sampled, 10)
		b = append(b, `,"processes":`...)
		b = append(b, payloadJSON...)
		b = append(b, '}', '\n')
		sub.enqueue(b)
	}
}

/* ------------------------------------------------------------------------- */
/* Surface payload building */

func processesTreeIndent(depth int) string {
	if depth <= 0 {
		return ""
	}
	if depth > processesMaxTreeIndentDepth {
		depth = processesMaxTreeIndentDepth
	}
	return strings.Repeat("  ", depth)
}

func processesRowCells(r processesRow, mode string) (string, []viewCell) {
	cpuText := "0"
	if r.CPUPctReady {
		cpuText = fmt.Sprintf("%.2f", r.CPUPct)
	}
	command := r.Comm
	if processesNormalizeCommandMode(mode) == "full" && r.Cmdline != "" {
		command = r.Cmdline
	}
	command = processesTreeIndent(r.Depth) + command
	trich := processesRowTrich(r)
	parts := []string{
		strconv.Itoa(r.PID),
		r.User,
		strconv.Itoa(r.PR),
		strconv.Itoa(r.NI),
		strconv.FormatInt(r.VirtBytes, 10),
		strconv.FormatInt(r.RSSBytes, 10),
		strconv.FormatInt(r.SHRBytes, 10),
		r.State,
		cpuText,
		fmt.Sprintf("%.2f", r.MemPct),
		strconv.FormatInt(r.TimeTicks, 10),
		command,
		trich.Profile,
		trich.Context,
		trich.Kind,
		processesTrichRef(r),
	}
	text := strings.Join(parts, " ")
	cells := make([]viewCell, 0, len(parts))
	x := 0
	for _, part := range parts {
		cols := utf8.RuneCountInString(part)
		cells = append(cells, viewCell{Text: part, X: x, Cols: cols, forceX: true})
		x += cols + 1
	}
	return text, cells
}

// processesHeaderRows mirrors the host procps multi-line header: title, Tasks,
// one %CpuN line per sampled CPU when showPerCPU is enabled (otherwise one
// aggregate %Cpu(s) line), MiB Mem and MiB Swap lines when showMemLines is
// enabled, state/attribution line, then the column header row.
func processesHeaderRows(sum *processesSummary, showPerCPU, showMemLines bool) int {
	cpuLines := 1
	if showPerCPU {
		if sum != nil && len(sum.CPU.PerCPU) > 0 {
			cpuLines = len(sum.CPU.PerCPU)
		}
	}
	summaryRows := 3 + cpuLines // title, Tasks, CPU lines, state line
	if showMemLines {
		summaryRows += 2
	}
	return summaryRows + 1
}

// buildProcessesSurface builds the processes payload + generic surface row
// window for a representative pane. paneRows/scrollY come from the selected
// pane viewport. When granted is false a redacted placeholder is returned and
// all display rows are empty.
func (s *contextService) buildProcessesSurface(rec *serviceViewRec, granted bool, accessMode string) (*processesPayload, []viewRowItem, viewCursorState, viewSelectionState, int, int) {
	paneRows := 23
	scrollY := 0
	var displayPane *paneState
	if s.vm != nil {
		if p := s.vm.activePaneState(); p != nil && p.View == rec.ID {
			displayPane = p
		}
		if displayPane == nil {
			for _, p := range s.vm.allPanes() {
				if p != nil && p.View == rec.ID {
					displayPane = p
					break
				}
			}
		}
		if displayPane == nil {
			displayPane = s.vm.paneShowingView(rec.ID)
		}
	}
	if displayPane != nil {
		scrollY = displayPane.ScrollY
		if s.core != nil {
			_, viewports, _ := s.vm.buildLayout(s.core)
			if vp := viewports[displayPane.ID]; vp != nil && vp.Rows > 0 {
				paneRows = vp.Rows
			}
		}
	} else if s.core != nil {
		paneRows = s.core.Rows - 1
		if paneRows < 1 {
			paneRows = 1
		}
	}
	if paneRows < 1 {
		paneRows = 1
	}
	return s.buildProcessesSurfaceWithPane(rec, granted, accessMode, displayPane, paneRows, scrollY)
}

func (s *contextService) buildProcessesSurfaceWithPane(rec *serviceViewRec, granted bool, accessMode string, displayPane *paneState, paneRows, scrollY int) (*processesPayload, []viewRowItem, viewCursorState, viewSelectionState, int, int) {
	if paneRows < 1 {
		paneRows = 1
	}
	if !granted {
		reason := "capability_denied"
		if accessMode == "off" {
			reason = "processes_disabled"
		}
		return redactedProcessesPayload(reason), nil,
			viewCursorState{Kind: "none"}, viewSelectionState{Kind: "none"}, 0, 0
	}
	st := rec.Processes
	if st == nil {
		st = s.newProcessesState()
	}
	rows := processesFilteredSorted(st)
	N := len(rows)
	tableRows := paneTableRowsFor(rec, paneRows)
	// Reconcile local cursor view without mutating state.
	cursorIdx := 0
	selectedID := ""
	if N > 0 {
		if st.SelectedID != "" {
			found := false
			for i := range rows {
				if rows[i].ID == st.SelectedID {
					cursorIdx = i
					found = true
					break
				}
			}
			if !found {
				cursorIdx = st.Cursor
			}
		} else {
			cursorIdx = st.Cursor
		}
		if cursorIdx < 0 {
			cursorIdx = 0
		}
		if cursorIdx >= N {
			cursorIdx = N - 1
		}
		selectedID = rows[cursorIdx].ID
	}
	maxScroll := N - tableRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	effScroll := scrollY
	if effScroll < 0 {
		effScroll = 0
	}
	if effScroll > maxScroll {
		effScroll = maxScroll
	}
	rowStart := 0
	if N > 0 {
		rowStart = effScroll
		if rowStart >= N {
			rowStart = N - 1
		}
	}
	avail := 0
	if N > rowStart {
		avail = N - rowStart
	}
	viewLimit := tableRows + 2*processesOverscan
	if viewLimit < 0 {
		viewLimit = 0
	}
	ideal := avail
	if ideal > viewLimit {
		ideal = viewLimit
	}
	rowCapCut := false
	W := ideal
	if W > processesMaxWindowRows {
		W = processesMaxWindowRows
		rowCapCut = true
	}
	budget := processesMaxWindowBytes
	usedBytes := 0
	byteCut := false
	included := make([]processesRow, 0, W)
	for i := 0; i < W; i++ {
		row := rows[rowStart+i]
		wireLen := len(jsonValueBytes(row))
		if len(included) > 0 && usedBytes+wireLen > budget {
			byteCut = true
			break
		}
		usedBytes += wireLen
		included = append(included, row)
	}
	truncated := rowCapCut || byteCut
	// Summary state normalization (keeps default pending summary sane).
	sum := st.Summary
	sum.Sample = st.Sample
	sum.SampledAt = st.SampledAt
	sum.IntervalMs = s.procIntervalMs()
	sum.UserHZ = processesUserHZ
	sum.PageSizeBytes = os.Getpagesize()
	if sum.ClockTime == "" {
		sum.ClockTime = formatProcessClock(sum.SampledAt)
	}
	switch st.State {
	case "ok":
		sum.State = "ok"
		sum.Stale = false
		sum.Error = ""
	case "stale":
		sum.State = "stale"
		sum.Stale = true
		sum.Error = st.ErrorCode
	case "error":
		sum.State = "error"
		sum.Stale = false
		sum.Error = st.ErrorCode
	default:
		sum.State = "pending"
		sum.Stale = false
		sum.Error = ""
	}
	key := st.SortKey
	if !validProcessesSortKey(key) {
		key = "cpu_pct"
	}
	dir := st.SortDir
	if dir != "asc" && dir != "desc" {
		dir = defaultProcessesDirection(key)
	}
	filterCopy := st.Filter
	selPtr := (*processesSelection)(nil)
	if N > 0 {
		selPtr = &processesSelection{Row: cursorIdx, RowID: selectedID, PID: rows[cursorIdx].PID}
	}
	payload := &processesPayload{
		Kind:          viewKindProcesses,
		Available:     true,
		Summary:       &sum,
		Columns:       processesColumns(),
		Rows:          included,
		RowStart:      rowStart,
		RowCount:      N,
		FilteredCount: N,
		Revision:      st.Revision,
		Sort:          &processesSort{Key: key, Direction: dir},
		Filter:        &filterCopy,
		Cursor:        &processesCursor{Row: cursorIdx, RowID: selectedID},
		Selection:     selPtr,
		Window: &processesWindow{
			StartRow: rowStart, RowCount: len(included),
			Overscan: processesOverscan, MaxRows: processesMaxWindowRows,
			MaxBytes: processesMaxWindowBytes, Truncated: truncated,
		},
		Detail:       buildProcessesDetail(st, rows, selectedID, sum.UptimeSeconds),
		CommandMode:  processesCommandMode(st),
		ShowPerCPU:   st.ShowPerCPU,
		ShowMemLines: st.ShowMemLines,
		ShowTree:     st.ShowTree,
		Paused:       st.Paused,
	}
	displayRows := make([]viewRowItem, 0, len(included))
	for i, row := range included {
		text, cells := processesRowCells(row, processesCommandMode(st))
		displayRows = append(displayRows, viewRowItem{
			Row: rowStart + i, ID: row.ID, Kind: "process", Text: text, Cells: cells,
		})
	}
	cur := viewCursorState{Kind: "none"}
	sel := viewSelectionState{Kind: "none"}
	if N > 0 {
		cur = viewCursorState{Kind: "row", Row: cursorIdx, RowID: selectedID, Col: 0, Line: cursorIdx, Offset: 0, X: 0, Y: cursorIdx}
		sel = viewSelectionState{Kind: "row", Row: cursorIdx, RowID: selectedID, Items: []string{selectedID}}
	}
	return payload, displayRows, cur, sel, rowStart, N
}

// MarshalJSON keeps existing viewCell output byte-compatible while allowing
// processes table cells to explicitly include x:0/cols:0.
func (c viewCell) MarshalJSON() ([]byte, error) {
	if c.forceX {
		type cellX struct {
			Text   string         `json:"text"`
			Kind   string         `json:"kind,omitempty"`
			X      int            `json:"x"`
			Cols   int            `json:"cols"`
			Action map[string]any `json:"action,omitempty"`
		}
		return json.Marshal(cellX{Text: c.Text, Kind: c.Kind, X: c.X, Cols: c.Cols, Action: c.Action})
	}
	type alias viewCell
	return json.Marshal(alias(c))
}

/* ------------------------------------------------------------------------- */
/* Options, capability grant, lifecycle, manual scanner helper */

// ProcessesOptions configures the headless processes/top surface.
type ProcessesOptions struct {
	Root           string
	AttribRoot     string
	TickMs         int
	TickMsExplicit bool
	ManualTick     bool
	Access         string
}

func DefaultProcessesOptions() ProcessesOptions {
	return ProcessesOptions{Root: "/proc", TickMs: 1000, Access: "host"}
}

func NormalizeProcessesOptions(opts ProcessesOptions) ProcessesOptions {
	def := DefaultProcessesOptions()
	if opts.Root == "" {
		opts.Root = def.Root
	}
	if opts.TickMs < 1 || opts.TickMs > 60000 {
		opts.TickMs = def.TickMs
	}
	if opts.Access != "host" && opts.Access != "socket" && opts.Access != "off" {
		opts.Access = def.Access
	}
	return opts
}

func (s *contextService) applyProcessesOptions(opts ProcessesOptions) {
	opts = NormalizeProcessesOptions(opts)
	s.procRoot = opts.Root
	s.procTickMs = opts.TickMs
	s.procTickExplicit = opts.TickMsExplicit
	s.procManualTick = opts.ManualTick
	s.procAccessMode = opts.Access
	s.procAttribRoot = opts.AttribRoot
}

// topOptionValue returns a raw effective profile-config option value without
// logging or echoing it.
func (s *contextService) topOptionValue(name string) (any, bool) {
	if s == nil || s.profileConfig == nil {
		return nil, false
	}
	v, ok := s.profileConfig.Options[name]
	return v, ok
}

func (s *contextService) topOptionBool(name string, def bool) bool {
	v, ok := s.topOptionValue(name)
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

func (s *contextService) topOptionInt(name string, def, min, max int) int {
	v, ok := s.topOptionValue(name)
	if !ok {
		return def
	}
	okv, _, _ := ValidateOptionValue(name, v)
	if !okv {
		return def
	}
	n, isInt, ok := optionNumber(v)
	if !ok || !isInt || n < float64(min) || n > float64(max) {
		return def
	}
	return int(n)
}

func (s *contextService) topOptionString(name, def string, allowed ...string) string {
	v, ok := s.topOptionValue(name)
	if !ok {
		return def
	}
	str, ok := v.(string)
	if !ok {
		return def
	}
	if len(allowed) == 0 {
		return str
	}
	for _, a := range allowed {
		if str == a {
			return str
		}
	}
	return def
}

// newProcessesState applies the effective top.* option defaults (from the
// merged profile config) to a fresh processes view state. Explicit per-view
// actions/restore config still override these defaults; no process data or
// option values are logged.
func (s *contextService) newProcessesState() *processesState {
	if s == nil {
		return newProcessesState(1000)
	}
	interval := s.procIntervalMs()
	if s.profileConfig == nil {
		return newProcessesState(interval)
	}
	st := newProcessesState(interval)
	key := s.topOptionString("top.sort.field", st.SortKey)
	if validProcessesSortKey(key) {
		st.SortKey = key
	}
	if _, present := s.topOptionValue("top.sort.direction"); present {
		st.SortDir = s.topOptionString("top.sort.direction", defaultProcessesDirection(st.SortKey), "asc", "desc")
	} else {
		st.SortDir = defaultProcessesDirection(st.SortKey)
	}
	st.CommandMode = s.topOptionString("top.commandMode", st.CommandMode, "full", "comm")
	st.ShowPerCPU = s.topOptionBool("top.showPerCpu", st.ShowPerCPU)
	st.ShowMemLines = s.topOptionBool("top.showMemLines", st.ShowMemLines)
	return st
}

func (s *contextService) processesGrantFor(role, transport string, requestedProc, hostTokenOK bool) bool {
	mode := s.procAccessMode
	if mode == "" {
		mode = "host"
	}
	if mode == "off" {
		return false
	}
	if roleRank(role) < 2 {
		return false
	}
	switch mode {
	case "socket":
		return requestedProc
	case "host":
		if transport == "stdio" {
			return true
		}
		return requestedProc && hostTokenOK && s.hostToken != ""
	}
	return false
}

func (s *contextService) processesLifecycleStatus() map[string]any {
	s.procMu.Lock()
	samples := s.procSamples
	skipped := s.procSkipped
	coalesced := s.procCoalesced
	lastDur := s.procLastDurMs
	s.procMu.Unlock()
	rec := s.processesSingleton()
	running := rec != nil && rec.Processes != nil && s.procAccessMode != "off" &&
		(s.procSampler != nil || s.procManualTick)
	paused := rec != nil && rec.Processes != nil && rec.Processes.Paused
	return map[string]any{
		"running":           running,
		"paused":            paused,
		"interval_ms":       s.procIntervalMs(),
		"mode":              s.procAccessMode,
		"manual_tick":       s.procManualTick,
		"samples":           samples,
		"skipped_backoff":   skipped,
		"samples_coalesced": coalesced,
		"last_duration_ms":  lastDur,
	}
}

func (s *contextService) manualProcessesScan(sampleTimeMs int64) procScanOutcome {
	if s.procScanner == nil {
		s.procScanner = newProcScanner(s.procRootPath(), s.procAttribRootPath(), s.procIntervalMs())
	}
	start := time.Now()
	out := s.procScanner.scan(sampleTimeMs, s.stopCh)
	dur := time.Since(start).Milliseconds()
	if dur < 0 {
		dur = 0
	}
	s.procRecordScanStat(dur, false)
	return out
}

/* ------------------------------------------------------------------------- */
/* top / processes service ops */

func (s *contextService) handleTop(req *JsonVal, id any, audit *auditMeta) {
	openIn := "current"
	if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
			s.respondError(id, "invalid_request", "open_in must be current or split", audit,
				map[string]any{"op": "top", "no_mutation": true})
			return
		}
		openIn = v.Str
	}
	orientation := "vertical"
	if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
			s.respondError(id, "invalid_request", "orientation must be vertical or horizontal", audit,
				map[string]any{"op": "top", "no_mutation": true})
			return
		}
		orientation = v.Str
	}
	if !s.precondition(req, id, audit) {
		return
	}
	if s.vm == nil {
		s.respondError(id, "event_failed", "top needs a view manager", audit, nil)
		return
	}
	active := s.vm.activePaneState()
	if active == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	rec := s.processesSingleton()
	created := rec == nil
	if created {
		rec = s.vm.newView(viewKindProcesses, "top", "top")
		rec.Processes = s.newProcessesState()
		rec.contentRev = 1
	}
	var paneID string
	if openIn == "split" {
		np, ok := s.vm.splitPane(active.ID, orientation, rec.ID, s.core)
		if !ok || np == nil {
			if created {
				s.removeProcessesRecord(rec)
			}
			s.respondError(id, "event_failed", "cannot split pane", audit, nil)
			return
		}
		paneID = np.ID
	} else {
		if active.View == rec.ID {
			s.vm.activateView(s.core, active, rec.ID, true)
			paneID = active.ID
		} else if np := s.vm.installViewInActivePane(s.core, rec.ID, true); np == nil {
			if created {
				s.removeProcessesRecord(rec)
			}
			s.respondError(id, "event_failed", "cannot open processes view", audit, nil)
			return
		} else {
			paneID = np.ID
		}
	}
	if created || s.procScanner == nil {
		if s.procManualTick {
			out := s.manualProcessesScan(0)
			s.applyProcessesOutcome(rec, out, 0, false)
		} else {
			s.startProcessesLiveSampler()
		}
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	payload, _, _, _, _, _ := s.buildProcessesSurface(rec, true, s.procAccessMode)
	fields := map[string]any{
		"ok":        true,
		"action":    "top",
		"created":   created,
		"view_id":   rec.ID,
		"focus":     s.vm.focus,
		"pane":      paneID,
		"processes": payload,
		"view":      s.snapView(&snap),
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) resolveProcessesTarget(req *JsonVal) (*serviceViewRec, string, string) {
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "view must be a string"
		}
		rec := s.vm.byID[v.Str]
		if rec == nil {
			return nil, "view_not_found", "unknown view"
		}
		return rec, "", ""
	}
	if s.vm != nil && s.vm.focus != "" {
		if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind == viewKindProcesses {
			return rec, "", ""
		}
	}
	if rec := s.processesSingleton(); rec != nil {
		return rec, "", ""
	}
	return nil, "processes_required", "no processes view is available"
}

func looksLikeProcessRowID(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon <= 0 || colon >= len(s)-1 {
		return false
	}
	return isAllDecimalDigits(s[:colon]) && isAllDecimalDigits(s[colon+1:])
}

// processesParseVisibleToggle parses the optional visible/toggle boolean
// fields shared by the summary visibility toggles (todo 120 follow-up).
// Explicit visible wins over toggle; omitted fields default to a toggle.
func processesParseVisibleToggle(req *JsonVal) (hasVisible, visible, toggle bool, errMsg string) {
	toggle = true
	if v := jsonGet(req, "toggle"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			return false, false, false, "toggle must be a boolean"
		}
		toggle = v.Boolean
	}
	if v := jsonGet(req, "visible"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			return false, false, false, "visible must be a boolean"
		}
		return true, v.Boolean, toggle, ""
	}
	return false, false, toggle, ""
}

func processesParsePausedToggle(req *JsonVal) (hasPaused, paused, toggle bool, errMsg string) {
	toggle = true
	if v := jsonGet(req, "toggle"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			return false, false, false, "toggle must be a boolean"
		}
		toggle = v.Boolean
	}
	if v := jsonGet(req, "paused"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			return false, false, false, "paused must be a boolean"
		}
		return true, v.Boolean, toggle, ""
	}
	return false, false, toggle, ""
}

func validateProcessesFilterValue(v string) bool {
	if len(v) > processesMaxFilterBytes {
		return false
	}
	if !utf8.ValidString(v) {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (s *contextService) handleProcessesOp(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := ""
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "processes action must be a string", audit,
				map[string]any{"op": "processes", "no_mutation": true})
			return
		}
		action = v.Str
	}
	if action == "" {
		s.respondError(id, "invalid_request", "processes needs an action", audit,
			map[string]any{"op": "processes", "no_mutation": true})
		return
	}
	if isProcessActionName(action) {
		if s.cur == nil || !s.cur.processesGranted || !s.cur.procActionsGranted {
			s.respondProcessActionDenied(id, audit, action)
			return
		}
		if isDeferredProcessAction(action) {
			s.respondProcessActionUnsupported(id, audit, action)
			return
		}
	}
	if action == "interval" {
		v := jsonGet(req, "ms")
		if v == nil || v.Kind == JSONNull {
			v = jsonGet(req, "interval_ms")
		}
		ms, ok := jsonIntStrict(v)
		if v == nil || !ok || ms < 100 || ms > 60000 {
			s.respondError(id, "invalid_request",
				"interval needs an integer ms in 100..60000", audit,
				map[string]any{"op": "processes", "action": action, "no_mutation": true})
			return
		}
		changed := s.setProcIntervalOverride(ms)
		interval := s.procIntervalMs()
		fields := map[string]any{
			"ok": true, "action": "interval", "changed": changed,
			"no_mutation": true, "interval_ms": interval,
		}
		if rec := s.processesSingleton(); rec != nil {
			fields["view_id"] = rec.ID
			if rec.Kind == viewKindProcesses && rec.Processes != nil {
				fields["revision"] = rec.Processes.Revision
			}
		}
		s.respond(id, fields, audit)
		return
	}
	rec, code, msg := s.resolveProcessesTarget(req)
	if rec != nil && rec.Kind != viewKindProcesses {
		respondProcessesRequired(s, id, audit, rec)
		return
	}
	if rec == nil {
		if code == "processes_required" {
			respondProcessesRequired(s, id, audit, nil)
			return
		}
		s.respondError(id, code, msg, audit,
			map[string]any{"op": "processes", "no_mutation": true})
		return
	}
	if rec.Processes == nil {
		rec.Processes = s.newProcessesState()
	}
	st := rec.Processes
	errorNoMutation := func(code, message string, extra map[string]any) {
		if extra == nil {
			extra = map[string]any{}
		}
		extra["op"] = "processes"
		extra["no_mutation"] = true
		extra["action"] = action
		s.respondError(id, code, message, audit, extra)
	}
	finishMut := func(fields map[string]any) {
		s.seq++
		snap := s.makeSnapshot(audit)
		fields["ok"] = true
		fields["view"] = s.snapView(&snap)
		s.respond(id, fields, audit)
		s.publish(snap)
	}
	finishNoSeq := func(fields map[string]any) {
		snap := s.makeSnapshot(audit)
		fields["ok"] = true
		fields["view"] = s.snapView(&snap)
		s.respond(id, fields, audit)
	}
	switch action {
	case "sort":
		keyVal := jsonGet(req, "key")
		if keyVal == nil || keyVal.Kind != JSONString {
			errorNoMutation("invalid_request", "sort needs a string key", nil)
			return
		}
		key := keyVal.Str
		if !validProcessesSortKey(key) {
			errorNoMutation("invalid_request", "unknown sort key", nil)
			return
		}
		dir := ""
		if v := jsonGet(req, "direction"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || (v.Str != "asc" && v.Str != "desc") {
				errorNoMutation("invalid_request", "direction must be asc or desc", nil)
				return
			}
			dir = v.Str
		}
		toggle := false
		if v := jsonGet(req, "toggle"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				errorNoMutation("invalid_request", "toggle must be a boolean", nil)
				return
			}
			toggle = v.Boolean
		}
		nextDir := dir
		if toggle {
			if key == st.SortKey {
				if st.SortDir == "asc" {
					nextDir = "desc"
				} else {
					nextDir = "asc"
				}
			} else {
				nextDir = defaultProcessesDirection(key)
			}
		} else if nextDir == "" {
			nextDir = defaultProcessesDirection(key)
		}
		curKey := st.SortKey
		curDir := st.SortDir
		if !validProcessesSortKey(curKey) {
			curKey = "cpu_pct"
		}
		if curDir != "asc" && curDir != "desc" {
			curDir = defaultProcessesDirection(curKey)
		}
		if key == curKey && nextDir == curDir {
			// A repeated explicit sort still returns a scrolled table to its
			// top (e.g. pressing P while already sorted by CPU descending), so
			// the sorted head is visible instead of a stale zero/low row slice.
			if !s.resetProcessesPaneScroll(rec.ID) {
				finishNoSeq(map[string]any{
					"action": "sort", "changed": false, "no_mutation": true,
					"sort":    processesSort{Key: curKey, Direction: curDir},
					"view_id": rec.ID, "revision": st.Revision,
				})
				return
			}
			finishMut(map[string]any{
				"action": "sort", "changed": true, "scroll_reset": true,
				"sort":    processesSort{Key: curKey, Direction: curDir},
				"view_id": rec.ID, "revision": st.Revision,
			})
			return
		}
		st.SortKey = key
		st.SortDir = nextDir
		st.bumpRevision()
		s.resetProcessesPaneScroll(rec.ID)
		s.processesReconcileAndClamp(rec)
		finishMut(map[string]any{
			"action": "sort", "changed": true, "sort": processesSort{Key: key, Direction: nextDir},
			"view_id": rec.ID, "revision": st.Revision,
		})
	case "filter":
		val := jsonGet(req, "value")
		if val == nil || val.Kind != JSONString {
			errorNoMutation("invalid_request", "filter needs a string value", nil)
			return
		}
		if !validateProcessesFilterValue(val.Str) {
			errorNoMutation("invalid_request", "invalid filter value", nil)
			return
		}
		if val.Str == st.Filter {
			finishNoSeq(map[string]any{
				"action": "filter", "changed": false, "no_mutation": true,
				"filter": st.Filter, "view_id": rec.ID, "revision": st.Revision,
			})
			return
		}
		st.Filter = val.Str
		st.bumpRevision()
		s.processesReconcileAndClamp(rec)
		finishMut(map[string]any{
			"action": "filter", "changed": true, "filter": st.Filter,
			"view_id": rec.ID, "revision": st.Revision,
		})
	case "clear-filter":
		if st.Filter == "" {
			finishNoSeq(map[string]any{
				"action": "clear-filter", "changed": false, "no_mutation": true,
				"filter": "", "view_id": rec.ID, "revision": st.Revision,
			})
			return
		}
		st.Filter = ""
		st.bumpRevision()
		s.processesReconcileAndClamp(rec)
		finishMut(map[string]any{
			"action": "clear-filter", "changed": true, "filter": "",
			"view_id": rec.ID, "revision": st.Revision,
		})
	case "toggle-command":
		mode := ""
		if v := jsonGet(req, "mode"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || (v.Str != "full" && v.Str != "comm") {
				errorNoMutation("invalid_request", "mode must be full or comm", nil)
				return
			}
			mode = v.Str
		}
		toggle := true
		if v := jsonGet(req, "toggle"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				errorNoMutation("invalid_request", "toggle must be a boolean", nil)
				return
			}
			toggle = v.Boolean
		}
		curMode := processesCommandMode(st)
		if mode == "" {
			if toggle {
				if curMode == "full" {
					mode = "comm"
				} else {
					mode = "full"
				}
			} else {
				mode = curMode
			}
		}
		if mode == curMode {
			finishNoSeq(map[string]any{
				"action": "toggle-command", "changed": false, "no_mutation": true,
				"command_mode": curMode, "view_id": rec.ID, "revision": st.Revision,
			})
			return
		}
		st.CommandMode = mode
		st.bumpRevision()
		finishMut(map[string]any{
			"action": "toggle-command", "changed": true, "command_mode": mode,
			"view_id": rec.ID, "revision": st.Revision,
		})
	case "toggle-cpu-lines", "toggle-mem-lines", "toggle-tree":
		hasVisible, visible, toggle, msg := processesParseVisibleToggle(req)
		if msg != "" {
			errorNoMutation("invalid_request", msg, nil)
			return
		}
		cur := st.ShowPerCPU
		field := "show_per_cpu"
		if action == "toggle-mem-lines" {
			cur = st.ShowMemLines
			field = "show_mem_lines"
		} else if action == "toggle-tree" {
			cur = st.ShowTree
			field = "show_tree"
		}
		next := cur
		if hasVisible {
			next = visible
		} else if toggle {
			next = !cur
		}
		if next == cur {
			finishNoSeq(map[string]any{
				"action": action, "changed": false, "no_mutation": true,
				field: cur, "view_id": rec.ID, "revision": st.Revision,
			})
			return
		}
		switch action {
		case "toggle-cpu-lines":
			st.ShowPerCPU = next
		case "toggle-mem-lines":
			st.ShowMemLines = next
		default:
			st.ShowTree = next
			s.resetProcessesPaneScroll(rec.ID)
		}
		st.bumpRevision()
		s.processesReconcileAndClamp(rec)
		finishMut(map[string]any{
			"action": action, "changed": true, field: next,
			"view_id": rec.ID, "revision": st.Revision,
		})
	case "toggle-pause":
		hasPaused, paused, toggle, msg := processesParsePausedToggle(req)
		if msg != "" {
			errorNoMutation("invalid_request", msg, nil)
			return
		}
		next := st.Paused
		if hasPaused {
			next = paused
		} else if toggle {
			next = !st.Paused
		}
		if next == st.Paused {
			finishNoSeq(map[string]any{
				"action": "toggle-pause", "changed": false, "no_mutation": true,
				"paused": st.Paused, "view_id": rec.ID, "revision": st.Revision,
			})
			return
		}
		if next {
			// Discard any pending automatic handoff so a pause freezes the view
			// immediately; the current sample/rows stay untouched.
			s.procMu.Lock()
			s.procPending = nil
			s.procMu.Unlock()
			select {
			case <-s.procNotify:
			default:
			}
		}
		st.Paused = next
		st.bumpRevision()
		if s.procSampler != nil {
			s.procSampler.setPaused(next)
		} else if !next && !s.procManualTick && s.procAccessMode != "off" {
			s.startProcessesLiveSampler()
		}
		finishMut(map[string]any{
			"action": "toggle-pause", "changed": true, "paused": next,
			"view_id": rec.ID, "revision": st.Revision,
		})
	case "move", "select":
		rows := processesFilteredSorted(st)
		N := len(rows)
		var to *string
		if action == "move" {
			if v := jsonGet(req, "to"); v != nil && v.Kind != JSONNull {
				if v.Kind != JSONString || (v.Str != "top" && v.Str != "bottom") {
					errorNoMutation("invalid_request", "to must be top or bottom", nil)
					return
				}
				str := v.Str
				to = &str
			}
		}
		var rowID *string
		if v := jsonGet(req, "row_id"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				errorNoMutation("invalid_request", "row_id must be a string", nil)
				return
			}
			if v.Str != "" {
				str := v.Str
				rowID = &str
			}
		}
		var idx *int
		for _, k := range []string{"index", "row"} {
			if v := jsonGet(req, k); v != nil && v.Kind != JSONNull {
				n, ok := jsonIntStrict(v)
				if !ok || n < 0 {
					errorNoMutation("invalid_request", k+" must be a non-negative integer", nil)
					return
				}
				idx = &n
			}
		}
		var delta *int
		if action == "move" {
			if v := jsonGet(req, "delta"); v != nil && v.Kind != JSONNull {
				n, ok := jsonIntStrict(v)
				if !ok {
					errorNoMutation("invalid_request", "delta must be an integer", nil)
					return
				}
				delta = &n
			}
		}
		if rowID == nil && to == nil && idx == nil && delta == nil {
			// The protocol envelope id occupies the top-level "id" field; accept
			// it as the row_id alias only when it looks like a stable <pid>:<starttime>
			// id (keeps ordinary request ids from shadowing moves/selects).
			if v := jsonGet(req, "id"); v != nil && v.Kind == JSONString && looksLikeProcessRowID(v.Str) {
				str := v.Str
				rowID = &str
			}
		}
		if rowID == nil && to == nil && idx == nil && delta == nil {
			errorNoMutation("invalid_request", "move/select needs a row target", nil)
			return
		}
		if rowID != nil {
			found := -1
			for i := range rows {
				if rows[i].ID == *rowID {
					found = i
					break
				}
			}
			if found < 0 {
				errorNoMutation("row_not_found", "row not found", map[string]any{"row_id": *rowID})
				return
			}
			idx = &found
		}
		target := st.Cursor
		if N == 0 {
			target = 0
		}
		switch {
		case idx != nil:
			target = *idx
		case to != nil:
			if *to == "top" {
				target = 0
			} else if N > 0 {
				target = N - 1
			} else {
				target = 0
			}
		case delta != nil:
			target = st.Cursor + *delta
		}
		if N == 0 {
			target = 0
		} else {
			if target < 0 {
				target = 0
			}
			if target >= N {
				target = N - 1
			}
		}
		oldCursor := st.Cursor
		oldID := st.SelectedID
		st.Cursor = target
		if N > 0 {
			st.SelectedID = rows[target].ID
		} else {
			st.SelectedID = ""
		}
		changed := oldCursor != st.Cursor || oldID != st.SelectedID
		fields := map[string]any{
			"action": action, "changed": changed, "row": st.Cursor,
			"row_id": st.SelectedID, "view_id": rec.ID,
		}
		if N > 0 {
			fields["selection"] = processesSelection{Row: st.Cursor, RowID: st.SelectedID, PID: rows[st.Cursor].PID}
		} else {
			fields["selection"] = nil
		}
		finishMut(fields)
	case "scroll":
		var yVal *int
		if v := jsonGet(req, "y"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 {
				errorNoMutation("invalid_request", "y must be a non-negative integer", nil)
				return
			}
			yVal = &n
		}
		var dyVal, deltaVal *int
		if v := jsonGet(req, "dy"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok {
				errorNoMutation("invalid_request", "dy must be an integer", nil)
				return
			}
			dyVal = &n
		}
		if v := jsonGet(req, "delta"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok {
				errorNoMutation("invalid_request", "delta must be an integer", nil)
				return
			}
			deltaVal = &n
		}
		if yVal == nil && dyVal == nil && deltaVal == nil {
			errorNoMutation("invalid_request", "scroll needs y or dy/delta", nil)
			return
		}
		p := s.vm.activePaneState()
		if p == nil || p.View != rec.ID {
			p = s.vm.paneShowingView(rec.ID)
		}
		if p == nil {
			errorNoMutation("event_failed", "processes view is not in a pane", nil)
			return
		}
		_, viewports, _ := s.vm.buildLayout(s.core)
		paneRows := 1
		if vp := viewports[p.ID]; vp != nil && vp.Rows > 0 {
			paneRows = vp.Rows
		}
		tableRows := paneTableRowsFor(rec, paneRows)
		N := len(processesFilteredSorted(st))
		maxScroll := N - tableRows
		if maxScroll < 0 {
			maxScroll = 0
		}
		y := p.ScrollY
		if yVal != nil {
			y = *yVal
		}
		if dyVal != nil {
			y += *dyVal
		}
		if deltaVal != nil {
			y += *deltaVal
		}
		if y < 0 {
			y = 0
		}
		if y > maxScroll {
			y = maxScroll
		}
		p.ScrollY = y
		finishMut(map[string]any{
			"action": "scroll", "scroll": viewScroll{X: p.ScrollX, Y: y},
			"pane": p.ID, "view_id": rec.ID,
		})
	case "refresh":
		if s.procManualTick {
			out := s.manualProcessesScan(st.VirtualMs)
			changed := s.applyProcessesOutcome(rec, out, st.VirtualMs, true)
			finishNoSeq(map[string]any{
				"action": "refresh", "changed": changed, "paused": st.Paused,
				"revision": st.Revision, "sample": st.Sample,
				"sampled_at": st.SampledAt, "view_id": rec.ID,
			})
			return
		}
		if s.procSampler != nil {
			select {
			case s.procSampler.refreshCh <- struct{}{}:
			default:
			}
		}
		finishNoSeq(map[string]any{
			"action": "refresh", "changed": false, "paused": st.Paused,
			"scheduled": s.procSampler != nil,
			"revision":  st.Revision, "sample": st.Sample,
			"sampled_at": st.SampledAt, "view_id": rec.ID,
		})
	case "tick":
		if !s.procManualTick {
			errorNoMutation("invalid_request", "tick is only valid with --proc-manual-tick", nil)
			return
		}
		if st.Paused {
			finishNoSeq(map[string]any{
				"action": "tick", "changed": false, "no_mutation": true,
				"paused": true, "revision": st.Revision, "sample": st.Sample,
				"sampled_at": st.SampledAt, "view_id": rec.ID,
			})
			return
		}
		st.VirtualMs += int64(s.procIntervalMs())
		out := s.manualProcessesScan(st.VirtualMs)
		changed := s.applyProcessesOutcome(rec, out, st.VirtualMs, true)
		finishNoSeq(map[string]any{
			"action": "tick", "changed": changed, "paused": false,
			"revision": st.Revision, "sample": st.Sample,
			"sampled_at": st.SampledAt, "view_id": rec.ID,
		})
	case "close":
		closedID := rec.ID
		fallback, createdFallback := s.closeProcessesViewAndRepair(rec)
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "action": "close", "closed_view_id": closedID,
			"focus": s.vm.focus, "fallback_view": fallback,
			"fallback_created": createdFallback, "changed": true,
			"view": s.snapView(&snap),
		}
		if p := s.vm.activePaneState(); p != nil {
			fields["pane"] = p.ID
		}
		s.respond(id, fields, audit)
		s.publish(snap)
	case processActionFocus, processActionOpenLog, processActionSignal:
		s.handleApprovedProcessAction(req, id, audit, rec, action,
			finishMut, finishNoSeq, errorNoMutation)
	default:
		errorNoMutation("invalid_request", "unknown processes action", nil)
	}
}

/* ------------------------------------------------------------------------- */
/* Ephemeral processes view destruction */

func (s *contextService) removeProcessesRecord(rec *serviceViewRec) {
	if rec == nil || s.vm == nil {
		return
	}
	id := rec.ID
	kept := s.vm.views[:0]
	for _, r := range s.vm.views {
		if r == nil || r.ID == id {
			continue
		}
		kept = append(kept, r)
	}
	s.vm.views = kept
	delete(s.vm.byID, id)
	s.vm.ringRemove(id)
	for _, t := range s.vm.tabs {
		if t == nil {
			continue
		}
		if t.Focus == id {
			t.Focus = ""
		}
		for _, p := range walkPanes(t.Root) {
			if p == nil {
				continue
			}
			prunePaneHistoryID(p, id)
		}
	}
	for _, p := range walkPanes(s.vm.root) {
		if p != nil {
			prunePaneHistoryID(p, id)
		}
	}
	if s.vm.focus == id {
		if p := s.vm.activePaneState(); p != nil && p.View != "" && s.vm.byID[p.View] != nil {
			s.vm.focus = p.View
		} else {
			s.vm.focus = ""
		}
	}
	if s.vm.activeTab >= 0 && s.vm.activeTab < len(s.vm.tabs) && s.vm.tabs[s.vm.activeTab] != nil {
		s.vm.syncActiveTab()
	}
	if s.processesSingleton() == nil {
		s.stopProcessesSampler()
		s.procScanner = nil
	}
}

func prunePaneHistoryID(p *paneState, id string) {
	if p == nil || id == "" || len(p.History) == 0 {
		return
	}
	newHist := make([]string, 0, len(p.History))
	for _, h := range p.History {
		if h == id {
			continue
		}
		newHist = append(newHist, h)
	}
	if len(newHist) == len(p.History) {
		return
	}
	oldCur := ""
	if p.HistoryIndex >= 0 && p.HistoryIndex < len(p.History) {
		oldCur = p.History[p.HistoryIndex]
	}
	p.History = newHist
	if len(newHist) == 0 {
		p.HistoryIndex = 0
		return
	}
	pos := -1
	if oldCur != "" {
		for i, h := range newHist {
			if h == oldCur {
				pos = i
				break
			}
		}
	}
	if pos < 0 {
		pos = p.HistoryIndex
		if pos >= len(newHist) {
			pos = len(newHist) - 1
		}
		if pos < 0 {
			pos = 0
		}
	}
	p.HistoryIndex = pos
}

// cleanupUnreferencedProcessesViews destroys ephemeral processes view records
// whose last pane occurrence disappeared (tab/pane close/max/bury/replace).
func (s *contextService) cleanupUnreferencedProcessesViews() {
	if s.vm == nil {
		return
	}
	referenced := map[string]bool{}
	for _, p := range s.vm.allAreaPanes() {
		if p != nil && p.View != "" {
			referenced[p.View] = true
		}
	}
	var remove []*serviceViewRec
	for _, rec := range s.vm.views {
		if rec != nil && rec.Kind == viewKindProcesses && !referenced[rec.ID] {
			remove = append(remove, rec)
		}
	}
	for _, rec := range remove {
		s.removeProcessesRecord(rec)
	}
}

func (s *contextService) closeProcessesViewAndRepair(rec *serviceViewRec) (string, bool) {
	if s.vm == nil || rec == nil {
		return "", false
	}
	id := rec.ID
	s.vm.ensureRing()
	s.vm.views = func() []*serviceViewRec {
		kept := s.vm.views[:0]
		for _, r := range s.vm.views {
			if r == nil || r.ID == id {
				continue
			}
			kept = append(kept, r)
		}
		return kept
	}()
	delete(s.vm.byID, id)
	s.vm.ringRemove(id)

	var emptyPanes []*paneState
	repairPane := func(p *paneState) {
		if p == nil {
			return
		}
		prunePaneHistoryID(p, id)
		if p.View == id || (p.View != "" && s.vm.byID[p.View] == nil) {
			p.View = ""
			emptyPanes = append(emptyPanes, p)
		}
	}
	s.vm.syncActiveTab()
	if len(s.vm.tabs) > 0 {
		for _, t := range s.vm.tabs {
			if t == nil {
				continue
			}
			if t.Focus == id {
				t.Focus = ""
			}
			for _, p := range walkPanes(t.Root) {
				repairPane(p)
			}
		}
	} else {
		for _, p := range walkPanes(s.vm.root) {
			repairPane(p)
		}
	}
	// Drop area tabs whose every view was closed when other tabs remain.
	s.vm.syncActiveTab()
	if len(s.vm.tabs) > 1 {
		oldActiveIdx := s.vm.activeTab
		oldActiveTab := s.vm.tabs[oldActiveIdx]
		kept := make([]*areaTab, 0, len(s.vm.tabs))
		keptPanes := map[*paneState]bool{}
		for _, t := range s.vm.tabs {
			if t == nil {
				continue
			}
			hasView := false
			for _, p := range walkPanes(t.Root) {
				if p != nil && p.View != "" {
					hasView = true
					break
				}
			}
			if hasView {
				kept = append(kept, t)
				for _, p := range walkPanes(t.Root) {
					if p != nil {
						keptPanes[p] = true
					}
				}
			}
		}
		if len(kept) == 0 && oldActiveTab != nil {
			kept = []*areaTab{oldActiveTab}
			for _, p := range walkPanes(oldActiveTab.Root) {
				if p != nil {
					keptPanes[p] = true
				}
			}
		}
		if len(kept) > 0 {
			filtered := emptyPanes[:0]
			for _, p := range emptyPanes {
				if keptPanes[p] {
					filtered = append(filtered, p)
				}
			}
			emptyPanes = filtered
			newActive := 0
			for i, t := range kept {
				if t == oldActiveTab {
					newActive = i
					break
				}
			}
			if newActive < 0 || newActive >= len(kept) {
				newActive = 0
			}
			s.vm.tabs = kept
			s.vm.activeTab = newActive
			s.vm.root = kept[newActive].Root
			s.vm.activePane = kept[newActive].ActivePane
			s.vm.focus = kept[newActive].Focus
		}
	}
	fallback := ""
	createdFallback := false
	if len(emptyPanes) > 0 {
		for _, vid := range s.vm.ringSnapshot() {
			if vid != "" && s.vm.byID[vid] != nil {
				fallback = vid
				break
			}
		}
		if fallback == "" {
			for _, r := range s.vm.views {
				if r != nil && s.vm.byID[r.ID] != nil {
					fallback = r.ID
					break
				}
			}
		}
		if fallback == "" {
			name := "*scratch*"
			for n := 2; findBuffer(s.core, name) >= 0; n++ {
				name = fmt.Sprintf("*scratch*-%d", n)
			}
			b := createBuffer(s.core, name, "")
			if b != nil {
				r := s.vm.newView(viewKindEditable, "document", b.Name)
				r.BufferID = b.ID
				s.vm.byBufferID[b.ID] = r
				fallback = r.ID
				createdFallback = true
				s.core.Current = len(s.core.Buffers) - 1
			}
		}
		for _, p := range emptyPanes {
			p.View = fallback
			if len(p.History) == 0 {
				p.History = []string{fallback}
				p.HistoryIndex = 0
			} else if p.HistoryIndex < 0 {
				p.HistoryIndex = 0
			}
		}
	}
	for _, t := range s.vm.tabs {
		if t == nil {
			continue
		}
		panes := walkPanes(t.Root)
		if len(panes) == 0 {
			continue
		}
		hasActive := false
		for _, p := range panes {
			if p.ID == t.ActivePane {
				hasActive = true
				break
			}
		}
		if !hasActive {
			t.ActivePane = panes[0].ID
		}
		if t.Focus == "" {
			if p := firstPaneByID(t.Root, t.ActivePane); p != nil && p.View != "" {
				t.Focus = p.View
			} else {
				for _, p := range panes {
					if p.View != "" {
						t.Focus = p.View
						break
					}
				}
			}
		}
	}
	s.vm.syncActiveTab()
	if s.vm.activeTab >= 0 && s.vm.activeTab < len(s.vm.tabs) && s.vm.tabs[s.vm.activeTab] != nil {
		s.vm.loadActiveTab()
	}
	if p := s.vm.activePaneState(); p != nil && p.View != "" && s.vm.byID[p.View] != nil {
		s.vm.focus = p.View
	} else if s.vm.focus == id || s.vm.byID[s.vm.focus] == nil {
		s.vm.focus = ""
	}
	if s.vm.focus != "" {
		s.vm.ringMoveFront(s.vm.focus)
		if r := s.vm.byID[s.vm.focus]; r != nil && r.Kind == viewKindEditable {
			for i, b := range s.core.Buffers {
				if b.ID == r.BufferID {
					s.core.Current = i
					break
				}
			}
		}
	}
	if s.processesSingleton() == nil {
		s.stopProcessesSampler()
		s.procScanner = nil
	}
	return fallback, createdFallback
}
