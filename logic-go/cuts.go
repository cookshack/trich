package logic

/* Cut-list (Cuts buffer) service support.
 *
 * The kill ring remains the single authoritative store in SliceCore. These
 * ops only expose a bounded, newest-first view for the host Cuts overlay and
 * insert a selected ring entry at point without adding it back to the ring.
 * Cut contents are never logged, audited, or persisted in state/frame/restore.
 */

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// cutsPreviewBytes caps the text preview returned for each list row. The
	// full entry remains in the kill ring and insert-cut uses the index to
	// insert the complete entry.
	cutsPreviewBytes = 2048
)

func previewCutText(text string, max int) (string, bool) {
	if max <= 0 || len(text) <= max {
		return text, false
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		piece := text[i : i+size]
		if r == utf8.RuneError && size == 1 {
			piece = string(utf8.RuneError)
		}
		if b.Len()+len(piece) > max {
			break
		}
		b.WriteString(piece)
		i += size
	}
	return b.String(), true
}

// handleCutsOp lists the shared kill ring newest-first with bounded previews.
// It is non-mutating and never bumps seq or publishes.
func (s *contextService) handleCutsOp(req *JsonVal, id any, audit *auditMeta) {
	ring := s.core.KillRing
	entries := make([]map[string]any, 0, len(ring))
	for i, text := range ring {
		preview, truncated := previewCutText(text, cutsPreviewBytes)
		entries = append(entries, map[string]any{
			"index":     i,
			"text":      preview,
			"bytes":     len(text),
			"truncated": truncated,
		})
	}
	s.respond(id, map[string]any{
		"ok":              true,
		"cuts":            entries,
		"cut_count":       len(ring),
		"total_bytes":     s.core.KillRingBytes,
		"max_entries":     sliceKillRingMaxEntries,
		"max_entry_bytes": sliceKillRingMaxEntryBytes,
		"max_bytes":       sliceKillRingMaxBytes,
		"preview_bytes":   cutsPreviewBytes,
	}, audit)
}

// handleInsertCutOp inserts kill-ring entry index at point in the focused
// editable buffer. It does not add to, reorder, or otherwise mutate the ring.
func (s *contextService) handleInsertCutOp(req *JsonVal, id any, audit *auditMeta) {
	idxVal := jsonGet(req, "index")
	if idxVal == nil || idxVal.Kind == JSONNull {
		s.respondError(id, "invalid_request", "insert-cut needs an integer index", audit,
			map[string]any{"op": "insert-cut", "no_mutation": true})
		return
	}
	idx, ok := jsonIntStrict(idxVal)
	if !ok || idx < 0 {
		s.respondError(id, "invalid_request", "insert-cut index must be a non-negative integer", audit,
			map[string]any{"op": "insert-cut", "no_mutation": true})
		return
	}
	if !s.precondition(req, id, audit) {
		return
	}
	if s.vm != nil && s.vm.focus != "" {
		if rec := s.vm.byID[s.vm.focus]; rec != nil && rec.Kind != viewKindEditable {
			s.respondReadOnlyView(id, audit, rec, "insert-cut")
			return
		}
	}
	if len(s.core.KillRing) == 0 || idx >= len(s.core.KillRing) {
		s.respondError(id, "cut_not_found",
			fmt.Sprintf("no cut at index %d", idx), audit,
			map[string]any{"op": "insert-cut", "index": idx, "no_mutation": true,
				"cut_count": len(s.core.KillRing)})
		return
	}
	text := s.core.KillRing[idx]
	ev := SliceEvent{Type: SLICE_EVENT_COMMAND, S1: "insert", HasS1: true,
		Args: []string{text}}
	s.applyMutation(req, id, audit, ev)
}
