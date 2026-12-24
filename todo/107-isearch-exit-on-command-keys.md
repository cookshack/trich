# 107 — Incremental search exits on non-search keys/commands like Trich (e.g. `C-f` ends isearch and moves forward)

Status: queued: ready — owner feedback 2026-12-24: isearch exits on non-search keys/commands like Trich (`C-f` ends isearch and moves forward); 099/101/106/111/116/120/121/125/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 107 worker
Priority: p1
Area: editor incremental search / prompt key dispatch / keymap parity
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `logic-go/{core.go,editkeys.go,editops.go if needed,PROTOCOL.md,README.md,*_test.go,editor-keymap-check.mjs,test.sh}`;
`host-wayland/{host_input.c,host_render.c if status/settle needs
adjustment,README.md,tests/010-core-host.sh,test-keys.sh,affected tests}`;
`host-wayland/search-forward.scn`/contract fixtures only if
canonical search-forward expectations intentionally change (avoid changing the
existing scenario/canonical v0 output; add separate focused coverage). No
service/protocol schema changes unless an additive search effect is needed;
no launcher/opt/bench changes, no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active **064** owns top/processes/options host_input/commands/render/tests sections and active **070** WIP symbol-index/LSP/service.go symbol handler and symbol-overlay functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`)/`host_special_views.c` pointer parity/tests164/docs/fixtures — 107 owns core/editkeys/editops search state and host isearch key dispatch in `host_input.c`/optional render status: split named host_input/render/service.go hunks or serialize; PROTOCOL/test.sh/README docs only. **Split required (named sections):** **103/105** VC keys in `host_input.c` (107 owns isearch key dispatch; VC cards own VC keys); **104** render/status hints; **108** host_input/commands About hook; **109** pointer/PRIMARY input; **110** Assist input; **117** render status if needed; **118** persistent special input/commands; **119** touchpad axis/scroll in `host_input.c` (107 owns key/isearch dispatch; 119 owns axis/scroll queue/pump); **122** tab-bar render/commands; **124** host_input/render theme/options sections; **098** logic service views/ring production disjoint (PROTOCOL/test docs only). Merged **099/101/106/111/116/120/121/125/127** preserve existing keymap/search/palette/current-dir/modeline/tab/display behavior. **Doc-only coordination:** README/PROTOCOL/test.sh/editor keymap docs/test numbering; lead integrates docs. **Parallel-safe with:** **098** (logic core/editkeys vs service views/ring; PROTOCOL/test docs only), **113** (runner files disjoint; docs/timing coordination with 064/070 bench docs), **117** if no `host_render` hunk is needed, **108** host special_views/commands vs 107 host_input/core (disjoint production), **119** if host_input split; otherwise named splits/avoid. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve search match/point/cancel semantics, existing `search-forward` canonical fixtures, prompt/overlay precedence, redaction, and no buffer mutation from search itself. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make native incremental search behave like Electron Bred's `initSearch`:
search-local keys edit/repeat/cancel/accept the search; any other key or
command binding (notably `C-f` forward, `C-b`, `C-a`/`C-e`, `C-n`/`C-p`, arrow
movement, `C-x` prefixes, `M-x`/`A-x`, save/open/other editor/global commands)
ends isearch while keeping the current match position and then executes that
key/command normally. `C-f` must no longer move the `I-search:` prompt cursor.

## Current state (verified on main `38b6342ef`)

- Electron Bred `js/bred.mjs initSearch`: `mapSearch` handles printable chars
  (add char), `Enter` (search done), `Backspace` (remove char), `C-g`/`Escape`
  (search cancel), `C-s`/`C-r` (search forward/backward again), `C-w` (add
  word). Its `onkeydown` wrapper checks `mapSearch` first; if the key has no
  search-local mapping, it checks regular `Em.look` for a binding and, when
  present, calls `searchCancel(1)` (keeps current match position and
  `lastNeedle`) and then invokes the original regular key handler. Thus `C-f`
  exits search and runs `forward`, `C-x C-f` exits search and opens the file
  prompt, etc.; there is no prompt-cursor editing mode in the Trich search bar.
- Native `logic-go/core.go` `handlePromptKey` intercepts every key while
  `PromptActive`/`PromptKind=="search"`: `C-f`/Right move the search prompt
  cursor (`promptMoveCursor`), `C-b`/Left move back, `C-a`/Home and
  `C-e`/End move prompt line bounds, `C-u` clears prompt, `C-w` kills word,
  Insert/Delete edit prompt text; other unhandled keys fall to `unboundKey`
  and leave search active. `editor-keymap-check.mjs` currently tests prompt
  cursor editing (`C-f`, Left/Home, Delete, C-u, C-w) for search prompts.
- Existing `search-forward.scn` types `three` + Enter and expects active
  prompt state in canonical output; `host_input.c` status renders
  `I-search: <text>` from prompt kind/text.

## Requirements

- Match Trich's search-local key map (audit `js/bred.mjs initSearch` as oracle):
  printable chars update the query via searchUpdate; `Backspace` removes the
  last search character/stack (preserve existing repeat/backspace semantics and
  appropriate failed-state echo); `C-s`/`C-r` repeat forward/backward; `C-w`
  adds a word; `Enter` accepts and stays at match; `C-g`/`Escape` cancels and
  restores `SearchOrigin`; pointer/mouse cancellation behavior preserved.
- Any key/chord/command not consumed by the search map that resolves to a
  normal buffer/editor/global binding/prefix while search is active must:
  1. end the isearch prompt (`PromptActive=false`, `SearchActive=false`,
     `SearchHasMatch=false`, prompt kind back to minibuffer/empty text/echo
     consistent with existing accept/cancel diffs) **keeping the current match
     point/match position** (like Trich `searchCancel(1)`, not `C-g` origin
     restore);
  2. then execute the normal key/command in the same event/response (single
     coherent state/effect/diff/publish, no stuck pending prefix or prompt);
  3. e.g. `C-f` ends isearch and runs `forward` once from the current search
     match point; `C-b` runs `backward`; `C-n`/`C-p`/arrows/`C-a`/`C-e` run
     their editor movement commands; `C-x ...` prefixes, `M-x`/`A-x`, `C-x
     C-f` open prompt, `C-x C-s`, `C-x C-c`, etc. behave as the normal command
     after ending search. If a key has no normal binding either, preserve a
     safe no-op/consumed behavior (do not edit prompt text; document exact
     Trich parity).
  Ensure multi-key prefixes (e.g. `C-x` then `C-s`/`C-f`) exit search and
  route the pending sequence correctly; no key is silently swallowed by the
  prompt after search ends.
- Preserve existing search repeat/backward/wrap/cancel/accept semantics,
  canonical `search-forward` scenario/contracts, host `I-search:` status/
  redraw/PPM, prompts/overlay precedence, non-mutation of buffer text, and
  redaction. Update `editor-keymap-check.mjs` search cursor-editing assertions
  to the Trich exit behavior (keep any genuinely search-local editing behavior
  if matching Trich), add focused Go/host tests for exit-on-command keys,
  `C-f` specifically, `C-x` prefix, unbound key, and host status clearing.

## Acceptance

- `make -C logic-go test` + `go test ./...` and focused
  `editor-keymap-check.mjs` pass; host affected tests (`010-core-host.sh`,
  host script/rawkey search coverage) twice and
  `make -C host-wayland check` pass; existing
  `search-forward.scn`/canonical outputs remain valid.
- Report branch, commit, exact test/state/log/PPM evidence, updated key table,
  and any intentionally changed editor-keymap expectations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-107"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-107-isearch-exit "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
