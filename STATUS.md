# Status

Updated: 2027-01-01 (Short living inventory. The owner dogfoods native Trich as
the daily driver and requests fixes/additions directly; agents implement in
parallel and record claims/evidence in `LEDGER.md`. Superseded long-form
status detail is archived in `docs/history/status-2027-01-01.md`.)

## Current milestone

**M9 — Daily-driver loop hygiene (owner-driven requests; direct owner feedback is the queue)**

| Item | State |
| --- | --- |
| Daily driver | Native Trich. Electron Bred is opt-in oracle/benchmark reference only. |
| Parallel work | Claims are `active` rows in `LEDGER.md` with owner/session + touched area; `./bin/trich-dev status` shows them. |
| Loop budgets | Gate wall/CPU/RSS and Node-free status in `bench/results/` and the latest M9 evidence rows. |

## In flight

- (none; claim an `active` row in `LEDGER.md` when you start owner-requested work)

## Recently landed

- Ledger/status hygiene, working-model docs, SQLite ownership record (D28) and archive slim (M9-T1/T2/T4/T7).
- Host sanitizer target and loop measurements (M9-T3/T6; evidence in `LEDGER.md`).

## Decisions needed from owner

None.

## Blocked

- M5-T5 real Docker/Podman + provider-auth container validation still needs an environment with a container runtime and isolated credentials (`m5/blockers.md`); all other owner-visible requests proceed natively.
- Real-display checks (touch, mixed-DPI, clipboard/primary, frameless) remain owner-host manual.
