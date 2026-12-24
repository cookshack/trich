# M5-T4 — M5 regression/perf gate, scenario/fixture expansion, blocker evidence

Status: done
Owner: agent

## Goal

Give M5 one reproducible gate: deterministic M5 fixture/workflow
coverage, cold/warm/restore performance regression checks with budgets, full
existing-gate orchestration, and an explicit preflight/blocker record for the
unavailable real Docker/provider validation. No production code changes.

## File ownership (disjoint worker scope)

Create/edit only under new `m5/` (README, check.mjs, perf.mjs,
preflight.mjs, fixtures/, scripts/, blockers.md). Do not edit `logic-go/`,
`host-wayland/`, `m4/`, ledgers/status/decisions or existing test scripts.

## Deliverables

1. `m5/fixtures/m5-cockpit.events.jsonl` — deterministic opencode v2 fixture
   extending the M4 combined fixture: main + subagent lane(s), multi-hunk edit
   diff tool part + tool error/attention state, permission + form question
   events; realistic enough for M5 Code/attention/diff tests. Validate it loads
   with the current Go service.
2. `m5/perf.mjs` — standalone cold/warm/restore metric regression (5 runs each,
   medians/maxes, D9/D12 separately) using the existing helpers
   (`logic-go/warm-launch.mjs`, `agent-cli/context-session.mjs`) and the M5
   fixture; report first frame, usable agent context (Code visible + steer),
   open/edit/save file, restore first frame/full reattach; enforce budgets
   (cold/restore first frame <=100ms, usable agent <=2000ms, open/edit <=500ms,
   warm first frame <=25ms, full reattach <=2000ms; report warm separately),
   and write JSON to `out/m5/perf.json` (gitignored shared out) with
   deterministic summary. Run it and record medians.
3. `m5/check.mjs` — orchestrator gate that builds and runs:
   - `make -C logic-go test` (all stages),
   - `node agent-cli/demo.mjs` and `socket-demo.mjs`,
   - `make -C host-wayland check`,
   - `node m4/check.mjs --with-real` (real local opencode v2.4.4
     serve smoke),
   - contracts/oracle: `node oracle/run.mjs --repeat 2` plus the
     canonical contract checks (via logic-go test; add any direct
     `contracts/trich-contract.mjs` check on `scenarios/open-edit-save.scn`
     outputs needed),
   - `m5/perf.mjs`,
   - optional M5 end-to-end Westonscript (see 4),
   printing PASS/FAIL per stage and exiting nonzero on failure. Support
   `--skip-oracle` / `--skip-real` flags for fast iteration while default runs
   the full gate.
4. `m5/workflow-host.sh` (deterministic headless Weston M5 combined workflow)
   using the M5 fixture + host script and/or agent CLI: Code/subagent attention
   next/prev + quick permission/question, diff row/open action, host prompt
   open-file create/edit/save, Dir create/mkdir/rename/copy/delete/marks/reveal
   + live watcher refresh (`--dir-watch-interval 50`, external change without
   explicit refresh), restore-save of Dir marks/Code attention/layout and
   reattach; PPM/ink checks. If a new feature is not merged yet while you work,
   write the script to the task-card interface and note what remains to verify
   after lead integration; lead will run it at the merged tip.
5. `m5/blockers.md` + `m5/preflight.mjs` — exact environment blocker evidence
   for real Docker/Podman agent containers and provider-backed live tool/diff:
   detect `docker`/`podman`/`/var/run/docker.sock`, opencode version/provider
   auth config presence without printing secrets, local `opencode serve` v2.4.4
   substitute path, and the exact commands/checklist to run on a host with a
   container runtime + model provider. Print JSON summary; never read/print
   credential values. Run preflight and record exact output.
6. `m5/README.md` — commands, evidence table, metrics, known blockers, what the
   owner should try next.

## Acceptance / evidence

Run your fixture load, `m5/perf.mjs`, `m5/preflight.mjs`, and the portions of
`m5/check.mjs` available on your branch; report commit hash, command outputs/
medians/blocker JSON, and any checks that require post-merge M5-T1/T2/T3
features.

## Evidence (2026-12-20)

Done: `m5/` fixture/perf/check/workflow/preflight/blockers/README.
Fixture load PASS; perf 5-run budgets PASS; `m5/check.mjs --with-workflow`
PASS build/fixture/logic-go 16/demos/host check/m4 `--with-real`/contracts/perf/
workflow; canonical `oracle/run.mjs --repeat 2` PASS 3/3x2; preflight
`blocked:true` (`container-runtime`, `provider-auth`). Integration fix
`0f5e0cc07` corrected workflow Dir navigation (`dir reveal sub` + `dir up`).
Merged `c968e30b6`.
