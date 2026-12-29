package logic

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Bounded async VC/Git read service (todo 039)                               */

const (
	vcDefaultTimeoutMs       = 5000
	vcMaxTimeoutMs           = 30000
	vcMaxOutputBytes         = 256 << 10
	vcMaxRawBytes            = 2 << 20
	vcMaxStderrBytes         = 4096
	vcMaxDiffLines           = 4000
	vcMaxDiffLineBytes       = 512
	vcMaxHunks               = 512
	vcMaxDiffFileBytes       = 2 << 20
	vcMaxTreeOutputBytes     = 2 << 20
	vcTreeMarkerReserveLines = 2
	vcTreeMarkerReserveBytes = 256
	vcMaxUntrackedBytes      = 1 << 20
	vcMaxApplyBytes          = 256 << 10
	vcMaxStatusFiles         = 512
	vcMaxStatusBytes         = 512 << 10
	vcMaxPathBytes           = 1024
	vcMaxRefBytes            = 128
	vcMaxCommits             = 500
	vcMaxCommitBytes         = 256 << 10
	vcMaxLogLines            = 4000
	vcMaxLogLineBytes        = 512
	vcMaxCommitBodyLines     = 32
	vcMaxCommitBodyLineBytes = 200
	vcMaxSearchBytes         = 128
	vcMaxRangeBytes          = 128
	vcMaxRunning             = 4

	vcLogFormatFull    = "full"
	vcLogFormatOneLine = "one-line"

	vcStatusOK             = "ok"
	vcStatusTimedOut       = "timed_out"
	vcStatusCancelled      = "cancelled"
	vcStatusNoHead         = "no_head"
	vcStatusBinary         = "binary"
	vcStatusLarge          = "large"
	vcStatusAlreadyApplied = "already_applied"

	vcModeHead     = "head"
	vcModeUnstaged = "unstaged"
	vcModeStaged   = "staged"

	vcScopeFile     = "file"
	vcScopeWorktree = "worktree"
	vcScopeBranch   = "branch"
	vcScopeCommit   = "commit"
)

type vcHunk struct {
	Index        int    `json:"index"`
	Path         string `json:"path,omitempty"`
	OldStart     int    `json:"old_start"`
	OldLines     int    `json:"old_lines"`
	NewStart     int    `json:"new_start"`
	NewLines     int    `json:"new_lines"`
	Header       string `json:"header"`
	Line         int    `json:"line"`
	OpenLine     int    `json:"open_line"`
	OriginalLine int    `json:"original_line"`
	Action       string `json:"action"`
}

type vcFile struct {
	Path           string `json:"path"`
	OrigPath       string `json:"orig_path,omitempty"`
	IndexStatus    string `json:"index_status"`
	WorktreeStatus string `json:"worktree_status"`
	State          string `json:"state"`
	Staged         bool   `json:"staged"`
	Unstaged       bool   `json:"unstaged"`
	Untracked      bool   `json:"untracked"`
	Conflicted     bool   `json:"conflicted"`
	Deleted        bool   `json:"deleted,omitempty"`
	Renamed        bool   `json:"renamed,omitempty"`
	Hunks          int    `json:"hunks,omitempty"`
	Binary         bool   `json:"binary,omitempty"`
	Large          bool   `json:"large,omitempty"`
}

type vcCommit struct {
	Hash          string   `json:"hash"`
	FullHash      string   `json:"full_hash"`
	Author        string   `json:"author"`
	Date          string   `json:"date"`
	Subject       string   `json:"subject"`
	Refs          string   `json:"refs,omitempty"`
	BodyLines     []string `json:"body_lines,omitempty"`
	BodyTruncated bool     `json:"body_truncated,omitempty"`
}

type vcLogLine struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Commit int    `json:"commit"`
}

type vcResult struct {
	Action           string
	Status           string
	Path             string
	Mode             string
	Scope            string
	Commit           string
	CommitShort      string
	Base             string
	Format           string
	SearchApplied    bool
	Range            string
	Repository       bool
	Root             string
	Branch           string
	Head             string
	Upstream         string
	Remote           string
	Detached         bool
	NoHead           bool
	Dirty            bool
	Binary           bool
	Large            bool
	Empty            bool
	Applied          bool
	Reverse          bool
	Truncated        bool
	TimedOut         bool
	Cancelled        bool
	TimeoutMs        int
	OutputBytes      int
	LineCount        int
	HunkCount        int
	FileCount        int
	CommitCount      int
	StagedCount      int
	UnstagedCount    int
	Untracked        int
	UntrackedSkipped int
	Conflicted       int
	Limit            int
	Lines            []string
	LineKinds        []string
	LogLines         []vcLogLine
	LogLineCount     int
	Hunks            []vcHunk
	Files            []vcFile
	Commits          []vcCommit
	WebRows          []vcWebRow `json:"web_rows,omitempty"`
	RowCount         int        `json:"row_count,omitempty"`
}

type vcJob struct {
	id              string
	client          *clientState
	reqID           any
	reqKey          string
	audit           *auditMeta
	cancel          chan struct{}
	cancelRequested bool
}

type vcEvent struct {
	vcID    string
	job     *vcJob
	outcome vcOutcome
}

type vcOutcome struct {
	result  vcResult
	code    string
	message string
	extra   map[string]any
	stopped bool
}

type vcCmdResult struct {
	stdout    string
	stderr    string
	exitCode  int
	truncated bool
	status    string
}

type vcBoundedBuffer struct {
	mu        sync.Mutex
	limit     int
	buf       bytes.Buffer
	truncated bool
}

func (b *vcBoundedBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() < b.limit {
		room := b.limit - b.buf.Len()
		if len(p) <= room {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:room])
			b.truncated = true
		}
	} else {
		b.truncated = true
	}
	return len(p), nil
}

func (b *vcBoundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *vcBoundedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

func vcEnv() []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+8)
	for _, item := range base {
		name := item
		if i := strings.IndexByte(item, '='); i >= 0 {
			name = item[:i]
		}
		up := strings.ToUpper(name)
		if strings.HasPrefix(up, "GIT_") ||
			strings.HasPrefix(up, "SSH_") ||
			strings.Contains(up, "TOKEN") ||
			strings.Contains(up, "SECRET") ||
			strings.Contains(up, "PASSWORD") ||
			strings.Contains(up, "PASSWD") ||
			strings.Contains(up, "CREDENTIAL") ||
			strings.Contains(up, "ASKPASS") ||
			up == "BROWSER" || up == "PAGER" || up == "EDITOR" ||
			up == "VISUAL" || up == "TERMINAL" {
			continue
		}
		out = append(out, item)
	}
	out = append(out,
		"LC_ALL=C",
		"LANG=C",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_PAGER=cat",
	)
	return out
}

func vcGitArgs(args ...string) []string {
	base := []string{
		"--no-pager",
		"--no-optional-locks",
		"-c", "color.ui=false",
		"-c", "core.pager=cat",
		"-c", "core.quotepath=false",
		"-c", "core.fsmonitor=false",
		"-c", "diff.noprefix=false",
		"-c", "diff.mnemonicPrefix=false",
	}
	return append(base, args...)
}

func killVCProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}

func runVCGit(cwd string, args []string, timeout time.Duration, cancelCh, stopCh <-chan struct{}) vcCmdResult {
	return runVCGitInput(cwd, args, timeout, cancelCh, stopCh, "")
}

func runVCGitInput(cwd string, args []string, timeout time.Duration, cancelCh, stopCh <-chan struct{}, stdin string) vcCmdResult {
	if timeout <= 0 {
		return vcCmdResult{exitCode: -1, status: vcStatusTimedOut}
	}
	if _, err := exec.LookPath("git"); err != nil {
		return vcCmdResult{exitCode: -1, status: "unavailable"}
	}
	outBuf := &vcBoundedBuffer{limit: vcMaxRawBytes}
	errBuf := &vcBoundedBuffer{limit: vcMaxStderrBytes}
	cmd := exec.Command("git", vcGitArgs(args...)...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = vcEnv()
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return vcCmdResult{exitCode: -1, status: "unavailable"}
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	status := vcStatusOK
	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-timer.C:
		status = vcStatusTimedOut
		killVCProcessGroup(cmd)
		waitErr = <-waitCh
	case <-cancelCh:
		status = vcStatusCancelled
		killVCProcessGroup(cmd)
		waitErr = <-waitCh
	case <-stopCh:
		status = "stopped"
		killVCProcessGroup(cmd)
		waitErr = <-waitCh
	}
	code := -1
	if cmd.ProcessState != nil {
		if c := cmd.ProcessState.ExitCode(); c >= 0 {
			code = c
		}
	}
	_ = waitErr
	return vcCmdResult{
		stdout:    outBuf.String(),
		stderr:    errBuf.String(),
		exitCode:  code,
		truncated: outBuf.Truncated(),
		status:    status,
	}
}

type vcDeadline struct {
	deadline time.Time
	cancel   <-chan struct{}
	stop     <-chan struct{}
}

func newVCDeadline(timeoutMs int, cancel, stop <-chan struct{}) *vcDeadline {
	return &vcDeadline{
		deadline: time.Now().Add(time.Duration(timeoutMs) * time.Millisecond),
		cancel:   cancel,
		stop:     stop,
	}
}

func (d *vcDeadline) remaining() time.Duration {
	if d == nil {
		return time.Duration(vcDefaultTimeoutMs) * time.Millisecond
	}
	return time.Until(d.deadline)
}

func (d *vcDeadline) git(cwd string, args ...string) vcCmdResult {
	return runVCGit(cwd, args, d.remaining(), d.cancel, d.stop)
}

func (d *vcDeadline) gitInput(cwd, stdin string, args ...string) vcCmdResult {
	return runVCGitInput(cwd, args, d.remaining(), d.cancel, d.stop, stdin)
}

func vcResultForGitStatus(res vcResult, status string) vcOutcome {
	switch status {
	case vcStatusTimedOut:
		res.Status = vcStatusTimedOut
		res.TimedOut = true
		return vcOutcome{result: res}
	case vcStatusCancelled:
		res.Status = vcStatusCancelled
		res.Cancelled = true
		return vcOutcome{result: res}
	case "stopped":
		return vcOutcome{stopped: true}
	case "unavailable":
		return vcOutcome{code: "git_unavailable", message: "git is not available"}
	}
	return vcOutcome{}
}

func vcSanitizeText(raw string, max int) string {
	s := strings.ToValidUTF8(raw, "\uFFFD")
	var b strings.Builder
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteRune(' ')
			continue
		}
		if r < 0x20 || r == 0x7f {
			b.WriteRune('?')
			continue
		}
		b.WriteRune(r)
		if b.Len() >= max {
			break
		}
	}
	out := b.String()
	if len(out) > max {
		out = truncManUTF8(out, max)
	}
	return out
}

func vcSafeRef(raw string, max int) string {
	s := strings.ToValidUTF8(raw, "\uFFFD")
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' ||
			r == '/' {
			b.WriteRune(r)
		} else if r != '\r' && r != '\n' {
			b.WriteRune('?')
		}
		if b.Len() >= max {
			break
		}
	}
	out := b.String()
	out = strings.Trim(out, "/")
	if len(out) > max {
		out = truncManUTF8(out, max)
	}
	return out
}

func vcSafePath(raw string) string {
	s := strings.ToValidUTF8(raw, "\uFFFD")
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			b.WriteRune('?')
			continue
		}
		b.WriteRune(r)
		if b.Len() >= vcMaxPathBytes {
			break
		}
	}
	out := b.String()
	if len(out) > vcMaxPathBytes {
		out = truncManUTF8(out, vcMaxPathBytes-3) + "..."
	}
	return out
}

func vcTargetFromPath(workRoot, raw string, given bool) (targetAbs, dir string, isDir bool) {
	if !given {
		dir = resolveWorkPath(workRoot, ".")
		return "", dir, false
	}
	targetAbs = resolveWorkPath(workRoot, raw)
	if fi, err := os.Stat(targetAbs); err == nil {
		if fi.IsDir() {
			return targetAbs, targetAbs, true
		}
		return targetAbs, filepath.Dir(targetAbs), false
	}
	dir = filepath.Dir(targetAbs)
	for i := 0; i < 128; i++ {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return targetAbs, dir, false
}

func vcDiscover(rootDir string, d *vcDeadline, action string, timeoutMs int) (root string, outcome vcOutcome, failed bool) {
	rr := d.git(rootDir, "rev-parse", "--show-toplevel")
	if rr.status != vcStatusOK {
		out := vcResultForGitStatus(vcResult{Action: action, TimeoutMs: timeoutMs}, rr.status)
		if out.code != "" || out.stopped || out.result.Status != "" {
			return "", out, true
		}
	}
	if rr.exitCode != 0 {
		return "", vcOutcome{
			code:    "not_repository",
			message: "not a git repository",
			extra:   map[string]any{"no_mutation": true, "repository": false},
		}, true
	}
	root = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(rr.stdout, "\n"), "\r"))
	if root == "" {
		return "", vcOutcome{
			code:    "not_repository",
			message: "not a git repository",
			extra:   map[string]any{"no_mutation": true, "repository": false},
		}, true
	}
	return root, vcOutcome{}, false
}

func vcLoadBasics(root string, res *vcResult, d *vcDeadline) (vcOutcome, bool) {
	head := d.git(root, "rev-parse", "--verify", "HEAD")
	if out := vcResultForGitStatus(*res, head.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out, true
	}
	if head.exitCode == 0 {
		full := strings.TrimSpace(strings.TrimSuffix(head.stdout, "\n"))
		if len(full) > 12 {
			full = full[:12]
		}
		res.Head = vcSafeRef(full, vcMaxRefBytes)
	} else {
		res.NoHead = true
	}
	br := d.git(root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if out := vcResultForGitStatus(*res, br.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out, true
	}
	if br.exitCode == 0 {
		res.Branch = vcSafeRef(strings.TrimSpace(strings.TrimSuffix(br.stdout, "\n")), vcMaxRefBytes)
	} else if !res.NoHead {
		res.Detached = true
	}
	up := d.git(root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if out := vcResultForGitStatus(*res, up.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out, true
	}
	if up.exitCode == 0 {
		res.Upstream = vcSafeRef(strings.TrimSpace(strings.TrimSuffix(up.stdout, "\n")), vcMaxRefBytes)
	}
	rem := d.git(root, "remote")
	if out := vcResultForGitStatus(*res, rem.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out, true
	}
	if rem.exitCode == 0 {
		for _, line := range strings.Split(rem.stdout, "\n") {
			name := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if name == "" {
				continue
			}
			safe := vcSafeRef(name, 64)
			if safe == "" || strings.ContainsAny(safe, ":/@") {
				continue
			}
			res.Remote = safe
			break
		}
	}
	return vcOutcome{}, false
}

type vcStatusCounts struct {
	staged     int
	unstaged   int
	untracked  int
	conflicted int
	total      int
}

func vcParseStatus(raw string, truncated bool, collect bool) ([]vcFile, vcStatusCounts, bool) {
	var counts vcStatusCounts
	files := make([]vcFile, 0, 16)
	if len(raw) > vcMaxStatusBytes {
		raw = raw[:vcMaxStatusBytes]
		truncated = true
	}
	toks := strings.Split(raw, "\x00")
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if len(t) < 3 {
			continue
		}
		xy := t[:2]
		pathRaw := t[3:]
		origRaw := ""
		if len(xy) == 2 && (xy[0] == 'R' || xy[0] == 'C' || xy[1] == 'R' || xy[1] == 'C') {
			if i+1 < len(toks) {
				i++
				origRaw = toks[i]
			}
		}
		x := xy[0]
		y := xy[1]
		conflict := (x == 'U' || y == 'U' || xy == "AA" || xy == "DD")
		untracked := x == '?' && y == '?'
		staged := !conflict && !untracked && x != ' ' && x != '?'
		unstaged := !conflict && !untracked && y != ' ' && y != '?'
		state := "modified"
		if conflict {
			counts.conflicted++
			state = "conflicted"
		} else if untracked {
			counts.untracked++
			state = "untracked"
		} else {
			if staged {
				counts.staged++
			}
			if unstaged {
				counts.unstaged++
			}
			if staged && unstaged {
				state = "staged+unstaged"
			} else if staged {
				state = "staged"
			} else if unstaged {
				state = "unstaged"
			}
		}
		if len(files) >= vcMaxStatusFiles {
			truncated = true
			break
		}
		counts.total++
		if collect {
			f := vcFile{
				Path:           vcSafePath(pathRaw),
				OrigPath:       vcSafePath(origRaw),
				IndexStatus:    string(x),
				WorktreeStatus: string(y),
				State:          state,
				Staged:         staged,
				Unstaged:       unstaged,
				Untracked:      untracked,
				Conflicted:     conflict,
				Deleted:        x == 'D' || y == 'D',
				Renamed:        x == 'R' || y == 'R' || x == 'C' || y == 'C',
			}
			files = append(files, f)
		}
	}
	return files, counts, truncated
}

func vcRunStatus(root string, res *vcResult, d *vcDeadline, collect bool) (vcOutcome, bool) {
	sr := d.git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if out := vcResultForGitStatus(*res, sr.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out, true
	}
	if sr.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "cannot read repository status", extra: map[string]any{"no_mutation": true}}, true
	}
	files, counts, trunc := vcParseStatus(sr.stdout, sr.truncated, collect)
	res.StagedCount = counts.staged
	res.UnstagedCount = counts.unstaged
	res.Untracked = counts.untracked
	res.Conflicted = counts.conflicted
	res.FileCount = counts.total
	res.Dirty = counts.staged > 0 || counts.unstaged > 0 || counts.untracked > 0 || counts.conflicted > 0
	if trunc {
		res.Truncated = true
	}
	if collect {
		res.Files = files
		if len(files) > 0 {
			res.FileCount = len(files)
		} else {
			res.FileCount = 0
		}
	}
	return vcOutcome{}, false
}

func vcTargetInRepo(root, targetAbs string) (rel string, ok bool) {
	if targetAbs == "" {
		return "", false
	}
	rr, err := filepath.Rel(root, targetAbs)
	if err != nil {
		return "", false
	}
	rr = filepath.ToSlash(rr)
	if rr == "." {
		return ".", true
	}
	if rr == ".." || strings.HasPrefix(rr, "../") {
		return "", false
	}
	return rr, true
}

func vcLooksBinary(full, rel string) bool {
	if binaryFileExt(rel) {
		return true
	}
	fi, err := os.Stat(full)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > vcMaxDiffFileBytes {
		return false
	}
	f, err := os.Open(full)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8192)
	n, _ := f.Read(buf)
	if n <= 0 {
		return false
	}
	if bytes.IndexByte(buf[:n], 0) >= 0 {
		return true
	}
	if !utf8.Valid(buf[:n]) {
		return true
	}
	return false
}

var vcHunkRe = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`)

func vcLineKind(line string, inHunk bool) string {
	if inHunk {
		switch {
		case strings.HasPrefix(line, "@@"):
			return "hunk"
		case strings.HasPrefix(line, "\\"):
			return "meta"
		case strings.HasPrefix(line, "+"):
			return "add"
		case strings.HasPrefix(line, "-"):
			return "del"
		case strings.HasPrefix(line, " "):
			return "context"
		case line == "":
			return "context"
		default:
			return "meta"
		}
	}
	switch {
	case strings.HasPrefix(line, "@@"):
		return "hunk"
	case strings.HasPrefix(line, "diff --git "):
		return "header"
	case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
		return "file"
	case strings.HasPrefix(line, "+"):
		return "add"
	case strings.HasPrefix(line, "-"):
		return "del"
	case strings.HasPrefix(line, "\\"):
		return "meta"
	case strings.HasPrefix(line, " "):
		return "context"
	case line == "":
		return "context"
	default:
		return "meta"
	}
}

func vcSanitizeDiffLine(rawLine string) (string, bool) {
	rawLine = strings.TrimSuffix(rawLine, "\r")
	line := strings.ToValidUTF8(rawLine, "\uFFFD")
	var b strings.Builder
	for _, r := range line {
		if r == '\t' {
			b.WriteRune('\t')
		} else if r < 0x20 || r == 0x7f {
			b.WriteRune('?')
		} else {
			b.WriteRune(r)
		}
	}
	line = b.String()
	widthTrunc := false
	if len(line) > vcMaxDiffLineBytes {
		line = truncManUTF8(line, vcMaxDiffLineBytes-3) + "..."
		widthTrunc = true
	}
	return line, widthTrunc
}

func vcApplyDiffResult(res *vcResult, raw string, rawTruncated bool) {
	lines := make([]string, 0, 64)
	kinds := make([]string, 0, 64)
	hunks := make([]vcHunk, 0, 8)
	truncated := rawTruncated
	widthTrunc := false
	total := 0
	inHunk := false
	rawLines := strings.Split(raw, "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	for _, rawLine := range rawLines {
		line, lineWidthTrunc := vcSanitizeDiffLine(rawLine)
		if lineWidthTrunc {
			widthTrunc = true
		}
		if len(lines) >= vcMaxDiffLines {
			truncated = true
			break
		}
		sep := 0
		if len(lines) > 0 {
			sep = 1
		}
		if total+sep+len(line) > vcMaxOutputBytes {
			truncated = true
			break
		}
		kind := vcLineKind(line, inHunk)
		if kind == "hunk" {
			inHunk = true
		}
		if kind == "hunk" && len(hunks) < vcMaxHunks {
			if m := vcHunkRe.FindStringSubmatch(line); m != nil {
				oldStart, _ := strconv.Atoi(m[1])
				oldLines := 1
				if m[2] != "" {
					oldLines, _ = strconv.Atoi(m[2])
				}
				newStart, _ := strconv.Atoi(m[3])
				newLines := 1
				if m[4] != "" {
					newLines, _ = strconv.Atoi(m[4])
				}
				hl := len(lines)
				openLine := newStart
				if openLine < 1 {
					openLine = 1
				}
				hunks = append(hunks, vcHunk{
					Index:        len(hunks),
					OldStart:     oldStart,
					OldLines:     oldLines,
					NewStart:     newStart,
					NewLines:     newLines,
					Header:       line,
					Line:         hl,
					OpenLine:     openLine,
					OriginalLine: oldStart,
					Action:       "open-file",
				})
			}
		} else if kind == "hunk" {
			truncated = true
		}
		lines = append(lines, line)
		kinds = append(kinds, kind)
		total += sep + len(line)
	}
	if widthTrunc {
		truncated = true
	}
	if truncated {
		marker := "... (diff truncated)"
		mk := "truncated"
		if len(lines) >= vcMaxDiffLines || total+1+len(marker) > vcMaxOutputBytes {
			if len(lines) > 0 {
				total -= len(lines[len(lines)-1])
				lines[len(lines)-1] = marker
				kinds[len(lines)-1] = mk
				total += len(marker)
			}
		} else {
			lines = append(lines, marker)
			kinds = append(kinds, mk)
			total += len(marker)
			if len(lines) > 1 {
				total++
			}
		}
	}
	res.Lines = lines
	res.LineKinds = kinds
	res.Hunks = hunks
	res.LineCount = len(lines)
	res.HunkCount = len(hunks)
	res.Truncated = res.Truncated || truncated
	res.OutputBytes = len(strings.Join(lines, "\n"))
	if len(lines) == 0 && !res.Binary && !res.Large {
		res.Empty = true
	}
}

func vcDiffArgsFor(mode, rel string) []string {
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--unified=3"}
	switch mode {
	case vcModeStaged:
		args = append(args, "--cached")
	case vcModeUnstaged:
		// index vs worktree
	default:
		args = append(args, "HEAD")
	}
	args = append(args, "--")
	if rel != "" && rel != "." {
		args = append(args, rel)
	}
	return args
}

func vcRunInfo(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	timeoutMs int
}, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "info", Status: vcStatusOK, TimeoutMs: args.timeoutMs}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	targetAbs, dir, _ := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	if out, failed := vcRunStatus(root, &res, d, false); failed {
		return out
	}
	_ = targetAbs
	res.Status = vcStatusOK
	return vcOutcome{result: res}
}

func vcRunStatusAction(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	timeoutMs int
}, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "status", Status: vcStatusOK, TimeoutMs: args.timeoutMs,
		Files: []vcFile{}, Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{}, Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	_, dir, _ := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	if out, failed := vcRunStatus(root, &res, d, true); failed {
		return out
	}
	return vcOutcome{result: res}
}

var vcLogRangePartRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/~^-]{0,63}$`)

func vcLogRangeOK(raw string) bool {
	var parts []string

	if raw == "" || len(raw) > vcMaxRangeBytes {
		return false
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	if strings.Contains(raw, "...") {
		p := strings.Split(raw, "...")
		if len(p) != 2 {
			return false
		}
		parts = p
	} else if strings.Contains(raw, "..") {
		p := strings.Split(raw, "..")
		if len(p) != 2 {
			return false
		}
		parts = p
	} else {
		parts = []string{raw}
	}
	for _, part := range parts {
		if part == "" || len(part) > 64 || !vcLogRangePartRe.MatchString(part) ||
			strings.Contains(part, "..") {
			return false
		}
	}
	return true
}

func vcNormalizeSearchTerm(raw string) (string, bool) {
	term := strings.Trim(raw, " \t\r\n")
	if term == "" || len(term) > vcMaxSearchBytes {
		return "", false
	}
	term = strings.ToValidUTF8(term, "\uFFFD")
	for _, r := range term {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	if len(term) > vcMaxSearchBytes {
		return "", false
	}
	return term, true
}

func vcSanitizeLogLineText(raw string, max int) string {
	s := vcSanitizeText(raw, max)
	if len(s) > max {
		s = truncManUTF8(s, max)
	}
	return s
}

type vcLogBuilder struct {
	lines     []vcLogLine
	texts     []string
	kinds     []string
	total     int
	truncated bool
}

func (b *vcLogBuilder) add(kind, text string, commit int) bool {
	if b == nil || b.truncated && kind != "truncated" {
		return false
	}
	if len(text) > vcMaxLogLineBytes {
		text = truncManUTF8(text, vcMaxLogLineBytes-3) + "..."
		b.truncated = true
	}
	sep := 0
	if len(b.lines) > 0 {
		sep = 1
	}
	if len(b.lines)+vcTreeMarkerReserveLines > vcMaxLogLines ||
		b.total+sep+len(text) > vcMaxCommitBytes-vcTreeMarkerReserveBytes {
		b.truncated = true
		return false
	}
	b.lines = append(b.lines, vcLogLine{Kind: kind, Text: text, Commit: commit})
	b.texts = append(b.texts, text)
	b.kinds = append(b.kinds, kind)
	b.total += sep + len(text)
	return true
}

func (b *vcLogBuilder) finish(res *vcResult) {
	if b == nil || res == nil {
		return
	}
	if b.truncated {
		marker := "... (log truncated)"
		if len(b.lines)+1 <= vcMaxLogLines &&
			b.total+1+len(marker) <= vcMaxCommitBytes {
			b.lines = append(b.lines, vcLogLine{Kind: "truncated", Text: marker,
				Commit: -1})
			b.texts = append(b.texts, marker)
			b.kinds = append(b.kinds, "truncated")
			b.total += len(marker)
		} else if len(b.lines) > 0 {
			b.lines[len(b.lines)-1] = vcLogLine{Kind: "truncated", Text: marker,
				Commit: -1}
			b.texts[len(b.texts)-1] = marker
			b.kinds[len(b.kinds)-1] = "truncated"
		}
	}
	res.LogLines = b.lines
	if res.LogLines == nil {
		res.LogLines = []vcLogLine{}
	}
	res.LogLineCount = len(res.LogLines)
	res.Lines = nonNilStrings(b.texts)
	res.LineKinds = nonNilStrings(b.kinds)
	res.LineCount = len(res.Lines)
	res.OutputBytes = b.total
	res.Truncated = res.Truncated || b.truncated
}

func vcRunLog(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	timeoutMs int
	limit     int
	format    string
	search    string
	rangeRef  string
}, cancel, stop <-chan struct{}) vcOutcome {
	format := args.format
	if format == "" {
		format = vcLogFormatFull
	}
	res := vcResult{Action: "log", Status: vcStatusOK, TimeoutMs: args.timeoutMs,
		Limit: args.limit, Format: format, SearchApplied: args.search != "",
		Range: args.rangeRef, Files: []vcFile{}, Lines: []string{},
		LineKinds: []string{}, LogLines: []vcLogLine{}, Hunks: []vcHunk{},
		Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	_, dir, _ := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	if res.NoHead {
		res.Status = vcStatusNoHead
		res.Empty = true
		return vcOutcome{result: res}
	}
	capLimit := args.limit
	if capLimit <= 0 {
		capLimit = vcMaxCommits
	}
	if capLimit > vcMaxCommits {
		capLimit = vcMaxCommits
	}
	fetchLimit := capLimit + 1
	logArgs := []string{"log", "-n", strconv.Itoa(fetchLimit)}
	if args.search != "" {
		logArgs = append(logArgs, "-S"+args.search)
	}
	if format == vcLogFormatOneLine {
		logArgs = append(logArgs,
			"--no-show-signature", "--date=short", "--no-decorate",
			"--pretty=format:%h%x1f%H%x1f%s%x1e")
	} else {
		logArgs = append(logArgs,
			"--no-show-signature", "--date=short", "--decorate=short",
			"--pretty=format:%h%x1f%H%x1f%an%x1f%ad%x1f%D%x1f%s%x1f%b%x1e")
	}
	if args.rangeRef != "" {
		logArgs = append(logArgs, args.rangeRef)
	}
	logArgs = append(logArgs, "--")
	lg := d.git(root, logArgs...)
	if out := vcResultForGitStatus(res, lg.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if lg.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "cannot read commit log",
			extra: map[string]any{"no_mutation": true}}
	}
	truncated := lg.truncated
	raw := lg.stdout
	if len(raw) > vcMaxCommitBytes {
		truncated = true
		raw = raw[:vcMaxCommitBytes]
		if idx := strings.LastIndexByte(raw, '\x1e'); idx >= 0 {
			raw = raw[:idx+1]
		} else {
			raw = ""
		}
	}
	candidates := make([]vcCommit, 0, 32)
	for _, rec := range strings.Split(raw, "\x1e") {
		rec = strings.Trim(rec, "\r\n")
		if rec == "" {
			continue
		}
		if len(candidates) >= capLimit || len(candidates) >= vcMaxCommits {
			truncated = true
			break
		}
		if format == vcLogFormatOneLine {
			parts := strings.SplitN(rec, "\x1f", 3)
			if len(parts) < 3 {
				continue
			}
			cm := vcCommit{
				Hash:     vcSafeRef(strings.TrimSpace(parts[0]), 64),
				FullHash: vcSafeRef(strings.TrimSpace(parts[1]), 64),
				Subject:  vcSanitizeText(strings.TrimSpace(parts[2]), 160),
			}
			if cm.Hash == "" {
				continue
			}
			candidates = append(candidates, cm)
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 7)
		if len(parts) < 7 {
			continue
		}
		cm := vcCommit{
			Hash:     vcSafeRef(strings.TrimSpace(parts[0]), 64),
			FullHash: vcSafeRef(strings.TrimSpace(parts[1]), 64),
			Author:   vcSanitizeText(strings.TrimSpace(parts[2]), 80),
			Date:     vcSanitizeText(strings.TrimSpace(parts[3]), 32),
			Refs:     vcSanitizeText(strings.TrimSpace(parts[4]), 160),
			Subject:  vcSanitizeText(strings.TrimSpace(parts[5]), 160),
		}
		if cm.Hash == "" {
			continue
		}
		bodyRaw := strings.Trim(parts[6], "\r\n")
		if bodyRaw != "" {
			rawLines := strings.Split(bodyRaw, "\n")
			for _, bl := range rawLines {
				bl = strings.TrimSuffix(bl, "\r")
				bl = strings.TrimSpace(bl)
				if bl == "" {
					continue
				}
				if len(cm.BodyLines) >= vcMaxCommitBodyLines {
					cm.BodyTruncated = true
					truncated = true
					break
				}
				line := vcSanitizeText(bl, vcMaxCommitBodyLineBytes)
				if line == "" {
					continue
				}
				cm.BodyLines = append(cm.BodyLines, line)
			}
		}
		candidates = append(candidates, cm)
	}
	b := &vcLogBuilder{}
	commits := make([]vcCommit, 0, len(candidates))
	for i := range candidates {
		cm := candidates[i]
		start := len(b.lines)
		ok := true
		if format == vcLogFormatOneLine {
			text := strings.TrimSpace(cm.Hash + " " + cm.Subject)
			ok = b.add("oneline", text, len(commits))
		} else {
			ok = b.add("commit-hash", "commit "+cm.Hash, len(commits))
			if ok && cm.Refs != "" {
				ok = b.add("refs", "Refs: "+cm.Refs, len(commits))
			}
			if ok {
				ok = b.add("author", "Author: "+cm.Author, len(commits))
			}
			if ok {
				ok = b.add("date", "Date: "+cm.Date, len(commits))
			}
			if ok {
				ok = b.add("blank", "", len(commits))
			}
			if ok {
				ok = b.add("subject", "    "+cm.Subject, len(commits))
			}
			for j := 0; ok && j < len(cm.BodyLines); j++ {
				ok = b.add("body", "    "+cm.BodyLines[j], len(commits))
			}
			if ok {
				ok = b.add("separator", "", len(commits))
			}
		}
		if !ok {
			b.lines = b.lines[:start]
			b.texts = b.texts[:start]
			b.kinds = b.kinds[:start]
			b.total = 0
			for _, t := range b.texts {
				b.total += len(t)
			}
			if len(b.texts) > 1 {
				b.total += len(b.texts) - 1
			}
			b.truncated = true
			break
		}
		commits = append(commits, cm)
	}
	if truncated {
		b.truncated = true
	}
	b.finish(&res)
	res.Commits = commits
	res.CommitCount = len(commits)
	res.Status = vcStatusOK
	res.Empty = len(commits) == 0
	res.Truncated = res.Truncated || truncated
	return vcOutcome{result: res}
}

func vcRunDiff(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	mode      string
	scope     string
	untracked bool
	timeoutMs int
}, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "diff", Status: vcStatusOK, Mode: args.mode,
		TimeoutMs: args.timeoutMs, Lines: []string{}, LineKinds: []string{},
		Hunks: []vcHunk{}, Files: []vcFile{}, Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	targetAbs, dir, targetIsDir := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	scope := args.scope
	if scope == "" {
		scope = vcScopeFile
	}
	if scope == vcScopeWorktree || scope == vcScopeBranch {
		return vcRunTreeDiff(root, &res, d, scope, args.untracked)
	}
	res.Scope = vcScopeFile
	// Resolve symlinked directories in the parent so a path attempt through a
	// symlink into the repository is compared with the physical repo root
	// (todo 075: symlink paths are attempted with normal OS semantics).
	resolvedTarget := targetAbs
	if targetAbs != "" {
		parent := filepath.Dir(targetAbs)
		if pr, err := filepath.EvalSymlinks(parent); err == nil {
			resolvedTarget = filepath.Join(pr, filepath.Base(targetAbs))
		}
	}
	rootReal := root
	if rr, err := filepath.EvalSymlinks(root); err == nil {
		rootReal = rr
	}
	rel, inRepo := vcTargetInRepo(rootReal, resolvedTarget)
	if args.pathGiven && targetAbs != "" && !inRepo {
		return vcOutcome{code: "outside_repository", message: "path is outside the repository",
			extra: map[string]any{"no_mutation": true, "repository": true}}
	}
	if !args.pathGiven || targetAbs == "" {
		rel = "."
	} else if !targetIsDir {
		res.Path = vcSafePath(args.rawPath)
	}
	if args.pathGiven && !targetIsDir && targetAbs != "" {
		if fi, err := os.Stat(targetAbs); err == nil && fi.Mode().IsRegular() {
			if fi.Size() > vcMaxDiffFileBytes {
				res.Large = true
				res.Truncated = true
				res.Status = vcStatusLarge
				res.Empty = false
				return vcOutcome{result: res}
			}
		}
		if vcLooksBinary(targetAbs, rel) {
			// Untracked/staged binary still report safely as binary; tracked
			// binary checked before invoking git so no raw payload is read.
			res.Binary = true
			res.Status = vcStatusBinary
			return vcOutcome{result: res}
		}
	}
	// Determine whether the single file target is untracked so head/unstaged
	// modes can show an added diff (git diff HEAD omits untracked files).
	untracked := false
	if args.pathGiven && !targetIsDir && rel != "" && rel != "." {
		ls := d.git(root, "ls-files", "--error-unmatch", "--", rel)
		if out := vcResultForGitStatus(res, ls.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		if ls.exitCode != 0 {
			untracked = true
		}
	}
	if untracked && args.mode == vcModeStaged {
		res.Empty = true
		return vcOutcome{result: res}
	}
	if untracked {
		if _, err := os.Stat(targetAbs); err != nil {
			res.Empty = true
			return vcOutcome{result: res}
		}
		dr := d.git(root, "diff", "--no-index", "--no-ext-diff", "--no-textconv",
			"--no-color", "--unified=3", "--", os.DevNull, rel)
		if out := vcResultForGitStatus(res, dr.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		if dr.exitCode != 0 && dr.exitCode != 1 {
			res.Empty = true
			return vcOutcome{result: res}
		}
		if strings.Contains(dr.stdout, "Binary files ") || strings.Contains(dr.stdout, "GIT binary patch") {
			res.Binary = true
			res.Status = vcStatusBinary
			return vcOutcome{result: res}
		}
		vcApplyDiffResult(&res, dr.stdout, dr.truncated)
		return vcOutcome{result: res}
	}
	dr := d.git(root, vcDiffArgsFor(args.mode, rel)...)
	if out := vcResultForGitStatus(res, dr.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if dr.exitCode != 0 {
		// An unborn HEAD (empty repository) has nothing to diff against for
		// head/staged modes; treat as a clean empty diff rather than failure.
		if res.NoHead && !args.pathGiven {
			res.Empty = true
			res.Status = vcStatusNoHead
			return vcOutcome{result: res}
		}
		return vcOutcome{code: "vc_failed", message: "cannot compute diff",
			extra: map[string]any{"no_mutation": true}}
	}
	if strings.Contains(dr.stdout, "Binary files ") || strings.Contains(dr.stdout, "GIT binary patch") {
		res.Binary = true
		res.Status = vcStatusBinary
		return vcOutcome{result: res}
	}
	vcApplyDiffResult(&res, dr.stdout, dr.truncated)
	return vcOutcome{result: res}
}

func vcDiffPathValue(raw string) string {
	v := strings.TrimSpace(raw)
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
		v = strings.ReplaceAll(v, "\\\"", "\"")
		v = strings.ReplaceAll(v, "\\\\", "\\")
	}
	if i := strings.IndexByte(v, '\t'); i >= 0 {
		v = v[:i]
	}
	if v == "/dev/null" {
		return ""
	}
	return v
}

func vcTreeBlockPath(lines []string) (path, orig string) {
	for _, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		if strings.HasPrefix(line, "+++ ") && path == "" {
			path = vcDiffPathValue(line[4:])
		} else if strings.HasPrefix(line, "--- ") && orig == "" {
			orig = vcDiffPathValue(line[4:])
		} else if strings.HasPrefix(line, "rename to ") {
			path = vcDiffPathValue(line[len("rename to "):])
		} else if strings.HasPrefix(line, "rename from ") {
			orig = vcDiffPathValue(line[len("rename from "):])
		}
	}
	if path == "" {
		path = orig
	}
	if path == "" && len(lines) > 0 {
		head := strings.TrimSpace(strings.TrimSuffix(lines[0], "\r"))
		if strings.HasPrefix(head, "diff --git ") {
			fields := strings.Fields(head)
			if len(fields) >= 4 {
				cand := vcDiffPathValue(fields[len(fields)-1])
				if cand != "" {
					path = cand
				}
			}
		}
	}
	if path != "" {
		path = vcSafePath(path)
	}
	if orig != "" {
		orig = vcSafePath(orig)
	}
	return path, orig
}

type vcTreeBuilder struct {
	lines        []string
	kinds        []string
	hunks        []vcHunk
	files        []vcFile
	fileIndex    map[string]int
	status       map[string]vcFile
	total        int
	truncated    bool
	stopped      bool
	defaultState string
}

func newVCTreeBuilder(preload []vcFile, defaultState string) *vcTreeBuilder {
	b := &vcTreeBuilder{
		lines:        make([]string, 0, 64),
		kinds:        make([]string, 0, 64),
		hunks:        make([]vcHunk, 0, 8),
		files:        make([]vcFile, 0, 8),
		fileIndex:    make(map[string]int),
		status:       make(map[string]vcFile),
		defaultState: defaultState,
	}
	for _, f := range preload {
		if f.Path == "" {
			continue
		}
		b.status[f.Path] = f
		if f.OrigPath != "" {
			b.status[f.OrigPath] = f
		}
	}
	return b
}

func (b *vcTreeBuilder) appendLine(kind, line string) bool {
	if b == nil || b.stopped {
		return false
	}
	sep := 0
	if len(b.lines) > 0 {
		sep = 1
	}
	if len(b.lines)+1 > vcMaxDiffLines ||
		b.total+sep+len(line) > vcMaxTreeOutputBytes {
		b.truncated = true
		b.stopped = true
		return false
	}
	b.lines = append(b.lines, line)
	b.kinds = append(b.kinds, kind)
	b.total += sep + len(line)
	return true
}

func (b *vcTreeBuilder) appendNote(raw string) {
	if b == nil || b.stopped {
		return
	}
	line, _ := vcSanitizeDiffLine(raw)
	b.appendLine("meta", line)
}

func (b *vcTreeBuilder) appendBlock(rawBlock []string) {
	if b == nil || b.stopped || len(rawBlock) == 0 {
		return
	}
	sanitized := make([]string, 0, len(rawBlock))
	kinds := make([]string, 0, len(rawBlock))
	localHunks := 0
	widthTrunc := false
	inHunk := false
	for _, raw := range rawBlock {
		line, wt := vcSanitizeDiffLine(raw)
		if wt {
			widthTrunc = true
		}
		kind := vcLineKind(line, inHunk)
		if kind == "hunk" {
			inHunk = true
			localHunks++
		}
		sanitized = append(sanitized, line)
		kinds = append(kinds, kind)
	}
	sep := 0
	if len(b.lines) > 0 {
		sep = 1
	}
	bytesNeeded := 0
	for i, line := range sanitized {
		if i > 0 {
			bytesNeeded++
		}
		bytesNeeded += len(line)
	}
	if len(b.lines)+len(sanitized) > vcMaxDiffLines ||
		len(b.hunks)+localHunks > vcMaxHunks ||
		b.total+sep+bytesNeeded > vcMaxTreeOutputBytes {
		b.truncated = true
		b.stopped = true
		return
	}
	path, orig := vcTreeBlockPath(rawBlock)
	binary := false
	for _, line := range sanitized {
		if strings.Contains(line, "Binary files ") ||
			strings.Contains(line, "GIT binary patch") {
			binary = true
		}
	}
	blockHunks := 0
	for i, line := range sanitized {
		kind := kinds[i]
		globalLine := len(b.lines)
		if kind == "hunk" && len(b.hunks) < vcMaxHunks {
			if m := vcHunkRe.FindStringSubmatch(line); m != nil {
				oldStart, _ := strconv.Atoi(m[1])
				oldLines := 1
				if m[2] != "" {
					oldLines, _ = strconv.Atoi(m[2])
				}
				newStart, _ := strconv.Atoi(m[3])
				newLines := 1
				if m[4] != "" {
					newLines, _ = strconv.Atoi(m[4])
				}
				openLine := newStart
				if openLine < 1 {
					openLine = 1
				}
				b.hunks = append(b.hunks, vcHunk{
					Index: len(b.hunks), Path: path,
					OldStart: oldStart, OldLines: oldLines,
					NewStart: newStart, NewLines: newLines,
					Header: line, Line: globalLine,
					OpenLine: openLine, OriginalLine: oldStart,
					Action: "open-file",
				})
				blockHunks++
			}
		}
		if b.appendLine(kind, line) == false {
			return
		}
	}
	if widthTrunc {
		b.truncated = true
	}
	if path != "" {
		idx, ok := b.fileIndex[path]
		if !ok && orig != "" {
			idx, ok = b.fileIndex[orig]
		}
		if !ok {
			f := vcFile{Path: path, OrigPath: orig, State: b.defaultState}
			if f.State == "" {
				f.State = "modified"
			}
			if st, ok := b.status[path]; ok {
				f = st
				if path != "" {
					f.Path = path
				}
				if orig != "" {
					f.OrigPath = orig
				}
			} else if st, ok := b.status[orig]; ok {
				f = st
				if path != "" {
					f.Path = path
				}
				if orig != "" {
					f.OrigPath = orig
				}
			}
			idx = len(b.files)
			b.files = append(b.files, f)
		} else {
			f := &b.files[idx]
			if f.Path == "" && path != "" {
				f.Path = path
			}
			if f.OrigPath == "" && orig != "" {
				f.OrigPath = orig
			}
			if st, ok := b.status[path]; ok && f.State == "" {
				f.State = st.State
			}
		}
		b.fileIndex[path] = idx
		if orig != "" {
			b.fileIndex[orig] = idx
		}
		f := &b.files[idx]
		f.Hunks += blockHunks
		if binary {
			f.Binary = true
		}
	}
}

func (b *vcTreeBuilder) appendRaw(raw string, rawTruncated bool) {
	if b == nil || b.stopped {
		return
	}
	rawLines := strings.Split(raw, "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	var preamble []string
	blocks := make([][]string, 0, 4)
	for _, line := range rawLines {
		if strings.HasPrefix(line, "diff --git ") {
			blocks = append(blocks, []string{line})
		} else if len(blocks) > 0 {
			blocks[len(blocks)-1] = append(blocks[len(blocks)-1], line)
		} else {
			preamble = append(preamble, line)
		}
	}
	if rawTruncated && len(blocks) > 0 {
		blocks = blocks[:len(blocks)-1]
		b.truncated = true
	}
	for _, line := range preamble {
		if b.stopped {
			b.truncated = true
			break
		}
		s, _ := vcSanitizeDiffLine(line)
		b.appendLine("meta", s)
	}
	for _, block := range blocks {
		if b.stopped {
			b.truncated = true
			break
		}
		b.appendBlock(block)
	}
	if rawTruncated {
		b.truncated = true
	}
}

func (b *vcTreeBuilder) finish(res *vcResult, treeTruncated bool) {
	if b == nil || res == nil {
		return
	}
	truncated := b.truncated || treeTruncated
	if truncated {
		marker := "diff --git a/(diff truncated) b/(diff truncated)"
		note := "# bred: diff truncated at " + strconv.Itoa(vcMaxTreeOutputBytes>>20) +
			" MB - see the rest with git diff in a shell"
		b.lines = append(b.lines, marker, note)
		b.kinds = append(b.kinds, "truncated", "truncated")
	}
	res.Lines = nonNilStrings(b.lines)
	res.LineKinds = nonNilStrings(b.kinds)
	res.Hunks = b.hunks
	if res.Hunks == nil {
		res.Hunks = []vcHunk{}
	}
	res.Files = b.files
	if res.Files == nil {
		res.Files = []vcFile{}
	}
	res.LineCount = len(res.Lines)
	res.HunkCount = len(res.Hunks)
	res.FileCount = len(res.Files)
	res.Truncated = res.Truncated || truncated
	res.OutputBytes = len(strings.Join(res.Lines, "\n"))
	res.Empty = len(res.Lines) == 0 && len(res.Files) == 0 &&
		!res.Binary && !res.Large
}

func vcRunTreeDiff(root string, res *vcResult, d *vcDeadline, scope string, untracked bool) vcOutcome {
	worktree := scope == vcScopeWorktree
	var statusFiles []vcFile
	if worktree {
		if out, failed := vcRunStatus(root, res, d, true); failed {
			return out
		}
		for _, f := range res.Files {
			if !untracked && f.Untracked {
				continue
			}
			statusFiles = append(statusFiles, f)
		}
	}
	b := newVCTreeBuilder(statusFiles, "")
	res.Scope = scope
	var notes []string
	var untrackedSmall []string
	var skipped []string
	if worktree && untracked {
		ls := d.git(root, "ls-files", "-z", "--others", "--exclude-standard")
		if out := vcResultForGitStatus(*res, ls.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		if ls.truncated || len(ls.stdout) > vcMaxStatusBytes {
			b.truncated = true
		}
		raw := ls.stdout
		if len(raw) > vcMaxStatusBytes {
			raw = raw[:vcMaxStatusBytes]
		}
		count := 0
		for _, tok := range strings.Split(raw, "\x00") {
			if tok == "" {
				continue
			}
			count++
			if count > vcMaxStatusFiles {
				b.truncated = true
				break
			}
			rel := vcSafePath(tok)
			if rel == "" {
				continue
			}
			full := filepath.Join(root, filepath.FromSlash(tok))
			fi, err := os.Stat(full)
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if fi.Size() > vcMaxUntrackedBytes {
				mb := (fi.Size() + 524288) / 1048576
				skipped = append(skipped, rel+": "+strconv.FormatInt(mb, 10)+" MB")
				res.UntrackedSkipped++
				if idx, ok := b.fileIndex[rel]; ok {
					b.files[idx].Large = true
				}
				continue
			}
			untrackedSmall = append(untrackedSmall, tok)
		}
		if ls.exitCode != 0 {
			return vcOutcome{code: "vc_failed", message: "cannot list untracked files",
				extra: map[string]any{"no_mutation": true}}
		}
		if len(skipped) > 0 {
			notes = append(notes, fmt.Sprintf("# bred: not showing %d untracked file(s) over 1 MB:",
				len(skipped)))
			maxNotes := len(skipped)
			if maxNotes > 64 {
				maxNotes = 64
			}
			for i := 0; i < maxNotes; i++ {
				notes = append(notes, "#   "+skipped[i])
			}
			if len(skipped) > maxNotes {
				notes = append(notes, fmt.Sprintf("#   ... %d more", len(skipped)-maxNotes))
			}
			notes = append(notes, "# (gitignore them, or diff them in a shell)")
		}
	}
	for _, note := range notes {
		b.appendNote(note)
	}
	var trackedArgs []string
	if worktree {
		// Bred parity: plain `git diff` compares worktree vs index (unstaged
		// only); staged-only changes do not appear in vc equal.
		trackedArgs = []string{"diff", "--no-prefix", "--no-ext-diff", "--no-textconv",
			"--no-color", "--unified=3", "--"}
	} else {
		mb := d.git(root, "merge-base", "origin/main", "HEAD")
		if out := vcResultForGitStatus(*res, mb.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		base := ""
		if mb.exitCode == 0 {
			base = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(mb.stdout, "\n"), "\r"))
		}
		if base != "" {
			res.Base = vcSafeRef(base, vcMaxRefBytes)
			trackedArgs = []string{"diff", "--no-prefix", "--no-ext-diff", "--no-textconv",
				"--no-color", "--unified=3", base, "--"}
		} else {
			res.Base = "index"
			trackedArgs = []string{"diff", "--no-prefix", "--no-ext-diff", "--no-textconv",
				"--no-color", "--unified=3", "--"}
		}
	}
	dr := d.git(root, trackedArgs...)
	if out := vcResultForGitStatus(*res, dr.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if dr.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "cannot compute diff",
			extra: map[string]any{"no_mutation": true}}
	}
	if dr.truncated || len(dr.stdout) > vcMaxRawBytes {
		b.truncated = true
	}
	b.appendRaw(dr.stdout, dr.truncated)
	if worktree && untracked {
		for _, rel := range untrackedSmall {
			if b.stopped {
				b.truncated = true
				break
			}
			ur := d.git(root, "diff", "--no-index", "--no-prefix", "--no-ext-diff",
				"--no-textconv", "--no-color", "--unified=3", "--", os.DevNull, rel)
			if out := vcResultForGitStatus(*res, ur.status); out.code != "" || out.stopped || out.result.Status != "" {
				return out
			}
			if ur.exitCode != 0 && ur.exitCode != 1 {
				continue
			}
			b.appendRaw(ur.stdout, ur.truncated)
		}
	}
	b.finish(res, b.truncated)
	res.Action = "diff"
	res.Status = vcStatusOK
	res.Scope = scope
	return vcOutcome{result: *res}
}

type vcApplyArgs struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	mode      string
	scope     string
	commit    string
	hunk      int
	oldStart  int
	newStart  int
	reverse   bool
	timeoutMs int
}

func vcApplyDiffArgsFor(mode, rel string) []string {
	args := []string{"diff", "--no-prefix", "--no-ext-diff", "--no-textconv",
		"--no-color", "--unified=3"}
	switch mode {
	case vcModeStaged:
		args = append(args, "--cached")
	case vcModeUnstaged:
	default:
		args = append(args, "HEAD")
	}
	args = append(args, "--")
	if rel != "" && rel != "." {
		args = append(args, rel)
	}
	return args
}

func vcSplitRawLines(raw string) []string {
	lines := strings.Split(raw, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func vcExtractDiffBlock(raw, rel string) []string {
	lines := vcSplitRawLines(raw)
	var blocks [][]string
	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git ") {
			blocks = append(blocks, []string{line})
		} else if len(blocks) > 0 {
			blocks[len(blocks)-1] = append(blocks[len(blocks)-1], line)
		}
	}
	if len(blocks) == 0 {
		return nil
	}
	if len(blocks) == 1 {
		return blocks[0]
	}
	for _, b := range blocks {
		path, orig := vcTreeBlockPath(b)
		if path == rel || orig == rel {
			return b
		}
	}
	return blocks[0]
}

func vcPatchForHunk(raw, rel string, hunkIndex, oldStart, newStart int) (string, int, int, bool) {
	block := vcExtractDiffBlock(raw, rel)
	if len(block) == 0 {
		return "", 0, 0, false
	}
	hunkStarts := make([]int, 0, 4)
	for i, line := range block {
		if strings.HasPrefix(strings.TrimSuffix(line, "\r"), "@@ ") {
			hunkStarts = append(hunkStarts, i)
		}
	}
	if hunkIndex < 0 || hunkIndex >= len(hunkStarts) {
		return "", 0, 0, false
	}
	start := hunkStarts[hunkIndex]
	end := len(block)
	if hunkIndex+1 < len(hunkStarts) {
		end = hunkStarts[hunkIndex+1]
	}
	header := strings.TrimSuffix(block[start], "\r")
	m := vcHunkRe.FindStringSubmatch(header)
	if m == nil {
		return "", 0, 0, false
	}
	oldV, _ := strconv.Atoi(m[1])
	newV, _ := strconv.Atoi(m[3])
	if (oldStart > 0 && oldStart != oldV) || (newStart > 0 && newStart != newV) {
		return "", 0, 0, false
	}
	patchLines := make([]string, 0, start+end-start+2)
	patchLines = append(patchLines, block[:start]...)
	patchLines = append(patchLines, block[start:end]...)
	patch := strings.Join(patchLines, "\n") + "\n"
	if len(patch) > vcMaxApplyBytes {
		return "", 0, 0, false
	}
	return patch, oldV, newV, true
}

func vcRunApply(args vcApplyArgs, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "apply", Status: vcStatusOK, Mode: args.mode,
		Scope: args.scope, TimeoutMs: args.timeoutMs, Path: "",
		Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{},
		Files: []vcFile{}, Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	targetAbs, dir, _ := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	if !args.pathGiven || targetAbs == "" {
		return vcOutcome{code: "invalid_path", message: "invalid vc path",
			extra: map[string]any{"no_mutation": true}}
	}
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	rootReal := root
	if rr, err := filepath.EvalSymlinks(root); err == nil {
		rootReal = rr
	}
	resolvedTarget := filepath.Clean(targetAbs)
	if pr, err := filepath.EvalSymlinks(filepath.Dir(targetAbs)); err == nil {
		resolvedTarget = filepath.Join(pr, filepath.Base(targetAbs))
	}
	rel, inRepo := vcTargetInRepo(rootReal, resolvedTarget)
	if !inRepo || rel == "" || rel == "." {
		return vcOutcome{code: "outside_repository", message: "path is outside the repository",
			extra: map[string]any{"no_mutation": true, "repository": true}}
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	res.Path = vcSafePath(rel)
	scope := args.scope
	if scope == "" {
		scope = vcScopeFile
	}
	var raw vcCmdResult
	switch scope {
	case vcScopeWorktree:
		dr := d.git(root, "diff", "--no-prefix", "--no-ext-diff", "--no-textconv",
			"--no-color", "--unified=3", "--", rel)
		out := vcResultForGitStatus(res, dr.status)
		if out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		if dr.exitCode != 0 {
			return vcOutcome{code: "vc_failed", message: "cannot compute diff",
				extra: map[string]any{"no_mutation": true}}
		}
		raw = dr
		if strings.TrimSpace(raw.stdout) == "" {
			ls := d.git(root, "ls-files", "--error-unmatch", "--", rel)
			if out := vcResultForGitStatus(res, ls.status); out.code != "" || out.stopped || out.result.Status != "" {
				return out
			}
			if ls.exitCode != 0 {
				ur := d.git(root, "diff", "--no-index", "--no-prefix", "--no-ext-diff",
					"--no-textconv", "--no-color", "--unified=3", "--", os.DevNull, rel)
				if out := vcResultForGitStatus(res, ur.status); out.code != "" || out.stopped || out.result.Status != "" {
					return out
				}
				if ur.exitCode == 0 || ur.exitCode == 1 {
					raw = ur
				}
			}
		}
	case vcScopeBranch:
		mb := d.git(root, "merge-base", "origin/main", "HEAD")
		if out := vcResultForGitStatus(res, mb.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		base := ""
		if mb.exitCode == 0 {
			base = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(mb.stdout, "\n"), "\r"))
		}
		argsDiff := []string{"diff", "--no-prefix", "--no-ext-diff", "--no-textconv",
			"--no-color", "--unified=3"}
		if base != "" {
			argsDiff = append(argsDiff, base)
		}
		argsDiff = append(argsDiff, "--", rel)
		dr := d.git(root, argsDiff...)
		if out := vcResultForGitStatus(res, dr.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		if dr.exitCode != 0 {
			return vcOutcome{code: "vc_failed", message: "cannot compute diff",
				extra: map[string]any{"no_mutation": true}}
		}
		raw = dr
	case vcScopeCommit:
		ref := args.commit
		if ref == "" {
			ref = "HEAD"
		}
		if !vcCommitRefOK(ref) {
			return vcOutcome{code: "invalid_request", message: "invalid vc commit reference",
				extra: map[string]any{"no_mutation": true}}
		}
		var dr vcCmdResult
		if strings.HasPrefix(ref, "stash@{") {
			dr = d.git(root, "stash", "show", "--patch", "--no-prefix",
				"--no-ext-diff", "--no-textconv", "--no-color", "--unified=3",
				ref, "--", rel)
		} else {
			dr = d.git(root, "show", "--no-prefix", "--no-ext-diff", "--no-textconv",
				"--no-color", "--unified=3", "--format=", ref, "--", rel)
		}
		if out := vcResultForGitStatus(res, dr.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		if dr.exitCode != 0 {
			return vcOutcome{code: "not_found", message: "commit not found",
				extra: map[string]any{"no_mutation": true, "repository": true}}
		}
		raw = dr
	default:
		dr := d.git(root, vcApplyDiffArgsFor(args.mode, rel)...)
		if out := vcResultForGitStatus(res, dr.status); out.code != "" || out.stopped || out.result.Status != "" {
			return out
		}
		if dr.exitCode != 0 {
			return vcOutcome{code: "vc_failed", message: "cannot compute diff",
				extra: map[string]any{"no_mutation": true}}
		}
		raw = dr
	}
	if raw.truncated {
		return vcOutcome{code: "apply_failed", message: "diff too large to apply",
			extra: map[string]any{"no_mutation": true}}
	}
	patch, oldV, newV, ok := vcPatchForHunk(raw.stdout, rel, args.hunk, args.oldStart, args.newStart)
	if !ok {
		return vcOutcome{code: "stale_hunk", message: "diff hunk is stale or unavailable",
			extra: map[string]any{"no_mutation": true}}
	}
	_ = oldV
	_ = newV
	applyTimeoutStatus := func(r vcCmdResult) (vcOutcome, bool) {
		out := vcResultForGitStatus(res, r.status)
		if out.code != "" || out.stopped || out.result.Status != "" {
			return out, true
		}
		return vcOutcome{}, false
	}
	revCheck := d.gitInput(root, patch, "apply", "--reverse", "--check", "-p0", "-")
	if out, stop := applyTimeoutStatus(revCheck); stop {
		return out
	}
	if args.reverse {
		if revCheck.exitCode != 0 {
			return vcOutcome{code: "apply_failed", message: "hunk cannot be reverse-applied",
				extra: map[string]any{"no_mutation": true, "applied": false}}
		}
		ap := d.gitInput(root, patch, "apply", "--reverse", "-p0", "--whitespace=nowarn", "-")
		if out, stop := applyTimeoutStatus(ap); stop {
			return out
		}
		if ap.exitCode != 0 {
			return vcOutcome{code: "apply_failed", message: "cannot reverse-apply hunk",
				extra: map[string]any{"no_mutation": true, "applied": false}}
		}
		res.Applied = true
		res.Reverse = true
		res.Status = vcStatusOK
		res.Scope = scope
		return vcOutcome{result: res}
	}
	if revCheck.exitCode == 0 {
		res.Applied = false
		res.Reverse = false
		res.Status = vcStatusAlreadyApplied
		res.Scope = scope
		return vcOutcome{result: res}
	}
	chk := d.gitInput(root, patch, "apply", "--check", "-p0", "-")
	if out, stop := applyTimeoutStatus(chk); stop {
		return out
	}
	if chk.exitCode != 0 {
		return vcOutcome{code: "apply_failed", message: "hunk does not apply",
			extra: map[string]any{"no_mutation": true, "applied": false}}
	}
	ap := d.gitInput(root, patch, "apply", "-p0", "--whitespace=nowarn", "-")
	if out, stop := applyTimeoutStatus(ap); stop {
		return out
	}
	if ap.exitCode != 0 {
		return vcOutcome{code: "apply_failed", message: "cannot apply hunk",
			extra: map[string]any{"no_mutation": true, "applied": false}}
	}
	res.Applied = true
	res.Reverse = false
	res.Status = vcStatusOK
	res.Scope = scope
	return vcOutcome{result: res}
}

var vcCommitRefRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/~^-]{0,127}$`)
var vcStashRefRe = regexp.MustCompile(`^stash@\{[0-9]{1,4}\}$`)

func vcCommitRefOK(raw string) bool {
	if raw == "" {
		return false
	}
	if vcStashRefRe.MatchString(raw) {
		return true
	}
	if !vcCommitRefRe.MatchString(raw) {
		return false
	}
	if strings.Contains(raw, "..") {
		return false
	}
	return true
}

func vcRunShow(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	commit    string
	timeoutMs int
}, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "show", Status: vcStatusOK, Scope: vcScopeCommit,
		TimeoutMs: args.timeoutMs, Lines: []string{}, LineKinds: []string{},
		Hunks: []vcHunk{}, Files: []vcFile{}, Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	_, dir, _ := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	ref := args.commit
	if ref == "" {
		ref = "HEAD"
	}
	meta := d.git(root, "show", "-s", "--no-show-signature", "--date=short",
		"--format=%h%x1f%H%x1f%an%x1f%ad%x1f%s", ref, "--")
	if out := vcResultForGitStatus(res, meta.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if meta.exitCode != 0 {
		return vcOutcome{code: "not_found", message: "commit not found",
			extra: map[string]any{"no_mutation": true, "repository": true}}
	}
	parts := strings.Split(strings.TrimSpace(strings.TrimSuffix(meta.stdout, "\n")), "\x1f")
	// Accept both %h%x1f%H and %H%x1f%h metadata orders defensively.
	if len(parts) >= 5 && len(parts[0]) > 0 && len(parts[1]) > 0 {
		first := vcSafeRef(strings.TrimSpace(parts[0]), 64)
		second := vcSafeRef(strings.TrimSpace(parts[1]), 64)
		shortHash, fullHash := first, second
		if len(first) > len(second) && len(second) >= 7 {
			shortHash, fullHash = second, first
		}
		cm := vcCommit{
			Hash:     shortHash,
			FullHash: fullHash,
			Author:   vcSanitizeText(strings.TrimSpace(parts[2]), 80),
			Date:     vcSanitizeText(strings.TrimSpace(parts[3]), 32),
			Subject:  vcSanitizeText(strings.TrimSpace(parts[4]), 160),
		}
		res.Commit = fullHash
		res.CommitShort = shortHash
		res.Commits = []vcCommit{cm}
		res.CommitCount = 1
	}
	var patch vcCmdResult
	if strings.HasPrefix(ref, "stash@{") {
		patch = d.git(root, "stash", "show", "--patch", "--no-prefix",
			"--no-ext-diff", "--no-textconv", "--no-color", "--unified=3", ref)
	} else {
		patch = d.git(root, "show", "--no-prefix", "--no-ext-diff", "--no-textconv",
			"--no-color", "--unified=3", "--date=short", "--pretty=medium", ref, "--")
	}
	if out := vcResultForGitStatus(res, patch.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if patch.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "cannot read commit patch",
			extra: map[string]any{"no_mutation": true}}
	}
	b := newVCTreeBuilder(nil, "")
	if patch.truncated || len(patch.stdout) > vcMaxRawBytes {
		b.truncated = true
	}
	b.appendRaw(patch.stdout, patch.truncated)
	b.finish(&res, b.truncated)
	res.Action = "show"
	res.Scope = vcScopeCommit
	res.Status = vcStatusOK
	return vcOutcome{result: res}
}

func (s *contextService) sendVCEvent(ev vcEvent) {
	if s == nil {
		return
	}
	select {
	case s.vcEvents <- ev:
	case <-s.stopCh:
	}
}

func (s *contextService) handleVCEvent(ev vcEvent) {
	if s == nil || ev.job == nil {
		return
	}
	if cur := s.vcJobs[ev.vcID]; cur != ev.job {
		return
	}
	delete(s.vcJobs, ev.vcID)
	if ev.outcome.code != "" {
		fields := map[string]any{
			"ok":          false,
			"code":        ev.outcome.code,
			"error":       ev.outcome.message,
			"no_mutation": true,
		}
		for k, v := range ev.outcome.extra {
			fields[k] = v
		}
		s.respondTo(ev.job.client, ev.job.reqID, fields, ev.job.audit)
		return
	}
	res := ev.outcome.result
	// A cancel that raced with a worker completing still settles once as
	// cancelled for the original request.
	select {
	case <-ev.job.cancel:
		if res.Status == vcStatusOK || res.Status == vcStatusNoHead {
			res.Cancelled = true
			res.TimedOut = false
			res.Status = vcStatusCancelled
		}
	default:
	}
	res.Lines = nonNilStrings(res.Lines)
	res.LineKinds = nonNilStrings(res.LineKinds)
	if res.Hunks == nil {
		res.Hunks = []vcHunk{}
	}
	if res.Files == nil {
		res.Files = []vcFile{}
	}
	if res.Commits == nil {
		res.Commits = []vcCommit{}
	}
	if res.LogLines == nil {
		res.LogLines = []vcLogLine{}
	}
	if res.WebRows == nil {
		res.WebRows = []vcWebRow{}
	}
	fields := map[string]any{
		"ok":                true,
		"vc_id":             ev.vcID,
		"action":            res.Action,
		"status":            res.Status,
		"scope":             res.Scope,
		"commit":            res.Commit,
		"commit_short":      res.CommitShort,
		"base":              res.Base,
		"format":            res.Format,
		"search":            res.SearchApplied,
		"range":             res.Range,
		"untracked_skipped": res.UntrackedSkipped,
		"repository":        res.Repository,
		"root":              res.Root,
		"branch":            res.Branch,
		"head":              res.Head,
		"upstream":          res.Upstream,
		"remote":            res.Remote,
		"detached":          res.Detached,
		"no_head":           res.NoHead,
		"dirty":             res.Dirty,
		"binary":            res.Binary,
		"large":             res.Large,
		"empty":             res.Empty,
		"truncated":         res.Truncated,
		"timed_out":         res.TimedOut,
		"cancelled":         res.Cancelled,
		"applied":           res.Applied,
		"reverse":           res.Reverse,
		"timeout_ms":        res.TimeoutMs,
		"path":              res.Path,
		"mode":              res.Mode,
		"lines":             res.Lines,
		"line_kinds":        res.LineKinds,
		"log_lines":         res.LogLines,
		"log_line_count":    res.LogLineCount,
		"hunks":             res.Hunks,
		"line_count":        res.LineCount,
		"hunk_count":        res.HunkCount,
		"output_bytes":      res.OutputBytes,
		"files":             res.Files,
		"file_count":        res.FileCount,
		"staged_count":      res.StagedCount,
		"unstaged_count":    res.UnstagedCount,
		"untracked_count":   res.Untracked,
		"conflicted_count":  res.Conflicted,
		"commits":           res.Commits,
		"commit_count":      res.CommitCount,
		"web_rows":          res.WebRows,
		"row_count":         res.RowCount,
		"limit":             res.Limit,
		"limits": map[string]any{
			"max_output_bytes":      vcMaxOutputBytes,
			"max_diff_lines":        vcMaxDiffLines,
			"max_diff_line_bytes":   vcMaxDiffLineBytes,
			"max_hunks":             vcMaxHunks,
			"max_diff_file_bytes":   vcMaxDiffFileBytes,
			"max_tree_output_bytes": vcMaxTreeOutputBytes,
			"max_untracked_bytes":   vcMaxUntrackedBytes,
			"max_apply_bytes":       vcMaxApplyBytes,
			"max_status_files":      vcMaxStatusFiles,
			"max_commits":           vcMaxCommits,
			"max_log_lines":         vcMaxLogLines,
			"max_log_line_bytes":    vcMaxLogLineBytes,
			"max_commit_body_lines": vcMaxCommitBodyLines,
			"max_search_bytes":      vcMaxSearchBytes,
			"max_range_bytes":       vcMaxRangeBytes,
			"max_concurrent":        vcMaxRunning,
			"max_timeout_ms":        vcMaxTimeoutMs,
		},
	}
	s.respondTo(ev.job.client, ev.job.reqID, fields, ev.job.audit)
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func vcRequestKey(id any) string {
	switch v := id.(type) {
	case string:
		if v == "" {
			return ""
		}
		return "s:" + v
	case []byte:
		return "n:" + string(v)
	case interface{ MarshalJSON() ([]byte, error) }:
		b, err := v.MarshalJSON()
		if err == nil {
			return "n:" + string(b)
		}
	}
	return ""
}

var vcMutationActions = map[string]bool{
	"revert": true, "apply": true, "stage": true, "unstage": true,
	"commit": true, "reset": true, "push": true, "pull": true,
	"stash": true, "checkout": true, "branch": true, "merge": true,
}

func (s *contextService) vcTargetUnsaved(workRoot, rawPath string, pathGiven bool) bool {
	if s == nil || s.core == nil || !pathGiven || rawPath == "" {
		return false
	}
	target := filepath.Clean(resolveWorkPath(workRoot, rawPath))
	targetReal := target
	if pr, err := filepath.EvalSymlinks(filepath.Dir(target)); err == nil {
		targetReal = filepath.Join(pr, filepath.Base(target))
	}
	for _, b := range s.core.Buffers {
		if b == nil || !b.Modified || b.Name == "" || b.Name == "*scratch*" {
			continue
		}
		bn := filepath.Clean(resolveWorkPath(workRoot, b.Name))
		if bn == target {
			return true
		}
		if pr, err := filepath.EvalSymlinks(filepath.Dir(bn)); err == nil {
			if filepath.Join(pr, filepath.Base(bn)) == targetReal {
				return true
			}
		}
	}
	return false
}

// vcActiveTargetPath derives the default VC target path from the active
// buffer's current-directory model (todo 106). Editable file-backed buffers
// keep their file path so file-scope diff keeps its file semantics while repo
// discovery still uses the file parent (the current dir); Dir listings use the
// exact listed path; output/Code/Markdown use their cwd/worktree/source path.
// Empty/scratch/builtin targets fall back to workspace root when no target is
// returned.
func (s *contextService) vcActiveTargetPath() (string, bool) {
	if s == nil || s.vm == nil {
		return "", false
	}
	rec := s.vm.byID[s.vm.focus]
	if rec == nil {
		if p := s.vm.activePaneState(); p != nil && p.View != "" {
			rec = s.vm.byID[p.View]
		}
	}
	if rec != nil {
		switch rec.Kind {
		case viewKindEditable:
			// handled below via buffer lookup
		case viewKindListing:
			p := s.viewCurrentDirAttempt(rec)
			if rec.Dir != nil && rec.Dir.Path != "" && !isEphemeralAliasPath(rec.Dir.Path) &&
				pathAttemptOK(rec.Dir.Path) {
				return rec.Dir.Path, true
			}
			return p, p != ""
		case viewKindOutput:
			if rec.Output != nil && rec.Output.Cwd != "" && pathAttemptOK(rec.Output.Cwd) {
				return rec.Output.Cwd, true
			}
			return s.viewCurrentDirAttempt(rec), true
		case viewKindMarkdown:
			if rec.Markdown != nil && rec.Markdown.SourcePath != "" &&
				pathAttemptOK(rec.Markdown.SourcePath) {
				return rec.Markdown.SourcePath, true
			}
			return s.viewCurrentDirAttempt(rec), true
		case viewKindExternal:
			if rec.External != nil && rec.External.bufferWork != "" &&
				pathAttemptOK(rec.External.bufferWork) {
				return rec.External.bufferWork, true
			}
			return s.viewCurrentDirAttempt(rec), true
		default:
			return "", false
		}
	}
	var b *Buffer
	if rec != nil && s.core != nil {
		for i := range s.core.Buffers {
			if s.core.Buffers[i].ID == rec.BufferID {
				b = s.core.Buffers[i]
				break
			}
		}
	}
	if b == nil && s.core != nil {
		b = curBuf(s.core)
	}
	if b == nil || b.Name == "" || strings.HasPrefix(b.Name, "*") {
		return "", false
	}
	if !pathAttemptOK(b.Name) {
		return "", false
	}
	return b.Name, true
}

func (s *contextService) handleVC(req *JsonVal, id any, audit *auditMeta) {
	actVal := jsonGet(req, "action")
	if actVal == nil || actVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "vc needs a string action", audit, nil)
		return
	}
	action := actVal.Str
	switch action {
	case "info", "status", "log", "diff", "show", "annotate", "branch", "stash",
		"hub", "prs", "hub-json", "prs-json", "hub-thread-json",
		"hub-pr-json", "pr-show", "pr-diff", "release-show", "issue-show",
		"discussion-show", "review-info":
	case "hub-mark-read", "hub-mark-done", "pr-branch", "review-prepare":
		if s.cur == nil || rankOfRole(s.cur.role) < 2 {
			s.respondError(id, "capability_denied",
				fmt.Sprintf("role %q cannot use mutating vc action %q", roleOfClient(s.cur), action),
				audit, map[string]any{"role": roleOfClient(s.cur), "op": "vc",
					"action": action, "no_mutation": true})
			return
		}
	case "apply":
		if s.cur == nil || rankOfRole(s.cur.role) < 2 {
			s.respondError(id, "capability_denied",
				fmt.Sprintf("role %q cannot use mutating vc action %q", roleOfClient(s.cur), action),
				audit, map[string]any{"role": roleOfClient(s.cur), "op": "vc",
					"action": action, "no_mutation": true})
			return
		}
	case "":
		s.respondError(id, "invalid_request", "vc needs a string action", audit, nil)
		return
	default:
		if vcMutationActions[action] {
			if s.cur == nil || rankOfRole(s.cur.role) < 2 {
				s.respondError(id, "capability_denied",
					fmt.Sprintf("role %q cannot use mutating vc action %q", roleOfClient(s.cur), action),
					audit, map[string]any{"role": roleOfClient(s.cur), "op": "vc",
						"action": action, "no_mutation": true})
				return
			}
			s.respondError(id, "unsupported",
				"VC mutations are not supported (read-only VC operations only)",
				audit, map[string]any{"action": action, "no_mutation": true, "mutating": true})
			return
		}
		s.respondError(id, "invalid_request",
			fmt.Sprintf("unknown vc action: %s (supported: info, status, log, diff, show, apply)", TruncBytes(action, 80)),
			audit, nil)
		return
	}
	if !s.precondition(req, id, audit) {
		return
	}
	rawPath := ""
	pathGiven := false
	if pv := jsonGet(req, "path"); pv != nil && pv.Kind != JSONNull {
		if pv.Kind != JSONString {
			s.respondError(id, "invalid_request", "vc path must be a string", audit, nil)
			return
		}
		if !pathAttemptOK(pv.Str) {
			s.respondError(id, "invalid_path", "invalid vc path",
				audit, map[string]any{"no_mutation": true})
			return
		}
		rawPath = pv.Str
		pathGiven = true
	}
	workspaceBase := false
	if !pathGiven {
		if p, ok := s.vcActiveTargetPath(); ok {
			rawPath = p
			pathGiven = true
			workspaceBase = true
		} else {
			workspaceBase = true
		}
	}
	if pathGiven && !workspaceBase {
		baseMode := "current"
		if v := jsonGet(req, "base"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "vc base must be a string", audit, nil)
				return
			}
			if v.Str != "current" && v.Str != "workspace" {
				s.respondError(id, "invalid_request", "vc base must be current or workspace", audit, nil)
				return
			}
			baseMode = v.Str
		}
		baseDir := "."
		if baseMode == "current" {
			base, _, baseCode, baseMsg := s.requestCurrentDirBase(req)
			if baseCode != "" {
				s.respondError(id, baseCode, baseMsg, audit, nil)
				return
			}
			baseDir = base
		}
		rawPath = joinCwdAttempt(baseDir, rawPath)
		if !pathAttemptOK(rawPath) {
			s.respondError(id, "invalid_path", "invalid vc path",
				audit, map[string]any{"no_mutation": true})
			return
		}
		if workspaceBase {
			// workspaceBase true from default path: already workspace-relative.
		}
	}
	mode := vcModeHead
	if v := jsonGet(req, "mode"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != vcModeHead && v.Str != vcModeUnstaged && v.Str != vcModeStaged) {
			s.respondError(id, "invalid_request", "vc mode must be head, unstaged, or staged", audit, nil)
			return
		}
		mode = v.Str
	}
	scope := vcScopeFile
	if v := jsonGet(req, "scope"); v != nil && v.Kind != JSONNull {
		if action != "diff" && action != "show" && action != "apply" {
			s.respondError(id, "invalid_request", "vc scope is only supported for diff, show or apply", audit, nil)
			return
		}
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "vc scope must be file, worktree, branch or commit", audit, nil)
			return
		}
		if action == "show" {
			if v.Str != vcScopeCommit && v.Str != "" {
				s.respondError(id, "invalid_request", "vc show scope must be commit", audit, nil)
				return
			}
			scope = vcScopeCommit
		} else if action == "apply" {
			switch v.Str {
			case "", vcScopeFile:
				scope = vcScopeFile
			case vcScopeWorktree, "all":
				scope = vcScopeWorktree
			case vcScopeBranch:
				scope = vcScopeBranch
			case vcScopeCommit:
				scope = vcScopeCommit
			default:
				s.respondError(id, "invalid_request", "vc apply scope must be file, worktree, branch or commit", audit, nil)
				return
			}
		} else {
			switch v.Str {
			case vcScopeFile:
				scope = vcScopeFile
			case vcScopeWorktree, "all":
				scope = vcScopeWorktree
			case vcScopeBranch:
				scope = vcScopeBranch
			default:
				s.respondError(id, "invalid_request", "vc scope must be file, worktree, or branch", audit, nil)
				return
			}
		}
	}
	untracked := true
	if v := jsonGet(req, "untracked"); v != nil && v.Kind != JSONNull {
		if action != "diff" {
			s.respondError(id, "invalid_request", "vc untracked is only supported for diff", audit, nil)
			return
		}
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "vc untracked must be a boolean", audit, nil)
			return
		}
		untracked = v.Boolean
	}
	commitRef := ""
	if v := jsonGet(req, "commit"); v != nil && v.Kind != JSONNull {
		if action != "show" && !(action == "apply" && scope == vcScopeCommit) {
			s.respondError(id, "invalid_request", "vc commit is only supported for show or apply commit scope", audit, nil)
			return
		}
		if v.Kind != JSONString || !vcCommitRefOK(v.Str) {
			s.respondError(id, "invalid_request", "invalid vc commit reference",
				audit, map[string]any{"no_mutation": true})
			return
		}
		commitRef = v.Str
	}
	if (action == "show" || (action == "apply" && scope == vcScopeCommit)) && commitRef == "" {
		commitRef = "HEAD"
	}
	applyHunk := -1
	applyOldStart := 0
	applyNewStart := 0
	applyReverse := false
	if action == "apply" {
		if v := jsonGet(req, "hunk"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 || n > vcMaxHunks {
				s.respondError(id, "invalid_request", "vc apply hunk must be a valid hunk index",
					audit, map[string]any{"no_mutation": true})
				return
			}
			applyHunk = n
		}
		if applyHunk < 0 {
			s.respondError(id, "invalid_request", "vc apply needs a hunk index",
				audit, map[string]any{"no_mutation": true})
			return
		}
		if v := jsonGet(req, "old_start"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 {
				s.respondError(id, "invalid_request", "vc apply old_start must be a non-negative integer",
					audit, map[string]any{"no_mutation": true})
				return
			}
			applyOldStart = n
		}
		if v := jsonGet(req, "new_start"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 {
				s.respondError(id, "invalid_request", "vc apply new_start must be a non-negative integer",
					audit, map[string]any{"no_mutation": true})
				return
			}
			applyNewStart = n
		}
		if v := jsonGet(req, "reverse"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "vc apply reverse must be a boolean",
					audit, map[string]any{"no_mutation": true})
				return
			}
			applyReverse = v.Boolean
		}
	}
	logFormat := vcLogFormatFull
	if v := jsonGet(req, "format"); v != nil && v.Kind != JSONNull {
		if action != "log" {
			s.respondError(id, "invalid_request", "vc format is only supported for log", audit,
				map[string]any{"no_mutation": true})
			return
		}
		if v.Kind != JSONString || (v.Str != vcLogFormatFull && v.Str != vcLogFormatOneLine) {
			s.respondError(id, "invalid_request", "vc log format must be full or one-line", audit,
				map[string]any{"no_mutation": true})
			return
		}
		logFormat = v.Str
	}
	logSearch := ""
	if v := jsonGet(req, "search"); v != nil && v.Kind != JSONNull {
		if action != "log" {
			s.respondError(id, "invalid_request", "vc search is only supported for log", audit,
				map[string]any{"no_mutation": true})
			return
		}
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "vc search must be a string", audit,
				map[string]any{"no_mutation": true})
			return
		}
		term, ok := vcNormalizeSearchTerm(v.Str)
		if !ok {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("vc search term must be 1..%d printable bytes", vcMaxSearchBytes),
				audit, map[string]any{"no_mutation": true})
			return
		}
		logSearch = term
	}
	logRange := ""
	if v := jsonGet(req, "range"); v != nil && v.Kind != JSONNull {
		if action != "log" {
			s.respondError(id, "invalid_request", "vc range is only supported for log", audit,
				map[string]any{"no_mutation": true})
			return
		}
		if v.Kind != JSONString || !vcLogRangeOK(v.Str) {
			s.respondError(id, "invalid_request", "invalid vc log range",
				audit, map[string]any{"no_mutation": true})
			return
		}
		logRange = v.Str
	}
	limit := 0
	if v := jsonGet(req, "limit"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > vcMaxCommits {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("vc limit must be between 1 and %d", vcMaxCommits), audit,
				map[string]any{"no_mutation": true})
			return
		}
		limit = n
	}
	ghOwnerRepo := ""
	if v := jsonGet(req, "owner_repo"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || len(v.Str) > 201 || !ghOwnerRepoRe.MatchString(v.Str) {
			s.respondError(id, "invalid_request", "vc owner_repo must be owner/repo",
				audit, map[string]any{"no_mutation": true})
			return
		}
		ghOwnerRepo = v.Str
	}
	ghNumber := 0
	if v := jsonGet(req, "number"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > 1000000000 {
			s.respondError(id, "invalid_request", "vc number must be a non-negative integer",
				audit, map[string]any{"no_mutation": true})
			return
		}
		ghNumber = n
	}
	ghBranch := ""
	if v := jsonGet(req, "branch"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || len(v.Str) == 0 || len(v.Str) > 128 ||
			servicePathHasControl(v.Str) || strings.ContainsAny(v.Str, " \t\r\n") {
			s.respondError(id, "invalid_request", "invalid vc branch",
				audit, map[string]any{"no_mutation": true})
			return
		}
		ghBranch = v.Str
	}
	ghTag := ""
	if v := jsonGet(req, "tag"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || len(v.Str) == 0 || len(v.Str) > 128 ||
			servicePathHasControl(v.Str) {
			s.respondError(id, "invalid_request", "invalid vc tag",
				audit, map[string]any{"no_mutation": true})
			return
		}
		ghTag = v.Str
	}
	ghThreadID := ""
	if v := jsonGet(req, "thread_id"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !ghThreadIDRe.MatchString(v.Str) {
			s.respondError(id, "invalid_request", "invalid vc thread_id",
				audit, map[string]any{"no_mutation": true})
			return
		}
		ghThreadID = v.Str
	}
	ghAll := -1
	if v := jsonGet(req, "all"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "vc all must be a boolean",
				audit, map[string]any{"no_mutation": true})
			return
		}
		if v.Boolean {
			ghAll = 1
		} else {
			ghAll = 0
		}
	}
	timeoutMs := vcDefaultTimeoutMs
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > vcMaxTimeoutMs {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("timeout_ms must be between 1 and %d", vcMaxTimeoutMs), audit, nil)
			return
		}
		timeoutMs = n
	}
	workRoot := "."
	if s.core != nil && s.core.WorkRoot != "" {
		workRoot = s.core.WorkRoot
	}
	if action == "apply" && s.vcTargetUnsaved(workRoot, rawPath, pathGiven) {
		s.respondError(id, "unsaved_buffer", "Please save first", audit,
			map[string]any{"no_mutation": true, "applied": false})
		return
	}
	if len(s.vcJobs) >= vcMaxRunning {
		s.respondError(id, "event_failed",
			fmt.Sprintf("too many running vc requests (max %d)", vcMaxRunning), audit,
			map[string]any{"no_mutation": true, "max_concurrent": vcMaxRunning})
		return
	}
	s.nextVCID++
	vcID := fmt.Sprintf("vc-%d", s.nextVCID)
	client := s.cur
	auditCopy := (*auditMeta)(nil)
	if audit != nil {
		c := *audit
		auditCopy = &c
	}
	job := &vcJob{
		id: vcID, client: client, reqID: id,
		reqKey: vcRequestKey(id), audit: auditCopy,
		cancel: make(chan struct{}),
	}
	s.vcJobs[vcID] = job
	cancelCh := job.cancel
	s.vcWG.Add(1)
	go func() {
		defer s.vcWG.Done()
		var outcome vcOutcome
		switch action {
		case "info":
			outcome = vcRunInfo(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				timeoutMs int
			}{workRoot, rawPath, pathGiven, timeoutMs}, cancelCh, s.stopCh)
		case "status":
			outcome = vcRunStatusAction(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				timeoutMs int
			}{workRoot, rawPath, pathGiven, timeoutMs}, cancelCh, s.stopCh)
		case "log":
			outcome = vcRunLog(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				timeoutMs int
				limit     int
				format    string
				search    string
				rangeRef  string
			}{workRoot, rawPath, pathGiven, timeoutMs, limit, logFormat, logSearch, logRange}, cancelCh, s.stopCh)
		case "diff":
			outcome = vcRunDiff(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				mode      string
				scope     string
				untracked bool
				timeoutMs int
			}{workRoot, rawPath, pathGiven, mode, scope, untracked, timeoutMs}, cancelCh, s.stopCh)
		case "show":
			outcome = vcRunShow(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				commit    string
				timeoutMs int
			}{workRoot, rawPath, pathGiven, commitRef, timeoutMs}, cancelCh, s.stopCh)
		case "annotate":
			outcome = vcRunAnnotate(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				timeoutMs int
			}{workRoot, rawPath, pathGiven, timeoutMs}, cancelCh, s.stopCh)
		case "branch":
			outcome = vcRunBranch(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				timeoutMs int
			}{workRoot, rawPath, pathGiven, timeoutMs}, cancelCh, s.stopCh)
		case "stash":
			outcome = vcRunStashList(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				timeoutMs int
			}{workRoot, rawPath, pathGiven, timeoutMs}, cancelCh, s.stopCh)
		case "apply":
			outcome = vcRunApply(vcApplyArgs{workRoot: workRoot, rawPath: rawPath,
				pathGiven: pathGiven, mode: mode, scope: scope, commit: commitRef,
				hunk: applyHunk, oldStart: applyOldStart, newStart: applyNewStart,
				reverse: applyReverse, timeoutMs: timeoutMs}, cancelCh, s.stopCh)
		case "hub", "prs", "hub-json", "prs-json", "hub-thread-json",
			"hub-pr-json", "pr-show", "pr-diff", "release-show", "issue-show",
			"discussion-show", "hub-mark-read", "hub-mark-done", "pr-branch",
			"review-info", "review-prepare":
			outcome = s.vcRunHub(struct {
				workRoot  string
				rawPath   string
				pathGiven bool
				ownerRepo string
				num       int
				branch    string
				threadID  string
				tag       string
				all       int
				timeoutMs int
				action    string
			}{workRoot, rawPath, pathGiven, ghOwnerRepo, ghNumber, ghBranch,
				ghThreadID, ghTag, ghAll, timeoutMs, action}, cancelCh, s.stopCh)
		}
		if outcome.stopped {
			return
		}
		s.sendVCEvent(vcEvent{vcID: vcID, job: job, outcome: outcome})
	}()
}

func (s *contextService) cancelVCJob(job *vcJob) {
	if job == nil {
		return
	}
	if !job.cancelRequested {
		job.cancelRequested = true
		close(job.cancel)
	}
}

func (s *contextService) handleVCCancel(req *JsonVal, id any, audit *auditMeta) {
	owner := s.cur
	vcVal := jsonGet(req, "vc_id")
	reqVal := jsonGet(req, "request_id")
	haveVC := vcVal != nil && vcVal.Kind != JSONNull
	haveReq := reqVal != nil && reqVal.Kind != JSONNull
	if haveVC && vcVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "vc-cancel vc_id must be a string", audit, nil)
		return
	}
	if haveReq && reqVal.Kind != JSONString && reqVal.Kind != JSONNumber {
		s.respondError(id, "invalid_request", "vc-cancel request_id must be a string or number", audit, nil)
		return
	}
	var targetReqKey string
	if haveReq {
		if reqVal.Kind == JSONString {
			targetReqKey = "s:" + reqVal.Str
		} else {
			targetReqKey = "n:" + reqVal.Str
		}
	}
	ids := make([]string, 0, len(s.vcJobs))
	for vid, job := range s.vcJobs {
		if job.client == nil || job.client != owner {
			continue
		}
		match := true
		if haveVC {
			match = vid == vcVal.Str
		}
		if haveReq {
			match = match && job.reqKey == targetReqKey && targetReqKey != ""
		}
		if match {
			ids = append(ids, vid)
		}
	}
	sort.Strings(ids)
	if (haveVC || haveReq) && len(ids) == 0 {
		s.respondError(id, "not_found", "no matching running vc request", audit, nil)
		return
	}
	cancelled := make([]string, 0, len(ids))
	for _, vid := range ids {
		job := s.vcJobs[vid]
		if job == nil {
			continue
		}
		s.cancelVCJob(job)
		cancelled = append(cancelled, vid)
	}
	s.respond(id, map[string]any{
		"ok":              true,
		"cancelled":       len(cancelled) > 0,
		"cancelled_count": len(cancelled),
		"vc_ids":          cancelled,
	}, audit)
}

func (s *contextService) cancelVCsForClient(c *clientState) {
	if s == nil || c == nil {
		return
	}
	for vid, job := range s.vcJobs {
		if job != nil && job.client == c {
			delete(s.vcJobs, vid)
			s.cancelVCJob(job)
		}
	}
}

func roleOfClient(c *clientState) string {
	if c == nil {
		return ""
	}
	return c.role
}

func rankOfRole(role string) int { return roleRank(role) }
