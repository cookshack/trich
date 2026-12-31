# M7-T26/M7-T27 — Production tree-sitter syntax library + host bridge (D22)

Production static library for native host syntax highlighting under
`syntax/`. M7-T26 promotes the approved M7-T21 engine and M7-T25
query/quality work out of `syntax-pilot/` while keeping the pilot harness and
engine in `syntax-pilot/` as parity evidence (it now builds against the shared
`syntax/vendor/` tree, with no duplicate vendor copy). M7-T27 adds
`host_bridge.{h,c}` inside the same archive: an async, bounded,
revision/window-aware host service with coalescing,
timeout/cancel, fallback reasons, global-line span mapping and palette lookup.
Production JavaScript (v0.25.0) and Python (v0.25.0) grammars with external
scanners were added after measuring parser size/build cost under D22. The
production workbench grammar set is extended further with SQL (v0.3.9, parser
generated deterministically from the pinned grammar), HTML (v0.23.2), XML
(v0.7.0, XML subgrammar), Make (v1.1.1), CMake (v0.7.6) and CSS (v0.25.0). No
host-wayland/logic-go/bin/m5/root files are edited here; M7-T18 wires the host
renderer/event loop to the bridge after merge.

The engine emits UTF-8 byte spans + the 14 deterministic token classes only.
The bridge exposes theme-independent class spans (no colours/fonts/rendering):
the host maps classes through `trich_host_palette_get_id()` /
`trich_host_palette_get()` (shared registry: Solarized dark/light legacy IDs +
modern-dark/modern-light RGB + style flag) and keeps the classic M7-T13 diff
add/del/header/hunk treatment separate. The host still owns pixel/font mapping
and fallback rendering.

## Layout

- `vendor/` — pinned upstream vendor tree. Runtime v0.27.3 (`a1e07467`),
  Go v0.25.0 (`1547678a`), JSON v0.24.8 (`ee35a6eb`) and C v0.24.2
  (`b780e47f`) are the pins carried over from the M7-T17 pilot (verified by
  `SHA256SUMS`); JavaScript
  v0.25.0 (`44c892e0`) and Python v0.25.0 (`293fdc02`) are pinned MIT
  additions with upstream `src/scanner.c` external scanners, licenses,
  provenance `grammar.js`/`grammar.json`. SQL v0.3.9 (`64d67075`, generated
  parser from pinned grammar via `tree-sitter-cli@v0.24.7`), HTML v0.23.2
  (`5a5ca855`), XML v0.7.0 (`4b64dd3a`, XML subgrammar + `common/scanner.h`),
  Make v1.1.1 (`5e9e8f8f`), CMake v0.7.6 (`a3ec2b21`, one documented
  deterministic query predicate conversion) and CSS v0.25.0 (`dda5cfc5`,
  upstream `src/scanner.c`, unmodified upstream query plus `queries/css.scm`)
  are pinned MIT additions.
  `SHA256SUMS` covers 183 files before `SHA256SUMS`; `sha256sum -c OK`.
- `NOTICE.md` — production provenance/NOTICE for all twelve pinned upstream
  components, including archive SHA-256s, commits, licenses, key file hashes,
  SQL parser generation provenance and the exact CMake `#lua-match?` ->
  `#match?` query diff.
- `queries/{go,c,json,js,py,sql,html,xml,make,cmake,css}.scm` + `gen_queries.py` —
  additive query supplements concatenated deterministically after each pinned
  vendor `highlights.scm` into `build/queries_gen.h` (with `?` escaped as `\?`
  so JavaScript's `??=` token cannot form a C trigraph). `gen_queries.py` maps
  XML to `tree-sitter-xml/queries/xml/highlights.scm` and the others to their
  standard vendor `queries/highlights.scm`. Go/JSON/C query bytes match the
  pilot oracle; the rest are production-only.
- `engine/trich_syntax.h` — public C API.
- `engine/trich_syntax.c` — production engine implementation (M7-T21 + M7-T25
  query header, production naming, no mutable globals). M7-T27 resets the
  tree-sitter parser after an aborted/timed-out parse (`ts_parser_reset`) so a
  later document cannot resume the cancelled parse.
- `engine/trich_syntax_internal.h` — archive-private external-cancel helper
  shared by engine + bridge (not part of the public include path).
- `engine/engine_test.c` — self-tests, `--dump-spans` parity helper and
  `--bench`.
- `host_bridge.h` — M7-T27 public host bridge API (requests, results, status,
  palette).
- `host_bridge.c` — bridge implementation (one bounded worker, latest-only
  coalescing, stale drop, single-entry cache, caps/fallback, window mapping).
- `engine/host_bridge_test.c` — bridge unit tests, `--bench`,
  `--palette` / `--palette-ui` dumps and `--dump` helper.
- `engine/acceptance_test.c` — M7-T18 public-API acceptance matrix/benchmark
  (`--dump-matrix`, `--palette`, functional + window/RSS lifecycle metrics).
- `host_bridge_check.sh` — bridge unit/bench/palette/SHA check (also invoked
  from `syntax_check.sh`).
- `acceptance_check.sh` — M7-T18 syntax acceptance gate: matrix/SHA repeats,
  revision/coalesce/cancel/timeout/destroy safety, palette parity/contrast,
  fallback zero spans, 1MB/10MB benchmarks, clean/incremental build and
  library-size budgets, lifecycle RSS stability (also run from
  `syntax_check.sh`).
- `fixtures/` — small Go/JSON/C fixtures copied from pilot, plus production
  JavaScript (`small.js`, `small.jsx`, `m7t25_js.js`, `broken_js.js`), Python
  (`small.py`, `m7t25_py.py`, `broken_py.py`), SQL (`small.sql`,
  `broken_sql.sql`), HTML (`small.html`, `broken_html.html`), XML
  (`small.xml`, `broken_xml.xml`), Make (`Makefile`, `broken_make.mk`),
  CMake (`CMakeLists.txt`, `broken_cmake.cmake`) and CSS (`small.css`,
  `broken_css.css`) fixtures.
- `palette/palette_data.h` — single shared palette registry consumed by
  `host_bridge.c` and `host-wayland/host_render.c`: 16 built-in palettes across
  eight dark/light families — Solarized (legacy aliases `dark`/`light`),
  modern, gruvbox, catppuccin (Mocha/Latte), nord, tokyo (Night/Day), kanagawa
  (Wave/Lotus), everforest — UI slots + 17 lexical classes + 14 tree-sitter
  token classes + backgrounds.
- `palette/solarized_tokens.json` — approved M7-T25 Solarized dark/light
  14-class palette (legacy parity), `palette/modern_tokens.json` — modern
  dark/light accessible 14-class token palette (>=4.5:1 body floor),
  `palette/themes_tokens.json` — the 12 extended theme-pack token palettes
  (gruvbox/catppuccin/nord/tokyo/kanagawa/everforest dark+light),
  `palette/palette_ui.json` — UI/lexical metadata for all 16 palettes.
- `palette/check_palette.py` — JSON/C parity, WCAG contrast against every
  background, duplicate-color and pairwise RGB distinctness checks for all
  16 palettes + UI/lexical metadata, plus surface-hierarchy checks (status/
  prompt/selection contrast from canvas, tinted surface distinctness, dark
  chrome lighter/light chrome darker, text-on-fill contrast); used by both
  bridge and acceptance checks.
- `Makefile`, `syntax_check.sh` — cached `-O2` static build and full check.
- `build/` — untracked local cache (`build/libtrich_syntax.a`, objects, test
  binaries and check temp dirs).

## M7-T25 queries, precedence and error captures

Supplements are baked into the engine at build time: for each language, the
pinned vendor `highlights.scm` comes first, then `queries/<lang>.scm` verbatim.
All captures are normalized to dense, sorted, non-overlapping per-line spans
with plain gap filling, no newline crossing, adjacent same-class merge,
per-line splitting of multi-line nodes, and UTF-8 boundary snapping. Precedence
is deterministic: narrower original node span > capture-name dot count > class
rank (`error > comment > keyword > string > number > type > function >
constant > preprocessor > regexp > meta > variable > operator > plain`) >
earlier pattern id > lower capture id > cursor streaming order.

Query supplements add:

- **Go:** package identifier -> `type`; first four `const_spec` names ->
  `constant`; rune literals -> `constant`; delimiter punctuation -> `operator`;
  `(ERROR)` and direct-child error captures plus malformed-comment unary
  recovery -> `error`.
- **C:** preprocessor directives/include paths/macro names/params/args/line ->
  `preprocessor`; char literals -> `constant`; delimiter punctuation ->
  `operator`; `(ERROR)`/direct-child/punctuation error captures -> `error`.
- **JSON:** `(ERROR)`/direct-child error captures -> `error`; object keys stay
  `string` (documented intentional merge).
- **JavaScript:** class declaration/expression names -> `type`; uppercase/
  shouty identifiers -> `constant` via a dot-specific override over the vendor
  `@constructor` pattern (`MAX_ITEMS`, booleans/null stay `constant`); ternary
  `:`/`?`/spread `...` -> `operator`; JSX tag names -> `type`, JSX attributes
  -> `property`, JSX brackets -> `operator`; `(ERROR)`/direct-child/punctuation
  error captures -> `error`.
- **Python:** class definition names -> `type`; uppercase identifiers ->
  `constant` via the same dot-specific override; delimiter punctuation
  `()[]{}` `,` `.` `:` `;` -> `operator`; `(ERROR)`/direct-child/punctuation
  error captures -> `error`.
- **SQL:** dot-specific `@number.integer`/`@number.float`/`@boolean.literal`
  overrides over the vendor `@literal` -> `string` capture (the upstream
  `#match?` numeric patterns use Lua-style `%d`, so the supplement uses
  `[0-9]`); `(ERROR)`/direct-child error captures -> `error`.
- **HTML:** `(ERROR)`/direct-child error captures -> `error`; vendor
  `@tag.error` maps to `error` via suffix handling; tag names -> `type`,
  attributes -> `variable`, attribute values -> `string`, doctype -> `constant`.
- **XML:** `(CData) @string.cdata` gives CDATA string spans while ordinary
  `CharData`/`@markup` stays plain; vendor declaration keywords, tags,
  properties/attributes, entities, comments and `ERROR` are mapped.
- **Make:** assignment/reference `(word)` names -> `constant` via dot-specific
  overrides over vendor `@string`; numeric assignment values -> `number`;
  `(ERROR)`/direct-child error captures -> `error`; vendor targets ->
  `constant`, conditionals/keywords/include/recipes/comments retained.
- **CMake:** numeric `unquoted_argument` -> `number`; `(ERROR)`/direct-child
  error captures -> `error`; vendored query evaluates all predicates with
  supported `#match?`/`#any-of?`/`#eq?` (no `#lua-match?` remains active).
- **CSS:** selectors split deterministically: tag/type selectors are `type`,
  class/id names are `constant` (with the `.`/`#` delimiter `operator`), pseudo
  class/element names are `keyword`, attributes stay `variable`, and custom
  properties `--*` are `constant`. Properties are `variable`; hex colors and
  common CSS value keywords are `constant`; strings, numbers, units (`type`),
  functional values (`function`), `@media`/`@import`/`@keyframes`/`!important`
  (`keyword`) and comment/punctuation spans follow the vendor mapping.
  `(ERROR)`/direct-child error captures -> `error`; `//` extras are comments.

Capture names map to the 14 classes via the M7-T20 table (`comment`, `keyword`,
`operator`/`delimiter`/`punctuation`, `string`/`escape`, `number`/`float`,
`type`/`constructor`/`tag`, `function`/`method`, `variable`/`property`/`field`/
`parameter`/`attribute`, `constant`/`boolean`, `regexp`,
`preproc`/`preprocessor`/`include`, `meta`/`label`/`embedded`/`namespace`/
`module`, `error`/`invalid` plus `.error`/`.invalid` suffix, and common
ecosystem modifiers `conditional`/`repeat`/`storageclass`/`exception` ->
`keyword`, `text`/`markup`/`none`/`spell`/`nospell`/`clean` -> `plain`).
Captures beginning with `_` are hidden query labels used only by predicates
and emit no spans or unknown-capture counts. Embedded queries have zero
unknown capture names and zero unsupported predicates for Go/C/Python/SQL/
HTML/XML/Make/CMake/CSS; Go/C/JS/Python/SQL/XML/Make/CMake/CSS predicate
filtering stays active. The vendored JavaScript query's two `#is-not? local` predicates
remain unsupported and ignored/counted (matches still require their supported
`#match?`/`#eq?` sibling predicates). The only vendored query edit is CMake's
two `#lua-match?` lines converted to `#match?` as documented in `NOTICE.md`.
Supplements are compiled into the query string; no external query files are
read at runtime.

## Production grammar additions: SQL, HTML, XML, Make, CMake, CSS

Pins and query notes are in `NOTICE.md`; all are MIT and verified by
`vendor/SHA256SUMS` (183 files), which also includes CSS parser+scanner
134,776 + 2,528 B and the 9 CSS v0.25.0 files. `gen_queries.py` appends each language's
`queries/<lang>.scm` after its vendor `highlights.scm` (XML uses
`tree-sitter-xml/queries/xml/highlights.scm`; CSS uses the unmodified
upstream `tree-sitter-css/queries/highlights.scm`).

Language names and detection (`trich_syntax_language_from_name` /
`trich_syntax_detect_language`, mirrored later by host integration):

- `sql` / `.sql`; `html` / `.html`, `.htm`, `.xhtml`; `xml` / `.xml`, `.xsl`,
  `.xslt`, `.xsd`, `.svg`, `.rss`, `.atom`, `.plist`, `.csproj`, `.vcxproj`,
  `.props`, `.targets`; `make`/`makefile` / basenames `Makefile`,
  `GNUmakefile`, `makefile`, `BSDmakefile` (case-insensitive) plus `.mk`,
  `.mak`, `.make`; `cmake` / basename `CMakeLists.txt` plus `.cmake` and
  `*.cmake.in`; `css`/`stylesheet` / `.css` only (case-insensitive; SCSS,
  LESS and SASS remain `plain`). Basename rules run before extension
  fallback; all extension checks are case-insensitive; unknown paths remain
  `plain`.

Grammar-specific limitations:

- **SQL:** DerekStride/tree-sitter-sql is a broad PostgreSQL/MySQL/SQLite-
  flavored grammar, best-effort rather than a specific dialect/parser;
  vendor version 0.3.9 does not check in a generated parser, so
  `src/parser.c` is reproducibly generated from its pinned `grammar.js` with
  `tree-sitter-cli@v0.24.7` (hash/provenance in `NOTICE.md`). Vendor
  `#match?` `%d` regexes do not match digits in POSIX ERE, so the supplement
  adds digit-based number/boolean overrides; SQL `@literal` strings otherwise
  remain string; no dialect-specific embedded languages.
- **HTML:** tree-sitter-html parses tags/attributes/doctype/comments/text and
  error recovery; there is no embedded JavaScript/CSS injection or separate
  `<script>`/`<style>` content grammar (script/style contents stay raw text).
  Vendor `@tag.error` maps to `error`; no HTML entities grammar (they remain
  plain text inside attribute/text nodes).
- **XML:** uses the tree-sitter-xml `xml` subgrammar only; DTD subgrammar is
  not vendored (DTD declarations/entities only partially supported by the XML
  grammar's DTD productions). XSD, SVG, RSS, Atom, plist and MSBuild files
  reuse this XML grammar (`.xsd`/`.svg`/etc. detect to `xml`), not dedicated
  schemas. Declaration/tags/attrs/entities/comments/CDATA are highlighted;
  ordinary `CharData` is plain and CDATA is `string`.
- **Make:** grammar is tree-sitter-make v1.1.1; basename detection covers the
  common exact names (case-insensitive) and `.mk`/`.mak`/`.make`, not every
  GNU extension. Recipes are shell text (no shell injection/highlighting);
  targets/variables/conditionals/includes/comments/recipe strings/numbers are
  covered; missing trailing newline at a recipe can report a grammar error.
- **CMake:** tree-sitter-cmake v0.7.6 covers commands, arguments (quoted,
  unquoted, bracket), variables, comments (line and bracket), blocks,
  conditionals, loops and functions/macros; it is not a full CMake language
  server and does not evaluate generator expressions or custom command
  semantics. Two upstream `#lua-match?` predicates are converted to
  equivalent `#match?` in the vendored query (documented exact diff in
  `NOTICE.md`), so all CMake query predicates are supported and evaluated.
- **CSS:** tree-sitter-css v0.25.0 covers CSS rule sets, selectors (type,
  class, id, attribute, pseudo, combinator/nesting), declarations, custom
  properties, values (strings, numbers/units, hex/functional colors, keywords),
  `!important`, comments, at-rules (`@media`, `@import`, `@supports`,
  `@keyframes`, `@namespace`, `@charset`, `@scope`, generic at-rules) and
  error recovery. Only `.css` (case-insensitive) routes to this grammar;
  `.scss`, `.sass` and `.less` stay `plain`/lexical in v1. HTML `<style>`
  blocks remain raw text (no embedded CSS injection).

## API summary and ownership

See `engine/trich_syntax.h` for exact signatures. Key contracts:

- **Lifecycle/config:** `trich_syntax_config_init` defaults:
  `max_source_bytes=16 MiB`, `max_line_bytes=1 MiB`, `max_captures=500000`,
  `max_spans=500000`, `max_spans_per_line=256`, `timeout_ms=0` (disabled),
  `max_windows=64` per revision. `trich_syntax_engine_new/free`,
  `set_config/get_config` (copies config; query caps immediate, size caps on
  next set/edit; resets window count). Engine owns copied text, tree,
  lazy per-language parser/query/regex caches; all freed on `engine_free`.
  Caller owns `trich_syntax_engine`, `trich_syntax_spans` items,
  `trich_syntax_changes` ranges and `trich_syntax_worker_result`; free them with
  the matching `*_free` (safe on zeroed/NULL). Inputs to `set_text` and
  `apply_edit` are copied; replacement bytes do not need to outlive the call.
- **Language registry:** `language_from_name` (`go`/`golang`, `json`, `c`,
  `js`/`javascript`, `py`/`python`, `sql`, `html`, `xml`, `make`/`makefile`,
  `cmake`, `css`/`stylesheet`), `detect_language` (`.go`, `.json`, `.c`/`.h`,
  `.js`/`.jsx`/`.mjs`/`.cjs`/`.ts` -> `js`, `.py`/`.pyw` -> `py`, `.sql`,
  `.html`/`.htm`/`.xhtml`, XML extensions `.xml`/`.xsl`/`.xslt`/`.xsd`/`.svg`/
  `.rss`/`.atom`/`.plist`/`.csproj`/`.vcxproj`/`.props`/`.targets`, Make
  basenames `Makefile`/`GNUmakefile`/`makefile`/`BSDmakefile` plus `.mk`/
  `.mak`/`.make`, CMake basename `CMakeLists.txt` plus `.cmake`/`*.cmake.in`,
  `.css`, else `plain`; basename rules run before extension fallback and all
  checks are case-insensitive), `language_name`, `language_supported`. `.ts` is
  routed to the JavaScript grammar on a best-effort basis because the
  TypeScript grammar is deferred by D22; it is not full TypeScript support.
  Per-instance per-language parser, query and regex cache is initialized
  lazily on first use and only for used languages (with JS/Python/SQL/HTML/
  XML/CMake/CSS external scanner state isolated per parser instance). There
  are no mutable globals.
- **Input/edit:** `trich_syntax_set_text` copies bytes, increments revision,
  resets window budget, applies source/line byte caps and parses with the
  deadline. Broken syntax recovers and is reported via
  `trich_syntax_engine_root_has_error`. `trich_syntax_edit_init` computes
  `new_end_byte` and 0-based row/byte-column points from old text + replacement;
  `trich_syntax_apply_edit` validates, updates the buffer, calls `ts_tree_edit`,
  reparses with the old tree and returns changed ranges relative to the new
  text (or one full range when there was no old tree). `changes.revision`
  matches the new engine revision.
- **Query:** `trich_syntax_query_range(engine,start,end,expected_revision,&spans)`
  clips `[start,end)` to the buffer and snaps both edges off UTF-8
  continuation bytes. `expected_revision != 0` rejects stale calls with
  `STALE_REVISION`/`REVISION_MISMATCH` without consuming a window. Each
  accepted query consumes one window from `max_windows` (reset by set/edit/
  set_config). Result carries revision, snapped window, status/state/reason,
  deterministic `error[192]`, timings (`parse/query/normalize/elapsed`), stats
  and class histograms, and dense spans `{line(1-based),start_byte,end_byte,cls}`.
- **Degradation/reasons:** `state` is `OK`, `DEGRADED`, `TRUNCATED` or `ERROR`;
  `reason` distinguishes `unsupported_language`, `max_source_bytes`,
  `max_line_bytes`, `parse_failed`, `parse_timeout`, `query_error`,
  `query_timeout`, `normalize_timeout`, `capture_cap`, `span_cap`,
  `line_span_cap`, `no_query`, `max_windows`, `cancelled`,
  `revision_mismatch`. Unsupported language, size caps, parse failure/timeout,
  query error/timeout, normalize timeout, capture cap and max windows return
  dense plain fallback for the window. `span_cap` returns a valid dense prefix
  (`TRUNCATED`/`span_cap`); `line_span_cap` rolls each over-cap line back to
  one dense plain span. Empty windows/files return 0 spans with 100% coverage.
- **Fallback:** host should treat any non-plain result/reason/status as
  authoritative and render plain/lexical fallback for `DEGRADED`/`TIMEOUT`/
  `CANCELLED`; spans alone are always safe to consume (dense, sorted,
  non-overlapping, never cross `\n`, UTF-8 boundaries respected; invalid UTF-8
  bytes are covered opaquely).

## M7-T27 host bridge API (`host_bridge.h`)

Include `host_bridge.h` (which includes `trich_syntax.h`) and link
`build/libtrich_syntax.a` + `-lpthread`; the host needs no tree-sitter/vendor
include path and no shared tree-sitter library. The bridge is built into the
same archive (`tree-sitter.o go_parser.o json_parser.o c_parser.o js_parser.o
js_scanner.o py_parser.o py_scanner.o sql_parser.o sql_scanner.o html_parser.o
html_scanner.o xml_parser.o xml_scanner.o make_parser.o cmake_parser.o
cmake_scanner.o css_parser.o css_scanner.o trich_syntax.o host_bridge.o`) so
host build integration is unchanged.

### Lifecycle/config

- `trich_host_config_init(&cfg)` defaults: `allow_go/allow_json/allow_c/
  allow_js/allow_py/allow_sql/allow_html/allow_xml/allow_make/allow_cmake/
  allow_css = 1` (new allow flags appended at the end of the allow fields), `small_doc_max_bytes = 256 KiB`, `sync_max_bytes = 16 KiB`,
  `window_max_lines = 1024`, `window_max_bytes = 512 KiB`,
  `window_max_line_bytes = 64 KiB`, `timeout_ms = 100 ms` (per parse/query
  engine op; 0 disables engine timeout), `coalesce_latest = 1`. Setting any
  allow flag to 0 makes matching requests FALLBACK `language_disabled`.
- `trich_host_new(cfg)` / `trich_host_free(b)` — one bridge owns one engine +
  one dedicated pthread. Separate instances are independent and thread-safe
  (tested with 11 concurrent Go/JSON/C/JS/Python/SQL/HTML/XML/Make/CMake/CSS
  bridges). `free` cancels
  queued/running work, joins the worker and frees engine/cache/spans
  (bounded, no leaked thread).
- `trich_host_set_config(b, cfg)` — copies config for subsequent requests;
  invalidates cache. In-flight job keeps its snapshot.
- `coalesce_latest=1` (default) always keeps only the latest request; a new
  request supersedes queued/running work and cancels the old engine operation.
  `coalesce_latest=0` rejects a new request with `-1` while older work is
  pending/running.

### Request (`trich_host_submit`)

`trich_host_request` fields: `doc_key` (required, < `TRICH_HOST_DOC_KEY_MAX`),
`language` (`go`/`golang`, `json`, `c`, `js`/`javascript`, `py`/`python`,
`sql`, `html`, `xml`, `make`/`makefile`, `cmake`, `css`/`stylesheet`) or
`filename` (same detection as `trich_syntax_detect_language`: extensions above
including `.css` plus Makefile / GNUmakefile / makefile / BSDmakefile
basenames and CMakeLists.txt basename) hint (language wins), `content_revision` (host revision), 0-based
`global_start_line`, and either `lines[]`/`line_count` (line contents WITHOUT
newline bytes, joined with single `\n` for parsing) or `text`/`text_len` raw
snippet/full-document bytes (line boundaries are `\n`; empty text = 0 lines).
`full_doc=1` marks a small full document (limited by `small_doc_max_bytes`);
`full_doc=0` marks an active window snippet (limited by window caps). Inputs
are copied, so callers may free them when submit returns. Embedded `\n` in a
`lines[]` entry or invalid arguments return `-1`.

- `global_start_line` matches the host's 0-based global row line number.
- Result `trich_host_span.line` is 0-based global (`global_start_line +
  snippet_line - 1`), `snippet_line` is 1-based (matching `trich_syntax`), and
  `start_byte`/`end_byte` are line-relative byte offsets (inclusive/exclusive)
  into the supplied line content. Window line boundaries and clipped lines are
  highlighted exactly as supplied bytes; an over-cap line is rejected as
  FALLBACK rather than truncated, and supplied line bytes are never extended.
- Sync/async threshold: a request with total snippet bytes <= `sync_max_bytes`
  and an idle worker is parsed synchronously inside `trich_host_submit`
  (bounded tiny-doc fast path; `0` disables). Larger requests always run on
  the worker, so first frame never blocks on a large parse. A 10 MB file must
  be sent as a window snippet, never as `full_doc`; `full_doc` above threshold
  immediately returns FALLBACK `full_doc_over_threshold` without parsing.
- Requests are theme-independent; switching theme/palette recolours cached
  host spans without resubmitting.

### Poll/take (`trich_host_poll` / `trich_host_take`)

Both take exact `(doc_key, content_revision, global_start_line,
global_end_line)` where end is exclusive (`start + line_count`). Non-blocking:
- `TRICH_HOST_POLL_READY` — spans are valid, dense per line (plain gaps filled,
  adjacent same-class merged, no newline crossing, UTF-8 snapped, matching
  `trich_syntax` normalized output). Broken-but-recovered syntax is READY with
  `root_has_error=1` and error-class spans.
- `TRICH_HOST_POLL_FALLBACK` — no spans (`span_count=0`, `spans=NULL`) and
  `reason`/`error` explain why; host keeps M7-T13 lexical/plain. No partial or
  corrupt spans are ever returned. Reasons are host precheck strings
  (`unsupported_language`, `language_disabled`, `no_language_hint`,
  `full_doc_over_threshold`, `window_lines_cap`, `window_bytes_cap`,
  `line_bytes_cap`) or engine reason names (`parse_timeout`, `query_timeout`,
  `normalize_timeout`, `cancelled`, `parse_failed`, `query_error`,
  `capture_cap`, `span_cap`, `line_span_cap`, `max_source_bytes`,
  `max_line_bytes`, ...); `syntax_status/state/reason` are also populated.
- `TRICH_HOST_POLL_PENDING` — latest matching request queued/running.
- `TRICH_HOST_POLL_STALE` — doc_key/revision/global range does not match the
  latest accepted request (old revision results are dropped deterministically
  with `stale=1`, `span_count=0`).
- `TRICH_HOST_POLL_NONE` — no request yet, or a ready result was already taken.
- `TRICH_HOST_POLL_ERROR` — invalid arguments/allocation failure.

`trich_host_poll` peeks and copies spans; `trich_host_take` moves/consumes the
ready result so a later poll is NONE. Caller initializes/frees
`trich_host_result` with `trich_host_result_init/free`. Rapid identical requests
after a READY result are served from the single-entry cache keyed by
doc_key + revision + window range + language + content hash (`cache_hit=1`,
no parse); FALLBACK results are not cached. `trich_host_cancel(b)` cancels
queued/running work and yields FALLBACK `cancelled`; `trich_host_wait(b, ms)`
is a blocking test/convenience helper (`0` ready, `1` timeout, `-1` none).

### Introspection (`trich_host_get_status`)

`trich_host_status` is designed for host `host_syntax` logs:
`engine` (`syntax`|`fallback`|`none`), `state` (`none`|`pending`|`running`|
`ready`|`fallback`), `parser_state` (engine state name or `pending`/
`fallback`), `syntax_status`/`syntax_state`/`syntax_reason`, `reason`,
`error`, `doc_key`, `request_seq`/`completed_seq`, `content_revision`,
`global_start_line`/`global_end_line`, `window_lines`/`window_bytes`,
`full_doc`, `language`, `span_count`, `elapsed_ms`/`parse_ms`/`query_ms`/
`normalize_ms`, `cache_hit`, `stale_dropped`/`stale_dropped_count`,
`pending`/`running`/`ready`/`has_result`/`worker_busy`, and counters
`requests`/`completions`/`coalesced`/`cache_hits`/`cancels`.

### Palette (`trich_host_palette_get` / `trich_host_palette_get_id`)

`trich_host_palette_get(TRICH_HOST_THEME_DARK|TRICH_HOST_THEME_LIGHT)` remains
the Solarized compatibility API; `trich_host_palette_get_id()` accepts stable
ids `TRICH_HOST_PALETTE_{SOLARIZED_DARK,SOLARIZED_LIGHT,MODERN_DARK,
MODERN_LIGHT,GRUVBOX_DARK,GRUVBOX_LIGHT,CATPPUCCIN_MOCHA,CATPPUCCIN_LATTE,
NORD_DARK,NORD_LIGHT,TOKYO_NIGHT,TOKYO_DAY,KANAGAWA_WAVE,KANAGAWA_LOTUS,
EVERFOREST_DARK,EVERFOREST_LIGHT}` and `trich_host_palette_name()` returns the
legacy/log name (`dark`/`light` or canonical ids such as `modern-dark`,
`catppuccin-mocha`, `tokyo-night`). Each returns a static 14-class
table in `trich_syntax_class` order with RGB and `italic` flag (always 0:
native renders comments upright), plus background primary/extra RGB
(Solarized light extra `#eee8d5`, modern/extended palettes carry their
`status_bg` as extra background). Both APIs are generated at runtime from the
single registry `palette/palette_data.h`; there is no duplicate hardcoded
table in `host_bridge.c`. The JSON mirrors `palette/solarized_tokens.json`,
`palette/modern_tokens.json`, `palette/themes_tokens.json` plus UI/lexical
`palette/palette_ui.json` are
verified by `palette/check_palette.py` from `--palette` / `--palette-ui`
dumps: byte-exact color/style/background/UI/lexical parity, WCAG contrast
>=3.5:1 for all 14 classes against every background (modern body plain
>=4.5:1 and actual min 5.16/4.63), duplicate-color checks, pairwise RGB
distinctness >=20 (modern min 35.6/29.1), modern neutral non-cream light
surface, and distinct Dir accents/body/secondary UI contrast floors. UI
active-line metadata also follows Bred parity (todo 164): `active_line` equals
`cursor` and both equal `gutter_active_fg` (the focused current-line gutter
number orange) in every palette, and `active_line_dim` is that orange blended
40% over the background for inactive editable panes, with focused/inactive
contrast and distinctness checked against background/selection; measured
focused/inactive contrasts are printed in the check PASS summary (inactive
Solarized dark 40% blend is ~1.325:1, checked against a documented 1.3:1
decorative-underline floor). Diff colors remain host/M7-T13 classic
green/red/yellow/blue, not this table.

### Host event-loop integration outline (M7-T18)

1. **Window/legacy text source:** subscribe to negotiated windowed view
   (`view_schema:2`, M7-T22) when available and feed the active pane's
   `window_start_line` + `lines[]` as `full_doc=0` (`trich_host_request`).
   Without windowed view, feed the small legacy buffer text as `full_doc=1`
   only when its bytes <= `small_doc_max_bytes`; larger legacy buffers use the
   visible slice as a window or stay on M7-T13 lexical. Use one bridge per
   active buffer/view (one doc_key each).
2. **Dirty/revision invalidation:** on any window/content update, submit with
   the new `content_revision` (or increment a local revision if the host has
   none) and exact global window range. Do not reuse old spans for a different
   revision; poll with the new revision and ignore STALE. Theme/palette
   changes do not resubmit — recolour cached spans. Coalescing lets keyboard/
   scroll bursts submit rapidly; only the latest runs.
3. **Poll/timeout/redraw:** never block the frame on a parse. Submit, render
   the previous valid spans or M7-T13 lexical/plain for the dirty revision
   immediately, then poll non-blocking each frame (and/or arm a short frame
   timer ~4–16 ms while PENDING) and call `trich_host_take` on READY to update
   the host span cache and request a redraw. Hidden/inactive views need no
   polling; `trich_host_wait` is optional for headless tests, not the render
   loop.
4. **Fallback:** on `FALLBACK` (or any non-READY status/engine timeout/error),
   drop bridge spans for that revision and let the host's existing M7-T13
   bounded lexical scanner or plain renderer handle the visible lines. If a
   worker times out, the engine state is reset and the next request is clean.
5. **Theme recolor from cached spans:** keep the bridge's class spans in the
   host's per-line cache keyed by doc/view + revision + window; on theme
   switch swap `trich_host_palette_get_id(palette_id)` and redraw from cached
   spans with no syntax request/parse. Ignore the palette style flag: native
   renders all classes upright
   (no italic/shear).

### Bridge metrics/limits (shared container, 2026-12-20)

`./build/host_bridge_test --bench` (synthetic Go source; window = 64 lines
from the middle, 10 MB source never passed as full document):
- 1 MB doc window: 952 B snippet, request 0.010 ms, total 3.58 ms (parse
  3.22 ms), 392 spans, peak RSS delta +1,396 KiB (2,868 → 4,264 KiB).
- 10 MB doc window: 1,042 B snippet, request 0.005 ms, total 2.91 ms (parse
  2.63 ms), 402 spans, peak RSS delta +684 KiB (13,264 → 13,948 KiB); no
  full-file parse/tree.
- `full_doc=1` 10 MB rejected FALLBACK `full_doc_over_threshold` in 7.87 ms,
  0 spans, no parse; 1 MB in 1.10 ms.
- 256 KiB async window timeout (`timeout_ms=0.1`): FALLBACK `parse_timeout`
  in ~2.45 ms; cancel running: FALLBACK `cancelled` in 1.96 ms; destroy during
  pending: worst 0.084 ms, threads 1→1.
- 64 bridge create/request/destroy cycles: RSS 13,036 → 13,036 KiB, threads
  1→1; 11 concurrent bridges (Go/JSON/C/JS/Python/SQL/HTML/XML/Make/CMake/CSS)
  × 20 iterations pass deterministically.

### JavaScript/Python parser cost measurement (shared container, 2026-12-20)

Measured against the production `build/libtrich_syntax.a` with synthetic valid
JS/Python source (same unit shape as the Go benchmark; 64-line middle window
through the async host bridge with `sync_max_bytes=0`; full query uses default
`max_spans=500000`, so 10 MB full queries report `span_cap` truncated output):

| Measurement | JavaScript | Python |
| --- | ---: | ---: |
| 1 MB full parse / query+norm / total | 244.5 ms / 261.6 ms / 510.3 ms | 309.9 ms / 228.8 ms / 542.1 ms |
| 1 MB full spans / peak RSS | 423,002 / 69,912 KiB | 365,992 / 77,632 KiB |
| 10 MB full parse / query+norm / total | 1,952.1 ms / 352.1 ms / 2,321.6 ms | 2,878.7 ms / 356.6 ms / 3,254.2 ms |
| 10 MB full spans / peak RSS | 500,000 (span cap) / 452,908 KiB | 469,494 (span cap) / 505,420 KiB |
| 1 MB window (64 lines, ~1.0–1.2 KiB snippet) | 13–30 ms total, 419 spans | 7.6 ms total, 397 spans |
| 10 MB window (64 lines, ~1.1–1.3 KiB snippet) | 13.3 ms total (parse 12.4 ms), 407 spans | 8.6 ms total (parse 7.1 ms), 407 spans |
| window peak RSS delta (1 MB / 10 MB) | ~1.4–1.7 MiB / 1.7 MiB | ~2.0 MiB / 2.2 MiB |

Parser object sizes: JS parser+scanner 434,744 + 5,608 B; Python
parser+scanner 516,336 + 5,504 B (together +962,192 B objects; archive grew
from 1,271,086 B to 2,243,280 B, +972,194 B / +76.5%). The later SQL/HTML/XML/
Make/CMake/CSS additions add parser+scanner objects SQL 2,495,296 + 4,264 B,
HTML 18,584 + 13,176 B, XML 60,344 + 7,704 B, Make 195,840 B, CMake
84,184 + 3,128 B and CSS 134,776 + 2,528 B (archive 5,302,030 B total,
+141,406 B over the pre-CSS 5,160,624 B). Clean `-O2` build time and max RSS
stayed within the D22/acceptance budgets (see below); the
acceptance archive-size default was raised from 2,000,000 B to 3,000,000 B for
the two JS/Python grammars, then to 7,000,000 B for SQL/HTML/XML/Make/CMake/CSS
(~24% headroom over the measured 5,302,030 B; CSS clean build measured
13.68 s CPU / 217,780 KiB max RSS on 2026-12-24). Host startup with the new
archive was unchanged within
shared-host variance (same-source temp build vs canonical old-lib binary:
`trich-ask startup` bench ready median 162.1 ms vs 157.7 ms, stage ready
median 13.3 ms vs 10.1 ms; no startup-path code changed, D12 budgets
untouched). Host-only incremental rebuild (`touch wayland-host.c`, temp copy,
`-O0` default) was 1.83 s wall / 1.73 s CPU, under D22's 2 s/4 s budget;
incremental syntax archive rebuild after touching `host_bridge.c` was 1.32 s
wall / 1.11 s CPU.

## Threading, timeout and cancellation model

- **Instances:** separate `trich_syntax_engine` instances are independent and
  safe to use concurrently from different threads (tested 11 concurrent
  Go/JSON/C/JS/Python/SQL/HTML/XML/Make/CMake/CSS threads with identical span
  hashes). There is no
  shared mutable state. One engine is not reentrant; serialize
  `set_text`/`apply_edit`/`query_range` per instance. Trees/parsers/queries
  are never shared across instances.
- **Timeout:** `timeout_ms` is a wall-clock (`CLOCK_MONOTONIC`) per-operation
  budget: it covers the `set_text`/`apply_edit` parse call, and separately the
  `query_range` query+normalization work (progress callbacks for parse/query
  and periodic normalization checks). It is not one cumulative submission
  deadline; host/worker should apply an outer frame/job deadline and cancel.
  On timeout parse returns `TIMEOUT` with `parse_timeout`; query returns dense
  plain fallback with `query_timeout` or `normalize_timeout`.
- **Cancellation:** `trich_syntax_engine_cancel` sets an atomic flag safe from
  another thread during an in-flight operation; cancelled operations return
  `CANCELLED` with dense plain fallback. The flag resets at the start of each
  public operation.
- **Worker:** `trich_syntax_worker` owns one engine and one dedicated pthread.
  At most one job is in flight (`worker_set_text`/`worker_apply_edit` copy
  inputs at submit; submit while busy returns -1). `worker_wait(timeout_ms)`
  returns 0 with a copied result (caller frees), 1 if still running, -1 if
  no job/invalid. `worker_cancel` requests engine cancellation;
  `worker_busy` queries state. `worker_free` cancels, signals, joins, frees
  pending job/result and engine. A worker can be reused across jobs; worker
  create/destroy cycles restore thread count and keep RSS flat.

## Build and tests

```sh
cd syntax
make clean && make -j1                 # cached -O2 build/libtrich_syntax.a
make test                              # build + run C self-tests
./host_bridge_check.sh                 # bridge unit/bench/palette/SHA check
make host-bridge-test                  # run bridge unit tests
make host-bridge-bench                 # 1MB/10MB bridge window bench
./acceptance_check.sh                  # M7-T18 syntax acceptance gate + benchmarks
make acceptance                        # build + run acceptance_check.sh
./syntax_check.sh                      # full build/archive/API/parity/SHA/bench/bridge/acceptance check
make check                             # same as ./syntax_check.sh
make bench                             # 1MB/10MB timing/RSS + worker timeout/cancel
```

`syntax_check.sh` verifies the 183-file production vendor tree (the shared
runtime/Go/JSON/C pins plus JS/Python/SQL/HTML/XML/Make/CMake/CSS scanners and
SQL generated parser) with `sha256sum -c`, archive members
(`tree-sitter.o go_parser.o json_parser.o
c_parser.o js_parser.o js_scanner.o py_parser.o py_scanner.o sql_parser.o
sql_scanner.o html_parser.o html_scanner.o xml_parser.o xml_scanner.o
make_parser.o cmake_parser.o cmake_scanner.o css_parser.o css_scanner.o
trich_syntax.o host_bridge.o`),
no shared tree-sitter link (`ldd`), all C self-tests (including JS/JSX/Python
and SQL/HTML/XML/Make/CMake/CSS fixtures, classes, zero unknown captures, zero
unsupported predicates, broken syntax, incremental SQL edit and 11-way
concurrent engines), span parity for Go/JSON/C
against an out-of-tree build of untouched `syntax-pilot` engine + CLI harness
on 18 fixtures (including `m7t25_go.go`, `m7t25_c.c`, all broken-Go fixtures,
CRLF, invalid UTF-8, empty/newlines, long line, random 4 KiB and UTF-8/range
windows), deterministic SHA-256 repeats including JS/JSX/Python/SQL/HTML/XML/
Make/CMake/CSS/M7-T25/broken/auto-detection fixtures, 1MB/10MB timing/RSS/worker
checks, and `host_bridge_check.sh`
(bridge unit tests including full-doc Go/JSON/C/JS/JSX/Python + SQL/HTML/XML/
Make/CMake/CSS valid/broken/random/invalid UTF-8/CRLF/long-line, windowed global
mapping including SQL/CSS, new allowlist disables, revision stale
drop, cache, coalescing, timeout/cancel, destroy pending, 11 concurrent
bridges, 64-cycle RSS, 1MB/10MB window bench, palette JSON/C parity + contrast
(all 16 palettes + UI/lexical metadata),
deterministic dump SHA-256 repeats). `SYNTAX_CLEAN_BUILD=1 ./syntax_check.sh`
cleans first. The Go/JSON/C pilot oracle is compiled into
`build/syntax-check/pilot/`; `syntax-pilot/` itself is never written.

## M7-T18 syntax acceptance gate

`engine/acceptance_test.c` links only `build/libtrich_syntax.a` with the
public `host_bridge.h` + `engine/trich_syntax.h` headers (`-I. -Iengine`, no
vendor include path). `acceptance_check.sh` enforces the gate and prints one
concise metric line per check:

- **Matrix (61 cases, 4,735 spans):** Go/JSON/C valid fixtures (including
  M7-T25/multiline), broken brace/JSON/C, unterminated Go/C strings/comments
  and unterminated JSON string, random 4 KiB, invalid UTF-8, CRLF, 20k long
  line, empty Go; plus JavaScript (`small.js`, `small.jsx`, `m7t25_js.js`,
  broken, invalid UTF-8, CRLF, 20k long line, random 4 KiB, empty), Python
  (`small.py`, `m7t25_py.py`, broken, invalid UTF-8, CRLF, 20k long line,
  random 4 KiB, empty), and SQL/HTML/XML/Make/CMake/CSS valid (`small.sql`,
  `small.html`, `small.xml`, `Makefile`, `CMakeLists.txt`, `small.css`) +
  broken (`broken_sql.sql`, `broken_html.html`, `broken_xml.xml`,
  `broken_make.mk`, `broken_cmake.cmake`, `broken_css.css`) plus CSS
  invalid-UTF-8/CRLF/20k-long-line/random/empty cases. Every case must be READY, dense/per-line/UTF-8 valid,
  byte-identical to a direct `trich_syntax` engine query, and report
  `root_has_error=1` for broken/unterminated syntax. A direct-engine
  `production_languages` check also verifies registry/detection for all six
  names/paths, zero unknown captures and zero unsupported predicates on all 12
  new fixtures, error spans on broken fixtures, and an incremental SQL edit.
- **Determinism:** matrix repeated 3x in-process with identical span hash;
  `--dump-matrix` output repeated twice and compared byte-for-byte with
  SHA-256 (`cases=61 spans=4735`).
- **Revision/coalescing:** stale rev1 dropped (`STALE`, zero spans) after a
  small rev2; 10 rapid edit revisions coalesce (`coalesced>=5`,
  `requests==10`), intermediate revisions stale, final spans dense and equal
  to direct engine.
- **Safety:** engine timeout (`timeout_ms=0.1`) returns FALLBACK
  `parse_timeout` with zero spans; running cancel returns FALLBACK `cancelled`
  with zero spans; 8 destroy-during-queued/running cycles restore thread count
  and stay under the destroy budget.
- **Fallback:** unsupported language (`ruby`), disabled Go/JS/Python/SQL/
  HTML/XML/Make/CMake/CSS languages (all new allow flags off), no language hint,
  `full_doc` over threshold, window lines/bytes
  caps and line bytes cap all return FALLBACK with `span_count=0`,
  `spans=NULL`; timeout/cancel also assert zero spans.
- **Palette/theme:** shared registry vs `palette/solarized_tokens.json`,
  `palette/modern_tokens.json`, `palette/themes_tokens.json` and
  `palette/palette_ui.json` byte-exact parity for all 16 palettes, WCAG contrast
  >=3.5:1 on all backgrounds (modern body >=4.5:1, min 5.16/4.63), duplicate
  color rejection, pairwise RGB distinctness >=20 (modern min 35.6/29.1), no
  italic styling; cached spans keep the same SHA after a dark/light or
  Solarized<->modern palette switch (`cache_hit=1`, no reparse).
- **Window benchmark:** synthetic Go 1MB/10MB source, 64-line middle window
  (`sync_max_bytes=0`), async arrival (`PENDING` or already `READY` if the
  worker completed before the first poll), window spans dense and
  direct-engine-identical, peak RSS delta isolates the snippet (no full parse);
  the same 1MB/10MB file as `full_doc=1` rejects FALLBACK
  `full_doc_over_threshold` fast with zero spans.
- **Build/size/RSS:** isolated clean `-O2 -j1` build from copied sources
  (does not disturb the working `build/`), incremental rebuild after touching
  `host_bridge.c`, no-op incremental make, archive size/members, no shared
  tree-sitter link, and 64 bridge create/request/destroy cycles checking RSS
  delta and thread count.

Pass budgets (constants in `engine/acceptance_test.c` unless noted; env
overrides in `acceptance_check.sh`):

| Check | Threshold | Measured 2026-12-24 |
| --- | ---: | ---: |
| matrix cases / spans / repeats | 61 / 4735 / 3 | 61 / 4735 / 3 PASS |
| window submit (1MB/10MB), CPU | <= 50 ms | 0.007 / 0.010 ms |
| window ready total (1MB/10MB), wall | <= 500 ms | 4.496 / 4.633 ms |
| window peak RSS delta | <= 32,768 KiB | 12 / 4 KiB |
| full_doc reject (1MB/10MB), CPU | <= 250 ms | 0.778 / 8.157 ms |
| timeout / cancel wall | <= 2000 / <= 1000 ms | 5.016 / 3.629 ms |
| destroy worst (8 cycles), wall | <= 1000 ms | 2.841 ms, threads 1->1 |
| lifecycle RSS delta (64 cycles) | <= 8,192 KiB | 0 KiB, threads 1->1 |
| palette min contrast / distance | >= 3.5 / >= 20 | Solarized 3.57/23.1; modern 4.63/29.1 (dark 5.16/35.6) |
| clean build CPU / max RSS | <= 30 s / <= 320 MiB | 13.68 s CPU / 217,780 KiB (2026-12-24; earlier 22.52–23.11 s CPU / 217,656–217,740 KiB two 2026-12-20 runs) |
| incremental / no-op CPU | <= 4 s / <= 2 s | 0.38 s / 0.00 s (2026-12-24) |
| `libtrich_syntax.a` size | <= 7,000,000 B | 5,302,030 B |

Work done on the caller thread (sync threshold, request submit, precheck
rejects) is budgeted in `CLOCK_THREAD_CPUTIME_ID`; build budgets use
`user+sys` CPU time (`%U+%S`), so scheduler preemption on a loaded shared
host does not fail a work budget. Timeout/cancel/destroy and async completion
budgets remain real `CLOCK_MONOTONIC` wall bounds. Timeout/cancel tests use a
slow document and wait for the worker to be running before cancelling;
non-timeout tests disable the host bridge timeout; thread-count checks wait
for joined workers to be reaped; async tests accept `PENDING` or an already
`READY` result and bound all waits with generous poll/timeout loops.

Overrides: `ACCEPT_CLEAN_BUILD_MAX_S` (30),
`ACCEPT_CLEAN_BUILD_MAX_RSS_KB` (327680; raised from 262144 for the larger SQL
parser compile, measured ~212 MiB), `ACCEPT_INCREMENTAL_MAX_S` (4),
`ACCEPT_NOOP_MAX_S` (2), `ACCEPT_LIB_MAX_BYTES` (7000000; raised from
3000000 for SQL/HTML/XML/Make/CMake/CSS, measured 5,302,030 B). Log:
`build/acceptance-check/acceptance_check.log`.

### Measured build and sample results (shared container, 2026-12-24 for CSS)

Environment: gcc/cc `-O2`, 8-CPU shared container, `-j1`. Host load makes
timings approximate; reproduction in `build/syntax-check/syntax_check.log`.

| Metric | Result |
| --- | ---: |
| clean `make -j1` (`-O2`, runtime+Go+JSON+C+JS+Python+SQL+HTML+XML+Make+CMake+CSS+engine) | 2026-12-24: 14.69 s wall, 13.68 s CPU, 217,780 KiB max RSS; earlier 11-grammar runs 23.52–24.16 s wall, 22.52–23.11 s CPU, 217,656–217,740 KiB max RSS (2026-12-20; earlier 6-grammar clean runs were 9.45–18.37 s wall / 9.14–17.66 s CPU) |
| incremental `host_bridge.c` rebuild (`-O2 -j1`) | 0.81–0.93 s wall, 0.75–0.80 s CPU (two 2026-12-20 runs; earlier 0.51–1.32 s) |
| host-wayland incremental rebuild (temp copy, `-O0`, touch `wayland-host.c`) | 1.83 s wall, 1.73 s CPU (<=2 s wall / <=4 s CPU D22 budget) |
| no-op incremental `make -j1` | 0.00–0.01 s wall |
| `build/libtrich_syntax.a` | 5,302,030 B, 21 objects (tree-sitter 274,000; Go 234,376; JSON 10,408; C 641,600; JS parser 434,744 + scanner 5,608; Python parser 516,336 + scanner 5,504; SQL parser 2,495,296 + scanner 4,264; HTML parser 18,584 + scanner 13,176; XML parser 60,344 + scanner 7,704; Make parser 195,840; CMake parser 84,184 + scanner 3,128; CSS parser 134,776 + scanner 2,528; engine 111,664; host_bridge 35,584) |
| `build/syntax_test` | 2,093,328 B (`size` text 2,032,961 + data 13,320 + bss 16) |
| 1 MB Go full query | parse 181.5 ms, query 135.0 ms + norm 46.5 ms, query_range 185.8 ms, total 367.3 ms, 435,459 spans (264,386 tokens), peak RSS 80,040 KiB |
| 1 MB Go incremental edit | 13.7 ms, 1 changed range / 1 B |
| 10 MB Go window `0:4096` | parse 1,835.3 ms, query 1.4 ms + norm 0.25 ms, query_range 1.7 ms, total 1,837.0 ms, 1,947 spans (1,181 tokens), peak RSS 442,460 KiB |
| 10 MB Go incremental edit | 187.6 ms, 1 range / 128 B, peak RSS 452,596 KiB |
| 10 MB worker `timeout_ms=1` | 17.0 ms wall, status `timeout`/`parse_timeout`, 278 dense plain spans in 4 KiB, peak RSS 463,736 KiB |
| 10 MB worker external cancel | 15.6 ms wall, status `cancelled`/`cancelled`, 278 plain spans, peak RSS 463,912 KiB |
| 64 engine create/destroy cycles | RSS 50,388 → 50,388 KiB; peak unchanged 52,852 KiB |
| worker cycles (cancel=4, timeout=8) | threads 1 → 1; RSS 55,612 → 65,752 KiB (warm reused allocator); peak 75,444 KiB |
| external cancel of 10 MB engine parse | 9.2 ms wall, status `cancelled` |
| 1 MB JS/Py full query | JS parse 244.5 ms, total 510.3 ms, 423,002 spans, peak RSS 69,912 KiB; Py parse 309.9 ms, total 542.1 ms, 365,992 spans, peak RSS 77,632 KiB |
| 10 MB JS/Py full query | JS parse 1,952.1 ms, total 2,321.6 ms, 500,000 spans (span cap), peak RSS 452,908 KiB; Py parse 2,878.7 ms, total 3,254.2 ms, 469,494 spans (span cap), peak RSS 505,420 KiB |
| 1 MB/10 MB JS/Py 64-line window | JS 13–30 ms / 13.3 ms, 419 / 407 spans, peak RSS delta ~1.4–1.7 MiB; Py 7.6 / 8.6 ms, 397 / 407 spans, peak RSS delta ~2.0–2.2 MiB |

Parity passed byte-identically against both pilot engine and pilot harness on
all Go/JSON/C fixtures: small Go 44 spans, JSON 28, C 70, M7-T25 Go 56,
M7-T25 C 79, multiline 70, broken string/comment/brace 21/16/19, CRLF 17,
invalid UTF-8 17, empty/newlines 0/0, longline 10, random 4 KiB 555, ranges
13/1/32. Deterministic SHA-256 repeats matched for Go/JSON/C and the JS/JSX/
Python fixtures; see the logs for all hashes.

## Host-wayland integration (M7-T18; not wired here)

Include and compile with the public header only; the host needs no
tree-sitter/vendor include paths:

```make
# in host-wayland/Makefile (illustrative pattern)
SYNTAX_DIR := ../syntax
SYNTAX_LIB := $(SYNTAX_DIR)/build/libtrich_syntax.a
SYNTAX_HEADER := $(SYNTAX_DIR)/host_bridge.h
SYNTAX_ENGINE_HEADER := $(SYNTAX_DIR)/engine/trich_syntax.h
SYNTAX_SOURCES := $(SYNTAX_DIR)/Makefile $(SYNTAX_DIR)/gen_queries.py \
	$(SYNTAX_DIR)/engine/trich_syntax.c $(SYNTAX_DIR)/engine/trich_syntax.h \
	$(SYNTAX_DIR)/engine/trich_syntax_internal.h \
	$(SYNTAX_DIR)/host_bridge.c $(SYNTAX_DIR)/host_bridge.h \
	$(wildcard $(SYNTAX_DIR)/queries/*.scm)

# Cached archive: built once by the syntax make; host-only edits do not touch
# these prerequisites, so parser objects are never rebuilt.
$(SYNTAX_LIB): $(SYNTAX_SOURCES) | $(BUILD_DIR)
	$(MAKE) -C $(SYNTAX_DIR) -s build/libtrich_syntax.a

$(HOST_OBJ): $(HOST_SOURCE) service-client.h $(CORE_HEADERS) $(XDG_SHELL_HEADER) \
	$(SYNTAX_HEADER) $(SYNTAX_ENGINE_HEADER) | $(BUILD_DIR)
	$(CC) $(CFLAGS) -I$(BUILD_DIR) -I$(CORE_DIR) -I$(SYNTAX_DIR) \
		-I$(SYNTAX_DIR)/engine -c -o $@ $(HOST_SOURCE)

$(BIN): $(HOST_OBJ) $(CLIENT_OBJ) $(PROTO_OBJ) $(CORE_OBJS) $(SYNTAX_LIB)
	$(CC) $(CFLAGS) -o $@ $(HOST_OBJ) $(CLIENT_OBJ) $(PROTO_OBJ) $(CORE_OBJS) \
		$(SYNTAX_LIB) $(LDLIBS) -lpthread
```

- **C flags:** host's existing `-std=c11` is sufficient; add
  `-I$(SYNTAX_DIR)` and `-I$(SYNTAX_DIR)/engine` and optionally `-pthread` for
  clarity. Do not add `-I$(SYNTAX_DIR)/vendor/...` for host code; only
  `host_bridge.h` + `engine/trich_syntax.h` are public.
- **Link:** link `build/libtrich_syntax.a` **after** host/core objects that
  reference `trich_host_*`/`trich_syntax_*`; add `-lpthread` (static archive
  contains the tree-sitter runtime, all eleven grammar parsers, JS/Python/SQL/
  HTML/XML/CMake/CSS external scanners, `trich_syntax.o` and `host_bridge.o`; no shared
  tree-sitter library is needed or linked). The archive depends only on libc +
  pthread.
- **Make dependency:** the archive is a normal cached target. Ordinary
  host-wayland source edits recompile only host objects and relink (no parser
  recompiles, no syntax make invocation while the archive is current). If
  pinned vendor files ever change, run `make -C syntax clean &&
  make -C syntax` (or add vendor paths to `SYNTAX_SOURCES`).
- **Host use:** create one `trich_host_bridge` per active buffer/view; use
  `--no-syntax` -> plain; submit visible window lines with the service
  `content_revision`/`window_start_line` (or small full doc), render previous/
  lexical spans immediately, poll non-blocking each frame with small timeout
  (`trich_host_poll`/`trich_host_take`), cancel stale work on newer edits or
  destroy the bridge on buffer close; map returned line-relative byte spans
  through `expand_line`/glyph clusters and map classes via
  `trich_host_palette_get_id(palette_id)`. On FALLBACK keep the M7-T13 lexical/plain
  path. The bridge is theme-independent, so theme switches recolour cached
  class spans without reparsing.

## D22 compliance

- **Vendored, pinned, offline:** runtime v0.27.3 + Go v0.25.0 + JSON v0.24.8 +
  C v0.24.2 carried over from the M7-T17 pilot pins, plus pinned MIT
  JavaScript v0.25.0 (`44c892e0`) and Python v0.25.0 (`293fdc02`) with their
  upstream `scanner.c`, plus pinned SQL v0.3.9 (generated parser from pinned
  grammar via `tree-sitter-cli@v0.24.7`), HTML v0.23.2, XML v0.7.0, Make
  v1.1.1, CMake v0.7.6 and CSS v0.25.0 with upstream scanners (one documented CMake query
  predicate conversion); `vendor/SHA256SUMS` records all 183 files and
  verifies; `NOTICE.md` records versions/URLs/commits/archive hashes/licenses;
  no system tree-sitter package or network fetch is used. Build needs only a C
  compiler + `ar` and `python3` for deterministic query-header generation
  (from vendored/generated files).
- **Build budget:** cached separate `-O2` static archive; clean first build may
  exceed 2 s per D22 (measured 23.52–24.16 s wall / 22.52–23.11 s CPU /
  CSS clean build on 2026-12-24 measured 14.69 s wall / 13.68 s CPU /
  217,780 KiB max RSS; earlier 11-grammar clean builds were 23.52–24.16 s wall /
  22.52–23.11 s CPU / 217,656–217,740 KiB max RSS on the shared host;
  earlier 6-grammar runs were 9.45–18.37 s wall / 9.14–17.66 s CPU / ~147 MiB).
  Incremental syntax rebuild after touching `host_bridge.c` was 0.38 s CPU
  (2026-12-24; earlier 0.75–0.80 s CPU / 0.81–0.93 s wall); host-only
  incremental `wayland-host.c` compile+link was 1.83 s wall / 1.73 s CPU,
  within the 2 s/4 s budget; no-op make is ~0.00 s. Parser objects are
  independent and cached. The JS/Python additions grew the archive by
  972,194 B (to 2,243,280 B); SQL/HTML/XML/Make/CMake grew it to 5,160,624 B;
  CSS grew it to 5,302,030 B (+141,406 B). Acceptance's archive budget was
  raised from 2 MB to 3 MB, then to 7 MB for the new grammars, and clean-build
  RSS cap from 256 MiB to 320 MiB for the SQL parser compile; D12 startup
  budgets remain unchanged.
- **Lazy/worker/timeout/caps/fallback:** lazy per-instance/per-language parser
  and query init, bounded worker with timeout/cancel, source/line/capture/span/
  per-line/window caps, dense plain fallback for degradation, windowed
  `query_range`, incremental edit changed ranges. Host must not parse large
  files synchronously for first frame (confirmed: 10 MB parse ~1.8 s/442 MB
  Go, ~1.95 s/453 MB JS, ~2.88 s/505 MB Python under shared load; 64-line
  windows stay ~3–13 ms and ~1–2 MiB RSS delta).
- **Priority/colors:** M7-T25 Solarized 14-class palette JSON plus modern
  family and shared `palette/palette_data.h` registry mirrored by JSON
  metadata (JSON/C parity +
  contrast checked); engine/bridge output only class enums + style flag (0)
  flag. Diff classic treatment stays host/M7-T13. Host pixel validation
  remains M7-T18.

## Remaining risks and limitations

- **Not wired into host yet / host fixture note:** M7-T18 is next; no
  pixel/first-frame/theme rendering measurements here. Palette JSON/C parity +
  WCAG contrast are checked here; real display contrast/anti-aliasing is
  pending host acceptance. M7-T18 still must map bytes through its
  glyph-cluster path and keep classic diff colors. **After merge the lead must
  update `host-wayland/test-syntax-host.sh`:** its `broken.js`
  case currently expects unsupported-language lexical fallback; with JS
  grammar support it now parses as tree-sitter READY with recovered error
  spans, so that lexical-fallback fixture needs an actually unsupported
  extension (e.g. `.rs`), and JS/Python/SQL/HTML/XML/Make/CMake host coverage
  (including the new `allow_*` flags and host-side detection mirror) should be
  added.
- **Bridge scope/limits:** one bridge serves one active doc/view at a time
  (latest request wins; use one bridge per buffer); latest-only coalescing
  means intermediate revisions never produce spans (desired for scroll/edit
  bursts); the single-entry cache is keyed by doc_key/revision/range/language/
  content hash and caches only READY results; full_doc is bounded by
  `small_doc_max_bytes` (256 KiB default) and window snippets by
  `window_max_lines/bytes/line_bytes` (1024 / 512 KiB / 64 KiB default), over
  cap is FALLBACK with no spans rather than partial truncation. The bridge
  maps each submitted window snippet as its own parse unit: cross-window
  grammar state (e.g. a raw string started above the window) is not seeded
  from the full file; host windows include limited overscan and can fall back
  to lexical. `sync_max_bytes` (16 KiB) is a bounded synchronous fast path,
  not a full-file parse. Changing config applies to subsequent requests.
- **Engine parser reset:** M7-T27 fixed `trich_syntax.c` to call
  `ts_parser_reset` after an aborted/timed-out tree-sitter parse; without it
  tree-sitter resumes the cancelled parse for the next document (caught by
  coalesce/cancel bridge tests). Existing M7-T26 parity/self-tests still pass.
- **Per-operation timeout:** `timeout_ms` separately budgets parse and
  query+normalize, not one cumulative job; bridge timeout is engine per-op
  timeout, and host may still apply an outer frame deadline via
  `trich_host_cancel`.
- **Large files:** full 10 MB tree is ~442 MB peak RSS / ~1.8 s Go, ~453 MB /
  ~1.95 s JS and ~505 MB / ~2.88 s Python on this shared container; tree
  teardown and incremental edits scale with tree size (~0.19 s edit at 10 MB
  Go). Use windows, worker, caps and cancellation; full-file query is not
  frame-safe. Capture/span cap degrades the window to plain/truncated rather
  than resuming later.
- **Query/grammar limits:** predicate support is the M7-T20 POSIX ERE subset
  (`#match?`/`#not-match?`/`#eq?`/`#not-eq?`/`#any-of?`/`#not-any-of?`);
  unsupported predicates are ignored/counted (JavaScript's vendor query has
  two `#is-not? local` predicates). C is C-only (no C++); Go selector fields
  stay variable; JSON keys stay string (intentional merge); JS regex literals
  follow the vendor `@string.special` mapping to `string`; JS `.ts` is routed
  to the JS grammar on a best-effort basis without a TypeScript grammar;
  Python/JSX queries cover class/tag/attribute/delimiter/error basics; SQL is
  grammar-best-effort across dialects, XML XSD/SVG/RSS/Atom/plist reuse the
  XML subgrammar (no DTD), HTML has no embedded JS/CSS injection, Make
  recipes are plain shell text and basename detection is the common set,
  CSS v1 covers `.css` only (SCSS/LESS/SASS remain plain and HTML `<style>`
  stays raw text), and CMake has no generator-expression evaluation; broken-
  syntax recovery is grammar-driven (unclosed comment/string only partially
  represented; missing `}` at EOF has no node). UTF-8 byte model only, no
  injections or other encodings. JS/Python/SQL/HTML/XML/CMake/CSS external
  scanners are vendored and compiled; Go/JSON/C/Make have no external scanner.
- **Build/object weight:** C parser object is 641,600 B; JS parser+scanner
  440,352 B; Python parser+scanner 521,840 B; SQL parser+scanner 2,499,560 B;
  HTML 31,760 B; XML 68,048 B; Make 195,840 B; CMake 87,312 B; CSS
  137,304 B; the `-O2`
  12-grammar clean build was 14.69 s wall / 13.68 s CPU / 217,780 KiB max RSS
  on 2026-12-24 (earlier 11-grammar runs 23.52–24.16 s wall / 22.52–23.11 s CPU /
  217,656–217,740 KiB max RSS; earlier 6-grammar runs ~9.5–18 s / ~147 MiB).
  `-O2` recommended for parse/query speed. Shared-host timings vary by load;
  numbers above are single-run samples, not isolated CPU medians.
- **Duplicate implementation:** production engine keeps the M7-T20
  normalization/predicate implementation from the pilot engine; for Go/JSON/C
  the pilot CLI harness remains the oracle and parity is asserted by
  `syntax_check.sh` (the pilot has no JS/Python/SQL/HTML/XML/Make/CMake/CSS
  grammars, so those are covered by production self-tests, matrix, and
  deterministic SHA repeats).
