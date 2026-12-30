package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkRestoreDirViews measures full restore load for owner-style saved
// listings: multiple Dir views reusing a smaller set of unique directories.
// Run with: go test -run '^$' -bench '^BenchmarkRestoreDirViews$' .

func buildRestoreDirBenchFixture(b *testing.B, nDirs, nViews, entriesPerDir int) ([]byte, *contextService) {
	b.Helper()
	base := b.TempDir()
	paths := make([]string, 0, nDirs)
	for d := 0; d < nDirs; d++ {
		dir := filepath.Join(base, fmt.Sprintf("dir%02d", d))
		if err := os.MkdirAll(dir, 0755); err != nil {
			b.Fatal(err)
		}
		for e := 0; e < entriesPerDir; e++ {
			name := filepath.Join(dir, fmt.Sprintf("file%03d.txt", e))
			if err := os.WriteFile(name, []byte("x"), 0644); err != nil {
				b.Fatal(err)
			}
		}
		paths = append(paths, dir)
	}
	views := make([]restoreView, 0, nViews)
	for i := 0; i < nViews; i++ {
		id := fmt.Sprintf("view-%d", i)
		views = append(views, restoreView{
			ID: id, Kind: viewKindListing, Surface: "dir", Title: "Dir",
			Listing: &restoreListing{
				Path: paths[i%nDirs], Cursor: 0, Sort: "time-desc", Filter: "",
				Revision: 1, WorktreeID: "workspace-0",
			},
		})
	}
	rf := restoreFile{
		Schema: restoreSchemaName, Version: restoreSchemaVersion,
		ContextID: "ctx-bench", Seq: 1,
		Size:      restoreSize{Cols: 120, Rows: 40},
		Workspace: restoreWorkspace{ID: "workspace-0", Kind: "workspace", Root: "."},
		Worktree:  restoreWorkspace{ID: "workspace-0", Kind: "worktree", Root: "."},
		Buffers:   []restoreBuffer{}, Views: views,
		Layout: restoreLayout{
			ActivePane: "pane-0", Focus: "view-0", ActiveTab: "tab-0",
			Root: &restoreLayoutNode{Kind: "pane", ID: "pane-0", View: "view-0"},
		},
		Ring: []string{"view-0"},
		Domain: restoreDomain{
			Context:   domainContext{ID: "ctx-bench", Workspace: "workspace-0", Worktree: "workspace-0"},
			Workspace: domainWorkspace{ID: "workspace-0", Kind: "workspace", Root: "."},
			Worktree:  domainWorkspace{ID: "workspace-0", Kind: "worktree", Root: "."},
		},
	}
	data, err := json.Marshal(rf)
	if err != nil {
		b.Fatal(err)
	}
	svc := &contextService{core: sliceNew(base), vm: newViewManager(), contextID: "ctx-bench"}
	return data, svc
}

func BenchmarkRestoreDirViews(b *testing.B) {
	for _, tc := range []struct{ dirs, views, entries int }{
		{21, 28, 80},
		{21, 28, 10},
		{1, 28, 200},
	} {
		b.Run(fmt.Sprintf("dirs%d_views%d_entries%d", tc.dirs, tc.views, tc.entries), func(b *testing.B) {
			data, svc := buildRestoreDirBenchFixture(b, tc.dirs, tc.views, tc.entries)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := svc.loadRestoreBytes(data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
