# 121 — Closing the last open tab hides the tab bar; show it again only when a new tab opens

Status: queued: ready — owner feedback 2026-12-24: "when i close the last open
tab, it should hide the tab bar. the bar should show again only if a new tab
opens".
Priority: p1
Area: area tab lifecycle / last-tab close / tab-bar visibility+geometry /
host click+render / service 0-tab state / tests+docs
Verified against: main `9dc2d7da6` (2026-12-24; host precheck
`host_commands.c` `if (v->n_tabs <= 1)` refuses last-tab close with
`host_tab_action ... reason=last_tab`; service `logic-go/view_ops.go` `tab`
close refuses closing the last tab (`reason:"last_tab"` no-op) and `tab add`
on a 0-tab area returns `event_failed` "area has no tabs"; host
`host_render.c` `host_area_tab_bar_visible(v)` already returns `v &&
v->n_tabs > 0` and README documents hidden-at-0-tabs geometry; service/restore
already carry a blank 0-tab area layout path; existing `tests/106-add-tab.sh`,
logic `tab_close_test.go`/`add_tab_test.go` assert last-tab refusal)
Touches: `logic-go/{view_ops.go,views.go,restore.go if needed,
tab_close_test.go,add_tab_test.go,PROTOCOL.md,README.md,test.sh,*check.mjs}`;
`host-wayland/{host_commands.c,host_input.c,host_render.c if
geometry/hash adjustments,host_internal.h if helper,README.md,
tests/106-add-tab.sh,tests/073-m7-commands.sh if tab assertions,new focused
tab-bar test}`; no launcher/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none with active
**114** (samples content/docs/tests096/142; 121 host/logic tab files disjoint;
README/test numbering doc-only) or active **115** (symbol `A-g` command-table/
keymap sections in `host_commands.c`/`host_input.c`/tests141/136/099; 121 owns
tab close command/host_tab_action precheck/tab-bar hit/render and service
`tab` action sections — **split required** named function/hunk ownership in
`host_commands.c`/`host_input.c` (115 symbol keymap; 121 tab lifecycle) or
serialize; tests disjoint; README doc-only) or active **111** (logic-go
restore/service/socket/PROTOCOL/test.sh; 121 owns `tab` action/0-tab
layout/`views.go`/view_ops tab handlers — **split required** name handlers/
hunks in service.go/view_ops/restore/PROTOCOL/test.sh or serialize; docs/
test numbering doc-only). Queued **116/117/118/119/120/102/103-110/112/113**
touch shared logic-go service/restore/views/PROTOCOL/test.sh or host
commands/input/render/README/tests in different functions/sections — assign
named splits or serialize. **Doc-only coordination:** README/PROTOCOL/test.sh/
test numbering/tab PPM baselines and shared logic/host test hunks (e.g.
`tests/106-add-tab.sh`, `tests/073-m7-commands.sh`); lead integrates docs.
**Parallel-safe with:** active **111** only with named service tab/restore
split, active **114** (samples/tests096/142 disjoint production), active
**115** only with named host_commands/input split; queued **120** only with
named top-vs-tab command/input/README split; other cards whose production
files avoid tab action/layout/tab-bar paths. Preserve non-last tab close
(removes tab, keeps views live for reopen, deterministic neighbor focus),
split/pane/tab restore roundtrip for >=1 tabs, tab add/select/next/prev on
normal areas, canonical `.state`/`.frame`/`.trace` contracts, 075 path policy,
capability/role checks, redaction/non-leak, and existing one-tab-bar PPM
geometry for 1+ tabs (owner only changes 0-tab/last-tab state). Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Allow closing the last open tab in an area (via tab-bar close bracket,
`close tab` command/script/key, and the last-buffer close path when it removes
the final tab) instead of refusing with `last_tab`: after that close the area
has 0 tabs and the tab bar is completely hidden with no reserved row. The tab
bar must reappear only when a new tab is opened (or an existing/new tab is
shown/created), not as a side effect of unrelated redraw/focus/status updates.

## Current state (verified on main `9dc2d7da6`)

- `host-wayland/host_commands.c` tab close precheck
  (`if (v->n_tabs <= 1)` -> `host_tab_noop_log("close", 0, 0, "last_tab")`)
  and the service `logic-go/view_ops.go` tab `close` handler both refuse
  closing the only/last tab (respond `ok:true`, `changed:false`,
  `reason:"last_tab"`, no seq/events mutation). README documents this and
  says `host_area_tab_bar_visible` hides the bar at 0 tabs with pane rects
  shifting up when hidden; however normal area lifecycle never reaches 0 tabs
  because the last tab is refused.
- Service supports a blank 0-tab area layout path (`views.go` root/activeTab
  fallback, `restore.go` 0-tab wrapper, `ensureActiveTab` when opening first
  view) but `tab add` on an empty 0-tab area returns `event_failed` "area has
  no tabs" (`view_ops.go` ~723). Existing `tab_close_test.go`/
  `add_tab_test.go` and `tests/106-add-tab.sh` assert last-tab refusal.
- `host_render.c` `host_area_tab_bar_visible` returns `v->n_tabs > 0`;
  `draw_area_tab_bar`/`draw_service_panes`, pointer tab hit-testing, status/
  prompt bands, assistance geometry, dirty visual hashes/partial redraw and
  `host_commands.c` helpers assume 1+ tabs in many places, with some 0-tab
  geometry support already written for hidden bar/no reserved row.
- `close buffer` (`C-x k`/service close-buffer) removes every view for a
  buffer and if a pane would be empty takes next ring/stable view or fresh
  scratch; when a sole surviving tab remains it keeps that tab, so closing the
  last buffer/tab can still leave a visible tab bar with a scratch tab unless
  aligned with the new 0-tab last-tab rule.

## Requirements

- Remove the last-tab `last_tab` refusal in both host and service for the
  tab-close paths: `close tab` command/script/key, tab-bar active-tab close
  bracket click, `tab action:"close"` (by tab_id/tab_index/view) and any alias
  that closes an area tab. Closing the final remaining tab must succeed
  (`ok:true`, `changed:true`, seq bump/publication, closed tab id/index logged),
  remove the tab, leave that tab's view records live in ring/reopen policies as
  for non-last tab close, and place the service VM into the documented 0-tab
  blank layout (active_tab/index absent/-1, no stale tab IDs, no dangling pane
  views/ids, deterministic focus/history/ring behavior consistent with initial/
  restored 0-tab areas). No blank placeholder tab/row should remain.
- Align `close buffer` (`C-x k`/close-buffer) with this rule: if closing the
  last buffer/view removes the only/final tab of the area and leaves 0 tabs,
  the area must become 0-tab (tab bar hidden) rather than keeping a synthetic/
  scratch tab visible; if another tab exists it remains visible. Opening a new
  file/Dir/buffer/new tab from a 0-tab area must create/show the first tab
  normally so the tab bar reappears.
- Make `tab add` and `C-t` / `add tab` work on a 0-tab area (remove the
  `event_failed` "area has no tabs" refusal): define/documented deterministic
  behavior (e.g. create a fresh tab with a blank scratch editable view or
  focused/current view, fresh tab/pane IDs, active/focused, normal seq/publish;
  never crash/panic or reuse stale tab/pane IDs). After this new tab opens the
  tab bar becomes visible again; `tab select/next/prev` with 0 tabs remain safe
  structured no-ops/errors without seq mutation; restore of 0-tab state remains
  valid/round-trips and tab add restores visible bar.
- Host rendering/geometry: when `n_tabs == 0`, hide the tab bar completely
  with **no reserved row** — panes/content start at content row 0, tab-bar
  hit-testing consumes nothing / no stale tab clicks, status/prompt/overlay/
  assist/pane rects follow the hidden-bar geometry, partial/dirty visual hash
  and redraw paths account for bar disappearance and reappearance. When n_tabs
  becomes >=1 (new tab opened/selected/restored/open-file), show the tab bar
  again exactly as before (one top bar, active bracket/close/save icon, Dir
  icon); the bar must not reappear while 0 tabs persist (no redraw/focus/status
  side-effect). Ensure windowed/legacy and dark/light PPM geometry + zoom/scale
  stay aligned; logs (`host_area_tab_bar_visible`/geometry/tab action/status)
  accurately report 0 tabs/hidden bar.
- Update `PROTOCOL.md` (tab action close last-tab -> 0-tab success/fields,
  add on 0-tab behavior, 0-tab layout semantics), logic/host READMEs, and
  tests: replace last-tab refusal expectations in `tab_close_test.go`,
  `add_tab_test.go`, `tests/106-add-tab.sh` and any `tests/073-m7-commands.sh`
  assertions with 0-tab close/hidden-bar tests; add focused regression that
  closes tabs one-by-one including last, verifies 0 tabs + bar hidden/no
  reserved row via PPM/geometry/logs, verifies bar stays hidden across redraw/
  focus/status/scroll, then opens a new tab/C-t/open-file and verifies bar
  returns with correct layout/click geometry; cover close-buffer last-buffer/
  0-tab behavior and split-pane last-tab close.

## Acceptance

- Last open tab closes successfully (host+service, no `last_tab` refusal),
  area reaches 0 tabs with tab bar fully hidden and no reserved row; bar remains
  hidden until a new tab is opened, then reappears correctly; `tab add`/C-t/
  open-file/new tab from 0 tabs works; non-last tab close/split/restore/click/
  command paths remain intact.
- Updated logic tab tests and focused host tab-bar/106/073 scripts pass twice;
  full `make -C host-wayland check` and logic-go tests pass; report
  branch, commit, exact tests/log/PPM/geometry evidence, 0-tab layout/contract
  decisions, and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-121"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-121-last-tab-hide-bar "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or clearly sequenced commits); report branch,
  hash, tests/results, PPM/log evidence, and residual limitations.
