# 133 — Host prominent "Buffer modified on disk" popup for editable and rendered Markdown buffers

Status: done 2026-12-25 — merged `43656da` (WIP `92c5424` + `43656da`, rebased onto external 21ba3af; test renamed `166-modified-on-disk-popup.sh` because external 165-code-profile-defaults.sh took 165): host-only prominent Bred-style `Buffer modified on disk` popup for editable and rendered Markdown panes (geometry/draw/visual-hash/partial-full redraw, split pane independence, pointer precedence/body consume/button cursor/scale/narrow/tiny clipping, editable Revert/Overwrite with dirty-confirm/save overwrite, Markdown Revert/Reload no-write + denied/clean/from-buffer, hidden-tab, host_disk_popup bounded safe logs, script hooks, unit test); gates pre-rebase full `make -C host-wayland check HOST_TEST_JOBS=2` 109/109 PASS 100.6s; post-rebase focused 105/142/161/166 PASS + host-unit 196/0 PASS + 165-code-profile-defaults PASS; known baseline full host failure 080 `A-> first_line 109 != 110` from merged 130 Dir viewport pending host 129 modeline integration (main fails 080 before/after 133); merged ff-only, canonical rebuilt, `bin/trich-build --check` fresh; bench/test-tiers.json + TEST-TIERS.md + test-gate-selftest expected counts refreshed for 165+166 (181 full/133 fast, host 102/110).
Priority: p1
Area: host renderer/overlay + pointer hit-testing/actions + editable/markdown disk state / tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_render.c,host_input.c,host_commands.c,host_internal.h,host_markdown.c if markdown pane overlay hookup needed,README.md,TEST-COVERAGE.md,tests/105-file-change-guard.sh,tests/142-markdown-viewer.sh,tests/161-per-pane-modelines.sh if overlay/top geometry overlap,host-wayland/test-headless.sh,tests/host_unit_tests.c,new focused modified-disk-popup test}`;
no logic-go production changes in 133 (editable `modified_on_disk` exists;
rendered Markdown additive flag/watch contract is companion **132**);
no launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/
`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none — 133 (host slice) and **132** (logic-go New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize).
Markdown modified-on-disk/watch slice) are independently launchable split
slices sharing additive `modified_on_disk` contract; lead integrates both for
end-to-end Markdown popup. **Hard file conflicts:** none active; merged **076**
markdown viewer, **105** file-change guard (existing tests), **023** safe
quit/unsaved, **111** restore, **127** per-pane modelines, **124/064/070/112**
are preserve-only baselines. **Split required (named sections):** live **129**
(modeline/Dir-header/dir/close/mode-label) shares `host_render.c`/
`host_input.c`/`host_commands.c`/README/PPM tests in different functions; 129
owns modeline/Dir header, 133 owns buffer popup overlay/disk actions; named
function/hunk or serialize; live **131** (Describe Key/ASCII utility views)
shares host special/input/commands/render in different functions; 133 owns
disk popup, 131 owns utility views; named split or serialize; live **128**
(active-line/cursor palette) and **134** (clear echo on typing) and **137**
(ruler guide) share `host_render.c`/`host_input.c`/`host_commands.c`/README/
tests in different functions — named function/hunk/test ownership or
serialize; live **136** (Docker Containers/Details UI) shares host commands/
special/input/render in different functions; named split or serialize;
logic slices **098/130/132/135** production-disjoint (132 additive contract
coordination; docs/test numbering only); **113** runner files disjoint
(docs/test-numbering coordination). **Doc-only coordination:** README/
TEST-COVERAGE/PPM/test numbering/test-hunk merges; lead integrates docs.
**Parallel-safe with:** **132** (host vs logic production disjoint shared
flag contract), **098/130/135** (logic service production disjoint), **113**
(runner production files disjoint; docs/test numbering only), host cards
only with named function/test-hunk splits or after serializing. Preserve C
host + Go logic service split, canonical contracts, 075 path-attempt policy,
roles/capabilities/redaction, external file-change/save/quit safety, 127
modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing bred's clear 'modified on disk' popup
that shows prominently over the top of the buf when it's modified on disk
(text and markdown) ... i mean ed bufs and rendered markdown bufs both have
theis". Native currently only adds a quiet `[modified on disk]` status
suffix/modeline `[disk]` marker for editable buffers and silently auto-reloads
rendered Markdown. Add Bred's prominent in-pane popup for both editable and
rendered Markdown views.

## Current state

- Electron Bred (`~/src/bred/js/buf.mjs:627-653`, css `css/bred.css:
  1929-1958`): when `buf.modifiedOnDisk` becomes true, each view appends
  `.bred-info-w.bred-info-disk` into `.bred-info-ww` (in `.edWW` below the
  modeline) with warning text `"Buffer modified on disk"`, a hidden marker,
  and clickable buttons `Revert` (`data-run: Revert Buffer`) and `Overwrite`
  (`data-run: Save`) by default; `.bred-info-w` draws prominent red /*
  nb3 */ border-top 1px, border-left 6px, color, fill background, padding,
  centered/absolute over top of buffer content; when flag clears the popup
  is removed. Bred's `ed.mjs` save conflict still prompts
  `File has changed on disk. Overwrite?`; Revert invokes revert-buffer.
- Trich host currently: `host_input.c` focused status appends
  ` [modified on disk]` for editable; `host_render.c` modeline appends
  ` [disk]`/sets `disk=1`, logs `host_disk_indicator`; `host_input.c`
  `File has changed on disk` inline save-overwrite prompt and existing
  revert-buffer command/save guard paths; tests `105-file-change-guard.sh`
  cover status/prompt/PPM indicator and clean/overwrite/revert/flag-loss;
  `142-markdown-viewer.sh` covers Markdown viewer; markdown service watcher
  currently auto-reloads silently (companion 132 changes it to flag
  `modified_on_disk` and defer to explicit reload/revert). No prominent
  popup/overlay and no pointer action targets.
- Service entry already carries `modified_on_disk` for editable views;
  companion 132 adds additive rendered Markdown `modified_on_disk` on the
  view/entry and clears it on `markdown revert/reload`.

## Requirements

1. **Prominent in-pane modified-on-disk popup (editable + rendered Markdown).**
   When a pane's editable buffer or rendered Markdown view has
   `modified_on_disk` true (from service editable flag or companion 132
   additive Markdown flag), draw a clear popup/banner prominently over the
   top of that pane's buffer content below the pane top line/modeline (Bred
   `.bred-info-w.bred-info-disk` analogue): warning text
   `Buffer modified on disk` (or equivalent clear wording) with warning
   marker, high-contrast error/emphasis styling using active palette
   (top border + thick left accent + fill background + readable warning
   text; no unreadable light/dark colors), centered/anchored top without
   erasing/hiding modeline, Dir header, tab bar, status line, or content
   beyond deliberate overlay; visible/dismissed per pane independently in
   splits; works scale2/narrow/tiny/windowed/hidden-tab/dark/light/modern
   themes; appears on flag transition and hides on clear/close/revert/
   overwrite/save/quit/detach; no popup on clean buffers, own saves, or
   from-buffer Markdown previews.
2. **Actions like Bred.** Render clickable popup buttons (pointer hit-testing
   with scale/pane clipping, cursor pointer) matching Bred defaults for
   editable buffers: `Revert` (runs existing safe revert-buffer path for
   that pane/buffer; dirty confirm preserved) and `Overwrite`/`Save` (runs
   existing save path; preserves `File has changed on disk. Overwrite?`
   prompt/dirty safety and service overwrite semantics; full write requires
   appropriate role/capabilities). For read-only rendered Markdown show
   applicable Revert/Reload action(s) (existing `markdown action:"revert"/
   "reload"`/revert-buffer, no source write/overwrite) — e.g. Revert/Reload
   buttons; owner action semantics/logs safe. Popup click targets/actions
   take precedence over underlying buffer content/link/prompt/modeline
   clicks; rest of buffer remains usable and point/selection/scroll stable
   outside popup; keyboard/command alternatives preserve existing
   revert-buffer/save/markdown reload paths; activate buttons by pointer and
   script hooks where needed; logs additive bounded `host_disk_popup`
   show/hide/action evidence without raw contents/secrets/tokens/paths beyond
   safe bounded forms; read-only/denied actions structured/safe.
3. **State/layout/hash/docs/tests.**
   Wire overlay draw into service pane and core-local pane draw paths
   (editable and rendered Markdown; use existing `modified_on_disk` flag and
   132 contract; if 132 not merged yet fallback to its documented contract
   field; coordinate tests). Include popup visibility/geometry/state in
   visual hash/partial-full redraw parity/pane-local damage; scrolling/
   modeline/Dir header/Markdown links/selection/pointer geometry account for
   overlay priority; popup must not leak stale pixels after clear. Keep
   existing `[modified on disk]` status/modeline `[disk]`/logs as additive
   indicators unless docs choose concise behavior; update
   `host-wayland/README.md` + `TEST-COVERAGE.md` (Bred popup layout, show/
   hide/actions, editable vs markdown, safety/redaction).
   Update/extend tests: `tests/105-file-change-guard.sh` (editable popup
   show/pixels/hit/click Revert clears/Overwrite conflict prompt/clears/clean
   no popup/status still correct), `tests/142-markdown-viewer.sh` + companion
   132 contract tests (markdown source changed flags popup, Revert/Reload
   clears/popup gone; no silent reload), `test-headless.sh`/PPM checks,
   host unit tests/geometry/hit, new focused split editable+Markdown
   modified-on-disk popup test; dark/light/modern/scale2/narrow/tiny/split/
   hidden-tab/modeline geometry, partial/full redraw parity, token/path/
   source-content non-leak, no false popup on clean/own save/from-buffer
   preview.
4. **Non-negotiables.** Preserve C host + Go logic service split, canonical
   `.state`/`.frame`/`.trace`/PROTOCOL contracts, 075 path-attempt policy,
   role/capability checks, secret/token/path/content redaction, 105 save
   conflict/overwrite/revert/quit/close safety, 127 per-pane modelines,
   editable/read-only behavior; no logic-go production edits, no launcher/
   bench/option-schema/theme-engine changes and no `LEDGER.md`/`STATUS.md`/
   `DECISIONS.md` edits.

## Acceptance

- Focused `tests/105-file-change-guard.sh`, `tests/142-markdown-viewer.sh`
  (plus companion 132 contract fixtures), new focused popup test PASS twice;
  affected modeline/split tests PASS; `make -C host-wayland check` (supported
  `HOST_TEST_JOBS`) PASS once with unrelated flake rerun documented.
- PPM/log evidence: editable and rendered Markdown panes show prominent
  modified-on-disk popup text/borders/geometry on external change, remain
  visible until action/resolve, hide on Revert/Reload/Overwrite/clean; click
  Revert/Overwrite/Reload actions work with existing save conflict prompt and
  safe logs; pointer precedence over links/modeline/content; split panes
  independent; dark/light/modern/scale2/narrow/tiny/windowed/hidden-tab PPMs;
  partial/full redraw hash parity; no false popup; token/path/source-content
  non-leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-133"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-133-disk-popup "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Do not edit logic-go production (132 owns
  Markdown modified_on_disk/watch contract). Respect named ownership splits
  with host cards 128/129/131/134/136/137 if active.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, residual risks.
