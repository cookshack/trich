# M6-T1 — Native Code session creation op (service + adapter + tests)

Status: done
Owner: agent

## Goal

Let the native context service start a new Code session in its workspace (and
focus it) instead of only showing sessions that already exist from fixture/HTTP
discovery. Code truth remains opencode v2 API/SSE (D19); this is the missing
native agent-workspace entry point. Add a new edit-role `code-session` op with
`action:"create"` and support in fixture + HTTP adapters, with deterministic
tests and real local opencode v2.4.4 coverage where provider auth is not needed.

## File ownership

Edit only:
- `logic-go/opencode.go` (adapter interface + fixture adapter)
- `logic-go/opencode_http.go` (POST /api/session support)
- `logic-go/view_ops.go` / `service.go` / `views.go` (op routing/handler/focus as needed)
- `logic-go/attention.go` only if attention/focus integration requires it
- new `logic-go/code-session-check.mjs`
- this card (append Evidence only)

Do not edit `dir.go`, `dir_watch.go`, `restore.go` (unless strictly needed for additive compatibility and reported), `host-wayland/`, `m4/`, `m5/`, `logic-go/test.sh`, PROTOCOL.md, LEDGER/STATUS/DECISIONS/READMEs; lead integrates test stage/docs.

## Interface contract

- New op `code-session` (edit role, `base_seq` precondition, included in op role
  checks/capabilities as appropriate; reserved roles unchanged). Fields:
  `action` optional default `"create"`; optional `title` non-empty string
  (bounded, default e.g. `"Code: New session"`); optional `agent` non-empty
  string (bounded, passed to adapter; default sensible e.g. `"build"`);
  optional `parent` maybe rejected/unsupported unless implemented consistently.
- On no adapter configured: structured `code_unavailable` no mutation.
  On adapter failure: existing `adapter_error` shape, no view/seq mutation.
- `action:"create"` calls adapter `CreateSession` (add method to
  `openCodeAdapter`; new `adapterResult` action `session.create`, `SessionID`,
  optional Title field additive):
  * HTTP adapter: `POST /api/session` with JSON
    `{"location":{"directory": workRoot}, "title": title, "agent": agent}`
    (matches `m4/real-smoke.mjs`/opencode v2.4.4 shape); parse
    `data.id` (and title/agent best-effort), non-200 or malformed response is
    an error; auth header reused; never log token/password.
  * Fixture adapter: deterministic new session id(s) (e.g. `ses_created_1`,
    counter increments per call), no dependence on hot fixture events; `calls`
    count increments; result reflects session id/title.
- Service on success: create/adopt an external main Code view for the returned
  session id (ensure external record exists with lane main, title/agent), focus
  it in the active pane (activate tab/push history same as focus/attention),
  bump `seq` exactly once, publish update with audit, and response includes
  `ok`, `seq`, `view`, `view_id`, `focus`, `session_id`, `title`, `adapter`
  (and `created:true` if helpful). No duplicate view if SSE `session.created`
  arrives for the same id.
- Focused/current Code view must not be required; the new view becomes the
  focused view (host can immediately prompt it). Read-only clients denied.
  Canonical `.state`/`.frame` unchanged (Code views are external-stream JSON
  only). Restore-save should naturally include the new session ref; verify.

## Acceptance / evidence

New `logic-go/code-session-check.mjs` (stdlib Node, temp workspace/runtime,
accepts service binary arg) covering:
- fixture adapter: create with defaults/title/agent -> new view focused, seq+1,
  response fields, second create new id, view/domain session appears; no
  duplicate on fixture event; canonical `.state`/`.frame` unchanged.
- mock opencode v2 HTTP server (start local node HTTP server in script) with
  Basic auth: POST `/api/session` body asserts location directory=work, title,
  agent; response `{data:{id,title}}`; view created/focused and prompt/action
  works; HTTP 401/500/malformed response rejects with `adapter_error`, no
  view/seq change, secret not leaked; bearer/basic auth header forwarded.
- read-only role denied (`role_error`), missing adapter `code_unavailable`,
  stale base_seq conflict no mutation, invalid/missing/oversized title/agent
  rejected no mutation.
- optional: run real local `opencode serve` v2.4.4 via existing
  `m4/opencode-launch.mjs` helper from a small section or document that
  `m4/real-smoke.mjs` still passes (no provider auth needed for create).
- `make -C logic-go test` all existing 16 stages PASS
  (`PATH=/home/matt/tools/m2/go/bin:$PATH`), and `m4/check.mjs --with-real` PASS.
Report commit hash, exact commands/results, files changed, limitations.

## Evidence

Status: implemented and verified (M6-T1).

Files changed:
- `logic-go/opencode.go` — `openCodeAdapter.CreateSession(title, agent)`;
  additive `adapterResult.Title`; fixture adapter deterministic `ses_created_<calls>`
  with `calls++` and title/agent defaults.
- `logic-go/opencode_http.go` — HTTP adapter `CreateSession`:
  `POST /api/session` with `{"location":{"directory":workRoot},"title":title,"agent":agent}`,
  strict `data.id` parse, best-effort `data.title`, existing auth header and no secret logging.
- `logic-go/service.go` — `code-session` added to edit role matrix and
  dispatch, `code-session` capability advertised in hello (reserved roles unchanged).
- `logic-go/view_ops.go` — `code-session` handler (default action
  `create`, `base_seq` precondition, optional bounded non-empty title/agent with
  defaults `"New session"`/`"build"` -> view title `"Code: New session"`; parent
  rejected; invalid -> `invalid_request`, no adapter -> `code_unavailable`,
  adapter failure/empty id -> `adapter_error`, no mutation). On success adopts/
  creates external main `code-session` view, activates tab/pushes history in
  active pane, bumps `seq` once, publishes update, returns `ok/seq/view/view_id/
  focus/session_id/title/agent/adapter/action/created`.
- new `logic-go/code-session-check.mjs`.
- this card (Evidence only).
- `dir.go`/`dir_watch.go`/`restore.go`/`m4`/`test.sh`/PROTOCOL/READMEs untouched.

Commands / results (worktree branch `agent/trich-m6t1`):
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build` PASS.
- `node logic-go/code-session-check.mjs logic-go/.build/trich-service`
  PASS all sections: fixture create defaults/title/agent/2nd/focus/prompt/restore/
  state-frame; fixture adopt existing session (no duplicate view); validation/
  oversized/stale base_seq no mutation; no-adapter `code_unavailable` + read-only
  denied; mock HTTP create/auth/prompt/SSE dedupe/failures/restore/secret non-leak;
  bearer auth forwarding.
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test` PASS
  all 17 stages (test stage for new script intentionally not added per card).
- `PATH=/home/matt/tools/m2/go/bin:$PATH node m4/check.mjs --with-real`
  PASS including real-smoke opencode v2.4.4 server and combined Weston phases.
- Extra ad-hoc real local `opencode serve` v2.4.4 check using
  `m4/opencode-launch.mjs`: new `code-session` op created a session, focused its
  view, and prompted it via focused view (`m6t1-real-create: PASS opencode 2.4.4
  session=... view=view-0 focused prompt=...`); password/auth not leaked.
- `gofmt -l` clean on edited Go files; `git status` only files above.

Limitations/notes:
- Read-only denial uses the existing protocol code `capability_denied`
  (`role:"read-only", op:"code-session"`), not a `role_error` code (none exists
  in the protocol).
- Title bound 256 bytes, agent bound 64 bytes, non-empty/non-control characters;
  omitted/null fields use defaults, explicit empty/whitespace/non-string/oversized
  fields reject `invalid_request`; `parent` is rejected as unsupported.
- Default session title is `"New session"` so the view title becomes
  `"Code: New session"` (avoids `"Code: Code: ..."`).
- Real-server coverage without provider auth validates session create/focus/prompt;
  model-driven tool/diff events remain covered by fixture/mock checks.
