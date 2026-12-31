package logic

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Service-owned rendered Markdown view (todo 076)                            */
/*                                                                            */
/* Kind "markdown" is an additive non-editable structured view in the normal  */
/* pane/tab/layout taxonomy. It stores only the source path + parsed model;   */
/* raw file contents are never persisted in restore files, traces or logs.    */

func isMarkdownPath(p string) bool {
	if p == "" {
		return false
	}
	base := p
	if idx := strings.LastIndexAny(base, "/\\"); idx >= 0 {
		base = base[idx+1:]
	}
	lower := strings.ToLower(base)
	switch {
	case strings.HasSuffix(lower, ".md"):
		return true
	case strings.HasSuffix(lower, ".markdown"):
		return true
	case strings.HasSuffix(lower, ".mdown"):
		return true
	case strings.HasSuffix(lower, ".mkd"):
		return true
	}
	return false
}

type markdownState struct {
	SourcePath string
	Name       string
	Root       string
	Rel        string
	Stat       fileStat
	Exists     bool
	FromBuffer bool
	Status     string
	Reason     string
	Revision   int
	Doc        *mdDocument
	Fallback   []string
	Cache      map[int]*mdRendered
	CacheOrder []int
	// ModifiedOnDisk is additive runtime-only metadata (never persisted in
	// restore): true while the on-disk source differs from the rendered
	// snapshot (Stat) and the previously rendered content remains visible.
	// DiskStatus/DiskReason carry the bounded deterministic watch state
	// ("changed"/"deleted"/"recreated") for payloads and transition logs.
	ModifiedOnDisk bool
	DiskStatus     string
	DiskReason     string
}

func (st *markdownState) clearModifiedOnDisk() bool {
	if st == nil {
		return false
	}
	changed := st.ModifiedOnDisk || st.DiskStatus != "" || st.DiskReason != ""
	st.ModifiedOnDisk = false
	st.DiskStatus = ""
	st.DiskReason = ""
	return changed
}

func (st *markdownState) setModifiedOnDisk(status, reason string) bool {
	if st == nil {
		return false
	}
	if st.ModifiedOnDisk && st.DiskStatus == status && st.DiskReason == reason {
		return false
	}
	st.ModifiedOnDisk = true
	st.DiskStatus = status
	st.DiskReason = reason
	return true
}

func (st *markdownState) invalidateCache() {
	st.Cache = make(map[int]*mdRendered)
	st.CacheOrder = nil
}

func (st *markdownState) renderedFor(cols int) *mdRendered {
	width := cols - 8
	if width < markdownMinWidth {
		width = markdownMinWidth
	}
	if width > markdownMaxWidth {
		width = markdownMaxWidth
	}
	if st.Cache == nil {
		st.Cache = make(map[int]*mdRendered)
	}
	if r := st.Cache[width]; r != nil {
		return r
	}
	var r *mdRendered
	if st.Status == "ok" && st.Doc != nil {
		r = mdRenderDocument(st.Doc, width)
	} else {
		r = mdRenderFallback(st.Status, st.Reason, st.Name, st.Fallback, width)
	}
	if len(st.CacheOrder) >= 4 {
		old := st.CacheOrder[0]
		st.CacheOrder = st.CacheOrder[1:]
		delete(st.Cache, old)
	}
	st.Cache[width] = r
	st.CacheOrder = append(st.CacheOrder, width)
	return r
}

func (st *markdownState) payload(rend *mdRendered) map[string]any {
	if rend == nil {
		rend = st.renderedFor(80)
	}
	status := st.Status
	if status == "" {
		status = "ok"
	}
	spans := rend.Spans
	if spans == nil {
		spans = []mdSpan{}
	}
	links := rend.Links
	if links == nil {
		links = []mdLink{}
	}
	anchors := rend.Anchors
	if anchors == nil {
		anchors = []mdAnchor{}
	}
	headings := rend.Headings
	if headings == nil {
		headings = []mdHeading{}
	}
	codeBlocks := rend.CodeBlocks
	if codeBlocks == nil {
		codeBlocks = []mdCodeBlock{}
	}
	truncated := rend.Truncated || (st.Doc != nil && st.Doc.truncated)
	scales := rend.LineScales
	if len(scales) != len(rend.Lines) {
		scales = make([]float64, len(rend.Lines))
		for i := range scales {
			scales[i] = 1.0
		}
	}
	fields := map[string]any{
		"source_path":       st.SourcePath,
		"source_name":       st.Name,
		"status":            status,
		"reason":            st.Reason,
		"read_only":         true,
		"revision":          st.Revision,
		"line_count":        len(rend.Lines),
		"line_scales":       scales,
		"spans":             spans,
		"links":             links,
		"anchors":           anchors,
		"headings":          headings,
		"code_blocks":       codeBlocks,
		"truncated":         truncated,
		"truncated_lines":   rend.TruncatedLines,
		"spans_truncated":   rend.SpansTruncated,
		"links_truncated":   rend.LinksTruncated,
		"anchors_truncated": rend.AnchorsTrunc,
		"limits": map[string]any{
			"max_source_bytes":   markdownMaxSourceBytes,
			"max_source_lines":   markdownMaxSourceLines,
			"max_rendered_lines": markdownMaxRenderedLines,
			"max_line_bytes":     markdownMaxRenderedLine,
			"max_spans":          markdownMaxSpans,
			"max_spans_per_line": markdownMaxSpansPerLine,
			"max_links":          markdownMaxLinks,
			"max_table_cells":    markdownMaxTableCells,
		},
	}
	if st.ModifiedOnDisk {
		fields["modified_on_disk"] = true
		if st.DiskStatus != "" {
			fields["disk_status"] = st.DiskStatus
		}
		if st.DiskReason != "" {
			fields["disk_reason"] = st.DiskReason
		}
	}
	return fields
}

func markdownSourceName(p string) string {
	base := p
	if idx := strings.LastIndexAny(base, "/\\"); idx >= 0 {
		base = base[idx+1:]
	}
	if base == "" {
		base = "markdown"
	}
	base = strings.ToValidUTF8(base, "?")
	if len(base) > 120 {
		base = TruncBytes(base, 120)
	}
	return base
}

func markdownBinaryData(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	if bytes.IndexByte(data[:n], 0) >= 0 {
		return true
	}
	return false
}

func markdownFallbackLines(data []byte) []string {
	text := strings.ToValidUTF8(string(data), "\ufffd")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	raw := strings.Split(text, "\n")
	if len(raw) > markdownMaxFallbackLines {
		raw = raw[:markdownMaxFallbackLines]
	}
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		l = strings.ReplaceAll(l, "\x00", "")
		for i := 0; i < len(l); i++ {
			if l[i] < 0x20 && l[i] != '\t' {
				l = l[:i] + " " + l[i+1:]
			}
		}
		if len(l) > 160 {
			l = l[:160]
		}
		out = append(out, l)
	}
	return out
}

func (st *markdownState) setContentParse(text string) {
	text = strings.ToValidUTF8(text, "\ufffd")
	st.Doc = mdParseDocument(text)
	st.Status = "ok"
	st.Reason = ""
	st.Fallback = nil
	st.invalidateCache()
}

func (st *markdownState) setFallback(status, reason string, data []byte) {
	st.Doc = nil
	st.Status = status
	if st.Status == "" {
		st.Status = "fallback"
	}
	st.Reason = reason
	if status == "fallback" && reason == "too_large" {
		st.Fallback = markdownFallbackLines(data)
	} else {
		st.Fallback = nil
	}
	st.invalidateCache()
}

// readMarkdownSource reads one markdown source under the current context path
// policy (workspace-relative, absolute/.. attempts, and bounded @aliases) with
// a hard byte bound and no shell/network access.
func (s *contextService) readMarkdownSource(p string) (data []byte, root, rel string, st fileStat, status, reason, errCode, errMsg string) {
	if s == nil || s.core == nil || p == "" || !pathAttemptOK(p) {
		return nil, "", "", fileStat{}, "error", "invalid_path", "invalid_request",
			confinedPathError("invalid markdown path", p)
	}
	root, rel, ok := resolveCoreFilePath(s.core, p)
	if !ok {
		return nil, "", "", fileStat{}, "error", "invalid_path", "invalid_request",
			confinedPathError("invalid markdown path", p)
	}
	cr, err := openConfinedRoot(root)
	if err != nil {
		return nil, "", "", fileStat{}, "error", "unreadable", "event_failed",
			"cannot open markdown path root"
	}
	defer cr.Close()
	fd, _, oerr := cr.openPathFollow(rel, syscall.O_RDONLY, 0)
	if oerr != nil {
		if isMissingStatErr(oerr) {
			return nil, "", "", fileStat{}, "missing", "file_not_found", "file_not_found",
				"markdown file not found: " + TruncBytes(p, 120)
		}
		if errors.Is(oerr, syscall.EACCES) || errors.Is(oerr, syscall.EPERM) {
			return nil, "", "", fileStat{}, "error", "permission_denied", "event_failed",
				"cannot read markdown file: permission denied"
		}
		return nil, "", "", fileStat{}, "error", "unreadable", "event_failed",
			"cannot read markdown file: " + TruncBytes(p, 120)
	}
	f := os.NewFile(uintptr(fd), filepath.Base(rel))
	fi, serr := f.Stat()
	if serr != nil {
		_ = f.Close()
		return nil, "", "", fileStat{}, "error", "unreadable", "event_failed",
			"cannot access markdown file: " + TruncBytes(p, 120)
	}
	if fi.IsDir() {
		_ = f.Close()
		return nil, "", "", fileStat{}, "error", "is_directory", "event_failed",
			"markdown path is a directory: " + TruncBytes(p, 120)
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, "", "", fileStat{}, "error", "not_regular", "event_failed",
			"markdown path is not a regular file: " + TruncBytes(p, 120)
	}
	st = fileStatFromInfo(fi)
	buf, rerr := io.ReadAll(io.LimitReader(f, markdownMaxSourceBytes+1))
	_ = f.Close()
	if rerr != nil {
		return nil, "", "", fileStat{}, "error", "unreadable", "event_failed",
			"cannot read markdown file: " + TruncBytes(p, 120)
	}
	if len(buf) > markdownMaxSourceBytes {
		return buf[:markdownMaxSourceBytes], root, rel, st, "fallback", "too_large", "", ""
	}
	if markdownBinaryData(buf) {
		return nil, root, rel, st, "fallback", "binary_file", "", ""
	}
	return buf, root, rel, st, "ok", "", "", ""
}

func (s *contextService) buildMarkdownState(p string, override *string) (*markdownState, string, string) {
	if s == nil || s.core == nil || p == "" || !pathAttemptOK(p) {
		return nil, "invalid_request", confinedPathError("invalid markdown path", p)
	}
	st := &markdownState{
		SourcePath: p,
		Name:       markdownSourceName(p),
		Status:     "ok",
		Revision:   1,
	}
	if override != nil {
		st.FromBuffer = true
		st.Exists = true
		if root, rel, ok := resolveCoreFilePath(s.core, p); ok {
			st.Root = root
			st.Rel = rel
		}
		st.setContentParse(*override)
		return st, "", ""
	}
	data, root, rel, fst, status, reason, errCode, errMsg := s.readMarkdownSource(p)
	if errCode != "" {
		return nil, errCode, errMsg
	}
	st.Root = root
	st.Rel = rel
	st.Stat = fst
	st.Exists = status != "missing"
	if status == "ok" {
		st.setContentParse(string(data))
	} else {
		st.setFallback(status, reason, data)
	}
	return st, "", ""
}

func (s *contextService) markdownPaneCols(rec *serviceViewRec) int {
	if s == nil || s.vm == nil || rec == nil {
		return 80
	}
	cols := 80
	layout, viewports, _ := s.vm.buildLayout(s.core)
	if p := s.vm.paneShowingView(rec.ID); p != nil {
		if vp := viewports[p.ID]; vp != nil && vp.Cols > 0 {
			cols = vp.Cols
		}
	}
	if p := s.vm.paneContaining(rec.ID); p != nil {
		if vp := viewports[p.ID]; vp != nil && vp.Cols > 0 {
			cols = vp.Cols
		}
	}
	_ = layout
	return cols
}

func (s *contextService) openMarkdownInternal(p, openIn, orientation string, replace bool, override *string) (*serviceViewRec, string, string) {
	if s == nil || s.core == nil || s.vm == nil {
		return nil, "event_failed", "markdown requires a service context"
	}
	if !pathAttemptOK(p) {
		return nil, "invalid_request", confinedPathError("invalid markdown path", p)
	}
	openPath := p
	if !isEphemeralAliasPath(openPath) {
		clean := filepath.ToSlash(filepath.Clean(openPath))
		if clean != "" && clean != "." {
			openPath = clean
		}
	}
	rec := s.vm.byMarkdownPath[openPath]
	if rec != nil && rec.Kind == viewKindMarkdown && rec.Markdown != nil {
		if override != nil {
			rec.Markdown.FromBuffer = true
			rec.Markdown.setContentParse(*override)
			rec.Markdown.clearModifiedOnDisk()
			rec.Markdown.Revision++
		} else {
			data, root, rel, fst, status, reason, errCode, errMsg := s.readMarkdownSource(openPath)
			if errCode != "" {
				if errCode == "file_not_found" {
					// Re-read race: missing source falls back safely.
					rec.Markdown.FromBuffer = false
					rec.Markdown.Stat = fileStat{}
					rec.Markdown.Exists = false
					rec.Markdown.Root = root
					rec.Markdown.Rel = rel
					rec.Markdown.setFallback("missing", "file_not_found", nil)
					rec.Markdown.clearModifiedOnDisk()
					rec.Markdown.Revision++
				} else {
					return nil, errCode, errMsg
				}
			} else {
				rec.Markdown.FromBuffer = false
				rec.Markdown.Root = root
				rec.Markdown.Rel = rel
				rec.Markdown.Stat = fst
				rec.Markdown.Exists = true
				if status == "ok" {
					rec.Markdown.setContentParse(string(data))
				} else {
					rec.Markdown.setFallback(status, reason, data)
				}
				rec.Markdown.clearModifiedOnDisk()
				rec.Markdown.Revision++
			}
		}
		rec.Title = "Rich: " + rec.Markdown.Name
		rec.contentRev++
	} else {
		state, code, msg := s.buildMarkdownState(openPath, override)
		if state == nil {
			return nil, code, msg
		}
		rec = s.vm.newView(viewKindMarkdown, "markdown", "Rich: "+state.Name)
		rec.currentDir = pathParentAttempt(openPath)
		rec.Markdown = state
		s.vm.byMarkdownPath[openPath] = rec
	}
	if openIn == "split" {
		pane := s.vm.activePaneState()
		if pane == nil {
			return nil, "event_failed", "no active pane"
		}
		split, ok := s.vm.splitPane(pane.ID, orientation, rec.ID, s.core)
		if !ok || split == nil {
			return nil, "event_failed", "cannot split pane"
		}
		return rec, "", ""
	}
	pane := s.vm.activePaneState()
	if pane == nil {
		return nil, "event_failed", "no active pane"
	}
	if replace {
		s.vm.replaceActiveTab(s.core, pane, rec.ID, true)
	} else {
		s.vm.openViewCurrent(s.core, rec.ID, true)
	}
	return rec, "", ""
}

func (s *contextService) markdownRendered(rec *serviceViewRec) *mdRendered {
	if rec == nil || rec.Markdown == nil {
		return &mdRendered{Lines: []string{""}, LineScales: []float64{1.0}, Spans: []mdSpan{}, Links: []mdLink{}}
	}
	return rec.Markdown.renderedFor(s.markdownPaneCols(rec))
}

func (s *contextService) reloadMarkdownRec(rec *serviceViewRec) (bool, string) {
	if rec == nil || rec.Kind != viewKindMarkdown || rec.Markdown == nil {
		return false, "not_markdown"
	}
	st := rec.Markdown
	oldRev := st.Revision
	wasModified := st.ModifiedOnDisk
	if st.FromBuffer {
		// Explicit reload always re-reads the source file from disk.
		st.FromBuffer = false
	}
	base := st.SourcePath
	if base == "" || !pathAttemptOK(base) {
		return false, "invalid_path"
	}
	data, root, rel, fst, status, reason, errCode, errMsg := s.readMarkdownSource(base)
	if errCode != "" {
		if errCode == "file_not_found" {
			st.Root = root
			st.Rel = rel
			st.Stat = fileStat{}
			st.Exists = false
			st.setFallback("missing", "file_not_found", nil)
			st.clearModifiedOnDisk()
			st.Revision = oldRev + 1
			rec.contentRev++
			if wasModified {
				s.logMarkdownWatch("reloaded", rec, st.Status, st.Reason)
			}
			return true, "missing"
		}
		return false, errCode + ": " + errMsg
	}
	st.Root = root
	st.Rel = rel
	st.Stat = fst
	st.Exists = true
	if status == "ok" {
		st.setContentParse(string(data))
	} else {
		st.setFallback(status, reason, data)
	}
	st.clearModifiedOnDisk()
	st.Revision = oldRev + 1
	rec.contentRev++
	if wasModified {
		s.logMarkdownWatch("reloaded", rec, st.Status, st.Reason)
	}
	return true, st.Status
}

func (s *contextService) resolveMarkdownTarget(req *JsonVal) (*serviceViewRec, string, string) {
	if s == nil || s.vm == nil {
		return nil, "event_failed", "no view manager"
	}
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "view must be a string"
		}
		rec := s.vm.byID[v.Str]
		if rec == nil {
			return nil, "view_not_found", "unknown view: " + TruncBytes(v.Str, 120)
		}
		if rec.Kind != viewKindMarkdown || rec.Markdown == nil {
			return nil, "not_markdown", "view " + rec.ID + " is not a markdown view"
		}
		return rec, "", ""
	}
	if v := jsonGet(req, "path"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			return nil, "invalid_request", "path must be a string"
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
		return nil, "view_not_found", "no open markdown view for path: " + TruncBytes(v.Str, 120)
	}
	if s.vm.focus != "" {
		if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind == viewKindMarkdown && rec.Markdown != nil {
			return rec, "", ""
		}
	}
	if p := s.vm.activePaneState(); p != nil && p.View != "" {
		if rec := s.vm.byID[p.View]; rec != nil && rec.Kind == viewKindMarkdown && rec.Markdown != nil {
			return rec, "", ""
		}
	}
	return nil, "invalid_request", "markdown operation needs a markdown view"
}

func (s *contextService) respondMarkdownOpen(id any, audit *auditMeta, rec *serviceViewRec, action string, extra map[string]any) {
	s.cleanupUnreferencedProcessesViews()
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok":      true,
		"action":  action,
		"view":    s.snapView(&snap),
		"view_id": rec.ID,
		"kind":    viewKindMarkdown,
		"path":    rec.Markdown.SourcePath,
		"title":   rec.Title,
	}
	rend := s.markdownRendered(rec)
	fields["status"] = rec.Markdown.Status
	fields["reason"] = rec.Markdown.Reason
	fields["line_count"] = len(rend.Lines)
	fields["links"] = len(rend.Links)
	fields["anchors"] = len(rend.Anchors)
	fields["truncated"] = rend.Truncated || (rec.Markdown.Doc != nil && rec.Markdown.Doc.truncated)
	for k, v := range extra {
		fields[k] = v
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

func (s *contextService) handleMarkdown(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "open"
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		action = *v
	}
	switch action {
	case "open":
		pv := jsonGet(req, "path")
		if pv == nil || pv.Kind != JSONString || pv.Str == "" {
			s.respondError(id, "invalid_request", "markdown open needs a string path", audit, nil)
			return
		}
		openIn := "current"
		if v, errMsg := optStringField(req, "open_in"); errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit, nil)
			return
		} else if v != nil {
			if *v != "current" && *v != "split" {
				s.respondError(id, "invalid_request", "open_in must be current or split", audit, nil)
				return
			}
			openIn = *v
		}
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
		replace := false
		if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
				return
			}
			replace = v.Boolean
		}
		openPath, _, baseCode, baseMsg := s.requestPathAttempt(req, pv.Str)
		if baseCode != "" {
			s.respondError(id, baseCode, baseMsg, audit, nil)
			return
		}
		rec, code, msg := s.openMarkdownInternal(openPath, openIn, orientation, replace, nil)
		if rec == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		s.respondMarkdownOpen(id, audit, rec, "open", nil)
	case "render", "view", "rich":
		overridePath := ""
		var override *string
		var pv *JsonVal
		if v := jsonGet(req, "path"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONString {
				s.respondError(id, "invalid_request", "path must be a string", audit, nil)
				return
			}
			resolvedPath, _, baseCode, baseMsg := s.requestPathAttempt(req, v.Str)
			if baseCode != "" {
				s.respondError(id, baseCode, baseMsg, audit, nil)
				return
			}
			overridePath = resolvedPath
			pv = v
		}
		_ = pv
		var focused *serviceViewRec
		if s.vm != nil {
			if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind == viewKindEditable {
				focused = rec
			}
			if focused == nil {
				if p := s.vm.activePaneState(); p != nil && p.View != "" {
					if rec := s.vm.byID[p.View]; rec != nil && rec.Kind == viewKindEditable {
						focused = rec
					}
				}
			}
		}
		if overridePath == "" {
			if focused == nil {
				s.respondError(id, "invalid_request", "markdown render needs an editable markdown buffer", audit, nil)
				return
			}
			var b *Buffer
			for _, buf := range s.core.Buffers {
				if buf.ID == focused.BufferID {
					b = buf
					break
				}
			}
			if b == nil {
				s.respondError(id, "view_not_found", "editable view has no buffer: "+focused.ID, audit, nil)
				return
			}
			if !isMarkdownPath(b.Name) {
				s.respondError(id, "not_markdown", "markdown render needs a markdown buffer: "+TruncBytes(b.Name, 120), audit, nil)
				return
			}
			overridePath = b.Name
			txt := b.text()
			override = &txt
		} else if !isMarkdownPath(overridePath) {
			// Still render any explicit path (rich accepts a path), but report
			// the kind based on extension not required.
		}
		rec, code, msg := s.openMarkdownInternal(overridePath, "current", "", true, override)
		if rec == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		s.respondMarkdownOpen(id, audit, rec, "render", nil)
	case "edit":
		rec, code, msg := s.resolveMarkdownTarget(req)
		if rec == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		srcID := rec.ID
		path := rec.Markdown.SourcePath
		editable, ocode, omsg := s.openFileInternal(path, path, 1, 1, "current", "", true)
		if editable == nil {
			s.respondError(id, ocode, omsg, audit, map[string]any{
				"source_view_id": srcID, "op": "markdown", "action": "edit", "no_mutation": true,
			})
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "action": "edit", "view": s.snapView(&snap),
			"view_id": editable.ID, "source_view_id": srcID, "path": path,
			"kind": viewKindEditable,
		}
		s.respond(id, fields, audit)
		s.publish(snap)
	case "reload", "revert":
		rec, code, msg := s.resolveMarkdownTarget(req)
		if rec == nil {
			s.respondError(id, code, msg, audit, nil)
			return
		}
		ok, status := s.reloadMarkdownRec(rec)
		if !ok {
			s.respondError(id, "event_failed", "cannot reload markdown: "+TruncBytes(status, 120), audit,
				map[string]any{"view_id": rec.ID, "op": "markdown", "action": action, "no_mutation": true})
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		rend := s.markdownRendered(rec)
		fields := map[string]any{
			"ok": true, "action": "reload", "view": s.snapView(&snap),
			"view_id": rec.ID, "path": rec.Markdown.SourcePath,
			"reverted": true, "reloaded": true, "changed": true,
			"modified_on_disk": false,
			"status":           rec.Markdown.Status, "reason": rec.Markdown.Reason,
			"line_count": len(rend.Lines),
			"truncated":  rend.Truncated || (rec.Markdown.Doc != nil && rec.Markdown.Doc.truncated),
		}
		s.respond(id, fields, audit)
		s.publish(snap)
	default:
		s.respondError(id, "invalid_request",
			"unknown markdown action: "+TruncBytes(action, 40)+" (supported: open, render, view, rich, edit, reload, revert)",
			audit, nil)
	}
}

func markdownAnchorLine(rend *mdRendered, anchor string) (int, string, bool) {
	if rend == nil {
		return 0, "", false
	}
	want := strings.ToLower(strings.TrimSpace(anchor))
	if want == "" {
		return 0, "", false
	}
	want = mdPercentDecode(want)
	for _, a := range rend.Anchors {
		if strings.EqualFold(a.ID, want) {
			return a.Line, a.ID, true
		}
	}
	// Fallback: match by heading slug/text.
	wantSlug := mdHeadingSlug(anchor)
	for _, a := range rend.Anchors {
		if a.ID == wantSlug || strings.EqualFold(a.ID, wantSlug) ||
			strings.EqualFold(a.Text, strings.TrimSpace(anchor)) {
			return a.Line, a.ID, true
		}
	}
	return 0, "", false
}

func (s *contextService) markdownScrollToLine(rec *serviceViewRec, line int, source string) (int, bool) {
	if s == nil || s.vm == nil || rec == nil {
		return 0, false
	}
	p := s.vm.paneShowingView(rec.ID)
	if p == nil {
		p = s.vm.paneContaining(rec.ID)
	}
	if p == nil {
		return 0, false
	}
	paneRows := 1
	_, viewports, _ := s.vm.buildLayout(s.core)
	if vp := viewports[p.ID]; vp != nil && vp.Rows > 0 {
		paneRows = vp.Rows
	}
	rows := paneTableRowsFor(rec, paneRows)
	rend := s.markdownRendered(rec)
	lineCount := len(rend.Lines)
	maxScroll := lineCount - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if line < 0 {
		line = 0
	}
	if line > maxScroll {
		line = maxScroll
	}
	p.ScrollY = line
	return line, true
}

func (s *contextService) handleMarkdownLink(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	rec, code, msg := s.resolveMarkdownTarget(req)
	if rec == nil {
		s.respondError(id, code, msg, audit, nil)
		return
	}
	rend := s.markdownRendered(rec)
	linkIdx := -1
	if v := jsonGet(req, "index"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 {
			s.respondError(id, "invalid_request", "index must be a non-negative integer", audit, nil)
			return
		}
		linkIdx = n
	} else if v := jsonGet(req, "link_index"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 {
			s.respondError(id, "invalid_request", "link_index must be a non-negative integer", audit, nil)
			return
		}
		linkIdx = n
	} else {
		line := -1
		col := -1
		if v := jsonGet(req, "line"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 {
				s.respondError(id, "invalid_request", "line must be a non-negative integer", audit, nil)
				return
			}
			line = n
		}
		if v := jsonGet(req, "col"); v != nil && v.Kind != JSONNull {
			n, ok := jsonIntStrict(v)
			if !ok || n < 0 {
				s.respondError(id, "invalid_request", "col must be a non-negative integer", audit, nil)
				return
			}
			col = n
		}
		for i := range rend.Links {
			l := &rend.Links[i]
			if line >= 0 && l.Line != line {
				continue
			}
			if col >= 0 && line >= 0 {
				lt := ""
				if line < len(rend.Lines) {
					lt = rend.Lines[line]
				}
				off, _ := viewPointLineColumns(lt, col)
				if off < l.Start || off >= l.End {
					continue
				}
			}
			linkIdx = i
			break
		}
	}
	if linkIdx < 0 || linkIdx >= len(rend.Links) {
		s.respondError(id, "link_not_found", "markdown view has no link at the requested position", audit,
			map[string]any{"view_id": rec.ID, "link_count": len(rend.Links), "no_mutation": true})
		return
	}
	link := rend.Links[linkIdx]
	kind := link.Kind
	if kind == "" {
		kind, _ = mdLinkKind(link.Href)
	}
	baseFields := map[string]any{
		"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
		"text": link.Text, "href": link.Href, "kind": kind,
		"anchor": link.Anchor,
	}
	switch kind {
	case "external":
		scheme := strings.ToLower(link.Href)
		if idx := strings.IndexByte(scheme, ':'); idx >= 0 {
			scheme = scheme[:idx]
		} else {
			scheme = ""
		}
		fields := map[string]any{"ok": true, "action": "external", "scheme": scheme}
		for k, v := range baseFields {
			fields[k] = v
		}
		fields["url"] = link.Href
		s.respond(id, fields, audit)
		return
	case "anchor":
		targetLine, anchorID, ok := markdownAnchorLine(rend, link.Anchor)
		if !ok {
			s.respondError(id, "anchor_not_found", "markdown link anchor not found in document", audit,
				map[string]any{"view_id": rec.ID, "link_index": linkIdx, "no_mutation": true})
			return
		}
		scrollY, scrolled := s.markdownScrollToLine(rec, targetLine, "anchor")
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "action": "anchor", "anchor": anchorID,
			"target_line": targetLine, "scroll_y": scrollY, "scrolled": scrolled,
			"view": s.snapView(&snap),
		}
		for k, v := range baseFields {
			fields[k] = v
		}
		fields["anchor"] = anchorID
		s.respond(id, fields, audit)
		s.publish(snap)
		return
	case "file":
		rawTarget := link.Href
		anchor := link.Anchor
		if idx := strings.IndexByte(rawTarget, '#'); idx >= 0 {
			rawTarget = rawTarget[:idx]
		}
		if idx := strings.IndexByte(rawTarget, '?'); idx >= 0 {
			rawTarget = rawTarget[:idx]
		}
		rawTarget = mdUnescapePunct(mdPercentDecode(rawTarget))
		rawTarget = strings.TrimSpace(rawTarget)
		if rawTarget == "" || servicePathHasControl(rawTarget) ||
			strings.HasPrefix(rawTarget, "/") || strings.HasPrefix(rawTarget, "\\") ||
			(len(rawTarget) >= 2 && isAlphaASCIIPath(rawTarget[0]) && rawTarget[1] == ':') ||
			strings.ContainsAny(rawTarget, "\\") {
			s.respondError(id, "link_escape", "markdown link target is not a safe relative path", audit,
				map[string]any{"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
					"kind": kind, "no_mutation": true})
			return
		}
		var targetPath string
		source := rec.Markdown.SourcePath
		if isSamplesAliasPath(source) {
			baseDir := path.Dir(source)
			joined := path.Clean(path.Join(baseDir, rawTarget))
			if joined == ".." || strings.HasPrefix(joined, "../") || !isSamplesAliasPath(joined) ||
				joined == samplesDirAlias {
				s.respondError(id, "link_escape", "markdown link target escapes the samples directory", audit,
					map[string]any{"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
						"kind": kind, "no_mutation": true})
				return
			}
			targetPath = joined
		} else if strings.HasPrefix(source, "/") {
			baseDir := path.Dir(source)
			joined := path.Clean(path.Join(baseDir, rawTarget))
			workAbs := "."
			if s.core != nil && s.core.WorkRoot != "" {
				workAbs = s.core.WorkRoot
			}
			workCanon, wok := resolveCanonicalAllowMissing(workAbs)
			if !wok {
				workCanon = filepath.Clean(workAbs)
			}
			joinedFull := filepath.FromSlash(joined)
			if !pathInsideRoot(workCanon, joinedFull) {
				s.respondError(id, "link_escape", "markdown link target escapes the workspace", audit,
					map[string]any{"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
						"kind": kind, "no_mutation": true})
				return
			}
			targetPath = filepath.ToSlash(joinedFull)
		} else {
			baseDir := path.Dir(source)
			joined := path.Clean(path.Join(baseDir, rawTarget))
			if joined == ".." || strings.HasPrefix(joined, "../") ||
				strings.HasPrefix(joined, "/") {
				s.respondError(id, "link_escape", "markdown link target escapes the workspace", audit,
					map[string]any{"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
						"kind": kind, "no_mutation": true})
				return
			}
			if joined == "." || joined == "" {
				s.respondError(id, "invalid_request", "markdown link target is empty", audit,
					map[string]any{"view_id": rec.ID, "link_index": linkIdx, "no_mutation": true})
				return
			}
			targetPath = joined
		}
		openIn := "current"
		if v, errMsg := optStringField(req, "open_in"); errMsg != "" {
			s.respondError(id, "invalid_request", errMsg, audit, nil)
			return
		} else if v != nil {
			if *v != "current" && *v != "split" {
				s.respondError(id, "invalid_request", "open_in must be current or split", audit, nil)
				return
			}
			openIn = *v
		}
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
		replace := true
		if v := jsonGet(req, "replace"); v != nil && v.Kind != JSONNull {
			if v.Kind != JSONBool {
				s.respondError(id, "invalid_request", "replace must be a boolean", audit, nil)
				return
			}
			replace = v.Boolean
		}
		if isMarkdownPath(targetPath) {
			target, ocode, omsg := s.openMarkdownInternal(targetPath, openIn, orientation, replace, nil)
			if target == nil {
				if ocode == "file_not_found" || ocode == "event_failed" {
					s.respondError(id, "link_not_found", "markdown link target was not found", audit,
						map[string]any{"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
							"kind": kind, "no_mutation": true})
				} else {
					s.respondError(id, ocode, omsg, audit, map[string]any{
						"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
						"kind": kind, "no_mutation": true,
					})
				}
				return
			}
			anchorTarget := -1
			if anchor != "" {
				tr := s.markdownRendered(target)
				if tl, _, ok := markdownAnchorLine(tr, anchor); ok {
					anchorTarget = tl
					s.markdownScrollToLine(target, tl, "link-anchor")
				}
			}
			s.seq++
			snap := s.makeSnapshot(audit)
			fields := map[string]any{
				"ok": true, "action": "open-markdown",
				"view": s.snapView(&snap), "view_id": target.ID,
				"opened_view_id": target.ID, "delete_view_id": "",
				"target_line": anchorTarget,
			}
			for k, v := range baseFields {
				fields[k] = v
			}
			s.respond(id, fields, audit)
			s.publish(snap)
			return
		}
		target, ocode, omsg := s.openFileInternal(targetPath, targetPath, 1, 1, openIn, orientation, replace)
		if target == nil {
			if ocode == "file_not_found" || ocode == "event_failed" ||
				strings.Contains(strings.ToLower(omsg), "no file") {
				s.respondError(id, "link_not_found", "markdown link target was not found", audit,
					map[string]any{"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
						"kind": kind, "no_mutation": true})
			} else {
				s.respondError(id, ocode, omsg, audit, map[string]any{
					"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
					"kind": kind, "no_mutation": true,
				})
			}
			return
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		fields := map[string]any{
			"ok": true, "action": "open-file",
			"view": s.snapView(&snap), "view_id": target.ID,
			"opened_view_id": target.ID,
		}
		for k, v := range baseFields {
			fields[k] = v
		}
		s.respond(id, fields, audit)
		s.publish(snap)
		return
	default:
		s.respondError(id, "link_unsupported", "markdown link scheme or target is unsupported", audit,
			map[string]any{"view_id": rec.ID, "link_index": linkIdx, "line": link.Line,
				"kind": kind, "no_mutation": true})
		return
	}
}

func isAlphaASCIIPath(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func (s *contextService) markdownRevertTarget(req *JsonVal) *serviceViewRec {
	if s == nil || s.vm == nil {
		return nil
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind == JSONString {
			rec = s.vm.byID[v.Str]
		}
	} else if s.vm.focus != "" {
		rec = s.vm.byID[s.vm.focus]
	}
	if rec != nil && rec.Kind == viewKindMarkdown && rec.Markdown != nil {
		return rec
	}
	return nil
}

func (s *contextService) handleMarkdownRevert(req *JsonVal, id any, audit *auditMeta, rec *serviceViewRec) {
	ok, status := s.reloadMarkdownRec(rec)
	if !ok {
		s.respondError(id, "event_failed", "cannot revert markdown: "+TruncBytes(status, 120), audit,
			map[string]any{"view_id": rec.ID, "op": "revert-buffer", "no_mutation": true})
		return
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	rend := s.markdownRendered(rec)
	fields := map[string]any{
		"ok": true, "view": s.snapView(&snap), "view_id": rec.ID,
		"path": rec.Markdown.SourcePath, "reverted": true, "reloaded": true,
		"changed": true, "discarded_modified": false, "modified": false,
		"modified_on_disk": false,
		"status":           rec.Markdown.Status, "reason": rec.Markdown.Reason,
		"line_count": len(rend.Lines),
		"truncated":  rend.Truncated || (rec.Markdown.Doc != nil && rec.Markdown.Doc.truncated),
		"echo":       "Reverted",
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}

// scanMarkdownWatch stats open on-disk markdown views and tracks whether the
// source differs from the rendered snapshot. It never reloads stale content
// silently: changed/deleted/recreated sources set additive modified_on_disk
// (and deterministic markdown disk_status/disk_reason) while the previously
// rendered content stays visible/authoritative; the flag clears only when an
// explicit reload/revert succeeds or the source stat matches the rendered
// snapshot baseline. It shares the bounded file-watch cadence, never reads
// unchanged files, leaves from-buffer previews alone, and logs/publishes only
// on state transitions.
func (s *contextService) scanMarkdownWatch() bool {
	if s == nil || s.vm == nil || !s.fileWatchEnabled() {
		return false
	}
	changedAny := false
	for _, rec := range s.vm.views {
		if rec == nil || rec.Kind != viewKindMarkdown || rec.Markdown == nil {
			continue
		}
		st := rec.Markdown
		if st.FromBuffer || st.SourcePath == "" {
			continue
		}
		p := st.SourcePath
		if !pathAttemptOK(p) {
			continue
		}
		root, rel, ok := resolveCoreFilePath(s.core, p)
		if !ok {
			continue
		}
		s.fileWatchPathStats++
		stt, err := statFilePath(root, rel)
		if err != nil {
			continue
		}
		if fileStatEqual(stt, st.Stat) {
			if st.ModifiedOnDisk {
				st.clearModifiedOnDisk()
				changedAny = true
				s.logMarkdownWatch("cleared", rec, "matched", "baseline_matched")
			}
			continue
		}
		status, reason := markdownDiskState(st, stt)
		if st.setModifiedOnDisk(status, reason) {
			changedAny = true
			s.logMarkdownWatch("modified", rec, status, reason)
		}
	}
	if changedAny {
		s.fileWatchPublishes++
		s.seq++
		audit := &auditMeta{Source: "file-watch", Actor: "watcher"}
		snap := s.makeSnapshot(audit)
		s.publish(snap)
	}
	return changedAny
}

// markdownDiskState classifies a source stat that differs from the rendered
// snapshot baseline deterministically (never reading source content):
// deleted when missing, recreated when the source appears after a missing
// baseline/observed deletion or its file identity (dev/ino) changed, otherwise
// changed (same file edited in place).
func markdownDiskState(st *markdownState, cur fileStat) (string, string) {
	if !cur.exists {
		return "deleted", "file_not_found"
	}
	if !st.Stat.exists || (st.ModifiedOnDisk && st.DiskStatus == "deleted") ||
		cur.dev != st.Stat.dev || cur.ino != st.Stat.ino {
		return "recreated", "source_recreated"
	}
	return "changed", "source_changed"
}

// logMarkdownWatch writes one bounded safe markdown_watch transition line:
// view id, escaped/truncated path attempt, and deterministic status/reason
// only; source content, secrets, and raw tokens are never logged.
func (s *contextService) logMarkdownWatch(event string, rec *serviceViewRec, status, reason string) {
	if rec == nil || rec.Markdown == nil {
		return
	}
	safe := TruncBytes(SanitizeAudit(rec.Markdown.SourcePath), 160)
	fmt.Fprintf(os.Stderr, "trich-slice: info markdown_watch event=%s view=%s path=%s status=%s reason=%s\n",
		event, rec.ID, safe, status, reason)
}

func (s *contextService) markdownStateForRestore(p string) *markdownState {
	st := &markdownState{
		SourcePath: p,
		Name:       markdownSourceName(p),
		Status:     "ok",
		Revision:   1,
	}
	data, root, rel, fst, status, reason, errCode, _ := s.readMarkdownSource(p)
	if errCode != "" {
		st.Root = root
		st.Rel = rel
		if errCode == "file_not_found" {
			st.setFallback("missing", "file_not_found", nil)
		} else {
			st.setFallback("error", reason, nil)
		}
		return st
	}
	st.Root = root
	st.Rel = rel
	st.Stat = fst
	st.Exists = status != "missing"
	if status == "ok" {
		st.setContentParse(string(data))
	} else {
		st.setFallback(status, reason, data)
	}
	return st
}

// markdownViewEntry returns a fresh markdown payload for a view at the given
// pane width; restore creation uses this to validate model construction.
func (st *markdownState) restoreValid() bool {
	if st == nil || st.SourcePath == "" || !utf8.ValidString(st.SourcePath) {
		return false
	}
	return true
}
