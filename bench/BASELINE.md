# Baseline — 2026-12-19

Source of truth: `results/baseline.json` (machine/date/environment context is
embedded in its `meta`). This file remains the 2026-12-19 M0 startup/host-load
baseline; the current-main interactive latency, build-loop and test-suite
baseline (todo 028, 2026-12-22) is in `LATENCY.md` and the `results/*-current.json`
artifacts described in `README.md`.

## Context

- Host/container: `4a9ee44bb722`, Linux `7.0.0-44-generic` x86_64, 8 CPUs
  (Intel Core i7-8665U @ 1.90 GHz), 16 GB RAM (15 GiB visible), Node v24.24.0,
  Electron 44.9.1.
- Display: `DISPLAY` and `WAYLAND_DISPLAY` unset, so Electron ran under Ozone
  headless + software rendering as described in `README.md`. Absolute numbers
  are not directly comparable to an X/Wayland daily-driver host; use the same
  harness for relative comparisons and re-baseline on the host when desired.
- Git base at measurement: `fff63b786a5f961775109f6f20afe3b4fa4d47b4` (worktree
  dirty while M0-T2 files/results were being prepared).
- Loadavg at start: ~0.8–1.2 on 8 CPUs; benchmark invocations were run
  sequentially, not concurrently.

Reproduce:

```
node bench/bench.mjs baseline --json bench/results/baseline.json
```

## Measured results

All values are median / min / max over the measured runs (warmups excluded).

| Target | Runs | Metric | Median | Min | Max |
| --- | ---: | --- | ---: | ---: | ---: |
| Trivial process (`/bin/true`) | 10 | wall spawn floor | 6.9 ms | 5.3 ms | 13.6 ms |
| Electron Bred cold (`electron-bred`) | 5 + 1 warmup | ready (`Ready!` marker) | 305.0 ms | 279.3 ms | 521.0 ms |
| Electron Bred cold | 5 | wall (including teardown) | 319.9 ms | 297.3 ms | 538.1 ms |
| Electron Bred cold | 5 | process-tree CPU | 630 ms | 560 ms | 1210 ms |
| Electron Bred cold | 5 | peak summed RSS | 483.7 MiB | 479.2 MiB | 503.2 MiB |
| Host load (3 synthetic jobs, 2 s, nice 10) | 1 trial | wall | 2067.8 ms | — | — |
| Host load | 1 trial | host CPU busy (`/proc/stat` delta) | 44.9% | — | — |
| Host load | 1 trial | aggregate job peak RSS | 253.8 MiB | — | — |
| Host load | 1 trial | total job CPU | 6100 ms | — | — |

Notes:

- Trivial `/bin/true` is shorter than the 50 ms sampling cadence, so CPU/RSS
  sample as 0; use its wall time as the spawn noise floor.
- Electron cold breakdown from the same runs (main process trace): modules
  loaded ~57–61 ms, `whenReady` ~64–69 ms, `window-created` ~83–93 ms,
  `ready-to-show` ~182–321 ms, renderer `Ready!` ~213–455 ms (`markerMs`
  279–521 ms including spawn/pipe delivery). `checkDeps` was skipped by the
  profile warmup except for its ~1 ms cached path.
- Electron cold wall includes stopping the process group after `Ready!`; the
  primary startup metric is `ready` (`markerMs`).
- Host-load trial: 3 jobs each ran ~2.05 s, per-job CPU ~2.02–2.07 s (~98–100%
  of one core each), per-job peak RSS ~84–85 MiB; total host busy 44.9% on 8
  CPUs (3 busy cores is 37.5% theoretical plus background). 1-minute loadavg
  did not move visibly during the 2 s trial (0.84–1.2 before/after).
- Reference-only loop measurement (not part of `baseline.json`, not a native
  target): `loop --name ref-js-check --runs 1 -- npm run check` gave 11241.9 ms
  wall, 16440 ms CPU, 1112.9 MiB peak summed RSS. Saved in
  `results/reference-js-check.json` to show the existing JS check cost and to
  exercise the loop metric; native host/logic layers do not exist yet.

## Blocked / not measurable yet

| Metric (D9) | Status | Reason |
| --- | --- | --- |
| Native cold startup | **blocked** | M0-T3 host spike binary not built; `bench.mjs` checked `host/target/release/trich-host`, `.../trich`, `host/build/trich-host`, `host/trich-host` and found none. Hook ready via `--bin` or `TRICH_NATIVE_BIN`. |
| Warm-template start | **blocked** | M3 not implemented; `startup --target native-warm -- <command...>` hook ready; never reported as cold. |
| Restore/reattach | **blocked** | M3 not implemented; `startup --target native-restore -- <command...>` hook ready; will report restored-frame time separately from full agent/opencode reattach. |
| Native rebuild/test loop | **blocked** | Host/logic layers do not exist yet; `bench.mjs loop` is ready for both layers. |
| Interactive latency under host load | **blocked** | Need M1 native startup command to measure startup inflation while 3 jobs run; host CPU/RSS and aggregate job RSS are measured above. |
