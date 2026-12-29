# 222 — Do not show guessed 0% before Code usage is known

Status: implemented 2026-12-29 on branch `agent/trich-context-pct-unknown`
Priority: p1
Area: host Code under-bar token/context strip
Verified against: main `13b4598` (2026-12-29)
Touches: `host-wayland/{host_render.c,README.md,TEST-COVERAGE.md,tests/246-context-pct-unknown-tokens.sh}`.

## Problem

After Restart the Code strip showed `0%` purely because `context_limit` was
restored/known while `last_tokens` was still 0; after sending a message it showed
the real 73%. The initial `0%` was a guessed value, not reported usage.

## Change

- `host_code_tokens_text` now renders `T:<tokens> <pct>%` only when both
  `last_tokens > 0` and `context_limit > 0`; `T:<tokens>` while limit unknown;
  otherwise empty. Removed the `0%` placeholder branch.
- Added `246-context-pct-unknown-tokens.sh` with empty-usage and known-usage
  sessions asserting `text=""` vs `text="T:1600 1%"` and no `0%`.

## Verification

- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 246-context-pct-unknown-tokens.sh --only 203-code-tooltip-meta.sh` PASS
