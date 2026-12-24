# 067 — Live syntactic symbol index provider (definitions, references, workspace symbols, unsaved buffers, multi-root)

Status: done 2026-12-24 — merged `116d05b13` (pure-Go stdlib live syntactic symbol index/provider C/Go/JS/Python, deterministic lexers/scope/decl/import/reference extraction comments/strings masked, off-loop bounded build/refresh/query workers + internal semaphore + coalesced watcher task, unsaved buffer overlay shadows disk/reverts on reload, inotify fast path + full-scan fallback, skip binary/large/vendor/symlinks, multi-root include/import/module ranking gvmd+gvm-libs, ambiguous candidates never silent, references + workspace-symbol ops + existing definition/symbol-at-point/symbol-cancel/legacy goto-definition provider results, TAGS fallback for unsupported, index_revision/limits/providers/also_from provenance, owner-only hashed 0700/0600 per-context cache versioned/content-hash bounded/cleanup/never restore, 075 path-attempt policy/out-of-root overlay candidates; PROTOCOL/README/SYMBOLS/test stage 58 + symbol-index-check.mjs + fixtures languages/perf/expected-workspace-symbols; lead gates: logic-go 58/58 PASS 20.5s incl stage 58 + existing symbols-check + Go 249 tests, perf 500 files cold 29ms def/refs/ws p50 1ms max 1ms incremental 5ms warm cache 13ms rss 15.2MiB; syntax untouched no acceptance needed; worker 1000-file cold 356ms/cache 0.91MB/editing soak 554 edits/s CPU 0.88%/RSS 40.2MiB; residual best-effort parsers, TAGS fallback only/fallback tier disabled, Linux inotify fast path, same size+mtime no-event cache caveat, host UX 068/LSP 069)
Priority: p1
Area: logic-go symbol index / tree-sitter integration / watcher / cache
Verified against: main `4b8eb60d3` (2026-12-23; 065/075/033/082/088 merged; 081 merged `0b73f9e89`; 089/090/091/094 merged baselines; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `logic-go/` (new symbol index/provider files, watcher/
cache integration, service ops per 065, `PROTOCOL.md`, `README.md`, checks/
`test.sh`, fixtures); `syntax/` only if the 065-approved engine
choice requires additive symbol-query support in the pinned syntax library
(keep acceptance/SHA/build gates intact); `bin/` only if profile
option/schema for roots/index limits needs it (serialize with 044/045/046/048/
050); docs.
Conflicts: **Hard deps:** 066 (blocked). **Hard file conflicts:** active 059 owns logic-go `service.go`/`views.go`/`PROTOCOL.md`/`README.md`/`test.sh`; wait/clear or split new index/provider files; active 036 host files if host work; 081 merged `0b73f9e89`; 089/090/091 merged test baselines. **Doc-only coordination:** README/bench docs; 075 profile roots are default search roots, not security allow-lists; attempt target paths per OS while keeping secret/redaction bounds; syntax changes coordinate D22/acceptance budget; no CGO_ENABLED/process-model change without 065 approval. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Implement the live syntactic index provider from `SYMBOLS.md`: maintain a
per-context, multi-root index of definitions, references, scopes and imports,
updated incrementally on edits/saves/watcher events with unsaved-buffer
overlay, powering `definition`, `references` and `workspace-symbol` with
scope/import-aware ranking; TAGS remains fallback for unsupported languages.

## Requirements

- Engine per 065 decision: prioritize C (gvmd/gvm-libs), Go, JavaScript/
  TypeScript, Python in v1 using the approved approach (Go-native parsing or
  bounded reuse of the pinned tree-sitter syntax archive via the approved cgo/
  helper path). Report build/startup/RSS/latency impact and keep existing
  startup/rebuild budgets; no new mandatory runtime dependency. Parsing/indexing
  must stay off the serialized service loop and be bounded/cancellable.
- Index model: definitions, declarations, references, scopes/containers, kinds,
  imports/includes/requires/module paths, file/root identity, line/col/ranges;
  incremental per-file parse/update on buffer edits/save, external file watcher
  events (create/modify/delete/rename), open buffers and unsaved text overlay
  shadow disk; ignore/bound binary/large/generated/vendor skip rules per 065;
  prune deleted/unloaded entries; per owner direction 075, profile roots are
  default search roots, not security allow-lists: attempt absolute/`..`/
  symlink paths when OS permits and report normal OS/structured errors when
  denied (no app-level confinement rejection).
- Persistence/cache: bounded owner-only per-context cache keyed by content hash/
  mtime + index/provider version, secret-free, invalidation/version mismatch
  rebuild, cleanup on shutdown/stale; cold/warm index timing measured; no
  process/source content secrets in logs/persisted metadata; cache never in
  restore/state snapshots.
- Resolution: scope-aware name matching; rank candidates using same file/scope,
  imports/includes/module graph across roots (C headers between gvmd and
  gvm-libs, Go module imports, JS relative/package imports, Python imports),
  kind/definition-vs-declaration, local root vs dependency root, proximity;
  return ranked candidates with provider/confidence per contract; ambiguous
  never silently picks arbitrary first match; `references` bounded (same
  result caps/cancel/timeout rules as workspace-search); `workspace-symbol`
  bounded fuzzy/prefix search across active roots. TAGS provider fallback when
  language unsupported/no index result.
- Multi-root fixture modeled on gvmd + gvm-libs: context work root = gvmd,
  configured root = gvm-libs; jump from a gvmd function/macro/header use into
  gvm-libs definition and from gvm-libs into gvmd, duplicate symbol names in
  both roots resolve by include/import/same-root ranking, clean root-relative
  paths per 065/075, open/save/restore across roots (attempting paths per 075).
- Tests: deterministic fixtures for C/Go/JS/Python; scope/shadowing/duplicate
  names; unsaved buffer changes definition location immediately and reverts on
  disk reload; external create/modify/delete/rename updates index; references;
  workspace-symbol caps/filtering; large fixture caps/timeouts/cancel;
  outside-root/absolute/`..`/symlink path attempt behavior per 075 and token/
  secret non-leak; role denial; restart/cache warm rebuild; TAGS fallback;
  perf numbers (cold build, warm startup cache, query definition/
  references/workspace-symbol p50/max, incremental update, RSS/CPU idle and
  while editing). Host integration/UX for new ops is 068; keep existing
  `A-g d` working via provider results.

## Acceptance

- `make -C logic-go test` PASS incl. new stage; `make -C
  syntax acceptance_check.sh` if syntax changed; existing logic-go
  contracts/checks unchanged; report commands/results/metrics.
- Report branch/hash, files changed, engine choice/evidence, indexes language
  coverage and residual risks; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-067"`; commit with
  `Loop-item: 067`.
- Read `SYMBOLS.md` (noting 075 supersedes its workspace-confinement path
  policy), 066 provider interface, `syntax/README.md` and build budgets, and
  file watcher/workspace-search async patterns before coding.
