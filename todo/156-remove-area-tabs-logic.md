# 156 — Remove window/area tabs entirely (logic-go service slice: single frame/pane area + buffer ring)

Status: queued: ready (owner feedback 2026-12-25) — owner: "i think compile is also opening a tab; in fact, just remove tabs entirely; they're the thing i'm forever planning to use one day, but i always just use the buf ring". Logic-go currently models ordered `layout.tabs[]`/active tab/tab IDs/commands; collapse window/area to a single frame/pane tree (splits preserved) where all views/opens/replacements use the current pane or splits and the MRU buffer ring is the switcher. Companion host slice 157 removes tab bar/commands/keys.
Priority: p1
Area: logic-go layout/restore/operations single-area no-tabs model + protocol/tests
Verified against: main `1bffd95` (2026-12-25; planner sync #70; lead-ops 1d008a5 marks 149/134 merged pending fast-forward; 131/137/158/159 WIP; 160 branch base only; 150-157 queued)
Touches: `logic-go/{views.go,view_ops.go,service.go,restore.go,shell.go,dir.go,processes.go,markdown.go,code*.go? all view-open paths,tab_close_test.go/add_tab_test.go,buffer_ring_test.go,restore_test.go,view_ops tests,PROTOCOL.md,README.md,test.sh numbering/coverage docs}`; no host production changes in this slice (companion 157); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none alone (pair with host **157**; both required for owner-visible no-tabs). **Hard file conflicts:** merged **130** (Dir viewport/scroll `views.go`/`view_ops.go`), **132** (Markdown modified-on-disk `markdown.go`/`views.go`/`service.go`/PROTOCOL), **133** host popup only; **150** shellrun pane reuse overlaps output placement/tabs in `shell.go`/views; **154** editable output buffer may touch `shell.go`/view_ops/views; coordinate named function/hunk ownership or serialize (156 is broad structural change: likely lead should gate/serialize with active logic 130/132 and options/restore work, or assign named `viewManager`/tab model hunks). **Hard deps/blockers:** waiting on active 130/132 merges may be safest because 156 changes layout/tab model substantially; if parallel, explicit named ownership: 130 owns `pane_content_rows_test`/Dir scroll calculations only? 132 owns markdown disk state/source watch; 156 owns `areaTab`/layout tabs/restore area-tab schema + view-open placement; coordinate lead. Existing **121** (hidden-bar/tabless live tab), **106** (add-tab semantics), **050/060/073/074/080/148/159/174?** tests encode tabs; **156/157** form a cross-repo pair. **Split required (named sections):** in-flight **130/132** logic `views.go`/`view_ops.go`/`service.go`/PROTOCOL — 156 owns single-area layout/tab removal/restore/open placement, 130 owns Dir viewport/scroll math, 132 owns Markdown disk state/watch; named function/hunk split or serialize after their merges; **150** owns `shell.go` shell-run placement/reuse; 156 owns removal of area-tab creation path (single-area view install); 150 may land first for quick Run This Line/compile fix; coordinate or consider 150 partly subsumed by 156 (still preserve 150 reuse semantics); **154** editable output buffer owns output state/ops; 156 owns layout/tabs only — named splits; **141** close all buffers touches close-buffer layout fallback/tab pruning; coordinate named split; **098/135** logic service slices share service.go/PROTOCOL tests; named splits; host **157** companion; **113** runner files disjoint. **Doc-only coordination:** PROTOCOL/README/test.sh/TEST-COVERAGE/test numbering/check-docs merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), host companion **157** (contract consumer; plan together), host cards only with named docs/test-numbering splits; other logic slices only with named `views.go`/`view_ops.go`/`service.go`/PROTOCOL splits or serialize. **Canonical contract decision required:** preserve canonical `.state`/`.frame`/`.trace`/PROTOCOL compatibility as far as possible: keep one implicit single area tab/layout record internally if needed for canonical `.state`/`.frame` schemas/tests/restore roundtrip (never user-visible/tabbed), OR update canonical contract documents/fixtures with lead/owner approval; document explicit decision. Preserve C host + Go logic service split, 075 path-attempt policy, role/capability checks, redaction, split panes/frames (`pane split/close/max/resize/history`), buffer ring/MRU/focus/bury/switch, close-buffer, restore validation/salvage, output/shell bounds, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "i think compile is also opening a tab;
in fact, just remove tabs entirely; they're the thing i'm forever planning
to use one day, but i always just use the buf ring". Native Trich has a
full Electron-derived area-tab system (`layout.tabs[]`, `active_tab`,
`tab_id`, `tab action:add/select/next/prev/close`, `C-t`/`A-1..9`/
`C-x C-p`/`close tab`, hidden-bar/tabless state, per-tab split trees;
tests 106/121/159/etc). Owner wants tabs removed entirely: one window/area
with its frame/pane split tree (multiple panes still supported via `C-o`/
pane split/close/max/resize), each pane showing one buffer, all buffer
switching via MRU buffer ring (`C-x b`/`buffers`/`bury`/`C-x C-b`/ring
order), and opening new files/commands/compiled outputs/builtins/Code
sessions/Dirs never creates a new tab/tab bar—views open/replace current
pane or split panes as appropriate. Logic-go slice removes multi-tab
model/operations/restore behavior (keeping canonical compatibility per
below); host slice 157 removes tab-bar rendering/commands/keys.

## Current state

- Logic-go tab model is pervasive: `viewManager` owns `tabs []*areaTab`,
  `activeTab`, `tabBarHidden`, `nextTab` (`views.go:493-560`); `areaTab`
  `{ID,Root,ActivePane,Focus}`; layout wire `viewLayout` has
  `Tabs []viewLayoutTab`, `ActiveTab`, `ActiveTabIndex`, `TabBarHidden`
  (`views.go:302-322`); `areaTabEntries`, `appendViewAsTab`, `tabBarActive`,
  `ensureTabForView`, `tabsFor...`, etc. `view_ops.go` `handleTab` implements
  add/select/next/prev/close with tab ids/indices, hidden-bar no-ops,
  last-tab hidden state, response fields; `handleViewFocus`, `pane`,
  `history`, `view-scroll`, open-file/open-dir/builtin/shell-run/processes/
  code-session/markdown all resolve panes across active/other tabs and may
  call `appendViewAsTab`; shell-run (`shell.go:638`) unconditionally new tab;
  open-file `replace` vs append/new tab semantics (`view_ops.go:167-235`,
  PROTOCOL open-file/add-tab docs), Dir open (`dir.go:1448/1482`), builtins
  (`view_ops.go:1780-1825`), processes (`processes.go:2737`), Code
  (`views.go:1583/1614` createExternalView?), restore (`restore.go` area tab
  schema/migration from legacy per-pane tabs, hidden-bar state, 0-tab
  canonical blank areas, tab pruning/salvage, `restoreAreaTabs`, `Tabs`
  fields, tests); `service.go` dispatch/op lists/hello/layout; shell/PROTOCOL
  docs/tests huge. `tab_close_test.go`, `add_tab_test.go`,
  `builtin_views_test.go`, `restore_test.go`, `close_buffer_test.go`,
  `dynamic_buffers_test.go`, `pane_content_rows_test.go`, etc assert area
  tabs/hidden bar/0-tab/tab ids.
- Electron Bred oracle has tabs too (owner explicitly chooses to remove in
  Trich regardless: "just remove tabs entirely; always use buf ring"; Bred
  reference js/tab.mjs, `Buf` ring/Pane.setBuf still useful for ring/pane
  expectations). User interaction model: Bred tabs not used; `Buf` ring is
  MRU shared list; `C-x b` switch-to-buffer; `C-x C-b` bury; `C-x k` close
  buffer; `C-o` pane next/split; splits remain (frames vertical/side-by-side
  within area) per existing pane model.
- Existing canonical `.state`/`.frame`/`.trace`/PROTOCOL defines area tabs
  (`layout.tabs[]`, active_tab/index, 0-tab blank areas, tab_bar_hidden,
  per-tab root trees) and restore v1/v2 tests/fixtures. Removing tabs
  entirely risks violating canonical contracts unless internally keeping a
  single implicit area tab layout or defining documented new canonical
  schema/version. Owner request can be satisfied user-visibly by always
  single tab/no tab bar/no tab commands/no new tabs; internal single-tab
  compatibility keeps canonical `layout.tabs` with exactly one entry and
  active index 0, `tab_bar_hidden` maybe always true/no bar, or canonical
  adjustment if lead explicitly approves. Card must require explicit
  decision documented in PROTOCOL/README and lead-approved canonical fixture
  strategy (do not silently break `.state`/`.frame`/`.trace`).
- Companion host 157 owns host tab bar/hit/commands/keys/A-1..9/C-t/C-x C-p/
  `close tab`/tab metadata/status logs/tests/PPM; 156 owns logic layout/
  operations/restore/queue/open paths/PROTOCOL/tests.

## Requirements

1. **Single area/frame tree model (no user-visible tabs).** Redesign
   logic-go area layout to a single root frame/pane tree (existing splits
   orientation/ratio/panes/history/scroll/focus preserved) with no
   multi-tab list; buffer ring/MRU remains shared across panes; each pane
   holds one view; per-pane history/scroll independent. Every open/create/
   focus path that previously could add/select/switch tabs (shell-run/
   compile/runline, open-file, open-dir, Dir enter/open/split, builtins,
   Code session create/attach/subagent lanes, processes/top, Markdown
   render/edit, Docker future, restore) installs views by replacing the
   current/active pane (no new tab/tab bar/tab row/tab geometry) or into a
   requested split (`open_in:"split"`, `C-o` pane split semantics) with old
   view retained in ring/buffer list for switching; no new tab creation
   paths remain. C-t/add-tab/new-tab commands/tab op behavior removed or
   deterministic no-op/unsupported (`tab` op either removed from op list or
   structured `unsupported`/`deprecated` no_mutation with docs/tests—decide/
   coordinate host 157; no tab id/action semantics silently misbehave).
   Existing tab migration/restore: loading old saved state with multiple
   tabs migrates deterministically to single area: keep active tab's panes/
   layout/focus/scroll/history as the live area; preserve all other tabs'
   views/buffers in ring/MRU (so no buffer loss) detached/recoverable via
   `C-x b`/buffers; drop tab metadata/duplicate layout safely; 0-tab/legacy
   per-pane tab restores map to single root; invalid/extra tab metadata
   salvaged/skipped safely per restore rules; no dangling refs. Save/restore
   new states canonical (single root area) preserving `.state`/`.frame`/
   `.trace` contracts per lead decision (if canonical keeps `layout.tabs`,
   write exactly one implicit tab record with stable structure/tab_bar_hidden
   true/no bar or documented canonical fields; if new schema approved,
   update PROTOCOL/fixtures/version negotiation explicitly). Hidden-bar/
   tabless state becomes permanent no-bar/no reserved row: pane rects use
   full rows (`y=0`, no tab-bar row), `tab_bar_hidden` unnecessary or always
   true compatibility; layouts with visible bar migrate/hidden; host 157
   consumes no-bar always.
2. **Pane/split/ring/close-buffer semantics under no tabs.** Preserve
   `pane split/focus/close/max/resize/history`, `view-scroll`, `focus`,
   `open-file` split/current semantics (update PROTOCOL wording: current
   no-tab replace/activate behavior; explicit `replace:true` vs append
   semantics map to current pane/ring; no implicit new-tab on open if
   existing tests relied; all views opened into current pane or split as
   intended), `close-buffer` removes views/buffers from layout/ring and
   pane fallback picks next live ring view or fresh scratch with no
   tab-level pruning/last-tab hidden bar logic; `bury`/ring MRU/focus/switch
   to buffer behavior unchanged; `C-x k` last remaining buffer policy as
   existing unless no-tab simplifies (document/test); pane duplication of
   view IDs across splits independent scroll/history; restore/service
   snapshot layout JSON compatibility with host 157/service-client.
   `shell-run`/compile path replaces pane (overlaps card 150; if 150 lands
   first keep reuse/pane logic and remove remaining appendViewAsTab; if 156
   lands first incorporate equivalent no-new-tab behavior so owner-visible
   Run This Line/compile never opens tabs); Code sessions/builtin opens/
   Dir opens/top/Docker/others use single-area placement; top/processes
   detail/log/focus semantics unchanged.
3. **Protocol/tests/docs/non-negotiables.** Update `logic-go/PROTOCOL.md`
   (layout schema/no-tabs op list/restore migration/canonical decision/
   `tab` op behavior/remove add-tab semantics/0-tab/hidden-bar docs/open-file
   current placement wording) and README/test docs; rewrite/update affected
   Go tests (`tab_close_test.go`, `add_tab_test.go`, `buffer_ring_test.go`,
   `close_buffer_test.go`, `builtin_views_test.go`, `restore_test.go`,
   `dynamic_buffers_test.go`, `pane_content_rows_test.go`, shell/runline/
   view_ops/current_dir/markdown/code/processes tests, canonical scenario/
   frame tests as required by approved decision) covering single root layout,
   no new tab on any open/compile/runline/builtin/Code/Dir/builtin,
   replace/split placement, ring switching/bury/close/fallback, old multi-tab
   restore migration losing no buffers/views, 0-tab/legacy migration, split
   resize/focus/history, service/client snapshot layout, no dangling refs/
   no secret leak, capability/read-only rules unchanged. Run full logic-go
   tests/shell/check/canonical checks and document. Preserve C host + Go
   logic service split, canonical contracts (per approved decision), 075
   path-attempt policy, roles/capabilities, redaction, 106 cwd, 124 palette,
   127/129/130/132/133 pending layout/scroll contracts via named split/
   serialize, 150/154/141 overlap coordination; no benchmark/latency/
   option-schema/theme changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
   edits.

## Acceptance

- Logic-go focused/full `go test ./...`, shell/shell-check/runline/canonical
  checks PASS twice focused and full once (document unrelated flake rerun);
  all updated no-tab tests PASS; service protocol/client layout compatibility
  with host 157 validated.
- Evidence: opens for compile/scib/runline/open-file/open-dir/Dir/Code/
  builtins/processes/Markdown all use single area root (no new tab IDs/tab
  list growth/geometry); split panes/history/scroll/focus/max/close/resize
  preserved; ring/bury/switch/close-buffer fallback works; old multi-tab
  restore preserves all views in ring and active layout without dangling
  refs; canonical `.state`/`.frame`/`.trace` fixtures roundtrip per approved
  decision; no secret/token leak.
- Report branch, commit hash(es), exact commands/results, protocol decision/
  migration evidence, docs updates, residual limitations. Do not edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-156"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-156-no-tabs-logic "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate with host companion 157 and
  in-flight 129/130/132/133 + ready 141/150/154/155; because this is a broad
  structural change, confirm canonical schema strategy and ownership splits
  with lead before large edits; prefer waiting/serializing against active
  logic 130/132 if overlaps threaten merges. Commit WIP after each compiling
  milestone; report branch, hashes, tests, results, protocol evidence,
  residual risks.
