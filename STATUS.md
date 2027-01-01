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

- (none; M9 row work is complete — claim an `active` row in `LEDGER.md` when you start owner-requested work)

## Recently landed

- M9-T12/no-at: removed virtual alias-path UI/UX; HOME and samples open as
  ordinary paths with `~`/`~/...` Dir display (canonical absolute
  paths/targets), no alias syntax or restore exemption.
- M9-T1..T9: working-model docs, ledger/status/tier hygiene, Go-native agent-cli harness + m4/m5/profile-e2e/session-check conversion, SQLite ownership record D28, runtime `ui.*` tuning options, host ASan/UBSan `san` target, slim docs with `docs/history/` archive, Dir `v`/`dir view` Electron parity, and flake fixes (flat dir-watch baseline, unified-check watcher race, 138-vc parity shell wait).
- M8-T91: VC pull (`C-x v u`) runs Bred's `git-pull-with-name` PATH helper with neat `Shell: git-pull-with-name` output title.
- Loop numbers: Node startup ~24.5 ms/call; 102/102 selected host agent scripts PASS with `agent-shim.sh`; `bin/trich-profile-e2e-check.sh` and `bin/trich-session-check.sh` PASS; flake regression evidence in `LEDGER.md` M9-T9.

## Decisions needed from owner

None.

## Blocked

- M5-T5 real Docker/Podman + provider-auth container validation still needs an environment with a container runtime and isolated credentials (`m5/blockers.md`); all other owner-visible requests proceed natively.
- Real-display checks (touch, mixed-DPI, clipboard/primary, frameless) remain owner-host manual.
