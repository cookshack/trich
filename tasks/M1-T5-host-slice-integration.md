# M1-T5 — Host + slice integration vertical slice

Status: done
Owner: agent

## Goal

Wire the headless slice core (`slice/`) into the direct-Wayland host
(`host-wayland/`) so the native window actually shows and edits a
buffer for the M1/M4 single-file edit + search + save workflow, and prove it
under headless Weston with a scenario and real rendered frames.

Read `VISION.md`, `AGENTS.md`, `DECISIONS.md` (D13/D15), `LEDGER.md`,
`task` cards M1-T2/M1-T4, `host-wayland/README.md`, `slice/README.md`,
`slice/trich_slice.h`, `scenarios/README.md`, `contracts/README.md`, and
`bench/PROPOSED-BUDGETS.md`.

## Deliverables

- Integrate the slice core API into the Wayland host build (link
  `trich_slice.c`/`sexpr.c` or a clean core library; avoid duplicate state or
  copy-paste editor logic). Keep the host's font/shaping/rendering path.
- Host window now renders the active buffer instead of only `--text`:
  - monospaced text rows from the core buffer with point/cursor indication,
    top bar/title and bottom echo/status line; handle resize/scroll minimally
    for a single-file slice;
  - keyboard input through the existing xkbcommon/Wayland path feeds the core
    (insert/type, Enter/Tab, Backspace/Delete, movement, incremental search,
    prompt open `C-x C-f`, save `C-x C-s`, undo/redo, quit); echo/messages from
    the core appear in status;
  - CLI can open a file argument (`trich-host FILE`, matching the Electron
    M4 dogfood start) and still keeps `--exit-after-ready`/`--ppm`/timing marks.
- Headless deterministic proof under Weston (no wl_seat in this container):
  - add a host scenario/test mode that feeds the same scenario events into the
    core while presenting real rendered frames (e.g. `--scenario FILE --work DIR
    --frame/--state/--trace/--ppm ...` or a test script driving core events
    through the host's own event path);
  - `make check`/test script under `host-wayland/` must start
    headless Weston, run the `open-edit-save` scenario (and ideally
    `search-forward`) through host+core, verify expectations, rendered ink
    pixels/PPM for the actual buffer, timing stages, and clean up;
  - if the core's `--frame` output is still the minimal contract grid, keep it
    validator-clean or clearly separate the rendered host frame from contract
    state/trace; document what is compared to the oracle.
- Keep builds fast (<2 s host build, slice build) and deterministic; no new
  dependencies, no SDL3/GL, no lingering weston/child processes.
- `README.md`/integration notes with build/run/demo commands, timings, and
  remaining real-display verification items (mixed-DPI, frameless controls,
  real seat/keys/clipboard/touch on h/g).

## Constraints

- Scope: edits under `host-wayland/` and `slice/` only
  (plus new files inside those dirs). Do not modify `contracts/`, `oracle/`,
  `scenarios/`, `host/`, `LEDGER.md`, `STATUS.md`, or `DECISIONS.md`; report
  evidence to the lead.
- Keep the slice core event/state API cleanly separated from Wayland so the M2
  logic-layer bake-off can later replace it behind the same host ABI.
- No broad feature expansion beyond the single-file edit/search/save slice.

## Acceptance

`make` builds host+core quickly; headless Weston integration test passes
`open-edit-save` with rendered buffer pixels/timings; `trich-slice` standalone
scenario/oracle checks still pass; report commit hash, commands, timings,
rendered evidence, and remaining host-verification items.
