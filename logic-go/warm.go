package logic

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Build/version key for the warm standby pool. The wrapper/Makefile injects it
// with -ldflags "-X trich.BuildKey=..."; an unkeyed/dev build keeps "dev" and
// bypasses the warm pool entirely (D8).
var BuildKey = "dev"

const (
	WarmProtocolVersion = 1
	DefaultWarmPoolSize = 2
	MaxWarmPoolSize     = 8
	standbyTimeout      = 1500 * time.Millisecond
)

func warmKeyUsable(key string) bool {
	return key != "" && key != "dev" && key != "dev-unkeyed"
}

// stageMark appends a monotonic-ish startup timeline point when the parent
// sets TRICH_STAGE_FILE (used by warm-check's breakdown measurement). It is a
// no-op in normal service operation.
func StageMark(name string) {
	path := os.Getenv("TRICH_STAGE_FILE")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(f, "%s %d\n", name, time.Now().UnixNano())
	_ = f.Close()
}

func defaultPoolDir() string {
	base := "/tmp/opencode"
	if fi, err := os.Stat(base); err != nil || !fi.IsDir() {
		base = os.TempDir()
	}
	return filepath.Join(base, fmt.Sprintf("trich-warm-%d", os.Geteuid()))
}

func preparePoolDir(arg string) (string, error) {
	if arg == "" {
		arg = defaultPoolDir()
	}
	dir := filepath.Clean(arg)
	if fi, err := os.Lstat(dir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return "", fmt.Errorf("pool dir is not a directory: %s", dir)
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
	} else {
		return "", err
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("pool dir is not a directory: %s", dir)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if int(st.Uid) != os.Geteuid() {
			return "", fmt.Errorf("pool dir is not owned by current user: %s", dir)
		}
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return "", err
	}
	return dir, nil
}

func acquirePoolLockWait(dir string, timeout time.Duration) (*os.File, error) {
	path := filepath.Join(dir, "pool.lock")
	deadline := time.Now().Add(timeout)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		_ = f.Close()
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("warm pool is already running (lock busy)")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func probePoolSocket(socketPath string) (key string, alive bool) {
	conn, err := net.DialTimeout("unix", socketPath, 150*time.Millisecond)
	if err != nil {
		return "", false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	if _, err := conn.Write(jsonLineBytes(map[string]any{"op": "status"})); err != nil {
		return "", true
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", true
	}
	var resp struct {
		OK       bool   `json:"ok"`
		BuildKey string `json:"build_key"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &resp) != nil {
		return "", true
	}
	if !resp.OK {
		return "", true
	}
	return resp.BuildKey, true
}

func requestPoolShutdown(socketPath string) error {
	conn, err := net.DialTimeout("unix", socketPath, 300*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := conn.Write(jsonLineBytes(map[string]any{"op": "shutdown", "reason": "version_mismatch"})); err != nil {
		return err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return err
	}
	var resp struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &resp) != nil || !resp.OK {
		return fmt.Errorf("stale pool did not acknowledge shutdown")
	}
	return nil
}

func waitPathGone(path string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func writePoolMeta(path string, p *warmPool) (uint64, uint64, error) {
	meta := map[string]any{
		"protocol":   WarmProtocolVersion,
		"build_key":  p.key,
		"pid":        os.Getpid(),
		"pool_dir":   p.dir,
		"socket":     p.socket,
		"pool_size":  p.size,
		"started_at": time.Now().UTC().Format(time.RFC3339Nano),
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return 0, 0, err
	}
	data = append(data, '\n')
	tmp := path + ".tmp." + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return 0, 0, err
	}
	if err := os.Chmod(tmp, 0600); err != nil {
		_ = os.Remove(tmp)
		return 0, 0, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return 0, 0, err
	}
	dev, ino, _ := statDevIno(path)
	return dev, ino, nil
}

func minimalStandbyEnv() []string {
	env := make([]string, 0, 6)
	if v, ok := os.LookupEnv("PATH"); ok {
		env = append(env, "PATH="+v)
	}
	for _, k := range []string{"HOME", "TMPDIR", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

type standbyProc struct {
	cmd       *exec.Cmd
	pid       int
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	reader    *bufio.Reader
	done      chan struct{}
	waitErr   error
	handedOff bool
}

func (p *warmPool) spawnStandby() (*standbyProc, error) {
	cmd := exec.Command(p.exe, "--standby", "--expect-build-key", p.key)
	cmd.Env = minimalStandbyEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Standby stderr is /dev/null (exec nil): an activated context must never
	// hold the pool's stderr pipe open (nor inherit pool logging handles).
	cmd.Stderr = nil
	// Use explicit pipes instead of StdinPipe/StdoutPipe: cmd.Wait closes the
	// descriptors returned by those helpers as soon as the child exits, which
	// races with reading the final activation result from a standby that exits
	// after reporting a restore/activation failure. Explicit pipes are owned
	// by standbyProc and only closed by terminateStandby/handoff.
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, err
	}
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}
	_ = stdinR.Close()
	_ = stdoutW.Close()
	stdin := stdinW
	stdout := stdoutR
	reader := bufio.NewReader(stdout)
	killEarly := func() {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	line, err := readLineTimeout(reader, standbyTimeout)
	if err != nil {
		killEarly()
		return nil, fmt.Errorf("standby handshake: %s", StrerrorLike(err))
	}
	var hs struct {
		Type     string `json:"type"`
		Ready    bool   `json:"ready"`
		BuildKey string `json:"build_key"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &hs); err != nil {
		killEarly()
		return nil, fmt.Errorf("standby handshake invalid: %s", StrerrorLike(err))
	}
	if hs.Type != "standby" || !hs.Ready || hs.BuildKey != p.key {
		killEarly()
		got := hs.BuildKey
		if got == "" {
			got = "unknown"
		}
		return nil, fmt.Errorf("standby version mismatch: want %s got %s", p.key, got)
	}
	s := &standbyProc{
		cmd:    cmd,
		pid:    cmd.Process.Pid,
		stdin:  stdin,
		stdout: stdout,
		reader: reader,
		done:   make(chan struct{}),
	}
	go func() {
		s.waitErr = cmd.Wait()
		close(s.done)
	}()
	return s, nil
}

func readLineTimeout(r *bufio.Reader, timeout time.Duration) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := r.ReadString('\n')
		ch <- result{line: line, err: err}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			return "", res.err
		}
		return strings.TrimSpace(res.line), nil
	case <-time.After(timeout):
		return "", errors.New("timeout")
	}
}

func terminateStandby(s *standbyProc, timeout time.Duration) {
	if s == nil {
		return
	}
	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	if s.done != nil {
		select {
		case <-s.done:
			if s.stdout != nil {
				_ = s.stdout.Close()
			}
			return
		case <-time.After(timeout):
		}
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	if s.done != nil {
		select {
		case <-s.done:
		case <-time.After(time.Second):
		}
	}
	if s.stdout != nil {
		_ = s.stdout.Close()
	}
}

type warmPool struct {
	mu        sync.Mutex
	key       string
	dir       string
	socket    string
	exe       string
	size      int
	idle      []*standbyProc
	spawning  int
	shutting  bool
	activated int
	spawnWG   sync.WaitGroup
}

func (p *warmPool) ensureStandbys() {
	p.mu.Lock()
	if p.shutting {
		p.mu.Unlock()
		return
	}
	need := p.size - len(p.idle) - p.spawning
	if need <= 0 {
		p.mu.Unlock()
		return
	}
	p.spawning += need
	p.spawnWG.Add(need)
	p.mu.Unlock()
	for i := 0; i < need; i++ {
		go func() {
			defer p.spawnWG.Done()
			s, err := p.spawnStandby()
			p.mu.Lock()
			p.spawning--
			if err != nil {
				shutting := p.shutting
				p.mu.Unlock()
				if !shutting {
					fmt.Fprintf(os.Stderr, "trich-slice: pool: standby spawn failed: %s\n", StrerrorLike(err))
				}
				return
			}
			if p.shutting {
				p.mu.Unlock()
				terminateStandby(s, 300*time.Millisecond)
				return
			}
			p.idle = append(p.idle, s)
			p.mu.Unlock()
			go p.watchStandby(s)
		}()
	}
}

func (p *warmPool) watchStandby(s *standbyProc) {
	<-s.done
	p.mu.Lock()
	if s.handedOff || p.shutting {
		p.mu.Unlock()
		return
	}
	removed := false
	for i, x := range p.idle {
		if x == s {
			p.idle = append(p.idle[:i], p.idle[i+1:]...)
			removed = true
			break
		}
	}
	p.mu.Unlock()
	if removed {
		if s.stdin != nil {
			_ = s.stdin.Close()
		}
		if s.stdout != nil {
			_ = s.stdout.Close()
		}
		p.ensureStandbys()
	}
}

func (p *warmPool) takeIdleStandby() *standbyProc {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.idle) > 0 {
		s := p.idle[0]
		p.idle = p.idle[1:]
		select {
		case <-s.done:
			continue
		default:
		}
		s.handedOff = true
		return s
	}
	return nil
}

func (p *warmPool) shutdownIdle() {
	p.mu.Lock()
	p.shutting = true
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, s := range idle {
		terminateStandby(s, 300*time.Millisecond)
	}
	p.spawnWG.Wait()
}

func (p *warmPool) status() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	pids := make([]int, 0, len(p.idle))
	for _, s := range p.idle {
		pids = append(pids, s.pid)
	}
	return map[string]any{
		"ok":            true,
		"type":          "pool_status",
		"protocol":      WarmProtocolVersion,
		"build_key":     p.key,
		"pid":           os.Getpid(),
		"pool_dir":      p.dir,
		"socket":        p.socket,
		"pool_size":     p.size,
		"idle":          len(p.idle),
		"idle_pids":     pids,
		"spawning":      p.spawning,
		"activated":     p.activated,
		"max_pool_size": MaxWarmPoolSize,
		"standby_keys":  p.key,
	}
}

type warmActivateRequest struct {
	V                 int    `json:"v,omitempty"`
	Op                string `json:"op,omitempty"`
	BuildKey          string `json:"build_key"`
	WaitMs            int    `json:"wait_ms,omitempty"`
	RuntimeDir        string `json:"runtime_dir,omitempty"`
	Socket            string `json:"socket,omitempty"`
	Work              string `json:"work,omitempty"`
	ContextID         string `json:"context_id,omitempty"`
	Role              string `json:"role,omitempty"`
	QueueBound        int    `json:"subscribe_queue,omitempty"`
	ResponseQueue     int    `json:"response_queue,omitempty"`
	TokenFile         string `json:"token_file,omitempty"`
	TokenEnv          string `json:"token_env,omitempty"`
	RestoreFile       string `json:"restore_file,omitempty"`
	NoRestore         bool   `json:"no_restore,omitempty"`
	ReattachDelayMs   int    `json:"opencode_reattach_delay,omitempty"`
	ReattachTimeoutMs *int   `json:"opencode_reattach_timeout,omitempty"`
	OpencodeFixture   string `json:"opencode_fixture,omitempty"`
	OpencodeURL       string `json:"opencode_url,omitempty"`
	OpencodeTokenEnv  string `json:"opencode_token_env,omitempty"`
}

type warmActivateAck struct {
	Type       string `json:"type"`
	OK         bool   `json:"ok"`
	Code       string `json:"code"`
	Error      string `json:"error"`
	BuildKey   string `json:"build_key"`
	PID        int    `json:"pid"`
	Socket     string `json:"socket"`
	RuntimeDir string `json:"runtime_dir"`
	TokenFile  string `json:"token_file"`
	ContextID  string `json:"context_id"`
	Role       string `json:"role"`
}

func (p *warmPool) activate(req warmActivateRequest) map[string]any {
	if req.BuildKey != p.key || !warmKeyUsable(req.BuildKey) {
		return map[string]any{
			"ok":             false,
			"code":           "version_mismatch",
			"error":          "warm pool build_key does not match request",
			"build_key":      p.key,
			"pool_build_key": p.key,
		}
	}
	if req.TokenEnv != "" || req.OpencodeTokenEnv != "" {
		return map[string]any{
			"ok":    false,
			"code":  "unsupported_option",
			"error": "warm activation supports --token-file or generated token; use cold fallback for token-env/opencode-token-env",
		}
	}
	waitMs := req.WaitMs
	if waitMs < 0 {
		waitMs = 0
	}
	if waitMs > 2000 {
		waitMs = 2000
	}
	deadline := time.Now().Add(time.Duration(waitMs) * time.Millisecond)
	var s *standbyProc
	for {
		s = p.takeIdleStandby()
		if s != nil {
			break
		}
		if time.Now().After(deadline) {
			p.ensureStandbys()
			return map[string]any{
				"ok":    false,
				"code":  "no_standby",
				"error": "no idle warm standby available",
			}
		}
		time.Sleep(1 * time.Millisecond)
	}
	config := req
	config.Op = "activate_worker"
	config.BuildKey = p.key
	if _, err := s.stdin.Write(jsonLineBytes(config)); err != nil {
		terminateStandby(s, 200*time.Millisecond)
		p.ensureStandbys()
		return map[string]any{
			"ok":    false,
			"code":  "standby_failed",
			"error": "warm standby activation write failed: " + StrerrorLike(err),
		}
	}
	line, err := readLineTimeout(s.reader, 2*time.Second)
	if err != nil {
		terminateStandby(s, 200*time.Millisecond)
		p.ensureStandbys()
		return map[string]any{
			"ok":    false,
			"code":  "standby_failed",
			"error": "warm standby activation failed: " + StrerrorLike(err),
		}
	}
	var ack warmActivateAck
	if err := json.Unmarshal([]byte(line), &ack); err != nil || ack.Type != "activate_result" {
		terminateStandby(s, 200*time.Millisecond)
		p.ensureStandbys()
		return map[string]any{
			"ok":    false,
			"code":  "standby_failed",
			"error": "warm standby returned an invalid activation result",
		}
	}
	if !ack.OK {
		_ = s.stdin.Close()
		terminateStandby(s, 200*time.Millisecond)
		p.ensureStandbys()
		code := ack.Code
		if code == "" {
			code = "standby_failed"
		}
		fmt.Fprintf(os.Stderr, "trich-slice: pool: standby activation failed stage=%s\n", SanitizeAudit(code))
		return map[string]any{
			"ok":                false,
			"code":              code,
			"error":             ack.Error,
			"standby_build_key": ack.BuildKey,
		}
	}
	if ack.BuildKey != p.key {
		terminateStandby(s, 200*time.Millisecond)
		p.ensureStandbys()
		return map[string]any{
			"ok":        false,
			"code":      "version_mismatch",
			"error":     "activated standby build_key mismatch",
			"build_key": p.key,
		}
	}
	// Handoff: the activated context is its own process/session and is no
	// longer tracked as a standby; closing control pipes leaves it serving.
	_ = s.stdin.Close()
	_ = s.stdout.Close()
	p.mu.Lock()
	p.activated++
	p.mu.Unlock()
	p.ensureStandbys()
	return map[string]any{
		"ok":          true,
		"mode":        "warm",
		"build_key":   p.key,
		"pid":         ack.PID,
		"socket":      ack.Socket,
		"runtime_dir": ack.RuntimeDir,
		"token_file":  ack.TokenFile,
		"context_id":  ack.ContextID,
		"role":        ack.Role,
	}
}

func ProtocolRunPool(dirArg string, poolSize int) int {
	if !warmKeyUsable(BuildKey) {
		fmt.Fprintf(os.Stderr, "trich-slice: warm pool requires a version-keyed build (build_key=%s); rebuild via wrapper/Makefile or use cold fallback\n", BuildKey)
		return 2
	}
	if poolSize < 0 || poolSize > MaxWarmPoolSize {
		fmt.Fprintf(os.Stderr, "trich-slice: --pool-size must be between 0 and %d\n", MaxWarmPoolSize)
		return 2
	}
	dir, err := preparePoolDir(dirArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: warm pool dir: %s\n", StrerrorLike(err))
		return 2
	}
	socketPath := filepath.Join(dir, "pool.sock")
	if fi, err := os.Lstat(socketPath); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			fmt.Fprintf(os.Stderr, "trich-slice: warm pool: refusing to remove non-socket path: %s\n", socketPath)
			return 2
		}
		if key, alive := probePoolSocket(socketPath); alive {
			if key == BuildKey {
				fmt.Fprintf(os.Stderr, "trich-slice: warm pool already running at %s\n", socketPath)
				return 2
			}
			if key == "" {
				fmt.Fprintf(os.Stderr, "trich-slice: warm pool socket is live but unresponsive: %s\n", socketPath)
				return 2
			}
			if err := requestPoolShutdown(socketPath); err != nil {
				fmt.Fprintf(os.Stderr, "trich-slice: cannot stop stale-version warm pool: %s\n", StrerrorLike(err))
				return 2
			}
			if !waitPathGone(socketPath, 2*time.Second) {
				fmt.Fprintf(os.Stderr, "trich-slice: stale-version warm pool did not exit\n")
				return 2
			}
		}
	} else if !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "trich-slice: warm pool socket: %s\n", StrerrorLike(err))
		return 2
	}
	lockFile, err := acquirePoolLockWait(dir, 2*time.Second)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: warm pool: %s\n", StrerrorLike(err))
		return 2
	}
	defer lockFile.Close()
	listener, sockDev, sockIno, err := createUnixSocket(socketPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: warm pool socket %s: %s\n", socketPath, StrerrorLike(err))
		return 2
	}
	defer func() {
		_ = listener.Close()
		removeOwnedPath(socketPath, sockDev, sockIno, true)
	}()
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: warm pool executable: %s\n", StrerrorLike(err))
		return 2
	}
	p := &warmPool{
		key:    BuildKey,
		dir:    dir,
		socket: socketPath,
		exe:    exe,
		size:   poolSize,
	}
	metaPath := filepath.Join(dir, "pool.json")
	metaDev, metaIno, err := writePoolMeta(metaPath, p)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: warm pool metadata: %s\n", StrerrorLike(err))
		return 2
	}
	defer removeOwnedPath(metaPath, metaDev, metaIno, false)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)

	p.ensureStandbys()
	fmt.Fprintf(os.Stderr, "trich-slice: pool info dir=%s socket=%s build_key=%s size=%d pid=%d\n",
		dir, socketPath, BuildKey, poolSize, os.Getpid())

	type poolJob struct {
		conn net.Conn
		line string
	}
	jobs := make(chan poolJob, 32)
	done := make(chan struct{})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				line, rerr := bufio.NewReader(c).ReadString('\n')
				if rerr != nil {
					_ = c.Close()
					return
				}
				select {
				case jobs <- poolJob{conn: c, line: strings.TrimSpace(line)}:
				case <-done:
					_ = c.Close()
				}
			}(conn)
		}
	}()

loop:
	for {
		select {
		case <-sigCh:
			break loop
		case job := <-jobs:
			var base struct {
				Op string `json:"op"`
			}
			var resp map[string]any
			shutAfter := false
			if err := json.Unmarshal([]byte(job.line), &base); err != nil {
				resp = map[string]any{"ok": false, "code": "invalid_json", "error": "invalid JSON request"}
			} else {
				switch base.Op {
				case "status":
					resp = p.status()
				case "activate":
					var req warmActivateRequest
					if err := json.Unmarshal([]byte(job.line), &req); err != nil {
						resp = map[string]any{"ok": false, "code": "invalid_request", "error": "invalid activate request"}
					} else {
						resp = p.activate(req)
					}
				case "shutdown":
					resp = map[string]any{"ok": true, "shutdown": true, "build_key": p.key}
					shutAfter = true
				default:
					resp = map[string]any{"ok": false, "code": "unknown_op", "error": "unknown pool op: " + TruncBytes(base.Op, 80)}
				}
			}
			_ = job.conn.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = job.conn.Write(jsonLineBytes(resp))
			_ = job.conn.Close()
			if shutAfter {
				break loop
			}
		}
	}
	close(done)
	_ = listener.Close()
	p.shutdownIdle()
	return 0
}

func StandbyMain(args []string) int {
	expectKey := ""
	for i := 2; i < len(args); i++ {
		if args[i] == "--expect-build-key" && i+1 < len(args) {
			expectKey = args[i+1]
			i++
		} else {
			fmt.Fprintf(os.Stderr, "trich-slice: standby: unexpected argument: %s\n", args[i])
			return 2
		}
	}
	writeResult := func(m map[string]any) {
		_, _ = os.Stdout.Write(jsonLineBytes(m))
	}
	if !warmKeyUsable(BuildKey) || expectKey == "" || expectKey != BuildKey {
		writeResult(map[string]any{
			"type":      "standby",
			"ready":     false,
			"error":     "standby build key mismatch",
			"build_key": BuildKey,
			"pid":       os.Getpid(),
		})
		return 2
	}
	writeResult(map[string]any{
		"type":      "standby",
		"ready":     true,
		"protocol":  WarmProtocolVersion,
		"build_key": BuildKey,
		"pid":       os.Getpid(),
	})
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		// Pool closed the idle control pipe (clean shutdown/crash); stay leak-free.
		return 0
	}
	var req warmActivateRequest
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &req); err != nil {
		writeResult(map[string]any{
			"type":      "activate_result",
			"ok":        false,
			"code":      "invalid_request",
			"error":     "invalid activation request",
			"build_key": BuildKey,
		})
		return 2
	}
	if req.BuildKey != BuildKey || !warmKeyUsable(req.BuildKey) {
		writeResult(map[string]any{
			"type":      "activate_result",
			"ok":        false,
			"code":      "version_mismatch",
			"error":     "activation build key mismatch",
			"build_key": BuildKey,
		})
		return 2
	}
	if req.TokenEnv != "" || req.OpencodeTokenEnv != "" {
		writeResult(map[string]any{
			"type":      "activate_result",
			"ok":        false,
			"code":      "unsupported_option",
			"error":     "warm activation does not accept token-env options",
			"build_key": BuildKey,
		})
		return 2
	}
	var workArg *string
	if req.Work != "" {
		w := req.Work
		workArg = &w
	}
	reattachTimeoutMs := 2000
	if req.ReattachTimeoutMs != nil {
		reattachTimeoutMs = *req.ReattachTimeoutMs
	}
	opts := SocketServiceOptions{
		WorkArg:           workArg,
		ContextID:         req.ContextID,
		Role:              req.Role,
		QueueBound:        req.QueueBound,
		RuntimeDirArg:     req.RuntimeDir,
		SocketArg:         req.Socket,
		TokenFileArg:      req.TokenFile,
		ResponseQueue:     req.ResponseQueue,
		RestorePath:       req.RestoreFile,
		NoRestore:         req.NoRestore,
		ReattachDelayMs:   req.ReattachDelayMs,
		ReattachTimeoutMs: reattachTimeoutMs,
		OCOpts: OpenCodeAdapterOptions{
			FixturePath: req.OpencodeFixture,
			URL:         req.OpencodeURL,
		},
	}
	if opts.ContextID == "" {
		opts.ContextID = "ctx"
	}
	if opts.Role == "" {
		opts.Role = "edit"
	}
	if opts.QueueBound < 1 {
		opts.QueueBound = DefaultSubscribeQueue
	}
	if opts.ResponseQueue < 1 {
		opts.ResponseQueue = DefaultResponseQueue
	}
	hook := &socketLifecycleHook{}
	hook.onError = func(stage, message string) {
		writeResult(map[string]any{
			"type":      "activate_result",
			"ok":        false,
			"code":      stage,
			"error":     message,
			"build_key": BuildKey,
		})
	}
	hook.onReady = func(info socketReadyInfo) error {
		writeResult(map[string]any{
			"type":        "activate_result",
			"ok":          true,
			"build_key":   BuildKey,
			"pid":         os.Getpid(),
			"socket":      info.SocketPath,
			"runtime_dir": info.RuntimeDir,
			"token_file":  info.TokenPath,
			"context_id":  info.ContextID,
			"role":        info.Role,
		})
		return nil
	}
	return runSocketService(opts, hook)
}
