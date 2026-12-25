# 144 — Bred Dir file-size thousands highlight (`dir-size-thou` syntax1 color)

Status: done 2026-12-25 — merged `4a6e4ed` (rebased `73d5860`+`0e228bd`+`2705e41`+`4a6e4ed` onto 627b052; focused test renumbered `173-dir-size-highlight.sh` since 172 taken by 147): host-only Bred Dir size column parity — added `host_dir_size_format`/`HostDirSizeSegment` + `host_dir_draw_size` in host_render.c: `<1000` plain, `1000..999999` plain high digits + syntax-keyword highlighted thousands group + plain padded 3-digit remainder, `>=1000000` plain millions + padded highlighted thousands group + plain remainder, no commas, unknown `?` plain, negatives plain, int64 max safe; right-aligned width-9 clipping/scroll_x/scale2/clip bounds/marked+selected backgrounds preserved, one shaped text run; palette mapping documented Solarized syntax1 cyan #2aa198 via keyword token, modern existing keyword tokens (no new palette field/engine); no logic-go/protocol/row-text change; new focused malformed-filename fix test `tests/173-dir-size-highlight.sh` 600 lines + host_unit `test_dir_size_format` 140 lines covering all boundaries, four palettes, live switch, partial/full redraw parity, narrow/x-scroll clipping, scale2, unknown `?`, marked/selected bg, pointer hit, token/secret non-leak; README/TEST-COVERAGE docs; worker gates host-unit 468/0 PASS, 005 PASS, focused 173 x2 PASS, affected 060/072/075/089/129/150/168 + 113/117/133/155/157/161 PASS; lead post-rebase focused 173/060/072/089/150/168/158 PASS + host-unit 468/0 PASS; merged ff-only onto 627b052, canonical host/Go rebuilt fresh; bench/tiers refreshed for 173 (188 full/139 fast, host 108/116). Residual: modern palettes reuse existing keyword token colors rather than new palette field per no-new-theme-engine constraint.
Priority: p1
Area: host renderer Dir size column segmentation/color / PPM + docs tests
Verified against: main `7767862` (2026-12-25; planner sync #62, includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_render.c,host_internal.h,README.md,TEST-COVERAGE.md,new focused Dir size highlight test,affected Dir/header/listing/PPM tests,host_unit_tests.c}`; `syntax/palette/{palette_data.h,palette_ui.json,check_palette.py}` only if the Bred syntax1 mapping needs a documented palette metadata note; no logic-go service/protocol/row-text production changes expected (host already gets `le->size`; verify raw size vs formatted row text).
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** palette/theme baseline (Solarized/modern palettes), **116/129?** Dir header work (pending 129 preserves/updates Dir modeline/top line), **127** per-pane modelines, **140/142/143** logic Dir work pending; existing Dir drawing is `host_draw_dir_row`/`host_dir_draw_cell` in `host_render.c`; PPM tests cover symbols/colors. **Split required (named sections):** live **129** (host Dir modeline/top path line/close x/clear-marks) shares `host_render.c`/Dir tests/README/PPM; 144 owns size-column glyph segmentation/color in `host_draw_dir_row`/helper; 129 owns modeline/Dir header/pointer chrome — named function/hunk/test-hunk split or serialize; live **128** (active-line underline/cursor color) shares `host_render.c` lexical/cursor draw + palette tests; 144 uses existing palette/syntax tokens only in Dir row size cell, 128 owns active-line/cursor palette/draw — named function/hunk split or serialize; live **131/133/134/136/137/138/139/141** share `host_render.c`/host_internal/README/PPM tests in other functions — named ownership or serialize; live **124** done baseline preserve; logic slices **098/130/132/135/140/142/143** production-disjoint (host renderer-only; docs/test numbering shared only); **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PPM/test numbering/colors test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/130/132/135** (logic-only slices), plus **140/142/143** named logic splits, host cards only with named function/test-hunk splits or after serializing. New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, 124 palette/theme baseline (all four palettes/dark/light/modern, `syntax1` equivalence, no new theme engine), 127/129 modeline/Dir header geometry/contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing bred's Dir highlight on the
file size, that helps read the size." Bred renders the Dir size column
with its thousands group(s) in a highlighted `dir-size-thou` span using
the syntax highlight color, making large sizes easier to scan. Trich host
currently draws the size as one plain text cell.

## Current state

- Bred oracle `~/src/bred/js/dir.mjs:373-463` `makeF`: size cell built by
  nested `size()` returning spans:
  - `< 1000`: one plain span `String(size)`;
  - `1000..999999`: plain text `String(Math.floor((size % 1000000) / 1000))`
    with class `dir-size-thou` (the thousands group) followed by plain
    `String(size % 1000).padStart(3, '0')` (remainder);
  - `>= 1000000`: plain millions `String(Math.floor(size / 1000000))`, then
    `String(Math.floor((size % 1000000) / 1000)).padStart(3, '0')` class
    `dir-size-thou`, then `String(size % 1000).padStart(3, '0')` plain.
  - Cell: `divCl('dir-size' + on, f.stat ? size() : '?', run)`; appends `'?'`
    when `!f.stat`; no comma separators are inserted (digits only, groups
    colored). Applies to every row kind (files/dirs/links), marked `.on`
    rows get fill background and keep highlight.
  `css/dir.css`: `.dir-size { display:flex; justify-content:flex-end; }`,
  `.dir-size .dir-size-thou { color: var(--clr-syntax1); }`, marked
  `.dir-w > div.on { background: var(--clr-fill); }`,
  `.dir-size[data-run] { color: inherit; }` (so normal digits inherit row
  color; only `.dir-size-thou` is colored). Bred theme vars define
  `--clr-syntax1` as the syntax-green token (check `css/bred.css`/theme
  token definitions for exact Solarized/modern values and compare Trich
  palette's equivalent `syntax1` class/token).
- Trich host `host_draw_dir_row` (`host-wayland/host_render.c:8563-8665`)
  builds `sizebuf` as `snprintf("%lld", (long long)le->size)` (or `"?"` for
  `le->mode == 0`) and draws the whole size cell via `host_dir_draw_cell(h,
  b, sizebuf, HOST_DIR_SIZE_COL, HOST_DIR_SIZE_W, 1 /* right_align */, ...,
  meta)` where `meta = pal->text_primary`; no thousand-group segmentation or
  highlight. `HOST_DIR_SIZE_COL=31`, `HOST_DIR_SIZE_W=9` in
  `host_internal.h`; `host_dir_draw_cell` clips fixed-width cells and aligns
  right using `display_width_segment`/`draw_text_run`; cell scroll_x/scale2/
  tiny pane clipping, selection/marked row fill, pointer/row hit geometry
  and `row.cells` from logic-go are separate (logic-go row text cells likely
  raw `size` string too — verify whether host should keep using `le->size`
  for highlight while row cells/pointer/copy semantics stay unchanged).
- Palette: `HostPalette` has `syntax[SYN_CLASS_COUNT]` filled from
  `syntax/palette/palette_data.h` lexical classes (Solarized-dark/light +
  modern-dark/light) and separate `dir_dir`/`dir_file`/`dir_link` UI
  colors; `palette_ui.json` mirrors UI/lexical metadata and
  `syntax/*check*` validates sync. Need identify the exact existing palette
  token equivalent to Bred `--clr-syntax1` (do not guess; compare Bred CSS
  theme variables with palette_data/palette_ui and dark/light/modern
  contrast) and use it consistently for all four palettes; if no existing
  `syntax1`-equivalent field exists, document/derive from existing syntax
  class (avoid new theme-engine/palette family work; update palette JSON/check
  metadata only if truly needed and coordinate with 124 baseline/128).
- Existing Dir/PPM tests (`tests/072-m7-dir-keys.sh`, `060`, `089`,
  `075-m7-theme.sh`, `116/129` header tests, PPM color probes) mostly test
  listing rows/symbols/selection; no test asserts the thousands span color
  or the size rendering group boundaries. `host_unit_tests.c` may have
  column/format helpers but no size grouping formatter.

## Requirements

1. **Render Bred-style size grouping highlight in the Dir size column.**
   In `host_draw_dir_row` (with a shared helper such as `host_dir_draw_size`)
   render the size cell as right-aligned segments matching Bred `size()`
   exactly: values `<1000` plain; `1000..999999` split at the thousands group
   with only that group colored in the Bred `syntax1`-equivalent palette
   color and the final 3 digits plain; `>=1000000` split into millions plain,
   middle thousands group (padded 3 in the middle when needed) highlighted,
   final 3 digits padded/plain; unknown `le->mode == 0` renders `?` plain;
   no commas/extra characters; preserve leading zero padding exactly like
   Bred (`1000` -> highlighted `1` + plain `000`; `1234` -> highlighted `1`
   + plain `234`; `12345` -> highlighted `12` + plain `345`;
   `1234567` -> plain `1` + highlighted `234` + plain `567`). Ensure the
   highlighted span is easy to read and distinct in all four palettes
   (Solarized dark/light, modern dark/light) and readable on marked/selected
   row backgrounds; verify Bred token mapping against palette_data/UI JSON
   and use existing palette token/class with any documented mapping (no
   palette regression for 124/128). Right-align the **entire** size string in
   `HOST_DIR_SIZE_COL`/`HOST_DIR_SIZE_W` exactly as today (segments keep
   contiguous cell columns, no gaps; preserve per-segment clipping if the
   string exceeds width, partial horizontal scroll/zoom/scale2/tiny panes,
   mixed-width fonts/UTF-8 width); row fill/marked background and selection
   highlight draw behind all segments; `?`/any future unknown formats plain;
   no pointer/hit/cell metadata change (row click/chmod/mark targets remain
   correct), no protocol/service row text change unless a documented
   additive necessity (prefer host-only `le->size` formatting).
   Add a helper unit test/formatter for boundary values
   (`0,1,9,99,999,1000,1001,1234,9999,12345,99999,999999,1000000,1000001,
   1234567,999999999, large int64/negative?` decide/clamp) and confirm exact
   segment boundaries/colors match Bred JS DOM.
2. **Host renderer integration/logs/hash/partial redraw.** Ensure segments
   draw through existing clip/scroll/scale paths with same baseline/cell
   geometry, no visual-hash/partial-damage gaps (if visual hash includes Dir
   row text/color, include segment color or ensure redraw on palette/sort
   changes; existing renderer hash behavior preserved), and no extra
   allocations/overflow; preserve Dir header/modeline (pending 129), marks,
   sorting/filtering, selection fill, pointer hit regions, assist/sidebar and
   palette switching live redraw (dark/light/modern/solarized).
3. **Tests/docs/non-negotiables.** Add focused host Dir size-highlight test
   (headless Weston/real Wayland PPM + log evidence): fixture files/dirs
   with sizes spanning 2, 4, 18 (owner example), 999, 1000, 1234, 12345,
   999999, 1000000, 1234567, unknown stat `?`; assert PPM pixels at expected
   digit columns show highlighted thousands group in the Bred-equivalent
   `syntax1` color and plain remainder/other cells, right alignment preserved,
   marked row background + highlight both visible, dark/light/modern palettes,
   scale2, scroll_x/x-clipping, tiny/narrow pane, partial/full redraw parity,
   row/pointer cell hit unaffected, token/secret/path non-leak. Extend
   affected Dir tests (`072/060/089/075/116/129-as-applicable`) where exact
   PPMs/colors change; update host README/TEST-COVERAGE (Dir size
   formatting/highlight + Bred oracle tokens/palette mapping) and palette
   parity docs/checks if palette metadata touched. Preserve C host + Go logic
   service split, canonical contracts, 075 path-attempt policy, role/
   capability checks, security/redaction, 124 palette/theme baseline and all
   four palette fixtures, 127/129 modeline/Dir header geometry, 128
   active-line/cursor baseline (coordinate), 106 cwd; no logic service
   production changes unless strictly required additive metadata; no
   benchmark/latency/optimization cards/work, option-schema/theme-engine
   changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused Dir size-highlight test + affected Dir/PPM tests + `make -C
  host-wayland check` (supported `HOST_TEST_JOBS`) PASS twice for focused
  tests and once full (document unrelated flake rerun); palette/syntax checks
  PASS if touched; `go test ./...` logic-go unaffected PASS as applicable.
- PPM/log evidence: size column segmentation exactly matches Bred `size()`
  boundary rules (1000/1234/12345/1234567 etc), thousands span pixels use
  documented Bred `syntax1`-equivalent palette color in dark/light/modern,
  remainder/other columns plain/expected, right-aligned contiguous digits,
  marked/selected row bg + highlight, scale2/scroll/clip/tiny panes, partial
  redraw parity, no layout/hit regression, token/path non-leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-144"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-144-dir-size-highlight "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named `host_render.c`/Dir/PPM
  test splits with active host cards 129/128/138 and logic Dir cards
  140/142/143. Commit WIP after each compiling milestone; report branch,
  hashes, tests, results, PPM/log evidence, residual risks.
