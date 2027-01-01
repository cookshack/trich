//go:build cgo

package logic

import (
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkRefreshSessionHistoryPersistedScanCache measures a fresh context's
// cold refresh for a 300-session opencode store when a matching persisted
// catalog scan row exists (no opencode.db scan) versus a cold scan with no
// persisted catalog database.
func BenchmarkRefreshSessionHistoryPersistedScanCache(b *testing.B) {
	source := buildSessionStoreFixture(b, 300, 20)
	baseDir := filepath.Dir(source)
	runtimeDir := filepath.Join(baseDir, "runtime")
	bufferDir := filepath.Join(runtimeDir, "opencode", "buffers", "buf-bench", "data")
	if err := os.MkdirAll(bufferDir, 0o700); err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		b.Fatal(err)
	}
	storePath := filepath.Join(bufferDir, "opencode.db")
	if err := os.WriteFile(storePath, data, 0o600); err != nil {
		b.Fatal(err)
	}
	b.Setenv("HOME", baseDir)
	b.Setenv("XDG_STATE_HOME", filepath.Join(baseDir, "xdg-state"))
	b.Setenv("XDG_DATA_HOME", filepath.Join(baseDir, "xdg-data"))
	b.Setenv("TRICH_OPENCODE_RUNTIME", "")
	catalogPath := filepath.Join(runtimeDir, "code-sessions-catalog.sqlite")

	removeCatalog := func() {
		_ = os.Remove(catalogPath)
		_ = os.Remove(catalogPath + "-journal")
		_ = os.Remove(catalogPath + "-wal")
		_ = os.Remove(catalogPath + "-shm")
	}

	b.Run("persisted_hit", func(b *testing.B) {
		removeCatalog()
		prime := &contextService{
			runtimeDir: runtimeDir,
			vm:         newViewManager(),
			containers: map[string]*containerBuffer{},
		}
		prime.refreshSessionHistory()
		if n := len(prime.sessionCatalog); n != 300 {
			b.Fatalf("prime catalog=%d want 300", n)
		}
		prime.closeSessionCatalogWriter()
		state, ok := sessionCatalogSQLiteLoadState(catalogPath)
		if !ok || len(state.StoreScans) != 1 || len(state.StoreScans[storePath].sessions) != 300 {
			b.Fatalf("prime persisted scan missing: ok=%v scans=%d", ok, len(state.StoreScans))
		}

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			svc := &contextService{
				runtimeDir: runtimeDir,
				vm:         newViewManager(),
				containers: map[string]*containerBuffer{},
			}
			svc.refreshSessionHistory()
			if n := len(svc.sessionCatalog); n != 300 {
				b.Fatalf("catalog=%d want 300", n)
			}
			svc.closeSessionCatalogWriter()
		}
	})

	b.Run("cold_scan", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			removeCatalog()
			svc := &contextService{
				runtimeDir: runtimeDir,
				vm:         newViewManager(),
				containers: map[string]*containerBuffer{},
			}
			b.StartTimer()
			svc.refreshSessionHistory()
			b.StopTimer()
			if n := len(svc.sessionCatalog); n != 300 {
				b.Fatalf("catalog=%d want 300", n)
			}
			svc.closeSessionCatalogWriter()
		}
	})
}
