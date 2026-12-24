# 025 — Service view snapshot hot path: per-view caches/revisions, Code/external rows, publish coalescing

Status: done — merged on main as `776e7e521`.
Priority: p1
Area: logic-go / view snapshots / Code streams
Verified against: main `e7c4e028f` (2026-12-21)
Touches: `logic-go/{views.go,service.go,opencode.go,opencode_http.go}`,
`logic-go/{windowed-view-check.mjs,test.sh,README.md,PROTOCOL.md}`
as needed, new check/bench script; host-wayland files only if revision/windowed
semantics require host test/log updates.
Conflicts: `views.go`/`service.go` are shared with 011 (Dir/windowed default),
012 (conflict/pipeline), 016 (Code cockpit), 019/023/024 (view/lifecycle/
restore) — serialize logic-go integration with those; host changes serialize
with host cards; do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make view snapshots proportional to what actually changed. Today one edit or
Dir move rebuilds derived rows for **every** view, and every streaming opencode
delta event rebuilds/publishes a full snapshot for every external/Code view —
including long transcripts and inactive tabs. On a daily cockpit with long
agent sessions this can dominate CPU and starve typing/Dir movement even after
the host renderer (010) is fast. Cache per-view derived data with accurate
content generations, avoid discarded/inactive work, and coalesce external
event publishes; keep canonical v0/legacy v1 unchanged.

## Current state (do not redo)

- `opencode.go` `handleExternalEvent()` handles one `openCodeEvent` at a time:
  `applyOpenCodeEvent()` then `makeSnapshot(audit)` + `publish(snap)` if
  changed. `opencode_http.go` `streamEvents()` emits every SSE event
  (including `session.text.delta`, `session.reasoning.delta`,
  `session.tool.input.delta` — see `applyOpenCodeEventCore`), and both service
  loops (`service.go` stdio loop and `socket.go` loop) select one
  `svc.extEvents` item per iteration. A long streaming part accumulates text
  and triggers a full snapshot/JSON encode/publish per delta (quadratic work).
- `views.go` `buildServiceViewMode()` calls `syncContentRevisions()`, then
  `buildLayout()` then `buildSurfaceViewsMode()`. `buildLayout()` calls
  `viewLineCount()` for the active tab of every pane, which for an external
  view calls `renderExternalLines()` → `buildExternalRows()` (full transcript),
  and for a listing calls `buildDirRows()`. Then `buildSurfaceViewsMode()`
  calls `buildExternalRows(rec.External)` again for **every** external view,
  even inactive windowed tabs whose rows/lines are discarded (`windowed` active
  check happens after building), and `buildDirSurface()` for listings. Output
  views call `rec.Output.linesCopy()` every snapshot.
- `buildExternalRows()` rebuilds all rows from `ext.Parts`: allocates a
  `viewRowItem` with `Cells`, `Actions` (`map[string]any` slices), `Hit`
  pointer and text per line, splits multiline part text, parses tool/diff
  summaries/actions; then `windowRowsSubset` copies only the visible window.
  `rowSelectionIndex`/cursor/selection calculations happen on the full slice.
  Inactive windowed external tabs need only metadata/line_count/cursor/select
  state, not full rows.
- `syncContentRevisions()`: editable content_revision is precise (buffer
  `textGen`), but non-editable external/listing views increment `contentRev`
  on **every** seq change (`seqChanged`), so any cache keyed by content
  revision would invalidate on unrelated typing/Dir/focus ops. The M7-T23 note
  explicitly allowed conservative non-editable behavior, so changing it needs
  exact per-view dirty tracking + protocol/test/doc updates (windowed-only;
  legacy v1 bytes unchanged).
- `makeSnapshot()` builds one view using `windowed := s.cur != nil &&
  s.cur.windowed` (last handled client), then `publish`/`eventLine` may build
  another view for subscribers whose negotiation differs (windowed view-only
  host vs legacy/agent client). With mixed clients this duplicates view builds
  and can build full legacy views/text when only a windowed view-only host is
  listening.
- `dir.go` Dir row/sort/listing rebuilds and bounded windowed listing entries
  belong to 011; coordinate shared per-view generation/cache helpers rather than
  both cards rewriting `views.go` differently.

## Requirements

- **Coalesce external/Code event ingestion and publishing:** drain/batch
  pending `extEvents` (bounded batch per loop turn or short frame-scale
  interval, e.g. coalesce bursts of deltas) applying state in order, then
  build/publish one snapshot for the batch. Do not starve window/agent
  requests, watcher results, or shell/man/search events (bound batch size/time;
  provide fairness). Preserve final state/order, reattach/permission/question/
  form/attention/diff actions, and define observable seq/audit/publish
  semantics for coalesced events (existing tests/docs updated; if a protocol
  contract changes, propose the additive wording for lead/owner). Also consider
  coalescing only publish while applying every state update (no lost events).
- **Per-view derived caches + accurate content generations:** cache external
  rows/lines/count/row-id lookup and output lines/count keyed by actual content
  change, not global seq; update per-view content_revision/dirty generations
  when that view's actual content changes (parts/text/status/error/reattach/
  permission/question/prompt/selection-relevant state; listing entries/marks/
  sort/filter/visibility/path/invalidation; output lines/status; coordinate
  with 011). Editable revision semantics unchanged. Reuse cached slices across
  `viewLineCount`, `buildSurfaceViewsMode`, `renderExternalLines`, restore/
  selection lookups; never mutate cached shared slices; bound cache memory
  (per-view/total cap, eviction/rebuild, report cap/RSS). Update windowed
  revision semantics/docs/tests (`windowed-view-check.mjs`, host tests if they
  assert revision stability); legacy v1/canonical bytes unchanged.
- **Avoid building discarded/inactive work:** for windowed inactive tabs compute
  only needed metadata/line_count/cursor/selection without building full
  `buildExternalRows`/`linesCopy`; for active windowed external/list views
  build only the visible window where practical (or lazily/ incrementally) so
  long transcripts do not allocate every row on each update. For streaming
  parts, make updates sublinear where feasible (incremental append/row cache or
  cache per block/part; at minimum avoid rebuilding the entire transcript for
  every delta beyond the coalesced batch) and report the chosen approach + cost
  for a 10k-row transcript. Preserve all row kinds/cells/actions/hit regions/
  mark/diff/open-file semantics and legacy full payloads byte-for-byte.
- **Per-subscriber negotiated view building:** stop using global `s.cur` to
  pick windowed/legacy for a snapshot shared by subscribers; build/cache view
  payloads per negotiated subscriber capability (windowed+view-only host gets
  only bounded windowed view; legacy clients still get legacy view/state/frame
  as before). Avoid duplicating full view builds per event; coordinate with
  012 for conflict responses (do not send full state/frame to view-only
  windowed subscribers).
- **Measure/test:** extend/create logic-go checks (and 009 harness cases) with
  a synthetic long Code transcript (e.g. 5k–20k rows, long tool output/diff/
  text parts, active + inactive/subagent views) plus burst delta streaming and
  concurrent editable typing/Dir move; measure view build ms, changed-view CPU,
  payload bytes, publish/snapshot counts, and host input/Dir latency before/
  after. Assert no stale rows, actions still work, selection/cursor/revision
  semantics, coalesced final text exact, undo/edit unaffected, token non-leak.
  Run existing `make -C logic-go test` all stages, windowed-view-
  check (`--stress` if applicable), m4 mock/`--with-real`, host checks if host
  touched; report any test expectation changes with evidence.

## Acceptance

- New/extended snapshot/Code-stream check PASS (headless; repeat at least
  twice) and existing `PATH=/home/matt/tools/m2/go/bin:$PATH make -C
  trich test` ALL PASS (report stage count).
- `node logic-go/windowed-view-check.mjs` (+ `--stress` if
  supported) PASS; canonical v0/legacy v1 fixtures byte-identical; no
  secret/token/path leak regression.
- Measurement table: long-transcript build/publish CPU/ms/payload before/after
  and editing/Dir latency under streaming; report cache memory bounds, chosen
  coalescing interval/batch policy, revision semantics changes, and residual
  risks.
- Report branch/hash, files changed, exact commands/results, and any protocol/
  contract note for lead recording.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-025"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-025-snapshot-hotpath "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Start after 009 baseline; confirm with the
  lead that logic-go `views.go`/`service.go` are not being edited by 011/012
  (serialize/rebase on them). Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.
- Commit one trich commit (or clearly ordered cache/coalescing/tests
  commits); report branch, hash, tests/results, measurements, and risks.
