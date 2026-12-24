# M6-T16 — Opencode adapter event fidelity: info-only updates, option values, reattach settle/metadata

Status: done
Owner: agent

## Goal

Close adapter translation gaps reported by M6-T10/M6-T7 audit while preserving
canonical v0 contracts and existing fixture behavior:

- `session.renamed`/`session.updated` with only `data.info.id`/`info.title`
  update the existing session instead of creating an empty-session view; keep
  top-level `sessionID`/`title` behavior and duplicate-event stability.
- `question.v2.asked` preserves option `value` (fallback label when omitted) in
  translated `options[].value`, with label/description/custom/multiple intact;
  verify form translation and answer payload shape compatibility.
- Reattach: a restored external view should not report `reattach:"attached"`
  after just the first replayed event before replay has settled; make the
  attached transition deterministic at replay completion (`__reattach.done` /
  timeout/error paths) while keeping fixture/HTTP replay and M3-T5 restore
  first-frame semantics.
- Permission safe metadata: ensure live permission events keep safe metadata
  and restore roundtrip remains consistent with M6-T7 bounded sanitizer
  (no token/password/URL/secret leaks; duplicate `callID` handling documented).
- Add deterministic `logic-go/opencode-event-fidelity-check.mjs` (stdlib Node,
  service binary arg) covering those cases, read-only denial/no mutation,
  canonical `.state`/`.frame` stability, and secret non-leak.

## File ownership

Edit only `logic-go/opencode.go` (and `restore.go` only if reattach
settle or metadata roundtrip strictly requires it, reported), new
`logic-go/opencode-event-fidelity-check.mjs`, this card. Do not edit
`opencode_http.go` (M6-T11 same adapter; report if HTTP needs a follow-up),
host/m4/m5/test.sh/PROTOCOL/ledger/status/readme. Lead integrates.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; existing `restore-check.mjs`, `restore-state-check.mjs`,
`m6/fixture-edge-check.mjs`, `hardening-check.mjs` and full `make -C
trich test` PASS (all existing stages). Report branch/commits,
commands/results, behavior changes, limitations.

## Evidence (2026-12-20, worker branch `agent/trich-m6t16`)

Implementation commit: `94995117c` (`M6-T16: opencode event fidelity for
info-only updates, option values, reattach settle, permission metadata`).
Evidence commit appends this section only.

Files changed:
- `logic-go/opencode.go`:
  - `session.renamed` / `session.updated` derive the target session from
    `data.info.id` when top-level `sessionID`/`sessionId` is absent, before
    lookup, so info-only updates rename the existing session instead of
    creating an empty-session view. Top-level `sessionID`/`title` still win
    over `data.info.id`/`info.title`; events with no resolvable id are ignored
    (no empty view); duplicate events are no-ops.
  - `question.v2.asked` options preserve explicit `value`, falling back to
    `label` when omitted, with label/description/custom/multiple intact.
    `form.created` option translation is unchanged and still preserves
    explicit values, custom/multiple fields and answer payload shape.
  - Removed first-event `markReattachAttached` in `applyOpenCodeEvent`;
    pending restored views stay `pending` through replay and settle only on
    `__reattach.done` (attached/known) or timeout/error controls.
  - Live `permission.asked`/`permission.v2.asked` metadata now runs through the
    existing M6-T7 bounded `sanitizeRestoreMetadata` (same depth/key/value
    bounds, secret/credential/URL pruning), so live views/frames/logs match
    restore safety. `metadata.callID` is retained alongside top-level `call_id`
    as a documented duplicate for M6-T10 fixture compatibility; restore save
    still strips it (M6-T7 sanitizer unchanged), and unsafe URL-like `callID`
    values are dropped from both `call_id` and metadata. Multiple pending
    permissions with the same `callID` remain distinct by request `id`; a
    duplicate request `id` is ignored (existing behavior).
  - Restored HTTP/SSE adapter startup routed through
    `startRestoredHTTPAdapter` so discovery replay completes before live SSE;
    see `restore.go` note.
- `logic-go/restore.go` (strictly required for reattach settle and
  replay filtering; reported):
  - `openCodeEventSessionID` also resolves `data.info.id` for
    `session.renamed`/`session.updated`, so reattach filtering does not drop
    info-only updates for restored sessions.
  - `startRestoredHTTPAdapter` wraps HTTP restore replay (without editing
    `opencode_http.go`): runs `discover()` to completion, queues
    `__reattach.done` with discovered restored session ids after replayed
    events, then starts live SSE. Unreachable HTTP emits no events and takes
    the existing timeout path; a reachable server with SSE but no REST
    discovery endpoints uses a degraded fallback settling on the first live
    event for a restored session.
- `logic-go/opencode-event-fidelity-check.mjs` (new stdlib Node
  check, service binary arg): info-only rename/update/precedence/duplicate,
  option `value` + label fallback/custom/multiple/form fields and answer
  payload echo, live+restore permission metadata sanitizer/duplicate callID/
  unsafe URL callID/no secret leak, reattach first-frame pending, pending
  during replayed events then attached only on settled `__reattach.done`
  snapshot, fixture error path and HTTP timeout path (never attached),
  read-only denial/no mutation, canonical `.state`/`.frame` stability +
  contract checks.

Commands run in this worktree (all PASS):

```
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
node logic-go/opencode-event-fidelity-check.mjs logic-go/.build/trich-service
# PASS read-only denial/no mutation; info-only/option/permission/answer;
#      live+restore permission metadata/no secrets; reattach pending during
#      replay then attached at settle; error/timeout paths; canonical
#      .state/.frame stability
node m6/fixture-edge-check.mjs logic-go/.build/trich-service
node logic-go/restore-state-check.mjs logic-go/.build/trich-service
node logic-go/restore-check.mjs logic-go/.build/trich-service
# first-frame/layout/reattach/HTTP mock/metrics PASS
node logic-go/hardening-check.mjs logic-go/.build/trich-service
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test
# PASS all 28 existing stages
node m4/check.mjs --with-real
# combined phases 1-4, mock HTTP/SSE, metrics, real-smoke PASS
```

Limitations / notes:
- `opencode_http.go` was not edited. Its restored path now relies on the
  `restore.go` wrapper; if the HTTP adapter later grows a native reattach
  completion hook, `startRestoredHTTPAdapter` can be simplified. The fallback
  for a reachable SSE-only server with failed REST discovery attaches on the
  first live event (no replay/settle boundary exists there).
- `form.created` option values remain explicit-only (no label fallback added);
  the task required the fallback for `question.v2.asked` and the new check
  verifies form explicit values/custom/multiple/answers stay compatible.
- Answer payload shape (documented in the new check): `code-question` `answer`
  is an object keyed by question field `key` (header, fallback ordinal) with
  scalar or array values for multi-select; the fixture echoes the object and
  the HTTP adapter maps it to ordered `answers: [[...], ...]` arrays for
  `/question/<id>/reply` (cancel rejects).
- The new check is standalone; `test.sh` was not edited per file scope (lead
  can add it as a stage).
