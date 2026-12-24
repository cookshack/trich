# 116 — Dir: remove `../` parent row and add Trich-style clickable path header

Status: queued: ready follow-up — main `4b0c00a` already contains old WIP 116 (`ac0b777`..`a704f57`) removing `../` and adding a clickable Dir header, but owner feedback 2026-12-24 requires the header to show the absolute path and, like Trich/Bred, each path element to be clickable and navigate to that directory; current `dirListingHeaderForPath` uses workspace-relative `rel`/root `.` and alias labels, so follow-up fixes absolute display + per-prefix click targets. No active workers.
Priority: p1
Area: Dir service listing rows / host Dir header path links / pointer targeting
Verified against: main `4b0c00a` (2026-12-24; old WIP 116 merged: `logic-go/dir.go` `dirListingHeaderForPath(rel)` builds workspace-relative segments with `/` target `.` for workspace paths and alias labels; host `host_draw_dir_header`/`host_dir_header_click_request` render/click these metadata segments; main also has 106 cwd baseline)
Touches: `logic-go/{dir.go,dir_*_test.go,listing.go if needed,
PROTOCOL.md if listing metadata changes,test.sh,*check.mjs}`;
`host-wayland/{host_render.c,host_commands.c,host_input.c,
host_internal.h,service-client.h if header/hit metadata is additive,
host_service?.c only if required,README.md,tests/133-dir-root.sh,
tests/096-samples-list-nav.sh,tests/072-m7-dir-keys.sh,
tests/080-m8-feedback-close.sh,tests/142-markdown-viewer.sh,new focused
test}`. No launcher/bench/Electron changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none isolated; **split required** named sections with live cards: **098** persistent view/ring model vs 116 Dir header metadata/row model (mostly production disjoint; PROTOCOL/test docs only); **106** cwd/path resolution in `dir.go` vs 116 Dir header absolute-path metadata; **121** last-tab/hidden-bar state vs 116 header render geometry only if host_render hunks overlap; **103/105** VC host commands/input; **104/107/108/109/110/117/118/119/120/122/124** shared host_render/commands/input/internal/service-client/README/tests sections; **125** display-buffer q/Space/Backspace standard — named function/hunk ownership or serialize. **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/tests096/142/150 hunks; lead integrates docs. **Parallel-safe with:** **098** (logic-only service production files; PROTOCOL/test docs only), **113** (runner files disjoint; 112 capture quiet/serialize). Preserve 075 path-attempt policy, canonical root/absolute Dir paths, bounded listing/window semantics, redaction, alias confinement, and existing marks/bulk/open behavior. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
## Goal

Remove the synthetic `../` parent row from every Dir listing and instead put a
Trich-style clickable path header at the top of each Dir buffer so the user can
see where they are and click any path segment (including `/` and parent
segments) to navigate directly. Owner follow-ups 2026-12-24: "the header in Dir
bufs must show the absolute path" and "the header in Dir must be like bred,
where each path element is clickable and goes to that dir" — show the canonical
absolute filesystem path and make every path element (root `/` and each prefix)
navigate to its absolute directory.

## Current state (verified on main `4b0c00a`)

- Main `4b0c00a` already includes old WIP 116 (`ac0b777`..`a704f57`):
  parent rows are removed and `logic-go/dir.go` `dirListingHeaderForPath(rel)`
  builds clickable header metadata, but it emits workspace-relative `Path: rel`
  segments (root `/` targets `"."` for workspace paths) and `@samples`/`@home`
  alias labels instead of canonical absolute paths; owner follow-up requires
  absolute path display and every path element clickable to its absolute target.
- Historical pre-116 evidence (before old WIP landed): `logic-go/dir.go`:
  `dirParentRow` synthesizes a row with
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
- Add a Trich-style clickable path header at the top of every Dir buffer
  (follow-up to old WIP 116): show the **canonical absolute filesystem path**
  (owner: "the header in Dir bufs must show the absolute path"; e.g.
  `/home/matt/src/trich/...` for workspace/subdir, canonical absolute path for
  profile/outside-work/external/root `/`, resolve `@samples`/HOME aliases to
  their canonical absolute target when exposed by the service, otherwise
  document a virtual-path exception with lead). Render the Dir mode icon/badge
  and a Bred-style breadcrumb made of `/` and every absolute path element;
  **every element is clickable and navigates to that exact absolute prefix
  directory** like `js/dir.mjs` `divW`/`nav` (`/`, `/home`, `/home/matt`, ...,
  full current path), not only root/workspace segments. Target paths must stay
  bounded/safe through normal Dir navigation (075 path attempts; alias
  read-only/confined; clock/click logs redacted/bounded; long absolute paths
  truncate/scroll with hit-testing still mapped to correct segments). Segment
  styling uses `pal->dir_link`/Trich `--clr-nb0` link styling with separators/
  states visible dark+light; header is chrome, not a listing row/selectable/
  markable/windowed; listing starts at first real entry; keep header pinned/
  visible above scrolling rows, narrow-pane safe, and preserve tab/status/focus.
- Clicking any path element (including `/` and every absolute prefix, not
  just workspace-relative segments) navigates that Dir buffer to exactly that
  bounded absolute path (sending the canonical Dir request minus `replace` or
  equivalent,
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
  clickable link-colored path segments **showing the canonical absolute
  filesystem path** (workspace root/subdirs, profile/outside-work/external,
  root `/`; alias handling documented); **every path element** (root `/` and
  each absolute prefix segment) navigates to that exact absolute directory,
  updates title/listing/cursor, logs/diagnoses bounded target, and hit-tests
  correctly under truncation/scroll; header is not a selectable listing row
  and row offsets/selection/marks/windowing remain correct.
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
