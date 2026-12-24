# 108 — About: clickable link to the global config (`~/.config/trich/init.json`)

Status: queued: ready — owner feedback 2026-12-24: missing a link to the
global config (the global init JSON file) on the About page.
Priority: p2
Area: host About locations / path links / profile+global init config
Verified against: main `38b6342ef` (2026-12-24; About Locations in
`host_special_views.c` `host_about_build_model` lists Profile/Profile
Config/Init File/Workspace Root/Working Dir/App Dir/Options/COPYING but no
global init path; global declarative init is
`${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json` per launcher
`init_config.go`/`bin/README.md`; 035 About links merged)
Touches: `host-wayland/{host_special_views.c,host_internal.h if a
path field/host option is needed,host_commands.c if path resolution/script
hook is shared,README.md,tests/104-about-describe-command.sh,new focused
about test if needed}`; `bin/README.md` only if About docs live
there; no logic-go/service/protocol/launcher production behavior changes (use
the launcher/JS config-home resolution rules in host About metadata only).
No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** queued **118** (host
promotion of persistent built-ins/About buffer model/render/link stack)
edits the same `host_special_views.c` About fields/locations/link functions and
tests — true same-area conflict; serialize (118 first or 108 after 118's About
model) or explicit named split only if lead assigns About structure to 118 and
108 adds its link row/field. **Split required (not hard)** with merged **099** (`14e3bfa26`)
if `host_commands.c` shared resolver hook overlaps top command sections (099
owns top commands/keys; 108 owns About path resolver hook) — named split or
serialize. Active **101** owns host_render/man; 108 doesn't edit host_render
(host_special_views/commands/internal only; README doc-only) => production
parallel-safe. Active **111** is logic-go restore/service/socket; 108 host-only
=> parallel-safe (bin README docs only). Queued **104** removes hints in
host_special_views/render; split named hunks (108 About link/data; 104 hint
text) or serialize. Queued **106** touches host_special_views/commands/internal
cwd paths; split or serialize. Queued **109/110/115/116/117/118/119** overlap
host commands/internal/render/tests in different sections — named split or
serialize. **Doc-only coordination:** README About/docs/test numbering/PPM
baselines and bin README; lead integrates docs. **Parallel-safe with:** active
**101**, active **111**, queued **114** (samples/tests096/142 disjoint production;
README docs only), **119** (touchpad scroll host_input/trich-host; 108
special_views/commands; disjoint production). Preserve 075 path-attempt policy
(attempt absolute/`..`/symlink opens, OS errors surface), About read-only
behavior, bounded links/logs and redaction/non-leak (never log secrets,
profile contents, or environment values beyond the safe path being shown). Do
not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Show the global declarative init config path on the About page as a clickable
file link next to the profile `Init File` row, using the same path the
launcher/JS profile config uses for global init. The owner should be able to
open `${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json` directly from
About.

## Current state (verified on main `38b6342ef`)

- About `host_about_build_model()` in `host_special_views.c` builds
  `Locations`: `Profile`, `Profile Config` (path from
  `h->opt.profile_config_path`), `Init File` (same profile config path),
  `Workspace Root`, `Working Dir`, `App Dir`, `Options`, and `COPYING`.
  Path rows use the existing `HostAboutLink` model
  (`host_about_add_path_line`) with link-colored path values, scaled pointer
  hit-testing, and `open-dir`/`open-file` requests on click; `Profile Config`/
  `Init File`/`COPYING` already open files.
- Global declarative init is supported by the Go launcher/JS profile config:
  `${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json` (same
  `trich-init-input/v1` schema as profile `init.json`, layered between global
  opt and profile opt/init; missing/invalid warnings documented in
  `bin/README.md`/`logic-go/README.md`). About does not display or link this
  global init path at all.
- About link count/caps (`HOST_ABOUT_MAX_LINKS=8`) and `tests/104` assert the
  current Locations rows/links/logs; adding one path row needs intentional
  link/PPM/log/README updates without breaking existing Profile/Init/Workspace/
  Working/App/COPYING behavior.

## Requirements

- Add a Locations row (e.g. `Global Init` or `Global Config`, label matching
  the existing About style) that resolves and displays the global declarative
  init path exactly as the launcher/JS profile config resolves it: use
  `XDG_CONFIG_HOME` when set to a safe absolute dir, else `$HOME/.config`
  (match existing config-home/security rules, no `.`/relative/unsafe fallback
  surprises; host may need a small bounded resolver mirroring
  `configHomeDir`/init path logic without spawning Node/Go). Show the resolved
  path even if the file/dir is absent (so it is actionable), or an explicit
  bounded `(unavailable)`/`(unset)` only when HOME/XDG cannot be resolved;
  never show secrets/env values beyond the safe path.
- Make the path value a real clickable `HOST_ABOUT_LINK_FILE` link like
  `Init File` (`open-file` with line/col 1, replace:true on click via existing
  `host_about_open_link`/scaled hit-testing); existing 075 path-attempt rules
  apply (absolute/`..`/symlink attempted, structured OS/service error/yell on
  missing/denied target leaving About usable; stale/out-of-range clicks
  safe no-op). Add bounded safe `about_link` log region/name for the new row
  (e.g. `global_init`) and include it in link selection/hover/PPM.
- Keep About read-only/no service mutation on open/scroll/refresh; preserve
  existing link count cap (raise only if required and bounded), row wrapping/
  bounds/small-window behavior, dark/light/scale PPM, and non-leak.
- Update `README.md` About section (Locations/link rows/path resolution),
  `tests/104-about-describe-command.sh` (assert row text/path link, click
  sends `open-file` for the global init path, missing/denied safe error,
  pointer/hover/cursor, PPM/link styling, logs/redaction), and any About test
  helpers/fixtures for XDG_CONFIG_HOME/HOME temp roots. Add focused coverage
  for both XDG_CONFIG_HOME-set and HOME-fallback paths.

## Acceptance

- `tests/104-about-describe-command.sh` + any focused About test pass twice;
  full `make -C host-wayland check` passes; PPM/log evidence covers
  the new Global Init link in dark/light/scale, click request, hover/cursor,
  missing-file error path, and token/secret non-leak.
- Report branch, commit, exact tests/PPM/log evidence, path-resolution rule,
  and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-108"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-108-about-global-config "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
