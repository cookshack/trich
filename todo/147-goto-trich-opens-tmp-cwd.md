# 147 — `A-g e` (`goto trich`) opens the tmp buffer/wrong directory when active cwd differs from workspace root

Status: done 2026-12-25 — merged `627b052` (rebased `759b3c6`+`9946f05`+`f71bac4`+`e1c3acc`+`e8393a0`+`795c28d`+`627b052` onto d7c6579): host-only `A-g e`/`goto trich` fix — added `host_goto_abs_target` lexical absolute normalization; `host_goto_open_dir` sends absolute normalized checkout dir so `A-g e` opens resolved Trich checkout from every focused surface/buffer under 106 cwd (repo editable/Dir/subdir, ~/tmp Dir/file, outside workspace, profile go tmp, @home alias, splits, Markdown, output, Code, restored Dir/focus mismatch); `host_cmd_open_dir` sends absolute normalized host_file_root workspace base (fixes same 106 mismatch, updated 073/099/114 assertions); new focused `tests/172-goto-trich-cwd.sh` 475 lines; README/TEST-COVERAGE docs; worker gates focused 099/162/172/073/131 x2 PASS, 114/073/131/172/099/162 PASS, test-keys PASS, 31 affected scripts PASS; lead post-rebase focused 172/099/162/073/114/131/158 PASS; merged ff-only onto d7c6579, canonical host/Go rebuilt fresh; bench/tiers refreshed for 172 (with 169 ordering; 188 full/139 fast after 173). Residual: `open dir` now sends absolute workspace root path instead of relative `.`; documented/tests updated.
Priority: p1
Area: host goto trich/open-dir path resolution under per-buffer cwd + tests/docs
Verified against: main `7853253` (2026-12-25; planner sync #63, includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_commands.c,wayland-host.c if script goto path,host_internal.h,README.md,TEST-COVERAGE.md,tests/099-globalkeys.sh,test-keys.sh,tests/162-profile-go-cwd.sh,new focused goto-trich cwd test,affected Dir/cwd/PPM tests}`; `logic-go/{current_dir.go,dir.go,current_dir_test.go,dir_*test.go,PROTOCOL.md doc-only}` only if absolute/relative open-dir request contract needs a named fix; no logic service unrelated production changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **106** per-buffer cwd model (`current_dir`, relative open-dir/open-file/current-dir path attempts), **116** Dir absolute canonical path/header, **099/162** goto/profile-go tests, **124/064/070/127** preserve-only baselines; existing `host_cmd_goto_trich`/`host_goto_open_dir`/`host_app_dir_resolve`/`host_profile_relative_from_work` and logic `requestPathAttempt`/`handleOpenDir` are relevant. **Split required (named sections):** live **140** (profile go staying in place in Dir buffers) shares `host-commands.c` `host_profile_relative_from_work`/profile-go and logic `current_dir.go`/`requestPathAttempt`; 140 owns profile `go`/place commands and alias/base fixes, 147 owns `goto trich`/`host_goto_open_dir` (and any shared goto/Dir relative base helper) — coordinate exact shared helper/named function-hunk split or serialize; they likely fix closely related 106 relative-base mismatch, so lead may serialize or pair one worker if same files; live **129** (Dir host header/modeline) and **142/143** (logic Dir ops/sort) share Dir tests/commands in other functions — named split or serialize; live **138/139/141/145/146** share `host_commands.c`/host input/README/PPM tests in other functions — named ownership or serialize; live **098/132/135** logic service slices production-disjoint except named `current_dir.go`/`dir.go`/PROTOCOL tests; **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/130/132/135** (logic-only/runner slices; named `current_dir.go`/Dir tests split with 140), host cards only with named function/test-hunk splits or after serializing. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, redaction (no absolute app path leak beyond existing host_goto policy), 106 per-buffer cwd contract, 116 Dir header, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "a-g e something opens the tmp buf, as
though i ran a-g t". `A-g e` is default command `goto trich` ("Open the
Trich checkout directory"). It must open the resolved Trich app/checkout
directory whenever invoked from any focused surface/buffer (editable in
repo, Dir in repo, Dir/file in `~/tmp`, outside-workspace Dir/file, Go tmp
profile place `/home/matt/tmp`, split panes, Code/output/Markdown), never
the currently focused tmp Dir or `~/tmp` merely because the active buffer's
current dir is `/home/matt/tmp`.

## Current state

- `A-g e` dispatch: `host_input.c:3168-3190` global `A-g ` branch maps
  `A-g e` → `goto trich`, `A-g h` → `goto home`, `A-g d` → `goto
  definition`, `A-g l` → `goto line`; command table registers `{ "goto
  trich", ..., "A-g e", HOST_CTX_BOTH, host_cmd_goto_trich, ... }`
  (`host_commands.c:8131`). `host_cmd_goto_trich` (`host_commands.c:3813-
  3830`) resolves the app directory with `host_app_dir_resolve` (from
  `/proc/self/exe`: parent of `host-wayland` or `package.json` root) then
  calls `host_goto_open_dir(h, "goto trich", "trich", dir, "A-g e", src)`.
- `host_goto_open_dir` (`host_commands.c:3729-3805`): compares resolved
  `target_abs` against `h->host_file_root` (host `--work` or launch cwd,
  initialized in `host_file_root_init`). If equal → `rel="."`; if inside
  `host_file_root` → relative suffix; if `host_file_root=="/"` → strip
  leading slash; else → absolute `target_abs`. Sends `window_request
  op=open-dir fields="path":<rel>,"replace":true`, logs `host_goto
  command="goto trich" target=trich key="A-g e" path="<rel>" ...`.
- Logic-go `handleOpenDir` (`logic-go/dir.go:1174+`) resolves request path
  via `requestPathAttempt(req, rawPath)` (`current_dir.go:360-368`) →
  `requestCurrentDirBase` uses the **active view's current dir** by default
  (`viewCurrentDirAttemptFor`; editable file parent, Dir listing path,
  output cwd, Markdown parent, Code worktree, scratch fallback). `joinCwd
  Attempt(base, raw)` joins relative paths (including `"."`) onto active
  cwd; absolute paths are used as-is. Thus 106 made relative open-dir paths
  relative to active buffer cwd, while `host_goto_open_dir` still computes
  them relative to `host_file_root`.
- Reproduction model: launched with `--work /home/matt/src/trich` (or cwd
  checkout); app dir resolves `/home/matt/src/trich` == host_file_root → host
  sends `path="."`. If focused buffer is `go tmp` (`/home/matt/tmp` Dir or a
  tmp file/scratch cwd), service resolves `"."` against active cwd
  `/home/matt/tmp` → opens/stays in tmp Dir, looking exactly like `A-g t`
  (`go tmp` profile place). Similarly target inside host_file_root relative
  suffix (e.g. `host/wayland`?) can land wrong under active cwd; if app dir
  outside host_file_root sends absolute and would work. Owner local profile
  has `A-g t` → `go tmp` (`:tmp/` -> `/home/matt/tmp`) and no A-g e profile
  override; existing tests 099 cover `A-g e` only when active Dir/editable
  cwd equals work root (`host_goto path="."` success from editable; outside
  workspace test expects absolute path) and 162 covers profile go relative
  to active Dir cwd; no test covers `A-g e` while focused in tmp/outside
  cwd. `066`/106 README docs mention profile go relative to active cwd but
  goto trich still documented as workspace-relative when inside.
- `host_profile_relative_from_work` (`host_commands.c:6829-6945`) already
  implements 106-aware relative base for profile go commands: uses active
  current dir from `host_active_current_dir`/`host_current_dir_abs`, falls
  back absolute when alias/no base; `host_goto_open_dir` does not use it.
  Other host callers using host_file_root-relative `"."`/relative open-dir
  paths under 106 need audit (e.g. About app-dir link, edge commands, help
  links, recent/menu open-dir) to ensure they target intended absolute dirs.

## Requirements

1. **Fix `A-g e` / `goto trich` target resolution under 106.** Make
   `host_cmd_goto_trich`/`host_goto_open_dir` deliver a path that logic-go
   resolves to the exact resolved app/checkout directory from **any**
   active buffer cwd: preferably send the absolute normalized `target_abs`
   for goto trich (or compute target relative to active current dir using
   the same 106-aware logic as `host_profile_relative_from_work`, including
   alias/no-cwd fallback to absolute). Do not send `"."`/workspace-relative
   suffix computed from `host_file_root` unless service base equals that
   root. From work root, repo editable, Dir in repo, `go tmp` Dir or file
   in `/home/matt/tmp`, outside-workspace Dir, alias `@home` Dir, restored
   Dir, split pane with active cwd different, Code/output/Markdown surfaces,
   `C-x b`/focus changes, pressing real/script `A-g e` must open/replace
   active pane with the resolved Trich checkout Dir (title `Dir /home/matt/
   src/trich` or canonical equivalent, listing repo entries, no tmp dir).
   Keep `A-g e` from existing `goto trich` command/A-x/describe-key/profile
   overrides/script hooks working; preserve `A-g h` goto home (service
   bounded `@home`, test 099), `A-g d` definition, `A-g l` goto line;
   preserve `host_goto` log contract (workspace-relative path when inside
   host_file_root? decide/document: update log expectation to actual sent
   path; no absolute path spill beyond existing host_goto policy/escaped safe
   path, no secrets) and failure modes no-service/no_workspace/app_dir
   unavailable yells/no request.
2. **Audit sibling host goto/open-dir path helpers under 106.** Grep host
   command paths that build relative open-dir/open-file from `host_file_root`
   or literal `"."` assuming service resolves at workspace root (About App
   Dir/Workspace links, goto edge/parent, Dir open/root, open-dir prompt
   default, profile go helper) and fix any same mismatch where the host
   intends a specific target directory; preserve profile go 106 behavior
   (`host_profile_relative_from_work` already active-cwd aware) and
   162/085/099 tests. Coordinate shared helper with card 140 (`go tmp` Dir
   buffers) so both use one active-cwd-aware relative/absolute rule and do
   not double-fix/conflict; if implementing same helper, coordinate named
   function ownership (e.g. `host_profile_relative_from_work` rename/shared
   helper) or serialize.
3. **Tests/docs/non-negotiables.** Extend `tests/099-globalkeys.sh`,
   `host-wayland/test-keys.sh`, `tests/162-profile-go-cwd.sh` (or add
   focused `goto trich cwd` test): launch with `--work` a checkout-like
   fixture containing host-wayland/package.json or symlink? (Use existing
   `host_app_dir_resolve` fixture pattern from 099/104 or temp app dir
   fixture) and active cwd inside workroot, focused editable in `work/sub`,
   focused Dir in `sub`, focused `go tmp`/outside-work Dir and file,
   alias/scratch, split pane; assert `host_goto command="goto trich" ...
   ok=1 response_ok=1 result=ok` and `window_request op=open-dir path=<exact
   target or safe relative>` resolves/listed to app dir (not tmp cwd),
   `A-g h` still opens `Dir ~`, `A-g d`/`A-g l` unchanged, 106 current_dir/
   modeline/PPM evidence, logs redaction/non-leak. Add Go test if logic
   behavior/contract changed (absolute open-dir from any cwd, relative from
   active cwd preserved). Update README (`host-wayland/README.md` A-g goto
   section + 106 per-buffer cwd notes; PROTOCOL only if contract clarified)
   and TEST-COVERAGE. Preserve C host + Go logic service split, canonical
   contracts, 075 path-attempt policy, roles/capabilities/redaction,
   116 Dir canonical header, 129 pending Dir header changes, 124 palette
   baseline, 106 cwd, 162 profile-go behavior; no option-schema/theme/
   benchmark changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused `tests/099-globalkeys.sh`, `test-keys.sh`, `tests/162-profile-go-cwd.sh`,
  new goto-trich cwd test PASS twice; affected Dir/cwd/modeline/PPM tests
  and `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once
  with unrelated flake rerun documented; Go tests PASS if logic touched.
- Evidence: from focused buffer cwd `/tmp`/`home/tmp`/subdir/outside, `A-g e`
  logs `host_goto ... target=trich key="A-g e" ... ok=1 response_ok=1` and
  `window_request op=open-dir` sends a path that service resolves to the app/
  checkout dir; active Dir becomes Trich checkout with repo listing (not tmp
  dir); same from editable/Dir/Code/scratch/alias/split; `A-g t` still goes
  tmp; `A-g h`/`A-g d`/`A-g l` unchanged; no absolute path leak beyond
  existing policy, no secret/token leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-147"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-147-goto-trich-cwd "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk/test splits
  with card 140 (profile go/Dir current dir; shared `host_profile_relative_
  from_work`/logic `current_dir.go`), 129 (Dir header/PPM), 142/143 (logic Dir
  tests). Commit WIP after each compiling milestone; report branch, hashes,
  tests, results, PPM/log evidence, residual risks.
