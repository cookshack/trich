# M6-T12 — Native scenario expansion + C/Go parity/contracts check

Status: done
Owner: agent

## Goal

Only three v0 scenarios cover byte parity/contracts. Add scenarios for undo/redo,
mark movement/deletion, multi-buffer switching, prompt cancel/backspace, and a
parity check compiling/running C baseline and Go on all new fixtures.

## File ownership

New `scenarios/examples/*.scn` (e.g. edit-undo-mark, multi-buffer,
prompt-cancel), `scenarios/README.md`, new `logic-go/scenario-expansion-check.mjs`,
this card. Do not edit test.sh/core.go/other Go/host/m4/m5/ledger/status/
decisions; if a new scenario reveals unsupported core command, report exact
evidence rather than broad core changes.

## Acceptance

New `logic-go/scenario-expansion-check.mjs` compiles C baseline to temp dir like
test.sh, runs both binaries on existing + new scenarios, checks byte-identical
`.state/.frame/.trace` + workspace and `contracts/trich-contract.mjs check`
clean, no temp leaks. `node --check` + check with service binary PASS. Report
commit, commands/results, limitations.

## Evidence

- Branch: `agent/trich-m6t12`.
- New scenarios: `scenarios/examples/edit-undo-mark.scn`
  (mark set/moved, delete forward/backward, undo/redo, save),
  `multi-buffer.scn` (buffer switching, per-buffer undo, explicit/nested saves,
  resize), `prompt-cancel.scn` (C-x C-f prompt open, type/backspace, C-g cancel,
  reopen, backspace, accept path, edit/save).
- `scenario-expansion-check.mjs` compiles the C baseline with `cc` into a temp
  dir, runs both binaries on the three existing success scenarios + three new
  scenarios, compares stdout/stderr/exit status/`.state`/`.frame`/`.trace`/
  workspace bytes, runs `contracts/trich-contract.mjs check` on all scenario
  inputs and generated artifacts, checks malformed failure parity, and verifies
  no temp workspace leak; temp dir is removed in `finally`.
- Verification commands/results:
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> built `.build/trich-service`.
  - `node --check logic-go/scenario-expansion-check.mjs` -> PASS.
  - `node logic-go/scenario-expansion-check.mjs logic-go/.build/trich-service`
    -> PASS all 6 scenarios (`open-edit-save`, `search-forward`, `events-all`,
    `edit-undo-mark`, `multi-buffer`, `prompt-cancel`), both failure-parity
    fixtures (`bad-scn`, `bad-syntax`), contracts, and temp cleanup.
  - `node contracts/trich-contract.mjs check scenarios/open-edit-save.scn scenarios/examples`
    -> ok for all `.scn`, `.state`, `.frame`, `.trace` files.
- Limitations:
  - `contracts/validate.mjs` currently rejects bare `(save)` (observed
    `E_SCENARIO_EVENT: save form is (save ["<path>"])` at
    `multi-buffer.scn:17`), although README/Go/C support it; the scenario uses
    explicit `(save "a.txt")` and the validator was not changed per file scope.
  - Check requires the Go service binary argument and a system `cc`; it tests
    v0 scenario parity only, not JS oracle replay.
