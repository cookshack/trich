# 187 — Wave emoji in all places Bred uses it

Status: implemented 2026-12-27 on branch `agent/trich-wave-emoji-all` in
worktree `trich`: after the Code busy strip change (185), owner asked to use
the real 🌊 wave emoji in every Bred place, e.g. the scib busy indicator.
Replaced the remaining procedural wave drawing and added the Bred switch-list
busy icon:
- shell/compile (scib/compile) output footer busy icon draws U+1F30A through
  the text renderer + emoji/symbol fallback (Bred `🌊 BUSY`); geometry reserves
  2 cells for the emoji icon, keeping `footer_icon=wave` log semantics;
- Buffers / Switch to Buffer list shows 🌊 in the icon slot for running
  shell/compile output rows (Bred switch-list shell busy icon);
- VC/Git viewer footer shows `🌊 BUSY` while an async request is in flight;
- Code main/subagent busy status strips already show 🌊 via
  `host_code_draw_status_row` (204/185).
Priority: p1
Area: host busy indicators / emoji rendering / output footer / Buffers list / VC
Verified against: main `755182a` (2026-12-27)
Touches: `host-wayland/{host_render.c,host_special_views.c,host_vc.c,host_internal.h,README.md,TEST-COVERAGE.md}`.

## Verification

- `make -C host-wayland -j4` PASS
- `tests/187-output-footer-modeline.sh` PASS (minimal container fonts and
  with local Noto Color Emoji via `FONTCONFIG_FILE`; PPM visual check showed
  colored 🌊 BUSY in the shell output footer)
- `tests/138-vc.sh` PASS (loading state + full VC suite)
- `tests/095-buffers-modehelp.sh` PASS
- `tests/204-code-busy-wave.sh` PASS
- `host-unit-tests` 3747 checks / 0 failures
- Visual PPM check: shell output footer shows colored 🌊 BUSY; Buffers list
  shows colored 🌊 in the icon slot for the running Shell row.
