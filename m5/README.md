# M5-T4 — M5 regression/perf gate, fixture expansion, blocker evidence

One reproducible gate for M5: deterministic cockpit fixture, cold/warm/restore
performance regression with D9/D12 budgets, orchestration of all existing
gates (logic-go test, agent-cli demos, host-wayland check, M4 combined/mock/
real opencode v2.4.4 smoke, contracts/oracle, perf), a post-merge headless
Weston combined workflow script, and exact environment blocker evidence for
M5-T5 (Docker/Podman + provider-backed live tool/diff).

Everything lives under `m5/`; no production code, ledgers, status,
decisions, existing tests, `logic-go/`, `host-wayland/`, or `m4/` files were
edited.

## Files

- `fixtures/m5-cockpit.events.jsonl` — 39 deterministic opencode v2 events:
  main `ses_main` + subagent `ses_sub` lanes, streamed text/reasoning, read
  tool, multi-hunk `edit` diff tool part (`call_patch` in `parser.go`,
  11 diff lines: 3 add / 2 del / 6 context across 2 hunks), main tool error
  (`call_error`, `parser.go:9`, "target snippet not found"), subagent tool
  error (`call_sub_err`, `tests/missing_test.go`), `permission.v2.asked`
  (`perm_1`), and `form.created` question (`form_1`, Scope select).
- `perf.mjs` — standalone 5-run cold/warm/restore metrics using
  `logic-go/warm-launch.mjs` and `agent-cli/context-session.mjs` with the M5
  fixture; enforces budgets and writes deterministic summary JSON (plus samples)
  to `out/m5/perf.json` (gitignored shared out).
- `check.mjs` — orchestrator gate: build, fixture load, `logic-go test`,
  `agent-cli/demo.mjs`, `agent-cli/socket-demo.mjs`, `host-wayland check`,
  `m4/check.mjs --with-real`, direct contracts check + stub replay of
  `scenarios/open-edit-save.scn`, `oracle/run.mjs` static fixture validation,
  `m5/perf.mjs`, and optional `m5/workflow-host.sh`. Flags: `--skip-oracle`,
  `--legacy-oracle` (opt in to the frozen Electron replay; default is static
  fixture validation), `--skip-real` (keeps deterministic M4 check, omits
  `--with-real`), `--skip-workflow`, `--with-workflow`. Prints PASS/FAIL/SKIP per stage and exits nonzero on any
  failure. `m5-workflow` auto-runs when the Go service advertises `dir-watch`
  and the `attention` op is implemented (post M5-T1/T2 merge), otherwise it is
  SKIPPED with the reason (override with `--with-workflow`). Every stage line
  now carries `wall_ms=` (including skipped stages) and the final per-stage
  summary lists `wall_ms=`; `--json PATH` also writes path-free
  `trich-m5-check/v1` timing output (`total_wall_ms`, `counts`, `stages
  [{name,status,pass,wall_ms}]`, `slowest`). Stage set/order and all skip flags
  are unchanged; stages remain sequential. `check.mjs` acquires
  `bin/with-heavy-lock` once and passes `TRICH_HEAVY_LOCK_HELD=1`
  to nested `logic-go/test.sh` / host `make check` runs, which inherit the lock
  without re-locking. The host stage runs the runner-backed `make check`
  (features + 5 top-level cases) under `HOST_TEST_JOBS`; todo 088 defaults
  nested bounded concurrency for the full gate to `HOST_TEST_JOBS=3` and
  `TRICH_LOGIC_TEST_JOBS=3` (override with `HOST_TEST_JOBS=1` /
  `TRICH_HOST_TEST_JOBS=1` and `TRICH_LOGIC_TEST_JOBS=1` for serial baselines),
  staying within the 3-job host-load budget and preserving all 12 stage
  names/order/skip flags. The host/logic nested runs share the outer heavy
  lock and do not re-lock; the m5 stage walls therefore measure concurrent
  suite wall, while per-script/stage timings retain individual attribution.
  Todo 091 adds `--list` (lock-free stage/tier listing), `--tier fast|full`/
  `--fast`, `--skip-logic`, `--skip-host`, and additive JSON fields `tier`/
  `selected_count`/`skipped_stages`; `test-gate.mjs` runs full host/logic
  itself and invokes `m5/check.mjs --skip-logic --skip-host` so those two
  stages are explicitly replaced, not silently skipped; existing
  `--skip-oracle`/`--skip-real`/`--with-workflow`/`--skip-workflow` semantics
  and stages are unchanged.
- `workflow-host.sh` — deterministic headless Weston M5 combined workflow
  (attention/quick actions/diff/host prompt/Dir ops+marks+reveal, live watcher,
  restore/reattach, plus current host refresh: file-prompt completion/recents,
  interactive same-pane replace, Dir e/o next-pane/horizontal, command
  names/surface filtering, syntax status/fallback/--no-syntax, profile config,
  shell/compile output, clipboard/kill-ring, save-as/revert-buffer;
  integrated evidence below).
- `preflight.mjs` — Docker/Podman/socket + opencode version/provider-auth
  blocker detector (stat-only config checks, env presence only; never reads/
  prints credential values). Prints JSON; `--require-ready` exits 1 while
  blocked.
- `blockers.md` — exact blocker evidence, local opencode v2.4.4 substitute
  path, and host unblock checklist.

## Commands

```sh
# performance regression (5 runs each cold/warm/restore; writes out/m5/perf.json)
node m5/perf.mjs

# environment blockers JSON (no secret reads/prints)
node m5/preflight.mjs
node m5/preflight.mjs --require-ready   # exits 1 while blocked

# full default gate (build + fixture + logic-go test + demos + host check +
# m4 --with-real + contracts + oracle static fixture validation + perf +
# workflow when merged)
node m5/check.mjs
# bounded parallel nested stages (todo 088 defaults: logic --jobs 3, host jobs 3):
HOST_TEST_JOBS=3 TRICH_LOGIC_TEST_JOBS=3 node m5/check.mjs
# serial baseline override:
HOST_TEST_JOBS=1 TRICH_LOGIC_TEST_JOBS=1 node m5/check.mjs
# per-stage timing JSON (path-free trich-m5-check/v1):
node m5/check.mjs --json /tmp/opencode/m5-check-timing.json

# fast iteration
node m5/check.mjs --skip-oracle --skip-real

# post-merge M5-T1/T2/T3 headless Weston combined workflow
./m5/workflow-host.sh
node m5/check.mjs --with-workflow
```

Note: the default `oracle` stage statically validates the committed fixtures
and needs no Electron or generated assets. Only the opt-in `--legacy-oracle`
replay (historical fixture verification/regeneration) needs prepared
`node_modules`/`lib` assets in the checkout.

## Todo 088 phase-2 gate evidence and m5-perf disposition (todo 093)

Date: 2026-12-23. Todo 088 is merged at `de22e2685`; phase-2 evidence is
recorded in `bench/LATENCY.md` ("Todo 088 phase-2 test-runtime
evidence"). All 12 `m5/check` stage rows (build, fixture ×2, logic-go-test,
agent-cli-demo, agent-cli-socket-demo, host-wayland-check, m4-check, contracts,
oracle, m5-perf, m5-workflow), stage order, skip flags and nested heavy-lock
inheritance are unchanged. `check.mjs` defaults nested `TRICH_LOGIC_TEST_JOBS=3`
and `HOST_TEST_JOBS=3` (overrides `HOST_TEST_JOBS=1` / `TRICH_LOGIC_TEST_JOBS=1`
for serial baselines); the host/logic stages share the outer heavy lock and do
not re-lock. No tight wall-clock gate was added; existing budgets and
provenance contracts are preserved.

Observed results:

- 088 default nested full gate:
  `node m5/check.mjs --json /tmp/opencode/088-m5-check.json` —
  **10/11 distinct stages PASS** (12 timing rows) in **223,640 ms** (loadavg
  0.96→1.72); passed stage walls included `logic-go-test` 43,934 ms,
  `host-wayland-check` 123,127 ms, `m4-check` 15,701 ms, `oracle` 20,492 ms,
  `m5-workflow` 11,984 ms; only `m5-perf` failed its warm first-frame budget.
  The failing check was warm `first_frame_ms.median = 21.436 ms > 15 ms`
  (cold 10.7 ms, restore 32.0 ms; all other `m5-perf` budgets passed).
- Standalone `node m5/perf.mjs` after the full gate: warm median
  **10.312 ms**, warm max **25.283 ms > 25 ms** (cold 10.7 / restore 32.0 in
  the full-gate summary), i.e. the marginal budget also fails standalone on
  this shared container depending on load/CPU affinity.
- Committed 086/092 recapture at clean `6f1a8fdae` (post-088 code, shared
  lock, `--host-jobs 2`, outer `taskset -c 0`): **all 12 stage rows PASS**,
  full gate **293,307 ms**; `m5/perf.mjs` **2,086 ms**, warm first frame
  median **7.482 ms** / max **7.818 ms**, cold 12.381 ms, restore 29.593 ms
  (full reattach 184.424 ms) — all budgets PASS
  (`bench/results/m5-perf-current.json`). The 086 note also records
  an unpinned standalone run at loadavg ~1.05 reporting warm 22.128 ms > 15 ms.
- `HOST_TEST_JOBS=1 TRICH_LOGIC_TEST_JOBS=1` comparison: `m5/perf.mjs` is
  spawned by `check.mjs` after the nested logic/host runs have exited, via
  `runCmd`/`baseEnv()` without `HOST_TEST_JOBS`/`TRICH_LOGIC_TEST_JOBS`, and
  `perf.mjs` does not read those variables; the perf stage is therefore
  independent of the nested job settings and the same warm-budget variance is
  reproduced standalone (above). No `m5/{check,perf}.mjs` test-only timing or
  cleanup bug was found: `perf.mjs` stops its warm pool and removes its
  `trich-m5-perf-*` temp root in `finally`; `check.mjs` removes its
  `trich-m5-check-*` root in `finally`; no stray westons/services/temp dirs
  were attributable to 088's default nested concurrency.

Disposition: treat the 088 full-gate `m5-perf` failure as **pre-existing
container/shared-host warm first-frame variance and CPU-affinity sensitivity**
  (`TRICH_M5_PERF_AFFINITY=0,4` optionally pins only the Linux m5-perf stage to
  one physical core's SMT siblings and is recorded by capture metadata; the
  budget values are unchanged)
(the same merged 088 tree passes all 12 stages in the committed `6f1a8fdae`
pinned capture and all other stages/assertions pass), not a regression from
088's default nested concurrency or shared-Weston cleanup. No budget or
assertion was weakened and `m5/{check,perf}.mjs` were left untouched. Follow-up
for the next full-gate run: capture in a quiet window or with the documented
CPU-0 pin so the existing marginal ≤15 ms warm median / ≤25 ms max budget has
its normal margin; any change to that budget/protocol is a lead/owner decision
for a later card.

## Evidence (2026-12-20, this container)

### Fixture load against the current Go service

Command: `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
then a `ContextSession` stdio service with `--opencode-fixture
m5/fixtures/m5-cockpit.events.jsonl` (`hello` + `view`). This is
also stage `fixture` in `m5/check.mjs`.

Result PASS:

```json
{
  "ok": true,
  "seq": 37,
  "views": [
    { "id": "view-0", "kind": "external-stream", "surface": "code-session", "title": "Code: Fix parser" },
    { "id": "view-1", "kind": "external-stream", "surface": "code-subagent", "title": "Task: scan tests (explore agent)" }
  ],
  "main": {
    "lane": "main", "status": "busy", "prompt": "Fix the parser bug and tune the formatter",
    "patch": { "id": "call_patch", "status": "completed", "path": "parser.go", "line": 2,
               "diff_lines": 11, "add": 3, "del": 2, "context": 6 },
    "tool_error": { "id": "call_error", "status": "error", "path": "parser.go", "line": 9,
                    "error": "target snippet not found" },
    "pending_permission": "perm_1", "pending_question": "form_1"
  },
  "sub": { "lane": "subagent", "parent": "ses_main", "status": "done",
           "tool_error": { "id": "call_sub_err", "status": "error",
                           "path": "tests/missing_test.go",
                           "error": "file not found: tests/missing_test.go" } }
}
```

`domain.attention` reports sessions waiting on the user: pending
permission/question entries, stopped tool-error/error entries, and ready
main-session turn ends (focusing/selecting clears only a plain ready item);
recovered tool errors stay transcript rows only.

### Performance (`node m5/perf.mjs`, 5 runs each, medians in ms)

Output written to `out/m5/perf.json` (`pass: true`, all
`budget_checks` pass). Latest run:

| Mode | first frame median (max) | usable agent context | open/edit/save file | full reattach |
| --- | ---: | ---: | ---: | ---: |
| cold | **10.073** (14.157) | **11.633** | **3.933** | — |
| warm | **7.225** (7.671) | **8.582** | **3.492** | — |
| restore | **12.259** (40.215) | **193.663** | **6.600** | **190.240** |

Budgets enforced (D9/D12 separate): cold/restore first frame <=100 ms median;
warm first frame <=15 ms median and <=25 ms max; usable agent context
<=2000 ms; open/edit/save <=500 ms; restore full reattach <=2000 ms (restore
includes the deliberate 150 ms fixture reattach delay).

Run-to-run variation on this shared container: earlier standalone run medians
cold 6.847 / warm 4.970 / restore 6.945 (full reattach 170.433); a full-gate
run in the staged root measured cold 11.835 / warm 8.826 / restore 12.504
(full reattach 192.230) with all budgets still passing. Cold/warm/restore are
always reported separately; warm wins never hide cold/restore.

### `node m5/check.mjs` gate

Direct on this worktree with `--skip-oracle` (m4 `--with-real` included):
**PASS all runnable stages in 39020 ms**:

- build (logic-go + host-wayland): PASS
- fixture: PASS
- logic-go test (all stages): PASS
- agent-cli demo + socket-demo: PASS
- host-wayland check: PASS (`test: ALL PASS`)
- m4 check `--with-real`: PASS — combined headless Weston, mock v2 HTTP/SSE,
  M4 metrics (cold 6.935 / warm 6.865 / restore 9.463 first frame; full reattach
  194.040), real local opencode **v2.4.4** smoke PASS (auth/discovery/SSE/
  prompt/steer/interrupt/form/permission/restore/reattach/history/secret
  non-leak; reported gaps: real provider tool/diff and Docker container)
- contracts: PASS — Go `open-edit-save` + `trich-contract.mjs check` on
  scenario/state/frame/trace + `replay` stub PASS
- m5-perf: PASS all budgets
- m5-workflow: SKIP — `hello capabilities lack dir-watch (M5-T1)` (expected
  pre-merge)

Full default run (oracle included) in staged root with prepared main
`node_modules`/`lib` symlinked (JS unchanged on this branch; no main edits):
**PASS all runnable stages in 54328 ms**:

- oracle `--repeat 2`: `PASS open-edit-save (2 runs)`, `PASS open-file-prompt
  (2 runs)`, `PASS search-forward (2 runs)` -> `3 passed, 0 failed`
- m4 `--with-real`: PASS (real opencode v2.4.4)
- all build/fixture/logic-go/agent-cli/host/contracts/perf stages: PASS
- m5-workflow: SKIP (pre-merge)

Direct oracle repeat-2 evidence on current JS (staged root): `== 3 passed, 0
failed`.

### Preflight blockers

`node m5/preflight.mjs` -> `blocked: true`,
`blocker_ids: ["container-runtime", "provider-auth"]`:

- No `docker`/`podman` binary; `/var/run/docker.sock`, `/run/docker.sock`,
  `/run/podman/podman.sock` all absent; `DOCKER_HOST` unset.
- Host provider config files stat-only present
  (`/home/matt/.local/share/opencode/auth.json` mode 600, 698 bytes;
  `/home/matt/.config/opencode/opencode.json` mode 664, 1506 bytes) but no
  provider API-key env names present, so isolated `opencode serve` (private
  HOME/XDG) has no provider auth; no credential contents were read.
- Local substitute available: `/usr/local/bin/opencode` = `opencode v2.4.4`;
  `node m4/real-smoke.mjs` is the live validation path.
- Full evidence and host unblock checklist: `blockers.md`.

### `m5/workflow-host.sh`

Integration fix `0f5e0cc07` corrected phase-1 Dir navigation to `dir reveal
sub` + `dir up` (service `dir enter` operates on the selected row; `reveal`
takes a workspace-relative path) and made surface `open-file` prefer the last
non-error path-bearing tool part. On the merged tip the workflow PASSES all
phases under private headless Weston (~3.5 s): attention/quick permission+
question/diff/host prompt open-file create/edit/save/Dir ops+marks+reveal/split;
live watcher create/delete without explicit refresh (`invalidation=watch`,
marks preserved); restore-save Dir marks/Code refs/layout, delayed restart,
pending first frame, async Code/subagent reattach + attention, post-attach
steer/edit/save, PPM and token non-leak.

## Integrated M5 evidence (2026-12-20, merged main)

- `make -C logic-go test`: **37/37 stages PASS** (`dir-check.mjs`,
  `code-ux-check.mjs`; all M3/M4 stages unchanged).
- `make -C host-wayland check`: **ALL PASS** incl M5 attention/diff/
  quick actions/host prompts/keymap, Dir ops/marks/reveal/Dir keys `n`/`p`/`F`, live watcher
  create/delete PPM evidence.
- `./m5/workflow-host.sh`: **PASS all 3 phases** (~3.5 s).
- `node m5/check.mjs --with-workflow` in canonical checkout:
  **PASS all runnable stages in 83.8 s** — build, fixture, logic-go 37 stages,
  agent-cli demos, host check, m4 `--with-real` (real local opencode v2.4.4),
  contracts check+replay, oracle repeat 2 (3/3 x2), m5 perf, m5 workflow. (A
  linked worktree without prepared `lib`/`node_modules` hits Electron startup
  timeout in the oracle stage; canonical checkout has them.)
- `m5/perf.mjs` 5-run medians (ms; all budgets PASS): canonical full-gate run
  cold first-frame **8.4** / usable agent **10.0** / open-edit-save **3.1**;
  warm **6.4 / 7.5 / 2.8**; restore first-frame **8.4** / full reattach
  **179.5** / usable **181.4** / open-edit **8.8**. (Earlier standalone run:
  cold 7.3/8.2/2.3, warm 5.3/6.3/2.4, restore 6.8/171.8/173.2/2.9.)
- Lead integration fixes with regression coverage: surface open-file prefers
  non-error tool part; symlink-parent escape rejected by `open-file create`
  (`code-ux-check.mjs`); workflow Dir reveal/up.
- Real-display runner (host daemon started by owner, scale 2): render PASS ready
  31.5 ms; both v0 scenarios PASS with contracts after M5 merge. Interactive
  owner real-seat/touch/frameless/mixed-DPI checks remain pending.

### M6 follow-through final gate (2026-12-20, merged main)

- `node m5/check.mjs --with-workflow --skip-oracle`: **PASS all
  runnable stages in 97.5 s** — build, fixture, logic-go 32/32 stages,
  agent-cli demo/socket, host-wayland check (incl M6 question/row/session/
  attention headless Weston sections), m4 `--with-real` (real local opencode
  v2.4.4), contracts, m5 perf, m5 workflow; canonical status unchanged
  (pre-existing untracked `infra-output` only).
- `node oracle/run.mjs --repeat 2` in prepared worktree: **3 passed
  (2 runs each), 0 failed**.
- `node m5/container-launch-check.mjs`: **PASS** (fake docker+
  podman runtime, auth/summary/stop/keep/cleanup/refusals, secret non-leak,
  1.9 s).
- M6 row-restore check, watcher-marks check, fidelity check, path-access
  (todo 075; formerly confinement), HTTP edge, validator check and all
  M5/M3/M4 checks are included in the 32-stage logic-go gate.

### Containerized opencode launcher (M5-T8 prep for M5-T5)

`node m5/container-launch-check.mjs` — fake `docker`/`podman`
runtime test PASS (~1.9 s): auto runtime/refusal, loopback-only published port,
workspace + isolated state mounts, 0600 env/password/log files, secrets never in
argv/summary/log, Basic-auth `/api/info` wait, default image entrypoint with no
`--entrypoint`/`--init` double init, `--stop`/`--kill`/`--keep`/cleanup.
`m5/container-launch.mjs` + `m5/container-launch.md` document the owner usage
and security bounds. Real Docker/Podman + provider-backed live tool/diff
validation remains M5-T5 owner/host blocked; this does not claim it ran.

### Owner real-display helper (M5-T6)

Run on the host's g/h Wayland session (requires `WAYLAND_DISPLAY` and
`XDG_RUNTIME_DIR`; never starts headless Weston itself):

```sh
./m5/owner-live.sh
```

It drives the M5 fixture through attention/quick permission+question/diff/
host-prompt/Dir ops+marks+reveal, live watcher external create/delete without
refresh, and restore/reattach; logs, PPMs and evidence default to
`out/m5-owner-live` (`TRICH_M5_OWNER_OUT` override). Verified under
private headless Weston at scale 1 and 2 (pre-M7-T5); interactive
seat/touch/frameless/mixed-DPI checks remain owner-manual.

M7-T11 refresh (headless verification only, not an owner real-display rerun):
`m5/owner-live.sh` phase 2 and `m5/workflow-host.sh` phase 2 now send Electron
Dir keys `n`/`p` (`dir move` delta `1`/`-1`) instead of the removed legacy
move keys, matching M7-T5's host Dir keymap alignment (`n`/`p` move, `F`
filter, marks `m`/`u`/`U`/`t`, `s n`/`s s` sort, `^`/`g`, `+`/`r`/`c`/`d`/`T`
prompts) and M7-T6's service Dir time/direction sort values (host `s t` wiring
is M7-T10). Both scripts were re-run PASS under private headless Weston at
scale 1; the real-display owner rerun remains pending.

## Verification commands

After any future M5 change, run:

```sh
node m5/check.mjs --with-workflow
# or directly:
./m5/workflow-host.sh
```

What `workflow-host.sh` verifies then (all written to the cards' interfaces):

- **M5-T2 Code/attention/diff**: `attention list/next/prev/focus`, permission
  `perm_1` + question `form_1` quick actions (`code-answer`/`code-cancel-
  question`), `domain.attention` reduction 2 -> 0 (recovered tool errors are
  transcript rows only), main-view attention focus, diff open-file action
  `parser.go:2` and `code-open` jump, `open-file-new` create; `m5/fixtures`
  multi-hunk diff/tool-error data.
- **M5-T3 host cockpit**: `service_domain attention=...`, listing
  `marks=... invalidation=...`, `info host_prompt` open-file prompt create/
  edit/save (`C-x C-f`, text, Enter), interactive Dir keys `n`/`p` (Electron
  keymap per M7-T5; plus `F` filter, marks `m`/`u`/`U`/`t`, `s n`/`s s`
  sort, `Enter`/`e`/`o`, `^`/`g` and prompts), `open-file-new`,
  attention/Code/Dir script commands, PPM ink checks.
- **M5-T1 Dir/watcher**: `--dir-watch-interval 50`, `dir` create/mkdir/rename/
  copy/delete/mark/reveal, external create+delete reflected by watcher with
  no explicit `dir refresh` (`invalidation.mode:"watch"`, revision increments,
  marks preserved), restore-save/reload of marks/listing/layout.
- **Restore/reattach**: restore-save of Dir marks/Code refs/2-pane split
  layout, restart with delayed fixture reattach, pending first frame
  (`reattach=pending`, restored marks/layout/buffer), async Code/subagent
  attached + attention restored, post-attach attention/steer/edit/save, token
  non-leak, restore mode `0600`.
- **Current host refresh (phase 4/5)**: `host_prompt_suggest`/`completion`/
  `recent` + `open recent` prompt logs, interactive `C-x C-f` and Dir `e`/`o`
  `replace:true` same-pane opens, Dir `o` single-pane horizontal split and
  multi-pane next-pane focus, new command names/modes and editable surface
  filter, `host_syntax` tree-sitter/fallback/`--no-syntax` state + PPM change,
  profile config summary/bindings/places with secret non-leak, shell/compile
  output views, clipboard/kill-ring copy/paste/set/clear + redaction, save-as
  and dirty revert-buffer, and token non-leak across logs/workspace/PPMs.
- **Follow-up host refresh (phase 6)**: `run-line`/`run-code`/`run-region`
  output views (`Shell: <command>` title + exit=0/exit=7, no command text in
  window requests), compile diagnostic navigation with key `n` / script
  `output-error next|prev` opening files at line/col with `replace:true` and
  skipping missing paths, indent line/region + unindent, comment/uncomment
  region roundtrip, trailing-whitespace CRLF preservation, profile CLI
  `profiles --json` safe mode/symlink diagnostics, read-only `doctor` profile
  counts/mounts with no secret leak or writes, non-editable/read-only context
  safety, PPM ink/change checks, and token/env/profile secret non-leak. Existing
  phases 1-5 and canonical contracts/v0 checks are unchanged.

`m5/check.mjs` auto-detects `dir-watch` + implemented `attention` and runs the
workflow automatically at the integrated tip (or force with `--with-workflow`).

### Host surface refresh (2026-12-20, merged main)

Refreshed `m5/workflow-host.sh`, `m5/owner-live.sh`, `m4/combined-host.sh`,
`m4/owner-live.sh`, and captured `m4/transcripts/combined-host.log` against the
merged host changes (open replace, Dir `o` split/next-pane, tree-sitter syntax,
shell/compile, clipboard, prompt completion/recents, profile config,
save-as/revert). Existing phases and canonical contracts/v0 checks are
unchanged; stale prompt assertions now require `replace:true` and suggestion
logs, and focused regression assertions cover the new surfaces above.

- `./m5/workflow-host.sh`: **PASS all phases** (phase1-3 original
  coverage + phase4-5 host refresh) under private headless Weston.
- `node m4/check.mjs --with-real`: **PASS** (combined-host phase
  1-5, mock v2 HTTP/SSE, 5-run metrics, real local opencode v2.4.4 smoke).
- `./m5/owner-live.sh` and `./m4/owner-live.sh`:
  **PASS under private headless Weston**; real host display/seat dogfood still
  requires the owner (environmental skip, no real display in container).
- `node m5/container-launch-check.mjs`: **PASS** (fake docker+podman
  runtime, secrets/auth/cleanup checks); real Docker/Podman + provider-backed
  live tool/diff remain environment-blocked as documented in `blockers.md`.

## Known limitations / blockers / next

- Real Docker/Podman container orchestration and provider-backed live tool/
  diff events remain blocked in this container (see `blockers.md` / M5-T5);
  deterministic fixture + mock v2 HTTP/SSE + real local opencode v2.4.4
  process cover adapter/event semantics.
- Owner next: try M5 host keys/prompts/Dir watcher/dogfood helper on the real
  g/h display (`m4/owner-live.sh`, `m5/owner-live.sh` once merged); on a host
  with Docker/Podman + isolated provider auth run
  `node m5/preflight.mjs --require-ready` and the M5-T5 checklist in
  `blockers.md`.
