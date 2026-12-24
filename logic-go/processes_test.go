package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		if _, has := row["cmdline"]; has {
			t.Fatalf("row leaked cmdline: %v", row)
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
	for _, rel := range opened {
		low := strings.ToLower(rel)
		if strings.Contains(low, "environ") || strings.Contains(low, "cmdline") {
			t.Fatalf("sampler opened forbidden path: %s", rel)
		}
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
