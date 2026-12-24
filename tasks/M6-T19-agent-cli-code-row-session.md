# M6-T19 — Agent CLI semantic `code-row` + refresh `code-session` docs/demo

Status: done
Owner: agent

## Goal

The agent CLI gained semantic Code commands in M6-T9, but M6-T4 added `code-row`
afterwards and the CLI/docs/demo still describe `code-session` as `unknown_op`
even though M6-T1 implemented it. Add semantic `code-row` pass-through and
refresh tests/docs so the agent CLI exposes the current protocol surface.

## Requirements

- `agent-cli/agent-cli.mjs`: accept `code-row <action?> [--session S]
  [--view V] [--row-id ID] [--index N] [--delta N] [--base-seq N]` (or equivalent
  consistent with existing semantic command parsing; document exact syntax) and
  forward op `code-row` with `base_seq` tracking/conflict handling/audit/JSON
  response behavior identical to other semantic commands; add usage/help text;
  read-only denial/error pass-through; no secret leak.
- Update `agent-cli/semantic-demo.mjs` to assert real `code-session` create
  succeeds on current service (no longer tolerant unknown_op) and exercise
  `code-row` move/select/activate (including diff row open-file exact line if
  fixture supports, or deterministic error/denial check) with stale
  conflict/re-read/retry; keep all existing semantic demo checks PASS.
- Update `agent-cli/README.md` command/options/semantic proof sections to remove
  stale `unknown_op` wording and document `code-row`/`code-session` behavior.
- No Go/service changes required unless a real CLI contract mismatch is found;
  report.

## File ownership

Edit only `agent-cli/{agent-cli.mjs,semantic-demo.mjs,README.md}`,
this card. Do not edit logic-go/host/m4/m5/test.sh/PROTOCOL/ledger/status/
decisions/root docs; lead integrates.

## Acceptance

`node --check agent-cli/agent-cli.mjs`;
`node agent-cli/semantic-demo.mjs` PASS (with fixture/service binary
as it uses today); existing `node agent-cli/demo.mjs` and
`socket-demo.mjs` PASS; full `make -C logic-go test` existing stages
unaffected/PASS. Report branch/commits, exact syntax, commands/results,
limitations.

## Evidence (2026-12-20, worker branch `agent/trich-m6t19`)

Status: implemented and verified (M6-T19).

Commit: `0275195af` (implementation; this Evidence append is the follow-up commit
on the same branch).

Exact `code-row` syntax (JSONL command object, matching the existing semantic
command parser rather than positional CLI flags):

```json
{"op":"code-row","action":"move","session":"ses_main","delta":1}
{"op":"code-row","action":"select","session":"ses_main","row_id":"part:call_1"}
{"op":"code-row","action":"select","view":"view-0","index":6}
{"op":"code-row","action":"activate","session":"ses_main","row_id":"part:call_1"}
```

- Optional fields: `action` (string: `move`|`select`|`activate`; service default
  `move`), `session`/`view`/`row_id` (strings), `index`/`delta` (integers),
  `base_seq` (integer). CLI validates only JSON shape/types and returns
  `cli_invalid_command` without seq change on invalid types.
- Forwards op `code-row` with the same `base_seq` tracking (explicit `base_seq`
  or last successful snapshot seq; failed/conflict responses do not advance
  tracked seq), audit `source`/`actor`, conflict output, JSON response
  pass-through, read-only `capability_denied` pass-through and exit codes as
  other semantic commands. `--help` documents the command.

Files changed:
- `agent-cli/agent-cli.mjs` — added `code-row` usage/help line and
  `handleCommand` switch case forwarding `action`/`session`/`view`/`row_id`/
  `index`/`delta` plus `base_seq`/audit/response pass-through.
- `agent-cli/semantic-demo.mjs` — made `code-session` create assert
  real `ok:true` fixture success (no tolerant `unknown_op`); added `scenarioCodeRow`
  covering fixture row move/default/delta/clamps, select by `row_id`/`index`/clamp,
  activate `part:call_1` tool row `open-file` exact `parser.go` line 3/col 1
  (0-based line 2, editable view point), permission/question activate focus
  fallback without adapter reply, `status` `no_row_action` no mutation, canonical
  `.state`/`.frame` stability, service errors and CLI errors no mutation, stale
  `base_seq` conflict after raw window edit with no workspace write, `view`
  re-read and retry; added `code-row` move/select/activate read-only denials;
  updated transcript slim keys/header/timing.
- `agent-cli/README.md` — replaced stale `code-session` `unknown_op`
  wording with current M6-T1 create behavior; added `code-row` commands/options,
  `base_seq` list entry, updated semantic proof scenarios and read-only denials.
- `tasks/M6-T19-agent-cli-code-row-session.md` — this Evidence append
  only. No Go/service/PROTOCOL/host/m4/m5/test.sh/ledger/status/decisions/root
  docs changes were needed.

Commands / results (worktree `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m6t19`):
- `node --check agent-cli/agent-cli.mjs` — PASS.
- `node agent-cli/semantic-demo.mjs` — PASS (`semantic=175ms
  errors-conflict=58ms code-row=72ms read-only=47ms`;
  `agent-cli semantic demo: PASS`).
- `node agent-cli/demo.mjs` — PASS (`headless=98ms conflict=52ms
  cli-errors=44ms env-bin=46ms`).
- `node agent-cli/socket-demo.mjs` — PASS (`service_start_to_socket=2ms
  headless=84ms conflict=186ms`).
- `make -C logic-go test` — PASS all 28 existing stages (including
  `[18/28]` code-session and `[21/28]` code-row checks; final summary PASS).

Limitations:
- The shared `fixtures/opencode-session.events.jsonl` has no diff row; the
  semantic demo exercises `code-row` `activate` open-file on the fixture tool row
  `part:call_1` (`parser.go` line 3/col 1, exact 0-based line 2), plus
  permission/question focus fallback and `status` `no_row_action`. Diff-row
  exact new-file line/col remains covered by `logic-go/code-row-check.mjs`.
- Semantic `code-row` exposes the card-requested fields only; activate's optional
  `open_in`/`orientation` and service `row` alias are not exposed (available via
  `raw` if needed).
- `code-session` `parent` remains forwarded as before but the current service
  rejects it as unsupported `invalid_request` (documented in README).
- No service/Go changes were required; no contract mismatch found.
