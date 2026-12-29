package logic

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodeStepTokensAndContextLimit(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Tokens","agent":"build"}}
{"type":"session.model.selected","data":{"sessionID":"ses_main","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}
{"type":"session.step.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","tokens":{"input":1000,"output":200,"reasoning":50,"cache":{"read":300,"write":50}}}}
{"type":"session.step.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","tokens":{"input":0,"output":0}}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-code-tokens", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	rec := svc.vm.findExternal(svc.primaryAdapterID(), "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing main external view")
	}
	ext := rec.External
	if ext.LastTokens != 1600 {
		t.Fatalf("last_tokens = %d, want 1600 (zero-token step must not clear)", ext.LastTokens)
	}
	if ext.ContextLimit != 200000 {
		t.Fatalf("context_limit = %d, want 200000 from fixture catalog", ext.ContextLimit)
	}
	// A newer positive step replaces the previous context size.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.step.ended",
		Data: map[string]any{
			"sessionID": "ses_main",
			"tokens": map[string]any{
				"input": float64(1200), "output": float64(300),
			},
		},
	})
	if ext.LastTokens != 1500 {
		t.Fatalf("updated last_tokens = %d, want 1500", ext.LastTokens)
	}
	// Switching to another fixture model refreshes its catalog context limit.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.model.selected",
		Data: map[string]any{
			"sessionID": "ses_main",
			"model": map[string]any{
				"id": "gpt-5", "providerID": "openai",
			},
		},
	})
	if ext.ContextLimit != 128000 {
		t.Fatalf("gpt-5 context_limit = %d, want 128000", ext.ContextLimit)
	}
	// A model missing from the catalog must not keep the previous model's limit.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.model.selected",
		Data: map[string]any{
			"sessionID": "ses_main",
			"model": map[string]any{
				"id": "unknown-model", "providerID": "custom",
			},
		},
	})
	if ext.ContextLimit != 0 {
		t.Fatalf("unknown-model context_limit = %d, want 0 (stale limit cleared)",
			ext.ContextLimit)
	}
	// Switching back restores the remembered catalog limit.
	svc.applyOpenCodeEventQuiet(OpenCodeEvent{
		Type: "session.model.selected",
		Data: map[string]any{
			"sessionID": "ses_main",
			"model": map[string]any{
				"id": "claude-sonnet-4", "providerID": "anthropic",
			},
		},
	})
	if ext.ContextLimit != 200000 {
		t.Fatalf("restored context_limit = %d, want 200000", ext.ContextLimit)
	}
}

func TestAdapterModelLimitsEventUpdatesExistingViews(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture.events.jsonl")
	seed := `{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Limits","agent":"build"}}
{"type":"session.model.selected","data":{"sessionID":"ses_main","model":{"id":"claude-sonnet-4","providerID":"anthropic"}}}
{"type":"session.step.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","tokens":{"input":1000,"output":600}}}
`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-adapter-limits", "edit", 8)
	if err := svc.configureAdapter(OpenCodeAdapterOptions{FixturePath: path, workRoot: work}); err != nil {
		t.Fatalf("configureAdapter failed: %v", err)
	}
	svc.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("hello failed: %v", r)
	}
	adapterID := svc.primaryAdapterID()
	rec := svc.vm.findExternal(adapterID, "ses_main")
	if rec == nil || rec.External == nil {
		t.Fatal("missing main external view")
	}
	entry := svc.adapterEntryForID(adapterID)
	if entry == nil {
		t.Fatal("missing adapter entry")
	}
	// Simulate a live adapter whose model catalog has not been listed yet.
	entry.modelContextLimits = map[string]int64{}
	rec.External.ContextLimit = 0
	if rec.External.LastTokens != 1600 {
		t.Fatalf("last_tokens = %d, want 1600", rec.External.LastTokens)
	}
	changed := svc.applyOpenCodeEvent(OpenCodeEvent{
		Type: "adapter.model_limits",
		Data: map[string]any{
			"models": []any{
				map[string]any{
					"id": "claude-sonnet-4", "model_id": "claude-sonnet-4",
					"provider_id": "anthropic", "context_limit": 200000,
				},
			},
		},
	}, false)
	if !changed {
		t.Fatal("adapter.model_limits did not update existing view")
	}
	if rec.External.ContextLimit != 200000 {
		t.Fatalf("context_limit = %d, want 200000", rec.External.ContextLimit)
	}
}
