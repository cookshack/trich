# 070 — Symbol navigation polish, workspace configuration, bench evidence, and full regression gate

Status: queued: ready — 066-069 merged (`19eac3649`/`116d05b13`/`718de1a19`/`ccb8c9c89`); p2 owner/symbol polish/workspace config/bench/full gate; launch after active owner cards or disjoint split (overlaps host top/render and logic README/bench/docs)
Priority: p2
Area: options/workspace UX / bench / docs / regression / omnisearch handoff
Verified against: main `4b8eb60d3` (2026-12-23; 065/075/033/082/088 merged; 081 merged `0b73f9e89`; 086/091/093 bench baselines merged; 059/036 merged (historical baseline))
Touches: `logic-go/` (cache/root/option polish if needed, checks,
PROTOCOL/README/SYMBOLS); `host-wayland/` (UX polish/tests/README);
`agent-cli/` (docs/demos if needed); `bin/` (roots/
options/config docs or schema only if needed, serialize with active launcher
cards); `bench/` (new reproducible symbol/query results + docs);
docs.
Conflicts: **Hard deps:** none — 066-069 all merged (`19eac3649`/`116d05b13`/
`718de1a19`/`ccb8c9c89`; 069 LSP done). **Hard file conflicts:** broad polish
card; split before launch or wait for active cards in its target area:
- merged **099** (`14e3bfa26`) owns `host_commands.c`/`host_input.c` top sort-key/process
  sections; 070 host UX polish must named-split or serialize with 099.
- merged **101** (`f160d4391`) owns `host_render.c` Man heading draw/palette/README; 070
  host polish must split `host_render.c`/`host_internal.h` hunks or serialize.
- active **111** owns logic-go restore/service/socket/PROTOCOL/test.sh;
  070 logic-go option/root/cache polish splits named sections or serializes.
- queued **098/103/105/106/107/115/118** touch logic-go service/views/vc/core
  or host commands/input/render; split exact areas before parallel launch.
  **Doc-only coordination:** README/PROTOCOL/SYMBOLS/PROTOCOL/test.sh/bench
  docs and test numbering; lead integrates docs. Old active 059/036 refs are
  stale (merged); 081/082/086/091/093/043/056 merged (coordinate recapture/doc
  rules). 075 profile roots are default search roots, not security allow-lists;
  keep token/secret redaction; preserve 065 capability/provider order and
  066-069 behavior. **Parallel-safe with:** none guaranteed while broad; split
  into scoped host-UX / logic-options / bench tasks or launch after active
  owner cards; candidate disjoints once split: **114** (samples), **115**
  (host keymap if host polish excludes commands/input), etc. Do not edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
