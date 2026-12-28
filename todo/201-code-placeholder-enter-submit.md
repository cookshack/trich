# 201 — Bred placeholder Enter submit for Code prompts

Status: implemented 2026-12-28 on branch `agent/trich-code-placeholder-submit`
Priority: p1
Area: Code prompt placeholder submit
Verified against: main `cf207b0` (2026-12-28)
Touches: `host-wayland/{host_prompts.c,README.md,TEST-COVERAGE.md,tests/061-m6-code.sh,tests/111-code-prompt-history.sh,tests/129-code-mounts.sh}`.

## Goal

Owner: initial Code prompt placeholder should show lighter text and Enter should
just submit it like Bred.

## Change

- Verified Code ghost placeholder rendering already shows newest initial/chat
  history in `text_dim`; implemented Bred `submitPrompt` placeholder submit:
  Enter on an empty `code-new`, `code-prompt` or `code-steer` prompt copies the
  visible placeholder into the submitted prompt text and submits it (title /
  fresh initial `code-prompt` / regular code-prompt/steer), deduping history
  as usual and logging escaped submitted text.
- Whitespace-only input is not treated as empty and still trims to
  `empty_prompt` rejection; empty `code-prompt`/`code-steer` with no
  placeholder still rejects; empty `code-new` with no placeholder keeps its
  existing empty-title default create behavior.
- Updated `061-m6-code.sh` placeholder Enter expectation (previous code-new
  history now supplies the visible placeholder title).
- Added `111-code-prompt-history.sh` code-prompt/code-steer placeholder submit,
  duplicate history and whitespace-only rejection coverage; added
  `129-code-mounts.sh` fresh `code` initial prompt placeholder Enter submits
  visible initial-history text as shortTitle + initial `code-prompt` without
  reopening an empty prompt.

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` PASS
- `tests/061-m6-code.sh`, `111-code-prompt-history.sh`, `129-code-mounts.sh`,
  `215-fresh-code-initial-prompt.sh` PASS
