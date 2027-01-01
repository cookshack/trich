//go:build !cgo

package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionSearchNoCGOUnavailableFallback(t *testing.T) {
	work := t.TempDir()
	rt := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	svc.runtimeDir = rt
	line, _ := json.Marshal(map[string]any{
		"v": 1, "id": "nocgo-ss", "op": "code-session", "action": "search",
		"query": "needle", "limit": 5,
	})
	svc.handleLine(string(line))
	r := ioc.lastResponse(t)
	if r["ok"] != true || r["available"] != false || r["status"] != "unavailable" ||
		r["reason"] != "cgo_sqlite_unavailable" || r["action"] != "search" {
		t.Fatalf("nocgo search response mismatch: %v", r)
	}
	if arr, ok := r["sessions"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("nocgo sessions shape mismatch: %v", r["sessions"])
	}
	for _, name := range []string{
		sessionSearchIndexFilename,
		sessionSearchIndexFilename + "-journal",
		sessionSearchIndexFilename + "-wal",
		sessionSearchIndexFilename + "-shm",
	} {
		if _, err := os.Lstat(filepath.Join(rt, name)); !os.IsNotExist(err) {
			t.Fatalf("nocgo created %s (err=%v)", name, err)
		}
	}
	// Pure query parsing/escaping stays available without cgo.
	terms := parseSessionSearchTerms(`a"b OR query`)
	if len(terms) != 3 || buildSessionSearchMatchExpr(terms) == "" {
		t.Fatalf("nocgo query parsing mismatch: %#v", terms)
	}
}
