# 193 — Fresh `code` command shows Bred mount checklist

Status: implemented 2026-12-28 on branch `agent/trich-code-fresh-mounts`
Priority: p1
Area: Code fresh-session command / mount checklist
Verified against: main `0cdaa76` (2026-12-28)
Touches: `host-wayland/{host_commands.c,README.md,tests/101-messages.sh,tests/129-code-mounts.sh,tests/186-spell-word-at-point.sh,tests/201-code-per-dir.sh}`.

## Goal

Owner: why both `New Code Session` and `Code`? When running `Code` and it
makes a fresh session, show the mount options like Bred.

## Change

- `host_cmd_code`: still focuses an existing per-directory Code view directly;
  when no Code view exists and the service offers `code-containers`, it now
  opens the `code-new` prompt via `host_open_code_new_prompt` so the mount
  checklist (and title entry) is shown before creating, matching a fresh Bred
  Code buffer. Static/non-container services keep the direct create path with
  explicit `work`.
- Kept `new code session` / `C-x n` as the explicit "start an additional
  session even if this directory already has one" command; clarified command
  descriptions.
- Updated tests: `129-code-mounts.sh` drives fresh `code` command through the
  checklist; `101-messages.sh` expects the prompt/create sequence; `201-code-per-dir.sh`
  covers fresh prompt/create and focus per directory; `186-spell-word-at-point.sh`
  submits the fresh Code prompt.

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` PASS
- `tests/129-code-mounts.sh`, `101-messages.sh`, `186-spell-word-at-point.sh`,
  `201-code-per-dir.sh` PASS
