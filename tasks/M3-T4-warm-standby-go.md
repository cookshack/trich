# M3-T4 — Warm template / standby workers for the Go context service

Status: done
Owner: agent

## Goal

Version-keyed warm start for the per-context Go service without binding state
to a window process: bounded pre-versioned standby workers and/or shared
caches/context preload, preserving the cold path and D8 constraints (Go cannot
fork safely). Re-baseline M3 warm budget (≤15 ms median / ≤25 ms max) and
report separately from cold/restore (D9).

## Inputs from M3-T1..T6

- Go 1.27.5 stdlib service (`logic-go/`) now has v1 protocol, Unix socket auth/
  roles, generic editable/external-stream/Dir surfaces, opencode adapter, and
  restore/async reattach (M3-T5). Cold service spawn→socket is ~3–16 ms in this
  container; restore first frame ~15–18 ms; M1 host cold is ~30 ms on real g.
- D8 explicitly allows bounded standby workers or shared immutable caches for
  Go (cannot fork safely); D5/D6/D17 require per-context isolation and no shared
  mutable context/buffers/display/secrets/containers. D9 requires cold, warm,
  and restore measured separately. Go toolchain is baked into
  `docker/opencode/Dockerfile` at `/home/matt/tools/m2/go`.

## Deliverables

- Measure cold startup breakdown first (spawn→runtime init→socket ready→first
  view) and choose the minimal effective mechanism: bounded version-keyed
  pre-spawned standby Go workers and/or shared immutable caches/preload; do not
  add a shared editor daemon, shared mutable context, shared display/secrets,
  or reuse a standby with prior workspace/buffers/tokens/state.
- Version-keyed warm path (binary build/version key): stale/mismatched
  standbys bypassed and cleaned; dev/upgrade launches never use wrong-version
  standbys; cold fallback always works if no standby/expired/failed.
- Per-instance isolation on activation (fresh context/workspace/token/socket,
  no state bleed across contexts); bounded pool, cleanup on exit/SIGTERM/no
  leaked standby processes; memory/host-load measured and acceptable.
- Bench evidence (documented metric definition, 5+ runs/medians): warm context
  ready/first usable frame target **≤15 ms median / ≤25 ms max**, cold path
  preserved, restore measured separately (D9). Include host-load/cleanup check
  and compare with cold/restore numbers.
- Tests/scripts under `logic-go/` (and docs/PROTOCOL/README/bench notes):
  warm activation from standby, isolation between two contexts, version-key
  bypass, cold fallback, cleanup/leaks, and all existing v0/v1/socket/unified/
  restore/Dir/Code/host/agent-CLI tests still PASS; canonical contracts and
  cold M1 budget unchanged. No changes to `slice/`/contracts.
