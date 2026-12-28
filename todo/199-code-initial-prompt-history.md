# 199 — Separate initial prompt history for Code buffers (Bred `code` vs `code.chat`)

Status: implemented 2026-12-28 on branch `agent/trich-code-initial-prompt-history`
Priority: p1
Area: Code buffer prompt history
Verified against: main `2f828b9` (2026-12-28)
Touches: `host-wayland/{host_internal.h,host_prompts.c,host_commands.c,wayland-host.c,README.md,TEST-COVERAGE.md,tests/111-code-prompt-history.sh,tests/156-code-enter-prompt.sh}`.

## Goal

Owner: missing the history for the initial prompt in Code buffers; make it
like Bred, which keeps the first prompt history separate from the regular
Code buffer prompt history (`Hist.ensure('code')` vs `code.chat`).

## Change

- Added a second bounded global Code history (`host_code_initial_history`)
  alongside the existing regular prompt/steer history (`host_code_history`).
  Logs distinguish `hist=initial` vs `hist=chat`.
- Newly created Code sessions are marked pending-initial until their first
  main `code-prompt` submit (cancel/reopen still uses initial history; the
  first submit records initial history and clears pending). Later prompts on
  that session, all `code-steer` calls, subagent lanes and existing/restored
  Code buffers use chat history. Initial prompt placeholder/recall never see
  chat entries and vice versa.
- Separate persistence files and overrides:
  chat `$XDG_STATE_HOME/trich/code-history` (`--code-history-file`,
  `TRICH_CODE_HISTORY_FILE`), initial
  `$XDG_STATE_HOME/trich/code-initial-history`
  (`--code-initial-history-file`, `TRICH_CODE_INITIAL_HISTORY_FILE`); both
  mode 0600, scripted hosts isolated unless explicitly configured.
- `tests/111-code-prompt-history.sh` adds initial vs chat isolation,
  cancel/reopen initial history, first-submit transition, second-new-session
  initial recall, steer-chat behavior, separate file contents/modes, and
  persistence reload assertions; existing history metadata assertions updated
  for `hist=chat`.

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` (3824 checks) PASS
- `tests/111-code-prompt-history.sh`, `156-code-enter-prompt.sh`,
  `061-m6-code.sh`, `101-messages.sh`, `103-code-config.sh`,
  `129-code-mounts.sh`, `139-prompt-editors.sh`, `201-code-per-dir.sh` PASS
