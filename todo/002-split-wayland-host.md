# 002 — Split `wayland-host.c` into cohesive modules

Status: done — merged on main as `527a55f49` (host module split; close-buffer metadata expectation fixed in `a872fb8a6`).
Priority: p1
Area: host refactor
Verified against: dc5e74666 (2026-12-21)
Touches: `host-wayland/wayland-host.c`, new
`host-wayland/host_*.c` / `host_*.h`, `host-wayland/Makefile`,
`host-wayland/README.md` (short module note only)
Conflicts: requires **no active host-wayland worker** and ideally 001 landed
first; coordinate with the lead before creating the branch; do not change
behavior or logs.

## Goal

`wayland-host.c` is 36.6k lines / ~1.1k functions in one translation unit,
which makes every host task conflict on the same file. Split it mechanically
into cohesive modules so later host cards can own a small file set, without
changing rendering, logs, protocols, or behavior.

## Suggested structure

Aim for ~6-8 modules plus a shared internal header, not 20 tiny files. Keep
`Host` state in `host_internal.h` (or a similarly named header) so modules can
share it without duplicating structs. Reasonable cut lines, based on existing
`/* ---------- ... ---------- */` sections:

- `host_internal.h` — shared includes, constants, types/enums, `Host` struct,
  shared prototypes/helpers
- `host_platform.c` — Wayland seat/registry/xdg-shell/shm/output/window/event
  loop, fonts/shaping, input dispatch/cursor bindings
- `host_render.c` — software surface drawing, styled text, gutters, modeline,
  scrollbars/geometry and host scroll state where separable
- `host_input.c` — xkb key token conversion, repeat, pointer/touch/axis,
  transient prompt key routing if separable from platform
- `host_prompts.c` — transient prompts, completion/suggestions/recents,
  session picker/attention overlays, execute prompt where practical
- `host_special_views.c` — Options, Man, Samples, Buffers, Help/Describe,
  confirm dialog (or split Options/Man/Samples/Buffers if cleaner)
- `host_commands.c` — `HostCommand` registry/table, dispatch, describe key,
  profile bindings/commands where practical
- `host_clipboard.c` — clipboard/primary/kill-ring bridge
- `wayland-host.c` — `main`, top-level event loop/wiring and any remaining
  glue; should shrink substantially (target well under ~10k lines if
  practical)

Exact module split is yours; prioritize clear file ownership and compile
independence over perfect layering. Avoid turning `host_internal.h` into a new
monolith of duplicate logic; move definitions once.

## Requirements

- Pure mechanical refactor: no behavior, output/log format, protocol, PPM,
  geometry, timing-budget, or canonical contract changes. Move functions and
  needed declarations; convert only functions needed across translation units
  from `static` to external linkage, and keep file-local helpers static.
- Update `Makefile` for the new object files/dependencies and keep the
  existing build flags, syntax library linkage, `-lpthread`, and generated
  protocol files intact. `make -C host-wayland` must compile with
  no new warnings (`-Wall -Wextra`).
- Keep build cost bounded: measure clean and incremental builds. The previous
  budget is ~2s clean host build; parallel make (`-j2`) is fine but do not
  require a huge flag change. Do not change `CC`/`CFLAGS` defaults.
- Update only the short module note in README; preserve all existing README
  feature documentation.
- If you find a genuine pre-existing bug while moving, note it in the report
  rather than fixing it in this refactor commit.

## Acceptance

- `make -C host-wayland clean && make -C host-wayland -j2`
  succeeds with no new warnings; report clean and incremental times.
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern); with 001's
  split layout if landed) and the full `./test-headless.sh` suite passes.
- Spot-check PPM/log outputs are unchanged (the existing tests compare PPMs;
  additionally compare a small `--exit-after-ready`/scenario PPM or log prefix
  if useful).
- `./bin/trich-check.sh` still passes if it exercises host
  build/run paths.
- Report final file list, line counts, symbol changes, clean/incremental build
  times, and commands/results.

## Worker instructions

- Before editing, confirm with the lead that host-wayland is quiescent; do
  not start if another host worker is active.
- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-002"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-002-host-split "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit the refactor (prefer one commit; a second mechanical cleanup commit is
  acceptable if clearly documented). Report branch, hash, tests/results,
  build timings, and any pre-existing issues found.
