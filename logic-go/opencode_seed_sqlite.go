//go:build cgo

package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

var errOpenCodeSeedStop = errors.New("seed budget reached")

func (s *contextService) openCodeSeedPlanForView(ext *externalViewState) (openCodeSeedPlan, bool) {
	if s == nil || ext == nil || ext.SessionID == "" {
		return openCodeSeedPlan{}, false
	}
	workRoot := s.openCodeSeedWorkRoot(ext)
	candidates := s.openCodeSeedCandidates(ext)
	if len(candidates) == 0 {
		return openCodeSeedPlan{}, false
	}
	limits := defaultOpenCodeSeedLimits(time.Now())
	for _, cand := range candidates {
		if !limits.Deadline.IsZero() && time.Now().After(limits.Deadline) {
			break
		}
		msgs, found, err := readOpenCodeSeedMessages(cand.Path, ext.SessionID, workRoot, limits)
		if err != nil {
			// Malformed/unsafe store: fall back to current HTTP-only restore.
			return openCodeSeedPlan{}, false
		}
		if !found {
			continue
		}
		if len(msgs) == 0 {
			return openCodeSeedPlan{}, false
		}
		plan := synthesizeOpenCodeSeedEvents(ext.SessionID, msgs)
		if len(plan.Events) == 0 {
			return openCodeSeedPlan{}, false
		}
		return plan, true
	}
	return openCodeSeedPlan{}, false
}

func (s *contextService) openCodeSeedWorkRoot(ext *externalViewState) string {
	if ext == nil {
		return ""
	}
	if ext.BufferID != "" {
		if ce := s.containerEntry(ext.BufferID); ce != nil && ce.WorkAbs != "" {
			return CleanDirPath(ce.WorkAbs)
		}
		if strings.TrimSpace(ext.bufferWork) != "" {
			if s.core != nil && s.core.WorkRoot != "" {
				return CleanDirPath(resolveWorkPath(s.core.WorkRoot, ext.bufferWork))
			}
			if filepath.IsAbs(ext.bufferWork) {
				return CleanDirPath(ext.bufferWork)
			}
		}
	}
	if s.core != nil && s.core.WorkRoot != "" {
		return CleanDirPath(s.core.WorkRoot)
	}
	return ""
}

func (s *contextService) openCodeSeedCandidates(ext *externalViewState) []storeCandidate {
	all := s.opencodeStoreCandidates()
	if len(all) == 0 {
		return nil
	}
	if ext == nil || ext.BufferID == "" {
		out := make([]storeCandidate, 0, len(all))
		for _, c := range all {
			if c.BufferID == "" {
				out = append(out, c)
			}
		}
		return out
	}
	ordered := make([]storeCandidate, 0, len(all))
	seen := map[string]bool{}
	add := func(c storeCandidate) {
		if c.Path == "" || seen[c.Path] {
			return
		}
		seen[c.Path] = true
		ordered = append(ordered, c)
	}
	// Prefer the per-buffer store, then fall back to the default local store.
	for _, c := range all {
		if c.BufferID == ext.BufferID {
			add(c)
		}
	}
	for _, c := range all {
		if c.BufferID == "" {
			add(c)
		}
	}
	return ordered
}

func opencodeSeedCellInt(c sqliteCell) int64 {
	switch c.Kind {
	case sqliteCellInt:
		return c.Int
	case sqliteCellFloat:
		return int64(c.Float)
	default:
		return storeIntColumnString(c.Text)
	}
}

func opencodeSeedHasColumns(cols map[string]bool, names ...string) bool {
	for _, name := range names {
		if !cols[name] {
			return false
		}
	}
	return true
}

func opencodeSeedExpired(limits opencodeSeedLimits) bool {
	return !limits.Deadline.IsZero() && time.Now().After(limits.Deadline)
}

// readOpenCodeSeedMessages reads the bounded recent tail of one session from
// an opencode v2 SQLite store through a read-only SQLite handle. Messages are
// read newest-first and included only while within row/byte/time caps so the
// result is always a contiguous recent suffix (except on malformed data, which
// aborts the whole seed).
func readOpenCodeSeedMessages(path, sessionID, workRoot string, limits opencodeSeedLimits) ([]opencodeSeedMessage, bool, error) {
	if path == "" || sessionID == "" {
		return nil, false, nil
	}
	maxMessages := limits.MaxMessages
	if maxMessages <= 0 {
		maxMessages = opencodeSeedMaxMessages
	}
	maxParts := limits.MaxParts
	if maxParts <= 0 {
		maxParts = opencodeSeedMaxParts
	}
	maxBytes := limits.MaxBytes
	if maxBytes <= 0 {
		maxBytes = opencodeSeedMaxBytes
	}
	rowCap := int64(opencodeSeedMaxRowBytes)
	if maxBytes < rowCap {
		rowCap = maxBytes
	}
	if rowCap < 0 {
		rowCap = 0
	}

	st, err := openSQLiteStoreReadOnly(path)
	if err != nil {
		return nil, false, err
	}
	defer st.close()

	sessionCols := st.tableColumns("session_v2")
	if !opencodeSeedHasColumns(sessionCols, "id", "directory") {
		return nil, false, fmt.Errorf("missing session_v2 schema")
	}
	msgCols := st.tableColumns("session_message")
	if !opencodeSeedHasColumns(msgCols, "id", "session_id", "type", "seq", "time_created", "data") {
		return nil, false, fmt.Errorf("missing session_message schema")
	}
	partCols := st.tableColumns("session_part")
	if !opencodeSeedHasColumns(partCols, "message_id", "session_id", "ordinal", "type", "call_id", "time_created", "data") {
		return nil, false, fmt.Errorf("missing session_part schema")
	}

	var sessionDir string
	foundSession := false
	err = st.queryDirect(
		"SELECT directory FROM session_v2 WHERE id = ? LIMIT 1",
		[]string{sessionID}, false,
		func(sc *sqliteRowScanner) error {
			foundSession = true
			sessionDir = strings.TrimSpace(sc.Text(0))
			return nil
		})
	if err != nil {
		return nil, false, err
	}
	if !foundSession {
		return nil, false, nil
	}
	if !SameWorkspaceDir(sessionDir, workRoot) {
		return nil, true, nil
	}

	msgSQL := fmt.Sprintf(
		"SELECT id, type, time_created, length(CAST(data AS BLOB)), "+
			"CASE WHEN length(CAST(data AS BLOB)) <= %d THEN data ELSE '' END "+
			"FROM session_message WHERE session_id = ? "+
			"ORDER BY time_created DESC, id DESC LIMIT %d",
		rowCap, maxMessages)

	out := make([]opencodeSeedMessage, 0, 8)
	totalBytes := int64(0)
	partRows := 0
	stop := false
	err = st.queryDirect(msgSQL, []string{sessionID}, false, func(sc *sqliteRowScanner) error {
		if stop {
			return nil
		}
		if opencodeSeedExpired(limits) {
			stop = true
			return errOpenCodeSeedStop
		}
		id := sc.Text(0)
		typ := sc.Text(1)
		timeCreated := opencodeSeedCellInt(sc.Cell(2))
		dataLen := opencodeSeedCellInt(sc.Cell(3))
		raw := sc.Text(4)
		if id == "" || typ == "" {
			return fmt.Errorf("malformed session_message row")
		}
		if dataLen < 0 || dataLen > rowCap || dataLen > maxBytes ||
			totalBytes+dataLen > maxBytes {
			stop = true
			return errOpenCodeSeedStop
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(raw), &data); err != nil || data == nil {
			return fmt.Errorf("malformed session_message data")
		}
		content := []any{}
		partBytes := int64(0)
		switch {
		case typ == "assistant":
			if existing, ok := data["content"].([]any); ok && len(existing) > 0 {
				if len(existing) > maxParts-partRows {
					stop = true
					return errOpenCodeSeedStop
				}
				partRows += len(existing)
				content = existing
				break
			}
			remaining := maxParts - partRows
			if remaining < 0 {
				stop = true
				return errOpenCodeSeedStop
			}
			partSQL := fmt.Sprintf(
				"SELECT ordinal, type, call_id, length(CAST(data AS BLOB)), "+
					"CASE WHEN length(CAST(data AS BLOB)) <= %d THEN data ELSE '' END "+
					"FROM session_part WHERE message_id = ? AND session_id = ? "+
					"ORDER BY ordinal ASC LIMIT %d",
				rowCap, remaining+1)
			rowsSeen := 0
			aborted := false
			partErr := st.queryDirect(partSQL, []string{id, sessionID}, false, func(ps *sqliteRowScanner) error {
				if aborted {
					return nil
				}
				if opencodeSeedExpired(limits) {
					aborted = true
					return errOpenCodeSeedStop
				}
				if rowsSeen >= remaining {
					aborted = true
					return errOpenCodeSeedStop
				}
				ptype := strings.TrimSpace(ps.Text(1))
				callID := strings.TrimSpace(ps.Text(2))
				pLen := opencodeSeedCellInt(ps.Cell(3))
				pRaw := ps.Text(4)
				if pLen < 0 || pLen > rowCap || pLen > maxBytes ||
					totalBytes+partBytes+pLen > maxBytes {
					aborted = true
					return errOpenCodeSeedStop
				}
				var pm map[string]any
				if err := json.Unmarshal([]byte(pRaw), &pm); err != nil || pm == nil {
					return fmt.Errorf("malformed session_part data")
				}
				rowsSeen++
				partRows++
				partBytes += pLen
				switch ptype {
				case "text", "reasoning":
					entry := make(map[string]any, len(pm)+1)
					for k, v := range pm {
						entry[k] = v
					}
					entry["type"] = ptype
					content = append(content, entry)
				case "tool":
					entry := make(map[string]any, len(pm)+1)
					for k, v := range pm {
						entry[k] = v
					}
					entry["type"] = "tool"
					if GetStr(entry, "id") == "" && callID != "" {
						entry["id"] = callID
					}
					content = append(content, entry)
				}
				return nil
			})
			if partErr != nil {
				if errors.Is(partErr, errOpenCodeSeedStop) {
					aborted = true
					stop = true
					return errOpenCodeSeedStop
				}
				return partErr
			}
			if aborted {
				stop = true
				return errOpenCodeSeedStop
			}
		default:
			emitted := 0
			switch typ {
			case "user":
				text := GetStr(data, "text")
				if text == "" {
					if payload, ok := MapGet(data, "payload"); ok {
						text = GetStr(payload, "text")
					}
				}
				if text != "" {
					emitted = 1
				}
			case "synthetic":
				emitted = 1
			case "system":
				if GetStr(data, "text") != "" {
					emitted = 1
				}
			}
			if partRows+emitted > maxParts {
				stop = true
				return errOpenCodeSeedStop
			}
			partRows += emitted
		}
		out = append(out, opencodeSeedMessage{
			ID: id, SessionID: sessionID, Type: typ,
			TimeCreated: timeCreated, Data: data, Content: content,
		})
		totalBytes += dataLen + partBytes
		return nil
	})
	if err != nil && !errors.Is(err, errOpenCodeSeedStop) {
		return nil, true, err
	}
	return out, true, nil
}
