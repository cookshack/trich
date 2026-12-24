# M7-T12 — Host light/dark theme (Solarized light) + runtime toggle

Status: done
Owner: agent

## Goal

Owner suggestion: light mode. Native host renderer currently hardcodes dark
colors (`0x1e1e1e` background etc.) in `wayland-host.c`. Add an Electron-Bred
faithful dark/light palette with runtime toggle and flag while preserving the
existing default dark output/PPM tests and canonical v0 contracts.

## File ownership

Edit only `host-wayland/{wayland-host.c,test-headless.sh,README.md}`
and append Evidence to this card only. Host-wayland files are serialized in order M7-T14 -> M7-T10 -> M7-T12 -> M7-T13; do NOT start until lead confirms host branch free. Do NOT edit bin/
logic-go/m5/root docs/LEDGER/STATUS/PROTOCOL; lead integrates.

## Requirements

- Introduce a host color palette struct/table replacing hardcoded renderer RGB
  values (background, top bar, status, pane/tab fills, borders/dividers, text
  primary/dim, cursor, Dir selected row, Code selected row, diff add/delete/
  replace backgrounds, host prompt/overlay backgrounds/borders, attention/
  session picker selection, etc.). Dark values must preserve current colors so
  existing PPM/ink tests and screenshots remain byte/pixel equivalent by default.
- Light theme palette derived from Electron Solarized light references
  (`js/theme-solarized-light.mjs`, `js/theme-solarized.js`, `css/bred.css`):
  background/base3 `#fdf6e3`, fill/base2 `#eee8d5`, primary text/base01
  `#586e75`, dim/base00 `#657b83`, emph/base03 `#002b36`, solarized accent
  colors for cursor/selection/diff; ensure readable contrast for tabs/status/
  prompts/overlays and no dark leftover bars/panels. Provide matching dark
  palette (existing dark values or Electron dark equivalents; keep existing
  render output default identical).
- Selection/input: register first-class commands **`light mode`** and **`dark
  mode`** (exact Electron Bred command names from `js/welcome.mjs`; add
  `toggle theme` optional) in the M7-T14 host command registry so the owner can
  run `A-x light mode` / `A-x dark mode` exactly like Electron. Also support
  `--theme dark|light` (default dark) host flag and script command
  `theme dark|light|toggle`; a direct key alias (e.g. `C-x t`) is optional, not
  required, and must not collide with existing bindings. Additive logs
  `info host_theme theme=... source=...` (`source=command|flag|key|script`),
  status includes theme name without breaking existing status fields/regexes
  (append or additive). Theme toggle redraws immediately and reuses buffers;
  per-session only (no persistence required; document). `--theme light` works
  in both service and core modes and with zoom/prompt/overlays/panes. Never
  affects service context state, canonical `.state`/`.frame`/`.trace` or
  Dir/Code metadata.
- Headless tests under private headless Weston: default dark unchanged PPM
  probe (background pixel expected), `--theme light` renders light bg/light
  top bar/status/text with distinct PPM pixels (not dark bg) in core and
  service modes, `A-x` then `light mode`/`dark mode` commands (and script
  toggle) change/revert PPM, command prompt lists/selects these commands,
  light theme with focused Dir row/Code diff/host prompt/overlay/panes/split
  has sensible non-dark fills and readable ink, existing tests PASS. Additive
  `host_theme`/`host_command` log checks, token non-leak. Update README
  flag/command/theme docs.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
PASS twice; `./m5/workflow-host.sh` PASS; full 36-stage
`make -C logic-go test` PASS. Report branch/commits, commands/
results, palette table, keys/flags/script, files changed, limitations.

## Evidence (M7-T12)

- Branch `agent/trich-m7t12`; implementation commit `9612e9d5a` (`M7-T12: host
  light/dark Solarized theme palette, flag/commands/script/tests`); this
  Evidence append is the following commit on the same branch. Worktree:
  `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t12`.
- Files changed: `host-wayland/wayland-host.c`,
  `host-wayland/test-headless.sh`,
  `host-wayland/README.md`, and this card (Evidence only). No
  Electron/Rust/Go/service-client/bin/m5/root docs/LEDGER/STATUS/PROTOCOL or
  other cards touched.
- Palette: `HostPalette`/`HostColor` table `host_palettes[2]` replaces all
  hardcoded renderer RGB. Dark preserves the pre-theme bytes exactly (verified
  old vs new binary: legacy core PPM and open-edit-save scenario PPM
  byte-identical; canonical state/frame/trace identical). Fields
  (dark / light):

| Field | Dark | Light |
| --- | --- | --- |
| background | `#1e1e1e` | `#fdf6e3` base3 |
| top_bar_bg / status_bg | `#282828` | `#eee8d5` base2 |
| top_bar_border / status_border | `#3a3a3a` | `#93a1a1` base1 |
| prompt_bg / prompt_border | `#282828` / `#3a3a3a` | `#e8ead8` cyanVeryLight / `#268bd2` blue |
| pane_divider | `#443a3a` | `#93a1a1` base1 |
| tab_bg / tab_bg_focused | `#2c2828` / `#423836` | `#eee8d5` base2 / `#cbe1df` blueLight |
| pane_focus_border | `#c09070` | `#268bd2` blue |
| text_primary / text_dim / text_emph | `#e6e6e6` / `#d8d8d8` / `#f0f0f0` | `#586e75` base01 / `#657b83` base00 / `#002b36` base03 |
| tab_text | `#c0c0c0` | `#657b83` base00 |
| cursor | `#e6b060` | `#268bd2` blue |
| dir_selected_bg / code_selected_bg | `#384656` / `#58452c` | `#cbe1df` blueLight / `#cbe1df` blueLight |
| diff_add_bg / diff_del_bg / diff_replace_bg | `#1e1e1e` (bg) / `#1e1e1e` (bg) / `#1e1e1e` (bg) | `#cedbcb` cyanLight / `#f3bbad` redLight / `#efe0b6` yellow 20% on base3 |
| overlay_bg / overlay_border / overlay_selected_bg | `#322622` / `#806050` / `#58452c` | `#eee8d5` base2 / `#268bd2` blue / `#cbe1df` blueLight |
| top_bar_close / top_bar_control | `#e07060` / `#c0c0c0` | `#dc322f` red / `#586e75` base01 |

- Input/logs: `--theme dark|light` flag default dark (invalid rejected); commands
  `light mode`, `dark mode`, `toggle theme` in the M7-T14 table (HOST_CTX_BOTH,
  A-x prompt/direct/script `command run`, no key alias); script `theme
  dark|light|toggle`; additive `info host_theme theme=... source=flag|command|script`
  (key reserved) on init/change; `host_status` keeps its quoted `text="..."`
  unchanged and appends `theme=<name>`; standard `host_command`/
  `host_prompt_result` logs. Theme switching is per host window/session,
  redraws immediately reusing buffers, sends no service request/event and does
  not bump seq or alter canonical v0 contracts/Dir/Code metadata.
- Light UI: focused Dir row, Code selected row, Code `diff-add`/`diff-del` row
  fills, host prompt status fill+blue border, execute overlay fill/blue
  border/selected row, split pane divider/focus border/focused tab, zoom and
  cursor all use light palette values with base01/base00/base03 ink; no dark
  bar/panel/background leftovers. Dark diff fills equal background to preserve
  byte-identical default output.
- Headless M7-T12 section added (all prior sections preserved): default dark
  background/top-bar/status PPM probes; `--theme light` core+service PPM probes
  and readable ink/no dark leftovers; core A-x `light mode`/`dark mode` PPM
  equality to `--theme light`/default dark; service command list/filter/
  select/submit for the three theme commands; script `theme dark|toggle` and
  A-x `dark mode`/`light mode`/`toggle theme` PPM toggle/revert/equality and
  host_theme/host_command/host_status theme= logs; no service request/seq bump;
  per-session default dark on a new host after a light script; light Dir
  selected/Code diff/Code selected/prompt/overlay/split/divider/tab/zoom PPM
  probes; light scenario canonical state/frame/trace identical to dark;
  capability-token non-leak in logs/workspace/contracts.
- Verification in worktree (final tree):
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
    -> `test: ALL PASS` twice, including `test: PASS M7-T12 host light/dark
    theme palette/flag/commands/script/PPM/contracts/token under Weston`.
  - `./m5/workflow-host.sh` -> `m5-workflow: PASS all M5 combined
    headless Weston workflow phases` (phase1/phase2/phase3 PASS).
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 36/36 stages (final stage `[36/36] M7-T15 service large-file
    foundation checks` PASS).
- Limitations: no theme persistence (per-session only, as required); no direct
  key alias (command-only per lead preference; `C-x t` left free); rendered
  bottom status text pixels are unchanged for default-dark byte-equivalence, so
  the theme name is exposed additively on the `host_status` log field rather
  than inserted into the quoted status text; `diff-replace` palette entry is
  wired for future patch kinds but current service fixtures emit `diff-add`/
  `diff-del`; `--theme` affects renderer only and never service context.
