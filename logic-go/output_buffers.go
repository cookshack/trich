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
	text       string
	point      int
	hasMark    bool
	mark       int
	markActive bool
	modified   bool
	undo       []UndoEntry
	redo       []UndoEntry
}

func snapshotOutputBuffer(b *Buffer) outputEditSnapshot {
	snap := outputEditSnapshot{
		point: b.Point, hasMark: b.HasMark, mark: b.Mark,
		markActive: b.MarkActive, modified: b.Modified,
		text: b.Text,
	}
	snap.undo = append([]UndoEntry(nil), b.Undo...)
	snap.redo = append([]UndoEntry(nil), b.Redo...)
	return snap
}

func restoreOutputBuffer(b *Buffer, snap outputEditSnapshot) {
	if b == nil {
		return
	}
	if b.Text != snap.text {
		b.setText(snap.text)
	}
	b.Point = snap.point
	b.HasMark = snap.hasMark
	b.Mark = snap.mark
	b.MarkActive = snap.markActive
	b.Modified = false
	b.Transient = true
	b.Undo = snap.undo
	b.Redo = snap.redo
	b.invalidatePointCache()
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
	b := out.syncBufFromLines()
	if b == nil {
		s.respondError(id, "event_failed", "output buffer has no editable state", audit,
			map[string]any{"no_mutation": true})
		return
	}
	snap := snapshotOutputBuffer(b)
	oldText := b.Text
	oldSuffix := out.streamSuffix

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

	// Undo/redo restores a pre-edit snapshot; keep stream output appended
	// after that edit by re-attaching the bounded stream suffix.
	if (res.Command == "undo" || res.Command == "redo") &&
		b.Text != oldText && oldSuffix != "" {
		appendBufferTextRaw(b, oldSuffix)
	}
	if len(b.Text) > shellMaxBufferBytes {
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

	changedText := b.Text != oldText
	wasParsed := out.diagParsed
	b.Modified = false
	b.Transient = true
	out.buf = b
	out.commitEditableText(changedText)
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
