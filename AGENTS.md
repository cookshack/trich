# Working agreement

For agents working in the Trich repository.

## Read first

`VISION.md`, `LEDGER.md`, `DECISIONS.md`, `STATUS.md`, then the task card under
`tasks/` for the row you are taking.

## How to work

- Pick one `ready` row from `LEDGER.md` or a task card assigned by the lead.
  Keep the row's `owner` and status current.
- Work in your own git worktree/branch. Do not modify the external Electron
  Bred checkout (default `~/src/bred`) unless the task card explicitly says so;
  oracle/test tooling for this project belongs in this repository.
- Keep changes tied to the task card. No broad scaffolds or speculative modules
  without an accepted scenario and ledger row.
- Use the harness for verification. Do not mark a row `done` on prose alone.
- Keep host load modest: shared caches, capped build/test parallelism, no
  heavy parallel release builds in the owner's daily instances.
- Never push. Commit in your worktree with `Loop-item:` or the task id in the
  commit message when applicable, then hand off to the lead for integration.

## Definition of done

A slice is done only when:

- its acceptance scenario(s) pass and match the JS Bred oracle where applicable,
- a deterministic trace exists and replays cleanly,
- startup/rebuild budgets hold (cold, warm, restore measured separately),
- the task does not introduce host contention or cross-instance leakage,
- no secrets/credentials appear in snapshots, traces, frames, or restore files,
- a short demo or command shows the behaviour,
- `LEDGER.md`, `STATUS.md`, and `DECISIONS.md` are updated as needed.

The lead integrates landed cards and bumps the root `package.json` patch
version once per merged todo card (`0.1.x` -> `0.1.(x+1)`), not for
planner/todo-queue-only syncs or WIP commits.

If the oracle or gate cannot be satisfied, leave the row `blocked` with the
failing scenario/trace and ask the lead.

## Reporting

Report evidence, not just completion: scenario names and pass/fail, trace path
or command, metric deltas, remaining risks, and any decision needed from the
owner. Keep `STATUS.md` generated/concise so the owner can steer from a short
digest.
