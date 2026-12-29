# 217 — Assist Code lane separators (one list; rule before Pending)

Status: implemented 2026-12-29 on branch `agent/trich-assist-lane-separators`
Priority: p1
Area: host Assist sidebar Code lane group geometry
Verified against: main `493ef28` (2026-12-29)
Touches: `host-wayland/{host_internal.h,host_assist.c,README.md,tests/243-code-subagents-filter.sh}`.

## Problem

Owner feedback: remove the faint separator lines between Main, Subagents, and
Subsessions (they are one lane list) and add a line before Pending.

## Change

- `HostAssistRowGeom` adds `top_border_y`/`top_border_h`; geometry hash, band
  hash, log and draw include it.
- Body-group 1px fill `border_bottom` is suppressed for keyed Code lane
  sections `main`, `subagents`, `subsessions` while keeping their bottom
  padding/heading fills; no faint rules appear between them.
- The `Pending` section heading gets a 1px fill separator rule in the gap
  above it (works even when Subsessions has no rows).
- `243-code-subagents-filter.sh` adds a Pending permission fixture and asserts
  lane body rows have `border_y=-1` and a `top_border_y` rule exists before
  Pending.

## Verification

- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 243-code-subagents-filter.sh --only 176-assist-spacing-headers.sh --only 120-assist-extras.sh` PASS
