# 020 — Enter/newline editing parity: `new line and indent`, `C-j`/`A-j` new line, comment continuation

Status: done — merged on main as `dc69a8ac2`.
Priority: p1
Area: editor keys / core editing
Verified against: main `696aaac72` (2026-12-21)
Touches: `logic-go/{core.go,editops.go,editkeys.go,core_test.go,editops_test.go,*check.mjs}`;
`slice/trich_slice.c`; `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,README.md}`;
`scenarios/*` or contract/parity fixtures if Enter trace command changes.
Conflicts: core/slice changes serialize with 018/021 and 005; host
`wayland-host.c` serialize with other host cards. Preserve canonical
`.state`/`.frame`/`.trace` contracts (update fixtures/tests explicitly if the
command name/effect changes). Don't edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

Native core uses plain newline for Enter and every newline command:
`logic-go/core.go` handles `Enter`/`RET`/`Return`/`C-m` with
`insertTextCore(core, "\n", res)`, and `slice/trich_slice.c` mirrors it.
`C-j` and `A-j` are unbound (xkb formats them as `C-j`/`A-j`). There is no
`new line` or `new line and indent` command, no comment continuation, no
`self insert and indent`/`insert /` behavior; typing `}` inserts `}` without
reindenting, and JsDoc continuation does nothing.

Electron Bred oracle (`js/ed.mjs`, `js/wode.mjs`, `js/wode-mode.mjs`,
`lib/@valtown/codemirror-continue.js`, `node_modules/@codemirror/commands`):
- `Enter` in Ed mode -> `new line and indent`: `wode.newlineAndIndent` first
  tries comment continuation when `core.comments.continue` is enabled
  (default `1` in `ext/core/core.mjs`): for a `/** ... */` JsDoc block comment
  (not at the closing `*/` token) it inserts newline + aligned `* ` and moves
  the rest of the current line after `* `; otherwise it runs CodeMirror
  `insertNewlineAndIndent` (newline + mode/default indentation; default copies
  the current line's leading whitespace; JS/C-like modes use language indent
  rules; selection is replaced; cursor lands after inserted indentation).
- `C-j` and `A-j` -> `new line` (`wode.newline` -> CodeMirror
  `insertNewline`): plain newline, no indentation/comment continuation.
- `}` in javascript/css/cpp modes -> `self insert and indent` (insert `}`,
  then reindent current line).
- `/` can run `insert /` / `maybeCloseBlockComment` (with comments continue):
  in a JsDoc line matching indentation + `* ` with no `*/` and nothing after,
  replaces the trailing space with `/` to close the block comment.
- Commands `new line`, `new line and indent`, `insert /`, `self insert and
  indent` are in the editable command set.

## Requirements

- Core (Go `logic-go` and C `slice/trich_slice.c`, identical results/diffs/
  effects/contracts):
  - Add `new line` command (plain newline; keys `Enter`? no: keep Enter bound
    to `new line and indent`; `C-j`/`A-j` bound to `new line`; existing
    `C-m` behavior should match Electron Enter or be documented/tested). Define
    selection behavior consistently with Electron (`insertNewline` replaces
    selection with newline; cursor after newline) while preserving existing
    native newline semantics/tests where intentional; update existing tests
    that assume raw Enter newline.
  - Add `new line and indent`: insert newline + indentation at point (replace
    selection), Cursor after inserted indentation, through normal undo/
    modified/mark-mapping/diffs/effects paths (`editops`/`editkeys` helpers).
    Indentation baseline: copy current line's leading whitespace; add one
    indent level (existing editops default 2 spaces; respect tabs/explicit
    width args if command supports them) when inside/after opening `{`, `(`, `[`
    and dedent/align closing `}` cases using a bounded language-agnostic
    heuristic that matches common JS/Go/C/JSON editing (document exact rules
    and limitations vs CodeMirror tree indent; don't require a full parser).
    Handle blank lines, line start/whitespace-only lines, CRLF preservation,
    read-only/no-buffer errors, mark/cursor `goalCol`, and undo/redo.
  - JsDoc comment continuation: when comments-continue is enabled (default on),
    mirror `lib/@valtown/codemirror-continue.js` for `/**` blocks using native
    comment-token/language detection (extend `editops.go` token helpers or add
    block-comment detection): at Enter in a JsDoc block before closing `*/`,
    insert newline + spaces aligned under the first `*` of the opening line +
    `* `, move trailing text after it, cursor after `* `; at closing-token/
    end cases fall through to normal newline+indent. `/` on an indentation +
    `* ` JsDoc close line with no trailing text replaces the trailing space
    with `/` (insert slash path/command `insert /`), with same no-op/bounds
    rules; make the behavior toggleable if the native Options/profile layer
    already supports equivalent options (`core.comments.continue` default 1),
    otherwise implement default-on and document the toggle limitation.
  - `self insert and indent` for `}` in JS/TS/C/C++/CSS (and Go if native
    language/extension detection treats it similarly; document exact list):
    insert `}` then reindent/dedent current line using the same indent helper;
    preserve undo/modified/mark mapping. Ensure this hooks typed `}` through
    both core/scenario input and service text/key input paths without breaking
    normal printable insert.
  - Add command dispatch, script hooks (`new-line`,
    `new-line-and-indent`, `self-insert-and-indent`, `insert-slash` or
    equivalents), and C/Go scenario parity tests. Do not introduce
    non-deterministic filesystem/locale dependencies.
- Host (`host-wayland`):
  - Map real xkb `Enter`/`C-j`/`A-j` and script keys correctly into the service
    core: Enter -> `new line and indent`, C-j/A-j -> `new line` (preserve
    prompt/list Enter semantics; only editable buffers route to core). Add
    `host_service_editable_key_bound` entries for `C-j`/`A-j` and any new
    slash/`}` routing so shrug doesn't swallow them.
  - Add command-registry entries (editable context) `new line`,
    `new line and indent`, `insert /`, `self insert and indent` with keys
    where Electron binds them, A-x execute, `C-h k` describe-key, profile
    bindings, and script hooks. Keep existing indent/comment/editops commands
    working.
  - README/docs/log updates; tests:
    - Go/C core tests + scenario parity for Enter newline+indent (plain,
      indented, brace opener/closer, blank, CRLF, selection), C-j/A-j plain
      newline, JsDoc continuation and `/` close, `}` insert+indent, undo/mark/
      modified/diffs/read-only.
    - Host `test-headless.sh` and `test-keys.sh`: script keys/commands/
      describe-key/profile, Enter/C-j/A-j behavior on editable vs Code/Dir/
      prompt, rawkey path for C-j/A-j/Enter if useful, PPM/token non-leak.
    - Update any existing tests/scenarios whose expected Enter command/diffs
      change; keep contract checks green.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-editops.sh`, `test-keys.sh`).
- `logic-go/test.sh` (or full Go tests + C-baseline scenario parity/
  contract checks) passes; report exact commands.
- Report branch, commit hash, commands/results, log/PPM evidence, and any
  indentation/comment-mode limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-020"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-020-newline-indent "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
