# M7-T13 — Host token-span renderer + bounded incremental syntax fallback

Status: done
Owner: agent

## Goal

Revised after planning review: the original host-only hand-written lexer was
not tree-sitter-class and ignored the full-file view/data-path cliffs. Split
the work: this card builds the **renderer/token-span foundation + bounded,
cached incremental lexical fallback** that every syntax engine (including the
future tree-sitter engine M7-T17/M7-T18) and massive files need. It is an
honest baseline/fallback, not advertised as tree-sitter quality; tree-sitter
pilot/integration are M7-T17/M7-T18, and windowed data path is M7-T16.

## File ownership

Edit only `host-wayland/{wayland-host.c,test-headless.sh,README.md}`
and append Evidence to this card only. Host-wayland files are serialized in
order M7-T14 -> M7-T10 -> M7-T12 -> M7-T13; do NOT start until lead confirms
host branch free. Depends on M7-T12 palette/theme and M7-T14 command registry
(for optional `syntax status` command); do NOT edit bin/logic-go/m5/root
docs/LEDGER/STATUS/PROTOCOL.

## Requirements

- Token span model independent of engine: `{byte_start, byte_end, class}` per
  line (classes plain, comment/doc, keyword, string, number, type/class,
  function/variable/property, constant/boolean/null, regexp, preprocessor/meta,
  operator/punctuation, error, diff-add/diff-del/diff-header/diff-hunk/context).
- Renderer: draw colored spans with RGB foreground blending, preserving exact
  existing shaping/kerning/cursor/UTF-8/tab/control expansion. **Do not split
  HarfBuzz shaping at token boundaries**: shape expanded line once as today,
  map glyph clusters to token classes through the same `expand_line`
  transformation/clamped offsets, and color per glyph/cluster. Preserve
  ink/buffer_ink stats and exact pixels for plain unsupported/diff/status/
  prompt/overlay lines; cursor x/y and point columns unchanged. Syntax color
  via active palette (M7-T12 dark/light); theme switch recolors from cached
  tokens without re-lexing.
- Bounded incremental lexical fallback in host C (no new dependencies):
  deterministic table-driven scanner with per-line checkpoint state (e.g.
  every 64–256 lines: block comment/string/heredoc-like state where
  applicable), line/span cache keyed by language + line text/revision,
  dirty-range invalidation from changed line (if only windowed lines are
  available, seed/restart safely), visible-window-only scanning, hard caps
  (line display bytes/columns, token/spans per line, scan bytes/time budget)
  and deterministic degrade-to-plain on budget/overflow/unsupported input.
  Handle unterminated strings/comments, broken syntax, invalid UTF-8, NUL/C0
  controls, tabs/CRLF, random binary bytes without crash/hang/OOM. Language
  detection from extension/title: Go, C/C++, JavaScript/TypeScript, Python,
  JSON, shell, Markdown, diff/patch; unknown -> plain. Do not scan the whole
  file per frame/keystroke; expose additive log `info host_syntax lang=...
  state=... spans=... ms=...` (rate-limited/deterministic status command via
  M7-T14 registry `syntax status` if useful), `--no-syntax` disable flag.
  Diff/Code rows: color unified diff headers/add/del/hunk/context and preserve
  Code row selection/actions/metadata; source lexer remains fallback/baseline.
- Palette/token colors documented from Electron Solarized mapping
  (`js/wode-theme.mjs`, `js/theme-solarized*.mjs`): e.g. comments
  base/accent, keywords/strings/numbers/types/functions distinct, plus
  diff-add/diff-del/hunk colors chosen for contrast in both dark/light and
  documented (classic green/red or Electron patch colors; don't mix silently).
- Headless tests: Go/JS/JSON/Python/C/diff fixtures render multiple distinct
  PPM colors; comments/strings/keywords/numbers/types/functions distinguishable;
  multi-line comment/string state and edit invalidation; unterminated
  strings/comments, broken syntax, invalid UTF-8/NUL/controls, random bytes,
  long line (e.g. 100KB) clipped/budgeted with no crash and plain-degrade
  deterministic; diff +/-/hunk colored; dark+light palettes; theme switch
  recolor; cursor x/y/edit/save byte-exact; plain text pixels unchanged;
  existing tests ALL PASS; `make -C host-wayland check` twice +
  workflow-host + 36-stage logic-go gate. Update README with explicit
  baseline/fallback quality limits, caps/languages/colors, tree-sitter plan.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
PASS twice; `./m5/workflow-host.sh` PASS; full 36-stage
`make -C logic-go test` PASS. Report branch/commits, commands/
results, token class/color matrix, caps/cache/degrade behavior, PPM evidence,
files changed, limitations (be explicit this is lexical, not tree-sitter).

## Evidence (M7-T13)

- Branch `agent/trich-m7t13`; implementation commit `dd67a885a` (`M7-T13: host
  token-span renderer + bounded lexical syntax fallback`); this Evidence append
  is the following commit on the same branch. Worktree:
  `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t13`.
- Files changed: `host-wayland/wayland-host.c`,
  `host-wayland/test-headless.sh`,
  `host-wayland/README.md`, and this card (Evidence only). No
  Electron/Rust/Go/service-client/bin/m5/root docs/LEDGER/STATUS/PROTOCOL or
  other cards touched.
- Renderer: `draw_text_run_ex` still shapes each expanded line once with the
  same HarfBuzz/FreeType calls/order; `expand_line_ex` is byte-identical to the
  old `expand_line` and optionally builds `expanded byte -> source byte`; each
  glyph cluster maps (clamped) to its source span class and blends that RGB.
  Cursor/point/status/title/prompt/overlay ink and `ink_pixels`/
  `buffer_ink_pixels` are unchanged. Plain/unknown/`--no-syntax`/degraded lines
  use the original `expand_line`+`draw_text_run` path. Pre-change baseline
  check: legacy scratch dark PPM and `--theme light` core PPM byte-identical;
  test suite also verifies `--no-syntax` buffer pixels equal unknown-text
  (`plain.txt`) in both themes while syntax-enabled Go differs. Theme switches
  recolor from cached spans (`cache=hit`, `scanned=0`, same spans, no re-lex).
- Token class/color matrix (Electron Solarized shared accents from
  `js/theme-solarized*.mjs`/`js/wode-theme.mjs`; plain/operator/context follow
  active `text_primary`, preproc uses base0/base00; diff explicitly uses classic
  green/red/yellow/blue, documented in README):
  - comment/doc `#d33682`; keyword `#2aa198`; string `#859900`; number
    `#6c71c4`; type/class `#268bd2`; function/variable/property `#cb4b16`;
    constant/boolean/null `#b58900`; regexp `#268bd2`; error `#dc322f`.
  - preprocessor/meta dark `#839496` (base0), light `#657b83` (base00).
  - operator/punctuation and plain/context: dark `#e6e6e6`, light `#586e75`.
  - diff-add `#859900` (green), diff-del `#dc322f` (red), diff-header `#b58900`
    (yellow), diff-hunk `#268bd2` (blue), diff-context active `text_primary`;
    separate M7-T12 row background fills untouched.
- Scanner/languages: table/spec-driven C lexical scanner (not tree-sitter):
  line/block comments, single/double strings, Go raw backticks, JS template
  literals, Python triple quotes/prefixes, shell multiline quotes/variables,
  JS regexp heuristic, C preprocessor, Markdown headings/quotes/lists/inline/
  fenced code, unified diff lines; Code rows map row `kind`/prefix markers
  (`diff-header`/`diff-hunk`/`diff-add`/`diff-del`/`diff-context`). Detection:
  `.go`; `.c/.h/.cc/.cpp/.cxx/.hh/.hpp/.hxx/.inl/.m/.mm`; `.js/.mjs/.cjs/.jsx/
  .ts/.tsx/.mts/.cts`; `.py/.pyw/.pyi`; `.json/.jsonc/.json5`; `.sh/.bash/.zsh/
  .ksh/.dash`+bashrc/profile; `.md/.markdown/.mdown/.mkd`; `.diff/.patch`;
  unknown plain/unsupported. Handles unterminated strings/comments, broken
  syntax, invalid UTF-8/C0/DEL/NUL, deterministic random bytes, tabs/CRLF and
  long lines boundedly.
- Cache/caps/degrade: per-window `HostSyntax` (no shared/global state) with 128
  line-span cache entries keyed by doc id+language+line number+content hash/
  length+predecessor state (+Code row kind), 128 checkpoints every 128 lines.
  Visible-window-only scanning; content change at line N invalidates N+ entries
  and re-lexes (dirty counter), changed predecessor state re-lexes affected
  lines, missing predecessor/checkpoint safely seeds normal state. Hard caps:
  4096 source bytes/line, 1024 display columns, 128 spans/line, 65536 scan
  bytes and 4 ms accumulated lexer scan time per render pass. Deterministic
  states: `ok`, `disabled`, `unsupported`, `budget` (bytes/cols/scan bytes/
  time), `overflow` (span cap), `invalid` (NUL/C0/DEL/invalid UTF-8); degraded
  lines omit spans and plain-render. Additive deduped log
  `info host_syntax lang=... cache=hit|miss|partial|none spans=... ms=...
  state=... lines=... scanned=... hits=... misses=... dirty=... theme=...`,
  `--no-syntax` flag, and M7-T14 command `syntax status` (also script
  `command run syntax status`) logging `host_syntax_status ...`.
- Headless M7-T13 section added to `test-headless.sh` (all prior sections
  preserved): core Go/JS/JSON/Python/C/diff/shell/Markdown/note fixtures in
  dark+light with distinct PPM exact color probes and backgrounds; note.go
  multi-line comment row checks (comment rows magenta, no keyword in
  continuation, keyword/function on func row); service Code fixture
  (`m6-row.events.jsonl`) diff add/del/hunk PPM colors in dark and add/del +
  light background, plus `code-row move` logs preserving `service_row`
  `kind=diff-add/del/context actions=1`; `syntax status` logs/commands;
  service script theme toggle dark->light->dark with `cache=hit scanned=0`
  same spans, PPM light differs and dark reverts byte-equal to step 1; edit
  `text */` into note.go logs `cache=partial dirty=1`, saved bytes exact,
  cursor logs `cursor_col=0/2 cursor_line=1`; `--no-syntax` and plain identical
  buffer pixels; broken.js/unterminated.go state ok no crash; invalid.go
  state invalid spans 0; deterministic random.go state invalid/budget/overflow;
  longline.go 100KB state budget spans 0; wide.go display-col cap budget;
  overflow.go span-cap overflow; token non-leak and clean service quit.
- Verification in worktree (final tree):
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
    -> `test: ALL PASS` twice (including `test: PASS M7-T13 host
    token-span/colors/cache/edit/theme/degrade/PPM under Weston` and `test:
    PASS M7-T13 host lexical syntax baseline/cache/theme/edit/diff/degrade/token
    under Weston`).
  - `./m5/workflow-host.sh` -> `m5-workflow: PASS all M5 combined
    headless Weston workflow phases` (phase1/phase2/phase3 PASS).
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 37/37 stages (final `[37/37] M7-T16 windowed view v2 checks`
    PASS; M7-T13 does not edit service-client/logic-go).
- Limitations (explicit): this is an honest bounded lexical fallback/baseline,
  not tree-sitter quality: no grammar/AST validation, no nested comments, no
  shell heredoc tracking, no JSX/TS grammar, heuristic function/type/property/
  regexp classification; Code diff-context class uses `text_primary` (no visual
  change from plain) and Code diff-header/hunk mapping is exercised in core
  `.diff` and Code `@@` hunk rows; windowed service views with no cached
  predecessor/checkpoint restart state at the window start (safe seed); theme
  switches recolour cached tokens only; the span/cache model is engine-
  independent so M7-T18 can replace the scanner later without changing renderer
  or CLI/log contracts.
