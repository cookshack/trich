# 100 — y/n prompt: buttons beside the message like Trich; message font 30% smaller

Status: done 2026-12-24 — merged `84662644a` (y/n inline prompt buttons beside left-aligned message Trich-style, 2.0->1.4 message font ~30% smaller, 12px message gap/10px button gaps, bounded single-line truncation with `...`, narrow-pane proportional button shrink/min 4-col message column/all buttons inside padded band clickable, quit-list message+buttons top/list below; host_render accurate message_scale log, host_internal HOST_CONFIRM_MSG_SCALE 1.4; tests097 geometry/PPM/adjacency/font/small-window/gap/quit/theme tokens; README/TEST-COVERAGE; lead gates: focused 097/080/105/119 x2 PASS, full host check 86/86 PASS jobs4 78.4s unit 101/0; worker full 86/86 PASS after unrelated 138-vc cancel race; residual panes narrower ~<280px logical shrink labels may clip inside button borders)
inline y/n confirmation update.
Priority: p1
Area: host y/n inline prompt layout / typography
Verified against: main `782c9d443` (2026-12-24; 097 inline y/n prompt and
current `host_prompts.c`/`host_render.c` geometry present; 069 merged `ccb8c9c89`
worker only)
Touches: `host-wayland/{host_prompts.c,host_render.c,host_internal.h,README.md,tests/097-yn-prompt.sh,tests/080-m8-feedback-close.sh,tests/105-file-change-guard.sh,tests/119-safe-quit.sh}`;
any other host test that asserts `message_scale=`/`message_font_px` or exact
inline band geometry. No logic-go/service/protocol/launcher changes.
Conflicts: **Done** — merged `84662644a`; no active conflicts remain.
Historical 069/063/064 conflict notes are resolved/stale; any follow-up should
be a new card (do not reuse this one). **Doc-only coordination:** README/y-n
prompt docs and test numbering. Preserve y/n key/pointer semantics, quit-list/
mounts usage, dark/light palettes, redaction/non-leak, and no service state
mutation. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Owner feedback: lay out the native y/n confirmation prompt more like Electron
Trich, i.e. the **yes/no/cancel buttons next to the message text**, and make the
prompt's big message font **30% smaller** than it currently is. Keep the inline
pane-top band, lowered buffer content, keyboard/pointer semantics, and the
existing tests meaningful.

## Current state (verified on main `782c9d443`)

- `host_prompts.c` `host_confirm_dialog_geom()` lays out the inline band:
  message at left (`msg_x = px0 + pad_x`), message width stops at the Yes
  button (`btn_yes_x0 - gap - msg_x`), while all three buttons are
  right-aligned against the pane's right edge (`btn_cancel_x1 = px1 - pad_x`,
  then No and Yes to the left). Video/Electron Bred's `nestYn` in
  `js/prompt.mjs` instead uses `.trich-confirm-w` as a flex row: message text
  first, then lowercase `yes`/`no`/`cancel` buttons (emphasized `y`/`n`/`c`)
  immediately next to it with a small gap, `padding: 0.5rem`, `min-width:
  3rem`, fill background and bottom border.
- Current typography: `host_internal.h` `HOST_CONFIRM_MSG_SCALE 2.0` (message
  drawn at 2x buffer font with faux-bold stamping) and
  `HOST_CONFIRM_BTN_SCALE 1.4`; `msg_line_h` is `line_h * 2`; the log line in
  `host_render.c` emits `message_font_px=... message_scale=2.0 bold=1`.
  `HOST_CONFIRM_INLINE_ROWS` is 4 rows and shifts pane content by that band.
- Buttons are lowercase with the first letter in emphasis color; selected
  choice gets `overlay_selected_bg` + thicker accent border, hover gets
  `prompt_bg`; one geometry/hit-test function drives drawing, hover, and click;
  all y/n/c, Left/Right/Tab, Enter/Escape/C-g, pointer, dark/light, and quit
  list semantics are already implemented and tested in
  `tests/097-yn-prompt.sh`/`080`/`105`/`119`.

## Requirements

- Layout: draw the message first at the left padding, then place the
  `yes`, `no`, and `cancel` buttons immediately after the message text on the
  same row (left-to-right, Trich-style small gap), not pinned to the pane's
  right edge. Preserve inline pane-top band placement, background fill,
  bottom accent border, no centered modal/popup, content shift, selected/hover
  border/fill, hand cursor, and shared draw/hover/click geometry. Handle long
  messages and narrow/small windows safely: wrap or truncate/bound within the
  band, keep buttons reachable/inside the band, avoid text/button overlap or
  clipping; decide/document wrap-to-next-line or bounded truncation behavior
  and test it with the existing small-window/long-path case. Keep quit-busy/
  quit-unsaved list layout and the nested mounts/under content working.
- Typography: change the large message font to **30% smaller than current**
  (`HOST_CONFIRM_MSG_SCALE 2.0` -> `1.4`, i.e. the same scale as buttons), and
  update message wrapping (`max_cols`), line height/baseline, band/content
  height as needed so text fits cleanly without clipping; keep it readable and
  consistent with button text. Update the emitted `message_font_px` and
  `message_scale` log values accurately (currently `message_scale=2.0` is a
  literal format string), and update geometry expectations/tests.
- Preserve exact y/n/c/Left/Right/Tab/Enter/Escape/C-g/pointer semantics,
  selection/hover behavior, dark/light palette PPM behavior, additive log
  fields (update values only as needed), and token/secret non-leak. Do not
  change prompt timing, service requests, or unrelated overlays/prompts.
- Update `host-wayland/README.md` "Native y/n inline confirmation
  prompt" section (layout, scale, geometry/log fields), adjust
  `tests/097-yn-prompt.sh` PPM/ink/geometry assertions and any
  `080`/`105`/`119` expectations, and add assertions for buttons adjacent to
  message, 30%-smaller font measurement, long-message/narrow-window bounds,
  pointer hit-test, and unchanged key semantics.

## Acceptance

- Focused `tests/097-yn-prompt.sh` (and affected 080/105/119 prompts) pass
  twice; full `make -C host-wayland check` passes; PPM/log/ink
  evidence recorded (including dark/light and small/long-path cases).
- Report branch, commit, exact test/PPM/log results, the chosen wrap/layout
  rule for long messages, and any residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-100"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-100-yn-layout "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
