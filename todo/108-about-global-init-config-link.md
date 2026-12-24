# 108 — About: clickable link to the global config (`~/.config/trich/init.json`)

Status: queued: ready — owner feedback 2026-12-24: About link to global declarative config (`${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json`); 035/100/101/106/111/116/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 108 worker
Priority: p2
Area: host About locations / path links / profile+global init config
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `host-wayland/{host_special_views.c,host_internal.h if a
path field/host option is needed,host_commands.c if path resolution/script
hook is shared,README.md,tests/104-about-describe-command.sh,new focused
about test if needed}`; `bin/README.md` only if About docs live
there; no logic-go/service/protocol/launcher production behavior changes (use
the launcher/JS config-home resolution rules in host About metadata only).
No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** queued **118** (host promotion of persistent built-in/About buffer model) edits the same `host_special_views.c` About fields/locations/link functions and tests — true same-area conflict; serialize (118 first or 108 after 118's About model) or explicit named split only if lead assigns About structure to 118 and 108 adds its link row/field. Active **064** options/opt/polish touches host_special_views/commands/render/tests Options sections and active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures; shared commands/README require named function/hunk split or doc-only coordination; 108 owns About global-init link row/resolver only — named function/hunk split or serialize. **Split required (named hunks):** **104** host_special_views/render hint text vs 108 About link/data; **107** host_input/commands vs About resolver; **109** pointer/PRIMARY input/commands; **110** Assist link/pinned footer geometry; **117** internal palette if added; **119** touchpad scroll host_input/wayland vs About special_views/commands (production disjoint); **122** tab-bar host commands/input; **124** palette/theme/options sections; **098** logic-only service production disjoint (docs only). Merged **106** cwd/path model, **111** restore salvage, **116** Dir header, **127** per-pane modelines preserve. **Doc-only coordination:** README About/docs/test numbering/PPM baselines and `bin/README.md`; lead integrates docs. **Parallel-safe with:** **098** (logic-only service), **113** (runner files disjoint; docs/timing coordination with 064/070 bench docs), **107** (host special_views/commands vs host_input/core disjoint production), **119** (touchpad scroll vs About special view), **117** (host_render chrome vs 108 avoids render unless internal palette split). Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve 075 path-attempt policy (attempt absolute/`..`/symlink opens, surface OS errors), About read-only behavior, bounded links/logs, link cap, and redaction/non-leak (never log secrets, profile contents, or environment values beyond the safe path shown). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
