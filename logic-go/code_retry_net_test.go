package logic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testExternalView(t *testing.T, svc *contextService, work, session, bufferID string) (*serviceViewRec, *externalViewState) {
	t.Helper()
	rec := svc.vm.newView(viewKindExternal, "code-session", "Code: "+session)
	ext := newExternalViewState(rec.ID, session, "", "main", "main", session, "build")
	ext.BufferID = bufferID
	ext.Adapter = dynamicDisplayName(bufferID)
	ext.AdapterID = dynamicAdapterID(bufferID)
	ext.adapterRef = ext.AdapterID
	ext.ContainerRef = "trich-code-test-" + bufferID
	ext.Status = "busy"
	ext.Prompt.Active = true
	ext.bufferWork = work
	rec.External = ext
	svc.vm.registerExternal(ext.AdapterID, session, rec)
	svc.vm.installViewInActivePane(svc.core, rec.ID, true)
	svc.vm.focus = rec.ID
	svc.vm.syncActiveTab()
	return rec, ext
}

func TestRetryStatusReplacesTranscriptRowsAndClearsOnWork(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-retry-ux", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_retry_ux", "buf-retry")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.retry.scheduled",
		Data: map[string]any{
			"sessionID": "ses_retry_ux", "attempt": 2,
			"error": map[string]any{"message": "network unreachable"},
		},
	})
	if ext.RetryAttempt != 2 || ext.RetryMessage != "network unreachable" {
		t.Fatalf("retry state = %d %q", ext.RetryAttempt, ext.RetryMessage)
	}
	if len(ext.Parts) != 0 {
		t.Fatalf("retry added transcript parts: %+v", ext.Parts)
	}
	_, lines := buildExternalRows(ext)
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "retry attempt") {
		t.Fatalf("retry rendered as transcript row: %q", joined)
	}
	if !strings.Contains(joined, "🔁 retry 2: network unreachable") {
		t.Fatalf("retry status line missing: %q", joined)
	}

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.retry.scheduled",
		Data: map[string]any{
			"sessionID": "ses_retry_ux", "attempt": 3,
			"error": map[string]any{"message": "dns down"},
		},
	})
	_, lines = buildExternalRows(ext)
	joined = strings.Join(lines, "\n")
	if strings.Contains(joined, "retry 2") || !strings.Contains(joined, "🔁 retry 3: dns down") {
		t.Fatalf("retry status did not replace: %q", joined)
	}
	if len(ext.Parts) != 0 {
		t.Fatalf("repeated retry accumulated parts: %+v", ext.Parts)
	}

	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.status",
		Data: map[string]any{
			"sessionID": "ses_retry_ux",
			"status":    map[string]any{"type": "retry", "attempt": 4, "message": "tls eof"},
		},
	})
	if ext.RetryAttempt != 4 || ext.RetryMessage != "tls eof" {
		t.Fatalf("session.status retry state = %d %q", ext.RetryAttempt, ext.RetryMessage)
	}

	// Real model output clears the retry wait and becomes a transcript row.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.text.started",
		Data: map[string]any{
			"sessionID": "ses_retry_ux", "assistantMessageID": "msg_1", "ordinal": 0,
		},
	})
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		AdapterID: ext.AdapterID,
		Type:      "session.text.delta",
		Data: map[string]any{
			"sessionID": "ses_retry_ux", "assistantMessageID": "msg_1", "ordinal": 0,
			"delta": "hello",
		},
	})
	if ext.RetryAttempt != 0 || ext.RetryMessage != "" {
		t.Fatalf("retry not cleared on work: %d %q", ext.RetryAttempt, ext.RetryMessage)
	}
	_, lines = buildExternalRows(ext)
	joined = strings.Join(lines, "\n")
	if strings.Contains(joined, "retry") || !strings.Contains(joined, "hello") {
		t.Fatalf("post-retry rows mismatch: %q", joined)
	}
	_ = rec
}

func TestNetworkChangeMarksContainersStaleAndPersistsFingerprint(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-net-change", "", nil)
	svc.runtimeDir = t.TempDir()
	rec, ext := testExternalView(t, svc, work, "ses_net", "buf-net")
	entry := &containerBuffer{
		BufferID: "buf-net", WorkspaceID: "buf-net",
		AdapterID: ext.AdapterID, DisplayName: ext.Adapter,
		WorkRel: work, WorkAbs: work,
		ViewID: rec.ID, ViewIDs: []string{rec.ID},
		SessionIDs: []string{"ses_net"}, State: "attached",
	}
	svc.containers["buf-net"] = entry
	svc.netFingerprint = []string{"eth0:10.0.0.2"}
	svc.netFingerprintSet = true
	svc.saveNetworkFingerprint(svc.netFingerprint)

	svc.handleNetworkChanged([]string{"eth0:10.0.0.2"})
	if entry.NetStale || ext.NetStale {
		t.Fatal("unchanged fingerprint marked stale")
	}
	svc.handleNetworkChanged([]string{"wlan0:192.168.1.20"})
	if !entry.NetStale || !ext.NetStale {
		t.Fatalf("network change not marked stale: entry=%v ext=%v", entry.NetStale, ext.NetStale)
	}
	_, lines := buildExternalRows(ext)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Network changed") ||
		!strings.Contains(joined, "interrupt to restart now") ||
		strings.Contains(joined, "C-x i") {
		t.Fatalf("net-stale hint mismatch: %q", joined)
	}
	if got, ok := svc.loadNetworkFingerprint(); !ok || !fingerprintsEqual(got, []string{"wlan0:192.168.1.20"}) {
		t.Fatalf("persisted fingerprint = %v ok=%v", got, ok)
	}

	// A fresh service load sees the saved fingerprint; a new network identity
	// marks restored containers stale on the first poll.
	loaded, ok := svc.loadNetworkFingerprint()
	if !ok {
		t.Fatal("saved fingerprint did not load")
	}
	if fingerprintsEqual(loaded, []string{"wlan0:192.168.1.20"}) == false {
		t.Fatalf("loaded fingerprint mismatch: %v", loaded)
	}

	// Matching fingerprint clears the stale marker.
	entry.NetFingerprint = svc.networkFingerprintKey()
	svc.finishContainerNetworkState(entry)
	if entry.NetStale || ext.NetStale {
		t.Fatal("matching fingerprint left container stale")
	}
	_, lines = buildExternalRows(ext)
	if strings.Contains(strings.Join(lines, "\n"), "Network changed") {
		t.Fatalf("stale hint remained after clear: %q", strings.Join(lines, "\n"))
	}
	// A fingerprint change while a restart is in flight leaves it stale.
	entry.NetFingerprint = svc.networkFingerprintKey()
	svc.netFingerprint = []string{"eth1:172.16.0.5"}
	svc.finishContainerNetworkState(entry)
	if !entry.NetStale || !ext.NetStale {
		t.Fatal("restart under changed network cleared stale marker")
	}
}

func TestStaleCodePromptRestartsContainerAndQueuesPrompt(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newRestoreAuditService(t, work, "edit", "ctx-net-prompt", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_stale", "buf-stale")
	logPath := filepath.Join(t.TempDir(), "sup.log")
	sup := filepath.Join(t.TempDir(), "fake-supervisor")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + logPath + "\nexit 1\n"
	if err := os.WriteFile(sup, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	svc.supervisor = &supervisorClient{path: sup}
	svc.containerCfg = containerConfig{runtimeKind: "docker", image: "trich-code"}
	svc.containerCfg.timeout = 5 * time.Second
	entry := &containerBuffer{
		BufferID: "buf-stale", WorkspaceID: "buf-stale",
		AdapterID: ext.AdapterID, DisplayName: ext.Adapter,
		WorkRel: work, WorkAbs: work,
		ViewID: rec.ID, ViewIDs: []string{rec.ID},
		SessionIDs: []string{"ses_stale"}, ContainerRef: ext.ContainerRef,
		State: "attached",
	}
	svc.containers["buf-stale"] = entry
	svc.netFingerprint = []string{"eth0:10.0.0.2"}
	svc.netFingerprintSet = true
	svc.markContainerNetStale(entry)
	ext.RetryAttempt = 11
	ext.RetryMessage = "ENETUNREACH"

	r := restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "p1", "op": "code-prompt", "session": "ses_stale", "text": "try again",
	})
	if r["ok"] != true || r["pending"] != true || r["container_restart"] != "network_change" {
		t.Fatalf("stale prompt response mismatch: %v", r)
	}
	if len(entry.Prompts) != 1 || entry.Prompts[0].Text != "try again" || entry.Prompts[0].Delivery != "queue" {
		t.Fatalf("queued restart prompt mismatch: %+v", entry.Prompts)
	}
	if !entry.Restarting || ext.RetryAttempt != 0 || !strings.Contains(ext.Prompt.Last, "try again") {
		t.Fatalf("restart/optimistic state mismatch: restarting=%v retry=%d last=%q",
			entry.Restarting, ext.RetryAttempt, ext.Prompt.Last)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		data, err := os.ReadFile(logPath)
		if err == nil && strings.Contains(string(data), "restart") {
			if !strings.Contains(string(data), "--buffer-id buf-stale") {
				t.Fatalf("restart args mismatch: %q", string(data))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("restart supervisor not invoked: %q err=%v", string(data), err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStaleCodeInterruptRestartsAndClearsBusyState(t *testing.T) {
	work := t.TempDir()
	svc, ioc := newRestoreAuditService(t, work, "edit", "ctx-net-interrupt", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_int", "buf-int")
	logPath := filepath.Join(t.TempDir(), "sup.log")
	sup := filepath.Join(t.TempDir(), "fake-supervisor")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + logPath + "\nexit 1\n"
	if err := os.WriteFile(sup, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	svc.supervisor = &supervisorClient{path: sup}
	svc.containerCfg = containerConfig{runtimeKind: "docker", image: "trich-code"}
	svc.containerCfg.timeout = 5 * time.Second
	entry := &containerBuffer{
		BufferID: "buf-int", WorkspaceID: "buf-int",
		AdapterID: ext.AdapterID, DisplayName: ext.Adapter,
		WorkRel: work, WorkAbs: work,
		ViewID: rec.ID, ViewIDs: []string{rec.ID},
		SessionIDs: []string{"ses_int"}, ContainerRef: ext.ContainerRef,
		State: "attached",
	}
	svc.containers["buf-int"] = entry
	svc.netFingerprint = []string{"eth0:10.0.0.2"}
	svc.netFingerprintSet = true
	svc.markContainerNetStale(entry)
	ext.RetryAttempt = 12
	ext.RetryMessage = "ENETUNREACH"

	r := restoreAuditReq(t, svc, ioc, map[string]any{
		"id": "i1", "op": "code-interrupt", "session": "ses_int",
	})
	if r["ok"] != true || r["action"] != "code.interrupt" || r["container_restart"] != "network_change" {
		t.Fatalf("stale interrupt response mismatch: %v", r)
	}
	if ext.Status != "idle" || ext.Prompt.Active || ext.RetryAttempt != 0 || !entry.Restarting {
		t.Fatalf("interrupt state mismatch: status=%s active=%v retry=%d restarting=%v",
			ext.Status, ext.Prompt.Active, ext.RetryAttempt, entry.Restarting)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if data, err := os.ReadFile(logPath); err == nil && strings.Contains(string(data), "restart") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("interrupt did not restart stale container")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSupervisorRestartBuildArgs(t *testing.T) {
	c := &supervisorClient{path: "/bin/true"}
	args := c.buildArgs("restart", containerSupervisorRequest{
		BufferID: "buf-7", WorkspaceID: "buf-7", ContextID: "ctx",
	})
	if len(args) == 0 || args[0] != "restart" {
		t.Fatalf("restart args = %v", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--buffer-id buf-7", "--workspace-id buf-7", "--json"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("restart args missing %q: %v", want, args)
		}
	}
}

func TestNetworkWatchLoadsSavedFingerprintAndMarksStaleOnFirstPoll(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-net-saved", "", nil)
	svc.runtimeDir = t.TempDir()
	rec, ext := testExternalView(t, svc, work, "ses_saved", "buf-saved")
	entry := &containerBuffer{
		BufferID: "buf-saved", WorkspaceID: "buf-saved",
		AdapterID: ext.AdapterID, DisplayName: ext.Adapter,
		WorkRel: work, WorkAbs: work,
		ViewID: rec.ID, ViewIDs: []string{rec.ID},
		SessionIDs: []string{"ses_saved"}, State: "attached",
	}
	svc.containers["buf-saved"] = entry
	svc.saveNetworkFingerprint([]string{"eth0:10.0.0.2"})
	svc.netFingerprintFn = func() []string { return []string{"wlan0:192.168.1.20"} }
	svc.netWatchInterval = time.Hour
	svc.startNetworkWatch()
	select {
	case fp := <-svc.netEvents:
		svc.handleNetworkChanged(fp)
	case <-time.After(2 * time.Second):
		t.Fatal("network watch did not send initial fingerprint")
	}
	if !entry.NetStale || !ext.NetStale {
		t.Fatalf("saved-fingerprint change not marked stale: entry=%v ext=%v",
			entry.NetStale, ext.NetStale)
	}
	if !svc.netFingerprintSet || !fingerprintsEqual(svc.netFingerprint, []string{"wlan0:192.168.1.20"}) {
		t.Fatalf("network baseline not updated: %v", svc.netFingerprint)
	}
}

func TestFirstNetworkBaselineMarksExistingContainersStale(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-net-first", "", nil)
	svc.runtimeDir = t.TempDir()
	rec, ext := testExternalView(t, svc, work, "ses_first", "buf-first")
	entry := &containerBuffer{
		BufferID: "buf-first", WorkspaceID: "buf-first",
		AdapterID: ext.AdapterID, DisplayName: ext.Adapter,
		WorkRel: work, WorkAbs: work,
		ViewID: rec.ID, ViewIDs: []string{rec.ID},
		SessionIDs: []string{"ses_first"}, State: "attached",
	}
	svc.containers["buf-first"] = entry
	svc.handleNetworkChanged([]string{"eth0:10.0.0.9"})
	if !svc.netFingerprintSet || !entry.NetStale || !ext.NetStale {
		t.Fatalf("first baseline did not mark existing containers stale: set=%v entry=%v ext=%v",
			svc.netFingerprintSet, entry.NetStale, ext.NetStale)
	}
	if _, ok := svc.loadNetworkFingerprint(); !ok {
		t.Fatal("first baseline fingerprint was not persisted")
	}
}
