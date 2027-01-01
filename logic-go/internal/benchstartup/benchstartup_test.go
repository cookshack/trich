package benchstartup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	// logic-go/internal/benchstartup/<file> -> repository root
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func writeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

const testShellPath = "/bin/sh"

// scriptOptions runs a generated shell script through /bin/sh instead of
// exec'ing the freshly written file directly. Direct exec of a just-written
// script on overlayfs can spuriously fail with ETXTBSY when parallel tests
// write and execute different scripts concurrently; passing the script as an
// argument keeps all spawn/args/marker/exit assertions intact.
func scriptOptions(host, root string) Options {
	opts := DefaultOptions(testShellPath, root)
	opts.Args = []string{host, "--exit-after-ready"}
	return opts
}

func TestStatsFormatAndHelpers(t *testing.T) {
	t.Parallel()
	s := statsOf([]float64{3, 1, 2, 4})
	if s == nil || s.Min == nil || *s.Min != 1 || s.Median == nil || *s.Median != 2.5 || s.Max == nil || *s.Max != 4 || s.N != 4 {
		t.Fatalf("statsOf even = %+v", s)
	}
	s = statsOf([]float64{3, 1, 2})
	if s == nil || *s.Median != 2 || s.N != 3 {
		t.Fatalf("statsOf odd = %+v", s)
	}
	if statsOf(nil) != nil {
		t.Fatal("statsOf empty should be nil")
	}
	if got := msValue(1.26); got == nil || *got != 1.3 {
		t.Fatalf("msValue(1.26) = %v", got)
	}
	if got := mibValue(1048576); got == nil || *got != 1 {
		t.Fatalf("mibValue(1 MiB) = %v", got)
	}
	result := &Result{
		Name:   "native-cold",
		Target: "native-cold",
		Status: "ok",
		Labels: Labels{MarkerMs: "ready ms"},
		Summary: Summary{
			Runs: 2, OK: 1, Failed: 1,
			MarkerMs: statsOf([]float64{1.5, 2.5}),
		},
		Runs: []RunRecord{},
	}
	text := FormatResult(result)
	if !strings.Contains(text, "native-cold [native-cold]") ||
		!strings.Contains(text, "status: ok  runs: 1/2") ||
		!strings.Contains(text, "ready ms") || !strings.Contains(text, "1.5") {
		t.Fatalf("FormatResult =\n%s", text)
	}
}

func TestRunMarkerStagesRunsAndJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter")
	host := writeScript(t, dir, "host", `#!/bin/sh
echo run >> "`+counter+`"
echo 'stage ready ms=1.0 delta=1.0' >&2
echo 'info surface=x'
`)
	opts := scriptOptions(host, dir)
	opts.Runs = 2
	opts.Warmup = 1
	opts.Nice = 0
	opts.SampleMs = 10
	opts.TimeoutMs = 5000
	opts.Env = append(os.Environ(), "TEST_"+"BENCH=1")
	result := Run(opts)
	if result.Name != "native-cold" || result.Target != "native-cold" || result.Status != "ok" {
		t.Fatalf("result header = %+v", result)
	}
	if result.Labels.MarkerMs != "ready ms" {
		t.Fatalf("labels = %+v", result.Labels)
	}
	if result.Summary.Runs != 2 || result.Summary.OK != 2 || result.Summary.Failed != 0 {
		t.Fatalf("summary counts = %+v", result.Summary)
	}
	for _, field := range []*Stats{result.Summary.WallMs, result.Summary.MarkerMs, result.Summary.CpuMs, result.Summary.PeakRssBytes} {
		if field == nil || field.Min == nil || field.Median == nil || field.Max == nil || field.N != 2 {
			t.Fatalf("summary field = %+v", field)
		}
	}
	if len(result.Runs) != 2 {
		t.Fatalf("runs = %d want 2", len(result.Runs))
	}
	for _, run := range result.Runs {
		if run.Status != "ok" || run.OK != 1 || run.Warmup != 0 || run.StopReason != "marker" {
			t.Fatalf("run record = %+v", run)
		}
		if run.MarkerMs == nil || run.StopMs == nil || run.WallMs == nil || run.CpuMs == nil || run.CpuPct == nil {
			t.Fatalf("run metric pointers = %+v", run)
		}
		if *run.MarkerMs <= 0 || *run.WallMs <= 0 {
			t.Fatalf("run timing = %+v", run)
		}
		if run.Error != nil {
			t.Fatalf("run error = %v", *run.Error)
		}
	}
	if result.Config == nil || result.Config.Marker != DefaultMarker ||
		!reflect.DeepEqual(result.Config.Args, []string{host, "--exit-after-ready"}) || result.Config.Binary != testShellPath {
		t.Fatalf("config = %+v", result.Config)
	}
	if result.Meta == nil || result.Meta.Platform != "linux" || result.Meta.Node == "" ||
		result.Meta.Display != "unset" || result.Meta.Wayland != "unset" || result.Meta.HeadlessOzone != 1 {
		t.Fatalf("meta = %+v", result.Meta)
	}
	// Warmup runs execute but are excluded from runs/summary.
	data, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(data)), "\n"); len(lines) != 3 {
		t.Fatalf("host invocations = %d want 3 (%q)", len(lines), data)
	}

	// JSON file shape matches bench.mjs result.
	jsonPath := filepath.Join(dir, "out", "bench.json")
	if err := WriteJSON(jsonPath, result); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(raw), "\n") || !strings.Contains(string(raw), "\n  \"summary\": {") {
		t.Fatalf("bench.json formatting = %q", string(raw))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"name", "target", "status", "labels", "summary", "runs", "config", "meta"} {
		if _, ok := parsed[key]; !ok {
			t.Fatalf("bench.json missing %q: %v", key, parsed)
		}
	}
	summary := parsed["summary"].(map[string]any)
	for _, key := range []string{"runs", "ok", "failed", "wallMs", "markerMs", "cpuMs", "peakRssBytes"} {
		if _, ok := summary[key]; !ok {
			t.Fatalf("summary missing %q", key)
		}
	}
	for _, key := range []string{"median", "min", "max", "n"} {
		if _, ok := summary["markerMs"].(map[string]any)[key]; !ok {
			t.Fatalf("markerMs stats missing %q", key)
		}
	}
}

func TestRunFailureNoMarkerAndTail(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	host := writeScript(t, dir, "host", `#!/bin/sh
echo nope
echo bad >&2
exit 3
`)
	opts := scriptOptions(host, dir)
	opts.Runs = 1
	opts.Warmup = 0
	opts.Nice = 0
	opts.SampleMs = 10
	result := Run(opts)
	if result.Status != "failed" || result.Summary.OK != 0 || result.Summary.Failed != 1 {
		t.Fatalf("failure summary = %+v", result)
	}
	if result.Reason != "marker not seen before exit (code=3, signal=null)" {
		t.Fatalf("reason = %q", result.Reason)
	}
	run := result.Runs[0]
	if run.Status != "failed" || run.OK != 0 || run.Error == nil ||
		*run.Error != "marker not seen before exit (code=3, signal=null)" ||
		run.ExitCode == nil || *run.ExitCode != 3 || run.Signal != nil ||
		run.TimedOut != 0 || run.StopReason != "exit" {
		t.Fatalf("failure record = %+v", run)
	}
	if run.MarkerMs != nil || run.StopMs != nil {
		t.Fatalf("failed marker pointers = %+v", run)
	}
	tail := append([]string(nil), run.Tail...)
	sort.Strings(tail)
	if !reflect.DeepEqual(tail, []string{"bad", "nope"}) {
		t.Fatalf("tail = %v", run.Tail)
	}
}

func TestRunNonzeroAfterMarkerIsOK(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	host := writeScript(t, dir, "host", `#!/bin/sh
printf 'stage ready ms=1 delta=1\n' >&2
exit 7
`)
	opts := scriptOptions(host, dir)
	opts.Runs = 1
	opts.Warmup = 0
	opts.Nice = 0
	opts.SampleMs = 10
	result := Run(opts)
	if result.Status != "ok" || result.Summary.OK != 1 {
		t.Fatalf("nonzero after marker = %+v", result)
	}
	run := result.Runs[0]
	if run.Status != "ok" || run.OK != 1 || run.StopReason != "marker" || run.MarkerMs == nil {
		t.Fatalf("nonzero after marker record = %+v", run)
	}
}

func TestRunTimeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	host := writeScript(t, dir, "host", `#!/bin/sh
echo before
sleep 5
`)
	opts := scriptOptions(host, dir)
	opts.Runs = 1
	opts.Warmup = 0
	opts.Nice = 0
	opts.SampleMs = 20
	opts.TimeoutMs = 150
	start := time.Now()
	result := Run(opts)
	elapsed := time.Since(start)
	if elapsed > 3*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
	if result.Status != "failed" || result.Summary.Failed != 1 {
		t.Fatalf("timeout summary = %+v", result)
	}
	if result.Reason != "timeout after 150ms" {
		t.Fatalf("timeout reason = %q", result.Reason)
	}
	run := result.Runs[0]
	if run.Status != "failed" || run.OK != 0 || run.TimedOut != 1 || run.StopReason != "timeout" ||
		run.Error == nil || *run.Error != "timeout after 150ms" {
		t.Fatalf("timeout record = %+v", run)
	}
	if !containsString(run.Tail, "before") {
		t.Fatalf("timeout tail = %v", run.Tail)
	}
}

func TestRunPartialStatus(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	counter := filepath.Join(dir, "count")
	host := writeScript(t, dir, "host", `#!/bin/sh
n=$(cat "`+counter+`" 2>/dev/null || echo 0)
n=$((n + 1))
echo "$n" > "`+counter+`"
if [ "$n" = "1" ]; then
  echo nope
  exit 1
fi
echo 'stage ready ms=1 delta=1' >&2
`)
	opts := scriptOptions(host, dir)
	opts.Runs = 2
	opts.Warmup = 0
	opts.Nice = 0
	opts.SampleMs = 10
	result := Run(opts)
	if result.Status != "partial" || result.Summary.OK != 1 || result.Summary.Failed != 1 {
		t.Fatalf("partial result = %+v", result)
	}
	if result.Reason != "1 run(s) failed" {
		t.Fatalf("partial reason = %q", result.Reason)
	}
	if ExitCode(result) != 0 {
		t.Fatalf("partial exit code = %d want 0 (matches bench.mjs)", ExitCode(result))
	}
	if result.Runs[0].Status != "failed" || result.Runs[1].Status != "ok" {
		t.Fatalf("partial runs = %+v", result.Runs)
	}
}

func TestRunSpawnFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-host")
	opts := DefaultOptions(missing, dir)
	opts.Runs = 1
	opts.Warmup = 0
	opts.Nice = 0
	result := Run(opts)
	if result.Status != "failed" || result.Runs[0].Error == nil ||
		!strings.HasPrefix(*result.Runs[0].Error, "spawn failed: spawn ") ||
		!strings.HasSuffix(*result.Runs[0].Error, " ENOENT") {
		t.Fatalf("spawn failure = %+v err=%v", result, result.Runs[0].Error)
	}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func runBenchOracle(t *testing.T, root, bin, jsonPath string, extra ...string) (map[string]any, string, int) {
	t.Helper()
	args := []string{
		filepath.Join(root, "bench", "bench.mjs"),
		"startup", "--target", "native", "--bin", bin,
		"--json", jsonPath,
	}
	args = append(args, extra...)
	cmd := exec.Command("node", args...)
	cmd.Dir = root
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			t.Skipf("node oracle unavailable: %v", err)
		}
	}
	data, readErr := os.ReadFile(jsonPath)
	if readErr != nil {
		return nil, stderr.String(), code
	}
	var parsed map[string]any
	if jerr := json.Unmarshal(data, &parsed); jerr != nil {
		t.Fatalf("oracle json invalid: %v\n%s", jerr, data)
	}
	return parsed, stderr.String(), code
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestRunParityWithNodeOracle(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available for oracle parity")
	}
	root := repoRoot(t)
	dir := t.TempDir()
	host := writeScript(t, dir, "host", `#!/bin/sh
echo 'info startup' >&2
echo 'stage ready ms=1.0 delta=1.0' >&2
echo 'info surface=test'
`)
	oracleJSON := filepath.Join(dir, "oracle.json")
	oracleResult, oracleStderr, oracleCode := runBenchOracle(t, root, host, oracleJSON,
		"--runs", "2", "--warmup", "1", "--timeout", "5000", "--nice", "0", "--sample-ms", "20")
	if oracleCode != 0 {
		t.Fatalf("oracle failed code=%d stderr=%q", oracleCode, oracleStderr)
	}

	opts := DefaultOptions(host, root)
	opts.Runs = 2
	opts.Warmup = 1
	opts.TimeoutMs = 5000
	opts.SampleMs = 20
	opts.Nice = 0
	opts.Env = os.Environ()
	goResult := Run(opts)
	// Normalize Go result through JSON round-trip for schema comparison.
	raw, err := EncodeJSON(goResult)
	if err != nil {
		t.Fatal(err)
	}
	var goParsed map[string]any
	if err := json.Unmarshal(raw, &goParsed); err != nil {
		t.Fatal(err)
	}

	if oracleResult["status"] != "ok" || goParsed["status"] != "ok" {
		t.Fatalf("status oracle=%v go=%v", oracleResult["status"], goParsed["status"])
	}
	if oracleResult["name"] != goParsed["name"] || oracleResult["target"] != goParsed["target"] {
		t.Fatalf("name/target oracle=%v/%v go=%v/%v", oracleResult["name"], oracleResult["target"], goParsed["name"], goParsed["target"])
	}
	if !reflect.DeepEqual(oracleResult["labels"], goParsed["labels"]) {
		t.Fatalf("labels oracle=%v go=%v", oracleResult["labels"], goParsed["labels"])
	}
	if !reflect.DeepEqual(oracleResult["config"], goParsed["config"]) {
		t.Fatalf("config oracle=%v go=%v", oracleResult["config"], goParsed["config"])
	}
	for _, key := range []string{"name", "target", "status", "labels", "summary", "runs", "config", "meta"} {
		if _, ok := goParsed[key]; !ok {
			t.Fatalf("go result missing key %q", key)
		}
	}
	oracleSummary := oracleResult["summary"].(map[string]any)
	goSummary := goParsed["summary"].(map[string]any)
	if !reflect.DeepEqual(sortedKeys(oracleSummary), sortedKeys(goSummary)) {
		t.Fatalf("summary keys oracle=%v go=%v", sortedKeys(oracleSummary), sortedKeys(goSummary))
	}
	for _, key := range []string{"runs", "ok", "failed"} {
		if oracleSummary[key] != goSummary[key] {
			t.Fatalf("summary[%s] oracle=%v go=%v", key, oracleSummary[key], goSummary[key])
		}
	}
	for _, key := range []string{"wallMs", "markerMs", "cpuMs", "peakRssBytes"} {
		oracleStats := oracleSummary[key].(map[string]any)
		goStats := goSummary[key].(map[string]any)
		if !reflect.DeepEqual(sortedKeys(oracleStats), sortedKeys(goStats)) {
			t.Fatalf("stats[%s] keys oracle=%v go=%v", key, sortedKeys(oracleStats), sortedKeys(goStats))
		}
		if oracleStats["n"] != goStats["n"] || oracleStats["n"].(float64) != 2 {
			t.Fatalf("stats[%s] n oracle=%v go=%v", key, oracleStats["n"], goStats["n"])
		}
		for _, metric := range []string{"min", "median", "max"} {
			v := goStats[metric]
			if key != "cpuMs" && key != "peakRssBytes" && (v == nil || v.(float64) < 0) {
				t.Fatalf("stats[%s].%s = %v", key, metric, v)
			}
			if v == nil {
				t.Fatalf("stats[%s].%s null", key, metric)
			}
		}
	}
	oracleRuns := oracleResult["runs"].([]any)
	goRuns := goParsed["runs"].([]any)
	if len(oracleRuns) != 2 || len(goRuns) != 2 {
		t.Fatalf("runs length oracle=%d go=%d", len(oracleRuns), len(goRuns))
	}
	for i := range oracleRuns {
		or, ok := oracleRuns[i].(map[string]any)
		gr, gok := goRuns[i].(map[string]any)
		if !ok || !gok {
			t.Fatalf("run %d not object", i)
		}
		if !reflect.DeepEqual(sortedKeys(or), sortedKeys(gr)) {
			// tail is only present on failed records; both are ok
			t.Fatalf("run %d keys oracle=%v go=%v", i, sortedKeys(or), sortedKeys(gr))
		}
		for _, key := range []string{"status", "ok", "error", "timedOut", "stopReason", "warmup"} {
			if !reflect.DeepEqual(or[key], gr[key]) {
				t.Fatalf("run %d [%s] oracle=%v go=%v", i, key, or[key], gr[key])
			}
		}
		// exitCode/signal depend on whether the host exited naturally before
		// the marker-stop SIGKILL arrived; both outcomes are valid and ok.
	}
	oracleMeta := oracleResult["meta"].(map[string]any)
	goMeta := goParsed["meta"].(map[string]any)
	if !reflect.DeepEqual(sortedKeys(oracleMeta), sortedKeys(goMeta)) {
		t.Fatalf("meta keys oracle=%v go=%v", sortedKeys(oracleMeta), sortedKeys(goMeta))
	}
	for _, key := range []string{"platform", "arch", "cpus", "display", "wayland", "headlessOzone"} {
		if !reflect.DeepEqual(oracleMeta[key], goMeta[key]) {
			t.Fatalf("meta[%s] oracle=%v go=%v", key, oracleMeta[key], goMeta[key])
		}
	}

	// Failure parity: no marker.
	failHost := writeScript(t, dir, "failhost", `#!/bin/sh
echo nope
echo bad >&2
exit 3
`)
	oracleFailJSON := filepath.Join(dir, "oracle-fail.json")
	oracleFail, oracleFailErr, oracleFailCode := runBenchOracle(t, root, failHost, oracleFailJSON,
		"--runs", "1", "--warmup", "0", "--timeout", "5000", "--nice", "0", "--sample-ms", "20")
	if oracleFailCode != 1 || oracleFail == nil {
		t.Fatalf("oracle failure code=%d stderr=%q", oracleFailCode, oracleFailErr)
	}
	opts = DefaultOptions(failHost, root)
	opts.Runs = 1
	opts.Warmup = 0
	opts.TimeoutMs = 5000
	opts.SampleMs = 20
	opts.Nice = 0
	opts.Env = os.Environ()
	goFail := Run(opts)
	goFailRaw, err := EncodeJSON(goFail)
	if err != nil {
		t.Fatal(err)
	}
	var goFailParsed map[string]any
	if err := json.Unmarshal(goFailRaw, &goFailParsed); err != nil {
		t.Fatal(err)
	}
	if ExitCode(goFail) != oracleFailCode || oracleFail["status"] != goFailParsed["status"] || oracleFail["reason"] != goFailParsed["reason"] {
		t.Fatalf("failure top-level oracle status=%v reason=%v code=%d go status=%v reason=%v code=%d",
			oracleFail["status"], oracleFail["reason"], oracleFailCode, goFailParsed["status"], goFailParsed["reason"], ExitCode(goFail))
	}
	oracleFailRun := oracleFail["runs"].([]any)[0].(map[string]any)
	goFailRun := goFailParsed["runs"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(sortedKeys(oracleFailRun), sortedKeys(goFailRun)) {
		t.Fatalf("failure run keys oracle=%v go=%v", sortedKeys(oracleFailRun), sortedKeys(goFailRun))
	}
	for _, key := range []string{"status", "ok", "error", "exitCode", "signal", "timedOut", "stopReason", "warmup"} {
		if !reflect.DeepEqual(oracleFailRun[key], goFailRun[key]) {
			t.Fatalf("failure run [%s] oracle=%v go=%v", key, oracleFailRun[key], goFailRun[key])
		}
	}
	normalizeTail := func(v any) []string {
		out := []string{}
		for _, item := range v.([]any) {
			out = append(out, item.(string))
		}
		sort.Strings(out)
		return out
	}
	if !reflect.DeepEqual(normalizeTail(oracleFailRun["tail"]), normalizeTail(goFailRun["tail"])) {
		t.Fatalf("failure run tail oracle=%v go=%v", oracleFailRun["tail"], goFailRun["tail"])
	}
}
