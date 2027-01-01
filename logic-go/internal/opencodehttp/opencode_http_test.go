package opencodehttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ocmodel "trich/internal/ocmodel"
)

func TestHTTPAdapterCatalogAndSwitch(t *testing.T) {
	work := filepath.Clean(t.TempDir())
	const token = "secret-token-123"
	var mu sync.Mutex
	var requests []struct {
		Method string
		Path   string
		Query  string
		Auth   string
		Body   string
	}
	mode := "ok"
	block := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, struct {
			Method string
			Path   string
			Query  string
			Auth   string
			Body   string
		}{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(raw)})
		curMode := mode
		mu.Unlock()

		if curMode == "delay-agent" && r.URL.Path == "/api/agent" {
			<-block
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized token="+token, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/agent":
			if r.URL.Query().Get("location[directory]") != work {
				t.Errorf("agent location query = %q want %q", r.URL.Query().Get("location[directory]"), work)
			}
			agents := []map[string]any{
				{"id": "build\n", "name": " Build\x00 ", "mode": "primary", "description": "Default"},
				{"id": "hidden", "name": "Hidden", "mode": "subagent", "hidden": true},
				{"id": ""},
			}
			for i := 0; i < ocmodel.MaxOpenCodeAgents+5; i++ {
				agents = append(agents, map[string]any{
					"id": fmt.Sprintf("bulk-%02d", i), "name": strings.Repeat("x", 300),
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"location": work, "data": agents})
		case r.Method == "GET" && r.URL.Path == "/api/provider":
			if r.URL.Query().Get("location[directory]") != work {
				t.Errorf("provider location query = %q want %q", r.URL.Query().Get("location[directory]"), work)
			}
			providers := []map[string]any{
				{"id": "anthropic", "name": "Anthropic"},
				{"id": "openai", "name": "OpenAI"},
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"location": work, "data": providers})
		case r.Method == "GET" && r.URL.Path == "/api/model":
			if r.URL.Query().Get("location[directory]") != work {
				t.Errorf("model location query = %q want %q", r.URL.Query().Get("location[directory]"), work)
			}
			if curMode == "model-503" {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"model catalog unavailable"}`))
				return
			}
			models := []map[string]any{
				{
					"id": "claude-sonnet-4", "modelID": "claude-sonnet-4", "providerID": "anthropic",
					"name": "Claude \x00 Sonnet", "status": "active", "enabled": true,
					"limit": map[string]any{"context": 200000},
					"variants": []any{
						map[string]any{"id": "low"},
						map[string]any{"id": "high"},
						map[string]any{"id": "high"},
						"plain",
					},
				},
				{
					"id": "gpt-5", "modelID": "gpt-5", "providerID": "openai",
					"name": "GPT-5", "variants": map[string]any{"medium": map[string]any{}, "low": map[string]any{}},
					"enabled": false,
				},
			}
			for i := 0; i < ocmodel.MaxOpenCodeModels+3; i++ {
				models = append(models, map[string]any{
					"id": fmt.Sprintf("bulk-%03d", i), "providerID": "p", "enabled": true,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"location": work, "data": models})
		case r.Method == "POST" && r.URL.Path == "/api/session/ses_1/agent":
			if curMode == "agent-bad" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"unknown agent token=` + token + `"}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "POST" && r.URL.Path == "/api/session/ses_1/model":
			if curMode == "model-variant-bad" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"variant unsupported token=` + token + `"}`))
				return
			}
			if curMode == "model-404" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"model not found"}`))
				return
			}
			if curMode == "model-503" {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"model catalog unavailable"}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-test", token, work, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	agents, err := a.ListAgents()
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != ocmodel.MaxOpenCodeAgents || agents[0].ID != "build" ||
		agents[0].Name != "Build" || agents[1].Hidden == false {
		t.Fatalf("http agents parse/bounds/sanitize mismatch: len=%d first=%+v second=%+v",
			len(agents), agents[0], agents[1])
	}

	providers, err := a.ListProviders()
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 2 || providers[0].ID != "anthropic" ||
		providers[0].Name != "Anthropic" || providers[1].ID != "openai" {
		t.Fatalf("http providers mismatch: %+v", providers)
	}

	models, err := a.ListModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != ocmodel.MaxOpenCodeModels || models[0].ID != "claude-sonnet-4" ||
		models[0].Name != "Claude  Sonnet" || models[0].ContextLimit != 200000 ||
		len(models[0].Variants) != 3 || models[0].Variants[0] != "low" ||
		models[0].Variants[1] != "high" || models[0].Variants[2] != "plain" ||
		models[1].Enabled != false || len(models[1].Variants) != 2 ||
		models[1].Variants[0] != "low" || models[1].Variants[1] != "medium" {
		t.Fatalf("http models parse/bounds/variants mismatch: len=%d first=%+v second=%+v",
			len(models), models[0], models[1])
	}
	providerModels, err := a.ListProviderModels("anthropic")
	if err != nil {
		t.Fatal(err)
	}
	if len(providerModels) != 1 || providerModels[0].ID != "claude-sonnet-4" ||
		providerModels[0].ProviderID != "anthropic" {
		t.Fatalf("http provider models filter mismatch: %+v", providerModels)
	}

	res, err := a.SwitchAgent("ses_1", "planner")
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "session.agent" || res.Agent != "planner" || res.SessionID != "ses_1" {
		t.Fatalf("http switch agent result mismatch: %+v", res)
	}
	res, err = a.SwitchModel("ses_1", ocmodel.AdapterModelRef{
		ID: "claude-sonnet-4", ProviderID: "anthropic", Variant: "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "session.model" || res.Model != "claude-sonnet-4" ||
		res.Provider != "anthropic" || res.Variant != "high" {
		t.Fatalf("http switch model result mismatch: %+v", res)
	}

	mu.Lock()
	var agentReq, modelReq struct {
		Method, Path, Query, Auth, Body string
	}
	for _, r := range requests {
		if r.Method == "POST" && r.Path == "/api/session/ses_1/agent" {
			agentReq.Method, agentReq.Path, agentReq.Query, agentReq.Auth, agentReq.Body =
				r.Method, r.Path, r.Query, r.Auth, r.Body
		}
		if r.Method == "POST" && r.Path == "/api/session/ses_1/model" {
			modelReq.Method, modelReq.Path, modelReq.Query, modelReq.Auth, modelReq.Body =
				r.Method, r.Path, r.Query, r.Auth, r.Body
		}
	}
	mu.Unlock()
	if agentReq.Body != `{"agent":"planner"}` ||
		agentReq.Auth != "Bearer "+token {
		t.Fatalf("http switch agent request mismatch: %+v", agentReq)
	}
	var modelBody struct {
		Model struct {
			ID         string `json:"id"`
			ProviderID string `json:"providerID"`
			Variant    string `json:"variant"`
		} `json:"model"`
	}
	if err := json.Unmarshal([]byte(modelReq.Body), &modelBody); err != nil {
		t.Fatalf("http switch model body json: %v body=%q", err, modelReq.Body)
	}
	if modelBody.Model.ID != "claude-sonnet-4" ||
		modelBody.Model.ProviderID != "anthropic" ||
		modelBody.Model.Variant != "high" ||
		modelReq.Auth != "Bearer "+token {
		t.Fatalf("http switch model request mismatch: %+v body=%+v", modelReq, modelBody)
	}

	setMode := func(m string) {
		mu.Lock()
		mode = m
		mu.Unlock()
	}

	setMode("agent-bad")
	_, err = a.SwitchAgent("ses_1", "missing")
	if errors.Is(err, ocmodel.ErrOpenCodeAgentNotFound) == false {
		t.Fatalf("http switch agent 404 err = %v", err)
	}
	if err != nil && strings.Contains(err.Error(), token) {
		t.Fatalf("http agent error leaked token: %v", err)
	}

	setMode("model-variant-bad")
	_, err = a.SwitchModel("ses_1", ocmodel.AdapterModelRef{
		ID: "claude-sonnet-4", ProviderID: "anthropic", Variant: "bogus",
	})
	if errors.Is(err, ocmodel.ErrOpenCodeVariantUnsupported) == false {
		t.Fatalf("http switch model variant err = %v", err)
	}
	if err != nil && strings.Contains(err.Error(), token) {
		t.Fatalf("http variant error leaked token: %v", err)
	}

	setMode("model-404")
	if _, err = a.SwitchModel("ses_1", ocmodel.AdapterModelRef{
		ID: "nope", ProviderID: "anthropic",
	}); errors.Is(err, ocmodel.ErrOpenCodeModelNotFound) == false {
		t.Fatalf("http switch model 404 err = %v", err)
	}

	setMode("model-503")
	if _, err = a.SwitchModel("ses_1", ocmodel.AdapterModelRef{
		ID: "claude-sonnet-4", ProviderID: "anthropic",
	}); errors.Is(err, ocmodel.ErrOpenCodeModelUnavailable) == false {
		t.Fatalf("http switch model 503 err = %v", err)
	}
	if _, err = a.ListModels(); errors.Is(err, ocmodel.ErrOpenCodeModelUnavailable) == false {
		t.Fatalf("http list models 503 err = %v", err)
	}

	// Request timeout returns a sanitized error and no token.
	setMode("delay-agent")
	a.client.Timeout = 60 * time.Millisecond
	start := time.Now()
	_, err = a.ListAgents()
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("http agent timeout not enforced: err=%v elapsed=%v", err, time.Since(start))
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("http timeout error leaked token: %v", err)
	}
	close(block)
}

func TestHTTPAdapterAttachMetadataAndHistory(t *testing.T) {
	const token = "attach-secret-456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/session/ses_attach":
			_, _ = w.Write([]byte(`{"data":{"id":"ses_attach","title":"Attached","agent":"planner","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}`))
		case "/api/session/ses_attach/message":
			_, _ = w.Write([]byte(`{"data":[
				{"id":"m1","type":"assistant","sessionID":"ses_attach","agent":"build","model":{"id":"gpt-5","providerID":"openai","variant":"low"},"content":[],"tokens":{"input":100,"output":20}},
				{"id":"m2","type":"model-switched","sessionID":"ses_attach","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}
			]}`))
		case "/api/session/ses_attach/permission",
			"/api/session/ses_attach/form",
			"/api/session/ses_attach/question":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-attach", token, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	res, events, err := a.AttachSession("ses_attach")
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "Attached" || res.Agent != "planner" ||
		res.Model != "claude-sonnet-4" || res.Provider != "anthropic" ||
		res.Variant != "high" {
		t.Fatalf("http attach metadata mismatch: %+v", res)
	}
	var agentEvents []string
	var modelEvents []ocmodel.AdapterModelRef
	for _, ev := range events {
		switch ev.Type {
		case "session.agent.selected":
			agentEvents = append(agentEvents, ocmodel.GetStr(ev.Data, "agent"))
		case "session.model.selected":
			mm, _ := ocmodel.MapGet(ev.Data, "model")
			modelEvents = append(modelEvents, ocmodel.AdapterModelRef{
				ID: ocmodel.GetStr(mm, "id"), ProviderID: ocmodel.GetStr(mm, "providerID"),
				Variant: ocmodel.GetStr(mm, "variant"),
			})
		}
	}
	if len(agentEvents) != 1 || agentEvents[0] != "build" {
		t.Fatalf("http attach agent history mismatch: %#v", agentEvents)
	}
	if len(modelEvents) != 2 || modelEvents[0].ID != "gpt-5" ||
		modelEvents[1].ID != "claude-sonnet-4" ||
		modelEvents[1].ProviderID != "anthropic" ||
		modelEvents[1].Variant != "high" {
		t.Fatalf("http attach model history mismatch: %#v", modelEvents)
	}
	var stepTokens any
	for _, ev := range events {
		if ev.Type == "session.step.ended" {
			stepTokens = ev.Data["tokens"]
		}
	}
	stepMap, _ := stepTokens.(map[string]any)
	if ocmodel.GetInt(stepMap, "input") != 100 || ocmodel.GetInt(stepMap, "output") != 20 {
		t.Fatalf("history step tokens event mismatch: %#v", stepTokens)
	}
	foundSessionModel := false
	for _, ev := range events {
		if ev.Type != "session.created" && ev.Type != "session.updated" {
			continue
		}
		if mm, ok := ocmodel.MapGet(ev.Data, "model"); ok &&
			ocmodel.GetStr(mm, "id") == "claude-sonnet-4" &&
			ocmodel.GetStr(mm, "providerID") == "anthropic" &&
			ocmodel.GetStr(mm, "variant") == "high" {
			foundSessionModel = true
		}
	}
	if foundSessionModel == false {
		t.Fatalf("http attach session info event missing model: %+v", events)
	}
}

func TestHTTPAdapterHistoryPagination(t *testing.T) {
	const token = "pagination-secret"
	var mu sync.Mutex
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/session/ses_pages":
			_, _ = w.Write([]byte(`{"data":{"id":"ses_pages","title":"Paged","agent":"build","model":{"id":"m","providerID":"p"}}}`))
		case "/api/session/ses_pages/message":
			mu.Lock()
			queries = append(queries, r.URL.RawQuery)
			mu.Unlock()
			q := r.URL.Query()
			if q.Get("limit") != "200" {
				t.Errorf("history limit = %q want 200", q.Get("limit"))
			}
			switch q.Get("cursor") {
			case "":
				if q.Get("order") != "asc" {
					t.Errorf("first history page order = %q want asc", q.Get("order"))
				}
				_, _ = w.Write([]byte(`{"data":[
					{"id":"u1","type":"user","sessionID":"ses_pages","text":"prompt one","time":{"created":1}},
					{"id":"a1","type":"assistant","sessionID":"ses_pages","time":{"created":2},"content":[{"type":"text","text":"reply one"}]}
				],"cursor":{"next":"c1"}}`))
			case "c1":
				if q.Get("order") != "" {
					t.Errorf("cursor page must not combine order: %q", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"data":[
					{"id":"u1","type":"user","sessionID":"ses_pages","text":"prompt one","time":{"created":1}},
					{"id":"u2","type":"user","sessionID":"ses_pages","text":"prompt two","time":{"created":3}},
					{"id":"a2","type":"assistant","sessionID":"ses_pages","time":{"created":4},"content":[{"type":"text","text":"reply two"}]}
				],"cursor":{"next":"c2"}}`))
			case "c2":
				_, _ = w.Write([]byte(`{"data":[],"cursor":{"next":"c2"}}`))
			default:
				t.Errorf("unexpected cursor %q", q.Get("cursor"))
				w.WriteHeader(http.StatusBadRequest)
			}
		case "/api/session/ses_pages/permission",
			"/api/session/ses_pages/form",
			"/api/session/ses_pages/question":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-pages", token, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_, events, err := a.AttachSession("ses_pages")
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	var replies []string
	for _, ev := range events {
		switch ev.Type {
		case "session.inbox.enqueued":
			if item, ok := ocmodel.MapGet(ev.Data, "item"); ok {
				if payload, ok := ocmodel.MapGet(item, "payload"); ok {
					prompts = append(prompts, ocmodel.GetStr(payload, "text"))
				}
			}
		case "session.text.ended":
			replies = append(replies, ocmodel.GetStr(ev.Data, "text"))
		}
	}
	if strings.Join(prompts, "|") != "prompt one|prompt two" {
		t.Fatalf("paged user prompts = %#v want both pages deduped/ordered", prompts)
	}
	if strings.Join(replies, "|") != "reply one|reply two" {
		t.Fatalf("paged replies = %#v want both pages ordered", replies)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 3 {
		t.Fatalf("history requests = %#v want 3 (two pages + terminal empty)", queries)
	}
}

func TestHTTPAdapterStartEmitsModelLimits(t *testing.T) {
	const token = "model-limits-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/model":
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-4","modelID":"claude-sonnet-4","providerID":"anthropic","limit":{"context":200000}},{"id":"no-limit","providerID":"openai"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-limits", token, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events := make(chan ocmodel.OpenCodeEvent, 16)
	a.Start(func(ev ocmodel.OpenCodeEvent) {
		events <- ev
	})
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type != "adapter.model_limits" {
				continue
			}
			arr, _ := ev.Data["models"].([]any)
			if len(arr) != 1 {
				t.Fatalf("model limits rows = %#v", arr)
			}
			row, _ := arr[0].(map[string]any)
			if ocmodel.GetStr(row, "id") != "claude-sonnet-4" ||
				ocmodel.GetStr(row, "provider_id") != "anthropic" ||
				ocmodel.GetInt(row, "context_limit") != 200000 {
				t.Fatalf("model limits row mismatch: %#v", row)
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for adapter.model_limits event")
		}
	}
}

func TestHTTPAdapterRetriesColdModelCatalog(t *testing.T) {
	const token = "model-cold-secret"
	var mu sync.Mutex
	modelCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/model":
			mu.Lock()
			modelCalls++
			call := modelCalls
			mu.Unlock()
			if call == 1 {
				_, _ = w.Write([]byte(`{"data":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"test-model","modelID":"test-model","providerID":"goat","limit":{"context":240}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-cold", token, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events := make(chan ocmodel.OpenCodeEvent, 32)
	a.Start(func(ev ocmodel.OpenCodeEvent) {
		events <- ev
	})
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type != "adapter.model_limits" {
				continue
			}
			arr, _ := ev.Data["models"].([]any)
			if len(arr) != 1 {
				t.Fatalf("cold retry model limits rows = %#v", arr)
			}
			row, _ := arr[0].(map[string]any)
			if ocmodel.GetStr(row, "provider_id") != "goat" ||
				ocmodel.GetStr(row, "id") != "test-model" ||
				ocmodel.GetInt(row, "context_limit") != 240 {
				t.Fatalf("cold retry model limits row mismatch: %#v", row)
			}
			mu.Lock()
			calls := modelCalls
			mu.Unlock()
			if calls < 2 {
				t.Fatalf("cold catalog was not retried: calls=%d", calls)
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for retried adapter.model_limits event")
		}
	}
}

func TestHTTPAdapterModelLimitsBeyondPickerCap(t *testing.T) {
	const token = "model-beyond-cap-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/provider":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
				{"id": "bulk", "name": "Bulk"},
				{"id": "ollama", "name": "Ollama"},
			}})
		case "/api/model":
			models := make([]map[string]any, 0, ocmodel.MaxOpenCodeModels+45)
			for i := 0; i < ocmodel.MaxOpenCodeModels+44; i++ {
				models = append(models, map[string]any{
					"id": fmt.Sprintf("bulk-%03d", i), "modelID": fmt.Sprintf("bulk-%03d", i),
					"providerID": "bulk", "limit": map[string]any{"context": 1000 + i},
				})
			}
			models = append(models, map[string]any{
				"id": "deepseek-v4.1-flash:1214", "modelID": "deepseek-v4.1-flash:1214",
				"providerID": "ollama", "limit": map[string]any{"context": 1048576},
			})
			_ = json.NewEncoder(w).Encode(map[string]any{"data": models})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-beyond", token, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	models, err := a.ListModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != ocmodel.MaxOpenCodeModels {
		t.Fatalf("picker catalog cap changed: got %d want %d", len(models), ocmodel.MaxOpenCodeModels)
	}
	for _, m := range models {
		if m.ProviderID == "ollama" {
			t.Fatalf("picker catalog unexpectedly included model beyond cap: %+v", m)
		}
	}
	providers, err := a.ListProviders()
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 2 || providers[1].ID != "ollama" {
		t.Fatalf("provider catalog mismatch: %+v", providers)
	}
	ollama, err := a.ListProviderModels("ollama")
	if err != nil {
		t.Fatal(err)
	}
	if len(ollama) != 1 || ollama[0].ID != "deepseek-v4.1-flash:1214" ||
		ollama[0].ProviderID != "ollama" {
		t.Fatalf("lazy provider models missed late-sorted provider: %+v", ollama)
	}
	events := make(chan ocmodel.OpenCodeEvent, 32)
	a.Start(func(ev ocmodel.OpenCodeEvent) {
		events <- ev
	})
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type != "adapter.model_limits" {
				continue
			}
			arr, _ := ev.Data["models"].([]any)
			if len(arr) <= ocmodel.MaxOpenCodeModels {
				t.Fatalf("limits event truncated at picker cap: rows=%d", len(arr))
			}
			found := false
			for _, it := range arr {
				row, _ := it.(map[string]any)
				if ocmodel.GetStr(row, "id") == "deepseek-v4.1-flash:1214" &&
					ocmodel.GetStr(row, "provider_id") == "ollama" &&
					ocmodel.GetInt(row, "context_limit") == 1048576 {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("target ollama model limit missing from event: rows=%d", len(arr))
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for beyond-cap adapter.model_limits event")
		}
	}
}

func TestHTTPAdapterHistoryPartOrdinalsMatchLiveTypes(t *testing.T) {
	const token = "ordinal-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != "GET" || r.URL.Path != "/api/session/ses_ord/message" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a_ord","type":"assistant","sessionID":"ses_ord","time":{"created":2},"content":[
			{"type":"reasoning","text":"thinking zero"},
			{"type":"text","text":"reply zero"},
			{"type":"reasoning","text":"thinking one"},
			{"type":"text","text":"reply one"}
		]}]}`))
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-ord", token, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, err := a.collectHistoryEvents("ses_ord")
	if err != nil {
		t.Fatal(err)
	}
	var textOrdinals, reasonOrdinals []int
	for _, ev := range events {
		switch ev.Type {
		case "session.text.ended":
			textOrdinals = append(textOrdinals, ocmodel.GetInt(ev.Data, "ordinal"))
			if ocmodel.GetStr(ev.Data, "assistantMessageID") != "a_ord" {
				t.Fatalf("text event assistantMessageID = %q", ocmodel.GetStr(ev.Data, "assistantMessageID"))
			}
		case "session.reasoning.ended":
			reasonOrdinals = append(reasonOrdinals, ocmodel.GetInt(ev.Data, "ordinal"))
		}
	}
	if len(textOrdinals) != 2 || textOrdinals[0] != 0 || textOrdinals[1] != 1 {
		t.Fatalf("history text ordinals = %v want [0 1] (per-type, matching live stream part ids)", textOrdinals)
	}
	if len(reasonOrdinals) != 2 || reasonOrdinals[0] != 0 || reasonOrdinals[1] != 1 {
		t.Fatalf("history reasoning ordinals = %v want [0 1]", reasonOrdinals)
	}
}

func TestHTTPActiveSnapshotOnSSEConnectAndReconnect(t *testing.T) {
	var mu sync.Mutex
	activeCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/event":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return
		case r.Method == "GET" && r.URL.Path == "/api/session/active":
			mu.Lock()
			activeCalls++
			n := activeCalls
			mu.Unlock()
			if n == 1 {
				_, _ = w.Write([]byte(`{"data":{"ses_live":{"type":"busy"},"ses_sleep":{"type":"idle"}}}`))
			} else {
				_, _ = w.Write([]byte(`{"data":{}}`))
			}
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-active", "", t.TempDir(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan ocmodel.OpenCodeEvent, 8)
	a.Start(func(ev ocmodel.OpenCodeEvent) {
		if ev.Type == "__adapter.active" {
			select {
			case events <- ev:
			default:
			}
		}
	})
	defer a.Close()

	read := func() ocmodel.OpenCodeEvent {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case ev := <-events:
				return ev
			case <-deadline:
				t.Fatal("timed out waiting for __adapter.active snapshot")
			}
		}
	}
	first := read()
	if !ocmodel.GetBool(first.Data, "complete") {
		t.Fatalf("first snapshot complete = false: %+v", first.Data)
	}
	ids, _ := first.Data["active"].([]string)
	if len(ids) != 1 || ids[0] != "ses_live" {
		t.Fatalf("first snapshot active = %#v want [ses_live]", first.Data["active"])
	}
	second := read()
	if !ocmodel.GetBool(second.Data, "complete") {
		t.Fatalf("second snapshot complete = false: %+v", second.Data)
	}
	ids, _ = second.Data["active"].([]string)
	if len(ids) != 0 {
		t.Fatalf("second snapshot active = %#v want []", second.Data["active"])
	}
	mu.Lock()
	calls := activeCalls
	mu.Unlock()
	if calls < 2 {
		t.Fatalf("active snapshot calls = %d want >=2", calls)
	}
}

func TestHTTPAdapterRevertMessageStageCommitReload(t *testing.T) {
	const token = "revert-secret-123"
	work := t.TempDir()
	var mu sync.Mutex
	var order []string
	var stageBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		order = append(order, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/session/ses_revert/revert/stage":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("stage body invalid JSON: %v", err)
			}
			mu.Lock()
			stageBody = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"data":{"messageID":"m2"}}`))
		case r.Method == "POST" && r.URL.Path == "/api/session/ses_revert/revert/commit":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "GET" && r.URL.Path == "/api/session/ses_revert/message":
			_, _ = w.Write([]byte(`{"data":[
				{"id":"u1","type":"user","sessionID":"ses_revert","text":"keep","time":{"created":1}},
				{"id":"a1","type":"assistant","sessionID":"ses_revert","content":[{"type":"text","text":"reply"}],"time":{"created":2}}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	a, err := newHTTPOpenCodeAdapterWithRawToken(
		server.URL, "http-revert", token, work, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	events, err := a.RevertMessage("ses_revert", "m2")
	if err != nil {
		t.Fatalf("RevertMessage failed: %v", err)
	}
	mu.Lock()
	gotOrder := append([]string(nil), order...)
	gotBody := stageBody
	mu.Unlock()
	wantOrder := "POST /api/session/ses_revert/revert/stage,POST /api/session/ses_revert/revert/commit,GET /api/session/ses_revert/message"
	if strings.Join(gotOrder, ",") != wantOrder {
		t.Fatalf("revert request order = %v want %s", gotOrder, wantOrder)
	}
	if gotBody["messageID"] != "m2" {
		t.Fatalf("stage messageID = %v want m2", gotBody["messageID"])
	}
	if files, ok := gotBody["files"].(bool); !ok || files {
		t.Fatalf("stage files = %v want false (file changes kept)", gotBody["files"])
	}
	sawUser := false
	sawText := false
	for _, ev := range events {
		if ev.Type == "session.inbox.enqueued" && ocmodel.GetStr(ev.Data, "inboxID") == "u1" {
			sawUser = true
		}
		if ev.Type == "session.text.ended" && ocmodel.GetStr(ev.Data, "assistantMessageID") == "a1" {
			sawText = true
		}
		if ocmodel.GetStr(ev.Data, "inboxID") == "m2" ||
			ocmodel.GetStr(ev.Data, "assistantMessageID") == "m2" {
			t.Fatalf("revert reload kept removed message event: %+v", ev)
		}
	}
	if !sawUser || !sawText {
		t.Fatalf("revert reload events missing kept transcript: %+v", events)
	}
}

func TestHTTPAdapterRevertMessageErrorsAndRedaction(t *testing.T) {
	const token = "revert-error-secret-456"
	work := t.TempDir()
	cases := []struct {
		name       string
		stageCode  int
		stageBody  string
		commitCode int
		histCode   int
		check      func(t *testing.T, err error, order []string)
	}{
		{
			name: "busy", stageCode: http.StatusConflict,
			stageBody: `{"error":"session busy token=` + token + `"}`,
			check: func(t *testing.T, err error, order []string) {
				if !errors.Is(err, ocmodel.ErrOpenCodeSessionBusy) {
					t.Fatalf("409 error = %v want ErrOpenCodeSessionBusy", err)
				}
				if strings.Contains(err.Error(), token) {
					t.Fatalf("revert error leaked token: %v", err)
				}
				if len(order) != 1 || !strings.HasSuffix(order[0], "/revert/stage") {
					t.Fatalf("409 busy must stop before commit: %v", order)
				}
			},
		},
		{
			name: "message-not-found", stageCode: http.StatusNotFound,
			stageBody: `{"error":"message not found token=` + token + `"}`,
			check: func(t *testing.T, err error, order []string) {
				if !errors.Is(err, ocmodel.ErrOpenCodeMessageNotFound) {
					t.Fatalf("404 error = %v want ErrOpenCodeMessageNotFound", err)
				}
				if strings.Contains(err.Error(), token) {
					t.Fatalf("revert error leaked token: %v", err)
				}
				if len(order) != 1 {
					t.Fatalf("404 must stop before commit: %v", order)
				}
			},
		},
		{
			name: "commit-failure-clears-stage", commitCode: http.StatusInternalServerError,
			check: func(t *testing.T, err error, order []string) {
				if err == nil {
					t.Fatal("commit failure should return an error")
				}
				if errors.Is(err, ocmodel.ErrOpenCodeRevertCommitted) {
					t.Fatalf("commit failure must not report committed revert: %v", err)
				}
				want := []string{
					"/api/session/ses_err/revert/stage",
					"/api/session/ses_err/revert/commit",
					"/api/session/ses_err/revert",
				}
				got := make([]string, len(order))
				for i, item := range order {
					parts := strings.SplitN(item, " ", 2)
					got[i] = strings.TrimSpace(parts[len(parts)-1])
				}
				if len(got) != len(want) {
					t.Fatalf("commit failure cleanup order = %v want %v", got, want)
				}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("commit failure cleanup order = %v want %v", got, want)
					}
				}
			},
		},
		{
			name: "reload-failure-after-commit", histCode: http.StatusInternalServerError,
			check: func(t *testing.T, err error, order []string) {
				if !errors.Is(err, ocmodel.ErrOpenCodeRevertCommitted) {
					t.Fatalf("post-commit reload error = %v want ErrOpenCodeRevertCommitted", err)
				}
				if len(order) != 3 {
					t.Fatalf("reload failure should follow stage+commit: %v", order)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var order []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+token {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				mu.Lock()
				order = append(order, r.Method+" "+r.URL.Path)
				mu.Unlock()
				switch {
				case r.Method == "POST" && r.URL.Path == "/api/session/ses_err/revert/stage":
					if tc.stageCode != 0 {
						w.WriteHeader(tc.stageCode)
						if tc.stageBody != "" {
							_, _ = w.Write([]byte(tc.stageBody))
						}
						return
					}
					_, _ = w.Write([]byte(`{"data":{"messageID":"m2"}}`))
				case r.Method == "POST" && r.URL.Path == "/api/session/ses_err/revert/commit":
					if tc.commitCode != 0 {
						w.WriteHeader(tc.commitCode)
						_, _ = w.Write([]byte(`{"error":"commit failed token=` + token + `"}`))
						return
					}
					w.WriteHeader(http.StatusNoContent)
				case r.Method == "DELETE" && r.URL.Path == "/api/session/ses_err/revert":
					w.WriteHeader(http.StatusNoContent)
				case r.Method == "GET" && r.URL.Path == "/api/session/ses_err/message":
					if tc.histCode != 0 {
						w.WriteHeader(tc.histCode)
						_, _ = w.Write([]byte(`{"error":"history failed"}`))
						return
					}
					_, _ = w.Write([]byte(`{"data":[]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			a, err := newHTTPOpenCodeAdapterWithRawToken(
				server.URL, "http-revert-err", token, work, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			_, err = a.RevertMessage("ses_err", "m2")
			if err == nil {
				t.Fatal("expected revert error")
			}
			if strings.Contains(err.Error(), token) {
				t.Fatalf("revert error leaked token: %v", err)
			}
			mu.Lock()
			gotOrder := append([]string(nil), order...)
			mu.Unlock()
			tc.check(t, err, gotOrder)
		})
	}
}
