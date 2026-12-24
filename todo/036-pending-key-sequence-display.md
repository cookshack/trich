# 036 — Show pending key sequences in the top bar while typed

Status: done 2026-12-23 — merged `91848eec2` (top-bar bracketed pending prefix display `[C-x]`, centralized pending set/clear + pending_sequence show/clear logs + context snapshot clearing, prompt/overlay/echo precedence, README + tests/130 + 099 + test-keys coverage; lead validation: 099/130 + test-keys PASS x2, full host check 74/74 PASS 45.1s after rebase over owner icon-font commit; worker also full check PASS + focused x2)
Priority: p2
Area: host input / status bar feedback
Verified against: main `4b8eb60d3` (2026-12-23; 034/035/048/089/090/091/093/094/095/096/097 merged; active 059 logic-go WIP `ebbaa6a4b`)
Touches: `host-wayland/{host_input.c,host_input_queue.c,host_render.c,wayland-host.c,host_internal.h,README.md,tests/*.sh,test-keys.sh}`.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 036 owns `host_input.c`/`host_render.c`/`host_internal.h`/`wayland-host.c`/host tests/`test-keys.sh`/README; queued host cards touching those (038/039/040/047/066/068/076-078/087) wait/clear or explicit split; active 059 logic-go is disjoint. **Doc-only coordination:** README/test numbering with other host cards. Do not change service/context state or canonical contracts; preserve prompt/overlay/echo/yell/shrug precedence. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Note: main `9d5de94a4` (included in `4b8eb60d3`) landed fetched MIT mode-icon font rendering with procedural fallback in `host_render.c`/`host_internal.h`/`host_platform.c`/`host_special_views.c`/`host_cache.c`/`wayland-host.c`/Makefile/tests/README plus `bin/trich-fetch-icons`; rebase the 036 branch onto current main and preserve those changes before continuing.

## Owner feedback / current state

Owner feedback (2026-12-22): "would be nice to see the sequences as i type
them, before they resolve — eg i type c-x it should show in the top bar, then
when i type something like o that has a command it should clear".

Native host tracks pending key prefixes (`Host.pending_prefix` /
`pending_prefix_seq`/key sequence state in `host_input.c`/`wayland-host.c`),
and emits `key ... pending=...` logs, but visible top-bar status (`build_status`
in `host_input.c`) does not render the pending sequence: typing `C-x` shows
normal status/empty until the next key resolves (or a pending prefix is
cancelled/cleared), so there is no visible feedback while composing `C-x ...`,
`C-h ...`, `A-g ...`, `C-c ...`, etc.

## Requirements

- While a key sequence prefix is pending and unresolved, show the typed
  sequence in the top bar in a clean, readable Trich-like form (for example
  `C-x` after `C-x`, and any partial sequence such as `C-x C-f` only if still
  unresolved as appropriate; normalize display tokens consistently with the
  existing key token/log formatting). Preserve modifier/pending-prefix
  semantics (bare modifier presses never consume/show bogus prefixes; live
  repeat rules unchanged).
- When the next key resolves a complete command/binding, execute normally and
  clear the pending sequence display immediately on the resulting state/redraw
  (no stale prefix left over echo/yell/say/prompt/overlay/status). If the
  sequence is unbound, show the existing shrug/empty-key path instead of a
  stuck prefix. If the user cancels (`C-g`/Escape) or focus/prompt/overlay
  changes, clear the pending display.
- Top-bar precedence: do not overwrite active inline/nested prompt/confirm
  content, say/yell/echo/shrug/execute/overlay statuses in ways that hide
  required feedback; define/document precedence (e.g. pending prefix is shown
  when no higher-priority echo/prompt/overlay owns the bar). Keep existing
  clean top bar (no verbose telemetry, no debug labels) and window controls
  untouched.
- Additive safe logging/PPM evidence (e.g. `host_status` pending text/hash or
  `pending_sequence` log) and tests for script `key` and live rawkey path:
  `C-x` shows pending text then clears after a bound second key (`C-x o`,
  `C-h k`, `A-g l`, etc.), unbound sequence clears/shrugs, modifier press
  while pending does not corrupt/clear the shown prefix unless specified,
  prompt/overlay priority, redraw/no stale text, token/non-leak.
- Update `host-wayland/README.md` key/pending-prefix docs.

## Acceptance

- Focused host scripts (`tests/099-globalkeys.sh`, `test-keys.sh` and new/
  updated pending-display assertions) run twice; `make -C
  host-wayland check` passes once.
- Report branch, commit hash, exact commands/results, PPM/log evidence, and
  any precedence limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-036"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-036-key-prefix "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
