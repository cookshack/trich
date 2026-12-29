# 214 — Code Assist active subagents filter (`≡`/`▽`)

Status: implemented 2026-12-29 on branch `agent/trich-code-subagents-filter`
Priority: p1
Area: host Assist sidebar Code lanes
Verified against: main `63b21e5` (2026-12-29)
Touches: `host-wayland/{host_internal.h,host_assist.c,host_commands.c,README.md,TEST-COVERAGE.md,tests/243-code-subagents-filter.sh}`.

## Problem

Owner feedback: missing Bred's active sub filter in the Assist sidebar for Code.
Bred's `ext/code/ui.mjs` / `ext/code/code.mjs` draw a trailing `≡`/`▽` control
on the Code Assist Main row wired to `code subagents filter`, per Code buffer,
filtering Subagents and Subsessions to running lanes.

## Change

- Host-only bounded per-root-Code-session filter state (fallback active view),
  included in the Assist content signature; no service/protocol/restore state.
- Main row carries a right-aligned clickable content cell: dim `≡` when showing
  all lanes, emphasized `▽` when showing active only. Active predicate matches
  Bred: `status=="running"` and `prompt_active`; both Subagents and Subsessions
  filter, Main/headings stay visible, and other Code buffers are unaffected.
- Pointer hit-testing checks content cells before the Main row session action;
  activation validates the built root key, toggles, logs host-only
  `kind=code-subagents-filter result=on|off no_mutation=1`, and redraws. Content
  cells draw with their own palette style and are included in band hashing.
- Registered host command `code subagents filter` (no default key binding) using
  the same toggle path. Assist footer cell logging reports content cells with
  correct visibility/geometry.

## Verification

- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 243-code-subagents-filter.sh` PASS
- Existing Assist tests 116, 120, 176 and Code main-tab 207 PASS
