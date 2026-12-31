package logic

import (
	"fmt"
)

/* ------------------------------------------------------------------------- */
/* Editable shell/compile output buffers (todo 154 service slice)             */

// respondNotFileBuffer rejects file-save/revert/open-on-file operations aimed
// at a transient editable shell/compile output buffer. The view remains
// editable for text/motion/selection/undo; only file-backed save semantics are
// unavailable. No file, buffer, seq or event is mutated.
func (s *contextService) respondNotFileBuffer(id any, audit *auditMeta, rec *serviceViewRec, op string) {
	s.respondError(id, "not_file_buffer",
		fmt.Sprintf("view %s (%s) is a transient editable output buffer; %s does not write files", rec.ID, rec.Kind, op),
		audit, map[string]any{
			"view_id":     rec.ID,
			"kind":        rec.Kind,
			"op":          op,
			"editable":    true,
			"file":        false,
			"no_mutation": true,
			"not_a_file":  true,
			"transient":   true,
		})
}

// outputEditSnapshot captures the editable buffer state needed to roll back a
// failed output apply event atomically.
type outputEditSnapshot struct {
	text            string
	point           int
	hasMark         bool
	mark            int
	markActive      bool
	modified        bool
	overwrite       bool
	streamSuffixLen int
	undo            []UndoEntry
	redo            []UndoEntry
}

func snapshotOutputBuffer(b *Buffer) outputEditSnapshot {
	snap := outputEditSnapshot{
		point: b.Point, hasMark: b.HasMark, mark: b.Mark,
		markActive: b.MarkActive, modified: b.Modified,
		overwrite: b.Overwrite,
		text:      b.text(), streamSuffixLen: b.StreamSuffixLen,
	}
	snap.undo = append([]UndoEntry(nil), b.Undo...)
	snap.redo = append([]UndoEntry(nil), b.Redo...)
	return snap
}

func restoreOutputBuffer(b *Buffer, snap outputEditSnapshot) {
	if b == nil {
		return
	}
	if b.text() != snap.text {
		b.setText(snap.text)
	}
	b.Point = snap.point
	b.HasMark = snap.hasMark
	b.Mark = snap.mark
	b.MarkActive = snap.markActive
	b.Modified = false
	b.Overwrite = snap.overwrite
	b.Transient = true
	b.StreamSuffixLen = snap.streamSuffixLen
	b.Undo = snap.undo
	b.Redo = snap.redo
	b.invalidatePointCache()
}

// outputEventUndoRedo reports whether an apply event drives core undo/redo.
func outputEventUndoRedo(ev SliceEvent) bool {
	if ev.Type == SLICE_EVENT_COMMAND {
		return ev.S1 == "undo" || ev.S1 == "redo"
	}
	if ev.Type != SLICE_EVENT_KEY {
		return false
	}
	switch ev.S1 {
	case "C-/", "C-z", "C-x u", "C-x C-r", "C-x r":
		return true
	}
	return false
}

// isOutputFileOnlyApplyEvent reports apply events that bind or write a file
// and therefore cannot target an output buffer (save/launch-open/prompt-open).
func outputApplyFileCommand(cmd string) bool {
	switch cmd {
	case "save", "open", "prompt-open":
		return true
	}
	return false
}

// outputApplyUndoLike reports commands/keys that drive core undo/redo so
// streamed output appended after a user edit can be preserved.
func (s *contextService) handleOutputApply(req *JsonVal, id any, audit *auditMeta, ev SliceEvent, rec *serviceViewRec) {
	if rec == nil || rec.Output == nil {
		s.respondError(id, "view_not_found", "output view has no editable state", audit,
			map[string]any{"no_mutation": true})
		return
	}
	if !s.precondition(req, id, audit) {
		return
	}
	out := rec.Output
	if ev.Type == SLICE_EVENT_OPEN || ev.Type == SLICE_EVENT_SAVE {
		s.respondNotFileBuffer(id, audit, rec, "apply")
		return
	}
	if ev.Type == SLICE_EVENT_COMMAND && outputApplyFileCommand(ev.S1) {
		s.respondNotFileBuffer(id, audit, rec, "apply "+ev.S1)
		return
	}
	if ev.Type == SLICE_EVENT_KEY && (ev.S1 == "C-x C-f" || ev.S1 == "C-x C-s") {
		s.respondNotFileBuffer(id, audit, rec, "apply key "+ev.S1)
		return
	}
	if ev.Type != SLICE_EVENT_KEY && ev.Type != SLICE_EVENT_TYPE &&
		ev.Type != SLICE_EVENT_COMMAND {
		s.respondError(id, "invalid_request",
			"apply on an output buffer supports key/type/command editing events only",
			audit, map[string]any{
				"view_id": rec.ID, "kind": rec.Kind, "editable": true,
				"no_mutation": true,
			})
		return
	}
	if out.Interactive && !out.Running &&
		(ev.Type == SLICE_EVENT_TYPE ||
			(ev.Type == SLICE_EVENT_KEY && len(ev.S1) == 1 &&
				ev.S1[0] >= 32 && ev.S1[0] < 127)) {
		s.respondError(id, "event_failed", "Process has exited", audit,
			map[string]any{"view_id": rec.ID, "kind": rec.Kind, "op": "apply",
				"editable": true, "no_mutation": true})
		return
	}
	b := out.syncBufFromLines()
	if b == nil {
		s.respondError(id, "event_failed", "output buffer has no editable state", audit,
			map[string]any{"no_mutation": true})
		return
	}
	snap := snapshotOutputBuffer(b)
	oldText := b.text()
	liveSuffix := out.streamSuffix
	undoRedo := outputEventUndoRedo(ev)
	if undoRedo {
		// Snapshots pushed while navigating history record the live stream
		// suffix length so a redo/undo can replace that suffix with the latest
		// streamed bytes instead of duplicating it.
		b.StreamSuffixLen = len(liveSuffix)
	} else {
		// A user text edit snapshots the full pre-edit text (including any
		// streamed suffix) as logical text; only later stream bytes are suffix.
		b.StreamSuffixLen = 0
	}

	// Bind the transient buffer as the core's current buffer for this single
	// serialized event so every editable key/command/undo/selection op shares
	// the canonical editor core. Real core buffers/current/ids are restored
	// immediately; output text is never a file-backed buffer.
	core := s.core
	oldBuffers := core.Buffers
	oldCurrent := core.Current
	oldNextID := core.NextID
	core.Buffers = []*Buffer{b}
	core.Current = 0
	var res SliceResult
	ok := sliceApply(core, ev, &res)
	core.Buffers = oldBuffers
	core.Current = oldCurrent
	core.NextID = oldNextID

	if !ok {
		restoreOutputBuffer(b, snap)
		msg := res.Error
		if msg == "" {
			msg = "event failed"
		}
		if res.ErrorCode == "not_file_buffer" {
			s.respondNotFileBuffer(id, audit, rec, "apply")
			return
		}
		code := "event_failed"
		if res.ErrorCode != "" {
			code = res.ErrorCode
		}
		s.respondError(id, code, msg, audit, map[string]any{
			"view_id": rec.ID, "kind": rec.Kind, "op": "apply",
			"editable": true, "no_mutation": true,
		})
		return
	}

	// Undo/redo restores a snapshot captured with some prefix of the live
	// stream suffix already appended (redo snapshots capture it; undo
	// snapshots at edit time carry none). Strip that captured suffix and
	// re-append the current live suffix so streamed output is preserved
	// exactly once across undo/redo.
	if res.Command == "undo" || res.Command == "redo" {
		if n := b.StreamSuffixLen; n > 0 && n <= len(b.text()) {
			b.setText(b.text()[:len(b.text())-n])
		}
		if liveSuffix != "" {
			appendBufferTextRaw(b, liveSuffix)
		}
		b.StreamSuffixLen = len(liveSuffix)
	}
	if len(b.text()) > shellMaxBufferBytes {
		restoreOutputBuffer(b, snap)
		s.respondError(id, "event_failed",
			fmt.Sprintf("output buffer size limit exceeded (max %d bytes)", shellMaxBufferBytes),
			audit, map[string]any{
				"view_id": rec.ID, "kind": rec.Kind, "op": "apply",
				"editable": true, "no_mutation": true,
				"limit": shellMaxBufferBytes,
			})
		return
	}

	changedText := b.text() != oldText
	wasParsed := out.diagParsed
	b.Modified = false
	b.Transient = true
	out.buf = b
	out.commitEditableText(changedText)
	// Undo/redo above preserve the live stream suffix; a real user text edit
	// integrates the old suffix into logical text and commit cleared it.
	if res.Command == "undo" || res.Command == "redo" {
		out.streamSuffix = liveSuffix
	}
	b.StreamSuffixLen = len(out.streamSuffix)
	if changedText {
		out.resetDiagnostics()
		if wasParsed {
			out.ensureDiagnostics(s.shellRoot(), s.authToken)
		}
	}

	s.seq++
	snapShot := s.makeSnapshot(audit)
	fields := map[string]any{
		"ok":      true,
		"view":    s.snapView(&snapShot),
		"view_id": rec.ID,
	}
	if res.ClipboardAction != "" {
		fields["clipboard"] = map[string]any{
			"action": res.ClipboardAction,
			"text":   res.Clipboard,
			"bytes":  len(res.Clipboard),
		}
	}
	s.respond(id, fields, audit)
	s.publish(snapShot)
}
