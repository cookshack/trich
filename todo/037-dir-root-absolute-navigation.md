# 037 — Dir root `/` / absolute directory navigation works (not blank)

Status: done 2026-12-24 — merged `1df05f5f0` (canonical `/` Dir paths `/name` not `//name`, parent omitted at root instead of `.`, up root refresh no-op, back/history, child-path normalization across listing/selection/enter/open/marks/reveal/file ops/watcher, root watcher immediate top-level only; host C-x d / submit root not first child, absolute parent preservation, marked-child mapping, host prompts/commands; new `dir_root_test.go`/`133-dir-root.sh` + path-access/PROTOCOL/README docs; lead gates: logic-go 55/55 PASS 22.1s (first run hit transient service-responsive idle-scan threshold 4>3, clean rerun PASS), focused 133/086/089/117/096 x2 PASS, full host check 77/77 PASS 36.5s; residual: root watcher top-level only, lexical `../..` attempt paths retained, permission-denied conditional on non-root)
Priority: p1
Area: Dir listing / navigation / path access (owner direction 075)
Verified against: main `4b8eb60d3` (2026-12-23; 075 path-attempt policy merged `2241296d3`, host prompt path attempts updated `3c082250f`, 048/094/089/090 merged)
Touches: `logic-go/{dir.go,dir_place.go,fileops_confine.go,views.go,PROTOCOL.md,path-access-check.mjs,dir-check.mjs,dir-bulk-check.mjs}` (rename/list changes only where needed; avoid `view_ops.go` while active 059 owns it); `host-wayland/{host_prompts.c,host_commands.c,service-client.c,service-client.h,wayland-host.c,tests/086-open-prompts.sh,tests/*.sh,README.md}` for host root-prompt coverage. No confinement reintroduction.
Conflicts: **Hard deps:** none (075 merged). **Hard file conflicts:** active 059 logic-go owns `views.go`/`service.go`/`PROTOCOL.md`/`README.md`/`test.sh` (wait/clear or explicit split; dir.go/dir_place.go/fileops_confine.go/path-access-check.mjs root fix is disjoint if scoped there); active 036 host owns `wayland-host.c`/host tests/README (host prompt tests wait/clear or split); 048/094/089/090 merged baselines. **Doc-only coordination:** logic-go/host README/test numbering. Preserve 075 path-attempt policy: do NOT implement `path_escapes_workspace` or confined-root rejections; keep non-path safety, structured OS errors, secret/token redaction, and canonical `.state`/`.frame`/`.trace` unchanged. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner feedback / current state

Owner feedback (2026-12-22): "trying to dir / it's just blank". The original
blank path came from pre-075 workspace confinement (`normalizeDirPath()` rejected
leading `/`; host `open-dir` rejected absolute paths). After merged 075, planner
verified on `17b6c0c71` with a fresh service work root:
- `open-dir path:"/"` returns `ok:true`, `title:"Dir /"`, 19 root entries, and
  `dir up` from `/` stays at `/` (no failure).
- However the root listing is not canonical: `listing.parent` is `"."`
  (`buildDirListing` forces `Parent="."` when `dirParentPath("/")` returns empty),
  and entry/selection paths are `"//tmp"`, `"//dev"`, etc.
  `statDirEntriesFromFdBudgetCancel` builds `childRel = rel + "/" + name` even
  when `rel == "/"`, and root selection path becomes `"//tmp"` instead of
  `"/tmp"`. These feed selection, marks/reveal/watch/open flows and can render
  or compare non-canonical paths.
- Host prompt normalization (`host_file_path_normalize`) now preserves `/` and
  absolute/`..` attempts and sends them to the service (`3c082250f`), and
  `path-access-check.mjs` covers outside-workspace absolute/traversal/symlink
  Dir attempts, but no dedicated test asserts `open-dir "/"` listing/title/
  parent/selection/up/back or host `C-x d /` opens a root Dir (not blank);
  `dirParentPath("/")` returns empty while `buildDirListing` substitutes `.`.
- Electron Bred `js/dir.mjs` can list `/` (filesystem is truth for Dir per D19).

## Requirements

- Make root/absolute Dir paths canonical and consistent through the existing
  075 path-attempt policy:
  - Opening `/` (service `open-dir` and host `open-dir` prompt/command) lists
    root entries with canonical absolute paths (`/tmp`, not `//tmp`) in entries
    and selection; title/status readable (`Dir /`); root `parent` metadata does
    not claim workspace `.` as parent (omit/empty or documented root semantics),
    and `up`/parent at `/` is a safe no-op; `back`/history returns correctly
    between `/` and previously visited directories.
  - Canonicalize child-path joining for absolute roots without changing
    workspace-relative `.`/`sub` behavior; counter/selection/marks/reveal/watch/
    open/enter use canonical paths. Preserve bounded/windowed listing, async
    large-listing path, sort/filter/watch behavior, and normal OS errors for
    denied/missing/non-dir paths.
  - Follow 075: do not reintroduce app-level workspace confinement or
    `path_escapes_workspace`; keep control-byte/drive-syntax validation, read-only
    role behavior, secret/token redaction, and visible structured errors instead
    of blank prompts/status.
  - Update `PROTOCOL.md`/README path/root semantics if needed; keep canonical
    v0 fixtures and `.state`/`.frame`/`.trace` unchanged.
- Tests: Go/check coverage in `path-access-check.mjs` (or focused Dir check) for
  `open-dir "/"` listing/nonblank/title/selection canonical `/...`, parent/up/
  back at root, refresh/watch/read-only and denied path errors, token non-leak;
  host headless `C-x d` submit `/` opens root Dir (not blank), renders rows/
  status/PPM, pointer/key navigation and visible OS/structured error messaging;
  preserve existing `@home`/`~`/`@samples`, goto-home/goto-trich, workspace-
  relative open-dir/open-file, and Dir watch/file-ops checks.
- Keep changes disjoint from active 059 logic-go `views.go`/`PROTOCOL.md`/
  `README.md`/`test.sh` where possible (logic-go Dir root fix/tests in
  `dir.go`/`dir_place.go`/`fileops_confine.go`/`path-access-check.mjs` can
  land first; host prompt coverage waits for active 036).

## Acceptance

- `logic-go/test.sh` passes (plus focused `path-access-check.mjs`/
  Dir checks); focused host Dir/prompt scripts pass twice (include
  `086-open-prompts`, `089-dir-ops`, `117-dir-windowed`, `096-samples`) once
  active 036 host files are clear or split.
- Report branch, commit hash, exact test results/PPM/log evidence, root/absolute
  path policy and residual path/OS limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-037"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-037-dir-root "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
