# 031 — Service responsiveness under load: async large Dir navigation, watcher idle cost, streaming/large-file snapshots

Status: done — merged `6a523329d` (2026-12-22; 53-stage logic-go suite PASS, async large-Dir/watcher checks + host check PASS)
Priority: p1
Area: logic-go service performance / Dir / watcher / large files / Code streams
Verified against: main `5df10771c` (2026-12-22)
Touches: `logic-go/{dir.go,dir_watch.go,view_ops.go,views.go,viewcache.go,service.go,socket.go,file_watch.go,core.go,restore.go,opencode.go,PROTOCOL.md,README.md}`,
new/extended logic-go checks and `logic-go/test.sh`; host only if additive
view/revision semantics require it (coordinate with 030).
Conflicts: logic-go service/views/dir/restore files serialize with any other
logic-go card; host-wayland serialize with 030. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Keep the serialized Go context service responsive while the daily cockpit has
large directories, live directory/file watchers, long Code transcripts, and
large files open. 011/025 already added Dir caches/bounded windowed listing
and external view caches/publish coalescing; measure what remains on current
main and fix the significant blockers:
1. Large Dir `open`/`up`/`back`/`refresh` still perform directory readdir/stat
   synchronously in the service loop; on 5k+ or nested trees they can stall
   unrelated typing/Code/agent requests for tens/hundreds of ms
   (`dir-latency-check.mjs` currently allows open <120 ms, nav <500 ms, move
   p50 <100 ms).
2. Dir watcher runs periodic full-subtree scans on a 300 ms default interval
   (adaptive throttle + quick top-level checks); on large/deep worktrees idle
   CPU/scan cost may still be material. File watcher polls open buffers every
   750 ms; verify it stays bounded.
3. Streaming Code/active long transcripts and large-file open/window loading
   may still spend measurable service CPU/RSS or block input despite 025.

## Current state (do not redo)

- 011 (`7cd195a13`): cached Dir derivations (visible/sorted/filtered entries,
  display rows, lookup maps), O(1) cursor changes, lazy windowed listing
  rows/entries, saved-entry metadata, payload bounded on 5k windowed moves,
  launcher windowed default. `dir-latency-check.mjs` covers 5k windowed
  bounds/navigation/watcher/cache invalidation; 011 did not make large Dir
  navigation async and still measures synchronous fs work.
- 025 (`776e7e521`): per-view derived caches (`viewcache.go`), external
  per-part row blocks, 2 ms coalescing/batch publish, inactive light
  descriptors, per-schema snapshot building, output/Dir caches.
  `snapshot-hotpath-check.mjs --bench` exists for long transcripts/bursts/
  concurrent typing/Dir.
- 019/023/024 added file watcher/save guard, safe quit/save-all, close buffer;
  M6-T8/T18 scoped Dir watcher to pane-attached listings and prune stale
  marks. Do not redo those semantics.
- M7-T22/M7-T15/M7-T16/M7-T23 provided windowed v2, large-file line index/undo
  budget/lazy canonical, view-point mapping. Canonical `.state/.frame/.trace`
  and legacy v1 bytes must remain unchanged.

## Requirements

- **Measure current main first** with `dir-latency-check.mjs`,
  `snapshot-hotpath-check.mjs --bench`, `windowed-view-check.mjs --stress` (if
  applicable), `large-file-check.mjs`, and a focused concurrent-load probe
  (large Dir open/up/refresh or watcher active while typing an editable buffer
  and streaming Code deltas). Report service RTT/CPU/RSS, payload bytes, scan
  counts/duration, idle CPU over a no-change soak, and largest service-loop
  stalls. Use existing metrics where present; add additive structured output
  if missing.
- **Large Dir navigation without blocking the service loop:** make the slow
  path for large trees (open/up/back/refresh, ideally initial large listing)
  bounded/asynchronous with deterministic pending/refresh semantics, or
  otherwise ensure user input requests are not starved behind readdir/stat:
  - keep authoritative service state and existing op responses/seq/audit;
    no stale/partial listing advertised as final; define pending/invalidation
    fields additively and update `PROTOCOL.md`/tests if negotiated behavior
    changes;
  - preserve sort/filter/show-hidden/backups/cursor/selection/marks/parent
    row/worktree confinement/symlink safety/restore/reveal behavior, legacy
    v1 full payload compatibility, stale `base_seq` no-op, read-only role
    denials, and token non-leak;
  - bound worker concurrency/cancel/coalesce on rapid navigation and cleanup
    on context stop; do not leak goroutines or filesystem handles.
- **Watcher efficiency:** report/optimize idle and active watcher cost on
  large/deep trees while preserving nested-change detection, adaptive
  throttling, pane-attached scope, coalesced update/seq semantics, mark prune,
  and watcher tests. If a platform-specific fast path is used (e.g. inotify
  with polling fallback), keep deterministic behavior in tests and Linux
  portability assumed; otherwise improve scan work/backoff/visibility with
  evidence. Verify no watcher-driven publish/redraw churn while inactive or
  unchanged.
- **Streaming/large-file remaining hotspots:** from measurements, reduce any
  material service-side cost left by 025/011 (e.g. repeated full serialization/
  copy in snapshot/publish for the active window, unnecessary inactive cache
  rebuild, large-file open/window load blocking the loop). Do not rebuild the
  whole snapshot/incremental architecture unless numbers justify it; if a
  deeper delta/incremental stream protocol is needed, propose it for a
  follow-up rather than half-landing a protocol change.
- Extend focused checks (`dir-latency-check.mjs`, `snapshot-hotpath-check.mjs`,
  `large-file-check.mjs`, or a new check) to assert: nonblocking responsiveness
  under large-tree navigation/watcher/stream load, bounded payloads/memory,
  deterministic final state, cache invalidation, canonical/legacy byte parity,
  and no secret/path leakage. Keep checks deterministic and reasonably fast.

## Acceptance

- Before/after metrics table: large-dir open/up/back/refresh and move/select
  latency (p50/max), service-loop stall during a concurrent typing/stream
  probe, watcher scans/CPU/RSS over a soak on a large/deep tree, long
  transcript burst CPU/RSS/publish counts and payload, and any large-file open
  timing. Show what improved and what remains.
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  ALL PASS (report stage count); `dir-latency-check.mjs`,
  `snapshot-hotpath-check.mjs`, `windowed-view-check.mjs --stress` (if used),
  and `large-file-check.mjs` PASS (repeat new/flaky sections at least twice);
  canonical v0/legacy v1 fixtures byte-identical; no token/path leak.
- If host semantics changed additively, run affected host feature tests twice
  and one full host check; host check once otherwise if only logic-go changed
  (report exact commands).
- Report branch/hash, files changed, protocol notes, cache/concurrency bounds,
  measurements, residual risks; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
  edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-031"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-031-service-responsive "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/measurements, and any protocol note to the lead.
