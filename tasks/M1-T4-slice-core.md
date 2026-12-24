# M1-T4 — Minimal native slice core + scenario bridge

Status: done
Owner: agent

## Goal

Build the headless native vertical-slice core for M1 under `slice/`
(new directory), independent of Wayland/rendering, so it can later be driven by
the M1-T2 host through a small event/state API. It must run deterministic
scenario scripts, emit canonical state/frame/trace artifacts, and match the
recorded Electron oracle for the `open-edit-save` workflow.

Read `VISION.md`, `AGENTS.md`, `DECISIONS.md` (D7/D10/D15), `LEDGER.md`,
`scenarios/README.md`, `contracts/README.md`, `scenarios/open-edit-save.scn`,
`scenarios/examples/`, `oracle/scenarios/open-edit-save.json`,
`oracle/fixtures/open-edit-save.json`, and `tasks/M0-T4-text-contracts.md`.

## Deliverables (all under `slice/`)

- A small C core/library + CLI (`trich-slice` or similar) with a clear header
  API separating events/state from the CLI: open file, buffer text, point/mark,
  key/insert/enter/tab/backspace/delete, line/char movement (`C-f/B/n/p/a/e`,
  `A-<`/`A->` or `C-e` as needed), undo/redo, incremental search (`C-s`),
  prompt open (`C-x C-f` minimal), save (`C-x C-s`), echo/messages, quit. Keep
  it to the M1/M4 vertical slice — no broad feature surface.
- A deterministic scenario runner that accepts the existing text scenario
  format (`scenarios/open-edit-save.scn` at minimum; handle the
  events used there and the examples where practical) with a temp workspace,
  feeding events directly into the core and emitting:
  - canonical `.state`, `.frame`, and `.trace` files that pass
    `node contracts/trich-contract.mjs check ...` (align with the
    T4 schemas; if a schema detail is ambiguous, document it and keep output
    validator-clean);
  - a concise pass/fail line and nonzero exit on expectation mismatch;
  - optional `--trace PATH`, `--state PATH`, `--frame PATH`, `--work DIR`.
- An oracle bridge/check (small Node script or C/CLI option is fine) that runs
  the native core on the M0-T1 oracle `open-edit-save` scenario and verifies the
  important fields match `oracle/fixtures/open-edit-save.json` (current buffer
  name/modified/text, saved file content, point where captured). Document
  which oracle fields are intentionally not compared yet (frame text/rendering
  comes from the host backend).
- `Makefile` (build < 1 s ideally) and `README.md` with usage, commands, and
  limitations.

## Constraints

- Pure C (libc only or tiny system libs); no Wayland/display, no Go/JS logic
  layer yet (M2 bake-off chooses that); no edits outside `slice/`.
  Do not modify `contracts/`, `scenarios/`, `oracle/`, `LEDGER.md`,
  `STATUS.md`, or `DECISIONS.md`; report evidence to the lead.
- Keep deterministic output (sorted state/frame fields, fixed temp path
  sanitization, no timestamps/PIDs/secrets).
- Focus on the vertical slice; do not implement Code/LSP/Dir/VC or broad modes.

## Acceptance

`make` builds; native scenario run passes on `scenarios/open-edit-save.scn`
with validator-clean state/frame/trace; oracle bridge confirms
`open-edit-save` match against the recorded fixture; report commit hash,
commands, evidence, and limitations.
