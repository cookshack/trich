# 065 — Symbol navigation: layered provider contract, multi-root workspace, and decision

Status: done: merged `bc21e1fec` (`SYMBOLS.md` contract landed; D27 recorded; 066–070 unblocked)
Priority: p1
Area: symbol navigation contract / multi-root workspace / decisions
Verified against: main `40acfd5d2` (2026-12-22)
Touches: `logic-go/SYMBOLS.md` (new normative draft) and
`logic-go/README.md` link; report-only proposed `DECISIONS.md`
text. No source changes.
Conflicts: docs-only; coordinate wording with `logic-go/PROTOCOL.md` and the
existing `goto-definition` contract so 066-069 can implement additively. Do not
edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; lead/owner records the decision.

## Goal

Ratify the symbol-navigation design before code: one layered resolver contract
(LSP > live syntactic index > TAGS/tags import > bounded search fallback), one
multi-root workspace model that lets a context in `~/fresh/main/gvmd` jump to
symbols in `~/fresh/main/gvm-libs` (and back), async/off-loop queries, candidate
UX, caching, and security/latency constraints.

## Current state (verified `40acfd5d2`)

- `logic-go/goto_definition.go` implements Trich-compatible `goto-definition`:
  `[._a-zA-Z0-9]` word at point, workspace-confined root `TAGS.mjs` (JSON
  objects per line inside `export let tags = [`), classic `tags`, then `TAGS`;
  reads/parses/linearly scans up to 8 MiB on every request inside the service
  loop; ignores `scope`/`scopeKind`/`_type`; dotted-name heuristic; first tag
  match wins; resolves target by reading source (4 MiB) using line if present
  else first pattern match; column guessed from first word occurrence. Host
  `A-g d` in `host_commands.c`/`host_input.c`; errors `no_tags`/`missing_tag`/
  `tag_*`/`not_editable`; workspace confinement/symlink checks/no absolute path
  logs must be preserved.
- Profile `roots` already exist (`profile_config.go`, `dir_place.go`, restore
  path rules) and permit configured workspace/dependency roots beyond `--work`
  for Dir/file access with confinement; no symbol/index/tag loading across
  roots exists today.
- `syntax/` is a C tree-sitter library (Go/C/JS/Python/JSON/SQL/HTML/XML/Make/
  CMake, host-side; `logic-go` builds `CGO_ENABLED=0`) and `workspace-search`
  is an existing bounded async op. No LSP provider exists (LSP is default-deny
  in the current service capability model).

## Required contract content (`logic-go/SYMBOLS.md`)

1. **Operations and envelope**: read/query ops (`symbol-at-point`,
   `definition`, `references`, `workspace-symbol`, cancel) with additive
   response fields, plus how existing `goto-definition` maps to `definition`
   and stays backward compatible for single-target callers and scripts. Async
   request/revision/cancel semantics off the serialized loop; no seq bump for
   pure queries; `definition`/open behavior and `seq` behavior defined. Role/
   capability gating (match current edit-role convention; host window + agent
   clients per roles), audit source/actor, no query/secret content in logs.
2. **Candidate model and UX contract**: candidate fields (id, name, kind,
   declaration vs definition, scope, root id, safe relative path, line/col,
   provider, confidence, rank); multiple candidates returned ranked instead of
   silent first-match; host picker/activation/cancel behavior; preserving exact
   legacy response fields (`word/path/line/col/tag/point/view`) for
   unambiguous results. Column accuracy rules (consume tag scope/kind/line/col
   when present; otherwise computed from parsed/scope-aware result, not just
   first substring).
3. **Layered resolver/provider model**: provider order LSP > live syntactic
   index > TAGS/tags import > bounded textual/heuristic fallback; merge/dedupe/
   ranking rules; provenance and confidence; fallback conditions (unsupported
   language, missing index, LSP unavailable/crash/timeout, no results);
   deterministic fixtures/mock providers for tests; no runtime dependency
   required for basic navigation.
4. **Multi-root workspace model**:
   - Reuse/extend profile `roots` (configured per profile, safe normalized
     directories) as the workspace roots for symbol indexing, tag loading,
     imports/includes, confinement, restore and buffers. A context rooted at
     `~/fresh/main/gvmd` with root `~/fresh/main/gvm-libs` (or `~/fresh/main`)
     must index both and jump gvmd -> gvm-libs and gvm-libs -> gvmd.
   - Define root identity/aliases, path representation in responses/views/
     restore/logs (work-root-relative where applicable, `../gvm-libs/...` or
     root-qualified safe paths; no absolute-path leaks), root precedence
     (same-root/local before dependency root; imports/includes resolve across
     roots), and edit/save/restore behavior for files in dependency roots
     (existing roots confinement semantics; no escape/symlink escape; symlinked
     roots rejected per profile-config rules).
   - Tags/index discovery per root (root-level `TAGS.mjs`/`tags`/`TAGS`, plus
     package/build config where relevant); what happens with duplicate names
     across roots; a gvmd->gvm-libs duplicate-symbol fixture scenario.
5. **Index/provider lifecycle and cache**: per-context lazy index, incremental
   updates on save/edit/watcher, unsaved buffer overlay, bounded memory/file
   limits, deletion/rename handling, persisted cache format keyed by content
   hash/mtime (bounded, owner-only, secret-free, outside restore/state; cache
   invalidation/version key), no startup/build-budget regression when unused;
   shutdown/cleanup.
6. **Engine feasibility decision**: `syntax/` tree-sitter is C host-side while
   `logic-go` is `CGO_ENABLED=0`. Specify the acceptable options for the live
   index (pure-Go parser per language, bounded C helper linked/loaded via cgo or
   helper process reusing the pinned syntax archive, etc.), with constraints:
   preserve startup/latency/build budgets and deterministic tests, or require
   explicit lead/owner approval before changing `CGO_ENABLED`/process model.
   Language scope for v1: prioritize C (gvmd/gvm-libs) plus Go/JS/Python;
   TAGS fallback covers the rest.
7. **LSP boundary**: host-authorized only, configured/allowlisted servers
   (profile opt/config), default-deny for agent/container clients, bounded
   env/cwd/confinement to active roots, lazy spawn, timeouts/crash fallback,
   no secrets/logs; contract is provider-neutral so LSP can land later without
   changing host/agent ops.
8. **Omnisearch handoff**: document a stable query surface/provider API and
   fixture so a later omnisearch card can consume workspace symbols alongside
   files/commands/sessions without reopening this contract (do not build
   omnisearch UI here).
9. **Acceptance scenarios**: gvmd+gvm-libs multi-root fixture with duplicate
   symbol names/imports; ambiguous candidates picker; stale TAGS->live index
   update; unsaved-buffer definition; refs/workspace-symbol; LSP unavailable/
   timeout fallback; security/escape/no-secret/role-denial tests; perf budgets/
   measured numbers; deterministic trace/check names.

Include proposed `DECISIONS.md`/`STATUS.md` wording in the report for the lead.

## Acceptance

- `logic-go/SYMBOLS.md` committed, reviewed against this brief,
  no ambiguous TBDs left for 066-069; multi-root gvmd/gvm-libs scenario and
  provider ordering/candidate UX/engine feasibility are explicit.
- Proposed decision text reported; no source edits; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Docs-only. Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-065"`; commit with
  `Loop-item: 065`.
- Read current `goto_definition.go`, `PROTOCOL.md` goto-definition section,
  profile `roots`/`dir_place.go`/restore confinement, `syntax/README.md`, and
  `workspace_search.go` before drafting.
