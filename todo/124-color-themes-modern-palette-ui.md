# 124 — Named color themes and modern palette trial with light/dark UI

Status: queued: ready (owner direction 2026-12-24) — unify duplicate UI/tree-sitter palettes, accessible modern dark/light family keeping Solarized default/aliases, extend `--theme`/commands/script/Options with palette+light/dark switching; 063/111/106/114/115/116/120/121/125/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 124 worker
Priority: p1
Area: host palette/theme system / syntax palette unification / Options+command UI / CLI+script / profile option / tests+docs
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches:
`host-wayland/{host_render.c,host_internal.h,wayland-host.c,host_commands.c,host_special_views.c,host_assist.c,host_input.c,host_prompts.c,host_vc.c,host_processes.c,host_markdown.c,host_platform.c,README.md,TEST-COVERAGE.md,tests/*.sh}`;
`syntax/{host_bridge.c,host_bridge.h,host_bridge_check.sh,engine/host_bridge_test.c,engine/acceptance_test.c,palette/*,README.md}`;
`bin/{trich-option-schema.mjs,README.md,*-check.sh}`;
`logic-go/fixtures/option_schema_manifest.json`, `option_schema_parity*.json` if option schema/parity touched, option docs/changelog only as additive.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active **064** WIP `f4a9bc4` owns top/processes/options option schema/overlay host_processes/commands/input/render/special_views/README/tests and active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures; 124 owns unified palette/theme registry, `--theme`/command/script/profile option/Options theme controls, syntax bridge palette/acceptance fixtures, and option schema/parity fixtures — named file/section ownership or serialize with 064/070 on shared host files, options, and bench/docs. **Split required (exact named file-section ownership):** live **104/105/107/108/109/110/117/119/122** own their feature sections in shared host files (hint text, VC log highlight, isearch, About/special views, input/PRIMARY, Assist, pane chrome, scroll pipeline, tab-bar geometry/colors) — assign named function/hunk ownership or serialize; **098** owns logic service views/ring production (option schema/fixtures coordinate with 124's option schema work); **113** runner files production disjoint (docs/timing only); **064** option/palette/theme sections named split or serialize. Merged **063/106/111/114/115/116/120/121/125/127** baselines preserve safe actions, current-dir/modelines, hidden-tab geometry, top/display keys, Man/samples/symbol keymap behavior. **Hard file conflict (option schema/fixtures):** active **064** WIP `f4a9bc4` edits `bin/trich-option-schema.mjs` + `logic-go/{option_schema.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}` for top options — same option schema/parity-fixture area as 124's `core.theme.palette` schema/fixtures; serialize 124 after 064 or lead assigns named schema sections with one fixture-regeneration owner. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098** (logic-only service production; only option fixtures/docs beside 124's option schema work — verify disjoint), **113** (runner files disjoint; docs/timing coordination), **117/119** only with named host_render/internal/theme splits or avoid; verify active 064/070 before launch. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve Solarized default/aliases and existing theme behavior, 075 path-attempt policy, accessibility/contrast budgets, canonical syntax fixtures, and redaction; no full theme-file engine. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner direction / current state

Owner feedback (2026-12-24): Trich currently uses Solarized (2011-era,
low-contrast and dated); evaluate modern palettes and make theme switching easy
to try without breaking default behavior. Include a UI for switching theme and
light/dark.

Current state:
- `host-wayland/host_render.c` owns `host_palettes[2]` (`HostPalette` with
  ~30 semantic UI slots + 17 lexical syntax classes). Almost all host drawing
  calls `host_palette(h)`; only tests/fallback use literal RGB.
- Colors are pure Solarized: dark `base03 #002b36` / light `base3 #fdf6e3`;
  Electron Bred's `js/theme-solarized*.mjs` is Solarized-only. Several current
  syntax/error accents are ~3.2–3.4:1 on dark base03; light keyword/string/
  yellow are ~2.9–3.0:1 on base3.
- `syntax/host_bridge.c` has a second independent `host_palettes[2]` for
  tree-sitter spans (14 classes), checked against
  `syntax/palette/solarized_tokens.json`; several classes disagree with
  `HostPalette` (comment/function/preprocessor etc.).
- Theme state is boolean `h->theme_light`; `host_theme_name()` returns
  `dark|light`; `--theme dark|light`, commands `dark mode`/`light mode`/
  `toggle theme`, script `theme dark|light|toggle`, Options overlay
  `core.theme.mode` enum `[dark, light]`, Node schema
  `bin/trich-option-schema.mjs`, Go manifest/fixtures, and profile config.
- `host-wayland/README.md` M7-T12 table still lists older dark values
  (`#1e1e1e`), while code uses base03 — docs drift.

## Requirements

1. **Single palette source of truth.**
   - Unify UI + lexical + tree-sitter palette data so one palette family/mode
     drives `HostPalette`, tree-sitter bridge spans, Markdown/Man/VC/top/Dir/Code,
     prompts/overlays/tabs/top bar/gutters. Remove the divergent hardcoded
     values in `host_bridge.c` (or make the bridge consume the selected host
     palette via a clean API), and keep `syntax/palette/*` metadata/checks in
     sync. Do not leave tree-sitter highlighting on Solarized while UI changes.
   - Replace `h->theme_light`-only identity with a palette ID/family + polarity;
     keep a small helper for dark/light polarity/redraw/hash/assist-cache use.
     Changing palette must invalidate visual/hash caches and redraw; per-host
     window only — no service/context/seq/canonical `.state`/`.frame`/`.trace`
     changes.

2. **Built-in named palettes.**
   - Keep current Solarized dark/light as the **default** and preserve existing
     `dark`/`light` names/aliases so existing PPM/ink tests and behavior stay
     green.
   - Add at least one modern family with dark and light variants (e.g.
     `modern-dark`/`modern-light` as canonical IDs, or a family `modern` +
     mode). Seed from a modern neutral/accessible palette (GitHub Primer-like
     or Catppuccin Mocha/Latte, adjusted for readable code): neutral layered
     surfaces, clear text hierarchy, semantic accents (blue focus/selection,
     red error, green add, yellow/orange warning/function, violet links,
     cyan types). Target body text >= 4.5:1 (aim 7+), syntax/UI accents >= 3.5:1
     per existing syntax threshold, distinct classes (no near-duplicate
     colors), light theme not cream.
   - No full theme-file/plugin engine or arbitrary user JSON palettes needed
     initially; a compact built-in palette table/registry is enough to try.
     Keep palette metadata documented from the single source (fix stale README
     table).

3. **Switch UI + CLI/script parity.**
   - `--theme` accepts legacy `dark|light` (Solarized aliases) and the named
     variants, e.g. `--theme modern-dark`, `--theme solarized-dark` (normalize
     solarized aliases to legacy if needed), reject unknown cleanly.
   - Command palette (`A-x`) retains `dark mode`/`light mode`/`toggle theme`
     and adds switching for every built-in palette family (e.g. named
     `modern ...`/`solarized ...` or `next theme`/`previous theme`/cycle).
     `toggle theme`/`dark mode`/`light mode` flip polarity within the active
     family; `dark`/`light` defaults still map to Solarized.
   - Script `theme <name>` accepts legacy and named variants; `toggle` flips
     polarity in the active family. Keep script/CLI/log behavior documented.
   - Options overlay: add an additive selectable/toggleable option for the
     palette family (e.g. `core.theme.palette` enum `[solarized, modern]`,
     default `solarized`, dynamic host default) alongside existing
     `core.theme.mode` dark/light; changing either applies immediately,
     redraws, and logs effective palette/mode. Keep `core.theme.mode`
     `dark|light` schema/profile compatibility unchanged. Add `core.theme.palette`
     to Node option schema, Go manifest/fixtures, profile/global bridge and
     Options metadata as needed (profile/global override precedence and
     per-window isolation preserved; no theme/zoom bridge regressions).
   - Logs/status: keep existing `host_theme theme=dark|light source=...` and
     `host_status ... theme=dark|light` for default Solarized behavior; for
     named themes return/log their canonical ID (e.g. `modern-dark`) plus
     optionally additive `palette=<family> mode=<dark|light>` fields. Existing
     regex/status contracts for `dark|light` remain compatible.

4. **Tests and docs.**
   - Default Solarized dark/light PPMs and existing tests remain byte-equal.
   - Add focused coverage for modern-dark/light and switching:
     editor lexical + tree-sitter syntax, Dir selected rows, Code diff/selected
     rows, Man headings/body/links, Markdown styles/links/code, VC diff/log,
     `top`/processes, Assist/VC/Dir footer, tab/top bar, prompt/overlays,
     pane focus/divider/gutter, selection/cursor, `--no-syntax`.
   - Cover `--theme` flag/legacy aliases/unknown rejection, command palette
     filtering/execution for palette switches, script `theme`, Options overlay
     `core.theme.palette`/`core.theme.mode` changes + redraw/hash/cache
     invalidation, profile/global option precedence, per-session isolation,
     logs, token non-leak.
   - Update syntax host-bridge/acceptance checks for palette family/mode,
     contrast threshold, duplicate-color checks and JSON<->C sync. Keep
     `host_bridge_check.sh` and syntax acceptance PASS.
   - README/TEST-COVERAGE: document palette source, all theme IDs, CLI,
     commands, script, options, logs, UI behavior; fix stale M7-T12 table.

## Acceptance

- `syntax/host_bridge_check.sh` and syntax `make check` (host
  bridge/acceptance incl palette/contrast) PASS; report exact commands/times.
- Focused host theme scripts (existing `075-m7-theme.sh` plus new/affected
  palette scripts) PASS twice; `make -C host-wayland check` PASS
  once (use supported `HOST_TEST_JOBS` if needed and report).
- `go test ./...` if Go option docs/fixtures touched; launcher/profile/option
  schema parity checks PASS if `core.theme.palette` added
  (`trich-option-schema-parity-check.sh`, profile/native checks).
- Manual/PPM evidence: default dark/light unchanged; modern-dark/light
  screenshots/PPM probes for editor+Dir+Code+Man+Markdown+VC+top+Assist+tab/top
  bar; contrast numbers/duplicate-color checks; theme switch logs; Options
  overlay palette/mode toggle; per-session isolation.
- Report branch, commit hash(es), exact commands/results, palette hex tables,
  residual limitations, docs updates.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-124"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-124-color-themes "$WT" main`
  (reuse/reset it if it already exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, palette contrast table, evidence, residual risks.
