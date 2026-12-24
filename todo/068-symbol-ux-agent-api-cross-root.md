# 068 — Symbol navigation UX and agent/script API: workspace symbols, references, jump history, multi-root profiles

Status: done 2026-12-24 — merged `718de1a19` (host workspace symbols A-g s / find references A-g r commands/keys/describe-key/profile/script + async symbol client/cancel/stale isolation + editable bounded workspace-symbol filter overlay + non-editable references list overlay + goto picker preview/current-replace/split activation + history back to origin + safe logs/redaction; agent-cli semantic symbol-at-point/definition/references/workspace-symbol/symbol-cancel structured JSON + symbols-demo + feature-demo 075 expectation; service openFileInternal replace=true cross-root jump/history + restoreFilePathValid canonical work-root-relative `..` paths revalidated inside active roots (absolute/outside/control rejected); SYMBOLS/PROTOCOL/logic/host/agent-cli README + new `141-symbol-ux.sh` + multi-root profile scenario tests; lead gates: logic-go 58/58 PASS 20.6s incl symbol stages + Go tests, 10 agent-cli demos PASS, focused 11 host scripts incl 141/136/087/138/140/133/075/061/103/116/099 x2 PASS, full host 85/85 PASS 39.2s unit 101/0; residual host open-file generic script semantics, pointer select/double-click activate, restore extension buffer/domain only, cold cancel timing fixture)
Priority: p1
Area: host-wayland symbol UX / agent-cli / multi-root profile workflow
Verified against: main `4b8eb60d3` (2026-12-23; 065/075/033/082/088 merged; 081 merged `0b73f9e89`; 089/090/091/094 merged baselines; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `host-wayland/` (commands/keys/overlays/lists/render/tests/
README), `agent-cli/` (semantic commands/docs/demos), `
bin/` + docs only if profile roots/workspace recipe needs small help;
`logic-go/` only for additive op fields needed by host/CLI
(coordinate with active logic-go cards); docs.
Conflicts: **Hard deps:** 066/067 (blocked). **Hard file conflicts:** active 036 owns host input/render/trich-host/host tests/README; active 059 owns logic-go service/PROTOCOL/README/test.sh if additive; wait/clear or explicit split; host UI/tests serialize with all host cards; agent-cli disjoint/coordinate merged 052/072; 081 merged `0b73f9e89`; 089/090/091 merged test baselines. **Doc-only coordination:** README/bench docs. 075 profile roots are default search roots, not security allow-lists; attempt paths per OS while keeping clean/secret-free display paths. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make the new symbol providers usable every day: host commands and keys for
definition candidates, workspace symbols and references with cross-root jump
and history, agent/script structured queries, and a documented gvmd + gvm-libs
workspace setup.

## Requirements

- Host definition UX: `A-g d`/`goto definition` uses provider candidates
  (pick from multiple with preview/location/root/kind/provider; single goes
  direct; cancel no-op); agree keys/commands in 065 and document in README/
  describe-key so no collisions with existing globals (Dir `s` etc.) or
  prompts; cross-root target opens editable/split per existing semantics;
  push/restore view history so back returns to origin, verify split/duplicate-
  view rules.
- Workspace symbol picker (`workspace symbols` command + key per 065/README):
  bounded async query, filter typed text, rows with kind/scope/root-relative
  path/line/provider, Enter opens, Esc cancels, stale/cancel/timeout no-op
  messaging; Find References (`find references` command/key) shows bounded
  structured results (reuse listing/overlay/list patterns; not editable text),
  select/Enter jumps, cancel/stale safe, no secret/query leak in logs.
- Agent/script API: `agent-cli` semantic commands for symbol-at-point,
  definition, references, workspace-symbol (cancel as applicable) with
  structured JSON results/candidates/provenance; script/host headless steps
  and PPM assertions; role/capability denial tests per 065; docs/README.
- Multi-root workflow: document/profile recipe for a gvmd context that includes
  gvm-libs as a configured root (e.g. `root()`/init.mjs + `trich-profile-config`
  or equivalent supported path), including Dir/open/restore across roots;
  verify gvmd <-> gvm-libs fixture end-to-end in headless host scenario with
  duplicate names/imports; follow 075 path policy (attempt paths, OS decides;
  keep clean token/secret-free display paths/logs/status/restore); profile/
  launcher check if launcher/config touched.
- Tests: host test script (next free number) covering keys/commands, picker
  input/selection/cancel, workspace symbol, references list jump, history/
  back, cross-root open/save/restore, script/agent parity, role denial, path/
  secret non-leak, stale/cancel; run twice + `make -C host-wayland
  check` once. Agent-cli demos PASS.

## Acceptance

- `make -C logic-go test` PASS (if additive fields changed);
  affected host script PASS twice + host check PASS; agent-cli demos PASS;
  launcher/config check PASS if touched; report branch/hash, files changed,
  commands/results, any decision/text updates proposed; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-068"`; commit with
  `Loop-item: 068`.
- Read `SYMBOLS.md` (noting 075 path policy supersedes confinement), 066/067
  response shapes, existing overlay/list/prompt patterns, agent-cli
  conventions, and profile roots/restore rules before coding.
