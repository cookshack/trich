# 059 — Headless `processes` surface, fixture procfs sampler, and `top` op

Status: done 2026-12-23 — merged `2e2b6a338` (headless `processes` surface/rows/sort/filter/scroll/stable IDs, fixture procfs scanner+synthetic root flags, deterministic trace + manual/live sampler lifecycle, top/processes ops, host|socket|off access policy/hello capability/per-connection redaction, read-only rejection, restore schema/tests, PROTOCOL/README/docs; lead validation: processes-check x2 PASS, `make -C logic-go test` 55/55 PASS 25.7s; worker also focused x2 + full 55/55 PASS)
Priority: p1
Area: logic-go / new live surface / fixture sampling
Verified against: main `4b8eb60d3` (2026-12-23; 058/071 merged `b22d07f52`/`64bdd6154`, 048/089/090/091/094 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `logic-go/` — new `processes.go` (and tests/fixtures as
needed), `views.go`, `view_ops.go`, `service.go` (wiring/options), `main.go`
(CLI flags `--proc-root`, `--proc-tick-ms`), `restore.go` only if surface
plumbing needs it (persistence itself is 061), `PROTOCOL.md`, `README.md`,
`test.sh` (new stage/check script), plus fixture procfs files under
`logic-go/fixtures/` or generated in tests.
Conflicts: **Hard deps:** none (058/071 merged `b22d07f52`/`64bdd6154`; 075 path-attempt policy baseline; 089/090/091 merged). **Hard file conflicts:** active 059 owns logic-go `processes.go`, `views.go`, `view_ops.go`, `service.go`, `restore.go`, `socket.go`, `cmd/trich-service/main.go`, `PROTOCOL.md`, `README.md`, `test.sh` and procfs fixtures; cards editing those same logic-go files (038/039/066/067-070/073/076/087) wait/clear or get explicit split. Active 036 is host-only (disjoint). **Doc-only coordination:** README/test numbering and bench/test docs with merged 086/089/090/091/093 — lead integrates docs. Keep the new surface additive and do not change existing view schemas/contracts; read final `logic-go/PROCESSES.md` before coding restore JSON, `top open_in`, and `hello` additions. Preserve 058/071 PROCESSES contract, bounded/redacted snapshots, no-environ-read, additive view/restore schema; do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.


## Goal

Implement the headless core of the built-in `top` monitor against a synthetic
procfs root: a `processes` structured surface, background fixture sampler,
deterministic tick stepping, windowed row supply, sorting/filtering/cursor
ops, and `top` open/focus; wire the role/visibility policy from 058.

## Branch progress (WIP `ebbaa6a4b`, 2026-12-23)

- `e60c79a98`: adds procfs fixture roots (basic/tricky), README, and large generator under `logic-go/fixtures/procfs/`.
- `17af0f4ea`: adds `processes.go` (~2.8k lines processes surface/sampler/top/processes ops), restore/service/socket/view_ops/views/main plumbing, bounded/redacted snapshots.
- `ebbaa6a4b`: fixes per-connection snapshot redaction cache fallback in `service.go`.
- Remaining: processes check script + `logic-go/test.sh` stage registration, PROTOCOL/README docs, focused/Go validation (`per-buffer`/process checks, Go tests, memory/leak checks), and final report.

## Current state

`logic-go/views.go` has `viewKindEditable`, `viewKindExternal`,
`viewKindListing`, `viewKindOutput`; generic layout/pane/tab and windowed view
v2 already exist. `PROTOCOL.md` is the normative service contract. Services
are per-context with a serialized loop and bounded coalesced subscriptions.
No process/procfs surface exists today.

## Requirements

- Implement `PROCESSES.md` from 058 exactly: new `processes` surface kind,
  payload fields, stable row ids (pid + starttime), sort/filter/cursor/scroll
  ops, `top` op that opens or focuses the surface in a tab, read-only rejection
  (`read_only_view` on edit/undo/save), windowed visible-row range + margin.
- Fixture sampler over `--proc-root`: parse `stat`/`loadavg`/`meminfo`/`uptime`
  and per-pid `stat`/`statm`/`status`/`comm`; CPU% from utime/stime deltas
  (blank/0 first tick), %MEM from MemTotal, RSS from pages*page size, summary
  uptime/load/CPU/mem/task counts. Never open `environ`; cmdline off/redacted
  per 058; no secrets in snapshots/logs/traces.
- Deterministic ticks per 058 (test-only step/clock or equivalent) so traces
  are reproducible; no wall-clock flakiness. Background sampler off the
  serialized loop; starts when the first processes view exists, stops when
  none remain; backoff/skip on overrun; clean shutdown.
- Robust parse/disappear handling: comm with spaces/parens, missing/empty/
  malformed/denied entries, pid vanishing between reads, non-numeric fields;
  bounded scan and bounded rows for huge proc counts.
- Role/visibility enforcement from 058 (host-only or capability-gated as
  decided); audit source/actor unchanged.
- Headless check script (new `processes-check.mjs` or equivalent) registered
  in `logic-go/test.sh`: fixture trace determinism, top open/focus, sort/
  filter/scroll/cursor, read-only rejection, vanishing/malformed entries,
  CPU% delta correctness, large fixture windowed bounds, role denial, secret
  non-leak, no-environ-read assertion.

## Acceptance

- `make -C logic-go test` PASS including the new stage; existing
  contracts/oracle fixtures unchanged.
- Report stage names, fixture trace path, commands/results, and residual risks.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-059"`; commit with
  `Loop-item: 059`.
- Read the merged `logic-go/PROCESSES.md` (including 071's merged cleanup
  `64bdd6154`), `VIEW`/protocol sections of `PROTOCOL.md`, and existing
  Dir/external-view windowed checks before coding.
