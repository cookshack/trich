# 103 — `vc equal` (`C-x v =`) parity: full working-tree/branch diff, not only the focused file

Status: queued: ready — owner feedback 2026-12-24; `C-x v =` currently shows only the focused editable file's diff; 039/069/111/106/070 merged baselines; active 064 WIP `14dde0e`; no active 103 worker
Priority: p1
Area: VC/Git diff service + host VC view / command mapping
Verified against: main `ec9ea09` (2026-12-25; includes 070 merged `b628c8d..42a7704` + ec9ea09 112/070 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 WIP `14dde0e`)
Touches: `logic-go/{vc.go,service.go,PROTOCOL.md,*_test.go,vc-check.mjs}`;
`host-wayland/{host_vc.c,host_commands.c,host_input.c,host_special_views.c,service-client.c,service-client.h,README.md,tests/138-vc.sh,new focused vc tests}`.
No launcher/opt/bench changes and no mutations/commit support (remain read-only
per 039). No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none (039 `7feddfecd`; 069 `ccb8c9c89`; 111 `751437f74`; 106 `3674d3a`; 070 `42a7704`). **Hard file conflicts:** queued **105** edits the same VC service operations (`vc.go`/`service.go`/PROTOCOL) and host `host_vc.c`/`host_commands.c`/`host_input.c`/`service-client.*`/tests138 diff/log view and key paths — true same-area conflict: serialize 103 and 105 (or explicit named function split only if lead assigns). Active **064** WIP `14dde0e` edits `service.go`/`restore.go` top-option plumbing and `host_commands.c`/`host_special_views.c`/`host_internal.h` top/options sections — 103 owns VC diff/equal/commit-step handlers and host_vc/commands/input/special_views/service-client/tests138: named function/hunk split in `service.go`/`host_commands.c`/`host_special_views.c`/`host_internal.h` or serialize. Merged **070** (`42a7704`) symbol/LSP `service.go` handler + host_render overlay/host_special_views pointer parity/bench/docs/fixtures preserve-only baseline; split `service.go`/host_render functions if shared. **Split required (named sections):** live **098** view/ring handlers in `service.go`/PROTOCOL; **104** host_vc hint/footer text vs 103 VC view/actions; **107** isearch key dispatch in `host_input.c`; **108/109/110/117/118/119/122/124** shared host commands/input/render/special_views/service-client/README/tests hunks — assign named ownership or serialize; merged **106/111/116/120/121/125/127** preserve current-dir/modeline/tab/display behavior. **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/138-vc hunks; lead integrates docs. **Parallel-safe with:** **107** (core/editkeys/editops + host_input/render vs 103 VC host_vc/commands/input; named host_input split if shared; docs only), **117** (host_render/internal pane chrome vs host_vc/commands/input; 103 avoids render hunks), **113** (test runner files disjoint; docs/timing coordination), **098** with named `service.go` split, **122** with named commands/render split; otherwise avoid 103's production files. Preserve 075 path-attempt policy, read-only role denials/no mutation/no seq/no restore changes, argv-only git/no-shell, bounded caps/timeouts/cancel, and token/secret/path/commit-subject non-leak rules. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make `C-x v =` / `vc equal` behave like Electron Bred: it diffs the whole
repository/worktree (multiple changed files, including untracked files where
Trich does) instead of silently limiting the view to the currently open editable
file. Keep an explicit single-file/path diff mode available and preserve the
existing read-only VC view/hunks/open-source UX.

## Current state (verified on main `782c9d443`)

- Electron Bred `C-x v =` binds `vc equal` (`js/vc.mjs`). Plain `vc equal`
  runs `bin/git-eq` (full working-tree `git diff --no-prefix`, plus untracked
  files diffed via `git diff --no-index` under a bounded untracked-size cap with
  skipped-file notes, piped through `bin/diff-cap` at a complete-file boundary,
  default ~2 MiB). `C-u C-x v =` (`equalBr` with universal arg) runs
  `bin/git-eq-br` = working tree against `git merge-base origin/main HEAD`
  (fallback index when no merge base), likewise capped. `vc show`/log picks and
  `vc equal` navigation walk commits/hunks and open source lines.
- Native `C-x v =` is registered as command `vc diff`
  (`host_commands.c`: `"vc diff", "Diff current file or buffer against Git",
  "C-x v ="`). `host_cmd_vc_diff` starts service `vc` action `diff` with no
  explicit path; `handleVC` defaults the path to the focused editable buffer
  (`vcFocusedEditablePath`), and `vcRunDiff` runs `git diff ... -- <rel>` for
  that single file (or one untracked file). When focus is a Dir listing or
  other non-editable buffer, no active-buffer dir/path is supplied and the
  service falls back to global `WorkRoot`/startup directory instead of the
  Dir's listed repository (see card 106 and owner's `C-x v v` follow-up). There
  is no default multi-file/whole-tree diff, no branch-vs-merge-base mode, no
  untracked-file sweep, and no `vc equal` command/alias.
- Follow-up (2026-12-24): owner also reports "missing `<` and `>` on vc
  equal". Electron `js/vc.mjs` Equal mode binds `<` to `previous commit`
  (`prev(1)`, older) and `>` to `next commit` (`prev(-1)`, newer), walking
  `HEAD~n` / the originating log's commit list and replacing the view with
  `git show`/`bin/git-show` commit patches (with Start/End-of-log yells at
  boundaries). Native host VC view binds only hunk/source/refresh/close keys;
  no `<`/`>` actions or read-only commit-patch (`show`) request exist.
- Service `vcResult` already has `files[]`, diff `lines/line_kinds/hunks` and
  per-hunk `open_line`/`action` fields, and caps (`vcMaxDiffLines`,
  `vcMaxOutputBytes`, `vcMaxDiffFileBytes`, `vcMaxHunks`, `vcMaxRunning`);
  `vcApplyDiffResult` parses `diff --git` headers and hunk offsets. Host VC
  view renders diff lines/hunks and `Enter`/`o` opens the hunk source.

## Requirements

- Match Trich's default and universal-argument behavior (verify exact command/
  arg semantics in `js/vc.mjs`/`bin/git-eq*` and document):
  - Plain `C-x v =` / `vc equal`: full working-tree diff across all modified/
    staged files and untracked files in the repository whose directory comes
    from the active buffer/pane's current dir (editable file parent, Dir
    listing path/repository, Code worktree, else workspace; see card 106),
    bounded with Trich-style complete-file truncation and untracked large-file
    skip notes; no dependency on a focused editable buffer and no fallback to
    the startup/`--work` repo when a Dir buffer shows another repo.
  - Universal-argument (`C-u`) variant / branch mode: working tree vs merge
    base with `origin/main` (fallback index), also multi-file bounded.
  - Keep `vc diff` explicit `path`/`mode` (`head`/`unstaged`/`staged`)
    single-file behavior working for existing scripts/tests and add a clear
    command/path argument path for it; define/document command names/key
    mappings (`vc equal`/`vc diff`) without breaking registered command tests
    unintentionally (update tests/docs for intended mappings).
  - Add Trich Equal-mode commit navigation: `<` = previous/older commit and
    `>` = next/newer commit (commands `vc previous commit`/`vc next commit`
    or equivalent), walking the current `HEAD~n` / originating log commit list
    exactly like `js/vc.mjs` `step`/`prev`/`equalN`; render the selected
    commit's bounded patch as a read-only VC diff view (new bounded read-only
    `vc` `show`/commit-patch action via argv-only `git show`/diff with
    caps/redaction, no mutation/seq/restore change), preserving hunk navigation,
    open-source path/line mapping, header/target update, and Start/End-of-log
    structured yell/no-op at boundaries. Returning from commit patches toward
    the working-tree diff must follow Trich semantics; keep `C-x v =` plain
    working-tree behavior unchanged.
- Service/protocol: extend `vc` `diff` semantics additively (e.g. scope/
  all-files/branch/untracked options or `files[]` with per-file headers and
  paths, multi-file hunks, per-file open-source path/line mapping) while
  preserving existing response fields for single-file callers; bound every
  file/output with caps and structured truncation/large/binary markers; never
  stream raw blobs or leak paths/secrets beyond existing bounded VC output
  rules. Continue async off serialized loop, 4-job bound, timeout/cancel/
  stale-id, argv-only filtered-env git, no shell interpolation, read-only no
  mutation/no seq/no restore.
- Host view: render multi-file diff header/file sections (`diff --git` style),
  hunks across files, next/prev hunk and open-source target resolving each
  file's path; preserve pointer/scroll/PPM/theme/split/close behavior, error/
  non-repo/no-HEAD/binary/large UX, and redacted logs. Update
  `PROTOCOL.md`, `host_vc.c` status/summary (e.g. file count), README, and
  script/test hooks.
- Tests: Go/service fixtures with multiple modified/staged/deleted/renamed/
  untracked/large-untracked/binary files; whole-tree default from editable,
  Dir, Code and non-repo roots; hunk navigation/open across files; caps and
  truncation marker; branch merge-base fallback; single-file explicit path;
  `<`/`>` commit stepping older/newer through HEAD/log commits, commit patch
  content/hunks/source open, boundary Start/End messages, read-only/redaction;
  stale/cancel/read-only/security/non-leak; host `tests/138-vc.sh` +
  focused PPM/log coverage that `C-x v =` shows every changed file (not only
  the open file) and `<`/`>` navigate like Trich.

## Acceptance

- `make -C logic-go test`/focused `vc-check.mjs` and
  `go test ./...` pass; affected host scripts (`138-vc.sh` + new) twice and
  `make -C host-wayland check` pass; report branch, commit,
  exact PPM/log/test evidence, diff cap/untracked thresholds, and residual
  limitations (no mutations/apply/commit; read-only only).
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-103"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-103-vc-equal "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
