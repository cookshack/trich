# 073 — Expose top/processes surface ops in agent-cli after 059

Status: done 2026-12-23 — merged `6e9774736` (agent-cli semantic `top` + `processes` sort/filter/clear-filter/move/select/scroll/close/refresh/tick with read-only no base_seq, capability negotiation/visibility/role denial, stdio-only proc fixture flags, README + semantic/parity demos with fixture procfs/tricky and no-secret/no-cmdline assertions; lead gates: --check, semantic-demo, parity-demo, demo, socket-demo all PASS; worker same PASS)
Priority: p2
Area: agent-cli / top process monitor consumer
Verified against: main `4b8eb60d3` (2026-12-23; 058/071 merged; active 059 WIP `ebbaa6a4b`; active 036 host; agent-cli disjoint)
Touches: `agent-cli/{agent-cli.mjs,README.md,semantic-demo.mjs,parity-demo.mjs}`
only. No logic-go/service/protocol/host/launcher edits.
Conflicts: agent-cli only; disjoint from active 059/036 production files and merged benchmarks. **Hard deps:** 059 active (blocked until headless top/processes ops merge); depends on normative contract from 058 (`logic-go/PROCESSES.md`, merged `b22d07f52`) and coordinate field/op names with final 059 `PROTOCOL.md`/implementation rather than guessing; preserve 058 visibility boundary and 063 action gate. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make the new built-in `top` process monitor usable by agent consumers through
the semantic agent CLI, not only by hand-written `raw` JSONL requests. The
058-064 queue defines the service surface and host UI, but none of those cards
mention `agent-cli/`; existing agent-cli work (052/072) has no
`top`/`processes` commands.

## Current state (verified on main `04df28883`)

- 058 merged `logic-go/PROCESSES.md` in `b22d07f52` and 071 contract cleanup
  merged `64bdd6154`; `059` (headless `processes` surface + fixture procfs
  sampler + `top` op) is active WIP `ebbaa6a4b` (base `8f71316ed`; serialize logic-go files while it runs; 075/033/082/088/090 merged) and
  `060` (real `/proc` sampler + host UI) follows it. No processes/top op
  exists in the current `logic-go/PROTOCOL.md` or `agent-cli` yet.
- The top queue requires a read-only structured `processes` surface, a `top`
  open/focus op, sampling lifecycle policy, and a strict visibility boundary:
  host-wide process data is denied to container/agent clients by default, and
  cmdline/environ/secret data must never leak. Later `063` actions are
  owner-decision-gated and must not be exposed before that decision.

## Requirements

- After 059 merges (with 058's `PROCESSES.md` already in place), add semantic
  agent-cli command(s) covering the
  service's documented `top`/processes operations (at minimum opening/focusing
  the top surface via `top`; add any processes refresh/sort/filter/selection
  ops that 058/059 defines). Forward only documented fields with strict CLI
  type validation; send no `base_seq` for read-only ops and preserve tracked
  `base_seq` for any mutating op the contract defines.
- Do not invent client-side process data, defaults, or filtering. Return the
  service's structured response unchanged and pass structured role/capability/
  visibility errors (`capability_denied`, `invalid_request`, `unsupported`/
  not-permitted cases, stale conflict) through with no mutation or extra
  secret/cmdline/environ echo. Keep container/agent-client visibility denial
  intact; do not add actions before 063's owner decision gate.
- Update `agent-cli.mjs` usage/help and `README.md` command rows with exact
  fields, roles, and read-only/`base_seq` behavior. Add deterministic demo/
  parity coverage using 059's fixture procfs path (and if needed an additive
  stdio pass-through flag for the fixture root/sampler flags, without changing
  service/protocol source). Include allowed read-only, denied container/agent
  visibility, invalid-field `cli_invalid_command`, and no-secret/no-cmdline
  assertions.
- Preserve all existing agent-cli commands/demos; no host-wayland, logic-go,
  protocol, launcher, or bench edits.

## Acceptance

- `node agent-cli/semantic-demo.mjs` PASS (including new
  top/processes cases) and `node agent-cli/parity-demo.mjs` PASS.
- Existing `demo.mjs`/`socket-demo.mjs` PASS; `node --check
  agent-cli/agent-cli.mjs`.
- Report branch, commit hash, exact commands/results, fixture procfs evidence,
  visibility/role error coverage, and any contract fields intentionally
  deferred. No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Do not start until 059 is merged (071 cleanup is already merged
  `64bdd6154`) and `PROCESSES.md`/`PROTOCOL.md` define the op names/fields.
  Re-verify against current `main` first.
- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-073"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-073-agent-cli-top "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
