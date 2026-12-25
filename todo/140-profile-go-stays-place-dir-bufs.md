# 140 — `A-g t` / profile `go` commands stay in place in certain Dir buffers

Status: done 2026-12-25 — merged `445259f` (WIP `f7ab84b` + `445259f`, rebased clean onto c9591a8): host+logic profile-go/Dir resolution fix so `A-g t` (`go tmp`) and other profile place/go commands navigate/replace correctly from editable, workspace Dir, Dir subdir, outside-work alias, `@home`/`@samples` alias, restored relative/absolute Dir, split-pane/mismatched-focus Dir; host uses active pane entry/service absolute `current_dir` canonical Dir header fallback, absolute path attempts bypass missing-current-dir `no_buffer`, alias Dirs clear inherited `current_dir`; `host_profile_command ok=0 reason=request_failed` failure logging; new `tests/168-dir-profile-go.sh` + `current_dir_test.go` coverage + README/TEST-COVERAGE/PROTOCOL docs; gates: focused `TestCurrentDir` xN PASS, `go test .` 21.531s PASS, focused 168/162/085 x2 PASS, 154/096/099/150/157/161 PASS, host-unit 277/0 PASS, full `make -C host-wayland check HOST_TEST_JOBS=2` PASS 112 selected wall 132.454s; merged ff-only onto c9591a8, canonical host/Go rebuilt, `bin/trich-build --check` fresh; bench/tiers refreshed for 168 (183 full/135 fast, host 104/112). Residual edge noted: relative restored Dir with symlinked WorkRoot lexical depth mismatch uses canonical header base.
Priority: p1
Area: host profile-go relative base + logic-go per-buffer current-dir path resolution for Dir buffers / tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_commands.c,host_prompts.c,host_input.c? only if Dir key routing,host_internal.h,README.md,TEST-COVERAGE.md,tests/085-profile-config.sh,tests/162-profile-go-cwd.sh,new focused Dir profile-go test,affected Dir/cwd/point tests}`; `logic-go/{current_dir.go,dir.go,dir_place.go,current_dir_test.go,dir_*test.go,PROTOCOL.md? doc-only}`; no logic-go service protocol/option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **106** per-buffer cwd model (`current_dir`, relative open-dir/open-file resolution, profile go targets relative to active buffer cwd), **116** Dir path header, **127** per-pane modelines, **124/064/070/086/091/112/125/126** preserve-only baselines; existing `host_profile_command`/`host_profile_relative_from_work`/`host_cmd_profile_go` and logic-go `requestCurrentDirBase`/`requestPathAttempt`/`viewCurrentDirAttemptFor`/`handleOpenDir` are the affected paths. **Split required (named sections):** live **129** (Dir host modeline/top line/close/marks) shares `host_prompts.c`/`host_commands.c`/README/Dir tests; 140 owns profile-go relative base/Dir current-dir resolution; 129 owns Dir header/modeline/close — named function/hunk split or serialize; live **138** (prominent prompt panel) shares `host_commands.c`/`host_prompts.c`/Host prompt/README; 138 owns prompt panel draw/geom; 140 owns profile go path resolution — named split or serialize; live **131/133/134/136/137/139** share `host_commands.c`/`host_input.c`/`host_prompts.c`/`host_internal.h`/README/tests in other functions — named ownership or serialize; live **139** F-key/profile binding dispatch shares profile binding apply; 139 owns function-key tokenization, 140 owns go/place command path resolution; named split or serialize; live **130** (logic Dir viewport) shares `logic-go/views.go`/Dir tests only, production disjoint from current_dir/dir; live **098/132/135** logic service slices production-disjoint (service/views/PROTOCOL named splits; docs/test-numbering coordination only); **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/130/132/135** (logic-only slices; named view/service/PROTOCOL splits if overlapping), host cards only with named function/test-hunk splits or after serializing. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy (`..`/absolute allowed, no app allow-list; OS/mount/mount roots confined), role/capabilities/redaction, 106 per-buffer cwd contract, 116 Dir path header, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "a-g t (go tmp) works in text bufs but just
stays in place in certain Dir bufs". In the local profile, `A-g t` is bound
to `go tmp` (`:tmp/`, `resolved_path=/home/matt/tmp`, `place:true`); other
`A-g ...` place/`go` commands and `C-c` go commands behave similarly. After
106, profile go targets intentionally resolve relative to the active buffer
current dir and send `open-dir`/`open-file` `replace:true`; that works from
editable/text buffers but some Dir buffers do not navigate (stay in place /
no-op) and must be fixed while preserving 106 behavior.

## Current state

- Host `host_cmd_profile_go` (`host-wayland/host_commands.c:6950-7005`):
  resolves profile command `resolved_path`, determines `is_dir` via
  `stat()`/trailing slash/`place`, calls `host_profile_relative_from_work`
  (despite name, uses 106 active current dir), sends `open-dir` or
  `open-file` with `"replace":true` in the active pane, logs `host_profile_command ... target=... ok=...`.
- Host `host_profile_relative_from_work` (`host_commands.c:6829-6940`):
  - gets `host_active_current_dir` (entry `current_dir`, else derives from
    editable buffer path, Dir `listing_path`/title, output cwd, Markdown
    parent, else ".").
  - If current dir starts with `@` (home/samples aliases), returns 0 so
    caller falls back to absolute `resolved_path`.
  - `host_current_dir_abs` (host_prompts.c:2156) maps relative `.` to
    `host_file_root` and joins other relative path attempts to
    `host_file_root`; if `host_file_root` is unset returns relative/`.`.
  - Computes a relative target from `work` (active current dir absolute) to
    absolute `resolved_path` using common path segments (`..` escapes +
    remaining segments); if equal emits `"."`.
- Host `host_current_dir_from_entry` (`host_prompts.c:2077-2130`):
  prefers `e->current_dir` from the service; for Dir without it uses
  `e->listing_path` or `e->title`; normalizes; returns 1 usually even if
  fallback derived `.` is normalized. For virtual alias Dir `@home`/`@samples`,
  service `viewCurrentDirAttemptFor` (logic-go/current_dir.go:167-178) returns
  "" (skips ephemeral alias `rec.Dir.Path`/`rec.currentDir`), so emitted
  `current_dir` is empty; host falls back to `listing_path` `@home`, alias
  detection returns 0 → sends absolute target. For a Dir whose emitted
  current_dir is relative (`"."`/`"sub"` in legacy/fixture/restored paths),
  host joins against `host_file_root`, which may differ from the service's
  actual listing base, so the computed relative target can resolve against a
  different service base and open the same/other directory.
- Service `requestPathAttempt` (`logic-go/current_dir.go:360-368`) calls
  `requestCurrentDirBase(req)` **first** and returns its error (`no_buffer`
  "active buffer has no current directory" / "no buffer" when no legacy root)
  even when `raw` is already an absolute path (`/home/matt/tmp`) — so an
  absolute target (the host fallback for alias Dir bufs) fails/no-ops on
  alias/special/views with empty current dir. For Dir with current dir,
  `viewCurrentDirAttemptFor` returns `rec.Dir.Path` unless ephemeral alias;
  `joinCwdAttempt(base, raw)` resolves relative target against `base`. If
  active `vm.focus` differs from active pane/view, `activeViewRec` prefers
  `vm.focus`, which may be another view than the Dir the host computed
  against (split/pane focus edge). `handleOpenDir` resolves via
  `requestPathAttempt(req, rawPath)`, normalizes with
  `normalizeDirPathFor` (`normalizeDirPathWithParent` preserves absolute/
  leading `..`), no 075 allow-list; `finishOpenDir` replaces active pane view
  or focuses existing `byDirPath[norm]`.
- Tests: `host-wayland/tests/162-profile-go-cwd.sh` (106: focused Dir outside
  --work, `go home tmp`/`go root tmp` relative targets `tmp` /
  `../../root/tmp`, logs/window_request/ok), `085-profile-config.sh`
  (profile go/open-dir in work/dir), `099-globalkeys.sh` (A-g profile go
  file), Go `current_dir_test.go` (Dir current_dir "."/"sub"/... relative;
  explicit view/workspace base; requestPathAttempt). None covers profile go
  from alias Dir (`@home`/`@samples`), Dir with empty current_dir, restored
  relative-path Dir, profile root Dir outside workspace, or split-pane/focus
  mismatch.

## Requirements

1. **Reproduce and fix root cause(s) for Dir buffers.** Make `go <place>` /
   `A-g t` (`go tmp`) / other `go`/`place`/profile bindings navigate to the
   command's resolved target from every Dir buffer, including:
   - ordinary Dir at workspace root, subdir, absolute directory, directory
     outside `--work`/workspace, and profile-root/place directories;
   - virtual alias Dir buffers (`@home`, `@samples`) and any Dir buffer whose
     service `current_dir` is empty/`.`/relative or whose host fallback uses
     `listing_path`/title;
   - restored Dir buffers (relative vs absolute `current_dir`, detached/
     restored listing), initial/startup Dir, and Dir opened via profile
     `place:true`;
   - Dir in split panes with focus vs active pane, after tab switch,
     `replace:true` in the current focused pane, open-dir history/back stack
     and Dir header/listing/marks/cursor behavior preserved.
   Correctly resolve the target: absolute path attempts must not require a
   current dir/base (fix `requestPathAttempt` so absolute `raw` bypasses
   missing-base errors, while still validating syntax/075 policy); relative
   targets must resolve against the **actual active Dir listing cwd/base**
   when known, else fall back to absolute `resolved_path` (host should send
   absolute when active current dir is unknown/alias/ephemeral or when
   host_file_root/current-dir mismatch would make the relative path wrong).
   Keep 106 semantics for editable/Code/output/Markdown views (profile go
   still lands at exact `resolved_path` relative to active buffer cwd; existing
   162/085/099 behavior preserved).
2. **Host + logic contract consistency.** Align `host_active_current_dir`/
   `host_current_dir_from_entry`/`host_current_dir_abs`/
   `host_profile_relative_from_work`/`host_cmd_profile_go` with service
   `SurfaceView.current_dir` and `requestCurrentDirBase`/`viewCurrentDirAttemptFor`/
   `handleOpenDir` so host-computed relative target and service base cannot
   diverge for Dir views (alias/empty/relative/restored/focus mismatch).
   Consider adding/adjusting additive internal metadata (e.g. host-only or
   service additive current_dir/listing_path consistency) only if needed;
   preserve canonical `.state`/`.frame`/`.trace`/window request/PROTOCOL
   contracts and 075 path-attempt policy. Fix focus/active-pane selection if
   `activeViewRec`/host active pane disagree for focused Dir panes. Ensure
   failed resolution logs clear error/ok=0 rather than silently appearing to
   stay in place; successful go logs `host_profile_command ... action=open-dir target=... ok=1` + `window_request ... op=open-dir ... path=... replace:true` and resulting Dir list/log shows target path.
3. **Tests/docs/non-negotiables.** Extend `tests/162-profile-go-cwd.sh`,
   `tests/085-profile-config.sh`, `host-wayland/tests/119-*`/Dir tests or add
   focused Dir profile-go test using a profile with `A-g t`/`go tmp` style
   placement (`:tmp/` -> absolute resolved_path, `place:true`) and fixture
   roots; Go tests in `current_dir_test.go`/`dir_*test.go` for absolute
   requestPathAttempt with empty/alias base, relative base Dir, restored
   relative/absolute Dir, focus/pane mismatch, profile go equivalence.
   Assertions: from focused Dir at workspace, subdir, `/tmp`, outside root,
   `@home`/`@samples` alias Dir, restored Dir, and split pane, `A-g t`/`go
   tmp` sends expected open-dir path and the service navigates/replaces to the
   target (log/window_request/current_dir/status/PPM evidence, Dir header
   updates, back stack preserved); editable/text buffer path still works
   (106); absolute target no longer errors with `no_buffer`; unbound/bad
   profile target fails explicitly and logs `ok=0`; token/secret/path
   redaction preserved; `go` open-file targets still work. Update
   README/TEST-COVERAGE/PROTOCOL docs (Dir relative base/profile go). Preserve
   C host + Go logic service split, canonical contracts, 075 path-attempt
   policy, OS/mount confinement, roles/capabilities, 106 per-buffer cwd, 116
   Dir header, 124 palette baseline; no benchmark/option-schema/theme/service
   protocol addition beyond necessary additive metadata; no `LEDGER.md`/
   `STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused `tests/162-profile-go-cwd.sh`, `tests/085-profile-config.sh`,
  focused Dir profile-go test, and affected Go `go test ./...` logic-go tests
  PASS twice; affected Dir/cwd/modeline/pointer/PPM tests and `make -C
  host-wayland check` (supported `HOST_TEST_JOBS`) PASS once with unrelated
  flake rerun documented; `go test ./...` in logic-go passes as applicable.
- PPM/log evidence matrix: `A-g t` from editable, workspace Dir, Dir subdir,
  outside-work `/tmp`/alias Dir, restored Dir, split-pane Dir navigates/replaces
  to `/home/matt/tmp` (or fixture place target) with `window_request op=open-dir
  path=... replace:true`, `host_profile_command ... ok=1`, target Dir
  listing/header/marks/history correct; absolute path request no longer fails
  `no_buffer`; no silent stay-in-place; no secret/token/path leak beyond
  existing policy.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-140"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-140-profile-go-dir "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Scaffold only needed test fixture roots under
  the worktree/tmp; no real profile dirs edits. Coordinate named function/hunk
  splits with active host cards 129/138/139 and logic cards 098/130/132/135.
  Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, residual risks.
