# Host / service ownership seam (D30)

Trich has one context service per context (D5/D17) and one Wayland host client
(D13). The host is a renderer and input device; the service is the context's
brain and protocol-visible state. D18/D19 require editable buffers,
external-stream Code views, Dir listings, layout and domain objects to share
one protocol model. This file states the ownership rule so new work does not
drift back into host-only behaviour.

## Service-owned (protocol-visible, agent-addressable, restorable)

- Editable buffers/documents: text, undo/redo, save/revert, point/mark/modes,
  search, canonical `.state`/`.frame`/`.trace` contracts.
- Layout/workspace: areas/panes, focus, tabs/views, history, scroll, restore.
- Structured surfaces: Dir listings, Code/subagent streams, diffs, prompts/
  permissions/questions, attention, sessions, processes data, options data.
- Command/keymap/option semantics and all mutating ops.
- Domain data and side effects: filesystem reads/writes and watch invalidation,
  git/VC queries, symbol/search indexes, opencode HTTP/SSE/DB adapter data,
  container lifecycle refs.
- Restore state, persisted catalogs/caches, audit events, per-context `seq`.

Everything above must be emitted in a versioned `view`/event payload (D21) and
work for a headless or agent socket client as well as the host window.

## Host-owned (window-local, not context state)

- Wayland/display, input seat, xkb/compose, pointer/touch/axis, event loop,
  window state/titlebar, frameless controls, frame pacing/present.
- Hot rendering: layout hit-testing, glyph/font shaping caches, syntax painting
  of service-supplied spans, scrollbars, partial damage, PPM/text frame output.
- Window-local interaction: key-chord prefix display, transient prompt/overlay
  editing until submit, confirmation focus/cancel UI, completion popup, text
  selection/clipboard presentation, modeline/status chrome, local log lines.
- Rendering of service data (markdown/man styles, Dir columns, VC diff rows,
  process table cells, Assist sidebar) is host-owned; fetching and semantics
  are not.

Window-local state must be lost harmlessly on window restart/detach, or be
rebuilt from service state. It must not be the only copy of anything a
scenario, restore or agent needs.

## Rule for new work

1. New persistent/mutating/domain behaviour lands in `logic-go` and is added to
   the versioned view/event/op schema first; the host consumes it.
2. New UI surface that agents, restore or an alternate client should see is a
   service surface delivered as generic rows/cells/actions/hit-regions (D19),
   not a new host-only special view.
3. Host-only C code is fine for rendering, hot input and ephemeral window UI.
   If a host-local built-in needs new domain semantics or restore state, move
   it onto the service/generic surface model instead of extending the C case.
4. Add host tests for pixels/input and service/agent tests for semantics; a
   feature with only PPM tests has not verified its contract.

## Current host-local built-ins (audit snapshot 2027-01-01)

These render service/window data locally and remain explicit compatibility
exceptions; do not grow them without revisiting D30: Options, Describe, About,
Buffers, Messages, Help/Man, VC viewer (queries are service `shell-run`/VC
requests), Samples/Search, Docker, Test buffer, Code Sessions/New/Attention
overlays, Assist sidebar, `top` process table renderer (sampling/state lives
in Go `processes.go`), spell lookup presentation, status/titlebar chrome.
`host_commands.c` owns chord/binding resolution and profile command dispatch;
command semantics and mutations belong to service ops. Accepted contracts
behind these views are in D20/D24/D25/D26.

## Seam-regression signals

- A new field parsed or owned only in `service-client.c` with no Go
  emitter/test.
- A mutation or restore field implemented in `host_*.c`.
- Agent CLI or headless scenario cannot observe/act on behaviour added for the
  host window.
- Duplicated command/keymap/option tables drifting between C and Go/declarative
  sources without a parity check.
