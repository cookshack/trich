# M7-T26 — Promote tree-sitter syntax engine + pinned vendor to production library (D22)

Status: done
Owner: agent

## Goal

Promote the approved M7-T21/M7-T25 tree-sitter pilot into a production static
library under `syntax/` for M7-T18 host integration, per D22
(vendored runtime v0.27.3 + Go v0.25.0/JSON v0.24.8/C v0.24.2, offline,
cached separate parser library, clean build may exceed 2s while incremental
host builds stay <=2s). No host integration in this task.

## File ownership

Create/edit only `syntax/**` (new directory) and append Evidence to
this card. Do NOT edit host-wayland/logic-go/bin/m5/syntax-pilot/root
docs/LEDGER/STATUS/PROTOCOL/DECISIONS. Keep `syntax-pilot/` pilot untouched
(evidence/repro); copy needed vendor/engine/queries into `syntax/`.
M7-T22/other host work is done; M7-T18 will link this library next. Never push.

## Requirements

- Create `syntax/` with:
  - `vendor/` pinned tree-sitter runtime v0.27.3 + Go v0.25.0 + JSON v0.24.8 +
    C v0.24.2 sources/license/NOTICE/SHA256SUMS copied byte-exactly from
    `syntax-pilot/vendor/` (verify SHA256SUMS unchanged; no system packages).
  - `engine/trich_syntax.h` + `trich_syntax.c` production API based on M7-T21
    (lifecycle/config/language registry+caps/timeout/cancel/incremental edit/
    query_range dense normalized spans/predicates/worker pthread bounded queue)
    with M7-T25 query supplements/precedence/error captures/class mapping
    baked in (or `queries/{go,c,json}.scm` loaded deterministically) so host
    gets identical spans to pilot engine+harnes. Keep API documented and
    safe: no mutable globals, per-instance parsers, thread-safe separate
    instances, deterministic degrade/truncate/status/reason enums and errors.
  - `Makefile` building cached `build/libtrich_syntax.a` with `-O2` (and
    clean/test targets), designed so host-wayland can depend on the archive
    without rebuilding parser sources on ordinary host file edits. Keep clean
    `make -j1` build bounded (D22 allows >2s for clean parser lib; record time)
    and incremental make no-op fast.
  - `syntax_check.sh` + C test(s) covering build, static archive contents (no
    shared tree-sitter link), API lifecycle, Go/JSON/C valid/broken/random/
    invalid UTF-8/CRLF/long-line, UTF-8 boundary snapping, incremental edits
    changed ranges/span updates, query_range window clip/clamp, caps/timeout/
    cancel degrade, deterministic SHA-256 repeats, concurrent engine instances,
    create/destroy RSS stability, worker wait/timeout/cancel cycles, and span
    parity vs `syntax-pilot` `--dump-spans`/engine for representative fixtures
    (including M7-T25 Go/C/error fixtures).
  - `README.md` documenting API/ownership/thread/timeout/caps/fallback,
    build/embed instructions for host-wayland (include paths, static archive
    link, C flags, Makefile dependency pattern), D22 compliance, remaining
    risks/miscolors. Optional palette JSON copy from M7-T25 if host needs it.
- Verify copied vendor `SHA256SUMS` byte-identical; no more than the card's allowed tracked
  files changed outside `syntax/` + card Evidence. Do not remove
  or alter `syntax-pilot/`.
- Build clean from scratch and run `./syntax_check.sh` PASS. Measure clean
  `make -j1`, no-op incremental, archive/binary sizes and a 1MB/10MB/timing
  sample (record in card/README). Ensure `git status` scope clean.

## Acceptance

`make -C syntax clean && make -C syntax -j1` PASS,
`syntax/syntax_check.sh` PASS (or make target), pilot parity PASS;
report branch+commits, commands/results, build timings/sizes, API summary,
files changed, limitations. Production library only; M7-T18 host wiring next.

## Evidence

Status: **production library complete; NOT wired into host**. Branch
`agent/trich-m7t26`; commits `c5ee2a158` (M7-T26 production vendor/engine/build
library) and `e4dda31a8` (M7-T26 checks/tests/README); this Evidence append is
the follow-up commit. Only `syntax/**` + this card changed;
`syntax-pilot/`, host-wayland, logic-go, bin, m5, root docs/LEDGER/STATUS/
PROTOCOL/DECISIONS were untouched. Nothing pushed. Worktree:
`/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t26`.

### Commands and results

```sh
cd /home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t26/syntax
PATH=/home/matt/tools/m2/go/bin:$PATH make clean && make -j1   # PASS
./syntax_check.sh                                             # PASS
```

- **Vendor:** `vendor/` copied byte-exact from `syntax-pilot/vendor`
  (`diff -r` clean); `vendor/SHA256SUMS` byte-identical
  (`24ba57a8706d7ffc98f0aaf276a79b491c9552314a6ce848132a6d7742c5f432`, 109
  files) and `sha256sum -c vendor/SHA256SUMS` OK; `NOTICE.md` byte-identical.
  Pinned runtime v0.27.3 + Go v0.25.0 + JSON v0.24.8 + C v0.24.2.
- **Build/timings/sizes (shared container, gcc/cc `-O2`, `-j1`):** clean
  `make -j1` **13.87 s wall** / 13.28 s user / 0.36 s sys / 146,584 KiB max RSS;
  no-op incremental `make -j1` **0.00–0.01 s**; `build/libtrich_syntax.a`
  **1,235,150 B** (tree-sitter.o 274,000; go_parser.o 234,376; json_parser.o
  10,408; c_parser.o 641,600; trich_syntax.o 65,560); `build/syntax_test`
  **1,184,984 B** (`size` text 1,134,116 + data 7,736 + bss 16).
- **Archive/link check:** `ar t build/libtrich_syntax.a` exactly
  `tree-sitter.o go_parser.o json_parser.o c_parser.o trich_syntax.o`;
  `ldd build/syntax_test` shows libc only, no shared tree-sitter.
- **C self-tests PASS:** registry/config/lifecycle/NULL-safe API, M7-T25
  Go/C/error capture assertions, valid Go/JSON/C, broken/random/invalid-UTF-8/
  CRLF/empty/newlines/20KB long line, UTF-8 boundary snap, window clip/clamp/
  max-windows, capture/span/per-line caps and parse/query timeout degrade,
  incremental replace/insert edits + changed ranges/span updates, cross-engine
  determinism, 4-thread concurrency, 64 create/destroy cycles (RSS 49,708 ->
  49,708 KiB, peak 52,124 KiB), worker wait/timeout/cancel + repeated cycles
  (cancel=4, timeout=8: threads 1 -> 1, RSS 72,924 -> 72,924 KiB), 10 MB
  external cancel 17.0 ms wall.
- **Pilot parity PASS (byte-identical vs BOTH out-of-tree pilot engine and pilot
  CLI harness on 18 fixtures):** small Go 44 spans, JSON 28, C 70, M7-T25 Go 56,
  M7-T25 C 79, multiline 70, broken string/comment/brace 21/16/19, CRLF 17,
  invalid UTF-8 17, empty/newlines 0/0, longline 10, random 4 KiB 555,
  ranges 13/1/32. Pilot oracle built only under `build/syntax-check/pilot/`.
- **Deterministic SHA-256 repeats:** every repeated dump identical; samples
  `small_go d5dbaa46...`, `small_json c4f7df99...`, `small_c 22f278e2...`,
  `m7t25_go 0fdf44d1...`, `m7t25_c 9969502b...`, `multiline c5c784be...`,
  `broken_string 0f415f71...`, `broken_comment 4bbdac66...`,
  `broken_brace 82093264...`, `crlf 47518ff4...`, `invalid_utf8 de835479...`,
  `random_4kb 665aa436...`, `range_small e93b43c7...`,
  `range_utf8 8eedc833...`; full log in
  `syntax/build/syntax-check/syntax_check.log` (untracked build).
- **1 MB/10 MB sample:** 1 MB Go full query parse 323.4 ms, query 232.0 +
  norm 86.2 ms, query_range 325.1 ms, total 648.5 ms, 435,459 spans
  (264,386 tokens), peak RSS 79,356 KiB; 1 MB incremental 23.6 ms, 1 range/1 B.
  10 MB Go 4 KiB window parse 3,244.1 ms, query 2.1 + norm 0.6 ms,
  query_range 2.7 ms, total 3,246.8 ms, 1,947 spans (1,181 tokens), peak RSS
  441,976 KiB; 10 MB incremental 277.6 ms, 1 range/128 B, peak 452,112 KiB;
  10 MB worker `timeout_ms=1` 39.0 ms wall (`timeout`/`parse_timeout`, 278
  plain spans in 4 KiB, peak 463,256 KiB); 10 MB worker external cancel
  22.8 ms wall (`cancelled`/`cancelled`, 278 plain spans, peak 463,384 KiB).
- **Scope:** `git status --short` clean after build (`syntax/build/`
  ignored); no tracked changes outside `syntax/**` + this card.

### Files changed/added (under `syntax/`)

- `vendor/**`, `NOTICE.md` — byte-exact pinned vendor + provenance.
- `queries/{go,c,json}.scm`, `gen_queries.py`, `fixtures/**` — M7-T25
  supplements + deterministic header generation + fixtures copied from pilot.
- `engine/trich_syntax.h`, `engine/trich_syntax.c` — production API/engine
  (M7-T21 + M7-T25 queries baked in via generated header, production
  `TRICH_SYNTAX_HAVE_*` compile flags, no mutable globals).
- `engine/engine_test.c` — self-tests/bench/`--dump-spans` + lifecycle and
  M7-T25 class/error assertions.
- `Makefile` — cached `-O2` `build/libtrich_syntax.a`, `test`/`check`/`bench`/
  `clean` targets, separate parser objects.
- `syntax_check.sh` — vendor/archive/no-shared-link/self-test/pilot-parity/
  SHA-repeat/bench gate.
- `README.md` — API/ownership/thread/timeout/caps/fallback, query mapping,
  host-wayland include/link/C flags/Makefile dependency pattern, D22
  compliance, timings/sizes, limitations.
- `palette/solarized_tokens.json` — optional byte-exact M7-T25 palette JSON
  copy for host mapping.
- `.gitignore` — ignores `build/`.

### API summary

`trich_syntax_config{max_source_bytes=16MiB, max_line_bytes=1MiB,
max_captures=500000, max_spans=500000, max_spans_per_line=256, timeout_ms=0,
max_windows=64}`; `trich_syntax_config_init`; engine `new/free`,
`set_config/get_config`, `engine_cancel` (atomic), `set_text`,
`edit_init`/`point_for_offset`/`apply_edit`/`changes_init/free`,
`query_range(engine,start,end,expected_revision,&spans)`, `spans_init/free`,
`engine_revision/length/language/root_has_error/window_count/last_status/
last_state/last_reason/last_error`; language name/from_name/detect/supported;
class/status/state/reason name helpers; `worker_new/free`, `worker_set_text`,
`worker_apply_edit`, `worker_wait(timeout_ms)`, `worker_cancel`, `worker_busy`,
`worker_result_init/free`. Spans `{line,start_byte,end_byte,cls}` are dense,
sorted, non-overlapping, plain-filled, never cross `\n`, merged, UTF-8-bounded;
precedence narrower original node > capture-name dots > class rank > pattern id
> capture id > streaming order. Separate engine instances are thread-safe; one
engine is serialized/reentrant-only-via-worker; `timeout_ms` applies per parse
operation and per query+normalize operation; timeout/cancel/unsupported/caps
return dense plain fallback or valid truncated prefix with deterministic
`status/state/reason/error`; worker copies inputs, allows one in-flight job,
and free cancels/joins/frees. Engine emits byte/class spans only, never colours;
host uses `palette/solarized_tokens.json` for palette mapping.

### Limitations / remaining risks

- Not wired into host; M7-T18 next (host pixels/theme/first-frame and worker/
  window policy still to be integrated). Palette JSON math-checked in pilot
  only, no host pixel validation here.
- Full 10 MB parse remains seconds (~3.2 s shared-load sample) and ~442 MB peak
  RSS; host must use windowed queries + worker + caps/timeouts/cancel, never
  sync parse on first frame. `timeout_ms` is per-operation, not one cumulative
  job deadline; outer worker/frame deadline required. Clean build exceeds 2 s
  (D22 cached-library exception); shared-host timings vary.
- M7-T25/T20 query limits remain: POSIX-ERE predicate subset; Go selector
  fields variable, JSON keys string merge, Go regexp/meta mostly uncaptured;
  broken-syntax recovery is grammar-driven; C grammar C-only; UTF-8 bytes only;
  no external scanners in this grammar set; capture cap degrades whole window
  plain, span cap truncates valid prefix, per-line cap degrades line plain.
