package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func newProcActionService(t *testing.T, work, procRoot, attribRoot, contextID string,
	role string, caps []string, manual bool) (*contextService, *saveAsCaptureIO) {
	t.Helper()
	ioc := &saveAsCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, contextID, role, 8)
	svc.applyProcessesOptions(ProcessesOptions{
		Root: procRoot, TickMs: 1000, ManualTick: manual, Access: "host",
	})
	svc.procAttribRoot = attribRoot
	capJSON := `"processes"`
	for _, c := range caps {
		if c == "process-actions" {
			capJSON += `,"process-actions"`
		}
	}
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"` +
		role + `","capabilities":[` + capJSON + `]}`
	svc.handleLine(hello)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func procRowByPID(t *testing.T, p map[string]any, pid int) map[string]any {
	t.Helper()
	rows, _ := p["rows"].([]any)
	for _, it := range rows {
		row, _ := it.(map[string]any)
		if int(row["pid"].(float64)) == pid {
			return row
		}
	}
	t.Fatalf("pid %d not found in rows", pid)
	return nil
}

func TestProcessDetailOverlayPayloadAndCaps(t *testing.T) {
	root := filepath.Join(t.TempDir(), "basic")
	copyProcTree(t, procFixturePath(t, "basic"), root)
	// Add 40 children of pid 1 to exercise bounded children detail.
	for i := 0; i < 40; i++ {
		pid := 2000 + i
		dir := filepath.Join(root, strconv.Itoa(pid))
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		stat := fmt.Sprintf("%d (child-%d) S 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0 700 4194304 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n", pid, i)
		if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(fmt.Sprintf("child-%d\n", i)), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "statm"), []byte("1 1 0 0 0 0 0\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "environ"), []byte("SECRET_DETAIL_ENV=TRICH_SECRET_SHOULD_NOT_BE_READ\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte("child\x00--password=TRICH_SECRET_SHOULD_NOT_BE_READ\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	work := t.TempDir()
	svc, ioc := newProcActionService(t, work, root, "", "ctx-detail", "edit", []string{"process-actions"}, true)
	defer svc.closeAsync()

	var opened []string
	procOpenObserver = func(rel string) { opened = append(opened, rel) }
	defer func() { procOpenObserver = nil }()
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := procPayloadFromResp(t, r)
	// Default selected row is pid 1; detail is derived from current rows only.
	detail, ok := p["detail"].(map[string]any)
	if !ok || detail == nil {
		t.Fatalf("detail missing on selected row: %v", p)
	}
	if int(detail["pid"].(float64)) != 1 || int(detail["ppid"].(float64)) != 0 ||
		detail["comm"] != "init" || detail["state"] != "S" ||
		int(detail["threads"].(float64)) != 1 || detail["row_id"] != "1:100" {
		t.Fatalf("detail base fields mismatch: %v", detail)
	}
	if detail["age_seconds"].(float64) != 99.5 || detail["starttime"].(float64) != 100 {
		t.Fatalf("detail age/start mismatch: %v", detail)
	}
	if detail["cpu_pct_ready"] != false || detail["mem_pct"].(float64) != 0 {
		t.Fatalf("detail cpu/mem mismatch: %v", detail)
	}
	if db, err := json.Marshal(detail); err != nil || len(db) > processesMaxDetailBytes {
		t.Fatalf("detail payload exceeds bounded cap: len=%d err=%v", len(db), err)
	}
	trich, _ := detail["trich"].(map[string]any)
	if trich == nil || trich["kind"] != "other" {
		t.Fatalf("detail trich mismatch: %v", detail["trich"])
	}
	children, _ := detail["children"].([]any)
	if len(children) != processesMaxDetailChildren || detail["children_truncated"] != true {
		t.Fatalf("detail children cap mismatch: len=%d truncated=%v", len(children), detail["children_truncated"])
	}
	firstChild := children[0].(map[string]any)
	if int(firstChild["pid"].(float64)) != 1001 {
		t.Fatalf("children order mismatch: %v", firstChild)
	}
	for _, forbidden := range []string{"cmdline", "environ", "fd"} {
		if _, has := detail[forbidden]; has {
			t.Fatalf("detail exposed forbidden field %s", forbidden)
		}
	}
	openedAfterTop := len(opened)
	// Moving the cursor updates detail immediately with no extra procfs reads.
	r = procCall(t, svc, ioc, `{"v":1,"id":"sel","op":"processes","action":"select","row_id":"1001:500"}`)
	p = procPayloadFromResp(t, r)
	detail = p["detail"].(map[string]any)
	if detail["row_id"] != "1001:500" || int(detail["pid"].(float64)) != 1001 {
		t.Fatalf("detail did not follow selection: %v", detail)
	}
	if kids, _ := detail["children"].([]any); len(kids) != 0 || detail["children_truncated"] != false {
		t.Fatalf("non-parent row children mismatch: %v", detail["children"])
	}
	if len(opened) != openedAfterTop {
		t.Fatalf("detail construction opened extra procfs paths: %v", opened[openedAfterTop:])
	}
	// Filter the selected row away: detail degrades cleanly to the reconciled row.
	r = procCall(t, svc, ioc, `{"v":1,"id":"fil","op":"processes","action":"filter","value":"worker"}`)
	p = procPayloadFromResp(t, r)
	detail = p["detail"].(map[string]any)
	if detail["row_id"] != "1002:600" {
		t.Fatalf("filtered detail selection mismatch: %v", detail)
	}
	// Malformed/empty table: detail null; no secret sentinels leak anywhere.
	r = procCall(t, svc, ioc, `{"v":1,"id":"fil2","op":"processes","action":"filter","value":"nope"}`)
	p = procPayloadFromResp(t, r)
	if p["detail"] != nil {
		t.Fatalf("empty table detail should be null: %v", p["detail"])
	}
	text := ioc.allText()
	if strings.Contains(text, "TRICH_SECRET_SHOULD_NOT_BE_READ") {
		t.Fatal("detail output leaked environ/cmdline sentinel")
	}
}

func TestProcessDetailRedactedPlaceholderHasNoDetail(t *testing.T) {
	work := t.TempDir()
	ioc := &saveAsCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-redact", "command", 8)
	svc.applyProcessesOptions(ProcessesOptions{Root: procFixturePath(t, "basic"), TickMs: 1000, ManualTick: true, Access: "host"})
	svc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command","capabilities":["processes"]}`)
	procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	defer svc.closeAsync()
	// Read-only sees the layout but a redacted processes placeholder without detail.
	ro := &clientState{ioc: ioc, role: "read-only", transport: "stdio"}
	svc.handleLineFor(ro, `{"v":1,"id":"h2","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only","capabilities":["processes","process-actions"]}`)
	svc.handleLineFor(ro, `{"v":1,"id":"v","op":"view"}`)
	last := ioc.last(t)
	if last["ok"] != true {
		t.Fatalf("read-only view failed: %v", last)
	}
	v := last["view"].(map[string]any)
	found := false
	for _, it := range v["views"].([]any) {
		sv := it.(map[string]any)
		if sv["kind"] != viewKindProcesses {
			continue
		}
		found = true
		proc := sv["processes"].(map[string]any)
		if proc["available"] != false || proc["reason"] != "capability_denied" {
			t.Fatalf("read-only processes not redacted: %v", proc)
		}
		if _, has := proc["detail"]; has {
			t.Fatalf("redacted placeholder leaked detail: %v", proc)
		}
	}
	if !found {
		t.Fatal("read-only layout missing processes entry")
	}
}

func TestProcessActionsCapabilityHelloMatrix(t *testing.T) {
	work := t.TempDir()
	svc := newContextService(sliceNew(work), &saveAsCaptureIO{}, "ctx-cap", "edit", 8)
	svc.applyProcessesOptions(DefaultProcessesOptions())
	svc.hostToken = "host-secret"
	// Direct grant matrix: view capability never grants action access.
	cases := []struct {
		role, transport, mode string
		requested, tokenOK    bool
		want                  bool
	}{
		{"edit", "stdio", "host", false, false, false},
		{"edit", "stdio", "host", true, false, true},
		{"command", "stdio", "host", true, true, true},
		{"read-only", "stdio", "host", true, true, false},
		{"edit", "socket", "host", true, false, false},
		{"edit", "socket", "host", true, true, true},
		{"command", "socket", "host", true, true, true},
		{"edit", "socket", "socket", true, false, false},
		{"command", "socket", "socket", true, false, false},
		{"edit", "stdio", "off", true, true, false},
		{"edit", "socket", "off", true, true, false},
	}
	for _, tc := range cases {
		svc.applyProcessesOptions(ProcessesOptions{Root: procFixturePath(t, "basic"), TickMs: 1000, Access: tc.mode})
		if got := svc.processActionsGrantFor(tc.role, tc.transport, tc.requested, tc.tokenOK); got != tc.want {
			t.Fatalf("processActionsGrantFor(%s,%s,%s,%v,%v)=%v want %v",
				tc.role, tc.transport, tc.mode, tc.requested, tc.tokenOK, got, tc.want)
		}
	}
	// Socket mode grants view access on request but still never action access
	// without the host token (separate capabilities).
	svc.applyProcessesOptions(ProcessesOptions{Root: procFixturePath(t, "basic"), TickMs: 1000, Access: "socket"})
	if !svc.processesGrantFor("edit", "socket", true, false) {
		t.Fatal("socket mode view grant missing")
	}
	if svc.processActionsGrantFor("edit", "socket", true, false) {
		t.Fatal("socket view grant must not grant process-actions")
	}

	// Hello negotiation over a simulated socket connection.
	type helloCase struct {
		name       string
		mode       string
		caps       string
		hostToken  string
		role       string
		wantView   bool
		wantAction bool
	}
	hcases := []helloCase{
		{"socket-view-only", "socket", `["processes"]`, "", "edit", true, false},
		{"socket-action-no-token", "socket", `["processes","process-actions"]`, "", "edit", true, false},
		{"socket-action-wrong-token", "socket", `["processes","process-actions"]`, "wrong", "edit", true, false},
		{"socket-action-host", "socket", `["processes","process-actions"]`, "host-secret", "edit", true, true},
		{"socket-command-host", "socket", `["processes","process-actions"]`, "host-secret", "command", true, true},
		{"socket-readonly", "socket", `["processes","process-actions"]`, "host-secret", "read-only", false, false},
	}
	for _, tc := range hcases {
		cioc := &saveAsCaptureIO{}
		s2 := newContextService(sliceNew(t.TempDir()), cioc, "ctx-hello-"+tc.name, "command", 8)
		s2.applyProcessesOptions(ProcessesOptions{Root: procFixturePath(t, "basic"), TickMs: 1000, Access: tc.mode})
		s2.hostToken = "host-secret"
		c := &clientState{ioc: cioc, role: tc.role, transport: "socket"}
		ht := ""
		if tc.hostToken != "" {
			ht = `,"host_token":"` + tc.hostToken + `"`
		}
		s2.handleLineFor(c, `{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"`+tc.role+`","capabilities":`+tc.caps+ht+`}`)
		r := cioc.last(t)
		if r["ok"] != true {
			t.Fatalf("%s hello failed: %v", tc.name, r)
		}
		pa := r["processes_access"].(map[string]any)
		gotView := pa["granted"] == true
		gotAction := false
		if paa, ok := r["process_actions_access"].(map[string]any); ok {
			gotAction = paa["granted"] == true
		}
		neg, _ := r["negotiated_capabilities"].([]any)
		negAction := false
		for _, n := range neg {
			if n == "process-actions" {
				negAction = true
			}
		}
		if gotView != tc.wantView || gotAction != tc.wantAction || negAction != tc.wantAction {
			t.Fatalf("%s: view=%v/%v action=%v/%v negAction=%v", tc.name, gotView, tc.wantView, gotAction, tc.wantAction, negAction)
		}
		caps, _ := r["capabilities"].([]any)
		advertised := false
		for _, cp := range caps {
			if cp == "process-actions" {
				advertised = true
			}
		}
		if !advertised {
			t.Fatalf("%s: process-actions not advertised in capabilities", tc.name)
		}
		// Read-only cannot use any action or top/processes; missing action
		// capability cannot use approved actions or destructive actions.
		if tc.role == "read-only" {
			s2.handleLineFor(c, `{"v":1,"id":"top","op":"top"}`)
			r = cioc.last(t)
			if r["ok"] != false || r["code"] != "capability_denied" || r["role"] != "read-only" {
				t.Fatalf("%s read-only top denial mismatch: %v", tc.name, r)
			}
		}
		s2.closeAsync()
	}
}

func TestProcessActionsDenialAndDestructiveUnsupported(t *testing.T) {
	work := t.TempDir()
	// Missing process-actions capability (only processes view requested).
	svcNo, iocNo := newProcActionService(t, work, procFixturePath(t, "basic"), "", "ctx-noact", "edit", nil, true)
	defer svcNo.closeAsync()
	procCall(t, svcNo, iocNo, `{"v":1,"id":"top","op":"top"}`)
	seq := svcNo.seq
	for _, action := range []string{"focus-session", "open-log", "stop", "restart", "kill", "signal", "renice", "attach"} {
		r := procCall(t, svcNo, iocNo,
			fmt.Sprintf(`{"v":1,"id":"a-%s","op":"processes","action":"%s","row_id":"1:100"}`, action, action))
		if r["ok"] != false || r["code"] != "capability_denied" ||
			r["capability"] != processActionsCapability || r["no_mutation"] != true ||
			r["action"] != action {
			t.Fatalf("missing action capability %s: %v", action, r)
		}
		if svcNo.seq != seq {
			t.Fatalf("%s missing-cap denial mutated seq", action)
		}
	}
	// Action capability granted for host stdio: deferred destructive actions
	// are explicitly unsupported with no mutation and no process signal;
	// `signal` is now the owner-approved explicit signal action.
	svc, ioc := newProcActionService(t, work, procFixturePath(t, "basic"), "", "ctx-act", "edit", []string{"process-actions"}, true)
	defer svc.closeAsync()
	procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	seq = svc.seq
	deferred := []string{"stop", "restart", "send-signal", "kill", "terminate",
		"renice", "nice", "setpriority", "attach", "detach", "control",
		"process-control", "pause", "resume", "stop-context", "restart-context",
		"stop-container", "restart-container", "stop-session", "restart-session"}
	for _, action := range deferred {
		r := procCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"d-%s","op":"processes","action":"%s","row_id":"1:100","pid":1,"starttime":100}`, action, action))
		if r["ok"] != false || r["code"] != "unsupported" ||
			r["no_mutation"] != true || r["policy"] != "deferred" ||
			r["action"] != action {
			t.Fatalf("destructive %s not refused structurally: %v", action, r)
		}
		if svc.seq != seq {
			t.Fatalf("destructive %s mutated seq", action)
		}
	}
	// Read-only role is denied processes ops before any action dispatch.
	roIoc := &saveAsCaptureIO{}
	roSvc := newContextService(sliceNew(t.TempDir()), roIoc, "ctx-ro", "read-only", 8)
	roSvc.applyProcessesOptions(ProcessesOptions{Root: procFixturePath(t, "basic"), TickMs: 1000, ManualTick: true, Access: "host"})
	roSvc.handleLine(`{"v":1,"id":"h","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only","capabilities":["processes","process-actions"]}`)
	seqRo := roSvc.seq
	r := procCall(t, roSvc, roIoc, `{"v":1,"id":"ro","op":"processes","action":"kill","row_id":"1:100"}`)
	if r["ok"] != false || r["code"] != "capability_denied" || r["role"] != "read-only" ||
		r["op"] != "processes" || r["seq"].(float64) != float64(seqRo) {
		t.Fatalf("read-only destructive denial mismatch: %v", r)
	}
	roSvc.closeAsync()
}

func TestProcessActionsNoSignalToRealProcess(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start sleep helper: %v", err)
	}
	realPID := cmd.Process.Pid
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	root := filepath.Join(t.TempDir(), "root")
	copyProcTree(t, procFixturePath(t, "basic"), root)
	// Add a row for the real helper PID with a deliberately wrong starttime:
	// signal revalidation must refuse the reused/mismatched identity.
	dir := filepath.Join(root, strconv.Itoa(realPID))
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	stat := fmt.Sprintf("%d (sleeper) S 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0 777 4194304 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n", realPID)
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "statm"), []byte("1 1 0 0 0 0 0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	svc, ioc := newProcActionService(t, work, root, "", "ctx-real", "edit", []string{"process-actions"}, true)
	defer svc.closeAsync()
	procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	rowID := fmt.Sprintf("%d:777", realPID)
	r := procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel","op":"processes","action":"select","row_id":"%s"}`, rowID))
	if r["ok"] != true {
		t.Fatalf("select helper row failed: %v", r)
	}
	seq := svc.seq
	for _, action := range []string{"kill", "stop", "restart", "renice", "attach"} {
		r := procCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"x-%s","op":"processes","action":"%s","row_id":"%s","pid":%d,"starttime":777}`, action, action, rowID, realPID))
		if r["ok"] != false || r["code"] != "unsupported" || r["no_mutation"] != true {
			t.Fatalf("%s response mismatch: %v", action, r)
		}
	}
	// Signal against a non-live /proc root is refused even when the fixture
	// row names a real local PID: fixture/custom proc roots never signal real
	// host processes.
	sig := procCall(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"x-signal","op":"processes","action":"signal","signal":15,"row_id":"%s","pid":%d,"starttime":777}`, rowID, realPID))
	if sig["ok"] != false || sig["code"] != "unsupported" || sig["no_mutation"] != true ||
		sig["policy"] != "live_proc_required" || sig["reason"] != "non_live_proc_root" {
		t.Fatalf("non-live proc-root signal response mismatch: %v", sig)
	}
	if svc.seq != seq {
		t.Fatalf("deferred/stale actions mutated seq")
	}
	if err := syscall.Kill(realPID, 0); err != nil {
		t.Fatalf("mismatched signal signaled/killed helper pid: %v", err)
	}
	// Action error responses never leak PID/comm.
	for _, action := range []string{"kill", "signal", "stop", "restart", "renice", "attach"} {
		r := procCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"leak-%s","op":"processes","action":"%s","row_id":"%s","pid":%d,"starttime":777}`, action, action, rowID, realPID))
		b, _ := json.Marshal(r)
		if strings.Contains(string(b), "sleeper") || strings.Contains(string(b), strconv.Itoa(realPID)) {
			t.Fatalf("action response leaked pid/comm: %s", string(b))
		}
	}
}

func TestProcessSignalDeliversToVerifiedProcess(t *testing.T) {
	startHelper := func(t *testing.T) (*exec.Cmd, int, int64) {
		t.Helper()
		cmd := exec.Command("sleep", "30")
		if err := cmd.Start(); err != nil {
			t.Skipf("cannot start sleep helper: %v", err)
		}
		pid := cmd.Process.Pid
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Skipf("cannot read helper stat: %v", err)
		}
		parsed, ok := parseProcStatLine(string(data))
		if !ok {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("cannot parse helper stat")
		}
		return cmd, pid, parsed.Starttime
	}
	selectRow := func(t *testing.T, svc *contextService, ioc *saveAsCaptureIO, pid int, start int64) string {
		t.Helper()
		procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
		rowID := fmt.Sprintf("%d:%d", pid, start)
		r := procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel","op":"processes","action":"select","row_id":"%s"}`, rowID))
		if r["ok"] != true {
			t.Fatalf("select helper row %s failed: %v", rowID, r)
		}
		return rowID
	}
	t.Run("default SIGTERM and stale revalidation", func(t *testing.T) {
		cmd, pid, start := startHelper(t)
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		work := t.TempDir()
		svc, ioc := newProcActionService(t, work, "", "", "ctx-sig", "edit", []string{"process-actions"}, true)
		defer svc.closeAsync()
		rowID := selectRow(t, svc, ioc, pid, start)
		seq := svc.seq
		for _, body := range []string{
			fmt.Sprintf(`{"v":1,"id":"b0","op":"processes","action":"signal","signal":0,"row_id":"%s"}`, rowID),
			fmt.Sprintf(`{"v":1,"id":"b65","op":"processes","action":"signal","signal":65,"row_id":"%s"}`, rowID),
			fmt.Sprintf(`{"v":1,"id":"bstr","op":"processes","action":"signal","signal":"TERM","row_id":"%s"}`, rowID),
		} {
			bad := procCall(t, svc, ioc, body)
			if bad["ok"] != false || bad["code"] != "invalid_request" || bad["no_mutation"] != true {
				t.Fatalf("invalid signal accepted: %v", bad)
			}
		}
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("invalid signals touched helper: %v", err)
		}
		noselect := procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sig0","op":"processes","action":"signal","signal":15,"row_id":"%d:%d"}`, pid, start+1))
		if noselect["ok"] != false || noselect["code"] != "stale_row" || noselect["no_mutation"] != true ||
			noselect["reason"] != "reused" {
			t.Fatalf("mismatched starttime signal response mismatch: %v", noselect)
		}
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("mismatched starttime signal touched helper: %v", err)
		}
		ok := procCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"sig","op":"processes","action":"signal","row_id":"%s","pid":%d,"starttime":%d}`, rowID, pid, start))
		if ok["ok"] != true || ok["action"] != "signal" || ok["delivered"] != true ||
			int(ok["signal"].(float64)) != int(syscall.SIGTERM) || ok["no_mutation"] != true {
			t.Fatalf("signal response mismatch: %v", ok)
		}
		if svc.seq != seq {
			t.Fatalf("signal mutated context seq")
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("helper exited without signal")
			}
			if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok &&
				ws.Signaled() && ws.Signal() != syscall.SIGTERM {
				t.Fatalf("helper got signal %v, want SIGTERM", ws.Signal())
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("helper did not terminate after SIGTERM")
		}
		// After the helper exits its stale row no longer has a live /proc
		// identity; signalling again is a structured stale no-op.
		stale := procCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"sig-stale","op":"processes","action":"signal","signal":15,"row_id":"%s","pid":%d,"starttime":%d}`, rowID, pid, start))
		if stale["ok"] != false || stale["code"] != "stale_row" || stale["no_mutation"] != true {
			t.Fatalf("vanished signal target response mismatch: %v", stale)
		}
	})
	t.Run("explicit signal", func(t *testing.T) {
		cmd, pid, start := startHelper(t)
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		work := t.TempDir()
		svc, ioc := newProcActionService(t, work, "", "", "ctx-sig2", "edit", []string{"process-actions"}, true)
		defer svc.closeAsync()
		rowID := selectRow(t, svc, ioc, pid, start)
		res := procCall(t, svc, ioc,
			fmt.Sprintf(`{"v":1,"id":"sig","op":"processes","action":"signal","signal":9,"row_id":"%s"}`, rowID))
		if res["ok"] != true || res["delivered"] != true || int(res["signal"].(float64)) != 9 {
			t.Fatalf("explicit signal response mismatch: %v", res)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("helper did not terminate after SIGKILL")
		}
	})
}
func TestProcessFocusSessionOwnScopeAndOpenLog(t *testing.T) {
	attrRoot := copyAttrFixtureOwnerOnly(t)
	work := t.TempDir()
	svc, ioc := newProcActionService(t, work, procFixturePath(t, "attribution"), attrRoot,
		"ctx-monitor", "command", []string{"process-actions"}, true)
	svc.profileConfig = &ProfileConfig{Profile: "Monitor"}
	defer svc.closeAsync()
	top := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	procViewID := top["view_id"].(string)
	p := procPayloadFromResp(t, top)
	rows := procRowsByPID(t, p)
	selID2004 := rows[2004]["id"].(string)
	selID2006 := rows[2006]["id"].(string)
	selID2001 := rows[2001]["id"].(string)
	if rows[2003]["trich"].(map[string]any)["session"] != "buf-1" {
		t.Fatalf("fixture row 2003 session missing: %v", rows[2003])
	}

	// Select own-context row with no matching Code view yet.
	r := procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel1","op":"processes","action":"select","row_id":"%s"}`, selID2004))
	if r["ok"] != true {
		t.Fatalf("select 2004 failed: %v", r)
	}
	seq := svc.seq
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"f0","op":"processes","action":"focus-session","row_id":"%s","pid":2004,"starttime":2504,"base_seq":%d,"source":"window","actor":"window"}`, selID2004, seq))
	if r["ok"] != false || r["code"] != "session_not_found" || r["no_mutation"] != true || r["action"] != processActionFocus {
		t.Fatalf("focus-session without view should be structured no-op: %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("session_not_found mutated seq")
	}

	// Create an existing Code view in this context mapped to the row's session ref.
	extRec := svc.vm.newView(viewKindExternal, "code-session", "Code: session")
	ext := newExternalViewState(extRec.ID, "ses_main", "", "main", "main", "session", "build")
	ext.BufferID = "buf-1"
	extRec.External = ext
	svc.vm.registerExternal(extAdapterRef(ext), "ses_main", extRec)
	svc.vm.installViewInActivePane(svc.core, extRec.ID, true)
	// Refocus processes view so the focus-session action must navigate away.
	fr := procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"fvp","op":"focus","view":"%s"}`, procViewID))
	if fr["ok"] != true {
		t.Fatalf("refocus processes failed: %v", fr)
	}
	procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel2","op":"processes","action":"select","row_id":"%s"}`, selID2004))
	seq = svc.seq
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"f1","op":"processes","action":"focus-session","row_id":"%s","pid":2004,"starttime":2504,"base_seq":%d,"source":"window","actor":"window"}`, selID2004, seq))
	if r["ok"] != true || r["action"] != processActionFocus || r["target_view"] != extRec.ID ||
		r["focus"] != extRec.ID || r["changed"] != true || r["target_kind"] != "agent" ||
		r["target_context"] != "ctx-monitor" {
		t.Fatalf("focus-session happy path mismatch: %v", r)
	}
	if svc.seq != seq+1 {
		t.Fatalf("focus-session seq=%d want %d", svc.seq, seq+1)
	}
	// Focus back to processes for open-log and scope checks.
	procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"fvp2","op":"focus","view":"%s"}`, procViewID))
	procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel3","op":"processes","action":"select","row_id":"%s"}`, selID2004))
	seq = svc.seq
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"log1","op":"processes","action":"open-log","row_id":"%s","pid":2004,"starttime":2504,"base_seq":%d,"source":"window","actor":"window"}`, selID2004, seq))
	if r["ok"] != true || r["action"] != processActionOpenLog || r["mode"] != "host-local" ||
		r["bounded"] != true || r["no_mutation"] != true || r["seq"].(float64) != float64(seq) {
		t.Fatalf("open-log happy path mismatch: %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("open-log bumped seq")
	}
	// Own service row open-log is allowed; out-of-scope other instance row is
	// denied with action_out_of_scope and no mutation.
	procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel4","op":"processes","action":"select","row_id":"%s"}`, selID2001))
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"log2","op":"processes","action":"open-log","row_id":"%s"}`, selID2001))
	if r["ok"] != true || r["no_mutation"] != true {
		t.Fatalf("open-log own service row mismatch: %v", r)
	}
	procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel5","op":"processes","action":"select","row_id":"%s"}`, selID2006))
	seq = svc.seq
	for _, action := range []string{"focus-session", "open-log", "signal"} {
		body := fmt.Sprintf(`{"v":1,"id":"oos-%s","op":"processes","action":"%s","row_id":"%s"}`, action, action, selID2006)
		if action == "signal" {
			body = fmt.Sprintf(`{"v":1,"id":"oos-signal","op":"processes","action":"signal","signal":15,"row_id":"%s"}`, selID2006)
		}
		r = procCall(t, svc, ioc, body)
		if r["ok"] != false || r["code"] != "action_out_of_scope" || r["no_mutation"] != true ||
			r["target_context"] != "ctx-work" || r["policy"] != "own_instance_only" {
			t.Fatalf("%s out-of-scope denial mismatch: %v", action, r)
		}
		if svc.seq != seq {
			t.Fatalf("%s out-of-scope mutated seq", action)
		}
	}
}

func TestProcessActionsStaleVanishedReusedAndSelectionChanged(t *testing.T) {
	root := filepath.Join(t.TempDir(), "tricky")
	copyProcTree(t, procFixturePath(t, "tricky"), root)
	work := t.TempDir()
	svc, ioc := newProcActionService(t, work, root, "", "ctx-stale", "edit", []string{"process-actions"}, true)
	defer svc.closeAsync()
	top := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := procPayloadFromResp(t, top)
	row10 := procRowByPID(t, p, 10)
	id10 := row10["id"].(string)
	start10 := int64(row10["starttime"].(float64))
	r := procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel","op":"processes","action":"select","row_id":"%s"}`, id10))
	if r["ok"] != true {
		t.Fatalf("select pid10 failed: %v", r)
	}
	seq := svc.seq
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"oklog","op":"processes","action":"open-log","row_id":"%s","pid":10,"starttime":%d}`, id10, start10))
	if r["ok"] != true || r["no_mutation"] != true || svc.seq != seq {
		t.Fatalf("pre-vanish open-log failed: %v", r)
	}
	// Vanished row: delete pid directory, tick, retry captured row target.
	if err := os.RemoveAll(filepath.Join(root, "10")); err != nil {
		t.Fatal(err)
	}
	procCall(t, svc, ioc, `{"v":1,"id":"tick1","op":"processes","action":"tick"}`)
	seq = svc.seq
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"gone","op":"processes","action":"open-log","row_id":"%s","pid":10,"starttime":%d}`, id10, start10))
	if r["ok"] != false || r["code"] != "stale_row" || r["reason"] != "vanished" ||
		r["no_mutation"] != true || r["action"] != processActionOpenLog {
		t.Fatalf("vanished row denial mismatch: %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("vanished row action mutated seq")
	}
	// Reused PID: restore pid directory with a different starttime, tick, then
	// retry the old pid+starttime target; must never act on the reused PID.
	copyProcTree(t, filepath.Join(procFixturePath(t, "tricky"), "10"), filepath.Join(root, "10"))
	statPath := filepath.Join(root, "10", "stat")
	data, err := os.ReadFile(statPath)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(data))
	lp := strings.LastIndex(line, ")")
	if lp < 0 {
		t.Fatal("malformed fixture stat")
	}
	rest := strings.Fields(line[lp+1:])
	// rest[0] is field 3 (state); field 22 (starttime) is index 19.
	if len(rest) <= 19 {
		t.Fatalf("fixture stat too short: %v", rest)
	}
	rest[19] = strconv.FormatInt(start10+500, 10)
	if err := os.WriteFile(statPath, []byte(line[:lp+1]+" "+strings.Join(rest, " ")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	procCall(t, svc, ioc, `{"v":1,"id":"tick2","op":"processes","action":"tick"}`)
	seq = svc.seq
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"reuse","op":"processes","action":"open-log","row_id":"%s","pid":10,"starttime":%d}`, id10, start10))
	if r["ok"] != false || r["code"] != "stale_row" || r["no_mutation"] != true {
		t.Fatalf("reused pid action mismatch: %v", r)
	}
	if svc.seq != seq {
		t.Fatalf("reused pid action mutated seq")
	}
	// Mismatched row_id vs pid/starttime is rejected without mutation.
	newID := fmt.Sprintf("10:%d", start10+500)
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"mismatch","op":"processes","action":"open-log","row_id":"%s","pid":10,"starttime":%d}`, newID, start10))
	if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true {
		t.Fatalf("mismatched target rejection mismatch: %v", r)
	}
	// Selection changed: select another visible row then target the previously
	// selected (still-existing) row id; must be a stale selection no-op.
	top2 := procCall(t, svc, ioc, `{"v":1,"id":"v2","op":"view"}`)
	p2 := procPayloadFromResp(t, top2)
	row17 := procRowByPID(t, p2, 17)
	id17 := row17["id"].(string)
	procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"sel17","op":"processes","action":"select","row_id":"%s"}`, id17))
	seq = svc.seq
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"selchg","op":"processes","action":"open-log","row_id":"%s","pid":10,"starttime":%d}`, newID, start10+500))
	if r["ok"] != false || r["code"] != "stale_row" || r["reason"] != "selection_changed" ||
		r["no_mutation"] != true || svc.seq != seq {
		t.Fatalf("selection-changed stale denial mismatch: %v", r)
	}
	// Removed old/new row id maybe not selected; target mismatch with fresh ID
	// and old pid/starttime is rejected.
	r = procCall(t, svc, ioc, fmt.Sprintf(`{"v":1,"id":"mismatch2","op":"processes","action":"open-log","row_id":"%s","pid":10,"starttime":%d}`, id17, start10))
	if r["ok"] != false || r["code"] != "invalid_request" || r["no_mutation"] != true {
		t.Fatalf("selection mismatch request validation mismatch: %v", r)
	}
}
