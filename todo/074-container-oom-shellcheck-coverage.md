# 074 — Harden and regression-test container OOM guards and the bounded ShellCheck wrapper

Status: done: merged `b8d85a334` (bounded ShellCheck + container OOM limit tests; 44 root tests, opaque check, m5 check PASS; post-merge full verify hit pre-existing ignored `ext/init/init.native.mjs` lint). Follow-up commit `5c5326e06` later raised the default Code container memory cap to 8g and updated tests/checks accordingly.
Priority: p2
Area: dev-container tooling / OOM guard regression coverage
Verified against: main `132cd4d96` (2026-12-22; guards landed in `ff548af02`, unchanged since `40acfd5d2`)
Touches: `docker/opencode/bin/shellcheck` (only if a defect is proven),
new root test(s) under `test/` (e.g. `test/shellcheck-bounded.mjs` and optional
`test/code-container-limits.mjs`), `bin/trich-opencode-check.sh`,
and `m5/container-launch-check.mjs`. Touch
`docker/opencode/Dockerfile`, `bin/code`, `bin/codesh`,
`bin/trich-opencode.mjs`, `m5/container-launch.mjs`, or
`js/main-code-server.mjs` only if a concrete test-proven defect requires it.
Conflicts: independent of active cards 043/045/049 and docs-only 065/071
(host-test card 054 is merged `0b4689b26`); new root tests are new files (do
not edit shared test libs); `bin/trich-opencode-check.sh` and
`m5/container-launch-check.mjs` are not active. If 048 lands
first, keep its candidate/default-mount changes intact. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Protect the host from agent-container OOMs with deterministic regression tests
around the new memory/PID limits and the bounded ShellCheck wrapper. Commit
`ff548af02` added both safeguards, but the wrapper has no test coverage and the
native callers only assert the default limit strings.

## Current state (verified on main `40acfd5d2`; unchanged on `132cd4d96`)

- `ff548af02` added `docker/opencode/bin/shellcheck` (133-line Python wrapper):
  it resolves `TRICH_SHELLCHECK_REAL` (default `/usr/local/libexec/shellcheck`
  from pinned ShellCheck 0.12.0), inserts
  `--extended-analysis=false` unless the caller explicitly passed an
  extended-analysis option or an info arg (`-V`/`--version`/`-h`/`--help`/
  `--list-optional`), enforces `TRICH_SHELLCHECK_MAX_MIB` (default 512) and
  `TRICH_SHELLCHECK_TIMEOUT` (default 30s) with process-group kill and exit
  124/137, and warns/falls back on invalid env numbers. `Dockerfile` copies
  `docker/opencode/bin/` to `/usr/local/bin`; `global-AGENTS.md` tells agents to
  use it. A repository-wide grep finds no test referencing the wrapper,
  `TRICH_SHELLCHECK_*`, default flag injection, timeout/RSS kills, or process
  group cleanup.
- `ff548af02` also added `--memory`, `--memory-swap`, and `--pids-limit` to
  Electron (`js/main-code-server.mjs`, `bin/code`, `bin/codesh`) and native
  paths (`bin/trich-opencode.mjs` `containerLimitArgs()`,
  `m5/container-launch.mjs`). Electron's
  `test/main-code-server.mjs` tests defaults and `TRICH_CODE_MEMORY`/`SWAP`/
  `PIDS` overrides; at 074 time native `trich-opencode-check.sh` checked only
  the then-defaults `4g`/`4g`/`4096`, and `m5/container-launch-check.mjs`
  checked only defaults (later `5c5326e06` raised the default memory cap to
  `8g` and aligned these tests/checks).
  There is no native test for `TRICH_CODE_SWAP` following a custom memory value,
  custom PIDs, empty env fallback, or the shell wrappers' env expansion.

## Requirements

1. **Bounded ShellCheck wrapper tests (no network/real Docker):**
   - Add a fast root test that uses a temporary fake `TRICH_SHELLCHECK_REAL`
     script to record argv/stdin and simulate success/failure. Cover: default
     `--extended-analysis=false` insertion; explicit
     `--extended-analysis=true`/`=local` preservation; `-V`/`--version`/
     `--help`/`--list-optional` pass-through without added flag; non-zero exit
     propagation; invalid/zero/negative `TRICH_SHELLCHECK_MAX_MIB` and
     `TRICH_SHELLCHECK_TIMEOUT` warnings + default fallback; wall-clock timeout
     kills the child process group, returns 124, emits the documented bounded
     message, and leaves no child alive; an over-RSS child is killed with 137
     and the RSS message; signals terminate the child group.
   - If any case exposes a real wrapper defect, fix it minimally while keeping
     the documented defaults/messages and `global-AGENTS.md` contract intact;
     do not weaken the bounds or bypass the wrapper.

2. **Native container limit overrides:**
   - Extend `bin/trich-opencode-check.sh` (and
     `m5/container-launch-check.mjs` where practical) to cover
     `TRICH_CODE_MEMORY`, `TRICH_CODE_SWAP` defaulting to custom memory,
     `TRICH_CODE_PIDS`, empty-value fallback, and both per-buffer/regular run
     args, without requiring a real container runtime. Assert the fake docker
     receives exact `--memory`/`--memory-swap`/`--pids-limit` values and the
     existing default assertions still pass. If practical, add a small
     fake-`docker` test for `bin/code` and `bin/codesh` env expansion; do not
     edit Electron production files unless a defect is proven.
   - Keep existing `test/main-code-server.mjs` coverage and avoid duplicate or
     flaky real-Docker tests; M5-T5 real container validation stays blocked.

3. **Keep tests cheap and deterministic:** no reliance on actual ShellCheck
   binary, network, Docker/Podman, or long sleeps; use small helper processes
   and bounded timeouts; clean up temp dirs/processes.

## Acceptance

- Run the new root test(s) through the repository test runner (e.g.
  `JOBS=1 ./bin/run-tests test/shellcheck-bounded.mjs ...`) PASS, plus
  `test/main-code-server.mjs` if touched.
- `bin/trich-opencode-check.sh` PASS; `node
  m5/container-launch-check.mjs` PASS (or documented exact runner
  command if it is invoked through another harness).
- `node --check` on any changed JS file; `shellcheck` on changed shell script
  (bounded wrapper) PASS.
- Report branch, commit hash, exact commands/results, wrapper/limit cases,
  any proven production fixes, and residual limitations. No host/logic-go/
  launcher-profile/bench source edits; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
  edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-074"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-074-oom-guards "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
