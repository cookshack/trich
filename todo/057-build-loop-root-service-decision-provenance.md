# 057 — Todo 032 root-service build-loop decision/evidence and clean build-loop artifact provenance

Status: done: merged `92c7ad5fb` (build-loop anchor/root timing evidence + explicit D12 deferral decision, `check-build-provenance.mjs`, regenerated build-loop artifacts pinned to clean reachable `d7346ba32`, bench docs; root split deferred by lead)
Priority: p2
Area: logic-go package split / build-loop D12 anchor decision / benchmark artifact provenance
Verified against: main `92c7ad5fb` (2026-12-22; merged 057; includes 043/056 and 418d18ff6 auto-lock)
Touches: `logic-go/` (only if continuing the root-package split),
`bench/{build-loop.mjs,README.md,PROPOSED-BUDGETS.md,results/*}`,
`bench/check-launcher-provenance.mjs` (or a sibling provenance
check for build-loop artifacts), `todo/` docs admin only if
needed; `bin/*` only if recursive build-key/freshness behavior
needs adjustment.
Conflicts: done; 043 and 057 are merged. Bench docs/results, build-loop
artifacts, and `check-build-provenance.mjs` are on main and merged 082 built on
them; preserve 057's anchor/root reporting, reachable-commit pins, and
418d18ff6's shared heavy lock. Logic-go root split remains deferred; any future
split serializes with active/queued logic-go cards. Do not redo 032's
adapter/model extraction or 056's launcher provenance work. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Close the todo 032 review gaps: (a) the default D12 build-loop anchor was moved
from the root service package (`views.go`) to the newly isolated adapter package
while the root package was left largely unsplit and no measured post-split
root-package number/explicit decision is recorded; (b) the committed
`bench/results/build-loop-032.json` has dirty/non-reachable commit provenance
and an absolute Go toolchain path.

## Current state (found reviewing todo 032 on `26ebd939d`)

- Todo 032 split `logic-go` only into root package `logic` + thin
  `cmd/trich-service` + `internal/ocmodel` + `internal/opencodehttp`; the large
  root service package still contains the major files (`view_ops.go`, `dir.go`,
  `core.go`, `restore.go`, `views.go`, `service.go`, etc.). The card status
  says "root service package split deferred".
- `bench/build-loop.mjs` changed its default `--go-source` from `views.go` to
  `internal/opencodehttp/opencode_http.go`; `bench/README.md` says the adapter
  anchor passes (~0.8 s wall / ~1.6 s CPU) while `--go-source views.go` is
  "expected to exceed the 2 s/4 s gate" without a measured post-split number,
  explicit lead/owner decision record, or updated D12 scope wording. Card 032
  required either a real representative core-service fix or an explicit
  blocked/decision report with measured numbers before waiving; avoid a silent
  anchor move that makes the default gate stop measuring core service edits.
- `bench/results/build-loop-032.json` records
  `meta.commit = aaf2de53e72bff1f995afb810b7c08a48989d97a` with
  `meta.gitStatus = "dirty"`; that commit is not reachable from `main`, and
  `commands.go_build` embeds the absolute path
  `/home/matt/tools/m2/go/bin/go`. This repeats the artifact provenance/path
  leak fixed for launcher artifacts in 046/056 (056's provenance validator only
  checks launcher results).
- Split behavior checks looked good: `go test ./...` PASS (root,
  `internal/opencodehttp`), `make build` produces `build_key=... protocol=1
  warm_pool_protocol=1`, and `trich-build-check.sh` ALL PASS on this tree.

## Requirements

- Measure and record the post-split incremental rebuild for a representative
  root service source (`--go-source views.go`, and optionally one other core
  file) with the same build-loop command/env/GOCACHE method and host context,
  reporting wall/CPU/RSS medians and comparing to the adapter anchor. Do not
  fabricate or reuse pre-split numbers.
- Resolve the D12 scope honestly: either continue the package split so a
  representative root/core service edit meets the D12 ≤2s wall / ≤4s CPU gate,
  or obtain/document an explicit lead/owner decision that the default Go anchor
  is the package-isolated HTTP adapter while root-package splitting is deferred,
  with measured root numbers and rationale recorded in bench docs. Ensure the
  default/reporting cannot silently move the anchor again (e.g. report both
  anchor and root-package timings in build-loop output/meta or require explicit
  documented anchor selection). Keep D12 gate values unchanged unless the lead
  explicitly decides otherwise.
- Regenerate/sanitize the committed build-loop result artifact (replace or
  update `bench/results/build-loop-032.json` / coordinate with 043's
  `build-loop-current.json`) from a clean merged commit reachable from `main`,
  with no dirty status, no absolute toolchain/worktree paths, and no
  secrets/typed fixture text. Extend provenance validation (e.g.
  `check-launcher-provenance.mjs` or a sibling `check-build-provenance.mjs`)
  to assert reachable clean commit, path-free commands/results, gates/pass,
  and matching measured code; wire it into docs/checks as appropriate.
- Preserve all 032 split behavior/build-key recursion/freshness and 056
  launcher provenance; no behavior/canonical changes beyond any further
  package extraction. Update README/bench docs to match exact numbers/commands.

## Acceptance

- Recorded post-split root-service (`views.go`) and adapter incremental
  timings, plus either a core-package split that passes D12 or an explicit
  documented lead/owner deferral decision with evidence; docs and
  `bench/build-loop.mjs` output agree and do not silently weaken D12.
- Committed build-loop artifact(s) record a clean commit reachable from `main`,
  contain no absolute paths/tokens, and pass the new/extended provenance check;
  `node bench/build-loop.mjs --json <tmp>` passes with honest
  anchor/root reporting and no leftover temp dirs.
- `go test ./...` PASS; `make -C logic-go test` / `test.sh` ALL PASS
  (report stage count, or affected stages + note if full suite already unchanged
  by docs/artifact-only change); `trich-build-check.sh` PASS; canonical/legacy
  parity and no token/path leak preserved.
- Report branch/hash, files changed, exact commands/measurements, decision
  record, residual risks; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-057"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-057-build-loop-evidence "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, tests/measurements, decision, and residual risks to the
  lead.
