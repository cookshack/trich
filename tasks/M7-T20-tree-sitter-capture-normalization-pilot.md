# M7-T20 — Tree-sitter capture normalization/precedence spike on real Trich sources

Status: done
Owner: agent

## Goal

M7-T17 pilot produced raw captures; integration still needs deterministic
non-overlapping token spans with class precedence, predicate handling, and
evidence on real files (quality/coverage/overlaps). Extend the isolated
`syntax-pilot` harness (no host integration) to normalize/nest/overlap
captures into final token spans per line, evaluate supported query predicates,
and measure token output quality/coverage on real repo Go files + broken input.

## File ownership

Edit only `syntax-pilot/**` and append Evidence card only. Do NOT
edit host-wayland/logic-go/bin/m5/root docs/LEDGER/STATUS/PROTOCOL/DECISIONS;
lead decides integration. Runs concurrently with M7-T10 host and M7-T16
windowed view.

## Requirements

- Extend `syntax-pilot` C harness/scripts: normalize raw query captures into
  deterministic **non-overlapping dense per-line spans** (plain fills gaps;
  choose documented precedence for nested/overlapping captures, e.g. more
  specific/child/shorter capture vs parent; handle multi-line nodes, zero-length
  captures, UTF-8 byte boundaries, invalid bytes, captures crossing line
  boundaries, capture/span count caps). Evaluate tree-sitter query predicates
  that matter for highlights (`#match?`, `#eq?`, `#not-match?` etc) or document
  exact subset/limitation; ignore unsupported safely.
- Token classes aligned with M7-T13 model: plain, comment/doc, keyword,
  string, number, type/class, function, variable/property, constant/bool/null,
  regexp, preprocessor/meta, operator/punctuation, error. Map highlights.scm
  captures for Go/JSON/C (and document any unmapped captures).
- Run harness planner on real files (e.g. `logic-go/core.go`,
  `service.go`, `views.go`, `scenario.go`; generated 100KB/1MB Go; broken
  variants; random bytes) and report: capture counts, overlap/nesting resolved,
  span coverage percent, class histogram, tokens/sec, parse+query/normalize ms,
  RSS, deterministic repeatability, remaining miscolor/quality examples;
  ensure no crash/hang/OOM and timeout cancel still works. Additive
  `--spans`/`--quality` mode/scripts with reproduce commands.
- Document findings/recommendation for M7-T18 host token-span API (exact span
  invariants, precedence, windows, limits, fallback/degrade). Update pilot
  README/results; run existing `run.sh` PASS + new normalization checks;
  commit branch `agent/trich-m7t20`; report exact commands/results/limitations.

## Acceptance

Pilot builds independently; existing run.sh PASS; normalization/quality output
deterministic on repeated runs and bounded on broken/oversized inputs; report
branch/commits, commands/results, real-file quality/coverage table, design
notes/limitations. Never push; pilot evidence only.

## Evidence

Status: **pilot complete; not integrated** (only `syntax-pilot/**`
+ this Evidence appended; host-wayland/logic-go/bin/m5/root docs/LEDGER/STATUS/
PROTOCOL/DECISIONS untouched). Branch `agent/trich-m7t20`; commit `c1356f02c`
(harness/scripts/fixtures/results/README). Nothing pushed.

### Files changed / added

- `harness/syntax_pilot.c`: `--spans`/`--quality`, `--max-captures`/`--max-spans`/
  `--max-spans-per-line`, predicate evaluator (`#match?`, `#not-match?`,
  `#eq?`, `#not-eq?`, `#any-of?`, `#not-any-of?`; unsupported ignored/counted),
  deterministic precedence/sweep normalization, per-line dense spans, UTF-8
  range snapping, deadline checks through normalization, plain fallback,
  caps/degrade stats; `operator` class split (`delimiter` -> operator),
  `results/bench.*` left as M7-T17 historical raw snapshot.
- `check_normalize.sh`, `quality.py`, `quality.sh`, `fixtures/multiline.go`,
  `fixtures/query_{eq,predicates,not_any_of}.scm`, `results/quality.{json,txt}`,
  `results/miscolors.txt`; `run.sh` (now invokes `check_normalize.sh` unless
  `SKIP_NORMALIZE=1`), `Makefile` (`normalize-check`, `quality`), `README.md`.

### Commands (reproduce; cwd `syntax-pilot`)

```sh
make clean && make -j1            # PASS independent static build
./run.sh                          # run.sh: PASS + normalization checks: PASS
./check_normalize.sh              # PASS: dense/UTF-8/invalid/caps/range/predicates/timeout
./quality.sh                      # writes results/quality.{json,txt}; PASS all 19 cases
./build/syntax-pilot --lang go --spans fixtures/multiline.go
./build/syntax-pilot --lang go --quality --quiet ../logic-go/core.go
./build/syntax-pilot --lang go --spans --range 0:4096 ../logic-go/core.go
./build/syntax-pilot --lang go --query fixtures/query_predicates.scm --spans fixtures/small.go
```

### Results

- `run.sh`: PASS (existing class/broken/incremental/timeout checks) +
  `normalization checks: PASS` (dense/merged spans, no newline crossing,
  multi-line raw string/block comment split, UTF-8 boundaries, invalid bytes,
  random 4 KiB, CRLF/empty/newline-only, capture/span/per-line caps, range
  windows including mid-UTF-8 snap, predicate subset/filtering, timeout plain
  fallback, deterministic repeated outputs).
- `quality.sh`: all 19 cases deterministic (static stats identical across
  repeats; two `--spans` runs byte-identical SHA-256) and dense (coverage 100%
  where not truncated). Key medians (full table/full class histograms in
  `results/quality.txt`, bytes in `results/quality.json`):
  - core.go 69,559 B/2,889 lines: 11,314 captures (790 predicate-filtered),
    overlap/nest/equal 2,605/22/1,386; 21,141 spans (9,906 tokens); tok cov
    75.0%; 14.3/7.2/2.1 ms parse/query/normalize; 27.1 ms total; 5,796 KiB;
    365,471 tokens/s.
  - service.go: 5,874 captures (130 filt), 11,371 spans, 74.5% tok cov,
    7.4/3.9/1.0 ms, 15.1 ms total, 4,084 KiB, 350,376 tok/s.
  - views.go: 4,565 captures (36 filt), 9,139 spans, 73.1%, 5.5/2.8/0.7 ms,
    11.7 ms, 3,724 KiB, 366,684 tok/s.
  - scenario.go: 3,416 captures (366 filt), 6,352 spans, 73.2%, 4.5/2.3/0.5 ms,
    10.0 ms, 3,648 KiB, 291,417 tok/s.
  - go_100kb: 20,983 captures, 39,545 spans, 71.2%, 18.3/11.9/3.8 ms, 38.8 ms,
    8,076 KiB, 478,950 tok/s. go_1mb: 202,177 captures, 381,026 spans, 73.0%,
    186.2/117.0/44.6 ms, 369.4 ms, 53,680 KiB, 484,100 tok/s.
  - broken unterminated string/comment/missing brace and truncated core
    recover/no crash; random 4 KiB 15.4/0.7/0.2 ms (49 overlapping, 48 nested,
    1,443 spans); random 100 KiB 25,813 captures/29,958 spans, boundary
    per-line cap degrades 1 line (`line_span_cap`); random 1 MiB + 200 ms
    timeout cancels at ~200 ms (`parse_timeout`, 4,188 plain spans fallback);
    core window `0:4096` 408 captures/802 spans, query 0.4 ms + normalize 0.6 ms;
    go_1mb `--max-captures 100000` stops query at 100k (`capture_cap`,
    62,209 plain fallback spans); plain unknown language -> dense plain spans.
- Precedence documented/implemented: narrower original span (child beats
  parent) -> more dot components -> class rank (error > comment > keyword >
  string > number > type > function > constant > preprocessor > regexp > meta >
  variable > operator > plain) -> earlier pattern id -> lower capture id ->
  streaming order; adjacent same-class spans merged; plain gaps filled;
  multi-line captures split per line; zero-length skipped; caps degrade dense
  plain or truncate with explicit reason.
- Predicate subset exact: `#match?`/`#not-match?` (POSIX ERE + `\d`/`\w`/`\s`
  translation; regex cached), `#eq?`/`#not-eq?`, `#any-of?`/`#not-any-of?`;
  others ignored/counted (`predicates_unsupported`). C `@constant` now drops
  spurious lowercase identifiers; Go `@function.builtin` filters non-builtins.
- Host token-span notes for M7-T18 in README: byte spans sorted/non-overlap/
  dense per line, no newline crossing, plain gaps, canonical merge, UTF-8 byte
  coordinates through `expand_line`; window query+clip+snap; per-window caps;
  explicit `degraded`/`degrade_reason` + bounded plain/lexical fallback;
  worker+deadline covering parse/query/normalize; deterministic logs.
- Miscolor/limitations: Go package name/const names plain-variable, rune as
  string, C delimiter punctuation operator / char as number / preproc
  keyword, ERROR regions uncaptured (no `@error` in embedded queries), classes
  regexp/preprocessor/meta/error mostly unused; POSIX regex not Rust regex;
  capture cap degrades whole window; shared-container timings; pilot only, no
  host pixel/integration claim. Details in `README.md` + `results/miscolors.txt`.
