# M0-T5 — `trich-dev status` digest

Status: done
Owner: agent

## Goal

Give the owner a concise steering digest without reading code.

## Deliverables

- A runnable status command (e.g. `bin/trich-dev status`) that reads
  `LEDGER.md`, `STATUS.md`, `bench/` latest results, and available scenario
  results, and prints:
  - current milestone and ready/active/blocked rows,
  - latest scenario pass/fail summary,
  - latest cold/warm/restore startup and rebuild numbers,
  - items needing owner decisions.
- Keep it read-only by default; optionally `--json` or `--check` for agents/CI.
- Should degrade gracefully when measurements or scenario results do not exist
  yet (M0 state).

## Constraints

- No dependency on the final logic layer; use a host-available runtime/script
  approach and document requirements.
- Do not invent metrics; show "not measured" clearly.

## Acceptance

One command produces a readable digest for the current M0 scaffold; `--check`
returns nonzero on malformed ledger/task references; command documented in
`README.md`/`AGENTS.md`.
