package logic

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Bounded runtime HOME directory support for `goto home` (A-g h).
//
// HOME is outside the workspace in normal use, so it cannot be opened through
// the ordinary workspace-relative Dir path. Instead goto-home canonicalizes
// HOME once, registers it as an ephemeral runtime root on the core (never
// persisted to restore files), and exposes it through the fixed `@home` alias
// exactly like the bounded `@samples` alias. Every listing/navigation/open/save
// resolves through the confined-root helpers rooted at the canonical HOME, so
// absolute paths and symlink escapes are still rejected, while the workspace
// root confinement for ordinary Dir/file operations is unchanged.

const homeDirAlias = "@home"

func isHomeAliasPath(p string) bool {
	return p == homeDirAlias || strings.HasPrefix(p, homeDirAlias+"/")
}

func isEphemeralAliasPath(p string) bool {
	return isSamplesAliasPath(p) || isHomeAliasPath(p)
}

func homeDirViewTitle(p string) string {
	if p == homeDirAlias || p == "" {
		return "Dir ~"
	}
	if strings.HasPrefix(p, homeDirAlias+"/") {
		sub := p[len(homeDirAlias)+1:]
		if sub != "" {
			return "Dir ~/" + sub
		}
	}
	return "Dir ~"
}

func homeAliasParentPath(p string) (string, bool) {
	if p == homeDirAlias || strings.HasPrefix(p, homeDirAlias+"/") == false {
		return "", false
	}
	sub := p[len(homeDirAlias)+1:]
	if sub == "" || sub == "." {
		return "", false
	}
	parent := path.Dir(sub)
	if parent == "." || parent == "/" || parent == "" {
		return homeDirAlias, true
	}
	return homeDirAlias + "/" + parent, true
}

func normalizeHomeAliasPath(raw string) (string, error) {
	if raw == homeDirAlias {
		return homeDirAlias, nil
	}
	if strings.HasPrefix(raw, homeDirAlias+"/") == false {
		return "", newDirOpErr("invalid_path", "invalid directory path")
	}
	rest := raw[len(homeDirAlias)+1:]
	if rest == "" {
		return homeDirAlias, nil
	}
	norm, err := normalizeDirPathWithParent(rest)
	if err != nil {
		return "", newDirOpErr("invalid_path", "invalid directory path")
	}
	if norm == "." {
		return homeDirAlias, nil
	}
	return homeDirAlias + "/" + norm, nil
}

// homeAliasSubpath validates an @home alias path and returns its path relative
// to the canonical HOME root. Missing trailing components are allowed (later
// filesystem ops report not_found); control bytes are rejected.
func (c *SliceCore) homeAliasSubpath(p string) (string, bool) {
	if c == nil || c.homeRoot == "" || isHomeAliasPath(p) == false {
		return "", false
	}
	if p == homeDirAlias {
		return ".", true
	}
	rel := p[len(homeDirAlias)+1:]
	if rel == "" || !pathAttemptOK(rel) {
		return "", false
	}
	return rel, true
}

// homeAliasRoot resolves a buffer/file path under the bounded runtime HOME
// root. It mirrors samplesAliasRoot for resolveCoreFilePath.
func (c *SliceCore) homeAliasRoot(p string) (string, string, bool) {
	rel, ok := c.homeAliasSubpath(p)
	if ok == false {
		return "", "", false
	}
	return c.homeRoot, rel, true
}

func homeCanonicalDir() (string, string) {
	raw, err := os.UserHomeDir()
	if err != nil || raw == "" {
		return "", "home_unavailable"
	}
	return samplesCanonicalDir(raw)
}

func (s *contextService) homeAliasDirConfined(aliasPath string) bool {
	if s == nil || s.core == nil || isHomeAliasPath(aliasPath) == false {
		return false
	}
	_, ok := s.core.homeAliasSubpath(aliasPath)
	return ok
}

// homeAliasEntriesBudgetCancel reads a bounded @home listing through the
// confined-root helpers. It returns complete=false with no partial entries
// when a budget is exceeded (or errDirReadCanceled when cancel fires), so the
// shared Dir async worker can finish large HOME listings off the service loop.
func (s *contextService) homeAliasEntriesBudgetCancel(aliasPath string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}) ([]dirEntry, bool, error) {
	if s == nil || s.core == nil || s.core.homeRoot == "" {
		return nil, false, newDirOpErr("event_failed", "home directory is not available")
	}
	rel, ok := s.core.homeAliasSubpath(aliasPath)
	if ok == false {
		return nil, false, newDirOpErr("invalid_path", "invalid home directory path: %s", TruncBytes(aliasPath, 120))
	}
	root, err := openConfinedRoot(s.core.homeRoot)
	if err != nil {
		return nil, false, newDirOpErr("event_failed", "cannot open home directory")
	}
	defer root.Close()
	entries, complete, derr := root.readDirEntriesBudgetCancel(rel, entryBudget, durBudget, cancel)
	if derr != nil {
		if errors.Is(derr, errDirReadCanceled) {
			return nil, false, errDirReadCanceled
		}
		if errors.Is(derr, syscall.ENOTDIR) {
			return nil, false, fmt.Errorf("not a directory: %s", TruncBytes(aliasPath, 120))
		}
		return nil, false, fmt.Errorf("cannot open directory %s: %s", TruncBytes(aliasPath, 120), StrerrorLike(derr))
	}
	if complete == false {
		return nil, false, nil
	}
	for i := range entries {
		sub := strings.TrimPrefix(filepath.ToSlash(entries[i].Path), "./")
		if sub == "" || sub == "." {
			entries[i].Path = homeDirAlias
		} else {
			entries[i].Path = homeDirAlias + "/" + sub
		}
	}
	return entries, true, nil
}

func (s *contextService) homeAliasEntries(aliasPath string) ([]dirEntry, error) {
	entries, _, err := s.homeAliasEntriesBudgetCancel(aliasPath, 0, 0, nil)
	return entries, err
}

// buildHomeAliasRec creates (if needed) or refreshes the bounded @home Dir
// view. The listing path/title only use the fixed alias so absolute host
// paths never enter view state, logs, or restore files.
func (s *contextService) buildHomeAliasRecAt(norm string) (*serviceViewRec, error) {
	if isHomeAliasPath(norm) == false {
		return nil, newDirOpErr("invalid_path", "invalid directory path")
	}
	entries, err := s.homeAliasEntries(norm)
	if err != nil {
		return nil, err
	}
	return s.buildHomeAliasRecFromEntriesAt(norm, entries), nil
}

func (s *contextService) buildHomeAliasRecFromEntriesAt(norm string, entries []dirEntry) *serviceViewRec {
	rec := s.vm.byDirPath[norm]
	if rec == nil {
		rec = s.vm.newView(viewKindListing, "dir", dirViewTitle(norm))
		rec.Dir = &dirViewState{
			Path: norm, Entries: entries, Sort: "time-desc", Filter: "",
			Marks: []string{}, Revision: 1, History: []string{}, Cursor: 0,
			WorktreeID: "workspace-0",
		}
		s.dirUpdateParent(rec.Dir)
		s.vm.byDirPath[norm] = rec
	} else if rec.Dir != nil {
		rec.Title = dirViewTitle(norm)
		rec.Dir.Entries = entries
		rec.Dir.contentGen++
		rec.Dir.Revision++
		rec.Dir.invalidMode = "refresh"
		s.dirUpdateParent(rec.Dir)
		rows := dirRowCount(rec.Dir)
		if rows == 0 {
			rec.Dir.Cursor = 0
		} else if rec.Dir.Cursor >= rows {
			rec.Dir.Cursor = rows - 1
		}
		if rec.Dir.Cursor < 0 {
			rec.Dir.Cursor = 0
		}
	}
	// Bounded alias Dir buffers have no absolute filesystem current dir; clear
	// any inherited newView activeCwd so host/profile path resolution falls
	// back to the absolute resolved target.
	rec.currentDir = ""
	return rec
}

func (s *contextService) buildHomeAliasRec() (*serviceViewRec, error) {
	return s.buildHomeAliasRecAt(homeDirAlias)
}

func (s *contextService) handleGotoHome(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if s.core == nil || s.vm == nil {
		s.respondError(id, "event_failed", "home directory is not available", audit, nil)
		return
	}
	canonical, reason := homeCanonicalDir()
	if reason != "" {
		s.respondError(id, reason, "home directory unavailable: "+reason, audit,
			map[string]any{"reason": reason})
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
	p := s.vm.activePaneState()
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.core.homeRoot = canonical
	s.dirReadMaybeAsync(homeDirAlias, func(entries []dirEntry, err error) {
		if err != nil {
			s.core.homeRoot = ""
			code, msg := dirOpErrorCode(err)
			s.respondError(id, code, msg, audit, map[string]any{"reason": code})
			return
		}
		rec := s.buildHomeAliasRecFromEntriesAt(homeDirAlias, entries)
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
			"path": homeDirAlias, "mode": "dir",
			"files": len(rec.Dir.Entries),
		}
		s.respond(id, fields, audit)
		s.publish(snap)
	})
}

// openHomeAliasDir honors open-dir on the bounded @home alias path.
func (s *contextService) openHomeAliasDir(req *JsonVal, id any, audit *auditMeta, norm string, replace bool) bool {
	if !isHomeAliasPath(norm) {
		return false
	}
	if s.core == nil || s.core.homeRoot == "" {
		s.respondError(id, "home_unavailable", "home directory unavailable: home_unavailable", audit, nil)
		return true
	}
	if s.homeAliasDirConfined(norm) == false {
		s.respondError(id, "invalid_path",
			"invalid home directory path: "+TruncBytes(norm, 120), audit, nil)
		return true
	}
	s.dirReadMaybeAsync(norm, func(entries []dirEntry, err error) {
		if err != nil {
			code, msg := dirOpErrorCode(err)
			s.respondError(id, code, msg, audit, nil)
			return
		}
		rec := s.buildHomeAliasRecFromEntriesAt(norm, entries)
		p := s.vm.activePaneState()
		if p == nil {
			s.respondError(id, "event_failed", "no active pane", audit, nil)
			return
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
			"path": rec.Dir.Path, "show_hidden": rec.Dir.ShowHidden,
			"show_backups": rec.Dir.ShowBackups,
		}
		s.respond(id, fields, audit)
		s.publish(snap)
	})
	return true
}
