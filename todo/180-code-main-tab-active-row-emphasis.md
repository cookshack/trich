# 180 — Code `m` main-tab lane switching + emphasis-only active Assist row

Status: implemented 2026-12-27 on branch `agent/trich-code-m-main-tab` in worktree `trich`: added focused Code `m`/`code main tab` (`host_code_main_tab`), returning from a subagent/subsession lane view to its root Main Code session and from Main focusing a child lane (running preference, then last opened, then last child; structured no-op with no focus mutation when no lane exists). Removed the Assist `"> "` prefix from current rows so active subagent/lane rows rely on `text_emph` emphasis alone. Added `tests/207-code-main-tab.sh` (focus/log/PPM and glyph-mask/colour assertion) and README/TEST-COVERAGE docs.
Priority: p1
Area: host Code keymap/focus / Assist active-row rendering / tests+docs
Verified against: main `2de300b` (2026-12-27)
Touches: `host-wayland/{host_commands.c,host_prompts.c,host_assist.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/207-code-main-tab.sh}`.

## Goal

Owner feedback: missing `m` in Code buffers (Bred `code main tab`), and active sub/lane Assist rows should not draw a `"> "` prefix because emphasis alone is enough.

## Change

- `host_commands.c`: `host_code_key` handles `m`, registry exposes `code main tab` on `m` (`HOST_SURF_CODE`). `host_code_main_tab` resolves the focused lane's root parent session or picks a child lane from `ServiceView.sessions` (prefer active/running, then last visited lane, then last child) and uses existing `host_session_select` focus path with structured `host_code_main_tab` logs; no-lane logs `no_lane`/`no_mutation=1` without sending a request.
- `host_prompts.c`: `host_send_session_focus` remembers the last focused subagent/subsession lane per parent in window-only bounded Host fields so `m` on Main can return to it.
- `host_assist.c`: current/action rows no longer get a `"> "` prefix; existing `ln->current` emphasis rendering remains.
- `tests/207-code-main-tab.sh`: fixture with running/done/adopted lanes, solo main, second main; asserts lane/Main focus, running/recent/fallback precedence, command path, no-lane no mutation, PPM change, and PPM glyph-mask equality plus distinct emphasis colour for active vs inactive lane rows.

## Verification

- `make -C host-wayland all` PASS
- `tests/207-code-main-tab.sh` PASS
- Focused regressions: `tests/120-assist-extras.sh`, `tests/061-m6-code.sh`, `tests/156-code-enter-prompt.sh`, `tests/116-assist-sidebar.sh`, `tests/081-m8-command-filter.sh`, `host-unit-tests` PASS
