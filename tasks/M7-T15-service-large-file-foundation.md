# M7-T15 — Service/core large-file foundation: line index, undo byte budget, snapshot work

Status: done
Owner: agent

## Goal

Planning findings (massive-file syntax data path): current Go service work is
O(N) full-buffer per snapshot/keystroke (`splitContentLines` per view/tab,
`lineSlice` per row scanning from byte 0, `pointLineCol`/`cursorPosition`
full scans, full-text state/frame and duplicate response+event JSON), and
undo retains up to 256 full-text snapshots (multi-GiB on 10 MiB files). Start
the service-side large-file foundation before viewport/windowed protocol or
syntax highlighting. Preserve canonical v0 state/frame/trace and wire view
exactly for existing tests/fixtures.

## File ownership

Edit `logic-go/{core.go,views.go,service.go,scenario.go,sexpr.go,restore.go}` only as strictly needed; new
`logic-go/large-file-check.mjs`; append Evidence card only. Do NOT
edit host-wayland/bin/m5/test.sh/PROTOCOL/ledger/status/root docs/other cards;
lead integrates. Runs concurrently with host M7-T14 and read-only planner.

## Requirements

- Add a per-buffer **line index** (checkpointed line-start offsets or equivalent)
  updated incrementally on open/restore/text mutations/undo/redo/set-text;
  use it for line count/line lookup/window/point-line-col/visible rows so
  snapshot and `buildView`/`buildSurfaceViews`/`buildLayout`/`buildState`/
  `buildFrame` stop rescanning/splitting the whole text per view/row/query.
  Keep canonical byte outputs identical (same split/line/column semantics,
  trailing newline/empty buffer/UTF-8/tabs/CRLF/controls). Do not cache
  unbounded per-line copies; offset index is bounded O(lines).
- Add an **undo byte budget** (e.g. 8–16 MiB per buffer, named constant,
  documented) in addition to existing depth 256: drop oldest undo snapshots
  when over budget (or store inverse edits if cleaner) so repeated edits on a
  10 MiB file cannot retain GiBs; preserve undo/redo behavior/outcomes for
  normal small files and existing tests. Report exact budget/semantics.
- Reduce duplicate snapshot serialization/encoding work safely: avoid
  re-encoding identical event JSON per subscriber where safe (share immutable
  bytes/refcount/copy contract), avoid duplicate full snapshot builds within
  one operation where possible, without changing response/event fields,
  ordering, subscriber queue bounds/drop behavior, conflict no-op, audit/seq,
  or canonical state/frame/view payloads. Keep legacy protocol/wire unchanged
  (viewport/windowed protocol is a later task; do not add it here).
- New `logic-go/large-file-check.mjs` (stdlib Node, service binary
  arg): deterministic correctness + scaling checks on temp workspaces:
  1 MiB/20k-line and optional heavy 10 MiB/200k-line (env/stress-gated if slow)
  open/view/edit middle/save byte-exact/scroll/undo/redo/state/frame sync;
  1 MiB single-line and long-line view/point/save; many split panes/tabs or
  repeated snapshots; repeated edits RSS/undo retention bounded (measure
  service RSS or inspect behavior where feasible); invalid UTF-8/control
  handling consistency with existing canonical semantics; canonical
  state/frame/trace parity on existing fixtures; socket token/secret non-leak.
  Report measured before/after timings and memory where practical; do not
  claim budgets met if only measured on small runs. Additive logs/state must
  not leak secrets/tokens.
- Update comments/docs in touched Go files for index/undo budget. Do not edit
  PROTOCOL/test.sh; lead wires check later.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; full existing 35-stage `make -C logic-go test`
PASS; `node m4/check.mjs --with-real` PASS. Report branch/commits,
exact commands/results, measured large-file timings/RSS, line-index/undo/
encoding design, canonical parity evidence, limitations.

## Evidence (M7-T15)

- Branch `agent/trich-m7t15`; implementation commit `6e12406c1` (this Evidence
  card commit follows it). Files: `logic-go/{core.go,views.go,service.go,scenario.go}`
  and new `logic-go/large-file-check.mjs` only. No edits to
  host-wayland/bin/m5/test.sh/PROTOCOL/ledger/status/root docs/other cards;
  legacy v0 state/frame/trace and v1 wire protocol/view payloads remain
  byte-for-byte unchanged (no windowed protocol added).
- Design:
  - Per-buffer line index in `core.go`: `Buffer.lineStarts []int` holds byte
    offsets of every line start (including the empty trailing line after a
    trailing `\n`, and `[0]` for an empty buffer), bounded O(lines), no per-line
    text copies. `createBuffer` (open/restore) builds it once; text mutations
    (`insertTextCore`, `deleteRange`, `queryReplaceSplice`, `queryReplaceAll`)
    update only the affected start range and shift tail offsets by the byte
    delta; whole-text replacement (`setText`, used by undo/redo) repairs the
    index over the minimal common-prefix/suffix changed range and invalidates
    the one-entry cursor memo. `lineStartPos`/`lineEndPos`/`nextLinePos`/
    `prevLinePos`, `buildState`/`buildFrame` row lines, `buildView` rows,
    `buildLayout` line counts, `buildSurfaceViews` line count/lines,
    `pointLineCol`/`cursorPosition`/`cursorPositionForBuffer`, and scenario
    `lineSlice`/`cursorPosition` all use the index / one-entry point column
    memo instead of full splits/scans per view/row/query. Legacy `utf8CpNext`
    column semantics are preserved for invalid UTF-8, controls, tabs, CRLF,
    empty text, and trailing newlines.
  - Undo byte budget in `core.go`: named `SLICE_UNDO_MAX_BYTES = 16 << 20`
    (16 MiB) caps total retained undo+redo snapshot text bytes per buffer in
    addition to existing `SLICE_UNDO_MAX = 256` depth per stack. Oldest undo
    entries are dropped first, then oldest redo entries, zeroing dropped slots;
    at least the newest snapshot is kept even if a single text exceeds the
    budget. Small-file undo/redo outcomes/point/mark/modified semantics are
    unchanged.
  - Snapshot encoding work in `service.go`: `makeSnapshot` encodes the view
    JSON once and attaches it to the snapshot's `View` cache; `respond` splices
    that immutable fragment instead of re-encoding the view; `serviceSnapshot`
    lazily builds canonical state/frame only when needed (state/conflict/event)
    so mutation responses without subscribers never build discarded state/frame;
    `eventLine` encodes state/frame/audit/subscriber fragments once per snapshot
    and builds each subscriber line from those shared immutable bytes (still
    unique only in the `subscriber` field), preserving field names/order,
    queue bounds/drop behavior, conflict no-op, audit/seq, and response/event
    ordering.
- Verification in the worktree:
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> PASS.
  - `node logic-go/large-file-check.mjs logic-go/.build/trich-service`
    -> PASS (canonical parity on 4 existing fixtures vs compiled C baseline,
    small undo/redo, invalid UTF-8/control/CRLF, 1MiB/20k-line open/view/middle
    set-point/edit/save byte-exact/scroll/undo/redo/state+contract, 1MiB
    single-line UTF-8, many panes/tabs + 8x repeated snapshots + shared
    subscriber event bytes, socket token non-leak, 48-edit undo/RSS bound;
    10MiB/200k-line stress gated by `--stress`/`TRICH_LARGE_STRESS=1`).
  - `node logic-go/large-file-check.mjs logic-go/.build/trich-service --baseline <pre-change bin> --stress`
    -> PASS all checks + 10MiB/200k stress.
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 35 stages (including raw v0 transcript parity, v1 checks,
    socket/hardening/restore/opencode/pane-close, canonical C/Go parity).
  - `node m4/check.mjs --with-real`
    -> PASS combined headless Weston + mock HTTP/SSE + real local opencode
    server smoke.
- Measured metrics (same machine, final script; new / baseline):
  - 1MiB/20k lines ops total: 161ms / 286ms (open 24/31ms, set-point 13/27ms,
    edit 17/29ms, save 17/28ms, scroll 18/29ms, undo 13/72ms, redo 13/26ms,
    state 30/30ms); RSS end 29.66/28.50 MiB.
  - 10MiB/200k lines ops total: 1656ms / 2491ms (open 191/305ms, edit
    147/308ms, save 294/322ms, scroll 140/281ms, undo 119/277ms, redo
    130/278ms, state 326/306ms); RSS end 156.4/204.8 MiB.
  - Repeated edits bounded undo/RSS: 1MiB/20k x 48 edits effective undos
    15 (budget) vs baseline 48; RSS peak 55.8 vs 130.8 MiB, after edits
    54.0 vs 130.8 MiB. 10MiB/200k x 6 edits effective undos 1 vs baseline 6;
    RSS after edits 172.2 vs 248.2 MiB, peak 185.4 vs 292.3 MiB.
  - Single check runtime ~8s cold (including C baseline compile + parity),
    ~33s with `--stress --baseline`.
- Limitations: wire protocol still carries full-text state/frame and all
  surface lines on each snapshot (windowed protocol is a later task); undo
  stores full-text snapshots, bounded in count/bytes but not inverse edits; the
  two `view_ops.go` `pointLineCol(b.Text,b.Point)` call sites remain on the
  text-based wrapper (file outside card scope); single-line column lookup scans
  from the line start per distinct point and memoizes repeated lookups; undo/
  redo index repair finds the changed range via prefix/suffix comparison
  (O(N) bytes for large whole-text undo, once per undo/redo); event JSON lines
  still differ per subscriber in the `subscriber` field (snapshot fragments
  are shared, not the outer line). `large-file-check.mjs` is standalone and
  not wired into `test.sh`/PROTOCOL per file ownership (lead integrates).
