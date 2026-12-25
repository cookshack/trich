package logic

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

/* ------------------------------------------------------------------------- */
/* Deterministic async service stress/liveness/resource audit                 */

const stressFakeManScript = `#!/bin/sh
isw=0
last=""
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
  last="$a"
done
case "$last" in
  slow)
    if [ "$isw" = 1 ]; then printf '/fake/man1/slow.1.gz\n'; exit 0; fi
    sleep 120.789 &
    child=$!
    printf '%s %s\n' "$$" "$child" > "$STRESS_PID_DIR/man-$$.pid" 2>/dev/null || true
    wait "$child"
    ;;
  body)
    if [ "$isw" = 1 ]; then printf '/fake/man1/body.1.gz\n'; exit 0; fi
    printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - marker BODY_MARKER_XYZ\n\nSEE ALSO\n       printf(3)\n'
    ;;
  *)
    if [ "$isw" = 1 ]; then printf '/fake/man1/%s.1.gz\n' "$last"; exit 0; fi
    printf 'PAGE(1)\n\nNAME\n       page - ok\n'
    ;;
esac
`

func stressSetupMan(t *testing.T) (pidDir string) {
	t.Helper()
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	pidDir = filepath.Join(root, "pids")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(pidDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "man"), []byte(stressFakeManScript), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("STRESS_PID_DIR", pidDir)
	return pidDir
}

func stressWriteFile(t *testing.T, work, rel, data string) {
	t.Helper()
	full := filepath.Join(work, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0666); err != nil {
		t.Fatal(err)
	}
}

func stressSearchWorkspace(t *testing.T) string {
	t.Helper()
	work := t.TempDir()
	stressWriteFile(t, work, "notes.txt", "alpha\nbeta\n")
	stressWriteFile(t, work, "sub/a.txt", "alpha sub\n")
	stressWriteFile(t, work, "hit.txt", "needle one\n")
	for i := 0; i < 240; i++ {
		stressWriteFile(t, work, fmt.Sprintf("bulk/f%04d.txt", i),
			strings.Repeat("bulk filler content line\n", 30))
	}
	return work
}

func stressSlowShellCommand(prefix, marker string) string {
	return fmt.Sprintf("printf '%s\\n'; sleep 120.789 & child=$!; printf '%%s %%s\\n' \"$$\" \"$child\" > \"$STRESS_PID_DIR/%s-$$.pid\"; wait \"$child\"",
		marker, prefix)
}

func stressPidSnapshot(dir, prefix string) map[string]bool {
	out := map[string]bool{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			out[e.Name()] = true
		}
	}
	return out
}

func stressWaitNewPidFiles(t *testing.T, dir, prefix string, before map[string]bool, want int, timeout time.Duration) [][]int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		entries, _ := os.ReadDir(dir)
		found := make([]string, 0, want)
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, prefix) && before[name] == false {
				found = append(found, name)
			}
		}
		if len(found) >= want {
			out := make([][]int, 0, len(found))
			complete := true
			for _, name := range found {
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					complete = false
					break
				}
				fields := strings.Fields(string(data))
				if len(fields) < 2 {
					complete = false
					break
				}
				p1, err1 := strconv.Atoi(fields[0])
				p2, err2 := strconv.Atoi(fields[1])
				if err1 != nil || err2 != nil {
					complete = false
					break
				}
				out = append(out, []int{p1, p2})
			}
			if complete {
				return out
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d pid file(s) prefix %q (found %d)", want, prefix, len(found))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func stressWaitNewPids(t *testing.T, dir, prefix string, before map[string]bool, timeout time.Duration) []int {
	t.Helper()
	// Under bounded parallel stage load a spawned shell/man helper can start
	// later than in isolation; keep the observation window generous (the
	// service's own timeout/cancel assertions above remain unchanged).
	if timeout < 6*time.Second {
		timeout = 6 * time.Second
	}
	files := stressWaitNewPidFiles(t, dir, prefix, before, 1, timeout)
	pids := make([]int, 0, len(files)*2)
	for _, pair := range files {
		pids = append(pids, pair...)
	}
	return pids
}

func stressProcessRunning(pid int) bool {
	if pid <= 0 {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	idx := strings.LastIndexByte(string(data), ')')
	if idx < 0 || idx+2 >= len(data) {
		return true
	}
	state := data[idx+2]
	return state != 'Z' && state != 'X'
}

func stressWaitPidsDead(t *testing.T, pids []int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		alive := []int{}
		for _, pid := range pids {
			if stressProcessRunning(pid) {
				alive = append(alive, pid)
			}
		}
		if len(alive) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("child processes still alive after %v: %v", timeout, alive)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func stressAssertNoSecrets(t *testing.T, label, text string, secrets []string) {
	t.Helper()
	for _, secret := range secrets {
		if secret != "" && strings.Contains(text, secret) {
			t.Fatalf("%s leaked %q: %.400s", label, secret, text)
		}
	}
}

func stressReadMemStatus(t *testing.T) (rssKiB int64, threads int) {
	t.Helper()
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatalf("read /proc/self/status: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				n, _ := strconv.ParseInt(fields[1], 10, 64)
				rssKiB = n
			}
		}
		if strings.HasPrefix(line, "Threads:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				n, _ := strconv.Atoi(fields[1])
				threads = n
			}
		}
	}
	return rssKiB, threads
}

func stressWaitGoroutines(t *testing.T, limit int, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	last := runtime.NumGoroutine()
	for {
		last = runtime.NumGoroutine()
		if last <= limit {
			return last
		}
		if time.Now().After(deadline) {
			return last
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func stressPumpEvents(t *testing.T, svc *contextService, ioc *revealCaptureIO, until func() bool, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		if until() {
			return
		}
		select {
		case ev := <-svc.manEvents:
			svc.handleManEvent(ev)
		case ev := <-svc.searchEvents:
			svc.handleSearchEvent(ev)
		case ev := <-svc.shellEvents:
			svc.handleShellEvent(ev)
		case <-deadline:
			t.Fatalf("timed out pumping async events")
		}
	}
}

func stressResponseByID(t *testing.T, ioc *revealCaptureIO, id string) map[string]any {
	t.Helper()
	ioc.mu.Lock()
	defer ioc.mu.Unlock()
	for i := len(ioc.responses) - 1; i >= 0; i-- {
		var out map[string]any
		if err := json.Unmarshal(ioc.responses[i], &out); err != nil {
			t.Fatalf("invalid response JSON: %v", err)
		}
		if fmt.Sprint(out["id"]) == id {
			return out
		}
	}
	return nil
}

func TestAsyncStressDirectCancelTimeoutAndShutdownCycles(t *testing.T) {
	pidDir := stressSetupMan(t)
	work := stressSearchWorkspace(t)
	t.Setenv("TRICH_STRESS_SECRET", "ENV_STRESS_SECRET_VALUE")
	t.Setenv("MY_SECRET", "ENV_STRESS_SECRET_TWO")
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	initialGoroutines := runtime.NumGoroutine()

	svc, ioc := newShellTestService(t, work, "command")
	svc.authToken = "AUTH_STRESS_SECRET_TOKEN"
	svc.restorePath = restorePath

	r := shellReq(t, svc, ioc, map[string]any{"id": "rs-before", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save before stress failed: %v", r)
	}
	beforeRestore, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	baseSeq := svc.seq
	baseViews := len(svc.vm.views)

	// A successful read-only man read must not mutate service or restore state.
	r = manRead(t, svc, ioc, map[string]any{"id": "body-read", "op": "man", "page": "body"})
	if r["ok"] != true || strings.Contains(fmt.Sprint(r["text"]), "BODY_MARKER_XYZ") == false {
		t.Fatalf("body man read failed: %v", r)
	}

	for cycle := 0; cycle < 3; cycle++ {
		// Man cancel: child must be killed and the original request settled once.
		beforePids := stressPidSnapshot(pidDir, "man-")
		mid := fmt.Sprintf("man-cancel-%d", cycle)
		manSend(t, svc, map[string]any{
			"id": mid, "op": "man", "page": "slow", "timeout_ms": 5000,
		})
		pids := stressWaitNewPids(t, pidDir, "man-", beforePids, 2*time.Second)
		cr := manImmediate(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("man-cancel-req-%d", cycle),
			"op": "man-cancel", "request_id": mid,
		})
		if cr["ok"] != true || cr["cancelled"] != true || cr["cancelled_count"].(float64) != 1 {
			t.Fatalf("man-cancel response mismatch: %v", cr)
		}
		resp := manPump(t, svc, ioc, mid)
		if resp["ok"] != true || resp["cancelled"] != true || resp["status"] != manStatusCancelled {
			t.Fatalf("cancelled man response mismatch: %v", resp)
		}
		stressWaitPidsDead(t, pids, 2*time.Second)
		if len(svc.manJobs) != 0 {
			t.Fatalf("man job leaked after cancel cycle %d: %d", cycle, len(svc.manJobs))
		}

		// Man timeout kills the process group and settles timed_out.
		beforePids = stressPidSnapshot(pidDir, "man-")
		tid := fmt.Sprintf("man-timeout-%d", cycle)
		manSend(t, svc, map[string]any{
			"id": tid, "op": "man", "page": "slow", "timeout_ms": 600,
		})
		pids = stressWaitNewPids(t, pidDir, "man-", beforePids, 2*time.Second)
		resp = manPump(t, svc, ioc, tid)
		if resp["ok"] != true || resp["timed_out"] != true || resp["status"] != manStatusTimedOut {
			t.Fatalf("timed out man response mismatch: %v", resp)
		}
		stressWaitPidsDead(t, pids, 2*time.Second)
		if len(svc.manJobs) != 0 {
			t.Fatalf("man job leaked after timeout cycle %d", cycle)
		}

		// Workspace-search cancel and timeout cycles, bounded and read-only.
		sid := fmt.Sprintf("search-cancel-%d", cycle)
		wsSend(t, svc, ioc, map[string]any{
			"id": sid, "op": "workspace-search", "query": "no match on this line",
		})
		cr = wsImmediate(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("search-cancel-req-%d", cycle),
			"op": "workspace-search-cancel", "request_id": sid,
		})
		if cr["ok"] != true || cr["cancelled"] != true || cr["cancelled_count"].(float64) != 1 {
			t.Fatalf("workspace-search-cancel response mismatch: %v", cr)
		}
		resp = wsPumpSearch(t, svc, ioc, sid)
		if resp["ok"] != true || resp["cancelled"] != true || resp["status"] != "cancelled" {
			t.Fatalf("cancelled search response mismatch: %v", resp)
		}

		tsid := fmt.Sprintf("search-timeout-%d", cycle)
		wsSend(t, svc, ioc, map[string]any{
			"id": tsid, "op": "workspace-search", "query": "no match on this line", "timeout_ms": 1,
		})
		resp = wsPumpSearch(t, svc, ioc, tsid)
		if resp["ok"] != true || resp["timed_out"] != true || resp["status"] != "timed_out" {
			t.Fatalf("timed out search response mismatch: %v", resp)
		}
		if len(svc.searchJobs) != 0 {
			t.Fatalf("search job leaked after cycle %d", cycle)
		}

		// Secret query must not appear in the response or errors.
		qid := fmt.Sprintf("search-secret-%d", cycle)
		wsSend(t, svc, ioc, map[string]any{
			"id": qid, "op": "workspace-search", "query": "QUERY_STRESS_SECRET_TOKEN",
		})
		resp = wsPumpSearch(t, svc, ioc, qid)
		if resp["ok"] != true {
			t.Fatalf("secret query search failed: %v", resp)
		}
		raw, _ := json.Marshal(resp)
		stressAssertNoSecrets(t, "search response", string(raw), []string{
			"QUERY_STRESS_SECRET_TOKEN", "AUTH_STRESS_SECRET_TOKEN",
		})

		stressPumpEvents(t, svc, ioc, func() bool {
			return len(svc.manJobs) == 0 && len(svc.searchJobs) == 0 && len(svc.shellEvents) == 0
		}, 2*time.Second)
	}

	if svc.seq != baseSeq || len(svc.vm.views) != baseViews {
		t.Fatalf("read-only ops mutated state: seq=%d want %d views=%d want %d",
			svc.seq, baseSeq, len(svc.vm.views), baseViews)
	}
	r = shellReq(t, svc, ioc, map[string]any{"id": "rs-after-ro", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save after read-only failed: %v", r)
	}
	afterRestore, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(beforeRestore, afterRestore) == false {
		t.Fatalf("read-only ops changed restore file")
	}
	stressAssertNoSecrets(t, "restore after read-only", string(afterRestore), []string{
		"QUERY_STRESS_SECRET_TOKEN", "BODY_MARKER_XYZ", "AUTH_STRESS_SECRET_TOKEN",
		"ENV_STRESS_SECRET_VALUE", "ENV_STRESS_SECRET_TWO",
	})

	// Repeated shell interrupt/timeout cycles kill the whole process group.
	shellCmd := stressSlowShellCommand("shell", "SHELL_OUTPUT_STRESS_SECRET")
	for cycle := 0; cycle < 3; cycle++ {
		beforePids := stressPidSnapshot(pidDir, "shell-")
		vr := shellReq(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("shell-int-%d", cycle), "op": "shell-run",
			"surface": "shell", "command": shellCmd,
		})
		if vr["ok"] != true {
			t.Fatalf("shell interrupt run failed: %v", vr)
		}
		viewID, _ := vr["view_id"].(string)
		pids := stressWaitNewPids(t, pidDir, "shell-", beforePids, 2*time.Second)
		ir := shellReq(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("shell-interrupt-%d", cycle), "op": "shell-interrupt", "view": viewID,
		})
		if ir["ok"] != true || ir["interrupted"] != true {
			t.Fatalf("shell interrupt failed: %v", ir)
		}
		out := waitShellDone(t, svc, viewID)
		if out.Status != shellStatusInterrupted || out.Running {
			t.Fatalf("shell interrupt status mismatch: status=%s running=%v", out.Status, out.Running)
		}
		stressWaitPidsDead(t, pids, 2*time.Second)

		beforePids = stressPidSnapshot(pidDir, "shell-")
		vr = shellReq(t, svc, ioc, map[string]any{
			"id": fmt.Sprintf("shell-tmo-%d", cycle), "op": "shell-run",
			"surface": "shell", "command": shellCmd, "timeout_ms": 600,
		})
		if vr["ok"] != true {
			t.Fatalf("shell timeout run failed: %v", vr)
		}
		viewID, _ = vr["view_id"].(string)
		pids = stressWaitNewPids(t, pidDir, "shell-", beforePids, 2*time.Second)
		out = waitShellDone(t, svc, viewID)
		if out.Status != shellStatusTimedOut || out.Running {
			t.Fatalf("shell timeout status mismatch: status=%s running=%v", out.Status, out.Running)
		}
		stressWaitPidsDead(t, pids, 2*time.Second)
		if svc.shellRunningCount() != 0 {
			t.Fatalf("shell running view leaked after cycle %d", cycle)
		}
	}

	r = shellReq(t, svc, ioc, map[string]any{"id": "rs-after-shell", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save after shell failed: %v", r)
	}
	finalRestore, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	stressAssertNoSecrets(t, "restore after shell", string(finalRestore), []string{
		"AUTH_STRESS_SECRET_TOKEN", "QUERY_STRESS_SECRET_TOKEN",
		"SHELL_OUTPUT_STRESS_SECRET", "sleep 120.789",
		"BODY_MARKER_XYZ", "ENV_STRESS_SECRET_VALUE", "ENV_STRESS_SECRET_TWO",
	})

	// Invalid requests never echo secret query/page/command/token content.
	var raw []byte
	r = manImmediate(t, svc, ioc, map[string]any{
		"id": "bad-man-secret", "op": "man", "page": "MAN_STRESS_SECRET",
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("invalid man response = %v", r)
	}
	raw, _ = json.Marshal(r)
	stressAssertNoSecrets(t, "man invalid error", string(raw), []string{"MAN_STRESS_SECRET"})

	r = wsImmediate(t, svc, ioc, map[string]any{
		"id": "bad-ws-secret", "op": "workspace-search",
		"query": "QUERY_STRESS_SECRET_TOKEN[", "regex": true,
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("invalid search response = %v", r)
	}
	raw, _ = json.Marshal(r)
	stressAssertNoSecrets(t, "search invalid error", string(raw), []string{"QUERY_STRESS_SECRET_TOKEN"})

	r = shellReq(t, svc, ioc, map[string]any{
		"id": "bad-shell-secret", "op": "shell-run", "surface": "shell",
		"command": "echo SHELL_CMD_SECRET_TOKEN", "cwd": "bad\x00cwd",
	})
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("invalid shell cwd response = %v", r)
	}
	raw, _ = json.Marshal(r)
	stressAssertNoSecrets(t, "shell invalid error", string(raw), []string{
		"SHELL_CMD_SECRET_TOKEN", "AUTH_STRESS_SECRET_TOKEN",
	})

	// Shutdown while man and shell jobs are running must kill children promptly.
	svc.closeAsync()
	svc2, ioc2 := newShellTestService(t, work, "command")
	svc2.authToken = "AUTH_STRESS_SECRET_TOKEN"
	beforePids := stressPidSnapshot(pidDir, "shell-")
	vr := shellReq(t, svc2, ioc2, map[string]any{
		"id": "shutdown-shell", "op": "shell-run", "surface": "shell",
		"command": stressSlowShellCommand("shell", "SHELL_OUTPUT_STRESS_SECRET"), "timeout_ms": 5000,
	})
	if vr["ok"] != true {
		t.Fatalf("shutdown shell run failed: %v", vr)
	}
	shellPids := stressWaitNewPids(t, pidDir, "shell-", beforePids, 2*time.Second)
	beforeManPids := stressPidSnapshot(pidDir, "man-")
	manSend(t, svc2, map[string]any{
		"id": "shutdown-man", "op": "man", "page": "slow", "timeout_ms": 5000,
	})
	manPids := stressWaitNewPids(t, pidDir, "man-", beforeManPids, 2*time.Second)
	start := time.Now()
	svc2.closeAsync()
	if time.Since(start) > 2*time.Second {
		t.Fatalf("closeAsync with running jobs took %v", time.Since(start))
	}
	stressWaitPidsDead(t, append(shellPids, manPids...), 2*time.Second)

	g := stressWaitGoroutines(t, initialGoroutines+12, 2*time.Second)
	if g > initialGoroutines+12 {
		t.Fatalf("goroutine leak after direct stress: %d vs initial %d", g, initialGoroutines)
	}
}

/* ------------------------------------------------------------------------- */
/* Socket transport stress client/server helpers                              */

type stressClient struct {
	name      string
	conn      net.Conn
	mu        sync.Mutex
	writeMu   sync.Mutex
	pending   map[string]chan map[string]any
	forbidden []string
	leak      string
	rawCount  int
	eventCnt  int
	next      int
	done      chan struct{}
	readErr   error
	closeOnce sync.Once
}

func stressClientSecrets(token string) []string {
	return []string{
		token, "QUERY_STRESS_SECRET_TOKEN", "MAN_STRESS_SECRET",
		"SHELL_CMD_SECRET_TOKEN", "ENV_STRESS_SECRET_VALUE", "ENV_STRESS_SECRET_TWO",
	}
}

func stressIDKey(id any) string {
	return fmt.Sprintf("%T:%v", id, id)
}

func newStressClient(socketPath, name string) (*stressClient, error) {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, err
	}
	c := &stressClient{
		name:    name,
		conn:    conn,
		pending: map[string]chan map[string]any{},
		done:    make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *stressClient) readLoop() {
	defer close(c.done)
	r := bufio.NewReader(c.conn)
	for {
		line, err := r.ReadString('\n')
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed != "" {
			c.mu.Lock()
			c.rawCount++
			for _, secret := range c.forbidden {
				if secret != "" && strings.Contains(trimmed, secret) && c.leak == "" {
					c.leak = fmt.Sprintf("forbidden %q in %.200s", secret, trimmed)
				}
			}
			c.mu.Unlock()
			var msg map[string]any
			if jerr := json.Unmarshal([]byte(trimmed), &msg); jerr != nil {
				c.mu.Lock()
				c.readErr = fmt.Errorf("non-JSON line: %.120s", trimmed)
				c.mu.Unlock()
			} else {
				typ, _ := msg["type"].(string)
				if typ == "response" {
					key := stressIDKey(msg["id"])
					c.mu.Lock()
					ch := c.pending[key]
					delete(c.pending, key)
					c.mu.Unlock()
					if ch != nil {
						ch <- msg
					}
				} else if typ == "event" {
					c.mu.Lock()
					c.eventCnt++
					c.mu.Unlock()
				}
			}
		}
		if err != nil {
			// Connection closure is expected on quit/disconnect; only protocol
			// parse errors (recorded above) are test failures.
			return
		}
	}
}

func (c *stressClient) nextID(tag string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	return fmt.Sprintf("%s-%s-%d", c.name, tag, c.next)
}

func (c *stressClient) send(req map[string]any) (string, chan map[string]any, error) {
	idAny, ok := req["id"]
	if ok == false {
		idAny = c.nextID("req")
	}
	payload := make(map[string]any, len(req)+2)
	for k, v := range req {
		payload[k] = v
	}
	payload["id"] = idAny
	payload["v"] = 1
	if _, has := payload["source"]; has == false {
		payload["source"] = "agent"
	}
	if _, has := payload["actor"]; has == false {
		payload["actor"] = "async-stress"
	}
	id := fmt.Sprint(idAny)
	key := stressIDKey(idAny)
	ch := make(chan map[string]any, 1)
	c.mu.Lock()
	c.pending[key] = ch
	c.mu.Unlock()
	data, err := json.Marshal(payload)
	if err != nil {
		c.forget(key)
		return id, nil, err
	}
	c.writeMu.Lock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	_, werr := c.conn.Write(append(data, '\n'))
	c.writeMu.Unlock()
	if werr != nil {
		c.forget(key)
		return id, nil, werr
	}
	return id, ch, nil
}

func (c *stressClient) forget(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

func (c *stressClient) await(id string, ch <-chan map[string]any, timeout time.Duration, what string) (map[string]any, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case msg := <-ch:
		return msg, nil
	case <-c.done:
		select {
		case msg := <-ch:
			return msg, nil
		default:
		}
		c.mu.Lock()
		rerr := c.readErr
		c.mu.Unlock()
		return nil, fmt.Errorf("client %s closed awaiting %s (%v)", c.name, what, rerr)
	case <-timer.C:
		c.forget(stressIDKey(id))
		return nil, fmt.Errorf("client %s timeout awaiting %s", c.name, what)
	}
}

func (c *stressClient) request(req map[string]any, timeout time.Duration) (map[string]any, error) {
	id, ch, err := c.send(req)
	if err != nil {
		return nil, err
	}
	return c.await(id, ch, timeout, fmt.Sprintf("response %s", id))
}

func (c *stressClient) hello(role, token string, extra map[string]any) error {
	req := map[string]any{
		"id": "hello", "op": "hello", "protocol": "trich-context",
		"protocol_version": 1, "role": role, "token": token,
	}
	for k, v := range extra {
		req[k] = v
	}
	res, err := c.request(req, 5*time.Second)
	if err != nil {
		return err
	}
	if res["ok"] != true {
		return fmt.Errorf("hello failed: %v", res)
	}
	return nil
}

func (c *stressClient) close() {
	c.closeOnce.Do(func() {
		_ = c.conn.Close()
	})
	<-c.done
}

func (c *stressClient) setForbidden(secrets []string) {
	c.mu.Lock()
	c.forbidden = append([]string(nil), secrets...)
	c.mu.Unlock()
}

func (c *stressClient) leaked() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.leak
}

func (c *stressClient) linesSeen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rawCount
}

func (c *stressClient) eventCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.eventCnt
}

func (c *stressClient) readError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readErr
}

type stressStderrCapture struct {
	old  *os.File
	r    *os.File
	w    *os.File
	done chan struct{}
	buf  bytes.Buffer
}

func startStressStderrCapture() (*stressStderrCapture, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c := &stressStderrCapture{
		old:  os.Stderr,
		r:    r,
		w:    w,
		done: make(chan struct{}),
	}
	os.Stderr = w
	go func() {
		_, _ = io.Copy(&c.buf, r)
		close(c.done)
	}()
	return c, nil
}

func (c *stressStderrCapture) finish() string {
	if c == nil || c.old == nil {
		return ""
	}
	os.Stderr = c.old
	c.old = nil
	_ = c.w.Close()
	<-c.done
	_ = c.r.Close()
	return c.buf.String()
}

type stressServer struct {
	info     socketReadyInfo
	done     chan int
	capture  *stressStderrCapture
	finished bool
	logs     string
}

func startStressServer(t *testing.T, opts SocketServiceOptions) *stressServer {
	t.Helper()
	cap, err := startStressStderrCapture()
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan socketReadyInfo, 1)
	done := make(chan int, 1)
	hook := &socketLifecycleHook{
		onReady: func(info socketReadyInfo) error {
			ready <- info
			return nil
		},
	}
	go func() {
		done <- runSocketService(opts, hook)
	}()
	select {
	case info := <-ready:
		s := &stressServer{info: info, done: done, capture: cap}
		t.Cleanup(func() { s.cleanup() })
		return s
	case code := <-done:
		logs := cap.finish()
		t.Fatalf("socket service exited before ready: code=%d logs=%s", code, logs)
	case <-time.After(5 * time.Second):
		logs := cap.finish()
		t.Fatalf("timed out waiting for socket service ready: logs=%s", logs)
	}
	return nil
}

func (s *stressServer) waitExit(t *testing.T, timeout time.Duration) int {
	t.Helper()
	select {
	case code := <-s.done:
		s.finished = true
		s.logs = s.capture.finish()
		return code
	case <-time.After(timeout):
		t.Fatalf("socket service did not exit within %v", timeout)
	}
	return -1
}

func (s *stressServer) cleanup() {
	if s.finished {
		return
	}
	// Best-effort shutdown if a test failed mid-flight so no server goroutine
	// or global stderr redirect escapes into later tests.
	if s.info.SocketPath != "" {
		if c, err := newStressClient(s.info.SocketPath, "cleanup"); err == nil {
			token := ""
			if data, rerr := os.ReadFile(s.info.TokenPath); rerr == nil {
				token = strings.TrimSpace(string(data))
			}
			_ = c.hello("command", token, nil)
			_, _ = c.request(map[string]any{"op": "quit"}, time.Second)
			c.close()
		}
	}
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
	s.finished = true
	s.logs = s.capture.finish()
}

func stressDial(t *testing.T, s *stressServer, name, role, token string, extra map[string]any) *stressClient {
	t.Helper()
	c, err := newStressClient(s.info.SocketPath, name)
	if err != nil {
		t.Fatalf("client %s dial failed: %v", name, err)
	}
	if token != "" {
		c.setForbidden(stressClientSecrets(token))
	}
	if err := c.hello(role, token, extra); err != nil {
		c.close()
		t.Fatalf("client %s hello failed: %v", name, err)
	}
	return c
}

func stressWaitShellDone(t *testing.T, c *stressClient, viewID string, timeout time.Duration) map[string]any {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		res, err := c.request(map[string]any{"op": "view"}, 3*time.Second)
		if err != nil {
			t.Fatalf("view while waiting shell %s: %v", viewID, err)
		}
		if res["ok"] != true {
			t.Fatalf("view failed while waiting shell %s: %v", viewID, res)
		}
		view, _ := res["view"].(map[string]any)
		views, _ := view["views"].([]any)
		for _, item := range views {
			m, _ := item.(map[string]any)
			if m == nil || m["id"] != viewID {
				continue
			}
			out, _ := m["output"].(map[string]any)
			if out != nil && out["running"] == false {
				return m
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for shell view %s", viewID)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func stressAttentionList(t *testing.T, c *stressClient) (map[string]any, float64) {
	t.Helper()
	res, err := c.request(map[string]any{"op": "attention", "action": "list"}, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res["ok"] != true || res["action"] != "list" {
		t.Fatalf("attention list failed: %v", res)
	}
	total, _ := res["total"].(float64)
	return res, total
}

func stressMakeRuntime(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func stressStartService(t *testing.T, work, runtimeDir, restorePath, fixture string) *stressServer {
	t.Helper()
	zero := 0
	workArg := work
	opts := SocketServiceOptions{
		WorkArg:            &workArg,
		ContextID:          "ctx-async-stress",
		Role:               "command",
		QueueBound:         4,
		RuntimeDirArg:      runtimeDir,
		ResponseQueue:      32,
		OCOpts:             OpenCodeAdapterOptions{FixturePath: fixture, workRoot: work},
		RestorePath:        restorePath,
		ReattachDelayMs:    15,
		ReattachTimeoutMs:  1500,
		DirWatchIntervalMs: &zero,
	}
	return startStressServer(t, opts)
}

func TestAsyncStressSocketConcurrentLifecycleCycles(t *testing.T) {
	pidDir := stressSetupMan(t)
	work := stressSearchWorkspace(t)
	t.Setenv("TRICH_STRESS_SECRET", "ENV_STRESS_SECRET_VALUE")
	t.Setenv("MY_SECRET", "ENV_STRESS_SECRET_TWO")
	fixture, err := filepath.Abs(filepath.Join("fixtures", "opencode-session.events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	restorePath := filepath.Join(root, "restore.json")
	initialGoroutines := runtime.NumGoroutine()
	runtime.GC()
	stressReadMemStatus(t)

	type cycleMetric struct {
		goroutines int
		threads    int
		rssKiB     int64
	}
	metrics := make([]cycleMetric, 0, 3)
	allLogs := strings.Builder{}

	for cycle := 0; cycle < 3; cycle++ {
		cycleStart := time.Now()
		runtimeDir := stressMakeRuntime(t, root, fmt.Sprintf("runtime-%d", cycle))
		srv := stressStartService(t, work, runtimeDir, restorePath, fixture)
		tokenData, err := os.ReadFile(srv.info.TokenPath)
		if err != nil {
			t.Fatal(err)
		}
		token := strings.TrimSpace(string(tokenData))
		if len(token) < 32 {
			t.Fatalf("token unexpectedly short: %d", len(token))
		}

		cmd := stressDial(t, srv, "cmd", "command", token, nil)
		edit := stressDial(t, srv, "edit", "edit", token, nil)
		ro := stressDial(t, srv, "ro", "read-only", token, nil)
		win := stressDial(t, srv, "win", "edit", token,
			map[string]any{"capabilities": []string{"view-window-v1", "view-only-events"}, "view_schema": 2})

		if res, err := cmd.request(map[string]any{"op": "subscribe", "since_seq": 0}, 3*time.Second); err != nil || res["ok"] != true {
			t.Fatalf("command subscribe failed: %v %v", res, err)
		}
		if res, err := win.request(map[string]any{"op": "subscribe", "since_seq": 0}, 3*time.Second); err != nil || res["ok"] != true {
			t.Fatalf("windowed subscribe failed: %v %v", res, err)
		}

		// Restored cycles wait for asynchronous fixture reattach to settle.
		if cycle > 0 {
			deadline := time.Now().Add(4 * time.Second)
			for {
				res, err := cmd.request(map[string]any{"op": "lifecycle", "action": "status"}, 3*time.Second)
				if err != nil {
					t.Fatalf("lifecycle status failed: %v", err)
				}
				pending, has := res["reattach_pending"]
				done := has == false
				if arr, ok := pending.([]any); ok && len(arr) == 0 {
					done = true
				}
				if done {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("restored reattach still pending after delay: %v", res)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}

		// Capture baseline state/restore after initial fixture/reattach settles.
		v0, err := cmd.request(map[string]any{"op": "view"}, 3*time.Second)
		if err != nil || v0["ok"] != true {
			t.Fatalf("baseline view failed: %v %v", v0, err)
		}
		baseSeq := v0["seq"]
		baseView, _ := json.Marshal(v0["view"])
		if res, err := cmd.request(map[string]any{"op": "restore-save"}, 3*time.Second); err != nil || res["ok"] != true {
			t.Fatalf("baseline restore-save failed: %v %v", res, err)
		}
		baseRestore, err := os.ReadFile(restorePath)
		if err != nil {
			t.Fatal(err)
		}
		if cycle > 0 && strings.Contains(string(baseRestore), "ses_main") == false {
			t.Fatalf("restored cycle missing external session refs in restore file")
		}

		// Phase A: concurrent read-only ops across clients; none may mutate
		// seq, view, restore, or kill the service.
		var wg sync.WaitGroup
		errCh := make(chan error, 16)
		run := func(fn func() error) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := fn(); err != nil {
					errCh <- err
				}
			}()
		}

		run(func() error {
			for i := 0; i < 2; i++ {
				res, err := cmd.request(map[string]any{"op": "man", "page": "body"}, 5*time.Second)
				if err != nil {
					return err
				}
				if res["ok"] != true || res["status"] != manStatusOK ||
					strings.Contains(fmt.Sprint(res["text"]), "BODY_MARKER_XYZ") == false {
					return fmt.Errorf("man body mismatch: %v", res)
				}
				if fmt.Sprint(res["seq"]) != fmt.Sprint(baseSeq) {
					return fmt.Errorf("man read bumped seq: %v vs %v", res["seq"], baseSeq)
				}
			}
			return nil
		})
		run(func() error {
			for i := 0; i < 2; i++ {
				res, err := edit.request(map[string]any{"op": "workspace-search", "query": "needle"}, 5*time.Second)
				if err != nil {
					return err
				}
				if res["ok"] != true {
					return fmt.Errorf("search failed: %v", res)
				}
				if fmt.Sprint(res["seq"]) != fmt.Sprint(baseSeq) {
					return fmt.Errorf("search bumped seq: %v vs %v", res["seq"], baseSeq)
				}
				ares, total := stressAttentionList(t, edit)
				if total <= 0 {
					return fmt.Errorf("expected fixture attention items, got %v", ares)
				}
				if fmt.Sprint(ares["seq"]) != fmt.Sprint(baseSeq) {
					return fmt.Errorf("attention list bumped seq: %v vs %v", ares["seq"], baseSeq)
				}
			}
			return nil
		})
		run(func() error {
			for i := 0; i < 2; i++ {
				res, err := ro.request(map[string]any{"op": "view"}, 5*time.Second)
				if err != nil {
					return err
				}
				if res["ok"] != true {
					return fmt.Errorf("view failed: %v", res)
				}
				if fmt.Sprint(res["seq"]) != fmt.Sprint(baseSeq) {
					return fmt.Errorf("view bumped seq: %v vs %v", res["seq"], baseSeq)
				}
				mres, err := ro.request(map[string]any{"op": "man", "page": "body"}, 5*time.Second)
				if err != nil {
					return err
				}
				if mres["ok"] != true {
					return fmt.Errorf("read-only man failed: %v", mres)
				}
			}
			return nil
		})
		run(func() error {
			// Invalid inputs containing marked secrets must be rejected without
			// echoing them in errors.
			res, err := edit.request(map[string]any{
				"op": "workspace-search", "query": "QUERY_STRESS_SECRET_TOKEN[", "regex": true,
			}, 5*time.Second)
			if err != nil {
				return err
			}
			if res["ok"] != false || res["code"] != "invalid_request" {
				return fmt.Errorf("invalid regex response mismatch: %v", res)
			}
			raw, _ := json.Marshal(res)
			if strings.Contains(string(raw), "QUERY_STRESS_SECRET_TOKEN") {
				return fmt.Errorf("search error leaked query: %s", raw)
			}
			res, err = edit.request(map[string]any{
				"op": "man", "page": "MAN_STRESS_SECRET",
			}, 5*time.Second)
			if err != nil {
				return err
			}
			if res["ok"] != false || res["code"] != "invalid_request" {
				return fmt.Errorf("invalid man response mismatch: %v", res)
			}
			raw, _ = json.Marshal(res)
			if strings.Contains(string(raw), "MAN_STRESS_SECRET") {
				return fmt.Errorf("man error leaked page: %s", raw)
			}
			res, err = edit.request(map[string]any{
				"op": "shell-run", "surface": "shell",
				"command": "echo SHELL_CMD_SECRET_TOKEN", "cwd": "bad\x00cwd",
			}, 5*time.Second)
			if err != nil {
				return err
			}
			if res["ok"] != false || res["code"] != "invalid_request" {
				return fmt.Errorf("invalid shell response mismatch: %v", res)
			}
			raw, _ = json.Marshal(res)
			if strings.Contains(string(raw), "SHELL_CMD_SECRET_TOKEN") {
				return fmt.Errorf("shell error leaked command: %s", raw)
			}
			return nil
		})
		wg.Wait()
		close(errCh)
		for e := range errCh {
			t.Fatalf("cycle %d read-only phase: %v", cycle, e)
		}

		// Disconnect mid-op: start man and search then drop the socket; children
		// must be cancelled and the context must survive with unchanged state.
		disc := stressDial(t, srv, "disc", "edit", token, nil)
		beforeDiscPids := stressPidSnapshot(pidDir, "man-")
		if _, _, err := disc.send(map[string]any{
			"id": "disc-man", "op": "man", "page": "slow", "timeout_ms": 5000,
		}); err != nil {
			t.Fatalf("send disc man: %v", err)
		}
		if _, _, err := disc.send(map[string]any{
			"id": "disc-search", "op": "workspace-search", "query": "no match on this line",
		}); err != nil {
			t.Fatalf("send disc search: %v", err)
		}
		discPids := stressWaitNewPids(t, pidDir, "man-", beforeDiscPids, 2*time.Second)
		disc.close()
		stressWaitPidsDead(t, discPids, 2*time.Second)
		afterDisc, err := cmd.request(map[string]any{"op": "view"}, 3*time.Second)
		if err != nil || afterDisc["ok"] != true {
			t.Fatalf("service did not survive disconnect: %v %v", afterDisc, err)
		}
		if fmt.Sprint(afterDisc["seq"]) != fmt.Sprint(baseSeq) {
			t.Fatalf("read-only disconnect phase changed seq: %v vs %v", afterDisc["seq"], baseSeq)
		}

		// Verify read-only phase preserved view and restore bytes exactly.
		vAfter, err := cmd.request(map[string]any{"op": "view"}, 3*time.Second)
		if err != nil || vAfter["ok"] != true {
			t.Fatalf("view after read-only failed: %v %v", vAfter, err)
		}
		afterView, _ := json.Marshal(vAfter["view"])
		if bytes.Equal(baseView, afterView) == false {
			t.Fatalf("read-only ops mutated view")
		}
		if res, err := cmd.request(map[string]any{"op": "restore-save"}, 3*time.Second); err != nil || res["ok"] != true {
			t.Fatalf("post-ro restore-save failed: %v %v", res, err)
		}
		afterRestore, err := os.ReadFile(restorePath)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(baseRestore, afterRestore) == false {
			t.Fatalf("read-only ops mutated restore file")
		}

		// Phase B: mixed rapid open/edit/search/shell/man loops across clients.
		errCh = make(chan error, 16)
		run(func() error {
			for i := 0; i < 2; i++ {
				for _, req := range []map[string]any{
					{"op": "open-file", "path": "notes.txt", "base": "workspace"},
					{"op": "apply", "event": []any{"type", "x"}},
					{"op": "apply", "event": []any{"command", "set-point", "0"}},
					{"op": "open-file", "path": "sub/a.txt", "base": "workspace"},
					{"op": "workspace-search", "query": "needle"},
					{"op": "man", "page": "body"},
				} {
					res, err := edit.request(req, 5*time.Second)
					if err != nil {
						return err
					}
					if res["ok"] != true {
						return fmt.Errorf("mixed edit op %v failed: %v", req["op"], res)
					}
				}
				sres, err := edit.request(map[string]any{
					"op": "shell-run", "surface": "shell", "command": "printf hi",
					"timeout_ms": 1000,
				}, 5*time.Second)
				if err != nil {
					return err
				}
				if sres["ok"] != true {
					return fmt.Errorf("shell-run failed: %v", sres)
				}
				viewID, _ := sres["view_id"].(string)
				out := stressWaitShellDone(t, edit, viewID, 5*time.Second)
				if out == nil {
					return fmt.Errorf("shell view missing")
				}
			}
			return nil
		})
		run(func() error {
			for i := 0; i < 2; i++ {
				res, err := cmd.request(map[string]any{
					"op": "workspace-search", "query": "QUERY_STRESS_SECRET_TOKEN",
				}, 5*time.Second)
				if err != nil {
					return err
				}
				if res["ok"] != true {
					return fmt.Errorf("secret query search failed: %v", res)
				}
				raw, _ := json.Marshal(res)
				if strings.Contains(string(raw), "QUERY_STRESS_SECRET_TOKEN") {
					return fmt.Errorf("search response leaked query")
				}
				res, err = cmd.request(map[string]any{"op": "man", "page": "body"}, 5*time.Second)
				if err != nil || res["ok"] != true {
					return fmt.Errorf("mixed man failed: %v %v", res, err)
				}
				res, err = cmd.request(map[string]any{"op": "view"}, 5*time.Second)
				if err != nil || res["ok"] != true {
					return fmt.Errorf("mixed view failed: %v %v", res, err)
				}
			}
			return nil
		})
		run(func() error {
			for i := 0; i < 2; i++ {
				res, err := ro.request(map[string]any{"op": "man", "page": "body"}, 5*time.Second)
				if err != nil || res["ok"] != true {
					return fmt.Errorf("mixed ro man failed: %v %v", res, err)
				}
				res, err = ro.request(map[string]any{"op": "view"}, 5*time.Second)
				if err != nil || res["ok"] != true {
					return fmt.Errorf("mixed ro view failed: %v %v", res, err)
				}
			}
			return nil
		})
		wg.Wait()
		close(errCh)
		for e := range errCh {
			t.Fatalf("cycle %d mixed phase: %v", cycle, e)
		}
		if cmd.eventCount() == 0 || win.eventCount() == 0 {
			t.Fatalf("subscribers received no update events: cmd=%d win=%d", cmd.eventCount(), win.eventCount())
		}

		// Attention navigation cycles while fixture/replay attention exists.
		_, total := stressAttentionList(t, edit)
		if total <= 0 {
			t.Fatalf("attention disappeared before navigation")
		}
		for i := 0; i < 2; i++ {
			for _, action := range []string{"next", "prev", "focus"} {
				res, err := edit.request(map[string]any{"op": "attention", "action": action}, 5*time.Second)
				if err != nil {
					t.Fatalf("attention %s failed: %v", action, err)
				}
				if res["ok"] != true {
					t.Fatalf("attention %s response: %v", action, res)
				}
			}
		}
		// Return focus to an editable view for clean follow-up operations.
		if res, err := edit.request(map[string]any{"op": "open-file", "path": "notes.txt", "base": "workspace"}, 5*time.Second); err != nil || res["ok"] != true {
			t.Fatalf("refocus editable failed: %v %v", res, err)
		}

		// Explicit concurrency bound + prompt rejection + cancel of all four.
		beforeBound := stressPidSnapshot(pidDir, "shellbound-")
		boundViews := make([]string, 0, shellMaxRunning)
		boundStart := time.Now()
		for i := 0; i < shellMaxRunning; i++ {
			res, err := edit.request(map[string]any{
				"op": "shell-run", "surface": "shell",
				"command":    stressSlowShellCommand("shellbound", fmt.Sprintf("bound-output-%d", i)),
				"timeout_ms": 5000,
			}, 3*time.Second)
			if err != nil || res["ok"] != true {
				t.Fatalf("bound shell run %d failed: %v %v", i, res, err)
			}
			viewID, _ := res["view_id"].(string)
			boundViews = append(boundViews, viewID)
		}
		overStart := time.Now()
		over, err := edit.request(map[string]any{
			"op": "shell-run", "surface": "shell", "command": "echo no",
		}, 3*time.Second)
		if err != nil {
			t.Fatalf("over-bound shell request: %v", err)
		}
		if over["ok"] != false || over["code"] != "event_failed" {
			t.Fatalf("over-bound shell not rejected: %v", over)
		}
		if time.Since(overStart) > 500*time.Millisecond {
			t.Fatalf("over-bound rejection was slow: %v", time.Since(overStart))
		}
		if time.Since(boundStart) > 2*time.Second {
			t.Fatalf("starting bounded shell jobs was slow: %v", time.Since(boundStart))
		}
		boundFiles := stressWaitNewPidFiles(t, pidDir, "shellbound-", beforeBound, shellMaxRunning, 2*time.Second)
		boundPids := []int{}
		for _, pair := range boundFiles {
			boundPids = append(boundPids, pair...)
		}
		for _, viewID := range boundViews {
			ir, err := edit.request(map[string]any{"op": "shell-interrupt", "view": viewID}, 3*time.Second)
			if err != nil || ir["ok"] != true {
				t.Fatalf("bound shell interrupt failed: %v %v", ir, err)
			}
			out := stressWaitShellDone(t, edit, viewID, 5*time.Second)
			outMeta, _ := out["output"].(map[string]any)
			if outMeta == nil || outMeta["status"] != shellStatusInterrupted {
				t.Fatalf("bound shell status mismatch: %v", outMeta)
			}
		}
		stressWaitPidsDead(t, boundPids, 2*time.Second)

		// Repeated cancel/timeout cycles over the real socket transport.
		for sub := 0; sub < 1; sub++ {
			beforeMan := stressPidSnapshot(pidDir, "man-")
			manID := cmd.nextID("man")
			_, manCh, err := cmd.send(map[string]any{
				"id": manID, "op": "man", "page": "slow", "timeout_ms": 5000,
			})
			if err != nil {
				t.Fatalf("send man cancel: %v", err)
			}
			manPids := stressWaitNewPids(t, pidDir, "man-", beforeMan, 2*time.Second)
			cr, err := cmd.request(map[string]any{
				"op": "man-cancel", "request_id": manID,
			}, 3*time.Second)
			if err != nil || cr["ok"] != true || cr["cancelled"] != true {
				t.Fatalf("man-cancel failed: %v %v", cr, err)
			}
			mresp, err := cmd.await(manID, manCh, 3*time.Second, "cancelled man")
			if err != nil || mresp["cancelled"] != true || mresp["status"] != manStatusCancelled {
				t.Fatalf("cancelled man response: %v %v", mresp, err)
			}
			stressWaitPidsDead(t, manPids, 2*time.Second)

			beforeMan = stressPidSnapshot(pidDir, "man-")
			manTmoID := cmd.nextID("mantmo")
			_, manTmoCh, err := cmd.send(map[string]any{
				"id": manTmoID, "op": "man", "page": "slow", "timeout_ms": 600,
			})
			if err != nil {
				t.Fatalf("send man timeout: %v", err)
			}
			manPids = stressWaitNewPids(t, pidDir, "man-", beforeMan, 2*time.Second)
			mresp, err = cmd.await(manTmoID, manTmoCh, 3*time.Second, "timed out man")
			if err != nil || mresp["timed_out"] != true || mresp["status"] != manStatusTimedOut {
				t.Fatalf("timed out man response: %v %v", mresp, err)
			}
			stressWaitPidsDead(t, manPids, 2*time.Second)

			wsID := cmd.nextID("ws")
			_, wsCh, err := cmd.send(map[string]any{
				"id": wsID, "op": "workspace-search", "query": "no match on this line",
			})
			if err != nil {
				t.Fatalf("send search cancel: %v", err)
			}
			cr, err = cmd.request(map[string]any{
				"op": "workspace-search-cancel", "request_id": wsID,
			}, 3*time.Second)
			if err != nil || cr["ok"] != true || cr["cancelled"] != true {
				t.Fatalf("workspace-search-cancel failed: %v %v", cr, err)
			}
			wresp, err := cmd.await(wsID, wsCh, 3*time.Second, "cancelled search")
			if err != nil || wresp["cancelled"] != true || wresp["status"] != "cancelled" {
				t.Fatalf("cancelled search response: %v %v", wresp, err)
			}

			wsTmoID := cmd.nextID("wstmo")
			_, wsTmoCh, err := cmd.send(map[string]any{
				"id": wsTmoID, "op": "workspace-search",
				"query": "no match on this line", "timeout_ms": 1,
			})
			if err != nil {
				t.Fatalf("send search timeout: %v", err)
			}
			wresp, err = cmd.await(wsTmoID, wsTmoCh, 3*time.Second, "timed out search")
			if err != nil || wresp["timed_out"] != true || wresp["status"] != "timed_out" {
				t.Fatalf("timed out search response: %v %v", wresp, err)
			}

			beforeShell := stressPidSnapshot(pidDir, "shell-")
			sres, err := edit.request(map[string]any{
				"op": "shell-run", "surface": "shell",
				"command":    stressSlowShellCommand("shell", "SHELL_OUTPUT_STRESS_SECRET"),
				"timeout_ms": 600,
			}, 3*time.Second)
			if err != nil || sres["ok"] != true {
				t.Fatalf("shell timeout run failed: %v %v", sres, err)
			}
			viewID, _ := sres["view_id"].(string)
			shellPids := stressWaitNewPids(t, pidDir, "shell-", beforeShell, 2*time.Second)
			out := stressWaitShellDone(t, edit, viewID, 5*time.Second)
			outMeta, _ := out["output"].(map[string]any)
			if outMeta == nil || outMeta["status"] != shellStatusTimedOut {
				t.Fatalf("shell timeout status mismatch: %v", outMeta)
			}
			stressWaitPidsDead(t, shellPids, 2*time.Second)
		}

		// Persist restore and check secret non-leakage, then quit with jobs
		// running to exercise shutdown cleanup.
		if res, err := cmd.request(map[string]any{"op": "restore-save"}, 3*time.Second); err != nil || res["ok"] != true {
			t.Fatalf("cycle restore-save failed: %v %v", res, err)
		}
		savedRestore, err := os.ReadFile(restorePath)
		if err != nil {
			t.Fatal(err)
		}
		secretsForRestore := []string{
			token, "QUERY_STRESS_SECRET_TOKEN", "MAN_STRESS_SECRET",
			"SHELL_CMD_SECRET_TOKEN", "SHELL_OUTPUT_STRESS_SECRET",
			"BODY_MARKER_XYZ", "sleep 120.789",
			"ENV_STRESS_SECRET_VALUE", "ENV_STRESS_SECRET_TWO",
		}
		stressAssertNoSecrets(t, fmt.Sprintf("cycle %d restore", cycle), string(savedRestore), secretsForRestore)

		beforeQuitShell := stressPidSnapshot(pidDir, "shellquit-")
		quitShell, err := edit.request(map[string]any{
			"op": "shell-run", "surface": "shell",
			"command":    stressSlowShellCommand("shellquit", "quit-output"),
			"timeout_ms": 5000,
		}, 3*time.Second)
		if err != nil || quitShell["ok"] != true {
			t.Fatalf("quit shell run failed: %v %v", quitShell, err)
		}
		quitShellPids := stressWaitNewPids(t, pidDir, "shellquit-", beforeQuitShell, 2*time.Second)
		beforeQuitMan := stressPidSnapshot(pidDir, "man-")
		quitManID := cmd.nextID("quitman")
		if _, _, err := cmd.send(map[string]any{
			"id": quitManID, "op": "man", "page": "slow", "timeout_ms": 5000,
		}); err != nil {
			t.Fatalf("send quit man: %v", err)
		}
		quitManPids := stressWaitNewPids(t, pidDir, "man-", beforeQuitMan, 2*time.Second)
		if _, _, err := cmd.send(map[string]any{
			"id": cmd.nextID("quits"), "op": "workspace-search", "query": "no match on this line",
		}); err != nil {
			t.Fatalf("send quit search: %v", err)
		}
		qres, err := cmd.request(map[string]any{"op": "quit"}, 3*time.Second)
		if err != nil || qres["ok"] != true || qres["quitting"] != true {
			t.Fatalf("quit response failed: %v %v", qres, err)
		}
		exitStart := time.Now()
		if code := srv.waitExit(t, 4*time.Second); code != 0 {
			t.Fatalf("socket service exit code=%d", code)
		}
		if time.Since(exitStart) > 3*time.Second {
			t.Fatalf("shutdown with jobs took %v", time.Since(exitStart))
		}
		stressWaitPidsDead(t, append(quitShellPids, quitManPids...), 2*time.Second)
		if _, err := os.Stat(srv.info.SocketPath); err == nil {
			t.Fatalf("socket not cleaned up after quit")
		}

		// Disconnected/closed clients join their reader goroutines and surface
		// no protocol parse errors.
		for _, c := range []*stressClient{cmd, edit, ro, win} {
			if leak := c.leaked(); leak != "" {
				t.Fatalf("cycle %d client %s leaked: %s", cycle, c.name, leak)
			}
			if c.linesSeen() == 0 {
				t.Fatalf("cycle %d client %s saw no lines", cycle, c.name)
			}
			c.close()
			if rerr := c.readError(); rerr != nil {
				t.Fatalf("client %s read error: %v", c.name, rerr)
			}
		}
		allLogs.WriteString(srv.logs)
		stressAssertNoSecrets(t, fmt.Sprintf("cycle %d logs", cycle), srv.logs, secretsForRestore)
		if strings.Contains(srv.logs, "token_file=") == false {
			t.Fatalf("service info log missing token_file path")
		}

		runtime.GC()
		debug.FreeOSMemory()
		g := stressWaitGoroutines(t, initialGoroutines+16, 3*time.Second)
		rss, threads := stressReadMemStatus(t)
		metrics = append(metrics, cycleMetric{goroutines: g, threads: threads, rssKiB: rss})
		t.Logf("async stress cycle %d took %v: goroutines=%d threads=%d rss=%d KiB",
			cycle, time.Since(cycleStart), g, threads, rss)
	}

	stressAssertNoSecrets(t, "all service logs", allLogs.String(), []string{
		"QUERY_STRESS_SECRET_TOKEN", "MAN_STRESS_SECRET", "SHELL_CMD_SECRET_TOKEN",
		"SHELL_OUTPUT_STRESS_SECRET", "ENV_STRESS_SECRET_VALUE", "ENV_STRESS_SECRET_TWO",
	})
	if len(metrics) > 1 {
		warm := metrics[0]
		for i := 1; i < len(metrics); i++ {
			m := metrics[i]
			if m.goroutines > initialGoroutines+16 {
				t.Fatalf("goroutines grew in cycle %d: %d vs initial %d", i, m.goroutines, initialGoroutines)
			}
			if m.goroutines > warm.goroutines+8 {
				t.Fatalf("goroutines grew from cycle 0 %d to cycle %d %d", warm.goroutines, i, m.goroutines)
			}
			if m.threads > warm.threads+16 {
				t.Fatalf("threads grew from cycle 0 %d to cycle %d %d", warm.threads, i, m.threads)
			}
			if m.rssKiB > warm.rssKiB+64*1024 {
				t.Fatalf("RSS grew from cycle 0 %d KiB to cycle %d %d KiB", warm.rssKiB, i, m.rssKiB)
			}
		}
	}
}

func TestAsyncStressOpencodeHTTPReconnectAndAttention(t *testing.T) {
	work := stressSearchWorkspace(t)
	var connections int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[]}`)
		case "/api/event":
			n := atomic.AddInt32(&connections, 1)
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			events := []string{
				`{"type":"session.created","data":{"sessionID":"ses_stress","title":"Stress","agent":"build"}}`,
			}
			if n == 1 {
				events = append(events,
					`{"type":"permission.asked","data":{"id":"perm_stress","sessionID":"ses_stress","action":"edit","resources":["notes.txt"]}}`)
			}
			for _, ev := range events {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", ev)
				if fl != nil {
					fl.Flush()
				}
			}
			// Close the SSE response to force the adapter to reconnect.
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()

	root := t.TempDir()
	runtimeDir := stressMakeRuntime(t, root, "runtime")
	zero := 0
	workArg := work
	opts := SocketServiceOptions{
		WorkArg:            &workArg,
		ContextID:          "ctx-opencode-stress",
		Role:               "command",
		QueueBound:         4,
		RuntimeDirArg:      runtimeDir,
		ResponseQueue:      32,
		OCOpts:             OpenCodeAdapterOptions{URL: server.URL, workRoot: work},
		DirWatchIntervalMs: &zero,
	}
	initialG := runtime.NumGoroutine()
	srv := startStressServer(t, opts)
	tokenData, err := os.ReadFile(srv.info.TokenPath)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(string(tokenData))
	client := stressDial(t, srv, "http", "command", token, nil)
	defer client.close()

	deadline := time.Now().Add(5 * time.Second)
	for atomic.LoadInt32(&connections) < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("adapter did not reconnect: connections=%d", atomic.LoadInt32(&connections))
		}
		time.Sleep(20 * time.Millisecond)
	}
	attDeadline := time.Now().Add(3 * time.Second)
	var total float64
	for {
		_, total = stressAttentionList(t, client)
		if total > 0 {
			break
		}
		if time.Now().After(attDeadline) {
			t.Fatalf("attention item from live SSE missing")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for i := 0; i < 3; i++ {
		res, err := client.request(map[string]any{"op": "attention", "action": "list"}, 3*time.Second)
		if err != nil || res["ok"] != true {
			t.Fatalf("attention list during reconnect failed: %v %v", res, err)
		}
		if res, err := client.request(map[string]any{"op": "view"}, 3*time.Second); err != nil || res["ok"] != true {
			t.Fatalf("view during reconnect failed: %v %v", res, err)
		}
	}
	qres, err := client.request(map[string]any{"op": "quit"}, 3*time.Second)
	if err != nil || qres["ok"] != true {
		t.Fatalf("quit failed: %v %v", qres, err)
	}
	if code := srv.waitExit(t, 4*time.Second); code != 0 {
		t.Fatalf("http stress service exit code=%d", code)
	}
	client.close()
	server.Close()
	server.CloseClientConnections()
	if err := client.readError(); err != nil {
		t.Fatalf("http stress client read error: %v", err)
	}
	g := stressWaitGoroutines(t, initialG+16, 3*time.Second)
	if g > initialG+16 {
		t.Fatalf("goroutine leak after HTTP reconnect stress: %d vs initial %d", g, initialG)
	}
}

func TestSocketFlushHonorsTimeout(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	ioSock := newSocketIO(server, 2)
	if err := ioSock.writeResponse([]byte("{\"ok\":true}\n")); err != nil {
		t.Fatalf("writeResponse: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		ioSock.mu.Lock()
		busy := ioSock.busy || len(ioSock.pending) == 0
		ioSock.mu.Unlock()
		if busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("writer did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	start := time.Now()
	ioSock.flush(80 * time.Millisecond)
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("flush(80ms) blocked for %v (did not honor timeout)", elapsed)
	}
	ioSock.closeNow()
	select {
	case <-ioSock.done:
	case <-time.After(2 * time.Second):
		t.Fatal("socket writer did not exit after close")
	}
}
