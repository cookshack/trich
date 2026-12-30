package launcher

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func repoWrapperPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "..", "bin", "trich"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("#!/bin/sh")) {
		t.Fatalf("daily launcher is not a POSIX sh wrapper")
	}
	return p
}

func setupWrapperSandbox(t *testing.T) (root, wrapper string, fakeBin string, nodeMarker string) {
	t.Helper()
	root = t.TempDir()
	wrapper = filepath.Join(root, "bin", "trich")
	if err := os.MkdirAll(filepath.Dir(wrapper), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(repoWrapperPath(t))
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
	if err := os.MkdirAll(filepath.Join(logic, "cmd", "trich"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for path, body := range map[string]string{
		filepath.Join(logic, "go.mod"):                  "module trich\n\ngo 1.27\n",
		filepath.Join(logic, "Makefile"):                "all:\n",
		filepath.Join(logic, "cmd", "trich", "main.go"): "package main\nfunc main() {}\n",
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
	node := filepath.Join(fakeBin, "node")
	nodeScript := "#!/bin/sh\nprintf 'spawned\\n' >> \"$NODE_MARKER\"\nexit 99\n"
	if err := os.WriteFile(node, []byte(nodeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, wrapper, fakeBin, nodeMarker
}

func wrapperEnv(fakeBin, nodeMarker string, extra ...string) []string {
	env := []string{
		"PATH=" + fakeBin + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + os.Getenv("HOME"),
		"NODE_MARKER=" + nodeMarker,
		"GO=/nonexistent/go",
	}
	return append(env, extra...)
}

func TestWrapperExecsFreshBinaryWithoutNode(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupWrapperSandbox(t)
	bin := filepath.Join(root, "logic-go", ".build", "trich")
	script := "#!/bin/sh\nprintf 'arg=%s\\n' \"$@\"\nexit 7\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(24 * time.Hour)
	if err := os.Chtimes(bin, future, future); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper, "alpha", "two words")
	cmd.Env = wrapperEnv(fakeBin, nodeMarker)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		t.Fatal("wrapper did not preserve non-zero exit code")
	}
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 7 {
		t.Fatalf("exit = %v, want 7 (stderr=%q)", err, errBuf.String())
	}
	if out.String() != "arg=alpha\narg=two words\n" {
		t.Fatalf("stdout = %q", out.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", errBuf.String())
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("daily wrapper spawned fake node")
	}
}

func TestWrapperFreshnessRebuildsAndPassesStdin(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupWrapperSandbox(t)
	logic := filepath.Join(root, "logic-go")
	buildLog := filepath.Join(root, "fake-go-build.log")
	fakeGo := filepath.Join(fakeBin, "go")
	goScript := `#!/bin/sh
if [ "$1" = "version" ]; then
  echo "go version go1.27.5 test/linux/amd64"
  exit 0
fi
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
printf 'stdin=%s args=%s\n' "$line" "$*"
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
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(wrapper, args...)
		cmd.Env = wrapperEnv(fakeBin, nodeMarker, "GO="+fakeGo, "FAKE_GO_LOG="+buildLog)
		cmd.Stdin = strings.NewReader("hello-stdin\n")
		var out, errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		if err := cmd.Run(); err != nil {
			t.Fatalf("wrapper %v failed: %v (stderr=%q)", args, err, errBuf.String())
		}
		if errBuf.Len() != 0 {
			t.Fatalf("wrapper %v stderr: %q", args, errBuf.String())
		}
		return out.String()
	}
	if got := run("one", "two words"); got != "stdin=hello-stdin args=one two words\n" {
		t.Fatalf("rebuilt binary output = %q", got)
	}
	if n := buildCount(); n != 1 {
		t.Fatalf("missing binary build count = %d, want 1", n)
	}
	// Binary is now fresh: wrapper execs directly, no rebuild or node.
	if got := run("again"); got != "stdin=hello-stdin args=again\n" {
		t.Fatalf("fresh binary output = %q", got)
	}
	if n := buildCount(); n != 1 {
		t.Fatalf("fresh binary rebuilt unexpectedly: count=%d", n)
	}
	// Newer test-only source does not trigger a rebuild.
	testSrc := filepath.Join(logic, "cmd", "trich", "main_test.go")
	if err := os.WriteFile(testSrc, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testFuture := time.Now().Add(time.Hour)
	if err := os.Chtimes(testSrc, testFuture, testFuture); err != nil {
		t.Fatal(err)
	}
	if got := run("test-only"); got != "stdin=hello-stdin args=test-only\n" {
		t.Fatalf("test-only rebuild output = %q", got)
	}
	if n := buildCount(); n != 1 {
		t.Fatalf("test-only source triggered rebuild: count=%d", n)
	}
	// Newer source triggers rebuild.
	src := filepath.Join(logic, "cmd", "trich", "main.go")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(src, future, future); err != nil {
		t.Fatal(err)
	}
	if got := run("stale"); got != "stdin=hello-stdin args=stale\n" {
		t.Fatalf("stale rebuild output = %q", got)
	}
	if n := buildCount(); n != 2 {
		t.Fatalf("newer source build count = %d, want 2", n)
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("wrapper rebuild/handoff spawned fake node")
	}
	// No Go toolchain + stale binary: actionable failure before exec.
	if err := os.Chtimes(src, future.Add(time.Hour), future.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper, "x")
	cmd.Env = wrapperEnv(fakeBin, nodeMarker) // GO=/nonexistent/go
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	err := cmd.Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 {
		t.Fatalf("stale missing go exit = %v, want 2 (stderr=%q)", err, errBuf.String())
	}
	for _, needle := range []string{"Go launcher binary is stale/missing", "service binary is stale/missing", "GO=/nonexistent/go", "make -C logic-go build"} {
		if !strings.Contains(errBuf.String(), needle) {
			t.Fatalf("stale missing go error missing %q: %q", needle, errBuf.String())
		}
	}
}

func TestWrapperForwardsSignals(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupWrapperSandbox(t)
	bin := filepath.Join(root, "logic-go", ".build", "trich")
	script := "#!/bin/sh\nexec /bin/sleep 30\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(24 * time.Hour)
	if err := os.Chtimes(bin, future, future); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper)
	cmd.Env = wrapperEnv(fakeBin, nodeMarker)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	time.Sleep(150 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	ee, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("signal wait err = %v, want ExitError (stderr=%q)", err, errBuf.String())
	}
	ws, ok := ee.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
		t.Fatalf("process status = %+v, want signaled SIGTERM", ee.ProcessState.Sys())
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("wrapper signal handoff spawned fake node")
	}
}

func writeWrapperGeneration(t *testing.T, root, id string, complete bool) string {
	t.Helper()
	dir := filepath.Join(root, ".build", "trich-generations", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"trich", "trich-service", "trich-host"} {
		if name == "trich-host" && !complete {
			continue
		}
		body := "#!/bin/sh\nprintf '" + name + " " + id + " args=%s\\n' \"$*\"\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func writeWrapperPointer(t *testing.T, root, name, value string) {
	t.Helper()
	genRoot := filepath.Join(root, ".build", "trich-generations")
	if err := os.MkdirAll(genRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(genRoot, name), []byte(value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWrapperUsesActivePublishedGenerationDuringRebuild(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupWrapperSandbox(t)
	genDir := writeWrapperGeneration(t, root, "gen-a", true)
	writeWrapperPointer(t, root, "active", "gen-a")
	// Make sources newer than the generation and leave the legacy binary
	// absent: the wrapper must exec the complete generation directly, with no
	// rebuild check or Go toolchain.
	src := filepath.Join(root, "logic-go", "cmd", "trich", "main.go")
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(src, future, future); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(wrapper, "alpha", "two words")
	cmd.Env = wrapperEnv(fakeBin, nodeMarker) // GO=/nonexistent/go
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("wrapper gen active failed: %v (stderr=%q)", err, errBuf.String())
	}
	if out.String() != "trich gen-a args=alpha two words\n" {
		t.Fatalf("wrapper gen active stdout = %q", out.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", errBuf.String())
	}
	if filepath.Base(genDir) != "gen-a" {
		t.Fatal("unreachable")
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("generation wrapper spawned fake node")
	}
}

func TestWrapperFallsBackToPreviousCompleteGeneration(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupWrapperSandbox(t)
	writeWrapperGeneration(t, root, "gen-broken", false)
	writeWrapperGeneration(t, root, "gen-prev", true)
	writeWrapperPointer(t, root, "active", "gen-broken")
	writeWrapperPointer(t, root, "previous", "gen-prev")
	cmd := exec.Command(wrapper, "beta")
	cmd.Env = wrapperEnv(fakeBin, nodeMarker)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("wrapper fallback failed: %v (stderr=%q)", err, errBuf.String())
	}
	if out.String() != "trich gen-prev args=beta\n" {
		t.Fatalf("wrapper fallback stdout = %q", out.String())
	}
	if !strings.Contains(errBuf.String(), "previous complete generation gen-prev") {
		t.Fatalf("fallback warning missing: %q", errBuf.String())
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("fallback wrapper spawned fake node")
	}
}

func TestWrapperFailsClosedWithNoCompleteGeneration(t *testing.T) {
	root, wrapper, fakeBin, nodeMarker := setupWrapperSandbox(t)
	writeWrapperPointer(t, root, "active", "missing-gen")
	writeWrapperPointer(t, root, "previous", "../unsafe")
	cmd := exec.Command(wrapper, "gamma")
	cmd.Env = wrapperEnv(fakeBin, nodeMarker)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	err := cmd.Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 1 {
		t.Fatalf("no complete generation exit = %v, want 1 (stderr=%q)", err, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "no complete build generation is available") ||
		!strings.Contains(errBuf.String(), "bin/trich-merge-build") {
		t.Fatalf("no complete generation error = %q", errBuf.String())
	}
	if _, err := os.Stat(nodeMarker); err == nil {
		t.Fatal("failed-closed wrapper spawned fake node")
	}
}
