# 035 — About buffer: clickable paths, PID, and Trich version

Status: done 2026-12-23 — merged `4892e73b4` (About Version from package.json via build/trich_version.h, Host PID, clickable dir_link path rows with scaled hit/cursor/pointer + open-dir/open-file requests incl outside-work, link logs/readme/tests; lead validation: full host check 73/73 PASS 46.8s, tests/104 x2 PASS; worker also full check PASS x1 + 104 x2)
Priority: p2
Area: host UI / About help view
Verified against: main `43953c0c6` (2026-12-23; 075/033/082/088 merged; 083 merged `2734c95ec`; 084 merged `6a9050315`; 089/090 ready)
Touches: `host-wayland/{host_special_views.c,host_internal.h,host_input.c,host_render.c,host_platform.c,wayland-host.c,Makefile,README.md,tests/104-about-describe-command.sh}`.
Conflicts: host special/pointer/input/render files serialize with all host
cards, and tests/README/Makefile edits with queued 089 (host test
infrastructure); keep About read-only (no service mutation/seq bump on
open/close/scroll) and token/secret-safe. Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`.

## Owner feedback / current state

Owner feedback (2026-12-22): "`c-h a` paths should be links, missing PID,
version (maybe take of trich version, incr periodically?)" — owner confirmed
using the Trich version approach with periodic increments.

Current native About view is a static text special view:
- `host-wayland/host_special_views.c`
  `host_about_build_lines()` emits `Trich`, Runtime, Locations and
  Licence lines (host binary/build/protocol/adapters/service/profile/workspace/
  working dir/init/options/COPYING). Lines are plain strings drawn by
  `host_help_draw_lines()`; no path link model, no rendering as links, no
  pointer hit-test/click, no cursor/hover/action, no PID and no version line.
- `host_about_open`/`host_about_script`/`host_about_key`/`host_about_draw_*`
  handle read-only open/scroll/close/bury/status; global keys/pointer layout
  must stay intact.
- Root `package.json` has `"version": "0.1.2"`; Electron `js/about.mjs`
  shows version/PID/runtime and Locations rows use clickable `div(path, '',
  { 'data-run': 'open link', 'data-path': path })`. Electron `Trich.version()`
  in `js/main.mjs` derives `base-<count>`/periodically increments a version
  cache; native should use a truthful native equivalent derived from the Trich
  package version (no fake Electron/Node values).

## Requirements

- Add Runtime fields:
  - `Version: <version>` from the root `package.json` version (compile-time
    define or small generated header; no runtime node dependency needed).
    Match the Trich version line format/approach (`0.1.2`, optionally
    `-native...`); document how it increments periodically / follows Trich
    version bumps so it is not hardcoded in C.
  - `Host PID: <getpid()>` (and service PID if cheaply available without new
    protocol secrets; otherwise document host-only PID). Do not expose env/
    tokens/secrets.
- Make About path rows real clickable links like Electron `js/about.mjs`:
  - Identify path rows (Profile Config/Init File, Workspace Root, Working Dir,
    Profile/Config/Secrets/Home/App/Profile Dir/COPYING as truthfully
    available) in the About line/link model; draw path text in link style
    (existing link/emph color convention) and only path segments (not labels)
    as clickable.
  - Pointer hover/cursor (`pointer`), pointer click hit-testing using the same
    scaled row geometry as drawing/scroll/partial redraw; clicking a directory
    path opens/focuses that Dir (existing `open-dir`/goto-home alias rules as
    appropriate) and clicking a file/COPYING opens it (existing `open-file`
    path/line rules); per owner direction 075, do not reject paths outside
    `--work` merely for leaving the workspace — attempt absolute/`..`/symlink
    open-file/open-dir clicks and report normal OS/structured errors when
    denied; keep aliases as defaults and never leak tokens/secrets. Click
    action logs bounded safe `about_link` evidence; stale/out
    of range clicks safe no-op; no mutation/seq bump for About itself (normal
    open file/dir can request normally).
  - Keep plain text lines/read-only scroll/close/bury/key routing and
    light/dark/scale/partial-redraw/PPM behavior; no new modal.
- Update `README.md` About section and `tests/104-about-describe-command.sh`
  assertions for Version/PID, link styling/pointer cursor/click open, safe
  logs, token/non-leak; keep all existing About/Describe Command behavior.

## Acceptance

- `make -C host-wayland check` passes once; run
  `tests/104-about-describe-command.sh` twice for new link/pointer assertions.
- Report branch, commit hash, exact test results/evidence (PPM/log/click
  request), version source/increment note, and residual limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-035"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-035-about-links "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
