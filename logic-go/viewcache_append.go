package logic

import (
	"fmt"
	"strconv"
	"strings"
)

func buildRowIDMap(rows []viewRowItem) map[string]int {
	if len(rows) == 0 {
		return nil
	}
	m := make(map[string]int, len(rows))
	for i := range rows {
		if _, exists := m[rows[i].ID]; exists == false {
			m[rows[i].ID] = i
		}
	}
	return m
}

func lastRawText(text string) string {
	if text == "" {
		return ""
	}
	if text[len(text)-1] == '\n' {
		return ""
	}
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		return text[i+1:]
	}
	return text
}

func appendMultilineBlockRows(b *externalRowBlock, p *externalPart, style externalMultilineStyle, suffix string) {
	parts := strings.Split(suffix, "\n")
	var footer viewRowItem
	hasFooter := len(b.rows) > 0 &&
		strings.HasSuffix(b.rows[len(b.rows)-1].Kind, "-meta")
	if hasFooter {
		footer = b.rows[len(b.rows)-1]
		b.rows = b.rows[:len(b.rows)-1]
	}
	oldCount := len(b.rows)
	if oldCount == 0 {
		oldCount = 1
		b.rows = []viewRowItem{{
			Row: 0, ID: style.baseID, Kind: style.kind, Text: style.prefix,
			Cells: []viewCell{{Text: style.prefix, Kind: style.kind, Cols: len(style.prefix)}},
			Hit:   &viewHitRegion{X: 0, Y: 0, Cols: len(style.prefix), Rows: 1},
		}}
	}
	newCount := oldCount + len(parts) - 1
	if oldCount == 1 && newCount > 1 {
		oldID := style.baseID
		newID := style.baseID + ":0"
		if b.rows[0].ID == oldID {
			b.rows[0].ID = newID
		}
		if b.idMap != nil {
			delete(b.idMap, oldID)
			b.idMap[newID] = 0
		}
	}
	newLastRaw := b.lastRaw + parts[0]
	lastIdx := oldCount - 1
	display := externalMultilineLine(style.prefix, style.indent, lastIdx, newLastRaw)
	r := &b.rows[lastIdx]
	r.Text = display
	r.Cells = []viewCell{{Text: display, Kind: style.kind, Cols: len(display)}}
	r.Hit = &viewHitRegion{X: 0, Y: lastIdx, Cols: len(display), Rows: 1}
	for j := 1; j < len(parts); j++ {
		idx := oldCount + j - 1
		raw := parts[j]
		disp := externalMultilineLine(style.prefix, style.indent, idx, raw)
		rid := style.baseID
		if newCount > 1 {
			rid = style.baseID + ":" + strconv.Itoa(idx)
		}
		b.rows = append(b.rows, viewRowItem{
			Row: idx, ID: rid, Kind: style.kind, Text: disp,
			Cells: []viewCell{{Text: disp, Kind: style.kind, Cols: len(disp)}},
			Hit:   &viewHitRegion{X: 0, Y: idx, Cols: len(disp), Rows: 1},
		})
		if b.idMap != nil {
			b.idMap[rid] = idx
		}
	}
	if hasFooter {
		i := len(b.rows)
		footer.Row = i
		if footer.Hit != nil {
			h := *footer.Hit
			h.Y = i
			footer.Hit = &h
		}
		b.rows = append(b.rows, footer)
		if b.idMap != nil && footer.ID != "" {
			b.idMap[footer.ID] = i
		}
	}
	if len(parts) > 1 {
		b.lastRaw = parts[len(parts)-1]
	} else {
		b.lastRaw = newLastRaw
	}
	b.rowCount = len(b.rows)
}

// externalMultilineRowDisplays expands one logical raw line into its wrapped
// display rows (plus the style prefix/indent for its logical line index).
func externalMultilineRowDisplays(ext *externalViewState, p *externalPart,
	style externalMultilineStyle, idx int, raw string) []string {
	display := externalMultilineLine(style.prefix, style.indent, idx, raw)
	if externalPartWrapsMessage(ext, p) {
		return wrapExternalMessageLine(display, ext.wrapCols)
	}
	return []string{display}
}

// externalMultilineInitTail records the row footprint of the current last
// logical line so a later streaming append only rebuilds that line's rows.
func externalMultilineInitTail(ext *externalViewState, p *externalPart,
	style externalMultilineStyle, b *externalRowBlock) {
	b.lastRaw = lastRawText(p.Text)
	b.lastRawIdx = strings.Count(p.Text, "\n")
	b.lastLineRows = len(externalMultilineRowDisplays(ext, p, style,
		b.lastRawIdx, b.lastRaw))
}

// appendWrappedMultilineBlockRows is the materialized incremental-append path
// for wrapped multiline blocks: replaces only the previous last logical line's
// rows with its updated wrap, appends new logical lines, and keeps earlier rows
// (and their IDs) untouched.
func appendWrappedMultilineBlockRows(b *externalRowBlock, p *externalPart,
	style externalMultilineStyle, ext *externalViewState, suffix string) {
	parts := strings.Split(suffix, "\n")
	var footer viewRowItem
	hasFooter := len(b.rows) > 0 &&
		strings.HasSuffix(b.rows[len(b.rows)-1].Kind, "-meta")
	if hasFooter {
		footer = b.rows[len(b.rows)-1]
		b.rows = b.rows[:len(b.rows)-1]
	}
	oldLen := len(b.rows)
	tailRows := b.lastLineRows
	if tailRows < 1 {
		tailRows = 1
	}
	if tailRows > oldLen {
		tailRows = oldLen
	}
	cut := oldLen - tailRows
	if b.idMap != nil {
		for _, r := range b.rows[cut:] {
			if r.ID != "" {
				delete(b.idMap, r.ID)
			}
		}
	}
	b.rows = b.rows[:cut]
	oldIdx := b.lastRawIdx
	newLastRaw := b.lastRaw + parts[0]
	displays := externalMultilineRowDisplays(ext, p, style, oldIdx, newLastRaw)
	extra := make([][]string, 0, len(parts)-1)
	total := cut + len(displays)
	for j := 1; j < len(parts); j++ {
		d := externalMultilineRowDisplays(ext, p, style, oldIdx+j, parts[j])
		extra = append(extra, d)
		total += len(d)
	}
	added := make([]viewRowItem, 0, total-cut)
	appendRow := func(text string) {
		idx := cut + len(added)
		rid := style.baseID
		if total > 1 {
			rid = fmt.Sprintf("%s:%d", style.baseID, idx)
		}
		added = append(added, viewRowItem{
			Row: idx, ID: rid, Kind: style.kind, Text: text,
			Cells: []viewCell{{Text: text, Kind: style.kind, Cols: len(text)}},
			Hit:   &viewHitRegion{X: 0, Y: idx, Cols: len(text), Rows: 1},
		})
	}
	for _, disp := range displays {
		appendRow(disp)
	}
	for _, ds := range extra {
		for _, disp := range ds {
			appendRow(disp)
		}
	}
	b.rows = append(b.rows, added...)
	if b.idMap != nil {
		for i := range added {
			b.idMap[added[i].ID] = cut + i
		}
	}
	if hasFooter {
		i := len(b.rows)
		footer.Row = i
		if footer.Hit != nil {
			h := *footer.Hit
			h.Y = i
			footer.Hit = &h
		}
		b.rows = append(b.rows, footer)
		if b.idMap != nil && footer.ID != "" {
			b.idMap[footer.ID] = i
		}
	}
	if len(parts) > 1 {
		b.lastRaw = parts[len(parts)-1]
		b.lastLineRows = len(extra[len(extra)-1])
	} else {
		b.lastRaw = newLastRaw
		b.lastLineRows = len(displays)
	}
	b.lastRawIdx = oldIdx + len(parts) - 1
	b.rowCount = len(b.rows)
}

// advanceWrappedMultilineBlockCount updates only the cached row count/tail
// metadata for a light (not materialized) wrapped streaming block.
func advanceWrappedMultilineBlockCount(b *externalRowBlock, p *externalPart,
	style externalMultilineStyle, ext *externalViewState, suffix string) {
	parts := strings.Split(suffix, "\n")
	oldIdx := b.lastRawIdx
	oldTail := b.lastLineRows
	if oldTail < 1 {
		oldTail = 1
	}
	newLastRaw := b.lastRaw + parts[0]
	newTail := len(externalMultilineRowDisplays(ext, p, style, oldIdx, newLastRaw))
	delta := newTail - oldTail
	lastRows := newTail
	for j := 1; j < len(parts); j++ {
		d := externalMultilineRowDisplays(ext, p, style, oldIdx+j, parts[j])
		delta += len(d)
		lastRows = len(d)
	}
	b.rowCount += delta
	if len(parts) > 1 {
		b.lastRaw = parts[len(parts)-1]
	} else {
		b.lastRaw = newLastRaw
	}
	b.lastRawIdx = oldIdx + len(parts) - 1
	b.lastLineRows = lastRows
}

// renderExternalPartRows renders one part into block-local rows (Row and
// Hit.Y are local indices; the cache offsets them when serving a snapshot).
// questionDisplayLines wraps question text to the pane width. Continuation
// rows keep full width by indenting under the host-drawn option/custom glyph
// (prefixCols columns) instead of extending past the pane edge.
