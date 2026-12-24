# M0-T2 — Benchmark CLI and protocol

Status: done
Owner: agent

## Goal

Make performance claims measurable and comparable from day one, with separate
metrics for cold startup, warm template start, restore/reattach, and rebuild/test
loop.

## Deliverables

- Benchmark CLI under `bench/` that runs a command N times and
  reports median/min/max plus RSS/CPU where relevant. Start with:
  - Electron Bred cold startup baseline (`--exit-after-ready` or equivalent),
  - a trivial process baseline to understand noise floor,
  - placeholder/hook for native cold/warm/restore once the spike exists.
- Metrics protocol documented in `bench/README.md`:
  - cold exec → first present,
  - warm-template start (zygote/worker) separately,
  - restore/reattach separately,
  - rebuild/test wall time and CPU for the logic/host layers,
  - host CPU/RSS while 3 synthetic parallel compile/test jobs run.
- Baseline results committed under `bench/` with machine/date/environment
  context, plus proposed budgets for M1/M3 for the owner to approve.

## Constraints

- Benchmarks must not stall the host; cap repetitions and parallelism, use
  `nice`/quotas if available, and document how measurements avoid contention.
- Separate warm from cold; never report warm as cold.
- Use existing `native/target` or Electron build as available; do not modify JS
  app logic.

## Acceptance

Baseline output can be reproduced by one documented command; protocol covers
all metrics in D9; budgets proposed in `DECISIONS.md`/`STATUS.md`.
