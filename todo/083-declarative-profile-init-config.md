# 083 — Replace runtime `init.mjs` evaluation with declarative profile init config

Status: done: merged `2734c95ec` (declarative `init.json` trich-init-input/v1 loader with JSON.parse-only/no JS evaluation, strict security/bounds + parity with legacy fixtures, `trich-init --to-declarative` converter, legacy precedence/deprecation policy, batched `store.setMany` single transaction + zero-write steady state, init.json init/profile/doctor/listing/copy/delete integration, docs and `trich-init-declarative-check.sh`; all focused init/profile/option/bridge/launcher checks PASS, synthetic 200-option first-write 13-30 ms vs old ~1s cliff; `trich-profile-e2e-check.sh` still has unrelated pre-existing environment/baseline failures)
Priority: p1
Area: profile init config / declarative schema / compatibility + migration / startup performance
Verified against: main `43953c0c6` (2026-12-23; merged 033/082/088/075/057; 083 done/merged `2734c95ec`; 084 merged `6a9050315`; 085 merged `fdbc7a512`; 094 active; 086 queued; 089/090 ready; 091 queued)
Touches: `bin/{trich-init.mjs,trich-profile-config.mjs,trich-profile.mjs,trich,README.md,*-check.sh}`, new declarative init schema/loader/tests under `bin/`, optional fixture/bench hooks in `bench/` (additive, coordinate merged 086 `148865b85`/093 (092 done via 086) and preserve merged 033/082 bench schema/results), docs under `bin/` (and `bench/INIT-CONFIG.md` only if already landed; otherwise defer report edits to 086). Do not edit personal `ext/init/`, live profile stores, `LEDGER.md`, `STATUS.md`, or `DECISIONS.md`.
Conflicts: launcher/profile/init cards serialize with 083-086; 088/033/082/083/084 are merged and their test/bench schema/results are baseline. 083 merged `2734c95ec` unblocked 084 (merged `6a9050315` JSON store/Go reader-writer baseline); 085 merged `fdbc7a512` consumes declarative init + Go store, 086 merged `148865b85` is the post-085 bench/recapture baseline, and 094 provides Go global-read parity. Coordinate optional bench hook edits with merged 086 `148865b85`/queued 093 (092 done via 086), and Go/declarative pieces with active 094 (preserve merged 085 launcher files). 075 is merged (its path policy is baseline). Preserve 044/045 option layers/metadata, 029/046/056/079 launcher fast path/global bridge, and token/path redaction checks.

## Goal

Make declarative data the canonical profile init format (`init.json` in the
profile dir) and stop evaluating JavaScript at every daily launch. Keep the
effective `trich-init/v1` output and host/service behavior byte-compatible for
equivalent configs, provide a mechanical migration from existing `init.mjs`,
and batch persistence so option/config writes do not fan out into per-option
SQLite transactions.

## Current state (do not redo)

- `<profile-dir>/init.mjs` is currently an ES module evaluated by
  `trich-init.mjs` (`loadInitConfig`/`collectInit` via `import(pathToFileURL
  (initFile))`), then merged/persisted by `trich-profile-config.mjs`
  (`loadProfileConfig`). The launcher only skips the JS config import when no
  init file exists (`configReady` fast path in `trich`).
- The supported init API is already effectively declarative:
  - `go(key, name, path)` -> command + binding, `bind(key, command)` /
    `Em.on` alias, `place(name, path, key?)` / `Place.add` alias, `root(path)`,
    `Opt.set(name, jsonValue)` (JSON data), and `Cmd.add(name, fn)` only when
    the callback synchronously calls `Pane.open(path)` once (otherwise
    `unsupported_command` warning). `Pane.open` is only valid inside that
    capture; arbitrary callbacks are not supported.
  - `trich-init.mjs` `finalize()` already emits deterministic `trich-init/v1`
    JSON with `options`, `commands`, `bindings`, `places`, `roots`,
    `warnings`, `init_file`; path resolution derives roots and missing-path
    warnings; sorting/limits/security checks live in the collector.
- Owner `ext/init/init.native.mjs` was statically checked (counts only, no
  personal paths recorded): 4,136 B, 22 literal `go` calls, 9 literal `bind`
  calls, 10 literal keyed `place` calls, **0** `Opt.set`, `Cmd.add`, `root`,
  loops, conditionals, imports, or computed expressions. It is pure data.
- The synthetic "representative" fixture in the unmerged perf-init branch
  (5,078 B; 24 go/26 bind/11 place + 2 Cmd.add/4 Opt.set/2 root) was an
  approximation and does not match owner init; 083 should use the actual
  owner-shape counts in parity fixtures and leave full benchmark refresh to
  086.
- `loadProfileConfig` persists each init option with an individual
  `store.setOpt` call in a sorted loop (`trich-profile-config.mjs`), while the
  state object is one `store.setState`; the init analysis measured a
  first-write scaling cliff (+~27 ms for 4 options, +~580 ms for 40 options
  on a fresh profile) versus steady-state zero writes when unchanged. Keep
  correctness and steady-state zero-write behavior while batching writes.

## Requirements

- Define a versioned declarative source schema (suggested
  `schema: "trich-init-input/v1"`; filename `<profile-dir>/init.json` or an
  equally clear documented name) that represents every supported static init
  construct without executing JS:
  - options: JSON object of option name -> JSON value;
  - go commands: `{key, name, path}` entries;
  - bindings: `{key, command}` entries (covers `bind`/`Em.on`);
  - places: `{name, path, key?}` entries (with key preserving current
    `go <lower name>` command + binding behavior);
  - commands: declarative open-path commands for statically supported
    `Cmd.add`/`Pane.open(path)` uses;
  - explicit roots: `root(path)`-equivalent array.
  Define exact field names/shape in `bin/README.md` and code; reject unknown
  fields/schemas with bounded, safe errors. Do not include computed fields
  such as `resolved_path` in the input schema unless they are validated as
  derived/ignored; keep the effective `trich-init/v1` output schema unchanged.
- Preserve current validation/security semantics for the declarative file:
  regular non-symlink, current-user owned, not group/other writable, profile-dir
  rules, bounded counts/strings/keys/arrays, key/command/place/path bounds,
  path resolution behavior (`~`/relative paths and missing-path warnings),
  derived/unique/sorted roots, last-wins/dedup behavior where applicable,
  deterministic warnings/errors, and no path/value/secret leaks in messages.
  Invalid config must fail before any profile-store write.
- Keep `trich-profile-config` semantics and option precedence unchanged:
  defaults < global opt < profile opt < init declarative options, with
  profile-config JSON byte-stable and `option_meta` layer behavior preserved.
  Preserve `--no-write`/read-only behavior and profile/global isolation.
- Provide a migration/conversion path from legacy `init.mjs` to declarative
  JSON (e.g. `trich-init --to-declarative FILE` or a `trich-profile-init` helper
  using the existing evaluator/collector) that preserves `go`/`bind`/`place`/
  `root`/`Opt.set`/supported `Cmd.add` results and reports unsupported
  callback/dynamic patterns clearly. Document that personal init is user-owned
  and outside repo tests; convert temp/synthetic fixtures in tests. Do not
  commit converted owner paths or secrets. Legacy `init.mjs` should be
  deprecated/conversion-only; if retained at runtime temporarily, emit a clear
  warning and keep it out of the eventual Node-free launcher path (085), with
  no silent dropping of existing config. Document precedence if both files
  exist (recommended: declarative canonical, warning; or explicit conflict
  error).
- Batch declarative/init option + state persistence into one transaction (or
  equivalent single-write path) in `trich-profile`/`trich-profile-config`, avoid
  rewriting unchanged state/config, and ensure repeated launch with unchanged
  config performs zero SQLite writes. Add a bounded large-options test to
  prevent the per-option fsync cliff from returning.
- Tests/docs:
  - parity test: equivalent legacy `init.mjs` fixture (owner-shape 22 go/9
    bind/10 keyed place, synthetic temp paths; plus a small options/commands/
    roots fixture) and declarative JSON produce identical effective config
    (`options`, commands, bindings, places, roots, warnings) and stable JSON;
  - validation/security/bounds failures, default/missing/conflict behavior,
    path resolution/missing warnings, CLI `trich-profile-config --no-write`,
    conversion tool, zero-write second launch, and transaction batching;
  - update `bin/README.md` (schema, migration, precedence, legacy
    policy) and check scripts; keep existing option/bridge/launcher checks green;
  - add a concise measurement (temp profile, synthetic fixtures) showing
    declarative config load and steady-state launch config stage versus legacy
    `init.mjs`, and first-write improvement for many options; coordinate with
    086 before changing committed bench artifacts/docs.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; do not modify personal
  `ext/init/init.native.mjs` or live `~/.config/trich/profile/*` data in
  the worktree. Lead/owner can migrate personal init separately using the
  documented converter after review.

## Acceptance

- Declarative `init.json` (documented schema) is parsed/validated by the
  Node-side loader with no JS evaluation in the config path; equivalent
  legacy and declarative fixtures produce byte-identical effective
  `trich-init/v1` config and profile-config output.
- Converter turns the owner-shape legacy fixture and test fixtures into
  declarative JSON without loss; unsupported dynamic patterns fail/warn
  clearly; no personal paths/tokens/contents in committed docs/results.
- Steady-state unchanged config performs zero DB writes; first persistence
  with a large static options set is batched (one transaction) and materially
  below the current per-option cliff; tests cover both.
- Focused checks pass: `node --check` on touched JS, `bin/
  trich-check.sh` (or documented sandbox subset), `trich-profile-config`
  checks, option/bridge checks, new parity/security/conversion/batching tests;
  no host/logic-go regression.
- Report branch/hash, files changed, exact test/measurement commands/results,
  schema/migration/precedence decisions, legacy compatibility policy, and
  residual risks (notably 085 Go loader still needs to consume the schema).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-083"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-083-init-config "$WT" main`
  (reuse/reset it if it already exists; merged `2734c95ec` already has
  loader/converter/batched persistence/docs/check). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact tests/measurements, and residual
  risks to the lead.
- Serialize with 084 (store/Go readability), 085 (Go launcher), 086
  (bench/budgets); if 086 has not landed, keep benchmark/report edits minimal
  and hand measurements to 086.
