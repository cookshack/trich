# M7-T14 — Host unified command registry + Electron `A-x` execute prompt

Status: done
Owner: agent

## Goal

Owner request: "do we have a command system where everything that a user can
do is a command? and do i have a way to run these commands yet? if so i'd
prefer to just run Light Mode like in the electron." Today trich has
fragmented action paths (Go service semantic ops, slice core commands, host
keymap/shortcuts/prompts, script commands) and no user-facing command registry
or `A-x` execute prompt. Add a host command registry and an Electron-Bred
`A-x` (`execute`) overlay prompt so every user-facing action is a named command
that can be typed/selected, starting with the established Electron names;
M7-T12 will register `light mode`/`dark mode` on this registry.

## File ownership

Edit only `host-wayland/{wayland-host.c,test-headless.sh,README.md}`
and append Evidence to this card only. This is the current host-file worker;
host-wayland files are serialized: M7-T10/M7-T12/M7-T13 wait until this merges.
Do NOT edit bin/logic-go/m5/root docs/LEDGER/STATUS/PROTOCOL. Lead integrates.

## Requirements

- Host command registry (`Command` table/API, extensible for later theme/syntax
  commands): canonical command name (Electron Bred naming, lowercase words:
  `save`, `open file`, `parent`, `split`, `pane close`, `pane max`,
  `pane next`, `next tab`, `history back`, `history forward`, `attention next`,
  `attention prev`, `attention show`, `session next`, `session previous`,
  `session picker`, `new code session`, `code prompt`, `code steer`, `code
  interrupt`, `open dir`, `zoom in`, `zoom out`, `query replace`,
  `search forward`, `search backward`, `undo`, `redo`, `quit`, focused Dir
  commands e.g. `dir refresh/up/filter/mark/unmark/clear marks/toggle marks/
  rename/mkdir/copy/delete/touch/edit/open other pane/sort name/sort size/sort
  time`, focused Code commands e.g. `code row next/previous`, `code row select`,
  `code row activate`, `permission once/always/reject`, `answer question`),
  handler that invokes the same code path as the key/script action (not a
  duplicate protocol), optional description/key label for display. Core-mode
  commands use core command/key path; service-mode commands use existing
  window/service requests; unsupported/context-mismatched commands produce a
  structured no-op/error with no service mutation or seq bump. Backward keys
  and script commands remain unchanged.
- `A-x` opens execute prompt overlay (Electron `Em.on('A-x','execute')`; fix
  `format_alt_token` to emit `A-<letter>` from real Alt+letter input; accept
  script `--send-key`/`key A-x` and document; also accept `M-x` alias token if
  reasonable). Overlay lists all commands incrementally filtered by typed
  words: Electron `js/exec.mjs` word-prefix in-order matching + ranking/order
  and recent-command history ideally; selection via Up/Down and C-n/C-p
  (clamped within results), Enter runs selected, Escape/C-g cancels, Backspace/
  Delete/cursor editing via shared prompt support, printable text inserts.
  Render list with highlighted current row in content area (like session/
  attention overlays), needle/status line shows the needle over the first
  result followed by command names with selection fill only (no ordinal or
  diagnostic counts); status line shows concise `Execute: <needle>`; command
  history and filtered selection deterministic.
  Log additive `host_command`/`host_prompt_result` fields (`kind=execute`,
  `command=...`, `ok=...`, `source=...`) and secret-safe.
- Script commands: `command list` (deterministic command names + optional
  metadata logs), `command run <name>` (direct execute), `command open
  [needle]` (open overlay prefilled), `command select <index|name>`,
  `command next|prev|submit|cancel`; existing script commands untouched.
  Support commands in both service and core modes where applicable; command
  palette itself is window UI only and never adds service context state.
- Headless Weston tests: `A-x` opens filtered list; typing `pane`/words filters
  and selects; Up/Down/C-n/C-p wrap/clamp; Enter runs selected (e.g. split,
  pane close/max after M7-T9, parent, open file prompt, zoom in/out, save,
  query replace); Backspace/cursor edit; Escape cancels with no mutation;
  direct `command run <name>`; recent command history floats within rank;
  context-mismatched Dir/Code command no mutation; command list contains every
  implemented host key action and Electron names; PPM overlay/selection ink;
  token non-leak; existing tests ALL PASS. README documents command system,
  `A-x`, matching rules, command list, script commands, limitation that theme
  commands arrive in M7-T12.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
PASS twice; `./m5/workflow-host.sh` PASS; full 34-stage
`make -C logic-go test` PASS. Report branch/commits, commands/
results, command list matrix, keys/script syntax, limitations.

## Evidence

Implemented on branch `agent/trich-m7t14` (worktree
`/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t14`).
Implementation commit: `4a6c8aaf4` (`M7-T14: host command registry, A-x
execute prompt, script command actions`); this Evidence append is the following
commit on the same branch. Files changed: `host-wayland/wayland-host.c`,
`host-wayland/test-headless.sh`,
`host-wayland/README.md` plus this card. No Electron/Rust/Go/root
docs/LEDGER/STATUS/PROTOCOL edits.

### Command list matrix

Table-driven `HostCommand` registry (extensible; later M7-T12 can append
`light mode`/`dark mode` entries + handlers) with canonical lowercase names,
description, key label, context mask and handler. Every handler reuses the
existing key/script path:

- Editable/global (`service,core` where both): `save` (service `save` request /
  core `save` command), `open file` (service host `open-file` prompt / core
  `prompt-open`), `query replace` (service `query-replace` command; C slice core
  structured unsupported), `search forward` (`C-s`), `search backward` (`C-r`;
  Go service editor supports, C slice core structured unsupported), `undo`,
  `redo`, `zoom in`, `zoom out`, `quit`.
- Service window/navigation: `parent` (`open-dir` + `dir reveal` for editable),
  `open dir` (`open-dir .`), `split` (horizontal pane top/bottom per Electron),
  `split frame` and `frame split` (vertical side-by-side), `pane close`,
  `pane max`, `pane next`, `next tab`, `history back`, `history forward`,
  `attention next`, `attention prev`, `attention show`, `session next`,
  `session previous`, `session picker`, `new code session`, `code prompt`,
  `code steer`, `code interrupt`.
- Focused Dir (context mismatch unless a Dir view is focused): `dir refresh`,
  `dir up`, `dir enter`, `dir next`, `dir previous`, `dir filter`, `dir mark`,
  `dir unmark`, `dir clear marks`, `dir toggle marks`, `dir rename`,
  `dir mkdir`, `dir copy`, `dir delete`, `dir touch`, `dir edit`,
  `dir open other pane`, `dir scroll down`, `dir scroll up`, `dir sort name`,
  `dir sort size`, `dir sort time` (sends `dir sort value:"time"`).
- Focused Code (context mismatch unless a Code view is focused):
  `code row next`, `code row previous`, `code row select`, `code row activate`,
  `code scroll down`, `code scroll up`, `permission once`, `permission always`,
  `permission reject`, `answer question`.

Context mismatch/unsupported commands log `host_command ... ok=0
result=context_mismatch|unsupported` with no window request/event and no seq
bump. Directory/Code commands on the wrong focus are covered by the headless
test.

### Keys, matching, overlay, script syntax

- `A-x` (and `M-x` alias) opens the execute overlay; `format_alt_token` now
  emits `A-<letter>` for real Alt+letter, `A-%` for percent, and preserves
  `A-<`/`A->`/`M-/`. `--send-key A-x`, `--send-key M-x`, script `key A-x`,
  `key M-x`, `key A-%`, `key M-%` are accepted.
- Overlay matching/order mirrors `js/exec.mjs`: lowercase needle words in order
  each prefix the next command word; rank 0 (same-position leading prefixes)
  before rank 1, alphabetical within rank, recent history promoted only within
  its own rank group (newest first, consecutive duplicate collapsed, 64 cap,
  per-window only). Empty needle lists all 63 commands.
- Selection: Up/Down/C-n/C-p clamped at first/last; printable text and shared
  prompt editing (Left/Right/Home/End/Backspace/Delete/C-u/C-w/Space) edit the
  needle and reset selection to first result; Enter runs selected; Escape/C-g
  cancels with no request/mutation. Content overlay rows render clean command
  names with selection fill only (no leading ordinal, key bracket, or
  description); status/header shows concise `Execute: <needle>` (or `Execute`).
- Additive logs: `host_prompt`/`host_prompt_cursor`, `execute_overlay
  active=... kind=execute needle="..." count=N selection=i command="..."
  results="name|..." event=open|edit|select|submit|cancel`, `host_command
  kind=execute command="..." source=prompt|direct context=service|core ok=0|1
  result=... response_ok=... seq=... reason=...`, `host_prompt_result
  kind=execute action=submit|run|cancel command="..." ok=... source=...
  context=... result=...` (escaped, no token/secret).
- Script commands (service client mode, existing commands untouched):
  `command list` (sorted `host_command_list index=N name="..." key="..."
  contexts=... description="..."` + summary), `command run <name>` (direct,
  `source=direct action=run`), `command open [needle]`, `command select
  <0-based index|exact name>` (index clamped), `command next`, `command prev`,
  `command submit`, `command cancel`.

### Verification (worktree)

- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
  -> `test: ALL PASS` twice on the final tree (including new M7-T14 section:
  command list required names/metadata, save/zoom/query-replace via Enter,
  horizontal split + vertical frame split + pane close/max, parent/open dir,
  pane filter/rank/history, Up/Down/C-n/C-p selection + clamp, Backspace/
  Delete/Home/Right/Space cursor edit, Escape/script cancel no request/seq bump,
  word-prefix in-order `f s` -> `frame split`, rank-0 before rank-1 history,
  select by name/index, prompt submit, open-file prompt, A-x/M-x aliases,
  Dir commands + wrong-context Dir/Code no request/seq bump, `dir sort time`,
  service and core-mode overlay/zoom, PPM overlay/selection ink comparisons,
  capability token non-leak, plus all existing M1-M7 sections).
- `./m5/workflow-host.sh` -> `m5-workflow: PASS all M5 combined
  headless Weston workflow phases` (phase1/2/3 PASS).
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test` ->
  PASS all 34/34 stages (including `[33/34] M7-T4 query-replace` and
  `[34/34] M7-T6 Dir sort`).

### Limitations

- Theme commands `light mode`/`dark mode`/`toggle theme` are intentionally not
  registered yet; M7-T12 adds them to this table/API. Theme switching itself is
  M7-T12.
- Current key strings `C-x 2`/`C-x 3` keep their existing backward-compatible
  orientation until M7-T10 aligns them; the registry commands already implement
  Electron semantics (`split` horizontal, `frame split`/`split frame` vertical).
- C slice core baseline has no query-replace or backward search; those commands
  are structured unsupported no-ops in core mode (query replace works in the Go
  service editor, verified via headless A-%/command test).
- Command history is per host window in memory (not persisted/restored), by
  design; overlay is host UI only and never adds service context state.
- `open dir` opens the workspace root Dir (`.`); `parent` preserves the
  existing current-file parent + reveal behavior.
