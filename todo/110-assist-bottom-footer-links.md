# 110 — Assist sidebar: pin VC + Dir footer to the bottom of the pane and make them Trich-style links

Status: queued: ready — owner feedback 2026-12-24: assist sidebar Dir and VC
info should be at the bottom of the assist bar/pane like Trich (currently only
at the bottom of the other info) and should be links like Trich.
Priority: p1
Area: host Assist sidebar layout / pinned footer / clickable link rows
Verified against: main `0c3491b87` (2026-12-24; `host_assist.c`
`assist_add_footers`/`assist_add_vc_footer`/`assist_add_dir_footer`; 040
Assist VC/Dir footer merged; 069 merged `ccb8c9c89`)
Touches: `host-wayland/{host_assist.c,host_internal.h,host_input.c,host_render.c if partial/redraw geometry,README.md,tests/140-assist-vc.sh,tests/116-assist-sidebar.sh,tests/120-assist-extras.sh,other assist PPM tests affected}`;
no logic-go/service/protocol production changes (reuse existing VC
status/log/read-only actions and open-dir requests; if a link needs an additive
host action only, keep it local), no launcher/profile/opt/bench changes. No
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none (040 merged). **Hard file conflicts:** active
**111** logic-go restore/service is disjoint from 110 host-only => production
parallel-safe (docs/test numbering only). Active **099** top keys/process in
host_input/commands vs 110 Assist link clicks/geometry in host_assist/internal/
host_input/render partial — **split required** named host_input.c hunks
(099 top keys; 110 assist click/link routing), tests 099 tests131/132 vs 110
tests140/116/120 disjoint. Active **101** owns Man heading draw/palette in
host_render.c/internal; 110 only touches host_render if partial/redraw geometry
needed — split required named host_render hunks (101 Man draw; 110 assist
partial geometry), README docs only. **Split required (not hard)** with queued
cards sharing host_assist/internal/input/render/README/tests in different
areas: **104** (hint/footer text removal in assist vs 110 pinned footer/link
geometry/click — named split or serialize), **106** (Assist Dir footer data/
cwd vs 110 layout/link render — split), **107** (isearch status/input vs 110
assist input/render — split), **108** (internal/commands About link vs 110
assist — split), **109** (pointer/PRIMARY host_input vs 110 assist clicks —
split), **115** (symbol keymap/input vs 110 assist input — split), **116**
(Dir header/rows host_render/commands/input vs 110 assist — split), **118**
(host special/persistent buffers + render/input/assist overlap — split named or
serialize), **119** (touchpad scroll host_input/wayland vs 110 assist scroll?
split if input/render), **103/105** (VC service/view actions vs 110 assist
link actions — production host_vc/service-client overlap? 110 reuses existing
VC actions/local host action; split if commands/input hooks). **Doc-only
coordination:** README Assist section, test numbering and PPM baselines; lead
integrates docs. **Parallel-safe with:** active **111**, queued **114**
(samples/tests096/142 disjoint production; docs only), merged **101** (`f160d4391`) if only
host_render partial geometry is named-split or avoided. Preserve 040 cached
async VC snapshot/no host git, 027 section scroll/actions, bounded/column-fit/
UTF-8 rows, secret/token/path non-leak (logs never verbatim branch/path;
structural lengths/fp only), dark/light/scale/partial redraw. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Match Electron Bred's Assist sidebar bottom area: the VC branch/head rows and
the current-directory path form a footer pinned to the bottom of the sidebar
pane (always at the pane bottom, not merely appended after the other content
at the bottom of the scrollable info list, and never scrolled out of reach), and
they are real link-styled clickable controls: VC branch/head open the
corresponding VC actions, and each Dir path component opens that directory
(like Trich `Ed.makeMlDir` `open link` segments).

## Current state (verified on main `0c3491b87`)

- Electron Bred `ext/assist/assist.mjs` builds a full-height flex column
  `.assist-main-body`; `append(body, divCl('assist-end-spacer'))` followed by
  end extras (`setBranch()`, `setDir()`), and `ext/assist/assist.css`
  `.assist-end-spacer { margin-top: auto; }` pushes the Branch/Head and Dir
  extras to the bottom of the sidebar pane. `setBranch()` creates three
  clickable cells: branch icon `data-run="vc branch"`, branch name
  `data-run="vc status"`, short hash `data-run="vc log one-line"`, styled by
  the generic `[data-run]` emphasis/link color/cursor. `setDir()` uses
  `Ed.makeMlDir(view.buf.dir)`: each path segment is a
  `span(data-path, data-run="open link")` link while `/` separators are plain;
  clicking a segment opens that directory link.
- Native `host_assist.c` currently appends `vc` and `dir` sections as the last
  flat lines of the same `HostAssist.lines[]` list after all other info
  (`assist_add_footers` → `assist_add_vc_footer`/`assist_add_dir_footer`),
  with `footer_reserve` only preventing content truncation. They scroll with
  the whole list: when content is short they sit right after the other info
  (not at the pane bottom); when content is long they can be below the fold
  (existing 140 test explicitly expects `dir_footer_line < scroll+rows` and
  below-fold at top). `Dir:` is a single safe no-op row
  (`HOST_ASSIST_ACTION_NONE`), and VC rows are actions (`VC_STATUS`/`VC_LOG`)
  but are rendered with generic text color/no link styling/cursor distinction
  from Trich's clickable links; Branch/Head are one text `Branch: ...` /
  `Head: ...` row each, not segmented actionable link cells; Dir path is not
  clickable.
- Existing tests/PPMs (`tests/140-assist-vc.sh`, 116/120) assert the footer as
  the true last flat line, below-fold/scroll reachability, no-op Dir click,
  and `dir_footer_*` fields; these need intentional redesign while preserving
  VC cache/actions/fallback, section windows/scroll, and non-leak logs.

## Requirements

- Footer pinned at the bottom of the visible sidebar pane: reserve/render a
  fixed bottom footer region inside the Assist pane (VC rows + Dir row) that
  stays at the pane bottom regardless of whether the info list is short or long;
  the content above gets its own scroll/window area and scrollbar/range (so
  scrolling content never pushes/hides the footer; footer always visible unless
  pane too tiny to fit, then bounded/clamped predictably). Keep bottom ordering
  VC then Dir (or match Trich Branch/Head then Dir), content/footer border/
  spacing clean and consistent with existing sidebar geometry; small/narrow
  panes clamp/truncate safely with no overlap/negative area/clipped row. Update
  geometry/log fields (e.g. footer y/rows/first line, content rows vs footer
  lines, scroll max) and script hooks/`assist sections`/`assist scroll` so the
  footer is not counted as content scroll; keep 027 per-section scroll/cache
  and 040 async VC snapshot/fallback behavior intact.
- Make footer items link-styled and clickable like Trich:
  - VC: branch/status/head cells become distinct clickable link targets (use
    existing read-only `vc status`/`vc log`/`vc info`/VC viewer actions or
    bounded host actions as appropriate; no mutating git commands/commit/push
    unless explicitly available; if `vc branch` command is not implemented,
    make Branch row open status/info or document mapping matching available
    read-only VC actions, while preserving key `vc status`/`vc log` semantics).
    Render branch icon/name/hash rows with Trich-style link color/emphasis,
    hover pointer cursor and action hit-testing; `VC: -` fallback not clickable.
    Match Trich's three-cell branch row content where feasible (branch icon,
    branch name, short head hash + dirty indicator) bounded/column-fit safely.
  - Dir: render the `Dir:` line/path as link-colored clickable path segments
    (home `~` handling/clean absolute/relative path display matching existing
    Dir footer scope/path; `/` separators plain, each segment carries its
    resolved target path internally) so clicking a directory segment opens that
    directory via existing `open-dir` path-attempt semantics (pane placement/
    focus behavior consistent with Trich `open link`/native open-dir; structured
    errors/no mutation on denied/missing; never leak raw path in logs beyond
    existing bounded length/fp/scope; clamp/truncate long paths with safe
    hit-testing). Keep scroll wheel/click separation: clicking footer link
    activates, clicking border/blank footer space consumed/no-op, wheel over
    footer does not desync content scroll.
- Add additive safe logs for footer geometry/segments/hit/click (counts,
  target lengths/scope, action kind, result/ok/no_mutation; no raw branch/path/
  page text) and update script hooks if needed. Update `README.md` Assist
  bottom-footer/link docs and `tests/140-assist-vc.sh` + 116/120 PPM/log
  expectations, with new coverage: pinned bottom for short and long content,
  scroll content only footer fixed, small-window clamping, VC/Dir link styling
  and pointer/hand cursor, branch/head/dir segment clicks with service request
  evidence, non-git/fallback no-op links, dark/light/scale PPM, partial redraw,
  non-leak/token/path checks, existing section scroll/actions intact.

## Acceptance

- Focused `tests/140-assist-vc.sh` (and affected 116/120) pass twice; full
  `make -C host-wayland check` passes; PPM/log evidence shows
  pinned footer at pane bottom with short and overflowing content, scroll
  independence, clickable VC/Dir links, pointer cursor/hover, and no leaks.
- Report branch, commit, exact tests/PPM/log evidence, footer/link mapping,
  geometry/log fields changed, and residual limitations (e.g. if Trich's exact
  `vc branch` action has no native mutating equivalent).
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-110"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-110-assist-footer-links "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
