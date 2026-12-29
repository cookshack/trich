package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var aptTestReqSeq uint64

func newAptTestService(t *testing.T, role, caps string, socket bool, hostToken string) (*contextService, *revealCaptureIO, *clientState) {
	t.Helper()
	work := t.TempDir()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-apt-test", role, 8)
	t.Cleanup(func() { svc.closeAsync() })
	if hostToken != "" {
		svc.hostToken = hostToken
	}
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"` + role + `"`
	if caps != "" {
		hello += `,"capabilities":` + caps
	}
	if socket && hostToken != "" {
		hello += `,"host_token":"` + hostToken + `"`
	}
	hello += `}`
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

func aptSend(t *testing.T, svc *contextService, c *clientState, req map[string]any) string {
	t.Helper()
	id := fmt.Sprintf("apt-req-%d", atomic.AddUint64(&aptTestReqSeq, 1))
	payload := map[string]any{"v": 1, "id": id, "op": "apt"}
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

func aptRespByID(ioc *revealCaptureIO, id string) map[string]any {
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

func aptCall(t *testing.T, svc *contextService, ioc *revealCaptureIO, c *clientState, req map[string]any) map[string]any {
	t.Helper()
	id := aptSend(t, svc, c, req)
	deadline := time.After(8 * time.Second)
	for {
		if r := aptRespByID(ioc, id); r != nil {
			return r
		}
		select {
		case ev := <-svc.shellEvents:
			svc.handleShellEvent(ev)
		case <-deadline:
			t.Fatalf("timed out waiting for apt response %s; captured=%s", id, ioc.allText())
		}
	}
}

func aptShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func writeAptFake(t *testing.T, binDir, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(binDir, name), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
}

func aptFakeLogPrelude(logPath, name string) string {
	return "{\n  printf 'CALL %s\\n' " + aptShellQuote(name) + "\n  for a in \"$@\"; do printf 'ARGV:%s\\n' \"$a\"; done\n} >> " + aptShellQuote(logPath) + "\n"
}

func writeAptFakes(t *testing.T, binDir, logPath, envLog string) {
	t.Helper()
	aptCache := "#!/bin/sh\n" + aptFakeLogPrelude(logPath, "apt-cache") +
		"/usr/bin/env >> " + aptShellQuote(envLog) + "\n" +
		"case \"$1\" in\n" +
		"  search)\n" +
		"    case \"$2\" in\n" +
		"      slow*) sleep 5 ;;\n" +
		"    esac\n" +
		"    printf '\\033[31mbash\\033[0m - GNU Bourne-Again SHell\\n'\n" +
		"    printf 'coreutils - GNU core utilities\\n'\n" +
		"    printf 'token AUTH_SECRET_APT_123 should redact\\n'\n" +
		"    ;;\n" +
		"  show)\n" +
		"    if [ \"$2\" = \"missing\" ]; then printf 'show failed\\n' >&2; exit 1; fi\n" +
		"    printf 'Package: %s\\nDescription: Demo package\\n' \"$2\"\n" +
		"    ;;\n" +
		"esac\n"
	writeAptFake(t, binDir, "apt-cache", aptCache)
	dpkg := "#!/bin/sh\n" + aptFakeLogPrelude(logPath, "dpkg") +
		"/usr/bin/env >> " + aptShellQuote(envLog) + "\n" +
		"printf '/usr/bin/%s\\n/usr/share/doc/%s/copyright\\n' \"$2\" \"$2\"\n"
	writeAptFake(t, binDir, "dpkg", dpkg)
	sudo := "#!/bin/sh\n" + aptFakeLogPrelude(logPath, "sudo") +
		"/usr/bin/env >> " + aptShellQuote(envLog) + "\n" +
		"printf 'ran-sudo %s\\n' \"$*\"\n"
	writeAptFake(t, binDir, "sudo", sudo)
}

func readAptCalls(t *testing.T, logPath string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	var cur []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "CALL ") {
			if len(cur) > 0 {
				calls = append(calls, cur)
			}
			cur = []string{strings.TrimPrefix(line, "CALL ")}
		} else if strings.HasPrefix(line, "ARGV:") {
			cur = append(cur, strings.TrimPrefix(line, "ARGV:"))
		}
	}
	if len(cur) > 0 {
		calls = append(calls, cur)
	}
	return calls
}

func equalAptStrings(a, b []string) bool {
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

func aptContainsCall(calls [][]string, want []string) bool {
	for _, c := range calls {
		if equalAptStrings(c, want) {
			return true
		}
	}
	return false
}

func TestAptCapabilitiesRolesAndValidation(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeAptFakes(t, binDir, logPath, envLog)
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)
	cases := []struct {
		name     string
		role     string
		caps     string
		socket   bool
		token    string
		want     bool
		reasonOK bool
	}{
		{name: "stdio-edit-no-cap", role: "edit", caps: "", want: false, reasonOK: true},
		{name: "stdio-edit-apt", role: "edit", caps: `["apt"]`, want: true},
		{name: "stdio-command-apt", role: "command", caps: `["apt"]`, want: true},
		{name: "stdio-ro-apt", role: "read-only", caps: `["apt"]`, want: false},
		{name: "socket-edit-no-token", role: "edit", caps: `["apt"]`, socket: true, want: false, reasonOK: true},
		{name: "socket-edit-host-token", role: "edit", caps: `["apt"]`, socket: true, token: "host-secret", want: true},
		{name: "socket-command-host-token", role: "command", caps: `["apt"]`, socket: true, token: "host-secret", want: true},
	}
	for _, tc := range cases {
		svc, ioc, c := newAptTestService(t, tc.role, tc.caps, tc.socket, tc.token)
		hello := ioc.lastResponse(t)
		aa, ok := hello["apt_access"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing apt_access: %v", tc.name, hello)
		}
		if got := aa["granted"] == true; got != tc.want {
			t.Fatalf("%s: granted=%v want %v (%v)", tc.name, got, tc.want, aa)
		}
		actions, _ := aa["actions"].([]any)
		if len(actions) != 5 {
			t.Fatalf("%s: apt actions mismatch: %v", tc.name, aa)
		}
		caps, _ := hello["capabilities"].([]any)
		advertised := false
		for _, cp := range caps {
			if cp == "apt" {
				advertised = true
			}
		}
		if !advertised {
			t.Fatalf("%s: apt not advertised in capabilities", tc.name)
		}
		neg, _ := hello["negotiated_capabilities"].([]any)
		negApt := false
		for _, n := range neg {
			if n == "apt" {
				negApt = true
			}
		}
		if negApt != tc.want {
			t.Fatalf("%s: negotiated apt=%v want %v", tc.name, negApt, tc.want)
		}
		seq := svc.seq
		r := aptCall(t, svc, ioc, c, map[string]any{"action": "search", "term": "bash"})
		if !tc.want {
			if r["ok"] != false || r["code"] != "capability_denied" {
				t.Fatalf("%s: denial mismatch: %v", tc.name, r)
			}
			if tc.role == "read-only" {
				if r["role"] != tc.role {
					t.Fatalf("%s: read-only denial role mismatch: %v", tc.name, r)
				}
			} else if r["capability"] != "apt" || r["no_mutation"] != true {
				t.Fatalf("%s: apt capability denial mismatch: %v", tc.name, r)
			}
		} else {
			if r["ok"] != true {
				t.Fatalf("%s: granted apt call failed: %v", tc.name, r)
			}
			vid, _ := r["view_id"].(string)
			if vid == "" {
				t.Fatalf("%s: missing view_id: %v", tc.name, r)
			}
			if rec := shellOutputView(t, svc, vid); rec == nil {
				t.Fatalf("%s: missing apt output view", tc.name)
			}
		}
		if !tc.want {
			if svc.seq != seq {
				t.Fatalf("%s: denial mutated seq", tc.name)
			}
			if len(svc.vm.views) != 0 {
				t.Fatalf("%s: denial created views: %d", tc.name, len(svc.vm.views))
			}
		}
	}

	svc, ioc, _ := newAptTestService(t, "edit", `["apt"]`, false, "")
	bad := []struct {
		req    map[string]any
		reason string
	}{
		{map[string]any{"action": "search"}, "missing_search_term"},
		{map[string]any{"action": "search", "term": ""}, "empty_search_term"},
		{map[string]any{"action": "search", "term": "   \t"}, "empty_search_term"},
		{map[string]any{"action": "search", "term": "-oApt::Get=evil"}, "invalid_search_term"},
		{map[string]any{"action": "search", "term": "bad\x01term"}, "invalid_search_term"},
		{map[string]any{"action": "search", "term": strings.Repeat("x", 129)}, "invalid_search_term"},
		{map[string]any{"action": "info"}, "missing_package"},
		{map[string]any{"action": "info", "package": ""}, "missing_package"},
		{map[string]any{"action": "info", "package": "-oDpkg::Options=x"}, "invalid_package"},
		{map[string]any{"action": "contents", "package": "foo;rm -rf /"}, "invalid_package"},
		{map[string]any{"action": "install", "package": "foo/bar"}, "invalid_package"},
		{map[string]any{"action": "remove", "package": "foo\nbar"}, "invalid_package"},
		{map[string]any{"action": "remove", "package": strings.Repeat("a", 129)}, "invalid_package"},
		{map[string]any{"action": "bogus"}, "invalid_action"},
		{map[string]any{"action": "search", "term": "bash", "timeout_ms": 0}, ""},
		{map[string]any{"action": "search", "term": "bash", "open_in": "bogus"}, ""},
	}
	seq := svc.seq
	for _, tc := range bad {
		r := aptCall(t, svc, ioc, nil, tc.req)
		if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true {
			t.Fatalf("invalid apt request %v not rejected cleanly: %v", tc.req, r)
		}
		if tc.reason != "" && r["reason"] != tc.reason {
			t.Fatalf("reason for %v = %v want %s (%v)", tc.req, r["reason"], tc.reason, r)
		}
		if svc.seq != seq || len(svc.vm.views) != 0 {
			t.Fatalf("invalid apt request %v mutated state: seq=%d views=%d", tc.req, svc.seq, len(svc.vm.views))
		}
	}
}

func TestAptSearchResultViewEnvOutputAndSanitize(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeAptFakes(t, binDir, logPath, envLog)
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)
	t.Setenv("TRICH_SECRET_APT", "TRICH_SECRET_ENV_APT_SENTINEL")
	t.Setenv("API_KEY", "API_KEY_ENV_APT_SENTINEL")
	t.Setenv("MY_SECRET_PASSWORD", "MY_PASSWORD_APT_SENTINEL")

	svc, ioc, _ := newAptTestService(t, "edit", `["apt"]`, false, "")
	svc.authToken = "AUTH_SECRET_APT_123"
	stateBefore := sxAstToText(buildState(svc.core))
	frameBefore := sxAstToText(buildFrame(svc.core))

	r := aptCall(t, svc, ioc, nil, map[string]any{"action": "search", "term": "bash"})
	if r["ok"] != true || r["action"] != "search" || r["surface"] != aptSurfaceSearch {
		t.Fatalf("search response mismatch: %v", r)
	}
	vid, _ := r["view_id"].(string)
	if vid == "" {
		t.Fatalf("search missing view_id: %v", r)
	}
	rec := shellOutputView(t, svc, vid)
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	out := rec.Output
	if out.Kind != aptSurfaceSearch || out.Status != shellStatusExited ||
		out.ExitCode == nil || *out.ExitCode != 0 || out.Command != "bash" {
		t.Fatalf("search output metadata mismatch: %+v", out)
	}
	text := strings.Join(out.lines, "\n")
	if !strings.Contains(text, "bash - GNU Bourne-Again SHell") ||
		!strings.Contains(text, "coreutils - GNU core utilities") {
		t.Fatalf("search result output missing: %q", text)
	}
	if strings.Contains(text, "\x1b") || strings.Contains(text, "AUTH_SECRET_APT_123") ||
		!strings.Contains(text, "[redacted]") {
		t.Fatalf("search output not sanitized/redacted: %q", text)
	}
	if rec.Title != "Apt Search Result: bash" {
		t.Fatalf("search title mismatch: %q", rec.Title)
	}
	sv := outputSurface(t, svc, vid, false)
	if sv.Kind != viewKindOutput || !sv.Editable || sv.Buffer == nil ||
		sv.Buffer.Name != "Apt Search Result: bash" || sv.Point == nil || sv.Point.Line != 0 ||
		sv.Output == nil || sv.Output.Kind != aptSurfaceSearch {
		t.Fatalf("search surface view mismatch: %+v", sv)
	}
	if sxAstToText(buildState(svc.core)) != stateBefore ||
		sxAstToText(buildFrame(svc.core)) != frameBefore {
		t.Fatal("apt search mutated canonical state/frame")
	}
	calls := readAptCalls(t, logPath)
	if !aptContainsCall(calls, []string{"apt-cache", "search", "bash"}) || len(calls) != 1 {
		t.Fatalf("search argv mismatch: %#v", calls)
	}
	envRaw, err := os.ReadFile(envLog)
	if err != nil {
		t.Fatal(err)
	}
	envText := string(envRaw)
	for _, leaked := range []string{"TRICH_SECRET_ENV_APT_SENTINEL", "API_KEY_ENV_APT_SENTINEL", "MY_PASSWORD_APT_SENTINEL", "TRICH_SECRET_APT"} {
		if strings.Contains(envText, leaked) {
			t.Fatalf("apt child env leaked %s: %s", leaked, envText)
		}
	}
	for _, safe := range []string{"PATH=" + binDir, "LC_ALL=C", "LANG=C", "DEBIAN_FRONTEND=noninteractive"} {
		if !strings.Contains(envText, safe) {
			t.Fatalf("apt child env missing %s: %s", safe, envText)
		}
	}

	// Same surface+subject reuses the existing output view.
	r1 := aptCall(t, svc, ioc, nil, map[string]any{"action": "search", "term": "bash"})
	if r1["ok"] != true || r1["view_id"] != vid {
		t.Fatalf("search reuse mismatch: %v", r1)
	}
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	// A different term creates a new view and replaces the active pane; the
	// previous view remains live in the ring.
	r2 := aptCall(t, svc, ioc, nil, map[string]any{"action": "search", "term": "coreutils"})
	if r2["ok"] != true || r2["view_id"] == vid || r2["view_id"] == "" {
		t.Fatalf("new search view mismatch: %v", r2)
	}
	vid2, _ := r2["view_id"].(string)
	rec2 := shellOutputView(t, svc, vid2)
	pumpShellEvents(t, svc, func() bool { return !rec2.Output.Running })
	if len(svc.vm.views) < 2 {
		t.Fatalf("expected both apt search views live, got %d", len(svc.vm.views))
	}
}

func TestAptInfoContentsInstallRemoveArgvAndSplit(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeAptFakes(t, binDir, logPath, envLog)
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)

	svc, ioc, _ := newAptTestService(t, "edit", `["apt"]`, false, "")
	run := func(req map[string]any) (string, *shellViewState) {
		r := aptCall(t, svc, ioc, nil, req)
		if r["ok"] != true {
			t.Fatalf("apt request %v failed: %v", req, r)
		}
		vid, _ := r["view_id"].(string)
		rec := shellOutputView(t, svc, vid)
		pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
		return vid, rec.Output
	}
	searchID, searchOut := run(map[string]any{"action": "search", "term": "bash"})
	if searchOut.Kind != aptSurfaceSearch {
		t.Fatalf("search kind mismatch: %+v", searchOut)
	}
	searchPane := svc.vm.activePaneState()
	if searchPane == nil || searchPane.View != searchID {
		t.Fatalf("search view not active: %+v", searchPane)
	}

	// info in split pane (other pane) leaves source pane showing search.
	r := aptCall(t, svc, ioc, nil, map[string]any{
		"action": "info", "package": "zsh", "open_in": "split", "orientation": "vertical",
	})
	if r["ok"] != true {
		t.Fatalf("split info failed: %v", r)
	}
	splitID, _ := r["view_id"].(string)
	splitRec := shellOutputView(t, svc, splitID)
	pumpShellEvents(t, svc, func() bool { return !splitRec.Output.Running })
	newPane := svc.vm.activePaneState()
	if newPane == nil || newPane == searchPane || newPane.View != splitID {
		t.Fatalf("split apt info not in new active pane: %+v", newPane)
	}
	if searchPane.View != searchID {
		t.Fatalf("source pane lost search view: %q", searchPane.View)
	}
	if len(svc.vm.allPanes()) != 2 {
		t.Fatalf("split pane count=%d want 2", len(svc.vm.allPanes()))
	}

	infoID, infoOut := run(map[string]any{"action": "info", "package": "dash"})
	if infoOut.Kind != aptSurfaceInfo || infoOut.Status != shellStatusExited {
		t.Fatalf("info output mismatch: %+v", infoOut)
	}
	if !strings.Contains(strings.Join(infoOut.lines, "\n"), "Package: dash") {
		t.Fatalf("info lines mismatch: %#v", infoOut.lines)
	}
	if rec := svc.vm.byID[infoID]; rec == nil || rec.Title != "Apt Info: dash" {
		t.Fatalf("info title mismatch: %+v", rec)
	}

	contentsID, contentsOut := run(map[string]any{"action": "contents", "package": "dash"})
	if contentsOut.Kind != aptSurfaceContents ||
		!strings.Contains(strings.Join(contentsOut.lines, "\n"), "/usr/bin/dash") ||
		!strings.Contains(strings.Join(contentsOut.lines, "\n"), "/usr/share/doc/dash/copyright") {
		t.Fatalf("contents output mismatch: %+v", contentsOut)
	}
	if rec := svc.vm.byID[contentsID]; rec == nil || rec.Title != "Apt Contents: dash" {
		t.Fatalf("contents title mismatch: %+v", rec)
	}
	installID, installOut := run(map[string]any{"action": "install", "package": "dash"})
	if installOut.Kind != aptSurfaceInstall || installOut.Status != shellStatusExited {
		t.Fatalf("install output mismatch: %+v", installOut)
	}
	if rec := svc.vm.byID[installID]; rec == nil || rec.Title != "Apt Install: dash" {
		t.Fatalf("install title mismatch: %+v", rec)
	}
	removeID, removeOut := run(map[string]any{"action": "remove", "package": "dash"})
	if removeOut.Kind != aptSurfaceRemove || removeOut.Status != shellStatusExited {
		t.Fatalf("remove output mismatch: %+v", removeOut)
	}
	if rec := svc.vm.byID[removeID]; rec == nil || rec.Title != "Apt Remove: dash" {
		t.Fatalf("remove title mismatch: %+v", rec)
	}
	missingID, missingOut := run(map[string]any{"action": "info", "package": "missing"})
	if missingOut.Kind != aptSurfaceInfo || missingOut.Status != shellStatusExited ||
		missingOut.ExitCode == nil || *missingOut.ExitCode != 1 {
		t.Fatalf("missing info status mismatch: %+v", missingOut)
	}
	if !strings.Contains(strings.Join(missingOut.lines, "\n"), "show failed") {
		t.Fatalf("missing info stderr output missing: %#v", missingOut.lines)
	}
	_ = missingID

	calls := readAptCalls(t, logPath)
	wants := [][]string{
		{"apt-cache", "search", "bash"},
		{"apt-cache", "show", "dash"},
		{"apt-cache", "show", "zsh"},
		{"dpkg", "--listfiles", "dash"},
		{"sudo", "-n", "apt-get", "install", "--yes", "dash"},
		{"sudo", "-n", "apt-get", "remove", "--yes", "dash"},
	}
	for _, want := range wants {
		if !aptContainsCall(calls, want) {
			t.Fatalf("missing exact argv %v in %#v", want, calls)
		}
	}
	// The package subject is not interpreted as a shell command on rerun.
	payload := map[string]any{
		"v": 1, "id": "rerun-apt", "op": "shell-run", "action": "rerun", "view": infoID,
	}
	line, _ := json.Marshal(payload)
	svc.handleLine(string(line))
	if rr := ioc.lastResponse(t); rr["ok"] != false || rr["code"] != "invalid_request" {
		t.Fatalf("shell-run rerun on apt view not rejected: %v", rr)
	}
}

func TestAptTimeoutCancelConflictAndConcurrency(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeAptFakes(t, binDir, logPath, envLog)
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)

	svc, ioc, _ := newAptTestService(t, "edit", `["apt"]`, false, "")

	// Timeout bound kills the process group and settles timed_out.
	t0 := time.Now()
	r := aptCall(t, svc, ioc, nil, map[string]any{"action": "search", "term": "slowtimeout", "timeout_ms": 80})
	if r["ok"] != true {
		t.Fatalf("slow search start failed: %v", r)
	}
	vid, _ := r["view_id"].(string)
	rec := shellOutputView(t, svc, vid)
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	if rec.Output.Status != shellStatusTimedOut || rec.Output.Running {
		t.Fatalf("timeout status=%q running=%v want timed_out", rec.Output.Status, rec.Output.Running)
	}
	if time.Since(t0) > 3*time.Second {
		t.Fatalf("timeout did not bound runtime: %v", time.Since(t0))
	}

	// Same running view rejects duplicate with no mutation.
	r = aptCall(t, svc, ioc, nil, map[string]any{"action": "search", "term": "slowcancel", "timeout_ms": 5000})
	if r["ok"] != true {
		t.Fatalf("cancel search start failed: %v", r)
	}
	vid, _ = r["view_id"].(string)
	rec = shellOutputView(t, svc, vid)
	seq := svc.seq
	dupPayload := map[string]any{
		"v": 1, "id": "dup", "op": "apt", "action": "search", "term": "slowcancel", "timeout_ms": 5000,
	}
	line, _ := json.Marshal(dupPayload)
	svc.handleLine(string(line))
	dup := ioc.lastResponse(t)
	if dup["ok"] != false || dup["code"] != "event_failed" || dup["no_mutation"] != true {
		t.Fatalf("duplicate running apt request not rejected: %v", dup)
	}
	if svc.seq != seq {
		t.Fatalf("duplicate running apt request mutated seq")
	}
	interrupt := map[string]any{
		"v": 1, "id": "interrupt", "op": "shell-interrupt", "view": vid,
	}
	line, _ = json.Marshal(interrupt)
	svc.handleLine(string(line))
	ir := ioc.lastResponse(t)
	if ir["ok"] != true || ir["interrupted"] != true {
		t.Fatalf("apt shell-interrupt failed: %v", ir)
	}
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	if rec.Output.Status != shellStatusInterrupted {
		t.Fatalf("cancel status=%q want interrupted", rec.Output.Status)
	}

	// Concurrency cap: four running views allowed, fifth rejected.
	var ids []string
	for i := 0; i < aptMaxRunning; i++ {
		rr := aptCall(t, svc, ioc, nil, map[string]any{
			"action": "search", "term": fmt.Sprintf("slowcap%d", i), "timeout_ms": 5000,
		})
		if rr["ok"] != true {
			t.Fatalf("cap start %d failed: %v", i, rr)
		}
		id, _ := rr["view_id"].(string)
		ids = append(ids, id)
	}
	capReq := map[string]any{
		"v": 1, "id": "over-cap", "op": "apt", "action": "search",
		"term": "slowover", "timeout_ms": 5000,
	}
	line, _ = json.Marshal(capReq)
	svc.handleLine(string(line))
	over := ioc.lastResponse(t)
	if over["ok"] != false || over["code"] != "event_failed" {
		t.Fatalf("concurrency cap not enforced: %v", over)
	}
	for _, id := range ids {
		p := map[string]any{"v": 1, "id": "int-" + id, "op": "shell-interrupt", "view": id}
		b, _ := json.Marshal(p)
		svc.handleLine(string(b))
		rrec := shellOutputView(t, svc, id)
		pumpShellEvents(t, svc, func() bool { return !rrec.Output.Running })
	}
}

func TestAptRestoreClearsTransientOutput(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "argv.log")
	envLog := filepath.Join(t.TempDir(), "env.log")
	writeAptFakes(t, binDir, logPath, envLog)
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", binDir+":"+origPath)

	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-apt-restore", "command", 8)
	svc.restorePath = restorePath
	svc.authToken = "AUTH_SECRET_APT_123"
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command","capabilities":["apt"]}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	r := aptCall(t, svc, ioc, nil, map[string]any{"action": "search", "term": "secretterm"})
	if r["ok"] != true {
		t.Fatalf("search failed: %v", r)
	}
	vid, _ := r["view_id"].(string)
	rec := shellOutputView(t, svc, vid)
	pumpShellEvents(t, svc, func() bool { return !rec.Output.Running })
	savePayload := map[string]any{"v": 1, "id": "save", "op": "restore-save"}
	line, _ := json.Marshal(savePayload)
	svc.handleLine(string(line))
	if sr := ioc.lastResponse(t); sr["ok"] != true {
		t.Fatalf("restore-save failed: %v", sr)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"secretterm", "GNU Bourne-Again", "AUTH_SECRET_APT_123"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("apt restore leaked %q: %s", forbidden, data)
		}
	}
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	saw := false
	for _, rv := range saved.Views {
		if rv.ID == vid {
			saw = true
			if rv.Kind != viewKindOutput || rv.Surface != aptSurfaceSearch ||
				rv.Title != "Apt Search Result" {
				t.Fatalf("saved apt view mismatch: %+v", rv)
			}
		}
	}
	if !saw {
		t.Fatal("apt view missing from restore file")
	}
	svc.closeAsync()

	ioc2 := &revealCaptureIO{}
	restored := newContextService(sliceNew(work), ioc2, "ctx-apt-restore", "command", 8)
	t.Cleanup(func() { restored.closeAsync() })
	restored.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command","capabilities":["apt"]}`)
	if rr := ioc2.lastResponse(t); rr["ok"] != true {
		t.Fatalf("restore hello failed: %v", rr)
	}
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	rr := shellOutputView(t, restored, vid)
	if rr.Surface != aptSurfaceSearch || rr.Title != "Apt Search Result" ||
		rr.Output.Restored == false || rr.Output.Status != shellStatusRestored ||
		rr.Output.Running || rr.Output.Command != "" ||
		strings.Join(rr.Output.lines, "\n") != "" {
		t.Fatalf("restored apt view mismatch: surface=%q title=%q out=%+v", rr.Surface, rr.Title, rr.Output)
	}
	rerunPayload := map[string]any{
		"v": 1, "id": "rerun", "op": "shell-run", "action": "rerun", "view": vid,
	}
	line, _ = json.Marshal(rerunPayload)
	restored.handleLine(string(line))
	if rr2 := ioc2.lastResponse(t); rr2["ok"] != false || rr2["code"] != "invalid_request" {
		t.Fatalf("restored apt rerun not rejected: %v", rr2)
	}
}
