# M7-T7 — HTTP/SSE adapter native reattach replay completion boundary

Status: done
Owner: agent

## Goal

M6-T16 left restored HTTP reattach settling through a `restore.go` wrapper and
noted degraded SSE-only fallback can attach on first live event without a
replay boundary. Move/add a native HTTP adapter reattach completion boundary so
attached transitions happen only after discovery/history replay completes (or
explicit timeout/error), including degraded SSE fallback semantics, without
changing real local opencode smoke.

## File ownership

Edit only `logic-go/{opencode_http.go,restore.go}` as strictly
needed, `logic-go/opencode-event-fidelity-check.mjs` (extend if
needed), append Evidence card only. Do not edit opencode.go unless strictly
required and reported; do not edit host/m4/m5/test.sh/PROTOCOL/ledger/status/
decisions/READMEs; lead integrates. Runs concurrently with host M7-T5 and Dir
M7-T6.

## Requirements

- Add a clean adapter-level reattach completion/settle signal or hook used by
  restore/reattach rather than relying solely on wrapper timing; ensure
  restored views stay `reattach:"pending"` through discovery/replay and
  transition to `attached` only when replay completes; timeout/error paths
  never attach.
- Degraded SSE-only fallback (server reachable, discovery failed / no replay
  boundary): define deterministic behavior; do not prematurely mark attached on
  first unrelated live event; document and test.
- Preserve HTTP auth/backoff/redaction/dedupe behaviors (M6-T11), fixture
  behavior (M6-T16/T22), restored first-frame nonblocking semantics, and real
  `opencode v2.4.4` smoke.
- Extend checks (new or fidelity check) with mock HTTP/SSE cases: discovery
  delayed/fails, history ordering/completion, degraded SSE fallback, timeout,
  error no attached, secret non-leak, canonical state/frame unchanged.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
extended checks PASS; `node m4/check.mjs --with-real` PASS; full
`make -C logic-go test` (33 stages) PASS. Report branch/commits,
commands/results, behavior changes, limitations.

## Evidence (2026-12-20, worker branch `agent/trich-m7t7`)

Implementation commit: `11818a5c8` (`M7-T7: native HTTP reattach replay
completion and degraded settle boundary`). Evidence commit appends this section
only.

Files changed:
- `logic-go/opencode_http.go`:
  - Added adapter-level restored reattach API `StartRestored(sessions, emit,
    settle)` plus a `reattachSettle` hook. The adapter now owns restored
    discovery/replay and its completion boundary instead of `restore.go`
    wrapping emit/discover timing.
  - `discoverRestored` replays each restored session in deterministic order
    (session metadata, ordered history, permissions, forms, questions) and
    records a session as known only after the full replay pass returns. After
    replay completes for at least one restored session, the adapter emits
    `__reattach.done {known:[...]}` through the settle hook and only then
    starts live SSE. Pending restored views stay `pending` throughout delayed
    discovery and history replay; absent/missing sessions settle to error via
    the existing `__reattach.done` semantics, never attached.
  - Degraded SSE-only fallback (discovery failed for every restored session)
    is deterministic: after SSE connects, only a live event naming a specific
    pending restored session emits `__reattach.live {sessionID}` and settles
    that session. Unrelated events (`server.connected`, other session ids,
    unknown event types) do not settle any pending view, and remaining
    restored sessions stay pending until their own live event or timeout
    error. Timeout/error paths never attach (late live events cannot attach an
    errored view).
  - Fresh attach `Start`/`discover` behavior, HTTP auth via token-env, SSE
    retry/backoff, error redaction, discovery dedupe, and fixture adapter paths
    are unchanged.
- `logic-go/restore.go`:
  - `startRestoredHTTPAdapter` is now a thin bridge calling
    `h.StartRestored(restored, emit, settle)` with `s.queueExternalEvent` as
    the settle hook; the wrapper no longer wraps emit, runs discover, or
    starts SSE itself.
  - `handleReattachControl` handles `__reattach.live` by attaching only the
    named pending restored session (other pending views stay pending), while
    existing `__reattach.done` / `__reattach.timeout` semantics are preserved.
- `logic-go/opencode-event-fidelity-check.mjs`:
  - Added stdlib Node mock HTTP/SSE server coverage: delayed discovery gate
    with pending first frame and no SSE until replay completion, ordered
    history/tie-break replay while still pending through held permission loads,
    attach only after replay loads complete, history query order/limit and auth
    header check, failed discovery degraded fallback (unrelated live events do
    not settle; per-session related live events settle only that session),
    failed-discovery timeout error and late-event non-attach, partial
    discovery error (`not available on reattach`) non-attach, secret redaction
    in an echoed HTTP 500 error (`[redacted]`, no token/password/basic leaks),
    and canonical `.state`/`.frame` + restore-file stability across each case.
- `tasks/M7-T7-http-reattach-settle-hook.md`: appended this
  Evidence card only.

Verification run in this worktree (`PATH=/home/matt/tools/m2/go/bin:$PATH`):
- `make -C logic-go build` PASS.
- `node logic-go/opencode-event-fidelity-check.mjs logic-go/.build/trich-service`
  PASS all sections (fixture fidelity/error/timeout + new mock HTTP delayed
  discovery/history/degraded/timeout/partial/redaction/state-frame).
- `node logic-go/opencode-http-edge-check.mjs logic-go/.build/trich-service`
  PASS M6-T11 auth 401 retry/backoff, 500/partial-multiline/dedupe/reconnect/
  history, forms/questions/permission adapter_error/secret non-leak.
- `node logic-go/restore-check.mjs logic-go/.build/trich-service`
  PASS first-frame/layout/reattach/steer/edit/roles, unreachable/missing error
  attention, HTTP/SSE mock reattach + steering, isolation, metrics.
- `node m4/check.mjs --with-real` PASS combined headless Weston
  phases 1-4, mock opencode v2 HTTP/SSE adapter, metrics, and `real-smoke`
  against real `opencode v2.4.4` (auth, fresh/live discovery, prompt/steer/
  interrupt, question reply/cancel, permission preflight/answer, restore
  first-frame pending, async HTTP reattach/history, usable after attach,
  secret non-leak).
- `make -C logic-go test` PASS all 33 stages (including [13]
  restore-check, [28] opencode-http-edge-check, [31]
  opencode-event-fidelity-check, [32] restore-row-check, [33] query-replace).

Limitations / notes:
- `logic-go/opencode.go` was not edited per scope. Its comment in
  `configureAdapter` still says the HTTP adapter has no reattach control hook;
  behavior now goes through `startRestoredHTTPAdapter` -> `StartRestored`.
- Degraded SSE-only fallback intentionally has no replay boundary: discovery
  failed for every restored session, so settlement is defined per restored
  session on a live event naming that session (never on unrelated events, and
  never after timeout/error). This preserves the existing restore-check mock
  HTTP/SSE server that exposes SSE without REST discovery endpoints.
- `test.sh` was not edited per scope; the extended fidelity check runs in the
  existing stage [31/33].
