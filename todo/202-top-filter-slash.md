# 202 — Focused Top filtering key (`/`)

Status: implemented 2026-12-28 on branch `agent/trich-top-filter`
Priority: p1
Area: Top/processes surface filtering
Verified against: main `ce56648` (2026-12-28)
Touches: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,README.md,TEST-COVERAGE.md,tests/131-top-processes.sh}`.

## Goal

Owner: add filtering to Top, with `/` as the key.

## Change

- Focused processes/top `/` now opens the existing `top-filter` prompt
  prefilled with the current service filter (same as the `top filter`
  command), instead of falling through to unbound-key shrug.
- Registered `/` as the processes-scoped `top filter` command key so command
  list, A-x and `describe-key` resolve `/` on Top to `top filter`.
- Added `tests/131-top-processes.sh` coverage: `/` opens top-filter and
  submits/clears a filter without leaking text, `describe-key key /` resolves
  `top filter`, and live rawkey evdev slash opens the prompt and Escape
  cancels.

## Verification

- `make -C host-wayland all` PASS
- `tests/131-top-processes.sh` PASS
