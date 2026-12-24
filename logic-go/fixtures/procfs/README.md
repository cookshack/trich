# Fixture procfs roots

Synthetic `/proc`-shaped directories for the `processes` surface (`top`) and
the `processes-check.mjs` deterministic trace (todo 059, contract `PROCESSES.md`).

- `basic/`: 3 processes (`1`, `1001`, `1002`) matching the contract example
  summary/rows (comm with a space, statm resident pages, status/comm files).
- `tricky/`: PIDs `10..17` covering comm with spaces/parens (last `)` parse),
  missing `statm` (stat field 24 fallback), missing `comm` (stat comm),
  malformed `stat`, missing `stat`, `stat` that is a directory (denied),
  non-numeric utime/starttime, and empty `comm` (status `Name:` fallback).
- `generate-large.mjs <dest-dir> [count]`: deterministic large root (default
  1024 processes `1000..2023`) for windowed-row cap/bounds checks.

Every PID directory contains decoy `environ` and `cmdline` files with sentinel
values (`TRICH_SECRET_SHOULD_NOT_BE_READ=...` / `--password=TRICH_SECRET...`)
and a `status` file carrying `Uid:\t0\t0\t0\t0` (deterministic `root` user).
The sampler never opens `environ`; todo 120 reads bounded `/cmdline` by default
and renders it redacted (`--password=[redacted]`), so raw sentinel/decoy/
secret values never appear in any output, event, canonical state/frame,
restore file, log, trace or PPM. No real host data or secrets are present.

- `attribution/`: 9-process synthetic root for todo 062 attribution mapping
  (`1` other, `2001`/`2006` services, `2002` host metadata, `2003` container
  with `cgroup`, `2004` agent in the same cgroup, `2005`/`2007` other, `2008`
  `trich-host` comm heuristic), with decoy `environ`/`cmdline` sentinels on
  every PID and `cgroup` files for container attribution. Paired synthetic
  runtime/container metadata lives in `fixtures/attribution/` (see its
  README); tests copy it to temp and enforce owner-only modes before scanning.
