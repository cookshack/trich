# 015 — Code prompt editing parity + prompt history

Status: done — merged on main as `f40240a2d`.
Priority: p1
Area: Code cockpit / prompt input
Verified against: main `4d9639c12` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,test-saveas.sh,test-clipboard.sh,README.md}`
(host prompts are window-owned; no service protocol change expected).
Conflicts: `wayland-host.c` prompt/input path; serialize with other host-wayland
cards, especially 013/014/017 and active input work. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

`host_prompt_key` (around line 20846 in `wayland-host.c`) implements one
shared single-line prompt editor: Left/Right/C-b/C-f, Home/End/C-a/C-e,
Delete/C-d, Backspace/C-h, C-u, C-w, Space, and printable chars; Enter/Return
and Escape/C-g; special handling for yes/no, man, search, execute, open-recent,
open-file/open-dir, and shell/compile history. `host_prompt_is_command_prompt`
returns only `shell` and `compile`, whose 32-entry in-memory histories are
`host_shell_history`/`host_compile_history` via
`host_prompt_history_add`/`host_prompt_history_recall`. A-p/A-n history and
C-k/A-b/A-f word editing are absent for all other prompts. `code-prompt` and
`code-steer` (opened by `C-x p`/`C-x v` or commands) currently keep no prompt
history at all, and `host_prompt_submit` clears the prompt text.

Electron Bred's Code prompt (`ext/code/code.mjs`, `moCodePrompt`) is an editor
buffer with full editing keys and per-buffer history: `A-p`/`A-n` wrap through
`Hist` (`js/hist.mjs`, separate `code` / `code.chat` histories; first main
prompt vs subsequent chat/steer prompts, newest-first dedupe of identical
consecutive entries, draft saved when leaving newest and restored at end),
`submitPrompt` trims/sends/records non-empty text and clears the prompt.
Interactive prompts are otherwise editor-backed, so clipboard paste and word/
line editing work there.

Also note `host_apply_key_seq` routes keys to `host_prompt_key` before the
service clipboard key path, so C-y in an active prompt currently falls through
to shrug/no-op instead of pasting. `host_clipboard_paste` only handles service
editable views.

## Requirements

- Add per-session prompt history for Code prompt/steer:
  - Bound it (32 entries or equivalent) in memory only; never persist history
    to restore files/profile/snapshots and never log its contents (existing
    prompt logs must stay escaped/secret-safe).
  - Keep histories isolated per Code session id (`host_prompt_session`), and
    mirror Electron's user-visible recall as closely as practical (first main
    prompt vs subsequent/steer history is acceptable to model explicitly;
    document the chosen split). Consecutive duplicate of newest is ignored.
  - A-p (and Up where not already used by a list) recalls previous, A-n/Down
    next; navigating past newest restores the in-progress draft; reopening the
    prompt starts at newest-draft; submit records trimmed non-empty text and
    clears prompt/reset history cursor; Escape/C-g cancel neither adds fake
    entries nor corrupts history. Submit success/failure behavior should not
    record empty prompts or lose history on service errors.
  - Preserve existing shell/compile history behavior and tests; do not merge
    shell/compile histories with Code history.
- Extend prompt editing parity (all editable prompts, not list pickers):
  - C-y paste from clipboard/kill ring at prompt cursor: reuse existing host
    clipboard reading/precedence (incoming Wayland offer, internal clipboard/
    selection, bounded read) without sending service set-point/key events when
    a prompt is active. Normalize CR/LF/TAB/control chars to spaces for the
    single-line prompt (or otherwise prevent layout/log injection), enforce
    prompt text cap, and log bytes/action only (never pasted text). Handle
    multi-byte UTF-8 safely; do not leak clipboard secrets into logs.
  - A-b/A-f word-backward/word-forward (and aliases M-b/M-f) move the prompt
    cursor by word using UTF-8 boundaries, matching existing prompt cursor
    clamping/logs; C-k deletes from cursor to end of prompt (safe no-op at end,
    bounded; document whether it updates kill ring or simply deletes).
  - Keep Left/Right/Home/End/C-a/C-e/C-u/C-w/Delete/Backspace/Space/printable
    behavior and yes/no/list/man/search/file/execute special keys unchanged;
    ensure pending prefixes (C-x/C-h/C-c) and prompt-specific handling are not
    bypassed by new keys.
- Tests:
  - Add headless Weston/script coverage (can add a deterministic script hook
    to inspect prompt text/history only via existing escaped prompt logs/
    `host_prompt_cursor`; avoid dumping history contents if they could be
    sensitive) for: send prompt 1/2 via `C-x p`, reopen and A-p/A-n recall,
    draft save/restore, duplicate suppression, steer history, session
    isolation (switch session then reopen), cancel does not add, empty submit
    rejected, shell/compile history unchanged.
  - Clipboard paste in prompt: cover internal copy then C-y paste, incoming
    Wayland selection offer if existing harness supports it, newline/control
    normalization, UTF-8 cursor placement, bounded size, and no service
    set-point/apply leak while prompt active. Test A-b/A-f/C-k cursor/text/
    logs in prompt kinds including save-as or open-file prompt.
  - Update `host-wayland/README.md` prompt key/history/paste notes and any
    prompt log parsers in tests together; keep existing prompt/PPM/token
    non-leak checks green.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-keys.sh`, `test-clipboard.sh`, `test-saveas.sh`,
  `test-editops.sh`).
- Report branch, commit hash, exact commands/results, log evidence, and any
  real-seat clipboard/history limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-015"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-015-prompt-history "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
