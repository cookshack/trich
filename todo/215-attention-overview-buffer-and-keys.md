# 215 — Attention overview as a regular builtin buffer + C-x < / > next/prev

Status: implemented 2026-12-29 on branch `agent/trich-attention`
Priority: p1
Area: host attention overview buffer / global attention keys
Verified against: main `3e2b3aa` (2026-12-29)
Touches: `logic-go/{views.go,view_ops.go,PROTOCOL.md}`;
`host-wayland/{host_internal.h,host_special_views.c,host_prompts.c,host_render.c,host_input.c,host_commands.c,host_platform.c,wayland-host.c,README.md,TEST-COVERAGE.md,tests/050-m5.sh,tests/062-m6-session-attention.sh,tests/091-core-editor.sh,tests/092-modind-cg.sh,tests/102-clean-ui.sh,tests/115-overlay-clicks.sh,tests/142-markdown-viewer.sh,tests/145-top-layout-cmdline.sh,tests/156-code-enter-prompt.sh,tests/180-ruler-guide.sh,tests/219-top-attribution-toggle.sh,tests/236-keymap14.sh,tests/116-assist-sidebar.sh,tests/120-assist-extras.sh}`;
`GAPS.md`.

## Owner request

- attention overview must be a regular buffer (not an overlay) with ordinary
  scrolling and `q`;
- `C-x a` must open or create the buffer;
- attention next/prev moved to `C-x <` / `C-x >`.

## Change

- Service adds persistent read-only builtin surface `attention` (title
  `Attention`, restore policy `identity`), so the overview is a normal
  pane-local builtin record with shared ring/Buffers/restore lifecycle,
  modeline title/icon, scroll/selection metadata, and host-rendered live
  `domain.attention` rows.
- Host adds `HOST_SPECIAL_VIEW_ATTENTION` / `HostAttention`: `C-x a` /
  `attention show` opens or creates the singleton buffer (`builtin open`
  reuses/focuses existing records, preserves selection/scroll, creates fresh
  after close); rows show kind/title/message/id with selection fill; keys
  Down/Up/n/p/j/k/C-n/C-p, PageUp/PageDown/C-v/A-v, Space/Backspace, Home/End,
  Enter/Return activate selected entry via one-shot `attention focus` index
  with window audit, `g` refresh, `q` bury, Escape/C-g close, wheel/axis and
  scrollbar/pointer scrolling/click. Script
  `attention-buffer open|close|bury|status|list|refresh|select <idx|id|row_id|kind>|next|prev|activate|page-up|page-down|top|bottom`.
  Removed the old transient `attention-overlay` prompt render/hit/submit/script
  path; added `attention_buffer_*` logs.
- Global keys: attention next/prev now `C-x <` / `C-x >` (commands and global
  shortcut table updated); horizontal scroll step moved to `C-x ,` / `C-x .`
  (`C-x {`/`}` page scroll unchanged); docs/help updated.
- Tests/docs: rewrote M6-T21 attention section in
  `tests/062-m6-session-attention.sh` for builtin open/create/reuse/highlight/
  scroll/q bury/Escape close/activate/C-x < >/empty/stale/PPM/token;
  updated 050/092/102/115/156 and hscroll-key tests; PROTOCOL/README/
  TEST-COVERAGE/GAPS updated.

## Verification

- `make -C logic-go build` PASS; `go test -run 'Builtin|Attention|Restore' .` PASS
- `make -C host-wayland -j2 trich-host` PASS; host-unit checks=4036 failures=0
- `tests/062-m6-session-attention.sh` PASS twice (runner)
- affected host scripts PASS: 050, 091, 092, 102, 115, 148, 156, 180, 219, 225-code-sessions, 226, 236, 145, 142
- `./m5/workflow-host.sh` PASS
- baseline pre-existing failures confirmed on canonical main: 073, 077, 087, 130 (unrelated; main `8bcc164`)
