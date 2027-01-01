//go:build cgo

package logic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type seedFixturePart struct {
	Ordinal int
	Type    string
	CallID  string
	Time    int64
	Data    string
}

type seedFixtureMessage struct {
	ID        string
	SessionID string
	Type      string
	Seq       int
	Time      int64
	Data      string
	Parts     []seedFixturePart
}

func seedJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func seedSQLQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func writeSeedStore(t *testing.T, dbPath, sessionID, dir string, msgs []seedFixtureMessage) {
	t.Helper()
	stmts := []string{
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT NOT NULL, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal))`,
		fmt.Sprintf(`INSERT INTO session_v2 VALUES (%s, %s, %s, 1, 2)`,
			seedSQLQuote(sessionID), seedSQLQuote("Seed Session"), seedSQLQuote(dir)),
	}
	for _, m := range msgs {
		mSID := m.SessionID
		if mSID == "" {
			mSID = sessionID
		}
		tUpdated := m.Time + 1
		stmts = append(stmts, fmt.Sprintf(
			`INSERT INTO session_message VALUES (%s, %s, %s, %d, %d, %d, %s)`,
			seedSQLQuote(m.ID), seedSQLQuote(mSID), seedSQLQuote(m.Type),
			m.Seq, m.Time, tUpdated, seedSQLQuote(m.Data)))
		for _, p := range m.Parts {
			callID := "NULL"
			if p.CallID != "" {
				callID = seedSQLQuote(p.CallID)
			}
			pTime := p.Time
			if pTime == 0 {
				pTime = m.Time
			}
			stmts = append(stmts, fmt.Sprintf(
				`INSERT INTO session_part VALUES (%s, %s, %d, %s, %s, %d, %d, %s)`,
				seedSQLQuote(m.ID), seedSQLQuote(mSID), p.Ordinal, seedSQLQuote(p.Type),
				callID, pTime, pTime+1, seedSQLQuote(p.Data)))
		}
	}
	createTestStore(t, dbPath, stmts...)
}

func seedBaseFixture(t *testing.T, sid string) []seedFixtureMessage {
	t.Helper()
	a1Data := seedJSON(t, map[string]any{
		"time":    map[string]any{"created": 1001},
		"agent":   "build",
		"model":   map[string]any{"id": "gpt-5", "providerID": "openai", "variant": "high"},
		"content": []any{},
		"tokens":  map[string]any{"input": 100, "output": 20},
	})
	a2Data := seedJSON(t, map[string]any{
		"time":    map[string]any{"created": 1006},
		"agent":   "planner",
		"model":   map[string]any{"id": "claude-sonnet-4", "providerID": "anthropic", "variant": "low"},
		"content": []any{},
		"tokens":  map[string]any{"input": 200, "output": 30},
	})
	return []seedFixtureMessage{
		{
			ID: "msg_u1", Type: "user", Seq: 1, Time: 1000,
			Data: seedJSON(t, map[string]any{
				"time": map[string]any{"created": 1000}, "text": "User prompt one",
			}),
		},
		{
			ID: "msg_a1", Type: "assistant", Seq: 2, Time: 1001, Data: a1Data,
			Parts: []seedFixturePart{
				{Ordinal: 0, Type: "reasoning", Data: seedJSON(t, map[string]any{
					"type": "reasoning", "text": "Seed reasoning one",
				})},
				{Ordinal: 1, Type: "text", Data: seedJSON(t, map[string]any{
					"type": "text", "text": "Seed answer one",
				})},
				{Ordinal: 2, Type: "tool", CallID: "call_1", Data: seedJSON(t, map[string]any{
					"type": "tool", "id": "call_1", "name": "shell",
					"state": map[string]any{
						"status": "completed",
						"input":  map[string]any{"command": "echo one"},
						"content": []any{
							map[string]any{"type": "text", "text": "one"},
						},
						"metadata": map[string]any{},
					},
				})},
			},
		},
		{
			ID: "msg_sys", Type: "system", Seq: 3, Time: 1002,
			Data: seedJSON(t, map[string]any{
				"time": map[string]any{"created": 1002}, "text": "Instructions notice",
			}),
		},
		{
			ID: "msg_sw", Type: "agent-switched", Seq: 4, Time: 1003,
			Data: seedJSON(t, map[string]any{
				"time": map[string]any{"created": 1003}, "agent": "planner", "previous": "build",
			}),
		},
		{
			ID: "msg_syn", Type: "synthetic", Seq: 5, Time: 1004,
			Data: seedJSON(t, map[string]any{
				"time": map[string]any{"created": 1004}, "text": "Synthetic result",
				"description": "Synthetic desc",
			}),
		},
		{
			ID: "msg_u2", Type: "user", Seq: 6, Time: 1005,
			Data: seedJSON(t, map[string]any{
				"time": map[string]any{"created": 1005}, "text": "User prompt two",
			}),
		},
		{
			ID: "msg_a2", Type: "assistant", Seq: 7, Time: 1006, Data: a2Data,
			Parts: []seedFixturePart{
				{Ordinal: 0, Type: "text", Data: seedJSON(t, map[string]any{
					"type": "text", "text": "Seed answer two",
				})},
			},
		},
	}
}

func seedBaseHTTPHistory(t *testing.T, sid, answerTwo string) []map[string]any {
	t.Helper()
	return []map[string]any{
		{"id": "msg_u1", "type": "user", "sessionID": sid,
			"time": map[string]any{"created": 1000}, "text": "User prompt one"},
		{"id": "msg_a1", "type": "assistant", "sessionID": sid,
			"time":  map[string]any{"created": 1001},
			"agent": "build",
			"model": map[string]any{"id": "gpt-5", "providerID": "openai", "variant": "high"},
			"content": []any{
				map[string]any{"type": "reasoning", "text": "Seed reasoning one"},
				map[string]any{"type": "text", "text": "Seed answer one"},
				map[string]any{"type": "tool", "id": "call_1", "name": "shell", "state": map[string]any{
					"status":   "completed",
					"input":    map[string]any{"command": "echo one"},
					"content":  []any{map[string]any{"type": "text", "text": "one"}},
					"metadata": map[string]any{},
				}},
			},
			"tokens": map[string]any{"input": 100, "output": 20}},
		{"id": "msg_sys", "type": "system", "sessionID": sid,
			"time": map[string]any{"created": 1002}, "text": "Instructions notice"},
		{"id": "msg_sw", "type": "agent-switched", "sessionID": sid,
			"time": map[string]any{"created": 1003}, "agent": "planner", "previous": "build"},
		{"id": "msg_syn", "type": "synthetic", "sessionID": sid,
			"time": map[string]any{"created": 1004}, "text": "Synthetic result", "description": "Synthetic desc"},
		{"id": "msg_u2", "type": "user", "sessionID": sid,
			"time": map[string]any{"created": 1005}, "text": "User prompt two"},
		{"id": "msg_a2", "type": "assistant", "sessionID": sid,
			"time":    map[string]any{"created": 1006},
			"agent":   "planner",
			"model":   map[string]any{"id": "claude-sonnet-4", "providerID": "anthropic", "variant": "low"},
			"content": []any{map[string]any{"type": "text", "text": answerTwo}},
			"tokens":  map[string]any{"input": 200, "output": 30}},
	}
}

type seedMockServer struct {
	server        *httptest.Server
	token         string
	sessionID     string
	work          string
	history       []map[string]any
	sseEvents     []map[string]any
	historyGate   <-chan struct{}
	sseGate       <-chan struct{}
	historyStart  chan struct{}
	historyOnce   sync.Once
	sseConnected  chan struct{}
	sseConnOnce   sync.Once
	mu            sync.Mutex
	historyCalls  int
	messageCalls  int
	eventAttempts int
}

func newSeedMockServer(t *testing.T, sessionID, work, token string, history, sseEvents []map[string]any, historyGate, sseGate <-chan struct{}) *seedMockServer {
	t.Helper()
	m := &seedMockServer{
		token: token, sessionID: sessionID, work: work,
		history: history, sseEvents: sseEvents,
		historyGate: historyGate, sseGate: sseGate,
		historyStart: make(chan struct{}),
		sseConnected: make(chan struct{}),
	}
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.token != "" && r.Header.Get("Authorization") != "Bearer "+m.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/model":
			writeJSON(w, map[string]any{"data": []any{
				map[string]any{"id": "gpt-5", "modelID": "gpt-5", "providerID": "openai",
					"limit": map[string]any{"context": 128000}},
				map[string]any{"id": "claude-sonnet-4", "modelID": "claude-sonnet-4", "providerID": "anthropic",
					"limit": map[string]any{"context": 200000}},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/active":
			writeJSON(w, map[string]any{"data": map[string]any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/event":
			m.mu.Lock()
			m.eventAttempts++
			m.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fl, _ := w.(http.Flusher)
			if fl != nil {
				fl.Flush()
			}
			m.sseConnOnce.Do(func() { close(m.sseConnected) })
			if m.sseGate != nil {
				select {
				case <-m.sseGate:
				case <-r.Context().Done():
					return
				}
			}
			for _, ev := range m.sseEvents {
				raw, err := json.Marshal(ev)
				if err != nil {
					continue
				}
				if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
					return
				}
				if fl != nil {
					fl.Flush()
				}
			}
			<-r.Context().Done()
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/"+sessionID:
			writeJSON(w, map[string]any{"data": map[string]any{
				"id": sessionID, "title": "Seed Session", "agent": "build",
				"model":    map[string]any{"id": "gpt-5", "providerID": "openai", "variant": "high"},
				"location": map[string]any{"directory": work},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/"+sessionID+"/message":
			m.mu.Lock()
			m.messageCalls++
			m.mu.Unlock()
			m.historyOnce.Do(func() { close(m.historyStart) })
			if m.historyGate != nil {
				select {
				case <-m.historyGate:
				case <-r.Context().Done():
					return
				}
			}
			m.mu.Lock()
			hist := append([]map[string]any(nil), m.history...)
			m.mu.Unlock()
			writeJSON(w, map[string]any{"data": hist})
		case r.Method == http.MethodGet &&
			(r.URL.Path == "/api/session/"+sessionID+"/permission" ||
				r.URL.Path == "/api/session/"+sessionID+"/form" ||
				r.URL.Path == "/api/session/"+sessionID+"/question"):
			writeJSON(w, map[string]any{"data": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(func() { m.server.Close() })
	return m
}

func seedCreateRestore(t *testing.T, work, ctxID, sessionID string) []byte {
	t.Helper()
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	creator, ioc := newRestoreAuditService(t, work, "command", ctxID, restorePath, nil)
	creator.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.created",
		Data: map[string]any{
			"sessionID": sessionID, "title": "Seed Session", "agent": "build",
			"model": map[string]any{"id": "gpt-5", "providerID": "openai", "variant": "high"},
		},
	})
	return saveRestoreAudit(t, creator, ioc, restorePath)
}

func seedRestoredService(t *testing.T, work, ctxID, role, sessionID string, restoreData []byte, mock *seedMockServer) (*contextService, *revealCaptureIO, *serviceViewRec) {
	t.Helper()
	t.Setenv("TRICH_OPENCODE_RUNTIME", "")
	outPath := filepath.Join(t.TempDir(), "restore-out.json")
	svc, ioc := newRestoreAuditService(t, work, role, ctxID, outPath, nil)
	if err := svc.loadRestoreBytes(restoreData); err != nil {
		t.Fatalf("load restore: %v", err)
	}
	svc.restoreLoaded = true
	const tokenEnv = "TRICH_SEED_TEST_TOKEN"
	t.Setenv(tokenEnv, mock.token)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{
		URL: mock.server.URL, TokenEnv: tokenEnv, workRoot: work,
	}); err != nil {
		t.Fatalf("configure adapter: %v", err)
	}
	t.Cleanup(svc.closeAdapters)
	rec := svc.vm.findExternal(svc.primaryAdapterID(), sessionID)
	if rec == nil || rec.External == nil {
		t.Fatalf("restored external view missing for %s", sessionID)
	}
	return svc, ioc, rec
}

func seedIsolateHome(t *testing.T, work string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("TRICH_OPENCODE_RUNTIME", "")
	return home
}

func seedDBPath(home string) string {
	return filepath.Join(home, ".local", "share", "opencode", "opencode.db")
}

func seedDrainUntil(t *testing.T, svc *contextService, timeout time.Duration, desc string, match func(OpenCodeEvent) bool) []OpenCodeEvent {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var all []OpenCodeEvent
	for {
		evs := svc.extEvents.take(256)
		if len(evs) > 0 {
			matched := false
			for _, ev := range evs {
				if match != nil && match(ev) {
					matched = true
				}
			}
			all = append(all, evs...)
			svc.applyExternalEventBatch(evs)
			if matched || match == nil {
				return all
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", desc)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func seedPartIDs(ext *externalViewState) []string {
	out := make([]string, 0, len(ext.Parts))
	for _, p := range ext.Parts {
		if p != nil {
			out = append(out, p.ID)
		}
	}
	return out
}

func seedJoin(parts []string) string {
	return strings.Join(parts, ",")
}

func seedFindSurfaceView(t *testing.T, svc *contextService, viewID string) SurfaceView {
	t.Helper()
	v := svc.buildServiceViewModeFor(false, true)
	for _, sv := range v.Views {
		if sv.ID == viewID {
			return sv
		}
	}
	t.Fatalf("surface view %s missing in first frame", viewID)
	return SurfaceView{}
}

func seedWaitChannel(t *testing.T, ch <-chan struct{}, desc string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", desc)
	}
}

func TestOpenCodeSeedRestoreFirstFrameAndHTTPReconciliation(t *testing.T) {
	work := t.TempDir()
	home := seedIsolateHome(t, work)
	const sid = "ses_seed"
	const token = "SEED_AUTH_SECRET_123"
	writeSeedStore(t, seedDBPath(home), sid, work, seedBaseFixture(t, sid))

	historyGate := make(chan struct{})
	sseGate := make(chan struct{})
	history := seedBaseHTTPHistory(t, sid, "Authoritative answer two")
	sseEvents := []map[string]any{
		{"type": "session.inbox.enqueued", "created": 1010, "data": map[string]any{
			"sessionID": sid, "inboxID": "msg_u3",
			"item": map[string]any{"type": "user", "payload": map[string]any{"text": "Streamed prompt"}},
		}},
		{"type": "session.inbox.delivered", "created": 1010, "data": map[string]any{
			"sessionID": sid, "inboxID": "msg_u3",
		}},
		{"type": "session.text.started", "created": 1011, "data": map[string]any{
			"sessionID": sid, "assistantMessageID": "msg_a3", "ordinal": 0,
		}},
		{"type": "session.text.delta", "created": 1011, "data": map[string]any{
			"sessionID": sid, "assistantMessageID": "msg_a3", "ordinal": 0, "delta": "Streamed ",
		}},
		{"type": "session.text.delta", "created": 1011, "data": map[string]any{
			"sessionID": sid, "assistantMessageID": "msg_a3", "ordinal": 0, "delta": "reply",
		}},
		{"type": "session.text.ended", "created": 1011, "data": map[string]any{
			"sessionID": sid, "assistantMessageID": "msg_a3", "ordinal": 0, "text": "Streamed reply",
		}},
	}
	mock := newSeedMockServer(t, sid, work, token, history, sseEvents, historyGate, sseGate)
	restoreData := seedCreateRestore(t, work, "ctx-seed-main", sid)
	svc, ioc, rec := seedRestoredService(t, work, "ctx-seed-main", "command", sid, restoreData, mock)
	ext := rec.External
	adapterID := svc.primaryAdapterID()

	expectedSeedIDs := []string{
		"msg_u1", "msg_a1:reason:0", "msg_a1:text:0", "call_1",
		"msg_sys", "msg_syn", "msg_u2", "msg_a2:text:0",
	}
	// The restored view is seeded synchronously before the delayed HTTP
	// history response resolves.
	seedWaitChannel(t, mock.historyStart, "HTTP history request")
	if got := seedJoin(seedPartIDs(ext)); got != seedJoin(expectedSeedIDs) {
		t.Fatalf("seeded part IDs = %s, want %s", got, seedJoin(expectedSeedIDs))
	}
	_, firstLines := buildExternalRows(ext)
	firstJoined := strings.Join(firstLines, "\n")
	if !strings.Contains(firstJoined, "Seed answer two") ||
		!strings.Contains(firstJoined, "Synthetic desc") {
		t.Fatalf("seed first rows missing transcript content: %q", firstJoined)
	}
	firstSurface := seedFindSurfaceView(t, svc, rec.ID)
	if firstSurface.External == nil || len(firstSurface.External.Parts) != 8 {
		t.Fatalf("first frame external parts = %#v", firstSurface.External)
	}
	if joined := strings.Join(firstSurface.Lines, "\n"); !strings.Contains(joined, "Seed answer two") {
		t.Fatalf("first frame surface lines missing seeded transcript: %q", joined)
	}
	if strings.Contains(firstJoined, "Authoritative answer two") {
		t.Fatalf("HTTP history resolved before gate: %q", firstJoined)
	}

	// Release the HTTP history replay: same stable message/part IDs update in
	// place (authoritative text wins) without duplicates or order changes.
	close(historyGate)
	seedDrainUntil(t, svc, 3*time.Second, "__reattach.done", func(ev OpenCodeEvent) bool {
		return ev.Type == "__reattach.done" && ev.AdapterID == adapterID
	})
	if ext.Reattach != "attached" {
		t.Fatalf("reattach state = %q want attached", ext.Reattach)
	}
	if got := seedJoin(seedPartIDs(ext)); got != seedJoin(expectedSeedIDs) {
		t.Fatalf("post-replay part IDs = %s, want %s (no duplicates/order drift)", got, seedJoin(expectedSeedIDs))
	}
	_, replayLines := buildExternalRows(ext)
	replayJoined := strings.Join(replayLines, "\n")
	if !strings.Contains(replayJoined, "Authoritative answer two") ||
		strings.Contains(replayJoined, "Seed answer two") {
		t.Fatalf("authoritative changed message did not replace seed text: %q", replayJoined)
	}
	if ext.seedReconcile || ext.seedPartOrders != nil || ext.seedInitial != nil {
		t.Fatalf("seed reconciliation state not cleared on __reattach.done")
	}
	rows, _ := buildExternalRows(ext)
	checkMeta := func(rowID, agent, model, variant string) {
		t.Helper()
		for i := range rows {
			if rows[i].ID != rowID {
				continue
			}
			r := rows[i]
			if r.Agent != agent || r.Model != model || r.Variant != variant {
				t.Fatalf("%s meta = agent:%q model:%q variant:%q, want %q/%q/%q",
					rowID, r.Agent, r.Model, r.Variant, agent, model, variant)
			}
			return
		}
		t.Fatalf("meta row %s missing", rowID)
	}
	checkMeta("part:msg_u1:meta", "build", "", "")
	checkMeta("part:msg_a1:text:0:meta", "", "gpt-5", "high")
	checkMeta("part:msg_u2:meta", "planner", "", "")
	checkMeta("part:msg_a2:text:0:meta", "", "claude-sonnet-4", "low")

	// No seeded content or auth token is persisted in the restore file.
	restoreOut := svc.restorePath
	outBytes := saveRestoreAudit(t, svc, ioc, restoreOut)
	outText := string(outBytes)
	assertRestoreNoSecret(t, outBytes, []string{
		token, "Seed answer one", "Seed reasoning one", "Seed answer two",
		"Authoritative answer two", "Synthetic result",
	}, "restore after seed+replay")

	// Live streaming updates for a new turn append in order and update the
	// same part IDs in place without duplicating any seeded/replayed rows.
	seedWaitChannel(t, mock.sseConnected, "SSE connection")
	close(sseGate)
	seedDrainUntil(t, svc, 3*time.Second, "streamed text end", func(ev OpenCodeEvent) bool {
		return ev.Type == "session.text.ended" &&
			GetStr(ev.Data, "assistantMessageID") == "msg_a3"
	})
	expectedFinalIDs := append(append([]string(nil), expectedSeedIDs...), "msg_u3", "msg_a3:text:0")
	if got := seedJoin(seedPartIDs(ext)); got != seedJoin(expectedFinalIDs) {
		t.Fatalf("post-stream part IDs = %s, want %s", got, seedJoin(expectedFinalIDs))
	}
	_, finalLines := buildExternalRows(ext)
	finalJoined := strings.Join(finalLines, "\n")
	if !strings.Contains(finalJoined, "Streamed prompt") ||
		!strings.Contains(finalJoined, "Streamed reply") ||
		!strings.Contains(finalJoined, "Authoritative answer two") {
		t.Fatalf("streamed update missing/wrong: %q", finalJoined)
	}
	if strings.Count(finalJoined, "Streamed reply") != 1 {
		t.Fatalf("streamed reply duplicated: %q", finalJoined)
	}
	if strings.Contains(outText, "Streamed reply") {
		t.Fatal("transient restore snapshot unexpectedly contained streamed transcript")
	}
}

func TestOpenCodeSeedBoundedTailReconcilesOlderHTTPHistory(t *testing.T) {
	work := t.TempDir()
	home := seedIsolateHome(t, work)
	const sid = "ses_seed_long"
	const pairs = 40
	var dbMsgs []seedFixtureMessage
	var history []map[string]any
	seq := 0
	for i := 0; i < pairs; i++ {
		t1 := int64(1000 + i*2)
		t2 := t1 + 1
		uID := fmt.Sprintf("msg_u%02d", i)
		aID := fmt.Sprintf("msg_a%02d", i)
		prompt := fmt.Sprintf("Prompt %02d", i)
		answer := fmt.Sprintf("Answer %02d", i)
		seq++
		dbMsgs = append(dbMsgs, seedFixtureMessage{
			ID: uID, Type: "user", Seq: seq, Time: t1,
			Data: seedJSON(t, map[string]any{
				"time": map[string]any{"created": t1}, "text": prompt,
			}),
		})
		seq++
		dbMsgs = append(dbMsgs, seedFixtureMessage{
			ID: aID, Type: "assistant", Seq: seq, Time: t2,
			Data: seedJSON(t, map[string]any{
				"time":    map[string]any{"created": t2},
				"agent":   "build",
				"model":   map[string]any{"id": "gpt-5", "providerID": "openai"},
				"content": []any{},
			}),
			Parts: []seedFixturePart{{
				Ordinal: 0, Type: "text", Data: seedJSON(t, map[string]any{
					"type": "text", "text": answer,
				}),
			}},
		})
		history = append(history,
			map[string]any{"id": uID, "type": "user", "sessionID": sid,
				"time": map[string]any{"created": t1}, "text": prompt},
			map[string]any{"id": aID, "type": "assistant", "sessionID": sid,
				"time":    map[string]any{"created": t2},
				"agent":   "build",
				"model":   map[string]any{"id": "gpt-5", "providerID": "openai"},
				"content": []any{map[string]any{"type": "text", "text": answer}}},
		)
	}
	writeSeedStore(t, seedDBPath(home), sid, work, dbMsgs)
	historyGate := make(chan struct{})
	mock := newSeedMockServer(t, sid, work, "SEED_LONG_TOKEN", history, nil, historyGate, nil)
	restoreData := seedCreateRestore(t, work, "ctx-seed-long", sid)
	svc, _, rec := seedRestoredService(t, work, "ctx-seed-long", "edit", sid, restoreData, mock)
	ext := rec.External

	// Default bounded seed keeps the newest 64 messages (32 pairs).
	if len(ext.Parts) != 64 {
		t.Fatalf("seeded bounded parts = %d want 64", len(ext.Parts))
	}
	first := seedPartIDs(ext)
	if len(first) != 64 || first[0] != "msg_u08" || first[1] != "msg_a08:text:0" {
		t.Fatalf("bounded suffix start = %v", first[:minInt(4, len(first))])
	}
	seedWaitChannel(t, mock.historyStart, "long history request")
	close(historyGate)
	seedDrainUntil(t, svc, 5*time.Second, "__reattach.done", func(ev OpenCodeEvent) bool {
		return ev.Type == "__reattach.done"
	})
	wantIDs := make([]string, 0, pairs*2)
	for i := 0; i < pairs; i++ {
		wantIDs = append(wantIDs, fmt.Sprintf("msg_u%02d", i), fmt.Sprintf("msg_a%02d:text:0", i))
	}
	if got := seedJoin(seedPartIDs(ext)); got != seedJoin(wantIDs) {
		t.Fatalf("full history order mismatch after prepending older rows:\n got=%s\nwant=%s", got, seedJoin(wantIDs))
	}
	_, lines := buildExternalRows(ext)
	joined := strings.Join(lines, "\n")
	if strings.Index(joined, "Prompt 00") < 0 ||
		strings.Index(joined, "Prompt 00") >= strings.Index(joined, "Answer 39") {
		t.Fatalf("older prepended history order wrong in rows: %q", joined[:minInt(500, len(joined))])
	}
}

func TestOpenCodeSeedReaderBoundsAndValidation(t *testing.T) {
	work := t.TempDir()
	home := seedIsolateHome(t, work)
	const sid = "ses_bounds"
	dbPath := seedDBPath(home)
	writeSeedStore(t, dbPath, sid, work, seedBaseFixture(t, sid))

	defaults := opencodeSeedLimits{
		MaxMessages: opencodeSeedMaxMessages,
		MaxParts:    opencodeSeedMaxParts,
		MaxBytes:    opencodeSeedMaxBytes,
		Deadline:    time.Now().Add(10 * time.Second),
	}
	msgs, found, err := readOpenCodeSeedMessages(dbPath, sid, work, defaults)
	if err != nil || !found || len(msgs) != 7 {
		t.Fatalf("default read = msgs:%d found:%v err:%v", len(msgs), found, err)
	}
	if msgs[0].ID != "msg_a2" || msgs[len(msgs)-1].ID != "msg_u1" {
		t.Fatalf("newest-first read order = %s..%s", msgs[0].ID, msgs[len(msgs)-1].ID)
	}

	lim := defaults
	lim.MaxMessages = 2
	msgs, found, err = readOpenCodeSeedMessages(dbPath, sid, work, lim)
	if err != nil || !found || len(msgs) != 2 ||
		msgs[0].ID != "msg_a2" || msgs[1].ID != "msg_u2" {
		t.Fatalf("max messages cap = %+v err=%v", msgs, err)
	}

	lim = defaults
	lim.MaxParts = 2
	msgs, found, err = readOpenCodeSeedMessages(dbPath, sid, work, lim)
	if err != nil || !found || len(msgs) != 2 ||
		msgs[0].ID != "msg_a2" || msgs[1].ID != "msg_u2" {
		t.Fatalf("max parts cap = %+v err=%v", msgs, err)
	}

	lim = defaults
	lim.MaxBytes = 1
	msgs, found, err = readOpenCodeSeedMessages(dbPath, sid, work, lim)
	if err != nil || !found || len(msgs) != 0 {
		t.Fatalf("max bytes cap = msgs:%d found:%v err:%v", len(msgs), found, err)
	}

	lim = defaults
	lim.Deadline = time.Now().Add(-time.Millisecond)
	msgs, found, err = readOpenCodeSeedMessages(dbPath, sid, work, lim)
	if err != nil || !found || len(msgs) != 0 {
		t.Fatalf("deadline cap = msgs:%d found:%v err=%v", len(msgs), found, err)
	}

	if _, found, err := readOpenCodeSeedMessages(dbPath, "ses_absent", work, defaults); err != nil || found {
		t.Fatalf("missing session = found:%v err=%v", found, err)
	}
	if msgs, found, err := readOpenCodeSeedMessages(dbPath, sid, filepath.Join(work, "other"), defaults); err != nil || !found || len(msgs) != 0 {
		t.Fatalf("wrong directory = msgs:%d found:%v err:%v", len(msgs), found, err)
	}

	// Malformed message JSON aborts the seed.
	badDB := filepath.Join(t.TempDir(), "bad-msg.db")
	createTestStore(t, badDB,
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT NOT NULL, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal))`,
		fmt.Sprintf(`INSERT INTO session_v2 VALUES ('ses_bad', 'Bad', %s, 1, 2)`, seedSQLQuote(work)),
		`INSERT INTO session_message VALUES ('m1', 'ses_bad', 'user', 1, 10, 11, '{malformed')`,
	)
	msgs, found, err = readOpenCodeSeedMessages(badDB, "ses_bad", work, defaults)
	if err == nil {
		t.Fatalf("malformed session_message JSON accepted: msgs=%d found=%v", len(msgs), found)
	}

	// Malformed part JSON aborts the seed.
	badPartDB := filepath.Join(t.TempDir(), "bad-part.db")
	createTestStore(t, badPartDB,
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT NOT NULL, time_created INTEGER, time_updated INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal))`,
		fmt.Sprintf(`INSERT INTO session_v2 VALUES ('ses_badpart', 'Bad', %s, 1, 2)`, seedSQLQuote(work)),
		`INSERT INTO session_message VALUES ('a1', 'ses_badpart', 'assistant', 1, 10, 11, '{"content":[]}')`,
		`INSERT INTO session_part VALUES ('a1', 'ses_badpart', 0, 'text', NULL, 10, 11, '{broken')`,
	)
	if _, _, err := readOpenCodeSeedMessages(badPartDB, "ses_badpart", work, defaults); err == nil {
		t.Fatal("malformed session_part JSON accepted")
	}

	// Missing schema table is rejected.
	badSchemaDB := filepath.Join(t.TempDir(), "bad-schema.db")
	createTestStore(t, badSchemaDB,
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, directory TEXT)`,
	)
	if _, _, err := readOpenCodeSeedMessages(badSchemaDB, sid, work, defaults); err == nil {
		t.Fatal("missing session_message/session_part schema accepted")
	}

	// Corrupt file and symlink are rejected by the read-only opener.
	corrupt := filepath.Join(t.TempDir(), "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not a sqlite database at all"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readOpenCodeSeedMessages(corrupt, sid, work, defaults); err == nil {
		t.Fatal("corrupt store accepted")
	}
	link := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(dbPath, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readOpenCodeSeedMessages(link, sid, work, defaults); err == nil {
		t.Fatal("symlink store accepted")
	}
}

func TestOpenCodeSeedFallbackOnMissingCorruptUnsafeDB(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, dbPath, work, sid string)
	}{
		{
			name: "missing",
			setup: func(t *testing.T, dbPath, work, sid string) {
				_ = dbPath
			},
		},
		{
			name: "corrupt",
			setup: func(t *testing.T, dbPath, work, sid string) {
				if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dbPath, []byte("garbage not sqlite"), 0600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "symlink",
			setup: func(t *testing.T, dbPath, work, sid string) {
				target := filepath.Join(t.TempDir(), "target.db")
				writeSeedStore(t, target, sid, work, []seedFixtureMessage{{
					ID: "msg_bad", Type: "user", Seq: 1, Time: 50,
					Data: seedJSON(t, map[string]any{
						"time": map[string]any{"created": 50}, "text": "UNSAFE_SEED_TEXT",
					}),
				}})
				if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, dbPath); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "malformed",
			setup: func(t *testing.T, dbPath, work, sid string) {
				createTestStore(t, dbPath,
					`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT NOT NULL, time_created INTEGER, time_updated INTEGER)`,
					`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
					`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal))`,
					fmt.Sprintf(`INSERT INTO session_v2 VALUES (%s, 'Bad', %s, 1, 2)`, seedSQLQuote(sid), seedSQLQuote(work)),
					fmt.Sprintf(`INSERT INTO session_message VALUES ('m1', %s, 'user', 1, 10, 11, '{malformed')`, seedSQLQuote(sid)),
				)
			},
		},
		{
			name: "directory-mismatch",
			setup: func(t *testing.T, dbPath, work, sid string) {
				writeSeedStore(t, dbPath, sid, filepath.Join(work, "somewhere-else"), []seedFixtureMessage{{
					ID: "msg_other", Type: "user", Seq: 1, Time: 50,
					Data: seedJSON(t, map[string]any{
						"time": map[string]any{"created": 50}, "text": "WRONG_WORKSPACE_SEED",
					}),
				}})
			},
		},
		{
			name: "empty-session",
			setup: func(t *testing.T, dbPath, work, sid string) {
				writeSeedStore(t, dbPath, sid, work, nil)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			home := seedIsolateHome(t, work)
			const sid = "ses_fallback"
			dbPath := seedDBPath(home)
			tc.setup(t, dbPath, work, sid)
			historyGate := make(chan struct{})
			history := []map[string]any{
				{"id": "msg_fu", "type": "user", "sessionID": sid,
					"time": map[string]any{"created": 200}, "text": "Fallback prompt"},
				{"id": "msg_fa", "type": "assistant", "sessionID": sid,
					"time":    map[string]any{"created": 201},
					"agent":   "build",
					"model":   map[string]any{"id": "gpt-5", "providerID": "openai"},
					"content": []any{map[string]any{"type": "text", "text": "Fallback reply"}}},
			}
			mock := newSeedMockServer(t, sid, work, "SEED_FALLBACK_TOKEN",
				history, nil, historyGate, nil)
			restoreData := seedCreateRestore(t, work, "ctx-seed-fallback-"+tc.name, sid)
			svc, _, rec := seedRestoredService(t, work, "ctx-seed-fallback-"+tc.name,
				"edit", sid, restoreData, mock)
			ext := rec.External
			if len(ext.Parts) != 0 {
				t.Fatalf("fallback case seeded unexpectedly: %v", seedPartIDs(ext))
			}
			seedWaitChannel(t, mock.historyStart, "fallback HTTP history")
			close(historyGate)
			seedDrainUntil(t, svc, 3*time.Second, "__reattach.done", func(ev OpenCodeEvent) bool {
				return ev.Type == "__reattach.done"
			})
			if ext.Reattach != "attached" || ext.Error != "" {
				t.Fatalf("fallback reattach state = %q err=%q", ext.Reattach, ext.Error)
			}
			want := []string{"msg_fu", "msg_fa:text:0"}
			if got := seedJoin(seedPartIDs(ext)); got != seedJoin(want) {
				t.Fatalf("fallback HTTP replay parts = %s, want %s", got, seedJoin(want))
			}
			_, lines := buildExternalRows(ext)
			joined := strings.Join(lines, "\n")
			if !strings.Contains(joined, "Fallback reply") ||
				strings.Contains(joined, "UNSAFE_SEED_TEXT") ||
				strings.Contains(joined, "WRONG_WORKSPACE_SEED") {
				t.Fatalf("fallback rows mismatch: %q", joined)
			}
		})
	}
}

func TestOpenCodeSeedReadOnlyRoleKeepsStoreUntouched(t *testing.T) {
	work := t.TempDir()
	home := seedIsolateHome(t, work)
	const sid = "ses_ro"
	dbPath := seedDBPath(home)
	writeSeedStore(t, dbPath, sid, work, seedBaseFixture(t, sid))
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	historyGate := make(chan struct{})
	mock := newSeedMockServer(t, sid, work, "SEED_RO_TOKEN",
		seedBaseHTTPHistory(t, sid, "Seed answer two"), nil, historyGate, nil)
	restoreData := seedCreateRestore(t, work, "ctx-seed-ro", sid)
	svc, _, rec := seedRestoredService(t, work, "ctx-seed-ro", "read-only", sid, restoreData, mock)
	ext := rec.External
	if len(ext.Parts) != 8 {
		t.Fatalf("read-only role seeded parts = %d want 8", len(ext.Parts))
	}
	_, lines := buildExternalRows(ext)
	if !strings.Contains(strings.Join(lines, "\n"), "Seed answer two") {
		t.Fatalf("read-only role seed rows missing transcript: %v", lines)
	}
	// Role does not gate the read-only seed and the store stays read-only.
	seedWaitChannel(t, mock.historyStart, "read-only HTTP history")
	close(historyGate)
	seedDrainUntil(t, svc, 3*time.Second, "__reattach.done", func(ev OpenCodeEvent) bool {
		return ev.Type == "__reattach.done"
	})
	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	afterInfo, err := os.Stat(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) ||
		beforeInfo.Mode().Perm() != afterInfo.Mode().Perm() ||
		beforeInfo.Size() != afterInfo.Size() {
		t.Fatalf("read-only seed modified store: size %d->%d mode %o->%o",
			beforeInfo.Size(), afterInfo.Size(),
			beforeInfo.Mode().Perm(), afterInfo.Mode().Perm())
	}
}

func TestOpenCodeSeedNoSecretInRestoreOrDiagnostics(t *testing.T) {
	work := t.TempDir()
	home := seedIsolateHome(t, work)
	const sid = "ses_secret"
	const token = "SEED_AUTH_SECRET_TOKEN_XYZ"
	const transcriptSecret = "SECRET_TRANSCRIPT_ANSWER_XYZ"
	const toolSecret = "SECRET_TOOL_OUTPUT_XYZ"
	dbPath := seedDBPath(home)
	msgs := []seedFixtureMessage{
		{
			ID: "msg_su", Type: "user", Seq: 1, Time: 300,
			Data: seedJSON(t, map[string]any{
				"time": map[string]any{"created": 300}, "text": "Secret session prompt",
			}),
		},
		{
			ID: "msg_sa", Type: "assistant", Seq: 2, Time: 301,
			Data: seedJSON(t, map[string]any{
				"time":    map[string]any{"created": 301},
				"agent":   "build",
				"model":   map[string]any{"id": "gpt-5", "providerID": "openai"},
				"content": []any{},
			}),
			Parts: []seedFixturePart{
				{Ordinal: 0, Type: "text", Data: seedJSON(t, map[string]any{
					"type": "text", "text": transcriptSecret,
				})},
				{Ordinal: 1, Type: "tool", CallID: "call_secret", Data: seedJSON(t, map[string]any{
					"type": "tool", "id": "call_secret", "name": "shell",
					"state": map[string]any{
						"status": "completed",
						"input":  map[string]any{"command": "echo secret"},
						"content": []any{
							map[string]any{"type": "text", "text": toolSecret},
						},
						"metadata": map[string]any{},
					},
				})},
			},
		},
	}
	writeSeedStore(t, dbPath, sid, work, msgs)
	history := []map[string]any{
		{"id": "msg_su", "type": "user", "sessionID": sid,
			"time": map[string]any{"created": 300}, "text": "Secret session prompt"},
		{"id": "msg_sa", "type": "assistant", "sessionID": sid,
			"time":  map[string]any{"created": 301},
			"agent": "build",
			"model": map[string]any{"id": "gpt-5", "providerID": "openai"},
			"content": []any{
				map[string]any{"type": "text", "text": transcriptSecret},
				map[string]any{"type": "tool", "id": "call_secret", "name": "shell", "state": map[string]any{
					"status":   "completed",
					"input":    map[string]any{"command": "echo secret"},
					"content":  []any{map[string]any{"type": "text", "text": toolSecret}},
					"metadata": map[string]any{},
				}},
			}},
	}
	historyGate := make(chan struct{})
	mock := newSeedMockServer(t, sid, work, token, history, nil, historyGate, nil)
	restoreData := seedCreateRestore(t, work, "ctx-seed-secret", sid)
	if strings.Contains(string(restoreData), token) || strings.Contains(string(restoreData), transcriptSecret) {
		t.Fatal("initial restore unexpectedly contained secrets")
	}
	svc, ioc, rec := seedRestoredService(t, work, "ctx-seed-secret", "command", sid, restoreData, mock)
	ext := rec.External
	_, seededLines := buildExternalRows(ext)
	if !strings.Contains(strings.Join(seededLines, "\n"), transcriptSecret) {
		t.Fatalf("seed transcript missing expected in-memory content: %v", seededLines)
	}
	outPath := svc.restorePath
	savedSeed := saveRestoreAudit(t, svc, ioc, outPath)
	assertRestoreNoSecret(t, savedSeed, []string{token, transcriptSecret, toolSecret}, "restore after seed")
	seedWaitChannel(t, mock.historyStart, "secret HTTP history")
	close(historyGate)
	seedDrainUntil(t, svc, 3*time.Second, "__reattach.done", func(ev OpenCodeEvent) bool {
		return ev.Type == "__reattach.done"
	})
	savedReplay := saveRestoreAudit(t, svc, ioc, outPath)
	assertRestoreNoSecret(t, savedReplay, []string{token, transcriptSecret, toolSecret}, "restore after replay")
	// Adapter diagnostics/status must not echo the bearer token.
	for _, e := range svc.adapters.order {
		entry := svc.adapters.get(e)
		if entry == nil {
			continue
		}
		diag := adapterDiagnosticsForEntry(entry)
		raw, _ := json.Marshal(diag)
		if strings.Contains(string(raw), token) {
			t.Fatalf("diagnostics leaked token: %s", raw)
		}
		if entry.Adapter != nil {
			aRaw, _ := json.Marshal(svc.adapterStatusRow(entry))
			if strings.Contains(string(aRaw), token) {
				t.Fatalf("adapter status leaked token: %s", aRaw)
			}
		}
	}
}

func TestOpenCodeSeedPerBufferStoreSelection(t *testing.T) {
	work := t.TempDir()
	home := seedIsolateHome(t, work)
	runtimeDir := t.TempDir()
	const sid = "ses_pb"
	const bufferID = "buf-pb"
	// Put a stale/default store without the session, and the per-buffer store
	// with the actual transcript; per-buffer views must prefer their own store.
	writeSeedStore(t, seedDBPath(home), "ses_other", work, nil)
	bufferDB := filepath.Join(runtimeDir, "opencode", "buffers", bufferID, "data", "opencode.db")
	writeSeedStore(t, bufferDB, sid, work, seedBaseFixture(t, sid))

	svc := &contextService{runtimeDir: runtimeDir}
	ext := newExternalViewState("v1", sid, "", "main", "main", "Seed", "build")
	ext.BufferID = bufferID
	ext.bufferWork = "."
	plan, ok := svc.openCodeSeedPlanForView(ext)
	if !ok || len(plan.Events) == 0 {
		t.Fatalf("per-buffer seed plan missing: ok=%v events=%d", ok, len(plan.Events))
	}
	if got := svc.openCodeSeedCandidates(ext); len(got) == 0 || got[0].BufferID != bufferID {
		t.Fatalf("per-buffer candidate order = %+v", got)
	}
}

func BenchmarkOpenCodeSeedFirstFrame(b *testing.B) {
	work := b.TempDir()
	home := b.TempDir()
	oldHome, hadHome := os.LookupEnv("HOME")
	oldXDGData, hadXDGData := os.LookupEnv("XDG_DATA_HOME")
	oldXDGState, hadXDGState := os.LookupEnv("XDG_STATE_HOME")
	oldRuntime, hadRuntime := os.LookupEnv("TRICH_OPENCODE_RUNTIME")
	_ = os.Setenv("HOME", home)
	_ = os.Setenv("XDG_DATA_HOME", "")
	_ = os.Setenv("XDG_STATE_HOME", "")
	_ = os.Setenv("TRICH_OPENCODE_RUNTIME", "")
	defer func() {
		restoreEnv := func(k, v string, had bool) {
			if had {
				_ = os.Setenv(k, v)
			} else {
				_ = os.Unsetenv(k)
			}
		}
		restoreEnv("HOME", oldHome, hadHome)
		restoreEnv("XDG_DATA_HOME", oldXDGData, hadXDGData)
		restoreEnv("XDG_STATE_HOME", oldXDGState, hadXDGState)
		restoreEnv("TRICH_OPENCODE_RUNTIME", oldRuntime, hadRuntime)
	}()
	const sid = "ses_bench"
	dbPath := seedDBPath(home)
	var msgs []seedFixtureMessage
	seq := 0
	for i := 0; i < 32; i++ {
		t1 := int64(1000 + i*2)
		t2 := t1 + 1
		seq++
		msgs = append(msgs, seedFixtureMessage{
			ID: fmt.Sprintf("msg_bu%02d", i), Type: "user", Seq: seq, Time: t1,
			Data: seedJSONBench(map[string]any{
				"time": map[string]any{"created": t1}, "text": fmt.Sprintf("Prompt %02d", i),
			}),
		})
		seq++
		msgs = append(msgs, seedFixtureMessage{
			ID: fmt.Sprintf("msg_ba%02d", i), Type: "assistant", Seq: seq, Time: t2,
			Data: seedJSONBench(map[string]any{
				"time":    map[string]any{"created": t2},
				"agent":   "build",
				"model":   map[string]any{"id": "gpt-5", "providerID": "openai"},
				"content": []any{},
			}),
			Parts: []seedFixturePart{
				{Ordinal: 0, Type: "reasoning", Data: seedJSONBench(map[string]any{
					"type": "reasoning", "text": "Reasoning text " + strconv.Itoa(i),
				})},
				{Ordinal: 1, Type: "text", Data: seedJSONBench(map[string]any{
					"type": "text", "text": "Answer text " + strconv.Itoa(i),
				})},
			},
		})
	}
	// Use python-independent store creation via the test helper requires *testing.T;
	// build a minimal store through openSQLiteStoreCreate for benchmarks.
	writeSeedStoreBench(b, dbPath, sid, work, msgs)
	restoreData := seedCreateRestoreBench(b, work, "ctx-seed-bench", sid)
	svc, rec := seedRestoredServiceBench(b, work, "ctx-seed-bench", "edit", sid, restoreData)
	ext := rec.External
	adapterID := svc.primaryAdapterID()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ext.Parts = nil
		ext.partIdx = make(map[string]int)
		ext.partsRev = 0
		ext.partsContentRev = 0
		ext.renderCache = nil
		ext.clearOpenCodeSeedState()
		svc.seedRestoredTranscripts(adapterID, []string{sid})
		if len(ext.Parts) != 96 {
			b.Fatalf("seeded parts = %d want 96", len(ext.Parts))
		}
	}
}

func seedJSONBench(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func writeSeedStoreBench(b *testing.B, dbPath, sessionID, dir string, msgs []seedFixtureMessage) {
	b.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		b.Fatal(err)
	}
	db, err := openSQLiteStoreCreate(dbPath)
	if err != nil {
		b.Fatal(err)
	}
	defer db.close()
	err = withSQLiteTx(db, func(tx *sqliteStore) error {
		for _, ddl := range []string{
			`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT NOT NULL, time_created INTEGER, time_updated INTEGER)`,
			`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
			`CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal))`,
		} {
			if err := tx.execSQL(ddl); err != nil {
				return err
			}
		}
		if err := tx.execSQL(
			`INSERT INTO session_v2 VALUES (?, ?, ?, ?, ?)`,
			sessionID, "Seed Session", dir, strconv.FormatInt(1, 10), strconv.FormatInt(2, 10)); err != nil {
			return err
		}
		for _, m := range msgs {
			mSID := m.SessionID
			if mSID == "" {
				mSID = sessionID
			}
			if err := tx.execSQL(
				`INSERT INTO session_message VALUES (?, ?, ?, ?, ?, ?, ?)`,
				m.ID, mSID, m.Type, strconv.Itoa(m.Seq),
				strconv.FormatInt(m.Time, 10), strconv.FormatInt(m.Time+1, 10), m.Data); err != nil {
				return err
			}
			for _, p := range m.Parts {
				pTime := p.Time
				if pTime == 0 {
					pTime = m.Time
				}
				if err := tx.execSQL(
					`INSERT INTO session_part VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					m.ID, mSID, strconv.Itoa(p.Ordinal), p.Type, p.CallID,
					strconv.FormatInt(pTime, 10), strconv.FormatInt(pTime+1, 10), p.Data); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
}

func seedCreateRestoreBench(b *testing.B, work, ctxID, sessionID string) []byte {
	b.Helper()
	restorePath := filepath.Join(b.TempDir(), "restore.json")
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, ctxID, "command", 8)
	svc.restorePath = restorePath
	b.Cleanup(func() { svc.closeAsync() })
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"command"}`
	svc.handleLine(hello)
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.created",
		Data: map[string]any{
			"sessionID": sessionID, "title": "Seed Session", "agent": "build",
			"model": map[string]any{"id": "gpt-5", "providerID": "openai", "variant": "high"},
		},
	})
	line, _ := json.Marshal(map[string]any{
		"v": 1, "id": "save", "op": "restore-save", "source": "agent", "actor": "bench",
	})
	svc.handleLine(string(line))
	data, err := os.ReadFile(restorePath)
	if err != nil {
		b.Fatal(err)
	}
	return data
}

func seedRestoredServiceBench(b *testing.B, work, ctxID, role, sessionID string, restoreData []byte) (*contextService, *serviceViewRec) {
	b.Helper()
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, ctxID, role, 8)
	b.Cleanup(func() { svc.closeAsync() })
	hello := `{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`
	svc.handleLine(hello)
	if err := svc.loadRestoreBytes(restoreData); err != nil {
		b.Fatal(err)
	}
	// Build only the restored external view; no adapter is configured so the
	// benchmark measures the seed read/synthesize/apply first-frame work.
	rec := svc.vm.findExternal(svc.primaryAdapterID(), sessionID)
	if rec == nil {
		for _, r := range svc.vm.views {
			if r != nil && r.Kind == viewKindExternal && r.External != nil &&
				r.External.SessionID == sessionID {
				rec = r
				break
			}
		}
	}
	if rec == nil || rec.External == nil {
		b.Fatal("restored view missing")
	}
	rec.External.adapterRef = svc.primaryAdapterID()
	svc.vm.registerExternal(svc.primaryAdapterID(), sessionID, rec)
	return svc, rec
}

func TestOpenCodeSeedAuthoritativeRemovesRevertedMessage(t *testing.T) {
	work := t.TempDir()
	home := seedIsolateHome(t, work)
	const sid = "ses_seed_revert"
	writeSeedStore(t, seedDBPath(home), sid, work, seedBaseFixture(t, sid))
	historyGate := make(chan struct{})
	// Authoritative history no longer includes the system/synthetic/later messages.
	history := seedBaseHTTPHistory(t, sid, "Seed answer two")[:2]
	mock := newSeedMockServer(t, sid, work, "SEED_REVERT_TOKEN", history, nil, historyGate, nil)
	restoreData := seedCreateRestore(t, work, "ctx-seed-revert", sid)
	svc, _, rec := seedRestoredService(t, work, "ctx-seed-revert", "edit", sid, restoreData, mock)
	ext := rec.External
	if len(ext.Parts) != 8 {
		t.Fatalf("seed parts = %d want 8", len(ext.Parts))
	}
	seedWaitChannel(t, mock.historyStart, "revert history request")
	close(historyGate)
	seedDrainUntil(t, svc, 3*time.Second, "__reattach.done", func(ev OpenCodeEvent) bool {
		return ev.Type == "__reattach.done"
	})
	want := []string{"msg_u1", "msg_a1:reason:0", "msg_a1:text:0", "call_1"}
	if got := seedJoin(seedPartIDs(ext)); got != seedJoin(want) {
		t.Fatalf("post-authoritative-replay parts = %s, want %s", got, seedJoin(want))
	}
	_, lines := buildExternalRows(ext)
	if joined := strings.Join(lines, "\n"); !strings.Contains(joined, "Seed answer one") ||
		strings.Contains(joined, "Seed answer two") || strings.Contains(joined, "User prompt two") {
		t.Fatalf("authoritative replay did not reconcile removed messages: %q", joined)
	}
}
