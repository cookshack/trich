package logic

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type trichDevWatchQuery struct {
	DBPath           string
	FilterSession    bool
	Session          string
	FilterParent     bool
	Parent           string
	FilterDirectory  bool
	Directory        string
	AnyDir           bool
	All              bool
	IncludeSelf      bool
	ExcludeSessionID string
	Limit            int
	HideStale        bool
}

type trichDevSQLPart struct {
	At   int64
	Data string
}

type trichDevSQLRaw struct {
	ID             string
	ParentID       *string
	Title          *string
	Directory      *string
	Agent          *string
	Model          *string
	TimeCreated    int64
	TimeUpdated    int64
	TimeIdle       *int64
	TimeBusy       *int64
	IdleOutcome    *string
	Counts         map[string]int64
	Reasons        []trichDevSQLPart
	Tool           *trichDevSQLPart
	MaxPartCreated *int64
	MaxPartUpdated *int64
}

type trichDevWatchFilters struct {
	Session     *string `json:"session"`
	Parent      *string `json:"parent"`
	Dir         *string `json:"dir"`
	All         bool    `json:"all"`
	AnyDir      bool    `json:"anyDir"`
	IncludeSelf bool    `json:"includeSelf"`
	Limit       int     `json:"limit"`
	Chars       int     `json:"chars"`
	StaleAfter  float64 `json:"staleAfter"`
	HideStale   bool    `json:"hideStale"`
}

type trichDevWatchModel struct {
	ID      any `json:"id"`
	Variant any `json:"variant"`
}

type trichDevWatchParts struct {
	Reasoning int64 `json:"reasoning"`
	Tool      int64 `json:"tool"`
}

type trichDevWatchTask struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Owner  string `json:"owner"`
	Title  string `json:"title"`
}

type trichDevWatchThought struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
}

type trichDevWatchTool struct {
	At     int64  `json:"at"`
	Name   any    `json:"name"`
	Status any    `json:"status"`
	Input  string `json:"input"`
}

type trichDevWatchSession struct {
	ID           string                `json:"id"`
	ParentID     *string               `json:"parent_id"`
	Title        *string               `json:"title"`
	Directory    *string               `json:"directory"`
	Agent        *string               `json:"agent"`
	Model        *trichDevWatchModel   `json:"model"`
	Status       string                `json:"status"`
	Stale        bool                  `json:"stale"`
	Created      int64                 `json:"created"`
	Updated      int64                 `json:"updated"`
	AgeMs        int64                 `json:"age_ms"`
	UpdatedAgoMs int64                 `json:"updated_ago_ms"`
	Parts        trichDevWatchParts    `json:"parts"`
	Task         *trichDevWatchTask    `json:"task"`
	TaskID       *string               `json:"task_id"`
	LastThought  *trichDevWatchThought `json:"last_thought"`
	LastTool     *trichDevWatchTool    `json:"last_tool"`
}

type trichDevWatchResult struct {
	Schema       string                 `json:"schema"`
	DB           string                 `json:"db"`
	Now          int64                  `json:"now"`
	Filters      trichDevWatchFilters   `json:"filters"`
	ActiveCount  int                    `json:"active_count"`
	StaleCount   int                    `json:"stale_count"`
	LedgerErrors []string               `json:"ledgerErrors"`
	Sessions     []trichDevWatchSession `json:"sessions"`
}

func trichDevDefaultDBPath(env map[string]string) string {
	base := env["XDG_DATA_HOME"]
	if base == "" {
		home := env["HOME"]
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "opencode", "opencode.db")
}

func trichDevDefaultSessionDir(root string) string {
	dir := filepath.Clean(root)
	gitPath := filepath.Join(dir, ".git")
	fi, err := os.Stat(gitPath)
	if err != nil {
		return dir
	}
	if fi.Mode().IsRegular() {
		data, err := os.ReadFile(gitPath)
		if err == nil {
			if m := trichDevGitDirLineRe.FindStringSubmatch(string(data)); len(m) > 0 {
				raw := strings.TrimSpace(m[1])
				var base string
				if filepath.IsAbs(raw) {
					base = filepath.Clean(raw)
				} else {
					base = filepath.Clean(filepath.Join(dir, raw))
				}
				common := filepath.Clean(filepath.Join(base, "..", ".."))
				if filepath.Base(common) == ".git" {
					return filepath.Dir(common)
				}
			}
		}
	} else if fi.IsDir() {
		return dir
	}
	return dir
}

func trichDevParseJSONField(text string) (jsVal, bool) {
	v, err := parseJSONValue(text)
	if err != nil {
		return jsVal{}, false
	}
	return v, true
}

func trichDevToolInputSummary(input jsVal, maxChars int) string {
	if !jsTruthy(input) || (input.kind != jsObject && input.kind != jsArray) {
		return ""
	}
	if input.kind == jsObject {
		for _, key := range []string{"command", "filePath", "path", "pattern", "url", "description"} {
			if v, ok := input.get(key); ok && v.kind == jsString && jsTrim(v.str) != "" {
				return shrinkText(v.str, maxChars)
			}
		}
	}
	return shrinkText(jsStringifyVal(input), maxChars)
}

func trichDevClassifyBusy(busy bool, idleOutcome *string, rowUpdatedAt int64, latestPartAt *int64, now int64, staleAfter float64) (string, bool) {
	status := "idle"
	stale := false
	if !busy {
		if idleOutcome != nil && *idleOutcome != "" {
			status = *idleOutcome
		}
		return status, stale
	}
	status = "running"
	thresholdMs := staleAfter * 1000
	if staleAfter > 0 && float64(now-rowUpdatedAt) > thresholdMs {
		partAgo := math.Inf(1)
		if latestPartAt != nil {
			partAgo = float64(now - *latestPartAt)
		}
		if partAgo > thresholdMs {
			status = "stale"
			stale = true
		}
	}
	return status, stale
}

func runTrichDevWatch(opts *trichDevOpts, root string, env map[string]string, cwd string) (*trichDevWatchResult, error) {
	var dbPath string
	if opts.db != nil && *opts.db != "" {
		dbPath = trichDevResolvePath(cwd, *opts.db)
	} else {
		dbPath = trichDevDefaultDBPath(env)
	}
	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("opencode DB not found: %s", dbPath)
	}
	state := trichDevMakeState(root)
	parseTrichDevLedger(state)
	var sessionDir string
	if opts.dir != nil && *opts.dir != "" {
		sessionDir = trichDevResolvePath(cwd, *opts.dir)
	} else {
		sessionDir = trichDevDefaultSessionDir(root)
	}
	sessionTruthy := opts.session != nil && *opts.session != ""
	parentTruthy := opts.parent != nil && *opts.parent != ""
	exclude := ""
	if !opts.includeSelf {
		exclude = env["OPENCODE_SESSION_ID"]
	}
	q := trichDevWatchQuery{
		DBPath:           dbPath,
		AnyDir:           opts.anyDir,
		All:              opts.all,
		IncludeSelf:      opts.includeSelf,
		ExcludeSessionID: exclude,
		Limit:            opts.limit,
		HideStale:        opts.hideStale,
	}
	if sessionTruthy {
		q.FilterSession = true
		q.Session = *opts.session
	} else {
		if parentTruthy {
			q.FilterParent = true
			q.Parent = *opts.parent
		}
		if !opts.anyDir {
			q.FilterDirectory = true
			q.Directory = sessionDir
		}
	}
	now := time.Now().UnixMilli()
	rows, err := trichDevQueryWatch(q)
	if err != nil {
		return nil, err
	}
	sessions := []trichDevWatchSession{}
	for _, row := range rows {
		var model *trichDevWatchModel
		if row.Model != nil {
			if mv, ok := trichDevParseJSONField(*row.Model); ok && jsTruthy(mv) {
				model = &trichDevWatchModel{}
				if mv.kind == jsObject {
					if idv, ok := mv.get("id"); ok && jsTruthy(idv) {
						model.ID = jsValToAny(idv)
					}
					if vv, ok := mv.get("variant"); ok && jsTruthy(vv) {
						model.Variant = jsValToAny(vv)
					}
				}
			}
		}
		var taskID *string
		var task *trichDevWatchTask
		titleText := ""
		if row.Title != nil {
			titleText = *row.Title
		}
		if tm := trichDevTaskTitleRe.FindStringSubmatch(titleText); len(tm) > 0 {
			id := tm[1]
			taskID = &id
			if ledgerRow, ok := state.Ledger.RowsByID[id]; ok {
				task = &trichDevWatchTask{
					ID: id, Status: ledgerRow.Status, Owner: ledgerRow.Owner, Title: ledgerRow.Title,
				}
			}
		}
		var lastThought *trichDevWatchThought
		for _, part := range row.Reasons {
			if dv, ok := trichDevParseJSONField(part.Data); ok && jsTruthy(dv) && dv.kind == jsObject {
				if tv, ok := dv.get("text"); ok && tv.kind == jsString && jsTrim(tv.str) != "" {
					lastThought = &trichDevWatchThought{
						At: part.At, Text: shrinkText(tv.str, opts.chars),
					}
					break
				}
			}
		}
		var lastTool *trichDevWatchTool
		if row.Tool != nil {
			if dv, ok := trichDevParseJSONField(row.Tool.Data); ok && jsTruthy(dv) {
				name := any("tool")
				status := any("")
				input := ""
				var toolState jsVal
				hasState := false
				if dv.kind == jsObject {
					if nv, ok := dv.get("name"); ok && jsTruthy(nv) {
						name = jsValToAny(nv)
					}
					if sv, ok := dv.get("state"); ok && jsTruthy(sv) {
						toolState = sv
						hasState = true
					}
				}
				if hasState && toolState.kind == jsObject {
					if sv, ok := toolState.get("status"); ok && jsTruthy(sv) {
						status = jsValToAny(sv)
					}
					if iv, ok := toolState.get("input"); ok {
						input = trichDevToolInputSummary(iv, opts.chars)
					}
				}
				lastTool = &trichDevWatchTool{
					At: row.Tool.At, Name: name, Status: status, Input: input,
				}
			}
		}
		counts := row.Counts
		if counts == nil {
			counts = map[string]int64{}
		}
		busy := row.TimeBusy != nil && (row.TimeIdle == nil || *row.TimeBusy > *row.TimeIdle)
		var latestPartAt *int64
		for _, value := range []*int64{row.MaxPartCreated, row.MaxPartUpdated} {
			if value != nil && (latestPartAt == nil || *value > *latestPartAt) {
				v := *value
				latestPartAt = &v
			}
		}
		status, stale := trichDevClassifyBusy(busy, row.IdleOutcome, row.TimeUpdated, latestPartAt, now, opts.staleAfter)
		if opts.hideStale && stale {
			continue
		}
		sessions = append(sessions, trichDevWatchSession{
			ID: row.ID, ParentID: row.ParentID, Title: row.Title, Directory: row.Directory,
			Agent: row.Agent, Model: model, Status: status, Stale: stale,
			Created: row.TimeCreated, Updated: row.TimeUpdated,
			AgeMs: now - row.TimeCreated, UpdatedAgoMs: now - row.TimeUpdated,
			Parts: trichDevWatchParts{Reasoning: counts["reasoning"], Tool: counts["tool"]},
			Task:  task, TaskID: taskID, LastThought: lastThought, LastTool: lastTool,
		})
		if opts.hideStale && len(sessions) >= opts.limit {
			break
		}
	}
	activeCount := 0
	staleCount := 0
	for _, s := range sessions {
		if s.Status == "running" && !s.Stale {
			activeCount++
		}
		if s.Stale {
			staleCount++
		}
	}
	ledgerErrors := []string{}
	for _, err := range state.Errors {
		ledgerErrors = append(ledgerErrors, trichDevFormatIssue(err))
	}
	var dirFilter *string
	if !sessionTruthy && !opts.anyDir {
		dir := sessionDir
		dirFilter = &dir
	}
	return &trichDevWatchResult{
		Schema: trichDevWatchSchema,
		DB:     dbPath,
		Now:    now,
		Filters: trichDevWatchFilters{
			Session: opts.session, Parent: opts.parent, Dir: dirFilter,
			All: opts.all, AnyDir: opts.anyDir, IncludeSelf: opts.includeSelf,
			Limit: opts.limit, Chars: opts.chars, StaleAfter: opts.staleAfter,
			HideStale: opts.hideStale,
		},
		ActiveCount:  activeCount,
		StaleCount:   staleCount,
		LedgerErrors: ledgerErrors,
		Sessions:     sessions,
	}, nil
}

func trichDevAnyTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0 && !math.IsNaN(t)
	case int64:
		return t != 0
	default:
		return true
	}
}

func trichDevAnyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		return jsNumberString(t)
	case int64:
		return fmt.Sprintf("%d", t)
	case []any:
		parts := make([]string, len(t))
		for i, item := range t {
			if item == nil {
				parts[i] = ""
			} else {
				parts[i] = trichDevAnyToString(item)
			}
		}
		return strings.Join(parts, ",")
	default:
		return "[object Object]"
	}
}

func trichDevFormatDuration(ms int64) string {
	if ms < 0 {
		return "?"
	}
	totalSeconds := ms / 1000
	days := totalSeconds / 86400
	hours := (totalSeconds % 86400) / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60
	if days > 0 {
		return fmt.Sprintf("%dd%02dh", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh%02dm", hours, minutes)
	}
	if minutes > 0 {
		return fmt.Sprintf("%dm%02ds", minutes, seconds)
	}
	return fmt.Sprintf("%ds", seconds)
}

func renderTrichDevWatchHuman(result *trichDevWatchResult) string {
	lines := []string{}
	add := func(s string) { lines = append(lines, s) }
	add("Trich — agents")
	add("====================")
	add("DB: " + result.DB)
	if result.Filters.All {
		add("Showing active and idle/recent sessions.")
	} else {
		add("Showing active sessions only (use --all for idle/recent, --session ID for one).")
	}
	add(fmt.Sprintf("Active: %d  Stale: %d  Shown: %d",
		result.ActiveCount, result.StaleCount, len(result.Sessions)))
	add("")
	if len(result.Sessions) == 0 {
		add("No matching agent sessions.")
		if result.Filters.HideStale {
			add("Stale sessions are hidden by --hide-stale.")
		}
		if !result.Filters.All {
			add("Try `trich-dev watch --all` to include idle/completed sessions.")
		}
		return strings.Join(lines, "\n") + "\n"
	}
	for _, s := range result.Sessions {
		title := "(untitled)"
		if s.Title != nil && *s.Title != "" {
			title = *s.Title
		}
		add("[" + s.Status + "] " + title)
		idLine := "  id: " + s.ID
		if s.ParentID != nil && *s.ParentID != "" {
			idLine += "  parent: " + *s.ParentID
		}
		add(idLine)
		if s.Task != nil {
			add("  task: " + s.Task.ID + " (" + s.Task.Status + ", owner " + s.Task.Owner + "): " + s.Task.Title)
		} else if s.TaskID != nil && *s.TaskID != "" {
			add("  task: " + *s.TaskID + " (not found in ledger)")
		}
		agent := "?"
		if s.Agent != nil && *s.Agent != "" {
			agent = *s.Agent
		}
		agentLine := "  agent: " + agent
		if s.Model != nil && trichDevAnyTruthy(s.Model.ID) {
			agentLine += "  model: " + trichDevAnyToString(s.Model.ID)
			if trichDevAnyTruthy(s.Model.Variant) {
				agentLine += " (" + trichDevAnyToString(s.Model.Variant) + ")"
			}
		}
		add(agentLine)
		add("  age: " + trichDevFormatDuration(s.AgeMs) +
			"  updated: " + trichDevFormatDuration(maxInt64(0, s.UpdatedAgoMs)) + " ago" +
			fmt.Sprintf("  parts: %d reasoning, %d tools", s.Parts.Reasoning, s.Parts.Tool))
		if s.LastThought != nil {
			add("  last thought: " + s.LastThought.Text)
		}
		if s.LastTool != nil {
			toolLine := "  last tool: " + trichDevAnyToString(s.LastTool.Name)
			if trichDevAnyTruthy(s.LastTool.Status) {
				toolLine += " (" + trichDevAnyToString(s.LastTool.Status) + ")"
			}
			if s.LastTool.Input != "" {
				toolLine += ": " + s.LastTool.Input
			}
			add(toolLine)
		}
		add("")
	}
	return strings.Join(lines, "\n")
}

func maxInt64(a, b int64) int64 {
	if b > a {
		return b
	}
	return a
}
