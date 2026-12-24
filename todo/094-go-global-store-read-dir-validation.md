# 094 — Go profile-store global reader must enforce the same unsafe-directory/symlink checks as Node

Status: done: merged `391eee083` (`ReadGlobalStore` validates global parent dir: 0755/0777/symlink/non-dir/wrong owner, missing dir absent, bounds:null parity; Go tests + `trich-profile-store-check.sh` ALL PASS; 084/085/086/092/081 merged)
Priority: p1
Area: profile/global store / Go/Node security parity / Go launcher prerequisite
Verified against: main `43953c0c6` (2026-12-23; 084 merged `6a9050315`, 083 `2734c95ec`, 088 `de22e2685`, 033 `2656c26d3` + `fe4096282`, 082 `b6de3f95b`, 075 `2241296d3`, 085 `fdbc7a512`, 086 `148865b85`, 081 `43953c0c6`; 048 active WIP `3ada77847`; 094 active base `43953c0c6`)
Touches: `logic-go/{profile_store.go,profile_store_test.go,README.md}` and, if a behavior/check expectation needs updating, `bin/{PROFILE-STORE.md,README.md,trich-profile-store-check.sh}`; `logic-go/option_schema.go`/fixtures only if parity checks require it. No Node CLI behavior changes, no launcher wrapper changes beyond building on merged 085 `fdbc7a512`, no new dependencies.
Conflicts: **Hard deps:** none (084/085 merged; Go launcher consumes the Go store).
**Hard file conflicts:** `logic-go/profile_store.go`/`profile_store_test.go`/option-schema fixtures only against a card editing those same files (none active now; 090 only if it touches Go tests/fixtures — coordinate ownership). Active 048 does not edit profile_store files; it overlaps only `logic-go/README.md`/test.sh/bin wrapper wording.
**Doc-only coordination:** shared `logic-go/README.md`/test.sh and `bin/README.md` wording with active 048 and queued 090/095/096 — not a launch blocker; lead integrates shared docs. Preserve 083 declarative init integration, 084 schema/lock/migration format and Node behavior, 044/045 layers, 050/079 safety, 418d lock. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Restore Node/Go security parity for the versioned profile/global store: the
Go stdlib reader used by the upcoming Node-free launcher must reject an
unsafe or symlinked global store parent directory with the same strict
`0700`/non-symlink/current-user-owned rules as the Node reader, rather than
accepting `global.json` from a loose or symlinked directory.

## Current state (found reviewing merged 084 on `4a52aabf5`)

- Node `trich-profile.mjs` `inspectGlobalPath`/`readGlobalState` validates the
  global store directory (`validateGlobalEntry(dirStat, ..., true)`) before
  reading `global.json`, requiring non-symlink directory, current-user
  ownership, and no group/other permission bits (expected `0700`); it returns
  `global_store_invalid`/unsafe on a `0755`/`0777`/symlinked parent. Review
  confirmed a temp `global.json` under a `0755` `$XDG_CONFIG_HOME/trich`
  is refused by `trich-profile --global opt get/list` with
  `global_store_invalid`.
- Go `profile_store.go` `ReadGlobalStore(path)` calls
  `readStoreDocumentGo(path, "global", "")` directly and only validates the
  file mode/ownership/symlink; it never validates `filepath.Dir(path)` for
  scope `global`. A `global.json` in a `0755` or symlinked `trich`
  directory is accepted by Go (and 085 will call this reader in the daily
  launcher), violating the documented parent `0700`/symlink/ownership
  requirement and Node parity.
- The Go test `TestProfileStoreSafetyAndBounds` currently codifies the
  mismatch: after chmodding the global directory to `0755` it asserts
  `ReadGlobalStore(globalPath)` succeeds (comment "Directory mode only
  validated by ensure/read helper below"). `EnsureGlobalStore` does
  validate/tighten the directory, so write paths differ from the read path.
- Also note a smaller strict-validation drift if touched: Node's
  `validateWindowState` rejects `"bounds": null` in a stored window while Go
  `parseStoreWindowRawGo` treats it as absent; align/document if practical.
- Review reruns on merged 084 otherwise passed: `trich-profile-store-check.sh`
  ALL PASS (schema/zero-write/bounds/security/lock, concurrent writers,
  lossless idempotent migration + safe failures, Node<->Go roundtrip, Go
  stdlib-only tests), `trich-option-schema-parity-check.sh` PASS, focused Go
  tests PASS (`go test -count=1 -run 'TestProfileStore|TestGlobalStore|TestOptionSchema|TestValidateOptionValue' .`), and `trich-profile-check.sh`,
  `trich-profile-config-check.sh`, `trich-init-check.sh`,
  `trich-init-declarative-check.sh`, `trich-profile-mounts-check.sh` PASS.
  Migration safety/idempotency/backup/extra-table preservation looked sound.

## Requirements

- In `logic-go/profile_store.go` `ReadGlobalStore` (and any shared read
  helper it uses), validate the global parent directory exactly like Node
  (`validateStoreDirGo`/strict global rules: must be a regular directory,
  non-symlink, current-user owned, mode with no group/other bits `0700`
  expected; missing directory means absent store -> `nil, nil`, present
  unsafe/symlink/non-owned/loose directory returns a generic unsafe/locked
  error without leaking values). Do not silently tighten permissions in a
  read path; reads stay no-create/no-write. Keep `EnsureGlobalStore` /
  `SaveGlobalStoreDoc` write-path behavior (validate/tighten/atomic write)
  and profile-scope directory semantics unchanged (profile only refuses
  `022` writable as before).
- Ensure legacy `global.db` detection still works and does not bypass the
  directory validation (unsafe global dir with/without legacy DB must fail
  safely/no-create; absent dir returns absent; valid `0700` dir still reads
  valid `global.json` and reports legacy migration when only `global.db`
  exists).
- Update `logic-go/profile_store_test.go`: change the `0755` expectation to
  an error, then chmod `0700` and assert valid read; add cases for a `0777`
  global directory and a symlinked global directory with a valid `0600`
  `global.json` inside the target, asserting no read/write/modification and
  matching Node refusal; cover missing global dir -> nil/absent. Add/keep
  cross-language/check coverage (e.g. a `trich-profile-store-check.sh` case or
  Go test invoked by it) so regressions are caught without Node.
- If practical within the same small fix, align strict validation parity for
  other document fields discovered while testing (e.g. Go accepting
  `window.bounds:null` while Node rejects it), or document why the Go
  representation intentionally differs; add a parity assertion if fixed.
- Update docs (`logic-go/README.md`, `PROFILE-STORE.md`/`bin/README.md` only
  as needed). Planner synced stale active-084 queue/conflict wording after
  085 activation; workers do not edit `todo/`.

## Acceptance

- Go `ReadGlobalStore` rejects `0755`/`0777`/symlinked/unsafe-owner global
  store parent directories and does not read/modify the store; it accepts a
  proper `0700` dir with `0600` owned `global.json`; missing dir returns
  absent; legacy DB handling still refuses with migration hint. Behavior and
  error-safety match Node `global_store_invalid` semantics (generic errors,
  no value/path leaks).
- `CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local go test -count=1 -run
  'TestProfileStore|TestGlobalStore|TestOptionSchema|TestValidateOptionValue' .`
  PASS (plus any new dir-validation tests), `trich-profile-store-check.sh`
  ALL PASS, `trich-option-schema-parity-check.sh` PASS, and existing Node
  profile/config/init checks remain green; no new dependencies; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
- Report branch/hash, files changed, exact commands/results, Node/Go
  behavior parity evidence, and any remaining drift/residual risks to the lead.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-094"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-094-global-read-parity "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- Coordinate overlapping `logic-go/profile_store.go`/tests/README and any
  bin/store/README docs with merged 085 `fdbc7a512` baseline/086 `148865b85` bench
  docs and active 048 container/bin/README wording; coordinate shared
  `logic-go/README.md`/test.sh edits with queued 090 and active 048.
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, files changed, exact Go/Node commands/results, parity
  cases, and residual risks to the lead.
