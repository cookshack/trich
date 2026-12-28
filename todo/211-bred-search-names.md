# 211 — Use Bred-style search naming (drop isearch/I-search wording)

Status: implemented 2026-12-28 on branch `agent/trich-bred-search-names`
Priority: p1
Area: host/service search UI/logs/status naming + tests/docs
Verified against: main `26acc64` (2026-12-28)
Touches: `host-wayland/{host_internal.h,host_render.c,host_input.c,host_commands.c,service-client.h,service-client.c,README.md,TEST-COVERAGE.md,test-keys.sh,tests/230-search-bred.sh}`;
`logic-go/{core.go,service.go,search_test.go,editor-keymap-check.mjs,README.md,PROTOCOL.md}`;
`slice/trich_slice.c`; `logic-ts/lib/slice.mjs`.

## Goal

Owner direction: use Bred-style names instead of Emacs-style `isearch` /
`I-search` terminology. Bred calls the feature simply search, with command
names `find` / `search forward` / `search backward` / `search forward again` /
`search backward again` / `search cancel` / `search done` / `add char to
search` / `add word to search`, and renders an icon search bar.

## Change

- `host_status` diagnostic during active search now uses Bred-style
  `search forward: <query>` / `search backward: <query>` instead of the legacy
  `I-search: <query>` (service view backward flag; core slice default forward).
- Host search bar internals/logs renamed `HostIsearch*`/`host_isearch*` ->
  `HostSearchBar*`/`host_search_bar*`; additive logs are
  `info host_search_bar active=...` and `info host_search_bar_pointer ...`.
  Service view payload fields `isearch_*` -> `search_*`.
- Host command descriptions use "Start forward/backward search" (command names
  already Bred `search forward`/`search backward`); comments/docs updated from
  isearch/I-search to Bred-style search wording.
- Renamed focused test script `230-isearch-bred.sh` -> `230-search-bred.sh`
  (fixture `search.txt`); Go tests `isearch_test.go` -> `search_test.go`,
  `TestSearch*`, helper `searchType`; `test-keys.sh` fixtures/messages renamed
  and status expectations updated to `search forward: <query>`.
- `230-search-bred.sh` adds assertions for forward/backward Bred status logs
  and no legacy `I-search:` wording.

## Verification

- `make -C host-wayland -j2` PASS
- `make -C logic-go build` PASS
- `TestSearch*` Go tests PASS
- `host-wayland/tests/run.sh --only 230-search-bred.sh` PASS
- `node logic-go/editor-keymap-check.mjs logic-go/.build/trich-service` PASS
- Note: pre-existing `073`, `081` and early `test-keys.sh` pending-status
  failures reproduce unchanged on canonical main; search sections updated and
  covered by 230.
