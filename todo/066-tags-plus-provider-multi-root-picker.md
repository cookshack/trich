# 066 — Tags++ provider: cached async multi-root tag lookup, scope-aware candidates, host picker

Status: done 2026-12-24 — merged `19eac3649` (Tags++ provider per 065: multi-root canonical root-0+profile roots, lazy per-context bounded cached async index with identity/content-hash invalidation, TAGS.mjs/classic tag parsing + scope/kind/line/pattern/column/role ranking/candidates, 075 path-attempt policy, off-loop definition/symbol-at-point/symbol-cancel + legacy goto-definition compatibility/structured errors/read-only/token safety; host service-client additive candidates + goto-picker overlay/keys/click/scripts/logs + `136-goto-picker.sh`; fixtures/docs/README; lead gates: logic-go 56/56 PASS 20.4s incl stage 56 symbols + perf cold_wall 202ms warm_avg 1.83ms invalidation 256ms, path-access-check PASS, agent-cli parity-demo PASS, focused 136/099/test-keys x2 PASS, full host check 81/81 PASS 42.1s unit 101/0 after rerun past unrelated 113 hotpath flake; worker perf 7.7MB 55k entries cold 136ms warm 1.26ms invalidation 113ms vs legacy 91ms/query; residual 067-070 live index/LSP unimplemented, header heuristics)
Priority: p1
Area: logic-go tag provider / multi-root / host candidate picker
Verified against: main `4b8eb60d3` (2026-12-23; 065/075/033/082/088 merged; 081 merged `0b73f9e89`; 048/094/089/090/091 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `logic-go/` (`goto_definition.go` or new
`symbols.go`/`symbol_tags.go`, provider interface per 065, `service.go` op
wiring, `PROTOCOL.md`, `README.md`, `SYMBOLS.md` path-policy wording,
checks/`test.sh`); `host-wayland/`
(goto-definition response parsing/picker overlay/logs/scripts/tests/README);
`agent-cli/` only if additive definition candidate parsing needed
for existing command (coordinate 052); docs.
Conflicts: **Hard deps:** 081 merged `0b73f9e89` (satisfied). **Hard file conflicts:** active 059 owns logic-go `service.go`/`PROTOCOL.md`/`README.md`/`test.sh` (wait/clear or explicit split); active 036 owns host render/input/trich-host/host tests/README (picker overlap; wait/clear or explicit split); 048/094/089/090/091 merged baselines. **Doc-only coordination:** README/bench docs; do not break existing `goto-definition` request/response contract or host `A-g d` logs/keys unless additive per 065; no LSP/index-engine source here (067/069); preserve 075 path policy. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Implement the 065 provider contract with a Tags++ provider that is immediately
better and works across configured roots (e.g. gvmd + gvm-libs): cached parsed
tag indexes off the serialized loop, scope/kind/line-aware resolution, ranked
candidates and a host picker, stale invalidation, and clean multi-root paths
per 075 (attempt paths, OS decides; redact secrets).

## Requirements

- Provider interface + tag provider per `SYMBOLS.md`: discover `TAGS.mjs`,
  `tags`, `TAGS` in the workspace root and every active profile root;
  load/parse bounded tag sources into a cached index (key by file identity +
  size/mtime/content hash; invalidate on stat change/watcher; off the
  serialized event loop; per-context cache; cleanup/limits). Do not re-read/
  parse the whole 8 MiB file on every query.
- Parse and use all available tag fields: `name/path/pattern/kind/line`,
  `scope`/`scopeKind`/`_type`; prefer explicit line over pattern; resolve
  target position using line then pattern search; compute accurate columns
  (scope/name boundary, avoid first substring in comments/strings where
  feasible); classic TAGS pattern and line-number forms preserved.
- Multi-root: resolve tag paths per root with root-qualified paths
  (`../gvm-libs/...` or root alias per 065). Per owner direction 075,
  configured/profile roots are default search roots, not security allow-lists:
  attempt absolute, `..`, and symlink tag targets when the OS permits and
  surface normal OS/structured errors when denied (do not reject solely for
  leaving a root). Keep token/secret redaction in errors/logs/frames and clean
  path/root display; open target in editing view/split per existing contract;
  restore/save paths conform to 065/075.
- Candidate lookup: rank duplicates by same root/local, scope/kind match,
  import/package context where inferable, declaration/definition, path
  proximity; return multiple candidates instead of silent first match; legacy
  exact fields for unambiguous results. Dotted-name heuristic preserved only
  as fallback, not the primary rule.
- Async/off-loop query with request/revision/cancel/timeout per 065; errors
  preserve legacy codes where applicable plus structured candidate/no-match/
  timeout status; no seq bump for queries; open target bumps seq per existing
  semantics.
- Host: parse additive candidates; when multiple candidates show a picker
  overlay (bounded rows: name/kind/scope/root-relative path/line/provider),
  Enter jumps, Esc/C-g cancels, script hooks for headless tests; clicking/keys
  consistent with existing overlay/list patterns; single candidate behaves like
  today; logs remain path-safe/secret-free. Agent/script request compatibility
  verified.
- Tests (`make -C logic-go test` new stage + host test script):
  TAGS.mjs scope/kind duplicates, classic TAGS line/pattern, multi-root
  gvmd+gvm-libs fixture with duplicate names and cross-root import/header
  resolution, stale tag invalidation after edit/rewrite, large tag cache/query
  perf vs current implementation, outside-root/absolute/`..`/symlink targets
  succeed when accessible and surface OS/structured errors when denied per
  075, unknown/unsupported names, role denial, token/secret non-leak, legacy
  request/response parity single-target; host picker selection/cancel/PPM and
  script steps.
- Perf evidence in report: cold index load, warm query latency, invalidation
  cost on a large tag file; ensure queries do not block editor input.

## Acceptance

- `make -C logic-go test` PASS incl. new stage; affected host
  script PASS twice + `make -C host-wayland check` once; existing
  goto-definition/oracle/contracts unchanged.
- Report branch/hash, files changed, commands/results, perf numbers, residual
  risks; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-066"`; commit with
  `Loop-item: 066`.
- Read `SYMBOLS.md` (noting 075 supersedes workspace confinement),
  `goto_definition.go`/`goto_test.go`, `dir_place.go` root handling/path policy
  per 075, and host goto-definition/overlay patterns before coding.
