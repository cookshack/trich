# 072 — Bring agent-cli semantic commands up to date with layout, Dir, bury, and code-mounts ops

Status: done: merged `ba5da83ac` (agent-cli layout/tab_index/pane ops, bulk Dir marks, `code-mounts`; semantic/parity/all demos PASS)
Priority: p2
Area: agent-cli / agent-facing protocol consumer parity
Verified against: main `132cd4d96` (2026-12-22; feature set unchanged since `40acfd5d2`)
Touches: `agent-cli/{agent-cli.mjs,README.md,semantic-demo.mjs,parity-demo.mjs}`
(plus existing agent-cli demo(s) only if needed). No service, protocol, host,
launcher, logic-go, or bench source changes.
Conflicts: agent-cli only; disjoint from active host card 045, logic-go card
049, bench card 043, and active docs cards 065/071 (host-test card 054 is
merged `0b4689b26`). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Keep the agent-facing CLI able to drive and prove the context-service features
that already exist on `main`. Today several service operations/fields are
either silently dropped by semantic commands or only reachable through `raw`,
so an agent using the semantic CLI cannot reliably operate duplicate tabs,
pane close/max/resize, `code-mounts`, or bulk Dir marks.

## Current state (verified on main `40acfd5d2`; unchanged on `132cd4d96`)

- `logic-go/PROTOCOL.md` documents `tab.tab_index` for selecting/closing
  duplicate occurrences, and `pane` actions `close`/`max`/`resize` with
  `split`, `edge`, `ratio`, and `delta` fields (`view_ops.go` implements them;
  `pane resize` is covered by `pane-resize-check.mjs`). `agent-cli.mjs`
  `handleCommand` only lists `action/orientation/view/session/path/dir/pane`
  for `tab` and `pane`, and `buildSemanticRequest()` copies only keys present in
  that allow-list. As a result `tab_index`, `split`, `edge`, `ratio`, and
  `delta` are silently ignored instead of being forwarded or rejected, and the
  CLI help still says `pane (split/focus)`. The README `tab`/`pane` rows omit
  the newer actions/fields.
- The service exposes read-only `code-mounts` (`logic-go/service.go`
  dispatches it; `container_manager.go` `handleCodeMountsOp` returns
  `work`/`candidates`/`defaults`, with additive candidate/default metadata
  coming from card 048). `agent-cli.mjs` has no `code-mounts` semantic command,
  help line, README row, or demo; an agent must hand-craft a `raw` request.
- The service supports bulk Dir marks `delete-marks` and `copy-marks`
  (`logic-go/dir.go` and `PROTOCOL.md`). The generic `dir` semantic command can
  carry `action`, `recursive`, and `to`, but its help/README action list omits
  both actions and no semantic demo exercises them.
- `bury` is implemented and exercised in `semantic-demo.mjs`, and appears in
  the CLI help, but is missing from the README command table.
- Existing `semantic-demo.mjs` covers only `pane focus`/`split`; there is no
  CLI coverage for `tab_index` duplicate targeting, pane close/max/resize,
  `code-mounts`, or bulk Dir marks.

## Requirements

1. **Forward current layout fields and validate their types:**
   - Add `tab_index` (non-negative integer) to the semantic `tab` command.
   - Add `split`, `edge`, `orientation` (strings) and `ratio`, `delta`
     (finite numbers) to semantic `pane`, alongside the existing actions and
     targets. Support a `number` field type (reject non-number/NaN/Infinity)
     instead of forcing integer-only parsing for ratios/deltas.
   - Update usage/help and README rows for `tab` (`select`/`next`/`prev`/
     `close`, `tab_index`) and `pane` (`split`/`focus`/`close`/`max`/`resize`,
     `split`/`orientation`/`edge`/`ratio`/`delta`).
   - Malformed CLI field types must fail as `cli_invalid_command` without
     sending a request; valid requests must use the normal tracked `base_seq`
     and pass service errors (`view_not_found`, `split_not_found`,
     `pane_not_found`, `last_pane`, `conflict`, `capability_denied`, etc.)
     through unchanged with no client-side mutation.

2. **Add semantic `code-mounts`:**
   - Add a read-only command forwarding optional string `work` to the service
     op, with no `base_seq` sent (the service allows read-only+ roles and does
     not mutate). Return the service response unchanged (do not synthesize
     defaults or rewrite candidate paths); pass `supervisor_unavailable`,
     `invalid_request`, and role errors through without secrets/path echo
     beyond the service's own payload.
   - Update help and README; use the existing socket/fixture pattern or add
     additive stdio pass-through for `--opencode-mounts-fixture` /
     `--opencode-supervisor` only if needed to exercise a deterministic
     fixture; do not change service/protocol code.

3. **Document and prove remaining commands:**
   - Add the README `bury` row and update the `dir` row/help for
     `delete-marks` and `copy-marks` (`to`/`recursive` fields and their
     path-access/error semantics; owner direction 075 supersedes app-level
     workspace confinement, so do not document confinement rejections).
   - Extend `semantic-demo.mjs` and/or `parity-demo.mjs` with deterministic
     cases: split/duplicate a view, use `tab` with `tab_index` to select/close
     the intended occurrence, exercise `pane close`/`max`/`resize` (ratio and
     delta/edge), `dir` `copy-marks`/`delete-marks` (including recursive/dir
     and read-only/stale-conflict errors), and `code-mounts` against a fixture
     (or assert structured `supervisor_unavailable` plus a fixture-supervisor
     success if the fixture path is added). Assert `seq`/views/files unchanged
     on failures and read-only denials.

## Acceptance

- `node agent-cli/semantic-demo.mjs` PASS.
- `node agent-cli/parity-demo.mjs` PASS.
- All existing agent-cli demos touched by the change PASS (`demo.mjs`,
  `socket-demo.mjs`, `feature-demo.mjs`, `editops-demo.mjs`,
  `workspace-search-demo.mjs`, `man-demo.mjs` if relevant) and
  `node --check agent-cli/agent-cli.mjs`.
- Report branch, commit hash, commands/results, new command/field coverage,
  and any residual limitation. No service/protocol/host/launcher/logic-go/bench
  files modified; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-072"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-072-agent-cli "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
