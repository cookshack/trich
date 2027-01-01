# Status

Updated: 2027-01-01 (Daily host Node-free verified (`trich-nodefree-check.sh` 30 checks); VC pull runs Bred `git-pull-with-name` PATH helper (neat `Shell: git-pull-with-name` title/buffer/command); `trich doctor --json` (`trich-doctor/v0`) + read-only cache-hygiene diagnostics; `trich-serve` startup/contract jobs in Go (no Node spawns); coalesced async catalog saves + lazy persisted-scan load (fresh hit ~8.9→5.0 ms, cold scan ~35→17.7 ms); FTS5 Code Sessions transcript search service op (`code-session action:"search"` + socket check; host search still local); shared cross-context symbol cache (~39→13 ms second context); background workspace FTS warm + conservative regex fast path (~15 ms warm first search vs ~51 ms cold; regex ~10.7 vs 47 ms); Code Assist sub lists grow to spare height past old 6/32-row caps with six-row floor, slim per-list scrollbars (track click/thumb drag) and interactive whole-sidebar bar; Single-invocation Go build for all commands incl. trich-opencode (~15 s→1.6 s warm, ~13.7→1.8 s incremental); persisted session-store scan cache in catalog SQLite (~47.8→9.4 ms fresh-context refresh); restore transcript seeding from local opencode.db (~4.4–5.6 ms for 96 parts before HTTP history); Go-native trich-opencode CLI/wrapper (Node no longer on production supervisor path; all 33 check sections PASS); FTS5 workspace fast path extended to subdirs/shallow/ASCII case-insensitive; Close-x font-zoom parity + titlebar size/padding restored: fractional double scale, window/modeline/Dir close x identical at the old titlebar optical size/pad (radius 5.5 + 2px stroke); SQLite session-store scan cache + direct typed rows + trich-dev watch batching; catalog SQLite persistent writer + packed symbol-cache writes; FTS5 trigram workspace-search fast path; Scrollbar gutter 18px / buttons 18px (short panes clamp to >=13px, tiny 15px) / arrow icons half-width 6px, double 6px+1px gap, single 8px / horizontal bar 18px / min thumb 22px; Titlebar icon weight + shared close-x optical size: ~14px/2px close-x shared by window/modeline/Dir, titlebar controls use regular `text_primary` instead of dim, thicker calendar/split/options/assist/restart/minimize/maximize icons, clip to topbar row; Code buffer `+` key opens fresh Code prompt like Enter/modeline `+`; Code prompt histories split strictly by prompt widget: `code-new` initial history only vs every `code-prompt`/`code-steer` chat history; Code message context-menu Remove From Here: user-only item after Copy As Markdown/View JSON, disabled while busy, inline yes/no confirm, opencode revert stage files:false + commit + transcript reload, busy/error no-mutation; Code prompt scrollbar viewport alignment: bar ends above bottom Code Prompt/Steer panel, hit/drag uses reserved rows; Scrollbar gutter 16px / icons bigger (half-width 5px, 5/6px tall) / horizontal bar 14px / min thumb 20px; Node-free Go ports of trich-contexts/trich-build/trich-serve, native supervisor owned stale/stopped cleanup, test stages 52/54 in-process Go; Go SQLite session-history batched previews + zero-copy symbol cache load; subagent background lane mark stays running; Top-bar attention indicator always visible: red pending/plain idle, click advances like A-g n or opens Code Overview, no-pending A-g n opens Code Overview; Bred top-bar Split icon + easy split; Top-bar attention indicator leftmost invariant + local-time clock; Code transcript meta rows keep per-message agent/model; Options modeline gear icon + overview indicator leftmost; Top-bar Options gear icon; Options lists all schema-known options; Top sampler metadata cache + subscriber-aware backoff; Editing hot-path micro pass; Wheel notches scroll three lines; Code Overview N opens new Code session in selected row dir; Viewcache split + cache invariants; Code Planner reminders via agent instructions; top-bar controls/icons scale with host font zoom; Inline y/n confirm font 1.2x + compact 2-row band; Coalesced async resize + skip duplicate window apply events; Bred `code question` command; Code Overview code-eyed robot icon; Deep-row O(1) lookup, end-scan previews, tail hash, Markdown width cache; Top COMMAND shortens HOME paths to ~; Hover tooltip flips right of the frame near bottom-left; Top pause STOPPED forces an immediate frame; Code streaming/snapshot/Markdown/toggle speed pass; Pane switches remember each view's own scroll/follow place; Ctrl+scroll zoom in/out; topbar press-drag moves window; Top-bar attention icon is a plain yell-coloured dot; Code thinking/detail toggles invalidate only affected blocks; Code Overview d confirms then closes buffer; Markdown list spacing around nested blocks; single-pane pane max closes Assist; full shell/compile output spool + PTY stdin/C-q + ANSI renderer; read-only output views; new-build Restart highlight; focused suites PASS)

## VC pull helper + neat output title (2027-01-01)

`C-x v u` (`vc pull`) now runs Bred's `git-pull-with-name` shell command from
PATH instead of an inlined ~500-byte shell snippet, so the shell output view's
title, transient buffer name, and stored command are just
`Shell: git-pull-with-name` (repeat pulls reuse that output view, matching
Bred's `SC: git-pull-with-name` reuse). Behavior stays the branch/upstream
remote lookup + `git pull` diagnostics; `host-wayland/tests/234-vc-bred.sh`
uses a deterministic `git-pull-with-name` PATH helper and asserts the helper
ran and the local origin fast-forwarded.

## Code Assist subagents filter persists across restart (2027-01-01)

The per-Code-buffer Assist running-only subagents filter now lives as additive
service state `subagents_filter:"active"` on the root Code external view,
mirrored in `domain.sessions[]` and saved/restored through the restore schema.
`code-config action:subagents-filter` accepts explicit `mode:"active"|"all"`,
resolves subagent sessions to their root Code view, validates/no-mutates bad
requests, and publishes the update; host Assist reads service state and fresh
hosts seed without clobbering. Coverage: `TestCodeSubagentsFilterServiceActionAndRestore`,
updated `243-code-subagents-filter.sh`, new `290-code-subagents-filter-restore.sh`;
host-unit and focused cases pass.

## Node-free host proof + doctor diagnostics + Go `trich-serve` jobs (2027-01-01)

- `bin/trich-nodefree-check.sh` puts a failing fake `node` first on PATH and
  verifies 30 production checks (launcher/service/host/Go supervisor/CLIs plus
  wrapper freshness rebuilds) never invoke Node.
- `trich doctor --json` additive schema `trich-doctor/v0` reports
  `node.required=false` and read-only bounded `cacheHygiene` metadata
  (code-sessions catalog, shared symbol caches, workspace-search-fts sqlite,
  per-buffer opencode backups: paths/presence/counts/bytes, no contents/no
  mutation/missing paths zeros).
- `trich-serve` `/startup` now runs in-process Go `internal/benchstartup`
  (native cold startup marker/warmup/runs/stats/JSON parity), and `/scenario`
  runs in-process `internal/trichcontract check` (byte-identical contract
  output to the Node oracle on repo/generated fixtures); Node spawns removed
  and fake-node lifecycle test passes.

## Async catalog persistence + lazy persisted-scan load (2027-01-01)

Catalog/scan mutations enqueue immutable dirty snapshots to a lazily-started
per-context coalescing writer (25 ms debounce / 200 ms max, generation-aware
dirty clearing, async retry backoff up to 5 s); restore-save/flush and
shutdown remain synchronous durability boundaries. Normal session create/
close/update no longer fsync on the serialized loop (burst enqueue ~0.16 ms;
close burst amortized one write). Catalog SQLite loads via direct typed reads
and store-scan JSON decodes only for candidate fingerprints matching live DB/
WAL; fresh-context persisted hit ~8.87→~4.99 ms (allocs 32,282→4,065), cold
scan ~34.96→~17.66 ms. Race/async-retry/path-change/rollback/nocgo tests PASS.

## FTS5 Code Sessions transcript search service op (2027-01-01)

`code-session action:"search"` indexes local `opencode.db` session messages/
parts + catalog metadata into an owned 0600 sidecar-free FTS5 index
`code-session-search-fts.sqlite` (schema v1) under runtimeDir, incremental by
store fingerprint/session update signature with caps (256 stores, 1000
sessions, 128 MiB index, 32 KiB transcript/session, 256 msgs/512 parts,
5 s default timeout). Returns bounded sanitized session rows with preview/
snippet/score/rank; missing/corrupt/unsafe/locked stores rebuild/fallback
safely; no container starts, workspace/restore writes, or query/transcript
leaks; CGO=0 unavailable fallback. `code-session-search-check.mjs` socket E2E
PASS (closed/live, escaping/case/diacritics/Unicode, subagents, dir/limit,
incremental update/delete, corrupt rebuild, unsafe symlink, read-only/no-leak).
Residual: host Code Sessions `/` prompt still uses its instant local substring
filter; async host wiring to this service op is a follow-up.

## Shared cross-context symbol cache + background workspace FTS/regex (2027-01-01)

- Symbol cache DB filename is now keyed by sorted canonical root-set + schema/
  version/provider (not context/work root), located under
  `$XDG_CACHE_HOME/trich/symbols/` (fallback `~/.cache/trich/symbols/`), with
  legacy per-context DB migration/removal, strict 0700/0600/nlink/ownership/
  symlink checks, SQLITE_OPEN_NOFOLLOW + inode revalidation, bounded 1 s busy
  retry, busy/locked vs corrupt/mismatch distinction and size bound/rollback.
  Second-context benchmark ~39.2→~13.2 ms warm (~3×), allocs ~1.46 MB/8.4k vs
  ~6 MB/30.8k; `symbol-index-check.mjs` PASS (shared/migration/race/lifecycle).
- Workspace FTS index has a debounced bounded per-context warm manager
  (hello/watcher/search triggers, min-gap/idle failure backoff, TryLock
  fallback, stopCh cleanup) so first literal search after warm is ~15.3 ms vs
  ~51.1 ms cold-build; conservative regex mandatory-literal extraction
  (regexp/syntax literal/intersection, ASCII case-fold non-ASCII candidates,
  exact matcher still authoritative) gives ~10.7 ms vs ~47.2/39.6 ms scanner
  for concat patterns; no safe literal falls back. Parity/fuzz/race/nocgo PASS.

## Code Assist sub list growth and scrollbars (2027-01-01)

Code Assist lists now grow past the old six-row window into spare sidebar
height instead of hiding subs behind the fixed cap: a two-pass measure/render
build allocates available rows after fixed content/footer/padding (six-row
floor kept for short panes, spare rows shared round-robin across active lists
up to each natural count; overall Assist scroll remains when even the floor
overflows). Section row counts are no longer capped at 32 for visibility, only
the visible slice is buffered, and rows past index 32 are reachable by
scrolling. Overflowing lists draw slim always-visible scrollbars in the right
gutter (status_bg track, text_dim thumb, text_primary hover/drag); track click
and thumb drag scroll that section (`host_scrollbar ... target=assist-section
pane=<key>`), wheel/script scrolling unchanged, and hit targets stay out of
row text. The whole-Assist mini bar is interactive too (`target=assist`).
Coverage: new `289-code-assist-subs-fill.sh` (800x600 grow/share/fit,
800x1200 all 40 rows past old cap, 800x400 six-row floor + section bars,
800x280 whole-sidebar bar click, track/drag/PPM/no-leak checks), host-unit
4489/0, focused `116`/`120`/`140`/`176`/`189`/`207`/`225`/`229`/`243`/`245`/
`257`/`260` PASS. Host-only; no service/protocol/restore changes. Details in
`DECISIONS.md` and `host-wayland/README.md`.

## Go build single-invocation + Go-native supervisor (2027-01-01)

`make -C logic-go build` now builds all commands (including
`trich-opencode`) in one `go build -o $(OUT_DIR) ./cmd/...` grouped target:
warm build ~14.9 s -> ~1.6 s, incremental source change ~13.7 -> ~1.8 s, no-op
~180 -> ~43 ms, cold-ish ~23.9 -> ~14.2 s, same binaries/build keys.
`bin/trich-opencode` is now a POSIX wrapper around Go
`cmd/trich-opencode` (all top-level/buffer CLI commands and service fallback
actions in Go; `.mjs` parity oracle only; all 33 `trich-opencode-check.sh`
sections + `per-buffer-container-check.mjs` PASS). Canonical merge-build
publishes `trich-opencode` too.

## Persisted session scan cache + restore transcript seeding (2027-01-01)

- `code-sessions-catalog.sqlite` schema v2 persists per-store `opencode.db` +
  `-wal` fingerprints and sanitized bounded session rows (v1 migrates): fresh
  service refresh ~47.8 -> ~9.4 ms on 300-session fixture; invalidation,
  corrupt/unsafe/v1/unknown-schema tests + nocgo PASS.
- Restored/reopened Code views seed transcript rows from local `opencode.db`
  (`opencode_seed.go`/`opencode_seed_sqlite.go`; bounded 64 msgs/512 parts/1 MiB/25 ms) before HTTP/SSE history
  resolves (~4.4-5.6 ms/op for 96 parts), reconciling with authoritative replay
  without duplicates; missing/corrupt/unsafe store, non-HTTP fixture, and
  `CGO_ENABLED=0` fall back; no token/transcript leaks.

## FTS5 workspace fast path subdir/shallow/CI (2027-01-01)

Workspace FTS5 fast path now covers subdirectory/path searches, `recurse=false`,
and pure-ASCII case-insensitive literal queries (non-ASCII/invalid-UTF8 files
always candidates; non-ASCII CI queries fallback), with shared workspace-root
index and schema v2 rebuild. Warm subdir ~5.7 ms vs 22.1 ms, shallow ~4.3 vs
14.7 ms, CI ~14.9 vs 43.5 ms; parity/fuzz/race/nocgo tests PASS.

## Close-x font-zoom parity + titlebar padding restored (2027-01-01)

The buffer modeline close `x` looked smaller than the window close `x` at
non-default font zoom; root cause was `host_draw_modeline_close_icon` taking
an `int` scale that truncated fractional `s * host_font_zoom_scale(h)`.
M8-T77 fixed the truncation but overshot by sizing close x to the modeline
icon box, which removed its padding; owner preferred the previous titlebar
size/padding. Final fix keeps the fractional `double` scale and restores the
titlebar close-x optical size (`HOST_CLOSE_X_RADIUS_LOGICAL = 5.5`, 2px stroke,
base ~14px at 16px) via `host_close_x_scale(h) = display_scale * font_zoom`.
Window close, modeline close, and Dir header close are pixel-identical at all
font zooms/display scales (size_px=20: 17x15, 85 ink px; size_px=24: 19x17,
97 ink px; scale 2 default: 26x23, 176 ink px) and keep the proportional
titlebar slot padding (e.g. ~5px pad at size_px=24). Coverage: host-unit
4489/0 (fractional-zoom parity regression 1.25 -> 85 px, scale 2 -> 176 px),
`195` counts 50/176, and `161`/`197`/`223`/`277`/`279`/`283`/`284`/`270`/
`116`/`189`/`259`/`193`/`155`/`005`/`084`/`071`/`184`/`119` PASS. Details in
`DECISIONS.md` and `host-wayland/README.md`.

## Close-x font-zoom parity with modeline/topbar icons (2027-01-01)

M8-T77 root-cause fix (superseded sizing by the section above): the buffer
modeline close `x` was rendered at truncated integer scale versus the window
close `x` at non-integer font zoom. `host_draw_modeline_close_icon` now takes
a `double` scale shared by window/modeline/Dir close slots; see the current
section above for the final restored titlebar size/padding behavior.

## FTS5 trigram workspace-search fast path (2027-01-01)

Workspace literal file search gains an owned 0600 sidecar-free SQLite FTS5
trigram index under the runtime dir for case-sensitive recursive queries >=3
bytes: incremental stat/fingerprint refresh, FTS candidate files, then the
existing exact line matcher for byte-identical results/order/caps. Regex,
case-insensitive, short/subdir/recurse=false, busy/unsafe/corrupt/no-runtime
searches fall back to the scanner; workspace text stays out of workspace/logs/
restore. Benchmark 200-file workspace: scanner ~37.7 ms, cold index ~45.9 ms,
warm ~9.8 ms (~3.9x; our run ~6.7 ms). Parity/fuzz/incremental/concurrency/
timeout/no-write tests + `CGO_ENABLED=0` fallback PASS; `087` normal assertions
PASS (pre-existing slow-search timeout unchanged).

## SQLite session-store reads + catalog/symbol-cache writes (2027-01-01)

- `refreshSessionHistory` caches raw per-store scan results keyed on the
  `opencode.db` + `-wal` fingerprint; warm 300-session refresh ~26.4 -> ~2.6 ms
  with invalidation/prune/re-create tests. Session-store scans read columns
  directly (`sqliteRowScanner`/`queryDirect`), cutting 300-session scan 18.3 ->
  13.5 ms and 16,686 -> 11,181 allocs; schema/v1/malformed fallback preserved.
  `trich-dev watch` batches per-session part queries (100 sessions 61.9 -> 8.1
  ms) with legacy fallback.
- Catalog SQLite keeps one validated owned writer/prepared upsert/delete per
  context (revalidate path/inode, close/reset on change/error/shutdown; durable
  single-tx saves, ~half allocations). Symbol cache writes pack row text and
  bind/step/reset in one C call, skipping redundant DDL/meta when current.
- Full Go suite, nocgo compile/tests, internal package tests, and
  `symbol-index-check.mjs` PASS.

## Scrollbar arrows and hit targets bigger again (2027-01-01)

The vertical scrollbar gutter and horizontal bar are now 18 logical px, the
arrow button hit targets 18 px (short panes clamp buttons down to 13+ px, so
tiny 120x100 panes keep their scrollbar with 15 px buttons), arrow triangles
6 px half-width with 6 px double arrows (1 px gap) and 8 px single arrows,
and the minimum thumb 22 px. Host-only; no service/protocol/restore changes.
Coverage: `host_unit_tests.c` geometry/short-pane clamp/icon-ink checks
(4485/0), updated `202` min-thumb math, `202`/`158`/`094`/`188`/`241`/`223`
PASS. Details in `DECISIONS.md` and `host-wayland/README.md`.

## Code prompt histories split strictly by prompt widget (2027-01-01)

`code-new` (New Code Session title input) uses initial prompt history
(`hist=initial`) only; every `code-prompt` and `code-steer`, including the
first prompt in a freshly created session, uses chat history (`hist=chat`).
The pending-initial session marker is removed; placeholder, recall and submit
add select by prompt kind, keeping the two global bounded newest-first
persistence files separate. Coverage: updated `111`
(§10/11), `129`/`061`/`156`/`215`/`221`/`243-code-new-buffer`/
`261-code-prompt-switch`/`275-prompt-stays`/`286`, host-unit 4480/0 PASS.
Details in `DECISIONS.md` and `host-wayland/README.md`.

## Code buffer `+` opens the Code prompt like Enter (2027-01-01)

In a focused Code buffer the keyboard `+` key now does the same as Enter and
the modeline `+` control: it opens a fresh Code Prompt entry through the
existing prompt/history path. Prompt, `code-new` draft and question input
keep self-inserting literal `+`; a held `+` in a Code view no longer arms key
repeat, so it cannot spill `+` characters into the prompt it just opened.
Host-only; no service/protocol/restore changes. Coverage:
`host-wayland/tests/156-code-enter-prompt.sh` (`+` raw keypad plus, script
`key +`, cancel, literal `+` inside prompt, repeat suppression, PPM/no
mutation). Details in `DECISIONS.md` and `host-wayland/README.md`.

## Titlebar icon weight + close-x optical size (2027-01-01)

Owner feedback: the buffer/modeline close `x` looked much smaller than the
window close `x`, and window/titlebar icons looked lighter and finer than
regular icons. The shared close-x glyph now uses radius 6 logical px with a 2px
stroke at the 16px baseline (~14px span matching modeline/mode icons and Bred's
`x.svg` window box; scale 2 stays radius 11/stroke 4 to fit the 2-cell slot),
and the same shared stroke/optical metrics are applied to calendar, split,
options, assist, restart, minimize and maximize. Window titlebar controls now
use regular `text_primary` (matching calendar/options/split/attention and Bred
`filter-clr-text`) instead of `text_dim`; restart keeps its ready-build accent,
attention keeps `SYN_ERROR` when pending, and close controls never use red.
The close glyph centres in the visible slot/clip intersection and titlebar
chrome clips to the topbar row so enlarged icons do not paint into the first
content row under the compact legacy line-height baseline. Slots, hit tests,
hover fills and tooltips are unchanged. Coverage: host-unit 4480/0, updated
`195` (50/176 ink counts, primary colour, dim absence) and `161`/`197`/`223`/
`277`/`279`/`283`/`284`/`116`/`189`/`259`/`270`/`193`/`155`/`005`/`084`/`071`/
`184`/`119` PASS. Details in `DECISIONS.md` and `host-wayland/README.md`.

## Code message context-menu Remove From Here (2027-01-01)

Right-clicking a Code user message row (content or `user-meta`) now offers
`Remove From Here` after `Copy As Markdown`/`View JSON`, disabled while the
entry is busy; assistant rows do not offer it. Activating it opens Bred's exact
inline confirm (`Remove this prompt and everything after it? File changes are
kept.`) in the clicked pane; no/Escape leaves state untouched, yes sends
`code-row` `remove-from-here` to the clicked view's session (stage with
`files:false`, commit, history reload) and re-renders the kept prefix while
preserving agent/model/status, queued prompts, permissions/questions and row
selection. Success says `Removed`; busy says `Agent is busy`; failures yell
`Remove failed: ...`; new logs carry no transcript text/secrets. Coverage: new
`287-code-remove-from-here.sh`, `code_message_revert_test.go`,
`opencodehttp` revert tests; `266`/`268`/`269`/`184`/`097`, host-unit 4480/0,
focused Go tests PASS. Details in `DECISIONS.md` and `host-wayland/README.md`.

## Scrollbar gutter and arrow icons slightly larger (2027-01-01)

The vertical scrollbar gutter grew from 14 to 16 logical px and the horizontal
bar from 12 to 14, with arrow triangles enlarged from 4 px half-width to 5 px
(five px tall for double arrows, six for single) and the minimum thumb length
from 18 to 20 px. Vertical button height stays 14 px independently so very
short panes keep their old scrollbar threshold. Host-only; no service/
protocol/restore changes. Coverage: `host_unit_tests.c` scrollbar geometry and
icon-ink checks (4478/0), updated `202` min-thumb math, `202`/`158`/`094`/
`188`/`241`/`223` PASS. Details in `DECISIONS.md` and
`host-wayland/README.md`.

## Subagent background lane mark stays running (2027-01-01)

Background `subagent` tool success reports the launch (metadata
`status:"running"`), not completion: `finishChildLane` now treats that (or
`background` input) like a background call and leaves the child lane running
until its own idle/success event, keeping the Task line on ◌. The Assist
sidebar lane mark/filter also prefer `running`/`prompt_active`/busy status
over raw `status`, matching Code Sessions/attention icons and preventing a
stale done tick on active background subagents. Coverage:
`TestSubagentBackgroundLaunchKeepsRunningLaneMark`, extended `243-code-subagents-filter.sh`.

## Node-free host CLIs, supervisor stale cleanup, test-stage conversion (2027-01-01)

Remaining host CLIs are now Go binaries behind POSIX freshness wrappers (no
Node runtime; `.mjs` kept as parity oracles): `trich-contexts`
(`cmd/trich-contexts` + `internal/contextscli`), `trich-build`
(`cmd/trich-build` + `internal/buildcli`), and `trich-serve`
(`cmd/trich-serve` + `internal/trichserve`). Makefile builds all; canonical
merge-build publishes/mirrors them and drops the Node gate on the post-merge
freshness check. Native supervisor `ensure`/`resume` now cleans and replaces
owned stale/stopped containers and stale metadata in Go (`native_supervisor_stale.go`),
leaving Node only for foreign/uncertain/live-mismatch/error fallbacks.
Logic test stages 52 and 54 moved to in-process Go groups
(`TestPaneResizeAcceptance`, `TestDuplicateViewMatrix`) via `run_go_group`.
Checks: `bin/trich-contexts-check.sh`, `bin/trich-build-check.sh`,
`./logic-go/test.sh --only 52,54`, targeted native supervisor tests and
`per-buffer-container-check.mjs` PASS.

## Go SQLite hot-path pass (2027-01-01)

Session-history store scans batch first/last previews in bounded session-id
chunks with scalar fallback (300 sessions 229.11→16.87 ms/op; refresh
251.91→31.43 ms/op). Symbol cache load slices a single copied packed string
and decodes varints in-place (~7× fewer allocations, ~18% less bytes/op).
Coverage: new store/symbol benchmarks and targeted Go tests plus
`code-session-check.mjs`, `per-buffer-container-check.mjs`,
`snapshot-hotpath-check.mjs`, `service-responsive-check.mjs`,
`symbol-index-check.mjs` PASS.

## Code prompt scrollbar viewport alignment (2027-01-01)

In Code buffers the bottom Code Prompt/Steer panel already reserved real
transcript rows, but the pane scrollbar still spanned the full pane bottom, so
its track/arrows/thumb were hidden under the panel; its pointer hit-testing
also ignored the reserved rows and captured clicks inside the prompt strip.
Scrollbar geometry now uses the same visible content bottom/rows as pane
drawing (`host_pane_content_viewport`), so the bar, arrows, thumb travel and
horizontal bar end above the prompt and clicks/drag report the reserved
viewport (`max=20` with a 2-row panel, `21` after multiline growth); prompt
clicks reach the prompt, and scrollbar chrome claims pointer clicks before a
panel's outside-click absorption. New `286-code-prompt-scrollbar.sh`,
host-unit 4478/0, and `246`/`167`/`115`/`263`/`275`/`261`/`243`/`202`/`158`/
`129`/`102`/`178` PASS. Host-only; no service/protocol/restore changes.
Details in `DECISIONS.md` and `host-wayland/README.md`.

## Top-bar attention indicator always visible (2026-12-31)

The top-bar Attention dot is always drawn in the leftmost slot: plain
`text_primary` when no attention is pending, red `SYN_ERROR` while pending.
Clicking it runs the same `attention next` action as `A-g n` when pending and
opens Code Overview (`code overview`) when nothing is pending; `A-g n` with no
pending attention now opens Code Overview instead of yelling. Hover tooltip
follows the action (`attention next` / `code overview`). Host-only; no
service/protocol/restore changes. Coverage: new `284-topbar-attention.sh`,
host-unit 4431/0, updated `062`/`279`/`223`/`236`. Details in `DECISIONS.md`
and `host-wayland/README.md`.

## Bred top-bar Split icon + easy split (2026-12-31)

The native top bar now has Bred's split pane icon (`img/split.svg`: rounded
square outline with horizontal mid divider) immediately right of Options and
left of Calendar, so order is Attention → [Clock] → Options → Split → Calendar
→ Assist → Restart → window controls and Attention stays leftmost. Hover fills
palette `background` with pointer cursor and `split` tooltip; clicking runs the
new unbound `easy split` command (fewer than 2 panes → horizontal pane split;
already split → `pane max` with Assist close), logs
`split_control action=easy-split branch=split|max ...`, and consumes the click
(no execute/middle-paste fallthrough). `click-control split` drives scripts.
Host-only; no `logic-go`, protocol, state or restore changes. Coverage:
`283-topbar-split.sh`, `host-unit-tests` 4431/0, updated
`062`/`277`/`279`/`223`/`116`/`073` + `074`/`081`/`095`/`099`/`102`/`188`/`218`/
`259`/`270` PASS. Details in `DECISIONS.md` and `host-wayland/README.md`.

## Options lists all schema-known options (2026-12-31)

Options now shows every schema-known option. Static schema defaults already
arrive in the generated profile-config `options` map; missing dynamic or
default-less schema rows are materialized host-side from `option_meta`:
`code.mounts.extra` (`[]`), `symbols.lsp` (`{}`), `symbols.lsp.enabled`
(`false`), and `top.sort.direction` (derived numeric `desc` / text `asc` from
effective `top.sort.field`). Host-derived `core.fontSize`/`core.theme.mode`/
`core.theme.palette` rows keep their own injection without duplication.
`HOST_OPTIONS_MAX` is raised 64→128 to match profile-config
`OptionMetaMaxKeys`; arrays/structs remain expand-only, scalar/enum rows use
existing set/pending/bridge paths. Host-only; no `logic-go`/protocol/state/
restore changes. Coverage: new `281-options-all-known.sh`,
`085`/`123`/`155`/`163`/`180`/`249`/`250` + host-unit 4411/0 PASS. Details in
`DECISIONS.md` and `host-wayland/README.md`.

## Top-bar local-time clock (2026-12-31)

The top status bar now draws a host-only local-time `HH:MM` clock right-aligned
immediately left of Options (or Split when Options is hidden); the Code
Overview attention indicator always stays leftmost, immediately left of the
clock when visible (Attention → Clock → Options → Split → Calendar → Assist →
window controls), with a fixed font-zoom-scaled 5-cell slot, palette
`text_primary` on `status_bg`, narrow-window clamping, and status text clipped
clear of it. It
is non-clickable (clicks fall through to
`topbar_click` A-x execute) and excluded from visual text selection. The
interactive event loop wakes at the next whole-minute boundary and redraws row 0
only when the displayed time/geometry changes; deterministic script/scenario/
PPM/frame/trace/exit-after captures hide it so captures never flake across
minute boundaries, while `TRICH_TOPBAR_TIME=HH:MM` fixes it for tests (invalid
values fall back to local time; raw env values are never logged). Host-only; no
`logic-go`, protocol, state or restore changes. Coverage:
`279-topbar-clock.sh`, host-unit clock parse/format/boundary/resolve/enable/
geometry/sync/draw checks, `223`/`277`/`273`/`095`/`092`/`105`/`188`/`116`/
`241` PASS. Details in `DECISIONS.md` and `host-wayland/README.md`.

## Options modeline gear icon + overview indicator leftmost (2026-12-31)

The Options builtin modeline now shows the same procedural cog as the top-bar
Options button via new `HOST_MODE_ICON_OPTIONS` (`icon=options
icon_kind=options`, no badge; shared `host_draw_options_icon`, Describe/Buffers
metadata updated). Toolbar order is now Attention/overview indicator, Options
gear, Calendar, Assist, window controls, keeping the overview indicator
leftmost (Attention x=597 / Options gear x=622 at 800x400 default; zoom
scaled). Host-only; no `logic-go`, protocol, state or restore changes.
Coverage: `102-clean-ui.sh`, `062-m6-session-attention.sh`
(`attention_control x=597`), `277-topbar-options.sh`,
`223`/`095`/`188`/`273`/`259` PASS; `host-unit-tests` 4310/0 PASS (Options
modeline metadata + gear pixels equal top-bar gear). Details in
`DECISIONS.md`.
## Code transcript meta rows keep per-message agent/model (2026-12-31)

Code `user-meta` agent labels and assistant `text-meta` model labels now come
from per-message historical metadata captured at submit/enqueue/replay rather
than the live session agent/model, so pressing `b`/`p` or switching models
leaves earlier message metadata unchanged. Rows carry additive
`agent`/`model`/`variant` fields; host renderer prefers row values and keeps
the entry fallback for legacy rows; modeline/status still show live session
state. Coverage: `TestCodeHistoryMetaStaysPerMessage`, full `go test .`,
host-unit 4315/0. Details in `DECISIONS.md`.

## Top-bar Options gear icon (2026-12-31)

The top bar now has an always-visible procedural cog control immediately left
of Attention/Calendar: palette `text_primary` on `status_bg`, hover background
fill/pointer cursor/`options` tooltip, font-zoom scaled slot and glyph.
Clicking runs the existing `options` command to open the native Options overlay
(logs `options_control action=open ...`); `click-control options` drives it
from scripts. Host-only (`host_render.c`/`host_platform.c`/`host_input.c`/
`wayland-host.c`/`host_internal.h`), no `logic-go`, protocol, state or restore
changes. Coverage: `277-topbar-options.sh` PASS; `host-unit-tests` 4307/0;
`223`/`062`/`095`/`188`/`273`/`259`/`116`/`241` PASS. Details in
`DECISIONS.md`.

## General performance pass (2026-12-31)

Large editable service buffers now use a piece table (`textStore`) so local
typing/deletes/undo avoid full-string rebuilds (20k-line service typing ~499 ->
~167 µs/op full response, ~143 µs/op with negotiated `view-deltas-v1` delta
responses; host patches the active editable entry in place). `sliceApply` now
preserves `SkipTextDiffs` across result reset, so service edits truly skip the
unused full old/new text diff strings. Top sampling backs off while the top
view is buried and wakes immediately on return. Dir large listings fan out
bounded fstatat/readlinkat workers over sorted children. External stream
batches buffer consecutive deltas into one materialization. Coverage:
`perf_all_test.go`, updated `edit_hotpath_test.go`, full `go test .`,
`snapshot-hotpath-check.mjs`, `service-responsive-check.mjs --bench`,
`dir-latency-check.mjs`, `131`/`091`/`163` PASS. Details in `DECISIONS.md`.

## Burying Options no longer freezes top updates (2026-12-31)

Options bury (`q` from the service-backed Options builtin) leaves the host
Options state cached, but modal/visibility checks now use
`host_options_active(h)` instead of the stale raw `options.active` flag. That
fixes the top pane freezing after changing `top.intervalMs` until a workspace
switch configure (the host now redraws on every `processes-update` after
Options is buried). Coverage: `131-top-processes.sh` live bury/redraw
regression, `163`, `277`, `085`, `host-unit-tests` 4322/0. Details in
`DECISIONS.md`.

## Top interval option applies live (2026-12-31)

Effective `top.intervalMs` changes in the host Options overlay now apply live to
the attached service through additive `processes` action `interval` (`ms`
100..60000); explicit `--proc-tick-ms` still wins. The service updates sampler
and scanner cadence and wakes for an immediate sample without bumping `seq`.
Coverage: `TestProcessesIntervalActionUpdatesLiveInterval`, updated
`163-top-options-polish.sh`, `processes-check.mjs`, full Go tests. At 5000 ms
the visible list updates only every 5 s; 1000–2000 ms is recommended for an
active top pane. Details in `DECISIONS.md` and `logic-go/PROCESSES.md`.

## Top sampler metadata cache + subscriber-aware backoff (2026-12-31)

Production `/proc` top scanning now caches slow-changing per-PID metadata
(status UID/name/RSS fallback, cgroup when attribution has containers, cmdline)
keyed by PID+starttime+comm for 8 s, cutting steady-state reads toward `stat` +
`statm`, and caches attribution metadata for 5 s. When no processes-authorized
subscriber is attached (e.g. a detached old service generation with a restored
top view), the sampler backs off to max(4×interval, 4 s); a new subscriber
wakes it immediately. Fixture/temp proc roots keep the exact uncached path.
Coverage: new `TestProcScannerRealProcStaticCacheSkipsRepeatedMetadataReads`,
`processes-check.mjs` PASS, full `go test .` PASS; default interval remains
1000 ms configurable via `top.intervalMs`. Details in `DECISIONS.md`.

## Editing hot-path micro pass (2026-12-31)

Editable typing profiling led to behavior-preserving wins: `Buffer.pointLineCol`
now updates its line/column cache on same-line insert/delete and has an ASCII
fast path; `jsonStringEncodedLen` uses an ASCII escape-cost table;
`truncateDisplayLine` slices ASCII prefixes without UTF-8 decoding; and
service apply can skip unused full-buffer text diff records. Added
`edit_hotpath_test.go` cache/JSON parity tests and typing benchmarks. Measured
direct edit 200/5,000/20,000-line buffers ~3–8% faster; service response cost
was flat in the clean run because full-buffer copy and response JSON dominate.
Remaining larger follow-ups: piece-table/gap-buffer text storage and editable
view delta responses. Full `go test .` PASS; details in `DECISIONS.md`.

## Wheel notches scroll three lines (2026-12-31)

Physical `wheel`/`wheel_tilt` notches now scroll 3 visual lines (or columns
for Shift+wheel/horizontal wheel) via `AXIS_WHEEL_LINES_PER_NOTCH`, matching
Electron/Chromium's default Bred behaviour; previously each notch mapped to one
line. Touchpad/finger accumulation, kinetic fling and Ctrl+wheel zoom keep
their one-step mapping. Host-only change (`host_input.c`); async scroll
pipeline, service, protocol, render and restore unchanged. Coverage:
`host_unit_tests.c` scale checks; updated `070-m7-touch.sh`,
`082-m8-touch-scroll.sh`, `140-assist-vc.sh`, `158-top-followup.sh`,
`241-pointer-pane-scroll.sh`; adjusted `062`/`178` synthetic axis scripts;
targeted and fast host scripts PASS (unrelated pre-existing
`087-workspace-search.sh` slow-search timeout). Details in `DECISIONS.md`.

`N` in Code Overview now opens the `code-new` draft in the selected row's
directory: a live session row's `work` dir, or an attention row's owning Code
view/session dir, instead of Code Overview's own dir. The N handler passes that
dir to the existing explicit-dir `host_open_code_new_prompt_in`, which fetches
`code-mounts` with the explicit work dir and sends additive `builtin open ...
dir`; the service `code-new` binding records the validated `current_dir` so
snapshot/modeline/restore and both container and static creates land in that
dir. Empty/no-row or unusable dir keeps the prior fallback; lowercase `n`
remains row-down. Coverage: `275-code-overview-new-dir.sh` PASS (session rows
A/B, attention row, Code Overview dir C discriminator, token non-leak),
`TestCodeNewOpenDirOverridesInheritedCurrentDir`,
`274-code-question`/`201`/`129`/`061`/`243-code-new-buffer`/`256`/`264`/`267`/
`271`/`272`, `host-unit-tests` 4284/0, `go test .` PASS; details in
`DECISIONS.md`.


## Viewcache split + cache invariants (2026-12-31)

Split `logic-go/viewcache.go` into `viewcache.go` (cache lifecycle/style
toggles), `viewcache_markdown.go`, `viewcache_rows.go`,
`viewcache_append.go`, `viewcache_tail.go`, and `viewcache_lookup.go`, keeping
the code package-local and behavior-identical. Added a top-level invariants
comment for `partsRev` vs `partsContentRev`, selective block invalidation,
wrapped tail metadata, `mdMode`, Markdown text/width caches, and tail hashing,
plus `TestRenderCacheRevisionsTrackStructureAndContent` and field docs.
Coverage: focused `go test .` and `snapshot-hotpath-check.mjs` PASS; no
protocol/state/restore change.

## Inline y/n confirm prompt 1.2x + compact two-row band (2026-12-31)

The y/n confirmation message and yes/no/cancel labels are now 1.2x the buffer
font (halfway between the 1x base and the previous 1.4x prompt, superseding
the 0.84x trial so text stays above body size), and the inline band is now two
rows tall instead of four, removing excess blank space above and below. Band
placement, content shift, and key/pointer behavior are unchanged. Coverage:
updated `097`, `272`/`080`/`102`/`119`/`139`/`167`/`174`/`194`/`234`, and
`host-unit-tests` 4284/0 PASS; details in `DECISIONS.md`.

## Code Planner reminders via agent instructions (2026-12-31)

`docker/opencode/plugin/planner.ts` now uses `agent.instructions = { selected, unselected }`
like the current built-in plan plugin instead of synthetic user reminders. This
removes the duplicate enter/leave synthetic messages from the SSE event listener
and per-request context hook racing, stops mid-turn user-role reminder steers,
and lets core instruction state handle switching, compaction, and reverts.
Planner remains read-only with no plan-directory write carve-out (edit denied on
`*`, general subagent denied, `execute.before` write-tool refusal kept). Requires
`bin/oc-ensure` image rebuild and a new `trich-code` container to pick up the
baked plugin.

## Inline y/n confirm prompt font (2026-12-31)

The y/n confirmation message and yes/no/cancel labels are now 0.84x the buffer
font (about 60% of the previous 1.4x scale), keeping the inline band placement,
content shift, and key/pointer behavior unchanged. Coverage: updated `097`,
`272`/`080`/`102`/`119`/`139`/`167`/`174`/`194`/`234`, and `host-unit-tests`
4284/0 PASS; details in `DECISIONS.md`.

## Coalesced async resize / duplicate-event skip (2026-12-31)

Host service `resize` applies now go through the async input queue with
latest-wins coalescing instead of a blocking barrier + synchronous reflow wait
on every configure/zoom step, keeping continuous drags/zoom responsive; the
response view drives the redraw. Windowed window-origin apply/code-row/
code-config responses no longer echo a duplicate full snapshot event back to
the same connection (other subscribers still get it). Coverage:
`TestWindowedWindowApplySkipsDuplicateOwnEvent`, full `go test .`,
`snapshot-hotpath-check.mjs`, host `020`/`071`/`073`/`113`/`118`/`121`/`122`
PASS; details in `DECISIONS.md`.

## Bred `code question` command (2026-12-31)

Added unbound global/service command `code question` (all surfaces): resolves
and recursively creates `~/tmp/question`, focuses an existing Code session or
`code-new` draft bound to that cwd, or opens a `code-new` draft bound to it.
`builtin open code-new` accepts an additive `dir` for the bound work directory;
mount fetch/create resolve that directory in static and container paths, and
HOME/mkdir failure yells `code question: ...` with no mutation. Coverage:
`274-code-question.sh`, `TestCodeNewExplicitDirBindingAndValidation`, Go
`go test .`, focused host `061`/`073`/`081`/`103`/`129`/`201`/`215`/`218`/`243`
PASS; details in `DECISIONS.md`.

## Code Overview code-eyed robot icon (2026-12-31)

Code Overview's mode icon is a procedural robot variation matching the Code
buffer robot family, with `< >` code-bracket eyes emphasizing Code
(`icon=code-overview icon_kind=code-overview`); modeline, Describe buffer, and
Buffers share it, replacing the earlier code-square glyph. Top-bar
pending-attention dot unchanged. Coverage: `267` (modeline/Describe/Buffers
metadata), `062`/`095`/`102`/`261`/`264`/`271`, and `host-unit-tests` 4276/0
PASS; details in `DECISIONS.md`.

## Deep-row lookup / preview / tail hash / width cache (2026-12-31)

`findRowIndexByID` now resolves part-prefixed row IDs through the part index
(O(1), including colon-containing part IDs) instead of scanning all blocks;
first/last previews scan from the transcript ends rather than compacting every
part; `ensureRender` uses an allocation-free FNV tail fingerprint instead of
building a large per-view key string; and Markdown keeps up to 3 recent
rendered widths per part for resize/zoom reuse. Benchmark (2000-part deep
selected row): 373–398 µs/op, 2001 allocs -> 0.41–0.46 µs/op, 2 allocs (~850×);
unchanged 8×300-part view ensureRender 28.1–28.3 -> 0.86 µs/op. Coverage:
`TestDeepPartRowLookupWithColonIDs`,
`BenchmarkFindRowIndexDeepSelection`, updated cache test, full `go test .` and
`snapshot-hotpath-check.mjs` PASS; details in `DECISIONS.md` and
`RESPONSIVENESS.md`.

## Top COMMAND column shortens HOME paths to ~ (2026-12-31)

Owner asked for paths in top's `COMMAND` column to read `~/...` instead of
`/home/<user>/...`. The host now shortens HOME-prefixed command/path arguments
to `~` at display time (including `--flag=~/...` and `PATH=~/...:/usr/bin`),
and sizes the column/tree-indented cells from the shortened text; the service
cmdline payload, redaction, sort/filter and `comm` mode are unchanged.
Coverage: host unit `test_processes_home_command` (4276/0), top `131`/`158`/
`225` PASS; details in `DECISIONS.md`.

## Hover tooltip flips right of the frame near the bottom-left (2026-12-31)

The Code/hover-tooltip overlay stays bottom-left by default (Bred parity) but
flips the same bottom-anchored box flush to the right edge of the hovered
frame/pane when the pointer is within 16 logical px of the bottom-left
candidate rect, keeping bottom-left modeline/status/under-bar content readable
and clickable without spilling past the pane into another frame (top-bar/
status controls outside panes fall back to the window edge). Moving away along
the same target flips back; side flips log fresh geometry and redraw.
Coverage: host unit tests, `203-code-tooltip-meta.sh` 203d (pane right edge 395
vs window 400) PASS, existing `203`/`259` PASS; details in `DECISIONS.md`.

## Code streaming / snapshot / Markdown / toggle speed pass (2026-12-31)

Wrapped streaming rows now append only the changed tail instead of rebuilding
the whole message each delta; large live Markdown streams as plain wrapped rows
and finalizes to full Markdown once on end/idle. Parsed Markdown + latest
rendered width are cached per part, unchanged Code views skip the per-part sync
walk via a parts revision, preview/open-file scans are cached, and rapid queued
host `t` toggles coalesce to the latest mode. Extended hot-path probe with a
third streaming-Markdown buffer reports `streaming_md_ms=9–10`,
`streaming_md_cpu_ms=0–10`, `heavy_stream_cpu_ms=110–160`, heavy scroll
p50/max 2/3–4 ms; unchanged-view benchmark 28.1–28.3 -> 18.1–20.0 µs/op. Coverage:
`stream_hotpath_test.go`, `BenchmarkEnsureRenderUnchangedCodeViews`,
extended `snapshot-hotpath-check.mjs`, `host-unit-tests` 4257/0, host
`118`/`216`/`217`/`247`/`249` PASS; details in `DECISIONS.md` and
`RESPONSIVENESS.md`.

## Top pause STOPPED redraws immediately (2026-12-31)

Owner reported `S` in top could take a long time before the bold `STOPPED`
summary marker appeared even though the service toggle response was immediate.
`host_processes_toggle_pause` now schedules a full redraw with forced damage on
successful pause/resume instead of relying on the visual-hash/partial-row diff
to dirty the summary row; this also bypasses the direct-render no-dirty-row
early return. Coverage: `host-wayland/tests/258-top-pause.sh` (new real
event-loop `--latency-bench` S pause/resume assertion that each toggle emits an
immediate `force=1` redraw; fails without the fix), `131-top-processes.sh`,
`158-top-followup.sh`, `219-top-attribution-toggle.sh`, `225-top-tree.sh`, and
`build/host-unit-tests` 4257/0 PASS.

## Pane switching remembers each view's place (2026-12-31)

Interrupting a buffer and burying the interruption (including `N`/New Code
Session from a Code transcript) now returns to the original view's own place:
source buffers restore their viewport without moving the point, a tail-followed
Code transcript catches up to the newest end after hidden output, and a
scrolled-up transcript stays on the same line without being repinned. A view
new to the pane still starts at the top with no leaked scroll; split
occurrences remain independent. Coverage:
`TestBuryRestoresEditableViewportPlace`,
`TestCodeTranscriptPlaceSurvivesInterruptingBuffer`,
`TestActivateViewRestoresOwnPlaceWithoutLeaking`, full `go test .` PASS;
details in `DECISIONS.md`.

## Code thinking toggle keeps transcript cache (2026-12-31)

Owner reported `t` flipping the Code thinking icon fast while transcript content
lagged 5–10s. Thinking changes no longer wipe the view render cache: only
reasoning/tool blocks refresh, preserving every other block (including
Markdown message rows); per-row tool/instructions/compaction detail toggles also
refresh only their own block. Benchmark on a 320-part rich transcript: old full
invalidation ~3.55–5.54 ms/op vs surgical refresh ~0.084–0.105 ms/op (~40×
faster, allocs 13,903 -> 415). Coverage:
`TestCodeThinkingToggleInvalidatesOnlyThinkingBlocks`,
`TestCodeThinkingModeFiltersRowsAndSyntheticNotes`,
`TestExternalToolDetailsToggle`, `BenchmarkCodeThinkingToggleFullTranscript`,
host `103`/`216`/`217`/`247`/`249` PASS; details in `DECISIONS.md` and
`RESPONSIVENESS.md`.

## Code Overview d confirms before closing selected buffer (2026-12-31)

`d` in Code Overview now confirms and closes the Code buffer belonging to the
selected row (live session or attention entry), keeping Code Overview open and
refreshing its rows; the dialog is the concise `Close buffer?` since the
selected row already identifies the target. `y`/`Enter` close only that view through
the normal close-buffer path, while `n`/`c`/`Escape`/`C-g` cancel without
mutation. `q` bury and `Escape` direct close are unchanged. Coverage:
`host-wayland/tests/272-code-overview-close-confirm.sh` PASS, related
`062`/`097`/`194`/`264`/`267`/`271` and host-unit tests PASS; details in
`DECISIONS.md`.

## Top-bar attention icon is a plain yell-coloured dot (2026-12-31)

The attention/Code Overview titlebar control draws a single solid centred dot
instead of a ring with an exclamation mark. It uses `SYN_ERROR` — the same
palette token as `yell` messages (the earlier yellow `SYN_CONSTANT` change was
an unintended reading of a stray "yes"). Control geometry, hit target, hover
background and click action are unchanged. Coverage:
`host-wayland/tests/062-m6-session-attention.sh` and `102-clean-ui.sh` PASS;
details in `DECISIONS.md`.

## Ctrl+scroll zoom and topbar drag window move (2026-12-31)

Ctrl+vertical wheel/touchpad now zooms in (up) / out (down) through the shared
`host_zoom_by` path (bounds 6..128, layout/service reflow, window-state
persistence, `host_zoom` logs) and never emits a scroll request; plain wheel
keeps scrolling. The plain topbar left press now defers the A-x click to
release, and dragging past 4 logical px calls `xdg_toplevel_move` with the
press serial (`control=move`); window controls and resize edges keep
precedence, and leave/focus loss cancels pending drags. Coverage:
`host-wayland/tests/273-ctrl-scroll-zoom-topbar-drag.sh` plus focused
`071`/`095`/`116`/`121`/`130`/`188`/`241`/`082`/`115` and `host-unit-tests`
4255/0 PASS; details in `DECISIONS.md`.

## Markdown list spacing around nested blocks (2026-12-31)

Numbered list items with indented points underneath now get the same blank-row
gap before the next numbered item as they already had after the numbered line
before the nested points; source blank separators between items also render as
gaps, while simple tight lists stay compact. Shares the Markdown renderer for
Rich Markdown and Code message/tool rows. Coverage:
`TestMarkdownNestedListSpacing`, `TestCodeMessageNestedListItemSpacing`, full
`logic-go` `go test .` PASS; details in `DECISIONS.md`.

## Single-pane pane max closes the Assist sidebar (2026-12-31)

When one pane is open and Assist is visible, `pane max` (`C-x 1`, command
palette, or script `pane max`) now closes the Assist sidebar alongside the
unchanged no-op service max request and persists `assist=false`. Assist already
closed is a no-op; multi-pane `pane max` leaves Assist open as before.
Coverage: `host-wayland/tests/116-assist-sidebar.sh` plus `074`/`073` PASS;
details in `DECISIONS.md`.

## New-build highlight on the Restart icon (2026-12-31)

A ready newer build generation now highlights the titlebar Restart icon itself
with the accent colour (`prompt_border`, hover `background`/`text_emph`) and
the `restart for new build` tooltip, replacing the separate dot and its extra
toolbar slot. Clicking Restart runs the normal restart flow and picks up the
active generation; current/incomplete builds keep the regular restart style.
Coverage: `host-wayland/tests/270-build-generation-indicator.sh` and C
`test_build_generation_indicator` (host-unit-tests PASS); details in
`DECISIONS.md`.

## Read-only point/mark/copy navigation on output spools (2026-12-31)

Shell/compile output now has a read-only point and normal movement bindings
(arrows, C-f/b/n/p, A-f/b, C-a/e, Home/End/A-</A->, commands, counts), mark set/
toggle/exchange/selection and copy region (bounded spool slice, 256 KiB cap)
without materializing buffer text/undo: point/mark are line/byte-col state over
the spool line index; host renders cursor/active line/mark and reveals via
view-point/set-point; windowed snapshots stay O(window). Shell point follows
appended output while at end and unpins on movement up; compile point starts at
top (0,0). Text edits still reject `read_only_view` and host suppresses them.
Coverage: `output_nav_test.go`, updated `shell-check.mjs`/Go tests,
`host-unit-tests` 4292/0, extended `192-output-editable.sh`, `187`,
`test-shell-compile.sh`, `211`, `239`, `185`, `test-runline.sh` PASS.

## Compile output starts at top; shell output follows tail (2026-12-31)

Compile output now starts each run/rerun at the top (unpinned) so the first
lines/diagnostics are visible; it follows only after an explicit scroll to the
end. Shell (scib) output still follows the tail from the start when at the end.
`prepareShellView` resets pane scroll per new/rerun run; interactive Shell/Code
unchanged. Coverage:
`TestCompileOutputStaysAtTopUntilScrolledToEnd`,
`TestShellOutputFollowsBottomWhenAtEnd`, `187`, `test-shell-compile.sh`, `192`
PASS.
## Shell/compile output follows the tail when at the end (2026-12-31)

Added sticky tail follow to non-interactive shell/compile output panes (same
state as Code/interactive Shell): while the pane is at the end, streaming
output keeps the viewport at the new end; scrolling up unpins and later output
does not yank it; returning to the end re-pins; completion preserves the tail
(footer-aware max scroll). Service-only scroll/layout change, no host/protocol
change. Coverage: `go test . -run TestShellOutputFollowsBottomWhenAtEnd` PASS,
extended `192-output-editable.sh` tail assertion PASS, `187` and
`test-shell-compile.sh` PASS.

## Full shell/compile output spool, PTY stdin and ANSI rendering (2026-12-31)

Owner reported scib output truncating at 64 KiB and asked for full command
output, removing output editing (mostly incidental), and typing into running
commands (e.g. a REPL) with Emacs-style `C-q` quoted control bytes instead of
rebinding `C-c`/`C-d`. Non-interactive shell/compile output is now a read-only
0600 transient spool file (64 MiB disk-budget guard) rendered through a basic
incremental ANSI control handler; `/bin/sh -c` runs on a private 80x24 PTY
with edit-role `shell-stdin` for typed/pasted input and quoted control bytes.
Snapshots/ranges/view-point/search/diagnostics read spool lines via the line
index; spools are removed on close/rerun/shutdown and never restored/logged.
Interactive Shell and Apt keep editable 64 KiB buffers. Coverage:
`go test` (`TestShellFullOutputSpool`, `TestShellRunPTYStdinAndControlBytes`),
`shell-check.mjs`, `host-unit-tests` 4254/0, rewritten `192-output-editable.sh`,
`test-shell-compile.sh`, `test-shell-errors.sh`, `test-runline.sh`, `187`, `185`,
`211`, `239`, `171`, `116`, `198`, `184`, `193`, `194`, `232` PASS (known
environment-limited `087` search timeout remains).

## Interactive window resize grab stays alive (2026-12-31)

Owner reported grabbing the new frameless window edge started a resize but the
window jumped slightly and the resize ended while the mouse button was still
held. Root cause: `host_apply_pending_resize` NULL-committed the surface to
free busy shm buffers, unmapping the toplevel and making Mutter cancel the
active `xdg_toplevel.resize` grab. Resize now keeps buffers attached and
rebuilds only canvas/ink/scene state; idle shm buffers are reallocated lazily
at the new size when selected for present, frame callbacks stay pending, and
window-state bridge writes defer until the interactive resizing state ends.
Host-window only; no service/protocol/restore changes. Coverage:
`host-unit-tests` (4262/0), `113-render-hotpath.sh`, `122-frame-pacing.sh`,
`184-context-menu.sh`, `121-pane-resize.sh`, `188-pointer-cursor-reset.sh`,
`200-initial-window-presentation.sh`, `115-overlay-clicks.sh`,
`202-test-buf.sh`, `071-m7-openfile-zoom.sh`, and `094-cursor.sh` PASS.
Real-display drag acceptance on the Ubuntu 26.04 host remains owner-manual.

## Frameless window edge/corner resize grips + cursor cues (2026-12-30)

Owner reported the window had no visible grab edges to resize it after the
fresh-checkout bootstrap build on Ubuntu 26.04 GNOME Wayland. Added an
6-logical-px frameless window edge/corner resize band (`host_window_resize_edges_at`)
with precedence after titlebar window controls but before topbar-click,
scrollbar, prompt, and content handlers; disabled while maximized/fullscreen.
Window edges now show `resize-h`/`resize-v` and corners `resize-nwse`/
`resize-nesw` cursor kinds, and all four edges/corners pass combined
`xdg_toplevel.resize` edges with the pointer press serial. Host-window only;
no service/protocol/restore changes. Coverage: `host-unit-tests
test_window_resize_edges` (4262/0), `host-wayland/tests/121-pane-resize.sh`
(window-edge cursor/corner/precedence + pane-resize PASS), updated
`115`/`188`/`202` pointer probes PASS, and fast host suite 211/211 PASS
excluding environment-limited `082` (missing `/usr/bin/time`) and `087` (5s
slow-search timeout here). Real-display acceptance on the Ubuntu 26.04 host
remains owner-manual.

## Top-bar controls and icons scale with host font zoom (2026-12-30)

Owner feedback: top-bar icons stayed the same pixel size while modeline icons
grew with font zoom. Root cause: `draw_window_controls` and the
calendar/attention/generation/assist/window-control geometry helpers used fixed
logical slots scaled only by display scale, while modeline icons size from
`line_h`/`cell_w`. Added `host_font_zoom_scale` (`size_px / 16`, with legacy
row fallback for unit fixtures) and applied it to every top-bar slot, gap,
margin, top offset, hit rectangle and glyph stroke (calendar, attention, assist,
generation dot, restart/minimize/maximize/close); the shared close-x glyph and
modeline/Dir close slots also pass the font scale so all close affordances stay
consistent. Default 16px geometry (including legacy `line-height=1.0` test
baseline) is unchanged. Coverage: `host_unit_tests.c` zoomed geometry/hit/ink
checks (calendar, generation dot, assist/window controls, close-x) and
`tests/223-calendar.sh` font-zoom click geometry + PPM ink-growth probe; `005`,
`071`, `084`, `116`, `189`, `193`, `195`, `197`, `223`, `270` PASS.

## Fresh-checkout host build bootstrap (2026-12-30)

Added `bin/trich-bootstrap`: a host-side one-command bootstrap that ensures
the `trich-code` dev image (`bin/oc-ensure`), checks the sqlite3/Wayland/font
pkg-config packages, runs `bin/trich-merge-build` and `bin/trich-build --check`
inside that image with the checkout bind-mounted at the same absolute path,
then runs host `trich doctor` and prints the launch command (`cd <checkout> &&
./bin/trich`). It requires Docker on the host and no Go/C toolchain on the
host, and does not touch Electron Bred. Added `libsqlite3-dev` to
`docker/opencode/Dockerfile` so a fresh dev image can compile the cgo
`logic-go` store. Verified `bash -n`/`shellcheck`, `--help`/bad-arg/missing-
docker paths, fake-docker host flow (image ensure -> container build/check ->
host doctor -> launch message), and the inner build/check commands in the
current dev image; real Docker image rebuild remains host/laptop validation.

## VC commit untracked y/n confirm, Bred raw vc status, vc push helper (2026-12-30)

`C-x v c` now preflights non-ignored untracked files via bounded read-only
`vc` status and, when present, shows a y/n confirmation listing the files
(up to 8 plus `+N more`, ignored excluded); yes auto-adds with `git add --`
then commits, no/cancel/Escape leaves index/HEAD untouched, and no-untracked
commits run immediately. `C-x v v` runs raw `git status` in the shell output
view like Bred (structured status remains for `vc open status`/Assist/protocol),
and `C-x v p` runs Bred's `push` shell command/helper with untracked files
untouched. Coverage: updated `234-vc-bred.sh`, `138-vc.sh`,
`154-buffer-cwd.sh`; `140`/`144`/`146`/`148`/`194`/`235` + host unit checks
(4210/0) PASS; details in `DECISIONS.md` and `VC-PARITY.md`.

## Global init unsafe warnings explain the reason (2026-12-30)

Rejected global `~/.config/trich/init.json` launch warnings and doctor
diagnostics now include a specific secret-free reason (mode, owner, wrong
type, missing/looping symlink target, or declarative parse/schema error)
alongside the unchanged generic issue and `global_init_invalid` code; doctor
JSON adds `globalInit.reason`. Go `evaluateGlobalInit` and JS
`bin/trich-init.mjs` stay in parity. Coverage: `global_init_test.go`,
`trich-profile-config-check.sh`, updated `trich-check.sh` launch warning
greps; details in `DECISIONS.md`.

## Code Overview stale running glyph + blank-row click (2026-12-30)

Code Overview no longer keeps a running dotted circle after a finished turn
when an SSE completion was missed or a restore saved a mid-turn busy view:
the HTTP adapter reconciles live Code status against `GET /session/active` on
each SSE connect/reconnect and the service clears stale busy/prompt-active
state (or promotes a still-active idle view), preserving explicit
error/stopped/queued/permission/question state. Clicking blank space below
Code Overview rows (or in an empty overview) no longer yields the stale
attention error yell. Coverage: new Go reconcile/HTTP tests, updated
`264-code-overview-sessions.sh`; `go test . ./internal/opencodehttp`,
`restore-check.mjs`, `062`, `264`, `271` PASS; details in `DECISIONS.md`.

## Duplicate buffer names prevented on open and restore-save (2026-12-30)

Opening a file whose short display name (`md`) already belongs to another
buffer now keeps a unique name instead of creating a duplicate, and restore
additively preserves the canonical workspace-relative file path (relative only)
when a short display name resolves elsewhere, so restored short names still
match/reopen their real file. `restore-save` rejects duplicate/empty buffer
names with `restore_write_failed` without touching the existing restore file.
The affected `out/session/restore.json` duplicate was renamed `md-2` in place
to preserve both buffers; coverage in `buffer_name_collision_test.go` and
`go test .` PASS; details in `DECISIONS.md` and `PROTOCOL.md`.

## Code Copy As Markdown also sets PRIMARY for middle-click paste (2026-12-30)

`Copy As Markdown` in a Code message context menu now publishes the copied raw
Markdown to the PRIMARY selection as well as the CLIPBOARD mirror, and keeps it
in the bounded own-selection cache when the compositor lacks the PRIMARY
protocol, so a following middle-click paste inserts the copied Markdown into
the Code prompt (or another client). Copy feedback is an ordinary `host_say`
message (`Copied as markdown`), not a hot `host_yell`. Coverage:
`269-code-view-json.sh` (assistant/user PRIMARY publish logs + middle-click
paste into `code-prompt` with `origin=own` + no `host_yell`); `266`, `268`,
`147`, `129` PASS. Details in `DECISIONS.md`.

## Remove C-x i interrupt shortcut (2026-12-30)

`C-x i` is no longer a default binding; use context-menu `Interrupt` / `A-x
code interrupt` (unbound command) or Bred's `s s` skip-question-or-stop with
its 5-second double-press confirmation. Stale container note updated. Coverage:
`050-m5.sh`, `194-global-keys-everywhere.sh`, `218-describe-bindings.sh`,
`logic-go/code_retry_net_test.go`; details in `DECISIONS.md`.


## Buffer switch filter ranks exact matches first (2026-12-30)

Typing a filter in `C-x b` Switch to Buffer (and the Buffers list `/`
filter) now ranks case-insensitive exact full name/view/path matches first,
then name prefix, then name substring, then matches only in other fields,
preserving MRU order within a tier and keeping the focused/current buffer last.
Typing `md` now lands on a buffer named `md` instead of earlier `.md`/`md*`
matches. Coverage: `host-wayland/tests/095-buffers-modehelp.sh`; details in
`DECISIONS.md`.

## Code Overview session dir columns and dir links (2026-12-30)

Code Overview session rows now use real grid columns: fixed 2-cell state
glyph, bounded/ellipsized title column, and a directory column starting at the
same x on every row. Session work dirs reuse the modeline dir cleaning
(home-shortened `~/...`, control-safe bounded text, narrow tail-fit ellipsis)
and path-component links: hovering `~` or a component shows `open link:
<absolute path>` in the hover overlay with a hand cursor (log redacted to
`open link`), clicking sends `open-dir` and switches the pane to Dir, and
separators/ellipsis are non-link no-ops; clicking the row title/icon still
activates the session. Window UI only; no service/protocol/restore changes.
Coverage: `host-wayland/tests/271-code-overview-session-dirs.sh`; details in
`DECISIONS.md`.

## Buffers rows use the full pane width (2026-12-30)

Buffers list rows now size their mode and name columns from the visible row
content instead of fixed 8/22-column formats: long modes/names render fully in a
wide pane, the path column takes the remaining width to the pane's right
padding, and overflow clips with a UTF-8-safe ellipsis at the column edge.
Narrow/split panes shrink the name and path columns while still filling the pane
width; selection fill and click geometry stay full-width. Coverage:
`host-wayland/tests/270-buffers-full-width.sh` + `host_unit_tests.c`
`test_buffers_row_layout`; details in `host-wayland/README.md`.

## Code Overview idle session glyph tick (2026-12-30)

Code Overview session rows now use `✔` for the default/idle glyph instead of
`○`, so idle rows are clearly distinct from running `◌` rows. Window rendering
only; `host-wayland/tests/264-code-overview-sessions.sh` passes with the
updated glyph.

## Code message context-menu Copy As Markdown + View JSON (2026-12-30)

Right-clicking a Code message row now shows `Copy As Markdown` then `View JSON`
at the top of the mode-specific menu block (before Prompt/Interrupt/run
actions). Copy stores the raw message Markdown/text (hidden marks preserved;
tool/note rows use the rendered label) on the clipboard mirror without
switching buffers; View JSON opens a transient editable `code-msg-<id>.json`
scratch buffer containing the pretty JSON for the clicked user/assistant
message and its grouped parts, using the HTTP message object when available or
local message metadata otherwise. Scratch JSON buffers are excluded from
restore files and reject file save. Coverage: `code_message_json_test.go` and
`host-wayland/tests/269-code-view-json.sh`; details in `DECISIONS.md`.
## Titlebar new-build generation dot (2026-12-30)

The host now receives the launcher's generation id/root and polls the active
build-generation pointer; when a newer complete trio is published, a small
accent dot appears right next to the window controls (left of Restart normally;
with Assist open, right of the spacer above Assist and left of Minimize).
Hovering shows `restart for new build`, clicking runs the normal Restart flow,
and the dot disappears when active is the running generation or an incomplete
candidate. Coverage: `host-wayland/tests/270-build-generation-indicator.sh`,
C `test_build_generation_indicator`, and launcher
`TestHostEnvExposesGenerationIndicatorContext`; details in `DECISIONS.md`.

## Restart-safe build generations (2026-12-30)

`bin/trich-merge-build` now stages/validates launcher+service+host and publishes
an immutable generation (`.build/trich-generations/<id>/`) with atomic
`active`/`previous` pointers and mirrored legacy binaries; `bin/trich` and the
Go launcher use the active complete trio without mtime/toolchain preflight, so
Restart during a merge/in-progress/failed build falls back to the previous
complete build instead of failing on a Go-less host. Coverage:
`logic-go/internal/launcher/generation_test.go`, `wrapper_test.go`, and
`bin/trich-build-check.sh`. Details in `DECISIONS.md`.

## Code Overview attention jump reveals whole message blocks (2026-12-30)

Enter on a Code Overview attention row now reveals the target message's whole
multi-row block in the Code buffer instead of bottom-aligning only its first
line. Blocks that fit are bottom-aligned so spare pane rows favor context above
the message over below; blocks longer than the pane start at their first row to
show as much message as possible. Single-row targets (including stopped
tool-error tail/follow-bottom) keep prior behavior. Service logic only; new
`logic-go/attention_message_reveal_test.go` and host
`245-attention-focus-row.sh` / `062-m6-session-attention.sh` pass.

## Code Overview modeline right directory links (2026-12-30)

Code Overview now shows its view directory on the right of the pane modeline,
home-shortened (`~/...` instead of `/home/...`), with each path component a
clickable link: hover shows the `open link` command overlay and hand cursor,
clicking navigates that segment via `open-dir` and switches the pane to Dir;
the leading `~` is also a link opening HOME, while path separators stay
non-link text. The displayed directory is
the Code Overview view's service `current_dir` (from the active view when the
builtin is created/restored). Window UI only; no service/protocol/restore or
canonical changes. Coverage: `host-wayland/tests/267-code-overview-modeline-dir.sh`; details in `DECISIONS.md`.

## Context-menu mode-specific items lead (2026-12-30)

Context menus now always put items specific to the clicked buffer's
mode/surface at the top, before generic parent/bury icons, Cut/Copy/Paste and
Spell Check Word. Editable/Code buffers lead with their Run This Line/Code
actions; Dir/Markdown/Output/Processes/Code keep their existing mode items at
the top of the same leading block. Coverage:
`host-wayland/tests/268-context-menu-mode-order.sh` (editable/Dir ordering),
`266-code-context-run.sh` (Code/prompt order), updated `184` expectations;
details in `DECISIONS.md`.

## New Code session key N (2026-12-30)

Uppercase `N` now starts a new Code session draft from Code, Code Sessions,
and Code Overview. Lowercase `n` no longer opens `code-new` in Code or Code
Sessions (Code Overview keeps lowercase `n` as row-down navigation). The host
command registry and Code key dispatch bind `N`; Code Sessions/Code Overview
handle `N` directly and log `attention_code_new ok=... source=key` /
`code_sessions_new ... source=key`. No service/protocol/restore changes.
Coverage updated across affected host scripts; `225`, `264-code-overview-sessions`,
`103`, `213`, `218`, `243`, `245`, `256`, `263`, `264-code-new-wrap`, `129`
pass plus `061` M6N section. Pre-existing unrelated baseline failures remain
in `061` M6R-A status row probe and `111` enter-click cursor probe.


## Code prompt stays open per buffer across switches (2026-12-30)

Switching away from a Code buffer that had its Code prompt/steer open (to
Buffers, Code Sessions, Code Overview/Attention, Options/Describe/About/Test
Buf, another Code buffer, or an editable file buffer via focus/open-file) now
parks that prompt by owner view instead of cancelling it; keys and global
shortcuts in the focused buffer do not clear it, and returning to the Code
buffer restores the same prompt panel with text, cursor, kind, session, and
placeholder, with no Enter needed. `C-o`/history/`A-g o` preserve a focused
Code prompt across the switch; `C-x b`/`C-x A-b` Buffers switching parks it so
cancelling the switch with `C-g` restores the same open Code prompt. Nested
temporary prompts/overlays opened from the Code prompt (Execute, open-file/
open-dir/save-as, session picker, describe-key/command, man-query, workspace
symbols/references, open-recent, shell/compile, VC/Apt prompts, spell/goto
pickers) now park it and restore it on cancel; Execute submit restores when
the command stays on the same view, while file/view switches keep it parked
for return. Non-prompt global commands keep their focused cancel behavior. Two Code buffers keep independent prompts, explicit
Escape/submit/owner-close still clears, and active drafts restore after restart via
the service `window-prompt` draft bridge (attach falls back to listing drafts
when the initial view response omits them). Window UI only; no service,
protocol, restore-schema, or canonical contract changes. Coverage:
`host-wayland/tests/261-code-prompt-switch.sh`, existing
`243-prompt-buffer-owned.sh`, prompt/panel tests; details in `DECISIONS.md`.

## C-x B/F unbound and C-h B key colors (2026-12-30)

Removed default `C-x B`/`C-x F` history keys (services `history back/forward`
remain unbound commands; buffer ring handles switching), and syntax-colored
Describe Bindings key columns by group (`Mode` keyword color, `Global` string
color). Coverage: `236-keymap14.sh`, `050-m5.sh`, `243/261` migrated history
tests, `218`/`231`; details in `DECISIONS.md`.

## Describe Bindings Profile group removed (2026-12-30)

`C-h B` now groups rows only by effective scope: `Mode`, then `Global`.
Configured profile bindings are classified as `Mode` when surface-scoped or
`Global` when unscoped; the separate `Profile` binding section is gone (the
metadata `Profile:` field remains). Coverage:
`host-wayland/tests/218-describe-bindings.sh`,
`231-profile-scoped-bindings.sh`; details in `DECISIONS.md`.

## Legacy C-x a attention shortcut removed (2026-12-30)

Removed `C-x a` from host shortcut routing and the `attention show` command
key; Code Overview remains on `A-g o` (`attention show` stays as an unbound
legacy command). `C-x F` remains the service history-forward key paired with
`C-x B` history-back. Coverage: attention/overview `062`/`092`/`102`/`156`/
`245`/`264` and global-key matrix `194` PASS; details in `DECISIONS.md`.

## All legacy M- key tokens removed (2026-12-30)

Removed every accepted Emacs-style `M-` key alias from host/slice/Go key
tables and routing; live/script keys use canonical `A-` notation, with redo on
`C-x C-r`/`C-x r` and mark set on `C-space`/`C-@`. Tests, scenarios, scripts,
and docs migrated accordingly; invalid `M-F8` rejection remains covered.
Coverage: `host-wayland/tests/218-describe-bindings.sh`,
`109-dabbrev-complete.sh`, `118-input-pipeline.sh`,
`233-code-question-record.sh`, Go package tests, and editor checks; details in
`DECISIONS.md`.

## Built-in key tables deduplicate legacy M- rows (2026-12-30)

Removed duplicate legacy `M-` rows from host command/prompt/question/global
key tables; `M-<x>` lookups canonicalize to `A-<x>` so script/API compatibility
and existing `M-x`/`M-/` tokens still work. Distinct `M-/` (redo) and `M-@`
(mark set) remain as legacy aliases and stay hidden from `C-h B`. Coverage:
`host-wayland/tests/218-describe-bindings.sh`, `109-dabbrev-complete.sh`,
`233-code-question-record.sh`, `118-input-pipeline.sh`; details in
`DECISIONS.md`.

## Describe Bindings canonical A- keys (2026-12-30)

`C-h B` no longer lists legacy built-in `M-` alias rows (`M-x`, `M-f`, `M-b`,
etc.) that duplicated canonical `A-` keys; live Alt/Meta keys use `A-`
notation. Script/API alias dispatch and explicit profile bindings are
unchanged. Coverage: `host-wayland/tests/218-describe-bindings.sh`; details in
`DECISIONS.md`.

## VC mode keys under Mode in Describe Bindings (2026-12-30)

Fixed `C-h B` classification for VC mode-key commands registered for all-surface
A-x dispatch: `vc apply hunk` (`a`), `vc next commit` (`>`), and
`vc previous commit` (`<`) now show under `Mode` on the VC surface and are not
listed as global bindings on other surfaces (restoring Code `a` = answer
question). Command registry metadata/dispatch unchanged. Coverage:
`host-wayland/tests/218-describe-bindings.sh`,
`host-wayland/tests/144-vc-equal.sh`; details in `DECISIONS.md`.

## Describe Bindings compact table layout (2026-12-30)

`C-h B` rows/header now have no left indent, use single-space column separators
and capped compact key/command widths so descriptions have more room, and drop
the blank spacer rows. `Mode`/`Profile`/`Global` headings are now full-width
`status_bg` section lines; the pinned block is 6 rows (metadata + column
header). Coverage: `host-wayland/tests/218-describe-bindings.sh`; details in
`DECISIONS.md`.

## Describe Bindings buffer emphasis and duplicate-title cleanup (2026-12-30)

`C-h B` now emphasizes only the buffer name on its `Buffer:` metadata line and
no longer draws the duplicate `Key Bindings` content heading already shown in
the pane modeline. The pinned header block shrinks accordingly from 9 to 7
rows (Buffer/Surface/Context/Profile/Bindings, blank, column header). Added an
explicit root `AGENTS.md` rule not to repeat built-in titles/headings in
content, and updated the existing `DECISIONS.md` title/modeline rule after the
owner flagged the repeat. Coverage:
`host-wayland/tests/218-describe-bindings.sh`; details in `DECISIONS.md`.

## Describe Bindings sticky header, body-only scroll (2026-12-30)

`C-h B` now pins the `Key Bindings` title, metadata lines, and styled
`KEY`/`COMMAND`/`DESCRIPTION` column header; scroll/page/scrollbar movement
applies only to the bindings body below the header (Mode/Profile/Global
headings and rows) in service panes and core. Coverage:
`host-wayland/tests/218-describe-bindings.sh` PPM sticky-header scroll check
and existing 218/231 suites; details in `DECISIONS.md`.

## Describe Bindings grouped table and header (2026-12-30)

`C-h B` / `describe bindings` now groups active bindings into `Mode`, `Profile`,
then `Global` sections (empty groups omitted), with rows sorted by key inside
each group and profile bindings retaining same-key override precedence. The
table header is an uppercase `KEY`/`COMMAND`/`DESCRIPTION` label row on a
filled `status_bg` band with emphasized text and content-derived column widths;
the ASCII `---` separator is gone, and status reports the exact binding count.
Coverage: `host-wayland/tests/218-describe-bindings.sh`,
`host-wayland/tests/231-profile-scoped-bindings.sh`; details in `DECISIONS.md`.

## Code under-bar status model label is clickable (2026-12-30)

The centered model+variant label on the Code under-bar status row is now
clickable like the transcript metadata model label: hover shows the `set code
model` command overlay and hand cursor, clicking opens the existing
provider->model->variant picker for the clicked session without selecting the
status row, and cancel/submit behave as before. Retry rows (which render retry
text instead of the model) expose no target; subagent lanes remain blocked,
busy status rows stay interactive, and dragging on the label still performs
visual text selection. Window UI only; no service/protocol/restore changes.
Coverage: `host-wayland/tests/265-code-status-model-click.sh`; details in
`DECISIONS.md`.

## Code-buffer context-menu run line/code (2026-12-30)

Right-clicking a Code buffer transcript row or the Code prompt input now offers
the Bred run actions: `Run This Line In Shell` / `Run This Line In Other Pane`
on any transcript/prompt target, plus `Run This Code In Shell` / `Run This Code
In Other Pane` on rendered fenced blocks, inline code spans, and prompt
Markdown code. Code-view `line`/`code` sources resolve in the Go service from
the transcript model with the Code view's cwd; plain transcript rows stay
line-only and direct key run-line dispatch on Code still reports a context
mismatch. Coverage: `logic-go/runline_test.go` new Code-view cases and
`host-wayland/tests/266-code-context-run.sh` (transcript fenced/inline/plain,
prompt line/inline, other-pane split/refocus, redaction); details in
`DECISIONS.md`.

## Reattach timeout resets on replay progress (2026-12-30)

Fixed transient false `reattach timed out; container unreachable` errors in
restored Code buffers/subagents after Restart. The reattach timeout is now an
inactivity watchdog: HTTP restored-session discovery/history/permission/form/
question progress resets it, so slow-but-active replay stays `reattach:pending`
until `__reattach.done`, while genuinely silent/unreachable containers still
settle to `reattach:error` after the timeout. Control-event contract, recovery,
and canonical state/frame are unchanged. Coverage: `reattach_watchdog_test.go`
and `opencode-event-fidelity-check.mjs` slow-replay mock; details in
`DECISIONS.md`.

## Prompt global keys and C-h s (2026-12-30)

Global commands now route from active host prompts (including the Code
Prompt) through the shared key table instead of prompt-specific allowlists:
`C-h s` previously fell through to `C-h` Backspace + literal `s` and mutated
the prompt; all built-in `C-h` chords and unscoped profile `C-h` bindings now
dispatch globally, and an unbound `C-h` still backspaces. Root `C-x`/`C-c`
service shortcuts (`C-x d`, `C-x C-w`, pane `C-x 0/1/2/3`, `C-x b`,
`C-x a`, `C-x v *`, `C-x j/l/i`, `C-c A-r`) now work from prompts and
cancel a non-describe prompt before acting; global table bindings (`A-g n`
attention next, `A-g e/h/d/o`, etc.) also cancel the prompt before dispatch. Prompt-local prefixed editor keys remain local.
Coverage: `host-wayland/tests/194-global-keys-everywhere.sh`; details in
`host-wayland/README.md`.

## Code modeline directory path is clickable (2026-12-30)

Code and New Code modeline directory labels now render as clickable path
tokens like other modeline dirs: hovering shows the redacted `open link`
command overlay and hand cursor, clicking a token sends `open-dir` for that
exact path and switches the pane to Dir, with no focus-pane fallback. Window
UI only; no service/protocol/restore changes. Coverage:
`host-wayland/tests/262-code-modeline-dir.sh`; details in `DECISIONS.md`.

## Prompt PageUp/PageDown paging (2026-12-30)

Focused editable prompts (Code prompt/steer, `code-new` title, shell/compile and
other panel prompts) now handle PageUp/PageDown (plus C-v/A-v aliases) by paging
the prompt editor: the page is the visible input row span minus one over
soft-wrapped visual rows for panel prompts and the `code-new` builtin draft
(wrapping long lines at the field width), with a persistent prompt panel
viewport scroll, display-column goal memory across wrapped rows, end clamping,
C-u repeat, unchanged prompt text/mark/history, and additive
`host_prompt_page` logs; picker-only prompts keep their existing page keys.
Coverage: `host-wayland/tests/263-prompt-page-scroll.sh` and
`host-wayland/tests/264-code-new-wrap.sh` plus focused prompt/panel tests;
details in `DECISIONS.md`.

## Modeline mode icon always opens describe buffer (2026-12-30)

Clicking the mode icon at the left of any modeline now always opens the
`describe buffer` Help: Buffer view for that pane/buffer. Service pane icons
(editable, Dir, Code, builtin/special, unfocused split panes) focus the pane
when needed and describe its own view with `source=pointer`; core/no-service
and service-local modeline icons also open describe buffer. Hover shows the
`describe buffer` command overlay and hand cursor; the modified/save indicator
slot is excluded. Window UI only; no service/protocol/restore changes.
Coverage: `host-wayland/tests/261-mode-icon-describe.sh`; details in
`DECISIONS.md`.

## Restart skips the dirty-buffer prompt (2026-12-30)

Normal Restart now skips the `quit-unsaved` “Save these files before
restarting?” prompt and calls `host_restart_request` / exits 7 directly,
because the launcher's automatic restore-save preserves modified buffer text,
point, modified flag, and layout before replacing the service (so answering
`n` previously discarded nothing). Quit/window-close/toplevel close keep the
dirty check since they do not persist a restore auto-save. With
`--no-restore-save` the launcher forwards the flag to the host and Restart
retains the existing dirty-restart guard (y save-all / n discard / cancel).
Coverage: `host-wayland/tests/119-safe-quit.sh`,
`host-wayland/tests/174-cancelled-quit-close-buffer.sh`, launcher host-arg
forwarding test, and `bin/trich-check.sh`; details in `DECISIONS.md`.

## Code Sessions per-directory isolation (2026-12-30)

Fixed host Code Sessions row filtering to use the displayed pane's own ByDir
view instead of the active/first Code Sessions entry, so multiple Code
Sessions buffers (one per directory) keep their directory/rows when focus
moves to another pane or Code buffer (including `A-g a`). Existing per-dir
`code sessions` reuse is preserved. Coverage:
`host-wayland/tests/257-code-sessions-per-dir.sh` and
`tests/245-code-sessions-history.sh`; details in `DECISIONS.md`.

## Bred-style hover command overlay (2026-12-30)

Hovering any host-hittable clickable command target now shows its canonical
command in the existing bottom-left overlay (`kind=command`). The drawn text
includes target arguments for links/paths/URLs (`open link: <path>`, `open
externally: <url>`), while the additive `host_tooltip` log stays redacted to
the safe base command name (no path/URL/secret). Coverage spans window/top-bar
controls, modeline close/dir/Code controls, Dir header/rows, Code
links/model/action chips/question rows, Markdown links, processes/apt rows,
Assist/VC/Man/About/Test Buf, Options/Buffers/Code Sessions/Attention/Search/
execute/context-menu entries and prompts; drag handles, splitters, scrollbars
and non-clickable text show nothing. Window-only, immediate (no Bred settle
delay), partial-redraw scene-hash aware, no service/restore/contract changes.
`tests/259-hover-command.sh` added; `203` and `247` updated; host unit tests
pass. Details in `DECISIONS.md`.

## Code Sessions first-column state glyphs (2026-12-30)

The Code Sessions browser first column now carries one leading glyph per row
before the ID: `?` question, `⚑` permission, `!` error, `x` tool error, `◌`
running, `✔` finished turn (persists after read/restore until the next turn
starts, fails or stops), `▪` stopped. Live state glyphs replace `+` (`+` stays
only for another open idle session); closed history keeps `-`/`~` (`~` itself
is running). The old `*` current-session marker is replaced by bold accent
styling. Service adds additive `domain.sessions.last_turn` (`ok`/`stopped`,
set on successful turn completion, cleared on next start/failure); host logs
add `state=` and search matches state names. Coverage:
`logic-go/code_last_turn_test.go` and
`host-wayland/tests/260-code-sessions-status.sh`. The open path also fixes a
stale `ServiceViewEntry` use-after-free after selection sync (ASAN-clean
history/per-dir runs). Details in `DECISIONS.md`.

## Symbol index SQLite cache tuning (2026-12-30)

The per-context symbol cache (rebuildable ephemeral cache only) now stores
columnar hot metadata plus a compact binary payload in schema/version 2, loads
rows through one packed SQLite projection (no per-row map/JSON decode), uses
`PRAGMA synchronous=OFF` with sidecar-free rollback journaling on writes, and
avoids rewriting the whole database on an unchanged warm-cache materialization
(only changed/deleted keys persist; corrupt removal also safely drops a sibling
journal). Direct 500-file fixture timings: cache load ~13–15 ms -> ~4–5 ms,
full cache write ~24–27 ms -> ~7–9 ms, dirty single-key flush ~2.8 ms -> ~1.0–
1.5 ms; `symbol-index-check.mjs` 500-file `warm_load_ms` ~69–75 ms -> ~16–19 ms
and cold build ~72–76 ms -> ~36–64 ms. Cache file shrank ~450 KiB -> ~196 KiB.
Go `TestSymbol*`, `symbol-index-check`, CGO_ENABLED=0 builds, and schema/version/
corruption/prune checks pass; details in `DECISIONS.md`.

## Scroll responsiveness under live Code streams (2026-12-30)

Scrolling Code/editable views while agents streamed stalled at ~217–345 ms
per scroll because every windowed publish re-wrapped/re-rendered all light
transcript parts during row-ID/selection lookup. Fixed with ASCII width fast
paths, count-only display layout, cached block row-count/prefix lookup, and
single-render materialized updates. `snapshot-hotpath-check` rich-transcript
probe: heavy stream CPU ~1.4–1.7 s -> ~0.22–0.25 s per ~1 s, scroll p50 ~52–81
ms -> ~3 ms (max ~5 ms). Go 472 tests + stages 2/21/36/51/53/59 pass; stage 37
`v2-big` scroll timeout reproduces on unmodified baseline. Details in
`DECISIONS.md`.

## Trich-style Code containers (M8, recorded 2026-12-22)

Owner direction D25: Code buffers use per-buffer opencode containers with only
the workspace plus selected candidate dirs mounted. Backend/tooling landed
2026-12-20: `trich-opencode` per-buffer supervisor/mount selection (`3c9f8c3cc`,
`c5174add1`, `78c34f74f`, `b63866607`), `trich-mounts` candidate parity
(`52f0d642c`), Go service container manager/supervisor (`66abec418`), profile
`code.mounts.extra` plumbing (`a9ef87ebf`), mount privacy hardening
(`3e92eb880`) and `trich-contexts` diagnostics (`4201cf309`). The older static
`--opencode-url` path is the manual/test fallback.

The earlier missing default supervisor lookup and host `code-new` mount
checklist landed in `f43c8e240`; real Docker/provider validation remains M5-T5
owner/host blocked.

Code buffer option defaults (2026-12-29): per-buffer Code agent/model/thinking
switches stay on the focused buffer only; new Code buffers/drafts seed from
effective `code.agent` (default `planner`), `code.provider.agent`,
`code.model.agent`, `code.variant.agent`, and `code.thinking`
(`mid|full|zen`, default `mid`). Global defaults can be changed with
`set global code model` / `set global code agent` pickers, `toggle global code
thinking`, or the Options overlay target-scope rows (`A-x options global`);
changes apply live to new buffers and persist via `option_changes`
(`host-wayland/tests/249-code-default-options.sh` + updated 103/165/216/217;
option-schema parity and profile/profile-config checks PASS). Options overlay
plain string rows are now editable via Enter/e prefilled `option-edit` prompt
with target-layer submit/cancel, sensitive refusal, and bridge persistence
(`host-wayland/tests/250-option-string-edit.sh`). Bred `C-u` universal argument
is matched across editable buffers and prompts (motion/word/line/delete/
self-insert/comment/indent/page/mark/quoted/command/A-x/Dir plus prompt
C-a C-k clear and Bred enable-option C-u disable/enable semantics for
`enable ruler`/`buffer enable ruler`/`highlight occurrences`/`buffer
highlight occurrences`; `host-wayland/tests/251-cu-editor-universal.sh`,
`183-cu-open-file-at-point.sh`, `250-option-string-edit.sh`,
`095-buffers-modehelp.sh` PASS).

## Attention waiting-on-user semantics (2026-12-29)

Attention now means "session is waiting on the user": pending
permission/question, a stopped tool-error (only when a main turn ends on an
unrecovered failed tool), execution/reattach error, and `ready` (main turn
ended normally, awaiting review/next prompt). Recovered tool failures and
historical failed tool rows stay transcript rows only; subagent `done` does not
emit ready. Focusing/selecting a session clears only a plain `ready` turn-end
item; pending permission/question, stopped tool-error, and error items stay
until acted on or recovered. Host clicks send stable `view|row_id` attention_id
without base_seq (live seq churn no longer conflict-noops valid rows; vanished
items return attention_not_found and the live buffer refreshes) and yell on
stale/missing/empty items. The duplicate Assist Code `Pending`
section is removed (top-bar icon + attention buffer are the only attention
surface; Assist keeps Main/Subagents/Subsessions). Attention overview buffer is
renamed Code Overview (A-g o / `code overview`; legacy C-x a/`attention show`;
internal surface `attention`, alias `code-overview`; kind column uses compact
icons in fixed 2-cell slot (?, ! padded; ⚑ permission, ? question, ✘ tool-error,
! error, ✔ ready; one-space kind/title gap and `Code: ` trimmed from displayed
titles; additive restore awaiting state preserves ready/stopped-tool-error items
across restart until focused/acted on; empty attention list renders blank while
empty Enter/click still yells `No pending attention`; below attention, a
Sessions section lists live main sessions in the current context across work
dirs only (subagents and closed Code Sessions history skipped) sorted idle
first then stopped/error/busy with deterministic title/id tie-break, selectable
with the same navigation/click/Enter and activating session focus action
`code-overview` without base_seq). Coverage:
`logic-go/attention_waiting_test.go`, `logic-go/code-ux-check.mjs`,
`host-wayland/tests/062-m6-session-attention.sh`,
`host-wayland/tests/264-code-overview-sessions.sh`,
`host-wayland/tests/245-attention-focus-row.sh`, `m5/workflow-host.sh`.

## Todo queue retired (2026-12-29)

The numbered todo-card queue (001–215) and old milestone task cards completed
and were retired. No task-card worker queue is active; historical briefs
remain available in git history.

Historical M7 digest follows.

## Current milestone

**M7 — Cockpit follow-through (M7-T1..T17/T19..T21/T23..T25 done; M7-T22 done; M7-T26 production syntax library done; M7-T27 host bridge done; M7-T18 approved D22 host integration active; owner decisions D21–D23 approved; M5-T5 and M1 manual checks remain owner/host blockers)**

| Item | State |
| --- | --- |
| Scenarios passing | 3/3 Electron oracle fixtures (`open-edit-save`, `open-file-prompt`, `search-forward`); `--repeat 2` deterministic. Host+core headless Weston passes `open-edit-save` + `search-forward` with rendered buffer PPM/ink/cursor, validator-clean contracts; standalone oracle bridge PASS. M2-T0: `trich-slice --protocol stdio` drives `open-edit-save` over JSONL with byte-identical `.state`/`.frame`/file/point vs direct scenario, contract check PASS (~0.39 s client run). |
| Generic surface/domain model (D19) | D19: do not stretch canonical editor `.state/.frame/.trace` into universal app state; model distinct surfaces — editable document/buffer (canonical editor contract + Electron strict oracle), external/structured view (Code/subagent/tool/prompt/permission/diff/search: identity, items/rows/cells, selection/cursor, actions/hit regions, live updates, not undoable text), structured **Dir listing** view (rows/columns/cells, cursor/selection, sort/filter, marks/status, open same pane/split, up/back, path/worktree context, live invalidation), layout/workspace (frames/areas/panes/tabs, focus, stacks/history, split), and context/domain objects (context, opencode session, agent/subagent, container/workspace, worktree, file/path, permission/attention). Versioned structured view/layout schemas/events for Code/Dir/other views. Oracle split: Electron Bred is strict behavior/UX oracle for text editing, keymaps, commands and modes only; Code truth=opencode API/DB/events (`ext/code`+`test/code-events.mjs`/`test/fake-oc.mjs` translation/UX refs, not parity/UI contract; native Code UX free to improve); Dir truth=filesystem/worktree (Electron Dir UX ref, not bug-for-bug). M3-T6 includes minimal Dir scenario (list, move/select, open, up/back, reflect file changes); M4 combined gate includes minimal Code→file/diff→edit/search/save→return and Dir→open→edit (Dir not pushed to M5). |
| Product direction (D18) | Native Trich is an **agent context cockpit with the editor embedded**: Code buffers/agent workspace are the primary surface, one program/context/window (no companion editor/cockpit). Code buffers are live external-stream views (not undoable text); editable file buffers and Code/subagent views share one per-context service, protocol/view payload, pane/tab layout and focus/keymap/command model. M4 gate is one combined agent+edit dogfood workflow (Code+subagent views, prompt steer, jump/edit/save, return, close/restart window while containers stay alive, reattach Code+file layout); D15 single-file slice stays editor substrate + Electron oracle/contract regression. Metrics also track time-to-usable-agent-context and time-to-open/edit-file. |
| M3-T3 socket/roles/host client (D17) | Go `logic-go/socket.go` + `PROTOCOL.md`: same v1 JSONL over Unix stream socket (`0700` runtime dir, `0600` socket, safe stale/non-socket handling, `--service socket`/`--socket`/`--runtime-dir`/`--token-file`/`--token-env`/`--role`). Per-instance token required at socket hello before context access (missing/wrong rejected+closed, never in logs/state/frame/view/contracts); roles read-only/edit/command ceiling with server-side `capability_denied` and no mutation/seq bump, default-deny shell/LSP inject; multi-client shared serialized context with bounded per-connection writer/coalesced subscriptions, slow client nonblocking; `lifecycle`/`quit` + SIGTERM cleanup; detach/disconnect leaves context alive. Agent CLI `--socket`/token mode + `socket-demo.mjs` PASS; C host `service-client.c` attaches/renders structured `view` and sends `source:"window"` key/text/point/resize/quit with `base_seq`; host detach/reattach, live agent update, role denials, conflict no-op all PASS via `make -C host-wayland check` (headless Weston attach ~0.9–1.6 ms, host ready ~3.6–4.9 ms; cold Go service start→socket ~4–13 ms). `make -C logic-go test` PASS all 11 stages; existing stdio/v0/C-baseline/oracle/contracts unchanged. |
| M4-T1 combined agent+edit dogfood (D18/D19) | `m4/` (`check.mjs`, `combined-host.sh`, `opencode-launch.mjs`, `real-smoke.mjs`, `owner-live.sh`, fixture/transcript/README) + real opencode v2 HTTP/SSE adapter in `logic-go/opencode_http.go`. **Headless Weston combined PASS**: Code main+subagent views, prompt/steer/interrupt, permission/question answer+cancel, diff rows + open-file jump, edit/search/save/split/return; Dir list/move/select/open-split/up-back/sort/edit/refresh + external fs changes; close/reopen window while service stays alive; restore-save + service restart + async Code/subagent/layout reattach + post-attach steer/edit/save. **Real local `opencode serve` v2.4.4 smoke PASS**: auth 401 gate, fresh+live SSE session/subagent discovery, prompt/steer/interrupt, real form question reply/cancel, permission `effect=ask` answer, file edit/save, server/session survives context restart, restore pending first frame→async HTTP reattach + `/message` history reload, post-attach steer/edit/save, secret non-leak. Mock v2 HTTP/SSE PASS. Existing `logic-go` 14 stages/agent CLI/host-wayland checks ALL PASS; canonical contracts/oracle fixtures unchanged. 5-run medians (ms): cold first-frame 6.0 / usable agent 6.7 / open-edit-save 1.7; warm 5.1 / 5.8 / 1.8; restore first-frame 9.9 / full reattach 198.5 / usable agent 201.7 / open-edit 5.5 (150 ms deliberate fixture delay). **Owner real-display g/h dogfood PASS** via `./m4/owner-live.sh` (compositor v4, output scale 2; all 3 PPMs 2000x1200, logs show Code/subagent, split, Dir, restore/reattach `attached`, post-attach edit/save; workspace/token checks pass; evidence `out/m4-owner-live/`). Gaps: real Docker container unavailable (no docker/podman), real tool diff needs model provider (covered fixture/mock), no live fs watcher. |
| M5 surface expansion (D20) | M5-T1..T4 done. **T1 Dir:** service live watcher (`--dir-watch-interval` default 300, 0 off; serialized loop, one coalesced update per changed tick audit `dir-watch`/`watcher`, `invalidation.mode:"watch"`, preserves sort/filter/marks/selection; capability `dir-watch` + lifecycle `dir_watch`) and workspace-confined `dir` create/mkdir/rename/delete/copy/mark/clear-marks/reveal (symlink/escape/root safety, structured errors, stale base_seq no-op, edit role). **T2 Code/attention/diff:** deterministic `domain.attention` (permission→question→tool-error→reattach error, additive `title`/`row_id`) + `attention` op next/prev/focus/list, tool-error rows, unified-diff hunk new-file line + per-row open-file actions, additions/deletions/hunks stats, surface open-file prefers non-error path tool part, symlink-contained `open-file create:true` (`O_EXCL`, `created`). **T3 host cockpit:** parses/logs attention/sessions/listing revision/invalidation/marks/selection/question; status/highlight; window-only transient prompt (open-file create, code prompt/steer, Dir create/mkdir/rename/copy/delete confirm); native service keymap (`C-x g/h/d/2/3/o/b/[/]/p/v/i/C-f`; Dir `j/k/Enter/Backspace/r/Space/u/c/m/R/C/x`; Code `j/k/Enter/y/a/n/Esc`), Dir row click; script commands attention/Dir ops/`open-file-new`/`code-answer`/`code-cancel-question`; M5 headless Weston section PASS. **T4 gate:** `m5/` cockpit fixture, cold/warm/restore perf budgets (5-run medians ms: cold 7.3/8.2/2.3; warm 5.3/6.3/2.4; restore 6.8/173.2/2.9, full reattach 171.8), full `m5/check.mjs --with-workflow` PASS build/fixture/logic-go 33 stages/agent-cli/host check/m4 `--with-real`/contracts/perf/`workflow-host.sh` 3 phases; canonical oracle repeat 2 3/3 PASS; preflight blocked (`container-runtime`,`provider-auth`). M5-T5 real Docker/provider blocked with host checklist in `m5/blockers.md`. Canonical full `node m5/check.mjs --with-workflow` PASS all stages in 83.8 s (oracle 3/3x2 included; perf medians cold 8.4/10.0/3.1 ms, warm 6.4/7.5/2.8, restore 8.4/179.5/181.4/8.8). Canonical v0 contracts/fixtures unchanged; real-display runner render+scenarios PASS scale 2 (ready 58 ms latest run). Integration fixes: surface open-file non-error preference; symlink escape regression; workflow Dir reveal/up. |
| M6 cockpit follow-through (in progress) | M6-T1 code-session create, T2 host code-new prompt/script, T3 host Dir filter/sort, T4 Code external row cursor/selection/activation (`code-row` + diff exact-line open + live preserve/clamp), T5 Dir marks consistency + `delete-marks`/`copy-marks`, T6 editor keymap (search repeat/backward, prompt cursor, word motion, canonical parity), T7 restore completeness (attention cursor, scroll clamp, listing validation, fields `[]`, metadata sanitize), T8 pane-attached watcher scope, T9 agent CLI semantic commands, T10 edge fixture/translation checks, T11 HTTP/SSE resilience (backoff cap, malformed/JSON/read errors, credential redaction, discovery de-dupe), T12 expanded scenarios + C/Go byte parity/contracts, T13 shared realpath confinement for core/Dir symlink chains, T14 host question fields/answer prompt + prompt cursor editing, T15 host Code row render/keys/activate, T16 adapter event fidelity (info-only update, option value, reattach settle, metadata), T17 validator bare `(save)`, T18 watcher stale-mark pruning, T19 agent CLI `code-row`/`code-session` refresh, T20 host Code session switcher, T22 Code row selection restore/reattach, T24 form/question option normalization all merged; 33-stage `logic-go test` + host headless/workflow + `m4 --with-real` PASS. T21 host attention overlay active. |
| M7 cockpit follow-through (in progress) | M7-T1..T17/T19..T21/T23..T25 done: pointer axis/touchpad, host open-file prompt, font zoom, native query-replace, Electron Dir keymap, Dir sort time, HTTP/SSE reattach settle, single-command launcher, pane close/max + splits, m5 scripts refresh, light/dark Solarized theme + commands, token-span renderer/lexical fallback, command registry/A-x execute, large-file foundation (lineStarts/16MiB undo/lazy canonical), windowed view v2 (stage 37; 1MiB 9.7KB/1ms vs 3.5MB/89ms), tree-sitter pilot/normalization/engine adapter/palette, launcher preflight/options. M7-T22 host windowed v2 consumption done (opt-in legacy fallback; windowed 1MiB 7.6MiB/148ms vs legacy 28MiB/1586ms; 10MiB 7.9MiB/375ms). M7-T26 production syntax library active; M7-T18 tree-sitter integration approved D22 queued after M7-T26. 37/37 logic-go stages + host headless/workflow + m4 `--with-real` PASS; canonical v0 contracts/fixtures unchanged. |
| M3-T4 warm standby pool (D8/D9) | Go `logic-go/warm.go` + `warm-launch.mjs`/`warm-check.mjs`: bounded version-keyed pre-spawned standby pool (`--service pool`, `--pool-dir`, `--pool-size` default 2, build key from toolchain+go.mod+sources); one-shot idle workers with minimal env/no context-workspace-buffers-token-secrets-display, activation hands off fresh isolated context/workspace/token/socket/pid; pool 0700/0600, stale/mismatch takeover+reap, SIGTERM/EOF cleanup, cold fallback on empty/missing/crash/token-env/dev build; pool never proxies context state and activated contexts survive pool exit (D17). `make -C logic-go test` 14 stages PASS (warm activation/isolation/version/bypass/fallback/cleanup/secret-safe/metrics), agent CLI/host checks PASS. Final run medians: cold first view 10.2 ms (max 10.4), warm 4.5 ms (max 5.2; 2.3–6.0 ms across runs), restore 12.7 ms (max 14.0); warm under 3-job load 11.1 ms max 13.0; pool+2 standby RSS ~21 MiB idle 0% CPU; warm target ≤15/≤25 ms met, cold/restore separate/unchanged; stdio stays cold, token-env falls back cold; pool is not an editor daemon (no shared mutable context). |
| M3-T5 restore + Code/agent reattach (D18/D19) | Go `logic-go/restore.go` + `restore-check.mjs`: restore schema v1 (atomic `0600`, validated pre-serve, context-id/schema/workspace confinement, no tokens/URLs/parts) for editable buffers (point/mark/modified/unsaved), pane/tab layout/focus/scroll/history, Code/subagent external views + prompt/permission/question UI state + session/container refs, Dir state refreshed from filesystem. Restored first frame served immediately; Code/subagent views reattach asynchronously via fixture or HTTP/SSE (pending → attached, missing/unreachable → structured error attention without blocking editor), early steering/edit/search/save; `restore-save` command-role op; 4-context isolation, mixed-version/schema-version gates, malformed restore rejection. `make -C logic-go test` 13 stages PASS; `make -C host-wayland check` ALL PASS incl split-layout + Code/subagent + editor restore/steer/edit/save. Medians: restore first usable frame 15–18 ms (≤100 ms), restored editor/layout RTT 3–4 ms, full Code reattach 239–242 ms with 200 ms deliberate delay (≤2 s), time-to-usable-agent-context 245–247 ms, time-to-open/edit-file 7–8 ms (headless). Real opencode container validation/deployment pending M4-T1. |
| M3-T6 unified view/layout + Code/Dir (D18/D19) | Go `logic-go/views.go`/`dir.go`/`opencode.go`/`opencode_http.go`/`view_ops.go`: backward-compatible v1 `view_schema:1` with generic surfaces (`editable` documents, `external-stream` Code/subagent views, `listing` Dir), pane/tab layout tree with rects/focus/scroll/viewport/history, workspace/context/domain objects (sessions/files/attention); semantic ops `open-file`, `focus`, `tab`, `pane`, `history`, `view-scroll`, `open-dir`, `dir`, `code-prompt`/`steer`/`interrupt`/`permission`/`question` (all edit role; read-only denied; shell/LSP/clipboard default-denied); non-editable edit/undo/save rejected `read_only_view` with no state/seq/file change; deterministic fake-opencode fixture (main+subagent+tool output+prompt+permission+question) plus structured HTTP/SSE adapter pending real-container validation; Dir list/move/select/enter/up/back/filter/sort/open + `dir refresh` external create/delete/change. `unified-check.mjs` stdio/socket PASS; `make -C logic-go test` PASS all 12 stages; host C parses layouts/views/external/listing, renders multi-pane/tabs/cursor, routes window focus/tab/pane/scroll/Dir/Code ops, script/PPM steps prove Code+subagent↔file edit/search/save/split/return and Dir open/edit/refresh under headless Weston (`make -C host-wayland check` ALL PASS); v0/C-baseline/oracle/scenarios byte-identical. D19 oracle split documented in PROTOCOL/README/DECISIONS. |
| M3-T2 agent CLI (D17) | Stdlib Node CLI (`agent-cli/agent-cli.mjs`) speaking v1 JSONL over stdio: JSONL commands (`hello`/`view`/`seq`/`state`/`open`/`type`/`key`/`edit`/`search`/`save`/`quit`/`raw`) → one JSON response per line, tracks last successful `seq` and sends `base_seq` on every mutation, audit `source:"agent"`/`actor:"agent:<session>"`, transport-isolated `context-session.mjs`. `demo.mjs` PASS: headless edit/search/save with contract-valid state/frame and workspace `alpha\nbeta\n`, simulated `source:"window"` edit conflict → structured conflict/no write → re-read/retry, stale-save no-write, quit/EOF, CLI errors, env/`--bin` audit. |
| M3-T1 context service (D17) | Go stdlib `--protocol stdio --protocol-version 1` / `--service stdio` owns context state headlessly and emits canonical state/frame + structured `view` from one core. v1 envelope: `hello`/version/caps negotiation, id echo, typed response/event framing, monotonic `seq`, sanitized separate audit `source`/`actor`, `base_seq` conflict no-op with current snapshot, `subscribe since_seq` bounded coalescing/slow-subscriber nonblocking, reserved `resize`/`set-point`/`scroll`/`attach`/`detach`/`lifecycle`/`quit`/`propose`. `make -C logic-go test` PASS (~1.1 s; Go unit + v1 checks) and M2 bake-off harness PASS; legacy v0/C parity unchanged. Normative spec `logic-go/PROTOCOL.md`. No socket/roles enforcement/host wiring yet (M3-T3). |
| M2 bake-off result (D16) | All three backends PASS harness correctness (3 scenarios byte-identical state/frame/trace/workspace + contracts; both protocol sessions; Go/TS oracle/failure/transcript parity). **Go chosen** for M3/M4; C slice retained as baseline/reference (still host-linked for now); TS/QuickJS rejected for ~4–10× slower startup/run + runtime dependency. Medians: C build 1.35 s / scenario 5.9–8.1 ms / protocol 4.1–6.9 ms / RSS ~1.4 MiB; Go build 0.47 s warm (6.75 s cold GOCACHE) / scenario 5.9–12.4 ms / protocol 6.6–12.1 ms / RSS ~1.5–2.9 MiB; TS/QuickJS no compile / scenario ~26 ms / protocol 43–69 ms / RSS ~3.1 MiB. Raw JSONs in `m2/results/{c-baseline,go,ts}.json`; toolchains provisioned locally at `/home/matt/tools/m2/` (bake into dev image follow-up). |
| Oracle fixtures | `oracle/fixtures/*.json` recorded from unmodified Electron Bred, sanitized |
| Startup: cold (Electron baseline) | `Ready!` median 305.0 ms (279.3–521.0 ms), wall 319.9 ms, CPU 630 ms, peak RSS 483.7 MiB (headless container, 5 runs) |
| Startup: native Wayland host+slice (headless Weston) | after M1-T7: ready median ~4.9 ms (3.3–8.2) across 5 runs; fontconfig delta ~0.03 ms (direct font), window_configure ~0.01 ms, first_present ~2.5–6.1 ms. `make check` ALL PASS. |
| Startup: native Wayland host+slice (real g, scale 2) | before optimization: bench ready median 95.0 ms (81.0–125.5), over budget. After M1-T7 (render/startup optimization; multiple `startup --runs 5 --warmup 1` calls): medians **30.1 / 30.2 / 31.6 / 32.2 / 40.1 ms**, typical max 33.8–47.7 ms, wall ~42–53 ms, peak RSS 4.9–5.0 MiB — **median within M1 cold budget ≤50 ms**. Occasional single-run display/compositor stall (103–132 ms) can exceed the ≤80 ms max on a busy host; watch `configure_roundtrip`/`display_connect` variance. Raw stage deltas: fontconfig <0.1 ms (direct DejaVu path), window_configure <0.1 ms, present_submit ~5–12 ms, first_present ~4–14 ms; two-roundtrip display_connect remains dominant. Real g scale-2 scenarios `open-edit-save` + `search-forward` PASS (PPM 1600x640, buffer ink 1644/2452, contracts ok). |
| Startup: warm template | M3-T4 implemented (headless Go socket service): version-keyed bounded standby pool; metric = pool activate→fresh context socket+hello+first view. Final runs: warm median **4.5 ms** (max 5.2; earlier unloaded 2.3–6.0 ms), cold 10.2 ms, restore 12.7 ms; warm under 3 synthetic load jobs median 11.1 ms max 13.0 ms; pool+2 idles RSS ~21 MiB / idle CPU 0%; target ≤15 ms median / ≤25 ms max met; cold/restore unchanged and reported separately (D9). stdio remains cold; token-env falls back cold safely. |
| Startup: restore/reattach | M3-T5 implemented (headless): restore first usable frame median **15–18 ms** (max 20 ms, ≤100 ms), restored editor/layout RTT **3–4 ms**, Code main/subagent full reattach **239–242 ms** with 200 ms deliberate delay (≤2 s), time to usable agent context **245–247 ms**, time to open/edit/search/save file **7–8 ms** after usable context; host headless restore attach ~2 ms, host ready ~8 ms; cold M1 unchanged; warm M3-T4 measured separately (see row above). Real-container opencode validation pending M4-T1. |
| Rebuild/test loop | slice build ~0.7–1.0 s; host+slice clean build ~1.5–1.9 s (incremental ~0.8 s); `make check` ~1.2 s ALL PASS. Reference only: JS `npm run check` 11.2 s wall / 16.4 s CPU / 1.1 GiB RSS (not a target) |
| Host CPU/RSS during parallel agents | 3 synthetic jobs (nice 10, 2 s): 44.9% host busy, 253.8 MiB aggregate job RSS, 6.1 s job CPU over 2.07 s wall (8 CPUs) |

## Ready now

- M7-T22 host windowed-v2 consumption is done and merged.
- M7-T26 production tree-sitter syntax library (`syntax/`) active;
  M7-T18 tree-sitter host integration (D22 approved) queued after it. Remaining owner/host blockers: M5-T5
  Docker/provider, M1 real-display manual seat/touch/mixed-DPI checks.
- **M5-T5 real Docker/Podman + provider-backed live tool/diff is blocked** on
  host environment (no container runtime/socket, no provider creds; exact
  evidence + checklist in `m5/blockers.md`). **Owner real-display
  dogfood PASS** for M4-T1 (`./m4/owner-live.sh`, g/h scale 2;
  evidence `out/m4-owner-live/`); M1 real-seat/touch/frameless + h
  mixed-DPI checks remain pending. D19 authority split and D20 M5 defaults
  recorded.

## D18 agent-context-cockpit plan (owner clarification, 2026-12-19)

- Owner spends most time in Code buffers interacting with agents; text editing
  matters but the agent workspace is primary. One program/context/window; no
  separate companion editor or agent cockpit.
- Code buffers, agent sessions/subagents, tool output, prompts/permissions and
  editable file buffers all belong to the **same per-context service, protocol/
  view payload, window, pane/tab layout, focus/keymap/command model**. A Code
  buffer is a live **external-stream view** over an opencode session, not an
  undoable text buffer; model supports both editable and external views.
- D15 single-file edit/search/save remains editor substrate + Electron oracle/
  contract regression suite. The **one M4 dogfood gate** (M4-T1) is combined:
  open Code buffer/session + subagent views, steer/interrupt/answer prompt, jump
  to file/diff, edit/search/save, return, close/restart window while agent
  containers stay alive, reopen/reattach Code session + file buffers/layout.
- M3-T5 restore includes Code session/container reattach + editor buffers/layout
  and reports time-to-usable-agent-context + time-to-open/edit-file alongside
  cold first-frame. Electron Bred is strict oracle for text editing/keymaps/
  commands/modes only; Code truth is opencode API/DB/events (`ext/code` +
  `test/code-events.mjs`/`test/fake-oc.mjs` translation/UX refs, not parity/UI
  contract; native Code UX free to improve); Dir truth is filesystem/worktree
  (Electron Dir UX ref, not bug-for-bug); add combined agent+edit scenario when
  feasible (M4-T1).
- One context service, one window model, one protocol; parallel workers only on
  disjoint surfaces under the same service contract; reversible internal
  defaults proceed without waiting on the owner.

## D17 service-first M3 plan

- Go logic layer is a **per-context headless-capable service** owning
  buffers/undo/prompt/event state; Wayland host is a client (renders `view`,
  sends semantic input/events) and never owns context state; closing/restarting
  a window must not kill the context; agents can attach headless. The M2-T0
  JSONL protocol is the service boundary; stdio first, same protocol over a
  per-context Unix socket/token/roles in M3-T3 (container mounts only its own
  runtime dir; default-deny shell/LSP/clipboard).
- Reserved forward-compatible envelope (M3-T1): `hello` version/capabilities,
  request `id`, per-context monotonic `seq` on state/view/events, optional
  sanitized `source`/`actor` audit metadata, structured `view` snapshot/update
  for the host alongside canonical `.state`/`.frame` text, `subscribe
  since_seq` coalesced updates with slow subscribers never blocking the editor,
  and `base_seq` edit preconditions returning structured conflict with no
  change (proposal path reserved). Canonical v0 `.state`/`.frame`/`.trace`
  remain stable; origin/audit stays out of contracts.
- Before M4: a real agent consumer CLI (M3-T2) must edit a headless context;
  `protocol-client.mjs` is only a test. Keep M3 minimal: no warm template or
  session restore yet in T1–T3; context lifecycle independent of window;
  start/attach/detach/quit explicit; startup budgets watched (Go cannot fork;
  standby workers/caches are M3-T4).

## M2-T1..T4 evidence

- Harness: `m2/bakeoff.mjs`; raw results
  `m2/results/{c-baseline,go,ts}.json`; decision record
  `DECISIONS.md` D16.
- Backends: baseline `slice/` (C, unchanged); `logic-go/` (Go 1.27.5 stdlib);
  `logic-ts/` (QuickJS 2025-09-13 TS/JS). All three byte-identical on existing
  scenarios/contracts and protocol sessions.

## M2-T1 C baseline evidence

`m2/bakeoff.mjs` backend contract + C baseline PASS (all 3
scenarios byte-identical state/frame/trace/workspace + contract checks; both
protocol sessions PASS with point/file/error probe). C baseline metrics
(`m2/results/c-baseline.json`, 8 CPUs, loadavg ~0.6–0.8): clean build median
1.35 s (1.17–1.39), clean removed ~7 ms; scenario mode `open-edit-save` 5.9 ms,
`search-forward` ~6–8 ms, `events-all` ~6 ms wall (CPU/RSS sampling often
reads 0 at this duration); protocol session wall 4.1–5.5 ms (open-edit-save)
and 6.7–6.9 ms (search-forward), mean round-trip 0.27–0.63 ms.

## Blocked / failing

- **M5-T5 blocked (host environment):** no `docker`/`podman`, no
  `/var/run/docker.sock`/`/run/docker.sock`/`/run/podman/podman.sock`, and the
  isolated `opencode serve` v2.4.4 has no provider credentials (prompt fails at
  provider auth). Local real `opencode serve` v2.4.4 smoke + deterministic
  fixture/mock cover adapter semantics; run `node m5/preflight.mjs`
  / import `m5/blockers.md` checklist on a host with runtime + provider auth.
- Direct-Wayland real-display verification still owner/manual pending on g/h:
  interactive real-seat smoke (keymap/modifiers/compose/repeat, typing,
  search/open/save, pointer click/wheel, frameless move/resize/controls),
  mixed-DPI (h eDP-1 scale 2 + HDMI scale 1), clipboard/PRIMARY focus-loss,
  touch on g, wide-character cells/long-line scroll. Headless Weston advertises
  no `wl_seat`; runner service covers startup/scenarios/renders without exposing
  Wayland socket or clipboard. Render + both v0 scenarios PASS scale 2 after M5
  merge.
- Oracle stage in linked worktrees needs prepared `node_modules`/`lib`; canonical
  `node oracle/run.mjs --repeat 2` PASSES 3/3 x2.
- Real g display_connect variance (18–60 ms, occasional ~100 ms stall) keeps
  max gate flaky on busy hosts; median inside budget.

## Approved decisions

- **Q1 budgets (approved 2026-12-19, D12):** `bench/PROPOSED-BUDGETS.md` accepted as
  initial gates — M1 cold ≤50 ms median/≤80 ms max, host rebuild ≤2.0 s wall/≤4.0 s CPU,
  scenario test ≤1.0 s wall/≤2.0 s CPU, 3-job host load ≤60% busy/≤512 MiB RSS/interactive
  cold ≤2× idle; M3 warm ≤15 ms median/≤25 ms max; restore ≤100 ms frame, full agent
  reattach ≤2.0 s without blocking frame. Re-baseline M1 cold/warm/restore on the real
  display host once M1 runs.
- **Q3 host stack (approved 2026-12-19, D13):** C host + direct Wayland
  (`wayland-client` + generated xdg-shell/wl_shm/wl_seat+xkbcommon/wl_data_device/
  wl_output/wl_touch) + system fontconfig/FreeType/HarfBuzz + own frameless chrome;
  SDL3 dropped unless Wayland spike fails; M0-T3 direct-X11 spike kept as debug
  fallback. Verify mixed-DPI (h), touch (g), clipboard/primary, frameless controls,
  and startup on h. Container deps `libharfbuzz-dev`, `wayland-protocols`, `weston`
  added to `docker/opencode/Dockerfile` (rebuild via `bin/oc-ensure` on next launch).
- **Q7 oracle workaround (resolved 2026-12-19, D14):** upstream `b8e33d532` fixed
  the lazy-language loop; wrapper `Text` seed removed and oracle fixtures pass
  deterministically (`--repeat 2`, 3/3) on current main.
- **D21 windowed view v2 (approved 2026-12-20):** additive negotiated
  `view-window-v1`/`view-only-events`/`view-range`/`view_schema:2`; legacy v1
  default and canonical `.state/.frame/.trace` byte-identical.
- **D22 tree-sitter (approved 2026-12-20):** vendor pinned MIT runtime +
  Go/JSON/C (6.97 MB, offline); cached parser library clean build may exceed
  2 s while incremental host stays ≤2 s and startup/warm/restore budgets stay
  unchanged; Go/JSON/C first, lazy worker/window/caps/fallback; use M7-T25
  Solarized token palette + existing theme-mapped classic green/red diff.
- **D23 large-file policy (approved 2026-12-20):** open/save uncapped; 16 MiB
  restore cap symmetric load/save; 16 MiB per-buffer undo byte budget dropping
  oldest snapshots.
- **Q6 dogfood slice (approved 2026-12-19, D15; gate revised by D18):** The
  single-file edit/search/save slice (move/select/edit, undo/redo, `C-s`,
  `C-x C-f`, `C-x C-s`, echo, quit) is retained as editor substrate + Electron
  oracle/contract regression suite. The one M4 dogfood gate is D18's combined
  agent+edit workflow in a single native context/window; Dir buffer + navigation
  remains a follow-on.

## Decisions needed from owner

None — D21 windowed v2, D22 tree-sitter vendoring/build budget/palette, and
D23 large-file policy approved 2026-12-20. M5-T5 still needs a host/environment
with Docker/Podman + isolated provider credentials; M1 real-seat/touch/
frameless/mixed-DPI checks remain owner-host manual.

## Next suggested focus

Complete and merge M7-T22 from the recovered worktree diff, then unblock
M7-T18 for tree-sitter host integration per D22. Owner host quick start:
`./bin/trich` (canonical Go/host
binaries are rebuilt after merges; host g has no Go toolchain so lead must
refresh `make -C logic-go build` after source changes). On the real
g/h display try the M7 cockpit: Dir Electron keys (`n`/`p`, `m`/`u`/`U`/`t`,
`r`, `+`, `c`, `d`, `D`, `T`, `e`, `o`, `s n`/`s s`/`s t`, `F` filter),
`C-x C-j` Parent, `C-x 0`/`C-x 1` pane close/max, `C-x 2`/`C-x 3` pane/frame
split, `C-x C-f` host open-file prompt, `C-=`/`C--` zoom, `A-x` command
palette (`light mode`/`dark mode` once M7-T12 lands). Run
`./m4/owner-live.sh` and `m5/owner-live.sh` for regression checks
and report dogfood feedback. Unblock M5-T5 on a host with Docker/Podman +
provider auth via `node m5/preflight.mjs --require-ready` and
`m5/blockers.md`. Finish pending M1 real-seat/touch/frameless/mixed-DPI/
clipboard checks. Go 1.27.5 is baked into `docker/opencode/Dockerfile`;
optionally bake QuickJS for the retained TS backend.

## General in-view `C-s` search in Buffers, Code Overview, and Code buffers (2026-12-31)

`C-s`/`C-r` open forward/backward incremental search in Buffers, Code Overview,
Key Bindings, and Code transcript views, moving selection through matching rows without
wrapping (stops at the first/last match like editable buffers), with
`C-g`/`Escape` restore, `Enter` accept, and visible match highlighting. Buffers
`f` filter alias was removed (`/` only). Buffers/Overview search is host-local
over visible rows; Code search uses async `workspace-search` `lines` plus
`code-row` `select`. Key Bindings searches its scrollable binding body rows
case-insensitively from the top visible body row (C-s) / bottom visible body
row (C-r) and restores origin scroll on cancel. Options searches its option
rows case-insensitively from the selected option in each direction, with
selection/scroll reveal, highlight, no-wrap stops, and origin restore.
Coverage: `host-wayland/tests/276-view-search.sh`,
`278-keybindings-search.sh`, new `280-options-search.sh`, new
`282-code-search-cg.sh` (Code-buffer C-g cancels search before visual
selection/context menu/pending prefix; physical Escape cancels instead of
quit), `283-searchbar-style.sh` (scaled prompt query, prompt-colour underline
normal/failed, visible-match highlights retained on failed search, same-row
failed C-g partial/full redraw parity), new `285-view-search-exit-recall.sh`
(quiet C-f exit without shrug; double C-s/C-r recalls last accepted term and
skips current row), updated `095-buffers-modehelp.sh` and focused host
regressions; details in `DECISIONS.md` and `host-wayland/README.md`.

## Code stream event deltas + background throttle + Dir watcher idle CPU (M8-T59, 2026-12-31)

Negotiated `view-deltas-v1` now compacts streaming `update` events as a
`view_delta` (changed external `SurfaceView` entry + layout/domain) for
visible/focused and background Code streams; delta-only hidden Code stream
updates coalesce at ~8 Hz, while focused panes keep the 16 ms batch window.
Streaming pending text no longer copies the whole running text into the
pending buffer per batch. Dir watcher full scans derive the immediate snapshot
in the same walk, flat listings skip recursive scans, hashing is FNV-128a/raw
mode, and full scans avoid an immediate duplicate quick poll.

Verification: full `go test .`, `snapshot-hotpath-check.mjs` and
`service-responsive-check.mjs` (non-bench + bench), host unit tests 4411/0,
host `020`/`061`/`224` PASS. Bench deltas: 5000-delta burst event bytes
938,870 -> 165,952 and events 78 -> 26; heavy background stream CPU 110 ->
90 ms/s; concurrent stream payload 2.14 MB -> 0.91 MB and publishes 134 -> 59;
flat large-root watcher soak CPU 12.7% -> 6.3% (380 -> 190 ms/3 s), zero idle
publications. Details in `DECISIONS.md` and `LEDGER.md`.
