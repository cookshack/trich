# 051 — Keep `trich-build` freshness checks aligned with Makefile-derived host/service inputs

Status: done — merged `a83d91626` (2026-12-22; `trich-build` derives Makefile host inputs + service `go.mod`/`Makefile`/`*.go`/`go.sum`; check ALL PASS)
Priority: p1
Area: bin build helper / host+service freshness diagnostics
Verified against: main `931e152bc` (2026-12-22)
Touches: `bin/trich-build.mjs`,
`bin/trich-build-check.sh`. No launcher, host-wayland, logic-go,
or Makefile source edits.
Conflicts: completely disjoint from launcher/profile files
(`trich`, `trich-profile*`, `trich-check.sh`, 044/046/048) and host/
logic-go cards. Do not change launcher freshness code or the Makefiles; keep
this helper in sync with them. Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`.

## Goal

`bin/trich-build` is the agent/developer build-and-freshness helper
(`--check`, `--json`, rebuild modes). After the host `wayland-host.c` split and
todo 029's Makefile-derived launcher freshness, `trich-build --check` can still
report the host binary **fresh** when a split host module, syntax dependency,
or protocol XML changed. A false-fresh result makes agents (and the owner)
skip a rebuild and run a stale host binary. Keep its freshness logic aligned
with the launcher so build/check answers are trustworthy and unambiguous.

## Current state (verified on main `931e152bc`)

- `trich-build.mjs` help says host freshness inputs are only
  `wayland-host.c`, `service-client.c`, `service-client.h`, `Makefile` and
  `slice/*.c`, `slice/*.h` (lines ~50-53). `hostSources()` (lines ~245-263)
  implements exactly that hardcoded list.
- Since todo 002 split the host, `host-wayland/Makefile` lists `HOST_SOURCES`
  with 12 `.c` modules (`wayland-host.c`, `host_platform.c`, `host_render.c`,
  `host_cache.c`, `host_input.c`, `host_input_queue.c`, `host_prompts.c`,
  `host_special_views.c`, `host_commands.c`, `host_clipboard.c`,
  `host_latency.c`, `host_assist.c`) plus `HOST_HEADERS` (`host_internal.h`,
  `host_latency.h`, `service-client.h`), `CLIENT_SOURCE`, `CORE_OBJS`/
  `CORE_HEADERS`, `SYNTAX_HEADERS`, `SYNTAX_DEPS`, `SYNTAX_LIB`, and protocol
  XMLs (`XDG_SHELL_XML`/`VIEWPORTER_XML`, honoring `WAYLAND_PROTOCOLS_DIR`).
  `trich-build.mjs` ignores every host module/header except `wayland-host.c`/
  `service-client.*`, all `SYNTAX_*` inputs and the protocol XMLs.
- `serviceSources()` (lines ~232-243) checks `go.mod`, `Makefile` and `*.go`
  but not optional `go.sum`, while launcher `serviceBinaryRebuild()` checks
  `go.sum` if present (todo 029). The launcher already has the authoritative
  derivation in `hostMakefileDeps()`/`hostBuildRequired()` and
  `serviceBinaryRebuild()` in `bin/trich`.
- `trich-build-check.sh` only proves stale detection by touching
  `wayland-host.c` and `core.go` in a fake minimal tree and by aging the real
  binaries; it never changes a split module/header, syntax dep/archive, or
  protocol XML, so the missing inputs are untested. Its fake tree also lacks
  the split modules and syntax files.

## Requirements

- Make `trich-build.mjs` derive host freshness inputs from
  `host-wayland/Makefile` with the same variable expansion/semantics as the
  launcher (at least `HOST_SOURCES`, `HOST_HEADERS`, `CLIENT_SOURCE`,
  `CORE_OBJS` -> core sources, `CORE_HEADERS`, `SYNTAX_HEADERS`, `SYNTAX_DEPS`,
  `SYNTAX_LIB`, `XDG_SHELL_XML`, `VIEWPORTER_XML`, Makefile itself). Respect a
  `WAYLAND_PROTOCOLS_DIR` environment override; parse Makefile variables
  safely (no shell execution/eval of Makefile values) with bounded recursion/
  missing-variable errors. Missing/unreadable build inputs must report stale
  with an actionable `why` naming the path (never silently skip).
- Align service freshness with the launcher: include optional `go.sum`,
  `go.mod`, `Makefile`, all `*.go`; missing/unreadable service dir/inputs
  report stale/error with the path. Keep `service build_key` (`--version`
  behavior), `trich-build/v1` JSON fields/keys, exit codes, build commands,
  redaction and read-only `--check` behavior compatible. Update the built-in
  `--help` text so documented freshness matches the derived behavior.
- Extend `trich-build-check.sh` with isolated sandbox coverage (use
  `TRICH_BUILD_ROOT`, do not modify canonical worktree binaries for fake cases):
  each host category (split host `.c` and `.h`, `service-client.*`, core/slice,
  syntax header/dep/archive, protocol XML with a sandbox
  `WAYLAND_PROTOCOLS_DIR`, Makefile) newer than a fake host binary makes
  `--check` stale and names the exact input; a missing/unreadable input is
  stale (conservative rebuild) naming the path; up-to-date fake tree reports
  fresh with no write; service `go.sum`/`go.mod`/`Makefile`/`*.go` and
  missing-service-dir cases behave equivalently. Keep existing help/JSON/
  build_key/toolchain/read-only/secret-redaction and real build checks.
- Never print secrets or arbitrary environment values; path output follows
  existing `trich-build` conventions. Preserve the C host + Go logic-service
  split, canonical contracts, and no protocol/host/service behavior changes.

## Acceptance

- `bin/trich-build-check.sh` PASS including the new category,
  missing-input, up-to-date no-op, `WAYLAND_PROTOCOLS_DIR`, and service
  freshness sections; report section count/results.
- `bin/trich-build --check --json` schema/exit codes unchanged for
  fresh/stale/missing/not-executable; `--check --quiet` and real rebuild paths
  still work; no leftover temp dirs.
- Report branch, commit hash, input-category coverage matrix, exact commands/
  results, and residual limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-049"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-049-build-freshness "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/results, and residual risks to the lead.
