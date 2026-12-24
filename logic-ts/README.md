# Native-next TS/QuickJS logic backend (M2-T3)

Plain TypeScript/JavaScript ES modules running on QuickJS 2025-09-13 behind the
same M2-T0 CLI, scenario, canonical text contract, and stdio protocol interface
as the C slice baseline (`slice/`). The C slice is untouched and
remains the reference baseline. No npm dependencies, Node APIs, or transpiler
are used by the backend; only QuickJS's built-in `std` and `os` modules.

## Files

- `trich-service-ts` — executable shell wrapper (uses `QJS`, default
  `/home/matt/tools/m2/quickjs-2025-09-13/qjs`; clear error if missing;
  invokes `qjs trich-service.mjs "$@"`).
- `trich-service.mjs` — CLI entry point:
  - `run <scenario.scn> [--state PATH] [--frame PATH] [--trace PATH]`
  - `--protocol stdio`
  - `--help`
- `lib/utf8.mjs` — UTF-8 encode/decode, byte-offset movement, byte search and
  comparison. Buffer text is held as byte arrays; invalid UTF-8 bytes round-trip
  through a surrogateescape mapping so emitted files stay byte-identical to C
  even when a byte offset splits a multibyte code point.
- `lib/fs.mjs` — `std`/`os` file and directory helpers, process-cwd workspace
  resolution, stderr/stdout byte-exact writers with per-line flushes.
- `lib/sexpr.mjs` — S-expression AST, parser, and canonical v0 pretty-printer
  (72-column wrap heuristic, same as `sexpr.c` / `contracts/sexpr.mjs`).
- `lib/json.mjs` — minimal JSON parser/writer matching `protocol.c` (including
  raw number tokens, duplicate-key first-wins lookup, and structured errors).
- `lib/slice.mjs` — editor core: buffers, point/mark, insert/delete, undo/redo,
  movement, incremental search, minibuffer prompt, echo, save/open, quit,
  command/key dispatch, effects and diffs; ported from `trich_slice.c`.
- `lib/scenario.mjs` — canonical `.state`, `.frame`, `.trace` builders,
  expectation evaluator, fixture/event/expect scenario runner.
- `lib/protocol.mjs` — line-delimited JSON stdio protocol server.
- `test.sh` — builds the C baseline into a temp dir, compares the three
  acceptance scenarios byte-for-byte (stdout/stderr/state/frame/trace/saved
  worktree), runs contract `check`, then runs oracle-flow and protocol tests.
- `protocol-test.mjs` — Node test-only harness driving `--protocol stdio`
  across `open-edit-save`, `search-forward`, and `events-all`: workspace bytes,
  canonical state/frame parity against direct scenario mode and C baseline,
  point offsets, structured error probes plus liveness, contract check.
- `oracle-test.mjs` — Node test-only harness translating the recorded oracle
  JSON scenarios (`open-edit-save`, `search-forward`, `open-file-prompt`) into
  v0 scenarios, checking C parity and modeled fixture fields. The recorded
  `open-file-prompt` `../work/prompt.txt` path is checked as a documented slice
  limitation; a workspace-relative `C-x C-f` equivalent opens the fixture.
- `Makefile` — `check`/`test` run `test.sh`; `clean` is a no-op.

## Usage

```sh
mkdir -p /tmp/opencode/ts-work
(cd /tmp/opencode/ts-work && "$OLDPWD/logic-ts/trich-service-ts" \
  run "$OLDPWD/scenarios/open-edit-save.scn" \
  --state /tmp/opencode/open-edit-save.state \
  --frame /tmp/opencode/open-edit-save.frame \
  --trace /tmp/opencode/open-edit-save.trace)

node contracts/trich-contract.mjs check \
  /tmp/opencode/open-edit-save.state \
  /tmp/opencode/open-edit-save.frame \
  /tmp/opencode/open-edit-save.trace

(cd /tmp/opencode/ts-work && printf '%s\n' \
  '{"op":"open","path":"a.txt"}' \
  '{"op":"apply","event":["key","A->"]}' \
  '{"op":"apply","event":["type","beta\n"]}' \
  '{"op":"apply","event":["key","C-x C-s"]}' \
  '{"op":"state"}' |
  "$OLDPWD/logic-ts/trich-service-ts" --protocol stdio)

make -C logic-ts check
```

`QJS=/path/to/qjs` and `CC=cc` override the toolchain paths for the wrapper and
tests. The QuickJS binary is not committed.

## Supported behaviour

- Events: `open`, `key`, `type`, `save` (optional path), `resize`, `inject`
  (`shell`/`lsp`, recorded effects only), `command`, `quit`.
- Keys/commands: all behaviour in `slice/README.md` — `C-f/B/n/p/a/e`,
  `A-<`/`A->`/`M-<`/`M->`/`Home`/`End`, `Backspace`/`BS`, `Delete`/`C-d`,
  `Enter`/`RET`/`Return`/`C-m`, `Tab`/`C-i`, `C-x C-s` save, `C-x C-f` prompt
  open, `C-x u`/`C-/`/`C-z` undo, `C-x C-r`/`C-x r`/`M-/` redo, `C-s` search,
  `C-g`/`Escape`/`Esc` cancel/keyboard-quit, `C-space`/`C-@`/`M-@` set-mark,
  `C-x C-c` quit, literal printable insertion; commands `buffer start/end`,
  `line start/end`, movement, `save`, `open`, `undo`, `redo`, `search`,
  `prompt-open`, `echo`, `quit`, `set-mark`, `set-point`, `delete-backward`,
  `delete-char`, `newline`, `insert`, `insert-tab`.
- Canonical `.state` / `.frame` / `.trace` output and saved files match the C
  baseline byte-for-byte on the acceptance scenarios, oracle flows, and
  differential probes (including prompt cancel/accept, search failure, undo/redo,
  marks, multi-buffer sorting, resize, inject, unicode, and error paths).
- Protocol requests `open`/`apply`/`save`/`state` with `{"ok":true}`,
  `{"ok":false,"error":"..."}` structured errors, per-line flushed output, and
  EOF exit 0. Process-cwd workspace handling and relative-path checks match C.

## Test evidence

`make -C logic-ts check` passes:

- `open-edit-save.scn`, `host-wayland/search-forward.scn`,
  `examples/events-all.scn`: stdout/stderr, `.state`, `.frame`, `.trace`, and
  saved workspace files byte-identical to a freshly compiled C baseline;
  contract `check` PASS on all emitted files.
- Failing-expectation scenario: exit 1 and identical structured
  `REPLAY_EXPECT_FAILED` stderr to C.
- Oracle flows: `open-edit-save` (point 11), `search-forward` (point 13),
  `open-file-prompt` (recorded `../work` path C-parity limitation plus relative
  prompt-open point 0) — TS/C byte parity.
- Protocol sessions: `open-edit-save` (11 requests, 4 error probes including
  malformed JSON and invalid event/op, point 11), `search-forward` (5 requests,
  point 13), `events-all` (10 requests, point 2); `.state`/`.frame` match direct
  scenario and C baseline byte-for-byte; workspace bytes match; contract check
  PASS.

## Performance (honest, includes QuickJS startup/interpretation)

Measured in this container with a minimal C `fork`/`exec`/`wait4` launcher,
warm page cache, 2 batches of 7 trials (median for the second batch; ranges
cover both batches). Wall/CPU include the shell wrapper, QuickJS binary startup,
module parsing/compilation, and execution; RSS is `wait4` max RSS (KiB) of the
whole child process. Protocol batch drives 5 JSONL requests
(`open`/`key A->`/`type beta\n`/`key C-x C-s`/`state`) for `open-edit-save`.

| Case | Wall median (min–max) | CPU median | Max RSS |
| --- | --- | --- | --- |
| `qjs -e 0` (QuickJS startup only) | 2.3–3.8 ms | 2.1–3.5 ms | ~2.5 MiB |
| `trich-service-ts --help` (wrapper + qjs + module load) | 33–36 ms (31–39 ms) | 33–36 ms | ~3.1 MiB |
| Scenario `open-edit-save` (TS/QuickJS) | 57–69 ms (43–79 ms) | 57–69 ms | ~3.4 MiB |
| Scenario `open-edit-save` (C baseline) | 4.1–4.2 ms (4.1–4.4 ms) | 3.9–4.0 ms | ~1.5 MiB |
| Protocol `open-edit-save` batch (TS/QuickJS) | 60–64 ms (44–84 ms) | 60–64 ms | ~3.4 MiB |
| Protocol `open-edit-save` batch (C baseline) | 1.7–3.9 ms (1.7–4.8 ms) | 1.6–3.6 ms | ~1.6 MiB |

Shared-host jitter is visible in the ranges; the dominant QuickJS cost is module
load/interpretation (~30 ms) plus ~20–30 ms scenario/protocol execution, versus
~4 ms total for the compiled C slice. Startup/memory stay small (~3.4 MiB max
RSS) in these one-shot measurements.

## Limitations

- Carries the C slice's model limitations unchanged: one pane/tab, no
  selections/kill-ring, minimal workspace-relative `C-x C-f` prompt (no
  `..` resolution or dir listing), shell/LSP inject payloads recorded only,
  case-sensitive incremental search, byte-offset positions, no LSP/shell
  integration.
- Plain JS source rather than type-checked TypeScript; no transpiler or npm
  dependencies are used, matching the QuickJS-only constraint.
- `open-file-prompt`'s recorded oracle path `../work/prompt.txt` is rejected by
  the slice's relative-path safety exactly as in C (the prompt still closes);
  the workspace-relative prompt-open flow works.
- Protocol line parsing uses QuickJS `getline`; arbitrarily large single lines
  are limited by available memory (no streaming tokenizer).
- Invalid UTF-8 bytes are preserved via surrogateescape for byte-exact output;
  operations that explicitly split a UTF-8 sequence still behave as C's
  byte-oriented edits rather than validating UTF-8.
