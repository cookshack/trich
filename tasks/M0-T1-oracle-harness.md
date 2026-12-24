# M0-T1 — Electron oracle driver + first scenarios

Status: done
Owner: agent

## Goal

Get a headless, deterministic way to drive the current Electron Bred and record
its behaviour as oracle fixtures for the native implementation.

## Deliverables

- Investigate existing test infrastructure in the repo (`test/`, `happy-dom`,
  Electron scripts) and reuse what is sound; prefer running in the repo's
  existing Node/Electron environment without changing Trich behaviour.
- A driver under `oracle/` that can launch/boot Trich (headless or
  offscreen as needed), inject scenario events (keys, commands, text, file
  open/save), and capture canonical state and rendered frame text.
- Recorded oracle fixtures for at least:
  1. `open-edit-save` (open a fixture file, type/move, save, verify buffer and
     file content),
  2. a command/prompt flow (e.g. open file via `C-x C-f`),
  3. a mode/buffer flow (e.g. Dir buffer or search) chosen for value.
- A documented command to rerun and regenerate fixtures deterministically, and
  notes on any nondeterminism (timers, animations, environment paths) and how
  it is controlled.

## Constraints

- Do not change Electron Bred's runtime behaviour; new oracle tooling lives
  in this repository. If an unavoidable small hook is needed in JS, isolate it
  behind an explicit test flag and note it for the lead.
- Keep startup/boot of the driver reasonably fast and non-host-heavy; no
  parallel Electron fleets.
- Sanitize paths/env/secrets from fixtures.

## Acceptance

Scenarios run twice with identical captured output on the same machine; files
and commands are documented; `LEDGER.md`/`STATUS.md` updated with evidence.
