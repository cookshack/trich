# M7-T1 — Host touchpad/pointer scroll crash + high-resolution axis handling

Status: done
Owner: agent

## Goal

Owner real-display testing found scrolling with the touchpad kills the native
Wayland host. Fix pointer-axis handling so touchpad/high-resolution/horizontal
scroll events are safe and never crash the host or service.

## File ownership

Edit only `host-wayland/wayland-host.c` and
`host-wayland/test-headless.sh`; append Evidence to this card only.
Do not edit logic-go/README/LEDGER/STATUS/PROTOCOL/other files; lead integrates.

## Requirements

- Populate the full `wl_pointer_listener` for the bound pointer version
  (`axis_source`, `axis_stop`, `axis_discrete`, `axis_value120` where available)
  so no missing/NULL callback can be invoked on touchpad events; handle
  `VL_POINTER_AXIS_VERTICAL_SCROLL`/horizontal axes safely with clamped step
  accumulation for touchpad/smooth scroll (avoid runaway or ignored scroll).
- Make `host_scroll_by` null-safe for missing service view/active pane/core and
  prevent request storms from rapid axis events (coalesce/serialize safely).
- Add deterministic regression coverage feasible under headless Weston (e.g.
  shared axis-handling helper/test hook or script-driven axis path) proving
  touchpad/high-res axis values do not crash, vertical scroll moves active pane
  view, horizontal axis is safe/ignored, and service/host remain healthy with
  token non-leak; existing host checks PASS.

## Evidence (M7-T1)

Branch `agent/trich-m7-host`, implementation commit (M7-T1).

- `wayland-host.c`: `wl_pointer_listener` now populates `axis_source`, `axis_stop`, `axis_discrete`, and `axis_value120` alongside the existing enter/leave/motion/button/axis/frame callbacks (seat bound <= v5; value120 included for forward compatibility). All callbacks share handler helpers that log `pointer axis_source`, `pointer axis_discrete`, `pointer axis_value120`, `pointer axis_stop`, and axis events.
- Axis handling: vertical/high-resolution touchpad events accumulate fractional `wl_fixed` scroll units with a 15-unit line step, use `axis_discrete` steps for wheel detents, consume `axis_value120` fractions (120 = one logical detent), and clamp per-event steps to +/-10. Horizontal axis events are consumed/clamped safely and never move vertical scroll. Pending vertical steps coalesce in `Host.axis_pending_dy`, clamp to +/-40 lines per flush, and are flushed from the event loop/redraw path (`host_scroll_flush`) so rapid touchpad frames do not issue a synchronous service request per event.
- `host_scroll_by` is null-safe for missing `Host`, service view, active pane/pane id, and core; service `view-scroll` still sends the same semantic request with pane/dy and is serialized through the existing service sync path.
- Additive `info service_pane seq=... pane=... first_line=... scroll_x=... scroll_y=... cols=... rows=... active=...` log for pane scroll evidence; existing logs untouched. Script test hooks (additive service-mode commands): `axis <vertical|horizontal> <value>`, `axis-batch <axis> <value> <count>`, `axis-source <wheel|finger|continuous|wheel_tilt>`, `axis-stop <axis>`, `axis-discrete <axis> <n>`, `axis-value120 <axis> <n>` drive the same handler helpers as the Wayland pointer callbacks.
- `test-headless.sh` M7-T1 section: fixture service + 80-line file; fractional finger events (5 x 3 units -> dy=1), batch accumulation (20 x 3 -> dy=4), horizontal single/batch ignored, discrete (dy=2), value120 accumulation (two 60-value120 pairs -> dy=1), high-res huge batch clamped to dy=40, zero/stop/source wheel events safe, exact per-step `view-scroll` request assertions, `service_pane first_line=50`, PPM ink and frame-shift comparison, service/token non-leak and clean quit.
- Verification: `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check` -> `test: PASS M7-T1 ...` and `test: ALL PASS`.
- Limitations: headless Weston has no real touchpad/seat; real libinput touchpad event delivery over a live seat remains an interactive owner check, while callback registration, shared handlers, coalescing, and service rendering are covered deterministically.
