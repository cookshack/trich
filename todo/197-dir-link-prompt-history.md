# 197 — Dir symlink prompt history (shared Dir history)

Status: implemented 2026-12-28 on branch `agent/trich-dir-link-history`
Priority: p1
Area: Dir prompt history / link symlink prompt
Verified against: main `de65b6e` (2026-12-28)
Touches: `host-wayland/{host_internal.h,host_prompts.c,host_commands.c,README.md,tests/089-dir-ops.sh}`.

## Goal

Owner: missing hist for dir symlink prompt. Match Bred `Dir.link` using the
shared per-window `dir` prompt history (`Hist.ensure('dir')`), shared across
link/copy/rename.

## Change

- Added `host_dir_history[32][2048]` + count shared by `dir-link`,
  `dir-rename` and `dir-copy` (Bred `p.buf.vars('dir').hist`).
- History stores raw entered destinations (deduplicated consecutive newest
  first; not persisted/logged), added on link submit and rename/copy prompt
  submit.
- Up/Down/C-p/C-n/A-p/A-n recall the shared Dir history in those prompts;
  `dir-link` shows the newest entry as ghost placeholder on prompt open
  (`host_prompt_placeholder` log for dir-link too).
- `tests/089-dir-ops.sh` extended: link submit records `linked.txt`, reopen
  link shows placeholder, Up recalls it, Escape cancels; rename prompt shares
  the same recall history without sending an op.

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` PASS
- `tests/089-dir-ops.sh` PASS
