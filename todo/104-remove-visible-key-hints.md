# 104 — Remove visible key-hint/legend text from host UI (VC log footer first)

Status: queued: ready — owner feedback 2026-12-24: remove visible key-hint/legend text (VC log footer first); 100/101/106/111/116/120/121/125/127/070 merged baselines; active 064 WIP `14dde0e`; no active 104 worker
Priority: p1
Area: host UI clean display / headers, footers, overlays, Assist
Verified against: main `ec9ea09` (2026-12-25; includes 070 merged `b628c8d..42a7704` + ec9ea09 112/070 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 WIP `14dde0e`)
Touches: `host-wayland/{host_vc.c,host_render.c,host_prompts.c,host_assist.c,host_special_views.c,host_internal.h,README.md,tests/138-vc.sh,tests/136-goto-picker.sh,tests/141-symbol-ux.sh,tests/129-code-mounts.sh,tests/095-buffers-modehelp.sh,tests/062-m6-session-attention.sh,test-headless.sh}`;
other host tests asserting visible status/header/footer strings as affected.
No logic-go/service/protocol/launcher/bench behavior changes (keep logs and
key behavior intact; only visible text/geometry changes).
Conflicts: **Hard deps:** none. **Hard file conflicts:** active **064** WIP `14dde0e` edits `host_processes.c/.h`/`host_commands.c`/`host_prompts.c`/`host_special_views.c` (Options overlay edit/reset)/`host_internal.h`/tests163 + option schema/profile checks/docs for top options; 104 owns visible key-hint/legend/header/footer text removal in `host_vc.c`/`host_render.c`/`host_prompts.c`/`host_assist.c`/`host_special_views.c`/`host_internal.h`/tests — named function/hunk split with 064's actual sections or serialize. Merged **070** (`42a7704`) symbol-overlay draw functions in `host_render.c`/`host_special_views.c` pointer parity/tests164 preserve-only baseline; split named overlay/footer functions if shared. **Split required (named hunks):** **103/105** VC view/keys vs 104 hint/footer text; **107** isearch render/status; **108** About link in `host_special_views.c`; **109** prompt paste/tests; **110** Assist pinned footer/link geometry; **117** pane chrome; **118** persistent special-view lifecycle; **119** host_input/wayland (production disjoint except README); **122** tab-bar draw; **124** palette/theme/options sections. Merged baselines **099/100/101/106/111/116/120/121/125/127/070** preserve key bindings, y/n button labels (not hints), prompt/overlay semantics, palette/geometry, symbol overlays, current-dir/modeline layouts, and tests. **Doc-only coordination:** README/PROTOCOL/test numbering/PPM baselines/test hunk merges/test-headless coordinator; lead integrates docs. **Parallel-safe with:** **098** (logic-only service production files disjoint), **107** (core/editkeys + host_input vs 104 host_render/host_vc/prompts; named host_render status split if shared; docs only), **113** (runner files disjoint; docs/timing coordination), **119** (host_input/wayland production disjoint except README), **124** logic/syntax/option fixtures only with schema/fixture coordination; host cards avoiding 104's production files or with named splits. Preserve all key bindings, prompt/overlay semantics, palette/geometry, redaction/non-leak, and y/n lowercase choice buttons. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
