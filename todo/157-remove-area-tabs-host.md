# 157 — Remove window/area tabs entirely (host slice: no tab bar, tab commands/keys or tab geometry)

Status: done 2026-12-25 — merged `88acaa4` (rebased 19 commits onto b565d22): host area tab bar/rendering/geometry/hit/cursor/scrollbar exclusions and tab icon/indicator/hash/log/status chrome removed; tab commands/keys (`add/close/next/previous/switch tab`, C-t, C-x C-p, A-1..9) removed/unbound safe no-ops; no op=tab requests; service-client retains tolerant legacy layout normalization; buffer activation uses focus op; splits/ring/bury/close/resize/history preserved; obsolete tests 106/149/152/159 deleted, focused `193-no-tab-host.sh` added, affected tests 030/061/070/072/075/076/077/078/080/082/101/104/112/121/147/148/151/156/158/161/184/192 etc adapted and docs updated. Worker gates: build PASS, host-unit 1198/0, focused 25/25 PASS, full `make -C host-wayland check HOST_TEST_JOBS=2` PASS 137 selected 0 failures 148.3s; lead post-rebase host-unit 1198/0 + 12-test focused batch PASS (193/161/184/080/104/194/198/192/195/197/061/076), canonical rebuilt fresh; ops tiers manifest updated (132 feature/137 full/128 fast totals 209/159). Residual: legacy tab-row parse compatibility retained; HostPalette tab_* fields retained for shared palette header compatibility; queue clear after card.
Priority: p1
Area: host tab bar renderer/geometry/hit/commands/keymap/status / tests+docs
Verified against: main `259556a` (2026-12-25; planner sync #88; 167 done `f797391`; in flight 157 WIP `b16f195`; no ready queued cards; includes merged 155/161/162/163/164/165/166/168/156/113/107/129/154/160 bases)
Touches: `host-wayland/{host_render.c,host_input.c,host_commands.c,host_internal.h,host_prompts.c if hints,host_special_views.c,host_assist.c,README.md,TEST-COVERAGE.md,tests/050-m5.sh,tests/060-m6-dir.sh,tests/073-m7-commands.sh,tests/074-m7-panes.sh,tests/080-m8-feedback-close.sh,tests/081-m8-command-filter.sh,tests/106-add-tab.sh,tests/121-last-tab-hidden-bar.sh, tests/159-tabless-live-startup.sh,tests/161-per-pane-modelines.sh,test-headless.sh,test-keys.sh,new focused no-tab host test,affected PPM/log tests,host_unit_tests.c}`; no logic-go prod changes (companion 156 owns layout protocol/client fields; host service-client layout parse may need additive compatibility in host-wayland/service-client.* but tension with host files; coordinate named split); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** **156** merged `419d7ff` single implicit area no-tab contract landed — integrate against merged 156 and preserve canonical contract. **Hard file conflicts:** none live; merged **167** (`f797391`) column-indicator overlay/hash/log, **162** (`ee3fc7f`) global key routing, **164** (`72b15eb`) palette/active-line/cursor, **165** (`8c17e40`) modeline fill, **155** (`b857e45`) output editable, **161** (`193dc31`) modeline basename, **168** (`48aebf9`) close-x, **107** (`0221e7e`) isearch, **113/156** are preserve-only baselines — coordinate named host_render/host_input/commands hunks (157 owns tab-bar row/geometry/tab hit/tab commands/keys/status removal + tab hint strings in `host_prompts.c` + no-tab test/geometry/pane-id adaptations) or serialize; no other live cards. **Split required:** none live (all remaining ready/active host cards merged baselines). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live (only active card); merged **155/161/162/163/164/165/166/167/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts (merged 156 single-area), 075 path-attempt policy, roles/capabilities/redaction, split panes/frame divider drag/resize/pane next/split/close/max, MRU ring/Buffers/Switch-to-Buffer/C-x b/C-x C-b/bury, output/status/command registry correctness, 124 palette baseline, 127/129 modeline geometry, 106 cwd, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "just remove tabs entirely; they're the thing
i'm forever planning to use one day, but i always just use the buf ring".
Host currently renders and manipulates an Electron-style area tab bar
across every surface: tab row rendering/tab icons/tab titles/tab close x/
modified save slot, tab-bar click/A-1..9/C-t/C-x C-p/close-tab commands,
reserved content row/shortened pane rects, tab-aware pointer cursor/modeline/
status/hit geometry, and many tests/PPMs. Remove tabs from host entirely:
no tab bar row ever (content uses full pane height like hidden-tab state
always), no tab UI/hit/commands/default keys, no tab-related status/log
chrome; keep multiple panes within the area/frame tree (splits, focus,
resize, max/close) and buffer ring/switching (`C-x b`, `buffers`, `C-x
C-b` bury) as the navigation model; opening/closing/compile/runline/etc
views never create/switch/close tabs. Companion logic 156 makes service
single-area no-tab; this host slice removes all user-facing/rendering/
keybinding/command surface and updates tests/docs/PPMs.

## Current state

- Host tab-bar code: README 1018-1057/4956-5035 documents client parsing
  `layout.tabs`/`active_tab` into `ServiceView` tabs/panes; area tab bar
  drawn at top of content area when `layout.tabs` non-empty and
  `!tab_bar_hidden` (`host_area_tab_bar_visible` helpers, `draw_area_tab_bar`
  in `host_render.c`), `tab_bg_focused`, tab icon/title/close x/modified
  save slot geometry, `host_area_tab_at`, `host_log_tab_bar`, tab bar
  pointer hit before pane content (`host_input.c` click/motion/hover/cursor
  branches `host_area_tab_at`/`host_cursor_desired_kind` tab-bar row),
  pane movement/placement/shortened content rows when bar visible
  (`tab bar row`), modeline/current pane geometry tests, `tab_icon` log
  indicator in host_modified_indicator, `host_status`/tab actions.
- Host commands/keys: command registry (`host_commands.c`) `add tab` key
  `C-t` (clones active tab/layout via `tab add`), `close tab` no default key
  (`tab close`), `next tab` unbound command (`tab next`), `previous tab` key
  `C-x C-p`, `switch to tab`/`switch to tab 1..9` (keys `A-1..A-9`?) and
  `close tab` / tab close via `host_service_tab_action`/`host_service_shortcut
  C-t`; README 1870/4970 etc; host `C-x b` switch-to-buffer already removed
  next-tab binding; tests `106-add-tab.sh`, `121-last-tab-hidden-bar.sh`,
  `159-tabless-live-startup.sh`, `050/060/073/074/080/081/161/test-headless/
  test-keys` assert C-t/tab bar/clone/A-1..9/close-tab/hidden-bar/0-tab/PPMs.
  `host_area_tab_bar_visible`, `host_log_tab_bar`, tab-related fields/status
  in `host_service_client` (`v->n_tabs`, `v->tabs`, `v->active_tab_index`,
  `v->tab_bar_hidden`) parsed from service snapshot; if logic 156 keeps
  canonical `layout.tabs` one implicit tab or removes fields, host must
  tolerate/ignore/stop using for UI and geometry; service-client parse
  compatibility with legacy/156 snapshots needed.
- Host navigation/panes: buffer ring (`Buffers`, `C-x b` Switch to Buffer,
  `C-x A-b`, `C-x C-b` bury, `buffers` script, `refresh/add-tab-test`
  references), pane operations `C-o` split/next, `C-x 0/1/2` pane close/max/
  split, split divider drag/resize, pane focus border/current-pane border
  (117), pane history, `close buffer` `C-x k`, `close tab` separation.
  Keep all non-tab navigation/splits; remove only window/area tabs. Note
  Code transcript "lanes"/tabs (`ext/code`/Code sessions) are content-level
  lane switching not window tabs; owner means window/area tabs (confirm
  scope in docs; don't rename unrelated Code lane tabs unless lead asks).
  `tab_bar_hidden` hidden-bar semantics (121/159) become always-true/removed:
  panes always y=0 full content rows with no reserved tab row; blank startup
  0-tab legacy restore? logic 156 migrates; host must render root panes
  without any tab row.
- Existing tests/docs: exhaustive tab lifecycle tests and PPM geometry
  (README 4956-5035, tests 106/121/159/073/074/080/081/161/test-headless);
  after removal update/remove expectations intentionally, preserving tests
  for pane split/close/max/resize/history/ring/bury/close-buffer/modeline/
  hidden/no-tab geometry/new-file/compile/runline no-tab placement.

## Requirements

1. **Remove tab bar UI/geometry/pointer/status entirely.** Delete/disable
   all area tab-bar rendering and layout reservation:
   - `draw_area_tab_bar`/tab icon/title/close-x/modified save slot/tab
     background drawing removed from render; content_top/pane rects always
     treat tab bar absent (panes start at y=0/full rows; adjust content_y0/
     content_rows/pane geometry/scroll/viewport/service content-row math
     consistently with logic 156/130/127/129 pending modeline row changes:
     modeline row still remains per-pane; no extra tab row ever).
   - Tab-bar hit-testing/pointer clicks/hover/cursor-kind (`host_cursor_desired_kind`
     tab bar branch → remove; tab cursor pointer over bar gone), tab-bar
     drag/scrollbar/topbar click exclusions updated; pointer/row/y geometry
     service viewport/scroll requests no longer subtract tab row in host or
     expects tab bar; `host_area_tab_bar_visible`/geometry helpers removed or
     always 0; `host_log_tab_bar` tab logs removed/kept only non-tab
     diagnostics (document log changes/tests).
   - `host_modified_indicator`/modelines: remove `tab_icon`/tab-bar save slot
     indicator; per-pane modeline modified/disk/save state remains (129/
     133); `host_visual_hash`/partial redraw/cache invalidations no tab bar/
     tab fields; PPMs no tab bar row/colors; window/shadow/status top row
     remains.
   - Service/client layout compatibility: tolerate service snapshots from
     logic 156 (single root/no tabs) and legacy fixtures with `layout.tabs`/
     hidden flag without rendering tabs or creating tab geometry/hits; host
     `ServiceView` parser can ignore/remove tab fields/deprecate safely by
     named split with 156/098; if host still needs single implicit tab
     metadata for panes, treat it invisibly; no host service requests for
     tab add/select/next/prev/close.
2. **Remove tab commands/default keys and tab-creating paths.** Remove
   `add tab`/`C-t`, `close tab`, `next tab`, `previous tab`/`C-x C-p`,
   `switch to tab`/`switch to tab 1..9`/`A-1..A-9` (and any other tab
   commands/aliases/profile paths) from registry/command table describe-key/
   A-x lists and key dispatch; ensure those keys become unbound/safe no-ops
   with no tab service request/no mutation (or document reserved unbound
   behavior matching host key-empty/shrug conventions; tests assert no
   `op=tab`/no tab creation); update `host_service_tab_action`/C-t shortcut
   paths/README/command tests. Ensure `C-x b` Switch to Buffer/`buffers`/
   bur y/ring remains the switching UX; `C-o` split/next and pane commands;
   `C-x k` close buffer; `close tab` command removed (not just unbound);
   profile bindings targeting removed tab commands fail/no-op cleanly/
   command absent; describe-key on C-t/A-1..9 reports unbound; `A-x` list no
   tab entries. Opening new files/Dirs/compile/runline/scib/Code/builtins/
   top/Markdown via host/script/commands never produce new tabs (host
   request fields should not rely on multi-tab; logic 156 handles placement;
   host key `C-t` no-op). Keep pane splits/sizes/dividers/focus/close/max/
   resize/history keys and buffer ring interactions fully working with
   no-tab service layout; update any key hint/legend removals (104).
3. **Tests/docs/non-negotiables.** Replace/update tab tests and add focused
   no-tab host test: assert no tab bar pixels/row in all layouts/palettes/
   scale2/narrow/windowed/legacy/core; content starts immediately with pane
   modeline row; no tab hit click/cursor/hover; no `C-t`/`A-1..9`/`C-x C-p`/
   `add tab`/`close tab`/`next tab`/`previous tab`/`switch to tab` command
   registry or dispatch; `C-x b`/`buffers`/bury/ring switching and pane
   split/close/max/resize/focus/history keep working; compile/runline/scib/
   open-file/open-dir/Dir/Code/builtin/top opens never add tabs/no `op=tab`
   requests; old restore with tab fields renders single-area no bar/no
   crash (with 156); hidden-tab/tabless startup behavior normalized no
   tab row; close buffer fallbacks/ring; modeline/current-pane geometry/
   output footer/pointer cursor/assist unaffected; PPM/log/token non-leak.
   Update/remove obsolete tests `106-add-tab.sh`, `121-last-tab-hidden-bar.sh`,
   `159-tabless-live-startup.sh`, tab sections in 050/060/073/074/080/081/
   161/test-headless/test-keys and docs/README/TEST-COVERAGE/PROTOCOL
   (coordinate 156 canonical decision; host docs state tabs removed in favor
   of buffer ring/panes; intentional UX decision owner 2026-12-25). Preserve
   C host + Go logic service split, canonical contracts (per 156 decision),
   075 path-attempt policy, roles/capabilities/redaction, 124 palette
   baseline, 127/129/130/132/133 pending geometry/contracts via named
   splits/serialize, 150/152/153/156/154/155 interactions, 106 cwd; no
   logic-go prod changes except service-client compatibility named split;
   no benchmark/option-schema/theme changes; no `LEDGER.md`/`STATUS.md`/
   `DECISIONS.md` edits.

## Acceptance

- Focused no-tab host test + updated non-tab pane/ring/close/compile/
  runline/modeline/pointer/PPM tests + `make -C host-wayland check`
  (supported `HOST_TEST_JOBS`) PASS twice focused and once full (document
  unrelated flake rerun); service/client compatibility with 156 tests PASS;
  docs coherent.
- Evidence: PPMs show no tab bar/tab pixels/reserved row in every
  palette/scale/windowed/legacy case; pointer/hit no tabbar; command
  registry/describe/A-x no tab commands, old tab keys unbound safe; C-x b/
  buffers/ring/bury/close-buffer + pane splits/focus/max/close/resize
  work; compile/runline/open-file/Dir/Code/builtins/top never create tabs/
  `op=tab`; restore legacy tab fixtures single-area/no dangling refs; no
  tab geometry regression in 129/127/152/153 contracts; no token/secret
  leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-157"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-157-no-tabs-host "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate with logic companion 156 and
  in-flight 129/130/132/133 + ready 150/152/153/154/155; because this is
  broad, confirm canonical/service-client strategy and ownership splits with
  lead before large edits; prefer serializing after active host 129/133
  merge if overlaps threaten merges. Commit WIP after each compiling
  milestone; report branch, hashes, tests, results, PPM/log evidence,
  residual risks.
