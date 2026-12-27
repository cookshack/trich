# 183 — New Code buffers start in Planner

Status: implemented 2026-12-27 on branch `agent/trich-code-default-planner`: host `host_code_new_session_agent` defaults to `"planner"` and Go `code-session` create default agent is `"planner"` (matching Bred `Opt.declare('code.agent', 'str', 'planner')`), while remembered/profile host selections still override. Updated README/PROTOCOL docs and focused host/Go checks.
Priority: p1
Area: host/Go Code new-session default agent / docs+tests
Verified against: main `6d9dbc6` (2026-12-27)
Touches: `host-wayland/{host_commands.c,README.md,tests/061-m6-code.sh,tests/101-messages.sh,tests/103-code-config.sh,tests/129-code-mounts.sh,tests/165-code-profile-defaults.sh,tests/201-code-per-dir.sh}`; `logic-go/{view_ops.go,code-session-check.mjs,opencode-code-config-check.mjs,README.md,PROTOCOL.md}`.

## Goal

Owner feedback: Code buffers should start in Planner (Bred default `code.agent=planner`).

## Change

- `host_code_new_session_agent`: default `"planner"` instead of `"build"`; remembered in-process agent selection still overrides.
- `handleCodeSession` create: default agent `"planner"` when request omits agent.
- Updated host/Go expectations and docs; explicit `b`/`p` switches and remembered defaults unchanged.

## Verification

- `make -C host-wayland all`, `make -C logic-go build` PASS
- `node logic-go/code-session-check.mjs`, `node logic-go/opencode-code-config-check.mjs` PASS
- Focused host tests `061`, `103`, `129`, `165`, `101`, `201` PASS
