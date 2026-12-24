# 034 — Tabs belong to the window/area (one top tab bar, hidden at 0 tabs)

Status: done 2026-12-23 — merged `28f51b8c8`: area/window tab model (one top area tab bar, hidden at 0 tabs, per-tab layouts, legacy v1 restore migration); post-merge validation: host `make -C host-wayland check` 73/73 PASS twice (45.3s/45.3s), `logic-go/test.sh` 54/54 PASS (21.1s), `go test ./...` PASS; branch `agent/trich-todo-034-tabs-area` (base `ff520e6ad`, rebased onto `f9751649f`)
Priority: p1
Area: layout / tabs / host UI / restore
Verified against: main `5df10771c` (2026-12-22)
Touches: `logic-go/{views.go,view_ops.go,restore.go,service.go,PROTOCOL.md,*_test.go,*check.mjs}`;
`host-wayland/{service-client.c,service-client.h,host_render.c,host_input.c,host_special_views.c,host_assist.c,host_commands.c,wayland-host.c,README.md,tests/*.sh,test-keys.sh}`.
Conflicts: layout/restore/tab wire changes serialize with every logic-go/host card;
host UI pointer/render changes serialize with all host cards; keep one context
service, one window model, one protocol and canonical `.state`/`.frame`/`.trace`
contracts unchanged. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner feedback / current state

Owner feedback (2026-12-22): "tabs are currently per pane but they should be
per window/area like trich" and "as a result there should be one tab bar, at the
top, hidden when 0 tabs".

Current trich is structurally per-pane:
- `logic-go/views.go`: `paneState` owns `Tabs []string`, `ActiveTab`,
  `ActiveTabIndex`, `ScrollX/Y`, `History`/`HistoryIndex`; the layout tree
  root is a single split tree of panes (`treeNode` leaves `paneState`).
- `buildLayout` emits `tabs`/`active_tab`/`active_tab_index` on each pane
  `layoutNodeView`; `tab`/`pane`/`focus`/`history`/`view-scroll` ops address
  pane tabs.
- `views.go` `splitPane` duplicates/mutates tabs per pane; host
  `host_render.c` draws a tab strip inside every pane (`has_tabs`, `p->tabs`,
  `host_tab_entry_cells`, `host_pane_tab_*`, `draw_service_panes`), and
  `service-client.c` parses per-pane tabs into `ServicePane.tabs`.
- Restore (`restore.go` `restoreLayoutNode`/`restoreNodeFromLayout`) stores
  tabs per pane; `host_special_views.c`/pane-special membership and host tests
  assume pane chrome/tabs.

Electron Bred oracle model: `Win -> Area -> Tab -> Frame -> Pane`
(`js/win.mjs`, `js/area.mjs`, `js/tab.mjs`, `js/frame.mjs`, `js/pane.mjs`,
`js/bred.mjs`). A window owns areas; each **area** owns its tab list and
**one tab bar at the top of the area**. A tab owns its split layout/frames/
panes and their views; switching tabs switches the layout. Splitting a pane
(`C-o` / `pane next or split` / `split`) duplicates the current buffer/view
into a new pane inside the active tab, leaving the source pane untouched.
Panes do not have their own tab strips. The tab bar is empty/hidden when there
are 0 tabs.

## Requirements

- Area/window tab model (`logic-go`):
  - Move tab ownership from `paneState` to an area/window-level model. Model
    at least one main area (one window/context) with ordered tabs and an
    active tab; each tab owns its own split tree of panes/views/focus/scroll/
    history (or an equivalent invariant where switching tabs swaps the complete
    layout and each pane belongs to exactly one tab). Panes no longer own tab
    lists/active-tab indices.
  - `tab` op `add/select/next/prev/close` operates on the area tab list;
    `add` duplicates the active tab/view/layout as Trich `Tab.add` does; select/
    next/prev switch the active tab and its layout/focus; close follows Trich
    last-tab-of-area rules (preserve documented last-tab no-op behavior unless
    the owner changes it; handle a 0-tab area safely in model/host with hidden
    bar).
  - `pane` ops (`split`, `focus`, `close`, `max`, `resize`) operate within the
    active (or explicitly targeted) tab layout. Splitting a pane must duplicate
    the current buffer/view into the new pane and leave the source pane's
    views/layout untouched (owner feedback; matches `js/Pane.mjs` `split` +
    `pane.add(frame, p.buf, ...)`). Other tabs' layouts are unaffected.
  - `focus`/`open-file`/`open-dir`/`history`/`view-scroll`/close-buffer/ring
    semantics continue to resolve views across tabs panes deterministically;
    MRU ring stays view-ID based; no dangling view IDs after tab/pane close.
  - Wire protocol (additive/versioned, update `PROTOCOL.md`): expose area-level
    tabs (`tabs` with id/title/kind/view metadata, `active_tab`,
    `active_tab_index`) and the active tab's layout tree, with panes carrying
    no per-pane tab strip fields (or a documented compatibility mode). Keep
    windowed v2 view payloads bounded and view-only events valid.
  - Restore compatibility: version 1 restore files that stored tabs per pane
    must still load (migrate deterministically to area tabs or preserve
    documented semantics); new restore round-trips area tabs/layouts; no
    tokens/secrets; canonical `.state`/`.frame`/`.trace` contracts unchanged.
  - Unit/check coverage: area tab add/select/next/prev/close; tab layouts
    independent; split duplicates current view in active tab; focus/history/
    scroll per tab; close/max/resize; restore old/new roundtrip; read-only role
    and stale `base_seq` no-mutation; existing 003/022/add-tab checks updated
    for the corrected model.
- Host UI (`host-wayland`):
  - Render **one tab bar per area/window at the top** of the content area
    (below the existing top minibuffer/status bar, spanning the full content
    width above pane layout). Do not render any tab strip inside panes.
  - Hide the tab bar completely when the area has 0 tabs (no reserved row, no
    blank band); with tabs, reserve its row(s) in content layout/geometry so
    pane rects/viewport rows/scroll/hit-testing/render/partial hashes/PPM match
    (`host_render.c`, `service-client.c`, `host_internal.h`, assist geometry,
    prompt band/content shift, pointer hit/cursor, tab click/close, drag/divider
    precedence). One tab bar stays above split panes, not per-pane.
  - Tab bar entries show mode/title/modified state as before; clicking selects/
    closes the area tab; `C-t` add tab, `C-x k` close tab (command), `A-1..A-9`
    and tab-cycle commands operate on area tabs; stale/empty-tab clicks safe
    no-ops. Preserve top-bar click-to-execute and window controls.
  - Update log/PPM/token-safety expectations and `host-wayland/README.md`
    (remove per-pane tab-strip documentation; document area tab bar,
    hidden-at-0 behavior, click/hit geometry and restore).
  - Focused host coverage: one tab bar across split panes; 0 tabs hides it;
    tab click/close/select/cycle; split duplicates current buffer in both
    panes; switching tabs swaps layouts; pane focus/scroll/resize/prompt/chrome
    geometry with/without tab bar; legacy + windowed payload parity; restore;
    token/non-leak and PPM checks.

## Acceptance

- `make -C host-wayland check` passes once (focused affected
  scripts run twice for new/flaky assertions; include `106-add-tab`,
  `099-globalkeys`, `107-pane-edges`, `121-pane-resize`, `077-m7-windowed`,
  `117-dir-windowed`, `116/120-assist` and new area-tab coverage).
- `logic-go/test.sh` passes; report exact commands/results.
- Report branch, commit hash, wire/restore compatibility notes, PPM/log
  evidence, and any residual limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-034"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-034-tabs-area "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
