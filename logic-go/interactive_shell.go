package logic

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

/* ------------------------------------------------------------------------- */
/* Persistent interactive Shell buffer (Bred js/shell.mjs + main-shell-run)   */
/*                                                                            */
/* One service-owned persistent /bin/sh process per context (stdin pipe,      */
/* combined stdout/stderr pipe, workspace-confined cwd, filtered child env).  */
/* The buffer is an editable transient output view (surface shell) with an    */
/* explicit interactive marker; one-shot shell-run/compile/apt views retain   */
/* their existing behavior. Commands are written as lines followed by a       */
/* unique control-char-framed completion marker carrying exit status and PWD. */

const (
	interactiveShellPrompt    = "$ "
	interactiveShellMaxHist   = 128
	interactiveShellMaxMarker = 8192
	interactiveShellMarker    = '\x1e'
)

func newInteractiveShellState(cwd string) *shellViewState {
	o := &shellViewState{
		Kind: shellSurfaceShell, Cwd: cwd, Status: shellStatusRunning,
		Running: true, Interactive: true, OutputLimit: shellMaxOutputBytes,
		TimeoutMs: 0, DiagnosticIndex: -1, DiagnosticLimit: shellDiagMaxCount,
		historyIndex: -1,
	}
	o.lines = []string{interactiveShellPrompt}
	o.resetEditable()
	if o.buf != nil {
		o.buf.Point = len(o.buf.Text)
	}
	o.touch()
	return o
}

func (vm *viewManager) findInteractiveShellView() *serviceViewRec {
	if vm == nil {
		return nil
	}
	for _, rec := range vm.views {
		if rec != nil && rec.Kind == viewKindOutput && rec.Output != nil &&
			rec.Output.Interactive {
			return rec
		}
	}
	return nil
}

func (s *contextService) resolveInteractiveShellTarget(req *JsonVal) (*serviceViewRec, string, string) {
	if s == nil || s.vm == nil {
		return nil, "event_failed", "no view manager"
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "view must be a string"
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			return nil, "view_not_found", "unknown view: " + TruncBytes(v.Str, 120)
		}
	} else if s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	} else if p := s.vm.activePaneState(); p != nil && p.View != "" {
		rec = s.vm.byID[p.View]
	}
	if rec == nil || rec.Kind != viewKindOutput || rec.Output == nil ||
		!rec.Output.Interactive {
		return nil, "invalid_request", "no interactive shell view"
	}
	return rec, "", ""
}

func (s *contextService) interactiveShellDir(cwd string) string {
	root := s.shellRoot()
	if cwd == "" || cwd == "." {
		return root
	}
	if !filepath.IsAbs(filepath.FromSlash(cwd)) {
		return resolveWorkPath(root, cwd)
	}
	return filepath.Clean(filepath.FromSlash(cwd))
}

// startInteractiveShell spawns a fresh persistent /bin/sh for rec. The process
// starts before any view state is mutated so spawn failures stay no-mutation.
func (s *contextService) startInteractiveShell(rec *serviceViewRec, cwd string, clear bool) error {
	if rec == nil || rec.Output == nil {
		return fmt.Errorf("interactive shell has no state")
	}
	out := rec.Output
	dir := s.interactiveShellDir(cwd)
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("cwd is not a directory: %s", TruncBytes(cwd, 120))
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		return err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return err
	}
	cmd := exec.Command("/bin/sh")
	cmd.Dir = dir
	env := shellEnv()
	env = append(env, "EMACS=t", "TERM=dumb", "PS1=", "PS2=")
	cmd.Env = env
	cmd.Stdin = inR
	cmd.Stdout = outW
	cmd.Stderr = outW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return fmt.Errorf("%s", redactShellError(err.Error(), s.authToken))
	}
	inR.Close()
	outW.Close()

	s.nextShellRun++
	gen := s.nextShellRun
	if out.stdin != nil {
		_ = out.stdin.Close()
	}
	out.Interactive = true
	out.Kind = shellSurfaceShell
	out.Command = ""
	out.Cwd = cwd
	out.Status = shellStatusRunning
	out.Running = true
	out.Busy = false
	out.CommandExit = nil
	out.ExitCode = nil
	out.Truncated = false
	out.OutputBytes = 0
	out.OutputLimit = shellMaxOutputBytes
	out.TimeoutMs = 0
	out.Error = ""
	out.Restored = false
	out.Edited = false
	out.activeMarker = 0
	out.stdin = inW
	out.shellPID = cmd.Process.Pid
	out.runID = gen
	out.resetDiagnostics()
	if clear {
		out.pendingOut = ""
		out.lines = []string{interactiveShellPrompt}
		out.resetEditable()
		if out.buf != nil {
			out.buf.Point = len(out.buf.Text)
		}
	} else if len(out.lines) == 0 {
		out.lines = []string{interactiveShellPrompt}
		out.resetEditable()
		if out.buf != nil {
			out.buf.Point = len(out.buf.Text)
		}
	}
	if out.historyIndex < -1 {
		out.historyIndex = -1
	}
	out.touch()
	rec.Title = "Shell"
	rec.currentDir = cwd

	viewID := rec.ID
	s.shellWG.Add(1)
	go s.runInteractiveShellProcess(viewID, gen, cmd, outR)
	return nil
}

func (s *contextService) runInteractiveShellProcess(viewID string, gen uint64, cmd *exec.Cmd, outR *os.File) {
	defer s.shellWG.Done()
	defer outR.Close()
	buf := make([]byte, 4096)
	for {
		n, err := outR.Read(buf)
		if n > 0 {
			data := string(append([]byte(nil), buf[:n]...))
			s.sendShellEvent(shellEvent{
				runID: gen, viewID: viewID, kind: "output", data: data,
			})
		}
		if err != nil {
			break
		}
	}
	waitErr := cmd.Wait()
	code := -1
	if cmd.ProcessState != nil {
		if c := cmd.ProcessState.ExitCode(); c >= 0 {
			code = c
		}
	}
	status := shellStatusExited
	_ = waitErr
	s.sendShellEvent(shellEvent{
		runID: gen, viewID: viewID, kind: "interactive-exit",
		status: status, exitCode: &code,
	})
}

func (o *shellViewState) terminateInteractive() bool {
	if o == nil {
		return false
	}
	was := o.Running || o.stdin != nil || o.shellPID > 0
	if o.stdin != nil {
		_ = o.stdin.Close()
		o.stdin = nil
	}
	if o.shellPID > 0 {
		_ = syscall.Kill(-o.shellPID, syscall.SIGKILL)
		o.shellPID = 0
	}
	o.Running = false
	o.Busy = false
	o.activeMarker = 0
	o.pendingOut = ""
	return was
}

func interactiveCwdFromPWD(root, pwd string) (string, bool) {
	if pwd == "" || !pathAttemptOK(pwd) {
		return "", false
	}
	pwdClean := filepath.Clean(filepath.FromSlash(pwd))
	if !filepath.IsAbs(pwdClean) {
		return "", false
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	rootAbs = filepath.Clean(rootAbs)
	if resolved, err := filepath.EvalSymlinks(rootAbs); err == nil {
		rootAbs = resolved
	}
	pwdResolved := pwdClean
	if resolved, err := filepath.EvalSymlinks(pwdClean); err == nil {
		pwdResolved = resolved
	}
	rel, err := filepath.Rel(rootAbs, pwdResolved)
	if err != nil {
		return "", false
	}
	if rel == "." {
		return ".", true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func normalizeInteractiveCwd(root, raw string) (string, error) {
	if raw == "" {
		raw = "."
	}
	if filepath.IsAbs(filepath.FromSlash(raw)) {
		if rel, ok := interactiveCwdFromPWD(root, raw); ok {
			return rel, nil
		}
	}
	return normalizeShellCwd(root, raw)
}

// appendInteractiveOutputData appends command output within the bounded
// transcript limit, appending the truncation marker once when full.
func (s *contextService) appendInteractiveOutputData(out *shellViewState, data string) {
	if out == nil || data == "" {
		return
	}
	limit := out.OutputLimit
	if limit <= 0 {
		limit = shellMaxOutputBytes
		out.OutputLimit = limit
	}
	if out.OutputBytes >= limit {
		if !out.Truncated {
			out.Truncated = true
			out.appendLine(fmt.Sprintf("[output truncated at %d bytes]", limit))
		}
		return
	}
	remaining := limit - out.OutputBytes
	truncated := false
	if len(data) > remaining {
		data = data[:remaining]
		truncated = true
	}
	if data != "" {
		out.appendOutput(data)
		out.OutputBytes += len(data)
	}
	if truncated && !out.Truncated {
		out.Truncated = true
		out.appendLine(fmt.Sprintf("[output truncated at %d bytes]", limit))
	}
	out.touch()
}

func (o *shellViewState) ensureInteractivePrompt() {
	if o == nil {
		return
	}
	prompt := interactiveShellPrompt
	if o.buf == nil {
		o.ensureBuf()
	}
	oldLast := ""
	if len(o.lines) > 0 {
		oldLast = o.lines[len(o.lines)-1]
	}
	var delta string
	if len(o.lines) == 0 {
		o.lines = []string{prompt}
		delta = prompt
	} else if oldLast == "" {
		o.lines[len(o.lines)-1] = prompt
		delta = prompt
	} else {
		o.lines = append(o.lines, prompt)
		delta = "\n" + prompt
	}
	if o.buf != nil {
		appendBufferTextRaw(o.buf, delta)
		o.streamSuffix += delta
		o.buf.StreamSuffixLen = len(o.streamSuffix)
		o.buf.Point = len(o.buf.Text)
		o.buf.invalidatePointCache()
	}
	o.touch()
}

func (o *shellViewState) setInteractiveLastLine(newLast string) {
	if o == nil {
		return
	}
	if len(o.lines) == 0 {
		o.lines = []string{newLast}
	} else {
		o.lines[len(o.lines)-1] = newLast
	}
	text := strings.Join(o.lines, "\n")
	b := o.syncBufFromLines()
	if b != nil {
		if b.text() != text {
			b.setText(text)
		}
		b.Point = len(b.text())
		b.HasMark = false
		b.Mark = 0
		b.MarkActive = false
		b.invalidatePointCache()
	}
	o.streamSuffix = ""
	if b != nil {
		b.StreamSuffixLen = 0
	}
	o.touch()
}

func (s *contextService) completeInteractiveCommand(rec *serviceViewRec, exitCode int, pwd string) {
	if rec == nil || rec.Output == nil {
		return
	}
	out := rec.Output
	code := exitCode
	out.Busy = false
	out.activeMarker = 0
	out.CommandExit = &code
	if cwd, ok := interactiveCwdFromPWD(s.shellRoot(), pwd); ok {
		out.Cwd = cwd
		rec.currentDir = cwd
	}
	out.ensureInteractivePrompt()
}

// flushInteractiveOutput parses bounded command output for the unique
// completion marker; marker bytes are never appended to the transcript.
// Returns true when a matching marker completed the active command.
func (s *contextService) flushInteractiveOutput(rec *serviceViewRec, data string, final bool) bool {
	if rec == nil || rec.Output == nil {
		return false
	}
	out := rec.Output
	if data != "" {
		out.pendingOut += data
	}
	completed := false
	for {
		p := out.pendingOut
		if p == "" {
			break
		}
		idx := strings.IndexByte(p, interactiveShellMarker)
		if idx < 0 {
			s.appendInteractiveOutputData(out, p)
			out.pendingOut = ""
			break
		}
		if idx > 0 {
			s.appendInteractiveOutputData(out, p[:idx])
			out.pendingOut = p[idx:]
			continue
		}
		end := strings.IndexByte(p[1:], interactiveShellMarker)
		if end < 0 {
			if final || len(p) > interactiveShellMaxMarker {
				if len(p) > 1 && !final {
					s.appendInteractiveOutputData(out, p[:1])
					out.pendingOut = p[1:]
					continue
				}
				s.appendInteractiveOutputData(out, p)
				out.pendingOut = ""
			}
			break
		}
		end++
		body := p[1:end]
		rest := p[end+1:]
		if strings.HasPrefix(rest, "\n") {
			rest = rest[1:]
		} else if strings.HasPrefix(rest, "\r\n") {
			rest = rest[2:]
		}
		if strings.HasPrefix(body, "T") {
			parts := strings.SplitN(body[1:], ":", 3)
			if len(parts) == 3 {
				if mid, err := strconv.ParseUint(parts[0], 10, 64); err == nil &&
					mid == out.activeMarker && mid != 0 {
					code, _ := strconv.Atoi(parts[1])
					out.pendingOut = rest
					s.completeInteractiveCommand(rec, code, parts[2])
					completed = true
					continue
				}
			}
		}
		// Not our marker: preserve the byte as ordinary output.
		s.appendInteractiveOutputData(out, p[:1])
		out.pendingOut = p[1:]
	}
	return completed
}

func (s *contextService) handleInteractiveShellEvent(rec *serviceViewRec, ev shellEvent, audit *auditMeta) {
	out := rec.Output
	switch ev.kind {
	case "output":
		completed := s.flushInteractiveOutput(rec, ev.data, false)
		if completed || ev.data != "" {
			out.touch()
			s.seq++
			snap := s.makeSnapshot(audit)
			s.publish(snap)
		}
	case "interactive-exit":
		s.flushInteractiveOutput(rec, "", true)
		wasBusy := out.Busy
		out.Running = false
		out.Busy = false
		out.Status = ev.status
		out.ExitCode = ev.exitCode
		if ev.errMsg != "" {
			out.Error = ev.errMsg
		}
		if out.ExitCode != nil && wasBusy {
			c := *out.ExitCode
			out.CommandExit = &c
		}
		if out.stdin != nil {
			_ = out.stdin.Close()
			out.stdin = nil
		}
		out.shellPID = 0
		out.activeMarker = 0
		out.cancel = nil
		out.cancelSent = false
		out.touch()
		s.seq++
		snap := s.makeSnapshot(audit)
		s.publish(snap)
	}
}

func (s *contextService) handleShellOpen(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if s.vm == nil || s.core == nil {
		s.respondError(id, "event_failed", "shell-open needs a view manager", audit, nil)
		return
	}
	if v := jsonGet(req, "cwd"); v != nil && v.Kind != JSONNull {
		s.respondError(id, "invalid_request",
			"shell-open uses the owning buffer's current directory; cwd overrides are not supported",
			audit, map[string]any{"no_mutation": true})
		return
	}
	base, _, baseCode, baseMsg := s.requestCurrentDirBase(req)
	if baseCode != "" {
		s.respondError(id, baseCode, baseMsg, audit, map[string]any{"no_mutation": true})
		return
	}
	cwd, err := normalizeInteractiveCwd(s.shellRoot(), base)
	if err != nil {
		s.respondError(id, "invalid_request", err.Error(), audit,
			map[string]any{"no_mutation": true})
		return
	}
	rec := s.vm.findInteractiveShellView()
	reused := rec != nil
	started := false
	if rec != nil {
		out := rec.Output
		if out.Running {
			s.placeShellOutputView(rec.ID)
			s.seq++
			snap := s.makeSnapshot(audit)
			fields := map[string]any{
				"ok": true, "action": "open", "view": s.snapView(&snap),
				"view_id": rec.ID, "shell": out, "reused": true,
				"started": false,
			}
			s.respond(id, fields, audit)
			s.publish(snap)
			return
		}
		// Existing exited/restored buffer: restart in the resolved directory,
		// clearing transient output but keeping live history.
		if err := s.startInteractiveShell(rec, cwd, true); err != nil {
			s.respondError(id, "event_failed", err.Error(), audit,
				map[string]any{"no_mutation": true, "view_id": rec.ID})
			return
		}
		s.placeShellOutputView(rec.ID)
		started = true
	} else {
		rec = s.vm.newView(viewKindOutput, shellSurfaceShell, "Shell")
		rec.Output = newInteractiveShellState(cwd)
		rec.Title = "Shell"
		rec.currentDir = cwd
		if err := s.startInteractiveShell(rec, cwd, true); err != nil {
			s.removeAptViewRecord(rec)
			s.respondError(id, "event_failed", err.Error(), audit,
				map[string]any{"no_mutation": true})
			return
		}
		s.placeShellOutputView(rec.ID)
		started = true
	}
	s.pinCodeViewBottom(rec.ID)
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "action": "open", "view": s.snapView(&snap),
		"view_id": rec.ID, "shell": rec.Output, "reused": reused,
		"started": started,
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handleShellInput(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "enter"
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "shell-input action must be a string", audit,
				map[string]any{"no_mutation": true})
			return
		}
		action = v.Str
	}
	rec, code, msg := s.resolveInteractiveShellTarget(req)
	if rec == nil {
		s.respondError(id, code, msg, audit, map[string]any{"no_mutation": true})
		return
	}
	out := rec.Output
	switch action {
	case "enter", "input", "run":
		s.handleInteractiveEnter(req, id, audit, rec)
	case "history", "previous", "next":
		dir := ""
		switch action {
		case "previous":
			dir = "previous"
		case "next":
			dir = "next"
		default:
			if v := jsonGet(req, "direction"); v != nil && v.Kind != JSONNull {
				if v.Kind != JSONString {
					s.respondError(id, "invalid_request", "history direction must be a string", audit,
						map[string]any{"no_mutation": true})
					return
				}
				dir = v.Str
			}
		}
		s.handleInteractiveHistory(id, audit, rec, dir)
	case "clear":
		if out.Busy {
			s.respondError(id, "event_failed", "Command already running", audit,
				map[string]any{"no_mutation": true, "view_id": rec.ID})
			return
		}
		out.OutputBytes = 0
		out.Truncated = false
		out.Edited = false
		out.resetDiagnostics()
		out.lines = []string{interactiveShellPrompt}
		out.resetEditable()
		if out.buf != nil {
			out.buf.Point = len(out.buf.Text)
		}
		out.touch()
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "action": "clear", "view": s.snapView(&snap),
			"view_id": rec.ID, "shell": out,
		}, audit)
		s.publish(snap)
	case "rerun", "restart":
		if out.Running {
			s.respondError(id, "event_failed", "Command already running", audit,
				map[string]any{"no_mutation": true, "view_id": rec.ID})
			return
		}
		cwd := out.Cwd
		if c, err := normalizeInteractiveCwd(s.shellRoot(), cwd); err == nil {
			cwd = c
		}
		if err := s.startInteractiveShell(rec, cwd, true); err != nil {
			s.respondError(id, "event_failed", err.Error(), audit,
				map[string]any{"no_mutation": true, "view_id": rec.ID})
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "action": action, "view": s.snapView(&snap),
			"view_id": rec.ID, "shell": out, "rerun": true,
		}, audit)
		s.publish(snap)
	default:
		s.respondError(id, "invalid_request",
			"shell-input action must be enter, history, clear, or rerun", audit,
			map[string]any{"no_mutation": true})
	}
}

func (s *contextService) handleInteractiveEnter(req *JsonVal, id any, audit *auditMeta, rec *serviceViewRec) {
	out := rec.Output
	if !out.Running {
		s.respondError(id, "event_failed", "Process has exited", audit,
			map[string]any{"no_mutation": true, "view_id": rec.ID,
				"status": out.Status})
		return
	}
	if out.Busy {
		s.respondError(id, "event_failed", "Command already running", audit,
			map[string]any{"no_mutation": true, "view_id": rec.ID,
				"status": out.Status})
		return
	}
	b := out.syncBufFromLines()
	if b == nil {
		s.respondError(id, "event_failed", "shell buffer has no editable state", audit,
			map[string]any{"no_mutation": true, "view_id": rec.ID})
		return
	}
	var input string
	explicit := false
	if v := jsonGet(req, "input"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "shell input must be a string", audit,
				map[string]any{"no_mutation": true})
			return
		}
		input = v.Str
		explicit = true
	}
	if strings.ContainsRune(input, 0) || strings.ContainsAny(input, "\r\n") {
		s.respondError(id, "invalid_request", "shell input must be a single line without NUL", audit,
			map[string]any{"no_mutation": true})
		return
	}
	if len(input) > shellMaxCommandBytes {
		s.respondError(id, "invalid_request",
			fmt.Sprintf("shell command is too long (max %d bytes)", shellMaxCommandBytes), audit,
			map[string]any{"no_mutation": true})
		return
	}
	if explicit {
		input = strings.TrimSpace(input)
	} else {
		lineIdx, _ := b.pointLineCol(b.Point)
		if len(out.lines) == 0 || lineIdx != len(out.lines)-1 {
			s.respondError(id, "event_failed", "Not at the shell prompt", audit,
				map[string]any{"no_mutation": true, "view_id": rec.ID})
			return
		}
		line := out.lines[lineIdx]
		if strings.HasPrefix(line, interactiveShellPrompt) {
			line = line[len(interactiveShellPrompt):]
		}
		input = strings.TrimSpace(line)
	}
	if input == "" {
		// A blank Enter just leaves a fresh prompt with no process write.
		out.setInteractiveLastLine(interactiveShellPrompt)
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "action": "enter", "view": s.snapView(&snap),
			"view_id": rec.ID, "shell": out, "submitted": false,
		}, audit)
		s.publish(snap)
		return
	}
	if out.stdin == nil {
		s.respondError(id, "event_failed", "Process has exited", audit,
			map[string]any{"no_mutation": true, "view_id": rec.ID})
		return
	}
	// Echo the trimmed command on the prompt line and open a fresh output
	// line; streamed output appends after this newline.
	out.setInteractiveLastLine(interactiveShellPrompt + input)
	out.appendOutput("\n")
	if out.buf != nil {
		out.buf.Point = len(out.buf.Text)
		out.buf.invalidatePointCache()
	}
	if len(out.history) == 0 || out.history[0] != input {
		out.history = append([]string{input}, out.history...)
		if len(out.history) > interactiveShellMaxHist {
			out.history = out.history[:interactiveShellMaxHist]
		}
	}
	out.historyIndex = -1
	out.historyDraft = ""
	out.markerSeq++
	marker := out.markerSeq
	out.activeMarker = marker
	out.Busy = true
	out.CommandExit = nil
	out.Status = shellStatusRunning
	markerLine := "printf '\\036T%d:%d:%s\\036\\n' " +
		strconv.FormatUint(marker, 10) + " \"$?\" \"$PWD\"\n"
	if _, err := io.WriteString(out.stdin, input+"\n"+markerLine); err != nil {
		out.Busy = false
		out.activeMarker = 0
		msg := redactShellError(err.Error(), s.authToken)
		s.respondError(id, "event_failed", "shell input failed: "+msg, audit,
			map[string]any{"no_mutation": true, "view_id": rec.ID})
		return
	}
	out.touch()
	s.pinCodeViewBottom(rec.ID)
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{
		"ok": true, "action": "enter", "view": s.snapView(&snap),
		"view_id": rec.ID, "shell": out, "submitted": true,
	}, audit)
	s.publish(snap)
}

func (s *contextService) handleInteractiveHistory(id any, audit *auditMeta, rec *serviceViewRec, dir string) {
	out := rec.Output
	if dir != "previous" && dir != "prev" && dir != "next" {
		s.respondError(id, "invalid_request",
			"history direction must be previous or next", audit,
			map[string]any{"no_mutation": true})
		return
	}
	if out.Busy {
		s.respondError(id, "event_failed", "Command already running", audit,
			map[string]any{"no_mutation": true, "view_id": rec.ID})
		return
	}
	b := out.syncBufFromLines()
	if b == nil {
		s.respondError(id, "event_failed", "shell buffer has no editable state", audit,
			map[string]any{"no_mutation": true, "view_id": rec.ID})
		return
	}
	if out.historyIndex < -1 || out.historyIndex > len(out.history) {
		out.historyIndex = -1
	}
	changed := false
	if dir == "previous" || dir == "prev" {
		if len(out.history) == 0 || out.historyIndex >= len(out.history)-1 {
			snap := s.makeSnapshot(audit)
			s.respond(id, map[string]any{
				"ok": true, "action": "history", "direction": "previous",
				"view": s.snapView(&snap), "view_id": rec.ID, "shell": out,
				"changed": false, "history_index": out.historyIndex,
				"reason": "start",
			}, audit)
			return
		}
		if out.historyIndex == -1 {
			last := ""
			if len(out.lines) > 0 {
				last = out.lines[len(out.lines)-1]
				if strings.HasPrefix(last, interactiveShellPrompt) {
					last = last[len(interactiveShellPrompt):]
				}
			}
			out.historyDraft = strings.TrimSpace(last)
		}
		out.historyIndex++
		out.setInteractiveLastLine(interactiveShellPrompt + out.history[out.historyIndex])
		changed = true
	} else {
		if out.historyIndex <= 0 {
			if out.historyIndex == -1 {
				snap := s.makeSnapshot(audit)
				s.respond(id, map[string]any{
					"ok": true, "action": "history", "direction": "next",
					"view": s.snapView(&snap), "view_id": rec.ID, "shell": out,
					"changed": false, "history_index": -1,
					"reason": "end",
				}, audit)
				return
			}
			out.historyIndex = -1
			out.setInteractiveLastLine(interactiveShellPrompt + out.historyDraft)
			out.historyDraft = ""
			changed = true
		} else {
			out.historyIndex--
			if out.historyIndex < 0 {
				out.historyIndex = -1
				out.setInteractiveLastLine(interactiveShellPrompt + out.historyDraft)
				out.historyDraft = ""
			} else {
				out.setInteractiveLastLine(interactiveShellPrompt + out.history[out.historyIndex])
			}
			changed = true
		}
	}
	if changed {
		s.seq++
	}
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{
		"ok": true, "action": "history", "direction": dir,
		"view": s.snapView(&snap), "view_id": rec.ID, "shell": out,
		"changed": changed, "history_index": out.historyIndex,
	}, audit)
	if changed {
		s.publish(snap)
	}
}

func interactiveChildPIDs(root int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	children := make(map[int][]int)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(data)
		end := strings.LastIndexByte(s, ')')
		if end < 0 || end+2 >= len(s) {
			continue
		}
		fields := strings.Fields(s[end+2:])
		if len(fields) < 2 {
			continue
		}
		ppid, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		children[ppid] = append(children[ppid], pid)
	}
	out := []int{}
	queue := append([]int(nil), children[root]...)
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		out = append(out, pid)
		queue = append(queue, children[pid]...)
	}
	return out
}

func (s *contextService) interruptInteractiveShell(rec *serviceViewRec) int {
	if rec == nil || rec.Output == nil {
		return 0
	}
	out := rec.Output
	if out.shellPID <= 0 {
		return 0
	}
	// The shell may not have forked the foreground child yet when the
	// interrupt arrives immediately after submit; poll briefly for descendants
	// without ever signaling the shell itself.
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		signaled := 0
		for _, pid := range interactiveChildPIDs(out.shellPID) {
			if pid != out.shellPID && syscall.Kill(pid, syscall.SIGINT) == nil {
				signaled++
			}
		}
		if signaled > 0 || time.Now().After(deadline) || out.Busy == false {
			return signaled
		}
		time.Sleep(5 * time.Millisecond)
	}
}
