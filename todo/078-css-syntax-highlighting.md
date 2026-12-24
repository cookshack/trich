# 078 — Add CSS syntax highlighting to the native syntax library and host

Status: done 2026-12-24 — merged `0b4c2c3eb` (vendor tree-sitter-css v0.25.0 commit dda5cfc5 MIT / pinned SHA256SUMS; queries/css.scm + engine enum/detect `css`/stylesheet `.css`/bridge allow_css/docs/fixtures; host SYN_LANG_CSS detection/mode CSS/icon css 0xf742 or CS badge/bridge/lexical fallback comment+brace depth/palette classes dark+light; CSS block comment/no line token/brace indent unchanged; `137-css-syntax.sh` + host unit metadata + sample.css + editops sample count + README/help docs; lead gates: syntax check PASS cases=61 spans=4735 production_languages=6 fixtures=12 lib 5,302,030B +2.7%/new 14.69s wall within budgets, focused 137/076 x2 PASS, full host check 80/80 PASS 33.9s unit 101/0; residual SCSS/LESS/SASS plain, HTML style raw text)
Priority: p1 (owner-visible syntax parity)
Area: syntax library / host-wayland detection + highlighting / CSS
Verified against: main `4b8eb60d3` (2026-12-23; host/syntax code unchanged since `ef97c17e1`; 075/033/082/088/089/090/091/094 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `syntax/{vendor/*css*,queries/css.scm,engine/trich_syntax.c,trich_syntax.h?,host_bridge.c,host_bridge.h,fixtures/*,Makefile,NOTICE.md,README.md,syntax_check.sh,acceptance_check.sh,engine/*tests}`;
`host-wayland/{host_render.c,host_internal.h,tests/076-m7-syntax.sh,new CSS focused test if needed,README.md}`;
`samples/` only if adding a CSS sample is useful.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 036 owns `host_render.c`/`host_internal.h`/`wayland-host.c`/host tests/README (wait/clear or explicit split); cards 076/077; 089/090/091 merged test baselines; syntax changes coordinate D22/provenance/acceptance; no logic-go/launcher/bench edits. **Doc-only coordination:** README/test numbering; syntax library changes coordinate D22/grammar provenance/acceptance tests; no logic-go/launcher/bench edits. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner report / goal

Owner report (2026-12-22): "missing css highlighting". Electron Bred highlights
CSS files; trich currently detects/highlights Go, JSON, C, JS, Python,
SQL, HTML, XML, Make and CMake, but `.css` is treated as plain text (no syntax
lang/mode/highlighting). Add CSS highlighting with the same tree-sitter
library, detection, mode/status, fallback, bounds, and test standards as the
existing languages.

## Current state (verified on main `ef97c17e1`; unchanged on `132cd4d96`)

- `host-wayland/host_render.c` `SyntaxLang`/`syntax_specs`/
  `host_ts_*` and `host_internal.h` `SYN_LANG_*` cover Go/JSON/C/JS/Python/SQL/
  HTML/XML/Make/CMake; there is no `SYN_LANG_CSS`, CSS mode/detection, bridge
  language or query.
- `syntax/engine/trich_syntax.c` `trich_syntax_language_from_name`/
  `detect_language` and `engine/trich_syntax.h` enumerate the same language set
  (no CSS); `syntax/vendor/` has grammars for the supported set
  plus tree-sitter itself, and no tree-sitter-css. `syntax/README.md` lists
  CSS as unsupported/absent; HTML explicitly has no embedded `<style>`/JS
  injection.
- Host README notes `.css`/`.scss`/`.sass`/`.less` only for brace/indent
  heuristics (`host_render.c` brace-language smart indent); syntax
  highlighting/mode still falls back to plain. Existing `samples` has no CSS
  sample (`sample.html`/`sample.css` not in native samples list).
- `img/css.svg` exists for the mode/icon convention; existing syntax fixtures/
  acceptance matrix cover all supported languages including broken inputs,
  long lines, CRLF/invalid UTF-8, windowed global ranges, fallback budgets and
  PPM/token palettes.

## Requirements

- Add CSS syntax support end-to-end:
  - Vendor/provenance-pin a tree-sitter CSS grammar suitable for the existing
    syntax library (add NOTICE/license/provenance/build sources per
    `syntax/NOTICE.md`/README conventions; keep the static-library and build
    budget constraints). Add `queries/css.scm` with deterministic capture
    precedence for selectors/types/classes/ids/attributes/pseudo, properties,
    values (strings, numbers/units, colors/hex/functional, keywords/important),
    comments, at-rules/`@media`/`@import`/`@keyframes`, nesting/punctuation and
    ERROR recovery, following the existing query/rank/normalize contract.
  - Extend `trich_syntax` language enum/name/detect (`css`/`stylesheet` hints,
    `.css` extension case-insensitive; if adding only `.css` v1, document that
    SCSS/LESS/SASS remain lexical/plain unless explicitly included), bridge
    result/error/limits, `allow_css` config/CLI env/usage, acceptance fixtures
    (`small.css`, `broken_css.css`, random/long/CRLF/invalid UTF-8 cases),
    budget/worker/cache tests and README/NOTICE. Preserve all existing
    languages and shared tree-sitter/bridge behavior.
  - Host: add `SYN_LANG_CSS` spec/detection (`syntax_lang_from_name`/
    `syntax_detect_language`/`syntax_lang_name`/bridge mappings), enable
    `ts->cfg.allow_css`, mode/status/icon (`css` / `CSS` / `img/css.svg` or
    existing mode convention), lexical fallback (at least CSS comments,
    strings, numbers/units, hex/functional colors, property names and important
    if tree-sitter is unavailable/budgeted), duplicate/refine the existing
    brace-smart-indent and comment-region behavior (CSS has no line-comment
    token; keep comment region semantics correct), and palette/theme colors for
    distinct CSS classes in dark/light. Do not regress HTML embedded-content
    behavior (embedded `<style>` highlighting can remain a documented
    limitation unless implemented safely).
- Tests/docs:
  - `syntax`: full check/acceptance including CSS valid/broken/
    long/random/windowed/cache/worker limits and no unknown captures; update
    `syntax_check.sh`/`host_bridge_check.sh`/`acceptance_check.sh` expected
    matrix/hashes/fixture lists.
  - Host focused syntax/CSS headless test twice (add unique runner script if
    not extending `076-m7-syntax.sh`): CSS detection/basename/extension,
    tree-sitter READY + fallback/lexical/budget paths, windowed page/scroll
    highlighting stability, dark/light PPM distinct classes, mode icon/status,
    long/malformed/garbage safety, token/log non-leak; full host check once.
  - Update `host-wayland/README.md`, `syntax/README.md` language lists/limits,
    `logic-go/README.md` only if shared docs reference language list, and
    optionally add `samples/sample.css` + samples README if within sample caps.
    Coordinate fenced CSS code-block styling with card 076 markdown viewer if
    it lands first; keep canonical `.state`/`.frame`/`.trace` fixtures
    unchanged.

## Acceptance

- `make -C syntax check` (and documented acceptance target) PASS
  with CSS fixtures; report static library size/build/time deltas and test
  matrix.
- Focused CSS/syntax host tests PASS twice; `make -C host-wayland
  check` PASS once (report timing/JSON); `make -C logic-go test`
  only if service/core comment or mode behavior changes.
- Report branch, commit hash, exact commands/results, PPM/span evidence for
  CSS classes in dark/light, limits/fallback behavior, provenance/license
  changes, and residual limitations (e.g. SCSS/LESS/embedded HTML CSS). No
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-078"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-078-css-syntax "$WT" main`
  (reuse/reset it if it already exists).
- Read `syntax/README.md` production grammar/query/bridge conventions,
  `host_render.c` `SyntaxSpec`/`host_ts_*`, `076-m7-syntax.sh`, and
  `syntax/NOTICE.md` before coding.
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one trich commit; report branch, hash, tests/results, evidence,
  and residual risks.
