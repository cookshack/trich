package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func procFixturePath(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("fixtures", "procfs", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("fixture %s missing: %v", name, err)
	}
	return p
}

func newProcTestService(t *testing.T, work, procRoot, role, access string, manual bool) (*contextService, *saveAsCaptureIO) {
	t.Helper()
	ioc := &saveAsCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-proc", role, 8)
	svc.applyProcessesOptions(ProcessesOptions{Root: procRoot, TickMs: 1000, ManualTick: manual, Access: access})
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"` + role + `","capabilities":["processes"]}`
	svc.handleLine(hello)
	if r := ioc.last(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	return svc, ioc
}

func procCall(t *testing.T, svc *contextService, ioc *saveAsCaptureIO, line string) map[string]any {
	t.Helper()
	svc.handleLine(line)
	return ioc.last(t)
}

func procPayloadFromResp(t *testing.T, r map[string]any) map[string]any {
	t.Helper()
	if r["ok"] != true {
		t.Fatalf("processes op failed: %v", r)
	}
	v, _ := r["view"].(map[string]any)
	views, _ := v["views"].([]any)
	for _, it := range views {
		sv, _ := it.(map[string]any)
		if sv["kind"] == viewKindProcesses {
			p, _ := sv["processes"].(map[string]any)
			if p == nil {
				t.Fatalf("processes payload missing: %v", sv)
			}
			return p
		}
	}
	t.Fatalf("no processes view in response: %v", r)
	return nil
}

func TestProcScannerRealProcStaticCacheSkipsRepeatedMetadataReads(t *testing.T) {
	root := procFixturePath(t, "basic")
	sc := newProcScanner(root, "", 1000)
	sc.realProc = true
	first := sc.scan(1000, nil)
	if !first.OK || len(first.Rows) == 0 {
		t.Fatalf("first scan failed: %+v", first)
	}
	var secondOpens []string
	procOpenObserver = func(rel string) { secondOpens = append(secondOpens, rel) }
	defer func() { procOpenObserver = nil }()
	second := sc.scan(2000, nil)
	if !second.OK || len(second.Rows) != len(first.Rows) {
		t.Fatalf("second scan mismatch: ok=%v rows=%d want %d",
			second.OK, len(second.Rows), len(first.Rows))
	}
	for _, rel := range secondOpens {
		if strings.HasSuffix(rel, "/status") ||
			strings.HasSuffix(rel, "/cgroup") ||
			strings.HasSuffix(rel, "/cmdline") {
			t.Fatalf("cached metadata re-read on tick 2: %s", rel)
		}
	}
	byID := map[string]processesRow{}
	for _, r := range second.Rows {
		byID[r.ID] = r
	}
	if len(byID) == 0 {
		t.Fatal("no rows in second scan")
	}
	for _, r := range first.Rows {
		if got, ok := byID[r.ID]; !ok || got.UID != r.UID || got.Cmdline != r.Cmdline {
			t.Fatalf("cached row %s mismatch: got=%+v want=%+v", r.ID, got, r)
		}
	}
}

func TestProcessesNoEnvironReadAndTrickyParse(t *testing.T) {
	var opened []string
	procOpenObserver = func(rel string) { opened = append(opened, rel) }
	defer func() { procOpenObserver = nil }()

	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "tricky"), "edit", "host", true)
	defer svc.closeAsync()
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := r["processes"].(map[string]any)
	if p["available"] != true {
		t.Fatalf("processes unavailable: %v", p)
	}
	rows, _ := p["rows"].([]any)
	if len(rows) != 4 {
		t.Fatalf("expected 4 tricky rows, got %d: %v", len(rows), rows)
	}
	sum := p["summary"].(map[string]any)
	scan := sum["scan"].(map[string]any)
	if scan["skipped_denied"].(float64) != 1 || scan["skipped_missing"].(float64) != 1 ||
		scan["skipped_malformed"].(float64) != 2 || scan["rows_kept"].(float64) != 4 {
		t.Fatalf("tricky scan counters: %v", scan)
	}
	byPid := map[float64]map[string]any{}
	for _, it := range rows {
		row := it.(map[string]any)
		byPid[row["pid"].(float64)] = row
		cmd, has := row["cmdline"].(string)
		if !has {
			t.Fatalf("row missing cmdline: %v", row)
		}
		if strings.Contains(cmd, "BRED_SECRET") || strings.Contains(cmd, "TRICH_SECRET") ||
			strings.Contains(cmd, "cmdline-decoy") || strings.Contains(cmd, "--password=BRED") {
			t.Fatalf("row leaked raw cmdline: %v", row)
		}
		if !strings.Contains(cmd, "--password=[redacted]") {
			t.Fatalf("cmdline password value not redacted: %v", cmd)
		}
		if row["cmdline_truncated"] != false {
			t.Fatalf("short fixture cmdline marked truncated: %v", row)
		}
		if row["user"] != "root" || row["uid"].(float64) != 0 {
			t.Fatalf("fixture user/uid mapping: %v", row)
		}
	}
	if byPid[10]["comm"] != "weird (proc) name )" {
		t.Fatalf("last-paren comm parse failed: %v", byPid[10]["comm"])
	}
	if byPid[11]["rss_bytes"].(float64) != 16*float64(os.Getpagesize()) {
		t.Fatalf("stat rss fallback failed: %v", byPid[11]["rss_bytes"])
	}
	if byPid[12]["comm"] != "twelve stat" || byPid[17]["comm"] != "seventeen" {
		t.Fatalf("comm fallbacks failed: %v / %v", byPid[12]["comm"], byPid[17]["comm"])
	}

	// Mutate ticks and vanish one PID to exercise scan path again.
	tick := procCall(t, svc, ioc, `{"v":1,"id":"tick","op":"processes","action":"tick"}`)
	if tick["ok"] != true {
		t.Fatalf("tick failed: %v", tick)
	}
	sawCmdline := false
	for _, rel := range opened {
		low := strings.ToLower(rel)
		if strings.Contains(low, "environ") {
			t.Fatalf("sampler opened forbidden path: %s", rel)
		}
		if strings.Contains(low, "cmdline") {
			sawCmdline = true
		}
	}
	if !sawCmdline {
		t.Fatal("sampler did not read bounded cmdline")
	}
	if len(opened) == 0 {
		t.Fatal("open observer saw no proc reads")
	}
	all := ioc.allText()
	state := procCall(t, svc, ioc, `{"v":1,"id":"state","op":"state"}`)
	stateText, _ := state["state"].(string)
	frameText, _ := state["frame"].(string)
	all += stateText + frameText + ioc.allText()
	if strings.Contains(all, "TRICH_SECRET_SHOULD_NOT_BE_READ") ||
		strings.Contains(all, "BRED_SECRET_SHOULD_NOT_BE_READ") ||
		strings.Contains(all, "ENV-DECOY") || strings.Contains(all, "cmdline-decoy") {
		t.Fatal("secret sentinel or decoy leaked into outputs")
	}
}

func copyProcTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, 0644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestProcessesCPUDeltaAndVanish(t *testing.T) {
	root := filepath.Join(t.TempDir(), "tricky")
	copyProcTree(t, procFixturePath(t, "tricky"), root)
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, root, "edit", "host", true)
	defer svc.closeAsync()
	procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)

	// pid 10 utime 5->25 (+20), stime 2->7 (+5) => 25 ticks / 100Hz / 1s = 25%.
	statPath := filepath.Join(root, "10", "stat")
	text, err := os.ReadFile(statPath)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimRight(string(text), "\r\n")
	lp := strings.LastIndexByte(line, ')')
	pre, rest := line[:lp+1], strings.Fields(line[lp+1:])
	rest[11] = "25"
	rest[12] = "7"
	if err := os.WriteFile(statPath, []byte(pre+" "+strings.Join(rest, " ")+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// Aggregate CPU: user +10, system +5, idle +80, softirq +5 => total 100.
	sysPath := filepath.Join(root, "stat")
	sysText, _ := os.ReadFile(sysPath)
	lines := strings.Split(string(sysText), "\n")
	fields := strings.Fields(lines[0])
	deltas := []int{10, 0, 5, 80, 0, 0, 5, 0}
	for i := 0; i < 8; i++ {
		v, _ := parseDecimalNonNeg(fields[i+1])
		fields[i+1] = itoa64(v + int64(deltas[i]))
	}
	lines[0] = strings.Join(fields, " ")
	// Per-CPU deltas: cpu0 user+10 idle+80 softirq+10; cpu1 system+5 idle+95.
	for _, spec := range []struct {
		line int
		add  [8]int64
	}{
		{1, [8]int64{10, 0, 0, 80, 0, 0, 10, 0}},
		{2, [8]int64{0, 0, 5, 95, 0, 0, 0, 0}},
	} {
		f := strings.Fields(lines[spec.line])
		for i := 0; i < 8; i++ {
			v, _ := parseDecimalNonNeg(f[i+1])
			f[i+1] = itoa64(v + spec.add[i])
		}
		lines[spec.line] = strings.Join(f, " ")
	}
	os.WriteFile(sysPath, []byte(strings.Join(lines, "\n")), 0644)
	if err := os.RemoveAll(filepath.Join(root, "17")); err != nil {
		t.Fatal(err)
	}

	tick := procCall(t, svc, ioc, `{"v":1,"id":"tick","op":"processes","action":"tick"}`)
	if tick["ok"] != true || tick["sample"].(float64) != 1 || tick["sampled_at"].(float64) != 1000 {
		t.Fatalf("tick metadata: %v", tick)
	}
	p := procPayloadFromResp(t, tick)
	rows := p["rows"].([]any)
	if len(rows) != 3 {
		t.Fatalf("vanished pid not dropped, rows=%v", rows)
	}
	got := map[float64]map[string]any{}
	for _, it := range rows {
		row := it.(map[string]any)
		got[row["pid"].(float64)] = row
	}
	if got[10]["cpu_pct"].(float64) != 25 || got[10]["cpu_pct_ready"] != true {
		t.Fatalf("pid10 cpu delta wrong: %v", got[10])
	}
	cpu := p["summary"].(map[string]any)["cpu"].(map[string]any)
	if cpu["ready"] != true || cpu["user_pct"].(float64) != 10 || cpu["system_pct"].(float64) != 5 ||
		cpu["idle_pct"].(float64) != 80 || cpu["softirq_pct"].(float64) != 5 || cpu["busy_pct"].(float64) != 20 {
		t.Fatalf("summary cpu delta wrong: %v", cpu)
	}
	perCPU, _ := cpu["per_cpu"].([]any)
	if len(perCPU) != 2 {
		t.Fatalf("per_cpu entries missing: %v", cpu["per_cpu"])
	}
	c0 := perCPU[0].(map[string]any)
	c1 := perCPU[1].(map[string]any)
	if c0["index"].(float64) != 0 || c0["ready"] != true || c0["user_pct"].(float64) != 10 ||
		c0["idle_pct"].(float64) != 80 || c0["softirq_pct"].(float64) != 10 || c0["busy_pct"].(float64) != 20 {
		t.Fatalf("cpu0 delta wrong: %v", c0)
	}
	if c1["index"].(float64) != 1 || c1["ready"] != true || c1["system_pct"].(float64) != 5 ||
		c1["idle_pct"].(float64) != 95 || c1["busy_pct"].(float64) != 5 {
		t.Fatalf("cpu1 delta wrong: %v", c1)
	}
	// Reappearance resets baseline.
	copyProcTree(t, filepath.Join(procFixturePath(t, "tricky"), "17"), filepath.Join(root, "17"))
	tick2 := procCall(t, svc, ioc, `{"v":1,"id":"tick2","op":"processes","action":"tick"}`)
	p2 := procPayloadFromResp(t, tick2)
	found := false
	for _, it := range p2["rows"].([]any) {
		row := it.(map[string]any)
		if row["pid"].(float64) == 17 {
			found = true
			if row["cpu_pct_ready"] != false || row["cpu_pct"].(float64) != 0 {
				t.Fatalf("reappeared pid baseline not reset: %v", row)
			}
		}
	}
	if !found {
		t.Fatal("reappeared pid17 missing")
	}
}

func itoa64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestProcessesSortResetsPaneScrollToTop(t *testing.T) {
	root := filepath.Join(t.TempDir(), "many")
	copyProcTree(t, procFixturePath(t, "basic"), root)
	addProcFixturePids(t, root, 1001, 36)
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, root, "command", "host", true)
	defer svc.closeAsync()

	opened := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := opened["processes"].(map[string]any)
	if int(p["row_count"].(float64)) != 39 {
		t.Fatalf("fixture row count want 39 got %v", p["row_count"])
	}
	rev0 := p["revision"].(float64)
	scroll := procCall(t, svc, ioc, `{"v":1,"id":"sc1","op":"processes","action":"scroll","y":9999}`)
	maxY := int(scroll["scroll"].(map[string]any)["y"].(float64))
	if maxY <= 0 {
		t.Fatalf("fixture scroll max too small: %d", maxY)
	}
	pane := svc.vm.activePaneState()
	if pane == nil || pane.ScrollY != maxY {
		t.Fatalf("pane scroll setup want %d: %v", maxY, pane)
	}

	// Repeating the active sort (P while already cpu_pct desc) still returns
	// the table to its head; this is a scroll-only mutation with seq++ but no
	// process payload revision bump.
	seqBefore := scroll["seq"].(float64)
	same := procCall(t, svc, ioc, `{"v":1,"id":"p1","op":"processes","action":"sort","key":"cpu_pct","direction":"desc"}`)
	if same["ok"] != true || same["changed"] != true || same["scroll_reset"] != true ||
		same["seq"].(float64) != seqBefore+1 || same["revision"].(float64) != rev0 {
		t.Fatalf("same-sort scroll reset mismatch: %v", same)
	}
	if pane.ScrollY != 0 {
		t.Fatalf("same-sort pane scroll not reset: %d", pane.ScrollY)
	}
	sameP := procPayloadFromResp(t, same)
	if sameP["row_start"].(float64) != 0 || sameP["revision"].(float64) != rev0 {
		t.Fatalf("same-sort payload row_start/revision mismatch: %v", sameP)
	}

	// At scroll 0 the repeated same sort remains a pure no-op.
	noop := procCall(t, svc, ioc, `{"v":1,"id":"p2","op":"processes","action":"sort","key":"cpu_pct","direction":"desc"}`)
	if noop["ok"] != true || noop["changed"] != false || noop["no_mutation"] != true ||
		noop["seq"].(float64) != seqBefore+1 {
		t.Fatalf("top same-sort no-op mismatch: %v", noop)
	}
	if _, has := noop["scroll_reset"]; has {
		t.Fatalf("top same-sort no-op unexpectedly reset scroll: %v", noop)
	}

	// A sort change also resets the scroll and bumps the process revision.
	scroll = procCall(t, svc, ioc, `{"v":1,"id":"sc2","op":"processes","action":"scroll","y":9999}`)
	if pane.ScrollY != maxY {
		t.Fatalf("second scroll setup want %d got %d", maxY, pane.ScrollY)
	}
	seqBefore = scroll["seq"].(float64)
	changed := procCall(t, svc, ioc, `{"v":1,"id":"pid","op":"processes","action":"sort","key":"pid","direction":"asc"}`)
	if changed["ok"] != true || changed["changed"] != true ||
		changed["seq"].(float64) != seqBefore+1 || changed["revision"].(float64) != rev0+1 {
		t.Fatalf("changed sort mismatch: %v", changed)
	}
	if pane.ScrollY != 0 {
		t.Fatalf("changed sort pane scroll not reset: %d", pane.ScrollY)
	}
	changedP := procPayloadFromResp(t, changed)
	if changedP["row_start"].(float64) != 0 ||
		changedP["sort"].(map[string]any)["key"] != "pid" ||
		changedP["sort"].(map[string]any)["direction"] != "asc" {
		t.Fatalf("changed sort payload mismatch: %v", changedP)
	}
}

func treeRowIDs(p map[string]any) []string {
	rows, _ := p["rows"].([]any)
	out := make([]string, 0, len(rows))
	for _, it := range rows {
		row, _ := it.(map[string]any)
		out = append(out, row["id"].(string))
	}
	return out
}

func treeRowDepths(p map[string]any) []int {
	rows, _ := p["rows"].([]any)
	out := make([]int, 0, len(rows))
	for _, it := range rows {
		row, _ := it.(map[string]any)
		depth := 0
		if v, ok := row["depth"].(float64); ok {
			depth = int(v)
		}
		out = append(out, depth)
	}
	return out
}

func TestProcessesPauseToggleAndManualTick(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "basic"), "edit", "host", true)
	defer svc.closeAsync()
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := r["processes"].(map[string]any)
	if p["paused"] != false {
		t.Fatalf("pause should default off: %v", p["paused"])
	}
	seq0 := r["seq"].(float64)
	rev0 := p["revision"].(float64)
	sample0 := p["summary"].(map[string]any)["sample"].(float64)
	sampled0 := p["summary"].(map[string]any)["sampled_at"].(float64)

	// S/toggle-pause: freezes sampling state without touching rows/config.
	pause := procCall(t, svc, ioc, `{"v":1,"id":"p","op":"processes","action":"toggle-pause"}`)
	if pause["ok"] != true || pause["changed"] != true || pause["paused"] != true ||
		pause["seq"].(float64) != seq0+1 || pause["revision"].(float64) != rev0+1 {
		t.Fatalf("toggle-pause on mismatch: %v", pause)
	}
	pp := procPayloadFromResp(t, pause)
	if pp["paused"] != true || strings.Join(treeRowIDs(pp), ",") != "1:100,1001:500,1002:600" {
		t.Fatalf("paused payload mismatch: %v", pp)
	}
	seqPause := pause["seq"].(float64)
	revPause := pp["revision"].(float64)

	noop := procCall(t, svc, ioc, `{"v":1,"id":"n","op":"processes","action":"toggle-pause","paused":true}`)
	if noop["ok"] != true || noop["changed"] != false || noop["no_mutation"] != true ||
		noop["paused"] != true || noop["seq"].(float64) != seqPause ||
		noop["revision"].(float64) != revPause {
		t.Fatalf("same paused state should no-op: %v", noop)
	}
	noToggle := procCall(t, svc, ioc, `{"v":1,"id":"nt","op":"processes","action":"toggle-pause","toggle":false}`)
	if noToggle["ok"] != true || noToggle["changed"] != false ||
		noToggle["no_mutation"] != true || noToggle["seq"].(float64) != seqPause {
		t.Fatalf("toggle:false pause should no-op: %v", noToggle)
	}
	bad := procCall(t, svc, ioc, `{"v":1,"id":"bad","op":"processes","action":"toggle-pause","paused":"yes"}`)
	if bad["ok"] != false || bad["code"] != "invalid_request" || bad["no_mutation"] != true ||
		bad["seq"].(float64) != seqPause {
		t.Fatalf("bad paused type should reject no-op: %v", bad)
	}

	// Manual timer ticks are frozen while paused (no clock/sample/revision).
	tick := procCall(t, svc, ioc, `{"v":1,"id":"tk","op":"processes","action":"tick"}`)
	if tick["ok"] != true || tick["action"] != "tick" || tick["changed"] != false ||
		tick["no_mutation"] != true || tick["paused"] != true ||
		tick["sample"].(float64) != sample0 || tick["sampled_at"].(float64) != sampled0 ||
		tick["revision"].(float64) != revPause || tick["seq"].(float64) != seqPause {
		t.Fatalf("paused tick should no-op: %v", tick)
	}
	// Explicit refresh still performs one one-shot scan while paused.
	ref := procCall(t, svc, ioc, `{"v":1,"id":"rf","op":"processes","action":"refresh"}`)
	if ref["ok"] != true || ref["action"] != "refresh" || ref["paused"] != true ||
		ref["sample"].(float64) != sample0+1 || ref["sampled_at"].(float64) != sampled0 ||
		ref["seq"].(float64) != seqPause {
		t.Fatalf("paused explicit refresh mismatch: %v", ref)
	}
	if procPayloadFromResp(t, ref)["paused"] != true {
		t.Fatal("refresh while paused lost paused flag")
	}

	// Resume restores manual ticking and keeps rows/config.
	resume := procCall(t, svc, ioc, `{"v":1,"id":"res","op":"processes","action":"toggle-pause","paused":false}`)
	if resume["ok"] != true || resume["changed"] != true || resume["paused"] != false ||
		resume["seq"].(float64) != seqPause+1 {
		t.Fatalf("toggle-pause off mismatch: %v", resume)
	}
	tick2 := procCall(t, svc, ioc, `{"v":1,"id":"tk2","op":"processes","action":"tick"}`)
	if tick2["ok"] != true || tick2["paused"] != false ||
		tick2["sample"].(float64) != sample0+2 ||
		tick2["sampled_at"].(float64) != sampled0+1000 {
		t.Fatalf("resumed tick mismatch: %v", tick2)
	}
}

func TestProcessesTreeOrderFilterAndToggle(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "basic"), "command", "host", true)
	defer svc.closeAsync()
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := r["processes"].(map[string]any)
	if p["show_tree"] != false {
		t.Fatalf("tree mode should default off: %v", p["show_tree"])
	}
	if got := treeRowIDs(p); strings.Join(got, ",") != "1:100,1001:500,1002:600" {
		t.Fatalf("flat baseline order mismatch: %v", got)
	}

	// t/toggle-tree: parent-before-child order + additive depth (root omitted/0).
	tog := procCall(t, svc, ioc, `{"v":1,"id":"tree","op":"processes","action":"toggle-tree"}`)
	if tog["ok"] != true || tog["changed"] != true || tog["show_tree"] != true {
		t.Fatalf("toggle-tree on mismatch: %v", tog)
	}
	p = procPayloadFromResp(t, tog)
	if p["show_tree"] != true || strings.Join(treeRowIDs(p), ",") != "1:100,1001:500,1002:600" ||
		strings.Join(intsToCSV(treeRowDepths(p)), ",") != "0,1,1" {
		t.Fatalf("tree payload mismatch: ids=%v depths=%v", treeRowIDs(p), treeRowDepths(p))
	}
	rows := p["rows"].([]any)
	if _, has := rows[0].(map[string]any)["depth"]; has {
		t.Fatalf("root depth 0 should be omitted from wire row: %v", rows[0])
	}
	if rows[1].(map[string]any)["depth"].(float64) != 1 {
		t.Fatalf("child depth missing: %v", rows[1])
	}
	sv := tog["view"].(map[string]any)["views"].([]any)[0].(map[string]any)
	for _, it := range sv["rows"].([]any) {
		sr := it.(map[string]any)
		if sr["id"] == "1001:500" {
			cmdCell := sr["cells"].([]any)[11].(map[string]any)["text"].(string)
			if !strings.HasPrefix(cmdCell, "  proc-1001") {
				t.Fatalf("tree surface command cell indent missing: %q", cmdCell)
			}
		}
	}
	// Sibling-local sorting: pid desc preserves root 1 then reorders siblings.
	srt := procCall(t, svc, ioc, `{"v":1,"id":"sort","op":"processes","action":"sort","key":"pid","direction":"desc"}`)
	p = procPayloadFromResp(t, srt)
	if strings.Join(treeRowIDs(p), ",") != "1:100,1002:600,1001:500" ||
		strings.Join(intsToCSV(treeRowDepths(p)), ",") != "0,1,1" {
		t.Fatalf("tree sibling sort mismatch: ids=%v depths=%v", treeRowIDs(p), treeRowDepths(p))
	}

	// Filter keeps ancestor chain: matching worker keeps init -> worker.
	filt := procCall(t, svc, ioc, `{"v":1,"id":"f","op":"processes","action":"filter","value":"worker"}`)
	p = procPayloadFromResp(t, filt)
	if p["filtered_count"].(float64) != 2 ||
		strings.Join(treeRowIDs(p), ",") != "1:100,1002:600" ||
		strings.Join(intsToCSV(treeRowDepths(p)), ",") != "0,1" {
		t.Fatalf("tree filter ancestors mismatch: rows=%v depths=%v", treeRowIDs(p), treeRowDepths(p))
	}
	clear := procCall(t, svc, ioc, `{"v":1,"id":"cf","op":"processes","action":"clear-filter"}`)
	if got := treeRowIDs(procPayloadFromResp(t, clear)); len(got) != 3 {
		t.Fatalf("tree clear-filter row count: %v", got)
	}

	// Explicit same visibility is a no-op; toggle:false is a no-op; bad type errors.
	noop := procCall(t, svc, ioc, `{"v":1,"id":"n","op":"processes","action":"toggle-tree","visible":true}`)
	if noop["changed"] != false || noop["no_mutation"] != true || noop["show_tree"] != true {
		t.Fatalf("same tree visible should no-op: %v", noop)
	}
	noToggle := procCall(t, svc, ioc, `{"v":1,"id":"nt","op":"processes","action":"toggle-tree","toggle":false}`)
	if noToggle["changed"] != false || noToggle["no_mutation"] != true || noToggle["show_tree"] != true {
		t.Fatalf("tree toggle:false should no-op: %v", noToggle)
	}
	bad := procCall(t, svc, ioc, `{"v":1,"id":"bad","op":"processes","action":"toggle-tree","visible":"yes"}`)
	if bad["ok"] != false || bad["code"] != "invalid_request" || bad["no_mutation"] != true {
		t.Fatalf("bad tree visible should reject no-op: %v", bad)
	}

	// Toggle off restores flat sorted order and strips indentation/depth.
	off := procCall(t, svc, ioc, `{"v":1,"id":"off","op":"processes","action":"toggle-tree","visible":false}`)
	p = procPayloadFromResp(t, off)
	if off["ok"] != true || off["changed"] != true || off["show_tree"] != false ||
		p["show_tree"] != false || strings.Join(treeRowIDs(p), ",") != "1002:600,1001:500,1:100" {
		t.Fatalf("toggle-tree off mismatch: %v rows=%v", off, treeRowIDs(p))
	}
	for _, it := range p["rows"].([]any) {
		row := it.(map[string]any)
		if _, has := row["depth"]; has {
			t.Fatalf("flat row retained depth: %v", row)
		}
	}
}

func intsToCSV(v []int) []string {
	out := make([]string, len(v))
	for i, n := range v {
		out[i] = strconv.Itoa(n)
	}
	return out
}

func TestProcessesTreeCyclesOrphansAndScrollReset(t *testing.T) {
	st := &processesState{
		SortKey: "pid", SortDir: "asc", ShowTree: true,
		Rows: []processesRow{
			{ID: "10:1", PID: 10, PPID: 20, Comm: "cycle-a", Starttime: 1},
			{ID: "20:1", PID: 20, PPID: 10, Comm: "cycle-b", Starttime: 1},
			{ID: "30:1", PID: 30, PPID: 999, Comm: "orphan", Starttime: 1},
			{ID: "40:1", PID: 40, PPID: 30, Comm: "orphan-kid", Starttime: 1},
			{ID: "50:1", PID: 50, PPID: 50, Comm: "self-parent", Starttime: 1},
		},
	}
	rows := processesFilteredSorted(st)
	if len(rows) != 5 {
		t.Fatalf("cycle/orphan tree must keep every row once: %v", rows)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.ID] {
			t.Fatalf("duplicate row in tree: %s", r.ID)
		}
		seen[r.ID] = true
		if r.Depth < 0 {
			t.Fatalf("negative depth: %+v", r)
		}
	}
	wantOrder := []string{"30:1", "40:1", "50:1", "10:1", "20:1"}
	for i, id := range wantOrder {
		if rows[i].ID != id {
			t.Fatalf("tree cycle/orphan order[%d] want %s got %s (%v)", i, id, rows[i].ID, rows)
		}
	}
	if rows[1].Depth != 1 || rows[4].Depth != 1 {
		t.Fatalf("expected orphan-kid and cycle child depth 1: %+v", rows)
	}

	// Toggling tree resets all pane occurrences to the table head.
	root := filepath.Join(t.TempDir(), "many")
	copyProcTree(t, procFixturePath(t, "basic"), root)
	addProcFixturePids(t, root, 1001, 36)
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, root, "command", "host", true)
	defer svc.closeAsync()
	procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	scroll := procCall(t, svc, ioc, `{"v":1,"id":"sc","op":"processes","action":"scroll","y":9999}`)
	if int(scroll["scroll"].(map[string]any)["y"].(float64)) <= 0 {
		t.Fatalf("fixture scroll max too small: %v", scroll)
	}
	pane := svc.vm.activePaneState()
	on := procCall(t, svc, ioc, `{"v":1,"id":"ton","op":"processes","action":"toggle-tree"}`)
	p := procPayloadFromResp(t, on)
	if on["ok"] != true || p["show_tree"] != true || p["row_start"].(float64) != 0 || pane.ScrollY != 0 {
		t.Fatalf("tree on did not reset scroll to head: resp=%v pane=%v payload=%v", on, pane.ScrollY, p["row_start"])
	}
	procCall(t, svc, ioc, `{"v":1,"id":"sc2","op":"processes","action":"scroll","y":9999}`)
	if pane.ScrollY == 0 {
		t.Fatal("second scroll did not move")
	}
	off := procCall(t, svc, ioc, `{"v":1,"id":"toff","op":"processes","action":"toggle-tree"}`)
	p = procPayloadFromResp(t, off)
	if off["ok"] != true || p["show_tree"] != false || p["row_start"].(float64) != 0 || pane.ScrollY != 0 {
		t.Fatalf("tree off did not reset scroll to head: resp=%v pane=%v payload=%v", off, pane.ScrollY, p["row_start"])
	}
}

func TestProcessesRestoreConfigAndValidation(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "basic"), "command", "host", true)
	defer svc.closeAsync()
	svc.restorePath = restorePath
	procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	procCall(t, svc, ioc, `{"v":1,"id":"s","op":"processes","action":"sort","key":"pid","direction":"asc"}`)
	procCall(t, svc, ioc, `{"v":1,"id":"f","op":"processes","action":"filter","value":"proc"}`)
	procCall(t, svc, ioc, `{"v":1,"id":"m","op":"processes","action":"move","delta":1}`)
	save := procCall(t, svc, ioc, `{"v":1,"id":"rs","op":"restore-save"}`)
	if save["ok"] != true {
		t.Fatalf("restore-save failed: %v", save)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	var rf map[string]any
	if err := json.Unmarshal(data, &rf); err != nil {
		t.Fatal(err)
	}
	views := rf["views"].([]any)
	if len(views) != 1 {
		t.Fatalf("restore views len: %d", len(views))
	}
	rv := views[0].(map[string]any)
	pr := rv["processes"].(map[string]any)
	if pr["filter"] != "proc" || pr["selected_id"] != "1001:500" {
		t.Fatalf("restored processes config mismatch: %v", pr)
	}
	if _, has := pr["rows"]; has {
		t.Fatal("restore persisted rows")
	}
	if _, has := pr["summary"]; has {
		t.Fatal("restore persisted summary")
	}
	text := string(data)
	if strings.Contains(text, "TRICH_SECRET_SHOULD_NOT_BE_READ") || strings.Contains(text, "proc one") {
		t.Fatal("restore leaked process data")
	}

	// Fresh service load reconciles saved selected_id.
	svc2, ioc2 := newProcTestService(t, work, procFixturePath(t, "basic"), "command", "host", true)
	defer svc2.closeAsync()
	svc2.restorePath = restorePath
	if _, err := svc2.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	view := procCall(t, svc2, ioc2, `{"v":1,"id":"v","op":"view"}`)
	p := procPayloadFromResp(t, view)
	if p["filter"] != "proc" || p["row_count"].(float64) != 1 {
		t.Fatalf("restored config/filter mismatch: %v", p)
	}
	if p["cursor"].(map[string]any)["row_id"] != "1001:500" {
		t.Fatalf("restored selected_id reconciliation: %v", p["cursor"])
	}

	// Transactional validation rejection cases.
	base := map[string]any{}
	if err := json.Unmarshal(data, &base); err != nil {
		t.Fatal(err)
	}
	badJSONs := []string{}
	mk := func(mut func(rf map[string]any)) []byte {
		cp := map[string]any{}
		raw, _ := json.Marshal(base)
		json.Unmarshal(raw, &cp)
		mut(cp)
		out, _ := json.Marshal(cp)
		return out
	}
	badJSONs = append(badJSONs,
		string(mk(func(rf map[string]any) {
			views := rf["views"].([]any)
			views = append(views, map[string]any{"id": "view-1", "kind": "output", "surface": "shell", "title": "shell", "processes": nil})
			rf["views"] = views
		})),
		string(mk(func(rf map[string]any) {
			rf["views"].([]any)[0].(map[string]any)["buffer"] = "x.txt"
		})),
		string(mk(func(rf map[string]any) {
			vs := rf["views"].([]any)
			vs = append(vs, map[string]any{"id": "view-1", "kind": "processes", "surface": "top", "title": "top",
				"processes": map[string]any{"sort": map[string]any{"key": "pid", "direction": "asc"}, "filter": "", "cursor": 0}})
			rf["views"] = vs
		})),
		string(mk(func(rf map[string]any) {
			rf["views"].([]any)[0].(map[string]any)["processes"].(map[string]any)["sort"] = map[string]any{"key": "bogus", "direction": "asc"}
		})),
		string(mk(func(rf map[string]any) {
			rf["views"].([]any)[0].(map[string]any)["processes"].(map[string]any)["filter"] = "bad\x01"
		})),
		string(mk(func(rf map[string]any) {
			rf["views"].([]any)[0].(map[string]any)["processes"].(map[string]any)["cursor"] = -1
		})),
		string(mk(func(rf map[string]any) {
			rf["views"].([]any)[0].(map[string]any)["processes"].(map[string]any)["selected_id"] = strings.Repeat("x", 65)
		})),
	)
	for i, bad := range badJSONs {
		badSvc, _ := newProcTestService(t, work, procFixturePath(t, "basic"), "command", "host", true)
		err := badSvc.loadRestoreBytes([]byte(bad))
		if err != nil {
			badSvc.closeAsync()
			t.Fatalf("bad restore case %d unexpectedly aborted: %v", i, err)
		}
		if badSvc.restoreSalvage.empty() {
			badSvc.closeAsync()
			t.Fatalf("bad restore case %d missing salvage diagnostic", i)
		}
		if strings.Contains(badSvc.restoreSalvage.summaryLine(), "TRICH_SECRET") {
			badSvc.closeAsync()
			t.Fatalf("restore salvage echoed secret")
		}
		switch i {
		case 0:
			if badSvc.vm.byID["view-1"] != nil || badSvc.vm.byID["view-0"] == nil {
				badSvc.closeAsync()
				t.Fatalf("malformed output processes field not skipped/quarantined")
			}
		case 1:
			if badSvc.vm.byID["view-0"] != nil {
				badSvc.closeAsync()
				t.Fatalf("malformed processes view with buffer field restored")
			}
		case 2:
			if badSvc.vm.byID["view-1"] != nil || len(badSvc.vm.views) != 1 {
				badSvc.closeAsync()
				t.Fatalf("duplicate processes view not skipped")
			}
		case 3:
			if rec := badSvc.vm.byID["view-0"]; rec == nil || rec.Processes == nil ||
				!validProcessesSortKey(rec.Processes.SortKey) {
				badSvc.closeAsync()
				t.Fatalf("invalid processes sort not repaired: %+v", rec)
			}
		case 4:
			if rec := badSvc.vm.byID["view-0"]; rec == nil || rec.Processes == nil ||
				rec.Processes.Filter != "" {
				badSvc.closeAsync()
				t.Fatalf("invalid processes filter not cleared: %+v", rec)
			}
		case 5:
			if rec := badSvc.vm.byID["view-0"]; rec == nil || rec.Processes == nil ||
				rec.Processes.Cursor < 0 {
				badSvc.closeAsync()
				t.Fatalf("invalid processes cursor not clamped: %+v", rec)
			}
		case 6:
			if rec := badSvc.vm.byID["view-0"]; rec == nil || rec.Processes == nil ||
				len(rec.Processes.SelectedID) > 64 {
				badSvc.closeAsync()
				t.Fatalf("invalid processes selected_id not cleared: %+v", rec)
			}
		}
		badSvc.closeAsync()
	}
}

func TestProcessesCapabilityGrantMatrix(t *testing.T) {
	svc := newContextService(sliceNew(t.TempDir()), &saveAsCaptureIO{}, "ctx-grant", "edit", 8)
	svc.applyProcessesOptions(DefaultProcessesOptions())
	svc.hostToken = "host-secret"
	if !svc.processesGrantFor("edit", "stdio", false, false) {
		t.Fatal("host stdio edit should be granted")
	}
	if svc.processesGrantFor("read-only", "stdio", true, true) {
		t.Fatal("read-only must never be granted")
	}
	if svc.processesGrantFor("edit", "socket", true, false) {
		t.Fatal("host socket edit without host_token must be denied")
	}
	if !svc.processesGrantFor("edit", "socket", true, true) {
		t.Fatal("host socket edit with host_token+request should be granted")
	}
	if svc.processesGrantFor("edit", "socket", false, true) {
		t.Fatal("host socket edit without request must be denied")
	}
	svc.applyProcessesOptions(ProcessesOptions{Root: "/proc", TickMs: 1000, Access: "socket"})
	if svc.processesGrantFor("edit", "socket", false, false) {
		t.Fatal("socket mode without request must be denied")
	}
	if !svc.processesGrantFor("edit", "socket", true, false) {
		t.Fatal("socket mode request should be granted")
	}
	if !svc.processesGrantFor("command", "stdio", true, false) {
		t.Fatal("socket mode stdio request should be granted")
	}
	svc.applyProcessesOptions(ProcessesOptions{Root: "/proc", TickMs: 1000, Access: "off"})
	if svc.processesGrantFor("command", "stdio", true, true) {
		t.Fatal("off mode must deny")
	}
}

func restorePaneForView(node map[string]any, viewID string, fn func(map[string]any)) {
	if node == nil {
		return
	}
	if node["kind"] == "pane" && node["view"] == viewID {
		fn(node)
	}
	if children, ok := node["children"].([]any); ok {
		for _, child := range children {
			if cm, ok := child.(map[string]any); ok {
				restorePaneForView(cm, viewID, fn)
			}
		}
	}
}

func TestProcessesRestoreDefaultsClampAndUnavailable(t *testing.T) {
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "basic"), "command", "host", true)
	defer svc.closeAsync()
	svc.restorePath = restorePath
	procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	procCall(t, svc, ioc, `{"v":1,"id":"sort","op":"processes","action":"sort","key":"pid","direction":"asc"}`)
	procCall(t, svc, ioc, `{"v":1,"id":"filter","op":"processes","action":"filter","value":"proc"}`)
	procCall(t, svc, ioc, `{"v":1,"id":"move","op":"processes","action":"move","index":0}`)
	save := procCall(t, svc, ioc, `{"v":1,"id":"save","op":"restore-save"}`)
	if save["ok"] != true {
		t.Fatalf("restore-save failed: %v", save)
	}
	raw, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	var base map[string]any
	if err := json.Unmarshal(raw, &base); err != nil {
		t.Fatal(err)
	}
	viewID := "view-0"
	clone := func() map[string]any {
		b, _ := json.Marshal(base)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}
	marshal := func(m map[string]any) []byte {
		b, _ := json.Marshal(m)
		return b
	}

	// Absent/null processes object defaults; out-of-range pane scroll clamps
	// to the fresh row count (3 rows -> scroll 0).
	m := clone()
	views := m["views"].([]any)
	views[0].(map[string]any)["processes"] = nil
	layout := m["layout"].(map[string]any)
	restorePaneForView(layout["root"].(map[string]any), viewID, func(p map[string]any) {
		p["scroll"] = map[string]any{"x": 0, "y": 99}
	})
	svc2, ioc2 := newProcTestService(t, work, procFixturePath(t, "basic"), "command", "host", true)
	defer svc2.closeAsync()
	if err := svc2.loadRestoreBytes(marshal(m)); err != nil {
		t.Fatalf("null processes restore rejected: %v", err)
	}
	svc2.restorePath = restorePath
	v := procCall(t, svc2, ioc2, `{"v":1,"id":"view","op":"view"}`)
	p := procPayloadFromResp(t, v)
	st := p["summary"].(map[string]any)
	if st["state"] != "ok" || st["sample"].(float64) != 0 {
		t.Fatalf("defaults restore sample mismatch: %v", st)
	}
	if p["filter"] != "" || p["sort"].(map[string]any)["key"] != "cpu_pct" ||
		p["sort"].(map[string]any)["direction"] != "desc" {
		t.Fatalf("defaults restore config mismatch: filter=%v sort=%v", p["filter"], p["sort"])
	}
	if p["cursor"].(map[string]any)["row_id"] != "1:100" {
		t.Fatalf("defaults restore cursor mismatch: %v", p["cursor"])
	}
	// Find pane scroll in view snapshot.
	panes := v["view"].(map[string]any)["layout"].(map[string]any)
	scrollY := -1.0
	restorePaneForView(panes["root"].(map[string]any), viewID, func(pm map[string]any) {
		if sc, ok := pm["scroll"].(map[string]any); ok {
			scrollY = sc["y"].(float64)
		}
	})
	if scrollY != 0 {
		t.Fatalf("restore pane scroll not clamped: %v", scrollY)
	}

	// Stale selected_id + out-of-range cursor clamps to last fresh row.
	m = clone()
	proc := m["views"].([]any)[0].(map[string]any)["processes"].(map[string]any)
	proc["filter"] = ""
	proc["sort"] = map[string]any{"key": "pid", "direction": "asc"}
	proc["cursor"] = 999
	proc["selected_id"] = "9999:1"
	svc3, ioc3 := newProcTestService(t, work, procFixturePath(t, "basic"), "command", "host", true)
	defer svc3.closeAsync()
	if err := svc3.loadRestoreBytes(marshal(m)); err != nil {
		t.Fatalf("cursor clamp restore failed: %v", err)
	}
	p3 := procPayloadFromResp(t, procCall(t, svc3, ioc3, `{"v":1,"id":"view3","op":"view"}`))
	if p3["cursor"].(map[string]any)["row_id"] != "1002:600" ||
		p3["cursor"].(map[string]any)["row"].(float64) != 2 {
		t.Fatalf("restore cursor clamp mismatch: %v", p3["cursor"])
	}

	// Restored service with /proc unavailable is structured error state.
	missing := filepath.Join(t.TempDir(), "missing-proc")
	svcErr, iocErr := newProcTestService(t, work, missing, "command", "host", true)
	defer svcErr.closeAsync()
	if err := svcErr.loadRestoreBytes(marshal(base)); err != nil {
		t.Fatalf("unavailable proc restore load failed: %v", err)
	}
	pErr := procPayloadFromResp(t, procCall(t, svcErr, iocErr, `{"v":1,"id":"ve","op":"view"}`))
	if pErr["available"] != true || pErr["summary"].(map[string]any)["state"] != "error" ||
		pErr["summary"].(map[string]any)["error"] == "" ||
		pErr["row_count"].(float64) != 0 {
		t.Fatalf("unavailable proc restore state mismatch: %v", pErr)
	}
	if pErr["filter"] != "proc" {
		t.Fatalf("unavailable proc restore did not preserve saved config: %v", pErr["filter"])
	}

	// Successful sample then vanished /proc root -> structured stale retaining
	// last rows; recovery returns ok.
	root := filepath.Join(t.TempDir(), "proc")
	copyProcTree(t, procFixturePath(t, "basic"), root)
	svcStale, iocStale := newProcTestService(t, work, root, "command", "host", true)
	defer svcStale.closeAsync()
	procCall(t, svcStale, iocStale, `{"v":1,"id":"top","op":"top"}`)
	tick := procCall(t, svcStale, iocStale, `{"v":1,"id":"tick","op":"processes","action":"tick"}`)
	if tick["ok"] != true {
		t.Fatalf("stale setup tick failed: %v", tick)
	}
	if err := os.Rename(root, root+".away"); err != nil {
		t.Fatal(err)
	}
	tick = procCall(t, svcStale, iocStale, `{"v":1,"id":"tick2","op":"processes","action":"tick"}`)
	pStale := procPayloadFromResp(t, tick)
	sum := pStale["summary"].(map[string]any)
	if sum["state"] != "stale" || sum["stale"] != true || sum["error"] == "" ||
		pStale["row_count"].(float64) != 3 {
		t.Fatalf("vanished proc root stale state mismatch: summary=%v rows=%v", sum, pStale["row_count"])
	}
	if err := os.Rename(root+".away", root); err != nil {
		t.Fatal(err)
	}
	tick = procCall(t, svcStale, iocStale, `{"v":1,"id":"tick3","op":"processes","action":"tick"}`)
	pRecovered := procPayloadFromResp(t, tick)
	sum = pRecovered["summary"].(map[string]any)
	if sum["state"] != "ok" || sum["stale"] != false || sum["error"] != "" ||
		pRecovered["row_count"].(float64) != 3 {
		t.Fatalf("proc root recovery mismatch: %v", sum)
	}
}

func TestProcessesCmdlineRedactionAndBounds(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"nul-join", []byte("prog\x00--flag\x00value\x00"), "prog --flag value"},
		{"password-eq", []byte("prog\x00--password=SENTINEL_SECRET_VALUE"), "prog --password=[redacted]"},
		{"password-space", []byte("prog\x00--password\x00SENTINEL_VALUE\x00"), "prog --password [redacted]"},
		{"token-eq", []byte("prog\x00--token=abc123"), "prog --token=[redacted]"},
		{"api-key", []byte("prog\x00--api-key=abc"), "prog --api-key=[redacted]"},
		{"env-key", []byte("API_KEY=abc"), "API_KEY=[redacted]"},
		{"jwt", []byte("prog\x00eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcDEF123456"), "prog [redacted]"},
		{"hex", []byte("prog\x00--header\x00deadbeefcafebabe0123456789abcdef"), "prog --header [redacted]"},
		{"base64", []byte("prog\x00QWxhZGRpbjpvcGVuIHNlc2FtZQ==\x00"), "prog [redacted]"},
		{"base64url", []byte("prog\x00AbCdEfGhIjKlMnOpQrStUvWx1234\x00"), "prog [redacted]"},
		{"url-userinfo", []byte("prog\x00https://user:SENTINEL@example.test/path"), "prog [redacted]"},
		{"bearer", []byte("prog\x00Bearer\x00SENTINEL_TOKEN"), "prog [redacted] [redacted]"},
		{"abs-path", []byte("/home/matt/.cache/opencode/bin/opencode-pty/0.6.0-3a781ac5ff8bc189/opencode-pty\x00daemon\x00--runtime-dir\x00/home/matt/.local/state/opencode/pty"),
			"/home/matt/.cache/opencode/bin/opencode-pty/0.6.0-3a781ac5ff8bc189/opencode-pty daemon --runtime-dir /home/matt/.local/state/opencode/pty"},
		{"flag-path-eq", []byte("prog\x00--config=/home/matt/.config/opencode/opencode.json"), "prog --config=/home/matt/.config/opencode/opencode.json"},
		{"tilde-path", []byte("prog\x00~/projects/example/repo/README.md"), "prog ~/projects/example/repo/README.md"},
		{"relative-path", []byte("prog\x00./some/relative/path/to/file.txt"), "prog ./some/relative/path/to/file.txt"},
		{"path-with-keywords", []byte("prog\x00/home/matt/.local/state/opencode/session/token/file"), "prog /home/matt/.local/state/opencode/session/token/file"},
		{"ordinary-words", []byte("prog\x00--author=alice\x00monkey\x00--bypass"), "prog --author=alice monkey --bypass"},
		{"lowercase-long", []byte("prog\x00--label=" + strings.Repeat("z", 120)), "prog --label=" + strings.Repeat("z", 120)},
		{"sensitive-key-path", []byte("prog\x00--token-file=/home/matt/.local/state/opencode/token"), "prog --token-file=[redacted]"},
		{"private-key", []byte("prog\x00--private-key=/tmp/x"), "prog --private-key=[redacted]"},
		{"control-invalid", []byte("prog\x00a\x01b\xffc"), "prog a?b?c"},
		{"empty", []byte("\x00\x00"), ""},
	}
	for _, tc := range cases {
		got, truncated := redactProcCmdline(tc.raw)
		if got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
		if tc.name == "empty" {
			if truncated {
				t.Fatalf("empty cmdline marked truncated")
			}
		}
		if strings.Contains(got, "SENTINEL") {
			t.Fatalf("%s leaked sentinel in %q", tc.name, got)
		}
	}
	// Bounded read (max+1 bytes) truncates at a UTF-8 boundary.
	long := []byte("prog\x00" + strings.Repeat("a", 300) + "\xe2\x82\xac")
	got, truncated := redactProcCmdline(long)
	if !truncated || len(got) > processesMaxCmdlineBytes || !utf8.ValidString(got) {
		t.Fatalf("long cmdline truncation: len=%d truncated=%v valid=%v", len(got), truncated, utf8.ValidString(got))
	}
	// Truncation boundary never splits a multi-byte rune.
	prefix := []byte("prog\x00" + strings.Repeat("x", 252) + "\xe2\x82\xac")
	got2, truncated2 := redactProcCmdline(prefix)
	if !truncated2 || len(got2) > processesMaxCmdlineBytes || !utf8.ValidString(got2) {
		t.Fatalf("utf8 boundary truncation: len=%d truncated=%v valid=%v", len(got2), truncated2, utf8.ValidString(got2))
	}
}

func TestProcessesFullCommandDefaultToggleAndFallback(t *testing.T) {
	root := filepath.Join(t.TempDir(), "basic")
	copyProcTree(t, procFixturePath(t, "basic"), root)
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newProcTestService(t, work, root, "command", "host", true)
	defer svc.closeAsync()
	svc.restorePath = restorePath
	// pid1002: missing cmdline -> empty/fallback; pid1: empty cmdline -> fallback.
	os.Remove(filepath.Join(root, "1002", "cmdline"))
	os.WriteFile(filepath.Join(root, "1", "cmdline"), []byte("\x00\n"), 0644)
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := r["processes"].(map[string]any)
	if p["command_mode"] != "full" {
		t.Fatalf("default command mode not full: %v", p["command_mode"])
	}
	rows := p["rows"].([]any)
	byPID := map[float64]map[string]any{}
	for _, it := range rows {
		row := it.(map[string]any)
		byPID[row["pid"].(float64)] = row
	}
	if byPID[1002]["cmdline"] != "" || byPID[1]["cmdline"] != "" {
		t.Fatalf("missing/empty cmdline should be empty fallback: %v / %v", byPID[1002]["cmdline"], byPID[1]["cmdline"])
	}
	if !strings.HasPrefix(byPID[1001]["cmdline"].(string), "proc-1001 --password=[redacted]") {
		t.Fatalf("1001 cmdline redaction mismatch: %v", byPID[1001]["cmdline"])
	}
	// Surface cells reflect full command mode by default.
	sv := r["view"].(map[string]any)["views"].([]any)[0].(map[string]any)
	srows := sv["rows"].([]any)
	for _, it := range srows {
		sr := it.(map[string]any)
		if sr["id"] == "1001:500" {
			cells := sr["cells"].([]any)
			if len(cells) != 16 {
				t.Fatalf("cells count want 16 got %d", len(cells))
			}
			cmdCell := cells[11].(map[string]any)["text"].(string)
			if !strings.Contains(cmdCell, "proc-1001 --password=[redacted]") {
				t.Fatalf("default full command cell missing cmdline: %q", cmdCell)
			}
		}
	}
	seqBefore := r["seq"].(float64)
	revBefore := p["revision"].(float64)
	tog := procCall(t, svc, ioc, `{"v":1,"id":"tog","op":"processes","action":"toggle-command"}`)
	if tog["ok"] != true || tog["changed"] != true || tog["command_mode"] != "comm" ||
		tog["seq"].(float64) != seqBefore+1 || tog["revision"].(float64) != revBefore+1 {
		t.Fatalf("toggle-command to comm mismatch: %v", tog)
	}
	p2 := procPayloadFromResp(t, tog)
	sv2 := tog["view"].(map[string]any)["views"].([]any)[0].(map[string]any)
	for _, it := range sv2["rows"].([]any) {
		sr := it.(map[string]any)
		if sr["id"] == "1001:500" {
			cmdCell := sr["cells"].([]any)[11].(map[string]any)["text"].(string)
			if cmdCell != "proc one" {
				t.Fatalf("comm mode cell should be short comm, got %q", cmdCell)
			}
		}
	}
	// State survives tick/filter/sort/cursor/scroll.
	for _, line := range []string{
		`{"v":1,"id":"t1","op":"processes","action":"tick"}`,
		`{"v":1,"id":"s1","op":"processes","action":"sort","key":"pid","direction":"asc"}`,
		`{"v":1,"id":"f1","op":"processes","action":"filter","value":"proc"}`,
		`{"v":1,"id":"c1","op":"processes","action":"clear-filter"}`,
		`{"v":1,"id":"m1","op":"processes","action":"move","delta":1}`,
		`{"v":1,"id":"sc1","op":"processes","action":"scroll","y":0}`,
	} {
		resp := procCall(t, svc, ioc, line)
		pp := procPayloadFromResp(t, resp)
		if pp["command_mode"] != "comm" {
			t.Fatalf("command_mode lost after %s: %v", line, pp["command_mode"])
		}
	}
	// No-op toggle with explicit current mode; back to full.
	noop := procCall(t, svc, ioc, `{"v":1,"id":"n","op":"processes","action":"toggle-command","mode":"comm"}`)
	if noop["changed"] != false || noop["no_mutation"] != true {
		t.Fatalf("explicit same mode should no-op: %v", noop)
	}
	back := procCall(t, svc, ioc, `{"v":1,"id":"back","op":"processes","action":"toggle-command","mode":"full"}`)
	if back["ok"] != true || back["changed"] != true || back["command_mode"] != "full" {
		t.Fatalf("explicit full mode failed: %v", back)
	}
	// Restore saves config only (never cmdline text or command_mode).
	save := procCall(t, svc, ioc, `{"v":1,"id":"rs","op":"restore-save"}`)
	if save["ok"] != true {
		t.Fatalf("restore-save failed: %v", save)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "command_mode") || strings.Contains(text, "cmdline") ||
		strings.Contains(text, "proc-1001") || strings.Contains(text, "[redacted]") ||
		strings.Contains(text, "BRED_SECRET") || strings.Contains(text, "TRICH_SECRET") {
		t.Fatalf("restore leaked cmdline/display state: %s", text)
	}
	_ = p2
}

func addProcFixturePids(t *testing.T, root string, srcPid, count int) {
	t.Helper()
	src := filepath.Join(root, strconv.Itoa(srcPid))
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		pid := 2000 + i
		dst := filepath.Join(root, strconv.Itoa(pid))
		if err := os.MkdirAll(dst, 0755); err != nil {
			t.Fatal(err)
		}
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(src, ent.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if ent.Name() == "stat" {
				line := string(data)
				if sp := strings.IndexByte(line, ' '); sp > 0 {
					line = strconv.Itoa(pid) + line[sp:]
				}
				data = []byte(line)
			}
			if err := os.WriteFile(filepath.Join(dst, ent.Name()), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestProcessesFollowupTogglesHeaderScrollAndRestore(t *testing.T) {
	root := filepath.Join(t.TempDir(), "many")
	copyProcTree(t, procFixturePath(t, "basic"), root)
	addProcFixturePids(t, root, 1001, 36)
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newProcTestService(t, work, root, "command", "host", true)
	defer svc.closeAsync()
	svc.restorePath = restorePath

	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := r["processes"].(map[string]any)
	if p["show_per_cpu"] != true || p["show_mem_lines"] != true {
		t.Fatalf("default visibility flags mismatch: %v", p)
	}
	if p["command_mode"] != "full" {
		t.Fatalf("default command mode not full: %v", p["command_mode"])
	}
	N := int(p["row_count"].(float64))
	if N != 39 {
		t.Fatalf("fixture row count want 39 got %d", N)
	}
	st := svc.processesSingleton().Processes
	if got := processesHeaderRows(&st.Summary, true, true); got != 8 {
		t.Fatalf("default header rows want 8 got %d", got)
	}
	if got := processesHeaderRows(&st.Summary, false, true); got != 7 {
		t.Fatalf("1-hidden header rows want 7 got %d", got)
	}
	if got := processesHeaderRows(&st.Summary, true, false); got != 6 {
		t.Fatalf("m-hidden header rows want 6 got %d", got)
	}
	if got := processesHeaderRows(&st.Summary, false, false); got != 5 {
		t.Fatalf("both-hidden header rows want 5 got %d", got)
	}
	scrollY := func(t *testing.T, resp map[string]any) int {
		t.Helper()
		sc, _ := resp["scroll"].(map[string]any)
		if sc == nil {
			t.Fatalf("scroll response missing: %v", resp)
		}
		return int(sc["y"].(float64))
	}
	scroll := procCall(t, svc, ioc, `{"v":1,"id":"sc","op":"processes","action":"scroll","y":9999}`)
	defaultMax := scrollY(t, scroll)
	if defaultMax <= 3 {
		t.Fatalf("fixture scroll max too small: %d", defaultMax)
	}
	paneRows := N - defaultMax + 8
	maxFor := func(filtered, headerRows int) int {
		m := filtered - (paneRows - headerRows)
		if m < 0 {
			return 0
		}
		return m
	}
	pane := svc.vm.activePaneState()
	if pane == nil || pane.ScrollY != maxFor(N, 8) {
		t.Fatalf("pane scroll clamp default want %d: %v", maxFor(N, 8), pane)
	}

	// Toggle 1: hide per-CPU lines; header shrinks by one row, scroll clamps,
	// and state persists.
	seqBefore := scroll["seq"].(float64)
	revBefore := p["revision"].(float64)
	tog := procCall(t, svc, ioc, `{"v":1,"id":"c1","op":"processes","action":"toggle-cpu-lines"}`)
	if tog["ok"] != true || tog["changed"] != true || tog["show_per_cpu"] != false ||
		tog["seq"].(float64) != seqBefore+1 || tog["revision"].(float64) != revBefore+1 {
		t.Fatalf("toggle-cpu-lines mismatch: %v", tog)
	}
	pp := procPayloadFromResp(t, tog)
	if pp["show_per_cpu"] != false || pp["show_mem_lines"] != true ||
		pp["command_mode"] != "full" {
		t.Fatalf("toggle-cpu-lines payload flags: %v", pp)
	}
	if got := processesHeaderRows(&st.Summary, st.ShowPerCPU, st.ShowMemLines); got != 7 {
		t.Fatalf("1-hidden header rows state got %d", got)
	}
	if pane.ScrollY != maxFor(N, 7) {
		t.Fatalf("1-hidden pane scroll clamp want %d got %d", maxFor(N, 7), pane.ScrollY)
	}

	// Configure sort/filter/cursor/command mode before toggling memory lines.
	for _, line := range []string{
		`{"v":1,"id":"s","op":"processes","action":"sort","key":"mem_pct","direction":"desc"}`,
		`{"v":1,"id":"f","op":"processes","action":"filter","value":"proc"}`,
		`{"v":1,"id":"m","op":"processes","action":"move","delta":2}`,
		`{"v":1,"id":"cc","op":"processes","action":"toggle-command","mode":"comm"}`,
	} {
		if resp := procCall(t, svc, ioc, line); resp["ok"] != true {
			t.Fatalf("setup op failed %s: %v", line, resp)
		}
	}
	// Setup sort reset the table to the top; scroll to the bottom again so
	// hiding the memory lines exercises header-aware scroll clamping.
	setupScroll := procCall(t, svc, ioc, `{"v":1,"id":"sc-setup","op":"processes","action":"scroll","y":9999}`)
	setupP := procPayloadFromResp(t, setupScroll)
	if setupScroll["ok"] != true || pane.ScrollY <= maxFor(int(setupP["filtered_count"].(float64)), 5) {
		t.Fatalf("setup scroll failed: %v pane=%d", setupScroll, pane.ScrollY)
	}
	tog = procCall(t, svc, ioc, `{"v":1,"id":"m1","op":"processes","action":"toggle-mem-lines"}`)
	if tog["ok"] != true || tog["changed"] != true || tog["show_mem_lines"] != false {
		t.Fatalf("toggle-mem-lines mismatch: %v", tog)
	}
	pp = procPayloadFromResp(t, tog)
	if pp["show_per_cpu"] != false || pp["show_mem_lines"] != false ||
		pp["command_mode"] != "comm" || pp["filter"] != "proc" ||
		pp["sort"].(map[string]any)["key"] != "mem_pct" {
		t.Fatalf("state lost across toggles: %v", pp)
	}
	if got := processesHeaderRows(&st.Summary, st.ShowPerCPU, st.ShowMemLines); got != 5 {
		t.Fatalf("both-hidden header rows state got %d", got)
	}
	if got, want := pane.ScrollY, maxFor(int(pp["filtered_count"].(float64)), 5); got != want {
		t.Fatalf("both-hidden pane scroll clamp want %d got %d", want, got)
	}
	// Both flags survive sample/config/cursor/scroll operations.
	for _, line := range []string{
		`{"v":1,"id":"tk","op":"processes","action":"tick"}`,
		`{"v":1,"id":"rf","op":"processes","action":"refresh"}`,
		`{"v":1,"id":"so","op":"processes","action":"sort","key":"pid","direction":"asc"}`,
		`{"v":1,"id":"cf","op":"processes","action":"clear-filter"}`,
		`{"v":1,"id":"fl","op":"processes","action":"filter","value":"proc"}`,
		`{"v":1,"id":"mv","op":"processes","action":"move","delta":1}`,
		`{"v":1,"id":"sc2","op":"processes","action":"scroll","y":0}`,
	} {
		resp := procCall(t, svc, ioc, line)
		cur := procPayloadFromResp(t, resp)
		if cur["show_per_cpu"] != false || cur["show_mem_lines"] != false ||
			cur["command_mode"] != "comm" {
			t.Fatalf("toggle state lost after %s: %v", line, cur)
		}
	}
	// Rows/columns unaffected (process %CPU column still present).
	if pp["columns"].([]any)[8].(map[string]any)["key"] != "cpu_pct" {
		t.Fatalf("process %%CPU column lost: %v", pp["columns"])
	}

	// Explicit visible no-op / set / invalid + toggle:false no-op.
	seqNow := procCall(t, svc, ioc, `{"v":1,"id":"noop","op":"processes","action":"toggle-cpu-lines","visible":false}`)
	if seqNow["changed"] != false || seqNow["no_mutation"] != true ||
		seqNow["show_per_cpu"] != false {
		t.Fatalf("explicit same visibility should no-op: %v", seqNow)
	}
	seqVal := seqNow["seq"].(float64)
	bad := procCall(t, svc, ioc, `{"v":1,"id":"bad","op":"processes","action":"toggle-mem-lines","visible":"no"}`)
	if bad["ok"] != false || bad["code"] != "invalid_request" ||
		bad["no_mutation"] != true || bad["seq"].(float64) != seqVal {
		t.Fatalf("invalid visible should reject no-op: %v", bad)
	}
	badToggle := procCall(t, svc, ioc, `{"v":1,"id":"bt","op":"processes","action":"toggle-mem-lines","toggle":false}`)
	if badToggle["ok"] != true || badToggle["changed"] != false ||
		badToggle["no_mutation"] != true || badToggle["seq"].(float64) != seqVal {
		t.Fatalf("toggle:false should no-op: %v", badToggle)
	}
	showMem := procCall(t, svc, ioc, `{"v":1,"id":"sm","op":"processes","action":"toggle-mem-lines","visible":true}`)
	if showMem["ok"] != true || showMem["changed"] != true || showMem["show_mem_lines"] != true {
		t.Fatalf("visible true mem toggle failed: %v", showMem)
	}
	showCPU := procCall(t, svc, ioc, `{"v":1,"id":"sp","op":"processes","action":"toggle-cpu-lines","visible":true}`)
	if showCPU["ok"] != true || showCPU["changed"] != true || showCPU["show_per_cpu"] != true {
		t.Fatalf("visible true cpu toggle failed: %v", showCPU)
	}
	pp = procPayloadFromResp(t, showCPU)
	if pp["show_per_cpu"] != true || pp["show_mem_lines"] != true {
		t.Fatalf("visibility restore flags: %v", pp)
	}
	scroll = procCall(t, svc, ioc, `{"v":1,"id":"sc3","op":"processes","action":"scroll","y":9999}`)
	if got, want := scrollY(t, scroll), maxFor(int(pp["filtered_count"].(float64)), 8); got != want {
		t.Fatalf("default scroll clamp after visibility restore want %d got %d", want, got)
	}

	// Restore remains config-only and never persists visibility toggles; a
	// restored view resumes defaults (per-CPU + MiB lines visible).
	procCall(t, svc, ioc, `{"v":1,"id":"h1","op":"processes","action":"toggle-cpu-lines","visible":false}`)
	procCall(t, svc, ioc, `{"v":1,"id":"h2","op":"processes","action":"toggle-mem-lines","visible":false}`)
	procCall(t, svc, ioc, `{"v":1,"id":"h3","op":"processes","action":"toggle-tree","visible":true}`)
	procCall(t, svc, ioc, `{"v":1,"id":"h4","op":"processes","action":"toggle-pause","paused":true}`)
	save := procCall(t, svc, ioc, `{"v":1,"id":"rs","op":"restore-save"}`)
	if save["ok"] != true {
		t.Fatalf("restore-save failed: %v", save)
	}
	raw, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "show_per_cpu") ||
		strings.Contains(string(raw), "show_mem_lines") ||
		strings.Contains(string(raw), "show_tree") ||
		strings.Contains(string(raw), "paused") {
		t.Fatalf("restore persisted visibility/pause toggles: %s", raw)
	}
	svc2, ioc2 := newProcTestService(t, work, root, "command", "host", true)
	defer svc2.closeAsync()
	svc2.restorePath = restorePath
	if _, err := svc2.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	restored := procCall(t, svc2, ioc2, `{"v":1,"id":"v","op":"view"}`)
	rp := procPayloadFromResp(t, restored)
	if rp["show_per_cpu"] != true || rp["show_mem_lines"] != true ||
		rp["show_tree"] != false || rp["paused"] != false {
		t.Fatalf("restored visibility/tree/pause should default: %v", rp)
	}
}
