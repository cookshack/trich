package logic

import (
	"bytes"
	"fmt"
	"os"
	"sort"
)

/* ------------------------------------------------------------------------- */
/* Error reporting */

func reportError(file string, line, col int, code, message string) {
	fmt.Fprintf(os.Stderr, "%s:%d:%d: error[%s]: %s\n", file, line, col, code, message)
}

/* ------------------------------------------------------------------------- */
/* Canonical state builder */

func slicePoint(core *SliceCore) int {
	b := curBuf(core)
	if b == nil {
		return 0
	}
	return b.Point
}

func sliceHasMark(core *SliceCore) bool {
	b := curBuf(core)
	return b != nil && b.HasMark
}

func sliceMark(core *SliceCore) int {
	b := curBuf(core)
	if b == nil {
		return 0
	}
	return b.Mark
}

func sliceCurrentName(core *SliceCore) string {
	b := curBuf(core)
	if b == nil {
		return ""
	}
	return b.Name
}

func sliceCurrentText(core *SliceCore) string {
	b := curBuf(core)
	if b == nil {
		return ""
	}
	return b.text()
}

func sliceCurrentModified(core *SliceCore) bool {
	b := curBuf(core)
	return b != nil && b.Modified
}

func buildState(core *SliceCore) *SxNode {
	root := sxList()
	nb := len(core.Buffers)
	order := make([]int, nb)
	for i := 0; i < nb; i++ {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return core.Buffers[order[i]].Name < core.Buffers[order[j]].Name
	})
	cur := core.Current
	cols := core.Cols
	rows := core.Rows
	paneH := rows - 1
	if rows <= 1 {
		paneH = 1
	}

	sxAddAtom(root, "state")
	rec := sxList()
	sxAddAtom(rec, "version")
	sxAddInt(rec, 0)
	sxAppend(root, rec)

	for _, idx := range order {
		b := core.Buffers[idx]
		rec = sxList()
		sxAddAtom(rec, "buffer")
		sxAddString(rec, b.Name)
		f := sxList()
		sxAddAtom(f, "id")
		sxAddInt(f, b.ID)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "mode")
		sxAddString(f, b.Mode)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "modified")
		sxAddInt(f, boolInt(b.Modified))
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "text")
		sxAddString(f, b.text())
		sxAppend(rec, f)
		sxAppend(root, rec)
	}

	rec = sxList()
	sxAddAtom(rec, "tab")
	{
		f := sxList()
		sxAddAtom(f, "id")
		sxAddInt(f, 1)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "active")
		sxAddInt(f, 1)
		sxAppend(rec, f)
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "pane")
	{
		f := sxList()
		sxAddAtom(f, "id")
		sxAddInt(f, 1)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "tab")
		sxAddInt(f, 1)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "buffer")
		if cur >= 0 && cur < nb {
			sxAddString(f, sliceCurrentName(core))
		} else {
			sxAddAtom(f, "none")
		}
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "active")
		sxAddInt(f, 1)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "point")
		sxAddInt(f, slicePoint(core))
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "mark")
		if sliceHasMark(core) {
			sxAddInt(f, sliceMark(core))
		} else {
			sxAddAtom(f, "nil")
		}
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "scroll")
		sxAddInt(f, 0)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "rect")
		sxAddInt(f, 0)
		sxAddInt(f, 0)
		sxAddInt(f, cols)
		sxAddInt(f, paneH)
		sxAppend(rec, f)
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "prompt")
	{
		f := sxList()
		sxAddAtom(f, "id")
		sxAddInt(f, 1)
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "kind")
		if core.PromptActive {
			sxAddString(f, core.PromptKind)
		} else {
			sxAddString(f, "minibuffer")
		}
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "text")
		if core.PromptActive {
			sxAddString(f, core.PromptText)
		} else {
			sxAddString(f, "")
		}
		sxAppend(rec, f)
		f = sxList()
		sxAddAtom(f, "active")
		sxAddInt(f, boolInt(core.PromptActive))
		sxAppend(rec, f)
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "option")
	sxAddString(rec, "mode-line")
	sxAddString(rec, "1")
	sxAppend(root, rec)
	rec = sxList()
	sxAddAtom(rec, "option")
	sxAddString(rec, "tab-width")
	sxAddString(rec, "4")
	sxAppend(root, rec)

	return root
}

/* ------------------------------------------------------------------------- */
/* Canonical frame builder */

func utf8CpNext(s string, length, pos int) int {
	if pos >= length {
		return length
	}
	pos++
	for pos < length && (s[pos]&0xc0) == 0x80 {
		pos++
	}
	return pos
}

func rowBuild(src string, attr byte, cols int) (string, string) {
	var text []byte
	attrs := make([]byte, 0, cols)
	pos := 0
	count := 0
	for pos < len(src) && count < cols {
		next := utf8CpNext(src, len(src), pos)
		text = append(text, src[pos:next]...)
		attrs = append(attrs, attr)
		count++
		pos = next
	}
	for count < cols {
		text = append(text, ' ')
		attrs = append(attrs, attr)
		count++
	}
	return string(text), string(attrs)
}

func lineSlice(text string, lineIndex int) string {
	starts := buildLineStarts(text)
	if lineIndex < 0 {
		lineIndex = 0
	}
	if lineIndex >= len(starts) {
		return ""
	}
	start := starts[lineIndex]
	end := len(text)
	if lineIndex+1 < len(starts) {
		end = starts[lineIndex+1] - 1
	}
	if start > len(text) {
		start = len(text)
	}
	if end < start {
		end = start
	}
	return text[start:end]
}

func cursorPosition(core *SliceCore, cols, bufferH int) (int, int) {
	b := curBuf(core)
	if b == nil {
		return 0, 0
	}
	line, col := b.pointLineCol(b.Point)
	y := line
	if y >= bufferH {
		y = bufferH - 1
	}
	if y < 0 {
		y = 0
	}
	x := col
	if x >= cols {
		x = cols - 1
	}
	if x < 0 {
		x = 0
	}
	return x, y
}

func buildFrame(core *SliceCore) *SxNode {
	root := sxList()
	cols := core.Cols
	rows := core.Rows
	bufferH := rows - 1
	if rows <= 1 {
		bufferH = 1
	}
	statusY := rows - 1
	if rows <= 1 {
		statusY = 0
	}
	curName := sliceCurrentName(core)
	haveBuf := core.Current >= 0 && core.Current < len(core.Buffers)
	hitW := cols
	if cols >= 5 {
		hitW = 5
	}
	if hitW < 1 {
		hitW = 1
	}
	statusW := cols
	if cols >= 7 {
		statusW = 7
	}
	if statusW < 1 {
		statusW = 1
	}
	cx, cy := cursorPosition(core, cols, bufferH)

	sxAddAtom(root, "frame")
	rec := sxList()
	sxAddAtom(rec, "version")
	sxAddInt(rec, 0)
	sxAppend(root, rec)
	rec = sxList()
	sxAddAtom(rec, "frame-id")
	sxAddInt(rec, 0)
	sxAppend(root, rec)
	rec = sxList()
	sxAddAtom(rec, "size")
	sxAddInt(rec, cols)
	sxAddInt(rec, rows)
	sxAppend(root, rec)
	rec = sxList()
	sxAddAtom(rec, "cursor")
	sxAddInt(rec, cx)
	sxAddInt(rec, cy)
	sxAppend(root, rec)
	rec = sxList()
	sxAddAtom(rec, "scroll")
	sxAddInt(rec, 0)
	sxAddInt(rec, 0)
	sxAppend(root, rec)

	styles := []struct {
		code, name, fg, bg, flags string
	}{
		{"0", "default", "default", "default", "-"},
		{"1", "emph", "emph", "default", "-"},
		{"2", "status", "default", "fill", "-"},
	}
	for _, st := range styles {
		rec = sxList()
		sxAddAtom(rec, "style")
		sxAddAtom(rec, st.code)
		sxAddString(rec, st.name)
		sxAddString(rec, st.fg)
		sxAddString(rec, st.bg)
		sxAddString(rec, st.flags)
		sxAppend(root, rec)
	}

	rec = sxList()
	sxAddAtom(rec, "layout")
	sxAddAtom(rec, "pane")
	sxAddInt(rec, 1)
	{
		r := sxList()
		sxAddAtom(r, "rect")
		sxAddInt(r, 0)
		sxAddInt(r, 0)
		sxAddInt(r, cols)
		sxAddInt(r, bufferH)
		sxAppend(rec, r)
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "layout")
	sxAddAtom(rec, "status")
	sxAddInt(rec, 0)
	{
		r := sxList()
		sxAddAtom(r, "rect")
		sxAddInt(r, 0)
		sxAddInt(r, statusY)
		sxAddInt(r, cols)
		sxAddInt(r, 1)
		sxAppend(rec, r)
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "widget")
	sxAddInt(rec, 1)
	if haveBuf {
		sxAddString(rec, fmt.Sprintf("buffer:%s", curName))
	} else {
		sxAddString(rec, "buffer:empty")
	}
	{
		r := sxList()
		sxAddAtom(r, "rect")
		sxAddInt(r, 0)
		sxAddInt(r, 0)
		sxAddInt(r, cols)
		sxAddInt(r, bufferH)
		sxAppend(rec, r)
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "widget")
	sxAddInt(rec, 2)
	sxAddString(rec, "status-line")
	{
		r := sxList()
		sxAddAtom(r, "rect")
		sxAddInt(r, 0)
		sxAddInt(r, statusY)
		sxAddInt(r, cols)
		sxAddInt(r, 1)
		sxAppend(rec, r)
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "hit")
	sxAddInt(rec, 1)
	{
		r := sxList()
		sxAddAtom(r, "rect")
		sxAddInt(r, 0)
		sxAddInt(r, 0)
		sxAddInt(r, hitW)
		sxAddInt(r, 1)
		sxAppend(rec, r)
	}
	sxAddInt(rec, 1)
	sxAddString(rec, "place-cursor")
	if haveBuf {
		sxAddString(rec, curName)
	} else {
		sxAddString(rec, "")
	}
	sxAppend(root, rec)

	rec = sxList()
	sxAddAtom(rec, "hit")
	sxAddInt(rec, 2)
	{
		r := sxList()
		sxAddAtom(r, "rect")
		sxAddInt(r, 0)
		sxAddInt(r, statusY)
		sxAddInt(r, statusW)
		sxAddInt(r, 1)
		sxAppend(rec, r)
	}
	sxAddInt(rec, 2)
	sxAddString(rec, "run")
	sxAddString(rec, "status")
	sxAppend(root, rec)

	for i := 0; i < rows; i++ {
		var text, attrs string
		if rows == 1 || i == statusY {
			var status string
			if core.Echo != "" {
				status = fmt.Sprintf("echo: %s", core.Echo)
			} else if haveBuf {
				status = fmt.Sprintf("status: %s", curName)
			} else {
				status = "status: (no buffer)"
			}
			text, attrs = rowBuild(status, '2', cols)
		} else {
			line := ""
			if haveBuf {
				line = curBuf(core).lineSlice(i)
			}
			text, attrs = rowBuild(line, '0', cols)
		}
		rec = sxList()
		sxAddAtom(rec, "row")
		sxAddInt(rec, i)
		sxAddString(rec, text)
		sxAddString(rec, attrs)
		sxAppend(root, rec)
	}
	return root
}

/* ------------------------------------------------------------------------- */
/* Trace step builder */

func valueNode(v Value) *SxNode {
	switch v.Kind {
	case ValueString:
		return sxString(v.S)
	case ValueInt:
		return sxInt(v.I)
	default:
		return sxAtom(v.S)
	}
}

func buildStep(seq int, eventNode *SxNode, res *SliceResult) *SxNode {
	step := sxList()
	sxAddAtom(step, "step")

	node := sxList()
	sxAddAtom(node, "seq")
	sxAddInt(node, seq)
	sxAppend(step, node)

	node = sxList()
	sxAddAtom(node, "input")
	if eventNode != nil {
		for _, item := range eventNode.Items {
			sxAppend(node, sxClone(item))
		}
	}
	sxAppend(step, node)

	node = sxList()
	sxAddAtom(node, "command")
	sxAddString(node, res.Command)
	sxAppend(step, node)

	for _, e := range res.Effects {
		node = sxList()
		sxAddAtom(node, "effect")
		sxAddString(node, e.Name)
		for _, arg := range e.Args {
			sxAppend(node, valueNode(arg))
		}
		sxAppend(step, node)
	}
	for _, d := range res.Diffs {
		node = sxList()
		sxAddAtom(node, "diff")
		sxAddString(node, d.Key)
		sxAppend(node, valueNode(d.Old))
		sxAppend(node, valueNode(d.New))
		sxAppend(step, node)
	}
	return step
}

func writeAstFile(path string, root *SxNode) bool {
	mkdirParentOf(path)
	data := sxPrintCanonical(root)
	return os.WriteFile(path, data, 0666) == nil
}

/* ------------------------------------------------------------------------- */
/* Expectation evaluation */

func escapePreview(src []byte) string {
	dstSize := len(src)*2 + 8
	var out []byte
	for i := 0; i < len(src) && len(out)+2 < dstSize; i++ {
		ch := src[i]
		switch {
		case ch == '\n':
			if len(out)+3 >= dstSize {
				return string(out)
			}
			out = append(out, '\\', 'n')
		case ch == '\r':
			if len(out)+3 >= dstSize {
				return string(out)
			}
			out = append(out, '\\', 'r')
		case ch == '\t':
			if len(out)+3 >= dstSize {
				return string(out)
			}
			out = append(out, '\\', 't')
		case ch < 0x20:
			if len(out)+7 >= dstSize {
				return string(out)
			}
			out = append(out, fmt.Sprintf("\\u%04x", int(ch))...)
		default:
			out = append(out, ch)
		}
	}
	return string(out)
}

func checkPredicate(actual []byte, pred *SxNode, allowExists, exists bool) (bool, bool, string) {
	if pred == nil || pred.Kind != SXList {
		return false, false, "predicate must be a list"
	}
	kind, ok := sxHeadOK(pred)
	if !ok {
		return false, false, "predicate has no head"
	}
	if allowExists && kind == "exists" {
		if !exists {
			return true, false, "file does not exist"
		}
		return true, true, ""
	}
	if kind != "contains" && kind != "equals" {
		return false, false, "predicate must be contains or equals"
	}
	if len(pred.Items) != 2 || !sxIsString(pred.Items[1]) {
		return false, false, "predicate needs one string argument"
	}
	expected := pred.Items[1].Value
	expBytes := []byte(cstr(expected))
	okPred := false
	if kind == "equals" {
		okPred = len(actual) == len(expBytes) && bytes.Equal(actual, expBytes)
	} else {
		haystack := actual
		if idx := bytes.IndexByte(haystack, 0); idx >= 0 {
			haystack = haystack[:idx]
		}
		okPred = bytes.Contains(haystack, expBytes)
	}
	if !okPred {
		want := escapePreview([]byte(cstr(expected)))
		preview := escapePreview(actual)
		detail := fmt.Sprintf("%s check failed: expected \"%s\", got \"%s\"",
			kind, want, preview)
		return true, false, TruncBytes(detail, 511)
	}
	return true, true, ""
}

func evaluateExpectation(core *SliceCore, work string, node *SxNode, file string, failCount *int) bool {
	if node == nil || node.Kind != SXList {
		line, col := 1, 1
		if node != nil {
			line, col = node.Line, node.Col
		}
		reportError(file, line, col, "REPLAY_EXPECT_FAILED", "expectation must be a list")
		(*failCount)++
		return false
	}
	head, headOK := sxHeadOK(node)
	if headOK && head == "buffer" {
		if len(node.Items) != 3 || !sxIsString(node.Items[1]) {
			reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED",
				"buffer expectation is (buffer \"<name>\" (contains|equals \"<text>\"))")
			(*failCount)++
			return false
		}
		name := node.Items[1].Value
		actual := ""
		found := false
		for _, b := range core.Buffers {
			if b.Name == name {
				actual = b.text()
				found = true
				break
			}
		}
		if !found {
			msg := TruncBytes(fmt.Sprintf("buffer \"%s\" is not open", name), 255)
			reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED", msg)
			(*failCount)++
			return false
		}
		valid, ok, detail := checkPredicate([]byte(cstr(actual)), node.Items[2], false, true)
		if !valid {
			reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED", detail)
			(*failCount)++
			return false
		}
		if !ok {
			msg := TruncBytes(fmt.Sprintf("buffer \"%s\" %s", name, detail), 767)
			reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED", msg)
			(*failCount)++
			return false
		}
		return true
	}
	if headOK && head == "file" {
		if len(node.Items) != 3 || !sxIsString(node.Items[1]) ||
			!sliceSafeRelPath(node.Items[1].Value) {
			reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED",
				"file expectation is (file \"<path>\" (exists|contains|equals ...))")
			(*failCount)++
			return false
		}
		path := node.Items[1].Value
		full := joinRel(work, path)
		content, exists := readFileAbs(full)
		var actual []byte
		if exists {
			actual = []byte(content)
		}
		valid, ok, detail := checkPredicate(actual, node.Items[2], true, exists)
		if !valid {
			reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED", detail)
			(*failCount)++
			return false
		}
		if !ok {
			msg := TruncBytes(fmt.Sprintf("file \"%s\" %s", path, detail), 767)
			reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED", msg)
			(*failCount)++
			return false
		}
		return true
	}
	reportError(file, node.Line, node.Col, "REPLAY_EXPECT_FAILED", "unknown expectation")
	(*failCount)++
	return false
}

/* ------------------------------------------------------------------------- */
/* Scenario runner */

type ScenarioOptions struct {
	ScenarioPath string
	WorkArg      *string
	StateArg     *string
	FrameArg     *string
	TraceArg     *string
	EmitDefaults bool
}

func ScenarioRun(opt *ScenarioOptions) int {
	forms, parseErr, errLine, errCol := sxParseFile(opt.ScenarioPath)
	if parseErr != "" {
		reportError(opt.ScenarioPath, errLine, errCol, "E_PARSE", parseErr)
		return 1
	}
	if len(forms) != 1 || forms[0].Kind != SXList {
		reportError(opt.ScenarioPath, 1, 1, "E_SCENARIO_SCHEMA",
			"expected one (scenario ...) root")
		return 1
	}
	rootHead, _ := sxHeadOK(forms[0])
	if rootHead != "scenario" {
		reportError(opt.ScenarioPath, 1, 1, "E_SCENARIO_SCHEMA",
			"expected one (scenario ...) root")
		return 1
	}
	root := forms[0]
	if len(root.Items) < 3 || !sxIsString(root.Items[1]) ||
		!sxIsList(root.Items[2]) || len(root.Items[2].Items) != 2 ||
		!sxIsAtom(root.Items[2].Items[0], "version") ||
		!sxIsAtom(root.Items[2].Items[1], "0") {
		reportError(opt.ScenarioPath, root.Line, root.Col, "E_SCENARIO_SCHEMA",
			"scenario must start with name and (version 0)")
		return 1
	}
	name := root.Items[1].Value

	work, tempWork, err := workInit(opt.WorkArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: cannot create temp workspace: %s\n",
			StrerrorLike(err))
		return 1
	}
	defer workCleanup(work, tempWork)

	var statePath, framePath, tracePath *string
	if opt.StateArg != nil {
		s := *opt.StateArg
		statePath = &s
	} else if opt.EmitDefaults {
		s := name + ".state"
		statePath = &s
	}
	if opt.FrameArg != nil {
		s := *opt.FrameArg
		framePath = &s
	} else if opt.EmitDefaults {
		s := name + ".frame"
		framePath = &s
	}
	if opt.TraceArg != nil {
		s := *opt.TraceArg
		tracePath = &s
	} else if opt.EmitDefaults {
		s := name + ".trace"
		tracePath = &s
	}

	core := sliceNew(work)
	var res SliceResult

	var traceRoot *SxNode
	if tracePath != nil {
		traceRoot = sxList()
		sxAddAtom(traceRoot, "trace")
		v := sxList()
		sxAddAtom(v, "version")
		sxAddInt(v, 0)
		sxAppend(traceRoot, v)
		s := sxList()
		sxAddAtom(s, "scenario")
		sxAddString(s, name)
		sxAppend(traceRoot, s)
	}

	var expectNodes []*SxNode
	seq := 0
	eventCount := 0
	failCount := 0

	for i := 3; i < len(root.Items); i++ {
		rec := root.Items[i]
		head, ok := sxHeadOK(rec)
		if !ok {
			continue
		}
		if head == "description" || head == "env" {
			continue
		}
		if head == "fixture" {
			if len(rec.Items) != 4 || !sxIsAtom(rec.Items[1], "file") ||
				!sxIsString(rec.Items[2]) || !sxIsString(rec.Items[3]) {
				reportError(opt.ScenarioPath, rec.Line, rec.Col, "E_SCENARIO_SCHEMA",
					"fixture form is (fixture file \"<path>\" \"<content>\")")
				return 1
			}
			rel := rec.Items[2].Value
			content := rec.Items[3].Value
			if !sliceSafeRelPath(rel) {
				reportError(opt.ScenarioPath, rec.Items[2].Line, rec.Items[2].Col,
					"E_SCENARIO_PATH", "fixture path must be relative without ..")
				return 1
			}
			full := joinRel(work, rel)
			if writeAbs(full, content) != nil {
				reportError(opt.ScenarioPath, rec.Line, rec.Col, "E_IO",
					"cannot write fixture file")
				return 1
			}
			continue
		}
		if head == "events" {
			for j := 1; j < len(rec.Items); j++ {
				evNode := rec.Items[j]
				ev, evErr := eventFromNode(evNode)
				if evErr != "" {
					reportError(opt.ScenarioPath, evNode.Line, evNode.Col,
						"E_SCENARIO_EVENT", TruncBytes(evErr, 255))
					return 1
				}
				seq++
				eventCount++
				if !sliceApply(core, ev, &res) {
					reportError(opt.ScenarioPath, evNode.Line, evNode.Col,
						"REPLAY_EVENT_FAILED", res.Error)
					return 1
				}
				if traceRoot != nil {
					step := buildStep(seq, evNode, &res)
					sxAppend(traceRoot, step)
				}
				if core.Quit {
					break
				}
			}
			continue
		}
		if head == "expect" {
			for j := 1; j < len(rec.Items); j++ {
				expectNodes = append(expectNodes, rec.Items[j])
			}
			continue
		}
	}

	if tracePath != nil && !writeAstFile(*tracePath, traceRoot) {
		reportError(opt.ScenarioPath, 1, 1, "E_IO", "cannot write trace file")
		return 1
	}
	if statePath != nil {
		stateRoot := buildState(core)
		if !writeAstFile(*statePath, stateRoot) {
			reportError(opt.ScenarioPath, 1, 1, "E_IO", "cannot write state file")
			return 1
		}
	}
	if framePath != nil {
		frameRoot := buildFrame(core)
		if !writeAstFile(*framePath, frameRoot) {
			reportError(opt.ScenarioPath, 1, 1, "E_IO", "cannot write frame file")
			return 1
		}
	}

	if len(expectNodes) == 0 {
		reportError(opt.ScenarioPath, root.Line, root.Col, "E_SCENARIO_SCHEMA",
			"missing expect section")
		return 1
	}
	for _, node := range expectNodes {
		evaluateExpectation(core, work, node, opt.ScenarioPath, &failCount)
	}

	if failCount == 0 {
		fmt.Printf("PASS %s events=%d expectations=%d\n", name, eventCount, len(expectNodes))
		return 0
	}
	fmt.Fprintf(os.Stderr, "FAIL %s expectations_failed=%d\n", name, failCount)
	return 1
}
