# 160 — Bred-style right-click context menu

Status: done 2026-12-25 — merged `eff5601` (squash of `a7ed699` onto `af4c730`, preserving 153 cursor reset + 151 spell/154 output changes; original branch `agent/trich-todo-160-context-menu` retained): host-only native Bred-style right-click context menu at clicked pane/buffer with item model, pointer/keyboard dismissal, disabled/enabled state, Cut/Copy/Paste, Spell Check Word via 151 click routing, Run Line/Code Shell/Other Pane via 150 contracts, parent/bury, split/narrow/tiny/scale2/palette geometry/PPM parity, partial/full redraw, focus/resize/view-close invalidation, redacted logs/token non-leak, host unit helpers, tests/184-context-menu.sh + README/TEST-COVERAGE docs. Lead gate on rebased tree: host-unit 984/0 PASS, focused `184-context-menu.sh` PASS twice (9.6s/7.4s), affected 073/081/128/139/184 PASS; canonical host/Go rebuilt and `bin/trich-build --check` fresh. Residual: devtools-only items (Inspect/Dom/Annotate/Hex) intentionally omitted/disabled per card; full host suite on final merged main pending round gate.
Priority: p1
Area: host pointer/context menu overlay + action dispatch + commands/key capture / tests+docs
Verified against: main `ca92e4c` (2026-12-25; planner sync #77; 153/154/160 WIP; 155-157 queued)
Touches: `host-wayland/{host_input.c,host_render.c,host_internal.h,host_commands.c,host_prompts.c if context prompt/paste,host_special_views.c if Dir/About/utility targets,host_assist.c if Assist target,host_markdown.c if link target,host_vc.c if Annotate,host_platform.c if pointer button/cursor handling,wayland-host.c,README.md,TEST-COVERAGE.md,tests/*.sh,test-headless.sh,test-keys.sh,new focused context-menu test,host_unit_tests.c}`; `logic-go/` only if an additive command/query op is required for e.g. Annotate/run-code-at-coords (prefer existing commands/service ops; coordinate named `service.go`/PROTOCOL split with 098/154/156); no option-schema/theme/benchmark changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124/064/070/106/116/124/127/129/130/131?/133/135/136/138/139/140/141/142/144/145/147** baselines (131 utility views/150-159 are queued siblings); **151** Spell Check Word at click is the context item consumer — 151 owns spell backend/check command, 160 owns the menu item/click routing and invocation; **150** Run This Line/Code in Shell/Other Pane shares shell-run actions; **154/155** editable output commands; **133** modified-on-disk popup overlay pointer precedence; **153** pointer cursor reset/hover hit state; **156/157** tab removal changes parent/bury/tab context geometry; **141** close buffer/bury semantics; **138** prompt/panel overlay geometry; **134** clear echo/status; **148** Assist layout/pointer hits; **128** active-line/cursor palette (in flight) shares renderer colors; **143** Dir sort logic (in flight; no host menu changes expected). **Split required (named sections):** active **128/143/146/148** host renderer/input/prompts/tests in other functions — 160 owns context menu popup structure/draw/hit/action dispatch/right-button event; named function/hunk/test split or serialize; **151** owns spell-check command/backend, 160 invokes `spell check word at click` from menu; **150** owns shell-run placement/reuse, 160 owns menu action names/pane target; **153** owns cursor kind/reset, 160 owns context-menu cursor state and right-click press; **133/138** own their overlays/prompt panel, 160 owns context menu overlay stack precedence; **157** owns tab bar geometry removal; **131** Describe Key buffer may include context menu commands; **134/136/137/140/141/142/145/146/147/149/152/154/155/156/158/159** share host input/commands/render/prompts/README/tests in other sections — named ownership or serialize; **098/113/130/132/135/156** logic service slices production-disjoint except named additive service/PROTOCOL/test docs. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), logic-only cards with named service/PROTOCOL/test splits, host cards only with named function/test-hunk splits or after serializing. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, secret/token/path redaction, 058/062/063 safe-action boundaries, 124 palette baseline, 127/129 modeline geometry, 133 popup/pointer precedence, 153 cursor contracts, split pane/focus/bury/ring behavior, and existing input/selection/drag/paste semantics.
## Goal

Owner feedback (2026-12-25): "missing breds right click menu". Electron
Bred binds right click (`context` event) to `Cmd.add('context menu')`
(`js/bred.mjs:640-659`, `Em.on('context', 'context menu')` at `js/bred.mjs:1435`),
opens `win.context` built in `js/win.mjs:27-175`: a pane-targeted
`.bred-context` overlay positioned at the click point (clamped to the window),
with mode-specific `mode.context` items, parent (`⋀`) / bury (`⟱`) icon
actions, Cut/Copy/Paste (enabled by editable/selection/clipboard state),
Spell Check Word (spell check word at click), Run This Line In Shell / Other
Pane (+ Run This Code In Shell / Other Pane when code is under the pointer),
Annotate for git-tracked files, Hex when enabled, and Inspect Element/Dom
And Css Right (Electron devtools). Trich currently ignores right-click
context events entirely. Add a native host context menu matching the
user-visible Bred behavior while avoiding direct host git subprocesses or
unsafe actions.

## Current state

- Bred `js/bred.mjs:640-659`: `context menu` command prevents default,
  opens `win.context` at `we.e.x/y`, records `lastContextClick`, clamps
  against window bounds (`rect.height + y > innerHeight`,
  `rect.width + x > innerWidth`), and sets `lastContext`.
- Bred `js/win.mjs:27-175`: `context0` creates item name + key hint and
  disabled state when command not found; `appendContextMode` appends
  `p.buf.mode.context` list/function items; `makeContext` adds:
  `contextLineIcons` parent/bury; `addCopy` Cut/Copy/Paste with enable
  checks (`p.view.ed`, selection, clipboard); `appendSpell` Spell Check
  Word (`spell check word at click`); `appendRun` Run This Line In Shell /
  Run This Line In Other Pane and (when `WodeAt.codeAtCoords`) Run This Code
  In Shell / Run This Code In Other Pane; for file buffers tracked by `git
  ls-files --error-unmatch`, Annotate (`Vc Annotate`); Hex when
  `Ext.get('hex')`; `appendStep` Inspect Element / Dom And Css Right.
  `context.open` remembers `context.pane = Pane.holding(target)` so actions
  run against the clicked pane's buffer even if it is not current; clicking
  an item dispatches through `data-run` / `data-path` with that pane.
- Bred `js/Em.mjs:309-393` handles menu item clicks (`data-run`,
  `data-path`/`data-line` links), Escape/outside click closes context;
  `.bred-context` CSS is in `css/bred.css` (find exact classes).
- Trich `host_input.c` pointer button handling checks `BTN_LEFT`/`BTN_MIDDLE`
  only (`host_input.c:8158-8163` and middle-click paths), no `BTN_RIGHT` /
  context menu overlay; `host_commands.c` has command registry,
  pane-relative hit helpers, shell-run/spell-absent/VC commands; no
  context-item model or pointer target capture.

## Requirements

1. **Right-click opens a native context menu at the pointer.**
   - Handle Wayland `BTN_RIGHT` press/release without leaking into left
     select/drag/click/hover, paste/primary, prompt submit or point movement
     (do not move buffer point/cursor on right-click; Bred's wode view
     explicitly prevents right-click point move).
   - Position a host-drawn `.context`/menu overlay at pointer with window
     clamping, menu width/height determined from visible items, scale/zoom/
     narrow/split geometry; draw border/fill/elevation, item rows with
     name + key hint (`bred-context-item`, `bred-context-kb`), disabled
     styling, separators (`bred-context-line`), hover/active highlight,
     icons (parent/bury), scroll if menu taller than window, and partial/
     full redraw + visual hash/damage/PPM parity across palettes/themes.
   - Capture the clicked pane/view/buffer/target at open; menu commands
     execute against that clicked pane even if focus/current pane differs;
     clicking inside menu must not change underlying selection/point;
     outside click, Escape/C-g, focus loss, resize/scroll/close invalidates
     and closes safely; pointer hover/click hit testing is exclusive with
     popup/modeline/prompt precedence.
   - Log/status/script hooks for context open/select/action/cancel with
     bounded redacted metadata (no secrets/tokens/raw file contents).

2. **Bred-compatible items and state.**
   - Mode/surface-specific `context` items mapped to host command registry
     applicability/keys; disabled items shown disabled (no command
     execution) with correct key hints; unsupported/unavailable items
     omitted or disabled per Bred enable rules.
   - Parent and bury icon actions (map to existing pane parent/bury/ring
     operations; `parent`/`bury` commands/semantics; preserve focus/pane
     targeting).
   - Cut/Copy/Paste enabled per editable/selection/clipboard state, route
     through existing host/service editops/clipboard/PRIMARY semantics
     (respect 109/126/145/155 contracts; never touch output/special
     read-only buffers unless their editable contract allows it).
   - Spell Check Word at click invokes `spell check word at click` (card
     151; when 151 is not merged, include disabled/placeholder only if
     command absent — do not implement spell backend in 160).
   - Run This Line In Shell / Run This Line In Other Pane and, when code at
     click coords (per syntax/line classification), Run This Code In Shell /
     Run This Code In Other Pane; invoke existing shell-run service requests
     with correct source/pane/other-pane placement (card 150 semantics; no
     host shell execution).
   - Annotate item for file buffers tracked in git: derive via existing
     read-only VC/service contract (argv-only service git, no direct host
     subprocess if policy requires; async refresh/nonblocking, bounded
     timeout, no blocking serialized loop); omit for non-file/untracked/
     error/unsupported; action opens VC annotate view with safe redaction.
   - Hex item only if a real hex viewer command exists (otherwise omit and
     document; do not add fake stub).
   - Inspect Element / Dom And Css Right are Electron devtools-specific:
     document omission in native (or map to an explicitly named safe
     diagnostic only if lead approves; do not expose unsafe host actions).
   - Optional mode context items: audit Bred `mode.context` declarations
     (Dir/Describe Key/etc) and cover relevant host surfaces (Dir rows,
     Markdown links, Assist/VC/top rows, prompts) with safe command names.

3. **Keyboard/script/docs/tests.**
   - Expose context menu command (e.g. `context menu` / `open context
     menu`) for A-x/profile/script/describe-key parity; right-click path
     independent of keymap; Escape/cancel; Enter click activation; item
     keyboard navigation only if consistent with host menu/overlay keys
     (document exact Bred parity or scope).
   - No mutation/no seq on open/cancel/disabled item; selection/point
     preserved on open/cancel; action closes menu and performs exactly one
     command/request; error paths surface safe status/yell.
   - Update `host-wayland/README.md`, `TEST-COVERAGE.md`, test numbering;
     add focused context-menu tests for open/position/clamp/scale/narrow/
     split, item set/enabled/disabled/key hints, clicked-pane targeting,
     parent/bury, Cut/Copy/Paste enable matrix + action, spell/run-line/
     run-code/annotate command dispatch (mock/service fake where applicable),
     right-click no point/selection move, dismissal/outside/Escape/focus/
     invalidate, overlay pointer/cursor precedence, partial redraw/hash/
     PPM across dark/light/modern palettes, log redaction/non-leak, script
     hooks; update affected pointer/VC/runline/Assist/Dir tests and
     `host_unit_tests.c`.

4. **Non-negotiables.** Preserve C host + Go logic service split, canonical
   `.state`/`.frame`/`.trace`/PROTOCOL contracts, 075 path-attempt policy,
   role/capability checks, secret/token/path/content redaction, 058/062/063
   process/safe-action boundaries, no new host shell/git subprocesses unless
   already allowed by policy, 124 palette/theme baseline, 127/129 modeline
   geometry, 133 popup/pointer precedence, 153 cursor contracts, existing
   left/middle input/selection/drag/paste semantics, and no
   `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- New focused context-menu test PASS twice + `make -C host-wayland check`
  (supported `HOST_TEST_JOBS`) PASS once with any unrelated flake rerun
  documented; affected pointer/runline/VC/Assist/Dir tests PASS.
- PPM/log evidence: right-click open/menu geometry/clamp/scales/split/narrow/
  palettes, disabled/enabled items/key hints, clicked-pane action targeting,
  parent/bury, Cut/Copy/Paste action + enable matrix, spell/run-line/
  run-code/annotate dispatch (with 151/150 contracts or safe disabled when
  absent), right-click leaves point/selection untouched, Escape/outside/
  focus/resize closes, overlay pointer precedence, partial redraw/hash,
  redacted logs, unit test coverage.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations (devtools-only items, any disabled
  sibling-card items). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-160"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-160-context-menu "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Respect named ownership against active host
  cards (128/143/146/148 and any launched sibling cards); coordinate named
  function/hunk/test splits with 151/150/153/133/138/157 if active.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, residual risks.
