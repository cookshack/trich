package trichserve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"trich/internal/benchstartup"
	"trich/internal/trichcontract"
)

// Go port of bin/trich-serve.mjs (host-display runner daemon). The Node script
// remains the parity reference/oracle. This package preserves the CLI verbs,
// socket/state paths and modes, HTTP endpoints, job directories/logs/meta,
// spawning rules (make/node/trich-host only), path confinement, and output
// sanitization/redaction behavior.

const (
	defaultWorktreeRoot = "/home/matt/worktrees"
	runRootEnv          = "TRICH_RUN_ROOT"
	serveRootEnv        = "TRICH_SERVE_ROOT"
	worktreeRootEnv     = "BRED_WORKTREE_ROOT"
)

var (
	jobIDRe         = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	passLineRe      = regexp.MustCompile(`^PASS \S+`)
	inkPositiveRe   = regexp.MustCompile(`buffer_ink_pixels=[1-9][0-9]*`)
	inkCaptureRe    = regexp.MustCompile(`\bbuffer_ink_pixels=([0-9]+)`)
	stageLineRe     = regexp.MustCompile(`^stage (\S+) ms=([0-9.]+) delta=([0-9.]+)$`)
	viewportScaleRe = regexp.MustCompile(`(?m)^info viewport .*?\bscale=([0-9]+)`)
	anyScaleRe      = regexp.MustCompile(`\bscale=([0-9]+)`)
	badLabelCharsRe = regexp.MustCompile(`[^A-Za-z0-9_.-]`)
	probeLineRe     = regexp.MustCompile(`^ok pid=([0-9]+) root=(.*?) wayland=(yes|no) display=(.*)$`)
)

var stageKeys = []string{
	"registry_roundtrip", "configure_roundtrip",
	"display_connect", "fontconfig", "freetype", "shape",
	"core_ready", "window_configure", "buffer_surface",
	"present_submit", "first_present", "ready",
}

var scenarioRequiredStages = []string{
	"libs_loaded", "display_connect", "fontconfig", "freetype", "shape",
	"core_ready", "window_configure", "buffer_surface", "first_present",
	"ready", "scenario",
}

type Runner struct {
	root         string
	worktreeRoot string
	state        string
	sock         string
	pidfile      string
	jobsDir      string
	logfile      string

	envList []string
	envMap  map[string]string
	stdout  io.Writer
	stderr  io.Writer

	mu       sync.Mutex
	jobs     map[string]*Job
	jobOrder []string
	queue    []*Job
	busy     bool
	counter  int
	active   *os.Process

	stopOnce sync.Once
	stopCh   chan struct{}
}

type Job struct {
	ID       string
	Label    string
	Argv     []string
	Checkout string

	mu    sync.Mutex
	State string
	Exit  *int
	Ended *float64

	Started float64
	Dir     string
	Log     string
	run     func(*Job) int
}

type jobMeta struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Argv     []string `json:"argv"`
	Checkout string   `json:"checkout"`
	State    string   `json:"state"`
	Exit     *int     `json:"exit"`
	Started  float64  `json:"started"`
	Ended    *float64 `json:"ended"`
}

type diskMeta struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	Argv     []string     `json:"argv"`
	Checkout string       `json:"checkout"`
	State    string       `json:"state"`
	Exit     *json.Number `json:"exit"`
	Started  float64      `json:"started"`
	Ended    *float64     `json:"ended"`
}

type jobSummary struct {
	ID      string
	Label   string
	State   string
	Exit    *json.Number
	Started float64
	Ended   *float64
}

type processOpts struct {
	cwd     string
	env     []string
	timeout time.Duration
}

type processResult struct {
	Code     int
	Signal   string
	Stdout   string
	Stderr   string
	TimedOut bool
}

type waylandInfo struct {
	ok      bool
	display string
}

type probeInfo struct {
	pid     int
	root    string
	wayland string
	display string
}

type stageTimes struct {
	Ms    float64 `json:"ms"`
	Delta float64 `json:"delta"`
}

type stageRun struct {
	order []string
	vals  map[string]stageTimes
}

func (s *stageRun) add(name string, t stageTimes) {
	if _, ok := s.vals[name]; !ok {
		s.order = append(s.order, name)
	}
	s.vals[name] = t
}

func (s stageRun) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, key := range s.order {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(key)
		vb, err := json.Marshal(s.vals[key])
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

type stageMedian struct {
	RegistryRoundtrip  *float64 `json:"registry_roundtrip"`
	ConfigureRoundtrip *float64 `json:"configure_roundtrip"`
	DisplayConnect     *float64 `json:"display_connect"`
	Fontconfig         *float64 `json:"fontconfig"`
	Freetype           *float64 `json:"freetype"`
	Shape              *float64 `json:"shape"`
	CoreReady          *float64 `json:"core_ready"`
	WindowConfigure    *float64 `json:"window_configure"`
	BufferSurface      *float64 `json:"buffer_surface"`
	PresentSubmit      *float64 `json:"present_submit"`
	FirstPresent       *float64 `json:"first_present"`
	Ready              *float64 `json:"ready"`
}

type stagesJSON struct {
	Runs   []stageRun  `json:"runs"`
	Median stageMedian `json:"median"`
}

type ppmInfo struct {
	ok    bool
	why   string
	w     float64
	h     float64
	ink   int
	bytes int
}

type checkoutResult struct {
	path string
	why  string
}

type scenarioResult struct {
	scenarioPath string
	label        string
	why          string
}

type startupSpec struct {
	runs   int
	warmup int
	stages int
	build  bool
}

type scenarioSpec struct {
	scenarioPath string
	label        string
	width        int
	height       int
	build        bool
}

type renderSpec struct {
	hasFile bool
	file    string
	text    string
	width   int
	height  int
	build   bool
}

func parseEnv(environ []string) map[string]string {
	m := make(map[string]string, len(environ))
	for _, entry := range environ {
		i := strings.IndexByte(entry, '=')
		if i < 0 {
			continue
		}
		m[entry[:i]] = entry[i+1:]
	}
	return m
}

func absClean(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return filepath.Clean(abs)
}

func defaultRepoRoot(env map[string]string) string {
	if r := env[runRootEnv]; r != "" {
		return absClean(r)
	}
	if r := env[serveRootEnv]; r != "" {
		return absClean(r)
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		if real, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = real
		}
		dir := filepath.Dir(absClean(exe))
		if filepath.Base(dir) == ".build" && filepath.Base(filepath.Dir(dir)) == "logic-go" {
			return filepath.Dir(filepath.Dir(dir))
		}
		if filepath.Base(dir) == "logic-go" {
			return filepath.Dir(dir)
		}
		for d := dir; ; {
			if fi, err := os.Stat(filepath.Join(d, "host-wayland", "Makefile")); err == nil && !fi.IsDir() {
				return d
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return absClean(wd)
	}
	return "."
}

func newRunner(argv []string, environ []string, stdout, stderr io.Writer) *Runner {
	envMap := parseEnv(environ)
	root := defaultRepoRoot(envMap)
	worktree := defaultWorktreeRoot
	if r := envMap[worktreeRootEnv]; r != "" {
		worktree = absClean(r)
	}
	state := filepath.Join(root, "out", "run")
	r := &Runner{
		root:         root,
		worktreeRoot: worktree,
		state:        state,
		sock:         filepath.Join(state, "sock"),
		pidfile:      filepath.Join(state, "pid"),
		jobsDir:      filepath.Join(state, "jobs"),
		logfile:      filepath.Join(state, "daemon.log"),
		envList:      append([]string(nil), environ...),
		envMap:       envMap,
		stdout:       stdout,
		stderr:       stderr,
		jobs:         make(map[string]*Job),
		stopCh:       make(chan struct{}),
	}
	return r
}

func (r *Runner) requestStop() {
	r.stopOnce.Do(func() { close(r.stopCh) })
}

func nowSeconds() float64 {
	return float64(time.Now().UnixMilli()) / 1000.0
}

func stamp(t time.Time) string {
	return fmt.Sprintf("%04d%02d%02d-%02d%02d%02d",
		t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second())
}

func (r *Runner) waylandState() waylandInfo {
	runtime := r.envMap["XDG_RUNTIME_DIR"]
	display := r.envMap["WAYLAND_DISPLAY"]
	if display == "" && runtime != "" {
		display = "wayland-0"
	}
	if display == "" {
		return waylandInfo{ok: false, display: ""}
	}
	var path string
	if strings.HasPrefix(display, "/") {
		path = display
	} else if runtime != "" {
		path = filepath.Join(runtime, display)
	} else {
		return waylandInfo{ok: false, display: display}
	}
	st, err := os.Stat(path)
	if err != nil {
		return waylandInfo{ok: false, display: path}
	}
	if st.Mode()&os.ModeSocket == 0 {
		return waylandInfo{ok: false, display: path}
	}
	return waylandInfo{ok: true, display: path}
}

func (r *Runner) appendLog(job *Job, text string) {
	job.mu.Lock()
	defer job.mu.Unlock()
	f, err := os.OpenFile(job.Log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0666)
	if err != nil {
		return
	}
	_, _ = f.WriteString(text)
	_ = f.Close()
}

func (r *Runner) summaryLog(job *Job, text string) {
	r.appendLog(job, "summary: "+text+"\n")
}

func encodeJSONIndent(v any, indent string, trailingNewline bool) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(out) > 0 && out[len(out)-1] == '\n' {
		out = out[:len(out)-1]
	}
	if trailingNewline {
		out = append(out, '\n')
	}
	return out, nil
}

func (j *Job) snapshotMeta() jobMeta {
	j.mu.Lock()
	defer j.mu.Unlock()
	argv := j.Argv
	if argv == nil {
		argv = []string{}
	}
	return jobMeta{
		ID:       j.ID,
		Label:    j.Label,
		Argv:     argv,
		Checkout: j.Checkout,
		State:    j.State,
		Exit:     j.Exit,
		Started:  j.Started,
		Ended:    j.Ended,
	}
}

func (j *Job) state() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.State
}

func (j *Job) setState(state string) {
	j.mu.Lock()
	j.State = state
	j.mu.Unlock()
}

func (j *Job) setExit(code int) {
	j.mu.Lock()
	c := code
	j.Exit = &c
	j.mu.Unlock()
}

func (j *Job) setEnded(t float64) {
	j.mu.Lock()
	v := t
	j.Ended = &v
	j.mu.Unlock()
}

func (r *Runner) writeMeta(job *Job) {
	meta := job.snapshotMeta()
	data, err := encodeJSONIndent(meta, " ", false)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(job.Dir, "meta.json"), data, 0666)
}

func findExecutableOnPath(name string, env []string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	pathVal := ""
	for _, entry := range env {
		if strings.HasPrefix(entry, "PATH=") {
			pathVal = entry[len("PATH="):]
			break
		}
	}
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			dir = "."
		}
		cand := filepath.Join(dir, name)
		st, err := os.Stat(cand)
		if err != nil || st.IsDir() {
			continue
		}
		if st.Mode()&0111 != 0 {
			if abs, aerr := filepath.Abs(cand); aerr == nil {
				return abs, nil
			}
			return cand, nil
		}
	}
	return "", fmt.Errorf("spawn %s ENOENT", name)
}

func (r *Runner) killGroup(proc *os.Process, sig syscall.Signal) {
	if proc == nil {
		return
	}
	if err := syscall.Kill(-proc.Pid, sig); err != nil {
		_ = proc.Signal(sig)
	}
}

func (r *Runner) runProcess(job *Job, argv []string, opts processOpts) processResult {
	if opts.timeout <= 0 {
		opts.timeout = 15 * time.Second
	}
	if opts.cwd == "" {
		opts.cwd = r.root
	}
	if opts.env == nil {
		opts.env = r.envList
	}
	r.appendLog(job, "$ "+strings.Join(argv, " ")+"\n")
	if len(argv) == 0 {
		r.appendLog(job, "exception: spawn undefined ENOENT\n")
		return processResult{Code: 1}
	}
	resolved, err := findExecutableOnPath(argv[0], opts.env)
	if err != nil {
		r.appendLog(job, "exception: "+err.Error()+"\n")
		return processResult{Code: 1}
	}
	cmd := exec.Command(resolved, argv[1:]...)
	cmd.Dir = opts.cwd
	cmd.Env = opts.env
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		r.appendLog(job, "exception: "+err.Error()+"\n")
		return processResult{Code: 1}
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		r.appendLog(job, "exception: "+err.Error()+"\n")
		return processResult{Code: 1}
	}
	if err := cmd.Start(); err != nil {
		r.appendLog(job, "exception: "+err.Error()+"\n")
		return processResult{Code: 1}
	}
	r.mu.Lock()
	r.active = cmd.Process
	r.mu.Unlock()

	type runState struct {
		mu       sync.Mutex
		done     bool
		timedOut bool
		timer    *time.Timer
		kill     *time.Timer
	}
	st := &runState{}
	st.timer = time.AfterFunc(opts.timeout, func() {
		st.mu.Lock()
		if st.done {
			st.mu.Unlock()
			return
		}
		st.timedOut = true
		st.mu.Unlock()
		r.appendLog(job, fmt.Sprintf("timeout after %dms: killing %s\n", opts.timeout.Milliseconds(), argv[0]))
		r.killGroup(cmd.Process, syscall.SIGTERM)
		st.mu.Lock()
		if !st.done {
			st.kill = time.AfterFunc(300*time.Millisecond, func() {
				r.killGroup(cmd.Process, syscall.SIGKILL)
			})
		}
		st.mu.Unlock()
	})

	type streamResult struct {
		raw string
	}
	readStream := func(rd io.Reader) streamResult {
		var raw bytes.Buffer
		var partial []byte
		buf := make([]byte, 8192)
		for {
			n, rerr := rd.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				raw.Write(chunk)
				partial = append(partial, chunk...)
				for {
					idx := bytes.IndexByte(partial, '\n')
					if idx < 0 {
						break
					}
					line := partial[:idx]
					partial = partial[idx+1:]
					if len(line) > 0 && line[len(line)-1] == '\r' {
						line = line[:len(line)-1]
					}
					r.appendLog(job, string(line)+"\n")
				}
			}
			if rerr != nil {
				break
			}
		}
		if len(partial) > 0 {
			line := partial
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			r.appendLog(job, string(line)+"\n")
		}
		return streamResult{raw: raw.String()}
	}
	var outRes, errRes streamResult
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); outRes = readStream(stdoutPipe) }()
	go func() { defer wg.Done(); errRes = readStream(stderrPipe) }()
	wg.Wait()
	waitErr := cmd.Wait()

	st.mu.Lock()
	st.done = true
	timedOut := st.timedOut
	if st.timer != nil {
		st.timer.Stop()
	}
	if st.kill != nil {
		st.kill.Stop()
	}
	st.mu.Unlock()

	r.mu.Lock()
	if r.active == cmd.Process {
		r.active = nil
	}
	r.mu.Unlock()

	code := 1
	sig := ""
	if cmd.ProcessState != nil {
		if ec := cmd.ProcessState.ExitCode(); ec >= 0 {
			code = ec
		}
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			sig = signalName(ws.Signal())
		}
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) {
			r.appendLog(job, "exception: "+waitErr.Error()+"\n")
		}
	}
	return processResult{
		Code:     code,
		Signal:   sig,
		Stdout:   outRes.raw,
		Stderr:   errRes.raw,
		TimedOut: timedOut,
	}
}

func signalName(sig syscall.Signal) string {
	switch sig {
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	case syscall.SIGILL:
		return "SIGILL"
	case syscall.SIGTRAP:
		return "SIGTRAP"
	case syscall.SIGABRT:
		return "SIGABRT"
	case syscall.SIGBUS:
		return "SIGBUS"
	case syscall.SIGFPE:
		return "SIGFPE"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGUSR1:
		return "SIGUSR1"
	case syscall.SIGSEGV:
		return "SIGSEGV"
	case syscall.SIGUSR2:
		return "SIGUSR2"
	case syscall.SIGPIPE:
		return "SIGPIPE"
	case syscall.SIGALRM:
		return "SIGALRM"
	case syscall.SIGTERM:
		return "SIGTERM"
	default:
		return sig.String()
	}
}

func (r *Runner) newJob(label string, argv []string, run func(*Job) int, checkout string) *Job {
	r.mu.Lock()
	r.counter++
	counter := r.counter
	r.mu.Unlock()
	id := "job-" + stamp(time.Now()) + "-" + fmt.Sprintf("%02d", counter)
	if checkout == "" {
		checkout = r.root
	}
	if argv == nil {
		argv = []string{}
	}
	return &Job{
		ID:       id,
		Label:    label,
		Argv:     append([]string(nil), argv...),
		Checkout: checkout,
		State:    "queued",
		Started:  nowSeconds(),
		Dir:      filepath.Join(r.jobsDir, id),
		Log:      filepath.Join(r.jobsDir, id, "log"),
		run:      run,
	}
}

func (r *Runner) startJob(label string, argv []string, run func(*Job) int, checkout string) *Job {
	job := r.newJob(label, argv, run, checkout)
	_ = os.MkdirAll(job.Dir, 0755)
	_ = os.WriteFile(job.Log, []byte{}, 0666)
	r.mu.Lock()
	r.jobs[job.ID] = job
	r.jobOrder = append(r.jobOrder, job.ID)
	r.mu.Unlock()
	r.writeMeta(job)
	r.mu.Lock()
	r.queue = append(r.queue, job)
	r.mu.Unlock()
	r.pump()
	return job
}

func (r *Runner) runJob(job *Job) {
	job.setState("running")
	r.writeMeta(job)
	r.appendLog(job, "job "+job.ID+" "+job.Label+"\n")
	exit := 1
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				r.appendLog(job, "exception: "+fmt.Sprint(rec)+"\n")
				exit = 1
			}
		}()
		exit = job.run(job)
	}()
	job.setExit(exit)
	r.appendLog(job, fmt.Sprintf("exit %d\n", exit))
	job.setState("done")
	job.setEnded(nowSeconds())
	r.writeMeta(job)
}

func (r *Runner) pump() {
	r.mu.Lock()
	if r.busy {
		r.mu.Unlock()
		return
	}
	if len(r.queue) == 0 {
		r.mu.Unlock()
		return
	}
	next := r.queue[0]
	r.queue = r.queue[1:]
	r.busy = true
	r.mu.Unlock()
	go func() {
		r.runJob(next)
		r.mu.Lock()
		r.busy = false
		r.mu.Unlock()
		r.pump()
	}()
}

func intField(body map[string]any, key string, fallback, min, max int) (int, bool) {
	value, exists := body[key]
	if !exists || value == nil {
		return fallback, true
	}
	num, ok := jsNumber(value)
	if !ok || math.IsNaN(num) || math.IsInf(num, 0) {
		return 0, false
	}
	rounded := jsRound(num)
	if rounded < float64(min) || rounded > float64(max) {
		return 0, false
	}
	return int(rounded), true
}

func jsRound(v float64) float64 {
	return math.Floor(v + 0.5)
}

func jsNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, true
		}
		if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
			if n, err := strconv.ParseInt(s[2:], 16, 64); err == nil {
				return float64(n), true
			}
			return math.NaN(), true
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return math.NaN(), true
		}
		return f, true
	case []any:
		if len(x) == 0 {
			return 0, true
		}
		if len(x) == 1 {
			if s, ok := x[0].(string); ok {
				if strings.TrimSpace(s) == "" {
					return 0, true
				}
				return jsNumber(s)
			}
			return jsNumber(x[0])
		}
		return math.NaN(), true
	default:
		return math.NaN(), true
	}
}

func buildFlag(body map[string]any) bool {
	v, ok := body["build"]
	if !ok {
		return true
	}
	if n, isNum := v.(float64); isNum && n == 0 {
		return false
	}
	if b, isBool := v.(bool); isBool && !b {
		return false
	}
	return true
}

func (r *Runner) allowedRoots() []string {
	roots := []string{}
	if real, err := filepath.EvalSymlinks(r.root); err == nil {
		roots = append(roots, real)
	}
	if real, err := filepath.EvalSymlinks(r.worktreeRoot); err == nil {
		roots = append(roots, real)
	}
	return roots
}

func isUnder(path string, roots []string) bool {
	sep := string(filepath.Separator)
	for _, root := range roots {
		if path == root || strings.HasPrefix(path, root+sep) {
			return true
		}
	}
	return false
}

func jsTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	default:
		return true
	}
}

func (r *Runner) resolveCheckout(body map[string]any) checkoutResult {
	requested := r.root
	if raw, ok := body["checkout"]; ok && jsTruthy(raw) {
		s, isStr := raw.(string)
		if !isStr {
			return checkoutResult{why: "checkout must be a string"}
		}
		requested = s
	}
	candidate := requested
	if !filepath.IsAbs(requested) {
		candidate = filepath.Join(r.root, requested)
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return checkoutResult{why: "checkout not found: " + requested}
	}
	if !isUnder(resolved, r.allowedRoots()) {
		return checkoutResult{why: "checkout must be under " + r.root + " or " + r.worktreeRoot}
	}
	makefile := filepath.Join(resolved, "host-wayland", "Makefile")
	if _, err := os.Stat(makefile); err != nil {
		return checkoutResult{why: "not a trich checkout with host-wayland: " + resolved}
	}
	return checkoutResult{path: resolved}
}

func (r *Runner) makeHost(job *Job, checkout string, build bool) string {
	hostDir := filepath.Join(checkout, "host-wayland")
	bin := filepath.Join(hostDir, "trich-host")
	if build {
		t0 := time.Now()
		result := r.runProcess(job, []string{"make", "-C", hostDir}, processOpts{cwd: checkout, timeout: 120000 * time.Millisecond})
		if result.Code != 0 {
			r.summaryLog(job, fmt.Sprintf("build FAILED exit=%d", result.Code))
			return ""
		}
		r.summaryLog(job, fmt.Sprintf("build ok %.2fs", float64(time.Since(t0).Nanoseconds())/1e9))
	}
	if err := syscall.Access(bin, 1); err != nil {
		r.summaryLog(job, "host binary missing: "+bin)
		return ""
	}
	return bin
}

func median(values []float64) *float64 {
	nums := make([]float64, 0, len(values))
	for _, v := range values {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			nums = append(nums, v)
		}
	}
	if len(nums) == 0 {
		return nil
	}
	sort.Float64s(nums)
	mid := len(nums) / 2
	var out float64
	if len(nums)%2 == 1 {
		out = nums[mid]
	} else {
		out = (nums[mid-1] + nums[mid]) / 2
	}
	return &out
}

func fmtMsPtr(value *float64) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f", *value)
}

func fmtMs(value any) string {
	if value == nil {
		return "-"
	}
	switch v := value.(type) {
	case float64:
		if math.IsNaN(v) {
			return "NaN"
		}
		if math.IsInf(v, 1) {
			return "Infinity"
		}
		if math.IsInf(v, -1) {
			return "-Infinity"
		}
		return fmt.Sprintf("%.1f", v)
	case int:
		return fmt.Sprintf("%d.0", v)
	default:
		return "-"
	}
}

func parseStages(stderr string) *stageRun {
	run := &stageRun{vals: map[string]stageTimes{}}
	for _, line := range strings.Split(stderr, "\n") {
		m := stageLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ms, _ := strconv.ParseFloat(m[2], 64)
		delta, _ := strconv.ParseFloat(m[3], 64)
		run.add(m[1], stageTimes{Ms: ms, Delta: delta})
	}
	return run
}

func (s *stageRun) get(name string) (stageTimes, bool) {
	if s == nil {
		return stageTimes{}, false
	}
	v, ok := s.vals[name]
	return v, ok
}

func parseScale(stdout string) int {
	if m := viewportScaleRe.FindStringSubmatch(stdout); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	if m := anyScaleRe.FindStringSubmatch(stdout); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	return 1
}

func jsNumString(v float64) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func checkPpm(path string, expectW, expectH *int) ppmInfo {
	if _, err := os.Stat(path); err != nil {
		return ppmInfo{ok: false, why: "PPM missing: " + path}
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		return ppmInfo{ok: false, why: "PPM missing: " + path}
	}
	bytesLen := len(buf)
	pos := 0
	tok := func() string {
		for pos < len(buf) && (buf[pos] == 10 || buf[pos] == 13 || buf[pos] == 32 || buf[pos] == 9) {
			pos++
		}
		start := pos
		for pos < len(buf) && buf[pos] > 32 {
			pos++
		}
		return string(buf[start:pos])
	}
	numTok := func(s string) float64 {
		if s == "" {
			return 0
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	magic := tok()
	w := numTok(tok())
	h := numTok(tok())
	mx := numTok(tok())
	if magic != "P6" || !(w > 0) || !(h > 0) || mx != 255 {
		return ppmInfo{ok: false, why: "bad PPM header", w: w, h: h, ink: 0, bytes: bytesLen}
	}
	if pos+1 < len(buf) && buf[pos] == 13 && buf[pos+1] == 10 {
		pos += 2
	} else {
		pos++
	}
	if pos > len(buf) {
		pos = len(buf)
	}
	data := buf[pos:]
	expected := w * h * 3
	if float64(len(data)) != expected {
		return ppmInfo{
			ok:    false,
			why:   "PPM payload length " + strconv.Itoa(len(data)) + " != " + jsNumString(expected),
			w:     w,
			h:     h,
			ink:   0,
			bytes: bytesLen,
		}
	}
	ink := 0
	for i := 0; i+2 < len(data); i += 3 {
		if data[i] != 30 || data[i+1] != 30 || data[i+2] != 30 {
			ink++
		}
	}
	if expectW != nil && w != float64(*expectW) {
		return ppmInfo{ok: false, why: "PPM width " + jsNumString(w) + " != " + strconv.Itoa(*expectW), w: w, h: h, ink: ink, bytes: bytesLen}
	}
	if expectH != nil && h != float64(*expectH) {
		return ppmInfo{ok: false, why: "PPM height " + jsNumString(h) + " != " + strconv.Itoa(*expectH), w: w, h: h, ink: ink, bytes: bytesLen}
	}
	return ppmInfo{ok: true, w: w, h: h, ink: ink, bytes: bytesLen}
}

func (r *Runner) startupRun(job *Job, spec startupSpec, checkout string) int {
	bin := r.makeHost(job, checkout, spec.build)
	if bin == "" {
		return 1
	}
	stageRuns := []*stageRun{}
	failed := 0
	for i := 1; i <= spec.stages; i++ {
		r.appendLog(job, fmt.Sprintf("--- stage run %d/%d ---\n", i, spec.stages))
		result := r.runProcess(job, []string{bin, "--exit-after-ready"}, processOpts{cwd: checkout, timeout: 20000 * time.Millisecond})
		stages := parseStages(result.Stderr)
		ready, ok := stages.get("ready")
		if result.Code != 0 || !ok {
			failed++
			r.summaryLog(job, fmt.Sprintf("stage-run %d FAILED exit=%d", i, result.Code))
			continue
		}
		stageRuns = append(stageRuns, stages)
		parts := []string{}
		for _, key := range stageKeys {
			if t, ok := stages.get(key); ok {
				value := t.Delta
				if key == "ready" {
					value = t.Ms
				}
				parts = append(parts, key+"="+fmtMs(value))
			}
		}
		_ = ready
		r.summaryLog(job, fmt.Sprintf("stage-run %d (per-stage delta, ready cumulative): %s", i, strings.Join(parts, " ")))
	}
	if len(stageRuns) > 0 {
		medians := map[string]*float64{}
		parts := []string{}
		for _, key := range stageKeys {
			values := []float64{}
			for _, run := range stageRuns {
				if t, ok := run.get(key); ok {
					if key == "ready" {
						values = append(values, t.Ms)
					} else {
						values = append(values, t.Delta)
					}
				}
			}
			medians[key] = median(values)
			if medians[key] != nil {
				parts = append(parts, key+"="+fmtMsPtr(medians[key]))
			}
		}
		stageFile := filepath.Join(job.Dir, "stages.json")
		payload := stagesJSON{Runs: make([]stageRun, 0, len(stageRuns)), Median: stageMedian{
			RegistryRoundtrip:  medians["registry_roundtrip"],
			ConfigureRoundtrip: medians["configure_roundtrip"],
			DisplayConnect:     medians["display_connect"],
			Fontconfig:         medians["fontconfig"],
			Freetype:           medians["freetype"],
			Shape:              medians["shape"],
			CoreReady:          medians["core_ready"],
			WindowConfigure:    medians["window_configure"],
			BufferSurface:      medians["buffer_surface"],
			PresentSubmit:      medians["present_submit"],
			FirstPresent:       medians["first_present"],
			Ready:              medians["ready"],
		}}
		for _, run := range stageRuns {
			payload.Runs = append(payload.Runs, *run)
		}
		if data, err := encodeJSONIndent(payload, "  ", true); err == nil {
			_ = os.WriteFile(stageFile, data, 0666)
		}
		r.summaryLog(job, "stage-median (per-stage delta, ready cumulative): "+strings.Join(parts, " "))
		r.summaryLog(job, "stages-json: "+stageFile)
	}

	r.appendLog(job, fmt.Sprintf("--- bench (runs=%d warmup=%d) ---\n", spec.runs, spec.warmup))
	benchJSON := filepath.Join(job.Dir, "bench.json")
	r.appendLog(job, fmt.Sprintf("$ bench startup --target native --bin %s --runs %d --warmup %d --json %s\n",
		bin, spec.runs, spec.warmup, benchJSON))
	benchOpts := benchstartup.DefaultOptions(bin, checkout)
	benchOpts.Runs = spec.runs
	benchOpts.Warmup = spec.warmup
	benchOpts.Env = r.envList
	benchResult := benchstartup.Run(benchOpts)
	benchExit := benchstartup.ExitCode(benchResult)
	r.appendLog(job, benchstartup.FormatResult(benchResult))
	if err := benchstartup.WriteJSON(benchJSON, benchResult); err != nil {
		benchExit = 1
		r.appendLog(job, "exception: "+err.Error()+"\n")
	} else {
		r.appendLog(job, "\nwrote "+benchJSON+"\n")
	}
	benchOk := false
	if benchExit == 0 {
		if data, err := os.ReadFile(benchJSON); err == nil {
			var parsed any
			if jerr := json.Unmarshal(data, &parsed); jerr == nil {
				if parsedMap, ok := parsed.(map[string]any); ok && parsedMap != nil {
					if status, _ := parsedMap["status"].(string); status == "ok" {
						benchOk = true
						summary, _ := parsedMap["summary"].(map[string]any)
						if summary == nil {
							summary = map[string]any{}
						}
						marker, _ := summary["markerMs"].(map[string]any)
						if marker == nil {
							marker = map[string]any{}
						}
						wall, _ := summary["wallMs"].(map[string]any)
						if wall == nil {
							wall = map[string]any{}
						}
						cpu, _ := summary["cpuMs"].(map[string]any)
						if cpu == nil {
							cpu = map[string]any{}
						}
						rss, _ := summary["peakRssBytes"].(map[string]any)
						if rss == nil {
							rss = map[string]any{}
						}
						okText := "-"
						if v, exists := summary["ok"]; exists && v != nil {
							okText = jsAnyString(v)
						}
						runsText := jsAnyString(summary["runs"])
						if _, exists := summary["runs"]; !exists {
							runsText = "undefined"
						}
						rssText := "-"
						if v, exists := rss["median"]; exists && v != nil {
							if n, ok := v.(float64); ok {
								rssText = fmt.Sprintf("%.1f", n/1048576)
							}
						}
						r.summaryLog(job, fmt.Sprintf("bench status=%s runs=%s/%s ready_ms med=%s min=%s max=%s wall_ms med=%s cpu_ms med=%s rss_mib med=%s",
							status, okText, runsText,
							fmtMs(marker["median"]), fmtMs(marker["min"]), fmtMs(marker["max"]),
							fmtMs(wall["median"]), fmtMs(cpu["median"]), rssText))
						r.summaryLog(job, "bench-json: "+benchJSON)
					}
				}
			}
		}
	}
	if !benchOk {
		r.summaryLog(job, "bench FAILED or not ok")
	}
	if failed == 0 && benchOk {
		r.summaryLog(job, "startup PASS")
		return 0
	}
	r.summaryLog(job, "startup FAIL")
	return 1
}

func jsAnyString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case float64:
		return jsNumString(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func (r *Runner) resolveScenario(body map[string]any, checkout string) scenarioResult {
	var requested string
	nameVal, nameExists := body["name"]
	if nameExists && nameVal != nil {
		s, ok := nameVal.(string)
		if !ok {
			return scenarioResult{why: "name/path must be a string"}
		}
		requested = s
	} else {
		pathVal, pathExists := body["path"]
		if pathExists && pathVal != nil {
			s, ok := pathVal.(string)
			if !ok {
				return scenarioResult{why: "name/path must be a string"}
			}
			requested = s
		} else {
			requested = "open-edit-save"
		}
	}
	var candidate string
	switch requested {
	case "open-edit-save":
		candidate = filepath.Join(checkout, "scenarios", "open-edit-save.scn")
	case "search-forward":
		candidate = filepath.Join(checkout, "host-wayland", "search-forward.scn")
	default:
		nativeDir, err := filepath.EvalSymlinks(checkout)
		if err != nil {
			return scenarioResult{why: "checkout has no trich directory"}
		}
		if filepath.IsAbs(requested) {
			candidate = requested
		} else {
			candidate = filepath.Join(nativeDir, requested)
		}
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return scenarioResult{why: "scenario not found: " + requested}
		}
		if resolved == nativeDir || !strings.HasPrefix(resolved, nativeDir+string(filepath.Separator)) {
			return scenarioResult{why: "scenario must be under " + nativeDir}
		}
		if !strings.HasSuffix(resolved, ".scn") {
			return scenarioResult{why: "scenario must end in .scn"}
		}
		candidate = resolved
	}
	if _, err := os.Stat(candidate); err != nil {
		return scenarioResult{why: "scenario not found: " + candidate}
	}
	label := filepath.Base(candidate)
	label = strings.TrimSuffix(label, ".scn")
	label = badLabelCharsRe.ReplaceAllString(label, "_")
	return scenarioResult{scenarioPath: candidate, label: label}
}

func (r *Runner) scenarioRun(job *Job, spec scenarioSpec, checkout string) int {
	bin := r.makeHost(job, checkout, spec.build)
	if bin == "" {
		return 1
	}
	work := filepath.Join(job.Dir, "work")
	state := filepath.Join(job.Dir, spec.label+".state")
	frame := filepath.Join(job.Dir, spec.label+".frame")
	trace := filepath.Join(job.Dir, spec.label+".trace")
	ppm := filepath.Join(job.Dir, spec.label+".ppm")
	_ = os.MkdirAll(work, 0755)

	result := r.runProcess(job, []string{
		bin, "--scenario", spec.scenarioPath,
		"--state", state, "--frame", frame, "--trace", trace,
		"--ppm", ppm,
		"--width", strconv.Itoa(spec.width), "--height", strconv.Itoa(spec.height),
	}, processOpts{cwd: work, timeout: 30000 * time.Millisecond})
	outLines := strings.Split(result.Stdout, "\n")
	errLines := strings.Split(result.Stderr, "\n")
	pass := result.Code == 0
	hasPass := false
	for _, line := range outLines {
		if passLineRe.MatchString(line) {
			hasPass = true
			break
		}
	}
	if !hasPass {
		pass = false
		r.summaryLog(job, "check FAILED: missing PASS line")
	}
	for _, line := range outLines {
		if strings.HasPrefix(line, "info warning=frame_wait_timeout") {
			pass = false
			r.summaryLog(job, "check FAILED: frame_wait_timeout")
			break
		}
	}
	missing := []string{}
	for _, s := range scenarioRequiredStages {
		found := false
		for _, line := range errLines {
			if strings.HasPrefix(line, "stage "+s+" ") {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, s)
		}
	}
	if len(missing) > 0 {
		pass = false
		r.summaryLog(job, "check FAILED: missing stages "+strings.Join(missing, ","))
	}
	frameLines := []string{}
	for _, line := range outLines {
		if strings.HasPrefix(line, "info scenario_frame ") {
			frameLines = append(frameLines, line)
		}
	}
	if len(frameLines) == 0 {
		pass = false
		r.summaryLog(job, "check FAILED: no rendered scenario frames")
	}
	hasInk := false
	for _, line := range frameLines {
		if inkPositiveRe.MatchString(line) {
			hasInk = true
			break
		}
	}
	if !hasInk {
		pass = false
		r.summaryLog(job, "check FAILED: rendered frames missing buffer ink")
	}
	finalFrame := ""
	if len(frameLines) > 0 {
		finalFrame = frameLines[len(frameLines)-1]
	}
	finalBufferInk := "0"
	if m := inkCaptureRe.FindStringSubmatch(finalFrame); m != nil {
		finalBufferInk = m[1]
	}
	if inkNum, err := strconv.ParseFloat(finalBufferInk, 64); err != nil || inkNum <= 0 {
		pass = false
		r.summaryLog(job, "check FAILED: final buffer ink is 0")
	}
	scale := parseScale(result.Stdout)
	expectW := spec.width * scale
	expectH := spec.height * scale
	ppmInfo := checkPpm(ppm, &expectW, &expectH)
	if !ppmInfo.ok {
		pass = false
		r.summaryLog(job, "check FAILED: "+ppmInfo.why)
	}
	r.appendLog(job, fmt.Sprintf("$ trich-contract check %s %s %s\n", state, frame, trace))
	contractResult := trichcontract.Check([]string{state, frame, trace})
	for _, line := range contractResult.LogLines() {
		r.appendLog(job, line+"\n")
	}
	if contractResult.ExitCode != 0 {
		pass = false
		r.summaryLog(job, fmt.Sprintf("check FAILED: contract validation exit=%d", contractResult.ExitCode))
	}
	passText := "FAIL"
	if pass {
		passText = "PASS"
	}
	r.summaryLog(job, fmt.Sprintf("scenario %s %s scale=%d final_buffer_ink=%s frames=%d",
		spec.label, passText, scale, finalBufferInk, len(frameLines)))
	r.summaryLog(job, "state: "+state)
	r.summaryLog(job, "frame: "+frame)
	r.summaryLog(job, "trace: "+trace)
	r.summaryLog(job, "work: "+work)
	if len(finalFrame) > 0 {
		r.summaryLog(job, "final-frame: "+strings.TrimSpace(finalFrame))
	}
	r.summaryLog(job, fmt.Sprintf("ppm: %s %sx%s bytes=%d ink=%d",
		ppm, jsNumString(ppmInfo.w), jsNumString(ppmInfo.h), ppmInfo.bytes, ppmInfo.ink))
	if contractResult.ExitCode == 0 {
		r.summaryLog(job, "contracts: ok")
	} else {
		r.summaryLog(job, "contracts: FAILED")
	}
	if pass {
		return 0
	}
	return 1
}

func (r *Runner) renderRun(job *Job, spec renderSpec, checkout string) int {
	bin := r.makeHost(job, checkout, spec.build)
	if bin == "" {
		return 1
	}
	ppm := filepath.Join(job.Dir, "frame.ppm")
	argv := []string{bin, "--exit-after-ready", "--ppm", ppm,
		"--width", strconv.Itoa(spec.width), "--height", strconv.Itoa(spec.height)}
	if spec.hasFile && spec.file != "" {
		argv = append(argv, spec.file)
	} else {
		argv = append(argv, "--text", spec.text)
	}
	result := r.runProcess(job, argv, processOpts{cwd: checkout, timeout: 20000 * time.Millisecond})
	outLines := strings.Split(result.Stdout, "\n")
	_ = strings.Split(result.Stderr, "\n")
	pass := result.Code == 0
	stages := parseStages(result.Stderr)
	ready, hasReady := stages.get("ready")
	if !hasReady {
		pass = false
		r.summaryLog(job, "check FAILED: missing stage ready")
	}
	surfaceLine := ""
	for _, line := range outLines {
		if strings.HasPrefix(line, "info surface=") {
			surfaceLine = strings.TrimSpace(line)
			break
		}
	}
	if surfaceLine == "" {
		pass = false
		r.summaryLog(job, "check FAILED: missing info surface line")
	}
	scale := parseScale(result.Stdout)
	expectW := spec.width * scale
	expectH := spec.height * scale
	ppmInfo := checkPpm(ppm, &expectW, &expectH)
	if !ppmInfo.ok {
		pass = false
		r.summaryLog(job, "check FAILED: "+ppmInfo.why)
	}
	passText := "FAIL"
	if pass {
		passText = "PASS"
	}
	readyMs := "-"
	if hasReady {
		readyMs = fmtMs(ready.Ms)
	}
	r.summaryLog(job, fmt.Sprintf("render %s scale=%d ready_ms=%s", passText, scale, readyMs))
	if surfaceLine != "" {
		r.summaryLog(job, surfaceLine)
	}
	r.summaryLog(job, fmt.Sprintf("ppm: %s %sx%s bytes=%d ink=%d",
		ppm, jsNumString(ppmInfo.w), jsNumString(ppmInfo.h), ppmInfo.bytes, ppmInfo.ink))
	if pass {
		return 0
	}
	return 1
}

func (r *Runner) diskJobs() []jobSummary {
	entries, err := os.ReadDir(r.jobsDir)
	if err != nil {
		return []jobSummary{}
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	list := []jobSummary{}
	for _, name := range names {
		metaPath := filepath.Join(r.jobsDir, name, "meta.json")
		if _, err := os.Stat(metaPath); err != nil {
			continue
		}
		data, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var meta diskMeta
		if err := dec.Decode(&meta); err != nil {
			continue
		}
		list = append(list, jobSummary{
			ID:      meta.ID,
			Label:   meta.Label,
			State:   meta.State,
			Exit:    meta.Exit,
			Started: meta.Started,
			Ended:   meta.Ended,
		})
	}
	return list
}

func (r *Runner) allJobs() []jobSummary {
	order := []string{}
	byID := map[string]jobSummary{}
	add := func(job jobSummary) {
		if _, exists := byID[job.ID]; !exists {
			order = append(order, job.ID)
		}
		byID[job.ID] = job
	}
	for _, job := range r.diskJobs() {
		add(job)
	}
	r.mu.Lock()
	ids := append([]string(nil), r.jobOrder...)
	jobs := make([]*Job, 0, len(ids))
	for _, id := range ids {
		if job, ok := r.jobs[id]; ok {
			jobs = append(jobs, job)
		}
	}
	r.mu.Unlock()
	for _, job := range jobs {
		meta := job.snapshotMeta()
		var exitNum *json.Number
		if meta.Exit != nil {
			n := json.Number(strconv.Itoa(*meta.Exit))
			exitNum = &n
		}
		add(jobSummary{
			ID:      meta.ID,
			Label:   meta.Label,
			State:   meta.State,
			Exit:    exitNum,
			Started: meta.Started,
			Ended:   meta.Ended,
		})
	}
	out := make([]jobSummary, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Started < out[j].Started
	})
	return out
}

func summaryOf(job jobSummary) string {
	end := nowSeconds()
	if job.Ended != nil && *job.Ended != 0 {
		end = *job.Ended
	}
	secs := int(jsRound(end - job.Started))
	note := ""
	if job.Exit != nil {
		note = " exit " + job.Exit.String()
	}
	return fmt.Sprintf("%s %s%s %ds %s", job.ID, job.State, note, secs, job.Label)
}

func statusLine(job jobSummary) string {
	note := ""
	if job.Exit != nil {
		note = " exit " + job.Exit.String()
	}
	return fmt.Sprintf("  %s %s%s %s", job.ID, job.State, note, job.Label)
}

func sendHead(w http.ResponseWriter) {
	h := w.Header()
	h.Set("content-type", "text/plain; charset=utf-8")
	h.Set("cache-control", "no-store")
	h.Set("connection", "close")
	w.WriteHeader(200)
}

func sendLines(w http.ResponseWriter, lines []string) {
	sendHead(w)
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	_, _ = io.WriteString(w, b.String())
}

func sendVerdict(w http.ResponseWriter, lines []string, code int) {
	sendHead(w)
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteString(fmt.Sprintf("exit %d\n", code))
	_, _ = io.WriteString(w, b.String())
}

func (r *Runner) streamJob(w http.ResponseWriter, req *http.Request, job *Job) {
	offset := 0
	sendHead(w)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	readAndWrite := func() bool {
		data, err := os.ReadFile(job.Log)
		if err != nil {
			return false
		}
		if len(data) > offset {
			_, _ = w.Write(data[offset:])
			if flusher != nil {
				flusher.Flush()
			}
			offset = len(data)
		}
		if job.state() == "done" && offset >= len(data) {
			return true
		}
		return false
	}
	if readAndWrite() {
		return
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-req.Context().Done():
			return
		case <-ticker.C:
			if readAndWrite() {
				return
			}
		}
	}
}

func (r *Runner) streamStaticJob(w http.ResponseWriter, logPath string) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		sendLines(w, []string{"no such job"})
		return
	}
	sendHead(w)
	_, _ = w.Write(data)
}

func (r *Runner) badWayland() []string {
	wl := r.waylandState()
	if wl.ok {
		return nil
	}
	return []string{
		"error: this daemon has no Wayland display, so it cannot run the host",
		"start it on the host in the GNOME Wayland session: cd " + r.root + " && ./bin/trich-serve start",
	}
}

func readJSONBody(req *http.Request) (map[string]any, bool) {
	data, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, false
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		text = "{}"
	}
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, false
	}
	if parsed == nil {
		return nil, false
	}
	if m, ok := parsed.(map[string]any); ok {
		return m, true
	}
	return map[string]any{}, true
}

func requestPath(req *http.Request) string {
	raw := req.RequestURI
	if raw == "" {
		raw = req.URL.RequestURI()
	}
	if i := strings.IndexByte(raw, '?'); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.TrimRight(raw, "/")
	if raw == "" {
		return "/"
	}
	return raw
}

func (r *Runner) handle(w http.ResponseWriter, req *http.Request) {
	path := requestPath(req)

	if req.Method == http.MethodGet && path == "/" {
		wl := r.waylandState()
		wayland := "no"
		if wl.ok {
			wayland = "yes"
		}
		display := wl.display
		if display == "" {
			display = "-"
		}
		sendLines(w, []string{fmt.Sprintf("ok pid=%d root=%s wayland=%s display=%s", os.Getpid(), r.root, wayland, display)})
		return
	}

	if req.Method == http.MethodGet && path == "/jobs" {
		list := r.allJobs()
		if len(list) == 0 {
			sendLines(w, []string{"(no jobs)"})
			return
		}
		lines := make([]string, 0, len(list))
		for _, job := range list {
			lines = append(lines, summaryOf(job))
		}
		sendLines(w, lines)
		return
	}

	if req.Method == http.MethodGet && strings.HasPrefix(path, "/job/") {
		id := strings.TrimPrefix(path, "/job/")
		if !jobIDRe.MatchString(id) {
			sendLines(w, []string{"no such job"})
			return
		}
		r.mu.Lock()
		job := r.jobs[id]
		r.mu.Unlock()
		if job != nil {
			r.streamJob(w, req, job)
		} else {
			r.streamStaticJob(w, filepath.Join(r.jobsDir, id, "log"))
		}
		return
	}

	if req.Method == http.MethodPost && path == "/stop" {
		sendLines(w, []string{fmt.Sprintf("stopping pid %d", os.Getpid())})
		go func() {
			time.Sleep(50 * time.Millisecond)
			r.requestStop()
		}()
		return
	}

	if req.Method == http.MethodPost && (path == "/startup" || path == "/scenario" || path == "/render") {
		body, ok := readJSONBody(req)
		if !ok {
			sendVerdict(w, []string{"bad request: body is not JSON"}, 2)
			return
		}
		if why := r.badWayland(); why != nil {
			sendVerdict(w, why, 1)
			return
		}
		checkout := r.resolveCheckout(body)
		if checkout.why != "" {
			sendVerdict(w, []string{"bad request: " + checkout.why}, 2)
			return
		}
		if path == "/startup" {
			runs, okRuns := intField(body, "runs", 5, 1, 50)
			warmup, okWarmup := intField(body, "warmup", 1, 0, 20)
			stages, okStages := intField(body, "stages", 3, 0, 20)
			if !okRuns || !okWarmup || !okStages {
				sendVerdict(w, []string{"bad request: runs 1..50, warmup 0..20, stages 0..20"}, 2)
				return
			}
			build := buildFlag(body)
			label := fmt.Sprintf("startup runs=%d warmup=%d stages=%d", runs, warmup, stages)
			spec := startupSpec{runs: runs, warmup: warmup, stages: stages, build: build}
			job := r.startJob(label,
				[]string{"startup", "--runs", strconv.Itoa(runs), "--warmup", strconv.Itoa(warmup), "--stages", strconv.Itoa(stages)},
				func(j *Job) int { return r.startupRun(j, spec, checkout.path) },
				checkout.path)
			r.streamJob(w, req, job)
			return
		}
		if path == "/scenario" {
			resolved := r.resolveScenario(body, checkout.path)
			if resolved.why != "" {
				sendVerdict(w, []string{"bad request: " + resolved.why}, 2)
				return
			}
			width, okW := intField(body, "width", 800, 64, 4096)
			height, okH := intField(body, "height", 320, 32, 4096)
			if !okW || !okH {
				sendVerdict(w, []string{"bad request: width 64..4096, height 32..4096"}, 2)
				return
			}
			build := buildFlag(body)
			label := "scenario " + resolved.label
			spec := scenarioSpec{
				scenarioPath: resolved.scenarioPath,
				label:        resolved.label,
				width:        width,
				height:       height,
				build:        build,
			}
			job := r.startJob(label,
				[]string{"scenario", resolved.label},
				func(j *Job) int { return r.scenarioRun(j, spec, checkout.path) },
				checkout.path)
			r.streamJob(w, req, job)
			return
		}
		// /render
		spec := renderSpec{width: 800, height: 200, build: buildFlag(body)}
		label := ""
		fileVal, fileExists := body["file"]
		textVal, textExists := body["text"]
		if fileExists && fileVal != nil {
			fileStr, ok := fileVal.(string)
			if !ok {
				sendVerdict(w, []string{"bad request: file must be a string"}, 2)
				return
			}
			candidate := fileStr
			if !filepath.IsAbs(fileStr) {
				candidate = filepath.Join(checkout.path, fileStr)
			}
			resolved, err := filepath.EvalSymlinks(candidate)
			if err != nil {
				sendVerdict(w, []string{"bad request: file not found: " + fileStr}, 2)
				return
			}
			if !isUnder(resolved, r.allowedRoots()) {
				sendVerdict(w, []string{"bad request: file must be under " + r.root + " or " + r.worktreeRoot}, 2)
				return
			}
			st, err := os.Stat(resolved)
			if err != nil {
				sendVerdict(w, []string{"bad request: cannot stat file"}, 2)
				return
			}
			if !st.Mode().IsRegular() || st.Size() > 2*1024*1024 {
				sendVerdict(w, []string{"bad request: file must be a regular file <= 2 MiB"}, 2)
				return
			}
			spec.hasFile = true
			spec.file = resolved
			label = "render file " + filepath.Base(resolved)
		} else if textExists && textVal != nil {
			textStr, ok := textVal.(string)
			if !ok || utf16Len(textStr) > 16384 || strings.IndexByte(textStr, 0) >= 0 {
				sendVerdict(w, []string{"bad request: text must be a string <= 16384 chars without NUL"}, 2)
				return
			}
			spec.text = textStr
			label = "render text"
		} else {
			sendVerdict(w, []string{"bad request: /render needs file or text"}, 2)
			return
		}
		width, okW := intField(body, "width", 800, 64, 4096)
		height, okH := intField(body, "height", 200, 32, 4096)
		if !okW || !okH {
			sendVerdict(w, []string{"bad request: width 64..4096, height 32..4096"}, 2)
			return
		}
		spec.width = width
		spec.height = height
		argv := []string{"render", "--text"}
		if spec.hasFile {
			argv = []string{"render", "--file", spec.file}
		}
		job := r.startJob(label, argv,
			func(j *Job) int { return r.renderRun(j, spec, checkout.path) },
			checkout.path)
		r.streamJob(w, req, job)
		return
	}

	sendVerdict(w, []string{"not found: " + req.Method + " " + path}, 2)
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func unixClient(sock string) *http.Client {
	tr := &http.Transport{
		DisableKeepAlives: true,
		Dial: func(network, addr string) (net.Conn, error) {
			return net.DialTimeout("unix", sock, 2*time.Second)
		},
	}
	return &http.Client{Transport: tr, Timeout: 2 * time.Second}
}

func (r *Runner) probe() *probeInfo {
	client := unixClient(r.sock)
	resp, err := client.Get("http://localhost/")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}
	text := strings.TrimSuffix(string(data), "\n")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		m := probeLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		pid, _ := strconv.Atoi(m[1])
		display := m[4]
		if display == "-" {
			display = ""
		}
		return &probeInfo{pid: pid, root: m[2], wayland: m[3], display: display}
	}
	return &probeInfo{root: "", wayland: "unknown", display: ""}
}

func (r *Runner) postStop() {
	client := unixClient(r.sock)
	req, err := http.NewRequest(http.MethodPost, "http://localhost/stop", strings.NewReader("{}"))
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

func (r *Runner) startDetached() (string, int) {
	if info := r.probe(); info != nil && info.pid > 0 {
		return fmt.Sprintf("already running, pid %d, wayland=%s", info.pid, info.wayland), 0
	}
	if _, err := os.Stat(r.sock); err == nil {
		_ = os.Remove(r.sock)
	}
	wl := r.waylandState()
	note := ""
	if !wl.ok {
		note = " (no Wayland display in this shell: jobs will be refused; start it from your GNOME Wayland session on the host)"
	}
	logFile, err := os.OpenFile(r.logfile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0666)
	if err != nil {
		return "failed to start (see " + r.logfile + ")", 1
	}
	exe, err := os.Executable()
	if err != nil {
		_ = logFile.Close()
		return "failed to start (see " + r.logfile + ")", 1
	}
	if real, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = real
	}
	cmd := exec.Command(exe, "_serve")
	cmd.Dir = r.root
	cmd.Env = r.envList
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return "failed to start (see " + r.logfile + ")", 1
	}
	_ = logFile.Close()
	_ = cmd.Process.Release()
	for tries := 0; tries < 50; tries++ {
		time.Sleep(100 * time.Millisecond)
		info := r.probe()
		if info != nil && info.pid > 0 {
			line := fmt.Sprintf("started, pid %d, socket %s, wayland=%s", info.pid, r.sock, info.wayland)
			if info.display != "" {
				line += " display=" + info.display
			}
			line += note
			return line, 0
		}
	}
	return "failed to start (see " + r.logfile + ")", 1
}

func (r *Runner) runServer(detached bool) int {
	_ = os.MkdirAll(r.jobsDir, 0755)
	_ = os.Chmod(r.state, 0700)
	if detached {
		_ = os.WriteFile(r.pidfile, []byte(strconv.Itoa(os.Getpid())), 0666)
	} else {
		if _, err := os.Stat(r.pidfile); err == nil {
			_ = os.Remove(r.pidfile)
		}
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if hj, ok := w.(http.Hijacker); ok {
					if conn, _, err := hj.Hijack(); err == nil {
						_ = conn.Close()
					}
				}
			}
		}()
		r.handle(w, req)
	})
	server := &http.Server{Handler: handler}

	listener, err := net.Listen("unix", r.sock)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			if _, serr := os.Stat(r.sock); serr == nil {
				info := r.probe()
				if info != nil && info.pid > 0 {
					fmt.Fprintf(r.stdout, "already running, pid %d, wayland=%s\n", info.pid, info.wayland)
					return 0
				}
				_ = os.Remove(r.sock)
				listener, err = net.Listen("unix", r.sock)
			}
		}
		if err != nil {
			fmt.Fprintf(r.stdout, "trich-serve: %s\n", err.Error())
			return 1
		}
	}
	_ = os.Chmod(r.sock, 0600)
	wl := r.waylandState()
	wayland := "no"
	if wl.ok {
		wayland = "yes"
	}
	display := wl.display
	if display == "" {
		display = "-"
	}
	fmt.Fprintf(r.stdout, "trich-serve listening on %s (pid %d, root %s, wayland=%s, display=%s)\n",
		r.sock, os.Getpid(), r.root, wayland, display)

	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = server.Serve(listener)
	}()

	<-r.stopCh
	r.mu.Lock()
	active := r.active
	r.mu.Unlock()
	if active != nil {
		r.killGroup(active, syscall.SIGTERM)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	shutdownOK := server.Shutdown(ctx) == nil
	if shutdownOK {
		_ = os.Remove(r.sock)
		if detached {
			_ = os.Remove(r.pidfile)
		}
	} else {
		_ = server.Close()
		<-serveDone
	}
	return 0
}

func (r *Runner) status() (string, int) {
	info := r.probe()
	var line string
	if info != nil && info.pid > 0 {
		display := info.display
		if display == "" {
			display = "-"
		}
		line = fmt.Sprintf("running, pid %d, wayland=%s, display=%s, root=%s",
			info.pid, info.wayland, display, info.root)
	} else {
		line = "not running (the user starts it on the host in a GNOME Wayland terminal: cd " + r.root + " && ./bin/trich-serve start)"
	}
	code := 1
	if info != nil && info.pid > 0 {
		code = 0
	}
	return line, code
}

// Main runs the trich-serve CLI and returns the process exit code.
func Main(argv []string, environ []string, stdout, stderr io.Writer) int {
	r := newRunner(argv, environ, stdout, stderr)
	_ = os.MkdirAll(r.state, 0755)
	cmd := "foreground"
	if len(argv) > 1 && argv[1] != "" {
		cmd = argv[1]
	}
	switch cmd {
	case "foreground", "_serve":
		sigCh := make(chan os.Signal, 2)
		signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
		go func() {
			<-sigCh
			r.requestStop()
		}()
		return r.runServer(cmd == "_serve")

	case "start":
		line, code := r.startDetached()
		fmt.Fprintln(stdout, line)
		return code

	case "stop":
		info := r.probe()
		if info == nil || info.pid == 0 {
			_ = os.Remove(r.sock)
			_ = os.Remove(r.pidfile)
			fmt.Fprintln(stdout, "not running")
			return 0
		}
		r.postStop()
		for tries := 0; tries < 50; tries++ {
			time.Sleep(100 * time.Millisecond)
			if r.probe() == nil {
				fmt.Fprintln(stdout, "stopped")
				return 0
			}
		}
		fmt.Fprintf(stdout, "still running, pid %d: stop it where it was started\n", info.pid)
		return 1

	case "status":
		line, code := r.status()
		fmt.Fprintln(stdout, line)
		if _, err := os.Stat(r.jobsDir); err == nil {
			for _, job := range r.diskJobs() {
				fmt.Fprintln(stdout, statusLine(job))
			}
		}
		return code

	case "logs":
		id := ""
		haveID := len(argv) > 2
		if haveID {
			id = argv[2]
		} else {
			entries, err := os.ReadDir(r.jobsDir)
			if err != nil || len(entries) == 0 {
				fmt.Fprintln(stdout, "no jobs")
				return 1
			}
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			sort.Strings(names)
			id = names[len(names)-1]
		}
		if !jobIDRe.MatchString(id) {
			fmt.Fprintln(stdout, "no such job: "+id)
			return 1
		}
		path := filepath.Join(r.jobsDir, id, "log")
		if _, err := os.Stat(path); err != nil {
			fmt.Fprintln(stdout, "no such job: "+id)
			return 1
		}
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(stdout, "no such job: "+id)
			return 1
		}
		_, _ = stdout.Write(data)
		return 0

	default:
		fmt.Fprintln(stdout, "usage: trich-serve start|stop|status|logs [ID]|foreground")
		return 1
	}
}
