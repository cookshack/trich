# M3-T1 — Headless Go context service + forward-compatible protocol envelope

Status: done
Owner: agent

## Goal

Turn the Go logic layer into the per-context headless-capable service that owns
buffers/undo/prompt/event state, and reserve the forward-compatible JSONL
protocol envelope before host/agent clients embed assumptions. Keep the
existing M2-T0 protocol/scenario behavior and canonical v0 contracts stable.

## Context / decisions

Read `DECISIONS.md` D16/D17, `VISION.md`, `LEDGER.md`, `logic-go/README.md`,
`slice/README.md`, `m2/README.md`, and `m2/bakeoff.mjs`.
- Go is the logic layer (D16); the existing C slice stays as baseline/reference.
- The context service owns state independently of any Wayland window. Host and
  agents are clients; window close/restart must not destroy the context.
- No socket/token/container work yet in this task; this is the stdio protocol
  and headless service state machine that M3-T2/M3-T3 build on.

## Deliverables (files ONLY under `logic-go/`)

- Extend the Go backend with a headless context service mode (stdio; preserve
  existing `run ...` and legacy `--protocol stdio` M2-T0 behavior so
  `logic-go/test.sh` and `m2/bakeoff.mjs` still pass).
- Protocol v1 envelope over JSONL:
  - `hello` negotiation: protocol/version + capabilities + context id/role;
    report current `seq`; reject unsupported versions cleanly; accept legacy
    M2-T0 requests as v0 mode (or a documented compatibility flag) during
    transition.
  - Request `id` echoed on responses/errors; responses/events clearly typed or
    otherwise unambiguous when subscriptions interleave with request replies.
  - Per-context monotonic `seq` (mutation revision) on state/view snapshots and
    events; increments on every applied mutation; deterministic across clients.
  - Optional `source`/`actor` (`key`, `window`, `agent:<session>`, `test`)
    accepted as untrusted audit metadata (validated/sanitized; never used for
    authorization, kept out of canonical `.state`/`.frame`/`.trace`).
  - Structured `view` snapshot/update payload for the host renderer (visible
    buffer text/rows, point, prompt, echo, modified, viewport/scroll/cursor
    info as needed) alongside/in addition to canonical `state`/`frame` text;
    one source of truth in the service. Reserve fields/ops for window resize,
    set-point, scroll, attach/detach and context lifecycle/quit; implement only
    what the headless service/tests need now and document reserved ones.
  - Edit preconditions: mutating ops accept `base_seq`; service checks/applies
    atomically in its serialized event loop; stale `base_seq` returns a
    structured conflict with current `seq` + current view/state and changes
    nothing. Reserve proposal path/role without necessarily implementing it.
  - `subscribe` with `since_seq`, coalesced updates: initial/latest snapshot at
    current seq (or coalesced events), bounded per-subscriber queues; a slow
    subscriber must never block the editor (drop-old/coalesce/disconnect
    policy documented and tested).
- Tests/scripts under `logic-go/` proving: hello/version negotiation, id echo,
  seq monotonicity, base_seq conflict no-op, subscribe since_seq/coalescing,
  slow-subscriber nonblocking, source/actor audit, legacy v0 compatibility,
  and canonical `.state`/`.frame` byte-identical to C baseline on existing
  scenarios/protocol sessions. Update `logic-go/README.md` (and/or a
  `PROTOCOL.md` under logic-go/) with the envelope spec and compatibility
  notes.

## Acceptance

- `make -C logic-go test` (and existing M2-T1 harness C-vs-Go
  checks) pass; new protocol/envelope tests pass with a transcript showing
  hello/id/seq/conflict/subscribe.
- No changes to canonical v0 `.state`/`.frame`/`.trace` bytes or contracts;
  no socket/auth/container/host edits; C baseline untouched.
- Commit on task branch with `M3-T1` in message; report commit/files,
  commands/results, protocol transcript, timings, and limitations.
