# M2-T2 — Go logic backend (M2 bake-off)

Status: done
Owner: agent

## Goal

Implement the trich vertical-slice logic layer in Go behind the same
M2-T0 protocol and scenario/contract interface as the C slice baseline. The
existing C slice stays as the baseline; do not modify it.

## Toolchain / environment

- Go 1.27.5 is provisioned locally at `/home/matt/tools/m2/go/bin/go` (not in
  PATH by default; use that path or add its bin dir in the wrapper). Go
  standard library only; no network/module downloads; no cgo required for the
  headless logic backend.
- Read-only references: `slice/README.md`, `slice/`
  C source (`trich_slice.c`, `scenario.c`, `sexpr.c`, `protocol.c`),
  `scenarios/README.md`, `contracts/trich-contract.mjs`.

## Deliverables (files ONLY under `logic-go/`)

- Go module (stdlib only; `go.mod` module name local) implementing:
  - `--protocol stdio [--work DIR]`: identical line-delimited JSON protocol to
    M2-T0 (`open`/`apply`/`save`/`state`; JSON event arrays mapped to scenario
    events; canonical `.state`/`.frame` text byte-identical to C baseline;
    structured errors without exiting; EOF exits 0). Relative path safety and
    workspace handling (`--work`, temp workspace otherwise) match the C slice.
  - `run <scenario.scn> [--work DIR] [--state PATH] [--frame PATH] [--trace PATH]`:
    parse v0 scenarios/fixtures/events/expectations, apply events with the same
    semantics as the C slice, emit canonical `.state`/`.frame`/`.trace` byte-
    identical to the C baseline, print `PASS <name> events=N expectations=M`
    (and structured `FAIL`/errors on failure), exit 0/1/2.
  - Cover all event forms/keys/commands used by existing scenarios and oracle
    fixtures (`open-edit-save.scn`, `host-wayland/search-forward.scn`,
    `examples/events-all.scn`, and the oracle `open-edit-save`/
    `search-forward`/`open-file-prompt` flows): open/key/type/save/resize/
    inject/command; buffer/line movement, insert, Enter/Tab, backspace/delete,
    undo/redo, search/prompt-open, set-mark, set-point, echo, quit, save,
    prompt open; `C-x` prefix, control/meta keys and literal insertion. Aim
    for full parity with the C slice on its documented command/key set.
- Wrapper/build (`Makefile` and/or `trich-service` shell wrapper) that builds
  the Go binary on demand and runs it; build must be fast (`go build`, no
  network). Include tests/scripts under `logic-go/` for protocol + scenarios +
  contract checks.
- Acceptance in this container:
  - byte-identical `.state`/`.frame`/`.trace` and saved files vs C baseline for
    `open-edit-save.scn`, `search-forward.scn`, `events-all.scn`; contract
    `check` PASS on all emitted files;
  - protocol session driving `open-edit-save` (and a second scenario) PASS
    with canonical state/frame matching direct scenario output, point/file
    matching, invalid-op error behavior;
  - report build time, scenario/protocol timings, RSS, test evidence, and
    limitations.

## Constraints

- Files ONLY under `logic-go/` (new dir; plus files inside it). Do
  not modify `slice/`, `m2/`, `contracts/`, `scenarios/`, `oracle/`, `bench/`,
  `host-wayland/`, `bin/`, `LEDGER.md`, `STATUS.md`, `DECISIONS.md`, or
  Electron Bred.
- No network deps/vendored modules; Go stdlib only. Keep builds/tests modest
  for host load.
- Commit on the task branch with `M2-T2` in the message; report commit/files,
  commands/results, timings, iteration notes, and blockers.
