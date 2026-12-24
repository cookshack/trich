# 008 — Opencode discovery scope + explicit session attach + visible diagnostics

Status: done — merged on main as `fc3fa2530`.
Priority: p1
Area: logic-go / Code cockpit
Verified against: dc5e74666 (2026-12-21)
Touches: `logic-go/{opencode_http.go,opencode.go,service.go,view_ops.go,main.go,adapter_registry.go}`
as needed, new `logic-go/opencode-session-scope-check.mjs`,
`logic-go/test.sh`; append a short note to `logic-go/README.md`.
Conflicts: logic-go only; parallel-safe with host-wayland cards. Do not edit
host-wayland, bin, agent-cli, m4/m5, LEDGER/STATUS/DECISIONS.

## Goal

`httpOpenCodeAdapter.discover()` currently requests `/session?limit=100`,
imports every workspace session (including old sessions) as a Code tab, and
swallows discovery/SSE errors with no diagnostics. On real workspaces this
floods tabs and hides failures. Add bounded import, an explicit attach path,
and sanitized adapter status diagnostics.

Native references (current `main`):
- `logic-go/opencode_http.go`: `discover()` uses hardcoded
  `/session?limit=100`, filters `location.directory` with `sameWorkspaceDir`,
  sorts parent-first/time; `discoverRestored`, `loadHistory` (`limit=100`),
  `streamEvents`/SSE reconnect loops; errors mostly returned/dropped without
  status visibility.
- `logic-go/opencode.go`: `openCodeAdapter` interface (`CreateSession`, etc.);
  `openCodeAdapterOptions`; `fixtureAdapter` `extraSessions`/`created`;
  adapter construction from options.
- `logic-go/main.go`: option parsing/usage (`--opencode-*` flags) and service
  config; add `--opencode-import-limit N` (default 100 for compatibility,
  `0` disables automatic discovery/import; validate range/negative).
- `logic-go/view_ops.go`: `handleCodeSessionOp` supports `create` and `close`
  only (`unknown code-session action: ... supported: create, close`); add an
  additive explicit attach action. `resolveExternalSessionTarget`/adapter
  selectors (`adapterSelectors`, `resolveExplicitAdapter`) show selector
  conventions.
- `logic-go/service.go`: `lifecycle status` fields around lines 1680-1710
  (`adapter`, `adapter_calls`, `adapters` list, etc.); `adapterStatusList`.
  Extend with sanitized diagnostics rather than silently swallowing errors.

## Requirements

- Add service option `--opencode-import-limit N` (default 100; `0` disables
  automatic discovery/import; deterministic main-first/time order; bounded
  validation, reject negative/non-integer clearly). Pass through adapter
  options for both single `--opencode-url` and manifest adapters as
  appropriate. Preserve current import/restore/history behavior within the
  limit; restored sessions are still restored/attached per existing restore
  contract (limit applies to automatic discovery imports; do not silently
  drop explicitly restored session IDs).
- Extend `code-session` with additive action `attach` (or documented
  equivalent) taking session id: fetch session metadata/history/permissions/
  forms/questions via HTTP adapter, create/focus existing Code view
  idempotently (existing session focuses without duplicate); seq/audit/publish
  normal snapshot; errors `session_not_found`/`adapter_error`/no adapter/
  read-only/stale `base_seq` conflict with no mutation/seq bump. Support
  adapter selection if existing selectors apply. Fixture adapter supports known
  sessions (`extraSessions`/known events) or structured `session_not_found`.
- Surface sanitized adapter diagnostics in `lifecycle status` (and/or
  `adapterStatusList`): state, last sanitized error, sessions
  discovered/imported/skipped/import_limit, SSE state/reconnects, per-adapter
  where manifest/multiple. Redact tokens, auth headers, URL userinfo, and raw
  secrets from errors/status/log/state/restore; never log token values; do not
  leak absolute filesystem paths beyond existing status conventions unless
  necessary.
- Keep canonical `.state/.frame/.trace` unchanged; no host/agent-cli UI
  changes required (existing `code-session`/host logs can surface attach).
- Add `opencode-session-scope-check.mjs` using a mock HTTP/SSE server plus
  fixture adapter covering: limit N imports exactly N, limit 0 imports none,
  restored sessions still attach, attach selected session succeeds once/
  idempotent/focus/seq/audit, attach unknown/stale/read-only/no-adapter/
  adapter-error no mutation, discovery 401/network/SSE errors surface redacted
  diagnostics with no token/userinfo/secret leak, fixture attach behavior.
- Add the new check to `logic-go/test.sh` and a short README note if helpful.

## Acceptance

- `node logic-go/opencode-session-scope-check.mjs` PASS.
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test` ALL
  PASS (including existing stages; report stage count).
- `node m4/check.mjs --with-real` PASS if available/quick; at
  minimum mock m4/unified checks covering opencode adapter remain PASS.
- Canonical v0 `.state/.frame/.trace` parity unchanged; no token/secret leak.
- Report branch, commit hash, exact commands/results, protocol/tests updated,
  and residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-008"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-008-opencode-scope "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or logic-go + test/doc commits if ordered
  clearly); report branch, hash, tests/results, protocol notes, and risks.
