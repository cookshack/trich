# 221 — Harvest Code context limits beyond the 256-row picker cap

Status: implemented 2026-12-29 on branch `agent/trich-model-limits-uncapped`
Priority: p1
Area: logic-go HTTP model catalog context-limit harvesting
Verified against: main `8164c58` (2026-12-29)
Touches: `logic-go/internal/opencodehttp/{opencode_http.go,opencode_http_test.go}`, `logic-go/internal/ocmodel/model.go`, `logic-go/README.md`.

## Problem

Even with cold-catalog retries, live `ollama/deepseek-v4.1-flash:1214` had no
context %. Real opencode `/api/model` returns 522 models with ollama starting at
index 492; the HTTP adapter capped `ListModels()` at 256 rows and reused that
capped list for context limits, so the active model never entered the limit map.
The catalog does include `limit.context=1048576`.

## Change

- Split model parsing into `listModels(limit)`; public `ListModels()` keeps the
  256-row picker/config cap, while `loadModelLimitsWithRetry` calls
  `listModels(0)` for the full response-body-bounded catalog.
- Add `ocmodel.CopyAdapterModelsLimit` (default `CopyAdapterModels` still caps at
  256; limit 0 sanitizes all rows) and remove the 256-row cap from
  `adapter.model_limits` event rows.
- Added `TestHTTPAdapterModelLimitsBeyondPickerCap`: 300 models with limits plus
  target ollama model beyond the picker cap; picker still returns 256, limits
  event includes >256 rows and the target `context_limit=1048576`.

## Verification

- `go test ./internal/opencodehttp .` targeted model-limit tests PASS
- `make -C host-wayland -j2` PASS
