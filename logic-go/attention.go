package logic

import (
	"fmt"
	"strings"
)

func attentionItemKey(item domainAttention) string {
	key := item.View + "|"
	if item.RowID != "" {
		return key + item.RowID
	}
	return key + item.ID
}

// findAttentionMatches resolves an attention selector deterministically:
// full view|row keys win, then adapter-qualified forms (adapter|id,
// adapter|row_id, adapter:id, adapter:row_id), then raw ID/row_id matches.
// Callers must reject more than one raw match across adapters instead of
// focusing an arbitrary item.
func findAttentionMatches(items []domainAttention, want string) []int {
	if want == "" {
		return nil
	}
	var exact []int
	for i := range items {
		if attentionItemKey(items[i]) == want {
			exact = append(exact, i)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	qualified := func(prefix, rest string) []int {
		if prefix == "" || rest == "" {
			return nil
		}
		var out []int
		for i := range items {
			if items[i].AdapterID == prefix &&
				(items[i].RowID == rest || items[i].ID == rest) {
				out = append(out, i)
			}
		}
		return out
	}
	if bar := strings.IndexByte(want, '|'); bar > 0 {
		if m := qualified(want[:bar], want[bar+1:]); len(m) > 0 {
			return m
		}
	}
	if colon := strings.IndexByte(want, ':'); colon > 0 {
		if m := qualified(want[:colon], want[colon+1:]); len(m) > 0 {
			return m
		}
	}
	var raw []int
	for i := range items {
		if items[i].ID == want || items[i].RowID == want {
			raw = append(raw, i)
		}
	}
	return raw
}

func filterAttentionMatches(items []domainAttention, matches []int, adapter string) []int {
	if adapter == "" {
		return matches
	}
	var out []int
	for _, i := range matches {
		if items[i].AdapterID == adapter {
			out = append(out, i)
		}
	}
	return out
}

func (vm *viewManager) attentionCursorFor(items []domainAttention) int {
	n := len(items)
	if n == 0 {
		return -1
	}
	if vm.attentionID != "" {
		matches := findAttentionMatches(items, vm.attentionID)
		if len(matches) == 1 {
			vm.attentionIndex = matches[0]
			return matches[0]
		}
	}
	if vm.attentionIndex < 0 {
		return -1
	}
	if vm.attentionIndex >= n {
		vm.attentionIndex = n - 1
	}
	return vm.attentionIndex
}

func (vm *viewManager) setAttentionCursor(index int, item domainAttention) {
	vm.attentionIndex = index
	vm.attentionID = attentionItemKey(item)
}

// revealAttentionCodeRow selects an attention item's target Code row and
// scrolls the target pane so that row is visible instead of leaving the pane
// pinned to the transcript end.
func (s *contextService) revealAttentionCodeRow(p *paneState, rec *serviceViewRec,
	rowID string) {
	if s == nil || s.vm == nil || p == nil || rec == nil ||
		rec.Kind != viewKindExternal || rec.External == nil || rowID == "" {
		return
	}
	ext := rec.External
	s.syncExternalWrapWidthsForRec(rec)
	rows, _ := buildExternalRows(ext)
	rowIdx := rowIndexByID(rows, rowID)
	if rowIdx < 0 && strings.HasPrefix(rowID, "part:") &&
		strings.HasSuffix(rowID, ":tool-error") {
		// A collapsed tool hides its error detail row. Open details for the
		// targeted error part so the attention jump lands on the error itself.
		base := strings.TrimSuffix(rowID, ":tool-error")
		partID := strings.TrimPrefix(base, "part:")
		if ext.toggleDetails(partID) {
			s.syncContentRevisions()
			rows, _ = buildExternalRows(ext)
			rowIdx = rowIndexByID(rows, rowID)
		}
		if rowIdx < 0 {
			rowIdx = rowIndexByID(rows, base)
		}
	}
	if rowIdx < 0 && strings.HasPrefix(rowID, "part:") {
		// Multiline/markdown/tool detail rows split a part base ID into
		// sub-rows (for example part:<id>:0); reveal the first matching row
		// and treat the consecutive sub-rows as one target block.
		for i := range rows {
			if strings.HasPrefix(rows[i].ID, rowID+":") {
				rowIdx = i
				break
			}
		}
	}
	if rowIdx < 0 {
		return
	}
	ext.setRowSelection(rows, rowIdx)
	first, last := rowIdx, rowIdx
	if strings.HasPrefix(rowID, "part:") {
		matches := func(id string) bool {
			return id == rowID || strings.HasPrefix(id, rowID+":")
		}
		for first > 0 && matches(rows[first-1].ID) {
			first--
		}
		for last+1 < len(rows) && matches(rows[last+1].ID) {
			last++
		}
	}
	_, viewports, _ := s.vm.buildLayout(s.core)
	vp := viewports[p.ID]
	paneRows := 1
	if vp != nil && vp.Rows > 0 {
		paneRows = vp.Rows
	} else if s.core != nil && s.core.Rows > 0 {
		paneRows = s.core.Rows
	}
	visible := s.vm.effectiveTableRowsForPane(p.ID, rec, paneRows)
	if visible < 1 {
		visible = 1
	}
	maxScroll := len(rows) - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	blockLen := last - first + 1
	var y int
	if blockLen <= 1 {
		// Single-row targets keep the existing reveal behavior (notably
		// tool-error lands at the transcript tail with follow-bottom).
		y = p.ScrollY
		if first < y {
			y = first
		} else if first >= y+visible {
			y = first - visible + 1
		}
	} else {
		y = first
		if blockLen < visible {
			// Short enough to show whole: bottom-align the block so spare space
			// favors context above the target over context below it.
			y = last - visible + 1
		}
	}
	if y < 0 {
		y = 0
	}
	if y > maxScroll {
		y = maxScroll
	}
	p.ScrollY = y
	p.codeFollowInit = true
	p.codeFollowBottom = y >= maxScroll
}

func rowIndexByID(rows []viewRowItem, rowID string) int {
	for i := range rows {
		if rows[i].ID == rowID {
			return i
		}
	}
	return -1
}

func (s *contextService) handleAttentionOp(req *JsonVal, id any, audit *auditMeta) {
	if !s.precondition(req, id, audit) {
		return
	}
	action := "next"
	if v, errMsg := optStringField(req, "action"); errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	} else if v != nil {
		action = *v
	}
	index, errMsg := optIntField(req, "index")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	if index != nil && *index < 0 {
		s.respondError(id, "invalid_request", "index must be a non-negative integer", audit, nil)
		return
	}
	idField, errMsg := optStringField(req, "id")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	attentionID, errMsg := optStringField(req, "attention_id")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	if attentionID != nil && *attentionID == "" {
		s.respondError(id, "invalid_request", "attention_id must be a non-empty string", audit, nil)
		return
	}
	adapterField, errMsg := optStringField(req, "adapter")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	adapterIDField, errMsg := optStringField(req, "adapter_id")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	adapterSel := ""
	if adapterField != nil {
		if strings.TrimSpace(*adapterField) == "" {
			s.respondError(id, "invalid_request", "adapter must be a non-empty string", audit, nil)
			return
		}
		adapterSel = *adapterField
	}
	if adapterIDField != nil {
		if strings.TrimSpace(*adapterIDField) == "" {
			s.respondError(id, "invalid_request", "adapter_id must be a non-empty string", audit, nil)
			return
		}
		if adapterSel != "" && adapterSel != *adapterIDField {
			s.respondError(id, "invalid_request", "adapter and adapter_id disagree", audit, nil)
			return
		}
		adapterSel = *adapterIDField
	}
	kindField, errMsg := optStringField(req, "kind")
	if errMsg != "" {
		s.respondError(id, "invalid_request", errMsg, audit, nil)
		return
	}
	switch action {
	case "list":
		items := s.buildAttention()
		s.respond(id, map[string]any{
			"ok": true, "action": "list", "attention": items, "total": len(items),
		}, audit)
		return
	case "next", "prev", "focus":
	default:
		s.respondError(id, "invalid_request",
			fmt.Sprintf("unknown attention action: %s (supported: next, prev, focus, list)", TruncBytes(action, 40)),
			audit, nil)
		return
	}
	items := s.buildAttention()
	total := len(items)
	if total == 0 {
		s.respondError(id, "no_attention", "no pending attention", audit,
			map[string]any{"action": action, "total": 0})
		return
	}
	cursor := -1
	if s.vm != nil {
		cursor = s.vm.attentionCursorFor(items)
	}
	selected := -1
	switch action {
	case "next":
		if cursor < 0 {
			selected = 0
		} else {
			selected = (cursor + 1) % total
		}
	case "prev":
		if cursor < 0 {
			selected = total - 1
		} else {
			selected = (cursor - 1 + total) % total
		}
	case "focus":
		explicitWant := ""
		hasExplicitID := false
		if attentionID != nil {
			explicitWant = *attentionID
			hasExplicitID = true
		} else if idField != nil && *idField != "" {
			explicitWant = *idField
		}
		if index != nil {
			if *index >= total {
				s.respondError(id, "attention_not_found",
					fmt.Sprintf("attention index %d out of range (total %d)", *index, total), audit,
					map[string]any{"index": *index, "total": total})
				return
			}
			selected = *index
		} else {
			if explicitWant != "" {
				matches := filterAttentionMatches(items,
					findAttentionMatches(items, explicitWant), adapterSel)
				if len(matches) == 1 {
					selected = matches[0]
				} else if len(matches) > 1 {
					s.respondError(id, "attention_ambiguous",
						"attention id "+TruncBytes(explicitWant, 120)+
							" matches multiple items; specify adapter or a view-qualified id",
						audit, map[string]any{
							"id": TruncBytes(explicitWant, 120), "total": total, "matches": len(matches),
						})
					return
				} else if hasExplicitID {
					s.respondError(id, "attention_not_found",
						"no attention item with id "+TruncBytes(explicitWant, 120), audit,
						map[string]any{"id": explicitWant, "total": total})
					return
				}
			}
			if selected < 0 && kindField != nil {
				for i := range items {
					if items[i].Kind == *kindField &&
						(adapterSel == "" || items[i].AdapterID == adapterSel) {
						selected = i
						break
					}
				}
				if selected < 0 {
					s.respondError(id, "attention_not_found",
						"no attention item with kind "+TruncBytes(*kindField, 120), audit,
						map[string]any{"kind": *kindField, "total": total})
					return
				}
			}
			if selected < 0 {
				selected = 0
			}
		}
	}
	item := items[selected]
	rec := s.vm.byID[item.View]
	if rec == nil {
		s.respondError(id, "view_not_found", "attention view is missing: "+item.View, audit, nil)
		return
	}
	p := s.vm.paneShowingView(rec.ID)
	if p == nil {
		p = s.vm.activePaneState()
	}
	if p == nil {
		s.respondError(id, "event_failed", "no active pane", audit, nil)
		return
	}
	s.vm.setAttentionCursor(selected, item)
	s.vm.activateView(s.core, p, rec.ID, true)
	s.revealAttentionCodeRow(p, rec, item.RowID)
	s.seq++
	snap := s.makeSnapshot(audit)
	s.respond(id, map[string]any{
		"ok": true, "action": action, "view": s.snapView(&snap),
		"index": selected, "total": total, "attention": item,
		"focus": s.vm.focus, "view_id": rec.ID,
	}, audit)
	s.publish(snap)
}
