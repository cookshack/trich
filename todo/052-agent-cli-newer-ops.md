# 052 — Expose newer context-service ops as semantic `agent-cli` commands

Status: done — merged `16e219d9b` (2026-12-22; newer semantic commands + aliases/validation; parity demo and all agent-cli demos PASS)
Priority: p2
Area: agent-cli / agent protocol consumer
Verified against: main `931e152bc` (2026-12-22)
Touches: `agent-cli/{agent-cli.mjs,README.md}`,
existing/new focused demos under `agent-cli/*-demo.mjs`
(e.g. extend `semantic-demo.mjs`/`feature-demo.mjs` or add a parity demo).
No logic-go, host-wayland, launcher, or protocol changes.
Conflicts: fully disjoint from host/logic-go/launcher/bench tracks (049, 051,
052, 034-048). Coordinate only if another card changes an op's wire shape
(e.g. 048's container/create defaults); do not change the service protocol or
break `raw` passthrough. Preserve canonical `.state`/`.frame`/`.trace`
contracts and the C host + Go logic-service split. Do not edit `LEDGER.md`/
`STATUS.md`/`DECISIONS.md`.

## Goal

`agent-cli/agent-cli.mjs` is the real agent-facing consumer of the
context service. M6-T9/M6-T19 and later additions gave it typed semantic
commands so an agent does not need hand-encoded `raw` JSON for common work.
Several newer service ops and fields are still missing from the semantic
surface, forcing agents onto unvalidated `raw` or making some workflows
impossible through the CLI. Bring the semantic CLI up to date with the
existing protocol while keeping it stdlib-only, redaction-safe, and
backward-compatible.

## Current state (verified on main `931e152bc`)

Service ops documented in `logic-go/PROTOCOL.md` vs the
`agent-cli.mjs` command switch/README table:

- `code-config` (`list`/`status`/`agent`/`model`, optional
  `session`/`view`/`adapter`/`adapter_id`; model `provider`/`provider_id`/
  `providerID`/`variant`) has no semantic CLI command; only `raw` works.
- `code-session` in the CLI accepts only `action`, `title`, `agent`, `parent`
  (and rejects unknown fields). The service also supports create-time
  `model`/`provider`/`provider_id`/`providerID`/`variant` and
  `action:"attach"` with `session`/`session_id` and `adapter`/`adapter_id`;
  neither can be expressed semantically today.
- `code-row` omits additive `action_index` (for `activate` on non-primary row
  actions), so the CLI cannot select a specific row action.
- `save-all` and `close-buffer` are missing; `view-range` and `view-point`
  read-only ops are missing; `goto-home` and `goto-definition` are missing;
  `lifecycle` (`status`/`quit`) and command-role `restore-save` are only
  reachable via `raw` (README explicitly points to raw for `restore-save`).
  Existing `quit` applies the core editor quit event and is not lifecycle
  quit; keep that existing behavior.
- Existing CLI semantic commands cover mark/clipboard/indent/comment/whitespace
  edits, `save`, `save-as`, `revert-buffer`, `open-file`/`open-dir`, `dir`,
  focus/bury/tab/pane/history/view-scroll, attention, Code prompt/steer/
  interrupt/permission/question/session create/row, shell, workspace-search,
  man and `raw`; those must remain unchanged.

## Requirements

- Add typed semantic commands (usage/help + README table):
  - `code-config` (`action` list/status/agent/model; fields above; aliases
    normalized; mutating agent/model send `base_seq`, read-only list/status do
    not; validate conflicting aliases/types at CLI).
  - extend `code-session` with create `model`/`provider`/`provider_id`/
    `providerID`/`variant` and `action:"attach"` (`session`/`session_id`,
    `adapter`/`adapter_id`), preserving existing create defaults and response
    pass-through.
  - extend `code-row` with optional `action_index` (non-negative int, only
    forwarded on `activate`; let service return structured errors otherwise or
    validate consistently with existing CLI style; document).
  - `save-all` (optional `overwrite`, `base_seq`), `close-buffer` (target
    `view`/`session`/`path`/`dir`, `base_seq`), read-only `view-range` and
    `view-point` (target + range/line/col validation; no base_seq), edit
    `goto-home`/`goto-definition` with `base_seq`, `lifecycle` (`action`
    status/quit; role/command semantics per PROTOCOL; no base_seq), and
    `restore-save` (command-role; no base_seq).
- Match existing CLI conventions: strict JSON type/shape validation with
  `cli_invalid_command`, allowed fields only, service validation/structured
  errors passed through unchanged, no mutation on CLI/API errors, explicit
  `base_seq` or tracked seq for mutating ops and only where PROTOCOL says,
  audit source/actor defaults, no command text/tokens/secrets/paths echoed in
  CLI errors/stderr, and `raw`/existing commands unchanged.
- Do not edit the Go service or host; use existing ops exactly as specified in
  `PROTOCOL.md`. If the protocol has an alias conflict/edge (e.g. both
  `session` and `session_id` supplied differently, negative `action_index`,
  non-command role for restore), fail cleanly without leaking values and cover
  it in tests.
- Update `agent-cli/README.md` (commands table, base_seq/audit
  rules, validation/redaction notes). Add focused deterministic demo coverage
  (fixture/mock adapters; no network/Docker needed) for each new command:
  success shapes, aliases, validation errors, stale `base_seq` conflict/re-read
  if mutating, read-only/command-role denials, `no_mutation`/seq stability,
  `action_index`, attach/model, lifecycle/restore-save, and no secret/path
  leaks. Keep existing demos green.

## Acceptance

- `node agent-cli/demo.mjs`,
  `semantic-demo.mjs`, `socket-demo.mjs`, `runtime-demo.mjs`,
  `workspace-search-demo.mjs`, `man-demo.mjs`, `feature-demo.mjs`,
  `editops-demo.mjs` and new/updated demo(s) all PASS.
- No changes outside `agent-cli/`; `raw`/existing CLI output and
  canonical fixtures/contracts unchanged; token/secret/path non-leak asserted.
- Report branch, commit hash, command matrix, exact commands/results, and
  residual limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-050"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-050-agent-cli "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/results, and residual risks to the lead.
