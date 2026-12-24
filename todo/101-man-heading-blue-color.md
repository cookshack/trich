# 101 — Man page headings use Trich's heading/syntax blue (`--clr-nb0`/syntax2), not emphasis cream

Status: done 2026-12-24 — merged `f160d4391` (host_man_span_color maps style heading to pal->syntax[SYN_TYPE] #268bd2 Trich --clr-nb0/--clr-syntax2 in dark+light, preserving precedence over SGR; bold/emphasis text_emph, links dir_link, italic/underline dim, body primary unchanged; host README Man palette docs + tests135 distinct heading blue ink counts dark/light primary/emph/heading/dim/link/red + no-uniform-bold/link geometry, 088 unchanged; logic-go Man untouched; lead gates: focused 135/088 x2 PASS, full host check 86/86 PASS jobs4 77.3s unit 101/0; residual color-only italic/underline dim and no mdoc role-specific Electron colors)
038 Man styled spans.
Priority: p1
Area: Man viewer / host palette rendering
Verified against: main `782c9d443` (2026-12-24; 038 merged `42936c7d2`; host
`host_man_span_color` and `tests/135-man-style.sh` present; 069 merged `ccb8c9c89`
worker only)
Touches: `host-wayland/{host_render.c,host_internal.h if a named
palette color is added,README.md,tests/135-man-style.sh,tests/088-man.sh if
heading color assertions exist}`; `logic-go/man.go`/`man_style_test.go`
only if heading style classification needs correction. No service protocol,
processes, launcher, or bench changes.
Conflicts: **Hard deps:** none (038 merged; 069 merged `ccb8c9c89`).
**Hard file conflicts:** none with merged **099** (`14e3bfa26`) (top sort keys/processes
commands/input vs 101 host_render Man draw/palette + man.go; tests131/132 vs
135/088 disjoint; README doc-only) or active **111** (logic-go restore/service/
socket vs `man.go`/`man_style_test.go`; docs/test numbering only). Queued
**098** is now logic-go service slice only (no host_render overlap).
**Split required (not hard)** where `host_render.c`/`host_internal.h` overlap
other queued cards in different sections: **104/105/107/110/116/117/118/119**
own hint/VC/status/Assist/Dir/pane-chrome/key or scroll areas; 101 owns Man
heading draw/palette functions — assign named function/hunk ownership or
serialize. **Doc-only coordination:** README/Man docs, test numbering/PPM
baselines; lead integrates docs. **Parallel-safe with:** merged **099** (`14e3bfa26`),
active **111**, queued **114** (samples/tests096/142 docs only), **115**
(host_commands/input/tests symbol keymap; disjoint production from
host_render/man.go; tests135/088 vs 141/136/099 disjoint). Preserve Man
read-only/async/caps/redaction/plain-line/link-hit geometry contracts; do not
edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Owner feedback: native Man pages are missing the syntax color Electron Bred
uses for headings. Match Trich's Man heading color: blue (`--clr-nb0`, which is
the same Solarized blue as `--clr-syntax2`, `#268bd2`), while keeping bold
emphasis on `--clr-emph`, links violet, italic/underline dim, and body text
primary.

## Current state (verified on main `782c9d443`)

- Electron Bred `css/manpage.css` sets both heading levels
  `.manpage-w .man-h1` and `.manpage-w .man-h2` to `color: var(--clr-nb0)`.
  In `css/bred.css`, `--clr-nb0: var(--solarized-blue)` (`#268bd2`) and
  `--clr-syntax2: var(--solarized-blue)`; `.man-bold` and `.man-tag-t` use
  `--clr-emph`; `.man-r-pa/li/dv/in` use `--clr-syntax1`, `.man-r-ev/va`
  `--clr-syntax3`, `.man-r-ft/vt` `--clr-syntax2`.
- Native 038's `logic-go/man.go` emits `style:"heading"` spans for section
  headings and `style:"bold"`/`italic`/`underline`/`link` spans for inline
  styles. Host `host_render.c` `host_man_span_color()` currently maps
  `style == "heading"` to `pal->text_emph` (dark-theme cream `#fdf6e3` /
  light-theme dark `#002b36`), the same color as bold/emphasis, and the header
  comment says "headings and bold/emphasis use the theme emphasis color".
- `tests/135-man-style.sh` currently checks only that heading/emphasis ink
  uses `pal.emph` (combined heading+bold), so the missing blue heading color
  is not detected. `README.md` Man style section documents headings as
  `pal->text_emph`.

## Requirements

- Render Man `style:"heading"` spans in Trich's heading/syntax blue matching
  `--clr-nb0`/`--clr-syntax2` (`#268bd2` Solarized blue) in both dark and
  light themes. Prefer using the existing `pal->syntax[SYN_TYPE]` blue or add
  an explicit named palette field mapped to the same `--clr-nb0` blue (nonzero/
  unchanged values for other uses); do not invent a new theme hue. Keep
  `bold`/emphasis on `pal->text_emph`, links on `pal->dir_link`,
  italic/underline on `pal->text_dim`, and SGR color overrides mapped as now
  (if an SGR color is present on a heading, follow existing precedence or
  document the deliberate rule).
- Confirm heading detection still covers Man section headings (`manHeadingTitle`,
  `man_style_test.go`/`man-check.mjs`); do not change plain lines, link ranges,
  link hit-testing/geometry, async/caps/redaction, or heading/section list
  semantics. If mdoc role spans are in scope, preserve existing mappings and
  document any remaining Electron role-color residual separately.
- Update `README.md` Man style section and `tests/135-man-style.sh` (and any
  088-man assertions) to distinguish heading blue pixels from bold emphasis
  cream/dark pixels (heading ink count present, blue pixel count nonzero and
  distinct from emph/body; no all-bold/heading-emph regression), dark+light
  PPM, and keep existing link/italic/SGR/redaction checks green.

## Acceptance

- `tests/135-man-style.sh` passes twice (dark+light PPM/heading-blue +
  existing link/SGR checks); affected Man tests (`088-man.sh` if touched) and
  `make -C host-wayland check` pass; logic-go Man checks stay green
  if touched.
- Report branch, commit, exact PPM/log/test results, heading color source, and
  any remaining role-color/italic-face residual.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-101"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-101-man-heading-blue "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
