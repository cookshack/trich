# 161 — Editable modeline left label shows only the file name (right dir link stays)

Status: done 2026-12-25 — merged `193dc31` (rebased 6f561c3/93426bb onto 082da0d): `host_modeline_label` shows basename only for file-backed editable buffers (service+core) while preserving right dir link/geometry, scratch/output/Code/Dir/Markdown/special labels, modified/save/disk suffix, bounded UTF-8/control-safe basename; extended host_unit modeline label checks and 161-per-pane-modelines expectations, new focused `tests/191-modeline-basename.sh` service/core PPM/log redaction evidence + README/TEST-COVERAGE. Worker gates: build PASS, host-unit 1006/0 twice, 191 PASS twice, 161 modeline sections PASS then known pre-existing pending-157 zero-tab failure, 129/177 PASS twice, full check blocked by pre-existing 078 no-tab baseline. Lead post-rebase host-unit 1006/0 PASS, focused 191 PASS, canonical rebuilt fresh, tiers manifest 191 updated (206/156). Residual: surface opt-in depends on editable/core/service strings; 161 test zero-tab section pending 157 rewrite; 157 test renumbered to 193 to avoid 191 collision.
Priority: p1
Area: host modeline label formatting / editable file-backed buffer display
Verified against: main `082da0d` (2026-12-25; planner sync #82; 163 done `d8b2e4c`, 166 done `0ae213e`; in flight 155/157; ready 161/162/164/165/167/168; includes merged 156/113/107/129/154/160 bases)
Touches: `host-wayland/{host_render.c (host_modeline_label + modeline label selection in service/core render and modeline logs),host_internal.h if helper,README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,new focused modeline-label test,affected PPM tests,host_unit_tests.c}`; no logic-go service changes required (service keeps full buffer path); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **155** (active host editable output), **157** (in flight WIP `1577057`), **164** (palette/active-line/cursor), **165** (modeline bottom border), **167** (column indicator), **168** (close-x icon) — **Split required (named functions):** 161 owns `host_modeline_label` (and any basename helper) and the pane/core modeline label call sites/log label derivation (~11460/11699/14075); 165 owns `host_draw_modeline_row` fill/border; 168 owns `host_draw_modeline_close_icon` + close slot draw; 167 owns new column overlay draw/call; 164 owns palette/active-line/cursor draw; 155 owns output-view editable render/input; 157 owns tab-bar removal/geometry. Coordinate named function/test-hunk ownership or serialize; merged **129** modeline/close-x/Dir-header baseline preserve-only; Merged **107** (`0221e7e`) host_input/core isearch-exit baseline preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **162** (host_input/commands global routing), merged **163** (`d8b2e4c`) Assist-persist and **166** (`0ae213e`) tilde-path baselines preserve-only, merged **113** (`bb5e1c0`) runner baseline preserve-only, merged **156** (`419d7ff`) logic no-tabs baseline preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction (no raw path/token leaks beyond existing safe modeline logs), 124 palette baseline, 127/129 merged modeline contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

The left side of the modeline identifies the focused buffer. Owner feedback: an editable file buffer currently shows a directory path (or full path) there too, duplicating the right-aligned home-shortened dir link; the left label should be just the file name, while the right dir link remains the correct directory. Matches Bred's modeline split (`.edMl-file` file name left/centre, `.edMl-dir` directory link right).

## Current state

- Host modeline rendering (`host-wayland/host_render.c`): `host_modeline_label()` only strips a leading `<mode_name>:` / `<mode_name> ` prefix; it passes the remaining `name` through `host_modeline_append_text()` unchanged. Pane render picks `nm = ae->buffer_name ? ae->buffer_name : ae->title` (~11462-11467); core/no-service uses `v->buffer_name` (~11699-11705, ~16308). `host_modeline_dir_text()` already renders the home-shortened current directory right-aligned from `host_entry_current_dir`.
- Service editable buffers carry the opened path in `Buffer.Name` and expose it as entry `name`/view `buffer_name` (`logic-go/service.go:361`, `logic-go/views.go:1520-1531`), so an absolute/relative file path appears verbatim on the left. Bred oracle: `js/ed.mjs divMl(dir,name)` renders `divCl('edMl-file', name || '')` and `makeMlDir(dir)` separately (see `~/src/bred/js/ed.mjs:83-95`, `css/ed.css:49` `.edMl-file`, `.edMl-dir`).
- Scratch/builtin/output/special names (`*scratch*`, command titles, `Help: ...`, `Shell: ...`) and ` [disk]` suffix behavior must remain intact; non-path names must not be altered.

## Requirements

- For editable file-backed buffers (service and core paths), the modeline left label is the basename only (`strrchr(path,'/')+1`, no trailing slash edge; root/empty falls back safely to the existing name). Examples: `/home/matt/tmp/x/fruit.go` -> `fruit.go`; `sub/dir/notes.txt` -> `notes.txt`; `~/tmp/0/fruit` -> `fruit`.
- Keep the right-side dir link exactly as today (home-shortened absolute/current dir, 129 contract); do not remove or alter `host_modeline_dir_text` or geometry.
- Preserve scratch/unnamed (`*scratch*`, `(none)`), output/compile/shell command labels, Code/Dir/Markdown/special/utility view labels (only strip a dir prefix for file-backed editable buffers when the label is a path), modified `*`/save slot, `[disk]` suffix, and bounded UTF-8-safe/control-free truncation.
- Ensure logs remain bounded/redacted (log label should match visible basename semantics or keep a documented safe field; never leak secret tokens/raw env values).
- Update focused modeline label/geometry tests and PPMs that previously expected the path on the left; keep 129/161 geometry/hit/close/Dir-header assertions intact.

## Acceptance

- New/extended focused host test proving left label basename only for absolute/relative/nested/home-shortened editable buffers in service and core/no-service modes, right dir link unchanged, scratch/output/Code/Dir/special labels unchanged, modified/save/disk icon behavior unchanged, narrow/scale2/palette PPMs show filename only; `tests/161-per-pane-modelines.sh`, affected 129/177 tests, host-unit tests and `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS (focused twice; full once, document unrelated reruns).
- Evidence: PPM/log grep showing left label basename and right dir link for fixture file, no token/secret/path leak regression; report branch, commits, exact commands/results, docs updates, residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-161"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-161-modeline-basename "$WT" main`
  (reuse/reset if it exists; if the branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_render function ownership against **155/157/164/165/167/168**; coordinate named splits with the lead if those are active.
- Commit WIP after each compiling milestone; report branch, commit hashes, exact test commands/results, PPM/log evidence, docs updates, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
