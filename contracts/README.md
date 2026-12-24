# Contract tooling

Standalone Node ESM implementation of the text-contract validator,
pretty-printer, and stub replay runner for Trich. It uses only the
Node standard library and does not lock the M2 logic-layer choice (Q2).

Format specification, examples, evolution rules, and redaction rules live in
[`../scenarios/README.md`](../scenarios/README.md).

## Files

- `trich-contract.mjs` — CLI: `validate`, `fmt`, `check`, `replay`, `help`
- `sexpr.mjs` — S-expression lexer/parser, AST constructor helpers, canonical
  pretty-printer with 1-based line/column positions
- `validate.mjs` — format schemas v0, deterministic-ordering checks, reference
  checks, redaction scanning
- `replay.mjs` — deterministic stub editor and trace generator; oracle backend
  is unavailable until M0-T1 installs its driver

## Usage

From the repository root:

```sh
node contracts/trich-contract.mjs check \
  scenarios/open-edit-save.scn \
  scenarios/examples

node contracts/trich-contract.mjs validate \
  scenarios/open-edit-save.scn \
  scenarios/examples

node contracts/trich-contract.mjs fmt \
  scenarios/open-edit-save.scn

node contracts/trich-contract.mjs fmt --write \
  scenarios/open-edit-save.scn \
  scenarios/examples

node contracts/trich-contract.mjs replay \
  scenarios/open-edit-save.scn

node contracts/trich-contract.mjs replay \
  scenarios/open-edit-save.scn \
  --trace scenarios/examples/open-edit-save.trace

# Intentionally malformed examples must fail with structured errors.
node contracts/trich-contract.mjs validate \
  scenarios/malformed/bad.scn
```

The script is also executable directly:
`contracts/trich-contract.mjs ...`.

## Behaviour

- Format detection from extension: `.scn` (scenario), `.state` (state),
  `.frame` (frame), `.trace` (trace). Override with
  `--format scenario|state|frame|trace`.
- Directories are walked recursively for those extensions, sorted.
- `validate` prints `ok <path> (<format>)` per valid file.
- `fmt` prints one file to stdout; `fmt --write` rewrites changed files;
  `fmt --check` fails if bytes are not canonical (`E_FMT_NOT_CANONICAL`).
  Formatting is whitespace-only and strips comments; ordering validation is
  separate and is not auto-sorted.
- `check` validates and verifies canonical formatting in one pass.
- Errors are structured and line-oriented on stderr:
  `<path>:<line>:<col>: error[<CODE>]: <message>`.
- Exit status: `0` success, `1` validation/format/replay failure, `2` CLI usage.
- `replay` defaults to `--backend stub`. `--backend oracle` returns
  `REPLAY_BACKEND_UNAVAILABLE` until M0-T1 provides the oracle driver.
  `--trace PATH` writes a canonical `.trace`; `--trace -` writes only the trace
  to stdout.

## Current limitations

- v0 is strict: unknown record kinds/fields and versions other than 0 are
  rejected rather than ignored.
- `fmt` does not preserve comments.
- State/frame/trace ordering must already be canonical for validation; `fmt`
  only canonicalizes whitespace/indentation.
- Frame cell widths count Unicode code points, not terminal/display columns.
- Stub replay implements only the small key/command model documented in
  `../scenarios/README.md`; it does not interpret shell/LSP payloads.
