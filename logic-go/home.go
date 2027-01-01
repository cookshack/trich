package logic

import (
	"os"
	"path/filepath"
	"strings"
)

// Runtime HOME directory support for `goto home` (A-g h).
//
// HOME is outside the workspace in normal use. goto-home canonicalizes HOME
// once and opens it as an ordinary absolute Dir listing, displayed with the
// home-shortened `~` path label/title. There is no virtual alias path: home is
// just a normal directory path.

func homeCanonicalDir() (string, string) {
	raw, err := os.UserHomeDir()
	if err != nil || raw == "" {
		return "", "home_unavailable"
	}
	return canonicalServiceDir(raw)
}

// homeDisplayRoot returns the canonical absolute HOME used only for display
// shortening (`/home/matt` -> `~`). Unavailable/malformed HOME simply disables
// shortening without failing the listing.
func homeDisplayRoot() (string, bool) {
	raw, err := os.UserHomeDir()
	if err != nil || raw == "" || servicePathHasControl(raw) ||
		!filepath.IsAbs(filepath.FromSlash(raw)) {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(raw))
	if resolved, rerr := filepath.EvalSymlinks(clean); rerr == nil {
		clean = resolved
	}
	return filepath.ToSlash(filepath.Clean(clean)), true
}

// homeShortenPath turns a canonical absolute path at or below HOME into its
// `~`/`~/...` display form. Non-home paths are returned unchanged.
func homeShortenPath(p string) string {
	if p == "" {
		return p
	}
	home, ok := homeDisplayRoot()
	if !ok {
		return p
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
	if clean == home {
		return "~"
	}
	if strings.HasPrefix(clean, home+"/") {
		return "~" + clean[len(home):]
	}
	return p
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
	if v := jsonGet(req, "open_in"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString || v.Str != "current" {
			s.respondError(id, "invalid_request", "open_in must be current", audit, nil)
			return
		}
	}
	s.openDirPrepared(dirCanonicalAbsPath(canonical), "current", "vertical",
		replace, nil, nil, "", id, audit)
}
