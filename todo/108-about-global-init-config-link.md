# 108 — About: clickable link to the global config (`~/.config/trich/init.json`)

Status: queued: ready — owner feedback 2026-12-24: About link to global declarative config (`${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json`); 035/100/101/106/111/116/127/064/070 merged baselines; no active workers; no active 108 worker
Priority: p2
Area: host About locations / path links / profile+global init config
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_special_views.c,host_internal.h if a
path field/host option is needed,host_commands.c if path resolution/script
hook is shared,README.md,tests/104-about-describe-command.sh,new focused
about test if needed}`; `bin/README.md` only if About docs live
there; no logic-go/service/protocol/launcher production behavior changes (use
the launcher/JS config-home resolution rules in host About metadata only).
No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** queued **118** (host promotion of persistent built-in/About buffer model) edits the same `host_special_views.c` About fields/locations/link functions and tests — true same-area conflict; serialize 118 first or 108 after 118's About model, or explicit named split only if lead assigns About structure to 118 and 108 adds its link row/field. **Split required (named hunks):** live **104** host_special_views/render hint text vs 108 About link/data; live **107** host_input/commands vs About resolver; live **109** pointer/PRIMARY input/commands; live **110** Assist link/pinned footer geometry; live **117** internal palette if added; live **119** touchpad scroll host_input/wayland vs About special_views/commands (production disjoint); live **122** tab-bar host commands/input; merged **124** palette/theme baseline; live **098** logic-only service production disjoint (docs only). Merged **064** (`1ae4c41` Options overlay edit/reset in host_special_views/host_commands/internal/tests163), **070** (`42a7704` host_special_views pointer parity/host_render overlays/tests164), **106** cwd/path model, **111** restore salvage, **116** Dir header, **127** per-pane modelines are preserve-only baselines.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README About/docs/test numbering/PPM baselines and `bin/README.md`; lead integrates docs. **Parallel-safe with:** **098** (logic-only service), **113** (runner files disjoint; docs/timing coordination), **107** (host special_views/commands vs host_input/core disjoint production), **119** (touchpad scroll vs About special view), **117** (host_render/chrome vs 108 avoids render unless internal palette split); others named splits/avoid. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve 075 path-attempt policy (attempt absolute/`..`/symlink opens, surface OS errors), About read-only behavior, bounded links/logs, link cap, and redaction/non-leak (never log secrets, profile contents, or environment values beyond the safe path shown). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
