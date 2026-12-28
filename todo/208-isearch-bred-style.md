# 208 — Bred-style isearch search bar icons + all/current match highlighting

Status: implemented 2026-12-28 on branch `agent/trich-buf-4-isearch` (awaiting lead merge)
Priority: p1
Area: host isearch presentation + editable-buffer search highlights / tests+docs
Verified against: main `faddd8e` (rebased before merge)
Touches: `logic-go/{service.go,editor-keymap-check.mjs}`;
`slice/{trich_slice.c,trich_slice.h}`;
`host-wayland/{host_internal.h,host_render.c,host_input.c,service-client.c,service-client.h,README.md,TEST-COVERAGE.md,tests/230-isearch-bred.sh}`.

## Goal

Owner feedback: make isearch more like Electron Bred — use the icon search bar
instead of the word `I-search`, and highlight all matches in the buffer with
extra emphasis on the current match.

## Change

- **Service/core search metadata:** additive `view.search` object present only
  while `prompt.kind == "search"` (`query`, `match_start`, `match_end`,
  `has_match`, `failed`, `backward`), parsed by the C service client; C slice
  exposes `slice_search_failed/has_match/match_start/match_end` for the legacy
  core path. Canonical state/frame/trace and non-search views are unchanged.
- **Icon search bar:** draws over the active pane modeline row (Bred
  `.bred-search-w` placement) with four native vector icons (up/down/x/search),
  query text in blue accent or red on failure, and removes the visible top-bar
  `I-search:` text (log-safe `host_status` diagnostic keeps it for existing
  telemetry/tests). Logs safe `host_isearch` geometry/counts only. Pointer
  clicks on the icons route `C-r`/`C-s`/`C-g`/`Enter` through the existing
  search-local key path with `host_isearch_pointer` evidence.
- **Match highlighting:** active editable buffer highlights all visible
  literal occurrences with palette `selection_bg` (Bred `nb0-light`) and the
  current byte range with `prompt_border` background + `background` inverse
  text (Bred `nb0`/`bg`); failed searches clear all highlights; occurrence
  highlighting is suppressed during isearch. Search/bar state is included in
  view/scene hashes for partial-redraw parity.
- **Docs/tests:** README section + TEST-COVERAGE row; focused
  `tests/230-isearch-bred.sh` checks bar geometry/log, all/current/failed PPM
  colours, repeat movement, pointer icon actions, and token non-leak; editor
  keymap check asserts the additive search view payload.

## Verification

- `make -C logic-go build` + `node logic-go/editor-keymap-check.mjs` PASS
- `make -C host-wayland all` + `build/host-unit-tests` PASS
- Focused host tests: `tests/230-isearch-bred.sh` PASS (x2 after rebase),
  `010-core-host.sh`, `030-unified.sh`, `075-m7-theme.sh`,
  `115-overlay-clicks.sh`, `225-code-occurrences.sh`, `113-render-hotpath.sh`,
  `192-output-editable.sh`, `test-keys.sh` PASS
