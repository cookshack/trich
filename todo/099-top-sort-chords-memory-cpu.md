# 099 — `top`: keyboard sort chords `s m` (memory) and `s p` (CPU), matching Dir

Status: done 2026-12-24 — merged `14e3bfa26` (host `host_processes_key`: focused HOST_SURF_PROCESSES `s` pending `[s]`, `s m` mem_pct / `s p` cpu_pct toggle:true, repeat flips asc/desc, switch default numeric desc, row_id/clamp cursor/filter stability, unbound `s <x>` shrug; commands `top sort cpu`/`mem` default keys `s p`/`s m` in processes surface while scripts/commands keep non-toggle; Dir chords/prompts/editable/global unaffected; README top keymap + tests131 388-line coverage + tests132 attribution parity; lead gates: focused 131/132 x2 PASS, agent-cli parity-demo PASS, full host check 86/86 PASS jobs4 77.9s unit 101/0; worker jobs8 full 86/86 PASS after unrelated editops-windowed flake; residual pending `[s m]`/`[s p]` resolves immediately no literal intermediate token)
parity fix (the broader 064 top polish/options/bench work stays blocked on
063/split).
Priority: p1
Area: `top`/processes host keymap / command registry / tests
Verified against: main `782c9d443` (2026-12-24; 060/061/062/073 merged; 069 merged `ccb8c9c89`; `host_processes.c`, command registry and 131/132 tests
present)
Touches: `host-wayland/{host_commands.c,host_input.c,host_processes.c,host_processes.h,README.md,tests/131-top-processes.sh,tests/132-top-attribution.sh}`;
no logic-go/service/protocol production changes (service sort/filter ops already
support `cpu_pct`/`mem_pct`), no launcher/opt/bench changes.
Conflicts: **Hard deps:** none (060/061/062/073/069 merged; 064 broader top
polish/options/bench remains separate/blocked). **Hard file conflicts:** none
with merged **101** (`f160d4391`) (101 owns `host_render.c`/`host_internal.h` Man palette/
draw, `logic-go/man.go`; 099 owns top sort key/pending handling in
`host_commands.c`/`host_input.c`/`host_processes.*`, tests131/132 — disjoint
production; host README/test numbering doc-only) or active **111** (logic-go
restore/service/socket, disjoint). **Split required (not hard)** where shared
large files overlap queued cards: **115** owns symbol `A-g` command-table
defaults in `host_commands.c`/`host_input.c`; **103/105** own VC command/keys
headers; **104/106/107/108/109/110/116/117/118/119** touch shared host
commands/input/render/internal/test files in different sections — assign
named function/hunk ownership or serialize. **Doc-only coordination:**
README keymap/log docs, test numbering and host test hunks; lead integrates
docs. **Parallel-safe with:** merged **101** (`f160d4391`), active **111**, queued **114**
(samples content + tests096/142 disjoint from tests131/132; README docs only),
and other cards that do not edit top/process keymap sections. Preserve
058/059/060/062 processes security/visibility/redaction and `PROCESSES.md`
semantics; do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

The owner reports missing memory/CPU sorting keys in the live `top` process
table and wants them to match Dir's `s`-prefix chord style: **`s m`** sorts by
memory (`mem_pct`) and **`s p`** sorts by CPU (`cpu_pct`). Keep the existing
header-click, command, script, and restore behavior intact.

## Current state (verified on main `782c9d443`)

- `host_processes.c` supports sortable `cpu_pct`, `rss_bytes`, `mem_pct`,
  `pid`, `ppid`, `comm`, `state`, `threads`, and attribution columns; header
  click (`host_processes_click`) calls `host_processes_sort(..., toggle=1,
  has_toggle=1)` so repeated clicks flip direction. Service
  `top sort`/`processes sort` accepts `key`/`direction`/`toggle` and reconciles
  cursor by `row_id`/clamp.
- `host_commands.c` registers `top sort cpu`/`top sort mem` with **empty**
  default keys (`""`) and `host_cmd_top_sort` calls `host_processes_sort`
  without toggle (`toggle=0, has_toggle=0`). There is no top-view local key
  handler for `s m`/`s p`; pressing those in a processes pane does nothing.
- Dir uses pending prefix `s` plus chords `s n`/`s s`/`s t` (`host_dir_key`,
  `host_commands.c` entries, `host_input.c` pending display) with repeated
  same-field sort toggling (`host_dir_sort_request` passes `toggle:true`).
- `host_processes.c` logs rendered sort key/direction and `README.md`
  documents scripts/commands/header click but no keyboard sort chord table.
- `tests/131-top-processes.sh` and `tests/132-top-attribution.sh` cover existing
  sort/filter/pointer/script behavior; add chord coverage there.

## Requirements

- In a focused processes/top pane (`HOST_SURF_PROCESSES`), bind keyboard
  chords **`s m`** -> `mem_pct` and **`s p`** -> `cpu_pct` matching Dir's `s`
  prefix/pending-chord style (`s n`/`s s`/`s t` remain Dir-only). Default
  direction is descending for numeric sort, matching service/default and
  header-click behavior. Repeating the same chord toggles ascending/
  descending (`toggle:true`), like Dir repeated sort and top header clicks;
  switching chord selects the new key default desc. Preserve cursor/selection
  reconciliation by `row_id`/clamp and existing sort/filter/refresh/scroll
  state; no mutation/seq beyond the normal sort view operation.
- Make the chords discoverable/predictable through the command registry/
  describe-key/A-x/script surface without breaking existing names: existing
  `top sort cpu` and `top sort mem` commands/scripts keep working; either give
  those commands their matching default keys `s p`/`s m` in
  `HOST_SURF_PROCESSES` or add equivalent key entries, with descriptions in
  README and `describe-key` showing the chord. Ensure no collision with Dir
  `s n`/`s s`/`s t`, global `s` keys, prompts/overlays, or editable surfaces;
  the pending prefix display (`[s]`, `[s m]`/`[s p]`) behaves like Dir.
- Keep existing `top sort` commands/scripts semantics (header click/script/
  attribution columns) and existing service/protocol sort semantics unchanged;
  only host keymap/command registration, optional helper/host_processes
  toggle plumbing, docs/tests.
- Update `host-wayland/README.md` top keymap/command table and
  additive logs/tests (`tests/131-top-processes.sh`, `tests/132-top-attribution.sh`
  as needed) to cover live/rawkey/script `s m`/`s p`, repeated toggle,
  pending display/status, sort marker/row order, cursor/selection stability,
  no-op on non-processes surfaces, and PPM/log evidence.

## Acceptance

- Focused host scripts (131/132 as affected) pass twice; full
  `make -C host-wayland check` passes; existing `top`/processes
  checks and `agent-cli` top demo remain green.
- Report branch, commit, exact test/PPM/log evidence, and confirm no
  service/protocol/security/redaction changes.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-099"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-099-top-sort-keys "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
