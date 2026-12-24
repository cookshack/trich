# 110 — Assist sidebar: pin VC + Dir footer to the bottom of the pane and make them Trich-style links

Status: queued: ready — owner feedback 2026-12-24: pin Assist VC/Dir footer to pane bottom and make them Bred-style links; 040/100/106/111/116/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 110 worker
Priority: p1
Area: host Assist sidebar layout / pinned footer / clickable link rows
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `host-wayland/{host_assist.c,host_internal.h,host_input.c,host_render.c if partial/redraw geometry,README.md,tests/140-assist-vc.sh,tests/116-assist-sidebar.sh,tests/120-assist-extras.sh,other assist PPM tests affected}`;
no logic-go/service/protocol production changes (reuse existing VC
status/log/read-only actions and open-dir requests; if a link needs an additive
host action only, keep it local), no launcher/profile/opt/bench changes. No
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none (040 merged). **Hard file conflicts:** active **064** top/processes/options host_input/commands/render/tests sections and active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures; shared host files require named function/hunk split or serialize; 110 owns Assist footer pin/data geometry/link click routing in `host_assist.c`/`host_internal.h`/`host_input.c`/partial `host_render.c`/tests140/116/120 — named function/hunk split with 064/070 or serialize. **Split required (named sections):** **104** hint/footer text removal in assist vs 110 pinned footer/link geometry; **107** isearch input/render vs 110 assist input/render; **108** host_internal/commands About link vs 110 assist; **109** pointer/PRIMARY host_input vs 110 assist click/link routing; **117** host_render/internal/wayland pane chrome vs 110 Assist partial geometry; **118** persistent special lifecycle/assist overlap; **119** scroll/input vs 110 assist scroll; **122** host commands/input/render tab sections; **124** host palette/theme/options sections; **103/105** VC actions/service-client hooks vs 110 assist link actions (named host_vc/service-client split if shared); merged **040/100/106/111/116/127** preserve cached async VC snapshot/no host git, current-dir/modeline/tab/display behavior. **Doc-only coordination:** README Assist section/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (logic-only service), **113** (runner files disjoint; docs/timing coordination with 064/070 bench docs), **117** (host_render/internal pane chrome if named-split/avoided), **119** (host_input/wayland scroll if named split/avoided), **108** (special_views/commands vs Assist production disjoint), host cards avoiding 110's production files. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve 040 cached async VC snapshot/no host git, 027 section scroll/actions, bounded/column-fit/UTF-8 rows, secret/token/path non-leak (logs lengths/fingerprints only), dark/light/scale/partial redraw. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
