# M3-T6 — Unified view/layout model: editable buffers + external-stream Code views

Status: done
Owner: agent

## Goal

Extend the per-context service, protocol v1 `view`, and host/window model so
both editable text buffers and live external-stream Code/agent views belong to
the same context, pane/tab layout, focus/keymap/command model. D18: native Trich
is an agent context cockpit with the editor embedded; a Code buffer is a live
external-stream view over an opencode session, not an undoable text buffer.
This is the bridge between the M3-T1 text-slice service and the M4 combined
agent+edit dogfood gate; do not bolt Code UI on in M4.

## Inputs

- `logic-go/PROTOCOL.md` and `service.go` — existing v1 text
  buffer/view; extend backward-compatibly rather than forking a protocol.
- `ext/code/` (`code.mjs`, `event.mjs`, `sessions.mjs`, `subagent.mjs`,
  `ui.mjs`) — existing opencode v2 event/session/subagent semantics.
- opencode API/DB/events are the behavioral source of truth for Code buffers/
  subagent lanes/prompts/events. `ext/code/` and `test/code-events.mjs` +
  `test/fake-oc.mjs` are references for event translation and useful UX, NOT a
  parity/UI contract — native Code UX is free to improve and should not port
  Electron's Code layout as a requirement. Electron Bred is the strict
  behavior/UX oracle for text editing, keymaps, commands and modes only; for Dir,
  filesystem/worktree behavior is truth and Electron Dir is a UX reference, not
  bug-for-bug parity.
- `agent-cli/` and M3-T3 socket/roles/host-client wiring — reuse the
  same service protocol/transport/client boundary.

## Surface/domain model (D19 — do not model everything as one text buffer)

Distinct surface kinds:
- **editable document/buffer** — text, undo/redo/save, point/mark, modes;
  canonical v0 `.state`/`.frame`/`.trace` and Electron editor oracle/tests apply
  ONLY here;
- **external/structured view** — Code stream, subagent/tool output, prompt/
  permission, diff, search results; identity, items/rows/cells, selection/
  cursor, actions/hit regions, live updates; not undoable text;
- **structured listing view (Dir)** — rows/columns/cells, cursor/selection,
  sort/filter, marks/status, actions (open file same pane/split, open dir,
  navigate up/back, file ops), filesystem/worktree path context and live
  invalidation;
- **layout/workspace** — frames/areas/panes/tabs, focus, view stacks/history,
  split; views reference documents or external sessions;
- **context/domain objects** — context, opencode session, agent/subagent,
  container/workspace, worktree, file/path, permission/attention state.

Keep canonical editor contracts as the editor contract; use versioned structured
view/layout schemas and events for Code/Dir/other external views. Oracle split:
Electron Bred is the strict behavior/UX oracle for text editing, keymaps,
commands and modes. For Code buffers, opencode API/DB/events are behavioral
truth and Electron `ext/code`/`test/code-events.mjs`/`test/fake-oc.mjs` are
event-translation/UX references, not a parity/UI contract (native Code UX is
free to improve; keep event/state semantics where they matter; do not require
porting Electron's Code layout). For Dir, filesystem/worktree behavior is truth
and Electron Dir is a UX reference, not bug-for-bug parity. Electron Bred is not
the native object-model blueprint. Report this revised model in `PROTOCOL.md`/
README before host renderer/layout assumptions set.

## Deliverables

- Backward-compatible protocol/view extension (v1 capabilities/fields/ops; keep
  v0 `.state`/`.frame`/`.trace` contracts stable):
  - multiple views/buffers per context; pane/tab layout tree with rects, active
    tab/pane, focus, view stacks/history, scroll/viewport;
  - distinct view kinds/surfaces: `editable` (canonical text buffer with
    undo/redo/save/canonical contracts), `external` (Code/subagent/tool/prompt/
    permission/diff/search; items/rows/cells, selection/cursor, actions/hit
    regions, live updates; read-only to text mutations, no undo history), and
    `listing` (Dir: rows/columns/cells, cursor/selection, sort/filter, marks/
    status, actions, path/worktree context, live invalidation);
  - Code/subagent view identity: opencode session ID, parent/subagent lane,
    title/status, streamed parts/tool output, prompt/permission request state;
  - domain objects/identity for context, opencode session, agent/subagent,
    container/workspace, worktree, file/path, permission/attention;
  - semantic ops for focus/pane/tab/scroll, open file at line from Code/diff,
    Dir navigate up/back/open-dir/open-file same pane or split, steer/
    interrupt/answer prompt (through the service's opencode adapter; roles/
    capabilities default-deny shell/LSP/clipboard unless explicitly allowed
    later);
  - structured rejection/conflict when a client tries text edits/undo/save on an
    external stream or listing view, or unauthorized session op.
- Context-service opencode adapter (headless-capable): consumes opencode
  API/events (and read-only DB where appropriate) modeled on `ext/code/` and the
  `test/code-events.mjs`/`test/fake-oc.mjs` contract; owns session/subagent view
  state and survives window detach; multiple clients (window + agent) see
  consistent `seq`/events. Fake-oc mode/headless fixtures must exercise it
  without requiring a real container; real-container path documented/tested
  when feasible.
- Host/window model: render the structured layout/views from one service as
  client (no duplicated context/session state in the host process), route
  key/pointer/focus/resize events and semantic commands back as `source:
  "window"`; demonstrate a text Code view + editable file view in the same
  window (same pane or split) so jump-to-file/edit/return is direct, and a
  minimal Dir listing view → open file → edit path.
- Tests/transcripts/scenarios:
  - fake-opencode event stream → Code buffer + subagent view + prompt/
    permission, focus/tab/split, jump to file at line, edit/search/save, return
    to Code;
  - **minimal Dir acceptance scenario**: list a workspace/worktree, move/select,
    open a file in same pane or split, navigate back/up, reflect file changes
    (external create/change/delete vis refresh/watch), even if sorting/file ops/
    git status follow later; structured edit/save rejection on Dir rows;
  - external/listing-view edit rejection; device/role capability checks; existing
    text scenarios/contracts/oracle fixtures stay byte-identical.
  - Document revised surface/domain model/protocol and limits.
