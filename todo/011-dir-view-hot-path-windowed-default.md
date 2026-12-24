# 011 — Dir hot path + bounded windowed listing + windowed v2 default

Status: done — merged on main as `7cd195a13` (WIP `d30707fb5`/`34f7ad21a`; 51/51 logic-go, dir-latency PASS, launcher check PASS, 117-dir-windowed twice PASS; 093-gutter pre-existing failure remains)
Priority: p1
Area: logic-go / Dir / view payload / launcher
Verified against: main `e7c4e028f` (2026-12-21)
Touches: `logic-go/{dir.go,views.go,view_ops.go,service.go}`,
`logic-go/{dir-latency-check.mjs,test.sh,README.md}` and new check
scripts as needed; `bin/{trich,trich-check.sh,README.md}`;
`host-wayland/{service-client.c,service-client.h,wayland-host.c,README.md}`
and host tests for windowed listing fields/rich Dir rows/logs.
Conflicts: logic-go `views.go`/`service.go` are also touched by 025 (external/
snapshot caches) and 012 (service conflict/pipeline) — serialize logic-go
integration; host-wayland files serialize with 010/012; launcher changes are
isolated but update its checks; 019/023/024 also touch views/restore/lifecycle
(narrow rebase). After 001/002 use split module/test paths. Do not edit
`LEDGER.md`, `STATUS.md`, or `DECISIONS.md`.

## Goal

Make Dir cursor movement and listing snapshots proportional to what changed,
make windowed view v2 the normal daily path, and stop shipping full directory
entry metadata per key. Keep legacy v1 byte-compatible for existing clients and
canonical v0 contracts unchanged. External/Code transcript caching and generic
per-view snapshot revision/coalescing are owned by card 025; coordinate shared
view-cache plumbing with it instead of duplicating it here.

## Current state (on main `fc3fa2530`)

- `dir.go`: `dirDisplayRows()` calls `displayDirEntries()` →
  `visibleDirEntries()` + `sortDirEntries()` (allocates/copies/filters and
  stable-sorts **all** entries) every call. `buildDirSurface()` calls
  `dirDisplayRows()` **and** `displayDirEntries()` again (two more
  copies/sorts). `handleDirOp` actions (`move`, `select`, `filter`, `sort`,
  marks, etc.) call `dirDisplayRows()` just to clamp/validate cursor. On every
  snapshot `views.go` `buildServiceViewMode` → `buildSurfaceViewsMode` calls
  `buildDirSurface(rec.Dir)` for listing surfaces (and `buildExternalRows` for
  external surfaces), so a `j`/`k` re-sorts the directory and rebuilds view
  payloads repeatedly.
- `dirListingState.Entries` is always the full sorted/filtered `[]dirEntry`
  array. Windowed v2 windows `SurfaceView.Rows`/`Lines` via
  `extractViewWindow`/`windowRowsSubset` for active listing panes, but
  `Listing.Entries` stays full — so windowed `j`/`k` still serializes/parses
  all entries. Host `service-client.c` parses `listing.entries` into
  `listing_entry_items` and `wayland-host.c` rich Dir columns/actions use it
  (`host_dir_find_entry`, `n_listing_entry_items`, `listing_entries`/hidden/
  backup counts, `service_listing` logs, marks/chmod/link/touch paths).
- `views.go` `buildLayout()` calls `viewLineCount()` for the active tab of
  every pane; for a listing that calls `buildDirRows()` (another full
  sort/copy). `buildSurfaceViewsMode()` then calls `buildDirSurface()` for
  every listing view, which itself calls `dirDisplayRows()` + `displayDirEntries()`
  and then builds `Lines` by copying every row text before windowing. Inactive
  windowed listing tabs still pay the full `buildDirSurface` (rows/listing are
  computed before the `isActive` check). `buildDirSurface` also scans `entries`
  linearly to find the selected row's path, and `dirDisplayRows` builds
  Cells/Actions/Hit for every entry even when only a viewport window is sent.
- Legacy-vs-windowed note: `--windowed-view` negotiation (`services`/`hello`)
  already sets `view-only-events` in host `service_client_attach_windowed`;
  keep that; the remaining bay is `Listing.Entries` and the repeated Dir
  builds, not state/frame materialization.
- `bin/trich` forwards `--windowed-view` only when explicitly passed;
  default launcher sessions attach in legacy v1, sending full
  buffer/state/frame/rows/listing entries per mutation.
- Watcher work is already in place (`dir_watch.go`: async bounded quick/full
  scans, adaptive throttle, one coalesced publish/tick; commits `b0d8a61a2`,
  `d69934981`, `fa04620b3`; `dir-latency-check.mjs` exists). Do not redo it;
  reuse/subject it to latency checks with typing/watcher active.

## Requirements

- **Cache Dir derivation:** memoize visible/sorted/filtered entries, display
  rows, row count, and name/ID lookup maps per `dirViewState` generation keyed
  by entries/actual content revision/sort/filter/show-hidden/show-backups
  (marks/cursor/selection changes must not invalidate rows; entry/metadata/
  watcher refresh must). `move`/`select` become O(1) cursor changes with no
  full sort/copy; `dirDisplayRows`, `buildDirRows`, `buildDirSurface`, and
  `viewLineCount` reuse the same cached rows/entries; remove the duplicate
  `displayDirEntries` calls and linear selected-row scan. Correctly invalidate
  on navigation, refresh, watcher result, visibility toggles, sort/filter,
  marks, restore, and file metadata changes; preserve time-desc default/sort
  ties, parent row, cursor clamp, selection path/status, revision/invalidation,
  and all existing Dir semantics.
- **Avoid repeated per-snapshot rebuilds:** all Dir view builds use the caches
  above, including `buildLayout`'s active-tab line count and inactive tab
  metadata; avoid constructing full row Cells/Actions/Hit for entries outside
  the windowed active viewport (lazy window row/entry builders) while keeping
  legacy full payloads correct. External/Code/output view caching belongs to
  025; coordinate shared helper/generation plumbing. Keep the full snapshot
  protocol semantics unless an additive negotiated delta is clearly justified;
  no stale views or missed updates, and legacy v1 must remain unchanged.
- **Bound windowed listing entries:** in negotiated windowed v2, `listing.
  entries` must be bounded like `rows` (entries covering the active viewport
  window + overscan aligned with the window rows, or an additive range
  mechanism) rather than all entries; carry total/visible counts/status
  additively so host `service_listing` logs/status/empty-dir behaviour and
  hidden/backup counts stay correct. Keep the selected entry metadata/name
  available even when the selection row is temporarily just outside the window
  (host reveal/scroll then updates the window); verify row actions (open
  file/dir, chmod, link, touch, mark/toggle-marks, file create) and rich
  columns work for windowed rows. Update host `service-client.c`/
  `wayland-host.c` parsing/render/logs and tests for the subset, preserving
  legacy full-entry behavior byte-for-byte (legacy v1 untouched). Verify
  5k+-entry Dir `j`/`k`/`open`/`up`/`back` windowed payload size does not scale
  with entry count; report remaining payload bytes (windowed `view-only-events`
  already negotiated by host; verify kept).
- **Measure navigation fs work:** `dirNavigate`/`dirRefresh` read+stat entries
  inline in the serialized service loop. Measure `open`/`up`/`back`/`refresh`
  on the 5k-entry fixture with 009; if they breach the interactive budget or
  block unrelated typing, cache/bound the work or make the slow path async
  with deterministic pending/refresh semantics (coordinate protocol/restore
  tests), or report a scoped follow-up with evidence rather than leaving it
  hidden.
- **Make windowed v2 the default daily path:** launcher forwards
  `--windowed-view` (or equivalent negotiation) by default while preserving
  automatic legacy fallback when the service/build does not negotiate it.
  Keep an explicit escape hatch for debugging/tests (`--legacy-view`/env or
  documented equivalent; additive host option only if needed, coordinate host
  file conflict) and keep explicit `--windowed-view` accepted/forwarded.
  Update `trich-check.sh` and reader docs; verify default windowed launch
  end-to-end (edit/save/search/split/restore/Code/Dir; no token leak). Guard
  existing windowed host behavior and launcher argv expectations.
- **Watcher/interaction interaction:** verify Dir moves/typing with the watcher
  active (background file changes) do not drop input, churn full rebuilds, or
  regress latency; watcher still detects nested changes and preserves
  sort/filter/marks/selection. Do not change watcher semantics unless required
  for measured latency; report if watcher-driven snapshots need a follow-up.
- Extend `logic-go/dir-latency-check.mjs` (or add a focused check) to assert:
  large-dir move/select/open/up/back with watcher active; windowed move payload
  stays bounded while legacy remains correct; cache invalidation across
  sort/filter/visibility/marks/refresh/watcher; cursor/selection/restore
  semantics; no secret/path leakage beyond existing conventions.

## Acceptance

- `node logic-go/dir-latency-check.mjs` (extended/new checks) PASS;
  report before/after windowed move payload bytes and service/view timings for
  a 5k-entry dir.
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  ALL PASS (report stage count); existing protocol-v1/windowed/unified/socket/
  restore checks unchanged.
- `./bin/trich-check.sh` PASS (updated default-windowed
  expectations), `make -C host-wayland check` once if host files
  changed (affected feature script(s) twice for new/flaky assertions; see
  README host test pattern), and m4/m5 workflow checks unaffected.
- Canonical v0 `.state/.frame/.trace` and legacy v1 view payloads unchanged;
  no token/secret leak; windowed default owner real-display smoke instructions
  reported.
- Report branch/hash, touches, test results, before/after payload/timings,
  cache invalidation tests, and residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-011"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-011-dir-windowed "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Confirm with the lead that host-wayland is
  quiescent before editing host files (and that 012's logic-go changes are
  not concurrently editing the same files); rebase on 009/010 as needed.
- Commit one trich commit (or clearly ordered logic-go/launcher/host
  commits); report branch, hash, tests/results, payload/timings, and risks.
