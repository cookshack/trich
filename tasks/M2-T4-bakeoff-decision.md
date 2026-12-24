# M2-T4 — Bake-off comparison and Q2 winner decision

Status: done
Owner: agent

## Goal

Compare the existing C slice baseline, the Go backend, and the TS/QuickJS
backend under the same M2-T1 harness (M2-T0 protocol + scenarios/traces/
contracts), and record the Q2 logic-layer winner in `DECISIONS.md`.

## Inputs / evidence

Raw harness results (same container, 8 CPUs, M2-T1 `bakeoff.mjs`; sequential
runs, loadavg ~0.6–0.9):
- `m2/results/c-baseline.json` — C slice baseline
- `m2/results/go.json` — Go backend (`logic-go/`)
- `m2/results/ts.json` — TS/QuickJS backend (`logic-ts/`)

All three pass every harness correctness check:
- scenarios `open-edit-save`, `search-forward`, `events-all`: PASS output,
  saved workspace bytes, canonical `.state`/`.frame`/`.trace` byte-identical to
  C baseline, `trich-contract.mjs check` PASS on all files;
- protocol sessions `open-edit-save` and `search-forward`: canonical
  state/frame byte-identical to direct scenario, workspace/point match,
  invalid-op returns structured `ok:false` and stays alive, contract checks PASS.
- Go/TS extra tests also cover oracle flows (`open-edit-save`,
  `search-forward`, `open-file-prompt` modeled path), failure parity, raw
  protocol transcript parity, malformed input, and temp-workspace cleanup; C
  baseline has the existing `oracle-bridge.mjs` PASS.

## Measured comparison (median of 5 runs after warmup unless noted)

| Metric | C baseline (`slice/`) | Go (`logic-go/`) | TS/QuickJS (`logic-ts/`) |
| --- | ---: | ---: | ---: |
| Harness status | PASS | PASS | PASS |
| Clean+incremental build | 1.353 s (clean 6.8 ms + build 1.343 s) | 0.472 s warm Go cache (clean 11 ms + build 0.461 s); 6.75 s / 21.4 s CPU / 274 MiB with empty GOCACHE | no compile step (QuickJS interpreter; qjs prebuilt) |
| Scenario `open-edit-save` wall | 5.9 ms | 12.4 ms | 26.9 ms |
| Scenario `search-forward` wall | 8.1 ms | 5.9 ms | 26.1 ms |
| Scenario `events-all` wall | 6.3 ms | 6.0 ms | 25.8 ms |
| Scenario peak RSS | ~1.4 MiB (often 0 sample) | ~1.5 MiB | ~3.1 MiB |
| Protocol `open-edit-save` session wall | 4.08 ms | 6.56 ms | 43.18 ms |
| Protocol `open-edit-save` first response | 0.25 ms | 3.20 ms | 13.37 ms |
| Protocol `open-edit-save` mean RTT | 0.27 ms | 0.58 ms | 5.05 ms |
| Protocol `search-forward` session wall | 6.86 ms | 12.12 ms | 68.87 ms |
| Protocol `search-forward` first response | 0.64 ms | 6.84 ms | 30.25 ms |
| Protocol `search-forward` mean RTT | 0.63 ms | 2.00 ms | 16.03 ms |

Worker-reported standalone measurements: Go binary scenario/protocol ~3–4 ms
wall, RSS ~2.8–2.9 MiB (wrapper baseline included ~1.1 MiB); TS/QuickJS qjs
startup ~33–36 ms `--help` and scenario/protocol ~43–84 ms depending on warm
cache, RSS ~3.4 MiB. C baseline short-process CPU sampling often reads 0 ms;
wall/protocol latencies are the reliable signals at this scale.

Agent effort: one worker iteration per port; all documented slice events/keys/
commands were ported with byte parity. Go (~4.7k lines incl. tests) compiled
with a warm <0.5 s build and passed scenario/transcript/oracle parity; TS/JS
(~4.7k lines incl. tests) required explicit byte-array/surrogateescape UTF-8,
custom JSON/S-expr fidelity, and QuickJS std/os plumbing, passing the same
parity suite but at interpreter-run cost.

## Decision

**Q2 resolved: Go is the logic-layer language for M3/M4** (recorded as D16 in
`DECISIONS.md`). The existing C slice is retained as the baseline/reference
backend (and remains the currently host-linked vertical slice for now); it is
not discarded. TS/QuickJS is rejected as the primary logic layer because its
interpreter startup/run time is ~4–10× slower on small operations (~26 ms
scenario, 43–69 ms protocol sessions vs C 4–8 ms / Go 6–12 ms) and it adds a
QuickJS runtime dependency, while Go matches the C baseline's semantics,
passes the same contracts/scenarios, has near-C runtime, ~3 MiB RSS, and a
sub-second warm rebuild. Cold Go build cache is a one-time ~6.75 s cost.
