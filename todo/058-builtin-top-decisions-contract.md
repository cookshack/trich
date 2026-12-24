# 058 — Built-in `top` process monitor: decisions and normative contract

Status: done: merged `b22d07f52` (normative `PROCESSES.md` contract; unblocks 059)
Priority: p1
Area: contract / decisions
Verified against: main `7d01228be` (2026-12-22)
Touches: `logic-go/PROCESSES.md` (new normative draft) and
optionally `logic-go/README.md` links; report-only proposed text
for `DECISIONS.md`. No host/logic-go source changes.
Conflicts: docs-only; coordinate wording with `logic-go/PROTOCOL.md` so Stage 1
can merge the surface section without contradicting the draft. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`; the lead/owner records the decision.

## Goal

Lock the design of a built-in `top` process monitor before code exists, so
Stages 1-6 have one contract for the surface, sampling lifecycle, security
boundary, restore, and test fixtures.

## Approved direction

- `top` is a normal command in **every** trich context/profile. It opens a
  structured, live, read-only process-table surface as a tab (optionally
  split). There is no special "monitor trich" mode: a durable monitor is just a
  normal profile where `top` was opened and left running on its own workspace.
- The context service owns the background sampler; the window is a client
  (D17). Restarting other trichs must not affect a monitor trich. No new daemon,
  no shared cross-trich data source, no multi-window-per-context.
- Host `/proc` only in v1 (trich attribution comes in 062). Read-only; actions
  are deferred to 063 and require an owner decision.

## Required contract content

Write `logic-go/PROCESSES.md` covering:

1. **Surface kind and fields**: new non-editable kind `processes` (additive to
   `view_schema`, alongside editable/external-stream/listing/output in
   `views.go`). Minimum payload: summary (uptime, load avg, CPU summary,
   mem/swap totals+used, task counts, sampled_at, interval, stale/error),
   column definitions, rows (stable id = pid + starttime, pid, ppid, comm,
   state, %CPU, RSS, %MEM, threads, optional trich tag later), revision,
   sort key/direction, filter, cursor/selection, windowed range. Rows must be
   bounded/windowed for visible range + margin like Dir/Code.
2. **Ops/command**: `top` opens or focuses an existing `processes` surface
   (tab; split optional), plus sort/filter/cursor/scroll/filter-prompt ops.
   Define script/headless names and how the host command registry exposes
   `top` (no default global key needed beyond `A-x top` / command palette).
   Define rejection of edit/undo/save and mutation attempts as
   `read_only_view`.
3. **Update/seq policy**: coalesced view updates, per-view revision; live
   sampling must not churn editor `base_seq`/conflict state; slow subscriber
   behavior reuses the existing bounded/coalesced publish rules. Define
   deterministic tick stepping for tests (e.g. test-only tick/refresh op or
   injected clock) instead of wall-clock races.
4. **Sampling lifecycle**: background goroutine inside the context service,
   off the serialized loop; starts when first `processes` view exists, stops
   when none remain; immediate first snapshot; configurable `--proc-root`
   default `/proc` and `--proc-tick-ms` default 1000; skip/backoff if a scan
   overruns; clean shutdown; no sampling when no view exists. Define
   first-sample CPU% (blank/0 until delta), CPU-clock/unit assumptions
   (`USER_HZ`, page size), and graceful handling of permission/vanishing/
   malformed entries.
5. **Security/visibility (explicit decisions)**:
   - host-wide data must not be exposed to container/agent socket clients by
     default (propose host-window-only or explicit capability; read/edit/
     command roles behavior).
   - never read `/proc/<pid>/environ`; cmdline default off or redaction rule
     (arguments that look like secrets; truncation), no raw command lines in
     logs/traces.
   - no process rows/command lines/tokens in restore, snapshots, traces, or
     bench artifacts; what is logged is counts/revisions only.
6. **Fixture procfs layout**: synthetic root containing `stat`, `loadavg`,
   `meminfo`, `uptime`, and per-pid `stat`/`statm`/`status`/`comm` files with
   deterministic contents, including tricky `comm` containing spaces/parens
   (parse last `)`), missing/denied/vanishing entries, and a large-process
   fixture for windowed/bounded tests.
7. **Restore rules**: only view config (tab/layout, sort, filter, scroll,
   cursor clamped) is saved/restored; rows resample fresh; never persist
   process data.
8. **Acceptance scenarios**: name the deterministic fixture trace, host
   headless Weston scenario, restart-other-trich durability scenario (Stage 3),
   secret non-leak assertions, and role-denial test.

Also include proposed `DECISIONS.md`/`STATUS.md` wording in the report for the
lead to record (the worker does not edit those files).

## Acceptance

- `logic-go/PROCESSES.md` committed; reviewed against this brief;
  all required decisions above are explicit, with no ambiguous TBDs left for
  the Stage 1 worker.
- JSON/field examples are concrete enough to implement and test; fixture
  layout matches what Stage 1 will ship.
- Report proposed decision wording and any owner questions.

## Worker instructions

- Docs-only; no worktree source changes outside the new doc/README link.
- Before editing, create your own worktree from current `main` as usual
  (`WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-058"`), commit with
  `Loop-item: 058`.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; report the hash and the
  proposed decision text for the lead.
