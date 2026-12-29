package logic

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Native Apt browser service backend (additive)                              */
/*                                                                            */
/* Fixed argv-only apt-cache / dpkg / sudo apt-get commands rendered into     */
/* editable transient output views. No shell, no user-supplied flags,         */
/* bounded time/output/concurrency, filtered child environment, host-window  */
/* capability with edit/command role ceiling.                                 */

const (
	aptSurfaceSearch   = "apt-search"
	aptSurfaceInfo     = "apt-info"
	aptSurfaceContents = "apt-contents"
	aptSurfaceInstall  = "apt-install"
	aptSurfaceRemove   = "apt-remove"

	aptDefaultTimeoutMs = 30000
	aptMaxTimeoutMs     = 300000
	aptMaxTermBytes     = 128
	aptMaxPackageBytes  = 128
	aptMaxRunning       = 4
)

type aptSpec struct {
	action  string
	surface string
	subject string
	argv    []string
}

func isAptSurface(surface string) bool {
	switch surface {
	case aptSurfaceSearch, aptSurfaceInfo, aptSurfaceContents,
		aptSurfaceInstall, aptSurfaceRemove:
		return true
	}
	return false
}

func isShellRunSurface(surface string) bool {
	return surface == shellSurfaceShell || surface == shellSurfaceCompile
}

func aptDefaultTitle(surface string) string {
	switch surface {
	case aptSurfaceSearch:
		return "Apt Search Result"
	case aptSurfaceInfo:
		return "Apt Info"
	case aptSurfaceContents:
		return "Apt Contents"
	case aptSurfaceInstall:
		return "Apt Install"
	case aptSurfaceRemove:
		return "Apt Remove"
	}
	return "Apt"
}

func aptTitleFor(surface, subject string) string {
	base := aptDefaultTitle(surface)
	if subject == "" {
		return base
	}
	var b strings.Builder
	b.WriteString(base)
	b.WriteString(": ")
	for _, r := range subject {
		if r < 0x20 || r == 0x7f {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
		if b.Len() >= 160 {
			break
		}
	}
	return b.String()
}

func (s *contextService) aptGrantFor(role, transport string, requested, hostTokenOK bool) bool {
	if !requested || roleRank(role) < 2 {
		return false
	}
	if transport == "stdio" {
		return true
	}
	return hostTokenOK && s.hostToken != ""
}

func validAptPackageName(raw string) bool {
	if raw == "" || len(raw) > aptMaxPackageBytes {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9')
		if i == 0 {
			if !alnum {
				return false
			}
			continue
		}
		if !alnum && c != '+' && c != '.' && c != '_' && c != ':' && c != '-' {
			return false
		}
	}
	if strings.Contains(raw, "..") {
		return false
	}
	return true
}

func validateAptPackage(raw string) (string, string) {
	if raw == "" {
		return "", "missing_package"
	}
	if strings.IndexByte(raw, 0) >= 0 || !utf8.ValidString(raw) {
		return "", "invalid_package"
	}
	if strings.TrimSpace(raw) == "" {
		return "", "missing_package"
	}
	if raw != strings.TrimSpace(raw) || len(raw) > aptMaxPackageBytes ||
		!validAptPackageName(raw) {
		return "", "invalid_package"
	}
	return raw, ""
}

func validateAptTerm(raw string) (string, string) {
	if raw == "" {
		return "", "empty_search_term"
	}
	if strings.IndexByte(raw, 0) >= 0 || !utf8.ValidString(raw) {
		return "", "invalid_search_term"
	}
	if strings.TrimSpace(raw) == "" {
		return "", "empty_search_term"
	}
	term := strings.TrimSpace(raw)
	if len(term) > aptMaxTermBytes || strings.HasPrefix(term, "-") {
		return "", "invalid_search_term"
	}
	for i := 0; i < len(term); i++ {
		if term[i] < 0x20 || term[i] == 0x7f {
			return "", "invalid_search_term"
		}
	}
	return term, ""
}

func aptSpecFor(action string, req *JsonVal) (aptSpec, string, string, string) {
	spec := aptSpec{action: action}
	switch action {
	case "search":
		v := jsonGet(req, "term")
		if v == nil || v.Kind == JSONNull {
			return spec, "invalid_request", "Missing search term", "missing_search_term"
		}
		if v.Kind != JSONString {
			return spec, "invalid_request", "apt search term must be a string", "invalid_search_term"
		}
		if v.Str == "" {
			return spec, "invalid_request", "Empty search term", "empty_search_term"
		}
		term, reason := validateAptTerm(v.Str)
		if reason != "" {
			msg := "Invalid search term"
			if reason == "empty_search_term" {
				msg = "Empty search term"
			}
			return spec, "invalid_request", msg, reason
		}
		spec.surface = aptSurfaceSearch
		spec.subject = term
		spec.argv = []string{"apt-cache", "search", term}
		return spec, "", "", ""
	case "info", "contents", "install", "remove":
		v := jsonGet(req, "package")
		if v == nil || v.Kind == JSONNull {
			v = jsonGet(req, "name")
		}
		if v == nil || v.Kind == JSONNull {
			return spec, "invalid_request", "Missing package name", "missing_package"
		}
		if v.Kind != JSONString {
			return spec, "invalid_request", "apt package must be a string", "invalid_package"
		}
		pkg, reason := validateAptPackage(v.Str)
		if reason != "" {
			msg := "Invalid package name"
			if reason == "missing_package" {
				msg = "Missing package name"
			}
			return spec, "invalid_request", msg, reason
		}
		spec.subject = pkg
		switch action {
		case "info":
			spec.surface = aptSurfaceInfo
			spec.argv = []string{"apt-cache", "show", pkg}
		case "contents":
			spec.surface = aptSurfaceContents
			spec.argv = []string{"dpkg", "--listfiles", pkg}
		case "install":
			spec.surface = aptSurfaceInstall
			spec.argv = []string{"sudo", "-n", "apt-get", "install", "--yes", pkg}
		case "remove":
			spec.surface = aptSurfaceRemove
			spec.argv = []string{"sudo", "-n", "apt-get", "remove", "--yes", pkg}
		}
		return spec, "", "", ""
	}
	return spec, "invalid_request", "unknown apt action (supported: search, info, contents, install, remove)", "invalid_action"
}

func aptEnv() []string {
	allow := map[string]bool{
		"PATH": true, "HOME": true, "USER": true, "LOGNAME": true,
		"TMPDIR": true, "TZ": true,
	}
	out := make([]string, 0, 16)
	for _, item := range os.Environ() {
		name := item
		if i := strings.IndexByte(item, '='); i >= 0 {
			name = item[:i]
		}
		up := strings.ToUpper(name)
		if !allow[name] && !allow[up] {
			continue
		}
		if up == "LANG" || strings.HasPrefix(up, "LC_") ||
			strings.HasPrefix(up, "TRICH_") || strings.Contains(up, "TOKEN") ||
			strings.Contains(up, "SECRET") || strings.Contains(up, "PASSWORD") ||
			strings.Contains(up, "PASSWD") || strings.Contains(up, "CREDENTIAL") ||
			strings.Contains(up, "API_KEY") || strings.Contains(up, "PRIVATE_KEY") {
			continue
		}
		out = append(out, item)
	}
	out = append(out,
		"LC_ALL=C",
		"LANG=C",
		"DEBIAN_FRONTEND=noninteractive",
		"APT_LISTCHANGES_FRONTEND=none",
		"NEEDRESTART_SUSPEND=1",
	)
	return out
}

func sanitizeAptOutputChunk(raw, secret string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(raw); {
		c := raw[i]
		if c == 0x1b {
			i++
			if i >= len(raw) {
				break
			}
			if raw[i] == '[' {
				i++
				for i < len(raw) {
					final := raw[i]
					i++
					if final >= 0x40 && final <= 0x7e {
						break
					}
				}
				continue
			}
			if raw[i] == ']' {
				i++
				for i < len(raw) {
					if raw[i] == '\a' {
						i++
						break
					}
					if raw[i] == 0x1b && i+1 < len(raw) && raw[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
				continue
			}
			if i < len(raw) {
				i++
			}
			continue
		}
		i++
		if c == '\n' || c == '\t' || (c >= 0x20 && c != 0x7f) {
			b.WriteByte(c)
		}
	}
	out := b.String()
	if secret != "" {
		out = strings.ReplaceAll(out, secret, "[redacted]")
	}
	return out
}

func (s *contextService) respondAptDenied(id any, audit *auditMeta, action string) {
	reason := "capability_required"
	if s.cur != nil && s.cur.transport != "" && s.cur.transport != "stdio" &&
		!s.cur.procHostTokenOK {
		reason = "host_window_required"
	}
	s.respondError(id, "capability_denied",
		"apt access is only available to the host window", audit,
		map[string]any{
			"op": "apt", "action": action, "capability": "apt",
			"reason": reason, "no_mutation": true,
			"granted": false,
		})
}

func (s *contextService) placeAptView(rec *serviceViewRec, openIn, orientation string) bool {
	if s == nil || s.vm == nil || rec == nil {
		return false
	}
	if openIn != "split" {
		return s.placeShellOutputView(rec.ID)
	}
	ap := s.vm.activePaneState()
	if ap == nil {
		s.vm.installImplicitTab()
		ap = s.vm.activePaneState()
	}
	if ap == nil {
		return false
	}
	if orientation == "" {
		orientation = "vertical"
	}
	p, ok := s.vm.splitPane(ap.ID, orientation, rec.ID, s.core)
	return ok && p != nil
}

func (s *contextService) removeAptViewRecord(rec *serviceViewRec) {
	if s == nil || s.vm == nil || rec == nil {
		return
	}
	kept := s.vm.views[:0]
	for _, r := range s.vm.views {
		if r == nil || r == rec {
			continue
		}
		kept = append(kept, r)
	}
	s.vm.views = kept
	delete(s.vm.byID, rec.ID)
	s.vm.ringRemove(rec.ID)
}

func (s *contextService) startAptView(rec *serviceViewRec, spec aptSpec, timeoutMs int) {
	out := rec.Output
	cancel := make(chan struct{})
	s.nextShellRun++
	runID := s.nextShellRun
	out.Kind = spec.surface
	out.Command = spec.subject
	out.Cwd = "."
	rec.currentDir = "."
	out.Status = shellStatusRunning
	out.ExitCode = nil
	out.Running = true
	out.Truncated = false
	out.OutputBytes = 0
	out.OutputLimit = shellMaxOutputBytes
	out.TimeoutMs = timeoutMs
	out.Error = ""
	out.Restored = false
	out.lines = []string{""}
	out.resetEditable()
	out.resetDiagnostics()
	out.runID = runID
	out.cancel = cancel
	out.cancelSent = false
	out.touch()
	rec.Title = aptTitleFor(spec.surface, spec.subject)

	root := s.shellRoot()
	if root == "" {
		root = "."
	}
	writer := &shellOutputWriter{
		svc: s, runID: runID, viewID: rec.ID, remaining: shellMaxOutputBytes,
	}
	viewID := rec.ID
	argv := append([]string(nil), spec.argv...)
	s.shellWG.Add(1)
	go func() {
		defer s.shellWG.Done()
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = root
		cmd.Env = aptEnv()
		cmd.Stdout = writer
		cmd.Stderr = writer
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			s.sendShellEvent(shellEvent{
				runID: runID, viewID: viewID, kind: "done",
				status: shellStatusError,
				errMsg: redactShellError("apt command failed to start", s.authToken),
			})
			return
		}
		waitCh := make(chan error, 1)
		go func() { waitCh <- cmd.Wait() }()
		timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
		defer timer.Stop()
		status := shellStatusExited
		var waitErr error
		select {
		case waitErr = <-waitCh:
		case <-timer.C:
			status = shellStatusTimedOut
			killShellProcessGroup(cmd)
			waitErr = <-waitCh
		case <-cancel:
			status = shellStatusInterrupted
			killShellProcessGroup(cmd)
			waitErr = <-waitCh
		case <-s.stopCh:
			status = shellStatusInterrupted
			killShellProcessGroup(cmd)
			waitErr = <-waitCh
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
			ev.errMsg = redactShellError("apt command failed", s.authToken)
		}
		s.sendShellEvent(ev)
	}()
}

func (s *contextService) handleApt(req *JsonVal, id any, audit *auditMeta) {
	action := "search"
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "apt action must be a string", audit,
				map[string]any{"op": "apt", "no_mutation": true})
			return
		}
		action = v.Str
	}
	switch action {
	case "search", "info", "contents", "install", "remove":
	default:
		s.respondError(id, "invalid_request",
			"unknown apt action (supported: search, info, contents, install, remove)",
			audit, map[string]any{
				"op": "apt", "action": TruncBytes(action, 40),
				"no_mutation": true, "reason": "invalid_action",
			})
		return
	}
	if s.cur == nil || !s.cur.aptGranted {
		s.respondAptDenied(id, audit, action)
		return
	}
	spec, code, msg, reason := aptSpecFor(action, req)
	if code != "" {
		s.respondError(id, code, msg, audit, map[string]any{
			"op": "apt", "action": action, "reason": reason,
			"no_mutation": true,
		})
		return
	}
	timeoutMs := aptDefaultTimeoutMs
	if v := jsonGet(req, "timeout_ms"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 || n > aptMaxTimeoutMs {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("timeout_ms must be between 1 and %d", aptMaxTimeoutMs),
				audit, map[string]any{"op": "apt", "action": action, "no_mutation": true})
			return
		}
		timeoutMs = n
	}
	openIn := "current"
	if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
			s.respondError(id, "invalid_request", "open_in must be current or split",
				audit, map[string]any{"op": "apt", "action": action, "no_mutation": true})
			return
		}
		openIn = v.Str
	}
	orientation := "vertical"
	if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
			s.respondError(id, "invalid_request",
				"orientation must be vertical or horizontal", audit,
				map[string]any{"op": "apt", "action": action, "no_mutation": true})
			return
		}
		orientation = v.Str
	}

	existing := s.vm.findShellOutputView(spec.surface, spec.subject)
	if existing != nil && existing.Output != nil && existing.Output.Running {
		s.respondError(id, "event_failed", "Command already running", audit,
			map[string]any{
				"op": "apt", "action": action, "view_id": existing.ID,
				"status": existing.Output.Status, "surface": spec.surface,
				"no_mutation": true,
			})
		return
	}
	if existing == nil && s.shellRunningCount() >= shellMaxRunning {
		s.respondError(id, "event_failed",
			fmt.Sprintf("too many running shell commands (max %d)", shellMaxRunning),
			audit, map[string]any{"op": "apt", "action": action, "no_mutation": true})
		return
	}
	created := false
	rec := existing
	if rec == nil {
		rec = s.vm.newView(viewKindOutput, spec.surface,
			aptTitleFor(spec.surface, spec.subject))
		rec.Output = &shellViewState{
			Kind: spec.surface, OutputLimit: shellMaxOutputBytes, TimeoutMs: timeoutMs,
		}
		created = true
	} else if rec.Output == nil {
		rec.Output = &shellViewState{
			Kind: spec.surface, OutputLimit: shellMaxOutputBytes, TimeoutMs: timeoutMs,
		}
	}
	if !s.placeAptView(rec, openIn, orientation) {
		if created {
			s.removeAptViewRecord(rec)
		}
		s.respondError(id, "event_failed", "cannot place apt view", audit,
			map[string]any{"op": "apt", "action": action, "no_mutation": true})
		return
	}
	s.startAptView(rec, spec, timeoutMs)
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok":      true,
		"action":  action,
		"view":    s.snapView(&snap),
		"view_id": rec.ID,
		"surface": spec.surface,
		"apt":     rec.Output,
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}
