package logic

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	trichDevStatusSchema = "trich-dev-status/v0"
	trichDevWatchSchema  = "trich-dev-watch/v1"
	trichDevStaleDefault = 600.0
)

var (
	trichDevDefaultStatuses = []string{"proposed", "ready", "active", "blocked", "done", "cut"}
	trichDevTaskIDRe        = regexp.MustCompile(`^M\d+-T\d+(?:/[A-Za-z0-9._-]+)?$`)
	trichDevTaskMilestoneRe = regexp.MustCompile(`^(M\d+)-T\d+`)
	trichDevMilestoneIDRe   = regexp.MustCompile(`^M\d+$`)
	trichDevHeadingPrefixRe = regexp.MustCompile(`^#{1,6}\s+`)
	trichDevHeadingMileRe   = regexp.MustCompile(`^(M\d+)\b`)
	trichDevStatusLineRe    = regexp.MustCompile(`(?i)^Statuses:\s*(.+)$`)
	trichDevCodeSpanRe      = regexp.MustCompile("`([^`]+)`")
	trichDevUpdatedRe       = regexp.MustCompile(`^Updated:\s*(.+?)\s*$`)
	trichDevSectionRe       = regexp.MustCompile(`^##\s+(.+?)\s*$`)
	trichDevMilestoneCellRe = regexp.MustCompile(`^(M\d+)(?:\s+(.*))?$`)
	trichDevMilestoneWordRe = regexp.MustCompile(`\b(M\d+)\b`)
	trichDevNoneDecisionRe  = regexp.MustCompile(`(?i)^none\b\.?$`)
	trichDevNoneBlockedRe   = regexp.MustCompile(`(?i)^none\b`)
	trichDevDecisionItemRe  = regexp.MustCompile(`^[-*+]\s+`)
	trichDevTaskTitleRe     = regexp.MustCompile(`\b(M\d+-T\d+)\b`)
	trichDevGitDirLineRe    = regexp.MustCompile(`(?m)^gitdir:\s*(.+)$`)
)

type trichDevOpts struct {
	command     string
	json        bool
	check       bool
	root        *string
	help        bool
	all         bool
	anyDir      bool
	includeSelf bool
	session     *string
	parent      *string
	dir         *string
	db          *string
	limit       int
	chars       int
	staleAfter  float64
	hideStale   bool
}

func trichDevUsage() string {
	return strings.Join([]string{
		"Usage: trich-dev status [options]",
		"       trich-dev watch [options]",
		"",
		"Commands:",
		"  status              Print the concise owner status digest (default)",
		"  watch               Summarize active/recent opencode agent sessions",
		"",
		"Options:",
		"  --json              Print the digest/sessions as JSON",
		"  --check             Validate ledger/task references and result files;",
		"                      exit nonzero on errors",
		"  --root DIR          Read a trich directory (default: parent of bin/)",
		"  -h, --help          Show this help",
		"",
		"Watch options:",
		"  --all               Include idle/completed sessions (default: active only)",
		"  --session ID        Show one session by id",
		"  --parent ID         Filter by parent session id",
		"  --dir DIR           Filter by session directory (default: repo root)",
		"  --any-dir           Ignore the directory filter",
		"  --include-self      Include this process's OPENCODE_SESSION_ID (excluded by default)",
		"  --limit N           Maximum sessions to show (default 10)",
		"  --chars N           Max characters for thought/tool snippets (default 160)",
		"  --db PATH           Opencode DB path (default: XDG data dir + opencode/opencode.db)",
		"  --stale-after SEC   Mark busy sessions with no activity for SEC seconds stale",
		"                      (default 600; 0 disables). A recent session part or",
		"                      running tool keeps a busy session running.",
		"  --hide-stale        Omit stale sessions from watch output",
		"",
		"Environment:",
		"  TRICH_NEXT_ROOT      Default trich directory for --root",
		"  TRICH_OPENCODE_DB    Default opencode DB path for watch --db",
	}, "\n")
}

func trichDevPtr(s string) *string { return &s }

func trichDevParseArgs(argv []string, env map[string]string) (*trichDevOpts, error) {
	opts := &trichDevOpts{
		command:    "status",
		limit:      10,
		chars:      160,
		staleAfter: trichDevStaleDefault,
	}
	if v := env["TRICH_NEXT_ROOT"]; v != "" {
		opts.root = trichDevPtr(v)
	}
	if v := env["TRICH_OPENCODE_DB"]; v != "" {
		opts.db = trichDevPtr(v)
	}
	i := 0
	if len(argv) > 0 && argv[0] != "" && !strings.HasPrefix(argv[0], "-") {
		opts.command = argv[0]
		i = 1
	}
	for ; i < len(argv); i++ {
		arg := argv[i]
		switch {
		case arg == "--json":
			opts.json = true
		case arg == "--check":
			opts.check = true
		case arg == "--help" || arg == "-h":
			opts.help = true
		case arg == "--all":
			opts.all = true
		case arg == "--any-dir":
			opts.anyDir = true
		case arg == "--include-self":
			opts.includeSelf = true
		case arg == "--hide-stale":
			opts.hideStale = true
		case arg == "--root":
			i++
			if i >= len(argv) || argv[i] == "" {
				return nil, fmt.Errorf("--root requires a directory")
			}
			opts.root = trichDevPtr(argv[i])
		case strings.HasPrefix(arg, "--root="):
			v := arg[len("--root="):]
			if v == "" {
				return nil, fmt.Errorf("--root requires a directory")
			}
			opts.root = trichDevPtr(v)
		case arg == "--session":
			i++
			if i >= len(argv) || argv[i] == "" {
				return nil, fmt.Errorf("%s requires a value", arg)
			}
			opts.session = trichDevPtr(argv[i])
		case arg == "--parent":
			i++
			if i >= len(argv) || argv[i] == "" {
				return nil, fmt.Errorf("%s requires a value", arg)
			}
			opts.parent = trichDevPtr(argv[i])
		case arg == "--dir":
			i++
			if i >= len(argv) || argv[i] == "" {
				return nil, fmt.Errorf("%s requires a value", arg)
			}
			opts.dir = trichDevPtr(argv[i])
		case arg == "--db":
			i++
			if i >= len(argv) || argv[i] == "" {
				return nil, fmt.Errorf("%s requires a value", arg)
			}
			opts.db = trichDevPtr(argv[i])
		case strings.HasPrefix(arg, "--session="):
			opts.session = trichDevPtr(arg[len("--session="):])
		case strings.HasPrefix(arg, "--parent="):
			opts.parent = trichDevPtr(arg[len("--parent="):])
		case strings.HasPrefix(arg, "--dir="):
			opts.dir = trichDevPtr(arg[len("--dir="):])
		case strings.HasPrefix(arg, "--db="):
			opts.db = trichDevPtr(arg[len("--db="):])
		case arg == "--limit" || arg == "--chars":
			i++
			if i >= len(argv) || argv[i] == "" {
				return nil, fmt.Errorf("%s requires a number", arg)
			}
			n, ok := jsParseNumber(argv[i])
			if !ok || n < 1 {
				return nil, fmt.Errorf("%s must be a positive number", arg)
			}
			if arg == "--limit" {
				opts.limit = int(jsFloor(n))
			} else {
				opts.chars = int(jsFloor(n))
			}
		case strings.HasPrefix(arg, "--limit=") || strings.HasPrefix(arg, "--chars="):
			idx := strings.IndexByte(arg, '=')
			name := arg[:idx]
			n, ok := jsParseNumber(arg[idx+1:])
			if !ok || n < 1 {
				return nil, fmt.Errorf("%s must be a positive number", name)
			}
			if name == "--limit" {
				opts.limit = int(jsFloor(n))
			} else {
				opts.chars = int(jsFloor(n))
			}
		case arg == "--stale-after":
			i++
			if i >= len(argv) || argv[i] == "" {
				return nil, fmt.Errorf("--stale-after requires a number")
			}
			n, ok := jsParseNumber(argv[i])
			if !ok || n < 0 {
				return nil, fmt.Errorf("--stale-after must be a non-negative number")
			}
			if n == 0 {
				n = 0
			}
			opts.staleAfter = n
		case strings.HasPrefix(arg, "--stale-after="):
			n, ok := jsParseNumber(arg[len("--stale-after="):])
			if !ok || n < 0 {
				return nil, fmt.Errorf("--stale-after must be a non-negative number")
			}
			if n == 0 {
				n = 0
			}
			opts.staleAfter = n
		default:
			return nil, fmt.Errorf("unknown argument: %s", arg)
		}
	}
	return opts, nil
}

// jsFloor implements Math.floor for finite/Inf values used by --limit/--chars.
func jsFloor(n float64) float64 {
	if n != n || n == 0 {
		return n
	}
	f := float64(int64(n))
	if n < 0 && f != n {
		f--
	}
	if n > 1e18 || n < -1e18 {
		return n
	}
	return f
}

type trichDevIssue struct {
	File    string `json:"file"`
	Line    *int   `json:"line"`
	Message string `json:"message"`
}

type trichDevTaskRow struct {
	ID      string
	Status  string
	Owner   string
	Title   string
	Gate    string
	Line    int
	Heading string
}

type trichDevMilestone struct {
	ID      string
	Name    string
	Goal    string
	Gate    string
	Line    int
	Heading string
}

type trichDevLedgerState struct {
	Found             bool
	Statuses          map[string]bool
	Milestones        map[string]*trichDevMilestone
	MilestoneOrder    []string
	SectionMilestones map[string]bool
	TaskRows          []*trichDevTaskRow
	RowsByID          map[string]*trichDevTaskRow
}

type trichDevStatusDoc struct {
	Found         bool
	Updated       *string
	MilestoneText *string
	MilestoneID   *string
	Decisions     []string
	Blocked       []string
}

type trichDevScenarioRecord struct {
	Name      string  `json:"name"`
	Status    string  `json:"status"`
	RawStatus string  `json:"rawStatus"`
	Reason    *string `json:"reason"`
	Source    string  `json:"source"`
}

type trichDevBenchRecord struct {
	Metric  string   `json:"metric"`
	Value   float64  `json:"value"`
	Min     *float64 `json:"min"`
	Max     *float64 `json:"max"`
	Unit    string   `json:"unit"`
	Source  string   `json:"source"`
	Field   string   `json:"field"`
	Date    *string  `json:"date"`
	Machine *string  `json:"machine"`
}

type trichDevScenarioState struct {
	Scripts     []string
	ResultFiles []string
	Results     []trichDevScenarioRecord
	Passed      int
	Failed      int
	Other       int
}

type trichDevBenchmarkState struct {
	Files   []string
	Records map[string]*trichDevBenchRecord
	Found   []string
}

type trichDevState struct {
	Root      string
	Errors    []trichDevIssue
	Warnings  []trichDevIssue
	Ledger    trichDevLedgerState
	Status    trichDevStatusDoc
	Scenarios trichDevScenarioState
	Bench     trichDevBenchmarkState
}

func trichDevMakeState(root string) *trichDevState {
	statuses := map[string]bool{}
	for _, s := range trichDevDefaultStatuses {
		statuses[s] = true
	}
	return &trichDevState{
		Root:     root,
		Errors:   []trichDevIssue{},
		Warnings: []trichDevIssue{},
		Ledger: trichDevLedgerState{
			Statuses:          statuses,
			Milestones:        map[string]*trichDevMilestone{},
			SectionMilestones: map[string]bool{},
			TaskRows:          []*trichDevTaskRow{},
			RowsByID:          map[string]*trichDevTaskRow{},
		},
		Status: trichDevStatusDoc{
			Decisions: []string{},
			Blocked:   []string{},
		},
		Scenarios: trichDevScenarioState{
			Scripts:     []string{},
			ResultFiles: []string{},
			Results:     []trichDevScenarioRecord{},
		},
		Bench: trichDevBenchmarkState{
			Files:   []string{},
			Records: map[string]*trichDevBenchRecord{},
			Found:   []string{},
		},
	}
}

func trichDevRelPath(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}

func trichDevLinePtr(line int) *int {
	if line <= 0 {
		return nil
	}
	n := line
	return &n
}

func trichDevIssueItem(file string, line int, message string) trichDevIssue {
	return trichDevIssue{File: file, Line: trichDevLinePtr(line), Message: message}
}

func trichDevAddError(st *trichDevState, file string, line int, message string) {
	st.Errors = append(st.Errors, trichDevIssueItem(file, line, message))
}

func trichDevAddWarning(st *trichDevState, file string, line int, message string) {
	st.Warnings = append(st.Warnings, trichDevIssueItem(file, line, message))
}

func trichDevFormatIssue(item trichDevIssue) string {
	loc := item.File
	if loc == "" {
		loc = "(root)"
	}
	if item.Line != nil && *item.Line != 0 {
		return fmt.Sprintf("%s:%d: %s", loc, *item.Line, item.Message)
	}
	return loc + ": " + item.Message
}

func trichDevReadText(st *trichDevState, file string, required bool) *string {
	rel := trichDevRelPath(st.Root, file)
	if _, err := os.Stat(file); err != nil {
		if required {
			trichDevAddError(st, rel, 0, "file not found")
		}
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		trichDevAddError(st, rel, 0, "cannot read file: "+err.Error())
		return nil
	}
	text := string(data)
	return &text
}

func splitLinesJS(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Split(text, "\n")
}

func trichDevNormalizeOwner(value string) string {
	text := strings.Join(strings.Fields(value), " ")
	switch text {
	case "-", "--", "—", "–":
		return "—"
	}
	return text
}

func trichDevParseCells(line string) []string {
	text := jsTrim(line)
	if strings.HasPrefix(text, "|") {
		text = text[1:]
	}
	if strings.HasSuffix(text, "|") {
		text = text[:len(text)-1]
	}
	parts := strings.Split(text, "|")
	for i := range parts {
		parts[i] = jsTrim(parts[i])
	}
	return parts
}

func trichDevIsSeparatorCells(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		if !trichDevSepCellRe.MatchString(cell) {
			return false
		}
	}
	return true
}

var trichDevSepCellRe = regexp.MustCompile(`^:?-+:?$`)

func trichDevHeaderNorm(header string) string {
	return strings.Join(strings.Fields(strings.ToLower(header)), " ")
}

func trichDevHeaderIndex(header []string, names []string) int {
	for _, name := range names {
		for i, h := range header {
			if h == name {
				return i
			}
		}
	}
	return -1
}

func trichDevCellAt(cells []string, idx int) string {
	if idx < 0 || idx >= len(cells) {
		return ""
	}
	return cells[idx]
}

func trichDevContains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

type trichDevBlockLine struct {
	Line int
	Text string
}

func parseTrichDevLedger(st *trichDevState) {
	file := filepath.Join(st.Root, "LEDGER.md")
	text := trichDevReadText(st, file, true)
	if text == nil {
		return
	}
	ledger := &st.Ledger
	ledger.Found = true
	lines := splitLinesJS(*text)
	statuses := map[string]bool{}
	for _, line := range lines {
		m := trichDevStatusLineRe.FindStringSubmatch(line)
		if len(m) == 0 {
			continue
		}
		for _, tok := range trichDevCodeSpanRe.FindAllStringSubmatch(m[1], -1) {
			statuses[strings.ToLower(jsTrim(tok[1]))] = true
		}
	}
	if len(statuses) > 0 {
		ledger.Statuses = statuses
	}
	seenTaskIDs := map[string]int{}
	heading := ""
	for i := 0; i < len(lines); {
		line := lines[i]
		if trichDevHeadingPrefixRe.MatchString(line) {
			heading = jsTrim(trichDevHeadingPrefixRe.ReplaceAllString(line, ""))
			if hm := trichDevHeadingMileRe.FindStringSubmatch(heading); len(hm) > 0 && trichDevMilestoneIDRe.MatchString(hm[1]) {
				ledger.SectionMilestones[hm[1]] = true
			}
			i++
			continue
		}
		if strings.HasPrefix(jsTrim(line), "|") {
			block := []trichDevBlockLine{}
			for i < len(lines) && strings.HasPrefix(jsTrim(lines[i]), "|") {
				block = append(block, trichDevBlockLine{Line: i + 1, Text: lines[i]})
				i++
			}
			trichDevParseLedgerTable(st, block, heading, seenTaskIDs)
			continue
		}
		i++
	}
	for _, row := range ledger.TaskRows {
		milestone := row.ID
		if len(row.ID) > 0 {
			milestone = strings.Split(row.ID, "-")[0]
		}
		if mm := trichDevTaskMilestoneRe.FindStringSubmatch(row.ID); len(mm) > 0 {
			milestone = mm[1]
		}
		if len(ledger.Milestones) > 0 && !trichDevMapHasMilestone(ledger.Milestones, milestone) && !ledger.SectionMilestones[milestone] {
			trichDevAddError(st, "LEDGER.md", row.Line, "task "+row.ID+" references unknown milestone "+milestone)
		}
	}
}

func trichDevMapHasMilestone(m map[string]*trichDevMilestone, id string) bool {
	_, ok := m[id]
	return ok
}

func trichDevParseLedgerTable(st *trichDevState, block []trichDevBlockLine, heading string, seenTaskIDs map[string]int) {
	ledger := &st.Ledger
	headerLine := block[0]
	if len(block) < 2 {
		trichDevAddError(st, "LEDGER.md", headerLine.Line, "markdown table has no rows or separator")
		return
	}
	rawHeader := trichDevParseCells(headerLine.Text)
	header := make([]string, len(rawHeader))
	for i, cell := range rawHeader {
		header[i] = trichDevHeaderNorm(cell)
	}
	second := trichDevParseCells(block[1].Text)
	if !trichDevIsSeparatorCells(second) {
		trichDevAddError(st, "LEDGER.md", headerLine.Line, "markdown table is missing its separator row")
	}
	dataRows := []trichDevBlockLine{}
	for _, entry := range block[1:] {
		if !trichDevIsSeparatorCells(trichDevParseCells(entry.Text)) {
			dataRows = append(dataRows, entry)
		}
	}
	hasMilestone := trichDevContains(header, "milestone")
	hasID := trichDevContains(header, "id")
	hasStatus := trichDevContains(header, "status")
	if hasMilestone && trichDevContains(header, "goal") && trichDevContains(header, "gate") {
		milestoneIdx := trichDevIndex(header, "milestone")
		goalIdx := trichDevIndex(header, "goal")
		gateIdx := trichDevIndex(header, "gate")
		for _, entry := range dataRows {
			cells := trichDevParseCells(entry.Text)
			if len(cells) != len(header) {
				trichDevAddError(st, "LEDGER.md", entry.Line,
					fmt.Sprintf("expected %d columns, found %d", len(header), len(cells)))
			}
			milestoneCell := jsTrim(trichDevCellAt(cells, milestoneIdx))
			goal := jsTrim(trichDevCellAt(cells, goalIdx))
			gate := jsTrim(trichDevCellAt(cells, gateIdx))
			if milestoneCell == "" {
				trichDevAddError(st, "LEDGER.md", entry.Line, "milestone row has an empty milestone")
				continue
			}
			idMatch := trichDevMilestoneCellRe.FindStringSubmatch(milestoneCell)
			if len(idMatch) == 0 {
				trichDevAddError(st, "LEDGER.md", entry.Line,
					fmt.Sprintf("malformed milestone %q (expected M<number> <name>)", milestoneCell))
				continue
			}
			id := idMatch[1]
			name := ""
			if len(idMatch) > 2 {
				name = jsTrim(idMatch[2])
			}
			if !trichDevMilestoneIDRe.MatchString(id) {
				trichDevAddError(st, "LEDGER.md", entry.Line, fmt.Sprintf("malformed milestone ID %q", id))
			}
			if goal == "" {
				trichDevAddError(st, "LEDGER.md", entry.Line, "milestone "+id+" has an empty goal")
			}
			if gate == "" {
				trichDevAddError(st, "LEDGER.md", entry.Line, "milestone "+id+" has an empty gate")
			}
			_, exists := ledger.Milestones[id]
			if exists {
				trichDevAddError(st, "LEDGER.md", entry.Line, "duplicate milestone ID "+id)
			} else {
				ledger.MilestoneOrder = append(ledger.MilestoneOrder, id)
			}
			ledger.Milestones[id] = &trichDevMilestone{
				ID: id, Name: name, Goal: goal, Gate: gate, Line: entry.Line, Heading: heading,
			}
		}
		return
	}
	if hasID && !hasStatus {
		trichDevAddError(st, "LEDGER.md", headerLine.Line, "task table has an ID column but no Status column")
		return
	}
	if !hasID || !hasStatus {
		return
	}
	idIdx := trichDevIndex(header, "id")
	statusIdx := trichDevIndex(header, "status")
	ownerIdx := trichDevHeaderIndex(header, []string{"owner"})
	titleIdx := trichDevHeaderIndex(header, []string{"task", "item", "title", "name"})
	gateIdx := trichDevHeaderIndex(header, []string{"gate / evidence", "gate", "evidence"})
	for _, entry := range dataRows {
		cells := trichDevParseCells(entry.Text)
		if len(cells) != len(header) {
			trichDevAddError(st, "LEDGER.md", entry.Line,
				fmt.Sprintf("expected %d columns, found %d", len(header), len(cells)))
		}
		id := jsTrim(trichDevCellAt(cells, idIdx))
		status := strings.ToLower(jsTrim(trichDevCellAt(cells, statusIdx)))
		owner := ""
		if ownerIdx >= 0 {
			owner = trichDevNormalizeOwner(trichDevCellAt(cells, ownerIdx))
		}
		title := ""
		if titleIdx >= 0 {
			title = jsTrim(trichDevCellAt(cells, titleIdx))
		}
		gate := ""
		if gateIdx >= 0 {
			gate = jsTrim(trichDevCellAt(cells, gateIdx))
		}
		if id == "" {
			trichDevAddError(st, "LEDGER.md", entry.Line, "task row has an empty ID")
			continue
		}
		if !trichDevTaskIDRe.MatchString(id) {
			trichDevAddError(st, "LEDGER.md", entry.Line, fmt.Sprintf("malformed task ID %q", id))
		}
		if status == "" {
			trichDevAddError(st, "LEDGER.md", entry.Line, "task "+id+" has an empty status")
		} else if !ledger.Statuses[status] {
			trichDevAddError(st, "LEDGER.md", entry.Line, fmt.Sprintf("task %s has unknown status %q", id, status))
		}
		if owner == "" {
			trichDevAddError(st, "LEDGER.md", entry.Line, "task "+id+" has an empty owner")
		}
		if titleIdx >= 0 && title == "" {
			trichDevAddError(st, "LEDGER.md", entry.Line, "task "+id+" has an empty title")
		}
		if first, exists := seenTaskIDs[id]; exists {
			trichDevAddError(st, "LEDGER.md", entry.Line,
				fmt.Sprintf("duplicate task ID %s (first at line %d)", id, first))
		} else {
			seenTaskIDs[id] = entry.Line
		}
		row := &trichDevTaskRow{
			ID: id, Status: status, Owner: owner, Title: title, Gate: gate,
			Line: entry.Line, Heading: heading,
		}
		ledger.TaskRows = append(ledger.TaskRows, row)
		if _, exists := ledger.RowsByID[id]; !exists {
			ledger.RowsByID[id] = row
		}
	}
}

func trichDevIndex(list []string, value string) int {
	for i, item := range list {
		if item == value {
			return i
		}
	}
	return -1
}

func trichDevStripEdgeStars(s string) string {
	for strings.HasPrefix(s, "*") {
		s = s[1:]
	}
	for strings.HasSuffix(s, "*") {
		s = s[:len(s)-1]
	}
	return s
}

func parseTrichDevStatusDoc(st *trichDevState) {
	file := filepath.Join(st.Root, "STATUS.md")
	text := trichDevReadText(st, file, false)
	if text == nil {
		trichDevAddWarning(st, "STATUS.md", 0, "file not found; status digest will omit updated/decisions")
		return
	}
	doc := &st.Status
	doc.Found = true
	lines := splitLinesJS(*text)
	for _, line := range lines {
		if doc.Updated != nil {
			break
		}
		if m := trichDevUpdatedRe.FindStringSubmatch(line); len(m) > 0 {
			val := jsTrim(m[1])
			doc.Updated = &val
		}
	}
	section := ""
	for _, line := range lines {
		if m := trichDevSectionRe.FindStringSubmatch(line); len(m) > 0 {
			section = strings.ToLower(jsTrim(m[1]))
			continue
		}
		if section == "current milestone" {
			trimmed := jsTrim(line)
			if trimmed == "" || doc.MilestoneText != nil {
				continue
			}
			value := jsTrim(trichDevStripEdgeStars(trimmed))
			if value == "" {
				continue
			}
			doc.MilestoneText = &value
			if idm := trichDevMilestoneWordRe.FindStringSubmatch(value); len(idm) > 0 {
				id := idm[1]
				doc.MilestoneID = &id
			}
		} else if section != "" && strings.HasPrefix(section, "decisions needed") {
			trimmed := jsTrim(line)
			if trimmed != "" {
				doc.Decisions = append(doc.Decisions, trimmed)
			}
		} else if section != "" && strings.HasPrefix(section, "blocked") {
			trimmed := jsTrim(line)
			if trimmed != "" {
				doc.Blocked = append(doc.Blocked, trimmed)
			}
		}
	}
	if len(doc.Decisions) == 1 && trichDevNoneDecisionRe.MatchString(doc.Decisions[0]) {
		doc.Decisions = []string{}
	}
}

func findTrichDevFiles(st *trichDevState, dir string, predicate func(string, string) bool) []string {
	out := []string{}
	if dir == "" {
		return out
	}
	if _, err := os.Stat(dir); err != nil {
		return out
	}
	stat, err := os.Stat(dir)
	if err != nil || !stat.IsDir() {
		return out
	}
	var walk func(current string)
	walk = func(current string) {
		entries, err := os.ReadDir(current)
		if err != nil {
			trichDevAddError(st, trichDevRelPath(st.Root, current), 0, "cannot list directory: "+err.Error())
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, ent := range entries {
			name := ent.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			full := filepath.Join(current, name)
			if ent.IsDir() {
				walk(full)
			} else if ent.Type().IsRegular() && predicate(full, name) {
				out = append(out, full)
			}
		}
	}
	walk(dir)
	return out
}

func trichDevReadJSON(st *trichDevState, file string) *jsVal {
	rel := trichDevRelPath(st.Root, file)
	data, err := os.ReadFile(file)
	if err != nil {
		trichDevAddError(st, rel, 0, "cannot read file: "+err.Error())
		return nil
	}
	val, err := parseJSONValue(string(data))
	if err != nil {
		trichDevAddError(st, rel, 0, "invalid JSON: "+err.Error())
		return nil
	}
	if val.kind == jsNull {
		return nil
	}
	return &val
}

func trichDevNormalizeKey(raw string) string {
	lower := strings.ToLower(raw)
	var b strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var trichDevMetricAliases = map[string][]string{
	"cold": {
		"cold", "coldms", "coldstart", "coldstartup", "coldfirstframe",
		"coldfirstpresent", "startupcold", "startupcoldms",
	},
	"warm": {
		"warm", "warmms", "warmstart", "warmstartup", "warmtemplate",
		"warmtemplatems", "startupwarm", "startupwarmms",
	},
	"restore": {
		"restore", "restorems", "restorestart", "restorestartup", "reattach",
		"reattachms", "startuprestore", "startuprestorems",
	},
	"rebuild": {
		"rebuild", "rebuildms", "rebuildtest", "rebuildtestms", "loop", "loopms",
		"rebuildloop", "buildtest", "buildtestms", "rebuilttestloop",
	},
	"hostLoad": {
		"hostload", "parallelhostload", "hostloadms", "hostloadcpu", "hostloadrss",
	},
}

var trichDevMetricOrder = []string{"cold", "warm", "restore", "rebuild", "hostLoad"}

func trichDevCanonicalMetric(raw string) (string, bool) {
	norm := trichDevNormalizeKey(raw)
	if norm == "" {
		return "", false
	}
	for _, metric := range trichDevMetricOrder {
		for _, alias := range trichDevMetricAliases[metric] {
			if alias == norm {
				return metric, true
			}
		}
	}
	return "", false
}

func trichDevNumericValue(v jsVal) (float64, bool) {
	if v.kind == jsNumber && !isNaNOrInf(v.num) {
		return v.num, true
	}
	if v.kind == jsString && jsTrim(v.str) != "" {
		if n, ok := jsParseNumber(v.str); ok {
			return n, true
		}
	}
	return 0, false
}

func isNaNOrInf(f float64) bool {
	return f != f || f > 1.7976931348623157e308 || f < -1.7976931348623157e308
}

func trichDevNormalizedEntries(obj jsVal) map[string]jsVal {
	out := map[string]jsVal{}
	if obj.kind != jsObject {
		return out
	}
	for _, m := range obj.obj {
		norm := trichDevNormalizeKey(m.Key)
		if _, exists := out[norm]; !exists {
			out[norm] = m.Val
		}
	}
	return out
}

func trichDevPickNumericField(entries map[string]jsVal, names []string) (float64, bool) {
	for _, name := range names {
		v, ok := entries[name]
		if !ok {
			continue
		}
		if n, ok := trichDevNumericValue(v); ok {
			return n, true
		}
	}
	return 0, false
}

func trichDevStringField(obj jsVal, names []string) *string {
	if obj.kind != jsObject {
		return nil
	}
	for _, name := range names {
		v, ok := obj.get(name)
		if !ok {
			continue
		}
		if v.kind == jsString && jsTrim(v.str) != "" {
			s := jsTrim(v.str)
			return &s
		}
	}
	return nil
}

type trichDevBenchMeta struct {
	Date    *string
	Machine *string
}

func trichDevExtractBenchRecords(root jsVal, source string, meta trichDevBenchMeta) []*trichDevBenchRecord {
	records := []*trichDevBenchRecord{}
	addMeasurement := func(metric string, raw jsVal, fieldName string) bool {
		if n, ok := trichDevNumericValue(raw); ok {
			records = append(records, &trichDevBenchRecord{
				Metric: metric, Value: n, Min: nil, Max: nil, Unit: "ms",
				Source: source, Field: fieldName, Date: meta.Date, Machine: meta.Machine,
			})
			return true
		}
		if raw.kind != jsObject {
			return false
		}
		entries := trichDevNormalizedEntries(raw)
		median, ok := trichDevPickNumericField(entries, []string{
			"median", "medianms", "p50", "p50ms", "value", "valuems", "ms", "medianvalue",
		})
		if !ok {
			return false
		}
		min, hasMin := trichDevPickNumericField(entries, []string{"min", "minms", "minvalue"})
		max, hasMax := trichDevPickNumericField(entries, []string{"max", "maxms", "maxvalue"})
		unit := "ms"
		if uv, exists := entries["unit"]; exists && uv.kind == jsString && jsTrim(uv.str) != "" {
			unit = jsTrim(uv.str)
		}
		rec := &trichDevBenchRecord{
			Metric: metric, Value: median, Min: nil, Max: nil, Unit: unit,
			Source: source, Field: fieldName, Date: meta.Date, Machine: meta.Machine,
		}
		if hasMin {
			v := min
			rec.Min = &v
		}
		if hasMax {
			v := max
			rec.Max = &v
		}
		records = append(records, rec)
		return true
	}
	var walk func(node jsVal, prefix string)
	walk = func(node jsVal, prefix string) {
		if node.kind == jsArray {
			for _, item := range node.arr {
				if jsTruthy(item) && item.kind == jsObject {
					name := trichDevStringField(item, []string{"metric", "name", "key", "kind", "benchmark"})
					metric := ""
					if name != nil {
						if m, ok := trichDevCanonicalMetric(*name); ok {
							metric = m
						}
					}
					if metric != "" {
						fieldName := prefix
						if fieldName == "" && name != nil {
							fieldName = *name
						}
						if addMeasurement(metric, item, fieldName) {
							continue
						}
					}
				}
				walk(item, prefix)
			}
			return
		}
		if node.kind != jsObject {
			return
		}
		for _, m := range node.obj {
			key := m.Key
			value := m.Val
			metric, isMetric := trichDevCanonicalMetric(key)
			fieldName := key
			if prefix != "" {
				fieldName = prefix + "." + key
			}
			if isMetric {
				if addMeasurement(metric, value, fieldName) {
					continue
				}
			}
			if jsTruthy(value) && (value.kind == jsObject || value.kind == jsArray) {
				walk(value, fieldName)
			}
		}
	}
	walk(root, "")
	return records
}

func parseTrichDevBench(st *trichDevState) {
	benchDir := filepath.Join(st.Root, "bench")
	files := findTrichDevFiles(st, benchDir, func(full, name string) bool {
		lower := strings.ToLower(name)
		return strings.HasSuffix(lower, ".json") && !strings.Contains(lower, "budget")
	})
	type loadedBench struct {
		file    string
		rel     string
		mtimeMs float64
		records []*trichDevBenchRecord
	}
	loaded := []loadedBench{}
	for _, file := range files {
		data := trichDevReadJSON(st, file)
		if data == nil {
			continue
		}
		rel := trichDevRelPath(st.Root, file)
		meta := trichDevBenchMeta{
			Date:    trichDevStringField(*data, []string{"date", "timestamp", "generatedAt", "runDate"}),
			Machine: trichDevStringField(*data, []string{"machine", "host", "environment"}),
		}
		records := trichDevExtractBenchRecords(*data, rel, meta)
		if data.kind == jsObject {
			if kv, ok := data.get("kind"); ok && kv.kind == jsString {
				kind := strings.ToLower(kv.str)
				if kind == "budget" || kind == "budgets" {
					st.Bench.Found = append(st.Bench.Found, rel)
					continue
				}
			}
		}
		mtimeMs := 0.0
		if fi, err := os.Stat(file); err == nil {
			mtimeMs = float64(fi.ModTime().UnixNano()) / 1e6
		}
		st.Bench.Files = append(st.Bench.Files, rel)
		if len(records) > 0 {
			st.Bench.Found = append(st.Bench.Found, rel)
		}
		loaded = append(loaded, loadedBench{file: file, rel: rel, mtimeMs: mtimeMs, records: records})
	}
	sort.SliceStable(loaded, func(i, j int) bool {
		if loaded[i].mtimeMs != loaded[j].mtimeMs {
			return loaded[i].mtimeMs > loaded[j].mtimeMs
		}
		return loaded[i].rel < loaded[j].rel
	})
	for _, entry := range loaded {
		for _, record := range entry.records {
			if _, exists := st.Bench.Records[record.Metric]; !exists {
				st.Bench.Records[record.Metric] = record
			}
		}
	}
}

func trichDevIsScenarioResultFile(rel string) bool {
	norm := strings.ToLower(rel)
	parts := strings.Split(norm, "/")
	for _, part := range parts {
		if part == "results" {
			return true
		}
	}
	return strings.Contains(parts[len(parts)-1], "result")
}

func trichDevNormalizeScenarioStatus(raw jsVal) string {
	if raw.kind == jsBool {
		if raw.boolv {
			return "pass"
		}
		return "fail"
	}
	text := ""
	if raw.kind != jsNull {
		text = jsStringValue(raw)
	}
	lower := strings.ToLower(jsTrim(text))
	switch lower {
	case "pass", "passed", "ok", "success", "succeeded", "true":
		return "pass"
	case "fail", "failed", "failure", "error", "errored", "false":
		return "fail"
	case "skip", "skipped":
		return "skip"
	case "pending", "not_run", "notrun", "planned", "not-run":
		return "pending"
	}
	return "other"
}

func trichDevScenarioRecordFromObject(item jsVal, fallbackName *string, source string) *trichDevScenarioRecord {
	if item.kind == jsString || item.kind == jsBool {
		if fallbackName == nil || *fallbackName == "" {
			return nil
		}
		return &trichDevScenarioRecord{
			Name:      *fallbackName,
			Status:    trichDevNormalizeScenarioStatus(item),
			RawStatus: jsStringValue(item),
			Reason:    nil,
			Source:    source,
		}
	}
	if !jsTruthy(item) || item.kind != jsObject {
		return nil
	}
	namePtr := trichDevStringField(item, []string{"name", "id", "scenario", "script", "case"})
	var name *string
	if namePtr != nil && *namePtr != "" {
		name = namePtr
	} else if fallbackName != nil && *fallbackName != "" {
		name = fallbackName
	}
	if name == nil || *name == "" {
		return nil
	}
	var rawStatus jsVal
	foundStatus := false
	for _, key := range []string{"status", "result", "outcome"} {
		if v, ok := item.get(key); ok && v.kind != jsNull {
			rawStatus = v
			foundStatus = true
			break
		}
	}
	if !foundStatus {
		for _, key := range []string{"passed", "pass", "ok"} {
			if v, ok := item.get(key); ok && v.kind == jsBool {
				rawStatus = v
				foundStatus = true
				break
			}
		}
	}
	if !foundStatus {
		return nil
	}
	var reason *string
	for _, key := range []string{"error", "reason", "message", "detail", "details"} {
		if v, ok := item.get(key); ok && v.kind == jsString && jsTrim(v.str) != "" {
			s := jsTrim(v.str)
			reason = &s
			break
		}
	}
	if reason == nil {
		if fv, ok := item.get("failures"); ok && fv.kind == jsArray && len(fv.arr) > 0 {
			parts := make([]string, len(fv.arr))
			for i, v := range fv.arr {
				if v.kind == jsString {
					parts[i] = v.str
				} else {
					parts[i] = jsStringifyVal(v)
				}
			}
			s := strings.Join(parts, "; ")
			reason = &s
		}
	}
	return &trichDevScenarioRecord{
		Name:      *name,
		Status:    trichDevNormalizeScenarioStatus(rawStatus),
		RawStatus: jsStringValue(rawStatus),
		Reason:    reason,
		Source:    source,
	}
}

func trichDevNodeFieldTruthy(node jsVal, key string) bool {
	v, ok := node.get(key)
	return ok && jsTruthy(v)
}

func trichDevExtractScenarioRecords(node jsVal, source string, fallbackName *string) []trichDevScenarioRecord {
	records := []trichDevScenarioRecord{}
	if node.kind == jsArray {
		for _, item := range node.arr {
			rec := trichDevScenarioRecordFromObject(item, fallbackName, source)
			if rec != nil {
				records = append(records, *rec)
			} else if jsTruthy(item) && (item.kind == jsObject || item.kind == jsArray) {
				records = append(records, trichDevExtractScenarioRecords(item, source, nil)...)
			}
		}
		return records
	}
	if node.kind != jsObject {
		return records
	}
	containerKeys := []string{"scenarios", "results", "cases", "tests"}
	present := []string{}
	for _, key := range containerKeys {
		if _, ok := node.get(key); ok {
			present = append(present, key)
		}
	}
	if len(present) > 0 {
		for _, key := range present {
			value, _ := node.get(key)
			if value.kind == jsArray || (jsTruthy(value) && value.kind == jsObject) {
				if value.kind == jsArray {
					records = append(records, trichDevExtractScenarioRecords(value, source, fallbackName)...)
				} else {
					for _, m := range value.obj {
						name := m.Key
						rec := trichDevScenarioRecordFromObject(m.Val, &name, source)
						if rec != nil {
							records = append(records, *rec)
						} else if jsTruthy(m.Val) && (m.Val.kind == jsObject || m.Val.kind == jsArray) {
							records = append(records, trichDevExtractScenarioRecords(m.Val, source, &name)...)
						}
					}
				}
			}
		}
		return records
	}
	selfRecord := trichDevScenarioRecordFromObject(node, fallbackName, source)
	if selfRecord != nil && (trichDevNodeFieldTruthy(node, "name") ||
		trichDevNodeFieldTruthy(node, "id") ||
		trichDevNodeFieldTruthy(node, "scenario") ||
		(fallbackName != nil && *fallbackName != "")) {
		return []trichDevScenarioRecord{*selfRecord}
	}
	for _, m := range node.obj {
		name := m.Key
		if m.Val.kind == jsArray || (jsTruthy(m.Val) && m.Val.kind == jsObject) {
			rec := trichDevScenarioRecordFromObject(m.Val, &name, source)
			if rec != nil {
				records = append(records, *rec)
			} else {
				records = append(records, trichDevExtractScenarioRecords(m.Val, source, &name)...)
			}
		} else if m.Val.kind == jsString || m.Val.kind == jsBool {
			rec := trichDevScenarioRecordFromObject(m.Val, &name, source)
			if rec != nil {
				records = append(records, *rec)
			}
		}
	}
	return records
}

func parseTrichDevScenarios(st *trichDevState) {
	scenariosDir := filepath.Join(st.Root, "scenarios")
	oracleDir := filepath.Join(st.Root, "oracle")
	scriptFiles := findTrichDevFiles(st, scenariosDir, func(full, name string) bool {
		return strings.HasSuffix(name, ".scn")
	})
	scripts := make([]string, 0, len(scriptFiles))
	for _, file := range scriptFiles {
		rel := trichDevRelPath(st.Root, file)
		rel = strings.TrimPrefix(rel, "scenarios/")
		rel = strings.TrimSuffix(rel, ".scn")
		scripts = append(scripts, rel)
	}
	sort.Strings(scripts)
	st.Scenarios.Scripts = scripts
	candidateFiles := append(
		findTrichDevFiles(st, scenariosDir, func(full, name string) bool {
			return strings.HasSuffix(name, ".json")
		}),
		findTrichDevFiles(st, oracleDir, func(full, name string) bool {
			return strings.HasSuffix(name, ".json")
		})...,
	)
	filtered := []string{}
	for _, file := range candidateFiles {
		if trichDevIsScenarioResultFile(trichDevRelPath(st.Root, file)) {
			filtered = append(filtered, file)
		}
	}
	type loadedScenario struct {
		rel     string
		mtimeMs float64
		records []trichDevScenarioRecord
	}
	loaded := []loadedScenario{}
	for _, file := range filtered {
		rel := trichDevRelPath(st.Root, file)
		data := trichDevReadJSON(st, file)
		if data == nil {
			continue
		}
		records := trichDevExtractScenarioRecords(*data, rel, nil)
		mtimeMs := 0.0
		if fi, err := os.Stat(file); err == nil {
			mtimeMs = float64(fi.ModTime().UnixNano()) / 1e6
		}
		st.Scenarios.ResultFiles = append(st.Scenarios.ResultFiles, rel)
		if len(records) == 0 {
			trichDevAddWarning(st, rel, 0, "scenario result file contains no recognizable scenario records")
		}
		loaded = append(loaded, loadedScenario{rel: rel, mtimeMs: mtimeMs, records: records})
	}
	sort.SliceStable(loaded, func(i, j int) bool {
		if loaded[i].mtimeMs != loaded[j].mtimeMs {
			return loaded[i].mtimeMs > loaded[j].mtimeMs
		}
		return loaded[i].rel < loaded[j].rel
	})
	seen := map[string]bool{}
	for _, entry := range loaded {
		for _, record := range entry.records {
			if seen[record.Name] {
				continue
			}
			seen[record.Name] = true
			st.Scenarios.Results = append(st.Scenarios.Results, record)
		}
	}
	sort.SliceStable(st.Scenarios.Results, func(i, j int) bool {
		return st.Scenarios.Results[i].Name < st.Scenarios.Results[j].Name
	})
	for _, result := range st.Scenarios.Results {
		switch result.Status {
		case "pass":
			st.Scenarios.Passed++
		case "fail":
			st.Scenarios.Failed++
		default:
			st.Scenarios.Other++
		}
	}
}

func trichDevFormatNumber(n float64) string {
	if n != n || n > 1.7976931348623157e308 || n < -1.7976931348623157e308 {
		return jsNumberString(n)
	}
	if n == truncFloat(n) {
		return jsNumberString(n)
	}
	// Mimic Number(n.toFixed(2)).
	abs := n
	sign := 1.0
	if abs < 0 {
		abs = -abs
		sign = -1
	}
	rounded := sign * floorFloat(abs*100+0.5) / 100
	return jsNumberString(rounded)
}

func truncFloat(n float64) float64 {
	if n < 0 {
		return -floorFloat(-n)
	}
	return floorFloat(n)
}

func floorFloat(n float64) float64 {
	f := float64(int64(n))
	if n > 1e18 || n < -1e18 {
		return n
	}
	if f > n {
		f--
	}
	return f
}

func trichDevFormatMeasurement(rec *trichDevBenchRecord) string {
	unit := rec.Unit
	if unit == "" {
		unit = "ms"
	}
	text := trichDevFormatNumber(rec.Value) + " " + unit
	rangeParts := []string{}
	if rec.Min != nil {
		rangeParts = append(rangeParts, "min "+trichDevFormatNumber(*rec.Min))
	}
	if rec.Max != nil {
		rangeParts = append(rangeParts, "max "+trichDevFormatNumber(*rec.Max))
	}
	if len(rangeParts) > 0 {
		text += " (" + strings.Join(rangeParts, ", ") + ")"
	}
	if rec.Source != "" {
		text += " [" + rec.Source + "]"
	}
	if rec.Machine != nil && *rec.Machine != "" {
		text += " machine=" + *rec.Machine
	}
	return text
}

type trichDevDigestCounts struct {
	Ready    int `json:"ready"`
	Active   int `json:"active"`
	Blocked  int `json:"blocked"`
	Proposed int `json:"proposed"`
	Done     int `json:"done"`
	Cut      int `json:"cut"`
}

type trichDevDigestRow struct {
	ID     string  `json:"id"`
	Status string  `json:"status"`
	Owner  string  `json:"owner"`
	Title  string  `json:"title"`
	Gate   *string `json:"gate"`
	Line   int     `json:"line"`
}

type trichDevDigestRows struct {
	Ready    []trichDevDigestRow `json:"ready"`
	Active   []trichDevDigestRow `json:"active"`
	Blocked  []trichDevDigestRow `json:"blocked"`
	Proposed []trichDevDigestRow `json:"proposed"`
	Done     []trichDevDigestRow `json:"done"`
	Cut      []trichDevDigestRow `json:"cut"`
}

type trichDevDigestMilestone struct {
	ID               *string `json:"id"`
	Label            string  `json:"label"`
	Goal             *string `json:"goal"`
	Gate             *string `json:"gate"`
	DeclaredInStatus bool    `json:"declaredInStatus"`
}

type trichDevDigestScenarios struct {
	AvailableScripts []string                 `json:"availableScripts"`
	ResultsAvailable bool                     `json:"resultsAvailable"`
	Passed           int                      `json:"passed"`
	Failed           int                      `json:"failed"`
	Other            int                      `json:"other"`
	Results          []trichDevScenarioRecord `json:"results"`
	ResultFiles      []string                 `json:"resultFiles"`
}

type trichDevDigestBenchMetrics struct {
	Cold     *trichDevBenchRecord `json:"cold"`
	Warm     *trichDevBenchRecord `json:"warm"`
	Restore  *trichDevBenchRecord `json:"restore"`
	Rebuild  *trichDevBenchRecord `json:"rebuild"`
	HostLoad *trichDevBenchRecord `json:"hostLoad"`
}

type trichDevDigestBenchmarks struct {
	Metrics trichDevDigestBenchMetrics `json:"metrics"`
	Files   []string                   `json:"files"`
}

type trichDevDigestCheck struct {
	OK       bool            `json:"ok"`
	Errors   []trichDevIssue `json:"errors"`
	Warnings []trichDevIssue `json:"warnings"`
}

type trichDevDigest struct {
	Schema           string                   `json:"schema"`
	Root             string                   `json:"root"`
	Updated          *string                  `json:"updated"`
	CurrentMilestone trichDevDigestMilestone  `json:"currentMilestone"`
	Counts           trichDevDigestCounts     `json:"counts"`
	Rows             trichDevDigestRows       `json:"rows"`
	Scenarios        trichDevDigestScenarios  `json:"scenarios"`
	Benchmarks       trichDevDigestBenchmarks `json:"benchmarks"`
	Decisions        []string                 `json:"decisions"`
	StatusBlocked    []string                 `json:"statusBlocked"`
	Check            trichDevDigestCheck      `json:"check"`
}

func trichDevDeriveCurrentMilestone(ledger *trichDevLedgerState) *string {
	if len(ledger.Milestones) == 0 {
		return nil
	}
	for _, id := range ledger.MilestoneOrder {
		hasOpen := false
		for _, row := range ledger.TaskRows {
			if !strings.HasPrefix(row.ID, id+"-") {
				continue
			}
			if row.Status != "done" && row.Status != "cut" {
				hasOpen = true
				break
			}
		}
		if hasOpen {
			v := id
			return &v
		}
	}
	if len(ledger.MilestoneOrder) == 0 {
		return nil
	}
	v := ledger.MilestoneOrder[len(ledger.MilestoneOrder)-1]
	return &v
}

func buildTrichDevDigest(st *trichDevState) *trichDevDigest {
	groupNames := []string{"ready", "active", "blocked", "proposed", "done", "cut"}
	rowMap := map[string][]trichDevDigestRow{}
	for _, name := range groupNames {
		rowMap[name] = []trichDevDigestRow{}
	}
	for _, row := range st.Ledger.TaskRows {
		if row.Status != "" {
			if _, ok := rowMap[row.Status]; ok {
				var gate *string
				if row.Gate != "" {
					g := row.Gate
					gate = &g
				}
				rowMap[row.Status] = append(rowMap[row.Status], trichDevDigestRow{
					ID: row.ID, Status: row.Status, Owner: row.Owner, Title: row.Title,
					Gate: gate, Line: row.Line,
				})
			}
		}
	}
	counts := trichDevDigestCounts{
		Ready:    len(rowMap["ready"]),
		Active:   len(rowMap["active"]),
		Blocked:  len(rowMap["blocked"]),
		Proposed: len(rowMap["proposed"]),
		Done:     len(rowMap["done"]),
		Cut:      len(rowMap["cut"]),
	}
	milestoneID := st.Status.MilestoneID
	if milestoneID == nil {
		milestoneID = trichDevDeriveCurrentMilestone(&st.Ledger)
	}
	var milestoneRow *trichDevMilestone
	if milestoneID != nil {
		milestoneRow = st.Ledger.Milestones[*milestoneID]
	}
	label := ""
	if st.Status.MilestoneText != nil {
		label = *st.Status.MilestoneText
	}
	if label == "" && milestoneRow != nil {
		nameOrGoal := milestoneRow.Name
		if nameOrGoal == "" {
			nameOrGoal = milestoneRow.Goal
		}
		label = milestoneRow.ID + " — " + nameOrGoal
	}
	if label == "" {
		label = "not stated"
	}
	var goal, gate *string
	if milestoneRow != nil {
		g := milestoneRow.Goal
		goal = &g
		gt := milestoneRow.Gate
		gate = &gt
	}
	metrics := trichDevDigestBenchMetrics{
		Cold:     st.Bench.Records["cold"],
		Warm:     st.Bench.Records["warm"],
		Restore:  st.Bench.Records["restore"],
		Rebuild:  st.Bench.Records["rebuild"],
		HostLoad: st.Bench.Records["hostLoad"],
	}
	results := st.Scenarios.Results
	if results == nil {
		results = []trichDevScenarioRecord{}
	}
	scripts := st.Scenarios.Scripts
	if scripts == nil {
		scripts = []string{}
	}
	resultFiles := st.Scenarios.ResultFiles
	if resultFiles == nil {
		resultFiles = []string{}
	}
	decisions := st.Status.Decisions
	if decisions == nil {
		decisions = []string{}
	}
	blocked := st.Status.Blocked
	if blocked == nil {
		blocked = []string{}
	}
	errors := st.Errors
	if errors == nil {
		errors = []trichDevIssue{}
	}
	warnings := st.Warnings
	if warnings == nil {
		warnings = []trichDevIssue{}
	}
	files := st.Bench.Files
	if files == nil {
		files = []string{}
	}
	return &trichDevDigest{
		Schema:  trichDevStatusSchema,
		Root:    st.Root,
		Updated: st.Status.Updated,
		CurrentMilestone: trichDevDigestMilestone{
			ID: milestoneID, Label: label, Goal: goal, Gate: gate,
			DeclaredInStatus: st.Status.MilestoneText != nil,
		},
		Counts: counts,
		Rows: trichDevDigestRows{
			Ready: rowMap["ready"], Active: rowMap["active"], Blocked: rowMap["blocked"],
			Proposed: rowMap["proposed"], Done: rowMap["done"], Cut: rowMap["cut"],
		},
		Scenarios: trichDevDigestScenarios{
			AvailableScripts: scripts,
			ResultsAvailable: len(results) > 0,
			Passed:           st.Scenarios.Passed,
			Failed:           st.Scenarios.Failed,
			Other:            st.Scenarios.Other,
			Results:          results,
			ResultFiles:      resultFiles,
		},
		Benchmarks:    trichDevDigestBenchmarks{Metrics: metrics, Files: files},
		Decisions:     decisions,
		StatusBlocked: blocked,
		Check: trichDevDigestCheck{
			OK: len(errors) == 0, Errors: errors, Warnings: warnings,
		},
	}
}

func renderTrichDevHuman(d *trichDevDigest) string {
	lines := []string{}
	add := func(s string) { lines = append(lines, s) }
	add("Trich — status")
	add("====================")
	if d.Updated != nil && *d.Updated != "" {
		add("Updated: " + *d.Updated)
	}
	add("Current milestone: " + d.CurrentMilestone.Label)
	if d.CurrentMilestone.Gate != nil && *d.CurrentMilestone.Gate != "" {
		add("  Gate: " + *d.CurrentMilestone.Gate)
	}
	add("")
	add(fmt.Sprintf("Tasks: %d ready, %d active, %d blocked",
		d.Counts.Ready, d.Counts.Active, d.Counts.Blocked))
	add("Ready:")
	if len(d.Rows.Ready) == 0 {
		add("  (none)")
	} else {
		for _, row := range d.Rows.Ready {
			add("  - " + row.ID + " (owner: " + row.Owner + "): " + row.Title)
		}
	}
	add("Active:")
	if len(d.Rows.Active) == 0 {
		add("  (none)")
	} else {
		for _, row := range d.Rows.Active {
			add("  - " + row.ID + " (owner: " + row.Owner + "): " + row.Title)
		}
	}
	add("Blocked:")
	if len(d.Rows.Blocked) == 0 {
		add("  (none)")
	} else {
		for _, row := range d.Rows.Blocked {
			add("  - " + row.ID + " (owner: " + row.Owner + "): " + row.Title)
			if row.Gate != nil && *row.Gate != "" {
				add("      gate: " + *row.Gate)
			}
		}
	}
	if len(d.StatusBlocked) > 0 &&
		!(len(d.StatusBlocked) == 1 && trichDevNoneBlockedRe.MatchString(d.StatusBlocked[0])) {
		add("  STATUS.md notes:")
		for _, item := range d.StatusBlocked {
			add("    " + item)
		}
	}
	add(fmt.Sprintf("Other: %d proposed, %d done, %d cut",
		d.Counts.Proposed, d.Counts.Done, d.Counts.Cut))
	add("")
	sc := d.Scenarios
	if sc.ResultsAvailable {
		otherPart := ""
		if sc.Other > 0 {
			otherPart = fmt.Sprintf(", %d pending/other", sc.Other)
		}
		add(fmt.Sprintf("Scenarios: %d passed, %d failed%s (%d script(s) available)",
			sc.Passed, sc.Failed, otherPart, len(sc.AvailableScripts)))
		for _, result := range sc.Results {
			if result.Status == "fail" {
				reason := ""
				if result.Reason != nil && *result.Reason != "" {
					reason = ": " + *result.Reason
				}
				add("  FAIL " + result.Name + reason + " [" + result.Source + "]")
			} else if result.Status != "pass" {
				add("  " + strings.ToUpper(result.Status) + " " + result.Name + " [" + result.Source + "]")
			}
		}
	} else {
		scriptsPart := ""
		if len(sc.AvailableScripts) > 0 {
			scriptsPart = ": " + strings.Join(sc.AvailableScripts, ", ")
		}
		add(fmt.Sprintf("Scenarios: 0 passed, 0 failed (no results recorded; %d script(s) available%s)",
			len(sc.AvailableScripts), scriptsPart))
	}
	add("")
	add("Benchmarks:")
	benchItems := []struct {
		key   string
		label string
		rec   *trichDevBenchRecord
	}{
		{"cold", "cold", d.Benchmarks.Metrics.Cold},
		{"warm", "warm", d.Benchmarks.Metrics.Warm},
		{"restore", "restore", d.Benchmarks.Metrics.Restore},
		{"rebuild", "rebuild/test", d.Benchmarks.Metrics.Rebuild},
		{"hostLoad", "host load", d.Benchmarks.Metrics.HostLoad},
	}
	for _, item := range benchItems {
		if item.key == "hostLoad" && item.rec == nil {
			continue
		}
		if item.rec != nil {
			add("  " + item.label + ": " + trichDevFormatMeasurement(item.rec))
		} else {
			add("  " + item.label + ": not measured")
		}
	}
	add("")
	add("Owner decisions:")
	if len(d.Decisions) == 0 {
		add("  None recorded in STATUS.md.")
	} else {
		for _, item := range d.Decisions {
			if trichDevDecisionItemRe.MatchString(item) {
				add("  " + item)
			} else {
				add("  - " + item)
			}
		}
	}
	add("")
	if len(d.Check.Errors) == 0 && len(d.Check.Warnings) == 0 {
		add("Checks: ok")
	} else {
		for _, err := range d.Check.Errors {
			add("ERROR " + trichDevFormatIssue(err))
		}
		for _, warn := range d.Check.Warnings {
			add("WARN " + trichDevFormatIssue(warn))
		}
		add(fmt.Sprintf("Checks: %d error(s), %d warning(s)",
			len(d.Check.Errors), len(d.Check.Warnings)))
	}
	return strings.Join(lines, "\n") + "\n"
}

func renderTrichDevCheck(st *trichDevState, asJSON bool) string {
	if asJSON {
		d := buildTrichDevDigest(st)
		return trichDevJSONString(d)
	}
	lines := []string{}
	for _, err := range st.Errors {
		lines = append(lines, "ERROR "+trichDevFormatIssue(err))
	}
	for _, warn := range st.Warnings {
		lines = append(lines, "WARN "+trichDevFormatIssue(warn))
	}
	if len(st.Errors) == 0 {
		lines = append(lines, fmt.Sprintf("check: ok (%d warning(s))", len(st.Warnings)))
	} else {
		lines = append(lines, fmt.Sprintf("check: failed (%d error(s), %d warning(s))",
			len(st.Errors), len(st.Warnings)))
	}
	return strings.Join(lines, "\n") + "\n"
}

func trichDevJSONString(v any) string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return buf.String()
}

func trichDevEnvMap(environ []string) map[string]string {
	env := map[string]string{}
	for _, entry := range environ {
		if i := strings.IndexByte(entry, '='); i >= 0 {
			env[entry[:i]] = entry[i+1:]
		}
	}
	return env
}

func trichDevResolvePath(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, p))
}

func trichDevDefaultRoot(env map[string]string) string {
	if v := env["TRICH_DEV_DEFAULT_ROOT"]; v != "" {
		if filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
		if cwd, err := os.Getwd(); err == nil {
			return filepath.Clean(filepath.Join(cwd, v))
		}
		return filepath.Clean(v)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if filepath.Base(dir) == ".build" {
			parent := filepath.Dir(dir)
			if filepath.Base(parent) == "logic-go" {
				return filepath.Dir(parent)
			}
		}
		if filepath.Base(dir) == "bin" {
			return filepath.Dir(dir)
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}

// TrichDevMain is the Go entry point for bin/trich-dev status/watch.
func TrichDevMain(argv []string, environ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	_ = stdin
	env := trichDevEnvMap(environ)
	args := []string{}
	if len(argv) > 1 {
		args = argv[1:]
	}
	opts, err := trichDevParseArgs(args, env)
	if err != nil {
		fmt.Fprintf(stderr, "trich-dev: %s\n\n%s\n", err.Error(), trichDevUsage())
		return 2
	}
	if opts.help {
		fmt.Fprintln(stdout, trichDevUsage())
		return 0
	}
	if opts.command != "status" && opts.command != "watch" {
		fmt.Fprintf(stderr, "trich-dev: unknown command: %s\n\n%s\n", opts.command, trichDevUsage())
		return 2
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	root := trichDevDefaultRoot(env)
	if opts.root != nil {
		root = trichDevResolvePath(cwd, *opts.root)
	} else {
		root = filepath.Clean(root)
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		fmt.Fprintf(stderr, "trich-dev: trich root not found: %s\n", root)
		return 2
	}
	if opts.command == "watch" {
		result, err := runTrichDevWatch(opts, root, env, cwd)
		if err != nil {
			fmt.Fprintf(stderr, "trich-dev: watch: %s\n", err.Error())
			return 2
		}
		if opts.json {
			fmt.Fprint(stdout, trichDevJSONString(result))
		} else {
			fmt.Fprint(stdout, renderTrichDevWatchHuman(result))
		}
		return 0
	}
	st := trichDevMakeState(root)
	parseTrichDevLedger(st)
	parseTrichDevStatusDoc(st)
	parseTrichDevBench(st)
	parseTrichDevScenarios(st)
	if opts.check {
		fmt.Fprint(stdout, renderTrichDevCheck(st, opts.json))
		if len(st.Errors) > 0 {
			return 1
		}
		return 0
	}
	d := buildTrichDevDigest(st)
	if opts.json {
		fmt.Fprint(stdout, trichDevJSONString(d))
	} else {
		fmt.Fprint(stdout, renderTrichDevHuman(d))
	}
	if len(st.Errors) > 0 {
		return 1
	}
	return 0
}
