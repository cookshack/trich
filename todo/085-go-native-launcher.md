# 085 — Replace the Node `trich` launcher with a Go launcher on the daily path

Status: done: merged `fdbc7a512` (Go stdlib launcher `logic-go/cmd/trich` + `internal/launcher` built by `make -C logic-go build`; thin no-Node POSIX `bin/trich` exec/freshness wrapper; full parity port of CLI/profile/global stores/declarative init.json/warnings/deterministic profile-config/freshness/service/host/restore/signals/redaction/TRICH_NATIVE_TIMING stages; legacy init.mjs conversion warning with no Node spawn; Go unit/parity/wrapper tests + ported `trich-check.sh` ALL PASS; `go test` PASS; D12 m5/perf PASS; before/after absent/owner-shape/large cold/warm/restore medians ~2-6x faster and `cli_ready` 38-60 ms -> 0.1-0.3 ms; large cold 72 ms vs provisional 60 ms and profile_config >2 ms reported for 086 budgets; check-perf/build-provenance currently need post-085 artifact recapture in 086)
Priority: p1
Area: launcher architecture / startup performance / CLI + profile + service/host orchestration
Verified against: main `43953c0c6` (2026-12-23; 033/082/088/083/084 and 085 done/merged `fdbc7a512`; 086 merged `148865b85`; 048 active base `148865b85`; 094 follow-up ready; Go launcher stdlib-only/CGO_ENABLED=0; Node launcher retired)
Touches: new Go launcher command/package under `logic-go/` (e.g. `cmd/trich` plus `internal/launcher` or equivalent), `logic-go/{Makefile,README.md}`, `bin/trich` (replaced by thin no-Node wrapper or equivalent entry point), `bin/README.md`, launcher Go/unit/check tests, `bin/trich-check.sh` or replacement checks. Coordinate declarative init/store loaders from 083/084; do not edit personal `ext/init/` or live profile stores, `LEDGER.md`, `STATUS.md`, or `DECISIONS.md`.
Conflicts: 083 merged `2734c95ec` (declarative init schema/bin), 084 merged `6a9050315` (`logic-go/profile_store.go` + `option_schema.go`/parity fixtures), and 085 merged `fdbc7a512` (Go launcher + no-Node POSIX wrapper, built by `make -C logic-go build`) are baseline. Merged 086 `148865b85` measured/recaptured the merged launcher cleanly at `6f1a8fdae`; follow-up 094 still needs Go global-read parent-dir parity in `logic-go/profile_store.go`/tests/README; serialize future `logic-go/` Go package/Makefile/test.sh edits with queued 090 and launcher/profile cards. Preserve 029/046/056/079 launcher fast-path/freshness/global-bridge, 044/045 option layers/schema, 048/075 container/mount/path policy, 074 guard tests, and token/path/secret non-leak checks.

## Merged progress (final `fdbc7a512`, 2026-12-23)

- `1f046a7ca`: replaces the ~6.3k-line Node `bin/trich` with a thin POSIX `exec`/freshness wrapper and adds the Go stdlib launcher port under `logic-go/cmd/trich` + `logic-go/internal/launcher/` (`build.go`, `commands.go`, `doctor.go`, `init_config.go`, `launcher.go`, `mounts.go`, `profile_diag.go`, `profile_files.go`, `profile_state.go`, `service.go`, `signals.go`, `stable_json.go`, plus `launcher_export.go` and Makefile target changes).
- `5b91c942a`: ported `bin/trich-check.sh` to the Go launcher and added `launcher_test.go` + test helpers (args/validation/redaction, init/store/security errors, freshness, service/host args, signals/cleanup, JS reference profile-config parity, wrapper behavior).
- `81a6d0728`: added `parity_test.go`/`wrapper_test.go` (including failing fake `node`), updated `bin/README.md`/`logic-go/README.md` launcher/no-Node docs.
- `a9d254bb1`/`fdbc7a512`: avoided unnecessary profile-store lock/fsync on launcher read fast path, documented read-only zero-write metadata path, and asserted zero-write metadata in launcher tests.
- Merged result: Go unit/parity/wrapper tests + ported `trich-check.sh` ALL PASS, `go test` PASS, D12 m5/perf PASS; before/after cold/warm/restore ~2-6x faster and `cli_ready` 38-60 ms -> 0.1-0.3 ms; large cold 72 ms and `profile_config` >2 ms reported for 086 budgets; merged 086 `148865b85` recaptured all forward/build-loop artifacts cleanly at reachable `6f1a8fdae`.

## Goal

Remove Node startup from the daily `bin/trich` launch path by
replacing the JS orchestrator with a compiled Go launcher (standalone command
or subcommand of the existing Go binary) that preserves launcher CLI,
security/freshness/service/host behavior, and consumes the declarative init
config (083) and Go-readable stores (084). Target the dominant ~35–55 ms
`cli_ready` Node bootstrap cost while keeping D12 direct host/service gates
unchanged and keeping launcher behavior/safety at parity.

## Current state (do not redo)

- `bin/trich` starts with `#!/usr/bin/env node`; measured
  launcher stage `cli_ready` is ~35–55 ms (cold launcher median totals on the
  unmerged init-analysis branch: ~77.5 ms absent, ~110 ms owner-like-synthetic
  init; maxima ~86/114 ms; D12 direct host unaffected). Quick runtime check:
  `node -e ''` ~47 ms median vs Go `trich-service --help` ~5–8 ms median.
  Node startup is the single largest launcher cost; init.mjs evaluation is
  only ~8–10 ms synthetic (and unnecessary once 083 lands).
- Launcher responsibilities currently in JS include:
  - CLI parsing/modes: launch/default, `status`/`--status`, `doctor`, `stop`,
    `restart`, `--help`/version, `--work`, `--profile`/`--profile-dir`,
    `--runtime`, `--no-build`, `--exit-after-ready`, `--restore-file`,
    `--script`, width/height/theme/opencode-url/mounts/profile flags, plus
    any documented aliases; see `bin/trich` usage and
    `bin/README.md`/`bin/trich-check.sh`.
  - profile/global store reads/writes, option layers/defaults/global-profile
    merging + `option_meta`, mounts-extra validation, window geometry/zoom/
    restore bridge writes, token/socket/runtime directory lifecycle;
  - Wayland environment checks (`ensureWayland`), host build freshness via
    Makefile-derived dependency graph, service binary freshness/rebuild,
    service reuse health probe and restart/upgrade, service preflight/start
    via `logic-go` Go service with socket/token/config/restore/opencode args;
  - `prepareProfileConfig` generating deterministic `profile-config.json` for
    host/service; spawn C host with args, window-state bridge capture,
    restore-script/mode handling, reaping/cleanup, stderr/log/token redaction,
    timing stage logs (`TRICH_NATIVE_TIMING=1`).
- `logic-go` currently builds only `cmd/trich-service` with Go stdlib-only,
  `GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0`; no SQLite/third-party deps.
  `host-wayland` is a compiled C binary and is spawned by launcher; D12 direct
  host gates (cold first frame ≤50 ms med/≤80 max, warm ≤15, restore ≤100)
  are separate from launcher D9 proposed budgets (≤250 med/≤400 max;
  `cli_ready` informational ≤130 ms). Do not trade D12 regressions for
  launcher gains.
- 083 introduces canonical declarative `init.json` (effective
  `trich-init/v1` output/validation/path semantics preserved; legacy `.mjs`
  conversion/deprecation policy in 083). 084 provides a dependency-free
  Go-readable profile/global store (or records approved policy) and migration.
  Both are prerequisites; do not duplicate their schema/store work in 085.

## Requirements

- Add a Go launcher entry point built by the repo's Go build path (standalone
  `cmd/trich` or a clearly documented subcommand of the existing Go
  binary; no third-party deps/cgo without approval from 084). Keep the public
  daily path `bin/trich` working: if a thin POSIX `exec`
  wrapper/build-freshness shim is needed because binaries are ignored build
  artifacts, it must not invoke Node and must preserve exit codes/signals/stdin/
  stdout/stderr/log paths; document how `make -C logic-go build`
  produces it and how freshness is checked. Prefer one binary or clearly
  bounded launcher binary so cold startup has minimal process overhead.
- Port/parity all launcher behavior (enumerate from current `bin/trich`
  usage/README/checks and preserve existing tests, updating them only where the
  implementation language changes):
  - CLI flags/defaults/help/status/doctor/stop/restart/exit-after-ready/
    restore/no-build/runtime/profile/token/opencode/mount/theme/size semantics
    and structured error output/exit codes;
  - profile/global store open/read/write using 084's format with exact option
    schema/default/type/range/enum validation and layer/option_meta parity
    (share schema data or add Go↔JS parity tests against
    `trich-option-schema.mjs`; do not silently diverge);
  - declarative init loader from 083: load `init.json`, validate/path-resolve/
    derive roots/warnings, generate deterministic `profile-config.json` bytes
    and `trich-init/v1` semantics; no JS evaluation in daily path. If legacy
    `init.mjs` is present without declarative config, emit an actionable
    conversion/error warning consistent with 083 (no silent config loss; do
    not spawn Node in the normal path);
  - profile/store/Wayland/host/service build freshness checks, service reuse
    probe/health/socket/token/start/restart, runtime dir setup/permissions,
    restore/script/exit-after-ready handling, host spawn args/window bridge,
    cleanup/signal handling, token/secret redaction and safe diagnostics;
  - preserve `TRICH_NATIVE_TIMING=1` stage names/details expected by
    `bench.mjs`/launcher checks (`cli_ready`, `wayland_check`, `build_host`,
    `profile_state`, `mounts_config`, `service_probe`, `service_preflight`,
    `runtime_prepare`, `profile_config`, `service_ready`,
    `profile_config_write`, `host_spawn`, `host_exit`) or provide a documented
    compatible mapping; avoid adding per-launch work that erodes gains.
- Performance/verification:
  - prove no Node process is spawned on the daily launcher path (e.g. test
    with a failing fake `node` in PATH or process-tree assertion);
  - compare clean baseline Node launcher vs Go launcher on same host/conditions
    (5 runs + 1 warmup, cold/warm/restore separately, isolated temp dirs,
    headless Weston, recorded loadavg) for absent + declarative init fixtures
    (owner-shape synthetic counts from 083 and large fixture); demonstrate
    material reduction (target removing the ~35–55 ms Node bootstrap; suggested
    provisional target launcher medians ≤60 ms / max ≤120 ms, Go `cli_ready`
    ≤15 ms, declarative `profile_config` ≤2 ms; final ratifiable budgets and
    provenance belong to 086);
  - run `m5/perf.mjs`/direct host check to confirm D12 unchanged; existing
    host/logic-go focused checks; launcher check suite (port `trich-
    check.sh` assertions to Go/updated harness as needed, retaining
    freshness/security/token/non-leak coverage);
  - add Go unit/integration tests for arg parsing, config/store/security
    errors, freshness decisions, service/host command construction, signal/
    cleanup, and compatibility fixtures; build with `CGO_ENABLED=0 GOPROXY=off`
    (`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`).
- Docs/cleanup: update `bin/README.md` and `logic-go/README.md`
  with Go launcher build/behavior/migration/legacy-init policy; clearly mark
  JS launcher retired or kept only as a non-daily dev/fallback reference (avoid
  two diverging launchers); update/port checks and docs references. Do not edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`, personal init, or live stores.

## Acceptance

- `bin/trich` daily launch runs the Go launcher with no Node
  process in its spawn tree; build/freshness instructions documented and
  enforced; status/doctor/stop/restart/launch/restore/exit-after-ready and
  freshness/security/token checks have parity coverage.
- Go launcher consumes declarative init config (083) and Go-readable profile/
  global store (084) with byte-identical effective profile config/option_meta
  for parity fixtures; no legacy JS launch evaluation on normal path.
- Before/after measurements on clean reachable commits show the Node bootstrap
  removed and material median improvement with no D12 direct-host/service
  regression; report cold/warm/restore medians/max, stages, loadavg, and
  residual costs (Go launcher+service cold ~11 ms, host ~6–10 ms, etc.).
- Focused Go tests/build (`CGO_ENABLED=0 GOPROXY=off`), launcher/profile/
  host/logic-go checks, `m5/perf.mjs` D12 check, and syntax checks pass; report
  branch/hash, files changed, exact commands/results, and residual risks
  (legacy init migration, storage compatibility, build artifact packaging).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-085"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-085-go-launcher "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- 083/084 are merged (`6a9050315` Go store/option-schema baseline); coordinate Go files/test.sh with active 094 and queued 090 logic-go
  harness conversion (088 merged baseline) and serialize bench/artifact work
  with 086 (033/082/057/075/088 merged).
  Do not duplicate
  their storage/schema changes; if an integration edge is unclear, report the
  blocker rather than fork formats.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact tests/measurements, and residual
  risks to the lead.
