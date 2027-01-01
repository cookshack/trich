package benchstartup

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Go port of bench/bench.mjs startup mode (`startup --target native --bin BIN
// --runs N --warmup W --json PATH`) for the in-process trich-serve startup
// job. bench/bench.mjs remains the parity reference/oracle.

const (
	DefaultMarker   = `^(READY(\s|$)|stage ready )`
	DefaultTimeout  = 15000
	DefaultSampleMs = 50
	DefaultNice     = 10
	pageSize        = 4096
	clockTicks      = 100
)

type Options struct {
	Bin       string
	Root      string
	Runs      int
	Warmup    int
	TimeoutMs int
	SampleMs  int
	Nice      int
	Env       []string
	Marker    string
	StopOn    string
	Args      []string
	Name      string
	Target    string
}

func DefaultOptions(bin, root string) Options {
	return Options{
		Bin:       bin,
		Root:      root,
		Runs:      5,
		Warmup:    1,
		TimeoutMs: DefaultTimeout,
		SampleMs:  DefaultSampleMs,
		Nice:      DefaultNice,
		Marker:    DefaultMarker,
		StopOn:    "",
		Args:      []string{"--exit-after-ready"},
		Name:      "native-cold",
		Target:    "native-cold",
	}
}

type Stats struct {
	Min    *float64 `json:"min"`
	Median *float64 `json:"median"`
	Max    *float64 `json:"max"`
	N      int      `json:"n"`
}

type Summary struct {
	Runs         int    `json:"runs"`
	OK           int    `json:"ok"`
	Failed       int    `json:"failed"`
	WallMs       *Stats `json:"wallMs"`
	MarkerMs     *Stats `json:"markerMs"`
	CpuMs        *Stats `json:"cpuMs"`
	PeakRssBytes *Stats `json:"peakRssBytes"`
}

type RunRecord struct {
	Status       string   `json:"status"`
	OK           int      `json:"ok"`
	Error        *string  `json:"error"`
	ExitCode     *int     `json:"exitCode"`
	Signal       *string  `json:"signal"`
	TimedOut     int      `json:"timedOut"`
	StopReason   string   `json:"stopReason"`
	WallMs       *float64 `json:"wallMs"`
	MarkerMs     *float64 `json:"markerMs"`
	StopMs       *float64 `json:"stopMs"`
	CpuMs        *float64 `json:"cpuMs"`
	CpuPct       *float64 `json:"cpuPct"`
	PeakRssBytes int64    `json:"peakRssBytes"`
	PeakRssMiB   *float64 `json:"peakRssMiB"`
	LineCount    int      `json:"lineCount"`
	Tail         []string `json:"tail,omitempty"`
	Warmup       int      `json:"warmup"`
}

type Labels struct {
	MarkerMs string `json:"markerMs"`
}

type Config struct {
	Marker string   `json:"marker"`
	Args   []string `json:"args"`
	Binary string   `json:"binary"`
}

type Meta struct {
	Timestamp      string    `json:"timestamp"`
	Hostname       string    `json:"hostname"`
	Platform       string    `json:"platform"`
	Release        string    `json:"release"`
	Arch           string    `json:"arch"`
	CPUs           int       `json:"cpus"`
	CpuModel       *string   `json:"cpuModel"`
	MemTotalBytes  *int64    `json:"memTotalBytes"`
	LoadavgAtStart []float64 `json:"loadavgAtStart"`
	Node           string    `json:"node"`
	Display        string    `json:"display"`
	Wayland        string    `json:"wayland"`
	HeadlessOzone  int       `json:"headlessOzone"`
	GitHead        *string   `json:"gitHead"`
	GitStatus      *string   `json:"gitStatus"`
}

type Result struct {
	Name    string      `json:"name"`
	Target  string      `json:"target"`
	Status  string      `json:"status"`
	Labels  Labels      `json:"labels"`
	Summary Summary     `json:"summary"`
	Runs    []RunRecord `json:"runs"`
	Reason  string      `json:"reason,omitempty"`
	Config  *Config     `json:"config"`
	Meta    *Meta       `json:"meta"`
}

func jsRound(v float64) float64 {
	return math.Floor(v + 0.5)
}

func roundTo(v float64, digits int) float64 {
	scale := math.Pow(10, float64(digits))
	return jsRound(v*scale) / scale
}

func msValue(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	out := roundTo(v, 1)
	return &out
}

func mibValue(bytes float64) *float64 {
	if math.IsNaN(bytes) || math.IsInf(bytes, 0) {
		return nil
	}
	out := roundTo(bytes/1048576, 1)
	return &out
}

func statsOf(values []float64) *Stats {
	nums := make([]float64, 0, len(values))
	for _, v := range values {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			nums = append(nums, v)
		}
	}
	if len(nums) == 0 {
		return nil
	}
	// Sort ascending (insertion sort is fine for small run counts; use sort).
	for i := 1; i < len(nums); i++ {
		for j := i; j > 0 && nums[j] < nums[j-1]; j-- {
			nums[j], nums[j-1] = nums[j-1], nums[j]
		}
	}
	mid := len(nums) / 2
	var med float64
	if len(nums)%2 == 0 {
		med = (nums[mid-1] + nums[mid]) / 2
	} else {
		med = nums[mid]
	}
	return &Stats{
		Min:    msValue(nums[0]),
		Median: msValue(med),
		Max:    msValue(nums[len(nums)-1]),
		N:      len(nums),
	}
}

func summarizeRuns(runs []RunRecord) Summary {
	okRuns := make([]RunRecord, 0, len(runs))
	for _, r := range runs {
		if r.OK != 0 {
			okRuns = append(okRuns, r)
		}
	}
	summary := Summary{Runs: len(runs), OK: len(okRuns), Failed: len(runs) - len(okRuns)}
	collect := func(get func(RunRecord) *float64) *Stats {
		values := make([]float64, 0, len(okRuns))
		for _, r := range okRuns {
			if v := get(r); v != nil {
				values = append(values, *v)
			}
		}
		return statsOf(values)
	}
	summary.WallMs = collect(func(r RunRecord) *float64 { return r.WallMs })
	summary.MarkerMs = collect(func(r RunRecord) *float64 { return r.MarkerMs })
	summary.CpuMs = collect(func(r RunRecord) *float64 { return r.CpuMs })
	summary.PeakRssBytes = collect(func(r RunRecord) *float64 {
		v := float64(r.PeakRssBytes)
		return &v
	})
	return summary
}

// ExitCode mirrors bench.mjs's process exit status: failed -> 1, blocked -> 2,
// otherwise 0 (partial still exits 0, though status is not "ok").
func ExitCode(result *Result) int {
	if result.Status == "failed" {
		return 1
	}
	if result.Status == "blocked" {
		return 2
	}
	return 0
}

// EncodeJSON matches JSON.stringify(result, null, 2) + '\n'.
func EncodeJSON(result *Result) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func WriteJSON(path string, result *Result) error {
	data, err := EncodeJSON(result)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0666)
}

// FormatResult renders the human-readable result summary like bench.mjs
// printResult (the native-cold subset used by trich-serve jobs).
func FormatResult(result *Result) string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(result.Name)
	if result.Target != "" {
		b.WriteString(" [")
		b.WriteString(result.Target)
		b.WriteString("]")
	}
	b.WriteString("\n")
	runsText := "-"
	if result.Summary.Runs != 0 || result.Summary.OK != 0 || result.Status != "" {
		// summary is always present for startupNative results
		runsText = strconv.Itoa(result.Summary.OK) + "/" + strconv.Itoa(result.Summary.Runs)
	}
	b.WriteString("  status: " + result.Status + "  runs: " + runsText)
	if result.Reason != "" {
		b.WriteString("  reason: " + result.Reason)
	}
	b.WriteString("\n")
	type row struct{ label, median, min, max string }
	rows := []row{}
	addStat := func(label string, s *Stats, field string) {
		if s == nil {
			return
		}
		format := func(v *float64) string {
			if v == nil {
				return "-"
			}
			if field == "peakRssBytes" {
				m := mibValue(*v)
				if m == nil {
					return "-"
				}
				return jsNumber(*m) + " MiB"
			}
			return jsNumber(*v) + " ms"
		}
		rows = append(rows, row{label, format(s.Median), format(s.Min), format(s.Max)})
	}
	addStat("ready ms", result.Summary.MarkerMs, "markerMs")
	addStat("wall ms", result.Summary.WallMs, "wallMs")
	addStat("cpu ms", result.Summary.CpuMs, "cpuMs")
	addStat("peak RSS", result.Summary.PeakRssBytes, "peakRssBytes")
	if len(rows) > 0 {
		b.WriteString("  " + padEnd("metric", 14) + padStart("median", 12) + padStart("min", 12) + padStart("max", 12) + "\n")
		for _, r := range rows {
			b.WriteString("  " + padEnd(r.label, 14) + padStart(r.median, 12) + padStart(r.min, 12) + padStart(r.max, 12) + "\n")
		}
	}
	return b.String()
}

func padEnd(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}

func padStart(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return strings.Repeat(" ", width-len(s)) + s
}

func jsNumber(v float64) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	if v == math.Trunc(v) {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

type procInfo struct {
	pid      int
	ppid     int
	pgrp     int
	utime    float64
	stime    float64
	rssBytes float64
}

type cpuState struct {
	seenCpu      map[int]float64
	peakRssBytes float64
	lastRssBytes float64
}

type lineLog struct {
	stream string
	text   string
}

type readSpec struct {
	command  string
	args     []string
	cwd      string
	env      []string
	timeout  int
	sampleMs int
	nice     int
	markerRe *regexp.Regexp
	stopRe   *regexp.Regexp
}

type runState struct {
	spec readSpec

	mu         sync.Mutex
	start      time.Time
	pid        int
	stopping   bool
	stopReason string
	timedOut   bool
	markerRaw  float64
	markerSeen bool
	stopRaw    float64
	stopSeen   bool
	cpu        cpuState
	lines      []lineLog
	lineCount  int
	spawnError string
	termTimer  *time.Timer
	finished   bool
	done       chan struct{}
	doneOnce   sync.Once
}

func newRunState(spec readSpec) *runState {
	return &runState{
		spec:  spec,
		start: time.Now(),
		cpu:   cpuState{seenCpu: map[int]float64{}},
		lines: []lineLog{},
		done:  make(chan struct{}),
	}
}

func (r *runState) elapsedMs() float64 {
	return float64(time.Since(r.start).Nanoseconds()) / 1e6
}

func (r *runState) closeDone() {
	r.doneOnce.Do(func() { close(r.done) })
}

func readCpuStatPID(pid int) (procInfo, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procInfo{}, false
	}
	text := string(data)
	closeIdx := strings.LastIndexByte(text, ')')
	if closeIdx < 0 {
		return procInfo{}, false
	}
	fields := strings.Fields(text[closeIdx+1:])
	if len(fields) < 22 {
		return procInfo{}, false
	}
	parseInt := func(s string) (int, bool) {
		v, err := strconv.Atoi(s)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	parseFloat := func(s string) (float64, bool) {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	ppid, ok1 := parseInt(fields[1])
	pgrp, ok2 := parseInt(fields[2])
	utime, ok3 := parseFloat(fields[11])
	stime, ok4 := parseFloat(fields[12])
	rssPages, ok5 := parseFloat(fields[21])
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		return procInfo{}, false
	}
	return procInfo{
		pid:      pid,
		ppid:     ppid,
		pgrp:     pgrp,
		utime:    utime,
		stime:    stime,
		rssBytes: rssPages * pageSize,
	}, true
}

func scanProcs() map[int]procInfo {
	out := map[int]procInfo{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "" {
			continue
		}
		allDigits := true
		for i := 0; i < len(name); i++ {
			if name[i] < '0' || name[i] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		if info, ok := readCpuStatPID(pid); ok {
			out[pid] = info
		}
	}
	return out
}

func treeForRoot(rootPid int, procs map[int]procInfo) map[int]bool {
	tree := map[int]bool{}
	if _, ok := procs[rootPid]; ok {
		tree[rootPid] = true
	}
	for pid, p := range procs {
		if p.pgrp == rootPid {
			tree[pid] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for pid, p := range procs {
			if !tree[pid] && tree[p.ppid] {
				tree[pid] = true
				changed = true
			}
		}
	}
	return tree
}

func sampleRoot(rootPid int, procs map[int]procInfo, state *cpuState) float64 {
	tree := treeForRoot(rootPid, procs)
	rss := 0.0
	for pid := range tree {
		p, ok := procs[pid]
		if !ok {
			continue
		}
		ticks := p.utime + p.stime
		rss += p.rssBytes
		if prev, exists := state.seenCpu[pid]; !exists || prev < ticks {
			state.seenCpu[pid] = ticks
		}
	}
	if rss > state.peakRssBytes {
		state.peakRssBytes = rss
	}
	state.lastRssBytes = rss
	return rss
}

func (r *runState) sampleNow() {
	r.mu.Lock()
	pid := r.pid
	r.mu.Unlock()
	if pid == 0 {
		return
	}
	procs := scanProcs()
	r.mu.Lock()
	if r.pid == pid {
		sampleRoot(pid, procs, &r.cpu)
	}
	r.mu.Unlock()
}

func killGroup(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}
	if err := syscall.Kill(-pid, sig); err != nil {
		_ = syscall.Kill(pid, sig)
	}
}

func (r *runState) stopGroup() {
	r.mu.Lock()
	if r.stopping || r.pid == 0 {
		r.mu.Unlock()
		return
	}
	r.stopping = true
	reason := r.stopReason
	pid := r.pid
	r.mu.Unlock()
	r.sampleNow()
	if reason == "timeout" {
		killGroup(pid, syscall.SIGTERM)
		timer := time.AfterFunc(300*time.Millisecond, func() {
			killGroup(pid, syscall.SIGKILL)
		})
		r.mu.Lock()
		if !r.finished {
			r.termTimer = timer
		} else {
			timer.Stop()
		}
		r.mu.Unlock()
	} else {
		killGroup(pid, syscall.SIGKILL)
	}
}

func (r *runState) addLine(stream, text string) {
	r.mu.Lock()
	elapsed := r.elapsedMs()
	r.lineCount++
	if len(r.lines) < 500 {
		r.lines = append(r.lines, lineLog{stream: stream, text: text})
	}
	markerMatch := false
	if r.spec.markerRe != nil && !r.markerSeen && r.spec.markerRe.MatchString(text) {
		r.markerRaw = elapsed
		r.markerSeen = true
		markerMatch = true
	}
	_ = markerMatch
	stopMatch := r.spec.stopRe != nil && r.spec.stopRe.MatchString(text)
	if stopMatch {
		if !r.stopSeen {
			r.stopRaw = elapsed
			r.stopSeen = true
			r.stopReason = "marker"
		}
	}
	r.mu.Unlock()
	if stopMatch {
		r.stopGroup()
	}
}

func (r *runState) readStream(rd io.Reader, stream string, wg *sync.WaitGroup) {
	defer wg.Done()
	var pending []byte
	buf := make([]byte, 8192)
	add := func(line []byte) {
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		r.addLine(stream, string(line))
	}
	for {
		n, err := rd.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			for {
				idx := bytes.IndexByte(pending, '\n')
				if idx < 0 {
					break
				}
				line := pending[:idx]
				pending = pending[idx+1:]
				add(line)
			}
		}
		if err != nil {
			break
		}
	}
	if len(pending) > 0 {
		add(pending)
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

func codeText(code *int) string {
	if code == nil {
		return "null"
	}
	return strconv.Itoa(*code)
}

func signalText(sig *string) string {
	if sig == nil {
		return "null"
	}
	return *sig
}

func (r *runState) settle(code *int, signal *string) RunRecord {
	r.mu.Lock()
	r.finished = true
	if r.termTimer != nil {
		r.termTimer.Stop()
		r.termTimer = nil
	}
	wallRaw := r.elapsedMs()
	timedOut := r.timedOut
	stopReason := r.stopReason
	markerSeen, markerRaw := r.markerSeen, r.markerRaw
	stopSeen, stopRaw := r.stopSeen, r.stopRaw
	spawnError := r.spawnError
	lineCount := r.lineCount
	lines := append([]lineLog(nil), r.lines...)
	ticks := 0.0
	for _, v := range r.cpu.seenCpu {
		ticks += v
	}
	cpuRaw := ticks * 1000 / clockTicks
	peak := r.cpu.peakRssBytes
	r.mu.Unlock()
	r.closeDone()

	wallMs := msValue(wallRaw)
	var markerMs, stopMs *float64
	if markerSeen {
		markerMs = msValue(markerRaw)
	}
	if stopSeen {
		stopMs = msValue(stopRaw)
	}
	cpuMs := msValue(cpuRaw)
	peakBytes := int64(math.Round(peak))
	peakMiB := mibValue(peak)

	requireMarker := r.spec.markerRe != nil || r.spec.stopRe != nil
	markerMatched := markerSeen || stopSeen
	stopMatched := r.spec.stopRe == nil || stopSeen

	ok := true
	errorText := ""
	if spawnError != "" {
		ok = false
		errorText = "spawn failed: " + spawnError
	} else if timedOut {
		ok = false
		errorText = "timeout after " + strconv.Itoa(r.spec.timeout) + "ms"
	} else if requireMarker && !markerMatched {
		ok = false
		errorText = "marker not seen before exit (code=" + codeText(code) + ", signal=" + signalText(signal) + ")"
	} else if requireMarker && !stopMatched {
		ok = false
		errorText = "stop marker not seen before exit (code=" + codeText(code) + ", signal=" + signalText(signal) + ")"
	} else if !requireMarker && (code == nil || *code != 0) {
		ok = false
		errorText = "exit code " + codeText(code)
	}

	var cpuPct *float64
	ref := 0.0
	if markerMs != nil && *markerMs != 0 {
		ref = *markerMs
	} else if wallMs != nil {
		ref = *wallMs
	}
	if ref > 0 && cpuMs != nil {
		v := roundTo(*cpuMs/ref*100, 1)
		cpuPct = &v
	}

	record := RunRecord{
		Status:       "ok",
		OK:           1,
		Error:        nil,
		ExitCode:     code,
		Signal:       signal,
		TimedOut:     0,
		StopReason:   "exit",
		WallMs:       wallMs,
		MarkerMs:     markerMs,
		StopMs:       stopMs,
		CpuMs:        cpuMs,
		CpuPct:       cpuPct,
		PeakRssBytes: peakBytes,
		PeakRssMiB:   peakMiB,
		LineCount:    lineCount,
	}
	if stopReason != "" {
		record.StopReason = stopReason
	}
	if timedOut {
		record.TimedOut = 1
	}
	if !ok {
		record.Status = "failed"
		record.OK = 0
		errText := errorText
		record.Error = &errText
		tail := []string{}
		startIdx := len(lines) - 12
		if startIdx < 0 {
			startIdx = 0
		}
		for _, line := range lines[startIdx:] {
			tail = append(tail, line.text)
		}
		record.Tail = tail
	}
	return record
}

func spawnErrorMessage(command string, err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "spawn " + command + " ENOENT"
	}
	if errors.Is(err, fs.ErrPermission) {
		return "spawn " + command + " EACCES"
	}
	return err.Error()
}

func (r *runState) runOnce() RunRecord {
	cmd := exec.Command(r.spec.command, r.spec.args...)
	if r.spec.cwd != "" {
		cmd.Dir = r.spec.cwd
	}
	cmd.Env = r.spec.env
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		r.spawnError = spawnErrorMessage(r.spec.command, err)
		return r.settle(nil, nil)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		r.spawnError = spawnErrorMessage(r.spec.command, err)
		return r.settle(nil, nil)
	}
	r.start = time.Now()
	if err := cmd.Start(); err != nil {
		r.spawnError = spawnErrorMessage(r.spec.command, err)
		return r.settle(nil, nil)
	}
	pid := cmd.Process.Pid
	r.mu.Lock()
	r.pid = pid
	r.mu.Unlock()
	if r.spec.nice > 0 {
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, r.spec.nice)
	}

	timeoutTimer := time.AfterFunc(time.Duration(r.spec.timeout)*time.Millisecond, func() {
		r.mu.Lock()
		if r.finished {
			r.mu.Unlock()
			return
		}
		r.timedOut = true
		if r.stopReason == "" {
			r.stopReason = "timeout"
		}
		r.mu.Unlock()
		r.stopGroup()
	})

	go func() {
		r.sampleNow()
		ticker := time.NewTicker(time.Duration(r.spec.sampleMs) * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-r.done:
				return
			case <-ticker.C:
				r.sampleNow()
			}
		}
	}()

	var wg sync.WaitGroup
	wg.Add(2)
	go r.readStream(stdoutPipe, "stdout", &wg)
	go r.readStream(stderrPipe, "stderr", &wg)
	wg.Wait()
	_ = cmd.Wait()
	timeoutTimer.Stop()

	// On any intentional stop (marker/timeout), ensure descendants in the
	// process group are gone before settling, matching bench.mjs close handler.
	r.mu.Lock()
	stopReason := r.stopReason
	r.mu.Unlock()
	if stopReason != "" {
		killGroup(pid, syscall.SIGKILL)
	}

	var code *int
	var signal *string
	if cmd.ProcessState != nil {
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			name := signalName(ws.Signal())
			signal = &name
		} else if ec := cmd.ProcessState.ExitCode(); ec >= 0 {
			v := ec
			code = &v
		}
	}
	return r.settle(code, signal)
}

func compileRegex(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	return regexp.Compile(pattern)
}

// Run executes the startup benchmark in-process and returns a bench.mjs-shaped
// result object ready to write as bench.json.
func Run(opts Options) *Result {
	if opts.Bin == "" {
		opts.Bin = ""
	}
	if opts.Name == "" {
		opts.Name = "native-cold"
	}
	if opts.Target == "" {
		opts.Target = "native-cold"
	}
	if opts.Runs <= 0 {
		opts.Runs = 5
	}
	if opts.TimeoutMs <= 0 {
		opts.TimeoutMs = DefaultTimeout
	}
	if opts.SampleMs <= 0 {
		opts.SampleMs = DefaultSampleMs
	}
	if opts.Marker == "" {
		opts.Marker = DefaultMarker
	}
	if opts.Args == nil {
		opts.Args = []string{"--exit-after-ready"}
	}
	if opts.Env == nil {
		opts.Env = os.Environ()
	}
	stopOn := opts.StopOn
	if stopOn == "" {
		stopOn = opts.Marker
	}
	markerRe, _ := compileRegex(opts.Marker)
	stopRe, _ := compileRegex(stopOn)
	spec := readSpec{
		command:  opts.Bin,
		args:     append([]string(nil), opts.Args...),
		cwd:      opts.Root,
		env:      opts.Env,
		timeout:  opts.TimeoutMs,
		sampleMs: opts.SampleMs,
		nice:     opts.Nice,
		markerRe: markerRe,
		stopRe:   stopRe,
	}

	runs := []RunRecord{}
	total := opts.Warmup + opts.Runs
	for i := 0; i < total; i++ {
		warmup := i < opts.Warmup
		state := newRunState(spec)
		record := state.runOnce()
		if warmup {
			record.Warmup = 1
		} else {
			record.Warmup = 0
			runs = append(runs, record)
		}
	}
	result := &Result{
		Name:    opts.Name,
		Target:  opts.Target,
		Status:  "ok",
		Labels:  Labels{MarkerMs: "ready ms"},
		Summary: summarizeRuns(runs),
		Runs:    runs,
	}
	if len(runs) == 0 {
		result.Status = "failed"
		result.Reason = "no runs"
	} else if result.Summary.OK == 0 {
		result.Status = "failed"
		if runs[0].Error != nil && *runs[0].Error != "" {
			result.Reason = *runs[0].Error
		} else {
			result.Reason = "all runs failed"
		}
	} else if result.Summary.Failed > 0 {
		result.Status = "partial"
		result.Reason = strconv.Itoa(result.Summary.Failed) + " run(s) failed"
	}
	result.Config = &Config{Marker: opts.Marker, Args: append([]string(nil), opts.Args...), Binary: opts.Bin}
	result.Meta = buildMeta(opts.Env)
	return result
}

func envMapOf(env []string) map[string]string {
	m := map[string]string{}
	for _, entry := range env {
		if i := strings.IndexByte(entry, '='); i >= 0 {
			m[entry[:i]] = entry[i+1:]
		}
	}
	return m
}

func buildMeta(env []string) *Meta {
	envMap := envMapOf(env)
	now := time.Now().UTC()
	hostname, _ := os.Hostname()
	release := ""
	if data, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		release = strings.TrimSpace(string(data))
	}
	var cpuModel *string
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(data)))
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "model name") {
				if idx := strings.IndexByte(line, ':'); idx >= 0 {
					v := strings.TrimSpace(line[idx+1:])
					cpuModel = &v
				}
				break
			}
		}
	}
	var memTotal *int64
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		re := regexp.MustCompile(`(?m)^MemTotal:\s+(\d+) kB`)
		if m := re.FindStringSubmatch(string(data)); m != nil {
			if kb, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				v := kb * 1024
				memTotal = &v
			}
		}
	}
	loadavg := []float64{0, 0, 0}
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		for i := 0; i < 3 && i < len(fields); i++ {
			if v, err := strconv.ParseFloat(fields[i], 64); err == nil {
				loadavg[i] = roundTo(v, 2)
			}
		}
	}
	platform := runtime.GOOS
	switch platform {
	case "windows":
		platform = "win32"
	}
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x64"
	case "386":
		arch = "ia32"
	}
	display := "unset"
	if envMap["DISPLAY"] != "" {
		display = "set"
	}
	wayland := "unset"
	if envMap["WAYLAND_DISPLAY"] != "" {
		wayland = "set"
	}
	headless := 0
	if display == "unset" && wayland == "unset" {
		headless = 1
	}
	return &Meta{
		Timestamp:      now.Format("2006-01-02T15:04:05.000Z"),
		Hostname:       hostname,
		Platform:       platform,
		Release:        release,
		Arch:           arch,
		CPUs:           runtime.NumCPU(),
		CpuModel:       cpuModel,
		MemTotalBytes:  memTotal,
		LoadavgAtStart: loadavg,
		Node:           runtime.Version(),
		Display:        display,
		Wayland:        wayland,
		HeadlessOzone:  headless,
		GitHead:        nil,
		GitStatus:      nil,
	}
}
