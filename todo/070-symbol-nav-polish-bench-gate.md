# 070 — Symbol navigation polish, workspace configuration, bench evidence, and full regression gate

Status: queued: in-flight branch `agent/trich-todo-070` WIP head `a0b4963`; own 070 slice `fbd98ec..25f0cca` includes `fbd98ec` symbol cache disable/cleanup counters/lifecycle diagnostics, `ea0c20d` symbol overlay truncation/pointer parity/in-flight messages/host test164, `a6084d5` omnisearch handoff doc/fixture snapshot check/symbol docs/recipe, `daf7d01` symbol bench harness/provenance checker/doc, `e257018` clean symbol bench result/doc, `b0ce5d2` cache prune/invalidation bench gate, `25f0cca` isolate perf cache fixture; branch tail `5f1b8d0..a0b4963` duplicates already-merged 112 phase B commits on older base — lead integrate only 070 slice or clean-rebase onto main `55c650a`. Own 070 files: `logic-go/{lsp_config.go,lsp_test.go,service.go symbol handler,symbol-index-check.mjs,symbol_index.go,symbol_index_service.go,symbol_index_test.go,PROTOCOL.md,SYMBOLS.md,README.md,OMNISEARCH-HANDOFF.md,fixtures/symbols/gvmd-gvm-libs/*}`, `host-wayland/{host_render.c,host_special_views.c,README.md,tests/164-symbol-polish.sh}`, `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `agent-cli/README.md`; base `939c964`; avoid duplicate launch
Priority: p2
Area: options/workspace UX / bench / docs / regression / omnisearch handoff
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 WIP `f4a9bc4`, 070 WIP `a0b4963` (own slice `fbd98ec..25f0cca`; tail `5f1b8d0..a0b4963` duplicates 112B))
Touches: `logic-go/` (cache/root/option polish if needed, checks,
PROTOCOL/README/SYMBOLS); `host-wayland/` (UX polish/tests/README);
`agent-cli/` (docs/demos if needed); `bin/` (roots/
options/config docs or schema only if needed, serialize with active launcher
cards); `bench/` (new reproducible symbol/query results + docs);
docs.
Conflicts: **Hard deps:** none (066-069 merged `19eac3649`/`116d05b13`/`718de1a19`/`ccb8c9c89`). **Hard file conflicts:** active **070** WIP own slice `fbd98ec..25f0cca` on branch `agent/trich-todo-070` owns `logic-go/{symbol_index*.go,lsp_config.go,lsp_test.go,symbol-index-check.mjs,service.go symbol/LSP handler}` + `symbol_index_test.go`; symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `host-wayland/tests/164-symbol-polish.sh`; `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`; docs `logic-go/{PROTOCOL.md,SYMBOLS.md,OMNISEARCH-HANDOFF.md,README.md}`, `host-wayland/README.md`, `agent-cli/README.md`; fixtures `logic-go/fixtures/symbols/gvmd-gvm-libs/*`. Branch head `a0b4963` also carries commits `5f1b8d0..a0b4963` duplicating already-merged 112 phase B (m4/m5/latency files) on an older base — lead must integrate only the 070 slice `fbd98ec..25f0cca` or clean-rebase onto main `55c650a` (do not re-merge duplicate 112B). Active **064** WIP `f4a9bc4` owns top option schema/overlay/processes/service/restore/host_processes/host_commands/host_prompts/host_special_views/host_internal/tests163/bin option schema/profile checks/bench top-bench/docs PROTOCOL/PROCESSES; shared `host_special_views.c` (070 symbol pointer parity vs 064 Options overlay edit/reset), `service.go` (070 symbol handler vs 064 top-option plumbing/098 view-ring handlers) and README/PROTOCOL/bench docs require named function/hunk splits or serialize. **Split required:** active **098** owns view/ring/restore handlers in `service.go`/`restore.go` — split 070 symbol handler vs 098 view/ring vs 064 top-option plumbing or serialize (070 host/bench files disjoint from 098 logic service except docs/fixtures); live **103/105** own VC handlers `vc.go`/`service.go` + VC host special views/tests138 — split `service.go`/`host_render.c`/`host_special_views.c` hunks or serialize; **104** owns hint/footer/header text removal hunks vs 070 overlay draw functions (named `host_render.c`/`host_special_views.c` split); **107** isearch dispatch/status render vs 070 overlay draw (split render/service hunks); **108** About link row/resolver in `host_special_views.c` vs 070 pointer parity (named split); **109** BTN_MIDDLE/PRIMARY clipboard vs 070 `host_special_views.c` pointer parity (split if shared); **110** Assist partial `host_render.c` geometry vs 070 overlay functions (named split); **117** pane top-border chrome in `host_render.c`/`host_internal.h` vs 070 overlay functions (named split); **119** scroll/redraw helper/internal vs 070 overlay functions (split `host_render.c`/`host_internal.h` hunks); **122** tab-bar draw/geometry in `host_render.c`/commands/input vs 070 overlay functions (named split); **124** palette/theme registry/Options/options schema/fixtures vs 070 overlay `text_emph`/draw hunks and docs/fixtures (named split or serialize; 064 also owns current option schema/fixtures); **113** test-runner production files disjoint (070 adds new test164/bench files/results, does not edit runner/Makefile/test-headless/logic test.sh; docs/timing only). **Doc-only coordination:** README/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/bench docs/test.sh/test numbering; lead integrates docs. **Parallel-safe with:** 113 (runner files disjoint; docs/timing only), 098 with named `service.go`/`restore.go` split (PROTOCOL/test docs only), 064 with named `host_special_views.c`/`service.go`/bench-doc splits; host cards avoiding 070's overlay/bench/option files or with named splits. Preserve 075 profile roots as default search roots (not allow-lists), 065 provider order/capability bounds, 066-069 behavior, 127 per-pane modelines, 106 cwd model, token/secret redaction, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Finish the symbol-navigation work for daily use and leave a clean, tested
foundation for omnisearch: polished config/roots/cache UX, reproducible bench
numbers, docs/recipes, and full regression gates.

## Requirements

- Options/config UX: provider enable/order, LSP server config, index/cache
  limits and language toggles if approved in 065/069 via existing option layers
  with schema/defaults/validation/reset; profile roots workflow documented and
  ergonomic for gvmd + gvm-libs (example `root()`/init.mjs + `trich-profile-
  config`/recipe, root path display, save/restore across roots); cache stale/
  prune/cleanup behavior and diagnostics safe (no abs paths/secrets/option
  values in logs); no startup regression when features unused.
- Polish: candidate picker/workspace-symbol/references UX edge cases, loading/
  resolving/stale/cancel/error messages, long names/paths truncation, click/
  keyboard parity, theme/font/zoom, tab/split/history interactions; keymap/
  describe-command docs updated; no prompt/topbar conflicts.
- Bench/evidence: committed reproducible numbers (follow existing bench result
  conventions/provenance, path-free/token-free) for cold/warm index build,
  TAGS provider load/query, definition/references/workspace-symbol latency on a
  deterministic large multi-root fixture, incremental edit/update, cache warm
  start, service RSS/CPU idle+active, startup unaffected; full regression gate:
  `make -C logic-go test`, `make -C host-wayland check`,
  `node m5/check.mjs --with-workflow` (or current full gate), plus
  launcher check if touched; no leftover processes/temp dirs.
- Omnisearch handoff: document stable symbol/workspace providers/query API and
  fixture contract for a future omnisearch queue (files/symbols/commands/
  sessions); make sure a `workspace-symbol`/query call is usable headlessly;
  do not build omnisearch UI in this card.
- Docs: README/PROTOCOL/SYMBOLS updates, user recipe showing gvmd work root
  with gvm-libs dependency root and cross-repo definition/references; note
  provider coverage/fallbacks/determinism and security boundary.

## Acceptance

- All full gates above PASS; bench artifacts/commands reported with provenance;
  docs complete; report branch/hash, files changed, commands/results, metrics,
  residual risks; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-070"`; commit with
  `Loop-item: 070`.
- Read 065 contract (noting 075 supersedes workspace confinement), option
  schema/precedence docs (044/045), profile roots docs, bench conventions
  (043/056), and current full gate scripts before coding.
