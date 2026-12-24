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
| Index cold build (first definition query) | 51.955 | ≤5000 |
| Index warm definition p50 / p95 / max | 0.970 / 1.614 / 1.860 | ≤10 / ≤50 / ≤250 |
| Index warm references p50 / p95 / max | 0.780 / 1.106 / 1.180 | ≤50 / ≤250 / ≤1000 |
| Index warm workspace-symbol p50 / p95 / max | 0.539 / 0.797 / 0.806 | ≤50 / ≤250 / ≤1000 |
| Incremental single-file update p50 / p95 / max | 6.501 / 10.043 / 10.043 | p95 ≤50 |
| Cache warm start (fresh service, persisted cache) | 35.153 | ≤500 |
| Cache file bytes / owner-only modes | 888,205 B / 0700+0600 | ≤16 MiB; 0700/0600 |
| TAGS cold load (50k entries, 7,027,920 B) | 138.926 | ≤500 |
| TAGS warm definition p50 / p95 / max | 1.558 / 2.232 / 2.529 | ≤10 / ≤20 / ≤100 |
| TAGS invalidation after rewrite (line 4 verified) | 134.841 | ≤150 |
| Service idle RSS / CPU | 18,444 KiB / 0.00% | bounded; idle CPU ≈0 |
| Service active RSS / CPU (20-query batch 20.582 ms) | 18,036 KiB / 97.17% | bounded; within caps |
| Startup spawn+hello configured-unused vs control | 4.378 vs 4.421 | unaffected (delta ≤25 ms) |
| Startup first view configured-unused vs control | 0.445 vs 0.487 | unaffected |
| Startup RSS configured-unused vs control | 9,768 KiB vs 9,712 KiB | unaffected; no cache dir created |
| Git provenance / loadavg | `9015e0e19c96894809a7dd7c3f2ba9ac90fb771b` clean; `1.04/1.67/1.79` → `1.12/1.68/1.79` | clean reachable commit |

All 23 budget gates in `metrics.gates` pass for the capture; residual