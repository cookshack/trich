# 125 — Uniform loose standard for display (non-editable / "div") buffers: `q` bury, `Space` page down, `Backspace` page up

Status: queued: ready — owner feedback 2026-12-24: "q should bury top, space
and backspace should page up and down. this must be a loose standard through
the entire editor; if a buf is a 'div' buf (we need a better name, as opposed
to an ed buf) then it must have q, spc, backspace." No active workers.
Priority: p1
Area: host key dispatch / display-buffer navigation / read-only surfaces / tests+docs
Verified against: main `4b0c00a` (2026-12-24; `host_processes_key` in
`host-wayland/host_processes.c` handles detail/log overlays, `c` full-command
toggle, `d` detail and `s m`/`s p` sort chords but has no main-table `q` bury,
`Space` page-down or `Backspace` page-up; `q`/`Space`/`Backspace` exist
individually in Dir (`host_commands.c`), VC (`host_vc.c`), Man/Options/Buffers/
Describe/About/Describe Command/Messages (`host_special_views.c`), rich
Markdown (`host_markdown.c`), and output (`host_commands.c`), with differing
page-step conventions/logging; `host_scroll_page_key_dir` matches only
C-v/A-v/Page_Down/Page_Up, not Space/Backspace; 063/111/116/121/124 merged or
in main; no active workers)
Touches: `host-wayland/{host_processes.c,host_processes.h,host_input.c,
host_commands.c,host_render.c,host_internal.h,host_special_views.c,host_vc.c,
host_markdown.c,host_assist.c if footer/body surface,README.md,
tests/131-top-processes.sh,tests/132-top-attribution.sh,tests/133-dir-root.sh,
tests/135-man-style.sh,tests/138-vc.sh,tests/140-assist-vc.sh,
tests/142-markdown-viewer.sh,tests/099-globalkeys.sh,tests/010-core-host.sh,
affected display-buffer PPM/log tests,new focused display-buffer-keys test}`;
optional `logic-go/view_ops.go` only if a display-surface page/bury reply needs
an additive documented field (no protocol/schema change unless validated); no
launcher/profile/container/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none isolated;
**split required** named sections with live cards touching shared host files:
**120** owns top procps layout, `c`/`M`/`P`/`1`/`m` toggles, cmdline/redaction
and scrollable-table scrollbar geometry in `host_processes.c`/`host_commands.c`/
`host_input.c`; 125 owns uniform display-buffer `q`/`Space`/`Backspace` key
dispatch and top main-table bury/page handlers (named function/hunk split in
`host_processes_key`, shared scroll helper, README/tests131/132 or serialize);
**121** last-tab hidden-bar state/geometry vs display-buffer key standard;
**118** persistent built-in buffer lifecycle/input; **103/105** VC view/keys
vs 125 audit; **104** host README/render/hint removal and display-buffer tests;
**106** cwd prompts/Assist; **107** host_input isearch dispatch vs own key;
**108/109/110/116/117/119/122/124** shared host_input/commands/render/internal/
special_views/assist/README/test hunks — assign named function ownership or
serialize. **Doc-only coordination:** README/PROTOCOL/test-numbering/PPM/log
docs/shared test hunks; lead integrates docs. **Parallel-safe with:** **098**
(logic service only; optional `view_ops` doc only), **113** (runner config files
disjoint; 112 capture quiet/serialize), cards whose production host files avoid
display-buffer key dispatch/scroll/README/test hunks. Preserve C host + Go
logic service split, canonical contracts, 075 path-attempt policy, role/
redaction rules, prompt/overlay precedence, y/n confirms and editable-core
bindings; do not turn display buffers into editable buffers. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make navigation consistent across every non-editable display buffer ("div
buf" as the owner calls it — final naming to be documented; working terms
"display buffer" / "non-editable view buffer", contrasted with editable "ed
buffer"): pressing `q` buries the buffer, `Space` pages down, and `Backspace`
pages up, everywhere a display buffer can be focused. The owner specifically
called out `top`: "q should bury top, space and backspace should page up and
down", and asks for a loose standard across the whole editor ("if a buf is a
'div' buf ... then it must have q, spc, backspace").

## Current state (verified on main `4b0c00a`)

- `host_processes_key()` (`host-wayland/host_processes.c`) handles detail/log
  overlays (`q`/Escape close overlay; Space/PageDown + Backspace/PageUp scroll
  overlay), `c` full-command toggle, `d` detail toggle, and `s m`/`s p` sort
  chords, but returns 0 for `q`, `Space`, `Backspace`, `Page_Down`, `Page_Up`
  on the main top process table. It has no bury path on the top view; `Space`/
  `Backspace` do not page the process table (main test rows/scroll state), so
  the owner's request is a concrete missing behavior.
- Dir (`host_dir_key` in `host_commands.c`) has `q` -> service bury,
  Space/Space token -> scroll by half-ish page, Backspace -> scroll back up;
  output buffers (`host_output_key`) and rich Markdown (`host_markdown_key`)
  support q/Space/Backspace; VC (`host_vc_key`), Man/Options/Buffers/Describe/
  About/Describe Command/Messages (`host_special_views.c`) each have local
  q/Space/Backspace branches with surface-specific page sizes (`host_vc_page_rows`,
  `vis_rows - 1`, etc.).
- Global `host_scroll_page_key_dir()` only recognizes C-v/A-v/Page_Down/
  Page_Up; Space/Backspace must be handled by each display surface branch, so
  any surface (currently top processes, future 118 persistent built-ins) that
  omits it falls through to shrug/no-op. Search/describe-key/A-x/script
  coverage and description/log wording are inconsistent across surfaces, and
  the owner notes the category itself needs a clearer name than "div buf".
- There is no central audit/test matrix asserting every display buffer has
  bury/page-down/page-up; existing PPM/log tests assert surface-local keys
  individually.

## Requirements

- Define a documented "loose standard" for all non-editable display/view
  buffers (Dir, top/processes, Markdown rich view, VC, Man, About, Options,
  Samples, Buffers, Describe Buffer, Describe Command, Messages, shell/
  compile/output buffers, and future persistent built-ins from card 118; Code
  cockpit/prompts/y-n confirms/editable buffers keep their own editing keys):
  - `q` = bury the current display buffer via existing safe bury semantics
    (`host_service_bury_action` for service views, special dismiss for host
    special views), never close/destroy/quit/discard state; single-buffer/
    no-context cases stay safe deterministic no-op with normal structured
    logs; overlays/modals keep their local q semantics (close overlay) and
    prompts/editable surfaces keep their editing bindings.
  - `Space` (both key names `Space`/` ` where applicable, plus existing
    Page_Down/PageDown/C-v aliases) = page down; `Backspace` (plus existing
    Page_Up/PageUp/A-v aliases) = page up in the focused display surface.
    Page steps follow each surface's legitimate viewport convention (loose
    standard: one page or near-page movement, bounded/clamped at top/bottom,
    never wrap or mutate content); use a shared helper where practical so
    viewport/scrollbar/hit-test/partial-redraw state stays coherent, without
    forcing identical page size on interactive overlays that need their own
    step. Page-down/page-up must work on top's main process table (excluding
    summary/header rows, cursor/selection/scrollbar/filter/sort preserved) and
    on every audited surface; repeat/idempotent at boundaries.
  - Keep existing surface bindings/aliases working (`Page_Down`/`C-v`,
    `Page_Up`/`A-v`, Dir's `q`/Space half-page conventions if intentionally
    retained); `q`/Space/Backspace must not be accidentally passed to the Go
    editable core for display buffers or trigger typing/no-op shrug.
- Top-specific: add main-table `q` bury top and Space/Backspace page up/down
  with bounded process-table viewport behavior, safe logs (`host_*_action`/
  `scroll` source/kind/rows/clamped, no process rows/filters/PIDs/cmdlines in
  logs), matching card 120's procps summary/table header geometry and
  scrollbar table-only viewport; coordinate `host_processes_key` hunk and
  shared scroll helper with 120 (named split or sequence) and preserve its
  `c`/`M`/`P`/`1`/`m` toggles and detail/log overlay q/scroll semantics.
- Naming/documentation: record the display-buffer category clearly in
  README/help/test docs (e.g. "display/view buffer (non-editable)" with a
  note that "div buf" was the owner's working term); do not rename broad
  code/API identifiers without lead/owner approval; update README display-
  buffer key table/describe-key/command docs and mapping for `q` bury / Space
  page down / Backspace page up across surfaces.
- Audit and tests: build a focused matrix test exercising every display
  surface focused via real/rawkey + script/service events for `q` (bury via
  service/host special, no close/mutation, safe single/no-op), `Space` page
  down, `Backspace` page up (including at bounds, with long enough content,
  header/overlay geometry, PPM/dark-light/scale/partial redraw as affected),
  and non-interference in editable buffers/prompts/y-n confirms. Add/extend
  affected surface tests (top 131/132, Dir 133, Man 135, VC 138, Assist 140,
  Markdown 142, global keys 099/test-keys) and update README/TEST-COVERAGE
  docs; keep logs redacted/structural.

## Acceptance

- Focused display-buffer-keys matrix plus affected host scripts pass twice;
  full `make -C host-wayland check` passes; focused logic checks only if
  additive protocol/display surface behavior changes.
- Evidence: per-surface audit table showing q bury / Space page down /
  Backspace page up works (real key/probe + PPM/log/scroll state), top main
  table q bury + page-up/down at top/bottom and with 120 header/scrollbar
  geometry, editable/prompt/y-n non-regression, dark/light/scale/partial-redraw
  checks, and no process data/secrets/PIDs/cmdline leaks in logs.
- Report branch, commit, exact tests/PPM/log evidence, any intentionally
  retained page-step differences, naming recommendation, and residual
  limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-125"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-125-display-buffer-keys "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- If 120 is active/in flight, split `host_processes_key`/scroll helper hunks by
  named ownership and leave 120's layout/toggle/scrollbar work intact; report
  branch, hash, tests/results, PPM/log evidence, and residual limitations.
