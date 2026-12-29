# 223 — Replay history step tokens for restored Code context %

Status: implemented 2026-12-29 on branch `agent/trich-history-tokens`
Priority: p1
Area: logic-go HTTP adapter history replay token usage
Verified against: main `ac7ed64` (2026-12-29)
Touches: `logic-go/internal/opencodehttp/{opencode_http.go,opencode_http_test.go}`, `logic-go/README.md`.

## Problem

Existing Code sessions restored after Restart had no `last_tokens` until the
user sent a new message, so the under-bar strip had no context % initially.
Opencode message history already carries each assistant message's `tokens`
map; Bred replays that into `lastTokens`. Our history translation ignored it.

## Change

- `collectHistoryEvents` now emits `session.step.ended` after an assistant
  message's content/tool events when history carries `tokens` (top-level or
  inside `info`), preserving the same token sum/limit path as live events.
- Existing restored views therefore show `T:<tokens> <pct>%` immediately once
  model limits are loaded, before any new prompt.
- Extended `TestHTTPAdapterAttachMetadataAndHistory` with assistant tokens and
  asserted the replayed `session.step.ended` event.

## Verification

- `go test ./internal/opencodehttp .` PASS
- `make -C host-wayland -j2` PASS
