# M5-T8 — Containerized opencode launch adapter + fake-runtime check (M5-T5 prep)

Status: done
Owner: agent

## Goal

Prepare the containerized opencode deployment path for M5-T5 without a
container runtime here: a secure Docker/Podman launch adapter + deterministic
fake-runtime test (argv/mount/secret/cleanup assertions). Real Docker/Podman +
provider validation remains M5-T5 owner/host blocked; do not claim real
container validation.

## File ownership

Edit only:
- new `m5/container-launch.mjs`
- new `m5/container-launch-check.mjs`
(optional: import helpers from `m4/opencode-launch.mjs` read-only; no edits to it)

Do not edit existing m4/m5 scripts, logic-go, host-wayland, ledger/status/decisions/READMEs; lead integrates docs/gates.

## Acceptance

- `container-launch.mjs`: `startOpenCodeContainer(opts)` + CLI analogous to
  `m4/opencode-launch.mjs`; supports docker/podman selection, private state dir
  (0700) with password/env files 0600, workspace bind only + isolated container
  runtime dir, `127.0.0.1` published port only, password never in argv/logs/stdout
  (use `--env-file`), configurable image, `--keep`/`--stop`/`--kill` cleanup, clear
  structured error when runtime unavailable.
- `container-launch-check.mjs`: fake docker/podman shim records argv/env and
  starts a tiny local `/api/info` responder so start/auth-wait/summary/stop paths
  execute without Docker; asserts secret not in argv/summary/log, localhost-only
  port publish, workspace-only bind, cleanup, and missing-runtime refusal. `node
  --check` + check PASS.
- M5-T5 remains blocked; note real-provider/live tool/diff validation not done.

## Evidence (2026-12-20)

- Branch: `agent/trich-m5t8` (worktree `trich-m5t8`), new files
  `m5/container-launch.mjs`,
  `m5/container-launch-check.mjs`, and
  `m5/container-launch.md`.
- Commands:
  - `node --check m5/container-launch.mjs` — PASS
  - `node --check m5/container-launch-check.mjs` — PASS
  - `node m5/container-launch-check.mjs` — PASS
    (`m5-container-launch-check: PASS (docker+podman fake runtime,
    auth/summary/stop/keep/cleanup/refusals, secrets not in argv/summary/log;
    1914ms)`)
- Checked with deterministic fake `docker`/`podman` shims + local Basic-auth
  `/api/info` responder only (no Docker/Podman daemon or real image run):
  - runtime auto selects docker, explicit podman works; stripped PATH refuses
    with structured `runtime_unavailable` before creating a state dir
  - `127.0.0.1:HOSTPORT:4096` publish only; workspace `/work:rw` + isolated
    `state-dir/container/home:/home/opencode:rw` mounts only; no host
    HOME/auth/XDG/opencode config mounts
  - `--state-dir` 0700; password, password env-file, log, permission config,
    provider env-file 0600; password/provider sentinel never in argv, CLI
    stdout/stderr, summary JSON, or log (present only in 0600 env-file/fake
    runtime env)
  - CLI summary + auth wait, CLI `--stop` removes, `--keep` stops without rm,
    explicit `remove()`/CLI `--kill`/`--stop` cleanup, timeout cleanup via
    kill+rm, invalid mode/missing provider env-file refused before runtime
    spawn, unsafe container ref refused without spawning, no leaked helper
    processes/pid files/default temp dirs
- Limitations: real Docker/Podman daemon/image/provider validation remains
  M5-T5 owner/host blocked; no claim of real container validation. Node 24
  rejects a missing `--env-file` path before the script starts (programmatic
  API returns structured `invalid_env_file`).
