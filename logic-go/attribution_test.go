package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func attrFixturePath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("fixtures", "attribution"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("attribution fixture missing: %v", err)
	}
	return p
}

func copyAttrCustom(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
			return os.Chmod(target, 0700)
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		if err := os.WriteFile(target, data, 0600); err != nil {
			return err
		}
		return os.Chmod(target, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dst, 0700); err != nil {
		t.Fatal(err)
	}
}

func copyAttrFixtureOwnerOnly(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "attrib")
	copyAttrCustom(t, attrFixturePath(t), dst)
	return dst
}

func procRowsByPID(t *testing.T, p map[string]any) map[int]map[string]any {
	t.Helper()
	out := map[int]map[string]any{}
	rows, _ := p["rows"].([]any)
	for _, it := range rows {
		row, _ := it.(map[string]any)
		pid := int(row["pid"].(float64))
		out[pid] = row
	}
	return out
}

func trichOf(t *testing.T, row map[string]any) map[string]any {
	t.Helper()
	b, ok := row["trich"].(map[string]any)
	if !ok {
		t.Fatalf("row missing trich object: %v", row)
	}
	return b
}

func TestAttributionMappingSecurityAndFilters(t *testing.T) {
	var attrOpened []string
	var procOpened []string
	attribOpenObserver = func(rel string) { attrOpened = append(attrOpened, rel) }
	procOpenObserver = func(rel string) { procOpened = append(procOpened, rel) }
	defer func() {
		attribOpenObserver = nil
		procOpenObserver = nil
	}()
	attrRoot := copyAttrFixtureOwnerOnly(t)
	work := t.TempDir()
	svc, ioc := newProcTestService(t, work, procFixturePath(t, "attribution"), "command", "host", true)
	svc.procAttribRoot = attrRoot
	defer svc.closeAsync()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc.restorePath = restorePath
	r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
	p := procPayloadFromResp(t, r)
	if p["available"] != true || p["row_count"].(float64) != 9 {
		t.Fatalf("attribution fixture rows: %v", p["row_count"])
	}
	cols := p["columns"].([]any)
	if len(cols) != 12 {
		t.Fatalf("expected 12 additive columns, got %d", len(cols))
	}
	wantKeys := []string{"profile", "context", "kind", "ref"}
	for i, key := range wantKeys {
		c := cols[8+i].(map[string]any)
		if c["key"] != key {
			t.Fatalf("column %d key=%v want=%s", 8+i, c["key"], key)
		}
	}
	rows := procRowsByPID(t, p)
	cname := "trich-opencode-monitor-ctx-monitor-buf-1-aaaa1111"
	checkTrich := func(pid int, kind, profile, context, container, session string) {
		t.Helper()
		row, ok := rows[pid]
		if !ok {
			t.Fatalf("pid %d missing from rows", pid)
		}
		b := trichOf(t, row)
		got := []string{
			b["kind"].(string), str(b["profile"]), str(b["context"]),
			str(b["container"]), str(b["session"]),
		}
		want := []string{kind, profile, context, container, session}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("pid %d trich[%d]=%q want %q (trich=%v)", pid, i, got[i], want[i], b)
			}
		}
	}
	checkTrich(1, "other", "", "", "", "")
	checkTrich(2001, "service", "Monitor", "ctx-monitor", "", "")
	checkTrich(2002, "host", "Monitor", "ctx-monitor", "", "")
	checkTrich(2003, "container", "Monitor", "ctx-monitor", cname, "buf-1")
	checkTrich(2004, "agent", "Monitor", "ctx-monitor", cname, "buf-1")
	checkTrich(2005, "other", "", "", "", "")
	checkTrich(2006, "service", "Work", "ctx-work", "", "")
	checkTrich(2007, "other", "", "", "", "")
	checkTrich(2008, "host", "", "", "", "")

	sum := p["summary"].(map[string]any)
	attrs := sum["attribution"].(map[string]any)
	kinds := attrs["kinds"].(map[string]any)
	if kinds["service"].(float64) != 2 || kinds["host"].(float64) != 2 ||
		kinds["container"].(float64) != 1 || kinds["agent"].(float64) != 1 ||
		kinds["other"].(float64) != 3 || kinds["total"].(float64) != 9 {
		t.Fatalf("attribution kinds mismatch: %v", kinds)
	}
	profiles := attrs["profiles"].([]any)
	if len(profiles) != 2 {
		t.Fatalf("attribution profiles len=%d: %v", len(profiles), profiles)
	}
	pm := profiles[0].(map[string]any)
	if pm["profile"] != "Monitor" || pm["context"] != "ctx-monitor" || pm["total"].(float64) != 4 ||
		pm["service"].(float64) != 1 || pm["host"].(float64) != 1 ||
		pm["container"].(float64) != 1 || pm["agent"].(float64) != 1 {
		t.Fatalf("Monitor profile counts mismatch: %v", pm)
	}
	pw := profiles[1].(map[string]any)
	if pw["profile"] != "Work" || pw["context"] != "ctx-work" || pw["total"].(float64) != 1 ||
		pw["service"].(float64) != 1 {
		t.Fatalf("Work profile counts mismatch: %v", pw)
	}
	meta := attrs["metadata"].(map[string]any)
	if meta["available"] != true || meta["roots"].(float64) != 1 || meta["runtimes"].(float64) != 2 ||
		meta["services"].(float64) != 2 || meta["hosts"].(float64) != 1 ||
		meta["containers"].(float64) != 1 || meta["unsafe_skipped"].(float64) != 0 {
		t.Fatalf("attribution metadata counts mismatch: %v", meta)
	}
	if strings.Contains(attrJSON(r), attrRoot) || strings.Contains(attrJSON(r), "/home/person") {
		t.Fatal("attribution response leaked metadata paths")
	}

	// Filter matches existing comm/pid plus additive attribution fields.
	filter := func(value string, wantPids []int) {
		t.Helper()
		resp := procCall(t, svc, ioc, `{"v":1,"id":"f","op":"processes","action":"filter","value":"`+value+`"}`)
		if resp["ok"] != true {
			t.Fatalf("filter %q failed: %v", value, resp)
		}
		fp := procPayloadFromResp(t, resp)
		got := map[int]bool{}
		for _, it := range fp["rows"].([]any) {
			got[int(it.(map[string]any)["pid"].(float64))] = true
		}
		if len(got) != len(wantPids) {
			t.Fatalf("filter %q matched %d rows, want %d: %v", value, len(got), len(wantPids), got)
		}
		for _, pid := range wantPids {
			if !got[pid] {
				t.Fatalf("filter %q missing pid %d: %v", value, pid, got)
			}
		}
	}
	filter("Monitor", []int{2001, 2002, 2003, 2004})
	filter("service", []int{2001, 2006})
	filter("buf-1", []int{2003, 2004})
	filter("ctx-work", []int{2006})
	filter("container", []int{2003})
	// Clear filter and sort by additive columns.
	procCall(t, svc, ioc, `{"v":1,"id":"cf","op":"processes","action":"clear-filter"}`)
	sortResp := procCall(t, svc, ioc, `{"v":1,"id":"sk","op":"processes","action":"sort","key":"kind","direction":"asc"}`)
	if sortResp["ok"] != true || sortResp["sort"].(map[string]any)["key"] != "kind" {
		t.Fatalf("sort by kind failed: %v", sortResp)
	}
	sp := procPayloadFromResp(t, sortResp)
	spRows := procRowsByPID(t, sp)
	if spRows[2004]["trich"].(map[string]any)["kind"] != "agent" {
		t.Fatalf("sort response lost trich data: %v", spRows[2004])
	}
	sortResp = procCall(t, svc, ioc, `{"v":1,"id":"sp","op":"processes","action":"sort","key":"profile","direction":"asc"}`)
	if sortResp["ok"] != true {
		t.Fatalf("sort by profile failed: %v", sortResp)
	}

	// Restore saves only view config, never attribution rows/summary/profiles.
	save := procCall(t, svc, ioc, `{"v":1,"id":"rs","op":"restore-save"}`)
	if save["ok"] != true {
		t.Fatalf("restore-save failed: %v", save)
	}
	savedBytes, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	saved := string(savedBytes)
	if strings.Contains(saved, `"attribution"`) || strings.Contains(saved, `"trich"`) {
		t.Fatal("restore persisted attribution object")
	}
	var savedDoc map[string]any
	if err := json.Unmarshal(savedBytes, &savedDoc); err != nil {
		t.Fatal(err)
	}
	for _, it := range savedDoc["views"].([]any) {
		rv := it.(map[string]any)
		if rv["kind"] != viewKindProcesses {
			continue
		}
		pr := rv["processes"].(map[string]any)
		for key := range pr {
			switch key {
			case "sort", "filter", "cursor", "selected_id":
			default:
				t.Fatalf("restore processes config persisted extra key %q", key)
			}
		}
	}
	out := attrJSON(r) + attrJSON(sortResp) + attrJSON(save) + saved + ioc.allText()
	stateResp := procCall(t, svc, ioc, `{"v":1,"id":"st","op":"state"}`)
	out += attrJSON(stateResp)
	if stText, _ := stateResp["state"].(string); strings.Contains(stText, "2001:2501") {
		t.Fatal("canonical state leaked process data")
	}
	for _, secret := range []string{
		"ATTRIB_TOKEN_SENTINEL", "ATTRIB_HOSTTOKEN_SENTINEL", "ATTRIB_PASSWORD_SENTINEL",
		"ATTRIB_PATH_SENTINEL", "ATTRIB_LOG_SENTINEL", "/home/person",
		"TRICH_SECRET_SHOULD_NOT_BE_READ", "ENV-DECOY", "cmdline-decoy",
	} {
		if strings.Contains(out, secret) {
			t.Fatalf("attribution output leaked %q", secret)
		}
	}
	// Metadata reader never attempts token/credential/log/restore/env paths.
	for _, rel := range append(append([]string{}, attrOpened...), procOpened...) {
		low := strings.ToLower(rel)
		for _, bad := range []string{
			"token", "password", "auth", "secret", "environ", "cmdline", "service.log",
			"restore", "credential",
		} {
			if strings.Contains(low, bad) {
				t.Fatalf("reader attempted forbidden path %q (matched %q)", rel, bad)
			}
		}
	}
	if len(attrOpened) == 0 {
		t.Fatal("attribution reader saw no metadata opens")
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func attrJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAttributionMissingUnsafeAndSymlinkRefusal(t *testing.T) {
	work := t.TempDir()
	procRoot := procFixturePath(t, "attribution")

	// Missing metadata root: rows still succeed with stable other fallback.
	{
		var opened []string
		attribOpenObserver = func(rel string) { opened = append(opened, rel) }
		defer func() { attribOpenObserver = nil }()
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		svc, ioc := newProcTestService(t, work, procRoot, "command", "host", true)
		svc.procAttribRoot = missing
		defer svc.closeAsync()
		p := procPayloadFromResp(t, procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`))
		rows := procRowsByPID(t, p)
		if rows[2001]["trich"].(map[string]any)["kind"] != "other" {
			t.Fatalf("missing metadata did not fall back to other: %v", rows[2001])
		}
		meta := p["summary"].(map[string]any)["attribution"].(map[string]any)["metadata"].(map[string]any)
		if meta["available"] != true || meta["missing_skipped"].(float64) != 1 ||
			p["summary"].(map[string]any)["state"] != "ok" {
			t.Fatalf("missing metadata tolerance mismatch: %v / %v", meta, p["summary"])
		}
		if len(opened) != 0 {
			t.Fatalf("missing metadata root triggered opens: %v", opened)
		}
	}

	// Unsafe root mode (group/world accessible) refused without reads.
	{
		root := copyAttrFixtureOwnerOnly(t)
		if err := os.Chmod(root, 0777); err != nil {
			t.Fatal(err)
		}
		var opened []string
		attribOpenObserver = func(rel string) { opened = append(opened, rel) }
		defer func() { attribOpenObserver = nil }()
		svc, ioc := newProcTestService(t, work, procRoot, "command", "host", true)
		svc.procAttribRoot = root
		defer svc.closeAsync()
		p := procPayloadFromResp(t, procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`))
		meta := p["summary"].(map[string]any)["attribution"].(map[string]any)["metadata"].(map[string]any)
		if meta["unsafe_skipped"].(float64) < 1 {
			t.Fatalf("unsafe root not counted: %v", meta)
		}
		if len(opened) != 0 {
			t.Fatalf("unsafe metadata root triggered opens: %v", opened)
		}
		if procRowsByPID(t, p)[2001]["trich"].(map[string]any)["kind"] != "other" {
			t.Fatal("unsafe root attributed pid")
		}
	}

	// Symlinked runtime dir, symlink metadata file, loose file mode, and
	// symlinked opencode dir are all refused despite targets containing
	// otherwise-attributable metadata or sentinel secrets.
	{
		root := copyAttrFixtureOwnerOnly(t)
		external := copyAttrFixtureOwnerOnly(t)
		if err := os.RemoveAll(filepath.Join(root, "work")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(external, "work"), filepath.Join(root, "work")); err != nil {
			t.Fatal(err)
		}
		// Loose permissions on monitor/host.pid => host pid 2002 skipped.
		if err := os.Chmod(filepath.Join(root, "monitor", "host.pid"), 0644); err != nil {
			t.Fatal(err)
		}
		// Symlink opencode dir => container metadata skipped (2003/2004 other).
		if err := os.RemoveAll(filepath.Join(root, "monitor", "opencode")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(external, "monitor", "opencode"),
			filepath.Join(root, "monitor", "opencode")); err != nil {
			t.Fatal(err)
		}
		// Symlinked runtime child to external runtime containing service 2006.
		if err := os.Symlink(filepath.Join(external, "work"), filepath.Join(root, "linked-work")); err != nil {
			t.Fatal(err)
		}
		// Replace token with symlink to a sentinel file; it must never be read.
		target := filepath.Join(root, "monitor", "escape-target")
		if err := os.WriteFile(target, []byte("ATTRIB_TOKEN_SENTINEL\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(root, "monitor", "token")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, "monitor", "token")); err != nil {
			t.Fatal(err)
		}
		var attrOpened, procOpened []string
		attribOpenObserver = func(rel string) { attrOpened = append(attrOpened, rel) }
		procOpenObserver = func(rel string) { procOpened = append(procOpened, rel) }
		defer func() {
			attribOpenObserver = nil
			procOpenObserver = nil
		}()
		svc, ioc := newProcTestService(t, work, procRoot, "command", "host", true)
		svc.procAttribRoot = root
		defer svc.closeAsync()
		r := procCall(t, svc, ioc, `{"v":1,"id":"top","op":"top"}`)
		p := procPayloadFromResp(t, r)
		rows := procRowsByPID(t, p)
		if rows[2001]["trich"].(map[string]any)["kind"] != "service" {
			t.Fatalf("monitor service should remain attributed: %v", rows[2001])
		}
		if rows[2002]["trich"].(map[string]any)["kind"] != "other" {
			t.Fatalf("loose-mode host.pid should be refused: %v", rows[2002])
		}
		if rows[2003]["trich"].(map[string]any)["kind"] != "other" ||
			rows[2004]["trich"].(map[string]any)["kind"] != "other" {
			t.Fatalf("symlinked opencode metadata should be refused: %v / %v", rows[2003], rows[2004])
		}
		if rows[2006]["trich"].(map[string]any)["kind"] != "other" {
			t.Fatalf("symlinked runtime dir should be refused: %v", rows[2006])
		}
		meta := p["summary"].(map[string]any)["attribution"].(map[string]any)["metadata"].(map[string]any)
		if meta["unsafe_skipped"].(float64) < 3 {
			t.Fatalf("unsafe metadata not counted: %v", meta)
		}
		text := attrJSON(r) + ioc.allText()
		if strings.Contains(text, "ATTRIB_TOKEN_SENTINEL") || strings.Contains(text, "ATTRIB_PATH_SENTINEL") ||
			strings.Contains(text, root) || strings.Contains(text, external) {
			t.Fatal("unsafe/symlink metadata leaked into output")
		}
		for _, rel := range append(append([]string{}, attrOpened...), procOpened...) {
			low := strings.ToLower(rel)
			for _, bad := range []string{"token", "password", "auth", "secret", "environ", "cmdline", "escape-target"} {
				if strings.Contains(low, bad) {
					t.Fatalf("unsafe test opened forbidden path %q", rel)
				}
			}
		}
	}
}
