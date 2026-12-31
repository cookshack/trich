package logic

import (
	"sort"
	"strings"
)

func externalPartIndex(e *externalViewState, p *externalPart) (int, bool) {
	if e == nil || p == nil {
		return 0, false
	}
	if e.partIdx != nil {
		if idx, ok := e.partIdx[p.ID]; ok && idx >= 0 && idx < len(e.Parts) && e.Parts[idx] == p {
			return idx, true
		}
	}
	for i, q := range e.Parts {
		if q == p {
			if e.partIdx == nil {
				e.partIdx = make(map[string]int)
			}
			e.partIdx[p.ID] = i
			return i, true
		}
	}
	return 0, false
}

func (c *externalRenderCache) locate(idx int) (block int, local int, tail int) {
	partRows := c.partRows()
	if idx < partRows {
		i := sort.Search(len(c.blocks), func(i int) bool {
			return c.offsets[i+1] > idx
		})
		if i >= len(c.blocks) {
			i = len(c.blocks) - 1
		}
		if i < 0 {
			return -1, 0, -1
		}
		return i, idx - c.offsets[i], -1
	}
	return -1, 0, idx - partRows
}

func (e *externalViewState) lineAtPrepared(idx int) string {
	if e == nil || e.renderCache == nil {
		return ""
	}
	c := e.renderCache
	if idx < 0 || idx >= c.totalRows() {
		return ""
	}
	bi, li, ti := c.locate(idx)
	if bi >= 0 {
		b := &c.blocks[bi]
		if b.materialized == false {
			c.materializeBlock(e, bi)
		}
		if li >= 0 && li < len(b.rows) {
			return b.rows[li].Text
		}
		return ""
	}
	if ti >= 0 && ti < len(c.tailRows) {
		return c.tailRows[ti].Text
	}
	return ""
}

func (e *externalViewState) lineAt(idx int) string {
	if e == nil {
		return ""
	}
	e.ensureRender(false)
	return e.lineAtPrepared(idx)
}

func globalRowCopy(start, local int, r viewRowItem) viewRowItem {
	r.Row = start + local
	if r.Hit != nil {
		h := *r.Hit
		h.Y = r.Row
		r.Hit = &h
	}
	return r
}

func (e *externalViewState) rowsRange(start, count int) []viewRowItem {
	if e == nil || count <= 0 || start < 0 {
		return nil
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return nil
	}
	total := c.totalRows()
	if start >= total {
		return nil
	}
	end := start + count
	if end > total {
		end = total
	}
	out := make([]viewRowItem, 0, end-start)
	for idx := start; idx < end; idx++ {
		bi, li, ti := c.locate(idx)
		if bi >= 0 {
			b := &c.blocks[bi]
			if b.materialized == false {
				c.materializeBlock(e, bi)
			}
			if li >= 0 && li < len(b.rows) {
				out = append(out, globalRowCopy(c.offsets[bi], li, b.rows[li]))
			}
			continue
		}
		if ti >= 0 && ti < len(c.tailRows) {
			out = append(out, globalRowCopy(c.partRows(), ti, c.tailRows[ti]))
		}
	}
	return out
}

func (e *externalViewState) allRowsLines() ([]viewRowItem, []string) {
	if e == nil {
		if e == nil {
			rows := []viewRowItem{{
				Row: 0, ID: "empty", Kind: "note", Text: "(no output)",
				Cells: []viewCell{{Text: "(no output)", Kind: "note", Cols: 11}},
				Hit:   &viewHitRegion{X: 0, Y: 0, Cols: 11, Rows: 1},
			}}
			return rows, []string{"(no output)"}
		}
	}
	e.ensureRenderFull()
	c := e.renderCache
	if c == nil {
		return nil, []string{""}
	}
	if c.flatValid {
		return c.flatRows, c.flatLines
	}
	total := c.totalRows()
	rows := make([]viewRowItem, 0, total)
	for bi := range c.blocks {
		b := &c.blocks[bi]
		if b.materialized == false {
			c.materializeBlock(e, bi)
		}
		start := c.offsets[bi]
		for li := range b.rows {
			rows = append(rows, globalRowCopy(start, li, b.rows[li]))
		}
	}
	tailStart := c.partRows()
	for ti := range c.tailRows {
		rows = append(rows, globalRowCopy(tailStart, ti, c.tailRows[ti]))
	}
	lines := make([]string, len(rows))
	for i := range rows {
		lines[i] = rows[i].Text
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	c.flatRows = rows
	c.flatLines = lines
	c.flatValid = true
	return rows, lines
}

func (e *externalViewState) findRowIndexByID(id string) (int, bool) {
	if e == nil || id == "" {
		return 0, false
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return 0, false
	}
	// Fast path for part-prefixed row IDs (part:<partID>[:suffix]): resolve
	// the longest matching part ID through the part index instead of walking
	// every transcript block. This keeps deep selected-row snapshots O(1).
	if strings.HasPrefix(id, "part:") && e.partIdx != nil {
		rest := id[len("part:"):]
		for rest != "" {
			if idx, ok := e.partIdx[rest]; ok && idx >= 0 &&
				idx < len(e.Parts) && idx < len(c.blocks) {
				p := e.Parts[idx]
				b := &c.blocks[idx]
				if p != nil && b.part == p && externalPartIDsUsePartPrefix(p) {
					if b.materialized && b.idMap != nil {
						if li, ok := b.idMap[id]; ok && li < b.rowCount {
							return c.offsets[idx] + li, true
						}
					}
					if li, ok := externalPartRowLocalIndexWithCount(
						e, p, id, b.rowCount); ok && li < b.rowCount {
						return c.offsets[idx] + li, true
					}
				}
			}
			colon := strings.LastIndexByte(rest, ':')
			if colon <= 0 {
				break
			}
			rest = rest[:colon]
		}
	}
	for bi := range c.blocks {
		b := &c.blocks[bi]
		if b.part == nil {
			continue
		}
		if b.materialized && b.idMap != nil {
			if li, ok := b.idMap[id]; ok && li < b.rowCount {
				return c.offsets[bi] + li, true
			}
		}
		if externalPartIDsUsePartPrefix(b.part) && b.part.ID != "" {
			base := "part:" + b.part.ID
			if id != base && !strings.HasPrefix(id, base+":") {
				continue
			}
		}
		if li, ok := externalPartRowLocalIndexWithCount(e, b.part, id, b.rowCount); ok && li < b.rowCount {
			return c.offsets[bi] + li, true
		}
	}
	tailStart := c.partRows()
	if c.tailIDMap != nil {
		if li, ok := c.tailIDMap[id]; ok {
			return tailStart + li, true
		}
	}
	for li := range c.tailRows {
		if c.tailRows[li].ID == id {
			return tailStart + li, true
		}
	}
	return 0, false
}

func (e *externalViewState) rowIDAt(idx int) string {
	if e == nil {
		return ""
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return ""
	}
	if idx < 0 || idx >= c.totalRows() {
		return ""
	}
	bi, li, ti := c.locate(idx)
	if bi >= 0 {
		b := &c.blocks[bi]
		if b.materialized && li >= 0 && li < len(b.rows) {
			return b.rows[li].ID
		}
		if b.part != nil {
			return externalPartRowIDAtWithCount(e, b.part, li, b.rowCount)
		}
		return ""
	}
	if ti >= 0 && ti < len(c.tailRows) {
		return c.tailRows[ti].ID
	}
	return ""
}

// selectionIndexLight resolves the row cursor/selection without materializing
// rows. It mirrors rowSelectionIndex(rows) semantics exactly.
func (e *externalViewState) selectionIndexLight() (int, string, bool) {
	if e == nil {
		return 0, "", false
	}
	e.ensureRender(false)
	c := e.renderCache
	if c == nil {
		return 0, "", false
	}
	n := c.totalRows()
	if n <= 0 {
		return 0, "", false
	}
	idx := 0
	foundID := ""
	if e.rowSelectedID != "" {
		if i, ok := e.findRowIndexByID(e.rowSelectedID); ok {
			idx = i
			foundID = e.rowSelectedID
		} else {
			idx = e.rowCursor
		}
	} else {
		idx = e.rowCursor
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
		foundID = ""
	}
	if foundID != "" {
		return idx, foundID, true
	}
	return idx, e.rowIDAt(idx), true
}

func (e *externalViewState) selectionIndex() (int, bool) {
	idx, _, ok := e.selectionIndexLight()
	return idx, ok
}

func (e *externalViewState) markSelectionChanged() {
	if e == nil {
		return
	}
	e.viewGen++
}

func (e *externalViewState) dropMaterializedCache() {
	if e == nil || e.renderCache == nil {
		return
	}
	c := e.renderCache
	for i := range c.blocks {
		b := &c.blocks[i]
		if b.materialized || b.rows != nil || b.idMap != nil {
			b.materialized = false
			b.rows = nil
			b.idMap = nil
			c.light = append(c.light, i)
		}
	}
	if c.flatRows != nil || c.flatLines != nil {
		c.flatValid = false
		c.flatRows = nil
		c.flatLines = nil
	}
}

func (e *externalViewState) materializedCacheRows() int {
	if e == nil || e.renderCache == nil {
		return 0
	}
	c := e.renderCache
	total := 0
	for i := range c.blocks {
		if c.blocks[i].materialized {
			total += len(c.blocks[i].rows)
		}
	}
	total += len(c.flatRows)
	return total
}

func externalSurfaceActionsUncached(ext *externalViewState) []map[string]any {
	if ext == nil {
		return nil
	}
	actions := []map[string]any{
		withAdapterAction(map[string]any{"op": "code-prompt", "session": ext.SessionID, "label": "Prompt"}, ext),
		withAdapterAction(map[string]any{"op": "code-steer", "session": ext.SessionID, "label": "Steer"}, ext),
		withAdapterAction(map[string]any{"op": "code-interrupt", "session": ext.SessionID, "label": "Interrupt"}, ext),
	}
	if ext.PendingPermission != nil {
		p := ext.PendingPermission
		actions = append(actions,
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": p.ID, "decision": "once", "label": "Allow once"}, ext),
			withAdapterAction(map[string]any{"op": "code-permission", "session": ext.SessionID, "request_id": p.ID, "decision": "reject", "label": "Reject"}, ext),
		)
	}
	if ext.PendingQuestion != nil {
		q := ext.PendingQuestion
		actions = append(actions, withAdapterAction(map[string]any{"op": "code-question", "session": ext.SessionID, "form_id": q.ID, "label": "Answer question"}, ext))
	}
	if p := findOpenPart(ext); p != nil && p.Path != "" {
		actions = append(actions, openFileAction(p.Path, p.Line))
	}
	return actions
}

func (e *externalViewState) surfaceActionsCached() []map[string]any {
	if e == nil {
		return nil
	}
	e.ensureRender(false)
	c := e.renderCache
	if c != nil && c.actionsVer == e.viewGen && c.actions != nil {
		return c.actions
	}
	actions := externalSurfaceActionsUncached(e)
	if c != nil {
		c.actions = actions
		c.actionsVer = e.viewGen
	}
	return actions
}
