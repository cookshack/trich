# M5-T5 — Real Docker agent container orchestration + provider-backed live tool/diff validation

Status: blocked
Owner: owner/host

## Goal

Validate the M4/M5 opencode HTTP/SSE adapter and agent-cockpit flows against a
real containerized opencode deployment and a configured model provider, where
the live adapter emits real prompt/tool/diff events.

## Exact blocker (this container, 2026-12-19)

- No container runtime: `which docker`/`which podman` empty;
  `/var/run/docker.sock` absent (`No such file or directory`). Agents cannot be
  started as Docker containers here; M4/M5 use a real local `opencode serve`
  v2.4.4 process as the live server path.
- No model provider credentials available to the isolated `opencode serve`
  instance: prompts fail at provider auth, so real tool output/diff events
  cannot be generated live. Tool output/diff/attention paths are covered by the
  deterministic fixture and mock v2 HTTP/SSE checks; auth/discovery/live SSE/
  prompt/steer/interrupt/form/permission/reattach/history were live-validated
  against the local v2.4.4 server process (`m4/real-smoke.mjs`).

## Unblock checklist (host with Docker/Podman + provider)

1. Run `node m5/preflight.mjs` (or check docker/podman + socket and
   opencode provider config without printing secrets).
2. Start/point a per-context opencode server/container (unique runtime dir,
   workspace bind mount, per-instance capability token/roles only; never mount
   other contexts or host credentials into agent containers).
3. Start the Go context service with `--opencode-url` + `--opencode-token-env`
   pointing at it; run the M5 combined host workflow with a real provider prompt
   producing tool/edit/diff events; verify attention/diff/open-file/edit/save,
   window detach/reattach, restore, secret non-leak in logs/state/restore.
4. Record exact commands/outputs in `m5/README.md` and unblock this
   row (or split remaining security caveats into follow-ups).
