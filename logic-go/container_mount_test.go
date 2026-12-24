package logic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func argAfter(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func TestSupervisorBuildArgsMountsExtraFlags(t *testing.T) {
	t.Parallel()
	extraPath := "/tmp/profile-mounts-extra.json"
	c := &supervisorClient{
		path: "/tmp/trich-opencode",
		cfg:  containerConfig{mountsExtra: extraPath, runtimeKind: "auto", image: "opencode-bred"},
	}
	req := containerSupervisorRequest{
		Schema:      "trich-opencode-buffer-request/v1",
		RuntimeKind: "auto",
		ContextID:   "ctx-audit",
		BufferID:    "buf-one",
		WorkspaceID: "ws-one",
		Work:        "/tmp/work",
		Mounts:      []containerMount{{Path: "/tmp/a", Ro: 0}, {Path: "/tmp/b", Ro: 1}},
		MountsHash:  mountsHash([]containerMount{{Path: "/tmp/a", Ro: 0}, {Path: "/tmp/b", Ro: 1}}),
		Image:       "opencode-bred",
	}

	for _, action := range []string{"ensure", "resume"} {
		args := c.buildArgs(action, req)
		got, ok := argAfter(args, "--extra-json")

		if ok == false || got != extraPath {
			t.Fatalf("%s args missing --extra-json %q: %v", action, extraPath, args)
		}
		if _, wrong := argAfter(args, "--extra-file"); wrong {
			t.Fatalf("%s args used trich-mounts --extra-file for trich-opencode: %v", action, args)
		}
		selected, ok := argAfter(args, "--selected")

		if ok == false || selected != `["/tmp/a","/tmp/b"]` {
			t.Fatalf("%s selected mount flag = %q, %v", action, selected, ok)
		}
	}

	candArgs := c.buildArgs("candidates", containerSupervisorRequest{Work: "/tmp/work"})
	got, ok := argAfter(candArgs, "--extra-json")

	if ok == false || got != extraPath {
		t.Fatalf("candidates args missing --extra-json %q: %v", extraPath, candArgs)
	}
	if _, wrong := argAfter(candArgs, "--extra-file"); wrong {
		t.Fatalf("candidates args used wrong flag: %v", candArgs)
	}

	helper := &supervisorClient{path: "/tmp/trich-mounts"}
	if helper.looksLikeTrichOpencode() {
		t.Fatal("trich-mounts helper misidentified as trich-opencode")
	}
}

func TestParseCandidatesRejectsUnsafePathsAndBounds(t *testing.T) {
	t.Parallel()
	valid := `{"candidates":[
		{"path":"/tmp/extra/a","label":"extra-a","ro":1,"value":1},
		{"path":"/tmp/extra/b/","label":"extra-b","ro":false,"value":0}
	]}`
	cands, err := parseCandidatesText([]byte(valid))

	if err != nil || len(cands) != 2 {
		t.Fatalf("valid candidates parse = %#v, %v", cands, err)
	}
	if cands[0].Path != "/tmp/extra/a" || cands[0].Ro != 1 ||
		cands[1].Path != "/tmp/extra/b" || cands[1].Ro != 0 {
		t.Fatalf("candidate normalization mismatch: %#v", cands)
	}
	bad := []string{
		`[{"path":"relative/extra","label":"x"}]`,
		`[{"path":"/","label":"x"}]`,
		`[{"path":"/tmp/bad\u0001path","label":"x"}]`,
		`{"candidates":[{"path":"/tmp/a","label":"x"},{"path":5}]}`,
	}
	for _, raw := range bad {
		if _, err := parseCandidatesText([]byte(raw)); err == nil {
			t.Fatalf("unsafe candidate JSON accepted: %s", raw)
		}
	}
	list := make([]string, 0, maxMountCandidates+1)
	for i := 0; i <= maxMountCandidates; i++ {
		list = append(list, fmt.Sprintf(`{"path":"/tmp/e%d","label":"e%d"}`, i, i))
	}
	if _, err := parseCandidatesText([]byte("[" + strings.Join(list, ",") + "]")); err == nil {
		t.Fatal("oversized candidate list accepted")
	}
}

func TestReadMountsFixtureNoFollowAndSize(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := filepath.Join(dir, "mounts.json")
	if err := os.WriteFile(good, []byte(`[{"path":"/tmp/a","label":"a","ro":1}]`), 0600); err != nil {
		t.Fatal(err)
	}
	cands, err := readMountsFixture(good)
	if err != nil || len(cands) != 1 || cands[0].Ro != 1 {
		t.Fatalf("readMountsFixture valid = %#v, %v", cands, err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readMountsFixture(link); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("symlink fixture error = %v", err)
	}
	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, make([]byte, maxMountsFixtureBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readMountsFixture(big); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversized fixture error = %v", err)
	}
}

func TestReadSupervisorPasswordSafetyAndSecrets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	metaDir := filepath.Join(dir, "meta")
	if err := os.MkdirAll(metaDir, 0700); err != nil {
		t.Fatal(err)
	}
	pw := "AUDIT_PASSWORD_SECRET_9f3c"
	pwPath := filepath.Join(metaDir, "password")
	if err := os.WriteFile(pwPath, []byte(pw+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(pwPath, 0600); err != nil {
		t.Fatal(err)
	}
	got, secrets, err := readSupervisorPassword(&containerSupervisorResponse{MetadataDir: metaDir})
	if err != nil || got != pw {
		t.Fatalf("readSupervisorPassword = %q, %v", got, err)
	}
	auth := AuthHeaderFromValue("opencode:" + pw)
	b64 := strings.TrimPrefix(auth, "Basic ")

	for _, want := range []string{pw, "opencode:" + pw, b64, auth} {
		found := false
		for _, sec := range secrets {
			if sec == want {
				found = true
				break
			}
		}
		if found == false {
			t.Fatalf("password secrets missing %q: %#v", want, secrets)
		}
	}

	if err := os.Chmod(pwPath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readSupervisorPassword(&containerSupervisorResponse{PasswordFile: pwPath}); err == nil ||
		!strings.Contains(err.Error(), "0600") {
		t.Fatalf("group-readable password file accepted: %v", err)
	}
	if err := os.Chmod(pwPath, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "pw-link")
	if err := os.Symlink(pwPath, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readSupervisorPassword(&containerSupervisorResponse{PasswordFile: link}); err == nil ||
		!strings.Contains(err.Error(), "regular file") {
		t.Fatalf("symlink password file accepted: %v", err)
	}
	hard := filepath.Join(dir, "pw-hard")
	if err := os.Link(pwPath, hard); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readSupervisorPassword(&containerSupervisorResponse{PasswordFile: pwPath}); err == nil ||
		!strings.Contains(err.Error(), "hardlinked") {
		t.Fatalf("hardlinked password file accepted: %v", err)
	}
	_ = os.Remove(hard)
	big := strings.Repeat("x", 4097)
	if err := os.WriteFile(pwPath, []byte(big), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readSupervisorPassword(&containerSupervisorResponse{PasswordFile: pwPath}); err == nil {
		t.Fatal("oversized password file accepted")
	}
}

func TestValidateContainerResponseMountsAndIdentity(t *testing.T) {
	t.Parallel()
	svc := &contextService{contextID: "ctx-audit"}
	mounts := []containerMount{{Path: "/tmp/a", Ro: 0}, {Path: "/tmp/b", Ro: 1}}
	entry := &containerBuffer{
		BufferID:     "buf-one",
		WorkspaceID:  "ws-one",
		WorkAbs:      "/tmp/work",
		Mounts:       mounts,
		MountsHash:   mountsHash(mounts),
		ContainerRef: "fake-container-one",
	}
	valid := &containerSupervisorResponse{
		URL:         "http://127.0.0.1:4096",
		Container:   "fake-container-one",
		BufferID:    "buf-one",
		WorkspaceID: "ws-one",
		Context:     "ctx-audit",
		Work:        "/tmp/work",
		Mounts:      []containerMount{{Path: "/tmp/b", Ro: 1}, {Path: "/tmp/a", Ro: 1}},
		MountsHash:  entry.MountsHash,
	}
	if msg := svc.validateContainerResponse(entry, valid, false); msg != "container mounts do not match selection" {
		t.Fatalf("ro mismatch accepted or wrong error: %q", msg)
	}
	valid.Mounts = []containerMount{{Path: "/tmp/b", Ro: 1}, {Path: "/tmp/a", Ro: 0}}
	valid.SelectedMounts = []string{"/tmp/a", "/tmp/b"}
	if msg := svc.validateContainerResponse(entry, valid, false); msg != "" {
		t.Fatalf("valid response rejected: %q", msg)
	}
	// The real supervisor returns the full 64-char sha256 while the service
	// request uses the 32-char prefix; both must validate.
	sortedMounts := []containerMount{{Path: "/tmp/a", Ro: 0}, {Path: "/tmp/b", Ro: 1}}
	hashJSON, _ := json.Marshal(sortedMounts)
	fullHash := sha256HexBytes(hashJSON)
	valid.MountsHash = fullHash
	if !strings.HasPrefix(fullHash, entry.MountsHash) {
		t.Fatalf("mount hash prefix mismatch: %q vs %q", fullHash, entry.MountsHash)
	}
	if msg := svc.validateContainerResponse(entry, valid, false); msg != "" {
		t.Fatalf("full supervisor mounts hash rejected: %q", msg)
	}
	valid.MountsHash = entry.MountsHash
	checkBad := func(label string, mutate func(*containerSupervisorResponse)) {
		t.Helper()
		cp := *valid
		cp.Mounts = append([]containerMount(nil), valid.Mounts...)
		cp.SelectedMounts = append([]string(nil), valid.SelectedMounts...)
		mutate(&cp)
		if msg := svc.validateContainerResponse(entry, &cp, true); msg == "" {
			t.Fatalf("%s mutation accepted", label)
		}
	}
	checkBad("different buffer", func(r *containerSupervisorResponse) { r.BufferID = "buf-two" })
	checkBad("empty buffer", func(r *containerSupervisorResponse) { r.BufferID = "" })
	checkBad("different workspace", func(r *containerSupervisorResponse) { r.WorkspaceID = "ws-two" })
	checkBad("different context", func(r *containerSupervisorResponse) { r.Context = "ctx-other" })
	checkBad("different work", func(r *containerSupervisorResponse) { r.Work = "/tmp/other" })
	checkBad("missing mounts", func(r *containerSupervisorResponse) { r.Mounts = nil })
	checkBad("mounts hash", func(r *containerSupervisorResponse) { r.MountsHash = "bad" })
	checkBad("selected mounts", func(r *containerSupervisorResponse) { r.SelectedMounts = []string{"/tmp/a"} })
	checkBad("restore container name", func(r *containerSupervisorResponse) { r.Container = "other-container" })
	checkBad("unsafe buffer marker", func(r *containerSupervisorResponse) { entry.ContainerRef = "buffer:buf-two" })
	entry.ContainerRef = "buffer:buf-one"
	if msg := svc.validateContainerResponse(entry, valid, true); msg != "" {
		t.Fatalf("buffer marker for own buffer rejected: %q", msg)
	}
}

func TestRestoredBufferViewMismatch(t *testing.T) {
	t.Parallel()
	first := &externalViewState{
		bufferWork:   "sub",
		mountRefs:    []string{"l:a", "l:b"},
		ContainerRef: "buffer:buf-one",
	}
	same := &externalViewState{
		bufferWork:   "sub/",
		mountRefs:    []string{"l:a", "l:b"},
		ContainerRef: "buffer:buf-one",
	}
	if msg := restoredBufferViewMismatch(first, same, "sub"); msg != "" {
		t.Fatalf("matching restored views rejected: %q", msg)
	}
	emptyMounts := &externalViewState{
		bufferWork:   "sub",
		mountRefs:    []string{},
		ContainerRef: "buffer:buf-one",
	}
	if msg := restoredBufferViewMismatch(first, emptyMounts, "sub"); msg == "" {
		t.Fatal("empty-vs-nonempty mount selection accepted")
	}
	otherWork := &externalViewState{
		bufferWork:   "other",
		mountRefs:    []string{"l:a", "l:b"},
		ContainerRef: "buffer:buf-one",
	}
	if msg := restoredBufferViewMismatch(first, otherWork, "sub"); !strings.Contains(msg, "work") {
		t.Fatalf("work mismatch message = %q", msg)
	}
	otherRef := &externalViewState{
		bufferWork:   "sub",
		mountRefs:    []string{"l:a", "l:b"},
		ContainerRef: "foreign-container",
	}
	if msg := restoredBufferViewMismatch(first, otherRef, "sub"); msg == "" {
		t.Fatal("container reference mismatch accepted")
	}
}

func TestRestoreRejectsForeignBufferContainerMarker(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	svc := newContextService(sliceNew(work), newGateIO(), "ctx-audit", "edit", 8)
	adapterID := dynamicAdapterID("buf-one")
	makeRestore := func(containerRef string) string {
		return `{
			"schema":"trich-restore","version":1,"context_id":"ctx-audit","seq":0,
			"size":{"cols":80,"rows":24},
			"buffers":[],
			"views":[{
				"id":"view-0","kind":"external-stream","surface":"code-session","title":"Code: x",
				"external":{
					"adapter":"alpha","adapter_id":"` + adapterID + `","buffer_id":"buf-one",
					"buffer_work":".","mount_refs":["l:a"],"session_id":"ses_1",
					"parent_session_id":"","lane":"main","lane_kind":"main",
					"title":"x","agent":"build","status":"idle",
					"container_ref":"` + containerRef + `"
				}
			}],
			"layout":{"active_pane":"pane-0","focus":"view-0",
				"root":{"kind":"pane","id":"pane-0",
					"tabs":[{"view":"view-0","title":"Code: x","kind":"external-stream"}],
					"active_tab":"view-0"}}
		}`
	}
	if err := svc.loadRestoreBytes([]byte(makeRestore("buffer:buf-one"))); err != nil {
		t.Fatalf("valid buffer marker restore failed: %v", err)
	}
	rec := svc.vm.byID["view-0"]
	if rec == nil || rec.External == nil || rec.External.restoreError != "" {
		t.Fatalf("valid buffer marker restore error = %#v", rec)
	}
	if err := svc.loadRestoreBytes([]byte(makeRestore("buffer:buf-two"))); err != nil {
		t.Fatalf("foreign buffer marker restore load failed: %v", err)
	}
	rec = svc.vm.byID["view-0"]
	if rec == nil || rec.External == nil ||
		rec.External.restoreError != "container reference does not match buffer" {
		t.Fatalf("foreign buffer marker restore error = %#v", rec)
	}
	if err := svc.loadRestoreBytes([]byte(makeRestore("foreign:bad-name"))); err != nil {
		t.Fatalf("invalid container name restore load failed: %v", err)
	}
	rec = svc.vm.byID["view-0"]
	if rec == nil || rec.External == nil || rec.External.restoreError == "" {
		t.Fatalf("invalid container ref marker accepted: %#v", rec)
	}
}

func TestSanitizeContainerErrorRedactsSecrets(t *testing.T) {
	t.Parallel()
	secret := "CONTAINER_AUDIT_SECRET_5b7a"
	auth := AuthHeaderFromValue("opencode:" + secret)
	svc := &contextService{containers: map[string]*containerBuffer{
		"buf-one": {BufferID: "buf-one", Secrets: []string{secret, "opencode:" + secret, auth}},
	}}
	msg := svc.sanitizeContainerError("failed url=http://127.0.0.1:9/x password=" + secret +
		" authorization=" + auth + " path=/tmp/secret-dir/file OPENCODE_PASSWORD=other")
	for _, bad := range []string{secret, auth, "http://", "/tmp/", "other"} {
		if strings.Contains(msg, bad) {
			t.Fatalf("sanitized container error leaked %q: %q", bad, msg)
		}
	}
	if strings.Contains(msg, "[redacted]") == false {
		t.Fatalf("sanitized container error did not redact: %q", msg)
	}
	mounts := []containerMount{{Path: "/tmp/a", Ro: 0}}
	entry := &containerBuffer{BufferID: "buf-one", WorkspaceID: "ctx", WorkAbs: "/tmp/w",
		Mounts: mounts, MountsHash: mountsHash(mounts)}
	resp := &containerSupervisorResponse{
		URL: "http://127.0.0.1:4096", Container: "c-one", BufferID: "buf-one",
		WorkspaceID: "ctx", Context: "ctx", Work: "/tmp/w", Mounts: mounts,
		MountsHash: entry.MountsHash,
	}
	data, _ := json.Marshal(resp)
	if strings.Contains(string(data), secret) {
		t.Fatalf("response fixture leaked secret: %s", data)
	}
}

func TestResolveSupervisorHelperSiblingLayout(t *testing.T) {
	root := t.TempDir()
	exeDir := filepath.Join(root, "logic-go", ".build")
	binDir := filepath.Join(root, "bin")
	for _, d := range []string{exeDir, binDir} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	helper := filepath.Join(binDir, "trich-opencode")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(exeDir, "trich-service")
	got, why := resolveExecutableCandidatesFrom(exe, "trich-opencode")
	if why != "" || got != helper {
		t.Fatalf("../../bin helper resolution = %q, %q; want %q", got, why, helper)
	}
	// ../bin remains supported for installed layouts (bin next
	// to a sibling .build dir is already covered; check explicit ../bin too).
	root2 := t.TempDir()
	exeDir2 := filepath.Join(root2, "logic-go", ".build")
	binDir2 := filepath.Join(root2, "logic-go", "bin")
	for _, d := range []string{exeDir2, binDir2} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	helper2 := filepath.Join(binDir2, "trich-opencode")
	if err := os.WriteFile(helper2, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	got, why = resolveExecutableCandidatesFrom(filepath.Join(exeDir2, "trich-service"), "trich-opencode")
	if why != "" || got != helper2 {
		t.Fatalf("../bin helper resolution = %q, %q; want %q", got, why, helper2)
	}
}

func TestResolveSupervisorHelperRefusesInvalidAndSymlink(t *testing.T) {
	root := t.TempDir()
	exeDir := filepath.Join(root, "logic-go", ".build")
	binDir := filepath.Join(root, "bin")
	for _, d := range []string{exeDir, binDir} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(exeDir, "trich-service")
	helper := filepath.Join(binDir, "trich-opencode")
	target := filepath.Join(root, "real-helper")
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, helper); err != nil {
		t.Fatal(err)
	}
	if got, why := resolveExecutableCandidatesFrom(exe, "trich-opencode"); got != "" || !strings.Contains(why, "symlink") {
		t.Fatalf("symlink helper accepted: %q, %q", got, why)
	}
	if err := os.Remove(helper); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nexit 0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got, why := resolveExecutableCandidatesFrom(exe, "trich-opencode"); got != "" || !strings.Contains(why, "not executable") {
		t.Fatalf("non-executable helper accepted: %q, %q", got, why)
	}
	if err := os.Chmod(helper, 0755); err != nil {
		t.Fatal(err)
	}
	dirHelper := filepath.Join(binDir, "trich-opencode-other")
	_ = os.Remove(dirHelper)
	// Explicit override precedence over default layout and env.
	override := filepath.Join(root, "override-supervisor")
	if err := os.WriteFile(override, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRICH_OPENCODE_SUPERVISOR", helper)
	c := newSupervisorClient(containerConfig{supervisorPath: override})
	if !c.available() || c.path != override {
		t.Fatalf("explicit supervisor override lost: path=%q unavailable=%q", c.path, c.unavailable)
	}
	// Explicit symlink is refused too.
	link := filepath.Join(root, "override-link")
	if err := os.Symlink(override, link); err != nil {
		t.Fatal(err)
	}
	c = newSupervisorClient(containerConfig{supervisorPath: link})
	if c.available() || !strings.Contains(c.unavailable, "symlink") {
		t.Fatalf("explicit symlink supervisor accepted: path=%q unavailable=%q", c.path, c.unavailable)
	}
}

func TestCandidatesValueAndDefaultSelection(t *testing.T) {
	raw := `{"candidates":[
		{"path":"/tmp/extra/a","label":"a","ro":1,"value":1},
		{"path":"/tmp/extra/b","label":"b","ro":0,"value":0},
		{"path":"/tmp/extra/c","label":"c","ro":0}
	],"defaultSelection":["/tmp/extra/a","/tmp/extra/c"]}`
	cands, err := parseCandidatesText([]byte(raw))
	if err != nil || len(cands) != 3 {
		t.Fatalf("parse candidates = %#v, %v", cands, err)
	}
	if cands[0].Value != 1 || cands[1].Value != 0 || cands[2].Value != 1 {
		t.Fatalf("candidate value parsing mismatch: %#v", cands)
	}
	def := defaultMountCandidates(cands, "/tmp/work")
	if len(def) != 2 || def[0].Path != "/tmp/extra/a" || def[1].Path != "/tmp/extra/c" {
		t.Fatalf("default candidates mismatch: %#v", def)
	}
	// Workspace is excluded from defaults even if a helper offers it with value 1.
	withWork := append(cands, mountCandidate{Path: "/tmp/work", Label: "work", Value: 1})
	def = defaultMountCandidates(withWork, "/tmp/work")
	for _, c := range def {
		if c.Path == "/tmp/work" {
			t.Fatalf("workspace included in defaults: %#v", def)
		}
	}
}
