package logic

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// resolveEditableTargetBuffer resolves the editable view/buffer targeted by
// save-as and revert-buffer. An explicit `view` id wins; otherwise the focused
// view is used, falling back to the current core buffer for headless callers.
// Non-editable targets return code "read_only_view" with rec set so callers can
// respond with the structured read-only metadata.
func (s *contextService) resolveEditableTargetBuffer(req *JsonVal, op string) (*serviceViewRec, *Buffer, string, string) {
	if s.core == nil || s.vm == nil {
		return nil, nil, "event_failed", op + " needs an editable buffer"
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, nil, "invalid_request", "view must be a string"
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			return nil, nil, "view_not_found", "unknown view: " + TruncBytes(v.Str, 120)
		}
	} else if s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	}
	if rec != nil {
		if rec.Kind != viewKindEditable {
			return rec, nil, "read_only_view", ""
		}
		for _, b := range s.core.Buffers {
			if b.ID == rec.BufferID {
				return rec, b, "", ""
			}
		}
		return rec, nil, "event_failed", "editable view has no buffer: " + rec.ID
	}
	b := curBuf(s.core)
	if b == nil {
		return nil, nil, "event_failed", op + " needs an editable buffer"
	}
	for _, r := range s.vm.views {
		if r.Kind == viewKindEditable && r.BufferID == b.ID {
			rec = r
			break
		}
	}
	if rec == nil {
		return nil, nil, "event_failed", op + " needs an editable view"
	}
	return rec, b, "", ""
}

// saveAsRelPath normalizes a save-as target path attempt. Absolute paths and
// `..` are allowed; only control/NUL bytes, drive-like prefixes, aliases and
// degenerate base targets are rejected. Relative paths resolve under the active cwd.
func (s *contextService) saveAsRelPath(raw string) (string, string, string) {
	if raw == "" {
		return "", "invalid_request", "save-as needs a non-empty path"
	}
	if servicePathHasControl(raw) {
		return "", "invalid_request", "invalid save-as path"
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || isEphemeralAliasPath(trimmed) {
		return "", "invalid_request", "save-as path cannot target an alias view"
	}
	if len(trimmed) >= 2 && isAlphaASCII(trimmed[0]) && trimmed[1] == ':' {
		return "", "invalid_request", "invalid save-as path"
	}
	rel := filepath.ToSlash(filepath.Clean(trimmed))
	if rel == "" || rel == "." || rel == "/" {
		return "", "invalid_request",
			confinedPathError("invalid save-as path", raw)
	}
	return rel, "", ""
}

// confineSaveAsParent returns the absolute target path and verifies the
// target's parent exists as a directory (following symlinks normally).
// Missing parents are rejected (matching open-file create behavior).
func confineSaveAsParent(workRoot, rel, op, codeOnEscape string) (string, string, string) {
	root := workRoot
	if root == "" {
		root = "."
	}
	if codeOnEscape == "" {
		codeOnEscape = "invalid_request"
	}
	if !pathAttemptOK(rel) {
		return "", codeOnEscape, "invalid " + op + " path"
	}
	cr, oerr := openConfinedRoot(root)
	if oerr != nil {
		return "", "event_failed", "cannot resolve base directory"
	}
	defer cr.Close()
	parentFd, _, _, perr := cr.openParent(rel)
	if perr != nil {
		if errors.Is(perr, errConfineLoop) || errors.Is(perr, syscall.ELOOP) {
			return "", "event_failed", op + " path has too many symbolic links: " + TruncBytes(rel, 120)
		}
		if errors.Is(perr, errConfinePath) || errors.Is(perr, errConfineEscape) {
			return "", codeOnEscape, "invalid " + op + " path"
		}
		if errors.Is(perr, syscall.ENOENT) {
			return "", "event_failed", op + " parent directory does not exist: " + TruncBytes(rel, 120)
		}
		if errors.Is(perr, syscall.ENOTDIR) {
			return "", "event_failed", op + " parent is not a directory: " + TruncBytes(rel, 120)
		}
		if errors.Is(perr, syscall.EACCES) || errors.Is(perr, syscall.EPERM) {
			return "", "event_failed", op + " permission denied: " + TruncBytes(rel, 120)
		}
		return "", "event_failed", "cannot access " + TruncBytes(rel, 120) + ": " + StrerrorLike(perr)
	}
	_ = syscall.Close(parentFd)
	full := resolveWorkPath(root, rel)
	return full, "", ""
}

// writeSaveAsAtomic writes text to a temp file in the target's parent
// directory, fsyncs it, preserves the existing file's permissions when
// replacing, and atomically renames it into place. The temp file is removed on
// any failure. Callers must validate/confinement-check the target first.
func writeSaveAsAtomic(full, text string, mode os.FileMode, exists bool) error {
	parent := filepath.Dir(full)
	pf, err := os.Open(parent)
	if err != nil {
		return err
	}
	defer pf.Close()
	return writeSaveAsAtomicAt(int(pf.Fd()), filepath.Base(full), text, mode, exists)
}

func (s *contextService) handleSaveAs(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	rec, b, code, msg := s.resolveEditableTargetBuffer(req, "save-as")
	if code == "read_only_view" && rec != nil {
		if rec.Kind == viewKindOutput && rec.Output != nil {
			if outputEditableSurface(rec) {
				s.respondNotFileBuffer(id, audit, rec, "save-as")
			} else {
				s.respondReadOnlyView(id, audit, rec, "save-as")
			}
			return
		}
		s.respondReadOnlyView(id, audit, rec, "save-as")
		return
	}
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	pathVal := jsonGet(req, "path")
	if pathVal == nil || pathVal.Kind != JSONString || pathVal.Str == "" {
		s.respondError(id, "invalid_request", "save-as needs a string path", audit, nil)
		return
	}
	overwrite := false
	if v := jsonGet(req, "overwrite"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "overwrite must be a boolean", audit, nil)
			return
		}
		overwrite = v.Boolean
	}
	base := s.viewCurrentDirAttempt(rec)
	if v := jsonGet(req, "base"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || (v.Str != "current" && v.Str != "workspace") {
			s.respondError(id, "invalid_request", "base must be current or workspace", audit, nil)
			return
		}
		if v.Str == "workspace" {
			base = "."
		}
	}
	effectivePath := joinCwdAttempt(base, pathVal.Str)
	rel, c, m := s.saveAsRelPath(effectivePath)
	if c != "" {
		s.respondError(id, c, m, audit, nil)
		return
	}
	if idx := findBuffer(s.core, rel); idx >= 0 && s.core.Buffers[idx] != b {
		s.respondError(id, "already_open",
			"another buffer already has path: "+TruncBytes(rel, 120), audit,
			map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	confined, trel, rerr := s.confinedRootForRel(rel)
	if rerr != nil {
		code, msg := dirOpErrorCode(rerr)
		if code == "invalid_path" {
			code = "invalid_request"
		}
		s.respondError(id, code, msg, audit, map[string]any{"path": rel})
		return
	}
	defer confined.Close()
	resolvedAbs, ferr := resolveFollowPathAllowMissing(resolveWorkPath(confined.baseAbs, trel))
	if ferr != nil {
		s.respondError(id, "event_failed",
			"cannot access "+TruncBytes(rel, 120)+": "+StrerrorLike(ferr), audit,
			map[string]any{"path": rel})
		return
	}
	parentFd, base, _, oerr := confined.openParent(resolvedAbs)
	if oerr != nil {
		code := "event_failed"
		msg := "cannot access " + TruncBytes(rel, 120) + ": " + StrerrorLike(oerr)
		if errors.Is(oerr, errConfineEscape) || errors.Is(oerr, errConfineLoop) ||
			errors.Is(oerr, errConfinePath) || errors.Is(oerr, syscall.ELOOP) {
			code = "invalid_request"
			msg = "invalid save-as path"
		} else if errors.Is(oerr, syscall.ENOENT) {
			msg = "save-as parent directory does not exist: " + TruncBytes(rel, 120)
		} else if errors.Is(oerr, syscall.ENOTDIR) {
			msg = "save-as parent is not a directory: " + TruncBytes(rel, 120)
		} else if errors.Is(oerr, syscall.EACCES) || errors.Is(oerr, syscall.EPERM) {
			msg = "save-as permission denied: " + TruncBytes(rel, 120)
		}
		s.respondError(id, code, msg, audit, map[string]any{"path": rel})
		return
	}
	defer syscall.Close(parentFd)
	fiSt, exists, lerr := confined.statAtNoFollow(parentFd, base)
	mode := os.FileMode(0644)
	if lerr != nil {
		s.respondError(id, "event_failed",
			"cannot access "+TruncBytes(rel, 120)+": "+StrerrorLike(lerr), audit,
			map[string]any{"path": rel})
		return
	}
	if exists {
		typ := fiSt.Mode & syscall.S_IFMT
		if typ == syscall.S_IFLNK {
			s.respondError(id, "event_failed",
				"save-as target changed to a symlink: "+TruncBytes(rel, 120), audit,
				map[string]any{"path": rel})
			return
		}
		if typ == syscall.S_IFDIR {
			s.respondError(id, "event_failed",
				"save-as path is a directory: "+TruncBytes(rel, 120), audit,
				map[string]any{"path": rel})
			return
		}
		if typ != syscall.S_IFREG {
			s.respondError(id, "event_failed",
				"save-as path is not a regular file: "+TruncBytes(rel, 120), audit,
				map[string]any{"path": rel})
			return
		}
		if !overwrite {
			s.respondError(id, "file_exists",
				"save-as target exists: "+TruncBytes(rel, 120), audit,
				map[string]any{"path": rel, "overwrite_required": true})
			return
		}
		if binaryFileExt(rel) {
			s.respondError(id, "binary_file",
				"save-as target is a binary file: "+TruncBytes(rel, 120), audit,
				map[string]any{"path": rel})
			return
		}
		if fiSt.Size > 64<<10 {
			fd, berr := syscall.Openat(parentFd, base, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
			if berr == nil {
				buf := make([]byte, 8192)
				n, _ := syscall.Pread(fd, buf, 0)
				_ = syscall.Close(fd)
				if n > 0 && bytes.IndexByte(buf[:n], 0) >= 0 {
					s.respondError(id, "binary_file",
						"save-as target is a binary file: "+TruncBytes(rel, 120), audit,
						map[string]any{"path": rel})
					return
				}
			}
		}
		mode = os.FileMode(fiSt.Mode).Perm()
	}
	if binaryTextAt("", rel, b.text()) {
		s.respondError(id, "binary_file",
			"save-as target is a binary file: "+TruncBytes(rel, 120), audit,
			map[string]any{"path": rel})
		return
	}
	if err := writeSaveAsAtomicAt(parentFd, base, b.text(), mode, exists); err != nil {
		s.respondError(id, "event_failed",
			"cannot write "+TruncBytes(rel, 120)+": "+StrerrorLike(err), audit,
			map[string]any{"path": rel})
		return
	}
	oldName := b.Name
	oldModified := b.Modified
	b.Name = rel
	if pathAttemptOK(resolvedAbs) && filepath.IsAbs(filepath.FromSlash(resolvedAbs)) {
		b.AbsPath = filepath.ToSlash(filepath.Clean(filepath.FromSlash(resolvedAbs)))
		if filepath.IsAbs(filepath.FromSlash(rel)) {
			b.Cwd = filepath.ToSlash(filepath.Dir(b.AbsPath))
		} else {
			b.Cwd = pathParentAttempt(rel)
		}
	}
	if rec != nil {
		rec.Title = b.Name
		if b.Cwd != "" {
			rec.currentDir = b.Cwd
		}
	}
	b.Modified = false
	s.refreshFileBaseline(b)
	if s.vm != nil {
		s.vm.syncEditableViews(s.core, false)
	}
	s.core.Echo = TruncBytes("Saved as "+rel, 255)
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok":           true,
		"view":         s.snapView(&snap),
		"view_id":      rec.ID,
		"path":         rel,
		"old_path":     oldName,
		"created":      !exists,
		"overwritten":  exists,
		"overwrite":    overwrite,
		"was_modified": oldModified,
		"modified":     false,
		"echo":         s.core.Echo,
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handleRevertBuffer(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if mrec := s.markdownRevertTarget(req); mrec != nil {
		s.handleMarkdownRevert(req, id, audit, mrec)
		return
	}
	rec, b, code, msg := s.resolveEditableTargetBuffer(req, "revert-buffer")
	if code == "read_only_view" && rec != nil {
		if rec.Kind == viewKindOutput && rec.Output != nil {
			if outputEditableSurface(rec) {
				s.respondNotFileBuffer(id, audit, rec, "revert-buffer")
			} else {
				s.respondReadOnlyView(id, audit, rec, "revert-buffer")
			}
			return
		}
		s.respondReadOnlyView(id, audit, rec, "revert-buffer")
		return
	}
	if code != "" {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	rel := b.Name
	if rel == "" || strings.HasPrefix(rel, "*") || !pathAttemptOK(rel) {
		s.respondError(id, "invalid_request", "revert-buffer needs a workspace path", audit,
			map[string]any{"view_id": rec.ID})
		return
	}
	// Resolve the file the buffer actually represents first (the canonical
	// symlink target captured at open/save), matching save, save-conflict, and
	// the modified-on-disk watcher (bufferRootRel). A buffer first opened via a
	// symlink keeps that link as its display Name even after being reopened
	// through the real path; falling back to Name only when no canonical
	// AbsPath identity exists avoids file_not_found when the link is gone or
	// retargeted (and keeps revert consistent with what save writes).
	revertRoot, revertRel, rok := bufferRootRel(s, b)
	if servicePathHasControl(rel) || servicePathHasControl(revertRel) || !rok {
		s.respondError(id, "invalid_request",
			"revert-buffer path is invalid", audit,
			map[string]any{"view_id": rec.ID})
		return
	}
	confined, rerr := openConfinedRoot(revertRoot)
	if rerr != nil {
		s.respondError(id, "event_failed",
			"cannot open workspace root", audit, map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	trel := revertRel
	defer confined.Close()
	fd, _, oerr := confined.openPathFollow(trel, syscall.O_RDONLY, 0)
	if oerr != nil {
		if errors.Is(oerr, syscall.ENOENT) {
			s.respondError(id, "file_not_found",
				"cannot revert "+TruncBytes(rel, 120)+": no such file", audit,
				map[string]any{"path": rel, "view_id": rec.ID})
			return
		}
		if errors.Is(oerr, errConfineEscape) || errors.Is(oerr, errConfineLoop) ||
			errors.Is(oerr, errConfinePath) || errors.Is(oerr, syscall.ELOOP) {
			s.respondError(id, "event_failed",
				"cannot read "+TruncBytes(rel, 120)+": too many levels of symbolic links", audit,
				map[string]any{"path": rel, "view_id": rec.ID})
			return
		}
		if errors.Is(oerr, syscall.EACCES) || errors.Is(oerr, syscall.EPERM) {
			s.respondError(id, "event_failed",
				"cannot read "+TruncBytes(rel, 120)+": permission denied", audit,
				map[string]any{"path": rel, "view_id": rec.ID})
			return
		}
		s.respondError(id, "event_failed",
			"cannot read "+TruncBytes(rel, 120)+": "+StrerrorLike(oerr), audit,
			map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	f := os.NewFile(uintptr(fd), filepath.Base(trel))
	fi, serr := f.Stat()
	if serr != nil {
		_ = f.Close()
		s.respondError(id, "event_failed",
			"cannot access "+TruncBytes(rel, 120)+": "+StrerrorLike(serr), audit,
			map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	if fi.IsDir() {
		_ = f.Close()
		s.respondError(id, "event_failed",
			"revert-buffer path is a directory: "+TruncBytes(rel, 120), audit,
			map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		s.respondError(id, "event_failed",
			"revert-buffer path is not a regular file: "+TruncBytes(rel, 120), audit,
			map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	if binaryFileExt(rel) || binaryFileExt(revertRel) {
		_ = f.Close()
		s.respondError(id, "binary_file",
			"revert-buffer path is a binary file: "+TruncBytes(rel, 120), audit,
			map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	data, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		if os.IsNotExist(err) {
			s.respondError(id, "file_not_found",
				"cannot revert "+TruncBytes(rel, 120)+": no such file", audit,
				map[string]any{"path": rel, "view_id": rec.ID})
			return
		}
		s.respondError(id, "event_failed",
			"cannot read "+TruncBytes(rel, 120)+": "+StrerrorLike(err), audit,
			map[string]any{"path": rel, "view_id": rec.ID})
		return
	}
	if fi.Size() > 64<<10 && len(data) > 0 {
		n := len(data)
		if n > 8192 {
			n = 8192
		}
		if bytes.IndexByte(data[:n], 0) >= 0 {
			s.respondError(id, "binary_file",
				"revert-buffer path is a binary file: "+TruncBytes(rel, 120), audit,
				map[string]any{"path": rel, "view_id": rec.ID})
			return
		}
	}
	text := string(data)
	oldText := b.text()
	oldModified := b.Modified
	oldPoint := b.Point
	oldHasMark := b.HasMark
	oldMark := b.Mark
	b.setText(text)
	b.Undo = nil
	b.Redo = nil
	b.Modified = false
	if oldPoint < 0 {
		oldPoint = 0
	}
	if oldPoint > len(text) {
		oldPoint = len(text)
	}
	b.Point = oldPoint
	if oldHasMark {
		if oldMark < 0 {
			oldMark = 0
		}
		if oldMark > len(text) {
			oldMark = len(text)
		}
		b.Mark = oldMark
		b.HasMark = true
	}
	b.invalidatePointCache()
	s.setFileBaselineFromInfo(b, revertRoot, revertRel, fi)
	if s.vm != nil {
		s.vm.syncEditableViews(s.core, false)
	}
	s.core.Echo = "Reverted"
	s.seq++
	snap := s.makeSnapshot(audit)
	line, col := b.pointLineCol(b.Point)
	fields := map[string]any{
		"ok":                 true,
		"view":               s.snapView(&snap),
		"view_id":            rec.ID,
		"path":               rel,
		"reverted":           true,
		"changed":            oldText != text,
		"discarded_modified": oldModified,
		"modified":           false,
		"echo":               s.core.Echo,
		"point":              viewPoint{Offset: b.Point, Line: line, Col: col},
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}
