package logic

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// net.Pipe gives an unbuffered synchronous stream: the per-connection writer
// blocks in Write until the peer reads. writeResponse must still return
// immediately for the context loop and must disconnect an overflowing slow
// client rather than waiting on it.
func TestSocketResponseQueueNonBlocking(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	io := newSocketIO(server, 2)

	result := make(chan error, 1)
	go func() {
		line := []byte("{\"ok\":true}\n")
		var err error
		for i := 0; i < 16; i++ {
			if err = io.writeResponse(line); err != nil {
				break
			}
		}
		result <- err
	}()

	select {
	case err := <-result:
		if err != errSocketOverflow {
			t.Fatalf("writeResponse error = %v, want overflow", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("writeResponse blocked on a non-reading client")
	}
	if err := io.writeEvent([]byte("{\"type\":\"event\"}\n")); err == nil {
		t.Fatal("writeEvent on closed slow connection unexpectedly succeeded")
	}
}

func TestCreateUnixSocketPublishesListeningPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "context.sock")
	ln, dev, ino, err := createUnixSocket(path)

	if err != nil {
		t.Fatalf("createUnixSocket: %v", err)
	}
	defer func() {
		_ = ln.Close()
		removeOwnedPath(path, dev, ino, true)
	}()
	entries, err := os.ReadDir(dir)

	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "context.sock" {
		t.Fatalf("socket publication left extra entries: %v", entries)
	}
	fi, err := os.Lstat(path)

	if err != nil || fi.Mode()&os.ModeSocket == 0 || fi.Mode()&0o777 != 0o600 {
		t.Fatalf("published socket mode: fi=%v err=%v", fi, err)
	}
	conn, err := net.DialTimeout("unix", path, time.Second)

	if err != nil {
		t.Fatalf("published socket not immediately connectable: %v", err)
	}
	_ = conn.Close()
	if _, _, _, err := createUnixSocket(path); err == nil {
		t.Fatal("second createUnixSocket replaced live socket")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("live socket path removed by second create: %v", err)
	}
}

func TestRoleMatrix(t *testing.T) {
	cases := []struct {
		role string
		op   string
		want bool
	}{
		{"read-only", "state", true},
		{"read-only", "view", true},
		{"read-only", "subscribe", true},
		{"read-only", "open", false},
		{"read-only", "apply", false},
		{"read-only", "save", false},
		{"read-only", "lifecycle", false},
		{"read-only", "quit", false},
		{"edit", "open", true},
		{"edit", "apply", true},
		{"edit", "save", true},
		{"edit", "lifecycle", false},
		{"edit", "quit", false},
		{"command", "open", true},
		{"command", "apply", true},
		{"command", "save", true},
		{"command", "lifecycle", true},
		{"command", "quit", true},
	}
	for _, tc := range cases {
		if got := opAllowsRole(tc.role, tc.op); got != tc.want {
			t.Fatalf("role %s op %s allowed=%v want %v", tc.role, tc.op, got, tc.want)
		}
	}
	for _, role := range allServiceRoles {
		if !KnownRole(role) {
			t.Fatalf("knownRole(%s) = false", role)
		}
	}
	if KnownRole("root") {
		t.Fatal("unknown role accepted")
	}
}
