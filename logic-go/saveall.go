package logic

import (
	"errors"
	"fmt"
	"strings"
)

// saveAllMaxResultItems bounds each save-all detail array (saved_names,
// saved_views, saved_items, failures) independently of the open-buffer count.
// Every dirty buffer is still attempted and total/saved/failed remain
// complete; when any detail array is clipped, save_all.truncated is true.
const saveAllMaxResultItems = 1024

// saveAllItem describes one dirty file-backed editable buffer handled by
// save-all. Names/paths/views are bounded identifier metadata only (never
// buffer text or credentials).
type saveAllItem struct {
	Name              string `json:"name"`
	Path              string `json:"path,omitempty"`
	View              string `json:"view,omitempty"`
	Code              string `json:"code,omitempty"`
	Error             string `json:"error,omitempty"`
	OverwriteRequired bool   `json:"overwrite_required,omitempty"`
	ModifiedOnDisk    bool   `json:"modified_on_disk,omitempty"`
}

type saveAllResult struct {
	Total      int           `json:"total"`
	Saved      int           `json:"saved"`
	Failed     int           `json:"failed"`
	Truncated  bool          `json:"truncated,omitempty"`
	SavedNames []string      `json:"saved_names"`
	SavedViews []string      `json:"saved_views"`
	SavedItems []saveAllItem `json:"saved_items"`
	Failures   []saveAllItem `json:"failures"`
}

// saveAllBufferFileBacked reports whether b is a file-backed editable buffer
// target. Scratch/non-file buffers (names beginning with '*') are excluded.
func saveAllBufferFileBacked(b *Buffer) bool {
	if b == nil || b.Name == "" {
		return false
	}
	return strings.HasPrefix(b.Name, "*") == false
}

func (s *contextService) saveAllViewID(bufferID int) string {
	if s == nil || s.vm == nil {
		return ""
	}
	for _, rec := range s.vm.views {
		if rec != nil && rec.Kind == viewKindEditable && rec.BufferID == bufferID {
			return rec.ID
		}
	}
	return ""
}

// saveAllConflict checks card 019's disk-stat baseline guard for one buffer
// without relying on the focused buffer. Returns (conflict, code, message).
func (s *contextService) saveAllConflict(b *Buffer, target string, overwrite bool) (bool, string, string) {
	if s == nil || s.core == nil || b == nil || target == "" {
		return false, "", ""
	}
	base := s.fileBaselines[b.ID]
	if base == nil {
		return false, "", ""
	}
	root, rel, ok := resolveCoreFilePath(s.core, target)
	if ok == false || root != base.root || rel != base.rel {
		return false, "", ""
	}
	st, err := statFilePath(root, rel)
	if err != nil {
		return false, "", ""
	}
	if fileStatEqual(st, base.stat) {
		return false, "", ""
	}
	if st.exists == false && base.stat.exists {
		// External deletion: Electron cmdSave safely recreates a new file.
		return false, "", ""
	}
	if overwrite {
		return false, "", ""
	}
	return true, "file_changed_on_disk",
		"save target changed on disk: " + TruncBytes(rel, 120)
}

func (s *contextService) saveAllOne(b *Buffer, overwrite bool) saveAllItem {
	viewID := s.saveAllViewID(b.ID)
	name := TruncBytes(b.Name, 200)
	item := saveAllItem{Name: name, Path: name, View: viewID}
	target := b.Name
	if pathAttemptOK(target) == false {
		item.Code = "invalid_request"
		item.Error = "invalid save path"
		return item
	}
	root, rel, confineOK := resolveCoreFilePath(s.core, target)
	if confineOK == false {
		item.Code = "event_failed"
		item.Error = "invalid save path"
		return item
	}
	if conflict, code, msg := s.saveAllConflict(b, target, overwrite); conflict {
		item.Code = code
		item.Error = TruncBytes(msg, 160)
		item.OverwriteRequired = true
		item.ModifiedOnDisk = true
		return item
	}
	_, _, err := writeSaveFileAtomic(root, rel, b.Text)
	if err != nil {
		switch {
		case errors.Is(err, errSaveBinary):
			item.Code = "binary_file"
			item.Error = "save target is a binary file"
		case errors.Is(err, errSaveEscapes):
			item.Code = "event_failed"
			item.Error = "invalid save path"
		case errors.Is(err, errSaveSymlinkSwap):
			item.Code = "event_failed"
			item.Error = "cannot write: save target changed to a symlink"
		case errors.Is(err, errSaveNotRegular):
			item.Code = "event_failed"
			item.Error = "cannot write: save target is not a regular file"
		default:
			item.Code = "event_failed"
			item.Error = TruncBytes("cannot write: "+StrerrorLike(err), 160)
		}
		return item
	}
	b.Modified = false
	s.refreshFileBaseline(b)
	item.ModifiedOnDisk = false
	return item
}

// handleSaveAll saves every modified file-backed editable buffer (including
// hidden/buried buffers and buffers kept alive after closing a tab) through
// the normal confined atomic save writer. Every failure is reported and leaves
// that buffer dirty. Zero dirty buffers is a no-op with no seq bump. When at
// least one buffer was saved, one seq bump/update snapshot is published.
func (s *contextService) handleSaveAll(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	if s.core == nil || s.vm == nil {
		s.respondError(id, "event_failed", "save-all needs an open buffer", audit, nil)
		return
	}
	overwrite, ovCode, ovMsg := parseOverwriteOption(req)
	if ovCode != "" {
		s.respondError(id, ovCode, ovMsg, audit, nil)
		return
	}
	result := saveAllResult{
		SavedNames: []string{},
		SavedViews: []string{},
		SavedItems: []saveAllItem{},
		Failures:   []saveAllItem{},
	}
	var savedBufs []*Buffer
	seen := make(map[int]bool)
	for _, b := range s.core.Buffers {
		if b == nil || seen[b.ID] {
			continue
		}
		seen[b.ID] = true
		if b.Modified == false || saveAllBufferFileBacked(b) == false {
			continue
		}
		result.Total++
		item := s.saveAllOne(b, overwrite)
		if item.Code != "" {
			result.Failed++
			if len(result.Failures) < saveAllMaxResultItems {
				result.Failures = append(result.Failures, item)
			} else {
				result.Truncated = true
			}
			continue
		}
		result.Saved++
		savedBufs = append(savedBufs, b)
		if len(result.SavedNames) < saveAllMaxResultItems {
			result.SavedNames = append(result.SavedNames, item.Name)
		} else {
			result.Truncated = true
		}
		if item.View != "" {
			if len(result.SavedViews) < saveAllMaxResultItems {
				result.SavedViews = append(result.SavedViews, item.View)
			} else {
				result.Truncated = true
			}
		}
		if len(result.SavedItems) < saveAllMaxResultItems {
			result.SavedItems = append(result.SavedItems, item)
		} else {
			result.Truncated = true
		}
	}
	if result.Total == 0 {
		fields := map[string]any{
			"ok":       true,
			"noop":     true,
			"total":    0,
			"saved":    0,
			"failed":   0,
			"save_all": result,
		}
		s.respond(id, fields, audit)
		return
	}
	fields := map[string]any{
		"ok":       result.Failed == 0,
		"total":    result.Total,
		"saved":    result.Saved,
		"failed":   result.Failed,
		"save_all": result,
	}
	if result.Failed > 0 {
		names := make([]string, 0, len(result.Failures))
		for _, f := range result.Failures {
			if len(names) >= 4 {
				break
			}
			names = append(names, f.Name)
		}
		msg := fmt.Sprintf("%d/%d saves failed: %s", result.Failed, result.Total,
			strings.Join(names, ", "))
		fields["code"] = "save_all_failed"
		fields["error"] = TruncBytes(msg, 255)
	}
	if result.Saved > 0 {
		if s.vm != nil {
			savedIDs := make(map[int]bool, len(savedBufs))
			for _, b := range savedBufs {
				savedIDs[b.ID] = true
			}
			for _, rec := range s.vm.views {
				if rec == nil || rec.Kind != viewKindEditable {
					continue
				}
				if savedIDs[rec.BufferID] {
					rec.dirtyFrom = -1
				}
			}
			s.vm.syncEditableViews(s.core, false)
		}
		if result.Failed == 0 {
			if result.Total == 1 {
				s.core.Echo = "Saved"
			} else {
				s.core.Echo = fmt.Sprintf("Saved all %d files", result.Total)
			}
		} else {
			s.core.Echo = TruncBytes(fmt.Sprintf("Saved %d/%d files", result.Saved, result.Total), 255)
		}
		s.seq++
		snap := s.makeSnapshot(audit)
		fields["view"] = s.snapView(&snap)
		fields["echo"] = s.core.Echo
		s.respond(id, fields, audit)
		s.publish(snap)
		return
	}
	// Every save failed: no file/buffer/seq/state mutation; report failure.
	if fields["code"] == nil {
		fields["code"] = "save_all_failed"
		fields["error"] = "saves failed"
	}
	s.respond(id, fields, audit)
}
