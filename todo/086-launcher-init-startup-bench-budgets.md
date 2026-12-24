# 086 — Launcher/init startup benchmark, budgets, and provenance after Go/declarative switch

Status: done: merged `148865b85` (harness/measurement commits captured clean at reachable `6f1a8fdae` after rebase; added `bench.mjs --profile-init/--profile-init-label`, `bench/init-config-startup.mjs` before/after Go/declarative/legacy harness with absent/owner-shape legacy+declarative/large fixtures + component breakdown + parity/zero-write/warning checks; recaptured all 5 forward artifacts + build-loop-032 clean at `6f1a8fdae` (routine capture pinned CPU0 --host-jobs 2: 69/69 host, 54/54 logic, 12/12 m5 stages, ok:1 failures [] 293307 ms; latency 23/23 x2; build-loop host 1150/1090, Go anchor 1130/1780, root 3970/14810; m5-perf PASS pinned); fixed m4/combined-host.sh + m5/workflow-host.sh to call POSIX wrapper directly instead of `node trich` + declarative doctor fixtures; extended measured-harness provenance to host/logic/m4/m5/oracle timing files, added init artifacts/negative checks/selftest 42/42; docs INIT-CONFIG/README/LAUNCHER/PROPOSED-BUDGETS/LATENCY updated with honest before/after (cli_ready 42-63 -> 0.1-0.4 ms; cold/warm/restore medians ≤99.6 ms worst) and owner-ratified 2026-12-23 D9 ≤150/250 ms budgets (`d7afdfcea`, opt-in tracking, revisit after 048/phase-3); owner later ratified D9 ≤150/250 ms on 2026-12-23 via `d7afdfcea` (opt-in tracking, revisit after 048/phase-3); D12 unchanged; check-perf/build/launcher provenance + selftest 42/42 + perf-gate self PASS)
Priority: p2
Area: startup benchmarks / launcher+init regression coverage / proposed budgets / artifact provenance
Verified against: main `43953c0c6` (2026-12-23; merged 033/082/088/075/057/083/084/085 `fdbc7a512` and 086 done/merged `148865b85` captured clean at `6f1a8fdae`; 048 active base `148865b85`; 092 completed via 086; 089/090/095/096 ready; 091 queued)
Touches: `bench/{bench.mjs,init-config-startup.mjs,LAUNCHER.md,PROPOSED-BUDGETS.md,README.md,INIT-CONFIG.md if landed,check-launcher-provenance.mjs,check-perf-provenance.mjs,test-suite-capture.mjs,perf-gate-selftest.mjs}`, `bench/results/{init-config-startup,launcher-*}.json` (new dated/provenance-clean files; preserve existing 056 artifacts), `m4/combined-host.sh` and `m5/workflow-host.sh` (doctor check fixture migration from legacy init.mjs+Node to declarative init.json+Go launcher), docs/checks under `bench/`. No host-wayland or logic-go production source edits; merged 086 `148865b85` landed the post-085 init-config harness, clean `6f1a8fdae` recapture/budgets/docs/provenance, and completed 092; future bench/results/docs edits serialize with queued 091/093.
Conflicts: bench/results/provenance overlap serializes with merged 033/082/088 and queued 091/092/093 (088 test-runner/timing changes and merged 083/084 init+Go store are baseline; 085 merged `fdbc7a512` Go launcher is what 086 measures); 057 is merged (`92c7ad5fb`), so preserve its build-loop anchor/check and 418d18ff6's shared heavy lock. Preserve 043 comparator hardening/helper and 056 launcher provenance; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Land/refresh the init.mjs startup measurement harness and use it to measure the
declarative-init + Node-free Go launcher transition honestly, update committed
launcher/init docs and proposed budgets, and add regression/provenance coverage
so the Node bootstrap doesn't return unnoticed.

## Current state (do not redo)

- Main `1db6b7b93` does not yet contain the init-startup harness. Existing
  launcher baseline/proposed budgets live in `bench/LAUNCHER.md` and
  `bench/PROPOSED-BUDGETS.md`: proposed launcher cold/warm/restore ≤250 ms
  median / ≤400 ms max (D9), `cli_ready` informational ≤130 ms; `LAUNCHER.md`
  notes ~38–50 ms Node startup dominates and cannot be removed without
  replacing the Node launcher. Clean 056 launcher artifacts/provenance check
  exist; preserve them/history.
- On unmerged branch `agent/trich-perf-init-config` (`5dc6578c0`):
  - `bench.mjs` adds `--profile-init FILE` / `--profile-init-label TEXT` to
    copy a regular non-symlink fixture into isolated temp profile `init.mjs`
    (0600), record path-free variant/bytes/sha256/basename in config/meta;
  - `bench/init-config-startup.mjs` runs absent / synthetic "representative" /
    10x large fixtures through cold/warm/restore launcher bench plus isolated
    component child timings (profile-config import, init module load/eval,
    SQLite read/write first/second, stable-state compare, payload bytes,
    `db_changed_second`); report `bench/INIT-CONFIG.md` + result
    `bench/results/init-config-startup.json` are on that branch, not main;
  - fixture correction: synthetic "representative" (5,078 B; 24 go/26 bind/
    11 place/2 Cmd.add/4 Opt.set/2 root) is not actual owner init. Actual
    owner `ext/init/init.native.mjs` is 4,136 B with 22 literal `go`, 9 literal
    `bind`, 10 literal keyed `place`, and 0 `Opt.set`/`Cmd.add`/`root`/loops/
    imports. Update fixture variants to actual-shape + legacy `.mjs` vs
    declarative JSON parity + large 10x; do not record personal paths/contents.
  - Branch findings (to remeasure on clean main after 085): Node launcher
    absent totals 77.5/56.4/85.5 ms cold/warm/restore medians; synthetic rep
    110.4/73.2/86.6; large 127.7/99.5/130.2; `profile_config` ~1.1 ms absent
    vs ~9.7 ms synthetic rep vs ~32 ms large; first-write option cliff +27 ms
    rep / +580 ms large (per-`Opt.set` SQLite fsync); steady second launch zero
    DB writes; D12 direct host unaffected; m5/perf PASS. Treat as baseline
    context to verify/report, not final main provenance.
- Host load spikes on the shared 8-vCPU container add noise (stage medians not
  strictly additive); always record loadavg start/end and run confirmation if
  needed. No token/path/typed-text leaks in committed artifacts.

## Requirements

- Rebase/land `bench.mjs --profile-init`/`--profile-init-label` and
  `bench/init-config-startup.mjs` (or an equivalent clean harness) onto current
  main, adapting to 083 declarative config and 085 Go launcher:
  - isolated temp runtime/work/profile dirs, headless Weston, 5 runs + 1 warmup
    for cold/warm/restore separately, loadavg start/end, path-free sanitized
    result metadata;
  - fixture variants: absent; owner-shape legacy `.mjs` (22 go / 9 bind / 10
    keyed place synthetic temp paths, no options/commands/roots); equivalent
    declarative `init.json` (must yield identical effective config); large 10x
    (240/260/110/20 + 40 options/8 roots) and maybe many-option first-write
    fixture; record variant/bytes/sha256/basename only, no fixture absolute
    paths/tokens;
  - component breakdown appropriate to new implementation (Go launcher/module
    startup, declarative config parse/validate, profile-store read, config JSON
    build/write, first vs second persistence, warnings/zero-write, payload
    bytes); include `declarative` vs legacy `.mjs` conversion/legacy-warning
    behavior where supported;
  - optional `--launcher-label`/launcher variant metadata in config/meta;
    preserve all existing bench targets/fields and token/path redaction.
- Measure and document clean before/after:
  - baseline on clean reachable current-main commit (before 085 or at its
    parent) with Node launcher for absent + owner-shape legacy `.mjs` +
    declarative (if supported) + large; after on clean reachable commit with
    085 Go launcher + 083 declarative config; same machine/conditions, report
    cold/warm/restore median/max and stage deltas, `cli_ready`, `profile_config`,
    `profile_config_write`, service/host stages, D12 direct host separately;
  - verify `m5/perf.mjs` PASS (cold first frame ≤50 ms med/≤80 max, warm ≤15,
    restore first frame ≤100, reattach ≤2000) on after tree; do not conflate D12
    with D9 launcher budget;
  - update `bench/INIT-CONFIG.md`/README/LAUNCHER/PROPOSED-BUDGETS with honest
    numbers, fixture correction (synth representative != actual owner), exact
    reproduction commands, clean reachable `gitHead`/clean status, loadavg,
    and residual costs (Go launcher/service cold ~11 ms, C host ~6–10 ms, etc.).
- Propose updated launcher/init budgets for lead/owner ratification (do not add
  tight wall gates to `make check`/hooks): suggested provisional targets after
  Node removal: launcher cold/warm/restore medians ≤60 ms / max ≤120 ms (keep
  environment-overridable/headroom for shared-host spikes), Go launcher
  `cli_ready` ≤15 ms, declarative `profile_config` ≤2 ms, zero steady-state DB
  writes; keep D12 direct host budgets unchanged. If measurements differ, report
  actual numbers and propose budgets based on them with rationale; retain 056
  launcher provenance and add reachability/negative checks per 082 principles.
- Provenance/regression checks:
  - new results record clean reachable commit (ancestor of main), clean
    `gitStatus`, loadavg start/end, exact commands, no absolute paths/tokens/
    typed fixture text; keep old historical results untouched;
  - update `check-launcher-provenance.mjs`/`perf-gate-selftest.mjs` additively
    for new launcher/init artifact fields/variants or add a focused check
    (coordinate 057/082; do not duplicate their reachability work; preserve
    25+/25+ selftest checks);
  - add/extend a cheap regression guard/fixture doc so future launcher/init
    changes can rerun `init-config-startup.mjs`; no flaky wall-clock gate in
    default test suite, keep bench opt-in.
- Docs/commands: update `bench/README.md` result inventory/commands and
  `LAUNCHER.md`/`PROPOSED-BUDGETS.md`; mention retired Node launcher docs from
  085/083 correctly; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits; no personal
  init/profile access.

## Acceptance

- Harness is on main (or cleanly rebased branch ready for merge) with
  absent/owner-shape legacy `.mjs`/declarative/large fixtures and functional
  isolated launcher/component measurement; token/path redaction and cleanup
  verified; fixture note corrects old synthetic mismatch.
- Committed before/after results are from clean reachable commits with exact
  commands/loadavg; docs tables and proposed budgets match them, preserve 056/
  043/057/082 provenance rules, and clearly separate D9 launcher from D12 direct
  host results (`m5/perf.mjs` PASS on after tree).
- Provenance/selftest checks pass including any new negative/reachability
  coverage; `node --check` on touched bench scripts, focused bench checks, and
  path/token-free audit pass; report branch/hash, files changed, exact
  commands/results, new selftest count/checks, and residual risks.

## Merged progress (final `148865b85`, captured at `6f1a8fdae`; 2026-12-23)

- `cd3fc2946` (rebased from WIP `59b999579`): adds `bench/init-config-startup.mjs` (absent/owner-shape legacy .mjs/owner-shape declarative/large-declarative fixtures, isolated launcher cold/warm/restore + direct host + component/persistence/parity sections, schema `trich-init-config-startup/v2`, source-tree verification and path-free metadata); `bench.mjs` adds `TRICH_BENCH_ROOT`/`TRICH_BENCH_SOURCE_COMMIT` git-archive-verified provenance, warning-code capture, profile-store signature/zero-write tracking and config summary, `--profile-init`/`--profile-init-label`; `check-launcher-provenance.mjs` validates historical launcher before/after and new init-config artifacts; `check-perf-provenance.mjs` extends `measuredHarnessCode` to host/logic/m5 timing files; `test-suite-capture.mjs` records `cpuAffinity`.
- `6f1a8fdae` (rebased from WIP `0cf313dfd`): updates `m4/combined-host.sh` and `m5/workflow-host.sh` doctor check fixtures from legacy `init.mjs`+`node bin/trich` to declarative `init.json` (`trich-init-input/v1`)+bare `bin/trich`, and extends `check-perf-provenance.mjs` `measuredHarnessCode` to `m4/check.mjs`, `m4/combined-host.sh`, `m5/workflow-host.sh`, `oracle/run.mjs`.
- `7e91233e8`/`148865b85`: recaptures all 5 forward artifacts + build-loop-032 clean at reachable `6f1a8fdae` (routine capture CPU0 `--host-jobs 2`: 69/69 host, 54/54 logic, 12/12 m5, ok:1 failures [] 293307 ms; latency 23/23 x2; build-loop host 1150/1090, Go anchor 1130/1780, root 3970/14810; m5-perf PASS pinned), adds before/after init-config-startup artifacts (cli_ready 42-63 -> 0.1-0.4 ms; cold/warm/restore medians <=99.6 ms worst), updates INIT-CONFIG/README/LAUNCHER/PROPOSED-BUDGETS/LATENCY (owner-ratified 2026-12-23 D9 <=150/250 ms (`d7afdfcea`, opt-in tracking, revisit after 048/phase-3), D12 unchanged; ratified by owner 2026-12-23 in `d7afdfcea`, opt-in tracking, revisit after 048/phase-3), extends selftest to 42/42; check-perf/build/launcher provenance + selftest 42/42 + perf-gate self PASS.
- This completes 092 (recapture, measured-harness coverage, README schema-claim alignment, phase-1 before/after target-progress table).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-086"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-086-init-bench "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Reuse/adapt the unmerged init branch's harness/report if available/desired
  (`agent/trich-perf-init-config` at `5dc6578c0`), but verify against current
  main and merged 083/084/085 (`fdbc7a512` Go launcher) implementation; do not import personal init/profile data.
  Serialize bench/results/provenance overlap with merged 033/082/088/085
  (`fdbc7a512`) and queued 091/092/093 (057 merged); recapture on clean
  reachable post-085 commit. Merged 086 `148865b85` already landed the init harness, expanded measured-
  harness coverage, m4/m5 doctor migration, clean `6f1a8fdae` recapture and
  docs/budgets; preserve them and serialize any future bench edits with queued
  091/093.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact measurements/tests, and residual
  risks to the lead.
