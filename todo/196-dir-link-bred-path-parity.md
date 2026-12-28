# 196 — Dir symlink creation path behaviour matches Bred (`file.ln`)

Status: implemented 2026-12-28 on branch `agent/trich-dir-link-bred`
Priority: p1
Area: Dir link prompt / service symlink path semantics
Verified against: main `c502b0f` (2026-12-28)
Touches: `logic-go/{dir_file_ops.go,dir_file_ops_test.go}`, `host-wayland/README.md`.

## Goal

Owner: review symlink behaviour so it matches Bred, including relative/absolute
paths and only a basename given.

## Change

`dirOpLink` now follows Bred `Dir.link` + `js/main-file.mjs file.ln`:
- Target still resolves like `DirCommon.abs` (`~/` expands HOME, relative joins
  the Dir listing path, absolute stays absolute) but is lexical, not required to
  exist/parent-exist for absolute link destinations (Bred never stats target).
- Destination leading `~`/`~/...` expands HOME; bare `~` behaves like HOME/
  (trailing slash) so it appends target basename.
- Basename `.` returns `invalid_path` "Link to self".
- Trailing `/` or basename `..` appends target basename (e.g. `sub/` ->
  `sub/<target>`, `..` -> `../<target>`).
- Relative destination (including bare basename) anchors at the target's
  dirname, not the Dir listing root when target has nested components; stored
  symlink target is the path relative from the link directory to target.
- Absolute destination (including `~/...` and normalized `~/../...`) stores the
  absolute target pathname in the symlink, matching `Fs.symlink(absTarget, from)`.
- Existing destination check still refuses `already_exists` (including
  dangling links); missing relative target dirname / destination parent gives
  `not_found` via OS/dirConfine.

## Verification

- `go test . -run 'TestDirLinkSemantics|TestDirLinkTilde|TestDirLinkBredPathParity'` PASS
- `tests/089-dir-ops.sh` PASS
