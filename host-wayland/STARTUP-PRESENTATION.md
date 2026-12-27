# Initial window presentation (todo 171)

## Bug

On GNOME/Wayland the first window could occasionally look hung/blank until
switching GNOME workspaces away and back. Startup originally waited only for
`xdg_toplevel.configure` (`configured`), not the matching acked
`xdg_surface.configure` serial, so an early first buffer commit could race the
acknowledgement. Post-map configures (including same-size GNOME workspace
re-exposes) did not schedule a redraw/damage, and the first frame had no
deterministic post-map re-present guarantee: if the compositor deferred or
ignored the initial commit, nothing repainted the surface until an external
expose.

## Fix / presentation contract

- `wait_configure` requires both `configured` and `configured_acked`, and
  flushes the queued `xdg_surface_ack_configure` before buffer allocation/first
  present. First present refuses to commit before an acked configure.
- Initial `--maximized`/`--fullscreen` requests are sent before the first
  surface commit so the compositor includes the requested state in the initial
  configure/map instead of getting a post-map state transition.
- The first present sets `mapped=1` immediately after the first commit/flush
  (before the diagnostic roundtrip), so configures delivered during the
  roundtrip are handled as post-map state/resize events.
- Every mapped `xdg_toplevel.configure` sets `redraw_needed` and
  `present_force_damage` (without reallocating same-size buffers), so a
  same-size re-expose still re-damages/re-commits a full frame.
- After the first mapped commit, one post-map full-damage re-present is
  scheduled from the event loop (`info first_expose trigger=post_map`)
  immediately, including when `--maximized`/`--fullscreen` was requested. It
  must not wait for a post-flags state configure: GNOME can defer that
  configure until an external expose/workspace switch, which left the window
  hidden. A later state/size configure still schedules its own full-damage
  redraw/resize.
- Existing first-frame `info surface=`, stage timing marks (`present_submit`,
  `first_present`, `ppm_dump`, `ready`), flags, frame pacing, async scroll,
  scenario/headless/`--exit-after-ready` behavior are preserved. Added logs are
  bounded numeric/state only:
  - `info configure_ack acked=1 mapped=0|1`
  - `info present_commit first=1 mapped=1 buffer=WxH damage_full=0|1 frame_pending=N flush=ok`
  - `info present_roundtrip first=1 mapped=1 roundtrip=ok`
  - `info frame_callback first=1 mapped=0|1`
  - `info first_expose trigger=post_map mapped=1 frame_pending=N`
  - existing `info redraw ... full=N bands=N force=0|1` (additive `force`).

## Real GNOME Wayland verification checklist

The container has no GNOME session; run this on the owner host after building
`host-wayland/trich-host` (or via `bin/trich`).

1. Launch from a GNOME terminal/launcher normally and with restored maximized
   window state; repeat at least 10 fresh launches. Do not switch workspaces
   or move/minimize the window for 3 seconds: the painted UI must appear on its
   own every time.
2. Capture startup stdout/stderr (`bin/trich` host log) and confirm this order:
   - `info toplevel_configure ...` before `info configure_ack acked=1 mapped=0`
   - `info configure_ack ...` before `info window=wayland ... configure_serial_acked=1`
   - `info surface=...` before `info present_commit first=1 mapped=1 ... damage_full=1 ... flush=ok`
   - `info present_commit first=1 ...` before `info present_roundtrip first=1 mapped=1 ...`
   - `info first_expose trigger=post_map ...` then an `info redraw ...
     force=1` frame (also for maximized/fullscreen; a later maximize configure
     may instead/also follow with its own `info redraw ... force=1` frame).
   - stderr stage order includes `present_submit`, `first_present`, `ready`.
3. With the window open, switch GNOME workspaces away and back. Each re-expose
   should log `info toplevel_configure ...` followed by an
   `info redraw ... force=1` frame; the window must never be blank/stuck and
   there must be no `info warning=frame_wait_timeout`.
4. Verify logs contain only bounded numeric/state fields and no token, secret,
   or typed text; `--exit-after-ready --ppm` output should be non-blank
   (`check_ppm_ink` / PPM inspection).
5. Record any GNOME version/compositor stalls if a launch still lags; attach
   only the bounded log excerpt above (not environment/token files).

## Deterministic regression coverage

- `tests/200-initial-window-presentation.sh`: exit-after-ready PPM/log order,
  5 live event-loop launches asserting `first_expose` + `force=1` redraw +
  frame callback + no timeout, and one live `--maximized` launch asserting an
  immediate `force=1` redraw not gated on a state configure; bounded
  logs/no token leak.
- `tests/host_unit_tests.c` (`test_startup_presentation_state`): configure
  configured-vs-acked gating, same-size post-map redraw/force-damage scheduling
  without resize, size/state configure updates, and first-expose readiness gates.
