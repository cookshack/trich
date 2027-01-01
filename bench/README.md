# Benchmarks

Performance claims are measured and compared with `bench/bench.mjs`
and reported **separately** for each metric (D9). Never report a warm start as a
cold start.

## Metrics protocol

| Metric | Definition | How it is measured |
| --- | --- | --- |
| **cold** | exec → first frame presented (or renderer `Ready!` for Electron), fresh process, no warm template | `startup --target electron-bred` or `startup --target native`; marker line time from spawn; isolated process per run |
| **warm** | start from a per-version warm template/worker (M3). For the Go context service (M3-T4) the official boundary is: pre-spawned idle version-keyed standby already in the pool → send `activate` on a pre-connected pool control connection → pool handoff + fresh isolated context setup (runtime dir/token/socket/workspace/state) + context socket connect + `hello` + first `view` response; caller startup/preconnect/teardown excluded. `warm-check.mjs` measures this together with cold/restore separately. | `startup --target native-warm -- <command...>` for a marker-based candidate; `node logic-go/warm-check.mjs logic-go/.build/trich-service` for the M3-T4 cold/warm/restore medians + cold stage breakdown + memory/idle-CPU/host-load/cleanup checks |
| **restore** | cold or warm start plus session restore and agent/opencode reattach (M3) | `startup --target native-restore -- <command...>` or `run --marker ...`; report restored-frame time separately from full reattach time |
| **launcher startup** | spawn → first host `stage ready` through the daily `bin/trich` entry point; cold, warm/reuse, and restore reported separately from direct host startup (D9) | `launcher` (or `startup --target launcher-{cold,warm,restore}`); isolated temp runtime/work/profile dirs, headless Weston unless `--use-display`, `TRICH_NATIVE_TIMING=1` per-stage deltas, host load metadata, token-absence assertion |
| **loop** | rebuild/test wall time and CPU for host and logic layers | `loop --name NAME -- <build/test command>`; warmup + N measured runs; reports wall, CPU, peak RSS |
| **host load** | host CPU/RSS while 3 synthetic parallel compile/test jobs run | `host-load`; 3 nice-10 Node CPU/memory jobs in parallel, default 2 s, caps at 8 jobs; samples `/proc/stat`, `loadavg`, and aggregate job-tree RSS |
| **interactive latency** | real key/text/Dir/scroll event → service round trip → render → commit → frame callback, measured separately (not a startup/restore budget) | `latency.mjs` drives `--latency-bench` through the host event loop and reads `--latency-samples` JSONL (`queue_ms`, `svc_rtt_ms`, `svc_view_ms`, `redraw_wait_ms`, `frame_wait_ms`, `render_ms`, `commit_ms`, `input_to_commit_ms`, `input_to_frame_ms`, `commit_to_frame_ms`); headless Weston default 2000×1200 logical @ scale 2 (4000×2400 buffer) |
| **build loop gate** | temp-snapshot incremental host module / Go service rebuild, no-op host make, informational clean builds | `build-loop.mjs` (D12: warmup 1 + median of 3 after 1 warmup, actual default commands/flags, `--json`) |

Every invocation records machine/date/environment context in `meta` (host,
kernel, CPU model/count, memory, loadavg, Node/Electron, display state, git head
and clean/dirty state). Every series reports median/min/max for each metric.

### Measurement details and limitations

- **Process tree tracking**: the benchmarked command is spawned in its own
  process group (`detached: true`). Each `--sample-ms` tick scans `/proc`, walks
  the process group and descendants, sums RSS, and records per-pid
  `utime+stime` ticks (100 Hz). `cpuMs` is the sum of the last-seen ticks for
  every pid in the tree; `peakRssBytes` is the peak summed live RSS observed at a
  sample. These are sampled approximations, not kernel cgroup accounting.
- **Very short processes**: `/bin/true` (the trivial baseline) finishes between
  samples, so its CPU/RSS read as 0; use its wall time as the spawn noise floor.
- **Marker stop**: startup/stop-on runs kill the process group with `SIGKILL` as
  soon as the marker line arrives, so teardown does not inflate the run. Timeout
  sends `SIGTERM`, then `SIGKILL` after 300 ms. The primary startup metric is
  `markerMs` (exec → marker), not the `wallMs` including teardown.
- **Electron cold baseline**: runs `node_modules/electron/dist/electron <repo>`
  directly with an isolated temporary `XDG_CONFIG_HOME` (one warmup run builds
  the profile/dependency-check cache, then N measured runs) and a fresh
  `XDG_RUNTIME_DIR` per run; temp directories are removed. `TRICH_TRACE=1` makes
  the renderer print `yell: Ready!`, which stops the run. First-ever profile
  `check-modules` work is excluded as warmup. On a machine with no
  `DISPLAY`/`WAYLAND_DISPLAY`, the CLI adds `--no-sandbox
  --ozone-platform=headless --disable-gpu --disable-dev-shm-usage
  --disable-software-rasterizer` and loads `electron-headless-argv.cjs` through
  `NODE_OPTIONS=--require` so Chromium sees the flags while Trich's Commander
  parser does not reject them. On a host with a display, normal Electron args
  (plus optional `TRICH_BENCH_ARGS`) are used. Headless container numbers are
  valid for relative regression tracking; absolute numbers on a real X/Wayland
  daily-driver host will differ.
- **Blocked presets**: if the native binary (M0-T3) or M3 warm/restore
  implementation is absent, the CLI reports `status: "blocked"` with the paths
  checked or the missing feature; it never invents a number. Exit codes: `0` ok,
  `1` failed, `2` blocked.
- **Contention control**: repetitions within one invocation run sequentially;
  host-load defaults to 3 jobs × 2 s at nice 10 (capped at 8 jobs); nice is
  applied best-effort with `setpriority`; each run has a timeout and process
  group cleanup. Do not run multiple benchmark invocations concurrently, and do
  not run baseline while another heavy build/agent job is active. The synthetic
  host-load jobs are: Node spinning an integer loop for `duration-ms` while
  allocating up to 256 × 128 KiB arrays (about 32 MiB each).

## Commands

Reproduce the committed baseline (one command, about 6 s on this 8-CPU host):

```
node bench/bench.mjs baseline --json bench/results/baseline.json
```

Individual targets and hooks:

```
# Electron Bred cold startup (warmup 1, 5 measured runs)
node bench/bench.mjs startup --target electron-bred --runs 5 --warmup 1   # external TRICH_ELECTRON_ROOT / ~/src/bred

# Trivial process noise floor
node bench/bench.mjs startup --target trivial --runs 10

# Native cold hook (`--bin`, TRICH_NATIVE_BIN, or auto-detected; tries
# host-wayland/trich-host first, then the M0-T3 spike. Default marker accepts
# both `READY` and the direct-Wayland host's `stage ready ` line.)
node bench/bench.mjs startup --target native --runs 5 --warmup 1
node bench/bench.mjs startup --target native --bin host-wayland/trich-host --runs 5 --warmup 1

# Warm/restore hooks (M3; pass the candidate command after --)
node bench/bench.mjs startup --target native-warm --runs 5 -- <command...>
node bench/bench.mjs startup --target native-restore --runs 5 -- <command...>

# M3-T4 Go context service cold/warm/restore benchmark + checks (5 runs each;
# separate boundaries per D9, cold stage breakdown, pool/standby memory/idle/
# 3-job load and cleanup/no-leak assertions)
node logic-go/warm-check.mjs logic-go/.build/trich-service

# Launcher end-to-end startup (daily trich path; runs launcher-cold,
# launcher-warm, launcher-restore and direct-host separately; 5 runs + 1 warmup).
# Run from a clean checkout of the merged commit to record, so meta.gitHead is
# that reachable commit and meta.gitStatus is clean.
node bench/bench.mjs launcher --runs 5 --warmup 1 \
  --json /tmp/opencode/launcher-current.json
# Copy a regular non-symlink init fixture (init.mjs, or init.json when FILE
# ends in .json) into the isolated profile dir as 0600 before launcher runs
node bench/bench.mjs launcher --runs 5 --warmup 1 \
  --profile-init /tmp/fixture/init.json --profile-init-label owner-declarative \
  --json /tmp/opencode/launcher-init.json
# Launcher/profile-init startup before/after (synthetic owner-shape legacy and
# equivalent declarative + large fixtures; see INIT-CONFIG.md for exact baseline
# git-archive command); metadata records variant/bytes/sha256/basename only
node bench/init-config-startup.mjs --runs 5 --warmup 1 \
  --components-runs 5 --launcher-label go-launcher-085 \
  --json /tmp/opencode/init-config-startup-after.json
# Validate historical launcher-029 artifacts and new init-config artifacts
# (clean reachable provenance, fixture shape/parity/warnings/zero-write,
# measured harness code, path/token/typed-text audit)
node bench/check-launcher-provenance.mjs
# Validate the committed build-loop artifacts' clean provenance, anchor/root
# reporting, unchanged D12 gates, and path/token-free measured commands
node bench/check-build-provenance.mjs
# Measure another launcher variant (recorded as config.launcher.variant and meta.launcherVariant)
node bench/bench.mjs launcher --runs 5 --warmup 1 \
  --launcher /path/to/bin/trich --launcher-label baseline-5df10771c \
  --json /tmp/launcher-baseline.json
# Real inherited Wayland seat instead of headless Weston
node bench/bench.mjs launcher --runs 5 --warmup 1 --use-display

# Generic command with a trace marker (markerMs is first match; stop-on kills at match)
node bench/bench.mjs run --name custom --runs 5 --marker '^READY' --stop-on '^READY' -- <command...>

# Rebuild/test loop
node bench/bench.mjs loop --name native-check --runs 3 --warmup 1 -- <build/test command...>

# Host load under 3 parallel synthetic jobs
node bench/bench.mjs host-load --jobs 3 --duration-ms 2000 --trials 1

# Built-in top/monitor evidence (todo 064; default interval, idle CPU/RSS,
# update/frame cost, editor RTT with top open, sampling under parallel load)
node bench/top-bench.mjs --runs 2 --json bench/results/top-bench.json

# Existing JS check reference only (not a native-layer budget target)
node bench/bench.mjs loop --name ref-js-check --runs 1 --warmup 0 -- npm run check
```

Common options: `--runs`, `--warmup`, `--timeout`, `--nice`, `--sample-ms`,
`--marker`, `--stop-on`, `--json PATH`, `--verbose`, `--keep-temp` (startup
Electron debugging), `--launcher PATH`, `--launcher-label TEXT` (launcher
provenance recorded in results), `--profile-init FILE` /
`--profile-init-label TEXT` (launcher/init fixture; path-free
variant/kind/basename/bytes/sha256 recorded), `--hold-host` (opt-in
transient payload capture; omits host `--exit-after-ready` so the killed run
leaves `profile-config.json` for summary). Launcher results record
commit/status in `meta` and variant/path in `config`, keep tool paths
repo-relative, record safe warning codes/profile-store write flags, and redact
the runtime token over the entire result before writing JSON. Run
`node bench/bench.mjs --help` for usage.

## Results and budgets

- `results/baseline.json` — committed baseline from the baseline command
  (machine/date/environment context included).
- `results/reference-js-check.json` — optional reference measurement of the
  existing Electron JS repo check loop (not a native budget target).
- `BASELINE.md` — human-readable summary, context, measured numbers, and
  blocked measurements.
- `PROPOSED-BUDGETS.md` — proposed M1/M3 budgets derived from the baseline for
  owner approval (to be copied into `DECISIONS.md` Q1 / `STATUS.md` by the
  lead), plus owner-ratified 2026-12-23 D9 Go/declarative launcher/init budgets
  (opt-in tracking; revisit after 048 and phase-3 089–091).
- `LATENCY.md` — interactive latency + 5k-Dir + Code-streaming cockpit baseline
  report, contributor ranking for 010/011/012/025, proposed interactive budgets,
  and the owner real-display recipe.
- `results/latency-baseline.json` — committed interactive baseline digest
  (`trich-interactive-latency/v1`, `--repeat 2`: commit, mode, geometry,
  p50/p95/p99/max, sample counts, service CPU/RSS, conflicts, structural
  checks).
- `results/build-loop-baseline.json` — committed D12 build-loop baseline JSON
  (and `results/build-loop-baseline-run2.json` for the repeated run under
  shared-host load spikes).
- `results/top-bench.json` — committed todo 064 top/monitor benchmark
  (`trich-top-bench/v1`, clean capture at task-branch commit `67e7e2f` atop
  main `1f6498e` on 2026-12-25, headless Weston 1024×640@1, deterministic
  120-process procfs fixture, 2 runs; loadavg `0.61/0.86/1.37` →
  `0.66/0.86/1.35`; separate metrics: idle default-interval service CPU 1.25%
  p50 / RSS 15.48 MiB, host CPU 0.31% / RSS 16.52 MiB; top `c` update service
  total 10.27 ms / render 3.22 ms / commit 0.013 ms / input→frame 26.27 ms;
  editor typing RTT with top split open 7.56 ms service / 4.27 ms render /
  34.94 ms input→frame; sampling under 3 parallel nice-10 jobs 3 samples per
  3.2 s window, 0 skipped, 6 ms last scan p50, service CPU 0.63%, RSS
  14.30 MiB; aggregate counts/timings only, no process
  rows/PIDs/comm/cmdline/paths/tokens/secrets). Validated by
  `check-perf-provenance.mjs` path/token/typed-text audit.
- `results/render-hotpath-010.json` / `render-hotpath-010.md` — todo 010
  post-change build-loop/latency/parity measurements and cache bounds.
- `results/latency-current.json` — compact interactive latency digest
  (`trich-interactive-latency-digest/v1`, `--repeat 2`, all 23 scenarios PASS,
  per-input/action-group metrics, queue/conflict/retry counters, service
  CPU/RSS, machine/load/geometry meta; no typed text/paths; `meta.harnessArgs`
  output paths sanitized). This is the forward baseline for `perf-gate.mjs`
  (clean recapture at reachable `e828ff0e2` on 2026-12-23: 23/23 scenarios
  PASS ×2, elapsed 77758.3 ms; loadavg `2.44/3.15/2.29` → `2.40/2.97/2.30`;
  full numbers in `LATENCY.md`).
- `results/build-loop-current.json` — forward build-loop result
  (`trich-build-loop/v1`, recaptured clean at reachable `e828ff0e2` on
  2026-12-23; host incremental 1940/1900 ms and gated Go anchor
  `internal/opencodehttp/opencode_http.go` incremental 1740/2590 ms median wall/CPU,
  both PASS; informational root service package `views.go` incremental
  8780/15090 ms median wall/CPU (reported on every run, above the
  D12 reference gate and not gated); no-op PASS; informational clean
  host/syntax builds 22840/31510 ms; default flags captured, path-free
  commands, clean provenance with loadavg `1.24/1.74/2.07` →
  `5.00/2.51/2.27`. On this shared 800MHz host the capture ran pinned to SMT
  siblings `0,4` so the unchanged 2000ms host gate was not crossed by migration
  noise; the artifact schema does not record build-loop affinity).
- `results/build-loop-032.json` — clean todo 032/057/082/033/086 post-split
  build-loop evidence (`trich-build-loop/v1`; explicit adapter anchor plus
  measured post-split root `views.go` timings, path-free commands, clean
  provenance; saved from the same clean capture as `build-loop-current.json`;
  validated by `check-build-provenance.mjs` together with the forward
  artifact). Historical `build-loop-baseline*.json` and
  `render-hotpath-010-buildloop.json` remain pre-032 historical measurements
  with their original pre-split/dirty provenance and are not forward artifacts.
- `results/host-tests-current.json` — green-main full host-suite timing
  baseline (`trich-host-tests/v1`, recaptured clean by the 2026-12-23 routine
  capture at reachable `e828ff0e2` via runner `--with-toplevel --json` with
  `HOST_TEST_JOBS=2`, outer affinity `0-7` and `TRICH_M5_PERF_AFFINITY=0,4`:
  68 feature + 5 top-level scripts PASS, 73 selected, `total_wall_ms`
  113464 ms, `meta.cpuAffinity="0-7"`, `meta.perfAffinity="0,4"`, loadavg
  `0.90/1.02/1.32` → `2.79/3.24/2.31`, additive
  `kind`/`with_toplevel`/`feature_selected`/`toplevel_selected` fields).
- `results/test-suite-current.json` — green-main combined host/top-level,
  logic-go and m5 wall-time summary (`trich-test-suite/v1`, recaptured clean by
  the 2026-12-23 routine capture at reachable `e828ff0e2`; `ok: 1`, no
  failures; host feature scripts 161431 ms cumulative, top-level 41128 ms
  (`test-editops-legacy.sh` + `test-editops-windowed.sh` 29136 ms),
  full-check equivalent 202559 ms, `logic-go/test.sh` 58564 ms,
  `m5/perf.mjs` 2371 ms, `m5/check.mjs` 222409 ms; all 12 m5/check stages
  PASS; additive `top_level_scripts` (5), `logic_go_stages` (54, from
  `logic-go/test.sh --json`), `m5_check_stages` (12 including skipped,
  `wall_ms`), `logic_go_stage_count`, `slowest` summaries, `timing_schema`, and
  `meta.capture_mode`/`host_jobs`/`cpuAffinity`/`perfAffinity` timing schema).
- `results/m5-perf-current.json` — green-main `m5/perf.mjs` result copied by
  the same routine capture at `e828ff0e2` (cold/warm/restore all PASS: cold
  first frame 36.191 ms median/37.849 max, warm 11.525 ms/11.904 max, restore
  40.549 ms/45.489 max median; full reattach 198.998 ms median/202.446 max;
  `meta.perfAffinity="0,4"` records the optional single-physical-core
  environment pin for this CPU-affinity-sensitive stage).
- `results/test-gate-fast-current.json` / `test-gate-full-current.json` — clean
  `e828ff0e2` captures of `test-gate.mjs --fast` (33.105 s wall on the shared
  ~800MHz host, informational target over 30s; lock_wait 84 ms; host 30262 ms /
  logic 14373 ms / m5 1863 ms concurrent; loadavg `2.03/2.88/2.28` →
  `3.55/3.19/2.40`; 65 host + 26 logic + 4 m5) and `--full` with
  `TRICH_M5_PERF_AFFINITY=0,4` (102.148 s wall, lock_wait 84 ms; logic 39206 ms
  + host 74700 ms concurrent, m5 60415 ms overlapped after logic with static
  oracle/perf/m4 quiet tail; loadavg `3.00/3.08/2.38` → `3.83/3.60/2.65`;
  `meta.perfAffinity="0,4"`; 73 host + 54 logic + 9 m5 with 2 replaced). Both
  `ok: 1`, zero failures, coverage parity PASS, and are the opt-in
  `perf-gate.mjs` baselines. Earlier `85928272c` capture: fast 24.747 s /
  full 112.087 s.
- `results/init-config-startup-before.json` / `init-config-startup-after.json`
  and `INIT-CONFIG.md` — todo 086/091 launcher/profile-init startup evidence
  (`trich-init-config-startup/v2`): clean baseline Node launcher at
  `git-archive 6a9050315` (`meta.sourceTree=git-archive-verified`,
  `meta.harnessHead=85928272c`, recaptured by the 091 follow-up) vs Go launcher
  at clean `85928272c`; absent, actual owner-shape legacy `.mjs` (22 go/9 bind/10 keyed
  place), equivalent declarative `init.json`, and 10x large declarative
  fixtures; cold/warm/restore 5 runs + 1 warmup, isolated temp dirs/headless
  Weston, loadavg start/end, stage deltas, first-vs-second persistence,
  owner-ratified D9 budgets (2026-12-23, revisit after 048/phase-3),
  zero-write steady state, payload bytes/counts/warnings, parity/conversion
  and launcher startup components; path/token/typed-text free. Validated by
  `check-launcher-provenance.mjs`.
- `test-suite-capture.mjs` — reproducible green-main capture helper for
  host-tests, test-suite and m5-perf artifacts. Default `--mode routine` runs
  `m5/check.mjs` once under the outer heavy lock with nested timing JSON
  (`HOST_TEST_JSON` from the runner `--with-toplevel`, `TRICH_LOGIC_TEST_JSON`
  from `logic-go/test.sh`) and derives individual top-level/feature/stage
  timings without re-running full host+logic (materially shorter than the old
  ~19 min capture). `--mode isolated` keeps the legacy separate host features,
  top-level, logic-go, m5/perf and m5/check sequence for isolated suite
  numbers. `--host-jobs N` (1-3) forwards bounded runner jobs; sanitizes paths
  in metadata/failure excerpts; not invoked by `make check`. Residual deep
  runtime parallelization/shared Weston/flake work is todo 088.
- `perf-gate.mjs` / `perf-gate-selftest.mjs` — opt-in regression comparator
  and its committed self-test (see below; not invoked by `make check`).
- `check-perf-provenance.mjs` — validates pre-split historical artifacts (see `MIGRATION.md`); every committed forward artifact's
  full clean commit reachable from `main` (or from `HEAD` pre-merge; main after
  integration), loadavg/timestamp, measured harness code match (now including
  `host-wayland/tests/run.sh`, `host-wayland/test-headless.sh`,
  `logic-go/test.sh`, `m4/check.mjs`, `m4/combined-host.sh`, `m5/check.mjs`,
  `m5/perf.mjs`, `m5/workflow-host.sh`, and `oracle/run.mjs`), and audits every
  result JSON for absolute paths, tokens and typed fixture text (not invoked
  by `make check`). It performs provenance/reachability/path-token-typed
  auditing; the additive timing-schema validation lives in
  `perf-gate.mjs`/`perf-gate-selftest.mjs`.
- `results/launcher-029-before.json` / `launcher-029-after.json` and
  `LAUNCHER.md` — historical todo 029 Node-launcher end-to-end
  cold/warm/restore baseline and fast-path measurements (preserved untouched;
  clean-session provenance refreshed by todo 046/056: ordered timestamps; both
  artifacts record clean `meta.gitHead`/`gitStatus` at merged commit
  `89f6584d3` reachable from `main`; `meta.launcherVariant`,
  `config.launcher`, repo-relative tool paths, no tokens; validated by
  `check-launcher-provenance.mjs`, which verifies the recorded commit contains
  the retired Node launcher and predates its 085 Go-wrapper retirement rather
  than requiring today's tree to match the old JS files), per-stage breakdown,
  historical Node budget, and Makefile-derived freshness notes.
- `LATENCY.md` (todo 030 section) — frame-pacing floor before/after table,
  breakdown fields and proposed interactive p95 budgets.

## Interactive latency harness (todo 009)

```
# full matrix, two repeat runs per scenario, committed baseline JSON (~2.5 min)
node bench/latency.mjs baseline --repeat 2 \
  --json bench/results/latency-baseline.json

# list or run a focused subset
node bench/latency.mjs --list
node bench/latency.mjs --only dir-large-watcher-legacy,code-stream-only-legacy --verbose
```

`latency.mjs` builds fixtures under a temp directory (`/tmp/opencode` when
available, else `Os.tmpdir()`): a small Go file, a ~1 MiB Go file, a small dir,
a ~5k-root-entry dir plus nested tree (watcher-active), and a local mock
opencode HTTP/SSE server serving a ~5.2k-row main transcript plus an inactive
subagent tab. Each scenario gets its own headless Weston (default
`--width 2000 --height 1200 --scale 2`, which produces the 4000×2400 shm
buffer), its own Go context service, and per-scenario host logs written to
files. The committed baseline used the default verbose host logs; since todo
010 the harness passes the opt-in `--quiet-log` host flag (suppresses hot
per-frame/update logs and flushes, preserving responses/stage/bench markers and
compact session identity lines), so normal-log vs quiet comparisons should be
reported separately.

Scenarios cover typing bursts and held/repeating keys (`rawkey 30 down` held
past the host repeat delay) on small and ~1 MiB files; Dir moves (`n`/`p`/Down/Up
— current main's Dir bindings; `j`/`k` are shrug no-ops after merged 072) and
`open`/`up`/`back` on small and 5k dirs with watcher active; large-file scroll;
daily cockpit load (streaming `session.text.delta` / `session.reasoning.delta` /
`session.tool.input.delta` while typing in an editable file or moving in Dir,
plus an inactive Code/subagent tab); Code-stream-only; `--no-syntax` and
`--lexical-syntax` attribution; a 1024×640@1 geometry comparison; and
legacy-vs-windowed (`--windowed-view`) for the main scenarios.

Host instrumentation (off by default, additive):

- `--latency-samples PATH` writes compact machine-readable JSONL at exit
  (`kind=latency_meta|frame|input`, schema `trich-latency/v1`). Per input it
  records event kind/source/surface/size-class/mode/watcher/load, `queue_ms`
  (input receive → service send), `svc_rtt_ms` (socket wait + parse),
  `svc_view_ms` (host log/scroll/view update after parse), `svc_total_ms`,
  response→redraw-start wait `redraw_wait_ms` (with the portion blocked by an
  outstanding frame callback in `frame_wait_ms`), `render_ms`, `commit_ms`
  (render end→`wl_surface_commit`), `input_to_commit_ms`, `input_to_frame_ms`
  (frame callback), and `commit_to_frame_ms`; frame lines carry
  render/flush/frame-callback durations and external-update→commit lag
  (`ext_view_to_commit_ms`). Queued inputs are only credited to a frame after
  their own response/view update completes; frame callbacks are matched by
  per-commit frame sequence. It never records
  typed text, file paths, option values, tokens or secrets; `watcher`/`load`
  are boolean flags from `TRICH_LATENCY_WATCHER=1` / `TRICH_LATENCY_LOAD=1`.
- `--latency-bench FILE` runs timed input actions from the real event loop
  (not `present_sync`): `<delay_ms> <text|keyseq|rawkey|dir|finish> ...`; delay
  is from the previous action completion and the event loop keeps real frame
  callback pacing and key-repeat scheduling.
- The harness asserts structural facts only: sample counts match injected
  actions + key-repeat events, `dropped_inputs=0`/`dropped_frames=0`, expected
  mode/geometry, external frames for Code scenarios, two repeat runs pass, and
  no typed text/path strings leak into samples. Timing is informational until
  the lead ratifies gates; do not add wall-clock assertions to `make check`.

### Owner real-display run

The headless Weston numbers measure the host/service path through headless
Weston + pixman but exclude compositor scanout/display variance. On a real
Wayland seat (output configured 2000×1200 logical at scale 2, e.g. a 4000×2400
display at scale 2), build the binaries and reuse the existing display:

```
make -C host-wayland && make -C logic-go build
WAYLAND_DISPLAY=wayland-0 XDG_RUNTIME_DIR=/run/user/$(id -u) \
  node bench/latency.mjs baseline --repeat 2 --use-display \
  --width 2000 --height 1200 --scale 2 --json ~/trich-latency-real.json
```

`--use-display` skips headless Weston and drives the inherited seat; the host's
actual configured width/height/scale/buffer are recorded in each sample meta
(the harness validates actual buffer = width×scale rather than assuming the
requested geometry). Keep the runtime dir short enough for the service Unix
socket (the harness puts its service socket under the temp root).

### Proposed interactive budgets (for lead ratification, not gated)

Proposed in `LATENCY.md` for cards 010/011/012/025: input→commit p95 ≤ 4 ms /
p99 ≤ 8 ms; render p95 ≤ 4 ms; input→frame-callback p95 ≤ one 60 Hz frame
(16.7 ms) / p99 ≤ 25 ms; no dropped or duplicated input; same class for Dir
moves. Cold/warm/restore budgets stay separate and unchanged.

**Current main (todo 028) does not meet these 009 proposals** (every
input-bearing scenario exceeds input→commit/render/input→frame p95 at
4000×2400). They remain recorded above unchanged; the todo 028 section of
`LATENCY.md` lists the violating numbers and proposes a replacement scheme that
separates unavoidable Wayland frame pacing (`commit_to_frame`) from avoidable
host CPU/service work for lead/owner ratification.

## Rebuild-loop check (D12 gate)

```
# run from repo root; exit 0 pass, 1 breach/build failure, 2 bad args
node bench/build-loop.mjs --json bench/results/build-loop-baseline.json
```

It copies `host-wayland`, `slice`, `syntax`, `logic-go` into a temp snapshot
(never touches worktree mtimes), uses the launcher's actual default commands
(`make -C host-wayland`, `make -C logic-go build`) and default flags (no
CFLAGS/OPT override; compiler/commit/commands/flags captured in JSON):

- warmup 1 then median of 3 after 1 warmup (D12): host changed-module
  incremental after a real content change to `--module` (default
  `host_input.c`), and Go service incremental after a real content change to a
  non-test source with warm GOCACHE. Content change (small trailing comment in
  the temp copy) is deliberate: an mtime-only `touch` lets Go's
  content-addressed cache return in ~0.24 s and hides a full package rebuild.
- **Go anchor and root reporting (todo 057):** the gated D12 anchor is
  `--go-source` (default `internal/opencodehttp/opencode_http.go`, the
  package-isolated HTTP/SSE adapter). Every run also measures the root service
  package source `--go-root-source` (default `views.go`) informationally and
  reports it in the console, `meta`, `config`, `commands.go_root_build`, and
  `go_root` (timings plus a `d12_reference` within/above flag). The root timing
  is never gated and does not fail the command; only the explicit anchor is in
  `gates.go_incremental`. Passing `--go-source views.go` measures the root
  package as the gated anchor and reuses that result for `go_root`. Meta also
  records `go_anchor_is_default` and the explicit `go_anchor_decision`, so a
  custom `--go-source` is visible and cannot masquerade as the default. This
  prevents silent anchor moves: both timings and the explicit anchor selection
  are always recorded, and `check-build-provenance.mjs` asserts the committed
  artifacts keep the documented default adapter anchor, a real captured
  `BuildKey` command, and `views.go` root reporting.
- no-op host `make` must not run a compiler/linker and must leave the binary
  and build tree mtimes/sizes unchanged (fails otherwise).
- gates: host incremental **≤ 2000 ms wall / ≤ 4000 ms CPU**; Go incremental
  **≤ 2000 ms wall / ≤ 4000 ms CPU** by default. Override on slow shared hosts
  with `TRICH_BUILD_LOOP_MAX_WALL_MS` / `TRICH_BUILD_LOOP_MAX_CPU_MS` (host) and
  `TRICH_BUILD_LOOP_GO_MAX_WALL_MS` / `TRICH_BUILD_LOOP_GO_MAX_CPU_MS` (Go), or
  matching `--*-max-*-ms` flags; document any override with the result.
- clean host build and clean parser-library/syntax build are reported
  separately and never gated (D22 allows cached parser builds to exceed 2 s).
  Use `--no-clean` for a quick gated check; `--keep-temp` keeps the snapshot.

Expected current-main baseline (see `LATENCY.md`): host module incremental
passes after 002's split (todo 057 clean capture: 1.96 s wall / 1.92 s CPU
median, runs 1930/1880, 1960/1920, 1980/1930 ms; earlier idle captures were
~1.09 s wall / 1.03 s CPU, vs ~9 s single-TU pre-split, and concurrent
host-test load pushed discarded todo-057 attempts over the 2 s gate rather
than overriding it); the default Go anchor is the package-isolated HTTP/SSE
adapter (todo 057 clean capture: 1.27 s wall / 2.35 s CPU median, runs
1430/2840, 1000/2050, 1270/2350 ms) because it imports `internal/ocmodel` and
only the thin `cmd/trich-service` entry point imports it, so a content edit
there rebuilds that package + the thin command + link, not the root `logic`
service package. The root service package `views.go` incremental is now
measured on every run: todo 057 clean capture median **4.65 s wall / 15.68 s
CPU** (runs 4670/15680, 4650/15970, 4480/15380 ms), above the unchanged D12
2 s/4 s reference because the large root package still compiles together and
links while root-package splitting is deferred. No-op make passes; clean host
~20–21 s and clean syntax build ~24–25 s (informational). Shared-host load
spikes can also push host wall time over the gate (one repeat run hit a 42 s
outlier and discarded todo-057 runs under concurrent load hit 2.07–2.45 s
host medians); use the env overrides for deliberate timing runs and report
the override. Do not add timing assertions to `make check`; the lead's
post-merge gate should invoke this command explicitly.

### D12 Go anchor decision (lead decision, todo 057)

The lead/owner decision recorded for D12 (2026-12-22, todo 057) is:

> The default D12 Go build-loop anchor remains the package-isolated HTTP/SSE
> adapter (`internal/opencodehttp/opencode_http.go`). Splitting the large root
> `logic` service package is **deferred** (serialized behind active logic-go
> work and a behavior-sensitive refactor); it is not silently waived. The
> post-split root service package (`views.go`) is measured on every run and
> reported informationally alongside the anchor, and the D12 gate values stay
> **≤2000 ms wall / ≤4000 ms CPU** unchanged.

Rationale and evidence: the anchor edit rebuilds only `internal/opencodehttp`
+ the thin command + link and passes D12 at 1.27 s wall / 2.35 s CPU median;
the root package edit still rebuilds the large root `logic` package and links
at 4.65 s wall / 15.68 s CPU median (above the D12 reference, ~3.7× wall /
~6.7× CPU the adapter anchor). Continuing the split is out of scope while
logic-go is serialized (todo 075); the explicit decision + always-reported
root timing replace the previous undocumented anchor move, and
`check-build-provenance.mjs` fails if committed artifacts lose the default
anchor, `go_anchor_is_default`, captured real build commands, root reporting,
or original gate values. Copying this decision into
`DECISIONS.md`/`STATUS.md` remains a lead action (workers do not edit them).

## Current-main baseline refresh and regression gate (todo 028/043/057/086/092)

Reproduce the committed forward artifacts from a clean, built checkout (host
binary + Go service; headless Weston, default 2000×1200@2). The seven forward
artifacts plus launcher/init before/after were last recaptured clean by the
2026-12-23 follow-up at reachable `e828ff0e2` (static oracle, frozen mounts
oracle, m5-perf affinity control; historical captures at `85928272c` and todo
086 `6f1a8fdae`). Run from a clean checkout so
`meta.gitHead`/`meta.gitStatus`
record the clean commit. On a shared/slow host the unchanged m5 warm
first-frame budget is CPU-affinity sensitive. Use `TRICH_M5_PERF_AFFINITY=0,4`
to pin only `m5-perf` to one physical core's SMT siblings (host/logic still
use all cores), or pin the whole capture with `taskset -c 0` (then also set
`TRICH_LOGIC_TEST_JOBS=1` so logic-go is not run 3-way on one CPU). This is an
environment control recorded in `meta.perfAffinity`/`meta.cpuAffinity` (and
`meta.host_jobs`), not a budget change.

```
make -C host-wayland && make -C logic-go build

# Full 23-scenario interactive matrix, repeat 2 (~64-90 s); commits only the
# compact digest under results/, keep the full sample JSON outside the repo.
node bench/latency.mjs baseline --repeat 2 \
  --json /tmp/opencode/latency-current-full.json \
  --digest bench/results/latency-current.json

# Build-loop gate/artifact (host + explicit Go anchor gated; root views.go
# timings reported informationally alongside the anchor on every run).
node bench/build-loop.mjs \
  --json bench/results/build-loop-current.json
# Validate committed build-loop artifact clean provenance, unchanged D12
# gates, anchor/root reporting, and path-free commands.
node bench/check-build-provenance.mjs

# Reproducible routine capture (default; one m5/check + nested timing JSON,
# no duplicated full host + logic-go run): host runs 138 features + 5 top-level
# scripts via runner --with-toplevel, logic-go emits 60 stage timings, m5/check
# emits stage wall_ms and records cpuAffinity/perfAffinity/host_jobs.
# TRICH_M5_PERF_AFFINITY pins only the unchanged m5-perf budget stage to one
# physical core; the optional outer taskset -c 0 path needs
# TRICH_LOGIC_TEST_JOBS=1 on slow hosts so logic-go does not run 3-way on 1 CPU.
setsid env TRICH_M5_PERF_AFFINITY=0,4 bin/with-heavy-lock node \
  bench/test-suite-capture.mjs \
  --out-dir /tmp/opencode/perf-capture --host-jobs 2
cp /tmp/opencode/perf-capture/host-tests-current.json \
   /tmp/opencode/perf-capture/test-suite-current.json \
   /tmp/opencode/perf-capture/m5-perf-current.json \
   bench/results/
cp bench/results/build-loop-current.json \
   bench/results/build-loop-032.json

# Fast/full test-gate baseline artifacts (run on clean tree, warm build).
# Full capture records TRICH_M5_PERF_AFFINITY in meta.perfAffinity so host/logic
# use all cores while the tight m5-perf budget runs on one physical core.
node bench/test-gate.mjs --fast \
  --json /tmp/opencode/test-gate-fast-current.json
env TRICH_M5_PERF_AFFINITY=0,4 node bench/test-gate.mjs --full \
  --json /tmp/opencode/test-gate-full-current.json

# Re-run launcher/init before/after measurements (INIT-CONFIG.md exact baseline
# git-archive command; set harnessHead to the clean capture commit) and validate
# all provenance/launcher/init checks:
node bench/check-perf-provenance.mjs
node bench/check-build-provenance.mjs
node bench/check-launcher-provenance.mjs

# Legacy isolated per-suite capture (re-runs host/logic both alone and inside
# m5/check; ~2x wall; kept for isolated suite timing analysis):
node bench/test-suite-capture.mjs \
  --mode isolated --out-dir /tmp/opencode/perf-capture-isolated

# Timing JSONs can also be produced directly while iterating:
host-wayland/tests/run.sh --with-toplevel --jobs 2 \
  --json /tmp/opencode/host-tests.json
./logic-go/test.sh --json /tmp/opencode/logic-go-timing.json
node m5/check.mjs --json /tmp/opencode/m5-check-timing.json
```

Routine capture writes the additive timing fields above (old artifact fields
remain valid; recapture with the command above to refresh committed results).
Routine capture runs under `bin/with-heavy-lock` once; nested
`m5/check.mjs`, host `make check`, and `logic-go/test.sh` inherit
`TRICH_HEAVY_LOCK_HELD=1` and do not re-lock/deadlock. `meta.loadavgAtStart/End`
and samples record load context; lock wait is included in elapsed wall (not
instrumented separately). Timing schema is additive/compatible:
`trich-host-tests/v1` gains `kind`/`with_toplevel`/`feature_selected`/
`toplevel_selected`; `trich-test-suite/v1` gains `top_level_scripts`,
`logic_go_stages`, `logic_go_stage_count`, `m5_check_stages` wall timings,
`slowest`, `timing_schema`, `meta.capture_mode`/`meta.host_jobs`;
`trich-logic-go-test/v1` and `trich-m5-check/v1` are stage timing outputs.
Remaining deep work (shared Weston, sleep reduction, logic-go stage
parallelism, flake/scheduling) is todo 088.

No `--use-display` run is recorded in this container (no Wayland/X seat); the
headless-only numbers must not be mixed with real-display numbers. Run the
owner real-display recipe above on a configured seat to add a separate table.

### Opt-in regression comparator (`perf-gate.mjs`)

```
# Compare a new measurement against the committed forward baseline.
node bench/perf-gate.mjs \
  --baseline bench/results/latency-current.json \
  --current /tmp/opencode/new-latency-digest.json \
  --json /tmp/opencode/perf-gate-summary.json

# Same comparator handles build-loop, host-tests, or test-suite JSON files:
node bench/perf-gate.mjs \
  --baseline bench/results/build-loop-current.json \
  --current <new-build-loop.json>
node bench/perf-gate.mjs \
  --baseline bench/results/host-tests-current.json \
  --current <new-host-tests.json>
node bench/perf-gate.mjs \
  --baseline bench/results/test-suite-current.json \
  --current <new-test-suite.json>

# Self-test (temporary files only; expects 42/42 PASS).
node bench/perf-gate-selftest.mjs
```

`perf-gate.mjs` is **not** part of `make check` or commit hooks; run it at
milestones or from the lead's post-merge gate. Supported schemas:
`trich-interactive-latency/v1` / `trich-interactive-latency-digest/v1`,
`trich-build-loop/v1`, `trich-host-tests/v1`, `trich-test-suite/v1`.

- Structural checks run first and fail unconditionally: failed
  scenarios/runs/scripts/stages, `dropped_inputs`/`dropped_frames`, sample-count
  mismatches, missing scenarios/metrics/scripts, missing frames or external
  streaming frames, host timeouts, no-op make/tree modification, and
  display/repeat/geometry mismatch (refuses to mix headless and real-display
  results). Schema validation rejects missing/malformed latency/build-loop/
  host-tests/test-suite fields, missing scenario compatibility fields
  (`mode`/`syntax`/`watcher`/`load`/`code`/`injected_inputs`), non-numeric
  metric stats, and missing or non-empty test-suite `failures`. Build-loop D12
  gate pass→fail fails explicitly (`build_gate_regressed`) even when generic
  timing floors would allow the median. Exit 1 on any failure, 2 on usage/input
  error. Additive timing-schema validation covers `kind`/`with_toplevel`/
  `feature_selected`/`toplevel_selected` on host-tests and
  `top_level_scripts`/`logic_go_stages`/`m5_check_stages` stage wall entries
  on test-suite (`logic_go_stage_count`, `meta.capture_mode`,
  `meta.lock_wait_ms` when present).
- Timing checks report p50/p95/max (and service CPU/RSS/fps, build/test wall)
  deltas per scenario/metric and fail only when **both** a percentage threshold
  and an absolute noise floor are exceeded. Defaults are deliberately generous
  (gross-regression-only, opt-in): latency 100% / 5 ms (max floor 50 ms);
  service CPU 100% / 5 ms; RSS 100% / 4 MiB; external fps drop 50% / 0.5 fps;
  build 100% / 500 ms; full-gate test/suite 100% / 5 s; per host script 100% /
  2 s. Override full-gate/script budgets with flags (`--latency-pct`,
  `--latency-floor-ms`, `--latency-max-floor-ms`, `--service-pct`,
  `--service-floor-ms`, `--rss-pct`, `--rss-floor-bytes`, `--fps-pct`,
  `--fps-floor`, `--build-pct`, `--build-floor-ms`, `--test-pct`,
  `--test-floor-ms`, `--test-script-pct`, `--test-script-floor-ms`) or the
  matching `TRICH_PERF_*` env vars (`TRICH_PERF_LATENCY_PCT`,
  `TRICH_PERF_LATENCY_FLOOR_MS`, `TRICH_PERF_LATENCY_MAX_FLOOR_MS`,
  `TRICH_PERF_SERVICE_PCT`, `TRICH_PERF_SERVICE_FLOOR_MS`,
  `TRICH_PERF_RSS_PCT`, `TRICH_PERF_RSS_FLOOR_BYTES`, `TRICH_PERF_FPS_PCT`,
  `TRICH_PERF_FPS_FLOOR`, `TRICH_PERF_BUILD_PCT`, `TRICH_PERF_BUILD_FLOOR_MS`,
  `TRICH_PERF_TEST_PCT`, `TRICH_PERF_TEST_FLOOR_MS`,
  `TRICH_PERF_TEST_SCRIPT_PCT`, `TRICH_PERF_TEST_SCRIPT_FLOOR_MS`). Override
  for slow/shared hosts and record the override with the result.
- `--verbose` prints every group/repeat delta; `--json PATH` writes the compact
  gate summary with thresholds, structural/timing failures, warnings, and
  deltas.
- Use `results/latency-current.json` as the forward latency baseline; comparing
  the old 009 `latency-baseline.json` to current main flags many deliberate
  protocol/architecture changes as timing deltas. On green main the committed
  `test-suite-current.json` has `ok: 1` with an empty `failures` array plus
  5 top-level / 60 logic-go / 12 m5 stage timings, and
  `host-tests-current.json` records 81 feature + 5 top-level scripts passing in
  one runner `--with-toplevel` invocation; pre-split historical artifacts (see `MIGRATION.md`); every committed forward artifact
  (latency digest, build-loop, host-tests, test-suite, test-gate fast/full)
  passes `perf-gate.mjs` against itself. All seven forward artifacts record
  clean reachable `e828ff0e2` provenance (2026-12-23 follow-up recapture;
  launcher/init before/after remain at `85928272c`); `check-perf-provenance.mjs` enforces
  reachability/clean/loadavg/measured-harness match plus the path/token/typed
  audit and `perf-gate-selftest.mjs` (51/51) additionally rejects fabricated
  hashes/dirty/incomplete provenance and validates the additive timing schema
  and new launcher/init negatives; `perf-gate.mjs` is opt-in only and no tight
  wall assertions were added to `make check`/hooks.

## Test tiers, fast/full gate and regression enforcement (todo 091)

The unified fast/full gate lives in `bench/test-gate.mjs` with the
committed tier manifest `bench/test-tiers.json`, coverage/parity
checker `test-coverage.mjs` and generated matrix `TEST-TIERS.md`. It does not
change production behavior or test assertions; direct runner concurrency
defaults were lowered separately in todo 113 (see the direct-runner section
below). Timing targets are informational and regression enforcement is opt-in
via `perf-gate.mjs`.

Gate latency/flake accounting (wall/CPU p50/p95, zero clean-head failures,
flake triage) is defined in `bench/GATE.md`. Aggregate repeated gate `--json`
results with `node bench/gate-stats.mjs FILE...` (selftest
`node bench/gate-stats-selftest.mjs`).

```
# Worker fast gate (documented subset: host fast scripts, logic-go 27/61,
# m5/check --tier fast 4/11; <=30s target, lock wait reported separately)
node bench/test-gate.mjs --fast \
  --json /tmp/opencode/test-gate-fast.json

# Lead/round/landing full all-coverage gate (all host feature + top-level
# scripts, all 60 logic stages, m5/check --skip-logic --skip-host where the
# two skipped stages are replaced by orchestrator full logic/host stages)
node bench/test-gate.mjs --full \
  --json /tmp/opencode/test-gate-full.json

# Coverage parity / matrix / selector plan (lock-free; no heavy runs)
node bench/test-coverage.mjs
node bench/test-coverage.mjs --matrix
node bench/test-gate.mjs --fast --list
node bench/test-gate.mjs --full --list
node bench/test-gate-selftest.mjs

# Opt-in gross-regression + coverage-count comparison (fast/full)
node bench/perf-gate.mjs \
  --baseline bench/results/test-gate-fast-current.json \
  --current /tmp/opencode/test-gate-fast.json
node bench/perf-gate.mjs \
  --baseline bench/results/test-gate-full-current.json \
  --current /tmp/opencode/test-gate-full.json
```

- Tiers: host fast 134/143 scripts (runner-native `# fast: 0` exclusions
  077/078/101/186; full = all 138 feature + 5 top-level scripts), logic-go 27/61
  fast stages (full 61/61), m5 4/11 fast stages (`build`, `fixture`,
  `agent-cli-demo`, `contracts`; full 11/11 with `logic-go-test`/
  `host-wayland-check` explicitly replaced by orchestrator stages). Total
  mapped entries: 215 full / 165 fast; `TEST-TIERS.md` is the committed count
  matrix and `test-coverage.mjs` fails if live runners drift from the manifest
  or if fast references anything outside full / full skips anything silently.
- Orchestration: one `build` prerequisite then longest-first bounded CPU-slot
  scheduling (`--jobs`, default 8; `--host-jobs` fast 5 / full 4; `--logic-jobs`
  3); fast runs host/logic plus lightweight m5 stages; full runs logic+host
  concurrently and overlaps non-timing m5 stages after logic finishes, then
  waits for host+logic to exit before static oracle validation, m5-perf and
  m4-check so timing budgets are not distorted by host load. Per-stage wall/CPU/peak RSS/
  status, deterministic first failing stage + sanitized log excerpt, exact
  selected/skipped lists, embedded path-free child timing summaries and
  coverage parity are in `trich-test-gate/v1` JSON. On failure, sibling stage
  process groups are terminated (no orphaned Weston/services).
- Lock policy: full = single outer exclusive `with-heavy-lock` (nested runners
  inherit `TRICH_HEAVY_LOCK_HELD=1`); fast = exclusive `trich-fast-gate.lock`
  (serializes fast gates across worktrees) then shared
  `with-heavy-lock --shared` on the common heavy lock (fast never overlaps a
  full run and full waits for fast; no deadlock). `lock_wait_ms` is reported
  separately from stage/test time. Overrides: `TRICH_FAST_LOCK`,
  `TRICH_HEAVY_LOCK`, `TRICH_TEST_GATE_NO_LOCK=1`/`--no-lock` (debug/isolated
  only), `TRICH_TEST_GATE_SLOTS`, `TRICH_TEST_GATE_STAGE_TIMEOUT`.
- `perf-gate.mjs` now supports `trich-test-gate/v1` (fast/full) with structural
  checks for failed stages/gate, missing stages, coverage-count drops
  (`coverage_dropped`), unexpected skips (`unexpected_skip`), coverage parity
  failures, and generous opt-in timing budgets for total wall/CPU and per-stage
  wall/CPU (`--gate-pct`, `--gate-floor-ms`, `--gate-cpu-floor-ms`,
  `--gate-stage-pct`, `--gate-stage-floor-ms`; env `TRICH_PERF_GATE_*`).
  Coverage-count and structural violations fail regardless of timing floors.
- Measured on clean merged main `e828ff0e2` on 2026-12-23 (8 vCPU shared
  host fixed near 800MHz, heavy lock, warm build, static oracle, frozen mounts
  fixture, `TRICH_M5_PERF_AFFINITY=0,4` for full capture): fast gate PASS
  **33.11 s** wall (informational over 30s on this host; lock_wait 84 ms; host
  30.26 s / logic 14.37 s / m5 1.86 s concurrently; loadavg 2.03/2.88/2.28 ->
  3.55/3.19/2.40; 65 host + 26 logic + 4 m5 verified). Full gate PASS
  **102.15 s** wall (lock_wait 84 ms; logic 39.21 s + host 74.70 s concurrent,
  m5 60.42 s overlapped after logic with static oracle/perf/m4 quiet tail;
  loadavg 3.00/3.08/2.38 -> 3.83/3.60/2.65; 73 host + 54 logic + 9 m5 stages
  plus the 2 replaced m5 stages verified; `meta.perfAffinity="0,4"`) —
  <=120 s target met, <=90 s stretch not yet. Earlier 85928272c capture: fast
  24.75 s / full 112.09 s; ff520e6ad capture: fast 23.08 s / full 103.24 s.
- Provenance/baseline refresh after test additions: run fast/full gates and
  routine `test-suite-capture.mjs` at a clean reachable commit (capture to
  `/tmp/opencode`, then copy artifacts only after all clean-tree captures),
  copy artifacts into `bench/results/` (`test-gate-fast-current.json`,
  `test-gate-full-current.json`, host-tests/test-suite/m5-perf-current,
  latency/build-loop, init-config before/after), then
  `check-perf-provenance.mjs`, `check-build-provenance.mjs`,
  `check-launcher-provenance.mjs` and `perf-gate-selftest.mjs`. The committed
  artifacts and all provenance/selftests pass at `e828ff0e2` (perf-gate
  selftest 51/51; launcher/init artifacts remain at clean `85928272c`). Note `m5/check.mjs` additive options: `--list`,
  `--tier fast|full`/`--fast`, `--skip-logic`, `--skip-host`; existing skip
  flags/semantics preserved.

## Direct runner concurrency defaults and timing-flake policy (todo 113)

Direct runners are now conservative by default so repeated `make` runs do not
oversaturate timing-sensitive scripts under sibling load. No assertions or
timing budgets were removed/relaxed, no stage/script selections or counts
changed, and there are **no automatic/hidden retries** (a first-run failure is
reported as a failure with its stage/script log; JSON reports the same row):

- `make -C host-wayland check` / `host-wayland/tests/run.sh` auto jobs:
  `min(nproc,4)` (was `min(nproc,8)`; 8-vCPU container -> default 4).
- `make -C logic-go test` / `logic-go/test.sh` default `--jobs`: `3` (was `6`).
- Explicit overrides are preserved everywhere: host `--jobs N`,
  `HOST_TEST_JOBS=N` (`make check HOST_TEST_JOBS=N`), logic `--jobs N`,
  `TRICH_LOGIC_TEST_JOBS=N` (range 1..8); `--fast`, `--only`,
  `--with-toplevel`, `--list`, timing/status JSON, and full/fast selections
  and counts are unchanged. `bench/test-gate.mjs` keeps its explicit bounded
  jobs (host fast 5 / full 4, logic 3) and lock policy unchanged; `m5/check.mjs`
  already passed explicit host 3 / logic 3, so no orchestrator change was
  needed.
- Runbook: quiet host can use the direct defaults above; under sibling/heavy
  load use `HOST_TEST_JOBS=2`–`3` / `TRICH_LOGIC_TEST_JOBS=2` for direct runs,
  or the shared full gate (`node bench/test-gate.mjs --full`, one outer heavy
  lock). `node bench/test-gate.mjs --fast` remains the documented worker subset
  (unchanged job settings/coverage). Never run two full direct suites
  concurrently expecting isolation from focused lock-free runs; focused runs
  (`--only`) intentionally stay lock-free for worker use.

### Baseline evidence (2026-12-24, 8 vCPU container, main `aa0620d`)

Controlled sibling load = two concurrent light focused host test jobs
(`./host-wayland/tests/run.sh --only 020 --jobs 1` loops; lock-free `--only`)
plus the target run. Exact logs from the verification session were kept under
`/tmp/opencode/113-*.log|json`; summary:

| Target / default | Quiet | Under 2 sibling light jobs | Observed first failure |
| --- | --- | --- | --- |
| Before: host `make check` auto=8 | 0/1 PASS (1/1 fail) | 0/1 PASS (1/1 fail) | `078-m7-tree-sitter.sh`: script `pane close pane-5` got `response_code=last_pane` (deterministic pre-existing test expectation vs area-tab/new pane model) |
| After: host `make check` auto=4 | 0/1 PASS (1/1 fail) | 0/1 PASS (1/1 fail) | same `078` deterministic failure before timing scripts run |
| Before: logic `make test` default=6 | 0/1 PASS (1/1 fail) | 0/1 PASS (1/1 fail) | deterministic stages: 2 (`TestSymbolIndexMultiRoot...`/`TestSymbolsTags...` empty candidates), 11 (`socket-demo` read-only/seq), 53 (`open-file large.txt` resolved as `big/large.txt` after Dir focus) |
| After: logic `make test` default=3 | 0/1 PASS (1/1 fail) | 0/1 PASS (1/1 fail) | same deterministic stage 2/53 (and 11 under preview ordering); job counts in logs/JSON are 4 host / 3 logic |
| Focused host `--only 088,118 --jobs 4` | 5/5 PASS | 5/5 PASS | none (timing-sensitive scripts stable; `113-render-hotpath` still has its pre-existing deterministic PPM-step failure on `aa0620d`) |
| Focused logic `--only 54 --jobs 3` | 3/3 PASS | 3/3 PASS | none (stages 17/25/60/53 have pre-existing deterministic fixture/cwd failures on `aa0620d`) |

Limit/caveat honestly recorded: on `aa0620d` the direct full suites were
**not baseline-green** for reasons unrelated to concurrency: `078` pane-close
expectation, logic stage 2 symbol fixture/index assertions, stage 11 socket
demo expectations/seq, stage 53 workspace-relative path resolution (missing
legacy `base:"workspace"` fixture updates from the per-buffer-cwd work), plus
focused 17/25/60/113 fixture updates. Those deterministic fixture/cwd failures
are owned by the recovery/owner cards. Todo 112 phase-A coverage prep has now
refreshed `test-tiers.json`/`TEST-TIERS.md`/coverage selftest expectations for
the landed host scripts 144–164 (including recovered 154 `per-buffer-cwd`,
todo 064 163 `top-options-polish`, and todo 070 164 `symbol-polish`) and logic
stage 55 name: coverage parity and `test-gate-selftest.mjs` pass
(215 full / 165 fast mapped entries); future host test additions must refresh
manifest/matrix/selftest counts with negative coverage. Committed
forward/latency/build/launcher
benchmark artifacts still predate the drained repo history, so
`check-perf-provenance.mjs`, `check-build-provenance.mjs`,
`check-launcher-provenance.mjs`, `perf-gate-selftest.mjs` and phase-B capture
remain pending on a clean reachable post-recovery commit; no provenance check,
budget or assertion was weakened or faked. The conservative defaults above
match the already-stable explicit gate settings (host 4 / logic 3) and are the
chosen policy; no retry masking was introduced.
