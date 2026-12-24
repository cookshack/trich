# 120 — `top`: procps-like multi-line summary/table layout + `c` full-command toggle (default full command)

Status: queued: ready — owner feedback 2026-12-24: "i like this layout for top"
(pasted procps top output with `top - HH:MM:SS up ..., load average`,
`Tasks:`, per-CPU `%CpuN` lines, `MiB Mem`/`MiB Swap` lines, then
`PID USER PR NI VIRT RES SHR S %CPU %MEM TIME+ COMMAND`) and "i also like
top's c key, which shows the full command (i always start it showing full
command)".
Priority: p1
Area: top/processes summary+table model / host custom renderer / keymap+command
/ bounded redacted cmdline sampling / tests+docs
Verified against: main `9dc2d7da6` (2026-12-24; `logic-go/processes.go`
`processesColumns()` defines `pid, ppid, comm, state, cpu_pct, rss_bytes,
mem_pct, threads, profile, context, kind, ref`; `host_processes.c`
`proc_summary_line()` renders one compact summary line and
`HOST_PROCESSES_HEADER_ROWS=2` (summary + one column header) — not procps multi-
line summary/table; no default `c` binding/toggle for full command; cmdline is
off in v1 per `PROCESSES.md` §6.2, which already defines the normative bounded/
redacted opt-in cmdline rule; 099 top sort chords merged `14e3bfa26`; 101
merged `f160d4391`; 114/115 active; 111 active/restoring)
Touches: `logic-go/{processes.go,processes_*_test.go,PROCESSES.md,
PROTOCOL.md,README.md,test.sh,*check.mjs}`; `host-wayland/
{host_processes.c,host_processes.h,host_commands.c,host_input.c,
host_render.c only if shared palette/render helper needed,README.md,
tests/131-top-processes.sh,tests/132-top-attribution.sh,new focused top
layout/cmdline test}`; optional `agent-cli/` docs only if additive row field/
command docs need alignment; no launcher/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none (060-062/099 merged; 063 detail/actions is
separate ready and must not add cmdline display duplicating this card; 064
broad top polish/options/bench has its layout/full-command slice superseded by
this card — 064 keeps only remaining options/bench work after this lands).
**Hard file conflict:** none isolated; **split required** where shared files
overlap active/queued cards in different functions/sections:
- active **111** owns logic-go restore/service/socket/PROTOCOL/test.sh;
  120 owns processes sampling/summary/columns/cmdline in `processes.go` and
  additive row/summary fields/handlers in service/PROTOCOL only as needed —
  named function/hunk split or wait; README/PROTOCOL/test.sh/test numbering
  doc-only.
- active **115** owns host symbol `A-g` command-table/keymap sections in
  `host_commands.c`/`host_input.c`/README/tests141/136/099; 120 owns top
  commands/key `c` in processes surface and `host_processes.c`/tests131/132 —
  named split for `host_commands.c`/`host_input.c` (115 symbol keymap; 120 top
  `c` toggle/commands) or serialize; tests disjoint except README docs.
- active **114** samples files/README/tests096/142 are production-disjoint;
  sample docs/README test numbering doc-only.
- queued **119** owns touchpad axis/async scroll in `host_input.c`/
  `wayland-host.c`; 120 owns top surface key handling/command `c` in
  `host_input.c`/`host_commands.c` — named split or serialize; tests131/132 vs
  082/070/091 disjoint.
- queued **116/117/118** touch host_commands/input/render/internal and tests;
  120 uses custom `host_processes.c` + top entries; split shared
  `host_commands.c`/`host_input.c`/`host_render.c` (if palette helper) hunks or
  serialize. **063** top detail overlay/actions must coordinate row/columns/
  cmdline fields and avoid duplicate cmdline/security policy (named split or
  sequence after/with 120). **064** top polish/options/bench blocked on 063/
  earlier work; its layout/cmdline portions are superseded by 120, remaining
  options/bench work waits. **104** host hint/legend removal touches
  host_processes? card 104 Touches does not list host_processes.c but may touch
  visible top row hints if added — split/coordinate. **098/103/105/106/107/
  108/109/110/112/113** shared logic/host large files/test numbering —
  doc-only/split where shared files overlap. **Doc-only coordination:**
  PROCESSES.md/PROTOCOL/README/test.sh/test numbering/PPM baselines; lead
  integrates docs. **Parallel-safe with:** queued **114** (sample content/
  tests096/142 disjoint), **115** only with named `host_commands.c`/
  `host_input.c` split, **111** only with named service/processes split, and
  other cards avoiding processes/logic-go process model/host_processes files.
  Preserve 058/062/075 visibility/security boundary: never read
  `/proc/<pid>/environ`; no process data in logs/traces/restore/bench/canonical
  fixtures; capability/role grants still gate all process data; argv-only/
  no-shell read-only sampling; symlink-bounded `--proc-root`; redaction rules
  below. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Match the familiar procps `top` layout the owner likes for the built-in `top`
surface, and add procps `c`-style command-line display so `top` starts showing
each process's full command (bounded/redacted) and `c` toggles between full
command line and short command/`comm` like `top`.

## Current state (verified on main `9dc2d7da6`)

- `logic-go/processes.go`: `processesSummary` currently carries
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
