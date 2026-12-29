# Native slice core (M1-T4 / M2-T0)

Headless vertical-slice core and deterministic scenario runner for
Trich. Pure C (libc only), no Wayland/display, no JS logic layer.
It implements the M1/M4 single-file edit + search + save workflow behind a
small event/state API so the M1-T2 host can later drive it. M2-T0 adds a
line-delimited JSON stdio protocol over the same core/event/state path.

## Files

- `trich_slice.h` — event/state API (events: open/key/type/save/resize/inject/
  command/quit; state accessors: buffers, point/mark/overwrite, prompt,
  search, echo, viewport, quit; `slice_open_text` for host scratch/new
  buffers).
- `trich_slice.c` — core editor state and event application (open, insert,
  enter/tab, backspace/delete, char/line movement, undo/redo, incremental
  search, minimal `C-x C-f` prompt, save, echo, quit, `set-point`/`complete`
  commands, line sorting (`sort buffer lines`/`sort lines`), overwrite mode
  (`toggle overwrite` / `Insert`: per-buffer transient mode with UTF-8
  per-code-point overwrite, EOL/CRLF insert fallback, selection/newline/paste
  parity matching Go), and local dabbrev
  completion (`A-/`, bounded/scoped/cycling with
  `word empty`/`That's all` echo; `M-/` remains redo) plus resolved command,
  effect, and diff records for traces; todo 134 clears stale prior echo after
  key/type/command/save events unless the handler explicitly sets/reasserts a
  new echo (one `echo` diff), matching Go `logic-go/core.go` transient input
  clearing.
- `sexpr.h` / `sexpr.c` — S-expression parser and canonical v0 printer matching
  `contracts/sexpr.mjs` (72-column wrap rules).
- `scenario.h` / `scenario.c` — shared v0 scenario runner (fixtures, events,
  expectations, canonical `.state`, `.frame`, `.trace` emitters) with an
  optional apply callback so the Wayland host can drive the same scenario
  through its own frame-presenting event path. Also exports the shared helpers
  used by protocol mode: `slice_event_from_node`, `slice_build_state`,
  `slice_build_frame`, `slice_ast_to_text`, `slice_safe_rel_path`, and
  `slice_work_init`/`slice_work_cleanup`.
- `protocol.h` / `protocol.c` — M2-T0 headless line-delimited JSON protocol
  (`--protocol stdio`), reusing the scenario event parser and canonical
  state/frame builders rather than duplicating them.
- `cli.c` — thin `trich-slice` CLI over `scenario.c` and `protocol.c`.
- `oracle-bridge.mjs` — runs the native core on the M0-T1 `open-edit-save`
  oracle scenario and checks the recorded fixture fields.
- `protocol-client.mjs` — M2-T0 Node client (stdlib only) that drives
  `open-edit-save` over stdio and compares workspace bytes, canonical
  `.state`/`.frame`, point, and contract `check` against direct scenario mode.
- `Makefile` — builds `trich-slice` (clean build ~0.9–1.3 s on the dev host).

## Build and verify

From the repository root:

```sh
make -C slice

rm -rf /tmp/opencode/trich-slice-check && mkdir -p /tmp/opencode/trich-slice-check/work
(cd /tmp/opencode/trich-slice-check/work && "$OLDPWD/slice/trich-slice" \
  run "$OLDPWD/scenarios/open-edit-save.scn" \
  --state /tmp/opencode/trich-slice-check/open-edit-save.state \
  --frame /tmp/opencode/trich-slice-check/open-edit-save.frame \
  --trace /tmp/opencode/trich-slice-check/open-edit-save.trace)

node contracts/trich-contract.mjs check \
  /tmp/opencode/trich-slice-check/open-edit-save.state \
  /tmp/opencode/trich-slice-check/open-edit-save.frame \
  /tmp/opencode/trich-slice-check/open-edit-save.trace

node slice/oracle-bridge.mjs

# M2-T0 stdio protocol spike: prints the JSONL transcript and PASS/FAIL.
node slice/protocol-client.mjs
```

The event scenario example `scenarios/examples/events-all.scn`
also runs and validates. A failed scenario expectation exits nonzero and prints
structured `REPLAY_EXPECT_FAILED` errors.

## CLI

```
trich-slice run <scenario.scn> [--state PATH] [--frame PATH] [--trace PATH]
trich-slice --protocol stdio
trich-slice --help
```

- The process current directory is the fixture/save workspace for both
  scenario and stdio mode (there is no workspace flag).
- `--state`, `--frame`, `--trace` choose output paths; defaults are
  `./<scenario-name>.state`, `.frame`, `.trace`.
- Exit status: `0` pass, `1` scenario/expectation/parse failure, `2` CLI usage.
- Output is deterministic: no timestamps/PIDs, relative workspace paths only,
  sorted state/frame/records, canonical whitespace.

## Stdio protocol (M2-T0)

`trich-slice --protocol stdio` is headless and line-delimited:
stdin carries one JSON request object per line, stdout writes exactly one JSON
response object per line (flushed), and EOF exits `0`. No socket, timestamps,
or randomness are involved. Per-request errors return `{"ok":false,"error":"..."}`
and the process stays alive for the next line; malformed JSON likewise returns
a structured error. The process current directory is the workspace root and
saved files stay there.

Requests:

| Request | Behaviour |
| --- | --- |
| `{"op":"open","path":"a.txt"}` | `SLICE_EVENT_OPEN` via `slice_apply`; relative path validation is the same as scenario `(open ...)`. |
| `{"op":"apply","event":[...]}` | Event array converted to the scenario event node and dispatched via the shared `slice_event_from_node` + `slice_apply` path. |
| `{"op":"save"}` / `{"op":"save","path":"a.txt"}` | `SLICE_EVENT_SAVE` via `slice_apply`; omitted path uses the current buffer name as in scenario `(save)`. |
| `{"op":"state"}` | Canonical state and frame text from `slice_build_state` / `slice_build_frame` printed with `sx_print_canonical` (same emitters as scenario mode). |

Responses are `{"ok":true}` for successful open/apply/save, structured
`{"ok":false,"error":"..."}` on failure, and for `state`:

```json
{"ok":true,"state":"(state\n  (version 0)\n  ...)\n","frame":"(frame\n  ...)\n"}
```

The `state` and `frame` values are the exact canonical `.state` / `.frame` file
bytes (JSON-string-escaped); write them unchanged to files for contract checks.

JSON event shape (array form): the first element is the event name string and
the remaining elements are strings or numbers, mapping 1:1 onto the scenario
event forms:

| Scenario event | JSON `event` array |
| --- | --- |
| `(open "a.txt")` | `["open","a.txt"]` |
| `(key "A->")` | `["key","A->"]` |
| `(type "beta\n")` | `["type","beta\n"]` |
| `(save)` / `(save "a.txt")` | `["save"]` / `["save","a.txt"]` |
| `(command "buffer start")` | `["command","buffer start"]` |
| `(command "set-point" 0)` | `["command","set-point",0]` |
| `(resize 60 20)` | `["resize",60,20]` |
| `(inject shell "sh-1" "build ok\n")` | `["inject","shell","sh-1","build ok\n"]` |
| `(inject lsp "lsp-1" "method" "{}")` | `["inject","lsp","lsp-1","method","{}"]` |

Example session (run in a directory containing `a.txt` = `alpha\n`):

```jsonl
{"op":"open","path":"a.txt"}
{"op":"apply","event":["key","A->"]}
{"op":"apply","event":["type","beta\n"]}
{"op":"apply","event":["key","C-x C-s"]}
{"op":"state"}
```

`protocol-client.mjs` spawns this protocol in one temp workspace, writes the
fixture, drives `open-edit-save` (plus an explicit `save`, `state`, and an
invalid-op probe), runs direct `trich-slice run` in a second workspace, checks
workspace bytes == `"alpha\nbeta\n"`, byte-identical `.state`/`.frame`, matching
point (`11`), and runs
`node contracts/trich-contract.mjs check <protocol.state> <protocol.frame>`.

### Mapping to M2 backends and M3 sockets

- **M2 backends:** this JSONL request/response boundary plus the canonical
  `.state`/`.frame`/`.trace` contracts stays the same while the implementation
  behind the host ABI can be the C baseline, Go, or TypeScript/QuickJS. A
  backend only has to accept the same event operations and emit the same
  canonical text/files; no host or client logic changes.
- **M3 boundary:** the same line-delimited JSON protocol moves from stdio to a
  per-instance Unix socket later, preserving the request/response lines and
  contract artifacts. Socket transport, per-instance isolation, and auth are
  M3 design and deliberately not part of this M2-T0 spike.

Supported scenario events: `open`, `key`, `type`, `save` (optional path),
`resize`, `command` (`buffer start/end`, `line start/end`, movement, `save`,
`open`, `undo`, `redo`, `search`, `prompt-open`, `echo`, `quit`, `set-mark`,
`unset-mark`, `mark-exchange`, `copy`, `cut`, `cut-line`/`kill-line`, `yank`,
`yank-text`, `yank-roll`, `delete next word`, `delete previous word`,
`capitalize word`, `lowercase word`, `uppercase word`, `transpose words`,
`transpose chars`, `clear`, `set-text`, `delete-backward`, `delete-char`,
`newline`, `insert-tab`), and `inject`
(shell/LSP recorded as an effect only; payloads are not interpreted). Fixtures
are written before events; expectations are `buffer contains/equals` and
`file exists/contains/equals` against the real workspace files.

Keys include `C-f`/`C-b`/Left/Right character motion and
`A-b`/`M-b`/`A-f`/`M-f` word motion, `A-<`/`A->`/`M-<`/`M->`/`Home`/`End`,
`Backspace`/`BS`, `Delete`/`C-d`, `Enter`, `Tab`, `C-x C-s` save,
`C-x C-f` prompt open, `C-s` incremental search, `C-x u`/`C-/`/`C-z` undo,
`C-x C-r`/`C-x r`/`M-/` redo, `C-g` cancel, `C-space`/`C-@`/`M-@` toggle
mark, `A-w`/`M-w` copy, `C-w` cut region, `C-k` cut line with kill-ring
coalescing, `C-y` yank, `A-y`/`M-y` yank roll, `C-x C-x` mark exchange,
`A-d`/`A-Delete` delete next word, `A-Backspace`/`A-BS` delete previous word,
`A-c`/`A-l`/`A-u` case word, `A-t` transpose words, `C-x t` transpose chars,
and literal single-character insertion. The `set-point` command takes
a byte offset for host pointer clicks. The C core mirrors the Go editor
convenience commands (todo 087) so the host's window-owned transient prompt
editor buffers share one editor keymap/command set with editable buffers.

`scenario.c` is shared with `host-wayland/`; the host links
`trich_slice.c`, `sexpr.c`, and `scenario.c` directly (no duplicate editor state
or scenario implementation).

## Oracle bridge

`node slice/oracle-bridge.mjs` translates the recorded
`oracle/scenarios/open-edit-save.json` steps into a v0 scenario, runs
`trich-slice`, and compares against `oracle/fixtures/open-edit-save.json`:

Compared:
- current buffer `name`, `mode`, `modified`, `text`
- saved workspace file `a.txt` content
- `point.offset` plus derived `line`, `col`, `lineText`
- `echo` (`Saved`) via the frame status row/echo text

Intentionally not compared yet (documented limitation):
- full `frameText` and rendering/layout details — frame text/rendering belongs
  to the host backend; the `.frame` here is a minimal contract-clean grid.
- the other Electron startup buffers (`home`, `Messages`, `Welcome`), cwd/dir
  paths, multi-layout panes, and `search: null`.
- wider editor semantics: multiple panes/tabs, dir buffers, selections and
  kill-ring, real LSP/shell integration, wide-character display cells,
  multi-key prefix maps beyond the vertical slice, and session restore.

Positions are byte offsets into the buffer text (ASCII matches JS indices; UTF-8
movement steps by codepoint boundary). Buffer mode is emitted as `"text"`.
Prompt open is minimal: a single minibuffer path relative to the workspace,
without the Electron dir-buffer listing or `..` path resolution. Incremental
search is case-sensitive and places point at the end of the first match.
Only one pane/tab is modelled; opening a new path adds a buffer and makes it
current.
