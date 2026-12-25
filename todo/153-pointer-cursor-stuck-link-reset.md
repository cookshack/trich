# 153 — Pointer cursor stuck as hand/pointer over links (missing reset to arrow/default)

Status: done 2026-12-25 — merged `b582ecb` (rebased `fbaf811`..`3568f00` onto main `ec5185e`; TEST-COVERAGE union): pointer cursor refresh/reset/reapply parity across Markdown wrapped/scrolled/reload/redirect/prompt overlay, About/Man/VC/Assist/Dir/Buffers/Options/modeline/scrollbar/gutter/text; default-arrow reset on off-link motion/click redirects/stationary wheel/layout/theme/zoom/focus/resize/leave/re-enter/rapid motion; additive `host_cursor` apply/reset source/reason/fallback/requested logs; missing-cursor fallback default arrow (never hand); per-pane hit scoping; raw pointer-enter/leave hooks; scale=2 private Weston; `tests/188-pointer-cursor-reset.sh` 879 lines + host_unit 810/0; README/TEST-COVERAGE. Gates: worker focused 13-test batch twice PASS (23.2s/31.9s), shellcheck 188 baseline SC1091 only, full host 127/127 PASS wall 193113ms unit 810/0 pre-rebase; lead post-rebase build + focused 188/186/187/185/094/104/115/138/140/161 PASS 10/10 13.1s + host_unit 886/0; canonical rebuilt fresh. Residual: headless Weston keeps 1024x608 after unmaximize configure per existing 113 behavior; full theme/config contracts covered by 094.
Priority: p1
Area: host pointer cursor update/reapply + link/action hit reset across surfaces / tests+docs
Verified against: main `ca92e4c` (2026-12-25; planner sync #77; 153/154/160 WIP; 155-157 queued)
Touches: `host-wayland/{host_input.c,host_platform.c,host_internal.h,host_render.c if cursor refresh hooks,host_markdown.c,host_special_views.c,host_assist.c,host_vc.c,host_commands.c if hover/pointer,host_prompts.c if overlay hit,host_commands.c? ,README.md,TEST-COVERAGE.md,tests/094-cursor.sh,tests/104-about-describe-command.sh,tests/115-overlay-clicks.sh,tests/138-vc.sh,tests/140-assist-vc.sh,tests/161-per-pane-modelines.sh,test-headless.sh,new focused link-hover-reset test,host_unit_tests.c}`; no logic-go service/PROTOCOL production changes expected (host cursor/hit geometry only).
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** palette, **127/161** per-pane modeline pointer geometry, **094** cursor theme/probe, **104/115/138/140** link/row hit tests, **106/116/120/121/125/126** preserve-only baselines; existing `host_cursor_update`/`host_cursor_desired_kind`/`host_cursor_apply` (`host_input.c`, `host_platform.c`) and link hit functions (`host_markdown_link_hit_at`, `host_about_link_hit_at`, `host_man_link_hit_at`, `host_vc_*`, `host_assist_hit_action`, `host_buffers_hit_at`, modeline/scrollbar/tab/prompt hit helpers) are affected. **Split required (named sections):** merged **129** (host modeline parity/Dir header/mode label) shares `host_render.c`/modeline hit/cursor geometry; 129 owns modeline layout/close x, 153 owns cursor desired-kind/reset behavior across modeline/links — named function/hunk/test split or serialize; merged **133** (modified-on-disk popup) shares overlay/pointer/hit handling in `host_input.c`/`host_render.c`; 133 owns popup geometry/actions, 153 owns cursor reset/desired kind around overlays — named split or serialize; in-flight **130/132** logic slices production-disjoint (docs/test numbering only); live **128** active-line/cursor palette uses cursor drawing, 153 owns OS pointer cursor kind; named split; **131** Describe/ASCII utility views, **134** clear echo, **136** Docker UI, **137** ruler, **138** prompt panel, **139** function keys, **140** profile go, **141** close all, **142-152** share host input/platform/render/special/assist/README/tests in other functions — named ownership or serialize; **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), logic-only cards **098/130/132/135** with named docs/test splits; host cards only with named function/test-hunk splits or after serializing (129/130/132/133 merged baselines). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, 124 palette baseline, 127/129 pending modeline geometry, 094 cursor sizing/theme/scale contracts, 106 cwd, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): pointer often gets stuck showing the
hand/pointer cursor over a link instead of returning to the default arrow;
"maybe after it hovers over a link it's missing the reset to the arrow?".
Wayland cursor handling must always reflect the current pointer position/
UI state: hovering a link/action/row sets pointer, leaving/moving to
non-interactive content immediately reapplies default arrow; no stale
pointer state across link clicks/redraws/scroll-with-stationary-pointer/
overlay open-close/focus/tab/pane/resize/theme/scale/pointer leave/re-enter.

## Current state

- Host cursor implementation: `host_cursor_desired_kind(Host *h)`
  (`host_input.c:7816-8097`) returns `DEFAULT`/`POINTER`/`TEXT`/`RESIZE_H`/
  `RESIZE_V` based on `h->pointer_x/y` and current UI state: window/assist
  toolbar controls (`host_window_control_at`/`host_assist_control_at`),
  yes/no confirm hits, pane drag, prompt overlay cursor hits
  (`host_prompt_overlay_cursor_hit`), scrollbar, pane split resize,
  Assist (`host_assist_contains` → `host_assist_prepare` →
  `host_assist_hit_action`), Man links (`host_man_link_hit_at`), VC hunk/log
  hits (`host_vc_hunk_hit_at`/`host_vc_log_hit_at`), About links
  (`host_about_link_hit_at`), modeline pane (`host_modeline_pane_at`),
  special surfaces (About/VC/Describe/Messages/Buffers/Options hits),
  host prompts execute/overlays, area tab bar (`host_area_tab_at`),
  pane modeline row → pointer if pane id, Dir header/entry/mark/chmod/open
  target (`host_dir_header_hit`/`host_dir_click_target`), Code rows,
  Markdown links (`host_markdown_link_hit_at`), Processes rows, output
  default, editable gutter/text (`TEXT`), core text; many early returns.
  `host_cursor_update` (`host_input.c:8101-8114`): calls
  `host_cursor_load(h)`, returns if `!h->pointer_in`; computes
  `kind = host_cursor_desired_kind(h)`; **early-returns if
  `h->cursor_set && h->cursor_kind == kind`**; else
  `host_cursor_apply(h, kind)`. `host_cursor_apply`
  (`host_platform.c:1282-1323`) early-returns if `!h->pointer ||
  !h->pointer_in || !h->pointer_enter_serial || !h->cursor_ready ||
  !h->cursor_theme || !h->cursor_surface`, or if
  `host_cursor_metrics(h, kind, &m)`/`m.image`/`buffer` missing (does not
  update `cursor_set/cursor_kind` on failed apply); otherwise attaches
  cursor surface, sets cursor via `wl_pointer_set_cursor(pointer,
  pointer_enter_serial, cursor_surface, hx, hy)`, sets `cursor_set=1`,
  `cursor_kind=kind`, logs `info host_cursor kind=...` (no source field on
  apply; probe has `source=probe`). `host_cursor_get` caches per-kind
  `wl_cursor*`; `host_cursor_lookup` falls back pointer/resize names to
  default cursor names (`pointers`/`texts`/`resize_h`/`resize_v` →
  defaults).
- Update call sites (grep): `host_pointer_motion_event` (`host_input.c:6494-
  6502`) calls `host_cursor_update` on every pointer motion; `pointer_enter`
  (`6456-6473`) sets `pointer_in=1`, `pointer_enter_serial`, x/y, calls
  update; `pointer_leave` (`6476-6492`) sets `pointer_in=0`,
  `pointer_enter_serial=0`, `cursor_set=0`, cancels drag/axis and hover;
  `host_cursor_on_scale_change` calls update; `host_cursor_probe` bypasses
  apply and probes desired kind. **No calls after redraws/state/layout
  changes/scroll/wheel/click/focus/overlay close/keyboard/theme change when
  pointer stays stationary**; also `host_pointer_motion_event` calls
  `host_cursor_update` *before* `host_confirm_update_hover`/
  `host_sb_update_hover`/drag/selection updates; `host_cursor_update`
  early-returns when same `cursor_kind` so stale desired state may persist.
  Check pointer button/axis handlers and Wayland enter/motion ordering/
  serial handling; resizing/scrollbar/overlay click handlers may set
  pointer kind/geometry then redraw without cursor refresh; `pointer_leave`
  does not call `wl_pointer_set_cursor(NULL)`/reset OS cursor explicitly
  (surface leave normally resets compositor cursor, re-enter update).
- Link hit predicates may return stale/over-broad pointer results:
  `host_markdown_link_hit_at` (`host_markdown.c:519-525`) uses
  `host_markdown_hit_active` + `host_markdown_link_at(ae,line,col)` (verify
  uses current pointer/render geometry, wrapped lines, scroll, stale
  layout after redraw/scroll); About/Man/VC/Assist/Buffers/Options/Messages
  hit functions; row hover (`host_code...`, Processes rows, Dir rows now
  pointer for any clickable target, buffers/options every row) may remain
  pointer due to desired-kind rules or stale hover cache; prompt overlay
  cursor/hits. Existing tests probe cursor kinds over links via
  `host_cursor_probe` only (no actual motion/enter/leave/redraw-transition
  reset sequence): 094 cursor theme/scale, 104 about links, 115 overlay
  clicks, 138 vc, 140 assist, 161 modeline pointer/text, 112 code rows,
  095 buffers, etc.; 094 asserts `host_cursor kind=pointer/default` probes
  and `host_cursor` apply logs but no regression for pointer→default motion
  after link hover/click/scroll/redraw.

## Requirements

1. **Fix stale pointer reset and reapply timing.** Audit all link/action
   cursor transitions and make cursor state authoritative to current
   position/UI: (a) every pointer/state/layout change that can change what
   is under the pointer must refresh cursor kind: motion/enter/leave,
   wheel/axis scroll, pointer button down/up/click actions, keyboard
   commands that redraw/navigate/scroll/focus/switch tab/bury/close/open
   overlay/prompt, service snapshot/redraw completion under stationary
   pointer, theme/palette/scale/zoom/resize, pane layout changes, pointer
   capture/overlay open/close, modeline/tab changes, assistant/toolbar/
   sidebar toggles; call `host_cursor_update` after state/hover updates
   (move after hover/scrollbar updates in `host_pointer_motion_event` as
   needed) and in the render/layout/state-update path when `recompute`
   needed (cheap binary check; avoid log spam/perf issue—only apply/log
   when changed or geometry revalidated after redraw without repeated
   identical logs). (b) `host_cursor_update` must recompute desired kind
   from current state every refresh until valid; do not assume same kind
   means geometry/link cache still valid if hit state changed; invalidate/
   refresh hit caches (`host_assist_prepare`, markdown layout, etc.) as
   needed before deciding; if `desired != current` apply new kind; if apply
   fails/kind image missing, fall back to available default cursor image and
   keep logical state consistent (no persistent pointer when default
   available; log/fallback safe); ensure `wl_pointer_set_cursor` reissued
   with valid enter serial when needed after surface/enter/serial changes,
   including applying default arrow on pointer leave or re-enter; handle
   cursor kind cache/theme reload (`host_cursor_load`) resetting `cursor_set`
   so next update re-applies (currently `host_cursor_load`/theme change
   resets cache? check `cursor_set` handling).
2. **Fix link/row hit predicates to return default off links.** Audit all
   pointer-kind branches in `host_cursor_desired_kind` and their hit
   helpers for stale/over-broad pointer results specifically links/clickable
   cells: Markdown rendered links (`host_markdown_link_hit_at`, multi-line/
   wrapped/scrolled/inline/code links, after markdown reload/mode switch/
   modified-on-disk overlay open/close), About links, Man links, VC rows/
   hunks/log, Assist actions/headers/rows/sidebar (incl. closed/retracted
   sections, extra headings), Buffers/Options/Messages/Describe/About
   row hits, Dir header links/entries/mark/chmod, Code rows, Processes
   rows, prompt overlays/suggestions/execute list, modeline pane/tab/close
   slots (pending 129), scrollbar/splits/toolbar controls. Hovering a link
   sets pointer; moving anywhere off a link to plain text/gutter/background/
   another non-link pane/header/body immediately yields default arrow (or
   text over editable content where expected); clicking a link that
   opens/closes/redirects/scrolls or opens a confirm/popup must refresh
   cursor for the new UI under the stationary pointer (do not leave hand
   cursor over new background/non-link; if new overlay action under pointer
   pointer stays correct). No state mutation from cursor refresh; no extra
   `host_cursor` log event when kind unchanged unless explicit transition
   log; add additive diagnostic log on kind transition/apply (current
   `host_cursor` logs kind/size/...; add optional source/reason field if
   useful without breaking existing regexes—tests often match prefix
   `^info host_cursor kind=...`, check existing assertions before adding
   fields). Preserve cursor theme/config/size/scale/hotspot protocol
   (`094`), text I-beam over editable/core, resize over splits/drag,
   scrollbar pointer, prompt/dialog pointer, pointer precedence table.
3. **Tests/docs/non-negotiables.** Add focused host test driving real
   Wayland pointer enter/motion/leave/click/wheel/key/resize/redraw
   sequences (script `pointer-move`/click/wheel or raw input hooks;
   headless Weston) over each link/action surface: Markdown rendered link
   (inline/link list/scroll/wrapped/after reload/popup), About links,
   Assist row/header, Man link, VC log/diff rows, Dir header/link/entry,
   Buffers/Options rows, modeline close/pane, prompt overlay suggestion,
   scrollbar; assert cursor log transitions pointer→default (and
   text/resize where applicable) on moving off link, after click/overlay
   open/close/redirect, after wheel scroll with stationary pointer, after
   keyboard navigation/redraw/focus/tab switch/theme/scale/resize, after
   pointer leave/re-enter, and that rapid motion does not leave stale
   pointer; existing `094-cursor.sh` probes/theme/scale plus 104/115/138/
   140/161/112/095 cursor expectations still PASS (update assertions only
   if additive log fields intentional). Include PPM/log evidence for hover
   state surfaces/geometry and no regressions; token/path/secret non-leak.
   Update README/TEST-COVERAGE pointer/cursor section documenting
   recompute/apply/fallback/reset rules and supported surfaces. Preserve C
   host + Go logic service split, canonical contracts, 075 path-attempt
   policy, role/capability checks, redaction, 094 cursor config/theme/scale,
   124 palette baseline, 127/129 pending modeline/pointer geometry, 106
   cwd; no logic service/PROTOCOL/option-schema/theme/benchmark changes; no
   `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused link-hover-reset/cursor test + `tests/094-cursor.sh`, affected
  link/overlay/Assist/VC/modeline tests (`104/115/138/140/161/112/095`),
  `test-headless.sh` cursor sections PASS twice for focused and `make -C
  host-wayland check` (supported `HOST_TEST_JOBS`) PASS once full (document
  unrelated flake rerun).
- Evidence matrix: for each link/action surface `host_cursor kind=pointer`
  when on link and `host_cursor kind=default` on immediate off-link motion;
  transitions recover after click/overlay open-close/redirect, wheel scroll
  stationary pointer, keyboard redraw/scroll/focus/tab, theme/scale/resize,
  pointer leave/re-enter; no stuck hand cursor; desired kind matches probe
  after every transition; text/resize/scrollbar precedence unchanged;
  cursor apply/fallback logs, theme/scale tests pass, no token/path leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-153"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-153-pointer-cursor-reset "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  in-flight 129 (modeline pointer geometry) and 133 (popup overlay hit),
  plus ready host cards 128/131/136/137/138/139/141/145/146/148/149/150/151/
  152. Commit WIP after each compiling milestone; report branch, hashes,
  tests, results, PPM/log evidence, residual risks.
