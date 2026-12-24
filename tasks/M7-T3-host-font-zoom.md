# M7-T3 — Host C-= / C-- font zoom like Electron Bred

Status: done
Owner: agent

## Goal

Owner finds native host text too small. Add Electron Bred-compatible `C-=` /
`C-+` zoom-in and `C--` zoom-out font-size controls (+/-1 px per step, default
16 px) with correct re-layout/rendering in the direct Wayland host.

## File ownership

Edit only `host-wayland/wayland-host.c` and
`host-wayland/test-headless.sh`; append Evidence to this card only.
Do not edit logic-go/README/LEDGER/STATUS/PROTOCOL/other files; lead integrates.

## Requirements

- Parse `C-=`/`C-+` and `C--` key tokens in the Wayland key handler (currently
  `format_ctrl_token` drops punctuation chords); zoom +/-1 px like Electron
  `incrFont`, clamped to host `--size` bounds (6..128), works in service and
  core modes (and prompt-active if Electron global binding does; document).
- Rebuild FreeType/HarfBuzz font metrics on change, recompute cell width/line
  height/layout, sync service resize if cols/rows change, preserve buffer point/
  view/scroll, redraw, and log a deterministic additive `host_zoom` line. Keep
  pointer hit-testing/status/prompt rendering consistent with new metrics.
- Add headless Weston coverage (via script/keys) proving C-= / C-+ increase,
  C-- decrease, bounds clamp, PPM/layout change and revert, no crash, existing
  host tests PASS. Do not change canonical `.state/.frame` contracts.

## Evidence (M7-T3)

Branch `agent/trich-m7-host`, implementation commit (M7-T3).

- `wayland-host.c`: `format_ctrl_token` now emits `C-=` for `equal`, `C-+` for `plus`/`KP_Add`, and `C--` for `minus`/`underscore`/`KP_Subtract` alongside existing `C-/`, `C-space`, `C-@`, and letter chords. `host_zoom_key` handles `C-=`/`C-+` = +1 px and `C--`/`C-_` = -1 px (matching Electron `incrFont`), and is intercepted in `host_apply_key_seq` for both service and core modes before host/service prompt key handling so zoom is global while a prompt is active; standalone/core prompt behavior otherwise unchanged.
- Zoom path: `host_zoom_by` clamps to `HOST_FONT_MIN_PX` 6 .. `HOST_FONT_MAX_PX` 128, rebuilds FreeType pixel size and recreates HarfBuzz `hb_font` (destroys old font before `FT_Set_Pixel_Sizes`, then `hb_ft_font_create`), recomputes `cell_w`/`line_h`/`ascent_px`/advance, calls `layout_sync` (updates margins/content/status/cols/rows, sends semantic service resize or core slice resize), syncs the service resize response in service mode, preserves point/view scroll via `update_scroll`, and marks redraw. Pointer hit-testing already reads the updated `cell_w`/`line_h`/`margin_px`/`content_top`/`status_top` metrics. Additive deterministic log: `info host_zoom size_px=<n> offset=<in|out> delta=<d> clamped=<0|1> cell=<...> line_h=<n> ascent_px=<n> cols=<n> rows=<n> status_top=<n>`.
- `--send-key SEQ` is now repeatable and accepted in core mode (processed after configure/buffer alloc/layout before first present) as well as service mode, enabling deterministic core-mode key sequence coverage; usage text updated. Existing service `--send-key`/`--send-text`/`--send-point`/`--send-quit` behavior preserved.
- `test-headless.sh` M7-T3 section: service script `open-file`, `C-=` 16->17, `C-+` 17->18, `C--` back to 16 with PPM equality vs baseline, `C-x C-f` prompt-active zoom in/out leaves host open-file prompt active and Escape cancels, 12x `C--` clamps at 6 with `clamped=1` and identical PPM; second service run `--size 126` proves 127, 128, clamped 128 with changed then identical PPM; asserts service resize event, metric cell/line_h changes, prompt/status, PPM ink, token non-leak, clean service quit. Core-mode runs verify `C-= C-+ C-- C--` 17/18/17/16 and exact PPM revert to baseline, plus `--size 6` lower clamp and `--size 128` upper clamp (`clamped=1`) with PPM ink.
- Verification in worktree with `PATH=/home/matt/tools/m2/go/bin:$PATH`:
  - `make -C host-wayland check` -> `test: PASS M7-T3 ...` and `test: ALL PASS` (run twice).
  - `./m5/workflow-host.sh` -> PASS.
  - `make -C logic-go test` -> 32/32 stages PASS.
- Limitations: headless Weston exposes no `wl_seat`, so physical keydown symbol -> `format_ctrl_token` is compiled and exercised via the same semantic `C-=`/`C-+`/`C--` token path in scripts/core `--send-key`; real keyboard punctuation chords remain an interactive seat check. Font zoom does not persist across host restarts (no `Opt` file in the direct host; `--size` still sets initial px).
