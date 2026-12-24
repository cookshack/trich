# 079 — Launcher bridge copies global-layer theme/fontSize values into the profile store

Status: done: merged `5afad666c` (global theme/zoom not copied into profile; profile/config/native checks + full native check PASS)
Priority: p2
Area: launcher/profile window-state bridge / option layer isolation / tests
Verified against: main `82d3217ac` (2026-12-22; 045 merged `3a8f75c06`)
Touches: `bin/trich`, `bin/trich-check.sh`,
`bin/README.md` (and optionally
`host-wayland/README.md` if bridge semantics wording changes).
No host source or logic-go changes expected.
Conflicts: launcher/profile files serialize with active launcher/profile cards
(043/045 merged; no active launcher card at review time, re-check before
editing). Preserve 044/045 global option layer, schema metadata, bridge
validation, 029 fast-path/timing, and state/window persistence. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Keep the global option layer isolated from the profile opt table across normal
host exit: the launcher must not copy an effective global-layer
`core.theme.mode` / `core.fontSize` value into the profile store merely because
the host saved its current window state.

## Evidence on main `82d3217ac`

Reproduced with the launcher's fake-host sandbox pattern from
`trich-check.sh` (a global `core.theme.mode` set to `"light"` and an
empty profile store; fake host writes a normal
`trich-window-state/v1` bridge with `"theme":"light"` and no `option_changes`,
then exits):

1. `trich` launches, generates profile config containing the merged
   global option (`option_meta["core.theme.mode"].source === "global"`), and
   exits.
2. On exit, `readBridgeState` reads top-level `theme` and `size_px`;
   `saveProfileWindowState` runs:
   `if (state.size_px != null && saneFontSize(state.size_px) && keys.has('core.fontSize') == 0) store.setOpt('core.fontSize', state.size_px)`
   and
   `if ((state.theme == 'dark' || state.theme == 'light') && keys.has('core.theme.mode') == 0) store.setOpt('core.theme.mode', state.theme)`.
   `keys` is derived only from explicit `option_changes`, so a host exit with
   no option edits still writes the effective values.
3. `trich-profile --profile Main opt get core.theme.mode` then returns
   `"light"` and `list opt` shows `core.theme.mode:"light"` and
   `core.fontSize:18` (the global value and host default zoom) in the profile
   table. The global layer is now shadowed by an accidental profile override,
   violating card 045 requirement 3 ("never write a global edit to the profile
   or vice versa") and changing `option_meta` source from `global` to
   `profile` on the next launch.

The same class affects a global `core.fontSize`: `loadLaunchProfileState`
feeds the merged effective value into `out.zoom`, host writes `size_px`, and
the launcher writes it into profile `core.fontSize` on exit. A global theme
also leaks into profile whenever any other option/state change triggers a
normal bridge save, because `theme` is always emitted unless
`option_changes` owns `core.theme.mode`.

## Requirements

- Preserve existing legacy state/window persistence: interactive host
  theme/zoom changes (CLI/command/profile-owned or explicit host changes)
  must still persist as profile overrides exactly as before
  (`M8-T22 profile zoom/theme applied/overridden/saved via host bridge` tests
  must stay green), and window geometry/maximized/fullscreen/assist state
  must keep saving.
- When `theme`/`size_px` in the bridge is only the effective global-layer
  value (profile has no override and the user did not choose a profile change
  in this session), do not write it into the profile opt table. Use the
  effective layer metadata (e.g. `option_meta`/loaded layers already
  available to the launcher) or a bridge ownership signal; do not guess by
  suppressing all zoom/theme persistence.
- Explicit `option_changes` behavior stays unchanged: global sets/deletes
  write only the global store; profile sets/deletes write only the profile
  store; deletes of an absent key remain no-ops; invalid/oversized maps still
  reject whole without value leaks; global store is not created for deletes.
- Add regression coverage in `trich-check.sh` (and update
  `bin/README.md` bridge semantics if the rule is documented there):
  - global `core.theme.mode` only + empty profile, normal bridge save with
    `theme` matching global (no `option_changes`) leaves profile `opt` table
    without `core.theme.mode`; next generated `option_meta` still reports
    `source:"global"` and the value remains effective;
  - global `core.fontSize` only + empty profile, bridge save with matching
    `size_px` leaves profile `core.fontSize` absent and source `global`;
  - explicit profile host zoom/theme change still persists to profile (existing
    M8-T22 behavior preserved);
  - `option_changes` global theme/profile theme set/delete isolation cases
    still pass; include a non-theme global option edit exiting with the
    global theme active and assert profile still has no theme override.
- No secret/token value leaks, fast-path timing stages unchanged.

## Acceptance

- `bin/trich-check.sh` ALL PASS (including new isolation
  regression cases and existing M8-T22 bridge/theme/zoom tests).
- `bin/trich-profile-check.sh`,
  `bin/trich-profile-config-check.sh`, and
  `bin/trich-check.sh` PASS; report exact commands/results.
- No global-layer effective value is copied into profile on normal host exit
  when no profile change was made; profile/global explicit bridge edits remain
  isolated.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-079"`; commit native-only
  changes with `Loop-item: 079`; report branch, hash, files, tests/results,
  and residual risks. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
