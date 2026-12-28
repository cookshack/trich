# 204 — Prompt editor C-p/C-n move point (history stays A-p/A-n)

Status: implemented 2026-12-28 on branch `agent/trich-prompt-cp-cn`
Priority: p1
Area: host prompt editing / history key precedence
Verified against: main `462cbe7` (2026-12-28)
Touches: `host-wayland/{host_prompts.c,README.md,TEST-COVERAGE.md,tests/221-prompt-cp-cn.sh}`; `logic-go/{README.md,PROCESSES.md}`.

## Goal

Owner: in Code prompts (and other editable prompts), `C-p`/`C-n` should move
the point to the previous/next line; history is `A-p`/`A-n`.

## Change

- Added `C-p`/`C-n` to the prompt editor key list so the slice core performs
  previous/next line motion in every editor-backed prompt.
- Removed `C-p`/`C-n` from history recall in code prompts (`code-prompt`,
  `code-steer`, `code-new`), command prompts (`shell`, `compile`,
  `vc-log-search`), Dir history prompts (`dir-link`, `dir-rename`,
  `dir-copy`) and `top-filter`; `A-p`/`A-n` and `Up`/`Down` remain history
  keys per kind. Open-file/open-dir suggestion cycling (`C-p`/`C-n`) and list
  pickers keep their existing precedence.
- Updated host/logic docs and added focused headless test 221.

## Verification

- `host-wayland/tests/221-prompt-cp-cn.sh` PASS
