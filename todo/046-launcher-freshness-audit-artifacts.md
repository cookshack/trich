# 046 — Launcher freshness audit gaps and benchmark artifact provenance

Status: done — merged `d76f524b8` (2026-12-22; 70 host + 87 service freshness inputs, provenance-clean launcher artifacts; `trich-check.sh` ALL PASS)
Priority: p2
Area: launcher freshness checks / benchmark docs and result metadata
Verified against: main `ef3f278dc` (2026-12-22, includes todo 029)
Touches: `bin/{trich-check.sh,trich}` (only small
check/helper edits if needed), `bench/{bench.mjs,LAUNCHER.md,README.md}`,
`bench/results/launcher-029-*.json` (regenerate/sanitize).
No host-wayland or logic-go source changes.
Conflicts: launcher checks / `bin/trich` serialize with 044 and any
launcher card; bench files coordinate additively with 043/033. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Close the todo 029 acceptance/review gaps in the build-freshness regression
coverage and make the committed launcher benchmark artifacts clean,
distinguishable, and path/token-safe.

## Current state (found reviewing todo 029 on `ef3f278dc`)

- `bin/trich-check.sh` section 56 derives dependency names independently
  via `make -p -n`, but its `testDeps` list only covers `HOST_SOURCES`,
  `HOST_HEADERS`, `CLIENT_SOURCE`, `CORE_HEADERS`, `SYNTAX_HEADERS`,
  `CORE_OBJS` and `Makefile`. It *touches* `SYNTAX_DEPS` and
  `partition/syntax/build/libtrich_syntax.a` during setup but never adds them
  to the loop, and it never tests protocol XMLs (`WAYLAND_PROTOCOLS_DIR` /
  `XDG_SHELL_XML` / `VIEWPORTER_XML`) or the missing/unreadable build-input
  path (`rebuilt=1` with an actionable reason). The card requirement to
  "do the equivalent audit for `serviceBinaryRebuild()`" has no dedicated
  regression covering `logic-go/Makefile`, optional `go.sum`, `go.mod`,
  `*.go`, or missing/unreadable service source dir.
- Both committed `bench/results/launcher-029-before.json` and
  `launcher-029-after.json` carry identical `meta.gitHead` (`a55e5109b` dirty)
  and reversed timestamps (`after` 09:41:03Z, `before` 09:41:39Z); neither
  records which launcher variant was measured in `config` (only `direct_host`
  embeds an absolute `/home/matt/worktrees/1324a5c1-.../host-wayland/trich-host`
  path). `bench/LAUNCHER.md` cites a dangling pre-rebase hash
  `649160f21` instead of merged `242ef21c7`, and its prose about the before
  run containing an uncommitted realpath fix conflicts with the documented
  `5df10771c` baseline-sandbox reproduction command.
- `bench.mjs` `startupLauncher`'s secret check (`resultHasSecret`) marks the
  result failed and only deletes `run.tail`; if a token ever appears in another
  field (stage detail/error/reason/config) it could still be written to JSON.
  Need redaction/fail-before-write for the whole result.

## Requirements

- Extend the sandboxed freshness regression (no canonical worktree binary/mtime
  edits) to cover every Makefile-derived input category that drives a host
  rebuild: all `HOST_SOURCES`/`HOST_HEADERS`/`CLIENT_SOURCE`/`CORE_HEADERS`/
  `SYNTAX_HEADERS`/`CORE_OBJS`, `SYNTAX_DEPS`, `SYNTAX_LIB` newer than host,
  and protocol XMLs (point `WAYLAND_PROTOCOLS_DIR` at a sandbox dir). Add a
  missing/unreadable dependency probe expecting `rebuilt=1` with the path in
  the reason, and keep the up-to-date `rebuilt=0`/no-`make` assertion.
- Add an equivalent service freshness sandbox check covering `go.mod`,
  `Makefile`, all `*.go`, optional `go.sum`, and missing/unreadable service
  source dir / stale reason; avoid modifying canonical binaries.
- Regenerate `launcher-029-before.json`/`after.json` (or replace with clearly
  labeled `launcher-current.json` + documented pre-029 comparison) from a
  clean merged checkout so metadata distinguishes commit/status/variant,
  timestamps are ordered, and committed results do not contain absolute
  worktree/tool paths. Fix `LAUNCHER.md` hashes/prose/repro commands to match.
- Make the launcher benchmark secret guard redact/check the entire result
  before writing JSON (or fail before writing), not just `run.tail`; keep
  token-absence verification in results/logs.
- Update README/LAUNCHER docs if commands/flags change; do not weaken existing
  timing checks or add tight gates.

## Acceptance

- `bin/trich-check.sh` PASS (including expanded freshness probes that
  would fail if any listed category stopped triggering a rebuild or if
  up-to-date skipped make); no leftover services/Weston/temp dirs.
- Regenerated launcher result artifacts are clean/provenance-clear and contain
  no tokens/secrets or absolute worktree paths; `LAUNCHER.md` reproducible
  commands match; `bench.mjs launcher --runs 1 --warmup 0` still works and
  cleanup leaves no processes.
- Report branch/hash, files changed, coverage matrix, measurement results,
  residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-046"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-046-launcher-audit "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/results, and residual risks to the lead.
