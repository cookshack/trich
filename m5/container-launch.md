# M5-T8 containerized opencode launch adapter

`container-launch.mjs` is the M5-T5 prep launch adapter for running an
opencode agent container through Docker or Podman. Real Docker/Podman and
provider-backed validation remains M5-T5 owner/host blocked; this adapter is
verified with a deterministic fake runtime in `container-launch-check.mjs`.

## Usage

```sh
node m5/container-launch.mjs \
  --work DIR --state-dir DIR \
  [--runtime auto|docker|podman] \
  [--image IMAGE] \
  [--port N] \
  [--env-file PROVIDER_ENV_FILE] \
  [--permission-ask] \
  [--keep]

node m5/container-launch.mjs --stop NAME [--runtime ...] [--keep]
node m5/container-launch.mjs --kill NAME [--runtime ...] [--keep]
```

- Default image: `opencode` (owner-provided). The image must accept
  `serve --hostname 0.0.0.0 --port 4096` on its entrypoint/PATH. This launcher
  keeps the image ENTRYPOINT and passes neither `--entrypoint` nor `--init`
  (no double init for an image whose entrypoint already runs an init such as
  tini). Any future entrypoint override must pass runtime `--init` to keep
  PID 1 reaping.
- `--work DIR` is bind-mounted read-write at `/work` only. `--state-dir DIR`
  and `--work` must not overlap.
- `--state-dir DIR` is private (`0700`) and holds `password` (`0600`),
  `password.env` (`0600`, `OPENCODE_PASSWORD=...` passed via runtime
  `--env-file`), `opencode.log` (`0600`), and the isolated container HOME/XDG
  tree under `container/home` (mounted at `/home/opencode`). No host `$HOME`,
  XDG, auth, or opencode config paths are mounted.
- `--env-file PATH` is an optional provider env file. It must be a regular
  non-symlink file with mode `0600`; it is stat-validated only, never read or
  printed, and passed through as another runtime `--env-file`.
- `--port N` selects the host port; otherwise a free ephemeral loopback port is
  chosen. The container port is `4096`; only
  `--publish 127.0.0.1:HOSTPORT:4096` is passed.
- `--permission-ask` writes `{"permission":"ask"}` into the isolated container
  config (`0600`).
- Startup waits for authenticated `GET /api/info` with a timeout and cleans up
  the container on failure. `stop()` stops or kills and removes the container
  unless `--keep` is set; `--keep` leaves the stopped container for inspection/
  explicit `remove()`/`rm`.
- The CLI prints one JSON summary line with no password or secret values.
  Container refs passed to `--stop`/`--kill` are validated
  (`[A-Za-z0-9][A-Za-z0-9_.-]{0,127}`) and spawned as argv arrays, never via a
  shell.
- Node 24 validates a missing `--env-file` path before the script runs; the
  programmatic `startOpenCodeContainer()` path returns structured
  `invalid_env_file` errors (and the CLI still exits nonzero).

## Verification

```sh
node --check m5/container-launch.mjs
node --check m5/container-launch-check.mjs
node m5/container-launch-check.mjs
```

The fake runtime shim records argv/env-file state and starts a local Basic-auth
`/api/info` responder on the published host port. It asserts loopback-only
publish, workspace-only + isolated state mounts, no host auth mounts, secrets
never in argv/summary/log, `0600`/`0700` modes, default image entrypoint with
no `--entrypoint`/`--init` double-init, `stop`/`remove`/`--keep` cleanup,
missing-runtime refusal, invalid env-file refusal, unsafe ref refusal, timeout
cleanup, and no leaked helper processes or temp dirs.

Not validated here: real Docker/Podman daemon behavior, real opencode image
contents/entrypoint, provider credentials/tool-diff execution, and real
container network/file semantics (M5-T5 remains blocked; see `blockers.md`).
