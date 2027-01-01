package logic

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

/* ------------------------------------------------------------------------- */
/* Native shell command in buffer / compile (bounded async runner)            */

const (
	shellSurfaceShell   = "shell"
	shellSurfaceCompile = "compile"

	shellMaxCommandBytes = 4096
	shellMaxOutputBytes  = 64 << 10
	shellMaxRunning      = 4

	shellStatusRunning     = "running"
	shellStatusExited      = "exited"
	shellStatusTimedOut    = "timed_out"
	shellStatusInterrupted = "interrupted"
	shellStatusError       = "error"
	shellStatusRestored    = "restored"
)

// shellViewState is the wire metadata plus internal bounded output lines for
// one shell/compile output view. Output and command are never persisted to a
// restore file, and no environment/token value is ever included here.
type shellViewState struct {
	Kind        string `json:"kind"`
	Command     string `json:"command"`
	Cwd         string `json:"cwd"`
	Status      string `json:"status"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	Running     bool   `json:"running"`
	Truncated   bool   `json:"truncated,omitempty"`
	OutputBytes int    `json:"output_bytes"`
	OutputLimit int    `json:"output_limit"`
	TimeoutMs   int    `json:"timeout_ms"`
	Error       string `json:"error,omitempty"`
	Restored    bool   `json:"restored,omitempty"`
	// Interactive marks the persistent Shell buffer (Bred Shell mode) as
	// opposed to a one-shot shell/compile output view. Busy is per-command
	// execution state while Running tracks the live persistent process;
	// CommandExit is the last completed command's exit status. None of these
	// are persisted to restore files.
	Interactive bool `json:"interactive,omitempty"`
	Busy        bool `json:"busy,omitempty"`
	CommandExit *int `json:"command_exit_code,omitempty"`
	// Edited is live transient edit metadata: true after the user mutates the
	// editable output buffer text (apply/key/type), false after rerun/restore.
	// It is never persisted and never marks a file dirty.
	Edited bool `json:"edited,omitempty"`

	DiagnosticCount      int               `json:"diagnostic_count"`
	DiagnosticIndex      int               `json:"diagnostic_index"`
	DiagnosticLimit      int               `json:"diagnostic_limit"`
	DiagnosticsTruncated bool              `json:"diagnostics_truncated,omitempty"`
	Diagnostics          []shellDiagnostic `json:"diagnostics,omitempty"`

	lines      []string
	runID      uint64
	cancel     chan struct{}
	cancelSent bool
	diagParsed bool
	// buf holds the editable buffer state (text, point, mark, undo/redo) for
	// this output view (todo 154). It is never a member of SliceCore.Buffers,
	// so canonical .state/.frame and restore files never include output text.
	buf *Buffer
	// spool holds the full rendered output file for non-interactive
	// shell/compile views (0600 transient temp file, never persisted). apt and
	// interactive shell output retain the bounded in-memory lines/buf path.
	spool *shellSpool
	// pty is the live PTY master for a running shell/compile output view.
	ptyMu sync.Mutex
	pty   *os.File
	// Read-only point/mark navigation state for non-interactive output spools
	// (no in-memory Buffer/undo; line/col index into the spool transcript).
	roPointLine  int
	roPointCol   int
	roFollowEnd  bool
	roHasMark    bool
	roMarkLine   int
	roMarkCol    int
	roMarkActive bool
	// streamSuffix accumulates output appended since the last user text edit
	// so undo/redo can preserve streamed output appended after the edit.
	streamSuffix string
	// gen advances on actual visible output/status/diagnostic/content changes;
	// copyLines/textCache cache legacy lines[]/text snapshots keyed by gen.
	gen          uint64
	copyGen      uint64
	copyLines    []string
	textCache    string
	textCacheGen uint64
	textReady    bool

	// Persistent interactive shell process/input/history state (never
	// serialized or persisted; history entries stay live-only and are never
	// logged).
	stdin        io.WriteCloser
	shellPID     int
	markerSeq    uint64
	activeMarker uint64
	pendingOut   string
	history      []string
	historyIndex int
	historyDraft string
}

func (o *shellViewState) lineCount() int {
	if o == nil {
		return 1
	}
	if o.spool != nil {
		return o.spool.lineCount()
	}
	if len(o.lines) == 0 {
		return 1
	}
	return len(o.lines)
}

func (o *shellViewState) lineAt(i int) string {
	if o == nil || i < 0 {
		return ""
	}
	if o.spool != nil {
		return o.spool.lineAt(i)
	}
	if i >= len(o.lines) {
		return ""
	}
	return o.lines[i]
}

func (o *shellViewState) linesCopy() []string {
	if o == nil {
		return []string{""}
	}
	if o.spool != nil {
		return o.spool.linesCopy()
	}
	if len(o.lines) == 0 {
		return []string{""}
	}
	out := make([]string, len(o.lines))
	copy(out, o.lines)
	return out
}

func (o *shellViewState) touch() {
	if o != nil {
		o.gen++
	}
}

func (o *shellViewState) contentVersion() uint64 {
	if o == nil {
		return 0
	}
	return o.gen
}

// linesSnapshot returns a cached immutable lines[] copy for legacy view
// encodings, rebuilt only when the output content actually changes.
func (o *shellViewState) linesSnapshot() []string {
	if o == nil {
		return []string{""}
	}
	if o.copyLines == nil || o.copyGen != o.gen {
		o.copyLines = o.linesCopy()
		o.copyGen = o.gen
	}
	return o.copyLines
}

// shellMaxBufferBytes bounds the editable output buffer after user edits /
// shell output appends. Stream output itself is capped at shellMaxOutputBytes;
// user edits may grow the transient buffer only up to this bound.
const shellMaxBufferBytes = 256 << 10

// bufferName returns the transient editable buffer display name. It is never
// a filesystem path and never persisted.
func (o *shellViewState) bufferName() string {
	if o.Command != "" {
		return shellTitleFor(o.Kind, o.Command)
	}
	return restoredShellTitle(o.Kind)
}

// linesText returns the current output text (lines joined with newlines).
func (o *shellViewState) linesText() string {
	if o == nil {
		return ""
	}
	if o.spool != nil {
		return o.spool.text()
	}
	if len(o.lines) == 0 {
		return ""
	}
	return strings.Join(o.lines, "\n")
}

// textSnapshot returns a cached legacy full-text snapshot keyed by gen.
func (o *shellViewState) textSnapshot() string {
	if o == nil {
		return ""
	}
	if !o.textReady || o.textCacheGen != o.gen {
		o.textCache = o.linesText()
		o.textCacheGen = o.gen
		o.textReady = true
	}
	return o.textCache
}

// ensureBuf returns the editable Buffer backing this output view, creating it
// from the current lines when needed. It is transient and never registered in
// SliceCore.Buffers.
func (o *shellViewState) ensureBuf() *Buffer {
	if o == nil {
		return nil
	}
	name := o.bufferName()
	if o.buf == nil {
		text := o.linesText()
		o.buf = &Buffer{
			Name: name, Text: text, Mode: "text", Transient: true,
			lineStarts: buildLineStarts(text), textGen: 1,
		}
		return o.buf
	}
	o.buf.Transient = true
	o.buf.Modified = false
	if o.buf.Name != name {
		o.buf.Name = name
	}
	return o.buf
}

// resetEditable starts a fresh transient editable buffer state (rerun/restore
// or initial run): text from lines, point 0, no mark, empty undo/redo.
func (o *shellViewState) resetEditable() {
	if o == nil {
		return
	}
	text := o.linesText()
	o.buf = &Buffer{
		Name: o.bufferName(), Text: text, Mode: "text", Transient: true,
		lineStarts: buildLineStarts(text), textGen: 1,
	}
	o.streamSuffix = ""
	o.Edited = false
	o.textReady = false
	o.copyLines = nil
}

// syncBufFromLines makes the editable buffer text match the authoritative
// lines while preserving point/mark/undo (used defensively before an edit).
func (o *shellViewState) syncBufFromLines() *Buffer {
	b := o.ensureBuf()
	if b == nil {
		return nil
	}
	text := o.linesText()
	if b.text() != text {
		b.setText(text)
		if b.Point > len(text) {
			b.Point = len(text)
		}
		if b.HasMark && b.Mark > len(text) {
			b.Mark = len(text)
		}
		b.invalidatePointCache()
	}
	b.Modified = false
	b.Transient = true
	return b
}

// appendBufferTextRaw appends s at the end of b without pushing undo or
// marking modified (stream output append), preserving point/mark.
func appendBufferTextRaw(b *Buffer, s string) {
	if b == nil || s == "" {
		return
	}
	oldLen := len(b.text())
	next := b.text() + s
	b.replaceTextRange(oldLen, oldLen, s, next)
}

// commitEditableText publishes an accepted user edit from buf back into the
// output lines metadata. textChanged drives content generation/edited state;
// point/mark-only changes never bump content_revision or Edited.
func (o *shellViewState) commitEditableText(textChanged bool) {
	b := o.buf
	if o == nil || b == nil {
		return
	}
	if b.Point < 0 {
		b.Point = 0
	}
	if b.Point > len(b.text()) {
		b.Point = len(b.text())
	}
	if b.HasMark {
		if b.Mark < 0 {
			b.Mark = 0
		}
		if b.Mark > len(b.text()) {
			b.Mark = len(b.text())
		}
	}
	b.Modified = false
	b.Transient = true
	if !textChanged {
		return
	}
	lines := splitContentLines(b.text())
	if len(lines) == 0 {
		lines = []string{""}
	}
	o.lines = lines
	o.textReady = false
	o.copyLines = nil
	o.Edited = true
	o.streamSuffix = ""
	b.StreamSuffixLen = 0
	o.touch()
}

// viewBuffer builds the standard editable viewBuffer shape for this output
// view (point/mark/selection endpoints). windowed omits full text like
// editable views; legacy exposes the cached text snapshot.
func (o *shellViewState) viewBuffer(windowed bool, name string) *viewBuffer {
	b := o.ensureBuf()
	if b == nil {
		return nil
	}
	if name != "" && b.Name != name {
		b.Name = name
	}
	var mark *int
	if b.HasMark {
		m := b.Mark
		mark = &m
	}
	vb := &viewBuffer{
		Name: b.Name, ID: b.ID, Mode: b.Mode, Modified: false,
		Overwrite: b.Overwrite,
		Point:     b.Point, Mark: mark, MarkActive: b.HasMark && b.MarkActive,
	}
	if windowed {
		vb.omitText = true
		vb.FirstLine = bufferFirstLineForMode(b)
	} else {
		vb.Text = o.textSnapshot()
	}
	return vb
}

func (o *shellViewState) appendOutput(chunk string) {
	if o == nil || chunk == "" {
		return
	}
	if o.spool != nil {
		o.spool.write([]byte(chunk))
		o.touch()
		return
	}
	if o.buf != nil {
		avail := shellMaxBufferBytes - len(o.buf.text())
		if avail <= 0 {
			o.Truncated = true
			return
		}
		if len(chunk) > avail {
			chunk = chunk[:avail]
			o.Truncated = true
		}
	}
	if len(o.lines) == 0 {
		o.lines = []string{""}
	}
	start := 0
	for i := 0; i < len(chunk); i++ {
		if chunk[i] == '\n' {
			o.lines[len(o.lines)-1] += chunk[start:i]
			o.lines = append(o.lines, "")
			start = i + 1
		}
	}
	if start < len(chunk) {
		o.lines[len(o.lines)-1] += chunk[start:]
	}
	if o.buf != nil {
		appendBufferTextRaw(o.buf, chunk)
		o.streamSuffix += chunk
		o.buf.StreamSuffixLen = len(o.streamSuffix)
	}
	o.touch()
}

func (o *shellViewState) appendLine(line string) {
	if o == nil {
		return
	}
	if o.spool != nil {
		o.spool.appendRenderedLine(line)
		o.touch()
		return
	}
	if len(o.lines) == 0 {
		o.lines = []string{line}
		if o.buf != nil {
			appendBufferTextRaw(o.buf, line)
			o.streamSuffix += line
			o.buf.StreamSuffixLen = len(o.streamSuffix)
		}
		o.touch()
		return
	}
	o.lines = append(o.lines, line)
	if o.buf != nil {
		delta := "\n" + line
		appendBufferTextRaw(o.buf, delta)
		o.streamSuffix += delta
		o.buf.StreamSuffixLen = len(o.streamSuffix)
	}
	o.touch()
}

type shellEvent struct {
	runID     uint64
	viewID    string
	kind      string // "output" | "done"
	data      string
	truncated bool
	status    string
	exitCode  *int
	errMsg    string
}

// shellOutputWriter bounds combined stdout/stderr bytes and forwards accepted
// chunks to the serialized service loop without ever blocking on snapshots.
type shellOutputWriter struct {
	mu        sync.Mutex
	svc       *contextService
	runID     uint64
	viewID    string
	remaining int
	truncated bool
}

func (w *shellOutputWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	take := p
	sendTrunc := false
	if w.remaining <= 0 {
		if !w.truncated {
			w.truncated = true
			sendTrunc = true
		}
		if sendTrunc {
			w.svc.sendShellEvent(shellEvent{
				runID: w.runID, viewID: w.viewID, kind: "output", truncated: true,
			})
		}
		return len(p), nil
	}
	if len(take) > w.remaining {
		take = take[:w.remaining]
		w.remaining = 0
		if !w.truncated {
			w.truncated = true
			sendTrunc = true
		}
	} else {
		w.remaining -= len(take)
	}
	if len(take) > 0 || sendTrunc {
		data := string(append([]byte(nil), take...))
		w.svc.sendShellEvent(shellEvent{
			runID: w.runID, viewID: w.viewID, kind: "output",
			data: data, truncated: sendTrunc,
		})
	}
	// Always report the full write consumed so the child never blocks on a
	// full pipe after the output cap is reached.
	return len(p), nil
}

func shellTitleFor(surface, command string) string {
	if isAptSurface(surface) {
		return aptTitleFor(surface, command)
	}
	prefix := "Shell: "
	if surface == shellSurfaceCompile {
		prefix = "Compile: "
	}
	var b strings.Builder
	for _, r := range command {
		if r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
		if b.Len() >= 160 {
			break
		}
	}
	return prefix + b.String()
}

// findShellOutputView resolves the reusable output buffer for a run of the
// same surface+command (Bred shellOrSpawn1's SC: <command> match). Restored
// output placeholders never match because their command is cleared. A matching
// running view is returned first so the caller can reject with the Bred
// "Command already running" no-mutation conflict instead of reusing/duplicating.
func (vm *viewManager) findShellOutputView(surface, command string) *serviceViewRec {
	if vm == nil || command == "" {
		return nil
	}
	var idle *serviceViewRec
	for _, rec := range vm.views {
		if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil ||
			rec.Output.Interactive {
			continue
		}
		if rec.Surface != surface || rec.Output.Restored ||
			rec.Output.Command != command {
			continue
		}
		if rec.Output.Running {
			return rec
		}
		if idle == nil {
			idle = rec
		}
	}
	return idle
}

// placeShellOutputView installs viewID in the active/focused pane by replacing
// that pane's current view in place (Bred shellOrSpawn1 Pane.setBuf), without
// adding an area tab or split. The previous view stays live in the ring/views.
// There is always a single live area layout root with no tab bar.
func (s *contextService) placeShellOutputView(viewID string) bool {
	if s == nil || s.vm == nil || s.vm.byID[viewID] == nil {
		return false
	}
	p := s.vm.activePaneState()
	if p == nil {
		// Defensive legacy/no-root edge: install the single implicit layout
		// record/pane, then place the output there (never a new tab).
		s.vm.installImplicitTab()
		p = s.vm.activePaneState()
		if p == nil {
			return false
		}
	}
	return s.vm.replaceActiveView(s.core, p, viewID, true)
}

func shellEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, item := range env {
		name := item
		if i := strings.IndexByte(item, '='); i >= 0 {
			name = item[:i]
		}
		up := strings.ToUpper(name)
		if strings.HasPrefix(up, "TRICH_") ||
			strings.Contains(up, "TOKEN") ||
			strings.Contains(up, "SECRET") ||
			strings.Contains(up, "PASSWORD") ||
			strings.Contains(up, "PASSWD") ||
			strings.Contains(up, "CREDENTIAL") ||
			strings.Contains(up, "API_KEY") ||
			strings.Contains(up, "PRIVATE_KEY") {
			continue
		}
		out = append(out, item)
	}
	return out
}

func redactShellError(msg, secret string) string {
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "[redacted]")
	}
	if len(msg) > 240 {
		msg = msg[:240]
	}
	return msg
}

func (s *contextService) shellRoot() string {
	if s.core != nil && s.core.WorkRoot != "" {
		return s.core.WorkRoot
	}
	return "."
}

func normalizeShellCwd(root, raw string) (string, error) {
	if raw == "" {
		return ".", nil
	}
	if !pathAttemptOK(raw) {
		return "", fmt.Errorf("invalid cwd")
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(raw)))
	if clean == "." || clean == "" {
		return ".", nil
	}
	full := resolveWorkPath(root, clean)
	fi, err := os.Stat(full)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
			return "", fmt.Errorf("cwd is not a directory: %s", TruncBytes(clean, 120))
		}
		if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
			return "", fmt.Errorf("cwd permission denied: %s", TruncBytes(clean, 120))
		}
		return "", fmt.Errorf("cwd is not accessible: %s", TruncBytes(clean, 120))
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("cwd is not a directory: %s", TruncBytes(clean, 120))
	}
	return clean, nil
}

// selectedShellCwd picks the focused editable file's directory (workspace-
// confined), else the workspace root.
func (s *contextService) selectedShellCwd() string {
	root := s.shellRoot()
	if s.vm == nil || s.vm.focus == "" || s.core == nil {
		return "."
	}
	rec := s.vm.byID[s.vm.focus]
	if rec == nil {
		return "."
	}
	if rec.Kind == viewKindEditable {
		for _, b := range s.core.Buffers {
			if b.ID == rec.BufferID {
				dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(b.Name)))
				if dir == "." || dir == "" {
					return "."
				}
				if c, err := normalizeShellCwd(root, dir); err == nil {
					return c
				}
				return "."
			}
		}
	}
	return "."
}

func (s *contextService) shellRunningCount() int {
	if s.vm == nil {
		return 0
	}
	n := 0
	for _, rec := range s.vm.views {
		if rec != nil && rec.Kind == viewKindOutput && rec.Output != nil && rec.Output.Running {
			n++
		}
	}
	return n
}

func (s *contextService) sendShellEvent(ev shellEvent) {
	if s == nil {
		return
	}
	select {
	case s.shellEvents <- ev:
	case <-s.stopCh:
	}
}

func killShellProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}

func (o *shellViewState) closeSpool() {
	if o == nil {
		return
	}
	if o.spool != nil {
		o.spool.close()
		o.spool = nil
	}
}

func (o *shellViewState) setPTY(f *os.File) {
	if o == nil {
		return
	}
	o.ptyMu.Lock()
	o.pty = f
	o.ptyMu.Unlock()
}

func (o *shellViewState) writePTY(data []byte) error {
	if o == nil {
		return fmt.Errorf("no output view")
	}
	o.ptyMu.Lock()
	defer o.ptyMu.Unlock()
	if o.pty == nil {
		return fmt.Errorf("command stdin is closed")
	}
	_, err := o.pty.Write(data)
	return err
}

func (o *shellViewState) closePTYFile(f *os.File) {
	if f == nil {
		return
	}
	o.ptyMu.Lock()
	if o.pty == f {
		o.pty = nil
	}
	o.ptyMu.Unlock()
	_ = f.Close()
}

func (s *contextService) prepareShellView(rec *serviceViewRec, command, cwd string, timeoutMs int) chan struct{} {
	cancel := make(chan struct{})
	s.nextShellRun++
	runID := s.nextShellRun
	out := rec.Output
	out.closeSpool()
	out.setPTY(nil)
	out.Kind = rec.Surface
	out.Command = command
	out.Interactive = false
	out.Busy = false
	out.CommandExit = nil
	out.Cwd = cwd
	rec.currentDir = cwd
	out.Status = shellStatusRunning
	out.ExitCode = nil
	out.Running = true
	out.Truncated = false
	out.OutputBytes = 0
	out.OutputLimit = int(shellSpoolMaxBytes)
	out.TimeoutMs = timeoutMs
	out.Error = ""
	out.Restored = false
	out.Edited = false
	out.lines = nil
	out.buf = nil
	out.streamSuffix = ""
	out.textReady = false
	out.copyLines = nil
	out.resetDiagnostics()
	out.runID = runID
	out.cancel = cancel
	out.cancelSent = false
	out.touch()
	rec.Title = shellTitleFor(rec.Surface, command)
	// Each new/rerun run starts at the top of its output. Shell follows the
	// tail immediately (point at end tracks new output); compile stays at the
	// top so the first output is visible and only follows after an explicit
	// scroll to the end.
	if s.vm != nil && isShellRunSurface(rec.Surface) {
		for _, p := range s.vm.allPanes() {
			if p != nil && p.View == rec.ID {
				p.ScrollX = 0
				p.ScrollY = 0
				p.codeFollowInit = true
				p.codeFollowBottom = rec.Surface != shellSurfaceCompile
				p.codeOverscroll = false
			}
		}
	}

	spool, spoolErr := newShellSpool(shellSpoolMaxBytes, "$ "+command+"\n")
	if spoolErr != nil {
		out.Running = false
		out.Status = shellStatusError
		out.Error = redactShellError("shell output spool unavailable", s.authToken)
		viewID := rec.ID
		s.shellWG.Add(1)
		go func() {
			defer s.shellWG.Done()
			s.sendShellEvent(shellEvent{
				runID: runID, viewID: viewID, kind: "done",
				status: shellStatusError,
				errMsg: redactShellError("shell output spool unavailable", s.authToken),
			})
		}()
		return cancel
	}
	out.spool = spool
	out.navReset(rec.Surface == shellSurfaceShell)

	root := s.shellRoot()
	dir := cwd
	if dir == "" || dir == "." {
		dir = root
	}
	if !filepath.IsAbs(filepath.FromSlash(dir)) {
		dir = resolveWorkPath(root, dir)
	}
	master, slave, ptyErr := openShellPTY(shellPTYRows, shellPTYCols)
	if ptyErr != nil {
		out.Running = false
		out.Status = shellStatusError
		out.Error = redactShellError(ptyErr.Error(), s.authToken)
		viewID := rec.ID
		s.shellWG.Add(1)
		go func() {
			defer s.shellWG.Done()
			s.sendShellEvent(shellEvent{
				runID: runID, viewID: viewID, kind: "done",
				status: shellStatusError,
				errMsg: redactShellError(ptyErr.Error(), s.authToken),
			})
		}()
		return cancel
	}
	out.setPTY(master)
	viewID := rec.ID
	s.shellWG.Add(1)
	go func() {
		defer s.shellWG.Done()
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Dir = dir
		cmd.Env = shellEnvPTY()
		cmd.Stdin = slave
		cmd.Stdout = slave
		cmd.Stderr = slave
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
		if err := cmd.Start(); err != nil {
			_ = slave.Close()
			out.closePTYFile(master)
			s.sendShellEvent(shellEvent{
				runID: runID, viewID: viewID, kind: "done",
				status: shellStatusError,
				errMsg: redactShellError(err.Error(), s.authToken),
			})
			return
		}
		_ = slave.Close()
		readDone := make(chan struct{})
		go func() {
			defer close(readDone)
			buf := make([]byte, 32*1024)
			for {
				n, err := master.Read(buf)
				if n > 0 {
					chunk := string(append([]byte(nil), buf[:n]...))
					s.sendShellEvent(shellEvent{
						runID: runID, viewID: viewID, kind: "output", data: chunk,
					})
				}
				if err != nil {
					return
				}
			}
		}()
		waitCh := make(chan error, 1)
		go func() { waitCh <- cmd.Wait() }()
		// timeoutMs <= 0 means no timeout (Bred scib buffers run until exit
		// or interrupt). An overflowed duration also means no practical cap.
		var timer *time.Timer
		var timerC <-chan time.Time
		if timeoutMs > 0 {
			if d := time.Duration(timeoutMs) * time.Millisecond; d > 0 {
				timer = time.NewTimer(d)
				defer timer.Stop()
				timerC = timer.C
			}
		}
		timedOut := false
		interrupted := false
		var waitErr error
		select {
		case waitErr = <-waitCh:
		case <-timerC:
			timedOut = true
			killShellProcessGroup(cmd)
			waitErr = <-waitCh
		case <-cancel:
			interrupted = true
			killShellProcessGroup(cmd)
			waitErr = <-waitCh
		case <-s.stopCh:
			interrupted = true
			killShellProcessGroup(cmd)
			waitErr = <-waitCh
		}
		// Drain pending PTY output. A background descendant can keep the
		// slave open after the shell exits; bound the drain then drop the
		// master so shell completion is never blocked by a stray child.
		select {
		case <-readDone:
		case <-time.After(100 * time.Millisecond):
			_ = master.Close()
			<-readDone
		}
		out.closePTYFile(master)
		status := shellStatusExited
		if timedOut {
			status = shellStatusTimedOut
		} else if interrupted {
			status = shellStatusInterrupted
		}
		code := -1
		if cmd.ProcessState != nil {
			if c := cmd.ProcessState.ExitCode(); c >= 0 {
				code = c
			}
		}
		_ = waitErr
		ev := shellEvent{
			runID: runID, viewID: viewID, kind: "done",
			status: status, exitCode: &code,
		}
		if status == shellStatusError {
			ev.errMsg = redactShellError("shell spawn failed", s.authToken)
		}
		s.sendShellEvent(ev)
	}()
	return cancel
}

func (s *contextService) handleShellRun(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "run"
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "shell-run action must be a string", audit, nil)
			return
		}
		action = v.Str
	}
	if action != "run" && action != "rerun" {
		s.respondError(id, "invalid_request",
			"shell-run action must be run or rerun", audit, nil)
		return
	}
	surface := shellSurfaceShell
	if v := jsonGet(req, "surface"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != shellSurfaceShell && v.Str != shellSurfaceCompile) {
			s.respondError(id, "invalid_request",
				"shell-run surface must be shell or compile", audit, nil)
			return
		}
		surface = v.Str
	}
	timeoutMs := 0
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			s.respondError(id, "invalid_request",
				"timeout_ms must be a positive integer", audit, nil)
			return
		}
		timeoutMs = n
	}

	if action == "rerun" {
		viewVal := jsonGet(req, "view")
		if viewVal == nil || viewVal.Kind != JSONString || viewVal.Str == "" {
			s.respondError(id, "invalid_request", "rerun needs a view", audit, nil)
			return
		}
		rec := s.vm.byID[viewVal.Str]
		if rec == nil {
			s.respondError(id, "view_not_found", "unknown view: "+viewVal.Str, audit, nil)
			return
		}
		if rec.Kind != viewKindOutput || rec.Output == nil ||
			!isShellRunSurface(rec.Surface) || !isShellRunSurface(rec.Output.Kind) {
			s.respondError(id, "invalid_request", "view is not a shell/compile output view: "+rec.ID, audit, nil)
			return
		}
		if rec.Output.Interactive {
			if rec.Output.Running {
				s.respondError(id, "event_failed", "Command already running", audit,
					map[string]any{"view_id": rec.ID, "status": rec.Output.Status, "no_mutation": true})
				return
			}
			cwd := rec.Output.Cwd
			if c, err := normalizeInteractiveCwd(s.shellRoot(), cwd); err == nil {
				cwd = c
			}
			if err := s.startInteractiveShell(rec, cwd, true); err != nil {
				s.respondError(id, "event_failed", err.Error(), audit,
					map[string]any{"view_id": rec.ID, "no_mutation": true})
				return
			}
			s.placeShellOutputView(rec.ID)
			s.seq++
			snap := s.makeSnapshot(audit)
			s.respond(id, map[string]any{
				"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
				"shell": rec.Output, "rerun": true,
			}, audit)
			s.publish(snap)
			return
		}
		if rec.Output.Running {
			s.respondError(id, "event_failed", "command is still running", audit,
				map[string]any{"view_id": rec.ID, "status": rec.Output.Status})
			return
		}
		if rec.Output.Command == "" {
			s.respondError(id, "invalid_request", "no command to rerun", audit,
				map[string]any{"view_id": rec.ID, "restored": rec.Output.Restored})
			return
		}
		if s.shellRunningCount() >= shellMaxRunning {
			s.respondError(id, "event_failed",
				fmt.Sprintf("too many running shell commands (max %d)", shellMaxRunning), audit, nil)
			return
		}
		if timeoutMs == 0 {
			timeoutMs = rec.Output.TimeoutMs
			if timeoutMs < 0 {
				timeoutMs = 0
			}
		}
		cwd := s.viewCurrentDirAttempt(rec)
		if cwd == "" {
			cwd = s.selectedShellCwd()
		}
		if c, err := normalizeShellCwd(s.shellRoot(), cwd); err == nil {
			cwd = c
		}
		rec.currentDir = cwd
		rec.Output.Kind = rec.Surface
		s.prepareShellView(rec, rec.Output.Command, cwd, timeoutMs)
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
			"shell": rec.Output, "rerun": true,
		}
		s.respond(id, fields, audit)
		s.publish(snap)
		return
	}

	source, srcErr := shellRunSourceFrom(req)
	if srcErr != "" {
		s.respondError(id, "invalid_request", srcErr, audit, nil)
		return
	}
	var command, cwd string
	if source == shellSourceCommand {
		cmdVal := jsonGet(req, "command")
		if cmdVal == nil || cmdVal.Kind != JSONString {
			s.respondError(id, "invalid_request", "shell-run needs a string command", audit, nil)
			return
		}
		command = cmdVal.Str
		if strings.ContainsRune(command, 0) {
			s.respondError(id, "invalid_request", "shell command contains NUL", audit, nil)
			return
		}
		if strings.TrimSpace(command) == "" {
			s.respondError(id, "invalid_request", "shell command must not be empty", audit, nil)
			return
		}
		if len(command) > shellMaxCommandBytes {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("shell command is too long (max %d bytes)", shellMaxCommandBytes), audit, nil)
			return
		}
		base, _, baseCode, baseMsg := s.requestCurrentDirBase(req)
		if baseCode != "" {
			s.respondError(id, baseCode, baseMsg, audit, nil)
			return
		}
		cwd = base
	} else {
		var srcRec *serviceViewRec
		var code, msg string
		command, cwd, srcRec, code, msg = s.resolveShellRunSource(req, source)
		if msg != "" {
			if code == "read_only_view" && srcRec != nil {
				s.respondReadOnlyView(id, audit, srcRec, "shell-run "+source)
			} else {
				s.respondError(id, code, msg, audit, nil)
			}
			return
		}
		if strings.ContainsRune(command, 0) {
			s.respondError(id, "invalid_request", "shell command contains NUL", audit, nil)
			return
		}
		if len(command) > shellMaxCommandBytes {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("shell command is too long (max %d bytes)", shellMaxCommandBytes), audit, nil)
			return
		}
	}
	if v := jsonGet(req, "cwd"); v != nil && v.Kind != JSONNull {
		s.respondError(id, "invalid_request",
			"shell-run uses the owning buffer's current directory; command cwd overrides are not supported",
			audit, map[string]any{"no_mutation": true})
		return
	}
	// Same surface+command reuses its existing output buffer (Bred
	// shellOrSpawn1/Pane.setBuf); a still-running match rejects with a
	// structured no-mutation conflict before the concurrency bound/spawn.
	rec := s.vm.findShellOutputView(surface, command)
	if rec != nil && rec.Output.Running {
		s.respondError(id, "event_failed", "Command already running", audit,
			map[string]any{
				"view_id": rec.ID, "status": rec.Output.Status,
				"no_mutation": true,
			})
		return
	}
	if s.shellRunningCount() >= shellMaxRunning {
		s.respondError(id, "event_failed",
			fmt.Sprintf("too many running shell commands (max %d)", shellMaxRunning), audit, nil)
		return
	}
	if rec == nil {
		rec = s.vm.newView(viewKindOutput, surface, shellTitleFor(surface, command))
		rec.Output = &shellViewState{
			Kind: surface, OutputLimit: int(shellSpoolMaxBytes), TimeoutMs: timeoutMs,
		}
	}
	rec.currentDir = cwd
	if rec.Output == nil {
		rec.Output = &shellViewState{
			Kind: surface, OutputLimit: int(shellSpoolMaxBytes), TimeoutMs: timeoutMs,
		}
	}
	rec.Output.Kind = surface
	s.placeShellOutputView(rec.ID)
	s.prepareShellView(rec, command, cwd, timeoutMs)
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"shell": rec.Output,
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handleShellStdin(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "view must be a string", audit, nil)
			return
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			s.respondError(id, "view_not_found", "unknown view: "+v.Str, audit, nil)
			return
		}
	} else if s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	}
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		s.respondError(id, "invalid_request", "no focused shell/compile output view", audit, nil)
		return
	}
	out := rec.Output
	if out.Interactive {
		s.respondError(id, "invalid_request", "shell-stdin targets one-shot shell/compile output", audit,
			map[string]any{"view_id": rec.ID, "no_mutation": true})
		return
	}
	if !out.Running {
		s.respondError(id, "event_failed", "command is not running", audit,
			map[string]any{"view_id": rec.ID, "status": out.Status, "no_mutation": true})
		return
	}
	dataVal := jsonGet(req, "data")
	if dataVal == nil || dataVal.Kind != JSONString {
		s.respondError(id, "invalid_request", "shell-stdin needs a string data", audit,
			map[string]any{"view_id": rec.ID, "no_mutation": true})
		return
	}
	data := dataVal.Str
	if len(data) == 0 {
		s.respondError(id, "invalid_request", "shell-stdin data must not be empty", audit,
			map[string]any{"view_id": rec.ID, "no_mutation": true})
		return
	}
	if len(data) > shellMaxStdinBytes {
		s.respondError(id, "invalid_request",
			fmt.Sprintf("shell-stdin data is too long (max %d bytes)", shellMaxStdinBytes),
			audit, map[string]any{"view_id": rec.ID, "no_mutation": true})
		return
	}
	if err := out.writePTY([]byte(data)); err != nil {
		s.respondError(id, "event_failed", "command stdin is closed", audit,
			map[string]any{"view_id": rec.ID, "no_mutation": true})
		return
	}
	s.respond(id, map[string]any{
		"ok": true, "view_id": rec.ID, "bytes": len(data),
	}, audit)
}

func (s *contextService) handleShellInterrupt(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "view must be a string", audit, nil)
			return
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			s.respondError(id, "view_not_found", "unknown view: "+v.Str, audit, nil)
			return
		}
	} else if s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	}
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		s.respondError(id, "invalid_request", "no focused shell/compile output view", audit, nil)
		return
	}
	if rec.Output.Interactive {
		if !rec.Output.Running {
			s.respondError(id, "event_failed", "Process has exited", audit,
				map[string]any{"view_id": rec.ID, "status": rec.Output.Status,
					"no_mutation": true})
			return
		}
		if !rec.Output.Busy {
			s.respondError(id, "event_failed", "command is not running", audit,
				map[string]any{"view_id": rec.ID, "status": rec.Output.Status,
					"no_mutation": true})
			return
		}
		s.interruptInteractiveShell(rec)
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
			"interrupted": true, "shell": rec.Output,
		}, audit)
		s.publish(snap)
		return
	}
	if !rec.Output.Running {
		s.respondError(id, "event_failed", "command is not running", audit,
			map[string]any{"view_id": rec.ID, "status": rec.Output.Status})
		return
	}
	if rec.Output.cancel != nil && !rec.Output.cancelSent {
		rec.Output.cancelSent = true
		close(rec.Output.cancel)
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"interrupted": true, "shell": rec.Output,
	}, audit)
	s.publish(snap)
}

func (s *contextService) handleShellEvent(ev shellEvent) {
	if s == nil || s.vm == nil {
		return
	}
	rec := s.vm.byID[ev.viewID]
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		return
	}
	out := rec.Output
	if out.runID != ev.runID {
		return
	}
	audit := &auditMeta{Source: "shell", Actor: "shell"}
	if out.Interactive {
		s.handleInteractiveShellEvent(rec, ev, audit)
		return
	}
	switch ev.kind {
	case "output":
		if isAptSurface(rec.Surface) {
			ev.data = sanitizeAptOutputChunk(ev.data, s.authToken)
		}
		if out.Truncated == false && ev.truncated {
			out.Truncated = true
		}
		// Invalidate the lazy diagnostic index/list until output settles (or is
		// parsed on demand during navigation).
		out.diagParsed = false
		out.Diagnostics = nil
		out.DiagnosticsTruncated = false
		out.DiagnosticCount = 0
		out.DiagnosticIndex = -1
		if ev.data != "" {
			if out.spool != nil {
				out.spool.write([]byte(ev.data))
				out.OutputBytes = int(out.spool.byteCount())
				if out.spool.isTruncated() {
					out.Truncated = true
				}
			} else {
				out.appendOutput(ev.data)
				out.OutputBytes += len(ev.data)
			}
			if out.OutputBytes > out.OutputLimit && out.OutputLimit > 0 {
				out.OutputBytes = out.OutputLimit
				out.Truncated = true
			}
			if isShellRunSurface(rec.Surface) {
				out.navAfterOutputChange()
			}
		}
		out.touch()
		s.seq++
		snap := s.makeSnapshot(audit)
		s.publish(snap)
	case "done":
		out.Running = false
		out.Status = ev.status
		out.ExitCode = ev.exitCode
		if ev.errMsg != "" {
			out.Error = ev.errMsg
		}
		out.cancel = nil
		out.cancelSent = false
		if ev.status == shellStatusError {
			out.ExitCode = nil
		}
		if out.Truncated {
			out.appendLine(fmt.Sprintf("[output truncated at %d bytes]", out.OutputLimit))
		}
		if rec.Surface == shellSurfaceCompile || out.Kind == shellSurfaceCompile {
			if out.ExitCode != nil {
				out.appendLine(fmt.Sprintf("### Compile exit with %d", *out.ExitCode))
			} else {
				out.appendLine("### Compile " + out.Status)
			}
		}
		if isShellRunSurface(rec.Surface) {
			out.navAfterOutputChange()
		}
		if !isAptSurface(rec.Surface) {
			out.ensureDiagnostics(s.shellRoot(), s.authToken)
		}
		out.touch()
		s.seq++
		snap := s.makeSnapshot(audit)
		s.publish(snap)
	}
}

func outputEditableSurface(rec *serviceViewRec) bool {
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil {
		return false
	}
	return rec.Output.Interactive || isAptSurface(rec.Surface) || isAptSurface(rec.Output.Kind)
}

func restoredShellTitle(surface string) string {
	if surface == shellSurfaceCompile {
		return "Compile"
	}
	if isAptSurface(surface) {
		return aptDefaultTitle(surface)
	}
	return "Shell"
}

func restoredShellState(surface string) *shellViewState {
	o := &shellViewState{
		Kind: surface, Status: shellStatusRestored, Restored: true,
		OutputLimit: shellMaxOutputBytes, TimeoutMs: 0,
		DiagnosticIndex: -1, DiagnosticLimit: shellDiagMaxCount,
		historyIndex: -1,
		lines:        []string{""}, gen: 1,
	}
	if isAptSurface(surface) {
		o.resetEditable()
	}
	return o
}
