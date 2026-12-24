# 029 — Launcher end-to-end startup fast path + host build freshness

Status: done — merged `10e225041` (2026-12-22; launcher bench/check PASS, Makefile-derived build freshness)
Priority: p0
Area: launcher startup performance / build freshness maintenance
Verified against: main `5df10771c` (2026-12-22)
Touches: `bin/{trich,trich-profile.mjs,trich-profile-config.mjs}`,
`bin/{trich-check.sh,README.md}`, `bench/bench.mjs`
(optional launcher target/helper), launcher-specific tests under
`bin/` or `host-wayland/tests/` as needed.
Conflicts: `bin/trich*` is launcher-owned; serialize with any other
launcher card. `bench/bench.mjs` is shared with 028 — add additively or
coordinate. Do not edit `LEDGER.md`, `STATUS.md`, `DECISIONS.md`.

## Goal

The daily entry point is `bin/trich`, but startup benchmarks
only measure `trich-host --exit-after-ready` directly (~30–40 ms ready on the
real display g after M1-T7; ~5–11 ms headless). The launcher adds its own
process/startup work before the host starts: Node startup, config parsing,
`node:sqlite`/profile reads, profile config/init preparation, service health
probe/start/upgrade, runtime preparation, and host spawn. Add an end-to-end
launcher baseline (cold, warm-reuse, restore kept separate per D9), profile the
stages, and cut avoidable launcher overhead. Also fix a build-freshness bug
that can make the launcher silently run a stale host binary after editing one
of the split host modules.

## Current state (do not redo)

- `main()` in `bin/trich` has optional `TRICH_NATIVE_TIMING=1` stage logs
  (`cli_ready`, `wayland_check`, `build_host`, `profile_state`,
  `mounts_config`, `service_probe`, `service_preflight`, `runtime_prepare`,
  `profile_config`, `service_ready`, `profile_config_write`, `host_spawn`,
  `host_exit`), but no committed baseline, no budget, and no end-to-end
  benchmark measuring invocation→first `stage ready` from the host.
- `buildHost()` calls `hostBuildRequired()`, which checks only
  `HOST_DIR/Makefile`, `wayland-host.c`, `service-client.c`,
  `service-client.h`, `../slice/*.c/h`, Wayland protocol XMLs, and syntax
  inputs. It does **not** check the split host modules/headers:
  `host_platform.c`, `host_render.c`, `host_cache.c`, `host_input.c`,
  `host_input_queue.c`, `host_prompts.c`, `host_special_views.c`,
  `host_commands.c`, `host_clipboard.c`, `host_latency.c`, `host_assist.c`,
  `host_internal.h`, `host_latency.h`. Editing any of those while the binary
  is otherwise up to date makes the launcher skip `make` and run stale code.
  `Makefile`'s `HOST_SOURCES`/`HOST_HEADERS`/`CLIENT_SOURCE` already list the
  real dependency set.
- `loadLaunchProfileState()` opens/closes the profile SQLite store and queries
  option/window/mount/state rows; `prepareProfileConfig()` may open/reload
  profile config and run the declarative init path; `trich-profile.mjs` imports
  `node:sqlite` at module load. `serviceReuseProbe()` probes the socket with a
  bounded health request when a runtime exists. Measure each part before
  changing it; keep the security/ownership/confinement/token-non-leak checks.
- `serviceBinaryRebuild()` checks `go.mod` + `*.go` mtimes against the service
  binary; verify it covers all actual service build inputs (including any
  non-test embedded/build files and Makefile/go.sum if relevant).
- Launcher checks (`bin/trich-check.sh`) cover preflight, options,
  status/stop/restart, windowed/theme forwarding, token non-leak, but not
  end-to-end latency or every host source dependency.

## Requirements

- **End-to-end launcher timing:** add a reproducible benchmark (extend
  `bench.mjs` for a launcher target and/or a small launcher bench mode) that
  measures spawn→first frame (`stage ready`) for the daily `bin/trich`
  path, separately for:
  - cold (fresh runtime/service, no reusable service),
  - warm/reuse (existing service already running, host relaunch attaches),
  - restore (existing restore file/fixture, if practical),
  using isolated temp runtime/work/profile dirs, headless Weston unless
  `--use-display` is requested, with 5-run median/max and host load metadata.
  Keep direct host startup numbers separate (D9). Ensure no tokens/secrets are
  logged or included in results and cleanup kills services/Weston.
- **Stage breakdown and optimization:** capture median per-stage time from
  `TRICH_NATIVE_TIMING=1` (or equivalent additive timing output) for cold and
  warm runs. Profile and reduce the dominant launcher overhead where safe:
  e.g. avoid duplicate profile store opens/queries or redundant config work,
  lazy-load only modules actually needed, avoid repeated filesystem scans or
  redundant stat/PATH searches, and overlap independent work only where
  ordering/security permits. Preserve status/logs/doctor/stop/restart,
  `--no-build`, auto-upgrade/recovery, active-service validation, restore-save,
  window-state bridge, token non-leak, and all existing errors.
  Report before/after stage deltas and propose a launcher budget for the
  lead/owner (do not invent a tight gate in `make check`).
- **Fix host build freshness dependency drift:** make `hostBuildRequired()`
  derive its required inputs from the Makefile (parse `HOST_SOURCES`,
  `HOST_HEADERS`, `CLIENT_SOURCE`, core/syntax deps; or generate/commit a
  single shared manifest consumed by both Makefile and launcher) rather than a
  hand-maintained partial list. Include syntax archive inputs as before.
  Handle missing/unreadable files safely (treat as needing rebuild or report
  actionable error, per existing behavior). Add a regression check proving:
  every host source/header listed by the Makefile that is newer than
  `trich-host` triggers a rebuild decision, and an up-to-date tree still
  skips `make` (no-op). Do the equivalent audit for `serviceBinaryRebuild()`.
- Add a launcher check to `trich-check.sh` (isolated temp copy or
  mtime-based probe) that would have caught the missing-module bug, without
  modifying canonical binaries in normal runs. Keep the check non-flaky and
  reasonably fast.
- Do not change host rendering/service protocol/canonical output; only
  launcher/timing/freshness behavior (and additive bench/test hooks).

## Acceptance

- Baseline + after tables for cold/warm/restore launcher startup (median/max
  ms, 5 runs) with per-stage breakdown and host load metadata; exact commands
  and result paths reported. Compare against direct host ready time so the
  launcher overhead is explicit.
- `bin/trich-check.sh` PASS (including new freshness/timing checks) and
  relevant host checks unaffected; `--no-build`, status/logs/doctor/stop/
  restart, windowed default, token non-leak still PASS.
- Freshness regression test FAILS if any split host module/header is newer
  than the binary in the probe scenario and PASSES on an up-to-date tree;
  no secret/token appears in timing JSON/logs.
- Report branch/hash, files changed, before/after numbers, proposed budget,
  any remaining unavoidable startup cost (e.g. Node process startup or
  two-roundtrip Wayland display connect), and residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-029"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-029-launcher-startup "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/measurements, and any launcher/protocol notes to
  the lead.
