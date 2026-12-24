# M3-T5 — Session restore + Code/agent reattach + editor layout restore

Status: done
Owner: agent

## Goal

Restore a context's **Code sessions/agent containers + editor buffers/layout**
after a window/process restart, reattaching surviving opencode/agent containers
asynchronously without blocking the restored frame. Context restore belongs to
the service/session layer, not the window process; no secrets/tokens in restore
files (redaction rule). Revised by D18 (agent context cockpit).

## Budgets / metrics

- Restore first usable frame: ≤ 100 ms (D12).
- Full agent/container reattach: ≤ 2 s, without blocking the frame.
- Report usability metrics alongside cold first-frame timing (D9/D12/D18):
  - **time to usable agent context**: Code session visible/attached and able to
    steer;
  - **time to open/edit a file from it**.
- Cold, warm, and restore metrics are always separate.

## Deliverables

- Restore file/schema covering:
  - editable buffers (path, point/mark/scroll, modified state where safe),
    open files, pane/tab layout, focus and active view;
  - external-stream Code views: opencode session/subagent identity, view
    placement/focus, prompt/permission UI state that can be reconstructed;
  - context session/container references needed to reattach surviving
    opencode/agent containers (no tokens/secrets/credentials).
- Restore first-frame path and asynchronous Code session/container reattach
  using the per-context socket/token/roles from M3-T3: show restored editor
  layout immediately, then attach Code sessions/subagents and render their live
  stream when ready; failures/missing containers surface structured status
  without blocking the frame.
- Window close/restart leaves agent containers alive; a reopened native context
  reattaches both Code session and file buffers/layout, with agent steering and
  file open/edit/search/save available immediately after attach.
- Isolation/mixed-version tests: restart/upgrade one context without touching
  others (3–4 independent contexts), mixed binary versions, no secrets/tokens in
  restore files. Deterministic replay/contracts where applicable.
- Measurements/docs: baseline restore timings broken into frame, editor
  buffers/layout, Code view reattach, full agent reattach; time-to-usable-agent-
  context and time-to-open/edit-file; known limitations.
