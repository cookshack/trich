# 116 — Dir: remove `../` parent row and add Trich-style clickable path header

Status: queued: ready — owner feedback 2026-12-24: "remove ../ from Dir lists.
Have a path link at the top of Dir bufs like trich does".
Priority: p1
Area: Dir service listing rows / host Dir header path links / pointer targeting
Verified against: main `0633e2dc4` (2026-12-24; `logic-go/dir.go` synthesizes a
`..  parent` row at index 0 via `dirParentRow`/`dirParentOffset`; host
`host_draw_dir_row` draws `../` for `kind == "parent"`; `host_dir_click_target`
handles `HOST_DIR_CLICK_UP`; Electron `js/dir.mjs` `divW`/`nav(path)` renders
a header with the Dir icon and clickable path segments `/`, `dir-h-dir` with
`data-path`, separated by `/`, in link color, plus a clear-marks button)
Touches: `logic-go/{dir.go,dir_*_test.go,listing.go if needed,
PROTOCOL.md if listing metadata changes,test.sh,*check.mjs}`;
`host-wayland/{host_render.c,host_commands.c,host_input.c,
host_internal.h,service-client.h if header/hit metadata is additive,
host_service?.c only if required,README.md,tests/133-dir-root.sh,
tests/096-samples-list-nav.sh,tests/072-m7-dir-keys.sh,
tests/080-m8-feedback-close.sh,tests/142-markdown-viewer.sh,new focused
test}`. No launcher/bench/Electron changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none with active **111**
(logic-go restore/service/socket/PROTOCOL/test.sh vs 116 dir.go/listing row
model; service.go additive listing fields split named handlers if needed; docs/
test.sh/test numbering doc-only) or active **099/101** production where named
splits are assigned: **099** owns top sort key/pending handling in
`host_commands.c`/`host_input.c`/tests131-132; 116 owns Dir header click
targets/parent-key behavior in `host_commands.c`/`host_input.c`/tests133/096/
072/080/142 — split named sections (099 top keys; 116 Dir click/row/header) or
serialize; **101** owns Man heading draw/palette in `host_render.c`/
`host_internal.h`; 116 owns Dir row/header rendering in `host_render.c`/
`host_internal.h` — named split or serialize. Queued **117** owns pane top-bar
chrome in host_render/internal; split named host_render/internal hunks or
serialize. Queued **118** host persistent built-ins touches host_render/
commands/input; split if overlapping Dir/special routing; **114** shares
`tests/096-samples-list-nav.sh` sample filename assertions vs 116 Dir parent/
header assertions — split test096 hunks/coordinate or serialize. Queued
**098/103/104/105/106/107/108/109/110/115/118/119** touch shared logic/host
large files in different functions/sections; assign named splits or serialize
(106 owns cwd/path resolution vs 116 Dir listing rows/header links; 098 owns
persistent view/ring model vs 116 Dir row/header model; 119 owns touchpad
scroll host_input/trich-host vs 116 Dir click host_input — split). **Doc-only
coordination:** host/logic README, PROTOCOL/listing docs, test.sh/test
numbering and shared test096/142 hunks; lead integrates docs. **Parallel-safe
with:** active **111** (logic dir.go vs restore/service/socket; docs/test.sh
only), queued **114** (samples content/tests142 disjoint production; tests096
split/merge coordination only), and other cards whose host/logic production
files avoid Dir listing/header/click sections after named splits. Preserve
`@samples` alias read-only/security, HOME/workspace confinement, root `/`,
profile roots, windowed Dir rows, marks/selection, sort/filter, and
`C-x C-j`/`^`/`dir up` parent navigation. Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`.

## Goal

Remove the synthetic `../` parent row from every Dir listing and instead put a
Trich-style clickable path header at the top of each Dir buffer so the user can
see where they are and click any path segment (including `/` and parent
segments) to navigate directly.

## Current state (verified on main `0633e2dc4`)

- `logic-go/dir.go`: `dirParentRow` synthesizes a row with
  `Kind: "parent"`, ID `dir:..`, cells `..`/`parent`, text `..  parent`,
  action `{op:"dir", action:"up"}`. Listings with a parent use
  `dirParentOffset(d)` (1) to shift all entry rows, and `dirRowCount` includes
  it; selection/cursor/windowed rows/`dirBuildRowAt`/`dirDisplayRows`/open-up
  all special-case `kind == "parent"`/`row[0]`. Root `/` has no parent row.
  This is why every Dir list shows a `../` row at the top.
- `host-wayland/host_render.c` `host_draw_dir_row` draws `../` in
  `HOST_DIR_NAME_COL` for parent rows; `host_commands.c`
  `host_dir_click_target`/`host_dir_click_request` map clicks on parent rows
  to `HOST_DIR_CLICK_UP` and send a window `dir` request with `action:"up"`
  (`info dir_click action=up ...`). `host_input.c` also checks
  `HOST_DIR_CLICK_UP`.
- `logic-go/dir_cache_test.go`, `dir_initial_selection_test.go`,
  `dir_root_test.go`, `dir_visibility_test.go`, `dir_file_ops_test.go`,
  `parent_reveal_test.go`, `profile_config_test.go`, `restore_test.go` and host
  tests `tests/133-dir-root.sh`, `tests/096-samples-list-nav.sh`,
  `tests/072-m7-dir-keys.sh`, `tests/080-m8-feedback-close.sh`,
  `tests/142-markdown-viewer.sh` contain parent-row expectations (cursor
  offsets, `..` selection, click `action=up` at col 55, etc.) that will need
  intentional updates.
- Electron Bred `js/dir.mjs`: `divW(path)` renders `edMl-type` with the Dir
  mode icon + `nav(path)` (`dir-h` with `dir-h-dir` links for `/` and each
  segment carrying `data-path`/`data-run`, separated by `dir-h-sep` `/`) in
  link-blue styling, plus a `dir-h-clear` clear-marks button. There is no
  `../` row in Trich's Dir listing.

## Requirements

- Stop synthesizing/displaying the `../` parent row in Dir listings in the
  service and host: remove the `parent` row from `dirDisplayRows`/row count/
  row mapping and remove the parent-row draw/click paths from host rendering
  and targeting. Listings should contain only actual entries (plus the
  existing "Empty directory" rendering when empty); cursor/selection, marks,
  windowed row ranges, refresh/reveal selection, restore indexes, and
  filter/sort behavior must be entry-only with no off-by-one parent offset.
  Parent navigation via `^`, `dir up`, `C-x C-j` (and existing actions that
  target the parent directory) must still work for workspace/subdirs/profile
  roots/root `/` safe no-op; sample alias behavior stays read-only/confined
  (parent of `@samples` must not escape or become writable).
- Add a Trich-style clickable path header at the top of every Dir buffer:
  render the Dir mode icon/badge and a breadcrumb-style path made of `/` and
  each path segment (e.g. `/`, `workspace`, `sub`; workspace-relative and
  absolute/root paths, `@samples`/HOME aliases as appropriate), with segments
  in link color (`pal->dir_link`/Trich `--clr-nb0` link styling) and separators/
  states visible in dark and light themes. The header is chrome, not a
  listing row: it must not be selectable/markable/windowed as an entry, and
  the listing must still start at the first real entry below it. Keep it
  visible at the top of Dir buffers (pinned above scrolling rows if feasible,
  matching Trich's fixed header), handle narrow panes/truncation/scroll
  without corrupting row rendering, and keep existing tab/status/focus chrome.
- Clicking a path segment navigates that Dir buffer to exactly that bounded
  path (sending the canonical Dir request minus `replace` or equivalent,
  updating title/listing/cursor/history as normal Dir navigation), with
  segment hit regions/logs that identify the target path and do not leak
  sensitive paths beyond existing redaction rules. The root `/` segment and a
  first workspace segment must work, `@samples`/HOME alias paths must remain
  confined/read-only, invalid/out-of-bounds segments are rejected/safe no-op,
  and clicking a segment must not trigger row mark/chmod/open behavior.
  Pointer click handling must account for the header row above listing rows
  (and preserve `dir_click` mapping for actual entry rows).
- Update host/logic docs (`host-wayland/README.md`, `logic-go/PROTOCOL.md` if
  listing rows/hit metadata or header fields change, `logic-go/README.md` and
  sample/Dir docs as needed) to describe the header path links, removed
  parent row, and retained keyboard parent commands. Update affected tests to
  assert no `../` row anywhere and clickable header navigation works (root,
  subdir segment, root segment, `@samples`/alias, `C-x C-j`/`^` still work,
  windowed/marks/selection stay aligned, dark/light PPM header link color/
  header presence).

## Acceptance

- No Dir listing (workspace, subdir, profile root, outside-work/external,
  `@samples`, root `/`, empty listing) renders a `../`/`..  parent` row;
  `^`/`dir up`/`C-x C-j` still navigate parent and root stays a safe no-op;
  `@samples`/HOME/workspace confinement and read-only behavior are preserved.
- Every Dir buffer shows a Trich-style top path header with Dir icon and
  clickable link-colored path segments; pointer click on a segment navigates
  to that directory, updates title/listing/cursor, and logs/diagnoses the
  target; header is not a selectable listing row and row offsets/selection/
  marks/windowing remain correct.
- Affected logic-go Dir tests and focused host Dir/samples tests pass twice;
  full `make -C host-wayland check` and logic-go `test.sh` pass as
  appropriate. Report branch, commit, exact tests/log/PPM evidence, header
  layout/click behavior, and any residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-116"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-116-dir-path-header "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
