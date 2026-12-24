# 109 — Middle-click paste from PRIMARY selection in editable buffers (and publish selected text to PRIMARY)

Status: queued: ready — owner feedback 2026-12-24: middle-click paste from PRIMARY and publish selection as PRIMARY; 101/106/111/116/120/121/125/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 109 worker
Priority: p1
Area: host pointer input / clipboard+PRIMARY selection / editable insert
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `host-wayland/{host_input.c,host_platform.c,host_clipboard.c,host_internal.h,host_prompts.c if prompt paste,host_commands.c if script hooks,wayland-host.c,README.md,tests/*.sh,test-keys.sh or new pointer/primary test}`;
no logic-go/service/protocol production changes unless an additive
`yank-text`/insert op is needed (existing clipboard/yank-text/paste paths should
suffice); no launcher/opt/bench changes. No `LEDGER.md`/`STATUS.md`/
`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active **064** top/processes/options host_input/commands/render/tests sections and active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures; shared host files require named function/hunk split or serialize; 109 owns pointer button/PRIMARY clipboard path in `host_input.c`/`host_platform.c`/`host_clipboard.c`/`host_prompts.c`/`wayland-host.c` — named function/hunk split with 064/070 or serialize. **Split required (named sections):** **103/105** VC commands/input hunks; **104** host_prompts/internal hint/paste hunks; **107** host_input isearch key dispatch vs 109 BTN_MIDDLE/PRIMARY; **108** host_internal/commands About hook; **110** Assist link/input routing; **117** host_internal/wayland palette sections; **118** persistent special-view input/commands; **119** host_input/wayland-host touchpad axis/scroll (109 owns BTN_MIDDLE/PRIMARY; 119 owns axis/scroll queue/pump); **122** tab keys/input; **124** host_internal/wayland-host/platform/prompts theme sections; **098** logic-only service production disjoint (docs only). Merged **101/106/111/116/120/121/125/127** preserve Man palette/current-dir/modeline/tab/display behavior. **Doc-only coordination:** README/clipboard/pointer test numbering and PPM/primary test fixtures; lead integrates docs. **Parallel-safe with:** **098** (logic-only service), **113** (runner files disjoint; docs/timing coordination with 064/070 bench docs), **117** (host_render/internal pane chrome if 109 avoids wayland palette hunk), **119** with named host_input split; otherwise named splits/avoid. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve Wayland fd/event-loop nonblocking rules, declared `--primary-text`/`--clipboard-text` test flags, 058/token/path redaction, prompt/overlay precedence, read-only role checks, and canonical contracts. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Teach the native Wayland host the Linux/Trich middle-click behavior: pressing
the middle mouse button (Wayland `BTN_MIDDLE`) over an editable buffer focuses
that pane/view, places point at the click if appropriate, and pastes the
PRIMARY selection at point (bounded, single undoable edit, normal point/seq/
publish behavior). Also publish the current selected text as PRIMARY while the
window is focused (like Electron `js/primary.mjs`), so selecting text in Trich
and middle-clicking in Trich or another app works.

## Current state (verified on main `38b6342ef`)

- Electron Bred: `js/wode-view.mjs` `mouseup` for `event.button == 1` says
  "middle click, let cm paste, then run any handlers" and returns `false`; the
  CodeMirror/Wode `paste` handler inserts `event.clipboardData` text at the
  editor point (`Wode.vinsert1`). `js/bred.mjs` `clickAux` runs `focus(we)` so
  the pane/view under the pointer becomes active. `js/primary.mjs` publishes
  the document selection to PRIMARY (delayed while focused). On Wayland
  Chromium/Electron uses the PRIMARY selection for middle-click paste.
- Native host `host_input.c` `pointer_button()` only reacts to `BTN_LEFT`
  (`host_pointer_press_event`/`host_pointer_release_event`); `BTN_MIDDLE` is
  only logged and otherwise ignored. `host_clipboard.c` has a bounded
  `host_clipboard_read_selection()` pipe reader and `host_clipboard_paste()`
  (used by `C-y`/clipboard actions) that reads `wl_data_device` selection when
  available or falls back to the internal clipboard/kill-ring mirror; it does
  not bind `zwp_primary_selection_device_manager_v1`, and `probe`/`Primary`
  publication currently only exists for the test `--primary-text` flag
  (`host_input.c` `wl_data_device_set_selection` on focus), not real buffer
  selection text. There is no middle-button pointer handler, no PRIMARY
  request/source lifecycle, and no tests for middle-click paste.
- Headless Weston in this container may not advertise `zwp_primary_selection_*`
  or a real `wl_seat`; tests need scripted/fake PRIMARY offers or host
  unit/test-hook paths plus headless Weston pointer/button coverage where
  available, and explicit no-compositor fallback behavior documented.

## Requirements

- Pointer input: handle Wayland `BTN_MIDDLE` press/release (and any script/
  probe pointer-middle hook needed for deterministic tests). On middle click:
  focus the pane/view under the pointer without leaking pointer state; if the
  target is an editable buffer, set point to the clicked position (same hit-
  test/scaled geometry as left click where appropriate) and paste PRIMARY
  text at point; if target is an editable prompt/overlay, paste at its cursor
  via the existing prompt-editor paste path (bounded/normalized); on non-
  editable/read-only surfaces and missing/empty PRIMARY, no-op safely without
  mutating point/state (focus-only matching Trich where sensible). Do not
  trigger left-click activation/open-row actions or context menus on middle
  click; preserve click/drag/hover/touch/scroll behavior.
- PRIMARY selection protocol: bind `zwp_primary_selection_device_manager_v1`
  (and add required generated wayland protocol glue/build changes if absent;
  keep build freshness/dependencies updated) to receive PRIMARY offers/text
  on middle click with bounded nonblocking pipe read like
  `host_clipboard_read_selection` (caps, MIME preference utf8/plain, timeout/
  cancellation, never block the render/event loop, no secrets in logs). Publish
  selected text as PRIMARY while focused when a real selection/mark exists
  (follow Electron primary.mjs semantics; do not clobber PRIMARY when nothing
  is selected; clear/stop on unfocus; preserve `--primary-text` test flag
  behavior or document its relation). Factor shared offer/read/source helpers
  with existing clipboard code rather than duplicating; handle compositor
  without primary-selection protocol with a graceful documented fallback
  (e.g. existing selection offer only if explicitly available, else no-op).
- Paste/apply: reuse existing `yank-text`/clipboard paste path so one paste
  is one bounded insert at point with normal undo/modified/seq/publish/redraw
  and read-only role denials; preserve prompt normalization/caps and token/
  path redaction (never log pasted text/secrets; log only source/bytes/status
  counts). Ensure selection/mark semantics after middle paste match normal
  paste/yank behavior and no output truncation/UTF-8 break.
- Tests: host unit/script/probe tests for `BTN_MIDDLE` targeting an editable
  buffer at known cell, paste from scripted PRIMARY text (including
  `text/plain;charset=utf-8`/UTF8_STRING/plain, empty/missing, oversized cap,
  non-UTF8 rejection/fallback), point placed at click then insert, single undo,
  read-only/non-editable no-mutation, prompt middle paste, pointer press/
  release ordering, focus switch without left-click actions, dark/light/scale
  PPM/log/token non-leak; primary source send/cancel/focus/unfocus tests; live
  headless Weston pointer coverage where seat/protocol available and documented
  skip/manual host verification if not; update README clipboard/primary and
  pointer sections and existing clipboard tests as affected.

## Acceptance

- Focused host pointer/clipboard tests twice; full
  `make -C host-wayland check` passes; Wayland protocol/build
  freshness checks (`trich-check` or Makefile deps) pass if generated
  protocol files change. Report branch, commit, exact tests/log/PPM evidence,
  protocol support/fallback behavior, caps, and residual limitations (real
  host seat/primary protocol verification if headless cannot cover).
- Explicitly demonstrate: select/copy text as PRIMARY (or scripted PRIMARY),
  middle-click in editable buffer -> text inserts at clicked point as one
  edit; middle-click on read-only/Dir/view does not mutate content; Trich
  selection publishes PRIMARY for another client/test.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-109"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-109-middle-paste "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
