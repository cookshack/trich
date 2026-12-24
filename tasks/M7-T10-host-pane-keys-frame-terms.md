# M7-T10 — Host pane close/max keys + Electron split orientation/terms

Status: done
Owner: agent

## Goal

Host half of owner feedback: `C-x 0` pane close, `C-x 1` pane max, and fix
`C-x 2`/`C-x 3` orientation semantics/terminology to match Electron Bred:
frames = vertical splits (side-by-side columns), panes = horizontal splits
(stacked top/bottom). Depends on M7-T9 service `pane close/max` and M7-T5 host
keymap branch; serialize after both merge; host-wayland files are serialized after M7-T14 (current host worker).

## File ownership

Edit only `host-wayland/{wayland-host.c,test-headless.sh,README.md}`
and append Evidence to this card only. Do NOT edit logic-go/root docs/LEDGER/
STATUS/PROTOCOL; lead integrates. Runs after M7-T5 and M7-T9 merge.

## Requirements

- Host service keys: `C-x 0` sends `pane close` (active pane, or service
  resolves), `C-x 1` sends `pane max`. Preserve existing keymap/keys and M7-T5
  Dir keymap. `C-x 2` (`split`) sends horizontal split (panes stacked
  top/bottom, divider horizontal), matching Electron `C-x 2`; `C-x 3` sends
  vertical split (side-by-side frames, vertical divider) as native extension
  corresponding to Electron frames. Ensure script `pane split vertical ...`
  remains compatible (explicit orientation unchanged); add script `pane close
  [pane]` and `pane max` pass-through.
- Wiring now that M7-T6 service sort supports `time`: focused Dir `s t` sends
  `dir sort` value `"time"` (with `toggle:true`), and make `s n`/`s s`/`s t`
  toggle direction on repeated presses via service `toggle:true` to match
  Electron `sortBy`; update README removing the stale "sort by time" service
  gap; headless test covers `s n`/`s s`/`s t` and direction toggle.
- Update host README key list/terminology: frame vs pane explicitly defined;
  split/chord docs consistent; no invented replacement terms for Trich's
  established frames/panes. Logs/messages consistent where relevant; preserve
  existing wire schema and existing M5/M6/M7 logs/tests.
- Headless Weston tests: C-x 0 close collapses layout/focus; C-x 1 max leaves
  one pane; last-pane close rejection/no-op; C-x 2 top/bottom rects and C-x 3
  left/right rects; preserve M7-T5 Dir keys, M7-T1/T2/T3, M6 sections; PPM/token
  checks; run `make -C host-wayland check` twice and
  `./m5/workflow-host.sh`.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
PASS (twice); `./m5/workflow-host.sh` PASS; full
`make -C logic-go test` 33 stages PASS. Report branch/commits,
commands/results, exact key map/rect orientation, files changed, limitations.

## Evidence (M7-T10)

- Branch `agent/trich-m7t10`; implementation commit `a0a33966a` (`M7-T10: host
  pane close/max keys, Electron split terms, Dir sort time/toggle`); this
  Evidence append is the following commit on the same branch. Worktree:
  `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t10`.
- Files changed: `host-wayland/wayland-host.c`,
  `host-wayland/test-headless.sh`,
  `host-wayland/README.md`, and this card (Evidence only). No
  Electron/Rust/Go/service-client/bin/m5/root docs/LEDGER/STATUS/PROTOCOL or
  other cards touched.
- Terms: Electron Bred **frame** = vertical split / side-by-side column
  (vertical divider); **pane** = horizontal split / stacked row (horizontal
  divider). Wire layout schema is unchanged: `kind:"pane"` leaves and
  `kind:"split"` with `orientation:"vertical"` for side-by-side frames or
  `"horizontal"` for stacked panes. README defines both explicitly.
- Key map / exact orientations:
  - `C-x 0`: service `pane` `action:"close"` for the active pane (layout
    collapse + deterministic neighbor focus service-owned, M7-T9).
  - `C-x 1`: service `pane` `action:"max"` (leaves one pane).
  - `C-x 2`: service `pane` `action:"split", orientation:"horizontal"` —
    stacked top/bottom panes, horizontal divider (Electron `split`).
  - `C-x 3`: service `pane` `action:"split", orientation:"vertical"` —
    side-by-side frames, vertical divider (native frame extension matching
    Electron frames).
  - Preserved: M7-T5 Dir keys (including `C-x C-j` and `C-x d`), M7-T14
    command registry/`A-x`/`M-x`, M7-T1/T2/T3/M6 keys, and all existing
    service shortcuts (`C-x g/h/o/b/[/]/j/k/l/a/n/p/v/i/C-f`).
- Script syntax: existing `pane split <vertical|horizontal> [view]` keeps
  explicit orientation and the existing default (`vertical` when omitted);
  added `pane close [pane]` and `pane max [pane]` pass-through (`close` with
  no pane targets active; `pane focus <pane>` unchanged). Command registry
  remains `split` horizontal, `split frame`/`frame split` vertical,
  `pane close`/`pane max` close/max, with matching `C-x 2`/`C-x 3`/`C-x 0`/
  `C-x 1` key labels and updated terminology descriptions.
- Focused Dir sort: added `s t` -> `dir` `action:"sort", value:"time",
  toggle:true, view:<focused>`; `s n`/`s s` send bare `value:"name"/"size"`
  when switching fields (preserving existing M6/M7-T5 request/listing logs)
  and append `toggle:true` when the same field is pressed again. `s t` always
  carries `toggle:true` (first press -> `time-desc`, repeat -> `time-asc`);
  repeated name/size same-field presses flip via `toggle:true` (e.g.
  `name -> name-desc`, `size -> size-asc`). Focused view id is preserved.
  README stale "sort by time" gap removed; `s b`/`s h` remain local no-ops.
- Headless Weston M7-T10 section added (M5 C-x 2/3 request assertions updated
  to the corrected orientation; M7-T5/M7-T14/M6/M7-T1/T2/T3 sections
  preserved): C-x 2 horizontal split top/bottom pane rects, C-x 1 max one
  pane, C-x 3 vertical split left/right frame rects, C-x 0 close collapse to
  sibling with editable focus intact and seq advance, last-pane C-x 0
  structured `last_pane` rejection with no layout/seq mutation, script `pane
  split vertical/horizontal` explicit orientation, `pane close pane-3` named
  close, active `pane close`, `pane max`, command registry split/frame
  split/split frame/pane close/pane max logs/requests, Dir `s t`/`s n`/`s s`
  request values + `toggle:true` + canonical listing sort values
  (`time-desc`/`time-asc`/`name`/`name-desc`/`size`/`size-asc`), PPM
  ink/change checks, and capability-token non-leak.
- Verification in worktree (final tree):
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
    -> `test: ALL PASS` twice (including `test: PASS M7-T10 host pane
    C-x 0/1/2/3 keys + script/command + Dir sort time/toggle/PPM/token under
    Weston`).
  - `./m5/workflow-host.sh` -> `m5-workflow: PASS all M5 combined
    headless Weston workflow phases` (phase1/phase2/phase3 PASS).
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 35/35 stages (including `[33/35] M7-T4 query-replace`,
    `[34/35] M7-T6 Dir sort time/direction`, `[35/35] M7-T9 pane close/max`).
- Limitations: `C-x 0`/`C-x 1`/`C-x 2`/`C-x 3` are service-mode panes (the C
  slice core baseline has no panes); script `pane split` default stays
  `vertical` for existing M3-T6 scripts while explicit orientation is
  unchanged; host keeps bare name/size on field switch to preserve existing
  M6/M7-T5 service listing values (repeated presses use `toggle:true` and
  store canonical explicit values); `s t` always uses `toggle:true`; closing
  the last pane is a service error echo (no mutation) shown as a rejected
  script/service response, not a host-generated message; M5's old C-x 2/3
  orientation assertions were updated to the Electron-correct mapping.
