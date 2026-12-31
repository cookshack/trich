package logic

import "strings"

func mdLooksLikeMarkdown(text string) bool {
	if text == "" {
		return false
	}
	if strings.HasPrefix(text, "#") || strings.HasPrefix(text, ">") ||
		strings.Contains(text, "`") || strings.Contains(text, "*") ||
		strings.Contains(text, "__") || strings.Contains(text, "~~") ||
		strings.Contains(text, "~~~") || strings.Contains(text, "](") ||
		strings.Contains(text, "![") ||
		strings.Contains(text, "\n#") || strings.Contains(text, "\n> ") ||
		strings.Contains(text, "\n- ") || strings.Contains(text, "\n* ") ||
		strings.Contains(text, "\n+ ") || strings.Contains(text, "\n|") ||
		strings.Contains(text, "\n---") || strings.Contains(text, "\n***") ||
		strings.Contains(text, "\n___") {
		return true
	}
	lines := strings.Split(text, "\n")
	for i, ln := range lines {
		if i+1 < len(lines) && strings.Contains(ln, "|") {
			if _, ok := mdParseDelimiterRow(lines[i+1]); ok {
				return true
			}
		}
		n := 0
		for n < len(ln) && ln[n] >= '0' && ln[n] <= '9' {
			n++
		}
		if n > 0 && n+1 < len(ln) && ln[n] == '.' && ln[n+1] == ' ' {
			return true
		}
		if len(ln) > 0 && (ln[0] == '-' || ln[0] == '*' || ln[0] == '+') &&
			len(ln) > 1 && ln[1] == ' ' {
			return true
		}
	}
	return false
}

func externalMarkdownMessageRendered(ext *externalViewState, p *externalPart,
	text string) *mdRendered {
	width := markdownDefaultWidth
	if ext != nil && ext.wrapCols > 0 {
		width = ext.wrapCols
	}
	if p == nil {
		return mdRenderDocumentFitTables(mdParseDocument(text), width)
	}
	if p.mdDoc == nil || p.mdDocText != text {
		p.mdDoc = mdParseDocument(text)
		p.mdDocText = text
		p.mdRendered = nil
		p.mdRenderedText = ""
		p.mdRenderedWidth = 0
		p.mdWidths = nil
		p.mdWidthOrder = nil
	}
	if p.mdRendered != nil && p.mdRenderedWidth == width &&
		p.mdRenderedText == text {
		return p.mdRendered
	}
	if p.mdWidths != nil {
		if r := p.mdWidths[width]; r != nil {
			p.mdRendered = r
			p.mdRenderedWidth = width
			p.mdRenderedText = text
			return r
		}
	}
	r := mdRenderDocumentFitTables(p.mdDoc, width)
	if p.mdWidths == nil {
		p.mdWidths = make(map[int]*mdRendered, externalMarkdownWidthCacheMax)
	}
	if _, exists := p.mdWidths[width]; !exists {
		if len(p.mdWidthOrder) >= externalMarkdownWidthCacheMax {
			old := p.mdWidthOrder[0]
			p.mdWidthOrder = p.mdWidthOrder[1:]
			delete(p.mdWidths, old)
		}
		p.mdWidthOrder = append(p.mdWidthOrder, width)
	}
	p.mdWidths[width] = r
	p.mdRendered = r
	p.mdRenderedWidth = width
	p.mdRenderedText = text
	return r
}

// A message's parsed Markdown AST is kept across widths, and up to this many
// recent rendered widths per part are cached (cheap back/forth resize/zoom
// toggles reuse layout without reparsing/rerendering).
const externalMarkdownWidthCacheMax = 3

// Large assistant text that is still streaming renders as incremental plain
// wrapped rows (no per-delta Markdown parse/re-render of the whole message);
// turn end or text.ended switches it to full Markdown once. Small live
// messages keep live Markdown formatting.
const streamingMarkdownPlainThreshold = 4096

func externalMarkdownMessageActive(ext *externalViewState, p *externalPart,
	text string) bool {
	if ext == nil || p == nil || p.Type != "text" ||
		ext.wrapCols < markdownMinWidth {
		return false
	}
	if p.appendOnly && len(text) > streamingMarkdownPlainThreshold {
		return false
	}
	if strings.TrimSpace(text) == "" {
		return false
	}
	return mdLooksLikeMarkdown(text)
}

func externalMarkdownRowSpans(rend *mdRendered, line, offset int) []viewRowSpan {
	if rend == nil || line < 0 {
		return nil
	}
	var spans []viewRowSpan
	for _, sp := range rend.Spans {
		if sp.Line != line || sp.End <= sp.Start || sp.Start < 0 {
			continue
		}
		spans = append(spans, viewRowSpan{
			Start: sp.Start + offset, End: sp.End + offset, Style: sp.Style,
		})
	}
	return spans
}

func externalMarkdownRowLinks(rend *mdRendered, line, offset int) []viewRowLink {
	if rend == nil || line < 0 {
		return nil
	}
	var links []viewRowLink
	for _, ln := range rend.Links {
		if ln.Line != line || ln.End <= ln.Start || ln.Start < 0 || ln.Href == "" {
			continue
		}
		kind := ln.Kind
		if kind == "" {
			kind, _ = mdLinkKind(ln.Href)
		}
		links = append(links, viewRowLink{
			Start: ln.Start + offset, End: ln.End + offset,
			Href: ln.Href, Kind: kind, Text: ln.Text,
		})
	}
	return links
}

func externalMarkdownRowCodeLang(rend *mdRendered, line int) string {
	if rend == nil || line < 0 {
		return ""
	}
	for _, cb := range rend.CodeBlocks {
		if line >= cb.StartLine && line < cb.EndLine {
			return cb.Lang
		}
	}
	return ""
}

type externalMarkdownDisplayRow struct {
	Text        string
	Spans       []viewRowSpan
	Links       []viewRowLink
	CodeLang    string
	CodeBlock   bool
	BlockCols   int
	CodePadCols int
	CodeLabel   string
}

// externalMarkdownDisplayRows turns a parsed/render Markdown document into
// transcript rows. The first line of each fenced code block carries the
// uppercase language label metadata so the host can overlay it right-aligned
// on that code line instead of consuming an extra transcript row.
func externalMarkdownDisplayRows(rend *mdRendered, prefix string) []externalMarkdownDisplayRow {
	if rend == nil {
		return nil
	}
	maxWidth := 0
	for _, line := range rend.Lines {
		if w := mdStringWidth(line); w > maxWidth {
			maxWidth = w
		}
	}
	startLang := make(map[int]string)
	inCode := make(map[int]bool)
	codePad := make(map[int]int)
	for _, cb := range rend.CodeBlocks {
		if lang := strings.TrimSpace(cb.Lang); lang != "" {
			startLang[cb.StartLine] = strings.ToUpper(lang)
		}
		for line := cb.StartLine; line < cb.EndLine; line++ {
			inCode[line] = true
			codePad[line] = cb.PadCols
		}
	}
	offset := len(prefix)
	blockCols := offset + maxWidth
	out := make([]externalMarkdownDisplayRow, 0, len(rend.Lines))
	for i, line := range rend.Lines {
		rowBlockCols := 0
		rowPadCols := 0
		if inCode[i] {
			rowBlockCols = blockCols
			rowPadCols = codePad[i]
		}
		out = append(out, externalMarkdownDisplayRow{
			Text:        prefix + line,
			Spans:       externalMarkdownRowSpans(rend, i, offset),
			Links:       externalMarkdownRowLinks(rend, i, offset),
			CodeLang:    externalMarkdownRowCodeLang(rend, i),
			CodeBlock:   inCode[i],
			BlockCols:   rowBlockCols,
			CodePadCols: rowPadCols,
			CodeLabel:   startLang[i],
		})
	}
	return out
}

func externalToolOutputMarkdownActive(ext *externalViewState, p *externalPart,
	text string) bool {
	if ext == nil || p == nil || p.Type != "tool" ||
		ext.wrapCols < markdownMinWidth+2 {
		return false
	}
	switch strings.ToLower(p.Tool) {
	case "webfetch", "web_fetch", "websearch", "web_search":
	default:
		return false
	}
	return mdLooksLikeMarkdown(text)
}

func externalToolOutputRendered(ext *externalViewState, p *externalPart,
	text string) *mdRendered {
	width := markdownDefaultWidth
	if ext != nil && ext.wrapCols > 2 {
		width = ext.wrapCols - 2
	}
	return mdRenderDocumentFitTables(mdParseDocument(text), width)
}

func externalToolOutputCount(ext *externalViewState, p *externalPart) int {
	if p == nil || p.Output == "" {
		return 0
	}
	if externalToolOutputMarkdownActive(ext, p, p.Output) {
		return len(externalToolOutputRendered(ext, p, p.Output).Lines)
	}
	return externalMultilineCount(p.Output)
}

func externalMultilineDisplayLines(ext *externalViewState, p *externalPart,
	prefix string, indent bool, text string) []string {
	if externalMarkdownMessageActive(ext, p, text) {
		rows := externalMarkdownDisplayRows(
			externalMarkdownMessageRendered(ext, p, text), prefix)
		lines := make([]string, len(rows))
		for i := range rows {
			lines[i] = rows[i].Text
		}
		return lines
	}
	rawLines := splitNormalizedLines(text)
	out := make([]string, 0, len(rawLines))
	wrap := externalPartWrapsMessage(ext, p)
	for i, raw := range rawLines {
		display := externalMultilineLine(prefix, indent, i, raw)
		if wrap {
			out = append(out, wrapExternalMessageLine(display, ext.wrapCols)...)
		} else {
			out = append(out, display)
		}
	}
	return out
}

// externalMultilineDisplayCount returns exactly the row count produced by
// externalMultilineDisplayLines without allocating the rendered strings.
func externalMultilineDisplayCount(ext *externalViewState, p *externalPart,
	prefix string, indent bool, text string) int {
	if externalMarkdownMessageActive(ext, p, text) {
		return len(externalMarkdownMessageRendered(ext, p, text).Lines)
	}
	rawLines := splitNormalizedLines(text)
	wrap := externalPartWrapsMessage(ext, p)
	n := 0
	for i, raw := range rawLines {
		display := externalMultilineLine(prefix, indent, i, raw)
		if wrap {
			n += wrapExternalMessageLineCount(display, ext.wrapCols)
		} else {
			n++
		}
	}
	if n < 1 {
		return 1
	}
	return n
}
