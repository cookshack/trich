package logic

import (
	"strings"
	"unicode/utf8"
)

/* ------------------------------------------------------------------------- */
/* Bred search-lines / search-buffers support (in-memory open buffer search)  */

const (
	bufferSearchMaxLineBytes = 4096
)

func bufferSearchPreview(line string) (string, bool) {
	if len(line) <= bufferSearchMaxLineBytes {
		return line, false
	}
	cut := bufferSearchMaxLineBytes - 3
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return line[:cut] + "...", true
}

func (m *workspaceSearchMatcher) findPos(line string) int {
	return m.find(line)
}

func (s *contextService) runBufferSearch(scope, mode string, matcher *workspaceSearchMatcher,
	caseSensitive bool, limit, timeoutMs int, req *JsonVal) (workspaceSearchResult, string, string) {
	res := workspaceSearchResult{
		Path:              scope,
		Mode:              mode,
		Scope:             scope,
		CaseSensitive:     caseSensitive,
		Limit:             limit,
		Matches:           make([]workspaceSearchMatch, 0),
		Status:            "complete",
		TimeoutMs:         timeoutMs,
		MaxFileBytes:      workspaceSearchMaxFileBytes,
		MaxMatchesPerFile: workspaceSearchMaxMatchesPerFile,
	}
	addMatch := func(name, path string, bufferID int, viewID string, row int, offset int, line string, pos int) bool {
		if len(res.Matches) >= limit {
			res.Truncated = true
			return false
		}
		text, truncated := bufferSearchPreview(line)
		res.Matches = append(res.Matches, workspaceSearchMatch{
			Path:          path,
			Line:          row + 1,
			Col:           pos + 1,
			Text:          text,
			LineTruncated: truncated,
			Name:          name,
			BufferID:      bufferID,
			ViewID:        viewID,
			Row:           row,
			Offset:        offset,
		})
		return true
	}
	if scope == "buffers" {
		if s.core == nil || s.vm == nil {
			return res, "event_failed", "search buffers is unavailable"
		}
		for _, b := range s.core.Buffers {
			if b == nil {
				continue
			}
			viewID := ""
			if rec := s.vm.byBufferID[b.ID]; rec != nil {
				viewID = rec.ID
			}
			lineCount := b.lineCount()
			starts := b.ensureLineStarts()
			res.FilesScanned++
			for i := 0; i < lineCount; i++ {
				line := b.lineSlice(i)
				line = strings.TrimSuffix(line, "\r")
				pos := matcher.find(line)
				if pos < 0 {
					continue
				}
				if !addMatch(b.Name, b.Name, b.ID, viewID, i, starts[i], line, pos) {
					res.MatchCount = len(res.Matches)
					return res, "", ""
				}
			}
		}
		res.MatchCount = len(res.Matches)
		return res, "", ""
	}
	// scope == "lines": target focused/explicit view. Default editable/output
	// text buffers are jumpable; read-only structured views can still be
	// scanned and focused, with row/line recorded for navigation.
	if s.vm == nil {
		return res, "event_failed", "search lines is unavailable"
	}
	rec, code, msg := s.resolveRangeTarget(req, "search-lines")
	if rec == nil {
		return res, code, msg
	}
	var lineCount int
	var getLine func(int) string
	var offsets []int
	bufferID := 0
	name := rec.Title
	path := rec.Title
	switch rec.Kind {
	case viewKindEditable:
		var b *Buffer
		for _, buf := range s.core.Buffers {
			if buf.ID == rec.BufferID {
				b = buf
				break
			}
		}
		if b == nil {
			return res, "view_not_found", "editable view has no buffer: " + rec.ID
		}
		bufferID = b.ID
		name = b.Name
		path = b.Name
		lineCount = b.lineCount()
		offsets = b.ensureLineStarts()
		getLine = func(i int) string { return b.lineSlice(i) }
	case viewKindOutput:
		if rec.Output == nil {
			return res, "event_failed", "output view has no state: " + rec.ID
		}
		lineCount = rec.Output.lineCount()
		if rec.Output.buf != nil {
			offsets = rec.Output.buf.ensureLineStarts()
			bufferID = rec.Output.buf.ID
		}
		getLine = func(i int) string { return rec.Output.lineAt(i) }
	case viewKindExternal:
		if rec.External == nil {
			return res, "view_not_found", "external view has no state: " + rec.ID
		}
		s.syncExternalWrapWidthsForRec(rec)
		rec.External.ensureRender(false)
		lineCount = rec.External.cachedRowCount()
		getLine = func(i int) string { return rec.External.lineAtPrepared(i) }
	case viewKindListing:
		if rec.Dir == nil {
			return res, "event_failed", "listing view has no state: " + rec.ID
		}
		lineCount = dirRowCount(rec.Dir)
		if lineCount < 1 {
			lineCount = 1
		}
		getLine = func(i int) string {
			if row, ok := dirBuildRowAt(rec.Dir, i); ok {
				return row.Text
			}
			return ""
		}
	case viewKindMarkdown:
		if rec.Markdown == nil {
			return res, "event_failed", "markdown view has no state: " + rec.ID
		}
		rend := rec.Markdown.renderedFor(s.markdownPaneCols(rec))
		lineCount = len(rend.Lines)
		if lineCount < 1 {
			lineCount = 1
		}
		getLine = func(i int) string {
			if i >= 0 && i < len(rend.Lines) {
				return rend.Lines[i]
			}
			return ""
		}
	case viewKindCompare:
		if rec.Compare == nil {
			return res, "event_failed", "compare view has no state: " + rec.ID
		}
		lineCount = len(rec.Compare.Lines)
		if lineCount < 1 {
			lineCount = 1
		}
		getLine = func(i int) string {
			if i >= 0 && i < len(rec.Compare.Lines) {
				return rec.Compare.Lines[i]
			}
			return ""
		}
	default:
		return res, "read_only_view", "search lines target is not searchable as text"
	}
	if lineCount < 1 {
		lineCount = 1
	}
	res.FilesScanned = 1
	for i := 0; i < lineCount; i++ {
		line := strings.TrimSuffix(getLine(i), "\r")
		pos := matcher.find(line)
		if pos < 0 {
			continue
		}
		off := 0
		if i >= 0 && i < len(offsets) {
			off = offsets[i]
		}
		if !addMatch(name, path, bufferID, rec.ID, i, off, line, pos) {
			break
		}
	}
	res.MatchCount = len(res.Matches)
	return res, "", ""
}

func (s *contextService) handleSearchOpen(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if s.vm == nil || s.core == nil {
		s.respondError(id, "event_failed", "search-open unavailable", audit, nil)
		return
	}
	var rec *serviceViewRec
	if v := jsonGet(req, "view"); v != nil && v.Kind != JSONNull {
		if v.Kind != JSONString {
			s.respondError(id, "invalid_request", "search-open view must be a string", audit, nil)
			return
		}
		rec = s.vm.byID[v.Str]
		if rec == nil {
			s.respondError(id, "view_not_found", "unknown view: "+TruncBytes(v.Str, 80), audit, nil)
			return
		}
	} else if v := jsonGet(req, "buffer_id"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			s.respondError(id, "invalid_request", "buffer_id must be a positive integer", audit, nil)
			return
		}
		rec = s.vm.byBufferID[int(n)]
		if rec == nil {
			s.respondError(id, "view_not_found", "no editable view for buffer", audit, nil)
			return
		}
	} else {
		s.respondError(id, "invalid_request", "search-open needs view or buffer_id", audit, nil)
		return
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
	offset := -1
	if v := jsonGet(req, "offset"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 0 {
			s.respondError(id, "invalid_request", "offset must be a non-negative integer", audit, nil)
			return
		}
		offset = int(n)
	}
	line1 := 1
	if v := jsonGet(req, "line"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			s.respondError(id, "invalid_request", "line must be a positive integer", audit, nil)
			return
		}
		line1 = int(n)
	}
	col1 := 1
	if v := jsonGet(req, "col"); v != nil && v.Kind != JSONNull {
		n, ok := jsonIntStrict(v)
		if !ok || n < 1 {
			s.respondError(id, "invalid_request", "col must be a positive integer", audit, nil)
			return
		}
		col1 = int(n)
	}
	// Show the target view (split or current/same-pane activation).
	if openIn == "split" {
		p := s.vm.activePaneState()
		if p == nil {
			s.respondError(id, "event_failed", "no active pane", audit, nil)
			return
		}
		pane, ok := s.vm.splitPane(p.ID, orientation, rec.ID, s.core)
		if !ok || pane == nil {
			s.respondError(id, "event_failed", "cannot split pane", audit, nil)
			return
		}
	} else {
		if p := s.vm.installViewInActivePane(s.core, rec.ID, true); p == nil {
			s.respondError(id, "event_failed", "cannot show view: "+rec.ID, audit, nil)
			return
		}
	}
	lineOut, colOut := line1, col1
	switch rec.Kind {
	case viewKindEditable:
		var b *Buffer
		for _, buf := range s.core.Buffers {
			if buf.ID == rec.BufferID {
				b = buf
				break
			}
		}
		if b != nil {
			target := offset
			if target < 0 {
				target = lineColToOffset(b.text(), line1, col1)
			}
			if target < 0 {
				target = 0
			}
			if target > len(b.text()) {
				target = len(b.text())
			}
			b.Point = target
			lineOut, colOut = pointLineCol(b.text(), target)
		}
	case viewKindOutput:
		if rec.Output != nil {
			if b := rec.Output.buf; b != nil {
				target := offset
				if target < 0 {
					target = lineColToOffset(b.text(), line1, col1)
				}
				if target < 0 {
					target = 0
				}
				if target > len(b.text()) {
					target = len(b.text())
				}
				b.Point = target
				lineOut, colOut = pointLineCol(b.text(), target)
			}
		}
	default:
		if p := s.vm.paneShowingView(rec.ID); p != nil {
			if line1-1 > 0 {
				p.ScrollY = line1 - 1
			}
		}
	}
	if p := s.vm.paneShowingView(rec.ID); p != nil {
		if col := colOut; col > 0 {
			_ = col
		}
		if lineOut > 0 {
			// Keep the target line visible in the pane viewport.
			rows := s.core.Rows - 1
			if rows < 1 {
				rows = 1
			}
			if p.View == rec.ID && (rec.Kind == viewKindEditable || rec.Kind == viewKindOutput) {
				if lineOut-1 < p.ScrollY {
					p.ScrollY = lineOut - 1
				} else if lineOut-1 >= p.ScrollY+rows {
					p.ScrollY = lineOut - rows
				}
				if p.ScrollY < 0 {
					p.ScrollY = 0
				}
			}
		}
	}
	s.seq++
	snap := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok":      true,
		"view":    s.snapView(&snap),
		"view_id": rec.ID,
		"focus":   s.vm.focus,
		"line":    lineOut,
		"col":     colOut,
	}
	s.respond(id, fields, audit)
	s.publish(snap)
}
