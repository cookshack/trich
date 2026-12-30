//go:build !cgo

package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrichDevWatchUnavailableWithoutCGO(t *testing.T) {
	root := t.TempDir()
	writeTrichDevTestFile(t, root, "LEDGER.md", "Statuses: `done`\n", 0o644)
	db := filepath.Join(root, "opencode.db")
	if err := os.WriteFile(db, []byte("not sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runTrichDevMain([]string{"watch", "--db", db, "--any-dir", "--root", root})
	if code != 2 || out != "" ||
		!strings.Contains(errOut, "trich-dev: watch: sqlite store unavailable in CGO_ENABLED=0 build") {
		t.Fatalf("nocgo watch code=%d out=%q err=%q", code, out, errOut)
	}
	// status still works without cgo.
	code, out, errOut = runTrichDevMain([]string{"status", "--check", "--root", root})
	if code != 0 || errOut != "" || !strings.Contains(out, "check: ok") {
		t.Fatalf("nocgo status code=%d out=%q err=%q", code, out, errOut)
	}
}
