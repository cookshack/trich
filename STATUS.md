# Status

Updated: 2027-01-02 (Short living inventory. The owner dogfoods native Trich as
the daily driver and requests fixes/additions directly; agents implement in
parallel and record claims/evidence in `LEDGER.md`. Superseded long-form
status detail is archived in `docs/history/status-2027-01-01.md`.)

## Current milestone

**M9 — Daily-driver loop hygiene (owner-driven requests; direct owner feedback is the queue)**

| Item | State |
| --- | --- |
| Daily driver | Native Trich. Electron Bred is opt-in oracle/benchmark reference only. |
| Parallel work | Claims are `active` rows in `LEDGER.md` with owner/session + touched area; `./bin/trich-dev status` shows them. |
| Loop budgets | Gate wall/CPU/RSS and Node-free status in `bench/results/` and the latest M9 evidence rows; gate p50/p95 + flake budget protocol in `bench/GATE.md` (`bench/gate-stats.mjs`). |

## In flight

- (none; M9 row work is complete — claim an `active` row in `LEDGER.md` when you start owner-requested work)

## Recently landed

- M9-T14: `open file`/`open dir` prompt Down past suggestions reaches
  selectable `Recent:` rows (highlight, Enter opens, pointer click parity,
  short-panel reserve/scroll); `C-r`/`A-n`/`A-p` unchanged.
- M9-T12/no-at: removed virtual alias-path UI/UX; HOME and samples open as
  ordinary paths with `~`/`~/...` Dir display (canonical absolute
  paths/targets), no alias syntax or restore exemption.
- M9-T1..T9: working-model docs, ledger/status/tier hygiene, Go-native agent-cli harness + m4/m5/profile-e2e/session-check conversion, SQLite ownership record D28, runtime `ui.*` tuning options, host ASan/UBSan `san` target, slim docs with `docs/history/` archive, Dir `v`/`dir view` Electron parity, and flake fixes (flat dir-watch baseline, unified-check watcher race, 138-vc parity shell wait).
- M8-T91: VC pull (`C-x v u`) runs Bred's `git-pull-with-name` PATH helper with neat `Shell: git-pull-with-name` output title.
- M9-T13: architecture steering slice — D30 host/service seam ownership + `docs/OWNERSHIP.md`, D31 external dependency risk register + STATUS adapter table, `bench/GATE.md` p50/p95/flake budget + `bench/gate-stats.mjs` selftest, M0–M8 ledger rows archived to `docs/history/ledger-2027-01-01.md` (100 KB → 10.6 KB), logic-go clean-head fixes (path-access, audit discovery, dir-watch sync-baseline spurious refresh), host 081 filter count. Fast-gate logic-go stage green; host stage flakes remain (see Blocked).
- Loop numbers: Node startup ~24.5 ms/call; 102/102 selected host agent scripts PASS with `agent-shim.sh`; `bin/trich-profile-e2e-check.sh` and `bin/trich-session-check.sh` PASS; flake regression evidence in `LEDGER.md` M9-T9.

## External adapters

Pins, compatibility checks and fallback rules are in `DECISIONS.md` D31.

| Adapter | Pin / boundary | Fallback / risk |
| --- | --- | --- |
| opencode | v2.4.4 (`docker/opencode/opencode-version.json`); HTTP/SSE + CLI supervisor + read-only local DB seed | fixture/mock and manual `--opencode-url`; primary-surface risk |
| SQLite | system libsqlite3 via cgo; owned caches/indexes (D28) | `CGO_ENABLED=0` in-memory/HTTP-only; external DBs read-only |
| tree-sitter | vendored pins in `syntax/NOTICE.md` | lexical/plain fallback; lazy bounded parsing |
| containers | Docker/Podman for Code containers (D25) | preflight refusal + structured error; real runtime validation owner-host (M5-T5) |

Residual Node `.mjs` under `bin/`, `contracts/`, `oracle/`, `bench/` is
oracle/reference tooling only; the daily path stays Node-free
(`bin/trich-nodefree-check.sh`).

## Decisions needed from owner

None.

## Blocked

- Fast gate clean-head green is not restored: the `logic-go` stage passes after
  M9-T13 fixes (path-access, audit discovery, dir-watch sync-baseline) and the
  stale host `081` filter count is fixed, but the host fast stage still flakes
  under gate concurrency (`180-ruler-guide` partial/full PPM,
  `184-context-menu` resize cancel, `099-globalkeys` `@home` open; all pass
  standalone and at low jobs). Evidence and triage in `LEDGER.md` M9-T13;
  `bench/GATE.md` requires 0 clean-head failures before recording a green
  p50/p95 baseline.
- M5-T5 real Docker/Podman + provider-auth container validation still needs an environment with a container runtime and isolated credentials (`m5/blockers.md`); all other owner-visible requests proceed natively.
- Real-display checks (touch, mixed-DPI, clipboard/primary, frameless) remain owner-host manual.
