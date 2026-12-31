# M7-T17/M7-T20 — Tree-sitter feasibility + capture-normalization pilot

**Pilot evidence only; tree-sitter is not integrated into the host, logic-go,
bin, or m5.** This directory builds against the pinned C runtime and Go/JSON/C
generated grammars in the shared `../syntax/vendor/` tree (the production tree
is a superset), builds a standalone C harness, maps highlight captures to the
planned token classes, and records measured build/runtime/memory/recovery
numbers for the lead/owner decision (D21). M7-T20 extends the isolated harness
with deterministic per-line span normalization, predicate evaluation,
caps/fallback, and real-file quality/coverage evidence (see the M7-T20 section
below). Nothing outside `syntax-pilot/**` (plus the appended Evidence section
on the task card) was changed.

## Pinned upstream sources

Full URLs, tag/commit pins, archive checksums, licenses, and per-file SHA-256s
are in [NOTICE.md](NOTICE.md) and `../syntax/vendor/SHA256SUMS`. The table
records the original M7-T17 pilot subset and sizes; those files now live once
in the shared production vendor tree.

| Component | Pin | Vendored bytes | Files | License |
| --- | --- | ---: | ---: | --- |
| tree-sitter runtime | v0.27.3 `a1e07467b9bcfffe154936c496450ef0f7c0e80a` | 909,138 | 85 | MIT |
| tree-sitter-go | v0.25.0 `1547678a9da59885853f5f5cc8a99cc203fa2e2c` | 1,816,589 | 8 | MIT |
| tree-sitter-json | v0.24.8 `ee35a6ebefcef0c5c416c0d1ccec7370cfca5a24` | 62,657 | 8 | MIT |
| tree-sitter-c (optional) | v0.24.2 `b780e47fc780ddc8da13afa35a3f4ed5c157823d` | 4,172,118 | 8 | MIT |
| **Total vendor** | | **6,972,397** | **110** | MIT |

Runtime bytes include `src/` (857,710 B, including `unicode/` 92,969 B and
`wasm-stdlib/` 188,076 B) and `include/tree_sitter/api.h` (50,348 B). Go is
dominated by `parser.c` (1,572,685 B); C by `parser.c` (3,872,012 B); JSON by
`parser.c` (27,668 B). `grammar.js`/`src/grammar.json` are kept for provenance
only (not compiled). None of these grammar pins has a `scanner.c`. Generated
parser ABI versions: Go 15, JSON 14, C 15; runtime language version 15 with
minimum compatible 13. Exact vendored sizes are in `results/sizes.txt`.

## Layout and harness

- `../syntax/vendor/` — shared pinned runtime + grammars (upstream files
  unmodified); the pilot keeps no separate copy.
- `harness/syntax_pilot.c` — standalone C11 harness. Parses UTF-8 bytes with
  `ts_parser_parse_with_options`, builds the embedded `highlights.scm` query
  (or `--query PATH`), evaluates supported query predicates, runs
  `ts_query_cursor_next_capture`, and prints raw captures as
  `start_byte<TAB>end_byte<TAB>class<TAB>capture_name` on stdout. M7-T20 adds
  `--spans` (`line<TAB>start_byte<TAB>end_byte<TAB>class`, dense non-overlapping
  per-line spans), `--quality` (normalization metrics in the stats JSON, implies
  `--stats`), and `--max-captures`/`--max-spans`/`--max-spans-per-line` caps.
  `--stats` writes one JSON timing/memory/quality line on stderr; `--quiet`
  suppresses capture/span lines while still iterating/counting them. Supports
  file or stdin (`-`), `--lang go|json|c|plain|auto` (auto from
  `.go/.json/.c/.h`, else plain), `--incremental [--edit-line N]`,
  `--timeout-ms N`, `--range START:END` (query cursor + span byte window),
  `--no-query`, `--query PATH`.
- `engine/trich_syntax.h` / `engine/trich_syntax.c` — M7-T21 reusable C engine
  adapter (`trich_syntax_*`) wrapping the vendored runtime + Go/JSON/C grammars;
  static library `build/libtrich_syntax.a`. See the M7-T21 section below for API
  invariants, thread/timeout model, limitations and host integration outline.
- `engine/engine_test.c`, `engine_check.sh` — M7-T21 engine self-tests,
  harness-parity span diffs, repeated SHA-256 determinism checks, 1MB/10MB
  timing/RSS benchmark, worker 10MB cancel/timeout and repeated cycles.
- `Makefile` — compiles runtime, each grammar, harness, engine library/tests, and
  links statically (`-static` is not requested; it links system libc only, no
  tree-sitter shared library).
- `queries/` — M7-T25 additive `{go,c,json}.scm` supplements appended after the
  pinned vendor queries by `gen_queries.py` (both harness and engine use the
  same generated header).
- `palette/` / `palette_check.sh` — M7-T25 offline Solarized dark/light token
  palette proposal (`solarized_tokens.json`, `palette.py`, `README.md`) with
  WCAG contrast/distinctness checks; writes `results/palette.txt`.
- `fixtures/` — small Go/JSON/C, M7-T25 quality reproductions and broken-Go
  fixtures.
- `bench.py` / `bench.sh` — deterministic fixture generation + medians;
  writes `results/bench.json` and `results/bench.txt` (M7-T17 raw benchmark;
  M7-T20 normalization quality lives in `quality.py`/`quality.sh` and
  `results/quality.{json,txt}`).
- `measure_build.sh` — clean/incremental `-O0`/`-O2` compile timings;
  writes `results/build.txt` and restores an `-O2` build.
- `run.sh` — smoke/acceptance checks: class mapping, broken inputs terminate,
  incremental changed ranges, cancellation; invokes `check_normalize.sh`
  unless `SKIP_NORMALIZE=1`.
- `check_normalize.sh` — M7-T20/M7-T25 normalization checks: dense/merged
  invariants, multi-line/UTF-8/invalid/random/CRLF/empty inputs, caps/degrade,
  range windows, predicates, timeout fallback, determinism and fixed capture
  reproductions (Go package/const/rune, C preprocessor/char, broken syntax).
- `quality.py` / `quality.sh` — real/generated/broken/random quality and
  coverage runs with repeated-run determinism and dense-span validation;
  writes `results/quality.{json,txt}`.
- `results/` — raw measured outputs committed as evidence.

### Capture → token class mapping

| Query capture base (before `.` or `:`) | Token class |
| --- | --- |
| `comment` | `comment` |
| `keyword` | `keyword` |
| `operator`, `delimiter` | `operator` (operator/punctuation) |
| `string`, `escape` | `string` |
| `number` | `number` |
| `type`, `constructor` | `type` |
| `function`, `method` | `function` |
| `variable`, `property`, `field`, `parameter` | `variable` |
| `constant`, `boolean` | `constant` |
| `regexp` | `regexp` |
| `preproc`, `preprocessor` | `preprocessor` |
| `meta`, `label` | `meta` |
| `error`, `invalid` | `error` |
| unknown | `plain` (unknown is counted) |

All capture names in the vendored Go/JSON/C `highlights.scm` queries map with
`unknown_capture_names=0`: Go has `function`, `function.builtin`,
`function.method`, `type`, `property`, `variable`, `operator`, `keyword`,
`string`, `escape`, `number`, `constant.builtin`, `comment`; JSON has
`string.special.key`, `string`, `number`, `constant.builtin`, `escape`,
`comment`; C has `variable`, `constant`, `keyword`, `operator`, `delimiter`,
`string`, `number`, `property`, `label`, `type`, `function`, `function.special`,
`comment`. Note `regexp`, `preprocessor`, `meta` (except C `@label`) and
`error` have no captures in these three embedded queries, so their span counts
are 0 unless a custom `--query` uses them. Raw captures are emitted in
query-cursor order without overlap resolution; M7-T20 adds deterministic
normalization and predicate evaluation described below.

## Build measurements

Environment: Linux 7.0.0-44-generic x86_64, gcc 12.2.0, 8 CPUs, `-j1`, from
`results/build.txt`.

| Measurement | Wall | User CPU | Sys CPU | Max RSS |
| --- | ---: | ---: | ---: | ---: |
| clean full build `-O2` (runtime+Go+JSON+C+harness) | 6.09 s | 5.70 s | 0.15 s | 146,936 KiB |
| clean full build `-O0` | 1.72 s | 1.49 s | 0.10 s | 77,056 KiB |
| incremental harness only `-O2` (touch `.c` + link) | 0.29 s | 0.20 s | 0.02 s | 38,164 KiB |
| incremental harness only `-O0` | 0.07 s | 0.06 s | 0.01 s | 31,544 KiB |
| incremental runtime `-O2` (touch lib.c) | 4.53 s | 4.42 s | 0.07 s | 146,904 KiB |
| incremental Go grammar `-O2` | 0.50 s | 0.42 s | 0.03 s | 53,600 KiB |
| incremental JSON grammar `-O2` | 0.09 s | 0.07 s | 0.01 s | 32,936 KiB |
| incremental C grammar `-O2` | 0.53 s | 0.45 s | 0.03 s | 69,712 KiB |

Per-component clean `-O2` compiles and sizes (separate object files):
runtime `tree-sitter.o` wall 4.61 s, 274,000 B; Go parser 0.49 s, 234,376 B;
JSON parser 0.07 s, 10,408 B; C parser 0.47 s, 641,600 B; harness 0.27 s,
29,200 B; link 0.03 s. Final standalone binary: **1,090,104 B** (`-O2`),
`size` text 1,041,851 B + data 7,544 B + bss 48 B; `-O0` binary 1,149,232 B.
(Note: the per-component sequential run's sum is slightly above the parallel
order/first-run variance; the clean full `-O2` was 6.09 s and final restored
build 6.20 s.)

## Runtime benchmark

`./bench.sh` generates fixtures under `build/fixtures/` deterministically with
Python `random.Random(20261220)`, runs each case multiple times and records
medians in `results/bench.json` / `results/bench.txt`. Startup is measured
externally as 40 `build/syntax-pilot --version` process spawns (median **1.5842
ms**, min 1.2989, max 2.0924, n=40; includes Python subprocess spawn overhead).
All timings are milliseconds; RSS columns are KiB (`VmRSS` / `VmHWM` from
`/proc/self/status`, not inherited `ru_maxrss`). `total_ms` includes file read,
query compilation, parse, query, and tree teardown; `parse_ms` is the parse call
only and `query_ms` is cursor exec + capture iteration only. This ran while
M7-T14/M7-T15 work was active in the shared container; earlier repeated run
showed ~1.3–1.5× faster parse/query medians (e.g. 10 MB Go parse 1.77 s / query
1.06 s), so treat absolute values as shared-host measurements, not isolated
CPU. Raw JSON includes per-case min/max and run counts.

| Case | Bytes | Lines | Captures | parse ms | query_new ms | query ms | total ms | RSS KiB | root error | incremental ms | changed ranges/bytes |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- | ---: | --- |
| small Go (valid) | 140 | 10 | 22 | 0.040 | 2.051 | 0.025 | 2.155 | 2,568 | no | — | — |
| small JSON (valid) | 87 | 6 | 15 | 0.018 | 0.024 | 0.017 | 0.088 | 2,100 | no | — | — |
| small C (valid) | 161 | 11 | 48 | 0.064 | 3.898 | 0.037 | 4.033 | 3,252 | no | — | — |
| Go unterminated string | 74 | 6 | 10 | 0.039 | 2.038 | 0.015 | 2.131 | 2,568 | **yes** | — | — |
| Go unterminated block comment | 102 | 6 | 15 | 0.106 | 2.075 | 0.020 | 2.244 | 2,552 | **yes** | — | — |
| Go missing brace | 79 | 5 | 10 | 0.032 | 2.036 | 0.013 | 2.117 | 2,560 | **yes** | — | — |
| Go random bytes 4 KiB | 4,096 | 27 | 788 | 13.733 | 2.058 | 0.634 | 16.598 | 2,588 | **yes** | — | — |
| Go random bytes 100 KiB | 102,400 | 408 | 25,815 | 228.476 | 2.283 | 29.651 | 268.673 | 15,738 | **yes** | — | — |
| Go 100 KB | 102,430 | 7,265 | 20,983 | 17.274 | 2.163 | 11.517 | 32.172 | 6,886 | no | 0.886 | 1 / 1 |
| Go 1 MB | 1,048,670 | 69,986 | 202,177 | 191.110 | 2.430 | 118.555 | 330.068 | 47,384 | no | 8.832 | 1 / 1 |
| Go 10 MB | 10,485,774 | 660,917 | 1,909,311 | 2,254.118 | 2.595 | 1,810.920 | 4,533.585 | 430,384 | no | 91.082 | 1 / 1 |
| Go 200k lines / 13.5 MB | 13,488,768 | 200,000 | 999,991 | 1,300.137 | 3.843 | 856.325 | 2,211.691 | 178,836 | no | — | — |
| JSON 100 KB | 102,460 | 855 | 20,472 | 24.146 | 0.041 | 19.531 | 45.995 | 6,402 | no | — | — |
| JSON 1 MB | 1,048,646 | 8,520 | 204,432 | 243.707 | 0.042 | 195.210 | 474.065 | 44,976 | no | — | — |
| small Go incremental | 140 | 10 | 22 | 0.065 | 3.462 | 0.042 | 3.767 | 2,512 | no | 0.128 | 1 / 85 |
| Go 100 KB incremental | 102,430 | 7,265 | 20,983 | 27.901 | 3.432 | 16.741 | 51.780 | 7,090 | no | 0.886 | 1 / 1 |
| Go 1 MB incremental | 1,048,670 | 69,986 | 202,177 | 276.900 | 3.442 | 164.245 | 501.649 | 49,100 | no | 8.832 | 1 / 1 |
| Go 10 MB incremental | 10,485,774 | 660,917 | 1,909,311 | 2,721.134 | 3.515 | 1,582.219 | 4,909.712 | 448,296 | no | 91.082 | 1 / 1 |
| Go 10 MB `--timeout-ms 1` | 10,485,774 | 660,917 | 0 | 1.025 | 3.354 | 0 | 10.010 | 13,040 | no | — | timed_out=true |
| Go random 1 MB `--timeout-ms 200` | 1,048,576 | 4,204 | 0 | 200.134 | 3.307 | 0 | 209.302 | 21,800 | no | — | timed_out=true |
| Go 10 MB `--no-query` | 10,485,774 | 660,917 | 0 | 2,684.502 | 3.424 | 0 | 3,048.074 | 430,404 | no | — | — |
| Go 10 MB query window 4 KiB | 10,485,774 | 660,917 | 906 | 2,626.032 | 3.174 | 0.829 | 2,979.507 | 430,328 | no | — | range `0:4096` |

Go query-init cost is ~2.0–3.5 ms across all Go runs and is included in
`total_ms`. M7-T17 measured class counts on small fixtures: Go = 1 comment,
6 keyword (incl. 2 operators), 2 string, 1 number, 2 type, 2 function,
8 variable (22 captures; all classes mapped, `unknown_capture_names=0`);
JSON = 10 string, 2 number, 3 constant (15 captures, 0 unknown); C = 4 plain,
8 keyword, 3 string, 3 number, 6 type, 4 function, 10 variable, 10 constant
(48 captures, 0 unknown). M7-T20 evaluates predicates and splits `operator`,
so current raw counts are C = 38 accepted captures / 10 filtered (constant=0)
and Go small keyword=4/operator=2; see `results/quality.txt`.

### Broken/invalid input and cancellation

All broken cases terminate with exit 0 and no crash/hang; tree-sitter recovers
and `root_has_error=true` (unterminated string/comment/missing brace) while
producing captures. Random bytes with NULs/invalid UTF-8 also recover without
crash. Random *Go* recovery cost is superlinear-ish in practice: 4 KiB = 13.7
ms, 100 KiB = 228.5 ms parse + 29.7 ms query, and a manual 1 MiB random Go run
with `--timeout-ms 3000` hit the deadline at 3,001 ms (RSS ~30 MB) — proving
large malformed input must be bounded/cancelled. `--timeout-ms` uses
tree-sitter 0.27's parse/query progress callbacks (`ts_parser_parse_with_options`
and `ts_query_cursor_exec_with_options`); `--timeout-ms 1` on 10 MB cancels
parse in 1.03 ms and returns cleanly, and `--timeout-ms 200` on 1 MiB random Go
cancels at 200 ms. The 10 MB full parse can also be cancelled after reading
`read_ms` ~5 ms; query cancellation is likewise supported by the callback.

### Incremental reparse and windowed query

`--incremental` edits the old tree with `ts_tree_edit` (inserts `'x'` at the
start of the middle line, or `--edit-line N`), reparses with the old tree, and
calls `ts_tree_get_changed_ranges`. Single-line reparse is **0.13 ms** (small),
**0.89 ms** (100 KB), **8.8 ms** (1 MB), **91 ms** (10 MB) versus full parses of
0.07/27.9/276.9/2721 ms (~2–3% of full parse), with one changed range (85 bytes
on small Go because the edit changed a declaration; 1 byte on large files where
the edited line was a comment/top-level token and the rest of the tree was
reused). Querying a 4 KiB byte window (`--range 0:4096`) on 10 MB gives 906
captures in 0.83 ms versus 1,909,311 captures in 1.81 s for the full query;
parsing still dominates (2.63 s), and tree deletion costs ~190 ms on 10 MB.
Capture counts have no fixed library limit in this harness (cursor streaming);
10 MB Go produced 1.91 M captures and 430 MB peak RSS.

## Integration assessment (recommendation, not implemented)

### Recommended grammar subset and build policy

1. **Phase 1 grammars: Go + JSON.** Go is the primary editor language and the
   JSON grammar is tiny (62,657 B vendor, 27,668 B parser, 0.07 s compile,
   0.04 ms query compile, 0.02 ms parse on a small doc). C is feasible to keep
   vendored as an optional third language (0.47 s compile, 641,600 B object,
   ~4 ms query compile) but adds 4.17 MB of vendored source (60% of vendor
   bytes) and should be a separate object/query initialized lazily only when a
   `.c/.h` buffer is opened. Add other M7-T13 languages per owner priority
   after measuring their parser.c size/compile/query init; don't vendor C++ or
   large grammars speculatively.
2. **Build policy for D12/D21:** compile runtime + each grammar as separate
   objects/static archives; never rebuild tree-sitter for host-only changes.
   - Host-only incremental (`touch harness`/host `.c` + link): **0.29 s wall /
     0.20 s user CPU**, inside the ≤2.0 s wall / ≤4.0 s CPU incremental host
     budget.
   - Runtime `lib.c` is the expensive object: **4.61 s** per clean compile
     (`-O2`), **4.53 s** incremental if touched; Go/JSON/C parsers are
     0.5/0.07/0.5 s. A full clean `-O2` build is **6.09 s wall / 5.70 s CPU**,
     which exceeds the 2 s/4 s incremental gate if made part of every host
     build. `-O0` builds in 1.72 s (1.49 s CPU) but binary is 1.15 MB vs 1.09 MB
     and tree-sitter runtime performance was not measured at `-O0`.
   - Recommended: a dedicated, cached grammar/runtime build (object files or a
     static `libtree-sitter.a` + grammar archives built once by a separate
     target/CI/dev-image step, keyed by pinned vendor hashes), linked into the
     host; host rebuilds then pay only link (~0.03 s) + harness code, keeping
     D12 incremental budget. Owner must accept the D21 vendoring/build budget
     exception or trim the subset (dropping C saves ~4.17 MB vendor and ~4 ms
     lazy query init).
3. **Lazy init/cache:** create `TSParser` cheaply; compile each language's
   highlight query once on first use and cache it. Query compile is the only
   notable fixed cost: Go **~2.0–3.5 ms**, C **~3.9–7.5 ms** (observed 3.9 ms
   median in final run), JSON **~0.02–0.04 ms**. Do this lazily off the first
   frame (or in the worker) and never eagerly for unused languages. Trees are
   per-buffer/per-revision and query cursors can be bound to the visible byte
   range so rendering only scans visible lines.

### First-frame budget impact

Current native cold first-frame medians in `STATUS.md` are ~6–10 ms (M4/M5
headless), with D12 cold budget ≤50 ms median / ≤80 ms max; warm ~4.5–5.3 ms.
Measured syntax impact if done synchronously before first frame:

- Small Go: **2.15 ms total** (mostly 2.05 ms query compile) and ~2.2 MiB RSS;
  ~4% of the 50 ms budget, but ~30% of a 6–10 ms current cold frame.
- Small JSON: **0.09 ms total**, ~2.1 MiB RSS (negligible).
- Small C: **4.03 ms total** (query compile 3.9 ms), ~2.6 MiB RSS.
- 100 KB Go: **32.2 ms** total, ~6.9 MiB RSS (~64% of the 50 ms budget,
  >3× current cold frame); 1 MB Go: **330 ms**, ~47 MiB; 10 MB Go: **4.5 s**,
  ~430 MiB (read 4.8 ms, parse 2.25 s, query 1.81 s, teardown 219 ms).
- JSON scales similarly: 100 KB 46 ms / 6.4 MiB; 1 MB 474 ms / 45 MiB.

**Recommendation:** never parse/query synchronously on the first-frame path for
non-tiny buffers. Either defer syntax until after first present, or run it in a
bounded worker with a deadline and publish spans on a later frame. Query compile
(Go ~2–3.5 ms) can be lazy and overlapped; small JSON/Go parse itself is tens of
microseconds, so a budgeted small-buffer fast path is possible, but a hard size
or time cap plus fallback is required.

### Worker thread / timeout / cancellation

A synchronous parse blocks the caller: 10 MB takes 2.25 s parse + 1.81 s query
(2.68 s parse-only), and malformed 1 MB random Go exceeded 3 s before cancel.
Therefore:
- Use a **worker** (host thread or service-side async task) for parse/query so
  the render/event loop and first frame never block.
- Use **cooperative timeout/cancellation** via `TSParseState.progress_callback`
  / `TSQueryCursorState.progress_callback` and `ts_parser_parse_with_options` /
  `ts_query_cursor_exec_with_options`; measured cancellation returns cleanly in
  ~1 ms (`--timeout-ms 1` on 10 MB) and ~200 ms (`--timeout-ms 200` on 1 MiB
  random Go), exit 0, no crash. Treat a cancelled parse (tree == NULL) as
  timeout/fallback, not an error dialog.
- **Incremental** use `ts_tree_edit` + old-tree reparse + `ts_tree_get_changed_ranges`
  makes single-line edits 0.9–91 ms depending on size (~2–3% of full parse);
  combine with windowed query (`ts_query_cursor_set_byte_range`) for visible
  lines. For huge files/windowed buffers, consider parsing only included ranges
  (`ts_parser_set_included_ranges`) or falling back to the M7-T13 bounded
  lexical scanner; full 10 MB trees are ~430 MiB and take ~190 ms just to
  delete.
- Query cursor has no built-in capture cap; cap spans/captures per window in
  the host and degrade to plain/lexical if exceeded. 1.91 M captures on 10 MB
  show full-file query is not frame-safe.

### Host renderer API needed (for M7-T18 / M7-T13)

The engine should expose byte spans, not render directly:

1. Per buffer/revision/language: `syntax_spans(revision, byte_range) ->
   [{byte_start, byte_end, class}]`, sorted, non-overlapping, covering plain
   gaps. Map query captures through the class table above with deterministic
   specificity/overlap resolution (query captures can nest/duplicate). Keep
   byte ranges in UTF-8 so the host can map through its existing `expand_line`
   glyph-cluster transformation without breaking shaping/kerning/cursor.
2. Per edit: apply the same `TSInputEdit` byte + `TSPoint` to tree, reparse in
   worker with timeout, return changed ranges; invalidate/requery only visible
   or changed lines.
3. Query window support (`ts_query_cursor_set_byte_range`) and per-window
   capture cap; plain/fallback spans when query fails/timeouts/unsupported.
4. Language mapping from extension/title (Go/JSON first; C/others lazily);
   `--no-syntax` bypass; deterministic log line with spans/ms/state similar to
   M7-T13.

### Fallback and owner decisions (D21)

- **Fallback:** unsupported language → M7-T13 lexical/plain; parse/query
  timeout or cancellation → lexical/plain for that frame and retry/backoff;
  oversized files (evidence: 1 MB already ~330 ms / 47 MiB, 10 MB ~4.5 s /
  430 MiB) → windowed parse/lexical or explicit cap; malformed large files →
  cancellation/deadline always; cap captures/spans per window. Exact size/time
  thresholds are an owner decision; a conservative starting point is a small
  synchronous/budgeted path only for after-first-frame tiny buffers and
  worker+deadline for everything else.
- **Owner decisions needed:** (a) D21 accept vendoring tree-sitter runtime +
  Go/JSON parsers (~6.97 MB with Go+JSON+C; **~2.8 MB for Go+JSON only**), and
  whether to retain C; (b) build-budget policy exception/cached object archives
  so clean 6.09 s/5.70 CPU runtime+runtime compile doesn't break D12 host
  incremental ≤2 s/≤4 s; (c) language priority beyond Go/JSON; (d) worker
  design/thresholds and whether to integrate in M7-T18 behind host renderer
  spans.

### Risks and limitations

- Pilot only, single-threaded harness; not integrated, no host pixel/renderer
  measurements, no real-display timings.
- Timings are shared-container medians under concurrent M7-T14/M7-T15 load;
  variances ~1.3–1.5× observed; no CPU pinning.
- M7-T17 snapshot: query predicates were not evaluated (`#match?` builtins
  still returned) and raw captures overlap/nested; M7-T20 below evaluates the
  documented predicate subset and normalizes captures.
- No external scanners in these pins; future grammars may need `scanner.c`.
- Tree-sitter trees are not safely shared across threads; serialize per
  buffer or confine tree work to one worker thread.
- Full-file trees are memory-heavy (~43× source on 10 MB Go: 430 MiB) and
  teardown is non-trivial (~190 ms at 10 MB). Capture/span caps and windowed
  queries are required for massive files.
- Random binary Go input can take seconds (1 MiB >3 s until cancelled) even
  though small broken Go recovers in <0.2 ms; timeout/worker is mandatory.
- `-O0` runtime performance not benchmarked; `-O2` recommended for parse/query
  speed; C binary/object and query-init costs are larger than JSON.
- UTF-8 bytes only in harness; UTF-16/other encodings not in pilot scope; no
  multi-language injections.
- `results/bench.txt` shows `query_new` only in `results/bench.json`; the table
  above copies the key values.

## M7-T20 — Capture normalization, predicates, quality, and host API notes

### Modes and output

- Default: raw captures unchanged (`start\tend\tclass\tcapture_name`), except
  supported predicates are now evaluated (see below) and `operator` is its own
  class. `results/bench.*` is the historical M7-T17 raw run; rerunning
  `bench.sh` now drops spurious C `@constant` captures (small C 48 -> 38) and
  splits `@operator` from keyword.
- `--spans`: normalize captures into dense non-overlapping per-line spans,
  printed as `<line_1based>\t<start_byte>\t<end_byte>\t<class>` (no raw capture
  lines). `--quiet` suppresses output while still measuring.
- `--quality`: enable normalization metrics and imply `--stats`; raw captures
  are suppressed unless `--spans` is also present. Stats JSON on stderr gains
  `normalize_ms`, overlap/nesting counters, dense-span counts/coverage,
  `span_class_counts`/`span_class_bytes`, `tokens_per_sec`, cap/degrade flags,
  and predicate counters.
- `--max-captures N` (default 500000 normalized, unlimited raw unless set),
  `--max-spans N` (500000), `--max-spans-per-line N` (256).
- `--range START:END` restricts both the query cursor and normalized window;
  explicit ranges are snapped off UTF-8 continuation bytes (`utf8_snap_range`).

### Token-span invariants and precedence (implemented in harness)

Output spans are byte ranges `{line, start, end, class}` over the requested
window `[win_start, win_end)`:

1. **Non-overlapping, sorted, dense**: within each line, spans are sorted and
   tile every line-content byte `[max(line_start,win), min(line_end,win))`
   exactly. Plain spans fill gaps. A line with no content has no spans.
2. **No newline crossing**: spans never include `'\n'`; multi-line nodes
   (block comments, raw strings) are split into per-line pieces. CRLF `\r` is
   part of line content and is covered. Empty files/windows have 0 spans
   (`span_coverage_pct=100` when line_bytes=0).
3. **Canonical merging**: adjacent spans with the same class are merged; no
   zero-length spans are emitted; only byte offsets are used so multi-byte
   UTF-8 tokens stay intact (tree-sitter node boundaries are respected, and
   `--range` edges are snapped off continuation bytes; invalid UTF-8 bytes are
   still densely covered without crashing).
4. **Deterministic precedence** for overlapping/nested captures, highest wins:
   1. narrower **original** node byte span (child/leaf beats parent),
   2. capture name with more dot-separated components (`string.special.key` >
      `string`, `function.builtin` > `function`),
   3. class rank: `error > comment > keyword > string > number > type >
      function > constant > preprocessor > regexp > meta > variable >
      operator > plain` (so C `@constant` beats `@variable` on the same node,
      Go `@function` beats `@variable`),
   4. earlier query `pattern_index`,
   5. lower capture id,
   6. earlier query-cursor streaming order.
   Captures are clipped to the window for coverage but priority uses original
   node length. Raw captures overlapping another accepted capture, strict
   nesting, and exact-span duplicates are counted in stats
   (`overlapping_captures`, `nested_captures`, `equal_span_captures`,
   `overlap_bytes`, `overlap_segments`).

### Predicate evaluation (exact subset)

Evaluated per match before captures are accepted/counted, in both raw and
normalized modes:

| Predicate | Semantics in pilot |
| --- | --- |
| `#match?` / `#not-match?` | regex against captured node text; `match?` true if any node of the capture matches; `not-match?` true if none match (missing capture is vacuously true). POSIX ERE (`REG_EXTENDED`), with `\d`, `\w`, `\s` translated to POSIX classes (inside/outside `[]`). Regex compiled once per query string id. |
| `#eq?` / `#not-eq?` | exact byte comparison of first captured node text against a string literal or first node of another capture; requires the capture(s) present. |
| `#any-of?` / `#not-any-of?` | exact byte comparison of first captured node text against one of the string-literal args (`not-any-of?` requires capture present and none equal). |
| anything else (`set!`, `offset!`, `is?`, `is-not?`, ...) | ignored safely (does not filter) and counted once per pattern predicate in `predicates_unsupported`. |

Limitations: POSIX ERE is not Rust regex (no lookaround, `\b` word boundary,
Unicode property classes, or full escape set); regex compile failure is treated
as non-match for `match?` (match for `not-match?`); multiple nodes per capture
use first-text for equality/any-of and any-node for match?; predicates are
evaluated on the query-cursor capture stream with last-match caching. Embedded
queries use only `#match?` (Go builtins and C uppercase constants); custom
queries exercise all six.

### Caps, timeout, and degradation

- Query/parse timeouts use tree-sitter progress callbacks; normalization checks
  the same deadline every 4096 captures/segments and every 1024 lines. A
  cancelled parse/query/normalize exits 0.
- `capture_cap`: on the next accepted capture beyond `--max-captures`, the
  query loop stops and the window degrades to dense plain spans (one per
  non-empty line).
- `parse_failed`, `parse_timeout`, `query_timeout`, `query_error`, `no_query`,
  `unsupported_language`, `normalize_timeout`: plain dense fallback.
- `span_cap`: span building stops at `--max-spans`; emitted prefix stays
  sorted/non-overlapping/dense, `spans_truncated=true`, coverage reflects the
  prefix (`span_coverage_pct < 100`).
- `line_span_cap`: a line exceeding `--max-spans-per-line` is rolled back to a
  single plain span (`lines_degraded++`), keeping dense 100% coverage.
- Stats report `degraded`, `degrade_reason`, `captures_capped`,
  `spans_truncated`, `lines_degraded`; caps apply after predicate filtering.

### Real-file and generated quality/coverage evidence

Reproduce with `./quality.sh` (writes `results/quality.json` and
`results/quality.txt`, including full class histograms/bytes and span SHA-256
per case). All 19 cases passed repeated-run determinism (static stats fields
identical across every repeat and two `--spans` outputs byte-identical) and
dense-span invariants. Medians from the last run (shared container, gcc
`-O2`, includes query compile in `total`; `tok/s` uses non-plain spans over
`total_ms`):

| Case | Bytes | Lines | Captures (filt) | Overlap/nest/equal | Spans (tok) | Span cov% | Tok cov% | tok/s | parse/query/norm ms | Total ms | Peak KiB | Degraded |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| core.go | 69,559 | 2,889 | 11,314 (790) | 2,605/22/1,386 | 21,141 (9,906) | 100.00 | 75.0 | 365,471 | 14.3/7.2/2.1 | 27.1 | 5,796 | — |
| service.go | 40,830 | 1,533 | 5,874 (130) | 1,042/25/542 | 11,371 (5,307) | 100.00 | 74.5 | 350,376 | 7.4/3.9/1.0 | 15.1 | 4,084 | — |
| views.go | 32,328 | 1,291 | 4,565 (36) | 447/1/257 | 9,139 (4,307) | 100.00 | 73.1 | 366,684 | 5.5/2.8/0.7 | 11.7 | 3,724 | — |
| scenario.go | 20,114 | 920 | 3,416 (366) | 976/25/491 | 6,352 (2,900) | 100.00 | 73.2 | 291,417 | 4.5/2.3/0.5 | 10.0 | 3,648 | — |
| small_go | 140 | 10 | 22 (0) | 4/0/2 | 40 (20) | 100.00 | 79.2 | 8,463 | 0.0/0.0/0.0 | 2.4 | 2,512 | — |
| small_json | 87 | 6 | 15 (0) | 8/0/4 | 28 (11) | 100.00 | 64.2 | 101,094 | 0.0/0.0/0.0 | 0.1 | 2,128 | — |
| small_c | 161 | 11 | 38 (10) | 8/0/4 | 65 (34) | 100.00 | 73.3 | 7,654 | 0.1/0.1/0.0 | 4.4 | 3,220 | — |
| go_100kb | 102,430 | 7,265 | 20,983 (0) | 4,035/0/2,421 | 39,545 (18,562) | 100.00 | 71.2 | 478,950 | 18.3/11.9/3.8 | 38.8 | 8,076 | — |
| go_1mb | 1,048,670 | 69,986 | 202,177 (0) | 38,880/0/23,328 | 381,026 (178,849) | 100.00 | 73.0 | 484,100 | 186.2/117.0/44.6 | 369.4 | 53,680 | — |
| broken_unterminated_string | 74 | 6 | 10 (0) | 5/0/3 | 17 (7) | 100.00 | 38.2 | 2,970 | 0.0/0.1/0.0 | 2.4 | 2,728 | — |
| broken_unterminated_comment | 102 | 6 | 15 (0) | 5/0/3 | 23 (11) | 100.00 | 80.2 | 4,313 | 0.1/0.1/0.0 | 2.6 | 2,544 | — |
| broken_missing_brace | 79 | 5 | 10 (0) | 5/0/3 | 16 (7) | 100.00 | 75.7 | 2,913 | 0.0/0.1/0.0 | 2.4 | 2,480 | — |
| broken_core_truncated | 41,735 | 1,766 | 6,761 (388) | 1,534/0/840 | 12,526 (5,921) | 100.00 | 75.9 | 344,918 | 8.7/4.3/1.2 | 17.2 | 4,264 | — |
| random_4kb | 4,096 | 27 | 788 (0) | 49/48/0 | 1,443 (818) | 100.00 | 49.0 | 43,682 | 15.4/0.7/0.2 | 18.7 | 2,696 | — |
| random_100kb | 102,400 | 408 | 25,813 (2) | 4/0/2 | 29,958 (16,035) | 100.00 | 22.3 | 57,728 | 232.5/31.3/3.4 | 277.8 | 17,746 | line_span_cap |
| random_1mb_timeout_200ms | 1,048,576 | 4,204 | 0 (0) | 0/0/0 | 4,188 (0) | 100.00 | 0.0 | 0 | 200.1/0.0/5.6 | 215.1 | 30,640 | parse_timeout |
| core_window_4kb | 69,559 | 2,889 | 408 (1) | 33/0/19 | 802 (389) | 100.00 | 76.7 | 19,804 | 15.2/0.4/0.6 | 19.6 | 5,288 | — |
| go_1mb_max_captures_100k | 1,048,670 | 69,986 | 100,000 (0) | 0/0/0 | 62,209 (0) | 100.00 | 0.0 | 0 | 195.2/59.1/14.1 | 289.2 | 50,860 | capture_cap |
| small_plain_fallback | 140 | 10 | 0 (0) | 0/0/0 | 8 (0) | 100.00 | 0.0 | 0 | 0.0/0.0/0.0 | 0.0 | 1,880 | unsupported_language |

Real-file class histograms (span counts; bytes and all 19 cases in
`results/quality.txt`/`quality.json`):

| Case | plain | comment | keyword | string | number | type | function | variable | constant | regexp | preprocessor | meta | operator | error |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| core.go | 11,235 | 68 | 989 | 576 | 350 | 411 | 1,187 | 4,255 | 330 | 0 | 0 | 0 | 1,740 | 0 |
| service.go | 6,064 | 35 | 557 | 518 | 101 | 375 | 465 | 2,263 | 200 | 0 | 0 | 0 | 793 | 0 |
| views.go | 4,832 | 47 | 482 | 225 | 93 | 382 | 188 | 1,994 | 148 | 0 | 0 | 0 | 748 | 0 |
| scenario.go | 3,452 | 12 | 248 | 184 | 166 | 84 | 448 | 1,255 | 55 | 0 | 0 | 0 | 448 | 0 |
| go_100kb | 20,983 | 807 | 2,422 | 807 | 1,614 | 2,421 | 1,614 | 6,456 | 0 | 0 | 0 | 0 | 2,421 | 0 |
| go_1mb | 202,177 | 7,776 | 23,329 | 7,776 | 15,552 | 23,328 | 15,552 | 62,208 | 0 | 0 | 0 | 0 | 23,328 | 0 |

### Miscolor / quality examples

Full list with raw snippets in `results/miscolors.txt`; main remaining gaps:

- Go package name (`package main`) is plain (no capture in highlights.scm);
  Go rune literals map to string; Go const names are variable (only
  true/false/nil/iota are constant); selector fields are variable.
- C delimiters `.`/`;` map to operator while Go punctuation stays plain; C
  char literals map to number; C preprocessor directives map to keyword
  (`preprocessor` class unused by embedded queries).
- Broken regions (unterminated string/comment) are recovered and densely
  covered but can be plain or misclassified (no `@error` in highlights.scm,
  so `error` class spans are 0 unless a custom query emits it).
- Unused embedded-query classes: `regexp`, `preprocessor`, `meta` (except C
  `@label`), `error`. JSON keys share the string class (`string.special.key`
  -> string). Doc comments share `comment` (M7-T13 comment/doc class).

### Design notes / invariants for M7-T18 host token-span API

Recommended host contract (pilot evidence; not implemented here):

1. **Span type/invariants:** expose per revision/window sorted non-overlapping
   byte spans `{byte_start, byte_end, class}` with plain gaps filled, spans
   never crossing `\n`, no zero-length or adjacent same-class duplicates
   (canonicalize/merge), byte offsets in UTF-8 buffer coordinates passed
   through `expand_line`/glyph clusters without splitting shaping. Use the
   precedence order above (narrower child > capture-name specificity > class
   rank > pattern id) and skip zero-length captures.
2. **Windows:** accept `byte_range` aligned to line boundaries (or snap off
   UTF-8 continuation bytes as the harness does); restrict the query cursor to
   the window, clip captures, and emit dense spans for the intersected line
   content only. Line numbers in the harness are global 1-based; a host API can
   return just offsets/class and keep lines internal. `core_window_4kb` shows
   408 captures -> 802 spans in 0.31 ms query + 0.43 ms normalize versus full
   core.go 11,314 captures -> 21,141 spans (6.8 + 1.8 ms), so windowing is
   effective; parse remains the dominant cost (14 ms core, 177 ms 1 MB).
3. **Limits/caps:** classify degraded states explicitly (`degraded`,
   `degrade_reason`) and never emit partial/overlapping spans. Per-window caps
   should be the host default (cap captures and spans per visible window;
   `--max-spans-per-line` protects single huge lines by degrading that line to
   plain). On parse/query timeout, query/parse failure, capture cap, or
   unsupported language, fall back to dense plain spans (or M7-T13 bounded
   lexical fallback) for that frame and retry/backoff; on span cap mark
   truncated and fall back. Timeout must cover parse + query + normalization;
   worker thread + deadline remains required for large/malformed files (1 MB
   random cancels at 200 ms; 1 MB valid is ~365 ms total / 54 MB RSS).
4. **Precedence/query setup:** compile each language query once lazily,
   evaluate predicates per match before feeding captures (cache regexes); cap
   query cursor work and consider disabling captures not needed for visible
   classes. Host can extend the query for `(ERROR) @error` and decide whether
   to split preprocessor/doc/regexp/operator punctuation classes explicitly.
5. **Determinism:** same bytes+query+caps must yield byte-identical spans;
   harness QA asserts static stats equality across repeats and SHA-256 equality
   of `--spans` output, plus dense invariant validation against source bytes.
   Keep trees per buffer/revision and serialize worker use (trees not
   thread-safe); incremental edit/query windows from M7-T17 remain the plan.

### M7-T20 limitations

- Pilot only; no host integration or host pixel/renderer test. All timings are
  shared-container medians and vary with host load.
- Predicate support is a POSIX-ERE subset documented above (not full Rust
  regex); unsupported predicates are ignored/fail-open rather than interpreted.
- Capture cap stops the query loop early and degrades the whole window to
  plain; it does not resume from a later capture. Full-file 10 MB still exceeds
  the default 500k capture cap by design; host should use windows.
- Normalization buffers all accepted captures for a window (bounded by
  `max_captures`) and sorts them; memory on 1 MB ~54 MB peak including tree
  (harness), fine for windows but full massive files need worker + window/caps.
- Embedded highlights.scm does not capture ERROR nodes; preprocessor, regexp,
  meta and error classes are mostly unused unless queries are extended.
- `--range` snaps UTF-8 boundaries; arbitrary mid-codepoint byte windows are
  intentionally adjusted rather than splitting a character. Invalid UTF-8 is
  covered as opaque bytes without validation/reencoding.

## M7-T21 — Reusable engine adapter prototype (pilot)

Status: **pilot prototype complete; not integrated into host-wayland/logic-go/bin/m5**.
This section documents the C API under `syntax-pilot/engine/` that factors the
M7-T20 parse/query/normalize/predicate/timeout/cap logic into a reusable static
library; the existing CLI harness remains the oracle and `engine_check.sh`
asserts byte-identical `--spans` output against it on all parity fixtures.

### Files and build

- `engine/trich_syntax.h` — public `trich_syntax_*` API.
- `engine/trich_syntax.c` — implementation: language registry/detection, lazy
  per-instance parser/query/regex cache, `set_text`, incremental
  `apply_edit` with `TSInputEdit` + old-tree reparse + changed ranges,
  `query_range` normalization/predicates/windows/caps/fallback, deadline and
  cancellation callbacks, optional bounded pthread worker.
- `engine/engine_test.c` — C self-tests, `--dump-spans` parity helper, `--bench`.
- `engine_check.sh` — builds the static library, runs self-tests, compares
  engine/harness spans on valid/broken/CRLF/invalid-UTF-8/random/long-line/range
  fixtures, checks repeated SHA-256 span determinism, runs the 1MB/10MB
  timing/RSS benchmark, and records `results/engine.txt`.
- Make targets: `build/libtrich_syntax.a`, `build/engine_test` (also built by
  `make engine`); `make engine-check` runs `engine_check.sh`. `make all` builds
  both the original harness and the static engine library.

### API summary and invariants

- **Lifecycle/config:** `trich_syntax_config_init` sets defaults
  (`max_source_bytes=16 MiB`, `max_line_bytes=1 MiB`, `max_captures=500000`,
  `max_spans=500000`, `max_spans_per_line=256`, `timeout_ms=0` disabled,
  `max_windows=64` per revision; 0 means unlimited for size/windows caps and
  disabled for timeout). `trich_syntax_engine_new/free`, `set_config` (copies;
  query caps immediate, size caps apply on next set/edit), `get_config`.
- **Language registry/detection:** `trich_syntax_language_from_name`,
  `detect_language` (`.go`, `.json`, `.c`/`.h`, everything else `plain`),
  `language_name`, `language_supported`; `go`/`json`/`c` map to embedded
  compiled grammars, unsupported/plain returns dense plain spans with
  `DEGRADED`/`UNSUPPORTED_LANGUAGE`. Per-instance per-language `TSParser`,
  `TSQuery` and regex cache are initialized lazily on first use of that
  language and freed with the engine. No mutable globals.
- **Input model:** `trich_syntax_set_text(engine, data, len, lang)` copies the
  buffer, increments `revision`, resets per-revision window budget, checks
  source/line byte caps before parsing, parses with the configured deadline and
  returns `OK`/`DEGRADED`/`TIMEOUT`/`CANCELLED` (broken syntax recovers and is
  reported by `root_has_error`).
  `trich_syntax_edit_init` builds `{start_byte,old_end_byte,new_end_byte,
  start/old_end/new_end row/col}` plus replacement bytes;
  `trich_syntax_apply_edit` validates bounds, updates the buffer, increments
  revision, calls `ts_tree_edit`, reparses with the old tree, and returns
  changed ranges relative to the new text (or one full range when no old tree
  exists). `trich_syntax_changes_free` releases them.
- **Query:** `trich_syntax_query_range(engine, start, end, expected_revision,
  &spans)` clips `[start,end)` to the buffer and snaps edges off UTF-8
  continuation bytes; `expected_revision != 0` rejects stale calls with
  `STALE_REVISION` (`REVISION_MISMATCH`, no window consumed). The result carries
  `revision`, snapped `window_start/window_end`, `status`, `state`, `reason`,
  deterministic `error[192]`, timings, stats, and spans `{line (1-based),
  start_byte, end_byte, cls}`.
- **Span invariants (identical to M7-T20):** dense, sorted, non-overlapping
  per-line spans tiling the window's line-content bytes; plain fills gaps;
  no newline crossing; adjacent same-class merged; zero-length skipped;
  multi-line nodes split per line; UTF-8 byte boundaries respected (invalid
  bytes covered opaquely); precedence narrower original span > capture-name
  dot count > class rank > pattern id > capture id > streaming order; predicate
  subset `#match?`, `#not-match?`, `#eq?`, `#not-eq?`, `#any-of?`,
  `#not-any-of?` (POSIX ERE translated `\d/\w/\s`); unsupported predicates
  ignored/counted. Spans are byte/class only and independent of brightness/theme.
- **Deterministic states/reasons:** `state` is `OK`, `DEGRADED`, `TRUNCATED`
  or `ERROR`; `reason` distinguishes `unsupported_language`, `max_source_bytes`,
  `max_line_bytes`, `parse_failed`, `parse_timeout`, `query_error`,
  `query_timeout`, `normalize_timeout`, `capture_cap`, `span_cap`,
  `line_span_cap`, `no_query`, `max_windows`, `cancelled`,
  `revision_mismatch`. `capture_cap` / parse/query/normalize timeout / query
  error / unsupported language / max windows produce dense plain fallback for
  the window; `span_cap` emits a valid dense prefix with `TRUNCATED`; per-line
  cap rolls each over-cap line back to one plain span with `LINE_SPAN_CAP`.
- **Caps/windows:** each query consumes one window from the per-revision
  `max_windows` budget (resets on set_text/edit); exceeding it degrades with
  `MAX_WINDOWS`. `set_config`/reset clears the window count. `spans` and
  `changes` use `*_init`/`*_free`.

### Thread, timeout and cancellation model

- Separate engine instances are fully independent and safe to use concurrently
  from different threads (verified with 4 concurrent threads on Go/JSON/C).
  One engine instance is not reentrant: serialize `set_text`/`apply_edit`/
  `query_range` per engine; `tree-sitter` trees are per-instance and never
  shared.
- `timeout_ms` is a wall-clock budget (CLOCK_MONOTONIC) applied to each engine
  operation: the `set_text`/`apply_edit` parse call, and the `query_range`
  query+normalization work; progress callbacks (`ts_parser_parse_with_options` /
  `ts_query_cursor_exec_with_options`) check the deadline, and normalization
  checks it every 4096 captures/segments and 1024 lines. A timed-out call
  returns `TIMEOUT` and `query_range` still emits dense plain fallback spans.
- `trich_syntax_engine_cancel(engine)` sets an atomic cancellation flag that is
  safe to call from another thread while an operation is in flight; cancelled
  calls return `CANCELLED` with plain fallback. The flag resets at the start of
  each public operation.
- **Worker helper:** `trich_syntax_worker_new/free`, `worker_set_text`,
  `worker_apply_edit`, `worker_wait(timeout_ms)`, `worker_cancel`,
  `worker_busy`. One dedicated pthread owns one engine; input bytes and
  replacement are copied at submit. At most one job is in flight (submit while
  busy is rejected), `wait` has a timed wait returning 1 if still running,
  `cancel` sets the worker's external cancel flag and engine cancel, and
  `free` cancels, signals and joins, freeing pending result spans/job buffers
  (bounded lifecycle). Callers must `result_free` consumed results. Verified:
  10MB parse external cancel (~9–13 ms wall, ~278 plain spans in a 4 KiB
  window), 10MB `timeout_ms=1` (~24 ms wall including submit copy), repeated
  cancel/timeout and worker create/destroy cycles restore thread count and keep
  RSS flat.

### Engine check evidence (2026-12-20, shared container, gcc `-O2`)

`./engine_check.sh` PASS: static library contains `tree-sitter.o`, `go_parser.o`,
`json_parser.o`, `c_parser.o`, `trich_syntax.o` and `engine_test` links no shared
tree-sitter library; C self-tests PASS (registry/config, valid Go/JSON/C,
broken/random/invalid-UTF-8/CRLF/empty/newline/long-line, UTF-8 boundary snap,
window clip/max windows, caps/timeout degrade, incremental edits changed ranges
and span updates, cross-engine determinism, 4-thread concurrency, 64
create/destroy cycles RSS stable, worker tests); harness parity PASS on
small_go/small_json/small_c/multiline/broken/CRLF/invalid_utf8/empty/newlines/
longline/random_4kb/range_small/range_utf8 (byte-identical span output); SHA-256
repeats identical for all sampled cases. Median-ish single-run bench from
`results/engine.txt` (shared-host numbers vary):

| Case | Bytes | Parse ms | Query/range ms | Total ms | Spans | Peak RSS KiB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1MB Go full query | 1,048,670 | ~173 | 166 (query 125 + norm 38) | ~340 | 381,026 | ~79,136 |
| 1MB Go incremental edit | 1,048,670 | — | 13 ms edit | — | 1 range / 1 B | — |
| 10MB Go window 4 KiB | 10,485,774 | ~1,691 | 1.4 (query 1.2 + norm 0.2) | ~1,692 | 1,704 | ~441,888 |
| 10MB Go incremental edit | 10,485,774 | — | 189 ms edit | — | 1 range / 128 B | ~452,132 |
| 10MB worker timeout 1 ms | 10,485,774 | — | 24 ms wall | — | 278 plain | ~452,924 |
| 10MB worker external cancel | 10,485,774 | — | ~13–18 ms wall | — | 278 plain | ~453,056 |

`./run.sh` PASS (M7-T17 smoke + M7-T20 normalization checks);
`./check_normalize.sh` PASS; `./quality.sh` PASS (all 19 cases deterministic and
dense; its generated timing files were restored so this change only adds
`results/engine.txt`).

### Host integration outline (for M7-T18 if owner approves)

1. Build/cache the vendored runtime + grammar objects and `libtrich_syntax.a`
   once (pin-keyed); host incremental builds only compile/link its own code.
   Keep C lazy/optional; Go+JSON first matches M7-T17 recommendation.
2. Host creates one `trich_syntax_engine` per buffer (or worker per active
   buffer); language from extension/title (`trich_syntax_detect_language`), with
   `--no-syntax` bypass mapping to plain fallback. Configure caps/windows and a
   deadline; for non-tiny buffers submit text/edits to `trich_syntax_worker`
   (`worker_set_text` / `worker_apply_edit`), poll/wait on the UI loop with a
   small timeout, cancel stale jobs on newer edits, and publish the returned
   spans only if `result.spans.revision` matches the buffer revision.
3. Renderer consumes `{start_byte,end_byte,cls}` in UTF-8 byte coordinates,
   maps through the host's existing `expand_line`/glyph-cluster path (shaping/
   kerning/cursor untouched), and maps class -> theme colour itself; the engine
   never emits colours. Keep a plain fallback path for every DEGRADED/TIMEOUT/
   CANCELLED/unsupported result. On visibility change query only the visible
   byte window(s); on edit use changed ranges to invalidate/requery only
   affected lines/windows. Retention of old tree is inside the engine; host
   must not share an engine across threads except through the worker helper.
4. Log `status/state/reason/error/revision/window/span counts/timings` per
   window (deterministic strings from the API) for the M7-T13 contract.

### Remaining risks and limitations (M7-T21)

- Pilot prototype only; **no host integration** and no pixel/renderer/first
  frame measurements. M7-T18 remains blocked on owner decision.
- Full 10MB parse still takes ~1.7 s and ~440 MB peak RSS (tree-sitter memory
  ~43x source); full-file query is not frame-safe. Host must use windows, caps
  and worker/cancel; `timeout_ms` is per operation, so an overall UI budget may
  be tighter than a worker job's parse+query sum unless the host cancels via
  `worker_cancel`/engine cancel.
- Engine duplicates the M7-T20 normalization/predicate implementation in
  `trich_syntax.c` rather than rewriting the CLI harness on top of the engine
  (harness kept stable as oracle; parity is asserted by `engine_check.sh`). A
  future integration could collapse the two.
- Predicate support is the M7-T20 POSIX ERE subset, not full Rust regex;
  unsupported predicates are ignored/fail-open and counted. Embedded queries
  have no `@error` captures, so `error` class spans are 0; `regexp`,
  `preprocessor`, `meta` are mostly unused; Go package names/const names and C
  delimiters/char literals/preprocessor directives retain the M7-T20
  miscolors (see `results/miscolors.txt`). Broken regions can be plain or
  misclassified.
- Cap degrade strategy is whole-window plain fallback for capture cap/timeout/
  error; span cap truncates to a valid prefix; line cap degrades over-cap lines
  to plain. Host should retry/backoff or fall back to bounded lexical scan.
- C grammar object/vendor size and lazy query compile cost remain (~4 ms for C,
  ~2–3.5 ms Go); `-O2` recommended. Grammars have no external scanners; UTF-8
  bytes only; no multi-language injections/encodings beyond UTF-8.
- Shared-host timings vary; numbers above are single runs recorded in
  `results/engine.txt`, not isolated CPU medians.

## Reproduce

```sh
cd syntax-pilot
make -j1                         # -O2 clean build (runtime + Go + JSON + C)
./run.sh                         # M7-T17 smoke + M7-T20 normalization checks
./check_normalize.sh             # normalization/predicate/caps/timeout checks
./quality.sh                     # real/generated/broken/random -> results/quality.*
./bench.sh                       # M7-T17 raw benchmark (historical results/bench.*)
./measure_build.sh               # build timings -> results/build.txt (restores -O2)
```

M7-T21 engine prototype:

```sh
cd syntax-pilot
make -j1 build/syntax-pilot build/libtrich_syntax.a build/engine_test   # or make -j1
./engine_check.sh                # holds engine checks + writes results/engine.txt
./build/engine_test              # engine self-tests only
./build/engine_test --bench      # 1MB/10MB timing/RSS + worker cancel/timeout
./build/engine_test --dump-spans fixtures/small.go go
./build/engine_test --dump-spans fixtures/small.go go 20 80
```

Direct examples:

```sh
./build/syntax-pilot --lang go fixtures/small.go                    # raw captures
./build/syntax-pilot --lang go --quiet --stats fixtures/small.go    # JSON stats on stderr
./build/syntax-pilot --lang json --quiet --stats fixtures/small.json
./build/syntax-pilot --lang go --incremental --quiet --stats fixtures/small.go
./build/syntax-pilot --lang go --timeout-ms 1 --quiet --stats build/fixtures/10mb.go
./build/syntax-pilot --lang go --range 0:4096 --quiet --stats build/fixtures/10mb.go
./build/syntax-pilot --lang go --spans fixtures/multiline.go        # dense per-line spans
./build/syntax-pilot --lang go --quality --quiet ../logic-go/core.go  # quality stats JSON
./build/syntax-pilot --lang go --spans --range 0:4096 ../logic-go/core.go
./build/syntax-pilot --lang go --spans --max-spans 10 ../logic-go/core.go
./build/syntax-pilot --lang go --query fixtures/query_predicates.scm --spans fixtures/small.go
```

`results/quality.json`/`quality.txt` (M7-T20 normalization/coverage/determinism
evidence), `results/miscolors.txt`, `results/bench.json`/`bench.txt`,
`results/build.txt`, and `results/sizes.txt` are committed evidence.
`../syntax/vendor/SHA256SUMS` and `NOTICE.md` record exact upstream pins
and checksums.
Nothing is pushed; branch `agent/trich-m7t20` is for lead integration.
