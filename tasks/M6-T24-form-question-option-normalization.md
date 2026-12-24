# M6-T24 — Form/question option normalization: value fallback + answer shape consistency

Status: done
Owner: agent

## Goal

M6-T16 fixed `question.v2.asked` option `value` (label fallback), but
`form.created` still uses only explicit `value` and there is no direct coverage
that both incoming paths normalize options/fields consistently for the same
answer payloads. Close the remaining translation inconsistency while preserving
existing fixture/API compatibility.

## File ownership

Edit only `logic-go/opencode.go` (form/question option/field
normalization), `logic-go/opencode-event-fidelity-check.mjs` (extend
checks; minimal if needed), append Evidence to your card only. Do not edit
opencode_http.go/restore.go/core/dir*/service/view_ops/host/m4/m5/test.sh/
PROTOCOL/ledger/status/decisions/READMEs; lead integrates.

## Requirements

- `form.created` options normalize `value` with label fallback (explicit
  non-empty value preserved; empty/missing value -> label), keeping
  label/description and field key/title/description/custom/multiple mapping
  intact; dedupe/idempotent form created behavior unchanged (duplicate id no-op).
- `question.v2.asked` options preserve explicit value/label fallback and
  question/form field metadata needed by host answer prompts; document any
  mapping asymmetry (e.g. field header/question/title aliases) in Evidence.
- Ensure answer payload shape passed through `code-question`/adapter for
  single/multi-field, multi-select arrays, and explicit selected option value
  stays compatible with existing mock HTTP/real smoke; no mutation/seq on
  errors/read-only; no secret/URL leak.
- Extend `opencode-event-fidelity-check.mjs` with form.created option value
  explicit/missing/label-fallback, duplicate form.created no-op, multi-field
  answer payload shape checks for form and question; keep all checks PASS.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
`node logic-go/opencode-event-fidelity-check.mjs
logic-go/.build/trich-service` PASS; full `make -C
trich test` (all existing 32 stages) PASS; `node
m4/check.mjs --with-real` PASS. Report branch/commits, commands/
results, behavior changes, limitations.

## Evidence (2026-12-20, worker branch `agent/trich-m6t24`)

Implementation commit: `0c11b08b8` (`M6-T24: normalize form.created option
values and extend fidelity check`). Evidence commit appends this section only.

Files changed:
- `logic-go/opencode.go`:
  - `form.created` option translation now normalizes `value` with the same
    label fallback as `question.v2.asked`: an explicit non-empty string
    `value` is preserved; empty or missing `value` falls back to `label`.
    `label` and `description` are preserved, and field mapping stays
    `key`, `title` -> `header`, `description` -> `question`, `custom`, and
    `type == "multiselect"` -> `multiple`. Duplicate `form.created` ids remain
    a no-op (first translation kept, no append/seq change).
  - `question.v2.asked` behavior is unchanged: explicit option `value`
    preserved, empty/missing falls back to `label`, label/description and
    field custom/multiple metadata intact.
- `logic-go/opencode-event-fidelity-check.mjs`:
  - Fixture form adds missing-value and empty-value options to verify
    explicit/missing/empty normalization (`all`/`one` explicit,
    `Fallback`/`Empty` from label) with descriptions intact.
  - Fixture adds a duplicate `form.created` with the same id and changed
    title/fields after the original; expected questions still contain only the
    original translation, proving duplicate no-op.
  - Answer section asserts translated field keys for both question
    (`Choice,Note`) and form (`scope,comment`), adds error-path checks
    (unknown form id -> `question_not_found`, non-object answer ->
    `invalid_request`) with unchanged seq/view, and exercises multi-field
    question (`Choice` multi-select array + `Note` scalar) and form (`scope`
    multi-select array with explicit+fallback values + `comment` scalar)
    answer payload echoes.
  - All prior sections (read-only denial/no mutation, info-only updates,
    permission metadata sanitizer/no secrets, restore/reattach pending/settle,
    error/timeout paths, canonical `.state`/`.frame`, contract checks) remain
    PASS.

Input alias asymmetry documented:
- `question.v2.asked` input `data.questions[]` maps `header` -> field `header`
  and field `key` (ordinal string fallback when header is empty), `question`
  -> field `question`; question `title` is the first field's `header` (else
  `question`). It does not read `title`/`description` aliases.
- `form.created` input `data.form.fields[]` maps `key` -> field `key`,
  `title` -> field `header`, `description` -> field `question`, `custom` ->
  `custom`, and `type == "multiselect"` -> `multiple`; form `title` comes
  from `form.title`. It does not read `header`/`question`/`multiple` boolean
  aliases.
- Both paths emit the same `externalQuestionField` /
  `externalQuestionOption` output shape, so hosts see consistent fields and
  normalized option values despite the input naming asymmetry.

Answer payload shape compatibility (unchanged):
- `code-question` `answer` is an object keyed by translated field key
  (question header or ordinal fallback; form field key) with scalar or
  multi-select array values, including explicit and label-fallback option
  values.
- Fixture adapter echoes the object in `session.form.reply`; HTTP adapter maps
  `question` answers to ordered `answers: [[...], ...]` arrays for
  `/session/<id>/question/<id>/reply` and sends form answers as the object to
  `/session/<id>/form/<id>/reply`. Existing mock HTTP/real smoke answer paths
  remain PASS.

Commands run in this worktree (all PASS):

```
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
node logic-go/opencode-event-fidelity-check.mjs logic-go/.build/trich-service
# PASS read-only denial/no mutation; info-only/option/permission/answer;
#      form/question option normalization + duplicate form no-op;
#      question/form multi-field answer shape + error no mutation;
#      live+restore permission metadata/no secrets; reattach pending during
#      replay then attached at settle; error/timeout paths; canonical
#      .state/.frame stability; all M6-T16 checks
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test
# PASS all 32 existing stages (including [31/32] M6-T16 fidelity check)
node m4/check.mjs --with-real
# PASS combined phases 1-4, mock HTTP/SSE form reply/cancel, metrics, real-smoke
```

Limitations / notes:
- `opencode_http.go` was not edited per file scope; question key ordering for
  HTTP answers remains header/ordinal based, and form answers remain object
  pass-through.
- Alias normalization between `form.created` (`title`/`description`) and
  `question.v2.asked` (`header`/`question`) was intentionally not added; the
  asymmetry is documented above and both paths share the same output schema.
- Non-string option values still resolve through `getStr` and therefore fall
  back to `label`; no new sanitization was added to question/form option text
  (permission metadata sanitizer and secret/URL non-leak checks are unchanged).
