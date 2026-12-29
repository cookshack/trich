# 219 — Code under-bar context % with live HTTP model catalog

Status: implemented 2026-12-29 on branch `agent/trich-code-context-pct`
Priority: p1
Area: logic-go HTTP adapter model catalog/context limit propagation
Verified against: main `a4fea0d` (2026-12-29)
Touches: `logic-go/{opencode.go,internal/opencodehttp/opencode_http.go,code_tokens_test.go,internal/opencodehttp/opencode_http_test.go,README.md}`, `host-wayland/README.md`.

## Problem

Owner feedback: the bottom-right token count was missing the context percentage
next to it. Fixture adapters seeded model context limits, but live HTTP
adapters only remembered limits after `code-config list`/model picker called
`ListModels`, so Code views kept `context_limit:0` and host rendered only
`T:<tokens>`.

## Change

- HTTP adapter `Start`/`StartRestored` best-effort fetch `/model` in parallel
  and emit internal `adapter.model_limits` with bounded `id/model_id/
  provider_id/context_limit` rows (missing/503 catalog ignored).
- `logic-go` handles `adapter.model_limits`: remembers the catalog limits and
  reapplies `applyExternalContextLimit` to that adapter's existing external
  views, refreshing derived state and bumping/publishing when changed.
- Tests: HTTP adapter Start emits the limits event; service event updates an
  existing view's `ContextLimit` while preserving tokens (1600 -> `T:1600 1%`).

## Verification

- `go test . ./internal/... ./cmd/...` PASS
- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 203-code-tooltip-meta.sh` PASS
