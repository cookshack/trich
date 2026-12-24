# 070 — Symbol navigation polish, workspace configuration, bench evidence, and full regression gate

Status: done 2026-12-25 — merged `b628c8d..42a7704` (8 rebased commits: symbol cache disable/cleanup counters/safe lifecycle diagnostics, symbol overlay truncation/pointer parity/in-flight messages/host test164, omnisearch handoff doc/fixture snapshot check/symbol docs/recipe, symbol bench harness/provenance checker/doc, clean symbol bench result/doc, cache prune/invalidation bench gate, isolated perf cache fixture, clean bench recapture; 22 files in `logic-go/{symbol_index*,lsp*,service.go,PROTOCOL.md,SYMBOLS.md,README.md,OMNISEARCH-HANDOFF.md,fixtures/symbols/gvmd-gvm-libs/*}`, `host-wayland/{host_render.c,host_special_views.c,README.md,tests/164-symbol-polish.sh}`, `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `agent-cli/README.md`; old duplicate 112B tail not merged; branch removed)
Priority: p2
Area: options/workspace UX / bench / docs / regression / omnisearch handoff
Verified against: main `ec9ea09` (2026-12-25; 070 merged through `42a7704` on top of 7d5dd6b; ec9ea09 112/070 tiers/selftests/coverage docs; 112B/112A/106/127/116/120/126/123/114/115/111/102/101/100/099/069 merged; active 064 WIP `14dde0e`; no active 070 worker)
Touches: `logic-go/` (cache/root/option polish if needed, checks,
PROTOCOL/README/SYMBOLS); `host-wayland/` (UX polish/tests/README);
`agent-cli/` (docs/demos if needed); `bin/` (roots/
options/config docs or schema only if needed, serialize with active launcher
cards); `bench/` (new reproducible symbol/query results + docs);
docs.
Conflicts: **Done/merged** `b628c8d..42a7704` on 2026-12-25 (rebased cleanly onto main `7d5dd6b`; 8 commits; branch `agent/trich-todo-070` removed and old duplicate 112B tail not merged). Now a preserve-only baseline for live cards: symbol/LSP `service.go` handler + `symbol_index*/lsp*`, `host_render.c` symbol-overlay draw helpers/functions (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` pointer parity, `tests/164-symbol-polish.sh`, `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, docs `PROTOCOL.md`/`SYMBOLS.md`/`OMNISEARCH-HANDOFF.md`/READMEs/fixtures. Active 064 WIP shares `host_special_views.c` (Options overlay edit/reset vs symbol pointer parity), `service.go` (top-option plumbing vs symbol handler), README/PROTOCOL/bench docs — named function/hunk splits or doc-only coordination per live cards. Preserve 075 profile roots as default search roots (not allow-lists), 065 provider order/capability bounds, 066-069 behavior, 127 per-pane modelines, 106 cwd model, token/secret redaction, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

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
