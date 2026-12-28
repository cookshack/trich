# 206 — Buffer UI ownership: Switch-to-Buffer input in pane + search results as a builtin buffer

Status: implemented 2026-12-28 on branch `agent/trich-buffers-search-bufs`
Priority: p1
Area: host Buffers/Switch-to-Buffer prompt rendering + host search results surface / service builtin `search`
Verified against: main `e1fd7af` (2026-12-28)
Touches: `logic-go/{views.go,view_ops.go,PROTOCOL.md,README.md}`;
`host-wayland/{host_internal.h,host_special_views.c,host_render.c,host_input.c,README.md,TEST-COVERAGE.md,tests/087-workspace-search.sh,tests/115-overlay-clicks.sh,tests/226-buffers-search-as-buffers.sh}`.

## Goal

Owner feedback:
- "switch to buffer is using the current pane for the list but the text input is
  in the echo area / it should all be in the current buf"
- "search buffers is using an overlay / everything must be a buf!"

Make the Switch-to-Buffer prompt input part of the current pane's Buffers
buffer, and make async search results a real pane-local builtin buffer rather
than a full-window overlay.

## Change

- Switch-to-Buffer / Buffers filter prompt row: when `HostBuffers.filter_edit`
  is active (`C-x b`, `buffers prompt`, or Buffers `f`/`/` filter) the host draws
  the prompt label + live filter + cursor as the first content row inside the
  Buffers pane, shrinks the list body by one row, skips that row in pointer hit
  testing/scrollbar geometry, labels the focused modeline `Switch to Buffer` in
  prompt mode, and keeps the visible top/status bar clear. Log-safe status
  telemetry remains redacted (`Switch to Buffer: <redacted>`); plain text,
  Backspace, C-u, selection, Enter, Escape, split/bury, and script hooks are
  unchanged.
- Search results as a buffer: new persistent service builtin surface `search`
  (title `Search`, restore policy `cleared`, no query/result content stored).
  `host_search_start` opens/focuses it in the active pane via the normal
  `builtin` lifecycle (`search_view` log); `HostSearch` draws the header/state
  and match rows inside the pane content (`Search`/`Search Buffers`/`Search
  Lines` modeline, shared scrollbar, pointer select/open, cursor, wheel/page
  scrolling), and the Search buffer appears in the shared ring and Buffers list
  as a truthful `kind=builtin mode=Search` row (focus/switch/activate/close
  normal). Removed the window-level `draw_search_overlay` and `search-results`
  prompt state; Enter opens the selected source match and leaves the Search
  buffer in the ring, `g` reruns in place, `o` opens other pane, Escape/C-g
  closes/cancels (including in-flight cancel). Query/result text stays
  host-only and redacted from logs/restore.
- Tests/docs: new `tests/226-buffers-search-as-buffers.sh` (prompt-in-pane row
  render/typing/Backspace/escape, Search builtin open/ring/Buffers row/focus/
  Enter open/buried listing, PPM changes, query/token non-leak); updated
  087/115 expectations for Search builtin seq/open/pointer geometry; README,
  TEST-COVERAGE, PROTOCOL, logic-go README.

## Verification

- `make -C host-wayland -j2` PASS
- `make -C logic-go build` PASS
- `go test ./...` in `logic-go` PASS for module packages (pre-existing
  `fixtures/symbols/gvmd-gvm-libs/gvmd/src` C-files fixture package setup
  failure remains unrelated)
- `build/host-unit-tests` PASS (3917 checks, 0 failures)
- Focused host tests PASS: `095-buffers-modehelp.sh`,
  `087-workspace-search.sh`, `115-overlay-clicks.sh`,
  `222-search-buffers-lines.sh`, `148-host-persistent-buffers.sh`,
  `160-display-buffer-keys.sh`, `194-global-keys-everywhere.sh`,
  `202-test-buf.sh`, `102-clean-ui.sh`,
  `226-buffers-search-as-buffers.sh`
