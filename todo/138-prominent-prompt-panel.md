# 138 — Prominent Bred-style prompt panel above the buffer (Compile Command example)

Status: done 2026-12-25 — merged `3756468` (rebased commits `dccd7cc`/`5fef495`/`0b6ec12` + lead follow-up `3756468` fixing `host_pane_content_rows(h,p)` signature after 129; focused test renamed `167-prompt-panel.sh` since 165/166 taken): host-only prominent Bred-style prompt panel above buffer — compile/shell and other editable prompt kinds open multi-line panel at pane top with icon/title (`Compile Command in <dir>`), full-width distinct-fill input row with visible editor cursor selection/horizontal scroll, content rows shift down and cancel restores baseline, under-row suggestions/recents/mounts including empty-under compatibility, pointer cursor/click placement/suggestion activation/header+outside absorption, top-status visible prompt debug suppression while log-safe status retained, y/n/goto compose, split/narrow/tiny/scale2/dark/light/modern/windowed/hidden-tab PPMs, redraw parity and bounded safe logs; README/TEST-COVERAGE + 115 overlay click coordinates + `tests/167-prompt-panel.sh` + unit geometry checks; post-rebase gates: focused 139/086/111/167/097/092/115/129/080/161/166 PASS, host-unit 277/0 PASS, full `make -C host-wayland check HOST_TEST_JOBS=2` PASS rc0 111 selected jobs=2 wall 115.7s; merged ff-only onto 7ec6106, canonical host rebuilt, `bin/trich-build --check` fresh; bench/test-tiers.json+TEST-TIERS.md+selftest+README refreshed for 167 (182 full/134 fast, host 103/111) in next ops commit).
Priority: p1
Area: host prompt presentation / inline prompt panel geometry + render + pointer/input / tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_prompts.c,host_render.c,host_input.c,host_internal.h,host_commands.c if prompt/status wording,README.md,TEST-COVERAGE.md,tests/139-prompt-editors.sh,tests/086-open-prompts.sh,tests/111-code-prompt-history.sh,host-wayland/test-shell-compile.sh,tests/097-yn-prompt.sh/tests/092-modind-cg.sh if prompt visibility assertions,other affected prompt/PPM/status tests,new focused prominent-prompt test,host_unit_tests.c}`;
no logic-go service/restore/PROTOCOL production changes (compile/shell command submission stays existing service requests; prompt is window-owned transient editor per 087);
no launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **087** prompt real editors, **100** y/n inline prompt, **097** inline goto-line prompt band, **124** palette/theme, **127** per-pane modelines, **064/070** host baselines, **106/116/120/121/125/126** preserve-only baselines. **Split required (named sections):** live **129** (host modeline/Dir header/close/mode-label/content-row geometry) shares `host_render.c`/`host_input.c`/`host_prompts.c`/`host_internal.h`/README/PPM tests in different functions; 129 owns modeline/Dir header, 138 owns editable prompt panel geom/draw/content-shift/pointer; coordinate pane content_y0/content_rows inset additions (`host_pane_render_rows`/modeline/Dir header) — named function/hunk split or serialize; live **133** (modified-on-disk popup overlay) shares overlay/content-shift/pointer priority in `host_render.c`/`host_input.c`; 133 owns disk popup, 138 owns prompt panel; define draw/z/pointer priority and named function/hunk split or serialize; live **131** (Describe Key/ASCII utility views) shares `host_input.c`/`host_commands.c`/`host_special_views.c`/status; 131 owns utility views/key capture, 138 owns editable prompt presentation; named function hunk split or serialize; live **134** (clear echo on input) shares input/status; 134 owns clearing dispatch, 138 owns prompt panel drawing/geometry; named split or serialize; live **128/136/137** share host_render/input/commands/internal/README/tests in other functions — named ownership or serialize; logic slices **098/130/132/135** production-disjoint (docs/test numbering only); **113** runner files disjoint (docs/test-numbering coordination). **Doc-only coordination:** README/TEST-COVERAGE/PPM/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/130/132/135** (logic-only service slices), **113** (runner production files disjoint; docs/test-numbering only), host cards only with named function/test-hunk splits or after serializing. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, 087 prompt editor/history/suggestions, 100 y/n inline prompt, 097 goto-line band, 127 modeline geometry, 124 theme baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "make the prompt really prominent in trich,
like it is in bred. eg for C-c c Compile it will open above the buf, it will
be multiple lines that cause the buf to shift down (that makes it easier to
notice). it will have a little icon and the 'Compile Command in [dir]' text
and the input field takes a whole line and it's own color (bg/fill i think)
so it's clear that it's the input. input field also has a cursor like ed bufs,
so it's clear i'm there and editing."

## Current state

- Electron Bred compile (`~/src/bred/js/shell.mjs:645-654`):
  `Prompt.ask({ nest: 1, text: '🔨 Compile Command in ' + p.dir,
  hist: compileHist }, runText)`. `js/prompt.mjs` nested prompt
  (`Prompt.ask` nest around lines 432-460/ensurePromptBuf/showNest) prepends
  `.bred-prompt-ask-nest-w` into the parent view above buffer content:
  `css/bred.css` `.bred-prompt-ask-nest-w` has `border-bottom: 1px solid
  var(--clr-nb0); padding: 0.5rem; background: var(--clr-fill)`; it contains
  a real nested pane/prompt editor buffer whose modeline has
  `bred-prompt-ask-nest-ml-icon` (little command icon) and
  `bred-prompt-ask-nest-ml-text` (title text, e.g. 🔨 Compile Command in
  dir); the editor input line is full-width with its own editor background
  (`css/bred.css` `.edW`/`.edMl` fill, prompt attract border-bottom
  `--clr-nb0` 1rem, prompt-buf-ww padding) and a normal editable cursor
  (`.cm-cursor` `point-current`); suggestions/history sit in
  `.bred-prompt-under` below. The panel takes multiple rows, shifting the
  buffer content down so it is easy to notice; opening C-c c compile shows
  it above the current buffer. Other `Prompt.ask`/`Prompt.open` prompts use
  same prompt editor/modeline/input styling (generic open prompt uses
  `bred-prompt-buf-ww bred-prompt-attract` + icons arrow-up/down/right and
  under suggestions; prompt buffers disable ruler/minimap/etc).
- Trich host currently renders editable prompts primarily as a single-line
  top status/bar string (`host_input.c` `build_status_raw`:
  `Host prompt [<kind>]: ...`, visible status cleaned `host_prompt_display_
  cleanup`; `host_render.c` top `draw_status`), while y/n confirms have an
  inline band at top of active pane shifting content (`HOST_CONFIRM_INLINE_
  ROWS`/`host_prompt_band_geom`/`draw_confirm_dialog_overlay`), goto-line has
  an inline band (`draw_goto_line_band`), file prompts have
  `draw_file_prompt_overlay` suggestions; prompt editing/key/history/paste/
  suggestions are already real slice-editor backed (087/139/111/086). There
  is no prominent multi-line prompt panel above buffer content for
  compile/shell/open-file/etc, no icon/title row, no distinct full-width
  input field background, and no inline input cursor cell drawn for regular
  prompts. `host_prompt_band_geom` currently only handles y/n/goto-line
  inline bands; `host_prompt_overlay_*` covers pickers/suggestion overlays.
  Existing tests 139/086/111/test-shell-compile assert prompt logs/keys and
  some status/PPM behavior; 092 asserts no visible `Host prompt [` status
  text; `README.md` ~5120 documents y/n inline band content shift.
- Service current dir for compile/shell prompt text is available via
  `host_prompt_dir`/spec 106 active buffer cwd (`Host prompt [compile] in
  <dir>` logs use current dir); compile prompt currently opened via
  `C-c c`/command `compile` (check keymap), shell command in buffer via
  `C-c` prompt/command `shell command in buffer`; compile/shell history
  separate (111), current dir shown in service output cwd metadata.

## Requirements

1. **Prominent multi-line prompt panel above buffer (editable prompts).**
   Render editable window prompts (at minimum `compile`, `shell command in
   buffer`/shell, `open-file`, `open-dir`, `save-as`, `create-file`,
   `dir-filter`, `dir-chmod`, `dir-link`, `code-prompt`/`code-steer`,
   `goto-line`/search/man/etc as appropriate; keep picker-only overlays,
   y/n inline confirm, and file-suggestion/list overlays working) as a
   prominent panel docked at the top of the active pane above the buffer
   content, NOT a single-line top-bar status. Panel takes multiple rows
   (header/title row + full input row + optional suggestion/under area) and
   shifts the pane's buffer/page content down by the panel height inside
   the pane (Bred `.bred-prompt-ask-nest-w` prepended above content),
   adjusting content_y0/content_rows/modeline/Dir header/processes/Markdown/
   Code/output/editable scroll, pointer content hit geometry, and
   service/core render paths; split panes shift only the active/owning pane;
   enough visible panel on tiny/narrow panes without crushing buffer (clamp/
   scroll), hidden-tab/tabless/scale2/zoomed layout correct; preserve top
   status bar (no visible debug `Host prompt [kind]` prefix/text; log-safe
   status/logs keep diagnostic structure as existing tests need; status/echo
   outside prompt still works; y/n/goto-line inline bands compose cleanly
   with prompt panel priority/shift).
2. **Header icon + title + full-width input field + editor cursor.**
   Panel header row: small appropriate icon (compile: hammer/gear/
   `HOST_MODE_ICON_SHELL`/`compile` glyph using existing icon/vector/font
   fallback, not a missing glyph) + visible title text:
   for compile exactly `Compile Command in <dir>` (using current compile
   cwd/buffer dir displayed safely bounded/escaped, matching Bred; no raw
   secrets/tokens; logs/redaction rules preserved), other kinds get clear
   kind-appropriate title (e.g. `Shell Command in <dir>`, `Open file`,
   `Open directory`, etc. — no `Host prompt [compile]:` debug prefix).
   Input row: full-width field spanning the panel/pane width with its own
   distinct background/fill color from panel/background/buffer (using active
   palette tokens, e.g. Bred `.edW`/prompt bg/fill vs panel fill, readable
   dark/light/modern; maybe accent border), clearly marked as the input;
   render prompt text/cursor inside it with a visible editor-like cursor
   (2px/cell cursor block/bar using `pal->cursor`, positioned at exact
   `host_prompt_cursor` display column, horizontal scroll/clip and UTF-8
   handling like editor, selection/mark if supported) so it is clear the
   user is editing; cursor cell/hit matches prompt editor state/blink policy
   if existing editor uses blink; long text scrolls/horizontally clips
   within input row; placeholder/history/suggestion rows display safely
   below input (existing suggestions/completions/mounts/recents overlays
   preserved, not obscured; optional under area expands panel and shifts
   buffer further, bounded/scrollable). Preserve 087 prompt editor editing
   semantics (insert/delete/word/case/transpose/mark/yank/kill/undo/redo/
   quotes/UTF-8/paste/history/recents/prefixes/C-g/Escape/Enter), prompt
   command/dir/history logs, redaction (log-safe no secrets/tokens, prompt
   text logs follow existing policy/redaction), and click/pointer hit
   geometry within the moved panel: clicking input positions cursor,
   clicking suggestion/overlay buttons performs existing actions, clicks
   outside panel absorbed/underlying content not hit while prompt active.
3. **Geometry/logs/hash/docs/tests.**
   Add/extend host prompt panel geometry (e.g. `HostPromptPanelGeom` or
   extend band geom) shared by draw/pointer/hit/content-shift; include
   content shift in pane render/login (`host_prompt_panel`/band log fields
   pane/x/y/w/h/content_shift/header_row/input_row/font/cursor columns),
   visual hash/partial-full redraw damage parity, per-pane clip, scroll/
   resize/modeline/Dir header offsets; update `host_prompt_band_geom`/
   `host_pane_render_rows` or equivalent content inset cleanly without
   breaking y/n/goto-line/file overlay behavior. Update README/
   TEST-COVERAGE prompt UI docs (prominent panel, compile example, colors,
   cursor, shift/hit, compose with y/n/goto). Update/extend prompt tests
   139/086/111/test-shell-compile/097/092 and affected PPM tests where
   visible prompt presentation intentionally changes, preserving all
   behavior/redaction assertions; add focused test covering: C-c c compile
   opens prominent panel above editable buffer with content shifted down
   (pixel/PPM/log geometry), icon + `Compile Command in <dir>` title, full-
   width input row distinct bg/fill color, editor cursor pixels/position
   tracking typing/arrow/mid-text insert/horizontal scroll, typing/
   history/completion/paste/Enter submit/C-g/Esc cancel, compile/shell
   distinct history, other editable prompt kinds (open-file/save-as/dir-
   filter/code-prompt) panel parity, suggestions/under lists/mounts,
   split/narrow/tiny/scale2/dark/light/modern/windowed/hidden-tab PPMs,
   y/n/goto-line compose, pointer hit/cursor/click, partial/full redraw
   parity, token/secret/path non-leak.
4. **Non-negotiables.** Preserve C host + Go logic service split, canonical
   `.state`/`.frame`/`.trace`/PROTOCOL contracts, 075 path-attempt policy,
   role/capability checks, secret/token/path/content redaction, 087 prompt
   editor behavior, 100 y/n inline prompt, 097 goto-line band, 127 modeline/
   per-pane geometry, 124 palette/theme baseline, 106 current-dir prompt/
   compile context; no logic-go production/new protocol prompt state (prompt
   remains window-owned transient and never enters service buffers/restore);
   no launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/
   `STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused `tests/139-prompt-editors.sh`, `tests/086-open-prompts.sh`,
  `tests/111-code-prompt-history.sh`, `host-wayland/test-shell-compile.sh`,
  new focused prominent-prompt test PASS twice; affected
  097/092/PPM/prompt tests PASS twice; `make -C host-wayland check`
  (supported `HOST_TEST_JOBS`) PASS once with unrelated flake rerun
  documented.
- PPM/log evidence: compile prompt panel above buffer shifts content down
  (content_shift/pane geometry), header icon + `Compile Command in <dir>`
  text visible/bounded, input row full width with distinct bg/fill palette
  pixel evidence, editor cursor pixels/column track typing/cursor movement/
  horizontal overflow, prompt keys/history/suggestions/submit/cancel all
  preserved, other editable prompt kinds panel parity, split/narrow/tiny/
  scale2/dark/light/modern/windowed/hidden-tab PPMs, y/n/goto compose,
  pointer/click/cursor hit geometry, partial/full redraw parity, no visible
  `Host prompt [kind]` top status text while log-safe logs still structured,
  token/secret/path non-leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-138"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-138-prominent-prompt "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Do not edit logic-go production. Respect
  named ownership splits with host cards 128/129/131/133/134/136/137 if
  active (coordinate content-row geometry with 129 and overlay priority with
  133).
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, residual risks.
