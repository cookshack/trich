# 077 — Makefile tree-sitter highlighting: stop transient big red ERROR spans while paging/scrolling

Status: done 2026-12-24 — merged `33d6bc5a5` (worker `d56413bc4` + lead README docs): bounded synthetic Make window framing for partial `full_doc=0` windows (conditional ifeq/endif balance, target/assignment continuation prelude, trailing backslash/sentinel postlude, mapped synthetic lines outside visible global range, full-doc/non-Make/async/cache/timeout/lexical unchanged); `134-makefile-window.sh` 116-line fixture pages/scrolls 26 steps verifying tree-sitter ready Make logs, zero error-red pixels on ordinary lines, error red only at broken line, top PPM parity; real repo Makefile evidence pre-fix max_red=6770/7 frames -> post-fix 0 red across 30 steps; lead gates: focused 134/076 x2 PASS, full host check 79/79 PASS 36.0s unit 88/0; worker serial full 77/77 PASS; syntax library unchanged; residual heuristic define/unindented continuation and framed window log range documented)
Priority: p1
Area: host-wayland syntax highlighting / tree-sitter window parsing / Make error mapping
Verified against: main `4b8eb60d3` (2026-12-23; host/syntax code unchanged since `ef97c17e1`; 075/033/082/088/089/090/091/094 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `host-wayland/{host_render.c,host_internal.h,tests/076-m7-syntax.sh,new Makefile window/syntax focused test if needed,README.md}`;
`syntax/{queries/make.scm,engine/*,fixtures/*,README.md}` only if the
parser/query/window contract must change; no logic-go/launcher/bench edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 036 owns `host_render.c`/`host_internal.h`/`wayland-host.c`/host tests/README (wait/clear or explicit split); cards 076/078; 089/090/091 merged test baselines; syntax changes coordinate D22/acceptance; no logic-go/launcher/bench edits. **Doc-only coordination:** README/test numbering; 045 is merged. Syntax library changes coordinate D22/acceptance/tests and share `host_render.c` with 076/078, so serialize or batch carefully. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner report / goal

Owner report (2026-12-22): opening `~/src/trich/Makefile` and paging down shows
big red sections that suddenly disappear when moving/redrawing. Makefile
highlighting must be stable at every scroll/page position; real syntax errors
may be colored, but normal Makefile lines must not flash as a red error block
because a window was parsed without its enclosing context.

## Current state (verified on main `ef97c17e1`; unchanged on `132cd4d96`)

- M7-T18/T28 async tree-sitter highlighting runs in `host_render.c` via
  `host_ts_prepare`, `host_ts_submit`, `host_ts_take_line`,
  `host_ts_install_ready`, `host_ts_poll_async`, slots/cache and lexical
  fallback. Make is enabled (`host_ts_init` sets `ts->cfg.allow_make = 1`;
  `host_ts_lang_allowed`/`host_ts_bridge_lang` include `SYN_LANG_MAKE`;
  `syntax/engine/trich_syntax.c` maps `make`/`makefile` and Makefile basenames).
- `syntax/queries/make.scm` appends `(ERROR) @error` and
  `(ERROR (_) @error)` captures; `syntax/README.md` notes the Make grammar can
  report a grammar error on recipe/context edge cases (including missing
  trailing newline). The `error` class is drawn in the red error palette.
- For windowed service views (`h->windowed_on && ae->has_window`) and large
  non-windowed documents over `small_doc_max_bytes`, `host_ts_prepare` slices
  only the visible `rows` lines (`window_start_line`/`first_line` or
  `scroll_top` + `vis_rows`) and submits `full_doc=0` with
  `global_start_line=start`. A window that starts in the middle of a Makefile
  target/recipe/conditional/continuation can lose enclosing context and make
  tree-sitter report ERROR nodes spanning large visible regions; moving/page
  down replaces the cache/request and the red spans disappear.
- Existing Make syntax coverage uses the tiny `syntax/fixtures/Makefile`
  full-doc parse and does not exercise paging/scrolling through a real large
  Makefile with recipes, line continuations, tabs, conditionals, `$(shell ...)`
  and incomplete-looking local windows.

## Requirements

- Reproduce the owner case on `~/src/trich/Makefile` (or a checked-in large
  Makefile fixture copied from it) under headless Weston/script: open it, page
  down/scroll through every offset, capture `host_syntax` logs/PPM/style spans,
  and identify whether the red block comes from window-local tree-sitter
  ERROR captures, stale async replacement, cache invalidation, or lexical
  fallback state. Record a deterministic failing case before fixing.
- Make highlighting stable across arbitrary window/page starts:
  - Provide tree-sitter with sufficient enclosing context for partial windows
    (e.g. include preceding target/recipe/condition context or a bounded
    context margin before the visible start, or parse the full document for
    bounded Makefiles/large docs when within budget), and map returned spans
    by global line correctly so there is no offset drift or flash;
  - If a window-local parse reports ERROR on an otherwise valid region,
    prefer keeping the previous valid same-document result/lexical fallback
    while replacement parses, and/or narrow Make `@error` mapping so
    incomplete window context does not paint broad red spans (without hiding
    genuine broken syntax);
  - Preserve async off-loop parsing, cache/revision invalidation, bounded
    time/memory/bytes, lexical fallback determinism, and existing dark/light
    palettes/partial redraw behavior. No huge red flash followed by a later
    clear; no stuck red after moving away.
- Add a deterministic regression fixture/test (extend `076-m7-syntax.sh` or add
  a uniquely named focused script registered in the host runner) with a
  multi-screen Makefile containing recipes with tabs, continuations,
  variables/`$(shell ...)`, conditionals/includes, comments, long lines, and
  a broken line; page/scroll across boundaries and assert stable spans/PPM
  and expected error coloring only on the actual broken line. Run focused test
  twice and full host check once.
- If query/engine changes are needed, update `syntax` fixtures/acceptance
  checks and README; keep all existing language syntax checks/PPM baselines
  unchanged.

## Acceptance

- Focused Makefile/syntax host test PASS twice; `make -C
  host-wayland check` PASS once (report timing/JSON).
- If `syntax` changed: `make -C syntax check` (or
  documented acceptance target) PASS and report results/artifact sizes.
- Demonstrate real `~/src/trich/Makefile` page-down/scroll PPM/log evidence
  with no transient big red ERROR block on ordinary lines; report branch,
  commit hash, commands/results, root cause, fix, and residual limitations.
  No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-077"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-077-makefile-syntax "$WT" main`
  (reuse/reset it if it already exists).
- Read `host_render.c` `host_ts_*`/`syntax_fetch_line`/`host_ts_take_line`,
  `syntax/engine/host_bridge.*`, `syntax/queries/make.scm`, and the existing
  `076-m7-syntax.sh` checks before coding.
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one trich commit; report branch, hash, tests/results, evidence,
  and residual risks.
