# M6-T10 — Edge fixture expansion + fixture translation check

Status: done
Owner: agent

## Goal

Existing fixtures cover only one main + one subagent lane. Add an edge-fixture
suite exercising thinner opencode adapter paths: two concurrent main sessions,
queued prompt + steer queue, multi-field/multi-select/custom question,
permission.v2 + question.v2 mix, tool progress/delta, session rename/update,
inbox cancel, form/question reply/cancel events.

## File ownership

New only: `m6/fixtures/m6-edge.events.jsonl`,
`m6/fixture-edge-check.mjs`, optional `m6/README.md`;
append Evidence to this card. Do not edit production Go/host/m4/m5/ledger/status/
decisions/PROTOCOL; if a fixture exposes a real bug, report exact file/line and
evidence instead of broad fixes.

## Acceptance

Fixture check (accepts service binary arg, temp workspace/runtime) asserts exact
views/sessions/attention ordering, question fields/options/custom, queued
prompt/steer/inbox cancel, streamed delta/update/rename/progress behavior,
restore-save/reload, read-only/no mutation, canonical state/frame unchanged.
`node --check` + `node m6/fixture-edge-check.mjs
logic-go/.build/trich-service` PASS. Report commit, commands/results,
limitations/bugs.

## Evidence

Implementation commit: `7940ed793c76e16183c2057e79878663a28a50b9`
(branch `agent/trich-m6t10`). New files only:
`m6/fixtures/m6-edge.events.jsonl`,
`m6/fixture-edge-check.mjs`, `m6/README.md`.

Commands run in the worktree:

- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build` — PASS
- `node --check m6/fixture-edge-check.mjs` — PASS
- `node m6/fixture-edge-check.mjs logic-go/.build/trich-service`
  — PASS (5 consecutive runs, each ~0.4s):
  - `PASS read-only denial/no mutation`
  - `PASS restore-save/reload + async reattach`
  - `PASS two mains/rename/update/streams/question/permission/ops`
  - `PASS all M6-T10 edge-fixture translation checks`

Coverage: two concurrent main sessions (`ses_alpha`/`ses_beta`), exact view
ordering/titles, session rename (`data.title`) + update (`data.info.title`),
queued/delivered/cancelled inbox prompts, `code-prompt` queue + `code-steer`
queued delivery, completed text/reasoning deltas, unfinished streamed text and
streaming tool `input.delta` + `tool.progress` metadata, completed tool
input/ended/called/progress/success, `permission.v2.asked/replied`,
`question.v2.asked/replied/rejected` with multi-field/multi-select/custom
fields and options, `form.created/replied/cancelled` multi-field, exact
permission/question reply/cancel ops, exact attention ordering, canonical
`.state`/`.frame` byte stability across all ops/reattach, restore-save file
contents/determinism/0600/token-free, reload first-frame pending state then
async reattach to the exact pre-save view, read-only role denial with
view/state/workspace/restore unchanged.

Limitations / bugs reported (not fixed; production untouched):

- Empty question field arrays become JSON `null` after restore:
  `logic-go/restore.go:279` copies fields with
  `append([]externalQuestionField(nil), q.Fields...)`, turning an empty
  non-nil slice into nil (same pattern on load at line 895). Evidence: a
  `form.created` with `"fields":[]` showed live `fields: []` and restored
  `fields: null`. The fixture's cancel form uses one field so strict restore
  comparison stays green; README documents the reproducer.
- Permission `metadata` is not persisted/restored: `restorePermission` at
  `logic-go/restore.go:41-47` and build copy at line 269-272 omit
  it. Evidence: live `perm_a1` had `metadata:{"callID":"call_a_read"}`, saved
  restore permission had no `metadata` (only `call_id`). The check compares
  restored permissions without metadata.
- Adapter shape gaps: `location` is parsed but unused; `session.renamed/updated`
  require top-level `sessionID` (the `info.id` fallback at
  `opencode.go:703` runs after record lookup, so info-only updates miss
  existing sessions); `question.v2.asked` ignores option `value` (translated
  value is the label). Also, on restore reattach `applyOpenCodeEvent`
  (`opencode.go:1308-1311`) marks a pending view `attached` on its first
  replayed event, so the check waits on final tool progress state rather than
  the attached flag alone.
- Read-only role denies `quit`, so the check terminates the read-only service
  with SIGTERM (exit 0, socket/token cleanup verified).
