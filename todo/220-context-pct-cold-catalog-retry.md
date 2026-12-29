# 220 — Retry cold HTTP model catalog for Code context %

Status: implemented 2026-12-29 on branch `agent/trich-context-pct-retry`
Priority: p1
Area: logic-go HTTP adapter cold model catalog retry
Verified against: main `69d4e73` (2026-12-29)
Touches: `logic-go/internal/opencodehttp/{opencode_http.go,opencode_http_test.go}`, `logic-go/README.md`.

## Problem

After restart, the bottom-right strip still showed only `T:<tokens>` on live
containers. The rebuilt service already fetched `/model` at adapter start, but
a freshly spawned opencode server can return an empty catalog until plugins and
provider models activate. Treating that empty result as final meant the context
limit never arrived. Bred explicitly retries a cold catalog on later model/step
updates.

## Change

- HTTP adapter tracks model-limit load state (`modelLimitsDone`/`Busy` guarded by
  mutex); `maybeLoadModelLimits` starts a background retry loop with bounded
  backoff (150ms doubling to 2s, up to 6 attempts) until models arrive.
- Empty/failed answers leave `done=false`; relevant live events
  (`session.created/updated/model.selected/step.ended/execution.started/status/idle`)
  trigger another lookup when idle.
- Successful catalog rows emit `adapter.model_limits` as before, updating
  existing views and the host `T:<tokens> <pct>%` strip.
- Added `TestHTTPAdapterRetriesColdModelCatalog` (first `/model` returns empty,
  retry returns `limit.context=240`).

## Verification

- `go test ./internal/opencodehttp .` PASS
- `make -C host-wayland -j2` PASS
