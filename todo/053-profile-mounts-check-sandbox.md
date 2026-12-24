# 053 — Repair `trich-profile-mounts-check.sh` sandbox after Makefile service-freshness check

Status: done — merged `4ca7d73da` (2026-12-22; mounts check sandbox fixed, `trich-profile-mounts-check.sh` ALL PASS)
Priority: p0
Area: launcher check regression / profile mounts test harness
Verified against: main `931e152bc` (2026-12-22, includes todo 029/044)
Touches: `bin/trich-profile-mounts-check.sh` only.
Conflicts: disjoint from launcher source and other bin checks
(`trich`, `trich-profile*`, `trich-check.sh`, `trich-profile-e2e-check.sh`
belong to 044/046/048 and other tracks); do not change launcher behavior, only
repair this check's sandbox/setup. No host-wayland, logic-go, or bench files.
Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Restore the profile-backed mount-selection launcher regression check on
current main. It currently fails before testing any profile-mount behavior
because its sandbox predates todo 029's launcher service-freshness input check.
Keep the test meaningful (profile `code.mounts.extra` read/validation/precedence,
service argv forwarding, reuse/mismatch/restart/cleanup, and mounts resolver
parity) rather than weakening or skipping the launch.

## Current state (reproduced on main `931e152bc`)

- `./bin/trich-profile-mounts-check.sh` prints
  `check: PASS help documents profile mounts merge/precedence/private file`
  then exits 1:
  `trich: service binary is stale/missing (missing or unreadable service build input: /tmp/opencode/trich-profile-mounts-test.<pid>/sandbox/logic-go/Makefile); GO=/nonexistent/go is not an executable Go toolchain. Build it in the dev container: make -C logic-go build (or set GO=/path/to/go).`
  followed by `check: FAIL profile mounts launch failed`.
- The sandbox setup (~lines 88-104) creates
  `$SB/logic-go/.build`, copies `go.mod` and `*.go` plus the
  prebuilt `.build/trich-service`, then `touch`es that sandbox binary. It does
  **not** copy `logic-go/Makefile` (nor optional `go.sum`). Launcher
  `serviceBinaryRebuild()` now always requires `Makefile` and checks `go.sum`
  when present (todo 029); missing input intentionally means stale/missing and
  triggers toolchain preflight, which fails under the test's
  `GO=/nonexistent/go`.
- Other launcher checks updated their sandboxes for this requirement:
  `trich-check.sh` copies `$REPO_ROOT/logic-go/Makefile` in its
  sandbox sections before touching the prebuilt binary (e.g. lines ~743,
  1478, 2605, 3044, 3615, 4825) and `trich-check.sh` section 56 covers
  Makefile freshness. `trich-profile-mounts-check.sh` was missed.

## Requirements

- Update the sandbox setup to mirror a current service source tree for
  freshness: copy `logic-go/Makefile` (and `go.sum` if present)
  alongside `go.mod`/`*.go`, and ensure the copied prebuilt service binary is
  touched newer than all copied inputs so `--no-build`/preflight succeeds with
  `GO=/nonexistent/go` exactly as intended.
- Run the whole script again; fix any follow-on sandbox drift from todo 044
  (global option layer/profile-config/launcher changes) only inside this test
  script, without touching launcher or profile implementation. Keep all
  existing assertions/sections (help, profile value validation/precedence,
  service argv forwarding, reuse mismatch, restart/failed-start/stop cleanup,
  mounts resolver parity, secret/token non-leak) and fake Weston/host/service
  isolation.
- Do not delete assertions or skip profile-mount coverage; no canonical
  worktree binaries should be modified by the test.
- Preserve the C host + Go logic-service split, canonical contracts, and
  029 launcher fast-path/timing behavior.

## Acceptance

- `bin/trich-profile-mounts-check.sh` PASS (all sections, exit 0).
- No leftover fake Wayland/service/Weston processes or temp dirs after
  success/failure.
- Report branch, commit hash, exact commands/results, and residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-051"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-051-mounts-check "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/results, and residual risks to the lead.
