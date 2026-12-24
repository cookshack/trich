# 016 — Code agent/model selection and status

Status: done — merged on main as `1b6c82b82`.
Priority: p1
Area: Code cockpit / opencode adapter
Verified against: main `4d9639c12` (2026-12-21)
Touches: `logic-go/{opencode.go,opencode_http.go,view_ops.go,service.go,restore.go,PROTOCOL.md,test.sh,*check.mjs,*_test.go}`;
`host-wayland/{service-client.c,service-client.h,wayland-host.c,test-headless.sh,test-keys.sh,README.md}`.
Conflicts: logic-go `service.go`/`view_ops.go` serialize with 011/012; host
`wayland-host.c` serialize with all host cards; any protocol addition must be
additive and coordinated with the lead; no canonical `.state`/`.frame`/`.trace`
changes; don't edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

Native Code sessions are created with a hardcoded or prompt-supplied agent only:
host `code-new`/`code-new` script sends `"agent":"build"`, and
`logic-go/view_ops.go` `code-session create` reads `agent` with default
`"build"` and passes it to `adapter.CreateSession(title, agent)`. The
`openCodeAdapter` interface has no switch or catalog methods; `opencode.go`
keeps `externalViewState.Agent` (from create/session info/events) but has no
model/provider/variant state; `opencode_http.go` calls only create/attach/prompt/
interrupt/permission/question/man requests. The host has no current
model/agent display or selection commands; only the session picker/list logs
show `agent`.

Electron Bred's Code oracle (`ext/code/code.mjs`) supports:
- agents: `build`/`planner` defaults, keys `b`/`p` in code mode, commands
  `set agent`, `toggle code agent`, `set agent build`, `set agent planner`;
  `b`/`p` update `code.agent` and call `session.switchAgent`.
- models: command `set code model`, provider → model → variant chooser using
  `client.model.list`/`provider.list`; `send` verifies variant availability and
  calls `session.switchAgent` + `session.switchModel` before prompting;
  selection is reflected in the prompt/status/model footer.

Opencode v2 endpoints (verified in `ext/code/lib/opencode/promise/generated/`
and `/home/matt/src/opencode/packages/client`):
- `GET /api/agent?location[directory]=...` → `{ location, data: [AgentInfo] }`
  (`id`, `name`, `mode`, `hidden`, optional `model`/`description`/...).
- `GET /api/model?location[directory]=...` → `{ location, data: [ModelInfo] }`
  (`id`, `modelID`, `providerID`, `name`, `variants`, `limit`, `status`,
  `enabled`, ...). `GET /api/model/default` also exists.
- `POST /api/session/<id>/agent` body `{ agent: "<id>" }` → 204.
- `POST /api/session/<id>/model` body `{ model: { id, providerID, variant? } }`
  → 204. Note the field is `id` in `ModelRef`, while `ModelInfo` exposes both
  `id` and `modelID`; verify with mock-server shape.
- Events: `session.agent.selected` data `{sessionID, agent, previous?}` and
  `session.model.selected` data `{sessionID, model: {id, providerID, variant?}, previous?}`.
- Errors: 400/401/404 for bad id/session; model catalog may be 503/unavailable.

## Requirements

- Adapter/service (`logic-go`):
  - Extend `openCodeAdapter` additively with catalog and switch operations
    (names worker chooses, e.g. `ListAgents`, `ListModels`, `SwitchAgent`,
    `SwitchModel`). Update all implementations (`fixtureAdapter`,
    `httpOpenCodeAdapter`, any test/mock adapters) and make fixtures
    deterministic/offline-testable.
  - HTTP adapter: implement exact v2 GET/POST paths above with existing
    context/timeout/auth/redaction/confinement behavior; bound catalog
    response size/count (e.g. cap agents/models and strings); keep credentials
    and raw error bodies out of logs; surface structured errors.
  - Track per-session agent/model/provider/variant in `externalViewState`
    (view JSON additive safe fields such as `agent`, `model`, `provider`,
    `variant`; preserve existing `agent` semantics). Handle
    `session.agent.selected`/`session.model.selected` events by updating state
    and publishing a state update; accept `agent`/`model` from attach/session
    info/history where present; keep restore/reattach backwards-compatible
    when fields are absent. Do not persist secrets; update `PROTOCOL.md`
    additively if request/view shapes change.
  - Add validated service/window operations for catalogs and switching (for
    example additive `code-config` op or `code-session` actions; keep old
    `code-session` create/close/attach behavior and tests passing). Selection
    on an active session sends switchAgent/switchModel; new session creation
    can use the chosen agent (and optionally model after create/switch);
    unknown/no-session/adapter-unavailable/model-unavailable must yield
    structured no-op/error with no state corruption. Keep `code-session create`
    default `agent:"build"` for existing tests.
  - Fixture adapter and Go/mock-server tests: catalog listing, switch calls
    recorded/emitted, event/gap state updates, errors/503/timeouts, bounds,
    auth/redaction, restore compatibility, no `.state`/`.frame`/`.trace`
    contract changes. Keep existing `opencode-session-scope-check.mjs`,
    `opencode-http-edge-check.mjs`, `code-*` checks green.
- Host UI (`host-wayland`):
  - Display the active session's agent/model (and variant if set) in the Code
    status line/modeline and `service_external`/status logs additively; missing
    fields show safe defaults and never leak secrets/paths.
  - Add command-registry entries (A-x execute, `C-h k` describe-key, profile
    bindings, script hooks) matching Electron names/semantics where practical:
    `set agent build`, `set agent planner`, `toggle code agent`, `set agent`
    (chooser), `set code model` (provider/model/variant chooser).
  - Focused Code keys: bind `b`/`p` to build/planner agent where free and safe
    (preserve existing permission/question/row/navigation/scroll keys; `a`/`n`
    remain permission decisions). Offer a bounded picker/prompt for agent/model/
    variant using existing prompt/overlay patterns; model picker reads bounded
    catalog from service, handles large lists/scroll, `Escape`/`C-g` cancel,
    and keeps selected/current markers clear. Model/variant switching must not
    block prompt submission incorrectly or lose history; show errors around
    unsupported variant/model.
  - `code-new`/new session: preserve default build and existing tests; allow
    chosen agent/model where selected by command/option (document exact flow,
    e.g. host remembers selected defaults for new sessions or service applies
    chosen agent/model on create). Do not silently switch unrelated sessions
    or subagent lanes; target the focused/active Code session and report
    no-session/no-adapter structured no-op.
  - Host tests (`test-headless.sh`, `test-keys.sh`, script): commands/keys
    build↔planner toggle, agent/model picker selection/cancel/errors, requests
    with correct `switchAgent`/`switchModel` payload, status/PPM change,
    session isolation, default create unchanged, permission keys unaffected,
    no token leaks. Add deterministic script hooks (e.g. `code-config
    list|agent|model ...` probe/actions) for headless tests if needed.
- Preserve existing Code session create/attach/import, row selection, prompt/
  steer, permission/question, attention, and event fidelity behavior.

## Acceptance

- `cd logic-go && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 go test ./...`
  and `logic-go/test.sh` (at least the relevant checks if a full run
  is very long) pass; mock HTTP server coverage proves endpoint paths/bodies/
  auth/redaction/errors and selected events.
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh` and `test-keys.sh`).
- Report branch, commit hash, commands/results, request/log/PPM evidence, and
  any real opencode-server validation blocked on host credentials/container.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-016"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-016-code-agents "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
