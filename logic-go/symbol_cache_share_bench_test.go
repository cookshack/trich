//go:build cgo

package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildSymbolShareBenchFixture(b *testing.B, fileCount int) (string, []symbolRoot) {
	b.Helper()
	work := b.TempDir()
	for i := 0; i < fileCount; i++ {
		var body strings.Builder
		fmt.Fprintf(&body, "int fn_%d(int x) {\n", i)
		for j := 0; j < 8; j++ {
			fmt.Fprintf(&body, "  int local_%d_%d = x + %d;\n", i, j, j)
		}
		fmt.Fprintf(&body, "  return fn_%d_%d(local_%d_0);\n}\n", i, i, i)
		path := filepath.Join(work, "src", fmt.Sprintf("mod%d", i%8), fmt.Sprintf("f%d.c", i))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body.String()), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	canon, ok := resolveCanonicalAllowMissing(work)
	if !ok {
		canon = work
	}
	return work, []symbolRoot{{ID: "root-0", Alias: ".", Abs: work, Canon: canon}}
}

func benchSymbolSyncIndex(b *testing.B, work string, roots []symbolRoot, contextID string, enabled bool) *symbolIndex {
	b.Helper()
	idx := newSymbolIndex(work, roots[0].Canon, contextID, roots)
	idx.cacheEnabled = enabled
	ctx := &symbolQueryCtx{
		workAbs: work, workCanon: roots[0].Canon, roots: roots, contextID: contextID,
	}
	if err := idx.syncDiskLocked(ctx); err != nil {
		b.Fatal(err)
	}
	idx.closeFSWatches()
	return idx
}

// BenchmarkSymbolIndexSecondContextCache measures building a second context on
// the same canonical roots. With shared caches it loads the seed context's SQLite
// cache; cold_no_cache is the no-persisted-cache parse baseline.
func BenchmarkSymbolIndexSecondContextCache(b *testing.B) {
	work, roots := buildSymbolShareBenchFixture(b, 250)
	cacheRoot := b.TempDir()
	b.Setenv("XDG_CACHE_HOME", cacheRoot)
	_ = benchSymbolSyncIndex(b, work, roots, "seed-context", true)

	b.Run("shared_context", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		warmTotal := 0.0
		for i := 0; i < b.N; i++ {
			idx := benchSymbolSyncIndex(b, work, roots, fmt.Sprintf("ctx-%d", i), true)
			if idx.cacheWarm {
				warmTotal++
			}
		}
		b.StopTimer()
		if b.N > 0 {
			b.ReportMetric(warmTotal/float64(b.N), "warm_rate")
		}
	})

	b.Run("cold_no_cache", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = benchSymbolSyncIndex(b, work, roots, fmt.Sprintf("cold-%d", i), false)
		}
	})
}
