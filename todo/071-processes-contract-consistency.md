# 071 — Todo 058 `PROCESSES.md` contract consistency fixes

Status: done: merged `64bdd6154` (restore key/schema, top current/split matrix, runner >125, read-only/undo/save-all, hello metadata, payload invariants resolved)
Priority: p1
Area: contract / processes surface / restore schema / host test numbering
Verified against: main `e0fc26818` (2026-12-22)
Touches: `logic-go/PROCESSES.md` only (normative docs contract);
optionally a wording-only link update in `logic-go/README.md`. No
host/logic-go source or check changes.
Conflicts: docs-only; coordinate wording with any active 059/060 worker; do not
edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md` and do not change the approved D26
direction or the security/visibility boundary. Do not edit other todo cards.

## Goal

Resolve the concrete ambiguities/inconsistencies found when reviewing the
merged 058 contract (`b22d07f52`) so Stage 1/2 workers (059/060) have one
unambiguous schema and behavior to implement and test.

## Problems found on main `e0fc26818`

1. **Restore JSON key/schema conflict (§7).** The example nests a
   `"processes": {"sort": {...}, "filter": ..., "cursor": 2,
   "selected_id": "1001:500"}` object on a restore view, while the bullet
   immediately below calls it "the additive `restoreProcesses` object".
   Existing restore views use `"listing"` for listing state
   (`restoreView.Listing` with `json:"listing,omitempty"`). A 059 worker cannot
   tell whether the restore JSON key is `processes` or `restoreProcesses`.
   Pick one explicit JSON key (matching existing `listing`/SurfaceView naming,
   i.e. `"processes"`, unless there is a strong reason otherwise), keep any
   internal Go type name clearly separate, and state the exact nested field
   names/types/defaults/`omitempty`/size limits and validation rejection
   behavior in one place.

2. **`top open_in:"split"` duplicate-view semantics (§2.1).** The `top` row
   first says split places the processes view as "the sole/active tab of the
   new focused pane; an existing occurrence in the source pane remains", then
   ends "If already present: focus/activate its occurrence in the active pane
   (append/select tab) or in the requested split." That conflicts with the
   established `open-file`/`open-dir` split contract in `PROTOCOL.md` (split
   always splits the active pane and places the view as sole tab of the new
   focused pane; source tabs stay untouched; one view ID may appear in both
   panes). State the exact behavior matrix for view absent/present ×
   `open_in:"current"`/`"split"`, including `created` values, whether a
   repeated `top` with `open_in:"split"` creates another pane occurrence or
   focuses an existing one, and clarify "singleton per context" means one view
   record (multiple pane occurrences allowed), not one occurrence.

3. **Host test runner number collision (§8 scenario 4).** The contract names
   `host-wayland/tests/123-top-processes.sh` as the "next free
   number", but active todo 045 owns `123-option-scope.sh` and 054 already
   shifted its new runner wrappers above 125 to avoid it (see 045/054 status
   lines). Update the scenario to require the next free number above 125,
   verified against the runner list and active host worktrees at implementation
   time (e.g. `126-top-processes.sh`), while keeping the requirement to
   register it in the host feature runner. Coordinate with 060's "next free
   number" wording.

4. **Read-only rejection wording (§2.1).** The 058 brief required edit/undo/
   save/mutation attempts on a `processes` view to be rejected as
   `read_only_view`. The ops row says `apply` text/key/command/search/editor
   events and `save`/`save-as`/`revert-buffer` return `read_only_view`, but the
   same cell then says "Undo/redo/save-all simply have no editable buffer for
   this view; `save-all` skips it." Make explicit that undo/redo arriving
   through `apply` key/command events returns `read_only_view` with no
   state/seq change, while `save-all` skips non-editable views (no buffer to
   save), so there is no apparent exception to the rejection rule.

5. **Contract consistency cleanup.**
   - Remove the leftover inline question in the `processes` ops row:
     "non-processes view -> `processes_required` or `unsupported_view_kind`?
     use `processes_required`" — state the single chosen error code and shape
     without the unresolved question mark.
   - State the additive `hello` metadata change explicitly: `surface_kinds`
     includes `processes` and which capability/feature list entries change
     (granted `processes` in `negotiated_capabilities`; existing
     `denied_capabilities` semantics unchanged) so 059 updates `hello` rather
     than discovering it late.
   - Fix the §1.3 payload example invariants: `line_count: 3` / `row_count: 3`
     with only two entries shown in `rows` is ambiguous for tests; either show
     all three rows or mark the example as abridged and state the exact
     invariants (`len(rows) == min(row_count - row_start, window caps)` etc.).
   - Re-read the contract for any other contradictory duplicate rules (e.g.
     `processes_required`/`close-buffer`/`view-scroll` codes, restore
     `selected_id` vs `cursor` reconciliation) and make the single normative
     rule explicit.

## Acceptance

- `logic-go/PROCESSES.md` updated in one docs-only commit on a
  task branch; all items above resolved explicitly with no new contradictions
  and no change to D26's approved direction/security boundary.
- Report the exact restore JSON key/type chosen, the `top` current/split
  behavior matrix, the chosen runner-number convention, the undo/redo/
  save-all wording, and the `hello` additive fields.
- No source, check, README (other than optional link wording), `LEDGER.md`,
  `STATUS.md`, or `DECISIONS.md` edits.

## Worker instructions

- Create your own worktree from current `main` as usual:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-071"`; commit with
  `Loop-item: 071`; report branch, hash, and exact changed sections.
