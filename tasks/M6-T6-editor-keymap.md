# M6-T6 — Editor service keymap: search repeat/backward, prompt cursor, word motion

Status: done
Owner: agent

## Goal

Close native editor keymap gaps against documented Electron Bred behavior
(D19 strict oracle for text editing only; canonical fixtures/contracts must stay
byte-identical): search repeat/backward, prompt cursor editing, word motion.

## File ownership

Edit only `logic-go/core.go` (and slice/C only if reference needed? do not change
canonical outputs), new `logic-go/editor-keymap-check.mjs`, this card. Do not
edit host/m4/m5/test.sh/PROTOCOL/ledger/status/readme; lead integrates.

## Requirements

- Search: `C-s` while search active repeats forward; `C-r` searches backward
  from current origin/wrap per Electron behavior; `C-g`/Escape cancels; Enter
  accepts; preserve existing `search-forward` scenario byte parity.
- Prompt (open-file/search): Left/Right/Home/End/Delete/`C-u`/`C-w` edit prompt
  text with cursor; cursor reflected in state/frame/point semantics consistently;
  printable insert/backspace existing behavior preserved.
- Word motion: `A-f`/`A-b` (M-Alt-f/b) forward/back word movement matching
  documented Electron behavior including boundaries/punctuation; no change to
  canonical scenario outputs.
- Update only additive Go service behavior; if a binding conflicts with
  existing canonical tests/replay, stop and report (do not change v0 fixtures).

## Acceptance

New `logic-go/editor-keymap-check.mjs` (stdio scenario/service/service binary
arg) covering search repeat/backward/wrap/cancel/accept, prompt cursor keys +
C-u/C-w, A-f/A-b boundaries, save/edit effects, canonical state/frame unchanged
on existing fixtures. Run new check PASS, `make -C logic-go test`
all existing stages PASS, and oracle if prepared (`node oracle/run.mjs
--repeat 2` in canonical checkout). Report commit, commands/results, limitations.

## Evidence

- Branch: `agent/trich-m6t6`.
- `logic-go/core.go`:
  - Search: `C-s` starts forward incremental search and repeats forward while
    active; `C-r` starts backward search or repeats backward from the current
    match, wrapping at the opposite end; `C-g`/Escape restores the origin;
    Enter accepts at the match point; tracks match range/direction/echo
    (`Search failed` cleared on a later match). Existing `search-forward`
    canonical trace/state/frame stays byte-identical.
  - Prompt: internal prompt cursor (`PromptCursor`, not added to the v0
    state/frame schema) with Left/ArrowLeft/C-b, Right/ArrowRight/C-f,
    Home/C-a, End/C-e, Delete/C-d, Backspace, `C-u` clear, `C-w` previous-token
    kill, and printable insert at cursor for both open-file and search prompts;
    search prompt edits re-run search evaluation; buffer point/frame cursor stay
    unchanged while editing prompt text.
  - Word motion: `A-f`/`M-f` and `A-b`/`M-b` use Electron's Unicode token
    classification (letters/numbers/`_`/`$`, punctuation skipped), returning to
    word end/start with no movement at buffer extremes; `word forward`/`word
    backward` commands added additively.
- `logic-go/editor-keymap-check.mjs`: stdlib Node check using the v1
  stdio service binary argument plus C-baseline v0 scenario parity. Covers
  search repeat/backward/wrap/cancel/accept (forward and backward origins),
  prompt Left/Right/Home/End/Delete/Backspace/C-u/C-w for open-file and search
  prompts with state/frame/point consistency, A-f/A-b/M-f/M-b boundaries and
  punctuation/Unicode, edit+`C-x C-s` file/echo/modified effects, canonical
  contract checks, and byte-identical state/frame/trace/workspace parity on the
  6 existing fixtures (`open-edit-save`, `search-forward`, `events-all`,
  `edit-undo-mark`, `multi-buffer`, `prompt-cancel`).
- Verification commands/results:
  - `node --check logic-go/editor-keymap-check.mjs` -> PASS.
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> built `.build/trich-service`.
  - `node logic-go/editor-keymap-check.mjs logic-go/.build/trich-service`
    -> `PASS all M6-T6 editor keymap checks` (search, prompt cursor, word
    motion/edit/save, 6-fixture canonical parity).
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> all 20 stages PASS (C/Go scenario parity, v0/v1 protocol, socket,
    unified, restore, warm, Dir, Code UX, hardening, code-session, expanded
    scenarios, edge fixture).
  - Oracle: canonical checkout has `node_modules/electron`, `lib/`, and
    existing `oracle/results/latest.json` (2026-12-19 pass for
    `open-edit-save`, `open-file-prompt`, `search-forward`). Not re-run there
    because `oracle/run.mjs` writes the tracked `results/latest.json` and the
    canonical checkout is read-only for this task; the oracle checks Electron
    JS behavior and this task changes only Go core behavior.
- Limitations/notes:
  - Search wrap follows the slice's existing forward-search wrap contract
    (extended to backward/repeat) rather than Electron `vfind` `wrap:0`
    failure; this preserves canonical `search-forward` byte parity.
  - Prompt `C-u` clears the whole prompt and `C-w` kills the previous token
    (same edit behavior for open-file and search prompts per card); search
    prompt `C-w` is not Electron's `add word to search`.
  - Prompt cursor is internal core state; canonical v0 prompt schema has no
    cursor field and is kept byte-identical. Cursor effects are asserted via
    prompt text edits/search results while buffer point/frame cursor remain
    unchanged.
  - A pre-existing service/contract formatter mismatch was observed for
    non-ASCII buffer text in canonical state (`E_FMT_NOT_CANONICAL` raw UTF-8
    vs formatter), so the contract check runs on ASCII states; Unicode word
    offsets are asserted separately.
