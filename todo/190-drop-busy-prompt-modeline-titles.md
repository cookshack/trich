# 190 — Drop busy-agent exit prompt; buffer titles live in modeline

Status: implemented 2026-12-27 on branch `agent/trich-quit-title-consistency`
Priority: p1
Area: host quit guard / modeline + top echo bar title consistency
Verified against: main `ea45dbe` (2026-12-27)
Touches: `host-wayland/{host_prompts.c,host_input.c,host_render.c,host_commands.c,host_internal.h,README.md,tests/080-m8-feedback-close.sh,tests/102-clean-ui.sh,tests/119-safe-quit.sh,tests/156-code-enter-prompt.sh,tests/174-cancelled-quit-close-buffer.sh,tests/194-global-keys-everywhere.sh,tests/host_unit_tests.c}`, `todo/023-safe-quit-unsaved-busy.md`.

## Changes

- Removed the `quit-busy` busy-agent confirmation from the host
  quit/restart/close guard (`host_quit_request_event` goes straight to the
  dirty-buffer `quit-unsaved` check). Rationale: in service mode plain
  quit/close detaches the host while the Go service and opencode containers
  keep running, and restart auto-saves a restore file, replaces the service,
  and resumes/reattaches running containers. Direct service quit is unchanged.
  Dirty-buffer prompt/list/save/discard behavior is preserved.
- Title consistency: persistent built-in surfaces (Buffers, Options, About,
  Messages, Man, VC, Describe Buffer, Describe Cmd, Samples) now map to
  dedicated modeline mode metadata/badges instead of generic `View`/text, and
  titles equal to the mode name keep the full label in the modeline.
- Execute/Describe-command overlays own the focused pane modeline
  (`surface=execute`, `mode_key=execute|describe-command`, label
  `Execute`/`Describe Command`) and suppress underlying dir/busy/Code
  controls instead of putting the overlay title/needle in the top echo bar.
- Visible top echo/status bar now omits idle built-in buffer titles and the
  Execute overlay status; it remains for messages, prompts/filter input,
  echo/yell/shrug, errors and pending keys. Log-safe `host_status` diagnostics
  retain prior title strings for existing telemetry/tests (same convention as
  panel prompts and VC).

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` PASS (3795 checks, 0 failures)
- `tests/080-m8-feedback-close.sh`, `095-buffers-modehelp.sh`,
  `102-clean-ui.sh`, `116-assist-sidebar.sh`, `119-safe-quit.sh`,
  `130-pending-status.sh`, `156-code-enter-prompt.sh`,
  `174-cancelled-quit-close-buffer.sh`, `178-describe-key-ascii.sh`,
  `194-global-keys-everywhere.sh` PASS
