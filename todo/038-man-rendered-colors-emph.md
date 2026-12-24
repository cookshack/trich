# 038 — Man page rendering uses Trich colors/emphasis, not all-bold text

Status: done 2026-12-24 — merged `42936c7d2` (bounded sparse Man style spans from overstrike/SGR/headings/links with plain lines/links/async/caps contracts intact; host service-client span parse/clamp, host_man_draw_pane palette emphasis (normal primary, heading/bold emph, links dir_link, italic/underline dim, basic SGR mapping) preserving geometry; PROTOCOL/README + man-check/Go style tests + new `135-man-style.sh` dark/light PPM/link-click coverage; lead gates: logic-go 55/55 PASS 18.8s, focused 135/088/115 x2 PASS, full host check 78/78 PASS 33.8s unit 88/0 after rerun; first full run hit unrelated editops-legacy stale-seq conflict flake, focused editops-legacy x2 PASS; residual italic/underline mapped to dim, SGR extended colors unmapped, GROFF_NO_SGR=1 retained for deterministic overstrike)
Priority: p1
Area: Man viewer / host renderer / service man style model
Verified against: main `4b8eb60d3` (2026-12-23; 048/089/090/091/094 merged; active 059 logic-go WIP `ebbaa6a4b`, active 036 host)
Touches: `logic-go/{man.go,service.go,PROTOCOL.md,*_test.go}` if
style spans are added to the man response; `host-wayland/{service-client.c,service-client.h,host_render.c,host_special_views.c,README.md,tests/088-man.sh}`.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 036 owns `host_render.c`/`wayland-host.c`/`host_internal.h`/host tests/README (wait/clear or explicit split); active 059 owns logic-go `service.go`/`PROTOCOL.md`/`README.md`/`test.sh` if style spans need them; 048/089/090/091 merged baselines. **Doc-only coordination:** README/test numbering. Keep man read-only/bounded/redacted; plain lines backward-compatible. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner feedback / current state

Owner feedback (2026-12-22): "in man trich had nice colors but in native the
entire page is just bold"; follow-up: "trich removed the use of bold in favour
of color emph".

Current native Man page output is flattened to plain unstyled text:
- `logic-go/man.go` `manEnv()` sets `GROFF_NO_SGR=1`, `LC_ALL=C`, etc., and
  `applyManRendered` turns `man` output into plain `manResult.Lines` using
  `manPlainText()` (`manPlainText` strips ANSI/control/backspaces after the
  renderer used `man -Tutf8`/`MANPAGER=cat`); overstrike/color style
  information is discarded before the service response. `manResult` carries
  `lines`, sections, links and metadata only.
- `service-client.c` `man_result_parse` stores only line strings in
  `ServiceManResult.lines`; `host_render.c` `host_man_draw_pane` draws every
  line with `pal->text_emph` and no underline/italic/secondary colors, so the
  whole page looks uniformly bold/plain instead of Trich's styled man page.
- Electron Bred man viewer (`js/man-parse.mjs`, `js/man-render.mjs`,
  `js/man.mjs`, `css/bred.css`) renders man headings/emphasis/links/styles
  with theme colors (`--clr-emph` etc.), not all-bold; recent Trich removed
  bold in favour of color emphasis.

## Requirements

- Produce and render styled man page spans:
  - Decide/implement a bounded, deterministic style representation parallel to
    existing `lines`: keep plain `lines` backward-compatible (existing tests/
    logs/links/search/footer consumers unchanged) and add optional per-line
    sparse spans/runs with style classes/segments (or equivalent structured
    model) for at least section headings, bold/emphasis, italic/underline,
    links (`man:`/URL), and normal text. Preserve exact plain line text,
    line count/rounding/truncation/width caps, link/section indices, and
    existing async man request/response/cancel/log contracts.
  - Parse real groff/man output style faithfully enough for common pages:
    headings (uppercase section titles), bold (`\fB`/overstrike), italic/
    underline (`\fI`/`\f(BI` etc.), normal, and SGR/color if available;
    preserve existing overstrike/backspace handling and UTF-8/display-width
    math. Keep bounded spans per line/page (no unbounded payload/CPU, no
    secrets/page text in logs); `GROFF_NO_SGR`/environment policy updated only
    as needed and documented. Handle overstrike/ANSI robustly for Debian
    groff/man output.
  - Host `host_man_draw_pane` draws each span with the appropriate palette
    colors/emphasis following Trich's current direction: use theme color
    emphasis (`pal->text_emph`/existing palette link/heading/dim colors) rather
    than rendering the entire page bold/faux-bold; normal body text uses
    normal foreground, headings/emphasized text use emphasis color (no all-bold
    faux stamping), links use the existing link/emphasis color and maintain
    inline/footer link hit-testing geometry exactly. Keep header/footer/
    scrollbar/sections/links formatting and pointer/cursor/scroll geometry.
  - Update `PROTOCOL.md`/README for additive style spans; update
    `tests/088-man.sh` plus a focused PPM/color/emphasis assertion (dark/light,
    body vs heading/emphasis vs link color pixels, no uniform bold text, link
    clicks still land) and Go/check coverage for style parsing/truncation/
    no-leak. Keep man response/view payload bounded (compare current sizes).
- Do not regress Man viewer async request/timeout/cancel, section/link
  navigation, split/man special buffer membership, global keys, search/links,
  PPM scroll/error/close checks, or token/secret non-leak.

## Acceptance

- `logic-go/test.sh` passes; `make -C host-wayland
  check` passes once (`tests/088-man.sh` and focused style assertions run twice
  for new/flaky assertions).
- Report branch, commit hash, exact tests/results, PPM palette evidence,
  payload-size delta, and any style classes not rendered.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-038"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-038-man-style "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
