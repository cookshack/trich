# M3-T2 — Tiny real agent consumer CLI (headless context over stdio)

Status: done
Owner: agent

## Goal

Prove agent usability of the protocol with one real consumer editing a headless
context — `protocol-client.mjs` is a test, not proof. Start over stdio against
the M3-T1 Go context service now; the M3-T3 socket later just swaps transport.

## Protocol reference

M3-T1 shipped the normative v1 service protocol in
`logic-go/PROTOCOL.md`; start the service with
`logic-go/trich-service --protocol stdio --protocol-version 1
[--work DIR]` (or `--service stdio`). Use `hello`, `state`/`view`, `open`,
`apply`, `save`, `base_seq`, and `source`/`actor` audit metadata. The legacy
M2-T0 v0 mode remains default for existing tests/harness; the agent CLI must
use v1.

## Deliverables

- A small stdlib-only CLI (or opencode/MCP tool) under a new
  `agent-cli/` directory that speaks M3-T1 protocol v1 over stdio:
  read `view`/`state`/seq, open/type/key/edit/search/save with `base_seq`,
  source `agent:<session>`.
- Demonstrate: edit/search/save a headless context with no window running;
  stale `base_seq` conflict after a simulated user/window edit is rejected
  cleanly and re-read/retry succeeds; output is suitable for an agent caller.
- Document usage and transcript; keep test client separate from the real
  consumer. No socket/auth/container work yet.

## Acceptance

Headless edit/save scenario and conflict/retry proof pass; transcript and
command shown; files only under `agent-cli/` (or the task's
assigned dir); commit with `M3-T2`.
