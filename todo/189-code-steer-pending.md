# 189 — Pending steer matches Bred user message + hourglass date line

Status: implemented 2026-12-27 on branch `agent/trich-steer-pending`:
owner reported sending a steer showed a literal `Queued:` message and asked
for Bred behavior, where a pending steer is a normal user message with a
clock/hourglass icon on its date line.
Priority: p1
Area: Code steer/queued prompt rendering (Go service rows + host meta render)
Verified against: main `9586b86` (2026-12-27)
Touches: `logic-go/{opencode.go,view_ops.go,views.go,viewcache.go,code_steer_pending_test.go}`, `host-wayland/{service-client.c,service-client.h,host_internal.h,host_render.c,README.md,TEST-COVERAGE.md,tests/212-code-steer-pending.sh}`.

## Change

- Service `Prompt.Queued` items now carry queue timestamp and render in the
  tail as a normal right-aligned `user` multiline block + `user-meta` row with
  additive row `pending:true` (wrapping follows user message width); removed
  the `Queued: ` prefix/`queued-prompt` kind.
- Delivered inbox items become the real user part while preserving the
  originally queued timestamp, so delivery only removes the hourglass.
- Host parses `pending` on `ServiceRow` and prefixes the user-meta line with
  Bred hourglass `⏳` before `⚡<agent>  <date>`; date-span hover and right
  alignment remain intact.
- Added Go unit `TestQueuedSteerRendersAsPendingUserMessage` and host E2E
  `212-code-steer-pending.sh` (row kinds/text, no legacy prefix, PPM hourglass
  ink/accent probe).

## Verification

- `go test . ./cmd/... ./internal/...` PASS (43.99s)
- focused Go test PASS
- host tests 061/062/112/156/203/205/212 PASS
- refreshed test-tier manifest for live 211/212 and selftest/coverage PASS
