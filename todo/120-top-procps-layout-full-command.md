# 120 — `top`: procps-like multi-line summary/table layout + `c` full-command toggle (default full command)

Status: queued: ready follow-up — main `4b0c00a` already contains old WIP 120 (`3b2d62d`..`7306dd7`: procps multi-line summary/table + `c` full-command toggle/default full command), but owner follow-up 2026-12-24 adds: `M`/`P` sort by memory/CPU, `1` hides the `%Cpu` lines, `m` toggles the two `MiB Mem`/`MiB Swap` lines, and the table scrollbar must align with the scrollable process-table viewport instead of the full pane edge. No active workers.
Priority: p1
Area: top/processes summary+table model / host custom renderer / keymap+command
/ bounded redacted cmdline sampling / tests+docs
Verified against: main `4b0c00a` (2026-12-24; old WIP 120 merged: `host_processes_key` handles top `c`/`d`/`s m`/`s p` only — no direct `M`/`P`, `1`, or `m` toggles; `host_processes.c` procps summary always renders per-CPU `%CpuN` and `MiB Mem`/`MiB Swap` lines; generic scrollbar spans full pane content edge while only process table rows scroll; 063/111/099/101/069 merged baseline)
Touches: `logic-go/{processes.go,processes_*_test.go,PROCESSES.md,
PROTOCOL.md,README.md,test.sh,*check.mjs}`; `host-wayland/
{host_processes.c,host_processes.h,host_commands.c,host_input.c,
host_render.c only if shared palette/render helper needed,README.md,
tests/131-top-processes.sh,tests/132-top-attribution.sh,new focused top
layout/cmdline test}`; optional `agent-cli/` docs only if additive row field/
command docs need alignment; no launcher/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none (060-062/063/099/101/069 merged; 064 waits on 120). **Hard file conflicts:** none isolated; **split required** named sections with live cards: **098** logic service/views/ring vs 120 processes sampling/summary/columns/cmdline in `processes.go` (service/PROTOCOL additive hooks named split; docs only); **103/104/105/107/108/109/110/116/118/119/121/122/124/125** shared host_processes/host_commands/host_input/host_render/README/tests sections; **121** last-tab hidden-bar state/geometry vs top scrollbar/header geometry; **125** display-buffer q/Space/Backspace standard including top main-table bury/page in `host_processes_key`/shared scroll helper — named function/hunk ownership or serialize. **064** dependent/after 120. **Doc-only coordination:** PROCESSES/PROTOCOL/README/test.sh/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (processes.go vs view/service production split; docs only), **113** (runner files disjoint; 112 capture quiet/serialize). Preserve 058/062/063/075 security/redaction/no-environ/no-persist/no-log process rules, safe-actions policy, bounded cmdline redaction, and existing tests131/132 behavior. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
## Goal

Match the familiar procps `top` layout the owner likes for the built-in `top`
surface, and add procps `c`-style command-line display so `top` starts showing
each process's full command (bounded/redacted) and `c` toggles between full
command line and short command/`comm` like `top`. Owner follow-up 2026-12-24:
"in top M and P should sort by memory and cpu", "in top 1 must hide the %cpu
lines", "in top m must hide (actually it must toggle) the two MiB lines", and
"in top its so strange that the scroll bar only scrolls the table, but is along
the full edge of the page" — fix these alongside the procps layout/full-command
work (see follow-up requirements below).

## Current state (verified on main `4b0c00a`)

- Main `4b0c00a` already includes old WIP 120 (`3b2d62d`..`7306dd7`):
  procps-like multi-line summary/table and `c` full-command toggle/default full
  command are present (`host_processes_key` handles `c`, `d`, `s m`/`s p`; no
  direct `M`/`P` sort, no `1` per-CPU-line toggle, no `m` MiB-lines toggle;
  summary lines always render; generic pane scrollbar spans full content edge
  while only process table rows scroll). The bullet list below records original
  pre-WIP evidence; apply the owner follow-up requirements in the new section
  before/alongside any remaining old-card gaps.
- Historical pre-120 evidence: `logic-go/processes.go`: `processesSummary` currently carries
  uptime/loadavg/CPU aggregate/memory/swap/tasks/attribution fields;
  `processesColumns()` returns `PID`, `PPID`, `COMMAND` (`comm`), `STAT`,
  `%CPU`, `RSS`, `%MEM`, `THR`, plus attribution `PROFILE`, `CTX`, `KIND`,
  `REF`; rows carry `comm` (no cmdline) and `state`, `cpu_pct`, `rss_bytes`,
  `mem_pct`, `threads`, etc. `processesMaxCmdlineBytes=256` exists in
  constants; `PROCESSES.md` §6.2 says cmdline is off in v1 and specifies the
  normative bounded/redacted opt-in cmdline rule (read ≤`max+1` bytes,
  NUL-split/space-join, sanitize/truncate UTF-8 with `cmdline_truncated`,
  redact secret/password/token/auth/key/session/cookie/bearer/private args,
  high-entropy/JWT/hex/base64/URL-userinfo values → `[redacted]`; raw cmdlines
  never logged/persisted).
- `host-wayland/host_processes.c`: custom pane renderer with
  `HOST_PROCESSES_HEADER_ROWS=2` — row 0 compact `proc_summary_line()` (`load
  ... | cpu ... | mem ... | swap ... | up ... | tasks ... | state ... | trich
  S/H/C/A/O`), row 1 one space-aligned column header (fixed widths for most
  columns, flexible `comm`); rows use those columns; header click sorts.
  Owner's liked procps layout instead has a multi-line header (time/uptime/
  users/loadavg; `Tasks:`; one `%CpuN : us, sy, ni, id, wa, hi, si, st` line
  per CPU; `MiB Mem : ...`; `MiB Swap: ...`; blank line; table header
  `PID USER PR NI VIRT RES SHR S %CPU %MEM TIME+ COMMAND`).
- `host_commands.c` top surface commands have no `top toggle command`/`c`
  key; `host_processes_key()` handles top keys (`s` pending chords etc.);
  `host_processes.c` has summary/columns/rows render path and redaction-safe
  helper cells. Existing tests `tests/131-top-processes.sh` and
  `tests/132-top-attribution.sh` assert current header/table behavior,
  attribution columns, sorting/filtering/click/PPM.

## Requirements

- **Procps-like summary block:** extend the service processes summary
  additively (bounded, redacted, fixture/procfs-supported) and render a
  multi-line summary at the top of the `top` pane matching the owner's layout:
  - title/time/uptime/users/loadavg line (e.g. `top - HH:MM:SS up ..., N
    users, load average: a, b, c`; derive wall clock from sample time/sampled_at
    and users from safe host account/session count or a clearly documented
    bounded source; never read secrets/environ/arbitrary login files);
  - `Tasks:` total/running/sleeping/stopped/zombie line (existing task counts
    plus total);
  - per-CPU `%CpuN : ... us, sy, ni, id, wa, hi, si, st` lines for every
    sampled CPU (extend `/proc/stat` sampler to collect per-CPU breakdown
    deltas; missing/unreadable CPUs degrade cleanly with bounded/redacted
    sample state, no busy loop);
  - `MiB Mem : total, free, used, buff/cache` and `MiB Swap: total, free,
    used, avail Mem` lines (add missing free/buff/cache/avail fields from
    existing `/proc/meminfo` scan in bounded decimal/enough-precision format
    like procps);
  - keep stale/pending/error/attribution summary indicators visible in a
    documented compact line without breaking the procps-like header layout
    (e.g. append status/attribution count summary or option; preserve
    132 attribution visibility).
  - Summary lines must be pane-width safe (truncate/ellipsis/clip, no overflow
    into other panes/status) and count as header rows for scroll/viewport/
    header-click geometry (not process selectable rows).
- **Procps-like process table:** default visible columns/order/titles matching
  `PID USER PR NI VIRT RES SHR S %CPU %MEM TIME+ COMMAND` from available
  procfs fields, with `COMMAND` width flexible on the right; add missing
  bounded fields (USER via bounded uid/user lookup, PR/NI from stat priority/
  nice, VIRT from statm/stat virtual pages, SHR from statm shared pages, S as
  state letter, TIME+ CPU time formatted `M:SS.cc` or documented equivalent;
  keep existing sort/filter keys and stable row IDs). Where native attribution
  columns (`PROFILE`, `CTX`, `KIND`, `REF`) remain, keep them additively
  available (e.g. trailing/option/toggle or documented column mode) and
  preserve 062 attribution filtering/sorting/tests intentionally updated rather
  than silently dropped; default `top` presentation should visually match the
  owner's liked procps layout. Windowed rows/header rows/cursor/selection/
  marks/click-sort/scroll/restore contracts updated coherently (header rows
  now multiple; no off-by-one click/scroll/windowed payload issues; existing
  sort chords `s p`/`s m` from 099 keep working).
- **Follow-up — `M`/`P` direct sort keys:** in a focused processes/top pane,
  uppercase `M` sorts by memory (`mem_pct`) and uppercase `P` sorts by CPU
  (`cpu_pct`), matching procps `top` direct keys and owner feedback. Keep
  merged 099 `s m`/`s p` chords/commands, header clicks, scripts and
  attribution sort behavior working; default numeric direction descending with
  repeat-same-key asc/desc toggle, switching key resets default desc, and
  cursor/selection/filter/scroll/refresh survive. Surface-scoped only (no new
  global default), discoverable via describe-key/A-x/command docs and tested
  with real/raw keys.
- **Follow-up — `1` hides per-CPU `%Cpu` lines:** pressing `1` in the
  processes/top pane hides the procps `%CpuN : ...` per-CPU summary lines
  (owner: "in top 1 must hide the %cpu lines"). Keep aggregate summary and
  process `%CPU` column intact; header-row count/click/scroll/viewport geometry
  adapts cleanly. Prefer procps-like visibility toggle (repeat restores) and
  document exact behavior; surface-scoped only.
- **Follow-up — `m` toggles the two MiB summary lines:** pressing `m` in the
  processes/top pane toggles `MiB Mem : ...` and `MiB Swap: ...` together
  between shown and hidden (owner correction: "in top m must hide (actually it
  must toggle) the two MiB lines"). Not one-way hide; per-view state survives
  ticks/refresh/filter/sort/cursor/scroll, safe restore/no sampled-data
  persistence; header-row/click/scroll geometry adapts; surface-scoped only.
- **Follow-up — scrollbar geometry matches table viewport:** the `top` vertical
  scrollbar track/thumb/arrows/hover/drag/wheel hit-testing/redraw/partial
  hash must align with the actual scrollable process-table viewport below the
  fixed summary/header rows, not the full pane edge above non-scrolling summary
  rows (owner quote above). Recompute dynamically when multi-line summary and
  `1`/`m`/`c` toggles change header height; no scrollbar targets over summary/
  header rows; preserve pane-width/windowed/restore, dark/light/scale PPM/logs.
- **`c` full-command display:** implement procps `top` `c` key behavior:
  - register a surface-scoped `top` command (e.g. `top toggle command`/
    `toggle command`) bound to `c` in processes mode (no new global default
    binding; describe-key/command-list/A-x/script surface commands updated);
  - start `top` showing the **full command line** by default (owner "i always
    start it showing full command"), like a user pressing `c` on procps top;
    pressing `c` toggles between full command line and short command/`comm`
    (state per view, preserved across refresh/ticks/filter/sort/cursor/scroll;
    safe restore policy documented, never persist sampled cmdline text);
  - sample `/proc/<pid>/cmdline` under the existing owner-approved normative
    redaction rule in `PROCESSES.md` §6.2: max `processesMaxCmdlineBytes+1`
    bytes, NUL-split/join with spaces, sanitize control/invalid UTF-8,
    truncate at UTF-8 boundary with `cmdline_truncated:true`, redact sensitive
    flag values/tokens/high-entropy/JWT/hex/base64/URL-userinfo to
    `[redacted]`, never read `/proc/<pid>/environ`, never log/persist raw
    cmdlines in service logs/errors/traces/restore/bench/canonical artifacts;
    fixture `cmdline` files drive deterministic tests (including secret
    sentinel values that must render redacted and never leak to logs);
  - display long full commands width-safely (ellipsis/truncation or documented
    horizontal handling) without breaking column alignment/PPM cursor/scroll;
    missing/empty/unreadable cmdline falls back to comm deterministically.
- Update `PROCESSES.md`/`PROTOCOL.md` (additive summary/row fields/action/
  display mode and cmdline default/redaction contract, explicitly superseding
  v1 cmdline-off by owner request while preserving all other §6.2 security
  rules), logic-go/host READMEs, and tests/PPM evidence for procps-like
  summary+table, `c` toggle/default full command, redaction/no-leak, sorting/
  filtering/header clicks with expanded header rows, windowed/restore
  behavior. Run focused logic-go/processes checks and affected host scripts
  twice; full `make -C host-wayland check` and logic-go tests pass.

## Acceptance

- Opening `top` renders a procps-like multi-line summary block (time/uptime/
  loadavg, Tasks, %CpuN per CPU, MiB Mem, MiB Swap) and table header/rows
  matching `PID USER PR NI VIRT RES SHR S %CPU %MEM TIME+ COMMAND`, with
  summary/header rows excluded from process selection and correct header-click/
  scroll/window alignment; stale/pending/error/attribution states remain
  bounded/visible.
- Follow-up tests prove `M` sorts by `mem_pct` and `P` by `cpu_pct` (repeat
  toggle/state preservation, `s m`/`s p` intact), `1` hides per-CPU `%Cpu`
  lines while keeping process `%CPU`, and `m` toggles both `MiB Mem`/`MiB Swap`
  lines together; header-row/click/scroll geometry adjusts with clean PPM/log
  evidence.
- Scrollbar geometry/PPM/log tests prove the `top` scrollbar starts below the
  fixed summary/header rows and spans only the scrollable table viewport,
  adapts when header lines change (`1`/`m`/`c`/multi-line summary), drag/click/
  wheel scrolls process rows only, and no full-edge track/header-row hit
  regions remain.
- `top` starts in full-command mode showing bounded/redacted full command
  lines; `c` toggles to short command/`comm` and back via real key handling,
  command-list/A-x/script/describe-key; state survives ticks/filter/sort/
  scroll; fixture tests prove cmdline truncation/sanitization/redaction and no
  secrets/raw cmdlines/env in logs/traces/restore/bench/canonical artifacts;
  `/proc/<pid>/environ` is never read.
- Existing/updated processes/sort/filter/attribution/tests131/132/063-compatible
  checks pass, plus new focused layout/cmdline tests twice and full gates;
  report branch, commit, exact tests/log/PPM evidence, field mapping from
  procfs/native summary/columns, and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-120"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-120-top-procps-layout "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or clearly sequenced commits); report branch,
  hash, tests/results, PPM/log evidence, and residual limitations.
