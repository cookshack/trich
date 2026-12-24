# 069 — Opt-in LSP provider behind the layered symbol resolver

Status: done 2026-12-24 — merged `ccb8c9c89` (opt-in host-authorized LSP provider behind layered resolver: lsp_config profile options symbols.lsp/providers env/command/root/allowlist/no implicit PATH/default disabled no-spawn; lsp_client bounded stdio JSON-RPC lazy spawn per-root cwd filtered env process group initialize/capabilities request ids cancel/timeout didOpen/didChange unsaved sync backoff/restart cap RSS cap idle stop graceful shutdown group kill URI mapping; lsp_provider tier-0 definition/references/workspace-symbol candidates/enrichment/ranking/provenance/075 path attempts; resolver order lsp>index>tags>fallback merge/dedupe/also_from/clean fallback on empty/unsupported/error/crash/timeout/deny; hello symbol-navigation/conditional symbol-lsp capability + host/stdio host-token authorization + lifecycle status counts; restore closeAsync manager shutdown; mock stdio fixture modes ok/empty/unsupported/hang/crash/deny + symbol-lsp-check stage 60 + lsp_test Go + lsp-real-smoke clangd optional; SYMBOLS/PROTOCOL/README/TEST-COVERAGE; lead gates: logic-go 60/60 PASS 32.8s incl stage 60 + Go tests, lsp-real-smoke PASS clangd definition 121ms; no host/bin changes so host/launcher checks N/A; perf unconfigured hello 5ms/query 8ms, lazy hello 3ms, spawn query 204ms/warm p50 4ms max 6ms, fallback empty 185ms/crash init 253ms/hang init 697ms/hang request 576ms/timeout 122ms/cancel 122ms, restart cap 3 spawns, RSS/idle stop/grandchild cleanup/agent deny/host-token allow/SIGTERM PASS; residual only clangd real-smoke scripted binaries, options existing profile map no schema change, Linux /proc RSS/POSIX process groups, no host UI status)
Priority: p2
Area: logic-go LSP provider / capability security / process lifecycle
Verified against: main `4b8eb60d3` (2026-12-23; 065/075/033/082/088 merged; 081 merged `0b73f9e89`; 089/090/091/094 merged baselines; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `logic-go/` (LSP client/provider per `SYMBOLS.md`,
process/config/options plumbing, resolver ordering, diagnostics/debug logs,
checks/`test.sh`, docs, mock LSP fixture); `bin/` option schema/
profile config/README only if new options required (serialize with 044/045/046/
048/050); `host-wayland/` only if additive provider/status display
needed (serialize with host cards).
Conflicts: **Hard deps:** 067/068 (blocked). **Hard file conflicts:** active 059 owns logic-go service/PROTOCOL/README/test.sh; active 036 host files if status added; 081 merged `0b73f9e89`; 089/090/091 merged test baselines. **Doc-only coordination:** README/bench docs. 075 profile roots are default search roots, not security allow-lists; attempt target/URI paths per OS and report normal structured errors while preserving capability/process/redaction bounds. Must not weaken default-deny LSP capability/process-spawn, secret/token rules, or startup/build budgets. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Add the optional LSP provider from D's layered resolver: when a configured,
host-authorized language server is available it supplies precise definition/
references/workspace-symbol results; otherwise resolver falls back cleanly to
the live index/tags; agent/container clients remain denied unless explicitly
authorized by 065 policy.

## Requirements

- Provider/client per `SYMBOLS.md` LSP boundary: configured/allowlisted servers
  only (profile opt/config per existing option layers; no implicit PATH
  discovery unless approved; document supported server commands for C/Go/JS/
  TS/Python), spawned lazily on a query for matching language/root, bounded
  environment/cwd/args, per-query server cwd at the requested/active root
  (owner direction 075 supersedes app-level workspace path confinement; do not
  reject target/URI paths solely for leaving profile roots — attempt via
  OS/harness and return structured errors when denied), async off serialized
  loop, request id/generation/cancel/timeout, crash/disconnect/timeout fallback
  no hang, graceful shutdown on service exit/quit, process group kill, memory/
  RSS/process caps and idle stop policy; no token/secret/env/path leakage in
  logs/responses/errors; no seq bump for queries.
- LSP message handling: initialize/capabilities, textDocument definition/
  references/workspace symbol (and versioned didOpen/didChange for unsaved
  buffer text as needed), URI/path mapping that attempts paths/symlinks/URIs
  outside profile roots per 075 (no app-level root confinement rejection;
  report structured OS/error results), bounded response parsing/result caps,
  content modified/partial results handled, deterministic mock LSP fixture
  (stdio JSON-RPC) for headless tests; real server smoke optional/documented
  with exact commands/tools present.
- Resolver integration: provider order LSP > syntactic index > tags > fallback;
  merge/dedupe/rank/provenance/confidence; when LSP returns empty/unsupported/
  error/timeout fall back without user-visible breakage; candidate picker
  already consumes provider fields; expose opt-in/disable/order config with
  defaults preserving current behavior (no server spawn when unset).
- Security tests: default-deny agent/container roles and unconfigured servers
  (no spawn), configured host-window allowed, outside-root/symlink/absolute
  path attempt behavior per 075 (normal errors when denied), no env/token/
  secret leaks, crash/timeout/cancel, cleanup no orphan processes, shutdown
  signal. Perf/startup tests: no startup impact when unconfigured/unused;
  query latency and fallback timing when server missing/crashes; report
  numbers.
- Docs/options: PROTOCOL/README/SYMBOLS updates, option schema/defaults if any,
  security/config example; host/agent observability minimal.

## Acceptance

- `make -C logic-go test` PASS incl. LSP/mock/security/perf stage;
  host check if host changed; launcher/opt checks if touched; no leftover
  processes/temp dirs; report branch/hash, files changed, commands/results,
  real-server smoke status (or blocker), metrics, residual risks; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-069"`; commit with
  `Loop-item: 069`.
- Read `SYMBOLS.md` (noting 075 supersedes workspace confinement), current
  default-deny LSP capability restrictions, `man` bounded process-group
  pattern, resolver/provider interface, and option schema/precedence docs
  before coding.
