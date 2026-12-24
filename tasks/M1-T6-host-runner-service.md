# M1-T6 — Host-display runner service + bench native marker

Status: done
Owner: agent

## Goal

Make real-display measurement and verification on host g/h repeatable from the
agent container without mounting the host Wayland socket (and its clipboard) or
manually pasting command output, and make the bench native target work without
a custom marker override.

## Deliverables

- `bin/trich-serve` + `trich-serve.mjs` — host-side daemon
  modeled on `review/bin/e2e-serve`: unix socket under gitignored
  `out/run/`, `0700` dir / `0600` socket, streamed plain-text jobs
  with `exit N` last, serialized queue, disk job logs/meta/artifacts,
  `start|stop|status|logs [ID]|foreground`, capability `wayland=yes|no` with
  refusal when no display, and no shadowing of a live daemon.
- Fixed job endpoints only: `/startup` (host build, raw stage runs/median +
  `bench.mjs` summary/JSON), `/scenario` (host+core scenario on the real
  display with PASS/stage/frame ink/PPM/contract checks), `/render` (file or
  text PPM + surface metrics), `/jobs`, `/job/ID`, `/stop`. No shell, arbitrary
  argv, caller env, or clipboard verbs; checkout/file paths restricted to the
  repo root and `BRED_WORKTREE_ROOT`.
- `bin/trich-ask` — bash/curl client matching `e2e-ask`: streams
  jobs, exits with their verdict, supports `status|startup|scenario|render|jobs|log`.
- `bench/bench.mjs` — default native target resolves
  `host-wayland/trich-host` first and default native marker accepts both
  `READY` (M0-T3 spike) and `stage ready ` (direct Wayland host).
- Docs: `bin/README.md`, `bench/README.md`, `host-wayland/README.md`; record
  the first real g cold measurement and that it is over the M1 cold budget.

## Evidence

- Headless Weston test in the task worktree: `trich-serve start` waited for
  readiness; `trich-ask startup --runs 2 --warmup 0 --stages 1` PASS (build
  1.68 s, stage line summary + `bench.json` ready median 21.2 ms under Weston);
  `scenario open-edit-save` PASS (buffer ink 478, PPM 800x320, contracts ok);
  `scenario search-forward` PASS (ink 726, contracts ok); `render --text` PASS;
  scale=2 Weston `scenario open-edit-save` PASS (PPM 1600x640, ink 1644/scale
  2), `render --file` PASS (PPM 1600x480); bad scenario path rejected with
  exit 2; no-display daemon reported `wayland=no` and refused jobs with exit 1;
  default `bench.mjs startup --target native` (no `--bin`) PASS under Weston;
  no lingering weston/trich-host processes.
- Owner-measured real g (scale 2, 5 runs after 1 warmup): ready median 95.4 ms
  (77.2–119.0), wall 118.6 ms, CPU 60 ms, peak RSS 10.7 MiB — over the M1 cold
  budget (≤50 ms median / ≤80 ms max); stage breakdown pending via the runner.

## Constraints / follow-ups

- The container never gets the host Wayland socket; the daemon's socket and
  out/ artifacts are the only shared channel. `--checkout` selects an unmerged
  worktree; `WAYLAND_RUN_SOCK` overrides the client socket path.
- Real-seat input, mixed-DPI on h, touch on g, frameless interactions, and
  clipboard/PRIMARY remain manual/display verification.
