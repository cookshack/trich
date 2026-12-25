# 107 — Incremental search exits on non-search keys/commands like Trich (e.g. `C-f` ends isearch and moves forward)

Status: queued: ready — owner feedback 2026-12-24: isearch exits on non-search keys/commands like Trich (`C-f` ends isearch and moves forward); 099/101/106/111/116/120/121/125/127/064/070 merged baselines; no active workers; no active 107 worker
Priority: p1
Area: editor incremental search / prompt key dispatch / keymap parity
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/{core.go,editkeys.go,editops.go if needed,PROTOCOL.md,README.md,*_test.go,editor-keymap-check.mjs,test.sh}`;
`host-wayland/{host_input.c,host_render.c if status/settle needs
adjustment,README.md,tests/010-core-host.sh,test-keys.sh,affected tests}`;
`host-wayland/search-forward.scn`/contract fixtures only if
canonical search-forward expectations intentionally change (avoid changing the
existing scenario/canonical v0 output; add separate focused coverage). No
service/protocol schema changes unless an additive search effect is needed;
no launcher/opt/bench changes, no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` option/processes/service/commands/prompts/special_views/internal/test163), **070** (`42a7704` host_render symbol overlays/service handler/symbol docs/fixtures), **099/101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named sections):** live **103/105** VC keys in `host_input.c` (107 owns isearch key dispatch; VC cards own VC keys); live **104** render/status hints; live **108** host_input/commands About hook; live **109** pointer/PRIMARY input in `host_input.c`; live **110** Assist input/render; live **117** render/status if needed (and merged 070 symbol-overlay functions in `host_render.c` if touched); live **118** persistent special input/commands; live **119** touchpad axis/scroll in `host_input.c` (107 owns key/isearch dispatch; 119 owns axis/scroll queue/pump); live **122** tab-bar render/commands/input; merged **124** palette/theme baseline; live **098** logic service views/ring production disjoint (core/editkeys vs service; PROTOCOL/test docs only).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test.sh/editor keymap docs/test numbering; lead integrates docs. **Parallel-safe with:** **098** (logic core/editkeys vs service views/ring; PROTOCOL/test docs only), **113** (runner files disjoint; docs/timing coordination), **108** host special_views/commands vs 107 host_input/core (disjoint production), **117** if no `host_render` hunk needed or named split, **103/105** with named host_input split, **119** with named host_input split; otherwise named splits/avoid. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve search match/point/cancel semantics, existing `search-forward` canonical fixtures, prompt/overlay precedence, redaction, and no buffer mutation from search itself. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
