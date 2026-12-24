# 127 — Per-buffer modelines belong at the top of the pane holding that buffer, not once at the top of the frame/window

Status: queued: ready — owner feedback 2026-12-24: "the per buf modelines
should be at the top of the pane holding the buf; currently it looks like it's
always at the top of the frame/win". No active workers.
Priority: p1
Area: host pane chrome / per-pane modeline rendering / layout geometry /
focus+pointer / status surfaces / tests+docs
Verified against: main `4b0c00a` (2026-12-24; `host-wayland/host_render.c`
`draw_status`/`h->content_top`/`h->status_top` render one global top status/
modeline surface for the active entry; `host_log_modeline` /
`host_mode_info_current` emit one `info host_modeline` record for the active
view/pane, `host_modeline_icon_hit` returns 0 with the top bar reserving no
modeline icon slot; README documents the single top status/area-tab-bar
geometry and `host_draw_mode_icon` only in Dir header/tab icons; Split panes
share the global content rectangle and have no per-pane modeline row; no
active workers)
Touches: `host-wayland/{host_render.c,host_internal.h,host_input.c if
hit-testing/scroll/assist geometry,host_commands.c if pane/modeline helpers or
focus/scroll/status logs,host_platform.c if geometry/hash fields,host_assist.c
if pane content geometry,host_vc.c/host_processes.c/host_markdown.c if
special-view pane rects need modeline row,README.md,TEST-COVERAGE.md,tests/*.sh,
affected PPM/geometry/log tests,new focused per-pane-modeline test}`;
optional `logic-go/PROTOCOL.md`/README docs only if additive pane snapshot
fields are needed (no protocol/schema change unless validated); no launcher/
profile/container/bench production changes and no `LEDGER.md`/`STATUS.md`/
`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none isolated;
**split required** named sections with live cards: **121** hidden-bar/last-tab
state/geometry in host_render/commands/input vs 127 per-pane modeline row
geometry; **122** tab-bar colors/brackets/entry cells vs 127 pane modeline
render; **104** host_render/prompts/assist visible text removal; **103/105** VC
host view/keys (special-view pane geometry if any); **106** cwd/prompts/Assist
geometry; **107** host_input isearch status; **108/109/110/116/117/118/119/120/
124/125/126** shared host_render/internal/commands/input/README/PPM/tests
sections — assign named function/hunk ownership or serialize. **Doc-only
coordination:** README/TEST-COVERAGE/test numbering/PPM baselines/shared test
hunks; lead integrates docs. **Parallel-safe with:** **098** (logic service
only; optional docs), **113** (test runner files disjoint; 112 capture quiet/
serialize), cards avoiding host_render/internal/pane-geometry/README/tests
hunks. Preserve 075 path attempts, C host + Go logic service split, canonical
contracts, capability/role checks, redaction/non-leak, pointer/wheel/focus
geometry, and existing Dir header/tab icon behavior. Do not edit `LEDGER.md`/
`STATUS.md`/`DECISIONS.md`.

## Goal

Match Trich/Electron Bred's per-pane modeline placement: every pane renders the
modeline of the buffer it holds at the top of **that pane** (mode/language
icon/name, modified/save indicator, buffer/mode/status summary as established
by the existing modeline metadata) — including every pane of a split layout,
so side-by-side panes show their own buffer modelines. Today the modeline/status
surface is effectively one frame/window-level top line for the active buffer
("currently it looks like it's always at the top of the frame/win"), which is
wrong when panes hold different buffers or the focused buffer is not the pane
being viewed.

## Current state (verified on main `4b0c00a`)

- `host-wayland/host_render.c` draws the top status/modeline content via
  `draw_status` / the global top bar geometry (`h->content_top`, `h->status_top`,
  top row shared across panes); `host_mode_info_current()`/`host_log_modeline()`
  derive and log one active entry's mode metadata per render, and
  `host_modeline_icon_hit()` returns 0 (`top bar has no icon slot`). The README
  (`Native mode/language metadata`, `Modified-buffer indication`) documents one
  top status bar and modeline logs with zero geometry/clickable fields.
- Split panes are laid out as one shared content rectangle below the global
  top bar/area tab bar (`host_draw_service_panes` pane rects/pane y/rows,
  `host_pane_content_rows`, pane click/hover/focus geometry, assist sidebar
  geometry). Panes have no per-pane modeline row; Dir/Code/special views draw
  their own header/content but modeline/mode/save metadata is not a row at the
  top of each pane for the pane's own buffer.
- Area tab bar (one top bar per window/area, hidden at 0 tabs/blank startup per
  121) and pane focus/chrome borders (117) are distinct from the per-buffer
  modeline; existing modeline logs/PPM/tests assert top-bar/status geometry and
  one active modeline. Splitting/restoring/scroll/viewport/pointer geometry
  assume `content_top` starts directly at the global bar/area tab bar.

## Requirements

- Render a per-pane modeline header row at the top of every pane that holds a
  buffer (single-pane and split/multi-pane layouts; service editable/Dir/Code/
  output/processes/markdown/builtin panes and core/legacy fallback):
  - Each pane modeline belongs to the buffer/view in **that pane** (not just
    the focused/active pane or global window state): mode/language icon and
    name/status, modified/save indicator (preserve existing save-icon semantics
    and focus/active distinction), bounded filename/title/mode summary matching
    Bred `.edMl` spirit and existing modeline metadata. Split panes with
    different buffers show different modelines simultaneously; switching
    focus/scroll/typing/saving updates that pane's modeline without changing
    other panes.
  - The row is inside each pane's chrome at the pane top above that pane's
    content rows, so each pane's content viewport starts below its own
    modeline row (content rows/scroll/pane y/height/divider/split ratios/focus
    border/header clicks/windowed row payload/cursor geometry account for it;
    no overlap/clipping in narrow/tiny panes; bounded/truncated/UTF-8 safe).
  - Keep the window/area-level top bar/status/echo/prompt/yell/execute/modal
    surfaces and area tab bar semantics intact where appropriate: do not
    duplicate the active buffer modeline in the global top bar as the only
    modeline; global status/transient messages stay bounded/clean (coordinate
    104 hint removal, 121 hidden bar/blank startup, 122 tab typography). Define
    and document the layering: area tab bar (window) -> per-pane modeline row
    -> pane content; blank startup/no tab bar geometry still hides tab bar per
    121 while pane modelines follow their panes.
- Pointer/keyboard/focus: clicking a pane modeline/save icon/mode area targets
  that pane (or documented save/click action if existing modeline icon actions
  are introduced; preserve no-op safe behavior where non-actionable); hover/
  cursor/hit-testing and drag/scroll boundaries exclude/include modeline rows
  correctly; scrolling a pane scrolls only its content below its modeline;
  wheel/drag/click/selection/focus/assist/help/log behavior remains correct.
  Logs (`host_modeline`, pane geometry/render/scroll/pointer logs) emit
  per-pane views/pane ids/mode/save/modified/geometry (bounded, redacted, no
  secrets/paths beyond existing policy); dark/light/theme/scale/zoom/legacy/
  windowed PPMs and partial/dirty-redraw visual hashes include every pane's
  modeline row.
- Preserve existing Dir header, tab icon, save-icon, modified/disk indicators,
  find/goto/search/overlay/y-n/code prompt geometry and visible display rules;
  update README/TEST-COVERAGE/test docs and affected PPM/geometry/log tests
  intentionally. Add focused per-pane-modeline regression: single pane,
  horizontal+vertical splits with distinct editable/Dir/Code/processes buffers,
  focus switching, editing/modified/save/undo/disk-change indicators on the
  owned pane, scroll/click/selection/hit-testing at modeline boundaries,
  narrow/tiny pane truncation, dark/light/scale/windowed PPM/visual hash parity,
  partial-redraw damage regions, hidden tab bar/blank startup geometry and
  token/secret non-leak.

## Acceptance

- Every pane (single or split) renders its own buffer's modeline at the top of
  that pane; split panes with different buffers show distinct modelines and
  content rows start below each pane's own modeline. Current global top/status
  no longer serves as the only modeline; transient status/echo/prompt/overlay
  and area tab bar behavior remain correct (including 121 hidden bar and 122
  tab styling).
- Focus/pointer/click/hover/scroll/selection/assist/pane geometry/logs/PPM and
  partial/dirty redraw all account for per-pane modeline rows; save/modified/
  disk indicators update only the owning pane; dark/light/scale/windowed/
  legacy evidence shows correct layout with no overlap/overflow/leaks.
- Focused per-pane-modeline test plus affected host scripts pass twice; full
  `make -C host-wayland check` passes; focused logic checks only if additive
  protocol fields change. Report branch, commit, exact tests/PPM/log evidence,
  layering/geometry contract, and residual limitations. Do not edit `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-127"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-127-per-pane-modelines "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or clearly sequenced commits); report branch,
  hash, tests/results, PPM/log evidence, and residual limitations.
