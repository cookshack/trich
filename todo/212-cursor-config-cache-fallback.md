# 212 — Keep desktop cursor size when gsettings is slow/unavailable (cache fallback)

Status: implemented 2026-12-29 on branch `agent/trich-cursor-cache`
Priority: p0
Area: host desktop cursor config resolution / cache fallback + tests/docs
Verified against: main `7438b69` (2026-12-29)
Touches: `host-wayland/{host_platform.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/094-cursor.sh,tests/098-startup-latency.sh}`.

## Problem

Morning session host log showed `host_cursor_config ms=261.128
size_source=default theme_source=default gsettings_queries=2` and every
`host_cursor` apply used logical `size=24` instead of the desktop gsettings
size 64 (the other still-running host had resolved `size_source=gsettings`
yesterday). `gsettings` timed out under the 250 ms deadline (or had no usable
session-bus env), so the host fell back to the 24 px default and the pointer
looked small again.

## Change

- Raised the lazy gsettings cursor deadline from 250 ms to 1000 ms (parallel
  size+theme queries still share one deadline; never on first-frame path).
- Child gsettings invocations fill a missing/empty `DBUS_SESSION_BUS_ADDRESS`
  from `$XDG_RUNTIME_DIR/bus` or `/run/user/<uid>/bus` when the socket exists.
- Persist the last successful gsettings cursor size/theme to
  `$XDG_CACHE_HOME/trich/cursor-config` or
  `$HOME/.cache/trich/cursor-config` (0600, sanitized/validated, raw values
  never logged). When gsettings fails/times out, cached values supply missing
  size/theme with `size_source=cache` / `theme_source=cache`, avoiding a
  silent shrink to 24 px.
- Tests: `094-cursor.sh` verifies gsettings success writes cache, slow
  gsettings falls back to cached size/theme, fresh-home slow gsettings still
  falls back to default 24 bounded; `098-startup-latency.sh` updates the
  deadline wording (parallel 200 ms query still passes). Docs updated.

## Verification

- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 094-cursor.sh` PASS
- `host-wayland/tests/run.sh --only 098-startup-latency.sh` PASS
