# 185 — Editable output buffer end-line reveal/clamp parity

Status: implemented 2026-12-27 on branch `agent/trich-ed-end-reveal`: service `paneTableRowsFor` now subtracts the pinned host shell/compile output footer row (when at least two body rows remain) so `view-scroll`/reveal clamp matches the host's shortened editable output body; going to buffer end on long output buffers keeps the final line/point visible instead of one row off-view. Added `tests/211-output-end-reveal.sh`, docs, and updated PROTOCOL clamp text.
Priority: p1
Area: Go output pane scroll/reveal geometry / editable output end line / tests+docs
Verified against: main `755182a` (2026-12-27)
Touches: `logic-go/{views.go,PROTOCOL.md}`; `host-wayland/{README.md,tests/211-output-end-reveal.sh}`.

## Goal

Owner feedback: end-line handling for editable buffers should match Bred; the point was getting hidden when going to buffer end (e.g. long compile output editable buffer: host body 27 rows with footer, service clamped at 28 rows so final line was below the host viewport).

## Change

- `views.go` `paneTableRowsFor`: for `viewKindOutput` reserve the one-row pinned output footer when `tableRows >= 2`, matching host `host_output_footer_rows`; all view-scroll/reveal/window clamp paths now agree with host body rows.
- `tests/211-output-end-reveal.sh`: windowed long shell output buffer, `command run buffer end`; asserts reveal `y` equals service `first_line`, target point inside `[first_line, first_line+rows)`, active output line matches target, footer visible, PPM ink.

## Verification

- `make -C logic-go build` PASS
- `tests/211-output-end-reveal.sh` PASS
- focused regressions `tests/187-output-footer-modeline.sh`, `tests/192-output-editable.sh`, `logic-go/shell-check.mjs`, `go test .`, `per-buffer-container-check.mjs`
