# 210 — Bred isearch parity: case-insensitive, no wrap, double-C-s last query

Status: implemented 2026-12-28 on branch `agent/trich-isearch-case-nowrap`
Priority: p1
Area: isearch core/service matching/highlighting + tests/docs
Verified against: main `7790408` (2026-12-28)
Touches: `logic-go/{core.go,restore.go,isearch_test.go,editor-keymap-check.mjs,README.md}`;
`slice/trich_slice.c`; `logic-ts/lib/slice.mjs`;
`host-wayland/{host_render.c,tests/230-isearch-bred.sh,README.md,TEST-COVERAGE.md}`.

## Goal

Owner feedback against Bred isearch parity:
- isearch was case-sensitive; Bred `initSearch` calls `vfind` with
  `caseSensitive: 0` (literal search folds case, including all-match highlight
  and `C-w` add-word);
- isearch wrapped; Bred passes `wrap: 0` and `vfind` rejects wrapped matches;
- pressing C-s twice in a row should recall the previous search query; Bred
  `next`/`previous` use `lastNeedle` when the active needle is empty, with
  `skipCurrent` on `search forward again`.

## Change

- Go core (`core.go`): ASCII case-insensitive `searchIndexFold` /
  `lastOccurrenceBefore`; removed forward/backward wrap fallbacks in
  incremental search and repeat; `C-w` regex is `(?i)`; added runtime-only
  `SearchLastNeedle` saved on Enter accept and keep-point exit (not cancel),
  recalled by empty-query `C-s`/`C-r` repeat with prompt.text diff and Bred
  skip-current handling for forward recall; reset on restore.
- C slice (`slice/trich_slice.c`) and TS slice (`logic-ts/lib/slice.mjs`):
  incremental search folds ASCII case and does not wrap.
- Host renderer (`host_render.c`): isearch current/all-match validation and
  drawing compare query bytes case-insensitively.
- Tests/docs: new `TestISearchCaseFoldNoWrapAndLastQuery`; updated
  `editor-keymap-check.mjs` search expectations (no wrap + case + double C-s
  recall); `230-isearch-bred.sh` adds `CAT` highlight PPM, no-wrap failure and
  double-C-s previous-query scripts; README/TEST-COVERAGE updates.

## Verification

- `go test -run 'TestISearch' .` PASS
- `node logic-go/editor-keymap-check.mjs logic-go/.build/trich-service` PASS
- `host-wayland/tests/run.sh --only 005-host-inprocess.sh --only
  010-core-host.sh --only 230-isearch-bred.sh --jobs 1` PASS
- `logic-ts/test.sh` not runnable here (bundled QuickJS binary absent).
- Full `go test ./...`: existing unrelated `TestExternalRenderCacheIncrementalMatchesFresh` fails identically on canonical main; all search/query-replace tests pass.
