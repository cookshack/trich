package logic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func cutsReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, line string) map[string]any {
	t.Helper()
	return builtinReq(t, svc, ioc, line)
}

func cutsOpenEditable(t *testing.T, work string, svc *contextService, ioc *revealCaptureIO, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	r := cutsReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"open","op":"open-file","path":%q}`, name))
	if r["ok"] != true {
		t.Fatalf("open %s failed: %v", name, r)
	}
}

func TestCutsListNewestFirstNoMutationAndPreviewBounds(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "edit", "")
	defer svc.closeAsync()
	cutsOpenEditable(t, work, svc, ioc, "a.txt", "first\nsecond\nthird\n")

	// Seed the shared kill ring through real editor commands.
	r := cutsReq(t, svc, ioc, `{"v":1,"id":"cut1","op":"apply","event":["command","cut-line"]}`)
	if r["ok"] != true {
		t.Fatalf("first cut-line failed: %v", r)
	}
	seq := svc.seq
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"pt","op":"apply","event":["command","set-point","1"]}`)
	if r["ok"] != true {
		t.Fatalf("set-point failed: %v", r)
	}
	seq = svc.seq
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"cut2","op":"apply","event":["command","cut-line"]}`)
	if r["ok"] != true {
		t.Fatalf("second cut-line failed: %v", r)
	}
	seq = svc.seq

	beforeState := cutsReq(t, svc, ioc, `{"v":1,"id":"st0","op":"state"}`)
	beforeStateBytes, _ := beforeState["state"].(string)
	beforeFrameBytes, _ := beforeState["frame"].(string)
	beforeView := fmt.Sprintf("%v", beforeState["view"])

	r = cutsReq(t, svc, ioc, `{"v":1,"id":"cuts","op":"cuts"}`)
	if r["ok"] != true || svc.seq != seq {
		t.Fatalf("cuts list failed or mutated seq: %v seq=%d want %d", r, svc.seq, seq)
	}
	if r["cut_count"].(float64) != 2 || r["total_bytes"].(float64) != 6+5 {
		t.Fatalf("cuts totals mismatch: %v", r)
	}
	list, _ := r["cuts"].([]any)
	if len(list) != 2 {
		t.Fatalf("cuts entries = %d, want 2", len(list))
	}
	first, _ := list[0].(map[string]any)
	second, _ := list[1].(map[string]any)
	if first["index"].(float64) != 0 || first["text"] != "second" ||
		first["bytes"].(float64) != 6 || first["truncated"] != false {
		t.Fatalf("newest cut mismatch: %v", first)
	}
	if second["index"].(float64) != 1 || second["text"] != "first" ||
		second["bytes"].(float64) != 5 || second["truncated"] != false {
		t.Fatalf("older cut mismatch: %v", second)
	}
	if r["max_entries"].(float64) != sliceKillRingMaxEntries ||
		r["max_entry_bytes"].(float64) != sliceKillRingMaxEntryBytes ||
		r["max_bytes"].(float64) != sliceKillRingMaxBytes ||
		r["preview_bytes"].(float64) != cutsPreviewBytes {
		t.Fatalf("cuts bounds metadata mismatch: %v", r)
	}
	// The non-mutating list op did not change canonical state/frame/view.
	afterState := cutsReq(t, svc, ioc, `{"v":1,"id":"st1","op":"state"}`)
	afterStateBytes, _ := afterState["state"].(string)
	afterFrameBytes, _ := afterState["frame"].(string)
	if beforeStateBytes != afterStateBytes || beforeFrameBytes != afterFrameBytes ||
		beforeView != fmt.Sprintf("%v", afterState["view"]) {
		t.Fatal("cuts list mutated canonical state/frame/view")
	}

	// Long entry preview is bounded/UTF-8-safe; full bytes stay in the ring.
	long := strings.Repeat("é", 3000)
	if !svc.core.killRingAdd(long, false) {
		t.Fatal("failed to seed long cut")
	}
	seq = svc.seq
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"long","op":"cuts"}`)
	if r["ok"] != true || svc.seq != seq {
		t.Fatalf("long cuts list failed/mutated seq: %v", r)
	}
	list, _ = r["cuts"].([]any)
	if len(list) == 0 {
		t.Fatal("long cuts list empty")
	}
	top, _ := list[0].(map[string]any)
	preview, _ := top["text"].(string)
	if top["truncated"] != true || !utf8.ValidString(preview) ||
		len(preview) > cutsPreviewBytes || top["bytes"].(float64) != float64(len(long)) {
		t.Fatalf("long preview mismatch bytes=%d preview_len=%d valid=%v truncated=%v",
			len(long), len(preview), utf8.ValidString(preview), top["truncated"])
	}

	// Ring count cap holds and the list remains newest-first/bounded.
	for i := 0; i < sliceKillRingMaxEntries+8; i++ {
		if !svc.core.killRingAdd(fmt.Sprintf("cut-%02d", i), false) {
			t.Fatalf("seed cut %d failed", i)
		}
	}
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"bounded","op":"cuts"}`)
	list, _ = r["cuts"].([]any)
	if len(list) != sliceKillRingMaxEntries || len(svc.core.KillRing) != sliceKillRingMaxEntries {
		t.Fatalf("cuts not bounded: list=%d ring=%d", len(list), len(svc.core.KillRing))
	}
	top, _ = list[0].(map[string]any)
	if top["text"] != fmt.Sprintf("cut-%02d", sliceKillRingMaxEntries+7) {
		t.Fatalf("bounded newest entry mismatch: %v", top)
	}
}

func TestCutsInsertPreservesRingAndHandlesErrors(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "edit", "")
	defer svc.closeAsync()
	cutsOpenEditable(t, work, svc, ioc, "a.txt", "alpha\nbeta\n")

	if !svc.core.killRingAdd("older", false) || !svc.core.killRingAdd("newest", false) {
		t.Fatal("seed ring failed")
	}
	ringBefore := append([]string(nil), svc.core.KillRing...)
	headBefore := svc.core.killRingHead()
	seq := svc.seq

	// Insert index 1 (older) at point 0; ring stays byte-identical.
	r := cutsReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"ins","op":"insert-cut","index":1,"base_seq":%d}`, seq))
	if r["ok"] != true || svc.seq != seq+1 {
		t.Fatalf("insert-cut failed/seq mismatch: %v seq=%d", r, svc.seq)
	}
	b := curBuf(svc.core)
	if b.Text != "olderalpha\nbeta\n" || b.Point != 5 || !b.Modified {
		t.Fatalf("insert-cut buffer state mismatch text=%q point=%d modified=%v",
			b.Text, b.Point, b.Modified)
	}
	if strings.Join(svc.core.KillRing, "\x00") != strings.Join(ringBefore, "\x00") ||
		svc.core.killRingHead() != headBefore || svc.core.KillRingBytes != 5+6 {
		t.Fatalf("insert-cut mutated kill ring: %#v", svc.core.KillRing)
	}
	// Undo removes the insertion; ring remains unchanged.
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"undo","op":"apply","event":["command","undo"]}`)
	if r["ok"] != true || curBuf(svc.core).Text != "alpha\nbeta\n" {
		t.Fatalf("undo after insert-cut mismatch: %v text=%q", r, curBuf(svc.core).Text)
	}
	if strings.Join(svc.core.KillRing, "\x00") != strings.Join(ringBefore, "\x00") {
		t.Fatal("undo after insert-cut mutated kill ring")
	}

	// Full long entry inserts completely even though the list preview is capped.
	long := strings.Repeat("x", cutsPreviewBytes+123)
	if !svc.core.killRingAdd(long, false) {
		t.Fatal("seed long cut failed")
	}
	seq = svc.seq
	r = cutsReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"inslong","op":"insert-cut","index":0,"base_seq":%d}`, seq))
	if r["ok"] != true {
		t.Fatalf("insert long cut failed: %v", r)
	}
	b = curBuf(svc.core)
	if !strings.HasPrefix(b.Text, long) || b.Point != len(long) {
		t.Fatalf("long insert mismatch len=%d point=%d", len(b.Text), b.Point)
	}
	ringAfterLong := append([]string(nil), svc.core.KillRing...)

	// Malformed/out-of-range/stale requests fail without mutation or seq bump.
	seq = svc.seq
	textBefore := curBuf(svc.core).Text
	cases := []struct {
		id, line, code string
	}{
		{"missing", `{"v":1,"id":"bad1","op":"insert-cut"}`, "invalid_request"},
		{"negative", `{"v":1,"id":"bad2","op":"insert-cut","index":-1}`, "invalid_request"},
		{"string", `{"v":1,"id":"bad3","op":"insert-cut","index":"0"}`, "invalid_request"},
		{"range", `{"v":1,"id":"bad4","op":"insert-cut","index":999}`, "cut_not_found"},
		{"stale", fmt.Sprintf(`{"v":1,"id":"bad5","op":"insert-cut","index":0,"base_seq":%d}`, seq-1), "conflict"},
	}
	for _, tc := range cases {
		r = cutsReq(t, svc, ioc, tc.line)
		if r["ok"] != false || r["code"] != tc.code {
			t.Fatalf("%s response = %v, want code %s", tc.id, r, tc.code)
		}
		if svc.seq != seq || curBuf(svc.core).Text != textBefore ||
			strings.Join(svc.core.KillRing, "\x00") != strings.Join(ringAfterLong, "\x00") {
			t.Fatalf("%s mutated state: seq=%d text_changed=%v", tc.id, svc.seq,
				curBuf(svc.core).Text != textBefore)
		}
	}

	// Read-only focused views reject insertion without mutating the ring.
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"dir","op":"open-dir","path":"."}`)
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	seq = svc.seq
	ringBeforeErr := append([]string(nil), svc.core.KillRing...)
	r = cutsReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"ro","op":"insert-cut","index":0,"base_seq":%d}`, seq))
	if r["ok"] != false || r["code"] != "read_only_view" || svc.seq != seq {
		t.Fatalf("non-editable insert-cut response = %v seq=%d", r, svc.seq)
	}
	if strings.Join(svc.core.KillRing, "\x00") != strings.Join(ringBeforeErr, "\x00") {
		t.Fatal("read-only insert-cut mutated kill ring")
	}

	// Empty ring reports cut_not_found with no mutation.
	svc.core.KillRing = nil
	svc.core.KillRingBytes = 0
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"empty","op":"cuts"}`)
	if r["ok"] != true || r["cut_count"].(float64) != 0 {
		t.Fatalf("empty cuts list response = %v", r)
	}
	list, _ := r["cuts"].([]any)
	if len(list) != 0 {
		t.Fatalf("empty cuts list not empty: %v", list)
	}
}

func TestCutsRoleGatingAndNoSecretLeak(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc, ioc := newBuiltinTestService(t, work, "command", "")
	defer svc.closeAsync()
	cutsOpenEditable(t, work, svc, ioc, "a.txt", "hello\n")
	secret := "CUT_SECRET_VALUE_9f3c"
	if !svc.core.killRingAdd(secret, false) {
		t.Fatal("seed secret cut failed")
	}
	seq := svc.seq

	r := cutsReq(t, svc, ioc, `{"v":1,"id":"cuts","op":"cuts"}`)
	if r["ok"] != true || svc.seq != seq {
		t.Fatalf("cuts failed: %v", r)
	}
	// The list response exposes cut text for the Cuts view, but canonical
	// state/frame and restore output must not contain it.
	st := cutsReq(t, svc, ioc, `{"v":1,"id":"state","op":"state"}`)
	for _, key := range []string{"state", "frame"} {
		if s, _ := st[key].(string); strings.Contains(s, secret) {
			t.Fatalf("cuts secret leaked into canonical %s", key)
		}
	}
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc.restorePath = restorePath
	r = cutsReq(t, svc, ioc, `{"v":1,"id":"rs","op":"restore-save"}`)
	if r["ok"] != true {
		t.Fatalf("restore-save failed: %v", r)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secret) || strings.Contains(string(data), "kill_ring") {
		t.Fatalf("cut secret/ring leaked into restore: %s", string(data))
	}
	r = cutsReq(t, svc, ioc,
		fmt.Sprintf(`{"v":1,"id":"ins","op":"insert-cut","index":0,"base_seq":%d}`, seq))
	if r["ok"] != true {
		t.Fatalf("insert secret failed: %v", r)
	}
	if strings.Contains(fmt.Sprintf("%v", r["audit"]), secret) {
		t.Fatal("cut secret leaked into response audit")
	}

	// Read-only role cannot list or insert cuts.
	roSvc, roIOC := newBuiltinTestService(t, work, "read-only", "")
	defer roSvc.closeAsync()
	roSeq := roSvc.seq
	for _, line := range []string{
		`{"v":1,"id":"ro-cuts","op":"cuts"}`,
		`{"v":1,"id":"ro-ins","op":"insert-cut","index":0}`,
	} {
		r = cutsReq(t, roSvc, roIOC, line)
		if r["ok"] != false || r["code"] != "capability_denied" || roSvc.seq != roSeq {
			t.Fatalf("read-only cuts op response = %v seq=%d", r, roSvc.seq)
		}
	}
}
