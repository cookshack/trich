# 076 — Native markdown viewer parity: Enter renders markdown, `e` edits source

Status: done 2026-12-24 — merged `c67c56a3c` (bounded stdlib GFM/CommonMark parser/render model h1-h6/paragraphs/breaks/emphasis/strong/strike/inline code/fenced+indented code/blockquotes/nested+ordered/task lists/aligned tables/rules/images/links/autolinks/raw HTML/escapes/caps; additive `kind:markdown`/`surface:markdown` read-only rendered view with lines/spans/links/anchors/headings/code_blocks/truncation, ops `markdown` open/render/view/rich/edit/reload/revert + `markdown-link` internal anchor/relative render/external structured response/errors, Dir Enter renders + `e` source reuse preserving unsaved, rich/view current unsaved render, read-only apply/save/undo rejection, view-range support, close/path/ring/restore only validated relative source_path re-render/refresh watcher safe missing/binary/oversized fallback; host `host_markdown.c` palette light/dark scale/partial redraw hash + CSS-compatible fences/fallback, keys `e`/`r`/`g`/revert/link select/open/`q`, commands rich/view/markdown link/edit/reload, pointer hover/click argv-only xdg-open safe scheme/status logs, script hooks, mode metadata; PROTOCOL/README/TEST-COVERAGE/samples/README/sample.md + `142-markdown-viewer.sh`; lead gates: logic-go 59/59 PASS 22.5s incl stage 59 + Go 268 tests, focused 18 host scripts incl 142/Dir/editor/syntax/theme/scale/CSS/VC/Assist/symbols x2 PASS, full host 86/86 PASS jobs4 77s unit 101/0 after unrelated default-jobs8 113/118 timing flakes (113 focused x2 PASS); worker m5 check pre-existing baseline failures only (m5-perf/m4 panes/m5-workflow phase4) reproduced on base; residual no rendered drag-select/copy, no raw agent markdown schema, xdg-open dependency, relative links workspace/samples-confined via link_escape, fenced CSS follows 078)
Priority: p1
Area: markdown viewer / rich document surface / Dir Enter + editor toggle
Verified against: main `4b8eb60d3` (2026-12-23; 045/049/075/033/082/088/089/090/091/094 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `logic-go/{views.go,view_ops.go,service.go,restore.go,PROTOCOL.md,README.md,new markdown parser/render model if service-owned,*_test.go,*check.mjs}`;
`host-wayland/{host_render.c,host_special_views.c or new host_markdown.c,host_commands.c,host_input.c,host_internal.h,wayland-host.c,README.md,tests/*.sh}`;
`samples/{sample.md,README.md}`; `m4`/`m5` checks if
their workflow/help expectations change.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 059 owns logic-go `views.go`/`view_ops.go`/`service.go`/`restore.go`/`PROTOCOL.md`/`README.md`/`test.sh`; active 036 owns host `host_render.c`/`host_input.c`/`host_internal.h`/`wayland-host.c`/host tests/README; wait/clear or explicit split; 048/094/089/090/091 merged baselines. **Doc-only coordination:** README/test numbering; coordinate styled spans with 038, restore with 059/061. Preserve C host + Go service split and canonical `.state`/`.frame`/`.trace` fixtures. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Match Trich's nice markdown reading experience in trich: opening a
markdown file from Dir with Enter (for example `samples/sample.md` via
`A-x samples`) shows a rendered read-only markdown view, and pressing `e`
switches to editing the source text. Today every markdown file opens only as
plain editable syntax-highlighted text.

## Current state (verified on main `e0fc26818`; code unchanged on `132cd4d96`)

- Electron Bred has `ext/rich/rich.mjs` (marked-based renderer): `js/open.mjs`
  and `js/dir-ops.mjs` route markdown mimes to `rich.open(path)`, creating a
  `Rich` buffer with `view` mode and icon, and `ext/rich` binds `e` to
  `edit` (open the source path for editing) and `C-c A-r` to `revert buffer`;
  markdown editable mode binds `C-c C-c` to `rich`. `ext/rich/rich.mjs`
  renders headings h1-h6, paragraphs/emphasis/strong/strike, inline code,
  fenced code blocks, blockquotes, ordered/unordered/nested lists (including
  ordered `start`), GFM task items with disabled checkboxes, tables with
  alignment/header cells, rules, links, images, raw HTML via sanitizer, and
  line breaks; `ext/rich/rich.css` styles the rendered classes.
  `ext/samples/samples/markdown.md` is the reference sample.
- The older Rust prototype has a std-only GFM/CommonMark parser/layout in
  `native/src/markdown.rs` and `native/src/markdown_view.rs` (plus
  `rich_links.rs`) with headings, paragraphs, code blocks, quotes, lists/tasks,
  tables, rules, HTML, links/anchors, math, wrapped display lines/styles, and
  `e` edit mode in `native/src/main.rs`; it is not part of trich.
- Native-next has no markdown parser/renderer/view: `logic-go` view kinds are
  `editable`, `external-stream`, `listing`, `output` (`views.go`), host
  `host_render.c` only syntax-highlights markdown lexically, and
  `samples/sample.md` currently tells users opening a sample uses
  a normal editable buffer. `samples/README.md` documents
  `sample.md` as "Markdown (lexical fallback)".
- Man rendering (card 038) is the closest native precedent for a styled
  read-only document view, but 038 is still queued and its style spans are
  pending; design markdown styling to share/coordinate that palette/span
  approach without taking a dependency on unmerged 038 internals.

## Requirements

1. **Open/render UX:**
   - Enter on a markdown file in Dir (extensions `.md`, `.markdown`, `.mdown`,
     `.mkd`, case-insensitive; samples dir included) opens a rendered markdown
     view in the current pane/tab (and honors split/open-in rules and focused
     pointer/script commands), not raw editable text. Keep existing non-markdown
     Enter behavior unchanged.
   - Provide a command (`view`/`rich`; show in `A-x`, help, and profile
     bindings) to render the current editable markdown buffer; `e` in the
     rendered view switches to an editable buffer for the same path (reuse an
     already-open editable view/buffer for that path instead of creating a
     duplicate if practical; preserve unsaved edits and focus/pane/tab
     semantics; no content loss). Do not make `e` an accidental destructive
     edit of the read-only rendered view.
   - Rendered view is read-only for text edits (edit/undo/save must not mutate
     its display model; source edits happen in the editable buffer), supports
     normal scroll/point/selection/pointer and focus/tab/pane/max/close, and
     exposes a clean visible title/icon/status (e.g. `Rich: sample.md` or
     `Markdown: sample.md`) with no debug labels. Re-read/revert or watch the
     source file so external changes do not leave stale content (document the
     chosen refresh semantics; `C-c A-r`/revert equivalent if provided).
   - Clicking/activating links: https/mailto external URLs safely open via the
     existing URL/browser path (no shell interpolation); relative markdown/file
     links open the target (markdown target renders, other editable targets
     open/edit, anchors jump within the document); broken/escaping links show
     a safe error/no-op. At minimum link spans must be visible and internal
     anchor/keyboard link navigation documented; never execute raw HTML/scripts.
   - `samples` sample flow works in headless Weston and real display: open
     samples Dir, Enter on `sample.md` renders it, `e` edits the source and
     existing edit/save/samples behavior remains intact (preserve `@samples`
     alias/read-only and card 075 path policy as applicable), and
     `samples/README.md`/`sample.md` text describes rendered-Enter + `e`.

2. **Markdown parsing/rendering model:**
   - Implement a deterministic bounded parser/render model in trich
     (prefer stdlib Go in the context service for parsing/layout and host-side
     styling, or a documented C renderer if justified; no Node/Electron runtime
     in native, no network, no new CGO dependency). Support the Trich/GFM surface
     above: headings h1-h6, paragraphs, soft/hard line breaks, emphasis/strong/
     strike, inline code, fenced and indented code blocks (with info/lang),
     blockquotes, nested ordered/unordered lists and ordered `start`, GFM task
     items, tables with alignments/header/body, horizontal rules, links,
     images/alt text, raw HTML kept safe (literal/muted or sanitized; never
     executed), escapes/entities, and autolinks; math pass-through if adopted
     should follow `ext/code/md.mjs`/Rust parser behavior. Plain fallback for
     malformed input/binary/oversized files with deterministic caps
     (bytes/lines/width/spans/table cells) and no crashes/hangs/OOM.
   - Rendering must work at light/dark theme, scale 1/2, narrow/wide panes,
     wrapping and horizontal overflow; headings/emphasis/code/quotes/tables/
     lists/links must be visually distinct (PPM/token or style-span evidence),
     with syntax coloring for fenced code where practical reusing host syntax
     highlighting. Preserve canonical `.state`/`.frame`/`.trace` output for
     existing editable/Dir/Code fixtures; new view fields/surface contract must
     be additive and documented in `PROTOCOL.md`/README (view kind/fields,
     open/render/restore behavior, read-only errors, link/anchor/search
     behavior). Coordinate with 038's styled-span model where compatible.

3. **Layout/restore/agent/script integration:**
   - Rendered markdown is a normal pane/tab/layout view (multiple markdown
     views allowed; duplicate/split/tab/focus/close/history behave like other
     structured views; restore reopens/re-renders from source path or safe
     fallback if missing/changed; never persist raw file contents/secrets in
     restore/traces/logs). Decide/document whether it is a new view kind or a
     documented read-only surface in the existing taxonomy; update
     `close-buffer`/`focus`/`tab`/`pane`/view-range/scroll/restore/agent-cli
     behavior coherently. If a service op is needed, expose script/agent-cli
     semantics or document `raw` coverage without breaking 072.
   - Add deterministic script/command hooks for tests (e.g. `open-markdown`/
     `rich`/view scroll/link activation/e edit) and document keys/commands in
     `host-wayland/README.md`/help; no conflicts with existing Dir `e`/Enter,
     View-mode keys, or `C-c C-c` bindings.

4. **Tests/docs:**
   - Service/parser unit/check coverage: every block/inline feature, nested
     lists/tasks/tables/alignment, escapes/entities, malformed/unclosed
     fences, HTML safety, links/anchors, caps/large input, deterministic
     layout, and no crash/secret leak; register in `logic-go/test.sh`.
   - Host headless Weston: samples Dir Enter on `sample.md` renders styled
     view, `e` opens editable source and edits/saves, `view`/`rich` command
     from editable markdown, read-only typing/undo/save no-op, link activation
     and anchor jump, scroll/pointer/selection/PPM light+dark/scale/partial
     redraw, multi-view/split/tab/close/restore, malformed/binary/oversized
     fallback, token/non-leak; focused tests twice + full host check once.
   - Update `PROTOCOL.md`, `logic-go/README.md`, `host-wayland/README.md`,
     `samples/README.md`, `sample.md`, and `m4`/`m5` checks if the samples
     workflow assertions change.

## Acceptance

- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  PASS (new markdown checks listed).
- Focused markdown/samples/Dir/editor host tests PASS twice;
  `make -C host-wayland check` PASS once (report timing/JSON).
- `node m5/check.mjs --with-workflow` (or documented lead-approved
  scope) PASS; canonical `.state`/`.frame`/`.trace` fixtures unchanged except
  explicitly recorded additive view fields.
- Demonstrate samples Dir Enter -> rendered markdown -> `e` -> edit/save and
  link/anchor/large-input/HTML-safety behavior with PPM/log evidence. Report
  branch, commit hash, commands/results, parser/view-kind decision, restore
  policy, and residual limitations. No `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
  edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-076"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-076-markdown-viewer "$WT" main`
  (reuse/reset it if it already exists).
- Read `ext/rich/rich.mjs`/`rich.css`, `native/src/markdown.rs`/
  `markdown_view.rs`, `samples/sample.md`, `host_special_views.c`
  Man/Samples patterns, and current view/restore checks before coding.
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one trich commit; report branch, hash, tests/results, evidence,
  and residual risks.
