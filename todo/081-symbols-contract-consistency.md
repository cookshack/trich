# 081 — Todo 065 `SYMBOLS.md` contract consistency fixes

Status: done: merged `0b73f9e89` on main (worker branch `08cadbd3f` has the same `logic-go/SYMBOLS.md` blob; supersedes earlier `43953c0c6`; 066-069 now unblocked on final 081; 075/033/082/088/083/084/085/086/089/090/091/092/093/094 merged; docs-only)
Priority: p1
Area: contract / symbol navigation / candidate ranking / multi-root scenarios
Verified against: main `4b8eb60d3` (2026-12-23; 081 merged `0b73f9e89`; 065/075/033/082/088/083/084/085/086/089/090/091/092/093/094 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `logic-go/SYMBOLS.md` only (normative docs contract); no
source/check changes.
Conflicts: **Hard deps:** none (075 is merged; its `SYMBOLS.md` path-policy updates are baseline). **Hard file conflicts:** none — touches `logic-go/SYMBOLS.md` only and is parallel-safe with active/queued cards. **Doc-only coordination:** 066-069 proceed against final merged 081 `0b73f9e89`; preserve 075 direction (profile roots are default search roots, not security allow-lists) and approved D27/LSP/security boundaries. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md` or other todo cards.

## Goal

Resolve the concrete ambiguities/drafting contradictions found when reviewing
merged 065 (`bc21e1fec`) so 066-069 implement one unambiguous symbol contract
before code hardens, while leaving 075's path-policy updates intact.

## Problems found on main `b0eecbfab`

1. **`content_revision` stale rule is contradictory (§1.2 vs §1.3).**
   §1.2 says if supplied and not equal to the target editable buffer's current
   `content_revision` at accept, the query returns
   `ok:true,status:"stale",stale:true,revision:<current>` with no provider
   invocation/open/seq. §1.3 then says "A request with `content_revision`
   equal to a later buffer revision than the captured snapshot is `stale` as
   in §1.2" — a later revision cannot equal an accept-time value, and §1.3
   also says queries capture the accept-time snapshot and never read later
   edits. State one exact rule: accept-time equality check (mismatch => stale
   no-op) and, when equal, the query uses the captured snapshot and later edits
   do not make that job stale or change its result; remove the nonsensical
   "later buffer revision than the captured snapshot" sentence. Define what
   `revision` is in a stale response vs a normal response.

2. **gvmd+gvm-libs scenario 3 contains a wrong path plus inline self-question
   (§4.4 item 3).** It says to resolve the cross-root include to
   `../gvmd/include/gvmd/callback.h` and definition `../gvmd/src/callback.c`,
   then parenthetically asks whether that is the path from the gvm-libs origin
   and corrects that when `--work` is gvmd the paths normalize to
   `include/gvmd/callback.h`/`src/callback.c` under `root-0`. Replace with an
   unambiguous per-work-root table/statement for both variants (work root
   `gvmd` vs work root `gvm-libs`) for include path, definition candidate
   `path`/`root_id`/`root_path`, and expected open/save/restore path, matching
   §2.1/§4.2 safe-path rules and 075's path policy. Ensure item 1/2 path
   examples use the same convention.

3. **Remaining drafting question marks / conflicting asides.**
   - §2.1 `signature`: "(optional safe short signature without comments/string
     literals? Omit in v1 to avoid content leaks; ...)" -> declare definitively
     that `signature` is omitted/not emitted in v1 (no `signature` field) and
     keep the no-source/body/comments rule.
   - §3.5 ranking item 6: "(all `reference` unless `include_declaration`;
     declarations/definitions sort after references at equal other keys as
     their role rank is lower? Keep exact rule: ...)" -> remove the question
     and state the exact role-rank values for `references` with/without
     `include_declaration` (`references` rank `1`, declarations/definitions
     `0` when included so references come first; definitions/symbol-at-point
     retain `definition 2 > declaration 1 > reference 0`).
   - Scan the whole document for other unresolved `?`/drafting asides or
     contradictory duplicate rules and resolve them declaratively.

4. **Legacy `goto-definition` query-id/counter semantics are ambiguous
   (§1.3/§1.5).** §1.3 says `query_id` `symbol-<N>` increments for "all four
   query ops" (symbol-at-point/definition/references/workspace-symbol) while
   §1.5 says legacy `goto-definition` is an adapter over the same resolver and
   lists additive `query_id` in its response. State explicitly whether a
   `goto-definition` call consumes a `symbol-<N>` id from the shared counter
   and returns additive `query_id` (or reuses the underlying `definition`
   query id), and whether cancelled/failed legacy calls consume ids the same
   way; make the counter wording cover the authoritative list of ops.

5. **Minor cross-reference check.** Verify the named host test scripts in
   §9.1 (`124-symbol-definition-picker.sh`,
   `125-symbol-workspace-references.sh`) are still free against
   `host-wayland/tests/` and active host cards at implementation time (123 is
   used by merged 045, 126-128 by merged 054; 124/125 were free at review) and
   add the same verify-before-hardcode note used by 071/060. Confirm all
   fixture/check paths named in §9 exist or are clearly marked created by
   066-070, and that no path-policy text conflicts with 075.

## Acceptance

- `logic-go/SYMBOLS.md` updated in one docs-only commit on a task
  branch after 075 merged (`2241296d3`); all items above resolved explicitly
  with no unresolved `?`/TBD drafting asides, no new contradictions, and the
  approved D27 direction/security boundary intact.
- Report exact `content_revision` rule, scenario-3 path matrix, ranking role
  rule, legacy `goto-definition` query_id behavior, and host test numbering
  verification.
- No source, check, `LEDGER.md`, `STATUS.md`, or `DECISIONS.md` edits; do not
  revert or conflict with 075's path-policy changes in `SYMBOLS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-081"`; commit with
  `Loop-item: 081`; report branch, hash, exact changed sections, and 075
  coordination. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
