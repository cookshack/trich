# 216 — Code subagent transcript lines and Assist state icons

Status: implemented 2026-12-29 on branch `agent/trich-main-row-title`
Priority: p1
Area: Code Assist lane rows + Code transcript subagent start/child lines
Verified against: main `6e5ef72` (2026-12-29)
Touches: `host-wayland/{host_internal.h,host_assist.c,README.md,tests/243-code-subagents-filter.sh}`, `logic-go/{opencode.go,viewcache.go,view_ops.go,subagent_rows_test.go,README.md}`.

## Problem

Owner feedback:
- Main Assist row repeated the session title already shown above, crowding it;
- subagent/subsession states were literal `[running]`/`[done]` words instead of Bred's state icons;
- starting a sub lacked the Bred `Task: ...` line / child prompt + tool lines.

## Change

- Assist Main row is now just `Main` + filter glyph; Subagents/Subsessions rows
  are `@agent title` + right-aligned Bred state icon (`◌` running, `✔` done,
  `✘` error, `▪` stopped) in a non-clickable content cell (row click still
  selects the lane; current row state icon emphasizes).
- Code transcript parent tool rows for `subagent`/`task` render Bred's
  `Task: <description> (<agent> agent) <lane mark>` label, no generic prompt
  input dump or detail rows; child lane status updates rewrite the mark in
  place (running/done/stopped/error).
- Child lanes seed their first user message from the subagent tool's `prompt`
  input when absent; later inbox delivery of the same text does not duplicate
  it.
- Preserve tool `name` from `session.tool.called` across later
  `progress`/`success`/`failed` events that omit `name` (previously cleared the
  leading tool word on live tool lines).

## Verification

- `make -C host-wayland -j2` PASS
- `go test ./...` in `logic-go` PASS (includes `TestSubagentTaskLinePromptAndStateMarks`)
- `host-wayland/tests/run.sh --only 243-code-subagents-filter.sh --only 120-assist-extras.sh --only 207-code-main-tab.sh` PASS
