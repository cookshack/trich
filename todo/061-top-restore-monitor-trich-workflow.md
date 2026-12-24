# 061 — `top` restore + monitor-trich durability workflow + launch convenience

Status: done 2026-12-24 — merged `a84da5038` (top restore config/scroll clamp + live/stale/error resample, monitor-trich durability scenario check for editor A stop/restart vs monitor B pid/sampler/window reattach and B restart restore, launcher `--open top` convenience with fast-path/timing/token non-leak, host restore/reopen tests 131, PROTOCOL/README/bin docs; lead validation: processes-check PASS, logic-go test 55/55 PASS 29.1s, durability-check ALL PASS, trich-check ALL PASS, host 131 x2 PASS, host check 75/75 PASS 33.6s; worker commit recovered after container switch)
Priority: p1
Area: restore / workflow durability / launcher convenience
Verified against: main `4b8eb60d3` (2026-12-23; 048/089/090/091/094 merged baselines; active 059 WIP `ebbaa6a4b` until this card unblocks)
Touches: `logic-go/` (`restore.go`, processes surface restore
fields, checks, PROTOCOL/README); `host-wayland/` (restore/tab
reattach coverage, tests/README if host-side restore handling needs additive
support); `bin/trich` + `bin/README.md` for a small
start-with-`top` convenience flag or profile-command path; new check/scenario
scripts.
Conflicts: **Hard deps:** 060 (blocked). **Hard file conflicts:** logic-go restore/views serialize with active 059/060 and queued logic-go cards; host restore/tests serialize with active 036 and queued host cards; launcher files serialize with any launcher card and preserve startup fast path; 048/089/090/091/094 merged baselines. **Doc-only coordination:** README/test numbering. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Deliver the "separate monitor trich that survives other trich restarts" story
without any special mode: restore persists only top view config, a workflow
scenario proves restarting other trichs leaves a monitor trich sampling and
reattachable, and there is a small, documented way to start a profile with
`top` already open.

## Requirements

- Restore/reattach: persist only view layout/tab and surface config (sort key/
  direction, filter, scroll, cursor clamped) for `processes` views; never
  persist rows/command lines/secrets. On service restart or window close/
  reopen, reopen the top tab with config and resample immediately; handle
  `/proc` unavailable as structured stale/error state. Existing duplicate-view/
  close/tab/restore semantics preserved.
- Durability scenario/check (headless, deterministic where possible): start
  two contexts/services (editor A, monitor B with top open); stop/restart A's
  service/host and verify B's service pid and sampling revisions continue
  unchanged; close/reopen B's window and verify reattach to the same service;
  restart B's service and verify top tab config restores and sampling resumes.
  Document that stopping/restarting the monitor trich itself ends top (same as
  killing terminal top) — surviving *other* trichs is the requirement.
- Launch convenience for a monitor profile: small documented flag (e.g.
  `trich --profile Monitor --open top`) or existing profile-command
  mechanism without a new config layer; validated args, launcher fast path and
  timing lines preserved; documented alias/recipe for the owner's own GNOME
  workspace. Same `top` command remains available in every trich.
- Tests: restore/processes check in `logic-go/test.sh`; host restore/tab
  reattach assertions as needed; launcher check additions if flag added;
  secret/row non-persistence assertions on restore.json.

## Acceptance

- `make -C logic-go test` PASS; affected host test script PASS
  twice and `make -C host-wayland check` once; launcher check PASS
  if touched.
- Durability scenario command/output committed or documented; report
  branch/hash, files changed, commands/results, residual risks.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-061"`; commit with
  `Loop-item: 061`.
- Read D17 lifecycle rules, existing restore checks/scenarios, and launcher
  profile/opt/CLI validation patterns before coding.
