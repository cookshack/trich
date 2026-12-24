# 097 — Container entrypoint overrides keep PID 1 reaping

Status: done: merged `97f9edd59` (rebased onto main; `--init` added on every entrypoint override in bin/codesh and trich-opencode.mjs; default image-entrypoint paths keep no double init; fake-runtime/argv/reaping tests PASS: run-tests 34/34, trich-opencode-check ALL PASS, m5 container-launch-check PASS, shellcheck/browser syntax PASS; docs updated)
Priority: p1
Area: dev-container launch / PID 1 reaping / container regression tests
Verified against: main `17b6c0c71` (2026-12-23; tini changes `7c5ea376b`/`2a12997ec`, Dockerfile ENTRYPOINT tini)
Touches: `bin/codesh` (and `bin/code` only if policy needs alignment); `bin/trich-opencode.mjs`, `bin/trich-opencode-check.sh`, `test/code-container-limits.mjs`, `m5/container-launch.mjs`/`container-launch-check.mjs` only for argv/reaping assertions; `bin/README.md`, `m5/README.md`, or `docker/opencode/Dockerfile` comments only if wording needs alignment. No host/logic-go/launcher production changes and no protocol/canonical-fixture changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 048 declares `bin/trich-opencode.mjs` and `bin/README.md` (WIP `3ada77847` has not modified either yet; lead may assign explicit file ownership or land after 048 clears them); outer root `bin/codesh`/`test/code-container-limits.mjs` and `m5/container-launch*` are not edited by 048. **Doc-only coordination:** merged 074, active 048, queued 095/096. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Every Trich/openCode container must keep an init process as PID 1 so adopted orphans are reaped and signals are forwarded. Without it, long-lived `codesh`/custom-image containers accumulate zombies until `--pids-limit` makes forks fail with EAGAIN.

## Current state

- `7c5ea376b` switched the image to `ENTRYPOINT ["/usr/bin/tini", "--", "opencode"]` and removed `--init` from `bin/code`, `bin/codesh`, `js/main-code-server.mjs`, and `m5/container-launch.mjs`; `test/code-container-limits.mjs` and `test/main-code-server.mjs` now assert that default paths do not pass `--init`.
- Relying on image `tini` only works while the image ENTRYPOINT is untouched: Docker `--entrypoint` replaces the image ENTRYPOINT. Two launch paths override it:
  - `bin/codesh` runs `docker run ... --entrypoint bash ... opencode-bred` (and `m5/container-launch.mjs` default path keeps the image entrypoint).
  - `bin/trich-opencode.mjs` `buildBufferRunArgs` and `buildRunArgs` push `--entrypoint o.opencodeBin` whenever `--opencode-bin`/metadata `opencode_bin` is set (custom image path).
  Those containers currently have no tini and no `--init`; PID 1 is bash/opencode/the custom binary.
- Coverage gaps: `test/code-container-limits.mjs` only checks `--entrypoint` presence for `codesh`, never reaping; `bin/trich-opencode-check.sh` custom-image check asserts `--entrypoint` but no reaping; `m5/container-launch-check.mjs` removed the `--init` assertion without adding a default-image-entrypoint invariant.
- `bin/code`, `js/main-code-server.mjs`, `m5/container-launch.mjs`, and default `trich-opencode` runs keep the image ENTRYPOINT tini, so adding `--init` there would double-init.

## Requirements

- Restore PID 1 reaping for every container run that sets `--entrypoint`: preferably pass runtime `--init` whenever the entrypoint is overridden (works with custom images that may not include tini), or explicitly wrap with tini where the image is known to contain it. Keep default image-entrypoint paths free of double init unless a concrete reason is documented.
- Preserve `--opencode-bin` custom image/entrypoint semantics, metadata `opencode_bin`/`entrypoint` resume matching, mount/limit/security argv, `bin/codesh` workspace/env mounts and interactive behavior, and avoid new dependencies.
- Add deterministic fake-runtime/fake-docker regression assertions: `bin/code` keeps image tini with no double init; `bin/codesh` has an init/reaper; `trich-opencode` default run keeps the image entrypoint with no double init while custom `--opencode-bin` runs have reaping; `m5/container-launch.mjs` default run keeps the image entrypoint (no `--entrypoint`, no double init) or an equivalent explicit check. Update existing argv expectations, and document the entrypoint-override rule so future launch paths do not regress.
- Keep tests cheap and deterministic (no real Docker/Podman/network/long sleeps); report any residual custom-image assumptions.

## Acceptance

- `./bin/run-tests test/code-container-limits.mjs test/main-code-server.mjs` PASS (or per-file runner equivalent); `bin/trich-opencode-check.sh` PASS; `node m5/container-launch-check.mjs` PASS; `shellcheck` on changed shell scripts PASS.
- Report branch, commit hash, exact commands/results, affected argv/reaping paths, and residual limitations. No host/logic-go/launcher protocol or canonical-fixture edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-097"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-097-container-reaping "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence, and residual risks.
