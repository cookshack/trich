package logic

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func trichDevWrapperPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "bin", "trich-dev"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("#!/bin/sh")) {
		t.Fatalf("trich-dev wrapper is not a POSIX sh wrapper")
	}
	return p
}

func setupTrichDevWrapperSandbox(t *testing.T) (root, wrapper, fakeBin, nodeMarker string) {
	t.Helper()
	root = t.TempDir()
	wrapper = filepath.Join(root, "bin", "trich-dev")
	if err := os.MkdirAll(filepath.Dir(wrapper), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(trichDevWrapperPath(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrapper, data, 0o755); err != nil {
		t.Fatal(err)
	}
	logic := filepath.Join(root, "logic-go")
	if err := os.MkdirAll(filepath.Join(logic, ".build"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(logic, "cmd", "trich-dev"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for path, body := range map[string]string{
		filepath.Join(logic, "go.mod"):                      "module trich\n\ngo 1.27\n",
		filepath.Join(logic, "Makefile"):                    "all:\n",
		filepath.Join(logic, "cmd", "trich-dev", "main.go"): "package main\nfunc main() {}\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	fakeBin = filepath.Join(root, "fake-bin")
	if err := os.MkdirAll(fakeBin, 0o700); err != nil {
		t.Fatal(err)
	}
	nodeMarker = filepath.Join(root, "node-was-spawned")
	nodeScript := "#!/bin/sh\nprintf 'spawned\\n' >> \"$NODE_MARKER\"\nexit 99\n"
	if err := os.WriteFile(filepath.Join(fakeBin, "node"), []byte(nodeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, wrapper, fakeBin, nodeMarker
}

func trichDevWrapperEnv(fakeBin, nodeMarker string, extra ...string) []string {
	env := []string{
		"PATH=" + fakeBin + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + os.Getenv("HOME"),
		"NODE_MARKER=" + nodeMarker,
		"GO=/nonexistent/go",
	}
	return append(env, extra...)
}

func TestTrichDevWrapperExecsFreshBinaryWithoutNode(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupTrichDevWrapperSandbox(t)
	bin := filepath.Join(root, "logic-go", ".build", "trich-dev")
	script := "#!/bin/sh\nprintf 'root=%s\\n' \"$TRICH_DEV_DEFAULT_ROOT\"\nprintf 'arg=%s\\n' \"$@\"\nexit 7\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(24 * time.Hour)
	if err := os.Chtimes(bin, future, future); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper, "status", "two words")
	cmd.Env = trichDevWrapperEnv(fakeBin, nodeMarker)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 7 {
		t.Fatalf("exit = %v, want 7 (stderr=%q)", err, errBuf.String())
	}
	want := "root=" + root + "\narg=status\narg=two words\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", errBuf.String())
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("trich-dev wrapper spawned fake node")
	}
}

func TestTrichDevWrapperFreshnessRebuildsAndStdin(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupTrichDevWrapperSandbox(t)
	logic := filepath.Join(root, "logic-go")
	buildLog := filepath.Join(root, "fake-go-build.log")
	fakeGo := filepath.Join(fakeBin, "go")
	goScript := `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_GO_LOG"
out=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-o" ]; then out=$a; fi
  prev=$a
done
if [ -z "$out" ]; then exit 91; fi
cat >"$out" <<'INNER'
#!/bin/sh
IFS= read -r line || line=""
printf 'root=%s stdin=%s args=%s\n' "$TRICH_DEV_DEFAULT_ROOT" "$line" "$*"
if [ "$1" = "exit5" ]; then exit 5; fi
exit 0
INNER
chmod +x "$out"
exit 0
`
	if err := os.WriteFile(fakeGo, []byte(goScript), 0o755); err != nil {
		t.Fatal(err)
	}
	buildCount := func() int {
		data, err := os.ReadFile(buildLog)
		if err != nil {
			if os.IsNotExist(err) {
				return 0
			}
			t.Fatal(err)
		}
		return len(strings.Split(strings.TrimSpace(string(data)), "\n"))
	}
	run := func(args ...string) (int, string, string) {
		t.Helper()
		cmd := exec.Command(wrapper, args...)
		cmd.Env = trichDevWrapperEnv(fakeBin, nodeMarker, "GO="+fakeGo, "FAKE_GO_LOG="+buildLog)
		cmd.Stdin = strings.NewReader("hello-stdin\n")
		var out, errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		err := cmd.Run()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				t.Fatalf("wrapper %v failed: %v", args, err)
			}
		}
		return code, out.String(), errBuf.String()
	}
	code, out, errOut := run("one", "two words")
	if code != 0 || errOut != "" {
		t.Fatalf("first run code=%d err=%q", code, errOut)
	}
	want := "root=" + root + " stdin=hello-stdin args=one two words\n"
	if out != want {
		t.Fatalf("rebuilt binary output = %q, want %q", out, want)
	}
	if n := buildCount(); n != 1 {
		t.Fatalf("missing binary build count = %d, want 1", n)
	}
	code, out, errOut = run("status")
	if code != 0 || errOut != "" {
		t.Fatalf("fresh run code=%d err=%q", code, errOut)
	}
	if out != "root="+root+" stdin=hello-stdin args=status\n" || buildCount() != 1 {
		t.Fatalf("fresh binary output=%q buildCount=%d", out, buildCount())
	}
	// Newer test-only source does not trigger rebuild.
	testSrc := filepath.Join(logic, "cmd", "trich-dev", "main_test.go")
	if err := os.WriteFile(testSrc, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testFuture := time.Now().Add(time.Hour)
	if err := os.Chtimes(testSrc, testFuture, testFuture); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run("test-only")
	if code != 0 || !strings.Contains(out, "args=test-only\n") || buildCount() != 1 {
		t.Fatalf("test-only source triggered rebuild: code=%d out=%q count=%d", code, out, buildCount())
	}
	// Newer non-test source triggers rebuild.
	src := filepath.Join(logic, "cmd", "trich-dev", "main.go")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(src, future, future); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run("stale")
	if code != 0 || !strings.Contains(out, "args=stale\n") || buildCount() != 2 {
		t.Fatalf("newer source rebuild: code=%d out=%q count=%d", code, out, buildCount())
	}
	// Nonzero exit code passes through.
	code, _, _ = run("exit5")
	if code != 5 {
		t.Fatalf("exit code passthrough = %d, want 5", code)
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("wrapper rebuild/handoff spawned fake node")
	}
	// No Go toolchain + stale binary fails actionably before exec.
	if err := os.Chtimes(src, future.Add(time.Hour), future.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper, "x")
	cmd.Env = trichDevWrapperEnv(fakeBin, nodeMarker) // GO=/nonexistent/go
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	err := cmd.Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 {
		t.Fatalf("stale missing go exit = %v, want 2 (stderr=%q)", err, errBuf.String())
	}
	for _, needle := range []string{"trich-dev: Go CLI binary is stale/missing", "GO=/nonexistent/go", "make -C logic-go build"} {
		if !strings.Contains(errBuf.String(), needle) {
			t.Fatalf("stale missing go error missing %q: %q", needle, errBuf.String())
		}
	}
}
