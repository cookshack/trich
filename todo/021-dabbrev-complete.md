# 021 — Local dabbrev completion (`A-/` / `complete`)

Status: done — merged on main as `4570893c2`.
Priority: p2
Area: editor completion / core commands
Verified against: main `696aaac72` (2026-12-21)
Touches: `logic-go/{core.go,editkeys.go,editops.go,core_test.go,editops_test.go,*check.mjs}`;
`slice/trich_slice.c`; `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,README.md}`;
`scenarios/*` if new core command/state affects canonical traces.
Conflicts: core/slice changes serialize with 018/020; host `wayland-host.c`
serialize with other host cards; coordinate echo/yell wording with active Yell
UI work (use existing echo/status mechanisms; no hard dependency on that branch).
Don't edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

Native has no `complete` command or `A-/` binding. Host `format_alt_token` maps
Alt+/ to `M-/` (currently used as redo alias in core), so screen/keys naming
must be handled deliberately (Electron binds `A-/`; allow both `A-/` and `M-/`
aliases or fix token formatting consistently without breaking redo `M-/`).
Go core `SliceCore` has multiple open buffers (`Buffers`/`Current`) and the C
slice has `buffers[]`/`nbuffers`/`current`, so cross-buffer local completion
does not need a new service dependency or LSP.

Electron Bred oracle (`js/ed.mjs` `initComplete`, `js/wode-complete.mjs`):
- `A-/` runs `complete` (dabbrev-expand style, no popup).
- `getWord(view)` takes the whitespace-delimited word immediately before point
  on the current line (trimmed; returns none at line start/only whitespace) ->
  message `word empty`, no mutation.
- Candidate search looks for occurrences of the word followed by additional
  non-whitespace characters at the start of a line or after whitespace
  (`(^word[^\s]+|[\s]word[^\s]+)`), phases: visible lines before point, visible
  lines after point, visible lines in current buffer, whole current buffer
  before/after, other open buffers, optional ctags. Candidate text is the
  suffix after the word (`rest = matched.trim().slice(word.length)`), inserted
  at the point after the word.
- Consecutive `A-/` presses replace the previous expansion with the next
  untried candidate (skipping duplicates); exhausting candidates shows
  `That's all` with no mutation; any other command resets the completion
  cycle; ctags are optional/absent in native (document skipped phase).

## Requirements

- Core (`logic-go` + `slice/trich_slice.c`, matching behavior/diffs/contracts):
  - Implement `complete` command and `A-/` key (plus `M-/` alias if host token
    formatting needs it; ensure redo still works on its existing binding, e.g.
    keep `C-x C-r`/`C-x r` and `M-/` semantics documented/tested — do not
    silently break existing redo tests).
  - Word extraction at point matches Electron (same line, whitespace-delimited,
    trimmed, UTF-8 safe; point before first word/only spaces -> echo
    `word empty`/no mutation). Search order deterministic and bounded:
    current buffer nearest around point (before/after), then other open buffers
    in stable buffer order; implement visible-before/after ordering as closely
    as core state allows (document if viewport visibility is approximated;
    current buffer text scan bounded by a byte/time cap or reuse edit bounds so
    huge files never stall; skip ctags and document).
  - Candidate matching: require word followed by at least one non-whitespace
    character at line start or after whitespace (no matching the word itself);
    insert only the suffix; detect overlap with surrounding word boundary same
    as Electron; do not match across NUL/control hazards.
  - Cycling state: repeated `complete` immediately after `complete` replaces
    the previous inserted suffix with the next unique candidate, preserving
    original word/anchor and trying candidates in order; duplicate candidates
    skipped; exhausted -> echo `That's all`, no mutation; any other key/command
    resets state; switching buffer/edit changes reset. State is runtime only
    (not serialized into canonical state .state/.frame/.trace; no restore/
    protocol change). Each accepted insertion goes through normal edit undo/
    modified/mark mapping/diffs/effects so undo/redo/mark/read-only behavior
    is correct; document undo granularity for repeated completion and test it.
  - Command/script hook `complete`/`complete` idempotence, no-buffer/read-only
    errors consistent with other edit commands. C/Go scenario parity tests for
    basic insertion, cycling/exhaustion, word-empty, other-buffer candidate,
    undo/mark/dirty.
- Host (`host-wayland`):
  - Recognize real xkb Alt+/ token (`A-/`/`M-/` mismatch) and route to the
    service editable core; add `complete` to command registry with editable
    context, key display `A-/`, A-x execute, `C-h k` describe-key, profile
    bindings, script hooks; add key to `host_service_editable_key_bound` so
    shrug does not swallow it. Do not hijack `M-/` redo incorrectly; document
    the resolved alias behavior and test keys for both if applicable.
  - No service/protocol change expected; `complete` is an apply key/command.
    Keep host modest/status messages escaped and bounded; if host displays
    `word empty`/`That's all`, use existing echo/status lines (large/visible
    enough per existing Yell work; don't introduce numeric clutter).
  - Tests: headless/script/key tests on editable buffer (same-line/before/
    after/other buffer/cycle/duplicate-skip/exhaustion/word-empty/undo/mark/
    dirty/PPM change), non-editable Code/Dir/output/prompt safety (no
    mutation; structured no-op/shrug as appropriate), token non-leak, existing
    redo `M-/`/`C-x C-r` tests green.
- Update `host-wayland/README.md` and core docs with completion semantics,
  phase order, bounds, ctags limitation and alias decision.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-editops.sh`, `test-keys.sh`).
- `logic-go/test.sh` (or full Go tests + scenario parity/contract
  checks) passes; report exact commands.
- Report branch, commit hash, commands/results, log/PPM evidence, and any
  approximate-phase/bounds limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-021"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-021-complete "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
