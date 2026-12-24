# M6-T17 — Contracts validator: accept bare `(save)` scenario/trace inputs + regression checks

Status: done
Owner: agent

## Goal

M6-T12 found `contracts/validate.mjs` rejects bare `(save)` (scenario event and
trace input save with no explicit path) with `E_SCENARIO_EVENT`/`E_TRACE_INPUT`,
while README, Go and C slice support `(save)` defaulting to the current buffer
path. Fix the validator to accept bare `(save)` in scenario and trace while
keeping `(save "<relpath>")` validation and malformed forms rejected; add
targeted regression coverage so valid scenarios using bare save validate cleanly
and invalid paths still fail.

## File ownership

Edit only `contracts/validate.mjs` and a new
`contracts/validator-check.mjs` (or minimal existing contract check
entrypoint if clearly appropriate; report), this card. Do not edit Go/C/slice,
scenarios/fixtures/canonical oracle files, host/m4/m5/logic-go/test.sh/PROTOCOL/
ledger/status/readme. Lead integrates.

## Acceptance

- Bare `(save)` accepted in scenario events and trace save inputs; explicit
  `(save "rel")` still validated (relative path rules unchanged); invalid arity
  still errors.
- New regression check covers valid/invalid bare/explicit save, trace input,
  and confirms existing contract examples/fixtures remain valid without modifying
  them.
- Run `node contracts/trich-contract.mjs check ...` over canonical
  scenario/example fixtures and existing `contracts/check*` tests; report
  commands/results and limitations.

## Evidence

Implementation commit: `c62043688` (branch `agent/trich-m6t17`).

Files changed:
- `contracts/validate.mjs` — scenario `(save)` arity is now 1
  (bare) or 2 (explicit path); explicit path is validated at `items[1]` via
  `validateRelPath`, so bare `(save)` is accepted, relative-path rules are
  enforced on explicit paths, and extra arguments are rejected. Trace
  `(input save)` / `(input save "<path>")` validation was already correct in
  the baseline (rest 0 or 1) and is now locked by regression coverage.
- `contracts/validator-check.mjs` — new standalone check covering
  valid bare/explicit scenario saves, scenario invalid arity/paths, valid
  bare/explicit trace save inputs, trace invalid arity/paths, and canonical
  scenarios/examples passing `trich-contract.mjs check` with unchanged file
  digests.

Commands run in the worktree:
- `node --check contracts/validate.mjs` — PASS.
- `node --check contracts/validator-check.mjs` — PASS.
- `node contracts/validator-check.mjs` — PASS: scenario
  valid/invalid cases, trace valid/invalid cases, 8 existing contract files
  unchanged (`scenarios/open-edit-save.scn` + `scenarios/examples/*`).
- `node contracts/trich-contract.mjs check
  scenarios/open-edit-save.scn scenarios/examples` —
  PASS for all 8 files (scenario/state/frame/trace).

Limitations:
- `oracle/fixtures/*.json` are oracle JSON fixtures, not contract
  formats, so `trich-contract.mjs check` cannot validate them directly; they
  were left untouched.
- No Go/C/scenario/fixture changes; Go/C already handled bare `(save)`.
