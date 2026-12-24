# M7-T25 — Tree-sitter capture quality refinement + Solarized token palette proposal (pilot)

Status: done
Owner: agent

## Goal

Strengthen M7-T18 owner-decision evidence in `syntax-pilot/` by
fixing the concrete capture/miscolor gaps documented in M7-T20
(`results/miscolors.txt`) where tractable within the 14-class token model, and
produce a tested Solarized dark/light token-color proposal with contrast
evidence. Pilot only; NO host integration and M7-T18 remains blocked on owner
approval.

## File ownership

Edit only `syntax-pilot/**` and append Evidence to this card. Do NOT
edit host-wayland/logic-go/bin/m5/root docs/LEDGER/STATUS/PROTOCOL/DECISIONS.
Vendor tree-sitter sources/queries stay pinned and SHA256SUMS byte-identical;
put supplements in a new tracked directory (e.g. `syntax-pilot/queries/`).
M7-T13 edits host-wayland, M7-T23 edits logic-go; no overlap. Never push.

## Requirements

- Add additive query supplements/policy (loaded consistently by both the CLI
  harness and `engine/trich_syntax.c`, with deterministic precedence) without
  modifying pinned vendor files:
  - Go: classify package identifier (not plain), const declaration names as
    constant, and improve obvious capture gaps found on real Trich Go sources;
    keep builtin-call predicate filtering intact; decide/document rune literal
    and selector/property mapping (either intentional color class or improved).
  - C/C++: map `#include`/`#define`/preprocessor directives to `preprocessor`
    (not keyword/string), char literals to a sensible class (not misleading
    multi-char number; pick/document), punctuation/delimiter consistency with
    Go if feasible without huge query explosion.
  - Error/broken syntax: add `@error` capture/refinement for parse ERROR nodes,
    unterminated comments/strings, missing braces where tree-sitter exposes
    them; malformed regions should be `error` or correctly recovered
    comment/string instead of random variables/plain. Document cases tree-sitter
    cannot distinguish without additional heuristics; no crash/hang regressions
    and timeout/caps degrade unchanged.
  - Optional: Go regexp/preprocessor/meta cases if clean and low-risk; JSON
    key/string merge may stay documented intentional.
- Keep M7-T20 dense sorted non-overlapping spans/precedence/predicates/caps/
  timeout behavior and M7-T21 engine API/parity semantics; update both paths
  so `engine_check.sh` parity remains exact.
- Add `syntax-pilot/palette/` (script + data/README or C/PTY-independent check)
  defining Solarized dark + light token colors for all 14 classes matching
  Electron Bred palette conventions (M7-T12 host palette hex values: dark bg
  #1e1e1e, light bg #fdf6e3/#eee8d5; Solarized accents blue #268bd2, cyan
  #2aa198, green #859900, yellow #b58900, orange #cb4b16, red #dc322f, magenta
  #d33682, base01 #586e75, base00 #657b83, base1 #93a1a1, base2 #eee8d5,
  base3 #fdf6e3). Ensure all classes are visually distinct enough and readable
  on both themes; compute WCAG contrast ratios against theme backgrounds and
  fail if any token class falls below a documented threshold (e.g. 3.5:1 for
  normal text; justify exceptions if any). Emit `results/palette.txt`.
- Update `results/miscolors.txt` before/after examples, `results/quality.txt`
  (via quality.sh) and README M7-T25 section with mapping changes, palette
  table + contrast, remaining limitations, and M7-T18 decision notes.
- Tests: extend `check_normalize.sh`/`quality.sh`/new `palette_check.sh` and
  keep `run.sh`, `check_normalize.sh`, `quality.sh`, `engine_check.sh` PASS.
  Add assertions for fixed reproductions: Go `package main` name not plain,
  Go const name constant, C `#include` preprocessor, `.c` char literal class,
  broken unterminated comment/string error/correct recovery, deterministic
  SHA256 repeats, and palette contrast pass.

## Acceptance

Run from `syntax-pilot`: `make clean && make -j1`, `./run.sh`,
`./check_normalize.sh`, `./quality.sh`, `./engine_check.sh`, `./palette_check.sh`
(new or combined) all PASS. Report branch+commit hash, commands/results,
before/after capture tables, palette/contrast matrix, remaining limitations.
Pilot only; host integration stays blocked.

## Evidence


Status: **pilot complete; NOT integrated**. Only
`syntax-pilot/**` + this Evidence changed; pinned vendor files and
`vendor/SHA256SUMS` are byte-identical (`sha256sum -c vendor/SHA256SUMS` OK),
and host-wayland/logic-go/bin/m5/root docs/LEDGER/STATUS/PROTOCOL/DECISIONS
were untouched. Nothing pushed. Branch `agent/trich-m7t25`; commits
`8479f7e30` (additive query supplements + checks/fixtures/results),
`d440d1b6e` (palette proposal/check), `ee96cdb60` (README M7-T25 section);
this Evidence is the follow-up commit on the branch.

### Files changed/added

- `syntax-pilot/queries/{go,c,json}.scm` — additive supplements
  (package identifier -> type, const names -> constant first..fourth,
  rune/char -> constant, C preprocessor directives/paths/macros/params/args ->
  preprocessor, Go+C delimiter punctuation consistency, `(ERROR)`/direct child
  error captures + Go malformed-comment unary refinement; JSON ERROR only).
- `syntax-pilot/gen_queries.py`, `Makefile` — concatenate vendor
  highlights.scm then `queries/<lang>.scm` deterministically into one
  `build/queries_gen.h` used by both CLI harness and engine adapter; add
  `palette-check` target.
- `syntax-pilot/harness/syntax_pilot.c` — version string m7t25
  (query text unchanged in source; engine parity preserved via shared header).
- `fixtures/m7t25_go.go`, `fixtures/m7t25_c.c` — fixed reproduction fixtures.
- `check_normalize.sh`, `quality.py` — fixed assertions (Go package `main` type,
  const/rune names constant, C preprocessor/char constant, broken unterminated
  comment/string/missing-brace error/recovery, deterministic SHA-256 repeats,
  predicate filtering still active) + quality cases for M7-T25 fixtures.
- `palette/{solarized_tokens.json,palette.py,README.md}`, `palette_check.sh`,
  `results/palette.txt` — offline Solarized dark/light 14-class palette
  proposal, WCAG contrast/distinctness validator, negative low-contrast test.
- `results/miscolors.txt` (before/after), `results/quality.{json,txt}`
  (regenerated via quality.sh; 21 cases), `results/engine.txt` (regenerated
  via engine_check.sh), `README.md` (M7-T25 section with mapping/palette/
  limits/decision notes).

### Commands (reproduce from worktree `syntax-pilot`)

```sh
cd /home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t25/syntax-pilot
make clean && make -j1            # PASS clean -O2 static build
./run.sh                          # PASS run.sh: PASS + normalization checks: PASS
./check_normalize.sh              # PASS normalization checks: PASS
./quality.sh                      # PASS; writes results/quality.{json,txt}
./engine_check.sh                 # PASS; harness parity + self-tests + SHA + bench
./palette_check.sh                # PASS palette_check: PASS; writes results/palette.txt
```

Final verification: all six commands PASS after `make clean && make -j1`.
`check_normalize.sh` asserts dense/sorted/non-overlapping/UTF-8 spans, caps/
range/predicate/timeout behavior, fixed captures and equal SHA-256 across
repeated runs. `engine_check.sh` PASS parity on small_go/small_json/small_c/
multiline/broken/CRLF/invalid_utf8/empty/newlines/longline/random_4kb/range
(identity with harness via shared query header), deterministic SHA repeats,
self-tests and 1MB/10MB benchmark. `quality.sh` 21/21 deterministic/dense
cases; `palette_check.sh` positive PASS + negative low-contrast rejection.

### Before -> after capture table

| Reproduction | Before (M7-T20) | After (M7-T25) |
| --- | --- | --- |
| Go `core.go:1 package main` | keyword=`package`, plain=`main` | keyword=`package`, type=`main` |
| Go `core.go:31 SLICE_EVENT_OPEN SliceEventType = iota` | variable=`SLICE_EVENT_OPEN` | constant=`SLICE_EVENT_OPEN` (type/`=`/constant=`iota` unchanged) |
| Go `m7t25_go.go:8 const Single, Second = 1, 2` | variable both | constant=`Single`, constant=`Second` (values remain number; identifier values remain variable) |
| Go `core.go:250 p[i] != '/'` | string=`'/'` | constant=`'/'` (rune = character constant) |
| Go selector `b.Modified` | variable=`b`, variable=`Modified` | unchanged (property -> variable intentional; no property class) |
| Go builtins `core.go` | 790 filtered | 790 filtered (captures_seen=18276, captures=17486) |
| C `#include <stdio.h>` | keyword=`#include`, string=`<stdio.h>` | preprocessor span 0..18 (whole directive) |
| C `#define LIMIT 4` / `#define STR "hello"` / macro fn | keyword/constant/function mix | preprocessor (directive/name/arg/param) |
| C `'x'`, `'ab'`, `'\n'` | number | constant |
| C `return a + b;` punctuation | C `.`/`;` operator, Go punctuation plain | both languages delimiter set `( ) [ ] { } , . ; :` -> operator; core.go token coverage 75.0% -> 84.1% |
| broken unterminated comment line 3 | operator/variable/plain | error 14..48 full malformed line; line 5 recovered string remains string |
| broken unterminated string line 4 | variable/operator + plain tail | error 34..59 `"this string never closes` |
| broken missing brace | plain/operator gaps | unmatched `{`/malformed gaps error; recovered `if`/`true`/`println`/string retain classes |
| JSON keys | string | string (intentional merge; JSON gets ERROR -> error) |

### Palette/contrast matrix (`results/palette.txt`)

Thresholds: WCAG normal text >= **3.5:1** against every theme background
(dark `#1e1e1e`; light `#fdf6e3` code + `#eee8d5` chrome), no exceptions;
unique hex per theme and pairwise RGB Euclidean distance >= 20.0 (min dark
34.4 comment/variable; min light 23.1 plain/comment; comment italic).

| Class | Dark | Dark contrast | Light | vs `#fdf6e3` | vs `#eee8d5` |
| --- | --- | ---: | --- | ---: | ---: |
| plain | `#e6e6e6` | 13.36 | `#586e75` | 4.99 | 4.39 |
| comment (italic) | `#93a1a1` | 6.23 | `#657b83` | 4.13 | 3.64 |
| keyword | `#268bd2` | 4.53 | `#1b6ea3` | 5.12 | 4.50 |
| string | `#859900` | 5.20 | `#5d7810` | 4.68 | 4.12 |
| number | `#b58900` | 5.19 | `#7f6d10` | 4.75 | 4.18 |
| type | `#2aa198` | 5.28 | `#1d7e7b` | 4.50 | 3.96 |
| function | `#cb4b16` | 3.62 | `#cb4b16` | 4.27 | 3.76 |
| variable | `#7c8d91` | 4.82 | `#073642` | 12.05 | 10.61 |
| constant | `#d33682` | 3.67 | `#d33682` | 4.21 | 3.71 |
| regexp | `#6c71c4` | 3.81 | `#6c71c4` | 4.06 | 3.57 |
| preprocessor | `#66abd7` | 6.65 | `#893267` | 7.17 | 6.31 |
| meta | `#9899cd` | 6.17 | `#465892` | 6.34 | 5.58 |
| operator | `#c0c0c0` | 9.16 | `#425f68` | 6.34 | 5.59 |
| error | `#dc322f` | 3.60 | `#dc322f` | 4.29 | 3.77 |

Minimum contrast: dark 3.60:1 (`error`), light 3.57:1 (`regexp` vs `#eee8d5`).
Raw M7-T12/Solarized hexes are used where they pass; light accents below 3.5:1
are 30-35% mixes with base03 `#002b36`; dark tints mix base3 `#fdf6e3`;
`regexp` uses Solarized violet `#6c71c4` from Electron Bred's
`js/theme-solarized.js` shared colors. Proposal only; no host rendering claim.

### Remaining limitations / M7-T18 notes

- Pilot only; **no host integration** (host-wayland/service untouched). M7-T18
  remains blocked on owner decision: D21 vendoring/build budget, language
  subset, worker/window thresholds, and whether to adopt this palette.
- Palette tested mathematically only (no host pixel/anti-alias/display
  measurement); light plain/comment are close in RGB (23.1), separated also by
  italic comment; light accents are derived shades because raw Solarized
  accents fail 3.5:1 on light surfaces.
- Capture refinements are query-level: tree-sitter has no unclosed-comment
  token, so unterminated comment/string spans are only partially represented by
  ERROR nodes and later lines may recover as valid Go; missing `}` at EOF has
  no node; malformed C recovery depends on C grammar (no lexer heuristics).
  Go const names beyond four per spec stay variable; Go regexp/meta remain
  uncaptured unless a future query adds them; C grammar is C only; JSON
  key/string merge intentional; predicate subset stays M7-T20 POSIX ERE; caps/
  timeout degrade behavior unchanged.
