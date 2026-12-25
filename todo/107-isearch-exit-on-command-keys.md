# 107 — Incremental search exits on non-search keys/commands like Trich (e.g. `C-f` ends isearch and moves forward)

Status: done 2026-12-25 — merged `0221e7e` (rebased follow-up `42eed7f` onto main; earlier 107 implementation commits `fc1f8a8`/`0326223`/`1b1f56f` already in main): search-local map/exit-keeping-match logic in logic-go core/editkeys/editops + tests; host follow-up fixes search-local printable precedence over profile bindings in `host_input.c` isearch dispatch only, updates README and `test-keys.sh` live rawkey precedence test. Worker gate: focused Go + editor-keymap-check PASS, full login `make -C logic-go test` 61/61 PASS 61.8s, host focused 010 twice PASS, test-keys twice PASS, full `make -C host-wayland check` PASS 131 selected / host-unit 984/0 / 148.8s. Lead merged ff-only and rebuilt canonical host/Go fresh; residual C-u layer difference documented (service unbound vs live host universal prefix).
Priority: p1
Area: editor incremental search / prompt key dispatch / keymap parity
Verified against: main `09062c5` (2026-12-25; planner sync #79; 107/113/155/156 in flight; 157 + owner-feedback 161-168 ready; includes merged 129/154/160 + bfa5698 queue reconcile bases)
Touches: `logic-go/{core.go,editkeys.go,editops.go if needed,PROTOCOL.md,README.md,*_test.go,editor-keymap-check.mjs,test.sh}`;
`host-wayland/{host_input.c,host_render.c if status/settle needs
adjustment,README.md,tests/010-core-host.sh,test-keys.sh,affected tests}`;
`host-wayland/search-forward.scn`/contract fixtures only if
canonical search-forward expectations intentionally change (avoid changing the
existing scenario/canonical v0 output; add separate focused coverage). No
service/protocol schema changes unless an additive search effect is needed;
no launcher/opt/bench changes, no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live; **155** (active host output editable) shares `host-wayland/{host_input.c,host_render.c,host_commands.c}` and `{README.md,tests}` — split: 107 owns isearch prompt key dispatch/editor key map (`logic-go/{core.go,editkeys.go,editops.go}`, `host_input.c` isearch dispatch); 155 owns output-view editable render/input/pointer/clipboard; coordinate named function/test-hunk ownership or serialize. **157** (ready no-tabs host) shares `host-wayland/{host_input.c,host_render.c,host_commands.c}` — split: 107 owns isearch dispatch; 157 owns tab-bar/tab commands/keys/geometry removal; named split or serialize. **Split required:** **155/157** host input/render/commands as above; **156** logic production disjoint (107 `core.go/editkeys.go` vs 156 `views.go/view_ops.go/service.go/restore.go/shell.go`); **113** runner files production-disjoint (docs/timing coordination only); merged **154** output editable baseline preserve-only. **Doc-only coordination:** README/PROTOCOL/test.sh/editor keymap docs/test numbering; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), **156** (logic production disjoint), **155/157** only with named host_input/host_render/host_commands/test splits. Preserve search match/point/cancel semantics, existing `search-forward` canonical fixtures, prompt/overlay precedence, redaction, and no buffer mutation from search itself. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
