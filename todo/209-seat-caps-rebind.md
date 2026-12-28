# 209 — Host input dies after wl_seat capability transitions

Status: implemented 2026-12-28 on branch `agent/trich-seat-caps-fix`
Priority: p0
Area: host Wayland seat/input lifecycle
Verified against: main `9974f06` (2026-12-28)
Touches: `host-wayland/{host_internal.h,host_platform.c,tests/host_unit_tests.c,README.md,TEST-COVERAGE.md}`.

## Problem

A running host showed `seat_capabilities` cycling to `pointer=0 keyboard=0
touch=0` and back to `pointer=1 keyboard=1 touch=1` shortly after startup while
the host kept processing service events and rendering. After the cycle,
`host.log` recorded no further `pointer enter/motion`, `keyboard_enter`, or
`key` events — typing/clicking an open editable buffer did nothing. Root cause:
`seat_capabilities` only stored `h->seat_caps`; it never released removed
`wl_pointer`/`wl_keyboard`/`wl_touch` objects or called `bind_seat_inputs`
for newly advertised capabilities, leaving dead proxies after the compositor
seat transition.

## Change

- Added `host_seat_caps_transition` (pure capability delta helper) and
  `host_seat_capabilities_apply`: updates/log `seat_capabilities`, releases
  removed pointer/keyboard/touch objects (release for seat v3+, destroy for
  older), clears pointer/cursor/keyboard focus state for removed devices, and
  re-binds available devices via `bind_seat_inputs` once inputs are active.
- `bind_seat_inputs` records `seat_inputs_bound`; capability events before the
  lazy post-first-paint bind only update `seat_caps`, preserving startup
  latency behavior.
- Additive `info seat_inputs pointer=... keyboard=... touch=...` log after a
  live capability transition.
- `tests/host_unit_tests.c` `test_seat_caps_transition` covers remove/add/keep
  transitions. Headless Weston in the container advertises no `wl_seat`, so
  real compositor seat-transition delivery remains real-display verification.

## Verification

- `make -C host-wayland -j2` PASS
- `host_unit_tests` PASS (3932 checks, 0 failures)
- Focused host tests affected by input/platform paths PASS: 062, 115, 187,
  223, 226, 227 (existing suite; no new E2E fixture possible without a seat)
