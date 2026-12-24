# 063 — `top` process detail overlay and owner-approved safe actions

Status: done 2026-12-24 — merged `1d925639a` (owner-approved safe-actions-only policy implemented: read-only bounded top row detail overlay from existing sampler/attribution fields pid/ppid/comm/state/threads/CPU/RSS/%MEM/starttime/age/children<=32/trich attribution, no extra procfs/environ/cmdline/fd reads/persistence, stable row id refresh/scroll/close/stale unavailable; separate host-window-only `process-actions` capability in hello/response only for stdio or socket+host-token edit/command connections, processes view/socket grant never action access, read-only/agent/container denied; approved actions copy PID/detail immediate host-local clipboard, focus existing own-instance Code session/view via y/n confirm + pid+starttime revalidation/existing mapped view only/no attach, open own bounded redacted logs 32KiB/128x240 ephemeral overlay; deferred destructive stop/restart/attach/signals/kill/terminate/renice/nice/setpriority/detach/control/pause/resume/out-of-scope/fd request return structured unsupported deferred/no_mutation or capability_denied with NO process-control/signal code paths added; audit logs action/result/source/actor/kind/profile/context/reason/no_mutation no PID/comm/cmdline/env/raw paths/log content/tokens/secrets; PROCESSES §1.6/2.2/6/7/8 + PROTOCOL/README/TEST-COVERAGE docs + new tests143 581 lines + process_actions/test/process_detail; agent-cli semantic-demo updated signal expectation structured denial; lead gates: go test subset PASS, logic-go 60/60 PASS jobs2 69.3s incl processes check, focused 10 host scripts 143/131/132/136/138/140/141/099/119/080 x2 PASS, semantic-demo PASS, full host 87/87 PASS jobs2 123.1s unit 101/0; no test.sh edits needed (Go tests auto/143 auto-discovered); residual focus-session ambiguous returns session_ambiguous no attach/create, custom socket outside runtime dir shows bounded log-unavailable overlay)
destructive actions explicitly deferred; read-only detail overlay + approved
safe actions may proceed now)
Priority: p2
Area: process detail / safe actions / safety policy
Verified against: main `d9a1aab74` (2026-12-24; 062 attribution merged
`477565b33`; 058 visibility/redaction contract and 059-062 top surface merged)
Touches: `logic-go/` (detail payload/ops, safe-action policy/ops,
capability/role enforcement, PROTOCOL/README/checks); `host-wayland/`
(detail overlay, key/click actions, y/n confirmation prompts, tests/README).
Conflicts: **Hard deps:** none (062 merged `477565b33`; 069 merged
`ccb8c9c89`; 099/101/114/115 merged; owner decision recorded below).
**Hard file conflicts:** none isolated; **split required** with active **111**
(logic-go restore/service/socket/PROTOCOL/test.sh: 111 owns restore/startup;
063 owns process detail/ops/safe-action handlers/checks — named function split
or serialize; docs/test numbering doc-only) and active **063's own** host
overlay/prompt/inspect files vs queued **120** (processes layout/columns/
cmdline/key `c` in logics processes.go/PROCESSES.md/host_processes.c/commands/
input/tests131/132): named split or sequence 120 vs 063, coordinate shared
process row fields/cmdline/security policy so no duplicate action display.
Queued **104/109/110/115/116/117/118/119** touch host prompts/input/render/
Assist/Dir/pane chrome/scroll in different sections; assign named splits or
serialize; **098/103/105/106/107/108** shared logic/host files split/doc-only;
**112/113** test baseline/runner waits for active tests. **Doc-only
coordination:** logic-go/host README/PROTOCOL/PROCESSES/test.sh/test numbering
and PPM baselines; lead integrates docs. **Parallel-safe with:** active **111**
only with named service split (or host-only 063 portions can run beside
logic-only 111), merged 114 samples docs/tests disjoint, queued 119 (host
scroll vs top detail overlay; split host_input/trich-host if shared), other
cards avoiding process detail/service/processes sections. Keep 058/062
PROCESSES.md security/redaction rules authoritative; cmdline stays off here
(120 owns full-command display/redaction). Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md` (lead records the decision there if desired).

## Goal

Add a read-only row detail overlay for `top` and implement **only the
owner-approved safe actions** below, within the current instance, behind a
host-window-only action capability. Read-only detail overlay is not gated by
action approval and should be delivered even if any action piece is trimmed
during implementation.

## Owner-approved policy (2026-12-24) — normative for this card

- **Actions APPROVED — safe actions only:**
  1. **Copy PID / detail text** — host-local immediate action; no service
     mutation (may use existing host clipboard/selection path; no raw row text
     in logs).
  2. **Focus/navigate to the existing Code session/view** belonging to **this
     instance** (if the selected attributed row maps to an existing session/
     view in the current context; no new adapter/agent attach or cross-instance
     action).
  3. **Open this instance's own logs** (`service.log` / `host.log` view) —
     bounded/read-only view; if log contents are shown in a window buffer,
     respect existing bounded-log/redaction conventions and never persist log
     text into restore/logs/traces/bench.
  Single selected row only; no multi-select/bulk actions.
- **Actions explicitly NOT APPROVED / DEFERRED:**
  - stop/restart of contexts, containers, or sessions (destructive),
  - `attach` (new agent/session/container attachment),
  - raw signals, `kill`, `renice`, or any process-control syscall,
  - actions targeting other trichs/contexts/containers/agents,
  - arbitrary fd/file reads.
  These MUST NOT be implemented or enabled; any such requested action/op
  returns structured denial (`capability_denied`/`unsupported`/
  `no_mutation:true` as appropriate) with no state/process mutation and no
  audit-leaking details. A future explicit owner decision is required to add
  any of them (do not smuggle them into this card or 064).
- **Target scope:** **own instance only** — this context service, its host
  window, and its own containers/sessions/agents. Other trichs/contexts remain
  visible in the table for read-only observation via 062 attribution, but
  actions aimed at them are disabled/denied with a structured out-of-scope
  result (e.g. `action_out_of_scope`, `no_mutation:true`) and no cross-instance
  token/socket/runtime reads. Copy PID/detail text is host-local and safe on
  any visible row.
- **Role/capability gate:** add a **separate host-window-only action
  capability** (e.g. `process-actions`, advertised/requested separately from
  the `processes` view capability) bound to the host token/connection;
  authorize actions only for the host window connection. The existing
  `processes` view capability and `--processes-access=socket` opt-in grant
  **view access only, never action access**. Agents/containers/read-only
  clients are denied actions by default (role/capability denial server-side);
  denial tests cover missing action capability, socket-transport processes-view
  grant, and agent/container/read-only roles. Do not weaken 058/D26 host-token
  handling.
- **Confirmation UX:** copy is immediate. All non-copy service actions use the
  existing y/n/Cancel confirmation prompt showing bounded target info
  (`pid`/`comm`/attribution `kind`/`profile`/`context`) for review; No/Cancel
  is a no-op. Revalidate the selected `pid + starttime` immediately before
  acting; vanished/reused/stale rows return structured stale/no-op and never
  act on a reused PID. Safe focus/open-log actions that mutate layout/focus
  still use the existing `base_seq`/mutation conventions; read-only log view
  must not leak secrets.
- **Audit/logging:** additive safe logs with action name, result/ok, source,
  actor, target attribution `kind`/`profile`/`context` where safe, and policy
  decision/reason; **no PID, comm, cmdline, env, raw paths, log contents,
  tokens, or secrets** in service/host logs, errors, restore, traces, or bench
  artifacts (preserve 058 no-PID/comm rule; confirmation prompt may display
  bounded target info ephemerally, not log it).
- **Detail overlay fields:** bounded, secret-safe procfs fields per selected
  pid: `pid`, `ppid`, `state`, `threads`, CPU%, RSS, %MEM, starttime/age,
  children (bounded), and existing `trich` attribution
  (`profile`/`context`/`kind`/`container`/`session` refs). **Cmdline stays
  off** (defer opt-in redacted cmdline to 064 if ever enabled). Never read
  `/proc/<pid>/environ`, fds, or arbitrary file content; never persist process/
  detail data in restore/snapshots/traces/logs/bench.

## Requirements

- Read-only row detail overlay per selected pid: bounded secret-safe fields
  above; refresh with the surface/sample, selection follows cursor/stable id,
  close/scroll/select behavior, windowed/bounded payload caps; missing/
  vanished/malformed rows degrade cleanly; PPM/log tests in headless Weston.
- Implement only the approved safe actions above end-to-end (service ops and/
  or host-local paths as appropriate), with server-side capability/role/scope
  checks, existing `base_seq`/audit/no-mutation conventions, structured errors
  for stale/missing row, out-of-scope target, denied capability/role, and
  unsupported destructive requests. No new security holes; no process signals/
  kills/stop/restart/attach/renice code paths.
- Confirmation UX and stale-row recheck: y/n/Cancel prompt with bounded target
  display; No/Cancel no-op; revalidate pid+starttime before action; only
  approved actions reachable from UI/script/command; message/echo/error
  behavior consistent with existing host prompts; no secret/path leakage.
- Tests: detail overlay headless/PPM + refresh/close/scroll, secret non-leak
  (tokens/cmdline/env sentinels), denied-role/agent/socket-view-only action
  denial, out-of-scope row action denial, confirmation cancel/no paths,
  stale/vanished/reused pid no-op, safe action happy paths (copy, own Code
  view focus if available, own bounded log view), and explicit assertions
  destructive actions are unsupported and cause no mutation/signal. Add
  `logic-go` check stage/Go tests; host focused scripts + full affected check.
- Docs: update `logic-go/PROTOCOL.md`/`README.md` (detail payload, action
  capability, safe ops, denials, audit) and `host-wayland/README.md`
  (overlay, keys, y/n confirm, safe action reachability); owner demo/report
  listing exactly the implemented allowed actions and confirming deferred
  destructive actions. Preserve 058/062 PROCESSES.md authority and existing
  canonical/restore contracts.

## Acceptance

- Read-only detail overlay + approved safe actions + tests + docs land; report
  clearly states destructive actions remain deferred/unsupported.
- All action denial/cancel/stale/out-of-scope/audit/secret tests pass;
  `make -C logic-go test` + affected host tests twice + host check
  pass; focused headless/PPM detail/action evidence reported.
- Report branch/hash, files changed, exact commands/results, implemented action
  list, capability/role matrix, residual risks, and explicit confirmation that
  no destructive/stop/restart/signal/kill/renice/attach path was added.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; owner/lead may record
  the decision there separately.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-063"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-063-detail-actions "$WT" main`
  (reuse/reset it if it already exists).
- Read 058 `PROCESSES.md` visibility/redaction contract, 062 attribution
  fields, existing host confirmation overlay/prompt patterns, and current
  launcher/runtime token boundaries before coding. Preserve 058 host-token/
  per-connection redaction and 075 path policy; do not implement deferred
  destructive actions.
- Commit one native-only commit; report branch, hash, tests/results, owner
  demo/action list, residual limitations, and the decision text/matrix.
