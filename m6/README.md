# M6-T10 edge fixture

`fixtures/m6-edge.events.jsonl` is a deterministic opencode adapter event log
for two concurrent main sessions (`ses_alpha`, `ses_beta`). It exercises only
event shapes handled by `logic-go/opencode.go`:

- `session.created` (with `location`), `session.execution.started`,
  `session.renamed` (`data.title`), `session.updated` (`data.info.title`)
- `session.inbox.enqueued` / `.delivered` / `.cancelled` (held, delivered and
  cancelled prompts per session)
- `session.text.started` / `.delta` / `.ended` (completed and unfinished
  streamed text), `session.reasoning.started` / `.delta` / `.ended`
- `session.tool.input.started` / `.delta` / `.ended`, `session.tool.called`,
  `session.tool.progress` (streaming and completed tools, metadata updates),
  `session.tool.success`
- `permission.v2.asked` / `.replied` (pending requests plus an event-replied
  one; `resources`, `save`, `metadata.callID`)
- `question.v2.asked` / `.replied` / `.rejected` (multi-field, multi-select,
  custom fields/options; requestID and id removal paths)
- `form.created` / `.replied` / `.cancelled` (multi-field, multi-select,
  custom fields plus event-replied/cancelled forms)

`fixture-edge-check.mjs` accepts the service binary path (default
`logic-go/.build/trich-service`), uses a temp workspace and runtime
dir, and checks exact view/session/attention ordering, question
fields/options/custom flags, queued prompt/steer/inbox cancel, streamed
delta/update/rename/progress state, permission/question reply/cancel ops,
restore-save/reload with async reattach, read-only denial/no mutation, and
canonical `.state`/`.frame` stability.

## Parser shapes and M6-T16 resolutions

M6-T16 fixes several previously tracked gaps below: info-only
`session.renamed/updated` updates existing sessions via `info.id`; question
option `value` is preserved (label fallback); reattach stays pending through
replay and attaches at settle (`__reattach.done` / timeout / error); live and
restored permission metadata are bounded-sanitized with no secrets. Empty
`fields: []` and permission metadata restore were fixed by M6-T7. M6-T24 adds
form option value label fallback while keeping duplicate form ids idempotent.

## Parser shapes and known gaps

- `location` is parsed (`opencode.go` `openCodeEventFromMap`) but not consumed
  by any translation case.
- `session.renamed` / `session.updated` need a top-level `sessionID`/`sessionId`
  for lookup; `data.info.title` is used as a fallback title. `info.id` is only
  consulted when `sessionID` is empty, after the record lookup, so an
  `info`-only update creates an empty-session view rather than updating an
  existing session.
- `question.v2.asked` reads `questions[].header/question/custom/multiple` and
  `options[].label/description`; option `value` is ignored (the translated
  option value is the label). The question title is the first field's header
  (or question).
- `form.created` maps `fields[].title` to `header`, `description` to
  `question`, and `type == "multiselect"` to `multiple`.
- `form.replied` / `form.cancelled` remove by `data.id`; `question.v2.replied`
  / `.rejected` remove by `requestID` or `id`; both need `sessionID`.
- `session.tool.input.delta` is applied only while a tool is between
  `input.started` and `input.ended`.
- `session.inbox.cancelled` only removes a held/queued prompt; it does not
  create a user part.
- Restored empty question field arrays serialize as `null`: `restore.go:279`
  copies `q.Fields` with `append([]externalQuestionField(nil), q.Fields...)`,
  so an empty non-nil slice becomes nil and JSON emits `"fields": null` instead
  of `[]`. The fixture's cancel form now has one field so strict restore
  comparison stays green; a `fields: []` form still reproduces this.
- `restorePermission` (`restore.go:41`) stores only id/action/resources/save/
  call_id, not permission `metadata`; restored permission metadata is absent
  (the check compares restored permissions without `metadata`).
- On restore reattach, `applyOpenCodeEvent` marks a pending external view
  `attached` on its first replayed event (`opencode.go:1308-1311`), before all
  replay events finish; the check waits on final tool progress state rather
  than the attached flag alone.
