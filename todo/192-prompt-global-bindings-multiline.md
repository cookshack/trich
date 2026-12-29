# 191 — Global/profile bindings in Code Prompt and multiline A-j rendering

Status: implemented 2026-12-28 on branch `agent/trich-prompt-global-keys`.
Owner feedback: global bindings were missing inside a Code Prompt (`C-c m` ->
`go commands` failed), and `A-j` did not visibly add a newline in the Code
Prompt.

## Changes

- `host_input.c`: profile bindings apply from active prompts too
  (`host_profile_binding_apply_global`), canceling a non-describe-key prompt
  first like the other global keys. Prompt-local prefixed editor keys keep
  precedence (`host_prompt_accepts_prefixed_key`), and search/global candidate
  routing recognizes profile bindings.
- `host_commands.c` / `host_internal.h` / `host_render.c`: editor-backed prompt
  panels render explicit newline lines as real multi-line input, expanding
  `input_rows` up to 8, scrolling vertically to the cursor line and
  horizontally as one whole input buffer (one `scroll_col` offset applies to
  every visible line), and logging `input_line`/`input_scroll`.
  Single-line prompts keep the existing one-row geometry/pixels.
- Tests: `103-newline-indent.sh` asserts Code Prompt multiline panel geometry,
  `C-c m` profile `go commands` dispatch/cancel, `139-prompt-editors.sh` and
  `194-global-keys-everywhere.sh` updated to new prompt-profile global
  precedence, `host_unit_tests.c` covers multiline/capped panel geometry.
- Docs: `host-wayland/README.md`, `host-wayland/TEST-COVERAGE.md`.
