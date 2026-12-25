# 148 — Bred Assist spacing and header background colors

Status: done 2026-12-25 — merged `59b0216` (rebased `984d8a9`+`97369a2`+`ce42188`+`59b0216` onto main 8d1e04c): host Assist Bred spacing/header fills — shared `HostAssistRowGeom` geometry (outer 0.5rem padding, section gaps/0.25rem header bands with `status_bg` fill, 0.25rem body group + 1px fill border-bottom, 2rem end spacer, inset text/footer widths, pixel-height scroll/reveal, hidden geometry excluded from scene head hash), host_assist.c 609 lines + host_internal.h/host_render.c; new `tests/176-assist-spacing-headers.sh` 685 lines; adapted 120/140 tests; lead README/TEST-COVERAGE/tiers docs. Gates: worker host-unit 288/0 + focused 116/120/140/176 PASS twice + full host 116/116 PASS 153.99s on old base; lead post-rebase focused 116/120/140/176 PASS 3.9s; combined full host gate on merged main. Residual: line-index scroll granularity can leave up to one line/gap blank below spacer; tiny <=3-row panes drop vertical rhythm; inset footer can ellipsize long Dir path one segment earlier.
Priority: p1
Area: host Assist renderer layout/geometry/theme colors / PPM + pointer/scroll tests
Verified against: main `7853253` (2026-12-25; planner sync #63, includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_assist.c,host_internal.h,host_render.c if Assist geometry/draw integration,host_input.c if sidebar hit geometry,README.md,TEST-COVERAGE.md,tests/120-assist-extras.sh,tests/140-assist-vc.sh,tests/116-assist-sidebar.sh if exists,test-headless.sh,new focused Assist spacing/bg test,affected sidebar/PPM tests,host_unit_tests.c}`; `syntax/palette/*` only if documented Bred `--clr-fill` mapping needs metadata (no new theme engine); no logic-go service/PROTOCOL/row-text changes expected (Assist lines rendered host-side from existing snapshot data; verify optional additive log fields only).
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** palette/theme baseline (Solarized/modern colors), **027** Assist sidebar basics, **116/120/140** Assist extras/VC tests, **121/125/127** layout/modeline/tab contracts, **064/070/106** preserve-only baselines; existing `host_assist.c` `host_assist_draw`/`assist_add_section`/section/footer geometry and 120/140 PPM tests are affected. **Split required (named sections):** live **129** (host modeline/Dir header/content row geometry) shares `host_render.c`/pane content layout/README/PPM tests; 129 owns modeline/Dir header, 148 owns Assist pane content row/padding/section header draw — named function/hunk split or serialize; live **128** (active-line underline/cursor color) shares `host_render.c` palette usage; 148 maps Bred `--clr-fill` to existing palette fill token for Assist headers only; 128 owns active-line/cursor palette/draw — named function/hunk split or serialize; live **136** (Docker UI), **137** (ruler), **131** (utility views), **133** (disk popup), **138** (prompt panel), **139** (function keys), **141** (close all buffers), **142/143/144/146/147** share host_assist/host_render/host_input/README/tests in other functions — named ownership or serialize; live **120/140** tests are Assist-specific shared test files (doc/test-hunk coordination); logic slices **098/130/132/135/140/142/143** production-disjoint (host-only; docs/test numbering shared only); **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/130/132/135** (logic-only slices), plus logic Dir cards 140/142/143, host cards only with named function/test-hunk splits or after serializing. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, Assist actions/pointer hit geometry/footer/pending/VC/Man/Code/Dir sections, 124 palette baseline all palettes, 127/129 pane geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing bred assists nice spacing and the
bg clrs on the headers in assist". Bred Assist sidebar has outer/section
padding and vertical gaps plus filled section-header backgrounds
(`--clr-fill`) that separate groups; Trich's host Assist renders compact
unstyled text rows with no distinct header fills/spacing. Match Bred's
Assist spacing and header background colors in the native host rendering
across all Assist modes/sections while preserving actions, scrolling, footer,
pointer hit geometry, and PPM/log contracts.

## Current state

- Bred oracle `~/src/bred/ext/assist/assist.css` (full file ~260 lines):
  - `.assist-ww { width:100%; height:100%; padding:0.5rem 0.5rem 0 0.5rem;
    display:flex; flex-direction:column; }` (outer top/left/right padding).
  - `.assist-main-body { height:100%; min-height:100%; margin-bottom:2rem;
    display:flex; flex-direction:column; }` (bottom spacer room).
  - `.assist-callers, .assist-def, .assist-extra, .assist-pages {
    border-bottom: solid 1px var(--clr-fill); }` (separator under section
    body).
  - `.assist-callers-h, .assist-callers, .assist-def-h, .assist-def,
    .assist-extra-h, .assist-extra, .assist-pages-h, .assist-pages {
    padding: 0.25rem; }`.
  - `.assist-callers-h, .assist-def-h, .assist-extra-h, .assist-pages-h {
    margin-top: 0.5rem; background-color: var(--clr-fill); display:flex; }`
    (section headers get top gap + filled background; e.g. Tabs/Subagents/
    Subsessions/Pages/Callers/Def/mode extras headings and transcript tool
    section headers).
  - `.assist-def, .assist-sig { padding-top:0; }`,
    `.assist-code { margin-top:0.5rem; display:grid; grid-template-columns:
    minmax(min-content,max-content) auto; grid-gap:0.5rem; }`,
    `.assist-page > div`/caller row padding/border details, `.assist-caller-
    num { background-color: var(--clr-fill); }`,
    `.assist-subagent` row padding/gap, `.assist-extra...`, `.assist-end-
    spacer { margin-top:auto; }`, `.assist-brief/` etc. Read full
    `assist.css` and `assist.mjs` DOM (`assist-main-h`, `assist-main-body`,
    `assist-mode-w`, `assist-extra-h`/`assist-extra` for each extra/heading)
    for exact spacing/padding/background semantics; `--clr-fill` theme var
    mapping must be checked against `css/bred.css` theme tokens and native
    `HostPalette` fields.
- Native host Assist: `host_assist.c` builds `HostAssist` lines
  (`HOST_ASSIST_LINE_HEADER`, `HOST_ASSIST_LINE_SECTION`, `TEXT`, `DIM`,
  rows/actions/footer), `host_assist_draw` (~2918-3005) simply loops
  `content_view_rows` rows, `row_y = y0 + r * h->line_h`, draws text via
  `draw_text_run` at `body_x0` with color (`text_emph` bold for
  header/section/current, `text_dim` for DIM, `text_primary` else); no
  per-section top gap, padding x/y, header fill rectangle, bottom border,
  or outer content padding adjustment. `host_assist.c` also computes
  `a->content_view_rows`, `body_x0/body_x1`, footer rows/footer_y/scroll,
  section windows, action/hit geometry (`assist_hit_at`/footer hit), logs
  `host_assist_section`, PPM appearance. Existing tests 120/140/116/027
  cover Assist sections/actions/VC/Code/Man/Dir/footer/PPM dark/light/
  scale2; no spacing/header fill coverage. `host_assist_header` mode lines
  (`Assist`, mode/title) likely `HOST_ASSIST_LINE_HEADER`; Bred mode header
  style is separate (`.assist-main-h`/`.assist-mode` color syntax0, no fill
  except section headers) — distinguish header vs section headings.

## Requirements

1. **Match Bred spacing/layout geometry in host Assist.** Implement
   Bred-like vertical rhythm in `host_assist_draw`/geometry calculation:
   outer content padding (top/left/right ~0.5rem equivalent in scaled px/cells
   — map CSS rem to host cell/line units consistently and document formula),
   section header top margin/gap (~0.5rem) before each section heading,
   section header/body padding (~0.25rem) vertical/horizontal without
   crushing narrow panes; bottom section border/separator (~1px fill or
   equivalent line/cell) and end spacer/bottom margin (~2rem) so sections
   breathe/scroll; row spacing between section groups and current/row
   highlights; ensure text baseline/clipping/truncation/ellipsis widths
   respect reduced/inset content width and full pane right edge; update
   `content_view_rows`/scroll_max/scroll_top/reveal to account for variable
   row heights or reserved gap/border rows (model as rows/cell rows or
   pixel layout with geometry struct shared by draw/hit/scroll), footer
   pinned geometry (footer border/row area) unchanged in behavior and not
   overlapped; scale2/dark/light/modern/narrow/wide/hidden-tab/split panes
   adapt; no horizontal overflow into scrollbar/separator; no changes to
   right-edge separator/drag geometry unless needed.
2. **Header backgrounds/colors from Bred `--clr-fill` token.** Render
   section headings `.assist-extra-h`/callers/def/pages equivalents with a
   filled background using the existing palette token equivalent to Bred
   `--clr-fill` across Solarized dark/light and modern dark/light; verify
   Bred CSS theme variable values and map to `HostPalette` UI fields (do
   not guess/generate new palette family; document mapping; palette_data/
   palette_ui parity checks if metadata touched, coordinate 124 baseline/128).
   Header text/color remains Bred-consistent (emph/dim/syntax0/mode color as
   existing host/Bred; header fill spans full inner width from body_x0 to
   body_x1 including horizontal padding; selected/current rows/footer/
   hover/action colors unchanged; `assist-caller-num`/similar cell fill if
   applicable). Keep header background visible on active/selected/footer
   and dark/light/modern; ensure visual hash/damage/partial redraw/Assist
   cache invalidation accounts for new layout/colors/active palette.
3. **Actions/pointer/scroll/tests/docs/non-negotiables.** Shared layout
   geometry must keep Assist action rows/footer hits/sidebar hover/click/
   scroll/footer links and section scroll windows aligned after added
   spacing/header fills (no row-offset misclicks); existing section
   windows/log `host_assist_section`/footer logs/PPM/redaction preserved;
   update hit-testing to use same computed row heights/positions. Add
   focused host Assist spacing/header-fill test (PPM + log/section/pointer):
   fixture with multiple sections/headings (File/Dir/Listing/Marks, Session,
   Tabs/Subagents/Subsessions, Pages/Callers/Def, Man sections, VC, Code
   sessions, generic View etc as available), assert header fill pixel color
   in all four palettes/gaps/padding/borders vs body rows, scrollbar/
   footer/click target alignment, narrow/scale2/dark/light/modern PPMs,
   partial/full redraw parity, token/secret/path non-leak. Extend/adjust
   affected `tests/120-assist-extras.sh`, `tests/140-assist-vc.sh`,
   `tests/116-assist-sidebar.sh`/`test-headless.sh` PPM/geometry assertions;
   update target `tests` and README/TEST-COVERAGE (Assist layout/spacing/
   header fill + Bred token mapping). Preserve C host + Go logic service
   split, canonical contracts, 075 path-attempt policy, roles/capabilities/
   redaction, Assist actions/scroll/footer/pending/VC/Man/Code/Dir content,
   124 palette baseline all palettes, 127/129 pane geometry, 106 cwd; no
   logic service/PROTOCOL production changes unless strictly needed additive
   metadata; no option-schema/theme-engine/benchmark changes; no
   `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused Assist spacing/header-fill test, `tests/120-assist-extras.sh`,
  `tests/140-assist-vc.sh`, relevant `tests/116`/sidebar tests,
  `test-headless.sh` Assist/PPM sections and `make -C host-wayland check`
  (supported `HOST_TEST_JOBS`) PASS twice for focused tests and once full
  (document unrelated flake rerun); palette checks PASS if metadata touched.
- PPM/log evidence: multi-section Assist shows outer padding, header top
  gaps, padded rows, section baseline separator/bottom spacer; section-header
  filled background pixels match documented Bred `--clr-fill`-equivalent
  palette color in all four palettes, text/gap/header body colors readable;
  footer/scrollbar/action hit targets align with rows after spacing changes;
  scale2/narrow/tiny/split/windowed/hidden-tab PPMs, scroll/clip/reveal,
  partial/full redraw parity, no token/secret/path leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-148"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-148-assist-spacing-headers "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk/test splits
  with active host cards 129/128 (shared host_render.c geometry/palette),
  141 (Assist bury/close), 133/138/145/146 as applicable; 120/140 Assist
  tests are shared test hunks (doc/test coordination). Commit WIP after each
  compiling milestone; report branch, hashes, tests, results, PPM/log
  evidence, residual risks.
