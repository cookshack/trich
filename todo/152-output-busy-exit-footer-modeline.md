# 152 — Shell/compile (`scib`/compile) busy/done footer line with icon + modeline busy/exit indicator

Status: done 2026-12-25 — merged `c1fb33b` (rebased `6234e44`..`b587529` onto main `761dfd8`; host_unit/test-runline/test-shell-compile/139/TEST-COVERAGE union conflicts resolved): output views render pinned bottom `.shell-exit-w` busy/done footer (wave BUSY + busy bg, check 0, cross code, skull ERR safe, question ?, right-aligned front-truncated cwd) and modeline busy/exit indicator (`busy`/`exit 0`/`exit N`/`exit err`/`exit ?`), live running→exit/error/interrupt/rerun transitions, palette/theme/scale/narrow/tiny/split/windowed/hidden-tab geometry, partial/full redraw hash parity, redacted bounded `host_output_footer` logs, pointer no-op/content click/scrollbar; `tests/187-output-footer-modeline.sh` 907 lines + host_unit 73 checks + adapted runline/shell-compile/errors/139; README/TEST-COVERAGE docs. Gates: worker focused 187/126/127/128/139/161 twice PASS; lead post-rebase build + host-unit 886/0 + focused 187/126/127/128/139/161 twice PASS (12.5s/12.7s), shellcheck PASS; main full gate later. Residual: busy bg maps to palette prompt_bg equivalent; no logic-go changes (host-only uses existing output fields).
Priority: p1
Area: host output view footer/modeline renderer + status state/geometry + PPM/pointer tests
Verified against: main `5d429d9` (2026-12-25; planner sync #74; 151/152/153/160 WIP; 154-157 queued)
Touches: `host-wayland/{host_render.c,host_internal.h,host_commands.c if output keys/status,host_input.c if pointer/footer hit,host_prompts.c if clicked/status,README.md,TEST-COVERAGE.md,test-runline.sh,tests/128-shell-runline.sh,tests/139-prompt-editors.sh,tests/105-file-change-guard.sh if unrelated? no,other output/compile/shell PPM/status tests,new focused output-footer-modeline test,host_unit_tests.c}`; `logic-go/{shell.go if snapshot/publish/exit/error fields missing,views.go if additive output status,service-client parse? host-wayland/service-client.c,PROTOCOL.md only if additive output status fields; tests}`; `syntax/palette/*` only if documented Bred `--clr-busy` mapping needs metadata; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064/070/106/111/124/127** baselines; merged **129** owns host modeline parity/layout (mode label/close x/editable dir right/no mode name/Dir header) and touches `host_render.c` modeline functions + `host_internal.h`/tests — 152 owns output busy/exit segment/footer, coordinate named modeline function/hunk ownership with 129 or serialize; in-flight **132/133** Markdown disk state/popup shares `host_render.c`/host_internal/README/tests in other functions — 152 owns output busy/exit/footer, 133 owns modified-on-disk popup; named split or serialize; **130** logic Dir viewport shares logic `views.go`/service if additive output fields; named split; **150** shellrun pane reuse modifies shell-run view placement/reuse (`shell.go`) and modeline/footer for freshly reused output views; 152 owns busy/exit renderer/status fields; coordinate named hunk split or serialize; **141** close all buffers touches output close semantics; **138/139/145/146/149/150/151** share host_commands/input/prompts/render/README/tests in other functions — named ownership or serialize; **128** active-line/cursor palette shares palette token mapping; named split; **148** Assist spacing/header fills shares host_render palette usage only; **131/134/136/137/140/142/143/144/147** share host render/commands/tests/README in other sections — named split or serialize; **098/113/135** logic service slices production-disjoint except named service/PROTOCOL/test docs; **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), logic-only cards with named `views.go`/`service.go`/PROTOCOL/test splits, host cards only with named function/test-hunk splits or after serializing; note 129/130/132/133 merged baselines. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, redaction, shell/compile bounds/timeout/cancel/error semantics, output diagnostics/rerun/bury/close, 124 palette baseline, 127/129/130/132/133 in-flight contracts, 106 cwd, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing the busy/done indicator line with
icon at the bottom of scib/compile bufs; also the busy/exit indicator in
the modeline of those". Electron Bred shell/compile output buffers show:
1) a footer line `.shell-exit-w` at the bottom of the view: while running
`🌊 BUSY` with `.shell-busy` background `--clr-busy`; after exit code 0
`✅ 0`; nonzero `❌ <code>`; spawn/error `☠️ ERR <msg>`; right-aligned
command directory (`Ed.makeMlDir(dir)`, front-truncated); no busy bg once
finished; and
2) a modeline `.ml-busy` indicator showing `busy` / `exit 0` / `exit
<code>` / `exit err` (Bred sets `b.ml.set('busy', ...)` while running and on
close/error).
Trich host renders output view lines only (with service status available in
snapshots) and a generic modeline with no output busy/exit footer or
modeline indicator. Add both while preserving output scrolling/geometry/
diagnostics and integrate with pending per-pane modeline changes.

## Current state

- Bred oracle `~/src/bred/js/shell.mjs`:
  - `busyCo()` returns `'🌊 BUSY'`; `divW()` builds `.shell-exit-w.shell-busy`
    with `.shell-exit-status` (`busyCo()`) and `.shell-exit-dir`; passed as
    `extraCo` to `Ed.divW(..., { extraWWCss:'shell-ww', extraWCss:'shell-w',
    extraCo: exitW })` (footer line).
  - `shellOrSpawn1`/`addBuf` treats existing matching shell buffer (see todo
    150), sets `setMl(w)` modeline with `.edMl-type` icon, `.ml-name`,
    `.ml-busy`, `.ml-close`; `setExitDir` fills `.shell-exit-dir` with
    `Ed.makeMlDir(dir)`.
  - `markBusy` adds `.shell-busy` and sets `.shell-exit-status` to `busyCo()`;
    `markBusyAll` updates all views + template.
  - `setExit(w, code)` removes `.shell-busy`; code 0 → `✅` span `.shell-exit-
    tick` + `' '` + span `'0'` `.shell-exit-code`; nonzero → `❌` + code;
    `setErr(w,msg)` removes busy and sets status `'☠️ ERR ' + msg`; `onClose`
    updates all views' `.shell-exit-w` and template; `onErr` similarly.
  - `run()` sets `b.ml.set('busy','busy')`; on error `b.ml.set('busy','exit
    err')`; on close `b.ml.set('busy','exit ' + code)`.
  - `css/bred.css`:
    `.shell-exit-w { padding:0.25rem; padding-bottom:0; font-size:0.9rem;
    display:flex; align-items:center; column-gap:0.75rem; }`
    `.shell-busy { background: var(--clr-busy); }`
    `--clr-busy: var(--clr-fill-aux-light)` in `css/bred.css:85`;
    `.shell-exit-status { flex-shrink:0; }`,
    `.shell-exit-tick { font-size:1.15em; }`,
    `.shell-exit-code { font-weight:bold; }`,
    `.shell-exit-dir { margin-left:auto; min-width:0; overflow:hidden;
    white-space:nowrap; text-overflow:ellipsis; direction:rtl;
    text-align:left; }`,
    `.shell-exit-dir-inner { direction:ltr; unicode-bidi:isolate; }`,
    `.ml-busy { margin-left:auto; margin-right:0.5rem; white-space:nowrap;
    flex-shrink:0; }`, `.ml-close` separate.
- Trich host:
  - Output views `ServiceViewEntry` `host_entry_is_output` parse
    `e->output_kind` (`shell`/`compile`), `e->output_cwd`,
    `e->output_status`, `e->output_running`, `e->output_truncated`,
    `e->output_exit_code`, `output_has_exit_code`, `output_error`
    (`service-client.c:2257-2285`, header fields 466-474+); host already
    uses `output_running`/`output_status` for `g` rerun command rejection
    (`host_commands.c:3208,6681`) and logs `service_output` cwd/status/exit;
    service `shell.go` has `shellStatusRunning`/`Shell` output state
    (`ExitCode *int`, `Running`, `Status`, `Error`? verify JSON fields),
    `handleShellRun`/`handleShellEvent` updates and publishes snapshot on
    output/exit/error; shell interrupt `handleShellInterrupt`; compile
    title `Compile: <cmd>` vs shell `Shell: <cmd>` (`shellTitleFor`
    `shell.go:218-222`); `shell.go:742-760` compile exit/status lines etc.
  - Host renderer output views: `host_entry_is_output(ae)` branch
    (`host_render.c:9215-9380`) excludes output from lexical syntax/gutter,
    draws output lines from service snapshot `ae->n_lines`/windowed rows;
    there is no bottom output status/footer line nor modeline status:
    `host_mode_info_for_entry` output (`host_render.c:2460-2476`) sets
    `mode_name` `Shell`/`Compile`, mode key `shell`/`compile`, icon
    `shell` (`HOST_MODE_ICON_SHELL`), `lang="shell"` or `""`; no
    busy/exit/error state in `HostModeInfo`; `host_pane_modeline_geom`/
    `host_draw_modeline_row` (`host_render.c:2620-2830`) reserve icon/save
    slots/left text and pending 129 close-x/dir layout; `host_modeline` log
    emits mode/icon/modified/disk fields; visual hash includes output flag
    but not running/exit status; `host_assist.c`/Describe rows show mode
    name only.
  - Host input/output keys: `host_output_key`/`host_command` output commands
    `g` rerun, `shell interrupt`, diagnostics navigation; footer/modeline
    not clickable state currently. Existing tests: `test-runline.sh`,
    `tests/128-shell-runline.sh`, `139-prompt-editors.sh` (shell-run
    prompt), `test-shell-compile.sh`, `shell-check.mjs`, `logic-go/shell.go`
    tests, `101-messages.sh` say/yell; no footer/modeline busy/done tests.
    Pending in-flight 129 changes per-pane modeline layout/mode-name
    text/close x/dir; coordinate to place busy/exit segment without
    breaking 129 ownership.

## Requirements

1. **Bottom busy/done status footer in shell/compile (`scib`) output
   buffers.** Render a pinned bottom footer line inside each shell/compile
   output view below the scrollable output body (Bred `.shell-exit-w`):
   - Layout/geometry: one compact footer row at pane bottom (respect
     padding, font size ~0.9x/normal scaled, column gap, inner clip, pane
     modeline/tab bar/content row math, scrollbar shortening above footer;
     content_rows reduced by footer height/rows; output text scroll/hit/
     selection/diagnostics navigation unaffected except body ends above
     footer; footer remains visible at scroll top/middle/bottom; clamp on
     tiny/narrow panes; split/windowed/hidden-tab/scale2/light/dark/modern
     all work; footer clicks/pointer maybe no-op/status/dir link? Bred
     footer dir is display only except optional link? `.shell-exit-dir`
     display; no unintended buffer point change).
   - Status content/icons: while `output_running` true show busy state:
     wave/BUSY icon/glyph + `BUSY` text (Bred `🌊 BUSY`, use existing icon/
     glyph/vector fallback so visible in all fonts, exact text/icon parity
     tests); while finished exit 0 show check/`✅` + `0` (bold code);
     nonzero exit show cross/`❌` + exit code; spawn/error (`output_error`/
     error status without exit code) show `☠️`/error icon + `ERR <bounded
     safe message>` matching Bred `☠️ ERR <msg>` (redact secrets/control/
     cap length; never raw secret/token); unknown/no result state shows
     appropriate pending/unknown (e.g. no exit/error and not running →
     `?`/idle? define consistent with service status; Bred template starts
     BUSY then setExit/setErr). Right-align command cwd/dir (from
     `output_cwd`) with front-first ellipse/truncation like Bred
     `direction:rtl` + ltr isolate (tail/home formatting existing
     `host_dir_short_home`/safe path display; keep existing path/redaction
     policy; if path secret-like redact/omit safely; long/narrow panes
     clip). While running footer row gets Bred `--clr-busy`-equivalent
     background fill across pane inner width (only while running; no busy
     background once finished/error); map `--clr-busy` (`clr-fill-aux-light`
     in Bred theme) to an existing `HostPalette` UI token/equivalent and
     document mapping across Solarized dark/light + modern dark/light (no
     new theme engine; palette metadata/check only if truly needed,
     coordinate 124 baseline/128/148); status/icon/text colors readable on
     busy bg and normal bg. Reference counts/strings per pane; footer only
     output views (shell/compile), non-output surfaces unchanged.
   - Live updates: footer reflects snapshot state transitions running→exit/
     error→rerun/interrupt/cancel; host must render updated state promptly
     (ensure service publishes snapshot/push or host refreshes; if output
     error/exit fields missing in service-client parse or not published,
     add bounded additive fields/publish in logic-go named hunk split;
     no stale BUSY after exit or stale exit after rerun; windowed mode
     updates too).
2. **Busy/exit indicator in output view modeline.** Add busy/exit state
   indicator to shell/compile output modelines matching Bred `.ml-busy`:
   while running show busy indicator/text (e.g. `busy` or icon + busy; map
   host visual style), exit code 0/nonzero `exit 0`/`exit <code>`, error
   `exit err` (and/or `ERR`), mirroring Bred `b.ml.set('busy', ...)` values
   (busy / `exit 0` / `exit <code>` / `exit err`). Display in output pane
   modeline row (between mode label/title and pending 129 close x/dir slots
   or right-aligned like Bred `.ml-busy` before close slot), clipped/
   truncated gracefully narrow/scale2/split; do not collide with editable
   modified/save icon, Markdown disk indicator, or 129 per-pane close x/
   dir/modeline layout; coordinate named function/hunk ownership/API with
   in-flight 129 (e.g. additive `HostModeInfo` busy/exit fields consumed by
   modeline draw) or serialize if shared layout changes; ensure output
   footer/modeline hash/damage/partial redraw/theme switch updates; add
   additive `host_modeline`/`host_output` log fields for busy/running/exit/
   status/error-safe (no secret) + tests. Modeline status should reflect
   live service state (running/exit code/error/rerun/interrupt) and core/
   legacy output views if any; non-output surfaces unaffected.
3. **Tests/docs/non-negotiables.** Add focused host output footer/modeline
   test (headless Weston/real Wayland + windowed/legacy service fixtures
   with fake/slow shell command to observe BUSY then exit): running command
   shows footer `BUSY` + busy icon + cwd right-aligned + busy background
   color; exit 0 shows `✅ 0`/check+0 no busy bg; nonzero e.g. exit 7 shows
   `❌ 7`/cross+7; spawn/error shows `ERR <safe msg>`/icon; modeline shows
   busy then exit 0/exit 7/exit err with right placement/clipping; rerun
   transitions back to busy then exit; shell interrupt/cancel state; footer
   pinned while output scrolls (content rows/geometry/PPM/diagnostics hit/
   pointer clicks/scrollbar); compile (`C-c c`/compile prompt) and scib
   (`shell command in buffer`) and runline/run-code/region output all show
   footer/modeline indicator; dark/light/modern/scale2/narrow/tiny/split/
   hidden-tab/windowed PPMs; partial/full redraw parity; no stale state/
   token/secret/path leak beyond existing policy; describe-key/modeline
   logs/README assertions. Extend affected `test-runline.sh`,
   `tests/128-shell-runline.sh`, `tests/139-prompt-editors.sh`,
   `test-shell-compile.sh`, output/compile tests/PPM baselines,
   `logic-go/shell-check.mjs`/shell tests if additive output fields/publish
   touched. Update `host-wayland/README.md`/TEST-COVERAGE (output view
   footer/modeline busy/exit/error/cwd + Bred CSS mapping) and
   `logic-go/PROTOCOL.md`/docs if additive fields. Preserve C host + Go
   logic service split, canonical `.state`/`.frame`/`.trace`/PROTOCOL
   contracts, 075 path-attempt policy, role/capability checks,
   redaction/secret filtering, shell/compile bounds/timeout/cancel/error
   semantics, output diagnostics/rerun/bury/close, 124 palette baseline,
   pending 129/130/132/133 contracts, 127 pane geometry, 106 cwd; no
   option-schema/theme-engine/benchmark changes; no `LEDGER.md`/`STATUS.md`/
   `DECISIONS.md` edits.

## Acceptance

- Focused output footer/modeline test, affected `test-runline.sh`,
  `tests/128-shell-runline.sh`, `tests/139-prompt-editors.sh`,
  `test-shell-compile.sh`, output/compile/PPM tests PROVEN twice and
  `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once full
  (document unrelated flake rerun); Go tests PASS if service fields/publish
  touched.
- Evidence matrix: running shell/compile output PPM/log shows bottom footer
  busy icon/text + busy bg + right-aligned cwd and modeline busy; completion
  exit0/exit7/error updates footer `✅ 0`/`❌ code`/`☠️ ERR` and modeline
  `exit 0`/`exit 7`/`exit err` with no busy bg; rerun/interrupt transitions;
  footer pinned and scroll/geometry/pointer/diagnostics intact; dark/light/
  modern/scale2/narrow/tiny/split/hidden-tab/windowed; partial/full redraw
  parity; no stale state/token/secret/path leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-152"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-152-output-busy-exit "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  in-flight 129 (modeline layout/ownership) and 130/132/133 plus ready cards
  141/149/150/151/148 (shared renderer/README/PPM tests). Commit WIP after
  each compiling milestone; report branch, hashes, tests, results, PPM/log
  evidence, residual risks.
