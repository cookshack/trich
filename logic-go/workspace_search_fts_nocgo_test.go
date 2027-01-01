//go:build !cgo

package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceSearchNoCGOFallback(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("needle alpha\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	rt := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	svc.runtimeDir = rt
	r := wsSearch(t, svc, ioc, map[string]any{"id": "nocgo", "op": "workspace-search", "query": "needle"})
	if r["ok"] != true || r["match_count"].(float64) != 1 {
		t.Fatalf("nocgo workspace search = %v", r)
	}
	if _, err := os.Lstat(filepath.Join(rt, workspaceFTSIndexFilename)); !os.IsNotExist(err) {
		t.Fatalf("nocgo build created an index file (err=%v)", err)
	}
}
