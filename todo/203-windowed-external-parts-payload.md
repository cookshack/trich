# 203 — Windowed external views omit full streamed transcript parts

Status: implemented 2026-12-28 on branch `agent/trich-loop-hotpath`
Priority: p1
Area: service view payload / Code streaming hot path
Verified against: main `9233ee5` (2026-12-28)
Touches: `logic-go/{opencode.go,views.go,PROTOCOL.md,snapshot_hotpath_test.go,snapshot-hotpath-check.mjs,windowed-view-check.mjs,service-responsive-check.mjs}`.

## Goal

Owner: a running trich with a busy Code session appeared to busy-loop; the
service response to every window op/event was multi-megabyte, host.log grew to
tens of MB in minutes, and input conflict retries took ~8 full roundtrips.

## Evidence (owner runtime `out/session/host.log`, 2026-12-28)

- `service_response_bytes` for normal input/scroll ops was ~4.7 MB (e.g.
  `id=w241 bytes=4698260`) and later ~2.17 MB with fewer views open.
- Every service update logged a full ~130-line snapshot; `host.log` reached
  ~64 MB in ~18 minutes; active Code streaming published ~10 events/s.
- Host input retries for `mark-unset`/`C-p` conflicted repeatedly and fell back
  after 8 retries because each 4.7 MB roundtrip was slower than seq churn.

## Change

- Negotiated windowed (`view_schema: 2`) external-stream entries now emit
  `external.parts` as an empty array (`externalViewState.windowedSummary()`);
  identity/status/prompt/permission/question metadata is unchanged. Active
  Code views still receive bounded `window`/`rows` transcript subsets, and
  legacy `view_schema: 1` entries keep the full `external.parts` payload.
- Updated `PROTOCOL.md` windowed payload/limitations docs.
- Added Go regression `TestWindowedExternalSnapshotOmitsTranscriptParts`
  (large transcript no longer leaks into windowed JSON, legacy keeps parts).
- Updated windowed check scripts (`windowed-view-check.mjs`,
  `snapshot-hotpath-check.mjs`, `service-responsive-check.mjs`) to assert the
  bounded parts contract and verify transcript progress via line counts/windows
  instead of `external.parts` text.

## Verification

- `go test -run TestWindowedExternalSnapshotOmitsTranscriptParts` PASS
- `node logic-go/snapshot-hotpath-check.mjs logic-go/.build/trich-service` PASS
- `node logic-go/windowed-view-check.mjs logic-go/.build/trich-service` PASS
- `node logic-go/service-responsive-check.mjs logic-go/.build/trich-service` PASS

## Follow-ups

- Host `host.log` still logs a full view snapshot per service update (~30 KB
  per event); consider lowering default hot logging or throttling repeated
  snapshots in a separate card.
- Host full-frame render of 3840x2110 at ~24-57 ms per Code stream delta is
  still a significant single-core cost; separate render hot-path card.
