//go:build cgo

package logic

import (
	"fmt"
	"testing"
)

func buildCatalogBenchmarkService(b *testing.B, entries, dirtyUpserts, dirtyDeletes int) (*contextService, []string) {
	b.Helper()
	svc := &contextService{
		runtimeDir:          b.TempDir(),
		sessionCatalog:      make(map[string]*codeSessionCatalogEntry, entries),
		sessionCatalogDirty: map[string]bool{},
	}
	for i := 0; i < entries; i++ {
		sid := fmt.Sprintf("ses_bench_%04d", i)
		svc.sessionCatalog[sid] = &codeSessionCatalogEntry{
			SessionID: sid, Title: fmt.Sprintf("Session %d", i),
			Work: "/bench/repo", Status: "idle", CreatedAt: int64(i + 1), UpdatedAt: int64(i + 1),
		}
	}
	for i := 0; i < dirtyDeletes; i++ {
		sid := fmt.Sprintf("ses_del_%04d", i)
		svc.sessionCatalog[sid] = &codeSessionCatalogEntry{
			SessionID: sid, Title: fmt.Sprintf("Deleted %d", i),
			Work: "/bench/repo", Status: "closed", Closed: true,
			CreatedAt: int64(i + 1), UpdatedAt: int64(i + 1),
		}
	}
	// Persist the initial rows so deletes remove existing entries.
	for sid := range svc.sessionCatalog {
		svc.markSessionCatalogDirty(sid)
	}
	svc.saveSessionCatalog()
	if len(svc.sessionCatalogDirty) != 0 {
		b.Fatalf("initial catalog save left %d dirty", len(svc.sessionCatalogDirty))
	}
	for i := 0; i < dirtyDeletes; i++ {
		delete(svc.sessionCatalog, fmt.Sprintf("ses_del_%04d", i))
	}
	dirtySids := make([]string, 0, dirtyUpserts+dirtyDeletes)
	for i := 0; i < dirtyUpserts; i++ {
		dirtySids = append(dirtySids, fmt.Sprintf("ses_bench_%04d", i))
	}
	for i := 0; i < dirtyDeletes; i++ {
		dirtySids = append(dirtySids, fmt.Sprintf("ses_del_%04d", i))
	}
	return svc, dirtySids
}

func BenchmarkSessionCatalogSave(b *testing.B) {
	for _, tc := range []struct {
		name         string
		entries      int
		dirtyUpserts int
		dirtyDeletes int
	}{
		{"single_dirty", 64, 1, 0},
		{"batch_64_dirty", 128, 32, 32},
	} {
		b.Run(tc.name, func(b *testing.B) {
			svc, dirtySids := buildCatalogBenchmarkService(b, tc.entries, tc.dirtyUpserts, tc.dirtyDeletes)
			path := svc.sessionCatalogPath()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, sid := range dirtySids {
					if e := svc.sessionCatalog[sid]; e != nil {
						e.UpdatedAt++
					}
					svc.markSessionCatalogDirty(sid)
				}
				svc.saveSessionCatalog()
				if len(svc.sessionCatalogDirty) != 0 {
					b.Fatalf("save left dirty entries")
				}
			}
			b.StopTimer()
			if entries, ok := sessionCatalogSQLiteLoad(path); !ok || len(entries) != tc.entries {
				b.Fatalf("catalog load after benchmark: ok=%v entries=%d want %d", ok, len(entries), tc.entries)
			}
		})
	}
}
