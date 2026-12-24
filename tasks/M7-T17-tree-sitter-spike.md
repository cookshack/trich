# M7-T17 — Tree-sitter feasibility pilot (vendored runtime + Go/JSON grammars)

Status: done
Owner: agent

## Goal

Owner asked whether syntax highlighting can be tree-sitter-class and handle
massive/broken files. Run a concrete, pinned feasibility pilot in an isolated
new directory (no default dependency/host changes yet): vendor tree-sitter C
runtime + Go and JSON generated grammars, compile a standalone C harness, map
highlights.scm captures to the planned token classes, benchmark build cost/
binary size/startup/parse/query, and verify broken-syntax error recovery and
large-file behavior. Lead/owner decide after evidence whether to integrate.

## File ownership

Edit only new `syntax-pilot/**` files (vendored runtime/grammars/
LICENSES/NOTICE, build, C harness, README/results) and append Evidence to this
card only. Do NOT edit host-wayland/logic-go/bin/m5/root docs/LEDGER/STATUS/
PROTOCOL/DECISIONS; lead integrates/decides. Runs concurrently with M7-T14 host
and M7-T15 service work.

## Requirements

- Pin exact tree-sitter runtime version/tag (current latest e.g. v0.27.3) and
  grammar repo commits/tags for Go + JSON (optionally add C if quick, but
  measure). Vendor generated `parser.c`/`scanner.c`/`tree_sitter/*.h`/
  `highlights.scm` + upstream LICENSE/NOTICE; record source URLs/commits/
  checksums and licenses. Include runtime `lib/src` + `lib/include/api.h`.
- Standalone C harness under `syntax-pilot/` compiling runtime +
  grammars statically: parse UTF-8 source, run highlight query, print captures
  mapped to token classes (plain/comment/keyword/string/number/type/function/
  variable/constant/regexp/preprocessor/meta/error) with byte ranges; support
  stdin/file and `--stats` JSON/timing line. No host-Wayland/logic-go edits.
- Measure in this container and report exact numbers: vendored source size/Bytes
  per component, compile times (clean/incremental, -O0 vs -O2 if relevant),
  binary sizes, harness startup ms, parse+query ms & RSS for small valid Go,
  small JSON, broken Go (unterminated string/block comment/missing brace/random
  bytes), 100KB/1MB Go/JSON and 10MB/200k-line Go if feasible; incremental
  reparse timing after single-line edit via `ts_tree_edit`+changed ranges;
  query capture counts/limits; memory of tree/RSS; whether worker thread/
  timeout/cancellation is needed; whether first-frame budgets are impacted
  (pilot only, measured).
- Document integration assessment: recommended grammar subset/build policy
  (separate object libs/lazy init/host incremental build ≤2s), host renderer
  API needed (spans from query), fallback for oversized/timeout/unsupported,
  risks/owner decisions (vendoring/D21/build budget/grammar size). Include
  exact reproduce commands and a script (`run.sh`/bench script) so lead can
  rerun. Do not claim tree-sitter integrated; it is a pilot. Commit branch
  agent/trich-m7t17; lead decides selective merge.

## Acceptance

Pilot compiles standalone and runs all cases above; results recorded in
README/Evidence with real measured numbers (not estimates); broken/invalid
input recovers/terminates without crash/hang; report branch/commits, commands/
results, sizes/timings/RSS, recommendation/risks, files changed. Never push.

## Evidence

Status: **pilot complete; not integrated** (host/logic-go/bin/m5/root docs
untouched; only `syntax-pilot/**` + this Evidence appended).
Branch `agent/trich-m7t17`; commits `fe3280d74` (pinned vendor v0.27.3 runtime +
Go v0.25.0 / JSON v0.24.8 / C v0.24.2, NOTICE + SHA256SUMS) and `66a94d01c`
(harness, Makefile, fixtures, run/bench/build scripts, README, results). Lead
decides selective merge.

Files added: `syntax-pilot/{README.md,NOTICE.md,Makefile,
harness/syntax_pilot.c,gen_queries.py,fixtures/*,run.sh,bench.sh,bench.py,
measure_build.sh,.gitignore,results/{bench.json,bench.txt,build.txt,sizes.txt},
vendor/tree-sitter*/**}`. Pinned sources/URLs/commits/archive SHA-256/licenses
in `NOTICE.md` + `vendor/SHA256SUMS` (109 vendored files; all MIT; no scanner.c
in these pins; ABI Go 15/JSON 14/C 15 compatible with runtime 15/min 13).

### Commands (reproduce; cwd `syntax-pilot`)

```sh
make -j1                 # -O2 standalone build: runtime + Go + JSON + C + harness
./run.sh                 # PASS: class mapping, broken recovery, incremental, timeout
./bench.sh               # regenerate fixtures + results/bench.{json,txt}
./measure_build.sh       # clean/incremental -O0/-O2 timings -> results/build.txt
./build/syntax-pilot --lang go --stats fixtures/small.go
./build/syntax-pilot --lang go --incremental --quiet --stats build/fixtures/1mb.go
./build/syntax-pilot --lang go --timeout-ms 1 --quiet --stats build/fixtures/10mb.go
```

`./run.sh` PASS (final run): small Go captures 22 classes comment/keyword/
string/number/type/function/variable, `unknown_capture_names=0`; JSON 15
captures; C 48 captures; broken unterminated string/comment/missing brace and
4 KiB random bytes all exit 0, `root_has_error=true`, no crash/hang; incremental
1 changed range; timeout cancels cleanly.

### Measured numbers (shared container, gcc 12.2.0 x86_64, 8 CPUs, `-j1`)

Vendored source bytes: runtime 909,138 (src 857,710 + api.h 50,348), Go
1,816,589 (parser.c 1,572,685), JSON 62,657 (parser.c 27,668), C 4,172,118
(parser.c 3,872,012); total 6,972,397 B / 110 files (Go+JSON only ~2.79 MB).

Build: clean full `-O2` 6.09 s wall / 5.70 s user+0.15 s sys / 146,936 KiB RSS;
clean full `-O0` 1.72 s / 1.49 s CPU; incremental harness `-O2` 0.29 s wall /
0.20 s CPU (incremental harness `-O0` 0.07 s); incremental runtime `-O2` 4.53 s;
incremental Go/JSON/C grammar 0.50/0.09/0.53 s. Objects: runtime 274,000 B, Go
234,376 B, JSON 10,408 B, C 641,600 B, harness 29,200 B; binary 1,090,104 B
`-O2` (`size` 1,041,851 text + 7,544 data + 48 bss), 1,149,232 B `-O0`.
Startup (`--version` 40 spawns): median 1.5842 ms (min 1.2989/max 2.0924;
includes Python spawn overhead).

Runtime medians (ms unless noted; `total` includes read + query_new + parse +
query + teardown; RSS from `/proc/self/status`; full table `results/bench.txt`):
- small valid Go 140 B: parse 0.040, query_new 2.051, query 0.025, total 2.155,
  2,568 KiB peak RSS, 22 captures. Small JSON 87 B: 0.018 / 0.024 / 0.017 /
  total 0.088, 2,100 KiB, 15 captures. Small C 161 B: 0.064 / 3.898 / 0.037 /
  total 4.033, 3,252 KiB, 48 captures.
- broken Go unterminated string 0.039 ms parse, comment 0.106, missing brace
  0.032 (root_has_error true; no crash). Random 4 KiB Go: parse 13.733, query
  0.634, total 16.598 ms, 2,588 KiB, 788 captures; random 100 KiB Go: parse
  228.476, query 29.651, total 268.673 ms, 15,738 KiB, 25,815 captures,
  root_has_error true. Manual 1 MiB random Go with
  `--timeout-ms 3000` hit deadline at 3,001 ms (RSS ~30 MiB) -> cancelled, exit
  0; `--timeout-ms 200` on 1 MiB random Go cancels at 200.134 ms.
- 100 KB Go (7,265 lines): parse 17.274, query_new 2.163, query 11.517, total
  32.172, 6,886 KiB, 20,983 captures. 1 MB Go (69,986 lines): 191.110 / 2.430 /
  118.555 / total 330.068, 47,384 KiB, 202,177 captures. 10 MB Go (660,917
  lines): 2,254.118 / 2.595 / 1,810.920 / total 4,533.585, 430,384 KiB,
  1,909,311 captures. 200k-line Go (13,488,768 B): 1,300.137 / 3.843 / 856.325
  / total 2,211.691, 178,836 KiB, 999,991 captures. 100 KB JSON: 24.146 /
  0.041 / 19.531 / total 45.995, 6,402 KiB. 1 MB JSON: 243.707 / 0.042 /
  195.210 / total 474.065, 44,976 KiB.
- Incremental (`ts_tree_edit` insert `'x'` at middle line + old-tree reparse +
  `ts_tree_get_changed_ranges`): small Go 0.128 ms (1 range/85 B), 100 KB
  0.886 ms (1 B), 1 MB 8.832 ms (1 B), 10 MB 91.082 ms (1 B) vs full parses
  0.065/27.9/276.9/2,721 ms (~2–3% of full parse). Windowed query
  `--range 0:4096` on 10 MB: 906 captures / 0.829 ms vs full 1.91M / 1.81 s
  (parse still 2.63 s; 10 MB tree teardown ~190 ms).
- Timeout/cancel: `--timeout-ms 1` on 10 MB parse cancels in 1.025 ms, total
  10.010 ms, exit 0; progress callbacks on parse and query work. Query captures
  unbounded (10 MB 1.91M captures); host must cap spans per window.
- Shared-host note: timings collected while M7-T14/M7-T15 ran; an earlier run
  was ~1.3–1.5x faster (10 MB parse 1.77 s/query 1.06 s); treat as shared
  container medians. Raw per-case min/max in `results/bench.json`.

### Integration assessment / recommendation

- **Grammar subset:** Go + JSON first (Go primary, JSON tiny/0.04 ms query
  init); C optional as separate lazy object/query (~4 ms query init, 4.17 MB
  vendor) only when `.c/.h` opened. Don't vendor others speculatively.
- **Build policy:** separate objects/static archives; host-only incremental
  0.29 s wall/0.20 s CPU passes D12 ≤2 s/≤4 s, but clean full `-O2` 6.09 s/
  5.70 s CPU and runtime rebuild 4.53 s exceed it if in every host build.
  Recommend prebuilt/cached runtime+grammar object archives keyed by pinned
  vendor hashes, linked by host; owner D21 decision on vendoring/build exception
  (trim C saves ~4.17 MB).
- **Lazy init:** create query once per used language off first frame (Go
  ~2–3.5 ms, C ~3.9–7.5 ms, JSON ~0.02–0.04 ms), cache; trees per buffer/
  revision; query cursor limited to visible byte range.
- **First-frame budget:** current cold native first frame ~6–10 ms (STATUS);
  D12 cold ≤50/≤80 ms. Small Go synchronous cost 2.15 ms + ~2.2 MiB (~30% of
  current cold frame); JSON 0.09 ms; 100 KB Go 32.2 ms / 6.9 MiB (>50% budget);
  1 MB Go 330 ms / 47 MiB; 10 MB 4.5 s / 430 MiB. Never parse/query first frame
  synchronously for non-tiny buffers; defer or worker with deadline.
- **Worker/timeout:** required for large/malformed files: 10 MB parse blocks
  2.25 s, 1 MiB random Go exceeded 3 s until cancelled. Use worker + progress
  callback cancellation; cancelled parse returns NULL -> fallback. Incremental
  + windowed query make edits 0.9–91 ms; huge trees are ~43x source RSS and
  teardown ~190 ms.
- **Host renderer API needed:** `syntax_spans(revision, byte_range)` returning
  sorted non-overlapping `{byte_start, byte_end, class}` incl plain gaps (UTF-8
  bytes mapped through host `expand_line`/glyph clusters, shaping intact);
  edit/apply `TSInputEdit` + changed ranges; query window + span/capture cap;
  language detection/lazy load; `--no-syntax` bypass; deterministic log.
  Query captures currently overlap/nest (Go func names function+variable, JSON
  keys string.special.key+string) -> deterministic precedence/merge policy
  needed on host; predicates (`#match?`) are not evaluated in C harness.
- **Fallback:** unsupported -> M7-T13 lexical/plain; timeout/cancel -> lexical/
  plain + retry/backoff; oversized (1 MB already 330 ms/47 MiB, 10 MB 4.5 s/
  430 MiB) -> windowed parse/lexical or explicit cap; cap spans/captures per
  window. Exact thresholds/worker design and D21 vendoring/build/language
  priority are owner decisions.

Limitations: pilot only (not integrated, no host pixel/display measurement);
single-threaded harness; synthetic middle-line single-char incremental edit;
shared-host timing variance; predicates unevaluated; raw overlapping captures;
no scanners; UTF-8 only; trees not thread-safe; C query init cost; random large
Go can take seconds without timeout. Full detail/commands in
`syntax-pilot/README.md`.
