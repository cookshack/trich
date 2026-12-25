# 137 — Editor ruler guide (`ruler.enabled`/`ruler.col`, Bred ext/ruler parity)

Status: done 2026-12-25 — merged `8d472ce` (rebased `274003d`+`7b19b8b`+`1cfe941`+`5fd5f59`+`bd25e02` onto main; host_unit union + EAD cleanup): additive `ruler.enabled` bool default true schema/parity across bin/Go/manifest fixtures alongside `ruler.col` int 100; host ruler geometry/draw/hash/clip/palette gutter_border (dark/light/modern), service editable + core-local guide with gutter/scroll/zoom/scale2/partial-hash behavior, non-editable/Dir no-ruler, profile/global/Options live resolution + pending bridge, `enable ruler`/`buffer enable ruler` commands + bounded window-only per-buffer override, `tests/180-ruler-guide.sh` 663 lines + host_unit 64 checks; README/TEST-COVERAGE/PROTOCOL docs. Gates: worker focused 075/091/093/094/113/123/155/180 PASS twice + 129/180 PASS, full host 118/118 PASS jobs1 wall 264.9s, host-unit 527/0, schema/profile checks PASS; lead post-rebase focused 180/075/091/093/094/113/123/155/129 PASS 9/9 9.6s, host-unit 767/0; main full gates after 4-way merge. Residual: Fill-to-ruler/A-q deferred per card; `buffer enable ruler` bounded window-only override not persisted; universal-prefix disable variant not modeled; no interactive integer stepper for ruler.col (script/profile/global works).
Priority: p1
Area: host editor rendering / ruler guide / option schema+overlay / commands / tests+docs
Verified against: main `5b44ace` (2026-12-25; planner sync #71; 134/149 merged; 131/137/158 WIP on main; 159 WIP branch; 150-157/160 queued)
Touches: `host-wayland/{host_render.c,host_input.c,host_commands.c,host_internal.h,host_special_views.c if Options metadata/ruler toggle hook needed,README.md,TEST-COVERAGE.md,tests/123-option-scope.sh if option row updates,tests/075-m7-theme.sh if theme PPM,new focused ruler test,host_unit_tests.c if geometry helper}`;
`bin/trich-option-schema.mjs`, `logic-go/{option_schema.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json,option_schema_test.go}` for additive `ruler.enabled` schema/parity only; `bin/{trich-profile-check.sh,trich-profile-config-check.sh}` only if schema fixtures checks expect list; no logic-go service/restore/PROTOCOL changes, no launcher/bench/theme-engine changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** theme/palette baseline, **127** per-pane modelines, **064** option-schema/host options baseline, **070** symbol/bench baseline, **112/106/116/120/121/125/126** preserve-only baselines. **Split required (named sections):** live host cards **128/129/131/133/134/136** share `host_render.c`/`host_input.c`/`host_commands.c`/`host_internal.h`/README/PPM tests in other functions: 137 owns ruler guide drawing geometry/clip/hash and ruler option/commands; 128 owns palette/active-line/cursor, 129 owns modeline/Dir header, 131 owns Describe Key/ASCII utility views, 133 owns modified-on-disk popup, 134 owns clear echo on input, 136 owns Docker Containers/Details; named function/hunk/test ownership or serialize. **Option schema/parity:** `bin/trich-option-schema.mjs` + `logic-go/{option_schema.go,fixtures/option_schema_manifest.json,option_schema_parity.json,option_schema_test.go}` + profile schema checks: merged 064/124 baseline preserves existing `ruler.col`/other options; 137 adds only additive `ruler.enabled` bool default true (and keeps `ruler.col` default 100/source ext/ruler/ruler.mjs), regenerate/update parity fixtures/tests; verify no live option-schema card active (124/064 merged; 135/132 logic slices production disjoint). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** logic-only **098/130/132/135** (service production disjoint; option_schema.go parity fixture coordination only), **113** runner files disjoint (docs/test-numbering), host cards only with named function/test-hunk splits or serialize. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, 124 theme/palette, 127 modeline geometry, no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing the ruler". Electron Bred's ruler
extension (`ext/ruler`) draws a thin vertical column guide at `ruler.col`
(default 100) in editable buffers when `ruler.enabled` (default true) is set,
offers `enable ruler`/`buffer enable ruler` commands and `A-q fill to ruler`.
Native already carries `ruler.col` in the option schema (default 100) but
draws no ruler and lacks `ruler.enabled`.

## Current state

- Bred `ext/ruler/ruler.mjs` + `lib/@cookshack/codemirror-ruler.js`:
  declares options `ruler.enabled` bool default 1 and `ruler.col` int default
  100; editor view addon `Ruler.make({col})` prepends `.cm-ruler-w` overlay
  `pointer-events:none; position:absolute; top:0; left:0; width:100%;
  height:100%; overflow:hidden` containing `.cm-ruler-vert` 1px vertical
  line `border-left:1px solid`, positioned `left = col*defaultCharacterWidth
  + gutter + line padding-left`; reacts to option changes/viewport; hidden/
  off when `ruler.enabled` false (`wexts make` returns []); commands
  `enable ruler` (`Ed.enable(u,'ruler.enabled')`) and `buffer enable ruler`
  (`Ed.enableBuf`), `Fill to ruler` bound `A-q` in ed (`Ed.fill(view,
  ruler.col)` reflows current paragraph via `Wrap.wrap(text,col)` preserving
  bep). Prompts/vc/code buffers set ruler.enabled=0 locally.
- Trich option schema already includes `ruler.col` int default 100 source
  `ext/ruler/ruler.mjs` in `bin/trich-option-schema.mjs`,
  `logic-go/option_schema.go`, `fixtures/option_schema_manifest.json`/
  `option_schema_parity.json`, docs/bin README, tests 123/085/profile checks;
  native host has no `ruler.enabled` schema entry, no ruler drawing/geometry/
  hit/color in `host_render.c`, no ruler option lookup in host renderer, and
  no `enable ruler`/`buffer enable ruler`/`fill to ruler` commands. Option
  overlay displays schema-meta options from profile config (tests/123 show
  ruler.col row). Host editable draw has gutter/text x0/cell_w/scroll/scale,
  partial redraw/hash, modeline rows (127/129) to respect.

## Requirements

- Add additive `ruler.enabled` bool option (default true, source
  `ext/ruler/ruler.mjs`) to Node option schema, Go option schema, manifest/
  parity fixtures/tests, profile/config checks/docs; keep `ruler.col` int
  default 100 existing contract (validate/clamp safely in host/renderer, e.g.
  only draw when col > 0 and within visible pane content columns/positive;
  Option overlay/profile/global precedence works via existing option layers).
  Host reads effective rules (`ruler.enabled`, `ruler.col`) from profile/
  options/option_changes; changes apply live/redraw invalidate; preserve
  existing options schema/parity assertions/tests; no new deps.
- Render Bred-style ruler guide in editable buffers (service editable and
  core-local editable) when enabled: thin vertical column line at column
  `ruler.col` (using cell width + text origin/gutter + horizontal scroll
  offset; clipped to pane content rect below top line/modeline; scale2 and
  zoom aware; hidden when offscreen/disallowed/disabled; not drawn in
  non-editable/special views unless explicitly applicable like Bred prompts/
  vc off). Use active palette subtle-but-visible color (e.g. dim/border token)
  that remains legible in dark/light/modern-dark/modern-light without
  overpowering text; pointer-none (does not alter text hit-test/click/select/
  modeline/scroll/close/ruler is behind text/draw order so glyphs remain
  readable); include ruler in visual hash/partial-full redraw parity/damage;
  clear stale pixels on disable/option change/resize; no ruler when disabled,
  non-editable, width <= col, hidden-tab/modeline geometry correct; preserve
  cursor/active-line underline/selection/preview/scroll geometry.
- Commands/keys: add Bred parity command `enable ruler` (toggle/set
  `ruler.enabled` with universal/prefix semantics if existing option-command
  pattern; at minimum toggle global/effective option and log redacted) and
  `buffer enable ruler` if per-buffer host override mechanism feasible
  (otherwise document scope and implement global/profile option toggle/
  Options overlay edit for ruler.enabled; preserve `ruler.col` overlay edit);
  consider `fill to ruler` / `A-q` paragraph wrap-to-`ruler.col` parity only
  if existing core/service supports deterministic wrap (if adding, preserve
  point/undo/canonical contracts and C/Go parity; if not implementing in this
  slice, document residual limitation and keep owner-requested visual ruler
  primary). Ensure `describe-key`/A-x/command list/Option overlay /profile/
  script option tests cover ruler commands/options; do not add default `A-g`
  bindings.
- Tests/docs: update option schema parity/profile/config tests for
  `ruler.enabled`; add focused ruler test (default enabled col 100/line at
  expected pixel col/gutter+scroll offset; disabled no pixels; custom col
  option/profile/global/Options change live; horizontal scroll/scale2/
  modeline/current-dir/selection/cursor/active-line underline; dark/light/
  modern PPM; narrow/edge col hidden; partial/full redraw hash; no hit-test/
  pointer interference) and host unit tests for geometry helper if added;
  update `host-wayland/README.md` + `TEST-COVERAGE.md`, `bin/README.md`
  option table, option docs; run schema parity/profile/native checks where
  option schema touched (`bin/trich-option-schema*-check.sh`,
  `trich-profile-check.sh`/config check as applicable, Go option schema
  tests) and `go test` if touched. Coordinate test-numbering with 113.
- Non-negotiables: preserve C host + Go logic service split, canonical
  contracts, 075 path-attempt policy, roles/redaction, 124 palette/theme
  behavior, 127 modeline/layout geometry, 129 modeline/Dir changes if
  active; no logic-go service/restore/PROTOCOL behavior changes beyond
  option schema parity; no launcher/bench/theme-engine changes and no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Option schema/parity checks PASS (`bin/trich-option-schema-parity-check.sh`
  or current checks, profile/config/native checks as applicable, Go
  option_schema tests) and `go test ./...` subset PASS if logic-go
  option_schema touched; focused ruler test + affected option/theme tests PASS
  twice; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once
  with unrelated flake rerun documented.
- PPM/log evidence: ruler line present at expected column by default col 100/
  custom col, disabled/no pixel when off/0/offscreen, updates live from
  options/profile/global/Options overlay, scales/scrolls/modeline/current-dir
  geometry correct, dark/light/modern PPM counts/positions, partial/full
  redraw parity, no hit-test/text/cursor/underline regressions, token/path
  non-leak; `ruler.enabled` option schema/overlay/docs evidence.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  option schema changes, docs updates, residual limitations (including
  fill-to-ruler decision if deferred). Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-137"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-137-ruler "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Respect named ownership splits with host
  cards 128/129/131/133/134/136 if active; do not edit logic-go service
  production slice cards 130/132/135 (option_schema.go/fixtures parity only;
  coordinate if active schema work).
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, option-schema changes, residual risks.
