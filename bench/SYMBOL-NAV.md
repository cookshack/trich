# Symbol navigation bench evidence (todo 070)

Source of truth: `bench/results/symbol-bench.json` (`schema:
"trich-symbol-bench/v1"`) produced by `bench/symbol-bench.mjs` and validated by
`bench/check-symbol-provenance.mjs`. Budgets are the ones in
`logic-go/SYMBOLS.md` §9.3 (deterministic fixtures; shared-host wall timings
allow headroom and actual measured numbers are reported honestly). This file is
the todo 070 symbol-specific bench report; shared `bench/README.md`/
`bench/LATENCY.md` wording is left to the lead.

## Reproduce

```sh
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
node bench/symbol-bench.mjs --samples 20 --startup-runs 5 \
  --json bench/results/symbol-bench.json
node bench/check-symbol-provenance.mjs
```

The result records clean provenance at the clean reachable commit whose tree
contains the measured bench/symbol code (`meta.gitHead`/`meta.gitStatus`,
loadavg start/end, machine context, sanitized `<json>` harness args, and
repo-relative commands). No query text, absolute paths, tokens/secrets, or
typed fixture text is written to the result. Focused correctness/regression
evidence alongside the bench:

```sh
node logic-go/symbol-index-check.mjs logic-go/.build/trich-service
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test
PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check
node m5/check.mjs --with-workflow
```

## Fixture and method

- **Multi-root index fixture:** deterministic `logic-go/fixtures/symbols/perf/gen.mjs`
  generated twice into two active roots: work root `root-0` (`gvmd`, 750 C
  files, `src/dNN/fN.c` + `include/common.h`) and configured profile root
  `root-1` (`gvm-libs`, 250 C files, duplicate `perf_fn_0..249` across roots);
  1000 source files total (~100 KiB generated source, well under the
  32 MiB/1000-file acceptance cap) with stable bytes/order and a fresh
  `XDG_CACHE_HOME`. Definition/workspace-symbol/reference queries exercise
  cross-root duplicate ranking and origin-root context.
- **Cold/warm index:** cold = first `definition` query after startup with a
  fresh cache (index build + disk scan/parse + query); warm = nearest-rank
  p50/p95/max over `--samples 20` queries after 2 warmup queries for
  `definition`, `references`, and `workspace-symbol`; incremental = 5
  single-file create/replace writes on one path followed by the next
  `definition` query (p50/p95/max); cache warm start = fresh service + same
  context id/root/cache config first `definition` query loading the persisted
  cache (owner-only mode/size and `cache_warm` status also checked). Cache is
  enabled (default) for this benchmark; cache-disable is covered by
  `symbol_index_test.go`/`symbol-index-check.mjs`.
- **TAGS fixture:** deterministic 50,000-entry `TAGS.mjs` (~6.7 MiB, under the
  8 MiB cap) with `symbols.providers:["tags"]` (index/LSP disabled) measuring
  cold parse/load via first query, warm query samples, and invalidation after
  rewriting the tag file's line number and source line (line expected 4).
- **Service RSS/CPU:** `/proc/<pid>/status` `VmRSS` and `/proc/<pid>/stat`
  utime+stime (100 Hz) sampled while idle (500 ms after 250 ms settle) and
  while an active batch of 20 `workspace-symbol` queries runs; `cpu_pct` is
  process CPU percent over the sampling window (active >100% on multicore is
  expected because Go workers run concurrently).
- **Startup unaffected:** 5 runs each of an unconfigured service and a service
  configured with the multi-root profile/cache options but making no symbol
  query; median spawn+`hello`, first `view`, and RSS are reported. The
  configured-unused run asserts no cache directory was created and
  `lifecycle status symbol_index` stayed `active:false, revision:0`.
- **Timing:** `process.hrtime.bigint()` wall ms rounded to 3 decimals;
  nearest-rank percentiles; shared-host loadavg start/end recorded. No
  synthetic numbers or cached values reused across commits.

## Results (this capture)

Fill from `bench/results/symbol-bench.json` after the clean capture below.

| Metric | Measured (ms unless noted) | Budget |
| --- | --- | --- |
| Index cold build (first definition query) | 127.638 | ≤5000 |
| Index warm definition p50 / p95 / max | 2.129 / 4.485 / 5.339 | ≤10 / ≤50 / ≤250 |
| Index warm references p50 / p95 / max | 1.625 / 3.283 / 3.630 | ≤50 / ≤250 / ≤1000 |
| Index warm workspace-symbol p50 / p95 / max | 1.258 / 2.758 / 3.022 | ≤50 / ≤250 / ≤1000 |
| Incremental single-file update p50 / p95 / max | 11.459 / 29.277 / 29.277 | p95 ≤50 |
| Cache warm start (fresh service, persisted cache) | 61.952 | ≤500 |
| Cache file bytes / owner-only modes | 888,205 B / 0700+0600 | ≤16 MiB; 0700/0600 |
| TAGS cold load (50k entries, 7,027,920 B) | 109.329 | ≤500 |
| TAGS warm definition p50 / p95 / max | 1.310 / 1.396 / 1.596 | ≤10 / ≤20 / ≤100 |
| TAGS invalidation after rewrite (line 4 verified) | 110.028 | ≤150 |
| Service idle RSS / CPU | 17,004 KiB / 0.00% | bounded; idle CPU ≈0 |
| Service active RSS / CPU (20-query batch 32.155 ms) | 17,564 KiB / 93.30% | bounded; within caps |
| Startup spawn+hello configured-unused vs control | 3.398 vs 3.503 | unaffected (delta ≤25 ms) |
| Startup first view configured-unused vs control | 0.398 vs 0.465 | unaffected |
| Startup RSS configured-unused vs control | 9,744 KiB vs 9,616 KiB | unaffected; no cache dir created |
| Git provenance / loadavg | `daf7d0113cfa7a23803c94c4e26f235d8cbe6d14` clean; `0.48/0.81/1.40` → `0.48/0.81/1.40` | clean reachable commit |

All 23 budget gates in `metrics.gates` pass for the capture; residual