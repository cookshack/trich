# 075 — Remove app-level workspace path confinement; delegate access to OS/Docker/mounts

Status: done: merged `2241296d3` (removed app-level workspace path confinement in logic-go/host/slice; added path-access-check with outside paths + OS-denied no-mutation + legacy checks; updated SYMBOLS/PROTOCOL/READMEs and host/Go/slice tests; logic-go 54/54 PASS, host check PASS, focused host tests PASS, path-access-check 20/20 PASS; m5 --with-workflow all non-oracle stages PASS; oracle stage unavailable in worktree due to missing Electron binary in untracked node_modules)
Priority: p0
Area: native service + host path policy / Dir and file operations
Verified against: main `92c7ad5fb` (2026-12-22; confinement code unchanged through
`92c7ad5fb`, owner report on Dir `t` + symlinks; `SYMBOLS.md` landed `bc21e1fec`)
Touches: `logic-go/{service.go,dir.go,dir_place.go,dir_file_ops.go,dir_async.go,dir_watch.go,fileops_confine.go,file_watch.go,home.go,core.go,view_ops.go,save.go,saveas.go,saveall.go,shell.go,workspace_search.go,goto_definition.go,PROTOCOL.md,README.md,SYMBOLS.md,*_test.go,*check.mjs}`;
`agent-cli/semantic-demo.mjs` (test expectation update only);
`slice/trich_slice.c` (if legacy v0 path behavior must match);
`host-wayland/{host_prompts.c,host_commands.c,service-client.c,README.md,tests/*.sh}`.
No launcher/profile/container mount-selection policy changes except docs that
describe the boundary; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: large logic-go+host track; 049/045/043/057 are merged. Serialize
with queued logic-go/host cards 059/060/066-070/076-078/081/087 and all host
cards; 065/071 contracts are merged,
and `SYMBOLS.md` (065) confinement text must be updated here or by 066-070
(081 waits for this card's SYMBOLS edit/merge). Queued 037 and the
workspace-confinement portions of 048/065-070 must be re-read against this
card before launch. Preserve
capability/role checks, token/secret redaction, container mount selection
(D25), atomics/no-partial-copy behavior, and canonical relative-path fixtures;
only app-level path-confinement policy changes.

## Owner direction

Owner report (2026-12-22): pressing `t` in Dir produced `path escapes workspace`
because the listing contained symlinks. Owner direction: **"trich should be able
to try access anything; the underlying os/docker/fs/agent/harness controls
determine whether that works."**

Trich's service/host must therefore stop treating `--work` / profile roots as a
security allow-list. Trich attempts the requested filesystem operation (absolute
paths, `..`, symlinks resolving outside the workspace/profile roots, paths in
other host directories) and lets the OS permissions, filesystem, container
mounts, and harness decide success or the structured failure. Isolation for
agent containers continues to come from which directories the launcher mounts
(D25), not from a second workspace-root check inside Trich.

## Current state (verified on main `e0fc26818`; code unchanged on `132cd4d96`)

- Service confinement is pervasive: `servicePathConfined`/
  `servicePathEscapes`/`workspaceConfineOK` in `logic-go/service.go`;
  `normalizeDirPath`, `dirConfine`, `preflightOpenDir`, `preflightDirOp`,
  `readDirEntriesBudgetCancel` in `dir.go`; `fileops_confine.go` confined-root
  descriptors; `save.go`/`saveas.go`/`saveall.go`/`core.go` resolve/open/save
  checks; `view_ops.go` open-file checks; `shell.go` cwd checks; `home.go`/
  `dir_place.go` alias/root checks; `goto_definition.go` tag path checks;
  `workspace_search.go` path checks. Errors use `invalid_path`/`invalid_request`
  with messages such as `path escapes workspace` / `directory path escapes
  workspace` / `save-as path escapes workspace`.
- Host prompts reject outside-workspace paths in `host_prompts.c`
  (`host_file_path_confined`, `path_escapes_workspace` for open-file/open-dir/
  save-as/revert) and host Dir `t` toggles every visible row through `dir mark`
  requests; symlink rows that resolve outside `--work` can hit the service's
  `preflightDirOp`/`dirConfine` rejection.
- Existing checks deliberately assert rejection of escaping paths:
  `logic-go/confinement-check.mjs`, `socket-check.mjs`, `dir-sort-check.mjs`,
  `dir-check.mjs`, `dir-fileops-check.mjs`, `fileops_audit_test.go`,
  `dir_async_test.go`, `view_ops`/save tests, plus host prompt/Dir tests
  (`086-open-prompts`, `089-dir-ops`, `114-open-line-dir`, `117-dir-windowed`,
  `096-samples`, `030-unified`, `m4`/`m5` as needed). Symbol-nav cards 065-070
  and queued card 037 also describe workspace confinement and must be treated
  as superseded on that point.

## Requirements

1. **Service path policy: allow the attempt, return OS truth.**
   - Remove workspace/profile-root allow-list checks from file and Dir
     operations: `open`/`open-file`/`save`/`save-as`/`save-all`/`revert-buffer`/
     `open-dir`/`dir` (all actions including `mark`, `clear-marks`,
     `delete-marks`, `copy-marks`, `create`, `mkdir`, `rename`, `delete`,
     `copy`, `chmod`, `touch`, `link`, `reveal`, navigation/watch), shell cwd,
     workspace-search path, and goto-definition tag targets. Absolute paths,
     `..`, and symlinks that resolve outside `--work`/profile roots must be
     attempted normally when the OS permits them.
   - Keep `--work` and profile roots as defaults/bases (relative-path
     resolution, initial Dir, default shell cwd, default search root, UI
     aliases) rather than security boundaries. Preserve `@home`/`@samples`
     aliases where useful, but do not reject ordinary paths because they leave
     a root.
   - Preserve non-confinement safety/correctness: reject NUL/control bytes,
     preserve atomic write/fsync/no-partial-copy/no-overwrite semantics,
     existing conflict/stale `base_seq` behavior, read-only/edit/command role
     checks, capability checks, bounded output/process caps, and token/secret
     redaction. Only the app-level "path escapes workspace"/confined-root
     rejection policy is removed. Use OS-normal path semantics (including
     following symlinks) so permission/not-found/not-directory errors surface
     naturally; no root-relative descriptor escape rejection.
   - Keep Dir watcher/marks/async behavior for accessible paths, including
     symlink entries and outside-workspace Dir views; fix the reported Dir `t`
     (`dir mark` over visible rows) so symlink entries are not rejected merely
     for pointing outside the workspace. Keep Dir windowed/async budgets and
     queue behavior intact.

2. **Host path policy: accept the user's path attempt.**
   - Remove/relax `host_file_path_confined` and `path_escapes_workspace`
     rejection in open-file/open-dir/save-as/revert and any related prompt
     paths; support `/` and general absolute paths, relative paths with `..`,
     and symlink paths. Normalize/control-byte-check as needed, send the
     request to the service, and let structured OS/service errors surface
     visibly instead of blocking locally.
   - Keep visible clean prompts/errors, token/secret redaction, pointer/script/
     command hooks, and existing canonical `.state`/`.frame`/`.trace` behavior
     for existing relative-path scenarios. Update `host-wayland/README.md`
     path-policy text and tests to match.

3. **Docs and tests:**
   - Update `logic-go/PROTOCOL.md` (workspace confinement section and affected
     op rows), `logic-go/README.md`, `logic-go/SYMBOLS.md` (path
     representation/confinement/restore/import sections), `host-wayland/README.md`,
     and the affected cards/README notes to state the new boundary:
     OS/Docker/mounts control access; Trich attempts paths and reports
     OS/structured errors. `SYMBOLS.md` landed in `bc21e1fec` (065) after this
     card was drafted; update its confinement clauses so 066-070 do not inherit
     contradictory rules. Keep the container mount-selection policy (D25)
     documented as a separate control.
   - Replace confinement-denial assertions with positive tests for accessible
     outside-workspace paths (absolute, `..`, symlink file+dir target),
     read/write/save-as/revert/open-dir/dir mark-copy-delete-chmod-touch-link/
     watcher/reveal/shell cwd/search/goto-definition; add OS-denied cases
     (missing/permission/directory-vs-file) with structured no-mutation/no-
     partial-write assertions. Update `confinement-check.mjs` (rename or
     re-scope to path-access-check as appropriate), Go tests, `socket-check`,
     host focused tests, and `m4`/`m5` expectations that assert old denial
     strings. Keep canonical relative-path contract/oracle fixtures unchanged
     unless a deliberate recorded behavior change is required.
   - Verify legacy v0/C-slice behavior: either align `core.go`/`slice/
     trich_slice.c` path attempts or explicitly document the boundary for the
     legacy slice; do not silently diverge C/Go on paths used by canonical
     scenarios. Report any unavoidable legacy contract impact to the lead.

## Acceptance

- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  PASS (including reworked path-access/confinement checks; list exact stages).
- Focused host Dir/prompt/path tests PASS twice; `make -C
  host-wayland check` PASS once (report timing/JSON). If host files
  changed, include `089-dir-ops`, `086-open-prompts`, `114-open-line-dir`,
  `117-dir-windowed`, `096-samples`, and `030-unified` in focused runs.
- `m5/check.mjs --with-workflow` (or documented lead-approved
  scope) PASS after updating expectations; `m4/combined-host.sh` PASS if
  touched.
- Demonstrate the owner bug: Dir containing a symlink to an outside-workspace
  file/dir allows `t`/mark and read/write/open/save-as where OS permits, and
  returns normal OS error (not `path escapes workspace`) when denied.
- Report branch, commit hash, exact commands/results, changed boundary
  behavior, legacy-slice note, and residual limitations. No
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits; lead records the design
  decision.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-075"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-075-path-access "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one trich commit (or report if the lead splits C-slice/legacy
  work into a follow-up); report branch, hash, tests/results, evidence, and
  residual risks.
