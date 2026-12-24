# M2-T0 — Headless stdio JSON protocol spike

Status: done
Owner: agent

## Goal

Tight, timeboxed (~20 min) protocol spike before the M2 logic-layer bake-off:
expose the existing C slice core over a line-delimited JSON stdio protocol,
reusing the scenario event parser/dispatcher and canonical state/frame emitters,
and verify it against direct scenario mode and `trich-contract.mjs check`. No
socket/auth/container/host changes, no subscriptions, no duplicate logic.

## Deliverables

- `slice/protocol.h` / `slice/protocol.c` and `slice/cli.c` — `trich-slice
  --protocol stdio [--work DIR]`:
  - one JSON request per line on stdin, one JSON response per line on stdout;
  - ops: `open` (`SLICE_EVENT_OPEN`), `apply` (JSON event array mapped through
    the shared `slice_event_from_node` + `slice_apply` path), `save`
    (`SLICE_EVENT_SAVE`), `state` (canonical `.state`/`.frame` text from the
    shared `slice_build_state`/`slice_build_frame` emitters and
    `sx_print_canonical`);
  - structured `{"ok":false,"error":"..."}` errors without exiting; EOF exits 0;
  - `--work DIR` workspace root, temp workspace otherwise (removed on exit).
- `slice/scenario.c`/`scenario.h` — exported shared helpers (`slice_event_from_node`,
  `slice_build_state`, `slice_build_frame`, `slice_ast_to_text`,
  `slice_safe_rel_path`, `slice_work_init`/`slice_work_cleanup`); also fixed
  the `save` event parser so `(save)` and `(save "path")` both match v0.
- `slice/protocol-client.mjs` — stdlib-only Node client driving
  `open-edit-save` over stdio, comparing workspace bytes, point, canonical
  `.state`/`.frame` bytes, and running `trich-contract.mjs check`.
- `slice/README.md` — protocol framing, requests/responses, JSON event array
  shape, transcript/client usage, and M2/M3 mapping.

## Evidence

- Clean build `make -C slice clean && make -C slice`:
  ~1.30 s wall, no warnings.
- `node slice/protocol-client.mjs` → `PASS protocol-client
  open-edit-save` (~0.39 s):
  - `a.txt` bytes == direct scenario == `"alpha\nbeta\n"` (11 bytes);
  - protocol `.state` byte-identical to direct `.state` (394 bytes);
  - protocol `.frame` byte-identical to direct `.frame` (4703 bytes);
  - point == 11 (direct point 11); invalid-op probe returns `ok:false` and the
    process stays alive for the next `state`;
  - `trich-contract.mjs check` on protocol `.state`/`.frame` passes.
- Direct `trich-slice run open-edit-save.scn` PASS; contract check state/frame/
  trace ok; `oracle-bridge.mjs` PASS; `events-all.scn` direct + protocol event
  arrays (`resize`, `command`, `inject shell/lsp`, `save` with path) verified.

Key transcript (full output printed by `protocol-client.mjs`):

```jsonl
> {"op":"open","path":"a.txt"}
< {"ok":true}
> {"op":"apply","event":["key","A->"]}
< {"ok":true}
> {"op":"apply","event":["type","beta\n"]}
< {"ok":true}
> {"op":"apply","event":["key","C-x C-s"]}
< {"ok":true}
> {"op":"save"}
< {"ok":true}
> {"op":"state"}
< {"ok":true,"state":"(state\n  (version 0)\n  ... )\n","frame":"(frame\n  (version 0)\n  ... )\n"}
> {"op":"invalid-op"}
< {"ok":false,"error":"unknown op: invalid-op"}
> {"op":"state"}
< {"ok":true,"state":"...","frame":"..."}
```

(`state`/`frame` values are full canonical text; abbreviated only here.)

## Mapping / limitations

- **M2**: the JSONL request/response boundary plus canonical `.state`/`.frame`/
  `.trace` contracts stay fixed behind the host ABI for the C baseline, Go, and
  TS/QuickJS backends; a backend only accepts the same event ops and emits the
  same canonical artifacts.
- **M3**: the same line-delimited protocol moves from stdio to a per-instance
  Unix socket later; socket transport/isolation/auth are M3 design and not
  part of this spike.
- Protocol emits canonical `state`/`frame`, not a `.trace` (trace remains the
  scenario runner's output; client validates state/frame).
