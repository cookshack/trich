# 044 — Move native options to the opt store and add a global option layer

Status: done — merged `0832457bd` (2026-12-22; global opt store + precedence, profile/config/native/e2e checks ALL PASS)
Priority: p1
Area: profile option store / launcher profile config / CLI / docs
Verified against: main `edb0d7fa4` (2026-12-22, after todo 029 merged)
Touches: `bin/{trich-profile.mjs,trich-profile-config.mjs,trich}`,
`bin/{trich-profile-check.sh,trich-profile-config-check.sh,trich-check.sh,trich-profile-e2e-check.sh,README.md}`.
No host-wayland source changes (the Options overlay keeps writing profile
overrides; scope-aware UI/bridge editing is todo 045). No logic-go changes
unless an additive profile-config field needs a parser check.
Conflicts: launcher/profile files overlap todo 029 (merged at
`10e225041`/`edb0d7fa4`) and any later launcher card — preserve 029's
freshness/fast-path work and `TRICH_NATIVE_TIMING` stage lines. Todo 045
depends on this card. 041-043 are disjoint. Do not edit `LEDGER.md`,
`STATUS.md`, or `DECISIONS.md`.

## Owner request / current state

The owner's native init (the lead's rewrite in `ext/init/init.native.mjs` and
the per-profile `<profile-dir>/init.mjs`) mixes static `Opt.set(...)` values
with key bindings and places. The owner wants static options managed by the
native opt system directly (via the `trich-profile` CLI) instead of through init
code, and wants a **global option layer** shared by all profiles — the
Electron `ext/init` was one file for every profile, while native options are
currently per-profile only.

What exists now:

- `bin/trich-profile` is the opt CLI: `opt get|set|delete|list
  <key> [json]`, `--profile NAME`, `--profile-dir DIR`, `--json`, `--string`.
  `trich-profile.mjs` owns one SQLite `profile.db` per profile under
  `${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>/` with a flat
  `opt` table keyed by dotted name (`core.fontSize`, `code.mounts.extra`, ...)
  and shared safety checks (`validateOwnership`, `resolveProfileDir`,
  `openProfile`).
- `trich-profile-config.mjs` `loadProfileConfig()` evaluates optional
  `<profile-dir>/init.mjs` via `trich-init.mjs` and produces deterministic
  `trich-init/v1` JSON. With init present it sets `effectiveOptions = {
  ...persistedOptions }` then copies `evaluated.options` over it (init options
  win) and writes changed init options into the profile `opt` table; with init
  missing it reloads persisted options and emits warning `init_missing`.
  `--no-write` reads without writing.
- `trich` `loadLaunchProfileState()` opens the profile store, reads
  `store.listOpt()` for saved zoom (`core.fontSize`), mounts
  (`code.mounts.extra`), and persisted config/state. `prepareProfileConfig()`
  has a fast path when init is absent: it builds the config from persisted
  options/state and `init_missing` without importing `trich-profile-config`;
  otherwise it imports and calls `loadProfileConfig()`. `sanitizeProfileConfig`
  validates option keys/JSON. Explicit CLI flags (`--size`, `--theme`, mounts)
  win downstream in the host/service.
- `saveProfileWindowState()` persists host window-state bridge changes:
  `size_px` -> profile opt `core.fontSize`, `theme` -> profile opt
  `core.theme.mode`, and optional bridge `"options"` map entries -> profile
  opt table (`parseBridgeOptions`, bounded at 64 keys). The host Options
  overlay (`A-x options`) reads the effective options from the generated
  profile-config file and writes changed keys only through that bridge.
- There is no global option store and no native secrets reader. Secrets from
  Electron init (`~/.secrets/trich.json` / `Opt.apply`) are not wired natively;
  do not add a secrets reader in this card. Never store secrets in the global
  or profile opt tables.

## Requirements

1. **Global opt store** (`trich-profile.mjs`):
   - One user-level store, default
     `${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.db` (sibling of the
     `profile/` root), with the same flat `opt` key/value schema, JSON
     encode/decode, and safety rules as `profile.db` (current-user owned,
     non-symlink, parent dir `0700`, file `0600`, schema/scope meta check).
     Reuse/extract the store helpers; keep `openProfile` behavior and its API
     unchanged for profiles. An equivalent storage shape is acceptable only if
     it preserves these safety properties and wire semantics; document it.
   - Missing global store is normal: launch, `status`, `doctor`, `get`, `list`,
     and `--no-write` must not create the dir/file. Invalid/unsafe/corrupt
     global store yields a generic warning (code only, never values) and acts
     as no global layer; `doctor`/`status` report global presence/safety and
     opt count from metadata only.
   - Global store is not listed by `profiles`/`profile list` and cannot be
     deleted/copied by profile management commands.

2. **CLI** (`trich-profile`):
   - Add `--global` for `opt get|set|delete|list` and `path` (prints the
     global store path). `--global` combined with `--profile`, `--profile-dir`,
     or profile management commands is rejected with exit `2` (no mixing);
     `--global path`/reads follow the no-create rule; `set` creates the store
     safely. Keep `--json`/`--string` semantics and help/usage text current.
   - Errors never print option values; `list` keeps its existing explicit
     value listing behavior for both scopes.

3. **Effective option merge** (precedence):
   - `defaults` (current existing behavior; no new schema/defaults here —
     that is todo 045) **< global opt < profile opt < init.mjs Opt.set**
     (init stays a backward-compatible computed escape hatch for existing
     profiles), with profile overriding global per key. Explicit CLI flags
     (`--size`, `--theme`, mounts extra merge, etc.) still win downstream.
   - Deleting a profile key falls back to the global value; deleting a global
     key falls back to the layer below.
   - `trich-profile-config.mjs` `loadProfileConfig()` merges global then profile
     then init options and returns the effective sorted options. Global values
     are never written into the profile `opt` table; init option writes keep
     their existing behavior. Keep `--no-write` read-only and deterministic
     output. Handle invalid/unsafe global gracefully with a generic warning
     code (never values); absent global needs no user-visible warning.
   - `trich`: make the init-absent fast path merge global + profile
     options without importing `trich-init`/`trich-profile-config`. Read the
     global store at most once per launch; a stat/absence check should keep
     the common missing-global case cheap. `loadLaunchProfileState` zoom
     (`core.fontSize`) and mounts (`code.mounts.extra`) must use effective
     merged values (profile wins over global) while preserving validation and
     explicit CLI precedence. Preserve 029 timing stage names, build freshness
     behavior, and fast-path checks; `host_args`/service argv and profile
     config sanitization stay bounded.
   - Host Options overlay/bridge persistence: changed `options` map, `size_px`,
     and `theme` continue to be written to the **profile** opt table as
     profile overrides (never to global). Document that toggling a key that
     comes from global creates a profile override and deleting the profile key
     via CLI falls back to global.
   - `doctor`/`status` (human and `--json`): read-only global layer diagnostics
     (path/presence/safe/opt count; no values, no creation, no secrets). Keep
     existing profile diagnostics/fields compatible (additive fields only).

4. **Docs / owner migration**:
   - Update `bin/README.md` (and `README.md` / help
     text where profile options/init are described) with the global layer,
     `trich-profile --global` usage, precedence/fallback rules, and a migration
     note: static `Opt.set` values move to global/profile opt entries via
     `trich-profile --global opt set ...` (or per-profile `opt set`); bindings,
     places, commands, and computed overrides stay in init; secrets stay out
     of opt stores. Include a short worked example using the owner's keys
     (`core.throwOnWarn.enabled`, `minimap.text.type`, `ruler.col`,
     `code.variant.agent`, `code.mounts.extra`, ...), noting that native only
     consumes some of them today.
   - Do not edit personal files (`~/src/sync/init.mjs`,
     `ext/init/init.native.mjs`, live `~/.config/trich/profile/*`); the
     owner/lead runs the migration with the documented commands.

## Tests

- `trich-profile-check.sh`: global default path under `XDG_CONFIG_HOME`,
  set/get/list/delete/path, two profiles sharing one global value plus
  per-profile overrides, delete fallback semantics, `--global` argument
  rejection matrix, unsafe/linked/group-writable global refusals, read
  commands do not create an absent global store, `profiles` excludes global,
  no value leaks in errors/logs.
- `trich-profile-config-check.sh`: global+profile merge precedence, init still
  overrides both, delete/fallback, invalid global warning code without value,
  `--no-write` makes no writes/creates no global, deterministic JSON.
- `trich-check.sh`: launch with global-only `core.fontSize`,
  `core.theme.mode`, `code.mounts.extra`; profile override wins; CLI
  `--size`/`--theme`/mounts flags still win; Options bridge edits write only
  the profile table and deleting the profile key falls back to global; unsafe/
  invalid global warns generically and launch still succeeds; absent-global
  init-absent fast path stays fast (timing stage lines present, no new
  `trich-profile-config` import/dependency); `doctor`/`status` metadata-only;
  token/secret non-leak.
- `trich-profile-e2e-check.sh` if its launcher/profile assertions are affected
  by the new merge/schema fields.
- Update README/help text; shell scripts follow `shellcheck`.

## Acceptance

- `bin/trich-profile-check.sh` PASS.
- `bin/trich-profile-config-check.sh` PASS.
- `bin/trich-check.sh` PASS (report any focused sections and
  timing-stage evidence; preserve 029 budgets/fast-path checks).
- `bin/trich-profile-e2e-check.sh` PASS if touched.
- Report branch, commit hash, exact commands/results, precedence/fallback
  behavior, global path and safety evidence, non-leak evidence, and residual
  limitations (secrets reader not included; 045 not included).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-044"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-044-global-opt "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
