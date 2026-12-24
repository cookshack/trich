# M6-T11 — Opencode HTTP/SSE adapter resilience edge check + fixes

Status: done
Owner: agent
Depends on: M6-T1 (same opencode_http.go; must merge first)

## Goal

Harden the live HTTP/SSE adapter beyond happy path: 401/500/malformed JSON,
partial/multiline SSE, reconnect/retry/duplicate session.created, history
ordering, multi-field question/form 404, answer payload shapes; ensure
structured errors, no seq mutation/secret leak, and real local opencode smoke
still passes.

## File ownership

Edit only `logic-go/opencode_http.go` (minimal fixes; opencode.go only if needed
for shared adapter types and reported), new `logic-go/opencode-http-edge-check.mjs`,
this card. Do not edit other Go files/host/m4/m5/test.sh/PROTOCOL/ledger/status/
readme. Dependencies: M6-T1 merged first.

## Acceptance

New check (stdlib Node mock HTTP server + real service): covers auth failure,
500/malformed JSON, partial/multiline SSE chunks, reconnect/backoff/retry,
duplicate session.created de-dupe, history ordering/reload errors, form 404,
question multi-field answer payload, no adapter error leaks token/password,
no mutation on failed ops; `node --check` + check PASS; `node
m4/check.mjs --with-real` PASS. Report commit, commands/results,
bugs fixed, limitations.

## Evidence

Branch: `agent/trich-m6t11`
Implementation commit: `709af0cbb90e7b8844f81d62d9e937da981e9e62`
(worktree `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m6t11`).
No `opencode.go`, host, m4/m5, test.sh, protocol, ledger/status/decisions,
README, or Electron files changed.

Files changed:
- `logic-go/opencode_http.go`
- `logic-go/opencode-http-edge-check.mjs` (new)
- `tasks/M6-T11-opencode-http-edge.md` (this evidence)

Bugs fixed (minimal, adapter-local):
- SSE reconnect backoff exceeded the 10s cap (500ms doubling reached 16s);
  capped at 10s and escalated backoff for a stream that returns 200 then closes
  without sending any line, while a live stream resets to 500ms.
- Non-2xx SSE reconnect attempts closed the body without draining it; now
  drains a bounded body before close.
- `doJSON` ignored response body read errors (a truncated read could succeed as
  empty JSON) and accepted JSON `null` as an empty object; now returns
  `opencode response read failed` / `opencode invalid JSON response: expected
  object`.
- HTTP error text could leak a credential echoed in an error body or URL
  userinfo; adapter now collects env/auth-header/decoded Basic/URL userinfo
  redaction terms at construction and scrubs them from all request/non-2xx/JSON
  error messages (never logs them).
- Discovery replay was not de-duplicated: duplicate incident entries in
  `GET /api/session` (and duplicate restore refs) replayed `session.created`
  and history loads twice; now seen-ID de-dupe keeps one discovery pass.
- Verified existing SSE partial/multiline/chunked parsing, malformed-event
  recovery, reconnect, session.created view de-dupe, history sort/error
  tolerance, form/question 404 handling, and multi-field question
  `{"answers":[[...],...]}` payload shape; no shared `opencode.go` fix needed.

Verification commands/results (from worktree, `PATH=/home/matt/tools/m2/go/bin:$PATH`):
- `make -C logic-go build` -> PASS
- `node --check logic-go/opencode-http-edge-check.mjs` -> PASS
- `node logic-go/opencode-http-edge-check.mjs logic-go/.build/trich-service`
  -> PASS all M6-T11 live HTTP/SSE adapter edge checks (auth 401 + SSE retry
  backoff; 500/malformed/null JSON; partial/multiline/chunked SSE with split
  UTF-8 + malformed recovery; duplicate session.created de-dupe; reconnect
  after stream drop; history ordering/errors; form/question GET/POST 404;
  multi-field array answer payload; permission/form/question/create/prompt/
  interrupt adapter_error with no seq/view/state mutation; secret non-leak in
  errors/responses/logs/state/restore).
- `make -C logic-go test` -> PASS all 24 stages.
- `node m4/check.mjs --with-real` -> PASS combined headless
  Weston, mock HTTP/SSE adapter, metrics, and real opencode 2.4.4 smoke
  (including async HTTP reattach/history/restore and secret non-leak).

Limitations:
- Question v2 endpoints remain best-effort against a mock HTTP server; the
  live opencode 2.4.4 smoke exercises forms (the real-v2 question form path),
  not question.v2 endpoint shapes.
- SSE parsing still treats an unterminated complete JSON event at EOF as an
  event (lenient; malformed trailing JSON is dropped), and non-2xx SSE status
  retries indefinitely with capped backoff rather than surfacing an attention
  error.
- Error-body truncation remains byte-based (200/160/120 bytes), matching prior
  behavior; redaction runs before truncation.
