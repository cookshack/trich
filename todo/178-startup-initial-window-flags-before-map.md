# 178 — Request initial maximize/fullscreen before first surface commit

Status: implemented 2026-12-27 on branch `agent/trich-startup-initial-flags`: create_window sends `xdg_toplevel_set_maximized`/`set_fullscreen` before the first empty surface commit (and `host_apply_window_flags` avoids repeating the request) so compositors include the requested state in the initial configure/map instead of seeing a normal mapped window followed by a post-map maximize transition. Updated startup docs and test 200 maximized ordering.
Priority: p1
Area: Wayland host startup / initial window state / tests+docs
Verified against: main `f1d23d5` (2026-12-27)
Touches: `host-wayland/{host_internal.h,host_platform.c,STARTUP-PRESENTATION.md,tests/200-initial-window-presentation.sh}`.

## Context

Owner still reported the maximized trich window hidden until a GNOME workspace switch even after post-map redraw fired (`first_expose`/`redraw force=1` logged). Host log (`out/session/host.log` 08:57 launch) showed initial `toplevel_configure maximized=0`, first present, then post-map `window_state requested_maximized=1` and repeated post-map configure/redraws. Requesting maximize before the first surface commit gives the compositor the requested state before mapping.

## Change

- `create_window`: issue initial maximize/fullscreen requests before `wl_surface_commit`; mark `initial_window_flags_sent`.
- `host_apply_window_flags`: only issue requests when not already sent before map; still logs/writes window state bridge as before.
- `tests/200-initial-window-presentation.sh`: maximized launch requires initial `toplevel_configure maximized=1` before first surface and post-map forced redraw.
- `STARTUP-PRESENTATION.md`: document pre-map flag request contract.

## Verification

- `make -C host-wayland all` PASS
- `tests/200-initial-window-presentation.sh` PASS
- `host-unit-tests` 3737/0 PASS
