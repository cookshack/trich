# 050 — Global opt store: detect unsafe/missing-db directory state consistently

Status: done — merged `930db5007` (2026-12-22; unsafe global parent with absent DB detected consistently; profile/config/native checks ALL PASS)
Priority: p2
Area: profile option store / global opt layer safety / diagnostics / tests
Verified against: main `61ffa3319` (2026-12-22, includes merged todo 044)
Touches: `bin/trich-profile.mjs`,
`bin/{trich-profile-check.sh,trich-profile-config-check.sh,trich-check.sh,README.md}`
only if needed for tests/docs. No host-wayland or logic-go source changes.
Conflicts: launcher/profile files serialize with 044/045/046 and any active
launcher card; keep 044's `--global` CLI/precedence/fast-path behavior
unchanged. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Close the todo 044 safety/diagnostic gap where an unsafe global-store parent
directory is reported as a normal absent store whenever `global.db` is missing.

## Current state (found reviewing todo 044 on `61ffa3319`)

- `inspectGlobalPath()` in `bin/trich-profile.mjs` does
  `Fs.lstatSync(global.db)` first and returns `{state:'absent', safe:true}`
  immediately on `ENOENT`, before inspecting/validating the sibling
  `<XDG_CONFIG_HOME>/trich` directory at all. If that directory exists
  but is group/other-writable, a symlink, wrong-owner, or non-directory with
  no `global.db`, read-only inspection treats the store as healthy/absent.
  Reproduced on `61ffa3319` with `XDG_CONFIG_HOME` containing a `770`
  `logic-go/` directory and no `global.db`:
  - `trich-profile --global opt list --json` succeeds and prints empty values
    instead of refusing the unsafe store;
  - `trich doctor` prints `[info] global options: absent (...)` with no
    `global_store_invalid` warning;
  - `trich-profile-config.mjs --profile Main --no-write` emits only
    `init_missing`, no `global_store_invalid`.
- Existing tests only cover an unsafe global *directory* when `global.db`
  already exists (`trich-profile-check.sh` chmods the directory after seeding
  the DB); the absent-DB case and doctor/status/config/launch behavior for an
  unsafe directory are untested.
- Todo 044 requires: "Invalid/unsafe/corrupt global store yields a generic
  warning (code only, never values) and acts as no global layer; `doctor`/
  `status` report global presence/safety and opt count from metadata only",
  while a genuinely missing global store is normal and read commands must not
  create the dir/file.

## Requirements

- Fix `inspectGlobalPath()` (and any shared global-inspection callers) to
  inspect/validate the global parent directory even when `global.db` is absent:
  a normal absent DB under a safe/absent directory stays `absent` with no
  warning/no creation; an existing but unsafe (077 permissions, group/other
  writable, symlink, non-directory, wrong owner/unavailable) directory yields
  a generic invalid/unsafe state with `GLOBAL_WARNING_CODE` (no values).
  Preserve the no-create rule for every read path (`--global path`/get/list/
  delete-absent, launch, `doctor`, `status`, `loadProfileConfig --no-write`).
- Make behavior consistent across all consumers: `trich-profile --global opt
  get/list/delete` must not silently succeed as absent on an unsafe directory
  (generic refusal/error, no creation, no value leak); `--global opt set` keeps
  its existing safe-create/refusal behavior; `doctor`/`status` human and
  `--json` report the unsafe state/warning (metadata only, no values);
  `trich-profile-config.mjs` and the launcher include only the generic
  `global_store_invalid` warning and continue without the global layer.
- Add regression coverage in `trich-profile-check.sh` and
  `trich-profile-config-check.sh` and, if launch warning matters, a small case
  in `trich-check.sh`: absent DB + unsafe/group-writable or symlink
  global directory must trigger the generic warning/refusal across CLI,
  config loader, doctor/status (and launch if covered), must not create
  `global.db`, and must not leak any option value/secret. Keep the existing
  absent-under-safe-dir no-warning/no-create case PASS.
- Update `bin/README.md` only if behavior/prose needs clarification; do not
  weaken existing safety, precedence, fast-path, or non-leak checks.

## Acceptance

- Reproduced case now fails safely (`global_store_invalid`/unsafe refusal or
  warning as appropriate; no creation; no value leak) while a genuinely absent
  store under a safe directory remains absent/no-warning/no-create.
- `bin/trich-profile-check.sh`,
  `bin/trich-profile-config-check.sh`, and
  `bin/trich-check.sh` ALL PASS (report exact commands/
  sections; include focused unsafe-dir absent-DB cases and existing checks).
- Report branch/hash, files changed, behavior matrix (safe-absent vs unsafe-
  absent across CLI/config/doctor/status/launch), residual risks; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-050"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-050-global-unsafe-dir "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/behavior matrix, and residual risks to the lead.
