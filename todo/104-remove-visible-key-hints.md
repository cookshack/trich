# 104 — Remove visible key-hint/legend text from host UI (VC log footer first)

Status: queued: ready — owner feedback 2026-12-24: VC log/footer is telling
the owner what keys do; remove that everywhere in the visible UI.
Priority: p1
Area: host UI clean display / headers, footers, overlays, Assist
Verified against: main `782c9d443` (2026-12-24; host VC view, symbol overlays,
buffers/options/search/assist status strings present; 069 merged `ccb8c9c89`)
Touches: `host-wayland/{host_vc.c,host_render.c,host_prompts.c,host_assist.c,host_special_views.c,host_internal.h,README.md,tests/138-vc.sh,tests/136-goto-picker.sh,tests/141-symbol-ux.sh,tests/129-code-mounts.sh,tests/095-buffers-modehelp.sh,tests/062-m6-session-attention.sh,test-headless.sh}`;
other host tests asserting visible status/header/footer strings as affected.
No logic-go/service/protocol/launcher/bench behavior changes (keep logs and
key behavior intact; only visible text/geometry changes).
Conflicts: **Hard deps:** none. **Hard file conflicts:** none with active
**099** (099 top sort/process commands/input/tests131-132; 104 host hint/legend
display files incl host_vc/render/prompts/assist/special_views, tests062/095/
129/136/138/141/test-headless; disjoint production/tests except README doc-
only) or active **111** (logic restore/service only; 104 host-only).
**Split required (not hard)** where shared large host files overlap queued
cards by different sections: merged **101** (`f160d4391`) owns Man heading draw/palette in
`host_render.c`/`host_internal.h` — 104 owns visible key-hint/legend/header/
footer removal hunks; assign named split or serialize. Queued **103/105** own
VC diff/log logic/view/key actions in `host_vc.c`/commands/input/tests138 —
104 owns hint/footer text/geometry removal; named split or serialize.
Queued **107** owns isearch exit/search status in host_input/render; split if
render/status overlaps. **108** owns About global config link in
host_special_views; split render/special-view hunks. **109** owns pointer/
PRIMARY clipboard/prompt paste; split prompt/test hunks. **110** owns Assist
pinned footer/link geometry; 104 owns hint text removal in assist; named split
or serialize. **115** owns symbol `A-g` command table/tests141; only shared
test141 hunk/test numbering doc-only (production disjoint). **116** owns Dir
rows/header in host_render/commands/input; split host_render hunks. **117**
owns pane top-bar chrome in host_render/internal; split palette/draw hunks.
**118** owns built-in persistent buffer lifecycle/special-view render/routing;
split named hunks or serialize. **119** owns touchpad scroll host_input/
trich-host; production disjoint from 104 except README. **Doc-only
coordination:** README/PROTOCOL/test numbering/PPM baselines/test hunk merges;
lead integrates docs. **Parallel-safe with:** merged **099** (`14e3bfa26`), active **111**,
queued **114** (samples/tests096/142 disjoint production), **115** (production
host_commands/input/tests141/136/099 vs 104; test141 hunk/doc coordination
only). Preserve all key bindings, prompt/overlay semantics, palette/geometry,
redaction/non-leak, and y/n lowercase choice buttons (card 100 merged; emphasized
`y`/`n`/`c` letters are button labels, not a hint line). Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
