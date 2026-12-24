# M7-T8 — Single-command native cockpit launcher (service + host)

Status: done
Owner: agent

## Goal

Owner feedback: "an easy way to start this thing. do i always need to run 2
scripts?" Today the owner must start the Go context service by hand, wait for
the socket/token, then run `trich-host --socket ... --token-file ...` in a
second terminal. Add one launcher command that handles both sides and reuse.

## File ownership

New `bin/trich` (executable), new launcher check under
`bin/` (e.g. `trich-check.mjs` or `.sh`), update
`bin/README.md` only (host-wayland/README is owned by M7-T5).
Append Evidence to this card only. Do not edit logic-go/host/m4/m5/test.sh/
PROTOCOL/ledger/status/root docs; lead integrates. Runs concurrently with
host M7-T5 and logic-go M7-T6/M7-T7.

## Requirements

- `./bin/trich` on the host Wayland session starts, if not
  already live, one Go context service (`logic-go/trich-service --service
  socket --runtime-dir DIR --work WORK --role command ...`) and launches the
  built `host-wayland/trich-host --socket SOCKET --token-file TOKEN --role
  edit` in the foreground, forwarding host display options (`--width`,
  `--height`, `--size`, etc.) and stop/detach on host exit. Incremental
  builds only (`make -C host-wayland`, wrapper handles Go).
- Persistent default session under gitignored `out/session/` (or
  configurable `--runtime DIR`): runtime dir 0700, socket/token owned by
  service, service pid/log, restore file, work dir default current directory
  (or `--work DIR`). If a live service already owns the socket/pid, a new
  invocation attaches a new host to it rather than failing ("socket already
  in use"); stale/dead pid/socket recovered safely without deleting non-owned
  files. Closing the host leaves the service alive for reattach; explicit
  `stop`/`--stop` stops only the launcher's recorded pid after verification.
- Subcommands/flags for everyday use documented in `bin/README.md` and `--help`:
  `status`, `stop`, `restart` (or `--restart`), and service passthrough for
  `--opencode-fixture`, `--opencode-url`, `--opencode-token-env`,
  `--restore-file`, `--context-id`; sensible clear error when
  `WAYLAND_DISPLAY`/XDG socket missing (host-only). Never print the token in
  normal/status/error output. Keep service argv/logs discoverable.
- Support a check mode / forwarding `--exit-after-ready` and `--script` so a
  deterministic headless test can verify one-command startup, reuse/attach,
  second attach while alive, `status`, `stop` cleanup (socket/token/pid
  removed or refused safely), secret absence in status/logs, and stale
  recovery. Run under private headless Weston (`weston --backend=headless`)
  or document exact command run; all existing host checks remain untouched.
- Report exact invocation examples, flags, lifecycle semantics (what close
  leaves alive, what `stop` does), limitations.

## Acceptance

New check PASS (headless); `./bin/trich --help` PASS;
`make -C host-wayland check` PASS; shell syntax/node check PASS.
Report branch/commits, commands/results, usage and limitations.

## Evidence (M7-T8)

- Branch `agent/trich-m7t8`; implementation commit `c8c7ca790` (this Evidence
  append is a follow-up commit on the same branch).
- Files in scope only:
  - `bin/trich` (new executable Node launcher): starts or
    reuses the persistent Go context service under
    `out/session/` or `--runtime DIR`, prepares the runtime dir
    `0700`, verifies/reuses a live socket+token, safely cleans stale owned
    socket/token/pid/argv or refuses non-socket/symlink/other-owner paths,
    writes `service.log`/`service.argv`, passes service options and host display
    options, checks `WAYLAND_DISPLAY`/XDG socket early, runs `trich-host
    --socket ... --token-file ... --role edit` foreground, and supports
    `status`/`--status`, `stop`/`--stop` (verified recorded pid only),
    `restart`/`--restart`, `--help`, `--runtime`/`--runtime-dir`, `--work`,
    `--no-build`. Never reads or prints the token value.
  - `bin/trich-check.sh` (new executable): private
    headless-Weston deterministic check for all acceptance cases.
  - `bin/README.md`: documented usage, options, runtime layout,
    lifecycle, check command, and limitations.
  - This card: Evidence append only. No host-wayland/logic-go/m4/m5/test.sh/
    PROTOCOL/ledger/status/root docs edited.

Verification run in this worktree:
- `node --check bin/trich` PASS.
- `bash -n bin/trich-check.sh` PASS.
- `shellcheck bin/trich-check.sh` PASS (exit 0).
- `./bin/trich --help` PASS (usage/options include runtime,
  work, status/stop/restart, service passthrough, host display forwarding).
- `./bin/trich-check.sh` PASS `ALL PASS` under private
  headless Weston (`--backend=headless-backend.so --socket=wayland-test
  --use-pixman --no-config --width=1024 --height=640`), after ensuring a fresh
  Go binary and running the launcher with `GO=/nonexistent/go`:
  - `--help` PASS.
  - Missing `WAYLAND_DISPLAY`, missing `XDG_RUNTIME_DIR` (relative display), and
    missing Wayland socket each exit `2` with a clear error and no runtime
    side-effect PASS.
  - One-command startup: `--runtime --work --opencode-fixture --context-id
    --restore-file --exit-after-ready --script --ppm --width 640 --height 240
    --size 14` runs make incrementally (first launch), starts service, renders
    fixture Code session, executes save script, writes workspace, records all
    service args, runtime/socket/token/pid/log/argv modes `700`/`600` PASS.
  - Second invocation attaches a new host to the live service (`reusing service
    pid=<same>`, same pid/context, no new service), saves shared workspace
    `TWOONEalpha` PASS.
  - `status` without display prints running pid/runtime/socket/token-file/log/
    work/restore/context + inspectable argv; token value absent from all
    launcher/host/status/log/argv outputs PASS.
  - `--restart` stops verified old pid, starts new pid/token, preserves custom
    restore marker file, reports default `restore.json` for fresh args PASS.
  - `stop` stops verified pid, removes socket/token/service.pid/service.argv,
    preserves runtime dir/log/restore; second stop idempotent; stopped status
    exit 1 PASS.
  - Stale recovery after SIGKILL with stale socket/token/pid (pid overwritten
    with unrelated live `sleep` pid) starts a new service/new token and leaves
    the unrelated process alive PASS.
  - Stale `stop` cleans owned stale socket/token/pid/argv headlessly PASS.
  - Non-socket `context.sock`, symlink `token`, and symlink `service.pid` are
    refused by launch/stop and left untouched PASS.
  - Default runtime path `out/session` reported by headless
    `--status` (not running, exit 1) PASS.
- `make -C host-wayland check` PASS (`test: ALL PASS`) in this
  worktree, host checks untouched.

Usage examples:
```sh
./bin/trich                 # start/reuse service + foreground host
./bin/trich --work ~/src/proj --width 1200 --height 700
./bin/trich --opencode-fixture logic-go/fixtures/opencode-session.events.jsonl --context-id ctx-demo
./bin/trich --runtime /tmp/opencode/session-1 --script script.txt --exit-after-ready
./bin/trich status
./bin/trich stop
./bin/trich restart
./bin/trich-check.sh
```

Lifecycle semantics / limitations:
- Host exit/close/`--exit-after-ready` detaches only the host; the context
  service, socket, token, pid and context stay alive under the runtime dir.
- `stop` verifies `service.pid` is the `trich-service --service socket` process
  for this runtime via `/proc/<pid>/cmdline` before SIGTERM (re-verified SIGKILL
  fallback), then cleans owned leftovers; stale unrelated pids are ignored,
  non-socket/symlink/other-owner paths are refused and preserved.
- `restart` is verified stop + fresh service + host; restore file (default
  `RUNTIME/restore.json`) and logs persist across stop/restart.
- One service per runtime; no cross-process startup lock (concurrent first
  launches may race on the service's own `socket already in use` check);
  host `--scenario`/positional FILE/scenario contract flags are not accepted in
  service-client mode; live `stop` requires readable verified `service.pid`.
