# 115 — Stop adding default `A-g` bindings; remove 068's `A-g s`/`A-g r` defaults

Status: done 2026-12-24 — merged `fbf73b617` (removed default `A-g s`/`A-g r` host global bindings + keymap dispatcher; commands workspace symbols/find references remain via A-x/script/profile/agent-cli with key empty, describe-key unbound; A-g d/e/h/l unchanged; owner profile `A-g s`/`A-g r` bindings win; pending A-g s/r logs host_key_empty/host_shrug no prompt/window_request/seq bump; README symbol keymap + SYMBOLS.md doc + tests099/141/test-keys coverage live rawkey/profile owner override/PPM; lead gates: focused 141/136/099/test-keys x2 PASS, full host 86/86 PASS jobs4 79.2s unit 101/0; residual 136 no A-g sr expectations so unchanged, SYMBOLS doc-only no logic service/protocol change)

## Goal

Keep the `A-g` prefix available for the owner's own init bindings. Remove the
new default `A-g s` / `A-g r` assignments added by 068 while keeping
`workspace symbols` and `find references` fully available via `A-x`, command
run/scripts/profile bindings/agent-cli, and record the policy that future
cards must not add new default `A-g` bindings (existing core Trich `A-g d/e/h/l`
stay).

## Current state (verified on main `759f9d19c`)

- `host-wayland/host_commands.c` command table:
  `"find references" ... "A-g r"` and `"workspace symbols" ... "A-g s"` were
  added by todo 068 (`718de1a19`). Electron Bred core only defines
  `A-g d` (goto definition), `A-g e` (goto trich), `A-g h` (goto home) in
  `js/bred.mjs` and `A-g l` (goto line) in `js/ed.mjs`; `A-g s`/`A-g r` are
  not Trich default bindings.
- Owner feedback: "i've used a-g extensively myself (added in my init) maybe
  trich has a few in the code but refrain from adding more (eg 068 added a-g s
  and a-g r but i use those)". Owner's `ext/init/init.native.mjs` has many
  `A-g` places/go/bind entries including `go('A-g r', 'go review', ...)` and
  `go('A-g s', 'go src', ...)`, which the native defaults now shadow/conflict
  with (profile/init bindings should win; default table entries should not
  occupy these chords).
- `host-wayland/README.md` and `tests/141-symbol-ux.sh` / `test-keys.sh` /
  `tests/099-globalkeys.sh` currently assert or document `A-g s`/`A-g r`
  symbol defaults; they need intentional updates while keeping `A-g d` and
  existing `A-g e/h/l` behavior.

## Requirements

- Remove the default keys `A-g s` and `A-g r` from the command registry
  entries for `workspace symbols`/`find references` (set their default key to
  empty/unbound, or use no new `A-g` key; do not pick another new `A-g ...`
  chord). Keep the commands registered for `A-x`/`command run`/scripts/profile
  bindings/agent-cli/describe-key as unbound commands (`(unbound)`), and keep
  `goto definition` (`A-g d`) and existing core `A-g e/h/l` unchanged.
- Preserve pending `A-g` prefix behavior: pressing `A-g` then `s`/`r` with no
  owner/profile binding should follow the normal unbound-key shrug/no-command
  path (not open symbol UI); with a profile/init binding for `A-g s`/`A-g r`,
  the owner command must win and dispatch normally (add regression test using a
  temporary profile/init binding fixture if feasible, or verify existing
  profile binding precedence for another key and cover the exact sequence).
  Neither symbols nor find-references should intercept `A-g s`/`A-g r` after
  removal.
- Update README/keymap/symbol UX docs (`host-wayland/README.md`, any
  SYMBOLS/commands summary in `README.md`/`logic-go/SYMBOLS.md` if
  it states `A-g s/r` defaults) to list workspace symbols/find references as
  command/script/A-x (unbound default) and state the owner direction: do not
  add new default `A-g` bindings; existing core `A-g d/e/h/l` remain. Add the
  same rule to `todo/README.md` card conventions/owner directions
  so future cards avoid default `A-g` additions.
- Update tests (`141-symbol-ux.sh`, `136-goto-picker.sh` if uses A-g s/r,
  `099-globalkeys.sh`, `test-keys.sh`) to remove A-g s/r default expectations,
  assert commands still work via `command run workspace symbols`/
  `find references`/A-x/scripts/describe-key unbound, assert `A-g s`/`A-g r`
  no longer invoke symbols, and cover profile/init binding takeover. Keep
  `A-g d`/`A-g e`/`A-g h`/`A-g l` and unrelated global keys/smoke coverage
  green; no symbol service/UI behavior change.

## Acceptance

- Focused symbol/goto/global-key host scripts pass twice; full
  `make -C host-wayland check` passes; command registry tests/
  describe-key/A-x/script paths for workspace symbols/find references still
  work with no default `A-g` key.
- Report branch, commit, exact tests/log/PPM evidence, updated key table, and
  confirmation existing `A-g d/e/h/l` and owner profile bindings behave.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-115"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-115-no-new-ag-keys "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
