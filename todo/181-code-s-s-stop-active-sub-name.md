# 181 — Code `s s` question-skip/stop confirm + active sub name emphasis

Status: implemented 2026-12-27 on branch `agent/trich-code-s-s-emph` in worktree `trich`: added focused Code `s`/`skip question or stop` (`host_code_stop_or_arm`), skipping a pending Code question via the existing `code-question` cancel path, otherwise arming a 5s double-press confirmation on the focused session/lane and sending `code-interrupt` for that exact session on the second press. Updated Assist active Code lane rows to emphasise only the leading `@agent`/`Main` name in `text_emph` and keep the description in `text_primary` like Bred `.assist-subagent-current`, with no `"> "` prefix. Added `tests/208-code-s-s-stop.sh`, extended `tests/207-code-main-tab.sh`, and updated README/TEST-COVERAGE.
Priority: p1
Area: host Code keymap/stop confirmation / Assist active-lane row styling / tests+docs
Verified against: main `379c6eb` (2026-12-27)
Touches: `host-wayland/{host_commands.c,host_assist.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/207-code-main-tab.sh,tests/208-code-s-s-stop.sh}`.

## Goal

Owner feedback: missing `s s` in Code buffers (Bred `skip question or stop`), and the active sub/lane name should use `text_emph` like Bred's active Assist row.

## Change

- `host_commands.c`: `host_code_key` handles `s`; pending question cancels via shared `host_code_question_cancel` (Escape/C-g reuse it). New `host_code_stop_or_arm` remembers the focused session for 5s (`code_stop_pending_session`/`code_stop_pending_until_ms`), yells `Again to stop agent` on the first press, logs `host_code_stop action=arm|timeout|stop|skip_question`, sends `code-interrupt` for the armed session on the second press and yells `Stopped agent`. Registry exposes `skip question or stop` on `s` (`HOST_SURF_CODE`).
- `host_assist.c`/`host_internal.h`: Code lane rows record `name_len` (`Main` or `@agent`); active rows draw the name in `text_emph` and the rest in `text_primary` instead of coloring the whole row, retaining `ln->current` geometry/action metadata. No `"> "` prefix.
- `tests/207-code-main-tab.sh`: PPM checks verify active lane name emphasis and description text colour (plus no prefix).
- `tests/208-code-s-s-stop.sh`: fixture with pending question, busy main, running lane and command-path session; asserts skip request/no interrupt, arm yell/log, second-press interrupt per exact session, command path, and arm/stop PPM change.

## Verification

- `make -C host-wayland all` PASS
- `tests/207-code-main-tab.sh`, `tests/208-code-s-s-stop.sh` PASS
- Focused regressions: `tests/120-assist-extras.sh`, `tests/061-m6-code.sh`, `tests/156-code-enter-prompt.sh`, `tests/116-assist-sidebar.sh`, `tests/081-m8-command-filter.sh`, `tests/050-m5.sh`, `host-unit-tests` PASS
