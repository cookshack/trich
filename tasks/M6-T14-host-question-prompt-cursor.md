# M6-T14 — Host question answer prompt, question field parsing, prompt cursor editing

Status: done
Owner: agent

## Goal

Close host cockpit gaps found by audit: pending questions can only be cancelled,
service-client parses only question id/title (not fields/options), and the
transient host prompt has no cursor movement/editing (Left/Right/Home/End/
Delete/Ctrl-U/Ctrl-W). Make questions answerable from the window and prompts
ergonomic while keeping the host a pure service client.

## File ownership

Edit only `host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh}` + optional new host fixture/script + append Evidence to this card. Do not edit logic-go/m4/m5/LEDGER/STATUS/DECISIONS/PROTOCOL/READMEs; lead integrates.

## Requirements

- `service-client` parses `pending_question` (and questions list if present)
  `id/title/fields` with field `key/title/header/question/description/custom/
  multiple/options[{value,label,description}]`; free memory; preserve existing
  M4/M5/M6 log lines/fields/order and append safe additive question/log fields.
- Focused Code with a pending question: add a service-mode key/prompt path to
  answer it (window-owned transient prompt; e.g. key `q` or unused combo)
  collecting the expected field value(s) (single/multi-field/multi-select/
  custom supported according to parsed fields; deterministic syntax like
  `key=value` / first-field default documented in Evidence) and submitting
  `code-question` `{session, form_id, answer:{...}}` with current `base_seq`/
  window audit. Escape cancels the prompt; keep an explicit cancel-question
  path (existing Esc-cancel or script) working. Log `host_prompt` open/edit/
  submit/cancel and request response ok/error.
- Prompt cursor editing for all host prompts (`open-file`, `code-prompt`,
  `code-steer`, `code-new`, Dir prompts, `dir-filter`, question answer):
  Left/Right/Home/End/Delete/Backspace/C-u/C-w and printable insertion at
  cursor; prompt status/log reflects cursor position; Enter/Escape semantics
  unchanged.
- Script commands: add explicit question answer command (e.g.
  `code-question-answer <session> <form_id> key=value ...` or equivalent) and
  cancel command; keep existing `code-answer` permission semantics and other
  script commands unchanged.
- Extend host-wayland/test-headless.sh: headless Weston tests for question
  field parsing/answer submission (options/custom/multifield), prompt cursor
  editing (Left/Right/Home/End/Delete/C-u/C-w) on at least two prompt kinds,
  PPM ink/changed-frame, token non-leak; existing sections all PASS.

## Acceptance

`make -C host-wayland check` ALL PASS; `./m5/workflow-host.sh`
PASS. Report branch/commit hash, commands/results, question syntax/policy,
limitations.

## Evidence

- Branch `agent/trich-m6t14`; implementation commit `f7a8098cc` (M6-T14).
- Files changed: `host-wayland/service-client.h` /
  `service-client.c` (question field/option structs, `pending_question` +
  `questions[]` id/title/fields/key/title/header/question/description/custom/
  multiple/options[{value,label,description}] parse + deep free, additive
  `service_external ... question_fields=N question_options=N` and additive
  `service_question`/`service_question_field`/`service_question_option`/
  `service_question_list` logs while preserving existing log lines/order),
  `host-wayland/wayland-host.c` (focused-Code `q` transient
  `question-answer` prompt; shared cursor editing/logging for every host prompt;
  script `code-question-answer <session> <form_id> key=value ...` and
  `code-question-cancel <session> [form_id]`; existing script commands
  unchanged), `host-wayland/test-headless.sh` (new section 9 M6Q),
  `host-wayland/m6-question.events.jsonl` (host fixture: form.created
  select/custom/multifield + question.v2.asked multiselect/custom + script
  answer/cancel forms).
- Question prompt key/syntax policy:
  - Focused Code with pending question: `q` opens window-owned transient prompt
    `question-answer`; `Escape` cancels only the host prompt (service question
    stays pending); explicit cancel remains focused-Code `Escape` (no prompt),
    `code-cancel-question <session>`, and new
    `code-question-cancel <session> [form_id]`.
  - Single field: plain text is the value; optional leading `key=` is accepted.
    Option tokens resolve exact/ci against option value then label (emitting
    option value); unknown tokens are kept verbatim for `custom` fields.
  - Multi-field: `key=value` assignments separated by `;` (e.g.
    `Targets=Unit,E2E;Note=custom note`); keys match parsed field key (also
    header/title alias); no `=` assigns the whole text to the first field.
  - `multiple:true` fields split comma-separated tokens into a JSON string array
    (`extras=tests,docs` -> `["tests","docs"]`); single fields emit a string.
    Submit sends `code-question` `{session, form_id, answer:{...}}` through the
    existing window request path (`base_seq`, `source/actor:"window"` audit,
    matching `service_response`); `host_prompt_result` logs question submit
    outcome. Invalid/unknown field syntax logs `host_prompt_error` and keeps the
    prompt open.
- Prompt cursor editing (all host prompts: open-file, code-prompt, code-steer,
  code-new, dir-create/mkdir/rename/copy/delete-confirm/filter, question-answer):
  Left/Right/Home/End/Delete/Backspace/C-u (clear)/C-w (kill previous word) and
  printable/UTF-8 insertion at cursor; existing Enter/Escape/y/n delete-confirm
  semantics unchanged. Existing `info host_prompt ...` line is byte-compatible;
  additive `info host_prompt_cursor active=... kind=... cursor=N len=N
  text="..." event=...` logs position, and status appends `[cursor=N]` when the
  cursor is not at end (existing status text unchanged at end).
- Verification in worktree (`export PATH=/home/matt/tools/m2/go/bin:$PATH`):
  - `make -C host-wayland check` -> `test: ALL PASS` (legacy,
    open-edit-save, search-forward, M3-T3/T6/T5, M5 sections, M6 filter/sort,
    M6 code-new, new M6Q question/cursor section all PASS; M6Q PPM ink step-02
    23828, step-12 22390, step-15 21183, step-21 19809, step-36 16120, step-43
    15177, final 15955; changed-frame checks pass).
  - `./m5/workflow-host.sh` -> `m5-workflow: PASS all M5 combined
    headless Weston workflow phases` (4 consecutive runs passed after one
    transient pre-existing dir-watch/base_seq conflict run in phase3).
- Limitations: host remains a pure service client (no service/protocol changes);
  headless Weston still has no wl_seat, so script/key semantic handlers are
  exercised (same handlers as real keyboard tokens; special_key_token maps
  Left/Right/Home/End/Delete/Backspace to C-b/C-f/Home/End/Delete/Backspace);
  question option validation is permissive (unknown non-custom tokens pass
  through verbatim); `title`/`description` fields are parsed/logged but current
  Go view schema emits service field `header`/`question` only.
