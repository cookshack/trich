package logic

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Bundled language samples support. The host's `samples` command opens the
// bundled directory as an ordinary Dir view in the current pane, so samples
// open as normal editable file views and every global editor command works on
// them. Directories inside the workspace use the existing workspace-relative
// Dir path directly. An external samples root (for example the app tree
// samples when the launch cwd is elsewhere) is exposed through one
// bounded, read-only alias rooted at the canonical samples directory: only
// regular, owned, readable files are listed (at most 64, sorted by name), and
// every file operation resolves through the confined root so symlinks can
// never escape the samples directory.

const (
	samplesDirAlias = "@samples"
	samplesMaxFiles = 64
)

func isSamplesAliasPath(p string) bool {
	return p == samplesDirAlias || strings.HasPrefix(p, samplesDirAlias+"/")
}

func (c *SliceCore) samplesAliasRoot(p string) (string, string, bool) {
	if c == nil || c.samplesRoot == "" {
		return "", "", false
	}
	if p == samplesDirAlias {
		return c.samplesRoot, ".", true
	}
	if !strings.HasPrefix(p, samplesDirAlias+"/") {
		return "", "", false
	}
	rel := p[len(samplesDirAlias)+1:]
	if samplesEntryNameSafe(rel) == false {
		return "", "", false
	}
	if !pathAttemptOK(rel) || samplesEntryNameSafe(rel) == false {
		return "", "", false
	}
	entries, err := scanSamplesDir(c.samplesRoot)
	if err != nil {
		return "", "", false
	}
	for _, e := range entries {
		if e.Name == rel {
			return c.samplesRoot, rel, true
		}
	}
	return "", "", false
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
// used by open/save. Normal paths resolve under WorkRoot (or are absolute /
// relative with ..); the bounded @samples/@home aliases resolve under their
// registered roots.
func resolveCoreFilePath(core *SliceCore, path string) (string, string, bool) {
	if core == nil || path == "" || !pathAttemptOK(path) {
		return "", "", false
	}
	if isSamplesAliasPath(path) {
		return core.samplesAliasRoot(path)
	}
	if isHomeAliasPath(path) {
		return core.homeAliasRoot(path)
	}
	return core.WorkRoot, path, true
}

func (s *contextService) samplesPathConfined(path string) bool {
	if s == nil || s.core == nil {
		return false
	}
	if isSamplesAliasPath(path) {
		_, _, ok := s.core.samplesAliasRoot(path)
		return ok
	}
	if isHomeAliasPath(path) {
		_, _, ok := s.core.homeAliasRoot(path)
		return ok
	}
	return pathAttemptOK(path)
}

func (s *contextService) samplesPathEscapes(path string) bool {
	if isSamplesAliasPath(path) || isHomeAliasPath(path) {
		return !s.samplesPathConfined(path)
	}
	return !pathAttemptOK(path)
}

func samplesCanonicalDir(raw string) (string, string) {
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

func samplesEntryNameSafe(name string) bool {
	if name == "" || name[0] == '.' {
		return false
	}
	if len(name) >= 128 || servicePathHasControl(name) {
		return false
	}
	return !strings.ContainsAny(name, "/\\")
}

// scanSamplesDir reads one directory through a confined root, keeping only
// bounded safe regular owned readable files sorted by name.
func scanSamplesDir(rootAbs string) ([]dirEntry, error) {
	root, err := openConfinedRoot(rootAbs)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	all, err := root.readDirEntries(".")
	if err != nil {
		return nil, err
	}
	euid := uint32(os.Geteuid())
	out := make([]dirEntry, 0, len(all))
	for _, e := range all {
		if !samplesEntryNameSafe(e.Name) || e.Kind != "file" ||
			e.Mode&syscall.S_IFMT != syscall.S_IFREG || e.Uid != euid {
			continue
		}
		fd, _, oerr := root.openPathFollow(e.Name, syscall.O_RDONLY, 0)
		if oerr != nil {
			continue
		}
		st, ferr := fstatFd(fd)
		_ = syscall.Close(fd)
		if ferr != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG || uint32(st.Uid) != euid {
			continue
		}
		e.Path = samplesDirAlias + "/" + e.Name
		e.Hidden = false
		e.Backup = false
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > samplesMaxFiles {
		out = out[:samplesMaxFiles]
	}
	return out, nil
}

func (s *contextService) samplesAliasEntries() ([]dirEntry, error) {
	if s == nil || s.core == nil || s.core.samplesRoot == "" {
		return nil, fmt.Errorf("samples directory is not registered")
	}
	return scanSamplesDir(s.core.samplesRoot)
}

func (s *contextService) samplesAliasRec() *serviceViewRec {
	if s == nil || s.vm == nil {
		return nil
	}
	return s.vm.byDirPath[samplesDirAlias]
}

// buildSamplesAliasRec creates (if needed) the bounded external samples Dir
// view and refreshes its entries. Path/title use the fixed alias so absolute
// host paths never enter the view, logs, or restore file.
func (s *contextService) buildSamplesAliasRec() (*serviceViewRec, error) {
	entries, err := s.samplesAliasEntries()
	if err != nil {
		return nil, err
	}
	rec := s.samplesAliasRec()
	if rec == nil {
		rec = s.vm.newView(viewKindListing, "dir", "Dir samples")
		rec.Dir = &dirViewState{
			Path: samplesDirAlias, Entries: entries, Sort: "name-asc",
			Filter: "", Marks: []string{}, Revision: 1, History: []string{},
			Cursor: 0, WorktreeID: "workspace-0",
		}
		s.dirUpdateParent(rec.Dir)
		s.vm.byDirPath[samplesDirAlias] = rec
	} else {
		rec.Title = "Dir samples"
		rec.Dir.Entries = entries
		rec.Dir.contentGen++
		s.dirUpdateParent(rec.Dir)
		rec.Dir.Revision++
		rec.Dir.invalidMode = "refresh"
		rows := dirRowCount(rec.Dir)
		if rec.Dir.Cursor >= rows {
			if rows == 0 {
				rec.Dir.Cursor = 0
			} else {
				rec.Dir.Cursor = rows - 1
			}
		}
	}
	// Bounded @samples alias Dir has no absolute filesystem current dir; clear
	// any inherited newView activeCwd so host/profile path resolution falls
	// back to the absolute resolved target.
	rec.currentDir = ""
	return rec, nil
}

// samplesOpenWorkspaceDir opens a canonical samples directory that lies inside
// the workspace via the ordinary workspace-relative Dir path.
func (s *contextService) samplesOpenWorkspaceDir(rel string, replace bool) (*serviceViewRec, error) {
	norm, err := s.normalizeDirPathFor(rel)
	if err != nil {
		return nil, err
	}
	rec := s.vm.byDirPath[norm]
	if rec == nil {
		entries, rerr := s.dirReadEntries(norm)
		if rerr != nil {
			return nil, rerr
		}
		rec = s.vm.newView(viewKindListing, "dir", dirViewTitle(norm))
		rec.Dir = &dirViewState{
			Path: norm, headerAbs: s.dirHeaderAbsPath(norm),
			Entries: entries, Sort: "time-desc", Filter: "",
			Marks: []string{}, Revision: 1, History: []string{}, Cursor: 0,
			WorktreeID: "workspace-0",
		}
		s.dirUpdateParent(rec.Dir)
		s.dirWatchBaseline(rec)
		s.vm.byDirPath[norm] = rec
	} else if rec.Dir != nil {
		if rerr := s.dirRefresh(rec); rerr != nil {
			return nil, rerr
		}
	}
	if replace {
		p := s.vm.activePaneState()
		if p == nil {
			return nil, fmt.Errorf("no active pane")
		}
		s.vm.replaceActiveTab(s.core, p, rec.ID, true)
	} else {
		p := s.vm.paneContaining(rec.ID)
		if p == nil {
			p = s.vm.activePaneState()
		}
		if p == nil {
			return nil, fmt.Errorf("no active pane")
		}
		s.vm.activateView(s.core, p, rec.ID, true)
	}
	return rec, nil
}

func (s *contextService) placeSamplesAliasRec(rec *serviceViewRec, replace bool) error {
	if replace {
		p := s.vm.activePaneState()
		if p == nil {
			return fmt.Errorf("no active pane")
		}
		s.vm.replaceActiveTab(s.core, p, rec.ID, true)
		return nil
	}
	p := s.vm.paneContaining(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		return fmt.Errorf("no active pane")
	}
	s.vm.activateView(s.core, p, rec.ID, true)
	return nil
}

func (s *contextService) handleSamplesOpen(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	raw := ""
	if v := jsonGet(req, "dir"); v != nil && v.Kind == JSONString {
		raw = v.Str
	}
	canonical, reason := samplesCanonicalDir(raw)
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
	var rec *serviceViewRec
	if pathInsideRoot(workCanon, canonical) {
		rel, rerr := filepath.Rel(workCanon, canonical)
		if rerr != nil {
			s.respondError(id, "event_failed", "cannot open samples directory", audit, nil)
			return
		}
		rel = filepath.ToSlash(rel)
		if rel == "" {
			rel = "."
		}
		opened, oerr := s.samplesOpenWorkspaceDir(rel, replace)
		if oerr != nil {
			code, msg := dirOpErrorCode(oerr)
			s.respondError(id, code, msg, audit, nil)
			return
		}
		rec = opened
	} else {
		if s.core == nil {
			s.respondError(id, "event_failed", "samples directory unavailable", audit, nil)
			return
		}
		s.core.samplesRoot = canonical
		opened, oerr := s.buildSamplesAliasRec()
		if oerr != nil {
			s.respondError(id, "dir_unreadable", "samples directory unavailable: dir_unreadable", audit, nil)
			return
		}
		if perr := s.placeSamplesAliasRec(opened, replace); perr != nil {
			s.respondError(id, "event_failed", perr.Error(), audit, nil)
			return
		}
		rec = opened
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"path": rec.Dir.Path, "mode": "dir",
		"files": len(rec.Dir.Entries),
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

// openSamplesAliasDir honors C-x C-j / open-dir on the bounded alias path.
func (s *contextService) openSamplesAliasDir(req *JsonVal, id any, audit *auditMeta, norm string, replace bool, revealNorm string) bool {
	if !isSamplesAliasPath(norm) {
		return false
	}
	if norm != samplesDirAlias {
		s.respondError(id, "invalid_path", "invalid directory path", audit, nil)
		return true
	}
	if s.samplesAliasRec() == nil && (s.core == nil || s.core.samplesRoot == "") {
		// No external samples root has been registered in this context.
		return false
	}
	rec, err := s.buildSamplesAliasRec()
	if err != nil {
		s.respondError(id, "event_failed", "cannot open samples directory", audit, nil)
		return true
	}
	if revealNorm != "" && revealNorm != samplesDirAlias {
		if _, _, ok := s.core.samplesAliasRoot(revealNorm); ok {
			selectDirEntryByPath(rec.Dir, revealNorm)
		}
	}
	p := s.vm.activePaneState()
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return true
	}
	if replace {
		s.vm.replaceActiveTab(s.core, p, rec.ID, true)
	} else if pc := s.vm.paneContaining(rec.ID); pc != nil {
		s.vm.activateView(s.core, pc, rec.ID, true)
	} else {
		s.vm.activateView(s.core, p, rec.ID, true)
	}
	s.ensureDirSelectionVisible(rec)
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"path": samplesDirAlias, "show_hidden": rec.Dir.ShowHidden,
		"show_backups": rec.Dir.ShowBackups,
	}
	if revealNorm != "" && revealNorm != "." {
		fields["reveal"] = revealNorm
	}
	s.respond(id, fields, audit)
	s.publish(snap)
	return true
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
