# 155 — Host shell/compile (`scib`/compile) output views behave as regular editable buffers

Status: queued: ready (owner feedback 2026-12-25) — owner: "missing that compile/scib bufs are regular ed bufs that i can move around in with the edit commands and select text from as i do in ed bufs". Host output views currently dispatch output-only keys, render no cursor/gutter/selection, and reject editable pointer/keys; companion logic slice 154 makes output views editable service buffers. Make host render/input/prompts treat shell/compile output views as normal editable buffers (motion/edit commands, mark/selection, mouse selection, copy/paste/yank/clipboard, gutter/modeline cursor, point/mark fields) while keeping output diagnostics/rerun/busy-exit footer behavior.
Priority: p1
Area: host editable-surface render/input/selection/pointer/clipboard for output views / tests+docs
Verified against: main `1bffd95` (2026-12-25; planner sync #70; lead-ops 1d008a5 marks 149/134 merged pending fast-forward; 131/137/158/159 WIP; 160 branch base only; 150-157 queued)
Touches: `host-wayland/{host_input.c,host_commands.c,host_render.c,host_prompts.c,host_special_views.c,host_internal.h,README.md,TEST-COVERAGE.md,test-runline.sh,tests/128-shell-runline.sh,tests/139-prompt-editors.sh,tests/108-mouse-selection.sh if shared,test-editops.sh,new focused output-editable test,host_unit_tests.c}`; no logic-go service prod changes (companion 154 owns additive contract; coordinate/host tests fixtures); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** **154** (logic-go output editable buffer contract) — host implementation can start UI scaffolding using contract agreed with 154, but full functionality landed only after/alongside 154; pair or serialize; if 154 contract differs, adjust. **Hard file conflicts:** none active; merged **064/070/106/124/127** baselines; existing host output dispatch is read-only (`host_output_key`, `host_entry_is_output` branches in render/input/pointer/key dispatch, selection excludes output, apply guards reject output), `host_draw_dir` etc unrelated; **150** shellrun pane reuse changes output view placement/focus; **152** output busy/exit footer/modeline changes output geometry/modeline; **153** pointer cursor reset/hit; **156/157** remove tabs affect output view placement/layout; active **129/130/132/133** workers in flight; coordinate named hunk/test splits or serialize where same `host_render.c`/`host_input.c`/`host_commands.c`/tests overlap. **Split required (named sections):** merged **129** modeline + **132/133** Markdown disk popup share `host_render.c`/host_input/README/tests; 155 owns output surface editable mode/selection/cursor/render paths (not modeline layout beyond output mode indicator), named function split or serialize; **138** prompt panel, **139** function keys, **131** utility views, **134** clear echo, **136** Docker UI, **137** ruler, **140** profile go, **141** close all, **142-153** share host input/commands/render/prompts/README/tests in other functions — named ownership or serialize; **154** companion logic production disjoint; **098/130/132/135/154** logic slices production-disjoint; **113** runner disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **154** (companion; service files disjoint), **113** (runner disjoint), logic-only cards with named splits, host cards only with named function/test-hunk splits or after serializing (129/130/132/133 merged baselines). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, redaction, 124 palette baseline, 127/129 pending modeline geometry, 150/152/153/156/157 pending contracts, 106 cwd, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing that compile/scib bufs are regular ed
bufs that i can move around in with the edit commands and select text from
as i do in ed bufs". In Electron Bred, Compile and Shell modes inherit Ed
(`parentsForEm:'ed'`), so output buffers support all editor motions,
mark/point selection, keyboard/mouse selection, copy/cut/paste/yank/kill,
undo/redo/edit commands, self-insert, I-beam/text cursor over content,
normal modeline/gutter, while output stream/rerun/diagnostics/busy-exit
footer remain. Trich host treats output views specially: no cursor/gutter/
selection rendering, key dispatch goes to output-only `host_output_key`,
pointer cursor default read-only, editable edit commands reject; companion
logic-go 154 adds editable output buffer state/ops. This host slice makes
output views first-class editable surfaces matching editable buffer UX and
selection/clipboard/input behavior.

## Current state

- Host surface classification: `host_entry_is_output(e)` (`host_commands.c:
  657`) branches in:
  - `host_dispatch_key`/`host_apply_key_seq`: `host_output_key` handles only
    output navigation (`n`/`p` diagnostics, `g` rerun, `q` bury, `Enter`
    line error, `Space`/`Backspace`/`Up`/`Down` scroll page, maybe `shell
    interrupt` command) and returns `host_key_empty` for edit/motion keys;
    editable key paths (`host_service_editable_key_bound`, `host_apply_text_input`,
    editops service `key`/`apply`, mark/selection, clipboard commands) are
    gated off for output (`host_entry_is_editable` checks kind editable;
    `host_entry_is_output` read-only in README 2976/3024/3197); check every
    branch in `host_input.c`/`host_commands.c` that tests output vs editable.
  - Renderer `host_render.c` output branch (`is_output` at ~9215-9380):
    excludes output from `editable_gutter`, lexical syntax (`!is_output`),
    selection span (`ae->editable && !is_output`), cursor/gutter line
    rendering; draws lines raw with `text_primary` (or output colors) and no
    editable cursor cell/active line/gutter numbers/selection;
    `host_mode_info_for_entry` output sets mode Shell/Compile icon shell,
    no cursor/point/selection fields; `host_draw_modeline_row` generic; no
    gutter cols for output (`host_entry_gutter_cols` only editable?);
    pointer cursor `host_cursor_desired_kind` has `if (host_entry_is_output)
    return HOST_CURSOR_KIND_DEFAULT;` (`host_input.c:8046`); mouse click/
    drag selection `host_pointer_selection_*` likely requires
    `host_entry_is_editable`/buffer text; `host_service_selection_line`
    path excludes output; scroll/point `host_service_edit_point_state`
    requires `host_entry_is_editable(ae)` (`host_render.c:7611`).
  - Clipboard/edit commands: `host_cmd_clipboard`/`host_cmd_edit`/`host_apply_
    command`/`host_edit_send` route through service core editable buffer
    point/mark/selection; output rejected by service (`read_only_view`);
    host prompts/clipboard `A-w` copy etc gate on `host_entry_is_editable`
    or output safety; `host__apply` for text input on output ignored.
  - Existing output tests `test-runline.sh`, `128-shell-runline.sh`,
    `139-prompt-editors.sh`, `test-shell-compile.sh`, `050-m5.sh`,
    `101-messages.sh`, diagnostics tests (README 3024) assert output view
    `read_only`, `host_output` key actions, no edit, `g` rerun, `n/p`
    diagnostics, PPM; must update intentionally for editable behavior.
  - Bred Shell/Compile mode options: Ed parents means all Ed keys/commands
    (motions, mark/selection/copy/cut/paste/yank/undo/redo/insert/delete/
    newline/edit commands), mouse selection/cursor, modeline/gutter, point
    mark; Shell-specific overrides (`Enter` shell run, `ArrowUp/Down` history,
    `self insert`/`quoted insert`, `rerun command`, `line start`) and Compile
    overrides (`e`/Enter edit, `n`/`p` error jump, `o` edit in other pane) —
    preserve conflict precedence: Shell/Compile mode-specific keys override
    base Ed where Bred does (e.g. Enter in scib sends live input vs newline?
    owner asks compile/scib bufs editable; check Trich scib/shell capabilities
    and 152 busy/exit/footer; document key precedence for `g`/`n`/`p`/Enter
    vs editable semantics—output diagnostics/rerun keys should remain
    available via mode/command/script as Bred Compile n/p/e and Shell g
    rerun; `g` self-insert in editable would conflict Bred Shell mode
    `g` runs `rerun command` only when exited else self insert? Bred
    `selfInsert` intercepts g after exit yields rerun prompt; decide
    explicit parity mapping and tests).
- Companion logic 154 will make output view editable (`read_only_view`
  removed for edit/command role, additive point/mark/selection/
  editable fields, service key/apply edit ops, streaming preserve, rerun
  clear, restore no persistence). Host tests need fixtures against service
  contract.

## Requirements

1. **Render output views as editable buffers.** Effective output style:
   show normal text gutter/line numbers/active-line/cursor (if editable
   buffers have gutter; output currently no gutter? Check Bred shell/compile
   Ed buffer shows line numbers? Ed view likely no gutter? Bred CM editor
   has no gutter unless mode; inspect existing editable host gutter rendering
   rules and match editable buffer rendering for output: point/cursor cell,
   active line, selection highlight/mark/region, horizontal scroll, wrapped/
   long lines, line numbers if editable shows them or output default; lexical
   syntax highlighting? Bred Shell/Compile modes Ed CodeMirror with
   decorators for errors/file paths; output shell lexer/syntax can apply
   where appropriate but preserve output readability/diagnostics styling;
   mode name/icon Shell/Compile, cursor text I-beam over content, pointer
   selection state; gutter/scroll geometry and output diagnostics clear).
   Render point/cursor/mark/selection from service snapshot (154 fields) or
   host local editor state synchronized with service; avoid stale point/
   selection after stream appends/rerun/clear/scroll/focus; selection
   rendering uses same display cells/wide/tabs as editable; selection on
   output text allowed; click positions point (`view-point`/selection service
   or host editor commands) and drag selects; double/triple word/line
   selection if editable supports? Match editable selection semantics as
   feasible; hidden/unfocused split views show inactive cursor no selection/
   focus border; modeline/gutter modified indicator? Transient output edits
   should not show file-save dirty prompt; maybe output modified local flag
   visual optional documented; busy/exit footer/modeline from 152 not
   overlapped/clipped; content_rows/gutter columns adjust while preserving
   152 footer geometry and 129 modeline pending contracts.
2. **Input/commands/clipboard/selection parity with editable buffers.**
   While focused output view (shell/compile), route normal editable keys/
   text/commands through the same editable result/editops/service key path as
   editable buffers for edit/command roles: motion keys/arrows/C-a/e/b/f/n/p
   etc, word/line motions/selection extension, Home/End/Page? conflict with
   output scroll page vs editor page—match Bred/editable conventions and keep
   scroll keys via mode overrides as appropriate; insert/delete/backspace/
   newline/self-insert, `C-space` mark set/unset/exchange, region selection
   highlight, `A-w`/`C-w`/`A-y`/`C-k`/`A-d`/`Backspace word` etc clipboard/
   kill-ring commands operating on output buffer text + existing host
   clipboard mirror/paste; undo/redo (`C-_`/`C-x u`/`C-/` etc), edit commands
   (indent/comment/transpose/case/search?) as editable; mouse click/drag
   selection, shift-click? middle-click PRIMARY paste if 109 lands; copy/cut/
   yank with selection/mark, read-only role output (role read-only) keeps
   navigation/selection allowed? Bred read-only selection/copy should still
   work while edit rejected; preserve role rejection/no mutation for edits
   and host status/yell. Output-specific diagnostics navigation/rerun/bury/
   interrupt must remain accessible with documented mapping: Bred Compile
   `n`/`p`/`e`/Enter edit keys conflict with editable typing; use
   mode-specific/commands (e.g. `next error`/`previous error` commands,
   `g` rerun when exited, `q` bury, `shell interrupt` command, Enter behavior)
   preserving existing tests/README updates; ensure plain typing edits buffer
   when role allows instead of being swallowed; `run this line`/compile/scib
   outputs all behave identically, core/legacy paths if any.
   Host `host_entry_is_editable`/`host_entry_is_output` checks and gates
   audited across input/commands/pointer/render/prompts/clipboard/save/
   quit: output edits are transient (no save/revert file ops, no dirty file
   prompts, close discards like scratch? 141 close buffer all semantics),
   `save`/`C-x C-s` on output no-op/yell not writing disk; output view
   close/bury/split/pane/modeline tab etc consistent.
3. **Tests/docs/non-negotiables.** Add focused host editable-output test
   (real Wayland/script/rawkey + legacy/windowed service fixtures from 154
   contract) covering: focused compile/scib output cursor/point movement with
   arrows/C-a/e/f/b/word/W-M, Home/End, typing inserts, Backspace/Delete,
   newline, mark/region selection (C-space + move), keyboard/mouse drag
   selection rendering/PPM, copy (`A-w` internal/clipboard logs no text
   except existing policy) / cut / paste (`C-y`/clipboard) / yank/kill/undo/
   redo; output-stream append while editing/selection preserves point/
   selection/scroll per contract; rerun clears/rebuilds; diagnostics `n`/`p`
   command/key mapping; `g` rerun command/key precedence; `q` bury/close
   buffer/`shell interrupt`; invalid role edit rejected with no mutation;
   save/revert no file write/disk; PPM dark/light/modern/scale2/narrow/split/
   hidden-tab/footer 152, pointer cursor text/selection/reset 153, status/
   logs/redaction no raw secret/buffer text leak; affected existing output/
   runline/compile/selection/clipboard tests updated intentionally, docs
   (`host-wayland/README.md`, `TEST-COVERAGE.md`) explain output views are
   editable transient buffers with Shell/Compile key overrides and
   diagnostics/rerun access. Preserve C host + Go logic service split (host
   UI/input/render; 154 service buffer), canonical contracts, 075 path-
   attempt policy, role/capability checks, redaction, existing editable core
   semantics, output diagnostics/rerun/interrupt/bounds, 124 palette baseline,
   127/129/130/132/133/141/150/152/153/156/157 pending contracts via named
   splits; no logic-go production changes beyond 154; no option-schema/theme/
   benchmark changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused editable-output host test + affected `test-runline.sh`,
  `128-shell-runline.sh`, `139-prompt-editors.sh`, shell/compile tests,
  selection/clipboard/PPM tests and `make -C host-wayland check` (supported
  `HOST_TEST_JOBS`) PASS twice focused and once full (document unrelated
  flake rerun); logic-go tests PASS with 154; docs updated.
- Evidence: compile/scib output PPM/log shows cursor/gutter/selection/active
  line like editable buffer; keyboard/mouse motion/edit/selection/mark/
  clipboard/copy/cut/paste/yank/undo/redo work against service output
  buffer; stream append/rerun/diagnostics/rerun/bury/close/interrupt/save
  no-op/read-only rejection; pointer I-beam/text + selection drag; dark/
  light/modern/scale2/narrow/split/footer/busy-exit; no secret/buffer text
  leak; host commands/registry/describe-key updated; docs accurate.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-155"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-155-output-editable-host "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Pair with logic slice 154 contract; coordinate
  named hunk/test splits with in-flight 129/130/132/133 and host cards
  141/150/152/153/156/157. Commit WIP after each compiling milestone; report
  branch, hashes, tests, results, PPM/log evidence, residual risks.
