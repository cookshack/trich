# 195 — Dir link/typed paths expand `~/...` to HOME

Status: implemented 2026-12-28 on branch `agent/trich-dir-link-tilde`
Priority: p1
Area: Dir path-attempt expansion (link/mkdir/rename/copy/etc.)
Verified against: main `1fb86ae` (2026-12-28)
Touches: `logic-go/{dir.go,dir_file_ops_test.go}`, `host-wayland/README.md`.

## Goal

Owner: trying to symlink to a dir with `~/...` fails.

## Change

- `dirResolveChild` expands leading `~` / `~/...` path attempts through the
  existing `expandHomePathAttempt` HOME policy before joining/confining, matching
  Bred `DirCommon.abs`/`expandTilde`. This fixes `dir link` destinations and
  targets (e.g. `to:"~/link"`), and the other Dir prompt paths using
  `dirResolveChild` (mkdir/create/rename/copy/delete/marks).
- Literal `~user` remains non-expanded; `~/../x` normalizes like other absolute
  path attempts; `~/` with unavailable HOME returns structured `invalid_path`.
- Added `TestDirLinkTildeHomeAttempts` covering `~/` destination, `~/` target,
  `mkdir ~/...`, missing parent, and `~/../` normalization.

## Verification

- `go test . -run 'TestDirLinkTildeHomeAttempts|TestDirLinkSemantics|TestCurrentDirTilde'` PASS
- `tests/089-dir-ops.sh` PASS
