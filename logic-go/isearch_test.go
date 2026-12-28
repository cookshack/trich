package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isearchType(core *SliceCore, text string) SliceResult {
	ev := SliceEvent{Type: SLICE_EVENT_TYPE, S1: text, HasS1: true}
	var res SliceResult
	sliceApply(core, ev, &res)
	return res
}

func startISearch(t *testing.T, core *SliceCore, needle string) SliceResult {
	t.Helper()
	res := editKey(core, "C-s")
	if !res.OK || !core.PromptActive || core.PromptKind != "search" ||
		!core.SearchActive {
		t.Fatalf("C-s did not start search: res=%+v core=%+v", res, core)
	}
	res = isearchType(core, needle)
	if !res.OK || core.PromptText != needle {
		t.Fatalf("search text %q mismatch res=%+v prompt=%q", needle, res, core.PromptText)
	}
	return res
}

func hasEffect(res SliceResult, name string) bool {
	for _, e := range res.Effects {
		if e.Name == name {
			return true
		}
	}
	return false
}

func countDiffKey(res SliceResult, key string) int {
	n := 0
	for _, d := range res.Diffs {
		if d.Key == key {
			n++
		}
	}
	return n
}

func diffValue(res SliceResult, key string) (Diff, bool) {
	for _, d := range res.Diffs {
		if d.Key == key {
			return d, true
		}
	}
	return Diff{}, false
}

func assertSearchCleared(t *testing.T, core *SliceCore, res SliceResult) {
	t.Helper()
	if core.PromptActive || core.PromptKind != "minibuffer" || core.PromptText != "" ||
		core.PromptCursor != 0 || core.SearchActive || core.SearchHasMatch {
		t.Fatalf("search prompt not cleared: res=%+v core=%+v", res, core)
	}
	if !hasEffect(res, "search-exit") {
		t.Fatalf("missing search-exit effect: %+v", res.Effects)
	}
}

func TestISearchExitOnMovementKeys(t *testing.T) {
	t.Parallel()

	// C-f ends isearch, keeps the match point, then moves forward once.
	core := newEditCore("cat dog cat\n")
	startISearch(t, core, "cat")
	if curBuf(core).Point != 3 || !core.SearchHasMatch {
		t.Fatalf("search setup point=%d hasMatch=%v", curBuf(core).Point, core.SearchHasMatch)
	}
	res := editKey(core, "C-f")
	if !res.OK || res.Command != "forward char" {
		t.Fatalf("C-f result mismatch: %+v", res)
	}
	assertSearchCleared(t, core, res)
	if b := curBuf(core); b.Point != 4 || b.Text != "cat dog cat\n" || b.Modified {
		t.Fatalf("C-f exit state mismatch point=%d text=%q mod=%v",
			b.Point, b.Text, b.Modified)
	}
	if !hasEffect(res, "move-point") {
		t.Fatalf("C-f missing move-point effect: %+v", res.Effects)
	}
	if d, ok := diffValue(res, "prompt.active"); !ok || d.Old.I != 1 || d.New.I != 0 {
		t.Fatalf("C-f prompt.active diff mismatch: %+v", res.Diffs)
	}
	if countDiffKey(res, "prompt.active") != 1 {
		t.Fatalf("C-f duplicate prompt.active diffs: %+v", res.Diffs)
	}
	if d, ok := diffValue(res, "prompt.kind"); !ok || d.Old.S != "search" || d.New.S != "minibuffer" {
		t.Fatalf("C-f prompt.kind diff mismatch: %+v", res.Diffs)
	}
	if d, ok := diffValue(res, "prompt.text"); !ok || d.Old.S != "cat" || d.New.S != "" {
		t.Fatalf("C-f prompt.text diff mismatch: %+v", res.Diffs)
	}
	if d, ok := diffValue(res, "buffer.edit.txt.point"); !ok || d.Old.I != 3 || d.New.I != 4 {
		t.Fatalf("C-f point diff mismatch: %+v", res.Diffs)
	}

	// C-b ends isearch and moves backward once from the same match point.
	core = newEditCore("cat dog cat\n")
	startISearch(t, core, "cat")
	res = editKey(core, "C-b")
	if !res.OK || res.Command != "backward char" {
		t.Fatalf("C-b result mismatch: %+v", res)
	}
	assertSearchCleared(t, core, res)
	if curBuf(core).Point != 2 {
		t.Fatalf("C-b exit point=%d want 2", curBuf(core).Point)
	}

	// C-a/C-e run line start/end; C-n/C-p run next/previous line.
	core = newEditCore("one\ncat dog\nthree\n")
	startISearch(t, core, "cat")
	// Match starts at byte 4 and ends at 7.
	res = editKey(core, "C-e")
	assertSearchCleared(t, core, res)
	if res.Command != "line end" || curBuf(core).Point != 11 {
		t.Fatalf("C-e exit mismatch command=%q point=%d", res.Command, curBuf(core).Point)
	}
	core = newEditCore("one\ncat dog\nthree\n")
	startISearch(t, core, "cat")
	res = editKey(core, "C-a")
	assertSearchCleared(t, core, res)
	if res.Command != "line start" || curBuf(core).Point != 4 {
		t.Fatalf("C-a exit mismatch command=%q point=%d", res.Command, curBuf(core).Point)
	}
	core = newEditCore("one\ntwo\ncat dog\nfour\n")
	startISearch(t, core, "cat")
	res = editKey(core, "C-n")
	assertSearchCleared(t, core, res)
	if res.Command != "next line" || curBuf(core).Point != 19 {
		t.Fatalf("C-n exit mismatch command=%q point=%d", res.Command, curBuf(core).Point)
	}
	core = newEditCore("one\ncat dog\nthree\n")
	startISearch(t, core, "cat")
	res = editKey(core, "C-p")
	assertSearchCleared(t, core, res)
	if res.Command != "previous line" || curBuf(core).Point != 3 {
		t.Fatalf("C-p exit mismatch command=%q point=%d", res.Command, curBuf(core).Point)
	}

	// Direct arrow tokens alias the movement commands.
	for _, tc := range []struct {
		key    string
		text   string
		needle string
		want   int
		cmd    string
	}{
		{"Right", "aX\n", "a", 2, "forward char"},
		{"ArrowRight", "aX\n", "a", 2, "forward char"},
		{"Left", "Xa\n", "X", 0, "backward char"},
		{"ArrowLeft", "Xa\n", "X", 0, "backward char"},
		{"Down", "ab\ncd\nef\n", "cd", 8, "next line"},
		{"ArrowDown", "ab\ncd\nef\n", "cd", 8, "next line"},
		{"Up", "ab\ncd\nef\n", "cd", 2, "previous line"},
		{"ArrowUp", "ab\ncd\nef\n", "cd", 2, "previous line"},
	} {
		core = newEditCore(tc.text)
		startISearch(t, core, tc.needle)
		res = editKey(core, tc.key)
		assertSearchCleared(t, core, res)
		if res.Command != tc.cmd || curBuf(core).Point != tc.want {
			t.Fatalf("%s mismatch command=%q point=%d want=%q/%d",
				tc.key, res.Command, curBuf(core).Point, tc.cmd, tc.want)
		}
	}
}

func TestISearchLocalKeysAndUnboundNoOp(t *testing.T) {
	t.Parallel()

	// Backspace removes the last query rune and reflects failed state echo.
	core := newEditCore("abcabc\n")
	startISearch(t, core, "abc")
	if curBuf(core).Point != 3 || core.Echo != "" {
		t.Fatalf("search setup point=%d echo=%q", curBuf(core).Point, core.Echo)
	}
	isearchType(core, "z")
	if core.PromptText != "abcz" || core.Echo != "Search failed" || curBuf(core).Point != 0 {
		t.Fatalf("failed search state mismatch prompt=%q echo=%q point=%d",
			core.PromptText, core.Echo, curBuf(core).Point)
	}
	res := editKey(core, "Backspace")
	if !res.OK || !core.PromptActive || core.PromptText != "abc" ||
		core.Echo != "" || curBuf(core).Point != 3 {
		t.Fatalf("Backspace search-local mismatch res=%+v prompt=%q echo=%q point=%d",
			res, core.PromptText, core.Echo, curBuf(core).Point)
	}
	res = editKey(core, "Backspace")
	if !core.PromptActive || core.PromptText != "ab" || curBuf(core).Point != 2 {
		t.Fatalf("second Backspace mismatch prompt=%q point=%d",
			core.PromptText, curBuf(core).Point)
	}
	isearchType(core, "c")
	if core.PromptText != "abc" || curBuf(core).Point != 3 {
		t.Fatalf("retype after Backspace mismatch prompt=%q point=%d",
			core.PromptText, curBuf(core).Point)
	}

	// C-w adds a word to the query (current needle + separator + next word).
	core = newEditCore("foo bar foo baz\n")
	startISearch(t, core, "foo")
	res = editKey(core, "C-w")
	if !res.OK || !core.PromptActive || core.PromptText != "foo bar" ||
		curBuf(core).Point != 7 || curBuf(core).Modified ||
		res.Command != "add word to search" {
		t.Fatalf("C-w add word mismatch res=%+v prompt=%q point=%d mod=%v",
			res, core.PromptText, curBuf(core).Point, curBuf(core).Modified)
	}
	if !hasEffect(res, "search") {
		t.Fatalf("C-w missing search effect: %+v", res.Effects)
	}
	// With an empty needle C-w picks the next alnum word.
	core = newEditCore("  alpha beta\n")
	editKey(core, "C-s")
	res = editKey(core, "C-w")
	if !core.PromptActive || core.PromptText != "  alpha" || curBuf(core).Point != 7 {
		t.Fatalf("empty C-w add word mismatch res=%+v prompt=%q point=%d",
			res, core.PromptText, curBuf(core).Point)
	}

	// Enter accepts at the match and C-g/Escape cancels to SearchOrigin.
	core = newEditCore("cat dog cat\n")
	editCommand(core, "set-point", "4")
	editKey(core, "C-s")
	isearchType(core, "cat")
	res = editKey(core, "Enter")
	if !res.OK || core.PromptActive || curBuf(core).Point != 11 {
		t.Fatalf("Enter accept mismatch res=%+v point=%d", res, curBuf(core).Point)
	}
	editCommand(core, "set-point", "4")
	startISearch(t, core, "cat")
	res = editKey(core, "C-g")
	if !res.OK || core.PromptActive || curBuf(core).Point != 4 {
		t.Fatalf("C-g cancel mismatch res=%+v point=%d", res, curBuf(core).Point)
	}
	startISearch(t, core, "cat")
	res = editKey(core, "Escape")
	if !res.OK || core.PromptActive || curBuf(core).Point != 4 {
		t.Fatalf("Escape cancel mismatch res=%+v point=%d", res, curBuf(core).Point)
	}

	// Delete is not search-local: it exits isearch and deletes forward.
	core = newEditCore("cat\n")
	startISearch(t, core, "ca")
	res = editKey(core, "Delete")
	assertSearchCleared(t, core, res)
	if res.Command != "delete-char" || curBuf(core).Text != "ca\n" ||
		curBuf(core).Point != 2 || !curBuf(core).Modified {
		t.Fatalf("Delete exit delete mismatch res=%+v buf=%+v", res, curBuf(core))
	}

	// Keys with no normal binding are safe no-ops while search stays active:
	// prompt text is not edited (C-u no longer clears the search query).
	core = newEditCore("cat dog\n")
	startISearch(t, core, "cat")
	for _, key := range []string{"C-u", "A-q"} {
		res = editKey(core, key)
		if !res.OK || res.Command != "none" || !hasEffect(res, "unbound-key") {
			t.Fatalf("%s unbound result mismatch: %+v", key, res)
		}
		if !core.PromptActive || core.PromptKind != "search" || core.PromptText != "cat" ||
			curBuf(core).Point != 3 || len(res.Diffs) != 0 {
			t.Fatalf("%s unbound no-op mismatch core=%+v diffs=%+v",
				key, core, res.Diffs)
		}
	}
}

func TestISearchExitOnPrefixesAndCommands(t *testing.T) {
	t.Parallel()

	// C-x C-f ends isearch at the match point and opens the normal minibuffer
	// prompt in the same event; the transient prompt.active diff collapses.
	core := newEditCore("cat dog cat\n")
	startISearch(t, core, "cat")
	res := editKey(core, "C-x C-f")
	if !res.OK || res.Command != "prompt-open" {
		t.Fatalf("C-x C-f result mismatch: %+v", res)
	}
	if !core.PromptActive || core.PromptKind != "minibuffer" || core.PromptText != "" ||
		core.SearchActive || core.SearchHasMatch || curBuf(core).Point != 3 ||
		curBuf(core).Text != "cat dog cat\n" {
		t.Fatalf("C-x C-f exit state mismatch core=%+v buf=%+v", core, curBuf(core))
	}
	if !hasEffect(res, "search-exit") || !hasEffect(res, "prompt-open") {
		t.Fatalf("C-x C-f effects mismatch: %+v", res.Effects)
	}
	if countDiffKey(res, "prompt.active") != 0 {
		t.Fatalf("C-x C-f prompt.active should coalesce away: %+v", res.Diffs)
	}
	if d, ok := diffValue(res, "prompt.kind"); !ok || d.Old.S != "search" || d.New.S != "minibuffer" {
		t.Fatalf("C-x C-f prompt.kind diff mismatch: %+v", res.Diffs)
	}
	if _, ok := diffValue(res, "buffer.edit.txt.point"); ok {
		t.Fatalf("C-x C-f should keep point unchanged: %+v", res.Diffs)
	}

	// C-x C-s exits isearch and saves normally.
	dir := t.TempDir()
	core = newEditCore("cat dog cat\n")
	core.WorkRoot = dir
	res = editKey(core, "C-s")
	isearchType(core, "cat")
	res = editKey(core, "C-x C-s")
	if !res.OK || res.Command != "save" {
		t.Fatalf("C-x C-s result mismatch: %+v", res)
	}
	if core.PromptActive || core.PromptKind != "minibuffer" || core.PromptText != "" ||
		core.SearchActive || core.SearchHasMatch || curBuf(core).Point != 3 {
		t.Fatalf("C-x C-s exit state mismatch core=%+v", core)
	}
	data, err := os.ReadFile(filepath.Join(dir, "edit.txt"))
	if err != nil || string(data) != "cat dog cat\n" {
		t.Fatalf("C-x C-s did not save buffer: err=%v data=%q", err, data)
	}
	if !hasEffect(res, "search-exit") || !hasEffect(res, "save") {
		t.Fatalf("C-x C-s effects mismatch: %+v", res.Effects)
	}

	// C-x C-c exits isearch and quits normally.
	core = newEditCore("cat dog cat\n")
	startISearch(t, core, "cat")
	res = editKey(core, "C-x C-c")
	if !res.OK || res.Command != "quit" || !core.Quit {
		t.Fatalf("C-x C-c result mismatch res=%+v quit=%v", res, core.Quit)
	}
	assertSearchCleared(t, core, res)
	if curBuf(core).Point != 3 {
		t.Fatalf("C-x C-c did not keep match point: %d", curBuf(core).Point)
	}

	// A C-x sequence with no normal binding still ends isearch and reports
	// the unbound sequence like Electron's regular-prefix fallback.
	core = newEditCore("cat dog cat\n")
	startISearch(t, core, "cat")
	res = editKey(core, "C-x z")
	if !res.OK || res.Command != "none" || !hasEffect(res, "unbound-key") {
		t.Fatalf("C-x z unbound result mismatch: %+v", res)
	}
	assertSearchCleared(t, core, res)
	if curBuf(core).Point != 3 {
		t.Fatalf("C-x z did not keep match point: %d", curBuf(core).Point)
	}

	// Commands not consumed by search exit isearch and execute normally.
	core = newEditCore("cat dog\nline2\n")
	startISearch(t, core, "cat")
	res = editCommand(core, "line end")
	if !res.OK || res.Command != "line end" {
		t.Fatalf("line end command result mismatch: %+v", res)
	}
	assertSearchCleared(t, core, res)
	if curBuf(core).Point != 7 {
		t.Fatalf("line end command point=%d want 7", curBuf(core).Point)
	}

	core = newEditCore("cat dog cat\n")
	startISearch(t, core, "cat")
	res = editCommand(core, "search-exit")
	if !res.OK || res.Command != "search-exit" {
		t.Fatalf("search-exit command result mismatch: %+v", res)
	}
	assertSearchCleared(t, core, res)
	if curBuf(core).Point != 3 {
		t.Fatalf("search-exit command point=%d want 3", curBuf(core).Point)
	}
	if len(res.Effects) != 1 || res.Effects[0].Name != "search-exit" {
		t.Fatalf("search-exit command duplicate effects: %+v", res.Effects)
	}

	// Inactive search-exit is still a valid no-op command.
	res = editCommand(core, "search-exit")
	if !res.OK || !hasEffect(res, "search-exit") {
		t.Fatalf("inactive search-exit mismatch: %+v", res)
	}

	// An unknown command error probe resolves no binding: search stays active
	// with the same prompt text and point.
	core = newEditCore("cat dog cat\n")
	startISearch(t, core, "cat")
	beforeText := curBuf(core).Text
	beforePoint := curBuf(core).Point
	res = editCommand(core, "no-such-command")
	if res.OK || !strings.Contains(res.Error, "unsupported command") {
		t.Fatalf("unknown command probe mismatch: %+v", res)
	}
	if !core.PromptActive || core.PromptKind != "search" || core.PromptText != "cat" ||
		curBuf(core).Point != beforePoint || curBuf(core).Text != beforeText {
		t.Fatalf("unknown command mutated active search: core=%+v buf=%+v res=%+v",
			core, curBuf(core), res)
	}
}

func TestISearchCaseFoldNoWrapAndLastQuery(t *testing.T) {
	t.Parallel()

	// Bred isearch is case-insensitive literal search.
	core := newEditCore("Cat DOG cat bird CAT\n")
	startISearch(t, core, "cAt")
	if curBuf(core).Point != 3 || !core.SearchHasMatch || core.SearchFailed ||
		core.SearchMatchStart != 0 || core.SearchMatchEnd != 3 ||
		core.PromptText != "cAt" {
		t.Fatalf("case-insensitive first match mismatch point=%d match=%d..%d failed=%v prompt=%q",
			curBuf(core).Point, core.SearchMatchStart, core.SearchMatchEnd,
			core.SearchFailed, core.PromptText)
	}
	res := editKey(core, "C-s")
	if !res.OK || core.PromptText != "cAt" || curBuf(core).Point != 11 ||
		core.SearchMatchStart != 8 || core.SearchMatchEnd != 11 {
		t.Fatalf("case-insensitive repeat mismatch prompt=%q point=%d match=%d..%d",
			core.PromptText, curBuf(core).Point, core.SearchMatchStart,
			core.SearchMatchEnd)
	}
	editKey(core, "C-s")
	if curBuf(core).Point != 20 || core.SearchMatchStart != 17 ||
		core.SearchMatchEnd != 20 {
		t.Fatalf("case-insensitive third match mismatch point=%d match=%d..%d",
			curBuf(core).Point, core.SearchMatchStart, core.SearchMatchEnd)
	}
	// Forward C-s repeat does not wrap past the last match.
	editKey(core, "C-s")
	if !core.SearchFailed || core.SearchHasMatch || curBuf(core).Point != 20 ||
		core.Echo != "Search failed" {
		t.Fatalf("forward no-wrap failure mismatch failed=%v has=%v point=%d echo=%q",
			core.SearchFailed, core.SearchHasMatch, curBuf(core).Point, core.Echo)
	}
	editKey(core, "C-g")

	// Backward C-r repeat does not wrap past the first match.
	core = newEditCore("cat dog cat\n")
	editCommand(core, "set-point", "12")
	res = editKey(core, "C-r")
	if !res.OK || !core.PromptActive || core.PromptKind != "search" ||
		core.PromptText != "" {
		t.Fatalf("bare C-r did not start backward search: %+v core=%+v", res, core)
	}
	isearchType(core, "cat")
	if curBuf(core).Point != 8 || !core.SearchHasMatch || !core.SearchBackward ||
		core.SearchMatchStart != 8 || core.SearchMatchEnd != 11 {
		t.Fatalf("backward case-insensitive match mismatch point=%d match=%d..%d backward=%v",
			curBuf(core).Point, core.SearchMatchStart, core.SearchMatchEnd,
			core.SearchBackward)
	}
	editKey(core, "C-r")
	if curBuf(core).Point != 0 || core.SearchMatchStart != 0 ||
		core.SearchMatchEnd != 3 {
		t.Fatalf("backward repeat mismatch point=%d match=%d..%d",
			curBuf(core).Point, core.SearchMatchStart, core.SearchMatchEnd)
	}
	editKey(core, "C-r")
	if !core.SearchFailed || core.SearchHasMatch || curBuf(core).Point != 0 {
		t.Fatalf("backward no-wrap failure mismatch failed=%v has=%v point=%d",
			core.SearchFailed, core.SearchHasMatch, curBuf(core).Point)
	}
	editKey(core, "C-g")

	// Two C-s in a row recalls the last completed search query (Enter or
	// keep-point exit), skips a match starting at origin, and cancel does not
	// overwrite the remembered query.
	core = newEditCore("cat dog cat bird cat\n")
	startISearch(t, core, "cat")
	editKey(core, "Enter")
	if core.SearchLastNeedle != "cat" || curBuf(core).Point != 3 {
		t.Fatalf("accept did not remember search query: last=%q point=%d",
			core.SearchLastNeedle, curBuf(core).Point)
	}
	editCommand(core, "set-point", "0")
	editKey(core, "C-s")
	res = editKey(core, "C-s")
	if !res.OK || !core.PromptActive || core.PromptKind != "search" ||
		core.PromptText != "cat" || curBuf(core).Point != 11 ||
		!core.SearchHasMatch || core.SearchFailed ||
		core.SearchMatchStart != 8 || core.SearchMatchEnd != 11 {
		t.Fatalf("double C-s previous-query recall mismatch prompt=%q point=%d match=%d..%d has=%v failed=%v",
			core.PromptText, curBuf(core).Point, core.SearchMatchStart,
			core.SearchMatchEnd, core.SearchHasMatch, core.SearchFailed)
	}
	if d, ok := diffValue(res, "prompt.text"); !ok || d.Old.S != "" || d.New.S != "cat" {
		t.Fatalf("double C-s prompt.text diff mismatch: %+v", res.Diffs)
	}
	editKey(core, "Escape")

	// Cancel does not overwrite the remembered query.
	editCommand(core, "set-point", "0")
	editKey(core, "C-s")
	isearchType(core, "bird")
	editKey(core, "Escape")
	if core.SearchLastNeedle != "cat" {
		t.Fatalf("cancel overwrote last query: %q", core.SearchLastNeedle)
	}
	// Keep-point exit updates the remembered query.
	editCommand(core, "set-point", "0")
	editKey(core, "C-s")
	isearchType(core, "bird")
	editKey(core, "C-f")
	if core.SearchLastNeedle != "bird" {
		t.Fatalf("keep-point exit did not update last query: %q", core.SearchLastNeedle)
	}
	editCommand(core, "set-point", "0")
	editKey(core, "C-s")
	editKey(core, "C-s")
	if core.PromptText != "bird" || curBuf(core).Point != 16 ||
		core.SearchMatchStart != 12 || core.SearchMatchEnd != 16 {
		t.Fatalf("recalled keep-point query mismatch prompt=%q point=%d match=%d..%d",
			core.PromptText, curBuf(core).Point, core.SearchMatchStart,
			core.SearchMatchEnd)
	}
	editKey(core, "Escape")

	// C-w add-word matches case-insensitively.
	core = newEditCore("cat dog\n")
	editKey(core, "C-s")
	isearchType(core, "CAT")
	editKey(core, "C-w")
	if core.PromptText != "cat dog" || curBuf(core).Point != 7 ||
		core.SearchMatchStart != 0 || core.SearchMatchEnd != 7 {
		t.Fatalf("case-insensitive C-w mismatch prompt=%q point=%d match=%d..%d",
			core.PromptText, curBuf(core).Point, core.SearchMatchStart,
			core.SearchMatchEnd)
	}
}
