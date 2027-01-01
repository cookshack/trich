package trichcontract

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Go port of contracts/validate.mjs (schema validation for trich text
// contracts v0). The Node implementation remains the parity reference/oracle.

var Formats = []string{"scenario", "state", "frame", "trace"}

type formatExt struct {
	Ext    string
	Format string
}

var formatByExtOrdered = []formatExt{
	{".scn", "scenario"},
	{".state", "state"},
	{".frame", "frame"},
	{".trace", "trace"},
}

var (
	relPathBadSegmentRe = regexp.MustCompile(`(^|/)\.\.(/|$)`)
	nameRe              = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	keySeqRe            = regexp.MustCompile(`^\S+( \S+)*$`)
	envKeyRe            = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	optionKeyRe         = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	styleCodeRe         = regexp.MustCompile(`^[0-9a-z]$`)
	sensitiveKeyRe      = regexp.MustCompile(`(?i)(secret|token|password|passwd|credential|api[-_]?key|private[-_]?key|authorization)`)
	homePathRe          = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])/(?:home|Users)/[^/\s"']+`)
	secretValueRes      = []*regexp.Regexp{
		regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{10,}\b`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}\b`),
		regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
		regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/-]{12,}\b`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
	}
	intRe           = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)
	scalarAtomRe    = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)
	whitespaceRe    = regexp.MustCompile(`\s`)
	flagSet         = map[string]bool{"bold": true, "italic": true, "underline": true, "reverse": true, "dim": true}
	layoutKindOrder = []string{"pane", "status", "prompt", "overlay"}
	layoutKindSet   = map[string]bool{"pane": true, "status": true, "prompt": true, "overlay": true}
	promptKindOrder = []string{"minibuffer", "yn", "ask", "search", "overlay"}
	promptKindSet   = map[string]bool{"minibuffer": true, "yn": true, "ask": true, "search": true, "overlay": true}
)

const (
	nameReSource      = "/^[A-Za-z0-9._-]+$/"
	envKeyReSource    = "/^[A-Z_][A-Z0-9_]*$/"
	optionKeyReSource = "/^[A-Za-z0-9._-]+$/"
)

type ValidationError struct {
	File    string
	Line    int
	Col     int
	Code    string
	Message string
}

func (e ValidationError) format() string {
	return e.File + ":" + strconv.Itoa(e.Line) + ":" + strconv.Itoa(e.Col) + ": error[" + e.Code + "]: " + e.Message
}

func DetectFormat(path string) string {
	for _, entry := range formatByExtOrdered {
		if strings.HasSuffix(path, entry.Ext) {
			return entry.Format
		}
	}
	return ""
}

func headOf(node *Node) (string, bool) {
	if node != nil && node.Kind == KindList && len(node.Items) > 0 && node.Items[0] != nil && node.Items[0].Kind == KindAtom {
		return node.Items[0].Value, true
	}
	return "", false
}

func kindName(node *Node) string {
	if node == nil {
		return "null"
	}
	switch node.Kind {
	case KindAtom:
		return "atom"
	case KindString:
		return "string"
	case KindList:
		return "list"
	}
	return "null"
}

func headText(node *Node) string {
	if head, ok := headOf(node); ok {
		return JSONString(head)
	}
	return "null"
}

func nodePos(node *Node) (int, int) {
	if node == nil {
		return 1, 1
	}
	line, col := node.Line, node.Col
	if line == 0 {
		line = 1
	}
	if col == 0 {
		col = 1
	}
	return line, col
}

type validationCtx struct {
	file   string
	errors []ValidationError
}

func (ctx *validationCtx) push(node *Node, code, message string) {
	line, col := nodePos(node)
	ctx.errors = append(ctx.errors, ValidationError{File: ctx.file, Line: line, Col: col, Code: code, Message: message})
}

func (ctx *validationCtx) pushAt(line, col int, code, message string) {
	if line <= 0 {
		line = 1
	}
	if col <= 0 {
		col = 1
	}
	ctx.errors = append(ctx.errors, ValidationError{File: ctx.file, Line: line, Col: col, Code: code, Message: message})
}

func isBoolNode(node *Node) bool {
	return node != nil && node.Kind == KindAtom && (node.Value == "0" || node.Value == "1")
}

func scalarEqual(a, b *Node) bool {
	return a != nil && b != nil && a.Kind == b.Kind && a.Value == b.Value
}

func isScalar(node *Node) bool {
	return node != nil && (node.Kind == KindAtom || node.Kind == KindString)
}

func codepointLength(value string) int {
	return utf8.RuneCountInString(value)
}

func jsNumberText(v float64) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func validateVersion(ctx *validationCtx, node *Node, format, expectedAt string) {
	if node == nil || node.Kind != KindList || !func() bool { h, ok := headOf(node); return ok && h == "version" }() {
		line, col := nodePos(node)
		ctx.pushAt(line, col, "E_VERSION", "expected (version 0) at "+expectedAt)
		return
	}
	if len(node.Items) != 2 || node.Items[1] == nil || node.Items[1].Kind != KindAtom || !intRe.MatchString(node.Items[1].Value) {
		ctx.push(node, "E_VERSION", "version must be an integer, e.g. (version 0)")
		return
	}
	num, _ := strconv.ParseFloat(node.Items[1].Value, 64)
	supported := []int{0}
	isSupported := false
	for _, v := range supported {
		if num == float64(v) {
			isSupported = true
		}
	}
	if !isSupported {
		ctx.push(node, "E_VERSION", "unsupported "+format+" version "+jsNumberText(num)+"; supported: 0")
	}
}

// ValidateText validates a contract document in the given format.
func ValidateText(text, format, file string) []ValidationError {
	forms, perr := ParseSexpr(text)
	if perr != nil {
		return []ValidationError{{File: file, Line: perr.Line, Col: perr.Col, Code: perr.Code, Message: perr.Message}}
	}
	if len(forms) == 0 {
		return []ValidationError{{File: file, Line: 1, Col: 1, Code: "E_PARSE_EMPTY", Message: "empty document"}}
	}
	ctx := &validationCtx{file: file}
	if len(forms) > 1 {
		extra := forms[1]
		line, col := nodePos(extra)
		ctx.pushAt(line, col, "E_PARSE_TOPLEVEL", "expected one top-level form, found "+strconv.Itoa(len(forms)))
	}
	root := forms[0]
	expectedHead := format
	head, hasHead := headOf(root)
	if root.Kind != KindList || !hasHead || head != expectedHead {
		got := kindName(root)
		if hasHead {
			got = head
		}
		ctx.push(root, "E_FORMAT_ROOT", "expected ("+expectedHead+" ...) root, got "+got)
		return ctx.errors
	}
	switch format {
	case "scenario":
		validateScenario(root, ctx)
	case "state":
		validateState(root, ctx)
	case "frame":
		validateFrame(root, ctx)
	case "trace":
		validateTrace(root, ctx)
	}
	scanRedaction(root, ctx)
	sort.SliceStable(ctx.errors, func(i, j int) bool {
		a, b := ctx.errors[i], ctx.errors[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		return a.Code < b.Code
	})
	return ctx.errors
}

func requireString(ctx *validationCtx, node *Node, code, label string) *Node {
	if node == nil || node.Kind != KindString {
		ctx.push(node, code, label+" must be a string")
		return nil
	}
	return node
}

type intOpts struct {
	hasMin bool
	min    int64
	hasMax bool
	max    int64
}

func requireInt(ctx *validationCtx, node *Node, code, label string, opts intOpts) (int64, bool) {
	if node == nil || node.Kind != KindAtom || !intRe.MatchString(node.Value) {
		ctx.push(node, code, label+" must be an integer")
		return 0, false
	}
	f, err := strconv.ParseFloat(node.Value, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) || math.Abs(f) > 9007199254740991 || math.Trunc(f) != f {
		ctx.push(node, code, label+" is out of range")
		return 0, false
	}
	n := int64(f)
	if opts.hasMin && n < opts.min {
		ctx.push(node, code, label+" must be >= "+strconv.FormatInt(opts.min, 10)+", got "+strconv.FormatInt(n, 10))
		return 0, false
	}
	if opts.hasMax && n > opts.max {
		ctx.push(node, code, label+" must be <= "+strconv.FormatInt(opts.max, 10)+", got "+strconv.FormatInt(n, 10))
		return 0, false
	}
	return n, true
}

func validateRelPath(ctx *validationCtx, node *Node, code, label string) *Node {
	s := requireString(ctx, node, code, label)
	if s == nil {
		return nil
	}
	v := s.Value
	if v == "" || strings.HasPrefix(v, "/") ||
		(len(v) >= 2 && ((v[0] >= 'A' && v[0] <= 'Z') || (v[0] >= 'a' && v[0] <= 'z')) && v[1] == ':' && (len(v) > 2 && (v[2] == '\\' || v[2] == '/'))) ||
		strings.ContainsRune(v, 0) || relPathBadSegmentRe.MatchString(v) {
		ctx.push(node, code, label+" must be a relative path without .., got "+JSONString(v))
		return nil
	}
	return s
}

func checkRedactedKey(ctx *validationCtx, keyNode *Node, keyText string, valueNode *Node, valueText string) {
	if sensitiveKeyRe.MatchString(keyText) && valueText != "REDACTED" {
		ctx.push(valueNode, "E_REDACTION_KEY", "sensitive key "+JSONString(keyText)+` must have value "REDACTED"`)
	}
}

func scanRedaction(root *Node, ctx *validationCtx) {
	seen := map[*Node]bool{}
	var visit func(*Node)
	visit = func(node *Node) {
		if node == nil || seen[node] {
			return
		}
		seen[node] = true
		if node.Kind == KindString {
			v := node.Value
			if homePathRe.MatchString(v) {
				ctx.push(node, "E_REDACTION_PATH", "home path must be normalized to $HOME/...")
			}
			for _, re := range secretValueRes {
				if re.MatchString(v) {
					ctx.push(node, "E_REDACTION_SECRET", "possible secret value in contract text; use REDACTED")
					break
				}
			}
			return
		}
		if node.Kind == KindList {
			for _, item := range node.Items {
				visit(item)
			}
		}
	}
	visit(root)
}

func checkFields(ctx *validationCtx, record *Node, start int, expected []string, code, label string) []*Node {
	actual := []*Node{}
	if start < len(record.Items) {
		actual = record.Items[start:]
	}
	if len(actual) != len(expected) {
		ctx.push(record, code, label+": expected fields ["+strings.Join(expected, ", ")+"], got "+strconv.Itoa(len(actual))+" field(s)")
		return nil
	}
	out := make([]*Node, 0, len(expected))
	for i := 0; i < len(expected); i++ {
		field := actual[i]
		h, ok := headOf(field)
		if field == nil || field.Kind != KindList || !ok || h != expected[i] {
			target := field
			if target == nil {
				target = record
			}
			got := "null"
			if field != nil {
				if ok {
					got = h
				} else {
					got = kindName(field)
				}
			}
			ctx.push(target, code, label+": expected field ("+expected[i]+" ...) at position "+strconv.Itoa(i+1)+", got ("+got+" ...)")
			return nil
		}
		out = append(out, field)
	}
	return out
}

func fieldArgs(ctx *validationCtx, field *Node, arity int, code, label string) []*Node {
	if len(field.Items) != arity+1 {
		ctx.push(field, code, label+": expected "+strconv.Itoa(arity)+" value(s), got "+strconv.Itoa(len(field.Items)-1))
		return nil
	}
	return field.Items[1:]
}

// ---------------------------------------------------------------------------
// Scenario

func validateKeySequence(ctx *validationCtx, node *Node, code, label string) {
	s := requireString(ctx, node, code, label)
	if s == nil {
		return
	}
	if s.Value == "" || !keySeqRe.MatchString(s.Value) {
		ctx.push(node, code, label+" must be space-separated non-empty key tokens, got "+JSONString(s.Value))
	}
}

func validateCommandArgs(ctx *validationCtx, node *Node, start int, code, label string) {
	for i := start; i < len(node.Items); i++ {
		if !isScalar(node.Items[i]) {
			ctx.push(node.Items[i], code, label+" arguments must be strings or integers")
		}
	}
}

func validateInjection(ctx *validationCtx, node *Node, kindNodeIndex int, code, label string) {
	var kindNode *Node
	if kindNodeIndex < len(node.Items) {
		kindNode = node.Items[kindNodeIndex]
	}
	if kindNode == nil || kindNode.Kind != KindAtom {
		target := kindNode
		if target == nil {
			target = node
		}
		ctx.push(target, code, label+" kind must be atom shell or lsp")
		return
	}
	kind := kindNode.Value
	if kind == "shell" {
		if len(node.Items) != kindNodeIndex+3 {
			ctx.push(node, code, label+` shell form is (shell "<id>" "<text>")`)
			return
		}
		id := requireString(ctx, node.Items[kindNodeIndex+1], code, label+" session id")
		if id != nil && id.Value == "" {
			ctx.push(node.Items[kindNodeIndex+1], code, label+" session id must not be empty")
		}
		requireString(ctx, node.Items[kindNodeIndex+2], code, label+" shell output")
		return
	}
	if kind == "lsp" {
		if len(node.Items) != kindNodeIndex+4 {
			ctx.push(node, code, label+` lsp form is (lsp "<id>" "<method>" "<json>")`)
			return
		}
		id := requireString(ctx, node.Items[kindNodeIndex+1], code, label+" server id")
		if id != nil && id.Value == "" {
			ctx.push(node.Items[kindNodeIndex+1], code, label+" server id must not be empty")
		}
		method := requireString(ctx, node.Items[kindNodeIndex+2], code, label+" lsp method")
		if method != nil && method.Value == "" {
			ctx.push(node.Items[kindNodeIndex+2], code, label+" lsp method must not be empty")
		}
		payload := requireString(ctx, node.Items[kindNodeIndex+3], code, label+" lsp payload JSON")
		if payload != nil {
			var v any
			if err := json.Unmarshal([]byte(payload.Value), &v); err != nil {
				ctx.push(payload, code, label+" lsp payload is not valid JSON: "+jsonParseErrorMessage(payload.Value, err))
			}
		}
		return
	}
	ctx.push(kindNode, code, label+" kind must be shell or lsp, got "+JSONString(kind))
}

func jsonParseErrorMessage(text string, err error) string {
	// Match Node's JSON.parse error wording where practical; the verdict and
	// structured error code/line/col are what callers rely on.
	if err == nil {
		return ""
	}
	return err.Error()
}

func validateScenarioEvent(ctx *validationCtx, node *Node) {
	if node == nil || node.Kind != KindList {
		ctx.push(node, "E_SCENARIO_EVENT", "event must be a list")
		return
	}
	head, hasHead := headOf(node)
	if hasHead && head == "key" {
		if len(node.Items) != 2 {
			ctx.push(node, "E_SCENARIO_EVENT", `key form is (key "<seq>")`)
			return
		}
		validateKeySequence(ctx, node.Items[1], "E_SCENARIO_KEY", "key sequence")
		return
	}
	if hasHead && head == "command" {
		if len(node.Items) < 2 {
			ctx.push(node, "E_SCENARIO_EVENT", `command form is (command "<name>" [args...])`)
			return
		}
		name := requireString(ctx, node.Items[1], "E_SCENARIO_COMMAND", "command name")
		if name != nil && name.Value == "" {
			ctx.push(node.Items[1], "E_SCENARIO_COMMAND", "command name must not be empty")
		}
		validateCommandArgs(ctx, node, 2, "E_SCENARIO_COMMAND", "command")
		return
	}
	if hasHead && head == "type" {
		if len(node.Items) != 2 {
			ctx.push(node, "E_SCENARIO_EVENT", `type form is (type "<text>")`)
			return
		}
		requireString(ctx, node.Items[1], "E_SCENARIO_EVENT", "type text")
		return
	}
	if hasHead && head == "open" {
		if len(node.Items) != 2 {
			ctx.push(node, "E_SCENARIO_EVENT", `open form is (open "<path>")`)
			return
		}
		validateRelPath(ctx, node.Items[1], "E_SCENARIO_PATH", "open path")
		return
	}
	if hasHead && head == "save" {
		if len(node.Items) != 1 && len(node.Items) != 2 {
			ctx.push(node, "E_SCENARIO_EVENT", `save form is (save ["<path>"])`)
			return
		}
		if len(node.Items) == 2 {
			validateRelPath(ctx, node.Items[1], "E_SCENARIO_PATH", "save path")
		}
		return
	}
	if hasHead && head == "resize" {
		if len(node.Items) != 3 {
			ctx.push(node, "E_SCENARIO_EVENT", "resize form is (resize <cols> <rows>)")
			return
		}
		requireInt(ctx, node.Items[1], "E_SCENARIO_EVENT", "resize cols", intOpts{hasMin: true, min: 1})
		requireInt(ctx, node.Items[2], "E_SCENARIO_EVENT", "resize rows", intOpts{hasMin: true, min: 1})
		return
	}
	if hasHead && head == "inject" {
		validateInjection(ctx, node, 1, "E_SCENARIO_EVENT", "inject")
		return
	}
	ctx.push(node, "E_SCENARIO_EVENT", "unknown event "+headText(node))
}

func validatePredicate(ctx *validationCtx, node *Node, allowExists bool, code, label string) {
	if node == nil || node.Kind != KindList || len(node.Items) < 1 || node.Items[0] == nil || node.Items[0].Kind != KindAtom {
		ctx.push(node, code, label+` predicate must be a list, e.g. (contains "text")`)
		return
	}
	pred := node.Items[0].Value
	if allowExists && pred == "exists" {
		if len(node.Items) != 1 {
			ctx.push(node, code, label+" (exists) takes no arguments")
		}
		return
	}
	if pred != "contains" && pred != "equals" {
		allowed := "contains or equals"
		if allowExists {
			allowed = "contains, equals, or exists"
		}
		ctx.push(node, code, label+" predicate must be "+allowed+", got "+JSONString(pred))
		return
	}
	if len(node.Items) != 2 {
		ctx.push(node, code, label+" ("+pred+" ...) takes one string")
		return
	}
	requireString(ctx, node.Items[1], code, label+" "+pred+" text")
}

func validateScenarioExpectation(ctx *validationCtx, node *Node) {
	if node == nil || node.Kind != KindList {
		ctx.push(node, "E_SCENARIO_EXPECT", "expectation must be a list")
		return
	}
	head, hasHead := headOf(node)
	if hasHead && head == "buffer" {
		if len(node.Items) != 3 {
			ctx.push(node, "E_SCENARIO_EXPECT", `buffer expectation is (buffer "<name>" (contains|equals "<text>"))`)
			return
		}
		name := requireString(ctx, node.Items[1], "E_SCENARIO_EXPECT", "buffer name")
		if name != nil && name.Value == "" {
			ctx.push(node.Items[1], "E_SCENARIO_EXPECT", "buffer name must not be empty")
		}
		validatePredicate(ctx, node.Items[2], false, "E_SCENARIO_EXPECT", "buffer")
		return
	}
	if hasHead && head == "file" {
		if len(node.Items) != 3 {
			ctx.push(node, "E_SCENARIO_EXPECT", `file expectation is (file "<path>" (exists|contains|equals ...))`)
			return
		}
		validateRelPath(ctx, node.Items[1], "E_SCENARIO_PATH", "expect file path")
		validatePredicate(ctx, node.Items[2], true, "E_SCENARIO_EXPECT", "file")
		return
	}
	ctx.push(node, "E_SCENARIO_EXPECT", "unknown expectation "+headText(node))
}

func validateScenario(root *Node, ctx *validationCtx) {
	items := root.Items
	if len(items) < 2 || items[1] == nil || items[1].Kind != KindString {
		ctx.push(root, "E_SCENARIO_SCHEMA", `scenario must start with (scenario "<name>" (version 0) ...)`)
		return
	}
	name := items[1].Value
	if !nameRe.MatchString(name) {
		ctx.push(items[1], "E_SCENARIO_NAME", "scenario name must match "+nameReSource+", got "+JSONString(name))
	}
	if len(items) < 3 || func() bool { h, ok := headOf(items[2]); return !ok || h != "version" }() {
		target := root
		if len(items) >= 3 && items[2] != nil {
			target = items[2]
		}
		ctx.push(target, "E_SCENARIO_ORDER", "expected (version 0) immediately after scenario name")
	} else {
		validateVersion(ctx, items[2], "scenario", "after scenario name")
	}

	phaseFor := map[string]int{"description": 1, "env": 2, "fixture": 3, "events": 4, "expect": 5}
	seenDescription, seenEvents, seenExpect := 0, 0, 0
	_ = seenDescription
	fixturePaths := map[string]bool{}
	lastPhase := 0

	for i := 3; i < len(items); i++ {
		rec := items[i]
		head, hasHead := headOf(rec)
		if hasHead && head == "version" {
			ctx.push(rec, "E_SCENARIO_ORDER", "duplicate or misplaced version record")
			continue
		}
		if !hasHead {
			ctx.push(rec, "E_SCENARIO_SCHEMA", "unknown scenario record null")
			continue
		}
		phase, known := phaseFor[head]
		if !known {
			ctx.push(rec, "E_SCENARIO_SCHEMA", "unknown scenario record "+JSONString(head))
			continue
		}
		if phase < lastPhase {
			ctx.push(rec, "E_SCENARIO_ORDER", "record "+head+" is out of canonical order (version, description, env, fixture, events, expect)")
		} else if phase == lastPhase && head != "env" && head != "fixture" {
			ctx.push(rec, "E_SCENARIO_ORDER", "duplicate or misplaced "+head+" record")
		}
		if phase > lastPhase {
			lastPhase = phase
		}
		switch head {
		case "description":
			seenDescription++
			if len(rec.Items) != 2 {
				ctx.push(rec, "E_SCENARIO_SCHEMA", `description form is (description "<text>")`)
				continue
			}
			requireString(ctx, rec.Items[1], "E_SCENARIO_SCHEMA", "description text")
		case "env":
			if len(rec.Items) != 3 {
				ctx.push(rec, "E_SCENARIO_SCHEMA", `env form is (env "<NAME>" "<VALUE>")`)
				continue
			}
			key := requireString(ctx, rec.Items[1], "E_SCENARIO_ENV", "env name")
			value := requireString(ctx, rec.Items[2], "E_SCENARIO_ENV", "env value")
			if key != nil && !envKeyRe.MatchString(key.Value) {
				ctx.push(key, "E_SCENARIO_ENV", "env name must match "+envKeyReSource+", got "+JSONString(key.Value))
			}
			if key != nil && value != nil {
				checkRedactedKey(ctx, key, key.Value, value, value.Value)
			}
		case "fixture":
			if len(rec.Items) != 4 {
				ctx.push(rec, "E_SCENARIO_SCHEMA", `fixture form is (fixture file "<path>" "<content>")`)
				continue
			}
			if rec.Items[1] == nil || rec.Items[1].Kind != KindAtom || rec.Items[1].Value != "file" {
				ctx.push(rec.Items[1], "E_SCENARIO_FIXTURE", "fixture kind must be file")
				continue
			}
			pathNode := validateRelPath(ctx, rec.Items[2], "E_SCENARIO_FIXTURE", "fixture path")
			requireString(ctx, rec.Items[3], "E_SCENARIO_FIXTURE", "fixture content")
			if pathNode != nil {
				if fixturePaths[pathNode.Value] {
					ctx.push(rec.Items[2], "E_SCENARIO_FIXTURE", "duplicate fixture path "+JSONString(pathNode.Value))
				} else {
					fixturePaths[pathNode.Value] = true
				}
			}
		case "events":
			seenEvents++
			if len(rec.Items) < 2 {
				ctx.push(rec, "E_SCENARIO_SCHEMA", "events must contain at least one event")
				continue
			}
			for j := 1; j < len(rec.Items); j++ {
				validateScenarioEvent(ctx, rec.Items[j])
			}
		case "expect":
			seenExpect++
			if len(rec.Items) < 2 {
				ctx.push(rec, "E_SCENARIO_SCHEMA", "expect must contain at least one expectation")
				continue
			}
			for j := 1; j < len(rec.Items); j++ {
				validateScenarioExpectation(ctx, rec.Items[j])
			}
		}
	}
	if seenEvents == 0 {
		ctx.push(root, "E_SCENARIO_SCHEMA", "missing events section")
	}
	if seenExpect == 0 {
		ctx.push(root, "E_SCENARIO_SCHEMA", "missing expect section")
	}
}

// ---------------------------------------------------------------------------
// State

type activeCount struct{ count int }

func checkActive(ctx *validationCtx, node *Node, label string, active *activeCount) {
	if node.Value != "1" {
		return
	}
	active.count++
	if active.count > 1 {
		ctx.push(node, "E_STATE_ACTIVE", "at most one "+label+" may be active")
	}
}

type rectInfo struct {
	x, y, w, h int64
	node       *Node
}

type paneRef struct {
	node           *Node
	kind           string
	id             int64
	name           string
	bufferName     string
	hasBufferName  bool
	bufferNode     *Node
	hasBufferValue bool
}

func validateState(root *Node, ctx *validationCtx) {
	items := root.Items
	if len(items) < 2 || func() bool { h, ok := headOf(items[1]); return !ok || h != "version" }() {
		target := root
		if len(items) >= 2 && items[1] != nil {
			target = items[1]
		}
		ctx.push(target, "E_STATE_ORDER", "expected (version 0) immediately after state")
	} else {
		validateVersion(ctx, items[1], "state", "after state")
	}

	phaseFor := map[string]int{"buffer": 1, "tab": 2, "pane": 3, "prompt": 4, "option": 5}
	var lastBuffer, lastOption string
	hasLastBuffer, hasLastOption := false, false
	var lastTab, lastPane, lastPrompt int64
	hasLastTab, hasLastPane, hasLastPrompt := false, false, false
	bufferNames := map[string]bool{}
	bufferIds, tabIds, paneIds, promptIds := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	optionKeys := map[string]bool{}
	var paneRefs []*paneRef
	seenTab, seenPane, seenPrompt := &activeCount{}, &activeCount{}, &activeCount{}
	lastPhase := 0
	recordCount := 0

	for i := 2; i < len(items); i++ {
		rec := items[i]
		head, hasHead := headOf(rec)
		if hasHead && head == "version" {
			ctx.push(rec, "E_STATE_ORDER", "duplicate or misplaced version record")
			continue
		}
		if !hasHead {
			ctx.push(rec, "E_STATE_SCHEMA", "unknown state record null")
			continue
		}
		phase, known := phaseFor[head]
		if !known {
			ctx.push(rec, "E_STATE_SCHEMA", "unknown state record "+JSONString(head))
			continue
		}
		if phase < lastPhase {
			ctx.push(rec, "E_STATE_ORDER", "record "+head+" is out of canonical order (version, buffer, tab, pane, prompt, option)")
		}
		if phase > lastPhase {
			lastPhase = phase
		}
		recordCount++

		switch head {
		case "buffer":
			fields := checkFields(ctx, rec, 2, []string{"id", "mode", "modified", "text"}, "E_STATE_FIELD", "buffer")
			if len(rec.Items) < 2 || rec.Items[1] == nil || rec.Items[1].Kind != KindString || rec.Items[1].Value == "" {
				target := rec
				if len(rec.Items) >= 2 && rec.Items[1] != nil {
					target = rec.Items[1]
				}
				ctx.push(target, "E_STATE_SCHEMA", "buffer name must be a non-empty string")
				continue
			}
			name := rec.Items[1].Value
			if hasLastBuffer && name <= lastBuffer {
				ctx.push(rec.Items[1], "E_STATE_ORDER", "buffers must be sorted by name ascending without duplicates; "+JSONString(name)+" after "+JSONString(lastBuffer))
			}
			lastBuffer, hasLastBuffer = name, true
			if bufferNames[name] {
				ctx.push(rec.Items[1], "E_STATE_DUPLICATE", "duplicate buffer "+JSONString(name))
			}
			bufferNames[name] = true
			if fields == nil {
				continue
			}
			idArgs := fieldArgs(ctx, fields[0], 1, "E_STATE_FIELD", "buffer id")
			modeArgs := fieldArgs(ctx, fields[1], 1, "E_STATE_FIELD", "buffer mode")
			modifiedArgs := fieldArgs(ctx, fields[2], 1, "E_STATE_FIELD", "buffer modified")
			textArgs := fieldArgs(ctx, fields[3], 1, "E_STATE_FIELD", "buffer text")
			if idArgs != nil {
				if id, ok := requireInt(ctx, idArgs[0], "E_STATE_FIELD", "buffer id", intOpts{hasMin: true, min: 1}); ok {
					if bufferIds[id] {
						ctx.push(idArgs[0], "E_STATE_DUPLICATE", "duplicate buffer id "+strconv.FormatInt(id, 10))
					}
					bufferIds[id] = true
				}
			}
			if modeArgs != nil {
				if mode := requireString(ctx, modeArgs[0], "E_STATE_FIELD", "buffer mode"); mode != nil && mode.Value == "" {
					ctx.push(modeArgs[0], "E_STATE_FIELD", "buffer mode must not be empty")
				}
			}
			if modifiedArgs != nil && !isBoolNode(modifiedArgs[0]) {
				ctx.push(modifiedArgs[0], "E_STATE_FIELD", "buffer modified must be 0 or 1")
			}
			if textArgs != nil {
				requireString(ctx, textArgs[0], "E_STATE_FIELD", "buffer text")
			}
		case "tab":
			fields := checkFields(ctx, rec, 1, []string{"id", "active"}, "E_STATE_FIELD", "tab")
			if fields == nil {
				continue
			}
			idArgs := fieldArgs(ctx, fields[0], 1, "E_STATE_FIELD", "tab id")
			activeArgs := fieldArgs(ctx, fields[1], 1, "E_STATE_FIELD", "tab active")
			if idArgs != nil {
				if id, ok := requireInt(ctx, idArgs[0], "E_STATE_FIELD", "tab id", intOpts{hasMin: true, min: 1}); ok {
					if hasLastTab && id <= lastTab {
						ctx.push(idArgs[0], "E_STATE_ORDER", "tabs must be sorted by id ascending without duplicates")
					}
					lastTab, hasLastTab = id, true
					if tabIds[id] {
						ctx.push(idArgs[0], "E_STATE_DUPLICATE", "duplicate tab id "+strconv.FormatInt(id, 10))
					}
					tabIds[id] = true
				}
			}
			if activeArgs != nil {
				if !isBoolNode(activeArgs[0]) {
					ctx.push(activeArgs[0], "E_STATE_FIELD", "tab active must be 0 or 1")
				} else {
					checkActive(ctx, activeArgs[0], "tab", seenTab)
				}
			}
		case "pane":
			fields := checkFields(ctx, rec, 1, []string{"id", "tab", "buffer", "active", "point", "mark", "scroll", "rect"}, "E_STATE_FIELD", "pane")
			if fields == nil {
				continue
			}
			idArgs := fieldArgs(ctx, fields[0], 1, "E_STATE_FIELD", "pane id")
			tabArgs := fieldArgs(ctx, fields[1], 1, "E_STATE_FIELD", "pane tab")
			bufferArgs := fieldArgs(ctx, fields[2], 1, "E_STATE_FIELD", "pane buffer")
			activeArgs := fieldArgs(ctx, fields[3], 1, "E_STATE_FIELD", "pane active")
			pointArgs := fieldArgs(ctx, fields[4], 1, "E_STATE_FIELD", "pane point")
			markArgs := fieldArgs(ctx, fields[5], 1, "E_STATE_FIELD", "pane mark")
			scrollArgs := fieldArgs(ctx, fields[6], 1, "E_STATE_FIELD", "pane scroll")

			var ref *paneRef
			if idArgs != nil {
				if id, ok := requireInt(ctx, idArgs[0], "E_STATE_FIELD", "pane id", intOpts{hasMin: true, min: 1}); ok {
					if hasLastPane && id <= lastPane {
						ctx.push(idArgs[0], "E_STATE_ORDER", "panes must be sorted by id ascending without duplicates")
					}
					lastPane, hasLastPane = id, true
					if paneIds[id] {
						ctx.push(idArgs[0], "E_STATE_DUPLICATE", "duplicate pane id "+strconv.FormatInt(id, 10))
					}
					paneIds[id] = true
				}
			}
			if tabArgs != nil {
				if tabID, ok := requireInt(ctx, tabArgs[0], "E_STATE_FIELD", "pane tab id", intOpts{hasMin: true, min: 1}); ok {
					ref = &paneRef{node: tabArgs[0], kind: "tab", id: tabID}
				}
			}
			if bufferArgs != nil {
				b := bufferArgs[0]
				if b != nil && b.Kind == KindString && b.Value != "" {
					if ref == nil {
						ref = &paneRef{node: b, kind: "buffer", name: b.Value}
					} else {
						ref.bufferName = b.Value
						ref.hasBufferName = true
					}
					if ref != nil {
						ref.bufferNode = b
						ref.hasBufferValue = true
					}
				} else if b != nil && b.Kind == KindAtom && b.Value == "none" {
					// ok
				} else {
					ctx.push(b, "E_STATE_FIELD", "pane buffer must be a non-empty string or none")
				}
			}
			if ref != nil {
				if ref.kind == "buffer" {
					ref.bufferName = ref.name
					ref.hasBufferName = true
					ref.bufferNode = ref.node
					ref.hasBufferValue = true
				}
				paneRefs = append(paneRefs, ref)
			}
			if activeArgs != nil {
				if !isBoolNode(activeArgs[0]) {
					ctx.push(activeArgs[0], "E_STATE_FIELD", "pane active must be 0 or 1")
				} else {
					checkActive(ctx, activeArgs[0], "pane", seenPane)
				}
			}
			if pointArgs != nil {
				requireInt(ctx, pointArgs[0], "E_STATE_FIELD", "pane point", intOpts{hasMin: true, min: 0})
			}
			if markArgs != nil {
				m := markArgs[0]
				if m != nil && m.Kind == KindAtom && m.Value == "nil" {
					// ok
				} else {
					requireInt(ctx, m, "E_STATE_FIELD", "pane mark", intOpts{hasMin: true, min: 0})
				}
			}
			if scrollArgs != nil {
				requireInt(ctx, scrollArgs[0], "E_STATE_FIELD", "pane scroll", intOpts{hasMin: true, min: 0})
			}
			validateRect(ctx, fields[7], "E_STATE_FIELD", nil, nil)
		case "prompt":
			fields := checkFields(ctx, rec, 1, []string{"id", "kind", "text", "active"}, "E_STATE_FIELD", "prompt")
			if fields == nil {
				continue
			}
			idArgs := fieldArgs(ctx, fields[0], 1, "E_STATE_FIELD", "prompt id")
			kindArgs := fieldArgs(ctx, fields[1], 1, "E_STATE_FIELD", "prompt kind")
			textArgs := fieldArgs(ctx, fields[2], 1, "E_STATE_FIELD", "prompt text")
			activeArgs := fieldArgs(ctx, fields[3], 1, "E_STATE_FIELD", "prompt active")
			if idArgs != nil {
				if id, ok := requireInt(ctx, idArgs[0], "E_STATE_FIELD", "prompt id", intOpts{hasMin: true, min: 1}); ok {
					if hasLastPrompt && id <= lastPrompt {
						ctx.push(idArgs[0], "E_STATE_ORDER", "prompts must be sorted by id ascending without duplicates")
					}
					lastPrompt, hasLastPrompt = id, true
					if promptIds[id] {
						ctx.push(idArgs[0], "E_STATE_DUPLICATE", "duplicate prompt id "+strconv.FormatInt(id, 10))
					}
					promptIds[id] = true
				}
			}
			if kindArgs != nil {
				if kind := requireString(ctx, kindArgs[0], "E_STATE_FIELD", "prompt kind"); kind != nil && !promptKindSet[kind.Value] {
					ctx.push(kindArgs[0], "E_STATE_FIELD", "prompt kind must be one of "+strings.Join(promptKindOrder, ", "))
				}
			}
			if textArgs != nil {
				requireString(ctx, textArgs[0], "E_STATE_FIELD", "prompt text")
			}
			if activeArgs != nil {
				if !isBoolNode(activeArgs[0]) {
					ctx.push(activeArgs[0], "E_STATE_FIELD", "prompt active must be 0 or 1")
				} else {
					checkActive(ctx, activeArgs[0], "prompt", seenPrompt)
				}
			}
		case "option":
			if len(rec.Items) != 3 {
				ctx.push(rec, "E_STATE_SCHEMA", `option form is (option "<key>" "<value>")`)
				continue
			}
			key := requireString(ctx, rec.Items[1], "E_STATE_OPTION", "option key")
			value := requireString(ctx, rec.Items[2], "E_STATE_OPTION", "option value")
			if key != nil {
				if !optionKeyRe.MatchString(key.Value) {
					ctx.push(rec.Items[1], "E_STATE_OPTION", "option key must match "+optionKeyReSource)
				}
				if hasLastOption && key.Value <= lastOption {
					ctx.push(rec.Items[1], "E_STATE_ORDER", "options must be sorted by key ascending without duplicates")
				}
				lastOption, hasLastOption = key.Value, true
				if optionKeys[key.Value] {
					ctx.push(rec.Items[1], "E_STATE_DUPLICATE", "duplicate option "+JSONString(key.Value))
				}
				optionKeys[key.Value] = true
				if value != nil {
					checkRedactedKey(ctx, key, key.Value, value, value.Value)
				}
			}
		}
	}

	if recordCount == 0 {
		ctx.push(root, "E_STATE_EMPTY", "state snapshot has no records")
	}
	for _, ref := range paneRefs {
		if ref.kind == "tab" {
			if !tabIds[ref.id] {
				ctx.push(ref.node, "E_STATE_REF", "pane references missing tab id "+strconv.FormatInt(ref.id, 10))
			}
			if ref.hasBufferName && !bufferNames[ref.bufferName] {
				node := ref.bufferNode
				if node == nil {
					node = ref.node
				}
				ctx.push(node, "E_STATE_REF", "pane references missing buffer "+JSONString(ref.bufferName))
			}
		} else if ref.kind == "buffer" && !bufferNames[ref.name] {
			ctx.push(ref.node, "E_STATE_REF", "pane references missing buffer "+JSONString(ref.name))
		}
	}
}

func validateRect(ctx *validationCtx, node *Node, code string, cols, rows *int64) *rectInfo {
	if node == nil || node.Kind != KindList || func() bool { h, ok := headOf(node); return !ok || h != "rect" }() {
		ctx.push(node, code, "rect must be (rect <x> <y> <w> <h>)")
		return nil
	}
	if len(node.Items) != 5 {
		ctx.push(node, code, "rect form is (rect <x> <y> <w> <h>)")
		return nil
	}
	x, xok := requireInt(ctx, node.Items[1], code, "rect x", intOpts{hasMin: true, min: 0})
	y, yok := requireInt(ctx, node.Items[2], code, "rect y", intOpts{hasMin: true, min: 0})
	w, wok := requireInt(ctx, node.Items[3], code, "rect w", intOpts{hasMin: true, min: 1})
	h, hok := requireInt(ctx, node.Items[4], code, "rect h", intOpts{hasMin: true, min: 1})
	if !xok || !yok || !wok || !hok {
		return nil
	}
	if cols != nil && x+w > *cols {
		ctx.push(node, code, "rect x+w="+strconv.FormatInt(x+w, 10)+" exceeds width "+strconv.FormatInt(*cols, 10))
	}
	if rows != nil && y+h > *rows {
		ctx.push(node, code, "rect y+h="+strconv.FormatInt(y+h, 10)+" exceeds height "+strconv.FormatInt(*rows, 10))
	}
	return &rectInfo{x: x, y: y, w: w, h: h, node: node}
}

// ---------------------------------------------------------------------------
// Frame

func validateFrame(root *Node, ctx *validationCtx) {
	items := root.Items
	if len(items) < 2 || func() bool { h, ok := headOf(items[1]); return !ok || h != "version" }() {
		target := root
		if len(items) >= 2 && items[1] != nil {
			target = items[1]
		}
		ctx.push(target, "E_FRAME_ORDER", "expected (version 0) immediately after frame")
	} else {
		validateVersion(ctx, items[1], "frame", "after frame")
	}

	phaseFor := map[string]int{
		"frame-id": 1, "size": 2, "cursor": 3, "scroll": 4,
		"style": 5, "layout": 6, "widget": 7, "hit": 8, "row": 9,
	}
	requiredSingle := []string{"frame-id", "size", "cursor", "scroll"}
	seenSingle := map[string]bool{}
	styleCodes := map[string]bool{}
	var lastStyle string
	hasLastStyle := false
	var lastLayout string
	hasLastLayout := false
	layoutKeys := map[string]bool{}
	widgetIds := map[int64]*rectInfo{}
	var lastWidgetID int64
	hasLastWidgetID := false
	hitIds := map[int64]bool{}
	var lastHitID int64
	hasLastHitID := false

	lastPhase := 0
	var cols, rows *int64
	styleCount, layoutCount, rowCount := 0, 0, 0
	nextRowY := int64(0)

	for i := 2; i < len(items); i++ {
		rec := items[i]
		head, hasHead := headOf(rec)
		if hasHead && head == "version" {
			ctx.push(rec, "E_FRAME_ORDER", "duplicate or misplaced version record")
			continue
		}
		if !hasHead {
			ctx.push(rec, "E_FRAME_SCHEMA", "unknown frame record null")
			continue
		}
		phase, known := phaseFor[head]
		if !known {
			ctx.push(rec, "E_FRAME_SCHEMA", "unknown frame record "+JSONString(head))
			continue
		}
		if phase < lastPhase {
			ctx.push(rec, "E_FRAME_ORDER", "record "+head+" is out of canonical order")
			continue
		}
		if phase == lastPhase && (head == "frame-id" || head == "size" || head == "cursor" || head == "scroll") {
			ctx.push(rec, "E_FRAME_ORDER", "duplicate "+head+" record")
			continue
		}
		if phase > lastPhase {
			lastPhase = phase
		}

		switch head {
		case "frame-id":
			if len(rec.Items) != 2 {
				ctx.push(rec, "E_FRAME_SCHEMA", "frame-id form is (frame-id <int>)")
				continue
			}
			requireInt(ctx, rec.Items[1], "E_FRAME_FIELD", "frame-id", intOpts{hasMin: true, min: 0})
			seenSingle[head] = true
		case "size":
			if len(rec.Items) != 3 {
				ctx.push(rec, "E_FRAME_SCHEMA", "size form is (size <cols> <rows>)")
				continue
			}
			if v, ok := requireInt(ctx, rec.Items[1], "E_FRAME_FIELD", "size cols", intOpts{hasMin: true, min: 1}); ok {
				cols = &v
			} else {
				cols = nil
			}
			if v, ok := requireInt(ctx, rec.Items[2], "E_FRAME_FIELD", "size rows", intOpts{hasMin: true, min: 1}); ok {
				rows = &v
			} else {
				rows = nil
			}
			seenSingle[head] = true
		case "cursor":
			if len(rec.Items) != 3 {
				ctx.push(rec, "E_FRAME_SCHEMA", "cursor form is (cursor <x> <y>)")
				continue
			}
			x, xok := requireInt(ctx, rec.Items[1], "E_FRAME_FIELD", "cursor x", intOpts{hasMin: true, min: 0})
			y, yok := requireInt(ctx, rec.Items[2], "E_FRAME_FIELD", "cursor y", intOpts{hasMin: true, min: 0})
			if cols != nil && xok && x >= *cols {
				ctx.push(rec.Items[1], "E_FRAME_FIELD", "cursor x "+strconv.FormatInt(x, 10)+" must be < width "+strconv.FormatInt(*cols, 10))
			}
			if rows != nil && yok && y >= *rows {
				ctx.push(rec.Items[2], "E_FRAME_FIELD", "cursor y "+strconv.FormatInt(y, 10)+" must be < height "+strconv.FormatInt(*rows, 10))
			}
			seenSingle[head] = true
		case "scroll":
			if len(rec.Items) != 3 {
				ctx.push(rec, "E_FRAME_SCHEMA", "scroll form is (scroll <top> <left>)")
				continue
			}
			requireInt(ctx, rec.Items[1], "E_FRAME_FIELD", "scroll top", intOpts{hasMin: true, min: 0})
			requireInt(ctx, rec.Items[2], "E_FRAME_FIELD", "scroll left", intOpts{hasMin: true, min: 0})
			seenSingle[head] = true
		case "style":
			styleCount++
			if len(rec.Items) != 6 {
				ctx.push(rec, "E_FRAME_SCHEMA", `style form is (style <code> "<name>" "<fg>" "<bg>" "<flags>")`)
				continue
			}
			codeNode := rec.Items[1]
			if codeNode == nil || codeNode.Kind != KindAtom || !styleCodeRe.MatchString(codeNode.Value) {
				ctx.push(codeNode, "E_FRAME_STYLE", "style code must be one char [0-9a-z]")
				continue
			}
			code := codeNode.Value
			if hasLastStyle && code <= lastStyle {
				ctx.push(codeNode, "E_FRAME_ORDER", "styles must be sorted by code ascending without duplicates")
			}
			lastStyle, hasLastStyle = code, true
			if styleCodes[code] {
				ctx.push(codeNode, "E_FRAME_DUPLICATE", "duplicate style code "+JSONString(code))
			}
			styleCodes[code] = true
			name := requireString(ctx, rec.Items[2], "E_FRAME_STYLE", "style name")
			fg := requireString(ctx, rec.Items[3], "E_FRAME_STYLE", "style fg")
			bg := requireString(ctx, rec.Items[4], "E_FRAME_STYLE", "style bg")
			flags := requireString(ctx, rec.Items[5], "E_FRAME_STYLE", "style flags")
			if name != nil && name.Value == "" {
				ctx.push(rec.Items[2], "E_FRAME_STYLE", "style name must not be empty")
			}
			if fg != nil && fg.Value == "" {
				ctx.push(rec.Items[3], "E_FRAME_STYLE", "style fg must not be empty")
			}
			if bg != nil && bg.Value == "" {
				ctx.push(rec.Items[4], "E_FRAME_STYLE", "style bg must not be empty")
			}
			if flags != nil && flags.Value != "-" {
				for _, token := range strings.Split(flags.Value, ",") {
					if !flagSet[token] {
						ctx.push(rec.Items[5], "E_FRAME_STYLE", "unknown style flag "+JSONString(token))
					}
				}
			}
		case "layout":
			layoutCount++
			if len(rec.Items) != 4 {
				ctx.push(rec, "E_FRAME_SCHEMA", "layout form is (layout <kind> <id> (rect x y w h))")
				continue
			}
			kindNode := rec.Items[1]
			if kindNode == nil || kindNode.Kind != KindAtom || !layoutKindSet[kindNode.Value] {
				ctx.push(kindNode, "E_FRAME_LAYOUT", "layout kind must be one of "+strings.Join(layoutKindOrder, ", "))
				continue
			}
			id, idok := requireInt(ctx, rec.Items[2], "E_FRAME_LAYOUT", "layout id", intOpts{hasMin: true, min: 0})
			idText := "?"
			if idok {
				idText = fmt.Sprintf("%06d", id)
			}
			key := kindNode.Value + ":" + idText
			if hasLastLayout && key <= lastLayout {
				ctx.push(rec, "E_FRAME_ORDER", "layout records must be sorted by kind then id ascending without duplicates")
			}
			lastLayout, hasLastLayout = key, true
			if layoutKeys[key] {
				idMsg := "null"
				if idok {
					idMsg = strconv.FormatInt(id, 10)
				}
				ctx.push(rec, "E_FRAME_DUPLICATE", "duplicate layout region "+kindNode.Value+" "+idMsg)
			}
			layoutKeys[key] = true
			validateRect(ctx, rec.Items[3], "E_FRAME_RECT", cols, rows)
		case "widget":
			if len(rec.Items) != 4 {
				ctx.push(rec, "E_FRAME_SCHEMA", `widget form is (widget <id> "<kind>" (rect x y w h))`)
				continue
			}
			id, idok := requireInt(ctx, rec.Items[1], "E_FRAME_FIELD", "widget id", intOpts{hasMin: true, min: 1})
			if idok {
				if hasLastWidgetID && id <= lastWidgetID {
					ctx.push(rec.Items[1], "E_FRAME_ORDER", "widgets must be sorted by id ascending without duplicates")
				}
				lastWidgetID, hasLastWidgetID = id, true
				if _, exists := widgetIds[id]; exists {
					ctx.push(rec.Items[1], "E_FRAME_DUPLICATE", "duplicate widget id "+strconv.FormatInt(id, 10))
				}
			}
			kind := requireString(ctx, rec.Items[2], "E_FRAME_FIELD", "widget kind")
			if kind != nil && kind.Value == "" {
				ctx.push(rec.Items[2], "E_FRAME_FIELD", "widget kind must not be empty")
			}
			rect := validateRect(ctx, rec.Items[3], "E_FRAME_RECT", cols, rows)
			if idok && rect != nil {
				widgetIds[id] = rect
			}
		case "hit":
			if len(rec.Items) != 6 {
				ctx.push(rec, "E_FRAME_SCHEMA", `hit form is (hit <id> (rect x y w h) <widget-id> "<action>" "<target>")`)
				continue
			}
			id, idok := requireInt(ctx, rec.Items[1], "E_FRAME_FIELD", "hit id", intOpts{hasMin: true, min: 1})
			if idok {
				if hasLastHitID && id <= lastHitID {
					ctx.push(rec.Items[1], "E_FRAME_ORDER", "hits must be sorted by id ascending without duplicates")
				}
				lastHitID, hasLastHitID = id, true
				if hitIds[id] {
					ctx.push(rec.Items[1], "E_FRAME_DUPLICATE", "duplicate hit id "+strconv.FormatInt(id, 10))
				}
				hitIds[id] = true
			}
			rect := validateRect(ctx, rec.Items[2], "E_FRAME_RECT", cols, rows)
			widgetID, widgetOK := requireInt(ctx, rec.Items[3], "E_FRAME_FIELD", "hit widget id", intOpts{hasMin: true, min: 1})
			action := requireString(ctx, rec.Items[4], "E_FRAME_FIELD", "hit action")
			if action != nil && action.Value == "" {
				ctx.push(rec.Items[4], "E_FRAME_FIELD", "hit action must not be empty")
			}
			requireString(ctx, rec.Items[5], "E_FRAME_FIELD", "hit target")
			if widgetOK {
				widget := widgetIds[widgetID]
				if widget == nil {
					ctx.push(rec.Items[3], "E_FRAME_REF", "hit references missing widget id "+strconv.FormatInt(widgetID, 10))
				} else if rect != nil {
					if rect.x < widget.x || rect.y < widget.y || rect.x+rect.w > widget.x+widget.w || rect.y+rect.h > widget.y+widget.h {
						ctx.push(rec.Items[2], "E_FRAME_HIT_BOUNDS", "hit rect must be inside widget "+strconv.FormatInt(widgetID, 10)+" rect")
					}
				}
			}
		case "row":
			if len(rec.Items) != 4 {
				ctx.push(rec, "E_FRAME_SCHEMA", `row form is (row <y> "<text>" "<attrs>")`)
				continue
			}
			y, yok := requireInt(ctx, rec.Items[1], "E_FRAME_FIELD", "row y", intOpts{hasMin: true, min: 0})
			if yok {
				if y != nextRowY {
					ctx.push(rec.Items[1], "E_FRAME_ORDER", "rows must cover y=0..height-1 in ascending order; expected "+strconv.FormatInt(nextRowY, 10)+", got "+strconv.FormatInt(y, 10))
				}
				nextRowY = y + 1
			}
			text := requireString(ctx, rec.Items[2], "E_FRAME_FIELD", "row text")
			attrs := requireString(ctx, rec.Items[3], "E_FRAME_FIELD", "row attrs")
			if text != nil && cols != nil {
				if l := codepointLength(text.Value); l != int(*cols) {
					ctx.push(rec.Items[2], "E_FRAME_ROW_WIDTH", "row text has "+strconv.Itoa(l)+" code points, expected width "+strconv.FormatInt(*cols, 10))
				}
			}
			if attrs != nil && cols != nil {
				chars := []rune(attrs.Value)
				if len(chars) != int(*cols) {
					ctx.push(rec.Items[3], "E_FRAME_ROW_WIDTH", "row attrs has "+strconv.Itoa(len(chars))+" cells, expected width "+strconv.FormatInt(*cols, 10))
				}
				for c, ch := range chars {
					if !styleCodes[string(ch)] {
						yText := "?"
						if yok {
							yText = strconv.FormatInt(y, 10)
						}
						ctx.push(rec.Items[3], "E_FRAME_STYLE_REF", "row "+yText+" col "+strconv.Itoa(c)+" uses undefined style "+JSONString(string(ch)))
						break
					}
				}
			}
			rowCount++
		}
	}

	for _, name := range requiredSingle {
		if !seenSingle[name] {
			ctx.push(root, "E_FRAME_MISSING", "missing required frame record "+name)
		}
	}
	if styleCount == 0 {
		ctx.push(root, "E_FRAME_MISSING", "missing style records (at least style 0 default is required)")
	}
	if !styleCodes["0"] {
		ctx.push(root, "E_FRAME_MISSING", "style 0 (default) must be defined")
	}
	if layoutCount == 0 {
		ctx.push(root, "E_FRAME_MISSING", "missing layout records (at least one layout region is required)")
	}
	if rows != nil && rowCount != int(*rows) {
		ctx.push(root, "E_FRAME_ROWS", "expected "+strconv.FormatInt(*rows, 10)+" row records, got "+strconv.Itoa(rowCount))
	}
}

// ---------------------------------------------------------------------------
// Trace

func validateTraceInput(ctx *validationCtx, node *Node) {
	head, hasHead := headOf(node)
	if node == nil || node.Kind != KindList || len(node.Items) < 2 || node.Items[0] == nil || node.Items[0].Kind != KindAtom || !hasHead || head != "input" {
		ctx.push(node, "E_TRACE_INPUT", "trace input form is (input <kind> ...)")
		return
	}
	kindNode := node.Items[1]
	if kindNode == nil || kindNode.Kind != KindAtom {
		ctx.push(kindNode, "E_TRACE_INPUT", "input kind must be an atom")
		return
	}
	kind := kindNode.Value
	rest := len(node.Items) - 2
	switch kind {
	case "key":
		if rest != 1 {
			ctx.push(node, "E_TRACE_INPUT", `input key form is (input key "<seq>")`)
			return
		}
		validateKeySequence(ctx, node.Items[2], "E_TRACE_INPUT", "input key")
	case "command":
		if rest < 1 {
			ctx.push(node, "E_TRACE_INPUT", `input command form is (input command "<name>" [args...])`)
			return
		}
		name := requireString(ctx, node.Items[2], "E_TRACE_INPUT", "input command name")
		if name != nil && name.Value == "" {
			ctx.push(node.Items[2], "E_TRACE_INPUT", "input command name must not be empty")
		}
		validateCommandArgs(ctx, node, 3, "E_TRACE_INPUT", "input command")
	case "type":
		if rest != 1 {
			ctx.push(node, "E_TRACE_INPUT", `input type form is (input type "<text>")`)
			return
		}
		requireString(ctx, node.Items[2], "E_TRACE_INPUT", "input type text")
	case "open":
		if rest != 1 {
			ctx.push(node, "E_TRACE_INPUT", `input open form is (input open "<path>")`)
			return
		}
		validateRelPath(ctx, node.Items[2], "E_TRACE_INPUT", "input open path")
	case "save":
		if rest != 0 && rest != 1 {
			ctx.push(node, "E_TRACE_INPUT", `input save form is (input save ["<path>"])`)
			return
		}
		if rest == 1 {
			validateRelPath(ctx, node.Items[2], "E_TRACE_INPUT", "input save path")
		}
	case "resize":
		if rest != 2 {
			ctx.push(node, "E_TRACE_INPUT", "input resize form is (input resize <cols> <rows>)")
			return
		}
		requireInt(ctx, node.Items[2], "E_TRACE_INPUT", "input resize cols", intOpts{hasMin: true, min: 1})
		requireInt(ctx, node.Items[3], "E_TRACE_INPUT", "input resize rows", intOpts{hasMin: true, min: 1})
	case "inject":
		validateInjection(ctx, node, 2, "E_TRACE_INPUT", "input inject")
	default:
		ctx.push(kindNode, "E_TRACE_INPUT", "unknown trace input kind "+JSONString(kind))
	}
}

func validateScalarArg(ctx *validationCtx, node *Node, code, label string) bool {
	if !isScalar(node) {
		ctx.push(node, code, label+" must be a string, integer atom, or atom like nil")
		return false
	}
	if node.Kind == KindAtom && !intRe.MatchString(node.Value) && !scalarAtomRe.MatchString(node.Value) {
		ctx.push(node, code, label+" atom contains unsupported characters; quote it or use nil/none")
		return false
	}
	return true
}

func validateTrace(root *Node, ctx *validationCtx) {
	items := root.Items
	if len(items) < 2 || func() bool { h, ok := headOf(items[1]); return !ok || h != "version" }() {
		target := root
		if len(items) >= 2 && items[1] != nil {
			target = items[1]
		}
		ctx.push(target, "E_TRACE_ORDER", "expected (version 0) immediately after trace")
	} else {
		validateVersion(ctx, items[1], "trace", "after trace")
	}
	if len(items) < 3 || func() bool { h, ok := headOf(items[2]); return !ok || h != "scenario" }() {
		target := root
		if len(items) >= 3 && items[2] != nil {
			target = items[2]
		}
		ctx.push(target, "E_TRACE_ORDER", `expected (scenario "<name>") after version`)
	} else {
		rec := items[2]
		if len(rec.Items) != 2 || rec.Items[1] == nil || rec.Items[1].Kind != KindString || !nameRe.MatchString(rec.Items[1].Value) {
			ctx.push(rec, "E_TRACE_SCHEMA", `scenario form is (scenario "<name>") with name matching `+nameReSource)
		}
	}
	stepCount := 0
	for i := 3; i < len(items); i++ {
		rec := items[i]
		head, hasHead := headOf(rec)
		if hasHead && (head == "version" || head == "scenario") {
			ctx.push(rec, "E_TRACE_ORDER", "duplicate or misplaced "+head+" record")
			continue
		}
		if !hasHead || head != "step" {
			ctx.push(rec, "E_TRACE_SCHEMA", "expected (step ...), got "+headText(rec))
			continue
		}
		stepCount++
		validateTraceStep(ctx, rec, stepCount)
	}
	if stepCount == 0 {
		ctx.push(root, "E_TRACE_EMPTY", "trace has no steps")
	}
}

func validateTraceStep(ctx *validationCtx, rec *Node, expectedSeq int) {
	children := []*Node{}
	if len(rec.Items) > 1 {
		children = rec.Items[1:]
	}
	if len(children) < 3 {
		ctx.push(rec, "E_TRACE_STEP", `step form is (step (seq N) (input ...) (command "...") (effect ...)* (diff ...)*)`)
		return
	}
	if head, ok := headOf(children[0]); !ok || head != "seq" {
		ctx.push(children[0], "E_TRACE_STEP", "step must start with (seq N)")
	} else {
		seq := children[0]
		if len(seq.Items) != 2 {
			ctx.push(seq, "E_TRACE_STEP", "seq form is (seq <int>)")
		} else {
			n, nok := requireInt(ctx, seq.Items[1], "E_TRACE_SEQ", "step seq", intOpts{hasMin: true, min: 1})
			if nok && n != int64(expectedSeq) {
				ctx.push(seq.Items[1], "E_TRACE_SEQ", "step seq must be "+strconv.Itoa(expectedSeq)+" (contiguous from 1), got "+strconv.FormatInt(n, 10))
			}
		}
	}
	if head, ok := headOf(children[1]); !ok || head != "input" {
		ctx.push(children[1], "E_TRACE_STEP", "second step field must be (input ...)")
	} else {
		validateTraceInput(ctx, children[1])
	}
	if head, ok := headOf(children[2]); !ok || head != "command" {
		ctx.push(children[2], "E_TRACE_STEP", `third step field must be (command "<resolved>")`)
	} else {
		cmd := children[2]
		if len(cmd.Items) != 2 {
			ctx.push(cmd, "E_TRACE_STEP", `command form is (command "<name>")`)
		} else {
			name := requireString(ctx, cmd.Items[1], "E_TRACE_STEP", "resolved command")
			if name != nil && name.Value == "" {
				ctx.push(cmd.Items[1], "E_TRACE_STEP", "resolved command must not be empty")
			}
		}
	}
	effectCount, diffCount := 0, 0
	sawDiff := false
	for i := 3; i < len(children); i++ {
		child := children[i]
		head, hasHead := headOf(child)
		if hasHead && head == "effect" {
			if sawDiff {
				ctx.push(child, "E_TRACE_STEP", "effects must precede diffs in a step")
				continue
			}
			effectCount++
			if len(child.Items) < 2 {
				ctx.push(child, "E_TRACE_STEP", `effect form is (effect "<name>" [args...])`)
				continue
			}
			name := requireString(ctx, child.Items[1], "E_TRACE_STEP", "effect name")
			if name != nil && name.Value == "" {
				ctx.push(child.Items[1], "E_TRACE_STEP", "effect name must not be empty")
			}
			for j := 2; j < len(child.Items); j++ {
				validateScalarArg(ctx, child.Items[j], "E_TRACE_EFFECT", "effect arg")
			}
			continue
		}
		if hasHead && head == "diff" {
			sawDiff = true
			diffCount++
			if len(child.Items) != 4 {
				ctx.push(child, "E_TRACE_STEP", `diff form is (diff "<key>" <old> <new>)`)
				continue
			}
			key := requireString(ctx, child.Items[1], "E_TRACE_DIFF", "diff key")
			if key != nil && (key.Value == "" || whitespaceRe.MatchString(key.Value)) {
				ctx.push(child.Items[1], "E_TRACE_DIFF", "diff key must be non-empty without whitespace")
			}
			oldOk := validateScalarArg(ctx, child.Items[2], "E_TRACE_DIFF", "diff old")
			newOk := validateScalarArg(ctx, child.Items[3], "E_TRACE_DIFF", "diff new")
			if oldOk && newOk && scalarEqual(child.Items[2], child.Items[3]) {
				ctx.push(child, "E_TRACE_DIFF", "diff old and new values are identical")
			}
			continue
		}
		ctx.push(child, "E_TRACE_STEP", "unexpected step field "+headText(child)+"; expected effect or diff")
	}
	if effectCount == 0 && diffCount == 0 {
		ctx.push(rec, "E_TRACE_STEP", "step must record at least one effect or diff")
	}
}
