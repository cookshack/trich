# M1-T2 — Direct Wayland host backend

Status: done
Owner: agent

## Goal

Build the minimal direct-Wayland native host backend in C under
`host-wayland/` (new directory; leave `host/` as the
M0-T3 X11/debug spike). It must open a frameless Wayland window under headless
Weston in the container, render real shaped text via system fonts, read key
input via xkbcommon, present a `wl_shm` frame, and report startup stage timings.

Read `VISION.md`, `AGENTS.md`, `DECISIONS.md` (D13), `host/FINDINGS.md`, and
`bench/PROPOSED-BUDGETS.md` first.

## Deliverables (all under `host-wayland/`)

- `Makefile` using system `pkg-config` (`wayland-client`, `xkbcommon`,
  `fontconfig`, `freetype2`, `harfbuzz`, `wayland-cursor` if used) and
  `wayland-scanner` with `/usr/share/wayland-protocols/stable/xdg-shell/xdg-shell.xml`.
  Generate protocol sources into the build dir; do not vendor generated code.
- A small C host executable (`trich-host` or similar) that:
  - connects to Wayland, binds `wl_compositor`, `wl_shm`, `xdg_wm_base`,
    `wl_seat`, `wl_output`;
  - creates a frameless `xdg_toplevel` (app_id/title `trich`); handles
    configure/close/maximize/minimize/resize and frameless drag/move via
    `xdg_toplevel.move` using the pointer press serial; draws simple custom
    top-bar controls if practical;
  - allocates double-buffered `wl_shm` BGRA buffers, attaches/damages/commits,
    handles `wl_buffer.release` and frame callbacks, handles configure size
    (including 0x0 preferred size) and resize;
  - tracks `wl_output` scale/enter/leave for integer multi-DPI (buffer scale);
  - renders text using fontconfig + FreeType + HarfBuzz (reuse/adapt the M0-T3
    shaping/draw logic; `--text` option, default `Trich native host — shaping ok 0123`);
  - keyboard via `wl_keyboard.keymap` fd + xkbcommon (state, modifiers, compose/
    dead keys; basic client-side key repeat acceptable), pointer enter/motion/
    button/wheel, and basic `wl_touch` events (for travel laptop later);
  - exposes a minimal Wayland clipboard/primary path (wl_data_device/
    wl_data_source) or, if headless testing prevents full transfer verification,
    implement the non-blocking device setup and document exactly what remains to
    verify on the host; preserve the "publish PRIMARY only while focused" rule;
  - supports `--exit-after-ready` (deterministic first-frame benchmark) and
    stage timing lines on stderr: libs/display connect, fontconfig, freetype,
    shape, buffer/surface, window map/configure, first present, ready;
  - `--ppm PATH` optional surface dump for pixel verification.
- `test-headless.sh` (or `make check`) that starts
  `weston --backend=headless-backend.so --socket=... --use-pixman --no-config`
  in a private `$XDG_RUNTIME_DIR`, runs the host with `WAYLAND_DISPLAY`, verifies
  exit 0 + stage output/ink pixels, kills weston, and cleans up.
- `README.md` or `FINDINGS.md` with build/run commands, headless Weston test,
  measured stage timings, and explicit notes on what still needs real-display
  verification (mixed-DPI on h, host startup, frameless controls, clipboard/
  primary, touch).

## Constraints

- Small C code; no SDL3, no new package manager, no GL/EGL dependency.
- Only edit `host-wayland/`. Do not modify `host/`,
  `oracle/`, `contracts/`, `scenarios/`, `LEDGER.md`, `STATUS.md`, or
  `DECISIONS.md`; report evidence to the lead.
- Keep build fast (target < 2 s) and headless test light; do not leave
  weston/child processes running.
- No secrets/paths in dumped outputs beyond temp fixtures.

## Acceptance

`make` builds cleanly in the container; `make check`/`test-headless.sh` passes
under headless Weston; output shows shaped text ink pixels and startup stage
timings; report commit hash, commands, timings, and remaining host-verification
items.
