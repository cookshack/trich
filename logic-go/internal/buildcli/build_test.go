package buildcli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildOraclePaths(t *testing.T) (string, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable for JS reference parity")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(repoRoot, "bin", "trich-build.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Skipf("JS reference %s unavailable: %v", script, err)
	}
	return node, script
}

func buildMergeEnv(base []string, extra []string) []string {
	m := map[string]string{}
	order := []string{}
	set := func(kv string) {
		idx := strings.IndexByte(kv, '=')
		if idx < 0 {
			return
		}
		key := kv[:idx]
		if _, ok := m[key]; !ok {
			order = append(order, key)
		}
		m[key] = kv[idx+1:]
	}
	for _, kv := range base {
		set(kv)
	}
	for _, kv := range extra {
		set(kv)
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, k+"="+m[k])
	}
	return out
}

func runBuildGo(t *testing.T, args, env []string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Main(append([]string{"trich-build"}, args...), env, &bytes.Buffer{}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func runBuildNode(t *testing.T, node, script string, args, env []string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(node, append([]string{script}, args...)...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("run node oracle: %v", err)
	return 0, "", ""
}

func assertBuildParity(t *testing.T, node, script, name string, args, env []string) (int, string, string) {
	t.Helper()
	goCode, goOut, goErr := runBuildGo(t, args, env)
	jsCode, jsOut, jsErr := runBuildNode(t, node, script, args, env)
	if goCode != jsCode || goOut != jsOut || goErr != jsErr {
		t.Fatalf("%s parity mismatch:\nargs=%q\n go: exit=%d out=%q err=%q\n js: exit=%d out=%q err=%q",
			name, args, goCode, goOut, goErr, jsCode, jsOut, jsErr)
	}
	return goCode, goOut, goErr
}

func mustWriteBuild(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func touchBuildTime(t *testing.T, path string, when time.Time) {
	t.Helper()
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

type buildFixture struct {
	root     string
	service  string
	host     string
	makefile string
	files    []string
}

func seedBuildFixture(t *testing.T, withBins bool) buildFixture {
	t.Helper()
	root := t.TempDir()
	fx := buildFixture{
		root:     root,
		service:  filepath.Join(root, "logic-go", ".build", "trich-service"),
		host:     filepath.Join(root, "host-wayland", "trich-host"),
		makefile: filepath.Join(root, "host-wayland", "Makefile"),
	}
	mkdirs := []string{
		"host-wayland",
		"slice",
		"syntax/engine",
		"syntax/build",
		"syntax/queries",
		"syntax/vendor/tree-sitter/src",
		"syntax/vendor/tree-sitter-go/src",
		"syntax/vendor/tree-sitter-go/queries",
		"protocols/stable/xdg-shell",
		"protocols/stable/viewporter",
		"logic-go/.build",
		"logic-go/internal/opencodehttp",
		"logic-go/cmd/trich",
	}
	for _, rel := range mkdirs {
		if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	makefile := `CC ?= cc
BUILD_DIR := build
CORE_DIR := ../slice
CORE_HEADERS := $(CORE_DIR)/trich_slice.h $(CORE_DIR)/sexpr.h \
	$(CORE_DIR)/scenario.h
CORE_OBJS := $(BUILD_DIR)/trich_slice.o $(BUILD_DIR)/sexpr.o \
	$(BUILD_DIR)/scenario.o
SYNTAX_DIR := ../syntax
SYNTAX_LIB := $(SYNTAX_DIR)/build/libtrich_syntax.a
SYNTAX_HEADERS := $(SYNTAX_DIR)/host_bridge.h $(SYNTAX_DIR)/engine/trich_syntax.h
WAYLAND_PROTOCOLS_DIR ?= /usr/share/wayland-protocols
XDG_SHELL_XML := $(WAYLAND_PROTOCOLS_DIR)/stable/xdg-shell/xdg-shell.xml
VIEWPORTER_XML := $(WAYLAND_PROTOCOLS_DIR)/stable/viewporter/viewporter.xml
BIN := trich-host
HOST_SOURCES := wayland-host.c host_render.c
HOST_HEADERS := host_internal.h host_latency.h
CLIENT_SOURCE := service-client.c
SYNTAX_DEPS := $(SYNTAX_DIR)/Makefile \
	$(SYNTAX_DIR)/host_bridge.c $(SYNTAX_DIR)/host_bridge.h \
	$(SYNTAX_DIR)/engine/trich_syntax.h \
	$(wildcard $(SYNTAX_DIR)/queries/*.scm) \
	$(wildcard $(SYNTAX_DIR)/vendor/*/queries/highlights.scm) \
	$(SYNTAX_DIR)/vendor/tree-sitter/src/lib.c \
	$(wildcard $(SYNTAX_DIR)/vendor/tree-sitter-*/src/parser.c) \
	$(wildcard $(SYNTAX_DIR)/vendor/tree-sitter-*/src/scanner.c)
all:
	@true
`
	mustWriteBuild(t, fx.makefile, makefile, 0o600)
	hostFiles := []string{
		"host-wayland/wayland-host.c", "host-wayland/host_render.c",
		"host-wayland/host_internal.h", "host-wayland/host_latency.h",
		"host-wayland/service-client.c", "host-wayland/service-client.h",
		"slice/trich_slice.c", "slice/sexpr.c", "slice/scenario.c",
		"slice/trich_slice.h", "slice/sexpr.h", "slice/scenario.h",
		"syntax/Makefile", "syntax/host_bridge.c", "syntax/host_bridge.h",
		"syntax/engine/trich_syntax.h", "syntax/queries/foo.scm",
		"syntax/vendor/tree-sitter/src/lib.c",
		"syntax/vendor/tree-sitter-go/queries/highlights.scm",
		"syntax/vendor/tree-sitter-go/src/parser.c",
		"syntax/vendor/tree-sitter-go/src/scanner.c",
	}
	for _, rel := range hostFiles {
		p := filepath.Join(root, rel)
		mustWriteBuild(t, p, "/* fake */\n", 0o600)
		fx.files = append(fx.files, p)
	}
	for _, rel := range []string{"protocols/stable/xdg-shell/xdg-shell.xml", "protocols/stable/viewporter/viewporter.xml"} {
		p := filepath.Join(root, rel)
		mustWriteBuild(t, p, "<protocol/>\n", 0o600)
		fx.files = append(fx.files, p)
	}
	archive := filepath.Join(root, "syntax/build/libtrich_syntax.a")
	mustWriteBuild(t, archive, "fake archive\n", 0o600)
	fx.files = append(fx.files, archive)

	serviceFiles := map[string]string{
		filepath.Join(root, "logic-go/go.mod"):                                 "module trich\n\ngo 1.23\n",
		filepath.Join(root, "logic-go/go.sum"):                                 "module fake\n",
		filepath.Join(root, "logic-go/Makefile"):                               "all:\n\t@true\n",
		filepath.Join(root, "logic-go/core.go"):                                "package main\n",
		filepath.Join(root, "logic-go/core_test.go"):                           "package main\n",
		filepath.Join(root, "logic-go/internal/opencodehttp/opencode_http.go"): "package opencodehttp\n",
		filepath.Join(root, "logic-go/cmd/trich/extra.go"):                     "package main\n",
	}
	for p, body := range serviceFiles {
		mustWriteBuild(t, p, body, 0o600)
		fx.files = append(fx.files, p)
	}

	base := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	archiveTS := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	binTS := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, p := range fx.files {
		touchBuildTime(t, p, base)
	}
	touchBuildTime(t, archive, archiveTS)
	// host-wayland/Makefile is part of host inputs and must be base too.
	touchBuildTime(t, fx.makefile, base)
	if withBins {
		mustWriteBuild(t, fx.service, "#!/bin/sh\necho 'trich-service build_key=v1-fakekey protocol=1 warm_pool_protocol=1'\n", 0o755)
		mustWriteBuild(t, fx.host, "#!/bin/sh\nexit 0\n", 0o755)
		touchBuildTime(t, fx.service, binTS)
		touchBuildTime(t, fx.host, binTS)
	}
	return fx
}

func TestBuildParityWithNodeOracle(t *testing.T) {
	node, script := buildOraclePaths(t)
	origPath := os.Getenv("PATH")
	if origPath == "" {
		origPath = "/usr/bin:/bin"
	}
	envWith := func(fx buildFixture, extra ...string) []string {
		base := []string{
			"PATH=" + origPath,
			"HOME=" + fx.root,
			"TRICH_BUILD_ROOT=" + fx.root,
			"WAYLAND_PROTOCOLS_DIR=" + filepath.Join(fx.root, "protocols"),
		}
		return buildMergeEnv(base, extra)
	}

	helpEnv := buildMergeEnv([]string{"PATH=" + origPath}, nil)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"help", []string{"--help"}},
		{"help-h", []string{"-h"}},
		{"help-ignores-bogus", []string{"--bogus", "--help"}},
		{"unknown-option", []string{"--no-such-option"}},
		{"unexpected-argument", []string{"something"}},
	} {
		code, out, _ := assertBuildParity(t, node, script, tc.name, tc.args, helpEnv)
		if tc.name == "help" {
			if code != 0 || !strings.Contains(out, "usage: trich-build") ||
				!strings.Contains(out, "trich-build/v1") || !strings.Contains(out, "Exit codes") {
				t.Fatalf("help output mismatch: code=%d out=%q", code, out)
			}
		}
	}

	fx := seedBuildFixture(t, false)
	env := envWith(fx)
	_, missingOut, _ := assertBuildParity(t, node, script, "missing-check", []string{"--check"}, env)
	if !strings.Contains(missingOut, "service: missing") || !strings.Contains(missingOut, "host: missing") {
		t.Fatalf("missing check output: %q", missingOut)
	}
	assertBuildParity(t, node, script, "missing-check-json", []string{"--check", "--json"}, env)
	assertBuildParity(t, node, script, "missing-service-json", []string{"--check", "--service", "--json"}, env)
	assertBuildParity(t, node, script, "missing-quiet", []string{"--check", "--quiet"}, env)

	// Fresh binaries.
	base := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	binTS := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)
	mustWriteBuild(t, fx.service, "#!/bin/sh\necho 'trich-service build_key=v1-fakekey protocol=1 warm_pool_protocol=1'\n", 0o755)
	mustWriteBuild(t, fx.host, "#!/bin/sh\nexit 0\n", 0o755)
	touchBuildTime(t, fx.service, binTS)
	touchBuildTime(t, fx.host, binTS)
	_, freshOut, _ := assertBuildParity(t, node, script, "fresh-check", []string{"--check"}, env)
	if !strings.Contains(freshOut, "service: fresh") || !strings.Contains(freshOut, "host: fresh") ||
		!strings.Contains(freshOut, "build_key=v1-fakekey") {
		t.Fatalf("fresh check output: %q", freshOut)
	}
	assertBuildParity(t, node, script, "fresh-check-json", []string{"--check", "--json"}, env)
	assertBuildParity(t, node, script, "fresh-service-json", []string{"--check", "--service", "--json"}, env)
	assertBuildParity(t, node, script, "fresh-quiet", []string{"--check", "--quiet"}, env)

	// Newer non-test service source makes service stale; test-only does not.
	coreGo := filepath.Join(fx.root, "logic-go/core.go")
	future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	touchBuildTime(t, coreGo, future)
	_, staleOut, _ := assertBuildParity(t, node, script, "stale-service", []string{"--check", "--service"}, env)
	if !strings.Contains(staleOut, "service: stale") || !strings.Contains(staleOut, "core.go") {
		t.Fatalf("stale service output: %q", staleOut)
	}
	assertBuildParity(t, node, script, "stale-service-json", []string{"--check", "--service", "--json"}, env)
	touchBuildTime(t, coreGo, base)
	testGo := filepath.Join(fx.root, "logic-go/core_test.go")
	touchBuildTime(t, testGo, future)
	_, testOut, _ := assertBuildParity(t, node, script, "test-only-fresh", []string{"--check", "--service"}, env)
	if !strings.Contains(testOut, "service: fresh") {
		t.Fatalf("test-only source made service stale: %q", testOut)
	}
	touchBuildTime(t, testGo, base)

	hostSrc := filepath.Join(fx.root, "host-wayland/wayland-host.c")
	touchBuildTime(t, hostSrc, future)
	_, hostStale, _ := assertBuildParity(t, node, script, "stale-host", []string{"--check", "--host"}, env)
	if !strings.Contains(hostStale, "host: stale") || !strings.Contains(hostStale, "wayland-host.c") {
		t.Fatalf("stale host output: %q", hostStale)
	}
	assertBuildParity(t, node, script, "stale-host-json", []string{"--check", "--host", "--json"}, env)
	touchBuildTime(t, hostSrc, base)

	// Optional go.sum missing still fresh.
	sumPath := filepath.Join(fx.root, "logic-go/go.sum")
	if err := os.Remove(sumPath); err != nil {
		t.Fatal(err)
	}
	_, noSumOut, _ := assertBuildParity(t, node, script, "no-gosum-fresh", []string{"--check", "--service"}, env)
	if !strings.Contains(noSumOut, "service: fresh") {
		t.Fatalf("optional go.sum removal made service stale: %q", noSumOut)
	}
	mustWriteBuild(t, sumPath, "module fake\n", 0o600)
	touchBuildTime(t, sumPath, base)

	// Toolchain errors.
	badEnv := envWith(fx, "GO=/nonexistent/go")
	code, _, errOut := assertBuildParity(t, node, script, "bad-go", []string{"--service"}, badEnv)
	if code != 2 || !strings.Contains(errOut, "GO=/nonexistent/go") || !strings.Contains(errOut, "dev container") {
		t.Fatalf("bad GO error: code=%d err=%q", code, errOut)
	}
	emptyPath := filepath.Join(fx.root, "empty-path")
	if err := os.MkdirAll(emptyPath, 0o755); err != nil {
		t.Fatal(err)
	}
	emptyEnv := buildMergeEnv([]string{
		"PATH=" + emptyPath,
		"HOME=" + fx.root,
		"TRICH_BUILD_ROOT=" + fx.root,
		"WAYLAND_PROTOCOLS_DIR=" + filepath.Join(fx.root, "protocols"),
	}, nil)
	code, _, errOut = assertBuildParity(t, node, script, "missing-make-host", []string{"--host"}, emptyEnv)
	if code != 2 || !strings.Contains(errOut, "make") || !strings.Contains(errOut, "PATH") {
		t.Fatalf("missing make host error: code=%d err=%q", code, errOut)
	}
	code, _, errOut = assertBuildParity(t, node, script, "missing-make-service", []string{"--service"}, emptyEnv)
	if code != 2 || !strings.Contains(errOut, "make") || !strings.Contains(errOut, "logic-go build") {
		t.Fatalf("missing make service error: code=%d err=%q", code, errOut)
	}

	// Failed build tail/redaction and JSON fallback.
	failBin := filepath.Join(fx.root, "failbin")
	mustWriteBuild(t, filepath.Join(failBin, "make"), "#!/bin/sh\necho 'stdout boom'\necho 'token=supersecret' >&2\necho 'fatal compile error' >&2\nexit 3\n", 0o755)
	failEnv := envWith(fx, "PATH="+failBin+":"+origPath)
	code, _, failErr := assertBuildParity(t, node, script, "service-build-fail", []string{"--service", "--quiet"}, failEnv)
	if code != 3 || !strings.Contains(failErr, "fatal compile error") ||
		!strings.Contains(failErr, "token=[redacted]") || strings.Contains(failErr, "supersecret") {
		t.Fatalf("service build failure mismatch: code=%d err=%q", code, failErr)
	}
	code, _, failErr = assertBuildParity(t, node, script, "host-build-fail", []string{"--host", "--quiet"}, failEnv)
	if code != 3 || !strings.Contains(failErr, "host build failed") ||
		strings.Contains(failErr, "supersecret") {
		t.Fatalf("host build failure mismatch: code=%d err=%q", code, failErr)
	}
	assertBuildParity(t, node, script, "service-build-fail-json", []string{"--service", "--json"}, failEnv)

	// Makefile parse/expansion failures in isolated roots.
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, fx buildFixture)
		needle string
	}{
		{
			name: "makefile-missing-variable",
			mutate: func(t *testing.T, fx buildFixture) {
				data, _ := os.ReadFile(fx.makefile)
				lines := []string{}
				for _, line := range strings.Split(string(data), "\n") {
					if strings.HasPrefix(line, "HOST_HEADERS :=") {
						continue
					}
					lines = append(lines, line)
				}
				mustWriteBuild(t, fx.makefile, strings.Join(lines, "\n"), 0o600)
				touchBuildTime(t, fx.makefile, base)
			},
			needle: "HOST_HEADERS",
		},
		{
			name: "makefile-recursive",
			mutate: func(t *testing.T, fx buildFixture) {
				data, _ := os.ReadFile(fx.makefile)
				mustWriteBuild(t, fx.makefile,
					string(data)+"A := $(B)\nB := $(A)\nHOST_SOURCES := $(A)\n", 0o600)
				touchBuildTime(t, fx.makefile, base)
			},
			needle: "too deep",
		},
		{
			name: "makefile-missing-input",
			mutate: func(t *testing.T, fx buildFixture) {
				if err := os.Remove(filepath.Join(fx.root, "host-wayland/host_render.c")); err != nil {
					t.Fatal(err)
				}
			},
			needle: "host_render.c",
		},
		{
			name: "makefile-nonregular-input",
			mutate: func(t *testing.T, fx buildFixture) {
				p := filepath.Join(fx.root, "syntax/host_bridge.h")
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(p, 0o700); err != nil {
					t.Fatal(err)
				}
			},
			needle: "not a regular file",
		},
		{
			name: "makefile-missing-host-makefile",
			mutate: func(t *testing.T, fx buildFixture) {
				if err := os.Remove(fx.makefile); err != nil {
					t.Fatal(err)
				}
			},
			needle: "cannot read host build Makefile",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sub := seedBuildFixture(t, true)
			tc.mutate(t, sub)
			code, out, _ := assertBuildParity(t, node, script, tc.name,
				[]string{"--check", "--host"}, envWith(sub))
			if code != 1 || !strings.Contains(out, "host: stale") || !strings.Contains(out, tc.needle) {
				t.Fatalf("%s: code=%d out=%q", tc.name, code, out)
			}
			assertBuildParity(t, node, script, tc.name+"-json",
				[]string{"--check", "--host", "--json"}, envWith(sub))
		})
	}

	// Shell expressions are not evaluated.
	sub := seedBuildFixture(t, true)
	marker := filepath.Join(sub.root, "shell-marker")
	data, _ := os.ReadFile(sub.makefile)
	mustWriteBuild(t, sub.makefile,
		string(data)+"HOST_SOURCES := $(shell touch "+marker+")\n", 0o600)
	touchBuildTime(t, sub.makefile, base)
	assertBuildParity(t, node, script, "makefile-shell-rejected",
		[]string{"--check", "--host"}, envWith(sub))
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("Makefile shell expression was executed")
	}

	// Syntax dep newer than syntax archive but not newer than binary.
	sub2 := seedBuildFixture(t, true)
	archive := filepath.Join(sub2.root, "syntax/build/libtrich_syntax.a")
	dep := filepath.Join(sub2.root, "syntax/host_bridge.c")
	touchBuildTime(t, archive, base)
	touchBuildTime(t, dep, time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC))
	code, out, _ := assertBuildParity(t, node, script, "syntax-dep-newer",
		[]string{"--check", "--host"}, envWith(sub2))
	if code != 1 || !strings.Contains(out, "syntax source newer than syntax archive") {
		t.Fatalf("syntax dep newer mismatch: code=%d out=%q", code, out)
	}
}

func TestBuildHelpersAndWrapper(t *testing.T) {
	if got := redact("token=supersecret"); got != "token=[redacted]" {
		t.Fatalf("redact token = %q", got)
	}
	if got := redact("Bearer abc.def"); got != "Bearer [redacted]" {
		t.Fatalf("redact bearer = %q", got)
	}
	if got := redact("Authorization: Bearer abc.def"); got != "Authorization: [redacted] abc.def" {
		t.Fatalf("redact authorization header = %q", got)
	}
	if got := redact("https://alice:secret@example.com/x"); got != "https://[redacted]@example.com/x" {
		t.Fatalf("redact URL = %q", got)
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(repoRoot, "bin", "trich-build")
	data, err := os.ReadFile(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("#!/bin/sh")) {
		t.Fatal("trich-build wrapper is not a POSIX sh script")
	}
	if bytes.Contains(data, []byte("exec node")) || bytes.Contains(data, []byte("trich-build.mjs")) {
		t.Fatal("trich-build wrapper references node/mjs")
	}
	cmd := exec.Command(wrapper, "--help")
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("wrapper --help failed: %v (stderr=%q)", err, errBuf.String())
	}
	if !strings.Contains(out.String(), "usage: trich-build") || errBuf.Len() != 0 {
		t.Fatalf("wrapper --help output=%q stderr=%q", out.String(), errBuf.String())
	}
}
