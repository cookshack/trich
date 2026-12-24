# M0-T3 host spike — findings

Small disposable C spike for `host/`. Scope: window/input, software
surface, fontconfig -> FreeType -> HarfBuzz shaped text, staged startup timings.
Not the final editor architecture.

## Files

- `host/host.c` — spike host (X11 window or `--headless` dummy surface)
- `host/Makefile` — build with system pkg-config libs
- `host/FINDINGS.md` — this note

## Environment inspected (Debian 12 bookworm container, 2026-12-19)

- Compilers/tools: `gcc` 12.2.0, `make` 4.3, `pkg-config`. No `zig`, no `clang`.
- Present dev packages (pkg-config): `x11` 1.8.4, `xcb` 1.15, `wayland-client`
  1.21.0, `wayland-egl` 18.1.0, `fontconfig` 2.14.1, `freetype2` (2.12.1
  headers / pkg-config reports 24.3.18), `xkbcommon` 1.5.0, `xkbcommon-x11`
  1.5.0, `xcb-xkb`, `cairo-xcb`.
- Missing pkg-config/dev packages:
  - `harfbuzz`: runtime `/usr/lib/x86_64-linux-gnu/libharfbuzz.so.0` (6.0.0) is
    installed, but headers/pkg-config (`libharfbuzz-dev`) are not. Makefile
    falls back to the stable public HarfBuzz C ABI declarations in `host.c`
    and links the runtime `.so.0` directly. Installing `libharfbuzz-dev`
    switches the Makefile to normal `<hb.h>`/`<hb-ft.h>` and `pkg-config`.
  - `sdl3` / `sdl2`: absent (no SDL headers/libs/pkg-config).
  - `wayland-protocols`: absent (`/usr/share/wayland-protocols` does not
    exist); no `xdg-shell` protocol XML.
  - `gl`, `egl`: no pkg-config dev; not needed for the software surface path.
  - No X server or Wayland compositor in this container: `DISPLAY` and
    `WAYLAND_DISPLAY` unset, no `/tmp/.X11-unix`, no `Xvfb`/`Xorg`/`weston`.
  - Fonts present: 95 fontconfig entries (e.g. DejaVu Sans Mono at
    `/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf`).
- `xkb` data (`/usr/share/X11/xkb`) present; `fontconfig` and FreeType are
  Debian runtime/dev packages.

## Build

```sh
cd host
make            # produces ./host-spike (single C file + system libs)
make clean
```

Build cost: ~0.28 s wall (user ~0.22 s, sys ~0.03 s), `-O2 -g`, one `cc`
invocation, binary 69,808 bytes, no warnings with `-Wall -Wextra`. First run
after cache clear was 1.67 s in this container.

Link line uses `pkg-config --cflags --libs x11 fontconfig freetype2` plus
`-lm` and the HarfBuzz runtime path fallback; `ldd` shows libX11, fontconfig,
freetype, harfbuzz, libm, libc and their normal transitive deps. No crate
graph, no package manager, no vendored deps.

## Run

```sh
cd host

# Headless benchmark path (no display needed): shape + draw dummy surface,
# first frame, exit after ready.
./host-spike --headless --exit-after-ready

# Headless key-path demo (simulates one key event 'q') + dump surface PPM.
./host-spike --headless --ppm /tmp/host-spike.ppm

# Real X11 window (requires DISPLAY / X server or XWayland on the host):
./host-spike                 # waits for a key press, logs it, exits
./host-spike --exit-after-ready  # benchmark: map, present first frame, exit
```

Useful options: `--text STRING`, `--font FAMILY`, `--size PX`,
`--width N --height N`, `--headless`, `--exit-after-ready`, `--ppm PATH`.

Behavior:

- Text default is `Trich native host — shaping ok 0123` (UTF-8 em dash), which
  resolves 34 glyphs with HarfBuzz against DejaVu Sans Mono at 16 px and draws
  `ink_pixels=1427`, bbox `25,93..350,107` on an 800x200 BGRA surface.
- `--headless` creates a dummy software surface, runs the same fontconfig +
  FreeType + HarfBuzz + draw path, reports `window=headless(dummy surface)`,
  and either exits after ready or simulates a key event (`q`) through the key
  handler. It is the reproducible path in this container.
- X11 path: `XOpenDisplay(NULL)` -> `XCreateWindow` (800x200) ->
  `XSetWMProtocols(WM_DELETE_WINDOW)` -> `XMapRaised` -> wait `MapNotify` ->
  `XCreateImage` over the BGRA surface (direct BGRX path for 24/32-bit TrueColor,
  slow `XPutPixel` fallback for other visuals) -> `XPutImage` + `XSync` ->
  first frame mark. Interactive mode waits for `KeyPress`, logs keycode,
  keysym name and `XLookupString` text, then exits; `Expose` repaints;
  `WM_DELETE_WINDOW`/`DestroyNotify` exit. If no display is reachable it prints
  `XOpenDisplay failed ... Use --headless` and exits 2 after the shape/draw
  stages.
- X11 window path compiles cleanly but could not be mapped in this container
  (no display server / Xvfb). Verified here: headless full path, X11 failure
  path, and all X11 code compiles with `-Wall -Wextra`.
- Key input uses Xlib `XLookupString` for the spike; `libxkbcommon` +
  `libxkbcommon-x11` are installed for proper keymap handling later.

## Startup measurements

Measured in this container, 2026-12-19, after one warm-up, 12 runs of
`./host-spike --headless --exit-after-ready`, wall time from Python
`subprocess.run` around exec→exit (includes ~2 ms fork/exec/wait overhead;
internal stage marks are `CLOCK_MONOTONIC` from `main()` entry; dynamic loader
runs before main and is ~0.1 ms per `LD_DEBUG=statistics`, ~321k cycles).

| Metric | min | median | max |
| --- | ---: | ---: | ---: |
| exec → exit (shell/Python wall) | 11.48 ms | 12.54 ms | 14.53 ms |
| main → ready (first present marked) | 9.49 ms | 10.37 ms | 11.91 ms |
| fontconfig init + match | 8.76 ms | 9.65 ms | 11.07 ms |
| FreeType init + face + pixel size | 0.078 ms | 0.101 ms | 0.121 ms |
| HarfBuzz shape (34 glyphs) | 0.103 ms | 0.123 ms | 0.181 ms |
| draw (clear 800x200 + 34 glyphs) | 0.442 ms | 0.477 ms | 0.594 ms |
| surface alloc | 0.010 ms | ~0.01 ms | — |
| window open (headless) | 0.004 ms | ~0.004 ms | — |
| first present (headless) | 0.001 ms | ~0.001 ms | — |

Representative output:

```
stage libs_loaded ms=0.001 delta=0.001
stage fontconfig ms=9.375 delta=9.373
info font_file=/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf
stage freetype ms=9.465 delta=0.090
info text="Trich native host — shaping ok 0123" size_px=16 glyphs=34 advance_px=327.78 hb_scale=1024
stage shape ms=9.572 delta=0.107
stage surface ms=9.582 delta=0.010
info surface=800x200 ink_pixels=1427 ink_bbox=25,93..350,107
stage draw ms=9.994 delta=0.413
info window=headless(dummy surface)
stage window_open ms=9.998 delta=0.004
stage first_present ms=9.999 delta=0.001
stage ready ms=10.000 delta=0.001
stage exit ms=10.066 delta=0.066
```

Observations:

- **fontconfig init/font DB load dominates** at ~9.5 ms (~93% of main→ready).
  FreeType, HarfBuzz shaping and drawing together are ~0.7 ms. First frame is
  already low tens of ms in this spike, and trimming fontconfig (cached match /
  font path / template warm start) is the obvious later lever; not optimized
  here per spike constraints.
- Headless dummy surface has ~no window/present cost; real X11 `window_open`
  (XOpenDisplay + map/MapNotify) and `first_present` (`XPutImage` + `XSync`)
  were not measurable in this container because no X server is available.
  They must be measured on the host machine with `DISPLAY` set before setting
  M1 budgets.
- `--ppm` dump is extra (~3-5 ms) and is marked separately as `ppm_dump`, not
  part of `draw`/`ready`.

## Stack choice / Q3 recommendation

- **Language: C** (gcc 12, single file, ~0.3 s build, 70 KB binary). Zig is
  not installed; C is already present with all needed system dev packages.
- **Window: direct X11** for the M1 host spike. SDL3 dev is absent in this
  container; direct X11 links with system `libX11` (available) and works on
  Debian/XWayland without GL/EGL. Wayland dev (`wayland-client`,
  `wayland-egl`) is installed but `wayland-protocols`/`xdg-shell` is missing
  and no Wayland compositor is present to test; software buffer presentation
  would also need `wl_shm` + xdg-shell boilerplate. Keep X11 first, add a
  Wayland backend later only if real host dogfooding needs native Wayland.
- **Text: fontconfig + FreeType + HarfBuzz** with a software BGRA surface and
  XImage/XPutImage. This path works end-to-end headless here and is the right
  base for deterministic frame grids/traces. Add `libharfbuzz-dev` to the
  Debian prerequisite list so the build uses official headers, and keep the
  runtime-ABI fallback only as a container convenience.
- **Missing-package list for host dev setup**: `libharfbuzz-dev` (headers),
  `libsdl3-dev` only if SDL3 is ever chosen, `wayland-protocols` only if
  direct Wayland is chosen, `xvfb` (or a running X display) for headless CI
  verification of the real window path. No installs were performed here.

## Blockers / limits

- Real X11 window mapping, real X11 key delivery, and `window_open` /
  `first_present` timings are unverified in this container (no X server,
  `DISPLAY` unset, no `Xvfb`). Run `./host-spike --exit-after-ready` and
  `./host-spike` on a machine with `DISPLAY` (or install `xvfb` for CI) to
  finish that acceptance item.
- HarfBuzz dev headers are missing; the spike links runtime
  `libharfbuzz.so.0` with local ABI declarations. Install `libharfbuzz-dev`
  for a normal headers build.
- Lead should record Q3 in `DECISIONS.md` (not edited here per scope):
  recommend C + direct X11 + fontconfig/FreeType/HarfBuzz for the M1 host,
  keeping Wayland/SDL3 out until measured need.

## Q3 decision update (2026-12-19)

Owner confirmed daily laptops are Ubuntu 26.04 GNOME Wayland (h mixed-DPI
eDP-1 scale 2 + HDMI scale 1, no IME/CJK, frameless window, clipboard+primary
used). The spike's direct-X11 recommendation was shaped by container package
availability and is superseded: **final Q3 is C + direct Wayland** (xdg-shell,
wl_shm, wl_seat+xkbcommon, wl_data_device clipboard/primary, wl_output scaling,
wl_touch) + system fontconfig/FreeType/HarfBuzz + own frameless chrome (D13).
Keep this X11 spike as debug/auxiliary fallback. Dev container needs
`libharfbuzz-dev`, `wayland-protocols`, `weston`; these are now installed by
`docker/opencode/Dockerfile` (rebuild on next launch via `bin/oc-ensure`). Verify
real Wayland window/present, mixed-DPI, frameless move/resize/controls,
clipboard/primary, touch on g, and startup on h.
