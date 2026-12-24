# 045 — Option schema/defaults/types and Options overlay global/profile scope

Status: done: merged `3a8f75c06` (option schema/global layer + scope-aware Options overlay; profile/config/native checks PASS, 123-option-scope twice PASS, full host 62/62 PASS)
Priority: p1
Area: option schema/validation + host Options overlay + window-state bridge
Verified against: main `edb0d7fa4` (2026-12-22); depends on todo 044 — re-verify
symbols/line references against main after 044 merges
Touches: a shared option schema module/file (new under `bin/`, or
  equivalent shared by launcher/profile tooling; document the choice),
`bin/{trich-profile.mjs,trich-profile-config.mjs,trich}`,
`bin/{trich-profile-check.sh,trich-profile-config-check.sh,trich-check.sh,README.md}`,
`host-wayland/{host_internal.h,host_special_views.c,host_commands.c,host_platform.c,host_render.c,host_input.c,README.md,tests/*}`.
`logic-go` only if an additive profile-config field needs a parser change
(keep `trich-init/v1` backward compatible and existing contract fixtures green).
Conflicts: depends on todo 044 (global opt store/merge). Host files serialize
with all host cards (030, 034-040, 042; especially `host_special_views.c`,
`host_input.c`, `host_render.c`, `host_commands.c`, `host_platform.c`).
Launcher/profile files serialize with any launcher card. Do not edit
`LEDGER.md`, `STATUS.md`, or `DECISIONS.md`.

## Owner request / current state

Owner asked for the follow-up to todo 044: an option schema with defaults and
types, plus global editing from the Options overlay (not CLI-only).

Current state before 044/045:

- Options are opaque flat JSON key/value entries in the profile (and, after
  044, global) `opt` table. `trich-profile opt set` accepts any JSON value for
  any key. `trich-init.mjs` checks option names with `OPTION_NAME_PATTERN` but
  not value types. `sanitizeProfileConfig` accepts any JSON value for a valid
  key. There is no schema/default layer and no validation message for a
  wrong-type known option (the host only warns/ignores some `core.*` values at
  use time).
- Host Options overlay (`host_special_views.c`): `host_options_load_from_root`
  creates one row per option in profile-config `options` (plus built-in
  `core.fontSize` int and `core.theme.mode` str via
  `host_options_sync_effective_values`); type is inferred by
  `host_option_infer_type`; names matching sensitive segments render
  `********`; rows are sorted. Only actionable rows are bool toggle
  (`host_options_toggle_bool`), `core.theme.mode` toggle
  (`host_options_toggle_theme`), and array/struct detail expand; other
  scalar types log `not_actionable`. Keys: navigation, Enter/toggle, `g`
  refresh, Escape/q close, global routing/pane-local singleton behavior.
- On edit, `host_options_record_pending` records keys differing from
  `initial`; `host_options_bridge_json` / `host_write_window_state`
  (`host_platform.c`, fixed `char opts[4096]` / `buf[8192]`) write an optional
  `"options": { "<key>": <json> }` map in `trich-window-state/v1`. The
  launcher validates it with `parseBridgeOptions`
  (`cloneBridgeJsonValue`, max 64 keys/depth/nodes/string) and
  `saveProfileWindowState` writes every key to the profile `opt` table.
  Deletes/resets and the global layer cannot be targeted from the overlay.
- Todo 044 adds a global store and merge precedence
  `defaults < global < profile < init`, with overlay edits still profile-only
  and no session-level indication of where a value comes from.

## Requirements

1. **Committed option schema + defaults + types**:
   - Add one shared schema source of truth (used by `trich-profile` CLI,
     `trich-profile-config.mjs`/launcher merge, and exposed to the host through
     the generated profile-config metadata or an equivalent single bounded
     file read; avoid per-launch scanning and extra host startup work).
   - Known native options at minimum: `core.fontSize` (int in existing
     `HOST_FONT_MIN_PX..HOST_FONT_MAX_PX`), `core.theme.mode` (enum
     `dark|light`), `code.mounts.extra` (array; existing launcher
     `validateMountList` rules stay authoritative), plus the owner's current
     keys: `core.throwOnWarn.enabled` (bool), `minimap.enabled` (bool),
     `minimap.text.type` (str/enum per existing Electron Bred option values —
     verify in `js/` before constraining; do not invent values), `ruler.col`
     (int/range if verified), `core.vc.github.pr.dirs` (struct/object of
     strings), `code.provider.agent` (str), `code.model.agent` (str),
     `code.variant.agent` (str), `query.search.url.prefix` (str),
     `query.model.local` (str). Add other clearly documented native options
     only when their type/default is verified in `js/`/native source.
   - Declare a default per known option only where a real default exists in
     current Trich/native behavior (`js/opt*.mjs` declarations or current host
     defaults). Dynamic defaults (`core.fontSize` derived from display/CLI
     `--size`/saved zoom, `core.theme.mode` host default, `code.mounts.extra`
     empty list) must not become a static value that overrides existing CLI
     flags or derived behavior; mark them dynamic in metadata and keep
     existing host computation. If a default is unknown, leave it unset rather
     than guessing.
   - Unknown option names remain allowed and preserved (forward compatibility)
     with current inferred-type/read-only behavior; do not reject unknown
     keys or break legacy init options. Known names with wrong type/range/enum
     are rejected: `trich-profile opt set` fails with a structured error (exit
     non-zero, no value echo) for both profile and global stores; config merge
     (`trich-profile-config`/launcher) ignores an invalid known layer value
     with a generic warning code and falls back to the next lower layer
     (profile -> global -> default), never printing the value. Preserve the
     host's direct profile-config validation/warnings for invalid
     `core.fontSize`/`core.theme.mode` (existing tests depend on them).
   - Effective config exposes enough schema metadata for the host overlay:
     per option type, default/source of the effective value
     (`default|global|profile|init`), and whether a higher layer is
     overridden/shadowed, with layer values needed to edit the selected layer
     safely. Keep values out of logs/errors, sensitive names redacted, and
     the generated config bounded and deterministic. Additive optional
     fields are preferred; keep schema `trich-init/v1` compatible and service/
     contract parsers green (Go ignores unknown fields; verify).

2. **Options overlay scope display and editing**:
   - Show where each option's effective value comes from (clear compact scope
     marker/indicator in the overlay row or title/status; keep the UI clean,
     consistent with current no-debug-prefix style, light/dark/scale/PPM
     parity).
   - Let the user choose the target layer for edits in the overlay: default
     profile (current behavior), with a way to switch to global (key and
     `A-x`/command/script path; avoid collisions with existing keys and
     global routing). Setting a bool/theme value writes to the selected layer;
     a delete/reset action removes the key in the selected layer so the value
     falls back (`profile` -> `global` -> `default`). Indicate when the
     effective value is profile-shadowed/global-only/default. Keep existing
     actionable types (`bool`, `core.theme.mode`, array/struct detail) and
     existing navigation/refresh/close/singleton/pane-local behavior; editing
     arbitrary int/str values is not required beyond existing theme toggle and
     script/test setters. Sensitive values stay `********`; logs carry only
     names/types/scopes/counts/events, never values.
   - Add deterministic script/commands hooks for tests (e.g. `options scope
     profile|global`, `options set <key> <json>`, `options delete <key>`,
     `options refresh/status`) and describe-key/command registry docs.

3. **Scope-aware window-state bridge**:
   - Extend the additive `trich-window-state/v1` bridge with a bounded, version-
     compatible scope-aware edit map (for example `"option_changes": {
     "<key>": { "scope": "profile|global", "value": <json> }
     | { "scope": "profile|global", "delete": true } }`). Keep accepting the
     legacy `"options": {key: value}` map as profile-layer sets; define and
     document behavior if both appear (reject whole or deterministic
     precedence). Bound keys/depth/nodes/string size like
     `parseBridgeOptions`; handle the fixed host buffers safely (enlarge or
     reject cleanly with truncation/error, never write partial JSON).
   - Launcher validation validates the whole map (invalid/oversized/unsafe =>
     ignore whole map with a generic warning; no values in logs/stderr) and
     applies set/delete only to the named store (profile `opt` table or global
     store). Delete of an absent key is a no-op; never write a global edit to
     the profile or vice versa; preserve state/window persistence and 029
     timing/fast-path behavior. Global writes from the overlay are only
     accepted through the launcher bridge path when the user selected global
     scope; profile edits remain the default.

4. **Tests / docs**:
   - `trich-profile-check.sh`: schema type/range/enum validation for profile
     and global `opt set`, unknown keys still allowed, error messages/no value
     leaks, `--string`/`--json` compatibility.
   - `trich-profile-config-check.sh`: default/global/profile/init precedence,
     invalid layer fallback + warning code, dynamic defaults not overriding
     CLI/derived behavior, metadata shape/sorted deterministic output,
     additive fields do not break existing consumers.
   - `trich-check.sh`: generated profile-config carries scope metadata
     (no values in logs), scope-aware bridge sets/deletes in profile and
     global stores, fallback after delete, legacy `"options"` map still works,
     invalid/oversized whole map ignored, global/profile isolation, secret/
     token non-leak, timing stages/029 checks still pass.
   - Host headless Weston (extend `085-profile-config.sh` or add a feature
     script registered in the tests runner/Makefile): scope markers, target
     layer toggle, set/delete/reset flows, script commands, bridge JSON shape
     and boundedness, PPM/clean-UI/theme/scale parity, logs non-leak, existing
     option-overlay tests updated for any new row/metadata expectations. Run
     the focused script twice and `make -C host-wayland check`
     once for host-global changes; `logic-go/test.sh` only if Go
     was touched.
   - Update `bin/README.md`, `host-wayland/README.md`,
     schema/default docs, and migration note; keep `shellcheck` clean.

## Acceptance

- `bin/trich-profile-check.sh` PASS.
- `bin/trich-profile-config-check.sh` PASS.
- `bin/trich-check.sh` PASS.
- Focused host options script PASS twice; `make -C host-wayland
  check` PASS once (report runner timing/JSON path).
- Report branch, commit hash, schema/default rules, metadata/bridge format,
  exact commands/results, PPM/log non-leak evidence, and residual limitations
  (including any dynamic defaults or unconsumed options).

## Worker instructions

- Before editing, create your own worktree from current `main` once 044 is
  merged:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-045"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-045-option-scope "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
