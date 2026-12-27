# 177 — Startup/restart hidden until GNOME workspace switch (maximized post-map redraw deadlock)

Status: implemented 2026-12-27 on branch `agent/trich-startup-maximized-expose`: removed the maximize/fullscreen state-configure gate from `host_first_expose_ready`; post-map full-damage redraw now happens immediately after first present even when `--maximized`/`--fullscreen` is requested, while any later state/size configure still schedules its own full-damage redraw/resize. Updated startup docs, host_unit startup test and test 200 maximized case.
Priority: p1
Area: Wayland host startup presentation / maximized post-map redraw / tests+docs
Verified against: main `e341ec8` (2026-12-27)
Touches: `host-wayland/{host_platform.c,STARTUP-PRESENTATION.md,tests/host_unit_tests.c,tests/200-initial-window-presentation.sh}`; no launcher/service logic changes.

## Goal

Owner feedback 2026-12-27: starting/restarting trich seems to take ages; the window is actually hidden and only appears after switching GNOME workspaces away and back.

## Root cause (owner host.log 2026-12-27T08:48:53Z)

Saved window state is `maximized:true` so launcher starts host with `--maximized`. Startup reached `stage ready ms=216.139` in 216ms, first present committed at 1920x1055, then `window_state ... requested_maximized=1`, but GNOME sent no `toplevel_configure ... maximized=1` until the owner switched workspaces minutes later. `host_first_expose_ready` required `window_state_configured` for requested maximized/fullscreen, so `first_expose` was never scheduled and no post-map full-damage redraw ran until the external workspace-switch configure arrived — the window stayed hidden.

## Change

- `host_first_expose_ready`: drop the `(maximized||fullscreen) && !window_state_configured` gate; keep mapped/buffers/pending_resize/frame pacing gates. Post-map redraw presents at the current configured size immediately; later maximize/fullscreen configure still triggers the existing full-damage redraw/resize.
- Updated `STARTUP-PRESENTATION.md`, host_unit startup assertions, and `tests/200-initial-window-presentation.sh` maximized live case to require immediate forced redraw after first present without waiting for state configure.

## Verification

- `make -C host-wayland all` PASS
- `tests/200-initial-window-presentation.sh` PASS
- `build/host-unit-tests` PASS
- focused startup/window tests 098/083 and canonical rebuild check
