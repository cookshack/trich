# 129 — Host modeline parity: editable dir on right, per-pane close x, no mode-name text, Dir top-line as modeline (no extra Dir modeline) + conditional clear-marks icon

Status: done 2026-12-25 — merged `03da3f8` (rebased commits `ca89d28`/`cfe7935`/`e56cf3f`/`be73b1a` + lead follow-up `03da3f8` updating `test-buffer-keys.sh` Dir maxScroll to rows-1 after merged 130): host-only modeline parity — no visible mode-name labels (logs keep metadata/icons + bounded label), editable current dir right-aligned home-shortened per-pane (106 cwd/save-as updates), per-pane close x on focused/hovered pane invoking normal close-buffer semantics with precedence, Dir top path header is modeline (no extra Dir modeline row, accepts 130 `modeline_rows=0`/`content_rows=rows` with deterministic fallback, entries start below header), conditional Dir clear-marks tick icon only when marks exist; visual hashes/partial-full parity + bounded safe logs; docs README/TEST-COVERAGE; gates: focused 080/095/137/150/157/161/166/084/085 PASS twice, host-unit 241/0 PASS, full `make -C host-wayland check HOST_TEST_JOBS=2` PASS all cases after rebase incl prior baseline 080 fix; merged ff-only onto 781b521, canonical host rebuilt, `bin/trich-build --check` fresh; residual Code/top close x sends close-buffer request now pending logic 141 for actual close).
Priority: p1
Area: host renderer / per-pane modeline label+dir+close geometry / Dir path header as modeline / close-buffer + clear-marks pointer targets / tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124 palette/theme work `9b339c1`/`6f90141`, 064 `1ae4c41`, 070 `42a7704`, 127 per-pane modelines `330c28c`, 116 Dir path header `0f18f2d`, 106 per-buffer cwd `3674d3a`, 112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_render.c,host_internal.h,host_input.c,
host_commands.c (modeline close/dir/HostDirHeaderGeom/clear-marks helpers/logs),
README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,
tests/150-dir-header.sh,tests/157-dir-header-absolute.sh,
tests/host_unit_tests.c}`; affected tests asserting modeline label/PPM/geometry
(`tests/095-buffers-modehelp.sh`, `tests/137-css-syntax.sh`,
`host-wayland/test-headless.sh`, any `tests/060/077/080/149/152/175/176/177`
modeline/Dir-header PPM/geometry probes as needed); new focused
modeline-dir/close/Dir-topline test if needed. **No logic-go production
changes** in this host slice: companion logic-go slice **130** adds the
additive Dir `modeline_rows=0`/`content_rows=rows` viewport/scroll contract;
129 host code accepts that additive Dir metadata (with a deterministic host
fallback for Dir that uses the top header row as modeline) and never edits
service/protocol production or option schema/launcher/bench/theme engine.
No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none — 129 (host) and 130 (logic-go Dir viewport New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize).
metadata/scroll slice) are independently launchable split slices with a
shared additive contract (`modeline_rows=0`/`content_rows=rows` for Dir
panes; non-Dir stays 1/rows-1); lead integrates both for end-to-end Dir
scroll parity. **Hard file conflicts:** none active; merged **124**
(`9b339c1` palette/theme baseline), **127** (`330c28c` per-pane modeline row
baseline; owner feedback here intentionally supersedes only the Dir
extra-modeline row), **106** (`3674d3a` per-buffer current-dir +
`current_dir`), **116** (`0f18f2d` Dir clickable path header baseline),
**064** (`1ae4c41` option/host baseline), **070** (`42a7704` symbol
overlay/bench baseline) are preserve-only baselines. **Split required (named
sections):** live **128** (active-line underline = cursor color) shares
`host_render.c`/`host_input.c`/`host_internal.h`/README/PPM tests but owns a
different function set: 128 owns palette `active_line`/`active_line_dim`/
`cursor` values + editable active-line underline/cursor fill drawing in
`host_render.c` and core-local active-line/cursor draw in `host_input.c` +
active-line/cursor probes/tests (`test-editops.sh` cursor probes); 129 owns
modeline metadata/label/dir/close geometry/draw/log/pointer functions
(`host_pane_modeline_geom`, `host_core_modeline_geom`,
`host_draw_modeline_row`, `host_modeline_label`, `host_log_modeline*`,
`host_modeline_pane_at`, `host_modeline_icon_hit`/close hit helper,
`host_input.c` modeline pointer/close handling, Dir header
`host_dir_header_geom`/`host_draw_dir_header`/`host_dir_header_hit`/
`host_dir_header_click_request`, Dir pane modeline-row omission/content
row geometry, modeline tests 161/095/137/test-headless/host_unit_tests and
Dir header tests 150/157). Do not edit 128's palette/active-line/cursor
draw hunks; shared palette test hunks (`tests/075-m7-theme.sh`/
`155-color-themes.sh`) split by active-line vs modeline assertions
(doc/test-hunk coordination; lead integrates shared hunk). **130** is
production-disjoint (logic-go only) cooperating on the additive Dir
viewport contract; **098** logic service views/ring/PROTOCOL is disjoint
from 129 host files but shared with 130 (130 owns Dir viewport metadata/
scroll hunks vs 098 view-kind/ring/restore handlers — named function/hunk
split with 130 or serialize). Other live host cards **104/105/107/108/109/
110/113/117/119/122** share host_render/input/commands/internal/special_
views/README/tests in other functions/sections — named function/hunk
ownership or serialize; **113** edits runner files (Makefile/
test-headless.sh/tests/run.sh/logic test.sh) while 129 edits existing/new
test scripts + runner doc/test-numbering coordination (test script
assertions vs runner config split; lead integrates shared test-hunk
numbering). **Doc-only coordination:** README/PROTOCOL/TEST-COVERAGE/PPM/
test numbering/test-hunk merges; lead integrates docs. **Parallel-safe
with:** **130** (host vs logic-go production disjoint; additive contract
coordinated), **098** (logic service production disjoint from 129 host
slice), **113** (runner production files disjoint; doc/test-numbering only),
**108** (host_special_views/commands/internal vs 129 modeline/Dir header;
split named `host_commands.c` helper hunk if shared), **128** only with the
named `host_render.c`/`host_input.c`/test-hunk split above (or serialize);
other cards avoiding 129's modeline/Dir-header/render/input hunks. Preserve
C host + Go logic service split, canonical contracts, 075 path-attempt
policy, roles/capabilities/redaction, close-buffer/clear-marks safety
semantics, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25):
1. "missing the dir in the modeline of ed bufs (on the right)"
2. "missing the buf close x in the modeline of various buf types, like bred"
3. "remove the mode name (Text, Dir, Javascript, ...) from the buf modelines"
4. "rm the extra modeline from Dir. it should be like bred where the full path name on the top line is the equiv of the modeline"
5. "`clear marks` in Dir should only appear when there are marks, it should be an icon"

Bring native per-pane top lines closer to Electron Bred: editable buffers
show their current directory on the right; every pane has a Bred-style
modeline close `x` that closes that pane's buffer via normal close-buffer
semantics; modeline labels show buffer name/title without mode-name text;
Dir has no extra modeline row above its path header (the full clickable path
header line is the Dir modeline equivalent); and Dir's clear-marks control
is an icon shown only while marks exist.

## Current state

- Electron Bred (`~/src/bred`, external oracle): `js/ed.mjs` `divMl(dir,
  name)` builds `edMl-type` mode icon + `edMl-mod` save icon + `edMl-file`
  buffer name + `edMl-dir` (`makeMlDir(dir)`, `setMlDir(buf, buf.dir)`,
  home shortHome `~`, path segments) + `ml-close`; `css/ed.css` `.edMl-dir`
  right-aligns (`margin-left: auto; margin-right: 0.5rem`); visible
  `.edMl` has no mode-name text. `js/pane.mjs` adds `.bred-close`
  (`img('img/x.svg', ...)`, `data-run: 'close buffer'`) over the pane's
  top-right modeline area; `css/bred.css` shows it on `.paneWW.current >
  .bred-close` and `.paneWW:hover > .bred-close`; `.ml-close` reserves the
  trailing strip. Dir (`js/dir.mjs` `divW`) has **no** separate modeline:
  its top `.dir-h` row is Dir mode icon + full clickable path `nav(path)` +
  `.dir-h-clear` icon button (`img('img/tick.svg', 'clear', ... )`,
  `data-run: 'clear marks'`), with `js/dir-marked.mjs` hiding the icon when
  no marks (`hideB` on empty/remove-last) and showing it when a mark is
  added; CSS `.dir-h-clear` is a 1rem icon. The top path line is Bred's
  Dir modeline equivalent and `.bred-close` still overlays the top-right.
- Trich per-pane modeline (`host-wayland/host_render.c`): each pane's row
  is `host_draw_modeline_row` from `HostModelineGeom` computed by
  `host_pane_modeline_geom`/`host_core_modeline_geom`; layout has left mode
  icon, save/modified slot, and `host_modeline_label` currently emits
  `<mode_name>  <buffer name>` (callers append ` [disk]`). There is no
  right-side directory display, no close-x geometry/slot/draw/pointer
  target, and modeline pointer clicks only focus/no-op
  (`host_modeline_pane_at`/`host_modeline_icon_hit`, `host_input.c` logs
  `host_modeline_pointer action=focus|noop`).
- Dir chrome: after 116 Dir panes draw a per-pane mode modeline row (Dir
  icon + `Dir <path>` label) **and** a pinned full-path header
  (`host_draw_dir_header`) below it; entries start after both rows
  (`body_y0 = content_y0 + line_h`; `host_pane_modeline_rows` always
  treats 1 modeline row; logic-go 127 additive viewport reports
  `modeline_rows=1`, `content_rows=rows-1` for all panes and Dir scroll math
  additionally subtracts the fixed path header). Dir header geom
  (`host_dir_header_geom`/`HOST_DIR_HEADER_CLEAR_LABEL`) reserves a text
  `"clear marks"` control whenever the header is wide enough, regardless of
  whether any marks exist; click hit `hit==2` sends `dir clear-marks`
  (`host_dir_header_hit`/`host_dir_header_click_request`, `host_input.c`
  Dir header click). Marks are available in `ServiceViewEntry.listing_marks`/
  `n_listing_marks` (and logo clear/mark ops); Bred shows/hides clear-marks
  on mark set emptiness.
- Editable buffer current directory is already available after 106:
  `ServiceViewEntry.current_dir` parsed in `host-wayland/service-client.c`,
  helpers `host_entry_current_dir`/`host_active_current_dir`; split panes
  have independent per-buffer cwds. Close-buffer has full semantics:
  `C-x k`/`close buffer` in `host_commands.c` (`host_cmd_close_buffer`,
  `host_close_buffer_send`, dirty `close-buffer` save prompt, special/
  host-special fallback, close logs) plus service `close-buffer`;
  `close tab` is separate and must not be substituted.
- Existing tests: `tests/161-per-pane-modelines.sh` covers per-pane modeline
  geometry/focus/hit/damage/disk suffix/PPMs (currently expects a modeline
  row for Dir too); `tests/150-dir-header.sh`/`157-dir-header-absolute.sh`
  cover Dir clickable path header, clear-marks text click at step 9/@samples,
  row clicks below header, windowed/theme PPMs; `tests/095-buffers-modehelp.sh`,
  `tests/137-css-syntax.sh`, `test-headless.sh` and host unit tests assert
  modeline metadata/PPM/label behavior; README sections ~4390-4460 document
  `host_modeline` fields/logs and "mode/name label".

## Requirements

1. **Remove visible mode-name text from modelines (retain metadata/icons).**
   Visible modeline labels must no longer start with `Text`, `Dir`,
   `Javascript`, `Go`, `CSS`, etc. or mode-name prefix: draw the pane's mode
   icon + save/modified slot + buffer name/title (plus existing ` [disk]`
   suffix). Keep `mode_key`/`mode_name`/`lang`/`icon`/`icon_kind` in
   `host_modeline` logs, mode icons, describe-buffer/mode metadata and tab
   icons intact; update README wording/tests assuming visible mode text.
   Filename/title remains readable/UTF-8-truncated in narrow panes and
   `[disk]` stays owner-local/visible.

2. **Editable buffer directory on the right.**
   For editable buffers (service editable entries and core-local editable
   buffers; preserve per-pane cwd from 106), render the buffer's current
   directory right-aligned in the modeline row (home-shortened `~` like
   Bred `shortHome`/`makeMlDir`, bounded/escaped, no control bytes; fallback
   to existing cwd rules). Directory occupies a right-side region before
   the close-x slot, never overlaps left filename/title; narrow/tiny panes
   truncate safely (keep rightmost/cwd-tail readable, UTF-8-safe);
   right-alignment stable across splits, scale 2, hidden-tab bar, per-pane
   cwd changes (save-as/navigation/`buf.dir` updates one pane only). Bred
   dir segments are clickable; keep display-only unless full hit/log/
   redaction coverage is added — do not steal close/focus hit targets.
   Preserve 075 path policy (visible safe bounded path; logs not leaking
   secrets/tokens/raw sensitive paths beyond existing safe bounded/escaped
   fields; additive `host_modeline` dir metadata only if bounded/redacted).
   Use legible palette text color/contrast across dark/light/modern.

3. **Per-pane buffer close `x` across buffer types.**
   Add a right-side close control to every per-pane top line, Bred-style
   (`x` glyph/icon; palette emphasis/dim/focus colors; existing vector/
   fallback convention; no external asset required). Extend
   `HostModelineGeom` with bounded close slot/hit geometry clipped to pane;
   visible on focused/current pane (and hovered/non-focused pane if existing
   pointer-over tracking supports Bred current/hover; at minimum current
   pane + pointer-over top line/pane with deterministic documented/tested
   rule). Covers all buffer types: editable, Dir (on its top path header
   row, see 4), Code, processes/top, output/compile/shell, Markdown/Rich,
   VC, host special built-ins (About/Options/Samples/Man/Buffers/Describe/
   Messages etc. via existing host-special close-buffer fallback), and split
   panes showing different buffers. Close hit takes precedence over modeline
   focus/no-op and Dir path-segment/clear-marks hits; clicking close targets
   that pane's buffer/view and invokes normal `close buffer` semantics (not
   `close tab`, not direct host state deletion): dirty `close-buffer` save
   prompt, special/read-only/host-special fallback, last-tab/tabless
   close-buffer behavior, role/capability errors, close logs unchanged
   except additive source/action evidence. Rest of row keeps focus/no-op.
   Pointer cursor shows pointer over close target; logs report close action/
   pane/view safely. Hide close target on panes too narrow/tiny for a
   non-overlapping slot; never create false hits on content rows/other panes.

4. **Dir: remove extra modeline; full path top line is the modeline; clear
   marks conditional icon.**
   - Dir buffers must **not** render a separate per-pane modeline row
     (`Dir <path>` mode-name row above the header). The pinned full-path
     header row at the pane top is the Dir modeline equivalent (Dir mode
     icon + full clickable path segments, exactly after 116 plus this card's
     close-x and clear-marks icon). Entries/rows begin immediately below
     that one top-line row (no second chrome row); Dir content viewport/
     scroll/reveal/window/header/row-hit geometry, hidden-tab/0-tab, split
     panes, mode icon/tab behavior and scrollbar/clamp math must reflect
     that Dir uses the header row as its top line. Host accepts/uses
     companion **130**'s additive Dir viewport metadata (`modeline_rows:0`,
     `content_rows:rows`; non-Dir stays 1/rows-1) with deterministic host
     fallback for Dir top-line geometry; update host Dir content-row math
     (`host_pane_modeline_rows`/`host_pane_content_rows`/`host_pane_render_
     rows` Dir handling) and do not touch logic-go production in 129.
     Dir's `Dir <path>` visible label/modeline is gone; no extra mode-name
     text anywhere on Dir top line.
   - Dir header close x: on the same top header line at the right (Bred
     `.bred-close` overlays the top line), with same close-buffer semantics
     for the Dir buffer; does not conflict with path segment hits.
   - Dir `clear marks`: replace the always-reserved visible `"clear marks"`
     text control with a compact **icon** control at the Dir header (Bred
     `dir-h-clear` uses a tick/clear icon) shown **only when the Dir buffer
     has marks** (`listing_marks`/`n_listing_marks > 0`, updated with
     mark/clear/service refresh responses) and absent (no pixels, no
     reserved columns/hit target) when marks are empty. Clicking it sends
     normal `dir action:"clear-marks"` for that view with existing
     `dir_header_click action=clear-marks` log/no row click/safe redaction;
     after clear marks/refresh the icon disappears. Header path geometry
     recomputes truncation/path_limit around conditional clear icon + close
     x; preserve clickable path segments/scroll/windowed/theme/PPM and
     `U`/`dir clear marks` command; clear icon and close x have distinct
     non-overlapping hit targets and neither steals path segment clicks.
     Update `host_internal.h` header geom/fields/logs (remove visible
     `clear marks` text draw; keep log/action reasons safe) and tests
     150/157/161/unit/PPM coverage accordingly.

5. **Geometry/logs/redraw-hash/docs/tests.**
   Update `HostModelineGeom`, `host_pane_modeline_geom`/
   `host_core_modeline_geom`/Dir header geom (right dir/close slots, Dir
   no-modeline-row), `host_draw_modeline_row`/`host_draw_dir_header`,
   label/dir/close/clear-icon draw helpers, `host_log_modeline*` additive
   safe geometry fields (dir/close_x/y/w/h, Dir modeline_rows=0/content
   rows, clear icon presence; no tokens/secrets), modeline/Dir-header hit
   helpers and `host_input.c`/`host_commands.c` pointer dispatch; include
   dir/close/clear icon in visual hashing/partial-full redraw parity and
   per-pane damage. Update affected tests (`161`, `150`, `157`, `095`,
   `137`, `test-headless.sh`, host unit tests, any modeline/Dir PPM/geometry
   asserts) and add focused coverage for: no visible mode-name text
   (unit test on `host_modeline_label` + PPM/log evidence); editable dir
   right-aligned + per-pane cwd changes; close x geometry/click closes the
   correct pane buffer across multiple buffer types (editable/Dir/Code/top/
   Rich/VC/host special); dirty prompt path via close x; last-tab/tabless
   close-buffer behavior; close-vs-focus/Dir-path/clear hit precedence;
   Dir no extra modeline row/top-line geometry/scroll clamp/row hits;
   Dir clear-marks icon absent without marks, visible/clickable with marks,
   gone after clear (both workspace and @samples); narrow/tiny/scale2/
   hidden-tab/dark/light/modern PPM parity; partial/full redraw parity;
   token/path non-leak. Update `host-wayland/README.md` and
   `TEST-COVERAGE.md` docs for modeline/Dir layout/clicks/close/dir/mode
   name removal/clear icon.

6. **Non-negotiables.** Preserve C host + Go logic service split, canonical
   `.state`/`.frame`/`.trace`/PROTOCOL contracts, 075 path-attempt policy,
   role/capability checks, secret/token/path redaction, close-buffer safety
   (024/023/123/tabs), 106 per-buffer cwd, 116 Dir clickable header, 121/125
   hidden-tab/display behavior, 124 theme baseline, non-Dir 127 per-pane
   modelines; no launcher/bench/option-schema/theme-engine changes and no
   `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- `tests/161-per-pane-modelines.sh`, `tests/150-dir-header.sh`,
  `tests/157-dir-header-absolute.sh` PASS twice (including new Dir
  no-extra-modeline/top-line geometry, clear-marks icon conditional, close x,
  editable dir, no-mode-name label coverage); focused `095`/`137`/affected
  modeline tests PASS twice; `make -C host-wayland check` (supported
  `HOST_TEST_JOBS`) PASS once with unrelated flake rerun documented.
- Host unit tests/modeline geometry tests PASS; run logic-go checks only if
  shared additive Dir viewport fixtures/contracts are exercised by test
  scripts (production owned by 130; report coordination evidence).
- PPM/log evidence: visible modeline lacks mode-name text; editable dir
  right-aligned and updates per pane/cwd; close x pixels/hit geometry present
  and clicking closes owning pane's buffer via normal close-buffer logs/
  prompt path across buffer types; Dir has one top path header row and no
  extra modeline row, entries start immediately below; Dir clear-marks icon
  absent with no marks/visible+clickable with marks/gone after clear with
  `dir_header_click action=clear-marks`; focus/path/close/clear hit precedence;
  narrow/tiny/scale2/hidden-tab/dark/light/modern PPM parity; token/path
  non-leak; partial/full redraw hash parity.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-129"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-129-modeline-dir-close "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. If 128 is active in parallel, respect its
  named ownership: do not edit palette `active_line`/`active_line_dim`/
  `cursor` values, active-line underline/cursor fill draw functions, or
  `test-editops.sh` cursor probes; coordinate shared README/test-hunk docs.
  Coordinate the additive Dir viewport `modeline_rows=0`/`content_rows=rows`
  contract with companion **130**; do not edit logic-go production files.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, residual risks.
