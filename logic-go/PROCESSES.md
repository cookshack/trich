# Built-in `top` process monitor — normative contract (todo 058)

Status: normative draft, owner-approved staged direction 2026-12-22; todo 120
(owner feedback 2026-12-24) adds the procps-like multi-line summary/table
layout and default full-command `c` toggle, explicitly superseding the v1
cmdline-off rule while preserving all other §6.2 security rules.
Applies to todo 059-064 and todo 120. `PROTOCOL.md` and `README.md` may summarize or link
this file; where a summary and this file disagree, this file is authoritative
for the `processes` surface and `top`/`processes` operations until Stage 1
merges the additive protocol section.

`top` is a normal trich command in **every** profile/context. It opens (or
focuses) a structured, live process table as a normal tab (and
optionally a split); observation is read-only and the only process-control
action is the explicit host-window `signal` action (key `k`). There is no special "monitor trich" mode and no separate
monitor daemon: a durable monitor is simply a normal profile whose context
service has `top` open on its own workspace. The context service owns the
background sampler; the window is only a client (D17). Restarting or closing
other trichs never affects a monitor trich.

Observation is read-only except for the explicit owner-approved host-window
`signal` action (key `k` / `top signal`; §2.2). Host `/proc` only (trich
attribution is todo 062).

---

## 1. Surface kind and payload

### 1.1 Taxonomy

Add a fifth, non-editable surface kind `processes` (additive to `view_schema`,
alongside `editable`, `external-stream`, `listing`, and `output`). A
`processes` view has:

- `kind: "processes"`, `surface: "top"`, `title: "top"`, `editable: false`.
- At most **one** `processes` view **record** per context (singleton). `top`
  reuses that view record and its sampler instead of creating another; the
  same view id may have multiple pane/tab occurrences (at most one occurrence
  per pane; see the §2.1 placement matrix). "Singleton" never means one pane
  occurrence.
- Its own `"processes": {...}` object on the `SurfaceView` entry (like
  `listing` for Dir and `output` for shell/compile).
- No `buffer`, `point`, `external`, `listing`, or `output` field.

Canonical `.state`/`.frame`/`.trace` outputs are editable-core contracts and
are unchanged: process data never appears in them.

### 1.2 Deterministic caps and units

These constants are normative and reported/observable:

| Name | Value | Meaning |
| --- | --- | --- |
| `processesMaxRows` | `4096` | Maximum process rows retained per sample. If more numeric PID directories exist, scan numeric PIDs ascending and keep the first `4096`, set `summary.scan.truncated: true`. |
| `processesOverscan` | `4` | Rows of margin above and below the pane viewport included in a bounded row window (same as `viewWindowOverscan`). |
| `processesMaxWindowRows` | `256` | Maximum rows returned in one `processes.rows` payload (same as `viewWindowMaxLines`). |
| `processesMaxWindowBytes` | `262144` | Shared per-view snapshot byte budget for bounded display payloads (256 KiB, same as `viewWindowMaxBytes`); when exceeded, `processes.window.truncated: true` and rows are cut at a row boundary. |
| `processesMaxCommBytes` | `64` | Display truncation for `comm` at a UTF-8 rune boundary; control bytes (`< 0x20`, `0x7f`), NUL, and invalid UTF-8 are replaced with `?`/space as appropriate. |
| `processesMaxFilterBytes` | `128` | Filter string cap (UTF-8 rune boundary; control/NUL rejected as `invalid_request`). |
| `processesMaxCmdlineBytes` | `256` | Maximum displayed command-line bytes (read at most `max+1` bytes from `/proc/<pid>/cmdline`; default full-command display is bounded/redacted; see §6.2 and todo 120). |
| `processesMaxTreeIndentDepth` | `32` | Display indentation cap (2-space levels) for tree-mode command cells; `depth` wire values may exceed it for deep chains but rendering clamps safely. |
| `USER_HZ` | `100` | Fixed Linux procfs clock-tick assumption for `utime`/`stime` deltas (reported as `summary.user_hz: 100`). |
| page size | `os.Getpagesize()` | Pages-to-bytes factor for RSS (`statm` resident pages); reported as `summary.page_size_bytes`. Fixture expectations use the reported page size (4096 on the target Linux hosts). |

All computed percentage/float fields are rounded to **two decimal places**
(`round(x*100)/100`) for deterministic traces. Negative deltas or divide-by-
zero produce `0`.

**Summary/header geometry (todo 120 + owner follow-up 2026-12-24):** the host
renders a procps-like multi-line summary block: title (`top - HH:MM:SS up ...,
N users, load average: a, b, c`), `Tasks:`, one `%CpuN : us, sy, ni, id, wa, hi,
si, st` line per sampled CPU when `show_per_cpu:true` (default) or one
aggregate `%Cpu(s):` line when `show_per_cpu:false` (`1` hides the per-CPU
`%CpuN` lines and keeps the aggregate summary + process `%CPU` column),
optional `MiB Mem : total, free, used, buff/cache` and `MiB Swap: total, free,
used, avail Mem` lines when `show_mem_lines:true` (default; `m` toggles both
together), a compact `state ... [err ...] [| trich S H C A O]` line, then the
sortable column header row. Let
`cpuLines = show_per_cpu ? max(1, len(summary.cpu.per_cpu)) : 1` and
`memLines = show_mem_lines ? 2 : 0`; the number of header rows is
`processesHeaderRows = 3 + cpuLines + memLines + 1` (title, Tasks, CPU lines,
state line + column header; default 2 CPUs + Mem/Swap = 8). The host
emphasises the first load-average figure, the `MiB Mem` total figure, and the
`avail Mem` figure on `MiB Swap` with faux-bold `text_emph` emphasis text (not
the warning-colored syntax keyword accent) without changing the summary text
or logs. Process tree mode (`show_tree:true`; key `t` /
processes-scoped `top toggle tree`) flattens rows parent-before-child with an
additive row `depth` (roots omit depth or 0; children render two spaces per
level in `COMMAND`, capped at `processesMaxTreeIndentDepth`), filters keep
matching rows plus their ancestor chain, and roots/siblings follow the active
sort key/direction with deterministic id tie-breaks; orphan/missing-parent rows
are roots and PPID cycles are broken deterministically so every filtered row
appears once; pause mode (`paused:true`; key `S` / processes-scoped
`top toggle pause`) appends bold faux-emphasis `STOPPED` to the summary title and keeps the last
sample/rows/config until resumed. Those header rows
are excluded from selectable process rows and count as viewport overhead: table
rows per pane = `max(1, paneRows - processesHeaderRows)`; scroll clamps to
`max(0, N - tableRows)`; row-window ideal limit is `tableRows + 2*overscan`;
header-row clicks are inert except the column header row, which sorts by the
clicked column. Summary lines are pane-width clipped (no overflow into other
panes/status). The host `top` vertical scrollbar track/thumb/arrows/hover/drag
hit-testing/redraw/partial hash aligns with this actual scrollable process-table
viewport below the fixed summary/column-header rows (never the full pane edge),
recomputing when header height changes via `1`/`m`/sample CPU count; clicks in
summary/header rows cannot target the scrollbar. The **host display** renders
the `comm` (`COMMAND`) column last (after `profile`/`context`/`kind`/`ref`) at
its natural width—the widest visible command/title, bounded by the cmdline
cap—and exposes table overflow through the existing pane horizontal scroll
(`C-x ,`/`C-x .`/`C-x {`/`C-x }`, shift/axis and horizontal scrollbar); the
wire `columns`/cell order stays procps columns then additive columns. Host display-only command shortening replaces HOME-prefixed path arguments
at command/argument/path boundaries with `~/...` (``--flag=~/...``,
``PATH=~/...:/usr/bin``); the wire cmdline payload/redaction stays unchanged.

### 1.3 Payload shape

Minimum payload for an authorized `SurfaceView` of kind `processes`:

```json
{
  "id": "view-2", "kind": "processes", "surface": "top", "title": "top",
  "editable": false,
  "line_count": 3,
  "rows": [
    {"row": 0, "id": "1001:500", "kind": "process",
     "text": "1001 1 proc one S 12.50 1048576 0.26 2",
     "cells": [{"text": "1001", "x": 0, "cols": 4}, "..."]},
    {"row": 1, "id": "1:100", "kind": "process",
     "text": "1 0 init S 0 4096 0.00 1",
     "cells": [{"text": "1", "x": 0, "cols": 1}, "..."]},
    {"row": 2, "id": "1002:600", "kind": "process",
     "text": "1002 1 worker R 0 524288 0.13 1",
     "cells": [{"text": "1002", "x": 0, "cols": 4}, "..."]}
  ],
  "cursor": {"kind": "row", "row": 0, "row_id": "1001:500", "col": 0,
             "line": 0, "offset": 0, "x": 0, "y": 0},
  "selection": {"kind": "row", "row": 0, "row_id": "1001:500",
                "items": ["1001:500"]},
  "scroll": {"x": 0, "y": 0},
  "viewport": {"cols": 80, "rows": 22, "first_line": 0},
  "processes": {
    "kind": "processes",
    "available": true,
    "summary": {
      "state": "ok",
      "stale": false,
      "error": "",
      "sampled_at": 1000,
      "sample": 1,
      "interval_ms": 1000,
      "uptime_seconds": 100.50,
      "clock_time": "00:00:00",
      "users": 1,
      "loadavg": [0.25, 0.50, 0.75],
      "cpu": {
        "count": 2, "ready": true,
        "user_pct": 1.00, "nice_pct": 0.00, "system_pct": 0.50,
        "idle_pct": 98.00, "iowait_pct": 0.25, "irq_pct": 0.00,
        "softirq_pct": 0.25, "steal_pct": 0.00, "busy_pct": 2.00,
        "per_cpu": [
          {"index": 0, "ready": true, "user_pct": 1.00, "nice_pct": 0.00,
           "system_pct": 0.50, "idle_pct": 98.00, "iowait_pct": 0.25,
           "irq_pct": 0.00, "softirq_pct": 0.25, "steal_pct": 0.00,
           "busy_pct": 2.00},
          {"index": 1, "ready": true, "user_pct": 1.00, "nice_pct": 0.00,
           "system_pct": 0.50, "idle_pct": 98.00, "iowait_pct": 0.00,
           "irq_pct": 0.00, "softirq_pct": 0.00, "steal_pct": 0.00,
           "busy_pct": 2.00}
        ]
      },
      "memory": {
        "total_bytes": 4194304000, "free_bytes": 1048576000,
        "available_bytes": 2097152000, "used_bytes": 2097152000,
        "buffers_bytes": 104857600, "cached_bytes": 524288000,
        "buff_cache_bytes": 629145600
      },
      "swap": {"total_bytes": 104857600, "free_bytes": 52428800,
               "used_bytes": 52428800},
      "tasks": {"total": 3, "running": 1, "sleeping": 2,
                "stopped": 0, "zombie": 0},
      "scan": {
        "pids_seen": 3, "rows_kept": 3,
        "skipped_denied": 0, "skipped_missing": 0,
        "skipped_malformed": 0, "truncated": false
      },
      "user_hz": 100, "page_size_bytes": 4096
    },
    "columns": [
      {"key": "pid", "title": "PID", "align": "right", "sortable": true},
      {"key": "user", "title": "USER", "align": "left", "sortable": true},
      {"key": "pr", "title": "PR", "align": "right", "sortable": true},
      {"key": "ni", "title": "NI", "align": "right", "sortable": true},
      {"key": "virt_bytes", "title": "VIRT", "align": "right", "sortable": true},
      {"key": "rss_bytes", "title": "RES", "align": "right", "sortable": true},
      {"key": "shr_bytes", "title": "SHR", "align": "right", "sortable": true},
      {"key": "state", "title": "S", "align": "left", "sortable": true},
      {"key": "cpu_pct", "title": "%CPU", "align": "right", "sortable": true},
      {"key": "mem_pct", "title": "%MEM", "align": "right", "sortable": true},
      {"key": "time", "title": "TIME+", "align": "right", "sortable": true},
      {"key": "comm", "title": "COMMAND", "align": "left", "sortable": true},
      {"key": "profile", "title": "PROFILE", "align": "left", "sortable": true},
      {"key": "context", "title": "CTX", "align": "left", "sortable": true},
      {"key": "kind", "title": "KIND", "align": "left", "sortable": true},
      {"key": "ref", "title": "REF", "align": "left", "sortable": true}
    ],
    "command_mode": "full",
    "show_per_cpu": true,
    "show_mem_lines": true,
    "show_tree": false,
    "paused": false,
    "rows": [
      {
        "id": "1001:500", "pid": 1001, "ppid": 1, "user": "root", "uid": 0,
        "pr": 20, "ni": 0, "comm": "proc one", "state": "S",
        "cpu_pct": 12.50, "cpu_pct_ready": true,
        "virt_bytes": 4194304, "rss_bytes": 1048576, "shr_bytes": 524288,
        "mem_pct": 0.26, "threads": 2, "time_ticks": 150, "starttime": 500,
        "cmdline": "proc-1001 --password=[redacted]",
        "cmdline_truncated": false
      },
      {
        "id": "1:100", "pid": 1, "ppid": 0, "comm": "init",
        "state": "S", "cpu_pct": 0, "cpu_pct_ready": false,
        "rss_bytes": 4096, "mem_pct": 0.00, "threads": 1,
        "starttime": 100
      },
      {
        "id": "1002:600", "pid": 1002, "ppid": 1, "comm": "worker",
        "state": "R", "cpu_pct": 0, "cpu_pct_ready": false,
        "rss_bytes": 524288, "mem_pct": 0.13, "threads": 1,
        "starttime": 600
      }
    ],
    "row_start": 0,
    "row_count": 3,
    "filtered_count": 3,
    "revision": 2,
    "sort": {"key": "cpu_pct", "direction": "desc"},
    "filter": "",
    "cursor": {"row": 0, "row_id": "1001:500"},
    "selection": {"row": 0, "row_id": "1001:500", "pid": 1001},
    "window": {
      "start_row": 0, "row_count": 3, "overscan": 4,
      "max_rows": 256, "max_bytes": 262144, "truncated": false
    }
  }
}
```

The example is the complete 3-row filtered window (`row_start:0`, `row_count:3`,
`len(rows):3`, sorted `cpu_pct` descending with the two `cpu_pct:0` rows tied by
numeric PID ascending: `1:100` before `1002:600`). Only the per-row `cells`
arrays are abbreviated with `"..."` for brevity; all three rows are present in
both `SurfaceView.rows` and `processes.rows` in the same order/ids.

Field rules:

- **Stable row id:** `"<pid>:<starttime>"` where `pid` is `/proc/<pid>/stat`
  field 1 and `starttime` is field 22 (integer clock ticks since boot). The id
  survives sorting/filtering and changes if a PID is reused. Ties in any sort
  key are broken by `id` ascending (numeric PID ascending, then `starttime`).
- **Row fields** (normative): `id`, `pid`, `ppid`, `user` (bounded uid/account
  lookup; `"-"` when `Uid:` is unavailable), `uid` (real uid from bounded
  `/proc/<pid>/status` `Uid:`; `-1` when unknown), `pr` (`priority`, stat field
  18), `ni` (`nice`, stat field 19), `comm`, `state` (single
  `/proc/<pid>/stat` state char, e.g. `R`, `S`, `D`, `T`, `t`, `Z`, `I`),
  `cpu_pct` (number >= 0, may exceed 100 for a multi-threaded process; 0 when
  `cpu_pct_ready:false`), `cpu_pct_ready` (false on the first observation of a
  given stable id and whenever no positive delta baseline exists), `virt_bytes`
  (`statm` virtual-size pages × `page_size_bytes`, fallback stat field 23 vsize
  bytes), `rss_bytes` (resident pages × `page_size_bytes`), `shr_bytes` (`statm`
  shared pages × `page_size_bytes`), `mem_pct` (`100 * rss_bytes /
  memory.total_bytes`, 0 if total is 0), `threads` (`num_threads`, field 20),
  `time_ticks` (`utime + stime` clock ticks; host formats `TIME+` as
  `M:SS.cc` using `user_hz`), `starttime` (field 22), optional additive `depth`
  (non-negative tree depth emitted only when `show_tree:true` and depth > 0;
  omitted/0 for roots and all flat-mode rows), `cmdline` (bounded,
  redacted full command line; empty string when missing/unreadable/empty,
  rendered with deterministic fallback to `comm`), `cmdline_truncated` (bool,
  true when bounded read/UTF-8 truncation applied). Todo 120 makes `cmdline`
  present by default and adds the procps row fields; todo 062 appends a
  `trich` object and four trailing attribution columns additively (§1.5).
- **Sort/filter fields:** `sort: {"key": "<one of the column keys>", "direction": "asc"|"desc"}`.
  Default is `cpu_pct` descending (top-like). Valid keys include the original
  keys plus additive `user`, `pr`, `ni`, `virt_bytes`, `shr_bytes`, `time`
  (`time_ticks` numeric) and attribution keys; numeric keys default `desc`,
  text keys `asc`, ties break by stable id. `filter` is a display filter:
  case-insensitive substring match against `comm`; if the whole filter is
  decimal digits, it also matches a `pid` whose decimal text equals or starts
  with the filter. Empty `filter` matches all. Filtering never changes
  `summary.tasks`/`summary.scan` counts (those describe the raw sample);
  `row_count` is the number of rows after filtering, `filtered_count` is an
  alias of `row_count` for hosts/tests (`rows` holds the windowed subset).
  In tree mode filtering additionally retains every matched row's ancestor
  chain so context remains visible, while unrelated subtrees are hidden.
- **Cursor/selection:** `cursor` is a 0-based index into the sorted+filtered
  rows clamped to `0..max(0,row_count-1)`; `selection` is the single selected
  row (the current cursor row) or `null` when there are no rows. Both are
  reconciled by stable `row_id` across samples/sort/filter changes; if the id
  vanished, the saved/clamped index is used. The generic `SurfaceView.cursor`/
  `selection` mirror the same row/id.
- **Windowed rows and payload invariants:** `processes.rows` is **always**
  bounded: the rows covering the pane viewport (`scroll.y` / `viewport.rows`)
  plus `processesOverscan` (4) rows above and below, clamped to the filtered
  list, to `processesMaxWindowRows` (256), and to the shared
  `processesMaxWindowBytes` budget. Let `N = processes.row_count` (total
  filtered rows; `N == processes.filtered_count`) and `s = row_start` (the
  0-based filtered-row index of the first returned row, `0 <= s <= max(0,N-1)`,
  and `s == 0` when `N == 0`). The exact invariants are:
  - Ideal window count `W = min(N - s, max(0, tableRows + 2 * processesOverscan), processesMaxWindowRows)`
    where `tableRows = max(1, viewport.rows - processesHeaderRows)` and
    `processesHeaderRows = 3 + cpuLines + memLines + 1` with
    `cpuLines = show_per_cpu ? max(1, len(summary.cpu.per_cpu)) : 1` and
    `memLines = show_mem_lines ? 2 : 0`; before the byte budget,
    `len(processes.rows) == W`.
  - The byte budget may only truncate to the largest prefix of those rows that
    fits `processesMaxWindowBytes` at a row boundary, so
    `len(processes.rows) <= W` (and `>= 1` whenever `N > s`); it never splits a
    row. `processes.window.truncated` is `true` iff the row cap or byte budget
    shortened the returned window below `W`, else `false`.
  - `len(SurfaceView.rows) == len(processes.rows)`, and both arrays have the
    same order and row ids (generic `SurfaceView.rows` are display rows/cells
    over the same window).
  - `SurfaceView.line_count == processes.row_count == processes.filtered_count == N`
    (minimum 0; an empty table still renders a header state). Scroll is clamped
    against `max(0, N - tableRows)`, and pane/header/scrollbar viewport geometry
    uses the same `processesHeaderRows` count (both `processes` action `scroll`
    and generic `view-scroll` on a processes pane, plus host rendering and
    scrollbar hit-testing).
  - `processes.window.start_row == row_start`,
    `processes.window.row_count == len(processes.rows)`,
    `window.overscan == 4`, `window.max_rows == 256`, and
    `window.max_bytes == 262144`; `window.row_count` is the number of rows in
    the returned window, not the total `N`.
  - `lines`/full row payloads are never returned. This applies to both
    `view_schema: 1` and `view_schema: 2` (process tables never return an
    unbounded row list).
- **Summary:** `sampled_at` is the sampler's monotonic virtual/real clock in
  milliseconds (starts at `0` for the first sample; advances by `interval_ms`
  per manual tick; live mode uses elapsed monotonic ms since sampler start).
  Additive todo-120 summary fields: `clock_time` is deterministic sample-relative
  wall clock `HH:MM:SS` derived from `sampled_at` (manual fixture `0` ->
  `00:00:00`); `users` is the count of distinct non-negative real uids among
  sampled rows (bounded `/proc/<pid>/status` `Uid:`; no utmp/login/secret files
  or environ are read); `cpu.per_cpu` has one `{index,ready,user_pct,
  nice_pct,system_pct,idle_pct,iowait_pct,irq_pct,softirq_pct,steal_pct,
  busy_pct}` entry per valid `cpuN` `/proc/stat` line sorted by index (per-CPU
  `user_pct` is raw user excluding nice; first sample/degraded CPU is
  `ready:false` with zero percentages; malformed cpuN lines degrade by omission
  without failing the aggregate); `memory.buff_cache_bytes = buffers_bytes +
  cached_bytes` (clamped to total). `cpu.count` remains the number of `cpuN`
  lines (or NumCPU fallback).
  `sample` is the 0-based index of the last successfully applied sample
  (`-1` while `state:"pending"` before the first sample). `state` is one of
  `pending` (first live sample not applied yet), `ok`, `stale` (a later scan
  failed; last successful rows/summary retained), or `error` (first scan failed
  or proc root unusable; rows empty/default summary). `stale` is `state=="stale"`;
  `error` is `""` when ok, otherwise a stable bounded code such as
  `proc_root_unreadable`, `proc_stat_malformed`, `proc_scan_timeout` (never raw
  file contents, tokens, or untrusted strings). `uptime_seconds` from
  `/proc/uptime` field 1; `loadavg` from `/proc/loadavg` fields 1-3.
- **CPU summary:** `/proc/stat` `cpu ` aggregate line deltas over the same
  sample interval. `user_pct` combines user+nice; `system_pct` is system;
  `idle_pct` is idle; `iowait_pct`, `irq_pct` (irq), `softirq_pct` (softirq),
  `steal_pct` (steal); `busy_pct = 100 - idle_pct` (clamped 0..100). `count`
  is the number of `cpuN` lines (or `runtime.NumCPU()` fallback). First sample
  sets `ready:false` and all percentages 0 until a delta exists. Per-CPU
  `%CpuN : us, sy, ...` entries use the same `/proc/stat` per-core deltas: the
  first figure (`us`) is that core's user-space percentage, not a per-process
  CPU figure. Per-process `cpu_pct = 100 * (Δutime + Δstime) / USER_HZ /
  Δseconds` from `/proc/<pid>/stat` (100 = one fully busy CPU; do not divide by
  CPU count).
- **Memory/swap/tasks:** `/proc/meminfo` values are KiB; convert `× 1024` to
  bytes. `memory.used_bytes = max(0, total_bytes - available_bytes)`;
  `cached_bytes = Cached × 1024`; `buff_cache_bytes = buffers_bytes + cached_bytes`;
  `swap.used_bytes = max(0, SwapTotal - SwapFree)`.
  Missing `MemAvailable` falls back to `free+buffers+cached` (bounded to total).
  `tasks` counts scanned rows by stat state: `running` = `R`; `sleeping` =
  `S`, `D`, `I`; `stopped` = `T`, `t`; `zombie` = `Z`; `total` = all kept
  scanned rows (including other state chars).

### 1.4 Redacted placeholder (unauthorized connections)

A connection that has not been granted the `processes` capability (§6) still
sees the layout/tab/kind metadata so layout remains coherent, but the
`processes` object is replaced on the wire by:

```json
{"processes": {"kind": "processes", "available": false,
               "reason": "capability_denied"}}
```

with generic `SurfaceView.rows` omitted/empty, `lines` empty, no summary,
columns, revision, sort/filter/cursor/selection, or actions. `reason` is
`capability_denied` (role/capability denial) or `processes_disabled`
(`--processes-access=off`). Redacted entries never include process counts,
PIDs, comm, or revision numbers. Per-connection view/snapshot encoding must
redact independently of other clients (a host and an agent may be connected to
the same context).

### 1.5 Additive trich attribution overlay (todo 062)

`processes.rows[]` carries an additive `trich` object on every row; existing
fields, ids, sort/filter defaults, windowing, summary fields and restore rules
are unchanged. `trich.kind` is always one of `service`, `host`, `container`,
`agent`, or `other` (the stable fallback for unknown PIDs); optional safe
identifiers `profile`, `context`, `container` and `session` are omitted when
empty. Four columns are appended after the original eight:
`profile` (`PROFILE`), `context` (`CTX`), `kind` (`KIND`) and `ref` (`REF`,
session/buffer ref when known else container name/id). All four are sortable
(`sort.key` accepts `profile`,`context`,`kind`,`ref`; text default `asc`), and
the display filter matches them case-insensitively in addition to `comm` and
numeric PID prefix. Restore accepts the same sort keys and still persists only
view config.

`summary.attribution` is additive: `kinds:{service,host,container,agent,other,total}`
over raw sampled rows, `profiles:[{profile?,context?,total,service,host,container,agent,other}]`
sorted by profile/context (entries only when profile or context is non-empty),
and `metadata:{available,roots,runtimes,services,hosts,containers,unsafe_skipped,missing_skipped,truncated}`.
`metadata.available` is `true` only when `--attrib-root`/default socket parent
attribution scanning is configured; counts exclude rows and contain no paths.

Best-effort attribution is read-only and re-read per scan:

- **Source root:** `--attrib-root PATH` (direct service/test flag; socket
  services default to the parent of their runtime directory when unset so
  sibling `<profile>/...` runtime dirs are discoverable, never `/`). A root may
  be one runtime dir or a parent whose immediate owner-only children are
  runtime dirs. Only whitelisted metadata is opened: `service.pid`,
  `service.argv` (path-only JSON argv, only `--context-id` extracted),
  `profile-config.json` (only the safe `profile` name), optional `host.pid`,
  and `opencode/server.json` + `opencode/buffers/<buffer-id>/server.json`
  (only safe container/container_id/pid/context/buffer/workspace identifiers).
  Capability tokens, host tokens, passwords, auth files, logs, restore files,
  environment, command lines and arbitrary file contents are never opened by
  the attribution reader. `service.pid` -> `service`; `host.pid` -> `host`
  (a `trich-host` comm fallback attributes host windows without metadata);
  container metadata `pid` -> `container`; other processes in a container's
  `/proc/<pid>/cgroup` when a safe buffer/workspace ref exists -> `agent`;
  unmatched containers -> `container`; otherwise `other`.
- **Safety:** metadata nodes are opened with `O_NOFOLLOW`, checked
  current-user-owned, regular/dir type and owner-only permissions (`0700`
  dirs, `0600` files; root not group/other writable), bounded sizes/counts, and
  safe identifier regexes. Missing, symlinked, unowned, loose-mode or otherwise
  unsafe metadata/dirs are skipped as counts only (`unsafe_skipped` /
  `missing_skipped`) with no errors, no fallback to reading other files, and no
  paths, tokens, sentinels or raw metadata contents in frames, logs, traces,
  restore or check output. Fixtures: `fixtures/procfs/attribution/` + synthetic
  metadata `fixtures/attribution/` (copied/chmodded by tests; no real data).

Role/visibility rules are unchanged: attribution data exists only in granted
`processes` payloads and redacted placeholders never include attribution
counts, profiles, kinds, PIDs or refs. Host columns/summary/filter/sort are
additive UI over the same capability-gated payload; `top sort kind|profile|context|ref`
are processes-scoped commands.

### 1.6 Additive read-only row detail overlay (todo 063)

Granted `processes` payloads carry an additive `detail` object for the selected
row (single selection only): `row_id`, `pid`, `ppid`, `comm`, `state`,
`threads`, `cpu_pct`, `cpu_pct_ready`, `rss_bytes`, `mem_pct`, `starttime`,
`age_seconds` (`max(0, round2(summary.uptime_seconds - starttime / 100))`),
`children` (bounded to `32`, ordered by numeric PID ascending, each with stable
`id`/`pid`/`comm`/`state`, plus `children_truncated:true` when more exist) and
the existing safe `trich` attribution object (`kind`/optional `profile`,
`context`, `container`, `session`). `detail` is `null` when the table has no
selected row (empty/missing/vanished rows degrade cleanly after cursor/stable-id
reconciliation). Detail is derived only from already-bounded sampler rows,
summary and attribution — it performs no additional procfs reads, never reads
`environ`/`cmdline`/fds/arbitrary files, and is refreshed with each surface
sample/selection update. The cursor/selection follows stable row ids exactly as
§1.3; filtered-out/vanished rows reconcile to the clamped cursor or null.
Redacted placeholders (§1.4) never include `detail`. Detail is wire-runtime
only and is never persisted into restore, restoration snapshots, logs, traces
or bench artifacts.

---

## 2. Operations, command registry, and read-only rejection

### 2.1 Service ops

All new ops use the existing v1 envelope, `base_seq` precondition (where
mutating), audit metadata, structured errors, `seq`, and subscriber publish
rules. Existing unknown-op behavior is unchanged for other names.

| `op` | Role / capability | Mutating (`seq++`) | Fields | Behavior |
| --- | --- | --- | --- | --- |
| `top` | `edit` (or `command`) + granted `processes` capability | yes | optional `open_in: "current"\|"split"` (default `"current"`), `orientation: "vertical"\|"horizontal"` (default `"vertical"` for split), optional `base_seq` | Open/focus the context's singleton `processes` view record using the placement matrix below. If absent: create `view-N` (`kind:"processes"`, `surface:"top"`, `title:"top"`), ensure sampler running, and place it per the matrix. If already present: reuse the same `view_id`/record/sampler; `open_in:"split"` always splits the active pane and creates a new focused-pane occurrence (even if the view is already in the active/source pane), while `open_in:"current"` selects an existing tab in the active pane if present else appends/selects it there (`created:false`). Response adds `created` (bool), `view_id`, `focus`, `pane`, `processes` (the view entry). Rejected with `capability_denied` before any view creation if capability/role denied; stale `base_seq` returns `conflict` no-op. |
| `processes` | `edit` (or `command`) + granted `processes` capability | see actions | target optional `view` (default: focused `processes` view, else the singleton if present; explicit unknown view id -> `view_not_found`; no resolvable target or resolved non-processes view -> `processes_required`), `action`, action fields, optional `base_seq` | Structured table/view-config op (actions below). Target resolution: an explicit nonexistent `view` returns `view_not_found`; an omitted target with no focused `processes` view and no singleton, or any target resolving to a non-processes view, returns structured `processes_required` (`ok:false`, `code:"processes_required"`, `op:"processes"`, `no_mutation:true`, plus target `view_id`/`kind` when known). `processes_required` is the sole code for a non-processes target here (never `unsupported_view_kind`), with no mutation and no `seq` bump. |
| `apply` / editor mutating ops on a focused `processes` view | as existing | no | — | Every `apply` event except window-global `resize`/`quit` (text edits, key/command/search/editor events, including undo/redo key or command events) and `save`/`save-as`/`revert-buffer` on a `processes` target return `{"ok":false,"code":"read_only_view","view_id":...,"kind":"processes","op":...,"editable":false}` with no state change, no file write, no `seq` bump. Undo/redo have no editable buffer and are rejected through the same `read_only_view` path at `apply`; no undo/redo state or `seq` changes. `save-all` is not a view-targeted edit: it saves only modified editable file-backed buffers and skips a `processes` view because it has no buffer (no error and no `seq`/state change for the skipped view; normal save-all semantics apply to other buffers, including the all-clean no-op). `close-buffer` targeting a `processes` view remains structured `unsupported_view_kind` (`kind:"processes"`, `editable:false`, `no_mutation:true`) with no teardown/`seq` bump (use `processes action:"close"` or tab close). |
| `focus`/`tab`/`pane`/`history` | existing edit-role rules | yes (existing) | — | Layout operations include the processes surface like any tab. A `processes` view becomes ephemeral: when its last pane-tab occurrence is removed (tab close, pane close/max collapse removing it, or `processes action:"close"`), the view record, index/ring entries, and sampler state are destroyed (unlike detached editable/Dir views). `tab action:"close"` closing the last area tab succeeds (area becomes hidden-bar 0-tab blank layout), and the processes view record/index/ring/sampler are destroyed because no pane shows it any more. |
| `view-scroll` on a processes pane | `edit` or `command` + granted `processes` capability | yes (existing) | existing fields | Scrolls the pane; `y` is clamped to `max(0, processes_row_count - tableRows)` where `tableRows = max(1, paneRows - processesHeaderRows)` is header-aware (same as `processes` action `scroll`); updates the bounded row window. If the caller lacks the `processes` capability, a `view-scroll` targeting a processes view/pane returns `capability_denied` (`capability:"processes"`, `no_mutation:true`, no `seq` bump); read-only gets the existing role denial (`capability_denied` with `role`/`op`) before capability checks. This op never uses `processes_required`. |
| `view` / `state` / `subscribe` | all roles | no | — | Return the current view with processes data only for granted connections; unauthorized connections receive the redacted placeholder (§1.4). `state`/`frame` remain canonical editable-only and never include process data. |

`top` placement matrix (one view record/sampler per context; occurrences may
appear in multiple panes):

| View record | `open_in` | View creation | Placement / focus | `created` |
| --- | --- | --- | --- | --- |
| absent | `current` | create `view-N`, start sampler | append/select the view tab in the active pane and focus it; at most one occurrence per pane | `true` |
| absent | `split` | create `view-N`, start sampler | split the active pane like `open-file`/`open-dir` (`orientation` default `vertical`); new focused pane gets the view as its sole/active tab; source pane tabs/active tab untouched and the new view is not added to the source pane | `true` |
| present | `current` | reuse `view_id`, no new record/sampler | if active pane already has an occurrence: select/activate that tab (no duplicate tab in the pane) and focus it; otherwise append/select an occurrence in the active pane and focus it; other panes untouched | `false` |
| present | `split` | reuse `view_id`, no new record/sampler | always split the active pane like `open-file`/`open-dir` split (`orientation` default `vertical`); new focused pane gets the view as its sole/active tab; source pane tabs/`active_tab`/`active_tab_index` untouched (any occurrence there remains); repeated `top` with `"split"` creates another pane occurrence each time | `false` |

All occurrences share the single view record's `sort`/`filter`/config,
cursor/selection and revision stream, and sampler; each pane keeps its own
`scroll`/row-window position. Even when the view record already exists, `top` is
a mutating layout op (`seq++`, normal snapshot/publish). A view id may appear in
both source and new panes.

`processes` actions:

| `action` | Mutating (`seq++`) | Fields | Semantics |
| --- | --- | --- | --- |
| `sort` | yes | `key` (required, one of `pid`,`ppid`,`comm`,`state`,`cpu_pct`,`rss_bytes`,`mem_pct`,`threads`), optional `direction: "asc"\|"desc"`, optional `toggle: true` | Set sort key/direction. `toggle:true` flips direction when the same key is already active; otherwise default direction is `desc` for numeric keys (`cpu_pct`,`rss_bytes`,`mem_pct`,`threads`,`pid`,`ppid`) and `asc` for text keys (`comm`,`state`). Unknown key/direction or non-bool toggle returns `invalid_request` no-op. A successful sort resets every pane showing the processes view to `scroll.y=0` (table head) before cursor reconciliation; cursor reconciles by `row_id` else clamps; `revision++`, publish. Repeating the active key/direction while scrolled is a scroll-only reset (`changed:true`, `scroll_reset:true`, `seq++`, no `revision` bump); at `scroll.y=0` it remains `changed:false,no_mutation:true` with no seq bump. |
| `filter` | yes | `value` (string, <=128 bytes, no NUL/control; empty clears) | Set display filter (§1.3). Cursor/selection reconcile by id else clamp; `revision++`, publish. Host filter prompt sends this on accept. |
| `clear-filter` | yes | — | Set `filter:""` (no-op `changed:false,no_mutation:true` if already empty). |
| `toggle-command` | yes | optional `mode:"full"\|"comm"`, optional `toggle:true` (default true) | Todo 120 `c` display toggle: switch per-view `command_mode` between full bounded/redacted command line (`full`, default) and short `comm` (`comm`); omitted `mode` toggles current mode; explicit same mode returns `changed:false,no_mutation:true` no seq bump; invalid mode/toggle returns `invalid_request` no-op. Success bumps `seq`/`revision`, publishes snapshot, and returns `action:"toggle-command"`, `command_mode`, `view_id`, `revision`; state is per view (shared by all pane occurrences) and preserved across refresh/tick/filter/sort/cursor/scroll. |
| `toggle-cpu-lines` | yes | optional `visible` bool (explicit set), optional `toggle` bool (default true; ignored when `visible` present) | Todo 120 follow-up `1` toggle: set per-view `show_per_cpu` (default true). When false the host renders one aggregate `%Cpu(s):` line instead of the per-CPU `%CpuN` lines; process `%CPU` column/rows unchanged. Explicit same value or `toggle:false` returns `changed:false,no_mutation:true`/no seq bump; invalid visible/toggle returns `invalid_request` no-op. Success bumps `seq`/`revision`, clamps pane scroll to the new header-aware table viewport, publishes snapshot, and returns `action:"toggle-cpu-lines"`, `show_per_cpu`, `view_id`, `revision`; per-view state survives refresh/tick/filter/sort/cursor/scroll and is not persisted (restored default true). |
| `toggle-mem-lines` | yes | optional `visible` bool, optional `toggle` bool (default true) | Todo 120 follow-up `m` toggle: toggle both `MiB Mem` and `MiB Swap` summary lines together via per-view `show_mem_lines` (default true); same validation/no-op/seq/revision/scroll-clamp semantics and response `action:"toggle-mem-lines"`, `show_mem_lines`, `view_id`, `revision` as `toggle-cpu-lines`; per-view state preserved and not persisted (restored default true). |
| `toggle-tree` | yes | optional `visible` bool (explicit set), optional `toggle` bool (default true; ignored when `visible` present) | Process tree mode toggle: set per-view `show_tree` (default false); rows flatten parent-before-child with `depth`, filtered matches keep ancestor chains, roots/siblings sort by active key/direction, orphans are roots and PPID cycles are broken deterministically. Explicit same value or `toggle:false` returns `changed:false,no_mutation:true`/no seq bump; invalid visible/toggle returns `invalid_request` no-op. Success resets every pane showing the view to `scroll.y=0`, bumps `seq`/`revision`, reconciles cursor by `row_id`, publishes snapshot, and returns `action:"toggle-tree"`, `show_tree`, `view_id`, `revision`; per-view state survives tick/refresh/sort/filter/cursor/scroll and is not persisted (restored default false). |
| `toggle-pause` | yes | optional `paused` bool (explicit set), optional `toggle` bool (default true; ignored when `paused` present) | Pause/resume automatic process-table sampling (owner request key `S`): set per-view `paused` (default false, returned in payload). When paused, the live sampler loop blocks before automatic scans (freezes rows/summary/sample/sampled_at; an in-flight automatic handoff is discarded), manual `tick` is a no-op with no virtual-clock advance/seq bump, and an explicit `refresh` still performs one one-shot scan while staying paused. Explicit same value or `toggle:false` returns `changed:false,no_mutation:true`/no seq bump; invalid paused/toggle returns `invalid_request` no-op. Success bumps `seq`/`revision`, publishes snapshot, and returns `action:"toggle-pause"`, `paused`, `view_id`, `revision`; state preserves sort/filter/cursor/scroll/tree/command mode and is not persisted (restored default false). |
| `move` | yes | one of `delta` (int, clamped), `index`/`row` (non-negative int, clamped), `row_id`/`id` (string; if absent falls back to delta/index behavior), optional `to:"top"\|"bottom"` | Move cursor to deterministic clamped row; selection follows cursor. Out-of-range index clamps; unknown explicit `row_id` returns `row_not_found` no-op. `revision` unchanged (only cursor/selection), `seq++`/publish. |
| `select` | yes | `row`/`index` or `row_id`/`id` | Explicitly select that row (same clamping/`row_not_found` rules); selection follows cursor. |
| `scroll` | yes | `y` (non-negative int), or `dy`/`delta` (int applied to current pane `scroll.y`) | Pane-scroll convenience equivalent to `view-scroll` bytes `y`/`dy` on the pane showing the processes view (clamped to `max(0, row_count - tableRows)` with header-aware `tableRows`); requires granted `processes` capability; updates bounded row window, `seq++`/publish, response includes `scroll`/`pane`/`view`. |
| `refresh` | no (`seq` unchanged) | — | Request an immediate re-scan. Live mode schedules the sampler's out-of-band scan (no interval clock change; when paused this performs one one-shot scan while staying paused); manual mode performs one synchronous scan at the current virtual `sampled_at` (no clock advance). A successful scan applies a normal sampled update (updates the sample index and `sampled_at`, same value in manual refresh) and follows the §3 revision/event rule: `revision++` and runtime `processes-update` only if the observable payload changed (excluding the volatile `sample`/`sampled_at` fields); response `{ok,action:"refresh",paused,view,...}` with current `seq`. Coalesced/ignored if a manual-mode scan is already in flight (live sampler coalesces to latest). |
| `interval` | no (`seq` unchanged) | `ms` integer `100..60000` (alias `interval_ms`) | Apply the effective `top.intervalMs` option to the running sampler without restarting the service (the host Options overlay sends this when the option changes). Explicit `--proc-tick-ms` keeps precedence and returns `changed:false` with the effective CLI interval. Success updates the sampler cadence, wakes it for an immediate sample, returns `{ok,action:"interval",changed,no_mutation:true,interval_ms,view_id,revision}` (view fields when a processes view exists), and advances no `seq`; invalid `ms` returns `invalid_request` no-op. |
| `tick` | no (`seq` unchanged) | — | **Test-only** deterministic step: valid only when the service was started with `--proc-manual-tick` (or in Go unit tests with the manual clock); otherwise `invalid_request` no-op. In manual mode, advance the virtual clock by exactly `interval_ms`, perform one scan synchronously, and apply it: on success advance `sample` and set `sampled_at` to the new virtual clock, increment per-view `revision` and publish `processes-update` only if the observable payload changed per §3 (ignoring the volatile `sample`/`sampled_at`), and return the updated `view` in the response. No `seq` bump. While `paused:true`, `tick` is a no-op (`action:"tick",changed:false,no_mutation:true,paused:true`, no clock/sample/revision change). |
| `signal` | no (`seq` unchanged) | selected-row target (optional `row_id` or `pid`+`starttime`; omitted means current selection), optional `signal` integer `1..64` (default `15`/SIGTERM). | Owner-requested process signal action (key `k`, command `top signal`, script `top-signal [signal]`; host-window `process-actions` capability required). Revalidates selected row `pid+starttime` and own-instance attribution, requires the service's configured proc root to be live `/proc` (fixture/custom roots return structured `unsupported`/`policy:"live_proc_required"`/`reason:"non_live_proc_root"` with `no_mutation:true` and never signal), re-reads local `/proc/<pid>/stat` immediately before `kill(2)` and requires matching `starttime` (vanished/reused -> `stale_row`, no-op). Signals `1..64` only; invalid value -> `invalid_request` no-op. Success returns `ok:true, action:"signal", signal:<n>, delivered:true, changed:false, no_mutation:true, policy:"allowed"` plus safe target attribution with no `seq`/state/snapshot mutation; `EPERM` -> `permission_denied`, other kill failure -> `signal_failed`; no PID/comm/target identity in audit logs. |
| `close` | yes | — | Destroy the singleton processes view (remove from `views`/indexes/ring and all pane tabs/history/active tabs, repair empty pane with existing deterministic fallback like `close-buffer`), stop sampler if no processes view remains, `seq++`, publish normal snapshot. Returns `{ok,action:"close",closed_view_id,focus,fallback_view,view}`. |

Notes:

- `processes` action validation, target resolution, and `base_seq` happen
  before any mutation; errors carry `no_mutation:true` and never bump `seq`.
  New structured codes introduced here are `processes_required` (only for
  `processes` op target resolution when the target is missing or not a
  processes view) and `row_not_found` (explicit unknown `row_id`); existing
  codes (`capability_denied`, `invalid_request`, `view_not_found`, `conflict`,
  `read_only_view`, `unsupported_view_kind`) keep their existing shapes.
  `view-scroll` capability denial uses `capability_denied` (never
  `processes_required`); `close-buffer` on a processes view uses
  `unsupported_view_kind` (never `processes_required`).
- The **filter prompt** is host-owned UI (existing prompt infrastructure); it
  opens via host command `top filter` or key `/` with an empty input and sends
  `processes action:"filter"` on accept (an empty submit value clears the
  filter; script `top-filter <text>` sends the explicit value). There is no
  service-side prompt state.
- There is **no** default global key for `top`. The host exposes it via the
  command registry/command palette as `top` (reachable through `A-x top` and
  the palette), which sends op `{"op":"top"}` (with `source`/`actor` audit).
  Surface-scoped host commands (implemented in 060/064) are named
  `top next`, `top previous`, `top sort cpu`, `top sort mem`, `top sort pid`,
  `top sort comm`, `top filter` (opens the existing host prompt empty; on
  accept it sends `processes action:"filter", value:<text>`; empty submit
  clears the filter, cancel is a no-op),
  `top clear filter`, `top refresh` (processes-scoped keys `g` and `Space`,
  read-only refresh preserving selection/filter/sort/scroll; `Page_Down`/`C-v`
  still page down), `top toggle attribution`, `top toggle
  command`, `top toggle cpu lines`, `top toggle mem lines`, `top signal`
  (key `k`; prominent multi-line `process-signal` prompt panel with compact
  `Send signal to PID N (comm)?` header question + standard prompt input field
  showing dim placeholder `15`, Enter signals the selected row, empty =
  placeholder/`15`, invalid `1..64` stays in prompt with no request, Escape
  cancels no-op; if the selected row is absent from the current row window,
  row 0 is selected and revealed first), and `top close`.
  They are available only while a `processes` view is focused; `top` itself is
  global in every profile. No new default global binding is added: `top toggle
  attribution` is processes-scoped and bound to `T` (window-only PROFILE/CTX/
  KIND/REF visibility default hidden; never persisted/service state), `top
  toggle command` to `c`, `top toggle cpu lines` to `1`,
  `top refresh` to `g` (with processes-scoped `Space` refresh key and
  describe-key alias; both read-only, state-preserving),
  `top toggle pause` to `S` (paused sampling; not persisted), `top signal` to
  `k` (signal prompt placeholder `15`), focused `n`/`p`
  select the next/previous process row (`top next`/`top previous` cursor/
  selection move with pane reveal, never viewport-only line scroll),
  `top toggle mem lines` to `m`, and uppercase `M`/`P` direct sort keys map to
  `top sort mem`/`top sort cpu` (describe-key aliases, always descending)
  on the processes surface only (ordinary Dir/editor keys and Dir `m`/`M`
  unaffected), shown by command-list/A-x/describe-key; `s m`/`s p` chords and
  script `top-sort` remain intact. The host omits Top's separate pane modeline
  (the procps `top - ...` title is the first content row) and renders process
  `%CPU` values as rounded integers in a compact column; service payload
  columns/cells remain unchanged.
- **Script/headless names** (normative for 060 host scripts and 059 checks):
  service ops are `top` and `processes` (with the actions above). Host script
  commands mirror the registry: `top` (optional argument `split` ->
  `open_in:"split"`), `top-sort <key> [asc|desc]`,
  `top-filter <text>`, `top-clear-filter`, `top-move <delta>`,
  `top-select <row|id:<row_id>>`, `top-refresh`, `top-tick` (only with manual
  fixture mode), `top-signal [signal]` (opens the signal prompt with the given
  signal or `15` as the placeholder; `key Enter` submits), `top-toggle-attribution [show|hide]`,
  `top-toggle-command [full|comm]`, `top-toggle-tree [on|off]`,
  `top-toggle-pause [on|off]`, `top-close`. Script commands send the same service ops with
  `source:"script"`/`actor:"script"` audit and deterministic `base_seq`.
- `processes`/`top` require the `edit` role (command also satisfies it);
  `read-only` receives `capability_denied` (`role`, `op`) before capability
  checks. A missing processes capability returns `capability_denied` with
  `capability:"processes"` (and `mode`/`no_mutation:true`), no mutation/`seq`
  bump, no sampling start.
- `processes` actions return the updated `view` and `action` (and useful
  fields such as `changed`, `row`, `row_id`, `filter`, `sort`) like `dir`.

### 2.2 Host-window-only safe actions (todo 063)

A separate, host-window-only capability `process-actions` gates the owner-
approved safe actions; it is advertised in `hello.capabilities` and requested
separately from `processes`. It is granted only when requested, the connection
role is `edit`/`command`, `--processes-access` is not `off`, and either the
transport is owner-spawned stdio or the socket connection presented the
per-instance `host_token` matching `RUNTIME/host-token`. The existing
`processes` view capability (including `--processes-access=socket`) grants view
access only and never grants `process-actions`; `hello` adds additive
`process_actions_access:{granted:bool}` and includes `"process-actions"` in
`negotiated_capabilities` iff requested and granted. Missing/denied capability,
socket-transport view-only grants, and read-only/agent/container roles return
structured `capability_denied` (`capability:"process-actions"`, `op:"processes"`,
`action`, `no_mutation:true`, no `seq` bump).

Owner-approved actions (single selected row only):

1. **Copy PID / detail text** — host-local immediate action; no service
   mutation/request/confirmation, uses the existing host clipboard path and
   never logs copied text/PID/comm. Safe on any visible row.
2. **`processes action:"focus-session"`** — focus/navigate to an existing Code
   session/view in this instance whose `buffer_id` or `session_id` matches the
   selected row's safe attribution `session`/`container` ref. No adapter/agent/
   container attach or new session is created. Eligible rows carry target
   fields `row_id` (or `pid`+`starttime`, matching if both are supplied; omitted
   means current selection) and optional `base_seq`. The service revalidates
   the currently selected row's `pid+starttime` immediately before acting;
   vanished/reused/stale/selection-changed rows return structured `stale_row`
   (`reason:"vanished|reused|selection_changed|...")` with `no_mutation:true`.
   Rows attributed to another context/profile return `action_out_of_scope`
   (`no_mutation:true`, `policy:"own_instance_only"`); no cross-instance token/
   socket/runtime reads occur. A missing mapped existing view returns
   `session_not_found` no-op. Success activates/focuses that existing view using
   the normal `base_seq`/`seq++`/snapshot/publish conventions and returns
   `action:"focus-session"`, `target_view`, `focus`, `pane`, `changed:true`,
   plus safe target attribution `kind`/`profile`/`context`.
3. **`processes action:"open-log"`** — read-only own-instance bounded log view
   for `service.log`/`host.log`. Same target revalidation/scope/error rules as
   focus-session; success returns `ok:true, action:"open-log",
   mode:"host-local", sources:["service.log","host.log"], bounded:true,
   read_only:true, no_mutation:true` with no `seq` bump and never returns log
   contents/tokens/paths. The host reads its own runtime `service.log` and
   `host.log` into an ephemeral bounded/redacted in-memory overlay (tail cap
   `32768` bytes, at most `128` lines of `240` bytes, common credential markers
   redacted); log contents are never written to host/service logs, restore,
   traces, bench artifacts or canonical state/frame.

4. **`processes action:"signal"`** — owner-requested key `k` / command
   `top signal` / script `top-signal [signal]`: if the selected row is missing
   from the current row window, selects and reveals the very first row (row 0)
   first, then opens the prominent multi-line editable host prompt panel kind
   `process-signal` (compact `Send signal to PID N (comm)?` header question +
   standard prompt input field) with the selected target captured and `15`
   shown as the dim empty-input placeholder;
   Enter submits the entered integer `1..64` (empty input means `15`), invalid
   input stays in the prompt with no service request, Escape cancels as a
   logged no-op. The host revalidates the captured `pid+starttime` and scope
   before sending `row_id`/`pid`/`starttime`/`signal`; the service allows only
   live `/proc` proc roots, revalidates server-side, re-reads local
   `/proc/<pid>/stat` starttime immediately before signalling, and calls
   `kill(2)` for that PID only. Success/failure responses are `no_mutation:true`
   with no `seq` bump (`signal`/`delivered:true` or structured
   `stale_row`/`permission_denied`/`signal_failed`/`invalid_request`/
   `unsupported`); prompt/action/audit/UI-title logs redact target info
   (`Send signal to <redacted>?`; never PID/comm).

All non-copy y/n service actions (`focus-session`, `open-log`) are confirmed
by the existing host y/n/Cancel prompt showing bounded ephemeral target info
(`pid`/`comm`/kind/profile/context); No/Cancel is a no-op (no service
request/mutation) and prompt/action logs redact the target (never PID/comm).
The signal prompt itself is the confirmation step (placeholder `15`, Escape
cancels). The host revalidates the selected row locally and the service
revalidates `pid+starttime` server-side.

**Explicitly deferred/destructive names** (`stop`, `restart`, `send-signal`,
`kill`, `terminate`, `renice`, `nice`, `setpriority`, `attach`, `detach`,
`control`, `process-control`, `pause`, `resume`, `stop-context`,
`restart-context`, `stop-container`, `restart-container`, `stop-session`,
`restart-session`) remain never implemented/enabled. An authorized
action-capable caller receives structured `unsupported` (`policy:"deferred"`,
`reason:"destructive_action_deferred"`, `no_mutation:true`, no `seq` bump);
an unauthorized caller receives `capability_denied`. The owner-requested
`signal` action above is the sole enabled process-control syscall path (live
`/proc` identity-verified selected PID only); there is still no kill/renice/
attach/adapter/container/session control path, and adding any requires a
future explicit owner decision.

### 2.3 Top option defaults, host polish, and scope (todo 064)

Top options use the existing 044/045 layers and committed schema
(`defaults < global < global_init < profile < profile init.json options`; explicit
CLI/service flags win downstream). Known keys (validated strictly by
`bin/trich-option-schema.mjs` and its Go mirror; unknown keys stay preserved):

| key | type | default / rule | consumed by |
| --- | --- | --- | --- |
| `top.intervalMs` | int | `1000`, range 100..60000 | sampler default interval; explicit `--proc-tick-ms` wins; option changes apply live via the `processes` `interval` action |
| `top.sort.field` | str | enum of valid processes sort keys, default `cpu_pct` | default sort for newly created views |
| `top.sort.direction` | str | enum `asc\|desc`, dynamic (unset derives numeric `desc` / text `asc` from the key) | default direction for newly created views |
| `top.commandMode` | str | enum `full\|comm`, default `full` | initial display mode (cmdline stays bounded/redacted per §6.2) |
| `top.showPerCpu` | bool | `true` | initial summary per-CPU lines default |
| `top.showMemLines` | bool | `true` | initial `MiB Mem`/`MiB Swap` lines default |
| `top.hiddenColumns` | array | default `[]`; items enum of column keys (`pid`, `user`, `pr`, `ni`, `virt_bytes`, `rss_bytes`, `shr_bytes`, `state`, `cpu_pct`, `mem_pct`, `time`, `comm`, `profile`, `context`, `kind`, `ref`) | host-rendered column visibility (payload `columns` stays complete/normative) |
| `top.units` | str | enum `human\|bytes`, default `human` | host-rendered memory/size cell units (`K/M/G` vs exact bytes) |

The Options overlay (`A-x options`, `/` profile or global scope) lists all
effective options including these keys and their source/shadowed metadata;
Enter toggles bools and cycles enum values, `top.intervalMs` steps through
bounded presets, script `options set/delete` validates whole values
(invalid/out-of-range/enum/item values rejected without echoing values), and
`d`/delete/reset removes the selected layer key so the value falls back
profile -> global -> default. Overlay edits persist through the existing
scope-aware window-state bridge only to the selected profile/global store;
host-rendered `top.hiddenColumns`/`top.units` apply live, while service-consumed
keys apply to new/restored views after the profile config is next generated
(new service launch/restart, like other launcher-consumed options). Option
stores/logs/artifacts never contain process rows/PIDs/comm/cmdline/env or
secret values; option values are never echoed in validation/bridge logs.

Host polish (processes-scoped only; no new global keymap defaults):
- Existing `s m`/`s p` presets, header clicks, and
  `top sort <key>` commands share the service `sort` action
  (`toggle:true` on same field, default direction on switch); direct `M`/`P`
  send explicit descending sorts so repeated presses never flip to ascending
  idle/zero rows. Command registry
  adds processes-scoped commands for every sort key (`comm`, `context`, `cpu`,
  `kind`, `mem`, `ni`, `pid`, `ppid`, `pr`, `profile`, `ref`, `rss`, `shr`,
  `state`, `threads`, `time`, `user`, `virt`), discoverable via A-x /
  describe-key without conflicting with Dir `s` chords (`s n`/`s t` stay
  unbound no-ops on top).
- Filter prompt (`top filter` / command) keeps a bounded history (16 entries x
  160 bytes, newest first) recalled with Up/Down or A-p/A-n inside the
  top-filter prompt only; it persists per profile in `<profile-dir>/hist.json`
  (`histories.top`; see host-wayland/README.md prompt history store; never
  written to restore/option stores), history-store logs carry counts only and
  prompt text remains redacted in UI logs, and it does not change pending-key/
  echo/prompt precedence (typing in the prompt never shows a pending `[s]`).
  Filter text is still excluded from logs/artifacts.
- Header geometry, sort-direction marker, summary visibility toggles (`1`/`m`
  or option defaults), selection highlight, scrollbar table-viewport
  alignment, resize/windowed layout, theme/font/zoom, pane modeline, and tab
  title/icon behavior stay coherent with §1.2/§1.3, `view-scroll`, and the
  existing host tests (131/132/145/158/160/161 plus focused 163).

---

## 3. Update, `seq`, and subscription policy

- **Live samples are runtime view updates, not context mutations.** Applying a
  background sample (or `refresh`/`tick`) NEVER increments context `seq`,
  changes canonical `.state`/`.frame`/`.trace`, mutates editable buffers,
  changes restore state, or publishes a normal mutation `update` event.
  Consequently an editor client holding `base_seq: N` for an edit is NOT
  conflicted by any number of samples: its `base_seq` stays valid and
  `conflict` only occurs from real mutating ops. Conversely `base_seq`
  preconditions on `top`/`processes` actions check the unchanged context `seq`.
- **Per-view revision:** each `processes` view has `processes.revision`
  (monotonic, starts at 1 on the first applied sample or config change;
  0/omitted in the redacted placeholder). It increments exactly once per
  applied sample/refresh/tick whose observable payload (summary values other
  than the volatile fields below, rows, state/error, scan counters) changes,
  and once per successful `sort`/`filter`/`clear-filter` config change. For
  this comparison the volatile summary fields `sampled_at` and `sample` are
  excluded: every successful sample/refresh/tick updates `summary.sample` and
  `summary.sampled_at` (and the view's sample index/timestamp), but those
  fields alone never advance `revision` and never emit `processes-update`; an
  applied sample whose remaining summary/rows/state/scan counters match the
  previous applied sample is a no-op (no revision/event). `pending`/`ok`/
  `stale`/`error` transitions and recovery are observable changes.
  Cursor/selection moves (`move`/`select`) do NOT advance `revision` (they
  still bump `seq`/publish as normal UI mutations, like Dir cursor nav); pure
  no-op actions do not advance it. The generic `SurfaceView.content_revision`
  mirrors `processes.revision` (monotonic >=1, never reused for changed
  content). `sample` is the applied sample index; `sampled_at` is its clock
  timestamp. Samples/refresh/tick do not bump `seq`; `top`/layout ops and the
  mutating `processes` actions (`sort`,`filter`,`clear-filter`,`move`,`select`,
  `scroll`,`close`) do (`seq++` normal snapshot/publish).
- **Subscription event:** applying a sample/refresh/tick that changes the
  observable payload (advances `revision`, including state transitions; ignores
  the volatile `sample`/`sampled_at` fields as above) sends an additive
  coalesced event to authorized subscribers (unchanged no-op samples emit
  nothing):
  ```json
  {"v":1,"type":"event","event":"processes-update","subscriber":"sub-0",
   "seq":12,"view_id":"view-2","revision":3,"sampled_at":2000,
   "processes": { ... the same bounded processes payload ... }}
  ```
  It carries the current unchanged `seq`, the bounded `processes` payload (same
  window/overscan/caps as `view`; legacy and windowed subscribers both get the
  bounded payload), and no `state`/`frame`. Unauthorized subscribers never
  receive `processes-update`; their next normal `update` (or explicit `view`)
  shows the redacted placeholder. Initial `subscribe` snapshots follow the
  existing rules and include the current bounded payload (or redaction).
- **Coalescing and slow subscribers:** reuse the existing bounded mailboxes.
  The sampler-to-loop handoff holds at most one latest pending sample result
  per view (newer result replaces an unapplied older one; counter
  `samples_coalesced` increments). Each subscriber's existing bounded mailbox
  (`--subscribe-queue`, default 4) holds complete messages; when full the
  oldest pending message is dropped and the latest kept, so stale
  `processes-update` or `update` messages are safely collapsed. Publication
  never blocks the serialized loop; slow socket clients are closed by the
  existing response-queue/write-timeout policy. No new subscriber kind or
  unbounded buffer is added.
- **Deterministic ticks:** for tests, the service accepts a test-only
  `--proc-manual-tick` flag (not exposed by the launcher by default) and/or an
  injected Go clock in unit tests. In manual mode no wall-clock timer or
  background tick runs: `top` performs the initial sample synchronously before
  responding (so the first response is deterministic, `state:"ok"` or error,
  `sampled_at:0`, `sample:0`), and `processes action:"tick"` advances by exactly
  `interval_ms` and scans synchronously (state changes to fixture files made
  between ticks produce deterministic deltas/CPU%). `refresh` re-scans without
  advancing the virtual clock. No sleeps, wall-clock timestamps, goroutine
  scheduling, or host load may affect fixture traces. Live mode (`--proc-manual-tick`
  unset) runs the background goroutine described in §4; its immediate first
  sample is off-loop and may still be `pending` at the `top` response, arriving
  as a `processes-update`.
- **Host integration:** host rendering consumes `processes` from `view` and
  `processes-update` events, sending `source:"window"`, `actor:"window"`,
  `base_seq:<current seq>` on actions. Host UI must not expect `seq` to advance
  at the sampling rate; it redraws on `processes-update`/`update` and on its
  own responses.

---

## 4. Sampling lifecycle

- **Scope and goroutine:** the context service owns one sampler for its
  singleton `processes` view. Sampling runs in a background goroutine off the
  serialized context loop; the loop only applies complete sample results and
  validates op preconditions. No new daemon/process/shared data source is
  created.
- **Start/stop:** the sampler starts only when a live `processes` view is
  created/restored/opened for an authorized context (`top` or restore load).
  The sampler stops (cancels in-flight scan, joins goroutine before shutdown)
  when the last processes view is destroyed (`processes action:"close"`, tab/
  pane removal of its last occurrence) or on context shutdown
  (`quit`/`lifecycle action:"quit"`/SIGTERM/SIGINT). No timer/goroutine scan
  runs while no processes view exists. Live mode performs an immediate scan at
  start (no initial interval wait); manual mode performs the initial sample
  synchronously as in §3.
- **Flags:** `--proc-root PATH` (default `/proc`; validated non-empty directory
  at scan time; not client-settable) and `--proc-tick-ms N` (default `1000`,
  valid positive integer `1..60000`; reported as `summary.interval_ms`).
  `--proc-manual-tick` is the test-only deterministic mode flag. `proc-root`
  is read-only; no writes/creates/renames/deletes are ever performed under it.
  Sampler scans are bounded: at most `processesMaxRows` numeric PID dirs
  (ascending), bounded per-file reads (e.g. read at most 4 KiB for `stat`/
  `statm`/`status`/`comm`; never follow symlinks out of `--proc-root`), and
  no reads of `/proc/<pid>/environ`, `/proc/<pid>/fd`, `/proc/<pid>/mem`, or
  arbitrary files.
- **Overrun/backoff:** at most one scan is in flight. Automatic ticks that
  arrive while a scan is in progress are skipped (no queued backlog); if a
  scan's duration `d >= interval_ms`, after applying it the next automatic
  scan waits `min(5*interval_ms, max(interval_ms, d))` from completion
  (exponential-free bounded backoff, cap `5*interval_ms`); normal scans reset
  the backoff to `interval_ms`. Manual mode ignores wall-clock timing (`tick`
  is explicit). `lifecycle` may expose additive counts
  (`processes:{running,paused,interval_ms,samples,skipped_backoff,samples_coalesced,
  last_duration_ms}`) with no process/row data.
- **Error state:** a failed system-file scan (missing/unreadable `/proc/stat`,
  `/proc/meminfo`, `/proc/loadavg`, `/proc/uptime`, or malformed required
  content) keeps the last successful rows/summary and sets
  `summary.state:"stale"`, `summary.stale:true`, bounded `summary.error` code;
  if no successful sample exists, `state:"error"`, rows empty, default summary
  values. Recovery returns `state:"ok"`, clears `error`/`stale`, and applies
  the new sample. Transitions are observable revisions/`processes-update`
  events. **Per-PID failures never fail the scan:** missing/vanished files
  (`ENOENT`/`ENOTDIR`), permission/read errors (other than ENOENT), and
  malformed/non-numeric entries are counted (`skipped_missing`,
  `skipped_denied`, `skipped_malformed`) and skipped; the PID row disappears
  until it can be read again. A PID vanishing between directory enumeration
  and file read is a normal `skipped_missing`. Baselines are pruned when a
  stable id is no longer seen (bounded memory) and reset if `starttime`
  changes (PID reuse).
- **CPU/unit assumptions:** `USER_HZ=100`, `utime`/`stime` are clock ticks
  (`field 14`/`field 15` of `/proc/<pid>/stat`), `/proc/stat` tick deltas use
  the same `USER_HZ`, page size is `os.Getpagesize()` (reported). First
  observation of any process id sets `cpu_pct_ready:false`, `cpu_pct:0` and
  records the baseline; the next sample computes the delta and sets
  `cpu_pct_ready:true`. A process absent for one sample loses its baseline and
  starts again at not-ready on reappearance. Summary CPU uses the same
  first-sample blank/zero `ready:false` rule.
- **Parsing sources:** `/proc/stat` (`cpu ` aggregate and per-`cpuN` deltas;
  malformed per-CPU lines degrade by omission), `/proc/loadavg`, `/proc/meminfo`,
  `/proc/uptime`, per-PID `stat` (authoritative pid/comm/state/ppid/priority/
  nice/utime/stime/threads/starttime/vsize/rss fallback), `statm` (virtual-size
  pages field 1 for VIRT, resident pages field 2 for RSS, shared pages field 3
  for SHR; RSS falls back to stat field 24 pages, VIRT to stat field 23 bytes),
  `status` (`Name:` fallback if comm unavailable; `VmRSS:` KiB fallback if both
  statm and stat rss unavailable; `Uid:` real uid for bounded `user` lookup),
  `comm` (trimmed newline fallback when stat comm is missing/empty), and
  bounded `cmdline` (`processesMaxCmdlineBytes+1` bytes, redacted; §6.2).
  Account names use a bounded cached `/etc/passwd` parse (64 KiB cap, 4096
  entries, safe charset) with numeric fallback and uid 0 -> `root`; no other
  login/account/secret files, utmp, environ, or arbitrary files are read.
  `/proc/<pid>/environ` is never opened (hard rule). Parse `stat` by locating
  the **last `)`** in the line to delimit the parenthesized comm (so comm may
  contain spaces and `)`); malformed fields/negative pid are skipped.

---

## 5. Fixture procfs layout (Stage 1 ships this)

Fixture roots live under `logic-go/fixtures/procfs/` (checked-in
small roots) plus a deterministic large-root generator. A fixture root is a
plain directory passed as `--proc-root`.

```
logic-go/fixtures/procfs/
  README.md
  basic/
    stat          # /proc/stat-shaped aggregate cpu + cpuN lines
    loadavg       # "0.25 0.50 0.75 1/123 4567\n"
    meminfo       # MemTotal/MemFree/MemAvailable/Buffers/Cached/SwapTotal/SwapFree kB
    uptime        # "100.50 90.10\n"
    1/
      stat        # "1 (init) S 0 1 1 0 -1 ..." deterministic fields
      statm       # "<size> <resident> <shared> ..." pages
      status      # "Name:\tinit\nUid:\t0\t0\t0\t0\nVmRSS:\t 1024 kB\n..."
      comm        # "init\n"
    1001/
      stat        # comm with a space: "1001 (proc one) S 1 ... 10 5 ... 2 ... 500 ... 256 ..."
      statm       # resident pages giving rss_bytes = pages * os.Getpagesize()
      status
      comm        # "proc one\n"
  tricky/
    10/  stat "10 (weird (proc) name )) S ..."  (comm contains spaces and parens; comm file too)
    11/  stat + status + comm, NO statm (rss falls back to stat field 24)
    12/  stat + statm + status, NO comm (comm falls back to stat parenthesized comm)
    13/  stat malformed (missing/non-numeric fields) -> skipped_malformed
    14/  directory with no stat (simulates vanished/missing process) -> skipped_missing
    15/  stat is a directory (read error, deterministic even as root) -> skipped_denied
    16/  stat with non-numeric utime/starttime -> skipped_malformed
    17/  stat + statm + status + empty comm (comm falls back to status Name)
  large/   # optional generated root, not checked in; see generator below
```

- All fixture file contents are ASCII/UTF-8 deterministic with trailing newline (including `Uid:` in `status`);
  `stat` lines follow the real `/proc/<pid>/stat` field order (field 1 pid,
  field 2 `(comm)`, field 3 state, field 4 ppid, field 14 utime, field 15 stime,
  field 20 threads, field 22 starttime, field 24 rss pages). `meminfo` values
  are in kB as on Linux (`MemTotal: 4096000 kB` etc.); `statm` first field is
  total pages and second field resident pages.
- `tricky` fixtures cover comm with spaces/parens (parse the last `)`), missing
  `statm`/`comm` fallbacks, missing/vanished `stat`, unreadable/denied entry,
  and malformed/non-numeric fields. Tests may copy `tricky` to a temp dir and
  mutate it between manual ticks (for example changing `utime`/`stime` or
  deleting a pid directory between `top` and `tick`) to prove CPU deltas and
  vanish handling without wall-clock races.
- **Large fixture:** checked-in deterministic generator
  `logic-go/fixtures/procfs/generate-large.mjs`:
  `node generate-large.mjs <dest-dir> [count]` defaults to `count=1024`,
  writes `stat`, `loadavg`, `meminfo`, `uptime`, and PID directories
  `1000..1000+count-1` with `comm = "proc-<pid>"`, deterministic
  state/utime/stime/starttime/threads/rss values (e.g. state `R` when
  `pid % 37 == 0`, `Z` when `pid % 101 == 0`, else `S`; `utime = pid % 50`,
  `stime = pid % 7`, `starttime = 500 + pid`, `threads = 1 + (pid % 8)`,
  `rss` pages = `(pid % 64) + 1`) and matching `statm`/`status` (including
  `Uid: 0`) / `comm`. Go tests
  may use an equivalent Go helper with the same template; the large fixture
  must exceed the viewport+overscan and cap tests (1024 processes) so windowed
  payload assertions are meaningful.
- **Environ trap:** each fixture PID directory also includes an `environ` file
  containing `TRICH_SECRET_SHOULD_NOT_BE_READ=<unique sentinel>` (the decoy is
  never read; tests assert the sampler never opens any `*/environ` path and
  the sentinel never appears in any response, event, state/frame, log, trace,
  restore, or check output). Each PID directory also has a bounded `cmdline`
  decoy such as `proc-<pid>\0--password=TRICH_SECRET_SHOULD_NOT_BE_READ-cmdline-decoy`;
  todo 120 reads it by default under §6.2 redaction, so raw
  `TRICH_SECRET...`/`cmdline-decoy`/`--password=...` must never appear while
  the redacted `--password=[redacted]` form may. Fixture `status` files include
  `Uid:\t0\t0\t0\t0` so `user` resolves deterministically to `root`.
- Stage 1 ships `fixtures/procfs/basic`, `tricky`, `README.md`, and the
  generator; no fixture contains real host data or real secrets.

---

## 6. Security and visibility (explicit decisions)

### 6.1 Host-wide data boundary

Default policy: **host-window-only**, enforced server-side per connection. A
new `processes` capability is required to open/see process data and is never
granted by ordinary role negotiation alone:

- New service flag `--processes-access MODE` with modes `host` (default),
  `socket`, `off`.
  - `host`: stdio connections (owner-spawned, non-network) are host-authorized;
    on socket transport, a connection is authorized only if its `hello`
    requests the `processes` capability **and** supplies the per-instance
    `host_token` matching the service's host capability token. The service
    generates a second random token file `RUNTIME/host-token` (`0600`) beside
    `token` (socket mode; removed on clean exit like `token`). The launcher
    (060) passes the host-token path/file only to the host window; it is never
    mounted into agent/opencode containers, never put on argv/env, never
    printed/logged, and never included in status/restore/bench output. Existing
    agent/container clients that possess only `token`/the context socket are
    denied the capability by default. A wrong/missing `host_token` does not
    grant the capability (no secret echo; process ops return
    `capability_denied`).
  - `socket`: explicitly opts in to granting the `processes` capability to any
    authenticated `edit`/`command` connection that requests it (trusted/test
    setups, including socket-based fixture checks). Still denied to
    `read-only`.
  - `off`: no process data/sampling; `top`/`processes` return
    `capability_denied` (`capability:"processes"`, `mode:"off"`), restored
    processes views stay redacted (`reason:"processes_disabled"`) with no
    sampler.
- `hello` (additive; no `view_schema` negotiation change, and processes payloads
  work in both schema 1 and 2):
  - Clients request `"capabilities":["processes", ...]` alongside
    `view-window-v1`/`view-only-events`; unknown-capability handling is
    unchanged.
  - The advertised `capabilities` list gains `"processes"` as a supported,
    requestable capability (advertised regardless of access mode/role; it grants
    nothing by itself).
  - `surface_kinds` gains `"processes"` alongside the existing kinds (existing
    entries/order preserved, `"processes"` appended:
    `["editable","external-stream","listing","output","processes"]` or additive
    membership including `"processes"`).
  - Response adds `processes_access:{"mode":"host|socket|off","granted":bool}`.
    `negotiated_capabilities` includes `"processes"` iff the client requested
    it **and** it was granted for this connection (mode/role/`host_token`);
    a requested-but-denied/ungranted request omits it from
    `negotiated_capabilities`. Existing windowed negotiated entries are
    unchanged.
  - Existing `denied_capabilities` semantics stay unchanged (`shell`/`lsp`/
    `clipboard` as today; never add `"processes"` there); denial is reported by
    `processes_access.granted:false` and absence from `negotiated_capabilities`.
  - Authorization is per connection; all snapshots/events/`view` responses are
    encoded per-connection with redaction for ungranted connections.
- Role matrix for processes:
  - `read-only`: always denied process data/ops (`top`, `processes`,
    `view-scroll` on processes -> `capability_denied`; `view`/`state`/
    `subscribe` see only the redacted placeholder). Read-only may still
    inspect layout metadata.
  - `edit` with granted capability: all `top`/`processes`/sort/filter/cursor/
    scroll/close/refresh/tick actions and normal layout ops.
  - `edit` without capability: `top`/`processes`/process-target `view-scroll`
    return `capability_denied` (`capability:"processes"`, `no_mutation:true`);
    `view`/`subscribe` redacted; layout focus/tab/pane/history still work on
    existing tabs (no process payload).
  - `command` with granted capability: same as `edit` plus existing
    `restore-save`/`lifecycle`/`quit`; without grant: same denial as edit
    (command role alone never grants process data).
- Observation is read-only except the explicit host-window `signal` action
  (`processes action:"signal"`, key `k`) gated by `process-actions` and
  identity-verified against live `/proc` (selected PID only, signals `1..64`);
  there is no kill/renice/attach or filesystem/env read from clients, and all
  other destructive names remain deferred and owner-gated.

### 6.2 Procfs content and redaction

- **Never read `/proc/<pid>/environ`** (or the fixture `environ`) in any code
  path. No environment values, tokens, or secrets are read, stored, logged, or
  exposed.
- **Command lines: default full-command display with bounded/redacted
  sampling (todo 120 supersedes v1 cmdline-off by owner request):** the
  sampler reads at most `processesMaxCmdlineBytes+1` (257) bytes from
  `/proc/<pid>/cmdline` (same bounded O_NOFOLLOW dirfd reader, fixture roots
  supported; missing/denied/empty falls back to `comm`). Row payloads always
  include `cmdline` (redacted display string) and `cmdline_truncated` (bool),
  with `processes.command_mode` `"full"` by default and `"comm"` after `c` /
  `processes action:"toggle-command"`; toggling never changes sampling or
  persisted state. Follow-up `M`/`P` sorts, `1`/`m` visibility toggles, and
  table-viewport scrollbar state also never sample/read secrets or persist
  display state; logs carry only counts/flags/actions (never summary text,
  cmdline, comm, PIDs, or env). The normative redaction transform is: split on NUL, join
  with single spaces, replace control/NUL bytes and invalid UTF-8
  deterministically (NUL delimiters split; controls/invalid bytes -> `?`),
  trim trailing NUL/CR/LF, truncate to 256 bytes at a UTF-8 boundary and mark
  `cmdline_truncated:true` when the bounded read or truncation cut bytes.
  Redact any argument whose key or whole token matches (case-insensitive)
  `pass(word|wd)?`, `secret`, `token`, `auth`, `credential`, `api[-_]?key`,
  `key`, `session`, `cookie`, `bearer`, `private`, or `password`-style flags
  (`--password X`, `--token=X`), or whose value looks like a high-entropy
  token/JWT/hex/base64 credential or URL with userinfo: replace the value(s)
  with `[redacted]` (keeping a sensitive `key=` prefix; dropping standalone
  secret values; bare secret flags consume/redact the following value).
  Ambiguous short key markers (`pass`, `auth`, `key`, `session`, `cookie`,
  `bearer`, `private`) match whole delimited key components, and recognizable
  filesystem paths (absolute, `./`, `../`, `~/`, or multi-segment relative)
  are not reclassified as high-entropy tokens unless their key itself is
  sensitive (so `--token-file=/path` still redacts the value while
  `--runtime-dir /path` and argv[0] paths remain visible). Raw
  unmatched command lines are still never written to logs, traces, restore,
  errors, or bench artifacts, and `/proc/<pid>/environ` is never read.
- **Action audit logging:** safe additive logs (`process_action` service stderr
  and `host_processes_action` host stdout) carry only action name, result/ok,
  source/actor, target attribution `kind`/`profile`/`context` where safe,
  policy decision/reason and `no_mutation`; never PID/comm/cmdline/env/raw
  paths/log contents/tokens/secrets. Confirmation prompt target info is
  ephemeral/display-only and redacted in prompt logs.
- **Logs/traces/snapshots/restore/bench:** no process rows, PIDs, comm, command
  lines, detail/children, action target identity, log contents, environment, or tokens in:
  - canonical `.state`/`.frame`/`.trace` (unchanged editable-only contracts),
  - restore files or `restore-save` responses (view config only, §7),
  - service logs/stderr or structured error messages/fields (what is logged is
    counts/revisions only: `processes sampler start/stop view=<id>
    interval_ms=N`, `processes sample tick=N revision=R rows=N state=ok`,
    skipped/backoff counters; never PID/comm/cmdline/env/token),
  - bench/check artifacts (aggregate counts/timings/revisions only).
  Runtime wire snapshots/events to granted clients necessarily carry the
  bounded table, but are never persisted or written to artifacts. Error
  messages never echo untrusted proc content or tokens; fixture/secret tests
  assert the sentinels never appear.
- Sampler reads are read-only and bounded; symlinks under `--proc-root` are not
  followed outside the root; client requests cannot choose arbitrary paths.

---

## 7. Restore rules

Only **view configuration** is saved/restored for `processes`. The restore JSON
key on a `restoreView` entry is **`"processes"`** (matching `"listing"` for Dir
views; the internal Go type is `restoreProcesses`, clearly distinct from the
JSON key, which is always `"processes"`):

```json
{
  "views": [
    {"id": "view-2", "kind": "processes", "surface": "top", "title": "top",
     "processes": {
       "sort": {"key": "mem_pct", "direction": "desc"},
       "filter": "proc",
       "cursor": 2,
       "selected_id": "1001:500"
     }}
  ]
}
```

**Normative restore schema and validation (one place):**

- `restoreView` gains the additive pointer field
  `Processes *restoreProcesses` with JSON tag `json:"processes,omitempty"`. It
  is emitted only on a `processes` view entry. On load, an absent or `null`
  `"processes"` value for a `kind:"processes"` view means all defaults below;
  on any other view kind `"processes"` must be absent (any present value,
  including `null`, -> reject).
- `restoreProcesses` (internal Go type for the JSON object under `"processes"`):
  - `sort` (`restoreProcessSort`, JSON object, always emitted when `processes`
    is present; absent/`null` on load means the defaults): `key` string,
    one of `pid`,`ppid`,`comm`,`state`,`cpu_pct`,`rss_bytes`,`mem_pct`,
    `threads`,`profile`,`context`,`kind`,`ref` (default `"cpu_pct"` if absent/null); `direction` string,
    `"asc"` or `"desc"` (default derived from the effective key: `"desc"` for
    numeric keys `cpu_pct`,`rss_bytes`,`mem_pct`,`threads`,`pid`,`ppid`;
    `"asc"` for text keys `comm`,`state`, if absent/null). `sort.key` and
    `sort.direction` are always emitted on save (no `omitempty`).
  - `filter` string, default `""`, maximum `processesMaxFilterBytes` (128)
    bytes of valid UTF-8, no NUL/control bytes; empty matches all rows. Always
    emitted on save (including `""`; no `omitempty`).
  - `cursor` non-negative JSON integer, default `0`; always emitted on save
    (including `0`; no `omitempty`). The saved value is the 0-based cursor index
    into the saved sorted+filtered list; it is clamped on load after the fresh
    sample (no upper-bound rejection on load beyond integer/range validity).
  - `selected_id` optional string, default `""`/absent; maximum 64 bytes of
    valid UTF-8, no NUL/control bytes. Tag `json:"selected_id,omitempty"` (not
    emitted when empty); on save it is the current selected row's stable id
    (`<pid>:<starttime>`) or omitted when no row is selected. Absent/`""` means
    no saved id; a syntactically valid id that no longer matches any fresh row
    simply falls back to `cursor` (not a restore error).
- **Transactional validation rejection:** before serving, reject the whole
  restore cleanly (`exit 2`, no partial mutation, no untrusted value echoed) if:
  `"processes"` is present (including `null`) on a non-`processes` view, or is
  neither an object nor `null` on a `processes` view;
  a `processes` view has a non-empty `buffer` or non-null `external`/`listing`
  object; the restore contains more than one distinct `kind:"processes"` view
  record; `sort` is not an object/null, `sort.key`/`sort.direction` is
  non-string or unknown; `filter` is non-string, invalid UTF-8, contains
  NUL/control, or exceeds 128 bytes; `cursor` is non-integer or negative; or
  `selected_id` is non-string, invalid UTF-8, contains NUL/control, or exceeds
  64 bytes.
- Missing/`null` `processes` object defaults to
  `sort:{key:"cpu_pct", direction:"desc"}, filter:"", cursor:0, selected_id:""`;
  omitted nested fields default individually as listed above.
- **Persisted:** view id/kind/surface/title, layout/tab/active tab/focus/history
  (existing restore fields), pane `scroll` (existing layout restore field), and
  the `"processes"` object above (`sort.key`/`sort.direction`, `filter`,
  `cursor`, optional `selected_id`). `restore-save` writes the current sort/
  filter/cursor/selected row id configuration.
- **Never persisted:** `summary`, `sampled_at`, `sample`, `revision`, `rows`,
  `columns` (recomputed deterministic), `detail`/children, `pid`/`ppid`/`user`/
  `uid`/`pr`/`ni`/`comm`/`state`/`cmdline`/`cmdline_truncated`/CPU/RSS/VIRT/
  SHR/TIME+/memory/task/scan counters, command lines, `command_mode`,
  `show_per_cpu`, `show_mem_lines`, `show_tree`, `paused`, environment,
  action target identity, log overlay contents, errors, `host_token` or any
  token, sampled rows/events. Restored processes views resume the configured
  default display configuration (`top.commandMode` default `"full"`,
  `top.showPerCpu`/`top.showMemLines` default `true`) without persisting any
  sampled cmdline text or display-mode/visibility state; saved `processes`
  sort/filter/cursor/selected_id still override the `top.sort.*` option
  defaults on load. Process data and summary/rows are absent from the restore
  file even if a sample was visible when saved.
- **On load:** restore creates/recreates the single `processes` view record in
  the saved layout. The same view id may be referenced by multiple pane/tab
  occurrences in the saved layout (one record, multiple occurrences, as with
  split views); two distinct `processes` view records reject the restore.
  Restore starts the sampler unless `--processes-access=off` (off mode creates
  no sampler and serves the redacted placeholder with
  `reason:"processes_disabled"`, §1.4/§6).
  - Live mode: the first served view shows the tab/config with
    `state:"pending"`, `sample:-1`, empty rows and no process data; the sampler
    then performs its immediate off-loop first sample, delivered as a
    `processes-update` (§3/§4).
  - Manual mode (`--proc-manual-tick`): restore performs the initial scan
    synchronously before serving the restored view (same deterministic rule as
    `top` in §3), so the first served view has `state:"ok"` or `"error"`,
    `sampled_at:0`, `sample:0`, and deterministic fixture rows; there is no
    `pending` frame in manual mode.
  - **`selected_id`/`cursor` reconciliation:** on the first fresh sample, apply
    the saved `sort`/`filter` to compute the sorted+filtered row list `N`. If
    the saved `selected_id` is non-empty and matches a row's stable id in that
    list, set cursor to that row's 0-based index (selection follows cursor).
    Otherwise (no `selected_id`, or it matches no fresh row) clamp the saved
    `cursor` to `0..max(0,N-1)` and select that row (no rows -> cursor `0`,
    selection `null`). The saved `selected_id` is not separately re-applied
    after the first fresh sample; later samples use the live §1.3
    reconciliation rule (current selected stable row id when present, else
    clamped index). Pane scroll is clamped to the fresh row count.
- `restore-save` itself does not bump `seq`; sampling afterward never bumps
  `seq`.
- A restored processes view is still subject to per-connection redaction
  (§1.4); restore never bypasses capability checks. Duplicate/closed-tab
  layouts follow the existing restore rules; a closed last occurrence has no
  view to restore.

---

## 8. Acceptance scenarios and checks

1. **Deterministic fixture trace (Stage 1/059):** committed trace/fixture
   `logic-go/fixtures/processes-fixture-trace.jsonl` plus
   `logic-go/processes-check.mjs` registered as a stage in
   `logic-go/test.sh`. Runs the v1 service over `fixtures/procfs/basic` and
   `tricky` with `--proc-manual-tick --proc-tick-ms 1000` and asserts exact
   deterministic `top` payload/summary/columns/stable ids (`<pid>:<starttime>`),
   first-sample `cpu_pct:0`/`cpu_pct_ready:false`, tick-1 CPU delta correctness
   after fixture utime/stime mutation, `top` `open_in:"current"`/`"split"`
   placement matrix (`created` values, single view record, repeated split adds
   a pane occurrence with source tabs untouched), sort/filter/clear-filter/
   cursor/selection/scroll/refresh/tick actions, read-only rejection
   (`read_only_view` with no state/`seq` change) for apply edit/key/command/
   search events including undo/redo plus save/save-as/revert-buffer,
   `save-all` skipping the view, `close-buffer` -> `unsupported_view_kind`,
   malformed/missing/denied/vanishing skipped handling, comm with spaces/parens
   (last `)` parse), and the large fixture (`generate-large.mjs 1024`) with the
   §1.3 payload invariants (`len(rows) == min(row_count - row_start,
   viewport.rows + 8, 256)` before the byte cut, <= 256 KiB, `line_count ==
   row_count == filtered_count`, `window.start_row == row_start`,
   `window.row_count == len(rows)`).
2. **Secret non-leak / no-environ assertion:** in `processes-check.mjs` and Go
   unit tests, assert no `environ` path is ever opened (reader hook/decoy
   sentinel), the `environ`/cmdline decoy sentinels and capability tokens never
   appear in state/frame/trace/view/events/logs/stderr/errors/restore/bench
   outputs, and restore-save contains only view config (the `"processes"` JSON
   key with `sort`/`filter`/`cursor`/optional `selected_id`, no rows/summary).
   Includes default full-command bounded/redacted `cmdline` assertions,
   truncation/UTF-8 boundary, missing/empty fallback, secret-pattern redaction
   (password/token/api-key/bearer/JWT/hex/base64/URL userinfo), and no raw
   cmdline/`--password=`/`cmdline-decoy` leaks; `c`/`toggle-command` default
   full and toggle back/forth state preservation plus restore default full.
   Follow-up `TestProcessesFollowupTogglesHeaderScrollAndRestore` covers
   `toggle-cpu-lines`/`toggle-mem-lines` default/payload fields, header-row
   formulas (8/7/6/5 for 2 CPUs), pane/view-scroll header-aware clamp, state
   preservation across tick/refresh/sort/filter/move/scroll, explicit
   visible/no-op/invalid/`toggle:false` validation, row/column preservation,
   and restore defaults without persisted visibility fields; `processes-check.mjs`
   checks the same protocol contract plus multi-CPU header formulas.
3. **Role/visibility denial test:** in `processes-check.mjs` (stdio + socket
   modes): `read-only` gets `capability_denied` for `top`/`processes`
   (no seq bump/sampling) and redacted placeholder in `view` even after an
   authorized host opens `top`; socket `edit` without `host_token` in default
   `host` mode is denied and sees redaction; with `--processes-access=socket`
   (or valid `host_token`) edit/command requesting `"processes"` sees rows;
   command role alone denied; `--processes-access=off` denies all and never
   samples. Multi-client assertions prove per-connection redaction and no
   leaked rows in unauthorized subscriber events.
4. **Host headless Weston scenario (Stage 2/060; expanded todo 120):**
   Existing `tests/131-top-processes.sh` and `tests/132-top-attribution.sh`
   cover A-x/registry/script open, summary/table render, sort/filter/cursor/
   scroll/click, chords, attribution, windowed updates, denial/redaction,
   error/off/restore, and PPM/log non-leak (updated for multi-line header-row
   geometry and trailing attribution columns). `tests/219-top-attribution-toggle.sh`
   covers default-hidden attribution columns, window-only `T`/command/script/
   A-x/describe-key toggle, exact content-width change, state preservation,
   detail-overlay retention, and surface scoping/non-leak. Todo 120 adds
   focused `tests/145-top-layout-cmdline.sh` covering the procps multi-line summary
   blocks (`top - ...`, `Tasks:`, `%CpuN`, `MiB Mem`, `MiB Swap`, status/trich
   line) and header-aware click/scroll geometry, default full-command display
   and redacted/truncated cmdlines, `c`/rawkey/command/script/A-x/describe-key
   `top toggle command` binding (processes-scoped only), per-view state
   preservation across sort/filter/cursor/tick/refresh/scroll, selection
   highlight/PPM frame changes, and no sentinel/token leaks in logs/PPMs.
   Todo 120 follow-up `tests/158-top-followup.sh` covers direct `M`/`P`
   memory/CPU sorts (script + live rawkey shift tokens, repeat descending,
   `P` after table scroll resets to row_start 0, `s m`/`s p` intact),
   `1` per-CPU %Cpu-line toggle + aggregate fallback,
   `m` MiB Mem/MiB Swap toggle, command-list/A-x/describe-key discovery,
   dynamic header-row click/scroll clamp (8/7/6/5), scrollbar track/thumb/
   arrows/drag hit-testing aligned only to the table viewport (summary/header
   rows never target the scrollbar), dark/light PPM gutter-top evidence across
   toggles, surface scoping on editable, and secret/token non-leak in logs/PPMs.
   `tests/225-top-tree.sh` covers Top tree mode key `t`/rawkey/script/command/
   describe-key/A-x discovery, `show_tree` service/layout logs, sibling sort
   and ancestor-preserving filter, tree toggle PPM frames, editable-surface
   scoping, and no secret/token leaks in logs/PPMs; Go tests cover tree order,
   depth/indent cells, sibling sorting, filter ancestors, orphan/self/PPID-cycle
   safety, scroll-to-head toggle reset, and restore default-off persistence.
   `tests/run.sh` auto-discovers `tests/[0-9][0-9][0-9]-*.sh`;
   `./test-headless.sh`/`make -C host-wayland check` run all of them.
5. **Restart-other-trich durability scenario (Stage 3/061):**
   `bin/trich-processes-durability-check.sh` (wired into 061 and the
   full gate) starts a monitor context A with `top` open (fixture procfs),
   starts/stops/restarts an unrelated context B, and asserts A's service PID/
   socket/token/sampler/view revision keep running and update, A's monitor
   survives window detach/reattach and restart of B, restore of A contains only
   view config (no process rows) and resamples fresh, and stopping A cleans up
   its sampler/tokens with no orphan processes.
6. **Detail overlay and safe actions (todo 063):** Go tests
   (`process_detail.go`/`process_actions.go` + `process_actions_test.go`) cover
   bounded detail fields/children cap/redaction/no extra procfs opens, action
   capability grant/hello denial matrix (socket view-only vs host token vs
   read-only), own-scope focus-session/open-log happy and out-of-scope/stale/
   vanished/reused/selection-changed no-op paths, non-live proc-root signal
   refusal with no mutation/signal to a real helper PID, verified real-`/proc`
   signal delivery/default SIGTERM/invalid inputs/stale revalidation, and safe
   audit logs with no PID/comm/secret sentinels. Host `tests/266-top-signal.sh`
   covers key `k` prompt placeholder 15/invalid/cancel/script `top-signal`/real
   helper delivery/redaction/PPM; `tests/267-top-signal-select-first.sh`
   covers scrolled-away selection selecting/revealing row 0 before the signal
   prompt; `tests/143-process-detail-actions.sh` covers the read-only detail overlay
   open/close/scroll/selection/refresh/vanished PPMs, copy PID/detail via the
   host clipboard, y/n/Cancel confirmation (No/Cancel no-op), own Code session
   focus, own bounded redacted log view open/scroll/close/cancel, out-of-scope
   row denial, stale selection confirm no-op, no destructive commands
   reachable, and token/secret/log-content non-leak in host/service logs/PPMs.
7. **Regression:** existing contracts/oracle fixtures and canonical
   `.state`/`.frame`/`.trace` bytes remain byte-identical; `make -C
   trich test` passes including the new stage; later host checks
   run twice plus `make -C host-wayland check`.
8. **Top options, polish, and monitor evidence (todo 064):**
   Go tests (`process_top_options_test.go`, `option_schema_test.go`) cover
   top.* schema type/range/enum/array-item validation without value leaks,
   static/dynamic defaults and layer precedence, service defaults
   (`top.intervalMs`/sort/command/visibility), explicit `--proc-tick-ms`
   precedence over the option, invalid fallback, and profile-config parsing.
   Host `tests/163-top-options-polish.sh` covers top.* option rows and
   profile scope, Options overlay enum/int/bool edit, validation rejection,
   delete/reset, live hidden-column/unit frame changes, dynamic header click
   geometry (4 summary rows when per-CPU/mem lines are hidden), expanded sort
   commands, filter history Up/Down recall with redacted logs/no pending
   leakage, theme/zoom/pending cancellation, and secret/token/comm non-leak.
   `bench/top-bench.mjs` + committed `bench/results/top-bench.json` record
   reproducible headless-Weston numbers for monitor idle CPU/RSS at default
   interval, top update/frame cost, editor RTT with top open, and default
   sampling under 3 parallel nice-10 jobs (aggregate counts/timings only, no
   paths/tokens/process data).
