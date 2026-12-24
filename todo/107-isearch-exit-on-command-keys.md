# 107 — Incremental search exits on non-search keys/commands like Trich (e.g. `C-f` ends isearch and moves forward)

Status: queued: ready — owner feedback 2026-12-24: exiting isearch should
work like Trich; for example pressing `C-f` while isearch is active should end
isearch and run `forward` in the buffer.
Priority: p1
Area: editor incremental search / prompt key dispatch / keymap parity
Verified against: main `38b6342ef` (2026-12-24; `logic-go/core.go`
`handlePromptKey` currently routes `C-f`/arrows/Home/End/C-u/C-w to
prompt-cursor editing while `PromptKind=="search"`; `editor-keymap-check.mjs`
asserts search prompt cursor editing; Electron `js/bred.mjs initSearch`
intercepts only search-mapped keys and falls back to regular Em)
Touches: `logic-go/{core.go,editkeys.go,editops.go if needed,PROTOCOL.md,README.md,*_test.go,editor-keymap-check.mjs,test.sh}`;
`host-wayland/{host_input.c,host_render.c if status/settle needs
adjustment,README.md,tests/010-core-host.sh,test-keys.sh,affected tests}`;
`host-wayland/search-forward.scn`/contract fixtures only if
canonical search-forward expectations intentionally change (avoid changing the
existing scenario/canonical v0 output; add separate focused coverage). No
service/protocol schema changes unless an additive search effect is needed;
no launcher/opt/bench changes, no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none with active **111**
(069 is merged; 107 owns core.go/editkeys/editops search state and host
isearch key dispatch; 111 owns restore/service/socket; PROTOCOL/test.sh/README
test numbering doc-only) or merged **101** (`f160d4391`) unless host_render status/settle
needs edits — split required there (101 owns Man draw/palette; 107 owns
isearch status if any). **Split required (not hard)** with merged **099** (`14e3bfa26`)
(host_input.c top key/process handling; 107 owns isearch exit key dispatch)
and **111** docs/test.sh. Queued **098/103/105/106/108/109/110/115/116/117/
118/119** touch shared PROTOCOL/test.sh or host_input/render files in
different functions/sections; assign named function/hunk ownership or
serialize. **Doc-only coordination:** README/PROTOCOL/test.sh/editor keymap
docs/test numbering; lead integrates docs. **Parallel-safe with:** active
**111** (production disjoint; docs/test.sh doc-only), active **099/101** when
107 stays within core/editkeys and host isearch key dispatch named-split/does
not need host_render; queued **098** (logic core/editkeys vs service view/ring
handlers; PROTOCOL/test numbering doc-only), **114** (samples/tests096/142
disjoint production; docs only), **119** if host_input is named-split (107 owns
isearch/key dispatch; 119 owns axis/scroll). Preserve search match/point/
cancel semantics, canonical `.state`/`.frame`/`.trace` fixtures for existing
`search-forward`, prompt/overlay precedence, redaction, and no buffer mutation
from search itself. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
