package logic

import (
	"fmt"
	"strconv"
	"strings"
)

func externalMultilineLine(prefix string, indent bool, idx int, raw string) string {
	if idx == 0 {
		if prefix != "" {
			return prefix + raw
		}
		return raw
	}
	if prefix != "" || indent {
		return "  " + raw
	}
	return raw
}

func externalPartHasMeta(ext *externalViewState, p *externalPart) bool {
	if p == nil {
		return false
	}
	switch p.Type {
	case "user", "text":
		return true
	case "reasoning":
		return externalThinkingMode(ext) == "full"
	}
	return false
}

func externalMetaKind(typ string) string {
	if typ == "" {
		return "meta"
	}
	return typ + "-meta"
}

func externalPartRowCount(ext *externalViewState, p *externalPart) int {
	if p == nil {
		return 0
	}
	mode := externalThinkingMode(ext)
	if p.Type == "reasoning" && mode != "full" {
		return 0
	}
	if p.Type == "synthetic" {
		if syntheticDisplayText(p) == "" {
			return 0
		}
		return 1
	}
	if p.Type == "instructions" {
		return len(instructionsSummaryLines(ext, p)) +
			len(instructionsDetailLines(ext, p))
	}
	if p.Type == "compaction" {
		return len(compactionSummaryLines(ext, p)) +
			len(compactionDetailLines(ext, p))
	}
	if p.Type == "question-record" {
		return len(questionRecordRowIDs(ext, p))
	}
	if p.Type == "tool" {
		if mode == "zen" {
			return 0
		}
		n := 1
		if externalToolDetailsOpen(ext, p) {
			n += len(p.Diff)
			if p.Output != "" {
				n += externalToolOutputCount(ext, p)
			}
			if p.Error != "" {
				n += externalMultilineCount(p.Error)
			}
			if isToolErrorPart(p) {
				n++
			}
		}
		return n
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		n := externalMultilineDisplayCount(ext, p, style.prefix, style.indent,
			externalMultilineDisplayText(p))
		if externalPartHasMeta(ext, p) {
			n++
		}
		return n
	}
	if p.Type != "tool" {
		return 0
	}
	return 0
}

func multilineIDIndex(base string, count int, id string) (int, bool) {
	if count <= 1 {
		if id == base {
			return 0, true
		}
		return 0, false
	}
	pref := base + ":"
	if strings.HasPrefix(id, pref) == false {
		return 0, false
	}
	suffix := id[len(pref):]
	idx, err := strconv.Atoi(suffix)
	if err != nil || idx < 0 || idx >= count || strconv.Itoa(idx) != suffix {
		return 0, false
	}
	return idx, true
}

func externalPartRowIDAt(ext *externalViewState, p *externalPart, local int) string {
	if p == nil {
		return ""
	}
	if p.Type == "instructions" {
		ids := instructionsRowIDs(ext, p)
		if local < 0 || local >= len(ids) {
			return ""
		}
		return ids[local]
	}
	if p.Type == "compaction" {
		ids := compactionRowIDs(ext, p)
		if local < 0 || local >= len(ids) {
			return ""
		}
		return ids[local]
	}
	if p.Type == "question-record" {
		ids := questionRecordRowIDs(ext, p)
		if local < 0 || local >= len(ids) {
			return ""
		}
		return ids[local]
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		n := externalMultilineDisplayCount(ext, p, style.prefix, style.indent,
			externalMultilineDisplayText(p))
		if local < 0 || local >= n {
			return ""
		}
		if n > 1 {
			return style.baseID + ":" + strconv.Itoa(local)
		}
		return style.baseID
	}
	if p.Type != "tool" {
		return ""
	}
	base := "part:" + p.ID
	if local == 0 {
		return base
	}
	if !externalToolDetailsOpen(ext, p) {
		return ""
	}
	offset := 1
	if local < offset+len(p.Diff) {
		return fmt.Sprintf("part:%s:diff:%d", p.ID, local-offset)
	}
	offset += len(p.Diff)
	if p.Output != "" {
		n := externalToolOutputCount(ext, p)
		if local < offset+n {
			i := local - offset
			b := base + ":out"
			if n > 1 {
				return b + ":" + strconv.Itoa(i)
			}
			return b
		}
		offset += n
	}
	if p.Error != "" {
		n := externalMultilineCount(p.Error)
		if local < offset+n {
			i := local - offset
			b := base + ":err"
			if n > 1 {
				return b + ":" + strconv.Itoa(i)
			}
			return b
		}
		offset += n
	}
	if isToolErrorPart(p) && local == offset {
		return base + ":tool-error"
	}
	return ""
}

func externalPartRowLocalIndex(ext *externalViewState, p *externalPart, id string) (int, bool) {
	if p == nil {
		return 0, false
	}
	if p.Type == "instructions" {
		for i, rid := range instructionsRowIDs(ext, p) {
			if rid == id {
				return i, true
			}
		}
		return 0, false
	}
	if p.Type == "compaction" {
		for i, rid := range compactionRowIDs(ext, p) {
			if rid == id {
				return i, true
			}
		}
		return 0, false
	}
	if p.Type == "question-record" {
		for i, rid := range questionRecordRowIDs(ext, p) {
			if rid == id {
				return i, true
			}
		}
		return 0, false
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		n := externalMultilineDisplayCount(ext, p, style.prefix, style.indent,
			externalMultilineDisplayText(p))
		return multilineIDIndex(style.baseID, n, id)
	}
	if p.Type != "tool" {
		return 0, false
	}
	base := "part:" + p.ID
	if id == base {
		return 0, true
	}
	if !externalToolDetailsOpen(ext, p) {
		return 0, false
	}
	offset := 1
	for di := range p.Diff {
		if id == fmt.Sprintf("part:%s:diff:%d", p.ID, di) {
			return offset + di, true
		}
	}
	offset += len(p.Diff)
	if p.Output != "" {
		n := externalToolOutputCount(ext, p)
		b := base + ":out"
		if i, ok := multilineIDIndex(b, n, id); ok {
			return offset + i, true
		}
		offset += n
	}
	if p.Error != "" {
		n := externalMultilineCount(p.Error)
		b := base + ":err"
		if i, ok := multilineIDIndex(b, n, id); ok {
			return offset + i, true
		}
		offset += n
	}
	if isToolErrorPart(p) && id == base+":tool-error" {
		return offset, true
	}
	return 0, false
}

// externalPartIDsUsePartPrefix reports whether every row ID rendered for the
// part starts with "part:<ID>" (optionally followed by ":suffix"). Multiline,
// tool, instructions/compaction and synthetic parts follow this form, which
// lets ID lookups reject unrelated light blocks before any layout work.
func externalPartIDsUsePartPrefix(p *externalPart) bool {
	if p == nil {
		return false
	}
	if _, ok := externalMultilineStyleFor(p); ok {
		return true
	}
	switch p.Type {
	case "tool", "instructions", "compaction", "synthetic":
		return true
	}
	return false
}

func multilineDisplayCountFromRowCount(ext *externalViewState, p *externalPart, rowCount int) int {
	n := rowCount
	if n < 0 {
		n = 0
	}
	if externalPartHasMeta(ext, p) {
		n--
		if n < 0 {
			n = 0
		}
	}
	return n
}

// externalPartRowIDAtWithCount resolves the row ID using the block's cached
// row count instead of re-wrapping the whole part.
func externalPartRowIDAtWithCount(ext *externalViewState, p *externalPart, local, rowCount int) string {
	if style, ok := externalMultilineStyleFor(p); ok {
		n := multilineDisplayCountFromRowCount(ext, p, rowCount)
		if local < 0 || local >= n {
			return ""
		}
		if n > 1 {
			return style.baseID + ":" + strconv.Itoa(local)
		}
		return style.baseID
	}
	return externalPartRowIDAt(ext, p, local)
}

// externalPartRowLocalIndexWithCount resolves a row ID within a block using the
// block's cached row count instead of re-wrapping the whole part.
func externalPartRowLocalIndexWithCount(ext *externalViewState, p *externalPart, id string, rowCount int) (int, bool) {
	if style, ok := externalMultilineStyleFor(p); ok {
		n := multilineDisplayCountFromRowCount(ext, p, rowCount)
		if n <= 0 {
			return 0, false
		}
		return multilineIDIndex(style.baseID, n, id)
	}
	return externalPartRowLocalIndex(ext, p, id)
}

func questionDisplayLines(ext *externalViewState, text string, prefixCols int) []string {
	if ext == nil || ext.wrapCols < 4 {
		return []string{text}
	}
	indent := strings.Repeat(" ", prefixCols)
	rawLines := splitNormalizedLines(text)
	out := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		out = append(out, wrapExternalMessagePrefixed(raw, ext.wrapCols, "", indent)...)
	}
	return out
}

type questionBodyRow struct {
	id   string
	kind string
	text string
}

func questionBodyRows(ext *externalViewState, baseID string, q *externalQuestion) []questionBodyRow {
	if q == nil {
		return nil
	}
	var rows []questionBodyRow
	addWrapped := func(id, kind, contKind, text string, prefixCols int) {
		lines := questionDisplayLines(ext, text, prefixCols)
		for i, line := range lines {
			rid := id
			rowKind := kind
			if i > 0 {
				rid = fmt.Sprintf("%s:%d", id, i)
				rowKind = contKind
			}
			rows = append(rows, questionBodyRow{id: rid, kind: rowKind, text: line})
		}
	}
	for fi, f := range q.Fields {
		if f.Header != "" {
			addWrapped(fmt.Sprintf("%s:h:%d", baseID, fi),
				"question-header", "question-header", f.Header, 0)
		}
		if f.Question != "" {
			addWrapped(fmt.Sprintf("%s:t:%d", baseID, fi),
				"question-text", "question-text", f.Question, 0)
		}
		for oi, o := range f.Options {
			label := o.Label
			if label == "" {
				label = o.Value
			}
			if o.Description != "" {
				label += ": " + o.Description
			}
			// Host draws a 2-cell selected/unselected radio glyph before the
			// option text, and continuation rows use question-text so the
			// glyph is not repeated on every wrapped line.
			addWrapped(fmt.Sprintf("%s:o:%d:%d", baseID, fi, oi),
				"question-option", "question-text", label, 2)
		}
		if f.Custom {
			addWrapped(fmt.Sprintf("%s:c:%d", baseID, fi),
				"question-custom", "question-text", "Your answer...", 2)
		}
	}
	rows = append(rows, questionBodyRow{
		id: baseID + ":a", kind: "question-actions", text: "[a]nswer  [s]kip",
	})
	return rows
}

func addQuestionBodyRows(ext *externalViewState,
	addLine func(id, kind, text string, actions []map[string]any),
	baseID string, q *externalQuestion) {
	for _, row := range questionBodyRows(ext, baseID, q) {
		addLine(row.id, row.kind, row.text, nil)
	}
}

func questionRecordBaseID(p *externalPart) string {
	if p == nil {
		return ""
	}
	if p.question != nil && p.question.ID != "" {
		return "question-record:" + p.question.ID
	}
	return p.ID
}

func questionRecordRowIDs(ext *externalViewState, p *externalPart) []string {
	if p == nil || p.Type != "question-record" {
		return nil
	}
	baseID := questionRecordBaseID(p)
	body := questionBodyRows(ext, baseID, p.question)
	ids := make([]string, 1, 1+len(body))
	ids[0] = baseID
	for _, row := range body {
		ids = append(ids, row.id)
	}
	return ids
}

func renderExternalPartRows(ext *externalViewState, p *externalPart) []viewRowItem {
	rows := []viewRowItem{}
	addLine := func(id, kind, text string, actions []map[string]any) {
		r := viewRowItem{
			Row: len(rows), ID: id, Kind: kind, Text: text, Actions: actions,
			Cells: []viewCell{{Text: text, Kind: kind, X: 0, Cols: len(text)}},
			Hit:   &viewHitRegion{X: 0, Y: len(rows), Cols: len(text), Rows: 1},
		}
		rows = append(rows, r)
	}
	addMultiline := func(id, kind, prefix string, indent bool, text string, actions []map[string]any) {
		lines := externalMultilineDisplayLines(ext, p, prefix, indent, text)
		for i, display := range lines {
			rid := id
			if len(lines) > 1 {
				rid = fmt.Sprintf("%s:%d", id, i)
			}
			addLine(rid, kind, display, actions)
		}
	}
	if p == nil {
		return rows
	}
	if p.Type == "question-record" {
		status := p.questionStatus
		if status == "" {
			status = "cancelled"
		}
		qid := questionRecordBaseID(p)
		addLine(qid, "question-record",
			"▣ Questions ("+status+")", nil)
		addQuestionBodyRows(ext, addLine, qid, p.question)
		return rows
	}
	mode := externalThinkingMode(ext)
	if p.Type == "reasoning" && mode != "full" {
		return rows
	}
	if p.Type == "synthetic" {
		text := syntheticDisplayText(p)
		if text != "" {
			addLine("part:"+p.ID, "note", text, nil)
		}
		if len(rows) > 0 {
			rows[0].Time = p.Time
		}
		return rows
	}
	if p.Type == "instructions" {
		base := "part:" + p.ID
		summary := instructionsSummaryLines(ext, p)
		details := instructionsDetailLines(ext, p)
		for i, text := range summary {
			if i == 0 {
				addLine(base, "instructions", text, nil)
			} else {
				addLine(fmt.Sprintf("%s:summary:%d", base, i), "note", text,
					nil)
			}
		}
		for i, text := range details {
			rid := base + ":detail"
			if len(details) > 1 {
				rid = fmt.Sprintf("%s:detail:%d", base, i)
			}
			addLine(rid, "note", text, nil)
		}
		if len(rows) > 0 {
			if instructionsHasDetails(p) {
				if externalInstructionsDetailsOpen(ext, p) {
					rows[0].ToolDetails = "open"
				} else {
					rows[0].ToolDetails = "closed"
				}
			}
			rows[0].Time = p.Time
		}
		return rows
	}
	if p.Type == "compaction" {
		base := "part:" + p.ID
		summary := compactionSummaryLines(ext, p)
		details := compactionDetailLines(ext, p)
		for i, text := range summary {
			if i == 0 {
				addLine(base, "compaction", text, nil)
			} else {
				addLine(fmt.Sprintf("%s:summary:%d", base, i), "note", text,
					nil)
			}
		}
		for i, text := range details {
			rid := base + ":detail"
			if len(details) > 1 {
				rid = fmt.Sprintf("%s:detail:%d", base, i)
			}
			addLine(rid, "note", text, nil)
		}
		if len(rows) > 0 {
			if compactionHasDetails(p) {
				if externalCompactionDetailsOpen(ext, p) {
					rows[0].ToolDetails = "open"
				} else {
					rows[0].ToolDetails = "closed"
				}
			}
			rows[0].Time = p.Time
		}
		return rows
	}
	if style, ok := externalMultilineStyleFor(p); ok {
		text := externalMultilineDisplayText(p)
		if externalMarkdownMessageActive(ext, p, text) {
			mdRows := externalMarkdownDisplayRows(
				externalMarkdownMessageRendered(ext, p, text), "")
			for i, mdRow := range mdRows {
				rid := "part:" + p.ID
				if len(mdRows) > 1 {
					rid = rid + ":" + strconv.Itoa(i)
				}
				addLine(rid, style.kind, mdRow.Text, nil)
				rows[len(rows)-1].Spans = mdRow.Spans
				rows[len(rows)-1].Links = mdRow.Links
				rows[len(rows)-1].CodeLang = mdRow.CodeLang
				rows[len(rows)-1].CodeBlock = mdRow.CodeBlock
				rows[len(rows)-1].BlockCols = mdRow.BlockCols
				rows[len(rows)-1].CodePadCols = mdRow.CodePadCols
				rows[len(rows)-1].CodeLabel = mdRow.CodeLabel
			}
		} else {
			addMultiline("part:"+p.ID, style.kind, style.prefix, style.indent, text, nil)
		}
		if externalPartHasMeta(ext, p) {
			addLine("part:"+p.ID+":meta", externalMetaKind(p.Type), "", nil)
			if len(rows) > 0 {
				mr := &rows[len(rows)-1]
				mr.Time = p.Time
				if p.Type == "user" {
					mr.Agent = p.Agent
				} else if p.Type == "text" {
					mr.Model = p.Model
					mr.Variant = p.Variant
				}
			}
		} else if len(rows) > 0 {
			rows[0].Time = p.Time
		}
		return rows
	}
	switch p.Type {
	case "tool":
		if mode == "zen" {
			return rows
		}
		if p.Tool == "subagent" || p.Tool == "task" ||
			p.Tool == "subsession" {
			word := "Task"
			if p.Tool == "subsession" {
				word = "Subsession"
			}
			desc, agent := "", ""
			if in, ok := p.Input.(map[string]any); ok {
				desc = GetStr(in, "description")
				agent = GetStr(in, "agent")
				if agent == "" {
					agent = GetStr(in, "subagent_type")
				}
			}
			if desc == "" {
				desc = p.Description
			}
			if agent == "" {
				agent = "general"
			}
			label := word
			if desc != "" {
				label += ": " + desc
			}
			label += " (" + agent + " agent)"
			status := p.laneStatus
			if status == "" {
				status = p.Status
			}
			label += " " + externalLaneMark(status)
			addLine("part:"+p.ID, "tool", label, nil)
			if len(rows) > 0 {
				rows[0].Time = p.Time
			}
			return rows
		}
		summary := ""
		switch in := p.Input.(type) {
		case map[string]any:
			keys := []string{"filePath", "path", "command", "description", "query"}
			var bits []string
			for _, k := range keys {
				if v := GetStr(in, k); v != "" {
					bits = append(bits, k+"="+v)
				}
			}
			if len(bits) > 0 {
				summary = " " + strings.Join(bits, " ")
			}
		case string:
			if in != "" {
				summary = " " + TruncBytes(in, 80)
			}
		}
		head := p.Tool
		if summary != "" {
			if head != "" {
				head += summary
			} else {
				head = strings.TrimPrefix(summary, " ")
			}
		}
		if head == "" {
			head = "tool"
		}
		if p.Additions > 0 || p.Deletions > 0 {
			head += fmt.Sprintf(" (+%d -%d)", p.Additions, p.Deletions)
		}
		var actions []map[string]any
		if p.Path != "" {
			actions = []map[string]any{openFileAction(p.Path, p.Line)}
			if strings.Contains(head, p.Path) == false {
				head += " file=" + p.Path
				if p.Line > 1 {
					head += ":" + fmt.Sprintf("%d", p.Line)
				}
			}
		}
		head += externalToolMarkSuffix(p.Status, p.Error != "")
		addLine("part:"+p.ID, "tool", head, actions)
		if externalToolHasDetails(p) {
			if externalToolDetailsOpen(ext, p) {
				rows[0].ToolDetails = "open"
			} else {
				rows[0].ToolDetails = "closed"
			}
		}
		if !externalToolDetailsOpen(ext, p) {
			if len(rows) > 0 {
				rows[0].Time = p.Time
			}
			return rows
		}
		for di, dl := range p.Diff {
			dkind := "diff-" + dl.Kind
			if dl.Kind == "" {
				dkind = "diff-context"
			}
			var diffActions []map[string]any
			if p.Path != "" {
				line := dl.Line
				if line < 1 {
					line = p.Line
				}
				if line < 1 {
					line = 1
				}
				diffActions = []map[string]any{openFileAction(p.Path, line)}
			}
			addLine(fmt.Sprintf("part:%s:diff:%d", p.ID, di), dkind, dl.Text, diffActions)
		}
		if p.Output != "" {
			if externalToolOutputMarkdownActive(ext, p, p.Output) {
				mdRows := externalMarkdownDisplayRows(
					externalToolOutputRendered(ext, p, p.Output), "  ")
				for i, mdRow := range mdRows {
					rid := "part:" + p.ID + ":out"
					if len(mdRows) > 1 {
						rid = rid + ":" + strconv.Itoa(i)
					}
					addLine(rid, "tool-output", mdRow.Text, nil)
					rows[len(rows)-1].Spans = mdRow.Spans
					rows[len(rows)-1].Links = mdRow.Links
					rows[len(rows)-1].CodeLang = mdRow.CodeLang
					rows[len(rows)-1].CodeBlock = mdRow.CodeBlock
					rows[len(rows)-1].BlockCols = mdRow.BlockCols
					rows[len(rows)-1].CodePadCols = mdRow.CodePadCols
					rows[len(rows)-1].CodeLabel = mdRow.CodeLabel
				}
			} else {
				addMultiline("part:"+p.ID+":out", "tool-output", "  ", false,
					p.Output, nil)
			}
		}
		if p.Error != "" {
			addMultiline("part:"+p.ID+":err", "error", "  error: ", false, p.Error, nil)
		}
		if isToolErrorPart(p) {
			msg := toolErrorMessage(p)
			if msg == "" {
				msg = "tool failed"
			}
			label := "error"
			if p.Tool != "" {
				label = p.Tool + " error"
			}
			var errActions []map[string]any
			if p.Path != "" {
				errActions = []map[string]any{openFileAction(p.Path, p.Line)}
			} else {
				errActions = []map[string]any{
					withAdapterAction(map[string]any{"op": "focus", "session": ext.SessionID, "label": "Focus session"}, ext),
				}
			}
			addLine("part:"+p.ID+":tool-error", "tool-error", label+": "+msg, errActions)
		}
	}
	if len(rows) > 0 && p.Time != 0 {
		rows[0].Time = p.Time
	}
	return rows
}

// renderExternalTailRows renders permissions/questions/queued/placeholder
// rows plus the trailing status/reattach/error rows (block-local indices).
