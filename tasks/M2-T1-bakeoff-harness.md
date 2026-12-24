# M2-T1 — M2 bake-off harness + C slice baseline

Status: done
Owner: agent

## Goal

Build the comparison harness for the M2 logic-layer bake-off and record the
existing C slice (`slice/`) as the baseline backend — do not
discard or bypass it. Backends speak the M2-T0 stdio JSONL protocol and the
v0 scenario/contract formats (`slice/README.md`, `scenarios/README.md`,
`contracts/README.md`).

## Backend contract (all M2 backends)

An executable/binary `BACKEND` supports:

- `BACKEND --protocol stdio [--work DIR]` — M2-T0 line-delimited JSON protocol
  (`open`/`apply`/`save`/`state`), canonical `.state`/`.frame` text identical to
  the C baseline, structured `{"ok":false,"error":"..."}` errors, EOF exits 0.
- `BACKEND run <scenario.scn> [--work DIR] [--state PATH] [--frame PATH] [--trace PATH]`
  — same v0 scenario mode as `trich-slice`: fixtures written to `--work`, events
  applied, canonical `.state`/`.frame`/`.trace` written, `PASS`/`FAIL` output
  and exit status (0 pass / 1 fail / 2 usage).

Reference scenarios (read-only): `scenarios/open-edit-save.scn`,
`host-wayland/search-forward.scn`,
`scenarios/examples/events-all.scn`; oracle fixtures live in
`oracle/fixtures/` and the C oracle bridge is
`slice/oracle-bridge.mjs`.

## Deliverables (files ONLY under `m2/`)

- `bakeoff.mjs` (Node stdlib only):
  - compares a candidate backend against the C baseline
    (`slice/trich-slice`):
    * scenario runs for `open-edit-save.scn`, `search-forward.scn`,
      `events-all.scn`: stdout PASS, saved workspace file bytes, canonical
      `.state`/`.frame`/`.trace` byte-identical to C baseline, and
      `trich-contract.mjs check` on all emitted contract files;
    * protocol mode: spawn candidate `--protocol stdio --work DIR`, drive the
      `open-edit-save` session (open/apply key A->/apply type beta\n/apply key
      C-x C-s/save/state) and a second scenario (e.g. search-forward) over JSONL;
      compare workspace bytes and canonical `.state`/`.frame` bytes against the
      C direct-scenario output; verify an invalid op returns `ok:false` and the
      process stays alive;
    * metrics: build time when `--build-cmd`/`--clean-cmd` given, scenario-mode
      wall/CPU/RSS, protocol session latency/round-trips; keep measurements
      separate and deterministic; prefer existing `bench/bench.mjs`
      methodology where practical;
    * CLI accepts backend name/path, optional build commands, scenario subset,
      `--json PATH`; prints a concise human comparison table and exits nonzero
      on any failed correctness check;
  - backend-agnostic (C baseline default; Go/TS wrappers later).
- `README.md` — harness usage, backend contract, result JSON shape, how to run
  C/Go/TS backends, measurement caveats.
- `results/c-baseline.json` — measured C baseline result (build/scenario/protocol
  metrics + PASS evidence) from running the harness in this container (host
  load noted; no fabricated numbers).
- Keep `slice/` untouched; C baseline is consumed as-is.

## Constraints

- Files only under `m2/` (plus new files inside it). Do not modify
  `slice/`, `contracts/`, `scenarios/`, `oracle/`, `bench/`, `host-wayland/`,
  `bin/`, `LEDGER.md`, `STATUS.md`, `DECISIONS.md`, or Electron Bred.
- Node stdlib only; no npm installs; keep runs fast and low-load.
- Commit on the task branch with `M2-T1` in the message; report commit/files,
  exact commands/results, C baseline metrics, and any limitations.
