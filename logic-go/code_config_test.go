package logic

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCatalogCopyBoundsAndSanitize(t *testing.T) {
	t.Parallel()
	agents := make([]AdapterAgentInfo, 0, MaxOpenCodeAgents+12)
	agents = append(agents, AdapterAgentInfo{ID: "  build\n", Name: "Build\x00", Mode: "primary"})
	agents = append(agents, AdapterAgentInfo{ID: "", Name: "empty"})
	agents = append(agents, AdapterAgentInfo{ID: "\x01\x02"})
	for i := 0; i < MaxOpenCodeAgents+10; i++ {
		agents = append(agents, AdapterAgentInfo{
			ID: fmt.Sprintf("agent-%02d", i), Name: strings.Repeat("n", 300),
		})
	}
	gotAgents := CopyAdapterAgents(agents)

	if len(gotAgents) > MaxOpenCodeAgents || len(gotAgents) == 0 {
		t.Fatalf("agents not bounded: len=%d", len(gotAgents))
	}
	if gotAgents[0].ID != "build" || gotAgents[0].Name != "Build" {
		t.Fatalf("agent sanitize mismatch: %+v", gotAgents[0])
	}
	for _, a := range gotAgents {
		if a.ID == "" || len(a.ID) > MaxOpenCodeCatalogID ||
			len(a.Name) > MaxOpenCodeCatalogName ||
			strings.ContainsAny(a.ID+a.Name+a.Description, "\n\r\t\x00\x01") {
			t.Fatalf("agent not sanitized/bounded: %+v", a)
		}
	}

	providers := []AdapterProviderInfo{
		{ID: " openai\n", Name: "Open\x00AI"},
		{ID: ""},
		{ID: "openai", Name: "Duplicate"},
	}
	for i := 0; i < MaxOpenCodeProviders+5; i++ {
		providers = append(providers, AdapterProviderInfo{
			ID: fmt.Sprintf("provider-%02d", i), Name: strings.Repeat("p", 300),
		})
	}
	gotProviders := CopyAdapterProviders(providers)

	if len(gotProviders) != MaxOpenCodeProviders || gotProviders[0].ID != "openai" ||
		gotProviders[0].Name != "OpenAI" || gotProviders[1].ID != "provider-00" {
		t.Fatalf("providers copy mismatch: len=%d first=%+v second=%+v",
			len(gotProviders), gotProviders[0], gotProviders[1])
	}
	for _, p := range gotProviders {
		if p.ID == "" || len(p.ID) > MaxOpenCodeCatalogID ||
			len(p.Name) > MaxOpenCodeCatalogName ||
			strings.ContainsAny(p.ID+p.Name, "\n\r\t\x00\x01") {
			t.Fatalf("provider not sanitized/bounded: %+v", p)
		}
	}

	models := make([]AdapterModelInfo, 0, MaxOpenCodeModels+5)
	models = append(models,
		AdapterModelInfo{
			ID: " gpt-5\n", ProviderID: "openai", Name: "GPT\x00",
			Variants: []string{" high ", "low", "high", "", "\x01", strings.Repeat("v", 90)},
			Enabled:  true,
		},
		AdapterModelInfo{ID: "", ModelID: "fallback-id", ProviderID: "p"},
		AdapterModelInfo{ID: "no-provider", ProviderID: ""},
	)
	for i := 0; i < MaxOpenCodeModels+4; i++ {
		models = append(models, AdapterModelInfo{
			ID: fmt.Sprintf("m-%03d", i), ProviderID: "prov", Enabled: true,
		})
	}
	gotModels := CopyAdapterModels(models)

	if len(gotModels) > MaxOpenCodeModels || len(gotModels) < 2 {
		t.Fatalf("models not bounded/filtered: len=%d", len(gotModels))
	}
	first := gotModels[0]
	if first.ID != "gpt-5" || first.ProviderID != "openai" || first.Name != "GPT" {
		t.Fatalf("model sanitize mismatch: %+v", first)
	}
	if len(first.Variants) != 3 || first.Variants[0] != "high" ||
		first.Variants[1] != "low" || len(first.Variants[2]) != 64 {
		t.Fatalf("variant sanitize/dedupe mismatch: %#v", first.Variants)
	}
	if gotModels[1].ID != "fallback-id" || gotModels[1].ModelID != "fallback-id" ||
		gotModels[1].ProviderID != "p" {
		t.Fatalf("model fallback id mismatch: %+v", gotModels[1])
	}
	for _, m := range gotModels {
		if m.ID == "" || m.ProviderID == "" || len(m.ID) > MaxOpenCodeCatalogID ||
			len(m.Name) > MaxOpenCodeCatalogName || len(m.Variants) > MaxOpenCodeVariants {
			t.Fatalf("model not sanitized/bounded: %+v", m)
		}
	}
}

func TestExternalModelRefParsing(t *testing.T) {
	t.Parallel()
	ref, ok := ExternalModelRefFromData(map[string]any{
		"model": map[string]any{
			"id": "claude-sonnet-4", "providerID": "anthropic", "variant": "high",
		},
	})
	if ok == false || ref.ID != "claude-sonnet-4" || ref.ProviderID != "anthropic" ||
		ref.Variant != "high" {
		t.Fatalf("model ref map mismatch: %+v ok=%v", ref, ok)
	}
	ref, ok = ExternalModelRefFromData(map[string]any{
		"model": "plain-model", "providerID": "prov", "variant": "low",
	})
	if ok == false || ref.ID != "plain-model" || ref.ProviderID != "prov" ||
		ref.Variant != "low" {
		t.Fatalf("model ref string mismatch: %+v ok=%v", ref, ok)
	}
	ref, ok = ExternalModelRefFromData(map[string]any{
		"modelID": "alt", "provider_id": "p2", "model_id": "ignored-flat-id",
	})
	if ok == false || ref.ID != "alt" || ref.ProviderID != "p2" {
		t.Fatalf("model ref modelID mismatch: %+v ok=%v", ref, ok)
	}
	if _, ok = ExternalModelRefFromData(map[string]any{"other": "x"}); ok {
		t.Fatalf("empty model ref unexpectedly present")
	}
}

func TestFixtureAdapterCatalogSwitchAndEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_seed","title":"Seed","agent":"build"}}
{"type":"session.model.selected","data":{"sessionID":"ses_seed","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := newFixtureAdapterWithOptions(path, "fake-opencode", nil)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var emitted []OpenCodeEvent

	a.Start(func(ev OpenCodeEvent) {
		mu.Lock()
		emitted = append(emitted, ev)
		mu.Unlock()
	})

	agents, err := a.ListAgents()
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 4 || agents[0].ID != "build" || agents[1].ID != "planner" ||
		agents[2].ID != "explore" || agents[2].Hidden == false {
		t.Fatalf("fixture agents mismatch: %+v", agents)
	}
	providers, err := a.ListProviders()
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 2 || providers[0].ID != "openai" || providers[0].Name != "OpenAI" ||
		providers[1].ID != "anthropic" || providers[1].Name != "Anthropic" {
		t.Fatalf("fixture providers mismatch: %+v", providers)
	}
	providerModels, err := a.ListProviderModels("anthropic")
	if err != nil {
		t.Fatal(err)
	}
	if len(providerModels) != 1 || providerModels[0].ID != "claude-sonnet-4" ||
		providerModels[0].ProviderID != "anthropic" {
		t.Fatalf("fixture provider models mismatch: %+v", providerModels)
	}
	models, err := a.ListModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ID != "gpt-5" || models[0].ProviderID != "openai" ||
		models[1].ID != "claude-sonnet-4" || models[1].ProviderID != "anthropic" ||
		len(models[0].Variants) != 3 || len(models[1].Variants) != 2 {
		t.Fatalf("fixture models mismatch: %+v", models)
	}

	created, err := a.CreateSession("One", "build")
	if err != nil || created.SessionID == "" || created.Agent != "build" {
		t.Fatalf("fixture create failed: %+v err=%v", created, err)
	}
	sid := created.SessionID

	res, err := a.SwitchAgent(sid, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "session.agent" || res.Agent != "planner" || res.SessionID != sid {
		t.Fatalf("fixture switch agent result mismatch: %+v", res)
	}
	mu.Lock()
	ev := emitted[len(emitted)-1]
	mu.Unlock()
	if ev.Type != "session.agent.selected" || GetStr(ev.Data, "sessionID") != sid ||
		GetStr(ev.Data, "agent") != "planner" {
		t.Fatalf("fixture agent event mismatch: %+v", ev)
	}

	if _, err := a.SwitchAgent(sid, "missing"); errors.Is(err, ErrOpenCodeAgentNotFound) == false {
		t.Fatalf("unknown agent err = %v", err)
	}
	if _, err := a.SwitchAgent("ses_missing", "build"); errors.Is(err, ErrOpenCodeSessionNotFound) == false {
		t.Fatalf("unknown session agent err = %v", err)
	}

	res, err = a.SwitchModel(sid, AdapterModelRef{
		ID: "claude-sonnet-4", ProviderID: "anthropic", Variant: "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "session.model" || res.Model != "claude-sonnet-4" ||
		res.Provider != "anthropic" || res.Variant != "high" {
		t.Fatalf("fixture switch model result mismatch: %+v", res)
	}
	mu.Lock()
	ev = emitted[len(emitted)-1]
	mu.Unlock()
	modelMap, _ := MapGet(ev.Data, "model")
	if ev.Type != "session.model.selected" || GetStr(ev.Data, "sessionID") != sid ||
		GetStr(modelMap, "id") != "claude-sonnet-4" ||
		GetStr(modelMap, "providerID") != "anthropic" ||
		GetStr(modelMap, "variant") != "high" {
		t.Fatalf("fixture model event mismatch: %+v", ev)
	}

	res, err = a.SwitchModel(sid, AdapterModelRef{ID: "gpt-5", ProviderID: "openai"})
	if err != nil || res.Variant != "" || res.Provider != "openai" {
		t.Fatalf("fixture model without variant mismatch: %+v err=%v", res, err)
	}
	if _, err := a.SwitchModel(sid, AdapterModelRef{
		ID: "gpt-5", ProviderID: "openai", Variant: "bogus",
	}); errors.Is(err, ErrOpenCodeVariantUnsupported) == false {
		t.Fatalf("unsupported variant err = %v", err)
	}
	if _, err := a.SwitchModel(sid, AdapterModelRef{
		ID: "nope", ProviderID: "openai",
	}); errors.Is(err, ErrOpenCodeModelNotFound) == false {
		t.Fatalf("unknown model err = %v", err)
	}
	if _, err := a.SwitchModel("ses_missing", AdapterModelRef{
		ID: "gpt-5", ProviderID: "openai",
	}); errors.Is(err, ErrOpenCodeSessionNotFound) == false {
		t.Fatalf("unknown session model err = %v", err)
	}

	att, _, err := a.AttachSession("ses_seed")
	if err != nil {
		t.Fatal(err)
	}
	if att.Agent != "build" || att.Model != "claude-sonnet-4" ||
		att.Provider != "anthropic" || att.Variant != "high" {
		t.Fatalf("fixture attach metadata mismatch: %+v", att)
	}
	if a.CallCount() <= 0 {
		t.Fatalf("fixture call count not recorded")
	}
	if opAllowsRole("edit", "code-config") == false ||
		opAllowsRole("read-only", "code-config") {
		t.Fatalf("code-config role gating mismatch")
	}
}

func TestValidateCodeModelSelectionFixture(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"server.connected","data":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := newFixtureAdapterWithOptions(path, "fake-opencode", nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &contextService{}
	ref, code, msg := s.validateCodeModelSelection(a, "claude-sonnet-4", "anthropic", "high")
	if code != "" || ref.ID != "claude-sonnet-4" || ref.ProviderID != "anthropic" ||
		ref.Variant != "high" {
		t.Fatalf("valid selection mismatch: %+v code=%s msg=%s", ref, code, msg)
	}
	ref, code, _ = s.validateCodeModelSelection(a, "gpt-5", "", "")
	if code != "" || ref.ID != "gpt-5" || ref.ProviderID != "openai" || ref.Variant != "" {
		t.Fatalf("provider inference mismatch: %+v code=%s", ref, code)
	}
	if _, code, _ = s.validateCodeModelSelection(a, "", "", ""); code != "invalid_request" {
		t.Fatalf("empty model code = %s", code)
	}
	if _, code, _ = s.validateCodeModelSelection(a, "gpt-5", "anthropic", ""); code != "model_not_found" {
		t.Fatalf("provider mismatch code = %s", code)
	}
	if _, code, _ = s.validateCodeModelSelection(a, "gpt-5", "openai", "high"); code != "" {
		t.Fatalf("known variant rejected: %s", code)
	}
	if _, code, _ = s.validateCodeModelSelection(a, "gpt-5", "openai", "bogus"); code != "variant_unsupported" {
		t.Fatalf("bad variant code = %s", code)
	}
}
