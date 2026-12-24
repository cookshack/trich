# M0-T4 — Text contracts v0 + replay runner

Status: done
Owner: agent

## Goal

Define the canonical text formats that agents, tests, and tooling share, and a
minimal validator/replay loop to exercise them.

## Deliverables

- `scenarios/README.md` with v0 grammars (S-expression or simple line records)
  and examples for:
  - event scenario scripts (keys, commands, text, file open/save, resize,
    injected shell/LSP output),
  - canonical state snapshots (buffers, panes/tabs, point/marks, modes, prompts,
    options; deterministic ordering),
  - text frame grid (cells/attrs, widget ids, hit regions, layout/scroll info),
  - trace/event log (input → resolved command → effects → state diff).
- Version and evolution rules; redaction rule for secrets/env.
- Tooling under `contracts/` (or `tools/`) that validates and
  pretty-prints format instances and fails with structured, line-oriented
  errors. It can be implemented in the simplest host-available language;
  avoid prematurely locking Q2.
- At least one example scenario and one snapshot/frame/trace sample that
  validate; a stub replay runner that accepts a scenario and either replays
  against a stub/oracle or fails with a clear structured error.
- Keep formats compact and tool-backed: agents should rarely hand-parse raw
  text.

## Acceptance

Validator + formatter run with one documented command; examples validate; an
intentionally malformed example produces a useful structured error; format
notes cross-link from `README.md`.
