# M1-T2/M1-T5/M3-T3/M3-T5/M3-T6/M5-T3/M7-T12/M7-T13 — Direct Wayland host + native slice core / service client

Minimal C host backend in `host-wayland/` (D13): direct Wayland
(`wayland-client` + generated `xdg-shell`), `wl_shm` software surface, frameless
`xdg_toplevel` with custom top-bar controls, `xkbcommon` keyboard,
pointer/wheel/touch events, `wayland-cursor` pointer cursor theme,
`wl_output` scale tracking, and shaped text via
system fontconfig + FreeType + HarfBuzz. M1-T5 links the headless slice core
(`../slice/trich_slice.c`, `sexpr.c`, `scenario.c`) into the host so the window
renders and edits the active core buffer instead of only a demo text line. M3-T3
adds the context-service client mode; M3-T6 renders the unified layout/surface
model (editable documents, external-stream Code/subagent views, Dir listings)
from that service as a pure client and routes focus/tab/pane/scroll/Dir/Code
semantic ops with `source:"window"`/`actor:"window"`/`base_seq`. M3-T5 restore
is service-side: the host renders the restored first frame (editable buffers/
split layout/focus/history plus pending Code views) and live reattach updates
without owning restore state. M5-T3 adds the interactive native cockpit:
additive M5 view/domain parsing/logs, attention/Dir status + selection highlight,
a window-only transient prompt, service-mode keymap/pointers, and M5 script
commands/headless acceptance. No SDL3, no GL/EGL, no vendored protocol code,
no new dependencies.

## Files

- `wayland-host.c` + `host_{platform,render,cache,input,prompts,special_views,commands,clipboard,assist,processes,vc,markdown,visual}.c`
  / `host_internal.h` + `host_processes.h` + `host_spell.c` / `host_spell.h` — host implementation split into cohesive modules:
  `wayland-host.c` keeps main/options/event loop/script wiring and service
  glue; `host_platform.c` owns Wayland/fonts/window/present, `host_render.c`
  drawing/scrollbars/syntax/modeline (plus dirty-row scene diffing/partial
  damage), `host_cache.c` owns bounded glyph/display/shaped-run caches and
  per-scanline ink accounting, `host_input.c` xkb/keys/pointer/touch/axis,
  `host_prompts.c` prompts/messages/overlays/completion, `host_special_views.c`
  Options/Messages/Buffers/Help/Man/Samples/search, `host_commands.c` command
  registry/actions/profile, `host_clipboard.c` clipboard/kill-ring,
  `host_assist.c` the Assist right-hand sidebar shell, cached contextual
  summary model, toggle/scroll hooks, safe log and window-state keys,
  `host_processes.c` the built-in top/processes surface renderer/clicks/actions
  (summary header, sortable windowed columns, cursor highlight, filter/refresh
  helpers); `host_vc.c` the todo 039 bounded read-only VC/Git viewer (diff/
  status/log/info special buffer, hunk navigation/open-source/scroll/click/
  pointer cursor/partial scene hashing); `host_visual.c` owns the universal
  non-editable/UI text selection layer (per-frame text-run/fill capture,
  virtual document, screen drag mapping, highlight/copy/PRIMARY);
  `host_spell.c`/`.h` own the todo 151
  offline spell dictionary loader, Bred word-at-point extraction, bounded
  Damerau-Levenshtein lookup and `OK`/`(OR  ...)`/`??` result formatting;
  shared types/constants/prototypes live once in `host_internal.h`. Covers
  window/input/fonts/rendering, slice core driver, deterministic scenario mode,
  and M3-T3/M3-T6 service-client mode (`--socket` renders structured
  `view`/layout/surfaces, sends semantic window events and M3-T6 semantic ops;
  pane/tab/pointer routing; client `--script`).
- `service-client.c` / `service-client.h` — narrow C client for the Go context
  service protocol v1 on a Unix socket: hello token auth/role, structured
  `view` JSON parsing including `layout` legacy area-tab compatibility fields/tree/panes/rects/scroll/viewport
  and `views` entries/external/listing metadata (including external
  `reattach`/`error` state, M5 listing revision/invalidation/selection/marks,
  pending question, `domain.attention`/`sessions`/`files` with additive
  `prompt_active` and `modified_on_disk`, `save-all` response metadata),
  request/event handling,
  subscribe/attach/detach, plus additive external/session `model`/`provider`/
  `variant` fields and bounded `ServiceCodeConfig` catalog/status/selection
  response parsing (`code-config`), plus todo 039 bounded `ServiceVcResult`
  async VC/Git read parsing (`vc`/`vc-cancel` request helper, request-id stale
  isolation, no path/line/branch logging). No buffer/context state is owned in
  the host client mode.
- `Makefile` — system `pkg-config` build (`wayland-client`, `wayland-cursor`,
  `xkbcommon`, `fontconfig`, `freetype2`, `harfbuzz`) + `wayland-scanner` generation of
  `build/xdg-shell-client-protocol.h`/`build/xdg-shell-protocol.c` from
  `/usr/share/wayland-protocols/stable/xdg-shell/xdg-shell.xml` and
  `build/viewporter-client-protocol.h`/`build/viewporter-protocol.c` from
  `/usr/share/wayland-protocols/stable/viewporter/viewporter.xml`. Compiles the
  slice core into `build/*.o` once (`-O1` default for the daily host/runtime
  build; override `CFLAGS` / `CORE_CFLAGS` for other builds). Split modules
  stay under the D12 changed-module incremental budget (`bench/build-loop.mjs`).
- `test-saveas.sh` — private headless Weston acceptance test (`make check` /
  `make check-saveas`): save-as prompt default/inline editing/cursor, new file,
  overwrite confirm/cancel, A-x save as/revert buffer commands, outside
  path attempts/OS errors/invalid syntax/binary/symlink safety, read-only/Code/Dir safety, dirty revert
  confirm/cancel, external disk reload/point/no-write, clean/missing errors,
  legacy/windowed views, PPM/logs and token non-leak.
- `tests/138-vc.sh` — todo 039/103 native VC/Git host coverage: `C-x v` prefix
  commands (`=`, `v`, `L`, `l`, `S`, `s`, `r`, `n`, `p`, `o`, `q`) + command
  registry/A-x/profile bindings/describe-key/script hooks, bounded async
  diff/status/log (full/one-line)/info viewer with branch/HEAD/remote-name summary, multi-file equal tree
  hunks/line navigation, source open via `open-file`, pointer hunk
  hit-testing/cursor, refresh/close/cancel, non-git error UX,
  timeout/cancel/stale isolation against a fake slow git, light/dark/scale +
  partial-vs-full redraw PPM parity, and safe logs (no raw diff content/remote
  URL/credential/capability token leak).
- `tests/146-vc-log.sh` — todo 105 VC log parity: `C-x v L` full `vc log`,
  `C-x v l` `vc log one-line`, `C-x v S`/`C-x v s` `vc log search` variants
  with prompt/history and redacted term, all 55 commits without an implicit 20
  cap plus explicit-limit truncation markers/footers, multiline body rows,
  highlighted full/one-line rows with clickable accented hashes and selection
  cursor, `n`/`p`/`Tab`/`C-Tab` commit navigation, `Enter`/`e`/`=`/click
  commit-patch open read-only, `<`/`>` log stepping, `L` full conversion,
  `g`/`l` refresh, PPM dark/light/scale + partial/full redraw parity, and
  no subject/body/search-term/remote/token leaks.
- `tests/144-vc-equal.sh` — todo 103/Bred parity `vc equal`: whole-tree working
  diff across unstaged/untracked/large/binary files, staged-only excluded,
  line cursor/goto-source mapping, non-wrapping hunk jumps, `o` split source,
  `g` worktree rerun, `a` apply hunk with reverse prompt, log `l` conversion (not only the open
  file), per-file hunk path open-source, `<`/`>` HEAD/log commit stepping with
  Start/End-of-log yells and working-tree return, `C-u C-x v =` / `vc equal
  branch` merge-base mode, single-file `vc diff` compatibility, PPM ink/diff
  evidence and safe-log/commit-subject/token non-leak.
- `tests/142-markdown-viewer.sh` — todo 076 native rendered Markdown viewer:
  samples Dir Enter renders read-only Rich view, `e` edits/saves source and
  `rich`/view command re-renders; Dir `e` opens source vs Enter renders;
  read-only typing/undo/save no-ops; link/anchor/external xdg-open argv safety,
  relative markdown/editable targets, escape/missing errors; command list/
  describe-key/profile binding (A-x `rich`/`view`, `markdown edit`/`reload`/
  link commands); pointer link hit-test/body noop/anchor jump; light/dark/
  scale=2 PPMs and partial redraw; split/tab/pane/close/multi-view; binary/
  oversized/unclosed-fence fallbacks; restore path-only file + updated-source
  re-render/missing fallback; samples alias/secret/token/absolute-path
  non-leak; rendered Markdown `modified_on_disk` popup show/Reload clear/no
  source write check (fake service additive 132 contract fixture).
- `tests/166-modified-on-disk-popup.sh` — todo 133 host-only modified-on-disk
  popup overlay: Bred-style `Buffer modified on disk` banner in flagged
  editable and rendered Markdown panes with warning marker, thick left accent,
  top border and palette fill text; geometry/visual-hash/partial-full redraw
  parity; split pane independence; pointer body consume/no underlying
  link/point leak, button pointer cursor, scale/narrow/tiny clipping; popup
  Revert/Overwrite with dirty confirm/save-overwrite prompt safety, clean
  direct revert, Markdown Revert/Reload (no write), denied/clean/from-buffer
  safety, dark/light/modern/scale2/windowed/hidden-tab PPMs and bounded safe
  `host_disk_popup` logs/token/content/path non-leak.
- `tests/148-host-persistent-buffers.sh` — todo 118 persistent built-in pane
  buffers: About/Options/Man/Buffers/Describe/Describe Cmd/Messages/VC as
  service `kind:"builtin"` records with canonical title/read-only/restore
  metadata in the shared ring and `C-x A-b` Buffers list; singleton reuse and
  scroll preservation, bury/reopen, split per-pane independent scroll, normal
  `close-buffer` fresh identity, About link->Dir->bury (extended in `104`),
  restored/focused host-rendered Samples record, `top` parity, clean quit
  guard with only a builtin focused, dark/light PPM and token/secret non-leak.
- `tests/139-prompt-editors.sh` — todo 087 real-editor prompts: shell/compile
  prompts (including `shell command in buffer`) with mark/region copy/cut/yank,
  kill-ring coalescing, yank-roll, undo/redo aliases, word deletion/motion,
  word case, word/char transpose, quoted insert, UTF-8 insert and submission;
  open-file/open-dir/save-as/dir-filter/goto-line/code-prompt/execute editor
  bindings + history/completion; pending C-x/C-c prefixes resolved inside
  prompts without profile/global/service leaks; clipboard normalization;
  active-mark C-g/Escape vs cancel; non-editable confirm/open-recent
  semantics; PPM diff and token/secret/window-state/workspace non-leak.
- `tests/140-assist-vc.sh` — todo 040/110 Assist sidebar VC/Git context and
  pinned bottom footer links: cached async 039 `vc info` snapshot keyed by
  focus/target directory (no host git or synchronous subprocess), branch/head/
  dirty/detached/unborn/non-git/not-loaded states, repo/focus switches in one
  service, explicit `assist refresh`/`assist vc-wait` plus save-induced dirt
  update, VC viewer info/status/log result mirroring, link-styled clickable
  branch-icon (`vc-branch` -> read-only `vc info`), branch-name (`vc-status` ->
  status viewer), head-hash (`vc-log` -> log viewer) and per-segment clickable
  `Dir:` path links opening directories via `open-dir`, pinned bottom footer
  across short/long content with content-only scrolling, tiny-window clamp,
  home `~` display + resolved target, blank/top-strip footer no-op and wheel-over-
  footer scroll separation, multi-segment Dir links, non-git fallback no-op,
  light/dark/scale PPM evidence, bounded safe footer/action logs and token/
  remote-URL/branch/path/buffer-content non-leak.
- `tests/154-buffer-cwd.sh` — todo 106 host per-buffer current-directory
  coverage: Dir buffer cwd follows the listed directory (`C-x C-f` prompt
  display/completion and relative open, open-dir relative resolution); editable
  file cwd is the parent (`C-x C-f`/save-as defaults and relative save-as
  target); split panes with different cwds resolve independently; switching or
  burying preserves each buffer's cwd; Dir buffers in two git repos target the
  active Dir repository for VC status/equal/log/info rather than startup
  `--work`; Assist Dir footer and additive `current_dir` logs/script hook agree;
  PPM evidence and token/path non-leak.
- `tests/161-per-pane-modelines.sh` — todo 127 per-pane modeline coverage:
  every pane in single/vertical/horizontal splits with distinct
  Dir/editable/Code/processes buffers renders its own top modeline row inside
  its pane rect with pane-local mode/save/modified/disk metadata; modeline
  pointer focus vs active no-op, modeline/content hit boundaries, pane-local
  scroll/damage, edit/undo/save and `[disk]` suffix only in the owning pane,
  editable left label basename-only with right dir link intact,
  dark/light/windowed/scale/tiny PPMs, hidden-tab-bar/blank startup geometry,
  partial/full redraw parity and token non-leak.
- `tests/191-modeline-basename.sh` — todo 161 focused editable modeline left
  label basename-only coverage: service relative/nested/absolute/HOME file
  buffers show basename only while the right home-shortened dir link stays
  unchanged (PPM label+dir pixels), modified/save/undo and `[disk]` suffix keep
  the basename, Dir/Markdown/About/output command labels stay unchanged, and
  core/no-service scratch/nested scenario/absolute file-arg modelines keep
  basename labels with right dir links and token/path non-leak.
- `tests/195-close-x-icon-match.sh` — todo 168/172/titlebar icon weight:
  per-pane modeline/Dir close `x` matches the window close control
  glyph/stroke/optical size (fractional font-zoom scale; ~14px span, 2px
  stroke at the 16px baseline, keeping the titlebar slot's proportional
  padding) and uses regular text/icon colours (window and unfocused
  modeline/Dir `text_primary`, focused `text_emph`), never red `SYN_ERROR`:
  PPM glyph mask/colour parity and red absence across dark/light/modern-dark/
  modern-light, focused/unfocused/hover visibility, split panes, scale=2,
  narrow hide, and close-buffer click actions.
- `tests/197-modeline-fill.sh` — todo 165 Bred-style modeline fill: PPM probes
  assert the modeline bottom row is uniform `status_bg` with no
  `status_border`/`pane_focus_border` strip across focused/unfocused/split,
  Dir headers, output busy/exit modelines, core/no-service, all four palettes
  and scale=2, while mode/save/close icons, labels, dir links and path text
  stay visible.
- `tests/198-column-indicator.sh` — todo 167/169 Bred-style column indicator
  overlay `C<col>`: focused editable pane top-right box geometry/colors/text
  across motions/edits/tab stops/wide chars/h-scroll, 0-based display column
  (flush-left `C0`, column 1 `C1`, column 10 `C10`),
  pointer click-through, prompt panel + context menu precedence, split focus
  swap and non-editable Dir hiding, all four palettes, scale=2, narrow/tiny
  hide, core/no-service fallback, partial/full redraw PPM byte parity,
  bounded content-free logs/hash and token/secret non-leak.
- `tests/199-modeline-dir-link.sh` — todo 170 editable/core modeline
- `tests/200-initial-window-presentation.sh` — todo 171 initial-window presentation/configure-ack/post-map first-expose redraw regression; real GNOME checklist and presentation contract are in `STARTUP-PRESENTATION.md`.
  right-dir per-segment links: home-shortened display preserved, each rendered
  component opens its absolute directory via existing `open-dir` request,
  separators/`~`/tail-fit ellipsis non-link, hover background highlight and
  hand cursor, tail truncation mapping, split focus, four palettes, scale=2,
  core/no-service no-op boundary, PPM/log/pointer evidence and token/home-path
  non-leak.
- `tests/262-code-modeline-dir.sh` — Code (and New Code) modeline directory
  labels share the clickable per-segment modeline dir links: each rendered
  path token opens its absolute directory through the existing `open-dir`
  request (switching the pane to Dir), path tokens carry hover highlight/hand
  cursor and the `open link` command overlay, non-token/separator areas stay
  non-link, and no focus-pane fallback/path or token leak occurs.
- `tests/162-profile-go-cwd.sh` — todo 106 profile `go`/place target
  resolution follows the active buffer current directory (not the host
  `--work` root): custom profile `go`/place commands (home `:tmp/` place vs
  root `/tmp/` absolute `resolved_path`; `A-g t`/`A-g T`-style bindings,
  `C-c t`/`C-c T` in the test) from a focused Dir outside `--work` send
  distinct correct active-relative `open-dir` paths (`tmp` vs
  `../../root/tmp`, `replace:true`), log
  `info host_profile_command ... target="..." ok=1`, and preserve
  absolute/alias fallback; `tests/085-profile-config.sh` carries the matching
  active-cwd profile config case.
- `tests/168-dir-profile-go.sh` — todo 140 profile `go tmp`/`A-g t` from
  every Dir buffer kind: editable baseline, workspace Dir, Dir subdir,
  outside-work Dir, HOME and samples Dir views (absolute fallback with no
  base requirement), split-pane Dir, open-file `go` target, explicit missing
  target `ok=0 reason=request_failed`, restored relative/absolute Dir and
  mismatched restored `focus` vs active pane; asserts resolved
  `open-dir`/`open-file replace:true` requests, Dir header/listing/current_dir
  target, split inactive pane preservation, PPM ink and token/secret log
  non-leak.
- `tests/172-goto-trich-cwd.sh` — todo 147 `A-g e`/`goto trich` under the 106
  per-buffer current-dir model: checkout-like fixture host binary (resolved
  from `/proc/self/exe`) with `--work` equal to the checkout root; asserts the
  absolute normalized `open-dir` request, `host_goto ... path=<checkout>
  ok=1 response_ok=1 result=ok` log, active `Dir <checkout>` title with
  checkout listing entries and non-tmp/sub active cwd from editable/Dir in a
  repo subdir, Dir and editable file in `~/tmp`, outside-workspace Dir,
  profile `A-g t` `go tmp` place (still lands tmp), HOME Dir, split
  panes, Markdown, shell output, Code, restored relative/absolute split Dir
  with mismatched focus, `command run open dir` (absolute workspace root),
  `command run goto trich` and A-x execute; PPM ink and token/secret non-leak.
- `tests/164-symbol-polish.sh` — todo 070 native host symbol overlay UX polish:
  UTF-8 rune-boundary truncation with ellipsis and geometry fit, pointer/keyboard
  click select/activate parity, in-flight activation `searching` and references
  timeout messages, light-theme/zoomed PPMs, clean headers and token/path
  non-leak.
- `test-headless.sh` + `tests/` — full headless Weston acceptance suite
  (`make check`): `test-headless.sh` is a thin deterministic aggregator over
  feature scripts `tests/NNN-*.sh` with shared setup/helpers in
  `tests/lib.sh` and the runner in `tests/run.sh`; covers legacy
  `--exit-after-ready --ppm` check, host+core `open-edit-save` and
  `search-forward` scenarios, M3-T3 host-client/context-socket integration
  (attach/render, live agent update, detach/reattach survival, window input
  events, token/role denial, conflict no-op, lifecycle quit), and M3-T6
  fixture Code+subagent -> file jump/edit/search/save/split/return plus Dir
  list/move/select/open/edit/refresh with per-step PPM evidence, and M3-T5
  restore/reattach: save a restore file, restart the context service with the
  restore file + surviving fixture (reattach delayed), attach a host
  immediately to render restored split layout/editable buffer with pending
  Code views, then reattach and steer/edit/search/save through a host script;
  plus native VC/Git read viewer coverage (todo 039; Go service diff/status/
  log/hunks/remote-name-without-URL, C-x v prefix commands/registry/A-x/
  describe-key/profile/script, source open, timeout/cancel/stale, pointer/
  scroll, light/dark/scale and partial/full PPM parity, no secret/token leak),
  plus native workspace-search and man-page viewer UI sections (async response
  isolation, overlay/prompt, navigation, link open, timeout/cancel/stale,
  PPM/ink and no-leak), a host Dir service operations section (hidden/
  backups, chmod prompt/prefill/validation/errors, link, touch selected/marked,
  create-file command, listings/status fields, PPM/token/mode redaction),
  modified-buffer indicator coverage (service edit/undo/save/save-as/revert
  area-tab save icon + plain status text with no top-bar save/mode icon or
  `[+]`, core clean/modified/undo PPM/log/token, Dir tab folder icon/label and
  icon-width pointer tab selection),
  root/absolute Dir navigation coverage (`tests/133-dir-root.sh`: `C-x d /`
  root Dir title/status/rows/PPM, pointer/key navigation and `/` ↔ child back
  history, visible structured OS errors, token non-leak),
  plus renderer hot-path coverage (`tests/113-render-hotpath.sh`: dirty-row
  partial redraw PPM/ink parity vs `--full-redraw` across typing/cursor/scroll/
  Dir/theme/zoom/prompt frames, `--quiet-log` PPM parity and log suppression),
  plus Assist sidebar coverage (`tests/116-assist-sidebar.sh`: command
  metadata/A-x/profile/script toggles, contextual summaries for editable/Dir/
  Code/output/Man, right-column layout/PPM main-width reservation and restore,
  narrow clamp/hide, sidebar scroll/click containment, clean topbar/echo/shrug/
  describe/click-to-execute preservation, light/dark/scale, partial/full
  redraw parity, window-state persistence/fallback, bounded safe logs and
  token/content non-leak), assist extras/clickable navigation coverage
  (`tests/120-assist-extras.sh`: Dir counts/filter/marks + Code Sessions
  switching/None, Code extras (no Code Sessions section in Code buffers)
  Main/Subagents/Subsessions rows/statuses/current/scroll preserve, Man
  Sections click + n/p state,
  editable Pages CRLF/current/click
  point+scroll, diff exclusion, dir line, empty headings, stale/current no-op,
  refresh no-request-storm, pointer click/cursor geometry, light/dark/scale,
  partial/full redraw parity, safe logs/token/secret non-leak), assist VC/
  footer coverage (`tests/140-assist-vc.sh`: cached async VC branch/hash/dirty/
  detached/unborn/non-git snapshot, focus/refresh/VC-viewer updates, VC row
  status/log actions, bottom Dir footer across modes/small-window scroll with
  file/listing/workspace scopes and non-leak),
  split pane resize coverage (`tests/121-pane-resize.sh`: vertical/horizontal
  divider hit-test + drag in headless Weston, live service geometry/request
  ratios, min-size clamp, click-without-drag consume, editable/scrollbar/tab
  click precedence, resize cursor probes, PPM change, close/split/max
  regressions, restored ratio rendering, token non-leak),
  frame-pacing pipeline coverage (`tests/122-frame-pacing.sh`: up to two
  in-flight frame callbacks with rapid typing/scroll ordering and exact save,
  per-commit frame-done attribution, partial-vs-full PPM parity in legacy and
  windowed event-loop modes, token non-leak),
  plus safe quit/restart/close guard coverage (`tests/119-safe-quit.sh`: clean
  exit, dirty prompt, busy Code agents with no busy prompt, save-all
  success/failure, restart direct in restore-save mode and guarded restart
  with `--no-restore-save`, close/raw-key paths, PPM/dialog logs and token
  non-leak), a C-g prompt/overlay cancel consistency section (generic/open-file,
  open-dir, save-as, dirty-revert confirm, describe-key, question-answer,
  session picker, open-recent, execute; cancel logs, no
  request sent, status/PPM changes and token non-leak), and a y/n confirmation
  inline prompt section (Dir delete pane-top band bounds/shifted buffer, no
  modal box/centering, lowercase yes/no with emphasized first letter and no
  extra key-hint line, y/n/Left/Right/Tab/Enter/Esc/C-g semantics, pointer
  hover/click + cursor, dark/light PPM colors, logs and token non-leak), a
  focused global-key section (pane next or split via `C-o`/profile/
  describe-key, `A-g` prefix goto logic-go/home/definition/line (workspace symbols
  and find references are command/A-x/script/profile-registered but unbound by
  default; `A-g s`/`A-g r` stay free for owner init bindings and shrug when
  unbound), bounded clamped
  goto-line inline band/prompt/errors/cancel, bounded HOME Dir browse/open,
  workspace tags `TAGS.mjs` goto-definition success/missing/non-editable and
  visible `host_yell` errors, global `C-h k`/`C-h b`/`C-x C-b`/`C-x C-j`/
  `C-o`/`A-g l` across prompts/Options/describe/Dir, outside-workspace path
  attempts with structured OS errors, shrug status/logs, and token/absolute-path
  non-leak), plus host
  say/yell/messages and direct-code feedback coverage (bounded redacting
  message log, pane-local Messages special view split/bury/scrolling/global
  keys/timeout, hot/quiet/cleared status PPM, direct `code` focus/create and
  `code_unavailable` failure yell/no-blank, last-tab close to hidden-bar/tabless live
  tab state legacy and windowed), plus close-buffer parity coverage (`C-x k`/
  `close buffer` is global across all surfaces incl Code/container-backed/output/processes/prompt/builtin/Dir/Markdown/editable; removes the buffer and all views, dirty y/n save-success prompt, close-tab still closes only
  a tab, dirty `y`/`n`/Esc/save-failure/read-only discard prompt evidence,
  hidden-bar/tabless close-buffer fallback and legacy 0-tab restore state, split/multi-view
  fallback, key metadata/describe-key/A-x, PPM and token non-leak), plus
  external file-change guard coverage (`--file-watch-
  interval` watcher flag + additive `modified_on_disk` logs, focused status
  `[modified on disk]` + PPM difference, `C-x C-s` inline `File has changed on
  disk. Overwrite?` prompt y/Enter overwrite vs n/Esc/C-g cancel with no
  write/flag loss, clean/dirty revert clearing the indicator, PPM/log/token
  non-leak), plus Code prompt/steer editing parity and history coverage
  (`tests/111-code-prompt-history.sh`: global bounded/newest-first Code
  prompt+steer recall shared across sessions and persistent across host
  restarts, draft save/restore, duplicate suppression, empty/cancel/
  service-error behavior, shell/compile isolation,
  save-as/open-file A-b/A-f/C-k, and host prompt C-y paste covering
  internal/kill-ring precedence, single-line normalization vs multiline
  Code-prompt line-break preservation and panel growth, UTF-8 cursor
  movement/cap-safe truncation, no-service-event paste and secret-safe logs).
- `tests/133-dir-root.sh` — host root/absolute Dir navigation coverage:
  `C-x d` submit `/` opens the filesystem root Dir (not blank) with `Dir /`
  title/status, root prompt suggestions under `/`, canonical `/...` rows/
  selection, key `n`/`p`/`^`/`g` navigation/refresh at root, pointer click
  open and `..` parent-up, Dir `back` history between `/` and a child,
  `C-x C-j` parent no-op at `/`, PPM/status evidence, visible structured OS
  errors for missing/non-directory absolute paths, and token non-leak.
- `tests/131-top-processes.sh` — built-in top/processes host UI coverage:
  A-x palette / registry / script `top` open, procps multi-line summary header
  + sortable columns + cursor/scroll/click (row select + column-header sort with
  multi-line header geometry), filter prompt, tab/split
  occurrences (vertical/horizontal), theme/font/zoom/resize, windowed
  `processes-update` live fixture updates, per-connection redaction/denial
  (no host token, read-only, `--processes-access off`), unreadable proc-root
  error state, and no secret/token/comm leaks in frames/logs/PPMs; plus
  focused `s m`/`s p` sort chords via script `key`, pending `s` + second key
  and live `rawkey` (evdev S/M/P), same-chord direction toggles, switched-key
  numeric defaults, pending bare `s` display/status, cursor/filter preservation,
  command-list keys, A-x search, `describe-key` resolution, unbound `s n`/`s t`
  no-ops, non-processes editable/Dir no-op plus Dir `s n`/`s t` parity, and
  PPM/log evidence.
- `tests/160-display-buffer-keys.sh` — focused todo 125 uniform display/view
  ("div") buffer loose standard: `q` bury and the usual line/page/Home/End
  scroll keys across top (main table below procps header, bounded top/bottom,
  cursor/filter/sort preserved, safe `host_processes_scroll` logs; top maps
  `Space` and `g` to `top refresh` and pages with `PageDown`, describe-key
  updated), Dir,
  Code (`Space`/`Backspace` page scroll, `describe-key` mapping), Markdown,
  VC, Man, shell output, Samples, Options, Buffers, Describe Buffer, About,
  Describe Command, Messages and Test Buf; top single-buffer `q` no-op,
  detail-overlay `q` close precedence, editable/prompt/y-n non-interference,
  describe-key mapping, dark/light PPM/step evidence, and
  token/process-secret non-leak.
- `tests/145-top-layout-cmdline.sh` — focused todo 120 procps layout and
  full-command coverage: multi-line summary band ink (title/Tasks/per-CPU/
  Mem/Swap/state/header), header-aware column-header click at row 7, inert
  summary-row click, table row click, scroll window row_start, default
  full-command mode with bounded/redacted/truncated fixture cmdline,
  `c`/rawkey evdev/`top toggle command` command/script/A-x/describe-key
  discoverability (processes-scoped only), per-view state preserved across
  sort/filter/clear/move/tick/refresh/scroll, PPM frame/selection changes, and
  sentinel/token non-leak in logs/PPMs.
- `tests/158-top-followup.sh` — todo 120 owner follow-up coverage: direct
  `M`/`P` memory/CPU sorts (script + live rawkey shift tokens, repeat stays
  descending, `s m`/`s p` intact), `1` per-CPU %Cpu-line toggle +
  aggregate fallback, `m` MiB Mem/MiB Swap toggle, command-list/A-x/
  describe-key discovery (processes-scoped only), dynamic header-row click/
  scroll geometry (8/7/6/5), header-aware view-scroll clamp, scrollbar
  drag/arrow/hit-testing restricted to the table viewport across toggles (no
  summary/header scrollbar targets), dark/light PPM gutter-top evidence,
  surface scoping on editable, and secret/token non-leak in logs/PPMs.
- `tests/219-top-attribution-toggle.sh` — default-hidden attribution columns
  and window-only `T` / `top toggle attribution` / script
  `top-toggle-attribution [show|hide]` coverage: processes-scoped binding,
  A-x/describe-key discovery, exact 36-column width change, state preserved
  across sort/filter/tick/refresh, detail-overlay retention, rawkey shift-T,
  and non-processes/no-leak checks.
- `tests/220-code-instructions-fold.sh` — folded/wrapped Code
  `📜 instructions updated` note: tool-style disclosure arrow on summary row,
  arrow/handle click toggles via `code-row toggle-details`, open/closed PPM
  frames, hand cursor on arrow/leading phrase only, and horizontal-scroll
  clamp/`max_line_cols` checks proving summary and expanded details wrap at
  pane width.
- `tests/247-code-compaction-fold.sh` — folded/wrapped Code compaction note:
  Bred's `🗜️` clamp marker, started/ended collapse to one summary row, default
  closed summary/error details toggled via the same arrow/leading handle and
  `code-row toggle-details`, open/closed PPM frames, hand cursor on handle
  only, and horizontal-scroll clamp/`max_line_cols` wrap checks.
- `tests/221-prompt-cp-cn.sh` — prompt editor `C-p`/`C-n` previous/next-line
  point motion in multiline Code and shell prompts with `A-p`/`A-n` history
  recall/draft restore (`C-p`/`C-n` no longer recall history), no service
  event leak and token non-leak.
- `tests/222-search-buffers-lines.sh` — Bred search-buffers/search-lines
  extensions plus search-files gaps: case-insensitive live buffer/line search
  commands and shared `search lines` prompt history, Enter jump, `g` rerun,
  `o` other-pane split, search-files default non-recursive vs recursive
  commands, `C-u` toggle, `core.search.files.recurse` option, and token/log
  non-leak.
- `tests/244-prompt-multiline-wrap.sh` — multiline prompt panels (Code
  Prompt and shell/scib prompt) soft-wrap long input lines at the input display
  width: each logical line occupies as many visual rows as needed, earlier
  lines stay put, the panel grows by wrapped rows, Home moves to the buffer
  start without changing wrap layout, and pointer clicks map visual rows/columns
  back to logical text offsets with no `scroll_col`; PPM and token non-leak
  checks.
- `tests/264-code-new-wrap.sh` — New Code Session builtin draft/title input
  soft-wraps long lines at the pane input width: wrapped rows grow the input to
  the 8-row cap, visual cursor/scroll/PageDown/PageUp follow wrapped rows,
  stored draft text/newlines stay unchanged, and logs/token non-leak.
- `tests/245-attention-focus-row.sh` — Code Overview Enter on a stopped
  tool-error item (turn ended on an unrecovered failed tool) focuses the owning
  Code view and selects/reveals the actual `part:<id>:tool-error` row;
  collapsed tool details open for the targeted error part, and pane
  scroll/selection/PPM/token checks pass.
- `tests/264-code-overview-sessions.sh` — Code Overview below-attention
  `Sessions` section: live main sessions in the current context across work
  dirs, idle-first (then stopped/error/busy) deterministic sort, subagent and
  closed Code Sessions history filtering, session row select/Enter focus with
  `code-overview` action under a concurrent service seq bump (no base_seq
  conflict), and PPM/token checks.
- `tests/270-build-generation-indicator.sh` — launcher-set published build
  generation context shows a titlebar readiness dot right next to the window
  controls when `active` points at a newer complete generation (`gen-new` vs
  `gen-old`): immediately left of Restart (`x=672,y=3,w=22,h=18` at 800x400)
  with the sidebar closed, and in the base slot right of the sidebar spacer /
  left of Minimize (`x=697`) with Assist open; clicking it invokes Restart
  (exit 7), and the dot stays absent/no-op when active is the running
  generation or an incomplete candidate; C unit coverage checks both
  geometries, pixel ink/hover background, poll transitions and click restart.
- `tests/271-code-overview-session-dirs.sh` — Code Overview rows use a
  full-pane column grid (fixed glyph slot, content column using all remaining
  pane width, directory column sized from the actual home-shortened dirs at the
  same x for every row) and home-shortened tail-fit clickable dir links:
  `~`/component hover `open link` + hand cursor, click sends the absolute
  `open-dir` target (HOME or path prefix) and switches to Dir, separators no-op,
  row title/icon still activates the session, narrow pane ellipsis keeps the
  tail component clickable, workspace/token non-leak checks.
- `tests/293-code-overview-attention-dirs.sh` — Code Overview attention rows
  share the aligned directory column with Sessions rows: owning session work
  dir resolved independently of Code Overview's own dir, home-shortened
  tail-fit display and per-directory colour equal to the session row/colour,
  `~`/component hover `open link` + hand cursor and click `open-dir` to that
  absolute dir without activating the attention item, separator no-op, title
  click still activates the attention item, narrow tail ellipsis, and
  workspace/token non-leak checks.
- `tests/292-code-overview-attention-colors.sh` — Code Overview attention
  rows colour their fixed 2-cell kind glyph with semantic palette classes
  (permission amber/constant, question blue/type, tool-error/error red/error,
  ready green/string), colour the title with the same per-directory colour as
  the owning session row in Sessions (equality checked via
  `attention_buffer_row` and `attention_buffer_dir` logs), and paint the
  expected colours in PPM rows; token non-leak checks hold.
- `tests/223-calendar.sh` — todo 220 native Calendar utility view and top-bar
  Calendar icon: `calendar` open/reuse/focus, three-month vs full-year `y`/`3`
  and `year`/`three` commands, Monday-first weekdays/leading blanks/day
  counts/year rollover/leap day via `TRICH_CALENDAR_DATE`, today highlight
  palette tokens, scroll/page/Home/End/q/Escape keys, split/bury/close,
  top-bar icon pointer/hover/click geometry and `click-control calendar`,
  dark/light/modern palettes, narrow/tiny/scale2 PPMs, partial/full redraw
  parity, and safe logs/token redaction.
- `tests/163-top-options-polish.sh` — focused todo 064 top options/polish
  coverage: profile top.* option rows and scope in the Options overlay
  (sampling interval, sort key/direction, command mode full/comm, summary
  visibility bools, hidden columns array, units human/bytes), Enter enum/int
  stepping, `options set` valid/invalid-value rejection and delete/reset,
  live hidden-columns/units PPM frame changes, dynamic 4-row summary header
  click geometry, expanded processes-scoped `top sort time|rss|user|state`
  commands with default directions (no extra `s` chords; `s m`/`s p` kept),
  bounded top-filter prompt history Up/Up/Down recall with redacted logs
  and no pending bare `s` leakage while the prompt is active, theme/zoom/pending
  cancel precedence, and secret/token/filter/comm non-leak in logs/PPMs.
- `test-keys.sh` — focused headless acceptance test for the live xkb
  `handle_key_event` path using synthetic evdev keycodes/modifier state
  (including live Alt+Shift+4 `A-$` spell check word at point + describe-key)
  (`rawkey`): live `C-x A-b` from Dir/editable/Options/Buffers/Man/Code,
  Ctrl-leftover `C-x C-A-b` normalization, Meta/Mod4 and Shift-uppercase
  variants, modifier-press pending-prefix preservation, live `A-g l`
  goto-line inline band/status, `A-g e` outside-workspace absolute open, live
  `A-g d` tags lookup/missing/Dir errors, live `A-g h` HOME Dir/open from
  editable and Dir contexts, live `C-o` pane next or split, live prompt
  `C-x C-j` parent/cancel, unbound `A-g` shrug, modifier/no-token repeat
  suppression (Shift/Ctrl/Alt/Caps_Lock and Caps-as-Ctrl keymap, including
  held modifiers during a pending prefix), printable/navigation repeat
  arm-tick-release assertions via `repeat-status`/`repeat-tick`, and
  `C-x C-c`, `C-h k`, `A-x`, `A-g` regressions with token/absolute-path
  non-leak, plus live rawkey pending `C-x` top-bar status/modifier-preserve/
  `C-x A-b` clear evidence and PPM frame changes, and live search exit
  coverage (`C-f`, `C-w` add-word, safe no-op `C-u`/`A-q`, `C-x C-f`/
  `C-x C-s` prefix routing, status clear, PPM frame change), and real function
  keys: live `rawkey` F1/F8/F12/F13/F24 tokenization (boundary F13-F24 uses a
  test-only xkb extra `symbols/inet` override because stock evdev maps
  `KEY_F13`..`F24` to media/XF86 keys), `C-F8`/`A-F8`/`C-A-F8` chord tokens,
  profile bindings (`F8` -> `shell command in buffer`, combo keys -> `shrug`,
  with rawkey and script `key F8` equivalence), function-key repeat
  suppression, pending `C-x`/`C-h`/`C-c`/`A-g` + F8 empty-key/shrug resolution,
  and `C-h k` describe-key capture (`found=1` bound editable/Dir/Code including
  chord `C-F8`, `found=0` unbound/lowercase `f8`, live `C-g`/Escape cancel,
  status lines and step/final PPM evidence).
- `tests/130-pending-status.sh` — focused pending key-sequence display
  coverage for script `key` and live `rawkey` paths: `C-x`/`C-h`/`A-g`/Dir `s`
  pending tokens visible in the top bar, clear on bound resolution (`C-x o`,
  `C-h k`, `A-g l`, `s t`), `C-g`/Escape cancel and unbound shrug fallthrough,
  bare modifier/release preservation, prompt/overlay precedence (open-file/
  describe-key/Buffers), PPM frame change/restore (no stale pixels), core
  pending status log, and token/absolute-path non-leak.
- `search-forward.scn` — host integration scenario fixture (validator-clean v0);
  `open-edit-save.scn` lives in `../scenarios/`.
- `.gitignore` — ignores `build/` and the `trich-host` binary.
- `README.md` — this note.

## Build and run

```sh
cd host-wayland
make              # generates build/xdg-shell-*, ./trich-host, build/ppm-check, build/host-unit-tests
make check        # full suite: all feature scripts + 5 scheduled top-level cases (4 original suites; editops split)
make check-fast   # features minus full-only stress/soak tags (runner --fast); see --list for exact selection
make clean
```

Host feature-script runner (`./test-headless.sh` delegates to `tests/run.sh`):
scripts live in `tests/NNN-*.sh` in numeric order, are standalone (source
`tests/lib.sh` for private TMP/runtime/Weston/service/cleanup), and no-args
still runs the full feature suite. `make check` passes `--with-toplevel` so
`test-clipboard.sh`, `test-saveas.sh`, `test-editops-legacy.sh`,
`test-editops-windowed.sh`, and `test-keys.sh` are scheduled by the same
timed/timeout/JSON/parallel runner (the 4 original top-level suites are
covered; `test-editops.sh` remains standalone-executable and still runs both
modes via `TRICH_EDITOPS_MODE=both`, while `make check-saveas` still runs
`test-saveas.sh` directly). Runner flags: `--list`; `--only <script|stem|prefix>` (repeatable or
comma-separated; selected/skipped counts and names printed); `--fast` skips
scripts tagged `# fast: 0` (currently `077-m7-windowed.sh` 10MiB/200k stress,
`078-m7-tree-sitter.sh` M7-T18 large syntax stress, and `101-messages.sh`
2.6s real-time hot-message timeout soak; default remains full; `make
check-fast` is the feature-only fast subset; see `--list` for exact counts); `--with-toplevel`
adds the 5 scheduled top-level cases as `kind=toplevel` entries (default runner JSON uses the `trich-host-tests/v1`
schema); `--jobs N` (default auto = `min(nproc,4)` on the 8-vCPU dev
container; env `TRICH_HOST_TEST_JOBS` / `make check HOST_TEST_JOBS=N`;
explicit `--jobs 1` gives serial and explicit overrides win, e.g. `--jobs 8`
or 2–3 under heavy sibling load; each script owns its
temp/runtime/socket/PIDs so bounded jobs are parallel-safe); `--timeout SEC`
(default 120, env
`TRICH_HOST_TEST_TIMEOUT`, per-script hard anti-hang bound; timeout names the
script and preserves its log); `--json PATH` (or env `TRICH_HOST_TEST_JSON`)
writes per-script `name`/`kind`/`status`/`wall_ms`/`exit_code`, plus `selected`,
`feature_selected`, `toplevel_selected`, `with_toplevel`, total and
slowest-first order for baselines/lead gates. Retried rows additionally carry
`attempts`, `retries`, `retried: true` and `first_attempt
{status,exit_code,wall_ms}`; the top level adds `retried`/`retried_scripts`
when any retry occurred. Per-script wall ms, total and
slowest-first summary print to stderr; no tight wall-clock assertions are part
of `make check`. `make check` variables: `HOST_TEST_JOBS` (default empty = auto
`min(nproc,4)`; pass 1 for serial, 2-3 under heavy sibling load, or explicit
4-8); `HOST_TEST_TIMEOUT`, `HOST_TEST_JSON`;
`HOST_TEST_RETRY` (empty = runner default 2; 0 disables) and
`HOST_TEST_RETRY_STAGES` (override eligible specs; default
`088-man.sh 113-render-hotpath.sh 118-input-pipeline.sh`).
Runner flags `--retry N` (env `TRICH_HOST_TEST_RETRY`, default 2, 0..10, 0
disables) and `--retry-specs SPEC` (env `TRICH_HOST_TEST_RETRY_SPECS`) apply
an explicit reported retry policy only to the identified timing-sensitive
scripts; timeouts are never retried, deterministic failures still fail after
all reported attempts, and a retried pass is never silent: stderr prints
`runner: RETRY ... attempts= retries= first_status= first_exit= first_wall_ms=
outcome=`, the combined per-script log starts with explicit attempt headers and
keeps the failed first attempt, per-attempt logs are preserved, and JSON
records the first failure. Non-retried runs still delete their log dir on
success.
Optional per-script `# weight: N` headers are runner scheduling hints
(serial jobs run alone first, then longest-weight jobs start first; selection/
JSON order stays deterministic).

Lock semantics (todo 418d18ff6): a full feature or `--with-toplevel` runner
invocation (no `--list`/`--only`) acquires `bin/with-heavy-lock`
once (`flock` on `$git-common-dir/trich-heavy-gate.lock`, override
`TRICH_HEAVY_LOCK`), exports `TRICH_HEAVY_LOCK_HELD=1`, and runs all feature +
top-level jobs inside that single outer lock; focused `--list`/`--only` runs
stay lock-free and nested calls inherit the env without re-locking. Full
`make check` default is jobs=auto (`min(nproc,4)`; set `HOST_TEST_JOBS=1` for
serial, `HOST_TEST_JOBS=2`/`3` under heavy sibling load, or explicit 4-8 for
bounded shards; all top-level/split cases are
parallel-safe: private `$$` temp/runtime dirs, per-runtime wayland sockets,
setsid Weston groups and service cleanup). Fast worker subset:
`./test-headless.sh --fast` (skips `077`/`078`/`101`) or a
mapped focused run such as `./test-headless.sh --only 010,097,test-keys.sh
--with-toplevel --jobs 2`.

Direct runner concurrency/flake policy (todo 113): the default auto cap was
lowered from `min(nproc,8)` to `min(nproc,4)` and an explicit reported retry
policy was added for the identified timing-sensitive scripts
(`088-man.sh`, `113-render-hotpath.sh`, `118-input-pipeline.sh`; default
`--retry 2`, disable with `--retry 0`/`TRICH_HOST_TEST_RETRY=0`, override
list with `--retry-specs`/`TRICH_HOST_TEST_RETRY_SPECS`). No assertions or
timing budgets were relaxed or removed; selection/counts and explicit
`--jobs N`, `HOST_TEST_JOBS`, `--fast`, `--with-toplevel` are preserved.
There are no hidden retries or quiet failure-to-pass conversions: only
ordinary failures (never timeouts) of the identified scripts are eligible,
every retry prints `runner: RETRY ...` with first failure and attempt/retry
count/outcome, logs retain the failed first attempt with explicit headers, and
timing JSON records `attempts`/`retries`/`retried`/`first_attempt`; a
deterministic failure still exits non-zero after reported attempts. Under
heavy sibling load prefer `HOST_TEST_JOBS=2`–`3`, `--retry 0` for raw
unmasked failure rate measurement, or the shared `bench/test-gate.mjs --full`
orchestrator (explicit `--host-jobs 4`, `--logic-jobs 3`, one outer heavy
lock). Current evidence (2026-12-25, branch base `023a6b9`, shared 8-vCPU
container, ambient loadavg ~4–12 from other worktrees): focused
`tests/run.sh --only 088,113,118 --retry 0` passed 3/3 at `--jobs 4` (both
without and with 2 controlled light sibling `--only 020 --jobs 1` loops),
while `--jobs 8` hit `113-render-hotpath.sh` transitions `step-22.ppm`
partial-vs-full PPM mismatch on 1/3 quiet runs (and 0/3 under the loaded
repeat, though 2/3 at `--jobs 4` under the same heavy ambient+sibling load,
where the default reported retry policy applies). Direct full
`make -C host-wayland check` with default policy passed 129/129 (jobs=4,
retried=0, 129,989 ms, loadavg 4.63->7.47; JSON
`/tmp/opencode/113-host-default-r1.json`), while retry-disabled old
`HOST_TEST_JOBS=8 HOST_TEST_RETRY=0` / new jobs=4 raw runs under heavy ambient
loadavg 8–16 were blocked before timing-script completion by first failures
`091-core-editor.sh` (script step index mismatch) and `099-globalkeys.sh`
(Dir home listing missing). Exact logs/JSON are under
`/tmp/opencode/113-*.log|json` in the verification session; lead-integrated
summary/caveats live in `bench/TEST-TIERS.md` ("Direct runner concurrency
defaults and timing-flake policy (todo 113)").

Shared Weston and phase-2 runtime changes (todo 088): the runner starts one
headless Weston per invocation under `$LOG_DIR/wl` and exports
`TRICH_HOST_TEST_WAYLAND_SOCKET`; feature scripts symlink their private
runtime's `wayland-test` to that socket and skip their own Weston, while
`$RUNTIME`/services/PIDs stay private. The top-level/split cases keep a fresh
private Weston per case (still parallel-safe) so clipboard/raw-key/editops
suites do not inherit long feature-pass compositor state; their shared-socket
support is retained for standalone/opt-in runs. The runner prebuilds the Go
wrapper (`--help`) and native test helpers once before parallel jobs so a cold
checkout cannot race on-demand builds; readiness/cleanup polls use 0.02s steps
with 5x loop bounds preserving the original timeouts. Each script falls back to a private
Weston when the shared socket is absent (failure recovery or standalone
execution); set `TRICH_HOST_TEST_PRIVATE_WESTON=1` to force the old per-script
Weston mode for features. Every test Weston is started with `--idle-time=0`:
headless Weston has no input events, so Weston's default 300s idle timeout
would fire mid-run, lock/fade the output, and stop delivering frame callbacks
to later clients (surfacing as `frame_wait_timeout` cascades or missing frame
attribution after ~5 minutes).
The runner stops the shared Weston group before removing `$LOG_DIR` and its
`EXIT`/`INT`/`TERM` traps preserve the runner/script process cleanup. Client
isolation was verified under `--jobs 1/2/3` (private services/workspaces, PPM
client output parity); `test-editops.sh` runs its legacy and windowed modes
concurrently with per-mode service cleanup while keeping its phase assertions
identical. `078-m7-tree-sitter.sh` is tagged `# serial: 1` because its 10MiB
tree-sitter work and timing gates are CPU/memory-heavy; `--fast` still skips
`077`/`078`. Fixed sleeps were audited: readiness loops remain bounded polls
(service socket/Weston/readiness), while deliberate pacing in restore
reattach (`040` 0.8s async reattach settle), gsettings parallel-delay fixture `098`
and input pacing `118` is documented; `tests/118-input-pipeline.sh` churn
writers now publish a ready marker and run until the host exits (no fixed
2.5s race window) so conflict/retry evidence is deterministic under load; no
tight wall-clock gate was added.
Timeout and process-count bounds stay conservative so memory stays sane in the
8g container.

Runner/library performance pass: script metadata (`# fast:`, `# serial:`,
`# weight:`) is parsed in one `awk` pass instead of per-script
`grep`/`sed`/`wc` (`--list` ~0.06-0.09 s, down from ~1.65-2.05 s); the runner
performs stale-aware one-time prebuilds (`make -q` + bounded
`make -j"$JOBS"`) for `trich-host`, `build/ppm-check` and
`build/host-unit-tests` before parallel jobs; per-job timestamps use
`EPOCHREALTIME` and status uppercasing uses `${status^^}`. `lib.sh` skips
per-job `pkill` scans when `/proc/$$/task/$$/children` is empty (fallback
retained), supports an `extra_cleanup` hook, and fixes scripts that replaced
the EXIT trap so temporary dirs no longer leak. Busy-state fixed sleeps in
`187`/`197` were replaced with bounded log gates keyed to rendered
`script_step` logs (new `arm_log_gate`/`arm_log_gates` helpers); `187` drops
duplicate overwritten theme runs and `010` pins its legacy window size.
`005`/`006` now also self-check runner selection/JSON/cleanup and log-gate
behavior. Measured `--fast --jobs 4` runner wall changed 75.9 s -> 70.3 s
(load 5.07->5.59 vs 1.07->2.72; per-script sum 299 s -> 276 s), with runner
overhead outside script wall ~3.28 s -> ~0.27 s.

Build cost in this container (2026-12-19, `make clean` then `make`, serial):
clean host+core build median ~1.74 s wall / ~1.27 s user / ~0.20 s sys (runs
1.46–1.88 s), incremental host-only rebuild median 0.81 s wall (0.65–0.85 s),
slice-only clean build 0.88–1.29 s wall. Budget is <2 s wall host build.
Host/syntax Makefiles now default to bounded `-j4` (override
`HOST_BUILD_JOBS`/`SYNTAX_JOBS` or explicit `-j`; `-j1` preserves serial):
measured clean syntax archive ~17.7 s -> ~4.6 s, clean host+syntax from
scratch ~55.8 s -> ~11.9 s, while incremental host build remains ~1.9-2.2 s.

Options:

- `FILE` — open a file in the slice core buffer editor (relative or absolute;
  host splits it into work root + buffer name; missing files open an empty
  buffer). Without `FILE`/`--scenario`, a `*scratch*` buffer is seeded with
  `--text`.
- `--exit-after-ready` — present first frame and exit (benchmark/demo).
- `--text STRING` — scratch buffer text (default `Trich native host — shaping ok 0123`).
- `--font FAMILY` — fontconfig family (default `DejaVu Sans Mono`).
- `--theme NAME` — host color palette (default Solarized `dark`; legacy
  `dark|light` Solarized aliases, families `solarized|modern|gruvbox|
  catppuccin|nord|tokyo|kanagawa|everforest`, and named variants such as
  `solarized-dark|light`, `modern-dark|light`, `gruvbox-dark|light`,
  `catppuccin-mocha|latte`, `nord-dark|light`, `tokyo-night|day`,
  `kanagawa-wave|lotus`, `everforest-dark|light`; generic `<family>-dark|light`
  aliases also resolve; unknown names rejected with exit 2; M7-T12/todo 124).
  The palette is per-host-window/session only (no persistence; switching does
  not touch service context state or canonical v0 contracts).
- `--no-syntax` — disable all syntax coloring and render buffer text plain
  (same pixels as an unknown-language/plain buffer; log `engine=plain`).
- `--lexical-syntax` — force the M7-T13 bounded lexical fallback baseline
  without any tree-sitter request (log `engine=lexical`, `reason=lexical_baseline`);
  used for deterministic fallback PPM equality checks.
- `--syntax-timeout-ms N` — tree-sitter parse/query/normalize timeout in
  milliseconds (`0` disables, default `100`; validated `0..600000`). Small
  values deterministically force `parse_timeout` fallback without partial
  spans.
- `--history-file PATH` — persistent prompt-history JSON store (default from
  the launcher: `<profile-dir>/hist.json`; env `TRICH_HISTORY_FILE` for direct
  hosts; scripted/headless hosts stay isolated unless supplied).
- `--samples-dir DIR` — bundled language samples directory opened by the
  `samples` command as a normal Dir view in the current pane (default resolves
  `samples` from `/proc/self/exe` ancestry; `TRICH_SAMPLES_DIR` is
  an optional fallback when the flag is absent). Path must be safe and
  readable; missing/unreadable/symlink dirs log a structured
  `samples_open ok=0`/`samples_error` and remain a no-op. The absolute path is
  redacted from `window_request`/script-step logs; a directory inside the
  workspace opens via its workspace-relative Dir path, while an external
  directory is opened as an ordinary Dir path described below.
- **Supported languages and detection** — tree-sitter covers Go (`.go`), C/C++
  (`.c .h .cc .cpp .cxx .hh .hpp .hxx .inl .m .mm`), JavaScript/TypeScript
  best-effort (`.js .mjs .cjs .jsx .ts .tsx .mts .cts` -> `js`), Python
  (`.py .pyw .pyi`), JSON (`.json .jsonc .json5`), SQL (`.sql`), HTML
  (`.html .htm .xhtml`), XML (`.xml .xsl .xslt .xsd .svg .rss .atom .plist
  .csproj .vcxproj .props .targets`), Make (`Makefile`, `GNUmakefile`,
  `makefile`, `BSDmakefile` case-insensitive, plus `.mk .mak .make`), and CMake
  (`CMakeLists.txt` case-insensitive, `.cmake`, `*.cmake.in`). Basename and
  `.cmake.in` suffix rules run before extension fallback; the title/alt hint
  is used when the filename path is unknown. Lexical fallback also covers shell
  (`.sh .bash .zsh .ksh .dash` and rc/profile basenames), Markdown, and
  diff/patch; unknown paths stay `plain`/unsupported. When filename/title
  detection is unknown or plain/text (e.g. no-extension scripts or `.txt`),
  the bounded Bred-compatible first-line mode fallback below may promote the
  effective mode/language; `--no-syntax` renders all text plain.
- `--size PX` — logical pixel size (default 16).
- `--width N --height N` — preferred logical surface size (default 1200x800).
- `--ppm PATH` — dump presented surface as P6 PPM (first frame normally, final
  frame in scenario mode).
- `--primary-text TEXT` — explicit test override for focused PRIMARY
  publication: offers `TEXT` as PRIMARY while keyboard focused on the
  `zwp_primary_selection_unstable_v1` protocol when the compositor advertises
  it (off by default); without that protocol it retains the bounded internal
  own-selection cache and legacy data-device fallback described below.
- `--scenario FILE` — run a v0 scenario through host+core (see below).
- The host process current directory is its launch cwd: scenario fixtures and
  saved files use it (there is no workspace flag), and in `--socket` service
  mode it seeds open-file/open-dir prompt completion and suggestions. Absolute,
  `..`, and symlink submissions are sent to the service and OS
  permissions/mounts decide access.
- `--state PATH`, `--frame PATH`, `--trace PATH` — write canonical v0 contract
  files after a scenario.
- `--socket PATH` — M3-T3 client mode: attach to an existing Go context
  service socket instead of creating a local `SliceCore`. Requires
  `--token-file PATH` (0600) or `--token-env VAR`; `--role` is the `hello` role
  (`read-only`/`edit`/`command`, default `edit`). `--host-token-file PATH`
  (0600, normally `RUNTIME/host-token` passed only by the launcher) sends the
  `processes` hello capability plus `host_token` to obtain the built-in
  top/processes surface in default `host` socket mode; the value is never
  logged/printed (argv/log rendering redacts the path). Buffers/state stay in the Go
  service; host renders structured `view` (buffer name/modified, visible lines,
  point/cursor, prompt/echo/status) and sends key/text/pointer/resize/quit as
  `apply` events with `source:"window"`/`actor:"window"` and `base_seq`.
  Closing the window / exiting (Escape, Ctrl+q, close control, `--exit-after-*`)
  closes only the host connection; the context service stays alive and a new
  host can reattach to the current view. User-initiated quit/close passes the
  dirty-file guard below when file-backed buffers are modified
  (`quit-unsaved`); busy Code agents do not prompt because service
  quit/close detaches and restart saves a restore file then resumes the
  running containers. Restart skips that dirty prompt in the normal mode
  because the launcher auto-saves the restore file (including modified buffer
  text) before replacing the service; only with `--no-restore-save` (no restore
  auto-save) does Restart keep the `Save these files before restarting?` guard.
  A clean host, `n` on the dirty prompt (explicit discard),
  or successful save-all exits/restarts as before. Selecting restart (restart titlebar control, registered `restart`
  command, script `restart`/`click-control restart`/`command run restart`, or
  `--no-restore-save` dirty-prompt confirmation) exits the host with code `7`
  (`HOST_RESTART_EXIT_CODE`) after logging `info host_restart source=... ok=1`
  (and the existing `window_control` log for the titlebar control) so the
  launcher can auto-save restore, replace the service, and relaunch the host.
  `--send-quit` still sends the service `["command","quit"]` event directly
  and leaves the context alive.
- `--windowed-view` — M7-T22 client mode: request and consume the negotiated
  `view_schema:2` / `view-window-v1` bounded windows and `view-only-events`,
  falling back cleanly to legacy v1 when the service does not support them.
  Requires `--socket`; takes no value (`--windowed-view=...` is rejected). The
  `trich` launcher forwards this flag by default (with `--legacy-view` /
  `TRICH_LEGACY_VIEW=1` opt-out); invoking the host binary directly without the
  flag still uses legacy v1 attach.
- `--dev-log` — compact dev telemetry (launcher default): one `service_dev`
  active-state line per view update, `service_dev_session`/`service_dev_external`
  lines only when session state changes, `service_dev_attention` lines only when
  attention changes, plus `info redraw` and windowed `service_render` timing
  lines (`ms scene_ms draw_ms prep_ms fill_ms pane_ms ui_ms log_ms sync_ms`).
  Background service view updates are skipped while a host-owned full-pane
  modal/utility view (describe-key/ascii/calendar/cuts/options/man/describe/
  about/test-buf) is active, since its visible content cannot change from a
  service update. Prompt overlays (panel/goto-line/yesno) use bounded row-band
  partial redraws for typing/cursor/mount changes, and pointer position no
  longer invalidates the structural scene head. Suppresses the verbose per-update
  `service_view` full snapshot dump and per-frame modeline/gutter/status/assist
  logs.
- `--quiet-log` — strict quiet hot logging for bench/tests: suppresses
  per-frame `info redraw`/`service_render`/gutter/modeline/modified-indicator
  output, verbose per-update `service_view` snapshot dumps and their per-frame
  `fflush(stdout)`, while preserving one-time startup/surface/PPM/stage/response
  logs and compact `service_quiet_session` identity lines. `--quiet-log=...` is
  rejected.
- `--verbose-log` — full per-update/per-frame host diagnostics (the direct
  host-binary default and launcher opt-in via `--verbose-log` or
  `TRICH_HOST_VERBOSE_LOG=1`). Direct host invocations without a log flag keep
  verbose diagnostics; `bench/latency.mjs` passes `--quiet-log`. Verbose stdout
  uses a large block buffer and flushes once per event-loop iteration (plus
  explicit startup/script/error flushes). The launcher caps `host.log` at 32 MiB
  and rotates it to `host.log.1` (owned regular 0600) so long verbose runs
  cannot grow without bound.
- `--full-redraw` — diagnostic flag disabling dirty-row partial rendering
  (forces full clear/redraw and full-surface damage every frame; used by
  `tests/113-render-hotpath.sh` for partial-vs-full PPM parity).
- `--async-scroll` — force the frame-paced nonblocking service scroll pipeline
  even during `--script` (used by M8-T17S to deterministically coalesce queued
  axis flushes; default interactive event loops enable it automatically while
  script-only runs keep synchronous per-step behavior). Takes no value.
- `--latency-samples PATH` — additive interactive latency recorder (todo 009;
  off by default). Writes compact JSONL `trich-latency/v1` samples at exit
  (`latency_meta`, `frame`, `input`): monotonic input receive, pre-service
  dispatch/queue, service send→response (`svc_rtt_ms`), host view update
  (`svc_view_ms`), response→redraw-start wait (`redraw_wait_ms`, split into
  frame-pacing wait via `frame_wait_ms`), render start/end, commit wait
  (`commit_ms`), commit/flush, frame-done callback, and derived input→commit /
  input→frame timings with mode/surface/size class/watcher/load flags. Samples
  never include typed text, file paths, option
  values, tokens or secrets. When the option is absent all hooks are no-ops and
  logs/PPMs are unchanged (pinned by `tests/110-interactive-latency.sh`).
- `--latency-bench FILE` — deterministic timed input actions driven by the real
  event loop and frame pacing (not `present_sync`): lines are
  `<delay_ms> <action> ...` where action is `text`, `keyseq`, `rawkey <code>
  down|up`, `dir up|back|open|move <delta>|select <idx>` or `finish`; delay is
  measured from the previous action completion. Used by
  `bench/latency.mjs` (see `bench/README.md` and
  `bench/LATENCY.md`).
- `--exit-after-seq N`, `--exit-after-ms N`, `--exit-on-external-update` —
  client mode deterministic detach triggers for headless tests/demo.
- `--ppm-final` — client mode: overwrite `--ppm` on each presented frame (so
  the dumped PPM reflects the latest service view update).
- `--send-key SEQ`, `--send-text TEXT`, `--send-point OFFSET`, `--send-quit` —
  client mode demo/test input injection: send the same semantic `window` events
  used by the real keyboard/pointer paths before the first frame (sent
  synchronously through the service; `--send-quit` sends the editor
  `["command","quit"]` event and does not stop the context service).
- `--script FILE` — M3-T6/M4/M5 client or core/scenario mode deterministic
  script: line-oriented semantic window actions (`focus`, `open-file`, `open-dir`, `dir`, `tab`,
  `pane` (`split`/`close`/`max`/`focus`/`resize`/`resize-pane`), `history`, `scroll`, `key`, `text`,
  `point`, `save`, `code-prompt`,
  `code-steer`, `code-interrupt`, `code-permission`, `code-question`, M4-T1
  `code-open`, plus M5 `attention` (`next`/`prev`/`list`/`focus <idx|id|kind>`),
  `dir` `create`/`mkdir`/`rename`/`delete`/`copy`/`mark`/`clear-marks`/`reveal`/
  `show-hidden [bool]`/`show-backups [bool]`/`chmod <mode> [path]`/
  `link <dest>|<target> <dest>`/`touch [path]`,
  `open-file-new` (`create:true`), `code-answer` and `code-cancel-question`,
  and M6 `code-new`, `code-question-answer <session> <form_id> key=value ...`,
  `code-question-cancel <session> [form_id]`, `code-row
  move|select|activate ...`, `session next|prev|select|picker`,
  `attention-buffer open|close|bury|status|refresh|select <idx|id|row_id|kind>|next|prev|activate|page-up|page-down|top|bottom`), and M7-T14 `command
  list|run|open|select|next|prev|submit|cancel`, plus M7-T12 `theme
  dark|light|toggle`, and native `save-as <path> [overwrite]` /
  `revert-buffer` hooks and `save [path] [overwrite]` (including opening the
  conflict prompt and confirming with `key y`) (see "Host command registry and
  A-x execute prompt" and "Native save-as and revert-buffer" below), native
  workspace-search hooks
  `search open [literal|regex] [case|nocase]`, `search query <text>`,
  `search path <path>`, `search mode`, `search case`, `search limit`,
  `search timeout`, `search submit`, `search run <text>`, `search wait [ms]`,
  `search next|prev|select <n>|open-result [n]|cancel|status`, and native
  man page viewer hooks `man open [page [section]]`, `man query <text>`,
  `man submit`, `man run <page> [section]`, `man wait [ms]`,
  `man timeout MS`, `man next|prev|section-next|section-prev|section <n>`,
  `man link-next|link-prev|open-link [n]`,
  `man scroll up|down|page-up|page-down|top|bottom [n]`,
  `man refresh|bury|cancel|close|status`, and native VC/Git hooks
  `vc open <info|status|log|diff> [path] [mode]`, `vc run ...`,
  `vc wait [ms]`, `vc timeout <ms>`, `vc next|prev|hunk <n>` (also moves log
  commit selection in the log view), `vc open [n]`, `vc scroll
  up|down|page-up|page-down|top|bottom [n]`, `vc refresh|bury|cancel|close|status`
  (arguments redacted in `script_step` logs; no path/line/branch/subject
  content logged),
  and native top/processes hooks (`top [split [vertical|horizontal]]`,
  `top-sort <key> [asc|desc]`, `top-filter <text>`, `top-clear-filter`,
  `top-move <delta>`, `top-select <row|id:<row_id>>`, `top-refresh`,
  `top-tick`, `top-close`; filter/select arguments redacted in `script_step`
  logs), and native samples hooks `samples open` (open the samples Dir in the current
  pane), `samples status` (samples script arguments are redacted in
  `script_step` logs), native window/restart hooks `restart`, `toplevel-close`,
  and `click-control restart|minimize|maximize|close` (indices 0..3: restart,
  minimize, maximize, close; each control 22x18 logical, gap 3, margin 6,
  top 3; restart exits 7), plus `click-control calendar|attention|assist|options`
  for the tool-bar controls (centres the pointer on the control, then clicks),
  `cursor-probe <x> <y>` (log the pointer cursor kind
  and resolved theme geometry at logical window coordinates without needing a
  seat), native options hooks `options open|list|next|prev|`
  `select <n|name>|toggle [name]|detail [name]|expand|collapse|`
  `scope|target profile|global|set [profile|global] <key> <json>|`
  `delete|unset|reset [profile|global] <key>|refresh|close|bury|status`
  (options script arguments are redacted in `script_step` logs), and native
  buffers hooks `buffers open|close|list|status|next|prev|page-down|page-up|`
  `top|bottom|select <n|view|name>|filter <text>|refresh|activate|bury` (buffers
  script arguments are redacted in `script_step` logs), native describe-buffer
  hooks `describe-buffer open|close|bury|refresh|reload|status|next|prev|`
  `page-down|page-up|top|bottom`, native about hooks `about open|close|bury|`
  `refresh|reload|status|next|prev|page-down|page-up|top|bottom`, and native
  describe-command hooks `describe-command open|prompt|command <name>|view <name>|`
  `select <n|name>|submit|cancel|close|bury|refresh|reload|status|next|prev|`
  `page-down|page-up|top|bottom`, and native describe-bindings hooks
  `describe-bindings open|close|bury|refresh|reload|status|next|prev|`
  `page-down|page-up|top|bottom` (describe-buffer/about/describe-command/
  describe-bindings script arguments are redacted in `script_step` logs),
  native messages hooks
  `messages open|close|bury|list|`
  `status|refresh|reload|next|down|prev|up|page-down|page-up|top|bottom`, and
  `yell [text]` / `say [text]` host echo/log hooks (say/yell script text is
  redacted in `script_step` logs and sanitized/redacted in `host_say`/
  `host_yell`), pointer hooks `click-at <x> <y> [time] [shift]`,
  `pointer-down <x> <y> [time] [shift]`, `pointer-move <x> <y> [time]
  [shift]`, `pointer-up <x> <y> [time] [shift]`, raw scripted pointer
  enter/leave hooks `pointer-enter <x> <y>` and `pointer-leave` (same
  enter/motion/leave state and cursor refresh path with a synthetic enter
  serial; leave resets/hides the cursor),
  `drag-at <x1> <y1> <x2> <y2> [time] [shift]` (press, move, release),
  `shift-click-at <x> <y> [time] [shift]`, `double-click-at`/
  `triple-click-at <x> <y> [time] [shift]`,
  `multi-click-at <x> <y> <count> [time] [shift]` (`count` 1..3), and
  BTN_MIDDLE hooks `middle-click-at <x> <y> [time]`,
  `middle-down-at <x> <y> [time]`, `middle-up-at <x> <y> [time]`. They inject
  through the same press/motion/release path as real Wayland pointer events at
  logical window coordinates (pointer-down/move/up also drive split-divider
  drags; script `pane resize <split> <ratio>` and `pane resize-pane <pane>
  <ratio>` send direct resize requests). Omitting `time` advances a deterministic
  synthetic timestamp (1000 ms per hook call), so separate script clicks stay
  single clicks; explicit `time` values (or the double/triple/multi-click
  helpers) exercise the 400 ms / 4 logical px multi-click detection with no
  sleeps. `--script` and `--ppm-step-dir` also work in core/scenario mode
  without `--socket`; `--windowed-view` still requires `--socket`. Also
  `rawkey <evdev-keycode> <down|up>` (drive the live `handle_key_event` xkb
  path with a synthetic evdev keycode and modifier press/release; compiles a
  default xkb keymap when no seat keymap was loaded, logging
  `keyboard_keymap source=script_default`), `repeat-status` (log
  `info key_repeat_state armed=... key=... keysym_name=... rate=... delay=...`),
  `repeat-tick` (deterministically fire one synthetic repeat tick if armed,
  logging `info key_repeat_tick source=script fired=... reason=...`),
  each sent with `source:"window"`/`actor:"window"` and current `base_seq`, then
  presented and logged as `info script_step ... response_ok=...`. The native
  smooth-scroll hook `scroll-settle` flushes queued axis work and drains the
  async scroll pipeline (useful with `--async-scroll`).
- `--ppm-step-dir DIR` — M3-T6 script mode (service client or core/scenario):
  write `DIR/step-NN.ppm` after each script step (plus the final `--ppm`), so
  headless tests can compare rendered frames/ink across surface/layout changes.
- `--help` — usage.

Examples:

```sh
# Headless benchmark/demo; renders the scratch core buffer and dumps PPM:
WAYLAND_DISPLAY=wayland-test ./trich-host --exit-after-ready --ppm frame.ppm

# Open a real file (renders its buffer rows; use interactively on a real seat):
./trich-host ~/notes/todo.txt

# Deterministic host+core scenario with rendered frames + contracts + PPM:
(cd /tmp/opencode/open-work && "$OLDPWD/trich-host" \
  --scenario "$OLDPWD/../../scenarios/open-edit-save.scn" \
  --state /tmp/opencode/open.state \
  --frame /tmp/opencode/open.frame \
  --trace /tmp/opencode/open.trace \
  --ppm /tmp/opencode/open.ppm --width 800 --height 320)
```

## Host window and core integration

- **Rendering**: frameless layout with the minibuffer/status line at the
  **top** (`0..line_h`), carrying only real prompt (`search forward: ...` /
  `minibuffer: ...`), echo (`Saved`, matching Trich's bare message without an
  `echo: ` prefix), say/yell, execute or status (`status: name  L:C`) text
  starting at the left margin with no save/mode icon slots and no `[+]`
  suffix; the Assist icon sits next to restart (drawn like `img/assist.svg`,
  toggling the sidebar and shown emphasized when visible), followed by
  restart/minimize/maximize/close at the right of the same bar (restart is a
  Trich broken-ring power glyph matching `img/restart.svg`). Like Trich's
  drag-spacer sync, a spacer shifts the Assist/restart group left so its right
  edge lines up with the main pane's right edge (the left side of the Assist
  sidebar) when the sidebar is open, while minimize/maximize/close stay at the
  window edge; content starts at `content_top=line_h` and fills the rest of
  the surface.
  Buffer rows from `slice_current_text()` are shaped per line through
  HarfBuzz/FreeType at the output scale; amber cursor bar at the core point.
  Tabs expand to 4 columns; long lines clip at the buffer pane. `layout_sync()`
  computes visible cols/rows from the surface and sends `slice_event_resize`
  so contract state/frame geometry matches the host. In service mode it
  requests one extra service row (`rows+1`) because the service layout keeps
  its legacy last context row as the status row (`layout rows = size rows - 1`);
  the host draws the global status/echo bar at the top and no bottom status
  row, so panes and their content rows fill the actual host content area to
  the bottom of the window.
- **Resize/scroll**: toplevel configure/scale changes reallocate shm buffers,
  recompute layout and core viewport; cursor-follow keeps point visible;
  wheel scrolls the viewport in line steps. The shared page-scroll keys
  `A-v`/`Page_Up`/`PageUp` and `C-v`/`Page_Down`/`PageDown` (and commands
  `scroll up`/`scroll down` via A-x, command run, and describe-key aliases)
  scroll service/core/Code/Dir/output views by `vis_rows - 1` lines (min 1),
  clamped at bounds. In editable service panes, editable shell/compile output
  views and the core slice buffer the point moves with the viewport by the same
  page (display-column goal preserved across consecutive page moves and clamped
  to shorter lines, like Trich/CodeMirror), via `view-scroll` `dy` +
  `set-point` or the slice `set-point` command, with cursor reveal/hscroll
  preserved; marks/selection are unchanged. Non-editable Code/man views keep
  viewport-only page scroll (Compile output keeps its Bred `Space`/`Backspace`
  viewport scroll overrides; see the editable output section), while a focused
  Dir view moves its Dir point by a page and
  scrolls its viewport by the same page (`view-scroll` `dy` + `dir move
  delta=±page`, additive `host_dir_page` log); display/view buffers also
  accept the loose-standard `Space`/`Backspace` page aliases and `q` bury
  described in "Display/view buffer loose standard" above. Additive evidence:
  `info host_scroll action=up|down source=... seq=... page=N` and editable
  `info host_page ... surface=editable|core from_line=... to_line=...
  goal_col=... point_offset=... moved=... old_first=... first=...
  response_ok=...` (no buffer text, paths, or secrets). `C-l` / A-x `recenter`
  centers the point line vertically in editable/core text buffers (clamped,
  point offset unchanged, `info host_recenter ...`), and is a silent no-op in
  non-editor views like Trich `Pane.recenter`. Prompts keep their own key
  precedence; Options, Buffers, Man, Describe/Describe Cmd, About, Messages
  and VC are service-backed persistent `kind:"builtin"` pane buffers whose
  content is rendered host-side per record (Samples command remains the
  service-owned Dir listing; a restored `builtin` Samples record also renders
  host-side), all with global routing first and their own local keys; host
  say/yell status echo styling and Messages view are described in "Host
  messages (`say`/`yell`/`messages`) and direct `code`" below; Dir/Code
  Space/Backspace/`j`/`k` semantics and buffer start/end keys are unchanged.
  Non-editable list/picker overlays accept lowercase `n`/`p` for next/previous
  wherever `C-n`/`C-p` move the selection (Options, Search buffer results,
  open-recent, Buffers list, describe buffer), routing plain
  Wayland text keypresses through the same key handlers; text-entry prompts
  (execute filter, session picker, attention buffer, open-file path, shell
  history) keep `n`/`p` as typed characters. Man keeps `n`/`p` for
  next/previous section and `C-n`/`C-p` for line scroll, and Dir/output
  `n`/`p` bindings remain unchanged.
- **Display/view buffer loose standard (non-editable "div" buffers; todo 125):**
  the owner's working term "div buf" (as opposed to an editable "ed buf") is
  documented here as a **display/view buffer**: any focused non-editable
  surface such as Dir, top/processes, rendered Markdown, VC, Man, Options,
  Samples (the host-rendered persistent `builtin` record and the samples Dir
  view), Buffers, Describe Buffer, Describe Command, About, Messages, Docker
  Containers/Details, Describe Key/ASCII utility views, and Test Buf (plus any
  future persistent/display builtin). Shell/compile output views are read-only
  full-output spools (see "Host read-only output views + PTY stdin/C-q" below):
  they keep `q` bury/output/scroll/diagnostic keys, route PTY stdin while
  running, and reject editing; interactive Shell and Apt keep editable
  transient buffers.
  **Category rule:** every display/view buffer must provide `q` safe bury and
  the usual scroll keys. Across these surfaces `q` buries the current buffer
  via existing safe bury semantics (`host_service_bury_action` / service MRU
  ring; never close/destroy/quit/discard state; single-buffer/no-context is a
  deterministic no-op with structured `host_bury`/`*_close` logs), and the
  usual scroll keys are line/nav keys `Up`/`Down`/`C-p`/`C-n`/`j`/`k` (plus
  `n`/`p` where not reserved for surface semantics): cursor/list views move
  the selection/cursor first on those keys and scroll only when needed,
  `Space`/`" "` pages down and `Backspace` pages up alongside
  `Page_Down`/`PageDown`/`C-v` and `Page_Up`/`PageUp`/`A-v`, and buffer edge
  keys `Home`/`A-<` -> `buffer start` plus `End`/`A->` -> `buffer end` (the
  same commands work on every display/view buffer through `A-x`,
  `command run`, profile bindings and `describe-key`; VC log selects the
  first/last commit, list views select the first/last row, and scrolling views
  reach the top/bottom; `A-,`/`A-.` `top of pane`/`bottom of pane` are also
  bound/available on every display/view buffer, where cursor/list views move
  selection/cursor to the first/last visible row/line without changing scroll
  and scroll-only views are deterministic no-ops). Surface-specific
  exceptions preserve their meaning: Man keeps `n`/`p` for next/previous
  section and VC uses `n`/`p` for hunk movement; VC log `Down`/`C-n`/`j` and
  `Up`/`C-p`/`k` move the selected commit first and scroll only when needed
  (same as `n`/`p`); Dir retains its intentional half-page viewport-only
  `Space`/`Backspace` (`host_dir_page ... mode=half`, no Dir cursor move)
  while `C-v`/`A-v`/Page keys keep the Dir point/page behavior; list views
  (Options, Buffers, Docker Containers) move selection by line/page; top main
  table `Down`/`C-n`/`j`/`n` select the next row and `Up`/`C-p`/`p` the
  previous row (cursor/selection move with pane reveal, no viewport-only line
  scroll), `Space` and `g` map to `top refresh` (`processes
  action:"refresh"`, read-only preserving
  cursor/filter/sort/selection/scroll/tree/attribution) while
  `Page_Down`/`PageDown`/`C-v` page down and `Backspace`/`Page_Up`/`PageUp`/
  `A-v` page up; top detail/log overlays keep local `Space` scroll and `q`
  close; shell/compile output views are read-only spools (interactive Shell/Apt keep editable buffers).
  The shared `host_display_page_key_dir()` helper recognizes display page keys
  only after editable/prompt/overlay dispatch, so editable buffers and prompts
  keep Space/Backspace as text-edit keys, y/n confirmations and overlays keep
  their local precedence (overlay `q` closes the overlay). Code is also a
  non-editable display buffer and follows the same `Space` page-down /
  `Backspace` page-up rule (matching Bred Code mode), while keeping its Code
  keys (`Enter` prompt, `[/]` rows, `j`/`k`, `c`/`t`/`q`, etc.); `code row
  select` remains an unbound command/row action rather than owning `Space`.
  Page/line steps follow each surface's legitimate viewport: top
  pages/scrolls the process-table viewport below the fixed summary/column
  header rows (via the `processes` `scroll` action, preserving
  cursor/selection/filter/sort and clamping at top/bottom; `info
  host_processes_scroll action=down|up|line-down|line-up|top|bottom
  source=... seq=... kind=processes page=... rows=... table_rows=...
  old_start=... new_start=... moved=... clamped=... no_mutation=... ok=...`),
  Markdown/Samples scroll their viewport and log
  `host_scroll`/`host_samples_scroll`, Test Buf logs `test_buf_scroll`, and
  VC/Man/Options/Buffers/Describe/About/Describe Command/Messages/Docker/
  Describe Key/ASCII keep their existing page-size conventions and structured
  `*_scroll`/`*_select` logs. Public `describe-key` resolves `q` -> `bury`,
  `Home`/`A-<` -> `buffer start` and `End`/`A->` -> `buffer end` on display
  surfaces, `Backspace` -> `scroll up` on display surfaces, `Space` ->
  `scroll down` elsewhere (`Space` -> `top refresh` on the top main table),
  and keeps Dir/output surface-specific scroll commands; the global
  page-scroll/describe-key docs list these aliases. Display views are never
  made editable and route no display key/typing into the Go editable core;
  when adding a new display/view surface, implement this `q`/scroll/edge
  contract, extend `tests/160-display-buffer-keys.sh` (or its focused surface
  test), and document any intentional exception here.
- **Keyboard/text (`xkbcommon` path -> core)**: composed/UTF-8 text and normal
  printable chars go through `slice_insert` (`SLICE_EVENT_TYPE`, so prompt
  editing works); special keys map to core key tokens (`Enter`, `Tab`,
  `Backspace`, `Delete`, `Home`/`End`, arrows -> `C-b/f/p/n`); real function
  keys `XKB_KEY_F1`..`XKB_KEY_F24` map to canonical tokens `F1`..`F24`
  (keypad `XKB_KEY_KP_F1`..`KP_F4` alias `F1`..`F4`) without text/plain_text,
  and modifier chords emit `C-F1`..`C-F24`, `A-F1`..`A-F24` and
  `C-A-F1`..`C-A-F24` (init grammar and host profile validation accept
  uppercase `F1`..`F24` with optional `C-`/`A-` prefixes only, rejecting
  lowercase `f8`, `C-f8`, `M-F8`, `F0`, `F08`, `F25`, `C--F8` instead of
  silently aliasing them). The same canonical token drives profile-binding
  dispatch (`profile_binding key="F8" command="shell command in buffer"
  source=key`) and `C-h k` describe-key capture (`describe_key key="F8" ...
  found=1`, or `found=0`/`unbound` for unbound/lowercase F keys) exactly like
  script `key F8`; key logs show `keysym_name=F8 token=F8`. Ctrl chords map
  to `C-a/e/f/b/n/p/d/g/s/x/u/z//`, Meta `>`/`<` to `A->`/`A-<`, Meta `,`/`.`
  to `A-,`/`A-.` (top/bottom of pane), and Meta `/` to `A-/` (completion;
  redo uses `C-x C-r`/`C-x r`); `C-l` recenters
  the point line (no-op in non-editor views); `C-x`
  is a host prefix (`C-x C-s` save, `C-x C-f` open prompt,
  `C-x u` undo, `C-x C-r` redo, `C-x C-c`/`C-x C-z` quit). In editable
  search, search-local keys (printable chars, Backspace,
  Enter, `C-g`/Escape, `C-s`/`C-r`, `C-w` add-word) stay in search; any other
  key/chord/command with a normal binding exits search at the current match
  point and runs normally (forwarded keys do exit+execute in one service apply;
  host-owned actions such as `C-x` prefixes, `A-x`, page scroll/recenter, save/
  quit/tab/window shortcuts send the additive `search-exit` command first and
  log `info host_search action=exit_keep`). Search-local printable input also
  wins over profile bindings on printable keys. Unbound keys (e.g. `A-q`) are
  consumed no-ops that leave search active and do not edit the query; service
  `C-u` is the todo 159 universal-argument prefix and exits search like other
  global prefixes. Escape
  cancels a core prompt or exits; C-g (`C-g`/Escape in the slice) cancels every
  core prompt/overlay; Ctrl+q exits. In service mode user quit/restart/close paths
  route through the safe guard, and when its inline prompt is active those
  keys follow prompt y/n/Esc/C-g/Left/Right/Tab/Enter semantics instead of
  quitting directly. After every core event the host checks
  `slice_quit_requested()` and redraws. **Live modifier/pending-prefix rules**:
  bare modifier presses/releases (Shift/Control/Alt/Meta/Super/CapsLock/
  AltGr/group switches) never consume a pending `C-x`/`C-h`/`C-c` prefix; the
  next real chord combines with it. Alt/Meta accepts XKB `Mod1`
  (`XKB_MOD_NAME_ALT`) and `Mod4`/Meta/Super, lowercases layout-uppercase or
  Shifted letters, and falls back to the key's base level for Alt+letter dead/
  level symbols, so live `C-x A-b` tokenizes `A-b` regardless of a separate
  Alt press event or Shift/Caps Lock. If Ctrl is still held when the second
  chord is pressed (`C-x C-A-b` after `C-x`), the combined sequence is
  normalized to `C-x A-b` (logged as
  `key_normalize from="C-x C-A-b" to="C-x A-b" reason=ctrl_leftover`).
  Composing is bypassed while Ctrl/Alt is active. **Live repeat rules**:
  modifier-only keysyms (`host_modifier_keysym`: Shift/Control/Alt/Meta/
  Super/Hyper/Caps_Lock/Shift_Lock/Num_Lock/Scroll_Lock/ISO_Level3_Shift/
  Mode_switch/group switches) and function keys (`host_function_key_name`:
  F1-F24/keypad PF1-PF4) never arm synthetic repeat; any other press
  repeats only when it produces a token/text or is a navigation/editing key
  (arrows/Home/End/PageUp/PageDown/Backspace/Delete/Enter/Tab). A modifier
  press/release or a key release cancels the held repeat, and repeat ticks
  never fire for a modifier/function key or dispatch an empty token, so
  holding a modifier or F key during a pending prefix cannot spam `repeat=1`
  lines or consume the prefix. Additive key diagnostics:
  `key source=wayland ... shift=... token=... modifier=... pending=...` and
  `key_modifier keysym_name=... state=pressed pending=... preserved=1` on
  modifier presses that preserve a prefix. **Pending key-sequence display**:
  while a root/partial key prefix is unresolved (`C-x`, `C-h`, `C-c`, `A-g`,
  profile multi-key prefix, Dir `s`, or focused processes/top `s`) the top bar appends the pending token
  in clean bare form with no brackets (for example `status: file.txt  L1:1  C-x`
  or `status: Dir .  s`); modifier presses/releases keep it visible. The
  display clears immediately when the next key resolves a binding, cancels
  with `C-g`/Escape/page-scroll/C-l, hits an unbound sequence (normal shrug/
  empty-key path), or when focus/tab/prompt/overlay context changes (service
  focus/entry/prompt snapshot, pointer click/drag/selection, keyboard leave).
  Top-bar precedence: echo/shrug, explicit prompts (including inline/nested
  goto-line and y/n confirm), and special-view overlays (Options/Buffers/
  describe/about/describe-command/man/messages/execute) own the bar and
  suppress the pending token, so a pending prefix never hides required
  prompt/confirm/echo feedback or leaves stale tokens in those statuses.
  Additive logs: existing `info core pending=<seq>` remains, plus
  `info pending_sequence action=show|clear seq="..." context=service|core
  reason=prefix|resolved|cancel|...`; `host_status` text includes the pending
  bracket while shown (including core mode), with `tests/130-pending-status.sh`
  and `test-keys.sh` covering script/live rawkey paths and PPM evidence.
  Todo 159 adds Bred `C-u` universal-argument pending tokens (`C-u`, `C-u C-x`,
  repeated `C-u C-u`, profile prefixes) through the same display/precedence:
  the armed argument is 4 after one `C-u` and multiplies by 4 on consecutive
  `C-u`/`universal argument` commands (16, 64, ...), the next non-universal
  command consumes it, and `Escape`/`C-g`/unbound/context-change/non-picker
  prompt open clears and resets it; `C-u C-x v =` keeps its `vc equal branch`
  path.
  The Man overlay participates in
  global `C-x`/`C-h`/`C-c` prefixes (so `C-x A-b` opens Buffers from Man);
  Options/Buffers/describe route globally through the same `C-x A-b` shortcut
  before local keys. `test-keys.sh` drives the real `handle_key_event` path
  with synthetic evdev keycodes/modifier state (`rawkey` script hook) for
  Dir/editable/Options/Buffers/Man/Code.
- **Pointer/touch**: pointer click in the buffer pane computes a cell,
  clears any active mark/selection and sends `set-point`; press+drag,
  shift-click and double/triple-click perform editable text selection (see
  "Mouse text selection" below); Wayland `BTN_MIDDLE` focuses the pane/view
  under the pointer and pastes PRIMARY selection at the clicked point (see
  "Middle-click PRIMARY paste and selection publication" below) without
  running left-click actions; wheel scrolls the viewport; Ctrl+vertical
  wheel/touchpad zooms in/out through the shared `host_zoom_by` path instead
  of scrolling; top-bar
  controls (restart/minimize/maximize/close left-to-right) and edge resize
  use xdg_toplevel requests / host restart; the frameless window has an
  6-logical-px invisible edge/corner resize band (`host_window_resize_edges_at`)
  that takes precedence over topbar-click, scrollbar, prompt, and content
  handlers while the titlebar window controls still win; corners combine
  `TOP`/`BOTTOM`/`LEFT`/`RIGHT` edges and maximized/fullscreen windows expose
  no resize edges; touch events are still logged
  (real touch verification pending on g). The pointer cursor is loaded lazily
  from the `wayland-cursor` theme at the current output buffer scale once
  seat/compositor/shm are available, creates its own cursor `wl_surface`, and
  selects/caches the cursor image per kind: `pointer`
  (`pointer`/`hand2`/`hand`) over window controls (including restart), Trich
  scrollbar buttons/track/thumb, clickable Dir cells/rows,
  execute overlay result rows inside the active pane, and Options buffer
  rows/details;
  `text` (`xterm`/`ibeam`) over editable service text and core text (outside
  the gutter); `help` (`help`/`question_arrow`/`whats_this`/`left_ptr_help`,
  Bred `[data-hover]` `cursor: help` arrow-with-question-mark) over a Code
  message date timestamp whose tooltip is hoverable; `resize-h`
  (`col-resize`/`sb_h_double_arrow`/`ew-resize`/
  `split_h`, falling back to `pointer`) over vertical split dividers and
  `resize-v` (`row-resize`/`sb_v_double_arrow`/`ns-resize`/`split_v`,
  falling back to `pointer`) over horizontal split dividers, tracked while a
  divider drag is active even outside the divider band; `resize-nwse`
  (`nwse-resize`/`size_fdiag`/`se-resize`/`nw-resize`, falling back through
  horizontal resize names then default) and `resize-nesw`
  (`nesw-resize`/`size_bdiag`/`ne-resize`/`sw-resize`) over the corresponding
  frameless window corners, with `resize-h`/`resize-v` over window
  left/right and top/bottom edges; `left_ptr`/default
  elsewhere including the plain top status bar
  (clicking the top bar outside window controls opens A-x execute through the
  normal pointer path on release, logged as `info topbar_click action=execute
  ...`; holding the left button and dragging past 4 logical px instead calls
  `xdg_toplevel_move` with the press serial, logged as `info control=move ...`,
  and does not open execute).
  Purely visual prompt overlays with no pointer click target keep the default
  arrow. The desired kind is recomputed from current pointer/UI state and
  reapplied on every pointer enter/motion/leave, button/click, wheel/axis
  scroll, keyboard command/redraw/present, service view update, focus/tab/
  pane/layout/modeline/overlay/prompt/theme/zoom/resize/scale change
  (`host_cursor_refresh` after hover/scrollbar updates and from render/service/
  pump paths; a no-change kind emits no repeat log). Pointer leave resets
  logical state and explicitly hides the cursor with the valid enter serial
  (`info host_cursor_reset reason=leave serial=<n> surface=null was_set=<0|1>
  source=apply`), so re-enter re-applies the correct kind. Hit predicates are
  scoped to the actual pane/row/cell: rendered Markdown links use the pane's
  modeline/scroll geometry; Processes pointer only over clickable rows or
  sortable header columns; Dir only over path-header segments/rows/
  mark/chmod/open cells; utility panes in a multi-pane layout no longer mask
  interactive non-utility panes; modeline/area-tab bounds stay clipped.
  Missing action-cursor images (pointer/text/help/resize) fall back to the
  default arrow image, never to the hand pointer; apply logs record
  `source=apply reason=<enter|motion|button|click|redraw|service|scale|...>
  fallback=<0|1> requested=<kind>` and logical state keeps the fallback
  without repeated identical applies. A missing theme/cursor still falls back
  silently to the compositor default without errors.
  The desktop cursor size/theme is resolved lazily once when a cursor is first
  needed (pointer enter/motion, output-scale change after pointer use, or a
  `cursor-probe` script step), never during first-paint/startup or
  `bind_seat_inputs`: env first, `XCURSOR_SIZE`/`XCURSOR_THEME`, then bounded
  reads of common user settings (`~/.config/gtk-3.0/settings.ini`,
  `gtk-4.0/settings.ini`, `xsettingsd/xsettingsd.conf`, KDE `kcminputrc`
  `[Mouse]` and `kdeglobals` `[KDE]`, `~/.Xresources`/`.Xdefaults`/
  `$XDG_CONFIG_HOME/X11/Xresources`), then an optional shell-free
  `gsettings get org.gnome.desktop.interface cursor-size|cursor-theme`
  fallback when a session bus/GNOME-like desktop is present (the child also
  fills in a missing `DBUS_SESSION_BUS_ADDRESS` from `$XDG_RUNTIME_DIR/bus` or
  `/run/user/<uid>/bus` when those sockets exist); the size and theme queries
  are started in parallel and share one 1000 ms deadline, so a slow or wedged
  gsettings costs one bound (~1 s, not two sequential waits) and runs outside
  the startup critical path. Successful gsettings values are cached at
  `$XDG_CACHE_HOME/trich/cursor-config` (or
  `$HOME/.cache/trich/cursor-config`, mode 0600, sanitized/parse-validated);
  if gsettings is slow, hung, or unavailable on a later start, the cache
  supplies the last desktop size/theme (`size_source=cache` /
  `theme_source=cache`) instead of shrinking to the 24 px default. Otherwise
  size 24 and the default theme. Raw env/config values are never logged, only
  their source. Theme
  names are bounded/sanitized and config files are read with a 64 KiB cap.
  An additive `info host_cursor_config ms=<n> size_source=<...>
  theme_source=<...> gsettings_queries=<n>` log records resolution latency and
  how many bounded queries were launched (sources only, no raw values).
  The logical cursor size equals the resolved desktop cursor size at every
  output scale (1/2/3, including after output-scale changes): the theme is
  requested at `size * scale`, and the cursor image is chosen from all theme
  images by largest-dimension closeness to `size * scale` (preferring larger
  on a tie, not blindly `images[0]`). When image dimensions are an exact
  integer multiple of the logical dimensions, `buffer_scale` is that integer
  (for example a 24px-only theme at scale 2 keeps `buffer_scale=1` and logical
  24px; a 48px image at scale 2 uses `buffer_scale=2`). For non-integer
  raster sizes (for example a 16px-only theme at requested 24px, or a 36px
  image at requested 24px) the cursor surface uses `wp_viewporter` to scale
  the source image to the exact logical `size` and proportionally scales the
  hotspot; without viewporter it falls back to the largest integer buffer
  scale that does not make the cursor smaller than requested when possible.
  Buffer scale, viewport destination, image damage, and hotspot stay
  consistent with the output scale.
  Additive `info host_cursor kind=<default|pointer|text|help|resize-h|resize-v> size=<n> scale=<n>
  buffer_scale=<n> image=<W>x<H> logical=<W>x<H> hotspot=<x>,<y>
  size_source=<env|gtk3|gtk4|xsettingsd|kde|kdeglobals|xresources|gsettings|cache|default>
  theme_source=<...> viewport=<0|1>` logs are emitted on cursor apply; the
  `cursor-probe` script hook logs the same fields with `source=probe x=... y=...`
  for headless verification. The cursor surface/theme/viewporter/cache are
  destroyed on cleanup. Headless runs without a seat never load the theme
  unless a `cursor-probe` script step asks for it. In an
  editable buffer, `C-space`
  marks a region and the text between mark and point is drawn with Trich's
  selection background (`blueLight`), including selected newline cells. Dir
  rows are clickable: mark tick toggles that entry's mark without moving the
  row, the mode column opens the chmod prompt for that entry, and
  user/group/size/date/name cells select and open the entry. Pointer hover/drag
  operates Trich-style scrollbars (see below).
  Draggable split dividers are drawn from the service layout (`kind:"split"`
  rects/ratio: `vertical` side-by-side frame divider, `horizontal` stacked
  pane divider) with a small grab band; pressing a divider starts a divider
  drag instead of a pane click/selection/focus or scrollbar drag, motion sends
  bounded coalesced `pane action:"resize"` requests with current `base_seq`
  and live rects/rendering, releasing commits the final ratio (a click without
  motion is consumed as a no-op), and pointer leave/focus loss cancels safely
  with no stray request. Window-edge resize, area tab-bar clicks, overlays
  and scrollbars keep precedence. Additive logs: `info service_split seq=...
  path=... orientation=... x=... y=... cols=... rows=... divider=... ratio=...`
  and `info pane_resize action=start|request|stop|cancel ... source=pointer`.
- **Cleanup**: shm buffers, protocol objects, xkb/font/slice state and temp
  scenario work dirs are freed; the only children the host ever spawns are the
  optional bounded gsettings cursor queries (started in parallel under one
  shared deadline and reaped or killed before resolution returns); cache fallback
  under `$XDG_CACHE_HOME/trich/cursor-config` or `$HOME/.cache/trich/cursor-config`.

## M3-T3 host as a context-service client

`trich-host --socket PATH --token-file TOKEN` is a real client of the Go
context service (D17): it does not link/own a context for that run. Attach order
is Unix socket connect -> `hello` with capability token and role -> `view` ->
`subscribe since_seq` -> render. The host poll loop watches both the Wayland fd
and the service socket fd; mutation `update` events replace the parsed
structured `view` and trigger a redraw. Layout changes send `apply ["resize",
cols, rows]`; keyboard/pointer paths call the same client event helpers as
`--send-*` (`apply ["key",...]`, `["type",...]`, `["command","set-point",off]`,
`["command",...]`), each with `source:"window"`, `actor:"window"` and current
`base_seq`. Structured conflict responses update the view/redraws without
mutating; user-facing window requests retry against the refreshed view and
never silently drop under live Code stream churn (see the input/scroll retry
policy below and `host_window_conflict_fallback`). The host never spawns or
stops the logic service: attach is a lean local socket+JSON exchange (no cold logic spawn in the window path),
and detaching/closing the window leaves the service and context alive.

Headless timing (private headless Weston, `test-headless.sh`, container run):
`stage service_attach` is ~0.6–1.6 ms (socket connect + hello + view +
subscribe, measured after display/fonts/shape), and host `stage ready`
(display+font+attach+first present) is ~1.7–4.9 ms. Cold Go service start to
socket is measured separately in `logic-go`/`agent-cli` socket tests (~4–13 ms
in this container). Warm standby is M3-T4 (Go pool); M3-T5 restore is owned by
the Go service (`--restore-file` + `restore-save`) and measured in
`logic-go/restore-check.mjs`; the host simply attaches and renders the restored
`view` (including `service_external ... reattach=pending|attached|error`).

M3-T6 rendering and routing:

- The client parses the service `layout.root` tree into flat panes with
  rects/view/scroll/viewport/history/focus, and `views` into per-surface entries
  (`kind/surface/title/lines/rows/actions/external/listing`). It never
  synthesizes Code/session/Dir state locally: every label/status/line comes
  from the latest service snapshot; logs include `service_layout`,
  `service_external`, `service_listing`, and `service_surface`. Area/window
  tabs were removed entirely (todo 157; owner UX decision 2026-12-25 "just
  remove tabs entirely ... i always just use the buf ring"): the canonical
  wire layout keeps one implicit single-area layout record internally for
  compatibility (todo 156 decision), and the host tolerates legacy
  `layout.tabs`/`active_tab`/`active_tab_index`/`tab_bar_hidden` snapshots
  without rendering tabs, reserving rows, creating hits, or sending
  `op=tab` requests. Legacy visible-tab-bar snapshots (pane `y=1`, layout rows
  minus one) are normalized by `service-client.c` to full-height no-tab
  geometry so content always starts at content row 0. No area tab bar, tab
  icon/title/close-x, modified save slot, or tab-row geometry exists on any
  surface/palette/scale/windowed/narrow/core layout; navigation is the shared
  buffer ring (`C-x b` Switch to Buffer, `buffers`/`C-x A-b`, `C-x C-b` bury,
  `C-x k` close buffer) plus pane splits/focus/resize/max/close/history.
Panes have no tab strips: each non-Dir, non-Top pane renders its own top modeline strip
  (`HOST_PANE_MODELINE_ROWS=1`, `line_h + HOST_MODELINE_EXTRA_Y` logical px high)
  inside its pane rect, with that pane's own mode icon, save/modified icon slot
  and visible label; the Dir pane's pinned path header uses the same padded
  strip height and text metrics. The row is a uniform `status_bg` fill across
  focused/unfocused panes with no 1px bottom `status_border`/
  `pane_focus_border` strip (todo 165, Bred `.edMl` parity); content has
  logical padding on all four edges (`HOST_MODELINE_PAD_X/Y`: left and right
  insets, smaller 9px mode/save icon slots centered below the focused-pane top
  chrome so the icon clears both top and bottom edges, and modeline
  text/link/busy labels rasterized at regular font size (Bred parity) on the
  normal cell advances with the baseline centered in the taller strip so
  ascenders/descenders clear top/bottom edges and the focus bar); the strip extends over only the blank
  top padding of the first content row, leaving the content row grid
  unchanged. Focus is conveyed by `text_emph` text/icons and the unrelated pane
  top focus bar and interior divider lines remain. Visible
  labels carry only the buffer name/title (plus ` [disk]` when that pane's
  editable buffer is modified on disk); a leading service mode-name prefix
  (`Text`, `Dir`, `Code`, `Rich`, `JavaScript`, ...) is stripped so mode names
  never appear as text (mode metadata stays in `host_modeline` logs/icons).
  Editable panes also right-align their current buffer directory (`~`
  home-shortened, bounded/control-free UTF-8-safe tail truncation, per-pane
  cwd from 106) before a trailing close-x slot; every pane's top line has a
  close `x` visible on the focused/current or hovered pane (hidden on panes
  too narrow for a non-overlapping slot) which invokes normal close-buffer
  semantics for that pane's buffer/view (dirty `close-buffer` prompt,
  host-special built-in close fallback, last-buffer/capability errors; no
  removed tab close path). Dir panes do **not** render a separate modeline row: their
  pinned full-path header row is the Dir modeline equivalent (Dir mode icon,
  full clickable path segments, a compact clear-marks tick icon present only
  while the Dir buffer has marks, and the same right-side close `x`). Top
  panes likewise omit the separate modeline: their procps summary title line
  (`top - ...`) is the top content row and uses the full pane row span. Content
  viewport rows start below that one top line:
  editable/Code/processes/special-view/prompt bands, pane-local scroll
  compensation and damage geometry all inset below it (Dir listing rows start
  immediately below its single header row; y/n/goto bands follow). No-tab geometry is permanent (todo 157,
  generalizing the todo 121 hidden-bar rule): panes always stay at `y=0` with
  full rows and the top pane modeline starts at `content_top`; there is never a
  `y=1` reserved tab row or bar. Blank startup, restored legacy layouts and
  0-tab compatibility normalize to the same layout. Core/no-service renders one
  non-clickable modeline row at `content_top` (no tab bar). The service `view-scroll`/reveal/window row math accounts for the
  per-pane top line through additive `modeline_rows`/`content_rows` viewport
  geometry (raw pane rect `rows`/`viewport.rows` stay unchanged): non-Dir panes
  keep `modeline_rows=1`, `content_rows=rows-modeline_rows` in service metadata
  (the host overrides Top to zero modeline rows so its summary owns the top
  row and full height); Dir panes use
  `modeline_rows=0`, `content_rows=rows` with the fixed path header consuming
  one content row (visible listing body rows `rows-1`) so editable bottom-end
  scroll reaches the final line, Dir scroll/reveal/window math subtracts only
  its header row, processes subtracts its fixed header rows, and split panes
  clamp independently. Host validates both additive shapes and falls back
  deterministically to the Dir top-line geometry when metadata is absent or
  stale; canonical `.state`/`.frame` contracts are unchanged. The global top status line still has no
  save/mode icon slots (no clickable modeline icon): status/echo/prompt/yell/
  execute text starts at the left margin, and a top-bar click outside window
  controls opens A-x.
  Focused editable pane content also carries a small Bred `.bred-head-end`-style
  column indicator overlay `C<col>` at the top-right of the content rect (todo
  167), drawn after pane content/cursor and below prompts/overlays/context
  menu/disk popup/scrollbars. `col` is the cursor's 0-based display/visual
  column from the existing column helpers (todo 169, matching Bred's 0-indexed
  `.bred-head-col`; Bred only initializes an `'C1'` placeholder before its first
  update): flush-left display column 0 shows `C0`, column 1 `C1`, column 10
  `C10`. Tabs expand to 8-cell stops, wide
  glyphs are 2 cells, combining marks 0 cells, and horizontal scroll does not
  subtract from the document column (`C0` initial). Negative display columns
  clamp to 0, and box width/right alignment tracks the formatted `C<col>`
  text width. Hidden for unfocused panes
  and non-editable surfaces (Dir/Code/output/Markdown/processes/special/
  utility), and hidden on narrow/tiny content rects instead of clipping or
  overlapping. The overlay is non-interactive: it never consumes layout rows
  or changes viewport/scroll math, and pointer hits pass through to content.
  It uses `overlay_bg`/`status_bg` fill, `overlay_border` left+bottom accent
  (Bred border-top/right none), and `text_emph` text across all palettes and
  scale. Geometry is exposed in bounded content-free
  `info host_column_indicator ...` logs and hashed into view/scene row
  fingerprints so column/geometry changes dirty the overlay row for
  partial/full redraw parity.
  Layout splits
  follow the service wire schema:
  orientation `horizontal` stacks panes top/bottom (Electron Bred **pane**
  split, horizontal divider); orientation `vertical` puts frames side-by-side
  (Electron Bred **frame** split, vertical divider). Optional additive split
  `ratio` (first-child fraction, default 0.5 omitted when default) is parsed
  into `ServiceSplit` records (`path`/`orientation`/rect/`divider`/`ratio`)
  and used for divider rendering and pointer hit-testing. Status line reports
  active surface kind/session/status or Dir path/entries/cursor.
- Pointer clicks never hit-test an area tab bar (tabs removed; no tab strip
  hit/cursor/hover path): content row 0 belongs directly to the pane top
  modeline/Dir header. Clicking a non-focused non-Dir pane's top line focuses
  it and logs `host_modeline_pointer`; clicking a focused pane's top line is a
  safe no-op. With no tab bar there are no stale tab-coordinate requests and
  no `tab action:"select"/"close"` paths.
  Close-x hit takes precedence over top-line
  focus/no-op and Dir path/clear hits: clicking a pane's close `x` targets that
  pane's buffer/view and sends normal `close-buffer` semantics (logs
  `host_close_buffer phase=close source=pointer action=close ...`; dirty
  editable/Markdown close opens the inline `close-buffer` prompt; host-special
  built-ins use the existing close fallback; narrow panes hide the slot so no
  false hits exist; no removed tab close path exists). On the remaining top
  line, clicking a non-focused non-Dir pane focuses it and logs
  `host_modeline_pointer action=focus pane=... view="..." mode_key=...
  source=pointer` (active click `action=noop`, no set-point/view request); Dir
  header path segments navigate as above, the conditional clear icon sends
  `dir_header_click action=clear-marks` only while marks exist, and blank/icon
  header cells keep `dir_header_click action=none reason=no_segment` plus the
  modeline-equivalent focus/no-op log. Top-line rows and close/clear/path hit
  targets expose the pointer cursor while content rows keep their text/row
  cursor. Below the top line, clicks hit-test pane content rects, focus a
  non-active pane, and send `set-point`/selection only for editable surfaces
  (including editable shell/compile output views; output footers remain
  display-only no-ops). Dir panes
  handle row mark/mode/open clicks (`info dir_click ...`); wheel/PageUp/
  PageDown send `view-scroll` for layout panes (Dir page keys move the point).
  Keyboard input applies to the focused editable surface (including editable
  shell/compile output views); external/listing surfaces reject edits with
  `read_only_view` (shown in logs/responses, service state unchanged).
- `--script` covers focus/tab/pane/history/scroll/open-file/open-dir/dir and
  Code semantic ops including M4-T1 `code-open`/`code-question`, M5-T3
  `attention`/Dir ops/`open-file-new`/`code-answer`/`code-cancel-question`, M6
  `code-new`/`code-question-answer`/`code-question-cancel`/`code-row`/`session`/
  `attention-buffer`, todo 048 `code-mounts open [title...]|list|status|
  cancel|confirm|submit|next|prev|up|down|home|end|pageup|pagedown|toggle
  [idx]|focus title|mounts|list|0|1|toggle`, and top-level external
  `open-file` action logging (`info service_action ...`); `--ppm-step-dir`
  records each presented step.

M5 host cockpit (M5-T3, pure service client):

- Parses additive M5/M6 fields and logs `info service_domain attention=...`,
  `info service_attention ...`, `info service_session ...`, listing
  `revision=... invalidation=... marks=... selection=...`, external
  `question=... question_title=... question_fields=N question_options=N`, plus
  M6 `service_question`/`service_question_field`/`service_question_option`/
  `service_question_list` (id/title/fields key/header/question/description/
  custom/multiple/options value/label/description), external row
  `cursor`/`selection` (`kind:"row"`, `row`, `row_id`, `items`) and row
  `kind`/`cells`/`actions`/`row_id` plus selected-row `service_row` logs,
  `domain.sessions` (`service_switcher`/`service_switcher_item`), attention
  list entries (`service_attention_entry`) while keeping existing M4 log
  lines/fields/order intact; focused Dir row is highlighted. Pending service
  attention is no longer appended as `[attention]` to the echo/status bar:
  the top-bar Attention dot is always present in the leftmost slot, plain
  `text_primary` when nothing is pending and `SYN_ERROR` red while attention
  is pending; clicking it runs `attention next` (same as `A-g n`) while
  pending and opens the Code Overview buffer (`code overview`, `A-g o`;
  legacy alias command `attention show`) when nothing is pending; `A-g n`
  with no pending attention opens Code Overview instead of yelling.
- Host prompt (buffer-owned window UI; prompt state is attached to the owner
  buffer/view ID rather than a pane or the whole window: every pane showing that
  buffer renders the same prompt, edits are shared across panes, splitting the
  same Code buffer opens/shows the prompt in both panes, burying/switching back
  keeps it attached, and `C-x k` closes the owner buffer together with its
  prompt; switching focus away to another pane/buffer, built-in buffer
  (Buffers, Code Sessions, Code Overview/Attention, Options, Messages,
  Describe/About/Test Buf, Man) or another Code buffer's prompt parks the
  active Code prompt/steer by owner view (additive `host_prompt_park`, no
  cancel; keys/globals/scroll in the focused buffer do not clear it), and
  returning silently restores the same kind/text/cursor/session/panel
  (`host_prompt_restore source=parked`), with independent prompts per Code
  buffer and explicit Escape/submit/owner-close clearing parked/draft state;
  pane/history/overview behavior (`C-o`, unbound `history back`/`history forward` commands, `A-g o`) preserve a
  focused Code prompt across the switch instead of cancelling it, and
  `C-x b`/`C-x A-b` Buffers switching parks it so cancelling the switch with
  `C-g` (or `Escape`) restores the same open Code prompt. Opening any nested
  temporary prompt/overlay from a focused Code prompt — `A-x`/`A-x` Execute,
  open-file/open-dir/save-as, session picker, describe-key/command,
  man-query/man-section, workspace-symbol/references, open-recent, shell/compile, VC/Apt
  prompts, spell/goto pickers — parks the Code prompt underneath and
  cancelling that prompt restores it (Execute submit restores too when the
  command stays on the same view; view/file switches keep it parked for
  return); non-prompt global commands keep their focused-prompt cancel
  behavior; ordinary prompts render in the
  top status line with clean visible labels such as `Open directory: ...` —
  no visible `Host prompt [kind]` debug prefix; log-safe `host_status` keeps
  the kind. Inline/nested prompts such as `goto-line` and y/n confirmations
  render in the active pane and are not echoed in the top bar. The y/n confirmations `dir-delete-confirm`, `save-as-overwrite`,
  `save-overwrite`, `revert-buffer`, `close-buffer` and `quit-unsaved`
  rendered inline inside the active pane at the top of its
  content area, shifting the buffer/page content down — never a centered modal
  popup — see "Native y/n inline confirmation prompt" and "Native safe
  quit/restart/close guard"; logs `info host_prompt ...`):
  kinds `open-file` (existing match opens; unmatched
  missing path sends `create:true`), `open-dir` (`replace:true`), `open-recent`,
  `code-prompt`, `code-steer`, `dir-create`,
  `dir-mkdir`, `dir-rename`, `dir-copy`, `dir-delete-confirm`, `dir-filter`,
  `dir-chmod`, `dir-link`, `code-new` (with the container mount checklist
  below when container-backed), `question-answer`. Text-entry prompts are
  real editor-backed buffers (todo 087): each prompt open creates a
  host-owned local slice `SliceCore` editor with the prompt text, freed on
  prompt close/host cleanup, never listed in Buffers or context/canonical
  state and never mutating the focused service/core buffer by itself. Active
  unsent text-entry prompt drafts are synced to the service through the
  host-window-only `window-prompt` op and persisted in the 0600 restore file
  (`window_prompts` keyed by owner view ID) so they rehydrate on window
  attach after `restore-save` + service restart; submit/cancel/close-owner
  clears the persisted draft, drafts are never included in state/view
  snapshots/logs/agent responses, and old restore files without the additive
  field load unchanged; editing keys and commands
  resolve through the shared slice core editor keymap/command dispatcher
  (`slice_key` plus additive edit commands mirrored in Go logic-go
  `editkeys.go`/`editops.go`), not a prompt-specific keymap, so prompts share
  ordinary editable-buffer convenience bindings: UTF-8 self-insert at cursor;
  Left/Right/`C-b`/`C-f`/Home/End/`C-a`/`C-e` and `A-b`/`A-b`/`A-f`/`A-f`
  motions; Backspace/`C-h`/Delete/`C-d`; `A-Backspace`/`A-Delete`/`A-BS` word
  deletion into a bounded in-memory kill ring; `C-space`/`C-@`/`C-@` toggle
  mark/active region; `A-w`/`A-w` copy; region `C-w` cut; `C-k` cut-line with
  kill-ring coalescing; `C-y` yank/paste and `A-y`/`A-y` yank-roll;
  `C-x C-x` mark exchange; `C-x u`/`C-x C-r`/`C-x r`/`C-z`/`C-/`
  undo/redo; `C-q` quoted literal insert (next printable key or space;
  Escape/`C-g` cancels quoting without closing the prompt); `C-x t` transpose
  chars; `A-t` transpose words; `A-c`/`A-l`/`A-u` word case.
  `C-u` is the Bred Prompt2/Ed universal-argument prefix inside prompts too:
  it arms `u = 4` (repeated `C-u` multiplies), logs `host_universal`/pending
  sequence, never clears text, and the next prompt key consumes/resets it.
  Prompt editor keys that accept Bred `u` react to it: `C-f`/`C-b` and arrows
  move `u` characters, `A-f`/`A-b` move `u` words, `C-n`/`C-p` move `u`
  lines, `A-d`/`A-Backspace` delete `u` words as one combined range,
  `C-space` with `u == 4` pops the saved mark, and printable/Space/slash
  self-insert plus `C-q` quoted insert repeat the inserted text `u` times;
  commands Ed ignores `u` stay single-step. Clear a prompt Bred-style with
  `C-a` then `C-k` (the shared line-start/cut-line bindings). Editing commands with no single-line prompt meaning
  (`C-j`/`A-j` newline, `Tab` indent outside file/search completion,
  `C-x Tab`, `C-c ;`, `C-c C-r`) are structured no-ops (no text insertion, no
  backing-buffer mutation, no shortcut/service leak); `C-c C-c` submits an
  editable prompt. Active mark/region cancel precedence: `C-g`/Escape first
  clears an active mark/region and keeps the prompt open; a second
  `C-g`/Escape (or the first with no active mark) cancels the prompt as
  before. `A-w` clears the active visual selection but keeps the inactive
  persistent mark; yank inserts store an inactive mark, so Escape/`C-g`
  cancels immediately unless `C-space` re-activates a region. Prompt-specific
  keys retain precedence over editing: Enter submits; history
  (`Up`/`Down`/`A-p`/`A-n` per kind) recalls before editor motion; the prompt
  editor uses `C-p`/`C-n` for previous/next line point motion (like the
  ordinary editable-buffer keymap) rather than history recall;
  open-file/open-dir Tab completion/cycling and recents,
  execute/describe filter arrows, search `Tab`/`A-c`/`C-c`, dir prompt
  validation/prefill/chmod redaction and code-prompt/code-steer per-session
  history keep their behavior. Pending `C-x`/`C-h`/`C-c` prefixes resolve
  inside editable prompts (`C-x u`, `C-x C-r`, `C-x r`, `C-x C-x`, `C-x t`,
  `C-c ;`, `C-c C-c`, etc.); unbound prefixed chords (`C-x z`, `C-x o`) stay
  in-prompt unbound with no service event, profile bindings are suppressed
  while a prompt is active, and deliberate global prompt-close chords
  documented by 036/099 (`C-h k`/`b`/`u`/`a`/`c`, `C-x C-b`, `C-x C-j`,
  `C-x k`, `C-o`, `A-g l`, etc.) keep their existing pending-prefix routing.
  A single `C-h` still starts the `C-h` pending prefix (036 precedence), while
  a pending `C-h` not completing a global chord acts as backspace before the
  next key. Non-editable surfaces stay distinct: y/n confirmations,
  `open-recent`/goto/code-agent/model pickers,
  session/attention selection overlays and `describe-key` capture are not
  editor-backed and keep their list/confirm/capture semantics. Additive
  `host_prompt_cursor` logs + `[cursor=N]` status when not at end remain the
  UI trace; prompt text stays bounded at the 2047-byte cap without splitting
  UTF-8, and no prompt key sends a service set-point/apply/key/type event
  while the prompt is active (only submit sends its request). `C-y` uses the
  host clipboard precedence: incoming Wayland selection offer first, then the
  internal clipboard/kill-ring mirror, then the transient prompt kill-ring
  fallback (`origin=wayland|kill-ring|internal|prompt-kill-ring|none`);
  incoming text is normalized per prompt kind: single-line prompts
  normalize to one line (CR/LF/TAB/ASCII+C1 controls collapse to a single
  space), while multi-line Code Prompt/Steer and New Code Session
  prompts keep line breaks (LF/CRLF/CR normalize to LF so pasted text grows
  the prompt panel like A-j/C-j newlines; TAB and other ASCII+C1 controls
  still collapse to a single space; invalid UTF-8 bytes become `?`) and
  truncated to the 2047-byte prompt cap without splitting a UTF-8 sequence,
  inserted at the cursor, and logged only as
  `host_prompt_paste kind=... source=key origin=... action=paste ok=...
  bytes=... inserted=... truncated=...` with no content. Prompt
  copy/cut/cut-line/delete-word sync the existing host clipboard mirror
  (bounded 256 KiB store, Wayland publish/fallback, metadata-only
  `info clipboard action=... source=key ok=... bytes=...` logs, no text);
  prompt kill-ring/clipboard text lives only in memory on the transient
  prompt editor/host clipboard mirror and is never persisted to restore,
  profile or window-state files. Enter submits matching service request,
  Escape or `C-g` cancels every
  prompt/overlay consistently (including open-file/open-dir/open-recent,
  save-as, revert-buffer/save-as-overwrite/dir-delete-confirm confirms,
  session-picker, execute, describe-key, question-answer,
  dir prompts, search/man prompts, and pending C-x/C-c
  prefixes) without sending a request, delete confirm
  `y`/Enter or `n`/Esc/`C-g`. `open-file`/`open-dir` prompts additionally show a
  bounded directory-listing suggestion overlay, complete the current path
  segment on Tab (directories get a trailing `/`; multiple matches extend the
  common prefix then cycle with Tab/Down/C-n/Up/C-p), Enter uses the
  selected/first listing row (partial matches open the existing file or descend
  a directory in `open-file`, `open-dir` opens the matched directory), accept
  `~`, `:`, `home:` and `./` as workspace-root forms and normalize submissions
  to service-relative paths, filter partials case-insensitively, omit backup
  (`*~`) entries, hide dotfiles on an empty prompt while showing them after a
  trailing path separator or dot-prefixed partial (matching Electron Bred's
  listing filter), and reject absolute/`..`/`~user`/drive/alien-scheme/symlink
  escapes without completing or submitting. `C-r`/`A-n`/`A-p` cycle bounded
  in-memory session recents (recent files or recent dirs per prompt). `C-x d`/
  `C-x C-d` and A-x command `open directory` open the dir prompt; `open recent`
  opens the recent picker. Additive
  logs: `host_prompt_suggest`, `host_prompt_completion`, `host_prompt_recent`,
  `host_recent` and `host_prompt_result`; logs are bounded/escaped, recents are
  bounded (16), never persisted, and never include secrets/tokens.
- **Code prompt history (Bred separate initial vs chat histories):**
  `code-new`, `code-prompt` and `code-steer` use two bounded (32) newest-first
  global histories across every Code session/buffer, matching Bred's `code`
  (initial prompt) vs `code.chat` (regular prompt/steer) lists instead of one
  merged or per-session list. The New Code Session prompt (`code-new`,
  including while its mount checklist title input is focused) uses the
  **initial** history (`hist=initial`) for placeholder and
  `A-p`/`Up`/`A-n`/`Down` recall, and records its non-empty
  submitted input in initial history (empty with no placeholder and cancel
  add nothing; mounts-list focus keeps Up/Down/C-p/C-n checklist navigation;
  title-input `C-p`/`C-n` move the point by line). Every `code-prompt` and
  `code-steer` call — including the first prompt in a just-created session,
  subagent lanes and existing/restored Code buffers — uses the **chat**
  history (`hist=chat`) for placeholder, recall and submit add; an initial
  prompt sent directly on New Code Session submit is recorded only in initial
  history. Consecutive duplicate of the newest entry is ignored
  (`action=duplicate`). `A-p`/`Up` recalls older, `A-n`/`Down`
  newer (`C-p`/`C-n` move the prompt point by line); the in-progress draft is saved on first older move and restored when
  moving past newest; reopening starts at the newest/draft cursor. When the
  prompt input is empty, a Bred-style dim ghost
  placeholder shows the newest entry from that prompt's selected history
  (initial prompt never shows chat entries and vice versa; hidden while
  typing), logged only as bounded metadata `host_prompt_placeholder active=1
  kind=... present=0|1 len=N`. Bred placeholder submit: Enter on an empty
  Code prompt (`code-new` fresh initial prompt/title, `code-prompt`,
  `code-steer`) submits the visible placeholder as the submitted text
  (copied into prompt text/history dedupe/request and escaped submit log);
  for `code-prompt`/`code-steer`, whitespace-only input still trims to empty
  and rejects with `host_prompt_error ... reason=empty_prompt` (no request,
  prompt stays open, no history add), as does an empty prompt with no
  placeholder; `code-new` whitespace-only or empty with no placeholder keeps
  its existing empty-title default create. Submit records trimmed non-empty text even if the service denies
  the request, then clears the prompt/reset cursor; Escape/`C-g` cancel never
  adds entries or corrupts history. Like Bred's Code Prompt nested buffer,
  cancelling a non-empty `code-prompt`/`code-steer` prompt keeps its text as a
  window-only bounded (16) per-session/per-kind draft; the next prompt for
  that session/kind restores it (Enter after `C-g` shows the typed text), and
  a successful submit clears the draft. Other prompt kinds still discard on
  cancel; active unsent prompts are restored across `restore-save` restarts
  through the host-window draft bridge, while canceled prompt text is never
  restored or logged. Each global
  list persists across host restarts as one
  prompt per line (mode 0600): chat at
  `$XDG_STATE_HOME/trich/code-history` (fallback
  `~/.local/state/trich/code-history`, overridable with `--code-history-file
  PATH` or `TRICH_CODE_HISTORY_FILE`) and initial at
  `$XDG_STATE_HOME/trich/code-initial-history` (fallback
  `~/.local/state/trich/code-initial-history`, overridable with
  `--code-initial-history-file PATH` or `TRICH_CODE_INITIAL_HISTORY_FILE`);
  scripted/headless hosts stay isolated unless a file is explicitly supplied.
  Code history remains in those separate legacy state files (overridable for
  tests/scripts), while every other host prompt history persists per profile
  in `<profile-dir>/hist.json` (version 1 `{"version":1,"histories":{...}}`,
  mode 0600, atomic replace, Bred-style canonical keys `cmd`, `compile`,
  `dir`, `man`, `search files`, `search lines`, `shell`, `top`,
  `vc-log-search`, `apt search`, `commit`;
  arrays newest-first with the existing per-key bounds; unknown/malformed
  entries skipped; Bred exported `{"prompts":[...]}` shape tolerated on load).
  The launcher passes `--history-file <profile-dir>/hist.json`; direct hosts
  accept `--history-file PATH` / `TRICH_HISTORY_FILE`, fall back to
  `$XDG_STATE_HOME/trich/history.json` for interactive runs, and scripted/
  headless hosts stay isolated unless a file is explicitly supplied. History
  is never written into restore/profile/service snapshots; additive metadata
  logs `host_prompt_history kind=... hist=initial|chat
  action=add|duplicate|prev|next|prev_empty|next_empty session=... index=...
  count=...`, `host_prompt_history_file hist=initial|chat action=load|save
  count=... ok=...`, and `host_prompt_history_file hist=store action=load|save
  count=... ok=...` never include entry text, while existing escaped
  `host_prompt`/`host_prompt_cursor` logs remain the UI trace.
  `host_prompt_result kind=code-prompt|code-steer action=submit session=...
  ok=... response_ok=... code=...` records submit outcome without text.
- **Dir listing display:** every Dir pane pins a Trich-style path header as
  its first content row (chrome, never a selectable/markable/windowed listing
  row; listing rows start below it and service viewport rows exclude it): the
  Dir mode folder icon followed by clickable link-color absolute-path
  breadcrumb segments (`listing.header.segments`, owner follow-up 2026-12-24:
  the header shows the canonical absolute filesystem path and every element is
  clickable) separated by dim `/` separators, plus a right-aligned `clear
  marks` link control. Clicking any path segment (root `/`, first absolute
  component like `/tmp`, workspace base, nested/current prefix) sends
  `dir action:"navigate"` for that segment's exact canonical absolute target
  and logs `info dir_header_click action=navigate source=... view=... col=...
  scroll=... segment=N label="..." path="..."` (escaped/bounded path+label)
  before updating title/listing/cursor/history through normal Dir navigation.
  There are no virtual alias paths: paths at or below HOME display `~`/`~/...`
  labels and titles while segment targets stay canonical absolute directories.
  Clicking `clear
  marks` logs `action=clear-marks` and sends `dir action:"clear-marks"`; blank
  header hits log `action=none reason=no_segment`; invalid/oversized/control/
  drive-like segment metadata logs `reason=invalid_path|path_too_long` and
  sends no request. Header clicks never trigger row mark/chmod/open. Narrow
  panes clip path segments before the pinned clear control/right edge;
  horizontal pane scroll (`C-x ,`/`.`, wheel axes) shifts the path area while
  the icon and clear control stay pinned, hit regions share the scrolled
  renderer geometry (`dir_header_geom`/`host_dir_header_hit`/
  `host_dir_header_click_request`), and header path width contributes to pane
  horizontal scroll bounds; scrollbars and row clicks account for the header
  row above listing rows. When the service
  provides entry metadata, focused and inactive Dir panes render Trich-like
  columns instead of the flat `name  kind  size` rows: mark column (`✓` on
  marked rows), 10-char `ls` mode, user, group, right-aligned Bred-style size
  (`dir-size-thou` thousands highlight: `<1000` plain; `1000..999999`
  highlighted thousands group + plain 3-digit remainder; `>=1000000` plain
  millions + padded 3-digit highlighted thousands group + plain 3-digit
  remainder; digits only, no comma separators; unknown `mode==0` plain `?`),
  `Mon DD, HHhMM` UTC date (from mtime), and the name with a trailing `/` on
  directories. The highlight uses the existing `HostPalette.syntax[SYN_KEYWORD]`
  token (Bred `--clr-syntax1`: Solarized cyan `#2aa198` in dark/light; the
  existing modern keyword token `#ff7b72`/`#cf222e` in modern dark/light; no
  palette/theme-engine change). Size segments are drawn in one contiguous
  shaped run, keep fixed-width right alignment/clipping and pane scroll/scale
  paths, and paint over the row fill so selected/marked backgrounds stay
  behind both plain and highlighted digits. Names are colored like Trich
  (cyan dirs, green files, violet symlinks), symlinks show `→ target` with a
  red arrow when broken, selected rows use the pane selection background, and
  marked rows share the fill background. Clicking the mark tick toggles that
  row's mark without advancing;
  clicking the mode field opens chmod for that entry; clicking the other row
  cells selects and opens the entry (`dir open replace:true`). Listings never
  synthesize a `../` parent row; keyboard/actions retain parent navigation
  (`^`, `dir up`, `C-x C-j`, and `back` history). An empty listing shows
  `Empty directory` below the header. The service rows/cells/actions contract
  is unchanged; the host parses additive `listing.entries`/`listing.header`
  metadata and falls back to the old line text if it is absent. Editable panes
  draw Trich's thin active-line underline under the cursor line using the
  same warm orange as the focused current-line gutter number in focused panes
  (`active_line == cursor == gutter_active_fg`) and `active_line_dim` (that
  orange dimmed 40% toward the background) in inactive panes; core panes do
  the same for their single cursor line, and prompt cursors reuse `pal->cursor`. `tests/150-dir-header.sh` covers absolute workspace/root/nested/
  ordinary samples header clicks, row-click geometry below the header, clear-marks
  control, marks/selection/scroll/windowed bounds, no parent row, dark/light
  PPM header link color and redaction; `tests/173-dir-size-highlight.sh`
  covers Bred `dir-size-thou` row size segmentation/highlight boundaries
  (2/4/18/999/1000/1234/12345/999999/1000000/1234567/999999999/1234567890,
  clipped >9-digit width, directories/links/marked/selected rows, unknown
  `mode==0` `?`), all four palette colors, live theme switch redraw,
  partial/full redraw parity, narrow/x-scroll clipping, scale=2, pointer
  size-cell hit and token/secret non-leak; `tests/157-dir-header-absolute.sh`
  covers every absolute element (root `/`, first prefix, workspace base,
  nested/current), exact absolute navigation/history, long-path truncation +
  horizontal-scroll hit-testing, blank no-op and PPM/token checks.
- Service-mode keys (editable views keep core key behavior): `A-g n`
  attention next (`C-x n` is unbound; attention prev is unbound; the `attention prev` command
  remains available via `A-x`/script), `C-x d` and `C-x C-d` open the host `open-dir` path
  prompt (existing validation/suggestions/recents; no direct service request
  before submit; typing `/` and Enter submits the filesystem root path itself
  instead of the first child suggestion, opening `Dir /`), `C-x C-j` (Electron
  Parent alias) opens/reveals Dir for the current editable file's directory
  (or `.` from Code/Dir/other views; absolute listings preserve `/...` and
  clamp at `/` as a safe no-op),
  `C-x 0` close active pane (service `pane close`),
  `C-x 1` maximize active pane (service `pane max`), `C-x 2` horizontal pane
  split (stacked top/bottom, horizontal divider; Electron `split`), `C-o`
  global pane next or horizontal split via the `pane next or split` command
  registry entry (focus next pane when split, else `pane split
  orientation:"horizontal"`; also `A-x`, profile bindings and describe-key),
  `C-x 3`
  vertical frame split (side-by-side frames, vertical divider; native frame
  extension matching Electron Bred frames), `C-x o` runs editable core
  `open line` (inserts/replaces with one newline, point before the break, no
  pane switch; Dir/Code and prompts reject/unbind it deterministically with no
  mutation, while editable output views route it through the same editops
  path; `pane next` remains an unbound A-x/script command), `C-x b`
  Switch to Buffer, Bred `C-x [`/`]` form-feed page backward/forward,
  `C-x h` select-all (`history back`/`history forward` are unbound commands; use the buffer ring `C-x b`/`C-x A-b` for view switching), `C-x v` VC prefix
  (e.g. `C-x v =`/`v`/`L`), `C-x C-f` host open-file prompt when focused view is not
  editable, `C-x j` next Code session, `C-x k` close buffer (Trich parity),
  `C-x l` session picker
  overlay (1-based index, exact id/title; Enter select, Escape cancel), `A-g o`/
  `code overview` (legacy alias command `attention show`) opens/creates the regular
  pane-local Code Overview buffer (surface `attention`, title `Code Overview`,
  modeline, shared ring/Buffers membership; reusable/persistent with
  selection/scroll preserved, `q` buries, Escape/`C-x k` closes the buffer
  record). Removed area-tab keys
  `C-t` (`add tab`), `A-1..A-9` (`switch to tab 1..9`), and `C-x C-p`
  (`previous tab`) are unbound safe no-ops with no service request/mutation;
  describe-key reports them unbound and `A-x`/command lists contain no tab
  commands (`add tab`, `close tab`, `next tab`, `previous tab`, `switch to
  tab N` absent). Focused Dir (Electron Bred
  Dir/View mapping): `n`/`p` (+ Up/Down/`C-n`/`C-p`) move, `Enter` open/select,
  `^` up (the host also accepts `asciicircum` and a dead-circumflex key on a
  Dir surface, mapping both to `^`), `g` refresh, `m` mark current (idempotent),
  `u` unmark current,
  `U` clear marks, `t` toggle marks for all visible rows, `F` native filter
  prompt (preloaded/editable/submit/cancel), `s n` sort name, `s s` sort size,
  `s t` sort time (`s` is a pending prefix, also works from script as `key s` +
  `key n`/`s`/`t`; `s t` always sends service `toggle:true`, and `s n`/`s s`
  send `toggle:true` on a repeated same-field press so repeated sort chords
  flip asc/desc like Electron `sortBy` while switching fields keeps the
  service default; the host preserves the focused view),
  `r` rename, `+` mkdir, `c` copy, `d`/`D` delete-confirm, `T` touch selected
  or marked entries, `M` chmod prompt, `l` link prompt, `e` open/edit selected
  (Markdown source with `editable:true`), `v`/`dir view` view selected
  (Electron Bred `view`: directories navigate, Markdown renders read-only,
  other files open editable through the Enter-style `dir open` with
  `replace:true` and no `editable` flag; binary files — known image/PDF/
  archive/audio/video/font/db extensions or >64 KiB NUL-sampled files like
  the service binary guard — launch the OS opener `xdg-open` with Bred's
  `file://` URL and log `info host_dir_external action=view ok=... source=...`
  instead of sending `dir open`), `o` open selected in other pane/split,
  `Space` scroll down, `Backspace` scroll up. `s h`/`s b` toggle hidden/backup
  entries through service `dir` visibility actions and share the pending `s`
  prefix with `s n`/`s s`/`s t`. Unsupported Electron Dir commands
  (`!` shell command, `w`/`W` browser, `=` equal, `f` show in folder,
  `q` bury) have no service action and are local no-ops (reported gaps); removed
  invented keys (`j`/`k`, `r` refresh, `f` filter, `Space` mark, `c` create,
  `m` mkdir, `R` rename, `C` copy, `x` delete) no longer collide. The `create file`
  command retains the old `T` file-create prompt (no Dir key). Focused Code:
  `j`/`k`/Down/Up scroll, `[`/`]`
  previous/next `code-row` move, `Space` select current row, `Enter`/`Return`/
  `C-m` open a fresh Code prompt entry (`code-prompt`, same editor-backed
  prompt buffer and Bred separate initial/chat persistent Code history as `code prompt`;
  submits the normal `code-prompt` request to the active/selected Code
  session, auto-steering with `delivery:"steer"` while that session is busy; no `code-row activate`/`open-file` on plain Enter; logs
  `info host_code_prompt action=open kind=code-prompt session=... view=...
  source=key result=ok|no_session no_mutation=...` with a bounded Yell/no
  request when no Code session resolves; prompt/overlay/question/y-n precedence
  keeps Enter on the active prompt), explicit selected-row activation remains
  available through the `code row activate` command (unbound default),
  `code-row activate` script/action index, and pointer/action-chip clicks,
  `b`/`p` switch the focused Code session to
  `build`/`planner` via `code-config action:"agent"` (blocked with structured
  `subagent_lane` no-op on subagent lanes), `m`/`code main tab` returns from a
  subagent/subsession lane view to its root Main Code session and on Main
  focuses a child lane (preferring a running lane, then the last opened lane,
  then the last child; no-lane is a structured no-op; its focus request omits
  `base_seq`, so live subagent stream events bumping service seq cannot turn
  the toggle into a stale conflict no-op), Assist session-row and Code Sessions
  browser clicks also omit `base_seq` for the same live-stream reason (their
  targets are revalidated against the current snapshot locally), `most recent agent`
  (unbound default command; profile key `A-g a`) mirrors Bred
  `mostRecentAgents`: the host records main Code buffers in the order they
  were actually looked at (active view changes; subagent lane views map back
  to their parent main buffer and are not separate buffers), seeds
  never-looked open main buffers afterward in open order, cycles that recent
  order preferring one not already visible in a pane, keeps its cycle
  snapshot until manual focus changes, works from non-Code buffers (including
  a host-local ASCII/Describe Key overlay over a Code pane: it switches to
  the target agent and closes the overlay instead of reporting the hidden
  Code buffer's `Only agent` state), and yells `Run an agent first`/`Only
  agent` without mutating focus when none or only the focused agent exists
  (its focus request omits `base_seq` because Trich's Go service has an
  optimistic-concurrency guard Bred's local pane mutation does not; busy Code
  stream events could bump service seq between snapshot and key and turn
  A-g a into a conflict no-op that stayed on the same buffer), `s`/`skip question or stop` skips a pending Code
  question or presses twice within 5s to confirm
  `code-interrupt` for the focused session/lane (first press yells "Again to
  stop agent", second stops that exact session), `y` is Bred's `yes` command:
  a pending Code permission first answers once without switching agent;
  otherwise it mirrors Bred `yn`/`promptBlocked` (open Code prompt yells
  `Close the prompt first`, pending questions/session/startup busy/missing
  model block with the Bred reasons, subagent lanes keep their own agent),
  switches Main to the `build` agent, and submits literal prompt text `yes` to
  the focused Code session (permission rows render compact `[y]es [a]lways`
  key chips and `[Reject]` for the unbound reject action; permission reject
  remains available via its command; coverage `tests/213-code-yes-no.sh`). The
  old `no` command is removed and `N` in a focused Code or Dir buffer opens
  `new code session` instead (lowercase `n` no longer does; in Dir it remains
  `dir next`). A pending Code question renders a Bred-style
  inline block as ordinary scrollable transcript rows before the Code status
  row (with a blank separator row above it so it does not visually merge with
  the previous message; active and settled record blocks scroll with the rest
  of the transcript rather than staying pinned) (`▣ Questions`, each
  field header/question, `○`/`●` single- or multi-select option rows, a
  focused custom input row `> ...`, and `[a]nswer  [s]kip` actions); clicking
  an option toggles selection (single-select clears siblings), clicking the
  custom row focuses a shared editor-backed field (typing, `A-f`/`A-b` and
  `A-f`/`A-b` word motion, `C-a`/`C-e`/`C-b`/`C-f`, `C-k`/`C-w`/`C-y`,
  `A-d`/`A-Backspace`, etc. match other editing fields), key `a` or the Answer
  action/Enter submits the selected option
  values plus custom text through `code-question`
  (`answer:{...}`), and `s`/Escape/`C-g` skip/cancel. Permission pending `a`
  still means allow always first. `q` buries the Code view through the shared
  ring; `command run answer question` keeps the legacy typed `question-answer`
  prompt (single-field plain text/`key=value`, multi-field `key=value;...`,
  `multiple` comma-list, option token resolves value then label, custom
  pass-through; Enter submits `code-question` with `form_id` and answer map),
  and `Esc` cancels a pending question/prompt. Cancelled/skipped/answered
  questions remain as disabled transcript record blocks with a status header
  (`▣ Questions (cancelled)` / `(skipped)` / `(answered)`) matching Bred and
  sit at their settlement position in the transcript like any other message,
  so later messages appear below them and scrolling is normal. Coverage:
  `tests/232-code-question-ui.sh`, `tests/233-code-question-record.sh`. Pointer click on a Dir row selects it (`dir select`).
  Pointer click on a Code transcript row uses the same pane geometry as render
  (margin/scale, tab/title row offset, `first_line`, horizontal scroll,
  windowed/legacy lines), focuses the pane if needed, and selects the clicked
  `ServiceRow` via `code-row select` (`row_id` when present, else global
  index), logging `code_pointer action=select source=pointer ...`. Pointer
  mouse model: single click on an unselected row selects it; clicking the
  already-selected row again, double-clicking a row (select then activate
  once), or clicking a rendered inline action chip activates; the second press
  of a double-click after an activation is consumed as a bounded no-op
  (`reason=double_click_consumed`) so it never double-fires. Selected Code
  rows do not paint a per-row background highlight; selection still drives the
  action chips, row metadata, keyboard/pointer activation and exact-line/focus
  actions. The selected row renders deterministic bracketed action chips
  (`[Allow once] [Always allow]
  [Reject]`, `[Skip]`, `[Open <file> at line N]`, `[Focus session]`) after its
  text; clicking a chip activates that exact action. All row actions are
  preserved in the host struct: open-file/focus chips use additive `code-row
  activate` `action_index` (exact line/col or focus path), permission chips
  send the same `code-permission` request as `y`/`a`/`n`
  (`once`/`always`/`reject`), question `Skip` sends `code-question` cancel
  (answer actions open the existing question prompt), and unknown/new action
  ops log `action=noop reason=unknown_action no_mutation=1` without sending a
  request. Header/area-tab-bar blank, blank space, and no-row/offscreen clicks are
  consumed with no mutation; the pointer cursor is the hand only over Code
  rows that have clickable actions/chips (and rendered action chips), the
  clickable assistant metadata model label, and the clickable centered
  under-bar status model label, the help arrow only over the hoverable date
  timestamp span (tooltip), and default over ordinary transcript text, user-meta
  agent text, non-model status text, header and blank areas.
  Clicking either the assistant metadata model+variant label or the centered
  under-bar status-row model+variant label opens the session's
  provider->model->variant picker (targeting the clicked view/session) before
  row selection/actions; subagent-lane labels remain non-clickable, and status
  retry rows (which render retry text instead of the model) expose no model
  target. Keyboard
  Code row navigation/
  select/version/question/permission keys are unchanged; plain `Enter` opens
  the fresh Code prompt entry instead of activating the selected row. Coverage: `tests/112-code-click-rows.sh` (legacy + `--windowed-view`, PPM,
  cursor probes, permission/question/open-file/focus/unknown-action and
  token/path non-leak), `tests/203-code-tooltip-meta.sh` (no selected-row bg,
  0.9x metadata date/model font, date-span-only bottom overlay date tooltip)
  and `tests/204-code-busy-wave.sh` (Code busy status strip draws the real 🌊
  emoji, color emoji when installed / theme-blue monochrome or primary glyph
  fallback otherwise) and
  `tests/205-code-hscroll-message-anchor.sh` (Code transcript content rows,
  including wrapped messages, tool heads and long output, scroll together as
  one pane-wide buffer while metadata/status rows stay anchored; selection/copy
  stays intact) and
  `tests/206-code-tool-details.sh` (tool arrow/first-word emphasis pixels and
  arrow/word click collapse/reopen detail rows) and
  `tests/156-code-enter-prompt.sh` (Enter/Return/C-m
  prompt entry, precedence, offscreen/no-row/no-session/subagent/read-only,
  history parity, command row activation, PPM/log/token non-leak).

Service panes run to the window edges left and right with no global side pad.
Code buffers add their own 8px horizontal pane pad on both sides (and before
the vertical scrollbar) so editable buffers stay flush while Code content and
right-aligned role borders keep symmetric breathing room. Code transcript
layout uses Bred-like spacing: message boxes start 2px inside the Code pad,
the left/right role accent border is 3px (was 2px), and all Code text starts
at the shared 21px logical inset (Code pad 8 + box inset 2 + border 3 + inner
pad 8) so left-aligned agent/tool/meta text has clear padding; user message
and user-meta rows align their text right edge to the mirrored inner/outer
insets inside the pane pad and 3px right role border. User, assistant and
reasoning message background highlights wrap their content width like Bred
message boxes (multiline blocks use the widest line; a short message gets a
compact fill instead of a full-pane bar, making adjacent messages easier to
tell apart). Regular user/assistant/reasoning message text wraps inside that
box at the pane width (service-side wrap width = pane cols - 5; wrapped
continuation rows keep the same colour, box width and scroll/selection row
model), so long agent responses no longer clip at the pane edge. Code
transcript content rows - message boxes/text, wrapped prose, code/tool blocks,
disclosure rows, shell command summaries and long tool output - scroll
together as one pane-wide horizontal buffer (message boxes and backgrounds
move with their text; leading content clips at the fixed Code pane pad), while
metadata/status rows stay anchored to the pane. Tables wrap everything to the
pane content width; fenced code blocks keep single intact lines and contribute
to the pane-wide scroll width. Switching a pane to a different view resets
pane scroll X/Y instead of leaking the previous buffer's offset (for example
a long source line's horizontal scroll into Code). Code transcripts
also stay pinned at the bottom while already there: live output growth and pane
width/rewrap changes keep a pinned pane at the new transcript end, scrolling up
unpins and preserves the reading position as more rows arrive, reaching the end
re-pins, and submitting a prompt/steer jumps every pane showing that Code view
to the end and keeps following the reply. Toggling a tool/instructions/compaction
disclosure via `code-row action:"toggle-details"` expands or collapses rows
without following the transcript end: panes showing that view keep their
current scroll offset even when collapsing shortens the transcript past it
(temporary blank rows remain below the end until the reader scrolls up, which
resumes smoothly to the new end), and unpin follow-bottom until the reader
scrolls back to the end or sends a prompt/steer, so the toggled row stays put
instead of jumping to the new end.
A newly shown Code view starts pinned
at the end; split panes duplicate the Code view with the transcript rows intact
and pinned at the end, while an unpinned source pane keeps its reading position
independent of the new pane. Restored panes preserve their saved scroll while
external history reattach is pending and seed the pin from the saved position
once the real transcript rows arrive, so a reader who was scrolled up stays
there. Code tool rows
use Bred's end marks instead of a bracketed status word (`[completed]`): ` ✔`
after completed/done calls, ` ✘` on error/failed calls (or a part carrying an
error), and no mark while pending/running, matching Bred's
`toolMark`/`toolMarkSpan` suffix at the end of the tool label. Subagent calls
render Bred's `Task: <description> (<agent> agent) <lane mark>` line in the
parent transcript (running `◌`, done `✔`, error `✘`, stopped `▪`, updated in
place from the child lane status), and the child lane seeds its first user
message from the subagent tool's `prompt` input when the server has not sent a
separate user message. Tool name lookup is preserved from
`session.tool.called` through later `progress`/`success`/`failed` events even
when those events omit `name`, so live tool lines keep their leading tool word. Tool rows no
longer begin with the literal `Tool ` prefix: the host draws Bred's disclosure
arrow at the line start (`▾` open, `▸` closed, `➔` when there are no details),
emphasises the leading tool word/phrase (`leadingWord`: up to a stated colon
phrase or the first word) in `text_emph`, and makes both the arrow and leading
word clickable to toggle the call's diff/output/error detail rows via service
`code-row action:"toggle-details"` (both arrow and leading word show the hand
pointer cursor); details default open in full thinking mode
and closed in mid mode, with explicit toggles persisting like Bred's
`code-details-open`/`code-closed`. Folded `📜 instructions updated` notes use
the same disclosure arrow and hand-cursor handle on their leading
`📜 instructions updated` phrase: the summary lists up to five changed files
and stays anchored, while expanding shows the clipped update blurb as wrapped
detail rows at pane width (summary and details never drive horizontal
scrolling; details default folded and toggle via service
`code-row action:"toggle-details"`). Code compaction notes use Bred's `🗜️`
clamp marker and the same default-closed disclosure arrow/handle; started and
ended phases update one replaceable row (`🗜️ compacting the context` →
`🗜️ context compacted`), and the clipped generated summary or failure error
expands as wrapped detail rows at pane width. Thinking mode (`mid`/`full`/`zen`) is
per Code buffer, like Bred's buffer vars: toggling one Code view leaves other
Code buffers on their own mode (splits of the same view share it). The mode is
persisted per view in the service/restore file and survives both a fresh host
attaching to a live service and a full service restart; a new host seeds its
per-buffer cache from the service view rather than resetting Code buffers to
`mid`. Provider retries render as one replaceable status line
`🔁 retry N: <reason>` (cleared by real transcript work/idle) instead of
permanent `retry attempt N` transcript rows; after a host network change the
service marks container-backed views stale and shows a hint until the next
prompt or `code interrupt` restarts the container with the current resolver
(`C-x i` is unbound; use context-menu `Interrupt`, `A-x code interrupt`, or
double-`s` stop). Tool rows anchor their arrow/handle like
message rows while output rows still scroll horizontally. Agent names show
Bred's Unicode `⚡` (`Util.iconAgent()`, U+26A1, 1 monospace advance) beside
the Code modeline agent control, user-message agent/date footer and
agent/model picker headers (`⚡ Code agent`, `⚡ Code model...`); the modeline
agent control reserves that one-cell glyph advance (not the vector `icon_size`
slot) so the bolt sits beside its agent label rather than the docker link. Code message
metadata rows (`user-meta`, `text-meta`, `reasoning-meta`: the date/model
footer lines) render at 0.9x the buffer font like Bred (unit helpers
`host_code_meta_font_scale`/`host_code_meta_font_px`); the user-meta footer
uses `⚡<agent>  <date>`. A prompt submitted while a per-buffer container
session is still pending renders immediately as a pending user message
(`pending-prompt`/`pending-prompt:meta`) alongside the busy status; a pending
steer/queued inbox prompt also renders as a
normal right-aligned user message with the user-meta date line prefixed by
Bred-style hourglass `⏳` before `⚡<agent>  <date>` (service row `pending`
flag; no literal `Queued:` text prefix); delivery swaps it into the real user
part row with the same timestamp and removes the hourglass. Bred's `--clr-nb3` accent (palette error/red) colours the
Code modeline agent name (`⚡<agent>`), the assistant metadata-row model name
and the under-bar status model name so build/plan and model identifiers stand
out, while dates keep their role accent and the status OK/busy glyph its
status colour. Agent/model/variant picker selection uses the row fill plus
`text_emph` colour without a `"> "` row prefix; Assist active Code
subagent/subsession lane rows emphasise the leading `@agent`/`Main` name and
state mark in the focused-pane blue (`pane_focus_border`) while keeping the
description in `text_primary`, with no `"> "` row prefix. The Code under-bar
status/model row keeps normal
buffer size and adds Bred's right-aligned token/context strip (`T:<tokens>`,
`T:<tokens> <pct>%` once step usage and the model limit are both known; no
`0%` placeholder is shown before usage is restored/reported) from additive
`external.last_tokens`/`external.context_limit`; live HTTP adapters publish
their model catalog limits at start (`adapter.model_limits`), so the context %
appears next to the token count without opening the model picker; service
`session.step.ended`
session tokens sum input+output+reasoning+cache read/write (zero totals do
not clear), and model context limits come from the adapter catalog
`limit.context` (`context_limit`, fixture defaults 128000/200000), exposed as
`info host_code_tokens view=... session=... tokens=... context_limit=...
text="..."`. The Status row also draws Bred's OpenCode package version
(`HOST_OPENCODE_VERSION` = `2.4.4`, matching
`docker/opencode/opencode-version.json`) in plain `text_primary` just left of the
token strip with a 0.5rem right gap, like `.code-under-version`; it is ordinary
selectable host text and hides cleanly if the pane is too narrow. Hovering a Code message
date shows a Bred-style bottom-left overlay tooltip (status/fill background,
1px text-colour border on all sides, 8px logical padding, full `core.fontSize`
text) with the full local `YYYY-MM-DD HH:MM:SS` date instead of expanding the
date inline; leaving hides it and restores the exact frame. Only the timestamp
text span itself is hoverable (`user-meta` date after `⚡<agent>`, or `text-meta`/
`reasoning-meta` date before the model name), not the whole metadata row,
agent text, or the model name for the date tooltip; while over that date span
the pointer becomes the help arrow cursor (Bred `cursor: help`). Separately,
the assistant metadata model+variant label and the centered under-bar status
model label are clickable like Bred `data-run="set code model"`: hover uses the
hand pointer and a `set code model` command overlay, and a click opens the
existing provider->model->variant picker for the clicked Code session before
row selection, without changing prompt state; submit switches that session
and cancel leaves it untouched. Only metadata rows and the status model span
are hit-tested for the label, so ordinary transcript/tool/status text never
opens the picker. User-meta and reasoning-meta rows, retry status rows, and
subagent-lane labels stay non-clickable. The status model stays interactive
while the Code session is busy (the glyph at the left changes, not the
centered model label). Coverage: `tests/248-code-msg-model-click.sh` and
`tests/265-code-status-model-click.sh`.
The Code busy status strip now draws
the real 🌊 emoji (U+1F30A, 2 cells) at the left instead of the old procedural
two-line wave symbol: color emoji fonts render it in color through the
missing-glyph font fallback, while monochrome symbol fallbacks use the theme
blue syntax/type accent (`SYN_TYPE`, e.g. Solarized `#268bd2`, modern-dark
`#56d4dd`); the primary `.notdef` fallback (when no emoji/symbol font covers
U+1F30A) is also tinted with that accent. A first prompt queued on a pending
container placeholder marks the placeholder
`status:"busy"`/`prompt_active:true`/`prompt_last` immediately, so the Code
under-bar shows the wave instead of idle `OK` until the session attaches.
Additive
change-only logs: `info host_tooltip visible=1|0 kind=date|command text="..." x=...
y=... w=... h=... text_x=... text_y=... text_w=... text_h=... border=...
pad=... font_px=... scale=... source=hover`; tooltip visibility/text/geometry
is included in scene row hashes (a side flip logs a fresh geometry line because
the change check also compares `x0`/`x1`). The overlay is bottom-left anchored
like Bred, but flips the same bottom-anchored box flush to the right edge of
the hovered frame/pane (the service pane containing the pointer, computed
from the same cell-grid rect as drawing; top-bar/status controls outside any
pane fall back to the window edge) when the pointer is within 16 logical px of
the bottom-left candidate rect (inside its x/y bounds expanded by that
margin), so hovering bottom-left controls or under-bar labels leaves the
bottom-left area uncovered without spilling past the pane into another frame;
moving away along the same target flips it back, and pointer motion while the
same tooltip stays visible requests a redraw when the rect changes. The same overlay is also the
Bred-style hover command hint over any host-hittable clickable command target
(`kind=command`): canonical names (`open link`, `close buffer`, `open externally`,
`mark`, `chmod`, `toggle option`, `set code model`, ...) with display arguments
for links/paths in the drawn overlay while the additive log keeps only the safe
base command name (no path/URL/token); hover precedence mirrors pointer
hit-testing across window/top-bar controls, modeline close/dir/Code controls,
Dir header/rows, Code links/model/action chips/question rows, Markdown links,
processes/apt rows, Assist/VC/Man/About/Test Buf controls, Options/Buffers/
Code Sessions/Attention/Search/execute/context-menu entries and prompts, while
drag handles, splitters, scrollbars and non-clickable text show no tooltip.
`tests/203-code-tooltip-meta.sh` covers the

bottom overlay pixels/log/geometry, date hover, clickable model command hover,
near-bottom-left right-anchoring and same-target side-flip redraw (203d),
non-clickable text hide, help cursor on date spans with default cursor on
model/text rows, nb3 modeline agent/status/meta model colours, compact
content-sized user/assistant highlights, long-response wrapping into multiple
boxed rows, token/context strip values, inline-date frame preservation, hover
off restoration, action-less selection PPM equality, visual selection survival
across service view updates, 0.9x meta glyph width, partial/full parity and
token non-leak. `tests/259-hover-command.sh` covers the generalized command
overlay (modeline dir `open link: <path>` with redacted log, `close buffer`,
`close window`, hide/frame restore, partial/full parity, path/token non-leak).
`tests/204-code-busy-wave.sh` covers the 🌊 busy status emoji in dark and
modern-dark palettes, accepting color emoji when a color fallback font is
loaded and the theme-blue accent path in minimal font environments.

D19 boundary: this host renders and routes service surfaces but is not the
oracle for text editing (Electron Bred remains the text-editing oracle) or for
Code UX (opencode API/DB/events; `ext/code`/`test/code-events.mjs`/
`test/fake-oc.mjs` references) or Dir (filesystem truth; Electron Dir UX is a
reference, not bug-for-bug parity).

`test-headless.sh` section 3 proves under headless Weston:

1. Host attaches to an already-running context socket (opened/edited by agent
   CLI over the same socket) and renders `view` to PPM/ink; logs
   `service_attach`/`service_view`/`service_text`, sends semantic resize event,
   and exits/detaches leaving the service alive.
2. Wrong token host exits 2 with structured `auth_failed`; service stays alive.
3. Headless agent socket edit/save works with no window; a live-attached host
   receives the `audit_source=agent` update event, renders updated text/PPM and
   detaches on `--exit-on-external-update`.
4. A new host attaches after both windows are gone and renders the current
   agent-edited view; window input events (`--send-text`, `--send-point`,
   `--send-quit`) update the service/rendered view via `source:"window"` events
   and host close after `quit` event leaves the context alive.
5. Read-only agent/host cannot edit (`capability_denied`); edit agent cannot
   `lifecycle`/`quit`/`inject shell`; stale `base_seq` conflict returns
   structured `conflict` and changes neither context state nor workspace;
   command role `lifecycle status` + explicit quit shuts the service cleanly
   and removes socket/token; token never appears in logs/snapshots/workspace.

`test-headless.sh` section 4 (M3-T6) proves under headless Weston with a
`--opencode-fixture` context socket:

1. Attach renders the fixture Code main session + subagent lane as tabs in
   pane-0 (`service_layout`/`service_external`), with prompt/permission state,
   and logs `service_external` after focus/tab/split changes. Script: focus
   subagent/main, `open-file parser.go 4 2`, edit/search via `C-s`/`type`/
   `Enter`, `save`, `pane split vertical ses_main`, `focus parser.go`,
   `tab next`, return to `ses_main`, `code-steer`, `code-permission`. Verifies
   workspace file bytes, pane count/rect split, permission cleared, PPM ink at
   file and split steps plus changed PPM/frames.
2. A second host script attaches to the same context and opens Dir `.`:
   move/select/enter `sub`, up/back/up, sort size/name, select `parser.go`,
   `dir open current`, edit/save `HOSTDIR`, `focus .`, `dir refresh`. Verifies
   `service_listing` path/entries/lines/cursor metadata and saved bytes.
3. Between host runs, files are created/deleted externally; a third script
   focuses Dir and refreshes, proving `service_listing` renders the updated
   entries (4 vs 3) and the PPM changes.
4. Host detach leaves the service/context alive; token never appears in
   output/logs/workspace; command role lifecycle status reports the fixture
   adapter and explicit quit cleans socket/token.

`test-headless.sh` section 5 (M3-T5) proves under headless Weston:

1. A fixture context socket with `--restore-file` builds a split layout with
   Code main+subagent views and an editable `parser.go` buffer (open-file at
   line/col, pane split, focus/history), then command-role `restore-save` writes
   a `0600` restore file; `quit` cleans socket/token while the restore file and
   fixture session refs remain.
2. The service restarts with the same `--restore-file` + fixture and
   `--opencode-reattach-delay 500`. A host attaches immediately and renders the
   restored split layout/panes/rects, `Code: Fix parser` focus, editable buffer
   `parser.go` with restored point, and `reattach=pending` for `ses_main`/
   `ses_sub`, with PPM ink; host detach leaves the service alive.
3. After the async delay the Code/subagent views report
   `reattach=attached` (`busy`/`done`); a host script `focus ses_main`,
   `code-steer`, `open-file parser.go`, edit/search/save, return to Code works
   (`response_ok=1`, workspace bytes and PPM steps verified). Token/restore/log
   leak checks pass and command-role quit cleans up.

## Headless Weston test and deterministic scenario mode

```sh
make check
# or: ./test-headless.sh
```

The script creates a private `$XDG_RUNTIME_DIR`, starts
`weston --backend=headless-backend.so --socket=wayland-test --use-pixman
--no-config --idle-time=0 --width=1024 --height=640` in its own session (`setsid`), waits for
the socket, then runs under `WAYLAND_DISPLAY=wayland-test`:

1. **Legacy frame**: `./trich-host --exit-after-ready --ppm frame.ppm`
   verifies exit 0, stage lines (`libs_loaded`, `display_connect`, `fontconfig`,
   `freetype`, `shape`, `core_ready`, `window_configure`, `buffer_surface`,
   `first_present`, `ready`), `info core buffer=*scratch*`, shaped glyph count
   > 0, total `ink_pixels` > 0 and `buffer_ink_pixels` > 0, P6 PPM 800x200
   (480015 bytes) with non-background pixels in the buffer region, and
   `app_id=trich`.
2. **`open-edit-save`** (from `../scenarios/open-edit-save.scn`): runs through
   host+core from the scenario working directory with `--state/--frame/--trace`,
   `--ppm`, 800x320.
   Host presents a real frame after every scenario event (`present_sync` waits
   for the compositor frame callback); verifies `PASS`, stage/`scenario`
   timings, every rendered frame's `buffer_ink_pixels` (final 478, PPM buffer
   region 511 non-background pixels), saved workspace `a.txt` ==
   `alpha\nbeta\n`, canonical state `modified 0` / expected text, PPM 800x320
   (768015 bytes), and `contracts/trich-contract.mjs check` on
   `.state/.frame/.trace`.
3. **`search-forward`** (`./search-forward.scn`): open multi-line fixture,
   `C-s`, type `three`; verifies `PASS`, final rendered buffer ink (726, PPM
   region 755), unchanged fixture file, state prompt `(kind "search")
   (text "three") (active 1)`, point 13, rendered cursor on line 2, contracts
   validator clean, PPM 800x320.

Then it kills the weston process group, waits, and removes the temp dir. No
live weston or child processes remain. `make check` includes the legacy run,
both standalone C-slice scenarios, the M3-T3 client integration section, the
M3-T6 unified Code/file/Dir section, M3-T5 restore, and M5 cockpit sections
(attention/diff/quick actions/host prompts/keymap, Dir file ops/marks/reveal,
Dir keys/prompts, live watcher `--dir-watch-interval 50` create/delete without
explicit refresh with PPM evidence), host Dir service ops (hidden/backups,
chmod/link/touch, script hooks, PPM/token/mode redaction); the C-slice scenarios/contracts remain
the fallback/reference and are unchanged. Startup timings are reported
separately (host `service_attach`/`ready` stages vs cold service start). The
focused startup-latency section runs five `--exit-after-ready` frames, asserts
the startup stage set, checks the median `stage ready` latency guard and asserts
no cursor config/gsettings resolution happens on the first-frame path, then
runs a delayed `gsettings` cursor probe and checks both size/theme queries were
launched in parallel (`host_cursor_config ... gsettings_queries=2`, elapsed
guard) without leaking raw values. Headless measurements in this container
(2026-12-21): `stage ready` median ~11–14 ms; delayed 200 ms fake gsettings
resolves both values in ~207 ms (sequential would be ~400 ms).

**What is compared to the oracle**: the host emits the same canonical
`.state`/`.trace` (and minimal contract `.frame` grid) as `trich-slice`, and the
scenario `expect` blocks plus `contracts/trich-contract.mjs check` validate
them; `open-edit-save` state/file/echo semantics match the recorded oracle
fields checked by `slice/oracle-bridge.mjs`. The host's own rendered pixels
(real shaped glyph rasterization + cursor/top bar/status, `buffer_ink_pixels`
and PPM) are kept clearly separate from the contract `.frame` grid; full
Electron `frameText`/layout details, other startup buffers, and real-seat
event delivery remain out of scope for this slice.

### Measured stages (headless Weston, scale 1, 2026-12-19, after M1-T7)

`--exit-after-ready`, `CLOCK_MONOTONIC` from `main()` entry; stage lines on
stderr. Container host load varies; first runs after Weston starts are slower.
After the render micro-optimization and extra diagnostic marks, typical runs
show `registry_roundtrip` ~0.3–1 ms, `configure_roundtrip` ~0.2–1 ms,
`fontconfig` delta <0.1 ms (`font_source=direct`), `window_configure` <0.01 ms,
`present_submit` ~1.8–4 ms, `first_present` roundtrip <0.4 ms, and cumulative
`ready` ~3–8 ms (one check legacy run measured 10.2 ms with a slower first
present). `make check` 5/5 runs PASS. Pre-M1-T7 headless ready was ~19.3 ms
with fontconfig ~15 ms; rendered ink/contracts are unchanged.

Representative default output (`info` lines on stdout):

```
info font_file=/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf font_source=direct
info core buffer=*scratch* point=0 cols=80 rows=24
info viewport cols=81 rows=8 scale=1 cell=9.64 line_h=24 content_top=24 status_top=200
info surface=800x200 scale=1 buffer=800x200 ink_pixels=3137 ink_bbox=9,10..334,195 buffer_ink_pixels=1427 buffer_ink_bbox=9,31..334,45 rows=8 cols=81 cursor_col=0 cursor_line=0 scroll=0
```

Rendered output/ink is unchanged by the startup changes; custom `--font`
families still resolve through fontconfig and print `font_source=fontconfig`.

## Output scale verification (headless weston `--scale=2`)

Same private runtime dir setup with `weston --scale=2`:
`info output_scale old=1 new=2`, `info display connected ... scale=2`, text
shaped at `size_px=16 scale=2` (`hb_scale=2048`), `info viewport ... scale=2
cell=19.27 line_h=37` (cell/line metrics doubled), surface buffer 1600x400
(`buffer_ink_pixels=4887`) and PPM `P6 1600 400` (1920016 bytes). This
exercises output scale ->
`wl_surface.set_buffer_scale(2)` -> scaled buffer/font/buffer-row layout.

## Implementation notes

- Frameless `xdg_toplevel`: no server decorations; custom top bar (logical 28 px)
  drawn with restart/minimize/maximize/close controls (left-to-right: restart,
  minimize, maximize, close). Clicking the top bar outside the window controls
  opens the A-x execute palette. An invisible 6-logical-px edge/corner band
  takes resize precedence over topbar/scrollbar/prompt/content handlers (window
  controls still win) and passes the pointer button-press serial to
  `xdg_toplevel.resize`; minimize/maximize/close call the matching requests;
  restart exits the host with code 7; `xdg_toplevel.close` exits. `0x0`
  configure uses the preferred/current size;
  nonzero configure resizes and reallocates shm buffers.
- Surface: double-buffered `wl_shm` `XRGB8888` (falls back to ARGB8888) via
  `memfd_create`, `wl_buffer.release` clears busy, and `wl_surface.frame`
  callbacks gate redraws. `wl_surface.damage_buffer` is used when compositor
  version >= 4, else `wl_surface.damage`.
- Startup ordering (M1-T7): `init_display` does two registry roundtrips; the
  frameless `xdg_surface`/`xdg_toplevel` is created and committed before the
  second roundtrip so its configure arrives with the output-scale/seat/shm
  events (window_configure delta ~0.01 ms headless / <0.1 ms on g). The default
  `DejaVu Sans Mono` resolves directly to the installed font file
  (`font_source=direct`), skipping `FcInitLoadConfigAndFonts`; other families
  still use fontconfig. Diagnostic sub-stage marks `registry_roundtrip`,
  `configure_roundtrip`, and `present_submit` split display roundtrip and
  render/commit time; `pick_buffer` waits for any free buffer (the displayed
  buffer can stay busy until the next commit) instead of deadlocking on both.
- Keyboard: `wl_keyboard.keymap` fd (`MAP_PRIVATE`) -> `xkb_keymap_new_from_string`
  -> `xkb_state`; modifiers via `xkb_state_update_mask`; compose/dead keys via
  `xkb_compose_table_new_from_locale` + `xkb_compose_state`; client-side key
  repeat from `wl_keyboard.repeat_info` for printable/navigation keys only
  (modifiers and no-token/no-op presses never arm repeat and cancel an
  existing repeat); logs keycode, keysym name, UTF-8 text, state,
  repeat/composing/ctrl/alt. Pointer/keyboard/touch objects and the
  data device are bound lazily in `bind_seat_inputs` after `stage ready` for
  interactive mode, keeping keymap transfer/compile, compose table load and
  selection offers off the first-paint path (they still work identically once
  the event loop starts). Later `wl_seat.capabilities` changes release/destroy
  removed pointer/keyboard/touch objects (`_release` for seat v>=3, `_destroy`
  otherwise) and re-bind newly available ones, so input keeps working after
  compositor seat transitions instead of leaving stale inert objects; the
  capability transition logic is unit-tested in `test_seat_caps_transition`.
- Clipboard/primary: binds `wl_data_device_manager`, creates a non-blocking
  `wl_data_device` when a seat exists, listens for incoming CLIPBOARD offers
  (logs mime types; bounded pipe reads never dispatch/block the event loop),
  and publishes the editable clipboard mirror via `wl_data_source`. It also
  binds `zwp_primary_selection_device_manager_v1` (`primary-selection-unstable-v1.xml`
  generated into `build/primary-selection-protocol.c`/header with Makefile
  deps) when the compositor advertises it, creates a seat-bound
  `zwp_primary_selection_device_v1`, tracks incoming PRIMARY offers with the
  shared text MIME preference (`text/plain;charset=utf-8`, `UTF8_STRING`,
  `text/plain`), and creates `zwp_primary_selection_source_v1` sources offering
  those three MIMEs. Focused active selections are published as PRIMARY
  (64-bit content signature dedupe, bounded 256 KiB cap on a UTF-8 boundary);
  empty selections do not clobber PRIMARY, another client's cancellation stops
  republishing unchanged text, focus loss keeps the published source and
  own-selection cache alive so other apps can still request middle-click paste
  (cleanup clears it), and `send` writes bounded text to the passed fd then
  closes it. `--primary-text` remains an
  explicit focused override. When the compositor lacks the primary-selection
  protocol (including headless Weston in this container) incoming PRIMARY
  reads are a documented no-op, while the host keeps a bounded internal
  own-selection cache for same-process middle paste and script/unit testing;
  `--primary-text` additionally retains the legacy data-device source fallback
  for tests. Defaults do not clobber the user's PRIMARY.

## Real-display runner and first g measurement

The container has no host display. To measure and verify the host on a real
GNOME Wayland session without pasting command output around, run the runner
daemon once on the host (from a GNOME terminal in the checkout) and call it
from the agent container:

```sh
./bin/trich-serve start
bin/trich-ask startup --runs 5 --warmup 1 --stages 3
bin/trich-ask scenario open-edit-save
bin/trich-ask scenario search-forward
bin/trich-ask render --file js/bred.mjs --width 1000 --height 600
```

`trich-serve` listens on gitignored `out/run/sock` and saves job
logs/artifacts under `out/run/jobs/<id>/`; it does not expose the
Wayland socket or clipboard to the container. See `../bin/README.md` for the
API, capability check, and security boundary.

Real-display measurements on **g** (14" touchscreen laptop, GNOME Wayland,
single eDP-1 monitor scale 2):

Before M1-T7:
- Owner's first manual bench (5 runs after 1 warmup): ready median 95.4 ms
  (77.2–119.0), wall 118.6 ms, CPU 60 ms, peak RSS 10.7 MiB.
- Runner `trich-ask startup --runs 5 --warmup 1 --stages 3`: bench ready
  median **95.0 ms** (81.0–125.5), wall 119.5 ms (93.1–138.8), CPU 50 ms
  (50–80), peak RSS 10.7 MiB (9.3–13.2). Raw stage deltas median: display_connect
  20.0 ms (17.4–35.7; 3 roundtrips + keymap/compose), fontconfig +47.5 steady
  (+102.4 first), window_configure +9.4 (9.2–12.7), first_present +12.6
  (10.0–19.5). Over the approved M1 cold budget (≤50 ms median / ≤80 ms max).
- Runner `scenario open-edit-save` and `scenario search-forward` on g: PASS at
  scale 2 (PPM 1600x640, final buffer ink 1644 / 2452, contracts ok), exercising
  the real scale-2 compositor path (`width*scale x height*scale` checked).

After M1-T7 (direct default font path, window configure overlapped with the
second roundtrip, third roundtrip removed, seat/keymap/compose/clipboard bound
lazily for interactive mode, packed-pixel render loop, pick_buffer fix):
- Independent `trich-ask startup --checkout <worktree> --runs 5 --warmup 1`
  calls: bench ready medians **30.1 / 30.2 / 31.6 / 32.2 / 40.1 ms**, typical
  max 33.8–47.7 ms, wall ~42–53 ms, peak RSS 4.9–5.0 MiB. Median is within the
  M1 cold budget (≤50 ms). One or two calls had a single compositor/host stall
  run of 103–132 ms (max gate ≤80 ms can flake on a busy host); watch
  `configure_roundtrip`/`display_connect`.
- Raw stage runs: `font_source=direct`, fontconfig delta <0.1 ms,
  window_configure delta <0.1 ms, present_submit ~5–12 ms, first_present
  roundtrip ~4–14 ms typical; two-roundtrip display_connect remains the
  dominant variable (`registry_roundtrip` + `configure_roundtrip`, ~20–45 ms
  typical with occasional stalls).
- Scale-2 scenarios `open-edit-save` / `search-forward` PASS (PPM 1600x640,
  ink 1644 / 2452, contracts ok).

## Native safe quit/restart/close guard (todo 023)

User-initiated quit, restart and window close in service mode go through one
confirmation flow instead of setting `running=0` directly: `quit`/`C-x C-c`/
`C-x C-z`, `restart`/script `restart`, titlebar/window-control close and
restart, raw `C-q`, bare `Escape` quit behavior, and compositor/xdg
`toplevel_close` (plus script `toplevel-close`). Hosts with no dirty
file-backed buffers exit/restart immediately; direct service
`quit`/`lifecycle action:"quit"` and `--send-quit` are unchanged and
immediate. Busy Code agents do not open a prompt: service quit/close detaches
the host while the service and opencode containers keep running, and restart
auto-saves a restore file before replacing the service, whose restore
resumes/reattaches running containers. The former `quit-busy` prompt is
removed (no busy session scan/prompt state). Restart in normal restore-save
mode also skips the dirty-file prompt: the launcher's automatic restore-save
persists modified buffer text/point/modified state and layout before stopping
the old service, so unsaved buffers return intact and `n` would not discard
them. Only `--no-restore-save` (which skips that automatic restore-save,
forwarded to the host by the launcher) keeps the dirty-restart prompt and its
`Save these files before restarting?` wording. Dirty detection reads
`domain.files` for modified, editable, non-`*scratch*` paths, deduplicating
multiple views of a buffer (hidden/buried views and tab-closed buffers remain
listed).

The remaining **dirty file buffers** prompt is kind `quit-unsaved`, message
`Save these files before quitting?` (restart under `--no-restore-save`:
`...before restarting?`), with a
bounded list of safe paths (up to 4 names + `+N more`).
`n`/`N`/Enter-on-No/pointer-No explicitly discards and proceeds to
exit/restart without saving; `Escape`/`C-g`/pointer cancel aborts the whole
quit; `y`/`Y` runs service `save-all` and only completes exit/restart when
every save succeeds. Any save failure keeps the host running with dirty
buffers intact, logs `host_quit action=save_failed`, and yells a bounded
`N/M saves failed: name[, ...]` message; a later `C-x C-c` starts the
sequence fresh.

Second pointer window-close/restart requests while a quit prompt is active are
logged and ignored (`host_quit action=ignore ... reason=prompt_active`) and
never bypass the prompt; other non-key callers while another host prompt is
active log `reason=other_prompt` without overlap. As global keys,
`C-x C-c`/`C-x C-z` cancel any active prompt first (normal prompt cancel log;
`describe-key` keeps its verbatim capture) and then run the one safe
quit/dirty sequence with the original keyseq, so they work from every
prompt/overlay and from a quit prompt (which restarts the safe quit sequence)
rather than failing. While a quit prompt is active,
`C-q`/Escape follow prompt key semantics (Escape cancels, C-q is an ignored
prompt key), and `C-x k` cancels the active quit prompt only (normal prompt
cancel logs/no mutation) without closing a buffer, saving, discarding or
quitting. If the service is unavailable/disconnected when quit is requested
the host exits without hanging. Restart with no restore-save guard skips the
dirty prompt and calls `host_restart_request` directly (code 7, `host_restart
source=... ok=1`); `--no-restore-save` confirmation preserves the origin
source/key sequence. Inline rendering extends the y/n band with the bounded list
area (`host_prompt_dialog_list` logs item/shown/list-line/truncation counts).

Quit-guard state isolation (todo 146): quit prompt metadata
(`host_quit_restart/source/keyseq/kind/message/list_*`) belongs only to an
active `quit-unsaved` prompt. Cancelling or dismissing the quit
guard through any supported path (Escape, `C-g`, `c`/`C`, pointer
No/Cancel, `C-x k` while the quit prompt is active, or replacing/cancelling it
with another prompt/command) fully clears the quit prompt and all quit-guard
state; prompt reset/clear on non-cancel transitions and `host_prompt_open`
for non-quit kinds also discard any stale quit metadata. After a cancelled
exit/restart, a later `C-x k` behaves like normal close-buffer: a clean,
scratch or Dir active buffer closes directly with no prompt; one dirty
file-backed active target opens only the single-buffer `close-buffer` prompt
(kind `close-buffer`, target/active view only, `Save buffer before closing?`,
no multi-buffer list and no quit wording/restart/source/keyseq state); other
modified buffers remain open/modified. `y` saves only that active target and
closes it only on save success (failure keeps it open dirty with yell/no close
request), `n` discards only that active target, and Escape/`C-g`/`c`/pointer
Cancel send no request or mutation. `host_close_buffer_prompt_open`
centralises this isolation for the dirty close guard. Evidence is covered by
`tests/174-cancelled-quit-close-buffer.sh` (multi-dirty, clean direct,
`--no-restore-save` restart/busy/quit-command/window-close origins,
prompt-active `C-x k`, replacement via `C-h k`, pointer cancel/no/yes, save
failure, PPM frames and token non-leak) plus host-unit state-isolation checks.

Additive safe logs (never buffer text/tokens): `host_quit_prompt active=1
kind=... restart=... source=... items=... shown=... truncated=... message=...
list=...`, `host_quit action=open|proceed|cancel|discard|save|save_failed|exit
kind=... choice=... restart=... source=... state=...` with `host_prompt`/
`host_prompt_dialog*`/`host_prompt_dialog_list`, `host_exit`, `host_yell`, and
`service_save_all_response ok=... total=... saved=... failed=...
conflict_failures=... saved_names=...` plus `service_file ... modified=...`
and `window_request ... op=save-all` evidence. `tests/119-safe-quit.sh`
covers clean immediate exit, dirty `C-x C-c` `n`/Esc/`y`, hidden tab-closed
save-all, bounded truncation, partial conflict failure staying running and
retaining dirty state, busy Code agents going straight to the dirty prompt
with no busy prompt, restart command/control without prompt in restore-save
mode and restart wording/source guard with `--no-restore-save`, window-control/
toplevel close with second request ignored, raw `C-q`/Escape, optional
`save and exit`/`save and relaunch`, PPM/dialog logs and token non-leak;
`tests/080-m8-feedback-close.sh` covers busy Code C-x C-c immediate exit, and
`tests/097-yn-prompt.sh`/`test-saveas.sh` keep existing y/n behavior green.

## Remaining real-display verification (host h / g)

Headless Weston 10 in this container advertises no `wl_seat` (the host logs
`info warning=no_wl_seat`), so real keyboard/pointer/touch/selection delivery
cannot be driven by this test. Scenario mode verifies host+core event
application, rendering, contracts, and PPM; real-seat routing of the xkbcommon
mapping into the core is not exercised end-to-end. Remaining on a real Wayland
session (Ubuntu 26.04 GNOME on h, touch on g):

- Cold/warm first-present timing on the real display host and re-baseline M1
  budgets (g cold is now within budget after M1-T7; watch display_connect
  variance; warm M3-T4 and real-display restore/reattach still to measure).
- Mixed-DPI: eDP-1 scale 2 + HDMI scale 1, moving across outputs
  (`wl_surface.enter/leave`, `wl_output.scale`), reshape/redraw at the new
  scale; headless verified only single output scale 2.
- Frameless window interactions with real pointer serials: top-bar drag/move,
  edge resize, max/min/close, compositor configure/close events.
- Real keyboard seat: after M1-T7 lazy binding, verify interactive mode binds
  keyboard/pointer/touch/data-device after first paint and receives the keymap;
  keymap/modifiers/dead-key compose/client-side repeat feeding the core
  (typing/space, Enter/Tab, Backspace/Delete, arrows/Home/End, C-s search,
  C-x C-f prompt + typing/Enter, C-x C-s save with echo, undo/redo,
  C-x C-c/Ctrl+q quit); verify prompt/echo/cursor/scroll visually.
- Pointer in the buffer pane (click `set-point`) and wheel/PageUp/PageDown
  scroll; touch down/up/motion/cancel on g.
- Clipboard/PRIMARY: incoming selection offers and outgoing transfer to another
  client over `zwp_primary_selection_unstable_v1` (real BTN_MIDDLE paste and
  focused selection publication wire transfer); focus loss clearing PRIMARY;
  scripted fallback covers headless; drag/drop offer handling is minimal/log
  only.
- Large-buffer shaping performance/caching; current slice renders per-line
  HarfBuzz shaping each frame and clips at the pane edge (wide-character display
  cells and horizontal scrolling are implemented below).
- M3-T3 client mode real-seat input: headless Weston still advertises no
  `wl_seat`, so real keyboard/pointer delivery through the host client event
  path is not driven end-to-end here; `--send-key`/`--send-text`/`--send-point`/
  `--send-quit` and layout resize exercise the same service event helpers
  headlessly. Real-seat typing/pointer/resize/frameless close on g/h remains
  to verify with a live display; detach/reattach durability is headless-tested.
- M3-T3 warm standby/template is not implemented (M3-T4); M3-T5 session
  restore/reattach is implemented in the Go service and headless-tested (host
  renders restored/pending/attached/error views). Host attach still reconnects
  to a running service socket rather than spawning a cold logic process from
  the window; real opencode container validation and container lifetime remain
  deployment/M4-T1 work.

M6 host addition: focused Dir `F` filter prompt + `s n`/`s s`/`s t` sort chords (M7-T5 moved the native-only filter from `f` to `F` and replaced the `s` cycle with Electron chords; M7-T10 wires `s t` to service time sort and repeated-press direction toggles); listing `sort`/`filter` parsed/rendered/logged and `host_status` text.

M6-T2 host: `N` in an existing Code or Dir buffer opens the code-new prompt (`A-g n` is attention next, `C-x n`/old `C-x N` unbound); script `code-new [title...]`; sends `code-session` create with default `agent:"planner"` (Bred `code.agent` default) and no model fields until an option is configured. Per-buffer Code agent/model/thinking changes never leak into new buffers: switching agent/model or cycling thinking in an existing Code buffer updates only that focused session (and its per-buffer entry), while every new Code session/draft seeds from options `code.provider.agent`, `code.model.agent`, `code.variant.agent`, `code.agent` (default `planner`), and `code.thinking` (default `mid`). Hosts without configured code options still send exactly `agent:"planner"` and no model fields. Global default options can be changed easily from the model/agent picker commands `set global code model` / `set global code agent`, `toggle global code thinking`, or from the Options overlay (`A-x options global`), where Enter on `code.model.agent`/`code.provider.agent`/`code.variant.agent`/`code.agent` opens the matching default picker for the current target scope and Enter on `code.thinking` cycles its enum; changes persist through the scoped Options bridge `option_changes`.

Todo 048 host Code-new mount checklist: when the service advertises `code-containers` and `code-mounts` reports `create_mode:"container"`/`container:true`, fresh `code` (when no Code view exists for the active dir), `N`/`new code session` in an existing Code/Dir buffer/script `code-mounts open [title]` fetches read-only `code-mounts` and renders a bounded compact checklist inside a persistent multi-instance `code-new` builtin buffer pane (New Code Session, in ring/layout/restore/Buffers list) with a concise `Mounts (selected/count)  title|mounts` header (no key legend), clean label `New Code session` and status suffix `[mounts selected/count focus=title|mounts]`. Each row shows a checkmark `✓` when selected and a dim `·` when unselected, a bounded `~/...`/candidate label, and a dim `read-only` suffix for read-only mounts; lists cap at 16 rows with scroll/truncated marker. Default focus is the title input (so existing `code-new` title typing/Enter still works, and A-j/C-j newlines grow the title input panel like every editable prompt); `Tab` switches focus between title and mount list; in list focus `Up`/`Down`/`j`/`k`, `Home`/`End`, `PageUp`/`PageDown`/`Space`/pointer row click navigate/toggle (clicking the mount header focuses the list without toggling; clicking the title input returns focus to the title and places the cursor), `Enter` confirms, and `Escape`/`C-g` only cancels transient sub-state (mount-list focus/active region) and never discards the draft or closes the buffer; explicit `C-x k`/close-buffer discards it. Successful create consumes only that draft buffer. Confirm sends `code-session` create with `work:"."`, explicit selected `mounts:[paths]` (including `[]` for an empty/all-off selection; defaults come from server `defaults`/`value != 0` excluding workspace), a bounded single-line `shortTitle` derived from the input, and normal agent/model defaults; for fresh `code` and interactive/command `N`/`new code session` in an existing Code or Dir buffer the entered text is also submitted as the initial `code-prompt` after create (no extra empty prompt opens; script `code-new <title>` remains a title-only automation hook); clicking a mount row toggles it. A `code-mounts` failure emits a sanitized structured Yell (`code_mounts action=open_fail ... no_mutation=1`) and leaves no prompt/request/state mutation; static adapters or services without `code-containers` keep the plain `code-new` prompt and never fetch `code-mounts`. Logs are bounded/count-only (`info code_mounts ...`, `info service_code_mounts ...`, `info code_mounts_render ...`) and never include candidate paths/labels, tokens, or secrets. Headless coverage: `tests/129-code-mounts.sh` (checklist navigation/toggle/confirm/cancel, pointer row click/header focus/read-only toggle, value 0/1 defaults, ro marker, explicit mounts in ensure requests, empty candidates, failure Yell/no-mutation, static fallback, script hooks, light/dark/scale PPM, partial redraw, non-leak).
M8-T23 host: focused Code `b`/`p` keys and commands `set agent build`, `set agent planner`, `toggle code agent`, chooser `set agent`, and `set code model` (provider -> lazy-loaded model -> variant); script `code-config list [agents|providers|models|all] [provider <id>]`, `status`, `agent <id>`, `model <provider> <id> [variant] [session <id>|view <id>]` targeting the focused/explicit Code session; model picker fetches the provider catalog on open and one provider's models on provider selection (so every provider appears regardless of global model-list bounds), bounded agent/provider/model picker overlay with Up/Down/j/k/C-n/C-p/n/p/Page/Home/End, Enter select, Escape/`C-g` cancel, current/selected markers, concise visible header `<label>  (N items)` without key legends, and PPM evidence; additive `host_code_config`/`code_picker`/`service_code_config` logs and Code status `agent=... model=provider/model variant=...` plus conditional `service_external`/`service_session`/`service_switcher_item` fields. Errors (`agent_not_found`, `model_not_found`, `variant_unsupported`, `model_unavailable`, `adapter_error`, `subagent_lane`, no-session/no-adapter) are structured with no mutation; token/path non-leak covered by `tests/103-code-config.sh` and live key-path coverage in `test-keys.sh`.
M6-T14 host: focused Code question handling includes the Bred-style inline block (fields/options/custom input/Answer/Skip; `tests/232-code-question-ui.sh`) and `command run answer question` keeps the typed question-answer prompt (single-field plain text/`key=value`, multi-field `key=value;...`, `multiple` comma-list, option token resolves value then label, custom pass-through; malformed leaves prompt open), Escape/`C-g` prompt-cancel plus explicit cancel, script `code-question-answer <session> <form_id> key=value ...` and `code-question-cancel <session> [form_id]`, shared editor-backed prompt editing (todo 087), M6Q headless Weston section.
M6-T15/T126 host: focused Code `[`/`]` row move, `Space` row select, `Enter`/`Return`/`C-m`/`+` (keyboard `+`/`plus`/`KP_Add`; M8-T71, same as modeline `+`) open a fresh Code prompt entry (`code-prompt`, `host_prompt_open`, same flow/history as `code prompt` (auto-steers while busy); structured `host_code_prompt` log, no Code session -> bounded Yell/no mutation, prompt/overlay/question/y-n precedence), while explicit `code row activate` command/script/action-index activates selected row action (diff exact-line open, permission/question focus fallback), script `code-row move <delta>|move index <n>`, `select <index>|<row_id>`, `activate [<index>|<row_id>]`; selected-row `service_row` logs + M6R headless Weston section/PPM/token checks. Additive Code pointer rows/action chips: `code_pointer action=select|activate|noop source=pointer view=... pane=... row=... row_id="..." click=... action_index=... op="..." reason=... no_mutation=...`; inline selected-row action chips hit-tested with render width, row selection by `row_id`/index, double-click single activation, `code-row activate action_index` for non-primary open-file/focus actions, permission/question chips routed through existing `code-permission`/`code-question` paths, and `tests/112-code-click-rows.sh` headless Weston coverage.
M6-T20 host: `C-x j`/`k` cycle Code sessions, `C-x l` session picker overlay (1-based index/exact id/title input, concise `Sessions` header and title/id/agent rows with selection fill and `[active]`, Enter/Escape/`C-g`, cursor editing); script `session next|prev|select <idx|id|title>|picker`; additive `service_switcher`/`switch` logs and M6-T20 headless Weston section/PPM/token checks.
Code Overview buffer (builtin surface `attention`, title `Code Overview`, alias surface `code-overview`): `A-g o`/`code overview` (legacy alias command `attention show`) opens or creates the regular pane-local `Code Overview` buffer (read-only, modeline title/icon, persistent identity restore record, ring/Buffers membership) showing live `domain.attention` entries (waiting-on-user: kind/title/message: pending permission/question, stopped tool-error, error, ready; no trailing `(id)` column — stable ids remain selection/action/log metadata) with selection fill and, below them, a `Sessions` section listing every live main session in the current context across work dirs (never subagents or closed Code Sessions history/catalog rows), sorted most-available first (idle, then done/stopped/error, busy/running last; deterministic title/id tie-break) with a real full-pane column grid: fixed 2-cell glyph, title/content column using all remaining pane width (no fixed directory fraction or title-column cap; overflow ellipsizes only at the real content boundary, with attention rows sharing the same content column ahead of the aligned right-side directory column) and a directory column sized from the actual home-shortened dirs shown on attention and session rows; attention rows resolve their owning Code view/session work dir independently of the Code Overview buffer's own dir and render the same home-shortened (`~/...`) tail-fit path-link links and per-directory colour as session rows (each component and `~` hover `open link: <abs>` + hand cursor and click `open-dir` to that absolute directory switching the pane to Dir; separators/ellipsis are non-link no-op text and link clicks do not activate the attention or session row); session work dirs use the same home-shortened (`~/...`) tail-fit path-link cleaning as the modeline dir; an empty attention list draws nothing (no `(no pending attention)` text); scrolling/selection keys (`Down`/`Up`/`j`/`k`/`n`/`p`/`C-n`/`C-p`, `Page_Down`/`Page_Up`/`C-v`/`A-v`, `Space`/`Backspace`, `Home`/`End`, wheel/axis/scrollbar/pointer) walk attention and session rows together skipping the non-selectable `Sessions` heading, Enter/click on an attention row activates it via `attention focus` targeting the stable `view|row_id`/`view|id` `attention_id` and on a session row selects that session (`code-overview` focus, also omits `base_seq`) with no attention request (omits `base_seq` so live seq churn does not turn valid rows into conflict no-ops; vanished items return `attention_not_found` and the live buffer refreshes), `g` refreshes, `q` buries, `N` starts a new Code session draft (`code-new`, same as Code Sessions/Code `N`) in the currently selected row's directory (live session row `work` dir or attention row's owning Code view/session dir; empty/no-selection keeps inherited dir; lowercase `n` remains row-down navigation here), Escape/`C-g` closes the buffer record, `A-g n` attention next (`C-x n`/attention prev unbound); script `attention-buffer open|close|bury|status|refresh|select <idx|id|row_id|kind|session-id|title>|next|prev|activate|page-up|page-down|top|bottom`; additive `attention_buffer_*` logs plus `service_attention_entry`/`attention_focus`, empty/no-pending Enter/click yells (`No pending attention`) with no attention request, stale/missing item clicks yell (`Attention changed; no action taken`), PPM/token coverage in `tests/062-m6-session-attention.sh`, `tests/264-code-overview-sessions.sh`, `tests/271-code-overview-session-dirs.sh`, `tests/292-code-overview-attention-colors.sh`, and `tests/293-code-overview-attention-dirs.sh`. Focusing a Code attention item selects its target row (`permission:`, `question:`, error/ready/stopped tool-error part ids) and reveals it in the owning pane, opening collapsed tool details for a stopped `tool-error` so the jump lands on `part:<id>:tool-error` (`tests/245-attention-focus-row.sh`). Multi-row message/part blocks are revealed as one contiguous block: a block shorter than the pane is bottom-aligned so all of it is visible while spare rows favor context above the message, and a block longer than the pane starts at its first row so as many message rows as possible fill the pane. Focusing/selecting a session clears only a plain `ready` turn-end item; pending permission/question, stopped tool-error, and error items remain until acted on or recovered. Rows render the kind column as a fixed 2-cell single-glyph icon slot (`⚑` permission, `?` question, `✘` tool-error, `!` error, `✔` ready; narrow `?`/`!` padded to the same width; unknown kinds fall back to text) with one space before the title; the displayed title drops its `Code: ` prefix. Attention rows colour the glyph with semantic palette classes (permission `SYN_CONSTANT`, question `SYN_TYPE`, tool-error/error `SYN_ERROR`, ready `SYN_STRING`) and the title with the owning session work dir's stable per-directory colour (same key as Sessions rows; plain text when no owning dir resolves), keeping the selected fill; additive `attention_buffer_row` and `attention_buffer_row_dir` logs report `row`/`index`/`kind`/`id`/`icon_color`/`title_color`/`title_source`/`dir_hash` plus home-shortened dir display/fit, segment count, colour/hash, and path length but never paths. Ready and stopped tool-error waiting state is persisted in restore so Code Overview stays populated across restart/history replay until focused or acted on.
M7-T5 host: Dir/View keymap aligned with Electron Bred (`js/dir.mjs`, `js/dir-ops.mjs`, `js/view-mode.mjs`) and global `C-x C-j` Parent alias while `C-x d`/`C-x C-d` open the open-dir prompt (`open dir` remains an unbound direct workspace-root command); see the Focused Dir list above. Implementation reuses service dir ops: `m`/`u` read listing marks before issuing the toggle-style `dir mark` for the current row, `t` toggles each visible row via `dir mark` (preserving marks outside the current filter/listing), `U` sends `dir clear-marks`, `s n`/`s s`/`s t` send `dir sort` (M7-T10 adds time and repeated-press `toggle:true`), `e`/Enter send `dir open`, `v`/`dir view` sends the Enter-style `dir open` with `replace:true` and no `editable` flag (directories navigate, Markdown renders read-only, other files open editable; `e` keeps Markdown source editable; binary files use the `xdg-open` external file-URL fallback), `o` sends `dir open` with `open_in:"split"` (or `open-dir` split for a selected dir), and rename/copy/delete/create/mkdir/filter prompts send child-relative paths (service joins them onto the current listing path). Service gaps left unbound/local no-op and documented: single-action unmark/toggle-all/invert marks (host composes current mark/clear-marks), bury/close Dir, and shell/browser/equal/show-in-folder. `m`/`u` operate on the current row without Electron's post-mark cursor advance. Headless Weston M7-T5 section covers every implemented key/chord, prompt ops, marks m/u/U/t, v/dir view + describe-key, old invented-key no-collision, Space/Backspace scroll, C-x C-j editable-parent reveal + Code/Dir root, C-x d open-dir prompt/cancel with no direct request, PPM/token checks.

Host Dir service operations (hidden/backups/chmod/link/touch): `service_listing` parses and logs additive `show_hidden`/`show_backups` listing flags plus hidden/backup entry counts before `sort=`/`filter=` (preserving existing log suffixes), visible dir status shows only the concise title and active filter text (full flags remain in logs), and responses parse/log `service_dir_response` (id/ok/action/path/target/mode/link_target/show_hidden/show_backups) alongside `host_dir_op` and `host_prompt_result`. Dir name-carrying prompt submits (`dir-mkdir`/`dir-create` and `dir-rename`/`dir-copy`) preserve the entered name text byte-exact with no numeric coercion or leading-zero stripping (`02`, `002`, `02.txt` stay literal and `02` is distinct from an existing `2`) and log `host_dir_op action=create|mkdir|rename|copy source=prompt target=<exact service target or name> ok=... response_ok=... code=...` plus `host_prompt_result kind=dir-mkdir|dir-create|dir-rename|dir-copy action=submit target="<exact target>" ok=... response_ok=... code=...`; exact existing paths still refuse with `already_exists` and no mutation/seq bump. Focused `tests/169-dir-numeric-names.sh` covers numeric siblings, leading zeros, nested/absolute Dir, rename/copy destinations, rawkey/paste/script input and token non-leak. `s h`/`s b` keys, `show hidden`/`show backups` commands, and `dir show-hidden [bool]`/`dir show-backups [bool]` scripts send service `dir` visibility actions; hidden/backups are absent by default and shown/toggled after the request. `M`/`chmod` opens a `dir-chmod` prompt prefilled from the host file mode when the host has a captured launch cwd (its process cwd) (selected entry; marked entries prompt `target=marks` and apply sequentially). The host validates 1-4 octal digits or permissive symbolic mode syntax locally, keeps invalid input open with `invalid_mode`, redacts raw prompt mode text in `host_prompt`/`host_status` log mode and script `text` steps, sends `dir chmod` with path/selected and `base_seq`, logs validated/derived mode/target, and reopens the prompt with the original text on service `invalid_request`. `l`/`link` opens a `dir-link` prompt matching Bred `Dir.link`/`file.ln` with the shared per-profile Dir prompt history (`histories.dir` in `<profile-dir>/hist.json`: one newest-first raw path history across link/copy/rename; Up/Down/A-p/A-n recall, `C-p`/`C-n` move the prompt point by line, `dir-link` shows the newest entry as ghost placeholder; history-store metadata logs carry counts only): the typed destination expands leading `~`/`~/...` to HOME (`~`/trailing `/` append the target basename), `.` is rejected as Link to self, a bare basename or relative path resolves against the target's dirname (so a nested target places the link beside it) and stores the target relative to the link directory, while an absolute destination stores the absolute target pathname; `..` appends the target basename in the parent dir, and leading `~/...` also covers link targets and other typed Dir op paths. Empty destinations reject safely and visibly (prompt cancels, no request), marks reject (`clear_marks_first`), and sends `dir link` logging target/link_target plus service errors (e.g. `already_exists`) without changing state, selecting/opening the new symlink on success. `T`/`touch` sends `dir touch` for the selected entry or each marked entry (real atime/mtime update, content preserved); `create file` retains the old file-create prompt. Script hooks and the headless Weston Dir service ops section cover chords/commands/script, default-absent then shown hidden/backups, mode prefill/edit/cancel/local validation/octal+symbolic/fs changes/service errors, link create/listing/open/existing/marks errors, touch selected/marked mtime, create-file command, PPM/status/token and raw-mode non-leak.

Todo 142 Dir numeric/leading-zero names: Dir `create`/`mkdir`/`rename`/`copy` prompt submits preserve the entered name byte-exact through the editor, JSON request, service resolution, response target, listing selection and error text (no numeric coercion or leading-zero stripping; literal `02` and `002` are distinct from an existing sibling `2`). `dir-mkdir`/`dir-create`/`dir-rename`/`dir-copy` prompt submits log `host_dir_op action=create|mkdir|rename|copy source=prompt target="<exact service target or entered name>" ok=... response_ok=... code=...` and `host_prompt_result kind=dir-mkdir|dir-create|dir-rename|dir-copy action=submit target="<exact target>" ok=... response_ok=... code=...`; true exact existing paths (including files/symlinks/dangling links) still return `already_exists` with no mutation or `seq` bump (`tests/169-dir-numeric-names.sh`, plus `logic-go/dir_numeric_names_test.go` coverage for relative/absolute/profile-root/place Dirs).

## Host file prompt completion, suggestions and recents

`open-file` (`C-x C-f`, `open file`) and `open-dir` (`C-x d`, `C-x C-d`,
`open directory`) prompts
render a candidate overlay in the content area and keep the existing
status/prompt/cursor/cancel behaviour. Candidate and open-recent rows show
plain paths with selection fill (no leading ordinal or raw telemetry), and the
header shows only the clean prompt label and typed needle (`Open file:
<needle>`, `Open recent: ...`, `Open directory: ...`; log-safe
`host_status` keeps the diagnostic `Host prompt [kind]: ...` form). The
prompt's current path segment is
completed against the current workspace root (the service-provided current
directory in service mode, otherwise host cwd), mirroring Electron Bred's `js/prompt-file.mjs`: Tab completes a single
match (directories with trailing `/`), extends the shared prefix across all
matches for multiple candidates, then cycles via Tab/Down/`C-n`/Up/`C-p`; when
the typed segment is already the whole match (or a same-length case variant),
Tab leaves the text alone. Enter matches Trich's selected/first
`.trich-open-under-f` row semantics: it uses the cycled suggestion when a cycle
is active, otherwise the first matching listing row, so a partial match opens
the existing entry instead of creating a duplicate. An `open-file` directory
row descends in place (keeps the typed prefix, appends the directory name and
`/`, logs `host_prompt_completion action=descend` and refreshes with suggest
`event=descend`) rather than submitting; an `open-dir` match opens the matched
directory. Existing file matches (including exact names and case-insensitive
partial matches, which open the listing's real-case path) submit normalized
normalized path attempts without `create:true`. Only a typed path with no
listing match falls back to normalization; if it is still missing, `open-file`
sends `create:true` once (a stat-existing fallback target still omits create),
including absolute/`..`/symlink/outside-workspace attempts; local normalization
only rejects control bytes, drive-like (`X:`), `file:`/alien `scheme:` paths and
`~user` as invalid/escape, and non-directory open-dir targets are sent to the
service so the OS/service error surfaces visibly. Candidate filtering matches
the typed segment case-insensitively, skips backup entries ending in `~`, and
hides dotfiles only while the prompt is empty (a typed partial beginning with
`.` or a completed path ending in `/` reveals them, like Trich). Listings are
sorted and bounded (64 candidates, 256 scanned) and include symlink entries
(including targets outside the workspace) and absolute/`..` directory
listings. `~`, `~/...`, `:`, `home:`, `./...` and `sub/...` prefixes are
preserved on completion (Trich's home schemes map to the workspace default base
here) and normalized for submission; absolute paths and leading `..` are
preserved and submitted as path attempts to the service. Editing/`C-a`
`C-k` clears the active completion cycle and refreshes the listing/recents cursor.
`C-r` (also `A-n`/`A-p`) cycles recent successful opens in the prompt; each kind
keeps a bounded 16-entry in-memory list updated on successful prompt/script/
Code-row opens. Down/`C-n` past the last suggestion enters the Recent rows:
the selected recent is highlighted without rewriting the typed input, Enter
opens that recent path directly, Up/`C-p` returns to the previous suggestion,
and typing clears the recent selection. Selected recents reserve/scroll their
Recent block in short panels, and recent rows are clickable with hand cursor and
open on click like the recent picker. `C-x d`/`C-x C-d` and `open recent`
(recent picker overlay with Up/Down/`n`/`p`/`C-n`/`C-p`/Enter/Escape) are
additive commands/keys. Headless tests cover
single/multiple/dir completion, case-insensitive matching, backup/hidden
visibility, `:`/`home:`/`~`/`./` path handling, hidden/invalid-syntax
rejection, outside/absolute/symlink attempt suggestions, clearing/cycling,
cancel/submit, recent updates/picker, PPM/log assertions and token non-leak,
plus a focused Enter-selection section covering
unique partial match opens, multiple-match selected/first behavior, directory
descend, exact/case-insensitive existing opens, unmatched create-once and
open-dir partial match.

Todo 159 adds Bred-compatible `C-u` universal argument for open file at point.
`C-u` is the `universal argument` command/key (registry/describe metadata):
one `C-u` arms `u = 4`, consecutive `C-u` multiplies (`u = 16`, ...), and the
next command consumes/resets it; only `u == 4` (single `C-u`) enables
`Prompt.file atPoint` parity, so `C-u C-x C-f` detects a token while
`C-u C-u C-x C-f` opens the normal blank prompt. Detection runs on a
focused editable service view (`p.view.ed`, including editable transient
shell/compile output views; Dir/Code/Markdown/etc open the normal blank
prompt) using the service point line/UTF-8-step column and
mirrors Bred `U.urlAt`: empty line or cursor on a space yields none; scan left
to a space, slice the suffix, strip ANSI SGR/erase (`ESC[...m`/`K`) sequences,
and take the first space-delimited token; `~/` expands `$HOME` (trailing `/`)
as a file URL, `/` is an absolute file URL, and generic scheme URLs parse; only
`file:` yields a placeholder path (non-file URLs such as `https:` are ignored
for the prompt per Bred; plain/relative tokens such as `foo.txt` are not
URLs). File URL pathname semantics match Bred (query/fragment stripped,
authority/`file://host` ignored for the local pathname, percent escapes such
as `%20` decoded to the exact local path with NUL/control/invalid-UTF-8/
oversized/relative rejection; malformed `%` stays literal; token punctuation
is kept exactly as in the space token). The detected path is shown as a dim
ghost placeholder in the prominent prompt panel's empty input (no raw path in
additive logs); pressing Enter on an empty unchanged prompt opens that exact
path through normal open-file normalization/106 active-cwd rules and existing
files omit `create:true`, typing edits/replaces it normally, Tab/recents/
descent/listing suggestions keep working, and Escape/`C-g` cancel with no
request or mutation. `C-u C-x C-f`, `C-u` + `command run open file`, `C-u C-x
C-f` via `A-x` execute selecting `open file` (the execute picker carries the
armed arg to the selected command; cancel resets it), profile bindings, and
live rawkey all reach the same prompt; prompt-local `C-u` now follows Bred
and arms the universal argument (the next prompt key consumes/resets it)
without clearing typed text (`C-a` `C-k` clears Bred-style), and normal `C-x C-f`/`open file`
without `C-u` remains blank. Additive safe logs: `info host_prompt_open
event=open kind=open-file source=key|command arg=N at_point=0|1 found=...
protocol=file|http|... placeholder=0|1 placeholder_len=N no_mutation=1` and
(for arg 4) `info host_open_at_point event=detect source=... arg=4 found=...
protocol=... placeholder=... path_len=N reason=ok|no_url|non_file_url|
empty_line|cursor_space|non_editable|oversized|invalid_path|invalid_utf8
no_mutation=1`; no raw prompt/token/path is logged. `tests/183-cu-open-file-at-point.sh`
covers URL/encoded/`~/`/absolute/ANSI/punctuation/relative/https/empty/space/
oversized/NUL/invalid-UTF-8/Unicode/file-host/query cases, Enter/edit/Tab/
cancel/no-mutation, command/A-x/profile variants, `C-u C-u`, pending/cancel,
Dir non-editable, rawkey, describe metadata, and dark/light/modern/narrow/
scale2 PPMs; `tests/086-open-prompts.sh`, `tests/099-globalkeys.sh`, and
`test-keys.sh` extend the C-u/prompt coverage.

## M7-T14 — host command registry and A-x execute prompt

The host has a table-driven command registry (`HostCommand` in
`wayland-host.c`) that wraps the user-facing actions with canonical Electron
Trich names (all lowercase words). The registry is extensible: later theme work
(M7-T12) will append `light mode`/`dark mode` entries and handlers. Every
command handler calls the same host code path as the corresponding key/script
action: core commands call the slice core command/key path, service commands
send the existing window/service requests. A command whose context does not
match (for example a focused Dir/Code command while an editable buffer is
focused, or a service-only command in core mode) is a structured no-op logged
as `host_command ... ok=0 result=context_mismatch` with no service request,
mutation, or seq bump.

Commands:

- Global/all surfaces: `save`, `open file`, `parent`, `split` (horizontal pane
  split, top/bottom, matching Electron), `split frame` / `frame split` (vertical
  side-by-side frame split), `pane close`, `pane max`, `pane next` (unbound
  A-x/script command; `C-o` is `pane next or split`), `close buffer`
  (`C-x k`, context service+core, modes global; works on every
  focused buffer/view incl Code/external session cleanup via shared supervisor
  stop, output cancel, processes sampler stop, prompt/special/builtin/Dir/
  Markdown/editable; dirty editable confirms saves only on success; supervisor
  failure stays open with `supervisor_error`/no mutation/retryable; removes all
  views of the buffer), `switch to buffer`
  (`C-x b`), `switch to next buffer`, `switch to previous buffer`,
  `switch to selected buffer`, `history back`, `history forward`,
  `attention next` (`A-g n`; opens/focuses Code Overview when no attention is
  pending instead of sending a request), `attention prev`,
  `attention show` (legacy alias for `code overview`), `code overview`
  (`A-g o`), `session next`, `session previous`, `session picker`,
  `code` (per-directory: focus the Code view whose workspace matches the
  active buffer's canonical cwd; when none exists, a container-capable
  service opens the code-new prompt with the Bred mount checklist before
  creating, while non-container/static services create directly with that
  explicit `work`, default title/agent) / `new code session` (`N` in an existing Code or Dir buffer;
  opens the code-new prompt for an additional session in that buffer's directory), `code question`
  (unbound; Bred parity: `mkdir -p ~/tmp/question` and open/focus the Code
  draft or session bound to that directory), `code prompt`,
  `code steer`, `code interrupt`,
  `open directory` (`C-x d`/`C-x C-d`, opens the open-dir path prompt),
  `vc equal` (`C-x v =`; plain full working-tree diff, `C-u C-x v =` /
  `vc equal branch` merge-base branch mode), `vc diff` (unbound; explicit
  single-file `path`/`mode` against Git), `vc status` (`C-x v v`), `vc log`
  (`C-x v L` full; `vc log one-line` `C-x v l` compact; `C-u C-x v L/l`
  universal range `main..HEAD`), `vc log search`
  (`C-x v S` full pickaxe prompt), `vc log search one-line` (`C-x v s`
  one-line pickaxe prompt), `vc refresh` (unbound; `g` in VC views),
  `vc next hunk` (`C-x v n`),
  `vc prev hunk` (unbound; `p`/Shift-Tab in patch views), `vc push` (`C-x v p`;
  Bred's `push` shell command in a normal shell output view),
  `vc next commit` (`>` in Equal patches),
  `vc previous commit` (`<` in Equal patches), `vc open` (unbound; `Enter`/`e`
  in patch views), `vc close` (`C-x v q`; all service surfaces including Code
  use `C-x v` as a pending VC prefix; no new default `A-g` bindings),
  `vc annotate` (`C-x v g`), `vc branch` (`C-x v b`), `branch add`/`branch
  switch`/`branch main`/`branch *`/`branch update` (Bred branch mode),
  `vc commit` (`C-x v c`, untracked auto-add y/n confirm), `vc reset` (`C-x v r`, y/n confirm),
  `vc stash` (`C-x v w`), `vc stash apply` (`C-x v a`), `vc stash drop`
  (`C-x v d`), `vc stash enumerate` (`C-x v e`), `vc stash pop` (`C-x v o`),
  `stash open`/`stash apply`/`stash drop` (Bred stash mode),
  `vc show` (`C-x v i`), `vc main` (`C-x v m`), `vc pull` (`C-x v u`),
  `vc hub` (`C-x v h`), `vc prs` (`C-x v H`), `vc review` (`C-x v R`), plus
  GitHub hub/prs mode commands/JSON (`vc hub json`, `vc prs json`, branch,
  equal, mark read/done, toggle hidden, open notification/PR, refresh),
  `open dir` (unbound direct workspace-root Dir; kept separate from Electron
  `open directory`), `open line` (`C-x o`, editable), `goto trich` (`A-g e`),
  `goto definition` (`A-g d`), `find references` (unbound by default;
  command/script/A-x/profile), `workspace symbols` (unbound by default;
  command/script/A-x/profile), `goto home`
  (`A-g h`), `goto line` (`A-g l`), `zoom in`, `zoom out`, `query replace`,
  `search forward`, `search backward`, `undo`, `redo`, `recenter` (`C-l`),
  `shrug`, `say`, `yell`, `messages` (`C-h s`), `about` (`C-h a`, alias
  `C-h C-a`), `describe bindings` (`C-h B`), `describe buffer` (`C-h b`),
  `describe command` (`C-h c`), `restart`, `quit`, `save and exit`, `save and relaunch`.
  `restart` is available in both service and core contexts, passes the safe
  guard when busy/dirty, and exits the host with code 7 (logging
  `info host_restart source=... ok=1`) for the launcher restart loop; `quit`
  uses the same guard. `save and exit`/`save and relaunch` run `save-all`
  directly without a prompt and exit 0/7 respectively only when all saves
  succeed.
- Focused Dir: `dir refresh`, `dir up`, `dir enter`, `dir next`,
  `dir previous`, `dir filter`, `dir mark`, `dir unmark`, `dir clear marks`,
  `dir toggle marks`, `dir rename`, `dir mkdir`, `dir copy`, `dir delete`,
  `dir edit`, `dir open other pane`, `dir scroll down`,
  `dir scroll up`, `dir sort name`, `dir sort size`, `dir sort time`,
  `show hidden`, `show backups`, `chmod`, `link`, `touch`, `create file`.
- Focused Code: `code row next`, `code row previous`, `code row select`,
  `code row activate`, `code scroll down`, `code scroll up`, `permission once`,
  `permission always`, `permission reject`, `answer question`, `set agent`,
  `set agent build` (`b`), `set agent planner` (`p`), `toggle code agent`,
  `set code model` (provider/model/variant chooser), `set global code agent`,
  `set global code model` (global default pickers), and
  `toggle global code thinking`.
- Focused processes/top: `top filter` (`/` opens an empty filter prompt; Enter with empty input clears the filter), `top clear filter`, `top next`,
  `top previous`, `top refresh` (`g` and `Space` on the main table; both
  read-only and state-preserving), `top close`, `top toggle pause` (`S`;
  pauses/resumes sampling, appends bold `STOPPED`), `top signal` (`k`; opens
  prompt `process-signal` with `15` as placeholder, Enter sends that signal to the
  selected live `/proc` row, invalid input stays in prompt, Escape cancels),
  `n`/`p` select
  next/previous process row (`top next`/`top previous`), `top sort cpu` (`s p`), `top
  sort mem` (`s m`), `top toggle attribution` (`T`), `top toggle cpu lines`
  (`1`), `top toggle mem lines` (`m`), `top toggle tree` (`t`), `top toggle
  command` (`c`), and `top sort
  comm|context|kind|mem|ni|pid|ppid|pr|profile|ref|rss|shr|state|threads|time|user|virt`;
  uppercase `M`/`P` direct sort keys are describe-key aliases for `top sort
  mem`/`top sort cpu` on the processes surface only, and all sort commands,
  `s m`/`s p` and header clicks share the same service sort action (no new
  global or conflicting `s` chords; Dir `s n`/`s t` remain unbound no-ops on
  top). The filter prompt keeps a bounded per-profile history in
  `<profile-dir>/hist.json` (`histories.top`; Up/Down/A-p/A-n recall,
  `C-p`/`C-n` move the prompt point; history-store logs carry counts only;
  prompt text stays redacted and never leaks pending tokens while typing). Todo 064 top.* options shown in the
  Options overlay (profile/global scope, Enter cycles bool/enum and steps
  `top.intervalMs` presets; script set/delete validates and resets) apply
  `top.hiddenColumns` and `top.units` live in the host renderer; service-side
  defaults (`top.intervalMs`, `top.sort.*`, `top.commandMode`,
  `top.showPerCpu`/`top.showMemLines`) apply to new/restored views when the
  profile config is regenerated.

Host keys `C-x 0`/`C-x 1`/`C-x 2`/`C-x 3` now match these command actions
(M7-T10): `C-x 2` sends horizontal `split` (stacked panes top/bottom), `C-x 3`
sends vertical `frame split` (side-by-side frames), and `C-x 0`/`C-x 1` send
`pane close`/`pane max`. Query replace uses the Go service editor core
(`query-replace`); the C slice core baseline has no query-replace, so core mode
reports it as a structured unsupported no-op. Search backward is likewise
unsupported in the C slice core baseline.

Profile config commands (`trich-init/v1` `commands[]` with `kind:"go"` and
`places[]`) register through this same dispatch/binding path without adding
default `A-g` bindings. Profile `go`/place targets resolve their
`resolved_path` into an `open-dir`/`open-file` request relative to the active
buffer's current directory rather than the host `--work` root, so home
`~`/`:tmp/` places and root `/tmp/` targets produce distinct active-relative
paths (for example `tmp` vs `../../root/tmp` from a focused Dir outside
`--work`, including custom `A-g t`/`A-g T`/`A-g L`-style profile bindings).
Dir buffers resolve against the active pane's shown listing view (matching
service `replace:true` pane targeting even after split/restore focus
mismatches): the service's absolute `current_dir` is preferred, and otherwise
the canonical absolute Dir header path supplies the listing base for
workspace-relative/legacy restored Dirs even when host `--work` differs.
HOME/sample Dir views have ordinary absolute bases and also fall back to the
absolute resolved path; the service accepts absolute path attempts
without requiring a current-dir base (075 syntax/policy validation still
applies), so `A-g t` from HOME/sample or restored/empty-base Dirs
navigates instead of failing `no_buffer`. The relative base falls back to
`--work` when no active cwd is available for non-alias views. Additive
`info host_profile_command` evidence logs the safe target
(`name="..." kind=go action=open-dir|open-file target="..." ok=1`), and
failed profile-go requests log `ok=0 reason=request_failed` (or explicit
missing/unknown/invalid target reasons) with the service error surfaced.
`tests/085-profile-config.sh`, `tests/162-profile-go-cwd.sh` and
`tests/168-dir-profile-go.sh` pin profile places/commands/bindings,
active-cwd target resolution, and the Dir/alias/restored/split-pane matrix. Profile `bindings[]` and command `key` values
use the canonical function-key grammar (`F1`–`F24` uppercase with `C-`/`A-`/
`C-A-` prefixes); malformed/lowercase aliases are rejected on load instead of
being silently retained, valid `F8`-style bindings dispatch through live
rawkey and script `key F8` paths (e.g. `F8` -> `shell command in buffer`),
and `C-h k` describe-key resolves them through the profile binding surface
rules; `tests/080-m8-feedback-close.sh`, `084-m8-describe-ui.sh`,
`085-profile-config.sh` and `test-keys.sh` cover these paths. Profile
`bindings[]` entries may also carry optional `surfaces[]` scopes (for example
Top profile `q` -> `quit` on `processes` only), leaving prompts/overlays and
other surfaces to their local keys while `quit` keeps the context service alive
for reattach; `tests/231-profile-scoped-bindings.sh` covers this behavior.

`A-x` (and `A-x` as an alias token) opens the execute overlay when no host
prompt is active. `format_alt_token` emits `A-<letter>` for real Alt+letter
(so real Alt+x opens the overlay) and `A-/` for real Alt+/ (completion),
while preserving `A-<`/`A->`, `A-%` (query replace) and `C-x C-r` (redo). Script
`--send-key` / `key` accepts `A-x`, `A-x`, `A-%`, `A-%`, `A-/` and `C-x C-r`;
`C-x C-r` remains the redo alias in core/scripts, while live Alt+/ tokenizes
`A-/` and runs `complete`.

Execute overlay behaviour and matching (Electron `js/exec.mjs` oracle):

- Typing filters all commands incrementally: needle words (lowercase, split on
  spaces) must prefix command words in order, each against the next matching
  word after the previous hit (`a b` matches `... a ... b ...`; `pane` also
  matches `dir open other pane` at rank 1). Empty needle lists all commands.
- Order: rank 0 (every needle word prefixes the command word at the same
  leading position) before rank 1, alphabetical inside each rank, and recent
  command history promotes only within the command's own rank group (newest
  first; consecutive duplicates are collapsed). History is per host window,
  newest-first, capped at 64, and is never service context state.
- Selection: Up/Down and `C-n`/`C-p` move the highlighted row clamped within
  the current results (no wrap past first/last); printable text, shared prompt
  cursor editing (Left/Right/Home/End/Backspace/Delete/`C-w`; `C-u` is the
  universal-argument prefix) and
  `Space` edit the needle and reset selection to the first result. Enter runs
  the selected command; Escape or `C-g` cancels without any request/mutation.
- Rendering: the execute UI is pane-local like Electron Bred's execute buffer
  (M7-T14 follow-up): it draws and clips strictly inside the active service
  pane's content rectangle (inside the pane rect, below the pane top
  modeline/Dir header chrome and no tab bar, inside the pane's left divider boundary, never over the task/status
  chrome, other split panes or the pane focus top bar), and sizes its
  header/list/selection scrolling to that
  pane's rows and columns. With no service pane (core mode / legacy local) it
  uses the window content area. The pane-local area mimics Electron Bred's
  execute buffer: the list starts at row 0 with command names shown in Bred's
  canonical capitalized form (each word capitalized, e.g. `Open File`); the
  typed needle words are drawn over the first visible result's command words
  in the theme's nb0 blue (`pal->syntax[SYN_TYPE]`) using the Bred `overlay()`
  alignment text, with no separate input field or prompt fill (when nothing
  matches, row 0 shows the typed needle in that accent colour), and the current
  row is marked by selection fill only (no ordinal, key bracket, or description clutter) in
  both service and core modes; the focused pane modeline shows the overlay identity
  (`Execute`, or `Describe Command` for describe-command) with no underlying
  dir/busy/Code controls, and the top echo bar is not used for the title.
  The log-safe `host_status` diagnostic retains `Execute: <needle>` (or
  `Execute` when empty). Up/Down and `C-n`/`C-p` keep the selection
  clamped to the filtered results and visible within the pane's result rows;
  wheel/touchpad scrolling moves the selection within that pane instead of
  scrolling the underlying pane. Result rows are clickable/hit-tested only
  inside the active pane: a click selects and runs that row (logging
  `source=pointer`), the pointer cursor becomes the hand cursor only over a
  result row in that pane, header/blank clicks are consumed, and clicks outside
  the content rectangle fall through to normal pane focus/tab handling.
  Switching focus to another pane while the execute prompt is active moves the
  overlay to that pane's content rectangle and immediately re-filters against
  the newly focused surface/mode. Additive logs: `host_prompt`/`host_prompt_cursor`
  as before plus `execute_overlay active=... kind=execute needle="..."
  count=N selection=i command="..." results="name|..." pane=<id|-> x=... y=...
  w=... h=... event=open|edit|select|submit|cancel mode=...`, where
  `x`/`y`/`w`/`h` are the device-pixel clipped overlay rectangle; every execution
  logs `host_command kind=execute command="..." source=prompt|pointer|direct
  context=service|core ok=0|1 result=... response_ok=... seq=... reason=...` and
  `host_prompt_result kind=execute action=submit|run|cancel command="..." ok=...
  source=prompt|pointer|direct context=... result=...` (escaped, secret-safe).

Script commands (service client mode; existing script commands unchanged):

- `command list` — logs deterministic alphabetically sorted
  `host_command_list index=N name="..." key="..." contexts=service|core|service,core
  description="..."` plus summary count.
- `command run <name>` — direct execute of a canonical command name; logs
  `source=direct action=run`; unknown names fail the script step.
- `command open [needle]` — opens the execute overlay, prefilled with the
  optional needle.
- `command select <index|name>` — selects a 0-based index (clamped) or exact
  canonical name within the current filtered results.
- `command next` / `command prev` — move overlay selection clamped.
- `command submit` — run the selected command (same as Enter).
- `command cancel` — close the execute overlay without running anything.

M7-T12 registers the theme commands `light mode` and `dark mode` (exact
Electron Bred names from `js/welcome.mjs`) plus `toggle theme`; see the M7-T12
section below. The execute overlay is window UI only; it adds no service
context state and does not alter canonical v0 contracts.

## M7-T10 — pane/frame terms, pane keys, and Dir sort time/toggle

Terminology (matching Electron Bred, with the wire schema unchanged):

- **Frame** — a vertical split / side-by-side column (vertical divider). Native
  host `C-x 3` and commands `split frame`/`frame split` create this as the
  native extension corresponding to Electron Bred frames; service layout
  schema uses `kind:"split"` with `orientation:"vertical"` and `kind:"pane"`
  leaves, unchanged from M3-T6.
- **Pane** — a horizontal split / stacked row (horizontal divider). Native host
  `C-x 2` and command `split` create this, matching Electron `C-x 2`/`split`;
  wire layout `orientation:"horizontal"`.

Host keys and script/command actions:

- `C-x 0` sends service `pane` `action:"close"` for the active pane (layout
  collapse and deterministic neighbor focus are service-owned, M7-T9); `C-x 1`
  sends `pane` `action:"max"` (all other panes close, one pane remains).
- `C-x 2` sends `pane split orientation:"horizontal"` (panes stacked top/bottom);
  `C-x 3` sends `pane split orientation:"vertical"` (frames side-by-side).
- Script `pane split <orientation> [view]` keeps explicit orientation and its
  existing default (`vertical` when omitted) for M3-T6 compatibility; script
  `pane close [pane]` and `pane max [pane]` pass through to the service (no
  pane argument targets the active pane), `pane focus <pane>` is unchanged,
  and `pane resize <split> <ratio>` / `pane resize-pane <pane> <ratio>` send
  validated split resize requests. Pointer drags on rendered split dividers
  use the same `pane action:"resize"` path (ratio requests with split paths
  `root`/`root.0`/... from the deterministic edit-role service op).
- Command registry actions remain consistent with Electron terms: `split` =
  horizontal top/bottom pane, `split frame`/`frame split` = vertical
  side-by-side frame, `pane close`/`pane max` = service close/max, with key
  labels `C-x 2`/`C-x 3`/`C-x 0`/`C-x 1`.
- Focused Dir `s t` sends `dir` `action:"sort"`, `value:"time"` with
  `toggle:true` (M7-T6 service time sort); repeated `s n`/`s s`/`s t` send
  `toggle:true` when the same field is pressed again, flipping asc/desc like
  Electron `sortBy` (switching fields sends the bare value so the service
  default/canonicalization applies: legacy `name`/`size`/`time` normalize to
  `name-asc`/`size-asc`/`time-desc` in `listing.sort`, e.g. first `s s` from
  another field lists `size-asc`, repeated `s s` flips to `size-desc`).
  Directories and files are intermingled in one sorted list by the requested
  field/direction (no dirs-first grouping, matching Electron Bred's single
  `co.sort`; equal size/mtime keys tie by entry name ascending then path).
  The focused Dir view id is preserved on every sort request. `s b`/`s h`
  send `dir` `show-backups`/`show-hidden` and share the same pending `s`
  prefix.

Headless Weston M7-T10 section covers `C-x 0` close collapse/focus, `C-x 1` max
leaving one pane, last-pane close rejection (`last_pane`, no mutation/seq bump),
`C-x 2` top/bottom pane rects, `C-x 3` left/right frame rects, script
`pane split` explicit orientation plus `pane close [pane]`/`pane max`, command
registry split/frame split/pane close/pane max, focused Dir `s n`/`s s`/`s t`
sort requests with `toggle:true` and repeated direction toggles (canonical
listing sort `time-desc`/`time-asc`, `name-asc`/`name-desc`,
`size-asc`/`size-desc`), PPM change/ink checks, and
capability-token non-leak.

## M7-T12 — host color themes and named palettes

The renderer draws through `host_palette(h)`, generated from the single shared
palette registry in `syntax/palette/palette_data.h` (also consumed by the
tree-sitter bridge in `syntax/host_bridge.c`). The registry contains 16
built-in palettes across eight families in stable id order: Solarized dark
(legacy `dark` / `solarized-dark`, id 0) and light (legacy `light` /
`solarized-light`, id 1), modern dark/light (`modern-dark`/`modern-light`,
ids 2/3), gruvbox dark/light (`gruvbox-dark`/`gruvbox-light`, ids 4/5),
Catppuccin Mocha/Latte (`catppuccin-mocha`/`catppuccin-latte`, ids 6/7), Nord
dark/light (`nord-dark`/`nord-light`, ids 8/9), Tokyo Night/Day
(`tokyo-night`/`tokyo-day`, ids 10/11), Kanagawa Wave/Lotus
(`kanagawa-wave`/`kanagawa-lotus`, ids 12/13), and Everforest dark/light
(`everforest-dark`/`everforest-light`, ids 14/15). Solarized preserves all
existing default dark/light renderer bytes and PPM/tests; modern is a neutral
layered accessible family (GitHub Primer-like surfaces, white/neutral
dark/light backgrounds, not cream); the six theme packs add warm/earthy
Gruvbox, soft pastel Catppuccin, arctic Nord, blue/purple Tokyo Night/Day,
ink/beige Kanagawa, and forest Everforest dark/light anchors (e.g. Gruvbox
`#282828`/`#fbf1c7`, Catppuccin `#1e1e2e`/`#eff1f5`, Nord
`#2e3440`/`#eceff4`, Tokyo `#1a1b26`/`#e1e2e7`, Kanagawa
`#1f1f28`/`#f2ecbc`, Everforest `#2d353b`/`#f3ead3`). The same
family/mode drives UI slots, lexical syntax (`HostPalette.syntax`), Markdown/
Man/VC/top/Dir/Code/prompts/overlays/tabs/top bar/gutters, and tree-sitter
token classes via `trich_host_palette_get_id()`; there is no independent
tree-sitter palette table. JSON mirrors/metadata live in
`syntax/palette/{solarized_tokens,modern_tokens,themes_tokens,palette_ui}.json`
and are checked against the C registry by `syntax/palette/check_palette.py`
(JSON/C parity for all 16 palettes, WCAG contrast against every background,
pairwise distinctness, duplicate-color checks, modern neutral-light check).
The legacy table below documents the four original palettes; all 16 use the
same `active_line == cursor == gutter_active_fg` orange-accent relation and
40%-blended `active_line_dim` rule, and Test Buf's native Theme Palette card
shows every new theme name/roles/swatches/hex live. `prompt_bg` is also
the host mapping for the Bred shell/compile busy background `--clr-busy`
(`--clr-fill-aux-light`): Solarized dark `#084048` / light `#e8ead8` match
Bred exactly; the non-Solarized palettes derive a distinct accent-tinted
field fill (modern dark `#132942` / light `#e9eff6`). Non-Solarized UI fills
follow a checked surface hierarchy (chrome/status/gutter one clear step from
canvas, field/selection tinted and distinct, overlay/diff washes visible)
while syntax tokens and the Solarized canvas/status/prompt/selection/diff
roles stay unchanged. `pane_divider` mirrors `text_dim` (Bred
`--clr-text-light`) so interior pane separator lines and the matching rule
under the top echo/status bar stay readable; default status/echo text uses
`text_primary` (Bred `--clr-text`) so glyph descenders/underscores stay
distinct from that rule.

A theme is per host window/session only: no persistence, no service context/
`apply` request, no seq bump, and no change to canonical v0 `.state`/`.frame`/
`.trace` or Dir/Code metadata. Host palette identity is `Host.palette_id`
(family + polarity); `host_theme_is_light`/`host_theme_mode_name`/
`host_theme_family_name` provide polarity/palette helpers and visual/assist
cache keys include the palette id so switching invalidates redraw/hash/cache
state without reparsing theme-independent syntax spans.

| Palette field | Solarized dark (`dark`) | Solarized light (`light`) | Modern dark (`modern-dark`) | Modern light (`modern-light`) |
| --- | --- | --- | --- | --- |
| `background` | `#002b36` | `#fdf6e3` | `#0d1117` | `#ffffff` |
| `status_bg` | `#15414b` | `#eee8d5` | `#27292d` | `#eaeaea` |
| `status_border` | `#586e75` | `#93a1a1` | `#30363d` | `#d0d7de` |
| `prompt_bg` | `#084048` | `#e8ead8` | `#132942` | `#e9eff6` |
| `prompt_border` | `#268bd2` | `#268bd2` | `#58a6ff` | `#0969da` |
| `pane_divider` | `#839496` | `#657b83` | `#8b949e` | `#57606a` |
| `tab_bg` | `#15414b` | `#eee8d5` | `#27292d` | `#eaeaea` |
| `tab_bg_focused` | `#083e55` | `#cbe1df` | `#183960` | `#d1deee` |
| `pane_focus_border` | `#268bd2` | `#268bd2` | `#58a6ff` | `#0969da` |
| `pane_focus_top` | `#268bd2` | `#268bd2` | `#58a6ff` | `#0969da` |
| `text_primary` | `#93a1a1` | `#586e75` | `#c9d1d9` | `#24292f` |
| `text_dim` | `#839496` | `#657b83` | `#8b949e` | `#57606a` |
| `text_emph` | `#fdf6e3` | `#002b36` | `#f0f6fc` | `#1f2328` |
| `tab_text` | `#839496` | `#657b83` | `#8b949e` | `#57606a` |
| `cursor` | `#dc322f` | `#dc322f` | `#ffa657` | `#bc4c00` |
| `dir_selected_bg` | `#083e55` | `#cbe1df` | `#183960` | `#d1deee` |
| `code_selected_bg` | `#083e55` | `#cbe1df` | `#183960` | `#d1deee` |
| `selection_bg` | `#083e55` | `#cbe1df` | `#183960` | `#d1deee` |
| `diff_add_bg` | `#10585b` | `#cedbcb` | `#103713` | `#d2f0db` |
| `diff_del_bg` | `#842f32` | `#f3bbad` | `#561c19` | `#f6e4e6` |
| `diff_replace_bg` | `#243e2b` | `#efe0b6` | `#342a0f` | `#f2e7d7` |
| `overlay_bg` | `#15414b` | `#eee8d5` | `#27292d` | `#eaeaea` |
| `overlay_border` | `#268bd2` | `#268bd2` | `#58a6ff` | `#0969da` |
| `overlay_selected_bg` | `#083e55` | `#cbe1df` | `#183960` | `#d1deee` |
| `active_line` | `#dc322f` | `#dc322f` | `#ffa657` | `#bc4c00` |
| `active_line_dim` | `#582e33` | `#f0a89b` | `#6e4d31` | `#e4b799` |
| `gutter_bg` | `#15414b` | `#eee8d5` | `#27292d` | `#eaeaea` |
| `gutter_fg` | `#839496` | `#657b83` | `#8b949e` | `#57606a` |
| `gutter_border` | `#244d56` | `#efe9d8` | `#53595f` | `#cecfd1` |
| `gutter_active_bg` | `#002b36` | `#fdf6e3` | `#0d1117` | `#ffffff` |
| `gutter_active_fg` | `#dc322f` | `#dc322f` | `#ffa657` | `#bc4c00` |
| `gutter_active_dim_fg` | `#268bd2` | `#268bd2` | `#58a6ff` | `#0969da` |
| `dir_dir` | `#2aa198` | `#2aa198` | `#79c0ff` | `#0969da` |
| `dir_file` | `#859900` | `#859900` | `#7ee787` | `#1a7f37` |
| `dir_link` | `#6c71c4` | `#6c71c4` | `#d2a8ff` | `#8250df` |
| `dir_link_broken` | `#dc322f` | `#dc322f` | `#ff7b72` | `#cf222e` |

Close `x` controls use regular text tokens (todo 172/titlebar icon weight):
the window titlebar controls use `text_primary` like the other titlebar icons,
while modeline and Dir header close `x` follow focused `text_emph` / unfocused
`text_primary`; red `syntax[SYN_ERROR]` is reserved for actual
errors/attention and is never used for close controls.

Modern contrast (checked in `syntax/host_bridge_check.sh` and
`syntax/acceptance_check.sh`): syntax token minimum contrast 5.16:1
(modern-dark) and 4.63:1 (modern-light) against primary+extra backgrounds,
with pairwise token RGB distance >=35.6 and >=29.1; modern body
`text_primary`/`text_emph` >=12.26:1 / >=14.65:1, secondary text >=4.74:1 /
>=5.31:1, and Dir accents >=7.51:1 / >=5.03:1. Solarized dark/light token
minimum contrast remains 3.74:1 / 3.57:1 (threshold 3.5:1). Modern background
is `#0d1117`/`#ffffff` with `#27292d`/`#eaeaea` layered status/gutter fills
and `#132942`/`#e9eff6` accent-tinted input fields; `check_palette.py`
additionally enforces surface contrast/distinctness bounds for every palette
including text-on-fill contrast.

Active-line underline and cursor follow Bred parity (todo 164): focused
editable panes use the same orange as the focused current-line gutter number
(`active_line == cursor == gutter_active_fg` in all 16 palettes), while
inactive editable panes use `active_line_dim`, derived as 40% of that orange
blended over the background. This replaces the old blue cursor/active-line
(`#268bd2`/`#58a6ff`/`#0969da`) and the earlier red-tinted/washed-out Solarized
`#6e2f33`/`#ed9489` underline values. `gutter_active_dim_fg` (the inactive-pane
current-line gutter number) intentionally stays the documented dim blue
`#268bd2`/`#58a6ff`/`#0969da`; no new palette field or theme-engine change is
added, and Solarized selection/diff/other UI tokens are unchanged; the
non-Solarized surface hierarchy above intentionally tunes selection/diff/fill
UI tokens for contrast. Prompt-panel/goto-line
cursors reuse `pal->cursor`, so they also render orange. Checked focused/inactive
underline contrasts: `#dc322f` on Solarized dark `#002b36` 3.25:1, on light
`#fdf6e3` 4.29:1; modern dark `#ffa657` on `#0d1117` 9.77:1; modern light
`#bc4c00` on `#ffffff` 5.03:1; inactive dims 1.325:1 / 1.81:1 / 2.50:1 / 1.82:1
(Solarized dark 40% blend `#582e33` legitimately sits just under the former
1.4 floor, so `check_palette.py` uses a documented 1.3:1 inactive decorative
underline floor and records measured values in its PASS summary). Relations
are enforced in `syntax/palette/check_palette.py`,
`host-wayland/tests/host_unit_tests.c`, `tests/177-active-line-color.sh`, and
`tests/196-active-line-cursor-orange.sh` (core-local + service editable PPM
probes across dark/light/modern-dark/modern-light, split focus swap, live theme
switch, partial/full redraw parity, cursor geometry, gutter-number color
parity, and token/secret non-leak).

Photorealism/behavior notes: focused Dir rows, Code selected-row state (action chips/metadata; no row-bg highlight), host prompts
(status fill + top border), execute/session-picker overlays, attention buffer, pane
focus top bar, dividers, split panes, zoom and cursor all use the active
palette. The shared palette table retains `tab_bg`/`tab_bg_focused`/`tab_text`
for the todo 124 theme baseline, but the host no longer draws any area tab bar
(todo 157); Dark diff backgrounds equal the dark background on Solarized so
existing render output stays byte-identical; modern dark/light draw visible
diff add/delete/replace fills (`diff_add_bg`/`diff_del_bg`/`diff_replace_bg`)
for Code and VC rows. Every interior pane boundary draws Bred `.paneWW`'s
thin 1px `pane_divider` line (`text_dim` / `--clr-text-light`): a pane's right
edge when a neighbor is to its right and its bottom edge when a neighbor is
below, across vertical/horizontal splits, focused/unfocused panes, and under
pane-local overlays/prompts (`tests/214-pane-divider-always.sh`). Outer pane
edges (including the outer bottom row and the Assist sidebar boundary/footer)
stay clear so no stray line runs above the actual bottom or over Assist
entries. The top echo/status bar also draws this same
`pane_divider` 1px rule along its bottom edge (active prompt keeps its
`prompt_border` accent and hot-yell keeps its red rule behind the text).
Current-pane emphasis is `pane_focus_top` (height
`round(0.2 * font_px * scale)`, minimum 1px, clamped to pane) drawn after
pane-local overlays/prompts so overlays cannot erase it. Focused panes draw no
left outline (`pane_focus_border` remains a palette field only); separator
lines appear only on interior pane boundaries between panes.

Input/flags/commands/script/logs/options:

- `--theme` accepts legacy `dark|light` (Solarized aliases), all eight family
  names (`solarized`, `modern`, `gruvbox`, `catppuccin`, `nord`, `tokyo`,
  `kanagawa`, `everforest`), canonical named variants (`solarized-dark|light`,
  `modern-dark|light`, `gruvbox-dark|light`, `catppuccin-mocha|latte`,
  `nord-dark|light`, `tokyo-night|day`, `kanagawa-wave|lotus`,
  `everforest-dark|light`), and generic `<family>-<dark|light>` aliases;
  unknown values are rejected before display with exit 2 and an
  `unsupported --theme` message. `solarized-*` aliases normalize to the legacy
  `dark`/`light` log names; named families log `theme=<canonical_id>`.
- Commands in the M7-T14 registry (service and core, runnable via `A-x`, script
  `command run ...`, or direct execution; no new default key bindings):
  `dark mode` / `light mode` switch polarity within the active palette family,
  `toggle theme` flips polarity within the active family,
  `modern theme` / `solarized theme` / `gruvbox theme` / `catppuccin theme` /
  `nord theme` / `tokyo theme` / `kanagawa theme` / `everforest theme` switch
  family preserving polarity, and `next theme` / `previous theme` cycle the 16
  built-in palettes. `A-x light` still filters uniquely to `light mode`.
- Script command: `theme <legacy|family|canonical|generic alias>|toggle|next|
  previous`. `theme dark|light` stay legacy Solarized aliases; `toggle` flips
  polarity in the active family.
- No `--theme` option persists between sessions: a new host session starts at
  Solarized dark (or the profile/global `core.theme.palette` +
  `core.theme.mode` options), unaffected by another session's switches.
- Options overlay adds the dynamic built-in `core.theme.palette` enum
  `[solarized, modern, gruvbox, catppuccin, nord, tokyo, kanagawa, everforest]`
  (default Solarized, host family effective value) alongside
  `core.theme.mode` `[dark, light]`. `Enter` toggles either option immediately
  with redraw and `host_theme ... source=options` (palette cycles through all
  eight families); profile/global layer precedence (`init > profile > global >
  default`) and the `option_changes` bridge map are preserved. Profile startup
  applies `core.theme.palette` + `core.theme.mode` together (`--theme`
  overrides both); invalid values warn and are ignored.
- Additive logs: `info host_theme theme=dark|light source=flag|command|script|
  options|profile` (exact legacy contract) for Solarized; for named palettes
  `theme=<canonical_id>` plus `palette=<family> mode=dark|light` fields.
  `host_status` keeps the quoted `text="..."` and appends `theme=<name>`
  (default Solarized unchanged); named families add additive
  `palette=<family> mode=...`. `host_assist` logs the canonical theme name and
  its cache key changes with palette id. Window-state bridge keeps legacy
  `"theme":"dark|light"` polarity and adds additive `"theme_palette":"<family>"`
  (`solarized|modern|gruvbox|catppuccin|nord|tokyo|kanagawa|everforest`);
  `option_changes` carries palette/mode layer edits for the generic launcher
  store.
- `A-x` theme changes redraw immediately, reuse shm buffers, invalidate
  visual/assist hashes, and leave service state/seq and canonical v0 outputs
  untouched.

M7-T14's split-pane headless checks extend the execute overlay coverage:
`open-dir .` + `pane split vertical parser.go` produces a Dir left pane and an
editable right pane; `A-x` in the right pane renders only in that pane's content
rectangle (left pane/area-tab chrome unchanged in PPM, focus border preserved,
overlay fill/border/size logged), focusing the left pane relocates the overlay
and changes the filtered mode/results, wheel/selection stays within the pane
rows, and a pointer click on a result row runs it with `source=pointer` while
clicks/pointers outside the pane do not hit the overlay.

Headless Weston M7-T12 section covers default-dark background/top-bar/status
PPM probes, `--theme light` core and service PPM probes (light background/fill
and readable base01/base00 ink, no dark bar/background leftovers), `A-x light
mode`/`dark mode` in core and service (byte-equal revert to dark), command
list/filter/select/submit for `light mode`/`dark mode`/`toggle theme`, script
`theme dark|toggle|light`, PPM toggle/revert equality checks, additive
`host_theme`/`host_command`/`host_status theme=` checks, light focused Dir
selected row, Code `diff-add`/`diff-del` rows (selected-row bg removed), host prompt status
fill/border, execute overlay fill/border/selection, split panes/divider/focus
border/tab fill, zoom in/out, per-session (new host defaults dark after a light
script), light scenario canonical v0 contracts unchanged, focused-pane top nb0
bar in single-pane core/service and split layouts (active pane only, preserved
under overlays, moved on pane focus; dark and light), and token non-leak.
`tests/155-color-themes.sh` covers modern + all six extended families
(gruvbox/catppuccin/nord/tokyo/kanagawa/everforest dark+light) flag/alias/
unknown rejection, script/`A-x` palette switching (family/mode/cycle/filter),
Options `core.theme.palette`/`core.theme.mode` toggles and bridge metadata,
profile/global palette precedence + `--theme` override (including a new
family profile), per-session isolation, `--no-syntax`, extended background/
top-bar PPM probes, and modern palette PPM probes across editor tree-sitter/lexical,
Dir/selected rows, split panes/divider/focus top bar, execute overlay and
open-file prompt, Man, Markdown, Code diff rows (selected-row bg removed), VC diff/log,
top/processes, Assist sidebar/footer, and token non-leak.

## M7-T13 — token-span renderer + bounded lexical fallback

**Honest baseline, not tree-sitter.** This section is a bounded lexical
fallback and an engine-independent token-span renderer: a deterministic
table/spec scanner in `wayland-host.c` (no new dependencies), not a parser and
not an AST/grammar highlighter. Tree-sitter integration is M7-T18 (blocked on
the owner); M7-T21 continues the syntax pilot separately. The span model
(`SyntaxSpan {start,end,class}` per source line) is engine-independent so a
future tree-sitter engine can replace the fallback without changing the
renderer, cache, palette, `--no-syntax` or logs.

### Renderer and exact-shape contract

The renderer still shapes each **expanded** line once with the same HarfBuzz
call/order as before (`hb_buffer_add_utf8` + `hb_shape` then FreeType glyph
blending); token boundaries never split shaping. `expand_line_ex` performs the
existing tab/CR/C0/DEL expansion byte-for-byte and records `expanded byte ->
source byte`; each glyph's HarfBuzz cluster byte is mapped through that table
(clamped) to the source token span, and the glyph is blended with that class's
RGB foreground. Cursor x/y, point columns, status/meta/title/overlay/prompt
drawing, row selection/diff backgrounds, ink/buffer_ink stats and all
non-buffer drawing are unchanged. Plain/unknown-language lines, `--no-syntax`
and degraded lines use the original `expand_line` + `draw_text_run` path, so
legacy dark/light PPMs and plain text pixels remain byte-identical (verified
against pre-change PPMs). Theme switches recolor from cached spans without
re-lexing (cache key excludes theme).

### Token classes and palette mapping (shared registry)

Palette fields live in the shared registry (`syntax/palette/palette_data.h`,
mirrored by `syntax/palette/palette_ui.json`) with `HostPalette.syntax` for
lexical fallback and `trich_host_palette_get_id()` for tree-sitter classes.
Solarized dark/light preserve the legacy Electron Solarized lexical mapping
and the M7-T25 tree-sitter token palette; modern dark/light use the same
accessible token colors for lexical and tree-sitter classes. Diff colors keep
classic unified-diff semantics (green add, red del, yellow header, blue hunk,
text_primary context) and M7-T12 row-background fills remain separate.

| Class | Solarized dark | Solarized light | Modern dark | Modern light |
| --- | --- | --- | --- | --- |
| `plain` | `#93a1a1` | `#586e75` | `#c9d1d9` | `#24292f` |
| `comment` | `#d33682` | `#d33682` | `#8b949e` | `#57606a` |
| `keyword` | `#2aa198` | `#2aa198` | `#ff7b72` | `#cf222e` |
| `string` | `#859900` | `#859900` | `#7ee787` | `#116329` |
| `number` | `#6c71c4` | `#6c71c4` | `#79c0ff` | `#6639ba` |
| `type` | `#268bd2` | `#268bd2` | `#56d4dd` | `#1b7c83` |
| `function` | `#cb4b16` | `#cb4b16` | `#d29922` | `#953800` |
| `constant` | `#b58900` | `#b58900` | `#f2cc60` | `#7d4e00` |
| `regexp` | `#268bd2` | `#268bd2` | `#a5d6ff` | `#0550ae` |
| `preprocessor` | `#839496` | `#657b83` | `#d2a8ff` | `#8250df` |
| `operator` | `#93a1a1` | `#586e75` | `#ffa657` | `#5a3e1b` |
| `error` | `#dc322f` | `#dc322f` | `#f85149` | `#b31d28` |
| `diff_add` | `#859900` | `#859900` | `#7ee787` | `#116329` |
| `diff_del` | `#dc322f` | `#dc322f` | `#f85149` | `#b31d28` |
| `diff_header` | `#b58900` | `#b58900` | `#f2cc60` | `#7d4e00` |
| `diff_hunk` | `#268bd2` | `#268bd2` | `#79c0ff` | `#6639ba` |
| `context` | `#93a1a1` | `#586e75` | `#c9d1d9` | `#24292f` |

Tree-sitter token classes (all four modes; Solarized values preserve the
existing bridge palette exactly, modern values match modern lexical classes):

| Token class | Solarized dark | Solarized light | Modern dark | Modern light |
| --- | --- | --- | --- | --- |
| `plain` | `#93a1a1` | `#586e75` | `#c9d1d9` | `#24292f` |
| `comment` | `#d84d8e` | `#657b83` | `#8b949e` | `#57606a` |
| `keyword` | `#2aa198` | `#1b6ea3` | `#ff7b72` | `#cf222e` |
| `string` | `#859900` | `#5d7810` | `#7ee787` | `#116329` |
| `number` | `#7d81c8` | `#7f6d10` | `#79c0ff` | `#6639ba` |
| `type` | `#268bd2` | `#1d7e7b` | `#56d4dd` | `#1b7c83` |
| `function` | `#d1602f` | `#cb4b16` | `#d29922` | `#953800` |
| `variable` | `#839496` | `#073642` | `#e6edf3` | `#0a3069` |
| `constant` | `#b58900` | `#d33682` | `#f2cc60` | `#7d4e00` |
| `regexp` | `#66abd7` | `#6c71c4` | `#a5d6ff` | `#0550ae` |
| `preprocessor` | `#b07bd0` | `#893267` | `#d2a8ff` | `#8250df` |
| `meta` | `#9899cd` | `#465892` | `#bc8cff` | `#9a1b8f` |
| `operator` | `#c0c0c0` | `#425f68` | `#ffa657` | `#5a3e1b` |
| `error` | `#e04a45` | `#dc322f` | `#f85149` | `#b31d28` |

### Language detection and lexer scope

Detection is filename/title based (case-insensitive), with basename and
`.cmake.in` suffix rules before extension fallback: Go (`.go`); C/C++
(`.c .h .cc .cpp .cxx .hh .hpp .hxx .inl .m .mm`); JavaScript/TypeScript
(`.js .mjs .cjs .jsx .ts .tsx .mts .cts` -> `js`); Python (`.py .pyw .pyi`);
JSON (`.json .jsonc .json5`); SQL (`.sql`); HTML (`.html .htm .xhtml`);
CSS (`.css`); XML
(`.xml .xsl .xslt .xsd .svg .rss .atom .plist .csproj .vcxproj .props
.targets`); Make basenames `Makefile`/`GNUmakefile`/`makefile`/`BSDmakefile`
(case-insensitive) and extensions `.mk .mak .make`; CMake basename
`CMakeLists.txt` (case-insensitive) and extensions `.cmake`/`*.cmake.in`;
shell (`.sh .bash .zsh .ksh .dash`, `bashrc`, `.bashrc`, `zshrc`, `.zshrc`,
`.profile`); Markdown (`.md .markdown .mdown .mkd`); diff/patch (`.diff
.patch`); unknown -> `plain`/unsupported. Code external-stream rows use their
row `kind`/unified-diff markers (`diff-header`, `diff-hunk`, `diff-add`,
`diff-del`/replace, `diff-context`) without changing Code row
selection/actions/metadata.

The scanner handles line comments (`//`, `--`, Python/shell/Make/CMake `#`,
shell shebang as preproc), C-style and SQL `/* */` block comments carried
across lines, single/double strings, Go raw backticks, JS template literals,
Python triple-quoted strings including prefixes, shell single/double quotes
carried across lines, JS regexp heuristics, C preprocessor lines (`#` after
leading whitespace), Markdown headings/quotes/lists/inline code/fenced blocks
carried across lines, and unified diff lines. New language fallbacks:
SQL handles `--`/`/* */` comments, doubled-quote single/double strings, and
case-insensitive keyword/type/constant tables; Make handles `#` comments,
quotes, `$(...)`/`${...}`/`$@` variable references, directives
(`define`/`include`/`ifeq`/`ifdef`/`else`/`endif`/`export`/`override`/...),
and `.PHONY`/special-target constants; CMake handles `#` comments,
single/double strings (double-quoted carry across lines), command keywords
(`if`/`elseif`/`else`/`endif`/`foreach`/`endwhile`/`function`/`macro`/`set`/
`include`/`find_package`/`add_executable`/`add_library`/
`target_link_libraries`/`project`/`option`/`message`/...), and
`true`/`false`/`on`/`off` constants; CSS handles `/* */` block comments (and
`//` extras), strings, numbers with units, hex colors, functional/color calls,
property names and custom properties, selectors, at-rules and `!important`;
brace depth carries across lines, and CSS has no line-comment token (`Comment
Token: Line` empty, block `/* ... */`) while brace smart indent and
comment-region no-op semantics stay unchanged; HTML/XML markup has a basic
fallback for
`<!-- -->` and CDATA carried across lines, tags as `type`, attributes as
`function`/variable class, attribute strings, doctype/entities as constants,
and processing instructions as preproc. It classifies keywords/types/builtins/
constants, numbers, identifiers (declaration/call/property/type heuristics),
operators/punctuation and error-free plain text. It is a lexical fallback: no
grammar/AST validation, no nested comments, no shell heredoc tracking, no
JSX/TS type grammar, no CMake bracket arguments/generator expressions, no
HTML embedded CSS/JS injection or multi-line tag state, and heuristic
function/type/property/regexp classification; broken/unterminated input is
bounded and degrades safely. Production service mode uses the tree-sitter
spans whenever the bridge is ready.

### Bred-compatible first-line mode detection (todo 149)

Editable effective mode/language is filename/title detection first, with a
Bred `modeFromFirstLine`-compatible fallback **only** when filename detection
is unknown or plain/text (so `.sh` with a Python shebang stays Shell, `.py`
with `#!/bin/sh` stays Python, `Makefile`/`.md`/`.js` are unchanged, while
no-extension `script` and `.txt` files can be promoted). The pure host helper
`syntax_detect_first_line` scans only a bounded first line (4 KiB, CRLF
tolerant, NUL/control/invalid-UTF-8 safe, UTF-8 boundary truncation, no full
file copy) in Bred order:

1. JavaScript firstLine regex `^#!.*\b(node|gjs)` -> `javascript`/`js`
   (`#!/usr/bin/env node`, `#!/usr/bin/node`, `#!/usr/bin/env -S node`,
   `#!/usr/bin/env gjs`; oracle has no trailing word boundary).
2. Exact byte-0 prefixes: `#!/bin/sh` -> `shell`; `#!/bin/bash` -> `shell`;
   `#!/usr/bin/env bash` -> `shell`; `#!/usr/bin/make` -> `makefile`;
   `#!/usr/bin/env python` -> `python` (prefix match, so `python3` matches).
   Bred gaps are mirrored: `#!/usr/bin/env sh`, `#!/bin/dash`, `#!/bin/zsh`
   do not match, a BOM before `#!` does not match, and leading blank/comment
   lines prevent shebang matching.
3. Emacs modeline `/-\*-\s*(?:mode:\s*)?(\S+).*-\*-/` on the first line,
   value lowercased and accepted only when present in the host mode registry:
   `text`/`plain`, `go`, `c`, `javascript`/`js`, `python`, `json`,
   `shell`/`sh`/`bash`, `markdown`, `diff`/`patch`, `sql`, `html`, `xml`,
   `makefile`/`make`, `cmake`, `css`, `outline` (mapping shown in parity
   table below).
   Unknown keys and the first unknown match are ignored; unlike Bred's
   whole-content regex match this bounded helper intentionally reads line 0
   only, so modelines later in the file are ignored (known bounded difference).

| Bred/oracle mode key | Host mode_key / mode_name / lang | Icon |
| --- | --- | --- |
| `sh` (prefix or modeline alias) | `shell` / `Shell` / `shell` | `shell` (shell kind) |
| `shell` / `bash` modeline aliases | `shell` / `Shell` / `shell` | `shell` (shell kind) |
| `makefile` / `make` alias | `makefile` / `Makefile` / `make` | `letter-m` badge |
| `python` | `python` / `Python` / `python` | `python` badge |
| `javascript` / `js` | `javascript` / `Javascript` / `js` | `javascript` badge |
| `outline` (also native `.outline` extension) | `outline` / `Outline` / `outline` | `letter-o` badge |
| other registry keys | existing `host_mode_from_syntax` projection | existing icon |

The effective language is computed once per view

- modeline/mode metadata, icons, Buffers rows, Assist summary, Describe Buffer
  (`host_mode_info_for_entry`, `host_mode_info_current`,
  `host_mode_info_for_service_pane`),
- syntax highlighting/lexer selection and tree-sitter bridge requests
  (`host_entry_syntax_language`, `host_core_syntax_language`,
  `host_view_buffer_syntax_language`), and
- gutter/token views and core/service render loops.

Service legacy v1 entries already ship full text; negotiated windowed v2
entries now carry additive `buffer.first_line` (bounded 4096-byte derived
metadata, never persisted/logged) so a scrolled/large/inactive windowed view
or restored windowed buffer still detects Shell/Python/Makefile/JS without
shipping full buffer text. Detection is derived, not persisted/mutated; open,
reopen/focus, save-as rename, revert, modified-on-disk reload and restore all
recompute it from fresh buffer text/lines. `tests/181-first-line-mode.sh`
covers the fixture matrix (prefixes, node/gjs, modelines, precedence, CRLF/
BOM/blank/long/safe binary/empty, unknown mode, cwd), core/legacy/windowed/
large/restore/reload/save-as paths, modeline/icon/gutter/syntax/Assist/
Buffers/Describe agreement, dark/light/modern/narrow/scale2 PPMs, and
first-line/content/token non-leak; unit helper parity lives in
`tests/host_unit_tests.c` and Go windowed metadata coverage in
`logic-go/firstline_test.go`.

### Bred Outline mode (`outline mode`, ext/outline parity)

Native equivalent of Bred `ext/outline`: Outline is a host mode/language
(`SYN_LANG_OUTLINE`, `mode_key=outline`, `mode_name=Outline`, `lang=outline`,
icon `letter-o` badge `O`) selected by the native `.outline` extension or by
the Emacs first-line modeline `-*- outline -*-`/`-*- mode: outline -*-`
(filename/extension detection still wins over the modeline fallback).
`.outline` is a native convenience mapping; Bred itself only selects Outline
through the modeline or the command. Command `outline mode` (registered for
editable and core surfaces, no default key; `A-x outline mode`/profile/
`command run`) enables Outline on the focused editable buffer using the same
window-only per-buffer override pattern as ruler/occurrences: it is idempotent
and logs `info outline_command action=set scope=buffer enabled=1 ok=1
source=<src>` plus echo `Outline on`. The override is never persisted,
restored, or included in canonical state; another buffer is unaffected.

Heading line decorators mirror Bred `ext/outline/outline.mjs` exactly and use
the theme palette syntax colors (independent of `--no-syntax` and syntax
token spans) so they recolor on theme change:

| Bred decorator regex | Bred CSS variable (Solarized) | Host palette class |
| --- | --- | --- |
| `/^(\*{6,})/d` | `--clr-syntax5` orange | `SYN_FUNCTION` (`#cb4b16`) |
| `/^(\*{4}\s)/d` | `--clr-syntax4` yellow | `SYN_CONSTANT` (`#b58900`) |
| `/^(\*{3}\s)/d` | `--clr-syntax0` green | `SYN_STRING` (`#859900`) |
| `/^(\*{2}\s)/d` | `--clr-syntax1` cyan | `SYN_KEYWORD` (`#2aa198`) |
| `/^(\*{1}\s)/d` | `--clr-syntax3` violet | `SYN_NUMBER` (`#6c71c4`) |

Bred has no 5-star decorator regex, so 5-star lines keep the default text
color (pinned parity gap); 6+ star runs need no trailing whitespace (bare
`******` is colored), and `\s` follows JS whitespace including NBSP/Zs/BOM.
Heading highlighting applies to non-heading lines as default text color;
modeline/icon/gutter/Assist/Buffers/Describe all report the Outline mode
metadata. The fold range service is implemented natively in Go
(`logic-go/outline.go`, protocol op `outline`, exact Bred
`outlineFoldService` ranges); host command `outline foldable` (service editable
surfaces, no default key) queries the range at point, logs
`info outline_fold action=query ok=1 ... heading_level=... foldable=...
from_line=... from_offset=... to_line=... to_offset=...` and echoes
`Foldable: lines A-B`/`Heading (no body)`/`Not a heading`. The native host has
no generic fold gutter/collapse UI yet, so fold ranges are exposed to
clients/commands/future folding rather than rendered as fold markers. Tests:
`tests/233-outline-mode.sh` (core/legacy/windowed detection, palette PPM
matrix, 5-star/bare-star parity, `outline mode` override, `outline foldable`
query, command/Describe/Buffers evidence, token non-leak),
`tests/host_unit_tests.c` `test_outline_helpers`, and Go `outline_test.go`.

### Cache, dirty invalidation, caps and degrade states

Per-host-window cache (no cross-instance/context state): 128 line/span entries
keyed by document id + language + line number + content hash/length +
predecessor lexer state (+ Code row kind), storing spans and end state;
128 checkpoints every 128 lines hold carried state. Each render scans only the
visible-window lines. If a cached line's content hash changes, entries for that
line and later lines of the same document/language are invalidated from the
dirty line and re-lexed; if a predecessor state changes, affected lines miss
and re-lex. If only a window is available with no cached predecessor/checkpoint
the scanner safely seeds/restarts at normal state. Theme switches hit the cache
(`cache=hit`, `scanned=0`) and recolor without re-lexing.

Hard caps per line/window: source line bytes 4096, display columns 1024, spans
per line 128, scan bytes 65536 and scan time 4 ms per render pass (scan-time
only, not glyph raster time). Deterministic degrade-to-plain states:
`disabled` (`--no-syntax`), `unsupported` (plain/unknown), `budget` (line
bytes/display cols/scan bytes/time), `overflow` (span cap), `invalid` (NUL/C0
controls other than tab/CR, DEL, invalid UTF-8). Degraded lines omit spans and
use the original plain renderer; unterminated comments/strings and broken
syntax remain bounded via carried state and do not crash/hang/OOM.

Flags/commands/logs:

- `--no-syntax` disables coloring (state `disabled`, spans 0, plain pixels).
- M7-T14 registry command `syntax status` (core and service contexts; also
  script `command run syntax status`) logs current enable/flag/language/state/
  cache/span/line/scan/hit/miss/dirty totals and returns `ok` without touching
  service state or seq.
- Additive rate-limited/deduped log on state/theme/cache change:
  `info host_syntax lang=<lang> cache=<hit|miss|partial|none> spans=<n>
  ms=<scan-ms> state=<ok|disabled|unsupported|budget|overflow|invalid>
  lines=<n> scanned=<n> hits=<n> misses=<n> dirty=<n> theme=<dark|light>`.
  `syntax status` logs `info host_syntax_status enabled=... flag=...
  lang=... state=... cache=... spans=... lines=... scanned=... hits=...
  misses=... dirty=... scans=... dirty_total=... theme=...`.

Headless Weston M7-T13 section covers core fixtures Go/JS/JSON/Python/C/diff
(plus shell/Markdown detection) in dark and light with multiple distinct PPM
token colors and distinct comment/string/keyword/number/type/function colors;
multi-line comment/string state; service editable edit dirty invalidation,
save byte-exactness, cursor col/line logs and theme-switch recolor cache hits
(no re-lex, PPM light/dark toggle + revert equality); Code fixture diff row
colors with selection/actions logs; `syntax status`; unterminated
comment/string, broken JS, invalid UTF-8/C0, NUL, deterministic random bytes,
100KB line, wide line and span-overflow degrade states; diff add/del/header/
hunk/context colors; `--no-syntax` and unknown-text PPM byte equality; legacy
plain pixels unchanged; capability token non-leak.

## M7-T22 — opt-in windowed view consumption and legacy fallback

`--windowed-view` makes the service-mode host consume the M7-T16 negotiated
`view_schema:2` bounded windows, `view-only-events` and `view-range` instead
of copying full lines/text. It is opt-in and requires `--socket`; invalid
forms (`--windowed-view=value`, or a client option without `--socket`) are
rejected during argument parsing. Without the flag the host keeps the legacy
v1 attach/render path byte-for-byte (small windowed and legacy PPMs are
identical; existing logs/scripts/canonical contracts are unchanged). The
`trich` launcher forwards `--windowed-view` by default; `--legacy-view`
(or `TRICH_LEGACY_VIEW=1`) is the direct-host-equivalent escape hatch.

### Negotiation and deterministic fallback

In `init_service_client()`, `--windowed-view` calls
`service_client_attach_windowed()` with `view-window-v1` and
`view-only-events` requested and `view_schema:2` offered in the hello.
`service-client.c` parses the hello's `view_schema`, offered `capabilities`
and `negotiated_capabilities` (cap-list safety bound 256 entries) and exposes
them through `service_client_server_view_schema()`,
`service_client_negotiated_schema()`, `service_client_has_negotiated()` and
`service_client_has_offered()`.

- On success the host logs
  `info service_window mode=windowed schema=2 view_only=1`. Normal view updates
  carry no state/frame payloads under view-only events (`service_event ...
  state=0 frame=0`).
- If hello succeeds but the service does not support schema 2 or either
  capability is missing/not negotiated, `attach_windowed` returns the reason
  (`view_schema_mismatch`, `missing_capability_view_window`,
  `view_window_not_negotiated`, `missing_capability_view_only`,
  `view_only_not_negotiated`). The host logs
  `info service_window mode=legacy fallback=1 reason=<reason> schema=<n>` and
  closes/recreates the connection with a plain legacy hello (no capabilities,
  no schema offer), then attaches normally. Failed attaches (bad token, no
  socket) remain hard errors; they are not treated as a fallback.
- The capability token is sent only in hello and is never logged, including in
  fallback/reason/summary logs and test token scans.

### Windowed rendering, actions, caps and degradation

- Window metadata (`start_line`, `line_count`, `content_revision`,
  `dirty_from_line`, `truncated*`, `limits`, `lines`) is parsed per entry;
  `service_entry_line_at(global_line)`, `service_entry_line_count()` and
  `service_entry_content_revision()` map global lines to the bounded window.
  Renderers draw only viewport rows from the window; a missing row inside the
  document draws a deterministic dim `…` marker (past EOF stays blank so small
  windowed PPM equals legacy). `dirty_from_line` is logged, not trusted as
  edit-only: window/syntax keys include `content_revision`.
- Caps: the current service advertises `limits=256/4096/262144/4`
  (lines/line bytes/window bytes/overscan). The client independently clamps
  windows and ranges to 512 lines, 16 KiB per line and 256 KiB total per
  entry/range; a line over its cap is cut at a UTF-8 boundary (service-clipped
  lines arrive ending in `…`; client safety clipping appends deterministic
  `...`). NUL/C0 controls other than tab, DEL and invalid UTF-8 bytes are
  sanitized to spaces/`?` for display only; editing/saving still round-trips
  exact service bytes. The JSON parser bounds response lines at 64 MiB and
  arrays at 1,048,576 items so legacy conflict responses with multi-MB
  canonical state/frame still parse.
- Cursor/selection reveal: after point- or selection-changing windowed
  operations the host sends `view-scroll` with an absolute
  `{"pane":...,"y":target}` when the focused editable point, selected Code row
  or Dir selection is outside the pane viewport. Absolute `y` avoids a stale
  relative scroll after switching to a shorter tab; deliberate wheel/scroll
  keeps relative `dy` and does not snap back. Code `toggle-details` and other
  non-navigation `code-row` actions do not reveal selection (an offscreen
  previously selected row must not yank the viewport away from the toggled
  row); only `move`/`select` reveal the selected Code row. Reveals log
  `info service_reveal kind=cursor|dir|code pane=... view=...`.
- Code/Dir offscreen paths use global metadata rather than the window subset:
  Code selection/Space/row activation use global `selection_row` /
  `row_cursor_row` / row id and refetch after moving (plain Enter opens the
  Code prompt entry for the active session independent of row visibility); Dir selection prefers
  `listing.selection`, toggle-marks filters to pane viewport rows and snapshots
  names before sending per-row `dir mark` requests, and offscreen
  select/mark/reveal/open work from metadata. Legacy behavior is unchanged.
- `view-range` gap fill: `service_client_view_range_fetch()` parses bounded
  `view-range` responses and validates `view_id`, `start_line` and
  `content_revision`; a 6-entry cache is keyed by view/start/revision. The host
  prefetches/fills only missing viewport gaps after budget truncation or
  reveal, never every frame when the window covers the viewport, and never
  renders stale/wrong lines.
- Shared-budget starvation is preserved deterministically: later panes/entries
  can be truncated or empty (inactive views carry metadata with
  `has_window=0`). Truncation/degrade is surfaced in logs, `view-range` fills
  and the concise status suffix `[window incomplete]` only when actually
  degraded (full truncation counts remain in the additive logs).
- Editable pointer click: in windowed mode the host maps the clicked display
  cell locally from the entry/window line text using the host wide/combining
  display-cell helper (`point.offset`/window lines resolve the global line
  start, or read-only `view-point(line, 0)` resolves only line origin when
  needed) and sends the existing `command set-point <offset>`. Whole-column
  `view-point` is a fallback only when line text is unavailable; service
  `view-point` keeps its legacy 1-cell-per-UTF8-step semantics. The host still
  pre-checks the offered `view-point` capability so old services receive no
  probe and preserve the explicit unsupported log/no-op contract; rejection or
  lack of capability logs
  `info windowed_click unsupported view=... line=... col=... ok=0 code=...`.
  Successful clicks log
  `info windowed_click view=... line=... col=... offset=... ok=1`. Legacy click
  uses the same wide-aware local display-cell mapping. Selection gestures
  (press+drag, shift-click, double/triple-click) resolve the same windowed
  target and send one atomic `["command","set-selection",anchor,point]` request
  (plain click still clears an active mark via `mark-unset` then `set-point`).
  A missing line or unavailable `view-point` capability keeps the graceful
  no-op plus `windowed_click unsupported` log and dispatches no selection
  request.

### Additive logs

- `info service_window mode=windowed schema=2 view_only=1` or
  `info service_window mode=legacy fallback=1 reason=<reason> schema=<n>`
- `info service_window pane=<id> active=1 view=<view> start_line=<n>
  lines=<n> line_count=<n> content_revision=<n> dirty_from_line=<n>
  truncated=<0|1> truncated_lines=<n> truncated_window=<0|1>
  limits=<lines>/<line-bytes>/<bytes>/<overscan> has_window=<0|1>
  payload=<bytes>`
- `info service_surface ... line_count=<n> content_revision=<n>
  has_window=<0|1> window_start_line=<n> window_lines=<n>
  dirty_from_line=<n> truncated=<0|1> truncated_lines=<n>
  truncated_window=<0|1>`
- `info service_render missing=<n> payload=<bytes> ms=<ms>`
- `info service_range view=<id> start_line=<n> count=<n> ok=<0|1>
  lines=<n> bytes=<n> line_count=<n> revision=<n> truncated=<0|1>
  truncated_lines=<n> truncated_window=<0|1> cache=<0|1> ms=<ms>`
- `info service_reveal kind=<cursor|dir|code> pane=<id> view=<id>
  target=<line> first_line=<n> rows=<n> y=<n>`
- `info windowed_click view=<id> line=<n> col=<n> offset=<n> ok=1` or
  `info windowed_click unsupported view=<id> line=<n> col=<n> ok=0 code="..."`
- `info selection action=<click|shift-click|double-click|triple-click|drag>
  source=pointer view="<escaped>" pane="<escaped>" line=<n> col=<n>
  anchor=<byte> point=<byte> ok=<0|1>` on every editable pointer selection
  gesture (bounded/escaped metadata only; never buffer text).
- `info selection_drag stop=1 active=1 anchor=<byte> point=<byte>` on pointer
  release ending a drag/shift/word/line gesture, and
  `info selection_drag skip=1 reason=<escaped> view="<escaped>"
  pane="<escaped>"` once per excursion when motion leaves the originating
  editable pane/view or hits a non-editable/overlay target (no request sent).
- `info service_response_bytes id=<id> bytes=<n>` on negotiated windowed
  connections (bounded payload evidence; the planned M7-T23 v2 size cap is not
  applied to legacy canonical responses).

### Measured metrics (headless Weston, 800x300, 2026-12-20)

Benchmark script on the same worktree/service: open `big1.txt` (1 MiB, 20k
lines) at line 10000, scroll 5000, scroll 100000, set point 600000, insert
`X`, save; `big10.txt` (10 MiB, 200k lines) open at 100000, scroll 50000,
scroll 1000000, insert `X`, save.

| case | max RSS | first_present | exit | initial view bytes | window payload | render payload | render ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| legacy 1 MiB | 28,232 KiB | 36.300 ms | 1,586.103 ms | 3,256,886 B (test probe) | n/a | n/a | n/a |
| windowed 1 MiB | 7,564 KiB | 11.809 ms | 148.184 ms | 11,177 B | 765–971 B | 561–563 B | 6.3–15.1 ms |
| windowed 10 MiB | 7,868 KiB | 26.009 ms | 374.561 ms | 11,397 B | 765–988 B | 561–563 B | 7.7–17.0 ms |

Windowed `view` updates for the same runs stayed around 11.2–12.1 KiB
(`service_response_bytes`), versus 3,256,886 B for the legacy 1 MiB `view`
probe. In the full headless test suite (more fixtures/files resident), measured
RSS was `7776 KiB` for windowed 10 MiB vs `41036 KiB` for legacy 1 MiB, and
windowed 10 MiB `view` response bytes `13395` vs legacy 1 MiB `3256886`.
Timings vary slightly with host load; payload/RSS bounds and byte-exact save
checks are asserted deterministically. Sample 10 MiB windowed PPM ink in the
test fixtures was `42322` pixels.

Limitations: the current service's shared window budget can starve later
panes/entries (surfaced via flags/status/`view-range` gap fill); client caps
truncate displayed lines over 16 KiB and sanitize invalid/control bytes for
display only; the M7-T18 tree-sitter host integration is wired below and
lexical cache invalidation is window/revision-keyed rather than edit-range
minimal. Direct host attach without `--windowed-view` remains legacy v1 for
compatibility; the `trich` launcher forwards `--windowed-view` by
default and `--legacy-view` / `TRICH_LEGACY_VIEW=1` opts out.

Headless Weston M7-T22 section covers small legacy/windowed PPM equality,
default legacy logs/contracts, invalid/no-socket flag rejection, windowed
negotiation and view-only logs, fake legacy fallback and fake old-service
`view-point` no-op, 1 MiB/20k byte-exact edit/save and reveal, 1 MiB UTF-8
long-line clip/save/PPM, invalid UTF-8/NUL/control sanitization and byte-exact
save, pointer click with exact tab/UTF-8/wide/combining cells (local mapping +
`view-point` fallback), cursor follow/no-snap,
10 MiB/200k bounded payload/RSS vs legacy 1 MiB, Dir viewport mark toggle and
offscreen selection/mark/reveal/open, Code offscreen selection/Space/row-
activate/diff-open, Enter Code prompt entry, multi-pane independent windows/inactive metadata/budget
truncation/`view-range` gap fill, additive logs and token non-leak.

## M7-T18 — tree-sitter host integration (host_bridge + libtrich_syntax.a)

The host links the cached production static archive
`../syntax/build/libtrich_syntax.a` (the Makefile builds it on demand when
missing; no shared tree-sitter library is linked) and includes
`host_bridge.h`. Go/C/JS/TS/Python/JSON/SQL/HTML/XML/Make/CMake/CSS
(`tree-sitter-css v0.25.0`, `.css`) documents
(D22 allowlist via filename/title extension and Makefile/CMakeLists.txt/
`.cmake.in` basename rules) are submitted to a bounded per-document
`trich_host_bridge` for the active view: small legacy/core documents use
`full_doc=1` up to
`small_doc_max_bytes` (256 KiB), while large/core visible slices and negotiated
windowed views submit a bounded window (`full_doc=0`, `global_start_line` +
lines, `content_revision`, `view_id` doc key). Requests are non-blocking;
<=16 KiB snippets may use the bridge's bounded sync fast path, larger work
stays on the bridge worker, and `event_loop` polls/takes with a short 4 ms
timer and redraws when ready. Revision changes drop old cached spans and
coalesce/cancel old work; a `syntax-cancel` script command cancels the current
request and falls back to lexical/plain for that revision.

`tests/137-css-syntax.sh` covers CSS `.css` detection, tree-sitter READY
CSS spans in dark/light PPM, lexical fallback, timeout fallback, broken CSS
error palette, windowed page/scroll highlighting stability, mode/icon metadata
and token non-leak. `allow_css` mirrors the other language allow flags.

### Make window context framing (todo 077)

Partial Make windows (`full_doc=0`) are wrapped in a bounded synthetic Make
frame before tree-sitter submission so a window cutting through a recipe,
continued line or conditional does not paint ordinary lines as broad red ERROR
blocks. Fragments starting inside a document get synthetic `ifeq`/`endif`
lines balancing leading conditional closes/else edges and, when the first line
needs it, a synthetic target (tab recipe) or assignment continuation (indented
continuation). Non-EOF fragments close open conditionals and trailing backslash
continuations and terminate the final line with a synthetic comment; fragments
at document start/EOF do not mask genuine broken conditionals. Prelude/postlude
lines are mapped immediately outside the visible global range, so real lines
keep their exact global indices and synthetic spans are never rendered. Cache/
revision keys cover the framed window range; full-document requests,
non-Make languages, async worker behavior, timeouts and lexical fallback are
unchanged. `host_syntax_req` `window=`/`lines=`/`bytes=` describe the framed
parser window. Genuine Make ERROR spans still render in the error palette.
`tests/134-makefile-window.sh` pages and scrolls a 116-line Makefile with nested
conditionals, tab recipes, continuations, `$(shell ...)`, long lines and a
broken final line, asserting tree-sitter ready Make window logs, zero error-red
pixels on ordinary lines, error red only in the broken line's row band, and
byte-identical top-of-file PPM on return. Real repository Makefile evidence
shows zero error-red pixels across 30 open/page/scroll steps (pre-fix showed
multi-row red blocks up to 6770 error-palette pixels).

### M7-T28 hardening notes

- **No italics:** palette classes carry no italic styling (`comment` is
  normal in both Solarized themes and the M7-T13 lexical comment class too).
  Rendering uses upright glyphs only: shaping/advances/cursor/point mapping
  and ink statistics are unaffected, and highlighted comment glyph masks match
  `--no-syntax` (tests assert the former shear is gone).
- **Deterministic controls:** `--lexical-syntax` skips the bridge and renders
  the M7-T13 lexical baseline (`engine=lexical`, `reason=lexical_baseline`);
  `--syntax-timeout-ms N` configures the bridge timeout (`0` off, default 100)
  and a 1 ms value forces a deterministic `parse_timeout` fallback on the
  timeout fixture. Forced timeout/cancel fallback PPMs (steps and final frame)
  are asserted byte-equal to the lexical-baseline run, proving no partial or
  corrupt tree-sitter spans leak into rendering.
- **Bounded per-document slots:** the host keeps up to `HOST_TS_SLOTS` (4)
  active document slots, each with its own bridge, request/want keys,
  ready cache, fallback cache, and local revision state. Switching panes/tabs
  reuses a retained slot/cache; a fifth distinct document evicts the
  least-recently-used slot deterministically (`host_syntax_slot
  event=evict`). Bridges are independent, so an inactive pane's late result
  cannot paint or stale-drop the active document. Logs:
  `info host_syntax_slot event=create|active|evict slot=<0..3> doc=<key>
  slots=4 [bridge=<0|1>]`. `host_syntax_status` adds `slots=4`, `active_docs=`,
  `slot_creates=`, `slot_evictions=`, `active_slot=`.
- **Log/command schema:** canonical engine names are
  `engine=tree-sitter|lexical|plain` with `parser=<same>` and
  `status=ready|pending|fallback`; `reason` distinguishes `ok`, `pending`,
  `lexical_baseline`, `lexical_fallback`, `disabled`, `unsupported_language`,
  `line_precheck`, `parse_timeout`, `parse_failed`, `cancelled`, `stale`, etc.
  Additive fields remain `revision=`, `window=<start>:<end>`, `full_doc=`,
  `fallback=`, `spans=`, `ms=`, `ts_ms=`, `parse_ms=`, `root_error=`,
  `cache_hit=`, `pending=`, `stale_dropped=`, `coalesced=`, `cancels=`, plus
  `slot=`/`slots=`. A `legacy_engine=syntax|fallback` compatibility field
  preserves the older `engine=syntax`/`engine=fallback` M4/M5 workflow greps.
  `host_syntax_req` includes `engine=tree-sitter parser=tree-sitter`;
  `host_syntax_status` uses `flag=default|lexical-syntax|no-syntax` and
  includes the slot/active-doc counters. `syntax-wait [ms]` defaults to 1000 ms
  and is bounded to `HOST_SERVICE_WAIT_MS` (10000 ms); `syntax-cancel` and
  `syntax-wait` are safe no-op successes with logs when no bridge is active
  (e.g. `--lexical-syntax`/`--no-syntax`).
- **Service wait bounds and slow legacy views:** `HOST_SERVICE_WAIT_MS` and
  `SERVICE_CLIENT_WAIT_MS` are both bounded at 10000 ms (previously 2000/3000
  ms) so a legacy 1 MiB full-view open under load does not time out falsely;
  `service_wait_timeout` is still logged if the bound is exceeded. The large
  service tests cover legacy 1 MiB attach/double-open with no wait timeout,
  plus windowed 1 MiB/10 MiB first frames.
- **Testing:** `test-syntax-host.sh` (invoked by `test-headless.sh`) now also
  covers SQL/HTML/XML/SVG/Make/CMake fixtures (`.sql .html .htm .xml .svg
  .mk .make .cmake .cmake.in` and `Makefile`/`GNUmakefile`/`CMakeLists.txt`
  basenames) with tree-sitter ready/status logs, non-empty spans and palette
  PPMs differing from `--no-syntax` in dark/light, lexical-baseline PPM
  differences, broken-syntax `root_error=1` error colors plus lexical
  fallback, `--help` language list, truly unsupported `.rb` plain fallback,
  service legacy and windowed paths, SQL theme recolour without reparse,
  read-only SQL attach, Dir-surface no-request/status safety, Code diff
  classic colors, invalid UTF-8/NUL/DEL/control fixtures, CRLF-vs-LF buffer
  pixels, broken string/comment/brace fixtures requiring tree-sitter
  `root_error=1` and error-class colors, comment upright/non-italic mask assertions both
  themes, flag validation, timeout/cancel fallback PPM equality against
  `--lexical-syntax`, multi-doc slot cache retention/eviction/stale
  isolation, large-file 1 MiB/20k and 10 MiB/200k service windowed/legacy
  latency/RSS bounds, windowed scroll/edit revision invalidation with
  parse-clean comment-tail edit + global `start_line` + byte-exact save, and
  a 3-concurrent 1 MiB/20k core job load check with PPM equality.
- **Measured headless evidence (2026-12-20, this container, across final
  `test-syntax-host.sh`/`make check` runs including concurrent load):**
  windowed 1 MiB ready 21.8–85.7 ms / RSS 10960–11760 KiB (~10.7–11.5 MiB);
  windowed 10 MiB ready 22.8–93.8 ms / RSS 10260–11000 KiB (~10.0–10.7 MiB);
  legacy 1 MiB attach ready 189.9–778.5 ms / RSS 31236–31832 KiB
  (~30.5–31.1 MiB); 3-concurrent 1 MiB core jobs ready 33.3–214.2 ms each /
  RSS 10540–11208 KiB (~10.3–10.9 MiB) each with identical PPMs. Exact values
  are printed by the test run; latency varies with host load while
  RSS/payload bounds and PPM equality remain deterministic.
- **Limits:** tree-sitter covers Go/C/JS/TS/Python/JSON/SQL/HTML/XML/Make/
  CMake/CSS; shell/Markdown/diff and unknown files keep lexical/plain
  rendering. CSS v1 covers `.css` only; SCSS/LESS/SASS remain plain/lexical
  and HTML `<style>` remains raw text.
  Fallback/timeout/cancel results always have zero tree-sitter spans and
  render through M7-T13 lexical/plain; slot eviction drops the evicted
  document's bridge/cache and a later open re-requests it. Legacy service
  attach still transfers the full buffer view (higher RSS/latency than
  windowed); core/file NUL truncation and windowed control sanitization are
  handled safely by the existing slice/service paths. Comments render upright
  (no synthetic shear or italic face).
- **Grammar limitations (measured/supported scope):** SQL uses a broad
  PostgreSQL/MySQL/SQLite-flavored grammar best-effort, not a specific dialect
  parser, with no dialect-specific embedded languages; XML XSD/SVG/RSS/Atom/
  plist/MSBuild files reuse the XML subgrammar (no dedicated schemas and no
  full DTD subgrammar, so DTD declarations/entities are only partial); HTML
  parses tags/attributes/doctype/comments/text and error recovery with no
  embedded JavaScript/CSS injection or entities grammar (script/style contents
  stay raw text); Make covers the common basename set above plus
  `.mk`/`.mak`/`.make`, not every GNU extension, and recipes are plain shell
  text (no shell injection/highlighting; a missing trailing recipe newline can
  report a grammar error); CMake covers commands/arguments/variables/comments/
  blocks/functions but does not evaluate generator expressions or custom
  command semantics. Broken syntax recovers with `root_error=1` and
  error-class spans; the lexical fallback stays deterministic and bounded
  (including for broken input) but is not an AST/grammar highlighter.

Ready class spans are cached theme-independently (14 `trich_syntax_class`
values per line/window); rendering maps them through
`trich_host_palette_get_id(palette_id)` (shared registry, which keeps
`trich_host_palette_get(dark|light)` as the Solarized compatibility API; no
italic styling) so palette switches recolour cached spans with no new request
or parse. Diff/Code rows keep their classic M7-T13 lexical colors. Unsupported
languages, `--no-syntax`, pending/broken/random/oversize input, timeouts,
bridge fallback/error and precheck-degraded lines (invalid UTF-8/C0, >4096
bytes, >1024 display columns, >128 spans/line) keep the existing bounded
M7-T13 lexical/plain fallback; unterminated syntax may be READY with
`root_error=1`. Cursor/shaping/PPM stats and canonical v0 outputs are unchanged.

Additive logs keep the M7-T13 `host_syntax`/`host_syntax_status` fields and
append the canonical schema described above. New logs:
`info host_syntax_req doc=... engine=tree-sitter parser=tree-sitter lang=...
revision=... window=... lines=... bytes=... full_doc=...`,
`info host_syntax_stale doc=... old_revision=... new_revision=...
old_window=... new_window=... old_pending=...`,
`info host_syntax_cancel ok=... doc=... revision=... window=... pending=...`,
`info host_syntax_wait ok=... pending=... timeout_ms=... doc=...
revision=... window=...`, and `info host_syntax_slot ...`. Script commands:
`syntax-wait [ms]` (bounded bridge wait + poll/redraw) and `syntax-cancel`.
Focused headless coverage lives in `test-syntax-host.sh` (invoked by
`test-headless.sh` after M7-T13).

## Editable region, kill ring, and clipboard bridge

Editable service views support Trich-style region editing and a bounded
kill ring in the Go core, bridged to the host's Wayland CLIPBOARD selection:

- Keys (editable surface only; both Go service views and the C core slice):
  `C-space` toggles the region mark at point and makes it the active visual
  selection; `A-w`/`A-w` (`copy`) copies the active selection (or, with an
  inactive persistent mark, still copies point..last mark) into the kill ring
  and clipboard without editing text or moving point, then clears the visual
  selection (`mark_active:false`) while keeping the mark available for later
  copy/cut/exchange; with no mark it echoes `Set a mark first` and mutates
  nothing. `C-w` (`cut`) copies then deletes the region atomically (one undo
  step) and clears both the mark and selection; `C-k` (`cut line`) kills
  point..line-end (or the newline at EOL) and coalesces consecutive kills in
  the kill ring; `C-y` (`paste`/`yank`) inserts the kill-ring head or external
  clipboard text at point and stores an inactive mark at the insertion start;
  `A-y`/`A-y` (`yank roll`/`paste roll`) rotates the ring and replaces the
  just-yanked region; `C-x C-x` exchanges point/mark (preserving active or
  inactive selection state); `C-g`/Escape clears an active mark. `C-x u`/
  `C-x C-r`/`C-x r`/`C-z` undo/redo preserve existing byte-exact save behavior.
  Text-entry host prompts are backed by a host-owned slice editor buffer
  attached to the owner buffer/view and sharing these semantics/keymap
  (todo 087; including `A-c`/`A-l`/
  `A-u`, `A-t`, `C-x t`, `C-q`, `A-d`/`A-Backspace` word deletes and `A-b`/
  `A-f` word motion) with a bounded per-prompt kill ring and host clipboard
  mirror sync; non-editable y/n confirms and list pickers do not use the
  editor.
- Commands added to the host registry (editable surface, with `C-h k`
  describe-key and help): `mark set`, `mark unset`, `mark exchange`, `copy`,
  `cut`, `cut line`, `kill line`, `paste`, `yank`, `yank roll`, `paste roll`.
  Code/Dir/read-only surfaces refuse these without sending a service event.
- Bred `C-u` universal argument (editable keys/commands and prompts): one
  `C-u` arms `u = 4`, repeated `C-u` multiplies (`16`, `64`, ...), and the
  next non-universal key or command consumes/resets it; logs
  `host_universal`/pending sequence and never clears text. In editable
  Go/C buffers, `C-f`/`C-b`/arrows move `u` characters, `A-f`/`A-b` move `u`
  words, `C-n`/`C-p` move `u` lines while preserving the goal column,
  `A-d`/`A-Backspace` delete `u` words as one combined kill-ring range,
  self-insert (`x`, `Space`, `/`, `}`) repeats `u` times, `C-x Tab` indents
  rigidly by `u` spaces, `C-c ;` uncomments only when `u == 4` (larger
  multiples comment), `C-space` with `u == 4` pops the saved mark, and
  page-forward/backward repeats `u` pages. A-x/profile/command forms carry
  the same `u` to moves, word deletion, page-or-self-insert, mark pop,
  `vc equal` (`u != 1` selects branch mode), `vc log` (`u == 4` range only),
  search-files recurse toggle (`u == 4`), and open-file at-point (`u == 4`);
  Dir `n`/`p`/Up/Down/C-n/C-p move `u` rows. Bred-only Ed commands not
  implemented in Trich (group/syntax/boundary motions, editable `C-q`
  quoted insert) keep their prior behavior; prompt `C-q` quoted insert is
  supported and repeats `u` times.
- `C-c C-r` (`cuts`) opens/reuses a read-only host-local `Cuts` overlay listing
  the shared kill ring newest-first (bounded previews; full entries remain in
  the service ring). `g`/`refresh` re-fetches the list, Up/Down or click
  selects a cut, `Enter` (or clicking a cut) buries Cuts and inserts the
  selected cut at point in the target editable buffer via service
  `insert-cut` (C core uses the same kill-ring entry without mutating it),
  `q`/Escape closes, and empty/absent selections report `Missing cut` without
  mutating. `cuts` script hook supports `open|close|bury|refresh|status|list|select N|insert|enter|next|prev|page-down|page-up|top|bottom`; logs carry
  counts/indices/bytes only (never cut text), and restore/state/frame never
  persist the cut list or ring.
- `--clipboard-text TEXT` preseed host CLIPBOARD fallback/external text.
  Copy/cut/cut-line/delete-word responses include a bounded `clipboard`
  payload from the service; the host stores it (256 KiB cap) and publishes
  `text/plain;
  charset=utf-8`/`UTF8_STRING`/`text/plain` via `wl_data_device` when a seat,
  data device, and input serial are available. Paste reads the selection
  offer (bounded, polled) when available; otherwise it uses the stored
  fallback or the service kill ring. Without a seat/focus the host logs
  `info clipboard_wayland ... ok=0 reason=no_seat|no_focus fallback=internal`
  and editing still works from the kill ring. Logs never include clipboard or
  buffer text.
- Script hooks: `clipboard set TEXT` / `clipboard write TEXT`,
  `clipboard clear`, `clipboard read`, `clipboard status`,
  `clipboard paste`, and PRIMARY test hooks `clipboard primary-set <mime>
  TEXT`, `primary-empty <mime>`, `primary-big <bytes>`, `primary-invalid`,
  `primary-clear`, `primary-status`, `primary-focus [serial]`,
  `primary-unfocus [serial]`, `primary-read`, `primary-send <mime> <path>`,
  `primary-cancel`. `script_step` redacts clipboard set/write/primary-set
  text.
- The structured `view`/surface `buffer` adds additive `mark_active` (bool,
  false when `A-w` copied and hid the selection while `mark` still holds the
  last mark); canonical v0 `.state`/`.frame`/restore contracts and the `mark`
  field are unchanged, and `test-clipboard.sh` verifies the field plus
  selection-background PPM clearing.
- `test-clipboard.sh` (run by `make check`) covers keyboard shortcuts,
  active-region `A-w` clear-selection/persistent-mark copy (no text mutation,
  point kept, PPM selection cleared), inactive-mark copy/cut/yank/roll
  compatibility, no-mark copy echo/no-mutation, kill-ring coalescing/yank,
  external script clipboard paste/clear, mark toggle/set/unset/exchange,
  byte-exact save with undo/redo, PPM evidence, Code/Dir safety, no-seat
  fallback, and token/content non-leakage. `test-headless.sh` also covers the
  core slice's `A-w` copy clearing selection pixels while keeping the text.

## Native save-as and revert-buffer

Service-mode editable views support `save-as` (`C-x C-w` / `A-x save as`) and
`revert-buffer` (`C-c A-r` / `A-x revert buffer`), backed by the Go service
`save-as`/`revert-buffer` ops.

- `C-x C-w` opens host prompt kind `save-as` prefilled with the current
  workspace path (cursor at end; `host_save_as_action` logs the default path
  and directory). Shared editor-backed prompt editing (the todo 087 transient
  editor bindings such as `Left`/`Right`/`Home`/`End`/`Delete`/`Backspace`/
  `C-w`/undo/redo/mark/cut/yank/UTF-8 insert; `C-u` universal argument and
  `C-a` `C-k` clear), Enter submits,
  Escape/`C-g` cancels. Submit
  sends `save-as` with `overwrite:false`; an existing target returns
  `file_exists` and opens confirm prompt kind `save-as-overwrite` (Enter/`y`
  resubmits `overwrite:true`; `n`/Escape/`C-g` cancels). Success updates the view
  title/path, clears modified, sets echo `Saved as <path>`, and logs
  `host_prompt_result kind=save-as|save-as-overwrite ... active_title=...
  modified=... echo=...`. Script hook: `save-as <path> [overwrite]`.
- `C-c A-r` / command `revert buffer` reloads the focused editable file from
  disk without writing. A modified buffer opens host prompt kind
  `revert-buffer` (`Buffer is modified. Discard changes?`; Enter/`y` confirms,
  `n`/Escape/`C-g` cancels); a clean buffer sends `revert-buffer` directly. Success
  preserves/clamps point, resets undo/redo, clears modified and sets echo
  `Reverted`; missing files return structured `file_not_found`. Script hook:
  `revert-buffer`.
- Both commands/prompts are service-only/editable-surface only: Code/Dir focus
  refuses locally (`not_editable` / `context_mismatch`) and the service rejects
  explicit non-editable views (`read_only_view`); read-only roles receive
  `capability_denied`; binary targets are rejected (`binary_file`); absolute,
  `..`, symlink, and outside-workspace save-as/revert paths are attempted with
  OS semantics (only invalid syntax/control/drive paths are rejected locally;
  OS permission/missing/non-regular errors surface structurally). Legacy and
  `--windowed-view` negotiations both work, and no token or secret
  appears in logs, prompts, metadata or workspace files.
- External file changes: the service's bounded open-file watcher
  (`--file-watch-interval MS`, default 750 ms, `0` disables) parses additive
  `modified_on_disk` on editable views/`domain.files` (`service_view`/
  `service_surface` append `modified_on_disk=0|1`), renders a low-noise
  `[modified on disk]` suffix in the focused status text (and emits additive
  `host_disk_indicator` lines for flagged panes) when the disk file differs
  from the buffer's open/save/save-as/revert baseline. `C-x C-s`/`save` that
  returns `file_changed_on_disk` opens inline confirm prompt kind
  `save-overwrite` with message `File has changed on disk. Overwrite?`
  (Enter/`y` retries with `overwrite:true`; `n`/Escape/`C-g` cancels with no
  write and keeps the indicator/flag). Overwrite save and clean/dirty
  `revert-buffer` reloads clear the indicator (as does a later watcher tick
  observing the disk stat back at the exact baseline); save-as overwrite
  confirmation is unchanged. Logs include additive `host_save_action`/`host_save_conflict`/
  `host_prompt_result kind=save-overwrite` evidence with bounded safe paths and
  no content/token leakage. Script hook: `save [path]` opens the conflict
  prompt; `save [path] overwrite` or `save overwrite` sends `overwrite:true`.
- Deterministic headless coverage lives in `test-saveas.sh` (`make
  check-saveas`): new-file save-as, overwrite confirm/cancel, A-x commands,
  outside path attempts/OS-denied and invalid-syntax/binary safety,
  Dir/Code/read-only safety, dirty revert confirm/cancel with external disk
  change, clean/missing-file revert, legacy/windowed PPM updates and token
  non-leak.

## Modified-buffer indication (Trich modeline parity)

Electron Bred's per-pane modeline (`.edMl`, built by `Ed.divMl`): the second
slot `.edMl-mod` holds an `img` whose source is `img/blank.svg` (invisible)
when `buf.modified` is 0, and `img/save.svg` (a floppy-disk outline, drawn in
the emphasis colour because `Ed.setIcon(..., 'save', 'save')` gives the slot
`data-run="save"`) when the document differs from the text last read/written.
`wode-view.mjs` sets `modified=1`/save on editable changes; `saveTo`,
`setModifiedFromSaved` (undo/redo) and view init set `modified=0`/blank.
The native host renders Electron-style per-pane modelines at the top of every
non-Dir pane holding a buffer (todo 127/129): each service pane in a single
window, vertical split, or horizontal split has its own one-row modeline
inside its pane rect (mode icon, save/modified icon slot, name/title label,
right-side editable dir and close `x`), derived from that pane's
`ServiceViewEntry` (`buffer.modified` with additive top-level `modified`
fallback); Dir panes use their pinned path-header top line instead of a
second modeline row. The save slot draws the same Trich-style floppy save
icon (palette `text_emph`, blank when clean) when that pane's editable buffer
is modified; edit, save, undo, revert-buffer and save-as transitions update
only the owning pane's modeline. The area tab bar and its save-icon slot were removed (todo 157); only each
pane's own modeline save slot indicates modified state. The global top status
line still has no save or mode icon slot and no `[+]` suffix: status, echo,
prompt, say/yell and execute text starts at the left margin and is the only
thing drawn in the top bar left region. Core/no-service renders one
non-clickable modeline row at `content_top`, so its modified state appears in
the modeline save slot plus the status/surface/indicator logs and PPM
transitions.

External disk changes do not replace the save icon: the owning pane's modeline
label appends ` [disk]` and its `host_modeline` log sets `disk=1` (`modified`
still reflects the buffer's own dirty state), while non-owning panes keep
`disk=0`. The existing focused editable top status text keeps its
`[modified on disk]` suffix while the service reports `modified_on_disk`, and
only flagged owner panes emit additive `info host_disk_indicator surface=service pane=...
view=... buffer="..." focused=0|1 modified_on_disk=1 indicator=disk` lines;
disk PPM/log changes stay within the owning pane modeline row (plus the global
top status), and clean/cleared frames remain byte-identical to the prior
status output.

Additive log: `info host_modified_indicator surface=service|core pane=... view=...
buffer="..." editable=0|1 modified=0|1 indicator=blank|save
status_icon=0 focused=0|1`, emitted each rendered frame per pane. `status_icon`
is always 0 because the top bar no longer reserves a status-icon slot; the old
`tab_icon` field and area-tab save slot were removed with tabs (todo 157).
Per-pane modeline save state/geometry is in `host_modeline`
(`modified`/`disk`/`save_x/y/w/h`/`row_y`/`row_h` above).
`test-headless.sh` checks clean/modified/undo/save/save-as/revert log
transitions, per-pane modeline save-icon slot pixels, topbar plain-status
pixels (no icon or `[+]` change across clean/edit/undo for core and service),
plus token non-leak. `tests/161-per-pane-modelines.sh`
covers per-pane edit/undo/save/disk ownership, modeline/pointer geometry,
pane-local scroll/damage, editable bottom-end content-row scroll clamp
reaching the final line without redrawing the modeline row, editable dir
right-align/per-pane cwd save-as updates, close-x geometry/click across
editable/Dir/Code/top/Markdown/VC/host-special built-ins, dirty close-x prompt
path, Dir top-line/no-extra-modeline geometry, conditional clear-marks icon,
hover close visibility, hidden-tab/core blank geometry, dark/light/windowed/
narrow/tiny/modern/scale2 PPMs and partial/full redraw parity.
The per-pane modeline and Dir header close `x` share the window titlebar close
control's procedural close-x glyph renderer (`host_draw_close_x_glyph`) and
fractional close-x scale `host_close_x_scale(h) = display scale * font zoom`
(double, base radius `HOST_CLOSE_X_RADIUS_LOGICAL=5.5`, stroke `2 * scale`),
so the window close, modeline close and Dir header close are pixel-identical
at every font zoom/display scale and keep the titlebar slot's proportional
padding (the modeline helper's scale parameter is a double, fixing truncation
at non-integer font zoom; radius 6 at 16px baseline gives the ~14px glyph
matching Bred's `x.svg` window box). The window titlebar controls use regular
`pal->text_primary` (not `text_dim`), matching calendar/options/split/attention
and Bred `filter-clr-text`; the per-pane modeline / Dir header close `x` uses
focused `pal->text_emph` / unfocused `pal->text_primary` (the same mapping as
regular modeline text/icons). No close `x` uses red
`pal->syntax[SYN_ERROR]`, which stays reserved for actual error/attention
semantics (error syntax, broken links, diagnostic/error markers and status).
The close glyph is centred in the visible slot/clip intersection, and titlebar
chrome clips to the topbar row so icons never paint into the first content
row under the compact legacy line-height baseline. Focused/hovered visibility,
narrow hide, slot/pane clipping, close hit slots and close-buffer actions are
unchanged (no separate hover colour).
`tests/195-close-x-icon-match.sh` covers window vs modeline/Dir glyph pixel
mask/colour parity and red absence across all four palettes, focus/hover
visibility, split, scale=2, narrow hiding and close actions; host-unit
`test_close_x_glyph_geometry` adds the non-integer font-zoom parity regression
(size_px=20 -> fractional scale 1.25, both close x glyphs 17x15, 85 ink pixels).

### Modified-on-disk popup overlay (todo 133)

When a service pane's editable buffer or rendered Markdown entry reports
`modified_on_disk` (`ServiceViewEntry.modified_on_disk`; companion logic 132
is the additive Markdown source-watch contract), the host draws a prominent
Bred `.bred-info-w.bred-info-disk`-style banner anchored at the top of that
pane's content below its modeline. The banner shows a warning `!` marker and
`Buffer modified on disk`, a top border, thick left accent and palette
`diff_del_bg` fill with `text_emph`/`dir_link_broken` accents readable across
dark/light/modern palettes, and clickable buttons: `Revert` + `Overwrite` for
editable buffers, `Revert` + `Reload` for read-only rendered Markdown. Geometry
is clipped inside the owning pane, wraps buttons to a second row on narrow
panes, scales with `scale=2`, accounts for pane scrollbar/modeline/confirm-band
shifts, and is included in the view/scene visual hash so show/hide/geometry
changes dirty pane rows for partial/full redraw parity and leave no stale
pixels. Clean/own-save buffers and from-buffer Markdown previews never show
it; splits track visibility independently per pane.

Pointer hit-testing runs before content/markdown-link/confirm/modeline clicks
and scrollbars; clicking the popup body is consumed as a safe no-op, while
buttons use the pointer cursor and focus an unfocused owning pane first.
Editable `Revert` reuses the existing `revert-buffer` path (dirty confirm
preserved; clean direct revert), editable `Overwrite` runs the existing save
path and therefore preserves the inline `File has changed on disk. Overwrite?`
prompt and overwrite/capability semantics. Rendered Markdown buttons send
existing `markdown` `action:"revert"` / `action:"reload"` (read-only; never
`apply`/`save`/`save-as`) and clear the flag on success. Additive bounded logs:
`host_disk_popup event=show|update|hide` (pane/view/kind/buffer/theme/scale/
geometry/button rects, safe buffer title only), `host_disk_popup
action=revert|overwrite|reload` (ok/response_ok/prompt/code/result) and
`host_disk_popup event=pointer action=noop region=body`; existing
`[modified on disk]` status, modeline `[disk]` and `host_disk_indicator`
indicators remain additive. Script hook: `disk-popup
status|revert|overwrite|reload|button 0|1` (no-popup and denied actions log
structured safe no-ops). `tests/166-modified-on-disk-popup.sh` covers editable
and rendered Markdown popup geometry/PPMs/actions/pointer/theme/scale/narrow/
tiny/windowed/hidden-tab/parity and safe logs; `tests/105-file-change-guard.sh`
and `tests/142-markdown-viewer.sh` exercise popup show/Overwrite/Revert/Reload
and no-stale-pixel transitions.

## Run-this-line / run-code / run-region (host commands + script hooks)

The host command table adds Trich-style editable-only service commands (no
default key, matching native Trich's unbound `run this line`): `run this line`
(`command_source:"line"`), `run this code in shell` (`command_source:"code"`),
and `run this region in shell` (`command_source:"region"`). They appear only on
the editable surface (not Dir/Code/output/global), send no command text in the
window request (only source/line-range fields, so logs never carry the buffer
line), and rely on the service to resolve the command and source-file cwd
through the bounded shell runner. Output uses the shell/compile output view
(`Shell: <command>`, status/exit/truncate fields, `g` rerun, `q` bury), which
is an editable transient service buffer (todo 154; see the editable
shell/compile output contract below). Host 155 implements editable output
keys/selection/rendering/clipboard/pointer; source resolution remains
editable-buffer-only and read-only/Code/Dir/source role/cap/timeout/secret
filtering is unchanged.
Rerun repeats the resolved command text (not a re-read of the buffer). Shell-run output replaces the focused pane's buffer in place with no
new tab (Bred `shellOrSpawn1`/`Pane.setBuf`), and matching idle surface+command
runs reuse the same output view id; compile/`shell command in buffer` prompt
submissions use the same service path (see the placement/reuse and new-tab
audit section below). Additive `host_runline` and shell/compile
`host_prompt_result` and `host_runline` logs no longer carry tab fields; they
report `active_view` (tabs removed, so no `op=tab` tab-creep path exists).

Script hooks supply line-range/selection commands, and interactive mark/point
selections (C-space mark, point movement) are highlighted in editable text
buffers and core slices; all script line numbers are 0-based:

- `run-line [line]` — source `line` (default cursor line; optional 0-based line)
- `run-code [line [col]]` — source `code` (default cursor line/column; explicit
  line without col selects fenced or first inline code on that line)
- `run-region <start_line> <end_line>` — source `region` explicit inclusive range
- `run-code-region <start_line> <end_line>` — source `code` range (extract
  intersecting Markdown fenced block or inline span)

`key C-space` + `point <offset>` (or service `set-mark`/`set-point`) also forms a
mark/point selection; `run this region in shell` with no explicit range runs
that exact selection and rejects when no non-empty selection exists. Direct
service/agent-cli use accepts `command_source` plus optional `line`, `col`,
`start_line`, `end_line` on `shell-run` (documented in
`../logic-go/PROTOCOL.md`). Headless coverage is `test-runline.sh` under
private Weston for legacy and `--windowed-view` (commands/overlays, line
printf/comment/whitespace/error exit, fenced/inline code, explicit/range/mark
region, script hooks, rerun/status, editable-only contexts, pane reuse/no new
tabs/repeated-command output reuse, token/env-secret non-leak), plus
`../logic-go/shell-check.mjs` and `runline_test.go`.

### Shell-run output placement and new-tab audit (todo 150)

Run This Line, Run This Code in Shell, Run This Region in Shell, compile (`C-c c`)
and `shell command in buffer` all send `shell-run` (`action:"run"`). The service
installs the output view in the active/focused pane, replacing that pane's
buffer in place like Electron Bred `shellOrSpawn1`/`Pane.setBuf`: there is no
tab id/index/count or `tab_bar_hidden` chrome (tabs removed; legacy layout
fields tolerated invisibly), split panes other than the active pane are
untouched, focus/output title/cwd/status/exit/diagnostics update normally, and
the previous view stays live in views/ring so `q` bury/`C-x b`/buffers/history
return to the source editable with text/point/modified intact. Every pane stays
at `y=0` with full rows (no reserved bar row). Same surface+command reuses an idle
matching output record (same `view_id`, old output/diagnostics/exit cleared,
new cwd/timeout/run; title `Shell: <cmd>`/`Compile: <cmd>` corresponds to
Bred's `SC: <cmd>` match by surface + full command); a still-running match
returns structured `event_failed` `"Command already running"` with
`no_mutation:true` and no view/tab/seq change; a different command or surface
creates a separate output view that still replaces the current pane, leaving
the previous output live in views/ring. Explicit `g`/`action:"rerun"` remains
in-place on its view. Restore keeps the same output identity/surface/generic
title/tab layout schema.

Audit of new-tab paths (todo 157): area tabs no longer exist; `tab add`/`C-t`
and all tab commands are removed/unbound. `open-file`/`open-dir`/Dir/Code/
builtin/top/compile/runline opens replace or split the active pane/pane tree
according to current/split placement and never send host `op=tab` requests or
render a tab bar; legacy service snapshots that still emit `layout.tabs` are
tolerated invisibly. The shared buffer ring keeps previous views live for
`C-x b`/`buffers`/bury/history. `tests/185-shellrun-pane-reuse.sh` covers
single-area repeat/split/narrow/scale2 PPMs, prompt/runline/script paths,
repeated-command reuse, running conflict, no tab requests/logs, and
token/env-secret non-leak; `tests/193-no-tab-host.sh` is the focused no-tab
host suite.

### Read-only full-output shell/compile spools (service contract)

The logic service treats non-interactive shell and compile (`scib`-equivalent)
output views as read-only transient file-backed logs while preserving output
identity (`kind:"output"`, `surface:"shell"|"compile"`), title, exit/busy
footer data, diagnostics, rerun and placement/reuse semantics (documented in
full in `../logic-go/PROTOCOL.md`):

- **View state:** non-interactive shell/compile `output` entries report
  `editable:false`, no `buffer`/`point`, `cursor.kind:"none"` and
  `selection.kind:"none"`, plus existing `output` metadata; `output_limit` is
  the 64 MiB spool budget. Legacy views include full lines (bounded by that
  budget); windowed views expose only the bounded viewport window. Interactive
  Shell (`interactive:true`) and the Apt browser keep editable transient
  buffers.
- **Full output spool + ANSI:** `/bin/sh -c` runs on a private 80x24 PTY
  (`TERM=xterm-256color`); stdout/stderr passes through an incremental basic
  ANSI control renderer (CR/BS/TAB, CSI cursor/erase/insert/delete, save/
  restore cursor; SGR colors plain-text) into a 0600 transient temp file with
  a line index. Snapshots/ranges/view-point/search/diagnostics read lines via
  that index; only the 64 MiB disk-budget guard truncates with the existing
  marker. Spool files are removed on close-buffer/rerun/service shutdown and
  never persisted/logged/exposed; restore keeps only generic identity.
- **PTY stdin:** new edit-role `shell-stdin` op writes raw bytes (<=4096) to a
  running shell/compile command's PTY; output echoes/streams back through the
  ANSI renderer. Read-only output apply/save/save-as/revert reject with
  `read_only_view` (`no_mutation:true`, no `seq`/disk change); interactive/Apt
  keep `not_file_buffer`. Rerun clears/replaces the spool; interrupt/timeout/
  close kill the process group; diagnostics parse spool lines.

### Editable gutter extent

Editable buffer gutters (core-local, service-local and pane render paths) draw
their background fill and right border only through the last visible content
row, clamped to the viewport (`host_gutter_content_rows`). A short buffer ends
its gutter at its final line, matching Bred's Ed buffer, while line numbers,
active-line gutter background and scroll/theme behavior are unchanged. Covered
by `tests/093-gutter.sh` and `host_gutter_content_rows` unit checks.

### Host read-only output views + PTY stdin/C-q

The host treats shell and compile (`scib`) output views as read-only output
logs while preserving output identity/diagnostics/footer:

- **Render/geometry:** output panes draw from legacy lines or the windowed
  `window.lines` slice, with the modeline cwd/busy-exit segments and the
  trailing busy/done footer row; output text remains plain text. Read-only
  output exposes the normal point cursor/active line/mark selection rendering
  (service snapshot `buffer.point`/`mark`/`mark_active`, `point`, `cursor`
  kind point) without shipping full `buffer.text`; mouse click/drag maps through
  `view-point`/set-point/set-selection. Read-only text changes still notify via
  key_empty/shrug without sending service mutations. `buffer start/end` moves
  and reveals the point; pane scroll commands keep footer-aware bounds.
- **Input routing:** while a non-interactive shell/compile output is focused and
  running, printable text/pasted text, Enter (`\r`), Tab, Backspace and
  readline arrows go to the PTY via `shell-stdin`, with Emacs-style `C-q`
  quoted insert (`host_output_stdin action=quote/input/quote_drop`):
  `C-q C-c` sends 0x03, `C-q C-d` sends 0x04, etc., while plain `C-c`/`C-d`/
  `C-x`/`A-*` Trich bindings keep their normal routing. Ctrl-D/Ctrl-C-like
  control bytes are never bound globally to stdin. Input bytes are never
  logged. Once running is false, output keys route through the read-only
  point/mark/copy navigation path: movement keys/commands, `C-space` mark,
  `C-x C-x`, `A-w` copy and pointer selection work; mutating keys stay
  key_empty/shrug no-ops.
- **Documented key precedence** (Bred Shell/Compile overrides):
  - Both surfaces: `q` buries (running output forwards `q` to the child).
  - Compile: `n`/`p` diagnostic nav, `e`/`Enter`/`C-m` edit selected
    diagnostic line, `o` edit in other pane, `Space`/`Backspace` scroll;
    compile output does not route stdin.
  - Shell exited: `g` reruns the finished command; restored placeholders with
    no command stay no-op.
  - `shell interrupt`, `next error`, `previous error`, `output scroll
    down/up`, `rerun command` remain in the command registry.
  - Sticky tail follow: shell output follows new output from the start when at
    the end; compile output starts at the top (first lines/diagnostics visible)
    and follows only after scrolling to the end; scrolling up unpins, returning
    to the end re-pins, completion keeps the tail, rerun resets to the top.
  - Read-only roles: get `read_only_view`/`capability_denied` with no
    mutation/seq bump.
- Headless coverage: rewritten `tests/192-output-editable.sh` (full >64 KiB
  non-truncated spool, PTY stdin typing + C-q C-d, ANSI rendering, read-only
  text rejection/no apply, footer/modeline/PPM/token non-leak) plus updated
  `test-shell-compile.sh`, `test-shell-errors.sh`, `187`, `211`, `239`, `185`,
  `test-runline.sh`, `logic-go/shell-check.mjs` and Go tests.

## Native shell/compile diagnostic navigation

Shell/compile output views carry an ordered, bounded diagnostic list parsed
from output lines on command completion (and lazily on navigation): Go
`path:line[:col]: msg`, gcc/clang `path:line:col: error: msg` / `warning:` /
`fatal error:` with ANSI stripping, and generic `file:line:col: msg`. Paths
resolve against the output cwd (falling back to the workspace default base)
or as absolute/`..`/symlink/outside-workspace path attempts; invalid syntax
(control/NUL/drive) is skipped at parse time and OS denial surfaces when
opened. Diagnostics are capped at 64 (`diagnostic_count`,
`diagnostic_limit`, `diagnostics_truncated`, `diagnostics`, 240-byte
path/message, 4 KiB parse line), derive only from bounded output, redact the
capability token, and are never persisted to restore metadata.

Service op `shell-error` (`action: next|prev|line`, optional `view`) persists a
0-based `diagnostic_index` on the output view and selects the next/previous
openable diagnostic, skipping missing, directory, binary and invalid-syntax
targets. Navigation **stops** at the ends (status `end`/`start`, matching
Trich's `That's all`) rather than wrapping; no-errors, clean-line and
non-openable cases return `ok:true` with a non-fatal `status` and no mutation.
Host commands `next error` and `previous error` are available via
`A-x`/execute and script (`command run ...` or `output-error next|prev|line N
[view]`); Compile mode keeps Bred keys `n`/`p` (use commands/A-x on Shell). A
selected diagnostic is opened with the host's existing interactive `open-file`
`replace:true` request at line/col (no prompt), so point, read-only, Code/Dir
surface gating and windowed cursor reveal behavior are unchanged. Compile
`Enter`/`e` (and `o` for a split) sends `action:"line"` for the current output
point line (clicked/keyboard-moved), jumping only when that line is a
diagnostic; Shell `Enter` is an editable newline. User text edits reset and
lazily reparse diagnostics from the current edited lines; host 155 keeps
Enter/diagnostic navigation and renders the same footer/modeline overlay.
Headless coverage: `test-shell-compile.sh` (existing behavior), `test-shell-errors.sh`
(Go/gcc multi-error formats, stop/skip, A-x/script/keys, Enter, missing/escape,
legacy + windowed reveal, token non-leak), `shell-check.mjs` and `output_buffers_test.go`/`runline_test.go` for the
read-only spool/PTY/ANSI output contract.

## Shell/compile output busy/done footer and modeline indicator

Shell/compile (`scib`/compile) output panes render the busy/done footer row
(Bred `.shell-exit-w`) as the last line of the output content, directly after
the final output line: it scrolls with the body (visible immediately below
short output, and at the content end of long output) instead of staying pinned
to the pane bottom. While
`output_running`, the real 🌊 emoji (U+1F30A, 2 cells, rendered through the
missing-glyph emoji/symbol font fallback) + `BUSY`
on `prompt_bg` (the `--clr-busy` / `--clr-fill-aux-light` mapping above); after
exit 0 a check icon + bold `0`; nonzero exit a cross icon + bold exit code;
spawn/error a skull icon + `ERR <bounded safe message>` (control-free,
credential-marker redacted, never raw token/secret); unknown/no-result `?`.
The command directory from `output_cwd` is right-aligned with front/tail-safe
truncation across narrow panes (clear of the vertical scrollbar). The footer
uses one compact content row when the pane has room for its modeline and body;
tiny panes omit it. Total scrollable content is the output line count plus the
footer row; wheel/scrollbar/body clicks stay on output rows, and footer-line
clicks are display-only no-ops (`info host_output_footer_pointer action=noop
...`) with no point/diagnostic change. Service scroll/reveal clamp reserves
that same trailing row for output panes, so host scroll/reveal preserves the
final output line together with the footer (including `buffer end` on
long compile/shell output spools).

Output modelines add a right-aligned busy/exit segment before the close slot
(`busy`, `exit 0`, `exit <code>`, `exit err`, `exit ?`), with Bred's 0.5rem
(6 logical px) pad between the editable directory segment and the busy/exit
code, clipped with trailing ellipsis on narrow panes and shown in
`HostModelineGeom.busy_*`/additive `host_output_footer` logs
(`modeline_busy`, `busy_x/y/w/h/cols`) plus unchanged `host_modeline` fields. Output modelines show the cwd directory segment from `output_cwd` (read-only
outputs have no editable gutter/cursor/selection; interactive Shell/Apt keep
editable body rows) while footer clicks stay display-only no-ops. Footer/modeline state and geometry are included in the
visual/row hashes so partial/full redraw and theme switches update both; service
snapshots already carry running/exit/error/cwd, so no Go protocol or logic
change is required. Headless coverage: `tests/187-output-footer-modeline.sh`
(running BUSY/busy bg/cwd right, exit 0/7/err/interrupt/rerun transitions,
compile/scib/runline/run-code/region, scroll pinning/pixels/pointer/diagnostics,
dark/light/modern-dark/modern-light/narrow/tiny/split/windowed/hidden-tab/scale2
PPMs, partial/full parity, token/secret non-leak), plus footer/modeline
assertions in `test-shell-compile.sh`, `test-shell-errors.sh`, `test-runline.sh`
and `tests/139-prompt-editors.sh`, and in-process state/redaction checks in
`host_unit_tests.c`.

## Native indentation, comment region, and whitespace editing

The host command table and editable service core add Trich-like plain editing
commands, with the same mark/point region and single-step undo support as the
kill-ring/clipboard edits:

- Keys on editable surfaces only: `Tab` (`indent region`: selected lines when
  a mark is active, otherwise the current line), `C-x Tab` (`indent rigidly`,
  one space by default), `C-c ;` (`comment region`, or `uncomment`/`toggle`
  via command/script action), `A-z` (`trim` whitespace around point on the
  current line), `Enter`/`RET`/`Return`/`C-m` (`new line and indent`),
  `C-j`/`A-j` (`new line`, also inserting a plain newline in
  editor-backed host prompts like Bred's editable prompt buffers), `C-x o` (`open line`, one newline at
  point or replacing the active selection with point/mark left before the
  break), `/` (`insert /`), and `}` (`self insert and
  indent`, brace-language files reindent while other files plain-insert).
  Non-editable Code/Dir surfaces keep their existing Enter/C-j/Dir/Code
  routing (C-j/A-j stay unbound) and never send these editor commands;
  editor-backed host prompts use Enter to submit and C-j/A-j to insert a
  local newline into the prompt text (no service `edit_command`). Multi-line
  prompt text grows the shared prompt panel input area up to 8 rows with
  vertical line scrolling, whole-input-buffer horizontal scrolling (one
  `scroll_col` offset shifts every visible line together, keeping the cursor
  visible), and `host_prompt_panel` geometry fields `input_rows`, `input_line`,
  `input_scroll`, `cursor_col`, and `scroll_col`; newlines render as real
  line breaks instead of collapsed spaces (Code Prompt/Steer and the
  container `code-new` mounts title input A-j stays visibly multi-line). Focused
  Code/Dir key handling consumes/shrugs without `edit_command` or a service
  apply event. Interactive Shell/Apt output views use the same editops/keys; non-interactive
  shell/compile output views are read-only spools and route running input to
  PTY via shell-stdin/C-q quoted insert (with the mode overrides above).
- Commands (A-x registry, describe-key, editable mode only): `indent line`,
  `indent region`, `indent buffer`, `unindent line`, `unindent region`,
  `unindent buffer`, `indent rigidly`, `untabify`, `comment region`,
  `uncomment region`, `toggle comment region`, `flush trailing whitespace`
  (alias `delete trailing whitespace`), `trim`, `flush lines`,
  `flush lines regex`, `keep lines`, `keep lines regex`, `sort buffer lines`,
  `sort lines`, `new line` (key `C-j`), `new line and indent` (key `Enter`),
  `open line` (key `C-x o`),
  `open directory` (key `C-x d`, alias `C-x C-d`, prompt), `insert /` (key
  `/`), and `self insert and indent` (key `}`). The four line-filter commands open a
  prompt for the string/regex; `/^...$/` style regexes use Go's bounded RE2
  engine and invalid expressions fail closed. `A-j`/`A-j` describe-key aliases
  resolve to `new line`, and `C-m` to `new line and indent`.
- Defaults: one indent level is two spaces (Trich `core.tab.width` default);
  rigid indentation defaults to one space; unindent removes one leading tab or
  up to a width's spaces; untabify expands tabs at 8-column stops. Numeric
  width/count arguments are accepted for `indent*`, `unindent*`, `indent
  rigidly`, and `untabify` (1..16; `"tab"`/`"tabs"` inserts one tab for
  indent). Blank/whitespace-only lines are preserved by indentation and
  multi-line comments. Comment tokens come from the filename/extension
  (`#` shell/python/Makefile/YAML/TOML, `//` C/Go/JS/TS/Rust/Java, `--`
  SQL/Lua/Haskell, `;` Lisp/asm; JSON/CSS/HTML/Markdown have no line comment
  and are unchanged; unknown plain text falls back to `#`). Commenting uses
  the minimum non-blank indent, preserves blank lines and CRLF, and strips at
  most one space when uncommenting.
- Service command events (apply role `edit`): `["command","indent region"]`,
  `["command","indent line","4"]`, `["command","indent line","tabs"]`,
  `["command","unindent line"]`, `["command","comment region"]`,
  `["command","comment region","uncomment"|"toggle"]`,
  `["command","flush trailing whitespace"]` (optional `"buffer"`),
  `["command","flush lines",needle]`, `["command","keep lines regex",pattern]`,
  `["command","trim"]`, `["command","untabify",width]`. Regions use the active
  `mark`/`point` pair (a selection ending at column 0 of a later line excludes
  that line); without a mark, line commands use point's line, trailing
  whitespace flushes from point's line to EOF, and line filters use the whole
  buffer. Operations are bounded to 16 MiB input/output and are no-ops on
  empty text/no change; one undo step restores previous text/point/mark byte
  exactly. Read-only roles are `capability_denied`; focused Code/Dir views reject with
  `read_only_view` and no seq bump. Shell/compile output views accept
  editops/indent/comment commands/key routing as editable transient buffers
  (todo 154/155).
- Bred editor command-registry parity (GAP-20): editable/core commands
  `line end`, `line start`, `forward`, `backward`, `next line`,
  `previous line`, `word forward`, `word backward`, `delete next char`,
  `delete previous char`, `self insert`, `page forward or self insert`, and
  `page backward or self insert` are in the host registry with A-x/command
  list/profile-binding/describe-key metadata. They route to the existing core
  edit commands (`forward char`/`backward char`, `delete-char`/
  `delete-backward`, etc.); `next line`/`previous line` also keep apt-search/
  apt-contents movement. `self insert` and the page-or-self commands use the
  invoking profile-binding key token (`self insert` no-ops when invoked without
  a printable key, e.g. from A-x), and page-or-self pages only when chained
  after a page command. Editable key metadata is single-sourced in
  `host_editable_bindings[]`, which drives `describe-bindings`, `describe-key`
  lookup, and the editable key-bound check; profile bindings resolve the same
  command-registry names, while raw text and forwarded editor keys keep the
  direct core/service fast path. Global direct-key classification/command
  routing is `host_global_keys[]` in `host_input.c` (`C-x h/[ ]/B/F`, `C-o`,
  `A-$`, `A-g e/h/d` dispatch directly through the registry; context-sensitive
  global handlers are classified in the same table and remain explicit).
  Coverage: `tests/240-editor-command-parity.sh`.
- Line sorting (GAP-06): `sort buffer lines` and `sort lines` are in the host
  registry (editable-only, unbound keys like Bred's `Cmd.add`), A-x/command
  list/profile-binding/script hooks (`sort-buffer-lines`/`sort-lines`) and
  route to the Go/C core commands. `sort buffer lines` sorts all logical lines
  stably in deterministic bytewise UTF-8 order, preserving trailing-newline
  state, empty/duplicate lines, and CRLF terminators per line. `sort lines`
  sorts the exact mark..point slice with orientation normalized, partial line
  edges preserved, and whole-buffer fallback when unmarked or mark==point
  (Bred empty-region fallback); both map point/mark by line identity, use one
  undoable edit, and leave undo/modified untouched on no-op. Dir/Code/read-only
  surfaces reject with no mutation/apply. Coverage:
  `tests/242-sort-lines.sh`, `logic-go/sortlines_test.go`, and C/Go parity
  `scenarios/examples/sort-lines.scn`.
- Overwrite mode (GAP-07): `toggle overwrite` is in the host registry
  (editable-only, bound to `Insert` via `host_editable_bindings[]`, with
  A-x/command-list/profile-binding/describe-key and script hook
  `toggle-overwrite`; physical/rawkey `Insert` tokenizes to the same key path).
  The mode is per-buffer transient (never canonical state/restore; splits showing
  the same buffer share it, buffer switches keep each buffer's own flag,
  restored/new buffers insert). Overwrite typing replaces one UTF-8 code point
  per typed non-newline character at point, falls back to insert at EOL/EOF/CRLF,
  replaces active selections in overwrite mode, preserves newline/auto-indent, handles multi-char
  type/paste per character, one undo per event, same-character no-op, and
  mark/point mapping; service view/buffer/editable-surface metadata and safe
  logs expose `overwrite` only when active. Dir/Code/read-only surfaces reject
  with no mutation. Coverage: `tests/243-overwrite-mode.sh`,
  `logic-go/overwrite_test.go`, and C/Go parity
  `scenarios/examples/overwrite-mode.scn`.
- Newline/indent parity: `Enter` inserts `new line and indent` (selection
  replaced, cursor after inserted indentation), `C-j`/`A-j` insert plain
  `new line`, `C-x o` inserts/replaces with `open line` (one newline, cursor
  before the inserted break, no pane switch), typed `/` and `}` route to
  `insert /` / `self insert and indent`
  in editable buffers. Brace-language files (`.js .mjs .cjs .jsx .ts .tsx
  .mts .cts .css .scss .sass .less .c .h .cc .cpp .cxx .hpp .hh .hxx .m .mm
  .go`) get the bounded brace/paren/bracket smart-indent heuristic; other
  files copy leading whitespace. JsDoc `/**` continuation and `* ` -> `/`
  close mirror `codemirror-continue.js`, default on (no native options toggle
  for `core.comments.continue` yet). Exact rules/limitations are in
  `../logic-go/PROTOCOL.md`; service `text` and `key` paths both route typed
  `}` and `/` through the same core commands, and `C-j`/`A-j`/`Enter` are in
  `host_service_editable_key_bound` so editable shrug never swallows them.
- Script hooks (deterministic headless tests): `indent-line|region|buffer
  [width]`, `unindent-line|region|buffer [width]`, `indent-rigidly [count]`,
  `untabify [width]`, `comment-region [comment|uncomment|toggle]`,
  `uncomment-region`, `toggle-comment-region`, `flush-trailing
  [buffer]`, `trim`, `flush-lines <needle>`, `flush-lines-regex <pattern>`,
  `keep-lines <needle>`, `keep-lines-regex <pattern>`, `sort-buffer-lines`,
  `sort-lines`, `toggle-overwrite`, `new-line`,
  `new-line-and-indent [width|tab|tabs]`, `open-line`, `insert-slash`,
  `self-insert-and-indent`. The usual `key C-space` + `point <offset>` script
  lines form mark/point selections. Profile bindings, A-x execute, command run
  and `C-h k` describe-key work for the new commands on editable surfaces.
- `test-editops.sh` covers legacy and `--windowed-view` service views:
  command table/A-x/describe-key, Tab/C-x Tab/C-c ;/A-z, undo/redo byte-exact
  save with CRLF/mixed tabs, mark/point regions, per-language comment
  roundtrips, trailing whitespace and flush/keep lines, untabify, read-only
  role denial and Code/Dir safety, token/env-secret non-leak.
  `tests/103-newline-indent.sh` (run by `test-headless.sh`/`make check`) covers
  Enter/new-line+indent/C-j/A-j, JsDoc slash close, `}` self-insert, script
  hooks, profile bindings/A-x/command-run/describe-key, editable vs
  Code/Dir/prompt Enter/C-j/A-j routing, PPM and token/env-secret non-leak;
  `tests/114-open-line-dir.sh` covers `C-x o` open line (key/A-x/profile/
  script/selection/undo/redo/describe-key, non-editable/prompt guards, no pane
  switch, C-o/pane-next intact) and `C-x d`/`C-x C-d` open-dir prompt
  open/submit/cancel/validation/recents, C-x C-j parent unchanged and token/PPM
  checks; `test-keys.sh` covers the live xkb rawkey Enter/C-j/A-j editable vs
  Code path, live C-x o/C-x d/C-x C-d and live rawkey Alt+/ dabbrev completion
  (`A-/` token/cycle).

## Local dabbrev completion (`complete` / `A-/`)

The editable service core and host implement Electron-Bred-style dabbrev
completion (`js/wode-complete.mjs`, no popup) through `complete` / `A-/`:

- Keys and registry: `A-/` (real xkb Alt+/ tokenizes `A-/`) runs `complete`
  on editable surfaces and is listed in the command registry (`complete`, key
  display `A-/`, editable mode) for A-x execute, `C-h k` describe-key, profile
  bindings (e.g. `C-c c -> complete`) and script hooks (`complete`,
  `command run complete`). `C-x C-r` remains `redo` (existing script/service/API
  alias and `C-x C-r`/`C-x r` bindings unchanged); `C-h k C-x C-r` describes
  `redo`, and live Alt+/ no longer produces `C-x C-r`.
- Semantics: extracts the whitespace-delimited word before point on the
  current line (UTF-8 safe); gives `word empty` with no mutation at line start/
  before a word/only whitespace. Candidates are token starts (line start or
  after whitespace) matching the word followed by at least one non-whitespace
  rune, inserting only the suffix; NUL/control bytes are barriers. Search
  order is visible lines before point (nearest backwards), visible lines after
  point (nearest forwards), remaining current buffer before/after, then other
  open buffers in stable open-buffer order. The core has no scroll offset, so
  the visible window is approximated as `rows` lines centered on point's line;
  ctags phase 7 is not supported/skipped. Current-buffer input is bounded by
  the 16 MiB edit cap, total scan by 4 MiB per search, and tried suffixes by
  1024.
- Cycling and reset: repeated `A-/`/`complete` replaces the previous suffix
  from the original word/anchor with the next unique candidate (duplicates
  skipped); exhaustion echoes `That's all` with no mutation (previous
  expansion retained) and resets state. A successful completion clears any
  previous echo (`That's all`, `word empty`, etc.) so the stale message does
  not remain in the top bar. Any other key/command, text/open/save event,
  buffer switch or external edit resets the cycle; cycle state is
  runtime-only and never serialized into canonical `.state`/`.frame`/`.trace`
  or restore/protocol data. Each accepted insertion/replacement is one normal
  undoable edit (one snapshot per press; undo steps back through cycle steps),
  maps an active mark, updates modified/dirty/diffs/effects, and goes through
  the normal `word empty`/`That's all` echo status line with bounded/escaped
  host rendering (displayed as the bare message, without an `echo: ` prefix).
- Safety: editable-only guard in host routes/validates; Code/Dir surfaces log
  structured `not_editable`/shrug with no mutation and no service apply event;
  editable output views route through the same service edit path; open host
  prompts shrug `A-/`; read-only role and Dir/
  Code focus reject through service `capability_denied`/`read_only_view` with
  no `seq` bump. `C-x C-r` redo regression stays green.
- Coverage: `tests/109-dabbrev-complete.sh` covers registry/A-x/describe-key/
  profile/script hooks, same-line/before/after/other-buffer/duplicate-skip/
  cycling/exhaustion/word-empty echo, undo/mark/dirty, C-x C-r redo, Dir/Code/
  prompt safety, windowed view, PPM change/ink, and token/env-secret non-leak;
  `test-keys.sh` drives live xkb rawkey Alt+/ tokenization/cycling; Go/C
  parity is `scenarios/examples/dabbrev-complete.scn` and Go unit/service
  coverage is `dabbrev_test.go`.

## Electron-Bred edit keys and commands

Service-mode editable views route the merged Go core edit keys/commands through
the host with their canonical key tokens:

- Keys (editable surfaces only): `A-d`/`A-Delete` delete next word,
  `A-Backspace`/`A-BS` delete previous word, `A-c`/`A-l`/`A-u`
  capitalize/lowercase/uppercase the next word group, `A-t` transpose words,
  `C-x t` (pending `C-x` prefix) transposes chars, `A-=` counts the marked
  region without mutation, and
  `C-A-a`/`C-A-e` move to top-level start/end. The xkb path formats Alt+Delete,
  Alt+Backspace, Alt+=, and Ctrl+Alt+a/e; delete-word replies carry a bounded
  `clipboard:{action:"delete-word",text,bytes}` payload which the host
  consumes like copy/cut to update/publish the Wayland CLIPBOARD selection
  (safe logs report action/bytes only, never buffer text). Non-editable
  Code/Dir surfaces consume these keys locally with
  `edit_command`/`clipboard ... not_editable no_mutation=1` and send no apply
  event; editable shell/compile output views run them through the same editor
  path; read-only roles receive `capability_denied` without mutation.
- Commands (A-x execute, command run, C-h k describe-key, editable mode only):
  `delete next word` (`A-d`), `delete previous word` (`A-Backspace`),
  `capitalize word` (`A-c`), `lowercase word` (`A-l`), `uppercase word`
  (`A-u`), `transpose words` (`A-t`), `transpose chars` (`C-x t`),
  `count region` (`A-=`), `top level start` (`C-A-a`), `top level end`
  (`C-A-e`). They dispatch to the service command equivalents; aliases in
  describe-key resolve to the primary command. Core mode keeps these
  service-only commands as structured context mismatches/no-ops.
- Script hooks: `delete-next-word`, `delete-previous-word`,
  `capitalize-word`, `lowercase-word`, `uppercase-word`, `transpose-words`,
  `transpose-chars`, `count-region`, `top-level-start`, `top-level-end`.
  Profile `bindings` can target all registry commands.
- `test-editops.sh` covers registry/A-x/describe-key, key routes and aliases,
  pending `C-x t`, undo/redo/dirty/save, count-region echo/status
  non-mutation, read-only/Code/Dir safety and token non-leak;
  `test-clipboard.sh` covers delete-word clipboard sync/publish and log
  redaction; `test-headless.sh` covers profile bindings and PPM evidence.


## Native horizontal long-line scrolling and display-cell widths

Long lines no longer stop at the pane edge, and wide/combining characters use
deterministic display-cell widths in editable panes (legacy service views,
negotiated `--windowed-view`, and the core/scenario buffer). The pure host
width helper models tabs as 8-column stops, ASCII printable/control bytes
(controls expanded to one space) as 1 cell, combining marks and zero-width
format characters (U+0300-U+036F, U+200B-U+200F including ZWJ, variation
selectors U+FE00-U+FE0F/U+E0100-U+E01EF, other common combining/format ranges)
as 0 cells, East Asian Wide/Fullwidth plus common emoji ranges (Hangul, CJK,
Hiragana/Katakana, fullwidth forms, U+1F000-U+1FAFF, U+2600-U+27BF, planes
2/3) as 2 cells, and invalid bytes/lead steps as 1 cell. ASCII-only rendering
and output remain byte-identical.

Service panes store the horizontal offset in display cells in the existing
`scroll.x` field through `view-scroll` absolute `x` requests; core and
non-pane/legacy fallbacks keep a window-local offset. Lines are expanded with
wide-aware tab stops, sliced by display-cell clusters (a base plus attached
zero-width marks), and shaped only for the visible slice. A scroll offset that
lands inside a wide glyph includes that glyph shifted left by the sub-cell
offset and clipped cleanly at the pane content rectangle (never dropping or
half-starting the cluster or spilling into a neighbor pane); combining marks
stay attached to their base and are not used as an isolated slice start.
HarfBuzz cluster pen advances are normalized to logical display cells for
wide/zero-width clusters so cursor/click/hscroll geometry matches the cell
model even when the font's glyph advance differs; syntax span source byte maps
are preserved across expanded/sliced bytes.

The cursor display column is computed from the line text up to the active
entry point offset (legacy view `point.offset` and windowed entry
`point.offset` are parsed; fallback is the existing rune-step `point.col` when
offset/line text is unavailable). The cursor is drawn at
`(display_col - scroll_x) * cell_w` and hidden when outside the visible
columns. Auto-reveal and clamping use display columns:
`max_scroll_x = max(0, max_display_cols(visible lines and cursor line) -
viewport_cols + 1)`. Explicit controls: `C-x ,` / `C-x .` scroll left/right by
8 columns, `C-x {` / `C-x }` scroll by one page (`viewport_cols - 1`), and both
are registered `A-x` commands (`scroll left`, `scroll right`, `scroll left
page`, `scroll right page`). The horizontal pointer axis and Shift+vertical
wheel/touchpad feed the same path; `A-<`/`A->` remain buffer start/end and
`C-a`/`C-e` line start/end.

Mouse clicks translate the viewport cell by adding the pane's `scroll.x`
(display cells) then map abs display cell -> byte offset with the wide helper:
the tab rule is unchanged (inside a tab stays at tab start; tab end advances
past it), clicks inside a wide glyph map to the glyph start, clicks at/after
its end advance past it and attached combining marks, and past EOL/EOF clamps.
Legacy clicks use local full-line mapping. Windowed clicks map locally from the
host window/entry line text when available (global line start from entry
`point.offset` plus window lines, or `view-point(line, 0)` for line origin when
needed); whole-column service `view-point` is only a fallback when line text is
unavailable and keeps its legacy 1-cell-per-UTF-8-step semantics. Services
without `view-point` preserve the explicit unsupported no-op log/no set-point
behavior.

The cursor-color PPM probes and multi-pane checks live in `test-editops.sh`
phases 6e-6g, plus wide-specific phases 6h-6j covering legacy/windowed cursor
columns after arrows/typing/composing/open-file, click roundtrips inside/around
wide glyphs and combining marks, tab/wide hscroll clamp/reveal, syntax slicing
across wide/combining chars, mid-wide-glyph pane clipping with neighbor pixels
unchanged, and read-only Code/Dir safety (`test-headless.sh` covers the core
buffer wide cursor/hscroll/PPM). Script hooks: `scroll-x <dx>`,
`scroll-to-x <x>`, `axis horizontal <val>`, `axis-shift vertical <val>`,
and `axis-ctrl vertical <val>` (Ctrl-zoom test override, plus existing
`click`/`key`). Additive logs/fields:
`host_hscroll ... max_line_cols=<n>`, `service_hscroll` (existing `target_col`
is a display column), `service_surface ... point_offset=<n>
display_col=<n>`, and
`script_step ... max_line_cols=<n> display_col=<n> point_offset=<n>` (never
buffer text). Existing vertical `service_reveal` lines keep their format.
Limitation: no full UAX#29 grapheme-cluster shaping/wrapping (emoji ZWJ
sequences use deterministic per-codepoint cell widths) and no persistent
per-line shaping cache yet; the visible-slice shaping path avoids fully
clipped prefixes/suffixes per frame.

## Native smooth scrolling / frame-paced scroll coalescing

The interactive service scroll path used to stall once per pointer-axis flush:
`host_pointer_axis_event_impl` accumulated fractional touchpad/wheel deltas into
`axis_pending_dy`/`dx`, `host_scroll_flush` called `host_scroll_by`, and
`host_scroll_by` called `host_send_window_request` which synchronously ran
`host_pump_service(..., wait_idle=1)` (polling the service socket until the
`view-scroll` response arrived) before returning to the Wayland event loop.
High-rate touchpad events and every 16 ms kinetic fling tick therefore blocked
input dispatch/redraw on a full service round trip, queued repeated
`view-scroll` requests for positions that were never presented, and could
delay/quantize fling decay. Core `host_scroll_by` updates and overlays never had
that service wait, only the service-pane path did.

Interactive event-loop scrolls now use a nonblocking frame-paced pipeline:

- The event loop enables it automatically (`info host_scroll_async_mode
  mode=async source=event_loop`); script-only runs keep synchronous per-step
  requests so M7-T1/M8-T17 stay deterministic, while `--async-scroll` opts a
  script run into the async path for focused coalescing tests (`source=flag`).
- `host_scroll_flush` queues axis/fling deltas (`host_scroll_async_queue`,
  clamped to `AXIS_MAX_BURST_STEPS`) instead of calling the service. The loop
  dispatches at most one nonblocking `view-scroll` request per presented frame
  (`host_scroll_async_pump`/`host_scroll_async_dispatch`), early enough that the
  response is ready for the next `wl_surface.frame` callback. Additional
  wheel/touchpad/fling flushes arriving during that frame sum into the pending
  delta and are coalesced into the single next request carrying the latest
  position; the render loop still presents only the newest service view.
- Responses are completed out-of-line in `host_pump_service`
  (`host_scroll_async_complete`, matched by request id/outstanding sync count)
  with no wait; a `conflict` response requeues the delta for the next dispatch
  using the refreshed view (normal host `view-scroll` requests omit `base_seq`
  because unrelated live Code audit events bump the global service seq). A completed scroll reply that needs no
  visual redraw (for example a boundary-clamped `view-scroll` whose visible
  hash is unchanged, or a reply that never updated the view) releases the
  per-frame `scroll_async_frame_sent` gate via
  `host_scroll_async_frame_release` instead of waiting for an unrelated
  present; queued reverse/continuing deltas then dispatch immediately without
  presenting an unchanged frame or spinning while pegged at a bound. A normal
  visible reply keeps the gate until its frame is presented, and
  `host_scroll_async_wake_needed` makes the event-loop poll return for ready
  pending deltas without busy-looping while a frame gate or in-flight request
  must wait. Any synchronous key/click/command/script op that needs the
  service drains queued/in-flight scroll work first
  (`host_scroll_async_drain`) so base_seq serialization and controller behavior
  stay deterministic. Describe/Buffers/samples/options overlay scroll remains
  local and never enters the service pipeline.
- Interactive key paging (`Space`/`Backspace`, `C-v`/`A-v`, `Page_Down`/
  `Page_Up`, `j`/`k`) on non-editable service panes (Code, VC log, listing,
  output without the footer offset) queues through the same
  `host_scroll_async_enqueue` frame-paced pipeline in the event loop, so key
  repeats coalesce and never block input on one service round trip; editable
  point-follow paging keeps the synchronous `view-scroll` + `set-point` path,
  and `--script` runs stay deterministic unless `--async-scroll` is set.
- Interactive fling integration ticks at 8 ms
  (`AXIS_FLING_INTERACTIVE_TICK_MS`, coalesced to visual frames), while script
  fling `scroll-tick`/event-time math keeps the deterministic 16 ms
  `AXIS_FLING_TICK_MS` and existing velocity/decay/distance/cancel/bounds
  contracts unchanged. Touchpad accumulation constants
  (`AXIS_TOUCHPAD_UNITS_PER_LINE`, `AXIS_STEP_UNITS`, value120/discrete,
  horizontal safety) are unchanged. Physical `wheel`/`wheel_tilt` notches
  scale their scroll steps by `AXIS_WHEEL_LINES_PER_NOTCH` (3 lines/columns,
  matching Electron/Chromium's default), while touchpad/finger axes, kinetic
  fling and Ctrl+wheel zoom keep their one-step mapping.

Additive evidence logs (existing `window_request`, `pointer axis_flush`,
`pointer axis_fling`, `pointer scroll_tick`, `host_scroll`, `host_page` formats
and fields are unchanged): `info host_scroll_async action=send id=wN dy=...
dx=... coalesced=N inflight=1`, `info host_scroll_async action=complete id=wN
ok=0|1 wait_ms=... coalesced=N dy=... dx=... inflight=0`, `info
host_scroll_async action=frame_release reason=no_visual_change|no_view_update|
no_dirty_rows|script_frame pending_dy=... pending_dx=...`, `info
host_scroll_settle ok=1 batches=... requests=... completed=... wait_ms=...
max_wait_ms=... pending=... inflight=...`, and the exit summary `info
host_scroll_summary mode=async batches=... requests=... coalesced=...
completed=... wait_ms=... max_wait_ms=... pending=... inflight=...
conflicts=... frames=...`. `wait_ms` measures dispatch-to-response processing
per request; `coalesced = batches - requests`; no buffer text or capability
token enters any log.

Window requests use the same rebase policy under live stream churn:
`view-scroll`, `builtin`, Code prompt/steer, and Code
session/permission/question/control ops omit `base_seq` because they target
stable ids and must not spin on
unrelated audit events; other session/view ops retry once with a
window-origin unconditional request on conflict (`info
host_window_conflict_fallback id=wN op=... attempt=N new_seq=N
reason=rebaseable`); file/Dir/buffer mutations keep the bounded retry loop plus
a final unconditional fallback (`reason=retry_exhausted`) so user actions are
not silently dropped. Unconditional requests log `base_seq=-1` (matching the
input-pipeline apply fallback). `tests/241-window-churn.sh` covers Space/
Backspace paging and Code prompt submit during continuous file-watcher seq
churn with zero view-scroll/code-prompt conflicts.

`test-headless.sh` keeps the M7-T1/M8-T17 sections passing and adds M8-T17S:
`--async-scroll` queues seven touchpad axis events across three
nonempty flushes and proves one coalesced `view-scroll` on `scroll-settle`
(`batches=3 requests=1 coalesced=2 dy=3`,
pane `first_line=3`, PPM shift, token non-leak), then runs a live interactive
fling showing multiple 8 ms `scroll_tick` flushes fold into fewer per-frame
requests (`ticks > requests`, `requests <= frames + 1`, zero conflicts, timing
summary, PPM/token checks). `tests/151-touchpad-bounds.sh` covers touchpad
axis scrolling to the top and bottom, continuing outward at the clamped bound
(service `ok=1` no-op reply, `frame_release`, no stuck pending state and no
busy redraw loop), then reversing/continuing in the valid direction for both
sync and async event-loop paths, coalesced async deltas across a boundary
no-op, fling stop-at-bound followed by a reverse gesture, PPM frame movement,
token non-leak and bounded request/frame counters.

Pointer/touchpad/wheel scroll targets the pane under the pointer rather than
the focused active pane (`host_pane_at_xy`/`host_scroll_pane_target` in
`host_input.c`). Pane hit-testing uses the service pane cell rectangles with
the same scale/margin/content-origin math as pointer paste/modeline hit tests;
the resolved pane id is sent as the explicit `pane` of `view-scroll`, leaving
focus/active pane unchanged. The target id is carried with queued/in-flight
async scroll deltas so coalescing cannot mix panes, and an active touchpad fling
latches its starting pane until the fling stops (bounds checks use that latched
pane). Non-active host special panes (About/Man/VC/Buffers/etc.) scroll through
the existing pane-local scroll handlers with a temporary pane/kind override so
clamping, cache and per-pane render stay consistent; assist sidebar, prompts,
context menu and pointer-over-chrome precedence remain intact, and
script/headless input without pointer focus keeps the legacy active-pane
fallback (keyboard/script `scroll` always targets the active pane).
`tests/241-pointer-pane-scroll.sh` covers split editable panes, inactive
special pane, fling latch, horizontal/shift-axis targeting, chrome no-op,
script active fallback and async per-pane coalescing.

## Native ordered non-blocking interactive input pipeline (todo 012)

Interactive key/text/point/selection/Dir-move input used to call
`host_send_apply_json`/`host_send_window_request` synchronously in the Wayland
event loop: each key waited for a full service round trip, so a burst queued
behind the service or a concurrent `seq` bump delayed dispatch and could drop
or conflict under background watcher/Code/agent churn. Interactive event loops
now enable an ordered, request-id-correlated input pipeline (`info
host_input_mode mode=async source=event_loop`; `--script`, `--send-key`,
`--send-text` and other script-only runs keep the synchronous path so existing
deterministic log/order contracts are unchanged).

- Eligible asynchronous operations are `apply` key/type/point/selection events
  and Dir `move`/`select` window requests. They enqueue into a bounded FIFO
  (`HOST_INPUT_QUEUE_CAP=512`) and send one request at a time; the event loop
  still dispatches Wayland events/frames while waiting for the response.
  Completion is out-of-line in `host_pump_service` (`host_input_pump`), tracked
  by a per-request id so out-of-order service events cannot confuse the
  in-flight op. Cursor/selection reveals are deferred until the queue is empty
  (`host_input_post_pump`) so a completion cannot re-enter service sending from
  inside the pump.
- Explicit ordering barriers (`host_input_barrier`) drain all earlier queued
  input before save/quit/commands/prompts/clipboard/resize/focus/navigation
  and synchronous window operations, and before async scroll dispatch/barrier
  handoff (`host_scroll_async_dispatch` yields to an in-flight input request;
  scroll drain runs before the next input request). Buffer overflow
  (`host_input_backpressure`) blocks through the barrier rather than dropping
  input.
- A stale-`base_seq` conflict is retried in place with a fresh `base_seq` from
  the current/conflict view, preserving strict input order. Up to
  `HOST_INPUT_CONFLICT_RETRIES=8` retries are attempted; after that one final
  unconditional window-origin retry omits `base_seq` (`0` fallback attempt)
  so user characters are never silently dropped under sustained seq churn. If
  even that conflicts, the op is counted exhausted and reported. Service
  disconnect/quit aborts outstanding work with accounted `dropped` entries.
- Additive evidence logs (no per-key text/capability secrets; no log per
  retry for normal keys beyond the bounded summary):
  `info host_input_mode ...`, `info host_input_retry ...` (retry/fallback
  attempts; blocked at one per retry, not every input), `info
  host_input_conflict_fallback ...`, `info host_input_conflict_exhausted ...`,
  `info host_input_backpressure ...`, `info host_input_abort inflight=...
  queued=... reason=...`, and exit `info host_input_summary mode=async
  queued_max=... requests=... completed=... retries=... conflicts=...
  fallbacks=... exhausted=... errors=... backpressure=... dropped=...
  wait_ms=... max_wait_ms=...`. Existing `window_event type=apply ...` and
  `window_request ...` formats remain (fallback apply logs `base_seq=-1`).
  The latency recorder correlates async request send/response with the same
  request id (`svc_rtt_ms`/`svc_total_ms`/`queue_ms`), so `--latency-samples`
  and `tests/110-interactive-latency.sh` contracts are unchanged.
- Windowed/view-only conflict responses are bounded by the service (see
  `logic-go/PROTOCOL.md`): they omit canonical `state`/`frame` and set
  `state_omitted:true`/`frame_omitted:true`, carrying only the negotiated
  `view` + seq metadata; legacy v1 conflicts retain `state`/`frame`/`view`.
- `tests/118-input-pipeline.sh` pins rapid key/text burst ordering, undo/redo,
  save/quit/prompt barriers, file-watcher seq churn with retry/rebase, Dir
  move/select under dir-watcher churn, bounded windowed conflict,
  `--async-scroll`/M8-T17 regression, sync `--send-key`/`--send-text`, service
  disconnect with queued input, latency evidence, and token non-leak; existing
  `tests/082-m8-touch-scroll.sh`/`tests/110-interactive-latency.sh` remain
  passing.

## Frame pacing and interactive latency floor (todo 030)

The recorder splits each input into queue/pipeline wait (`queue_ms`), service
RTT + host view update (`svc_rtt_ms`/`svc_view_ms`), response→redraw start
(`redraw_wait_ms`, with the portion blocked by an outstanding frame callback in
`frame_wait_ms`), render (`render_ms`), commit (`commit_ms`) and commit→frame
callback (`commit_to_frame_ms`). On the headless 4000×2400 geometry the
remaining small-file latency is dominated by compositor frame pacing (Weston's
observed ~25 ms headless callback period), not host parsing/render; service
work (Dir/watcher, streaming Code) and shared-host load dominate the heavier
scenarios.

Host-side reductions keep frame pacing correct without adding extra frame
periods:

- The event loop only uses a zero-timeout poll when a redraw can actually
  present; while frame pacing or buffer rotation blocks presentation it sleeps
  on the Wayland/service fds (the service fd is already in the main poll set),
  avoiding a 100%-CPU spin during each pending frame.
- Each commit attaches its own `wl_surface.frame` callback (up to
  `HOST_FRAME_INFLIGHT_MAX` = 2, one per shm buffer) and frame-done attribution
  matches the callback's frame sequence. `redraw_if_needed()` may present while
  an earlier callback is pending only when a non-busy buffer exists and fewer
  than two callbacks are in flight; otherwise it waits for callback/release.
  This lets rapid typing/scroll present once per input as soon as a buffer is
  free instead of always waiting an extra full frame period, while the
  existing double-buffer canvas sync keeps partial damage correct on either
  buffer. Script/`present_sync` paths still wait for all outstanding callbacks.
- The assist sidebar scene-level fingerprint uses geometry only; visible
  sidebar line content is hashed per row, so hidden/sidebar-chrome-only
  changes do not force full redraws while visible updates still dirty only
  the affected rows.
- Consecutive plain key/text events stay one ordered request per input instead
  of being batched: each service apply is its own undo-group/conflict unit, so
  batching would change undo grouping and conflict retry/fallback semantics.
  `tests/122-frame-pacing.sh` pins the pipelined frame behavior, ordered rapid
  typing/scroll, exact saved content, per-commit frame attribution and
  partial-vs-full PPM parity in legacy and windowed modes.

Measured on 2026-12-22 with `bench/latency.mjs baseline --repeat 2` on the
focused subset (headless Weston 2000x1200@2, main `71b5ac494` before vs same
main plus this card after, same service binary; loadavg 3.5-6.6, p50/p95/max
ms):

| Scenario | before input→commit | after input→commit | before input→frame | after input→frame |
| --- | --- | --- | --- | --- |
| typing-smallfile-legacy | 47.6 / 67.7 / 351.5 | 5.2 / 16.4 / 33.5 | 76.0 / 365.4 / 385.6 | 29.4 / 42.1 / 67.4 |
| typing-smallfile-windowed | 48.0 / 64.4 / 72.2 | 6.7 / 29.1 / 38.5 | 75.0 / 92.3 / 98.5 | 30.2 / 50.0 / 76.8 |
| typing-largefile-windowed | 61.7 / 80.8 / 88.5 | 12.3 / 29.3 / 51.4 | 91.0 / 113.2 / 123.3 | 33.7 / 54.8 / 82.5 |
| repeat-key-smallfile-windowed | 44.1 / 57.8 / 57.8 | 33.8 / 45.9 / 45.9 | 68.7 / 153.7 / 153.7 | 63.0 / 85.8 / 85.8 |
| scroll-large-windowed | 73.5 / 90.5 / 90.5 | 179.5 / 245.5 / 245.5 | 106.3 / 117.9 / 117.9 | 257.1 / 340.5 / 340.5 |
| dir-large-watcher-windowed | 49.9 / 161.3 / 161.3 | 150.8 / 1085.6 / 1085.6 | 91.2 / 203.2 / 203.2 | 382.9 / 1254.8 / 1254.8 |
| cockpit-edit-windowed | 60.7 / 106.0 / 123.0 | 229.2 / 337.4 / 344.5 | 96.3 / 148.3 / 159.5 | 239.0 / 352.6 / 357.0 |

Before values include full redraw on hidden-assist churn and the old frame
attribution that could credit queued inputs before their own response; after
values use the corrected attribution. Heavy service scenarios (scroll/Dir/
cockpit) varied strongly across repeats under shared-host load (second focused
repeat: Dir 220/248 ms, scroll 219/323 ms, cockpit 446/463 ms p95; typing
stayed 18/41 ms), so their absolute service RTT dominates and is owned by
011/031/025. After breakdown for typing-smallfile-windowed p50/p95: queue
0.03/0.04, svc_total 2.4/4.9, svc_view 0.09/0.10, redraw_wait 0.5/13.0
(frame_wait 7.1/23.0 of samples blocked by an outstanding callback), render
1.8/3.1, commit 0.01/0.015, commit→frame 23.1/34.5 ms. Thus roughly two-thirds
to three-quarters of the remaining small-file input→frame time is unavoidable
frame-callback/refresh alignment on this headless seat; fixed host/service
overhead is ~9 ms mean. Proposed realistic p95 budgets (idle/owner display to
ratify; not gated): small-file typing/repeat input→commit ≤ 25 ms and
input→frame ≤ 35 ms (≈2 60 Hz periods); large-file windowed input→commit ≤ 50 ms
and input→frame ≤ 75 ms; service-bound Dir-watcher/cockpit end-to-end follows
the service response budget once 011/031/025 land, with host-attributable
queue+view+render+commit p95 ≤ 25 ms.

### Pipelined-buffer correctness and controlled A/B follow-up (todo 047)

The two-in-flight buffer pipeline was reviewed and hardened without changing the
service, PPM/canonical contracts, or adding wall-clock assertions to
`make check`:

- Busy buffers now accumulate a merged union of dirty bands missed since their
  last attach (`missed_*` diagnostics deduplicated, so repeated renders over the
  same rows do not inflate the count), sync those rows from the canonical canvas
  while idle, and retain the merged pending damage until their next commit so
  the compositor damage covers every row that changed while the other buffer was
  presented. The picked buffer's attach is byte-compared with the canonical
  canvas before commit when `--verify-frame-parity` is enabled, with per-frame
  `inflight`/`busy_buffers`/`catchup_*`/`damage_*`/`parity_*` fields and a
  `warning=frame_parity_{mismatch,unverified}` diagnostic (unverified frames are
  counted as `-1`, not as verified).
- Resize teardown cancels pending one-shot frame callbacks before the NULL
  surface commit and shm-buffer reallocation, notifies the latency recorder of
  their committed frames, and records `resize_cancels`/
  `resize_cancel_callbacks`/`resize_cancel_max` so tests can prove a resize
  happened with callbacks in flight without stalling at the two-callback cap.
- Event-loop `dispatch_polls`/`dispatch_zero_polls`/`host_cpu_ms` diagnostics
  pin that zero-timeout polls track actual work and blocked tails do not spin.
- Tests: `122-frame-pacing.sh` now checks exact scheduler action order/count
  (no lost/duplicated/reordered inputs), increasing input/frame seq, two
  callbacks in flight, busy-buffer catch-up damage/parity, resize with pending
  callbacks (via the additive test-only `control-frame` latency-bench hook that
  queues maximize/unmaximize right after a committed frame, arms one real
  uncommitted `wl_surface.frame` callback so pending-callback teardown stays
  deterministic even if the just-committed callback already completed, and
  pauses bench input until the configure arrives), setup-step
  partial-vs-full PPM parity, no spin CPU, nonzero-tail
  bench, and token non-leak; `113-render-hotpath.sh` verifies per-attach parity
  on all cases and 27 intermediate real-callback transition steps
  (maximize/unmaximize/zoom/theme/execute overlays/splits/open-file prompt/save)
  against full-redraw PPMs plus token non-leak; `110-interactive-latency.sh`
  validates the additive meta/frame diagnostics and off-by-default parity
  sentinel while stdout/PPM stay identical and the token does not leak;
  `118-input-pipeline.sh` enables per-attach parity checks across ordered
  burst/conflict/prompt/quit/sync/disconnect runs and verifies burst parity in
  its latency samples.

Controlled same-window A/B (headless Weston 2000×1200@scale 2, focused 9
scenarios `--repeat 2`, same current service binary, pre-030 host built from
`71b5ac494` whose host source is identical to `0e56a72a1`, current host from
this branch at `8a2e9dfac`, all 9 PASS twice): order `pre → current` ran
01:06:21–01:06:41 / 01:06:56–01:07:16 with loadavg `0.32/0.84/1.18 →
0.95/0.95/1.21` then `0.88/0.94/1.20 → 1.21/1.01/1.22`; reverse order
`current → pre` ran 01:08:33–01:08:53 / 01:08:53–01:09:13 with loadavg
`0.56/0.85/1.15 → 0.99/0.93/1.16` then `0.99/0.93/1.16 → 1.49/1.05/1.20`.
Full p50/p95/max table and current breakdown are in `bench/LATENCY.md`.

Verdict: the large scroll/Dir/cockpit regressions in the 030 table are not
reproduced against the pre-030 host in the same window. Typing/repeat improve
sharply (small-file render p95 ~17–22 → 4–10 ms; input→commit p95 ~47–60 →
15–32 ms; input→frame p95 ~73–86 → 40–64 ms), Dir-watcher and cockpit-edit
improve (Dir input→commit p95 155–156 → 85–106 ms, frame p95 227–241 → 135–154;
cockpit commit p95 50–65 → 44–47 ms, frame p95 86–133 → 101–112 with conflicts
25–28 → 10 and service CPU 420–440 → 290–310 ms), scroll input→commit is
neutral (p95 68.8–75.7 vs 66.7–76.2 ms), and code-stream-only has 0 inputs and
passes both (8–10 external frames, comparable service CPU). Scroll input→frame
is +19–27 ms p95, but the pre-030 recorder under-reported it: its own p95
input→commit + commit→frame (`75.7 + 56.7 = 132.4 ms`) exceeds its reported
input→frame p95 (`101.5 ms`), and cockpit likewise reported commit p95 below
its own queue+service+render; the corrected recorder matches frame callbacks by
sequence and only credits commits after response/view updates. Current scroll
breakdown shows neutral commit, `commit_to_frame` ~54–57 ms p95, render p95
28–35 ms, and no zero-timeout spin. No further host pipeline fix is needed;
the 047 fixes remain the buffer catch-up/correctness and resize-stall fixes
above.

Budgets (proposal only; not gated): keep 030's small-file typing/repeat
input→commit p95 ≤ 25 ms and large-file windowed ≤ 50 ms (observed 15–32 ms);
re-propose small-file typing/repeat input→frame p95 ≤ 50 ms on headless seats
(observed 40.7–50.4 ms; 030's 35 ms ignores ~24–25 ms commit→frame pacing plus
frame_wait), large-file windowed ≤ 75 ms (observed 63.6–63.7 ms), and
host-attributable `queue+render+commit` p95 ≤ 40 ms for service-bound
scroll/Dir-watcher/cockpit (observed ~28–35 ms fastest render case scroll,
~25 ms Dir, ~12 ms cockpit) with end-to-end tied to service RTT/frame pacing.
Structural assertions (parity, two-callback cap, input order, no spin/leak,
exact save) stay in default tests; timing remains informational.

## Native search UI (`search files`, `search lines`, `search buffers`)

The native host provides Bred `ext/search-files`, `ext/search-lines` and
`ext/search-buffers` equivalents backed by the async service ops
`workspace-search`/`workspace-search-cancel` and `search-open`
(`logic-go/PROTOCOL.md`). Commands registered for `A-x`/execute (service
windows, all surfaces): `search files` and `search files recursively` (literal
mode), `match files` and `match files recursively` (regex mode), `search lines`
and `match lines` (focused buffer, literal/regex), and `search buffers` and
`match buffers` (all open buffers, literal/regex). A command opens the window
prompt kind `search-query` with Bred prompt titles (`Search Buffers`,
`Search lines`, `Search files`, `Search files recursively`); Enter submits
with the current path (default `.`),
`Tab` opens `search-path` to edit the workspace-relative subdir for file
searches (Tab returns to query, Enter searches), `A-c`/`C-c` toggles file-search
case sensitivity, and Escape/`C-g` cancels. Empty/over-long queries stay in the
prompt with `host_prompt_error` (`empty_query`/`query_too_long`, no request).
`search files` uses the `core.search.files.recurse` bool option (default 0,
host builtin option in the Options overlay) and a single `C-u` universal
argument inverts it; `search files recursively`/`match files recursively`
always recurse. File prompts keep a bounded `search files` history; lines and
buffers share the bounded Bred `search lines` history (`A-p`/`A-n`/Up/Down
recall, `C-p`/`C-n` move the prompt point, as with other editable prompts);
both persist per profile in `<profile-dir>/hist.json` (`histories["search
files"]` / `histories["search lines"]`).
Buffer/line searches are case-insensitive by default, scan live open buffer
contents (including unsaved edits), and use `scope:"buffers"|"lines"` with
per-match `name`/`buffer_id`/`view_id`/`row`/`offset` metadata. Results rows
show `name:line: text` for buffers, `line: text` for lines, and
`path:line:col: text` for files.

On submit the host sends one asynchronous `workspace-search` request (query,
path, regex, case sensitivity, scope, recurse, limit, timeout; file defaults
case-sensitive, limit 200, timeout 5000 ms; buffer/line searches default
case-insensitive) and opens/focuses a pane-local persistent service builtin
buffer (`surface:"search"`, title `Search`, restore policy `cleared`) rendered
host-side as `HostSearch` in the current pane instead of a global overlay.
The Search pane suppresses its separate modeline row (the first line already
carries the title) and its header shows the matching Bred kind title with the
live query highlighted in the first line (`Search Buffers: <query>`,
`Search lines: <query>`, `Search files: <query>  in <actual-dir>` /
`Search files recursively: ...`; `searching...`, `no matches`, `truncated`,
`timed out`, `cancelled`, `invalid pattern`, `search failed`). The `in`
directory resolves `.`/relative paths to the actual absolute directory,
home-shortens it (`/home/matt/...` -> `~/...`) and renders each non-home path
element as a clickable link (`open-dir` for that directory, matching the
modeline/Dir path links). Result rows show `name:line: text` for buffers
(Bred's Search Buffers buffer uses a gutter with the source buffer name and
line number, so source names are expected), `line: text` for lines, and
`path:line:col: text` for files with display paths home-shortened (`~/...`);
no leading ordinal. The buffer appears as a truthful `kind:"builtin"` row in
the shared ring and Buffers list (focus/switch/split/close work like other
builtin buffers; query/result content is host-only and never persisted).
Truncated/timed-out/cancelled/capped details remain in the additive search
logs. The serialized service client tracks async request IDs
separately from sync responses, so other service requests keep working while a
search is in flight and an async response never clobbers sync response state.
Navigation: Up/Down/`j`/`k`/`n`/`p`/`C-n`/`C-p` (clamped), Home/End,
Space/Backspace/Page keys; Enter opens the selected match (`open-file` at its
exact line/col for files, `search-open` at the source view/offset for
buffers/lines) and leaves the Search buffer in the ring; `g` reruns the
current query/options in the same Search buffer (busy-safe, `search_rerun`),
`o` opens the selected result in the next pane (or splits horizontally,
`search_open_result ... other=1`), and Escape/`C-g` closes the Search buffer
and, while in flight, sends `workspace-search-cancel` using the original
request id. Stale responses are ignored (`search_stale`). Polling results and
navigation do not mutate buffers/views; opening the Search builtin buffer
itself is a normal service view open (one `seq` bump/ring update), while
query/result text never enters logs, snapshots or restore files.

Script hooks: `search open [files|lines|buffers] [literal|regex] [recurse|norecurse]
[case|nocase]`, `search scope files|lines|buffers`, `search recurse on|off`,
`search query <text>`, `search path <path>`, `search mode literal|regex`,
`search case sensitive|insensitive`, `search limit N`, `search timeout MS`,
`search submit`, `search run <text>`, `search wait [ms]`, `search
next|prev|select <n>|rerun|open-result [n]|open-other|history prev|next|cancel|status`. Additive logs
(`search_open`, `search_option`, `search_request`, `search_result`,
`search_select`, `search_open_result`, `search_cancel`,
`search_cancel_request`, `search_wait`, `search_status`, `search_stale`, plus
`service_search_response` and `host_status`) contain counts/status/flags only:
query text and match preview text are never written to logs, and prompt logs
and script step lines redact search arguments. Headless coverage lives in
`test-headless.sh` (literal/regex/case/subdir/no-match/truncation/timeout/
cancel/stale/error, prompt keys, navigation, exact-line open, async op
interleaving, PPM/ink, and query/result/token non-leak).

## Native persistent interactive Shell buffer (`shell`, GAP-03 shell half)

The native persistent interactive Shell buffer is backed by the edit-role
service `shell-open`/`shell-input` ops (`../logic-go/PROTOCOL.md`) and rendered
through the editable transient `output`/`shell` view (Shell modeline with
right-aligned busy/exit state and clickable absolute directory links; no
trailing busy footer row). Commands registered for `A-x`/execute and script
hooks: `shell` (open/reuse singleton), `shell run`, `shell previous`,
`shell next`, `shell clear`, existing `shell interrupt`/`rerun command`. Shell
keys: Enter submits the current `$ ` prompt line and pins the view to the
output end (streaming output follows bottom; scrolling up unpins, Enter
re-pins), Up/Down/A-p/A-n recall history, `g` self-inserts while running and
reruns after exit, `q` buries, `C-x k` closes and kills the shell process
group. Bred `js/shell.mjs` registers only `Cmd.add('shell', shell)` with no
default key binding, so `shell` is unbound/A-x/script only. Script hooks:
`shell open|input [text]|history previous|next|clear|interrupt|rerun|status|wait-idle [ms]`.
Logs (`host_shell`, `host_shell_status`, redacted `shell-input` requests,
`service_output` `interactive/busy/command_exit_code`) carry metadata only,
never shell input/output/history; restore stores only a safe `interactive:true`
marker.
Coverage is `tests/239-shell-interactive.sh` and
`../logic-go/interactive_shell_test.go`/`shell-check.mjs`.

## Native buffer comparison (`compare buffers`, `compare goto`, GAP-02)

The native equivalent of Bred `js/compare.mjs` is backed by the edit-role
service `compare` op (`logic-go/PROTOCOL.md`) and a read-only `kind:"compare"`
surface rendered by the host (patch modeline, diff add/del backgrounds,
separator/header/hunk/meta colors, cursor row). Commands registered for
`A-x`/execute and script hooks:

- `compare buffers` (global): requires the focused view to be a text buffer
  (editable document or transient shell/compile output); otherwise yells
  `Compare: not a text buffer` and does nothing. Opens the existing pane-local
  Buffers builtin in compare picker mode (prompt row `Compare <name> with: `,
  filter/edit/selection/Enter/Escape inherited from the switch picker; existing
  buffers logs remain), and on selection sends `compare action:"open"` for the
  original buffer and selected buffer. Diff success replaces the picker with
  the read-only `Compare: <nameA> ↔ <nameB>` view; identical buffers close the
  picker back to A and show `Compare: buffers are identical`; missing/non-text
  selections return to A with a structured yell; Escape cancels cleanly with no
  compare view or source mutation.
- `compare goto` (`e`/`Enter`/`Return`/`C-m` in compare mode): maps the cursor
  row to A (`-` rows) or B (`+`/context/header rows) via the unified hunk header
  and switches the active pane to the source buffer at that 1-based line.
- `compare goto other pane` (`o` in compare mode): same jump in the next pane,
  splitting horizontally when only one pane exists (Bred `Pane.nextOrSplit`).
- Compare-mode cursor keys: `n`/`j`/Down/`C-n`, `p`/`k`/Up/`C-p`, page keys,
  Home/End (`A-<`/`A->`), pointer click selection, `q` bury. Header/no-hunk
  rows report `No change on this line`; `compare status` and script hooks
  (`compare picker|open <a> [b]|cursor <n>|move next|prev|top|bottom|goto
  [line] [other]|status`) provide deterministic headless control. Source
  buffers are never mutated (only point navigation changes on goto); logs carry
  ids/counts/line numbers only (no diff/source content or tokens). Host UI
  coverage is `tests/237-compare-buffers.sh`; service tests are
  `logic-go/compare_test.go`.

## Native VC/Git read view (`C-x v` prefix, todo 039)

The native host provides a VC/Git special view backed by the
bounded async Go service ops `vc`/`vc-cancel` (`logic-go/PROTOCOL.md`). Truth
is the filesystem/Git worktree via argv-exec `git` (no shell), never Electron
UI state; read actions are read-only, the single scoped `apply` hunk action is
allowed to edit/command roles, and GitHub mutations (`hub-mark-read`,
`hub-mark-done`, `pr-branch`, `review-prepare`) are likewise edit/command-only.
Other local Git mutations (`commit`, `reset`, `stash`, `pull`, `push`, branch
switch/add/main/update) follow Bred by running fixed shell commands through the
normal `shell-run` output view (argv-safe quoting, no secrets in logs; commit
messages are redacted from request/prompt logs and persisted only in bounded
`hist.json` `commit` history). Commands `vc equal` (`C-x v =`), `vc equal branch`
(unbound command; `C-u C-x v =` universal-argument key path), `vc diff`
(unbound; explicit single-file `path`/`mode`), `vc status` (`C-x v v`),
`vc log` (`C-x v L`, full multi-line log), `vc log one-line` (`C-x v l`,
compact hash+subject log), `vc log search` (`C-x v S`, full `-S` pickaxe
prompt), `vc log search one-line` (`C-x v s`, compact `-S` pickaxe prompt),
`vc annotate` (`C-x v g`, blame view), `vc branch` (`C-x v b`, branch view),
`branch add`/`branch switch`/`branch main`/`branch *`/`branch update`,
`vc commit` (`C-x v c`, commit-message prompt + untracked y/n confirm + commit-result shell view),
`vc reset` (`C-x v r`, y/n confirm), `vc stash` (`C-x v w`), `vc stash apply`
(`C-x v a`), `vc stash drop` (`C-x v d`), `vc stash enumerate` (`C-x v e`),
`vc stash pop` (`C-x v o`), `stash open`/`stash apply`/`stash drop`, `vc show`
(`C-x v i`), `vc main` (`C-x v m`), `vc pull` (`C-x v u`), `vc hub` (`C-x v h`),
`vc prs` (`C-x v H`), `vc review` (`C-x v R`), `vc refresh` (unbound; `g` in
VC views), `vc next hunk` (`C-x v n`),
`vc prev hunk` (unbound; `p`/Shift-Tab in patch views), `vc push` (`C-x v p`;
runs Bred's `push` shell command in a shell output view, leaving untracked files untouched),
`vc apply hunk` (`a` in patch views, scoped
single-hunk apply/reverse), `vc next commit` (`>`), `vc previous commit`
(`<`), `vc open` (unbound; `Enter`/`e` in patch views), and `vc close`
(`C-x v q`) are registered for all service surfaces and work through A-x,
script, profile bindings, and `C-h k` describe-key. All service surfaces, including Code, treat `C-x v` as a
pending prefix (`C-x v =`, etc.) with normal pending status display; `C-u` is a
universal-argument pending prefix for `C-u C-x v =`. Opening the VC view is
pane-local (same special buffer model as Man/Options/Buffers), keeps pane
focus/split/bury semantics and editor editing keys intact outside the VC
view; the VC view is a persistent `kind:"builtin"` record (`surface:"vc"`,
restore policy `cleared`) that stays around in the buffer ring across source
opens/bury/focus switches like a normal Trich patch buffer. A new VC request
forwards the vc request first (so the focused source resolves the repository/
current dir), then opens/focuses the persistent VC patch buffer immediately
with its loading state instead of waiting for the async git result; keys typed
while git runs go to the VC buffer (absorbed/scrolling/burying) and never edit
the previous source buffer (the vc path/return focus are remembered for
refresh/close). Space/Backspace/Page_Down/Page_Up/C-v/A-v and cursor/hunk moves
update the builtin pane's service scroll as well as the host scroll so scrolling
redraws and persists like a normal buffer; the pane modeline is the single
VC status/title line (e.g. `VC: equal  2 files  hunk 1/4  lines 1-18 of 60`,
`VC: log one-line  N commits`, `VC: annotate <file>  N lines`, `VC: hub  N
items`, loading/error text), and VC content has no duplicate title/header row
(body starts at content row 0; the visible top echo bar also stays clear; the
log-safe `host_status` diagnostic still carries its prior form). Split duplicates the same view ID with
independent per-pane scroll, `q`/`C-x C-b` bury through the shared ring, and
`Escape`/`C-g`/`vc close` perform normal `close-buffer` semantics and focus
the remembered editable target. While an async VC request is in flight the VC
footer row shows Bred's `🌊 BUSY` indicator (real wave emoji + `BUSY`), changing
to the normal hunk/file/commit footer when the result arrives.

`vc equal` (`C-x v =`) diffs the whole repository working tree, Bred parity:
unstaged tracked/deleted/renamed changes (worktree vs index via `git diff
--no-prefix`; staged-only changes stay out of equal, matching `bin/git-eq`)
plus non-ignored untracked files, selected from the active buffer/pane's
current target (editable file parent/repo, Dir listing path, Code worktree,
output cwd, markdown source, else workspace), not only the focused editable
file. It requests `action:"diff", scope:"worktree"` and renders multi-file
`diff --git` style sections/hunks with per-file paths; untracked files over
1 MiB are skipped with bounded notes (`# bred: not showing N untracked
file(s) over 1 MB`, count in `untracked_skipped`) and are not rendered file
entries; `files[]`/`file_count` cover only rendered diff files; binary files
show bounded markers without raw blobs; hunk content lines beginning `--`/`++`
stay del/add (only pre-hunk block headers are file rows); and truncation stops
at a complete-file boundary at 2 MiB (`max_tree_output_bytes`), 4000 lines,
512 bytes/line, or 512 hunks with the visible `diff --git a/(diff truncated)
b/(diff truncated)` + `# bred: diff truncated at 2 MB ...` marker/note
appended like `bin/diff-cap`. `C-u C-x v =` / `vc equal branch` requests
`scope:"branch"`: working tree vs `merge-base origin/main HEAD` (tracked
multi-file bounded diff; fallback index with `base:"index"` when no merge
base). `vc diff` keeps the explicit single-file/subtree `path`/`mode`
(`head`/`unstaged`/`staged`) behavior: focused editable file by default or a
script `vc open diff <path> <mode>` path, with the existing binary/large/
256 KiB/4000-line/512-byte/512-hunk caps. `vc status` shows
branch/detached/no-HEAD + changed files with staged/unstaged/staged+unstaged/
untracked/conflicted state on the structured `vc status` service result
(`vc open status`/Assist/protocol); `C-x v v` itself runs raw `git status` in
the normal shell output view like Bred; `vc log` / `vc log one-line` request
`action:"log"` with additive `format:"full"`/`"one-line"` and show **all**
commits by default (no implicit 20 limit; bounded by the service's 500-commit,
256 KiB, 4000-row safety caps with visible `(truncated)` title/footer and
`... (log truncated)` row; explicit `limit` still caps and marks truncated),
multiline commit bodies, refs/author/date/subject rows, and status `no_head`
for unborn repositories. `vc log search` / `vc log search one-line` open the
`vc-log-search` prompt (history recall via Up/Down, persisted per profile in
`<profile-dir>/hist.json` as `histories."vc-log-search"`, empty or over-128-byte
terms reject with `host_prompt_error` and send no service request, terms are
redacted in prompt/status/script-step logs and never sent in logs) and
request `search:"<term>"` (`git log -S`, full or one-line). The protocol also
supports an optional safe `range` (for example `main..HEAD`); the native host
currently keeps log queries repository-wide with no UI range binding/path
filter. `info` returns repository branch/HEAD/upstream/dirty counts and
configured remote **name** only (never remote URL or credential material).
Path/worktree discovery attempts absolute/`..`/symlink paths per todo 075 (no
app-level workspace confinement; symlinked directories are resolved for repo
containment), surfacing structured
`not_repository`/`outside_repository`/`git_unavailable`/`vc_failed` errors as
clean human-readable status (`VC: not a git repository`, etc.) with no raw
stderr/path leak.

Patch views add a diff-line cursor (`Down`/`Up`/`j`/`k`/`C-n`/`C-p`, click),
line-scoped `Enter`/`e` goto-source using Bred's new-file line mapping over
the cursor position inside the hunk (removed lines map to the next new line;
hunk header opens `new_start`; `vc open <n>` uses that hunk's `open_line`),
non-wrapping `n`/`p` hunk jumps with structured boundary no-ops, `o` = goto
source in the other pane/split (`open_in:"split"`), `g` in any patch view =
rerun `vc equal` worktree diff, and `a` = apply selected hunk: edit/command
roles POST scoped `vc apply`; if the reverse-check detects the hunk already
applied a y/n prompt (`Looks like hunk is already applied. Reverse it?`,
`kind=vc-apply-reverse`) offers reverse apply; unsaved target buffer is
rejected with `Please save first`; success yells `Applied hunk`/`Reversed
hunk` and refreshes the VC view. Log key `l` converts full log to one-line
(preserving search/range/limit), `L` converts one-line to full or refreshes
full. Equal-mode commit navigation matches Electron Bred: `<` (`vc previous commit`)
shows the previous/older commit patch and `>` (`vc next commit`) shows the
next/newer commit, walking `HEAD~n` from the working-tree diff or the
originating log commit list (selected from the log view with `Enter`/`o`,
`n`/`p`, `vc next/prev/hunk <n>`, or row click) via the read-only service
`action:"show"` (`git show --no-prefix`, bounded caps/complete-file
truncation, `scope:"commit"`, resolved `commit`/`commit_short`). `>` from
`HEAD~0` returns to the working-tree diff (`>` from the working-tree refresh
repeats the worktree diff); stepping beyond the newest/oldest commit emits
structured `Start of log`/`End of log` yells/no-ops and leaves the current
patch intact (missing commits map to the same boundary no-op). Commit
patches preserve hunk navigation and open-source path/line mapping (per-hunk
`path` joined with the repository root), and header/footer targets update to
`VC: show <short>  N files  hunk X/Y` / `Commit <short>  Hunk ...`.

The pane modeline renders the VC title/status text (`VC: equal  N files  hunk
X/Y  lines A-B of M` / `VC: equal branch ...` / `VC: show ...` / `VC: diff ...
` / `VC: status <branch>  N changed` / `VC: log [one-line]  N commits [
(search)] [ (truncated)]`); there is no second in-content title/header row.
Page/wheel/scrollbar scrolling keeps the selected hunk/line/commit inside the
visible viewport (clamping/advancing the selection with the scroll) so `n`/`p`
and list actions continue from the visible selection instead of jumping back.
Content renders colorized diff add/del/context/header rows and highlighted log
rows (hash/one-line hash in the comment/accent color and clickable, refs in
constant yellow, author in type blue, date in keyword cyan, subject emphasis,
body primary; plain blank/separator rows; selected commit rows use the
selection background), one concise footer hunk/file/commit/status summary row
(`Commits N (all)` or `Commits N (limit L)` plus `(truncated)`; no second
key-hint footer row or `footer_keys` region), scrollbar and body
scroll (Down/Up/j/k/PageUp/PageDown/Space/Backspace), buffer edge keys
`Home`/`A-<` (`buffer start`) and `End`/`A->` (`buffer end`) — in the log
views they select the first/last commit and scroll to the buffer edge (also
available as commands through A-x/command run/profile/describe-key), hunk/commit
navigation (`n`/`p`/Tab/Shift-Tab/C-Tab, `vc next/prev/hunk <n>`; in log views
log `Down`/`C-n`/`j` and `Up`/`C-p`/`k` also move the selected commit first
and scroll only when needed), log
`Enter`/`e`/`=`/`o` or clicking the hash row to open the selected commit
patch read-only (same `show` patch view/hunk navigation/open-source/back
behavior), `<`/`>` commit stepping from the originating log list, `L`
converting a one-line log to full (preserving search/range), `g` refresh
(and `l` in log views), `q` bury, Escape/C-g close/cancel, footer/header/
outside click no-ops and body hunk/log click selection with hand cursor on
hunk/log rows (clicking a non-hash commit row selects it). Logs never print
commit subjects/body text or the pickaxe search term. Request-id stale
isolation ignores cancelled/superseded responses; in-flight cancel sends
`vc-cancel` and kills the git process group; partial dirty-row scene hashing
supports partial-vs-full redraw PPM parity across light/dark/scale. Logs
never include path/branch/line/commit-subject text, remote URLs, credentials,
or capability tokens; `vc_result`/`vc_status`/`vc_request`/`vc_refresh`/
`vc_commit`/`vc_cancel`/`vc_stale`/service response lines carry bounded
counts/status only.

### Bred VC parity modes (annotate, branch, stash, show, commit, GitHub)

- **Annotate (`C-x v g`)** requests `action:"annotate"` for the focused file
  (`git annotate --line-porcelain`, bounded lines/bytes): rows render as
  `hash author date content` with hash accent and a line cursor (`Down`/`Up`/
  `j`/`k`/`n`/`p`); `e`/`Enter` opens the source file at the selected line,
  `o` opens it in the other pane, `=` (or clicking the hash column) shows the
  selected commit patch via bounded `action:"show"`.
- **Branch (`C-x v b`)** requests `action:"branch"` (`git branch --all`,
  structured lines): `Down`/`Up`/`j`/`k`/`n`/`p` select, `Enter`/`s` switches
  (current branch line runs parent; remote `remotes/<remote>/<name>` strips to
  `<name>` and runs quoted `git switch`), `+` opens the prefilled shell prompt
  `git checkout -b `, `*` selects current, `m` selects main/master, `u` runs
  `git fetch --all --tags --prune`, `g` refreshes.
- **Stash (`C-x v e`)** requests `action:"stash"` (`git stash list`):
  `Enter`/`e`/`=` opens the selected stash patch (`action:"show"` with safe
  `stash@{N}` ref via `git stash show -p`), `a` applies selected
  (`git stash apply <ref>; git reset HEAD`), `d` drops selected, `g` refreshes.
  Top-level `C-x v w` stashes (`--include-untracked`), `C-x v a`/`d` apply/drop
  top stash, and `C-x v o` pops.
- **Commit (`C-x v c`)** opens the `vc-commit` prompt (Commit Message; bounded
  `commit` history, message redacted in logs), sends a bounded read-only `vc`
  status preflight, then runs the Bred-style shell commit in a `shell` output
  view. When non-ignored untracked files exist it opens a `y/n` confirm
  (`vc-commit-add-confirm`, `Add N untracked file(s) and commit?`) listing up
  to 8 paths plus `+N more` (ignored files excluded); `y` adds the current
  untracked files with `git ls-files -z | xargs -0 git add --` then pipes the
  message to `git commit --allow-empty-message -v -a --file=-`; `n`/Escape
  cancels with no index/HEAD mutation and clears pending state; with no
  untracked files it commits immediately. Commit-result output keys
  `e`/`Enter`/`n`/`p` route to output error navigation; `g` is disabled to avoid
  accidental re-commit. `C-x v r` prompts `Reset Git dir?` and runs
  `git reset HEAD~1` on yes. `C-x v i` shows `HEAD` via bounded `show` with
  `HEAD~n` stepping; `C-x v m` switches main or master; `C-x v u` runs Bred's
  `git-pull-with-name` shell command in a normal shell output view (PATH
  helper; `Shell: git-pull-with-name` title/buffer/command, repeat pulls reuse
  that output view); `C-x v p` runs the `push` shell command like Bred (your
  PATH `push` wrapper/mirror-aware helper), leaving untracked files untouched.
- **Log universal range**: `C-u C-x v L` / `C-u C-x v l` (and `vc log`/
  `vc log one-line` executed with universal arg) pass `range:"main..HEAD"`.
- **GitHub hub/PRs/review** use bounded Go HTTP with 5s timeout, 4 MiB body /
  2 MiB diff caps, token from profile option `core.vc.github.token` (read
  only; never logged/echoed), `core.vc.github.notifications.all` default true,
  and `core.vc.github.pr.dirs` owner/repo -> directory map. `C-x v h` opens
  `VC: hub` rows (`action:"hub"`, `web_rows[]` metadata): `Enter` shows the
  selected PR/release/issue/discussion document (`pr-show`/`release-show`/
  `issue-show`/`discussion-show` text view), `=` PR diff (`pr-diff` bounded
  patch), `b` checks out the PR branch in its mapped dir (`pr-branch`, refuses
  dirty/current/dir/fetch/checkout failures), `w` opens the URL via `xdg-open`,
  `j`/`P` fetch selected thread/PR JSON, `J` full notifications JSON, `r`
  marks read (PATCH) then refreshes, `d` confirms (`You sure? Done and read
  look the same in the API`) and marks done (DELETE), `h` toggles hidden
  (`notifications.all` override) and refreshes, `g`/`G` refresh. `C-x v H`
  opens `VC: prs` authored PRs (`action:"prs"`) with `Enter` show, `=` diff,
  `b` branch, `w` open, `J` JSON, `g` refresh. `C-x v R` runs the review flow:
  `review-info` reads current branch + origin owner/repo + cached PR number,
  opens the `vc-review-pr` PR Number prompt if uncached, `review-prepare`
  verifies PR branch, fetches origin and updates the default branch, then
  opens/creates Code with the Bred review prompt prefilled.
- **Errors/roles**: GitHub failures map to bounded codes (`github_token`,
  `github_auth`, `github_not_found`, `github_http`, `github_too_large`,
  `github_failed`, `vc_need_dir`, `vc_dirty`, `vc_fetch_failed`,
  `vc_checkout_failed`); mutations are `capability_denied` for read-only
  roles. Tests `tests/234-vc-bred.sh` (local parity) and
  `tests/235-vc-github.sh` (fake GitHub API) cover the above.

## Native man page buffer (`man`, `C-h u`)

The native host provides a daily-use read-only system manual buffer backed by
the async service ops `man` and `man-cancel` (`logic-go/PROTOCOL.md`). Command
`man` (A-x/execute, all service surfaces) and key `C-h u` bring back a buried
man buffer into the active pane (preserving its page, scroll, section/link
selection and result without a new request; logs `man_open action=restore`) or
open the window prompt kind `man-query` when no man buffer exists; while the
man buffer is already visible they open the prompt to look up another page.
Enter `page`, `page section`, or `page(section)` with safe lowercase
page/section tokens. Invalid/unsafe/empty input stays in the prompt with a
redacted `host_prompt_error` and sends no request. The `man-query` prompt has
Bred-style persistent history (`histories.man` in `<profile-dir>/hist.json`,
bounded newest-first, added on valid submit): `Up`/`A-p` and `Down`/`A-n`
recall older/newer entries, and its ghost placeholder shows the word at point
on an editable buffer, otherwise the newest history entry, otherwise the
`page [section]` hint; submitting with empty input uses a visible word/history
placeholder (never the fallback hint). Prompt/script text stays redacted and
history-store logs carry counts only. Enter submits one async
`man` request (default 5000 ms bounded timeout, script/`man timeout` 1..30000
ms); the shared async response table tracks search/man request kinds
separately from sync responses, so other service ops keep working while a page
renders and async results never clobber sync state. An ambiguous page without an
explicit section opens the pane-local prompt panel kind `man-section` (the
same docked prompt panel style as `man-query`, not a full-window overlay) with
a selectable section list below the input: `Down`/`C-n`/`n`/`j` and `Up`/
`C-p`/`p`/`k` select, `Enter` or pointer click opens the highlighted section,
typing a section token then `Enter` opens it, invalid input stays open with an
inline `invalid section` panel title and `host_prompt_error reason=invalid_section`,
and `Escape`/`C-g` cancels the prompt leaving the ambiguous view/status);
choosing a section submits the same async `man` request with `has_section=1`;
the section input also shows a `section` placeholder.
The chooser is buffer-owned like Code prompts: pane split (`C-x 2`/`C-x 3`,
`C-o` pane next-or-split, topbar Split) and pane max/close preserve the active
`man-section` prompt and its selection state, keeping it attached to the pane(s)
showing the man view instead of cancelling.

The man page is a persistent service `kind:"builtin"` record (`surface:"man"`,
restore policy `cleared`) with host-rendered content (`HostMan` in
`host_special_views.c`), like the other built-in pane buffers. Its pane
membership is derived from service panes showing that record, and focused
pane scroll is mirrored from the service pane (`view-scroll`). Visible headers
use concise human text
(`Man: title(section)  lines X-Y of N`, state notes such as `(truncated)`,
`loading...`, `page not found`); there is no duplicate bottom sections/links
footer row (sections live in the Assist sidebar and detected man/URL links in
the page are clickable inline); log status remains safe (`Man: page`). `HostSpecialView` tracks a bounded list
of service panes showing the same builtin view ID, so it behaves like the same
Buf in multiple Electron panes: `C-o`/`C-x 2`/`C-x 3` pane split on a pane
showing Man duplicates the view ID into the new pane with independent pane
scroll, focuses the new pane, and keeps the buffer visible in both panes;
further `C-o` cycles pane focus without closing or cancelling it. Re-running
`man` restores/focuses the existing record and preserves completed
content/scroll; switching away keeps the record in the ring, while in-flight
reads are cancelled only when closing the view. It is drawn inside every member pane's own
content rectangle (inside the pane rect, below the pane top modeline/Dir
header chrome and no tab bar, clipped to that pane) — not as a
whole-window overlay — showing a title/section/line header and scrollable
styled page lines preserving indentation/plain text layout, while keeping pane
chrome/focus border; pane scroll uses
service `view-scroll`, the record stays in the ring unless closed, and man
reads never mutate text buffers or enter restore content state. The service `man` response
adds bounded sparse `spans[]` (byte-offset runs over unchanged plain `lines`);
the host client clamps/caps them and `host_man_draw_pane` draws each run with
Trich theme palette emphasis rather than stamping every page line emphasized:
uncovered/body text uses `pal->text_primary` (normal foreground), section
headings use `pal->syntax[SYN_TYPE]` (Trich `--clr-nb0`/`--clr-syntax2`
Solarized blue `#268bd2`, taking precedence if an SGR color were also present),
bold/emphasis use `pal->text_emph`, links use the existing
`pal->dir_link` color, italic/underline use `pal->text_dim`, and optional
basic SGR foreground colors map to the existing syntax palette classes.
Overstrike (`\fB`/`\fI`/`\f(BI`) and SGR bold/italic/underline/color/reset
sequences are parsed in the service without changing plain lines, caps,
sections, links, or async request/cancel/log contracts; span caps (32/line,
4096/page) set `spans_truncated`/`truncated` and never log page text. Per-span
drawing advances by `display_width_segment` over the plain line so inline
link pointer hit-testing, cursor, scrollbar, pane geometry and UTF-8
display-width behavior stay identical; old services without `spans` render
plain body text in the normal foreground. Pointer hit-testing, cursor and
scrollbars use the pane under the pointer; keys, scroll and status apply only
when the active pane shows the special buffer. Local keys: `n`/`p`
next/prev section, `Tab`/`Shift-Tab` next/prev link, `Enter`/`o` open the
selected `man:name(section)` link as a new safe `man` request (non-man schemes
and unsafe targets fail closed), `Space`/`Page_Down`/`C-v` and
`Backspace`/`Page_Up`/`A-v` page scroll, `Down`/`j`/`C-n` and
`Up`/`k`/`C-p` line scroll, `Home`/`A-<` `buffer start` and `End`/`A->`
`buffer end` (keys and commands), `g`
refresh, `q` and `C-x C-b` bury the man view through the shared service ring
(leaving the previous/next service buffer visible and keeping the man buffer
restorable), and `Escape`/`C-g` close the active pane's view (resetting the
special state only when the last member pane view goes away). Burying,
closing or replacing from one split pane removes only that pane's view and
leaves the other pane showing Man; pane split/focus/close/max cleanup keeps
membership bounded and pane close prunes vanished panes. Because it is a
normal pane view, global routing runs first: `C-h k` describe-key,
`C-x C-j` parent, `C-o` pane next-or-split, `C-x A-b` Buffers, `C-h b`
describe buffer, `A-x`, profile bindings and other `C-x`/`C-h`/`C-c` keys are
not swallowed; local page keys run after prompts/samples but before service
global page scrolling. Closing, cancelling, burying or replacing the last
view while a request is in flight sends `man-cancel` with the original request
id; successful non-man service requests auto-close the active pane's view
(a service op in another pane does not disturb Man); stale responses are
ignored (`man_stale`). Timeout and cancelled results show their
status flags; missing/failed errors show their structured code; ambiguous pages
offer the section picker prompt (direct status still carries sections) without
paths, stderr, page text, or secrets.

Logs contain only counts/status/flags and line/section/link indices; page
names, titles, paths, page text, link text/hrefs, and prompt topic text are
never written to stdout/stderr/service logs, and prompt/script-step logs redact
man arguments. Headless coverage lives in `test-headless.sh` with a
deterministic fake `man` on `PATH`: command/chord prompt, keyboard and script
input, rendering/scroll/section/link navigation and link open, missing/
ambiguous/failed/timeout/cancel/close (including the ambiguous section picker:
default/list/typed/pointer selection, invalid input, cancel leaving the
ambiguous view), service auto-close, stale isolation,
pane-local special buffer drawing/bury/restore (`q`, `C-x C-b`, `man`, `C-h
u`), global key routing (`C-h k`, `C-x C-j`, `C-o`, `C-x A-b`, `C-h b`),
PPM/ink evidence, seq/view non-mutation, and page/title/path/topic/link/token
non-leak. `tests/135-man-style.sh` covers styled spans/rendering in dark and
light themes with exact palette pixel counts for body/heading-blue/emphasis/
dim/link/SGR-color spans (heading blue distinct from emphasis/body), a
no-uniform-bold check, and inline link pointer click geometry after span
rendering.

## Mouse text selection (drag, shift, double/triple click)

Editable text in the core slice buffer and service views (legacy and
`--windowed-view`) supports CodeMirror-style mouse selection through the normal
Wayland pointer press/motion/release path:

- Plain left click sets point and clears an active mark/selection (it sends
  `mark-unset` only when a mark is active, then the existing `set-point`, so
  single-click behavior and `windowed_click` logs are preserved).
- Press+drag from an editable text cell anchors the mark at the press byte
  offset and moves point to the current cell across lines and newlines, in
  either direction; release ends the drag and leaves the selection active.
  Motion outside the originating pane/view or over a non-editable surface or
  overlay is skipped without dispatching stray `set-point`/mark/selection
  requests and can resume if it returns inside. No auto-scroll is performed;
  drag clamps to cells actually under the pointer.
- Shift-click extends from the active selection anchor (`mark` when active) or
  from the previous point when no mark is active, replacing point and keeping
  the anchor, then can continue as a drag.
- Double-click selects the word/glyph run under the pointer using UTF-8
  codepoint groups (letters/digits/underscore/non-ASCII word runs, whitespace
  runs, other punctuation runs), so combining sequences, wide glyphs and tabs
  map through display-cell geometry. Triple-click selects the whole line and,
  matching CodeMirror `selectLine`, includes the trailing newline byte when
  the line has one; the last line without a trailing newline selects only its
  text (an empty final line selects nothing).
- Multi-click detection uses the Wayland event `time` and logical pointer
  position: clicks within 400 ms and 4 logical px cycle 1 (click), 2 (word),
  3 (line); a slower or farther click starts a new single click. Script hooks
  accept explicit times or use deterministic synthetic timestamps so tests
  need no sleeps/timers.
- Selection geometry honors host display cells (wide/combining UTF-8, tabs),
  horizontal `scroll.x`, scrolled `first_line`, window `start_line`/windowed
  lines, output scale and `margin_px`; margin/gutter non-text clicks are
  ignored. Windowed views use local window-line text plus `view-point` line
  origin/fallback; missing line/capability is a graceful no-op with
  `windowed_click unsupported`.
- Selection gestures emit one atomic apply command
  `["command","set-selection",anchor,point]` implemented identically in the Go
  core/service and C slice (clamps to buffer length, updates only existing
  `mark`/`point` state and `set-selection` effect; described in
  `../logic-go/PROTOCOL.md`). Existing keyboard mark/point commands and
  `A-w`/`C-w`/`C-y`/C-g/Escape behavior are unchanged: copy/cut act on the
  exact selected region and C-g/Escape clear the active selection.
- Selection starts from editable text, including editable shell/compile output
  bodies (output footer chrome stays a display-only no-op); tabs, scrollbars,
  window controls, pane borders and resize/split drags keep their existing
  click precedence. Additive logs are listed in "Additive logs" above; they
  contain bounded escaped view/pane ids and offsets, never editable buffer
  text.

### Universal visible-UI text selection

All host-rendered non-editable/UI text is also selectable with the same
pointer drag gesture: Code transcripts/metadata/status strips, Dir,
Processes, Man, VC, Markdown, About/Messages/Describe, Options/Buffers,
modelines/top bar, prompt panels/inputs, pickers, menus and overlays.

- During each render `host_visual.c` records visible text runs (text bytes,
  pen position, baseline, scale, clip rect and draw order) and opaque fills.
  A lazily built virtual document drops clipped/occluded characters (so text
  hidden behind an overlay is never selectable/copied), sorts runs into visual
  lines in reading order, clips to the actual draw rects and inserts gap
  spaces between separate columns/runs. Scaled metadata/prompt text and
  U+26A1 one-cell glyph advance are accounted for.
- A left press over selectable text is held as a pending click until motion
  exceeds 4 logical px: a drag starts a visual selection (highlighted with a
  translucent `selection_bg` overlay over the selected characters), while a
  click without drag replays the exact original action on release so Code
  row/chip clicks, Dir open/mark, modeline controls, prompt input clicks,
  picker rows, links and buttons keep working. Editable core/service text
  keeps its byte-selection path untouched.
- Releasing a drag logs the bounded selected text summary and publishes the
  selection as PRIMARY while keyboard focused. `A-w`/`A-w` (and `command run
  copy`/`A-x copy`) copy the visual selection to CLIPBOARD with the existing
  `host_clipboard_prompt_set` path; `C-g`/`Escape` or any other key clears the
  visual selection first, and wheel/axis scroll, right/middle click, pointer
  press elsewhere and resize clear it cleanly. Service view updates preserve an
  active or in-progress visual selection (live Code/session updates no longer
  drop it); anchor/point stay screen coordinates and remap to the current
  rendered text on the next frame.
- Additive logs: `info visual_selection action=start source=pointer
  anchor=X,Y point=X,Y`; `action=select|copy source=... reason=... bytes=N
  lines=N truncated=0|1 text="<bounded escaped visible text>"`; `action=clear
  reason=...`; `action=cancel_pending reason=...`. Selection text in logs is
  bounded/escaped (160 chars) for headless verification.

Headless coverage: `tests/108-mouse-selection.sh` (core, legacy and windowed
editable drag/shift/word/line/clear/outside/wide/tab/combining/scroll/
start_line/copy/cut/PPM, margin and deterministic multi-click time checks, plus
Dir visible-text visual drag/A-w copy) and `tests/203-code-tooltip-meta.sh`
(Code user-message/status-model visual selection, A-w clipboard copy, no Code
row activation on drag, highlight PPM diff and C-g frame restoration, plus
selection survival across service view updates during drag/after release),
`tests/156-code-enter-prompt.sh` (open Code prompt panel input visual
select/copy + C-g clear + Escape cancel) plus existing pointer/Dir/Code/
execute/prompt scripts run by `make check`.

## Middle-click PRIMARY paste and selection publication

Wayland `BTN_MIDDLE` press/release (and script `middle-click-at`/
`middle-down-at`/`middle-up-at`) implements Linux/Trich middle-click paste
without disturbing left/right clicks, drags, hover, touch, wheel/touchpad
scroll or prompt/overlay precedence:

- On press (release only logs `phase=release` and never pastes) the host
  focuses the service pane under the pointer (same `focus` window request as
  left click, without tab/row/activation actions), then resolves the editable
  target with the same scaled/gutter/scroll geometry as left click. If the
  target is an editable buffer it reads PRIMARY first; missing, empty,
  oversized (>256 KiB) or non-UTF-8 PRIMARY is a safe no-op that leaves point,
  mark and buffer untouched. On success it sends `set-point` at the clicked
  byte offset and reuses the existing `yank-text` insert path so the paste is
  one bounded edit/undo with normal point/mark (persistent inactive mark at the
  insert start), modified/seq/publish/redraw behavior. Service `--role
  read-only` and non-editable Dir/Code/Markdown/special views only
  focus/no-op; editable shell/compile output bodies use the same PRIMARY paste
  path (output footer chrome remains a no-op).
- Active editable prompts/overlays paste at the prompt cursor through the
  existing prompt-editor normalization/caps (control bytes normalized to
  spaces for single-line prompts; multi-line Code Prompt/Steer and New Code
  Session title prompts preserve LF/CRLF/CR line breaks and grow the panel
  like A-j/C-j; prompt text cap, invalid UTF-8 bytes fall back to `?`; no
  prompt kill-ring fallback). Persistent `code-new` title prompts accept
  middle-click PRIMARY paste while title focus is active, including with the
  mount checklist visible; checklist focus is a no-op. Printable text input
  clears any active host visual text selection before dispatch (matching key
  input), so opening a new prompt never carries a stale coordinate highlight
  into the new frame. Yes/no confirmations and non-editable pickers are
  no-ops so middle click never activates y/n buttons.
- While keyboard focused, active editable buffer selections (core, service
  legacy, and best-effort windowed when both endpoints lie inside an
  untruncated active window) are published as PRIMARY and stay available after
  focus moves to another app (the Wayland source/own cache is retained across
  unfocus and only torn down on cleanup or compositor cancellation), so
  middle-click paste into other apps works. Cancellation stops republishing
  unchanged selection text, and `--primary-text` overrides with explicit test
  text. Under headless Weston
  (no `wl_seat`/primary protocol) selected text is kept in the bounded internal
  cache and script `clipboard primary-focus|unfocus|status|send|cancel|read`
  verifies publish/send/cancel/focus lifecycle without wire access; real
  compositor PRIMARY offer/source transfer remains a real-display check.
- Additive logs are metadata-only (source/target/view/pane/offset/bytes/status/
  reason, never PRIMARY text; `window_event` redacts `yank-text`/`paste-text`
  payloads): `info pointer_middle phase=press|release ...`,
  `info pointer_middle action=paste|noop ... bytes=... origin=... reason=...
  no_mutation=...`, `info primary action=publish|read|send|clear|focus|
  unfocus|cancel|status ...`. Script `clipboard primary-set
  <mime>[,<mime>] TEXT`, `primary-empty`, `primary-big <bytes>`,
  `primary-invalid`, `primary-clear`, `primary-status`, `primary-focus [serial]`,
  `primary-unfocus [serial]`, `primary-read`, `primary-send <mime> <path>`,
  `primary-cancel` provide deterministic fake offers/lifecycle hooks; text is
  redacted in `script_step` logs.
- Headless coverage: `tests/147-middle-primary.sh` (core + service legacy/
  windowed at clicked cells, MIME variants/caps/invalid UTF-8, single undo,
  mark semantics, focus switch with inactive pane, Dir read-only, y/n dialog,
  prompt normalization/fallback, publish/focus/unfocus-retained/send/cancel/
  `--primary-text`, dark/light/scale=2 PPM and token/secret non-leak) plus
  `host-unit-tests` UTF-8/selection helper checks. Headless Weston advertises
  neither `wl_seat` nor `zwp_primary_selection_device_manager_v1`, so real
  seat/PRIMARY wire transfer is exercised on a live Wayland session (`h`/`g`).

## Trich-style scrollbars and selection/edit redraw

- **Scrollbars** mirror `js/scrollbar.mjs` + `css/bred.css`: a vertical 18
  logical px gutter on the right of overflowing panes/core/man, filled
  with the bar background and containing double/single arrow buttons at each
  end (18 logical px button height; short panes clamp the button height down
  to 13 px to keep a visible track) plus a rounded pill thumb (min 22 px,
  inset 3 px) in the dim text colour; the text clip reserves this gutter so
  text never overlaps it. Arrow triangles are 6 px half-width, 6 px tall for
  double arrows (two triangles with a 1 px gap) and 8 px tall for single
  arrows (all scale with the host output scale). Horizontal
  bars are an 18 logical px bare overlay at the pane bottom shown only while
  the pointer is near or dragging, drawn over the active-line underline when
  scrolled. Pointer click handles arrow buttons, track paging, and thumb drag
  (`scrollbar_drag` logs); wheel/hover state is preserved, and every scrollbar
  scroll logs additive `info host_scrollbar action=... source=... axis=... target=...
  pos=... old=... max=... moved=...` while pane scrolling uses the existing
  `view-scroll` protocol.
- **Edit redraw**: an edit keeps the previous same-document tree-sitter span
  cache visible while the replacement parse is pending, instead of dropping to
  lexical colours for a frame and flashing the whole visible text. Selection
  ranges (mark..point) draw the Trich `blueLight` selection background under
  the text, and active-line underlines remain visible below selection.

## Global page scroll (`A-v`/`C-v`/PageUp/PageDown) and `C-l` recenter

The six page-scroll keys `A-v`, `C-v`, `Page_Up`, `PageUp`, `Page_Down`, and
`PageDown` are handled in one shared host path for both service and core mode
before C-x/pending prefixes and before service key forwarding. Prompts and the
man viewer consume keys first. Focused editable prompts (Code prompt/steer, `code-new` title, shell/compile
and other panel prompts) page their own prompt editor with `Page_Up`/`PageUp`/
`Page_Down`/`PageDown` and the `A-v`/`C-v` aliases: the page is the visible
input row span minus one (soft-wrapped visual rows for panel prompts and the
`code-new` builtin draft, which wraps long draft/title lines at the field
width), the prompt panel viewport shifts with the cursor while keeping the
display-column goal across wrapped rows, and moves clamp at the first/last row
while keeping text, mark/selection, undo and history untouched; `C-u` repeats
the page count.
Additive `info host_prompt_page kind=... action=page-up|page-down seq=...
from_line=... to_line=... scroll=... old_scroll=... rows=... page=...
wrap_rows=... moved=... no_mutation=1` logs record each handled page key.
Picker-only prompts (`workspace-symbol`, references, goto picker, code
model/agent pickers, code-new mounts list) keep their existing page keys. In
editable service panes
and the core slice buffer the page is the active visible row span minus one
(service pane content rows or `vis_rows`), and the point line moves with the
viewport by that page, clamped to 0..lines-1. The display-column goal is
remembered across consecutive page moves and restored when a later line is
long enough, while shorter/empty lines clamp it and update only the actual
column. Service panes send `view-scroll` `dy` followed by `apply
["command","set-point",offset]` (using local text/window offset or the
read-only `view-point` op for windowed gaps); core uses the slice `set-point`
command. Cursor reveal and horizontal scroll run through the existing
`service_hscroll`/`view-scroll` x path. Editable shell/compile output views
follow the same point-follow page path (except Compile's Bred
Space/Backspace viewport overrides); non-editable Code/man views stay
viewport-only; a focused Dir view scrolls its viewport and moves
its point by the same page (`view-scroll` `dy` + `dir move delta=±page`) with
`host_dir_page`, keeping marks/selection unchanged.
Marks/selection are never mutated by page navigation. Commands
`scroll up` (`A-v`, alias `Page_Up`) and `scroll down` (`C-v`, alias
`Page_Down`) are registered for both service and core on all surfaces and take
the same editable point-follow path. Each handled scroll logs
`info host_scroll action=up|down source=key|command|... seq=... page=N`;
editable moves additionally log `info host_page ... surface=editable|core
from_line=... to_line=... goal_col=... point_offset=... moved=...
old_first=... first=... response_ok=...`.

`C-l` is bound globally (service and core, all surfaces, A-x `recenter`,
describe-key and profile lookups) to `recenter`. In editable service panes and
the core buffer it scrolls the viewport so the point line is centered
vertically (`first_line = clamp(point_line - rows/2, 0, lines - rows)`) without
changing the point text offset or horizontal scroll; `host_recenter` logs the
line/rows/old_first/first/moved/point_offset/result. In non-editor views it is
a silent no-op (`editable=0 result=noop reason=not_editable`) like Trich
`Pane.recenter`: no service request, apply event, or seq change.

`test-headless.sh` covers editable service legacy+windowed and core
point-follow on C-v/A-v/Page_Down/Page_Up, end/start clamping, display-column
goal memory across short lines, recenter start/mid/end clamping via key and
command, point offset preservation, non-editor Dir/Code page scroll unchanged
and recenter no-op, plus PPM/point/scroll logs. `test-editops.sh` covers the
editable point-follow scroll path in both service schema modes.

## Native rendered Markdown view (`kind:"markdown"`, todo 076)

Markdown files opened from Dir with Enter (`.md`/`.markdown`/`.mdown`/`.mkd`,
case-insensitive, including workspace and absolute paths) open as the service-owned
read-only `markdown` structured view (`surface:"markdown"`, title
`Rich: <file>`, mode key `rich`/name `Rich`, markdown icon badge `M`) in the
normal pane/area-tab/split machinery. Non-markdown files keep editable Enter;
Dir `e` sends `editable:true` and opens the markdown source editable, as does
`e`/`markdown edit` from the rendered view (reusing an existing editable buffer/
view for the same path and preserving unsaved edits). `rich`/`view` (`A-x`,
profile bindings, `command run`) renders the current editable markdown buffer,
including unsaved buffer text, into a Rich view. Host `C-x C-j` from a rendered
view uses its source path to open/reveal the parent Dir (including external sample paths).

Host rendering lives in `host_markdown.c` from the service snapshot's rendered
`lines` plus additive `markdown.spans[]`/`line_scales[]`/`links[]`/`anchors[]`/
`code_blocks[]`: style tokens map to the active palette family/mode
(all `h1..h6`/`heading` tokens use the same `text_emph` emphasis color
with hierarchy carried by Trich-like glyph sizes from `line_scales[]` — h1 2.0,
h2 1.75, h3 1.5, h4 1.25, h5 1.125, h6 1.0625 — plus spacer grid rows from the
service; `bold` emphasis, `italic`/`strike` dim, `link` violet, inline `code`/
`code-block` syntax colors, quote/list/task/table/rule/html/math/image/fallback
emphasis), and fenced code blocks with a recognized lang
(`go`/`c`/`js`/`py`/`json`/`sh`/`sql`/`html`/`xml`/`make`/`cmake`/`css`/`diff`)
reuse the bounded host syntax highlighter when available (`--no-syntax` falls
back to markdown `code-block` styling; CSS fences use the same compatible
path as todo 078). Rendering wraps to pane width in the service and supports
horizontal overflow/scroll for wide tables/code, pointer link hover/click with
hand cursor, keyboard selected-link highlight, `Tab`/`Shift-Tab` (or `]`/`[`)
next/previous link/anchor, `Enter`/`o` activate selected link/anchor, `e` edit
source, `r`/`g`/`C-c A-r`/`revert buffer` reload rendered source, `j`/`k`/
arrows/`C-n`/`C-p`, `Space`/`Backspace`/Page keys/`C-v`/`A-v` scroll, `Home`/`End`
or `A-</A->`, `q` bury, and `C-x k`/`close buffer`/tabs/splits/pane focus/max/
history like any structured view. Read-only typing/undo/save never sends
mutations to the service; the service rejects apply/save/undo on markdown with
`read_only_view` and `view-point` returns `read_only_view`. Link activation
sends `markdown-link`: internal `#anchor` scrolls within the document; relative
file links render markdown targets or open editable targets (safe structured
`link_escape`/`link_not_found` errors for escaping/missing targets); external
`http`/`https`/`mailto` links log only scheme/ok and launch `xdg-open` via
direct `execvp` argv (no shell interpolation), failing closed/no-op when
unavailable or invalid. Raw HTML is rendered literally/muted and never
executed.

Deterministic script hooks: `open-markdown PATH [current|split] [vertical|
horizontal] [replace|noreplace]`, `markdown open ...`, `markdown status`,
`markdown render`/`rich`, `markdown edit`, `markdown reload`/`revert`,
`markdown link next|prev|<index>`, `markdown next|prev`,
`markdown-edit`, `markdown-reload`, `markdown-link <index|next|prev>`; logs use
`host_markdown_action`/`host_markdown_open`/`host_markdown_status`/
`host_markdown_pointer`/`host_markdown_link` with bounded status/counts and
never source text, link hrefs, or secrets. Source refresh uses explicit reload/
revert or the bounded file-watch ticker; fallback binary/oversized/malformed
inputs render bounded safe placeholder/plain lines. Restore persists only the
validated relative source path, re-renders current disk content on load, and
falls back safely if missing. Residual limitations: free-text mouse drag
selection/copy of rendered spans is not implemented (links are selectable and
`e` opens the source buffer for ordinary text selection/copy); rendered views
do not expose raw markdown via a new agent raw op (use `e`/editable buffer
operations); external browser opening depends on `xdg-open` existing; relative
link targets are confined to the workspace/source root.

## Bundled language samples (`samples`)
## Bundled language samples (`samples`)

`samples/` holds concise checked-in samples (<4 KiB each) for Go,
C, C++, JavaScript, JSON, Python, SQL, HTML, XML, Make, CMake, Shell,
Markdown, and Diff, plus `README.md`. Command `samples` ("Open bundled language
samples") is registered for both contexts and all surfaces with no default key
(so profile bindings can invoke it and A-x `samples` opens it).

The `samples` command mirrors Electron Bred: it opens the resolved samples
directory as an ordinary Dir view in the current pane (`replace:true`), never
as a whole-window overlay and never intercepting host keys. From that Dir,
`Enter`/`o`/`click` opens a sample as a normal editable file view (editing and
saving work through the usual buffer/save path); global keys such as `C-h k`,
`C-x C-j` parent/reveal, `C-x C-b`/`q` bury, scroll keys, horizontal scroll,
theme switching, and split panes behave exactly as in any other Dir/sample
view. No host-owned samples UI, picker, viewer, or key path remains.

Directory resolution uses `--samples-dir`, then `TRICH_SAMPLES_DIR`, then the
`samples` directory found by walking `/proc/self/exe` ancestry. A
missing, unreadable, non-directory, or symlinked samples dir logs structured
`samples_open ok=0`/`samples_error` and is a no-op. The host prevalidates and
sends a `samples-open` window request; its `fields` (which carry the absolute
path) are redacted in `window_request` and `script_step` logs, and the service
validates/canonicalizes the directory again without echoing absolute paths.

If the canonical samples directory lies inside the workspace root, the service
opens it with the ordinary workspace-relative Dir path (`dirRefresh`,
`open-dir`, `open-file`, save, and parent reveal use normal workspace paths).
If it lies outside the workspace, the service opens it as an ordinary
absolute Dir path. There is no virtual alias, filtering, cap, or
restore exemption: hidden files follow the normal Dir visibility toggle,
symlinks/directories are listed normally, all file/Dir/markdown operations and
restore behave like any other ordinary absolute directory, and absolute paths
may appear in views/logs. `samples_open`, `samples_status`, `samples_error`
still log host summaries (counts/selection), while the service/host request
fields remain structured. `C-x C-j` from a sample buffer or rendered markdown
view opens/reveals its parent Dir selecting that entry. Enter on a markdown sample (`markdown.md`) renders the Rich view;
the bundled `markdown.md` is an extended bounded showcase of the supported
Rich viewer constructs (headings/setext/anchors, emphasis/strike/code,
escapes/entities, nested lists/tasks, nested quotes, rules, highlighted
fenced/indented code, aligned tables with escapes, links/anchors/images/
autolinks and labeled literal HTML/math/reference-style edges, Unicode and
long-line wrapping), while `e` opens the editable source buffer for
edits/saves.

`test-editops.sh` covers page scroll keys/commands/describe/point-follow,
samples open in the current pane, Dir entries/selection, sample edit/save,
global `C-h k`/`C-x C-j`/bury, hscroll/theme PPM changes, ordinary dir
handling, missing/symlink/env/default dirs, full listings, and token non-leak
in legacy and windowed modes. `test-headless.sh` covers workspace-inside and
external ordinary samples dirs, current/split-pane open, editable samples,
global keys/parent/bury, syntax, PPM, and token non-leak, in addition to
service/core page scroll and recenter checks.

## Options buffer (`options`) and bridge persistence

Command `options` ("Show options") is registered for both contexts and all
surfaces with no default key, so `A-x options`, `A-x options`, `command run
options`, profile bindings, and the script hooks above switch the current pane
to the persistent service `kind:"builtin"` Options record
(`surface:"options"`, canonical title `Options`, restore policy `identity`,
mode `read-only`). Like Electron `js/opt-ui.mjs` (Buf `Options`, view mode) it
is rendered host-side (`HostOptions` in `host_special_views.c`) inside the
active pane's content rectangle (inside the pane rect, below pane chrome
including the top modeline/Dir header; no area tab bar, clipped to that pane). Options is a real shared
ring/view record: re-running `options` reuses/focuses it preserving selection
and scroll, `C-x A-b` lists it as a truthful `kind=builtin` row, `C-o`/pane
split duplicates the same view ID with independent per-pane scroll, and
`q`/`C-x C-b` bury it through the shared ring. Expanded details and pending
edits persist while buried; live cursor/selected/line_count are updated via
bounded `builtin action:"select"` (selection/cursor/line_count redacted from
logs and never persisted).

The buffer mirrors the Electron Options UI in the native cell grid: a
concise `Options  target: <profile|global>` header and status (no
`(N) name / value / type` or count/selection/scroll dump), sorted
name/value/type/scope rows without a leading selection glyph (selection uses
background fill), and bounded scrolling (`Up`/`Down`/`j`/`k`/`n`/`p`/`C-n`/`C-p`, `Home`/`End`,
`Page_Down`/`Space`/`C-v`, `Page_Up`/`Backspace`/`A-v`; wheel scrolls it).
Built-ins `core.fontSize` (int), `core.theme.mode` (str, enum dark/light) and
`core.theme.palette` (str, enum solarized/modern/gruvbox/catppuccin/nord/tokyo/kanagawa/everforest) always show their current
effective host values/types. Every schema-known option appears: static schema
defaults arrive in the profile-config `options` map, while schema entries that
are dynamic or have no static default (`code.mounts.extra`, `symbols.lsp`,
`symbols.lsp.enabled`, `top.sort.direction`) materialize from `option_meta`
with their default or a host fallback value, alongside custom profile-config
options (bounded max 128 rows) with schema/inferred types (`bool`, `int`,
`float`, `str`, `array`, `struct`); meta-only rows share the normal
source/layer metadata and are settable through the same pending/bridge paths.
The scope column shows the effective source (`default`, `global`,
`profile`, `init`) plus `*` when a lower explicit layer is shadowed; commands
`options profile`/`options global` open the buffer targeting that layer.

`Enter` or a pointer click toggles a boolean option (`true`/`false`), toggles
`core.theme.mode` between `dark`/`light` or `core.theme.palette` through the
eight families (applying the combined host palette family/mode
immediately with redraw and logs), and expands/collapses array/struct rows into
indented pretty-printed JSON detail
(bounded to 2 KiB / 24 lines with safe truncation). Plain string rows (plus
picker-backed Code option rows and enums via `e`) open a prefilled
`option-edit` prompt panel (`Edit option: <name> (<scope>)`): Enter writes the
typed string into the target layer through the same validation/pending/log
path (`options_edit action=open|submit`, `options_set`), Escape/`C-g` cancels
with no mutation, and sensitive rows refuse editing (`reason=sensitive`,
no prompt, no value logs). Code picker-backed rows keep Enter as the catalog
picker and `e` edits their raw string. `t` switches the edit
target layer between `profile` (default) and `global`; `d` deletes/resets the
selected key in the target layer so the effective value falls back
profile -> global -> default (the displayed value/source updates immediately
from `option_meta` layers/defaults). `g` re-reads the profile config file,
preserving pending edits and the selected option; `Escape`/`C-g` closes the
view through normal `close-buffer` semantics (removing the persistent built-in
record; the next `options` creates a fresh record), while `q` and `C-x C-b`
bury it through the shared service ring leaving the previous/next view
visible and keeping the record live (re-running `options` brings it back with
its preserved selection). Script hooks add
`options scope|target profile|global`, `options set <key> <json>` (optional
leading scope), and `options delete <key>` (optional leading scope); `A-x
options global`/`options profile` are registered command-palette entries.
Sensitive option names (segments such as `secret`, `token`, `password`,
`key`, `auth`, credentials) render as `********` in both value and detail
columns. Logs (`options_open`, `options_list`/`options_item`, `options_select`,
`options_toggle`, `options_set`, `options_delete`, `options_scope`,
`options_change`, `options_detail`, `options_refresh`, `options_close`,
`options_status`, `options_edit`) contain only names, types, scopes, indices,
booleans, counts, pane ids, and events — never option values.

Because Options is a normal host special buffer, global routing runs before
its local keys: `C-h k` describe-key, `C-x C-j` parent, `C-o` pane
next-or-split, `C-x A-b` Buffers list, `A-x`, profile bindings and other
`C-x`/`C-h`/`C-c` keys are not swallowed, and successful non-Options service
requests transition focus away without destroying the built-in record (the
record stays in the ring, and its host-rendered content/scroll is preserved);
`q`/`C-x C-b` bury through the shared ring and `Escape` closes via
`close-buffer`. Service-mode Buffers lists Options as a real shared-ring
`kind=builtin` row (the legacy Options pseudo row hook remains only for
core/no-service callers); Enter/click on that row focuses the persistent
Options view.

Changed options are recorded in a bounded host pending map (keyed by option
name with the selected `profile`/`global` scope, value or delete, compared to
that layer's loaded value) and written on exit as an additive optional
`"option_changes"` object in the `trich-window-state/v1` bridge file (mode
0600): `{ "<key>": { "scope": "profile|global", "value": <json> } }` or
`{ "<key>": { "scope": "profile|global", "delete": true } }` (the single-change
per key follows the last edit to that key in the host session). The launcher
validates the whole map (bounded keys/depth/nodes/string size and schema
checks), ignores invalid/oversized maps whole with a generic warning, applies
sets/deletes only to the named profile SQLite `opt` table or global store
(delete of an absent key is a no-op; global stores are created only for global
sets), and still accepts the legacy `"options": { "<key>": <json> }` map as
profile-layer sets. A bridge containing both maps is rejected whole. Host
bridge buffers are enlarged (32 KiB option map / 64 KiB state) and an
oversized pending map is rejected cleanly with `options_bridge ok=0
reason=too_large`, removing any stale bridge instead of writing partial JSON.
On the next launch `trich-profile-config` still applies `init.json` options over
persisted values. The normal bridge keys (`width`, `height`, `size_px`,
`theme`, `theme_palette`, ...) remain compatible (`theme` stays dark/light
polarity; `theme_palette` is the additive family name); when `option_changes` owns
`core.theme.mode` or `core.theme.palette`
or `core.fontSize` the launcher skips the top-level profile write so global
edits/deletes stay in their layer, and it also skips a top-level theme/size_px
value that only echoes an inherited effective global-layer value (no profile
override), so normal host saves never copy a global option into the profile;
explicit host theme/zoom changes still persist to the profile opt table. Option values are never written to
stdout/stderr/logs. `test-headless.sh` covers A-x/command/script open, sorted
rows/builtins, bool and theme toggles (PPM/log), array/struct detail expand,
`g` refresh, Escape close, secret redaction/non-leak, the bridge changed map,
pane-local drawing/movement, `q`/`C-x C-b` bury and reopen, Buffers list
pseudo-hook listing/activation, global `C-h k`/`C-x C-j`/`C-o`/`C-x A-b`
routing while Options is open, and `tests/123-option-scope.sh` covers scope
markers, target-layer `t`/commands/script, set/delete/fallback, theme/PPM and
scale=2 parity, bounded bridge JSON, and non-leak; `trich-check.sh`
covers bridge-to-`opt`/global persistence, isolation, legacy map, invalid-map
ignore, and non-leak.

## Native Buffers list (`buffers`, `C-x A-b`)

`C-x b` / command `switch to buffer` opens the same pane-local buffer list as a
Trich-compatible Switch to Buffer prompt (`prompt_mode` on `HostBuffers`):
the prompt input row renders inside the current pane buffer itself
(first content row above the list, with the visible cursor; the prompt-mode
Buffers pane suppresses its separate modeline row because the first line
already carries the title), not in the echo/status bar. Regular Buffers `/`
filter editing does not add that first content row: the live input sits inline
in the modeline after `Buffers: ` with the cursor immediately after the text
(`Buffers: ` when empty) and the list body keeps every content row. Rows stay in
service MRU order with the focused/current buffer moved last so the first
selected row is another buffer; typing filters immediately by
name/path/mode/kind and ranks exact full name/view/path matches first, then
name prefix, then name substring, then other-field matches (MRU order within a
tier; focused/current row still last), `Backspace` (and `BS`) deletes the previous UTF-8
codepoint from the live filter (repeated Backspace clears the query and
restores unfiltered rows; Backspace on an empty filter is a safe handled
no-op, and filter editing never pages or moves the list selection), `C-u`
is the universal-argument prefix (Bred parity), `C-a` `C-k` clears the live
filter (line start + cut line, with a minimum inline filter cursor), Up/Down/`j`/`k`/`n`/`p`/`C-n`/`C-p`/Home/End and page
keys move the selection, Enter switches the active pane to the selected
service view (including builtin rows, focused by view ID; the legacy Options
pseudo row is core/no-service only) and cancels the prompt without changing the
active view, Escape/`C-g` cancels/closes, `g` refreshes, and the filter text is
never logged (redacted log-safe status telemetry; visible top bar stays clear).
Plain Wayland text input and live evdev/rawkey Backspace go through the prompt
filter; script commands `buffers ...` act on the active list (`buffers prompt`
opens the prompt, `buffers filter`, `buffers select`, `buffers activate`,
`buffers refresh`, etc.), and `command run switch to buffer` opens it through
the registry. The commands `switch to next buffer`, `switch to previous buffer`
and `switch to selected buffer` operate on the active prompt/list. `C-x b`
Switch to Buffer and `C-x C-b` bury are the switching UX; area-tab commands
(`add tab`, `close tab`, `next tab`, `previous tab`, `switch to tab N`) and
keys (`C-t`, `A-1..A-9`, `C-x C-p`) were removed entirely (todo 157).

Command `buffers` ("List open buffers") is registered for service windows and
all surfaces with default key `C-x A-b` (`A-x buffers`, profile bindings,
`command run buffers`, describe-key and the script hooks above all dispatch
through the same registry entry). The Buffers list is a persistent service
`kind:"builtin"` record (`surface:"buffers"`, title `Buffers`, restore policy
`identity`) rendered host-side by `HostBuffers`. It is a real shared-ring view:
`C-o`/pane split duplicates the view ID into the new pane (both panes render
the list with independent pane scroll, focus moves to the new pane), further
`C-o` cycles pane focus, pointer hit-testing/cursor use the pane under the
pointer, and bury activates the next ring view while the record stays live;
`Escape`/`C-x k` close via normal `close-buffer`. Rows list service ring views
including built-ins as truthful `kind=builtin` entries (and `top`/processes,
Dir, editable, Code, output rows). Service-mode `h->buflist.pseudo_hook` is
disabled because built-ins now appear directly in the shared ring (the legacy
Options pseudo row remains for core/no-service compatibility).

The log-safe status text is concise: `Buffers`, `Buffers: <redacted>`,
`Switch to Buffer[: <redacted>]` and `Buffers filter[: <redacted>]`, with
total/count/selection/scroll/truncation kept in the
`buffers_status`/`buffers_list` logs; the visible top bar remains clear while
the prompt-mode input row is drawn inside the Buffers pane. The Buffers pane
modeline title is `Buffers` when unfiltered and `Buffers: <term>` whenever the
host filter is non-empty or inline editing is active (`Buffers: ` while the
edit is empty); while editing there is no separate `Filter:` prompt row, so the
list does not shift, and the inline cursor follows the term in the modeline.
The modeline row itself keeps `status_bg`; only the input field after
`Buffers:` uses the shared prompt input fill (`host_prompt_panel_input_fill`,
the `prompt_bg`-based fill used by other prompt inputs) up to the right-side
close control. Committed filters keep the normal modeline fill and the term in
the palette accent (`prompt_border`). Prompt-mode `C-x b`/Compare
keeps its hidden modeline and in-pane prompt row because that row already
carries title and term. Log-safe `host_modeline` telemetry records
`Buffers: <redacted>` (or `Buffers:` for an empty edit) so raw filter text
never reaches logs. Rows mirror Electron `js/Buf.mjs`'s
Buffers mode layout in bounded cells: Bred marker emoji (🌊 for shell/output,
🤖 for Code, blank otherwise), mode icon, mode name (`File`, `Dir`, `Code`,
`Shell`, `Compile`), buffer name, and path/cwd/session derived only from the
existing service view snapshot. Rows fill the pane width: the mode and name
columns are sized from the visible row content (so long modes and names expand
past the old fixed 8/22 columns), the path column takes the remaining width to
the pane's right padding, and content past a column's width is clipped with an
ellipsis at the pane edge (narrow/split panes shrink name then path and keep the
row filling the pane). Rows use outer horizontal padding (`8px`
logical), one-cell gaps between marker/mode-icon/text columns, two-space
column separators in the text suffix, and vertically inset selection fills so
rows never look flush against each other or the pane edges. Running shell/compile output rows show the
real 🌊 emoji (U+1F30A) in the icon slot, matching Bred's switch-list shell
busy icon, instead of the procedural shell mode icon. The internal service view id stays in
selection/filter/log state and is not shown as a visible list column. Names/paths are bounded and control-sanitized; the list is capped
at 128 displayed rows from at most 1024 scanned ring entries (truncation is
reported in status/logs). `j`/`k`, `n`/`p`, `C-n`/`C-p`, arrows, `Home`/`End`,
and page keys (`Page_Down`/`C-v`/`Space`, `Page_Up`/`A-v`/`Backspace` in list
mode; while `/` filter editing is active, Backspace edits the filter
instead of paging) move the clamped selection and scroll the list; wheel axis
also scrolls it.
`Enter` or a left click opens the selected service view into the current pane
via a service `tab` `action:"select"` request with the explicit pane (or
`focus` when no pane is available), then closes the special list. `g`
refreshes from the current ring, `/` edits a live case-insensitive filter
(`Enter` commit, `Escape` cancel/restore, `C-a` `C-k` clear, `Backspace` deletes the
previous UTF-8 filter character and is a safe no-op at empty; filter text is
never logged), `Escape`/`C-g` closes the active pane's list view, and `q`/`C-x C-b` bury the
focused view through the shared service ring; successful non-Buffers service
requests auto-close only the active pane's list view. Because the list is a
normal pane view, `C-h k`
describe-key, `C-x C-j` parent, `C-x A-b` refresh, `A-x`, profile bindings and
other global `C-x`/`C-h`/`C-c` keys still route normally while it is open.
**Host list/panel visual-design rule:** pane-local host lists and panels
(Buffers, Options, Messages, Assist, prompt panels, modelines, and future
special views) must share the same visual spacing discipline: outer padding on
all four edges around content, clear gaps between icon/text columns, inset
selection/background fills, and balanced vertical padding rather than
edge-to-edge flush text or highlights. New views should use consistent
padding tokens and follow the established Bred-like rhythm instead of
ad-hoc flush coordinates.

Additive logs for verification: `buffers_open`, `buffers_list`/`buffers_item`,
`buffers_select`, `buffers_filter`, `buffers_refresh`, `buffers_scroll`,
`buffers_activate`, `buffers_close`, `buffers_status`, plus the existing
`window_request`/`host_bury`/`describe_key` logs; logs contain counts,
indices, view ids, kinds/modes and flags only (no filter text, buffer paths,
or secrets). `test-headless.sh` covers script/command/key open, row
kinds/markers (editable/dir/shell/code), movement/paging/filter/refresh/scroll,
Enter and pointer activation via tab-select, the Options builtin row and its
Options-buffer focus, `g`, bury via `q` and `C-x C-b`, `C-x A-b`
refresh, `C-h k` describe-key, `C-x C-j` global parent service close, profile
binding, filter/text redaction, PPM changes, and token non-leak.
`C-x b` Switch to Buffer is covered from Dir and editable views, filter typing
and selection (name/path/mode), Backspace filter editing (ASCII, UTF-8
codepoints, repeated clear, empty no-op, rawkey evdev Backspace, `C-a` `C-k`
clear, redacted status/PPM and no page-up jump), Buffers `/` filter Backspace
editing and committed-filter list-mode Backspace page-up,
Up/Down/`n`/`p`/`C-n`/`C-p`/page movement, Enter switch, Escape/`C-g`
cancel, refresh, related commands, `C-h k` describe-key, profile binding,
script commands, removed-tab-command/key absence, MRU focus-last ordering,
filter match ranking (exact `md` before prefix `md-notes.md` before substring
`readme.md`), redaction and token non-leak.

## Persistent built-in pane buffers (todo 118)

About, Options, Samples, Man, Buffers, Describe Buffer, Describe Cmd, Messages,
Docker and Test Buf (plus VC) are service-owned persistent `kind:"builtin"` view
records (todo 098 in
`logic-go/PROTOCOL.md`): stable view ID, canonical kind/surface/title/read-only
mode/restore policy, shared MRU ring and `layout`/tabs/panes entries. The
service stores only identity/layout/ring/scroll and bounded live
cursor/selected/line_count; all rendered content (About version/PID/locations,
Options config bridge, Man/VC async results, Messages log, Buffers/Describe
rows, Samples catalog) stays host-side per record and is never persisted,
logged, or leaked. The host projects the focused record onto the existing
host content state (`HostSpecialView` kind/panes + per-surface structs), but
draws built-in panes per snapshot entry (`kind:"builtin"`) with independent
service pane scroll (`view-scroll`); re-running a built-in command/key/script
reuses/focuses the singleton (no duplicates) and preserves host content/scroll,
while bury/switch/tab/split/max/close of other views keeps records alive.
`Escape`/`C-x k`/script close uses normal `close-buffer` semantics (fresh ID
on later open); closing a built-in falls back through the buffer ring/pane
layout deterministically (no tab-level pruning; legacy multi-tab snapshots
keep the previous-ring bury compatibility path). About/Options/Buffers/Man/
Describe/Describe Cmd/Messages/VC
select/cursor/line_count use bounded `builtin action:"select"` with selection
fields redacted from logs. About path links still send `open-dir`/`open-file`
with `replace:true`; the Dir/file replaces the focused pane while the About
record remains in the ring, so burying Dir returns to About with preserved
scroll. Core/no-service behavior remains the host-local singleton path.
`tests/148-host-persistent-buffers.sh` plus extended `tests/104`, `085`, `088`,
`095`, `099`, `101`, `138`, `140` cover the lifecycle, split/scroll, close/quit
guards, dark/light PPM and non-leak; `test-headless.sh` keeps C-o split
duplication, focus cycling and both-pane PPM ink coverage.

## Native mode/language metadata (`host_modeline`) and tab mode icons

Electron Bred's `.edMl` modeline begins with an `edMl-type` mode icon (derived
from the buffer's mode/language and drawn as a native 14px-class vector)
followed by `.edMl-mod` save icon and status text. The native host renders
this as a per-pane top modeline row inside each non-Dir pane rect (see
"Modified-buffer indication" and pane chrome above): service panes each show
their own mode icon, save/modified slot, name/title label without visible
mode-name text, right-side editable dir and close `x`; Dir panes draw one
pinned path-header top line (path segments + conditional clear-marks tick +
close `x`, no extra modeline row); core/no-service shows one non-clickable row
at `content_top` (with editable dir/close x geometry). The global top status bar still draws
neither icon slot: status/echo/prompt/yell/execute text starts at the left
margin, and there is no clickable status modeline icon or cursor interception
over the top bar (a pointer click anywhere on the top bar outside window
controls opens A-x execute and logs `info topbar_click action=execute ...`).
Mode metadata is still derived per pane only from safe existing view data:
service entry kind/path/extension/processes (`editable`, `Dir`, `Code`,
`Shell`, `Compile`, `processes`/`top`) or core current buffer name/syntax,
plus the bounded first-line fallback for editable plain/text buffers (todo
149; see "Bred-compatible first-line mode detection" above). It covers text
(`text`), language badges/letter fallbacks (`go`/`letter-g`, `c`/`letter-c`,
`javascript`, `python`, `json`, `markdown`, `diff`, `sql`, `html`, `xml`,
`makefile`, `cmake`, `css`, `outline`/`letter-o`), Dir folder, Code robot, and
shell prompt icons, Code Overview `code-overview` (procedural variation of the
Code robot: same antenna/head outline with `< >` code-bracket eyes, always
drawn as bounded vector geometry so it emphasizes Code), plus `top`/text for the processes surface, each
drawn with bounded geometry from the active dark/light palette (`text_emph`)
where used. When the gitignored MIT Bootstrap Icons font is present
(`../bin/trich-fetch-icons`, or `make icons`), those mode/language icons render
from its glyphs via the shared FreeType glyph cache instead (except the
procedural `code-overview` icon); the font asset and
its license are fetched into `host-wayland/assets/` and only the codepoint
mapping lives in `host_render.c`. CSS mode metadata is `mode_key=css`
`mode_name=CSS` `lang=css`, icon `css` (Bootstrap `filetype-css`, codepoint
`0xf742`) with procedural `CS` badge fallback. The first icon draw lazily loads the font and
logs `info icon_font=loaded source=assets|env`; if the asset is absent or
unreadable it logs `info icon_font=missing` or `info icon_font=error` with
`fallback=procedural` and uses the bounded geometry above. `TRICH_ICON_FONT`
overrides the font path. Buffer-list rows draw the same mode icon in their mode
icon column and log additive `mode_key`/`lang`/`icon_name` fields. Dir panes
draw their folder mode icon on the pinned Dir path-header top line; the area
tab-bar `host_dir_tab` icon/label log and tab hit geometry were removed with
tabs (todo 157), while underlying service title/log fields stay `Dir ...`.

Buffer title ownership is consistent across surface types: every non-Dir
buffer/view puts its identity in the pane modeline, never in idle top status
text. Built-in/special views must not draw a duplicate title/header row inside
their content when the pane modeline already carries the title/status; any
extra info the title would add belongs in the modeline label (owner rule,
DECISIONS.md "Built-in pane title/modeline rule"). VC follows this for every
action (`equal`/`diff`/`show`/`status`/`log`/`annotate`/`branch`/`stash`/`hub`/
`prs`/text/loading/error). Persistent built-in buffers map to dedicated mode metadata/icons rather
than the generic `View`/text fallback (`buffers`/`Buffers`/badge `B`,
`options`/`Options`/`O`, `about`/`About`/`A`, `messages`/`Messages`/`N`,
`man`/`Man`/`M`, `vc`/`VC`/`V`, `describe`/`Describe Buffer`/`D`,
`describe-command`/`Describe Cmd`/`C`,
`describe-bindings`/`Key Bindings`/`K`, `samples`/`Samples`/`S`, plus existing
`docker`/Docker/`D` and `testbuf`/Test Buf/`T`); when a built-in title equals
its mode name the modeline label keeps the full title. The Execute/
Describe-command overlay overrides the focused pane modeline
(`surface=execute`, `mode_key=execute|describe-command`, label `Execute` or
`Describe Command`) and suppresses the underlying dir/busy/Code controls. The
top echo/status bar is reserved for transient messages, prompts/filter
input, echo/yell/shrug, errors and pending-key hints; built-in idle titles
(and the Execute overlay needle) are omitted from the visible bar while the
log-safe `host_status` diagnostic keeps the prior title strings for existing
telemetry/tests (same convention as panel prompts and VC). This includes the
Buffers `Switch to Buffer`/filter prompt and filter-edit input, which remain
visible top-bar prompts while typing.

Additive per-render per-pane evidence: `info host_modeline surface=service|core
pane=... view=... mode_key=... mode_name=... lang=... icon=... icon_kind=...
modified=0|1 disk=0|1 clickable=0|1 icon_x=... icon_y=... icon_w=... icon_h=...
slot=... save_x=... save_y=... save_w=... save_h=... pane_x=... pane_y=...
pane_w=... pane_h=... row_y=... row_h=... label="..." dir="..." dir_x=...
dir_y=... dir_w=... dir_h=... close_present=0|1 close_x=... close_y=...
close_w=... close_h=... close_visible=0|1 modeline_rows=... content_rows=...
body_rows=... clear_icon=0|1 focused=0|1 source=modeline`.
Service panes emit one row per pane with geometry clipped to the owning pane;
`mode_key`/`mode_name`/`lang`/icon metadata stay intact even though visible
`label` carries only the bounded/escaped name/title (never a mode-name
prefix); `dir` is the bounded/escaped home-shortened editable cwd and
`dir_x/y/w/h` its right-aligned region; `close_*` is the top-line close slot
geometry/visibility; Dir rows log `modeline_rows=0`, `content_rows=rows`,
`body_rows=rows-1`, `row_y=pane_y`, empty `label` and `clear_icon` presence
(header geometry clears when marks empty); non-Dir keeps `modeline_rows=1`.
Core/no-service emits one `surface=core pane=- clickable=0` row; missing/
invalid metadata uses zero geometry and `source=modeline`.
Layout and surface pane viewports additionally carry the additive per-pane
content geometry (`modeline_rows=1`/`content_rows=rows-1` for non-Dir; Dir
`modeline_rows=0`/`content_rows=rows`); raw `rows` stay unchanged, host
validates the fields (bounded non-negative, partitioning raw rows) and falls
back deterministically for stale/absent Dir metadata; service scroll/reveal/
window math uses content rows below the top line (and fixed Dir/processes
header rows) so bottom-end editable scroll reaches the final line.
`row_y` is the modeline row top, `row_h` its clipped height, `pane_y` the pane
rect top, `slot` the icon slot width, `save_x/y/w/h` the modified save slot
geometry, `dir_*` the right-side editable directory region and `close_*` the
close-x slot; `modified`/`disk`/`clear_icon`/`close_visible` are pane-local.
Close-x clicks log `host_close_buffer phase=close source=pointer action=close`
(normal close-buffer semantics, dirty prompt `phase=prompt`, host-special
built-ins via close fallback). A remaining top-line pointer click logs
`info host_modeline_pointer action=focus|noop pane=... view="..." mode_key=...
source=pointer` (focus only for a non-active pane, active click is a no-op
with no request/set-point). Logs are sanitized/bounded and never include
tokens or option secrets. The legacy `host_modeline_click` top-bar click
path no longer fires; top-bar clicks keep `topbar_click` execute behavior.
Logs never include option values or capability tokens.
`test-headless.sh` covers service editable/Dir/Code and core mode metadata
logs, plain top-bar PPM (first status ink at the left margin, no reserved icon
slots in dark/light), top-bar click-to-execute, and Dir tab folder icon/log/PPM
plus icon-width pointer tab selection. `tests/161-per-pane-modelines.sh` covers
per-pane mode metadata/icons across Dir/editable/Code/processes splits,
mode-name-free labels, editable dir right-align/per-pane cwd save-as, close x
across editable/Dir/Code/top/Markdown/VC/About built-in, dirty close prompt,
Dir top-line/no-extra-modeline geometry, conditional clear-marks icon,
hovered close visibility, modeline pointer focus/no-op, owner-only `[disk]`
suffix, hidden-tab-bar/core blank geometry, dark/light/windowed/modern/
scale2/tiny PPMs, partial/full redraw parity and token non-leak.
`tests/181-first-line-mode.sh` covers first-line shebang/modeline mode
projection into modeline/icon/gutter/syntax/Buffers/Assist/Describe across
core, legacy and windowed/large/restored buffers. `tests/233-outline-mode.sh`
covers Outline modeline/`.outline` detection, heading decorator palette PPMs
(dark/light/`--no-syntax`/plain/narrow), `outline mode` per-buffer override,
and Describe/Buffers metadata in core and legacy/windowed service.
`tests/150-dir-header.sh` / `tests/157-dir-header-absolute.sh` cover the Dir
path-header top line (no modeline row), conditional clear-marks tick pixels/
hit/click/gone-after-clear, close-slot path-limit geometry and long-path scroll
hit-testing.

## Native describe buffer (`describe buffer`, `C-h b`)

Command `describe buffer` ("Describe current buffer") is registered for
service and core contexts on all focused surfaces with default key `C-h b`
(A-x, profile bindings, `command run describe buffer`, `C-h k` describe-key
and the script hooks above all dispatch through the same registry entry/
handler). It opens a Trich-like `Help: Buffer` pane-local
normal host special view (`HostSpecialView` kind DESCRIBE + `HostDescribe`)
whose visible status is the concise `Help: Buffer  <name>`/`Help: Buffer` (no
mode/lang/lines/scroll key=value dump; full metadata remains in the additive
describe logs):
inside the active pane content rectangle for service windows (or the core
content area), keeping pane chrome/focus border (no area tab bar), no whole-window
modal, and global `C-x`/`C-h`/`C-c` routing intact (`C-h k`, `C-x C-j`, `A-x`,
profile bindings, `C-h b` refresh). In service mode it is the persistent
`describe` builtin record; it captures the target view id from the previously
focused entry (and `C-x C-j` parent resolves that target's path for
open-dir+reveal) so `g` refresh continues to describe that buffer. Body rows mirror
Electron `js/about.mjs`'s Help: Buffer details: `Buffer Details` heading,
`Buffer Name`, `Buffer File`, `Buffer File Type`, `Buffer Dir`, `Buffer Path`,
`Mode Name`, `Mode Key`, `Mode Backend Lang`, `Comment Token: Line`, `Comment
Token: Block`, `Mode Icon Name`, `Minor Modes`, `Options` (using the same
`host_option_display_text` redaction as Options, so sensitive names such as
`auth.secret` render `********`), and safe `Vars` (surface/kind/view/modified/
point). Only safe existing metadata is rendered/logged; no buffer contents,
option secret values, or capability tokens are exposed. `j`/`k`, `n`/`p`,
arrows, `C-n`/`C-p`, page keys (`Page_Down`/`C-v`/`Space`, `Page_Up`/`A-v`/
`Backspace`), `Home`/`End` and wheel scroll the clamped body; `g` refreshes
and logs detail lines again; `q` buries the focused view through the shared
ring (core closes the special view), `C-x C-b` buries, and `Escape`/`C-g`
closes via normal `close-buffer`; successful service ops that change focus
leave the record live in the ring without destroying it.
Additive logs: `describe_buffer_open`, `describe_buffer_status`,
`describe_buffer_line`, `describe_buffer_refresh`, `describe_buffer_scroll`,
`describe_buffer_close`, plus existing `window_request`/`host_bury`/
`describe_key`/`profile_binding`/`host_command` logs. `test-headless.sh`
covers mode-icon click/key/command/profile opens, described contents/fields,
redacted options, scrolling/refresh/PPM, global keys (`C-h k`, `C-x C-j`,
`C-h b` refresh), bury/close paths, service and core surfaces, script
redaction, and token/secret non-leak. Clicking the mode icon at the left of
any modeline (editable, Dir, Code, builtin/special panes, unfocused split
panes, and core/no-service modelines) always opens this Help: Buffer view for
the clicked pane's buffer; an unfocused pane is focused first, the hover
overlay shows `describe buffer` with the hand cursor, and the modified/save
indicator slot is not part of the mode-icon target.


## Native About buffer and Describe Cmd (`about`, `C-h a`/`C-h C-a`; `describe command`, `C-h c`)

`about` ("Open the About help buffer") is registered for service and core
contexts on all focused surfaces with default key `C-h a` and alias `C-h C-a`
(A-x, profile bindings, `command run about`, `C-h k` describe-key, and the
script hooks all dispatch through the same registry entry/handler). It opens a
persistent service `about` builtin record rendered host-side (`HostAbout`) in
the active pane with concise status `Help: About Trich`. Re-running `about`
reuses/focuses the existing record and preserves scroll; `C-x A-b` lists it as
a truthful `kind=builtin` row; bury/switch keeps it live in the ring; `q`/`C-x
C-b` bury and `Escape`/`C-g`/`C-x k` close via normal `close-buffer`. Body rows are truthful native
equivalents of Electron `js/about.mjs`, not fake Electron/Node values:
`Trich` description; `Runtime` (`Host: Trich`, `Version`, `Host
PID`, `Host Binary: trich-host`, `Host Build: trich`, `Protocol:
trich-context v1`, `Adapters: Wayland (xdg-shell, wl_shm, xkbcommon),
fontconfig/FreeType/HarfBuzz, slice core`, service connection state and
negotiated view schema when connected, `Backend: context service` or `slice
core`); `Locations` (`Profile`, `Profile Config`, `Init File` = the native
profile config path or `(none)`, `Global Init` = the global declarative init
path `${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json`, `Workspace Root`,
`Working Dir`, `App Dir` resolved from the host executable like `A-g e`,
`Options` pointer); and
`Licence` (CC0 1.0 Universal public domain dedication without warranty plus a
`COPYING: <App Dir>/COPYING` path row). `Version` is compiled from the
repository-root `package.json` through the Makefile-generated
`build/trich_version.h` (`TRICH_HOST_VERSION`, no runtime Node dependency and no
hardcoded C version): a version bump in `package.json` regenerates the header
and About follows it on the next build, and no fake Electron `-<git count>`
suffix is invented. `Host PID` is `getpid()`; the protocol has no service PID
field, so the view stays host-only instead of adding protocol/secrets. Electron
fields intentionally omitted as not truthfully available natively or unsafe:
Node/Electron/Chrome/V8/CodeMirror/SQLite versions, renderer PID, Electron JS
init path, Home/Config Dir/Secrets File/Profile Dir (apart from the resolved Global
Init path), and any secrets-file content, capability-token or environment value
beyond that safe path. Opening the profile config buffer still
redacts its contents from `service_text` diagnostics so `auth.secret` values do
not leak into logs.

`Global Init` resolves the same optional global declarative init file as the
Go launcher/JS profile config without spawning Node/Go: use `XDG_CONFIG_HOME`
when non-empty and a bounded absolute path (lexically normalized like
`filepath.Join`/`Path.join`), otherwise `$HOME/.config`; relative, empty or
control-bearing XDG values fall back to HOME, and invalid/unset HOME also shows
`(unavailable)`. The resolved path is shown (and clickable) even when the file
or its directory is absent, and only that safe path is rendered/logged, never
other environment values.

Path value segments (not their labels) are a real link model rendered in the
palette `dir_link` violet color; hovering a path shows the pointer/hand cursor
and clicking runs the same scaled pane/core row-and-column hit-test as drawing,
scroll and partial redraw (plain labels, non-link rows, out-of-range rows and
stale/no-service clicks are safe consumed no-ops). Directory rows (`Workspace
Root`, `Working Dir`, `App Dir`) click through `open-dir` with `replace:true`;
file rows (`Profile Config`, `Init File`, `Global Init`, `COPYING`) click
through `open-file` with `line:1, col:1, replace:true` (`about_link` target
`global_init` for the global declarative init row). Absolute, `..`, symlink and outside-launch-cwd
paths are attempted with normal 075 OS/service semantics rather than rejected
by host confinement; denied/missing targets report the normal structured
service error/yell and leave About usable. Each click logs bounded safe
`about_link` evidence (`action=select|noop`, `source`, `region`, `target`,
`kind`, `line`, truncated escaped `path`, `ok`, `response_ok`, `code`,
optional `reason`/`no_mutation`). A successful link `open-dir`/`open-file`
`replace:true` replaces the focused pane's view with Dir/file while the About
record stays live in the shared ring; burying Dir returns to About with its
preserved scroll. Only public host build/profile/workspace metadata is
rendered and logged (`about_open`, `about_status`, `about_line`,
`about_refresh`, `about_scroll`, `about_close`, `about_link`); in service mode
About open/scroll/select/close use additive `builtin`/`view-scroll`/
`close-buffer` lifecycle ops (and core/no-service About remains host-only).
`j`/`k`, `n`/`p`, arrows, `C-n`/`C-p`, page keys
(`Page_Down`/`C-v`/`Space`, `Page_Up`/`A-v`/`Backspace`), `Home`/`End` and
wheel scroll clamp the body; `g` refreshes, `q`/`C-x C-b` bury through the
shared ring (core closes the special view), and `Escape`/`C-g`/`C-x k` close.

`describe command` ("Describe a command by name") is registered for service and
core contexts on all focused surfaces with default key `C-h c`; the key also
routes through global key handling and the live `handle_key_event` path. It
opens the execute-style overlay as prompt kind `describe-command` with status
`Command to Describe: <text>`, listing every registered command (including
profile commands) using the A-x execute word-prefix matching/rank and recent-
history order, but without focused-surface filtering so any registered command
can be typed/selected (e.g. `dir refresh` from an editable buffer). Up/Down/
`C-n`/`C-p`, cursor/text editing (`C-a` `C-k` clear, `C-w`, Backspace, Delete,
Home/End, arrows; `C-u` universal argument), Enter submit, and Escape/`C-g` cancel match execute; cancel logs
`host_prompt_result kind=describe-command action=cancel ... no_mutation=1` and
sends no request or `seq` bump. Enter opens the persistent service `describe-command`
builtin record rendered host-side (`HostDescribeCommand`; reuse preserves
scroll for the same command, close uses normal `close-buffer`) with status
`Help: Describe Cmd  <name>` showing `Command:`, `Description:`,
`Keys:` (native registry key plus `C-h C-a` alias for `about`, or `(unbound)`),
`Contexts:` (`service`, `core`, or `service,core`), `Surfaces:` (global or
applicable mode list), `Source File: host-wayland/host_commands.c`,
and `Source Symbol: host_commands[]` (stable file/symbol instead of unreliable
line numbers). Open/close/refresh/scroll/close are read-only and never mutate
context or bump `seq`; `g` refreshes, `Escape`/`C-g`/`C-x k` close,
`q`/`C-x C-b` bury, page/arrow keys and wheel scroll clamp the body. Additive
logs: `describe_command_prompt`, `describe_command_open`,
`describe_command_status`, `describe_command_line`,
`describe_command_refresh`, `describe_command_scroll`,
`describe_command_close`, and `execute_overlay ... kind=describe-command`.
`tests/104-about-describe-command.sh` covers `C-h a`/`C-h C-a`/`C-h c` (script
keys, live `rawkey` path, and core `--send-key`), About Version/PID/App Dir/
COPYING and Global Init fields, link-colored path PPM style, pointer cursor and
path-value hit-testing (label no-op, dir/file click open requests, missing
profile/global-init target structured denial), profile/workspace/licence,
picker all-command filtering/selection, cancel/close/bury/reopen, Describe Cmd
fields/scroll/PPM ink, service/Dir/Code/core contexts, redacted script
arguments, and token/profile-secret non-leak.

## Native Describe Bindings (`describe bindings`, `C-h B`)

`describe bindings` ("Show active key bindings for current buffer") is
registered for service and core contexts on all focused surfaces with default
key `C-h B` (A-x, profile bindings, `command run describe bindings`, and
scripts dispatch through the same entry; global routing and pending `C-h`
resolution handle `C-h B` from every normal/special/utility/prompt surface like
`C-h b`/`C-h c`). It opens the persistent service `describe-bindings` builtin
(restore policy `identity`, canonical title `Key Bindings`, mode badge `K`)
rendered host-side in the active pane, or a host-local special view in core.
The host captures the target buffer's surface/context/name *before* opening
so `g`/`describe-bindings refresh` continues to describe the original buffer;
re-running on the same target preserves scroll, while a different target resets
it. The view lists only bindings active for that buffer plus global/profile
bindings: the command registry filtered by the exact focused surface bitmask
(editable, Dir, Code, processes, Markdown, output, Docker/test-buf, core;
special/help views get global commands), editing keys/aliases for editable
buffers (movement, selection/mark, word/case/delete, clipboard, undo/redo,
search/replace, indent/comment, page/edge keys), display-buffer keys (`q` bury,
line/page/edge scrolling), mode-specific aliases (`Enter`/`m`/`s`/`t`/`y`/`n` on
Code, Dir `s n`/`s s`/`s t`, processes `M`/`P`/`/`, Markdown links, Docker
details back, help-view refresh/source/verbose), and configured profile
`bindings[]` (profile bindings win over same-key built-in rows). Rows are
grouped by effective binding scope in the order `Mode`, then `Global` (no
`Profile` binding section; unscoped profile bindings go under `Global`, while
surface-scoped profile bindings go under `Mode`, empty groups are omitted),
sorted by key within each group, and rendered as an
aligned uppercase `KEY`/`COMMAND`/`DESCRIPTION` table under a filled
`status_bg` header band with emphasized column labels and section headings
(no ASCII underline), using content-derived key/command widths, alongside
`Buffer:`, `Surface:`, `Context:`, `Profile:` and `Bindings:` metadata
(bounded/truncated safely; status reports the exact binding count). No
duplicate `Key Bindings` content heading is drawn because the pane modeline
already carries the title; the `Buffer:` metadata line emphasizes just the
buffer name. Table rows and the header have no leading indent and use compact
single-space column separators with bounded key/command widths so descriptions
stay visible. `Mode`/`Global` section headings are full-width
`status_bg` band rows (no blank spacer rows). Row key columns are syntax-colored
by group (`Mode` keyword color, `Global` string color) so mode-specific and
global bindings remain distinguishable while scrolling. All legacy Emacs-style `M-` key
tokens were removed from host/slice/Go key tables and routing; live and script
keys use canonical `A-` notation (`A-x`, `A-f`, `A-b`, `A-<`, `A->`, etc.),
with redo on `C-x C-r`/`C-x r` and mark set on `C-space`/`C-@`, so `C-h B`
lists only canonical `A-` keys. VC mode-key commands registered
with `HOST_SURF_ALL` for A-x/command dispatch (`vc apply hunk` `a`,
`vc next commit` `>`, `vc previous commit` `<`) are classified as `Mode` rows
only on the VC surface and omitted from other surfaces instead of leaking into
`Global`. The metadata lines and
`KEY`/`COMMAND`/`DESCRIPTION` column-header band stay pinned; scrolling moves
only the bindings body below the header (including section bands and rows),
and the scrollbar spans the same body region. `j`/`k`, `n`/`p`, arrows, `C-n`/`C-p`, page keys
(`Page_Down`/`C-v`/`Space`, `Page_Up`/`A-v`/`Backspace`), `Home`/`End`,
`A-<`/`A->` and wheel scroll clamp the body; `g` refreshes, `q`/`C-x C-b`
bury, `Escape`/`C-g`/`C-x k` close. Open/refresh/scroll/close are read-only
and send only `builtin`/`view-scroll`/`close-buffer`/`bury` lifecycle
requests, never mutating context or bumping `seq` for local view actions.
Additive logs: `describe_bindings_open`, `describe_bindings_status`,
`describe_bindings_line`, `describe_bindings_refresh`,
`describe_bindings_scroll`, `describe_bindings_close`.
`tests/218-describe-bindings.sh` covers `C-h B` on editable/Dir/Code/core,
surface-specific filtering (Code `m`/`s`/`t`/`y`/`n`/`Enter`, Dir `n`/`Enter`/
`s n`, editable movement/clipboard/undo, no cross-surface leakage), profile
binding override/listing, styled column header/section grouping order and
placement (`Mode` rows then `Global`, unscoped profile bindings in `Global`,
scoped profile bindings in `Mode`, no Profile section, no duplicate profile
keys), no duplicate `Key Bindings`
content heading + Buffer metadata line, no-indent compact columns + bg section
bands, sticky header/body-only page-down scroll PPM proof, refresh/scroll/
status/close/bury/script hooks,
read-only lifecycle-only requests, PPM change/token non-leak, and command
registry/A-x visibility.
`tests/153-about-global-init.sh` focuses on `Global Init` launcher/JS
config-home resolution (XDG set/trailing slash/lexical normalization, HOME
fallback, relative/empty XDG fallback, unavailable when HOME/XDG are invalid),
XDG click `open-file` request, missing-file safe error/yell with About still
usable, hover/cursor, dark/light/scale=2 per-row violet PPM styling and
token/profile-secret non-leak.

## Global key routing, pane next or split, A-g goto bindings and goto line

The host routes root/global key sequences before prompt, overlay and special
pane-local handlers, while preserving prompt cancellation/editing and
special-buffer split/dismiss semantics:

- `C-o` is a command-registry binding for `pane next or split` (service and
  core contexts, all surfaces). With more than one pane it focuses the next
  pane (`branch=next`), otherwise it requests a horizontal pane split
  (`branch=split, orientation:"horizontal"`). Splitting within the active area
  tab duplicates the current buffer/view into the new pane and leaves the
  source pane's view/scroll/history and other area tabs untouched (Trich
  `Pane.split`/`pane.add(frame, p.buf, ...)`), so
  both panes show the current buffer immediately. The raw key shortcut was
  removed so `C-o` goes through `host_execute_named`, `A-x`, profile bindings,
  describe-key and the command list with `source=key|direct|prompt` logging.
  The command is source-aware via the active registry source, so
  `host_pane_next_or_split` and `host_command` logs report the actual
  key/profile/direct/prompt origin.
- `A-g` is a pending root prefix (real keys, script `key A-g` + `key l`, and
  `--send-key A-g --send-key l`). `A-g e` (`goto trich`) resolves the Trich
  checkout/app directory from `/proc/self/exe` (`trich` parent or
  `package.json` root) and sends the absolute lexically normalized directory
  in its service `open-dir` request. Because the service resolves relative
  path attempts against the active buffer's current directory (todo 106),
  `goto trich` never sends `.`/workspace-relative suffixes computed from the
  host file root: it opens the resolved checkout from every focused
  surface/buffer cwd (editable/Dir in repo or subdir, profile `go tmp` place,
  `~/tmp` Dir/file, outside-workspace Dir, HOME Dir, split panes,
  Markdown/output and Code surfaces). The additive `host_goto` line logs the
  actual sent absolute path (safe escaped path; existing host_goto policy);
  missing dirs, invalid paths and no-service contexts are structured
  `result=noop`/`failed` logs with no request or mutation and show a visible
  `host_yell` status message (OS/service path attempts decide access; no
  app-level workspace confinement rejection). The separate `open dir`
  command sends the absolute normalized host file root so it still targets
  the workspace root rather than the active buffer cwd.
- `A-g h` (`goto home`) sends the service `goto-home` op instead of trusting
  the host path. The service canonicalizes `$HOME` once (rejecting symlinks,
  control bytes, missing paths, non-directories and unreadable dirs) and opens
  it as an ordinary absolute Dir listing, displayed with `~`/`~/...` header
  labels and title. Browsing, entering subdirectories, opening files,
  editing/saving those files, parent navigation, marks and normal Dir
  operations all work through ordinary paths; there is no virtual alias or
  special confinement/restore exemption.
  The host logs `host_goto ... path="~" ... files=N`, and failure yells
  `goto home: ...` (for example `home is a symlink`/`home not found`).
  Opening HOME by its ordinary absolute path via `open-dir` behaves the same.
- `A-g d` (`goto definition`) uses Trich-like identifier extraction
  (`[._a-zA-Z0-9]`, falling back to the byte before point), then the service
  `goto-definition` op searches work-root `TAGS.mjs` (JSON objects per
  line), classic `tags`, then `TAGS`. It mirrors Trich's literal tag-pattern
  matching with regex fallback and the dotted `Ed.divW` heuristic
  (`/<lower-prefix>.<suffix>` match on `divW` before exact-name fallback),
  opens the target file at the resolved line/column, and logs both the
  existing `host_goto` and additive `host_goto_definition` lines with bounded
  relative paths/word only. Missing tags yell `Missing: <word>`, absent tags
  yell `goto definition: no tags`, and Dir/Code/non-editable targets yell
  `goto definition: not editable` as structured no-ops; absolute/`..`/symlink/
  outside-workspace tag targets are attempted with OS semantics and invalid
  syntax or unreadable/missing targets are structured no-ops without leaking
  content. Unknown `A-g` sequences shrug through the shared
  `host_key_empty`/`host_shrug` path.
- `A-g l` (`goto line`) opens a bounded `goto-line` host prompt on a focused
  editable service/core view. Input accepts a 1-based line (`line` or
  `line:col` / `line,col`), trims whitespace, clamps `<1` to line 1 and `>last`
  to the last line, ignores seq/no-mutation on invalid input
  (`empty_line`/`invalid_line` prompt errors; non-editable/overlay-busy
  contexts are structured no-ops with a visible `host_yell`), and Enter applies
  `set-point` at the line start (`host_goto_line action=jump line=... col=...
  offset=... ok=... response_ok=... context=... source=...`). Where only a
  bounded window is cached it uses the entry line/point offset or service
  `view-point` fallback; core mode uses slice text directly. Escape or `C-g`
  cancels without moving. The prompt uses the shared editor-backed prompt
  bindings (todo 087: text/cursor/mark/cut/yank/undo/word/case/transpose,
  `C-a` `C-k` clear, and `C-u` universal argument) and renders an inline pane-top band (`goto line: <text>` with the
  cursor, adding
  a `host_prompt_band ... inline=1 ... content_shift=N` log) that shifts the
  active buffer content down one row with no key-hint legend; the top status
  line keeps its underlying non-duplicated status (logs retain the prompt
  telemetry). Applying the jump centers the target line with context like
  Trich `reveal=2` (`host_recenter source=goto-line ...`, sending a
  `view-scroll` to the centered pane offset instead of parking the line at the
  bottom edge; yellow errors remain visible when blocked).
  Invoking `A-g l` dismisses the active pane's special buffer first (preserving
  any split sibling view), while direct/profile invocations from an overlay
  report `overlay_busy` and yell.
- Owner direction (`A-g` namespace): existing core Trich `A-g d`/`A-g e`/
  `A-g h`/`A-g l` stay; do not add new default `A-g` bindings. `A-g s`/`A-g r`
  are intentionally unbound defaults (`workspace symbols`/`find references`
  remain command-registry entries available via `A-x`, `command run`, scripts
  and profile/init bindings). With no profile/init binding, `A-g s`/`A-g r`
  follow the normal unknown `A-g` shrug path with no symbol UI or mutation; with
  an owner profile/init binding they take precedence and dispatch normally.
- Todo 162 centralizes the global key/chord route in
  `host_global_key_apply` (before prompt/overlay/context-menu/special/utility
  local handlers). `C-x C-c` and `C-x C-z` invoke the one safe
  `host_quit_request_event` path with `source=key` and the resolved key
  sequence from every surface: editable/Dir/Code/Markdown/output,
  Options/Buffers/Man/VC/Messages/Docker/Samples/Describe/Describe Cmd/About,
  Describe Key/ASCII utility views, prompts/overlays and core/no-service. Clean
  hosts exit immediately, dirty buffers open `quit-unsaved` on quit/close,
  busy Code agents add no prompt; `C-x C-c`/`C-x C-z` cancel any active prompt before running
  the safe quit sequence (describe-key keeps verbatim capture; pointer/toplevel
  duplicate close while a quit prompt is active still logs `reason=prompt_active`).
  `C-x C-s` (save), `C-x C-f` (open-file),
  `C-x k` (close buffer), `C-x C-b` (bury), `C-x A-b` (buffers), `C-x C-j`
  (parent), `C-o` (pane next/split), `C-h k`/`C-h a`/`C-h C-a`/`C-h c`/
  `C-h b`/`C-h B`/`C-h s`/`C-h u`, `A-x`/`A-x` (execute), `A-$` (spell), the `A-g`
  prefix and profile bindings route globally on those surfaces; non-editable
  save/spell targets produce structured `host_command` no-op/context results
  instead of `key_empty`/`read_only_view` fallthrough. Core/no-service keeps
  its slice `prompt-open` for `C-x C-f`/core normal save while special/utility
  overlays are dismissed first.
  Precedence is: (1) pending-prefix/cancel resolution (`C-g`/Escape cancel a
  prefix first; combined `C-x`/`C-h`/`C-c`/`A-g`/profile/unbound prefixes
  resolve into one sequence and unbound ones shrug through
  `host_key_empty`/`host_shrug`); (2) describe-key capture takes every key
  verbatim; (3) global keys/prefixes cancel a non-describe prompt and act, or
  cancel an open context menu with `reason=key_global` before dispatching;
  (4) local surface contracts retain keys they own: prompt text/editor
  bindings, yes/no `y/n/c` answers, About/Options/Buffers/Man/VC/Messages/
  Docker/Samples/Describe/Describe Cmd navigation/edit/scroll, Describe
  Key/ASCII scroll/source/refresh, and core/slice editing shortcuts.
  Prompt `C-h` resolves the combined chord through the shared global/profile
  lookup instead of a separate allowlist: every built-in `C-h` binding
  (`C-h k/a/C-a/c/b/B/s/u`, including `C-h s` messages) and unscoped profile
  bindings with a `C-h` prefix dispatch globally from prompts and cancel a
  non-describe prompt; only an unbound `C-h` chord falls back to prompt
  `C-h` Backspace followed by the next key. Root service shortcuts
  (`C-x d`/`C-x C-d` open directory, `C-x C-w` save-as, `C-x 0`/`C-x 1`/
  `C-x 2`/`C-x 3` pane ops, `C-x b`, `C-x j`/
  `C-x l`, all `C-x v` VC keys, `C-c A-r` revert) also route
  globally from prompts and cancel a non-describe prompt before acting;
  `host_service_shortcut_handles()` keeps unhandled prefixed keys and
  prompt-local editor keys (`C-x u`, `C-x C-r`, `C-x r`, `C-x C-x`, `C-x t`,
  `C-x Tab`, `C-c ;`, `C-c C-c`, `C-c C-r`) out of the global route. Global
  table bindings (`C-o`, `A-g e/h/d/n/o`, `A-$` etc.) likewise cancel the
  active non-describe prompt before executing.
  Unscoped profile bindings are root/global bindings on every surface,
  including editable prompts such as the Code Prompt (for example owner
  `C-c m` -> `go commands` navigates to the configured profile directory from
  inside a Code Prompt). Profile bindings may include an optional
  `surfaces: ["processes", ...]` scope matching the named host surfaces
  (`editable`, `dir`, `code`, `processes`, `markdown`, `docker`,
  `docker-details`, `output`, `test-buf`, `core`, `global`, specials such as
  `about`/`messages`/`options`/`describe-bindings`/`code-sessions`, and
  utilities `describe-key`/`ascii`/`calendar`). Scoped bindings only dispatch
  when that surface is focused and no host/client prompt, context menu, or
  Top detail/log overlay owns the key; unscoped bindings keep the old
  global/prompt-cancelling behavior. Prompt-local prefixed editor keys
  (`C-x u`, `C-x C-r`, `C-x r`, `C-x C-x`, `C-x t`, `C-x Tab`, `C-c ;`,
  `C-c C-c`, `C-c C-r`) still win over a profile binding for the same
  sequence; all other unscoped profile bindings run through
  `host_profile_binding_apply` after cancelling a non-describe-key prompt
  (`host_prompt` `event=cancel`) just like the other global actions. Describe
  key/bindings resolve scoped bindings against their captured target surface.
  Global actions cancel/replace a non-describe-key prompt or close the active
  special view per the existing split/dismiss rules (service ops auto-close the
  active pane's special view; bury uses the service ring; `C-o` keeps special
  views visible in both split panes). Context-menu navigation owns
  Escape/C-g/arrows/Home/End/Enter/Space and unconsumed non-global keys cancel
  the menu (`reason=key_other`); a global chord/prefix cancels the menu first
  (`reason=key_global`) and then runs globally. The y/n `y/n/c`, prompt
  mark/editor commands, and About `q/n/p`/scroll semantics are unchanged.
- Unbound root/prefixed sequences and unknown Dir `s <key>` completions invoke
  the shared shrug path: additive `info host_key_empty seq="..." source=...
  context=... surface=... mode=... reason=no_command`, `host_shrug` status
  evidence and `info host_key_noop key="..." command="..." reason=...
  context=... mode=... source=...` logs for structured no-context actions.
  Core/slice editing keys (`C-x u`, `C-x C-r`, `C-x r`, `C-x C-x`, etc.) and
  edit/clipboard shortcuts continue to pass through; global keys listed above
  are handled globally first.

- **Goto-definition candidate picker (todo 066):** the existing `goto definition`
  command/`A-g d` now consumes the service's additive `candidates[]`. A single
  unambiguous target opens directly exactly as before (legacy `host_goto`/
  `host_goto_definition` fields unchanged). Duplicate definitions return
  `status:"ambiguous"` and open a bounded full-window overlay picker
  (`goto-picker`, at most 12 visible rows) showing `name`, `kind`, `role`
  (`def`/`decl`/`ref`), optional `scope`, root-qualified safe `path`, `line`,
  and `provider`; rows are in service rank order with initial selection rank 1.
  `Up`/`Down` (also `j`/`k`/`C-n`/`C-p`/`n`/`p`), `PgUp`/`PgDn`, `Home`/`End`
  move selection; `Enter` or a second click on the selected row opens the
  chosen candidate via `open-file` (one `seq` bump, current pane, legacy reveal);
  a single click selects the row; `Esc`/`C-g` cancels with no service request or
  mutation. Service `timed_out`/`cancelled`/`stale` results show a bounded
  no-op yell and never open. New bounded logs (`host_picker action=open|move|
  select|activate|cancel`, `host_picker_selection`, `prompt_pointer
  kind=goto-picker`) contain only safe relative paths/candidate ids/row indices
  and never query text, source, secrets, or capability tokens. Headless script
  hooks: `command run goto definition`, `picker select <1-based-index|id>`,
  `picker next|prev|page-down|page-up|home|end`, `picker activate`,
  `picker cancel`, plus existing `key`/`click-at` steps; see
  `tests/136-goto-picker.sh`.

- **Symbol UX: workspace symbols, references, cross-root history (todo 068):**
  `workspace symbols` and `find references` join the existing `goto definition`
  (`A-g d`) in the command table, `A-x`, profile bindings and `C-h k`
  describe-key without colliding with Dir `s` or prompts. Both commands are
  unbound by default: no `A-g s`/`A-g r` defaults are registered (owner
  direction 2026-12-24 keeps the `A-g` namespace free for the owner's own init
  bindings; existing core `A-g d`/`A-g e`/`A-g h`/`A-g l` remain). `C-h k`
  describe-key reports them unbound for unbound `A-g s`/`A-g r`,
  `describe command` shows `Keys: (unbound)`, and an unbound `A-g s`/`A-g r`
  sequence follows the normal unknown-`A-g` shrug path with no symbol UI;
  profile/init `A-g s`/`A-g r` bindings win and dispatch normally.
  `A-g d` keeps single-candidate direct open and duplicate candidate picker
  behavior, now with selected-row preview (name/kind/role/scope/safe path/line/
  provider/root) in the overlay header and additive `host_picker_preview`
  logs (id/kind/role/provider/root_id/root_path/line/col/path; no symbol name);
  picker activation opens cross-root safe paths via `open-file` with
  `replace:true` in the current pane (or `open_in:"split"` from script
  `picker activate split`), so service history back returns to the origin
  view/pane and split/duplicate-view rules stay identical to existing
  `open-file`. `workspace symbols` opens an editable full-window prompt
  (`workspace-symbol`): typing filters/reissues a bounded async
  `workspace-symbol` query (coalesced via `symbol-cancel` on the superseded
  request, default limit 50/timeout 5000), shows up to 12 rows with
  kind/role/scope/root-qualified safe path/line/provider/root, and supports
  Up/Down/C-n/C-p/PgUp/PgDn selection, Enter or click-again open, single-click
  select, and Esc/C-g cancel (cancels the in-flight job with `symbol-cancel`,
  no open/seq bump). `find references` runs bounded async `references` at the
  focused editable point (or explicit symbol/path from script) and shows a
  non-editable bounded `references-list` overlay with the same structured rows
  and select/Enter jump/Esc-cancel semantics; no-word/no-result show bounded
  messages and never mutate. Stale/cancelled/timed-out results are ignored or
  shown as bounded no-op yells (`workspace symbols: timed out`, etc.) and never
  open. Logs are secret/query/symbol-name free and path-safe:
  `host_workspace_symbol action=open|request|result|activate|cancel|option`,
  `host_workspace_symbol_status`, `host_references action=open|request|result|
  activate|cancel|option`, `host_references_status`, `host_symbol_select
  kind=workspace-symbol|references-list`, `host_symbol_cancel`,
  `host_symbol_wait`, `host_symbol_query action=stale`, plus
  `service_symbol_response`/`service_symbol_cancel_response`; query text,
  symbol names, prompt text, secrets and absolute paths are redacted or
  omitted (prompt/status/script step redaction includes both new kinds).
  Headless script hooks: `symbols` (aliases `workspace-symbol`,
  `workspace-symbols`) `open|query <text>|text <text>|filter <text>|wait [ms]|
  next|prev|page-down|page-up|home|end|select <1-based-index|id>|
  activate [current|split]|cancel|timeout <ms>|limit <n>|status` and
  `references` `open|run <symbol> [path]|wait [ms]|next|prev|page-down|page-up|
  home|end|select <1-based-index|id>|activate [current|split]|cancel|
  timeout <ms>|limit <n>|include-declaration on|off|status`, plus existing
  `command run workspace symbols|find references|goto definition`, `text`,
  `key`, `picker ...`, `open-file ... split ...`, `history`, `save`, `pane
  close` and PPM steps. See `tests/141-symbol-ux.sh`.

- **Multi-root gvmd + gvm-libs workspace recipe:** a context can search, jump,
  edit, save and restore symbols across the launch cwd plus configured profile roots
  without extra schema. Create a profile `init.json` (preferred, declarative
  `trich-init-input/v1`): `{"schema":"trich-init-input/v1","roots":["/abs/path/to/gvm-libs"]}`,
  then run
  `node bin/trich-profile-config.mjs --profile Main --profile-dir DIR`
  to emit the `trich-init/v1` profile config JSON, and pass
  `--profile-config FILE` to both the context service and `trich-host`.
  Active roots become `root-0` (launch cwd, root_path `.`) and `root-1`
  (`../gvm-libs`); candidates/open/save/restore use safe work-root-relative
  paths such as `../gvm-libs/src/foo.c` (never absolute root paths), while
  live path attempts follow the 075 OS policy. With the normative fixture
  (`logic-go/fixtures/symbols/gvmd-gvm-libs/`), `goto definition`
  / workspace symbols / references resolve `foo`, duplicate `dup_fn` and
  `gvmd_callback` across roots, edit/save `../gvm-libs/src/foo.c`, and the
  service `restore-save`/`--restore-file` round-trip keeps the cross-root safe
  path and drops absolute roots/profile secrets. `tests/141-symbol-ux.sh`
  pins this whole flow (including `open-file` split and history back).
  Profile option layers can also enable/disable provider tiers
  (`symbols.providers`), opt into host-authorized LSP servers
  (`symbols.lsp`/`symbols.lsp.*`), or keep the index in memory only
  (`symbols.cache.enabled: false`); delete/reset a key to fall back to
  defaults. See `logic-go/README.md` §"Todo 070 symbol navigation quickstart,
  workspace recipe, options, and security" for the full cross-repo recipe,
  provider coverage/fallback/determinism table, cache stale/prune diagnostics
  (`lifecycle status symbol_index`), 075 security boundary, and
  `logic-go/OMNISEARCH-HANDOFF.md` for the headless query/provider/fixture
  handoff.

- **Symbol overlay polish (todo 070):** goto-picker, workspace-symbol and
  references overlays truncate titles, editable query input and candidate rows
  at UTF-8 rune boundaries with the host `...` ellipsis convention using the
  current font/cell/scale geometry (`host_symbol_overlay_cols`/
  `host_symbol_fit_cols`), so long names and cross-root paths never split a
  multibyte glyph or bleed outside the overlay. Pointer click select/activate
  stays parity with keyboard `Up`/`Down`/`Enter` for all three overlays
  (single click selects, second click on the selected row activates; shared
  row index), and overlays render with the active theme/palette and font
  zoom (`--theme light`, `--size`/zoom). Activating while a workspace-symbol
  or references query is still running is a bounded no-op
  (`reason=searching no_mutation=1`, visible `workspace symbols: searching`/
  `find references: searching` yell) with no request/open/`seq` bump; failed
  workspace-symbol results show a bounded yell in addition to the overlay
  `(failed)` state, and stale/cancelled/timed-out results still no-op with
  their existing messages. Logs remain query/name/secret/absolute-path-free.
  `tests/164-symbol-polish.sh` covers long truncation, pointer/keyboard
  parity, in-flight activation and references timeout messages, light-theme
  zoomed PPMs, clean headers and non-leak.

Focused coverage lives in `test-headless.sh` (script path: command list,
Options/describe/prompt routing, goto-line inline band/status/offsets/clamps/
errors/cancel, profile bindings, C-o split/next/direct, A-g home/bounded alias
and trich outside-workspace absolute open, A-g definition
success/missing/non-editable and outside/symlink tag attempts, unbound A-g s/r
shrug and owner profile A-g bindings, shrug,
workspace/token/path non-leak) and
`test-keys.sh` (live xkb `rawkey` path for A-g l/C-o/A-g d/A-g e/A-g h/C-x C-j
in prompt/A-g shrug incl. A-g s/r pass-through, modifier/no-token repeat suppression, printable/
navigation repeat arm/clear, plus existing C-x A-b and pending-prefix
preservation regressions and home/workspace/token non-leak).

## Missing-command shrug parity (`shrug`, `host_key_empty`/`host_shrug`)

Electron Bred echoes `U.shrug` (`¯\_(ツ)_/¯`, `js/common-util.mjs`) in the
minibuffer/status line whenever a complete key sequence has no command in the
active mode (`js/Em.mjs`), and exposes the `shrug` command
(`js/prompt-file.mjs`). The native host mirrors that without mutating service
state: the top status line is replaced by the exact shrug text until the next
key, text input, or command (`host_shrug_active`, window-only). A complete
key/text input with no command in the focused Dir/listing, Code, output, other
non-editable service view, host Buffers/Options/Help/Man/overlay list, editable
editor core key, or core slice editor sets the shrug instead of silently doing
nothing or clearing status. Unresolved multi-key prefixes (`C-x`/`C-h`/`C-c`/
`A-g`/Dir `s`) still wait for the next key, keep global routing and profile
bindings intact, and shrug when the combined sequence has no command;
`Escape`/`C-g` cancellations do not shrug. Typing in editable buffers, core
buffers, prompt text inputs/filters and the execute overlay still inserts/filters
as before, and bound keys (e.g. Dir `n`/`p`, y/n confirmations, clipboard/edit
commands) never shrug.

`shrug` is a `HostCommand` (`name="shrug"`, empty default key, contexts
`service,core`, all surfaces/global) so `A-x shrug`, `A-x shrug`, profile
bindings (`bindings` key -> `shrug`), `command run shrug`, `command list`,
`host_command` logs and `C-h k` describe-key all dispatch through the same
registry entry. Running it shows the shrug as a yell (`host_yell`, including
hot-bar/quiet-red styling and yell message history) and logs `host_shrug
source=command ...`; it sends no service request and does not bump `seq`.
Missing keys log additive, bounded/escaped evidence:
`info host_key_empty seq="<key>" source=... context=... surface=... mode=...
reason=no_command` plus `info host_shrug source=... seq="..." ... status="..."`
(keys only, never prompt text or tokens), and the rendered status logs the
existing `info host_status text="..." theme=...`. `test-headless.sh` covers Dir
`x`, Dir `s x`/`C-x z`/`A-g z` prefixes, Buffers list and Code missing keys,
bound Dir `n` not shrugging, editable `text v`/`key v` and prompt/execute `v`
typing, `A-x`/`A-x`/profile/`command run shrug`, describe-key, status
PPM/evidence, and capability-token non-leak.

## Host messages (`say`/`yell`/`messages`) and direct `code`

The host owns a Trich-like message system independent of service context/restore
state: a bounded in-memory log (`HOST_MESSAGES_MAX=256`, text cap 512, source
cap 64) plus a transient status-line echo. `say` and `yell` are both commands
(`A-x`/`A-x`, `command run`, profile bindings, command list/describe-key) and
script hooks; `yell`'s test command text is `Test of Mess.yell` and `say`'s is
`Test of Mess.say` (script forms accept optional explicit text). Message text
is sanitized (control chars stripped, whitespace collapsed, bounded) and common
credential markers (`token=`, `password=`, `secret=`, `authorization:`,
`bearer `) are redacted before it enters the log, status line, or `host_say`/
`host_yell` output; script `say`/`yell` arguments are also redacted in
`script_step` logs. Log source tags are logical (`command`, `service`, `script`,
`service:<op>`), never file:line callsites, and no capability token/secret is
logged or rendered.

Status styling follows Trich Mess: `yell` shows red `--clr-nb3`/syntax-error
ink after its initial hot period, and for the first 2 seconds renders an
inverted hot red highlight tightly behind the yell text (text width/glyph
height, with bold emphasis in the fixed-height status line and the normal
status bar fill around it, no layout shift). `say` uses emphasized ink on the normal status bar. The
shrug is shown through the yell path (`host_yell`): a hot red text highlight
for the first 2 seconds, then red `--clr-nb3`/syntax-error ink on the normal bar,
with a yell entry in host messages.
The echo is replaced by the next `say`/`yell` and cleared by the next key, text
input, host command, or shrug; it takes precedence over normal status, prompt,
overlay, Dir/editable/Code/special-buffer text while active, and the interactive
event loop wakes at the hot deadline to redraw as quiet red. `host_say source=
... text="..."`, `host_yell source=... op=... code=... hot_ms=2000 entries=...
text="..."`, and `host_status` log bounded/escaped evidence.

Todo 134 input clearing matches Bred `Mess.echoMore`: every user key/text/
command input entry clears host say/yell/shrug/hot state immediately (hot timer
included) and also clears stale service `view.echo`/core `slice_echo` feedback.
Core/service `key`/`type`/`command`/`save` apply events clear the prior echo
after the handler runs unless that handler explicitly set a new result echo
(e.g. `save` -> `Saved`, count region, completion `word empty`/`That's all`),
so command feedback still stays until the next input/command while typing
clears it; `Saved`/`Saved as` are reasserted on repeated save. Host-handled
input paths that do not forward an apply (pending prefixes, prompts/overlays,
special views, Dir keys, local commands, save conflict prompts) acknowledge
the stale service echo host-side (`host_echo_clear context=service|core
source=input reason=stale cleared=1`; service echo hidden until fresh
feedback) without issuing a rejected read-only apply, and core mode clears the
C slice echo directly. Pending prefix display, prompts/confirm dialogs and
overlay text editors remain visible/editable; only transient echo/shrug state
clears, while the Messages log retains every `host_say`/`host_yell` entry with
redaction. Covered by `tests/179-clear-on-input.sh` (service/core, script/
rawkey Wayland input, save/core echo, pending, prompt/overlay, special view,
Dir, PPM hot-clear, history, redaction) and updated `092-modind-cg.sh` status
transitions; `101-messages.sh` keeps the 2s hot timeout/history baselines.

`messages` (command, `C-h s` global shortcut, or script hooks) opens/focuses
the persistent service `messages` builtin record rendered host-side in the
active pane (other built-ins stay live in the ring). It shows chronological `HH:MM  S|Y  text` rows
(red yell/primary say, `(no messages)` when empty) in the fixed status layout
with `Messages: N messages` status; local keys scroll/jump/page (`j`/`k`,
`n`/`p`/arrows/`C-n`/`C-p`, `C-v`/`A-v`/Page keys/Space/Backspace, `Home`/`End`/
`A-<`/`A->`), `g` refreshes to newest, `q`/`C-x C-b` bury, and `Escape`/`C-g`
close (normal `close-buffer` for the record); wheel/axis/pointer and
scrollbar/hscroll paths are safe. Splitting duplicates the same builtin view
ID into both panes with independent pane scroll; bury/switch keeps the record
live and another split pane can keep showing it; global `C-x`/`C-h`/`C-c`
routing still works. Additive
logs: `messages_open`, `messages_status`, `messages_item`, `messages_scroll`,
`messages_refresh`, `messages_close` (counts/indices/safe text only).

Direct `code` is per-directory: it resolves the active buffer's canonical cwd
and focuses the Code view whose `current_dir` matches (`op=focus`). When no
Code view exists and the service offers `code-containers`, it opens the
`code-new` prompt first so a fresh Code buffer shows the mount checklist like
Bred (`code-mounts` fetch, selected mounts + `work:"."` on submit); its
entered text is the fresh Code buffer's **initial prompt** (Bred behavior):
submit creates the session with a bounded single-line Bred `shortTitle`
(first non-empty line, collapsed whitespace, <=80 runes / bounded bytes, no
control chars), immediately sends the full multiline prompt via
`code-prompt` (logging `host_code_initial_prompt action=send ... text_bytes=...
source=prompt`), and does not reopen an empty prompt; static/non-container
services create directly with explicit `work` (`code-session
action:create agent:planner`, default title, no prompt). `new code session` (`N` in an existing Code or Dir buffer)
always opens the code-new prompt to start an additional session in the
active buffer's directory even when this directory already has a Code view;
lowercase `n` stays `dir next` in Dir and never opens `code-new`, and the
command is offered only in Code/Dir buffers. New Code Session also submits its entered text as the
new session's initial `code-prompt` (no empty prompt reopen); script `code-new <title>` stays
title-only. Tests 201 covers per-directory fresh prompt/create and focus A/B;
`tests/129-code-mounts.sh` covers the fresh `code` command opening the
container mount checklist and submitting its text as the initial prompt;
`tests/215-fresh-code-initial-prompt.sh` covers fresh prompt and `new code
session` shortTitle/full multiline prompt delivery/no reopened prompt.
Non-conflict service failures on `host_send_window_request`, focus/session and
attention paths, and apply paths surface through Yell using the new borrowed
`service_client_last_error`; benign `conflict` retries never yell. A failed
`code` create/focus yells the sanitized error code/message and leaves the
existing pane/view intact (no blank buffer).

Area/window tabs are removed entirely (todo 157, owner decision 2026-12-25;
companion logic 156 single-area canonical decision). There is no area tab bar,
tab hit-testing, tab commands/keys, tab save icon, or hidden/tabless bar state
in the host: panes always start at `y=0` with full rows and the top pane
modeline starts at `content_top`. The service-client still parses legacy
`layout.tabs`/`active_tab`/`active_tab_index`/`tab_bar_hidden` snapshots
tolerantly (ignored for UI/commands/geometry) and normalizes legacy visible
bar panes (`y=1`, rows-1) to full-height no-tab geometry so old restore files
render single-area without a bar or crash. The host sends no `op=tab` requests
(add/select/next/prev/close); old keys `C-t`, `A-1..A-9`, `C-x C-p` are unbound
safe no-ops, describe-key reports them unbound, and command lists omit `add
tab`/`close tab`/`next tab`/`previous tab`/`switch to tab 1..9`. Buffer
switching uses the shared MRU ring (`C-x b` Switch to Buffer, `buffers`/`C-x
A-b`, `C-x C-b` bury, `C-x k` close buffer). Observed logs no longer include
`host_tab_bar`, `host_tab_action`, `host_dir_tab`, `tab_icon`, `tabs=`,
`active_tab_index`, or `tab_bar_hidden`; `host_runline`/`host_prompt_result`
log `active_view` only. Tests `tests/106-add-tab.sh`,
`tests/149-tab-bar-zero.sh`, `tests/152-tabbar-emph.sh`, and
`tests/159-tabless-live-startup.sh` were removed as obsolete; the focused
`tests/193-no-tab-host.sh` covers no-tab geometry/commands/keys/hit/cursor/
ring/splits/describe-key/PPM across legacy/windowed/narrow, and `tests/080`,
`060`, `073`, `081`, `084`, `092`, `095`, `119`, `121`, `139`, `142`, `146`,
`161`, `166`, `167`, `171`, `185`, `187`, `test-keys.sh`, `test-buffer-keys.sh`
and `test-shell-compile.sh` were updated to no-tab assertions.

The exact status/log string stays `¯\_(ツ)_/¯` (UTF-8), but hosts whose
installed fonts lack Katakana (DejaVu Sans Mono, minimal containers) previously
shaped U+30C4 ツ to HarfBuzz/FreeType `.notdef` and drew a tofu box, making the
shrug look like `¯\_(□)_/¯`. Text runs now detect a missing glyph
(HarfBuzz glyph id 0 or FreeType `FT_Get_Char_Index(cp)==0`) and draw a
self-contained scalable vector fallback for ツ in the renderer
(`draw_text_run_ex` and the scaled prompt renderer): two short down-left top
strokes plus a long curved down-left sweep, anti-aliased in the 2-cell wide
glyph box with the foreground colour, clipping and ink counting, and a
consistent 2-cell advance matching `display_width_segment`. It logs
`info glyph_fallback cp=U+30C4 source=builtin_tsu` once. Normal `¯`, `_`, `/`
glyphs are unaffected. `test-headless.sh` checks `core-shrug.ppm`'s status bar:
the ツ cell has non-tofu face ink with two separated top strokes and lower-left
diagonal ink, while the surrounding status glyphs still render and the
`host_status`/`host_shrug` strings remain exact.

## Missing-glyph emoji font fallback

Text runs whose codepoint is absent from the primary face (HarfBuzz `.notdef`
or `FT_Get_Char_Index(cp)==0`, other than the built-in ツ vector fallback) now
resolve a fallback face lazily through fontconfig instead of drawing a tofu
square. Emoji families (`Noto Color Emoji`, `Apple Color Emoji`,
`Segoe UI Emoji`, `Twemoji Mozilla`, `EmojiOne Color`, `Noto Emoji`) are tried
first, then the charset-sorted font list; results are cached per codepoint and
loaded faces are remembered. The default direct DejaVu Sans Mono fast path
still skips fontconfig at startup; configuration is only loaded the first time
a missing glyph is actually rendered. Loaded faces log
`info font_fallback index=<n> color=<0|1> path=<file>`.

Color bitmap faces (`FT_HAS_COLOR`, CBDT/sbix BGRA) select the nearest bitmap
strike, area-average the premultiplied BGRA bitmap down to the logical cell box
(width = 2 cells for wide emoji, regular cell box in modelines and `scale` in
large prompt text), cache it separately from alpha masks, and composite it with its
own colors (`host_glyph_get_color` / `host_blit_color_glyph`). Monochrome symbol
fallback faces (for example DejaVu Sans in minimal containers) render through
the existing alpha glyph cache tinted with the text/span color. Zero-width
markers (variation selectors/ZWJ/combining marks) missing from the primary are
skipped instead of becoming tofu; fallback draws use the same clipping and ink
accounting as normal glyphs so PPM/ink checks and partial redraws stay valid.
`tests/209-emoji-fallback.sh` covers lazy fallback logging and distinct non-empty
wide emoji ink cells in core rendering; `host_unit_tests.c` checks
premultiplied BGRA compositing and transparent-pixel handling.

## Native close buffer (`C-x k`) parity

Intentional keymap change: `C-x k` now runs Electron Bred's `close buffer`
instead of the removed `close tab`. `close buffer` is a host `HostCommand`
registered for service windows on focused editable and Dir surfaces (`A-x`,
profile bindings, describe-key `C-h k C-x k`, `command run close buffer`, and
the script hooks all dispatch through it), with key `C-x k`. Area/window tabs
and their commands/keys (`add tab`, `close tab`, `next tab`, `previous tab`,
`switch to tab N`, `C-t`, `A-1..A-9`, `C-x C-p`) were removed entirely (todo
157); running `C-x k` on a non-closable Code/output surface is a structured
`context_mismatch` no-op with no request.

Service op `close-buffer` (edit/command role, additive; documented in
`logic-go/PROTOCOL.md`) targets `view`/`session`/`path`/`dir` or the focused
view. For an editable target it removes the editable buffer from
`core.Buffers`, removes every editable view record for that buffer from
`views`/indexes, pane layouts/history, area-tab placement, focus and the MRU ring;
for a Dir listing target it removes its view record from `views`/`byID`/
`byDirPath`, watcher state, pane layouts/history, area-tab placement, focus and the MRU
ring without touching document buffers/filesystem. Both publish a normal
snapshot with `seq++`. Remaining buffers keep their ids/text/undo/point/
modified; split panes/multiple views of the same buffer are all repaired.
Empty panes take a deterministic live fallback view, or a fresh blank
`*scratch*` editable buffer/view when no live view remains (Electron boot
buffer intent). Unknown/stale view ids return `view_not_found`, conflict
returns `conflict`, non-closable Code/output/special views return
`unsupported_view_kind` with `no_mutation:true`, and read-only roles return
`capability_denied`; all structured errors leave state/`seq` unchanged.
Restore-save/state contain no closed refs and the restored layout validates.
Window-origin `close-buffer` requests (`source`/`actor:"window"`, used by
`C-x k` and the modeline close-x) detach and finalize container-backed Code
views immediately and run the supervisor `stop` in the background, returning
`container_stop:"async"`/`container_stop_pending:true` (and `container_stopped:false`)
so Docker teardown never blocks the UI or serialized service loop. Direct
non-window `close-buffer` requests keep the synchronous stop preflight and
structured `supervisor_error` no-mutation contract. Non-Dir `close-buffer`
also bypasses a pending large-Dir async read queue (only closing the pending
Dir listing itself waits for the read to settle).

Host prompts and built-in pane views are buffers too for `C-x k`:
`close buffer` on a host prompt/overlay (A-x execute, pickers, file prompts,
y/n confirms) dismisses it with the normal prompt cancel logs, and on a
service-backed builtin view (About/Options/Man/Buffers/Describe/Describe Cmd/
Messages/VC) logs `host_close_buffer ... view=special ...` and performs normal
service `close-buffer` semantics on that view record (core/no-service still
closes the host-local special UI without requests).

Host dirty prompt: `close buffer` resolves the active editable or Dir entry;
Dir buffers and clean/scratch (`*...`/unnamed) editable buffers close
directly. File-backed modified buffers open the existing inline y/n confirm
kind `close-buffer` via `host_close_buffer_prompt_open`, which resets any
quit-guard prompt/message/list/restart/source/keyseq state first and stores
only the active target/view in `host_prompt_view`; the prompt carries message
`Save buffer before closing?` (bounded/redacted target in prompt/logs, no
legends; lowercase emphasized `yes`/`no`) and close-buffer never renders the
quit list (`host_prompt_dialog_list` is logged only for `quit-unsaved`).
`y`/`Enter` saves that active
target via the existing save path and sends `close-buffer` only when the save
response succeeds; `n` discards and closes without saving; Esc/`C-g` cancels
with no request/mutation. A save failure (for example a read-only file) keeps
the buffer open and dirty with a yellow `host_yell` message and no close
request. Read-only-role close attempts are structured `capability_denied`
service errors (no mutation). Additive bounded/redacted logs:
`host_close_buffer` (`phase=prompt|save|close`, source, action, choice,
view/path, ok/response_ok/code, focus/pane/seq, no_mutation) plus existing
`host_prompt`/`host_prompt_result`/`host_prompt_dialog*` evidence. `README`
and `test-headless.sh` cover clean/split/multi-view close, buffers ring
(`C-x b`/`C-x A-b`/bury), dirty y/n/Esc/save-failure/
read-only discard, scratch direct, key metadata/describe-key/A-x, PPM/ink and
capability-token non-leak; `tests/174-cancelled-quit-close-buffer.sh` covers
state isolation after cancelled quit/restart guards (including pointer
cancel/no/yes and prompt-active `C-x k`).

## Native y/n inline confirmation prompt

Host y/n confirmations (`dir-delete-confirm`, `save-as-overwrite`,
`save-overwrite`, `revert-buffer`, `close-buffer` and `quit-unsaved`)
render like Electron Bred: there are zero popups/centered
modal boxes. The prompt is an inline band inside the active pane at the top of
its content area (immediately below the pane top modeline/Dir header chrome; no area tab bar), spanning the pane width with
Trich-like padding (`16px` logical, reduced on narrow panes), theme-aware
background fill (`background`) and a 2px bottom accent border
(`prompt_border`), with no box frame on the top/sides. The pane's buffer/page
content is shifted down by the prompt's row height (`HOST_CONFIRM_INLINE_ROWS`
= 2 rows, clamped in tiny panes), so the prompt appears at the top of the pane
and the buffer starts below it. The confirmation message (`Delete "<path>"?`,
`Overwrite "<path>"?`, `File has changed on disk. Overwrite?`,
`Discard unsaved changes in "<path>"?`,
`Save buffer before closing?`) is drawn at `HOST_CONFIRM_MSG_SCALE` (1.2x the
buffer font, halfway between the 1x base and the previous 1.4x prompt and
matching the button text scale) with faux-bold stamping, first at the left padding, and the lowercase
`yes`, `no`, and `cancel` buttons are placed immediately after the bounded
message text on the same row, left-to-right with a small logical gap, like
Electron Bred's `.trich-confirm-w` flex row rather than buttons pinned to the
pane's right edge. The message is single-line and bounded with `...`
truncation inside the band when it exceeds the remaining row width (paths are
bounded and sanitized); the logged `message_w` is the actual bounded text
width, so the first button starts directly after the message plus gap. Narrow
panes reserve a small message column and proportionally shrink button
widths/tighten inter-button gaps when needed so all three choices stay inside
the padded band, remain reachable/clickable, and never overlap the message.
Message line height (`message_line_h`) tracks the message font scale (clamped
to at least the buffer line height) and aligns its baseline with the buttons
inside the band.

For the `quit-unsaved` list, the message-and-buttons row stays at the
top of the band and the saved-path list follows on its own lines below it
(Trich's `under` placement), viewport-clamped with the same list-count/log
evidence as before. Other y/n confirms (including `close-buffer`) render no
list even after a cancelled quit guard; their prompt state is isolated and
`host_prompt_dialog_list` is emitted only for active quit kinds.
`close-buffer` always uses the single-row `Save buffer before closing?`
dialog (no list row); cancelling a quit prompt clears quit-guard prompt state
so the next close confirm cannot inherit quit message/list/restart metadata.

Choices are lowercase `yes`, `no`, and `cancel` (matching Trich's three-button
confirm); the first letter (`y`/`n`/`c`) is drawn in the emph color and the
remainder in normal text color. There is no `y Yes` / `n No` label and no
extra hint line (`Enter confirm`, `Esc cancel`, etc.) — the emphasized letter
is the only keyboard hint. The selected choice uses `overlay_selected_bg` plus
a thicker accent border; pointer hover gives the hovered unselected choice
`prompt_bg`; dark/light colors come from the active palette so the prompt
follows `--theme`/theme commands.

Prompt semantics are preserved: `y`/`Y` confirms, `n`/`N` chooses No (discard
for close-buffer/quit-unsaved, cancel for other confirms), `c`/`C` cancels
without a choice, `Escape`/`C-g` cancels, and `Enter`/`Return` activates the
highlighted choice (Yes by default, matching the old Enter-submits behavior).
`Left`/`C-b` and `Right`/`C-f` move backward/forward through Yes/No/Cancel
with wrap, and `Tab`/`Shift-Tab` cycle forward/backward through all three;
selection changes redraw only the prompt and never send a request until
confirmation. Pointer support shares one geometry/hit-test function between
drawing, hover and click: moving/entering the pointer over a choice logs hover
and changes the cursor to `pointer`, clicking Yes submits through the existing
prompt submit path, clicking No/ Cancel follows the existing No/cancel
semantics, and clicks outside the choices are absorbed by the prompt (no
underlying view/point change). The existing top status line and
`host_prompt`/`host_prompt_result` logs remain unchanged for compatibility.

Additive logs for verification (safe geometry/flags only, no prompt text or
secrets): `info host_prompt_dialog active=1 kind=... theme=... inline=1
pane_x=... pane_y=... pane_w=... pane_h=... prompt_x=... prompt_y=...
prompt_w=... prompt_h=... content_y=... content_shift=... box_x=...
box_y=... box_w=... box_h=... pad_x=... pad_y=... message_x=...
message_y=... message_w=... message_h=... message_lines=...
message_line_h=... message_font_px=... message_scale=1.2 bold=1
truncated=... selected=yes|no|cancel selection=0|1|2 hover=yes|no|cancel|none
yes_x=... yes_y=... yes_w=... yes_h=... no_x=... no_y=... no_w=...
no_h=... cancel_x=... cancel_y=... cancel_w=... cancel_h=...
btn_font_px=... key_hints=y/n/c source=render` (emitted when the prompt's
geometry/selection/hover/theme changes; `inline=1`, `pane_*` and `prompt_*`
are the active-pane content origin and inline band, `content_y` is the shifted
buffer start and `content_shift` the shift in pixels; `message_x`/`message_y`
are the left-aligned message origin, `message_w` is the actual bounded text
width before the button gap, `message_font_px` matches the 1.2x message/button
scale (`btn_font_px`), and `yes_x`/`no_x`/`cancel_x` follow the message
left-to-right; `box_*` aliases the band bounds for older consumers and
`key_hints=y/n/c` means the emphasized first letters only), plus
`host_prompt_dialog_select` (keyboard choice change),
`host_prompt_dialog_hover` (pointer/probe hover) and
`host_prompt_dialog_click`/`host_prompt_dialog_action` (pointer/key/text
submit/cancel evidence). `test-headless.sh` section 21 covers the Dir delete
prompt inline pane-top placement/shifted buffer, non-centered/non-modal
bounds, padding/bottom accent, buttons adjacent left-to-right after the
left-aligned message (not right-edge pinned), 1.2x message font
metrics and ink bounds, small-window/long-path bounded truncation and button
containment, lowercase emphasized `yes`/`no`/`cancel` ink, selected choice
fill pixels, hover highlight, gap click absorbed as `hit=none`, `Right`/`Left`/
`Tab`/`Enter`/`Escape`/`C-g`/`y`/`n`/`c` semantics, pointer hover/click + hand
cursor, dark and light palette PPM probes, token non-leak, and deleting vs
preserving files on confirm/cancel.

## Prominent editable prompt panel above the buffer

Editable window prompts (at minimum `compile`, `shell`, `open-file`,
`open-dir`, `save-as`, `dir-create`/`dir-mkdir`, `dir-filter`, `dir-chmod`,
`dir-link`, `code-prompt`, `code-steer`, `code-new`, `top-filter`,
`man-query`, `man-section`, `search-query`, `search-path`, `vc-log-search`) render as a
prominent multi-line Bred `Prompt.ask`-style panel docked at the top of the
active pane, starting at the pane top in place of its modeline/Dir header row
(no blank modeline row above the prompt text), instead of as a single-line
top-bar prompt. The panel is inset symmetrically 1 logical px inside the pane
edges (left/right header, input field and input text share matching insets) and
reserves rows inside that pane only (split siblings keep their own content
position):

- **Header row**: a native vector/icon-font glyph (compile uses the
  `compile` gear glyph with the procedural shell-chevron fallback; shell
  `shell`; file/Dir/Code kinds use text/Dir/robot/fallback icons) followed by
  clean visible title text, e.g. `Compile Command in <dir>` /
  `Shell Command in <dir>` using the active buffer's current directory,
  `Open file`, `Open directory`, `Save as`, `Filter directory`, `Code Prompt`,
  `New Code Session`, etc. No `Host prompt [kind]:` diagnostic prefix is
  drawn. Top-anchored prompt headers use the same padded modeline strip height
  and regular-size text baseline as the pane modeline, leaving clear space
  below the focused-pane top chrome and above/below the prompt title.
- **Code prompt model/enter meta**: `code-prompt`/`code-steer` panel
  headers show the model that will be used right-aligned with Bred's `↵`
  enter glyph (`code_prompt_meta kind=... model="..." enter=1` log). New Code
  Session's in-pane prompt likewise shows its model + `↵` on the top row
  (`code_new_prompt_meta`); its modeline title is the target directory with
  the robot/agent icon and agent-picker / thinking-cycle controls on the right.
  The `↵` enter glyph is a click target with a hand/pointer hover cursor in
  both panels; clicking it submits the prompt/steer or New Code Session draft
  (`prompt_pointer kind=... action=activate ... reason=enter`). The model label
  is also a hand/pointer click target (`reason=model`): it opens the
  provider→model→variant picker for that Code session or draft. A regular
  Code prompt/steer is restored with its text/cursor after the picker submits
  or cancels; a New Code Session draft updates its stored
  agent/thinking/model state and create request carries the selected
  provider/model/variant. Command `set code model` works in New Code Session
  drafts as well as Code sessions.
- **Padded input row**: the text field is inset inside the pane-width panel
  with Bred-style outer padding (6 logical px horizontal each side, 2 logical
  px vertical inside the input row; narrow panes collapse horizontal padding
  rather than crush the field), so panel background remains visible around
  the own palette fill (`prompt_bg`, distinct from the `background`
  panel/buffer and `status_bg` header; modern-light derives a distinct input
  fill when its `prompt_bg` equals `status_bg`) with no input border — the
  fill alone marks the text entry (Bred-style); the panel has a single
  `prompt_border` line along the edge next to buffer content (bottom for
  top-anchored panels, top for the bottom-anchored Code prompt/steer panels
  like Bred `.code-prompt-w`) and no header divider.
  Prompt text is clipped to the field, selection/mark background
  (`selection_bg`), and an editor-like 2px `cursor` bar at the exact
  `host_prompt_cursor` display column; when empty, an optional ghost placeholder
  (Open-file at-point path or newest Code prompt history) draws from the input
  left edge in `text_dim` and is clipped to the field. Long input
  scrolls horizontally to keep the cursor visible in `input_cols` (Home/End/
  arrow/mid-text insert all track); multiline prompts apply the same
  `scroll_col` offset to every visible input line so the whole prompt buffer
  scrolls together, and pointer clicks map through the clicked row and shared
  offset. UTF-8/wide/combining widths use the same display metric as editor
  cursor placement.
- **Optional under area**: `open-file`/`open-dir` suggestions and bounded
  recents render below the input; `code-new` mounts render the existing
  `Mounts (selected/count)  title|mounts [truncated]` header (with the
  `code_mounts_render`/`host_ui_text kind=code-mounts` evidence) plus bounded
  scrollable mount rows. Under rows expand the panel and shift the buffer
  further, clamped so at least one buffer row stays visible (a one-row tiny
  pane clamps to a one-row input panel skipping the header). Header, input
  and under rows are clipped to the owning pane/window at narrow/tiny/
  scale=2/zoomed/windowed/hidden-tab layouts; all theme palettes (dark/light/
  modern-dark/modern-light) use the active palette tokens.

The owning pane's content starts immediately below the panel: a top panel's
total row count includes the modeline row it replaces, so `content_shift` is
`(panel_rows - 1) * line_h` and `content_rows` loses that many content-grid
rows, across editable/Dir/processes/Markdown/Code/output draws and the
matching pointer/hit/scrollbar geometry; services' pane rect/viewport rows are
unchanged (host-side shift only). While
a panel prompt is active, the visible top status bar falls back to normal
status/echo rather than duplicating the prompt text (no visible
`Host prompt [kind]` prefix), while the existing log-safe `host_status`
diagnostic line and prompt palette bar are preserved for compatibility.
Pointer clicks inside the input move `host_prompt_cursor` to the clicked
display column; clicks on under suggestion/mount rows run the existing
completion/descend/open/toggle actions; header/blank/outside clicks are
absorbed (underlying pane/edit/selection is not hit) and hover reports
`text` over the input, `pointer` over clickable under rows, and `default`
elsewhere. Existing picker-only overlays (`execute`, `describe-command`,
`goto-picker`, workspace-symbol/references/session/attention,
`open-recent`), y/n inline confirms and the goto-line inline band keep their
dedicated paths and compose cleanly (they are never rendered as the panel;
cancelling one restores the baseline frame and leaves their shift/priority
intact). Prompt editing keys/history/recents/completion/clipboard/paste/
submit/cancel/redaction and `compile`/`shell` history separation are
unchanged. The Code agent prompt/steer panels (`code-prompt`/`code-steer`)
follow the Code content bottom like Bred `.code-prompt-w` after `.code-w`:
when the transcript fits in the pane, the panel sits directly below the last
content row (including the Code under-bar status row) with the leftover pane
area below it; when the transcript scrolls, the panel stays anchored to the
bottom of the pane while content scrolls above it. Content stays top-aligned
and loses the reserved panel rows; the pane's vertical/horizontal scrollbar
geometry, track/arrows/thumb travel and pointer hit-testing/drag use that same
reserved content bottom/rows, so the bar ends above the prompt panel, its
bottom arrow stays visible, clicks in the prompt strip reach the prompt, and
scrollbar chrome claims clicks before outside-panel absorption. Every other
panel prompt keeps the existing top-of-pane placement.
`tests/246-code-prompt-inset.sh` and `tests/286-code-prompt-scrollbar.sh`
cover the reserved viewport, bar geometry/arrows, hit/max mapping and
multiline growth/close restore.

Additive safe render/pointer logs (no prompt/secret text; bounded relative
title/paths follow existing log policy): `info host_prompt_panel active=1
kind=<kind> theme=<theme> scale=<n> pane=<pane> x=... y=... w=... h=...
header_row=... input_row=... header_rows=... input_rows=... under_rows=...
header_y=... input_y=... under_y=... content_y=... content_shift=...
content_rows=... font_px=... cursor=<byte> cursor_col=... scroll_col=...
input_cols=... cursor_x=... input_x=... input_w=... under_kind=...
under_count=... under_visible=... under_selected=... under_top=...
anchor=top|pane|content anchor_rows=... icon=<name>
title="<clean title>" source=render` (emitted when geometry/
cursor/under state/title changes), plus `host_ui_text kind=prompt-panel` and
`info prompt_pointer kind=<kind> action=cursor|activate|noop source=pointer
row=... index=<byte|row-index> count=... reason=input|row|recent|empty|
header|blank|mounts_header|outside|... col=... scroll_col=...` for input
cursor placement (the existing `prompt_pointer` row/index/count fields stay
for suggestions/mounts). `tests/167-prompt-panel.sh` covers the compile
panel geometry/title/icon/input fill/cursor/horizontal scroll/content shift/
PPM, submit/history/paste/cancel and compile-vs-shell history, open-file under
suggestions, other editable kinds, pointer probes/clicks/outside absorption,
dark/light/modern/windowed/narrow/tiny/split/hidden-tab/scale=2 PPM parity,
y/n/goto-line compose and redraw/token non-leak; `tests/115-overlay-clicks.sh`
updated its open-file/open-dir suggestion clicks to the panel under-row
geometry, and `tests/129-code-mounts.sh` covers the panel-mounted mounts
under-list/render logs and scale2 PPM.

Visible status/header/overlay text stays concise and human-readable: titles,
queries, filters, paths, meaningful `path:line:col` results and state words
(e.g. `Execute: pane`, `Search files: query  in ~/work  (no matches)`, `Buffers`,
`Options`, `Sessions`, `Code Overview`, `Help: Buffer  name`, `Man: page(1)
lines 1-20 of 40`) replace raw `key=value` telemetry counters, leading row
ordinals and parenthetical key legends such as `(Up/Down select, Enter open,
Esc cancel)` in Buffers, Switch to Buffer, Options, Help: Buffer, search
results, execute, man, Code Overview, session picker, file prompts or
confirmation prompts; essential prompt labels and emphasized shortcut letters
remain. Todo 104 also removes the remaining visible key-hint/legend sites:
the VC second footer row (`n/p hunk ...` / `footer_keys` hit region), goto/
workspace-symbol/references overlay `(..., Enter open, Esc/C-g cancel)`
legends, the Code-new mount checklist `Tab/Space/Enter/Esc` header legend and
Code agent/model picker `(..., Enter select, Esc/C-g cancel)` legend, Assist
pending-row parenthetical key hints and `Keys:` cheat-sheet row, the About
`Options buffer (A-x options)` legend, and the processes detail footer
`Up/Down/Page scroll - d/Escape close` line. Key bindings/input behavior are
unchanged and remain discoverable via `describe-key`/A-x/command docs.
Additive clean render-time evidence `info host_ui_text kind=... text="..."`
records the concise visible overlay headers, VC footer summary, and Assist
state labels once per distinct text so tests can assert removed hints stay
gone. Full counts, selection indices, filters, modes and states stay in the
additive logs/evidence, and PPM/test assertions were updated intentionally for
the clean display; the focused clean A-x/list regression section checks the
visible status evidence and rendered frames.


## Pane edges (`top of pane` / `bottom of pane`, `A-,` / `A-.`)

Electron Bred parity: `top of pane` (`A-,`) and `bottom of pane` (`A-.`)
move the point to the first or last **visible** line of the focused pane
without changing the scroll position. Both are command-table entries
(`contexts=service,core`, `HOST_SURF_ALL`, modes `global`), so `A-x`
execute/filter, `describe-key`, profile bindings and `command run` find them
on every surface; `A-<`/`A->` remain buffer start/end and existing buffer edge
keys are unchanged. Display/view ("div") buffers bind `Home`/`A-<` to
`buffer start` and `End`/`A->` to `buffer end` throughout, and also bind
`A-,`/`A-.` to `top of pane`/`bottom of pane`: cursor/list views (VC log,
top, Options, Buffers, Search, Attention, Code Sessions, Cuts, Docker
containers, Compare, Dir) move selection/cursor to the first/last **visible**
row/line without changing the viewport; scroll-only display/view buffers
(Man, Markdown, About, Describe*, Messages, Samples, Test Buf, ASCII,
Calendar, Describe Key/Bindings, Docker details) accept the keys/commands as
structured `host_pane_edge ... display=1 result=noop reason=no_cursor` no-ops;
Code and read-only output keep their safe no-op/point-edge handling.

- **Key path**: `format_alt_token` maps XKB `comma`/`KP_Separator` to `A-,`
  and `period`/`KP_Decimal` to `A-.`; `host_apply_key_seq` routes `A-,`/`A-,`
  and `A-.`/`A-.` through the command table by name (`source=key`). Scripts
  accept `key A-,`/`key A-.`, `--send-key 'A-,'`/`'A-.'`, and the
  `top-of-pane`/`bottom-of-pane` script hooks; raw XKB key events (Linux evdev
  keycodes 51/52 with Alt/Held Mod1, including separate modifier press/release
  events) generate the same tokens.
- **Service editable views (legacy and `--windowed-view`)**: the active pane's
  `first_line`/`scroll_y` and visible content rows (after the pane top header
  row and inline prompt/confirm shift, no area tab bar, via
  `host_pane_visible_rows`) determine the target:
  top = `first_line`; bottom = `first_line + rows - 1`, clamped to
  `lines - 1`. Empty/short/single-line files clamp to line 0 / the last line;
  wide/UTF-8 lines use byte offset of the target line start. The offset is
  computed from the full document text when present, otherwise via bounded
  windowed line-start helpers (and the read-only `view-point` fallback only
  when no offset is available), so `--windowed-view` does not require a
  full-document buffer. The host sends `set-point` to that line start and
  suppresses cursor reveal (`Host.suppress_cursor_reveal`) so scroll stays
  equal; selection/mark state follows normal `set-point` motion. Output
  editable views follow the same point-edge action; Code and display-only
  surfaces are structured no-ops with no request, state mutation or `seq`
  bump; read-only roles are rejected by the service (`capability_denied`)
  with no mutation or `seq` bump.
- **Service Dir listings (legacy and `--windowed-view`)**: when the focused
  pane is a Dir listing, the visible body rows come from the renderer's pane
  geometry (`host_pane_render_rows`, already excluding the pinned path header
  and clipped to the pane) minus any inline prompt/confirm shift and pane/status
  clipping; a pane with no visible listing row (tiny one-row pane) is a safe
  no-op. Target indices are global service row indices: top =
  `clamp(first_line, 0, entries-1)`; bottom =
  `min(first_line + rows - 1, entries-1)`. The host sends the existing service
  `dir` request `{"action":"select","index":<target>,"view":"<id>"}` for the
  focused Dir view, which keeps `first_line`/scroll unchanged because the
  target is already visible (windowed listings align
  `entries_window`/`entries_start` with the visible window). Marks, sort,
  filter, history, pinned header rendering and inactive split panes are
  preserved; empty listings and filter-no-match listings log a no-op with no
  request or `seq` bump; HOME and sample Dir views resolve through their
  ordinary absolute paths. Read-only roles reach the service and are rejected with
  `capability_denied`, no mutation or `seq` bump. No `logic-go` production
  change is needed because existing `dir select` suffices.
- **Core standalone**: uses `h->scroll_top`/`h->vis_rows` and slice
  `line_bounds`, sends `set-point`, and restores `scroll_top`/`scroll_left`
  afterward so the viewport does not scroll. With no core buffer it is a
  `not_editable` no-op.
- **Go canonical slice core (`logic-go`)**: the canonical core has no
  viewport/scroll state, so `A-,`/`A-,`/`A-.`/`A-.` and the `top of pane` /
  `bottom of pane` commands are safe no-ops that still set the command name
  and never move point or mutate the buffer/trace. In host+core use the host
  resolves the visible edge from pane scroll state and sends `set-point`.
- **Additive logs**: editable/core paths log
  `info host_pane_edge action=top|bottom key=<A-,|A-.>
  source=key|direct|script|prompt context=service|core mode=... editable=1
  line=... target_line=... rows=... lines=... first_line=... first_line_after=...
  scroll_x=... scroll_x_after=... point_offset=... target_offset=... moved=...
  response_ok=... result=ok|error`; no-op paths log
  `reason=not_editable|point_unavailable no_mutation=1`. Focused Dir paths log
  `mode=dir editable=0 index=... target_index=... entries=... empty=0|1
  line=... target_line=... rows=... visible_start=... visible_end=...
  window_start=... window_rows=... first_line=... first_line_after=...
  scroll_x=... scroll_x_after=... moved=... response_ok=... code=...
  result=ok|error`; empty/no-row no-ops add
  `reason=empty|no_visible_rows no_mutation=1`. The standard
  `host_command kind=execute` entry records source/result. Tests:
  `tests/107-pane-edges.sh` (legacy/windowed mid-file scroll, `A-,`/`A-.`,
  `A-<`/`A->`, command table/`describe-key`/profile/script hooks/rawkey,
  empty/short/single/empty-line/wide clamps, Dir visible-row edges, Code/read-only
  no-ops, core standalone keys/commands with scroll preserved, PPM ink/logs/token
  non-leak), `tests/182-dir-pane-edges.sh` (Dir dispatch/scroll/marks/header,
  long names, bounds/empty/filter/sort/aliases/prompt precedence, split pane
  focus isolation, tiny pane no-op, read-only capability denial, legacy +
  windowed, PPM/log/token/path non-leak), the live xkb editable + Dir pane-edge
  section in `test-keys.sh`, and `logic-go/pane_edge_test.go`.

## Renderer hot path (todo 010)

The daily host build defaults to `-O1` (host and slice modules) while keeping
per-module incremental rebuilds within the D12 build-loop budget. Rendering
uses bounded per-window caches: rasterized FreeType glyph alpha masks keyed by
font size + glyph id (16 MiB cap, 4096 entries, cleared on zoom/font/scale
`shape_text`), expanded display lines + source-byte cluster maps (4 MiB cap,
2048 entries), and HarfBuzz shaped glyph runs (16 MiB cap, 4096 entries); colors
are applied at blit time and cached covers are pixel-identical to direct
FreeType blits.

Service view updates whose visible active-pane rows/status/chrome did not
change are dropped before redraw (inactive Dir/Code/watcher publishes). Visible
updates diff per-row scene keys and redraw only dirty full-width row bands into
a persistent canvas backbuffer, copy those bands into both rotating shm buffers
(so either double-buffer attach is complete), and issue partial
`wl_surface_damage_buffer` rects; ink/bbox counters are maintained per scanline
and recomputed to full-frame values. Resize, zoom/font/scale, theme switches,
initial frames, and modal prompts/overlays/special views use full redraw.
Logs stay additive/stable (`info redraw ... full=N bands=N`). `tests/113-
render-hotpath.sh` verifies partial-vs-full step PPM byte parity, full-frame ink
parity, and `--quiet-log` pixel parity/log suppression; `tests/122-frame-
pacing.sh` extends partial-vs-full PPM parity to pipelined event-loop frames.

## Prompt overlay/picker pointer clicks and Man links

Rendered prompt overlays, prominent editable panels and pickers now share the
host pointer path with execute/yes-no/Code rows: clicking a row activates
through the existing keyboard/script submit helpers and consumes every click
while the overlay/panel is active (header, blank, empty/no-match, recent and
outside-overlay/panel clicks are bounded no-ops and never reach underlying
pane/edit/Dir/set-point handling). Input-row clicks in the prominent editable
prompt panel (see above) instead position `host_prompt_cursor` at the clicked
display column and log `prompt_pointer action=cursor`; suggestion/mount-row
clicks keep the row logs below relative to the panel under rows. Search
results select then open the exact match via `host_search_open_selected`
with `source=pointer`; session picker resolves the clicked session id through
the normal `focus` submit path; attention buffer focuses the clicked row via
the normal one-shot attention submit; open-recent sets the clicked row and
submits; open-file/open-dir suggestion clicks validate `selected_rel`, update
the prompt text to the completion candidate, descend directory rows like Enter
and open files/directories through the existing path submit (path-attempt
normalization, hidden/backup filters, symlink entries and empty-list behavior
stay unchanged). The
hand cursor is shown over clickable overlay rows and default over headers/blank
space. Additive log:
`info prompt_pointer kind=<kind> action=activate|noop source=pointer row=...
index=... count=... reason=header|blank|outside|empty|no_match|pending|recent|row`
(no prompt text, search hit text or paths beyond existing bounded completion
logs).

Man page pointer links mirror `host_man_draw_pane` geometry (pane/full-window
rect, header/body rows, scroll offset, clip and display-cell columns):
clicking an inline `ServiceManLink.line`/`text` span selects that link index
and calls `host_man_open_link(..., "pointer")`, so `man:` pages open with the
same page/section validation as keyboard/script and URL/unsupported links
refuse with `unsupported_link source=pointer` and no request. Header/body
non-link clicks (including the former bottom footer rows, now ordinary body
rows) log a bounded `man_pointer action=noop source=pointer region=...` and
consume safely; hand cursor appears over clickable Man links and default
elsewhere, with tab/scrollbar/pane behavior unchanged. Headless Weston coverage:
`tests/115-overlay-clicks.sh` (search, open-recent, open-file/open-dir incl.
descent/outside/symlink-attempt, session picker, attention buffer, Man inline
safe open and unsafe URL refusal, cursor probes, PPM selection/open changes and
token/page-text non-leak).

## Assist sidebar shell and contextual summary (todo 026)

Native host right-hand support column beside the active pane, matching
Electron Bred's `frameRight` role without touching service/context state. It
is opt-in (hidden by default) and toggled with the `assist` command (registry
`contexts=service,core`, no default binding; `A-x`, `command run assist`,
profile bindings and script `assist`/`assist on|off|toggle|status`), plus
`assist width N` and `assist scroll up|down|top|bottom`. Visibility and
requested width persist additively in `trich-window-state/v1` keys
`"assist":true|false` and `"assist_width":N` (0600, same safe file checks;
missing keys/old files fall back to hidden/auto, corrupt or symlinked state
falls back with `info host_assist_state loaded=0 reason=...` and never touches
canonical `.state`/`.frame`/`.trace`).

Layout reserves the sidebar columns from the host viewport (`sidebar_cols`
around 25% of content columns, minimum 18 sidebar cols / 24 main cols, clamped;
windows too narrow for both hide it safely with `narrow=1` and give the whole
width to panes), sends the reduced main-pane resize to the service, draws an
opaque right column with vertical separator from `content_top` to
`status_top` (never overlapping the top status/prompt bar, window controls,
scrollbars or prompt/overlay layers), and restores the old pane width on
toggle-off. Sidebar pointer clicks are consumed (never click through to the
editor), wheel events over it scroll the sidebar, and the header/top-bar
status remains clean on Dir/Code/Output while Yell/say/shrug/describe-key and
topbar click-to-execute are preserved. The left separator is draggable
horizontally (matching Bred `frameRight` resize): the grab band covers the
separator line plus the sidebar's own left padding only, so it never overlaps
the main pane text/scrollbar or sidebar content rows; dragging updates
`assist_width`/layout and the service main-pane resize live (coalesced in
async input mode), clamps to 18 sidebar / 24 main columns, shows the
`resize-h` cursor, and persists the committed width to the window-state bridge
on release. Pointer leave/focus loss cancels the drag without stray requests;
narrow/hidden sidebars have no resize target. Additive safe logs:
`info assist_resize action=start|request|stop|cancel width=... main_cols=...
frame_cols=... [moved=... changed=... requests=...] [reason=...]
source=pointer`. Content is a bounded line/section model
(96 lines × 192 bytes cap, cached by a view/state signature and rebuilt only
when the focused view or host Man/special state changes; no subprocesses or
git on the redraw path) with a small sidebar scrollbar when taller than the
pane. Summary sections are human-readable, not raw telemetry:

- **Header**: Bred-style `<Mode> Mode` line with only the mode name highlighted
  in the `--clr-syntax0` token (no `Assist` heading), followed by the
  title/buffer name with its `(modified)` marker; clear `No view Mode` empty
  state.
- **Editable/core**: file name, dir line, Clean/Modified, cursor line/col.
- **Dir/listing**: path, bounded dir/file/link counts from listing entries,
  sort mode, filter, hidden/backups state, bounded mark count/names (no raw
  revision/cursor internals).
- **Code/external**: session id and lane if present, concise pending
  permission/question/attention state rows without parenthetical key hints,
  bounded error text. Agent/model/status/session-count/prompt/title metadata is
  already visible in the Code pane modeline/top title or header, so the
  sidebar omits those rows to save vertical space like Bred.
- **Output**: bounded command, cwd when present, status/exit code,
  running/restored/truncated state, bytes/limit, diagnostic count/index and
  bounded error text (no visible `Keys:` hint line).
- **Man/host special**: page/section/line summary, visible section/link counts
  and truncation state from host Man state; Options/Buffers/About/Describe/
  Messages show the special kind summary.

Sidebar rendering participates in the dirty-row scene fingerprint: the
scene-level head uses sidebar geometry only, and visible sidebar line content
is hashed per row key, so partial redraws stay byte-identical to
`--full-redraw` and hidden/sidebar-chrome-only changes do not force a
whole-frame redraw (`tests/113-render-hotpath.sh`,
`tests/116-assist-sidebar.sh`, `tests/120-assist-extras.sh`,
`tests/122-frame-pacing.sh`). It follows light/dark palette and scale/zoom
changes. Additive diagnostics are safe,
bounded and structural-only (no file/buffer contents, secret values or
tokens): `info host_assist source=... event=... surface=... pane=... view=...
mode=... visible=0|1 enabled=... narrow=... width=... requested_width=...
sidebar_cols=... frame_cols=... main_cols=... x0=... x1=... y0=... y1=...
rows=... total=... sections=... scroll=... hash=... scale=... theme=...
text="Assist <mode>: <section labels>"`, plus `host_assist_state`,
`host_assist_scroll`, and consumed `host_assist action=click`.
`tests/229-assist-resize.sh` covers separator drag widen/clamp, release
persistence and restart restore, cancel/no stray requests, resize-h cursor and
reset, no click-through/scrollbar steal, narrow hide, light/dark/scale=2
rendering and partial/full redraw parity. `test-keys.sh` also pins the
`assist` command metadata and script on/off toggles.

## Persistent New Code Session buffers (`code-new`)

New Code Session (`N` in Code or Dir, fresh `code`, `new code session`, script
`code-mounts open [title]`) is a persistent multi-instance service builtin
buffer (`kind:"builtin"`, `surface:"code-new"`) rendered and edited inside its
pane like Search/Dir instead of a host modal overlay. Its visible modeline
title is its target directory (home-shortened like Code buffers) with the
robot/agent icon, and its right-side modeline controls expose the draft agent
(click opens the agent picker; chosen agent is stored per draft and used on
create) and thinking mode icon (click cycles mid/full/zen; new drafts start in
mid, stored per draft, persisted, and applied to the created Code session). The prompt area shows the
model that will be used right-aligned with a Bred-style `↵` enter icon
(`code_new_prompt_meta` log); regular Code `code-prompt`/`code-steer` prompt
panels show the same right-aligned model + `↵` in their header
(`code_prompt_meta` log); the `↵` icon is a pointer-cursor click target that
submits the prompt (or the draft on New Code Session), and the model label is
a pointer-cursor click target opening the model picker for the focused
session or draft (provider/model/variant stored per draft, persisted in
restore, and sent on create). The whole visible title/initial-prompt input block uses the shared
prompt input fill (`prompt_bg`/`host_prompt_panel_input_fill`, not just an
active-line highlight), matching the other prompt panels; the mount checklist
stays below it. Each draft is bound to its target directory/`current_dir`, has its
own bounded title/initial-prompt text, selected mount paths, focus cursor and
initial-prompt flag synced via `builtin action:"update"`, and appears in the
shared ring/layout/restore and Buffers list (`kind=builtin mode=New Code`,
row path = directory). Multiple drafts coexist (per-dir/current_dir); every
New Code Session invocation creates a fresh separate draft buffer (never
reuses another draft, even in the same dir). Inactive panes render their own
draft text/mounts from the service entry and pane switches reload the focused
draft without losing content. `C-g`/Escape never discard input or close the
buffer (they only return mount focus to title/clear active region); explicit
`C-x k`/`close-buffer` or a successful submit removes that draft; failed
create keeps the draft/mount state intact. Restore preserves all drafts,
draft text, mount selections (revalidated against live `code-mounts`), focus/
cursor/scroll and initial-prompt flag; no candidate list/tokens/secrets are
persisted or logged. Coverage: `tests/243-code-new-buffer.sh` plus updated
`061`/`101`/`111`/`129`; `tests/256-code-new-selection-paste.sh` covers
stale visual selection clearing on printable text `n`, PRIMARY retention, and
middle-click paste into the focused `code-new` title.

## Code Sessions browser (builtin `code-sessions`)

`code sessions` (A-x command, service contexts) opens/reuses the builtin
`code-sessions` buffer **for the current buffer directory** (one view per
directory; title and modeline label include that directory; running it again in
the same directory focuses the existing view, running it in another directory
creates a new Code Sessions buffer). The host renders only that directory's
live `domain.sessions` rows plus closed-session history rows
(`closed:true`, from the service's non-secret catalog while the browser is
open); all rows are shown by default (`c` or `toggle-closed` hides/shows closed
history, `t` toggles subagents/subsessions), with a fixed header row and aligned
**ID / FIRST MESSAGE / LATEST MESSAGE** columns (the session title column is
omitted because it duplicates the first message; rows without a first message
fall back to the title) (no pipe/arrow separators, duplicate first/latest
collapsed, syntax accent for agent/match highlight). The first column shows one
leading glyph per row before the ID. On live rows a state glyph replaces `+`:
`?` waiting on a question, `⚑` pending permission, `!` error, `x` stopped tool
error, `◌` running, `✔` finished turn (persists after the session is
read/opened until the next turn starts or fails), `▪` stopped/interrupted;
`+` remains only for another open idle session, blank/idle shows no state
glyph. Closed history keeps `-` (dim closed idle) and `~` (closed session
running in its live buffer container, which is itself the running mark).
Pending requests outrank error/running. The current active session has no `*`
or `+` marker and is shown with bold accent text instead, with its state glyph
if any; selected-row background is unchanged. Status/select logs
include `state=<state>`, and search also matches the state name (so `running`,
`done`, `question`, `permission`, `error`, `tool-error`, `stopped` filter the
list). `s`/`/` search prompt filters
title/id/agent/status/state/first/last message, `g`
refresh, `Enter`/click open/focus (live rows switch focus; closed rows send
`code-session action:"attach"` and show pending/reattached state while the
container restarts), `d`/`x` delete with y/n confirmation (service
`code-session action:"delete"`; closed history rows follow ensure→delete→stop),
`N` starts a new Code Session draft for the browser's directory (the same
`code-new` prompt as Code-buffer `N`; `j`/`Down`/`C-n` select next and
`k`/`p`/`Up`/`C-p` select previous), and `q` bury plus
`Space`/`Backspace`/Page/C-v/A-v page scrolling. `code-sessions` script hooks (`open/status/refresh/toggle/
toggle-closed/filter/select/next/prev/page-down/page-up/activate/prompt-search/prompt-delete/
delete/close/bury`) provide deterministic headless coverage in
`tests/225-code-sessions.sh`, `tests/245-code-sessions-history.sh`,
`tests/260-code-sessions-status.sh` and `tests/257-code-sessions-per-dir.sh`;
rows are window-local and never stored in restore/canonical state. Each
per-directory buffer keeps its creation directory for its whole life: focusing
another pane, a Code buffer in a different directory, or running `A-g a` never
changes the directory used to filter an existing Code Sessions buffer, and two
Code Sessions buffers shown in split panes render their own rows independently.
`tests/257-code-sessions-per-dir.sh` covers per-dir isolation and existing-view
reuse across split panes.

## Assist sidebar mode extras and clickable navigation (todo 027)

Card 027 extends the 026 sidebar content model with keyed sections and row
actions while keeping one window/context, the canonical `.state`/`.frame`/
`.trace` contracts unchanged, and the sidebar visible but non-focusable (live
keys always edit the main pane; `test-keys.sh` pins assist-visible typing
forwarding). Sections render in a fixed order: summary, mode extras, editable
pages, then the headingless editable dir line. Each keyed section has a stable
key, optional heading, bounded/UTF-8/column-safe rows (96-line × 192-byte caps),
an overflow window with a saved per-key scroll offset preserved across
rebuilds/switches, an optional current-row marker (other sections use
`text_emph` emphasis only, no `"> "` prefix; active Code lane rows emphasise
the leading lane name in `text_emph` and keep the description text-coloured),
and action metadata for actionable rows. Rebuilds stay signature-gated/coalesced: repeated status/
sections/scroll refresh emits no new `window_request` ops or subprocesses
(`tests/120-assist-extras.sh`).

- **Dir extras**: `dir-counts` renders `N files, M dirs` from the visible
  listing entries (links separate in the summary/log; updates on filter/sort/
  marks/refresh; empty dirs show zero cleanly) as a headingless row before the
  `Directory`/`Listing`/`Marks` summary sections. `Code Sessions` lists only
  main and adopted subsession/worker Code sessions whose `work` directory
  matches the Dir buffer's current directory (same normalized-absolute match
  as the standalone Code Sessions browser; sessions with no work dir are
  excluded, and untitled/unknown buffer dirs fall back to the workspace root),
  so navigating into a subdirectory filters the list. Rows draw the same
  leading state glyph as the Code Sessions browser first column (`?` question,
  `⚑` permission, `!` error, `x` tool error, `◌` running, `✔` done, `▪`
  stopped; idle has no state glyph) in a fixed 2-cell column before the
  session title: narrow glyphs get one trailing pad space, wide glyphs are
  directly followed by the title, and idle rows start with two blank cells —
  no bracketed `[status]` suffix. Bounded titles/current marker, dim `None`
  when the current directory has no matching sessions. Closed history rows
  are not shown here.
  Clicking a session row validates the target is still present and calls the
  existing `host_session_select` focus path (`host_assist_action` log, focus/
  current update, PPM evidence); clicking the current/stale/closed row is a
  safe no-op with no mutation and no focus request.
- **Code extras**: headingless `main` row plus `Subagents` (children with
  `lane_kind=="call"`) and `Subsessions` (`adopt` lanes) sections; the
  redundant `Session` heading, `Title` row, and
  agent/model/status/session-count/prompt metadata rows are omitted.
  `Code Sessions` is shown in Dir and File (open-file) Assist, not in Code
  buffers;
  The active lane's leading name and state mark use the focused-pane blue
  (`pane_focus_border`) instead of `text_emph`; the redundant `Lane:` metadata
  row is omitted because the highlighted Main/Subagents/Subsessions row already
  shows which lane is active.
  `Subagents`/`Subsessions` stay always-drawn even when empty. Lane rows show
  bounded `@agent title` with Bred's right-aligned state icon (`◌` running,
  `✔` done, `✘` error, `▪` stopped) in place of a bracketed status word; the
  headingless Main row is just `Main` (title/agent/status already live in the
  header/status strip) with the filter glyph. Main/Subagents/Subsections are
  one list like Bred: their body groups have no 1px fill border-bottom between
  each other. Pending attention is surfaced only by the top-bar attention icon
  and attention buffer (no duplicate Assist Pending section).
  Clicking main, subagent, or subsession rows switches Code view/focus through
  `host_session_select`; current/stale rows no-op. Section scroll (e.g.
  `Subagents`) survives refresh and Dir/Code round-trips. `session-start` is
  omitted because no tracked runtime/restore start time exists (no fake
  values). Bred's per-buffer running-only filter is implemented as a
  right-aligned glyph on the `Main` row: dim `≡` shows all lanes, emphasized
  `▽` shows only active lanes (`status=="running"` and `prompt_active`) in both
  `Subagents` and `Subsessions`; the glyph is a clickable content cell, stays
  reachable on Main even when no lanes match, survives lane switches/rebuilds
  per root Code session, and is isolated between Code buffers. The state is
  service-backed on the root Code external view (`subagents_filter:"active"`;
  absent means all lanes), saved/restored through the restore schema, and
  mirrored in `domain.sessions[]`; the glyph and `code subagents filter`
  command send explicit `code-config` action `subagents-filter` requests with
  no default key binding (`tests/243-code-subagents-filter.sh`,
  `tests/290-code-subagents-filter-restore.sh`).
- **File extras**: open-file/editable Assist shows the same `Code Sessions`
  section after `File` / optional `Pages (N)` and before the headingless
  `Dir:` footer, filtered to the opened file's directory (the same directory
  rule as the footer: entry `current_dir` or parent of the file path; untitled
  buffers use the workspace root). Its rows, leading state glyph column,
  current marker, `None` empty state, click/`host_session_select` action, fill
  sizing and scrollbar are shared with Dir Assist; closed history is not
  shown.
- **Man extras**: `Sections` lists the current host Man result TOC titles
  (bounded, skipped/hidden when the page has no sections) with the current
  section marker. Clicking a section validates the man request/page and calls
  `host_man_section_select(index, "assist")`, preserving section index, scroll
  and keyboard `n`/`p`/link state and logging `man_section action=select ...
  source=assist`; state refreshes on new page/section moves.
- **Editable extras**: `Pages (N)` appears when a non-diff editable buffer has
  at least one form-feed page. Rule matches Electron: a page starts at the line
  following any line beginning with `\f`; snippets are trimmed CRLF-safe and
  bounded; mode `diff`/patch is excluded (no pages/patch `Files` extra). The
  current page is the last page start at or before the point; clicking a page
  row validates the target and moves point to the page line plus reveals/scrolls
  through the existing set-point/view-scroll path (`host_assist_action` log,
  current marker update). The headingless `Dir: <parent>` row follows pages,
  then card 040 adds the cached headingless VC branch/head rows and keeps the
  `Dir:` footer as the true last line (see below); LSP signature/def/callers
  are out of scope for native.
- **Titlebar icon/spacer**: the Assist icon sits immediately left of restart
  in the top bar (matching Trich's `img/assist.svg` glyph, emphasized when the
  sidebar is active); clicking it (or script `click-control assist`) toggles
  the sidebar with additive `assist_control action=toggle source=... ok=1`
  plus the normal `host_assist` toggle logs. A Trich-style spacer keeps the
  Assist/restart icon group right-aligned to the main pane's right edge (the
  Assist sidebar separator) when the sidebar is open while
  minimize/maximize/close remain at the window edge; when hidden the group
  returns to its default right-edge position.
- **Actions/hit/scroll/logs**: clicking an action row is consumed
  (`host_assist action=click in_sidebar=1 consumed=1 source=...`), never leaks
  into editor set-point/selection; the pointer becomes a pointer cursor over
  action rows. Wheel over an overflowed section scrolls that section's saved
  window, otherwise the sidebar scroll. Script commands:
  `assist sections` (prints per-section `info host_assist_section key=...
  heading=... rows=... shown=... scroll=... window=... current=...
  heading_line=... first_row_line=... action_rows=...`),
  `assist row <section-key> <row>`, `assist click <flat-line-index>`,
  `assist scroll-section <key> up|down|top|bottom [n]`. Additive safe logs:
  `host_assist` appends `actions=... current="..." dir_counts=... dir_files=...
  dir_dirs=... dir_links=...`; `host_assist_section`, `host_assist_section_scroll`,
  and `host_assist_action action=activate source=... kind=session|man-section|page
  section=... row=... target="..." result=switched|selected|jumped|current|stale
  ok=... no_mutation=...`. Logs contain only structural/bounded labels and no
  raw buffer contents, secrets or capability tokens.

## Assist sidebar VC context and bottom Dir footer (todo 040)

Card 040 adds the owner-requested Assist branch context and guarantees the
bottom `Dir` footer across modes without any synchronous git/subprocess on the
render/snapshot path or host-side git ownership:

- **Cached async VC snapshot**: while the sidebar is enabled and visible,
  `host_assist_prepare` issues at most one coalesced async 039 service `vc
  info` read (5 s bounded timeout, keyed by the current focus key and target
  directory: editable file parent, Dir listing path, output cwd, else the
  workspace/worktree directory). It never blocks, never runs git in the host,
  and re-requests only on a target/focus change, explicit `assist refresh`
  (alias `assist vc-refresh`), or after the cache is seeded by a viewer result
  for a new target. `assist vc-wait [ms]` (default 5000) pumps the service
  until the snapshot/viewer reads settle. 039 viewer `info`/`status`/`log`/
  `diff` results mirror branch/head/detached/no-head (and dirty for
  `info`/`status`) into the cache; a different repository root is ignored so a
  viewer read elsewhere cannot clobber the focused repo.
- **Rendering/fallback**: the headingless `vc` section renders two rows in a
  git repo, `Branch: <name>` (or `(detached)` / `<name> (unborn)`) and
  `Head: <12-char hash> clean|dirty` (or `Head: (unborn)[ dirty]`). Not-loaded,
  loading, non-git (`not_repository`), timeout/cancel and other errors render a
  single `VC: -` row with no actions; branch/head/dirty remain bounded
  (128-byte branch, 12-char head, cleaned/column-fitted) and are never logged
  verbatim (only lengths, booleans, state and a non-reversible fingerprint).
  No remote URLs, credentials, paths, buffer text or capability tokens ever
  enter assist logs. In a repo the `Branch` row is a pointer/clickable action
  (`vc-status`) that opens the 039 status viewer through
  `host_vc_request_action(..., "assist")`; the `Head` row (`vc-log`) opens the
  log viewer; both log `host_assist_action action=activate ... kind=vc-status|
  vc-log result=opened ok=1 no_mutation=1` and keep 027 section/action/scroll
  memory.
- **Bottom `Dir:` footer (card 040; updated by card 110 below)**: every mode
  ends with a headingless `dir` section containing one `Dir: <path>` row
  (`%.180s`, cleaned, UTF-8/column-fit with ellipsis): editable buffers use the
  file parent (`file` scope), Dir listings the listing path (`listing`), Output
  the output cwd (`cwd`) or workspace fallback, and Code/Man/About and other
  host special views the workspace/worktree dir (`workspace`); legacy/no-view
  buffers also use workspace. A three-line footer budget is reserved during
  content building so long Pages/code-session/man sections hitting the 96-line
  cap can never truncate the VC or Dir rows. Card 040 originally windowed the
  footer with content; card 110 now pins it to the pane bottom with content-
  only scrolling and makes each Dir path segment a clickable `open-dir` link
  (see below). Its path is logged only as length/scope/short fingerprint.
- **Diagnostics/tests**: `host_assist` appends `dir_footer=... dir_footer_line=
  ... dir_footer_scope=... dir_path_len=... dir_footer_len=... dir_footer_fp=
  ... vc_loaded=... vc_state=... vc_branch_len=... vc_head_len=... vc_dirty=
  ... vc_detached=... vc_no_head=... vc_in_flight=... vc_fp=...`; new safe
  `host_assist_vc event=request|result|viewer_result ok=... loaded=...
  attempted=... state=... branch_len=... head_len=... dirty=... detached=...
  no_head=... in_flight=... fp=... source=...` and `host_assist_vc_wait`
  lines. `tests/140-assist-vc.sh` covers nested repo focus switches, detached/
  unborn/non-git fallback, refresh + save-dirty updates, VC viewer mirroring
  and branch/head row actions, every-mode footer/order/sections, small-window
  scroll reachability and footer/VC pointer hit/cursor behavior, light/dark/
  scale PPMs and non-leak; existing 116/120 parity/theme/geometry assertions
  stay intact.

## Assist sidebar pinned bottom footer and clickable links (todo 110)

Card 110 pins the VC and Dir footer to the bottom of the Assist pane and turns
both into Trich-style clickable link rows while preserving 027 section/scroll/
action state and 040's cached async VC snapshot (still no host git/subprocess):

- **Pinned geometry**: the pane is split into a scrollable content area
  (`content_rows = rows - footer_rows`) and a fixed bottom footer
  (`footer_lines` = up to 2 VC lines + headingless Dir line, drawn at
  `footer_y = y1 - footer_rows * line_h`; Bred Assist has no horizontal rule
  above the pinned footer rows).
  `scroll_max = max(0, content_total - content_rows)`; wheel, `assist scroll
  up|down|top|bottom`, and the sidebar scrollbar clamp only content, so the
  footer stays visible at all scroll offsets even with overflowing content.
  When the pane is too tiny for all footer lines, `footer_rows` clamps to
  `rows > 1 ? rows - 1 : 1` (at least one content row when possible), keeping
  the Dir row bottom-most and fitting leading VC cells above it (for a 2-row
  footer: branch row + Dir; for 1 row: Dir only) with no overlap or negative
  area; narrow windows still hide safely. Section metadata keeps `vc`/`dir`
  rows and `first_row_line` in the combined flat line index space;
  `first_row_line(content_total..)` and `dir_footer_line =
  content_total + footer_lines - 1` remain true while `total` is content lines.
- **Link cells/style/cursor**: footer rows are built from bounded, cleaned,
  UTF-8-safe, column-fit segments (`assist_footer_add_line`, 192-byte line cap,
  sidebar_cols-1 budget, ellipsis truncation). Each visible link segment records
  a `HostAssistCell` (`line`, display `col`/`cols`, style, action kind,
  internal target, `target_len`, non-reversible `target_fp`, `scope`); text is
  link-colored with `pal->dir_link` emphasis (branch icon is a small link-
  colored vector glyph), the pointer cannot extend past the visible columns,
  and cursor/hover hit-testing returns pointer only over link cells. Clicking a
  footer prefix/separator/blank/oversized-hidden space or the first-pixel
  top footer strip is consumed as a safe no-op (`result=no_action ok=0
  no_mutation=1`); wheel over
  the footer scrolls content globally (never a section mapping from a footer
  row).
- **VC link mapping**: Branch row = branch-icon cell `vc-branch` (read-only
  mapping to existing `vc info`; native has no mutating `vc branch` command)
  plus branch-name link cell `vc-status` (existing status viewer); Head row =
  short-hash link cell `vc-log` (existing full log viewer) plus plain
  dirty/clean state. Detached `(detached)` and unborn `(unborn)` fallbacks stay
  clickable where the 040 snapshot is `ok`; not-loaded/non-git/error renders a
  single plain non-clickable `VC: -` row. Trich's three clickable branch targets
  (icon, branch name, short hash) are all present; the hash sits on the Head
  row so an 18–20-column sidebar does not truncate the branch name away, and
  dirty/clean fits when columns allow (truncated safely otherwise).
- **Dir link mapping**: `Dir: <path>` splits the display path into plain `/`
  separators and link-colored per-segment cells; `$HOME` prefixes shorten to
  `~` for display while the `~` and descendant cells carry resolved absolute
  targets (relative paths accumulate relative targets). Clicking a segment
  validates the internal target and uses the existing `open-dir` window request
  (`"path":"<resolved>","replace":true`, same pane/focus/recent-path semantics
  as open link/native open-dir); service denial/missing returns structured
  `result=failed ok=0 no_mutation=1 code=<service code>` without mutation.
  Raw paths/branch names/text never enter Assist logs (only lengths, scopes and
  fingerprints); long paths are column-fit/truncated with ellipsis and only
  visible columns are clickable.
- **Logs/script hooks**: `host_assist` appends `content_total=... total=...
  content_rows=... scroll_max=... footer_lines=... footer_rows=...
  footer_first_row=... footer_y=... footer_first_line=... footer_cells=...
  footer_links=... footer_dir_segments=... footer_dir_links=...` (plus existing
  `dir_footer_*`/VC fields); new safe additive `host_assist_footer
  event=summary|cell|click|activate ...` lines carry geometry/cell columns/
  style/action/`target_len`/`target_fp`/`scope`/`result`/`ok`/`no_mutation`/
  structured `code` without raw text/paths/branches. Script hook `assist
  footer` prints the summary plus each cell's visible columns/action/logical
  x0/x1/y, and `assist row <key> <row> [cell]` can activate an optional cell
  ordinal; existing `assist sections`/`assist scroll`/`assist row` semantics are
  preserved (`dir` section is now one actionable row). `host_assist_action`
  keeps session/man/page/VC logs and adds safe `vc-branch`/`open-dir` kinds
  (open-dir `target="-"` with detail only in `host_assist_footer`).
- **Partial redraw/tests**: sidebar geometry hash includes content/footer
  layout; scene row hash hashes scrollable content rows plus the fixed footer
  row mapping and cell metadata so content scrolling dirties only content rows
  while footer rows stay fixed and partial vs `--full-redraw` PPMs remain
  byte-identical. `tests/140-assist-vc.sh` covers short/long pinned footer,
  scroll independence, tiny clamp, link cursors/styles, branch-icon/name/head
  and multi-segment Dir clicks with service request evidence, home `~` target
  resolution, non-git no-op fallback, blank/top-strip clicks, wheel-over-footer
  scroll separation, dark/light/scale PPMs, partial parity via 116/120, and
  token/branch/path/content non-leak; 116/120 keep theme/geometry/partial parity
  and updated footer action-row expectations.

## Resizable split panes/frames (todo 022)

Service layout split nodes carry an additive optional first-child `ratio`
(bounded 0.1..0.9, default 0.5 omitted when default so existing 50/50
geometry/snapshots stay byte-identical), used by both `vertical` (side-by-side
frames) and `horizontal` (stacked panes) splits with a min-size clamp so no
pane gets zero/negative cells. `pane action:"resize"` (edit role) updates a
split by deterministic child-path (`root`, `root.0`, `root.1`, ...) or by
pane+orientation/edge adjacency with `ratio` or `delta`, validates bounds,
bumps `seq`/publishes, leaves canonical `.state`/`.frame`/`.trace` unchanged,
and returns structured `split_not_found`/`pane_not_found`/`invalid_request`/
`conflict`/`capability_denied` errors with `no_mutation:true`. Close preserves
a sibling split's ratio, new splits start at 0.5, max collapses to a leaf, and
restore saves/loads additive optional ratios (old restore files default 0.5;
invalid bounds/type rejected at load).

In the host, dividers are rendered from parsed `ServiceSplit` geometry and
hit-tested with a small scale-aware band (the area tab-bar row excluded). Press on a
divider starts a drag state instead of pane click/selection/focus or scrollbar
drag; motion sends bounded coalesced `pane action:"resize"` requests with
current `base_seq` and live rects/rendering; release flushes/commits the final
ratio; click-without-motion is consumed as a no-op; pointer leave/keyboard
focus loss cancels safely. Cursor kinds add `resize-h`/`resize-v` (theme
`col-resize`/`row-resize` names with pointer/default fallback) logged by
`host_cursor`/`cursor-probe`. Additive safe logs: `info service_split ...` and
`info pane_resize action=start|request|stop|cancel ...`. Headless Weston
coverage: `tests/121-pane-resize.sh` (vertical/horizontal drag geometry,
min-size clamp, PPM change, cursor probes, click-precedence for editable/
scrollbar/tab, split/close/max regression, restored ratio rendering, token
non-leak); `logic-go/pane_resize_test.go` + `pane-resize-check.mjs` cover
ratio geometry/clamp/addressing/validation/close-split-max/restore contracts.

## Test runtime phase-2 results (todo 088 / 093)

Phase-2 runtime results (todo 088; full evidence and commands in
`bench/LATENCY.md`, "Todo 088 phase-2 test-runtime evidence"):
full `make check --with-toplevel` PASS 69/69 (65 features + 4 top-level,
skipped=0) at default jobs=1 in 295,281 ms under the shared heavy lock
(loadavg 1.38→0.99) and at jobs=3 in 122,179 ms (loadavg 0.20→1.27; review on
`31be3e45a`: 123,156 ms, no leftover runner temp/log dirs). `--fast --jobs 3`
PASS 63 selected + 2 explicit skips (`077`,`078`) in 79,590 ms (`--fast --jobs
2`: 115,021 ms); both still miss the ≤60 s fast-subset target (phase-3
089–091). `test-editops.sh` parallel legacy/windowed modes ~23.5 s vs 45.7 s
phase-1 baseline. `078`/`118` repeated 3/3 PASS serial (17.5/18.3/18.6 s) and
3/3 PASS in the parallel config (32.9/32.6/32.9 s; `078` runs alone via
`# serial: 1`, `118` concurrently). No new tight wall-clock gates.

## Todo 089 test runtime rewrite (in-process harness, persistent fixture, fast/full tiers)

See `TEST-COVERAGE.md` for the complete per-script coverage matrix (all 66
original baseline feature scripts + 4 baseline top-level suites remain mapped;
current main has 103 feature scripts and 5 scheduled top-level cases — 108
full host cases, 100 fast features — and mapped coverage totals 179 full / 131
fast with `bench/test-tiers.json`/`bench/TEST-TIERS.md`, no assertion removed).

- **Measure/classify + speed:** script-level fast/full classification is in
  `TEST-COVERAGE.md`. Baseline measured on this branch before rewrite: 70
  scripts, sum 382.2 s, `--with-toplevel --jobs 3` 170.3 s. After rewrite on
  the 8-vCPU container under the heavy lock: full
  `./tests/run.sh --with-toplevel --json ...` PASS **73/73** (68 feature +
  5 top-level, 0 skipped) in **44.16 s** total wall (`jobs=8` auto; loadavg
  1.48→7.05, pids 133→104, cgroup memory 2.7→3.6 GiB; shell real time 83 s
  included heavy-lock wait); fast `./tests/run.sh --fast --json ...` PASS
  **65/65** (3 explicit fast:0 skips: `077`, `078`, `101`) in **12.64 s**
  total wall (`jobs=8`; loadavg 5.96→2.91, pids 114→101). Both meet the
  ≤45–60 s full / ≤10–15 s fast host targets under the shared lock.
- **Test-only fast script steps (`TRICH_HOST_TEST_FAST_STEPS`, default 1 in
  host tests):** `--script` steps render and log identically in-process but
  skip per-step Wayland attach/commit + frame-callback pacing (~26 ms/step on
  headless Weston), after waiting sync service replies and a bounded service
  settle so step logs/PPMs and canonical pixels stay deterministic. Opt out
  with `TRICH_HOST_TEST_FAST_STEPS=0`; `TRICH_HOST_TEST_STEP_SETTLE_MS` tunes
  the bounded post-step settle (default 2 ms). Verified PPM parity in
  `113-render-hotpath`, editops phase PPM checks, and fixture canonical
  scenario parity (`006`).
- **In-process/direct C harness:** `tests/host_unit_tests.c` links the
  production host modules directly (`build/host-unit-tests`, with
  `wayland-host.c`'s `main` renamed) and runs pure logic/parser/metrics/escape/
  PPA-writer checks without Weston (`tests/005-host-inprocess.sh`; 78 checks,
  ~8 ms). `build/ppm-check` replaces the per-call embedded node PPM ink/halves
  helpers (396 helper calls) with exact success/failure behavior and dynamic
  header sizing; `tests/005` self-checks both helpers. `make`/`make check`
  build both targets.
- **Persistent fixture lifecycle:** the runner starts one headless Weston per
  invocation/shard under `$LOG_DIR/wl`; all feature scripts reuse it via a
  private runtime symlink and fall back to a private Weston when absent
  (`TRICH_HOST_TEST_PRIVATE_WESTON=1` forces private). Tests/split top-level
  cases keep private Weston/runtime/socket/temp cleanups; every script has a
  `trap cleanup EXIT INT TERM` that kills its Weston process group, service,
  children, and temp dir. `tests/fixture.sh` provides reusable
  `fixture_reset` / `fixture_start_service` / `fixture_stop_service` /
  `fixture_run_host` helpers; `tests/006-fixture-selftest.sh` proves fresh
  work/runtime/token/steps resets with no cross-scenario leakage, aborted
  host/service-kill recovery, no stray fixture service, private-Weston
  fallback, and byte-identical canonical scenario state/frame/trace/PPM
  across resets. Split `test-editops` cases keep the outer cleanup trap (also
  on `TERM`) so failed/interrupted runs leak no Weston/service/temp.
- **Slow-script split:** `test-editops.sh` is independently scheduled as
  `test-editops-legacy.sh` and `test-editops-windowed.sh` (weights 10000, start
  early; each has its own timeout/timing/JSON/failure attribution; standalone
  `test-editops.sh` still runs both in parallel via `TRICH_EDITOPS_MODE`).
  `126/127/128` shell wrapper suites now run parallel with private Weston/
  runtime/socket; `078` remains `# serial: 1`.
- **Commands/timing baseline:**
  `cd host-wayland && make check HOST_TEST_JSON=/tmp/opencode/host-full.json`
  (default auto jobs now `min(nproc,4)`; `HOST_TEST_JOBS=1` serial, 2-3
  under heavy sibling load, explicit `--jobs N` preserved);
  `make check-fast HOST_TEST_JSON=/tmp/opencode/host-fast.json`;
  `./test-headless.sh --list|--only SPEC|--fast|--with-toplevel`;
  `./tests/run.sh --only 005,006,test-editops --with-toplevel --jobs 2`.
  Timing JSON stays `trich-host-tests/v1` and token/path-free; lock semantics
  remain single outer `flock` with `TRICH_HEAVY_LOCK_HELD=1` inheritance and no
  nested re-lock.

## Built-in top/processes host UI (todo 060)

The service-owned singleton `processes` view (`kind:"processes"`,
`surface:"top"`, read-only) is rendered by `host_processes.c` through the
normal pane/area-tab/split machinery: a procps-like multi-line summary block
(`top - HH:MM:SS up ..., N users, load average: ...`; `Tasks:`; one `%CpuN :
us, sy, ni, id, wa, hi, si, st` line per sampled CPU with aggregate fallback;
`MiB Mem : ... buff/cache`; `MiB Swap: ... avail Mem`; compact `state`/error/
`trich` attribution line; toggles below), sortable column header (`PID USER PR
NI VIRT RES SHR S %CPU %MEM TIME+ COMMAND` plus trailing attribution columns
when pane width allows) with active sort direction marker and a `status_bg`
fill band across the content width (matching Assist/Dir header fills),
windowed table rows from the service payload (header rows count as pane
viewport overhead for
scroll/window geometry, never selectable process rows), cursor highlight on the
selected row, and a redacted placeholder for unauthorized/off connections.
Top has no separate pane modeline row: its procps summary starts directly at
`content_top` with the `top - HH:MM:SS ...` title line (already naming Top), so
the full pane height is available to summary/table content. The first
load-average figure (`load average: X`), the `MiB Mem` total figure, and the
`avail Mem` figure on `MiB Swap` are emphasised with faux-bold `text_emph`
theme emphasis text (not the syntax keyword accent, which reads as a warning
red in modern/gruvbox/etc) without changing summary text/logs. Process `%CPU` values render as
rounded integers with a compact column width (detail overlay keeps fractional
precision) to leave more room for `COMMAND`; the `%CpuN : X us, ...` fields are
per-core `/proc/stat` deltas (`us` is that core's user-space share, unrelated to
per-process `%CPU`), and per-process `%CPU` comes from `/proc/<pid>/stat`
utime+stime deltas (first observation `0`/`cpu_pct_ready:false`, sub-0.5% rows
round to `0`).
Owner follow-up 2026-12-24: focused key `1` / processes-scoped `top toggle cpu
lines` toggles per-view `show_per_cpu` (`%CpuN` lines hidden, one aggregate
`%Cpu(s)` line kept, process `%CPU` intact); key `m` / `top toggle mem lines`
toggles both `MiB Mem` and `MiB Swap` together; direct uppercase `M`/`P` sort by
`mem_pct`/`cpu_pct` descending every time (never flipping to ascending idle/zero
rows on repeat), while `s m`/`s p` chords, header clicks, scripts and
attribution sort keep their normal toggle/switch behavior; every successful
sort (including repeating the active sort while scrolled, e.g. `P` on an
already CPU-desc Top) resets all pane occurrences showing Top to the table head
(`scroll.y=0`) before cursor reconciliation so the sorted head is visible, and
a scroll-only same-sort reset logs `changed:true` with `scroll_reset:true`
(seq bump, no process revision bump); key `t` / processes-scoped `top toggle
tree` (script `top-toggle-tree [on|off]`) toggles per-view `show_tree` process
tree mode: service rows flatten parent-before-child with additive `depth`,
siblings/roots sort by the active key/direction, filtering keeps matched rows
plus ancestors, orphans are roots and PPID cycles are broken deterministically;
the host indents `COMMAND` two spaces per depth (capped at 32 levels), toggling
tree resets panes showing Top to the table head, and `show_tree` is per-view/
not persisted (default off); key `S` / processes-scoped `top toggle pause`
(script `top-toggle-pause [on|off]`) pauses/resumes automatic sampling and the
host appends bold faux-emphasis `STOPPED` to the summary title, while `paused` is per-view/not
persisted (default off) and explicit `g`/`Space` refresh still performs one
one-shot scan; key `k` / processes-scoped `top signal` (script
`top-signal [signal]`) opens the prominent multi-line `process-signal` prompt
panel (header question `Send signal to PID N (comm)?` + standard prompt input
field) with `15` as the dim empty-input placeholder (empty Enter submits the
placeholder; integer `1..64`; invalid stays in prompt without a request;
Escape cancels) and on Enter sends `processes action:"signal"` for
the selected row; if the selected row is missing from the current row window
before opening the prompt, `k` first selects and reveals the very first row
(row 0) and targets it (host revalidates `pid+starttime`, service requires
live `/proc` collection and revalidates against local `/proc/<pid>/stat`
before signalling; success/failure logs redact target, no `seq` bump;
fixture/custom proc roots safely refuse with
`unsupported`/`policy:"live_proc_required"`);
focused `Down`/`C-n`/`j`/`n` select the next row and `Up`/`C-p`/`p` the
previous row (`top next`/`top previous`; cursor/selection move first with pane
reveal and scroll only when needed, no viewport-only line scroll; `k` remains
`top signal`); `toggle thinking` is restricted to Code so the
shared `t` key resolves correctly by surface in describe-key/command dispatch;
header-row count/click/scroll/viewport and the vertical scrollbar
track/thumb/arrows/hover/drag/redraw/partial hash align to the scrollable
process-table viewport below the fixed summary/header rows (never the full pane
edge; no scrollbar hit over summary/header rows), recomputing as the summary
height changes. Column-header-row
click sorts by the clicked column; summary lines are inert; table row clicks
send `processes action:"select"`. `top` starts in full-command mode showing
bounded/redacted `cmdline` (fallback `comm` when empty/unreadable); `c` /
surface-scoped `top toggle command` (no global default binding) toggles full
command vs short `comm`, preserved per view across ticks/sort/filter/cursor/
scroll; script `top-toggle-command [full|comm]`, command-list/A-x/describe-key
and `processes action:"toggle-command"` expose it. The host renders the
`COMMAND` column last (after `PROFILE`/`CTX`/`KIND`/`REF`) at its natural
width—the longest visible command (or title), bounded by the service cmdline
cap—instead of squeezing it into the remaining pane width; overflow scrolls
horizontally with the shared `C-x ,`/`C-x .`/`C-x {`/`C-x }`, wheel/touchpad
axis and horizontal scrollbar path. Host display shortens HOME-prefixed path
arguments in that command text to `~/...` (for example `--flag=~/...`,
`PATH=~/...:/usr/bin`) while the service cmdline payload/redaction stays
unchanged. Service payload `columns`/cells keep their normative order;
`top.hiddenColumns` still hides columns before layout.
Focused `/` (and the `top filter` command, key `/` in the processes-scoped
registry/describe-key) opens the existing prompt infrastructure (kind
`top-filter`, empty rather than prefilled with the current filter, Enter
submits `processes action:"filter"` (empty clears the filter), Escape/C-g
cancels; prompt text is redacted in logs) and `top clear filter`, `top next/previous`, `top sort
cpu|mem|pid|comm`, `top refresh` (key `g`; `Space` also refreshes on the focused
main table and describe-key reports it as `top refresh`; both send the
read-only refresh preserving selection/filter/sort/scroll and never page
down—use `Page_Down`/`C-v` for page down), `top toggle attribution` (key `T`), `top
toggle command` (key `c`), `top toggle cpu lines` (key `1`), `top toggle mem
lines` (key `m`), `top toggle pause` (key `S`; also `top-toggle-pause [on|off]` script), `top signal` (key `k`; script `top-signal [signal]`, placeholder `15`), `top toggle tree` (key `t`), `top close`
are surface-scoped registry commands available only on the `processes`
surface, while global `top` is
available in every profile/surface through `A-x top` and the script hook
`top [split]`. The four trailing attribution columns
(`PROFILE`/`CTX`/`KIND`/`REF`) default hidden to keep `COMMAND` visible on
narrow screens; processes-scoped `top toggle attribution` / key `T` (script
`top-toggle-attribution [show|hide]`) flips them window-only without profile
edits or service requests (state survives sort/filter/tick/refresh within the
window, is never persisted, and `d` detail still shows attribution). Focused top/processes keyboard sorting matches Dir's `s`
pending-prefix chord style: `s p` sorts by `cpu_pct` and `s m` by `mem_pct`
(default descending on a key switch; repeating the same chord sends
`toggle:true` so direction flips asc/desc, matching header clicks and Dir
sort). `s` alone shows the bare `s` pending display and logs
`pending_sequence action=show seq="s" ... reason=top_sort`; the second key
resolves/cancels like Dir (`s n`/`s s`/`s t` and other `s <x>` are empty-key
no-ops on top and never send Dir/process sorts). These chords are also the
default keys of the processes-scoped registry commands `top sort cpu` (`s p`)
and `top sort mem` (`s m`), so command list/A-x search and `describe-key`
resolve them while existing `command run top sort cpu|mem` scripts keep their
non-toggle semantics. Top chords do nothing on editable/Dir/other surfaces,
prompts, or overlays; no text editing/mutation keys are routed on the surface
(keys fall through to the existing shrug/no-op path; global keys like A-x,
C-h, scroll, theme, zoom still work). `processes-update` events update the
parsed entry payload in place for coalesced windowed redraws without
advancing context `seq` or logging PIDs/comm/command lines/environment.

## Top row detail overlay and owner-approved safe actions (todo 063)

On the `processes` surface, `top detail`/key `d` toggles a read-only modal
overlay drawn inside the focused processes pane from the service's bounded
`processes.detail` payload (PID, PPID, COMMAND, STATE, THREADS, CPU%, RSS,
MEM%, start/age, bounded children <=32, and safe trich attribution kind/profile/
context/container/session — never cmdline/environ/fds or arbitrary files).
Detail follows the selected stable row id and refreshes with each sample/
selection change; Up/Down/PageUp/PageDown scroll the bounded line list and
Escape/q/d closes; the detail text has no visible key-hint footer line;
missing/vanished/stale/malformed selections degrade to a clear unavailable
line. The overlay is ephemeral window UI only (never
persisted to restore, logs, traces, bench or canonical state/frame).

Only the owner-approved safe actions are reachable, gated by the separate
host-window `process-actions` capability negotiated with the service (the host
requests it with `processes` in `hello` when given `--host-token-file`; socket
view-only/read-only/agent connections never receive it):

- `top copy pid` / `top copy detail` (script `top-copy [pid|detail]`): immediate
  host-local clipboard action via the existing clipboard path; no confirmation,
  no service request/mutation, no copied text/PID/comm in logs. Copy works on
  any visible row.
- `top focus session` (script `top-focus-session`): opens the existing y/n/
  Cancel confirmation prompt with bounded ephemeral target info (`pid`/`comm`/
  kind/profile/context) and, on Yes, sends `processes action:"focus-session"`
  with the selected `row_id`/`pid`/`starttime` and current `base_seq`; focuses
  only an existing Code session/view in this instance mapped by safe attribution
  (never attaches/creates sessions). No/Cancel is a no-op.
- `top open log` (script `top-open-log`): same y/n/Cancel confirmation; on Yes
  sends `processes action:"open-log"` (read-only, no `seq` bump) and then loads
  this instance's runtime `service.log`/`host.log` (derived from `--socket`'s
  directory) into an ephemeral bounded/redacted in-memory overlay (`top-log
  next|prev|scroll N|close`, script `top-log ...`/`top-log-close`; Up/Down/
  PageUp/PageDown scroll, Escape/q closes). Tail is bounded (32 KiB, <=128 lines
  of 240 bytes), common credential markers are redacted, and log text is never
  logged/persisted (including PPM/state/frame/trace/restore/bench).
- `top signal` / key `k` (script `top-signal [signal]`): opens the prominent
  multi-line editable `process-signal` prompt panel (header question compact
  `Send signal to PID N (comm)?` + standard prompt input field) with `15`
  shown as the dim empty-input placeholder (`host_prompt_placeholder ... len=2`);
  logs redact the target/title (`Send signal to <redacted>?`); Enter submits the entered signal
  (`1..64`, empty = the placeholder default `15`) to the selected row, invalid input logs
  `host_prompt_error`/`host_processes_action result=invalid` and leaves the
  prompt open with no service request, Escape logs a safe no-op. If no selected
  row is present in the current row window (e.g. scrolled away), the host first
  selects and reveals row 0 (`top-select` row 0 + reveal) before opening the
  prompt. On submit the
  host revalidates the captured selected `pid+starttime`/scope, clears the
  prompt, sends `processes action:"signal"` (`row_id`/`pid`/`starttime`/
  `signal`), and logs additive `host_processes_signal` with the signal number
  only. The service requires a live `/proc` proc root (fixture/custom roots
  refuse `unsupported`/`policy:"live_proc_required"`/`reason:"non_live_proc_root"`),
  revalidates the row and re-reads local `/proc/<pid>/stat` starttime before
  `kill(2)`; success/failure is `no_mutation:true` with no `seq` bump and no
  PID/comm in prompt/action/audit logs.

Confirmation prompt logs redact target info (`target=<redacted>`), No/Cancel
logs a safe no-op with `no_mutation=1`, and the host rechecks that the captured
selected row (`pid+starttime`) is still selected before sending the action;
stale/vanished/selection-changed targets are structured no-ops. Rows attributed
to another context are disabled/denied (`action_out_of_scope`, no prompt, no
service mutation). Deferred destructive actions (stop/restart/kill/renice/
attach/send-signal/other instances/arbitrary reads) have no commands, keys or
code paths and are refused server-side with structured `unsupported`/
`capability_denied` `no_mutation:true` errors; the sole enabled process-control
action is the explicit owner-requested `signal` described above. Additive safe logs
`host_processes_action`/`host_processes_signal`/`host_processes_overlay`/`process_action` contain only
action/result/source/actor/target kind/profile/context/decision/reason (never
PID, comm, cmdline, env, raw paths, log contents, tokens or secrets). Headless
coverage: `tests/143-process-detail-actions.sh` (PPMs for detail open/close/
scroll, log open/scroll/close, live refresh/vanished row, copy/focus/log happy
paths, y/n/Cancel, stale selection, out-of-scope denial, no destructive
commands and secret/token/log-content non-leak), `tests/266-top-signal.sh`
(real `/proc` helper signal delivery via key `k` placeholder 15, Cancel, invalid
input, explicit script signal 9, discoverability, redacted logs and PPM
prompt evidence), `tests/267-top-signal-select-first.sh` (scrolled-away
selection triggers select+reveal of row 0 before the signal prompt).


## Native Docker Containers/Details host UI (todo 136)

The host consumes the additive bounded service `docker` op contract (todo 135)
without running Docker/subprocesses on the host: `docker` opens/reuses the
Docker Containers surface, `g`/`refresh docker` re-lists, `Enter`/click or
`docker details` opens selected-row details (split/other-pane via `o`,
`show details other pane`), `b`/Back returns to the list, and `s`/
`stop container`/stop-icon click opens the native y/n/Cancel confirmation
prompt. Selection, scroll/PageUp/PageDown, q bury, Escape/C-g close, splits,
tabs, windowed updates, focus/modeline hooks, and `describe-key`/A-x/script
dispatch follow existing special-view conventions. List/detail/loading/empty/
error/unavailable/timeout/truncated/cancelled/stale states are rendered in
bounded, redacted rows (controls/ANSI/URLs/paths/secrets sanitized); details
show breadcrumb/fields with bounded values. Capability negotiation follows
the service contract (`docker` hello capability; host-window `--host-token-file`
required) and role/capability denials are structured no-mutation states with
safe `host_docker_*` logs (no raw target ids/tokens/secrets/paths). The 135
`stop` contract is deliberately deferred owner policy: host surfaces
`stop_enabled:false`/`stop_policy:deferred`/`owner_approval_required` and logs
`capability_denied` / `no_mutation=1` without sending a stop op; approved-stop
confirmation/success/error/stale paths are covered through the fake-service
fixture. Headless coverage is `tests/175-docker-ui.sh` (list/details/back/
split/other/refresh, pointer/key/command/A-x/describe/script/bury/close hooks,
prompt confirm, all states/denials, redaction, themes/narrow/tiny/scale2/
windowed/partial-full PPM parity, token/secret non-leak). Note: the merged 135
backend does not yet register `docker`/`docker-details` builtin surfaces in
the service, so real-service end-to-end host use remains blocked on that
additive registration; 175 uses a fake 135-contract fixture. The host side
does not mutate Docker state directly and never leaks container/token data.

## Native Apt browser host UI

Native host support for Bred's Apt browser lives in `host_apt.c/.h` and
consumes the additive Go service `apt` op; the host never runs `apt-cache`,
`dpkg`, `sudo`, or a shell. `apt search` (global command, unbound by default;
discoverable from A-x/command list/script) opens the `Search Apt` prompt with
dedicated persisted prompt history (`histories["apt search"]`,
Up/Down/A-p/A-n recall, empty/whitespace error `Empty search term`, invalid
term error, secret/term redaction in prompt logs). Submission creates/reuses
an editable transient `output` view: **Apt Search Result** (`surface
apt-search`, title `Apt Search Result: <term>`) listing `apt-cache search`
lines with the package-name prefix before ` - ` highlighted using the theme
comment color. **Apt Info** / **Apt Info in other pane** (`apt-cache show`),
**Apt Contents** (`dpkg --listfiles`), **Apt Install** and **Apt Remove**
(`sudo -n apt-get ... --yes`) use matching native surfaces/titles/modeline
icons; `info in other pane`/`open in other pane` follow Bred
`Pane.nextOrSplit()`: when another pane exists they focus the adjacent
(wrapping next) pane and place the result there, splitting into a new focused
pane only when the source pane is the only pane. Direct pointer activation on
Apt Search Result package prefixes runs `info`; clicking elsewhere on the line
only selects it. Direct pointer activation on any Apt Contents line runs
`open`. Hovering those clickable regions changes the pointer cursor image to
the hand pointer; bare Enter on an empty prompt submits the visible newest-
history placeholder (as in Bred `Prompt.ask`) instead of reporting an empty
search term.

Keys and command registry:
- Apt Search Result (`surface=apt-search`): `Enter`/`e`/`info` package info,
  `c`/`l`/`contents` package contents, `i`/`install`, `o`/`info in other pane`,
  `r`/`remove`, `n`/`p` (`next line`/`previous line`) move point one line,
  `q`/`bury`, `Space`/`Backspace` page scroll; `next line`/`previous line` and
  all apt commands are exposed with `apt-search` surface metadata.
- Apt Contents (`surface=apt-contents`): `Enter`/`open` opens the selected
  line path via `open-file` (absolute/package paths attempted normally; no
  host shell), `o`/`open in other pane` opens it in the adjacent pane (or
  splits when none), `n`/`p` line nav,
  `q` bury, `Space`/`Backspace` scroll; `open`/`open in other pane` are
  exposed on the Contents surface only.
- Apt Info/Install/Remove keep regular editable/output scroll/edit key
  semantics with `q` bury and modeline/footer status.

Host logs are bounded and safe: `host_apt action=<search|info|contents|
install|remove|open|next-line|previous-line> ok= response_ok= code= view=
surface= other= reason= source= no_mutation=`, plus `host_apt_click
surface=<apt-search|apt-contents> action=<info|open> line= col= source=pointer`
and `host_other_pane branch=next panes= ok= source=` (no search
term/package/path values), generic `window_request` redacts `op=apt` fields,
prompt/history logs
redact apt search text, and host/service logs/PPMs never contain capability
tokens or child env secrets. Capability denial when the host lacks the
host-window `apt` capability logs `capability_denied`/
`reason=host_window_required` with a visible Yell and sends no service
request. Headless coverage is `tests/232-apt-browser.sh` (prompt/history
persist+recall, empty error, search result surface/highlight key, info/
contents/install/remove, info/open other-pane adjacent reuse and single-pane
split, direct pointer click activation, content file open,
key/command/A-x registry/describe metadata, capability denial, dark/light/
windowed PPMs, exact fake-helper argv and token/env non-leak), plus
`host_unit_tests.c` apt extractor/prefix/surface checks.

## Assist sidebar spacing and section-header fills (todo 148)

Assist sidebar rows share one layout geometry table derived from Bred
`ext/assist/assist.css` and the host font pixel unit (`px = size_px * scale`):
outer content padding `0.5rem` (`px/2`), `0.5rem` section-header gaps,
`0.25rem` (`px/4`) padded header bands with `status_bg` fill as Bred
`--clr-fill` (Solarized dark `#15414b`, light `#eee8d5`, modern dark `#27292d`,
modern light `#eaeaea`), `0.25rem` body-group padding with a 1px fill
border-bottom, and a `2rem` end spacer. Body/gap pixels use palette
`background`; text/footer/ellipsis widths follow the inset column; wheel/scroll
limits and reveal use pixel-height-aware geometry while preserving line-index
scroll state. Draw, pointer hit-testing, scroll routing, and partial redraw
band hashes all use the same geometry (hidden Assist geometry stays out of the
scene head hash so hidden-pane churn does not force partial redraws). Tiny
panes (`<=3` rows) drop vertical rhythm to keep rows visible above the pinned
footer; long Dir footer links may ellipsize one segment earlier. Additive
`assist geometry` script/log action reports safe numeric geometry only.
Headless coverage: `tests/176-assist-spacing-headers.sh` (PPM/pixel counts for
all four palettes, geometry/gap/pointer/scroll assertions, tiny/narrow/small/
split/scale2, partial/full parity, token/secret non-leak); 120/140 updated for
the geometry-inset footer/scroll expectations.
## Editor ruler guide (`ruler.enabled`/`ruler.col`, todo 137)

Bred `ext/ruler` parity: the option schema adds the additive bool
`ruler.enabled` (default `true`, source `ext/ruler/ruler.mjs`) alongside the
existing `ruler.col` int (default `100`); both are kept in parity across
`bin/trich-option-schema.mjs`, `logic-go/option_schema.go`, and the shared
manifest/merge/sanitize fixtures.

Editable buffers (service editable panes, service-local fallback, and
core-local slice buffers) draw a thin vertical guide at document cell
`ruler.col`, positioned from the pane text origin (`text_x0` after the line
number gutter) plus `(ruler.col - scroll_x) * cell_w`, with one logical pixel
width (`scale=2` draws 2 px) and zoom-aware cell width. The guide spans only
the pane's body rectangle below the top bar/modeline/prompt band down to the
pane content bottom (never the modeline rows, Dir header, non-editable views,
or special buffers); it is clipped to the visible text columns (including a
vertical scrollbar) and hidden when disabled, `ruler.col <= 0`, scrolled off
the left edge, or when the pane text width/visible columns cannot reach the
column. It uses the active palette `gutter_border` token (subtle but visible
in Solarized dark/light and modern dark/light) and is drawn before text,
selection, active-line underline and cursor, with no pointer hit region, so
text/hit-test/cursor/modeline behavior is unchanged. Ruler state (resolved
options, per-buffer overrides, and visible geometry) is part of the
view/scene/pane visual hashes so option changes, toggles, scrolling, zoom,
resize and theme switches dirty the owning rows and partial/full redraws stay
byte-identical while disabled/hidden states clear stale pixels.

The effective `ruler.enabled`/`ruler.col` values come from the window's
Options items loaded from the merged profile config (global < profile < init
layers), with safe defaults when absent and live re-resolution after Options
overlay toggles/sets, profile/global changes, commands and pending bridge
writes. Options overlay rows for both keys work through the existing generic
metadata/toggle/set/delete path (`ruler.enabled` Enter toggles; `ruler.col`
set/profile/global/script edits apply live).

Commands (no default key binding is added):

- `enable ruler` (`HOST_CTX_BOTH`, all surfaces): without `C-u` toggles
  `ruler.enabled` in the profile layer through the same pending-bridge/
  options-change path as the Options overlay, and logs additive
  `info ruler_command action=toggle scope=profile name="ruler.enabled"
  enabled=<0|1> ok=<0|1> source=<source>` (no option values/secret paths).
  With a universal argument it follows Bred `Ed.enable`: single `C-u`
  (`u == 4`) sets `ruler.enabled` disabled (0), larger repeats (`u == 16`,
  ...) set it enabled (1), logging `action=set` (same `enabled/ok/source`).
- `buffer enable ruler` (editable/core surfaces): without `C-u` toggles a
  bounded window-only per-view override (keyed by the focused view id
  internally; never persisted, restored, or logged), so a buffer can show the
  ruler while the profile/global option is disabled and vice versa; toggling
  back to the profile value removes the override. With a universal argument it
  sets the per-buffer override to the Bred value (`u == 4` disables, larger
  repeats enable) and logs `action=buffer-set`. Without `C-u` logs
  `info ruler_command action=buffer-toggle scope=buffer
  name="ruler.enabled" enabled=<0|1> ok=<1> source=<source>`.

Residual limitation: `Fill to ruler` / `A-q` paragraph wrap-to-`ruler.col` is
not implemented in this slice. The visual ruler, options, commands and
per-buffer toggle are primary; there is no existing deterministic service/core
wrap operation, and this card forbids logic-go service/restore/PROTOCOL
behavior changes beyond option-schema parity, so no default `A-q` binding or
unbacked service edit is added. Headless coverage: `tests/180-ruler-guide.sh`
(default col 100 / custom profile/global/Options col, disabled/col0/offscreen
hidden equality, all four palette colors, horizontal scroll/scroll-past-hide,
zoom and scale=2 width/geometry, Dir non-editable no-ruler equality,
modeline/cursor/active-line/selection pixel-preservation via ruler-only
column diffs, command list/A-x/Options metadata/pending bridge/buffer override,
partial-vs-full redraw parity with `--verify-frame-parity`, core-local ruler,
and secret/token non-leak).

## Editable occurrence highlighting (`core.highlight.occurrences.*`)

Editable/text buffers (service panes, legacy local window, and core fallback)
implement Bred's CodeMirror `highlightSelectionMatches` behavior with the same
defaults: `core.highlight.occurrences.enabled` true,
`core.highlight.occurrences.wordAroundCursor` true, and
`core.highlight.occurrences.wholeWords` false. The three options are in both
shared option schemas/manifests/parity fixtures and the Options overlay/profile
layer; host resolves them live per window. With an empty selection the word
around point (Unicode word-char approximation) is the query; with a
single-line selection the selected text (1–200 bytes) is the query. Matches
are literal, case-sensitive, non-overlapping, scanned in the visible pane
window; highlighting gives up when more than 100 matches are visible (Bred
`maxMatches:100`), skips matches overlapping a non-empty selection, and
`wholeWords:true` additionally requires word boundaries/inside-word selection.
The match background uses the palette `diff_add_bg` role, which equals Bred's
Solarized `--clr-fill-aux` values (`#10585b` dark / `#cedbcb` light); extended
palettes use their existing auxiliary diff-add fill. Occurrence spans are
included in the per-row visual hash so partial redraws dirty exactly the rows
whose matches change and stay byte-identical to full redraws.

Commands match Bred: `highlight occurrences` without `C-u` toggles
`core.highlight.occurrences.enabled` in the profile layer (logs
`info occurrence_command action=toggle scope=profile name="core.highlight.occurrences.enabled" enabled=<0|1> ok=<0|1> source=<source>`);
with a universal argument it follows `Ed.enable` (`C-u` / `u == 4` disables,
larger repeats enable, logging `action=set`). `buffer highlight occurrences`
(editable/core surfaces) without `C-u` toggles a bounded window-only per-view
override (never persisted/logged; logs `info occurrence_command
action=buffer-toggle scope=buffer ...`); with `C-u` it sets that override to
the Bred value (`u == 4` disables, larger repeats enable, logging
`action=buffer-set`). Focused
coverage: `tests/225-code-occurrences.sh` (default word, wholeWords reduction,
wordAroundCursor false, enabled false, selection match skip, command list and
live profile/buffer toggles, Solarized palette pixel counts) plus option
schema parity. Residual limitations: multi-line selections do not highlight
(cursor-word and single-line selection parity are implemented), Unicode word
characters are a non-ASCII approximation (ASCII word chars exact), and NFKD
normalization in CodeMirror SearchCursor is not applied.

## Bred-style search bar and match highlights (todo 208)

Active search (`prompt.kind == "search"`) renders a Bred
`.bred-search-w`-style one-row bar over the active pane modeline instead of
the visible top-bar prompt text (the log-safe `host_status` diagnostic now
carries Bred-style `search forward: ...` / `search backward: ...`). The bar has four
native vector icons in order — previous (up), next (down), cancel (x), done
(magnifier) — followed by the query in the blue accent (`prompt_border`), or
red (`SYN_ERROR`) when the search fails. `info host_search_bar active=1 ...`
logs safe geometry/counts only (never query text) plus `query_len`,
`failed`/`has_match`/match byte offsets/direction; `active=0` logs exit.
Clicking the icons routes `C-r`/`C-s`/`C-g`/`Enter` through the normal search
map (`info host_search_bar_pointer action=previous|next|cancel|done ...`).

Visible matches in the active editable buffer use the palette
`selection_bg` role for all matches (Bred `--clr-nb0-light` equivalent) and
`prompt_border` with `background` inverse text for the current match (Bred
`--clr-nb0`/`--clr-bg` equivalent). Search literal matching folds ASCII case
and never wraps past the buffer end (forward) or start (backward), matching
Bred's `caseSensitive: 0`, `wrap: 0` `vfind` calls; all-match highlights fold
case the same way. Pressing `C-s` (or `C-r`) again while the active query is
empty recalls the last completed search query (`lastNeedle`, saved on Enter
accept or keep-point exit, not on cancel), with forward recall skipping a
match starting exactly at the origin like Bred `skipCurrent`; `C-w` add-word
also matches case-insensitively. Failed searches clear all highlights;
occurrence highlighting is suppressed while search is active. The additive
service view `search` object carries `query`, `match_start`, `match_end`,
`has_match`, `failed`, and `backward` only while search is active (omitted
otherwise, canonical state/frame/trace unchanged); the legacy C slice
exposes the same match range getters. Search bar/match state is included in
view/scene hashes so partial redraws match full redraws. Focused coverage:
`tests/230-search-bred.sh` (all/current/failed PPM colours, geometry/log,
repeat movement, case-insensitive highlight, no-wrap failure, double-`C-s`
previous-query recall, pointer icon actions, token non-leak).

## Offline spell check word at point (todo 151)

The host implements Bred `ext/spell` observable command parity offline in C
(`host_spell.c`/`.h`, no runtime Bred dependency, no network/subprocess, and no
`logic-go`/PROTOCOL change):

- Commands: `spell check word` opens the existing pane-local editable prompt
  with title `Check spelling of` (Enter trims/checks the bounded prompt text;
  Escape/C-g cancels with no mutation/log-redacted result); `spell check word
  at point` is bound to `A-$` (Alt+Shift+4, rawkey/script/profile/describe-key/
  A-x/command-list dispatch); `spell check word at click` is the context-menu
  hook (todo 160). When invoked from the context menu it checks the clicked
  word without moving point/selection (`spell_click ... context_menu=click
  fallback=none`); invoked directly it logs `context_menu=none fallback=point`
  and checks the current point without mutating the buffer.
- Word extraction mirrors Bred `wordAt(line, pos)`: space-delimited token;
  empty line or cursor exactly on a space yields no word (`??`, structured
  `reason=no_word`/`noop` log); cursor at token end or past EOL walks back to
  the token; tabs, punctuation, apostrophes and hyphens stay in the token
  (including the single-leading-space quirk); UTF-8 columns are mapped by
  codepoint/display column and the token is bounded to 255 bytes. Only focused
  editable service/core views are checked; Dir/Code/output/Markdown/read-only
  surfaces are structured no-ops with `??` and no mutation.
- Dictionary lookup: bundled
  `data/spell/frequency_dictionary_en_82_765.txt` (82,765 ASCII lowercase
  entries, 1,331,885 bytes, MIT license/provenance documented in
  `data/spell/README.md` and `LICENSE.spellchecker-wasm`; copied verbatim from
  Bred `ext/spell/lib`). The optional bigram dictionary is intentionally
  omitted because Bred's commands call `checkSpelling` (single-word), not
  `checkSpellingCompound`. Resolution order is `$TRICH_SPELL_DICTIONARY` when
  set, then `<app_dir>/data/spell/frequency_dictionary_en_82_765.txt` (or
  `<app_dir>/host-wayland/assets/spell/...` fallback) with cwd fallbacks where
  `app_dir` is found from the running executable's repo/package root;
  parsing is capped at 4 MiB/200,000 entries. Startup lazily loads it on a
  background thread; `TRICH_SPELL_SYNC=1` loads synchronously and
  `TRICH_SPELL_LOADING=1` forces the loading state deterministically for
  tests. A missing/invalid asset logs `spell_loader state=error
  reason=missing` and yells `Spell checker unavailable` without crashing;
  loading yells `Spell checker still loading`.
- Result behavior: ASCII lowercase exact membership says `OK`; otherwise
  bounded Damerau-Levenshtein candidates within edit distance 2 are ranked by
  frequency descending then word ascending (includeSelf semantics match known
  `OK`), formatted as top suggestion + up to four alternatives in Bred's exact
  ` (OR  a b c d...)` spacing, with `...` when more than five results and `??`
  when none. `spell_check` logs are content-safe (`no_raw_word=1`, lengths/
  counts/reason/line/col/source only); prompt/status/script text redaction logs
  typed words as `<redacted>`, and visible say/yell/Messages status carries
  only `OK`, the suggestion string, `??`, loading, or unavailable text; tokens/
  secrets/buffer text are covered by non-leak assertions.
- Headless coverage: `tests/186-spell-word-at-point.sh` exercises fixture and
  real bundled dictionaries, A-$ rawkey/script/profile/A-x/describe-key,
  word extraction boundaries/tabs/UTF-8/long lines/punctuation/apostrophe/
  hyphen/empty/leading-space, prompt Enter/Escape/empty/UTF-8/secret redaction,
  click pointer fallback, Dir/Code/output/Markdown no-op yells, loading/
  unavailable states, dark/light/modern/narrow/scale2 PPM evidence, and
  token/buffer non-leak. Existing `tests/099-globalkeys.sh` checks command-list
  metadata/describe-key/A-$ dispatch, `test-keys.sh` checks real rawkey
  Alt+Shift+4 + describe-key, and `tests/101-messages.sh` checks spell say/yell
  Messages-view entries/redaction. The native right-click context menu (todo
  160) exposes the Spell Check Word item and routes it through this click
  command. Residual limitation: no bigram compound suggestions (ASCII
  lowercase single-word dictionary only).

## Native Describe Key buffer and ASCII chart utility (todo 131)

Host-local utility buffers live in `host_utility_views.c`/`.h` as pane-local
overlays attached to the current service focused view id (or the core buffer)
without mutating service context, views, ring or `seq` and with no `logic-go`
production changes. `C-h k` / `describe key` keeps the existing capture prompt
flow (`Host prompt [describe-key]`, prefix support, Escape/C-g cancel, and the
existing `info describe_key` result log); on resolution it opens or reuses a
dedicated Describe Key view in the active pane. The result view owns its
key/command summary, so the legacy `[describe_key: ...]` echo-area suffix is
suppressed while the view is active and cleared on open/close (no duplicate
top-bar output). The view
starts directly with the key sequence (no in-body title, since the modeline
already shows `Describe Key`) and shows the resolved command (or `(unbound)`),
description, context, mode, command surfaces and found state; source metadata is derived
truthfully from the host registry (`host-wayland/host_commands.c`, symbol
`host_commands[]`, with line explicitly `(unavailable)` because per-entry
lines are not stored; profile commands and unbound keys have no source).
`s` is bound to Bred's `source` command: for a bound built-in command it sends
an explicit `open-file` request (`replace:true`) for the truthful source file
at line 1 when the line is unavailable; missing/profile source and core/no
service paths produce a safe no-op/status (`Source unavailable`) instead of a
request. Escape/C-g close, `q` buries, `g` refreshes, `s` sources, and
Up/Down/j/k/C-n/C-p/PageUp/PageDown/Space/Backspace/Home/End scroll the view;
`describe-key <open|key|cancel|status|close|bury|source|refresh|next|prev|page-down|page-up|top|bottom>`
script hooks and `host_status`/modeline/scrollbar/pointer handling match
existing help views. Closing or replacing the underlying special view closes
its utility overlay so stale overlays never steal keys. The view is bounded,
control-free and redacts status/log output.

`ascii` (unbound default, discoverable via command list/A-x/describe key) opens
or refocuses one reusable host-local, read-only/static ASCII view in the current
pane, working in core and service contexts and across splits/focus/bury/close,
with status/modeline labels and vertical scrollbar/wheel/page/scroll keys.
The table covers codes 0..127 in Bred's 4x32 group order with columns D
(decimal), H (hex), B (binary), O (octal), C (acronym/char), ctrl
(`C-@`..`C-_`), spec escapes and long control names; default non-verbose hides
the B/ctrl/spec/long columns and lays out 4 groups at 800px (adaptive 2 groups
narrow), while `v`/`toggle verbose` shows all columns in a single bounded
group with repeated headers (132 lines). `g`/`refresh` kills and rebuilds the
bounded cache (`generation` increments), and script `ascii
<open|status|close|bury|toggle-verbose|verbose-on|verbose-off|refresh|next|prev|page-down|page-up|top|bottom>`
mirrors key/command paths. Rendering follows Bred's `ext/ascii` look: the
default table is centered at max-width `50rem`, grouped columns spread evenly
with `status_bg` gutters, `status_bg` header bands (emph text, sticky while
scrolling per block), emph D and syntax-string C columns, while verbose fills
the pane width; adaptive 4/2/1 groups keep narrow panes readable. Rendering
sanitizes UTF-8/controls and uses palette colors readable in dark/light/modern
and scale2. While a utility overlay is active it owns the pane modeline:
the `ASCII`/`Describe Key`/`Calendar` badge and label replace the underlying
buffer mode, with no stale Code controls, save/dirty icon, directory link, or
output busy segment (draw, geometry, logs and partial-redraw hashes agree). Headless coverage is `tests/178-describe-key-ascii.sh`
(service main, core, profile no-source and missing-source fixtures, themes/
scale2/narrow PPMs, scrollbar/wheel, source open/no-service/no-source, redaction
and no service mutation ops); affected existing key/edit tests
(`test-editops.sh`, `085-profile-config.sh`, `091-core-editor.sh`,
`103-code-config.sh`, `103-newline-indent.sh`, `107-pane-edges.sh`,
`109-dabbrev-complete.sh`, `114-open-line-dir.sh`, `142-markdown-viewer.sh`,
`158-top-followup.sh`, `160-display-buffer-keys.sh`,
`171-close-all-buffers.sh`) now close the focused Describe Key view before
continuing normal keys/actions, with their fixed step/PPM references and
status/no-mutation log expectations adjusted, preserving original assertions.

## Native Calendar utility view and top-bar icon (todo 220)

`calendar` (unbound default; discoverable via command list/A-x/describe key)
opens or refocuses one reusable host-local Calendar overlay in the active pane
(core or service), following the existing Describe Key/ASCII host utility-view
convention: read-only, transient (not persisted/restored), no service context,
ring, `seq`, file or apply mutation, and no `logic-go` changes. Calling
`calendar` while active refocuses/reuses the same view (including retargeting
it from another split pane), `q` buries preserving state and `Escape`/`C-g`
closes and resets it. The default view lays out previous/current/next months
(January rolls back to December of the prior year, December rolls forward to
January of the next year) and `year` (`y`) switches to all 12 months of the
current year while `three` (`3`) returns to three months; `g`/`refresh` rebuilds
the date view. Months use long month names, Monday-first weekday row
`M T W T F S S`, a 7-column Monday-first day grid with leading blanks and day
counts 1..last (leap-year aware), flex-wrap layout centered within Bred's
`50rem` calendar width and `14rem` month max width, and a today cell rendered
with `text_emph` text on a `status_bg` (`--clr-fill`) fill and rounded
`syntax[SYN_STRING]` (`--clr-syntax0`) border. All geometry/fills are clipped
to the pane viewport for narrow/tiny and scale=2 panes, with vertical
scrollbar/wheel/line/page/Home/End scrolling via the shared utility-view
machinery; while active the pane modeline shows the `Calendar` badge/label and
status text (`Calendar  January 2026` / `Calendar  year 2026`). Keys follow the
display-buffer convention (`Down`/`Up`/`C-n`/`C-p`/`j`/`k`/`n`/`p`,
`Page_Up`/`Page_Down`/`C-v`/`A-v`/`Space`/`Backspace`, `Home`/`End`/`A-<`/
`A->`, `C-l`); script hooks are `calendar
<open|close|bury|refresh|year|three|toggle|status|next|down|prev|up|page-down|page-up|top|home|bottom|end>`.

The date source is the real local date (`localtime_r(time(NULL))`) in
production. For deterministic tests only, the bounded environment hook
`TRICH_CALENDAR_DATE=YYYY-MM-DD` overrides the local calendar day after strict
format/range/leap validation; an invalid value falls back to the real local
date, logs `env_override=invalid`, and the raw env value is never logged.
Logs (`calendar_open`/`calendar_toggle`/`calendar_refresh`/`calendar_scroll`/
`calendar_close`/`calendar_status`/`calendar_date`/`calendar_month`/
`calendar_dows`/`calendar_layout`) carry bounded safe date/geometry/theme/
scale/source metadata with no secrets/controls.

The native top bar adds a Calendar icon control in the titlebar toolbar group
immediately left of Assist/Restart (matching Bred's mini-panel icon placement
as closely as the native toolbar model allows): an inline vector calendar
glyph (outlined header + 3x3 day cells) colored with the palette
`text_primary` token on `status_bg`, hover `background` fill and pointer
cursor, with the same logical hit rectangle/visibility clamp as existing
window-control icons. Clicking it runs `calendar`; script
`click-control calendar` centers the pointer and clicks it, and clicks log
`calendar_control action=open source=... ok=... x=... y=... w=... h=...`
alongside the normal `host_command`/`calendar_open` logs. Top-bar controls and
their glyph strokes scale with host font zoom via `host_font_zoom_scale`
(`size_px / 16`), including slots/gaps/margins/top offset and hit rectangles;
default 16px geometry stays unchanged while zoomed clicks/PPM icon ink grow.
Focused coverage is `tests/223-calendar.sh` (including C-= zoomed top-bar
geometry and ink-growth probes) plus `host_unit_tests.c` calendar
helper/month/date/icon-geometry and zoomed drawing checks.

## Native top-bar Options gear icon (2026-12-31)

The native top bar adds an always-visible Options gear control in the titlebar
toolbar group immediately left of Split (Split sits left of Calendar), with
Attention (the Code Overview overview indicator) immediately left of the gear
(or left of the clock when the clock is shown) so the overview indicator stays
the leftmost control of the group: window controls, Assist, Calendar, Split,
Options gear, Clock, Attention (left to right). The gear is an inline
procedural
vector cog (eight teeth + hub hole) coloured with the palette `text_primary`
token on `status_bg`, hover `background` fill and pointer cursor, with the
same logical hit rectangle/visibility clamp as existing titlebar controls and
font-zoom scaling. Hover shows the `options` command overlay; clicking runs
the existing `options` command and opens the native Options overlay without
forcing a target scope, logging `options_control action=open source=... ok=...
x=... y=... w=... h=...` alongside the normal `host_command`/`options_open`
logs, and never falls through to topbar click-to-execute or middle-click
paste. `click-control options` centres the pointer on the control and clicks
it. The Options buffer modeline uses the same procedural cog and reports
`icon=options icon_kind=options` (no badge glyph; shared Describe/Buffers
metadata). Focused coverage is `tests/277-topbar-options.sh` (default/zoomed
ink+geometry, hover tooltip/cursor/background, pointer and script clicks,
overlay open/close, no execute/paste fallthrough), `tests/102-clean-ui.sh`
(Options modeline gear icon metadata), `tests/062-m6-session-attention.sh`
(overview indicator leftmost geometry), plus `host_unit_tests.c` control
geometry/zoom/ink/hover and Options modeline icon checks.

## Native right-click context menu (todo 160)

The host implements a native Bred-compatible right-click context menu
(`host_commands.c`/`host_render.c`/`host_input.c`/`host_internal.h`, no
`logic-go` changes):

- **Open/capture and geometry.** Wayland `BTN_RIGHT` press opens a window-local
  `.bred-context` overlay at the pointer (release is logged as
  `pointer_right phase=release` without side effects; middle/left/motion never
  leak through while open, and right-click leaves buffer point/selection/source
  untouched). The clicked pane/view/surface/buffer is captured at open so
  actions run against that clicked pane even when another split pane is
  focused. Geometry is derived from visible item names/key hints at the current
  scale/zoom/narrow size, clamped inside the window, with vertical scrolling
  (`scroll`, `max_scroll`, keyboard reveal) when taller than the window. Items
  use the palette overlay background/border/selected colors (dark/light/
  modern-dark/modern-light), item rows with name + key hint
  (`host_context_menu_item ... name=... cmd=... key=...`), disabled styling,
  separators, hover/active highlight, parent/bury icons, and partial/full
  redraw parity with scene hashing. Additive `target=editable|code|code-prompt|surface`
  on open logs names which click target resolved.
- **Ordering.** Items specific to the mode/surface of the clicked buffer
  always lead the menu, followed by a separator and then generic pane/link
  icons, clipboard and spell actions. For Dir/Markdown/Output/Processes/Code
  these are the mode/surface actions above (and for editable/Code buffers the
  Run This Line/Code actions count as mode-scoped items); generic entries never
  appear above them. `tests/268-context-menu-mode-order.sh` guards this
  invariant; keep it when adding new surface-specific items.
- **Items and actions.** Mode/surface items for Dir (`Edit`, `Open in Other
  Pane`, `Refresh`), Markdown (`Edit Source`, `Reload`, plus `Open Link` when a
  link is selected), Output (`Rerun Command` when idle), Processes (`Details`,
  `Refresh`), and Code (`Prompt`, `Interrupt`) plus `Copy As Markdown` and
  `View JSON` on message-part rows, and `Remove From Here` on user message
  rows (content and `user-meta`; disabled while busy), in Bred contextItems
  order before Prompt/Interrupt and the run actions. `Copy As Markdown` sends
  `code-row`
  `copy-markdown` and publishes the returned raw message Markdown/text to the
  host clipboard mirror (hidden `**`/heading marks preserved; tool/note rows
  use the rendered head/label; `nothing_to_copy` when empty) without switching
  buffers. `View JSON` opens/focuses a transient editable
  `code-msg-<id>.json` scratch buffer containing the pretty JSON for the
  clicked message (preferring the adapter HTTP message object when available,
  otherwise local message/parts metadata; never persisted to restore and save
  rejected as a non-file buffer). `Remove From Here` (`remove from here`
  command, no default key; menu click target required) opens the inline
  yes/no confirm
  `Remove this prompt and everything after it? File changes are kept.` in the
  clicked pane, capturing the clicked view and stable row id; no/Escape leaves
  state untouched and restores any parked Code prompt. Yes sends `code-row`
  `remove-from-here` to the clicked Code view's own session: the service
  validates a user message row and idle state (`agent_busy` /
  `not_user_message` / `no_message` / `message_not_found` reject with no
  mutation), calls the optional adapter `RevertMessage` (`POST .../revert/stage`
  with `files:false`, then `.../revert/commit`, then reloads history events and
  replaces transcript-only state while preserving session agent/model/status,
  queued prompts, and permissions/questions), and publishes one updated view.
  Success says `Removed`; busy says `Agent is busy`; other failures yell
  `Remove failed: ...` (bounded/redacted). Post-commit reload failure drops the
  reverted suffix locally. Additive `host_code_message_remove` /
  `host_code_remove_confirm` logs carry no prompt/transcript text or secrets.
  Parent (`⋀`) and bury (`⟱`)
  icon actions for service panes; Cut/Copy/Paste enabled by editable/selection/
  clipboard state (read-only role never cuts/pastes) through the existing
  clipboard/PRIMARY/editops commands; `Spell Check Word` routed to the 151
  `spell check word at click` command at the clicked line/column; `Run This
  Line In Shell` / `Run This Line In Other Pane` and, when code is detected at
  the click (fenced block or inline backticks), `Run This Code In Shell` /
  `Run This Code In Other Pane` routed through the existing shell-run service
  requests (no host shell/git subprocess, other-pane placement uses pane
  next/split and refocuses the clicked pane). Code buffers get the same run
  items on a clicked rendered transcript row (code detected from rendered code
  block/inline span metadata, with bounded raw-fence fallback; service resolves
  `line`/`code` from the Code view and takes cwd from its workspace/current
  directory) and inside the Code prompt input (host extracts the clicked prompt
  line or Markdown code and sends an explicit shell-run with the Code view
  target, keeping the command out of context-menu/runline logs). Plain
  transcript rows offer line actions only; clicks outside transcript/prompt
  content keep the prior mode-only menu. Direct key/A-x `run this line` on a
  Code view remains a context mismatch. Disabled items log
  `event=disabled ... no_mutation=1` and never execute; enabled actions close
  the menu, focus the clicked pane if needed, and perform exactly one
  command/request (`event=action ... ok=... result=...`).
- **Omitted items (documented).** Annotate is omitted because the current
  read-only VC service contract has no annotate/blame view or command to open;
  Hex is omitted because no real hex viewer command exists; Inspect Element /
  Dom And Css Right are Electron devtools-only and intentionally not exposed in
  the native host.
- **Commands, keys, precedence and lifecycle.** `context menu` (unbound
  default) opens at the pointer with a focused-pane fallback for
  A-x/profile/describe-key/command-list parity. Script hooks:
  `right-click-at`, `right-down-at`, `right-up-at`, and `context-menu
  <open [x y]|click <x> <y>|hover <x> <y>|select <i>|activate [i]|key <k>|
  next|prev|down|up|enter|submit|cancel|close|scroll <delta>|status>`.
  Up/Down/Tab/C-n/C-p/Home/End/Enter/Space navigate/activate, Escape/C-g or
  another non-global key cancels safely with no mutation (`reason=key_other`);
  a global chord/prefix cancels the menu first (`reason=key_global`) and then
  dispatches globally (todo 162). Escape/C-g, outside click,
  keyboard focus loss, compositor resize, pane/view close or change (service
  snapshot validation), and scroll when the menu cannot scroll cancel/close
  safely (`event=cancel reason=... no_mutation=1`). The menu takes pointer/key
  precedence over prompts, popups, modeline and window controls; pointer
  hover/click uses its exclusive hit rectangle and pointer cursor only switches
  to pointer over enabled items. Logs are bounded/redacted and carry no
  secrets, tokens, raw file contents or raw paths.
- **Code message Copy As Markdown / JSON coverage.**
  `tests/269-code-view-json.sh` covers assistant/user message rows, the
  leading `Copy As Markdown` then `View JSON` items, copy activation updating
  the clipboard mirror bytes without switching buffers, View JSON activation
  focusing `code-msg-<id>.json`, and log/token checks;
  `logic-go/code_message_json_test.go` covers raw Markdown preservation
  (marks and trimming), tool fallback, no mutation/seq bump, grouped JSON
  parts/role, non-message rows, restore omission, and scratch save rejection.
- **Code message Remove From Here coverage.** `tests/287-code-remove-from-here.sh`
  covers user content/meta row items after `View JSON`, assistant-row absence,
  busy disabled enable=0, confirm wording/submit/cancel no/Escape, transcript
  reload dropping the clicked prompt and suffix while keeping the prefix, and
  no secret/transcript-text leak in new logs; `logic-go/code_message_revert_test.go`
  covers service reload/metadata/queued preservation, assistant/unknown-row/
  busy no-mutation rejections, and fixture history filtering;
  `logic-go/internal/opencodehttp/opencode_http_test.go` covers stage→commit→
  reload order, `files:false`, busy/404 redaction, commit-failure clear, and
  post-commit reload failure.
- **Code-buffer run coverage.** `tests/266-code-context-run.sh` covers Code
  transcript fenced/inline/plain row targeting, line+code item gating, service
  `shell-run` Code-view resolution/cwd, other-pane split/refocus, Code prompt
  line and inline-code targets, disabled/empty paths, and log/token redaction.
- **Coverage.** `tests/184-context-menu.sh` covers open/cancel/key/outside/
  disabled no-mutation and point/selection preservation, item set/key hints/
  enable matrix, Cut/Copy/Paste action + enable transitions, Spell/Run Line/
  Run Code/Other Pane command dispatch, clicked-pane targeting in splits,
  parent/bury, Dir/Output mode items, clamp/narrow/tiny/scroll/cursor/scale2,
  four-palette PPM colors, partial/full redraw parity, resize/view-close
  invalidation, core/A-x/profile/describe-key/command parity, redaction/no
  token/content leak, and `host_unit_tests.c` pure layout/hash/code-at-click
  checks. Residual limitations: no Annotate/Hex/devtools items as above; the
  menu models the built-in host surfaces rather than arbitrary plugin
  `mode.context` declarations, and `host_context_code_at_click` bounds its
  fence scan to the first 2048 lines.

## Native Test Buf (todo 173)

`test buf` (unbound default; Bred's `test buffer` command name is intentionally
native `test buf`; discoverable through A-x/profile bindings/`command run`) and
the persistent service builtin surface `test-buf` titled `Test Buf` implement
the native equivalent of Electron Bred's Test Buffer. The `move` command and
clicking the Test Buf move box toggle the shared left/right alignment across
all views of the same Test Buf; `test-buf` script hooks support
`open|close|bury|status|refresh|move|next|prev|scroll N|page-down|page-up|top|bottom`.
The host renders native rich sections without HTML/CSS/JS evaluation or
external assets: bordered intro/list with clickable `Test Buf`/`Buffers`
spans, hover circle (syntax3 fill/text border to syntax2 hover), embedded
`Embedded panel`/`Embedded code` panels (native text, no Electron-div terminology), per-pane view-state resizable box with drag
handle (split clones the cloning pane size), click-to-move box, thinking
full/mid/zen procedural icons, light/dark design panels with clickable
`some words`/`yell`/split-control/Dir icon/Dir nav targets, an explicit
emphasis sample (`Emphasis: This is emph text.` using the `text_emph` role in
both Design panels), a native Trich
Theme Palette card (current theme name plus 33 native `HostPalette` roles
such as `background`/`status_bg`/`prompt_bg`/`pane_focus_border`/`text_*`/
`cursor`/`active_line`/`gutter_*`/`dir_*`/`selection_bg`/`diff_*` and
`syntax.*`; each row shows the role name, swatch on background, swatch on
status fill and exact `#rrggbb` values, stacked for narrow panes; legacy
Electron CSS `--clr-*`/`--theme-clr-*` labels are not used), Color Picker
lines `#red;`/`#FF0000;`/`#ff0000;`, A-Z large cells with rules, and
`The End.`. Layout/geometry/sections/targets/theme+role logs and bounded redacted logs
are emitted for pointer/keyboard/script interactions, all 16 palettes,
scale=2 private Weston, narrow/tiny, splits, partial/full redraw parity and
core/no-service fallback; `info test_buf_theme name="Solarized Dark" ...` and
native `test_buf_token` role logs replace legacy CSS token names.

`Test Buf` behaves like a regular read-only persistent display/view ("div")
buffer, not a destructive overlay: `Escape`/`C-g` are normal keyboard-quit
keys (they never close/bury the buffer), while `q` buries it through the
display/view-buffer loose standard (`host_service_bury_action` in service mode
or host close/bury UI in core) and the usual scroll keys work
(`Up`/`Down`/`C-n`/`C-p`/`j`/`k`/`n`/`p`, `Page_Up`/`Page_Down`/`A-v`/`C-v`,
`Space`/`Backspace`, `Home`/`End`/`A-<`/`A->`, `C-l`, mouse wheel, and `g`
refresh). Buffer lifecycle uses the normal
global commands and buffer ring: `C-x k`/`close buffer` and the pane modeline
close `x` remove the service builtin record through close-buffer semantics,
`C-x C-b` buries it while keeping the singleton record in the ring, `C-x b`
and `C-x A-b` Buffers switch/activate it like any other buffer, `A-x` commands
route normally, and reopening reuses the record (`refreshed=1`) until it is
explicitly closed. Whenever the rendered Test Buf is taller than the pane it
gets a real right-edge vertical scrollbar (normal pane palette/arrows/thumb/
hover/drag geometry, scale2/narrow/tiny/split safe) wired bidirectionally to
Test Buf scroll state: thumb/track/arrow click, drag, wheel, and keyboard
scroll stay in sync in both service (`view-scroll` + builtin selection sync)
and core/no-service modes, and the rich content/targets reserve the scrollbar
strip so they never underlap it.

The same shared right-edge scrollbar helper covers the other host-rendered
scrollable builtins/special views in service panes and core local panes:
About, Options, Buffers, Describe Buffer, Describe Cmd, Messages, Samples,
Docker Containers/Details, Search, and Test Buf; Man and VC keep their existing
specialized scrollbars (also service/core). Residual scope: host-local modal
overlays/pickers (execute/describe-command pickers, prompts) remain transient
overlays rather than scrollable buffers, and nested embedded Test Buf panels
stay static rich panels.

Deliberate divergences from Electron Bred: embedded `Embedded panel`/`Embedded
code` content is static native panels rather than generic nested-buffer panes,
CSS-only effects are mapped to native procedural icons/boxes/palette tokens,
and read-only `Test Buf` uses the service builtin `identity` restore
policy/ring semantics with singleton reuse (`test buf` refocuses the same
record; `C-x k`/modeline close removes it, `C-x C-b` buries it). Focused
coverage is `tests/202-test-buf.sh` plus `host_unit_tests.c` pure
layout/token/picker checks; redaction tests ensure secrets/env tokens never
appear in logs/PPMs.

## Code question command (2026-12-31)

Bred's unbound `code question` command is implemented as a service/global
host command (all surfaces; no default key binding): it resolves
`$HOME/tmp/question`, creates it recursively like Bred's `dir.make`, focuses an
existing Code session or `code-new` draft whose cwd matches that directory, or
opens a `code-new` draft bound to it. `builtin open code-new` accepts an
additive `dir` (validated existing directory) and binds the draft view's
`current_dir`; mount checklist fetch uses that work directory and submit keeps
resolving `work:"."` against the bound draft so both static and per-container
Code create sessions in `~/tmp/question`. Draft dir persists through restore as
the existing per-view `current_dir`. Failure to resolve HOME/mkdir yells
`code question: ...` with no draft/session mutation. Coverage:
`tests/274-code-question.sh` (static + container work/mount paths, draft
reuse, session reuse, failure/no-mutation, token non-leak) plus
`TestCodeNewExplicitDirBindingAndValidation` in `logic-go/code_new_test.go`.

## General in-view `C-s` jump search (2026-12-31)

`C-s` in Buffers, Code Overview, Key Bindings, and Code transcript views opens the shared
host search bar at the active pane modeline and performs an incremental
jump-search over the focused view itself (in addition to the existing editable
buffer search). `C-s` opens forward search and `C-r` opens backward search
from the origin row (or repeats inside an active search). Typing a literal,
ASCII-case-folded query moves selection to the first matching row at or after
(forward) / at or before (backward) the origin; `C-s`/`C-r` cycle matches in
the chosen direction without wrapping, stopping at the first/last match like
editable-buffer search (failed/red bar, current selection kept, opposite
direction recovers from there); `C-g` or `Escape` restores the origin selection
and scroll; `Enter` accepts and keeps the current match; `Backspace` edits the
query (returning to the origin when empty); `C-w` deletes the last query word;
any other key exits keeping the current selection and then runs normally.
View search is modal for cancellation: `C-g`/`Escape` cancel it before visual
text selection, context-menu, or pending-prefix handling (so a Code-buffer
search ends on the first `C-g` even with a selected range or open menu), and a
physical `Escape` routes to search cancel instead of quit handling; a selected
range still remains for a subsequent `Escape`/`C-g` after search closes. A
non-search key exits keeping the match and then runs normally; if that key is
unbound in the underlying view (for example habitual `C-f` in a read-only
list/Code buffer), the no-command shrug is suppressed and logged as
`host_key_empty ... reason=search_exit_noop` instead. After a valid exit
(`Enter` or a non-search exit key) the last non-empty term is remembered: with
the prompt empty, double `C-s`/`C-r` recalls that term and searches from the
current origin while skipping the current match row in the recalled direction;
`C-g`/`Escape` cancel does not overwrite the remembered term.
Current matches use the search-bar `prompt_border` highlight and other
occurrences in visible rows use `selection_bg`; failed searches still keep
those visible occurrence highlights instead of clearing them when the prompt
turns orange/no more matches are in the search direction. The shared search bar
draws the prompt query larger (adaptive up to 1.25x within the modeline row,
kept clear of the border for any line height/font zoom) and adds a full-width
prompt-coloured underline border like the prompt panels (`prompt_border`
normally, `SYN_ERROR` orange on failed search; logged as `prompt_scale` and
`underline_h`). Non-editable view-search bar state (`active`, query,
failed/current-match coordinates) is mixed into the active pane's dirty-row
scene hash so partial redraw repaints the modeline row when the prompt opens,
changes, fails, or is cancelled even if selection/scroll did not otherwise
change. Query text and row text are never logged.

- **Buffers**: host-local row fields (mode/name/path) respect the active `/`
  filter and only search visible rows; `f` is no longer a Buffers filter key
  (`/` is the only filter key).
- **Code Overview**: matches attention item rows (icon/title/message) and live
  session titles; selecting a match moves the overview selection and reveals
  it.
- **Key Bindings** (`C-h B` / describe bindings): searches the scrollable
  binding body rows (KEY/COMMAND/DESCRIPTION and Mode/Global section rows,
  excluding the pinned metadata rows) case-insensitively for any ASCII
  case (`f8` matches `F8`). `C-s` starts at the **top visible body row** in
  the pane and searches downward; `C-r` starts at the **bottom visible body
  row** in the pane and searches upward; the view's first/last binding rows
  are only the no-wrap bounds. It jumps the view scroll to the matched row,
  highlights occurrences, restores the origin scroll on `C-g`/`Escape`,
  supports `C-r` backward-open search, and stops at the first/last match
  without wrapping.
- **Options**: searches option rows' visible fields (name, display value,
  type, source marker; sensitive values remain redacted and unsearchable),
  excluding the pinned `Options  target:` header. `C-s` starts from the
  currently selected option and searches downward; `C-r` starts from the
  selected option and searches upward. Matches move the Options selection via
  its normal reveal/scrollbar path, highlight occurrences with `prompt_border`
  / `selection_bg`, stop at the first/last match without wrapping, and restore
  the origin selection and scroll on `C-g`/`Escape`.
- **Code transcripts**: the host sends an async `workspace-search` `lines`
  request for the focused Code view (literal, case-insensitive), routes the
  result back to the view-search state by request id, and applies the matched
  row with `code-row` `select` so service row selection and reveal stay
  authoritative; stale/cancelled results are discarded safely. Repeat keys
  cycle the returned row list; cancel restores the origin row via `code-row`
  select when an origin row existed.

Coverage: `host-wayland/tests/276-view-search.sh` (Buffers incremental
match/cycle/cancel/accept, `f` no longer filtering, `/` filter still working,
Code Overview attention+session matches, async Code transcript matches,
C-s/C-r/cancel/accept, no-wrap stop at the first/last match, C-r backward-open
search, no-match restore, rendered prompt-border highlight pixels in all three
views), plus updated `095-buffers-modehelp.sh` for `/`-only filter editing.
Window-only host state; service protocol/restore unchanged.

## Native top-bar Split icon (2026-12-31)

The native top bar adds Bred's split pane icon control immediately right of
Options and left of Calendar (order Attention → [Clock] → Options → Split →
Calendar → Assist → Restart → window controls; Attention remains leftmost and
still sits immediately left of Options when the clock is hidden). The glyph is
Bred `img/split.svg` (rounded square outline with a horizontal mid divider)
drawn procedurally by `host_draw_split_icon` in palette `text_primary` on
`status_bg`, with hover `background` fill, pointer cursor, `split` command
tooltip and font-zoom-scaled geometry/strokes. Clicking runs the new unbound
`easy split` command matching Bred's branch: fewer than two panes sends a
horizontal `pane split`; already split runs the existing `pane max` path
(including Assist close). Clicks are consumed (never topbar click-to-execute or
middle-click paste), the control logs
`split_control action=easy-split branch=split|max source=... ok=... x= y=
w= h=`, and `click-control split` drives it from scripts. At 800x400 default:
Attention x=520.80 (clock shown) or x=572.00 (clock hidden), Clock x=545.80,
Options x=597, Split x=622, Calendar x=647; hidden on narrow windows with the
existing control clamp. Host-only, no `logic-go`/protocol/restore changes.
Focused coverage is `host-wayland/tests/283-topbar-split.sh` plus
`host_unit_tests.c` split geometry/hit/zoom/ink/hover checks; updated `062`/
`277`/`279`/`223`/`116` geometry/order assertions and `073` overlay count.

## Native top-bar local-time clock (2026-12-31)

The native top bar draws a host-only local-time clock as 24-hour `HH:MM` in
the row-0 status bar, right-aligned with the titlebar control gap immediately
left of Options (or Split when Options is hidden); the Code Overview attention
indicator always stays leftmost, sitting immediately left of the clock when
visible (order Attention → Clock → Options → Split → Calendar → Assist → window
controls) and immediately left of Options when the clock is hidden. It
reserves a fixed 5-cell slot
(`HOST_TOPBAR_CLOCK_CHARS`, `WINDOW_CTRL_*` top/height, scaled by
`host_font_zoom_scale`/cell metrics), uses palette `text_primary` on
`status_bg`, hides on narrow windows/too-short windows with the control clamp,
and clips the left status text clear of the slot while shown. It is
non-interactive: no hit rectangle, hover, cursor or tooltip, and the clock text
is excluded from the visual-selection document; clicks in the slot fall
through to `topbar_click` -> A-x execute.

The interactive event loop wakes at the next whole-minute boundary
(`host_topbar_clock_wake_ms`), re-resolves wall-clock time, and sets
`redraw_needed` only when the displayed text/source/geometry changes
(`info host_topbar_clock shown=1 text="HH:MM" source=env|local env=... x=...
y=... w=... h=...`, hidden transitions `shown=0`). The row-0 scene/partial hash
and service view fingerprint include the clock so minute changes repaint row 0
without a full redraw. Deterministic script/scenario/PPM/frame/trace/exit-after
captures hide the clock so minutely-varying pixels never flake PPM/log
comparisons; `TRICH_TOPBAR_TIME=HH:MM` (strict `00:00`–`23:59`; invalid falls
back local and never logs the raw value) forces/fixes it for tests, following
`TRICH_CALENDAR_DATE`. Focused coverage is `host-wayland/tests/279-topbar-clock.sh`
(fixed-time dark/light PPM ink, env time change, zoomed geometry/ink growth,
click-through execute, narrow hide, invalid-env non-leak) plus
`host_unit_tests.c` parse/format/remaining_ms/resolve/enable/layout/sync/draw
checks.

## Code Assist sub list growth and scrollbars (M8-T83, 2027-01-01)

Code Assist fill sections (`Subagents`, `Subsessions`, and `Code Sessions`)
now measure total rows in a first content pass and allocate visible windows
from the exact remaining height after header/session/main/footer lines, padding
and end spacer using the real row-band geometry. The old six-row window is kept
as the floor when the pane is cramped; spare height grows lists past six up to
their natural counts, shared round-robin across active lists so short lists
release unused rows. Counts are total rather than capped at the old 32 cached
rows, only the visible slice is buffered, and rows past 32 are reachable by
scrolling. When the floor plus fixed content still exceeds the viewport, the
existing whole-Assist scroll fallback applies.

Each overflowing list draws a slim always-visible scrollbar in the sidebar's
right gutter, clipped to its section band (status_bg track, text_dim thumb,
text_primary on hover/drag; no arrow buttons so narrow sidebars keep their text
width). Clicking the track jumps, dragging the thumb scrolls, and wheel/script
section scrolling is unchanged. Pointer hits use a new
`HOST_SB_TARGET_ASSIST_SECTION` target (`pane=<section-key>`), logging
`host_scrollbar ... target=assist-section pane=<key>` plus existing
`host_assist_section_scroll`; drag start/stop is covered by
`scrollbar_drag action=start|stop target=assist-section pane=<key>`. Section
scrollbar visibility/hit/thumb geometry is exposed additively on
`host_assist_section` (`scrollbar=1`, `sb_x`, `sb_x1`, `sb_hit_x`,
`sb_hit_x1`, `sb_y`, `sb_y1`, `sb_thumb_y`, `sb_thumb_h`). The whole-Assist
mini bar remains when overall content still overflows; it is now interactive
(`HOST_SB_TARGET_ASSIST`, logging `target=assist`) and claims clicks inside the
window resize edge before compositor resize starts.

Coverage: `tests/289-code-assist-subs-fill.sh` drives 40 subagents and 8
subsessions through 800x600 (grow to 9/8 and fit, scrollbar PPM/thumb/track),
800x1200 (all 40 visible with no bar), 800x400 (6-row floor and both section
bars), 800x280 (whole-sidebar overflow bar click), track click and thumb drag
(target/state/no-leak/no-resize), and rows past the old 32-row cap; host-unit
4489/0 and focused `116`/`120`/`140`/`176`/`189`/`207`/`225`/`229`/`243`/
`245`/`257`/`260` PASS. Host-only; no service/protocol/restore changes.
