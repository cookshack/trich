# M7-T19 — Launcher stale/missing service binary preflight + host actionability

Status: done
Owner: agent

## Goal

Owner hit on host g (no Go toolchain): `bin/trich` printed
`service exited before ready (code=2 ... go toolchain not found to build
.../.build/trich-service)` because the shared canonical Go binary was stale
after merges. The launcher should check this condition **before** spawning and
explain exactly how to refresh it, without touching runtime state or
misreporting a service error. Also make host binary/compiler failures clear.

## File ownership

Edit only `bin/{trich,trich-check.sh,README.md}` and
append Evidence card only. Do NOT edit host-wayland/logic-go/m5/root docs/
LEDGER/STATUS/PROTOCOL; lead integrates. Runs concurrently with host M7-T10 and
service M7-T16.

## Requirements

- In `trich`, before starting a new service (not when reusing live
  socket, not for status/stop), detect whether `trich-service` wrapper would
  rebuild: binary missing or older than any `go.mod`/`*.go` non-test source.
  Determine usable Go toolchain exactly like wrapper (`GO` env if set, baked
  `/home/matt/tools/m2/go/bin/go`, or `go` on PATH; executable). If rebuild
  needed and no toolchain: exit nonzero with a concise actionable message such
  as `trich: service binary is stale/missing (...); no Go toolchain on
  this host. Build it in the dev container: make -C logic-go build
  (or set GO=/path/to/go).` Do not create service.pid/log/argv/start process;
  preserve etc. If a live service already answers socket, attach should still
  work even if local binary is stale (reuse path). If `GO` is set to a bad path
  and binary is stale, report clearly.
- Host binary preflight: if host-wayland binary is missing/stale and `make`
  fails (no compiler/toolchain), surface actionable message pointing to
  `make -C host-wayland`; do not misinterpret as service failure.
  Keep `--no-build` semantics/docs.
- Update `bin/README.md` (host no-Go note; container build after merges; error
  behavior, stale vs live reuse). Extend `trich-check.sh` deterministic
  cases: stale/missing service binary + GO=/nonexistent/go fails with clear
  message and does not create runtime/pid/service; live reuse still attaches
  despite stale local binary (can simulate by touching a Go source? use temp
  checkout copy or mtime restore carefully); host build failure clear; token
  non-leak still holds; existing check ALL PASS under headless Weston; shellcheck
  if available; node --check/bach -n. Be careful tests must not mutate/leave
  canonical repo tracked/untracked state; use temp copy/symlink or safely
  restore mtimes/binaries in worktree only.
- Report exact behavior/messages, commands/results, branch/commits, any
  limitations (e.g. host still needs container rebuild; launcher cannot
  compile Go without toolchain).

## Acceptance

`./bin/trich-check.sh` PASS (headless Weston); `--help` PASS;
bash -n/shellcheck/node --check PASS; `make -C host-wayland check`
PASS; report branch/commits/commands/results/limitations.

## Evidence (M7-T19)

- Branch `agent/trich-m7t19`; implementation commit `4d5446543` (this Evidence
  append is a follow-up commit on the same branch).
- Files in scope only:
  - `bin/trich`: added a service-binary preflight before
    creating runtime state or starting a new service. Mirrors the
    `logic-go/trich-service` rebuild check: `.build/trich-service` missing/not
    executable or older (ns mtime) than `go.mod` or any `*.go` in
    `logic-go/`; toolchain resolution matches the wrapper (`GO` if non-empty,
    else baked `/home/matt/tools/m2/go/bin/go`, else executable `go` on
    `PATH`). Fails with an actionable message naming
    `make -C logic-go build` / `GO=/path/to/go` and a distinct
    message when `GO` is set to a bad path. Runs after display/host checks and
    before `prepareRuntime`, restart's `stop`, stale cleanup, or service spawn;
    skipped when a live socket (or verified live pid) will be reused, and
    bypassed by `status`/`stop`.
  - `bin/trich` host actionability: `--no-build` missing
    binary, `make` spawn failure, non-zero `make`, and post-build missing
    binary messages now point at `make -C host-wayland`; non-zero
    `make` reports `host build failed (...)` with output and container build
    hint instead of looking like a service failure. `--no-build` semantics
    unchanged.
  - `bin/README.md`: documented no-Go host behavior, container
    refresh after merges, stale vs live reuse, host build failure behavior,
    `--no-build`, updated check coverage and limitations.
  - `bin/trich-check.sh`: added temp-sandbox preflight cases
    (sandbox copy of launcher/wrapper/sources + symlink to host-wayland, so
    worktree binaries/mtimes are never mutated): missing service binary with
    `GO=/nonexistent/go` fails clearly and creates no runtime dir; stale service
    binary with bad `GO` fails clearly and leaves existing runtime mode
    `0755`/sentinel pid/token/log untouched with no socket/argv; live reuse
    attaches a host with a stale local binary and same pid, while `--restart`
    refuses before stopping the live service; token non-leak across all new
    outputs/log/argv; failing host `make` reports a clear host build error with
    the build command and creates no runtime/service state.
  - This card: Evidence append only. No host-wayland/logic-go/m4/m5/test.sh/
    PROTOCOL/ledger/status/root docs edited.

Verification run in this worktree:
- `node --check bin/trich` -> PASS.
- `bash -n bin/trich-check.sh` -> PASS.
- `shellcheck bin/trich-check.sh` -> PASS (exit 0).
- `./bin/trich --help` -> PASS (exit 0, usage printed).
- `./bin/trich-check.sh` -> PASS, `check: ALL PASS` under
  private headless Weston (`--backend=headless-backend.so
  --socket=wayland-test --use-pixman --no-config --width=1024 --height=640`),
  all 15 sections including:
  - `PASS missing service binary preflight fails clearly, no runtime created`
  - `PASS stale service binary preflight preserves runtime/pid/log/token`
  - `PASS live reuse attaches with stale local binary; restart refuses early;
    token non-leak`
  - `PASS host build failure clear, actionable, no runtime/service side-effects`
  - all pre-existing 11 sections PASS unchanged.
- `make -C host-wayland check` -> PASS, `test: ALL PASS` (host
  checks untouched).

Behavior/messages observed:
- Missing service binary + bad `GO` (prefix `trich: `):
  `service binary is stale/missing (missing or not executable:
  <checkout>/logic-go/.build/trich-service); GO=/nonexistent/go is
  not an executable Go toolchain. Build it in the dev container: make -C
  trich build (or set GO=/path/to/go).`
- Stale service binary with no toolchain (`GO` unset, baked and `PATH` absent):
  `service binary is stale/missing (older than
  <checkout>/logic-go/<newer-source>); no Go toolchain on this
  host. Build it in the dev container: make -C logic-go build (or
  set GO=/path/to/go).`
- Live socket reuse skips preflight and attaches with `reusing service
  pid=<pid>`; `restart` still preflights and fails before stopping the live
  service. `status`/`stop` never preflight.
- Host `make` failure (tested with failing fake `make` printing `cc: not
  found`): `host build failed (make -C host-wayland exit 2):\ncc:
  not found\nBuild the host in the dev container: make -C
  host-wayland (needs a C compiler and
  Wayland/xkbcommon/fontconfig/freetype2/harfbuzz dev packages)`; runtime dir
  is not created and no service is started.
- `--no-build` with missing host binary: `host binary missing or not executable
  (build with: make -C host-wayland): <host-bin>`.

Limitations:
- Launcher cannot compile Go on a host lacking a toolchain (or the C host
  without a compiler/dev packages); after merges on such a host the prebuilt
  `logic-go/.build/trich-service` (and/or `host-wayland/trich-host`) must be
  refreshed in the dev container, or the host run with `--no-build` using a
  fresh prebuilt host.
- Preflight mirrors the wrapper's rebuild condition at launch time (including
  wrapper's all-`*.go` mtime scan) and cannot prevent a source merge racing
  with service start.
