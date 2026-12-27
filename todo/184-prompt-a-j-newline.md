# 184 — A-j/C-j insert a newline in prompt editors (Bred parity)

Status: implemented 2026-12-27 on branch `agent/trich-code-default-planner` (second commit): host prompt editor (`host_prompt_editor_key`) now runs `new line` for `A-j`/`M-j`/`C-j` instead of treating them as no-ops, so editor-backed prompt inputs (including multi-line Code prompts) insert a plain newline like Bred's editable prompt buffers. Extended `tests/103-newline-indent.sh` to assert A-j/C-j newlines are preserved in prompt text/logs while non-editable Code/Dir surfaces keep A-j/C-j unbound.
Priority: p1
Area: host prompt editor newline key / tests+docs
Verified against: main `6d9dbc6` plus planner-default commit (2026-12-27)
Touches: `host-wayland/{host_prompts.c,README.md,tests/103-newline-indent.sh}`.

## Goal

Owner feedback: A-j should insert a newline everywhere like Bred does.

## Change

- `host_prompt_editor_key`: C-j/A-j/M-j invoke slice `new line` on the prompt editor instead of no-op.
- `tests/103-newline-indent.sh`: prompt A-j/C-j insertion preserves `line1\nline2\nline3` in `host_prompt` edit/cancel logs; Code surface C-j/A-j remain unbound; existing editable/core newline behavior unchanged.
- README prompt-editor/newline docs updated.
