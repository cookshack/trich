//go:build cgo

package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func wsBenchWriteFixture(b *testing.B, work string, files int) {
	b.Helper()
	var body strings.Builder
	body.WriteString("alpha beta gamma delta epsilon zeta eta theta iota kappa\n")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&body, "ordinary line %d with enough text to be realistic for scanning\n", i)
	}
	body.WriteString("warm follower line without the token\n")
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("dir%02d/file%03d.txt", i%10, i)
		content := body.String()
		if i%20 == 0 {
			content += "benchmark needle_token appears here\n"
		}
		if i%17 == 0 {
			content += "benchmark NEEDLE_TOKEN appears uppercase\n"
		}
		full := filepath.Join(work, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o666); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWorkspaceSearchWarmFirstSearch(b *testing.B) {
	work := b.TempDir()
	wsBenchWriteFixture(b, work, 200)
	matcher, err := compileWorkspaceSearchMatcher("needle_token", false, true)
	if err != nil {
		b.Fatal(err)
	}
	expected, stopped := runWorkspaceSearchAt(work, ".", work, "search-test", matcher,
		"literal", true, true, workspaceSearchDefaultLimit, 5000,
		make(chan struct{}), make(chan struct{}))
	if stopped || expected.MatchCount == 0 {
		b.Fatalf("baseline fixture stopped=%v matches=%d", stopped, expected.MatchCount)
	}
	runFast := func(svc *contextService) workspaceSearchResult {
		res, stop, _ := svc.runWorkspaceSearchTaskInfo(work, ".", work, "search-test", matcher,
			"literal", true, true, workspaceSearchDefaultLimit, 5000,
			make(chan struct{}), make(chan struct{}))
		if stop || !reflect.DeepEqual(res, expected) {
			b.Fatalf("fast path mismatch stopped=%v", stop)
		}
		return res
	}
	warmOnce := func(svc *contextService) {
		stop := make(chan struct{})
		ctrl := newWorkspaceSearchControl(time.Now().Add(5*time.Second), nil, stop)
		defer ctrl.close()
		if res := svc.workspaceFTSWarmRefresh(ctrl); res != wsWarmOK {
			b.Fatalf("warm refresh = %v", res)
		}
	}

	b.Run("BaselineScanner", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			res, stop := runWorkspaceSearchAt(work, ".", work, "search-test", matcher,
				"literal", true, true, workspaceSearchDefaultLimit, 5000,
				make(chan struct{}), make(chan struct{}))
			if stop || !reflect.DeepEqual(res, expected) {
				b.Fatal("baseline mismatch")
			}
		}
	})
	b.Run("NoBackgroundColdFirstSearch", func(b *testing.B) {
		base := b.TempDir()
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			rt := filepath.Join(base, fmt.Sprintf("rt-%d", i))
			if err := os.Mkdir(rt, 0o700); err != nil {
				b.Fatal(err)
			}
			svc := &contextService{runtimeDir: rt}
			b.StartTimer()
			runFast(svc)
		}
	})
	b.Run("BackgroundWarmBuild", func(b *testing.B) {
		base := b.TempDir()
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			rt := filepath.Join(base, fmt.Sprintf("rt-%d", i))
			if err := os.Mkdir(rt, 0o700); err != nil {
				b.Fatal(err)
			}
			svc := &contextService{core: &SliceCore{WorkRoot: work}, runtimeDir: rt}
			b.StartTimer()
			warmOnce(svc)
		}
	})
	b.Run("FirstSearchAfterBackgroundWarm", func(b *testing.B) {
		base := b.TempDir()
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			rt := filepath.Join(base, fmt.Sprintf("rt-%d", i))
			if err := os.Mkdir(rt, 0o700); err != nil {
				b.Fatal(err)
			}
			svc := &contextService{core: &SliceCore{WorkRoot: work}, runtimeDir: rt}
			warmOnce(svc)
			b.StartTimer()
			runFast(svc)
		}
	})
}

func BenchmarkWorkspaceSearchRegexFastPath(b *testing.B) {
	work := b.TempDir()
	wsBenchWriteFixture(b, work, 200)
	scenarios := []struct {
		name          string
		query         string
		caseSensitive bool
	}{
		{"CaseSensitiveConcat", `needle_token\s+appears`, true},
		{"CaseInsensitiveConcat", `NEEDLE_TOKEN.*appears`, false},
	}
	for _, sc := range scenarios {
		sc := sc
		matcher, err := compileWorkspaceSearchMatcher(sc.query, true, sc.caseSensitive)
		if err != nil {
			b.Fatal(err)
		}
		if !matcher.ftsRegexOK {
			b.Fatalf("%s: regex fast path not eligible (query=%q)", sc.name, sc.query)
		}
		expected, stopped := runWorkspaceSearchAt(work, ".", work, "search-test", matcher,
			"regex", sc.caseSensitive, true, workspaceSearchDefaultLimit, 5000,
			make(chan struct{}), make(chan struct{}))
		if stopped || expected.MatchCount == 0 {
			b.Fatalf("%s fixture stopped=%v matches=%d", sc.name, stopped, expected.MatchCount)
		}
		runFast := func(svc *contextService) workspaceSearchResult {
			res, stop, used := svc.runWorkspaceSearchTaskInfo(work, ".", work, "search-test", matcher,
				"regex", sc.caseSensitive, true, workspaceSearchDefaultLimit, 5000,
				make(chan struct{}), make(chan struct{}))
			if stop || !used || !reflect.DeepEqual(res, expected) {
				b.Fatalf("%s fast mismatch stop=%v used=%v", sc.name, stop, used)
			}
			return res
		}
		b.Run(sc.name+"/BaselineScanner", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				res, stop := runWorkspaceSearchAt(work, ".", work, "search-test", matcher,
					"regex", sc.caseSensitive, true, workspaceSearchDefaultLimit, 5000,
					make(chan struct{}), make(chan struct{}))
				if stop || !reflect.DeepEqual(res, expected) {
					b.Fatal("baseline mismatch")
				}
			}
		})
		b.Run(sc.name+"/WarmIndexFast", func(b *testing.B) {
			svc := &contextService{runtimeDir: b.TempDir()}
			runFast(svc) // warm the index once
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				runFast(svc)
			}
		})
	}
}
