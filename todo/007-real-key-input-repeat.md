# 007 — Real Wayland key path: stop modifier key repeat + extend real-key tests

Status: done — merged on main as `a7740d7c8`.
Priority: p1
Area: input correctness
Verified against: main `747733c28` (includes `499b28851` rawkey/pending-prefix work)
Touches: `host-wayland/{wayland-host.c,test-keys.sh,README.md}`
(plus `test-headless.sh`/tests split only if needed)
Conflicts: host-wayland.c; serialize on host-wayland.c. Coordinate with active
A-x/startup work on wayland-host.c; preserve recent key fixes.

## Current state (do not redo)

Commit `499b28851` already added:

- `test-keys.sh` (run by `make check`) with `rawkey <evdev-keycode> <down|up>`
  and live xkb key-event coverage for Dir/editable/Options/Buffers/Code/Man
  (`C-x A-b` variants, Ctrl-leftover normalization, Meta/Shift variants);
- `host_modifier_keysym`, `host_xkb_alt_active`, pending-prefix preservation
  across bare modifier presses, `C-A-` leftover normalization, and the
  extended `key source=wayland ... token=... modifier=... pending=...` log.

## Remaining bug

`handle_key_event` still arms synthetic key repeat for **every** pressed key,
including modifiers:

```c
if (pressed && !is_repeat) {
  if (h->repeat_rate > 0) {
    h->repeat_key = key;
    h->repeat_next_ms = now_ms() + (double)h->repeat_delay;
  }
}
```

Owner `out/session/host.log` showed long streams of
`key source=wayland ... keysym_name=Shift_R ... repeat=1` and
`keysym_name=Caps_Lock ... ctrl=1 ... repeat=1` (owner maps Caps Lock as
Ctrl). Holding a modifier must not generate synthetic repeat key events or
drive redraw/log spam; printable text and navigation keys must still repeat.

## Requirements

- Skip arming repeat for modifier-only keysyms (`host_modifier_keysym(sym)`
  already lists Shift/Control/Alt/Meta/Super/Hyper/Caps_Lock/Shift_Lock/
  Num_Lock/Scroll_Lock/ISO_Level3_Shift/Mode_switch/group switches), and for
  any other press that produces no token/text and is not a navigation/editing
  key (make the repeat eligibility rule clear in code/comments).
- Clear/cancel an existing repeat key appropriately when a modifier is pressed
  or when a key release occurs; do not let a repeat tick fire for a modifier
  or dispatch an empty token. Preserve repeat for printable text and normal
  navigation/editing keys (arrows/Backspace/Delete/PageUp/PageDown etc.).
- Preserve `499b28851` behavior: pending prefixes survive modifier transitions,
  `C-x A-b` from Dir/editable/Options/Code/Man, Meta/Shift variants,
  Caps-as-Ctrl owner mapping, compose/AltGr, plain text routing, and
  `--send-key`/script key semantics (direct `host_apply_key_seq` unchanged).
- Extend `test-keys.sh` (or add a focused section there) to cover:
  - modifier down/up (`rawkey 42` Shift, `rawkey 29` Ctrl, `rawkey 56` Alt,
    `rawkey 58` Caps_Lock-as-Ctrl if keymap maps it) does not arm/emit repeat
    and does not produce a `repeat=1`/repeat dispatch line for the modifier;
    ideally add a deterministic script probe/status for repeat eligibility if
    needed rather than sleeping on timers;
  - normal printable/navigation key still arms repeat and release clears it
    (assert via script status/log or a short deterministic repeat tick hook);
  - repeat event for a held modifier during a pending prefix (e.g. C-x then
    hold Ctrl/Caps) does not corrupt or consume pending prefix;
  - existing real-key regression assertions still pass.
- Update README key/repeat/rawkey notes as needed; keep log format stable or
  update `test-keys.sh`/other log parsers together.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-keys.sh`), with new assertions proving modifier repeat suppression and
  normal repeat preserved; token non-leak checks stay green.
- Existing `test-headless.sh` sections and canonical scenario parity unchanged.
- Report branch, commit hash, exact commands/results, log evidence, and any
  real-seat-only limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-007"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-007-real-keys "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
