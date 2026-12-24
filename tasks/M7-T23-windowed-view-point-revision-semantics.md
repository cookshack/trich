# M7-T23 — Service windowed click mapping (`view-point`) + content-revision/dirty semantics

Status: done
Owner: agent

## Goal

Close the two M7-T16 protocol gaps M7-T22 planning found, additively and
without changing legacy v1/canonical bytes: (1) a read-only `view-point` op so a
windowed host can map a click on a global line/display cell to a byte offset
with exact host `expand_line`/`offset_for_text` semantics (tab stops 8, one
cell per rune/UTF-8 step/control substitution) without full `buffer.text`;
(2) accurate editable `content_revision`/`dirty_from_line` semantics so syntax
caches only invalidate on actual text-content changes, not cursor movement/
scroll/focus/tab/pane/save/echo. Wire into existing windowed check as stage 37
extended (lead may bump stage text later).

## File ownership

Edit only `logic-go/**` (Go service/core/views/PROTOCOL.md,
`windowed-view-check.mjs`, `test.sh` only if needed but keep stage count/name
intact) and append Evidence to this card. M7-T13 owns host-wayland files;
M7-T22 waits for M7-T13 and will consume `view-point`; do NOT edit
host-wayland/bin/m5/root docs/LEDGER/STATUS. Never push.

## Requirements

- Add `view-point` read-only service op (allowed for read-only+ roles; include
  in `serviceCapabilities`/PROTOCOL op table; keep existing ops/order and
  legacy hello shape byte-compatible apart from additive capability string).
  Target resolution mirrors `view-range` (`view`/`session`/`path`/`dir`, else
  focused/current). Params: `line` (0-based global line, required/non-negative
  int; clamp past EOF deterministically like offset_for_text),
  `col` (0-based display cell, non-negative int, default 0). Editable views
  only: return `{ok, view_id, line, col, offset, line_start, line_end,
  line_count, content_revision}` where offset is exact byte offset in full
  buffer text using expand_line semantics (tab advances to next multiple of 8;
  control bytes/C0 replace 1 cell; UTF-8 rune/lead byte advances 1 cell; click
  in middle of tab advances to tab boundary only if col reaches end, matching
  host `offset_for_text`). Use `Buffer.ensureLineStarts`/lineSlice O(log N +
  line bytes), no full text scan/copy; cap line/col ranges safely (reject
  absurd/overflowing ints with `invalid_request`). Non-editable target returns
  `read_only_view` with view metadata (no mutation) and does not bump seq;
  invalid target/params structured errors; no file/state/seq mutation.
- Keep host legacy click math compatible: add tests comparing service
  `view-point` offsets to the same algorithm/fixtures (ASCII, tabs at col 0/1/7/
  8/15, multi-byte UTF-8 incl CJK/emoji, invalid UTF-8 bytes, CRLF line endings,
  empty line, past end-of-line -> line_end, blank/trailing columns, last line,
  long line, line/col past EOF, out-of-range/overflow invalid). Works for
  legacy and windowed views; never leaks full text or token.
- Fix editable `content_revision` to advance only when the underlying buffer's
  text content actually changes (type/key edits that mutate, insert/delete/
  replace, undo/redo when text changes, query-replace edits, open switching to
  a buffer whose content changed/created, restore/load content change) and NOT
  on cursor movement (`key` arrows/home/end/search move), `set-point`, scroll,
  resize, focus/tab/pane/history/attention/dir/code ops, save (content
  unchanged), echo/mark only, or rejected/no-op events. External/listing views
  may keep conservative per-mutation revision behavior. Add a lightweight
  internal buffer text generation counter (bumped in `replaceTextRange`/
  `setText`/buffer creation as needed) or equivalent exact detection without
  full-text comparisons/scans on 10MiB files.
- Fix editable `dirty_from_line`: update only on actual text mutation (0-based
  line of the edit; document exact rule—current point line after edit or edit
  start line—and keep existing M7-T16 expectation at line 5000), clear on save
  and when buffer is no longer modified (undo back to unmodified), never
  update on cursor movement/scroll/focus/tab/pane. Keep `dirty_from_line`
  omitted when unmodified/unset and legacy v1 view bytes unchanged.
- Update `windowed-view-check.mjs`: extend existing checks (no new stage count)
  for `view-point` valid/error/read-only/token/seq-no-bump/1MiB performance;
  revision stays identical across set-point/scroll/focus/tab/pane/save/mark/
  rejected edit, advances exactly once per content edit/undo/redo/text-change;
  dirty_from_line stays stable across cursor movement after edit and clears on
  save/unmodified; verify legacy v1 canonical scenario transcripts unchanged
  (existing checks). Keep `windowed-view-check.mjs --stress` PASS.
- Update `logic-go/PROTOCOL.md` M7-T16 section + op table with `view-point`
  response/params/display-cell rules, revision/dirty exact semantics, and
  capability note. Keep canonical v0 `.state/.frame/.trace`/oracle fixtures
  byte-identical.

## Acceptance

Run `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`,
`node logic-go/windowed-view-check.mjs logic-go/.build/trich-service`
and `--stress` PASS, full `make -C logic-go test` PASS,
`node m4/check.mjs --with-real` PASS. Report branch+commit hash,
commands/results, API/offset/dirty semantics evidence, 1MiB timings, files
changed, limitations.

## Evidence

- Branch `agent/trich-m7t23`; implementation commit
  `ed44a620693ee13f5c3ec968ca408cb89fa77759` (this Evidence card append follows
  it). Changed files: `logic-go/{core.go,service.go,views.go,
  view_ops.go,restore.go,PROTOCOL.md,windowed-view-check.mjs}` and this card
  only. No edits to host-wayland/bin/m5/root docs/LEDGER/STATUS/PROTOCOL,
  Electron `js/`/`ext/`/`test/`, or `native/`; stage count/name in `test.sh`
  unchanged (37 stages, stage 37 `windowed-view-check.mjs`); never pushed.
- API/capabilities: additive `view-point` in `serviceCapabilities` (after
  `view-range`; legacy hello shape otherwise unchanged), allowed for
  `read-only`+ in `opAllowsRole`, dispatched through the existing v1 op
  switch. Target resolution shares view-range semantics (`view`/`session`/
  `path`/`dir`, else focused/current). Params: required 0-based non-negative
  int `line`; optional 0-based display-cell `col` default 0; missing/negative/
  non-int/overflow/absurd (`>1073741824`) returns `invalid_request` with no seq
  change. Non-editable targets return `read_only_view` with view metadata
  (`view_id`/`kind`/`op`/`editable:false`) and no mutation. Response:
  `{ok,view_id,line,col,offset,line_start,line_end,line_count,
  content_revision}`; resolved `line` clamps to last line past EOF, `col`
  clamps to line display width (requested cell when inside a tab). Never
  bumps `seq`, mutates state/files, or publishes subscriber events; no token
  is echoed (verified over token-authenticated socket as read-only and edit).
- Offset semantics: uses per-buffer `lineStarts`/`lineSlice` O(log N + line
  bytes), no full text copy/scan. Mirrors host `offset_for_text`/`expand_line`
  cell rules with `TAB_WIDTH=8`: tab stops every 8 columns; click inside a tab
  stays before the tab unless `col` reaches the tab end; control/C0 and each
  `utf8CpNext` rune/lead step (including invalid bytes) = 1 cell; past EOL
  clamps to `line_end`; past EOF clamps to `len(text)` matching
  `offset_for_text` and reports the last line/width (`noeol.txt` `abc\ndef`
  line 99 col 0 -> line 1, col 3, offset 7, line_start 4, line_end 7,
  line_count 2). Checked against a JS reference across ASCII, tabs at cols
  0/1/7/8/15, CJK/emoji, invalid UTF-8 (`0xff`, standalone `0x80`), CRLF,
  empty line, long 20k-byte line, last line, trailing empty line, and past
  EOL/EOF; also works on legacy v1 entries (a.txt line 1 col 1 -> offset 7)
  without adding v2 metadata fields to legacy entries.
- Revision semantics: added per-buffer `textGen` (starts at 1 on buffer
  creation; bumped only on actual content change in `replaceTextRange` using
  O(edit-size) slice comparison and in `setText` when text differs, no new
  full-buffer comparisons/scans). `serviceViewRec.contentGen` tracks the last
  observed buffer generation; `syncContentRevisions` advances editable
  `content_revision` once per accepted event/snapshot whose buffer text
  genuinely changed (type/key inserts/deletes, undo/redo when text changes,
  query-replace, newly created/opened/restored content first observed) and not
  on cursor movement, set-point, scroll, resize, focus/tab/pane/history/
  attention/dir/code ops, save with unchanged content, mark/echo, no-op empty
  type, or rejected/conflict events. Non-editable external/listing entries
  keep conservative per-mutation advancement. `view`/`view-range`/`view-point`
  sync revisions before reporting; legacy v1 view bytes omit these fields.
- Dirty semantics: exact documented rule is `dirty_from_line` = 0-based line
  of the mutation start offset for an existing buffer (insert point line,
  delete start line, query-replace match start line; whole-buffer
  undo/redo/`setText` uses the line of the first changed byte; multi-line
  insert reports the edit start line, not the post-edit point line). Existing
  M7-T16 single-char edit at line 5000 still reports `5000`. Updated only when
  an existing buffer's `textGen` changes in `applyMutation`; cleared on save
  and whenever the buffer is unmodified (undo back to original), omitted when
  unmodified/unset including fresh open and restore until first edit; never
  touched by cursor/scroll/focus/tab/pane/mark/echo/no-op/rejected ops.
- Verification commands in the worktree:
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> PASS.
  - `node logic-go/windowed-view-check.mjs
    logic-go/.build/trich-service` -> PASS all checks including new
    `view-point offsets/targets/errors/read-only/seq-no-publish` and
    `revision/dirty semantics` cases, legacy negotiation/parity, 1MiB windows,
    long-line safety, canonical parity, semantic ops, socket roles/token/slow
    subscriber.
  - `node logic-go/windowed-view-check.mjs
    logic-go/.build/trich-service --stress` -> PASS including
    10MiB/200k stress (`open_bytes=9473 open_ms=18 view_ms=1 scroll_ms=0
    rss=29.36MiB`).
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 37 stages (stage 37 `windowed-view-check.mjs`), canonical v0
    `.state/.frame/.trace` and oracle fixtures byte-identical (C baseline
    parity stages all PASS).
  - `node m4/check.mjs --with-real` -> PASS all combined headless
    Weston phases, mock HTTP/SSE adapter, and real local opencode server
    smoke.
- 1MiB/20k-line timings: `view-point` 48 calls across lines
  0/2500/5000/10000/15000/19999 and cols 0/10/56/70 in 12–22 ms total
  (~0.25–0.46 ms avg/call over nine runs), max response 192 B; 1MiB v2
  open 9,661 B / 3–5 ms, view 9,661 B / 0–1 ms, edit 9,976 B / 0–1 ms, RSS
  ~14.9–15.2 MiB. Legacy unchanged: open 3,507,982 B / ~80–140 ms.
- Limitations: `view-point` cell rules match host `offset_for_text` (one
  `utf8CpNext` step = one cell, so a standalone continuation byte consumes a
  cell whereas `expand_line` renders it as zero-looking continuation bytes;
  valid UTF-8 and common invalid lead bytes agree); past-EOF `col` reports the
  last line's display width rather than the requested column while `offset`
  matches `offset_for_text` EOF clamp; line/col counters are capped at
  `1073741824` inclusive; host renderer consumption of `view-point` is the
  queued M7-T22 task, and syntax-cache consumption of accurate
  `content_revision`/`dirty_from_line` remains future work.
