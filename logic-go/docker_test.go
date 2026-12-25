package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

var dockerTestReqSeq uint64

func newDockerTestService(t *testing.T, role string, caps string, socket bool, hostToken string) (*contextService, *revealCaptureIO, *clientState) {
	t.Helper()
	work := t.TempDir()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-docker-test", role, 8)
	t.Cleanup(func() { svc.closeAsync() })
	if socket {
		svc.hostToken = "host-secret"
	} else if hostToken != "" {
		svc.hostToken = hostToken
	}
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"` + role + `"`
	if caps != "" {
		hello += `,"capabilities":` + caps
	}
	ht := ""
	if hostToken != "" && socket {
		ht = `,"host_token":"` + hostToken + `"`
	}
	hello += ht + `}`
	var c *clientState
	if socket {
		c = &clientState{ioc: ioc, role: role, transport: "socket"}
		svc.handleLineFor(c, hello)
	} else {
		svc.handleLine(hello)
	}
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc, c
}

func dockerSend(t *testing.T, svc *contextService, c *clientState, req map[string]any) string {
	t.Helper()
	id := fmt.Sprintf("docker-req-%d", atomic.AddUint64(&dockerTestReqSeq, 1))
	payload := map[string]any{"v": 1, "id": id, "op": "docker"}
	for k, v := range req {
		payload[k] = v
	}
	line, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if c != nil {
		svc.handleLineFor(c, string(line))
	} else {
		svc.handleLine(string(line))
	}
	return id
}

func dockerResponseByID(ioc *revealCaptureIO, id string) map[string]any {
	ioc.mu.Lock()
	defer ioc.mu.Unlock()
	for i := len(ioc.responses) - 1; i >= 0; i-- {
		var out map[string]any
		if err := json.Unmarshal(ioc.responses[i], &out); err != nil {
			continue
		}
		if out["id"] == id {
			return out
		}
	}
	return nil
}

func dockerAwait(t *testing.T, svc *contextService, ioc *revealCaptureIO, id string) map[string]any {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		if r := dockerResponseByID(ioc, id); r != nil {
			return r
		}
		select {
		case ev := <-svc.dockerEvents:
			svc.handleDockerEvent(ev)
		case <-deadline:
			t.Fatalf("timed out waiting for docker response %s; captured=%s", id, ioc.allText())
		}
	}
}

func dockerCall(t *testing.T, svc *contextService, ioc *revealCaptureIO, c *clientState, req map[string]any) map[string]any {
	t.Helper()
	id := dockerSend(t, svc, c, req)
	return dockerAwait(t, svc, ioc, id)
}

func dockerShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func writeDockerFake(t *testing.T, dir, name, script string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return p
}

// dockerArgvLogScript returns a fake runtime script that logs each argv and
// filtered child environment, writes an optional stderr line, then cats the
// selected fixture file. An optional id=missing filter selects /dev/null.
func dockerArgvLogScript(logPath, envLog, fixturePath, stderrLine string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("{\n  printf 'CALL\\n'\n  for a in \"$@\"; do printf 'ARGV:%s\\n' \"$a\"; done\n} >> " + dockerShellQuote(logPath) + "\n")
	b.WriteString("printf '%s\\n' --- >> " + dockerShellQuote(envLog) + "\n")
	b.WriteString("/usr/bin/env >> " + dockerShellQuote(envLog) + "\n")
	if stderrLine != "" {
		b.WriteString("printf '%s\\n' " + dockerShellQuote(stderrLine) + " >&2\n")
	}
	b.WriteString("out=" + dockerShellQuote(fixturePath) + "\n")
	b.WriteString("for a in \"$@\"; do case \"$a\" in id=missing) out=/dev/null;; esac; done\n")
	b.WriteString("/usr/bin/cat \"$out\"\n")
	return b.String()
}

func readDockerLoggedArgv(t *testing.T, logPath string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read runtime log: %v", err)
	}
	calls := [][]string{}
	var cur []string
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if line == "CALL" {
			if cur != nil {
				calls = append(calls, cur)
			}
			cur = []string{}
			continue
		}
		if strings.HasPrefix(line, "ARGV:") {
			cur = append(cur, strings.TrimPrefix(line, "ARGV:"))
		}
	}
	if cur != nil {
		calls = append(calls, cur)
	}
	return calls
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func dockerFixture(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("fixtures", "docker", name))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestDockerCapabilityMatrixAndHello(t *testing.T) {
	work := t.TempDir()
	svc := newContextService(sliceNew(work), &revealCaptureIO{}, "ctx-grant", "edit", 8)
	svc.hostToken = "host-secret"
	defer svc.closeAsync()
	cases := []struct {
		role, transport string
		requested, tok  bool
		want            bool
	}{
		{"edit", "stdio", true, false, true},
		{"command", "stdio", true, true, true},
		{"read-only", "stdio", true, true, false},
		{"edit", "stdio", false, false, false},
		{"edit", "socket", true, false, false},
		{"command", "socket", true, false, false},
		{"edit", "socket", true, true, true},
		{"command", "socket", true, true, true},
		{"read-only", "socket", true, true, false},
	}
	for _, tc := range cases {
		if got := svc.dockerGrantFor(tc.role, tc.transport, tc.requested, tc.tok); got != tc.want {
			t.Fatalf("dockerGrantFor(%s,%s,%v,%v)=%v want %v",
				tc.role, tc.transport, tc.requested, tc.tok, got, tc.want)
		}
	}

	type helloCase struct {
		name      string
		role      string
		socket    bool
		caps      string
		hostToken string
		want      bool
	}
	hcases := []helloCase{
		{"stdio-edit-grant", "edit", false, `["docker"]`, "", true},
		{"stdio-command-grant", "command", false, `["docker"]`, "", true},
		{"stdio-edit-not-requested", "edit", false, `[]`, "", false},
		{"stdio-readonly-denied", "read-only", false, `["docker"]`, "", false},
		{"socket-no-token", "edit", true, `["docker"]`, "", false},
		{"socket-wrong-token", "edit", true, `["docker"]`, "wrong", false},
		{"socket-host-edit", "edit", true, `["docker"]`, "host-secret", true},
		{"socket-host-command", "command", true, `["docker"]`, "host-secret", true},
		{"socket-readonly", "read-only", true, `["docker"]`, "host-secret", false},
	}
	for _, tc := range hcases {
		s, ioc, c := newDockerTestService(t, tc.role, tc.caps, tc.socket, tc.hostToken)
		hello := ioc.lastResponse(t)
		da, ok := hello["docker_access"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing docker_access: %v", tc.name, hello)
		}
		if got := da["granted"] == true; got != tc.want {
			t.Fatalf("%s: granted=%v want %v", tc.name, got, tc.want)
		}
		stop, _ := da["stop"].(map[string]any)
		if stop == nil || stop["granted"] != false || stop["policy"] != "deferred" ||
			stop["reason"] != "owner_approval_required" {
			t.Fatalf("%s: stop policy mismatch: %v", tc.name, da)
		}
		actions, _ := da["actions"].([]any)
		if len(actions) != 3 {
			t.Fatalf("%s: docker actions mismatch: %v", tc.name, da)
		}
		caps, _ := hello["capabilities"].([]any)
		advertised := false
		for _, cp := range caps {
			if cp == "docker" {
				advertised = true
			}
		}
		if !advertised {
			t.Fatalf("%s: docker not advertised in capabilities", tc.name)
		}
		neg, _ := hello["negotiated_capabilities"].([]any)
		negDocker := false
		for _, n := range neg {
			if n == "docker" {
				negDocker = true
			}
		}
		if negDocker != tc.want {
			t.Fatalf("%s: negotiated docker=%v want %v", tc.name, negDocker, tc.want)
		}
		seq := s.seq
		if tc.role == "read-only" {
			r := dockerCall(t, s, ioc, c, map[string]any{"action": "list"})
			if r["ok"] != false || r["code"] != "capability_denied" || r["role"] != "read-only" {
				t.Fatalf("%s: read-only denial mismatch: %v", tc.name, r)
			}
		} else if !tc.want {
			r := dockerCall(t, s, ioc, c, map[string]any{"action": "list"})
			if r["ok"] != false || r["code"] != "capability_denied" ||
				r["capability"] != "docker" || r["no_mutation"] != true {
				t.Fatalf("%s: missing capability denial mismatch: %v", tc.name, r)
			}
			wantReason := "capability_required"
			if tc.socket {
				wantReason = "host_window_required"
			}
			if r["reason"] != wantReason {
				t.Fatalf("%s: denial reason=%v want %s", tc.name, r["reason"], wantReason)
			}
		}
		if s.seq != seq {
			t.Fatalf("%s: denial mutated seq", tc.name)
		}
	}
}

func TestDockerListArgvEnvFixturesAndSanitize(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeDockerFake(t, binDir, "docker",
		dockerArgvLogScript(logPath, envLog, dockerFixture(t, "list.tsv"), "RUNTIME_STDERR_SECRET"))
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)
	t.Setenv("TRICH_SECRET_TOKEN", "TRICH_SECRET_ENV_SENTINEL")
	t.Setenv("API_KEY", "TRICH_API_KEY_SENTINEL")
	t.Setenv("DOCKER_HOST", "unix:///tmp/fake-docker.sock")

	svc, ioc, c := newDockerTestService(t, "edit", `["docker"]`, false, "")
	svc.containerCfg.runtimeKind = "auto"
	stateBefore := sxAstToText(buildState(svc.core))
	frameBefore := sxAstToText(buildFrame(svc.core))
	seqBefore := svc.seq

	r := dockerCall(t, svc, ioc, c, map[string]any{})
	if r["ok"] != true || r["action"] != "list" || r["runtime_kind"] != "docker" ||
		r["status"] != "ok" || r["timed_out"] != false || r["cancelled"] != false ||
		r["no_mutation"] != true || r["read_only"] != true || r["truncated"] != false {
		t.Fatalf("list response mismatch: %v", r)
	}
	if r["seq"].(float64) != float64(seqBefore) || svc.seq != seqBefore {
		t.Fatalf("list mutated seq: %v", r["seq"])
	}
	if int(r["count"].(float64)) != 3 {
		t.Fatalf("list count mismatch: %v", r)
	}
	containers, _ := r["containers"].([]any)
	if len(containers) != 3 {
		t.Fatalf("list containers length: %v", r)
	}
	wantFirst := map[string]any{
		"id": "c1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6", "name": "web-frontend",
		"image": "ghcr.io/acme/web:latest", "image_short": "ghcr.io/acme/web:latest",
	}
	first := containers[0].(map[string]any)
	for k, v := range wantFirst {
		if first[k] != v {
			t.Fatalf("first container %s=%v want %v: %v", k, first[k], v, first)
		}
	}
	second := containers[1].(map[string]any)
	if second["image_short"] != "0123456789ab" {
		t.Fatalf("sha256 image_short mismatch: %v", second)
	}
	if containers[2].(map[string]any)["name"] != "cache-redis" {
		t.Fatalf("runtime order not preserved: %v", containers)
	}
	calls := readDockerLoggedArgv(t, logPath)
	wantArgv := []string{"ps", "--no-trunc", "--format", "{{.ID}}\t{{.Names}}\t{{.Image}}"}
	if len(calls) != 1 || !equalStrings(calls[0], wantArgv) {
		t.Fatalf("list argv not exact: %#v want %#v", calls, wantArgv)
	}
	envRaw, err := os.ReadFile(envLog)
	if err != nil {
		t.Fatal(err)
	}
	envText := string(envRaw)
	for _, leaked := range []string{"TRICH_SECRET_ENV_SENTINEL", "TRICH_API_KEY_SENTINEL", "TRICH_SECRET_TOKEN", "API_KEY"} {
		if strings.Contains(envText, leaked) {
			t.Fatalf("filtered env leaked %s: %s", leaked, envText)
		}
	}
	if !strings.Contains(envText, "DOCKER_HOST=unix:///tmp/fake-docker.sock") ||
		!strings.Contains(envText, "PATH="+binDir) {
		t.Fatalf("filtered env missing allowlisted runtime settings: %s", envText)
	}
	if strings.Contains(ioc.allText(), "RUNTIME_STDERR_SECRET") {
		t.Fatal("list response leaked runtime stderr")
	}
	if sxAstToText(buildState(svc.core)) != stateBefore ||
		sxAstToText(buildFrame(svc.core)) != frameBefore {
		t.Fatal("docker list mutated canonical state/frame")
	}
	if len(svc.vm.views) != 0 {
		t.Fatalf("docker list created views: %d", len(svc.vm.views))
	}
}

func TestDockerDetailsArgvSanitizeValidationAndNotFound(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeDockerFake(t, binDir, "docker",
		dockerArgvLogScript(logPath, envLog, dockerFixture(t, "sensitive-details.tsv"), "TRICH_STDERR_SECRET"))
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)

	svc, ioc, c := newDockerTestService(t, "edit", `["docker"]`, false, "")
	svc.containerCfg.runtimeKind = "docker"
	seqBefore := svc.seq

	// Canonical id + an alias field accepted additively.
	r := dockerCall(t, svc, ioc, c, map[string]any{"action": "details", "container": "badc0ffee123"})
	if r["ok"] != true || r["action"] != "details" || r["runtime_kind"] != "docker" ||
		r["status"] != "ok" || r["no_mutation"] != true || r["read_only"] != true {
		t.Fatalf("details response mismatch: %v", r)
	}
	if r["seq"].(float64) != float64(seqBefore) || svc.seq != seqBefore {
		t.Fatalf("details mutated seq: %v", r["seq"])
	}
	container, ok := r["container"].(map[string]any)
	if !ok || container == nil {
		t.Fatalf("details container missing: %v", r)
	}
	if container["id"] != "badc0ffee1234d5e6f7a8b9c0d1e2f3a" ||
		container["name"] != "api-secret" ||
		container["image"] != "registry.example/acme/api:1.2" ||
		container["image_short"] != "registry.example/acme/api:1.2" ||
		container["status"] != "Up 5 minutes" ||
		container["ports"] != "127.0.0.1:8443->8443/tcp" ||
		container["created"] != "2026-12-25 10:00:00 +0000 UTC" {
		t.Fatalf("details fields mismatch: %v", container)
	}
	cmd, _ := container["command"].(string)
	if !strings.Contains(cmd, "[url]") || !strings.Contains(cmd, "[redacted]") {
		t.Fatalf("details command not redacted: %q", cmd)
	}
	all := ioc.allText()
	for _, secret := range []string{"SUPER_SECRET_TOKEN", "HUNTER2", "user:pass", "example.invalid", "TRICH_STDERR_SECRET"} {
		if strings.Contains(all, secret) {
			t.Fatalf("details response leaked %s: %s", secret, all)
		}
	}
	calls := readDockerLoggedArgv(t, logPath)
	wantArgv := []string{"ps", "--no-trunc", "--filter", "id=badc0ffee123", "--format",
		"{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}\t{{.CreatedAt}}\t{{.Command}}"}
	if len(calls) != 1 || !equalStrings(calls[0], wantArgv) {
		t.Fatalf("details argv not exact: %#v want %#v", calls, wantArgv)
	}

	// Alias field accepted and still validated/bounded.
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "details", "container_id": "badc0ffee123"})
	if r["ok"] != true {
		t.Fatalf("details alias failed: %v", r)
	}
	if got := readDockerLoggedArgv(t, logPath); len(got) != 2 || got[1][3] != "id=badc0ffee123" {
		t.Fatalf("details alias argv mismatch: %#v", got)
	}

	// Empty runtime result -> structured not_found, no mutation, no stderr.
	callsBeforeNotFound := len(readDockerLoggedArgv(t, logPath))
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "details", "container": "missing"})
	if r["ok"] != false || r["code"] != "not_found" || r["no_mutation"] != true ||
		r["reason"] != "not_found" || r["action"] != "details" {
		t.Fatalf("details not_found mismatch: %v", r)
	}
	if r["seq"].(float64) != float64(seqBefore) || svc.seq != seqBefore {
		t.Fatalf("details not_found mutated seq")
	}
	if len(readDockerLoggedArgv(t, logPath)) != callsBeforeNotFound+1 {
		t.Fatalf("details not_found did not invoke runtime once")
	}

	// Strict validation denies argument injection and never invokes runtime.
	badRefs := []string{
		"--all", "-f", "abc;rm -rf /", "a b", "a/b", "a\nb", "a\tb", "$(id)",
		"`id`", "a=b", "a:b", ".hidden", "_x", strings.Repeat("a", 65), "",
	}
	callsBeforeBad := len(readDockerLoggedArgv(t, logPath))
	for _, ref := range badRefs {
		for _, action := range []string{"details", "stop"} {
			r := dockerCall(t, svc, ioc, c, map[string]any{"action": action, "container": ref})
			if r["ok"] != false || r["code"] != "invalid_container" ||
				r["no_mutation"] != true || r["action"] != action {
				t.Fatalf("invalid ref %q action %s mismatch: %v", ref, action, r)
			}
			if r["seq"].(float64) != float64(seqBefore) {
				t.Fatalf("invalid ref %q mutated seq", ref)
			}
			b, _ := json.Marshal(r)
			if ref != "" && strings.Contains(string(b), ref) {
				t.Fatalf("invalid ref echoed in response: %s", string(b))
			}
		}
	}
	if len(readDockerLoggedArgv(t, logPath)) != callsBeforeBad {
		t.Fatal("invalid container refs invoked the runtime")
	}
	for _, req := range []map[string]any{
		{"action": "details"},
		{"action": "details", "container": 7},
		{"action": "details", "container": "abc", "container_id": "def"},
		{"action": "details", "container": "abc", "timeout_ms": 0},
		{"action": "details", "container": "abc", "timeout_ms": dockerMaxTimeoutMs + 1},
	} {
		r := dockerCall(t, svc, ioc, c, req)
		if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true {
			t.Fatalf("invalid request %v mismatch: %v", req, r)
		}
	}
}

func TestDockerStopDeferredAndArgvContract(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeDockerFake(t, binDir, "docker",
		dockerArgvLogScript(logPath, envLog, dockerFixture(t, "list.tsv"), ""))
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)

	svc, ioc, c := newDockerTestService(t, "command", `["docker"]`, false, "")
	seqBefore := svc.seq
	r := dockerCall(t, svc, ioc, c, map[string]any{"action": "stop", "container": "d4e5f6a7b8c9"})
	if r["ok"] != false || r["code"] != "capability_denied" ||
		r["capability"] != "docker-stop" || r["policy"] != "deferred" ||
		r["reason"] != "owner_approval_required" || r["stop_enabled"] != false ||
		r["read_only"] != true || r["no_mutation"] != true || r["action"] != "stop" {
		t.Fatalf("stop deferred response mismatch: %v", r)
	}
	if r["seq"].(float64) != float64(seqBefore) || svc.seq != seqBefore {
		t.Fatal("deferred stop mutated seq")
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("deferred stop invoked the runtime: err=%v", err)
	}
	if len(svc.dockerJobs) != 0 {
		t.Fatalf("deferred stop created jobs: %d", len(svc.dockerJobs))
	}
	// Deferred stop also does not require a runtime to be present.
	t.Setenv("PATH", "/usr/bin:/bin")
	svc.containerCfg.runtimeKind = "auto"
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "stop", "container": "d4e5f6a7b8c9"})
	if r["ok"] != false || r["code"] != "capability_denied" || r["policy"] != "deferred" {
		t.Fatalf("stop without runtime should stay deferred: %v", r)
	}

	// Pure argv contract for the future owner-approved stop path.
	stopArgv := dockerRuntimeArgv("stop", "d4e5f6a7b8c9")
	if !equalStrings(stopArgv, []string{"stop", "d4e5f6a7b8c9"}) {
		t.Fatalf("stop argv contract mismatch: %#v", stopArgv)
	}
	if !equalStrings(dockerRuntimeArgv("list", ""),
		[]string{"ps", "--no-trunc", "--format", dockerListFormat}) {
		t.Fatal("list argv builder mismatch")
	}
	if !equalStrings(dockerRuntimeArgv("details", "abc"),
		[]string{"ps", "--no-trunc", "--filter", "id=abc", "--format", dockerDetailsFormat}) {
		t.Fatal("details argv builder mismatch")
	}
}

func waitDockerPIDGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("runtime child pid %d still alive after timeout/cancel", pid)
}

func readDockerChildPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil && strings.TrimSpace(string(raw)) != "" {
			var pid int
			if _, serr := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &pid); serr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("runtime child pid file did not appear: %s", path)
	return 0
}

func TestDockerTimeoutCancelProcessGroupCleanup(t *testing.T) {
	binDir := t.TempDir()
	pidPath := filepath.Join(t.TempDir(), "child.pid")
	script := "#!/bin/sh\n/bin/sleep 30 &\nprintf '%s\\n' \"$!\" > " + dockerShellQuote(pidPath) + "\nwait\n"
	writeDockerFake(t, binDir, "docker", script)
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)

	// Timeout kills the whole process group and settles as a bounded status.
	svc, ioc, c := newDockerTestService(t, "edit", `["docker"]`, false, "")
	svc.containerCfg.runtimeKind = "docker"
	_ = os.Remove(pidPath)
	start := time.Now()
	r := dockerCall(t, svc, ioc, c, map[string]any{"action": "list", "timeout_ms": 120})
	elapsed := time.Since(start)
	if elapsed > 5*time.Second {
		t.Fatalf("timeout took too long: %s", elapsed)
	}
	if r["ok"] != true || r["status"] != "timed_out" || r["timed_out"] != true ||
		r["cancelled"] != false || r["no_mutation"] != true {
		t.Fatalf("timeout response mismatch: %v", r)
	}
	if containers, _ := r["containers"].([]any); len(containers) != 0 {
		t.Fatalf("timed-out list returned containers: %v", containers)
	}
	pid := readDockerChildPID(t, pidPath)
	waitDockerPIDGone(t, pid)
	if len(svc.dockerJobs) != 0 {
		t.Fatalf("timeout left jobs: %d", len(svc.dockerJobs))
	}

	// Explicit cancel settles the original request as cancelled and cleans up.
	_ = os.Remove(pidPath)
	svc2, ioc2, c2 := newDockerTestService(t, "edit", `["docker"]`, false, "")
	svc2.containerCfg.runtimeKind = "docker"
	origID := dockerSend(t, svc2, c2, map[string]any{"action": "list", "timeout_ms": 30000})
	deadline := time.Now().Add(2 * time.Second)
	for len(svc2.dockerJobs) != 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(svc2.dockerJobs) != 1 {
		t.Fatalf("running job missing: %d", len(svc2.dockerJobs))
	}
	pid2 := readDockerChildPID(t, pidPath)
	cr := dockerCall(t, svc2, ioc2, c2, map[string]any{"action": "cancel", "request_id": origID})
	if cr["ok"] != true || cr["action"] != "cancel" || cr["cancelled"] != true ||
		int(cr["cancelled_count"].(float64)) != 1 || cr["no_mutation"] != true {
		t.Fatalf("cancel response mismatch: %v", cr)
	}
	ids, _ := cr["docker_ids"].([]any)
	if len(ids) != 1 || !strings.HasPrefix(ids[0].(string), "docker-") {
		t.Fatalf("cancel docker_ids mismatch: %v", cr)
	}
	or := dockerAwait(t, svc2, ioc2, origID)
	if or["ok"] != true || or["status"] != "cancelled" || or["cancelled"] != true ||
		or["timed_out"] != false {
		t.Fatalf("cancelled original response mismatch: %v", or)
	}
	if containers, _ := or["containers"].([]any); len(containers) != 0 {
		t.Fatalf("cancelled list returned containers: %v", containers)
	}
	waitDockerPIDGone(t, pid2)
	if len(svc2.dockerJobs) != 0 {
		t.Fatalf("cancel left jobs: %d", len(svc2.dockerJobs))
	}
	// Cancel with a stale target is structured not_found.
	nr := dockerCall(t, svc2, ioc2, c2, map[string]any{"action": "cancel", "docker_id": "docker-999"})
	if nr["ok"] != false || nr["code"] != "not_found" || nr["no_mutation"] != true {
		t.Fatalf("stale cancel mismatch: %v", nr)
	}
}

func TestDockerRuntimeResolutionUnavailableAndFallback(t *testing.T) {
	origPath := os.Getenv("PATH")
	// No runtime on PATH -> runtime_unavailable.
	emptyDir := t.TempDir()
	t.Setenv("PATH", emptyDir+":/usr/bin:/bin")
	svc, ioc, c := newDockerTestService(t, "edit", `["docker"]`, false, "")
	svc.containerCfg.runtimeKind = "auto"
	caseDir := t.TempDir()
	logPath := filepath.Join(caseDir, "podman.log")
	envLog := filepath.Join(caseDir, "podman.env")
	writeDockerFake(t, emptyDir, "podman",
		dockerArgvLogScript(logPath, envLog, dockerFixture(t, "list.tsv"), ""))
	// Remove podman again for the first unavailable check.
	if err := os.Remove(filepath.Join(emptyDir, "podman")); err != nil {
		t.Fatal(err)
	}
	r := dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != false || r["code"] != "runtime_unavailable" ||
		r["runtime_kind"] != "auto" || r["reason"] != "runtime_not_found" ||
		r["no_mutation"] != true || r["action"] != "list" {
		t.Fatalf("missing runtime mismatch: %v", r)
	}
	if r["seq"].(float64) != 0 || svc.seq != 0 {
		t.Fatal("runtime_unavailable mutated seq")
	}
	svc.containerCfg.runtimeKind = "docker"
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != false || r["code"] != "runtime_unavailable" || r["runtime_kind"] != "docker" {
		t.Fatalf("explicit missing runtime mismatch: %v", r)
	}

	// auto falls back to podman when docker is absent.
	writeDockerFake(t, emptyDir, "podman",
		dockerArgvLogScript(logPath, envLog, dockerFixture(t, "list.tsv"), ""))
	svc.containerCfg.runtimeKind = "auto"
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != true || r["runtime_kind"] != "podman" || int(r["count"].(float64)) != 3 {
		t.Fatalf("auto podman fallback mismatch: %v", r)
	}
	if calls := readDockerLoggedArgv(t, logPath); len(calls) != 1 ||
		!equalStrings(calls[0], []string{"ps", "--no-trunc", "--format", dockerListFormat}) {
		t.Fatalf("podman fallback argv mismatch: %#v", calls)
	}

	// Explicit docker never falls back to podman.
	_ = os.Remove(logPath)
	svc.containerCfg.runtimeKind = "docker"
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != false || r["code"] != "runtime_unavailable" {
		t.Fatalf("explicit docker must not fall back: %v", r)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatal("explicit docker fallback invoked podman")
	}

	// Runtime exits non-zero: structured docker_unavailable, no stderr leak.
	dockerBin := t.TempDir()
	t.Setenv("PATH", dockerBin+":/usr/bin:/bin")
	writeDockerFake(t, dockerBin, "docker",
		"#!/bin/sh\nprintf '%s\\n' 'Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running? TRICH_DAEMON_SECRET' >&2\nexit 1\n")
	svc.containerCfg.runtimeKind = "docker"
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != false || r["code"] != "docker_unavailable" ||
		r["reason"] != "daemon_unavailable" || r["runtime_kind"] != "docker" ||
		r["no_mutation"] != true {
		t.Fatalf("daemon unavailable mismatch: %v", r)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "TRICH_DAEMON_SECRET") ||
		strings.Contains(string(b), "docker.sock") || strings.Contains(string(b), "/var/run") {
		t.Fatalf("daemon error leaked raw stderr/path: %s", string(b))
	}
	writeDockerFake(t, dockerBin, "docker",
		"#!/bin/sh\nprintf '%s\\n' 'general failure TRICH_CMD_SECRET' >&2\nexit 2\n")
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != false || r["code"] != "docker_unavailable" ||
		r["reason"] != "runtime_command_failed" {
		t.Fatalf("runtime command failed mismatch: %v", r)
	}
	if strings.Contains(ioc.allText(), "TRICH_CMD_SECRET") {
		t.Fatal("runtime stderr secret leaked")
	}
	// details "No such container" maps to not_found; other failure maps to
	// docker_unavailable.
	writeDockerFake(t, dockerBin, "docker",
		"#!/bin/sh\nprintf '%s\\n' 'Error response from daemon: No such container: abc' >&2\nexit 1\n")
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "details", "container": "abc"})
	if r["ok"] != false || r["code"] != "not_found" {
		t.Fatalf("details no-such-container mismatch: %v", r)
	}
	// Runtime binary found but exec start fails (bad interpreter).
	writeDockerFake(t, dockerBin, "docker", "#!/nonexistent/interpreter\n")
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != false || r["code"] != "docker_unavailable" ||
		r["reason"] != "runtime_start_failed" {
		t.Fatalf("runtime start failure mismatch: %v", r)
	}
	// Restore original PATH for other tests.
	t.Setenv("PATH", origPath)
}

func TestDockerOutputCapsTruncationAndJobCap(t *testing.T) {
	binDir := t.TempDir()
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":/usr/bin:/bin")
	svc, ioc, c := newDockerTestService(t, "edit", `["docker"]`, false, "")
	svc.containerCfg.runtimeKind = "docker"

	// Huge stdout is capped and truncated, rows bounded.
	bigScript := "#!/bin/sh\ni=0\nwhile [ $i -lt 20000 ]; do printf 'id%05d\\tname%05d\\timg:latest\\n' $i $i; i=$((i+1)); done\n"
	writeDockerFake(t, binDir, "docker", bigScript)
	r := dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != true || r["truncated"] != true || r["output_truncated"] != true ||
		int(r["output_bytes"].(float64)) > dockerMaxStdoutBytes ||
		int(r["output_limit"].(float64)) != dockerMaxStdoutBytes {
		t.Fatalf("stdout cap mismatch: %v", r)
	}
	containers, _ := r["containers"].([]any)
	if len(containers) == 0 || len(containers) > dockerMaxRows {
		t.Fatalf("stdout cap row count mismatch: %d", len(containers))
	}
	if b, _ := json.Marshal(r); len(b) > 1<<20 {
		t.Fatalf("response not bounded: %d bytes", len(b))
	}

	// Row cap even when stdout is small.
	rowsScript := "#!/bin/sh\ni=0\nwhile [ $i -lt 300 ]; do printf 'a%03d\\tn%03d\\timg\\n' $i $i; i=$((i+1)); done\n"
	writeDockerFake(t, binDir, "docker", rowsScript)
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != true || r["rows_truncated"] != true || r["truncated"] != true ||
		int(r["count"].(float64)) != dockerMaxRows {
		t.Fatalf("row cap mismatch: %v", r)
	}

	// Field caps flag fields_truncated and bound each column.
	longName := strings.Repeat("n", 400)
	longImage := strings.Repeat("i", 600)
	longCmd := strings.Repeat("c", 1200)
	fieldScript := "#!/bin/sh\nprintf '%s\\t%s\\t%s\\tUp\\t80/tcp\\tnow\\t%s\\n' 'abc123' " +
		dockerShellQuote(longName) + " " + dockerShellQuote(longImage) + " " + dockerShellQuote(longCmd) + "\n"
	writeDockerFake(t, binDir, "docker", fieldScript)
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "details", "container": "abc123"})
	if r["ok"] != true || r["fields_truncated"] != true || r["truncated"] != true {
		t.Fatalf("field cap mismatch: %v", r)
	}
	det := r["container"].(map[string]any)
	if len(det["name"].(string)) > dockerMaxNameBytes ||
		len(det["image"].(string)) > dockerMaxImageBytes ||
		len(det["command"].(string)) > dockerMaxCommandBytes {
		t.Fatalf("detail field not capped: %v", det)
	}

	// Huge stderr on failure is capped and never returned.
	writeDockerFake(t, binDir, "docker",
		"#!/bin/sh\ni=0\nwhile [ $i -lt 5000 ]; do printf 'stderr-secret-%05d\\n' $i >&2; i=$((i+1)); done\nexit 1\n")
	r = dockerCall(t, svc, ioc, c, map[string]any{"action": "list"})
	if r["ok"] != false || r["code"] != "docker_unavailable" {
		t.Fatalf("stderr failure mismatch: %v", r)
	}
	if b, _ := json.Marshal(r); len(b) > 2048 || strings.Contains(ioc.allText(), "stderr-secret") {
		t.Fatalf("stderr leaked or response unbounded: %s", string(b))
	}

	// Bounded concurrent job cap: 4 running jobs, 5th refused, cancel all.
	slowScript := "#!/bin/sh\n/bin/sleep 30 &\nwait\n"
	writeDockerFake(t, binDir, "docker", slowScript)
	svc2, ioc2, c2 := newDockerTestService(t, "edit", `["docker"]`, false, "")
	svc2.containerCfg.runtimeKind = "docker"
	ids := make([]string, 0, dockerMaxRunning)
	for i := 0; i < dockerMaxRunning; i++ {
		ids = append(ids, dockerSend(t, svc2, c2, map[string]any{"action": "list", "timeout_ms": 30000}))
	}
	if len(svc2.dockerJobs) != dockerMaxRunning {
		t.Fatalf("job cap setup: %d jobs", len(svc2.dockerJobs))
	}
	seqBefore := svc2.seq
	fifth := dockerCall(t, svc2, ioc2, c2, map[string]any{"action": "list", "timeout_ms": 30000})
	if fifth["ok"] != false || fifth["code"] != "event_failed" ||
		fifth["reason"] != "max_concurrent" || fifth["no_mutation"] != true ||
		int(fifth["max_concurrent"].(float64)) != dockerMaxRunning {
		t.Fatalf("job cap refusal mismatch: %v", fifth)
	}
	if svc2.seq != seqBefore {
		t.Fatal("job cap refusal mutated seq")
	}
	cr := dockerCall(t, svc2, ioc2, c2, map[string]any{"action": "cancel"})
	if cr["ok"] != true || int(cr["cancelled_count"].(float64)) != dockerMaxRunning {
		t.Fatalf("cancel all mismatch: %v", cr)
	}
	for _, id := range ids {
		or := dockerAwait(t, svc2, ioc2, id)
		if or["ok"] != true || or["status"] != "cancelled" || or["cancelled"] != true {
			t.Fatalf("cancel-all original %s mismatch: %v", id, or)
		}
	}
	if len(svc2.dockerJobs) != 0 {
		t.Fatalf("cancel-all left jobs: %d", len(svc2.dockerJobs))
	}
	t.Setenv("PATH", origPath)
}

func TestDockerNoMutationRestoreAndSecretNonLeak(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeDockerFake(t, binDir, "docker",
		dockerArgvLogScript(logPath, envLog, dockerFixture(t, "details.tsv"), "TRICH_STDERR_NONLEAK"))
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)
	t.Setenv("TRICH_TOKEN", "TRICH_SECRET_NONLEAK")
	t.Setenv("OPENCODE_TOKEN", "OPENCODE_SECRET_NONLEAK")

	svc, ioc, c := newDockerTestService(t, "command", `["docker"]`, false, "")
	svc.containerCfg.runtimeKind = "docker"
	svc.authToken = "CAPABILITY_SECRET_NONLEAK"
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc.restorePath = restorePath
	stateBefore := sxAstToText(buildState(svc.core))
	frameBefore := sxAstToText(buildFrame(svc.core))
	seqBefore := svc.seq
	containersBefore := len(svc.containers)

	for _, req := range []map[string]any{
		{"action": "list"},
		{"action": "details", "container": "d4e5f6a7b8c9"},
		{"action": "stop", "container": "d4e5f6a7b8c9"},
		{"action": "details", "container": "--bad"},
		{"action": "cancel", "docker_id": "docker-999"},
	} {
		r := dockerCall(t, svc, ioc, c, req)
		if r["seq"].(float64) != float64(seqBefore) {
			t.Fatalf("request %v mutated seq: %v", req, r["seq"])
		}
	}
	if svc.seq != seqBefore || len(svc.vm.views) != 0 || len(svc.containers) != containersBefore {
		t.Fatal("docker op mutated service views/containers/seq")
	}
	if sxAstToText(buildState(svc.core)) != stateBefore ||
		sxAstToText(buildFrame(svc.core)) != frameBefore {
		t.Fatal("docker op mutated canonical state/frame")
	}
	if _, err := os.Stat(restorePath); !os.IsNotExist(err) {
		t.Fatalf("docker op touched restore path: %v", err)
	}
	if ioc.eventCount() != 0 {
		t.Fatalf("docker op emitted subscription events: %d", ioc.eventCount())
	}
	all := ioc.allText()
	for _, secret := range []string{
		"TRICH_SECRET_NONLEAK", "OPENCODE_SECRET_NONLEAK", "CAPABILITY_SECRET_NONLEAK",
		"TRICH_STDERR_NONLEAK",
	} {
		if strings.Contains(all, secret) {
			t.Fatalf("docker responses leaked secret %s: %s", secret, all)
		}
	}
	envRaw, err := os.ReadFile(envLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"TRICH_SECRET_NONLEAK", "OPENCODE_SECRET_NONLEAK"} {
		if strings.Contains(string(envRaw), secret) {
			t.Fatalf("runtime child env leaked secret %s", secret)
		}
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("fake docker lookup broke: %v", err)
	}
}
