# 060 — Real `/proc` sampler + host process-table UI + `top` command in any trich

Status: done 2026-12-24 — merged `7d72ad15d` (real /proc sampler/flags already 059; host processes pane/header/table/cursor/scroll/sort/filter/row+header click/split/windowed updates/redaction/denial, top global + surface commands/script hooks, launcher --proc-root/--proc-tick-ms passthrough + stale host-token cleanup; lead validation: tests/131 PASS x2, host check 75/75 PASS 32.6s, logic-go 55/55 PASS 19.4s, trich-check ALL PASS, go test launcher PASS; worker same plus perf metrics)
Priority: p1
Area: logic-go real procfs / host-wayland UI / launcher passthrough
Verified against: main `4b8eb60d3` (2026-12-23; 048/089/090/091/094 merged baselines; active 059 WIP `ebbaa6a4b` until this card unblocks)
Touches: `logic-go/` (processes sampler real `/proc`, main flags,
PROTOCOL.md); `host-wayland/` (new `host_processes.c/.h` or
equivalent plus `host_internal.h`, `service-client.c/.h`, `host_render.c`,
`host_commands.c`, `host_prompts.c`, `host_input.c`, `host_special_views.c`,
`wayland-host.c`, `Makefile`, host tests + README); `bin/trich`
(forward `--proc-root`/`--proc-tick-ms` only); README/docs.
Conflicts: **Hard deps:** 059 active (blocked). **Hard file conflicts:** once ready, host files serialize with active 036 host cards + queued 038/039/047/076-078/087; logic-go serializes with active 059/066-070/076; launcher builds on merged 085/048 Go wrapper and serializes with any launcher card; 089/090/091/094 merged baselines. **Doc-only coordination:** README/test numbering. Do not touch unrelated files; preserve launcher startup fast path. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make `/proc`-backed `top` usable interactively from any normal trich: the
launcher and service sample real Linux `/proc` in the background, and the host
renders the live process table with sorting/filtering/scroll/cursor and the
`top` command from the command registry/`A-x top`/headless script.

## Requirements

- Real Linux procfs sampler: `/proc/stat`, `loadavg`, `meminfo`, `uptime`, and
  per-pid `stat`/`statm`/`status`/`comm`; configurable `--proc-root` (default
  `/proc`) and interval (default 1000 ms); immediate first snapshot; stale/
  error state if unreadable. Sampling goroutine off the serialized loop, starts
  with first processes view, stops with last, backoff/skip on overrun, clean
  stop. Capability/role policy from 058; never read environ; cmdline off or
  redacted per 058.
- Launcher passthrough for the new service flags (only when starting a new
  service, like existing options), preserving startup fast-path/timing lines
  and existing profile/opt behavior.
- Host UI: parse/render `processes` surface — summary header (load/CPU/mem/
  swap/uptime/task counts), sortable columns, cursor/highlight, scrolling,
  row click, filter prompt through existing prompt infra, windowed view range
  and coalesced updates, theme/font/zoom/resize, works in tab/split like other
  surfaces. No text editing/mutation keys on this surface; global keys still
  work. Add `top` to the host command registry/script hooks (sort/filter/
  cursor/refresh as applicable) so the same command works in every profile
  (Primary, Paid, Fun, Monitor, ...).
- Security tests: no env read; cmdline redaction/off; tokens/secret strings
  never appear in frames, logs, traces, restore, or snapshots; container/agent
  client cannot read the host process table unless 058 allows it.
- Host tests: new feature script under `host-wayland/tests/` (next free
  number) using headless Weston + fixture/real proc root where feasible;
  PPM/frame assertions for header/table/cursor/scroll, script command `top`,
  sort/filter/click, windowed updates, read-only behavior. Run affected script
  twice plus one `make -C host-wayland check`.
- Performance evidence (in report, not tight default assertions): monitor
  service idle CPU/RSS with top open at 1 Hz, frame update cost, editor input
  RTT unaffected while top is open in a split, behavior under parallel load;
  compare against existing latency baselines/budgets.

## Acceptance

- `make -C logic-go test` PASS; `make -C host-wayland
  check` PASS; new focused script PASS twice; `bin/trich-check.sh` if
  launcher touched.
- Interactive smoke command/demo showing `A-x top` (or documented command)
  opening the table in any profile, with reported perf numbers and no secret
  leaks.
- Report branch/hash, files changed, exact commands/results, metrics, residual
  risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-060"`; commit with
  `Loop-item: 060`.
- Read `logic-go/PROCESSES.md`, 059's surface/ops, host assistant/command
  registry patterns, and existing windowed surface tests before coding.
