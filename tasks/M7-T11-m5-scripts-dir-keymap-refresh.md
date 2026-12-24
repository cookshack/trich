# M7-T11 — Refresh M5 host scripts/docs for Electron Dir keymap + M7-T5/T6

Status: done
Owner: agent

## Goal

M7-T5 replaced the legacy Dir keys (`j`/`k` move) with Electron Bred's Dir
keymap; M7-T6 added `s t` time sort. `m5/owner-live.sh` still sends `key j`/
`key k` and asserts old `dir move` requests, and `m5/workflow-host.sh`/README
still reference `j`/`k`. Refresh the M5 owner/workflow scripts and docs so
they drive and assert the current keys and still PASS under headless Weston.

## File ownership

Edit only `m5/{owner-live.sh,workflow-host.sh,README.md}` (and
`m5/check.mjs` only if strictly needed), append Evidence to this card only.
Do NOT edit host-wayland/logic-go/bin/root docs/LEDGER/STATUS/PROTOCOL;
lead integrates. Runs concurrently with M7-T8 (bin), M7-T9 (logic-go), and
after M7-T5 merge; host-wayland README is M7-T10's scope.

## Requirements

- Update `m5/owner-live.sh` phase 2 `key j`/`key k` to `key n`/`key p` and
  assertions `dir move delta:1`/`-1` to match actual current keys/requests;
  update comments/echo text (`j/k` -> `n/p`), keep watcher/marks/reveal/PPM/
  token assertions and phase1/phase3 behavior unchanged.
- Update `m5/workflow-host.sh` phase 2 `key j`/`key k` to `key n`/`key p`
  (and pass/check current host Dir keymap if appropriate), update echo
  summaries/labels; ensure commands still validate marking/reveal/watcher and
  pass. Keep scope minimal.
- Update `m5/README.md` stale `j`/`k` mentions and M5 workflow description to
  Electron keys `n`/`p` / `F` etc.; note M7-T5/T6 alignment where relevant.
  Do not claim owner real-display rerun; headless verification only.
- Verify `./m5/workflow-host.sh` PASS under private headless
  Weston (and `m5/owner-live.sh` PASS under private headless Weston scale 1
  if practical; use temp TRICH_M5_OWNER_OUT and headless weston, clean up).
  Report exact commands/results, any residual stale docs outside scope.

## Acceptance

`./m5/workflow-host.sh` PASS; `m5/owner-live.sh` PASS under
private headless Weston if runnable; no stale `key j`/`key k`/`j/k` Dir
references in m5 scope; report branch/commits/commands/limitations.

## Evidence (M7-T11)

- Branch `agent/trich-m7t11`; implementation commit `8851d9bf0` (this Evidence
  append is a follow-up commit).
- Files changed: `m5/owner-live.sh`,
  `m5/workflow-host.sh`, `m5/README.md`, and this
  card (Evidence only). `m5/check.mjs` needed no change.
- `owner-live.sh`: phase 2 `focus .` script sends `key n`/`key p`; assertions
  require `info window_request ... op=dir ... "action":"move","delta":1` and
  `delta:-1`; comments/echo updated to `n`/`p`. Phase 1, phase 3, watcher,
  marks/reveal, PPM, and token assertions unchanged.
- `workflow-host.sh`: phase 2 script sends `key n`/`key p`; added assertions
  for the host's `dir move` requests delta `1`/`-1`; labels/echo updated.
  Phase 1/3 and watcher/reveal/marks/PPM/token checks unchanged.
- `README.md`: M5 workflow/owner-helper descriptions updated to the Electron
  Dir keymap (`n`/`p` move, `F` filter, marks `m`/`u`/`U`/`t`, `s n`/`s s`
  sort, prompts, `^`/`g`, `Enter`/`e`/`o`), noting M7-T5 key alignment and
  M7-T6 service time/direction sort values (host `s t` wiring is M7-T10).
  Explicitly marks the M7-T11 verification as headless only; owner
  real-display rerun remains pending.
- Verification (worktree, 2026-12-20):
  - `./m5/workflow-host.sh` -> PASS all 3 phases, including
    `PASS phase2 Dir keys n/p + reveal with watched listing/marks`; phase2
    transcript shows `op=dir fields="action":"move","delta":1` and
    `"action":"move","delta":-1`.
  - `owner-live.sh` under private headless Weston scale 1: created temp
    `XDG_RUNTIME_DIR` and `TRICH_M5_OWNER_OUT` under `/tmp/opencode`, started
    `weston --backend=headless-backend.so --socket=wayland-m5-owner
    --use-pixman --no-config --width=1024 --height=640`, exported
    `XDG_RUNTIME_DIR`/`WAYLAND_DISPLAY`, ran `./m5/owner-live.sh`,
    then stopped Weston and removed temp runtime/output. Result PASS all
    phases: phase1 cockpit/diff/host-prompt/Dir ops+marks+reveal/split;
    phase2 watcher create entries `5->6` revision `23->25` and delete
    `6->5` revision `25->26`, `invalidation=watch`, marks preserved, Dir
    keys `n`/`p`; phase3 restore/reattach PASS.
  - Grep over `m5/` scripts/README/check.mjs: no stale legacy
    `j`/`k` Dir move key references (only task-card historical description
    and unrelated JS callback parameter names).
- Limitations / residual outside scope: scale 2 and owner real-display
  interactive seat/focus/touch/frameless/mixed-DPI checks were not rerun.
  `host-wayland/README.md` still lists `s t` sort time under
  unsupported/no-service-action Dir keys; that file is M7-T10's concurrent
  scope and was not edited here.
