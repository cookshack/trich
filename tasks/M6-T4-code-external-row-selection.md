# M6-T4 — Code external-stream row cursor/selection + per-row action activation (service)

Status: done
Owner: agent
Depends on: M6-T1 (same Go files; must merge first)

## Goal

External Code rows already carry `hit`/`cells`/per-row `actions` (diff-row
`open-file` line actions, permission/question actions) but the service hard-codes
`cursor.kind:"none"`/`selection.kind:"none"` for external-stream views and has
no op to move/select/activate a row; the host can only use the single surface
open-file action. Add deterministic Code-row navigation/selection/activation.

## File ownership

Edit only `logic-go/opencode.go`, `logic-go/views.go`, `logic-go/view_ops.go`,
`logic-go/service.go` (op routing/roles/caps), `logic-go/attention.go` only if
needed; new `logic-go/code-row-check.mjs`; append Evidence to this card. Do not
edit dir/restore/host/m4/m5/test.sh/PROTOCOL/ledger/status/readme; lead integrates.

## Interface

- New edit-role op `code-row` (or equivalent documented in evidence) with
  `base_seq` precondition; fields `action:"move"|"select"|"activate"` (default
  move), optional `session`/`view`/`row_id`/`index`/`delta`. No adapter calls.
- External-stream `cursor`/`selection` become meaningful: row index, highlighted
  row, `kind`/`row_id`; invalid/clamped indices deterministic; selection
  preserved across live stream updates when row_id still exists, else clamped;
  focused Code view resolution same as other code ops; read-only denied; stale
  base_seq/errors no mutation.
- `activate`: for selected row use its `actions` (e.g. diff row open-file at
  its computed line) -> open file/jump/focus as `open-file`; permission/question
  rows may run appropriate action/focus; fallback structured error
  `no_row_action`. Response includes `ok`, `seq`, `view`, `view_id`,
  `session`, `row`, `row_id`, `action`, and open results where applicable;
  seq++ once on mutation, publish audit.
- Canonical `.state`/`.frame` unchanged; existing M5 Code checks/fixtures pass.

## Acceptance

New `logic-go/code-row-check.mjs` (fixture + mock if useful): move/select/
activate over main+subagent rows; diff row activate opens exact line; clamp/
unknown row/session/no action/read-only/stale conflict no mutation; live stream
update preserves selection by row_id and clamps; canonical state/frame unchanged.
Run `node logic-go/code-row-check.mjs .../trich-service` PASS and
`make -C logic-go test` all existing stages PASS. Report commit,
commands/results, files, limitations.

## Evidence (2026-12-20, worker branch `agent/trich-m6t4`)

Implementation commit: `fb8bf6e4529c9e909461d70bfa915a389ee9eb2a`
(`M6-T4: Code external row cursor/selection and activation op`). Evidence
commit appends this section only.

Files changed:
- `logic-go/opencode.go`: per-external-view row cursor/row_id
  selection state (view JSON only; unexported), pure index resolution and
  clamping/reconcile helpers.
- `logic-go/views.go`: external-stream `cursor`/`selection` now
  expose `kind:"row"`, `row`, `row_id` (plus `items:[row_id]`); additive
  `row_id` on cursor/selection structs.
- `logic-go/view_ops.go`: `code-row` op handler with `base_seq`:
  default `move` (`index`/`row`/`delta`), `select` (`index`/`row_id`), and
  `activate` (diff/tool `open-file` uses exact row action path/line/col via
  `openFileInternal`; focus action or permission/question rows focus the owning
  view without adapter calls; other rows return structured `no_row_action`).
  Responses include `ok/seq/view/view_id/session/row/row_id/row_kind/action/
  focus`, plus `row_action`, `path/line/col/point/opened_view_id` for open-file.
  Errors (`row_not_found`, `session_not_found`, `view_not_found`,
  `invalid_request`, `no_row_action`, conflict/read-only) do not mutate.
- `logic-go/service.go`: edit-role `code-row`, dispatch, and
  `code-row` capability.
- `logic-go/code-row-check.mjs`: new stdlib Node check (fixture +
  mock SSE).

Behavior documented for lead integration:
- `code-row` resolves target via optional `view`/`session`, else focused Code
  view (same as other Code ops). Selection persists by `row_id` across live
  adapter updates; if that row disappears, the stored index clamps to the
  current row range and adopts the clamped row id. `cursor.kind`/`selection.kind`
  are `row` when rows exist (none otherwise).
- `move` defaults to delta +1; `index` (or alias `row`) sets an absolute base
  and optional `delta` adds to it; lower/upper out-of-range results clamp.
  Negative `index` is `invalid_request`; out-of-range positive index clamps.
- `activate` never calls the opencode adapter: permission/question rows (whose
  per-row actions are adapter ops) and rows with a `focus` action focus/activate
  the owning view with `row_action:"focus"`; open-file rows open/focus the file
  at the row action's computed line with `row_action:"open-file"`; rows without
  an actionable row action return `code:"no_row_action"` with no seq mutation.

Commands and results in this worktree:

```
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
# PASS (builds .build/trich-service)

node logic-go/code-row-check.mjs logic-go/.build/trich-service
# code-row-check: PASS fixture rows/move/select/activate/clamp/errors/focus/state
# code-row-check: PASS read-only denied (selection readable, no mutation)
# code-row-check: PASS live stream selection preserve/clamp + token non-leak
# code-row-check: PASS all M6-T4 Code row selection/activation checks

PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test
# PASS all 18 stages (includes M5-T1 dir-check, M5-T2 code-ux-check,
# M5-T7 hardening-check, M6-T1 code-session-check, M3 warm/restore/unified/
# socket/oracle/contracts)

PATH=/home/matt/tools/m2/go/bin:$PATH node m4/check.mjs --with-real
# PASS combined headless Weston 4 phases, mock HTTP/SSE adapter, real local
# opencode-server-process smoke, metrics
```

Limitations / notes:
- Selection is Code view JSON state only (not canonical `.state`/`.frame` and
  not persisted in restore files); restored external views start at row 0.
- Multi-line row ids include line ordinal (`part:<id>:<n>`) so a live text
  rewrite changing line count may not match the old row id and falls back to
  clamped index as designed.
- `code-row-check.mjs` is standalone per card scope; `test.sh` was not edited
  for lead integration.
