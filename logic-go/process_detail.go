package logic

// Bounded, secret-safe row detail payload for the built-in top surface
// (todo 063). Detail is derived only from the already-bounded sampler rows and
// summary: no additional procfs reads, and never cmdline/environ/fds or
// arbitrary file contents. Redacted connections never receive detail.

import (
	"strconv"
)

const (
	processesMaxDetailChildren = 32
	processesMaxDetailBytes    = 16384
)

type processesDetailChild struct {
	ID    string `json:"id"`
	PID   int    `json:"pid"`
	Comm  string `json:"comm"`
	State string `json:"state"`
}

type processesDetail struct {
	RowID             string                 `json:"row_id"`
	PID               int                    `json:"pid"`
	PPID              int                    `json:"ppid"`
	Comm              string                 `json:"comm"`
	State             string                 `json:"state"`
	Threads           int                    `json:"threads"`
	CPUPct            float64                `json:"cpu_pct"`
	CPUPctReady       bool                   `json:"cpu_pct_ready"`
	RSSBytes          int64                  `json:"rss_bytes"`
	MemPct            float64                `json:"mem_pct"`
	Starttime         int64                  `json:"starttime"`
	AgeSeconds        float64                `json:"age_seconds"`
	Children          []processesDetailChild `json:"children"`
	ChildrenTruncated bool                   `json:"children_truncated"`
	Trich             processesTrich         `json:"trich"`
}

// buildProcessesDetail builds the selected row's bounded detail from current
// sample data (rows, summary uptime and attribution). Returns nil when no row
// is selected (empty table or vanished/malformed row after reconcile).
func buildProcessesDetail(st *processesState, rows []processesRow, selectedID string, uptimeSeconds float64) *processesDetail {
	if st == nil || selectedID == "" {
		return nil
	}
	var sel *processesRow
	for i := range rows {
		if rows[i].ID == selectedID {
			sel = &rows[i]
			break
		}
	}
	if sel == nil {
		return nil
	}
	age := uptimeSeconds - float64(sel.Starttime)/float64(processesUserHZ)
	if age < 0 {
		age = 0
	}
	age = round2(age)
	children := make([]processesDetailChild, 0)
	truncated := false
	// Children are derived from the raw sampled rows (not the filtered list)
	// in deterministic numeric PID/id order, bounded to processesMaxDetailChildren.
	raw := st.Rows
	if len(raw) == 0 {
		raw = rows
	}
	for _, r := range raw {
		if r.PPID != sel.PID || r.PID == sel.PID {
			continue
		}
		if len(children) >= processesMaxDetailChildren {
			truncated = true
			break
		}
		children = append(children, processesDetailChild{
			ID: r.ID, PID: r.PID, Comm: r.Comm, State: r.State,
		})
	}
	// Raw rows are stored sorted by PID ascending (scanner order); keep a
	// stable numeric PID order regardless of caller slice ordering.
	for i := 1; i < len(children); i++ {
		for j := i; j > 0 && children[j].PID < children[j-1].PID; j-- {
			children[j], children[j-1] = children[j-1], children[j]
		}
	}
	trich := normalizeProcessesTrich(sel.Trich)
	return &processesDetail{
		RowID:             sel.ID,
		PID:               sel.PID,
		PPID:              sel.PPID,
		Comm:              sel.Comm,
		State:             sel.State,
		Threads:           sel.Threads,
		CPUPct:            sel.CPUPct,
		CPUPctReady:       sel.CPUPctReady,
		RSSBytes:          sel.RSSBytes,
		MemPct:            sel.MemPct,
		Starttime:         sel.Starttime,
		AgeSeconds:        age,
		Children:          children,
		ChildrenTruncated: truncated,
		Trich:             trich,
	}
}

// processesDetailText formats bounded, clipboard-safe detail text for the
// host copy action (never includes cmdline/environ). Host-local only.
func processesDetailText(d *processesDetail) string {
	if d == nil {
		return ""
	}
	b := make([]byte, 0, 512)
	line := func(label, value string) {
		b = append(b, label...)
		b = append(b, ':')
		b = append(b, ' ')
		b = append(b, value...)
		b = append(b, '\n')
	}
	line("Row", d.RowID)
	line("PID", strconv.Itoa(d.PID))
	line("PPID", strconv.Itoa(d.PPID))
	line("Command", d.Comm)
	line("State", d.State)
	line("Threads", strconv.Itoa(d.Threads))
	if d.CPUPctReady {
		line("CPU%", strconv.FormatFloat(d.CPUPct, 'f', 2, 64))
	} else {
		line("CPU%", "0.00")
	}
	line("RSS", strconv.FormatInt(d.RSSBytes, 10))
	line("MEM%", strconv.FormatFloat(d.MemPct, 'f', 2, 64))
	line("Starttime", strconv.FormatInt(d.Starttime, 10))
	line("AgeSeconds", strconv.FormatFloat(d.AgeSeconds, 'f', 2, 64))
	line("Kind", d.Trich.Kind)
	if d.Trich.Profile != "" {
		line("Profile", d.Trich.Profile)
	}
	if d.Trich.Context != "" {
		line("Context", d.Trich.Context)
	}
	if d.Trich.Container != "" {
		line("Container", d.Trich.Container)
	}
	if d.Trich.Session != "" {
		line("Session", d.Trich.Session)
	}
	for _, c := range d.Children {
		line("Child", strconv.Itoa(c.PID)+" "+c.Comm+" "+c.State)
	}
	if d.ChildrenTruncated {
		line("Children", "truncated")
	}
	return string(b)
}
