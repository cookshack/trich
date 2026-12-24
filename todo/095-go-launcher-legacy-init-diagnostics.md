# 095 — Go launcher legacy-init diagnostics must report persisted/global effective config

Status: done: merged `e414f5a26` (rebased onto main; legacy-only init.mjs status/doctor/JSON report persisted/global effective source, counts, warnings, merged global/profile mounts without JS eval; launcher legacy tests PASS; go test ./... PASS; trich-check second run ALL PASS after transient first launch failure; docs aligned)
Priority: p2
Area: launcher/profile diagnostics / legacy init compatibility / Go parity
Verified against: main `43953c0c6` (2026-12-23; 085 merged `fdbc7a512`; 083 `2734c95ec`, 084 `6a9050315`, 086 merged `148865b85`; 048 active base `148865b85`; 094/096 ready)
Touches: `logic-go/internal/launcher/{profile_diag.go,launcher_test.go,parity_test.go if needed}`, `logic-go/README.md`, and `bin/README.md` only if diagnostics wording needs alignment. No legacy JS evaluation/Node spawning, no profile-store/global-read security changes beyond 094, no service/host production behavior changes.
Conflicts: **Hard deps:** none (085 `fdbc7a512` provides Go launcher baseline and legacy-init fallback).
**Hard file conflicts:** `logic-go/internal/launcher/launcher_test.go` overlaps active 048 WIP and queued 096; wait for 048/096 or split explicit file ownership. Active 048 also edits `commands.go`/`doctor.go`/`service.go`/`supervisor.go` in the same launcher package, so coordinate package checks even though `profile_diag.go` itself is distinct.
**Doc-only coordination:** shared `logic-go/README.md`/test.sh and `bin/README.md` wording with 048/090/094/096 — not a launch blocker once the shared test file is free; lead integrates shared docs. Preserve 083 legacy init policy/conversion warning/no-Node daily path, 084 store schema/lock/security, 044/045 option layers, 085 fast path/service/restore/redaction, and 075 path policy. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make `trich status`/`doctor`/`status --json` profile diagnostics agree with
the actual Go launcher behavior for legacy-only `init.mjs` profiles: the
launcher does not evaluate `init.mjs`, emits the actionable `legacy_init_mjs`
warning, and continues with persisted profile and global options/state. Today
diagnostics report `effective=unavailable` with zero option/command counts and
can skip global-only mounts even though launch uses those persisted layers.

## Current state (found reviewing merged 085 on `94f8a32f8`)

- `bin/README.md` (legacy init policy, around line 519) documents:
  when a profile has only legacy `init.mjs`, launch emits an actionable warning
  with conversion command, uses persisted/global options with warning code
  `legacy_init_mjs` (no init options/commands/bindings/places loaded), and
  `doctor` reports the conversion next step.
- `prepareProfileConfig` in `logic-go/internal/launcher/profile_state.go`
  implements that fallback for `eval.LegacyOnly`: it uses
  `lp.persistedOptions`/`lp.persistedStateRaw` plus the global layer and adds
  `legacy_init_mjs` to profile-config warnings while never evaluating the JS.
- `buildProfileDiagnostics` in `logic-go/internal/launcher/profile_diag.go`
  sets `out.Init.State = "unavailable"` and `Code = "legacy_init_mjs"` for
  legacy-only init, but its effective-config branches only handle `initOK`,
  `Init.State == "missing"` with db ok/absent, and an `else` fallback that sets
  `out.Effective.Source = "unavailable"` while printing
  `profile effective: source=unavailable options=0 commands=0 bindings=0
  places=0 roots=0`; it also only inspects effective mounts when
  `dbInfo.State == "ok"`, so global `code.mounts.extra` is missed when the
  profile store is absent.
- Review reproduction on merged 085 with a temp `Work` profile containing only
  `init.mjs` plus `profile.json` with `core.fontSize=17`:
  `trich status --profile Work --runtime ...` reported
  `db=ok(mode=0600) init=unavailable(legacy_init_mjs)
  effective=unavailable(options=0,...) mounts=none(...)`, while the profile
  store holds the option and the legacy fallback is what launch uses.
  `status --json` carries the same zero counts/source in its profile object.
- This is diagnostic/parity drift, not a launch crash: no Node process is
  spawned and the legacy warning/conversion step is already emitted. The fix
  must keep legacy init unreachable from evaluation and must not print option
  values, paths, or secrets.

## Requirements

- In `logic-go/internal/launcher/profile_diag.go`, handle legacy-only init
  (`Init.State == "unavailable"` and `Init.Code == "legacy_init_mjs"`) as a
  no-Node fallback consistent with `prepareProfileConfig` and the existing
  missing-init persisted/global branches:
  - compute effective options from global + persisted profile layers (and
    persisted state counts when the profile store is present, else zero state);
  - report `Effective.Source` as `persisted` when persisted profile content
    exists (including state/options), `global` when only global options exist,
    or `none` when neither has content, with the same option/commands/bindings/
    places/roots counts semantics as missing-init diagnostics;
  - include `legacy_init_mjs` (and any global-store warning) in
    `Effective.Warnings` so status/doctor surface it without leaking values;
  - validate effective `code.mounts.extra` from the merged global+persisted
    layers even when the profile store is absent, matching launch behavior;
  - keep `Init.Path`/`State`/`Code`/`Error` and the conversion next-step text
    intact, and never evaluate `init.mjs` or spawn Node.
- Add focused Go tests in `internal/launcher/launcher_test.go` (or a small
  new `*_test.go` in the package) covering:
  - legacy-only init with persisted profile option + persisted state entry:
    status/doctor diagnostics show the correct effective source/counts,
    `legacy_init_mjs` warning, no init commands loaded/evaluated, and no
    secret/option value leaked in output; profile-config launch fallback still
    matches;
  - legacy-only init with absent profile store but global option (including
    global `code.mounts.extra`): effective source `global`, option count and
    mounts validation reported without creating profile/global files;
  - legacy-only init with neither store options nor state: effective source
    `none` (not `unavailable`) and warning still present.
- Keep `status --json` profile schema fields/types stable/omitted-null
  semantics unchanged and keep existing declarative/missing/unsafe init tests
  passing. Update `logic-go/README.md`/`bin/README.md` only if needed to match
  actual diagnostic wording; planner owns queue/card updates.

## Acceptance

- For legacy-only init profiles, `doctor`, `status`, and `status --json`
  report effective persisted/global options, persisted state counts when
  present, global-only mounts validation, and `legacy_init_mjs` warning,
  matching the layers `prepareProfileConfig` actually uses; no Node process is
  spawned and legacy `init.mjs` is never evaluated.
- `CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local go test -count=1 ./...` in
  `trich` PASS (including focused new tests),
  `bin/trich-check.sh` PASS where the environment is green
  (record any pre-existing stale-host doctor environment issue), and
  `sh -n bin/trich` PASS; no new dependencies, no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
- Report branch/hash, files changed, exact commands/results, reproduction
  before/after output (synthetic temp paths only), and residual risks to the
  lead.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-095"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-095-legacy-diag "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Coordinate overlapping `logic-go/internal/launcher` tests/README wording
  with merged 085 `fdbc7a512`, active 094 Go store/README, queued 090 logic-go
  harness, queued 096 launcher logs follow-up, active 048 logic-go/README/test.sh overlap, and merged 086 `148865b85` bench/results docs.
  Do not duplicate 094's `profile_store.go` global-reader fix; keep legacy init
  code-free/Node-free.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact Go/launcher check commands and
  results, before/after diagnostic evidence, and residual risks to the lead.
