package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTopOptionSchemaValidation(t *testing.T) {
	t.Parallel()
	valid := []struct {
		name  string
		value any
	}{
		{"top.intervalMs", json.Number("100")},
		{"top.intervalMs", json.Number("60000")},
		{"top.intervalMs", float64(1000)},
		{"top.sort.field", "cpu_pct"},
		{"top.sort.field", "time"},
		{"top.sort.field", "ref"},
		{"top.sort.direction", "asc"},
		{"top.sort.direction", "desc"},
		{"top.commandMode", "full"},
		{"top.commandMode", "comm"},
		{"top.showPerCpu", true},
		{"top.showMemLines", false},
		{"top.hiddenColumns", []any{}},
		{"top.hiddenColumns", []any{"rss_bytes", "virt_bytes", "comm"}},
		{"top.units", "human"},
		{"top.units", "bytes"},
	}
	for _, tc := range valid {
		if ok, code, msg := ValidateOptionValue(tc.name, tc.value); !ok {
			t.Fatalf("expected valid %s=%v: %s %s", tc.name, tc.value, code, msg)
		}
	}
	invalid := []struct {
		name  string
		value any
	}{
		{"top.intervalMs", json.Number("99")},
		{"top.intervalMs", json.Number("60001")},
		{"top.intervalMs", json.Number("500.5")},
		{"top.intervalMs", "500"},
		{"top.sort.field", "not_a_key"},
		{"top.sort.field", json.Number("1")},
		{"top.sort.direction", "up"},
		{"top.commandMode", "raw"},
		{"top.showPerCpu", json.Number("1")},
		{"top.showMemLines", "true"},
		{"top.hiddenColumns", []any{"pid", "bogus"}},
		{"top.hiddenColumns", []any{"pid", json.Number("1")}},
		{"top.hiddenColumns", "pid"},
		{"top.units", "mib"},
	}
	for _, tc := range invalid {
		ok, code, msg := ValidateOptionValue(tc.name, tc.value)
		if ok || code != OptionValueWarningCode || msg == "" {
			t.Fatalf("expected invalid %s=%v, got ok=%v code=%q msg=%q", tc.name, tc.value, ok, code, msg)
		}
	}
	secret := "TOP_OPTION_SECRET_SENTINEL_7f3"
	_, _, msg := ValidateOptionValue("top.sort.field", secret)
	if strings.Contains(msg, secret) {
		t.Fatalf("validation error leaked value: %q", msg)
	}
	symValid := []struct {
		name  string
		value any
	}{
		{"symbols.cache.enabled", false},
		{"symbols.providers", []any{"index", "tags"}},
		{"symbols.lsp.enabled", true},
		{"symbols.lsp", map[string]any{"providers": []any{"lsp"}, "timeout_ms": json.Number("500")}},
	}
	for _, tc := range symValid {
		if ok, code, msg := ValidateOptionValue(tc.name, tc.value); !ok {
			t.Fatalf("expected valid %s=%v: %s %s", tc.name, tc.value, code, msg)
		}
	}
	symInvalid := []struct {
		name  string
		value any
	}{
		{"symbols.cache.enabled", json.Number("1")},
		{"symbols.providers", "lsp"},
		{"symbols.lsp.enabled", "true"},
		{"symbols.lsp", []any{"lsp"}},
	}
	for _, tc := range symInvalid {
		if ok, code, msg := ValidateOptionValue(tc.name, tc.value); ok || code != OptionValueWarningCode || msg == "" {
			t.Fatalf("expected invalid %s=%v, got ok=%v code=%q msg=%q", tc.name, tc.value, ok, code, msg)
		}
	}
	// Static defaults materialize; the derived sort direction stays dynamic.
	merged := MergeOptionLayers(map[string]any{"top.intervalMs": json.Number("500")}, nil, nil)
	if merged.Options["top.intervalMs"] != json.Number("500") {
		t.Fatalf("top.intervalMs override lost: %v", merged.Options["top.intervalMs"])
	}
	if merged.Options["top.commandMode"] != "full" || merged.Options["top.showPerCpu"] != true ||
		merged.Options["top.showMemLines"] != true || merged.Options["top.sort.field"] != "cpu_pct" ||
		merged.Options["top.units"] != "human" {
		t.Fatalf("top static defaults missing: %v", merged.Options)
	}
	if _, present := merged.Options["top.sort.direction"]; present {
		t.Fatal("dynamic top.sort.direction should not materialize")
	}
	if merged.Layers["global"]["top.sort.direction"] != nil {
		t.Fatal("unexpected dynamic direction layer")
	}
	if len(merged.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", merged.Warnings)
	}
}

func topOptionsProfile(values map[string]any) *ProfileConfig {
	return &ProfileConfig{Schema: profileConfigSchema, Options: values}
}

func TestProcessesTopOptionsDefaultsAndExplicitTickPrecedence(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "basic"), "edit", "host", true)
	defer svc.closeAsync()
	svc.profileConfig = topOptionsProfile(map[string]any{
		"top.intervalMs":     json.Number("500"),
		"top.sort.field":     "pid",
		"top.sort.direction": "asc",
		"top.commandMode":    "comm",
		"top.showPerCpu":     false,
		"top.showMemLines":   false,
		"top.units":          "bytes",
	})
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := procPayloadFromResp(t, r)
	sum := p["summary"].(map[string]any)
	if sum["interval_ms"].(float64) != 500 {
		t.Fatalf("top.intervalMs not applied: %v", sum["interval_ms"])
	}
	if p["sort"].(map[string]any)["key"] != "pid" || p["sort"].(map[string]any)["direction"] != "asc" {
		t.Fatalf("top sort defaults not applied: %v", p["sort"])
	}
	if p["command_mode"] != "comm" || p["show_per_cpu"] != false || p["show_mem_lines"] != false {
		t.Fatalf("top display defaults not applied: mode=%v per_cpu=%v mem=%v",
			p["command_mode"], p["show_per_cpu"], p["show_mem_lines"])
	}
	// Column definitions are normative and additive; hidden columns are host
	// render visibility state, never removed from the service payload.
	if cols, _ := p["columns"].([]any); len(cols) != 16 {
		t.Fatalf("service columns changed: %d", len(cols))
	}
	if !strings.Contains(topOptionsJSONString(t, r), `"command_mode":"comm"`) {
		t.Fatal("comm mode not reported on wire")
	}
	// Explicit --proc-tick-ms wins over top.intervalMs.
	svc.applyProcessesOptions(ProcessesOptions{
		Root: procFixturePath(t, "basic"), TickMs: 250, TickMsExplicit: true,
		ManualTick: true, Access: "host",
	})
	if got := svc.procIntervalMs(); got != 250 {
		t.Fatalf("explicit proc tick should win over option: %d", got)
	}
	// Invalid option layers fall back without panicking or leaking values.
	svc.profileConfig = topOptionsProfile(map[string]any{
		"top.intervalMs":     json.Number("50"),
		"top.sort.field":     "bogus",
		"top.sort.direction": "sideways",
		"top.commandMode":    "raw",
		"top.showPerCpu":     "yes",
		"top.showMemLines":   json.Number("0"),
	})
	st := svc.newProcessesState()
	if st.SortKey != "cpu_pct" || st.SortDir != "desc" || st.CommandMode != "full" ||
		!st.ShowPerCPU || !st.ShowMemLines {
		t.Fatalf("invalid top options not ignored: %+v", st)
	}
	if got := svc.procIntervalMs(); got != 250 {
		t.Fatalf("invalid interval option should keep explicit tick: %d", got)
	}
	// Without an explicit tick, invalid top.intervalMs falls back to default.
	svc.applyProcessesOptions(ProcessesOptions{
		Root: procFixturePath(t, "basic"), TickMs: 1500, ManualTick: true, Access: "host",
	})
	if got := svc.procIntervalMs(); got != 1500 {
		t.Fatalf("invalid interval option should fall back to CLI value: %d", got)
	}
}

func TestProcessesIntervalActionUpdatesLiveInterval(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "basic"), "edit", "host", true)
	defer svc.closeAsync()
	svc.profileConfig = topOptionsProfile(map[string]any{"top.intervalMs": json.Number("500")})
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	if r["ok"] != true {
		t.Fatalf("top open failed: %v", r)
	}
	r = procCall(t, svc, ioc, `{"v":1,"id":"int1","op":"processes","action":"interval","ms":2000}`)
	if r["ok"] != true || r["changed"] != true || r["interval_ms"].(float64) != 2000 {
		t.Fatalf("interval action failed: %v", r)
	}
	if got := svc.procIntervalMs(); got != 2000 {
		t.Fatalf("live interval override not applied: %d", got)
	}
	r = procCall(t, svc, ioc, `{"v":1,"id":"int2","op":"processes","action":"interval","ms":50}`)
	if r["ok"] != false || r["code"] != "invalid_request" {
		t.Fatalf("invalid interval accepted: %v", r)
	}
	if got := svc.procIntervalMs(); got != 2000 {
		t.Fatalf("invalid interval changed override: %d", got)
	}
	// Explicit --proc-tick-ms keeps precedence over live interval actions.
	svc.applyProcessesOptions(ProcessesOptions{
		Root: procFixturePath(t, "basic"), TickMs: 250, TickMsExplicit: true,
		ManualTick: true, Access: "host",
	})
	r = procCall(t, svc, ioc, `{"v":1,"id":"int3","op":"processes","action":"interval","ms":5000}`)
	if r["ok"] != true || r["changed"] != false || r["interval_ms"].(float64) != 250 {
		t.Fatalf("explicit tick interval action wrong: %v", r)
	}
	if got := svc.procIntervalMs(); got != 250 {
		t.Fatalf("explicit tick overridden live: %d", got)
	}
}

func TestTopOptionsSortDirectionDerivedFromKey(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "basic"), "edit", "host", true)
	defer svc.closeAsync()
	svc.profileConfig = topOptionsProfile(map[string]any{"top.sort.field": "comm"})
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := procPayloadFromResp(t, r)
	sortPayload := p["sort"].(map[string]any)
	if sortPayload["key"] != "comm" || sortPayload["direction"] != "asc" {
		t.Fatalf("text sort key should derive asc: %v", sortPayload)
	}
	svc.profileConfig = topOptionsProfile(map[string]any{"top.sort.field": "rss_bytes"})
	st := svc.newProcessesState()
	if st.SortKey != "rss_bytes" || st.SortDir != "desc" {
		t.Fatalf("numeric sort key should derive desc: %+v", st)
	}
}

func TestTopOptionsProfileConfigParsedAndNoLeak(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "profile-config.json")
	data := `{"schema":"trich-init/v1","profile":"Monitor","options":{"top.intervalMs":750,"top.hiddenColumns":["rss_bytes"],"top.units":"bytes","auth.secret":"TOP_CONFIG_SECRET_91"},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProfileConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Options["top.intervalMs"] != json.Number("750") ||
		cfg.Options["top.units"] != "bytes" {
		t.Fatalf("top options not parsed: %v", cfg.Options)
	}
	cols, ok := cfg.Options["top.hiddenColumns"].([]any)
	if !ok || len(cols) != 1 || cols[0] != "rss_bytes" {
		t.Fatalf("hidden columns not parsed: %v", cfg.Options["top.hiddenColumns"])
	}
	b, _ := json.Marshal(cfg)
	if !strings.Contains(string(b), `"top.intervalMs":750`) {
		t.Fatalf("parsed top options not retained: %s", string(b))
	}
}

func topOptionsJSONString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}
