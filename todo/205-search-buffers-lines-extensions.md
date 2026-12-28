# 205 — Bred search-buffers / search-lines extensions + search-files gaps

Status: implemented 2026-12-28 on branch `agent/trich-search-exts`
Priority: p1
Area: native search extensions / workspace-search scope / host search UI
Verified against: main `579049b` (2026-12-28)
Touches: `logic-go/{workspace_search.go,buffer_search.go,buffer_search_test.go,service.go,PROTOCOL.md}`; `host-wayland/{service-client.c,service-client.h,host_internal.h,host_special_views.c,host_prompts.c,host_commands.c,host_input.c,host_render.c,wayland-host.c,README.md,TEST-COVERAGE.md,tests/087-workspace-search.sh,tests/222-search-buffers-lines.sh}`.

## Goal

Owner: implement the other two Bred `search-*` extensions (`search-buffers`,
`search-lines`) and close the gaps in the landed `search-files` equivalent.

## Change

- `workspace-search` gains additive `scope` (`files`/`buffers`/`lines`) and
  `recurse` (default true), buffering live open-buffer/line searches with
  case-insensitive default and per-match `name`/`buffer_id`/`view_id`/`row`/
  `offset` metadata; files scope honors `recurse:false` (`-maxdepth 1`
  parity).
- New `search-open` op focuses/splits to the source view and sets point/row
  at the match offset/line; files keep `open-file` exact line/col.
- Host: commands `search lines`, `match lines`, `search buffers`,
  `match buffers`; unified kind-aware search prompt/results overlay
  (`Search Lines:` / `Search Buffers:` headers, gutter-like row prefixes),
  bounded `search files` and shared `search lines` prompt histories
  (`A-p`/`A-n`/Up/Down recall; `C-p`/`C-n` point motion), case-insensitive
  lines/buffers, Enter jump, `g` rerun, `o` next-pane/split, Escape/C-g.
- Search-files gaps: `core.search.files.recurse` host option (default false,
  Options overlay + profile bridge), `C-u` universal-argument inversion,
  recursive commands force recurse, `g` rerun and `o` other-pane in file
  results.
- Tests: Go `TestBufferSearchLinesBuffersAndSearchOpen`; host test 222;
  updated 087 command-list/overlay expectations.

## Verification

- `go test -run TestBufferSearchLinesBuffersAndSearchOpen` PASS
- `host-wayland/tests/222-search-buffers-lines.sh` PASS
- `host-wayland/tests/087-workspace-search.sh` PASS
- `host-wayland` host unit tests PASS (3917 checks)
