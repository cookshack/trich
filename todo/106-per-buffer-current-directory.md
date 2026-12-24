# 106 — Per-buffer current directory (`buf.dir`): prompts, commands, and Dir buffers use the active buffer's dir

Status: queued: in-flight — main `a11147d` has WIP 106 model/startup Dir/host prompts/matrix/fixtures plus profile-go current-dir/test162 commits (`cdb9204`..`a11147d`); branch `agent/trich-fix-106-host-fixtures` has WIP `25dd495` (compare syntax-host buffer content below per-pane modeline; earlier `515920a`, `2e057ef`, `1ef9752`, `471c9dd`, `e9e7893`, `55b385f`), not yet merged; avoid duplicate launch/edits; lead integrates/clears when ready.
Priority: p1
Area: workspace/current-directory model / service paths / host prompts+Assist
Verified against: main `a11147d` (2026-12-24; 127 merged `c330f11`; symbols baseline fixes merged through `428fe4b`; docs/test-tier updates `a01d1c9`/`4e85a0c`; in-flight 106 fixtures WIP `25dd495`, 127 scroll follow-up `824b5bc`)
Touches: `logic-go/{views.go,view_ops.go,service.go,dir.go,dir_file_ops.go,save.go,saveas.go,shell.go,runline.go,vc.go,symbols*.go,restore.go,PROTOCOL.md,*_test.go,*check.mjs,test.sh}`;
`host-wayland/{host_prompts.c,host_commands.c,host_input.c,host_special_views.c,host_assist.c,host_internal.h,wayland-host.c,README.md,tests/*.sh}`;
`agent-cli/` only if new path/dir fields/ops need docs/demos.
No launcher/profile/container/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none with active
**101** (101 owns host_render.c Man draw/palette + man.go; 106 touches host
prompts/commands/input/special_views/assist/internal/trich-host, no
host_render.c; README/test numbering doc-only) or active **111** only if
`restore.go`/`service.go`/PROTOCOL fields are touched — **split required**
with 111: 111 owns restore load/validation/salvage/startup handlers, 106 owns
per-buffer cwd fields/path resolution in views/dir/save/shell/runline/vc and
additive cwd fields (named function/hunk ownership) — docs/test.sh/test
numbering doc-only. Queued **098** is logic-only persistent view/ring model;
split named sections in views/view_ops/service/restore/PROTOCOL with 106's
per-buffer cwd model. **Split required (not hard)** with queued **103/105**
(VC handlers/vc.go; 106 owns cwd propagation to VC paths), **107** (core/
editkeys/isearch vs 106 cwd; shared host_input/render split), **108/109/110/
115/116/117/118/119** where host commands/input/internal/render/trich-host/
tests overlap different sections; assign named function/line ownership or
serialize. **Hard file conflict:** queued **104** touches host_prompts/assist/
special_views/render hints vs 106 cwd prompts/Dir footer; if same prompt/Assist
render functions overlap, named split first or serialize. **Doc-only
coordination:** README/PROTOCOL/test.sh/test numbering and canonical fixture
updates; lead integrates docs. **Parallel-safe with:** merged **101** (`f160d4391`), queued
**114** (samples/test096/142 disjoint), **117** only if palette trich-host
edit is named-split (106 avoids palette), **119** if host_input/wayland scroll
sections named-split. Preserve the C host + Go service split, 075 path-attempt
policy, canonical `.state`/`.frame`/`.trace` fixtures (additive protocol/restore
fields only documented/validated), roles/redaction, and no secrets/tokens in
dir/current path logs/restore beyond bounded path rules. Do not edit `LEDGER.md`/
`STATUS.md`/`DECISIONS.md`.

## Goal

Give every buffer/view a real current directory (Electron Bred `Buf.dir`) and
make relative-path commands resolve against the **active pane's buffer**
current directory rather than a global host `getcwd`/workspace root. For a Dir
buffer the current dir is the directory currently listed (`../`/enter/up/back
navigate it); for an editable file it is the file's parent; for Code/Output/
special buffers it is their owning/project/output directory with a documented
workspace fallback. `open file`, file completion/recents, `open directory`,
`save-as`, shell/runline/compile, search/VC/symbol path defaults, and Assist
Dir footer must all agree on that current dir.

## Current state (verified on main `782c9d443`)

- Electron Bred stores `b.dir` on every buffer (`js/buf.mjs` `get/set dir`,
  `Buf.add` `{dir, file}`), sets editable `buf.dir` to the file parent
  (`js/ed.mjs`), Dir `buf.dir` to the directory being listed and `buf.file` to
  its basename (`js/dir.mjs`), defines `Pane.dir` as `view.buf.dir` fallback
  home (`js/pane.mjs`), and uses `buffer.dir`/`p.dir` for file prompt
  completion/open (`js/prompt-file.mjs`), save-as (`js/wode.mjs`), and Dir ops
  (`js/dir-ops.mjs`).
- Native has no general per-buffer current-dir state. `SliceCore.WorkRoot`
  (plus profile/global roots) is the global relative-path base; service
  `resolveCoreFilePath`/`resolveWorkPath` resolve `open-file`/`open-dir`/save/
  dir ops against it. `host_prompts.c` `host_file_root_init()` sets one global
  `Host.host_file_root` from `--work` or process `getcwd()`, and
  `host_file_prompt_build()` completes and resolves against that global root
  rather than the focused buffer. Dir listing state carries
  `rec.Dir.Path`/`rec.Dir` (a Dir view), output carries `output_cwd`, editable
  buffers carry `Buffer.Name` parent, and `host_assist.c` recomputes a
  per-surface Dir footer heuristic (file parent/listing/output cwd/workspace)
  instead of reading a shared buffer current dir. Switching/focusing/burying
  or splitting panes does not establish a shared current-dir contract; a Dir
  listing's location is not used by `C-x C-f`/`open file` or other relative
  commands, and host/global `getcwd`/`--work` can disagree with the active
  buffer.
- `test -`/existing tests cover `--work` relative paths, Dir listing paths,
  shell cwd/runline source dir, and Assist footer scopes separately; there is
  no unified `buf.dir`/current-dir regression matrix.
- Owner follow-up (2026-12-24): "if i run C-x v v it always shows me the dir
  i started native in, even if i'm currently looking at the Dir buf for
  another repo." Host `vc status`/`vc diff`/`vc log`/`vc info` send no target
  path from the active buffer; service `handleVC` defaults `vcFocusedEditablePath`
  and otherwise falls back to global `WorkRoot` (startup `--work`), so a Dir
  buffer listing another repository still queries the startup workspace root.
  The same global fallback affects other default-path commands (`open-file`
  suggestions/resolution, `open-dir`, workspace-search, symbols, shell cwd
  defaults) unless the active buffer's current dir is supplied.

## Requirements

- Introduce one explicit current-directory model per buffer/view in the
  service/view contract (stable, queryable/additive in snapshots/restore as
  appropriate; document in `PROTOCOL.md` and host/README). Derive/set it:
  - editable file-backed buffer -> parent directory of the file path; new
    unsaved/scratch buffer -> workspace/work root or originating/current dir at
    creation (document);
  - Dir listing buffer -> exact listed directory (updates on enter/up/back/
    navigation, including `/`, absolute/`..`/symlink attempts per 075);
  - Code/external session view -> profile workspace/worktree/project dir when
    known, else workspace fallback; Output/Shell -> command cwd if present,
    else workspace fallback; Man/About/Options/Samples/Buffers/Describe/
    Messages/VC/top/processes -> documented owning/origin/workspace fallback
    (and coherent with card 098 built-in buffers); split panes may show
    buffers with different current dirs and each pane resolves from its own
    active view.
- Resolution semantics: relative paths for active-buffer commands resolve
  against the active pane/view's current dir, with explicit absolute/`..`/
  symlink paths still attempted per 075 and structured OS/role errors intact;
  explicit buffer/view/pane target selects that target's dir; when no current
  dir exists use workspace root fallback. Cover at least: `open-file`
  (`C-x C-f` prompt start/display/completion/typing relative path/Enter),
  `open-dir`/`open directory` prompt (including from Dir buffer), recent lists,
  `save-as`/`write-file`, `open-file create`, shell run/compile/runline default
  cwd source/current dir where specified, `workspace-search`/symbol path
  defaults, `vc` default path/worktree discovery (including `C-x v v` status,
  `C-x v =`/equal, `vc log`, `vc info` targeting the active buffer's current
  dir/repository — a Dir buffer listing another repo must query that repo,
  not the startup `--work`/`getcwd` root), and image/Markdown/source open
  actions where relative paths are accepted. Keep `open dir` workspace command
  semantics explicit/documented.
- Host: file prompt completion/display and path normalization use the active
  buffer's current dir (not `host_file_root` global/getcwd); update
  suggestions, recents, relative path join, absolute/`~`/`: ` aliases and
  logging/redaction; send target view/pane/current-dir context so service
  resolution matches the focused pane (splits/tab/area switching/burying).
  Assist Dir footer and any About/Working Dir/status surfaces read the same
  current-dir source of truth instead of a second heuristic; add safe additive
  logs/script hooks to inspect `buf.dir`/current dir per view/pane.
- Preserve canonical `.state`/`.frame`/`.trace` contracts for legacy fixtures
  (additive fields only if approved/validated; no changing existing canonical
  outputs), 075 path policy, role/capability checks, ReadOnly/agent behavior,
  redaction/non-leak, and no host filesystem watcher/git on render path.
- Tests: Go unit/check matrix for per-buffer dirs (editable parent, Dir
  enter/up/back/root/subdir, scratch, Output cwd, Code/fallback, split panes,
  bury/switch, restore if persisted, relative open-file/open-dir/save-as/
  workspace-search/vc/shell from each), explicit target vs focus; host
  headless/rawkey/script tests for `C-x C-f`/`C-x d` prompt completion/start/
  resolve from editable parent, Dir subdir, Code/output/special/scratch,
  split-pane different dirs, Dir navigation updating current dir, recent lists,
  absolute/`..`/075 attempts, Assist Dir footer/status/log/PPM and
  token/path-redaction; update README/PROTOCOL/affected tests.

## Acceptance

- `make -C logic-go test` + `go test ./...` (or focused checks) and
  affected host scripts twice + `make -C host-wayland check` pass;
  report branch, commit, exact log/PPM/test evidence, current-dir derivation
  table, protocol/restore additions, and residual limitations.
- Explicitly show the owner scenario evidence: open Dir at a subdirectory,
  `C-x C-f` shows/completes in that subdir and opens the relative file there;
  open a file and `C-x C-f`/save-as default to its parent; split two panes with
  different dirs and each resolves independently; burying/switching preserves
  each buffer's current dir; open Dir buffers showing two different git repos
  and verify `C-x v v`, `C-x v =` and `vc log` report/query the active Dir's
  repo rather than the startup `--work` repo.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-106"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-106-current-dir "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
