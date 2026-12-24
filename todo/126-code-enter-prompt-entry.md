# 126 — Code buffer `Enter` opens a new prompt entry (`code-prompt`) for the active/selected Code session

Status: queued: ready — owner feedback 2026-12-24: "in Code buf enter should
open new prompt entry". No active workers.
Priority: p1
Area: Code cockpit / prompt entry / host key dispatch / command mapping / tests+docs
Verified against: main `4b0c00a` (2026-12-24; `host-wayland/host_commands.c`
`host_code_key()` currently handles `Enter`/`Return` by selecting/activating the
selected Code row or opening `action_open_path`, not by opening a prompt; the
existing prompt-entry path is `host_service_code_prompt_action(h, steer)` ->
`host_prompt_open(... "code-prompt" ...)` used by `code prompt` (`C-x p`) /
`code steer` commands; Code prompt editing/history landed in 015/087 and click
rows 014/112; no active workers)
Touches: `host-wayland/{host_commands.c,host_input.c,host_prompts.c if
prompt open/history,host_vc.c if shared Code/VC key dispatch,host_internal.h if
helper,README.md,tests/112-code-click-rows.sh,tests/111-code-prompt-history.sh,
tests/061-m6-code.sh,affected Code row/prompt tests,new focused
code-enter-prompt test}`; optional `logic-go/opencode.go`/PROTOCOL docs only if
prompt request metadata changes and additive; no launcher/profile/container/
bench production changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none isolated;
**split required** named sections with live cards: **125** uniform display-
buffer q/Space/Backspace standard vs 126 Code-buffer `host_code_key` Enter
section; **103/105** VC host_commands/input/render/test hunks; **104** host
prompt/render/hint text; **107** host_input isearch key dispatch; **108/109/
110/116/117/118/119/120/121/122/124** shared host_commands/input/prompts/
render/internal/README/tests sections — assign named function/hunk ownership or
serialize; **098/106** logic service/Code adapter only if prompt metadata
changes (doc-only otherwise). **Doc-only coordination:** README/PROTOCOL/
test.sh/test numbering/shared Code test hunks; lead integrates docs.
**Parallel-safe with:** **098** (logic-only service files; docs), **113** (test
runner files disjoint; 112 capture quiet/serialize); **125** only with named
`host_commands.c` split (Code key Enter vs display-buffer key dispatch). Preserve
Code row click/action-index semantics (card 014/112: clicks/action chips still
activate row actions), prompt editor/history (015/087), question/y-n/cancel
light/dim/Code key precedence, active session targeting, read-only/security/
redaction/non-leak, and canonical protocol. Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`.

## Goal

In a focused Code buffer, pressing `Enter` should open a fresh Code prompt
entry for the active/selected Code session (the same prompt-entry flow as
`code prompt` / `C-x p`: editor-backed prompt buffer, per-session history,
normal submit to the selected session), instead of activating a selected row
or opening its action path. This matches owner feedback 2026-12-24: "in Code
buf enter should open new prompt entry".

## Current state (verified on main `4b0c00a`)

- `host-wayland/host_commands.c` `host_code_key()` handles `Enter`/`Return` by
  activating the selected Code row (`code-row` action `activate`) when
  `sr->n_actions > 0`, activating an offscreen selected row by id/index, or
  sending `open-file` for `e->action_open_path`; otherwise no-op. It does not
  open the prompt entry.
- `host_service_code_prompt_action(h, steer)` resolves the active Code entry
  session/view via `host_find_code_entry` and calls `host_prompt_open(h,
  steer ? "code-steer" : "code-prompt", session, view, session, "")`. It is
  reached by surface commands `code prompt` (`C-x p`, `host_cmd_code_prompt`)
  and `code steer`, scripts `code-prompt`/`code-steer` and existing
  `tests/111-code-prompt-history.sh`; prompt editing/history is editor-backed
  (merged 015/087) and fixed per-session history is bounded/newest-first.
- Code rows/action chips are clickable and script/action-index driven
  (`tests/112-code-click-rows.sh`, card 014): row actions include opening
  files/diffs/focusing sessions/actions. Changing Enter must not silently
  break pointer/chip/script row action activation; document/reassign any
  keyboard row activation if needed (e.g. keep explicit command/key/pointer
  path or preserve action chip click).
- `host_code_key()` currently returns 0 for `q` without pending question,
  etc.; coordinate with card 125 display-buffer standard where relevant
  (Code buffer may be interactive/editable prompt context, not a read-only
  display buffer; preserve Code q/question prompt semantics).

## Requirements

- In a focused Code buffer (including read-only/selected Code rows, subagent
  lanes, and offscreen cursor states), `Enter`/`Return` (and C-m alias if
  handled by key mapping) opens a fresh prompt entry for the active/selected
  Code session using the existing `code-prompt` path (`host_prompt_open`),
  prefilled empty/with normal history access, targeting the session selected
  in the Code view (host_find_code_entry semantics; if no Code session can be
  resolved, emit a bounded safe no-op/Yell and no request/state mutation).
  Do not send a `code-row activate`/`open-file` request on plain Enter; no
  accidental submit or duplicate prompt when a prompt/overlay/y-n/question is
  already active (prompt/overlay precedence wins).
- Preserve Code row actions via existing pointer/action-chip clicks, action
  indexes, commands/scripts and `Space`/other documented keys; update row
  activation keybinding docs/command/describe-key/tests intentionally if
  Enter previously served activation, and keep existing `code-row` click/
  action-index coverage passing (or add explicit alternate activation key/
  command if the lead/owner wants one, documented in README). Preserve
  `C-x p` / `code prompt` / `code steer` commands/scripts unchanged.
- Prompt behavior: opened prompt uses the existing editor-backed prompt slice
  + per-session Code prompt/steer history (`111-code-prompt-history.sh`),
  submit sends the normal `code-prompt` service request for the active session
  and closes/cancels on Esc/C-g without mutation; secrets/prompt text never
  logged/restored; read-only/permission capability checks unchanged; no
  Code session switch/agent/model mutation just from opening prompt.
- Logs/tests: add bounded structured log for Enter prompt-entry (`source=key`,
  `kind=code-prompt`, session/view ids or redacted lengths per existing log
  policy, result ok/no_session); update `host-wayland/README.md` Code keymap
  section, describe-key/command metadata if changed, and tests
  `tests/111-code-prompt-history.sh`, `tests/112-code-click-rows.sh`,
  `tests/061-m6-code.sh` as affected plus a focused `code-enter-prompt` test
  exercising Enter with selected action row/offscreen row/no row/subagent
  lane/read-only/pending prompt/overlay and real key/probe + PPM/log/
  non-leak checks. Existing row action pointer/chip tests remain green.

## Acceptance

- In a focused Code buffer, real/probe `Enter` opens the Code prompt entry for
  the active session with no `code-row activate`/`open-file` request; typing
  and submitting sends the normal Code prompt request with history/editor
  parity; Esc/C-g cancels with no mutation; pending prompt/overlay/question/y-n
  precedence prevents duplicate/nested prompts; no session resolves safely.
- Row action activation remains available through pointer/action-chip/script
  paths (and documented alternate key/command if assigned); existing
  `tests/112-code-click-rows.sh` and `tests/111-code-prompt-history.sh` pass
  plus focused Enter test twice; full `make -C host-wayland check` passes;
  focused logic checks only if additive protocol/metadata changes.
- Report branch, commit, exact tests/PPM/log evidence, prompt targeting/session
  resolution behavior, row-action key mapping decision, and residual
  limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-126"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-126-code-enter-prompt "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or clearly sequenced commits); report branch,
  hash, tests/results, PPM/log evidence, and residual limitations.
