# M7-T22 — Host consumes negotiated windowed view v2 (opt-in) + fallback

Status: done
Owner: agent

## Goal

Make `wayland-host.c` consume the M7-T16 negotiated `view_schema:2` /
`view-window-v1` windows, view-only events and `view-range` so host memory,
frame payloads and scroll/edit latency scale with massive files instead of
copying full lines/text. Keep legacy v1 the default and byte/pixel-compatible;
add an explicit opt-in flag and deterministic legacy fallback. Do not wait for
tree-sitter integration (M7-T18 remains blocked on owner).

## File ownership

Edit only `host-wayland/{wayland-host.c,service-client.c,
service-client.h,test-headless.sh,README.md}` and append Evidence to this card.
Host-wayland files are serialized after M7-T13; do NOT start until lead
confirms M7-T13 merged or paused. M7-T23 concurrently edits logic-go only, so
`view-point` may arrive on main while you work (rebase before finishing and
consume it for editable click). Do NOT edit logic-go/bin/m5/root
docs/LEDGER/STATUS/PROTOCOL. Never push.

## Requirements

- Add opt-in `--windowed-view` flag (requires `--socket`; invalid values
  rejected; update usage/README). Default socket attach stays legacy v1 and
  every existing PPM/log/script/canonical contract stays unchanged.
- In `init_service_client()`: request both `view-window-v1` and
  `view-only-events` via `service_client_attach_windowed`. Inspect hello
  negotiation (`view_schema`, `negotiated_capabilities`, `capabilities`) in
  `service-client.c`; expose schema/negotiated metadata. If service lacks
  capability or schema != 2, cleanly close/recreate and fallback to legacy v1
  with additive `service_window` log (`mode=legacy fallback=1 reason=...`);
  success logs `mode=windowed schema=2 view_only=1`. Token never leaks.
- Add window-aware helpers (`service_entry_line_at(global_line)`,
  `line_count`, row lookup by global `.row`, window metadata/flags) and update
  every renderer/action path that indexes full `lines[]`/`text`/`rows[]`:
  `draw_service_panes` (pane viewport origin stays `first_line`, window lines
  mapped by `global - window_start_line`; missing/truncated rows render
  deterministic marker/blank, never wrong/stale lines), fallback
  `draw_buffer_rows`/`draw_cursor`, status/overlay markers only when actually
  degraded so normal windowed small-file PPM stays identical to legacy.
- Cursor/selection reveal: after point-changing operations (type/key/command
  set-point/search/query-replace/open-file line jump/Code diff activate) ensure
  focused editable point is inside the pane viewport by sending `view-scroll`
  when needed; intentional wheel/scroll must not snap back. Keep axis
  coalescing/clamping. Ensure selected Code/Dir row reveal as needed.
- Code windowed fixes: `host_code_row_index_for_id`/selected index/selected
  row/clamp/kind/Enter/Space/activate must use global `selection_row`/
  `row_cursor_row` or global `.row`/id metadata, not clamp to the window
  subset. Search window rows only for local metadata; offscreen selection still
  activates via global row id/index and auto-scrolls/refetches. Keep
  attention/permission/question/steer behavior.
- Dir windowed fixes: `host_dir_selection` prefers `listing.selection`
  path/kind metadata (fallback line lookup mapped through `window_start_line`);
  pointer Dir click bound uses window/full line count + global line; mark
  toggles filter to viewport rows and use selection metadata; sort/filter/
  reveal/delete/copy/rename/offline selection work from metadata; no wrong-line
  fallback crash.
- Editable pointer click: consume M7-T23 `view-point` op (0-based global line +
  0-based display cell col -> byte offset, exact tab/control/UTF-8 expand_line
  semantics) and send existing `command set-point <offset>`. If service
  rejects/doesn't support `view-point` (old service), log
  `windowed_click unsupported` and no-op instead of silently jumping to offset
  0. Legacy click path unchanged.
- Add bounded `view-range` response parser/helper in `service-client.c/.h`
  and `host_service_view_range_fetch()` (cached by view_id/start_line/
  content_revision, capped lines/bytes/truncated flags); use only for
  viewport gaps after budget/truncation or optional reveal, never per-frame
  normally. Add response-line/array safety bound documented; do not break
  legacy conflict responses with multi-MB canonical state/frame. Keep
  `service_client_attach` legacy.
- Add window/revision log hooks for future syntax cache: `info service_window`
  per active pane entry (`view/start_line/lines/line_count/content_revision/
  dirty_from_line/truncated/truncated_lines/truncated_window/limits`), optional
  `service_render missing=...`, payload size/ms if practical. Never trust
  `dirty_from_line` as edit-only until M7-T23; invalidate by revision/window.
- Preserve shared-window budget starvation behavior deterministically (later
  panes may be truncated/empty) and surface via flags/logs/markers + optional
  `view-range` gap fill; document limitation.
- Do NOT implement syntax spans/spans cache/tree-sitter; leave clean window/
  revision hooks for M7-T13/M7-T18.

## Tests / acceptance

- Append M7-T22 headless Weston section (or included check script from
  `make check`) covering: default legacy unchanged; `--windowed-view`
  negotiation schema 2/view-only logs and no state/frame payloads in normal
  updates; invalid/no-socket flag rejected; fake legacy service fallback to
  legacy v1 with log and working render, token non-leak; 1MiB/20k-line open/
  scroll middle+bottom/edit/save byte-exact with window flags/revision;
  10MiB/200k stress open/scroll/edit within timeout, bounded payload/RSS vs
  legacy 1MiB; 1MB UTF-8 long line clipped `…` + byte-exact save + PPM ink;
  invalid UTF-8/NUL/control sanitization; multi-pane/tab/focus independent
  windows + inactive metadata + budget truncation deterministic; cursor follow
  on type/set-point/open-file jump and no snap on wheel; editable pointer click
  via view-point + old-service no-op log; Dir > viewport offscreen
  select/mark/reveal/open; Code row subset offscreen select/Space/Enter/diff
  open; small windowed first frame PPM equals legacy; new logs + token checks.
- Run `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland
  check` twice ALL PASS, `./m5/workflow-host.sh` PASS,
  `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  PASS (37+ stages), `node m4/check.mjs --with-real` PASS.
- Update README with flag, negotiation/fallback, caps/degrade, logs, measured
  1MiB/10MiB payload/RSS/frame numbers vs legacy, pointer behavior, limits.
- Report branch+commit hash, commands/results, metrics, files changed,
  limitations.

## Evidence

### Evidence (2026-12-20)

Branch: `agent/trich-m7t22`
Commits:
- `7446e7ef5` M7-T22: WIP windowed host implementation
- `a0b5e3b2b` M7-T22: complete windowed host fixes and headless coverage
- final docs commit (README + this card) on the same branch

Files changed: `host-wayland/wayland-host.c`,
`host-wayland/service-client.c`,
`host-wayland/service-client.h`,
`host-wayland/test-headless.sh`,
`host-wayland/README.md`,
`tasks/M7-T22-host-windowed-view-consumption.md`.
No edits to logic-go, bin, m5, root docs, LEDGER/STATUS/PROTOCOL/DECISIONS,
`native/`, or Electron files.

Implementation note: fixed WIP issues before final gates:
- Dir viewport mark toggle snapshots names before each `dir mark` request
  (responses replace parsed view/entry storage).
- Syntax document keys include `|rev=<content_revision>` in windowed mode.
- Reveal sends absolute `view-scroll {"pane":...,"y":target}` (relative `dy`
  can clamp against stale pane `ScrollY` after switching to a shorter tab/view);
  deliberate wheel scroll still sends `dy` and does not snap.
- Windowed click copies the view id before `host_apply_command` and
  pre-checks offered `view-point`, logging `windowed_click unsupported` and
  no-oping on old/rejecting services.
- `view-range` fetch validates response `view_id`, `start_line` and
  `content_revision` and avoids use-after-free of view snapshots across range
  gap prefetch.
- Test section covers negotiation/fallback, large files, pointer, Code/Dir,
  multi-pane/tab/budget truncation/range, additive logs and token non-leak;
  fake service helpers and test fixtures are cleaned up via `M7T22_FAKE_PID`.

Final gate commands and results (worktree `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t22`):

1. `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
   - run 1: RC=0 `test: ALL PASS`
   - run 2: RC=0 `test: ALL PASS`
   - evidence lines: `long UTF-8 truncation/save payload=4095 PASS`,
     `invalid/NUL/control sanitization payload=35 PASS`,
     `10MiB byte-exact/window/render payload=12481 PASS`,
     `10MiB view bytes=13395 legacy1MiB view bytes=3256886 PASS`,
     `RSS windowed10MiB=7644KiB legacy1MiB=41980KiB` (run 1) and
     `RSS windowed10MiB=7696KiB legacy1MiB=41260KiB` (run 2),
     `test: PASS M7-T22 host windowed view negotiation/fallback/large-file/pointer/Code/Dir/multi-pane under Weston`
2. `./m5/workflow-host.sh` — RC=0
   `m5-workflow: PASS all M5 combined headless Weston workflow phases`
3. `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test` — RC=0,
   37/37 stages PASS including `windowed-view-check: PASS all M7-T16 windowed view v2 checks`
   and `PASS all M5-T1 ...` combined suite.
4. `node m4/check.mjs --with-real` — RC=0
   `m4-check: PASS all combined agent+edit acceptance checks in 9389ms`
   and `real-smoke: PASS` (real local opencode server process; secret non-leak).

Measured metrics (headless Weston 800x300, standalone benchmark on this
worktree, 2026-12-20; 1 MiB/20k and 10 MiB/200k open/scroll/point/text/save):

| case | max RSS | first_present | exit | initial view bytes | window payload | render payload | render ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| legacy 1 MiB | 28,232 KiB | 36.300 ms | 1,586.103 ms | 3,256,886 B (test probe) | n/a | n/a | n/a |
| windowed 1 MiB | 7,564 KiB | 11.809 ms | 148.184 ms | 11,177 B | 765–971 B | 561–563 B | 6.3–15.1 ms |
| windowed 10 MiB | 7,868 KiB | 26.009 ms | 374.561 ms | 11,397 B | 765–988 B | 561–563 B | 7.7–17.0 ms |

Windowed `view`/update responses stayed ~11.2–12.1 KiB vs 3,256,886 B for
legacy 1 MiB; 10 MiB windowed PPM ink was 42,322 pixels. Timing/RSS vary with
host load; exact byte/payload/window/range/degrade checks are deterministic in
`test-headless.sh`.

Limitations: current service shared-window budget can starve later panes/entries
(surfaced by flags, degraded status and bounded `view-range` gap fill); client
caps truncate displayed lines over 16 KiB and sanitize invalid/control bytes
for display only while saves remain byte-exact; tree-sitter integration remains
M7-T18; syntax cache invalidation is window/revision-keyed. Legacy v1 remains
the default and `--windowed-view` is opt-in per host.
