# M3-T3 — Minimal per-context socket, roles/token, and Wayland host client wiring

Status: done
Owner: agent

## Goal

Minimal end-to-end service boundary: per-context Go service over a Unix socket
with capability token/roles, and the Wayland host as a client that attaches,
renders the structured view, sends semantic input/events, and can detach/close
without killing the context. No warm template/restore mechanisms yet.

## Inputs from M3-T1/M3-T2

- `logic-go/PROTOCOL.md` is the v1 envelope (keep it as the single
  protocol for stdio and the Unix socket; do not fork a second dialect).
- `logic-go/` service has one serialized context loop, `seq`,
  structured `view`, `base_seq` conflicts, audit metadata, bounded coalescing
  subscriptions, and reserved top-level window/lifecycle ops.
- `agent-cli/context-session.mjs` is the isolated transport point
  for swapping stdio to the Unix socket; `agent-cli.mjs` is the real consumer.

## Deliverables

- Per-context Unix socket in a runtime dir mountable into the instance's
  container (`0700` dir, `0600` socket), per-instance capability token, roles
  read-only/edit/command; default-deny shell/LSP/clipboard; workspace path
  confinement; actor/audit metadata; token never in contracts/snapshots/logs.
  Token checked at `hello`/connection auth before any context access; reject
  missing/wrong token/role cleanly. Keep one context per service process (no
  shared daemon) and document the role/capability matrix.
- Headless context lifecycle: start/attach/detach/explicit quit; window is
  one client and never owns context state; closing window leaves context alive;
  a new window can reattach and render current view; agent CLI (M3-T2) works
  headless over the same protocol/socket. Multiple clients (window + agent)
  share the serialized context, receive updates/events, and conflicts/slow
  clients stay nonblocking per-subscriber.
- Wayland host client wiring (C host client speaking the M3-T1 protocol/view
  boundary, or an equivalent narrow client bridge) — render structured view,
  send key/pointer/resize/quit events with source `window`, keep cold path
  measured; C baseline stays fallback/reference until parity is proven. Do not
  duplicate logic in the host: context/buffers stay in the Go service.
- Headless tests under Weston (or service+host integration harness) proving
  attach/render, agent edit + window update, close/reopen survival, role
  enforcement (read-only cannot edit; edit cannot command/shell), token
  rejection, and conflict handling. Document protocol/transport and remaining
  M1 real-display checks.

## Acceptance

Demonstrable headless context survives window close, agent edits are visible on
reattach, role/token checks pass, cold startup measured, canonical contracts
unchanged; commit with `M3-T3`.
