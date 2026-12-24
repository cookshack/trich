# 012 — Input pipeline + seq policy: nonblocking typing/Dir input, no dropped window edits

Status: done — merged on main as `7da3b247d` (ordered nonblocking input queue + bounded conflict retry/rebased conflicts + bounded view-only conflict responses; 51/51 logic-go, 118-input-pipeline twice, launcher + full host check PASS)
Priority: p1
Area: input pipeline / service protocol
Verified against: main `e7c4e028f` (2026-12-21)
Touches: `host-wayland/` input/event-loop/service-client modules
(`wayland-host.c` before 002; `host_input.c`/`service-client.c`/event-loop
module after 002), host tests/README; `logic-go/{service.go,socket.go,PROTOCOL.md}`
and new/extended checks + `logic-go/test.sh`/README if additive protocol/batch
or retry semantics change; `bin/trich*` only if launch/test
flags need updating.
Conflicts: host input files serialize with 010 and 011 host changes; logic-go
`service.go`/`socket.go` serialize with 011 and 025; do not edit
`DECISIONS.md`/`LEDGER.md`/`STATUS.md` (lead records the decision). If
protocol semantics change, propose the exact additive contract in the report
and `PROTOCOL.md`; do not weaken legacy v1 `base_seq` behavior for existing
clients.

## Goal

Stop the host blocking Wayland dispatch on every key/text/Dir round trip and
stop background `seq` bumps from silently dropping user input, while keeping
the service authoritative and all existing editing/undo/audit semantics.

## Current state (on main `fc3fa2530`)

- `host_send_apply_json()` (keys/text via `handle_key_event`,
  `host_apply_text_input`, `host_apply_key_seq`) sends an `apply` with the
  current view `seq` and immediately calls `host_pump_service(h,
  HOST_SERVICE_WAIT_MS, 1)` (wait idle). `host_send_apply_json_alloc()` (same
  for some commands/clipboard) does the same. The Wayland event loop cannot
  dispatch the next input/frame while blocked. It also does **not** retry a
  `conflict` response — a stale `base_seq` makes the key/text a no-op and is
  dropped (`service_client_last_ok` false, no retry).
- `host_send_window_request()` (Dir move/open, focus, pane/tab, Code ops, etc.)
  retries `conflict` up to 8 times but also blocks with `wait_idle=1`; only the
  scroll path has an async/coalescing pipeline (`host_scroll_async_*`,
  `host_scroll_flush`, `--async-scroll`). Typing and Dir movement do not.
- Service `applyMutation()` / `precondition()` / `parseBaseSeq()` /
  `respondConflict()` check `base_seq` atomically and return structured
  `conflict` with a fresh snapshot, no mutation/seq bump. Any seq change —
  Dir watcher publish, Code/agent edit, other subscriber update — between the
  host reading `v->seq` and sending the next event can make input stale.
  `respondConflict()` currently calls `makeSnapshot(nil)` **and**
  `ensureSnapshotText(&snap)`, then always includes full canonical `state` and
  `frame` alongside `view` — even for a windowed view-only host that never
  negotiated them. With retries/streaming this can materialize/transmit an
  entire large buffer's canonical text on every conflict; the host parser also
  parses it. Keep legacy conflict response shape for legacy clients, but bound
  the payload for `view-only-events`/windowed subscribers (omit state/frame or
  use the negotiated view representation) and test it.
- Host request/response tracking uses single global "last response" state
  (`service_client_last_ok`/`last_code`) and `host_pump_service(...,
  wait_idle=1)` waits until idle. Async/pipelined input needs request-id
  correlation/callbacks and an ordered outbound queue, not "last response"
  flags; define ordering barriers (e.g. save/quit/commands/prompts must apply
  after prior queued keys/text) and integration with the existing scroll async
  pipeline (`host_scroll_async_*`, `host_scroll_async_drain`), resize, and
  detach.
- Service loop is single/serialized; `socket.go` has bounded per-connection
  response writer queues; get/apply handlers run in the serialized loop.
  `makeSnapshot()` chooses windowed mode from `s.cur` (the last handled client),
  not the requesting/subscriber negotiation; with multiple clients this can
  build an extra view or wrong size view — coordinate the per-client view fix
  with 025.
- The 009 harness will provide baseline input→commit/frame, service RTT and
  long-Code-delta-stream background numbers; use it before/after.

## Requirements

- **Do not block wayland dispatch on input:** remove/avoid synchronous
  `wait_idle` waits on the interactive path for key/text/point/Dir/semantic
  requests. Keep an ordered host input queue/pipeline, dispatch Wayland
  events/frames while a service request is in flight, and send the next queued
  event only in an order that preserves semantics (or use an additive
  batched/ordered request with one atomic `base_seq` check if justified). Track
  responses by request id (not global last-response state), define outbound
  ordering/barriers for save/quit/commands/prompts/resize/scroll drain, and
  keep `--script` deterministic synchronous behavior and existing test
  log/contract expectations unchanged where possible; handle service
  disconnect/quit/close and outstanding requests cleanly.
- **No dropped window input from concurrent seq bumps:** make window-origin
  key/text/Dir moves survive watcher/agent/background updates. Safest minimal
  path: add conflict retry/rebase for `host_send_apply_json` (keys/text) and
  any other interactive apply path, matching `host_send_window_request`'s
  existing retry concept but correctly bounded/no-block; conflict is a no-op,
  so retry is safe and must not double-apply. Bound retries/backpressure and
  log additive conflict/retry evidence (avoid per-key log spam). Alternatively
  add an additive negotiated protocol capability if retry is insufficient.
  Define what a conflict caused by a concurrent **agent edit to the same
  buffer** means for window typing/Dir moves (rebase onto latest point/text
  vs structured no-op) with explicit tests and report the semantics for
  lead/owner approval. Preserve ordering, audit `source`/`actor`, seq
  monotonicity, and structured conflicts for non-window/stale clients; do not
  weaken legacy v1 `base_seq` semantics or canonical `.state/.frame/.trace`
  contracts.
- **Bound conflict responses:** for windowed/view-only subscribers, do not
  materialize/send full canonical state/frame on `conflict` (see current state
  above); keep legacy clients' conflict fields intact and add a test that a
  windowed host conflict payload stays bounded on a large file. Coordinate
  per-subscriber view selection with 025.
- **Coalesce/batch safely where it matters:** consecutive plain text/key
  events queued before a frame may be sent as one additively negotiated batch
  (or individually in one pipeline turn) to reduce round trips/view rebuilds.
  Preserve per-event semantics (point/mark/undo grouping, prompts/commands/
  modes, read-only/role checks, audit order, conflict atomicity — no partial
  batch application); if batching changes undo or canonical trace semantics,
  don't batch those events. Keep additive protocol negotiation/fallback so
  legacy host/service combinations still work.
- **Measure and keep service responsive:** report 009-style before/after
  input→commit/frame, service RTT, queue wait, conflict/retry counts, and
  typing/Dir-move correctness with watcher/agent updates active **and with a
  long Code transcript streaming deltas** (service CPU/updates can starve or
  conflict with input; 025 addresses snapshot rebuild/coalescing, 012 ensures
  input is not blocked/dropped because of it). If the serialized service loop
  stalls on long inline fs/view work (large dir open/readdir, snapshot build),
  measure and report whether it needs a 011/025/follow-up fix rather than
  hiding it. Also test `--async-scroll` integration/regression.
- Add tests covering: rapid key/text burst with concurrent watcher/agent seq
  bumps (no lost/duplicated/out-of-order chars, final buffer/point/undo/save
  correct), Dir move/select during seq churn, conflicts retried once/atomically
  with no double-apply, service disconnect/quit while queued input exists,
  legacy v1 and windowed v2 modes, prompts/commands and `--script`/`--send-key`
  regression, and latency evidence that Wayland dispatch is not blocked.

## Acceptance

- New/extended check(s) PASS (headless Weston and logic-go checks); list exact
  commands and repeat runs. Suggested: add a test hook/log or mock concurrent
  writer in `logic-go` checks + host test scripts.
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  ALL PASS (report stage count) including protocol-v1/socket/windowed/unified/
  restore checks; `make -C host-wayland check` once (affected feature script(s)
  twice for new/flaky assertions; see README host test pattern);
  `./bin/trich-check.sh` PASS if touched; m4/m5 workflow
  checks pass.
- Canonical v0 fixtures and legacy v1 byte-compatibility unchanged; no
  token/secret leak; report protocol/semantics notes (for lead's decision/
  recording), latency before/after table, conflict/retry evidence, and
  residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-012"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-012-input-pipeline "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Start after 009 baseline and after the lead
  confirms the seq/retry/protocol direction; coordinate host-wayland
  quiescence with 010/011 and logic-go file ownership with 011.
- Commit one trich commit (or clearly ordered host/protocol/tests commits);
  report branch, hash, tests/results, protocol notes, measurements, and risks.
