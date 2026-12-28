# 198 — Multiline paste in Code prompts (New Code Session title keeps newlines and grows)

Status: implemented 2026-12-28 on branch `agent/trich-code-new-paste-newlines`
Priority: p1
Area: Code prompt paste / New Code Session title input
Verified against: main `a7a3248` (2026-12-28)
Touches: `host-wayland/{host_prompts.c,README.md,TEST-COVERAGE.md,tests/111-code-prompt-history.sh,tests/129-code-mounts.sh}`.

## Goal

Owner: pasting into the New Code Session prompt stripped newlines; it should
keep line breaks and grow the input panel like A-j/C-j.

## Change

- Paste normalization is now kind-aware: multi-line prompts (`code-new`,
  `code-prompt`, `code-steer`) preserve line breaks, normalizing LF/CRLF/CR
  to LF so the existing multiline panel geometry grows up to 8 rows. TAB and
  other ASCII+C1 controls still collapse to a single space and invalid UTF-8
  bytes become `?`.
- Single-line editable prompts keep their existing one-line paste
  normalization unchanged.
- `tests/129-code-mounts.sh` pastes CRLF/CR/TAB text into the container
  `code-new` title: asserts LF-only preserved text, input panel growth to 3
  rows, mount checklist still rendered, and Escape sends no request.
- `tests/111-code-prompt-history.sh` updates the Code prompt paste expectation
  to keep its newline, normalizes the tab, and asserts the panel grows to 2
  input rows.

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` (3824 checks) PASS
- `tests/129-code-mounts.sh`, `tests/111-code-prompt-history.sh`,
  `tests/103-newline-indent.sh`, `tests/139-prompt-editors.sh`,
  `tests/147-middle-primary.sh` PASS
