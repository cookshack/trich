package trichserve

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestWaylandStateVariants(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sock := filepath.Join(dir, "wayland-0")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	regular := filepath.Join(dir, "not-a-socket")
	writeTestFile(t, regular, "x", 0600)

	cases := []struct {
		env      map[string]string
		ok       bool
		display  string
		wantPath bool
	}{
		{map[string]string{}, false, "", false},
		{map[string]string{"XDG_RUNTIME_DIR": dir}, true, sock, true},
		{map[string]string{"WAYLAND_DISPLAY": sock}, true, sock, true},
		{map[string]string{"XDG_RUNTIME_DIR": dir, "WAYLAND_DISPLAY": "missing"}, false, filepath.Join(dir, "missing"), true},
		{map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, false, "wayland-0", false},
		{map[string]string{"XDG_RUNTIME_DIR": dir, "WAYLAND_DISPLAY": "not-a-socket"}, false, regular, true},
	}
	for _, tc := range cases {
		r := newRunner([]string{"trich-serve"}, nil, &bytes.Buffer{}, &bytes.Buffer{})
		r.envMap = tc.env
		got := r.waylandState()
		if got.ok != tc.ok || got.display != tc.display {
			t.Fatalf("waylandState(%v) = %+v want ok=%v display=%q", tc.env, got, tc.ok, tc.display)
		}
	}
}

func TestParseStagesScaleMedianAndPPM(t *testing.T) {
	t.Parallel()
	stderr := strings.Join([]string{
		"noise",
		"stage registry_roundtrip ms=1.50 delta=0.25",
		"stage ready ms=9.00 delta=2.25",
		"stage malformed ms=x delta=1",
	}, "\n")
	stages := parseStages(stderr)
	if got, ok := stages.get("registry_roundtrip"); !ok || got.Ms != 1.5 || got.Delta != 0.25 {
		t.Fatalf("registry stage = %+v ok=%v", got, ok)
	}
	if got, ok := stages.get("ready"); !ok || got.Ms != 9 || got.Delta != 2.25 {
		t.Fatalf("ready stage = %+v ok=%v", got, ok)
	}
	if _, ok := stages.get("malformed"); ok {
		t.Fatal("malformed stage parsed")
	}
	if got := parseScale("info viewport cols=80 scale=2\nscale=9\n"); got != 2 {
		t.Fatalf("parseScale preferred = %d want 2", got)
	}
	if got := parseScale("foo scale=3\n"); got != 3 {
		t.Fatalf("parseScale fallback = %d want 3", got)
	}
	if got := parseScale("no scale"); got != 1 {
		t.Fatalf("parseScale default = %d want 1", got)
	}
	m := median([]float64{3, 1, 2, 4})
	if m == nil || *m != 2.5 {
		t.Fatalf("median even = %v want 2.5", m)
	}
	m = median([]float64{3, 1, 2})
	if m == nil || *m != 2 {
		t.Fatalf("median odd = %v want 2", m)
	}
	if median(nil) != nil {
		t.Fatal("median empty should be nil")
	}
	if got := fmtMsPtr(nil); got != "-" {
		t.Fatalf("fmtMs nil = %q", got)
	}
	v := 1.26
	if got := fmtMsPtr(&v); got != "1.3" {
		t.Fatalf("fmtMs 1.26 = %q want 1.3", got)
	}

	dir := t.TempDir()
	good := filepath.Join(dir, "good.ppm")
	payload := bytes.Repeat([]byte{30, 30, 30}, 2*1)
	writeTestFile(t, good, "P6\n2 1\n255\n"+string(payload), 0600)
	w, h := 2, 1
	info := checkPpm(good, &w, &h)
	if !info.ok || info.w != 2 || info.h != 1 || info.ink != 0 || info.bytes != len("P6\n2 1\n255\n")+6 {
		t.Fatalf("good PPM info = %+v", info)
	}
	ink := filepath.Join(dir, "ink.ppm")
	writeTestFile(t, ink, "P6\r\n2 1\r\n255\r\n"+string([]byte{30, 30, 30, 40, 30, 30}), 0600)
	info = checkPpm(ink, &w, &h)
	if !info.ok || info.ink != 1 {
		t.Fatalf("ink PPM info = %+v", info)
	}
	if info = checkPpm(filepath.Join(dir, "missing.ppm"), nil, nil); info.ok || !strings.Contains(info.why, "PPM missing:") {
		t.Fatalf("missing PPM info = %+v", info)
	}
	badHeader := filepath.Join(dir, "bad.ppm")
	writeTestFile(t, badHeader, "P3\n2 1\n255\n0 0 0\n", 0600)
	if info = checkPpm(badHeader, nil, nil); info.ok || info.why != "bad PPM header" {
		t.Fatalf("bad header info = %+v", info)
	}
	badPayload := filepath.Join(dir, "short.ppm")
	writeTestFile(t, badPayload, "P6\n2 1\n255\n"+string([]byte{1, 2}), 0600)
	if info = checkPpm(badPayload, nil, nil); info.ok || !strings.Contains(info.why, "PPM payload length 2 != 6") {
		t.Fatalf("bad payload info = %+v", info)
	}
	otherW, otherH := 3, 1
	if info = checkPpm(good, &otherW, &otherH); info.ok || info.why != "PPM width 2 != 3" {
		t.Fatalf("width mismatch info = %+v", info)
	}
	otherW = 2
	otherH = 2
	if info = checkPpm(good, &otherW, &otherH); info.ok || info.why != "PPM height 1 != 2" {
		t.Fatalf("height mismatch info = %+v", info)
	}
}

func makeTestCheckout(t *testing.T, checkout string) string {
	t.Helper()
	writeTestFile(t, filepath.Join(checkout, "host-wayland", "Makefile"), "all:\n", 0600)
	writeTestFile(t, filepath.Join(checkout, "host-wayland", "trich-host"), "#!/bin/sh\nexit 0\n", 0755)
	writeTestFile(t, filepath.Join(checkout, "scenarios", "open-edit-save.scn"), "(scenario \"x\")\n", 0600)
	writeTestFile(t, filepath.Join(checkout, "host-wayland", "search-forward.scn"), "(scenario \"s\")\n", 0600)
	writeTestFile(t, filepath.Join(checkout, "custom scn", "my case.scn"), "(scenario \"c\")\n", 0600)
	writeTestFile(t, filepath.Join(checkout, "custom scn", "bad.txt"), "x", 0600)
	writeTestFile(t, filepath.Join(checkout, "contracts", "trich-contract.mjs"), "// stub\n", 0600)
	writeTestFile(t, filepath.Join(checkout, "bench", "bench.mjs"), "// stub\n", 0600)
	return checkout
}

func TestResolveCheckoutAndScenarioConfinement(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	worktree := t.TempDir()
	outside := t.TempDir()
	checkout := makeTestCheckout(t, root)
	nested := makeTestCheckout(t, filepath.Join(root, "checkout"))
	writeTestFile(t, filepath.Join(outside, "host-wayland", "Makefile"), "all:\n", 0600)

	r := newRunner([]string{"trich-serve"}, []string{"TRICH_SERVE_ROOT=" + root, "BRED_WORKTREE_ROOT=" + worktree},
		&bytes.Buffer{}, &bytes.Buffer{})
	res := r.resolveCheckout(map[string]any{})
	if res.why != "" || res.path != mustReal(t, checkout) {
		t.Fatalf("default checkout = %+v", res)
	}
	res = r.resolveCheckout(map[string]any{"checkout": "checkout"})
	if res.why != "" || res.path != mustReal(t, nested) {
		t.Fatalf("relative checkout = %+v", res)
	}
	res = r.resolveCheckout(map[string]any{"checkout": filepath.Join(outside, "host-wayland", "..")})
	if res.why == "" || !strings.Contains(res.why, "checkout must be under") {
		t.Fatalf("outside checkout accepted: %+v", res)
	}
	res = r.resolveCheckout(map[string]any{"checkout": 5})
	if res.why != "checkout must be a string" {
		t.Fatalf("type checkout reason = %q", res.why)
	}
	res = r.resolveCheckout(map[string]any{"checkout": "missing"})
	if res.why != "checkout not found: missing" {
		t.Fatalf("missing checkout reason = %q", res.why)
	}
	// Symlink escape outside allowed roots is refused after resolution.
	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	res = r.resolveCheckout(map[string]any{"checkout": "escape"})
	if res.why == "" || !strings.Contains(res.why, "checkout must be under") {
		t.Fatalf("symlink checkout accepted: %+v", res)
	}
	// Worktree root is allowed when it contains a checkout.
	wt := makeTestCheckout(t, worktree)
	res = r.resolveCheckout(map[string]any{"checkout": wt})
	if res.why != "" || res.path != mustReal(t, wt) {
		t.Fatalf("worktree checkout = %+v", res)
	}
	// A directory without host-wayland/Makefile is not a trich checkout.
	notCheckout := filepath.Join(root, "notcheckout")
	if err := os.MkdirAll(notCheckout, 0755); err != nil {
		t.Fatal(err)
	}
	res = r.resolveCheckout(map[string]any{"checkout": "notcheckout"})
	if res.why == "" || !strings.Contains(res.why, "not a trich checkout with host-wayland:") {
		t.Fatalf("non-checkout = %+v", res)
	}

	resolved := r.resolveScenario(map[string]any{}, mustReal(t, checkout))
	if resolved.why != "" || resolved.label != "open-edit-save" ||
		resolved.scenarioPath != filepath.Join(mustReal(t, checkout), "scenarios", "open-edit-save.scn") {
		t.Fatalf("default scenario = %+v", resolved)
	}
	resolved = r.resolveScenario(map[string]any{"name": "search-forward"}, mustReal(t, checkout))
	if resolved.why != "" || resolved.label != "search-forward" || !strings.HasSuffix(resolved.scenarioPath, "host-wayland/search-forward.scn") {
		t.Fatalf("search-forward scenario = %+v", resolved)
	}
	resolved = r.resolveScenario(map[string]any{"path": "custom scn/my case.scn"}, mustReal(t, checkout))
	if resolved.why != "" || resolved.label != "my_case" {
		t.Fatalf("custom scenario = %+v", resolved)
	}
	writeTestFile(t, filepath.Join(root, "traversal.scn"), "(scenario \"t\")\n", 0600)
	writeTestFile(t, filepath.Join(outside, "escape.scn"), "(scenario \"e\")\n", 0600)
	for _, bad := range []struct {
		body     map[string]any
		checkout string
		want     string
	}{
		{map[string]any{"name": 5}, mustReal(t, root), "name/path must be a string"},
		{map[string]any{"path": "missing.scn"}, mustReal(t, root), "scenario not found: missing.scn"},
		{map[string]any{"path": "custom scn/bad.txt"}, mustReal(t, root), "scenario must end in .scn"},
		{map[string]any{"path": "../traversal.scn"}, mustReal(t, nested), "scenario must be under "},
		{map[string]any{"path": filepath.Join(outside, "escape.scn")}, mustReal(t, root), "scenario must be under "},
	} {
		resolved = r.resolveScenario(bad.body, bad.checkout)
		if resolved.why == "" || !strings.Contains(resolved.why, bad.want) {
			t.Fatalf("bad scenario %v = %+v want %q", bad.body, resolved, bad.want)
		}
	}
}

func mustReal(t *testing.T, p string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestCLILogsStatusStopAndUsage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	jobs := filepath.Join(root, "out", "run", "jobs")
	writeTestFile(t, filepath.Join(jobs, "job-20260101-120000-01", "log"), "job one\nexit 0\n", 0600)
	writeTestFile(t, filepath.Join(jobs, "job-20260101-120000-01", "meta.json"),
		`{"id":"job-20260101-120000-01","label":"startup","argv":[],"checkout":"`+root+`","state":"done","exit":0,"started":1,"ended":2}`+"\n", 0600)
	writeTestFile(t, filepath.Join(jobs, "job-20260101-120000-02", "log"), "job two\n", 0600)

	env := []string{"TRICH_SERVE_ROOT=" + root, "BRED_WORKTREE_ROOT=" + root}
	var out, errOut bytes.Buffer
	code := Main([]string{"trich-serve", "logs"}, env, &out, &errOut)
	if code != 0 || out.String() != "job two\n" || errOut.Len() != 0 {
		t.Fatalf("logs newest code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	code = Main([]string{"trich-serve", "logs", "job-20260101-120000-01"}, env, &out, &errOut)
	if code != 0 || out.String() != "job one\nexit 0\n" {
		t.Fatalf("logs named code=%d out=%q", code, out.String())
	}
	out.Reset()
	code = Main([]string{"trich-serve", "logs", "../escape"}, env, &out, &errOut)
	if code != 1 || out.String() != "no such job: ../escape\n" {
		t.Fatalf("logs invalid code=%d out=%q", code, out.String())
	}
	out.Reset()
	code = Main([]string{"trich-serve", "logs", "job-missing"}, env, &out, &errOut)
	if code != 1 || out.String() != "no such job: job-missing\n" {
		t.Fatalf("logs missing code=%d out=%q", code, out.String())
	}

	// stale socket/pid cleanup on stop when nothing answers.
	writeTestFile(t, filepath.Join(root, "out", "run", "sock"), "stale", 0600)
	writeTestFile(t, filepath.Join(root, "out", "run", "pid"), "999", 0600)
	out.Reset()
	code = Main([]string{"trich-serve", "stop"}, env, &out, &errOut)
	if code != 0 || out.String() != "not running\n" {
		t.Fatalf("stop not-running code=%d out=%q", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "out", "run", "sock")); !os.IsNotExist(err) {
		t.Fatalf("stale sock not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "out", "run", "pid")); !os.IsNotExist(err) {
		t.Fatalf("stale pid not removed: %v", err)
	}

	out.Reset()
	code = Main([]string{"trich-serve", "status"}, env, &out, &errOut)
	if code != 1 || !strings.Contains(out.String(), "not running") ||
		!strings.Contains(out.String(), "  job-20260101-120000-01 done exit 0 startup\n") {
		t.Fatalf("status stopped code=%d out=%q", code, out.String())
	}
	out.Reset()
	code = Main([]string{"trich-serve", "bogus"}, env, &out, &errOut)
	if code != 1 || out.String() != "usage: trich-serve start|stop|status|logs [ID]|foreground\n" {
		t.Fatalf("usage code=%d out=%q", code, out.String())
	}

	emptyRoot := t.TempDir()
	out.Reset()
	code = Main([]string{"trich-serve", "logs"}, []string{"TRICH_SERVE_ROOT=" + emptyRoot}, &out, &errOut)
	if code != 1 || out.String() != "no jobs\n" {
		t.Fatalf("logs no jobs code=%d out=%q", code, out.String())
	}
}

func TestHTTPValidationWithoutWayland(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	makeTestCheckout(t, root)
	r := newRunner([]string{"trich-serve"}, []string{"TRICH_SERVE_ROOT=" + root, "BRED_WORKTREE_ROOT=" + root},
		&bytes.Buffer{}, &bytes.Buffer{})

	rec := httptest.NewRecorder()
	r.handle(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok pid=") ||
		!strings.Contains(rec.Body.String(), "wayland=no display=-") {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.handle(rec, httptest.NewRequest(http.MethodGet, "/jobs", nil))
	if rec.Body.String() != "(no jobs)\n" {
		t.Fatalf("GET /jobs = %q", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.handle(rec, httptest.NewRequest(http.MethodGet, "/job/bad/id", nil))
	if rec.Body.String() != "no such job\n" {
		t.Fatalf("GET bad job = %q", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.handle(rec, httptest.NewRequest(http.MethodPost, "/startup", strings.NewReader("not json")))
	if rec.Body.String() != "bad request: body is not JSON\nexit 2\n" {
		t.Fatalf("bad JSON = %q", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.handle(rec, httptest.NewRequest(http.MethodPost, "/startup", strings.NewReader("{}")))
	body := rec.Body.String()
	if !strings.Contains(body, "error: this daemon has no Wayland display") ||
		!strings.Contains(body, "exit 1\n") {
		t.Fatalf("no-wayland refusal = %q", body)
	}
	rec = httptest.NewRecorder()
	r.handle(rec, httptest.NewRequest(http.MethodPost, "/unknown", strings.NewReader("{}")))
	if rec.Body.String() != "not found: POST /unknown\nexit 2\n" {
		t.Fatalf("unknown route = %q", rec.Body.String())
	}
	// Path normalization strips trailing slashes and query strings.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/?x=1", nil)
	req.RequestURI = "/?x=1"
	r.handle(rec, req)
	if !strings.Contains(rec.Body.String(), "ok pid=") {
		t.Fatalf("query root = %q", rec.Body.String())
	}
}

func TestServeLifecycleAndJobs(t *testing.T) {
	root := t.TempDir()
	worktree := t.TempDir()
	checkout := makeTestCheckout(t, root)
	fakeBin := filepath.Join(root, "fake-bin")
	fakeHost := `#!/bin/sh
ppm=""
scenario=""
width=""
height=""
while [ $# -gt 0 ]; do
  case "$1" in
    --ppm) ppm=$2; shift 2 ;;
    --scenario) scenario=$2; shift 2 ;;
    --state) state=$2; shift 2 ;;
    --frame) frame=$2; shift 2 ;;
    --trace) trace=$2; shift 2 ;;
    --width) width=$2; shift 2 ;;
    --height) height=$2; shift 2 ;;
    *) shift ;;
  esac
done
if [ -n "$scenario" ]; then
  cat > "$state" <<'STATE'
(state
  (version 0)
  (buffer "a.txt" (id 1) (mode "ed") (modified 0) (text ""))
)
STATE
  cat > "$frame" <<'FRAME'
(frame
  (version 0)
  (frame-id 0)
  (size 1 1)
  (cursor 0 0)
  (scroll 0 0)
  (style 0 "default" "default" "default" "-")
  (layout pane 0 (rect 0 0 1 1))
  (row 0 " " "0")
)
FRAME
  cat > "$trace" <<'TRACE'
(trace
  (version 0)
  (scenario "x")
  (step (seq 1) (input key "C-e") (command "line end") (effect "move"))
)
TRACE
  printf 'P6\n%s %s\n255\n' "$width" "$height" > "$ppm"
  bytes=$((width * height * 3))
  dd if=/dev/zero bs="$bytes" count=1 2>/dev/null >> "$ppm"
  echo 'PASS open-edit-save'
  echo 'info viewport scale=1'
  echo 'info scenario_frame buffer_ink_pixels=5'
  for s in libs_loaded display_connect fontconfig freetype shape core_ready window_configure buffer_surface first_present ready scenario; do
    echo "stage $s ms=1.0 delta=1.0" >&2
  done
else
  if [ -n "$ppm" ]; then
    printf 'P6\n%s %s\n255\n' "$width" "$height" > "$ppm"
    bytes=$((width * height * 3))
    dd if=/dev/zero bs="$bytes" count=1 2>/dev/null >> "$ppm"
  fi
  echo 'info surface=test'
  echo 'info viewport scale=1'
  echo 'stage ready ms=2.0 delta=2.0' >&2
fi
exit 0
`
	writeTestFile(t, filepath.Join(checkout, "host-wayland", "trich-host"), fakeHost, 0755)
	fakeNode := `#!/bin/sh
case "$1" in
  */bench.mjs)
    json=""
    for a in "$@"; do
      case "$a" in *.json) json=$a ;; esac
    done
    if [ -n "$json" ]; then
      cat > "$json" <<'JSON'
{"status":"ok","summary":{"ok":1,"runs":1,"markerMs":{"median":1.5,"min":1,"max":2},"wallMs":{"median":2.5},"cpuMs":{"median":0.5},"peakRssBytes":{"median":1048576}}}
JSON
    fi
    ;;
esac
exit 0
`
	writeTestFile(t, filepath.Join(fakeBin, "node"), fakeNode, 0755)
	writeTestFile(t, filepath.Join(fakeBin, "make"), "#!/bin/sh\nexit 0\n", 0755)

	runtimeDir := filepath.Join(root, "xdg")
	if err := os.MkdirAll(runtimeDir, 0755); err != nil {
		t.Fatal(err)
	}
	waylandSock := filepath.Join(runtimeDir, "wayland-0")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: waylandSock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"TRICH_SERVE_ROOT=" + root,
		"BRED_WORKTREE_ROOT=" + worktree,
		"XDG_RUNTIME_DIR=" + runtimeDir,
		"WAYLAND_DISPLAY=wayland-0",
		"PATH=" + fakeBin + ":/usr/bin:/bin",
	}
	var stdout, stderr bytes.Buffer
	r := newRunner([]string{"trich-serve", "foreground"}, env, &stdout, &stderr)
	done := make(chan int, 1)
	go func() { done <- r.runServer(false) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if info := r.probe(); info != nil && info.pid > 0 {
			break
		}
		select {
		case code := <-done:
			t.Fatalf("server exited early code=%d stdout=%q", code, stdout.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not answer: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	client := unixClient(r.sock)
	post := func(path, body string) string {
		t.Helper()
		resp, err := client.Post("http://localhost"+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return b.String()
	}
	get := func(path string) string {
		t.Helper()
		resp, err := client.Get("http://localhost" + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return b.String()
	}

	rootLine := get("/")
	if !strings.Contains(rootLine, "wayland=yes display="+waylandSock) {
		t.Fatalf("GET / = %q", rootLine)
	}
	if got := get("/jobs"); got != "(no jobs)\n" {
		t.Fatalf("initial /jobs = %q", got)
	}
	startupOut := post("/startup", `{"build":0,"runs":1,"warmup":0,"stages":1}`)
	if !strings.HasSuffix(startupOut, "exit 0\n") ||
		!strings.Contains(startupOut, "summary: stage-run 1") ||
		!strings.Contains(startupOut, "summary: bench status=ok") ||
		!strings.Contains(startupOut, "summary: startup PASS") {
		t.Fatalf("startup output = %q", startupOut)
	}
	scenarioOut := post("/scenario", `{"name":"open-edit-save","build":0,"width":800,"height":320}`)
	if !strings.HasSuffix(scenarioOut, "exit 0\n") ||
		!strings.Contains(scenarioOut, "summary: scenario open-edit-save PASS") {
		t.Fatalf("scenario output = %q", scenarioOut)
	}
	renderOut := post("/render", `{"text":"hello","build":0,"width":800,"height":200}`)
	if !strings.HasSuffix(renderOut, "exit 0\n") || !strings.Contains(renderOut, "summary: render PASS") {
		t.Fatalf("render output = %q", renderOut)
	}
	badOut := post("/render", `{"build":0}`)
	if badOut != "bad request: /render needs file or text\nexit 2\n" {
		t.Fatalf("render bad = %q", badOut)
	}
	badText := post("/render", `{"text":"a\u0000b","build":0}`)
	if !strings.Contains(badText, "text must be a string <= 16384 chars without NUL") || !strings.HasSuffix(badText, "exit 2\n") {
		t.Fatalf("render NUL = %q", badText)
	}
	if got := post("/stop", "{}"); got != "stopping pid "+itoa(os.Getpid())+"\n" {
		t.Fatalf("stop response = %q", got)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("server exit code = %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
	if _, err := os.Stat(r.sock); !os.IsNotExist(err) {
		t.Fatalf("socket not removed after stop: %v", err)
	}
	if _, err := os.Stat(r.pidfile); !os.IsNotExist(err) {
		t.Fatalf("pidfile unexpectedly remains: %v", err)
	}

	entries, err := os.ReadDir(r.jobsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("job dirs = %d want 3", len(entries))
	}
	foundDone := 0
	for _, entry := range entries {
		dir := filepath.Join(r.jobsDir, entry.Name())
		data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			t.Fatal(err)
		}
		var meta jobMeta
		if err := json.Unmarshal(data, &meta); err != nil {
			t.Fatal(err)
		}
		if meta.State == "done" && meta.Exit != nil && *meta.Exit == 0 && meta.Ended != nil {
			foundDone++
		}
		logData, err := os.ReadFile(filepath.Join(dir, "log"))
		if err != nil || !strings.Contains(string(logData), "exit 0\n") {
			t.Fatalf("job log missing exit verdict: %q err=%v", string(logData), err)
		}
	}
	if foundDone != 3 {
		t.Fatalf("done jobs = %d want 3", foundDone)
	}
	// The startup job wrote stages.json and bench.json.
	startupDir := ""
	for _, entry := range entries {
		data, _ := os.ReadFile(filepath.Join(r.jobsDir, entry.Name(), "meta.json"))
		if strings.Contains(string(data), `"label": "startup `) {
			startupDir = filepath.Join(r.jobsDir, entry.Name())
		}
	}
	if startupDir == "" {
		t.Fatal("startup job dir not found")
	}
	stagesData, err := os.ReadFile(filepath.Join(startupDir, "stages.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stagesData), `"median"`) || !strings.Contains(string(stagesData), `"ready": 2`) {
		t.Fatalf("stages.json = %s", stagesData)
	}
	if _, err := os.Stat(filepath.Join(startupDir, "bench.json")); err != nil {
		t.Fatalf("bench.json missing: %v", err)
	}
}

func itoa(n int) string {
	return strings.TrimSpace(string(mustJSON(n)))
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestNodeFreeJobsLifecycle(t *testing.T) {
	root := t.TempDir()
	worktree := t.TempDir()
	checkout := makeTestCheckout(t, root)
	writeTestFile(t, filepath.Join(checkout, "custom", "bad.scn"), "(scenario \"bad\")\n", 0600)
	// The fake node fails loudly and records any spawn; startup and scenario
	// jobs must run entirely in-process without spawning it.
	sentinel := filepath.Join(root, "node-was-spawned")
	fakeBin := filepath.Join(root, "fake-bin")
	fakeNode := "#!/bin/sh\necho called >> " + sentinel + "\nexit 99\n"
	writeTestFile(t, filepath.Join(fakeBin, "node"), fakeNode, 0755)
	writeTestFile(t, filepath.Join(fakeBin, "make"), "#!/bin/sh\nexit 0\n", 0755)

	fakeHost := `#!/bin/sh
ppm=""
scenario=""
width=""
height=""
while [ $# -gt 0 ]; do
  case "$1" in
    --ppm) ppm=$2; shift 2 ;;
    --scenario) scenario=$2; shift 2 ;;
    --state) state=$2; shift 2 ;;
    --frame) frame=$2; shift 2 ;;
    --trace) trace=$2; shift 2 ;;
    --width) width=$2; shift 2 ;;
    --height) height=$2; shift 2 ;;
    *) shift ;;
  esac
done
if [ -n "$scenario" ]; then
  case "$scenario" in
    *bad.scn)
      printf 'x\n' > "$state"
      printf 'x\n' > "$frame"
      printf 'x\n' > "$trace"
      ;;
    *)
      cat > "$state" <<'STATE'
(state
  (version 0)
  (buffer "a.txt" (id 1) (mode "ed") (modified 0) (text ""))
)
STATE
      cat > "$frame" <<'FRAME'
(frame
  (version 0)
  (frame-id 0)
  (size 1 1)
  (cursor 0 0)
  (scroll 0 0)
  (style 0 "default" "default" "default" "-")
  (layout pane 0 (rect 0 0 1 1))
  (row 0 " " "0")
)
FRAME
      cat > "$trace" <<'TRACE'
(trace
  (version 0)
  (scenario "x")
  (step (seq 1) (input key "C-e") (command "line end") (effect "move"))
)
TRACE
      ;;
  esac
  printf 'P6\n%s %s\n255\n' "$width" "$height" > "$ppm"
  bytes=$((width * height * 3))
  dd if=/dev/zero bs="$bytes" count=1 2>/dev/null >> "$ppm"
  echo 'PASS open-edit-save'
  echo 'info viewport scale=1'
  echo 'info scenario_frame buffer_ink_pixels=5'
  for s in libs_loaded display_connect fontconfig freetype shape core_ready window_configure buffer_surface first_present ready scenario; do
    echo "stage $s ms=1.0 delta=1.0" >&2
  done
else
  if [ -n "$ppm" ]; then
    printf 'P6\n%s %s\n255\n' "$width" "$height" > "$ppm"
    bytes=$((width * height * 3))
    dd if=/dev/zero bs="$bytes" count=1 2>/dev/null >> "$ppm"
  fi
  echo 'info surface=test'
  echo 'info viewport scale=1'
  echo 'stage ready ms=2.0 delta=2.0' >&2
fi
exit 0
`
	writeTestFile(t, filepath.Join(checkout, "host-wayland", "trich-host"), fakeHost, 0755)

	runtimeDir := filepath.Join(root, "xdg")
	if err := os.MkdirAll(runtimeDir, 0755); err != nil {
		t.Fatal(err)
	}
	waylandSock := filepath.Join(runtimeDir, "wayland-0")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: waylandSock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"TRICH_SERVE_ROOT=" + root,
		"BRED_WORKTREE_ROOT=" + worktree,
		"XDG_RUNTIME_DIR=" + runtimeDir,
		"WAYLAND_DISPLAY=wayland-0",
		"PATH=" + fakeBin + ":/usr/bin:/bin",
	}
	var stdout, stderr bytes.Buffer
	r := newRunner([]string{"trich-serve", "foreground"}, env, &stdout, &stderr)
	done := make(chan int, 1)
	go func() { done <- r.runServer(false) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if info := r.probe(); info != nil && info.pid > 0 {
			break
		}
		select {
		case code := <-done:
			t.Fatalf("server exited early code=%d stdout=%q", code, stdout.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not answer: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if line, code := r.status(); code != 0 || !strings.Contains(line, "running, pid ") || !strings.Contains(line, "wayland=yes") {
		t.Fatalf("status = %d %q", code, line)
	}
	client := unixClient(r.sock)
	post := func(path, body string) string {
		t.Helper()
		resp, err := client.Post("http://localhost"+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return b.String()
	}
	get := func(path string) string {
		t.Helper()
		resp, err := client.Get("http://localhost" + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return b.String()
	}

	if got := get("/jobs"); got != "(no jobs)\n" {
		t.Fatalf("initial /jobs = %q", got)
	}
	startupOut := post("/startup", `{"build":0,"runs":1,"warmup":0,"stages":1}`)
	if !strings.HasSuffix(startupOut, "exit 0\n") ||
		!strings.Contains(startupOut, "summary: stage-run 1") ||
		!strings.Contains(startupOut, "summary: bench status=ok runs=1/1") ||
		!strings.Contains(startupOut, "summary: bench-json: ") ||
		!strings.Contains(startupOut, "summary: startup PASS") {
		t.Fatalf("startup output = %q", startupOut)
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatalf("fake node was spawned during startup: %v", err)
	}
	scenarioOut := post("/scenario", `{"name":"open-edit-save","build":0,"width":800,"height":320}`)
	if !strings.HasSuffix(scenarioOut, "exit 0\n") ||
		!strings.Contains(scenarioOut, "summary: scenario open-edit-save PASS") ||
		!strings.Contains(scenarioOut, "summary: contracts: ok") ||
		!strings.Contains(scenarioOut, "ok ") {
		t.Fatalf("scenario output = %q", scenarioOut)
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatalf("fake node was spawned during scenario: %v", err)
	}
	badOut := post("/scenario", `{"path":"custom/bad.scn","build":0,"width":800,"height":320}`)
	if !strings.HasSuffix(badOut, "exit 1\n") ||
		!strings.Contains(badOut, "summary: check FAILED: contract validation exit=1") ||
		!strings.Contains(badOut, "summary: contracts: FAILED") ||
		!strings.Contains(badOut, "error[E_FORMAT_ROOT]") {
		t.Fatalf("bad scenario output = %q", badOut)
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatalf("fake node was spawned during bad scenario: %v", err)
	}
	// /render still goes through the host only and remains Node-free too.
	renderOut := post("/render", `{"text":"hi","build":0,"width":800,"height":200}`)
	if !strings.HasSuffix(renderOut, "exit 0\n") || !strings.Contains(renderOut, "summary: render PASS") {
		t.Fatalf("render output = %q", renderOut)
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatalf("fake node was spawned during render: %v", err)
	}
	if got := post("/stop", "{}"); got != "stopping pid "+itoa(os.Getpid())+"\n" {
		t.Fatalf("stop response = %q", got)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("server exit code = %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
}
