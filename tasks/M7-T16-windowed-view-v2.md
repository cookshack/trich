# M7-T16 — Negotiated windowed view v2 + view-only events + lazy canonical snapshots

Status: done
Owner: agent

## Goal

Planning finding: massive-file scaling fails before syntax highlighting:
`view` payloads include full buffer text and full `lines[]` per view/tab,
canonical state/frame are eagerly built, and every update/response re-encodes
full snapshots. Add an additive, negotiated windowed view mode for host
clients while keeping legacy v1 views/tests and canonical v0 `.state/.frame/
.trace` byte-identical. Depends on M7-T15 service line index/undo foundation.

## File ownership

Edit `logic-go/{views.go,service.go,view_ops.go,protocol.go, socket.go,main.go,restore.go}` as strictly needed, `host-wayland/service-client.c/.h` (client parsing only; `wayland-host.c` belongs to host queue), `logic-go/PROTOCOL.md`, new `logic-go/windowed-view-check.mjs`, append Evidence card only. Do NOT edit host-wayland/wayland-host.c/test-headless.sh/README, bin/m5/test.sh/LEDGER/STATUS/DECISIONS unless lead approves; coordinate lead for protocol decision record D21. Starts after M7-T15 merges; host client can land before host renderer consumes windows.

## Requirements

- Negotiate capability additively via `hello` (e.g. `view-window-v1` /
  `view_schema:2`), default unchanged for existing clients/tests. In negotiated
  mode:
  - Editable/external/listing entries carry viewport window metadata
    `{start_line, lines[], line_count, content_revision, dirty_from_line?,
    truncated/limits?}` for visible/focused pane active tabs (viewport rows +
    overscan), not full `lines[]` or full `buffer.text`; inactive tabs carry
    metadata/line_count only. Keep layout/focus/domain/cursor/selection/actions/
    Dir marks/etc. accurate for visible entries; ensure all existing host
    actions (focus/tab/pane/history/scroll/Code row/Dir ops/attention) work
    with windowed payloads. Explicit range op if host needs nonvisible lines
    (line/byte capped).
  - Host subscriptions opt into **view-only events** (omit eager canonical
    `state`/`frame`; build lazily on explicit `state`/`frame`/legacy op),
    remove duplicate response+event snapshot work where safe, serialize JSON
    once and share immutable bytes across subscribers. Preserve seq/base_seq/
    conflict/queue/drop/audit semantics and canonical builders byte-identical.
  - Window/line/event caps: bounded payload (e.g. 256 KiB window/event target),
    long-line display truncation with UTF-8-safe ellipsis while full text stays
    editable/saveable byte-exact; deterministic structured cap/degrade flags;
    no unbounded JSON to slow/hostile clients. Keep open/restore size policy
    explicit/documented (no silent mismatch between restoreMaxBytes and open).
- Service line index/services from M7-T15 used for O(rows/log N) window
  extraction and point/line/cursor; no repeated full splits/scans per update.
- Host client parses windowed entries/lines bounded and length-aware (caps,
  invalid UTF-8/NUL handling), storing content_revision/dirty metadata for
  future syntax cache; no full-file copy; legacy v1 path still supported.
- New deterministic `windowed-view-check.mjs` (stdlib Node, service binary
  arg): negotiate v2 vs legacy v1, window bounds on 1MiB/20k-line & heavy
  10MiB optional, scroll/focus/tab/pane/edit updates return only window rows
  and bounded bytes, view-only events omit state/frame while explicit state/
  frame equals legacy byte-identical, all semantic ops/conflict/read-only/
  restore/Code/Dir/attention still work, legacy v1 output unchanged, canonical
  scenario parity, token non-leak, socket bounds/slow client. Measure payload
  bytes/latency/RSS before/after.
- Add protocol docs section; lead updates DECISIONS/STATUS/LEDGER/test.sh.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; full 36-stage gate + `m4/check.mjs --with-real` + host
`make check`/`workflow-host.sh` (after host integration) PASS. Report
branch/commits, commands/results, measured payload/latency, protocol/caps/
compatibility, limitations.

## Evidence (M7-T16)

- Branch `agent/trich-m7t16`; implementation commit `f1be797c5` (this Evidence
  card commit follows it). Files: `logic-go/{views.go,service.go,
  view_ops.go,restore.go,PROTOCOL.md}`, new
  `logic-go/windowed-view-check.mjs`, and
  `host-wayland/service-client.{c,h}` only. No edits to
  `wayland-host.c`, `test-headless.sh`, host README, `bin/`, `m5/test.sh`,
  LEDGER/STATUS/DECISIONS, Electron `js/`/`ext/`/`test/`, or `native/`.
- Protocol/capabilities:
  - Additive hello negotiation with `capabilities:["view-window-v1" |
    "view-only-events" | ...]` and/or `view_schema:2`; legacy hello keeps
    `view_schema:1` and full v1 views/events/canonical bytes. hello advertises
    `view-window-v1`, `view-only-events`, `view-range`; v2 hello echoes
    `negotiated_capabilities` and `view_schema_supported:[1,2]`. Malformed
    capabilities/view_schema returns `invalid_request` with no state change.
  - `view_schema:2` entries omit `lines[]` and `buffer.text` (top-level and
    entry `buffer`), add `window:{start_line,lines[],line_count,
    content_revision,dirty_from_line?,truncated?,truncated_lines?,
    truncated_window?,limits}` for active pane tabs/focused view (viewport+4
    overscan) and `line_count`/`content_revision` metadata only for inactive
    tabs; layout/focus/domain/cursor/selection/actions/marks stay accurate.
    Active external/listing rows are windowed subsets (`rows` omitted on
    inactive tabs).
  - Caps/constants: `max_lines:256`, `max_line_bytes:4096`, `max_bytes:262144`
    (256 KiB shared encoded-line budget per view snapshot), `overscan:4`.
    Long display lines truncate at UTF-8 rune boundary with `…` and structured
    `truncated/truncated_lines/truncated_window` flags; full text stays
    editable/saveable byte-exact. M7-T15 line index (`lineCount`/`lineSlice`)
    used for O(rows + log N) editable windows/range/point/cursor; no full
    splits/scans in v2 editable view building.
  - Explicit read-only-allowed `view-range` op (target optional, `start_line`,
    `count` default 64 capped 256, 256 KiB/4 KiB display caps, empty lines
    beyond EOF, deterministic flags).
  - View-only subscriptions omit `state`/`frame` (including initial snapshot)
    while legacy subscribers keep exact legacy events; canonical `state`/
    `frame` builders unchanged and built lazily only for explicit `state`,
    conflict, or legacy subscribers. Mixed subscribers share immutable view/
    state/frame/audit JSON bytes; `seq`/`base_seq`/conflict/queue/drop/audit/
    token rules unchanged. `content_revision` advances on text mutations for
    editable views (scroll/focus/tab/pane do not invalidate) and conservatively
    on mutation for external/listing; `dirty_from_line` hints edited line and
    clears on save.
  - Open/save stays uncapped; restore file cap `restoreMaxBytes=16 MiB` is now
    enforced symmetrically on load and `restore-save` (oversized encoding
    fails explicitly `restore_write_failed`, no unloadable file silently
    written); documented in PROTOCOL.md.
  - Host client `service-client.c/.h` parses window metadata/lines with
    bounded caps (512 lines/16 KiB per line/256 KiB total), sanitizes
    NUL/control to spaces and invalid UTF-8 to `?`, truncates at UTF-8
    boundary with `...`, stores `window_*`/`content_revision`/`dirty`/
    `truncated`/`limit` fields on `ServiceViewEntry`. `service_client_attach`
    remains legacy v1 (`wayland-host.c` unchanged); new
    `service_client_attach_windowed` opts in for the later renderer task.
- Verification in the worktree:
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> PASS.
  - `node logic-go/windowed-view-check.mjs logic-go/.build/trich-service`
    -> PASS all checks (negotiation legacy/v2, 1MiB/20k window/scroll/edit/
    save/range/tabs/panes, long-line UTF-8 + invalid bytes, view-only events/
    canonical parity vs direct scenario, semantic Code/Dir/attention/conflict/
    read-only/restore, socket roles/token/view-only bounds/slow subscriber).
    `--stress` -> PASS 10MiB/200k-line pass.
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 35 stages.
  - `node m4/check.mjs --with-real` -> PASS combined headless
    Weston + mock HTTP/SSE + real local opencode server smoke.
  - `make -C host-wayland check` -> PASS twice (`test: ALL PASS`
    both runs, existing host on legacy path).
  - `./m5/workflow-host.sh` -> PASS all phases (isolated run;
    note a parallel run with host-check hit the pre-existing dir-watch vs
    open-file-new base_seq timing race, not v2/host parsing; rerun alone
    passed).
  - Legacy v1 raw transcript compared against the pre-change binary on
    hello/subscribe/open/view/state/apply/conflict/save: identical except the
    additive hello `capabilities` strings.
- Measured metrics (same machine, final script):
  - 1MiB/20k-line default check (v2 vs legacy): legacy open 3,507,982 B /
    85 ms, view 3,507,982 B / 76 ms, edit 3,508,037 B / 80 ms, RSS 28.43 MiB;
    v2 open 9,661 B / 3 ms, view 9,661 B / 0–1 ms, edit 9,976 B / 0 ms,
    RSS 14.91 MiB; socket 24 edits under paused view-only subscriber 22 ms;
    view-only event payload bounded (<512 KiB assertion; typical ~10 KiB).
  - 10MiB/200k-line `--stress`: v2 open 9,473 B / 18 ms, view 1 ms,
    scroll 0 ms, RSS 29.46 MiB.
- Limitations: host renderer consumption of windows is a later host task
  (`wayland-host.c` still legacy v1; client stores window fields for future
  use); external `external` parts/tool output and Dir listing entry metadata
  are still carried (line-window payload is bounded), and syntax cache
  consumption of `content_revision`/`dirty_from_line` is future work;
  `view_schema:2` windows follow pane scroll (cursor may lie outside the window
  until scrolled) with `view-range` for other lines; open/save uncapped vs
  restore file 16 MiB cap is explicit; `windowed-view-check.mjs` is standalone
  and not wired into `test.sh`/PROTOCOL integration per file ownership (lead
  integrates into DECISIONS/STATUS/LEDGER/test.sh).
