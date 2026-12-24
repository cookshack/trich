# 121 — Last-tab close / blank startup hide the tab bar while keeping live bufs/layout; bar returns when a new tab opens

Status: queued: ready follow-up — main already contains the earlier WIP 121 0-tab-blank implementation (`5dee899`..`3e8ce68`, `tests/149-tab-bar-zero.sh`, blank 0-tab hidden bar), but owner feedback 2026-12-24 clarifies: closing the last tab must keep that tab's bufs/panes/layout live as the tabless area (always at least one implicit live tab, only the tab bar removed), and "when trich starts blank the tab bar should be hidden". No active workers.
Priority: p1
Area: area tab lifecycle / last-tab close / tab-bar visibility+geometry / startup blank state / host click+render / service hidden-bar state / tests+docs
Verified against: main `4b0c00a` (2026-12-24; includes merged WIP 121 0-tab blank close, 116/120/122/124/106/108/113 etc; host `host_area_tab_bar_visible(v)` returns `v && v->n_tabs > 0`, `logic-go/view_ops.go` resets last-tab close to blank 0-tab, `newViewManager()` starts with `activeTab:-1`/no tabs + blank pane; tests/149-tab-bar-zero.sh covers old 0-tab hidden-bar geometry)
Touches: `logic-go/{view_ops.go,views.go,restore.go if needed,
tab_close_test.go,add_tab_test.go,PROTOCOL.md,README.md,test.sh,*check.mjs}`;
`host-wayland/{host_commands.c,host_input.c,host_render.c if
geometry/hash adjustments,host_internal.h if helper,README.md,
tests/106-add-tab.sh,tests/073-m7-commands.sh,tests/080-m8-feedback-close.sh,
tests/149-tab-bar-zero.sh,new focused startup/last-tab hidden-bar test}`;
optional `bin/README.md` docs only if window-state/restore fields change; no
launcher/bench production changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none isolated; **split required** named sections with live cards: **098** persistent view/ring model in `view_ops.go`/`views.go`/`restore.go`; **106** cwd fields in `views.go`/`service.go` (merged baseline preserve); **103/105** VC service/commands/input; **107** host_input key dispatch; **104/108/109/110/116/117/118/119/120/122/124** shared host_commands/input/render/internal/README/tests sections; **122** owns tab-bar colors/brackets/entry geometry while visible vs 121 hidden-bar state/bar visibility/click geometry — named function/hunk split or serialize 121/122. **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/tab PPM baselines and shared test hunks (`tests/106-add-tab.sh`, `tests/073-m7-commands.sh`, `tests/080-m8-feedback-close.sh`, `tests/149-tab-bar-zero.sh`); lead integrates docs. **Parallel-safe with:** **113** (runner files disjoint; 112 capture quiet/serialize); otherwise shared host/logic files need named splits. Preserve 003/034 area/window tabs, restore legacy migration, hidden-bar/no-reserved-row geometry, close-buffer safety from 004/023, and window-state/restore compatibility. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Two owner-confirmed tab-bar behaviors (owner feedback 2026-12-24):
1. **Last-tab close keeps the tab's bufs/layout live as the tabless area**:
   "when the last tab is closed, whatever is on that tab must become what is
   on the lack of tab (if that makes sense) so the tab bar goes away, but the
   bufs that are there stay (it's like we stay on that tab, we always have at
   least one, but the tab bar itself is just removed)."
2. **Blank startup hides the tab bar**: "when trich starts blank the tab bar
   should be hidden" — a fresh launch with no restored content/args starts
   without a visible tab bar row (no reserved row), while the blank area
   remains live/ready; the bar returns through normal new-tab/open behavior.

## Current state (verified on main `4b0c00a`)

- Main already contains the earlier WIP 121 implementation (`5dee899..3e8ce68`,
  including `tests/149-tab-bar-zero.sh` and README updates): host tab close
  precheck/service `tab close` last-tab now succeed and transition to the
  **blank 0-tab layout** (`resetBlankZeroTabArea` in `logic-go/views.go`:
  `tabs = nil`, `activeTab = -1`, fresh blank pane, focus empty; views stay in
  ring/reopen but no pane is shown), `host_area_tab_bar_visible(v)` is
  `v && v->n_tabs > 0`, and hidden-bar geometry/no reserved row exists for
  0 tabs. `tests/080`/`149`/legacy `106` assert that 0-tab blank transition.
- That old 0-tab blank transition is now **superseded for interactive last-tab
  close** by owner clarification: closing the last tab must not discard the
  visible layout/panes/bufs or leave a blank pane. The existing hidden-bar/
  no-reserved-row rendering/hit-testing/hash/geometry helpers remain useful,
  but must be driven by a "tab bar hidden while keeping the live tab/layout"
  state (e.g. one live implicit tab with `tab_bar_hidden:true`/`tabless:true`
  or equivalent documented service state) rather than by `n_tabs == 0`.
  Legacy canonical 0-tab restore/state compatibility must remain safe.
- `newViewManager()` starts with `activeTab:-1`, no tabs, a root blank pane;
  on opening the first file/view `ensureActiveTab` converts the blank 0-tab
  layout into the first tab and the bar becomes visible. Hidden-bar rendering
  already exists at 0 tabs for blank startup, but startup/open-first-view and
  hidden-bar state are not distinguished from the old 0-tab-blank close; the
  owner explicitly wants fresh blank startup to hide the tab bar (verify host
  actually launches/shows no blank tab bar row in legacy/windowed/restore
  cases and keep it hidden until content/new-tab behavior requires otherwise).
- `close buffer` (`C-x k`/close-buffer) in main resets last-buffer/last-tab to
  blank 0-tab hidden bar (`view_ops.go` ~1315, `resetBlankZeroTabArea`); must
  be aligned with keeping the final tab's surviving/fallback layout live
  under the clarified rule instead of blanking live panes when tab removed.
  `host_commands.c`/`host_input.c`/`host_render.c` helpers, tab hit-testing,
  status/prompt bands, assist geometry, dirty visual hashes and partial redraw
  currently key visibility off `n_tabs > 0`; update to the new hidden-bar
  state while retaining 0-tab restore compatibility.

## Requirements

- **Last-tab close (owner-clarified):** closing the last open tab via tab-bar
  active-tab close bracket click, `close tab` command/script/key,
  `tab action:"close"` (by tab_id/tab_index/view) or alias must succeed without
  `last_tab` refusal and must **not** close/drop the tab's buffers/views/panes
  or replace them with a blank/scratch/0-tab layout. Keep the current tab's
  layout, panes, views, focused pane, scroll positions, split ratios,
  unsaved/editable state, Code/Dir/top/Man/VC/etc. content, history/ring
  exactly live; conceptually the area stays "on that tab" and always has at
  least one live tab/layout underneath. Only the tab-bar chrome disappears:
  enter a documented hidden-bar/tabless state (e.g. keep one live implicit
  tab/layout with `tab_bar_hidden:true` or equivalent explicit flag distinct
  from legacy 0-tab restore compatibility). No blank placeholder tab/row and
  no pane blanking should remain. Logs (`host_tab_bar`/`host_tab_action`/
  geometry/service snapshot) accurately report hidden bar + retained
  buffers/panes/tab state.
- **State/visibility/geometry contract:** service/restore/PROTOCOL must
  represent hidden-bar-with-live-layout unambiguously (fields/state chosen and
  documented; distinct from legacy 0-tab restore). `host_area_tab_bar_visible`
  and all render/hit-test/status/prompt/overlay/assist/pane rect/partial hash
  helpers honor the hidden state: tab bar fully hidden with **no reserved
  row**, panes/content start at content row 0, no tab-bar hit targets/stale
  clicks/close brackets paint there. A redraw/focus/status/scroll/
  open-file-in-current-pane/close-buffer/refresh must not resurrect the bar as
  a side effect. Restore round-trips hidden-bar state with the same live
  panes/views; legacy 0-tab restore files remain handled safely (do not crash
  or resurrect an empty area with stale IDs); opening a new tab clears hidden
  state and shows the bar.
- **Blank startup:** a fresh blank startup with no restored content/file/Dir/
  open args must show no tab bar and reserve no row — same hidden-bar geometry,
  with the blank area/initial blank pane live and usable. Do not show a blank
  placeholder tab/tab bar on startup. Normal startup with restored tabs or an
  explicit opened file/Dir follows normal bar visibility. If blank startup is
  represented as the initial 0-tab blank layout, preserve that; if an initial
  scratch/implicit tab is created for editing, hide its bar via the new
  hidden-bar state and keep its blank buffer/editor live. Opening a new
  tab/new file/new Dir/new explicit tab from blank startup shows the bar under
  normal tab/open semantics; document behavior and add PPM/geometry/log tests
  for fresh blank startup in legacy and windowed light/zoomed modes.
  `C-t`/`add tab`/`tab add` from hidden/blank state must create/show the first
  or new tab normally with fresh IDs (no stale IDs); tab select/next/prev in
  hidden/0-tab state remains deterministic safe structured no-op/error as
  documented.
- **`close buffer` alignment:** closing the last buffer/view in the final tab
  must not blank live panes or reintroduce a visible tab bar; the surviving/
  next/fallback view (existing next ring/stable view or fresh scratch behavior
  preserving safe close-buffer semantics) remains on screen in the hidden-bar
  area; if another tab exists normal visible behavior remains; closing a
  buffer spanning tabs follows normal rules.
- Update `PROTOCOL.md` (last-tab close hidden-bar retained layout contract,
  fields/state, new-tab return, blank startup, legacy 0-tab restore
  compatibility), logic/host READMEs (replace old 0-tab-blank description of
  interactive last-tab close with kept-layout hidden-bar semantics while
  documenting legacy 0-tab compatibility), and tests: replace last-tab refusal/
  blank-reset expectations in `tab_close_test.go`, `add_tab_test.go`,
  `tests/106-add-tab.sh`, `tests/073-m7-commands.sh`,
  `tests/080-m8-feedback-close.sh`, `tests/149-tab-bar-zero.sh` (and any others)
  with hidden-bar-with-content + blank-startup tests; add focused regression
  that opens nontrivial content on last tab (multiple panes/buffers/unsaved/
  scroll), closes it via click/command/key, proves exact bufs/panes/content/
  focus remain live, tab bar gone with no reserved row, stays hidden across
  redraw/focus/status/scroll/open-file/close-buffer, then opens new tab/C-t and
  proves bar returns with existing tab+fresh new tab/correct geometry; cover
  close-buffer final-tab, split-pane last-tab, hidden-state restore round-trip,
  legacy 0-tab restore, fresh blank startup legacy+windowed PPM/geometry/logs,
  idempotent repeat close, and tab select/next/prev safe behavior.

## Acceptance

- Closing the last open tab succeeds without destroying content: existing
  panes/bufs/views/focus/scroll/splits remain exactly live on screen, tab bar
  disappears with no reserved row, hidden-bar state persists across redraw/
  focus/status/scroll/open-file-in-pane/close-buffer until a new tab is
  explicitly opened; opening new tab restores visible bar preserving existing
  tab/layout plus fresh new-tab IDs; normal multi-tab close keeps bar visible
  down to one visible tab and hides it again closing that final tab.
- Fresh blank startup shows no tab bar and no reserved row (legacy dark +
  windowed light/zoomed PPM/log/geometry evidence), blank area stays live, and
  normal open-file/new-tab restores visible bar per documented behavior.
- `close buffer` final-tab keeps surviving/fallback content live; logic/host
  restore round-trips state and legacy 0-tab states stay safe.
- Updated logic tab tests and focused host tab-bar/106/073/080/149 scripts pass
  twice; full `make -C host-wayland check` and logic-go tests pass; report
  branch, commit, exact tests/log/PPM/geometry evidence, state/contract fields,
  and residual limitations.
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
