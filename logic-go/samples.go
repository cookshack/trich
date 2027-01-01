package logic

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Bundled language samples support. The host's `samples` command opens the
// canonical samples directory as an ordinary Dir view in the current pane.
// Directories inside the workspace use the ordinary workspace-relative Dir
// path; external samples directories open as ordinary absolute Dir paths.
// There is no virtual alias path.

func canonicalServiceDir(raw string) (string, string) {
	if raw == "" || len(raw) >= 4096 || servicePathHasControl(raw) {
		return "", "invalid_path"
	}
	if !filepath.IsAbs(raw) {
		return "", "invalid_path"
	}
	clean := filepath.Clean(raw)
	lst, err := os.Lstat(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return "", "dir_missing"
		}
		return "", "dir_unreadable"
	}
	if lst.Mode()&os.ModeSymlink != 0 {
		return "", "dir_symlink"
	}
	if !lst.IsDir() {
		return "", "dir_not_dir"
	}
	rp, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", "dir_unreadable"
	}
	rp = filepath.Clean(rp)
	st, err := os.Stat(rp)
	if err != nil || !st.IsDir() {
		return "", "dir_not_dir"
	}
	f, err := os.Open(rp)
	if err != nil {
		return "", "dir_unreadable"
	}
	_ = f.Close()
	return rp, ""
}

// bufferAbsTarget returns the absolute parent/base of a file-backed buffer when
// its UI/display Name may be relative to its own cwd rather than a workspace.
func bufferAbsTarget(b *Buffer) (root, rel string, ok bool) {
	if b == nil || b.AbsPath == "" || !pathAttemptOK(b.AbsPath) {
		return "", "", false
	}
	abs := filepath.Clean(filepath.FromSlash(b.AbsPath))
	if !filepath.IsAbs(abs) {
		return "", "", false
	}
	if b.Name != "" && !strings.HasPrefix(b.Name, "*") &&
		filepath.Base(filepath.Clean(filepath.FromSlash(b.Name))) != filepath.Base(abs) {
		// The display/path name was changed independently (legacy fixture
		// mutation or unsaved rename); resolve through Name instead.
		return "", "", false
	}
	return filepath.ToSlash(filepath.Dir(abs)), filepath.Base(abs), true
}

// resolveCoreFilePath maps a buffer/event path to the base root and path value
// used by open/save. Ordinary paths resolve under WorkRoot (or are absolute /
// relative with ..) with normal OS semantics.
func resolveCoreFilePath(core *SliceCore, path string) (string, string, bool) {
	if core == nil || path == "" || !pathAttemptOK(path) {
		return "", "", false
	}
	return core.WorkRoot, path, true
}

func (s *contextService) handleSamplesOpen(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	raw := ""
	if v := jsonGet(req, "dir"); v != nil && v.Kind == JSONString {
		raw = v.Str
	}
	canonical, reason := canonicalServiceDir(raw)
	if reason != "" {
		s.respondError(id, reason, "samples directory unavailable: "+reason, audit, nil)
		return
	}
	replace := true
	if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONBool {
			s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
			return
		}
		replace = v.Boolean
	}
	work := "."
	if s.core != nil && s.core.WorkRoot != "" {
		work = s.core.WorkRoot
	}
	workAbs, werr := filepath.Abs(work)
	if werr != nil {
		s.respondError(id, "event_failed", "cannot resolve workspace root", audit, nil)
		return
	}
	workCanon, cerr := resolveCanonicalAllowMissing(workAbs)
	if cerr == false {
		workCanon = filepath.Clean(workAbs)
	}
	openPath := canonical
	if pathInsideRoot(workCanon, canonical) {
		rel, rerr := filepath.Rel(workCanon, canonical)
		if rerr != nil {
			s.respondError(id, "event_failed", "cannot open samples directory", audit, nil)
			return
		}
		rel = filepath.ToSlash(rel)
		if rel == "" || rel == "." {
			rel = "."
		} else {
			norm, nerr := s.normalizeDirPathFor(rel)
			if nerr != nil {
				s.respondError(id, "event_failed", "cannot open samples directory", audit, nil)
				return
			}
			rel = norm
		}
		openPath = rel
	}
	s.openDirPrepared(openPath, "current", "vertical", replace, nil, nil, "", id, audit)
}

func bufferRootRel(s *contextService, b *Buffer) (string, string, bool) {
	if root, rel, ok := bufferAbsTarget(b); ok {
		return root, rel, true
	}
	if s == nil || s.core == nil || b == nil {
		return "", "", false
	}
	return resolveCoreFilePath(s.core, b.Name)
}

func bufferRootRelTarget(s *contextService, b *Buffer, target string) (string, string, bool) {
	if b != nil && target == b.Name {
		if root, rel, ok := bufferAbsTarget(b); ok {
			return root, rel, true
		}
	}
	if s == nil || s.core == nil {
		return "", "", false
	}
	return resolveCoreFilePath(s.core, target)
}
