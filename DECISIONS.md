# Decisions

Short architecture decision records and open questions. Interface-contract
changes need an entry here before implementation lands.

## Code Assist subagents filter persists across restart (M8-T90, 2027-01-01)

- Owner request: the per-Code-buffer Assist subagents filter (`≡` all lanes /
  `▽` running-only lanes) must be preserved across restart instead of living
  only in host window memory.
- State is additive service state on the root Code external view:
  `subagents_filter:"active"` for running-only; absent/empty means all lanes.
  It is mirrored in `domain.sessions[]` so host Assist reads it from the root
  session it already resolves, and it round-trips through the restore schema
  (`restoreExternal.subagents_filter`) with invalid/missing values defaulting
  to all lanes (bounded repair reason `external_subagents_filter_default`).
- `code-config` gains action `subagents-filter` accepting explicit
  `mode:"active"|"all"` with normal `session`/`view` selectors. It resolves a
  Code view/subagent session up to its root Code view (bounded parent-session
  walk, same adapter; stops at the current view if no parent view exists),
  updates only that root view's state, bumps seq, and publishes the snapshot;
  invalid mode/target is no-mutation. `code-config action:status` reports the
  root filter mode. The host no longer keeps a local filter map; the glyph
  cell and `code subagents filter` command send explicit mode requests via
  `code-config`, log service-backed `no_mutation=0` success, and a fresh host
  attaching to a live/restored service seeds state without writing.
- Scope: state belongs to an open Code buffer/root view; closing that view
  drops it as with other per-view restore fields; old restore files default to
  all lanes and other Code buffers are unaffected.
- Coverage: `TestCodeSubagentsFilterServiceActionAndRestore` (root resolution,
  isolation, invalid requests, save/restore roundtrip, invalid-value repair),
  updated `host-wayland/tests/243-code-subagents-filter.sh`, and new
  `host-wayland/tests/290-code-subagents-filter-restore.sh` (full service+host
  restart/fresh-host seed), plus host unit and focused suites.

## Node-free host proof + doctor cache hygiene + Go trich-serve helpers (M8-T84/T85, 2027-01-01)

- `bin/trich-nodefree-check.sh` uses a failing fake `node` first on PATH and
  asserts 30 production paths never invoke Node: launcher/version/help/doctor/
  status, service/host help + headless fail-fast, Go supervisor CLI/candidate/
  prune/stop-all/ensure with fake docker, profile/config/session/init/mounts/
  dev/serve/contexts/build help, and wrapper build-freshness/direct-exec paths.
- `trich doctor --json` is additive schema `trich-doctor/v0` with
  `node.required=false` (Node dev/test/oracle only) and bounded read-only
  `cacheHygiene` metadata for code-sessions catalog, shared symbol caches,
  `workspace-search-fts.sqlite`, and per-buffer opencode backups
  (`RUNTIME/opencode/buffers/*/backups/opencode-*.db`): paths/state/counts/
  bytes/truncated/entries; never reads contents, follows cache symlinks, writes,
  or deletes; missing/unreadable paths are harmless warnings/zeros.
- `trich-serve` `/startup` uses in-process Go `internal/benchstartup` (native
  cold startup marker/warmup/runs/stats/JSON; parity where deterministic) and
  `/scenario` uses in-process Go `internal/trichcontract check` (sexpr/validate/
  canonical check; byte-identical output to `contracts/trich-contract.mjs` on
  repo/generated fixtures); Node spawns removed (`nodeExecutable` gone) and
  `TestNodeFreeJobsLifecycle` proves fake-node never invoked. `.mjs` stay
  dev/oracle references; standalone `validate/fmt/replay` CLI not exposed in Go.

## Async catalog persistence + compact/lazy scan load (M8-T86, 2027-01-01)

- Catalog/scan mutations queue immutable dirty snapshots to a lazily-started
  per-context coalescing writer (25 ms debounce, 200 ms max delay, generation
  counters clear only unsuperseded dirty entries, 250 ms→5 s failure retry
  backoff, path-aware dirty tracking, explicit synchronous `flushSessionCatalog`
  on restore-save/flush/shutdown; `synchronous=FULL`/owned/no-symlink/0600 and
  single-tx durability retained). Normal mutation/enqueue ~0.16 ms with no
  loop fsync; burst close amortized one write.
- Catalog SQLite loads via direct typed `queryDirect` reads instead of map rows;
  store-scan fingerprints always load for pruning but `sessions` JSON decodes
  only for candidate stores whose live DB/WAL fingerprint matches. Fresh-context
  persisted hit ~8.87→~4.99 ms (allocs 32,282→4,065); cold scan ~34.96→~17.66 ms.
  Race/retry/path-change/rollback/nocgo tests PASS.

## FTS5 Code Sessions transcript search service op (M8-T87, 2027-01-01)

- `code-session action:"search"` adds an owned 0600 sidecar-free FTS5 index
  `code-session-search-fts.sqlite` (schema `trich-code-session-search-fts/v1`)
  under runtimeDir indexing local opencode store session messages/parts plus
  bounded catalog metadata; incremental refresh by store fingerprint/session
  signature; caps 256 stores, 1000 sessions, 128 MiB index, 32 KiB transcript/
  session, 256 msgs/512 parts, query 1 KiB/16 terms, limit 1..500, timeout
  5 s default/30 s max. Response bounded sanitized rows (session_id/title/
  preview/snippet/score/rank/metadata); no container start/workspace/restore
  writes or query/transcript leaks; missing/corrupt/unsafe/locked stores
  rebuild/fallback; CGO=0 unavailable fallback.
- `code-session-search-check.mjs` socket E2E PASS (closed/live, escaping/case/
  diacritics/Unicode, subagents/dir/limit, incremental update/delete, corrupt
  rebuild, unsafe symlink, read-only, no-leak); Go tests/race/bench
  (120×12 build ~71 ms, 300×20 warm query ~15.9 ms). Host Code Sessions `/`
  prompt remains its instant local substring filter; async host wiring is a
  follow-up. (Note the existing unknown-action error text in view_ops.go still
  lists old actions.)

## Shared symbol cache + background workspace FTS/regex (M8-T88/T89, 2027-01-01)

- Symbol cache DB is keyed by sorted canonical root-set + schema/version/
  provider (`<root-set-key>.db`) under `$XDG_CACHE_HOME/trich/symbols/`
  (fallback `~/.cache/trich/symbols/`, 0700 dir/0600 files), not context id/work
  alias; legacy per-context DB migrates by copy then safe remove; cross-alias
  entries re-derive active root aliases. Strict owned/no-symlink/nlink/
  SQLITE_OPEN_NOFOLLOW/inode revalidation, bounded 1 s busy retry, busy/locked
  vs corrupt/mismatch handling, size bound/rollback, dirty roots-change reset.
  Second-context benchmark ~39.2→~13.2 ms warm (~3×; 1.46 MB/8.4k allocs vs
  ~6 MB/30.8k); symbol-index-check PASS.
- Workspace FTS warm manager runs one debounced/bounded refresh per context
  (hello/watcher/search hints, min-gap/idle/failure exponential backoff,
  TryLock fallback, stopCh cleanup) so first literal search after warm is
  ~15.3 ms vs ~51.1 ms cold-build. Conservative regex mandatory-literal
  extraction (regexp/syntax guaranteed literal/intersection; case-folded
  literals require pure ASCII + `fts_ci_ok=0` always candidates) gives ~10.7 ms
  vs scanner ~47.2/39.6 ms for concat patterns, exact regex matcher remains
  authoritative; no safe literal falls back. Parity/fuzz/race/nocgo tests PASS.

## Code Assist dynamic list windows + per-list scrollbars (M8-T83, 2027-01-01)

- Owner request: Code Assist sub lists were capped at 6 rows even when the
  sidebar had spare height, and list overflow had no scroll indicator.
- Host-only two-pass content build for fill-to-space sections (`Subagents`,
  `Subsessions`, and the same mechanism for `Code Sessions`): a measurement
  pass records each list's full row count and fixed headings/lines; geometry
  then computes the true spare height after fixed content, footers, padding
  and end spacer, and allocates windows. The old 6-row floor is kept as a
  minimum so short panes preserve existing visible rows; spare rows above the
  floor are distributed round-robin across active lists up to each natural
  count. If even the floor overflows, overall Assist scrolling remains as
  before.
- The 32-row section cache no longer hides matching rows: counts are total,
  only the visible slice is buffered per render pass, and rows past index 32
  are reachable by scrolling. `HOST_ASSIST_MAX_LINES` remains the overall
  memory bound on visible content lines, not a list total cap.
- Each list that overflows its window draws an always-visible slim scrollbar
  in the sidebar right gutter, clipped to its section band, using the normal
  scrollbar palette (`status_bg` track, `text_dim` thumb, `text_primary` on
  hover/drag). Track click jumps, thumb drag scrolls, and wheel/script section
  scroll behavior is unchanged. Hit testing spans the text gutter without
  covering row text/clicks; the pointer path uses a new
  `HOST_SB_TARGET_ASSIST_SECTION` target with the section key in `pane`,
  logging `host_scrollbar ... target=assist-section pane=<key>` and the
  existing `host_assist_section_scroll`.
- The whole-Assist mini scrollbar remains available when overall content still
  overflows; it is now interactive via `HOST_SB_TARGET_ASSIST` and claims
  clicks inside the window resize edge before compositor resize starts.
  Scrollbar visibility/hold state and geometry are host-only and never enter
  service/restore state.
- Additive `host_assist_section` fields expose `scrollbar=1` and
  `sb_x`/`sb_y`/`thumb`/hit geometry for deterministic coverage. New
  `host-wayland/tests/289-code-assist-subs-fill.sh` covers 40 subagents + 8
  subsessions at 800x600 (grow to 9/8 and fit), 800x1200 (all 40 visible past
  the old 32-row cap), 800x400 (6-row floor preserved with both section bars),
  800x280 (whole-sidebar overflow bar click), drag/track pointer scrolling,
  PPM bar/track/thumb pixels, and no leaked row click or resize. Host-unit
  4489/0 and focused `116`/`120`/`140`/`176`/`189`/`207`/`225`/`229`/`243`/
  `245`/`257`/`260` PASS. No service/protocol/restore changes.

## Build single-invocation + Go-native trich-opencode (M8-T79, 2027-01-01)

- `logic-go/Makefile` builds all commands (now 12 including `trich-opencode`) in
  one `go build -o $(OUT_DIR) ./cmd/...` grouped target, retaining per-binary
  path targets (`&:`), ldflags/build key, `CGO_ENABLED=1`, and wrapper
  compatibility. Measured: warm ~14.9→1.6 s (~9×), incremental source change
  ~13.7→1.8 s (~7.6×), no-op ~180→43 ms (~4×), cold-ish ~23.9→14.2 s;
  identical binaries/build keys; `trich-build --check` fresh.
- `bin/trich-opencode` is now a POSIX freshness wrapper for Go
  `cmd/trich-opencode` (`opencode_cli_*.go`): all top-level/buffer commands and
  service fallback actions run in Go with exact output/schema/exit/redaction/
  safety parity; `.mjs` remains oracle only; `trich-merge-build` publishes the
  binary. Checks: `bin/trich-opencode-check.sh` all 33 sections PASS,
  `per-buffer-container-check.mjs` PASS, focused tests/cgo/nocgo builds PASS.
  Node is no longer required for the production Code supervisor on the host
  (dev/test scripts and `trich-serve` job helpers still use Node).

## Persisted Code-session scan cache (M8-T80, 2027-01-01)

- Catalog SQLite schema v2 (`trich-code-session-catalog/v2`) adds `store_scans`
  with bounded fingerprints + sanitized session rows; v1 catalogs migrate,
  unknown/corrupt/missing scan schema rebuilds safely, strict owned/no-symlink/
  0600 checks stay. `refreshSessionHistory` reuses persisted rows when DB+WAL
  fingerprint matches without opening `opencode.db`; changed/deleted/failed
  stores prune/rescan; writes commit transactionally via the existing catalog
  writer. Fresh-context 300-session benchmark ~47.8→9.4 ms (~5.1×); tests cover
  corrupt-in-place cache hit, change/appear/delete invalidation, migration,
  unsafe/symlink, secrets, rollback, nocgo.

## Restore transcript seeding from opencode.db (M8-T81, 2027-01-01)

- Restored/reopened Code views read a bounded transcript seed from local
  `opencode.db` (`session_message`/`session_part`, caps 64 messages/512 parts/
  1 MiB/25 ms) before HTTP/SSE history resolves, synthesized into existing
  view events with stable message/part IDs; authoritative history replay
  reconciles/prepends/removes seeded rows without duplicates. HTTP and
  closed-history reopen covered; missing/corrupt/symlink/malformed/directory
  mismatch/empty stores, non-HTTP fixture path, and `CGO_ENABLED=0` fall back;
  no token/transcript leaks. 96-part seed benchmark ~4.4–5.6 ms/op with first
  frame showing seeded rows before delayed HTTP history.

## FTS5 workspace fast path: subdir, shallow, case-insensitive (M8-T82, 2027-01-01)

- Workspace FTS5 trigram index schema v2 stores workspace-relative paths and
  ASCII-lowercased content with `fts_ci_ok`; shared workspace-root index
  refreshes only the searched scope. Fast path now eligible for subdir/path
  searches, `recurse=false`, and pure-ASCII case-insensitive literal queries;
  non-ASCII/invalid-UTF8 files are always candidates and non-ASCII CI queries
  fall back. WalkDir order/caps/counters/cancel/timeout/symlink and safety
  fallback preserved; schema v1 indexes rebuild. Benchmarks: warm subdir
  ~5.7 ms vs 22.1 ms, shallow ~4.3 vs 14.7 ms, CI ~14.9 vs 43.5 ms; parity/
  fuzz/race/nocgo tests PASS.

## SQLite session-store scan cache + typed reads + watch batching (M8-T74, 2027-01-01)

- `refreshSessionHistory` caches per-candidate `readOpenCodeStoreSessions`
  results in memory keyed on the DB + `-wal` fingerprint (path, exists, dev,
  inode, size, mtime; bounded 256 entries, pruned to current candidates,
  failed scans never cached). Cached data is only raw session metadata; every
  refresh still applies live/closed/active/catalog updates. 300-session store
  refresh benchmark: ~26.4 ms cold -> ~2.6 ms warm (~10x); tests cover cache
  reuse, DB/WAL creation/change/mtime/delete, stale pruning, and re-create.
- `readOpenCodeStoreSessions`, `readSessionMessageBulkText`, and
  `tableColumns` now read columns by index via `sqliteRowScanner`/`queryDirect`
  instead of materializing map rows/column-name lookups; 300-session scan
  18.3 -> 13.5 ms/op, allocations 16,686 -> 11,181. Schema detection,
  v1 fallback, chunking, malformed-message fallback, sanitization unchanged.
- `trichDevQueryWatch` batches its per-session part queries in 400-id chunks
  (`group by`, `row_number()` windows) with the original per-session path as a
  fallback for unmapped keys; 100 sessions 61.9 -> 8.1 ms/op with parity tests.

## SQLite catalog persistent writer + symbol cache write binds (M8-T75, 2027-01-01)

- `sessionCatalogSQLiteWriter` keeps one validated owned 0600 regular
  non-symlink catalog database open per context, prepares upsert/delete once,
  initializes schema/meta once, revalidates path/inode per save, and closes/resets
  on path change, failure, or context shutdown. Saves still commit each dirty
  batch in one durable transaction; allocations roughly halved. Tests cover
  repeated saves/handle reuse, path change, symlink/unsafe/inode replacement,
  mixed delete/upsert batches, oversized-entry rollback, shutdown close.
- Symbol cache writes pack the seven row text fields into one reusable buffer
  and call a single C bind/step/reset path; a C-side probe skips redundant
  schema/meta DDL when the cache DB is already current. Full 200-file write
  ~4.3-4.7 -> ~3.6-4.1 ms/op with per-field C allocations removed;
  `symbol-index-check.mjs` PASS.

## FTS5 trigram workspace-search fast path (M8-T76, 2027-01-01)

- `workspace-search` files scope adds a per-context owned 0600 sidecar-free
  SQLite FTS5 trigram index under the runtime dir (contentful; never in the
  workspace/logs/restore). Eligible literal, case-sensitive, recursive queries
  (>=3 bytes, workspace root) incrementally refresh the index (stat/fingerprint
  changes, deletes) and query FTS5 for candidate files, then run the existing
  exact line matcher for byte-identical matches/order/caps/counters; regex,
  case-insensitive, short/subdir/recurse=false, busy/unsafe/corrupt/unsupported,
  or no-runtimeDir searches fall back to the authoritative scanner.
- Bounded entries/bytes, strict owned/no-symlink/nlink/sidecar validation,
  corrupt owned-index rebuild, serialized via TryLock fallback, and a
  `CGO_ENABLED=0` scanner fallback stub. Parity/fuzz/incremental/concurrency/
  timeout/cancel/no-workspace-write tests added. Multi-file benchmark (200
  files ~240 KB): scanner ~37.7 ms, cold index ~45.9 ms, warm aged ~9.8 ms
  (~3.9x); our run ~50.9 / ~65.5 / ~6.7 ms. `087-workspace-search.sh` normal
  assertions PASS (pre-existing slow-search timeout unchanged).

## Scrollbar arrows and hit targets bigger again (M8-T73, 2027-01-01)

- Owner follow-up: arrow buttons were still hard to click after M8-T65.
- Host-only sizing: vertical gutter 16 -> 18 logical px, horizontal bar
  14 -> 18, arrow button height/width 14 -> 18 (vertical short panes clamp
  the button height down to fit a visible track, minimum 13 px, so tiny
  120x100 panes keep their scrollbar and still get 15 px buttons); arrow
  triangles 5 -> 6 px half-width, 5 -> 6 px tall double (1 px gap), 6 -> 8 px
  tall single; minimum thumb 20 -> 22 px. All values scale with host output
  scale.
- Geometry, hit-testing, text clipping, hover regions and track insets all
  derive from `HostScrollbarGeom`; drawing computes arrow offsets from the
  effective button height so clamped short-pane buttons keep evenly spaced
  arrows.
- Coverage: `host_unit_tests.c` enlarged geometry/scale/short-pane clamp and
  icon-ink bounding-box checks (4485/0); updated `202-test-buf.sh` min-thumb
  math; `202`/`158`/`094`/`188`/`241`/`223` PASS. Host-only; no service/
  protocol/restore changes.

## Code prompt histories split strictly by prompt widget (M8-T70, 2027-01-01)

- Owner requirement: there must be two Code prompt histories, one for the
  New Code Session initial prompt and one for all other subsequent prompts.
- Host-only: `code-new` (New Code Session, including mounts title input) uses
  the initial history (`hist=initial`, `code-initial-history` file); every
  `code-prompt` and `code-steer` — including the first prompt in a freshly
  created session — uses chat history (`hist=chat`, `code-history` file).
  Removed the pending-initial session marker so a fresh session's main prompt
  never selects initial history.
- Placeholder, recall and submit add all select by prompt kind; both histories
  remain global, bounded 32, newest-first, separate persistent files;
  metadata logs unchanged; no restore/service/protocol state changes.
- Coverage: updated `111-code-prompt-history.sh` §10/11 isolation/persistence
  (new session's first code-prompt uses chat and never sees initial) +
  `129`/`061`/`156`/`215`/`221`/`243-code-new-buffer`/`261-code-prompt-switch`/
  `275-prompt-stays`/`286`, host-unit 4480/0 PASS.

## Code buffer `+` key matches Enter (M8-T71, 2027-01-01)

- Owner request: in Code buffers `+` must do the same as Enter.
- Focused Code views already open a fresh Code prompt on Enter/Return/C-m and
  on the modeline `+` control (`host_code_enter_prompt_action`). `host_code_key`
  now routes `+`/`plus`/`KP_Add` through the same call, covering both the raw
  text path (Shift+= / keypad plus) and script/command key steps.
- Prompt, `code-new` draft and question custom input keep self-inserting `+`;
  in a Code view `+` no longer arms key repeat so a held key cannot spill
  extra `+` into the newly opened prompt.
- Coverage: `host-wayland/tests/156-code-enter-prompt.sh` extended with raw
  keypad plus, script `key +`, cancel, repeat suppression, literal `+` in the
  active prompt, PPM change and no unexpected requests. Host-only.

## Scrollbar gutter and arrow icons slightly larger (M8-T65, 2027-01-01)

- Owner request: make the scrollbar slightly bigger, especially the arrow
  icons.
- Host-only sizing update (no service/protocol/state/restore changes):
  vertical gutter 14 -> 16 logical px, horizontal bar 12 -> 14 logical px,
  vertical arrow button height kept independently at 14 logical px
  (`SCROLLBAR_BTN_LOGICAL`) so very short panes keep the old minimum-height
  threshold; arrow triangles grew from 4 px half-width / 4-5 px tall to
  5 px half-width / 5 px (double) or 6 px (single) tall; minimum thumb
  length 18 -> 20 logical px. All values scale with host output scale.
- Hit-testing, text clipping, track bounds, and hover regions already derive
  from `HostScrollbarGeom`; the vertical geometry now uses the button height
  constant for its minimum-height check and track insets so a 16-wide gutter
  still has 14-tall buttons.
- Coverage: `host_unit_tests.c` geometry/scale/minimum-height and scrollbar
  icon-ink bounding-box checks (double/single arrows 11 px wide, 5/6 px tall
  at scale 1); updated `202-test-buf.sh` min-thumb math; `202`, `158`,
  `094`, `188`, `241`, `223` PASS. Host-only.

## Subagent background lane mark stays running (2027-01-01)

- Owner noticed the Assist sidebar showed the done tick on still-running
  background subagents. An async `subagent` tool success only means its launch
  returned the child session id (metadata `status:"running"` / input
  `background:true`); marking the child lane `done` there left `status=done`
  with `prompt_active=1` and prematurely ticked the Task line.
- `finishChildLane` now treats metadata `status` `running`/`pending` like the
  `background` input flag and keeps the child lane running until its own
  idle/success event; `syncChildLaneStatus` then keeps the parent Task line on
  the running ◌ mark.
- The Assist sidebar lane mark/filter now prefer `running`/`prompt_active`
  (and busy/running status) over raw `status`, matching Code Sessions display
  state and attention icons, so an existing stale status=done + prompt_active=1
  view still renders ◌ and counts as an active lane under the subagents filter.
- Coverage: `TestSubagentBackgroundLaunchKeepsRunningLaneMark` plus the
  background-launch case added to `host-wayland/tests/243-code-subagents-filter.sh`
  (active filter retains the launched child).

## Node-free host CLIs, supervisor stale cleanup, and test-stage conversions (2027-01-01)

- Remaining host CLI ports to Go (`.mjs` kept as parity references/oracles):
  `trich-contexts` (`cmd/trich-contexts` + `internal/contextscli`),
  `trich-build` (`cmd/trich-build` + `internal/buildcli`), and `trich-serve`
  (`cmd/trich-serve` + `internal/trichserve`) now run as Go binaries behind
  POSIX build-freshness wrappers with no Node server runtime. `logic-go`
  Makefile builds all of them; `bin/trich-merge-build` mirrors them into the
  canonical `.build` and publishes them in new generations (and no longer
  gates the post-merge freshness check on Node).
- Native supervisor `ensure`/`resume` now handles owned stale/stopped
  container cleanup-and-replace and stale metadata cleanup in Go
  (`native_supervisor_stale.go`), keeping Node fallback only for foreign or
  uncertain labels, live mismatches/unhealthy reuse, unsafe/malformed paths,
  and runtime/error cases where Node must reproduce exact errors.
- Test stages 52 (`pane-resize-check.mjs`) and 54 (`duplicate-view-check.mjs`)
  are now in-process Go assertion groups (`TestPaneResizeAcceptance`,
  `TestDuplicateViewMatrix`) wired through `run_go_group` in `test.sh`;
  boundary/contract coverage remains in stages 4/19 and protocol/socket stages.
- Coverage: `go test ./internal/contextscli ./internal/buildcli
  ./internal/trichserve ./...` targeted, `bin/trich-contexts-check.sh` ALL
  PASS, `bin/trich-build-check.sh` PASS, `./test.sh --only 52,54` PASS,
  `go test . -run 'Native|Supervisor'` + `per-buffer-container-check.mjs` PASS.

## Go SQLite hot-path pass: batched previews + zero-copy symbol cache (2027-01-01)

- `readOpenCodeStoreSessions` batches first/last message preview queries over
  bounded session-id chunks with a per-session scalar fallback on malformed
  rows, removing the N+1 query pattern. Benchmarks: 50 sessions × 20 msgs
  15.51 ms → 2.27 ms/op; 300 sessions 229.11 ms → 16.87 ms/op;
  `refreshSessionHistory` 300 sessions 251.91 ms → 31.43 ms/op.
- Symbol cache load copies the packed `trich_sym_read_files` buffer once into
  an immutable Go string, slices fields/payloads as substrings, and decodes
  varints directly with a no-copy string reader. Load 200 files allocations
  16,441 → 2,440; 1000 files 82,049 → 12,049 (~7× fewer allocs, ~18% less
  bytes/op; wall time flat).
- Coverage: `sqlite_store_bench_test.go`, `symbol_cache_bench_test.go`,
  targeted tests `TestReadOpenCode*`/`TestRefreshSession*`/`TestSymbolCache*`/
  `TestSymbolIndex*`, plus `code-session-check.mjs`,
  `per-buffer-container-check.mjs`, `snapshot-hotpath-check.mjs`,
  `service-responsive-check.mjs`, `symbol-index-check.mjs` PASS.

## Top-bar Attention always visible; click advances or opens Code Overview (2026-12-31)

- Owner request: clicking the attention icon should go to the next item like
  `A-g n`; when no items are pending it should open Code Overview; the icon
  should always be present, plain normally and red when there is a next item.
  Clarified: "seen" is the existing pending-attention condition (whatever
  currently makes the red dot disappear — `domain.attention` empty), and
  `A-g n` keeps its current cycling behaviour.
- Host-only: `host_attention_control_geom` no longer gates on pending
  attention; the dot is always drawn in the leftmost slot (geometry unchanged:
  x=520.80 with clock shown, x=572 with clock hidden at 800x400), plain
  `text_primary` when `n_attention == 0`, `SYN_ERROR` red while `> 0`. Click
  runs `attention next` (same command/request path as `A-g n`) while pending,
  else `code overview`; logs `info attention_control action=next|open ...`.
  Hover/tooltip follows the action (`attention next` / `code overview`);
  pointer/hover/cursor hit-testing and chrome-click consumption now always
  apply to the slot. `attention next` with no pending attention opens/reuses
  Code Overview via `host_attention_open` instead of sending a request that
  yells `No pending attention`; `attention prev` unchanged.
- No service/protocol/state/restore changes and no new seen tracking.
- Coverage: new `284-topbar-attention.sh` (red pending vs plain PPM ink,
  pending click/`A-g n` send attention next, cleared icon click and `A-g n`
  open Code Overview with no attention request/yell, geometry),
  `host_unit_tests.c` clock-left probe adjusted for the always-present slot;
  updated `062`/`279` click expectations and `223` hover-off probe;
  `284`/`283`/`279`/`062`/`050`/`236`/`194`/`223` + host-unit 4431/0 PASS; full
  fast suite run except unrelated baseline failures `010`/`087`/`127`/`197`.

## Native top-bar Split icon (2026-12-31)

- Owner request: missing Bred's split pane icon. Bred's top-bar mini-panel has
  `img/split.svg` (rounded square outline with a horizontal mid divider,
  tooltip `Split`) running the `easy split` command: fewer than two panes ->
  split horizontally; already split -> maximize the active pane (close the
  others).
- Added host-only `easy split` command (`host_easy_split` log, branch
  `split|max`, unbound by default so A-x can run it) and a top-bar Split
  control drawn with the Bred glyph via `host_draw_split_icon`. Clicking it
  runs `easy split` and logs `split_control action=easy-split branch=...`;
  hover shows palette `background` fill, pointer cursor and `split` command
  tooltip; `click-control split` drives it from scripts; clicks are consumed
  and never fall through to topbar execute or middle-click paste. No
  service/protocol/restore changes.
- Placement: new top-bar chrome goes right of Attention. Split sits immediately
  right of Options and left of Calendar so the existing order/adjacency is
  preserved: Attention (leftmost) -> Clock -> Options -> Split -> Calendar ->
  Assist -> Restart -> window controls. At 800x400 default: Attention x=520.80
  (clock shown) or x=572.00 (clock hidden), Clock x=545.80, Options x=597,
  Split x=622, Calendar x=647, Assist x=672, Restart x=697.
- Coverage: new `host-wayland/tests/283-topbar-split.sh` (glyph horizontal
  divider ink, hover background/tooltip/cursor, pointer + `click-control`,
  single pane -> split, already split -> max, zoomed geometry, no
  execute/paste fallthrough, safe logs), `host_unit_tests.c` split geometry/
  hit/zoom/ink/hover checks; updated geometry/order assertions in `062`/`277`/
  `279`/`223`/`116` and command-overlay count in `073`; `283`/`277`/`279`/
  `062`/`223`/`116`/`073`/`074`/`081`/`095`/`099`/`102`/`188`/`218`/`259`/
  `270` PASS.

## Options lists every schema-known option (2026-12-31)

- Owner request: see every available option in the Options overlay. Static
  schema defaults already arrive in the generated profile-config `options` map;
  dynamic/default-less schema keys are now materialized host-side from
  `option_meta` when absent: `code.mounts.extra` (`[]`), `symbols.lsp` (`{}`),
  `symbols.lsp.enabled` (`false`), and `top.sort.direction` (derived numeric
  `desc` / text `asc` from effective `top.sort.field`). Host-derived
  `core.fontSize`/`core.theme.mode`/`core.theme.palette` rows keep their own
  injection and are not duplicated. Rows remain expand-only for arrays/structs
  and use the existing settable/pending/bridge paths for scalar/enum edits.
- `HOST_OPTIONS_MAX` raised from 64 to 128 to match profile config's
  `OptionMetaMaxKeys` so all 32 schema options plus host built-ins and custom
  profile options fit without truncation. No `logic-go`, profile-config schema,
  protocol, state, or restore changes; handcrafted config files without
  `option_meta` still show only their `options` plus host built-ins.
- Coverage: new `host-wayland/tests/281-options-all-known.sh` (all
  `OPTIONS_SCHEMA` rows/types, meta-only default-source rows, expandable
  `code.mounts.extra`/`symbols.lsp`, settable array row, no secret leak,
  `truncated=0`); `085`, `123`, `155`, `163`, `180`, `249`, `250` PASS.

## Top-bar attention indicator must always be leftmost (2026-12-31)

- Owner direction: the Code Overview attention indicator must always be the
  leftmost top-bar element; this keeps regressing whenever new top-bar chrome
  (Options gear, clock) is added. Recorded as a standing rule in `AGENTS.md`.
- Invariant: when pending attention is visible with the clock shown, the
  top-bar order is Attention → Clock → Options → Split → Calendar → Assist →
  window controls. `host_attention_control_geom` anchors Attention immediately
  left of the clock slot (x=520.80 at 800x400 default, clock at
  x=545.80..594.00, Options x=597, Split x=622); when the clock is hidden
  (deterministic captures/narrow windows) Attention falls back to immediately
  left of Options (x=572). New top-bar additions go right of Attention, never
  left of it.
- Coverage: `279-topbar-clock.sh` service attention run asserts
  `attention_control x=520.80` and clock `x=545.80` (Attention leftmost, clock
  geometry does not shift when Attention appears); `283-topbar-split.sh` clock
  hidden/default order; `host_unit_tests.c` clock geometry/sync checks;
  `062`/`223`/`277`/`102` deterministic geometry PASS.

## Top-bar local-time clock (2026-12-31)

- Owner request: add the time in the top bar.
- Added a host-only local-time `HH:MM` (24-hour) clock drawn in row 0 right-aligned
  with the titlebar control gap immediately left of Options (or Calendar when
  Options is hidden); Attention sits immediately left of the clock when visible
  so Attention stays leftmost. Fixed 5-cell slot (`WINDOW_CTRL_*` top/height,
  font-zoom scaled), palette `text_primary` on `status_bg`. It has no hit rect,
  hover, cursor or tooltip: clicks fall through to the existing `topbar_click`
  A-x execute path, and its text is excluded from the visual selection
  document. Status text is clipped clear of the clock when shown.
- The clock updates live from the interactive event loop: the loop wakes at the
  next whole-minute boundary, compares the resolved wall-clock text, and sets
  `redraw_needed` on a change; the row-0 scene/partial-redraw hash includes the
  clock text/source/geometry so minute changes repaint the top row without a
  full redraw.
- Determinism: the wall-clock string is hidden in scripted/scenario/PPM/frame/
  trace/exit-after deterministic captures (which would otherwise flake across
  minute boundaries); `TRICH_TOPBAR_TIME=HH:MM` (strict 00:00–23:59, following
  `TRICH_CALENDAR_DATE`) forces and fixes it for tests, invalid values fall
  back to local time without being logged raw. Additive transition log:
  `info host_topbar_clock shown=1 text="HH:MM" source=env|local env=valid|none|invalid x= y= w= h=`
  (geometry changes such as zoom also log; hidden transitions log `shown=0`).
  Host-only, no `logic-go`, protocol, state, restore, or contract changes.
- Coverage: new `host-wayland/tests/279-topbar-clock.sh` (fixed-time dark/light
  PPM ink, env time change pixels, zoomed geometry/ink growth, click-through to
  execute, narrow hidden, invalid env metadata non-leak), `host_unit_tests.c`
  parse/format/remaining_ms/resolve/enable/geometry/sync/draw checks;
  `223`/`277`/`273`/`095`/`092`/`105`/`188`/`116`/`241` PASS.

## Options gear shared with Options modeline; overview indicator leftmost (2026-12-31)

- Owner follow-up to the top-bar Options gear: the Options buffer modeline
  must use the same gear icon as the top bar, and the Code Overview/attention
  indicator must always remain the leftmost top-bar indicator.
- `HostModeIconKind` gains `HOST_MODE_ICON_OPTIONS`; the Options builtin mode
  metadata (`host_mode_set`) now reports `icon=options icon_kind=options` with
  no badge glyph, and `host_draw_mode_icon` delegates to the shared
  `host_draw_options_icon`, so the modeline, top bar, Describe and Buffers rows
  all render the identical procedural cog (no icon-font dependency).
- Toolbar order is now (left to right): Attention/overview indicator, Options
  gear, Calendar, Assist, window controls. `host_options_control_geom` places
  the gear immediately left of Calendar, and `host_attention_control_geom`
  places Attention immediately left of the gear, so the overview indicator
  stays leftmost whether or not the gear is visible. At 800x400 default this
  moves Attention from x=622 to x=597 (Options gear stays at x=622); zoomed
  geometry scales accordingly.
- Host-only (`host_platform.c`, `host_render.c`, `host_internal.h`, tests/docs);
  no `logic-go`, protocol, state, or restore changes.
- Coverage: updated `102-clean-ui.sh` (`icon=options icon_kind=options`),
  `062-m6-session-attention.sh` (Attention x=597 leftmost), `277-topbar-options.sh`
  still PASS, `host_unit_tests.c` Options modeline metadata + procedural icon
  pixel-equality with the top-bar gear (4310/0); `223`/`095`/`188`/`273`/`259`
  PASS.
## Code transcript meta rows keep per-message agent/model (2026-12-31)

- Owner feedback: pressing Code `b`/`p` changed every `planner`/`build` label
  under earlier messages even though those are historical records. Same
  pattern applied to model labels on assistant `text-meta` rows.
- User prompt agent is captured at submit/enqueue time (optimistic submit,
  `session.inbox.enqueued` agent or current session agent, held across delayed
  delivery) and stored on the user part/queued prompt plus restored queued
  prompt; assistant model/variant are stamped once on text parts from the
  session model selected before that message, never overwritten by later
  switches. History replay forwards the message agent on inbox enqueue and
  already emits agent/model selection events in message order.
- Rendering rows carry additive `agent` (user-meta) and `model`/`variant`
  (text-meta) fields. The host parses them into `ServiceRow` and uses them in
  `host_code_meta_layout()` (draw + hover hit regions) with the old
  entry-agent/model fallback for legacy rows, restores, and direct unit
  fixtures; the modeline controls and status model label still show the live
  session agent/model.
- Coverage: `TestCodeHistoryMetaStaysPerMessage` (replay, later switches,
  queued steer switch before delivery), `host_unit_tests.c` per-row override
  and legacy fallback checks, full `go test .`, host-unit 4315/0.
## Top-bar Options gear icon (2026-12-31)

- Owner request: put a little gear icon in the top bar that opens options.
- Added an always-visible procedural cog control in `host-wayland`'s titlebar
  toolbar group immediately left of Attention (placement later superseded: see
  the entry above — Attention stays leftmost and the gear now sits immediately
  left of Calendar), so existing Calendar/Assist geometry is unchanged. Same 22x18
  logical slot/gap/margin/top as the other titlebar controls, scaled by
  `host_font_zoom_scale`; procedural teeth+hub glyph (no icon-font dependency)
  drawn with palette `text_primary` on `status_bg`, hover `background` fill,
  pointer cursor, and hover command overlay `options`.
- Clicking runs the existing `options` command (`options_control action=open
  source=... ok=... x=... y=... w=... h=...` log) and opens the native Options
  overlay at its current target scope without forcing global/profile; it is
  never treated as topbar click-to-execute or middle-click paste. Script hook
  `click-control options` centres and clicks it. Host-only, no `logic-go`,
  protocol, state, or restore changes.
- Coverage: new `host-wayland/tests/277-topbar-options.sh` PASS (default/zoom
  PPM ink/hover, cursor/tooltip hover, pointer click + `click-control`,
  overlay open/close, no execute/paste fallthrough); `host_unit_tests.c`
  geometry/zoom/ink/hover checks; `223`/`062`/`095`/`188`/`273`/`259`/`116`/
  `241` PASS.

## Wheel notches scroll three lines (2026-12-31)

- Owner feedback: mouse wheel scrolling is responsive but moves too little per
  notch compared with Bred. Live host logs showed every physical wheel notch
  (`axis_discrete`/`axis_value120` or legacy `axis` with wheel source) mapped
  to `dy=±1`; service+render cost (~10–15 ms) was already responsive.
- Host `host_input.c` now applies `AXIS_WHEEL_LINES_PER_NOTCH` (3, the
  Electron/Chromium default) to wheel/wheel_tilt scroll deltas only. The scale
  is applied after step extraction and after the Ctrl+wheel zoom branch, so
  discrete, high-resolution value120 and legacy axis wheel events all move 3
  visual lines (or columns for Shift+wheel/horizontal wheel); touchpad/finger
  accumulation, kinetic fling and Ctrl+wheel zoom remain 1:1. No service,
  protocol, render or restore changes.
- Coverage: updated `070-m7-touch.sh` (wheel dy=3, touchpad expectations
  unchanged), `082-m8-touch-scroll.sh` (all wheel paths dy=3 and final
  first_line=21), `140-assist-vc.sh`, `158-top-followup.sh`,
  `241-pointer-pane-scroll.sh` (wheel Shift+vertical moves 3 columns), plus
  `062`/`178` synthetic axis scripts retargeted/updated; `host_unit_tests.c`
  axis scale checks; targeted/fast host scripts PASS (pre-existing
  `087-workspace-search.sh` slow-search timeout unrelated).

## Code Overview N new session uses selected row directory (2026-12-31)

- Owner request: `N` (New Code session) in Code Overview should open/create the
  new Code session in the same directory as the currently selected row.
- Host `host_attention_selected_dir` resolves the selected Code Overview row's
  work directory: a live session row uses `session.work`; an attention row uses
  the owning Code view/session directory (matching live session by view/session
  id, falling back to the service view entry `current_dir`). Only an existing
  absolute directory is used; empty overview/no selection or an unusable path
  keeps the prior inherited-directory fallback. Lowercase `n` remains row-down.
- The Code Overview `N` handler passes the selected dir to the existing
  `host_open_code_new_prompt_in(h, "key", "", dir)` (same explicit-dir code-new
  path used by `code question`), which sends `work:"<dir>"` on `code-mounts` and
  additive `dir` on `builtin open surface=code-new`; `attention_code_new` logs
  additive `dir="<escaped>"`. Service `code-new` explicit-dir validation and
  draft `current_dir` persistence/modeline/restore are reused unchanged, so
  mount defaults, created sessions, snapshot, modeline, and restore all use the
  selected row directory for container and static-fallback paths.
- Coverage: new `host-wayland/tests/275-code-overview-new-dir.sh` PASS (session
  row dirs A/B, attention row dir while Code Overview own dir C differs,
  code-mounts/`builtin` dir fields, created session current dirs, token
  non-leak); `TestCodeNewOpenDirOverridesInheritedCurrentDir` PASS; related
  `201`/`129`/`061`/`243-code-new-buffer`/`256`/`264`/`267`/`271`/`272`/
  `274-code-question` + `host-unit-tests` 4284/0 PASS; details in `STATUS.md`.

## Inline y/n confirmation prompt 1.2x + two-row band (2026-12-31)

Owner asked for a y/n prompt font larger than base, about halfway between the
1x base and the previous 1.4x prompt, then found too much blank space above and
below the row. `HOST_CONFIRM_MSG_SCALE` and `HOST_CONFIRM_BTN_SCALE`
(`host-wayland/host_internal.h`) are now 1.2x base (superseding the 0.84x
trial), so the message and yes/no/cancel labels remain larger than body text
and matched to each other; dialog logging prints `message_scale=1.2`.
`HOST_CONFIRM_INLINE_ROWS` is now 2 rows (down from 4), so the inline band hugs
the message and buttons with compact vertical padding and shifts buffer content
down by two rows; list-confirm kinds keep their list-row allowance. Placement,
shift semantics, and key/pointer behavior are unchanged.
- Coverage: updated `host-wayland/tests/097-yn-prompt.sh` scale/compact band/
  vertical bounds/padding/area assertions, plus
  `272`/`080`/`102`/`119`/`139`/`167`/`174`/`194`/`234` and
  `host-unit-tests` 4284/0 PASS.

## Code Planner reminders via agent instructions (2026-12-31)

- The custom `planner` plugin in `docker/opencode/plugin/planner.ts` was a stale
  copy of the pre-refactor built-in plan reminder state machine: it emitted
  synthetic user-role reminders from both an SSE event listener and a per-request
  context hook, which could race into duplicate messages and steered fake user
  turns into running sessions.
- Switch to the built-in `agent.instructions = { selected, unselected }` facility
  used by current upstream plan: selected text is active while planner is
  selected, unselected text is sent once on switching away, and core instruction
  state renders the transition as a system update and handles compaction/reverts
  without event races. Reminder wrappers are plain text, not `<system-reminder>`.
- Permissions are unchanged: planner still has `edit` denied on `*` with no
  plan-directory carve-out, `question` allowed, general subagent denied, and
  `execute.before` refusal for `edit`/`write`/`patch`.

## Top-bar attention icon is a plain yell-coloured dot (2026-12-31)

## Bred `code question` command (2026-12-31)

Bred's `code question` command creates `~/tmp/question` (recursive mkdir, as
Bred's `dir.make`) and opens or focuses the Code buffer for that directory. In
Trich it is registered as an unbound global/service command (all surfaces, no
default key) that resolves `$HOME/tmp/question` safely, creates it recursively,
focuses an existing Code session or `code-new` draft matched by canonical cwd,
or opens a `code-new` draft bound to that directory. `builtin open code-new`
accepts an additive optional `dir` (validated existing directory, canonical
cwd) which sets the draft view's `current_dir`; the existing per-view
`current_dir` restore and modeline/dir behavior persist it. Mount checklist
fetch sends that explicit work directory, and `code-session` create keeps
resolving `work:"."` against the active bound draft, so static and container
paths both create in the question directory without changing the default
`work:"."` requests for ordinary Code drafts. HOME/mkdir failure yields
`code question: ...` Yell and no mutation.
- Coverage: `host-wayland/tests/274-code-question.sh` (static + container,
  draft/session reuse, failure), `TestCodeNewExplicitDirBindingAndValidation`,
  `go test .`, `061`/`073`/`081`/`103`/`129`/`201`/`215`/`218`/`243` PASS.

## Code Overview icon is a code-eyed robot variation (2026-12-31)

Owner asked to emphasize code and make the Code Overview icon a variation of
the other Code buffer icons. The `code-overview` mode icon is now a procedural
robot variation matching the Code/New Code robot family (antenna, head outline)
whose eyes are `< >` code brackets; it is always drawn as bounded vector
geometry (not the icon font) so the code emphasis is deterministic and
distinct from the plain Code robot. `HOST_MODE_ICON_CODE_OVERVIEW` logs
`icon=code-overview icon_kind=code-overview`; modeline, Describe buffer, and
Buffers row share it through the same mode metadata. The top-bar
pending-attention dot is unchanged; host-window only, no service/protocol/
restore/canonical changes.
- Coverage: `host-wayland/tests/267-code-overview-modeline-dir.sh` (modeline/
  Describe/Buffers metadata), related `062`/`095`/`102`/`261`/`264`/`271`, and
  `host-unit-tests` 4276/0 PASS.

## Inline y/n confirmation prompt font at 0.84x base (2026-12-31)

Owner asked to shrink the inline y/n confirmation prompt font to about 60% of
its previous 1.4x size. `HOST_CONFIRM_MSG_SCALE` and `HOST_CONFIRM_BTN_SCALE`
(`host-wayland/host_internal.h`) are now 0.84x the buffer font, so the message
and yes/no/cancel labels stay matched while the inline band, rows, placement,
shift, and key/pointer semantics are unchanged. Dialog logging prints
`message_scale` at two decimals (`0.84`).
- Coverage: updated `host-wayland/tests/097-yn-prompt.sh` scale/metrics/ink
  assertions (contrast-tolerant ink counts for the smaller button glyphs),
  plus `272`/`080`/`102`/`119`/`139`/`167`/`174`/`194`/`234` and
  `host-unit-tests` 4284/0 PASS.

## Code Overview icon matches its name (2026-12-31)

Owner asked to change the Code Overview icon to match its name better. The
Code Overview builtin's mode icon (`HOST_SPECIAL_VIEW_ATTENTION` in
`host_mode_info_for_entry_ctx`) was still the generic `text` document glyph
with a legacy `A` ("Attention") badge fallback, shared by the pane modeline,
Describe buffer view, and Buffers row mode icon. It now uses a dedicated
`code-overview` glyph mapped to Bootstrap `code-square` (`0xf2c7`) with a
procedural `CO` badge fallback, so the modeline/Describe/Buffers icon reads as
a code panel matching the title. `host_modeline`/`describe_buffer_open`/
`buffers_item` icon metadata reports `code-overview`; the separate red/yell
top-bar pending-attention dot is unchanged. Host-window only; no service,
protocol, restore, or canonical changes.
- Coverage: `host-wayland/tests/267-code-overview-modeline-dir.sh` (modeline/
  Describe/Buffers icon metadata), related `062`/`095`/`102`/`261`/`264`/`271`,
  and `host-unit-tests` 4276/0 PASS.

## Top COMMAND column shortens HOME paths to ~ (2026-12-31)

Owner asked to clean up paths in top's `COMMAND` column so leading
`/home/<user>/...` paths display as `~/...`. This is a host display-only
transform applied when rendering the full cmdline/command cell (and its natural
column width/tree-indented rendering): HOME-prefixed path arguments at command
or argument/path boundaries become `~`, including `--flag=~/...` and
`PATH=~/...:/usr/bin`, while prefix lookalikes (`/home/alice2`) and
non-leading occurrences such as `/tmp/home/alice/x` stay unchanged. The service
cmdline payload, redaction, filtering, sorting, visual hash, and `comm` mode
remain untouched.
- Coverage: host unit `test_processes_home_command` in `host_unit_tests.c`
  (leading, embedded args, path lists, prefix boundary, non-leading path, exact
  home); top `131`/`158`/`225` PASS.

## Hover tooltip flips right of the frame near the bottom-left (2026-12-31)

Owner asked to move the bottom-left hover tooltip to the right side when the
mouse is near, so the bottom-left modeline/status/under-bar area stays readable
and clickable, then clarified it should land at the right of the frame/pane
rather than the right of the whole window. `host_hover_tooltip_layout()` takes
an explicit `right_edge` coordinate (0 keeps the normal Bred bottom-left box,
flush left and bottom anchored with the same fill/1px text border/8px logical
padding); a positive `right_edge` anchors the same box with `x1 = right_edge`
(clamped to window width) and `x0 = max(0, right_edge - box_w)`, clipping text
if the frame is narrower than the tooltip while keeping its right edge flush
to the frame. `host_hover_tooltip_geom()` computes the bottom-left candidate
first and flips to right anchoring when the pointer (scaled to physical px)
lies inside that candidate rect expanded by 16 logical px in x/y; the
predicate uses only the left candidate so there is no oscillation, and moving
away along the same target flips back. The right edge comes from
`host_hover_tooltip_frame_right()`: the service pane whose cell-grid rect
(identical to rendering: `margin + p->x/p->x+p->cols` cell geometry, clipped
to content/status) contains the pointer, capped at window width; top-bar/status
controls outside any pane fall back to the window edge. The hover redraw
snapshot compares the tooltip rect (`x0/y0/x1/y1`) in addition to kind/text so
a side flip with the same tooltip redraws; `host_log_hover_tooltip()` also
compares `x0/x1` and emits a fresh `info host_tooltip ...` geometry line on a
flip (no log schema/field changes). Window UI only; no service/protocol/
contract changes.
- Coverage: host unit tests (`host_hover_tooltip_layout` right-edge, frame
  right 395 in an 800 window, scale2, narrow window/frame clamps),
  `tests/203-code-tooltip-meta.sh` 203d (width 400 height 240 Code under-bar
  status model: the 41-col pane ends at x=395 so the right-anchored tooltip
  ends at 395, not window x=400; pixel diffs confined to the right box and
  bottom-left pixels unchanged, moving along the same `set code model` label
  returns to left, re-near flips right with a logged geometry line,
  pointer-leave restores baseline, partial/full redraw parity),
  `tests/203-code-tooltip-meta.sh` existing checks and
  `tests/259-hover-command.sh` still PASS.

## Pane switching remembers each view's place (2026-12-31)

Owner reported losing their place after interrupting a buffer (for example `N`
opening a New Code Session draft in a Code buffer) and burying it: the original
buffer returned, but its viewport was much further up. Pane scrolling was
per-pane only, and switching views deliberately zeroed `ScrollX`/`ScrollY` and
follow state to stop offsets leaking across buffers, so returning could not
restore where the reader was. Panes now stash a place per view id (scroll x/y
plus Code/shell tail-follow init/bottom state) when switching away and restore
that view's own place on return; a view never shown in that pane still starts
at 0 and inherits nothing. This keeps split occurrences independent, restores
an editable file viewport without moving the point, and preserves a live Code
transcript as either tail-follow (catching up to the newest end after hidden
output) or scrolled-up (same line, not repinned). Same-view activation no
longer silently repins a scrolled-up transcript; a new split occurrence still
starts at the Code tail.
- Coverage: `TestBuryRestoresEditableViewportPlace`,
  `TestCodeTranscriptPlaceSurvivesInterruptingBuffer` (uses `code-new`),
  `TestActivateViewRestoresOwnPlaceWithoutLeaking`, full `go test .` PASS.

## General performance pass: piece table, editable view deltas, Dir/stat, top visibility, stream batching (M8-T58, 2026-12-31)

Owner asked to implement the remaining general perf opportunities.

- **Large editable text storage (piece table):** `Buffer` now switches large
  buffers (>=64 KiB) to `textStore` when the service applies edits with
  `SkipTextDiffs` (all service edit path); `Buf.text()/textLen()/textSlice()/
  lineSlice()/pointLineCol()/lineColToOffset()` read the piece table without
  copying the full buffer. Normal inserts/deletes/backspace/delete/overwrite
  update a merged piece list directly; undo entries snapshot the shared
  immutable orig/add bytes plus a small piece list. Small buffers and direct
  core callers that still emit canonical full-text diffs keep the exact string
  path. `sliceApply` now preserves `SkipTextDiffs` across its result reset (the
  old reset dropped it, so service apply was still allocating full old/new
  strings in `insertTextCore`/`deleteRange`). Bench (same host):
  `BenchmarkServiceTypeLargeFile` 20k lines ~499 µs/op -> ~167 µs/op with
  full-view response, ~143 µs/op with the delta response; 200 lines ~137 ->
  ~121 µs/op delta. Direct `BenchmarkEditTypeLargeFile` unchanged because its
  canonical trace still requires full old/new text diff values.
- **Editable-view delta responses (`view-deltas-v1`):** new negotiated client
  capability; host sends it in hello when windowed. For pure windowed editable
  `apply` type events with no other subscriber and unchanged focus/pane/view
  set, the service builds only the one changed active editable `SurfaceView`
  (skipping legacy view/layout/domain/ring/all-views encoding and publish) and
  returns `{"view_delta":{"seq":N,"entry":{...}}}`. Host `service-client.c`
  parses it via refactored `parse_view_entry_obj` and patches the existing
  view entry/sequence in place, preserving render/status/cursor state. Clients
  without the capability still receive the full `view` response/event.
  `TestServiceDeltaViewResponseForWindowedType` covers delta/full fallback;
  `091-core-editor.sh` PASS.
- **Top visibility-aware sampling:** sampler now checks whether the top view is
  in a live pane of the active layout; hidden/buried top with a subscriber
  attached also backs off to max(4×interval, 4 s) (previously only detached
  no-subscriber stopped scanning). `procWakeIfVisible` wakes immediately when a
  request brings top back into a pane, without rescanning on ordinary typing
  while visible. `TestProcessesVisibilityDetectsBuriedTop`.
- **Dir large-listing stat fan-out:** production fd listing uses a bounded
  worker pool (up to 8) over sorted names for `fstatat`/`readlinkat` per child,
  preserving sorted output and budgets, with sequential path under 64 entries.
  `dir-latency-check.mjs` PASS; `service-responsive-check.mjs --bench` reports
  large Dir open ~57 ms / nav p50 ~79 ms with typing stalls ~2-7 ms (loop
  responsiveness unchanged).
- **Streaming delta batching:** service external event batches defer appending
  text/reasoning deltas into one `pendingText` byte slice and materialize
  `part.Text` once per published batch instead of `p.Text += delta` per event;
  direct single-event calls/tests still update immediately. Snapshot hotpath
  check PASS (burst CPU ~370 -> ~270 ms, active burst CPU ~40 -> ~20 ms;
  background heavy-stream publish cost remains the dominant ~130-160 ms/s).
- Coverage: `perf_all_test.go`, updated `edit_hotpath_test.go` delta benchmark,
  full `go test .`, `snapshot-hotpath-check.mjs`, `service-responsive-check.mjs
  --bench`, `dir-latency-check.mjs`, `131-top-processes.sh`,
  `091-core-editor.sh`, `163-top-options-polish.sh` PASS.

## Burying Options no longer freezes top updates (M8-T54, 2026-12-31)

Owner reported that after changing `top.intervalMs` in Options, the top pane
only updated when switching workspaces. The service was emitting
`processes-update` at the configured cadence, but the host skipped every
redraw: closing the Options builtin with `q` buried it (`options_close
action=bury`), preserving the host-side `options.active` flag so the overlay
state could be reused. `host_modal_skip_safe`/`host_other_modal_active`/
`host_visual_modal_active` and several input/render checks used that raw flag
as "Options overlay visible", returning a stable modal fingerprint and
suppressing service-update redraws until a workspace-switch configure forced a
full repaint. Visibility checks now use `host_options_active(h)` (the active
special-surface state), while raw `options.active` remains only for persisted
host Options state and redaction/logs. Added regression coverage in
`131-top-processes.sh` live case: open top, open Options, `q` bury, then assert
the next `processes-update` redraws without an intervening `toplevel_configure`.
Verified `131`, `163`, `277`, `085`, `host-unit-tests` (4322/0), and canonical
rebuild. Also M8-T50's live `top.intervalMs` action remains in effect so option
changes apply without restarting the service.

## Top interval option applies live (M8-T50, 2026-12-31)

Owner set `top.intervalMs` to 5000 in Options and reported the top pane
"frozen" except when switching workspaces. The option only reached the
service at launch; changing it in the host Options overlay updated host state
but the running sampler kept its old cadence until a service restart. The host
now mirrors effective `top.intervalMs` changes to the attached service through
an additive `processes` action `interval` (`ms` 100..60000): the service stores
a live override (explicit `--proc-tick-ms` still wins), updates sampler/scanner
cadence, and wakes the sampler for an immediate sample without bumping `seq` or
emitting a mutation update. New `TestProcessesIntervalActionUpdatesLiveInterval`
and updated `163-top-options-polish.sh` PASS. Note: at 5000 ms the visible top
list only changes once per 5 seconds; 1000–2000 ms is the recommended active
window cadence, while detached no-subscriber backgrounds already back off via
M8-T43.

## Top sampler metadata cache + subscriber-aware backoff (M8-T43, 2026-12-31)

- Owner reported high CPU in top/Bred; host `ps` showed active `trich-service`
  generations plus old detached generations. Two top-sampler reductions:
  1. Production `/proc` scanner (`realProc` when root is exactly `/proc`)
     caches slow-changing per-process metadata (`status` UID/name/RSS fallback,
     `cgroup` when attribution has containers, and `cmdline`) keyed by
     `pid:starttime` + `comm` with an 8 s refresh TTL, so each tick normally
     opens only `stat` and `statm` per PID. Attribution index scans also cache
     for 5 s in production. Fixture/temp proc roots keep the exact uncached
     read path so deterministic tests/strace assertions are unchanged.
  2. The live sampler tracks processes-authorized subscribers under `procMu`;
     when none are subscribed (e.g. a detached old service generation with a
     restored top view), it backs off to max(4×interval, 4 s) instead of
     scanning every tick. A newly authorized subscriber wakes the sampler via
     `refreshCh` immediately; active windows keep their configured interval.
- Coverage: new `TestProcScannerRealProcStaticCacheSkipsRepeatedMetadataReads`
  (second scan does not re-read status/cgroup/cmdline and preserves UID/cmdline
  rows); `processes-check.mjs` PASS; full `go test .` PASS. Default
  `top.intervalMs` remains 1000 ms (configurable 100..60000; 2000–5000 halves/
  quarters active scan frequency for users who want it); no protocol/state/
  restore changes.

## Editing hot-path micro pass (M8-T40, 2026-12-31)

- Small behavior-preserving editing wins after profiling typing on large
  editable buffers:
  1. `Buffer.pointLineCol` seeds/updates its point/line/column cache after
     same-line insert and backspace/delete-forward edits (cache invalidated on
     newline/cross-line edits), avoiding a line re-scan on every response view;
     its scan also has an ASCII byte fast path.
  2. `jsonStringEncodedLen` uses a precomputed ASCII escape-cost table instead
     of a per-byte switch, and `truncateDisplayLine` slices ASCII prefixes
     directly without per-rune UTF-8 decoding.
  3. `SliceResult.SkipTextDiffs` lets service protocol `apply` skip recording
     unused full `buffer.<name>.text` old/new diff entries (scenario/protocol
     trace paths keep exact diffs).
- Added `edit_hotpath_test.go` with point-column cache regression coverage,
  JSON-length parity coverage, and typing benchmarks (`BenchmarkEditTypeLargeFile`,
  `BenchmarkServiceTypeLargeFile`). Clean before/after run on the same host:
  direct single-key edit at 200/5,000/20,000 lines 18.5→17.3, 60.7→58.6,
  285→263 µs/op (~3–8%); service windowed type at 200/20,000 lines ~105/330
  µs/op unchanged in the clean run. Profiling shows the remaining large-file
  cost is the immutable `b.Text[:p] + text + b.Text[p:]` full-buffer copy plus
  response JSON encoding; a piece-table/gap-buffer text store and editable
  view delta responses are the larger architectural follow-ups, intentionally
  not attempted in this micro slice. Full `go test .` PASS.

## Split viewcache into focused files + cache invariants (M8-T38, 2026-12-31)

- Maintenance refactor after the speed passes: `logic-go/viewcache.go` was
  split by responsibility into:
  - `viewcache.go`: cache types, style/detail toggles, block sync, ensure/render
    lifecycle and invalidation;
  - `viewcache_markdown.go`: Markdown detection/rendered caching and display
    rows;
  - `viewcache_rows.go`: logical line counts, row IDs, question/part/tail row
    rendering;
  - `viewcache_append.go`: incremental multiline row append (plain and wrapped);
  - `viewcache_tail.go`: tail rows and `externalTailHash`;
  - `viewcache_lookup.go`: offsets/locate/line access, selection/ID lookup and
    cached surface actions.
- Added a top-level layout/invariants comment explaining `partsRev` vs
  `partsContentRev`, selective block invalidation, wrapped streaming tail
  metadata (`lastRaw`/`lastRawIdx`/`lastLineRows`), `mdMode`, per-part Markdown
  text/width cache keys, and `tailHash` rebuild rules, plus field comments on
  `externalRowBlock`/`externalRenderCache`.
- Added `TestRenderCacheRevisionsTrackStructureAndContent` covering structural
  vs content revision bumps, selective thinking touches, and cached block/rev
  alignment. No behavior/protocol change; full focused `go test .` reruns and
  `snapshot-hotpath-check.mjs` PASS.

## Coalesced async resize + skip duplicate window apply events (M8-T37, 2026-12-31)

- Follow-up for interactive resize/zoom reflow and snapshot duplication:
  1. Host `layout_sync` now enqueues service `resize` apply events through the
     ordered async input pipeline whenever event-loop async input is enabled,
     instead of running `host_input_barrier` + waiting synchronously for the
     reflowed response on every configure/zoom step. Rapid resize applies
     coalesce to the newest not-yet-sent queued request (one in-flight + latest
     queued), so a continuous drag no longer blocks the host render loop on
     every intermediate width. The response carries the reflowed view and
     schedules a redraw; script/sync mode and conflict retry behavior remain
     unchanged, and resize dispatch preserves the existing `window_event
     type=resize` log shape.
  2. Windowed window-origin apply/code-row/code-config responses that already
     carry the authoritative schema-2 view no longer echo the same full
     snapshot back as a duplicate update event on the requesting connection;
     other subscribers still receive updates. This removes duplicate event
     encode/parse work for typing, scroll, resize, code-row selection, and
     per-buffer thinking/agent/model toggles from the host.
- No protocol capability/shape change: clients still receive every mutation
  response with the view, and unrelated/background subscribers still receive
  update events. Coverage: new
  `TestWindowedWindowApplySkipsDuplicateOwnEvent` (with existing scroll
  duplicate test), full `go test .` PASS, `snapshot-hotpath-check.mjs` PASS;
  host `020`/`071`/`073`/`113`/`118`/`121`/`122` PASS including real-callback
  resize/zoom partial/full redraw parity and frame pacing.

## Deep-row lookup, preview scans, tail hashing, width cache (M8-T33, 2026-12-31)

- Follow-up speed pass after M8-T32:
  1. `findRowIndexByID` resolves `part:<partID>[:suffix]` row IDs by matching
     the longest part-ID prefix through `partIdx` and checking only that
     block, instead of walking every transcript block. Deep selected-row
     snapshots are now O(1) instead of O(parts).
  2. `firstAndLastMessages` scans from the start for the first user/text
     preview and from the end for the last preview rather than compacting
     every transcript part on each content revision.
  3. `externalTailKey` string building (large per-view allocation every
     `ensureRender`) is replaced by an allocation-free FNV fingerprint over
     the same metadata fields (`externalTailHash`); tail rows still rebuild
     on any relevant metadata change.
  4. Assistant Markdown keeps up to 3 recent rendered widths per part in
     addition to the parsed AST cache, so back/forth resize, zoom, or split
     width returns reuse rendered layout instead of re-rendering.
- Evidence: `BenchmarkFindRowIndexDeepSelection` (2000-part transcript, deep
  selected row): old linear scan 373–398 µs/op, 2001 allocs/op, 48 KiB/op ->
  part-index prefix lookup 0.41–0.46 µs/op, 2 allocs/op, 48 B/op (~850× less
  time); new `TestDeepPartRowLookupWithColonIDs` covers colon-containing part
  IDs and light/materialized parity. `BenchmarkEnsureRenderUnchangedCodeViews`
  (8 unchanged 300-part Code views): prior 28.1–28.3 µs/op -> 0.86 µs/op,
  0 allocs/op (~32×; forced all-part resync with same hash 3.4–4.0 µs/op).
  Width-cache assertion added to `TestMarkdownCacheReuseAndPreviewCaches`.
  Extended `snapshot-hotpath-check.mjs` PASS (`streaming_md_ms=8`,
  `streaming_md_cpu_ms=10`, `heavy_stream_cpu_ms=140`, heavy scroll p50/max
  2/2 ms); full `go test .` PASS; host-unit unaffected (4257/0).

## Code streaming / snapshot / Markdown / toggle speed pass (M8-T32, 2026-12-31)

- Owner asked for the next "incredible speed" pass after the thinking-toggle
  cache fix. Four hot paths were addressed without protocol/state/restore
  changes:
  1. **Streaming transcripts:** wrapped multiline blocks now append only the
     changed trailing logical line (and newly completed lines) instead of
     rebuilding the whole wrapped message every delta. Large (>4 KiB) live
     assistant Markdown renders as incremental plain wrapped rows while
     streaming; `session.text.ended`, turn idle/busy transition, or execution
     end finalizes it to full Markdown once. Small live Markdown keeps live
     Markdown. This avoids per-frame O(message) Markdown parse/re-render of a
     growing stream.
  2. **Markdown work reuse:** parsed `mdDocument` and the latest
     `mdRendered` are cached per part keyed by exact source text and wrap
     width, so repeated snapshot window/count reads and width toggles reuse
     parses/renders instead of reparsing unchanged assistant messages.
  3. **Unchanged-view snapshot fast path:** external views track a part
     structure revision (`partsRev`) so `ensureRender` skips the O(parts)
     `syncPartBlocks` walk when nothing structural changed; content
     revisions (`partsContentRev`) key `firstAndLastMessages` and
     `findOpenPart` caches so previews/actions do not rescan/compact every
     part on each streaming snapshot when Code Sessions/Overview previews are
     active.
  4. **Host toggle coalescing:** rapid queued `code-config action=thinking`
     requests for the same session replace the newest not-yet-sent queued op
     with the latest mode (one in-flight + latest queued), rather than
     queueing every intermediate `t`.
- Evidence: new `stream_hotpath_test.go` incremental wrapped/materialized/light
  parity + Markdown streaming finalize + cache tests.
  `BenchmarkEnsureRenderUnchangedCodeViews`: old forced resync 28.1–28.3
  µs/op vs parts-rev fast path 18.1–20.0 µs/op across 8 unchanged 300-part
  views. Extended `snapshot-hotpath-check.mjs` with a third live streaming
  Markdown Code buffer + multi-buffer heavy selection: `streaming_md_ms` 9–10
  ms, `streaming_md_cpu_ms` 0–10 ms, `heavy_stream_cpu_ms` 110–160 ms per ~1 s
  stream (previous docs saw ~220–250 ms/s), heavy scroll p50/max 2/3–4 ms. Runs
  on shared host have tick-level CPU noise; the structural win is no per-delta
  full-Markdown re-render.
  `go test .` PASS; `host-unit-tests` 4257/0; host `118`/`216`/`217`/`247`/
  `249` PASS; `snapshot-hotpath-check.mjs` PASS.

## First-launch window default is 1200x800; legacy 800x200 migrates once (2026-12-31)

Owner asked for a more reasonable initial window size before any resize. Fresh
profiles now fall back to 1200x800 in both the Wayland host (`--width`/`--height`
defaults) and the launcher window-state seed; explicit CLI sizes, saved sizes,
and maximized/fullscreen behavior are unchanged. A saved 800x200 window without
`bounds` is treated as the old first-launch default and migrated once to
1200x800 with profile meta `window_default_migrated`; subsequent explicit
800x200 saves/CLI sets mark and preserve that size. Profiles without the legacy
default are not rewritten on load.
- Coverage: `go test ./internal/launcher` PASS, root `go test .` PASS,
  `host-unit-tests` 4255/0 PASS, `bin/trich-check.sh` ALL PASS including fresh
  default 1200x800, legacy migration, and explicit 800x200 preservation.

## Top-bar attention icon is a plain yellow dot (2026-12-31)

## Top-bar attention icon is a plain yell-coloured dot (2026-12-31)

- Owner request: the attention/Code Overview toolbar icon should be a plain
  dot in the same colour as yell (`SYN_ERROR`). Owner later confirmed a stray
  "yes" was not a request to switch to yellow; the dot stays `SYN_ERROR`.
  `host_draw_attention_icon` fills one centred disc (`size * 0.22`, minimum
  `2 * scale`) instead of drawing the ring and exclamation mark. The
  `host_platform.c` call passes `pal->syntax[SYN_ERROR]`, the same palette
  token used by `HOST_ECHO_YELL` messages. Control geometry/hitbox/hover/click
  action are unchanged.
- Coverage: `host-wayland/tests/062-m6-session-attention.sh`,
  `102-clean-ui.sh` PASS.

## Code Overview d confirms before closing selected buffer (2026-12-31)

- Owner request: add `d` to Code Overview that confirms, then closes the
  buffer belonging to the selected row; after trying the first cut, owner
  clarified the target is the **selected session's buffer**, not Code Overview
  itself (the first cut closed Code Overview and appeared to just switch to
  another buffer).
- Code Overview (`attention` builtin) resolves the selected row's owning Code
  view (live main-session row or attention entry) and opens the inline
  y/n/cancel confirmation dialog (`code-overview-close-confirm`, concise
  message `Close buffer?` since the selected row already shows the target;
  owner feedback: including the buffer name made the prompt too long):
  `y`/`Enter` clear the prompt and send normal `close-buffer` for that selected
  view only (keeping Code Overview open and refreshing its rows), while
  `n`/`c`/`Escape`/`C-g` cancel with no mutation and no `close-buffer` request.
  `host_prompt_target_view` keeps the selected target view separate from prompt
  ownership so the confirm prompt stays focused on Code Overview. Empty/no-row
  `d` yells `No Code buffer selected` with no mutation. Existing `q` bury and
  `Escape` direct close remain unchanged; `d` is not a global binding.
- Coverage: `host-wayland/tests/272-code-overview-close-confirm.sh` PASS
  (session-row and attention-row targets, cancel paths, Code Overview stays
  open, target view removed, Code Overview stays in ring); related
  `062`/`097`/`194`/`264`/`267`/`271` and host-unit tests PASS; host-only, no
  service/protocol/restore changes.

## Code thinking toggle preserves unaffected transcript cache (2026-12-31)

- Owner reported `t` in Code buffers flipped the modeline icon immediately but
  the transcript content took 5–10s to update. The icon is host-local, while
  the content waits for the service snapshot.
- Root cause: `code-config action=thinking` called
  `externalViewState.invalidateRenderCache()`, dropping every transcript block
  and forcing the next snapshot to recount/re-render all historical parts,
  including Markdown parse/render for every assistant message. On long/multi
  buffers this ran synchronously on the serialized service loop. Per-row tool,
  instructions, and compaction detail toggles had the same whole-view wipe.
- Fix: `externalViewState.setThinking` updates the mode and refreshes only
  reasoning/tool blocks (the only part types whose rows/visibility depend on
  thinking mode: reasoning is hidden outside full; tools are hidden in zen and
  default their details from full vs mid). User/text/Markdown blocks and all
  other cached materialized rows stay intact. Tool/instructions/compaction
  detail toggles now touch only that part. Protocol, wire snapshots, row IDs,
  selection, state, and restore are unchanged.
- Evidence on a 320-part rich transcript (`codeThinkingBenchView`):
  `go test . -run '^$' -bench '^BenchmarkCodeThinkingToggleFullTranscript$'
  -benchmem -count=3` went from 3.55–5.54 ms/op, 2.59 MB/op, 13,903 allocs/op
  (old whole-cache invalidation) to 0.084–0.105 ms/op, 21 KB/op, 415 allocs/op
  (surgical cache refresh), ~40× faster with ~33× fewer allocations.
  Coverage: `TestCodeThinkingToggleInvalidatesOnlyThinkingBlocks`,
  `TestCodeThinkingModeFiltersRowsAndSyntheticNotes`,
  `TestExternalToolDetailsToggle`, `103`, `216`, `217`, `247`, `249` PASS;
  details in `RESPONSIVENESS.md`.
## Ctrl+scroll zoom and topbar drag window move (2026-12-31)

- Owner direction: Ctrl+scroll should zoom in and out, and holding mousedown
  on the topbar and dragging should move the window.
- Ctrl+vertical pointer axis (wheel and touchpad) is intercepted in
  `host_pointer_axis_event_impl` when Ctrl is active in `xkb_state` (or the
  deterministic `axis-ctrl` script override). Negative vertical delta (wheel
  up) zooms in, positive (down) zooms out; steps coalesce in
  `axis_pending_zoom` and flush through the existing `host_zoom_by` path so
  bounds 6..128, FreeType/layout/service resize sync, redraw, window-state
  persistence and `host_zoom` logs stay identical to `C-=`/`C--`. Zooming
  takes precedence over scroll/fling for that flush and sends no
  `view-scroll`; horizontal axis and unmodified wheel are unchanged.
  Keyboard leave resets xkb modifiers so a Ctrl released outside the window
  cannot leave zoom sticky.
- The frameless topbar left press now stores `wmove_pending` (press serial +
  coordinates) and defers the existing A-x execute click to release. Pointer
  motion past `HOST_WINDOW_MOVE_DRAG_THRESHOLD_LOGICAL` (4 px) sets moved and
  calls `xdg_toplevel_move` through `host_pointer_drag_move` with the press
  serial; release logs `control=move_end` without clicking, while a
  sub-threshold release logs the unchanged `topbar_click` and opens execute.
  Window controls, search bar, prompt/overlay handlers and the 6px resize edge
  band are checked before topbar press and keep precedence. Pointer leave and
  keyboard focus loss cancel pending/moved gesture state without clicking.
  Headless Weston has no seat (`ok=0 reason=no_seat` log); real-display move
  acceptance remains owner-manual.
- Host-window only: no service, protocol, restore, or canonical changes.
  Coverage: `host-wayland/tests/273-ctrl-scroll-zoom-topbar-drag.sh` (service
  and core zoom, touchpad source, live rawkey Ctrl, no-scroll on zoom,
  horizontal no-op, clamp, PPM change/revert, topbar drag/threshold/jitter/
  leave/resize precedence) plus focused `071`/`095`/`116`/`121`/`130`/`188`/
  `241`/`082`/`115` and `host-unit-tests` 4255/0 PASS.

## Read-only point/mark/copy navigation on shell/compile output spools (2026-12-31)

- Owner expected a point and usual editor movement bindings on scib buffers
  after editing was removed, and wants mark support, without regressing
  spool/window performance. Non-interactive shell/compile output views now
  carry lightweight read-only point/mark line/UTF-8 byte-col state over the
  spool line index (no in-memory Buffer/text/undo/full-text snapshot). Service
  snapshots expose `buffer` without `buffer.text`, `point`, and `cursor:point`;
  host renders cursor/active line/mark selection and routes motion keys/
  commands, `C-space`/`C-x C-x` mark ops and `A-w`/copy with bounded spool
  slice reads (256 KiB kill-ring cap). Text mutations still reject
  `read_only_view`; host suppresses them as key_empty/shrug. Shell point starts
  at the tail and follows appended output only while at the end; moving it up
  unpins; returning to end re-pins. Compile point starts at top (line 0/col 0)
  and does not auto-follow. `buffer start/end`, pointer click/drag and bounded
  `view-point`/set-point/set-selection navigation use the spool line index;
  windowed snapshot size remains O(window).
- Coverage: `logic-go/output_nav_test.go` (movement/mark/copy/follow/compile
  top), updated `shell-check.mjs` and Go output/runline/shell tests,
  `host-wayland/tests/host_unit_tests.c` (4292/0), extended `192-output-editable.sh`
  (A-<, C-space mark, C-n, A-w clipboard + cursor reveal), `187`,
  `test-shell-compile.sh`, `211`, `239`, `185`, `test-runline.sh` PASS.
## Compile output starts at top; shell output follows tail (2026-12-31)

- Owner follow-up: scib (shell) may follow output at the end, but compile must
  initially stay at the top so the first output/diagnostics are visible.
  `outputIsCompile` panes seed `codeFollowBottom=false` and skip automatic
  end-repin in `syncCodeFollowBottom`; they only pin after an explicit
  `view-scroll` reaches the end, and `prepareShellView` resets every new/rerun
  run to `ScrollY=0` (shell pinned true, compile unpinned false). Interactive
  Shell and Code are unchanged.
- Coverage: `logic-go/shell_follow_test.go`
  (`TestCompileOutputStaysAtTopUntilScrolledToEnd`,
  `TestShellOutputFollowsBottomWhenAtEnd`) PASS; `187`,
  `test-shell-compile.sh`, `192` PASS.
## Shell/compile output follows the tail when at the end (2026-12-31)

- Owner: make the point follow scib output when it is at the end. Non-
  interactive shell/compile output panes now use the same sticky-bottom follow
  state as Code transcripts and interactive Shell: while at the end, streamed
  output moves the pane viewport to the new tail; scrolling up unpins; returning
  to the end re-pins; command completion keeps the tail visible (footer-aware
  max scroll via `effectiveTableRowsForPane`). Read-only output has no editable
  point; follow is pane scroll state, service-side layout updates, no host or
  protocol changes.
- Coverage: `logic-go/shell_follow_test.go`
  (`TestShellOutputFollowsBottomWhenAtEnd`) and extended
  `host-wayland/tests/192-output-editable.sh` (`first_line > 19000` after full
  seq output); `TestInteractiveShellFollowsOutputBottom`, `187`,
  `test-shell-compile.sh`, `211` PASS.
## Full shell/compile output spool, PTY stdin and ANSI rendering (2026-12-31)

- Owner: scib/shell output truncation at 64 KiB hid real command output, and
  editing output was mostly coincidental. Non-interactive shell/compile output
  views are now read-only 0600 disk-backed spools (`editable:false`) with a
  64 MiB disk-budget guard (`output_limit`) instead of an in-memory 64 KiB
  transcript cap; diagnostics/windows/ranges/view-point/search read lines
  through the spool line index. Interactive Shell and Apt retain editable
  64 KiB buffers.
- `/bin/sh -c` runs on a private 80x24 PTY (`TERM=xterm-256color`); PTY bytes
  pass through a basic incremental ANSI control renderer (CR/BS/TAB, CSI
  cursor/erase/insert/delete, save/restore; SGR colors plain text) into the
  spool. New edit-role `shell-stdin` (<=4096 raw bytes) writes to running
  command stdin; host typing/paste/Enter/Tab/Backspace/readline arrows route
  while a non-interactive shell/compile output is focused/running via Emacs
  `C-q` quoted insert (`C-q C-c`/`C-q C-d` send 0x03/0x04; plain `C-c`/`C-d`
  bindings untouched). Compile output does not route stdin; full-screen
  terminal emulation is out of scope.
- Read-only output apply/save/save-as/revert return `read_only_view`
  (`no_mutation:true`); spool files are removed on close/rerun/shutdown and
  never restored/logged. Output modeline cwd/footer and buffer start/end
  spool scrolling are preserved.
- Coverage: `logic-go/shell_test.go` (`TestShellFullOutputSpool`,
  `TestShellRunPTYStdinAndControlBytes`), `shell-check.mjs`, rewritten
  `host-wayland/tests/192-output-editable.sh`, updated `test-shell-compile.sh`,
  `test-shell-errors.sh`, `187`, `211`, `239`, `185`, `test-runline.sh`,
  `host-unit-tests` (4254/0), and focused fast-related suites `171`/`116`/`198`/`184`/`193`/`194`/`232` PASS.

## Interactive window resize grab stays alive (2026-12-31)

Owner reported the new frameless-window grab edges started a resize, but the
window jumped once and the resize ended while the mouse button was still held.
Root cause: `host_apply_pending_resize` issued a NULL `wl_surface` commit to
release busy shm buffers before reallocating them. A NULL commit unmaps the
toplevel, and Mutter cancels the active `xdg_toplevel.resize` grab when the
client surface unmaps. `host_apply_pending_resize` now keeps the displayed
buffers attached and rebuilds only the canvas/ink/scene state; each idle shm
buffer is reallocated lazily for the new configured size when `pick_buffer`
selects it in `present_frame_impl`, so the old front buffer stays mapped until
the new-size commit replaces it and is released normally. Frame callbacks are
no longer cancelled during resize, and profile window-state writes are
deferred until the interactive resizing state ends. Host-window only; no
service/protocol/restore changes. Coverage: `host-unit-tests` 4262/0,
`113-render-hotpath.sh` (resize/zoom transitions parity), `122-frame-pacing.sh`,
`184-context-menu.sh` (resize invalidation), `121-pane-resize.sh`,
`188-pointer-cursor-reset.sh`, `200-initial-window-presentation.sh`,
`115-overlay-clicks.sh`, `202-test-buf.sh`, `071-m7-openfile-zoom.sh`, and
`094-cursor.sh` PASS. Real-display resize drag acceptance on the Ubuntu 26.04
host remains owner-manual.

## Frameless window edge/corner resize grips + cursor cues (2026-12-30)

- Owner reported the native window starts but has no grab edges to resize it
  (default 800x200 made it feel too small on Ubuntu 26.04 GNOME Wayland).
- Root cause: the host implemented resize only on a 6px band late in pointer
  press handling, after topbar click-to-execute and scrollbar/prompt handlers;
  clicking the top band opened the execute palette instead of resizing, the
  right/bottom bands were easily stolen, and the cursor never changed at
  window edges.
- Fix: shared `host_window_resize_edges_at()` (6 logical px invisible band,
  doubles, corners combine edges, suppressed while maximized/fullscreen);
  `host_pointer_press_impl` checks it after window controls but before
  topbar/scrollbar/prompt/content handlers, so all four edges/corners resize
  while titlebar controls retain precedence; `host_cursor_desired_kind` maps
  edges to `resize-h`/`resize-v` and corners to `resize-nwse`/`resize-nesw`
  (new cursor kinds with Xcursor diag names and horizontal-resize fallback);
  updated README/TEST-COVERAGE.
- Host-window only: no service, protocol, restore, or canonical changes.
  Coverage: `host-unit-tests` `test_window_resize_edges` (4262 checks/0
  failures), `host-wayland/tests/121-pane-resize.sh` (new window-edge
  cursor/corner/precedence section plus existing pane-resize sections PASS),
  `115-overlay-clicks.sh` (edge-grip click does not reach overlay; outside
  probes moved off the grip), `188-pointer-cursor-reset.sh` (gutter probe moved
  inward off the grip), `202-test-buf.sh` (right-edge scrollbar center remains
  clickable), and fast host suite 211/211 PASS excluding two
  environment-limited scripts (082 needs `/usr/bin/time`; 087 slow-search
  exceeds 5s in this container). Real-display resize acceptance on the Ubuntu
  26.04 host remains owner-manual.

## Top-bar controls scale with host font zoom (2026-12-30)

- Owner feedback: top-bar icons stayed fixed while modeline icons grew with
  font zoom. `draw_window_controls` and its geometry helpers should track the
  host font size like modeline icons do.
- Top-bar slot dimensions, gaps, margins, top offset, hit rectangles and
  glyph strokes are scaled by `host_font_zoom_scale(h) = size_px / 16` (minimum
  host font px; fallback to the legacy 1.5x row metric when `size_px` is unset
  so unit fixtures still work). Rationale: scaling from `size_px` preserves the
  exact default 16px geometry even under the legacy `line-height=1.0` test
  baseline (`TRICH_LINE_HEIGHT`), while zoom steps grow controls proportionally;
  the top bar row itself already grows via `line_h`.
- Covers calendar, attention, assist, generation dot, restart/minimize/
  maximize/close controls and their pointer hit tests; the shared close-x
  glyph takes a double scale so top-bar and modeline/Dir close `x` both grow
  with font zoom while default/scale2 masks stay identical.
- Coverage: `host_unit_tests.c` (zoomed geometry/hit/ink for calendar,
  generation dot, assist/window controls, close-x) and
  `host-wayland/tests/223-calendar.sh` (C-= zoom click geometry, hit-test ok,
  calendar icon PPM ink growth, return to default geometry after zoom out);
  related top-bar/modeline/close-x suites `005`, `071`, `084`, `116`, `189`,
  `193`, `195`, `197`, `223`, `270` PASS.

## VC commit untracked confirm, Bred raw status, and push helper (2026-12-30)

- Owner direction: `vc commit` should not refuse with "Untracked files must be
  added first"; it should offer to auto-add untracked files behind a y/n
  confirmation that lists them. `C-x v v` (`vc status`) should show raw
  `git status` like Bred, and `vc push` should behave like Bred.
- `vc commit` (`C-x v c`) keeps the `vc-commit` message prompt/history, then
  sends a bounded read-only `vc` `status` preflight (targeting the active
  buffer/Dir repo) using the existing service request, intercepted in
  `host_vc_poll` by request id; no new protocol action or service change.
  With no non-ignored untracked files it commits immediately through the
  existing shell command. With untracked files it opens a
  `vc-commit-add-confirm` y/n/c prompt (`Add N untracked file(s) and commit?`)
  with a bounded list (up to 8 paths plus `+N more`; ignored files excluded).
  `y` runs `git ls-files --exclude-standard --others --full-name -z |
  xargs -0 git add --` and then the existing
  `git commit --allow-empty-message -v -a --file=-`; `n`/`c`/Escape cancels
  with no index/HEAD mutation and clears pending state. Logs carry counts only
  (never path lists or the pending message). This is a deliberate divergence
  from Bred's untracked refusal (owner approved).
- `C-x v v` now sends a fixed `git status` shell-run into the normal shell
  output view (honor active buffer/Dir cwd), matching Bred's
  `Shell.shell1('git status')`; the structured `vc` `status` action/view still
  serves `vc open status`, Assist, and protocol callers.
- `vc push` (`C-x v p`) runs the `push` shell command in the output view like
  Bred's `git('push')`, so the user's PATH `push` wrapper/mirror-aware helper
  is used and untracked files are left untouched; `host_vc_push` logs keep the
  existing fields.
- Host-only change (window UI/prompt/list storage/shell command text); no
  logic-go service, protocol, restore, or canonical changes. Coverage:
  `234-vc-bred.sh` (confirm list, y/n/Escape cancel + no mutation, ignored
  exclusion, spaces in paths, no-untracked direct commit, reset/pull after),
  `138-vc.sh` (raw status shell request/output, push with untracked present via
  stub `push`), `154-buffer-cwd.sh` (active Dir repoB target); existing
  `140`/`144`/`146`/`148`/`194`/`235` and host unit checks PASS.

## Buffer switch filter ranks name matches first (2026-12-30)

- Owner feedback: typing `md` in `C-x b` offered many other buffers before a
  buffer actually named `md`; a full name match should come high in the list,
  ideally first.
- Fix: `host_buffers_collect` stably sorts filtered rows by match tier:
  case-insensitive exact `name`/`view`/`path` first, then
  name prefix, then name substring, then matches only in other fields
  (`path`/`kind`/`mode`/`view`). Ties keep the existing service MRU ring order,
  and prompt mode still appends the focused/current buffer last so Enter never
  returns to it. Applies to both the `C-x b` Switch to Buffer prompt and the
  Buffers list `/` filter since they share collection.
- Host-only window behavior; no service, protocol, restore, or canonical
  changes. Coverage: expanded `host-wayland/tests/095-buffers-modehelp.sh`
  (buffers `md`, `md-notes.md`, `readme.md`; filter `md` + Enter selects exact
  `md`, filter `md` + Down + Enter selects prefix `md-notes.md`) PASS.

## Remove C-x i interrupt shortcut (2026-12-30)

- Owner direction: remove the default `C-x i` shortcut for immediate Code
  interrupt after comparing it with Bred's `s s` double-press stop. `C-x i` is
  now unbound; `code interrupt` remains an unbound command (context-menu
  `Interrupt`, `A-x`/command palette/profile binding) and `s`/`s s` keeps
  skip-question-or-stop with the 5s confirmation.
- Window-host/documentation only: removed `C-x i` from
  `host_service_shortcut_handles()`/`host_service_shortcut()` and the
  `code interrupt` registry key (`""`); stale-container hint now says
  `(interrupt to restart now)` instead of naming the removed key. No service,
  protocol, restore, or canonical state changes.
- Coverage updated: `050-m5.sh` exercises `code interrupt` via `command run`,
  `194-global-keys-everywhere.sh` asserts prompt `C-x i` sends no
  `code-interrupt` request, `218-describe-bindings.sh` asserts Code bindings
  omit `C-x i`, and `code_retry_net_test.go` asserts the updated net-stale
  hint has no `C-x i`.

## Code Overview session dir columns and dir links (2026-12-30)

- Owner direction: Code Overview session rows should use real columns so the
  work dirs line up, and the dirs should get the same cleaning as the modeline
  dir (home-shortened, tail-fit, clickable path components).
- Host-only change: session rows now share a layout helper across drawing,
  hit-testing, hover, click, and cursor code with a fixed 2-cell state glyph,
  a computed title column (bounded so the dir column keeps a minimum width; long
  titles fit with an ellipsis), and a directory column starting at the same x
  for every row. Directory cells use the existing modeline dir pipeline
  (`~`/`~/...` home shortening, control-safe bounded text, tail-fit ellipsis,
  path-token spans) via exported shared helpers in `host_render.c`.
- Dir links mirror the modeline behavior: hovering a component including `~`
  shows `open link: <absolute target>` in the bottom-left command overlay with
  a hand cursor while the `host_tooltip` log stays redacted to `open link`;
  clicking sends `open-dir` (`replace:true`) for that absolute directory and
  switches the pane to Dir; separators/ellipsis are non-link no-ops and link
  clicks do not select/activate the session row. Session title/icon clicks keep
  the existing focus/activate behavior. Additive `attention_dir_click` and
  `attention_buffer_layout`/`attention_buffer_dir` logs expose geometry and
  redacted target hashes for tests.
- No service, protocol, restore-schema, logic-go, or canonical state changes.
  Coverage: new `host-wayland/tests/271-code-overview-session-dirs.sh`
  (aligned columns, home-shortened display, hover/click each token and `~`,
  separator no-op, row activation unchanged, narrow tail ellipsis, workspace
  and token checks) plus existing `062`, `264`, and `267` passing.

## Attention next moves to A-g n (2026-12-30)

- Owner direction: move the Attention Next keybinding from `C-x n` to
  `A-g n`, leaving `C-x n` unbound. This is an explicit owner-requested
  exception to the 2026-12-24 "no new default `A-g` bindings" rule; existing
  core `A-g d`/`A-g e`/`A-g h`/`A-g l` and the earlier `A-g o` exception stay.
- Window-host keymap/registry and documentation only: `host_global_keys` now
  classifies `A-g n` as a late global table binding for `attention next`;
  `host_service_shortcut_handles()`/`host_service_shortcut()` no longer claim
  `C-x n`; the registry entry's primary key is `A-g n`. Global routing keeps
  Code prompts open, cancels non-Code prompts before dispatch, works from
  special views/Code Overview, and profile bindings for `A-g n` still win.
  No service/protocol/state changes.
- Coverage updated in `host-wayland/tests/050-m5.sh`,
  `061-m6-code.sh`, `062-m6-session-attention.sh`,
  `194-global-keys-everywhere.sh`, `218-describe-bindings.sh`, and
  `236-keymap14.sh` (A-g n sends next; C-x n/C-x > send no attention request;
  describe bindings lists A-g n and no C-x n).

## Code under-bar status model label is clickable (2026-12-30)

- Owner direction: the bottom model name in Code buffers (the under-bar status
  row shown with `OK`/busy glyph, centered model+variant, tokens/version) should
  also be clickable, like the assistant metadata model label.
- Fix: a shared `HostCodeStatusModelLayout` mirrors the centered status-row
  model geometry for drawing and hit-testing, clipped to the Code text area
  and suppressed on retry rows (where retry text replaces the model).
  `host_code_model_span` and the Code hover hit-test now recognize `status`
  rows; pointer click reuses `host_code_pointer_model_hit` /
  `host_code_picker_open_model`, hover/cursor use the existing `set code
  model` command overlay and hand pointer, and `host_code_pointer_model_hit`
  shares `host_code_right_padded_text_x1` so right-edge clipping matches draw.
  The status model stays interactive while busy; subagent lanes/views stay
  blocked; visual text selection drag still wins via existing visual pointer
  precedence.
- Window-only change: no service, protocol, restore-schema, logic-go, or
  canonical state changes. `203-code-tooltip-meta.sh` now pointer-leaves after
  the status-row selection drag before C-g so the cleared frame matches the
  baseline without the hovered-label command overlay.
- Coverage: new `host-wayland/tests/265-code-status-model-click.sh` (status
  model hover command/cursor, click opens picker without row select,
  cancel/submit, workspace/token checks), host unit checks for centered/clipped/
  retry/empty status model spans, and existing `203`, `248`, `259`, `261`,
  `103`, `204`, `224` pass.

## Accepted

### D1 — Drop human readability/debuggability as a requirement

The owner drives direction and every implementation change is agent-driven.
Optimize instead for agent observability: structured errors, deterministic
replay, state snapshots, traces, headless tests, and short evidence digests.

### D2 — Do not start with Rust or a heavy crate/LLVM graph

Startup is dominated by window creation, fonts/shaping, and first frame, not the
language. A fresh Rust build with big GUI/text crates gives no startup win and
the worst iteration/host-load profile. Logic language is chosen later by
bake-off (D4).

### D3 — No custom VM, stack machine, or binary authoring source as the core

It adds no startup benefit over a native binary, has no agent prior, and costs a
compiler/VM/debugger before any editor usefulness. If an inspectable machine
layer is ever justified, use an existing bytecode/runtime or keep it as a small
optional rules layer over text truth.

### D4 — Tiny native host + swappable logic layer

Host owns window/input, fontconfig + freetype + harfbuzz, software surface, hot
rendering, and a narrow capability ABI. Logic layer default candidates: Go with
a thin cgo host, or TypeScript/JS on embedded QuickJS. M2 bake-off decides based
on measured agent loop, oracle pass rate, runtime, and trace quality.

### D5 — Per-instance isolation, no shared editor daemon

Each context gets an independent process with its own env/cwd/secrets, buffers,
LSP/opencode servers, containers, display connection, socket, logs, and restore
file. Shared state would couple restarts and leak across paid/fun/trich work.

### D6 — Agents are Docker-contained; expose per-instance protocol only

Agents in Code bufs are external containers. They may reach only their own
instance via a capability-scoped bind-mounted Unix socket or loopback bridge
with a per-instance token. Credentials/secrets never enter snapshots, traces,
frames, or restore files.

### D7 — Agent-native text contracts, not a new language

Source of truth stays text and validated:

- scenario/event scripts,
- canonical state snapshots,
- text frame grid describing layout/widgets/hit regions,
- traces and replay logs,
- declarative tables for commands/keymaps/modes/options/syntax,
- feature ledger.

UI/renderer, tests, and agents consume the same frame/state data.

### D8 — Warm starts via a per-version read-only template

Preload libs, font stack/database, glyph atlas, immutable tables, optionally
parsed logic bytecode; never display connections, threads, network, containers,
or secrets. Preferred: single-threaded C/Zig zygote fork with COW (host+QuickJS
fits this). Go hosts cannot fork safely; use shared mmap glyph/font cache and/or
a bounded standby-worker pool. Template keyed by binary version; dev launches
bypass stale templates; cold fallback always works.

### D9 — Three separate startup metrics

Cold exec, warm template start, and session restore/reattach are measured and
budgeted separately. Warm wins must not hide cold regressions.

### D10 — Evidence-based definition of done

No feature is done without an acceptance scenario + oracle expectation (where
applicable), deterministic trace, metric check, and demo/command. Avoid broad
scaffolds before a vertical slice is dogfoodable.

### D11 — Lead watch uses the local opencode DB, read-only

`trich-dev watch` may read `session_v2` / `session_part` from the local opencode
SQLite DB (`node:sqlite`, read-only) to summarize active agent sessions for the
lead. Reasoning snippets are steering hypotheses, not evidence; summarize them
into `STATUS.md`/`LEDGER.md`, never copy raw reasoning into permanent docs or
fixtures. Session ids/parents/titles and matched ledger task rows are included;
credentials/secrets are never queried into output.

### D12 — Performance budgets (Q1, approved 2026-12-19)

Initial gates from `bench/PROPOSED-BUDGETS.md`: M1 cold native first present
≤ 50 ms median / ≤ 80 ms max; incremental host rebuild ≤ 2.0 s wall / ≤ 4.0 s
CPU; scenario test ≤ 1.0 s wall / ≤ 2.0 s CPU; 3-job host load ≤ 60% busy on
8 CPUs / ≤ 512 MiB aggregate RSS / interactive cold ≤ 2× idle; M3 warm
≤ 15 ms median / ≤ 25 ms max; restore ≤ 100 ms first usable frame, full agent
reattach ≤ 2.0 s without blocking frame. Cold, warm, and restore are always
reported separately (D9). Re-baseline M1 cold/warm/restore on the real display
host once M1 runs and adjust/tighten then.

### D13 — Host stack: C + direct Wayland + system fonts (Q3, approved 2026-12-19)

Owner confirmed daily laptops are Ubuntu 26.04 GNOME Wayland (no Xorg session,
XWayland default; h is mixed-DPI 1x/2x; no IME/CJK; frameless window; clipboard
+ primary selection used). Decision: **C host with direct Wayland**
(`wayland-client` + generated `xdg-shell`, `wl_shm`, `wl_seat`/xkbcommon
keymap/compose, `wl_data_device` clipboard/primary, `wl_output` scaling,
`wl_touch`) and own frameless chrome; **system fontconfig + FreeType +
HarfBuzz**. SDL3 is dropped unless the Wayland spike hits a wall; the M0-T3
direct-X11 spike stays as a debug/auxiliary fallback, not the target.

M1 host spike must verify on h: cold/warm first frame vs budgets, mixed-DPI on
eDP-1+HDMI, frameless move/resize/max/min/close with pointer serials,
key/compose input, PRIMARY/CLIPBOARD focus behaviour; touch on g. Dev
container needs `libharfbuzz-dev`, `wayland-protocols`, `weston` (and headless
Weston path for tests); infra action.

### D14 — Q7 oracle workaround removed (approved 2026-12-19)

Upstream `b8e33d532` fixed Trich's lazy-language `makeLang` loop for plain text
and failed loads. The oracle wrapper's `Text` language seed was removed;
`node oracle/run.mjs --repeat 2 --timeout 6000` passes 3/3
deterministically on current main, with no Trich JS changes.

### D15 — M4 editor substrate: single-file edit + search + save (Q6, approved 2026-12-19; M4 dogfood gate revised by D18)

The existing single-file edit/search/save slice (launch on a file, move/select/
edit, undo/redo, incremental search `C-s`, open/save `C-x C-f`/`C-x C-s`,
echo/status feedback, quit on a real scratch file) is retained as the **editor
substrate and oracle/contract regression suite**, not as a separate dogfood
gate. The one M4 dogfood gate is now the combined agent+edit workflow in D18;
Dir buffer + file navigation remains on the M4/M5 path.

### D16 — Q2 logic-layer bake-off winner: Go (2026-12-19)

M2-T0 added the shared line-delimited JSON stdio protocol and canonical
state/frame emitters; M2-T1 built the bake-off harness (`m2/bakeoff.mjs`) and
recorded the existing C slice as the baseline; M2-T2/M2-T3 implemented Go
(`logic-go/`) and TS/JS on QuickJS (`logic-ts/`) behind the same protocol and
scenario/contract interface. All three pass every harness correctness check
(scenarios `open-edit-save`, `search-forward`, `events-all`: byte-identical
state/frame/trace/workspace + contracts; both protocol sessions PASS; oracle
flows/failure/transcript parity verified for Go/TS).

Evidence (`m2/results/{c-baseline,go,ts}.json`, 8-CPU container, medians):
- C baseline: clean+build 1.35 s; scenario 5.9–8.1 ms; protocol session
  4.1–6.9 ms; RSS ~1.4 MiB.
- Go: clean+build 0.47 s warm Go cache (6.75 s / 21.4 s CPU with empty
  GOCACHE); scenario 5.9–12.4 ms; protocol session 6.6–12.1 ms; RSS ~1.5–2.9
  MiB; compile catches drift; single binary, no runtime dependency.
- TS/QuickJS: no compile step but needs a QuickJS runtime; scenario ~26 ms;
  protocol session 43–69 ms (first response 13–30 ms, mean RTT 5–16 ms); RSS
  ~3.1 MiB — ~4–10× slower on small operations from interpreter startup/run.

**Decision:** Go is the swappable logic layer for M3/M4. The existing C slice
is **retained** as the baseline/reference backend (and remains what the host
links today until the host ABI/protocol switch); it is not discarded.
TS/QuickJS is rejected as the primary logic layer. Follow-ups: host ↔ Go
protocol/ABI wiring, warm/restore behavior with Go, and baking the Go
toolchain into the dev image.

### D17 — Per-context service boundary + forward-compatible protocol envelope (2026-12-19)

The Go logic layer is a **per-context, headless-capable service** that owns
buffers, undo, prompt and event state. The Wayland host is a client: it renders
state and sends semantic input/events; it does not own context state. Closing
or restarting a window must not kill the context, agents can connect while no
window exists, and warm/restore belongs to the context rather than the window
process (D5/D6/D8). The M2-T0 line-delimited JSON protocol becomes this service
boundary; stdio is the first transport and M3-T3 exposes the same full protocol
over a per-context Unix socket (runtime dir mounted into that instance's
container, per-instance capability token, roles read-only/edit/command,
default-deny shell/LSP/clipboard, workspace path confinement, no shared
daemon).

Before clients embed assumptions, the protocol reserves a tiny
forward-compatible envelope (M3-T1):
- `hello` protocol/version + capabilities negotiation (legacy M2-T0 `op`
  requests accepted as a v0 compatibility mode or updated consistently — no
  silent drift); request `id` echoed on responses/errors; unambiguous typed
  framing when subscription events interleave with replies.
- Per-context monotonic `seq` (mutation revision) on state/view snapshots and
  events; mutations increment it deterministically.
- Optional `source`/`actor` (`key`, `window`, `agent:<session>`, `test`) as
  untrusted, sanitized audit metadata — never used for authorization and never
  placed in canonical `.state`/`.frame`/`.trace` unless contracts are
  deliberately versioned; audit log/stream kept separate.
- `subscribe` with `since_seq`: coalesced latest state/view updates; bounded
  per-subscriber queues and drop-old/coalesce/disconnect policy so a slow
  subscriber never blocks the editor.
- Edit preconditions: mutating ops accept `base_seq`, checked/applied atomically
  in the serialized event loop; stale `base_seq` returns a structured conflict
  with current seq/state and changes nothing. Reserve proposal path/role for
  review-before-apply without implementing it yet.
- Structured `view` snapshot/update payload (visible buffer rows/text, point,
  prompt, echo, modified, scroll/viewport/cursor) for the host renderer,
  alongside canonical `.state`/`.frame` text produced by the same service; one
  source of truth. Reserve window ops/fields for resize, set-point, scroll,
  attach/detach and context lifecycle/quit.
- Canonical v0 `.state`/`.frame`/`.trace` contracts stay stable; origin/seq/
  actor are protocol/audit metadata.

Minimal context lifecycle: context service outlives windows; explicit
start/attach/detach/quit; host is one client. Respect D12/D8 startup budgets
and the fact Go cannot fork safely (standby workers/shared caches later, M3-T4);
do not bake a cold synchronous logic spawn into every window attach.

Before M4, one real agent consumer (a tiny CLI or opencode/MCP tool) must edit
a headless context over the protocol — `protocol-client.mjs` is a test, not
usability proof. Start over stdio now (M3-T2); the socket (M3-T3) swaps
transport later. M3 minimal ordering: M3-T1 service/envelope → M3-T2 agent CLI
→ M3-T3 socket/roles/host client wiring → M3-T4 warm standby → M3-T5
restore/reattach.

### D18 — Primary product surface is the agent context cockpit (owner clarification, 2026-12-19)

The owner spends most of their time in **Code buffers interacting with agents**,
not editing plain text. Text editing still matters, but the agent workspace is
the primary surface. They will use **one program/context/window**: a separate
companion editor or separate agent cockpit is rejected as too little
integration and too much mental overhead. Editing must be one easy step from
the agent interface.

Architecture consequences:
- Native Trich is an **agent context cockpit with the editor embedded**, not an
  editor with a bolted-on agent panel. Code buffers, agent sessions/subagents,
  tool output, prompts/permissions, and editable file buffers all belong to the
  **same per-context service, protocol/view payload, window, pane/tab layout,
  focus/keymap/command model**. Keep one context service, one window model, one
  protocol; parallel workers operate on disjoint surfaces under the same service
  contract.
- A **Code buffer is a live external-stream view** over an opencode session
  (and subagent views over their sessions), not an undoable text buffer. The
  context/service/view model must represent both editable buffers and
  external-stream views from the start rather than bolting Code UI on later.
  Editable buffers keep undo/redo/save and canonical text contracts; external
  views carry live streamed content, session/subagent identity, prompt/
  permission state, and are not editable via text-mutation ops.
- From a Code buffer or diff, opening a file at a line, editing/searching/
  saving in the same window (same pane or split), and returning to the Code
  buffer must be direct. Restore/reattach covers Code sessions/containers and
  editor buffers/layout together.

Revised M4 (replaces the single-file-only dogfood gate in D15):
- The **one M4 dogfood gate** is a combined workflow in a single native
  context without Electron: open a Code buffer/session plus subagent views,
  steer/interrupt/answer a prompt, jump to a file/diff, edit/search/save,
  return to Code, then close/restart the window while agent containers stay
  alive and reopen/reattach both the Code session and file buffers/layout.
  No two dogfood slices and no two apps. The D15 single-file slice remains the
  editor substrate and Electron-oracle/contract regression suite.
- M3-T5 restore/reattach includes **Code session/container reattach plus
  editor buffers/layout**, not just text state. Restore files carry session/
  container references, pane/tab/focus layout and editable-buffer state, never
  secrets/tokens.
- Usability metrics are reported alongside cold first-frame timing: **time to
  usable agent context** (Code session visible/attached and able to steer) and
  **time to open/edit a file from it** (per D9/D12, cold/warm/restore kept
  separate).
- Oracle/evidence split: **Electron Bred** is the strict behavior/UX oracle for
  **text editing, keymaps, commands and modes** (fixtures/scenarios/contracts).
  For **Code buffers**, **opencode API/DB/events are the behavioral source of
  truth**; Electron `ext/code` and `test/code-events.mjs`/`test/fake-oc.mjs` are
  references for event translation and useful UX, **not a parity/UI contract** —
  native Code UX is free to improve (keep event/state semantics where they
  matter; do not make porting Electron's Code layout a requirement). For
  **Dir**, **filesystem/worktree behavior is truth** and Electron Dir is a UX
  reference, **not bug-for-bug parity**. Add a combined agent+edit scenario
  when feasible (M4-T1 deliverable).
- Parallel agents proceed on reversible internal defaults without waiting on
  the owner for approval; accepted decisions record the shared service contract
  so disjoint surfaces can advance in parallel.

### D19 — Generic surface/domain model + surface authority/oracle boundaries; Dir in M3-T6/M4 (owner/planner clarification, 2026-12-19)

The M3-T1/M3-T3 protocol/view/layout model is text-slice-shaped (one
workspace-relative editable buffer, point/echo/prompt, single view, working-
directory scope) and must not harden into the final app model. The
service/socket/protocol foundation stays; the view/domain model gets one
deliberate generic pass in M3-T6 before host renderer/layout assumptions set.
Do not stretch canonical editor `.state`/`.frame`/`.trace` into a universal
app-state format: keep those as the **editable editor contract** (Electron
editor oracle/tests apply there), and use versioned structured view/layout
schemas and events for Code/Dir/other external views.

Distinct surface kinds in the shared model:
- **Editable document/buffer** — text, undo/save, point/mark, modes; canonical
  v0 `.state`/`.frame`/`.trace` contracts and Electron editor oracle/tests.
- **External/structured view** — Code stream, subagent/tool output, prompt/
  permission, diff, search results; identity, items/rows/cells, selection/
  cursor, actions/hit regions, live updates; not undoable text.
- **Structured listing view (Dir is the stressing case)** — rows/columns/cells,
  cursor/selection, sort/filter, marks/status, actions (open file same pane/
  split, open dir, navigate up/back, file ops), filesystem/worktree path
  context and live invalidation.
- **Layout/workspace** — frames/areas/panes/tabs, focus, view stacks/history,
  split; views reference documents or external sessions.
- **Context/domain objects** — context, opencode session, agent/subagent,
  container/workspace, worktree, file/path, permission/attention state.

Oracle split: Electron Bred is the strict behavior/UX oracle for **text editing,
keymaps, commands and modes** only. For **Code buffers**, opencode API/DB/events
are the behavioral source of truth; Electron `ext/code` and
`test/code-events.mjs`/`test/fake-oc.mjs` are references for event translation
and useful UX, **not a parity/UI contract** — native Code UX should be free to
improve, keeping event/state semantics where they matter and not treating
Electron's Code layout as a requirement. For **Dir**, filesystem/worktree
behavior is truth and Electron Dir is a UX reference, **not bug-for-bug
parity**. Electron Bred is not the native object-model blueprint. Dir shares
rows/cells/hit-region/action machinery with agent panels/tool blocks/diffs.

M3-T6 includes Dir in the model and a minimal Dir acceptance scenario: list a
workspace/worktree, move/select, open a file in same pane or split, navigate
back/up, reflect file changes; sorting/file ops/git status may follow later.
M4-T1 combined dogfood gate includes minimal **Code → file/diff →
edit/search/save → return** and **Dir → open → edit**; Dir is not deferred to
M5. No large planning detour — a short surface-inventory/domain-model pass
before M4 is enough.

### D20 — M5 surface-expansion defaults (2026-12-20)

Reversible defaults accepted while expanding surfaces from M4 dogfood gaps; one
service, one window model, one protocol, canonical v0 contracts/oracle fixtures
unchanged (D19 authority split unchanged).

- **Live Dir watcher (M5-T1):** service-side polling in the serialized loop (one
  ticker goroutine only signals; no external watcher dep), default 300 ms,
  `--dir-watch-interval MS` (`0` disables; v0/pool reject; warm uses default).
  Scans open Dir views' subtree signature (names/kinds/sizes/modes/mtimes/
  symlink targets, no symlink following); one coalesced update per changed tick
  (`seq++` once, audit `source:"dir-watch"`, `actor:"watcher"`), preserves
  sort/filter/marks/selection by path (clamped), bumps revision and sets
  `invalidation.mode:"watch"` (explicit refresh/reveal stay `"refresh"`).
  Capability `dir-watch`; lifecycle `dir_watch:{enabled,interval_ms,watched}`.
- **Dir ops/navigation (M5-T1):** edit-role `dir` actions create/mkdir/rename/
  delete/copy/mark/clear-marks/reveal with `base_seq`, no mutation/seq on error,
  workspace confinement incl symlink/parent realpath and root/`.`/`..`/NUL
  rejection, structured `invalid_path`/`already_exists`/`not_found`/
  `not_empty`. `reveal` paths are workspace-relative; file reveals parent+entry,
  dir reveals the dir (parent row selected) and pushes history.
- **Code attention/diff (M5-T2):** deterministic `domain.attention` order across
  external views (permissions → questions → tool-error parts → reattach error)
  with additive `title`/`row_id`. `attention` op (edit role; `next`/`prev`/
  `focus` mutate focus/seq/publish; `list` non-mutating; `no_attention`/
  `attention_not_found`). Envelope request `id` shares the JSON key with a
  target `id`; use `attention_id` for exact attention-id selection (`id` only
  matches when it matches an entry, else falls through to `kind`/index).
  Unified-diff `@@` hunks yield per-line new-file `line` + per-diff-row
  `open-file` actions; tool parts carry `additions`/`deletions`/`hunks`; surface
  `open-file` prefers the last non-error path-bearing tool part. `open-file
  create:true` creates a missing workspace file (`O_EXCL` 0644, parent must
  exist and resolve inside work root, `created` flag, no write on conflict/
  invalid).
- **Host cockpit (M5-T3, pure service client):** transient prompt is window UI
  only, never context state; native service-mode keymap (`C-x g/h` attention,
  `C-x d` reveal Dir, `C-x 2/3/o/b/[/]/p/v/i`, `C-x C-f` host prompt when not
  editable while editable keeps core apply path, Dir `j/k/Enter/Backspace/r/
  Space/u/c/m/R/C/x`, Code `j/k/Enter/y/a/n/Esc`); script commands `attention`,
  Dir ops/marks/reveal, `open-file-new`, `code-answer`, `code-cancel-question`;
  additive logs preserve M4 lines; pointer Dir row select.
- **Gate/blocker (M5-T4/T5):** `logic-go/test.sh` 16 stages (adds `dir-check.mjs`,
  `code-ux-check.mjs`), host `test-headless.sh` M5 sections, `m5/`
  fixture/perf/check/workflow/preflight/blockers. M5-T5 (real Docker/Podman
  container orchestration + provider-backed live tool/diff) is blocked in this
  container (no runtime/socket; no provider creds for isolated `opencode
  serve`); local real opencode v2.4.4 serve + fixture/mock cover adapter
  semantics with host checklist in `m5/blockers.md`.

### D21 — Windowed view protocol v2 (approved 2026-12-20)

Ratify the additive negotiated windowed protocol implemented in M7-T16:
`hello` opts into `view-window-v1` / `view-only-events` / `view-range` and
`view_schema:2`; active pane tabs carry bounded viewport windows
(viewport + 4 overscan, caps 256 lines / 4 KiB line / 256 KiB snapshot) and
inactive tabs carry metadata only; view-only subscribers omit eager canonical
`state`/`frame`; explicit canonical `state`/`frame`/`.trace` remain
byte-identical; legacy v1 stays the default for existing clients. Host
consumption (M7-T22) is opt-in and falls back to legacy v1 when negotiation
fails. Measured 1 MiB open: ~9.7 KiB / 1–3 ms vs 3.5 MiB / 85 ms legacy;
10 MiB stress ~9.5 KiB.

### D22 — Tree-sitter vendoring, build budget, and syntax priority/colors (approved 2026-12-20)

- **Vendor:** approve the pinned MIT tree-sitter runtime v0.27.3 plus Go
  v0.25.0, JSON v0.24.8, and C v0.24.2 grammars (6.97 MB, 110 files,
  `NOTICE.md` + `SHA256SUMS`, offline-buildable). Initial grammar set is
  Go/JSON/C; add JS/Python later only after measuring parser size/build cost;
  TS/Bash/Markdown deferred. M7-T18 must use lazy/worker parsing with windowed
  range, timeouts/cancellation, caps, and lexical/plain fallback; never parse a
  large file synchronously for first frame (10 MB full parse ~1.75–2.25 s /
  ~442 MB RSS).
- **Build budget:** allow a separate cached parser library whose clean/first
  build may exceed the 2 s host budget (measured ~6.1 s clean `-O2`);
  incremental host builds remain ≤2 s wall / ≤4 s CPU, and D12
  startup/warm/restore budgets are unchanged.
- **Colors/priority:** use the M7-T25 Solarized 14-class token palette
  (dark/light contrast ≥3.5:1, pairwise distance ≥20, comment italic); keep the
  existing theme-mapped classic green/red diff treatment; confirm host pixels
  in the M7-T18 acceptance gate.

### D23 — Large-file policy (approved 2026-12-20)

Open/save remains uncapped. Restore is capped at 16 MiB, enforced symmetrically
on load and `restore-save`, so larger files can be opened/edited through
windowed view but are not restored automatically. Undo/redo keeps a 16 MiB
per-buffer byte budget in addition to depth 256, dropping oldest snapshots
(newest always kept).

### D24 — Owner dogfood feedback wave (2026-12-22)

Owner feedback from live trich use, recorded as direction; direct fixes
and the owner-feedback wave implemented it. Keep one window/context, one
protocol, and canonical contracts unchanged:
- Tabs belong to the **window/area** like Electron Bred, not to individual
  panes; there is one tab bar per area at the top of the content, hidden when
  there are 0 tabs. Each tab owns its split layout; `C-o`/split duplicates the
  current buffer/view into the new pane without changing the source pane/tab.
  Card 034.
- New Dir buffers select the first entity (not synthetic parent row) on
  creation. Nested/inline prompts (goto-line band, y/n confirmation) render
  only in the pane, not duplicated in the top bar. Visible prompt labels are
  human-readable (no `Host prompt [kind]` debug prefix; logs keep kind).
  Goto-line centers the target with context like Trich `reveal=2`. Fixed
  directly.
- About (`C-h a`) paths are clickable links; show PID and Trich version (derive
  from the Trich package version, increment periodically). Card 035.
- While a key sequence prefix is being typed, show it in the top bar and clear
  it as soon as the sequence resolves. Card 036.
- Dir `/` and safe absolute directory browsing must work (not blank); keep
  workspace file mutations confined. Card 037.
- Man pages render with Trich-style theme colors/emphasis spans, not a uniformly
  bold page (Trich removed bold in favor of color emphasis). Card 038.
- Y/n confirmations include Trich's Cancel choice (`c`, pointer, arrow/Tab
  cycle) alongside Yes/No, with Cancel aborting without choice. Direct fix.
- Top-bar echo messages are shown bare (no `echo: ` prefix); a successful
  dabbrev completion clears any previous echo so stale messages do not linger.
  Direct fix.
- The Assist titlebar icon sits next to restart and toggles the sidebar; a
  Trich-style spacer aligns the Assist/restart group with the main pane's right
  edge (left side of the Assist sidebar) when the sidebar is open. Direct fix.
- VC/Git integration is missing (`C-x v =` diff/status/log and related
  commands/worktree state). Card 039.
- Assist sidebar lacks VC branch/hash context and the bottom `Dir` line is
  reportedly missing in live use; audit/fix across modes and add branch state
  via the VC snapshot. Card 040.

### D25 — Trich-style per-buffer Code containers are the default Code path (owner direction, 2026-12-22)

Code buffers run one opencode container per Code buffer (M8-T1/T9/T10/T12,
`66abec418`): the workspace is mounted rw plus only the selected candidate
dirs (builtins + `code.mounts.extra`, each with `ro`/`value` metadata), with a
private data dir and read-only auth/config/agents; containers outlive the host
window and restore resumes/reattaches by container/mount refs. This follows
D5/D6 (per-instance isolation; agents are Docker-contained and reach only
their own instance).

The older static `--opencode-url`/fixture adapter remains an explicit
manual/test fallback, not the daily Code path. Backend/tooling landed in M8;
the default path (merged `f43c8e240`) wires the launcher/service supervisor
discovery, carries Trich starting-mount defaults through `code-mounts`, and
adds the host `code-new` mount checklist so the container path is what plain
`./bin/trich` uses.

### D26 — Built-in `top` process monitor contract (approved 2026-12-22)

`top` is a normal command in every trich context/profile that opens or focuses
a singleton read-only `processes` surface (normal tab, optional split); a
durable monitor is simply a normal profile with `top` open, its per-context
service owning the sampler (D17), with no monitor mode/daemon or shared
cross-trich source. v1 reads host `/proc` only (`--proc-root` default `/proc`,
`--proc-tick-ms` default 1000); no process actions before an explicit owner
decision for todo 063. Sampling runs off the serialized loop only while a
processes view exists, never advances context `seq` or editor `base_seq`, and
uses per-view revisions/additive coalesced `processes-update` events.
Host-wide process data is host-window-only by default (server-enforced
`processes` capability; distinct host token on socket, explicit
`--processes-access=socket` opt-in, `off` to disable; read-only denied;
per-connection redaction). Never read `/proc/<pid>/environ`; cmdline is off by
default with a redaction/truncation rule if later enabled; no process rows,
command lines, or tokens in restore, canonical snapshots/traces, logs, or
bench artifacts. Fixtures and deterministic manual ticks are normative per
`logic-go/PROCESSES.md` (todo 058).

### D27 — Layered symbol navigation contract and multi-root workspace (approved 2026-12-22)

Adopt `logic-go/SYMBOLS.md` (todo 065) as the normative symbol
navigation contract, using the owner-approved hybrid D with pragmatic staging:

- One provider-neutral layered resolver: LSP > live syntactic index >
  TAGS/tags import > bounded textual/heuristic fallback. Candidates are
  ranked/deduped deterministically with provider provenance/confidence;
  ambiguous results are returned ranked instead of silently opening the first
  match. Existing `goto-definition` stays backward compatible for unambiguous
  single-target callers/scripts and maps to `definition` + open.
- Add edit-role query ops `symbol-at-point`, `definition`, `references`,
  `workspace-symbol`, and `symbol-cancel`: async off the serialized loop,
  revision/cancel aware, no `seq` bump or events for pure queries; opening via
  `definition`/`goto-definition` bumps `seq` once. Host picker: `A-g d`
  unchanged, `workspace symbols` (`A-g s`), `find references` (`A-g r`).
- Reuse profile `roots` as multi-root workspace roots for indexing, tag
  loading, imports/includes, confinement, buffers, save/restore, and logs.
  Paths stay safe work-root-relative (`../gvm-libs/...`) with no
  absolute-path leaks; duplicate names across roots remain distinct candidates
  and rank by imports/includes, scope, same/origin root, definition-vs-
  declaration, and proximity. Ship the gvmd+gvm-libs duplicate-symbol/import
  fixture and bidirectional jump scenario.
- v1 live index is a pure-Go stdlib scanner/indexer (`CGO_ENABLED=0`
  unchanged) prioritizing C (gvmd/gvm-libs), then Go, JS/TS best-effort, and
  Python; tags/fallback cover remaining languages. Changing `CGO_ENABLED`,
  linking C syntax code into logic-go, or adding a helper process reusing
  `syntax/` requires explicit lead/owner approval; any `syntax/` additions
  stay additive and preserve D22 acceptance/SHA/build gates.
- LSP is an opt-in host-window-authorized provider only: configured/
  allowlisted servers, no implicit PATH discovery, default-deny for
  agent/container clients (base symbol queries still work via lower tiers),
  bounded env/cwd/active-root confinement, lazy spawn, timeout/crash fallback,
  process-group cleanup, no secrets/query/absolute-path logs; existing
  default-deny `inject lsp` capability remains unchanged.
- Staged delivery: 066 cached async multi-root tags provider + picker;
  067 pure-Go live index/references/workspace-symbol/cache; 068 host/agent UX,
  jump history, and gvmd+gvm-libs recipe; 069 opt-in LSP; 070 polish/bench/
  omnisearch handoff. No new runtime dependency is required for basic
  navigation.

## Code retry status and network-change container staleness

- Provider retry events are transient UI status (`external.retry_attempt` /
  `retry_message`, rendered as one `🔁 retry N: reason` status line), not
  permanent transcript parts; real work/idle/interrupt clears them.
- Docker containers bake `/etc/resolv.conf` at start, so a host network change
  (suspend/resume, Wi-Fi/VPN switch) can leave a Code container retrying
  unreachable DNS for up to opencode's 1-hour window. The service watches host
  network identity (non-container interfaces, persisted runtime fingerprint),
  marks container-backed views `net_stale` with an interrupt hint, and on the
  next `code-prompt`/`code-steer` (or `code-interrupt`) restarts the container
  fresh from its saved supervisor spec (`trich-opencode restart`) while
  preserving the data/session store, then reattaches and sends queued prompts.

## Editable occurrence highlighting

- Editable occurrence highlighting matches Bred's CodeMirror
  `highlightSelectionMatches` defaults (`core.highlight.occurrences.enabled`
  true, `wordAroundCursor` true, `wholeWords` false) with visible-window
  literal matching, max 100 matches, selection-overlap skipping, and
  `diff_add_bg` as the Bred `--clr-fill-aux` Solarized-equivalent background.
  Options are in the shared option schema/manifests; `highlight occurrences`
  toggles the profile option and `buffer highlight occurrences` toggles a
  window-only per-view override. Per-row scene hashes include occurrence spans
  so partial/full redraws stay identical.

## New Code session keybinding (2026-12-29)

- Superseded in part on 2026-12-30: the new-session key is now uppercase
  `N` in Code, Code Sessions, and Code Overview; lowercase `n` no longer opens
  `code-new` in Code or Code Sessions (it remains row-down navigation in Code
  Overview). See "New Code session key N" below.
- `new code session` is a Code-buffer-only command (and Code Sessions/Code
  Overview key) that opens the `code-new` prompt for an additional session in
  the focused Code buffer's directory.
- The 2026-12-29 removal notes were superseded on 2026-12-30: uppercase `N`
  now starts a new Code session (Code, Code Sessions, Code Overview), `C-x n`
  is attention next, and lowercase `n` no longer starts a new session in Code
  or Code Sessions. `command run new code session` remains a context mismatch
  outside Code buffers; permission reject remains available via
  `permission reject` / permission row action. Fresh `code` remains the global
  path to create/focus the first Code buffer and show its mount checklist;
  script hook `code-new [title...]` remains available for automation.

## Persistent multi-instance New Code Session buffers (2026-12-29)

Owner direction: New Code Session must be a normal buffer everywhere, not a
host overlay. Implemented as a multi-instance service builtin surface
`code-new` (title `New Code Session`) rendered/edited inside its pane like
Search/Dir:

- Each draft is a live service view in the shared ring/layout/restore and
  Buffers list (`kind=builtin mode=New Code`), bound to its target
  directory/current_dir; multiple drafts coexist (for example one per dir).
  Every `code`/`N`/command/script New Code Session invocation creates a fresh
  separate draft buffer (never reuses/overwrites another draft, including in
  the same directory). Inactive panes render their own draft state from the
  service entry; focusing/switching panes reloads that draft without losing
  content or sharing state with another code-new buffer.
- Bounded draft state (`draft`, `draft_cursor`, selected mount paths
  `mounts`/`mounts_set`, `focus`, `mount_cursor`, `mount_scroll`,
  `initial_prompt`, per-draft `agent`, `thinking`, `provider`, `model`,
  `variant`) lives on the service builtin record via additive
  `builtin action:"update"` and is persisted in restore v1 (`restoreBuiltin`
  fields). Mount selections are revalidated against live `code-mounts`
  candidates on restore; no candidate list/secrets are persisted or logged.
  The draft's pane modeline title is its home-short directory with the
  robot/agent icon, plus agent/thinking controls on the right (agent opens the
  agent picker; thinking cycles mid/full/zen, new drafts start in mid, and the
  chosen mode applies on create). The draft
  prompt and regular Code prompt panels show the model that will be used
  right-aligned with a Bred-style `↵` enter icon; the icon has a pointer hover
  cursor and clicking it submits that prompt/draft. Clicking the model label in
  either prompt opens the Bred-style provider→model→variant picker: for a
  regular Code prompt it switches that session (preserving the open prompt text
  across picker submit/cancel), and for a New Code Session draft it updates the
  draft's stored model/provider/variant (used by create and persisted in
  restore). The assistant model+variant label under a transcript message is
  also clickable (hand cursor, consumed before row selection) and opens that
  same picker targeting the clicked Code view/session; the hit test is scoped
  to metadata rows so ordinary transcript rows never open it, timestamp clicks
  stay date-hover/select-only, and `code-subagent`/subagent-lane labels remain
  non-clickable. Coverage: `host-wayland/tests/248-code-msg-model-click.sh`
  plus updated `203-code-tooltip-meta.sh` pointer cursor assertions.
- `C-g`/Escape never discard the draft or close the buffer; they only cancel
  transient sub-state (e.g. mount focus back to title, active region clear).
  Explicit `C-x k`/`close-buffer` or a successful submit removes that draft.
- Successful `code-session create` consumes only the submitted New Code
  Session buffer (and focuses the new Code view); failed create keeps the
  draft/mount state intact. Script `code-new [title...]` remains the
  title-only automation hook; `code-mounts cancel` is an explicit script
  discard.
- Coverage: `logic-go/code_new_test.go`,
  `host-wayland/tests/243-code-new-buffer.sh` (multi-draft switch/C-g/
  Escape/Buffers/restore/submit-consume) plus updated 061/101/111/129.

## Bred-style Code question handling (2026-12-29)

- A pending Code question is shown inline in the focused Code pane as a
  Bred-style block (`▣ Questions`, field header/question, option radio/checkbox
  rows, custom `> Your answer...` input, `[a]nswer  [s]kip` actions) using
  host/window-local selection and custom-text state; it is never persisted and
  logs carry counts/indices only.
- Clicking options toggles single/multiple selection, clicking the custom row
  focuses a shared editor-backed input with the regular editing bindings
  (word motion, kill/yank, line/char motion, etc.), key `a` (or Enter while
  editing custom / the Answer action) submits selected option values plus
  custom text through the existing `code-question` answer payload, and
  `s`/Escape/`C-g`/Skip cancel it.
- Question blocks (active and settled) are ordinary transcript rows rendered
  through the service view, so scrolling moves them with all other messages
  instead of pinning them over the content. Settled records become transcript
  parts at their settlement position, so later messages append below them. Cancelled/skipped/answered
  questions remain as disabled record blocks with a Bred-style status header
  (`▣ Questions (cancelled)` / `(skipped)` / `(answered)`); settled records
  live in the service transcript state and host/window-local selection and
  custom text stay transient and are never persisted. The legacy typed
  `question-answer` prompt remains available via `command run answer question`
  and script hooks for compatibility.

## Code error transcript ordering and reattach recovery (2026-12-29)

- External Code errors (execution failure, step failure, container/prompt
  failure, reattach timeout/unavailable) are chronological transcript error
  parts (`Error: ...`), not a permanently pinned tail row. Later messages
  append below them, matching settled question records.
- The transient `external.error`/`reattach:"error"` state and its domain
  attention entry clear when the session proves reachable again: a late
  `__reattach.done`/`__reattach.live`, accepted prompt, busy/execution-start
  event, or any real transcript part activity. The historical error part stays
  in the transcript above subsequent messages; unreachable sessions remain in
  error/attention until such recovery.
- Error attention `row_id` points at the active transcript error part
  (`part:<id>`), so attention focus/selection lands on the visible row.

## Native buffer comparison contract (GAP-02, 2026-12-29)

Additive native equivalent of Bred `js/compare.mjs` without porting JS modes or
mutating source buffers:

- Service `compare` op (edit role; `open`/`goto`) computes a bounded Myers line
  diff (context 3, jsdiff-compatible unified two-file patch format, including
  separator/headers/hunk headers and `\ No newline at end of file`) and opens a
  read-only `kind:"compare"`/`surface:"compare"` view titled
  `Compare: <nameA> ↔ <nameB>` with modes metadata `[patch,view,equal,compare]`.
  Identical texts return `identical:true` + `Compare: buffers are identical`
  with no view/seq mutation; non-text/missing/oversized inputs return structured
  no-mutation errors. Source buffers are never mutated (text/undo/modified);
  `goto` maps patch rows to A/B source lines via hunk headers and navigates the
  source view/point (active pane) or next pane/horizontal split (`other:true`,
  matching Bred `Pane.nextOrSplit`). Compare views support normal layout/ring/
  close/view-range/scroll lifecycle and read-only `view-point`; restore stores
  only source buffer names and rebuilds diff lines on load. Hello advertises
  `compare` capability and `surface_kinds` compare before processes except the
  legacy processes-only negotiation (fixture byte-identical). Inputs/diff are
  bounded (2 MiB/source, 20000 lines/source, Myers edit cap, 4000 rows, 512-byte
  rows, 256 KiB output, 512 hunks) with deterministic refusal/truncation.
- Host commands `compare buffers`, `compare goto` (`e`/Enter), `compare goto
  other pane` (`o`) reuse the pane-local Buffers builtin as the compare picker
  (title/filter/selection/cancel), render compare views read-only with diff
  highlighting/cursor, track window-only per-view cursor state, and expose
  bounded `host_compare` logs/script hooks without content/token leaks.
- Coverage: `logic-go/compare_test.go` and
  `host-wayland/tests/236-compare-buffers.sh`.

## Native persistent interactive Shell buffer (GAP-03 shell half, 2026-12-29)

Additive native equivalent of Bred `js/shell.mjs` persistent Shell buffer
without JS evaluation (`js` eval remains a separate REMOVED gap) and without
disturbing one-shot `shell-run`/compile/runline/scib output views:

- Service edit-role ops `shell-open`/`shell-input` (plus existing
  `shell-interrupt`/`close-buffer`/`shell-run rerun` semantics) own one
  singleton interactive transient `output`/`shell` view titled `Shell`
  (`output.interactive:true`) with a persistent filtered-env `/bin/sh`
  process per context. Transcript/prompt (`$ `), streaming output with the
  existing 64 KiB cap/truncation marker, work-root-relative confined cwd,
  process `running` vs per-command `busy`/`command_exit_code`, live-only
  128-entry history, SIGINT-to-descendants keep-shell-alive interrupt, and
  process-group close/shutdown cleanup. Restore persists only the safe
  `interactive:true` marker; command/output/history/secrets never persist;
  canonical `.state`/`.frame` remain editor-core-only.
- Host commands `shell` (open/reuse), `shell run`, `shell previous`,
  `shell next`, `shell clear`; Shell keys Enter, Up/Down/A-p/A-n history, `g`
  rerun after exit/self-insert while running, existing `shell interrupt` and
  `C-x k` close; script hooks `shell open|input|history|clear|interrupt|rerun|
  status|wait-idle`. Bred `js/shell.mjs` has no default key binding for
  `shell` (`Cmd.add` only), so native leaves `shell` unbound rather than
  inventing `C-c C-s`.
- Coverage: `logic-go/interactive_shell_test.go`, `logic-go/shell-check.mjs`
  interactive section, `host-wayland/tests/239-shell-interactive.sh`.

## Built-in pane title/modeline rule (owner feedback 2026-12-29, repeated 2026-12-30)

- A built-in/special/buffer view has a single visible title/status source: the
  pane modeline label. Never draw a duplicate title/header row as content row 0
  when the pane modeline is already visible.
- Owner flagged this again on `C-h B` (2026-12-30): its duplicate `Key Bindings`
  content heading was removed; only body metadata (with the buffer name
  emphasized on the `Buffer:` line) and the column header remain above the
  scrolling rows. This rule is also recorded in root `AGENTS.md` so new built-in
  work checks it up front.
- Move whatever info the content title added into the modeline label, and start
  content at row 0 (footer-only chrome remains at the bottom). This applies to
  all VC view actions/modes: `equal` (worktree/branch), `diff`, `show`,
  `status`, `log`/`log one-line`, `annotate`, `branch`, `stash`, `hub`, `prs`,
  text details/JSON, loading, non-git/error, and timed-out/cancelled states.
- VC modeline label is `host_vc_modeline_label()` = the prior
  `host_vc_status_clean(..., include_target=1)` text (action/scope/branch/
  repo counts/hunk index/lines range/truncated/error/loading). Content body
  starts immediately below the modeline, with the existing concise footer row
  reserved only on tall panes.
- Geometry, pointer hit-testing, scrollbar/page rows, partial-redraw scene
  hashes (including the modeline row label), and tests must all account for the
  removed title row. Regression coverage: `host-wayland/tests/138-vc.sh`
  asserts VC modeline labels and that content row 0 is body/no-hunk (no
  `region=header`), plus 144/146/234/235 modeline label checks.

## Native Cuts multi-line rendering and block clicks (GAP-09 UI follow-up, 2026-12-29)

- Host Cuts overlay renders each shared kill-ring cut as a bounded Bred-like
  block: one top padding row (`padding-top` equivalent), preserved newlines,
  8-column tab stops and empty lines, monospace text, `text_primary` /
  selected `text_emph` on `selection_bg`, and a 2px `status_bg` (`--clr-fill`)
  bottom separator. Bounds are 32 cuts x 12 display lines x 192 bytes/line
  from at most 2048 scanned preview bytes; line/line-count/source truncation
  ends with a visible ellipsis (or a final ellipsis-only line). List scrolling
  is in visual block rows (scrollbar metrics follow block heights); every
  visible padding/text row maps to its cut index for pointer click, excluding
  scrollbar geometry and adjacent panes/splits. Selection/logs remain
  content-free (`cuts_item_lines` logs only line counts); insert still uses
  the service/core kill ring index so full multi-line/tabbed text is inserted
  exactly once without mutating the ring. Coverage: `238-cuts-list.sh` and
  `host_unit_tests.c` `test_cuts_helpers`.

## Native line sorting commands (GAP-06, 2026-12-29)

Additive native equivalent of Bred `sort buffer lines` (`Backend.sortLines`) and
`sort lines` (`Backend.sortRegion`) without locale-sensitive JS collation:

- Service/core commands `sort buffer lines` and `sort lines` (`apply` command
  events, edit role; host registry/A-x/command list/script hooks
  `sort-buffer-lines`/`sort-lines`, unbound keys matching Bred). Whole-buffer
  sorting sorts every logical line, preserves trailing-newline state and
  internal empty/duplicate lines, and uses stable ascending bytewise
  UTF-8/code-point order (the existing native deterministic ordering
  convention; intentionally not locale-dependent `String.localeCompare`).
- `sort lines` sorts the exact `mark`..`point` slice (mark orientation
  normalized; partial first/last lines are not expanded) and falls back to
  whole-buffer sort when there is no mark or `mark == point` (Bred empty-region
  fallback). Region sorting also preserves trailing-newline state and empty
  lines (unlike Bred's raw split where a region-ending newline becomes an empty
  first line); CRLF terminators stay with their lines and compare by line
  content without CR.
- Point and mark map with their line identity through the reorder and clamp to
  the new range; text changes are one undoable edit with `replace`
  effect/diffs and modified flag. No-op (already sorted/empty/single line)
  pushes no undo and leaves modified/point/mark unchanged; >16 MiB fails closed;
  read-only role is `capability_denied`, focused Code/Dir/read-only surfaces
  reject with `read_only_view` and no `seq` bump.
- Coverage: `logic-go/sortlines_test.go`, C/Go parity
  `scenarios/examples/sort-lines.scn` (stages 4/19), host
  `host-wayland/tests/242-sort-lines.sh`.

## Native overwrite mode (GAP-07, 2026-12-29)

Bred `toggle overwrite` / `Insert` parity for native editable buffers without a
separate UI indicator (CodeMirror-style insert/overwrite mode):

- State is a **per-buffer transient `overwrite` flag** on the native
  `Buffer` (Go and C slice). This matches the core's buffer-centric editing
  model and keeps Go/C parity; in the service, editable panes showing the same
  buffer share its mode (splits), while switching to another buffer keeps that
  buffer's own transient flag and newly opened/restored buffers start in insert
  mode. The flag is never written to canonical v0 `.state`/`.frame`/`.trace`,
  service restore files, or undo/redo snapshots; save leaves it active.
- `toggle overwrite` is an editable-only command/key (`Insert`) that flips the
  active editable buffer's flag, reports an `overwrite-mode` effect and
  `buffer.<name>.overwrite` diff, and touches no text/point/mark/undo/modified.
  Host registry/`host_editable_bindings[]` expose it via `Insert`, A-x/command
  list/profile/script hooks (`toggle-overwrite`), and describe-key (editable
  mode only). Core host editable-only command dispatch accepts `HOST_SURF_CORE`
  while preserving `modes=editable` metadata. Non-editable Dir/Code/surfaces
  reject with no mutation/seq bump; read-only roles are denied.
- Typing behavior: in overwrite mode active selections are replaced; normal insert mode
  keeps its historical insert-at-point behavior. Each typed UTF-8 code point replaces one logical character at point
  (using the native `utf8NextPos` rune-step semantics, so tabs and multi-byte
  characters count as one character); at EOL/EOF (including before a CRLF
  terminator) characters fall back to insertion so line breaks are never
  overwritten. Newline characters/Enter/C-j still insert newline/auto-indent
  and replace selections. `type` events and paste/yank text apply the same
  per-character rule (multi-character input consumes accordingly and inserts
  the remainder at EOL), with one undo snapshot per event and `replace`
  effects/diffs; overwriting a character with itself is a text no-op (no undo,
  modified unchanged, point advances). Mode itself is not undone.
- View metadata is additive/omitted when false: service `view.buffer.overwrite`,
  `view.overwrite`, and editable surface `overwrite` fields plus safe
  `service_view`/`service_surface` `overwrite=` log fields and core
  `core_overwrite` toggle logs (never content/token data).
- Coverage: `logic-go/overwrite_test.go`, C/Go parity
  `scenarios/examples/overwrite-mode.scn` (stages 4/19), and host
  `host-wayland/tests/243-overwrite-mode.sh`.

## Global init symlink allowed (owner config repo, 2026-12-29)

- The optional global init file `${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json`
  may be a symlink (for example into `~/src/sync/init.json`). The launcher/JS
  loader resolves the link and applies the same target checks as a regular
  file: regular non-symlink target, current-user owned, no group/other write
  bits, 1 MiB/parse/schema limits. The `trich` parent directory still must be
  current-user owned, non-symlink, and `0700`.
- Dangling, looping, non-regular, wrong-owner, or writable symlink targets keep
  the existing `unsafe` + `global_init_invalid` warning/exit behavior before
  side effects. Profile `init.json` remains non-symlink-only. Go
  `evaluateGlobalInit` and JS `trich-init.mjs` stay in parity; coverage is in
  `global_init_test.go` and `bin/trich-profile-config-check.sh`.

## Profile mounts refresh without service restart (2026-12-29)

- `code.mounts.extra` supplies per-profile candidate/default mounts for new
  Code buffers; each Code container still has its own explicit selected mount
  list. The launcher refreshes the stable managed file
  `RUNTIME/opencode-mounts-extra.json` (including an empty `[]` file when no
  mounts are configured) before host attach on every launch, including live
  service reuse.
- The service passes that file path to the mount helper on each
  candidates/ensure call instead of pinning content at startup, so mount edits
  apply to new Code buffers without a restart; existing buffers keep their
  already-selected mounts. The previous `--opencode-mounts-extra` reuse
  mismatch/restart block is removed. Coverage: `bin/trich-profile-mounts-check.sh`.

## Code prompt reserves transcript rows (2026-12-29)

The active Code prompt/steer panel is laid out as real rows at the bottom of
its pane instead of being painted over the transcript. The host sends a
window-owned, transient additive `view-inset` (`pane?`, `rows` 0..1000) to the
service; the service subtracts it from the effective table viewport for
scroll clamping, follow-bottom, reveal, and windowed-v2 ranges, while raw
`viewport.rows`/`content_rows` stay unchanged and `viewport.bottom_inset` is
emitted only when non-zero. It never bumps `seq`, mutates content, or enters
restore/logs; closing the prompt or detaching clears it, preserving a
scrolled-up top line and keeping a bottom-follow pin on the newest message.
Short transcripts still float the prompt directly under the content.

## Code buffer option defaults vs per-buffer selection (2026-12-29)

- Bred declares build/code option defaults (`code.agent`, `code.provider.agent`,
  `code.model.agent`, `code.variant.agent`) and keeps buffer picker changes in
  per-buffer state. Trich now matches that split: switching agent/model or
  cycling thinking in an existing Code buffer changes only that focused
  session/per-view state and never writes host defaults or options. New Code
  buffers/sessions/drafts (including in the same directory) seed from the
  effective options `code.provider.agent`, `code.model.agent`,
  `code.variant.agent`, `code.agent` (default `planner`), and `code.thinking`
  (new enum `mid|full|zen`, default `mid`); hosts without configured code
  options still send exactly `agent:"planner"` and no model fields.
- Easy global default changes: commands `set global code model` /
  `set global code agent` open the adapter catalog picker and save the
  provider/model/variant or agent to the global opt layer; `toggle global code
  thinking` cycles `code.thinking`. The Options overlay target layer (`A-x
  options global`/`profile`) can also activate `code.provider.agent`,
  `code.model.agent`, `code.variant.agent`, and `code.agent` rows through the
  same pickers and toggles `code.thinking`; saved changes apply live to new
  buffers and persist via the existing `option_changes` bridge. Shadowing by
  profile/init layers follows normal precedence.
- Coverage: `host-wayland/tests/103-code-config.sh`,
  `host-wayland/tests/165-code-profile-defaults.sh`,
  `host-wayland/tests/216-code-thinking-per-buffer.sh`,
  `host-wayland/tests/249-code-default-options.sh`, and option-schema parity
  checks.
- Generic string-option editing in the Options overlay (2026-12-29): Enter or
  pointer click on a plain `str` row opens a prefilled `option-edit` prompt
  panel; Enter writes the typed value into the target scope layer through the
  same validation/pending/`option_changes` path, Escape/`C-g` cancels without
  mutation, and `e` edits the selected non-sensitive string row directly even
  when Enter is a catalog picker or enum cycle. Sensitive option rows refuse
  editing with `reason=sensitive`, open no prompt, and never log values. Logs
  add `options_edit action=open|submit` with name/scope/`value_len` only.
  Coverage: `host-wayland/tests/250-option-string-edit.sh`.

## Attention means waiting on the user (2026-12-29)

- `domain.attention` is the cross-session "waiting on you" queue, not an
  event/error log. Entries: pending `permission`, pending `question`, stopped
  `tool-error`, `error`/reattach error, and `ready` (main-session turn ended and
  waiting for review/next prompt). Normal agent responses and questions are
  both turn/mid-turn waits; agent replies are not a separate attention kind.
- A `tool-error` entry is emitted only when the agent actually stopped there:
  the latest work part at a main-session turn end is an unrecovered failed tool
  call. Failures while the agent is still working, recovered failures, and
  historical failed tool rows stay red transcript rows without attention.
  `execution.failed`/reattach errors remain the `error` entry (no duplicate
  tool-error). Subagent `done` does not emit `ready`; subagent
  permission/question/error can still surface.
- Turn-end waiting is explicit live/replay state (set on busy/running -> idle/
  done, cleared on busy, prompt/steer, interrupt, or error). Initial/untouched
  or merely restored idle sessions do not become ready without a completed
  turn transition. Focusing/selecting a session clears only a plain `ready`
  turn-end item (the user saw the response and may be happy for now); pending
  permission/question, stopped tool-error, and error items stay until acted on
  or recovered.
- Host attention-buffer activation sends the stable `view|row_id` (or
  `view|id`) `attention_id` instead of a list index, so a shifting queue cannot
  focus the wrong item; it omits `base_seq` so live Code stream/background seq
  bumps cannot turn valid row activation into conflict no-ops—a still-valid
  item focuses against the newest state, and a vanished item returns
  `attention_not_found` while the live buffer refreshes. Stale/vanished/empty
  clicks yell (`Attention changed; no action taken` / `No pending attention`)
  instead of silently doing nothing.
- The Assist Code `Pending` section is removed rather than duplicating
  permission/question/attention/error lines already surfaced by the top-bar
  attention icon and attention buffer; Code Assist keeps only Main/Subagents/
  Subsessions.
- Renamed the attention overview buffer to **Code Overview** (visible title/
  modeline/header/status; internal builtin surface `attention` unchanged for
  restore/protocol compatibility, alias surface `code-overview`). Canonical
  command `code overview` with default binding `A-g o` (owner-requested
  exception to the no-new-A-g-defaults rule); legacy command `attention show`
  and key `C-x a` remain aliases. Top-bar attention icon executes `code
  overview`. Code Overview rows render the kind column as compact single-cell
  icons in a fixed 2-cell slot (narrow `?`/`!` padded so titles align; `⚑`
  permission, `?` question, `✘` tool-error, `!` error, `✔` ready; unknown
  kinds keep text), one space before the title, and `Code: ` trimmed from
  displayed titles; no trailing `(id)` column is drawn (stable ids remain
  focus/log metadata). Turn-end waiting state persists additively in restore
  (`awaiting`/`awaiting_row_id`/`awaiting_part_id`, safe row IDs only) so saved
  `ready` and stopped `tool-error` items survive restart and history replay;
  restored `ready` still clears on focus, blockers stay until acted on.
- Code Overview adds a below-attention `Sessions` section listing all live
  main sessions in the current context across work dirs (never subagents or
  closed Code Sessions history/catalog rows), sorted most-available first
  (idle, then done/stopped/error, busy/running last; deterministic title/id
  tie-break) with a compact state glyph, trimmed title, and work dir. Selection,
  scrolling, wording and pointer hit-testing walk attention and session rows
  together (skipping the non-selectable heading); Enter/click on a session
  focuses that session with the `code-overview` action (omits `base_seq` too)
  and sends no attention request. An empty attention list now renders blank
  instead of `(no pending attention)`; Enter/click with nothing selectable still
  yells `No pending attention` with no request/ mutation.

## Prompt C-u is the universal argument prefix (2026-12-30)

- Removed prompt-local `C-u` clear everywhere and matched Bred's universal
  argument for all `u`-sensitive Trich editor commands: `C-f`/`C-b`/arrows
  move `u` chars, `A-f`/`A-b` move `u` words, `C-n`/`C-p` move `u` lines
  (preserving goal column), `A-d`/`A-Backspace` delete `u` words as one
  combined kill, self-insert (`x`, `Space`, `/`, `}`) repeats `u`, `C-x Tab`
  indents rigidly by `u` spaces, `C-c ;` uncomments only for `u == 4`,
  `C-space` with `u == 4` pops the saved mark, page-forward/backward repeats
  `u` pages, Bred enable-option commands set disabled for `u == 4` and enabled
  for larger repeats (`enable ruler`, `buffer enable ruler`, `highlight
  occurrences`, `buffer highlight occurrences`; no-u keeps the existing
  toggle), and prompt `C-q` quoted insert repeats `u`. A-x/profile/command
  forms carry the same argument (moves, delete word, page-or-self-insert,
  mark pop, `vc equal` branch for `u != 1`, `vc log` range only for
  `u == 4`, search-files recurse toggle, open-file at-point only for
  `u == 4`); Dir `n`/`p`/arrows/C-n/C-p move `u` rows. Bred-only Ed commands
  not present in Trich (group/syntax/boundary motions, editable `C-q` quoted
  insert) keep prior behavior.
- Bred-style prompt clearing is `C-a` then `C-k` (line start + cut line),
  which already works through the shared prompt editor; inline Buffers filter
  editing now carries a minimal cursor for `C-a`/`C-e`/`C-k` clear plus
  in-place insert/backspace. Script hook `keys <key>...` dispatches tokens
  sequentially for prompt tests.
- Coverage: `251-cu-editor-universal.sh` (editable/prompt universal matrix
  including C-u C-f, word/line/delete/self-insert/comment/indent/page/mark/
  quoted/A-x/Dir), `183-cu-open-file-at-point.sh` (prompt C-u universal/no-clear,
  C-a C-k clear), `139-prompt-editors.sh`, `095-buffers-modehelp.sh`, and
  `250-option-string-edit.sh` (option-edit prompt C-u universal/no-clear).

## Open questions

- Q2: **resolved by D16** — Go logic layer, C slice kept as baseline/reference.
- Q4: Socket exposure mechanism from container (bind-mounted Unix socket path vs
  loopback bridge) and capability token format — M3 design; D17 direction is
  per-context runtime-dir bind mount + per-instance token/roles (finalized in M3-T3).
- Q5: Scope of session restore and how editor restarts reattach to surviving
  opencode/agent containers — M3 design (M3-T5); scope expanded by D18 to
  include Code session/container reattach plus editor buffers/layout and the
  3–4-context isolation/restore gate.

## Code Sessions closed history, reopen, and no auto-import (2026-12-29)

- The host `code-sessions` browser is both the live session switcher and the
  persisted-session history surface (bred parity): live rows come from
  `domain.sessions`; closed per-buffer rows come from a non-secret
  `code-sessions-catalog.json` (schema `trich-code-session-catalog/v1`) kept
  beside the context runtime/restore file. Listing never starts a container or
  server and never stores credentials/transcripts.
- `code-session action:"list"` is read-only and merges live views, running
  adapter `ListSessions` (`GET /session?limit=`), and the catalog; rows carry
  bounded previews, adapter/buffer ids, and `closed`.
- Opening a closed row (`code-session action:"attach"`) restarts the same
  buffer container from the catalog spec (same buffer id/work/mounts/data dir),
  replies pending, and replays the session through the restored HTTP attach
  settle path. Deleting a closed row follows bred's ensure→delete→stop flow
  (temporary container stopped again so a history delete leaks nothing); live
  rows keep the existing adapter delete.
- Automatic stored-session import is removed entirely (including the
  `--opencode-import-limit` flag and discovery/import diagnostics counters):
  stored sessions are never auto-materialized as Code buffers at startup.
  Restore still reattaches open Code buffers; stored/closed sessions are listed
  and opened explicitly from history (`code-session list`/`attach`).

## Owner directions preserved from the retired todo queue

- **Path policy (2026-12-22):** Trich may attempt any requested filesystem
  access; OS permissions, filesystems, container mounts, and the harness decide
  success or structured failure. `--work`/profile roots are defaults/bases, not
  security allow-lists. Isolation for Code agents comes from container mount
  selection (D25), not a second workspace-root check inside Trich. Preserve
  capability/role checks, token/secret redaction, and atomics/no-partial-copy
  behavior.
- **`A-g` key namespace (2026-12-24):** do not add new default `A-g` bindings.
  Existing core `A-g d`/`A-g e`/`A-g h`/`A-g l` stay; new commands should be
  unbound by default (A-x/command run/profile/script) or use a non-`A-g`
  default if a key is required. Owner-requested exception: `A-g o` =
  `code overview` (Code Overview buffer).

## Todo/task-card queue retired (owner decision, 2026-12-29)

- The numbered `todo/` card queue and the older `tasks/` milestone cards are
  retired; the work was complete and the card-by-card workflow is no longer
  used. The files are removed from the working tree and remain available in
  git history. `bin/trich-dev status --check` no longer expects `todo/` or
  `tasks/` cards.
## Code session store-backed history, SQLite reader, and upgrade backups (2026-12-29)

- Trich adopts a small cgo wrapper around system `libsqlite3` (`logic-go/sqlite_store.go`, make/test wrappers use `CGO_ENABLED=1`) instead of Node/`node:sqlite`, pure-Go SQLite modules, or HTTP-only listing: no new Go modules/network, in-process read-only store access, no container/server start to list sessions. `CGO_ENABLED=0` builds still compile via a no-op stub but have no store-backed history.
- Opening Code Sessions (or `code-session list`) scans per-buffer `opencode.db` stores and running static adapters read-only, schema-detects `session_v2`/`session` and message previews, and backfills non-secret catalog entries for uncatalogued closed sessions. Reopening a backfilled per-buffer session reuses its buffer id/data dir and resolves default mount candidates when the old spec was lost.
- Closing a stopped container writes a consistent SQLite online-backup snapshot to `<runtime>/opencode/buffers/<buffer-id>/backups/` (keep newest 3, `0600`) so an opencode upgrade/migration can be rolled back; data dirs remain host bind mounts reused across image upgrades.

## Per-directory Code Sessions views (2026-12-29)

- `code-sessions` is a ByDir builtin keyed by the normalized current directory of the buffer the command is run in (`dir` override accepted by service; title/modeline `Code Sessions: <dir>`, `builtin.dir` + `current_dir`). Same directory focuses/reuses the existing view; another directory creates a new Code Sessions buffer; close/restore preserve per-dir identity.
- The browser (and `code-session list dir:`) shows only sessions whose `domain.sessions.work` matches that directory; rows now carry bounded `work` paths (live external buffer work or catalog/store session directory).
- Code Sessions has the usual view keys `q` bury and `Space` page-down (plus script `page-down`/`page-up`/`next`/`prev`). `N` opens the `code-new` draft inherited at the browser's directory (starting a new Code session there on submit); next is `j`/`Down`/`C-n`, previous `k`/`p`/`Up`/`C-p`.

## Closed history rows inside a live Code buffer (2026-12-29)

- A `-` history row can belong to a per-buffer container that is already open for another session. Attaching such a row no longer returns `session_busy`: the service reuses the live container adapter, fetches/replays that session into a new view (or focuses it if already open), clears the catalog closed flag, and never starts a second container. `-` means the session is not open as a view, not that its buffer container is stopped.

## SQLite for service caches/catalog and in-process mount candidates (2026-12-29)

- With the cgo `libsqlite3` wrapper already linked into both Go binaries, internal mutable service state uses SQLite where whole-file JSON rewriting was slower/wasteful: the per-context symbol index cache is now `<context>.db` with schema/version/provider metadata and one row per source file, flushed by dirty-key upserts/deletes (legacy `.json` caches are discarded); the closed Code session catalog is now `code-sessions-catalog.sqlite` with per-session row upserts/deletes and a one-time read/migration of legacy `code-sessions-catalog.json`. Both keep owned 0600 regular-file checks, no-symlink checks, sidecar-free journaling, bounded transactions, and `CGO_ENABLED=0` compile stubs.
- The service resolves Code mount candidates in-process in Go (matching the frozen `trich-mounts` candidate contract), avoiding a Node helper spawn on Code mounts menus, container create, and restored container attach. The standalone `trich-mounts` CLI is also the Go command (`logic-go/cmd/trich-mounts` via POSIX `bin/trich-mounts` wrapper); `bin/trich-mounts.mjs` remains the pure-function parity reference/oracle.
- Service `ensure`/`resume` now has an in-process Go happy-path fast path for already-running owned healthy per-buffer containers (metadata validation, runtime inspect/labels, port discovery, health check, credential seeding, metadata update) using the default repo supervisor; all create/cleanup/error paths fall back to the Node `trich-opencode` supervisor so full lifecycle behavior stays single-sourced there. This cuts Node startup from the common container reuse/reattach path.
- The Node profile/global JSON store decision is unchanged: `profile.json`/`global.json` remain the cross-language contract; converting it to SQLite is a separate contract migration, not a hot-path requirement. `trich-opencode.mjs` remains the container supervisor for now; further Go porting of its ensure/resume paths is a separate lifecycle rewrite.

## Running indicator for closed Code Sessions history rows (2026-12-29)

- History rows carry additive `running` from live adapters' read-only `GET /session/active` (fixture derives from session.status/execution events), refreshed whenever Code Sessions opens/lists; stopped containers are never marked running from stale DB fields. Host marker changes from `-` to `~` for a closed session currently running in its live buffer container, and status/select logs expose `running=1`.

## Box-drawn rendered Markdown tables (2026-12-29)

- Rendered Markdown tables (Rich viewer and Code assistant/web-tool Markdown
  rows) use a monospace Unicode box grid
  (`┌─┬─┐` / `│` / `├─┼─┤` / `└─┴─┘`) instead of the old borderless text row
  + solid rule. The service still omits any style tokens outside the existing
  bounded Markdown token set: header/body text carries `table-header` /
  `table-cell` (including inline formatting/link/code tokens), and border
  glyphs carry `table-rule`. `markdownMaxSpansPerLine` rises from 24 to 64 so
  a max-24-column table's borders and cells keep their spans; the existing
  per-line span truncation remains the bound for extreme inline-rich rows.
- Column widths start from natural cell widths, shrink evenly to the pane or
  Code row wrap width, and never below each column's unbreakable min-content
  word width (capped at 48 columns); cells wrap on word boundaries with the box
  borders re-drawn on every continuation line. If min-content widths (or the
  max 24 columns) exceed the available width the table keeps its minimum width
  and overflows horizontally for pane scrolling, matching Bred's
  `overflow-x:auto` table wrapper. Long cell text is bounded by the existing
  512-byte line cap (cell-level truncation keeps the ellipsis). Tables are also
  capped to a byte-safe display width so box-drawing's 3-byte UTF-8 glyphs do
  not hit the 512-byte line cap on ordinary wide panes. Code transcript and
  tool-output rows are horizontally anchored, so those Markdown tables use a
  strict-fit mode instead: columns shrink to glyph width and long tokens
  hard-wrap to stay inside the Code wrap width (the Rich viewer keeps
  min-content widths + pane scroll). Code-message Markdown detection also
  recognizes a pipe header followed by a GFM delimiter row even when the table
  has no outer pipes or rules (for example `A|B` / `-|-`).
- Alignment markers (`:---`/`:---:`/`---:`) pad every visual line of a cell;
  escaped `\|` stays content rather than a column break. Ragged tables now use
  the header row's column count (missing delimiter alignments default to left)
  instead of truncating to the delimiter row, preserving all header columns.
  Parser/renderer limits and the `table-header`/`table-cell`/`table-rule`
  style-token contract stay additive; host style colors prioritize inline
  link/code/italic/bold tokens over the table cell base color so table inline
  formatting matches message Markdown. Coverage: `logic-go/markdown_test.go`
  table box/wrap/alignment/ragged/overflow/Code-row tests and updated
  `host-wayland/tests/142-markdown-viewer.sh` wide-table fixture/scroll check.

## List page keys scroll viewport and keep point visible (2026-12-30)

- Selection-list page keys (Space/Page_Down/C-v and Backspace/Page_Up/A-v) in
  Buffers, Code Sessions, Attention, Options, Search results, Compare, Docker
  containers, Cuts, Code model/agent pickers, and workspace-symbol/references
  overlays now page the visible window by a page (one-line overlap for fixed
  row lists) and clamp the point/selection into the new viewport, instead of
  only moving point by page-1 rows within the old page. When already on the
  last page, page-down selects the last row; when already on the first page,
  page-up selects the first row (so a one-screen list jumps to its boundary).
  Coverage: `host-wayland/tests/255-list-page-scroll.sh` plus updated existing
  list tests.

## Code/editor scroll responsiveness under live Code streams (2026-12-30)

- Owner symptom: scrolling a Code transcript or editable buffer stalled
  (host scroll requests around 217–345 ms, median 289 ms) while other agents
  streamed, yet switching views stayed fast. A goroutine dump showed the
  serialized service loop in
  `selectionIndexLight -> findRowIndexByID -> externalPartRowLocalIndex ->
  externalMultilineDisplayCount -> externalMultilineDisplayLines ->
  wrapExternalMessageLine -> mdRuneWidth`: every windowed snapshot publish
  re-wrapped (or re-rendered Markdown for) every light transcript part while
  resolving row IDs/selection.
- Fix: `mdRuneWidth`/`mdStringWidth` take a printable-ASCII fast path;
  `externalMultilineDisplayCount` counts display rows without building strings
  (Markdown counts rendered lines directly); row-ID/selection lookups use the
  cache block's exact `rowCount`, reject unrelated light blocks by their
  `part:<id>` prefix, and return the found selected ID without a second scan;
  materialized blocks render once instead of counting and re-rendering.
  Windowed wire/legacy view shapes and row IDs are unchanged.
- Evidence: `snapshot-hotpath-check.mjs` adds a 180-message rich transcript
  (Markdown + wrapped plain rows) with a deep selected row while another
  session streams; `heavy_stream_cpu_ms` drops from ~1.4–1.7 s to ~0.22–0.25 s
  per ~1 s stream and heavy scroll p50/max from ~52–81/67–172 ms to ~3/5 ms.
  Go tests (472) plus stages 2/21/36/51/53/59 pass; stage 37 `v2-big` scroll
  timeout reproduces on the unmodified baseline. Live HTTP checks now broadcast
  `session.created` after the auto-import removal.

## Prompt input long lines soft-wrap at field width (2026-12-30)

- Editable prompt panels (Code Prompt/Steer, New Code title, shell/scib and
  other panel prompts) now soft-wrap long logical lines at the input display
  width instead of clipping/horizontally scrolling. Stored prompt text and
  newline structure are unchanged; wrapping is display-only.
- Panel input geometry, view-inset rows, cursor placement, vertical windowing
  past the bounded max rows, and pointer row/column hit-testing share one
  visual-row layout. `scroll_col` is always 0 for prompt panels; the wrapped
  row count is exposed as `wrap_rows` in panel logs.
- The New Code Session builtin body (`surface=code-new`, rendered by the host
  rather than a modal panel) reuses the same wrap helpers and geometry: the
  focused draft/title input grows to as many as 8 wrapped visual rows, cursor
  placement and the transient viewport scroll follow visual rows, the peer
  pane preview wraps too, and logs add `wrap_rows`/`input_cols` alongside
  visual `input_line`/`input_scroll`. PageUp/PageDown and pointer/edit
  behavior for `code-new` page by visual rows after wrapping, like panel
  prompts.
- Coverage: `host-wayland/tests/244-prompt-multiline-wrap.sh`,
  `host-wayland/tests/264-code-new-wrap.sh`, and updated
  `host-wayland/tests/167-prompt-panel.sh` long-input wrap checks.

## Bred-style hover command overlay (2026-12-30)

- Bred's hover overlay names the canonical command a clickable item runs
  (`data-hover`, else `Cmd.canon(data-run)` with `open link: <path>`/`open
  externally: <url>` arguments; `js/bred.mjs`, `js/main.mjs`, `css/bred.css`).
  Trich already had the exact bottom-left fill/1px text-border/0.5rem-padding
  overlay, scene-row hashing, partial-redraw bands, and change-only
  `host_tooltip` log for Code message dates; it is now generalized to any
  host-hittable clickable command target with `kind=command`.
- A host-only resolver mirrors pointer hit-test precedence and maps canonical
  Bred/host command names (`open link`, `close buffer`, `reload`, `mark`,
  `chmod`, `clear marks`, `toggle option`, `set code model`, `code prompt`,
  `toggle thinking`, `top sort ...`, `insert cut`, ...). Links/paths/URLs are
  included in the drawn overlay (`open link: /abs/path`, `open externally:
  url`), while the additive `host_tooltip` log prints only the safe base
  command name; hide logs preserve the last kind. Prompt/menu/overlay
  precedence follows pointer hit-testing; drag handles, splitters, scrollbars,
  and non-clickable text show nothing.
- Window UI only: no service/protocol/state/frame/restore/contract changes.
  The overlay is immediate (no Bred 360 ms settle delay), window-only state is
  re-evaluated from existing hit-test geometry, and pointer enter/motion/leave
  marks redraw only when the tooltip kind/text actually changes.
- Coverage: new `host-wayland/tests/259-hover-command.sh` (modeline dir path
  command with redacted log, modeline close, window control, hide/frame
  restore, partial/full parity, path/token non-leak), updated
  `203-code-tooltip-meta.sh` (clickable Code model label shows `set code
  model`; non-clickable text hides), and updated
  `247-code-compaction-fold.sh` (clickable disclosure handle command tooltip
  leaves on pointer move). Host unit tests pass.

## Symbol index SQLite cache warm-load and dirty-flush tuning (2026-12-30)

- The per-context symbol cache database (rebuildable ephemeral cache, not the
  durable Code session catalog) moves to schema version 2: `files` keeps
  columnar hot metadata (`root_key`, `rel_path`, `language`, `parser_version`,
  `content_sha256`, `root_path`, `path`, `size`, `mtime_ns`, `truncated`) plus a
  compact versioned binary payload for symbols/refs/imports/scopes. Old v1
  JSON-row caches are version-mismatched and discarded/rebuilt cold as before.
- Warm load uses one cgo SQLite projection (`trich_sym_read_files`) that packs
  all rows into a contiguous buffer and decodes the binary payload without
  JSON/unmarshal overhead or per-row Go maps; metadata is read in one query.
  Writes prepare the upsert/delete statements once per transaction and encode
  only dirty keys. The cache writer opens through the same owned 0600/
  no-symlink/current-user checks as before, then overrides only its own
  connection to `PRAGMA synchronous=OFF` with the existing sidecar-free
  DELETE journal; crash-partial/corrupt caches are rebuilt cold, and
  `removeSymbolCacheFile` safely removes a sibling `-journal` alongside a
  discarded database.
- Cache dirty tracking now distinguishes in-memory materialization from
  persisted changes: an unchanged warm load (cache hit with matching
  size/mtime/hash) no longer marks all keys dirty or rewrites the database on
  first query; changed/new entries and deleted cached rows still flush incrementally.
  This removes a full 500-row rewrite that previously happened during warm
  startup.
- Measured on the 500-file fixture: `symbol-index-check.mjs` `warm_load_ms`
  ~69–75 ms -> ~16–19 ms; cold build ~72–76 ms -> ~36–64 ms; cache file
  ~450560 B -> ~200704 B. Direct Go timing: cache load ~13–15 ms -> ~4–5 ms,
  full write ~24–27 ms -> ~7–9 ms, single-key dirty flush ~2.8 ms -> ~1.0–1.5 ms,
  warm sync query ~50 ms -> ~18–22 ms. Verification:
  `symbol_index_test.go` (including payload codec bounds/round-trip and v2
  schema/version/corruption/prune tests), `symbol-index-check.mjs`, and
  `CGO_ENABLED=0` builds all pass.

## Code Sessions first-column state glyphs (2026-12-30)

- The Code Sessions browser shows one leading glyph per row before the ID:
  `?` question, `⚑` permission, `!` error, `x` tool error, `◌` running, `✔`
  finished turn, `▪` stopped; permission/question outrank
  error/tool-error/running. Live state glyphs replace the old `+` marker (`+`
  remains only for another open idle session); closed history keeps `-`/`~`
  (`~` itself is running). The current active session's old `*` row marker is
  replaced by bold accent styling, selected-row background unchanged.
- `externalViewState.LastTurn` persists the last completed turn outcome
  (`ok`/`stopped`) through restore and after focus/read (the transient `ready`
  attention still clears on focus as before). It is set on successful
  main/subagent turn completion, cleared on the next start or execution
  failure, and marks stopped on interruption; a turn ending on an unrecovered
  tool error clears the tick and keeps tool-error attention. The service
  exposes additive `domain.sessions.last_turn` (omitted when empty) and host
  logs add `state=` to `code_sessions_status`/`code_sessions_select`; search
  matches state names.
- Coverage: `logic-go/code_last_turn_test.go`,
  `host-wayland/tests/260-code-sessions-status.sh` + updated existing
  Code Sessions tests. The open path also re-fetches its builtin entry after
  selection sync pumps/replaces the parsed service view, fixing a stale
  `ServiceViewEntry` use-after-free that made per-dir/history Code Sessions
  runs flaky under ASAN.

## Crisp synthetic box-drawing strokes (2026-12-30)

- Rendered Markdown tables and quotes use the box-drawing set (`─ │ ┌ ┬ ┐ ├ ┼ ┤
  └ ┴ ┘`) as continuous cell-aligned `table-rule`/span-styled glyphs. Font
  glyphs alone left faint horizontal seams between adjacent cells (fractional
  cell advance + antialiased glyph edges at rounded integer origins) and
  vertical gaps between stacked rows when line-height padding exceeded the
  glyph ink height (notably default 1.5 at scale 1/2).
- The host renderer now special-cases those characters in `draw_text_run_ex`
  and draws crisp pixel rectangles instead of FreeType bitmaps: horizontal arms
  span exact rounded cell boundaries, vertical arms span the full row band
  (`baseline - ascent_px` to `+ line_h`), corners/T/cross arms share centered
  stroke coordinates, and stroke thickness scales with font pixel size
  (`(px+8)/16`, min 1). Existing color spans, clipping, ink accounting, and
  visual-selection run geometry are reused; no service/protocol/table-layout
  changes are needed. Large line-height settings now keep table/quote borders
  connected while preserving normal text spacing.

## Code Sessions per-directory buffer isolation (2026-12-30)

- Owner symptom: with a Code Sessions buffer in one pane, switching focus back
  to a Code buffer (for example with `A-g a` / `most recent agent`) changed the
  Code Sessions buffer's rows. A Code Sessions buffer belongs to the directory
  it was created for and must keep that directory regardless of focus changes
  or buffers shown elsewhere.
- Root cause: the host identified Code Sessions globally with
  `host_special_builtin_entry(kind)`, which preferred the active entry when
  the focused pane happened to be Code Sessions but otherwise returned the
  first Code Sessions entry in service view order. With multiple ByDir Code
  Sessions views (one per directory), moving focus off the Code Sessions pane
  made row filtering use another directory's view (`host_code_sessions_dir_match`).
- Fix: resolve Code Sessions for rendering/actions from the pane's own view
  (`host_code_sessions_entry_for_pane` / `host_special_builtin_entry` prefers
  `h->special.pane`, then active, then layout panes; the row collector takes
  the explicit view entry and filters by its directory). The closing/first
  entry scan is only a last-resort fallback for detached liveness checks, never
  for a displayed pane's rows. Running `code sessions` continues to resolve the
  focused buffer's current directory and focus/reuse the existing view for
  that directory.
- Coverage: `host-wayland/tests/257-code-sessions-per-dir.sh` (two dirs in
  split panes, focus Code buffer via `most recent agent`, per-pane rows stay
  their own dir, existing-dir `code sessions` reuses the same view id),
  `tests/245-code-sessions-history.sh`; canonical binaries rebuilt.

## Restart skips the dirty-buffer prompt (2026-12-30)

- Owner observed: Restart showed “Save these files before restarting?”, but
  answering `n` still returned the buffer with the same unsaved state. In
  service mode, host exit 7 makes the launcher auto-save the restore file
  (including modified buffer text/point/modified flags/layout) before stopping
  the old service and starting the new one; the fresh service reloads it, so
  `n` discarded nothing and the prompt was misleading. The Bred prompt existed
  because Electron exit destroyed state.
- Fix: normal Restart (registered `restart`, titlebar control, script restart)
  skips the `quit-unsaved` guard and goes straight to `host_restart_request`
  / exit 7. Quit, window-control close, and compositor `toplevel_close` keep
  the existing dirty prompt (they detach from the live service but do not
  persist a restore auto-save, so edits can still be lost if the service dies
  uncleanly, stop auto-save fails, or `--no-restore-save` is used). The
  launcher forwards `--no-restore-save` to the host, and only when that flag is
  active does Restart keep the existing “Save these files before restarting?”
  guard (y save-all / n discard / cancel).
- Coverage: `host-wayland/tests/119-safe-quit.sh` (direct dirty restart
  command/titlebar control exit 7 with no prompt/save-all; `--no-restore-save`
  restart keeps prompt + save-all), `host-wayland/tests/174-cancelled-quit-close-buffer.sh`
  (`--no-restore-save` restart cancel/state isolation), launcher
  `TestServiceArgsHostArgsAndStaleness` host-arg forwarding, and
  `bin/trich-check.sh` interactive restart argv assertions.

## Code modeline directory path is clickable like other modeline dirs (2026-12-30)

- Owner feedback: the Code modeline directory label was treated as a plain
  pane-focus click (`focus pane` hover/click) instead of clickable path links
  opening directories like editable/other modeline dirs.
- Fix: Code and code-new modeline directory labels now reuse the modeline
  dir-link path geometry/spans (`g->label_path` + `dir_x/dir_y/dir_w/dir_h/
  dir_seg_*` over the left label area, tail-fitted with per-token hover
  highlight), and `host_modeline_dir_text`/`_abs_for`/`_segment_path`/
  `_click_request` accept Code/code-new entries. Hovering a path token shows
  the redacted `open link` command overlay and hand cursor; clicking sends the
  existing `open-dir` request for that exact token target (focusing an
  unfocused pane first), switching to Dir without a `host_modeline_pointer`
  focus-pane fallback. The existing log-safe modeline label fallback for
  session-title Code views without a current dir is preserved.
- Window UI only; no service/protocol/restore changes. Coverage: new
  `host-wayland/tests/262-code-modeline-dir.sh` (Code + second-session dir
  token hover/cursor/navigate/open-dir to exact workspace path, no
  focus-pane fallback, path/token non-leak); existing `161`, `095`, `203`,
  `243`, `247`, `259`, `261` still pass.

## Modeline mode icon always opens describe buffer (2026-12-30)

- Owner direction: clicking the mode icon at the left of the modelines must
  always bring up `describe buffer` (matching Bred's `edMl-type` clickable
  `data-run: describe buffer`). The native host already had a
  `host_modeline_icon_click` helper but it was never wired into pointer press;
  it only logged focus/noop and excluded core/local/no-service modelines and
  Dir's custom-drawn header icon geometry.
- Fix: pointer press checks `host_modeline_icon_hit` after modeline close and
  invokes `host_modeline_icon_click`, which focuses the clicked service pane
  when needed and calls `host_describe_buffer_open(h, "pointer")`.
  `host_modeline_icon_hit` now covers service pane mode icons (including the
  exact Dir header draw geometry and special/utility panes), unfocused split
  panes, and core/no-service and service-local modelines; the modified/save
  indicator slot is not part of the mode-icon hit target. Cursor desired kind
  and the hover command overlay also treat the mode icon as a `pointer` /
  `describe buffer` target.
- Window UI only: no service/protocol/restore/canonical state changes.
  Coverage: new `host-wayland/tests/261-mode-icon-describe.sh` (service
  editable/Dir/Code icon clicks, hover overlay/cursor, unfocused split pane
  focus+target view, core/no-service icon click, token/secret non-leak);
  existing modehelp/modeline/describe suites still pass.

## Reattach timeout is an inactivity watchdog (2026-12-30)

- Root cause of transient false `reattach timed out; container unreachable`
  attention errors on other Code buffers after Restart: the service armed a
  absolute 2000ms one-shot timer when restored external views began attaching,
  while HTTP reattach replay is serial per restored session (metadata, paged
  history, permissions, forms, questions). A slow-but-successful replay could
  exceed 2s, flip every pending view to error, then flip them back to attached
  when `__reattach.done` arrived. The timeout also cleared transient prompt,
  queued-prompt, permission, and question state while the false error was up.
- Fix: `scheduleAdapterReattachTimeout` now runs a per-adapter inactivity
  watchdog; the HTTP adapter reports progress after each restored-session/
  history/permission/form/question response and resets the deadline, while
  silence for `reattachTimeout` still emits `__reattach.timeout` and settles
  unreachable/missing sessions exactly as before. Control-event contract,
  pending→attached/error transitions, recovery semantics, and canonical
  `.state`/`.frame` are unchanged.
- Coverage: `reattach_watchdog_test.go` (progress resets total elapsed timeout,
  silence still fires, reschedule ignores stale watchdog) and
  `opencode-event-fidelity-check.mjs` mock HTTP slow multi-session replay
  (total > timeout, each response < timeout) stays pending then attaches with
  no error part/attention; existing timeout/partial-discovery/degraded cases
  pass. Also corrected the pre-existing fidelity check expectation for
  paged-history `limit=200` (matching `historyMessagePageLimit`).

## Prompt PageUp/PageDown paging in editable panels (2026-12-30)

- Owner symptom: PageUp/PageDown did nothing in prompts, especially the Code
  buffer prompt panel (`code-prompt`/`code-steer`, also `code-new` title).
  Root cause: focused prompts routed keys to `host_prompt_editor_key`, whose
  editor key list did not include page keys, so they fell through to
  `host_key_empty`.
- Fix: shared prompt editor page handling in `host_prompts.c` handles
  `Page_Down`/`PageDown`/`Page_Up`/`PageUp` and `C-v`/`A-v` aliases. Page
  size is the visible prompt input row count minus one, computed as
  soft-wrapped visual rows for panel prompts and the `code-new` builtin draft
  (`host_prompt_panel_geom` + `host_prompt_wrap_next`/visual row helpers);
  page moves update the prompt editor point via `set-point` so text, mark/
  selection, undo and history index stay unchanged, clamp at the first/last
  row, preserve the display-column goal across wrapped rows, and repeat under
  `C-u` like editable page commands. A transient
  `host_prompt_scroll_line` tracks the prompt panel/code-new viewport so page
  moves shift viewport and cursor together while non-page edits keep the cursor
  visible; it is reset on prompt open/clear/restore. Additive
  `host_prompt_page` logs record kind/action/seq/from_line/to_line/scroll/
  rows/page/wrap_rows/moved with `no_mutation=1` and no prompt text.
- Picker-only prompts (workspace-symbol, references, goto picker, code
  model/agent pickers, code-new mounts list) keep their existing page keys.
  Window-only change: no service, protocol, restore-schema, logic-go, or
  canonical state changes.
- Coverage: new `host-wayland/tests/263-prompt-page-scroll.sh` (20-line Code
  prompt PageDown/PageDown/PageDown/clamp/PageUp/PageUp/PageUp, C-v/A-v, panel
  and PPM assertions; code-steer 10-line PageDown/PageUp; 1000-char wrapped
  prompt visual-row page with display-column goal preserved; `code-new` title
  10-line Home/PageDown/PageUp, no create request, PPM diff; token/log non-leak)
  and `host-wayland/tests/264-code-new-wrap.sh` (wrapped code-new draft rows,
  visual cursor/scroll/page, stored draft unchanged).
  Existing `103-newline-indent`, `129-code-mounts`, `167-prompt-panel`,
  `221-prompt-cp-cn`, `243-code-new-buffer`, `244-prompt-multiline-wrap`,
  `246-code-prompt-inset`, `251-cu-editor-universal`, `255-list-page-scroll`
  pass. Notes on pre-existing baseline issues confirmed on unmodified main:
  `139-prompt-editors.sh` fails for its `view-inset` expectation during prompt
  editing, and `host-unit-tests` needs a larger stack in this container and
  still has two outdated horizontal-scroll panel assertions from before the
  soft-wrap change.

## Code prompts park/restore per owner view across buffer switches (2026-12-30)

- Owner symptom: switching away from a Code buffer with its prompt open and
  returning to that buffer lost the open prompt (it had been cancelled and only
  an Enter-reopened draft remained). Root cause: the host had one live
  `host_prompt_*` slot owned by a view ID, but built-in/other buffer switch
  paths cleared it with `host_prompt_clear("cancel")`, and opening another
  owner prompt overwrote it.
- Fix (host-only window UI): added a bounded heap-allocated parked-prompt table
  keyed by owner view ID in `host_prompts.c` for buffer-owned Code input prompts
  (`code-prompt`/`code-steer`). `host_prompt_suspend_for_switch` parks those
  kinds instead of cancelling from built-in open paths (Buffers, Code Sessions,
  Code Overview/Attention, Options, Messages, Describe/About/Test Buf, Man);
  `host_prompt_owner_sync` prunes parked entries whose owner view disappeared,
  parks the active Code prompt whenever focus moves to a different owner view
  (so keys/global shortcuts in the focused buffer cannot cancel the background
  prompt), and silently restores the focused view's parked prompt on return.
  Buffer switching (`C-x b` switch-to-buffer and `C-x A-b` / `buffers open`)
  skips the shortcut pre-cancel for Code prompts, parks through the Buffers
  builtin open path, and restores on `C-g`/`Escape` cancellation or normal
  return; other root service shortcuts keep their cancel/replace semantics.
  `host_prompt_open` parks a differing active owner's Code prompt before
  opening the new prompt; same-buffer prompt replacement/pickers keep existing
  clearing/return semantics. Explicit Escape/submit/owner-close remove the
  parked entry and service draft; drafts still sync per owner via the existing
  `window-prompt` bridge. Parked restore skips the fresh `host_prompt open`
  event/log and emits additive `host_prompt_park` (kind/owner/session/cursor/
  len/reason, no text) and `host_prompt_restore` (reason/source=parked, no raw
  text); text is later visible through normal edit logs. Global table
  navigation keys `C-o` (pane next/split), `C-x B`/`C-x F` (history), and
  `A-g o` (Code Overview) keep a focused Code prompt open and let owner sync
  park/restore across the switch; root service shortcuts and focused `C-h` help
  chords retain their existing explicit cancel/replace semantics from test 194.
- `host_prompt_drafts_restore` now falls back to an explicit
  `window-prompt action:list` request when an attach response does not carry
  `window_prompts` (e.g. startup resize/read-only apply response), skipping
  that request for read-only host roles so the service never sees a denied
  capability probe, fixing the existing restore-draft path in
  `243-prompt-buffer-owned.sh` without service or contract changes.
- Nested temporary prompts/overlays opened from a focused Code prompt now
  park it in `host_prompt_open` (`reason=open_prompt`) except same-buffer
  code-prompt/steer replacement and the self-returning code model/agent pickers
  and code-new. Cancelling the nested prompt through `host_prompt_clear`
  (`event=cancel`) restores the parked Code prompt for the focused owner
  (`reason=cancel source=parked`): Execute (`A-x`/`M-x`), open-file, open-dir,
  save-as, session picker, describe-key/command, man-query, workspace
  symbol/references, open-recent, shell/compile, VC/Apt prompts, spell/goto
  pickers/line, etc. `host_execute_open`, `host_open_describe_key`,
  `host_describe_command_prompt_open`, the C-x/C-h shortcuts and prompt/view
  openers no longer pre-cancel a focused Code prompt; service shortcuts that
  open prompts/switch views (`C-x C-f`, `C-x d`, `C-x C-w`, `C-x l`, `C-x a`,
  `C-x C-j`, `C-x j`, pane ops, bury, attention next) let the parks/owner sync
  handle it, while non-prompt commands and `C-x C-c`/`C-x k` keep explicit
  cancel/close. Executing a non-view-changing `A-x` command calls owner sync
  after dispatch so the Code prompt returns immediately; opening a file/view
  keeps it parked until the Code buffer is focused again. Profile global
  bindings keep their documented cancel behavior.
- Coverage: new `host-wayland/tests/261-code-prompt-switch.sh` (park across
  Buffers/Code Sessions/Code Overview and restore with cursor/text/panel; no
  cancel; open-file/history return; two Code buffers independent prompts;
  C-x b + C-g cancelled switch; Buffers buffer C-g; Execute cancel, open-file/
  open-dir/session-picker/describe-command/describe-key/man-query cancels,
  C-x 2 split, C-h b/s/a view return; explicit cancel no-resurrect; no leaks).
  Updated `194-global-keys-everywhere.sh` Code prompt C-h s case to assert
  park/restore/continue instead of cancel/reopen. Existing
  `243-prompt-buffer-owned.sh`, `244`, `246`, `255`, `256`, `257`, `260`, `095`,
  `103`, `148`, `156`, `210`, `226`, `232`, `243-code-new-buffer`, `245`, `248`
  pass on the merged host. Pre-existing baseline failures confirmed on
  unmodified main: `139-prompt-editors.sh` `view-inset` expectation,
  `099-globalkeys.sh` status spacing, `111-code-prompt-history.sh` enter-icon
  probe, `061-m6-code.sh` M6R-A status, and `host-unit-tests` default-stack/
  outdated horizontal-scroll assertions.

## Describe Bindings grouped table with styled column header (2026-12-30)

- Owner feedback on `C-h B`: make the column header look like the other
  table-style views and group bindings by type (`Mode`, then `Profile`, then
  `Global`).
- `HostKeyBindingRow` now records a binding group. Profile-configured rows
  are `Profile`, registry commands whose surface mask is `HOST_SURF_ALL` and
  the generic alternate aliases (`M-x`, `C-h C-a`, `C-x C-d`) are `Global`,
  and surface-specific commands plus editing/display/mode-local rows are
  `Mode`. Collection precedence/deduplication is unchanged (profile wins
  same-key built-ins), and sorting is by group then key within each group.
- `describe bindings` emits non-empty `Mode`/`Profile`/`Global` section
  headings and renders an uppercase `KEY`/`COMMAND`/`DESCRIPTION` header on a
  filled `status_bg` band with `text_emph` labels (no ASCII `---` separator),
  using content-derived key/command column widths while keeping the logged
  two-space-indented row shape. Status reports the exact binding count via
  `HostDescribeBindings.last_bindings` rather than `lines - 10`.
- Window UI plus local `describe_bindings_line` logs only; no service,
  protocol, restore, or key-routing changes.
- Coverage: `host-wayland/tests/218-describe-bindings.sh` (header/section
  assertions, Mode/Profile/Global order and row placement, profile override
  single-row check, core empty Profile omission) and
  `host-wayland/tests/231-profile-scoped-bindings.sh` (scoped `q -> quit`
  listed under Profile and overriding mode `q -> bury`).

## Attention next / prev keybindings (2026-12-30)

- Owner direction: Attention Next moves from `C-x <` to `C-x n`; the
  Attention Prev binding (`C-x >`, plus the stale `C-x G` classification) is
  removed. `attention prev` remains a registered command callable via `A-x`,
  `command run`, script, and the service `attention prev` op. Window-host
  keymap/registry and documentation only: no service/protocol/state changes.
- Coverage updated in `host-wayland/tests/050-m5.sh`,
  `062-m6-session-attention.sh`, `061-m6-code.sh`, `218-describe-bindings.sh`,
  and `236-keymap14.sh` (C-x n sends next, C-x > sends no request, prev
  command still works via script).

## Describe Bindings scrolls body under pinned header (2026-12-30)

- Owner feedback: `C-h B` scrolling should scroll the bindings list under the
  column header, not the whole buffer.
- The `Key Bindings` title, `Buffer`/`Surface`/`Context`/`Profile`/`Bindings`
  metadata, blank separator, and styled `KEY`/`COMMAND`/`DESCRIPTION` header
  band (9 rows) now stay pinned in both service pane and core drawing. Scroll
  index/clamp and page sizes apply only to the body lines below the header
  (group headings + binding rows); `host_builtin_scrollbar_geom` for
  `describe-bindings` uses the same body line count, visible body rows, and
  scrollbar start below the pinned rows.
- Window UI/scroll behavior only; no service, protocol, restore, or binding
  data changes. Coverage: `host-wayland/tests/218-describe-bindings.sh` adds a
  PPM assertion that page-down leaves every pixel through the pinned header
  band unchanged while changing body pixels.
## Code-buffer context-menu run line/code actions (2026-12-30)

- Owner symptom: right-clicking inside a Code buffer lacked Bred's `Run This
  Line`/`Run This Code` context-menu items. Bred exposes them on `.cm-editor`
  targets inside Code buffers (rendered message/tool Markdown and the prompt
  editor); native only added them for editable views.
- Decision: keep the existing direct key/A-x behavior (`run this line` on a
  Code view is still a context mismatch), but add the run items to the Code
  context menu for two targets: a clicked rendered transcript row and the Code
  prompt input. The line pair is always present on those targets; the code pair
  appears only when the click lands on a rendered fenced block/inline code span
  (or prompt Markdown fence/backtick).
- Service contract: `shell-run` source `line`/`code` now accepts an explicit or
  focused external-stream Code view and resolves from the rendered transcript
  model (rendered `code_block`/`code` span metadata plus bounded raw-fence
  fallback), taking cwd from the Code view's workspace/current directory.
  `region`, explicit `command`, Dir/builtin views, and out-of-range/empty
  results remain rejected with no mutation; output is still an editable
  transient output view and transmission/log redaction rules are unchanged.
- Prompt target: the host prompt panel is host-owned text (not a service
  buffer); clicked prompt line or Markdown code is extracted host-side and sent
  through the existing explicit shell-run path with the Code view target so the
  service still owns cwd/execution/output and context-menu/runline logs carry
  no command text. Broader Bred Code-mode menu items (message actions and
  prompt clipboard operations) remain separate.
- Coverage: `logic-go/runline_test.go` Code-view line/fence/inline/raw-fence,
  cwd, rejection/no-mutation tests; new `host-wayland/tests/266-code-context-run.sh` transcript/prompt targets,
  fenced/inline/plain row item gating, run outputs/cwd, other-pane split and
  refocus, log/token redaction. `246-code-prompt-inset.sh` and
  `247-code-compaction-fold.sh` pass; pre-existing baseline issues
  (`184-context-menu.sh` click_col metric and `host-unit-tests` stack/outdated
  assertions) were confirmed on unmodified main.

## Describe Bindings compact table layout (2026-12-30)

- Owner feedback on `C-h B`: too much wasted space and some descriptions off
  screen; drop the Mode/Profile/Global row indent and use a section line with a
  background instead.
- Table header/rows no longer carry the two-space left indent and use single
  space separators; key column width is content-derived (cap 16) and command
  column width is capped at 24 with bounded formatting so descriptions get
  materially more horizontal room. The blank row after metadata and the blank
  spacers between groups are gone. `Mode`/`Profile`/`Global` section headings
  are rendered as full-width `status_bg` band rows (emphasized text), leaving
  6 pinned rows through the column header (Buffer/Surface/Context/Profile/
  Bindings + column header).
- Window UI/log text layout only; no service, protocol, restore, routing, or
  grouping semantics changes. Coverage: `host-wayland/tests/218-describe-bindings.sh`
  updated for no-indent rows/header, compact header regexes, and 6-row pinned
  header sticky PPM assertion; 231 still passes.
## Code Overview modeline right directory links (2026-12-30)

- Owner direction: the Code Overview (`attention` builtin) buffer should show
  its directory on the right side of the pane modeline like other buffers, with
  the usual home-shortened `~/...` display and each path component clickable.
- Fix: new `host_entry_is_code_overview` recognizes the `attention` builtin
  entry. `host_modeline_dir_text` and `host_modeline_dir_abs_for` now accept it
  (using the view entry's service `current_dir`, bounded/control-free and
  home-shortened via the existing `host_dir_short_home`), and
  `host_pane_modeline_geom` right-aligns the dir via the shared
  `host_modeline_layout_right` tail-fit/segment-span path. The existing
  per-segment hover "open link"/hand cursor and click -> `open-dir` navigate
  behavior is enabled by the same target checks in
  `host_modeline_dir_segment_path` / `host_modeline_dir_click_request`; the
  special-builtin hover/cursor pre-checks in `host_input.c` now give modeline
  dir segments priority over the generic "focus pane" hit.
- Owner follow-up: the leading `~` segment is a link too. `host_modeline_dir_spans`
  emits it as a segment and `host_modeline_dir_token_path` resolves it to the
  HOME prefix derived from the normalized absolute dir; hover shows `open link`,
  click sends `open-dir` for HOME and logs `label="~"`. Path separators and the
  tail-fit ellipsis remain non-link text. This applies to every modeline dir
  surface sharing the helpers (editable/Code/Code Overview).
- Window-only change: no service, protocol, restore-schema, logic-go, or
  canonical state changes. The directory shown is the Code Overview view's own
  `current_dir` from the service snapshot (set from the active view when the
  builtin is created/restored).
- Coverage: new `host-wayland/tests/267-code-overview-modeline-dir.sh`
  (right-side `~/ws/proj` geometry, hover open link + hand cursor, `~`/separator
  behavior, per-component `open-dir` navigation to Dir/home, workspace/token
  checks); `062` empty-attention PPM ink bound updated for the always-present
  modeline dir link; `199-modeline-dir-link.sh` updated for the `~` HOME link
  (pre-existing narrow-fit assertion failure unchanged on main); `102`, `245`,
  `262`, `264`, `265` pass.

## Context-menu ordering: mode-specific items lead (2026-12-30)

- Owner rule: for context menus, items specific to the mode/surface of the
  clicked buffer must come at the top of the menu.
- `host_context_menu_open` now builds one leading mode-specific block from
  `host_context_mode_items` (Dir `Edit`/`Open in Other Pane`/`Refresh`,
  Markdown `Edit Source`/`Reload`/`Open Link`, Output `Rerun Command`,
  Processes `Details`/`Refresh`, Code `Prompt`/`Interrupt`) plus the editable/
  Code buffer `Run This Line`/`Run This Code` actions (treated as mode-scoped
  commands for the clicked buffer). Only after that separator do generic
  pane/link icons (`parent`/`bury`), `Cut`/`Copy`/`Paste` and `Spell Check
  Word` appear. The invariant is documented in the code comment, README
  context-menu section, and guarded by new
  `host-wayland/tests/268-context-menu-mode-order.sh`; `266` asserts the Code
  menu order and existing `184` item expectations/indexes are updated for the
  new leading run block. No service/protocol/state semantics changed.

## New Code session key N across Code, Code Sessions, Code Overview (2026-12-30)

- Owner direction: uppercase `N` starts a new Code session from Code, Code
  Sessions, and Code Overview. Lowercase `n` no longer opens `code-new` in
  Code or Code Sessions; in Code Overview lowercase `n` remains row-down
  navigation alongside `j`/`C-n`/`Down`.
- Host code key dispatch and the `new code session` command registry key now
  use `N` on the Code surface; Code Sessions `host_code_sessions_key` and
  Code Overview `host_attention_key` handle `N` directly through
  `host_open_code_new_prompt(..., "key", "")`. Code Overview logs additive
  `attention_code_new ok=... source=key`; Code Sessions keeps
  `code_sessions_new ok=... dir=... source=key`.
- Coverage updated in `061`, `103`, `111`, `129`, `218`, `225`,
  `243`, `245`, `256`, `263`, `264-code-new-wrap`, and
  `264-code-overview-sessions` (N opens drafts, lowercase n is a no-op in Code
  and Code Sessions, lowercase n still moves next in Code Overview, Code
  `describe bindings` lists uppercase `N` only).

## VC mode-only keys are Mode rows in Describe Bindings (2026-12-30)

- Owner question: why are `vc next commit` / `vc previous commit` shown as
  global in `C-h B`? Because VC commands are registered `HOST_SURF_ALL` so
  A-x/command/profile/command-list dispatch works from any service surface
  (Bred `Cmd.add`), while their keys (`a`, `<`, `>`) are VC-mode key bindings
  handled only by `host_vc.c` key routing. Describe Bindings treated every
  `HOST_SURF_ALL` key as Global, so `<`/`>` leaked into Global on all surfaces
  and `vc apply hunk` `a` could shadow mode-local `a` rows (e.g. Code answer).
- Fix: `host_binding_vc_mode_key_command()` marks `vc apply hunk`,
  `vc next commit`, and `vc previous commit` as VC-mode keys; on the `vc`
  surface they are emitted as `Mode`, and on other surfaces they are skipped
  from describe-bindings rows. Command registry masks/modes metadata and
  A-x/profile dispatch remain unchanged.
- Coverage: `host-wayland/tests/218-describe-bindings.sh` (no `<`/`>`/`a` VC
  rows on editable, Code `a` = answer question, no `<`/`>` on Code) and
  `host-wayland/tests/144-vc-equal.sh` (`C-h B` in VC shows `<`/`>`/`a` under
  Mode before Global, no Global duplicates).

## Describe Bindings shows canonical A- keys, omits legacy M- aliases (2026-12-30)

- Owner question: why does `C-h B` show `M-x` instead of `A-x` (and a few
  other `M-` rows)? Live xkb Alt/Meta chords tokenize canonical `A-` keys; the
  built-in `host_editable_bindings`/`alias_keys` tables also carry legacy
  Emacs/Bred `M-` alias rows for script/API dispatch parity (including
  script-only `M-/` redo and `M-@` mark set). Both sets were listed, giving
  duplicate/confusing rows.
- Fix: `host_binding_key_legacy_m()` skips built-in `M-` rows in
  `host_bindings_add_specs`, the local alias loop, and registry collection
  while leaving functional lookup/dispatch and explicit profile bindings
  unchanged. `C-h B` now lists canonical `A-x`/`A-f`/etc. only (and the
  existing `C-space`/`C-@`, `C-x C-r`/`C-x r` rows for mark set/redo).
- Coverage: `host-wayland/tests/218-describe-bindings.sh` asserts `A-x`/`A-f`
  rows present, `M-x` absent, and no `M-` rows on editable/Code.

## Code Overview idle session glyph uses a tick (2026-12-30)

- Owner feedback: the idle/default session glyph in Code Overview (`○` white
  circle) was too close to the running glyph (`◌` dotted circle) at normal
  pane sizes. Replace the default/idle session glyph with the tick `✔`; running
  keeps `◌`, stopped remains `▪`, and error remains `✘`.
- Window rendering only: host `host_attention_session_icon` default glyph
  changed; no service/protocol/restore/state changes. Coverage: existing
  `host-wayland/tests/264-code-overview-sessions.sh` renders live idle sessions
  with the updated glyph (PPM/ink and selection/activation assertions pass).

## Code message context-menu Copy As Markdown + View JSON (2026-12-30)

- Bred Code buffers expose message context-menu `Copy As Markdown`
  (`copy message`) and `View JSON` (`view message json`) actions on transcript
  messages; `View JSON` calls `session.message.get` and opens a pretty JSON
  buffer `code-msg-<id>.json`, while `Copy As Markdown` puts the raw Markdown
  behind the rendered message on the clipboard/kill ring (marks hidden by the
  renderer preserved) without switching buffers. Native originally lacked both
  items and the JSON view.
- Native now tracks the owning message id on external parts (assistant
  message id for text/reasoning/tool parts; inbox/message id for user parts),
  shows `Copy As Markdown` then `View JSON` as the leading mode-specific Code
  items on message-part rows (Bred contextItems order, before Prompt/Interrupt/
  run actions; absent on non-message/status rows and prompt targets), and maps
  `code-row` action `view-json` to the clicked row's message. The service
  prefers the HTTP adapter's optional `MessageJSON` (`GET
  /api/session/<id>/message/<mid>` data envelope) and falls back to a
  deterministic local object (`id`, `sessionID`, `role`, grouped `parts` plus
  agent/model/provider/variant when present). The JSON opens in a transient
  editable scratch buffer/view named `code-msg-<id>.json` (mode `json`, Code
  cwd, `modified=0`) reusing an existing same-name buffer if present. Scratch
  buffers/views are excluded from restore files (raw transcript content must
  not persist) and save is rejected as `not_file_buffer`.
- `code-row` action `copy-markdown` resolves the clicked row's part/message and
  returns additive `clipboard:{action:"copy-message",text,bytes}` plus
  `message_id`/`markdown_bytes` with no state/seq/view mutation. Message
  text/user/reasoning parts use trimmed raw `externalPart.Text` (so `**`,
  headings and code fences survive); other part rows fall back to the rendered
  part head/label, matching Bred's `messageMarkdown` innerText fallback. Empty
  text returns `nothing_to_copy`, >256KiB returns `invalid_request`, and
  non-message rows return `no_message`, all without mutation. Host `copy
  message` publishes the text through the internal clipboard mirror/publish
  path (`copy-message`) so later paste/yank works without service core state
  mutation and without logging content. The same copied text is also published
  as the PRIMARY selection (`host_clipboard_prompt_publish_primary`, source
  `copy-message`) and stored in the bounded own-selection cache, so a
  middle-click paste right after Copy As Markdown inserts the copied Markdown
  (including when the compositor lacks the PRIMARY protocol; in-process paste
  reads the own cache). The copy confirmation is an ordinary `host_say`
  message (`Copied as markdown`), not a hot `host_yell`. No default key;
  commands are registered on the Code surface like Bred's mode commands.
- Coverage: `logic-go/code_message_json_test.go` (raw Markdown marks/trimming,
  tool fallback, no seq/buffer/view mutation for copy, assistant JSON grouping
  text+tool, user role, non-message `no_message` no mutation, restore omission,
  save rejection) and `host-wayland/tests/269-code-view-json.sh` (leading
  Copy As Markdown/View JSON items on assistant/user rows, copy clipboard
  bytes/no-switch, ordinary `host_say` copy confirmation (no `host_yell`),
  PRIMARY publish logs, middle-click paste of the copied
  Markdown into the Code prompt via `origin=own`, View JSON activation focuses
  `code-msg-1.json` / `code-msg-user_1.json`, additive logs, token/content
  non-leak); `266` updated for leading item indices/counts and `268` ordering
  remains.

## Deduplicate legacy M- rows from built-in key tables (2026-12-30)

- Owner follow-up: why do built-in tables still contain `M-` rows now that
  `C-h B` hides them? Reason: live xkb Alt/Meta chords emit canonical `A-`
  tokens, while `M-` tokens remain accepted legacy script/prompt/Bred parity
  aliases; two legacy keys are genuinely distinct with no `A-` equivalent
  (`M-/` redo vs live `A-/` complete; `M-@` mark set). Tests deliberately
  exercise `M-x`, `M-/`, `M-w`, `M-f`/`M-b` script/prompt paths.
- Cleanup: removed duplicate `M-` rows from `host_commands.c`
  `host_editable_bindings`, `alias_keys`, local Code/Dir/Markdown/display
  specs, and the Code-question editor-key table; `host_editable_binding_find`
  canonicalizes `M-<x>` to `A-<x>` for lookup (preserving exact `M-/`/`M-@`),
  and question/prompt editor tables canonicalize duplicate `M-` tokens to their
  `A-` rows while keeping legacy dispatch. Removed the duplicate `M-x` entry
  from `host_global_keys` and map `M-x` to `A-x` in lookup. Kept distinct
  `M-/`/`M-@` entries and other subsystem legacy alias routing unchanged.
- Coverage: `host-wayland/tests/218-describe-bindings.sh`,
  `109-dabbrev-complete.sh`, `233-code-question-record.sh`, `118-input-pipeline.sh`,
  and prompt/global legacy-token behaviors in `139/111/073` (existing
  view-inset/overlay geometry baseline issues confirmed unchanged on main).
## Restart during builds uses published complete generations (2026-12-30)

- Owner observed: Restart during an agent build/merge failed because source
  mtimes were newer than the canonical binaries on a Go-less host. The wrapper
  and launcher freshness gates refused the old complete build, and
  `trich-merge-build` overwrote live service/host paths, so a failed or
  interrupted build could leave no usable pair.
- Fix: `bin/trich-merge-build` now builds service/launcher/host into a staging
  directory (`OUT_DIR`/`BIN` overrides), validates the trio (including matching
  service/launcher build keys), writes a manifest and atomically publishes an
  immutable generation under `.build/trich-generations/<id>/`, then atomically
  updates `active`/`previous` and mirrors legacy `.build` paths. Failed builds
  leave active, previous, and legacy binaries untouched. `bin/trich` and the Go
  launcher prefer the active complete generation (matching host+service paths,
  no mtime preflight/toolchain requirement); an incomplete active generation
  falls back to `previous` with a warning, no complete generation fails closed,
  and in-app Restart re-execs the active/previous generation launcher so a
  completed publish is picked up later. `--no-build`/legacy freshness behavior
  remains when no generation pointer exists.
- Coverage: `logic-go/internal/launcher/generation_test.go` (resolution,
  fallback/fail-closed, paired config, no-toolchain preflight, doctor, restart
  target), `wrapper_test.go` (active exec during stale rebuild, previous
  fallback, fail-closed), `bin/trich-build-check.sh` (real staged Make builds,
  generation publish/manifest/wrapper start, failed host build preserves active
  and leaves no staging directory, corrupt active fallback). Docs: `bin/README.md`,
  `logic-go/README.md`; canonical binaries rebuilt after merge.

## Code Overview attention jump reveals whole message blocks (2026-12-30)

- Owner feedback: Enter on a Code Overview attention row scrolled the owning
  Code buffer to the first line of the message at the bottom edge, showing only
  that line. Reveal should show as much of the message as possible while still
  preferring context above the message over context below it.
- Fix: `revealAttentionCodeRow` resolves the target row plus its contiguous
  part sub-row block (multiline/markdown body rows and text meta footer). When
  the block fits in the pane it is bottom-aligned (`last - visible + 1`) so the
  whole message is visible and spare rows stay above it; when the block is
  taller than the pane it starts at the block's first row so the pane is filled
  with message rows. Single-row targets (including stopped tool-error) keep
  the existing reveal/tail/follow-bottom behavior.
- Service scroll logic only; no host, protocol, restore, or canonical changes.
  Coverage: new `logic-go/attention_message_reveal_test.go` (short block fully
  visible and bottom-aligned; long block fills pane from first message row),
  existing attention/focus Go tests, and host `245-attention-focus-row.sh` /
  `062-m6-session-attention.sh` PASS.
## Titlebar dot shows a new build generation is ready (2026-12-30)

- Owner follow-up: automatic fallback is desired, plus a small titlebar
  indicator left of the window controls showing a new generation is ready.
- Fix: launcher now exposes `TRICH_BUILD_GENERATION_ID` and
  `TRICH_BUILD_GENERATION_ROOT` to the host (`hostEnv`, never to the service).
  A heap-allocated `HostBuildGeneration` on the host polls `<root>/active` (at
  most every 250 ms, plus event-loop wake timeout) and only treats an active id
  different from the running generation as ready when its `trich`,
  `trich-service`, and `trich-host` files are all executable regular files.
  The titlebar draws a small accent (`prompt_border`, hover `background` +
  `text_emph`) dot right next to the window controls: immediately left of
  Restart normally (Assist/Calendar/Attention shift one slot left), and with
  the Assist sidebar open/toolbar moved to the main-pane edge, in the base slot
  right of the spacer above Assist and immediately left of Minimize (existing
  window-control/Calendar/Assist geometry unchanged when the dot is hidden).
  Hover shows
  `restart for new build`; click invokes the normal Restart guard/path
  (`host_quit_request(h,1,src)`), so the newly active generation is picked up
  by the launcher's existing generation-aware re-exec. Active equal to running
  or an incomplete candidate hides the dot. Row-0 visual hash includes ready
  id/hover state so partial redraw updates the dot without forcing full frames.
  Host struct growth is one pointer (heap state) to avoid enlarging the already
  large stack-allocated Host in unit tests.
- Coverage: `host-wayland/tests/270-build-generation-indicator.sh` (newer
  complete active dot ready log/click geometry left of Restart and right of the
  sidebar spacer left of Minimize/Restart exit 7, current active and incomplete
  candidate hidden/no-op), C `test_build_generation_indicator`
  in `host-wayland/tests/host_unit_tests.c` (geometry/draw ink/hover/poll
  transitions/click), launcher `TestHostEnvExposesGenerationIndicatorContext`,
  plus existing generation fallback tests.

## Remove all legacy M- key tokens (2026-12-30)

- Owner: Trich is new and has no external legacy users, so all Emacs-style
  `M-` key aliases are removed rather than retained for compatibility. Live xkb
  input already emits canonical `A-` tokens; redo remains `C-x C-r`/`C-x r` and
  mark set remains `C-space`/`C-@`.
- Removed `M-` token acceptance from host key tables/routing (`host_commands`,
  `host_prompts`, `host_clipboard`, `host_input`, `host_shell`, `host_compare`,
  `host_markdown`), slice editor key routing, Go editable core/editops/output
  routing, and updated all tests/scenarios/docs/scripts to canonical `A-`
  (or `C-x C-r`/`C-@`) keys. Invalid `M-F8`-style rejection tests remain as
  proof that M- tokens are no longer accepted.
- Covers: host 218/109/118/233/139/073/111/194/100 suites (including existing
  baseline notes), Go `go test .`, and node editor-keymap/editkeys/query-replace
  checks.

## Remove legacy C-x a attention shortcut (2026-12-30)

- Owner request: remove `C-x a`. The Code Overview buffer remains on `A-g o`
  and the unbound legacy command `attention show`; `C-x a` is no longer a
  shortcut, pending-prompt passthrough, or profile default. Tests using
  `key C-x a` migrated to `key A-g o`/`attention-buffer open`; profile-binding
  fixtures use a neutral free key (`C-x p`).
- Coverage: attention/overview tests `062`, `092`, `102`, `156`, `245`, `264`,
  and global-key matrix `194` PASS.

## Prevent duplicate buffer names across open/restore (2026-12-30)

- Restart auto-save wrote a restore file containing two modified editable
  buffers both named `md` (opened from different directories with the same
  short display name); restore load rejected the duplicate whole-file and
  trich failed closed. The duplicate-load check is existing policy, so the fix
  prevents the saver from ever creating such a file.
- Buffer names are now unique by construction on open: a colliding display
  name keeps the core path name, then the absolute path, then a deterministic
  suffix; restore `restoreBuffer.path` additively preserves the canonical
  workspace-relative file path when a short display name resolves elsewhere
  under the launch root (relative only, no raw absolute path persisted), so
  reopening a restored short name matches its real file. `restore-save`
  validates buffer names before encoding and returns `restore_write_failed`
  without replacing the existing file on duplicates/empty names.
- Coverage: `logic-go/buffer_name_collision_test.go`
  (`TestOpenFileDisplayNameCollisionKeepsUniqueBufferNames`,
  `TestRestoreSaveRejectsDuplicateBufferNames`,
  `TestRestoreRejectsInvalidBufferAbsPath`) and full `logic-go` package tests
  PASS.

## Drop Describe Bindings Profile group; classify by effective scope (2026-12-30)

- Owner feedback: profile-config bindings looked like shared global init
  bindings, making the `Profile` section misleading; drop the `Profile`
  binding group and group strips only by effective scope (`Mode` then
  `Global`).
- Classification: configured profile bindings use `n_surfaces > 0` -> `Mode`
  (surface-scoped) else `Global` (unscoped/global), still participating in
  same-key override precedence before built-in rows. Built-in global commands
  stay `Global`; surface/mode-specific built-ins and local rows stay `Mode`.
  The metadata `Profile:` field still shows the active profile name; no
  `Profile` section heading is emitted.
- Coverage: `host-wayland/tests/218-describe-bindings.sh` (order Mode < Global,
  no Profile section, unscoped C-c t global profile binding listed in Global,
  duplicate check) and `231-profile-scoped-bindings.sh` (scoped q -> quit in
  Mode, no Profile section, mode q bury overridden).

## Remove C-x B/F history shortcuts; color C-h B keys by scope (2026-12-30)

- Owner: buffer ring (`C-x b`/`C-x A-b`) handles view switching; remove the
  default `C-x B`/`C-x F` history shortcuts. `history back`/`history forward`
  commands and service `history` op remain available unbound for scripts/A-x.
- Owner: color Describe Bindings key columns by effective scope so Mode vs
  Global is visible while scrolling: Mode keys use `syntax[SYN_KEYWORD]` and
  Global keys use `syntax[SYN_STRING]`, while command/description columns stay
  primary text.
- Coverage: `host-wayland/tests/236-keymap14.sh` (C-x B/F now unbound with no
  history request), `050-m5.sh`/`243`/`261` migrated to unbound history
  commands where history behavior is tested, and `218`/`231` for colored
  grouping/Profile-section removal.

## Code Overview stale running glyph + blank-row click (2026-12-30)

- Owner feedback: Code Overview session rows sometimes showed the running
  dotted circle after the agent had finished its turn, and clicking blank space
  below the rows produced an error.
- Root causes: (1) live Code `Status`/`Prompt.Active` stayed `busy` when the
  completion event was missed across an SSE reconnect or when a restore saved a
  mid-turn busy view whose agent later finished while Trich was closed; the
  adapters' authoritative read-only `ActiveSessions()` / `GET /session/active`
  was only used for Code Sessions history rows. (2) `host_attention_hit_at`
  returned a hit with `index = -1` for display rows past the last session row
  (and for an empty overview), so `host_attention_pointer_click` yelled
  `Attention changed; no action taken`.
- Fix: HTTP/SSE adapter emits a complete `__adapter.active` snapshot (sorted
  active session ids) on every SSE connect/reconnect before consuming stream
  events (short 3s timeout, errors ignored). Service reconciles live Code views
  against that complete snapshot: stale busy/running/prompt-active clears to
  idle via `extSetIdle` (recording `last_turn:"ok"`/ready attention) and an
  idle view is promoted to busy when the server still reports active; explicit
  error/stopped states, pending placeholders, queued prompts, permissions and
  questions are preserved. Malformed/incomplete snapshots are ignored.
  `host_attention_hit_at` now returns `0` unless the display row maps to a real
  selectable row, so blank clicks fall through normally with no yell.
- Coverage: `logic-go/code_overview_stale_status_test.go`
  (`TestAdapterActiveSnapshotClearsStaleBusyAndPromotesActive`,
  `TestAdapterActiveSnapshotRestoresFinishedTurnAsIdle`),
  `logic-go/internal/opencodehttp/opencode_http_test.go`
  (`TestHTTPActiveSnapshotOnSSEConnectAndReconnect`), extended
  `host-wayland/tests/264-code-overview-sessions.sh` (blank click below rows
  activates nothing and does not yell); full `go test . ./internal/opencodehttp`,
  `restore-check.mjs`, `062`, `264`, and `271` PASS.

## Global init unsafe warnings include the specific reason (2026-12-30)

- Rejected global init config (`${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json`)
  launch/restart warnings and doctor diagnostics now include a secret-free
  `reason` explaining which check failed: directory/file mode (`755`/`666`),
  owner uid vs current uid, wrong file type, missing/dangling/looping symlink
  target, or declarative parse/schema message. The generic issue text and
  `global_init_invalid` warning/exit behavior stay unchanged; doctor JSON adds
  `globalInit.reason` and shorthand/doctor text includes `reason: ...`.
- Go `evaluateGlobalInit` (`logic-go/internal/launcher/init_config.go`) and JS
  `bin/trich-init.mjs` implement the same reason strings/checks; coverage is in
  `logic-go/internal/launcher/global_init_test.go`,
  `bin/trich-profile-config-check.sh`, and updated `bin/trich-check.sh` launch
  warning greps.

## New-build highlight integrated into Restart icon (2026-12-31)

- Owner request: fold the separate titlebar new-build dot into the Restart
  window control, using the same colour highlight.
- Fix: when a newer complete build generation is ready, the Restart glyph
  itself draws in the accent colour (`prompt_border`; hover
  `background` + `text_emph`, matching the old dot), and its hover tooltip
  stays `restart for new build`. No separate dot is drawn and no extra
  toolbar slot is reserved, so Assist/Calendar/Attention remain in their
  normal positions (including with the Assist sidebar open); the highlight
  follows the moved Restart control at the main-pane edge. Clicking still
  invokes the normal Restart guard/path (`host_quit_request(h,1,src)`), so
  the launcher picks up the ready generation. Active equal to running or an
  incomplete candidate leaves Restart in the regular `text_primary` style
  (see titlebar icon weight decision below).
  `host_generation_control_*` geometry/hit/action helpers remain as aliases
  of the Restart slot so `click-control generation` and the
  `build_generation_control` log stay usable; the row-0 visual hash still
  includes ready id/hover so partial redraw recolours the icon.
- Coverage: `host-wayland/tests/270-build-generation-indicator.sh` (restart
  highlight geometry/click/tooltip, moved-restart sidebar geometry, current and
  incomplete hidden/no-op), C `test_build_generation_indicator` in
  `host-wayland/tests/host_unit_tests.c` (restart-slot geometry/zoom/sidebar,
  accent ink on Restart with no separate dot, hover background,
  poll/click transitions), and existing generation fallback tests.


## Single-pane pane max closes the Assist sidebar (2026-12-31)

- Owner request: when only one pane is open and the Assist sidebar is visible,
  `pane max` (`C-x 1`) should close Assist since the single-pane layout is
  already maximized.
- Fix: `host_assist_close_for_pane_max` checks the current service layout has
  at most one pane and Assist is enabled, then calls the existing
  `host_assist_set_enabled(..., "off")` path so layout, visibility, safe
  `host_assist` logging, and `trich-window-state/v1` `assist` persistence stay
  consistent. Both host pane-max entry points call it: the command registry/key
  path (`pane max`, `C-x 1`, command palette) and the script `pane max` handler.
  The service request is still sent unchanged, Assist already closed is a
  no-op, and multi-pane `pane max` keeps Assist open as before.
- Coverage: `host-wayland/tests/116-assist-sidebar.sh` (single-pane script,
  `C-x 1` and command max close Assist and persist `assist=false`; multi-pane
  max leaves Assist open; a following single-pane max closes it), plus `074`
  and `073` pane/command regressions PASS. Host-only; no service/protocol/
  restore changes.

## Markdown list spacing around nested blocks (2026-12-31)

- Owner feedback: in Code-buffer Markdown, numbered list items with indented
  points underneath had a good blank row after the numbered line but the next
  numbered line sat tight under the previous item's indented points.
- Fix: the shared Markdown list renderer now emits a blank `mdRendered` row
  before a following item when the previous item has nested/extra blocks,
  mirroring the existing gap between an item's own blocks. `mdParseList` also
  preserves source blank separators as `blankBefore` on the next item so loose
  item lists get the same gap while tight simple lists stay compact. Affects
  Rich Markdown and Code message/tool Markdown through the shared renderer;
  no protocol/host changes.
- Coverage: `logic-go/markdown_test.go` (`TestMarkdownNestedListSpacing`),
  `logic-go/code_markdown_test.go` (`TestCodeMessageNestedListItemSpacing`),
  and full `logic-go` `go test .` PASS.

## Code buffer prompt stays drawn in its pane across focus switches (M8-T42, 2026-12-31)

- Owner feedback: a Code buffer prompt (Code Prompt/Steer and the built-in New
  Code Session `code-new` draft) vanished when `C-o` focused another existing
  pane in a split; it should always stay attached to and visible in its owner
  pane.
- Root cause: `host_prompt_owner_sync()` parked any active `code-prompt` /
  `code-steer` whenever the active pane view changed, removing it from the
  owner pane even though that pane remained visible; separately
  `host_code_new_sync_ui()` cleared `code_new_editing` whenever the focused
  view was not `code-new`, hiding and unloading the draft until focus returned
  and reloaded the service draft.
- Fix: focus-only changes no longer park/cancel Code input prompts or clear a
  live `code-new` draft. The prompt remains attached to its owner view and is
  still rendered in that view's pane; `host_prompt_focused()` /
  `host_code_new_focused()` gate input to the focused pane, while the service
  bottom inset tracks the prompt owner pane even when unfocused. Prompt slots
  still park/restore when another view's parked prompt must become active, and
  `code-new` host state is forgotten only when its service view closes or a
  transient overlay replaces it. Panel render keys include focus state so the
  owner pane redraw/emits panel logs on focus transitions without changing log
  format.
- Coverage: new `host-wayland/tests/275-prompt-stays-across-panes.sh` (regular
  Code Prompt across `C-o` to an existing `a.txt` pane, and New Code Session
  draft across `C-o` to an existing Code Overview pane: panel stays drawn,
  no park/restore/cancel/reopen/reload, other-pane typing isolated, returning
  continues at same text/cursor) plus updated `243`/`261` and focused host
  suites (`243-code-new`, `264`, `129`, `167`, `244`, `099`, unit 4284/0)
  PASS; host-only, no service/protocol/restore changes.
## General in-view C-s jump search + Buffers `f` removal (2026-12-31)

- Owner direction: general `C-s` search should work "all over the show",
  starting with Code Overview, Code buffers, and Buffers; jump-search semantics
  (not filter), highlighting on day one, and those three views in the first
  pass. Also removed the `f` Buffers filter alias: `/` is the only Buffers
  filter key (`f` is unbound there).
- Implementation: one window-only `HostViewSearch` session (`host_view_search`
  state in `host_internal.h`; helpers in `host_special_views.c`; search bar
  reuses `host_search_bar_state`/drawing; match finder/highlight helper in
  `host_render.c`). Host-rendered Buffers/Code Overview search local rows
  (mode/name/path; attention line and session titles); Code transcript search
  reuses async `workspace-search` `lines` for the focused view, routes results
  by tracked request id in `host_search_poll`, and applies matches via existing
  `code-row` `select` so service selection/reveal remains authoritative.
  Current match uses `prompt_border`, other visible occurrences `selection_bg`.
- Semantics: `C-s` opens forward search and `C-r` opens backward search at the
  active pane modeline; literal case-folded query; `C-s`/`C-r` cycle in the
  chosen direction **without wrapping** (owner follow-up: stop at the view
  end like editable-buffer search; failed/red bar, keep the current match,
  opposite direction recovers from there); `C-g`/`Escape` cancel restoring
  origin selection/scroll; `Enter` accept; `Backspace`/`C-w` edit; other keys
  exit keeping the current match and run normally. List search matches one row
  at a time (first matching field/text per row); Code transcript cycles the
  service-returned match rows. No query/row text in logs or snapshots.
- Verification: `host-wayland/tests/276-view-search.sh` PASS (Buffers,
  Code Overview, Code transcript; repeat/cancel/accept/no-match; no-wrap stop
  at first/last match; C-r backward-open; `f` vs `/`; PPM prompt-border
  highlight pixels in all three views), updated `095-buffers-modehelp.sh`
  PASS, focused host subset (`148`, `160`, `181`, `226`, `227`, `230`, `264`,
  `266`, `269`, `270`, `272`, `275`) PASS. Host-only; service protocol/
  contracts/restore and editable-buffer isearch unchanged.

## Key Bindings buffer in-view search (M8-T48, 2026-12-31)

- Owner follow-up: `C-s`/`C-r` jump search should also work in the Key
  Bindings buffer (`C-h B` / `describe bindings`).
- Added `HOST_VIEW_SEARCH_DESCRIBE_BINDINGS` (`scope=keybindings`) to the
  existing `HostViewSearch` session and shared search bar: matches binding body
  rows (`KEY`/`COMMAND`/`DESCRIPTION` and Mode/Global section rows; pinned
  metadata rows excluded), reveals the matched row by scrolling the
  Code Overview-style body (`HOST_DB_PINNED_ROWS` stay pinned), highlights all
  visible occurrences with the same `prompt_border`/`selection_bg` styling,
  restores origin scroll on cancel, supports `C-r` backward-open search, and
  keeps the no-wrap stop-at-end/beginning behavior (failed bar, opposite
  direction recovers). No selection mutation beyond scroll; logs remain
  query/row-text free (`view_search` logs query_len only).
- Coverage: new `host-wayland/tests/278-keybindings-search.sh` (open Key
  Bindings, C-s match/scroll/highlight, C-g restore origin scroll, no-wrap end
  stop + C-r recover, End-origin C-r backward-open, Escape restore, no-match
  failed, PPM prompt-border highlight pixels, query non-leak); existing
  `276-view-search.sh`/`095`/`218`/`230` unaffected and PASS.

## View search C-r backward-open + no-wrap stop (M8-T46 follow-up, 2026-12-31)

- Owner follow-up: `C-r` should work for these views too, and repeat search
  should stop when it reaches the view end like editable buffers (no wrap).
- `C-r` now opens backward search from the origin row when view search is
  inactive (in active search it still repeats backward); `C-s`/`C-r` no longer
  wrap in Buffers, Code Overview, or Code transcript search. Reaching the
  first/last match sets the failed/red bar, keeps the selection on that match
  (with match position retained for the opposite direction to recover), and
  query changes still search from the origin and restore origin selection on a
  miss. `view_search_status` adds `direction=forward|backward`.
- Coverage: extended `host-wayland/tests/276-view-search.sh` (Buffer and Code
  C-s past end stops at last match without moving selection and recovers via
  C-r; C-r past start stops at first match; C-r opens backward search and picks
  the prior match in Buffers and Code; existing three-view/search/highlight
  assertions still PASS). Host-only.

## Key Bindings search case-insensitive + view-wide origin (M8-T53, 2026-12-31)

- Owner report: searching for `f8` in the Key Bindings buffer mostly failed;
  asked whether matching was case-sensitive and required any case.
- Case handling was already ASCII case-insensitive (`host_view_search_find_ci`
  folds both query and row text), and the regression now proves lowercase `f8`
  matches an uppercase `F8` binding row. The "mostly fails" cause was the
  scroll-only origin: Key Bindings set the search origin from the current
  scroll top, so after scrolling past a match, `C-s` had no match at/after the
  origin (no wrap) and failed. Key Bindings now uses the view's top binding row
  as the forward origin and the last body row as the backward origin,
  independent of current scroll; `C-g`/`Escape` still restores the original
  scroll. `C-s` scans from the top, `C-r` from the bottom, and repeat keys
  still stop at the first/last match without wrapping. (Origin detail revised
  by M8-T55: origins are the visible pane edges, not the whole view ends.)
- Coverage: extended `host-wayland/tests/278-keybindings-search.sh` (profile
  `F8` binding; lowercase `f8` and uppercase `F8` match the same row; a search
  launched at bottom scroll finds a match above the old scroll origin; all
  existing match/scroll/cancel/no-wrap/C-r/highlight assertions PASS).
  Host-only.

## Key Bindings pane-edge origins + Options in-view search (M8-T55, 2026-12-31)

- Owner direction: searching in a scroll-only buffer should start from where
  they are, and `C-r` should search upward from the row at the **bottom of the
  pane**; also add the same in-view `C-s`/`C-r` search to Options.
- Key Bindings: origins are captured from the visible body viewport at search
  open instead of the fixed whole-view top/bottom rows. `C-s` starts at the
  top visible body row and scans downward; `C-r` starts at the bottom visible
  body row and scans upward (pinned metadata rows stay excluded; view
  first/last binding rows remain no-wrap bounds). Original scroll is restored
  on cancel.
- Options: added `HOST_VIEW_SEARCH_OPTIONS` (`scope=options`) to the shared
  `HostViewSearch` session/search bar. Matching scans each option row's
  displayed line (name, display value, type, source/shadow marker; sensitive
  values stay redacted and unsearchable; pinned header and expanded detail
  rows excluded) with ASCII case folding. `C-s`/`C-r` use the current selected
  option as origin and move selection through matching rows via
  `host_options_select_index` (normal ensure-visible/scrollbar sync), highlight
  visible matches, stop at the first/last match without wrapping (failed bar,
  opposite direction recovers), and restore origin selection/scroll on cancel.
  `Escape`/`C-g` cancel search before closing Options; other keys exit search
  and then run Options actions normally.
- Verification: updated `host-wayland/tests/278-keybindings-search.sh` (pane
  top/bottom edge origins: bottom-scroll `C-s` fails above pane, `C-r` finds
  above pane; mid-scroll `C-s` finds below pane, `C-r` stops at bottom visible
  row; lowercase `f8`/uppercase `F8` same-row match) and new
  `host-wayland/tests/280-options-search.sh` (case-insensitive value match,
  selection/scroll reveal, C-s/C-r no-wrap stops, C-r backward-open, cancel
  selection/scroll restore, no-match failed, PPM highlight pixels, query/
  sensitive-value log non-leak). Host-only; no service/protocol/restore changes.

## View search C-g/Escape cancel priority in Code buffer (M8-T57, 2026-12-31)

- Owner report: in a Code buffer, `C-g` failed to end in-view search.
- Root cause: view-search key dispatch sat after context-menu, visual-selection
  and pending-prefix `C-g`/`Escape` handlers in `host_apply_key_seq_impl_raw()`;
  after a Code text drag (active host visual selection) or context menu, `C-g`
  was consumed clearing the selection/menu while search stayed active. Also
  physical `Escape` in a non-special view went through `handle_key_event`'s
  direct quit-request branch before reaching search cancel (script `key
  Escape` bypassed that branch).
- Fix: moved the modal `HostViewSearch` active-key dispatch to the top of
  `host_apply_key_seq_impl_raw()` (before context menu, visual selection,
  pending prefix, prompt/search/reserved handling) so `C-g`/`Escape` and local
  search keys always act on active view search first; non-local keys still
  exit search keeping the match and then continue. Added `!host_view_search_active`
  and `!host_visual_active` guards to the physical-Escape quit branch so
  physical Escape clears search/visual selection instead of starting quit.
- Coverage: new `host-wayland/tests/282-code-search-cg.sh` (normal C-g, Code
  drag visual selection + C-g, context menu + C-g, physical `rawkey 1` Escape
  + status, in-flight `keys p a r s e r C-g`; asserts no `host_quit`, all end
  search) PASS; `276`, `278`, `280`, `108`, `194` PASS. Host-only.

## Code stream event deltas + background stream throttle + watcher idle CPU (M8-T59, 2026-12-31)

- **Code stream compact update events:** `view-deltas-v1` (previously only
  negotiated for compact `apply` responses) now also compacts coalesced
  `update` events for stream deltas (`session.text.delta`,
  `session.reasoning.delta`, `session.tool.input.delta`) confined to one
  existing external view. The event carries `view_delta` with `seq`,
  `active_view`, the rebuilt `SurfaceView` entry, `layout`, and `domain`
  instead of a full windowed view; any mix of events/views, structural/focus/
  status changes, or non-delta events still falls back to the authoritative
  full snapshot. `service-client.c` applies the same delta shape on both
  response and update-event paths (entry patch, layout rebuild, domain
  replace). Non-cap clients are unchanged.
- **Background stream throttle:** delta-only updates targeting a Code view not
  shown in any pane coalesce over `120 ms` (~8 Hz) instead of the `16 ms`
  frame-scale batch window; focused/visible Code panes keep `16 ms`. Full
  snapshots/status transitions are not slowed.
- **Stream pending text:** deferred delta buffering now appends only the new
  suffix and materializes `p.Text` once on flush (preserving the `pendingBase`
  overwrite rule when `text.ended` wins in the same batch) instead of copying
  the whole running text into the pending buffer and then again into a string.
- **Dir watcher idle cost:** full scans derive the immediate-entry snapshot in
  the same walk (when no excludes are active), avoiding a second top-level
  stat pass; flat listings (no visible subdirectories) skip recursive full
  scans and poll top-level entries only; watcher hashing uses FNV-128a and raw
  mode encoding rather than SHA-256 + mode strings; a full scan that just
  refreshed immediate state pushes the quick-poll schedule out rather than
  duplicating the same top-level stat work.
- **Verification:** `go test .` full PASS; new
  `TestServiceExternalStreamDeltaPublishesCompactEvent`,
  `TestDeferredTextEndedOverridesPendingDeltas`,
  `TestDirWatchFullDerivesImmediateSnapshot`,
  `TestDirWatchFlatListingSkipsRecursiveScan`; `snapshot-hotpath-check.mjs`
  (non-bench + `--bench`) PASS; `service-responsive-check.mjs` (non-bench +
  `--bench`) PASS; host unit tests 4411/0; host `020`/`061`/`224` PASS; scratch
  C delta-apply check against `service-client.c` PASS.
- **Measured (`snapshot-hotpath-check --bench`):** 5000-delta burst event bytes
  938,870 -> 165,952 (-82%), update events 78 -> 26, burst CPU 240 -> 210 ms;
  active burst event bytes 10,830 -> 7,755 (-28%); heavy background stream CPU
  110 -> 90 ms/s.
- **Measured (`service-responsive-check --bench`):** concurrent stream payload
  2,141,975 -> 912,574 bytes (-57%), publishes 134 -> 59 (11 compact delta
  events), CPU noise within range (4.07 -> 4.16 s for the combined Dir/stream
  workload); flat large-root watcher soak CPU 380 -> 190 ms / 3 s (12.7% ->
  6.3%), quick checks 1 -> 0, idle publishes 0; deep 40k-file watcher soak
  remains ~0.7% CPU.

## Search-bar prompt polish + keep highlights on failed view search (M8-T62, 2027-01-01)

- Owner request: when repeated `C-s` hits the end of a buffer the prompt turns
  orange (failed) and visible match highlights disappeared; keep those
  highlights. Also make the search prompt a bit bigger and add an underline
  like other prompts matching the prompt colour.
- Highlights: `host_view_search_draw_matches` no longer gates on
  `have_match`; it draws all literal case-folded occurrences whenever view
  search is active with a query, marking the current match only when
  `match_valid` coordinates are live. End-of-view failures (failed/red-orange
  bar, last match still selected, opposite direction recovers) therefore keep
  visible matches highlighted; no-match queries with zero occurrences still
  draw none. Editable-buffer service search highlight behavior/map remains
  unchanged.
- Search bar: shared `host_search_bar_draw_bar` scales the query prompt up to
  `HOST_SEARCH_BAR_PROMPT_SCALE` 1.25 within the available modeline row using
  FreeType base ascent/descent metrics (adaptive shrink/clamp to avoid clipping
  for low line heights or zoom), vertically centres it, and draws a full-width
  1-logical-px bottom underline border in the prompt colour (`prompt_border`
  normally, `SYN_ERROR` when failed). Geometry/hit regions are unchanged; log
  adds `prompt_scale` and `underline_h` while keeping existing fields/source
  suffix stable. Applies to the shared search bar (view search and editable
  search bar rendering).
- Verification: new `host-wayland/tests/283-searchbar-style.sh` (default
  line-height 1.5: `prompt_scale` > 1.1, underline pixel row equals
  prompt_border on match and SYN_ERROR on failed, scaled glyph ink present,
  failed-end visible highlight pixels retained versus no-match frame) PASS;
  `230`/`276`/`278`/`280`/`282` PASS. Host-only; no service/protocol/restore
  changes.

## View-search prompt stale pixels after C-g on failed search (M8-T63, 2027-01-01)

- Owner report: after the failed-search highlight retention change, `C-g`
  appeared to fail in one case — the orange prompt stayed on screen.
- State was clearing (`view_search.active=0`), but partial dirty-row redraw did
  not repaint the active pane's modeline row because `host_scene_build_rows()`
  only hashed `search_bar_target` (editable/Go service search bar), not the
  non-editable `HostViewSearch` bar state. When cancelling a failed search
  restored the same origin selection/scroll (e.g. search match on the origin
  row), the pane hash was unchanged and the stale bar pixels remained.
- Fix: mix `view_search_bar_target` (active + target valid + active pane) plus
  query/qlen/failed/have_match/match_valid/match_row/field/col/count/backward
  into `pbase` for that pane, so opening/editing/failing/cancelling/highlighting
  view search dirties the modeline and matched rows and partial redraw matches
  full redraw byte-for-byte.
- Coverage: extended `host-wayland/tests/283-searchbar-style.sh` with same-row
  failed search + C-g cancel steps and a `--full-redraw` parity run; asserts
  partial redraw is used (`full=0`) and all step PPMs (including the cancelled
  failed prompt frame) equal full-redraw output; plus `276`/`278`/`280`/`282`/
  `230`/`095` PASS. Host-only; no service/protocol/restore changes.

## View-search quiet exit keys + double-C-s previous-term recall (M8-T64, 2027-01-01)

- Owner requests: habitual low-risk exit keys such as `C-f` after searching (`xx`) exited search but showed the shrug in read-only views; and after a valid search exit, double `C-s` should recall the previous search term.
- Quiet exit: the modal view-search exit path now sets a one-dispatch `view_search_exit_noshrug` flag when a non-local key accepts/keeps the match; `host_key_empty` checks it and returns quietly with `reason=search_exit_noop` instead of calling `host_shrug_show`/`host_yell`. Bound underlying keys still execute normally; flag clears at the start of every key/text dispatch and after use.
- Recall: `Host.view_search_last_query` stores the last non-empty query accepted via `Enter` or non-search exit; cancelled searches keep the previous term. With view search active and query empty, `C-s` or `C-r` recalls that term, searches in that direction, and skips the current match row (`recall_skip` bumps the origin row +1 forward / -1 backward for local and Code rows, with backward pick handling negative origin as no-match). `C-r` recall is the backward mirror; cancel still restores the origin.
- Coverage: new `host-wayland/tests/285-view-search-exit-recall.sh` (Buffers and Code `C-f` quiet exit no `host_shrug`, double `C-s` recall skipping current row, end-stop failed recall, cancel not overwriting last term, Code async recall) PASS; `100`, `194`, `230`, `276`, `278`, `280`, `282` PASS. Host-only; no service/protocol/restore changes.

## Code prompt scrollbar viewport alignment (M8-T68, 2027-01-01)

- Owner report: in Code buffers the scrollbar was hidden under the Code Prompt/Steer panel while transcript content was already shifted up above it.
- Root cause: the bottom-anchored prompt panel reserves real transcript rows (`view-inset` plus host `content_rows -= shift`), so rendered content ends at `content_bottom` above the panel, but scrollbar geometry still used the full pane bottom `y1` and drew its track/arrows/thumb underneath the panel (which is painted later). Pane scrollbar pointer hit-testing also omitted the prompt reservation entirely and used unadjusted visible rows, so thumb/max mapping mismatched the drawn bar and clicks in the prompt strip were captured as scrollbar clicks.
- Fix: added shared `host_pane_content_viewport()` (`host_commands.c`, declared in `host_internal.h`) computing `content_y0`/`body_y0`/`content_bottom`/visible rows for the bottom Code Prompt/Steer panel, inline confirm rows, goto-line band and Dir pinned header; `host_render.c` uses it for both pane drawing and scrollbar geometry (`sb_y1 = content_bottom`, so track, arrows, thumb travel and horizontal bar end above the panel), `host_input.c` uses it for scrollbar hit-testing/drag with the same reduced visible rows. Pointer dispatch now tries `host_scrollbar_pointer_click` before prompt-panel outside-click absorption so the visible scrollbar remains clickable while panels are open (panel-internal clicks still win because the bar no longer overlaps the panel).
- Coverage: new `host-wayland/tests/286-code-prompt-scrollbar.sh` (prompt open/multiline panel geometry, top/bottom arrow hit actions and reserved `max=20/21`, bottom-arrow PPM ink above the panel, prompt-strip click reaches prompt with no scrollbar log, close restores full-height bar, token non-leak) plus `246`/`167`/`115`/`263`/`275`/`261`/`243`/`202`/`158`/`129`/`102`/`178` and host-unit 4478/0 PASS. Host-only; no service/protocol/restore changes.

## Code-buffer context-menu Remove From Here (M8-T69, 2027-01-01)

- Owner report: the Code buffer right-click menu was missing Bred's
  `Remove From Here` item added by `removeFromHere` in Bred's Code mode.
- Parity: the item appears only on Code user message rows (the content row
  and its `user-meta` timestamp/agent row), after `Copy As Markdown` and
  `View JSON` and before `Prompt`/`Interrupt`/run actions. It is disabled
  while the clicked Code entry is busy (`status=busy/running` or
  `prompt_active`), matching Bred's `enable: busy ? 0 : 1`; assistant/tool/
  status/prompt rows never offer it. Rows back the host check (kind and
  `part:` id) and the service re-validates the resolved part is a user message
  with a message id.
- Command/confirm: `remove from here` is a registered no-default-key Code
  command and requires a context-menu click target like `copy message`/`view
  message json` (`no_context`, no mutation otherwise). Activating it captures
  the clicked view and stable row id (not the mutable row index) and opens the
  inline yes/no confirm kind `code-remove-confirm` with Bred's exact text
  `Remove this prompt and everything after it? File changes are kept.` in the
  clicked pane. No/Escape cancel without a request and restore any parked Code
  prompt; yes sends `code-row` `remove-from-here` with the captured view/row id
  and restores the parked prompt after the request.
- Service/API: `code-row` action `remove-from-here` maps the row to its owning
  part/message (`externalPartForRow`/`externalPartMessageID`) and rejects
  non-messages (`no_message`), non-user rows (`not_user_message`), busy
  entries (`agent_busy`, message `Agent is busy`), unknown rows
  (`row_not_found`), and adapter errors without mutating state/seq. The live
  HTTP adapter implements the existing optional-interface pattern via
  `RevertMessage(sessionID, messageID)` in the opencodehttp package: `POST
  /api/session/<sid>/revert/stage` with `{messageID, files:false}`, then `POST
  /api/session/<sid>/revert/commit`, then reloads `/message` history into
  events. 409 maps to `ErrOpenCodeSessionBusy`, 404 to message/session-not-
  found sentinels, commit failure best-effort clears the staged revert
  (`DELETE .../revert`) and leaves the local transcript untouched, and a
  post-commit history failure maps to `ErrOpenCodeRevertCommitted` so the
  service drops the reverted suffix locally instead of leaving removed rows
  visible. Fixture-backed host tests emulate the same history cut by filtering
  fixture events before the clicked message.
- Reload/state: the service resets transcript-owned state (parts, part index,
  tool maps, dirty/render caches, revisions, retry/active-error/queued tail
  derivation) and replays the returned history events, preserving the live
  session's agent/model/provider/variant/thinking/title/status/reattach,
  permissions/questions, queued prompts/held maps, and row selection identity
  (reconciled against the new rows, pinned bottom); a successful action returns
  one snapshot (`view`, `message_id`, `removed_row_id`, `remaining_rows`) and
  publishes it. Success says `Removed`; busy yells `Agent is busy`; other
  failures yell `Remove failed: ...` (bounded/redacted). New logs
  `host_code_remove_confirm` / `host_code_message_remove` carry no prompt,
  transcript text, secrets, or tokens.
- Coverage: new `host-wayland/tests/287-code-remove-from-here.sh` (user content
  and meta items/order, assistant absence, busy disabled, confirm n/Escape/yes,
  remove stage/reload result and old-position absence, log redaction) PASS;
  `logic-go/code_message_revert_test.go` (user meta/content reload, metadata
  and queued-prompt preservation, assistant/unknown/busy no-mutation rejection,
  fixture history filtering) PASS; `logic-go/internal/opencodehttp/opencode_http_test.go`
  (stage→commit→history order, `files:false`, 409/404 redaction, commit-failure
  clear, post-commit reload failure) PASS; existing `266`/`268`/`269`/`184`/
  `097`, host-unit (`host_prompt_is_yesno` for `code-remove-confirm`), and
  focused Go tests PASS.

## Titlebar icon weight and close-x optical size (2027-01-01)

- Owner feedback: the buffer/modeline close `x` looked much smaller than the
  window close `x`, and the window close `x` plus other window/titlebar icons
  looked lighter/finer than regular icons.
- Fix: shared titlebar/chrome icon metrics in `host_internal.h`
  (`HOST_CHROME_ICON_STROKE_LOGICAL = 2`, `host_chrome_icon_stroke(sc)` and
  `HOST_CLOSE_X_RADIUS_LOGICAL = 5.5`, scaled by display scale and
  `host_font_zoom_scale`): at the 16px baseline the close-x glyph is radius 6
  logical px with a 2px stroke (a ~14px span matching regular modeline/mode
  icons and Bred's `x.svg` window box; scale 2 stays radius 11/stroke 4 so it
  fits the 2-cell close slot). Applied to the shared close-x glyph (window
  close, modeline close, Dir header close), calendar, split, options cog,
  assist dashes, restart ring, minimize and maximize. Window titlebar controls
  now use `pal->text_primary` (matching calendar/options/split/attention and
  Bred `filter-clr-text`) instead of `text_dim`; restart keeps its
  `prompt_border`/`text_emph` ready-build accent, attention keeps
  `SYN_ERROR` when pending, and close controls never use red. The close glyph
  is centred in the visible slot/clip intersection (so the clipped Dir header
  right-edge slot still shows the full glyph), and titlebar chrome clips to the
  topbar row so enlarged icons do not paint into the first content row under
  the compact legacy line-height baseline. Slots, hit tests, hover fills and
  tooltips are unchanged.
- Coverage: updated `host_unit_tests.c` close-x mask/pixel/colour/titlebar-ink
  probes (4480/0) and `195-close-x-icon-match.sh` (new 50/176 ink counts,
  `text_primary`, dim-colour absence); `161`, `197`, `223`, `277`, `279`,
  `283`, `284`, `116`, `189`, `259`, `270`, `193`, `155`, `005`, `084`, `071`,
  `184`, `119` PASS; host-only, no service/protocol/restore changes.

## Close-x font-zoom parity with modeline/topbar icons (2027-01-01)

- Owner follow-up: after restart the buffer modeline close `x` still looked
  smaller than the window close `x` and other modeline icons (e.g. Code buffer
  modeline controls). Root cause: `host_draw_modeline_close_icon` took its
  scale as `int`, truncating the fractional `s * host_font_zoom_scale(h)` at
  non-integer font zoom (e.g. size_px=20 -> window close x scaled by 1.25,
  modeline close x stayed at 1.0), and the fixed 5.5*k radius did not track the
  regular modeline icon box (`line_h - modeline padding`), which grows faster
  with font zoom/display scale than the old fixed ratio.
- Fix: `host_draw_modeline_close_icon` scale is now `double`; new
  `host_close_x_box_px(h)` / `host_close_x_scale(h)` derive the shared close-x
  optical box from the regular modeline mode/save icon box (capped to the
  titlebar slot) and the shared glyph uses base box 14 /
  `HOST_CLOSE_X_RADIUS_LOGICAL = 6.25` + 2px stroke. Window close, modeline
  close, and Dir header close now use `host_close_x_scale(h)` and stay
  pixel-identical and equal in optical size to modeline mode/save icons at
  every font zoom/display scale (verified at size_px=20: window/modeline close
  x both 21x19, 109 ink px, modeline icon box 20; size_px=24: both 28x25,
  192 ink px, icon box 26; scale 2 default: 30x27, 208 ink px, icon box 28).
- Coverage: `host_unit_tests.c` `test_close_x_glyph_geometry` adds the
  non-integer font-zoom parity regression (4489/0); updated `195` compact
  baseline counts (17/66) across palettes/focus/hover/scale2; `161`, `197`,
  `223`, `277`, `279`, `283`, `284`, `270`, `116`, `189`, `259`, `193`, `155`,
  `005`, `084`, `071`, `184`, `119` PASS; host-only, no service/protocol/
  restore changes.

## Close-x titlebar size/padding restored (2027-01-01)

- Owner follow-up to M8-T77: after sizing the close `x` to the modeline icon
  box it matched the other icons but lost all padding; the previous titlebar
  close `x` size/padding was preferred. Fix: keep the fractional `double`
  scale fix from M8-T77, but restore the titlebar close-x optical size
  (`HOST_CLOSE_X_RADIUS_LOGICAL = 5.5`, stroke `2 * scale`, base ~14px at
  16px) and derive `host_close_x_scale(h) = display_scale * font_zoom` for
  window close, modeline close, and Dir header close. All three stay
  pixel-identical at every font zoom/display scale (size_px=20: 17x15,
  85 ink px; size_px=24: 19x17, 97 ink px; scale 2 default: 26x23,
  176 ink px) and keep the titlebar slot's proportional padding (e.g. 5px
  vertical/horizontal pad at size_px=24 in the 27px-high titlebar slot and
  2-cell modeline close slot). Removed `host_close_x_box_px`/base-box sizing.
- Coverage: host-unit 4489/0 (font-zoom parity regression updated to
  fractional 1.25 scale / 85 ink px and scale 2 176 ink px); `195` counts back
  to 50/176; `161`, `197`, `223`, `277`, `279`, `283`, `284`, `270`, `116`,
  `189`, `259`, `193`, `155`, `005`, `084`, `071`, `184`, `119` PASS;
  host-only, no service/protocol/restore changes.
