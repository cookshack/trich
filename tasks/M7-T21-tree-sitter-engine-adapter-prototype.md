# M7-T21 — Reusable tree-sitter syntax engine adapter prototype (pilot)

Status: done
Owner: agent

## Goal

M7-T17/M7-T20 proved tree-sitter vendoring, capture normalization/predicates,
timing/RSS and degradation in a standalone CLI harness. Factor a clean,
reusable C engine adapter prototype under `syntax-pilot/engine/` so M7-T18
host integration (if owner approves) is mainly wiring + renderer, not
re-designing parse/query/normalize/timeouts/caps. No host integration yet.

## File ownership

Edit only `syntax-pilot/**` and append Evidence card only. Do NOT
edit host-wayland/logic-go/bin/m5/root docs/LEDGER/STATUS/PROTOCOL/DECISIONS.
Runs concurrently with M7-T12 host theme and M7-T16 windowed view. Never push.

## Requirements

- New `syntax-pilot/engine/` C API/header + implementation (static lib or
  compile-in) wrapping vendored runtime + Go/JSON/C grammars:
  - `trich_syntax_*` engine lifecycle/config: language registry/detection
    (`go`, `json`, `c`, unsupported -> plain), lazy per-language parser/query
    init cache, caps (max source bytes/line bytes, max captures/spans,
    max spans per line, parse/query timeout ms, max windows), deterministic
    degrade/truncate state enum/reason, error string, no global mutable state
    per engine instance (thread-safe separate instances).
  - Input model: `set_text`/open, apply incremental edit `{start_byte,
    old_end_byte, new_end_byte, line/col}` with `TSInputEdit`+old-tree reparse
    and changed ranges; or full parse with bounds; return status/timeout.
  - `query_range(start_byte,end_byte,out_spans)` (or line/window range)
    returning dense non-overlapping normalized spans per line/byte range with
    classes/precedence/predicates from M7-T20 (reuse/factor code), clipped to
    range, plus plain fallback/degrade on timeout/error/caps; include content
    revision/window invariants host needs.
  - Optional pthread worker helper: parse/query on worker with timeout/
    cancellation and bounded queue semantics, or document/implement minimal
    safe host callable API; test 10MB timeout cancel and repeated
    parse/edit/cancel cycles without leaked threads/memory.
- Tests/benchmark `syntax-pilot/engine_check.sh`/C tests: valid/broken/random/
  invalid UTF-8/CRLF/long-line, UTF-8 boundary mapping, incremental edit
  changed ranges/span updates, brightness/theme-independent spans, window
  range clip, caps/timeout degrade, deterministic repeat SHA256, repeated
  engine create/destroy + concurrent 2+ instances, 1MB/10MB timing/RSS,
  clean build. Keep existing run.sh/quality.sh PASS. Document API invariants,
  thread/timeout model, host integration outline and remaining risks
  (predicates subset/grammar gaps/miscolors from M7-T20).

## Acceptance

Prototype builds statically; engine checks PASS; existing pilot run/quality
PASS; report branch/commits, commands/results, API summary, timings/RSS,
limitations. Pilot evidence only; M7-T18 stays blocked on owner decision.

## Evidence (2026-12-20, worker branch `agent/trich-m7t21`)

Status: **pilot adapter prototype complete; NOT integrated into host-wayland/
logic-go/bin/m5/root docs**. Branch `agent/trich-m7t21`, implementation commit
`b006488fd` ("M7-T21: factor reusable tree-sitter syntax engine adapter
(pilot)"); this Evidence append is the follow-up commit. Only
`syntax-pilot/**` + this card changed; nothing pushed.

### Files changed/added

- `syntax-pilot/engine/trich_syntax.h` — public `trich_syntax_*` API
  (config/lifecycle, language registry/detection, classes, spans/stats/state/
  reason/status enums, `set_text`, `edit_init`/`apply_edit`/`changes`,
  `query_range`, engine cancel, bounded pthread worker).
- `syntax-pilot/engine/trich_syntax.c` — implementation wrapping
  vendored runtime + Go/JSON/C grammars: per-instance lazy parser/query/regex
  cache (no mutable globals), source/line byte caps, `TSInputEdit` old-tree
  reparse + changed ranges, query cursor byte window + UTF-8 snap, M7-T20
  normalization/precedence/predicates/caps, deterministic degrade/truncate
  state/reason/error, per-operation timeout/cancel progress callbacks, worker
  thread with bounded one-job lifecycle.
- `syntax-pilot/engine/engine_test.c` — self-tests, `--dump-spans`
  parity helper, `--bench` (1MB/10MB timing/RSS, worker cancel/timeout).
- `syntax-pilot/engine_check.sh` — static-lib check, self-tests,
  harness span parity diffs, repeated SHA-256 determinism, benchmark, writes
  `results/engine.txt`.
- `syntax-pilot/Makefile` — `build/libtrich_syntax.a`,
  `build/engine_test`, `engine`/`engine-check` targets; existing targets intact.
- `syntax-pilot/README.md` — M7-T21 section (API invariants,
  thread/timeout model, host integration outline, risks/miscolor limitations,
  reproduce commands).
- `syntax-pilot/results/engine.txt` — committed check/bench run.
- `tasks/M7-T21-tree-sitter-engine-adapter-prototype.md` — this
  Evidence append.

### Commands (reproduce; cwd `syntax-pilot`)

```sh
make clean && make -j1                       # PASS clean build (7.14 s wall; runtime+Go+JSON+C+harness+engine lib)
./engine_check.sh                            # PASS engine checks; writes results/engine.txt
./build/engine_test                          # PASS engine self-tests
./build/engine_test --bench                  # 1MB/10MB timing/RSS + worker cancel/timeout
./run.sh                                     # PASS run.sh: PASS + normalization checks: PASS
./check_normalize.sh                         # PASS
./quality.sh                                 # PASS all 19 cases deterministic/dense
```

### Results

- `make clean && make -j1`: PASS; `build/libtrich_syntax.a` archive contains
  `tree-sitter.o go_parser.o json_parser.o c_parser.o trich_syntax.o`;
  `engine_test` links no shared tree-sitter library.
- `./engine_check.sh`: PASS. Self-tests cover valid Go/JSON/C, 3 broken Go
  fixtures, random 4 KiB, invalid UTF-8, CRLF, empty/newline-only, 20 KB
  long-line (and `max_line_bytes`/`max_source_bytes` degrade), UTF-8 boundary
  snap (mid-codepoint window snapped to boundary/empty), window clip/clamp/
  empty, max windows + reset, capture/span/per-line caps, parse timeout and
  query timeout plain fallback, incremental replace/insert edits with changed
  ranges + updated string/comment spans, cross-engine determinism, 4 concurrent
  threads (Go/Go/JSON/C) with matching span hashes, and 64 engine
  create/destroy cycles (RSS 49,484 -> 49,484 KiB, peak unchanged 51,912 KiB).
- Harness parity: engine `--dump-spans` byte-identical to M7-T20
  `build/syntax-pilot --spans` on small_go (40 spans), small_json (28),
  small_c (65), multiline (63), broken unterminated string/comment/missing
  brace (17/23/16), CRLF (11), invalid_utf8 (14), empty/newlines (0/0),
  longline (9), random_4kb (1443), range_small 20:80 (12), range_utf8 (1).
- Deterministic SHA-256 repeats: all sampled cases identical across two engine
  runs: small_go `4a2a1561552c141d213bdbf23e5d35b1e8888a81bfe7a1b7c24b9cce7f7ec997`,
  small_json `c4f7df995ba71d53913acbb24a53be7cfa1cdc39b62177a2b251be82be08d744`,
  small_c `5cab89979ac4b8e67b4dcbd21031ba25414c085e78565a3015850b628e1ea4e6`,
  multiline `a89eeedee0f27039c4550958d2042e783ee2c880cddc79c6fced0edddf8ef90f`,
  crlf `a03bea23338e85559d695e78aed5d8b43cd515f03bbe735225802e8ae7a7060b`,
  invalid_utf8 `5814fd3b080174ffb90c551490670c360c400cd8aed1265b6d3df9833ea0baa3`,
  random_4kb `af207bee5bc73048d6dcf5ce955efa8109092babebc028abb5cce957b03764b7`,
  range_small `e6ba696eefe60a54b46f57cb4aacbb3529503504849bd7117b3bd7f49249962f`,
  range_utf8 `8eedc833db29363f8d17db5e71759af34874992fe6770212892f8c0bb8411494`.
- 1MB/10MB benchmark (single shared-container run in `results/engine.txt`):
  - 1MB Go: bytes 1,048,670, parse 175.4 ms, query 120.6 ms + normalize
    32.2 ms, query_range 155.9 ms, total 331.3 ms, 381,026 spans
    (178,849 tokens), peak RSS 79,176 KiB.
  - 1MB Go incremental edit: 12.2 ms, 1 changed range / 1 B.
  - 10MB Go window 0:4096: bytes 10,485,774, parse 1,745.3 ms, query 1.1 ms
    + normalize 0.2 ms, query_range 1.4 ms, total 1,746.7 ms, 1,704 spans,
    peak RSS 441,864 KiB.
  - 10MB Go incremental edit: 190.7 ms, 1 range / 128 B, peak RSS 452,108 KiB;
    postedit 4 KiB window OK 1,704 spans.
  - 10MB worker `timeout_ms=1`: 23.6 ms wall, status `timeout` /
    `parse_timeout`, 278 dense plain spans in 4 KiB window, peak 452,900 KiB.
  - 10MB worker external cancel: 16.2 ms wall (engine public external cancel
    8.7 ms), status `cancelled` / `cancelled`, 278 plain spans, peak 452,968 KiB.
  - Repeated worker cycles cancel=4/timeout=8: threads 1 -> 1 (no leaked
    threads), RSS 72,740 -> 72,740 KiB; worker result spans/buffers freed.
- Existing `./run.sh`, `./check_normalize.sh`, `./quality.sh`: all PASS
  (quality.sh's regenerated timings in `results/quality.*` were restored so the
  change stays scoped to the card).

### API summary

`trich_syntax_config{max_source_bytes=16MiB, max_line_bytes=1MiB,
max_captures=500000, max_spans=500000, max_spans_per_line=256, timeout_ms=0,
max_windows=64}`; `trich_syntax_engine_new/free`, `set_config/get_config`,
`language_from_name/detect_language/language_name/language_supported`
(`go`/`json`/`c`; `.go/.json/.c/.h`; else `plain`), `set_text`,
`edit_init`/`point_for_offset`/`apply_edit`/`changes_init/free`,
`query_range(engine,start,end,expected_revision,&spans)`,
`spans_init/free`, `engine_cancel` (atomic), `engine_revision/length/language/
root_has_error/window_count/last_status/state/reason/error`, status/state/
reason/class name helpers. Query result carries revision, snapped window,
status/state/reason/error[192], timings, stats/class histograms, and
`{line,start_byte,end_byte,cls}` spans with M7-T20 invariants (dense, sorted,
non-overlapping, plain gaps, no newline crossing, merged, UTF-8 boundaries;
theme/brightness-independent byte/class output). Captures/timeouts/query
error/unsupported/max_windows degrade to dense plain fallback; span cap returns
valid dense prefix with `TRUNCATED`/`span_cap`; line cap rolls over-cap lines
to plain with `line_span_cap`. Worker: `worker_new/free`, `worker_set_text`,
`worker_apply_edit(edit,range)`, `worker_wait(timeout_ms)` (0 done/1 timeout),
`worker_cancel`, `worker_busy`, `worker_result_init/free`; one in-flight job,
copied inputs, free cancels+joins+frees.

### Limitations / remaining risks

- Pilot prototype only; **no host integration performed**, no host/renderer/
  first-frame pixel measurements. M7-T18 remains blocked on owner decision.
- `timeout_ms` is a per-operation budget (parse call; query+normalize call)
  rather than one cumulative job deadline; host/worker should use
  `worker_cancel`/outer deadline for an overall frame budget.
- Engine implementation duplicates M7-T20 normalization/predicates from the
  stable CLI harness (parity asserted by `engine_check.sh`); future integration
  could collapse harness onto the engine.
- Predicate subset remains POSIX ERE (no lookaround/Rust `\b`/Unicode classes);
  unsupported predicates ignored/counted. Embedded Go/JSON/C queries have no
  `@error` captures; `regexp`/`preprocessor`/`meta` mostly unused and M7-T20
  miscolors remain (Go package/const names, rune as string, C delimiter/char/
  preprocessor; see `results/miscolors.txt`). Broken regions can be plain or
  misclassified.
- Full 10MB tree is ~442 MB peak RSS and ~1.75 s parse; teardown/incremental
  still scales with tree size; worker + windows + caps required. Capture cap
  degrades whole window plain; C query init ~4 ms / Go ~2–3.5 ms; no scanners,
  UTF-8 bytes only, no injections/other encodings. Shared-host timings vary.
