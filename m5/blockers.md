# M5-T4 environment blockers (M5-T5 real container/provider validation)

This file records the exact environment blockers for M5-T5, detected by
`node m5/preflight.mjs` without reading or printing any credential
values (credential/config files are only `stat`ed; env vars are checked for
presence only, never read into the report).

Run:

```sh
node m5/preflight.mjs
```

Current result (2026-12-20, this container; schema `trich-m5-preflight` v1):
`blocked: true`, `blocker_ids: ["container-runtime", "provider-auth"]`.
`--require-ready` exits 1 while blocked.

## 1. Container runtime blocker (`container-runtime`, Docker/Podman)

Exact evidence:

- `docker`: `available: false`, `path: null`, `version: null`
- `podman`: `available: false`, `path: null`, `version: null`
- `/var/run/docker.sock`: `exists: false`, `is_socket: false`
- `/run/docker.sock`: `exists: false`, `is_socket: false`
- `/run/podman/podman.sock`: `exists: false`, `is_socket: false`
- `DOCKER_HOST` environment variable: not set

Effect: agents cannot be started as Docker/Podman containers in this
environment. M4/M5 use the real local `opencode serve` v2.4.4 process as the
live server substitute (the Go adapter is URL-based, so the same
`--opencode-url` + `--opencode-token-env` path applies to a containerized
server later).

## 2. Provider auth blocker for isolated/containerized opencode (`provider-auth`)

Exact evidence (stat-only; contents never read):

- Host config files present:
  - `/home/matt/.local/share/opencode/auth.json` — exists, file, mode `600`,
    size 698 bytes, `contents_read: false`
  - `/home/matt/.config/opencode/opencode.json` — exists, file, mode `664`,
    size 1506 bytes, `contents_read: false`
  - `/home/matt/.config/opencode/auth.json`,
    `/home/matt/.config/opencode/opencode.jsonc`,
    `/home/matt/.opencode/auth.json` — absent
- Provider API-key env var names present: `[]`
  (`provider_env_values_read: false`)
- `host_config_present: true`, but
  `isolated_serve_provider_auth_available: false`

Why this is still a blocker: the local v2.4.4 substitute
(`m4/real-smoke.mjs`) launches `opencode serve` with a private `HOME`/XDG tree
and inherits only process environment variables. Host `$HOME` auth/config
files are not visible to that isolated server (or to an agent container unless
explicitly mounted/copied). With no provider env keys present, prompts fail at
provider auth, so real provider-backed tool output/diff/attention events cannot
be generated live. Those paths are covered deterministically by the M5 fixture
and mock v2 HTTP/SSE checks; the live protocol/auth/discovery/SSE/prompt/
steer/interrupt/form/permission/reattach/history paths are covered by
`m4/real-smoke.mjs`.

## Local opencode v2.4.4 substitute path

Preflight reports:

- `opencode`: `/usr/local/bin/opencode`, version `opencode v2.4.4`,
  `version_matches_2_4_4: true`, `local_substitute.available: true`
- Substitute: `node m4/real-smoke.mjs` (real local `opencode serve`
  process, isolated HOME/XDG, 0600 password file, HTTP Basic auth; no Docker).
- Launcher: `node m4/opencode-launch.mjs --work DIR --state-dir DIR`
- Covered: HTTP Basic auth, `/api/session` discovery, live SSE, prompt/steer/
  interrupt, form question reply/cancel, permission preflight/answer, file
  open/edit/save, session survival across context restart, restored async HTTP
  reattach + `/message` history reload, secret non-leak.
- Not covered by the substitute: real Docker/Podman agent container
  orchestration and provider-backed live tool/edit/diff events.

## Host unblock checklist (Docker/Podman + model provider)

1. On a host with a container runtime and provider configured for the isolated
   environment, run `node m5/preflight.mjs --require-ready` and
   confirm `blocked: false` (no secret values are read or printed).
2. Verify the container runtime is reachable (`docker info` or `podman info`)
   and start/point a per-context opencode server/container with a unique
   runtime dir, workspace bind mount, and per-instance capability token/roles
   only; never mount other contexts or host credentials into agent containers.
3. Configure provider auth for the isolated/containerized opencode environment
   (for example provider env vars inherited by the server, or an explicit
   isolated config mount) without committing secrets. Confirm a real prompt
   emits tool/edit/diff events.
4. Run the local substitute smoke `node m4/real-smoke.mjs`, then
   the M5 gate `node m5/check.mjs` and, at the merged M5-T1/T2/T3
   tip, `./m5/workflow-host.sh` (or `node m5/check.mjs
   --with-workflow`).
5. Start the Go context service with `--opencode-url` +
   `--opencode-token-env` pointing at the server/container; run the M5 combined
   workflow with a real provider prompt and verify attention/diff/open-file/
   edit/save, window detach/reattach, restore, and secret non-leak in logs/
   state/restore.
6. Record exact commands/results in `m5/README.md` and unblock
   M5-T5 (or split remaining security caveats into follow-ups).

## Full preflight JSON (current run)

```json
{
  "schema": "trich-m5-preflight",
  "version": 1,
  "blocked": true,
  "blocker_ids": [
    "container-runtime",
    "provider-auth"
  ],
  "container_runtime": {
    "available": false,
    "docker": { "available": false, "path": null, "version": null },
    "podman": { "available": false, "path": null, "version": null },
    "docker_sockets": [
      { "path": "/var/run/docker.sock", "exists": false, "is_socket": false, "mode": null },
      { "path": "/run/docker.sock", "exists": false, "is_socket": false, "mode": null }
    ],
    "podman_sockets": [
      { "path": "/run/podman/podman.sock", "exists": false, "is_socket": false, "mode": null }
    ],
    "docker_host_env_set": false
  },
  "provider_auth": {
    "configured": true,
    "host_config_present": true,
    "isolated_serve_available": false,
    "config_files_present": [
      "/home/matt/.local/share/opencode/auth.json",
      "/home/matt/.config/opencode/opencode.json"
    ],
    "provider_env_names_present": [],
    "provider_env_values_read": false,
    "credential_file_contents_read": false
  },
  "opencode": {
    "available": true,
    "path": "/usr/local/bin/opencode",
    "version": "opencode v2.4.4",
    "exit_code": 0
  },
  "local_substitute": {
    "kind": "local-opencode-v2.4.4-server-process",
    "required_version": "2.4.4",
    "opencode_available": true,
    "opencode_path": "/usr/local/bin/opencode",
    "opencode_version": "opencode v2.4.4",
    "version_matches_2_4_4": true,
    "available": true,
    "path_used_in_m4": "node m4/real-smoke.mjs"
  }
}
```

(The actual command prints the full JSON including `blockers`,
`host_unblock_checklist`, and the stat-only paths above.)
