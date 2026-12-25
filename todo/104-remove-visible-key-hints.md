# 104 — Remove visible key-hint/legend text from host UI (VC log footer first)

Status: done — already present on main via `edc4045` ("Remove visible host key hints and legends (todo 104)"), confirmed ancestor of assigned base `af4c730`; worker 104 audit on `af4c730` found no remaining production changes needed (clean worktree, no new commit). Sites confirmed removed: VC second key footer/`footer_keys`, goto/workspace-symbol/references overlay legends, code-new mounts header and Code picker key legends, Assist Prompt/Permission/Question/Attention/Keys hints, About `Options buffer (A-x options)`, process-detail scroll key line; Describe Key/Cmd binding data, prompts instructions, CLI help and README keymaps retained intentionally. Lead note: merged 160 context menu adds its own menu item shortcut metadata per card 160 requirements; 155 must not reintroduce hint/legend text. Worker gate on `af4c730`: build PASS, 11 affected host scripts PASS twice (12.5s), host-unit 886/0, full `make -C host-wayland check HOST_TEST_JOBS=4` PASS; no branch commit.
Priority: p1
Area: host UI clean display / headers, footers, overlays, Assist
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_vc.c,host_render.c,host_prompts.c,host_assist.c,host_special_views.c,host_internal.h,README.md,tests/138-vc.sh,tests/136-goto-picker.sh,tests/141-symbol-ux.sh,tests/129-code-mounts.sh,tests/095-buffers-modehelp.sh,tests/062-m6-session-attention.sh,test-headless.sh}`;
other host tests asserting visible status/header/footer strings as affected.
No logic-go/service/protocol/launcher/bench behavior changes (keep logs and
key behavior intact; only visible text/geometry changes).
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` top/options overlay/host_commands/host_prompts/host_special_views/host_internal/test163), **070** (`42a7704` host_render symbol-overlay functions/host_special_views pointer parity/test164), **099/100/101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named hunks):** live **103/105** VC view/keys vs 104 hint/footer text (`host_vc.c`/tests138); live **107** isearch render/status; live **108** About link in `host_special_views.c`; live **109** prompt paste/tests; live **110** Assist pinned footer/link geometry; live **117** pane chrome/`host_render.c` overlay/render hunks (named 070 overlay functions vs 117 pane chrome vs 104 hint/footer text, split named sections); live **118** persistent special-view lifecycle; live **119** host_input/wayland (production disjoint except README); live **122** tab-bar draw; merged **124** (`9b339c1`/`6f90141`) palette/theme/options baseline.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test numbering/PPM baselines/test hunk merges/test-headless coordinator; lead integrates docs. **Parallel-safe with:** **098** (logic-only service production files disjoint), **107** (core/editkeys + host_input vs 104 host_render/host_vc/prompts; named host_render status split if shared; docs only), **113** (runner files disjoint; docs/timing coordination), **119** (host_input/wayland production disjoint except README) (merged **124** palette/theme baseline preserve-only); host cards avoiding 104's production files or with named splits. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve all key bindings, prompt/overlay semantics, y/n lowercase choice buttons (labels not hints), palette/geometry, redaction/non-leak, and merged 064/070/100/101/106/111/116/120/121/125/127 behavior. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Remove visible "this key does X" hint lines, parenthetical key legends and
footer cheat-sheets from native host UI so views show their content and
meaningful state only (electron Bred-like clean display). Owner specifically
called out `vc log` showing `n/p hunk  Enter open  g refresh  q bury  Esc close`.

## Current state (verified on main `782c9d443`)

- `host_vc.c` always draws a second footer line
  `"n/p hunk  Enter open  g refresh  q bury  Esc close"` (`foot2`, visible
  in diff/status/log/info whenever `total_rows >= 4`), and mouse hit-testing/
  logs label that row `footer_keys`; first footer line has useful hunk/file/
  status counts.
- `host_render.c` overlay headers still include key legends:
  `"Goto definition  (%d candidates, Enter open, Esc/C-g cancel)"`,
  `"Workspace symbols  (%d symbols, Enter open, Esc/C-g cancel) ..."`,
  `"References  (%d results, Enter open, Esc/C-g cancel) ..."`.
- `host_prompts.c`: code-new mounts header includes
  `"Mounts (%d/%d)  Tab: ...  Space: toggle  Enter: create  Esc: cancel"`;
  session picker title includes `"%s  (%d items, Enter select, Esc/C-g cancel)"`.
- `host_assist.c`: `"Attention: %d pending (C-x g next, C-x a show)"` and
  `"Prompt: active (C-x v steer)"` still carry key hints; README says earlier
  cleanup removed parenthetical key legends from Buffers/Switch/Options/Help/
  search etc., but these remaining sites were missed.
- `tests/138-vc.sh` asserts `footer_info` and `138-vc` PPM geometry; other
  tests (`095`, `062`, `129`, `136`, `141`, `test-headless`) assert visible
  header/status/PPM strings and need intentional updates. CLI `trich-host
  --help` text and README keymap documentation are not visible UI and should
  remain.

## Requirements

- Audit all visible host UI surfaces (VC diff/status/log/info footers, goto/
  workspace-symbol/reference overlays, session/attention/execute/search/
  mounts/file/other prompts+overlays, Assist rows, Options/Buffers/Man/About/
  Describe/Messages/VC status headers/footers, top/modeline/help) and remove
  key-hint/legend/cheat-sheet text: no "Enter open", "Esc/C-g cancel",
  "n/p hunk ...", "Tab: ... Space: toggle ...", "(C-x g next, C-x a show)",
  "(C-x v steer)", "(Up/Down select, Enter open, Esc cancel)" or equivalent
  parenthetical key legends. Keep concise titles, counts, summaries, state
  words, actual content, and necessary labels; key bindings and input behavior
  remain unchanged and are discoverable via `describe-key`/A-x/docs.
- For VC specifically: remove the second key-hint footer row (and `footer_keys`
  display/hit region); keep the useful hunk/file/commit/status summary row and
  body geometry/scrollbar without an empty row/gap; update pointer hit-testing
  and logs/tests (`footer_info`/`footer_keys` reasons accordingly).
- Reflow/adjust header/footer geometry where removing text changes truncation,
  row counts, PPM ink and hit-tests; keep bounded/UTF-8/truncated markers,
  dark/light/scale PPM parity, token/path/page-text redaction, and no
  service/protocol/state mutation.
- Update README visible-display wording and affected tests/PPMs with complete
  intentional expectation changes; preserve y/n action buttons (`yes/no/cancel`
  with emphasized first letter) and actual button labels elsewhere; do not
  add replacement hint lines. Add/strengthen regression assertions that no
  visible string/log render contains the removed key legends on the audited
  surfaces.

## Acceptance

- Focused VC and symbol/prompt/assist/buffers tests twice; full
  `make -C host-wayland check` passes; PPM/log evidence includes
  VC diff/status/log/info, goto/workspace-symbol/references, session picker,
  attention, code-mounts and Assist before/after clean headers (no key-hint
  text), plus dark/light/token non-leak checks.
- Report branch, commit, exact tests/PPM/log evidence, list of removed hint
  sites, and any intentionally retained UI text.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-104"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-104-clean-ui-hints "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
