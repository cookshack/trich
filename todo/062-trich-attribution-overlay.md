# 062 — Trich attribution overlay for `top` (profiles, services, windows, containers, agents)

Status: done 2026-12-24 — merged `477565b33` (read-only secret-safe Trich attribution overlay: whitelisted owner-only metadata reader for service/host/container/agent/other, additive processes trich fields + profile/context/kind/ref columns/filter/sort/restore/summary, host attribution header/columns/sort/filter/click/top sort, synthetic fixture metadata + security/symlink/non-leak tests, docs; lead gates: processes-check PASS, logic-go test 55/55 PASS 23.4s (rerun after unrelated watcher stage flake), focused 131+132 x2 PASS, full host check 76/76 PASS 35.0s; residual: host.pid metadata not yet emitted by launcher, --attrib-root direct service flag not forwarded by launcher)
Priority: p2
Area: logic-go / trich process attribution / host columns
Verified against: main `4b8eb60d3` (2026-12-23; 048/089/090/091/094 merged baselines; active 059 WIP `ebbaa6a4b` until this card unblocks)
Touches: `logic-go/` (processes attribution, runtime/container/
cgroup metadata readers, checks, PROTOCOL/README); `host-wayland/`
(additive table columns/filter/display/tests if needed); fixture runtime/cgroup
metadata for tests.
Conflicts: **Hard deps:** 060 (blocked). **Hard file conflicts:** logic-go source serializes with active 059/060 and queued logic-go cards; host files serialize with active 036 and queued host cards; never read token/env/credential files; preserve 058 visibility boundary. **Doc-only coordination:** README/test numbering. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Extend unix-top-like rows with trich context: answer "which profile / service /
host window / container / agent is eating CPU" from the table, read-only and
secret-safe.

## Requirements

- Best-effort read-only attribution of PIDs to: trich context services
  (profile/runtime/context from runtime dir metadata such as `service.pid`,
  `service.argv` path-only data), host windows, opencode containers (cgroups +
  container metadata/supervisor refs), and agent/session processes where
  derivable without secrets. Never read `runtime/token`, env vars, credential
  files, or arbitrary file contents. Confine metadata reads to safe
  owner-only/non-symlink paths and tolerate missing/unsafe dirs without
  errors or leaks.
- Extend `processes` surface additively per 058: trich columns (profile/context,
  kind: service/host/container/agent/other, container/session ref if safe),
  per-profile summary counts/filters; stable fallback "other" for unknown
  PIDs. Keep existing fields/contracts backward compatible.
- Fixture: synthetic cgroup/runtime metadata alongside fixture procfs (no real
  secrets); tests for attribution mapping, missing/unsafe metadata, symlink/
  escape refusal, and non-leak of tokens/paths/secrets in view/logs/traces.
  Real-host smoke optional/documented.
- Host additive rendering/filtering of the new columns/attribution summary;
  tests for display/windowed updates; keep 058 role/visibility restrictions
  (host-window only unless explicitly allowed).
- Report what is observable across instances and confirm it matches 058's
  host-owner visibility decision.

## Acceptance

- `make -C logic-go test` PASS incl. attribution/security checks;
  affected host test PASS twice + host check if host changed; no secret/token
  leaks in frames/logs/traces/restore/check output.
- Report branch/hash, files changed, commands/results, attribution coverage
  and residual risks/decisions.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-062"`; commit with
  `Loop-item: 062`.
- Read `bin/README.md` runtime layout, container/supervisor code,
  and D5/D17/D25 isolation constraints before coding. Prefer additive metadata
  files over scanning unrelated processes' environment.
