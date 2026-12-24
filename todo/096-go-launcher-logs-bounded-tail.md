# 096 — Go launcher logs tail should scan bounded chunks instead of reading the entire service log

Status: done: merged `7f37d6777` (rebased onto main; bounded reverse-chunk tail scan in commands.go + follow loop; tests cover large-log bounded allocation, line/newline/CRLF/non-UTF8 semantics, append/truncation/rotation; go test launcher PASS, trich-check ALL PASS; docs aligned)
Priority: p2
Area: launcher logs / resource bounds / Go port parity
Verified against: main `43953c0c6` (2026-12-23; 085 merged `fdbc7a512`; 083 `2734c95ec`, 084 `6a9050315`, 086 merged `148865b85`; 048 active base `148865b85`; 094/095 ready)
Touches: `logic-go/internal/launcher/{commands.go,launcher_test.go}`, `logic-go/README.md`/`bin/README.md` only for logs-tail behavior wording if needed. No Node launcher revival, no service/host/profile-store/global-read production changes.
Conflicts: **Hard deps:** none (085 `fdbc7a512` provides Go launcher baseline).
**Hard file conflicts:** `logic-go/internal/launcher/commands.go` and `launcher_test.go` overlap active 048 WIP; `launcher_test.go` also overlaps queued 095 — wait for 048/095 or split explicit file ownership before editing those files.
**Doc-only coordination:** shared `logic-go/README.md`/test.sh and `bin/README.md` wording with 048/090/094/095 — not a launch blocker once the shared source/test files are free; lead integrates shared docs. Preserve 085 service/log security checks (ownership, mode, symlink refusal, token non-leak), 083/084 store behavior, and 075 path policy. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Restore the pre-085 bounded-memory tail behavior for `trich logs` and the
initial tail printed by `logs -f`: the Go port's `readTailText` currently reads
the entire `service.log` into a single allocation even when `--lines` is small,
while the retired Node launcher scanned backward in small chunks. A large
service log should not make the launcher allocate/OOM just to print its tail.

## Current state (found reviewing merged 085 on `94f8a32f8`)

- `logic-go/internal/launcher/commands.go` `readTailText(f, size, lines)` does
  `data := make([]byte, size)` followed by `io.ReadFull(f, data)`, then scans
  that whole buffer for the last `lines` lines. It is called by both
  `writeTail` (`logs`) and `followLog` (`logs -f` initial output), so even
  `trich logs --lines 80` on a multi-hundred-MB service log attempts to
  allocate the full file size (and can crash/OOM the Go launcher).
- The retired Node implementation (`git show 6a9050315:bin/trich`
  `readTailText`) scanned backward from EOF in `8192`-byte chunks and only
  read the selected tail, with the same `lines <= 0`/empty-file/trailing-
  newline/partial-first-line semantics; `followLog` then read appended data in
  bounded `65536`-byte chunks.
- Review confirmed the Go `logs`/`logs -f` security checks and follow/append
  behavior otherwise match the existing `trich-check.sh` coverage, and
  `readTailText` output semantics for ordinary small logs look correct; the
  issue is unbounded whole-file allocation on large logs.
- `logTail` used for short service-start failure diagnostics already reads the
  file via `os.ReadFile` and did so in the prior Node launcher too; this card
  targets the user-facing `logs` tail path (`readTailText`/`followLog`), not a
  broad log-rotation redesign.

## Requirements

- Replace `readTailText` in `logic-go/internal/launcher/commands.go` with a
  bounded reverse chunk scan matching the old Node behavior/semantics:
  - do not allocate/read the whole file; scan backward from `size` in fixed
    bounded chunks (e.g. 8192 or 64 KiB) until enough line separators are
    found, then read only the selected tail range;
  - preserve exact existing output semantics for `lines <= 0`, `size <= 0`,
    a trailing newline (don't print an extra blank line), files with no
    trailing newline, a partial first line, exactly `lines` vs fewer lines,
    empty lines, and non-ASCII bytes (treat bytes like Node Buffer scan, then
    convert the selected slice to string);
  - preserve `followLog` bounded append reads/truncation/rotation handling and
    all existing log security/ownership/mode/symlink checks; do not change log
    file creation or token non-leak behavior.
- Add focused Go tests in `internal/launcher/launcher_test.go` covering:
  - large log file (e.g. multi-MB synthetic temp log) where last N lines are
    correct and peak allocation is independent of total file size where
    practical to assert (e.g. use `testing.AllocsPerRun`/`runtime.MemStats`
    cautiously or a sparse/truncated large file plus output correctness; keep
    test fast/deterministic);
  - trailing newline/no trailing newline, fewer lines than requested,
    `--lines 0`, and empty file; existing `logs` behavior tests remain green;
  - `followLog` initial tail + appended bytes still work with bounded reads.
- Update docs only if they claim whole-file vs bounded tail behavior; keep
  `trich logs --lines N`/`-f` CLI and output format unchanged.

## Acceptance

- `readTailText`/`logs`/`logs -f` never allocate or read the full service log
  for a small `--lines` tail on a large log; output matches the previous
  semantics across trailing-newline/no-newline/empty/partial-first-line/zero-
  lines cases; log security and follow/append/rotation behavior preserved.
- `CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local go test -count=1 ./...` in
  `trich` PASS (including new tail/follow tests),
  `bin/trich-check.sh` PASS where the environment is green
  (record any pre-existing stale-host doctor environment issue), and
  `sh -n bin/trich` PASS; no new dependencies, no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
- Report branch/hash, files changed, exact commands/results, large-log
  evidence (synthetic temp paths only), and residual risks to the lead.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-096"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-096-logs-tail "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Coordinate overlapping `logic-go/internal/launcher` tests/docs wording with
  merged 085 `fdbc7a512`, queued 095 launcher diagnostics, active 094 Go
  store/README, queued 090 logic-go harness, active 048 logic-go/README/test.sh overlap, and merged 086 `148865b85` bench/results docs.
  Keep this change scoped to the launcher logs tail path; do not alter profile
  store, service, host, or security policies.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact Go/launcher check commands and
  results, large-log memory/output evidence, and residual risks to the lead.
