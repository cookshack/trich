# 176 — VC equal/show opens patch buffer immediately, real scroll sync, no duplicate top-bar status

Status: implemented 2026-12-27 on branch `agent/trich-vc-equal-immediate`: VC requests now open/focus the persistent VC patch buffer immediately after forwarding the vc request (loading state visible; keys typed while git runs go to VC view and never edit the previous buffer); host VC scrolling now syncs the builtin pane's service scroll so Space/Backspace/Page keys and cursor/hunk moves actually redraw/persist like a real buffer; visible top echo bar no longer duplicates the VC buffer's own status header (log-safe `host_status` retained). Updated README, 138 immediate/loading/scroll/q test + local-remote push, 144/146 seq-lifecycle allowance for the immediate builtin open.
Priority: p1
Area: VC equal/show prompt timing + VC patch buffer scrolling/keys + top-bar status dedupe / tests+docs
Verified against: main `cd5c147` (2026-12-27)
Touches: `host-wayland/{host_vc.c,host_input.c,README.md,tests/138-vc.sh,tests/144-vc-equal.sh,tests/146-vc-log.sh}`; no logic-go service/PROTOCOL/palette changes.

## Goal

Owner feedback 2026-12-27:
- `vc equal` should bring up the patch buffer immediately; it stalled and only appeared later, after typed keys could go to the previous buffer.
- The VC show buffer, like all VC outputs, should behave like a real buffer with Space/Backspace scrolling and `q` etc.
- The VC show buffer duplicated its `N files, hunk n/m, lines...` status line in the echo area/top bar.

## Change

- `host_vc_start_impl`: when VC view is not active, after sending the async vc request (same connection order preserves source-focus target/dir resolution), clear pending and immediately `host_builtin_open_ui(...surface vc...)` + sync UI; fallback to pending if open fails. Result updates the already-focused loading VC buffer; no delayed pending-open on first key.
- `host_vc_scroll_to` + cursor/hunk/log-select scroll changes now call `host_builtin_scroll_sync_ui`, updating the service pane scroll so `draw_service_panes`' `host_special_sync_ui` no longer resets `scroll_top` to stale `first_line=0` each frame. This makes Space/Backspace/Page/cursor scrolling redraw and persist.
- `build_status_raw`: while a VC view is active, visible top bar returns empty instead of repeating the in-buffer VC status header; log-safe `host_status` still emits the VC summary for diagnostics/tests.
- `tests/138-vc.sh`: added slow-git immediate-open test (builtin open before vc_result, loading status, typed key absorbed, Space/Backspace scroll, q bury); 144/146 read-only seq checks allow the builtin open/focus lifecycle seq bump while vc request is in flight.

## Verification

- `make -C host-wayland all` PASS
- `tests/138-vc.sh` PASS (including new immediate-open/loading/keys test and push test)
- `tests/144-vc-equal.sh`, `tests/146-vc-log.sh`, `tests/115-overlay-clicks.sh` PASS
- `build/host-unit-tests` PASS (3737 checks, 0 failures)
