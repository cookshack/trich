package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

func (s *contextService) focusedNonEditable() *serviceViewRec {
	if s.vm == nil || s.vm.focus == "" {
		return nil
	}
	rec := s.vm.byID[s.vm.focus]
	if rec == nil || rec.Kind == viewKindEditable {
		return nil
	}
	return rec
}

func windowGlobalEvent(ev SliceEvent) bool {
	if ev.Type == SLICE_EVENT_RESIZE || ev.Type == SLICE_EVENT_QUIT {
		return true
	}
	if ev.Type == SLICE_EVENT_COMMAND && ev.S1 == "quit" {
		return true
	}
	return false
}

func (s *contextService) respondReadOnlyView(id any, audit *auditMeta, rec *serviceViewRec, op string) {
	s.respondError(id, "read_only_view",
		fmt.Sprintf("view %s (%s) is not editable; %s is rejected", rec.ID, rec.Kind, op),
		audit, map[string]any{
			"view_id":     rec.ID,
			"kind":        rec.Kind,
			"op":          op,
			"editable":    false,
			"no_mutation": true,
		})
}

func optStringField(req *JsonVal, key string) (*string, string) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return nil, ""
	}
	if v.Kind != JSONString {
		return nil, key + " must be a string"
	}
	str := v.Str
	return &str, ""
}

func optIntField(req *JsonVal, key string) (*int, string) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return nil, ""
	}
	n, ok := jsonIntStrict(v)
	if !ok {
		return nil, key + " must be an integer"
	}
	return &n, ""
}

func optFloatField(req *JsonVal, key string) (*float64, string) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return nil, ""
	}
	if v.Kind != JSONNumber {
		return nil, key + " must be a number"
	}
	f, err := strconv.ParseFloat(v.Str, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, key + " must be a finite number"
	}
	return &f, ""
}

func jsonValToAny(v *JsonVal) any {
	if v == nil || v.Kind == JSONNull {
		return nil
	}
	switch v.Kind {
	case JSONString:
		return v.Str
	case JSONNumber:
		if n, ok, _ := parseStrtolExact(v.Str); ok {
			return n
		}
		var f float64
		_ = json.Unmarshal([]byte(v.Str), &f)
		return f
	case JSONBool:
		return v.Boolean
	case JSONArray:
		out := make([]any, 0, len(v.Items))
		for _, it := range v.Items {
			out = append(out, jsonValToAny(it))
		}
		return out
	case JSONObject:
		out := map[string]any{}
		for _, pair := range v.Pairs {
			out[pair.Key] = jsonValToAny(pair.Val)
		}
		return out
	}
	return nil
}

// openFileInternal opens/switches an editable document in core, positions the
// point at (line, col) (1-based) and places it in the layout. The caller owns
// base_seq checks and seq increments.
func openPathAbsKey(core *SliceCore, raw string) string {
	if raw == "" || !pathAttemptOK(raw) {
		return ""
	}
	clean := filepath.Clean(filepath.FromSlash(raw))
	if !filepath.IsAbs(clean) {
		base := ""
		if core != nil {
			base = core.WorkRoot
		}
		if base != "" && filepath.IsAbs(filepath.FromSlash(base)) {
			clean = filepath.Join(filepath.FromSlash(base), clean)
		} else if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	return filepath.ToSlash(filepath.Clean(clean))
}

// openBufferLookupArg maps an absolute/resolved open path onto an already-open
// buffer's canonical display name so reopening the same file (for example
// open-file in the current hidden pane) switches/activates that buffer instead
// of creating a duplicate view/buffer/tab.
func (s *contextService) openBufferLookupArg(path string) string {
	if s == nil || s.core == nil || path == "" {
		return path
	}
	want := openPathAbsKey(s.core, path)
	for _, b := range s.core.Buffers {
		if b == nil {
			continue
		}
		if b.Name == path {
			return path
		}
		if want != "" && b.AbsPath != "" && openPathAbsKey(s.core, b.AbsPath) == want {
			return b.Name
		}
	}
	return path
}

func (s *contextService) openFileInternal(path, display string, line1, col1 int, openIn, orientation string, replace bool) (*serviceViewRec, string, string) {
	if rootPath, relPath, ok := resolveCoreFilePath(s.core, path); ok {
		if root, rerr := openConfinedRoot(rootPath); rerr == nil {
			fd, _, oerr := root.openPathFollow(relPath, syscall.O_RDONLY, 0)
			root.Close()
			if oerr == nil {
				st, serr := fstatFd(fd)
				isBinary := serr == nil && st.Mode&syscall.S_IFMT == syscall.S_IFREG &&
					binaryFileAtFd(fd, path, int64(st.Size))
				_ = syscall.Close(fd)
				if isBinary {
					return nil, "binary_file", "binary file not opened as text: " + TruncBytes(path, 120)
				}
			}
		}
	}
	lookupPath := s.openBufferLookupArg(path)
	node := sxList()
	sxAddAtom(node, "open")
	sxAddString(node, lookupPath)
	ev, evErr := eventFromNode(node)
	if evErr != "" {
		return nil, "invalid_event", evErr
	}
	var res SliceResult
	if !sliceApply(s.core, ev, &res) {
		msg := res.Error
		if msg == "" {
			msg = "open failed"
		}
		return nil, "event_failed", msg
	}
	b := curBuf(s.core)
	if b == nil {
		return nil, "event_failed", "open did not create a buffer"
	}
	if pathAttemptOK(path) && !isEphemeralAliasPath(path) {
		absPath := filepath.Clean(filepath.FromSlash(path))
		if !filepath.IsAbs(absPath) {
			if base := s.legacyBaseCwd(); base != "" {
				absPath = resolveWorkPath(base, path)
			} else if abs, aerr := filepath.Abs(absPath); aerr == nil {
				absPath = abs
			}
		}
		if resolved, rerr := filepath.EvalSymlinks(absPath); rerr == nil {
			absPath = resolved
		}
		b.AbsPath = filepath.ToSlash(filepath.Clean(absPath))
		b.Cwd = pathParentAttempt(path)
		if display != "" && display != path && pathAttemptOK(display) && !isEphemeralAliasPath(display) {
			desired := display
			if bufferNameUsed(s.core, desired, b.ID) {
				// Display names are the persisted buffer identity (restore/view
				// refs), so never create or rename onto an existing name: keep
				// the core path name, then the absolute path, then a suffixed
				// deterministic name.
				desired = b.Name
				if bufferNameUsed(s.core, desired, b.ID) {
					if pathAttemptOK(path) && !isEphemeralAliasPath(path) &&
						!bufferNameUsed(s.core, path, b.ID) {
						desired = path
					} else if b.AbsPath != "" && pathAttemptOK(b.AbsPath) &&
						!isEphemeralAliasPath(b.AbsPath) && !bufferNameUsed(s.core, b.AbsPath, b.ID) {
						desired = b.AbsPath
					} else {
						desired = uniqueBufferName(s.core, desired, b.ID)
					}
				}
			}
			b.Name = desired
		}
	}
	s.ensureFileBaseline(b)
	target := lineColToOffset(b.text(), line1, col1)
	var mv SliceResult
	mv.OK = true
	moveTo(s.core, target, &mv)
	if openIn != "split" {
		p := s.vm.activePaneState()
		rec := s.vm.syncEditableViews(s.core, false)
		if rec == nil {
			return nil, "event_failed", "open did not create a view"
		}
		if replace && p != nil {
			s.vm.replaceActiveTab(s.core, p, rec.ID, true)
		} else {
			s.vm.syncEditableViews(s.core, true)
		}
		return rec, "", ""
	}
	// Keep the source pane/tab layout intact; the opened document goes only
	// into the new split pane of the active area tab.
	p := s.vm.activePaneState()
	if p == nil {
		return nil, "event_failed", "no active pane"
	}
	var rec *serviceViewRec
	for _, v := range s.vm.views {
		if v.Kind == viewKindEditable && v.BufferID == b.ID {
			rec = v
			break
		}
	}
	s.vm.syncEditableViews(s.core, false)
	if rec == nil {
		for _, v := range s.vm.views {
			if v.Kind == viewKindEditable && v.BufferID == b.ID {
				rec = v
				break
			}
		}
	}
	if rec == nil {
		return nil, "event_failed", "open did not create a view"
	}
	pane, ok := s.vm.splitPane(p.ID, orientation, rec.ID, s.core)
	if !ok || pane == nil {
		return nil, "event_failed", "cannot split pane"
	}
	return rec, "", ""
}

func (s *contextService) handleOpenFile(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	path := jsonGet(req, "path")
	if path == nil || path.Kind != JSONString || path.Str == "" {
		s.respondError(id, "invalid_request", "open-file needs a string path", audit, nil)
		return
	}
	line1 := 1
	col1 := 1
	if v := jsonGet(req, "line"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			s.respondError(id, "invalid_request", "line must be a positive integer", audit, nil)
			return
		}
		line1 = n
	}
	if v := jsonGet(req, "col"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			s.respondError(id, "invalid_request", "col must be a positive integer", audit, nil)
			return
		}
		col1 = n
	}
	openIn := "current"
	if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
			s.respondError(id, "invalid_request", "open_in must be current or split", audit, nil)
			return
		}
		openIn = v.Str
	}
	orientation := "vertical"
	if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
			s.respondError(id, "invalid_request", "orientation must be vertical or horizontal", audit, nil)
			return
		}
		orientation = v.Str
	}
	create := false
	if v := jsonGet(req, "create"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "create must be a boolean", audit, nil)
			return
		}
		create = v.Boolean
	}
	replace := false
	if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
			return
		}
		replace = v.Boolean
	}
	openPath, _, baseCode, baseMsg := s.requestPathAttempt(req, path.Str)
	if baseCode != "" {
		s.respondError(id, baseCode, baseMsg, audit, nil)
		return
	}
	created := false
	if create && isEphemeralAliasPath(path.Str) {
		s.respondError(id, "invalid_request",
			confinedPathError("invalid open-file path", path.Str), audit, nil)
		return
	}
	if create {
		norm, ok := normalizeAttemptPath(openPath)
		if !ok || isEphemeralAliasPath(norm) {
			s.respondError(id, "invalid_request",
				confinedPathError("invalid open-file path", path.Str), audit, nil)
			return
		}
		openPath = norm
		var code, msg string
		created, code, msg = s.createOpenFileIfMissing(norm)
		if code != "" {
			s.respondError(id, code, msg, audit, nil)
			return
		}
	}
	displayPath := path.Str
	if strings.HasPrefix(path.Str, "~") ||
		!filepath.IsAbs(filepath.FromSlash(openPath)) {
		displayPath = openPath
	}
	rec, code, msg := s.openFileInternal(openPath, displayPath, line1, col1, openIn, orientation, replace)
	if rec == nil {
		if created && s.core != nil {
			s.removeWorkspacePathRel(openPath)
		}
		s.respondError(id, code, msg, audit, nil)
		return
	}
	s.cleanupUnreferencedProcessesViews()
	s.seq++
	snap := s.makeSnapshot(audit)
	b := curBuf(s.core)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID, "path": displayPath,
		"created": created,
	}
	if b != nil {
		line, col := pointLineCol(b.text(), b.Point)
		fields["point"] = viewPoint{Offset: b.Point, Line: line, Col: col}
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

// createOpenFileIfMissing creates a workspace-relative file with O_EXCL 0644
// when it does not exist. Parent directories must already exist; an existing
// regular file is opened without writing. Invalid/escape/directory targets are
// rejected without creating anything.
func (s *contextService) createOpenFileIfMissing(rel string) (bool, string, string) {
	root := "."
	if s.core != nil && s.core.WorkRoot != "" {
		root = s.core.WorkRoot
	}
	cr, oerr := openConfinedRoot(root)
	if oerr != nil {
		return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": cannot open workspace root"
	}
	defer cr.Close()
	parentFd, base, _, perr := cr.openParent(rel)
	if perr != nil {
		if errors.Is(perr, errConfineLoop) || errors.Is(perr, syscall.ELOOP) {
			return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": too many levels of symbolic links"
		}
		if errors.Is(perr, errConfinePath) || errors.Is(perr, errConfineEscape) {
			return false, "invalid_request", confinedPathError("invalid open-file path", rel)
		}
		if errors.Is(perr, syscall.ENOENT) {
			return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": parent directory does not exist"
		}
		if errors.Is(perr, syscall.ENOTDIR) {
			return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": parent is not a directory"
		}
		if errors.Is(perr, syscall.EACCES) || errors.Is(perr, syscall.EPERM) {
			return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": permission denied"
		}
		return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": " + StrerrorLike(perr)
	}
	defer syscall.Close(parentFd)
	st, exists, serr := cr.statAtNoFollow(parentFd, base)
	if serr != nil {
		return false, "event_failed", "cannot open " + TruncBytes(rel, 120) + ": " + StrerrorLike(serr)
	}
	if exists {
		typ := st.Mode & syscall.S_IFMT
		if typ == syscall.S_IFDIR {
			return false, "event_failed", "open-file path is a directory: " + TruncBytes(rel, 120)
		}
		if typ != syscall.S_IFREG {
			return false, "event_failed", "open-file path is not a regular file: " + TruncBytes(rel, 120)
		}
		return false, "", ""
	}
	fd, operr := syscall.Openat(parentFd, base, syscall.O_CREAT|syscall.O_EXCL|syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0644)
	if operr != nil {
		if errors.Is(operr, syscall.EEXIST) {
			st2, ex2, serr := cr.statAtNoFollow(parentFd, base)
			if serr == nil && ex2 && st2.Mode&syscall.S_IFMT == syscall.S_IFREG {
				return false, "", ""
			}
			if serr == nil && ex2 && st2.Mode&syscall.S_IFMT == syscall.S_IFDIR {
				return false, "event_failed", "open-file path is a directory: " + TruncBytes(rel, 120)
			}
			return false, "event_failed", "open-file path is not a regular file: " + TruncBytes(rel, 120)
		}
		if errors.Is(operr, syscall.EACCES) || errors.Is(operr, syscall.EPERM) {
			return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": permission denied"
		}
		if errors.Is(operr, syscall.ELOOP) || errors.Is(operr, errConfineEscape) {
			return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": too many levels of symbolic links"
		}
		return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": " + StrerrorLike(operr)
	}
	f := os.NewFile(uintptr(fd), base)
	if cerr := f.Close(); cerr != nil {
		_ = unlinkAt(parentFd, base, 0)
		return false, "event_failed", "cannot create " + TruncBytes(rel, 120) + ": " + StrerrorLike(cerr)
	}
	return true, "", ""
}

func (s *contextService) resolveViewTarget(req *JsonVal) (*serviceViewRec, string, string) {
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "view must be a string"
		}
		rec := s.vm.byID[v.Str]
		if rec == nil {
			return nil, "view_not_found", "unknown view: " + v.Str
		}
		return rec, "", ""
	}
	if v := jsonGet(req, "session"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "session must be a string"
		}
		rec, code, msg := s.resolveExternalSessionTarget(req, v.Str)
		if rec == nil {
			return nil, code, msg
		}
		return rec, "", ""
	}
	if v := jsonGet(req, "path"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "path must be a string"
		}
		for _, rec := range s.vm.views {
			if rec.Kind == viewKindEditable && rec.Title == v.Str {
				return rec, "", ""
			}
		}
		if rec := s.vm.byMarkdownPath[v.Str]; rec != nil && rec.Kind == viewKindMarkdown {
			return rec, "", ""
		}
		for _, rec := range s.vm.views {
			if rec != nil && rec.Kind == viewKindMarkdown && rec.Markdown != nil &&
				rec.Markdown.SourcePath == v.Str {
				return rec, "", ""
			}
		}
		return nil, "view_not_found", "no open document view for path: " + v.Str
	}
	if v := jsonGet(req, "dir"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "dir must be a string"
		}
		rec := s.vm.byDirPath[v.Str]
		if rec == nil {
			return nil, "view_not_found", "no open directory view for path: " + v.Str
		}
		return rec, "", ""
	}
	return nil, "invalid_request", "focus needs view, session, path, dir, or pane"
}

func (s *contextService) handleFocus(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if v := jsonGet(req, "pane"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "pane must be a string", audit, nil)
			return
		}
		p := s.vm.findPane(v.Str)
		if p == nil {
			s.respondError(id, "pane_not_found", "unknown pane: "+v.Str, audit, nil)
			return
		}
		if jsonFieldPresent(req, "view") || jsonFieldPresent(req, "session") ||
			jsonFieldPresent(req, "path") || jsonFieldPresent(req, "dir") {
			// Explicit pane + view targeting selects this pane's occurrence of
			// a possibly duplicated view instead of guessing across panes.
			rec, code, msg := s.resolveViewTarget(req)
			if rec == nil {
				s.respondError(id, code, msg, audit, nil)
				return
			}
			s.vm.activateView(s.core, p, rec.ID, true)
			s.seq++
			snap := s.makeSnapshot(audit)
			s.respond(id, map[string]any{"ok": true, "view": s.snapView(&snap), "focus": s.vm.focus, "pane": p.ID}, audit)
			s.publish(snap)
			return
		}
		s.vm.focusPaneDeterministic(s.core, p)
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{"ok": true, "view": s.snapView(&snap), "focus": s.vm.focus, "pane": p.ID}, audit)
		s.publish(snap)
		return
	}
	rec, code, msg := s.resolveViewTarget(req)
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	p := s.vm.paneShowingView(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.vm.activateView(s.core, p, rec.ID, true)
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{"ok": true, "view": s.snapView(&snap), "focus": rec.ID, "pane": p.ID}, audit)
	s.publish(snap)
}

func (s *contextService) resolvePaneTarget(req *JsonVal) (*paneState, string) {
	if v := jsonGet(req, "pane"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "pane must be a string"
		}
		p := s.vm.findPane(v.Str)
		if p == nil {
			return nil, "unknown pane: " + v.Str
		}
		return p, ""
	}
	p := s.vm.activePaneState()
	if p == nil {
		return nil, "no active pane"
	}
	return p, ""
}

func jsonFieldPresent(req *JsonVal, key string) bool {
	v := jsonGet(req, key)
	return v != nil && v.Kind != JSONNull
}

// resolvePaneLifecycleTarget resolves the pane target for close/max: a named
// pane takes precedence, then view/session/path/dir resolves the pane that
// currently contains that surface, and otherwise the active pane is used.
func (s *contextService) resolvePaneLifecycleTarget(req *JsonVal) (*paneState, string, string) {
	if jsonFieldPresent(req, "pane") {
		v := jsonGet(req, "pane")
		if v.Kind != JSONString {
			return nil, "invalid_request", "pane must be a string"
		}
		p := s.vm.findPane(v.Str)
		if p == nil {
			return nil, "pane_not_found", "unknown pane: " + v.Str
		}
		return p, "", ""
	}
	if jsonFieldPresent(req, "view") || jsonFieldPresent(req, "session") ||
		jsonFieldPresent(req, "path") || jsonFieldPresent(req, "dir") {
		rec, code, msg := s.resolveViewTarget(req)
		if rec == nil {
			return nil, code, msg
		}
		p := s.vm.paneForView(rec.ID)
		if p == nil {
			return nil, "pane_not_found", "view " + rec.ID + " is not in a pane"
		}
		return p, "", ""
	}
	p := s.vm.activePaneState()
	if p == nil {
		return nil, "pane_not_found", "no active pane"
	}
	return p, "", ""
}

// handleTab is the compatibility entry point for the removed area-tab op.
// Tabs are gone: there is a single area layout root with no tab bar, and the
// buffer MRU ring is the switcher. Every action is a structured no-op/error
// with no mutation, no seq bump and no publication (base_seq/role preconditions
// still apply before this handler).
func (s *contextService) handleTab(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := ""
	if v, errMsg := optStringField(req, "action"); errMsg == "" && v != nil {
		action = *v
	} else if v, _ := optStringField(req, "action"); v != nil {
		action = *v
	}
	fields := map[string]any{
		"op": "tab", "reason": "tabs_removed", "no_mutation": true,
		"tabs": 1, "active_tab_index": 0, "tab_bar_hidden": true,
	}
	if action != "" {
		fields["action"] = action
	}
	s.respondError(id, "unsupported",
		"area tabs were removed; use the buffer ring (buffers/open-file/focus/bury) and pane splits instead",
		audit, fields)
}

// handleCloseBuffer implements Trich's `close buffer` for every service
// buffer/view kind: editable document buffers, Dir listings, rendered
// Markdown, persistent built-in views, Code/external sessions (static and
// container-backed), shell/compile output views and top/processes views. It
// removes the target buffer's view record(s) from layout/history/ring/focus
// and repairs affected panes deterministically. Code container-backed views
// stop their own container through the shared code-session supervisor stop
// path (failures stay structured no-mutation); output views cancel/terminate
// their owning shell run; processes views stop the sampler when unreferenced.
// Other buffers/sessions keep their ids/text/undo/point/modified and never
// lose their containers. Closed views never remain referenced by
// layout/state/restore. Read-only roles and final-buffer close stay
// structured no-ops with no mutation or seq bump.
// closeBufferNeedsDirQueue keeps Dir-listing closes ordered behind an
// in-flight large directory read, while non-Dir buffer closes stay responsive.
func (s *contextService) closeBufferNeedsDirQueue(req *JsonVal) bool {
	if s == nil || s.vm == nil || req == nil {
		return true
	}
	if jsonGet(req, "path") != nil || jsonGet(req, "session") != nil ||
		jsonGet(req, "dir") != nil {
		return true
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return false
		}
		rec = s.vm.byID[v.Str]
	} else if s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	} else if p := s.vm.activePaneState(); p != nil && p.View != "" {
		rec = s.vm.byID[p.View]
	}
	return rec != nil && rec.Kind == viewKindListing
}

func (s *contextService) handleCloseBuffer(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	asyncClose := getStrReq(req, "source") == "window" ||
		getStrReq(req, "actor") == "window"
	if v := jsonGet(req, "async"); v != nil && v.Kind == JSONBool && v.Boolean {
		asyncClose = true
	}
	if s.core == nil || s.vm == nil {
		s.respondError(id, "event_failed", "close-buffer needs a view manager", audit, nil)
		return
	}
	var target *serviceViewRec
	if jsonFieldPresent(req, "view") || jsonFieldPresent(req, "session") ||
		jsonFieldPresent(req, "path") || jsonFieldPresent(req, "dir") {
		rec, code, msg := s.resolveViewTarget(req)
		if rec == nil {
			s.respondError(id, code, msg, audit,
				map[string]any{"op": "close-buffer", "no_mutation": true})
			return
		}
		target = rec
	} else if s.vm.focus != "" {
		target = s.vm.byID[s.vm.focus]
	}
	if target == nil {
		if p := s.vm.activePaneState(); p != nil && p.View != "" {
			target = s.vm.byID[p.View]
		}
	}
	if target == nil {
		s.respondError(id, "view_not_found", "no active view to close", audit,
			map[string]any{"op": "close-buffer", "no_mutation": true})
		return
	}
	closableKind := target.Kind == viewKindEditable ||
		target.Kind == viewKindListing || target.Kind == viewKindMarkdown ||
		target.Kind == viewKindCompare || target.Kind == viewKindBuiltin ||
		target.Kind == viewKindExternal || target.Kind == viewKindOutput ||
		target.Kind == viewKindProcesses
	if !closableKind {
		s.respondError(id, "unsupported_view_kind",
			fmt.Sprintf("view %s (%s) is not closable; close-buffer supports editable document, Dir listing, rendered Markdown, compare patch, persistent built-in, Code/external, shell/compile output and top/processes buffers",
				target.ID, target.Kind),
			audit, map[string]any{
				"view_id":  target.ID,
				"kind":     target.Kind,
				"op":       "close-buffer",
				"editable": false,
				"supported": []string{viewKindEditable, viewKindListing,
					viewKindMarkdown, viewKindCompare, viewKindBuiltin,
					viewKindExternal, viewKindOutput, viewKindProcesses},
				"no_mutation": true,
			})
		return
	}

	// There is always at least one live buffer: closing the final remaining
	// buffer/view is refused without mutation for every kind (including Code,
	// output and processes) before any container stop or process teardown.
	wouldClose := map[string]bool{}
	switch target.Kind {
	case viewKindEditable:
		for _, rec := range s.vm.views {
			if rec != nil && rec.Kind == viewKindEditable && rec.BufferID == target.BufferID {
				wouldClose[rec.ID] = true
			}
		}
	case viewKindExternal:
		targetExt := target.External
		targetAdapter := ""
		targetSession := ""
		targetBuffer := ""
		if targetExt != nil {
			targetAdapter = extAdapterRef(targetExt)
			targetSession = targetExt.SessionID
			targetBuffer = targetExt.BufferID
		}
		for _, rec := range s.vm.views {
			if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
				continue
			}
			sameBuffer := targetBuffer != "" &&
				rec.External.BufferID == targetBuffer
			sameSession := targetSession != "" &&
				rec.External.SessionID == targetSession &&
				extAdapterRef(rec.External) == targetAdapter
			if sameBuffer || sameSession {
				wouldClose[rec.ID] = true
			}
		}
	default:
		wouldClose[target.ID] = true
	}
	remaining := 0
	for _, rec := range s.vm.views {
		if rec != nil && !wouldClose[rec.ID] {
			remaining++
		}
	}
	if remaining == 0 {
		s.respondError(id, "event_failed", "cannot close the last buffer",
			audit, map[string]any{
				"view_id": target.ID, "op": "close-buffer", "no_mutation": true,
				"reason": "last_buffer",
			})
		return
	}

	// Code container-backed views share the code-session close supervisor stop
	// contract. Preflight the stop before touching any view/layout state so a
	// missing/failed supervisor is a structured no-mutation error (retryable);
	// unrelated sessions/containers are never stopped.
	var containerEntry *containerBuffer
	containerAdapterID := ""
	containerName := ""
	containerStopped := false
	containerStopAsync := false
	if target.Kind == viewKindExternal && target.External != nil &&
		target.External.BufferID != "" {
		containerEntry = s.containerEntry(target.External.BufferID)
		if containerEntry != nil {
			if asyncClose {
				containerAdapterID = containerEntry.AdapterID
				if containerAdapterID == "" {
					containerAdapterID = dynamicAdapterID(containerEntry.BufferID)
				}
				containerName = containerEntry.Container
				containerStopAsync = true
			} else {
				adapterID, cname, serr := s.stopContainerEntry(containerEntry)
				containerAdapterID = adapterID
				containerName = cname
				if serr != nil {
					reason := "supervisor_stop_failed"
					if serr.code == "supervisor_unavailable" {
						reason = "supervisor_unavailable"
					}
					s.respondError(id, "supervisor_error",
						s.sanitizeContainerError(serr.message), audit,
						map[string]any{
							"op": "close-buffer", "view_id": target.ID,
							"buffer_id":   containerEntry.BufferID,
							"adapter_id":  adapterID,
							"container":   cname,
							"no_mutation": true,
							"reason":      reason,
						})
					return
				}
				containerStopped = true
			}
		}
	}

	closedSet := make(map[string]bool)
	closedIDs := make([]string, 0, 1)
	var buf *Buffer
	outputTerminated := false
	if target.Kind == viewKindEditable {
		bufIdx := -1
		for i, b := range s.core.Buffers {
			if b.ID == target.BufferID {
				bufIdx = i
				buf = b
				break
			}
		}
		if buf == nil {
			s.respondError(id, "view_not_found",
				"editable view has no buffer: "+target.ID, audit,
				map[string]any{"view_id": target.ID, "op": "close-buffer", "no_mutation": true})
			return
		}
		for _, rec := range s.vm.views {
			if rec != nil && rec.Kind == viewKindEditable && rec.BufferID == buf.ID {
				if closedSet[rec.ID] == false {
					closedIDs = append(closedIDs, rec.ID)
				}
				closedSet[rec.ID] = true
			}
		}
		s.vm.ensureRing()

		// Remove the buffer from core, preserving remaining buffer order and
		// adjusting Current deterministically.
		copy(s.core.Buffers[bufIdx:], s.core.Buffers[bufIdx+1:])
		s.core.Buffers[len(s.core.Buffers)-1] = nil
		s.core.Buffers = s.core.Buffers[:len(s.core.Buffers)-1]
		if s.core.Current > bufIdx {
			s.core.Current--
		} else if s.core.Current == bufIdx && s.core.Current >= len(s.core.Buffers) {
			s.core.Current = len(s.core.Buffers) - 1
		}
		if s.core.Current < -1 {
			s.core.Current = -1
		}
		if len(s.core.Buffers) == 0 {
			s.core.Current = -1
		}
		if s.fileBaselines != nil {
			delete(s.fileBaselines, buf.ID)
		}
	} else {
		// Dir listing, Markdown, persistent built-in, Code/external, output and
		// processes views are Trich buffers too: closing removes their view
		// record(s)/indexes and cleans up their owning runtime (Dir watcher,
		// shell process, Code container/session, processes sampler) without
		// touching unrelated document buffers/filesystem.
		for _, rec := range s.vm.views {
			if rec != nil && wouldClose[rec.ID] && !closedSet[rec.ID] {
				closedSet[rec.ID] = true
				closedIDs = append(closedIDs, rec.ID)
			}
		}
		if closedSet[target.ID] == false {
			closedSet[target.ID] = true
			closedIDs = append(closedIDs, target.ID)
		}
		if target.Kind == viewKindOutput {
			outputTerminated = cancelShellOutputForClose(target.Output)
		}
		s.vm.ensureRing()
	}

	// Remove every view record for the closed buffer and prune all indexes.
	keptViews := s.vm.views[:0]
	for _, rec := range s.vm.views {
		if rec == nil || closedSet[rec.ID] {
			continue
		}
		keptViews = append(keptViews, rec)
	}
	s.vm.views = keptViews
	for vid := range closedSet {
		delete(s.vm.byID, vid)
	}
	for bid, rec := range s.vm.byBufferID {
		if (buf != nil && bid == buf.ID) || rec == nil || closedSet[rec.ID] {
			delete(s.vm.byBufferID, bid)
		}
	}
	for dp, rec := range s.vm.byDirPath {
		if rec == nil || closedSet[rec.ID] {
			delete(s.vm.byDirPath, dp)
		}
	}
	for mp, rec := range s.vm.byMarkdownPath {
		if rec == nil || closedSet[rec.ID] {
			delete(s.vm.byMarkdownPath, mp)
		}
	}
	for surface, rec := range s.vm.byBuiltin {
		if rec == nil || closedSet[rec.ID] {
			delete(s.vm.byBuiltin, surface)
		}
	}
	for id, rec := range s.vm.byCodeNew {
		if rec == nil || closedSet[rec.ID] || closedSet[id] {
			delete(s.vm.byCodeNew, id)
		}
	}
	for dir, rec := range s.vm.byCodeSessions {
		if rec == nil || closedSet[rec.ID] {
			delete(s.vm.byCodeSessions, dir)
		}
	}
	if target.Kind == viewKindListing {
		if target.Dir != nil {
			target.Dir.watchGen++
		}
		if s.dirWatchPending != nil {
			delete(s.dirWatchPending, target.ID)
		}
		if s.dirWatchWorker != nil && s.dirWatchWorker.states != nil {
			delete(s.dirWatchWorker.states, target.ID)
		}
	}
	s.vm.ringRemoveSet(closedSet)
	if target.Kind == viewKindExternal {
		s.vm.rebuildExternalIndex()
	}
	if target.Kind == viewKindProcesses && s.processesSingleton() == nil {
		s.stopProcessesSampler()
		s.procScanner = nil
	}
	if containerEntry != nil && containerStopped {
		s.finalizeContainerClose(containerEntry, containerAdapterID)
	} else if containerEntry != nil && containerStopAsync {
		s.stopContainerAsync(containerEntry, containerAdapterID)
	}

	// Repair every area tab/pane's history and collect panes that showed a
	// closed view so they can take a deterministic fallback view.
	oldFocus := s.vm.focus
	type emptyPaneRec struct {
		pane *paneState
	}
	var emptyPanes []emptyPaneRec
	repairPane := func(p *paneState) {
		if p == nil {
			return
		}
		oldHist := append([]string(nil), p.History...)
		oldCur := ""
		if p.HistoryIndex >= 0 && p.HistoryIndex < len(oldHist) {
			oldCur = oldHist[p.HistoryIndex]
		}
		newHist := make([]string, 0, len(oldHist))
		for _, h := range oldHist {
			if closedSet[h] || s.vm.byID[h] == nil {
				continue
			}
			newHist = append(newHist, h)
		}
		p.History = newHist
		if len(newHist) == 0 {
			if len(oldHist) > 0 {
				p.HistoryIndex = -1
			} else {
				p.HistoryIndex = 0
			}
		} else {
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
		if p.View == "" || closedSet[p.View] || s.vm.byID[p.View] == nil {
			p.View = ""
			emptyPanes = append(emptyPanes, emptyPaneRec{pane: p})
		}
	}
	s.vm.syncActiveTab()
	if len(s.vm.tabs) > 0 {
		for _, t := range s.vm.tabs {
			if t == nil {
				continue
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

	// Drop area tabs whose every view was closed when other tabs remain;
	// panes in surviving tabs (or a sole surviving tab) take the fallback.
	s.vm.syncActiveTab()
	if len(s.vm.tabs) > 1 {
		oldActiveIdx := s.vm.activeTab
		var oldActiveTab *areaTab
		if oldActiveIdx >= 0 && oldActiveIdx < len(s.vm.tabs) {
			oldActiveTab = s.vm.tabs[oldActiveIdx]
		}
		kept := make([]*areaTab, 0, len(s.vm.tabs))
		keptPanes := make(map[*paneState]bool)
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
		if len(kept) == 0 {
			keep := oldActiveTab
			if keep == nil {
				for _, t := range s.vm.tabs {
					if t != nil {
						keep = t
						break
					}
				}
			}
			if keep != nil {
				kept = []*areaTab{keep}
				for _, p := range walkPanes(keep.Root) {
					if p != nil {
						keptPanes[p] = true
					}
				}
			}
		}
		if len(kept) > 0 {
			filtered := emptyPanes[:0]
			for _, er := range emptyPanes {
				if keptPanes[er.pane] {
					filtered = append(filtered, er)
				}
			}
			emptyPanes = filtered
			newActive := 0
			bestIdx := -1
			bestOrigIdx := -1
			for i, t := range kept {
				if t == oldActiveTab {
					newActive = i
					bestIdx = i
					break
				}
				origIdx := -1
				for j, ot := range s.vm.tabs {
					if ot == t {
						origIdx = j
						break
					}
				}
				bestDist := 1 << 30
				if bestOrigIdx >= 0 && oldActiveIdx >= 0 {
					d := origIdx - oldActiveIdx
					if d < 0 {
						d = -d
					}
					bo := bestOrigIdx - oldActiveIdx
					if bo < 0 {
						bo = -bo
					}
					bestDist = bo
					if d < bestDist || (d == bestDist && origIdx < bestOrigIdx) {
						bestIdx = i
						bestOrigIdx = origIdx
					}
				} else {
					bestIdx = i
					bestOrigIdx = origIdx
				}
			}
			if bestIdx >= 0 {
				newActive = bestIdx
			}
			s.vm.tabs = kept
			if newActive < 0 || newActive >= len(kept) {
				newActive = 0
			}
			s.vm.activeTab = newActive
			s.vm.root = kept[newActive].Root
			s.vm.activePane = kept[newActive].ActivePane
			s.vm.focus = kept[newActive].Focus
		}
	}
	fallback := ""
	createdFallback := false
	zeroArea := false
	if len(s.vm.views) == 0 {
		// Closing the last buffer/view leaves no live views at all: do not
		// synthesize a scratch tab; the area becomes a hidden-bar 0-tab area.
		zeroArea = true
	}
	if len(emptyPanes) > 0 && !zeroArea {
		for _, vid := range s.vm.ringSnapshot() {
			if vid != "" && s.vm.byID[vid] != nil {
				fallback = vid
				break
			}
		}
		if fallback == "" {
			for _, rec := range s.vm.views {
				if rec != nil && s.vm.byID[rec.ID] != nil {
					fallback = rec.ID
					break
				}
			}
		}
		if fallback == "" {
			zeroArea = true
		}
		if !zeroArea {
			for _, er := range emptyPanes {
				p := er.pane
				p.View = fallback
				if len(p.History) == 0 {
					p.History = []string{fallback}
					p.HistoryIndex = 0
				} else if p.HistoryIndex < 0 {
					p.HistoryIndex = 0
				}
			}
		}
	}
	if zeroArea {
		s.vm.resetBlankZeroTabArea()
		s.vm.ringPrune()
		emptyPanes = nil
	}

	// Ensure every tab has a valid active pane and focus reference; the active
	// tab's focus is mirrored in s.vm.focus.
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
		t.Focus = ""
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
	s.vm.syncActiveTab()
	if s.vm.activeTab >= 0 && s.vm.activeTab < len(s.vm.tabs) && s.vm.tabs[s.vm.activeTab] != nil {
		s.vm.loadActiveTab()
	}
	if oldFocus == "" || closedSet[oldFocus] || s.vm.byID[oldFocus] == nil ||
		s.vm.paneContaining(oldFocus) == nil {
		if p := s.vm.activePaneState(); p != nil && p.View != "" &&
			s.vm.byID[p.View] != nil {
			s.vm.focus = p.View
		} else {
			s.vm.focus = ""
		}
	}
	if s.vm.focus != "" {
		s.vm.ringMoveFront(s.vm.focus)
		if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind == viewKindEditable {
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

	s.seq++
	snap := s.makeSnapshot(audit)
	closedName := target.Title
	fields := map[string]any{
		"ok":               true,
		"view":             s.snapView(&snap),
		"action":           "close-buffer",
		"closed_view_id":   target.ID,
		"closed_view_ids":  closedIDs,
		"closed_kind":      target.Kind,
		"closed_buffer":    TruncBytes(closedName, 200),
		"focus":            s.vm.focus,
		"fallback_view":    s.vm.focus,
		"fallback_created": createdFallback,
		"changed":          true,
	}
	if buf != nil {
		fields["closed_buffer"] = TruncBytes(buf.Name, 200)
		fields["closed_buffer_id"] = buf.ID
	} else if target.Dir != nil {
		fields["closed_dir"] = TruncBytes(target.Dir.Path, 200)
	} else if target.Markdown != nil {
		fields["closed_markdown"] = TruncBytes(target.Markdown.SourcePath, 200)
	} else if target.Kind == viewKindBuiltin && target.Builtin != nil {
		fields["closed_builtin"] = target.Builtin.Surface
	} else if target.Kind == viewKindExternal && target.External != nil {
		ext := target.External
		fields["closed_session"] = TruncBytes(ext.SessionID, 200)
		fields["closed_adapter"] = TruncBytes(ext.Adapter, 200)
		fields["closed_adapter_id"] = TruncBytes(extAdapterRef(ext), 200)
		if ext.BufferID != "" {
			fields["closed_external_buffer"] = TruncBytes(ext.BufferID, 200)
		}
		fields["container_stopped"] = containerStopped
		if containerStopAsync {
			fields["container_stop"] = "async"
			fields["container_stop_pending"] = true
		}
		if containerStopped {
			fields["closed_container"] = TruncBytes(containerName, 200)
		}
	} else if target.Kind == viewKindCompare {
		fields["closed_compare"] = TruncBytes(target.Title, 200)
	} else if target.Kind == viewKindOutput {
		fields["closed_surface"] = TruncBytes(target.Surface, 40)
		fields["output_terminated"] = outputTerminated
	} else if target.Kind == viewKindProcesses {
		fields["closed_surface"] = TruncBytes(target.Surface, 40)
	}
	if p := s.vm.activePaneState(); p != nil {
		fields["pane"] = p.ID
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

// cancelShellOutputForClose signals a running shell/compile output's owning
// process group to terminate and marks the state closed. The view record is
// removed by the caller so later shell events are ignored; already-closed
// cancel channels are never closed twice.
func cancelShellOutputForClose(out *shellViewState) bool {
	if out == nil {
		return false
	}
	if out.Interactive {
		return out.terminateInteractive()
	}
	wasRunning := out.Running
	if out.cancel != nil && !out.cancelSent {
		out.cancelSent = true
		close(out.cancel)
		wasRunning = true
	}
	out.cancel = nil
	out.Running = false
	out.closeSpool()
	return wasRunning
}

func validCodeNewDraft(v string) bool {
	if len(v) > codeNewDraftMaxBytes || !utf8.ValidString(v) {
		return false
	}
	for _, r := range v {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validCodeNewFocus(v string) bool {
	return v == "" || v == "title" || v == "mounts"
}

func validCodeNewAgent(v string) bool {
	if v == "" || len(v) > 64 || !utf8.ValidString(v) {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validCodeNewThinking(v string) bool {
	return v == "" || v == "mid" || v == "full" || v == "zen"
}

func validCodeNewModelField(v string, max int) bool {
	if len(v) > max || !utf8.ValidString(v) {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validCodeNewMountPath(v string) bool {
	return v != "" && len(v) <= codeNewMountPathMax && utf8.ValidString(v) &&
		!servicePathHasControl(v) && pathAttemptOK(v) && !isEphemeralAliasPath(v)
}

func validBuiltinSelected(v string) bool {
	if len(v) > builtinMaxSelectedBytes || !utf8.ValidString(v) {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// builtinDirForRequest resolves the directory key for a ByDir builtin
// (Code Sessions): an explicit dir field when supplied, otherwise the current
// directory of the active pane's view (the buffer it was invoked from).
func (s *contextService) builtinDirForRequest(req *JsonVal) (string, string) {
	raw := ""
	if v := jsonGet(req, "dir"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return "", "dir must be a string"
		}
		raw = strings.TrimSpace(v.Str)
		if raw == "" || len(raw) > 4096 || servicePathHasControl(raw) ||
			!pathAttemptOK(raw) || isEphemeralAliasPath(raw) {
			return "", "dir must be a non-empty valid directory path"
		}
	} else {
		if rec := s.activeViewRec(); rec != nil {
			raw = s.viewCurrentDirAttempt(rec)
		}
		if raw == "" {
			raw = "."
		}
	}
	base := s.legacyBaseCwd()
	abs, ok := absCwdForAttempt(base, raw)
	if !ok || abs == "" || !strings.HasPrefix(abs, "/") {
		return "", "cannot resolve current directory"
	}
	return abs, ""
}

// handleBuiltin implements additive todo 098 persistent built-in surface lifecycle:
// action "open"/"focus" (reuse/focus the singleton surface record, preserving
// per-view selection and per-pane scroll; optional open_in:"split" duplicates the
// same view into a new pane) and action "select" (bounded live-only cursor/
// selected/line_count state update). Host-rendered content is never stored or
// returned by this op. Requires edit role (like top/processes).
func (s *contextService) handleBuiltin(req *JsonVal, id any, audit *auditMeta) {
	if s.vm == nil {
		s.respondError(id, "event_failed", "builtin needs a view manager", audit, nil)
		return
	}
	action := "open"
	if v := jsonGet(req, "action"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "builtin action must be a string", audit,
				map[string]any{"op": "builtin", "no_mutation": true})
			return
		}
		action = v.Str
	}
	switch action {
	case "open", "focus", "select", "update":
	default:
		s.respondError(id, "invalid_request", "unknown builtin action (supported: open, focus, select, update)", audit,
			map[string]any{"op": "builtin", "action": TruncBytes(action, 40), "no_mutation": true})
		return
	}
	rawSurface := ""
	surfacePresent := false
	for _, key := range []string{"surface", "builtin"} {
		v := jsonGet(req, key)
		if v == nil || v.Kind == JSONNull {
			continue
		}
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "builtin surface must be a string", audit,
				map[string]any{"op": "builtin", "no_mutation": true})
			return
		}
		if surfacePresent && v.Str != rawSurface {
			s.respondError(id, "invalid_request", "builtin surface fields disagree", audit,
				map[string]any{"op": "builtin", "no_mutation": true})
			return
		}
		rawSurface = v.Str
		surfacePresent = true
	}
	if action == "open" || action == "focus" {
		if !surfacePresent {
			s.respondError(id, "invalid_request", "builtin open needs a surface", audit,
				map[string]any{"op": "builtin", "no_mutation": true})
			return
		}
	}
	var spec builtinSurfaceSpec
	var surfaceOK bool
	if surfacePresent {
		spec, surfaceOK = normalizeBuiltinSurface(rawSurface)
		if !surfaceOK {
			s.respondError(id, "invalid_request",
				"unknown builtin surface (supported: about, options, samples, man, buffers, describe, describe-command, describe-bindings, messages, vc, search, test-buf, code-sessions, code-new, attention)",
				audit, map[string]any{
					"op": "builtin", "no_mutation": true,
					"supported": append([]string(nil), builtinSurfaceOrder...),
				})
			return
		}
	}
	openIn := "current"
	if action == "open" || action == "focus" {
		if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
				s.respondError(id, "invalid_request", "open_in must be current or split", audit,
					map[string]any{"op": "builtin", "no_mutation": true})
				return
			}
			openIn = v.Str
		}
	}
	orientation := "vertical"
	if action == "open" || action == "focus" {
		if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
				s.respondError(id, "invalid_request", "orientation must be vertical or horizontal", audit,
					map[string]any{"op": "builtin", "no_mutation": true})
				return
			}
			orientation = v.Str
		}
	}
	replace := false
	if action == "open" || action == "focus" {
		if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "replace must be a boolean", audit,
					map[string]any{"op": "builtin", "no_mutation": true})
				return
			}
			replace = v.Boolean
		}
		if replace && openIn == "split" {
			s.respondError(id, "invalid_request", "replace is not valid with open_in split", audit,
				map[string]any{"op": "builtin", "no_mutation": true})
			return
		}
	}
	if !s.precondition(req, id, audit) {
		return
	}
	byDirDir := ""
	if spec.ByDir && (action == "open" || action == "focus") {
		dir, derr := s.builtinDirForRequest(req)
		if derr != "" {
			s.respondError(id, "invalid_request", derr, audit,
				map[string]any{"op": "builtin", "action": action, "no_mutation": true})
			return
		}
		byDirDir = dir
	}
	codeNewDir := ""
	if spec.Surface == builtinSurfaceCodeNew && (action == "open" || action == "focus") {
		if v := jsonGet(req, "dir"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "dir must be a string", audit,
					map[string]any{"op": "builtin", "action": action, "no_mutation": true})
				return
			}
			raw := strings.TrimSpace(v.Str)
			if raw == "" || len(raw) > 4096 || servicePathHasControl(raw) {
				s.respondError(id, "invalid_request",
					"dir must be a non-empty valid directory path", audit,
					map[string]any{"op": "builtin", "action": action, "no_mutation": true})
				return
			}
			abs, code, msg := s.canonicalCwd(raw)
			if code != "" {
				s.respondError(id, code, msg, audit,
					map[string]any{"op": "builtin", "action": action, "no_mutation": true})
				return
			}
			codeNewDir = abs
		}
	}
	if action == "update" {
		s.handleBuiltinCodeNewUpdate(req, id, audit, spec, surfacePresent)
		return
	}
	if action == "select" {
		rec := s.resolveBuiltinSelectTarget(req, spec, surfacePresent)
		if rec == nil {
			code := "builtin_not_found"
			msg := "no matching built-in view"
			if surfacePresent && spec.Multi {
				if recs := s.vm.codeNewViewRecords(); len(recs) > 0 {
					rec = recs[0]
				}
			} else if surfacePresent {
				// spec always valid here; surfacePresent implies valid surface.
				if r := s.vm.byBuiltin[spec.Surface]; r != nil && s.vm.byID[r.ID] == r {
					rec = r
				}
			}
			if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
				if v.Kind != JSONString {
					s.respondError(id, "invalid_request", "view must be a string", audit,
						map[string]any{"op": "builtin", "no_mutation": true})
					return
				}
				r := s.vm.byID[v.Str]
				if r == nil {
					code = "view_not_found"
					msg = "unknown view: " + TruncBytes(v.Str, 80)
				} else if r.Kind != viewKindBuiltin {
					code = "invalid_request"
					msg = "view is not a built-in"
				} else {
					rec = r
				}
			}
			if rec == nil {
				// Focused built-in fallback when no explicit target was given.
				if !surfacePresent && !jsonFieldPresent(req, "view") && s.vm.focus != "" {
					if r := s.vm.byID[s.vm.focus]; r != nil && r.Kind == viewKindBuiltin {
						rec = r
					}
				}
				if rec == nil {
					s.respondError(id, code, msg, audit,
						map[string]any{"op": "builtin", "action": "select", "no_mutation": true})
					return
				}
			}
		}
		if rec == nil || rec.Kind != viewKindBuiltin || rec.Builtin == nil {
			s.respondError(id, "invalid_request", "target is not a built-in view", audit,
				map[string]any{"op": "builtin", "action": "select", "no_mutation": true})
			return
		}
		next := rec.Builtin.clone()
		changed := false
		provided := false
		if v := jsonGet(req, "cursor"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 || n > builtinMaxLineCount {
				s.respondError(id, "invalid_request",
					fmt.Sprintf("cursor must be between 0 and %d", builtinMaxLineCount), audit,
					map[string]any{"op": "builtin", "action": "select", "no_mutation": true})
				return
			}
			provided = true
			if next.Cursor != n {
				next.Cursor = n
				changed = true
			}
		}
		if v := jsonGet(req, "selected"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || !validBuiltinSelected(v.Str) {
				s.respondError(id, "invalid_request", "selected must be a bounded control-free string", audit,
					map[string]any{"op": "builtin", "action": "select", "no_mutation": true})
				return
			}
			provided = true
			if next.Selected != v.Str {
				next.Selected = v.Str
				changed = true
			}
		}
		if v := jsonGet(req, "line_count"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 || n > builtinMaxLineCount {
				s.respondError(id, "invalid_request",
					fmt.Sprintf("line_count must be between 0 and %d", builtinMaxLineCount), audit,
					map[string]any{"op": "builtin", "action": "select", "no_mutation": true})
				return
			}
			provided = true
			if next.LineCount != n {
				next.LineCount = n
				changed = true
			}
		}
		if !provided {
			s.respondError(id, "invalid_request", "builtin select needs cursor, selected, or line_count", audit,
				map[string]any{"op": "builtin", "action": "select", "no_mutation": true})
			return
		}
		if !changed {
			snap := s.makeSnapshot(audit)
			s.respond(id, map[string]any{
				"ok": true, "action": "select", "changed": false,
				"view_id": rec.ID, "surface": next.Surface, "builtin": next,
				"view": s.snapView(&snap),
			}, audit)
			return
		}
		rec.Builtin = next
		rec.contentRev++
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "action": "select", "changed": true,
			"view_id": rec.ID, "surface": next.Surface, "builtin": next,
			"view": s.snapView(&snap),
		}, audit)
		s.publish(snap)
		return
	}
	// open/focus
	var rec *serviceViewRec
	created := false
	if spec.ByDir {
		rec = s.vm.codeSessionsViewByDir(byDirDir)
		created = rec == nil
		if created {
			rec = s.vm.builtinViewByDir(spec.Surface, byDirDir,
				spec.Title+": "+byDirDir)
			if rec == nil {
				s.respondError(id, "event_failed", "cannot create built-in view", audit, nil)
				return
			}
		}
	} else if spec.Multi {
		// Multi-instance surface: open always creates a fresh draft view;
		// focus reuses the focused/first live draft when present.
		if action == "focus" {
			if s.vm.focus != "" {
				if r := s.vm.byID[s.vm.focus]; r != nil && r.Kind == viewKindBuiltin && r.Surface == spec.Surface {
					rec = r
				}
			}
			if rec == nil {
				if recs := s.vm.codeNewViewRecords(); len(recs) > 0 {
					rec = recs[len(recs)-1]
				}
			}
		}
		created = rec == nil
		if created {
			rec = s.vm.builtinView(spec.Surface)
			if rec == nil {
				s.respondError(id, "event_failed", "cannot create built-in view", audit, nil)
				return
			}
		}
	} else {
		rec = s.vm.byBuiltin[spec.Surface]
		if rec != nil && s.vm.byID[rec.ID] != rec {
			rec = nil
		}
		created = rec == nil
		if created {
			rec = s.vm.builtinView(spec.Surface)
			if rec == nil {
				s.respondError(id, "event_failed", "cannot create built-in view", audit, nil)
				return
			}
		}
	}
	if rec.Builtin == nil {
		rec.Builtin = newBuiltinViewState(spec.Surface)
	}
	rec.Kind = viewKindBuiltin
	rec.Surface = spec.Surface
	if spec.ByDir {
		rec.Title = spec.Title + ": " + byDirDir
		rec.currentDir = byDirDir
		rec.Builtin.Dir = byDirDir
	} else {
		rec.Title = spec.Title
	}
	if spec.Surface == builtinSurfaceCodeNew && codeNewDir != "" {
		rec.currentDir = codeNewDir
	}
	rec.Builtin.Surface = spec.Surface
	rec.Builtin.Mode = builtinModeReadOnly
	rec.Builtin.RestorePolicy = spec.RestorePolicy
	active := s.vm.activePaneState()
	if active == nil {
		if created {
			s.vm.removeBuiltinRecord(rec)
		}
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	var paneID string
	if openIn == "split" {
		p, ok := s.vm.splitPane(active.ID, orientation, rec.ID, s.core)
		if !ok || p == nil {
			if created {
				s.vm.removeBuiltinRecord(rec)
			}
			s.respondError(id, "event_failed", "cannot split pane", audit, nil)
			return
		}
		paneID = p.ID
	} else if replace {
		if !s.vm.activateView(s.core, active, rec.ID, true) {
			if created {
				s.vm.removeBuiltinRecord(rec)
			}
			s.respondError(id, "event_failed", "cannot activate built-in view", audit, nil)
			return
		}
		paneID = active.ID
	} else {
		// Existing built-in pane occurrence is activated; otherwise the view
		// replaces the active pane's current view (no new tab).
		p := s.vm.paneShowingView(rec.ID)
		if p == nil {
			p = active
		}
		if p == nil || !s.vm.activateView(s.core, p, rec.ID, true) {
			if created {
				s.vm.removeBuiltinRecord(rec)
			}
			s.respondError(id, "event_failed", "cannot focus built-in view", audit, nil)
			return
		}
		paneID = p.ID
	}
	if spec.Surface == builtinSurfaceCodeSessions {
		s.refreshSessionHistory()
	}
	rec.contentRev++
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok":             true,
		"action":         action,
		"surface":        spec.Surface,
		"kind":           viewKindBuiltin,
		"title":          rec.Title,
		"mode":           builtinModeReadOnly,
		"restore_policy": spec.RestorePolicy,
		"view_id":        rec.ID,
		"created":        created,
		"reused":         !created,
		"focus":          s.vm.focus,
		"pane":           paneID,
		"builtin":        rec.Builtin.clone(),
		"view":           s.snapView(&snap),
	}
	if spec.ByDir {
		fields["dir"] = byDirDir
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

// handleBuiltinCodeNewUpdate mutates the bounded draft state of one persistent
// New Code Session buffer. Only surface code-new supports draft updates; the
// target is an explicit view id (preferred for multi-instance drafts) or the
// focused code-new view. No-op updates do not bump seq/publish.
func (s *contextService) handleBuiltinCodeNewUpdate(req *JsonVal, id any, audit *auditMeta, spec builtinSurfaceSpec, surfacePresent bool) {
	if !surfacePresent || spec.Surface != builtinSurfaceCodeNew {
		s.respondError(id, "invalid_request",
			"builtin update is only supported for surface code-new", audit,
			map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
		return
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "view must be a string", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		rec = s.vm.byID[v.Str]
	} else if s.vm.focus != "" {
		r := s.vm.byID[s.vm.focus]
		if r != nil && r.Kind == viewKindBuiltin && r.Surface == builtinSurfaceCodeNew {
			rec = r
		}
	}
	if rec == nil || rec.Kind != viewKindBuiltin || rec.Builtin == nil ||
		rec.Builtin.Surface != builtinSurfaceCodeNew || s.vm.byID[rec.ID] != rec {
		s.respondError(id, "builtin_not_found", "no matching New Code Session buffer", audit,
			map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
		return
	}
	next := rec.Builtin.clone()
	changed := false
	provided := false
	if v := jsonGet(req, "draft"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !validCodeNewDraft(v.Str) {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("draft must be valid UTF-8 text up to %d bytes without control characters", codeNewDraftMaxBytes),
				audit, map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.Draft != v.Str {
			next.Draft = v.Str
			changed = true
		}
	}
	if v := jsonGet(req, "draft_cursor"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > codeNewDraftMaxBytes {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("draft_cursor must be between 0 and %d", codeNewDraftMaxBytes), audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.DraftCursor != n {
			next.DraftCursor = n
			changed = true
		}
	}
	if v := jsonGet(req, "focus"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !validCodeNewFocus(v.Str) {
			s.respondError(id, "invalid_request", "focus must be title or mounts", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		f := v.Str
		if f == "" {
			f = "title"
		}
		provided = true
		if next.Focus != f {
			next.Focus = f
			changed = true
		}
	}
	if v := jsonGet(req, "mount_cursor"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > builtinMaxScroll {
			s.respondError(id, "invalid_request", "mount_cursor out of range", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.MountCursor != n {
			next.MountCursor = n
			changed = true
		}
	}
	if v := jsonGet(req, "mount_scroll"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 || n > builtinMaxScroll {
			s.respondError(id, "invalid_request", "mount_scroll out of range", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.MountScroll != n {
			next.MountScroll = n
			changed = true
		}
	}
	if v := jsonGet(req, "initial_prompt"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "initial_prompt must be a boolean", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.InitialPrompt != v.Boolean {
			next.InitialPrompt = v.Boolean
			changed = true
		}
	}
	if v := jsonGet(req, "mounts"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONArray || len(v.Items) > codeNewMountMax {
			s.respondError(id, "invalid_request",
				fmt.Sprintf("mounts must be an array of at most %d paths", codeNewMountMax), audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		mounts := make([]string, 0, len(v.Items))
		for _, it := range v.Items {
			if it.Kind != JSONString || !validCodeNewMountPath(it.Str) {
				s.respondError(id, "invalid_request", "mounts entries must be valid non-empty path strings", audit,
					map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
				return
			}
			mounts = append(mounts, it.Str)
		}
		provided = true
		if !equalStringSlice(next.Mounts, mounts) {
			next.Mounts = mounts
			changed = true
		}
	}
	if v := jsonGet(req, "mounts_set"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "mounts_set must be a boolean", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.MountsSet != v.Boolean {
			next.MountsSet = v.Boolean
			changed = true
		}
	}
	if v := jsonGet(req, "agent"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !validCodeNewAgent(v.Str) {
			s.respondError(id, "invalid_request", "agent must be a non-empty control-free string up to 64 bytes", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.Agent != v.Str {
			next.Agent = v.Str
			changed = true
		}
	}
	if v := jsonGet(req, "thinking"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !validCodeNewThinking(v.Str) {
			s.respondError(id, "invalid_request", "thinking must be mid, full, or zen", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.Thinking != v.Str {
			next.Thinking = v.Str
			changed = true
		}
	}
	if v := jsonGet(req, "provider"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !validCodeNewModelField(v.Str, 128) {
			s.respondError(id, "invalid_request", "provider must be a control-free string up to 128 bytes", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.Provider != v.Str {
			next.Provider = v.Str
			changed = true
		}
	}
	if v := jsonGet(req, "model"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !validCodeNewModelField(v.Str, 128) {
			s.respondError(id, "invalid_request", "model must be a control-free string up to 128 bytes", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.Model != v.Str {
			next.Model = v.Str
			changed = true
		}
	}
	if v := jsonGet(req, "variant"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || !validCodeNewModelField(v.Str, 64) {
			s.respondError(id, "invalid_request", "variant must be a control-free string up to 64 bytes", audit,
				map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
			return
		}
		provided = true
		if next.Variant != v.Str {
			next.Variant = v.Str
			changed = true
		}
	}
	if !provided {
		s.respondError(id, "invalid_request",
			"builtin update needs draft, draft_cursor, focus, mounts, mounts_set, mount_cursor, mount_scroll, initial_prompt, agent, thinking, provider, model, or variant",
			audit, map[string]any{"op": "builtin", "action": "update", "no_mutation": true})
		return
	}
	if !changed {
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "action": "update", "changed": false,
			"view_id": rec.ID, "surface": next.Surface, "builtin": next,
			"view": s.snapView(&snap),
		}, audit)
		return
	}
	rec.Builtin = next
	rec.contentRev++
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{
		"ok": true, "action": "update", "changed": true,
		"view_id": rec.ID, "surface": next.Surface, "builtin": next,
		"view": s.snapView(&snap),
	}, audit)
	s.publish(snap)
}

func equalStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// resolveBuiltinSelectTarget resolves an explicit surface/builtin target (or a
// view ID when handled by caller); it returns nil when not resolvable here.
func (s *contextService) resolveBuiltinSelectTarget(req *JsonVal, spec builtinSurfaceSpec, surfacePresent bool) *serviceViewRec {
	if surfacePresent {
		if spec.ByDir {
			if dir, errMsg := s.builtinDirForRequest(req); errMsg == "" {
				if r := s.vm.codeSessionsViewByDir(dir); r != nil {
					return r
				}
			}
			if s.vm.focus != "" {
				if r := s.vm.byID[s.vm.focus]; r != nil && r.Kind == viewKindBuiltin && r.Surface == spec.Surface {
					return r
				}
			}
			return nil
		}
		if spec.Multi {
			if s.vm.focus != "" {
				if r := s.vm.byID[s.vm.focus]; r != nil && r.Kind == viewKindBuiltin && r.Surface == spec.Surface {
					return r
				}
			}
			if recs := s.vm.codeNewViewRecords(); len(recs) > 0 {
				return recs[0]
			}
			return nil
		}
		if rec := s.vm.byBuiltin[spec.Surface]; rec != nil && s.vm.byID[rec.ID] == rec {
			return rec
		}
		return nil
	}
	return nil
}

// handleBury hides/demotes the focused view to the bottom of the shared MRU
// ring and switches the active pane to the top other view (Electron
// Pane.bury/Buf.bury/Buf.top). It never removes buffers/views or unsaved
// edits/Code sessions. With no other ring view it is a no-op that does not
// bump seq or publish (ok=true, changed=false, reason=single_buffer/no_focus).
func (s *contextService) handleBury(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if s.vm == nil {
		s.respondError(id, "event_failed", "no view manager", audit, nil)
		return
	}
	var target *serviceViewRec
	if jsonFieldPresent(req, "view") || jsonFieldPresent(req, "session") ||
		jsonFieldPresent(req, "path") || jsonFieldPresent(req, "dir") {
		rec, code, msg := s.resolveViewTarget(req)
		if rec == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		target = rec
	} else if s.vm.focus != "" {
		target = s.vm.byID[s.vm.focus]
	}
	if target == nil {
		if p := s.vm.activePaneState(); p != nil && p.View != "" {
			target = s.vm.byID[p.View]
		}
	}
	p := s.vm.activePaneState()
	if target != nil {
		if tp := s.vm.paneForView(target.ID); tp != nil {
			p = tp
		}
	}
	if target == nil {
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": "bury", "changed": false,
			"reason": "no_focus", "buried": "", "focus": s.vm.focus,
		}
		if p != nil {
			fields["pane"] = p.ID
		}
		s.respond(id, fields, audit)
		return
	}
	if s.vm.ringIndex(target.ID) < 0 {
		// Defensive: a live focused view should always be in the ring.
		s.vm.ringMoveFront(target.ID)
	}
	ringBefore := s.vm.ringSnapshot()
	otherID, changed := s.vm.ringBury(target.ID)
	if changed == false {
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": "bury", "changed": false,
			"reason": "single_buffer", "buried": target.ID,
			"focus": s.vm.focus, "ring": s.vm.ringSnapshot(),
		}
		if p != nil {
			fields["pane"] = p.ID
		}
		s.respond(id, fields, audit)
		return
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	if s.vm.activateView(s.core, p, otherID, true) == false {
		s.vm.ring = append([]string(nil), ringBefore...)
		s.respondError(id, "event_failed", "cannot activate buried target: "+otherID, audit, nil)
		return
	}
	s.cleanupUnreferencedProcessesViews()
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "action": "bury", "changed": true,
		"buried": target.ID, "buried_view": target.ID, "focus": s.vm.focus,
		"pane": p.ID, "ring": s.vm.ringSnapshot(),
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handlePane(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "focus"
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		action = *v
	}
	switch action {
	case "split":
		orientation := "vertical"
		if v, errMsg := optStringField(req, "orientation"); errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit, nil)
			return
		} else if v != nil {
			if *v != "vertical" && *v != "horizontal" {
				s.respondError(id, "invalid_request", "orientation must be vertical or horizontal", audit, nil)
				return
			}
			orientation = *v
		}
		p, perr := s.resolvePaneTarget(req)
		if p == nil {
			s.respondError(id, "pane_not_found", perr, audit, nil)
			return
		}
		viewID := ""
		if jsonGet(req, "view") != nil || jsonGet(req, "session") != nil || jsonGet(req, "path") != nil || jsonGet(req, "dir") != nil {
			rec, code, msg := s.resolveViewTarget(req)
			if rec == nil {
				s.respondError(id, code, msg, audit, nil)
				return
			}
			viewID = rec.ID
		} else {
			viewID = p.View
		}
		newPane, ok := s.vm.splitPane(p.ID, orientation, viewID, s.core)
		if !ok || newPane == nil {
			s.respondError(id, "event_failed", "cannot split pane", audit, nil)
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": action,
			"pane": newPane.ID, "focus": s.vm.focus,
		}, audit)
		s.publish(snap)
		return
	case "focus":
		v := jsonGet(req, "pane")
		if v == nil || v.Kind != JSONString {
			s.respondError(id, "invalid_request", "pane focus needs a string pane id", audit, nil)
			return
		}
		p := s.vm.findPane(v.Str)
		if p == nil {
			s.respondError(id, "pane_not_found", "unknown pane: "+v.Str, audit, nil)
			return
		}
		s.vm.focusPaneDeterministic(s.core, p)
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{"ok": true, "view": s.snapView(&snap), "action": action, "pane": p.ID, "focus": s.vm.focus}, audit)
		s.publish(snap)
		return
	case "close":
		p, code, msg := s.resolvePaneLifecycleTarget(req)
		if p == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		closed, ok := s.vm.closePane(s.core, p.ID)
		if ok && closed != nil {
			s.cleanupUnreferencedProcessesViews()
		}
		if !ok || closed == nil {
			if len(s.vm.allPanes()) <= 1 {
				s.respondError(id, "last_pane", "cannot close the last pane: "+p.ID,
					audit, map[string]any{"pane": p.ID})
				return
			}
			s.respondError(id, "pane_not_found", "cannot close pane: "+p.ID, audit,
				map[string]any{"pane": p.ID})
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": action,
			"pane": s.vm.activePane, "focus": s.vm.focus,
			"closed_pane": closed.ID, "closed_panes": []string{closed.ID},
			"changed": true,
		}, audit)
		s.publish(snap)
		return
	case "max":
		p, code, msg := s.resolvePaneLifecycleTarget(req)
		if p == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		closedPanes, changed, ok := s.vm.maximizePane(s.core, p.ID)
		if ok && changed {
			s.cleanupUnreferencedProcessesViews()
		}
		if !ok {
			s.respondError(id, "pane_not_found", "unknown pane: "+p.ID, audit,
				map[string]any{"pane": p.ID})
			return
		}
		if !changed {
			snap := s.makeSnapshot(audit)
			s.respond(id, map[string]any{
				"ok": true, "view": s.snapView(&snap), "action": action,
				"pane": p.ID, "focus": s.vm.focus,
				"closed_panes": closedPanes, "changed": false,
			}, audit)
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": action,
			"pane": p.ID, "focus": s.vm.focus,
			"closed_panes": closedPanes, "changed": true,
		}, audit)
		s.publish(snap)
		return
	case "resize":
		splitPath := ""
		if v, errMsg := optStringField(req, "split"); errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		} else if v != nil {
			splitPath = *v
			if splitPath == "" {
				s.respondError(id, "invalid_request", "split must not be empty", audit,
					map[string]any{"action": "resize", "no_mutation": true})
				return
			}
		}
		orientation := ""
		if v, errMsg := optStringField(req, "orientation"); errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		} else if v != nil {
			if *v != "vertical" && *v != "horizontal" {
				s.respondError(id, "invalid_request",
					"orientation must be vertical or horizontal", audit,
					map[string]any{"action": "resize", "no_mutation": true})
				return
			}
			orientation = *v
		}
		edge := ""
		if v, errMsg := optStringField(req, "edge"); errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		} else if v != nil {
			edge = *v
		}
		paneID := ""
		if v := jsonGet(req, "pane"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "pane must be a string", audit,
					map[string]any{"action": "resize", "no_mutation": true})
				return
			}
			paneID = v.Str
		}
		ratioV, errMsg := optFloatField(req, "ratio")
		if errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		}
		deltaV, errMsg := optFloatField(req, "delta")
		if errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		}
		if (ratioV == nil) == (deltaV == nil) {
			s.respondError(id, "invalid_request",
				"pane resize needs exactly one of ratio or delta", audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		}
		if ratioV != nil && (*ratioV <= 0 || *ratioV >= 1) {
			s.respondError(id, "invalid_request",
				"ratio must be a finite fraction between 0 and 1", audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		}
		if deltaV != nil && (*deltaV < -1 || *deltaV > 1) {
			s.respondError(id, "invalid_request",
				"delta must be between -1 and 1", audit,
				map[string]any{"action": "resize", "no_mutation": true})
			return
		}
		if splitPath == "" && paneID != "" {
			if p := s.vm.findPane(paneID); p != nil {
				s.vm.activateTabForPane(p)
			}
		}
		node, path, code, msg := s.vm.resolveSplitTarget(splitPath, paneID, orientation, edge)
		if node == nil {
			extra := map[string]any{
				"action": "resize", "no_mutation": true,
				"split": splitPath, "pane": paneID,
			}
			s.respondError(id, code, msg, audit, extra)
			return
		}
		oldRatio := splitRatioOr(node.Ratio)
		var newRatio float64
		if ratioV != nil {
			newRatio = clampSplitRatio(*ratioV)
		} else {
			newRatio = clampSplitRatio(oldRatio + *deltaV)
		}
		newRatio = math.Round(newRatio*1e6) / 1e6
		if math.Abs(newRatio-oldRatio) < 1e-9 {
			snap := s.makeSnapshot(audit)
			s.respond(id, map[string]any{
				"ok": true, "view": s.snapView(&snap), "action": action,
				"split": path, "orientation": node.Orientation,
				"ratio": oldRatio, "previous_ratio": oldRatio,
				"changed": false, "no_mutation": true,
			}, audit)
			return
		}
		node.Ratio = newRatio
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respond(id, map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": action,
			"split": path, "orientation": node.Orientation,
			"ratio": node.Ratio, "previous_ratio": oldRatio,
			"changed": true,
		}, audit)
		s.publish(snap)
		return
	default:
		s.respondError(id, "invalid_request",
			fmt.Sprintf("unknown pane action: %s (supported: split, focus, close, max, resize)", TruncBytes(action, 40)),
			audit, nil)
		return
	}
}

func (s *contextService) handleHistory(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "back"
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		action = *v
	}
	p, perr := s.resolvePaneTarget(req)
	if p == nil {
		s.respondError(id, "pane_not_found", perr, audit, nil)
		return
	}
	if len(p.History) == 0 {
		s.respondError(id, "event_failed", "pane history is empty", audit, nil)
		return
	}
	pos := p.HistoryIndex
	switch action {
	case "back":
		if pos > 0 {
			pos--
		}
	case "forward":
		if pos < len(p.History)-1 {
			pos++
		}
	default:
		s.respondError(id, "invalid_request", "history action must be back or forward", audit, nil)
		return
	}
	p.HistoryIndex = pos
	vid := p.History[pos]
	// Activate without pushing a new history entry.
	rec := s.vm.byID[vid]
	if rec == nil {
		s.respondError(id, "view_not_found", "history view missing", audit, nil)
		return
	}
	s.vm.activateView(s.core, p, vid, false)
	s.cleanupUnreferencedProcessesViews()
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{"ok": true, "view": s.snapView(&snap), "action": action, "focus": vid, "pane": p.ID}, audit)
	s.publish(snap)
}

// handleViewInset sets the transient window-owned bottom inset for a pane
// (active Code prompt/steer panel height). It is display geometry only: no
// context seq bump, no content mutation, and never persisted/restored.
func (s *contextService) handleViewInset(req *JsonVal, id any, audit *auditMeta) {
	if s.vm == nil {
		s.respondError(id, "event_failed", "no view manager", audit, nil)
		return
	}
	p, perr := s.resolvePaneTarget(req)
	if p == nil {
		code := "pane_not_found"
		if strings.Contains(perr, "must be") {
			code = "invalid_request"
		}
		s.respondError(id, code, perr, audit, nil)
		return
	}
	rowsPtr, errMsg := optIntField(req, "rows")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	if rowsPtr == nil {
		s.respondError(id, "invalid_request", "rows is required", audit, nil)
		return
	}
	rows := *rowsPtr
	if rows < 0 || rows > 1000 {
		s.respondError(id, "invalid_request", "rows must be in 0..1000", audit, nil)
		return
	}
	old := s.vm.paneBottomInset(p.ID)
	changed := old != rows
	if changed {
		s.vm.setPaneBottomInset(p.ID, rows)
		if s.cur != nil {
			if rows > 0 {
				if s.cur.insetPanes == nil {
					s.cur.insetPanes = make(map[string]bool)
				}
				s.cur.insetPanes[p.ID] = true
			} else {
				delete(s.cur.insetPanes, p.ID)
			}
		}
	}
	windowed := s.cur != nil && s.cur.windowed
	granted := true
	if s.cur != nil {
		granted = s.cur.processesGranted
	} else {
		granted = s.procAccessMode != "off"
	}
	v := s.buildServiceViewModeFor(windowed, granted)
	s.respond(id, map[string]any{
		"ok": true, "pane": p.ID, "rows": rows, "changed": changed, "view": v,
	}, audit)
}

func (s *contextService) handleViewScroll(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	var p *paneState
	if v := jsonGet(req, "pane"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "pane must be a string", audit, nil)
			return
		}
		p = s.vm.findPane(v.Str)
		if p == nil {
			s.respondError(id, "pane_not_found", "unknown pane: "+v.Str, audit, nil)
			return
		}
	} else if jsonGet(req, "view") != nil || jsonGet(req, "session") != nil || jsonGet(req, "path") != nil || jsonGet(req, "dir") != nil {
		rec, code, msg := s.resolveViewTarget(req)
		if rec == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		p = s.vm.paneShowingView(rec.ID)
		if p == nil {
			// view exists but is not shown; reject cleanly
			s.respondError(id, "event_failed", "view is not in a pane", audit, nil)
			return
		}
	} else {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	if rec := s.vm.byID[p.View]; rec != nil && rec.Kind == viewKindProcesses {
		if s.cur == nil || !s.cur.processesGranted {
			respondProcessesDenied(s, id, audit, "view-scroll")
			return
		}
	}
	x, y := p.ScrollX, p.ScrollY
	oldY := p.ScrollY
	hasY := false
	if v, errMsg := optIntField(req, "x"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		if *v < 0 {
			s.respondError(id, "invalid_request", "x must be non-negative", audit, nil)
			return
		}
		x = *v
	}
	if v, errMsg := optIntField(req, "y"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		if *v < 0 {
			s.respondError(id, "invalid_request", "y must be non-negative", audit, nil)
			return
		}
		y = *v
		hasY = true
	}
	if v, errMsg := optIntField(req, "dx"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		x += *v
	}
	if v, errMsg := optIntField(req, "dy"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		y += *v
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	// Clamp against the active view's line count and pane viewport rows.
	layout, _, _ := s.vm.buildLayout(s.core)
	var vp *viewPaneViewport
	var findVP func(n *layoutNodeView)
	findVP = func(n *layoutNodeView) {
		if n == nil || vp != nil {
			return
		}
		if n.Kind == "pane" && n.ID == p.ID {
			vp = n.Viewport
			return
		}
		for _, c := range n.Children {
			findVP(c)
		}
	}
	findVP(layout.Root)
	paneRows := 1
	paneCols := 80
	if vp != nil && vp.Rows > 0 {
		paneRows = vp.Rows
		if vp.Cols > 0 {
			paneCols = vp.Cols
		}
	}
	maxScroll := 0
	if rec := s.vm.byID[p.View]; rec != nil {
		if rec.Kind == viewKindBuiltin && (rec.Builtin == nil || rec.Builtin.LineCount <= 0) {
			// Host-rendered built-in content length is not known to the service;
			// preserve per-pane scroll (bounded) so split panes stay independent.
			maxScroll = builtinMaxScroll
			if y > maxScroll {
				y = maxScroll
			}
		} else {
			lines := s.vm.viewLineCountForCols(s.core, rec, paneCols)
			tableRows := s.vm.effectiveTableRowsForPane(p.ID, rec, paneRows)
			maxScroll = lines - tableRows
			if maxScroll < 0 {
				maxScroll = 0
			}
			if y > maxScroll {
				if !hasY && oldY > maxScroll && p.codeOverscroll &&
					rec.Kind == viewKindExternal && rec.External != nil {
					// Keep the toggled row anchored while the reader scrolls up
					// out of an overscrolled collapsed-details viewport.
					if y > oldY {
						y = oldY
					}
				} else {
					y = maxScroll
				}
			}
		}
	} else {
		y = 0
	}
	p.ScrollX = x
	p.ScrollY = y
	if y <= maxScroll {
		p.codeOverscroll = false
	}
	if rec := s.vm.byID[p.View]; rec != nil &&
		((rec.Kind == viewKindExternal && rec.External != nil) ||
			outputFollowsBottom(rec)) {
		p.codeFollowInit = true
		p.codeFollowBottom = y == maxScroll
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{
		"ok": true, "view": s.snapView(&snap), "pane": p.ID,
		"scroll": viewScroll{X: x, Y: y},
	}, audit)
	if s.cur != nil && s.cur.windowed {
		// The requester's scroll response already carries the authoritative
		// view/seq. Avoid duplicating the full windowed snapshot as an event on
		// the same connection; other subscribers still receive the update.
		s.publishExcept(snap, s.cur)
	} else {
		s.publish(snap)
	}
}

// containerPlaceholderView maps a stale host prompt target (the temporary
// pending-<buffer> session id a host saw before attach) to the buffer's live
// view so prompts submitted just across the attach boundary still land.
func (s *contextService) containerPlaceholderView(session string) *serviceViewRec {
	if !strings.HasPrefix(session, "pending-") {
		return nil
	}
	for _, entry := range s.containers {
		if entry == nil || entry.closed || entry.Placeholder != session || entry.ViewID == "" {
			continue
		}
		if rec := s.vm.byID[entry.ViewID]; rec != nil && rec.Kind == viewKindExternal && rec.External != nil {
			return rec
		}
	}
	return nil
}

func externalSubagentsFilterMode(ext *externalViewState) string {
	if ext != nil && ext.SubagentsFilter == "active" {
		return "active"
	}
	return "all"
}

// codeFilterRootRec walks a Code view/subagent session up to the root Code
// session's view that owns the per-buffer Assist lane filter state.
func (s *contextService) codeFilterRootRec(rec *serviceViewRec) *serviceViewRec {
	if s == nil || s.vm == nil || rec == nil || rec.External == nil {
		return rec
	}
	root := rec
	for guard := 0; guard < 8; guard++ {
		ext := root.External
		if ext == nil {
			break
		}
		parentID := ext.ParentSessionID
		if parentID == "" || parentID == ext.SessionID {
			break
		}
		parent := s.vm.findExternal(s.adapterRefForExt(ext), parentID)
		if parent == nil || parent == root || parent.External == nil ||
			parent.Kind != viewKindExternal {
			break
		}
		root = parent
	}
	return root
}

func (s *contextService) resolveCodeSession(req *JsonVal) (*serviceViewRec, string, string) {
	id, present, code, msg := s.adapterSelectors(req)
	if code != "" {
		return nil, code, msg
	}
	if present {
		if _, c, m := s.lookupAdapterID(id); c != "" {
			return nil, c, m
		}
	}
	if v := jsonGet(req, "session"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "session must be a string"
		}
		if present {
			rec := s.vm.findExternal(id, v.Str)
			if rec == nil || rec.External == nil {
				rec = s.containerPlaceholderView(v.Str)
				if rec == nil || s.adapterRefForExt(rec.External) != id {
					return nil, "session_not_found", "unknown opencode session: " + v.Str
				}
			}
			return rec, "", ""
		}
		matches := s.vm.findExternalBySession(v.Str)
		if len(matches) == 0 {
			rec := s.containerPlaceholderView(v.Str)
			if rec == nil {
				return nil, "session_not_found", "unknown opencode session: " + v.Str
			}
			return rec, "", ""
		}
		if len(matches) > 1 {
			return nil, "session_ambiguous",
				"opencode session " + v.Str + " exists on multiple adapters; specify adapter"
		}
		return matches[0], "", ""
	}
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "view must be a string"
		}
		rec := s.vm.byID[v.Str]
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			return nil, "session_not_found", "unknown opencode view: " + v.Str
		}
		if present && s.adapterRefForExt(rec.External) != id {
			return nil, "session_required",
				"code op needs a session on adapter " + id + " or focused Code view"
		}
		return rec, "", ""
	}
	if s.vm.focus != "" {
		if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind == viewKindExternal && rec.External != nil {
			if present == false || s.adapterRefForExt(rec.External) == id {
				return rec, "", ""
			}
			return nil, "session_required",
				"code op needs a session on adapter " + id + " or focused Code view"
		}
	}
	return nil, "session_required", "code op needs a session or focused Code view"
}

func applyExternalPromptStarted(ext *externalViewState, delivery, text, subID, agent string) {
	if ext == nil {
		return
	}
	if agent == "" {
		agent = ext.Agent
	}
	ext.clearActiveError()
	ext.clearAwaitingUser()
	if delivery == "steer" {
		if subID != "" {
			ext.setQueued(subID, text, agent, 0)
		} else {
			ext.Prompt.Queued = append(ext.Prompt.Queued, externalQueuedPrompt{
				Text: text, Time: time.Now().UnixMilli(), Agent: agent,
			})
		}
		ext.Prompt.Active = true
		if ext.Lane == "subagent" {
			if ext.Status != "running" {
				ext.Status = "running"
			}
		} else if ext.Status != "busy" {
			ext.Status = "busy"
		}
		return
	}
	ext.Prompt.Last = text
	ext.Prompt.LastID = subID
	ext.Prompt.LastAgent = agent
	if subID != "" {
		/* Remember the submission-time agent until inbox delivery even for
		 * ordinary queue prompts (no pending row is drawn). */
		ext.holdQueued(subID, text, agent, 0, false)
	}
	ext.Prompt.Active = true
	if ext.Lane == "subagent" {
		if ext.Status != "running" {
			ext.Status = "running"
		}
	} else if ext.Status != "busy" {
		ext.Status = "busy"
	}
}

func codePromptDelivery(ext *externalViewState, op string) string {
	if op == "code-steer" {
		return "steer"
	}
	if op == "code-prompt" && ext != nil &&
		(ext.Prompt.Active || ext.Status == "busy" || ext.Status == "running") {
		return "steer"
	}
	return "queue"
}

func (s *contextService) handleCodeOp(op string, req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	rec, code, msg := s.resolveCodeSession(req)
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	ext := rec.External
	sid := ext.SessionID
	if (op == "code-prompt" || op == "code-steer") && ext.BufferID != "" &&
		strings.HasPrefix(sid, "pending-") {
		if entry := s.containerEntry(ext.BufferID); entry != nil && entry.Pending {
			textV := jsonGet(req, "text")
			if textV == nil || textV.Kind != JSONString || textV.Str == "" {
				s.respondError(id, "invalid_request", op+" needs a non-empty string text", audit, nil)
				return
			}
			if len(textV.Str) > 65536 {
				s.respondError(id, "invalid_request", "prompt text is too large", audit, nil)
				return
			}
			delivery := codePromptDelivery(ext, op)
			if op == "code-prompt" {
				/* No live turn exists before the container session starts;
				 * keep pending prompts on the queue path (matching the old
				 * always-idle placeholder behavior) while showing busy. */
				delivery = "queue"
			}
			entry.Prompts = append(entry.Prompts, containerPendingPrompt{Text: textV.Str, Delivery: delivery, Agent: ext.Agent})
			/* Show the submitted prompt and busy indicator immediately on the
			 * pending placeholder (Bred marks a sent prompt busy right away);
			 * the attach replay sets the same fields once the real session
			 * exists, and a failed ensure clears Active via markReattachError. */
			ext.Prompt.Active = true
			ext.Prompt.Last = textV.Str
			ext.Prompt.LastID = ""
			ext.Prompt.LastAgent = ext.Agent
			ext.clearAwaitingUser()
			if ext.Lane == "subagent" {
				if ext.Status != "running" {
					ext.Status = "running"
				}
			} else if ext.Status != "busy" {
				ext.Status = "busy"
			}
			ext.refreshDerived()
			s.pinCodeViewBottom(rec.ID)
			s.seq++
			snap := s.makeSnapshot(audit)
			fields := map[string]any{
				"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
				"adapter_id": entry.AdapterID, "action": "session." + delivery + ".pending",
				"session_id": sid, "pending": true,
			}
			s.respond(id, fields, audit)
			s.publish(snap)
			return
		}
	}
	if ext.BufferID != "" {
		if entry := s.containerEntry(ext.BufferID); entry != nil {
			if op == "code-prompt" || op == "code-steer" {
				if entry.NetStale || entry.Restarting {
					textV := jsonGet(req, "text")
					if textV == nil || textV.Kind != JSONString || textV.Str == "" {
						s.respondError(id, "invalid_request", op+" needs a non-empty string text", audit, nil)
						return
					}
					if len(textV.Str) > 65536 {
						s.respondError(id, "invalid_request", "prompt text is too large", audit, nil)
						return
					}
					delivery := codePromptDelivery(ext, op)
					if op == "code-prompt" || entry.Restarting {
						delivery = "queue"
					}
					entry.Prompts = append(entry.Prompts, containerPendingPrompt{Text: textV.Str, Delivery: delivery, Agent: ext.Agent})
					if !entry.Restarting && !s.beginContainerRestart(entry) {
						if !entry.Pending {
							entry.Prompts = entry.Prompts[:len(entry.Prompts)-1]
							s.respondError(id, "supervisor_unavailable",
								"container supervisor is not available", audit,
								map[string]any{"op": op, "session_id": sid, "no_mutation": true})
							return
						}
					}
					ext.clearActiveError()
					ext.clearRetry()
					ext.clearAwaitingUser()
					if op == "code-prompt" {
						ext.Prompt.Last = textV.Str
						ext.Prompt.LastID = ""
						ext.Prompt.LastAgent = ext.Agent
						ext.Prompt.Active = true
						if ext.Lane == "subagent" {
							if ext.Status != "running" {
								ext.Status = "running"
							}
						} else if ext.Status != "busy" {
							ext.Status = "busy"
						}
					} else {
						applyExternalPromptStarted(ext, delivery, textV.Str, "", ext.Agent)
					}
					ext.refreshDerived()
					s.pinCodeViewBottom(rec.ID)
					s.seq++
					snap := s.makeSnapshot(audit)
					fields := map[string]any{
						"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
						"adapter": entry.DisplayName, "adapter_id": entry.AdapterID,
						"action":     "session." + delivery + ".pending",
						"session_id": sid, "pending": true,
						"container_restart": "network_change",
					}
					s.respond(id, fields, audit)
					s.publish(snap)
					return
				}
			}
			if op == "code-interrupt" && (entry.Restarting ||
				(entry.NetStale && !entry.Pending)) {
				restarted := true
				if !entry.Restarting {
					restarted = s.beginContainerRestart(entry)
				}
				if restarted {
					ext.stopped = true
					if ext.Lane == "subagent" {
						ext.Status = "stopped"
					} else {
						ext.Status = "idle"
					}
					ext.Prompt.Active = false
					ext.clearActiveError()
					ext.clearRetry()
					ext.clearAwaitingUser()
					ext.refreshDerived()
					if ext.Lane == "subagent" {
						s.syncChildLaneStatus(entry.AdapterID, ext)
					}
					s.seq++
					snap := s.makeSnapshot(audit)
					s.respond(id, map[string]any{
						"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
						"adapter": entry.DisplayName, "adapter_id": entry.AdapterID,
						"action": "code.interrupt", "session_id": sid,
						"interrupted": true, "container_restart": "network_change",
					}, audit)
					s.publish(snap)
					return
				}
			}
		}
	}
	adapterEntry, code, msg := s.adapterForRec(rec, op)
	if adapterEntry == nil {
		fields := map[string]any{"op": op, "session_id": sid}
		if s.extAdapterRefField(ext) != "" {
			fields["adapter_id"] = s.extAdapterRefField(ext)
		}
		s.respondError(id, code, msg, audit, fields)
		return
	}
	adapter := adapterEntry.Adapter
	var result AdapterResult
	var err error
	apply := func() {}
	switch op {
	case "code-prompt", "code-steer":
		textV := jsonGet(req, "text")
		if textV == nil || textV.Kind != JSONString || textV.Str == "" {
			s.respondError(id, "invalid_request", op+" needs a non-empty string text", audit, nil)
			return
		}
		if len(textV.Str) > 65536 {
			s.respondError(id, "invalid_request", "prompt text is too large", audit, nil)
			return
		}
		delivery := codePromptDelivery(ext, op)
		agent := ext.Agent
		result, err = adapter.Prompt(sid, textV.Str, delivery)
		if err == nil {
			text := textV.Str
			subID := result.SubmissionID
			apply = func() {
				applyExternalPromptStarted(ext, delivery, text, subID, agent)
			}
		}
	case "code-interrupt":
		result, err = adapter.Interrupt(sid)
		if err == nil {
			apply = func() {
				ext.stopped = true
				if ext.Lane == "subagent" {
					ext.Status = "stopped"
				} else {
					ext.Status = "idle"
				}
				ext.Prompt.Active = false
				ext.clearRetry()
				ext.clearAwaitingUser()
			}
		}
	case "code-permission":
		decision := getStrReq(req, "decision")
		if decision == "" {
			decision = "once"
		}
		if decision != "once" && decision != "always" && decision != "reject" {
			s.respondError(id, "invalid_request", "decision must be once, always, or reject", audit, nil)
			return
		}
		rid := getStrReq(req, "request_id")
		if rid == "" {
			if len(ext.Permissions) == 0 {
				s.respondError(id, "permission_not_found", "no pending permission request", audit, nil)
				return
			}
			rid = ext.Permissions[0].ID
		} else if !hasPermission(ext, rid) {
			s.respondError(id, "permission_not_found", "unknown pending permission: "+rid, audit, nil)
			return
		}
		result, err = adapter.AnswerPermission(sid, rid, decision)
		if err == nil {
			apply = func() {
				keep := ext.Permissions[:0]
				for _, p := range ext.Permissions {
					if p.ID == rid {
						continue
					}
					keep = append(keep, p)
				}
				ext.Permissions = keep
				ext.refreshDerived()
			}
		}
	case "code-question":
		fid := getStrReq(req, "form_id")
		if fid == "" {
			if len(ext.Questions) == 0 {
				s.respondError(id, "question_not_found", "no pending question", audit, nil)
				return
			}
			fid = ext.Questions[0].ID
		} else if !hasQuestion(ext, fid) {
			s.respondError(id, "question_not_found", "unknown pending question: "+fid, audit, nil)
			return
		}
		cancel := false
		if v := jsonGet(req, "cancel"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "cancel must be a boolean", audit, nil)
				return
			}
			cancel = v.Boolean
		}
		answer := map[string]any{}
		if v := jsonGet(req, "answer"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONObject {
				s.respondError(id, "invalid_request", "answer must be an object", audit, nil)
				return
			}
			if m, ok := jsonValToAny(v).(map[string]any); ok {
				answer = m
			}
		}
		result, err = adapter.AnswerQuestion(sid, fid, answer, cancel)
		if err == nil {
			settleStatus := "answered"
			if cancel {
				settleStatus = "cancelled"
			}
			apply = func() {
				if !ext.settleQuestion(fid, settleStatus) {
					ext.refreshDerived()
				}
			}
		}
	}
	if err != nil {
		s.respondError(id, "adapter_error", err.Error(), audit,
			map[string]any{"adapter": adapterEntry.displayName(), "adapter_id": adapterEntry.ID,
				"op": op, "session_id": sid})
		return
	}
	apply()
	ext.refreshDerived()
	if ext.Lane == "subagent" {
		s.syncChildLaneStatus(adapterEntry.ID, ext)
	}
	if op == "code-prompt" || op == "code-steer" {
		s.pinCodeViewBottom(rec.ID)
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"adapter": result.Adapter, "adapter_id": adapterEntry.ID, "action": result.Action,
	}
	if fields["adapter"] == "" {
		fields["adapter"] = adapterEntry.displayName()
	}
	if result.SessionID != "" {
		fields["session_id"] = result.SessionID
	}
	if result.SubmissionID != "" {
		fields["submission_id"] = result.SubmissionID
	}
	if result.RequestID != "" {
		fields["request_id"] = result.RequestID
	}
	if result.Delivery != "" {
		fields["delivery"] = result.Delivery
	}
	if result.Decision != "" {
		fields["decision"] = result.Decision
	}
	if result.Interrupted != nil {
		fields["interrupted"] = *result.Interrupted
	}
	if result.Answer != nil {
		fields["answer"] = result.Answer
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) resolveCodeRowTarget(req *JsonVal) (*serviceViewRec, string, string) {
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "view must be a string"
		}
		rec := s.vm.byID[v.Str]
		if rec == nil {
			return nil, "view_not_found", "unknown view: " + v.Str
		}
		if rec.Kind != viewKindExternal || rec.External == nil {
			return nil, "session_not_found", "view " + v.Str + " is not an external Code view"
		}
		sel, present, code, msg := s.adapterSelectors(req)
		if code != "" {
			return nil, code, msg
		}
		if present {
			if _, c, m := s.lookupAdapterID(sel); c != "" {
				return nil, c, m
			}
			if s.adapterRefForExt(rec.External) != sel {
				return nil, "adapter_mismatch", "view " + v.Str + " is not on adapter " + TruncBytes(sel, 80)
			}
		}
		return rec, "", ""
	}
	return s.resolveCodeSession(req)
}

func optRowIndexField(req *JsonVal) (*int, string) {
	if v, errMsg := optIntField(req, "index"); errMsg != "" {
		return nil, errMsg
	} else if v != nil {
		if *v < 0 {
			return nil, "index must be a non-negative integer"
		}
		return v, ""
	}
	if v, errMsg := optIntField(req, "row"); errMsg != "" {
		return nil, errMsg
	} else if v != nil {
		if *v < 0 {
			return nil, "row must be a non-negative integer"
		}
		return v, ""
	}
	return nil, ""
}

func findRowByID(rows []viewRowItem, rowID string) (viewRowItem, bool) {
	for _, r := range rows {
		if r.ID == rowID {
			return r, true
		}
	}
	return viewRowItem{}, false
}

func (s *contextService) respondCodeRow(id any, audit *auditMeta, snap serviceSnapshot, rec *serviceViewRec, ext *externalViewState, action string, row viewRowItem, extra map[string]any) {
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"session": ext.SessionID, "row": row.Row, "row_id": row.ID,
		"row_kind": row.Kind, "action": action, "focus": s.vm.focus,
	}
	if ext.AdapterID != "" {
		fields["adapter_id"] = s.adapterRefForExt(ext)
	}
	for k, v := range extra {
		fields[k] = v
	}
	s.respond(id, fields, audit)
	s.publishAfterViewResponse(snap, audit)
}

func (s *contextService) handleCodeRowOp(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "move"
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		action = *v
	}
	switch action {
	case "move", "select", "activate", "toggle-details", "view-json", "copy-markdown", "remove-from-here":
	default:
		s.respondError(id, "invalid_request",
			fmt.Sprintf("unknown code-row action: %s (supported: move, select, activate, toggle-details, view-json, copy-markdown, remove-from-here)", TruncBytes(action, 40)),
			audit, nil)
		return
	}
	rowID, errMsg := optStringField(req, "row_id")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	if rowID != nil && *rowID == "" {
		s.respondError(id, "invalid_request", "row_id must be a non-empty string", audit, nil)
		return
	}
	index, errMsg := optRowIndexField(req)
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	delta, errMsg := optIntField(req, "delta")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	var actionIndex *int
	if v, errMsg := optIntField(req, "action_index"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		if action != "activate" {
			s.respondError(id, "invalid_request", "action_index is only valid with activate", audit, nil)
			return
		}
		if *v < 0 {
			s.respondError(id, "invalid_request", "action_index must be a non-negative integer", audit, nil)
			return
		}
		actionIndex = v
	}
	openIn := "current"
	orientation := "vertical"
	replace := false
	if action == "activate" {
		if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || (v.Str != "current" && v.Str != "split") {
				s.respondError(id, "invalid_request", "open_in must be current or split", audit, nil)
				return
			}
			openIn = v.Str
		}
		if v := jsonGet(req, "orientation"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString || (v.Str != "vertical" && v.Str != "horizontal") {
				s.respondError(id, "invalid_request", "orientation must be vertical or horizontal", audit, nil)
				return
			}
			orientation = v.Str
		}
		if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
				return
			}
			replace = v.Boolean
		}
	}
	rec, code, msg := s.resolveCodeRowTarget(req)
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	s.syncExternalWrapWidthsForRec(rec)
	ext := rec.External
	rows, _ := buildExternalRows(ext)
	if len(rows) == 0 {
		s.respondError(id, "no_rows", "Code view has no rows", audit,
			map[string]any{"view_id": rec.ID, "session": ext.SessionID})
		return
	}
	targetIdx, hasTarget := ext.rowSelectionIndex(rows)
	if action == "toggle-details" {
		if rowID != nil {
			row, ok := findRowByID(rows, *rowID)
			if !ok {
				s.respondError(id, "row_not_found",
					"no row with id "+TruncBytes(*rowID, 120), audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID, "row_id": *rowID})
				return
			}
			targetIdx = row.Row
		} else if index != nil {
			if *index >= len(rows) {
				s.respondError(id, "row_not_found",
					fmt.Sprintf("row index %d out of range (%d rows)", *index, len(rows)), audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID})
				return
			}
			targetIdx = *index
		} else if !hasTarget {
			s.respondError(id, "no_rows", "Code view has no rows", audit,
				map[string]any{"view_id": rec.ID, "session": ext.SessionID})
			return
		}
		row := rows[targetIdx]
		if (row.Kind != "tool" && row.Kind != "instructions" &&
			row.Kind != "compaction") ||
			row.ToolDetails == "" ||
			strings.HasPrefix(row.ID, "part:") == false {
			s.respondError(id, "no_row_action",
				fmt.Sprintf("row %s (%s) has no toggleable details",
					TruncBytes(row.ID, 120), row.Kind),
				audit, map[string]any{"view_id": rec.ID, "session": ext.SessionID,
					"row": row.Row, "row_id": row.ID, "row_kind": row.Kind})
			return
		}
		partID := strings.TrimPrefix(row.ID, "part:")
		if !ext.toggleDetails(partID) {
			s.respondError(id, "no_row_action",
				"row "+TruncBytes(row.ID, 120)+" has no toggleable details",
				audit, map[string]any{"view_id": rec.ID, "session": ext.SessionID,
					"row": row.Row, "row_id": row.ID, "row_kind": row.Kind})
			return
		}
		s.syncContentRevisions()
		rowsNow, _ := buildExternalRows(ext)
		ext.reconcileRowSelection(rowsNow)
		// Expanding/collapsing details does not follow live output: keep every
		// pane showing this view at its current offset so the toggled row stays
		// put instead of jumping to the new transcript end.
		for _, pp := range s.vm.allPanes() {
			if pp != nil && pp.View == rec.ID {
				pp.codeFollowInit = true
				pp.codeFollowBottom = false
				pp.codeOverscroll = true
			}
		}
		newRow, ok := findRowByID(rowsNow, row.ID)
		if !ok {
			if len(rowsNow) > 0 {
				newRow = rowsNow[0]
			} else {
				s.respondError(id, "no_rows", "Code view has no rows", audit, nil)
				return
			}
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		s.respondCodeRow(id, audit, snap, rec, ext, action, newRow,
			map[string]any{"details": newRow.ToolDetails})
		return
	}
	if action == "view-json" || action == "copy-markdown" || action == "remove-from-here" {
		if delta != nil {
			s.respondError(id, "invalid_request", "delta is not valid with "+action, audit, nil)
			return
		}
		if rowID != nil {
			row, ok := findRowByID(rows, *rowID)
			if !ok {
				s.respondError(id, "row_not_found",
					"no row with id "+TruncBytes(*rowID, 120), audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID, "row_id": *rowID})
				return
			}
			targetIdx = row.Row
		} else if index != nil {
			if *index >= len(rows) {
				s.respondError(id, "row_not_found",
					fmt.Sprintf("row index %d out of range (%d rows)", *index, len(rows)), audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID})
				return
			}
			targetIdx = *index
		} else if !hasTarget {
			s.respondError(id, "no_rows", "Code view has no rows", audit,
				map[string]any{"view_id": rec.ID, "session": ext.SessionID})
			return
		}
		row := rows[targetIdx]
		part := externalPartForRow(ext, row.ID)
		msgID := externalPartMessageID(part)
		if part == nil || msgID == "" {
			s.respondError(id, "no_message",
				"row "+TruncBytes(row.ID, 120)+" is not a message row", audit,
				map[string]any{"view_id": rec.ID, "session": ext.SessionID,
					"row": row.Row, "row_id": row.ID, "row_kind": row.Kind, "no_mutation": true})
			return
		}
		if action == "remove-from-here" {
			if part.Type != "user" {
				s.respondError(id, "not_user_message",
					"row "+TruncBytes(row.ID, 120)+" is not a user message row", audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID,
						"row": row.Row, "row_id": row.ID, "row_kind": row.Kind,
						"message_id": msgID, "no_mutation": true})
				return
			}
			if externalCodeBusy(ext) {
				s.respondError(id, "agent_busy", "Agent is busy", audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID,
						"row": row.Row, "row_id": row.ID, "message_id": msgID,
						"no_mutation": true})
				return
			}
			adapterEntry, acode, amsg := s.adapterForRec(rec, action)
			if adapterEntry == nil {
				fields := map[string]any{"view_id": rec.ID, "session": ext.SessionID,
					"row": row.Row, "row_id": row.ID, "message_id": msgID,
					"no_mutation": true}
				if s.extAdapterRefField(ext) != "" {
					fields["adapter_id"] = s.extAdapterRefField(ext)
				}
				s.respondError(id, acode, amsg, audit, fields)
				return
			}
			reverter, ok := adapterEntry.Adapter.(codeMessageReverter)
			if !ok {
				s.respondError(id, "adapter_error",
					"adapter cannot revert Code messages", audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID,
						"row": row.Row, "row_id": row.ID, "message_id": msgID,
						"adapter": adapterEntry.displayName(), "adapter_id": adapterEntry.ID,
						"no_mutation": true})
				return
			}
			events, err := reverter.RevertMessage(ext.SessionID, msgID)
			if err != nil {
				fields := map[string]any{
					"view_id": rec.ID, "session": ext.SessionID,
					"row": row.Row, "row_id": row.ID, "message_id": msgID,
					"adapter": adapterEntry.displayName(), "adapter_id": adapterEntry.ID,
				}
				if errors.Is(err, ErrOpenCodeSessionBusy) {
					fields["no_mutation"] = true
					s.respondError(id, "agent_busy", "Agent is busy", audit, fields)
					return
				}
				if errors.Is(err, ErrOpenCodeMessageNotFound) {
					fields["no_mutation"] = true
					s.respondError(id, "message_not_found",
						"message not found: "+TruncBytes(msgID, 120), audit, fields)
					return
				}
				if errors.Is(err, ErrOpenCodeSessionNotFound) {
					fields["no_mutation"] = true
					s.respondError(id, "session_not_found",
						"session not found: "+TruncBytes(ext.SessionID, 120), audit, fields)
					return
				}
				if errors.Is(err, ErrOpenCodeRevertCommitted) {
					truncateExternalTranscriptFromPart(ext, part)
					s.seq++
					snap := s.makeSnapshot(audit)
					fields["view"] = s.snapView(&snap)
					fields["no_mutation"] = false
					s.respondError(id, "adapter_error",
						"transcript reload failed after revert", audit, fields)
					s.publish(snap)
					return
				}
				fields["no_mutation"] = true
				s.respondError(id, "adapter_error", err.Error(), audit, fields)
				return
			}
			s.reloadExternalTranscriptAfterRevert(rec, events)
			s.seq++
			snap := s.makeSnapshot(audit)
			rowsNow, _ := buildExternalRows(ext)
			fields := map[string]any{
				"ok": true, "view": s.snapView(&snap),
				"view_id": rec.ID, "session": ext.SessionID,
				"action": "remove-from-here", "message_id": msgID,
				"removed_row_id": row.ID, "removed_row": row.Row,
				"remaining_rows": len(rowsNow), "focus": s.vm.focus,
			}
			if ext.AdapterID != "" {
				fields["adapter_id"] = s.adapterRefForExt(ext)
			}
			s.respond(id, fields, audit)
			s.publish(snap)
			return
		}
		if action == "copy-markdown" {
			markdown := codeMessageMarkdownText(rows, row, part)
			if markdown == "" {
				s.respondError(id, "nothing_to_copy",
					"message has no Markdown to copy", audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID,
						"row": row.Row, "row_id": row.ID, "row_kind": row.Kind,
						"message_id": msgID, "no_mutation": true})
				return
			}
			if len(markdown) > codeMessageMarkdownMaxBytes {
				s.respondError(id, "invalid_request",
					fmt.Sprintf("message Markdown is too large (max %d bytes)", codeMessageMarkdownMaxBytes),
					audit, map[string]any{"view_id": rec.ID, "session": ext.SessionID,
						"row": row.Row, "row_id": row.ID, "message_id": msgID,
						"no_mutation": true})
				return
			}
			fields := map[string]any{
				"ok": true, "view_id": rec.ID, "session": ext.SessionID,
				"row": row.Row, "row_id": row.ID, "row_kind": row.Kind,
				"action": "copy-markdown", "message_id": msgID,
				"markdown_bytes": len(markdown), "focus": s.vm.focus,
				"clipboard": map[string]any{
					"action": "copy-message",
					"text":   markdown,
					"bytes":  len(markdown),
				},
			}
			if ext.AdapterID != "" {
				fields["adapter_id"] = s.adapterRefForExt(ext)
			}
			s.respond(id, fields, audit)
			return
		}
		payload := s.codeMessageJSONObject(ext, msgID, part)
		pretty, jerr := json.MarshalIndent(payload, "", "  ")
		if jerr != nil || len(pretty) == 0 {
			s.respondError(id, "event_failed", "cannot encode message JSON", audit, nil)
			return
		}
		outRec, jcode, jmsg := s.openCodeMessageJSONView(rec, msgID, string(pretty))
		if outRec == nil {
			s.respondError(id, jcode, jmsg, audit, nil)
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "view": s.snapView(&snap),
			"view_id": rec.ID, "session": ext.SessionID, "row": row.Row,
			"row_id": row.ID, "row_kind": row.Kind, "action": "view-json",
			"message_id": msgID, "json_view_id": outRec.ID,
			"json_title": outRec.Title, "json_bytes": len(pretty),
			"focus": s.vm.focus,
		}
		if ext.AdapterID != "" {
			fields["adapter_id"] = s.adapterRefForExt(ext)
		}
		s.respond(id, fields, audit)
		s.publish(snap)
		return
	}
	switch action {
	case "move":
		target := targetIdx
		if index != nil {
			target = *index
			if delta != nil {
				target += *delta
			}
		} else if delta != nil {
			target += *delta
		} else {
			target++
		}
		ext.setRowSelection(rows, target)
	case "select":
		if rowID != nil {
			row, ok := findRowByID(rows, *rowID)
			if !ok {
				s.respondError(id, "row_not_found",
					"no row with id "+TruncBytes(*rowID, 120), audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID, "row_id": *rowID})
				return
			}
			targetIdx = row.Row
		} else if index != nil {
			targetIdx = *index
			if targetIdx >= len(rows) {
				targetIdx = len(rows) - 1
			}
		} else {
			s.respondError(id, "invalid_request", "select needs index or row_id", audit, nil)
			return
		}
		ext.setRowSelection(rows, targetIdx)
	case "activate":
		if rowID != nil {
			row, ok := findRowByID(rows, *rowID)
			if !ok {
				s.respondError(id, "row_not_found",
					"no row with id "+TruncBytes(*rowID, 120), audit,
					map[string]any{"view_id": rec.ID, "session": ext.SessionID, "row_id": *rowID})
				return
			}
			targetIdx = row.Row
		} else if index != nil {
			targetIdx = *index
			if targetIdx >= len(rows) {
				targetIdx = len(rows) - 1
			}
		} else if !hasTarget {
			s.respondError(id, "no_rows", "Code view has no rows", audit,
				map[string]any{"view_id": rec.ID, "session": ext.SessionID})
			return
		}
		row := rows[targetIdx]
		var openAction map[string]any
		var chosenFocus map[string]any
		explicitAction := actionIndex != nil
		hasFocus := false
		hasAdapterAction := false
		if explicitAction {
			if *actionIndex >= len(row.Actions) {
				s.respondError(id, "invalid_request",
					fmt.Sprintf("action_index %d out of range for row %s (%d actions)",
						*actionIndex, TruncBytes(row.ID, 120), len(row.Actions)),
					audit, map[string]any{
						"view_id": rec.ID, "session": ext.SessionID,
						"row": row.Row, "row_id": row.ID,
						"row_kind": row.Kind, "action_index": *actionIndex,
						"action_count": len(row.Actions),
					})
				return
			}
			a := row.Actions[*actionIndex]
			op := GetStr(a, "op")
			switch op {
			case "open-file":
				openAction = a
			case "focus":
				chosenFocus = a
			default:
				s.respondError(id, "no_row_action",
					fmt.Sprintf("row %s (%s) action_index %d (%s) is not activatable via code-row",
						TruncBytes(row.ID, 120), row.Kind, *actionIndex, TruncBytes(op, 40)),
					audit, map[string]any{
						"view_id": rec.ID, "session": ext.SessionID,
						"row": row.Row, "row_id": row.ID, "row_kind": row.Kind,
						"action_index": *actionIndex,
					})
				return
			}
		}
		if !explicitAction {
			for _, a := range row.Actions {
				op := GetStr(a, "op")
				if op == "open-file" && openAction == nil {
					openAction = a
				}
				if op == "focus" {
					hasFocus = true
				}
				if op == "code-permission" || op == "code-question" {
					hasAdapterAction = true
				}
			}
		}
		if openAction == nil && ((explicitAction && chosenFocus != nil) ||
			(!explicitAction && (hasFocus || hasAdapterAction || row.Kind == "permission" || row.Kind == "question"))) {
			focusRec := rec
			focusAction := openFocusAction(row)
			if explicitAction {
				focusAction = chosenFocus
			}
			if targetSession := GetStr(focusAction, "session"); targetSession != "" {
				targetAdapter := GetStr(focusAction, "adapter_id")
				if targetAdapter == "" {
					targetAdapter = GetStr(focusAction, "adapter")
				}
				if targetAdapter == "" {
					targetAdapter = s.adapterRefForExt(ext)
				}
				frec := s.vm.findExternal(targetAdapter, targetSession)
				if frec == nil && GetStr(focusAction, "adapter_id") == "" &&
					GetStr(focusAction, "adapter") == "" {
					if matches := s.vm.findExternalBySession(targetSession); len(matches) == 1 {
						frec = matches[0]
					}
				}
				if frec != nil && frec.Kind == viewKindExternal {
					focusRec = frec
				}
			}
			p := s.vm.paneForView(focusRec.ID)
			if p == nil {
				p = s.vm.activePaneState()
			}
			if p == nil {
				s.respondError(id, "event_failed", "no active pane", audit, nil)
				return
			}
			ext.setRowSelection(rows, targetIdx)
			s.vm.activateView(s.core, p, focusRec.ID, true)
			s.seq++
			snap := s.makeSnapshot(audit)
			extra := map[string]any{"row_action": "focus"}
			if actionIndex != nil {
				extra["action_index"] = *actionIndex
			}
			s.respondCodeRow(id, audit, snap, focusRec, focusRec.External, action, row, extra)
			return
		}
		if openAction == nil {
			s.respondError(id, "no_row_action",
				fmt.Sprintf("row %s (%s) has no activatable action", TruncBytes(row.ID, 120), row.Kind),
				audit, map[string]any{
					"view_id": rec.ID, "session": ext.SessionID,
					"row": row.Row, "row_id": row.ID, "row_kind": row.Kind,
				})
			return
		}
		path := GetStr(openAction, "path")
		if path == "" {
			s.respondError(id, "no_row_action",
				"row "+TruncBytes(row.ID, 120)+" open-file action has no path",
				audit, map[string]any{"view_id": rec.ID, "session": ext.SessionID,
					"row": row.Row, "row_id": row.ID})
			return
		}
		line := GetInt(openAction, "line")
		if line < 1 {
			line = 1
		}
		col := GetInt(openAction, "col")
		if col < 1 {
			col = 1
		}
		if !pathAttemptOK(path) {
			s.respondError(id, "invalid_request",
				"invalid open-file path: "+TruncBytes(path, 120), audit, nil)
			return
		}
		opened, ocode, omsg := s.openFileInternal(path, path, line, col, openIn, orientation, replace)
		if opened == nil {
			s.respondError(id, ocode, omsg, audit, nil)
			return
		}
		ext.setRowSelection(rows, targetIdx)
		s.seq++
		snap := s.makeSnapshot(audit)
		extra := map[string]any{
			"row_action": "open-file", "path": path, "line": line, "col": col,
			"opened_view_id": opened.ID,
		}
		if actionIndex != nil {
			extra["action_index"] = *actionIndex
		}
		if b := curBuf(s.core); b != nil {
			pline, pcol := pointLineCol(b.text(), b.Point)
			extra["point"] = viewPoint{Offset: b.Point, Line: pline, Col: pcol}
		}
		s.respondCodeRow(id, audit, snap, rec, ext, action, row, extra)
		return
	}
	ext.reconcileRowSelection(rows)
	row := rows[ext.rowCursor]
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respondCodeRow(id, audit, snap, rec, ext, action, row, nil)
}

func openFocusAction(row viewRowItem) map[string]any {
	for _, a := range row.Actions {
		if GetStr(a, "op") == "focus" {
			return a
		}
	}
	return nil
}

func codeSessionTextField(req *JsonVal, key, def string, max int) (string, string) {
	v := jsonGet(req, key)
	if v == nil || v.Kind == JSONNull {
		return def, ""
	}
	if v.Kind != JSONString {
		return "", key + " must be a non-empty string"
	}
	s := v.Str
	if strings.TrimSpace(s) == "" {
		return "", key + " must be a non-empty string"
	}
	if len(s) > max {
		return "", fmt.Sprintf("%s is too large (max %d bytes)", key, max)
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", key + " must not contain control characters"
		}
	}
	return s, ""
}

func (s *contextService) resolveCodeConfigAdapter(req *JsonVal, op string) (*adapterEntry, *serviceViewRec, string, string) {
	if jsonGet(req, "session") != nil || jsonGet(req, "view") != nil {
		rec, code, msg := s.resolveCodeSession(req)
		if rec == nil {
			return nil, nil, code, msg
		}
		entry, code, msg := s.adapterForRec(rec, op)
		if entry == nil {
			return nil, rec, code, msg
		}
		return entry, rec, "", ""
	}
	id, present, code, msg := s.adapterSelectors(req)
	if code != "" {
		return nil, nil, "invalid_request", msg
	}
	if present {
		e, c, m := s.resolveExplicitAdapter(id)
		if e == nil {
			return nil, nil, c, m
		}
		return e, nil, "", ""
	}
	if s.adapters == nil || len(s.adapters.order) == 0 {
		return nil, nil, "code_unavailable",
			"no opencode adapter configured for this context"
	}
	e := s.adapters.primaryEntry()
	if e == nil {
		return nil, nil, "code_unavailable",
			"no opencode adapter configured for this context"
	}
	if e.Adapter == nil {
		msg := "opencode adapter " + e.ID + " is unavailable"
		if e.Failed != "" {
			msg += ": " + e.Failed
		}
		return nil, nil, "adapter_unavailable", msg
	}
	return e, nil, "", ""
}

func codeConfigErrorCode(err error, fallback string) string {
	switch {
	case errors.Is(err, ErrOpenCodeModelUnavailable):
		return "model_unavailable"
	case errors.Is(err, ErrOpenCodeVariantUnsupported):
		return "variant_unsupported"
	case errors.Is(err, ErrOpenCodeModelNotFound):
		return "model_not_found"
	case errors.Is(err, ErrOpenCodeAgentNotFound):
		return "agent_not_found"
	case errors.Is(err, ErrOpenCodeSessionNotFound):
		return "session_not_found"
	}
	if fallback != "" {
		return fallback
	}
	return "adapter_error"
}

func validationModelsForProvider(adapter OpenCodeAdapter, providerID string) ([]AdapterModelInfo, error) {
	if providerID != "" {
		return adapter.ListProviderModels(providerID)
	}
	return adapter.ListModels()
}

func (s *contextService) validateCodeModelSelectionWithLimit(adapter OpenCodeAdapter,
	modelID, providerID, variant string) (AdapterModelRef, int64, string, string) {
	modelID = SanitizeCatalogText(modelID, MaxOpenCodeCatalogID)
	providerID = SanitizeCatalogText(providerID, MaxOpenCodeCatalogID)
	variant = SanitizeCatalogText(variant, 64)
	if modelID == "" {
		return AdapterModelRef{}, 0, "invalid_request", "model must be a non-empty string"
	}
	models, err := validationModelsForProvider(adapter, providerID)
	if err != nil {
		return AdapterModelRef{}, 0, codeConfigErrorCode(err, "adapter_error"), err.Error()
	}
	var matched *AdapterModelInfo
	for i := range models {
		m := &models[i]
		if m.ID != modelID && m.ModelID != modelID {
			continue
		}
		if providerID != "" && m.ProviderID != providerID {
			continue
		}
		matched = m
		break
	}
	if matched == nil {
		return AdapterModelRef{}, 0, "model_not_found",
			"unknown opencode model: " + TruncBytes(modelID, 120)
	}
	if variant != "" {
		ok := false
		for _, v := range matched.Variants {
			if v == variant {
				ok = true
				break
			}
		}
		if ok == false {
			return AdapterModelRef{}, 0, "variant_unsupported",
				"model " + TruncBytes(matched.ID, 80) + " has no variant " +
					TruncBytes(variant, 64)
		}
	}
	return AdapterModelRef{ID: matched.ID, ProviderID: matched.ProviderID, Variant: variant},
		matched.ContextLimit, "", ""
}

func (s *contextService) validateCodeModelSelection(adapter OpenCodeAdapter,
	modelID, providerID, variant string) (AdapterModelRef, string, string) {
	ref, _, code, msg := s.validateCodeModelSelectionWithLimit(adapter, modelID, providerID, variant)
	return ref, code, msg
}

func (s *contextService) handleCodeConfigOp(req *JsonVal, id any, audit *auditMeta) {
	action := "list"
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit,
			map[string]any{"op": "code-config"})
		return
	} else if v != nil {
		action = *v
	}
	if action == "list" {
		kind := "all"
		for _, key := range []string{"kind", "item", "catalog"} {
			if v, errMsg := optStringField(req, key); errMsg != "" {
				s.respondError(id, "invalid_request", errMsg, audit,
					map[string]any{"op": "code-config", "action": "list"})
				return
			} else if v != nil && *v != "" {
				kind = *v
			}
		}
		if kind != "all" && kind != "agents" && kind != "models" && kind != "providers" {
			s.respondError(id, "invalid_request",
				"code-config list kind must be agents, models, providers, or all", audit,
				map[string]any{"op": "code-config", "action": "list"})
			return
		}
		providerFilter := ""
		for _, key := range []string{"provider", "provider_id", "providerID"} {
			if v, errMsg := optStringField(req, key); errMsg != "" {
				s.respondError(id, "invalid_request", errMsg, audit,
					map[string]any{"op": "code-config", "action": "list"})
				return
			} else if v != nil && *v != "" {
				clean := SanitizeCatalogText(*v, MaxOpenCodeCatalogID)
				if clean == "" {
					s.respondError(id, "invalid_request",
						"provider must be a non-empty string", audit,
						map[string]any{"op": "code-config", "action": "list"})
					return
				}
				providerFilter = clean
			}
		}
		entry, rec, code, msg := s.resolveCodeConfigAdapter(req, "code-config")
		if entry == nil {
			fields := map[string]any{"op": "code-config", "action": "list"}
			if rec != nil && rec.External != nil {
				fields["session_id"] = rec.External.SessionID
				fields["adapter_id"] = s.adapterRefForExt(rec.External)
			}
			s.respondError(id, code, msg, audit, fields)
			return
		}
		fields := map[string]any{
			"ok": true, "action": "list", "kind": kind,
			"adapter": entry.displayName(), "adapter_id": entry.ID,
		}
		if rec != nil && rec.External != nil {
			fields["session_id"] = rec.External.SessionID
		}
		if kind == "all" || kind == "agents" {
			agents, err := entry.Adapter.ListAgents()
			if err != nil {
				s.respondError(id, codeConfigErrorCode(err, "adapter_error"),
					err.Error(), audit, map[string]any{
						"op": "code-config", "action": "list", "kind": kind,
						"adapter": entry.displayName(), "adapter_id": entry.ID,
					})
				return
			}
			fields["agents"] = agents
		}
		if kind == "all" || kind == "models" {
			var models []AdapterModelInfo
			var err error
			if providerFilter != "" {
				models, err = entry.Adapter.ListProviderModels(providerFilter)
				if err == nil {
					fields["provider"] = providerFilter
				}
			} else {
				models, err = entry.Adapter.ListModels()
			}
			if err != nil {
				s.respondError(id, codeConfigErrorCode(err, "adapter_error"),
					err.Error(), audit, map[string]any{
						"op": "code-config", "action": "list", "kind": kind,
						"adapter": entry.displayName(), "adapter_id": entry.ID,
					})
				return
			}
			s.rememberAdapterModelLimits(entry, models)
			fields["models"] = models
		}
		if kind == "all" || kind == "providers" {
			providers, err := entry.Adapter.ListProviders()
			if err != nil {
				s.respondError(id, codeConfigErrorCode(err, "adapter_error"),
					err.Error(), audit, map[string]any{
						"op": "code-config", "action": "list", "kind": kind,
						"adapter": entry.displayName(), "adapter_id": entry.ID,
					})
				return
			}
			fields["providers"] = providers
		}
		s.respond(id, fields, audit)
		return
	}
	if action == "status" {
		rec, code, msg := s.resolveCodeSession(req)
		if rec == nil {
			s.respondError(id, code, msg, audit,
				map[string]any{"op": "code-config", "action": "status"})
			return
		}
		ext := rec.External
		filterRoot := s.codeFilterRootRec(rec)
		fields := map[string]any{
			"ok": true, "action": "status", "view_id": rec.ID,
			"session_id": ext.SessionID, "agent": ext.Agent,
			"model": ext.Model, "provider": ext.Provider,
			"variant": ext.Variant, "status": ext.Status,
			"thinking":         externalThinkingMode(ext),
			"subagents_filter": externalSubagentsFilterMode(filterRoot.External),
			"adapter_id":       s.adapterRefForExt(ext),
		}
		if e := s.adapterEntryForID(s.adapterRefForExt(ext)); e != nil {
			fields["adapter"] = e.displayName()
		}
		s.respond(id, fields, audit)
		return
	}
	if !s.precondition(req, id, audit) {
		return
	}
	if action == "thinking" {
		mode := ""
		for _, key := range []string{"mode", "thinking"} {
			v, errMsg := codeSessionTextField(req, key, "", 16)
			if errMsg != "" {
				s.respondError(id, "invalid_request", errMsg, audit,
					map[string]any{"op": "code-config", "action": "thinking"})
				return
			}
			if v != "" {
				mode = v
				break
			}
		}
		if mode != "mid" && mode != "full" && mode != "zen" {
			s.respondError(id, "invalid_request",
				"thinking mode must be mid, full, or zen", audit,
				map[string]any{"op": "code-config", "action": "thinking"})
			return
		}
		rec, code, msg := s.resolveCodeSession(req)
		if rec == nil {
			s.respondError(id, code, msg, audit,
				map[string]any{"op": "code-config", "action": "thinking"})
			return
		}
		ext := rec.External
		// Only reasoning/tool blocks depend on thinking detail; setThinking
		// preserves the rest of the transcript's rendered cache.
		ext.setThinking(mode)
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "action": "code.thinking", "view": s.snapView(&snap),
			"view_id": rec.ID, "session_id": ext.SessionID, "thinking": mode,
		}
		s.respond(id, fields, audit)
		s.publishAfterViewResponse(snap, audit)
		return
	}
	if action == "subagents-filter" || action == "subagents_filter" {
		mode := ""
		for _, key := range []string{"mode", "filter", "subagents_filter"} {
			v, errMsg := codeSessionTextField(req, key, "", 16)
			if errMsg != "" {
				s.respondError(id, "invalid_request", errMsg, audit,
					map[string]any{"op": "code-config", "action": "subagents-filter"})
				return
			}
			if v != "" {
				mode = v
				break
			}
		}
		if mode != "active" && mode != "all" {
			s.respondError(id, "invalid_request",
				"subagents filter mode must be active or all", audit,
				map[string]any{"op": "code-config", "action": "subagents-filter"})
			return
		}
		rec, code, msg := s.resolveCodeSession(req)
		if rec == nil {
			s.respondError(id, code, msg, audit,
				map[string]any{"op": "code-config", "action": "subagents-filter"})
			return
		}
		root := s.codeFilterRootRec(rec)
		if root == nil || root.External == nil {
			s.respondError(id, "session_not_found",
				"Code session has no filterable root view", audit,
				map[string]any{"op": "code-config", "action": "subagents-filter"})
			return
		}
		if mode == "active" {
			root.External.SubagentsFilter = "active"
		} else {
			root.External.SubagentsFilter = ""
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "action": "code.subagents_filter", "view": s.snapView(&snap),
			"view_id": root.ID, "session_id": root.External.SessionID,
			"subagents_filter": externalSubagentsFilterMode(root.External),
		}
		s.respond(id, fields, audit)
		s.publishAfterViewResponse(snap, audit)
		return
	}
	if action == "agent" {
		agent, errMsg := codeSessionTextField(req, "agent", "", 64)
		if errMsg != "" || agent == "" {
			if errMsg == "" {
				errMsg = "agent must be a non-empty string"
			}
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"op": "code-config", "action": "agent"})
			return
		}
		rec, code, msg := s.resolveCodeSession(req)
		if rec == nil {
			s.respondError(id, code, msg, audit,
				map[string]any{"op": "code-config", "action": "agent"})
			return
		}
		entry, code, msg := s.adapterForRec(rec, "code-config")
		if entry == nil {
			s.respondError(id, code, msg, audit, map[string]any{
				"op": "code-config", "action": "agent",
				"session_id": rec.External.SessionID,
				"adapter_id": s.adapterRefForExt(rec.External),
			})
			return
		}
		ext := rec.External
		sid := ext.SessionID
		result, err := entry.Adapter.SwitchAgent(sid, agent)
		if err != nil {
			s.respondError(id, codeConfigErrorCode(err, "adapter_error"),
				err.Error(), audit, map[string]any{
					"op": "code-config", "action": "agent",
					"adapter": entry.displayName(), "adapter_id": entry.ID,
					"session_id": sid, "agent": agent,
				})
			return
		}
		if result.Agent != "" {
			agent = result.Agent
		}
		if agent != "" && ext.Agent != agent {
			ext.Agent = agent
		}
		ext.refreshDerived()
		s.seq++
		snap := s.makeSnapshot(audit)
		actionName := result.Action
		if actionName == "" {
			actionName = "session.agent"
		}
		fields := map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": actionName,
			"view_id": rec.ID, "session_id": sid, "agent": ext.Agent,
			"model": ext.Model, "provider": ext.Provider, "variant": ext.Variant,
			"adapter": result.Adapter, "adapter_id": entry.ID,
		}
		if fields["adapter"] == "" {
			fields["adapter"] = entry.displayName()
		}
		s.respond(id, fields, audit)
		s.publishAfterViewResponse(snap, audit)
		return
	}
	if action == "model" {
		modelID, errMsg := codeSessionTextField(req, "model", "", MaxOpenCodeCatalogID)
		if errMsg != "" || modelID == "" {
			if errMsg == "" {
				errMsg = "model must be a non-empty string"
			}
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"op": "code-config", "action": "model"})
			return
		}
		provider := ""
		for _, key := range []string{"provider", "provider_id", "providerID"} {
			if v, errMsg := codeSessionTextField(req, key, "", MaxOpenCodeCatalogID); errMsg != "" {
				s.respondError(id, "invalid_request", errMsg, audit,
					map[string]any{"op": "code-config", "action": "model"})
				return
			} else if v != "" {
				provider = v
				break
			}
		}
		variant, errMsg := codeSessionTextField(req, "variant", "", 64)
		if errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit,
				map[string]any{"op": "code-config", "action": "model"})
			return
		}
		rec, code, msg := s.resolveCodeSession(req)
		if rec == nil {
			s.respondError(id, code, msg, audit,
				map[string]any{"op": "code-config", "action": "model"})
			return
		}
		entry, code, msg := s.adapterForRec(rec, "code-config")
		if entry == nil {
			s.respondError(id, code, msg, audit, map[string]any{
				"op": "code-config", "action": "model",
				"session_id": rec.External.SessionID,
				"adapter_id": s.adapterRefForExt(rec.External),
			})
			return
		}
		ref, contextLimit, code, msg := s.validateCodeModelSelectionWithLimit(
			entry.Adapter, modelID, provider, variant)
		if code != "" {
			s.respondError(id, code, msg, audit, map[string]any{
				"op": "code-config", "action": "model",
				"adapter": entry.displayName(), "adapter_id": entry.ID,
				"session_id": rec.External.SessionID,
				"model":      modelID, "provider": provider, "variant": variant,
			})
			return
		}
		ext := rec.External
		sid := ext.SessionID
		if contextLimit > 0 {
			s.rememberAdapterModelLimits(entry, []AdapterModelInfo{{
				ID: ref.ID, ProviderID: ref.ProviderID, ContextLimit: contextLimit,
			}})
		}
		result, err := entry.Adapter.SwitchModel(sid, ref)
		if err != nil {
			s.respondError(id, codeConfigErrorCode(err, "adapter_error"),
				err.Error(), audit, map[string]any{
					"op": "code-config", "action": "model",
					"adapter": entry.displayName(), "adapter_id": entry.ID,
					"session_id": sid, "model": ref.ID,
					"provider": ref.ProviderID, "variant": ref.Variant,
				})
			return
		}
		if result.Model != "" {
			ref.ID = result.Model
		}
		if result.Provider != "" {
			ref.ProviderID = result.Provider
		}
		if result.Variant != "" {
			ref.Variant = result.Variant
		}
		ext.Model = ref.ID
		if ref.ProviderID != "" {
			ext.Provider = ref.ProviderID
		}
		ext.Variant = ref.Variant
		s.applyExternalContextLimit(entry.ID, ext)
		ext.refreshDerived()
		s.seq++
		snap := s.makeSnapshot(audit)
		actionName := result.Action
		if actionName == "" {
			actionName = "session.model"
		}
		fields := map[string]any{
			"ok": true, "view": s.snapView(&snap), "action": actionName,
			"view_id": rec.ID, "session_id": sid, "agent": ext.Agent,
			"model": ext.Model, "provider": ext.Provider, "variant": ext.Variant,
			"adapter": result.Adapter, "adapter_id": entry.ID,
		}
		if fields["adapter"] == "" {
			fields["adapter"] = entry.displayName()
		}
		s.respond(id, fields, audit)
		s.publishAfterViewResponse(snap, audit)
		return
	}
	s.respondError(id, "invalid_request",
		fmt.Sprintf("unknown code-config action: %s (supported: list, status, agent, model, thinking, subagents-filter)",
			TruncBytes(action, 40)), audit, map[string]any{"op": "code-config"})
}

func (s *contextService) handleCodeSessionOp(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "create"
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		action = *v
	}
	if action == "close" {
		s.handleContainerClose(req, id, audit)
		return
	}
	if action == "list" {
		s.handleCodeSessionList(req, id, audit)
		return
	}
	if action == "attach" {
		s.handleCodeSessionAttach(req, id, audit)
		return
	}
	if action == "delete" {
		s.handleCodeSessionDelete(req, id, audit)
		return
	}
	if action != "create" {
		s.respondError(id, "invalid_request",
			fmt.Sprintf("unknown code-session action: %s (supported: create, close, attach, delete, list)", TruncBytes(action, 40)),
			audit, nil)
		return
	}
	if v := jsonGet(req, "parent"); v != nil && v.Kind != JSONNull {
		s.respondError(id, "invalid_request", "code-session parent is not supported", audit, nil)
		return
	}
	containerPresent := false
	containerRequested := false
	if v := jsonGet(req, "container"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "container must be a boolean", audit, nil)
			return
		}
		containerPresent = true
		containerRequested = v.Boolean
	}
	title, errMsg := codeSessionTextField(req, "title", "New session", 256)
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	agent, errMsg := codeSessionTextField(req, "agent", "planner", 64)
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	createModel, errMsg := codeSessionTextField(req, "model", "", MaxOpenCodeCatalogID)
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	createProvider := ""
	for _, key := range []string{"provider", "provider_id", "providerID"} {
		if v, e := codeSessionTextField(req, key, "", MaxOpenCodeCatalogID); e != "" {
			s.respondError(id, "invalid_request", e, audit, nil)
			return
		} else if v != "" {
			createProvider = v
			break
		}
	}
	createVariant, errMsg := codeSessionTextField(req, "variant", "", 64)
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	selID, selPresent, selCode, selMsg := s.adapterSelectors(req)
	if selCode != "" {
		s.respondError(id, "invalid_request", selMsg, audit, nil)
		return
	}
	wantDynamic := false
	if containerPresent {
		if containerRequested {
			if selPresent {
				s.respondError(id, "invalid_request",
					"container create cannot combine with adapter selector", audit, nil)
				return
			}
			wantDynamic = true
		}
	} else if selPresent == false && s.supervisor != nil && s.supervisor.available() &&
		s.staticAdaptersConfigured() == false {
		wantDynamic = true
	}
	if wantDynamic {
		if s.supervisor == nil || s.supervisor.available() == false {
			msg := "container supervisor is not available"
			if s.supervisor != nil && s.supervisor.unavailable != "" {
				msg = s.supervisor.unavailable
			}
			s.respondError(id, "supervisor_unavailable", msg, audit,
				map[string]any{"op": "code-session"})
			return
		}
		s.handleContainerCreate(req, id, audit, title, agent, createModel, createProvider, createVariant)
		return
	}
	if s.staticAdaptersConfigured() == false && selPresent == false && s.supervisor != nil &&
		s.supervisor.configured && s.supervisor.available() == false {
		msg := "container supervisor is not available"
		if s.supervisor.unavailable != "" {
			msg = s.supervisor.unavailable
		}
		s.respondError(id, "supervisor_unavailable", msg, audit,
			map[string]any{"op": "code-session"})
		return
	}
	for _, key := range []string{"buffer_id", "mounts"} {
		if v := jsonGet(req, key); v != nil && v.Kind != JSONNull {
			s.respondError(id, "invalid_request",
				key+" requires per-buffer container create", audit,
				map[string]any{"op": "code-session"})
			return
		}
	}
	// Static adapters share one opencode workspace, but the host's per-dir
	// `code` command forwards the active buffer directory. Validate and accept
	// it here; the new view inherits the active view's cwd (static fallback
	// cannot create a distinct per-dir container).
	if v := jsonGet(req, "work"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "work must be a string", audit, nil)
			return
		}
		if _, code, msg := s.canonicalCwd(v.Str); code != "" {
			s.respondError(id, code, msg, audit, map[string]any{"op": "code-session"})
			return
		}
	}
	var selected *adapterEntry
	if selPresent {
		e, c, m := s.resolveExplicitAdapter(selID)
		if e == nil {
			s.respondError(id, c, m, audit,
				map[string]any{"op": "code-session", "adapter_id": selID})
			return
		}
		selected = e
	} else {
		if s.adapters == nil || len(s.adapters.order) == 0 {
			s.respondError(id, "code_unavailable", "no opencode adapter configured for this context", audit,
				map[string]any{"op": "code-session"})
			return
		}
		e := s.adapters.primaryEntry()
		if e == nil {
			s.respondError(id, "code_unavailable", "no opencode adapter configured for this context", audit,
				map[string]any{"op": "code-session"})
			return
		}
		if e.Adapter == nil {
			msg := "opencode adapter " + e.ID + " is unavailable"
			if e.Failed != "" {
				msg += ": " + e.Failed
			}
			s.respondError(id, "adapter_unavailable", msg, audit,
				map[string]any{"adapter": e.displayName(), "adapter_id": e.ID, "op": "code-session"})
			return
		}
		selected = e
	}
	adapter := selected.Adapter
	var modelRef AdapterModelRef
	var createModelLimit int64
	if createModel != "" {
		ref, limit, code, msg := s.validateCodeModelSelectionWithLimit(
			adapter, createModel, createProvider, createVariant)
		createModelLimit = limit
		if code != "" {
			s.respondError(id, code, msg, audit,
				map[string]any{"adapter": selected.displayName(), "adapter_id": selected.ID,
					"op": "code-session", "model": createModel,
					"provider": createProvider, "variant": createVariant})
			return
		}
		modelRef = ref
	}
	result, err := adapter.CreateSession(title, agent)
	if err != nil {
		s.respondError(id, "adapter_error", err.Error(), audit,
			map[string]any{"adapter": selected.displayName(), "adapter_id": selected.ID, "op": "code-session"})
		return
	}
	sid := result.SessionID
	if strings.TrimSpace(sid) == "" {
		s.respondError(id, "adapter_error", "opencode session create returned empty session id", audit,
			map[string]any{"adapter": selected.displayName(), "adapter_id": selected.ID, "op": "code-session"})
		return
	}
	if modelRef.ID != "" {
		mres, merr := adapter.SwitchModel(sid, modelRef)
		if merr != nil {
			s.respondError(id, codeConfigErrorCode(merr, "adapter_error"), merr.Error(), audit,
				map[string]any{"adapter": selected.displayName(), "adapter_id": selected.ID,
					"op": "code-session", "session_id": sid,
					"model": modelRef.ID, "provider": modelRef.ProviderID,
					"variant": modelRef.Variant})
			return
		}
		if mres.Model != "" {
			modelRef.ID = mres.Model
		}
		if mres.Provider != "" {
			modelRef.ProviderID = mres.Provider
		}
		if mres.Variant != "" {
			modelRef.Variant = mres.Variant
		}
	}
	effTitle := result.Title
	if strings.TrimSpace(effTitle) == "" {
		effTitle = title
	}
	rec, created := s.ensureExternalRecord(selected.ID, sid, "", effTitle, agent, "main")
	ext := rec.External
	if ext != nil {
		ext.adapterRef = selected.ID
		ext.Adapter = selected.displayName()
		s.exposeAdapterID(ext)
		if ext.Title != effTitle {
			ext.Title = effTitle
		}
		if agent != "" && ext.Agent != agent {
			ext.Agent = agent
		}
		if modelRef.ID != "" {
			ext.Model = modelRef.ID
			if modelRef.ProviderID != "" {
				ext.Provider = modelRef.ProviderID
			}
			ext.Variant = modelRef.Variant
			if createModelLimit > 0 {
				s.rememberAdapterModelLimits(selected, []AdapterModelInfo{{
					ID: modelRef.ID, ProviderID: modelRef.ProviderID,
					ContextLimit: createModelLimit,
				}})
			}
			s.applyExternalContextLimit(selected.ID, ext)
		}
		if ext.Lane == "main" || ext.Lane == "" {
			ext.Lane = "main"
			ext.LaneKind = "main"
			ext.ParentSessionID = ""
			rec.Surface = "code-session"
			rec.Title = "Code: " + effTitle
		}
		ext.refreshDerived()
	}
	p := s.vm.paneForView(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.vm.activateView(s.core, p, rec.ID, true)
	s.seq++
	snap := s.makeSnapshot(audit)
	adapterName := result.Adapter
	if adapterName == "" {
		adapterName = selected.displayName()
	}
	actionName := result.Action
	if actionName == "" {
		actionName = "session.create"
	}
	resp := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"focus": s.vm.focus, "session_id": sid, "title": effTitle,
		"agent": agent, "adapter": adapterName, "adapter_id": selected.ID,
		"action": actionName, "created": created,
	}
	if modelRef.ID != "" {
		resp["model"] = modelRef.ID
		resp["provider"] = modelRef.ProviderID
		resp["variant"] = modelRef.Variant
	}
	s.respond(id, resp, audit)
	s.publish(snap)
}

func codeSessionID(req *JsonVal, action string) (string, string) {
	sid := ""
	for _, key := range []string{"session", "session_id"} {
		v := jsonGet(req, key)
		if v == nil || v.Kind == JSONNull {
			continue
		}
		if v.Kind != JSONString || strings.TrimSpace(v.Str) == "" {
			return "", key + " must be a non-empty string"
		}
		s := v.Str
		if len(s) > 256 {
			return "", key + " is too large (max 256 bytes)"
		}
		for _, r := range s {
			if r < 0x20 || r == 0x7f {
				return "", key + " must not contain control characters"
			}
		}
		if sid != "" && sid != s {
			return "", "session and session_id disagree"
		}
		sid = s
	}
	if sid == "" {
		return "", "code-session " + action + " needs a session string"
	}
	return sid, ""
}

func codeSessionAttachID(req *JsonVal) (string, string) {
	return codeSessionID(req, "attach")
}

func (s *contextService) handleCodeSessionAttach(req *JsonVal, id any, audit *auditMeta) {
	sid, errMsg := codeSessionAttachID(req)
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit,
			map[string]any{"op": "code-session", "action": "attach"})
		return
	}
	// A closed per-buffer session is not in domain.sessions/live adapters; its
	// catalog entry lets attach restart the container and replay the session.
	if s.vm == nil || s.vm.findExternalBySession(sid) == nil {
		if ce := s.catalogEntryCopy(sid); ce != nil && ce.BufferID != "" {
			s.reopenClosedSession(req, id, audit, ce)
			return
		}
	}
	selID, selPresent, selCode, selMsg := s.adapterSelectors(req)
	if selCode != "" {
		s.respondError(id, "invalid_request", selMsg, audit,
			map[string]any{"op": "code-session", "action": "attach"})
		return
	}
	var selected *adapterEntry
	if selPresent {
		e, c, m := s.resolveExplicitAdapter(selID)
		if e == nil {
			s.respondError(id, c, m, audit,
				map[string]any{"op": "code-session", "action": "attach",
					"adapter_id": selID, "session_id": sid})
			return
		}
		selected = e
	} else {
		if s.adapters == nil || len(s.adapters.order) == 0 {
			s.respondError(id, "code_unavailable",
				"no opencode adapter configured for this context", audit,
				map[string]any{"op": "code-session", "action": "attach", "session_id": sid})
			return
		}
		e := s.adapters.primaryEntry()
		if e == nil {
			s.respondError(id, "code_unavailable",
				"no opencode adapter configured for this context", audit,
				map[string]any{"op": "code-session", "action": "attach", "session_id": sid})
			return
		}
		if e.Adapter == nil {
			msg := "opencode adapter " + e.ID + " is unavailable"
			if e.Failed != "" {
				msg += ": " + e.Failed
			}
			s.respondError(id, "adapter_unavailable", msg, audit,
				map[string]any{"adapter": e.displayName(), "adapter_id": e.ID,
					"op": "code-session", "action": "attach", "session_id": sid})
			return
		}
		selected = e
	}
	result, events, err := selected.Adapter.AttachSession(sid)
	if err != nil {
		fields := map[string]any{
			"adapter": selected.displayName(), "adapter_id": selected.ID,
			"op": "code-session", "action": "attach", "session_id": sid,
		}
		if errors.Is(err, ErrOpenCodeSessionNotFound) {
			s.respondError(id, "session_not_found",
				"unknown opencode session: "+TruncBytes(sid, 120), audit, fields)
			return
		}
		s.respondError(id, "adapter_error", err.Error(), audit, fields)
		return
	}
	existed := s.vm.findExternal(selected.ID, sid) != nil
	for _, ev := range events {
		if ev.AdapterID == "" {
			ev.AdapterID = selected.ID
		}
		s.applyOpenCodeEventQuiet(ev)
	}
	rec := s.vm.findExternal(selected.ID, sid)
	if rec == nil {
		rec, _ = s.ensureExternalRecord(selected.ID, sid, "", result.Title, "", "main")
	}
	ext := rec.External
	if ext != nil {
		ext.adapterRef = selected.ID
		ext.Adapter = selected.displayName()
		s.exposeAdapterID(ext)
		if strings.TrimSpace(ext.Title) == "" && strings.TrimSpace(result.Title) != "" {
			ext.Title = result.Title
		}
		effTitle := ext.Title
		if strings.TrimSpace(effTitle) == "" {
			effTitle = sid
			ext.Title = effTitle
		}
		if ext.Lane == "main" || ext.Lane == "" {
			ext.Lane = "main"
			ext.LaneKind = "main"
			ext.ParentSessionID = ""
			rec.Surface = "code-session"
			rec.Title = "Code: " + effTitle
		}
		// Attach result carries the server's current selection; keep it
		// authoritative over older history messages applied just above.
		if result.Agent != "" {
			ext.Agent = SanitizeCatalogText(result.Agent, MaxOpenCodeCatalogID)
		}
		if result.Model != "" || result.Provider != "" {
			if result.Model != "" {
				ext.Model = SanitizeCatalogText(result.Model, MaxOpenCodeCatalogID)
			}
			if result.Provider != "" {
				ext.Provider = SanitizeCatalogText(result.Provider, MaxOpenCodeCatalogID)
			}
			ext.Variant = SanitizeCatalogText(result.Variant, 64)
		}
		ext.refreshDerived()
	}
	if ce := s.catalogEntryCopy(sid); ce != nil && (ce.Closed || ce.Status == "closed") {
		ce.Closed = false
		ce.Status = "idle"
		s.catalogPut(ce)
	}
	p := s.vm.paneForView(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.vm.activateView(s.core, p, rec.ID, true)
	s.seq++
	snap := s.makeSnapshot(audit)
	adapterName := result.Adapter
	if adapterName == "" {
		adapterName = selected.displayName()
	}
	actionName := result.Action
	if actionName == "" {
		actionName = "session.attach"
	}
	effTitle := sid
	effAgent := ""
	effModel := ""
	effProvider := ""
	effVariant := ""
	if ext != nil {
		if strings.TrimSpace(ext.Title) != "" {
			effTitle = ext.Title
		}
		effAgent = ext.Agent
		effModel = ext.Model
		effProvider = ext.Provider
		effVariant = ext.Variant
	}
	attachResp := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"focus": s.vm.focus, "session_id": sid, "title": effTitle,
		"agent": effAgent, "adapter": adapterName, "adapter_id": selected.ID,
		"action": actionName, "created": existed == false, "attached": true,
	}
	if effModel != "" {
		attachResp["model"] = effModel
		attachResp["provider"] = effProvider
		attachResp["variant"] = effVariant
	}
	s.respond(id, attachResp, audit)
	s.publish(snap)
}

type openCodeSessionDeleter interface {
	DeleteSession(sessionID string) error
}

// removeExternalSessionViews removes the external views for a deleted session
// and its descendant sessions from the single-area layout, repairing histories,
// focus and fallback views deterministically.
func (s *contextService) removeExternalSessionViews(adapterID, sessionID string) []string {
	if s == nil || s.vm == nil || sessionID == "" {
		return []string{}
	}
	closedSet := map[string]bool{}
	goneSessions := map[string]bool{sessionID: true}
	for changed := true; changed; {
		changed = false
		for _, rec := range s.vm.views {
			if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
				continue
			}
			ext := rec.External
			ref := extAdapterRef(ext)
			if adapterID != "" && ref != "" && ref != adapterID {
				continue
			}
			parentGone := ext.ParentSessionID != "" && goneSessions[ext.ParentSessionID]
			if !goneSessions[ext.SessionID] && !parentGone {
				continue
			}
			if !closedSet[rec.ID] {
				closedSet[rec.ID] = true
				changed = true
			}
			if ext.SessionID != "" && !goneSessions[ext.SessionID] {
				goneSessions[ext.SessionID] = true
				changed = true
			}
		}
	}
	if len(closedSet) == 0 {
		return []string{}
	}
	closedIDs := make([]string, 0, len(closedSet))
	kept := s.vm.views[:0]
	for _, rec := range s.vm.views {
		if rec == nil || closedSet[rec.ID] {
			if rec != nil {
				closedIDs = append(closedIDs, rec.ID)
			}
			continue
		}
		kept = append(kept, rec)
	}
	s.vm.views = kept
	for vid := range closedSet {
		delete(s.vm.byID, vid)
	}
	s.vm.rebuildExternalIndex()
	s.vm.ensureRing()
	s.vm.ringRemoveSet(closedSet)
	oldFocus := s.vm.focus
	var emptyPanes []*paneState
	for _, p := range walkPanes(s.vm.root) {
		if p == nil {
			continue
		}
		oldHist := append([]string(nil), p.History...)
		oldCur := ""
		if p.HistoryIndex >= 0 && p.HistoryIndex < len(oldHist) {
			oldCur = oldHist[p.HistoryIndex]
		}
		newHist := make([]string, 0, len(oldHist))
		for _, h := range oldHist {
			if closedSet[h] || s.vm.byID[h] == nil {
				continue
			}
			newHist = append(newHist, h)
		}
		p.History = newHist
		if len(newHist) == 0 {
			if len(oldHist) > 0 {
				p.HistoryIndex = -1
			} else {
				p.HistoryIndex = 0
			}
		} else {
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
			}
			if pos < 0 {
				pos = 0
			}
			p.HistoryIndex = pos
		}
		if p.View == "" || closedSet[p.View] || s.vm.byID[p.View] == nil {
			p.View = ""
			emptyPanes = append(emptyPanes, p)
		}
	}
	if len(s.vm.views) == 0 {
		s.vm.resetBlankZeroTabArea()
	} else if len(emptyPanes) > 0 {
		fallback := ""
		for _, vid := range s.vm.ringSnapshot() {
			if vid != "" && s.vm.byID[vid] != nil {
				fallback = vid
				break
			}
		}
		if fallback == "" {
			for _, rec := range s.vm.views {
				if rec != nil && s.vm.byID[rec.ID] != nil {
					fallback = rec.ID
					break
				}
			}
		}
		if fallback != "" {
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
	}
	s.vm.syncActiveTab()
	if s.vm.activeTab >= 0 && s.vm.activeTab < len(s.vm.tabs) && s.vm.tabs[s.vm.activeTab] != nil {
		s.vm.loadActiveTab()
	}
	if oldFocus == "" || closedSet[oldFocus] || s.vm.byID[oldFocus] == nil ||
		s.vm.paneContaining(oldFocus) == nil {
		if p := s.vm.activePaneState(); p != nil && p.View != "" && s.vm.byID[p.View] != nil {
			s.vm.focus = p.View
		} else {
			s.vm.focus = ""
		}
	}
	if s.vm.focus != "" {
		s.vm.ringMoveFront(s.vm.focus)
	}
	return closedIDs
}

func (s *contextService) handleCodeSessionDelete(req *JsonVal, id any, audit *auditMeta) {
	sid, errMsg := codeSessionID(req, "delete")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit,
			map[string]any{"op": "code-session", "action": "delete"})
		return
	}
	if s.vm == nil || s.vm.findExternalBySession(sid) == nil {
		if ce := s.catalogEntryCopy(sid); ce != nil && ce.BufferID != "" {
			s.deleteClosedSession(req, id, audit, ce)
			return
		}
	}
	selID, selPresent, selCode, selMsg := s.adapterSelectors(req)
	if selCode != "" {
		s.respondError(id, "invalid_request", selMsg, audit,
			map[string]any{"op": "code-session", "action": "delete"})
		return
	}
	var selected *adapterEntry
	if selPresent {
		e, c, m := s.resolveExplicitAdapter(selID)
		if e == nil {
			s.respondError(id, c, m, audit,
				map[string]any{"op": "code-session", "action": "delete",
					"adapter_id": selID, "session_id": sid})
			return
		}
		selected = e
	} else {
		if matches := s.vm.findExternalBySession(sid); len(matches) == 1 &&
			matches[0].External != nil && s.adapters != nil {
			if ref := extAdapterRef(matches[0].External); ref != "" {
				selected = s.adapters.get(ref)
			}
		}
		if selected == nil && s.adapters != nil {
			selected = s.adapters.primaryEntry()
		}
		if selected == nil {
			s.respondError(id, "code_unavailable",
				"no opencode adapter configured for this context", audit,
				map[string]any{"op": "code-session", "action": "delete", "session_id": sid})
			return
		}
		if selected.Adapter == nil {
			msg := "opencode adapter " + selected.ID + " is unavailable"
			if selected.Failed != "" {
				msg += ": " + selected.Failed
			}
			s.respondError(id, "adapter_unavailable", msg, audit,
				map[string]any{"adapter": selected.displayName(), "adapter_id": selected.ID,
					"op": "code-session", "action": "delete", "session_id": sid})
			return
		}
	}
	deleter, ok := selected.Adapter.(openCodeSessionDeleter)
	if !ok {
		s.respondError(id, "unsupported",
			"opencode adapter does not support session delete", audit,
			map[string]any{"adapter": selected.displayName(), "adapter_id": selected.ID,
				"op": "code-session", "action": "delete", "session_id": sid})
		return
	}
	if err := deleter.DeleteSession(sid); err != nil {
		fields := map[string]any{
			"adapter": selected.displayName(), "adapter_id": selected.ID,
			"op": "code-session", "action": "delete", "session_id": sid,
			"no_mutation": true,
		}
		if errors.Is(err, ErrOpenCodeSessionNotFound) {
			s.respondError(id, "session_not_found",
				"unknown opencode session: "+TruncBytes(sid, 120), audit, fields)
			return
		}
		s.respondError(id, "adapter_error", err.Error(), audit, fields)
		return
	}
	deletedViews := s.removeExternalSessionViews(selected.ID, sid)
	s.catalogRemove(sid)
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "action": "delete",
		"session_id": sid, "deleted": true,
		"adapter": selected.displayName(), "adapter_id": selected.ID,
		"deleted_view_ids": deletedViews,
		"focus":            s.vm.focus,
	}
	if p := s.vm.activePaneState(); p != nil {
		fields["pane"] = p.ID
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func getStrReq(req *JsonVal, key string) string {
	v := jsonGet(req, key)
	if v == nil || v.Kind != JSONString {
		return ""
	}
	return v.Str
}

func hasPermission(ext *externalViewState, id string) bool {
	for _, p := range ext.Permissions {
		if p.ID == id {
			return true
		}
	}
	return false
}

func hasQuestion(ext *externalViewState, id string) bool {
	for _, q := range ext.Questions {
		if q.ID == id {
			return true
		}
	}
	return false
}
