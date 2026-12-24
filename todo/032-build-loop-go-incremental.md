# 032 — Build-loop: bring Go incremental rebuild inside D12 budget

Status: done — merged `5126c66ab` (2026-12-22; logic-go split service/adapter/model; Go adapter incremental 0.97 s wall / 1.91 s CPU PASS; root service package split deferred)
Priority: p1
Area: build performance / logic-go package structure
Verified against: main `5df10771c` (2026-12-22)
Touches: `logic-go/` non-test `.go` source organization/new
subpackages as needed, `logic-go/{Makefile,trich-service,test.sh,warm.go,README.md}`,
build-key/version logic, `bench/build-loop.mjs` only if the
representative anchor or reporting needs additive clarification,
launcher service-binary freshness if package tree changes.
Conflicts: logic-go package split touches essentially all logic-go files;
serialize with every other logic-go card (031 especially). Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`; if D12 cannot be met without a
policy/scope decision, report options and stop for lead/owner.

## Goal

`bench/build-loop.mjs` measures the actual default incremental rebuilds. Host
changed-module incremental passes at `-O1` (~1.0–1.8 s wall, under D12
≤2.0 s wall/≤4.0 s CPU); no-op make passes; clean host (~12–16 s) and clean
syntax archive (~14–45 s, D22-exempt) are informational. The Go service
incremental rebuild after a real content edit fails badly: baseline ~6.7–8.2 s
wall / ~20–22 s CPU, still ~4.0 s wall / ~16.7 s CPU in 010's run, because
`logic-go` is one large `package main` and Go recompiles the whole package on
any changed file. Make a representative non-test service change rebuild within
the D12 gate without changing behavior, canonical/output bytes, or service
latency/startup budgets.

## Current state (do not redo)

- `logic-go` is ~60+ Go files in one `package main` (service, socket, views,
  viewcache, dir, dir_watch, opencode/HTTP, restore, save/saveas/saveall,
  core/editops/keys, shell, goto, container manager, warm, etc.), plus Go unit
  tests and many Node `*-check.mjs` scripts.
- `logic-go/Makefile` builds `.build/trich-service`; `trich-service` wrapper
  and `warm.go` compute a version/build key from toolchain + `go.mod` + source
  files (check whether recursive subpackage scanning is needed after any
  split); launcher `bin/trich` has `serviceBinaryRebuild()` using mtimes
  and `servicePreflight()`.
- `bench/build-loop.mjs` uses actual default commands and a real content edit
  in a temp snapshot; `TRICH_BUILD_LOOP_GO_*` overrides exist for shared hosts
  but the gate is D12 ≤2 s wall / ≤4 s CPU. `D22` allows the syntax archive
  clean build separately; host incremental stays ≤2 s.
- Do not weaken the gate, switch the daily service to an interpreted backend,
  or hide the rebuild with mtime-only touch; the check deliberately changes
  content. `LATENCY.md` notes the options are a separate documented Go anchor
  or splitting the Go package.

## Requirements

- Investigate compile action graph (`go build -x`/`-debug-actiongraph`, or
  `GODEBUG=gocachehash=1`/timing) to confirm package recompilation is the cost
  and identify safe package boundaries. Prefer a real fix: split `logic-go`
  into cohesive Go packages (e.g. core/editor state+ops, view/snapshot model,
  service/protocol/transport, opener/opencode adapter, dir/watcher, etc., with
  cycle-free interfaces) while keeping a thin `package main` entry point. Use
  relative internal packages (`logic-go/internal/...` or
  equivalent) so `go test ./...` and the wrapper/Makefile stay simple.
- Preserve all behavior and interfaces: JSONL v1/null protocol, socket
  auth/roles, canonical v0 fixtures byte-identical, legacy v1 views,
  windowed v2, restore, warm pool isolation/version keys, build output path
  `.build/trich-service`, wrapper on-demand build, tests and Node checks
  unchanged in meaning. Update build-key/version computation to include all
  non-test `.go` files recursively (and any embed/build inputs), and verify
  the launcher's `serviceBinaryRebuild()` still detects changes in subpackages
  or is updated accordingly (coordinate with 029 if it is in flight).
- Keep changes staged/committed logically (e.g. package extraction without
  behavior change, then build-key/freshness/tests, then docs) so the lead can
  review/rebase; avoid unnecessary API churn or speculative abstractions.
- Verify the gate with `node bench/build-loop.mjs --json <path>`
  (actual default flags, median of 3 after warmup, temp snapshot with real
  content edit): Go changed-file incremental must PASS ≤2.0 s wall / ≤4.0 s
  CPU; host changed-module, no-op make, clean host and clean syntax reported
  separately. If a representative file cannot meet the gate even after a
  reasonable split (e.g. because Go link/compile floor on this host), stop and
  report measured options/anchors with evidence for lead/owner decision rather
  than waiving silently. Record whether D12 should remain unchanged.
- Run the full verification: `logic-go/test.sh` all stages, `go test ./...`,
  warm/restore/socket/windowed checks, M4/M5 gates as applicable, host check
  if launcher/build-key changed. Report build-loop JSON and medians.

## Acceptance

- `node bench/build-loop.mjs --json <path>` PASS for host and Go
  incremental gates (or an explicit blocked/decision report with measured
  numbers if the gate is physically unattainable); include exact command,
  flags, clean/no-op numbers, and JSON path.
- `make -C logic-go build` and `trich-service` wrapper produce the
  same binary path/behavior; incremental rebuild works; `go test ./...`
  PASS; all `logic-go/test.sh` stages PASS (report stage count); canonical v0
  fixtures/legacy v1/windowed/restore output byte-identical; no token/path
  leak.
- Relevant host checks and `trich-check.sh` PASS if build freshness or
  launcher files changed; startup/warm/restore budgets unchanged (report
  `m5/perf.mjs` or warm-check if service binary changed).
- Report branch/hash, package layout/dependency graph summary, build timings
  before/after, files changed, residual risks and any lead decision needed;
  no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-032"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-032-go-build "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Confirm with the lead that no 031 logic-go work is in flight before large
  refactors; coordinate integration/rebases. Commit trich-only changes
  with the task id in the commit message; report branch, hash, build/tests,
  and any decision needed.
