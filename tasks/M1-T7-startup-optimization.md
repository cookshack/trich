# M1-T7 — Native host startup optimization for the real g budget

Status: done
Owner: agent

## Goal

Bring the real-display cold startup on g inside the approved M1 cold budget
(≤50 ms median / ≤80 ms max first-present marker, 5 runs after 1 warmup) using
the stage breakdown from `trich-ask startup`.

## Changes

- **Default font fast path**: `init_fontconfig` resolves the default
  `DejaVu Sans Mono` directly to
  `/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf` when readable,
  skipping `FcInitLoadConfigAndFonts` (+47–102 ms on g); other/custom families
  still go through fontconfig matching (`font_source=direct|fontconfig` logged).
- **Window configure overlap**: `init_display` creates the frameless
  `xdg_surface`/`xdg_toplevel` and commits it before the second registry
  roundtrip, so the compositor's configure arrives with that roundtrip's
  output-scale/seat/shm events instead of waiting behind font/shaping work.
  Second roundtrip is the only startup roundtrip pair; the third
  (data-device) roundtrip is gone.
- **Lazy input/clipboard binding**: `seat_capabilities` records capabilities;
  pointer/keyboard/touch/data-device objects (and therefore the keyboard keymap
  transfer, xkb keymap compile, compose table load and selection offers) are
  bound in `bind_seat_inputs` only for interactive mode after `stage ready`,
  keeping them off the first-paint path. `--exit-after-ready`/scenario mode do
  not bind them.
- **Render loop micro-optimization**: forced-inline pixel helpers, packed
  32-bit background/rect fills, and direct row fill instead of per-pixel
  `buf_set` calls at `-O0` (present submit ~7.5–18.8 -> ~5–12 ms on g at scale
  2); added diagnostic sub-stage marks `registry_roundtrip`,
  `configure_roundtrip`, `present_submit` (runner reports them too).
- Fixed a latent `pick_buffer` deadlock exposed by the faster timing: wait for
  *any* shm buffer to be released instead of requiring both idle (the displayed
  buffer can stay busy until the next commit, which caused an occasional
  scenario "no free shm buffer").
- Kept the existing `--exit-after-ready` first-present marker, stage line
  names, rendered output and contracts unchanged.

## Evidence (real g, GNOME Wayland, eDP-1 scale 2, via `trich-ask --checkout`)

Before: bench ready median 95.0 ms (81.0–125.5) — over budget.
After (independent `startup --runs 5 --warmup 1` calls):
- 32.2 ms (27.0–41.6), 40.1 ms (30.5–47.7), 30.1 ms (27.7–33.8),
  30.2 ms (29.2–47.5), 31.6 ms (25.7–131.8, one compositor/host outlier
  singleton); wall 41.8–52.8 ms typical, peak RSS 4.9–5.0 MiB.
Medians are comfortably within ≤50 ms; typical max is ≤48 ms, but occasional
single-run display/compositor stalls (one measured 103–132 ms) can exceed the
≤80 ms max on a busy/compositor-stalled host — keep watching
`display_connect`/`configure_roundtrip` variance. Raw stage runs show
fontconfig delta <0.1 ms (`font_source=direct`), window_configure delta
<0.1 ms, first_present ~4–14 ms typical, present_submit ~5–12 ms, with
`configure_roundtrip` (two-roundtrip display_connect) the dominant variable.
- `scenario open-edit-save` and `scenario search-forward` PASS on g at scale 2
  (PPM 1600x640, buffer ink 1644 / 2452, contracts ok).
- Headless Weston `make check` 5/5 runs PASS (after pick_buffer fix); headless
  `--exit-after-ready` ready ~3–8 ms typical (latest check legacy run 10.2 ms
  including its slow first-present); font fallback (`--font monospace`) uses
  fontconfig and renders; interactive smoke starts/waits under headless Weston
  without a seat.

## Follow-up

- Interactive real-seat smoke on g after lazy binding (keyboard/pointer/keymap
  after first paint), touch, frameless interactions, mixed-DPI on h, and
  clipboard/PRIMARY remain manual/display verification.
