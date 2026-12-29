package logic

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Per-buffer/view current directory model (todo 106).
//
// Every service view exposes a current directory (`SurfaceView.current_dir`)
// used as the base for relative path commands aimed at the active pane/view:
//   - editable file-backed buffer -> parent directory of the buffer path;
//   - scratch/unsaved editable view -> explicit origin override if set, else
//     workspace root "." (fallback);
//   - Dir listing -> exact listed directory (rec.Dir.Path), updated by
//     enter/up/back/navigate;
//   - Code/external session -> its buffer/worktree directory when known, else
//     workspace root fallback;
//   - shell/compile output -> command cwd when present, else workspace fallback;
//   - rendered Markdown -> parent directory of the source path, else workspace
//     fallback;
//   - builtins/special/processes -> documented workspace fallback ".".
//
// Values are path attempts (workspace-relative or absolute) resolved with the
// todo 075 OS path-attempt policy; no secret/token values are derived here.

// homeAttemptRoot returns the user's absolute HOME for leading-`~` path
// attempts. HOME must be a non-empty, absolute, control-free path; when it is
// unavailable expansion fails safely instead of guessing a filesystem root.
func homeAttemptRoot() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || servicePathHasControl(home) ||
		!filepath.IsAbs(filepath.FromSlash(home)) {
		return "", false
	}
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(home))), true
}

// expandHomePathAttempt expands a leading `~` or `~/...` attempt to an
// absolute HOME path (todo 166), lexically normalized like any other absolute
// 075 path attempt. Bare `~` names HOME; `~/../x` cleans under HOME using
// normal absolute-path semantics. `~user` is rejected (ok=false) rather than
// treated as a relative filename. Non-tilde attempts are returned unchanged.
func expandHomePathAttempt(raw string) (string, bool) {
	if raw == "" || servicePathHasControl(raw) {
		return "", false
	}
	if raw == "~" {
		home, ok := homeAttemptRoot()
		if !ok {
			return "", false
		}
		return home, true
	}
	if strings.HasPrefix(raw, "~/") {
		home, ok := homeAttemptRoot()
		if !ok {
			return "", false
		}
		return path.Clean(home + filepath.ToSlash(raw[1:])), true
	}
	if strings.HasPrefix(raw, "~") {
		return "", false
	}
	return raw, true
}

// requestRawIsAbsolute reports whether a raw user attempt is self-contained
// (absolute OS path or leading-`~/` HOME path) and can bypass a missing
// current-dir base under the todo 075 path-attempt policy.
func requestRawIsAbsolute(raw string) bool {
	if strings.HasPrefix(filepath.ToSlash(raw), "/") {
		return true
	}
	return raw == "~" || strings.HasPrefix(raw, "~/")
}

func normalizeCwdAttempt(raw string) (string, bool) {
	if raw == "" || !pathAttemptOK(raw) {
		return "", false
	}
	expanded, ok := expandHomePathAttempt(raw)
	if !ok {
		return "", false
	}
	clean := path.Clean(filepath.ToSlash(expanded))
	if clean == "" {
		clean = "."
	}
	return clean, true
}

// joinCwdAttempt resolves a user path attempt against a base current dir
// attempt. Absolute paths, leading `~`/`~/` HOME paths, and bounded aliases
// are preserved absolute; relative paths (including `..`) are lexically joined
// onto the base. The result is still a path attempt validated/attempted by the
// OS under todo 075.
func joinCwdAttempt(base, raw string) string {
	if raw == "" {
		return raw
	}
	if isSamplesAliasPath(raw) || isHomeAliasPath(raw) {
		// Preserve bounded alias path attempts verbatim (including `..`
		// components) so the alias confined-root resolver applies 075 rules.
		return raw
	}
	if expanded, ok := expandHomePathAttempt(raw); !ok {
		return raw
	} else if expanded != raw {
		return path.Clean(filepath.ToSlash(expanded))
	}
	cleanRaw := path.Clean(filepath.ToSlash(raw))
	if strings.HasPrefix(cleanRaw, "/") {
		return cleanRaw
	}
	cleanBase, ok := normalizeCwdAttempt(base)
	if !ok || cleanBase == "." || cleanBase == "" {
		return cleanRaw
	}
	if strings.HasPrefix(cleanBase, "/") {
		return path.Clean(cleanBase + "/" + cleanRaw)
	}
	return path.Clean(cleanBase + "/" + cleanRaw)
}

// pathParentAttempt returns the parent directory path attempt for a file path
// attempt (for example "sub/a.txt" -> "sub", "a.txt" -> ".", "/a" -> "/").
func pathParentAttempt(file string) string {
	clean, ok := normalizeCwdAttempt(file)
	if !ok {
		return "."
	}
	parent := path.Dir(clean)
	if parent == "" {
		return "."
	}
	return parent
}

func (s *contextService) bufferForViewRec(rec *serviceViewRec) *Buffer {
	if s == nil || s.core == nil || rec == nil {
		return nil
	}
	if rec.Kind == viewKindEditable && rec.BufferID > 0 {
		for _, b := range s.core.Buffers {
			if b != nil && b.ID == rec.BufferID {
				return b
			}
		}
	}
	return nil
}

// absCwdForAttempt canonicalizes a path attempt to an absolute directory.
// Relative attempts resolve against baseAbs when provided (legacy relative
// test/fixture flows); product views always store absolute cwd values.
func absCwdForAttempt(baseAbs, raw string) (string, bool) {
	if raw == "" || !pathAttemptOK(raw) || isEphemeralAliasPath(raw) {
		return "", false
	}
	if isHomeAliasPath(raw) || isSamplesAliasPath(raw) {
		return raw, true
	}
	clean := filepath.Clean(filepath.FromSlash(raw))
	if !filepath.IsAbs(clean) {
		if baseAbs == "" || !filepath.IsAbs(baseAbs) {
			return filepath.ToSlash(clean), true
		}
		clean = filepath.Join(baseAbs, clean)
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	return filepath.ToSlash(filepath.Clean(clean)), true
}

func (s *contextService) legacyBaseCwd() string {
	if s != nil && s.core != nil && s.core.WorkRoot != "" {
		return s.core.WorkRoot
	}
	return ""
}

// viewCurrentDirAttemptFor is the single current-directory derivation for a
// view record. Stored absolute cwd values are authoritative; legacy fixtures
// derive relative path attempts from buffer/listing fields.
func viewCurrentDirAttemptFor(core *SliceCore, rec *serviceViewRec) string {
	if rec == nil {
		return ""
	}
	if rec.currentDir != "" && !isEphemeralAliasPath(rec.currentDir) &&
		rec.Kind != viewKindListing && rec.Kind != viewKindEditable &&
		rec.Kind != viewKindExternal {
		if clean, ok := normalizeCwdAttempt(rec.currentDir); ok {
			return clean
		}
	}
	switch rec.Kind {
	case viewKindEditable:
		var b *Buffer
		if core != nil {
			for _, cand := range core.Buffers {
				if cand != nil && cand.ID == rec.BufferID {
					b = cand
					break
				}
			}
		}
		if b != nil && b.Cwd != "" {
			if clean, ok := normalizeCwdAttempt(b.Cwd); ok {
				return clean
			}
		}
		if b != nil && b.AbsPath != "" && filepath.IsAbs(filepath.FromSlash(b.AbsPath)) && b.Cwd != "" {
			return pathParentAttempt(b.AbsPath)
		}
		if b != nil && b.Name != "" && !strings.HasPrefix(b.Name, "*") &&
			pathAttemptOK(b.Name) {
			return pathParentAttempt(b.Name)
		}
		if rec.currentDir != "" {
			if clean, ok := normalizeCwdAttempt(rec.currentDir); ok {
				return clean
			}
		}
		return ""
	case viewKindListing:
		// A bounded @home/@samples alias Dir has no absolute/host filesystem
		// current dir: never inherit a stale rec.currentDir (newView seeds it
		// from the previously active view). Host callers fall back to the
		// absolute resolved open-dir target for alias/unknown Dir bases.
		if rec.Dir != nil && rec.Dir.Path != "" {
			if isEphemeralAliasPath(rec.Dir.Path) {
				return ""
			}
			if clean, ok := normalizeCwdAttempt(rec.Dir.Path); ok {
				return clean
			}
			return ""
		}
		if rec.currentDir != "" && !isEphemeralAliasPath(rec.currentDir) {
			if clean, ok := normalizeCwdAttempt(rec.currentDir); ok {
				return clean
			}
		}
		return ""
	case viewKindExternal:
		if rec.External != nil && rec.External.bufferWork != "" &&
			!isEphemeralAliasPath(rec.External.bufferWork) {
			if clean, ok := normalizeCwdAttempt(rec.External.bufferWork); ok {
				return clean
			}
		}
		if rec.currentDir != "" {
			if clean, ok := normalizeCwdAttempt(rec.currentDir); ok {
				return clean
			}
		}
		return ""
	case viewKindOutput:
		if rec.Output != nil && rec.Output.Cwd != "" &&
			!isEphemeralAliasPath(rec.Output.Cwd) {
			if clean, ok := normalizeCwdAttempt(rec.Output.Cwd); ok {
				return clean
			}
		}
		return ""
	case viewKindMarkdown:
		if rec.Markdown != nil && rec.Markdown.SourcePath != "" &&
			!isEphemeralAliasPath(rec.Markdown.SourcePath) &&
			pathAttemptOK(rec.Markdown.SourcePath) {
			return pathParentAttempt(rec.Markdown.SourcePath)
		}
		return ""
	case viewKindCompare:
		if rec.currentDir != "" && !isEphemeralAliasPath(rec.currentDir) {
			return rec.currentDir
		}
		return ""
	default:
		return ""
	}
}

func (s *contextService) viewCurrentDirAttempt(rec *serviceViewRec) string {
	var core *SliceCore
	if s != nil {
		core = s.core
	}
	return viewCurrentDirAttemptFor(core, rec)
}

// activeViewRec prefers the active pane's shown view (the real focus source),
// falling back to the focused view record. This keeps path-command bases and
// replace:true targets on the same pane even if a restored layout carries a
// focus id from another pane.
func (s *contextService) activeViewRec() *serviceViewRec {
	if s == nil || s.vm == nil {
		return nil
	}
	if p := s.vm.activePaneState(); p != nil && p.View != "" {
		if rec := s.vm.byID[p.View]; rec != nil {
			return rec
		}
	}
	if s.vm.focus != "" {
		if rec := s.vm.byID[s.vm.focus]; rec != nil {
			return rec
		}
	}
	return nil
}

func (s *contextService) currentDirAttemptForRequest(req *JsonVal) string {
	base, _, code, _ := s.requestCurrentDirBase(req)
	if code != "" {
		return ""
	}
	return base
}

// requestCurrentDirBase resolves the explicit base/target context for a path
// command:
//   - optional `base:"workspace"` resolves against the workspace WorkRoot;
//   - optional `base:"current"` (default) resolves against the selected view;
//   - explicit `view` or `pane` (or `session`) selects that target's dir;
//   - otherwise the active pane's view (then focused view) current dir is used;
//   - no current dir / unavailable target view falls back to workspace root ".".
func (s *contextService) requestCurrentDirBase(req *JsonVal) (base string, rec *serviceViewRec, code, msg string) {
	baseMode := "current"
	if req != nil {
		if v := jsonGet(req, "base"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				return "", nil, "invalid_request", "base must be a string"
			}
			switch v.Str {
			case "current", "workspace":
				baseMode = v.Str
			default:
				return "", nil, "invalid_request", "base must be current or workspace"
			}
		}
	}
	var targetReq *JsonVal
	if req != nil && (jsonGet(req, "view") != nil && jsonGet(req, "view").Kind != JSONNull ||
		jsonGet(req, "pane") != nil && jsonGet(req, "pane").Kind != JSONNull ||
		jsonGet(req, "session") != nil && jsonGet(req, "session").Kind != JSONNull) {
		// A copy is unnecessary: pass the original request but avoid the
		// target keys for base-only mode below.
		targetReq = req
	}
	if targetReq != nil && (baseMode == "current" || baseMode == "workspace") {
		if v := jsonGet(targetReq, "pane"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				return "", nil, "invalid_request", "pane must be a string"
			}
			if s == nil || s.vm == nil {
				return "", nil, "pane_not_found", "unknown pane: " + TruncBytes(v.Str, 120)
			}
			p := s.vm.findPane(v.Str)
			if p == nil {
				return "", nil, "pane_not_found", "unknown pane: " + TruncBytes(v.Str, 120)
			}
			if p.View != "" {
				rec = s.vm.byID[p.View]
			}
		}
		if rec == nil {
			if v := jsonGet(targetReq, "view"); v != nil && v.Kind != JSONNull {
				if v.Kind != JSONString {
					return "", nil, "invalid_request", "view must be a string"
				}
				if s == nil || s.vm == nil {
					return "", nil, "view_not_found", "unknown view: " + TruncBytes(v.Str, 120)
				}
				rec = s.vm.byID[v.Str]
				if rec == nil {
					return "", nil, "view_not_found", "unknown view: " + TruncBytes(v.Str, 120)
				}
			}
		}
		if rec == nil {
			if v := jsonGet(targetReq, "session"); v != nil && v.Kind != JSONNull {
				if v.Kind != JSONString {
					return "", nil, "invalid_request", "session must be a string"
				}
				if s != nil && s.vm != nil {
					for _, r := range s.vm.views {
						if r != nil && r.Kind == viewKindExternal && r.External != nil &&
							r.External.SessionID == v.Str {
							rec = r
							break
						}
					}
				}
				if rec == nil {
					return "", nil, "view_not_found", "unknown session: " + TruncBytes(v.Str, 120)
				}
			}
		}
	}
	if baseMode == "workspace" {
		// Legacy fixture base (--work); product contexts have no stored
		// workspace root and reject the explicit mode. Relative attempts are
		// preserved as relative fixture paths resolved through the legacy base.
		if s.legacyBaseCwd() != "" {
			return ".", rec, "", ""
		}
		return "", nil, "no_buffer", "no workspace root: use the active buffer directory"
	}
	if targetReq != nil {
		// target rec already selected above
	}
	if rec == nil {
		rec = s.activeViewRec()
	}
	if rec == nil {
		if s.legacyBaseCwd() != "" {
			return ".", nil, "", ""
		}
		return "", nil, "no_buffer", "no active buffer"
	}
	base = s.viewCurrentDirAttempt(rec)
	if base == "" {
		if s.legacyBaseCwd() != "" {
			return ".", rec, "", ""
		}
		return "", nil, "no_buffer", "active buffer has no current directory"
	}
	return base, rec, "", ""
}

// requestPathAttempt resolves a raw user path for an op request against its
// target view current directory (or workspace base when requested). Absolute
// paths and leading `~`/`~/` HOME paths are self-contained: they bypass
// missing-base no_buffer errors while still flowing through the downstream 075
// path validation. `~user`/control/drive invalid attempts are rejected
// explicitly instead of silently resolving relative to a cwd.
func (s *contextService) requestPathAttempt(req *JsonVal, raw string) (string, *serviceViewRec, string, string) {
	if raw == "" || !pathAttemptOK(raw) {
		return "", nil, "invalid_path", "invalid path attempt"
	}
	expanded, ok := expandHomePathAttempt(raw)
	if !ok {
		return "", nil, "invalid_path", "invalid path attempt"
	}
	raw = expanded
	base, rec, code, msg := s.requestCurrentDirBase(req)
	if code != "" {
		if code == "no_buffer" && requestRawIsAbsolute(raw) {
			if !pathAttemptOK(raw) {
				return "", rec, "invalid_path", "invalid path attempt"
			}
			return joinCwdAttempt("", raw), rec, "", ""
		}
		return "", rec, code, msg
	}
	resolved := joinCwdAttempt(base, raw)
	if resolved == "" || !pathAttemptOK(resolved) {
		return "", rec, "invalid_path", "invalid path attempt"
	}
	return resolved, rec, "", ""
}
