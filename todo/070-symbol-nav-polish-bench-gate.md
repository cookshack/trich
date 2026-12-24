# 070 — Symbol navigation polish, workspace configuration, bench evidence, and full regression gate

Status: queued: in-flight branch `agent/trich-todo-070` WIP `fbd98ec` (symbol cache disable, cleanup counters, safe lifecycle diagnostics; files `logic-go/{lsp_config.go,lsp_test.go,service.go,symbol-index-check.mjs,symbol_index.go,symbol_index_service.go,symbol_index_test.go}`; base `939c964`); avoid duplicate launch; lead rebase/integrate on main `0e582ec`
Priority: p2
Area: options/workspace UX / bench / docs / regression / omnisearch handoff
Verified against: main `0e582ec` (2026-12-25; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `fbd98ec`)
Touches: `logic-go/` (cache/root/option polish if needed, checks,
PROTOCOL/README/SYMBOLS); `host-wayland/` (UX polish/tests/README);
`agent-cli/` (docs/demos if needed); `bin/` (roots/
options/config docs or schema only if needed, serialize with active launcher
cards); `bench/` (new reproducible symbol/query results + docs);
docs.
Conflicts: **Hard deps:** none (066-069 merged `19eac3649`/`116d05b13`/`718de1a19`/`ccb8c9c89`). **Hard file conflicts:** active **070** WIP owns `logic-go/{symbol_index*.go,lsp_config.go,lsp_test.go,symbol-index-check.mjs}` and the `service.go` symbol/LSP handler; active **064** owns top/processes/options host/proc sections; broader 070 host UX/agent-cli/bin/bench slices need named file/section ownership vs 064 and live 103/104/105/107/108/109/110/113/117/119/122/124 or serialize. **Split required:** active 098 owns view/ring/restore handlers in `service.go` — 070 owns symbol-index/LSP service handler, naming function/hunk split or serialize; live 103/105 own VC handlers in `vc.go`/`service.go` (split or serialize); live 104/105/107/108/109/110/117/119/122/124 own their feature sections in shared host files/README/PPM/tests — named function/hunk ownership or serialize; 113 test runner production files disjoint (docs only); 124 owns option schema/theme/palette fixtures (070 options/workspace config splits schema/fixtures or serializes); 098 logic service production files disjoint except named `service.go` split and option fixture/docs coordination. **Doc-only coordination:** README/PROTOCOL/SYMBOLS/test.sh/test numbering/bench docs; lead integrates docs. **Parallel-safe with:** 113 (runner files disjoint; timing/bench docs only), 098 with named `service.go` symbol-vs-view/ring split (PROTOCOL/test docs only), 064 with named host/bench/options split or avoid shared files; host cards avoiding 070's symbol/UX option files. Preserve 075 profile roots as default search roots (not allow-lists), 065 provider order/capability bounds, 066-069 behavior, 127 per-pane modelines, 106 cwd model, token/secret redaction, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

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
