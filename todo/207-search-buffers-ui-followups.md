# 207 — Search/buffers UI follow-ups: hidden special modelines, Bred search titles, header path links, attention icon

Status: implemented 2026-12-28 on branch `agent/trich-ui-followups`
Priority: p1
Area: host Buffers/Search pane presentation, search header/path links, attention status/icon
Verified against: main `70d4f03` (2026-12-28)
Touches: `host-wayland/{host_internal.h,host_commands.c,host_render.c,host_special_views.c,host_input.c,host_platform.c,wayland-host.c,README.md,TEST-COVERAGE.md,tests/062-m6-session-attention.sh,tests/115-overlay-clicks.sh,tests/226-buffers-search-as-buffers.sh,tests/227-search-followups.sh,tests/host_unit_tests.c}`.

## Goal

Owner follow-up feedback:
- remove duplicated Switch-to-Buffer and Search modeline rows;
- remove echo-area `[attention]` marker and use a top-right attention icon next to Calendar;
- Bred search prompt titles (`Search Buffers`, `Search lines`, `Search files [recursively]`);
- highlight the live search query in the result header first line;
- keep Bred-style source names in Search Buffers (Bred gutter shows buffer name + line);
- fix editable modelines stuck on Search Buffers after opening a search result;
- home-shorten filenames (`/home/matt/...` -> `~/...`) in Search Files/buffer rows;
- show the actual search directory (not `.`) in the first line with clickable path-element links.

## Change

- Modelines: `host_pane_modeline_hidden` skips the per-pane modeline row for
  Search builtin panes and prompt-mode Buffers; geometry/input/scrollbar paths
  use `host_pane_modeline_rows` accordingly. Removed the Switch/Search modeline
  label overrides so editable panes restore their normal filename modeline.
- Attention: removed `[attention]` status append. Added top-right attention
  control immediately left of Calendar, visible only while `v->n_attention > 0`
  with an attention icon (`SYN_ERROR` accent, hover background), pointer/cursor
  hit handling and click opening `attention show` (`attention_control` log);
  added script `click-control attention`.
- Search prompts/header: Bred prompt titles via `host_search_title_text`
  (`Search Buffers`, `Search lines`, `Search files`, `Search files recursively`;
  path prompt `Search files in`); header first line highlights the query with
  `selection_bg`; Search Files header resolves `h->search.path` against the
  work root to the actual absolute dir, home-shortens it, and draws each
  non-home path element as a clickable `open-dir` link (`search_path_click`),
  with pointer cursors/hover. Result display paths (`Search Files` and
  home-prefixed `Search Buffers` names) use `host_path_short_home`.
- Tests/docs: updated 062 attention icon/no-marker, 115 search header geometry
  (modeline hidden), added focused 227 for prompt titles/modeline suppression/
  header path links, host unit `host_path_short_home`, README/TEST-COVERAGE.

## Verification

- `make -C host-wayland -j2` PASS
- `build/host-unit-tests` PASS (3915 checks, 0 failures)
- Focused host tests PASS: 062, 087, 095, 102, 115, 223, 226, 227
