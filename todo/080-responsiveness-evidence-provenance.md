# 080 — Responsiveness evidence cites an unreachable worker commit for the measured "after" source

Status: done: merged `d0634c2aa` (`RESPONSIVENESS.md` pinned to reachable commits `a75084445`/`1696985a1`/`54dfb5ca3`; provenance checks PASS)
Priority: p2
Area: logic-go responsiveness evidence / artifact provenance / docs
Verified against: main `47a2bc69d` (2026-12-22; 049 merged `54dfb5ca3`)
Touches: `logic-go/RESPONSIVENESS.md` only (plus optional tiny
provenance line/check under `logic-go/` if the worker wants to
prevent recurrence; no production source changes expected).
Conflicts: docs-only; serialize with active logic-go cards (075 currently
touches other logic-go files/docs; re-check). Do not change measured numbers or
rewrite 049 behavior/checks; do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make the committed todo 049 before/after evidence reproducible from reachable
`main` commits instead of a pre-rebase worker hash, matching the provenance
rule already applied to launcher/build-loop artifacts (056/057).

## Evidence on main `47a2bc69d`

`logic-go/RESPONSIVENESS.md` lines 11-15 currently say:

- **Before (pre-031 baseline):** commit `a75084445` (reachable from main).
- **After (current):** branch `agent/trich-todo-049-responsive-evidence-r2`,
  measurement code/source at commit `14f4d05ba` (Go sources for the later docs
  commit are identical; see final report for branch head).

`14f4d05ba` is a worker commit with parent `40a2705f39...` and is **not
reachable from `main`** (`git merge-base --is-ancestor 14f4d05ba main` exits
1; it is not an ancestor of the merged 049 commits `a634acdb4`, `763107aff`,
`1696985a1`, or `54dfb5ca3`). The doc also points to "final report for branch
head", which is not a persistent reproducible reference. The card 049
acceptance required "Committed before/after metrics table/artifact with exact
reproducible commands and commits"; a reader cannot check out the cited
"After" commit from main history and the reproduction commands use `$CUR`
without tying it to a reachable commit.

## Requirements

- Update `RESPONSIVENESS.md` to cite reachable merged `main` commit(s) for the
  measurement source and docs, e.g. identify the exact merged commit whose
  logic-go/check/Go source tree was measured (`1696985a1`, the pre-docs 049
  commit, if its measurement-relevant files match the measured `14f4d05ba`
  tree; verify with a tree/diff comparison or rebuild/re-measure if they
  differ) and the docs commit (`54dfb5ca3`) separately; remove the branch-name
  reliance and "see final report for branch head".
- Keep the reachable pre-031 baseline `a75084445` and exact reproducible
  commands; make the `After` checkout/build reference unambiguous (for
  example `AFTER=1696985a1` or the final merged commit with a note that
  `RESPONSIVENESS.md`/docs-only commits do not change the measured binary).
  Do not invent new numbers; if measured binaries differ from the cited
  reachable tree, rerun the documented probes and update the table honestly
  with the reachable commit and commands.
- Verify all commit hashes cited in `RESPONSIVENESS.md` are reachable from
  `main` (and that `git show <hash>:<path>` works for the referenced
  measurement code/check files); report the exact reachability checks. Add a
  short note that no work/home paths, tokens, or secrets appear in the doc.
- Optional: add a tiny provenance assertion/check note if appropriate with
  existing bench conventions, but keep this card docs-only unless a check is
  clearly warranted.

## Acceptance

- `RESPONSIVENESS.md` cites only reachable `main` commits for Before/After and
  docs, with exact build/measurement commands; no branch/final-report-only
  references or dangling worker hashes remain.
- `git merge-base --is-ancestor <cited-commit> main` passes for every cited
  commit; `git show <cited-after-commit>:logic-go/...` confirms the
  measured code/check files; numbers remain consistent with that tree (or are
  re-measured and reported).
- Report exact reachability/diff checks and changed lines; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-080"`; commit with
  `Loop-item: 080`; report branch, hash, files changed, and verification
  commands/results. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
