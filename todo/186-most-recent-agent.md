# 186 — Restore `most recent agent` host command (A-g a)

Status: implemented 2026-12-27 on branch `agent/trich-most-recent-agent` in
worktree `trich-lead-ops`: owner reported `bind('A-g a', 'most recent agent')`
was previously available but now logs `host_key_empty ... reason=no_command`.
The profile binding existed but the host registry lacked the Bred command.
Added the global unbound-by-default `most recent agent` command, cycling Code
views in shared MRU ring order while preferring an agent not already visible in
a pane, preserving the Bred cycle snapshot until manual focus changes, and
yelling `Run an agent first` / `Only agent` with structured no-mutation logs.
Profile `A-g a` remains the owner's profile choice (no new default `A-g`
binding; uncommenting the profile init line now works).
Priority: p1
Area: host Code agent switching / command registry / profile key binding
Verified against: main `fb229c5` (2026-12-27)
Touches: `host-wayland/{host_commands.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/210-most-recent-agent.sh}`.

## Change

- Added window-only bounded cycle state (`code_agent_cycle*`) in `Host`.
- Added `host_code_most_recent_agent` / `host_cmd_most_recent_agent` and global
  `most recent agent` command entry on all surfaces with empty default key.
- Added `tests/210-most-recent-agent.sh` covering profile key dispatch,
  command-list metadata, MRU/off-screen preference, fixed cycle snapshot,
  manual-focus restart, non-Code current buffer, no-agent/only-agent yells and
  no focus mutation.

## Verification

- `make -C host-wayland -j2` PASS
- `host-wayland/tests/run.sh --only 210` PASS
