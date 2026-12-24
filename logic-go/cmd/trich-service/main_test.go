package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestNoRestoreFlagDoesNotConsumeNextFlag(t *testing.T) {
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := protocolMain([]string{"trich-service", "--service", "socket", "--no-restore",
		"--opencode-supervisor", "/bin/true", "--opencode-runtime-kind", "bogus"}, 1)
	_ = w.Close()
	os.Stderr = old
	out, _ := io.ReadAll(r)
	text := string(out)
	if code != 2 || strings.Contains(text, "unexpected argument: /bin/true") ||
		!strings.Contains(text, "--opencode-runtime-kind must be auto, docker, or podman") {
		t.Fatalf("--no-restore parser mismatch: code=%d stderr=%q", code, text)
	}
}
