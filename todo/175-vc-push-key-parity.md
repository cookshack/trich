# 175 — vc push (Bred C-x v p parity): run fixed git push in shell output view

Status: implemented 2026-12-27 on branch `agent/trich-vc-push` (merged to main with the prompt-border cleanup after owner requested integration while lead/planner were off): added `vc push` command on `C-x v p` (Bred parity), running the fixed `git push` command through the normal `shell-run` shell output view; `vc prev hunk` is now unbound as a global key (still available as command and via `p`/Shift-Tab inside VC patch views, plus `C-x v n` remains next hunk). Updated README and `tests/138-vc.sh` with local bare-remote push coverage.
Priority: p1
Area: VC/Git command keymap + host command / shell output reuse / tests+docs
Verified against: main `9bff0a5` (2026-12-27)
Touches: `host-wayland/{host_commands.c,README.md,tests/138-vc.sh}`; no logic-go service/PROTOCOL changes (reuses existing `shell-run`), no palette/launcher/bench changes.

## Goal

Owner feedback 2026-12-27: doing `vc push` in `~/src/trich` gives `VC: no view`. In Bred `C-x v p` is `vc push` (runs `git push` in a shell output buffer); Trich had `C-x v p` bound to `vc prev hunk`, so outside a VC view it yelled `VC: no view`, and `vc push` did not exist.

## Change

- New host command `vc push` on `C-x v p`: sends `shell-run` with `surface:"shell"`, `action:"run"`, fixed command `git push` (no user input, no new service protocol), logs `info vc_push ok=... response_ok=... code=... source=...`, returns OK only when the service accepts the request.
- `vc prev hunk` key moved to unbound; inside VC patch views `p`/Shift-Tab already move prev hunk and `C-x v n` remains next hunk.
- `host-wayland/README.md` updated; `tests/138-vc.sh` updated for command registry/describe-key and adds a local bare-remote fixture verifying `C-x v p` issues shell-run `git push`, exits 0 in shell output, and actually updates the local remote.

## Verification

- `make -C host-wayland all` PASS
- `tests/138-vc.sh` PASS (including new vc push local remote assertions)
- `tests/144-vc-equal.sh` PASS
- `build/host-unit-tests` PASS (3737 checks, 0 failures)
