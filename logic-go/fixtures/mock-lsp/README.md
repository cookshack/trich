# Mock stdio LSP fixture (test-only, todo 069)

`server.mjs` is a self-contained Node stdio JSON-RPC language server used only
by deterministic headless tests (`symbol-lsp-check.mjs`, Go `lsp_test.go`); it
is not a runtime dependency of the service and requires no npm packages.

Modes (`--mode MODE` or `MOCK_LSP_MODE`, default `ok`):

- `ok`: full initialize capabilities; scans tracked `didOpen`/`didChange`
  documents plus supported files under the advertised workspaceFolders for
  definitions, references (`includeDeclaration` honoured) and workspace
  symbols. Unsaved buffer text shadows disk while open.
- `empty`: initialize succeeds, definition/references/workspace-symbol return
  empty results.
- `unsupported`: initialize advertises `{}` capabilities and methods return
  JSON-RPC `-32601`.
- `hang`: no initialize response when `--hang-stage init` (default), or no
  first query response when `--hang-stage request`.
- `crash`: `process.exit(2)` on initialize (`--crash-stage init`, default) or
  on the first query (`--crash-stage request`).
- `deny`: initialize returns JSON-RPC error `-32603`; queries return errors.

Test harness options (all optional, absolute/relative paths chosen by tests):

- `--pid-file PATH`: write the mock server PID (orphan/cleanup checks).
- `--child-pid-file PATH`: spawn a grandchild Node process in the same process
  group and write its PID (process-group kill checks).
- `--env-out PATH`: write JSON booleans/values for sentinel env keys to verify
  service env filtering (`LSP_SECRET_SENTINEL`/`LSP_PASSWORD_SENTINEL`/
  `TRICH_TOKEN` absent, explicit safe config env present).
- `--stderr-text TEXT`: write a sentinel line to stderr (service must discard
  stderr and never log/propagate it).

The fixture honours `shutdown`/`exit`, ignores notifications (including
`initialized`, `$/cancelRequest`, `textDocument/didOpen`/`didChange` updates are
stored), and only emits Content-Length framed JSON-RPC on stdout.

Optional real-server smoke (`lsp-real-smoke.mjs`) uses `/usr/bin/clangd`
(provisioned here as Debian clangd 14.0.6) and is documented in
`../../README.md` / `../../PROTOCOL.md`; it is not wired into `test.sh`.
