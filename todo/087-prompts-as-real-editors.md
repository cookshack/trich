# 087 — Prompts are real editors with Trich convenience bindings and history

Status: done 2026-12-24 — merged `27673f0f0` (host window-owned transient slice editor prompt buffer via real slice core keymap/commands/Go-parity convenience bindings, prompt text never enters service buffers/views/restore; Enter submit/Esc/C-g mark-vs-cancel, prompt history/completion/recents/kind keys/host clipboard+prompt kill ring; C slice extended with word motions/deletion/case/transpose/kill-line coalescing/yank/mark helpers + clear/set-text preserving canonical v0 contracts; new `139-prompt-editors.sh`, prompt/keys/overlay/clean/safe/clipboard/saveas/top-level coverage, README/TEST-COVERAGE/slice README; lead gates: slice build + oracle-bridge + protocol-client PASS, logic-go 57/57 PASS 24.4s (no logic-go files changed), focused 23 host scripts incl 139 x2 PASS, full host 83/83 PASS 51.6s unit 101/0 after clean rerun past unrelated 113 hotpath flake (113 focused x2 PASS); residual: C slice ASCII case mapping/non-ASCII word approximation, per-prompt transient kill ring, C-q host-only quoted insert, single C-h pending chord interplay documented)
Priority: p1
Area: host prompt input / shared editor semantics / shell-command-in-buffer prompt
Verified against: main `4b8eb60d3` (2026-12-23; includes merged 015 `f40240a2d`, 057/075/033/082/088/089/090/091/094/097 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `host-wayland/{host_prompts.c,host_commands.c,host_input.c,host_render.c,host_clipboard.c,host_internal.h,wayland-host.c,README.md,tests/*,test-keys.sh,test-shell-compile.sh,test-clipboard.sh,test-saveas.sh}`, new uniquely numbered host test (e.g. `tests/129-prompt-editor.sh`); `logic-go/{editops.go,editkeys.go,core.go}` and `PROTOCOL.md` only if prompt input is backed by an additive temporary service editor state (prefer reusing existing editor ops/commands without a canonical contract break); `slice/trich_slice.c` only if legacy v0 edit semantics change. No launcher/profile/container/bench edits.
Conflicts: **Hard deps:** none (075 is merged; path-attempt policy is baseline).
**Hard file conflicts:** active 036 owns host `host_input.c`/`host_render.c`/
`host_internal.h`/`wayland-host.c`/host tests/README; active 059 owns logic-go
`PROTOCOL.md`/`README.md`/`test.sh` if additive editops/protocol touched;
wait/clear or explicit split; logic-go `editops.go`/`editkeys.go`/`core.go`
only if additive; 048/089/090/091 merged baselines.
**Doc-only coordination:** shared README/test numbering with other host cards
and merged 089 baseline; lead integrates wording. Preserve merged 015 prompt
history/clipboard/word-edit coverage, 075 path-attempt policy, 017 pointer
overlays, and non-editable picker/confirm semantics. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner direction

Owner feedback (2026-12-22): **"prompt should be real editors, eg same
convenience bindings; eg the shell command in buffer prompt"**. Text-entry
prompts must behave like real Trich editable buffers using the normal editor
keymap/command semantics, not a reduced hand-written text field; the shell
command in buffer prompt is the concrete example.

## Current state (verified on `92c7ad5fb`)

- Transient prompts are still a custom single-line mini editor:
  `Host.host_prompt_text[2048]`/`host_prompt_cursor` with hand-written
  `host_prompt_key` in `host_prompts.c` (not the editable-buffer editor
  core/keymap). It supports a subset: Left/Right/`C-b`/`C-f`, Home/End/`C-a`/
  `C-e`, Delete/`C-d`, Backspace/`C-h`, `C-u` clear, `C-w` delete previous
  word, `A-b`/`M-b` and `A-f`/`M-f` word moves, `C-k` delete-to-end (does not
  touch kill ring), `C-y` host-clipboard paste, Enter submit, Escape/`C-g`
  cancel, and prompt-kind special handling/history/completion.
- That subset diverges from real editable buffers: prompts do not share the
  buffer editing command set/keymap. Missing editor conveniences include
  `C-space` mark/active region, `A-w`/`M-w` copy, region `C-w` cut, `C-k`
  kill/cut-line with kill-ring coalescing, `A-y`/`M-y` yank-roll, `C-x C-x`
  mark exchange, `C-x u`/`C-x C-r`/`C-z`/`M-/` undo/redo, `C-q` quoted insert,
  `C-x t` transpose chars, `A-t` transpose words, word case
  `A-c`/`A-l`/`A-u`, and `A-Backspace`/`A-Delete` word deletion. 015 added
  prompt history + clipboard/word/kill-to-end coverage but did not make prompts
  editor-backed.
- Electron Bred's oracle is editor-backed: `js/prompt.mjs` `Prompt.ask`
  creates a real `Prompt2` buffer (single-line content, ordinary editor
  mode/keymap) and nested prompts reuse a real prompt buffer; `js/scib.mjs`
  `shell command in buffer` uses `Prompt.ask({nest:1, text:'❯▁ Shell Command
  in ...', hist})`. Because it is a real editor, standard convenience bindings
  work in the shell-command prompt, as they do in other prompts.
- Non-editable surfaces must stay distinct: y/n confirmations, list pickers
  (`open-recent`, search-results, code-agent/model pickers), and prompt-specific
  completion/navigation keys (Tab completion/cycling, execute filter arrows,
  `A-c`/`C-c` search option toggle, etc.) are not plain text editing and must
  keep their current semantics.

## Goal

Replace the reduced prompt text field with editor-backed prompts that share the
real Trich editor editing semantics/keymap (and kill ring/undo/region behavior),
so everyday prompt input — especially **shell command in buffer** — has the
same convenience bindings as editing a buffer, while prompt submit/cancel,
history, completion, list pickers, security, and window-owned transient prompt
lifecycle remain correct.

## Requirements

- **Single editor semantics, not a second keymap.** Reuse the real editor
  core/command keymap for prompt text (e.g. a temporary window-owned prompt
  editor state driven by existing Go/core edit ops, or an additive
  temporary/prompt editor buffer whose keys go through the same editor command
  dispatcher). Do not hand-code a parallel prompt keymap that drifts from
  editable buffers. Preserve the C host + Go logic service split and canonical
  contracts; if a service prompt buffer/state is used, keep it window-owned/
  transient, never restored/listed/persisted as a normal view, and never mutate
  the focused backing buffer; document the chosen architecture and its
  non-persistence/cleanup behavior.
- **Editor convenience bindings for all editable prompts.** Prompt input
  should resolve the same editing/convenience keys as a normal editable buffer
  where meaningful for the prompt content, including at least:
  - UTF-8 self-insert at cursor, Backspace/`C-h`, Delete/`C-d`,
    `A-Backspace`/`A-Delete` word deletion;
  - motion Left/Right/`C-b`/`C-f`/`C-a`/`C-e`/Home/End and
    `A-b`/`M-b`/`A-f`/`M-f` (and arrow variants if the editor supports them);
  - `C-space` mark/active region, `A-w`/`M-w` copy, `C-w` cut region,
    `C-x C-x` mark exchange, `C-x u`/`C-x C-r`/`C-z`/`M-/` undo/redo;
  - `C-k` cut-line/kill-to-end and `C-y` yank/paste with real bounded
    kill-ring semantics, `A-y`/`M-y` yank-roll, and kill-ring coalescing
    where the editor does so;
  - compatibility conveniences such as `C-q` quoted insert, `C-x t` transpose
    chars, `A-t` transpose words, `A-c`/`A-l`/`A-u` word case where applicable.
  Editing commands that do not apply to a single-line prompt are structured
  no-ops (no text insertion, no underlying-buffer mutation, no leak to global
  shortcuts). Preserve prompt cancel reliability: document/test how `C-g`/
  Escape clear an active mark/region versus cancel the prompt.
- **Prompt-specific keys stay correct.** Enter submits; Escape/`C-g` cancels;
  history (`A-p`/`A-n`/Up/Down per prompt kind, with draft save/restore and
  duplicate/session rules) keeps working without colliding with editor motion;
  `open-file`/`open-dir` Tab completion/cycling and recents, execute/describe
  filter selection/navigation, search/man `Tab`/`A-c`/`C-c`, inline/nested
  goto-line and confirmations, dir prompt validation/prefill, `save-as`
  overwrite flow, `code-prompt`/`code-steer` per-session history, session/
  attention pickers, and question-answer prompts retain current behavior.
  Pending editor prefixes (`C-x`/`C-h`/`C-c`) resolve inside the prompt and
  never leak to global shortcuts or the service while a prompt is active.
- **Shell command in buffer prompt explicitly.** `shell`/`compile` prompts
  (including the `shell command in buffer` command) use the same real-editor
  prompt behavior; a user can mark/copy/cut/yank/yank-roll/undo/word/case/
  transpose while composing a shell command, with shell/compile history
  isolation preserved and submission unchanged.
- **Clipboard/kill-ring + security invariants.** Reuse the existing host
  clipboard/kill-ring precedence and bounded reads; pasted single-line prompt
  text keeps normalization/cap rules (no CR/LF/TAB/control layout injection,
  no split UTF-8). Keep prompt/history counts and text bounded in memory only;
  never persist prompt/history/kill-ring text to restore/profile/snapshots;
  never log prompt contents, history contents, clipboard text, or secrets
  (preserve chmod raw-mode redaction and existing metadata-only logs). No
  service mutation/request until submit; no prompt key may leak as a service
  set-point/apply/key event to the active view.
- **Tests and docs.**
  - Add focused headless Weston/script coverage (new uniquely numbered
    `tests/129-prompt-editor.sh` if still free; otherwise next free number,
    and serialize test-runner edits with host cards) plus extend existing
    prompt/clipboard/shell-compile tests only where needed: verify editor
    bindings in ordinary top-line prompts and inline/nested prompts (shell
    command in buffer + compile, open-file/open-dir, save-as, dir prompts,
    code-prompt/steer, goto-line), including mark/region copy/cut, kill ring +
    yank roll, undo/redo, word/case/transpose, quoted insert, UTF-8/cap,
    clipboard normalization, history draft/restore, pending prefixes, and no
    underlying service/buffer mutation/log leak.
  - Re-run existing prompt regressions: `111-code-prompt-history.sh`,
    `test-shell-compile.sh`, `test-clipboard.sh`, `test-saveas.sh`,
    `test-keys.sh`, and affected `tests/050-m5.sh` prompt sections.
  - Update `host-wayland/README.md` prompt key/history/clipboard notes to
    describe editor-backed prompt semantics, special non-editable picker/
    confirm behavior, architecture/non-persistence, and any documented key
    precedence. If an additive service protocol op is added, update
    `logic-go/PROTOCOL.md` and contract checks/tests.

## Acceptance

- Editable prompts are backed by real editor semantics/keymap rather than a
  reduced hand-written key map; shell command in buffer prompt supports the
  normal convenience bindings (mark/region, copy/cut/yank/yank-roll, undo/
  redo, word/case/transpose, quoted insert, etc.) with a demonstrated test.
- Prompt submit/cancel/history/completion/picker behavior remains green:
  focused prompt scripts twice, full `make -C host-wayland check`
  once (or report unaffected-suite exceptions per README host test pattern),
  plus any affected logic-go/slice/protocol checks.
- No prompt/history/clipboard/token content in logs/artifacts; no persistence
  of prompt state; no mutations/leaks to underlying views; no canonical
  contract/fixture break; README/protocol docs updated.
- Report branch/hash, architecture choice (host editor state vs temporary
  service prompt buffer, why no second keymap), files changed, exact commands/
  test counts, and residual limitations. No `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-087"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-087-prompt-editor "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Serialize overlapping host prompt/input/commands and tests/README/Makefile
  files with merged 089 (host test rewrite) and all host cards; 075 is merged
  (`2241296d3`, path-attempt policy baseline) and 033/082/088 merged at
  `2656c26d3`/`b6de3f95b`/`de22e2685`. If touching logic-go
  editor ops/protocol, serialize with queued logic-go cards. Preserve
  015/075/017 behavior and canonical fixtures.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact tests/results, and residual risks
  to the lead.
