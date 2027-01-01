//go:build cgo

package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func wsRegexRunInfo(t *testing.T, svc *contextService, work, rootRel, query string,
	caseSensitive, recurse bool, limit, timeoutMs int) (workspaceSearchResult, bool, bool) {
	t.Helper()
	matcher, err := compileWorkspaceSearchMatcher(query, true, caseSensitive)
	if err != nil {
		t.Fatalf("compile regex %q: %v", query, err)
	}
	fullRoot := resolveWorkPath(work, rootRel)
	return svc.runWorkspaceSearchTaskInfo(work, rootRel, fullRoot, "search-test", matcher,
		"regex", caseSensitive, recurse, limit, timeoutMs,
		make(chan struct{}), make(chan struct{}))
}

func wsRegexBaselineOpts(t *testing.T, work, rootRel, query string,
	caseSensitive, recurse bool, limit, timeoutMs int) (workspaceSearchResult, bool) {
	t.Helper()
	matcher, err := compileWorkspaceSearchMatcher(query, true, caseSensitive)
	if err != nil {
		t.Fatalf("compile regex %q: %v", query, err)
	}
	fullRoot := resolveWorkPath(work, rootRel)
	return runWorkspaceSearchAt(work, rootRel, fullRoot, "search-test", matcher,
		"regex", caseSensitive, recurse, limit, timeoutMs,
		make(chan struct{}), make(chan struct{}))
}

func wsRegexAssertParityOpts(t *testing.T, svc *contextService, work, rootRel, query string,
	caseSensitive, recurse bool, limit, timeoutMs int, wantUsed bool) workspaceSearchResult {
	t.Helper()
	got, stopped, used := wsRegexRunInfo(t, svc, work, rootRel, query, caseSensitive, recurse, limit, timeoutMs)
	want, bstopped := wsRegexBaselineOpts(t, work, rootRel, query, caseSensitive, recurse, limit, timeoutMs)
	if wsRegexStopped(t, stopped, bstopped, query, caseSensitive, rootRel, recurse, limit) {
		return got
	}
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		t.Fatalf("regex fast/baseline mismatch root=%q ci=%v recurse=%v limit=%d q=%q:\n got: %s\nwant: %s",
			rootRel, !caseSensitive, recurse, limit, query, gb, wb)
	}
	if got.Status == "complete" && used != wantUsed {
		t.Fatalf("regex fast path used=%v want=%v for root=%q ci=%v recurse=%v q=%q",
			used, wantUsed, rootRel, !caseSensitive, recurse, query)
	}
	return got
}

func wsRegexStopped(t *testing.T, stopped, bstopped bool, query string, caseSensitive bool, rootRel string, recurse bool, limit int) bool {
	t.Helper()
	if stopped != bstopped {
		t.Fatalf("regex stopped mismatch fast=%v baseline=%v q=%q", stopped, bstopped, query)
	}
	if stopped {
		t.Fatalf("regex search unexpectedly stopped q=%q root=%q ci=%v recurse=%v limit=%d",
			query, rootRel, !caseSensitive, recurse, limit)
	}
	return false
}

func wsRegexFixture(t *testing.T, work string) {
	t.Helper()
	wsFTSWriteText(t, work, "a.txt", "needle token alpha\nNeedle Token BETA\nprefix needle.*token suffix\n")
	wsFTSWriteText(t, work, "b.txt", "nothing here\nfoo bar baz\nneedle_token_joined\n")
	wsFTSWriteText(t, work, "special.txt",
		"a.c literal\nabc regex\nquote \"x\" here\nback\\slash here\nN.edle dle\nneedle\ttoken tab\nneedle\x20token literal\n")
	wsFTSWriteText(t, work, "sub/deep/c.txt", "alpha N.edle Endle\nneedle token deep\n中文 needle 测试\n中文测 needle combined\n")
	wsFTSWriteText(t, work, "unicode.txt", "中文测试文本\nneedle unicode\n\u212Aelvin line\n\u017Fun line\n")
	wsFTSWriteText(t, work, ".git/config", "needle git should be skipped\n")
	wsFTSWriteText(t, work, "pic.png", "needle png ext\n")
	wsFTSWrite(t, work, "invalid-utf8.txt", []byte{0xff, 'n', 'e', 'e', 'd', 'l', 'e', ' ', 't', 'o', 'k', 'e', 'n', '\n'})
	var many strings.Builder
	for i := 0; i < workspaceSearchMaxMatchesPerFile+30; i++ {
		many.WriteString("needle token cap line\n")
	}
	wsFTSWriteText(t, work, "many.txt", many.String())
}

func TestWorkspaceSearchRegexFastPathParityEligible(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsRegexFixture(t, work)
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	before := wsFTSSnapshotTree(t, work)

	patterns := []struct {
		query string
		ci    bool
	}{
		{"needle", true},
		{"needle.*token", true},
		{"^needle", true},
		{"needle$", true},
		{`\bneedle\b`, true},
		{`(?:needle){1,3}`, true},
		{`(?:needle)+`, true},
		{`(?:needle|needle)`, true},
		{`(?:needle.*foo|needle.*bar)`, true},
		{`[Nn]eedle`, true},
		{`needle[0-9]+`, true},
		{`needle\s+token`, true},
		{`N.edle`, true},
		{`a\.c`, true},
		{`quote "x"`, true},
		{`back\\slash`, true},
		{`needle\x20token`, true},
		{`(?s)needle.*token`, true},
		{`(?m)^needle`, true},
		{`中文测.*needle`, true},
		{`(?i)NEEDLE`, true},
		{`(?i)kel`, true},
		{"Needle", false},
		{"needle.*token", false},
		{"kel", false},
		{"中文测", true},
		{"a\\.c", false},
	}
	for _, p := range patterns {
		wsRegexAssertParityOpts(t, svc, work, ".", p.query, p.ci, true,
			workspaceSearchDefaultLimit, 5000, true)
	}
	wsFTSAssertSafeIndex(t, rt)
	if got := wsFTSSnapshotTree(t, work); got != before {
		t.Fatalf("regex fast searches mutated workspace")
	}
}

func TestWorkspaceSearchRegexSubdirRecurseAndCapsParity(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsRegexFixture(t, work)
	wsFTSWriteText(t, work, "sub/many.txt", strings.Repeat("needle token sub\n", workspaceSearchMaxMatchesPerFile+30))
	wsFTSWriteText(t, work, "sub/deep/more.txt", "needle token deeper\n")
	wsFTSWriteText(t, work, "sub/upper.txt", "Needle TOKEN sub\nKEL sub\n")
	svc := &contextService{runtimeDir: t.TempDir()}
	for _, tc := range []struct {
		rootRel string
		query   string
		ci      bool
		recurse bool
		limit   int
	}{
		{"sub", "needle.*token", true, true, workspaceSearchDefaultLimit},
		{"sub/deep", "needle.*token", true, true, workspaceSearchDefaultLimit},
		{"sub", "[Nn]eedle", true, false, workspaceSearchDefaultLimit},
		{".", "needle.*token", true, false, workspaceSearchDefaultLimit},
		{"sub", "(?i)kel", true, true, workspaceSearchDefaultLimit},
		{"sub", "needle.*token", false, true, workspaceSearchDefaultLimit},
		{"sub/deep", "needle.*token", false, false, workspaceSearchDefaultLimit},
		{"sub", "a\\.c", true, true, workspaceSearchDefaultLimit},
		{"sub", "needle.*token", true, true, 1},
		{"sub", "needle.*token", true, true, 3},
		{"sub", "needle.*token", true, true, 7},
		{"sub", "[Nn]eedle", true, true, 2},
	} {
		wsRegexAssertParityOpts(t, svc, work, tc.rootRel, tc.query, tc.ci, tc.recurse,
			tc.limit, 5000, true)
	}
	// Shallow root caps/order parity with per-file cap.
	got := wsRegexAssertParityOpts(t, svc, work, ".", "needle.*token", true, false,
		workspaceSearchDefaultLimit, 5000, true)
	for _, m := range got.Matches {
		if strings.Contains(m.Path, "/") {
			t.Fatalf("recurse=false root returned nested path %q", m.Path)
		}
	}
	wsFTSAssertSafeIndex(t, svc.runtimeDir)
}

func TestWorkspaceSearchRegexFallbackNoLiteralAndNoIndex(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	wsRegexFixture(t, work)
	fallbacks := []struct {
		query string
		ci    bool
	}{
		{"n.e", true},
		{`(?:needle)?`, true},
		{`(?:needle){0,3}`, true},
		{`a|b`, true},
		{`(?:foo|bar)`, true},
		{`needle|zebra`, true},
		{`\w+`, true},
		{`.*`, true},
		{`(?i)中文测`, true},
		{`a.c|needle`, true},
		{`n[\s\S]*e`, true},
		{"中文测", false}, // non-ASCII literal under (?i) needs Unicode fold candidates
	}
	for _, tc := range fallbacks {
		rt := t.TempDir()
		svc := &contextService{runtimeDir: rt}
		matcher, err := compileWorkspaceSearchMatcher(tc.query, true, tc.ci)
		if err != nil {
			t.Fatalf("compile %q: %v", tc.query, err)
		}
		if matcher.ftsRegexOK {
			t.Fatalf("fallback pattern %q (ci=%v) unexpectedly extracted literal %q", tc.query, !tc.ci, matcher.ftsQuery)
		}
		wsRegexAssertParityOpts(t, svc, work, ".", tc.query, tc.ci, true,
			workspaceSearchDefaultLimit, 5000, false)
		if _, err := os.Lstat(filepath.Join(rt, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
			t.Fatalf("fallback regex %q created an index (err=%v)", tc.query, err)
		}
	}
}

func TestWorkspaceSearchRegexCancelStopTimeout(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	for i := 0; i < 250; i++ {
		wsFTSWriteText(t, work, fmt.Sprintf("bulk/f%04d.txt", i), strings.Repeat("no match line here\n", 20))
	}
	wsFTSWriteText(t, work, "hit.txt", "needle target\nneedle 123 target\n")
	rt := t.TempDir()
	svc := &contextService{runtimeDir: rt}
	query := `needle.*target`
	matcher, err := compileWorkspaceSearchMatcher(query, true, true)
	if err != nil {
		t.Fatal(err)
	}

	// Pre-cancelled search matches scanner cancellation semantics.
	cancel := make(chan struct{})
	close(cancel)
	fastRes, fastStopped, _ := svc.runWorkspaceSearchTaskInfo(work, ".", work, "search-test", matcher,
		"regex", true, true, workspaceSearchDefaultLimit, 5000, cancel, make(chan struct{}))
	baseRes, baseStopped := runWorkspaceSearchAt(work, ".", work, "search-test", matcher,
		"regex", true, true, workspaceSearchDefaultLimit, 5000, cancel, make(chan struct{}))
	if fastStopped || baseStopped || !reflect.DeepEqual(fastRes, baseRes) ||
		!fastRes.Cancelled || fastRes.Status != "cancelled" {
		t.Fatalf("regex pre-cancel mismatch: fast=%+v base=%+v stopped=%v/%v", fastRes, baseRes, fastStopped, baseStopped)
	}

	// Closed stop channel returns stopped=true.
	stop := make(chan struct{})
	close(stop)
	if _, stopped, _ := svc.runWorkspaceSearchTaskInfo(work, ".", work, "search-test", matcher,
		"regex", true, true, workspaceSearchDefaultLimit, 5000, make(chan struct{}), stop); !stopped {
		t.Fatalf("regex closed stop channel did not stop")
	}

	// Timeout stays bounded and reports timed_out for the fast path.
	start := time.Now()
	res, stopped := svc.runWorkspaceSearchTask(work, ".", work, "search-test", matcher,
		"regex", true, true, workspaceSearchDefaultLimit, 1, make(chan struct{}), make(chan struct{}))
	if stopped {
		t.Fatal("timeout regex search stopped")
	}
	if !res.TimedOut || res.Status != "timed_out" {
		t.Fatalf("regex timeout result = %+v", res)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("regex timeout took too long: %v", elapsed)
	}
}

func TestWorkspaceSearchRegexFuzzPropertyParity(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	alphabet := []rune("abABcCkKsS012 ._-/:;\"\\\t\né中😀ßΣ\u212A\u017F")
	var state uint32 = 0x51f15e
	next := func() int {
		state = state*1664525 + 1013904223
		return int((state >> 8) & 0x7fffffff)
	}
	var frags []string
	for i := 0; i < 24; i++ {
		n := 3 + next()%5
		var b strings.Builder
		for j := 0; j < n; j++ {
			b.WriteRune(alphabet[next()%len(alphabet)])
		}
		f := b.String()
		if utf8.ValidString(f) && strings.IndexByte(f, 0) < 0 && utf8.RuneCountInString(f) >= 3 {
			frags = append(frags, f)
		}
	}
	// Deterministic content with fragments embedded, plus tricky alphabet noise.
	for f := 0; f < 12; f++ {
		var b strings.Builder
		for line := 0; line < 8; line++ {
			if len(frags) > 0 && (line+f)%2 == 0 {
				b.WriteString(frags[(line*7+f*5)%len(frags)])
				b.WriteString(" middle ")
			}
			for i := 0; i < 10; i++ {
				b.WriteRune(alphabet[next()%len(alphabet)])
			}
			if len(frags) > 0 && (line+f)%3 == 0 {
				b.WriteString(frags[(line*11+f*3)%len(frags)])
			}
			b.WriteByte('\n')
		}
		wsFTSWriteText(t, work, fmt.Sprintf("fuzz/f%02d.txt", f), b.String())
	}
	wsFTSWriteText(t, work, "fuzz/kelvin.txt", "\u212Aelvin \u017Fun kel needle\n")
	svc := &contextService{runtimeDir: t.TempDir()}
	var patterns []string
	for i, f := range frags {
		q := regexp.QuoteMeta(f)
		patterns = append(patterns, q)
		switch i % 6 {
		case 0:
			patterns = append(patterns, "^"+q)
		case 1:
			patterns = append(patterns, q+"$")
		case 2:
			patterns = append(patterns, q+`[0-9]*`)
		case 3:
			patterns = append(patterns, `(?:`+q+`).*`+regexp.QuoteMeta("middle"))
		case 4:
			patterns = append(patterns, `(?:`+q+`|`+q+`.*`+regexp.QuoteMeta("middle")+`)`)
		case 5:
			patterns = append(patterns, `(?:`+q+`){1,2}`)
		}
	}
	patterns = append(patterns,
		"(?i)needle", "(?i)kel", `(?s)needle.*middle`, `(?m)^needle`, `needle.*token`,
		`[Nn]eedle.*token`, `\bneedle\b`, `a\.c`, `quote "x"`, `back\\slash`,
	)
	for i := 0; i < 30; i++ {
		patterns = append(patterns, fmt.Sprintf(`(?i)%s`,
			regexp.QuoteMeta(frags[next()%len(frags)])))
	}
	for i, q := range patterns {
		ci := true
		if i%17 == 0 {
			ci = false
		}
		rootRel := "."
		recurse := true
		if i%9 == 0 {
			rootRel = "fuzz"
		} else if i%11 == 0 {
			recurse = false
		}
		wsRegexAssertParityOptsAny(t, svc, work, rootRel, q, ci, recurse, 50, 5000)
	}
	wsFTSAssertSafeIndex(t, svc.runtimeDir)
}

// wsRegexAssertParityOptsAnyUsed compares parity and optionally accepts either
// fast or scanner use (for generated patterns with uncertain extraction).
func wsRegexAssertParityOptsAny(t *testing.T, svc *contextService, work, rootRel, query string,
	caseSensitive, recurse bool, limit, timeoutMs int) workspaceSearchResult {
	t.Helper()
	got, stopped, _ := wsRegexRunInfo(t, svc, work, rootRel, query, caseSensitive, recurse, limit, timeoutMs)
	want, bstopped := wsRegexBaselineOpts(t, work, rootRel, query, caseSensitive, recurse, limit, timeoutMs)
	wsRegexStopped(t, stopped, bstopped, query, caseSensitive, rootRel, recurse, limit)
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.Marshal(got)
		wb, _ := json.Marshal(want)
		t.Fatalf("regex fast/baseline mismatch root=%q ci=%v recurse=%v q=%q:\n got: %s\nwant: %s",
			rootRel, !caseSensitive, recurse, query, gb, wb)
	}
	return got
}
