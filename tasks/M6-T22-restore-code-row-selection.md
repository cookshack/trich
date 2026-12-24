# M6-T22 — Persist Code external row cursor/selection across restore + reattach

Status: done
Owner: agent

## Goal

M6-T4 exposes external Code row cursor/selection (`kind:"row"`, `row`, `row_id`,
`items`), but it is live view state only and restored external views start at
row 0. Persist the current row/selection additively in restore schema v1 and
restore it deterministically across restart/reattach, preserving default row-0
behavior when absent and keeping canonical v0 contracts unchanged.

## File ownership

Edit only `logic-go/restore.go` (additive restore external row
state/reconcile), `logic-go/views.go` and `opencode.go` only if
strictly needed for row selection/serialization (report), new
`logic-go/restore-row-check.mjs`, append Evidence to your card only.
Do not edit core/dir*/service/view_ops/opencode_http*/host/m4/m5/test.sh/
PROTOCOL/ledger/status/decisions/READMEs; lead integrates. Note M6-T16 merged:
reattach stays pending through replay and attaches at settle.

## Requirements

- Save current external row cursor/selection per restored Code view additively
  (`row` and/or `row_id`/selection items, no transcript/parts/tokens/URLs).
  Absent fields preserve existing row-0 behavior; malformed/negative/escape-like
  fields reject or clamp deterministically with no secret leak and no weakening
  of M6-T7 restore validation/confinement.
- On restore first frame pending view has deterministic row state; after replay
  settles/row list is available, reconcile selection by saved `row_id` when
  present else clamp saved index to current rows deterministically (including
  live replay changing row count); default non-explicit selection stays
  non-persistent across reattach (M6-T4 integration fix must not regress).
- Valid selection survives restore-save/reload + async reattach (fixture and
  mock HTTP if feasible); explicit `code-row` selection still persists across
  subsequent live updates via existing clamp behavior; canonical `.state`/`.frame`
  unchanged and no secret/URL in restore file/responses/logs.
- New deterministic `restore-row-check.mjs` (stdlib Node, service binary arg):
  select non-default row, restore-save, restart/reload pending then settle,
  selection preserved by row_id; row_id missing -> clamp; huge/negative/malformed
  restore input handled; absent state compat; live update preserve/clamp;
  default non-persistent; no token/secret leak; canonical state/frame unchanged.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; existing restore-check/restore-state-check/m6/fixture-edge-check/
code-row-check/opencode-event-fidelity-check/hardening-check PASS; full `make -C
trich test` (all existing 31 stages) PASS; `node
m4/check.mjs --with-real` PASS. Report branch/commits, commands/
results, schema fields, limitations.

## Evidence

Branch: `agent/trich-m6t22` (commit `38c4f4643` implementation + this evidence commit).

Implementation:
- `logic-go/restore.go`: additive schema-v1 `restoreExternal`
  fields `row` (`*int`, omitempty), `row_id` (`string`, omitempty), `items`
  (`[]string`, omitempty). Only explicit restored/selected row state is saved;
  absent fields keep row-0/default non-persistent behavior. Load validates
  `row >= 0`, safe bounded control/URL/secret/escape-free `row_id` and items
  (max 32), rejecting malformed/negative/escape-like input with structured
  restore exit 2 and no echoed value/secret. Restored pending frames use the
  saved anchor deterministically; `markReattachAttached` reconciles explicit
  selection against settled rows by `row_id` when present, else clamps the
  saved index. `opencode.go` adds internal `rowExplicit` flag (set only by
  explicit `setRowSelection`, restore load, and used to guard settle reconcile)
  so M6-T4 default non-persistence is not regressed. No transcript/parts/tokens/
  URLs persisted; canonical `.state`/`.frame` untouched.
- `logic-go/restore-row-check.mjs`: deterministic stdlib Node check
  covering explicit save/determinism, pending frame + settle by `row_id`, missing
  `row_id`/missing row id/huge index clamps, 15 malformed/negative/escape-like
  rejection cases, absent-field compat/default non-persistence, fixture async
  reattach, and mock HTTP/SSE live preserve/clamp + restore replay, canonical
  state/frame and secret/token non-leak.

Verification (`PATH=/home/matt/tools/m2/go/bin:$PATH`):
- `make -C logic-go build` PASS.
- `node --check logic-go/restore-row-check.mjs` PASS.
- `node logic-go/restore-row-check.mjs logic-go/.build/trich-service`
  PASS all sections (3 consecutive runs).
- Existing `restore-check.mjs`, `restore-state-check.mjs`, `../m6/fixture-edge-check.mjs`,
  `code-row-check.mjs`, `opencode-event-fidelity-check.mjs`, `hardening-check.mjs`
  PASS.
- `make -C logic-go test` PASS all 31 stages.
- `node m4/check.mjs --with-real` PASS (combined headless Weston,
  mock HTTP, real local opencode server smoke).
- `npm run check` in worktree PASS.

Limitations: real tool diff/event streaming still depends on configured model
provider (covered by fixture + mock HTTP checks); no Docker agent-container run
in container. Lead should integrate the new standalone check into the stage list
(`test.sh` untouched per file scope).
