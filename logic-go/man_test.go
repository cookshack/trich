package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func manSend(t *testing.T, svc *contextService, req map[string]any) {
	t.Helper()
	base := map[string]any{
		"v": 1, "id": "man-req", "source": "agent", "actor": "man-test",
	}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
}

func manSendFor(t *testing.T, svc *contextService, c *clientState, req map[string]any) {
	t.Helper()
	base := map[string]any{
		"v": 1, "id": "man-req", "source": "agent", "actor": "man-test",
	}
	for k, v := range req {
		base[k] = v
	}
	line, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLineFor(c, string(line))
}

func manResponseByID(t *testing.T, ioc *revealCaptureIO, id any) map[string]any {
	t.Helper()
	ioc.mu.Lock()
	defer ioc.mu.Unlock()
	want := fmt.Sprint(id)
	for i := len(ioc.responses) - 1; i >= 0; i-- {
		var out map[string]any
		if err := json.Unmarshal(ioc.responses[i], &out); err != nil {
			t.Fatalf("invalid response JSON: %v", err)
		}
		if fmt.Sprint(out["id"]) == want {
			return out
		}
	}
	return nil
}

func manPump(t *testing.T, svc *contextService, ioc *revealCaptureIO, id any) map[string]any {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		if r := manResponseByID(t, ioc, id); r != nil {
			return r
		}
		select {
		case ev := <-svc.manEvents:
			svc.handleManEvent(ev)
		case <-deadline:
			t.Fatalf("timed out waiting for man response %v", id)
		}
	}
}

func manRead(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["id"] == nil {
		req["id"] = "man"
	}
	manSend(t, svc, req)
	return manPump(t, svc, ioc, req["id"])
}

func manImmediate(t *testing.T, svc *contextService, ioc *revealCaptureIO, req map[string]any) map[string]any {
	t.Helper()
	if req["id"] == nil {
		req["id"] = "man-imm"
	}
	before := ioc.responseCount()
	manSend(t, svc, req)
	if ioc.responseCount() != before+1 {
		t.Fatalf("expected one immediate response for %v, got %d", req["op"], ioc.responseCount()-before)
	}
	return ioc.lastResponse(t)
}

func manLines(t *testing.T, r map[string]any) []string {
	t.Helper()
	raw, ok := r["lines"].([]any)
	if ok == false {
		t.Fatalf("response lines not an array: %v", r)
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s, ok := item.(string)
		if ok == false {
			t.Fatalf("response line not a string: %v", item)
		}
		out = append(out, s)
	}
	return out
}

func manMapList(t *testing.T, r map[string]any, key string) []map[string]any {
	t.Helper()
	raw, ok := r[key].([]any)
	if ok == false {
		t.Fatalf("response %s not an array: %v", key, r)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if ok == false {
			t.Fatalf("response %s item not an object: %v", key, item)
		}
		out = append(out, m)
	}
	return out
}

func withFakeMan(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "man")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

const fakeManScript = `#!/bin/sh
isw=0
hass=0
last=""
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
  [ "$a" = "-s" ] && hass=1
  last="$a"
done
case "$last" in
  ambig)
    if [ "$isw" = 1 ]; then
      if [ "$hass" = 1 ]; then
        printf '/fake/man5/ambig.5.gz\n'
      else
        printf '/fake/man3/ambig.3.gz\n/fake/man5/ambig.5.gz\n'
      fi
      exit 0
    fi
    printf 'AMBIG(5)                           User Commands                          AMBIG(5)\n\nNAME\n       ambig - test page\n\nSEE ALSO\n       man(1), printf(3)\n'
    exit 0
    ;;
  slow)
    if [ "$isw" = 1 ]; then printf '/fake/man1/slow.1.gz\n'; exit 0; fi
    sleep 5
    printf 'SLOW(1)\n'
    exit 0
    ;;
  capsline)
    if [ "$isw" = 1 ]; then printf '/fake/man1/capsline.1.gz\n'; exit 0; fi
    printf 'LONG '
    head -c 600 /dev/zero | tr '\0' x
    printf '\n'
    i=0
    while [ "$i" -lt 5000 ]; do printf 'line %s\n' "$i"; i=$((i+1)); done
    exit 0
    ;;
  capsbyte)
    if [ "$isw" = 1 ]; then printf '/fake/man1/capsbyte.1.gz\n'; exit 0; fi
    i=0
    while [ "$i" -lt 1200 ]; do
      head -c 300 /dev/zero | tr '\0' x
      printf '\n'
      i=$((i+1))
    done
    exit 0
    ;;
  failpage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/failpage.1.gz\n'; exit 0; fi
    printf 'SECRET_TOKEN_VALUE /fake/secret\n' >&2
    exit 1
    ;;
  envpage)
    if [ "$isw" = 1 ]; then printf '/fake/man1/envpage.1.gz\n'; exit 0; fi
    printf 'ENV %s %s\n' "$TRICH_TEST_TOKEN" "$MY_SECRET"
    exit 0
    ;;
  body)
    if [ "$isw" = 1 ]; then printf '/fake/man1/body.1.gz\n'; exit 0; fi
    printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - marker BODY_MARKER_XYZ\n\nSEE ALSO\n       printf(3)\n'
    exit 0
    ;;
  *)
    exit 16
    ;;
esac
`

func TestManReadInstalledPageReadOnlyAndDeterministic(t *testing.T) {
	if _, err := exec.LookPath("man"); err != nil {
		t.Skip("man not installed")
	}
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "read-only")

	r := manRead(t, svc, ioc, map[string]any{
		"id": "man1", "op": "man", "page": "man", "section": 1,
	})
	if r["ok"] != true || r["status"] != manStatusOK || r["timed_out"] != false || r["cancelled"] != false {
		t.Fatalf("installed man read failed: %v", r)
	}
	if r["page"] != "man" || r["section"] != "1" {
		t.Fatalf("page/section mismatch: page=%v section=%v", r["page"], r["section"])
	}
	title, _ := r["title"].(string)
	if title == "" || strings.Contains(strings.ToLower(title), "man") == false {
		t.Fatalf("title mismatch: %q", title)
	}
	path, _ := r["path"].(string)
	if strings.HasPrefix(path, "/") == false || strings.Contains(path, "man1") == false {
		t.Fatalf("path mismatch: %q", path)
	}
	text, _ := r["text"].(string)
	if text == "" || strings.Contains(text, "NAME") == false ||
		strings.Contains(text, "man - ") == false {
		t.Fatalf("man page text missing expected content: %.200q", text)
	}
	if strings.ContainsRune(text, '\b') || strings.ContainsRune(text, 0x1b) {
		t.Fatalf("man text still contains overstrike/ANSI controls")
	}
	if utf8.ValidString(text) == false {
		t.Fatalf("man text is not valid UTF-8")
	}
	lines := manLines(t, r)
	if len(lines) == 0 || strings.Join(lines, "\n") != text ||
		int(r["line_count"].(float64)) != len(lines) ||
		int(r["output_bytes"].(float64)) != len(text) {
		t.Fatalf("lines/text metadata mismatch")
	}
	sections := manMapList(t, r, "sections")
	foundName := false
	for _, s := range sections {
		if s["title"] == "NAME" {
			foundName = true
		}
	}
	if foundName == false {
		t.Fatalf("man sections missing NAME: %v", sections)
	}
	_ = manMapList(t, r, "links")
	if svc.seq != 0 || ioc.eventCount() != 0 || len(svc.vm.views) != 0 {
		t.Fatalf("man read mutated service: seq=%d events=%d views=%d",
			svc.seq, ioc.eventCount(), len(svc.vm.views))
	}

	// Same request twice gives identical structured output.
	r2 := manRead(t, svc, ioc, map[string]any{
		"id": "man2", "op": "man", "page": "man", "section": "1",
	})
	for _, key := range []string{"title", "section", "path", "text", "status"} {
		if fmt.Sprint(r[key]) != fmt.Sprint(r2[key]) {
			t.Fatalf("deterministic read mismatch %s: %v vs %v", key, r[key], r2[key])
		}
	}
	// Missing page returns a structured not_found without leaking a path.
	miss := manRead(t, svc, ioc, map[string]any{
		"id": "missing", "op": "man", "page": "definitely_not_a_man_page_trich_xyz",
	})
	if miss["ok"] != false || miss["code"] != "not_found" {
		t.Fatalf("missing page response = %v", miss)
	}
	mraw, _ := json.Marshal(miss)
	if strings.Contains(string(mraw), "/usr/share/man") || strings.Contains(string(mraw), "/") {
		t.Fatalf("missing page error leaked path: %s", string(mraw))
	}
}

func TestManUnsafeAndInvalidRequestsDoNotEcho(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")
	secret := "SECRET_UNSAFE_$(id)"
	bad := []map[string]any{
		{"op": "man"},
		{"op": "man", "page": 5},
		{"op": "man", "page": ""},
		{"op": "man", "page": "-ls"},
		{"op": "man", "page": "--help"},
		{"op": "man", "page": secret},
		{"op": "man", "page": "ls;id"},
		{"op": "man", "page": "LS"},
		{"op": "man", "page": "a b"},
		{"op": "man", "page": "../x"},
		{"op": "man", "page": "a/b"},
		{"op": "man", "page": "x\x00y"},
		{"op": "man", "page": "printf(3)"},
		{"op": "man", "page": strings.Repeat("a", manMaxPageBytes+1)},
		{"op": "man", "page": "ls", "section": ""},
		{"op": "man", "page": "ls", "section": "-1"},
		{"op": "man", "page": "ls", "section": "10"},
		{"op": "man", "page": "ls", "section": "3P"},
		{"op": "man", "page": "ls", "section": 0},
		{"op": "man", "page": "ls", "section": 10},
		{"op": "man", "page": "ls", "section": "1 "},
		{"op": "man", "page": "ls", "section": true},
		{"op": "man", "page": "ls", "timeout_ms": 0},
		{"op": "man", "page": "ls", "timeout_ms": manMaxTimeoutMs + 1},
		{"op": "man", "page": "ls", "timeout_ms": "fast"},
	}
	for i, req := range bad {
		req["id"] = fmt.Sprintf("bad%d", i)
		r := manImmediate(t, svc, ioc, req)
		if r["ok"] != false || r["code"] != "invalid_request" {
			t.Fatalf("invalid request %d (%v) response = %v", i, req, r)
		}
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "SECRET_UNSAFE_") ||
			strings.Contains(string(raw), "printf(3)") {
			t.Fatalf("invalid request error leaked input: %s", string(raw))
		}
	}
	if len(svc.manJobs) != 0 || svc.seq != 0 || ioc.eventCount() != 0 {
		t.Fatalf("invalid man requests mutated state: jobs=%d seq=%d events=%d",
			len(svc.manJobs), svc.seq, ioc.eventCount())
	}
}

func TestManAmbiguousSectionsAndLinks(t *testing.T) {
	withFakeMan(t, fakeManScript)
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "read-only")

	r := manRead(t, svc, ioc, map[string]any{"id": "ambig", "op": "man", "page": "ambig"})
	if r["ok"] != false || r["code"] != "man_ambiguous" {
		t.Fatalf("ambiguous man response = %v", r)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "/fake/") || strings.Contains(string(raw), ".gz") {
		t.Fatalf("ambiguous error leaked path: %s", string(raw))
	}
	sectionsRaw, ok := r["sections"].([]any)
	if ok == false || len(sectionsRaw) != 2 || sectionsRaw[0] != "3" || sectionsRaw[1] != "5" {
		t.Fatalf("ambiguous sections mismatch: %v", r["sections"])
	}

	r = manRead(t, svc, ioc, map[string]any{
		"id": "sec5", "op": "man", "page": "ambig", "section": "5",
	})
	if r["ok"] != true || r["status"] != manStatusOK || r["section"] != "5" {
		t.Fatalf("section man response = %v", r)
	}
	if r["path"] != "/fake/man5/ambig.5.gz" || r["title"] != "AMBIG" {
		t.Fatalf("section path/title mismatch: %v %v", r["path"], r["title"])
	}
	sections := manMapList(t, r, "sections")
	titles := []string{}
	for _, s := range sections {
		titles = append(titles, fmt.Sprint(s["title"]))
	}
	if strings.Join(titles, ",") != "NAME,SEE ALSO" {
		t.Fatalf("sections mismatch: %v", titles)
	}
	links := manMapList(t, r, "links")
	foundPrintf := false
	for _, l := range links {
		if l["href"] == "man:printf(3)" && l["page"] == "printf" && l["section"] == "3" {
			foundPrintf = true
		}
	}
	if foundPrintf == false {
		t.Fatalf("links missing printf(3): %v", links)
	}
	if svc.seq != 0 || ioc.eventCount() != 0 || len(svc.vm.views) != 0 {
		t.Fatalf("man changed service state")
	}
}

func TestManTimeoutCancelBoundAndAsync(t *testing.T) {
	withFakeMan(t, fakeManScript)
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")

	// The request returns asynchronously and the loop keeps answering.
	before := ioc.responseCount()
	manSend(t, svc, map[string]any{"id": "slow", "op": "man", "page": "slow", "timeout_ms": 5000})
	if ioc.responseCount() != before {
		t.Fatalf("man request responded synchronously")
	}
	if len(svc.manJobs) != 1 {
		t.Fatalf("expected one running man job, got %d", len(svc.manJobs))
	}
	start := time.Now()
	manSend(t, svc, map[string]any{"id": "view-during", "op": "view"})
	if ioc.responseCount() != before+1 || time.Since(start) > 200*time.Millisecond {
		t.Fatalf("view during man read did not answer promptly")
	}
	if r := ioc.lastResponse(t); r["ok"] != true || r["id"] != "view-during" {
		t.Fatalf("view during man read response = %v", r)
	}

	// Explicit cancel by original request id stops the process and still
	// produces exactly one cancelled response for the original request.
	start = time.Now()
	cr := manImmediate(t, svc, ioc, map[string]any{
		"id": "cancel1", "op": "man-cancel", "request_id": "slow",
	})
	if cr["ok"] != true || cr["cancelled"] != true || cr["cancelled_count"].(float64) != 1 {
		t.Fatalf("man-cancel response = %v", cr)
	}
	r := manPump(t, svc, ioc, "slow")
	if r["ok"] != true || r["cancelled"] != true || r["status"] != manStatusCancelled {
		t.Fatalf("cancelled man response = %v", r)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("cancelled man read took %v", time.Since(start))
	}
	if len(svc.manJobs) != 0 {
		t.Fatalf("cancelled man job not removed")
	}

	// Timeout returns ok with timed_out status and kills the process group.
	start = time.Now()
	r = manRead(t, svc, ioc, map[string]any{
		"id": "timeout", "op": "man", "page": "slow", "timeout_ms": 100,
	})
	if r["ok"] != true || r["timed_out"] != true || r["status"] != manStatusTimedOut ||
		r["cancelled"] != false {
		t.Fatalf("timeout man response = %v", r)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timed-out man read took %v", time.Since(start))
	}

	// Bounded concurrency: a fifth concurrent read is rejected immediately.
	for i := 0; i < manMaxRunning; i++ {
		manSend(t, svc, map[string]any{
			"id": fmt.Sprintf("run%d", i), "op": "man", "page": "slow", "timeout_ms": 5000,
		})
	}
	r = manImmediate(t, svc, ioc, map[string]any{"id": "over", "op": "man", "page": "slow"})
	if r["ok"] != false || r["code"] != "event_failed" {
		t.Fatalf("over-bound man response = %v", r)
	}
	cr = manImmediate(t, svc, ioc, map[string]any{"id": "cancel-all", "op": "man-cancel"})
	if cr["ok"] != true || cr["cancelled_count"].(float64) != float64(manMaxRunning) {
		t.Fatalf("cancel-all response = %v", cr)
	}
	deadline := time.After(8 * time.Second)
	for i := 0; i < manMaxRunning; i++ {
		id := fmt.Sprintf("run%d", i)
		for manResponseByID(t, ioc, id) == nil {
			select {
			case ev := <-svc.manEvents:
				svc.handleManEvent(ev)
			case <-deadline:
				t.Fatalf("timed out draining %s", id)
			}
		}
	}
	if len(svc.manJobs) != 0 {
		t.Fatalf("man jobs leaked after cancel-all")
	}

	// Unknown cancel target is structured not_found.
	r = manImmediate(t, svc, ioc, map[string]any{
		"id": "cancel-none", "op": "man-cancel", "man_id": "man-9999",
	})
	if r["ok"] != false || r["code"] != "not_found" {
		t.Fatalf("unknown man-cancel response = %v", r)
	}
}

func TestManCapsAndPlainTextParsing(t *testing.T) {
	withFakeMan(t, fakeManScript)
	work := t.TempDir()
	svc, ioc := newShellTestService(t, work, "edit")

	r := manRead(t, svc, ioc, map[string]any{"id": "capsline", "op": "man", "page": "capsline"})
	if r["ok"] != true || r["truncated"] != true || r["truncated_width"] != true ||
		r["truncated_lines"] != true {
		t.Fatalf("capsline response = %v", r)
	}
	lines := manLines(t, r)
	text, _ := r["text"].(string)
	if len(lines) != manMaxLines || int(r["line_count"].(float64)) != len(lines) ||
		len(text) > manMaxOutputBytes || int(r["output_bytes"].(float64)) != len(text) ||
		strings.Join(lines, "\n") != text {
		t.Fatalf("capsline bounds mismatch: lines=%d text=%d line_count=%v",
			len(lines), len(text), r["line_count"])
	}
	for _, line := range lines {
		if len(line) > manMaxLineBytes {
			t.Fatalf("line exceeds cap: %d", len(line))
		}
	}

	r = manRead(t, svc, ioc, map[string]any{"id": "capsbyte", "op": "man", "page": "capsbyte"})
	if r["ok"] != true || r["truncated"] != true || r["truncated_bytes"] != true {
		t.Fatalf("capsbyte response = %v", r)
	}
	text, _ = r["text"].(string)
	if len(text) > manMaxOutputBytes || int(r["output_bytes"].(float64)) != len(text) {
		t.Fatalf("capsbyte text exceeds cap: %d", len(text))
	}
	for _, line := range manLines(t, r) {
		if len(line) > manMaxLineBytes {
			t.Fatalf("capsbyte line exceeds cap: %d", len(line))
		}
	}

	r = manRead(t, svc, ioc, map[string]any{"id": "body", "op": "man", "page": "body"})
	if r["ok"] != true || r["title"] != "BODY" || r["section"] != "1" ||
		r["path"] != "/fake/man1/body.1.gz" {
		t.Fatalf("body response = %v", r)
	}
	text, _ = r["text"].(string)
	if strings.Contains(text, "BODY_MARKER_XYZ") == false ||
		strings.Contains(text, "\b") || strings.ContainsRune(text, 0x1b) ||
		utf8.ValidString(text) == false {
		t.Fatalf("body text mismatch: %q", text)
	}
	limits, ok := r["limits"].(map[string]any)
	if ok == false || int(limits["max_output_bytes"].(float64)) != manMaxOutputBytes ||
		int(limits["max_lines"].(float64)) != manMaxLines ||
		int(limits["max_line_bytes"].(float64)) != manMaxLineBytes {
		t.Fatalf("limits mismatch: %v", r["limits"])
	}
}

func TestManErrorsNoSecretAndRestoreParity(t *testing.T) {
	withFakeMan(t, fakeManScript)
	t.Setenv("TRICH_TEST_TOKEN", "ENV_SECRET_VALUE_XYZ")
	t.Setenv("MY_SECRET", "ENV_SECRET_VALUE_ABC")
	work := t.TempDir()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-man-restore", "command", 8)
	svc.authToken = "AUTH_SECRET_TOKEN_XYZ"
	svc.restorePath = restorePath
	t.Cleanup(func() { svc.closeAsync() })
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	r := manImmediate(t, svc, ioc, map[string]any{"id": "save0", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save before man failed: %v", r)
	}
	before, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	r = manRead(t, svc, ioc, map[string]any{"id": "body", "op": "man", "page": "body"})
	if r["ok"] != true || strings.Contains(fmt.Sprint(r["text"]), "BODY_MARKER_XYZ") == false {
		t.Fatalf("body man read failed: %v", r)
	}
	r = manImmediate(t, svc, ioc, map[string]any{"id": "save1", "op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save after man failed: %v", r)
	}
	after, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, after) == false {
		t.Fatalf("man read changed restore file")
	}
	if bytes.Contains(after, []byte("BODY_MARKER_XYZ")) || bytes.Contains(after, []byte("man-1")) {
		t.Fatalf("restore file contains man text/id")
	}

	// Render failure never exposes stderr content, paths, or auth token.
	r = manRead(t, svc, ioc, map[string]any{"id": "fail", "op": "man", "page": "failpage"})
	if r["ok"] != false || r["code"] != "man_failed" {
		t.Fatalf("failed man read response = %v", r)
	}
	raw, _ := json.Marshal(r)
	for _, secret := range []string{
		"SECRET_TOKEN_VALUE", "/fake/secret", "/fake/", "AUTH_SECRET_TOKEN_XYZ",
	} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("man failure leaked %q: %s", secret, string(raw))
		}
	}
	if strings.Contains(string(raw), "/") {
		t.Fatalf("man failure leaked a path: %s", string(raw))
	}

	// Environment secrets are filtered from the man subprocess.
	r = manRead(t, svc, ioc, map[string]any{"id": "env", "op": "man", "page": "envpage"})
	if r["ok"] != true {
		t.Fatalf("envpage man read failed: %v", r)
	}
	envRaw, _ := json.Marshal(r)
	for _, secret := range []string{"ENV_SECRET_VALUE_XYZ", "ENV_SECRET_VALUE_ABC"} {
		if strings.Contains(string(envRaw), secret) {
			t.Fatalf("man read leaked environment secret %q: %s", secret, string(envRaw))
		}
	}
	if svc.seq != 0 || ioc.eventCount() != 0 || len(svc.vm.views) != 0 {
		t.Fatalf("man read mutated service state: seq=%d events=%d views=%d",
			svc.seq, ioc.eventCount(), len(svc.vm.views))
	}
}

func TestManCancelOnDisconnectAndShutdown(t *testing.T) {
	withFakeMan(t, fakeManScript)
	work := t.TempDir()

	// Disconnect cancels and removes the client's man job.
	cioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), cioc, "ctx-man-disc", "edit", 8)
	t.Cleanup(func() { svc.closeAsync() })
	c := &clientState{ioc: cioc, role: "edit", transport: "socket"}
	svc.handleLineFor(c, `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := cioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("socket client hello failed: %v", r)
	}
	manSendFor(t, svc, c, map[string]any{"id": "disc", "op": "man", "page": "slow", "timeout_ms": 5000})
	if len(svc.manJobs) != 1 {
		t.Fatalf("expected one man job before disconnect, got %d", len(svc.manJobs))
	}
	start := time.Now()
	svc.removeClientSubscribers(c)
	if len(svc.manJobs) != 0 {
		t.Fatalf("disconnect did not remove man job")
	}
	done := make(chan struct{})
	go func() {
		svc.manWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("man worker did not cancel on disconnect")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("disconnect cancel took %v", time.Since(start))
	}

	// Shutdown kills running man process groups and returns promptly.
	svc2, _ := newShellTestService(t, work, "edit")
	manSend(t, svc2, map[string]any{"id": "shutdown", "op": "man", "page": "slow", "timeout_ms": 5000})
	if len(svc2.manJobs) != 1 {
		t.Fatalf("expected one man job before shutdown, got %d", len(svc2.manJobs))
	}
	start = time.Now()
	svc2.closeAsync()
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("shutdown did not stop man process promptly: %v", time.Since(start))
	}
}
