# M0-T3 — Native host spike

Status: done
Owner: agent

## Goal

Prove the native host stack can create a window, shape/render real text from
system fonts, receive key input, and exit, while collecting a startup breakdown.

## Deliverables

- Minimal host program under `host/` (C or Zig; no heavy crate
  graph) that:
  - opens an X11 or Wayland window on the host machine,
  - links system `fontconfig`, `freetype`, `harfbuzz` (and window libs; check
    whether SDL3 dev is installed before choosing SDL3 vs direct X11/Wayland),
  - renders a line of shaped text to a software surface, presents a frame,
    accepts a key event, and exits with `--exit-after-ready` style benchmark
    mode,
  - emits per-stage timing marks (libs/font DB/shape/window map/first present).
- A short findings note in `bench/` or `tasks/M0-T3` recording stack choice,
  build command/time, missing packages, Wayland vs X11 notes, and startup
  numbers.

## Constraints

- Small and disposable; not the final editor architecture. Do not add a VM,
  framework, or package manager.
- Keep build/run light; measure, don't optimize prematurely.
- If dev packages are missing in the container, document the Debian package
  names needed for the host rather than installing unrelated stacks.

## Acceptance

Reproducible build/run command; window renders shaped text and exits cleanly;
timing marks and first-frame number recorded; stack recommendation fed into
`DECISIONS.md` open question Q3.
