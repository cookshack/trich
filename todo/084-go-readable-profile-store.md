# 084 — Make profile/global stores readable by a Node-free Go launcher (storage decision + migration)

Status: done: merged `6a9050315` (lead-approved dependency-free versioned JSON store `trich-profile-store/v1` `profile.json`/`global.json` with Node tools + Go stdlib reader/writer `logic-go/profile_store.go`/`option_schema.go` and option-schema parity fixtures/tests; lossless idempotent migration from legacy profile.db/global.db preserving unknown tables/columns under `legacy` + `.db.bak`, lock/atomic/fsync/0700/0600/ownership/symlink/bounds/security checks; decision report `PROFILE-STORE.md` with JSON vs SQLite spikes; store/migration/concurrency/parity/focused Go tests PASS; `trich-profile-e2e-check` pre-existing agent-cli confinement failures unchanged from main; 085 Go launcher consumes the Go store)
Priority: p1
Area: profile/global persistence / Go launcher prerequisite / migration + security / startup performance
Verified against: main `43953c0c6` (2026-12-23; 033/082/088 merged; 083 merged `2734c95ec`; 084 done/merged `6a9050315`; 085 merged `fdbc7a512` (base `6a9050315`); 086 merged `148865b85`; 048 active base `148865b85`; 094 follow-up ready; logic-go is Go standard library only, CGO_ENABLED=0, GOPROXY=off)
Touches: `bin/{trich-profile.mjs,trich-profile,trich-profile-config.mjs,trich,README.md,*-check.sh}`, new Node/Go store/migration files under `bin/` or `logic-go/` as needed, focused store tests/docs. Do not edit personal `ext/init/`, live profile/global stores, `LEDGER.md`, `STATUS.md`, or `DECISIONS.md`.
Conflicts: 083 merged `2734c95ec` is baseline; 084 merged `6a9050315` profile/global JSON store + Go reader/writer is baseline for merged 085 `fdbc7a512` (Go launcher), follow-up 094 (Go global-read parent-dir parity), merged 086 `148865b85` (post-085 bench/recapture), and 090 logic-go harness conversion. 075/033/082/088 are merged; serialize later Go store edits/tests/README with queued 090 and bench/report edits with merged 086 `148865b85`/queued 093 (092 done via 086). Preserve 044/045 option layers/metadata, 050/079 global/profile safety/isolation, 029/046/056/079 launcher fast-path/freshness/token checks, and existing profile mount/window/state behavior.

## Merged progress (final `6a9050315`, 2026-12-23)

- `4326d4c78`: added `bin/trich-profile-store.mjs` (versioned JSON store + locking/atomic write/security primitives) and `bin/trich-profile-migrate.mjs` (legacy `profile.db`/`global.db` migration), and moved `bin/trich-profile.mjs` CLI off `node:sqlite`.
- `d2d99c499`/`de131690d`: profile-config JSON reads/writes with zero-write steady state; launcher diagnostics/state JSON reads.
- `3a6c7aa18`: added stdlib-only Go `logic-go/profile_store.go` + `option_schema.go`, shared `option_schema_manifest.json`/`option_schema_parity.json` fixtures, and `profile_store_test.go`/`option_schema_test.go` (parity, migration/cross-language, security/locking, benchmarks).
- `2827f289f`/`e633f69af`/`d57f84661`: added `trich-profile-store-check.sh`/`trich-option-schema-parity-check.sh`, updated profile CLI/config/init/native/e2e/mounts checks for JSON store persistence.
- `8c55e20ff`/`6a9050315`: added `bin/PROFILE-STORE.md` decision/schema/migration report, README docs (`README.md`, `bin/README.md`, `logic-go/README.md`), fine-grained Go benchmarks, and standalone migration CLI flags (`--profile`/`--profile-dir`/`--global`).

## Goal

Unblock replacing the Node launcher (085) by giving the Go launcher a
dependency-free way to read and atomically update the profile/global state that
today lives in SQLite via `node:sqlite`. Pick a storage path that stays
compatible with existing user data and security guarantees, migrate legacy
`profile.db`/`global.db` data safely, and prove Node is not required to read
launch state.

## Current state (do not redo)

- `bin/trich-profile.mjs` uses Node's built-in `node:sqlite` to
  manage:
  - per-profile `profile.db`: flat `opt(key, value)` overrides, state
    (`trich-profile-config/v1` commands/bindings/places/roots), window/zoom
    geometry, mounts-extra option, schema metadata;
  - per-user `global.db`: global opt overrides (`--global`).
  Profile dirs/files are validated for ownership/mode/symlink safety and
  opened with `--no-write`/read-only paths where documented; effective option
  precedence and `option_meta` are implemented in `trich-profile-config.mjs` +
  `trich-option-schema.mjs` (defaults < global opt < profile opt < init
  options; profile wins over global per key).
- `trich` is explicitly **Go standard library only**, built with
  `GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0` (`logic-go/Makefile`, README
  line ~3/450). There is no SQLite driver, no `go.sum` dependency tree, and
  `host-wayland` does not link SQLite. A Go launcher therefore cannot simply
  `sql.Open` the existing `.db` files without a policy/toolchain change.
- `trich-profile` / `trich-profile-config` CLI behavior, `--no-write`, global vs
  profile isolation, option schema validation, option values redaction/non-leak
  in errors (except explicit `list`), window/mount/restore state, and safe
  parent/file permissions are covered by existing checks and must remain
  intact.
- Startup context: Node launcher `cli_ready` is ~35–55 ms (the dominant
  launcher cost; quick runtime check: `node -e ''` ~47 ms median vs compiled Go
  `trich-service --help` ~5–8 ms median). Go launcher card 085 expects no Node
  process in the daily launch path; profile/global state access is a hard
  prerequisite, not a benchmark-only detail.
- Existing profile data must not be discarded or rewritten in place without a
  safe migration/back-up path. Tests must use temp XDG/profile dirs; never
  touch live `~/.config/trich/profile/*` or secrets.

## Requirements

- **Decision gate first:** write a short decision report in the branch/report
  (not `DECISIONS.md`) comparing at least:
  1. **Recommended: migrate launcher store to dependency-free versioned files**
     (e.g. `profile.json` / `global.json` or similarly documented format) with
     strict schema/version, atomic temp+fsync+rename writes, 0700 parent /
     0600 file, current-user/regular/non-symlink validation, and no external
     Go dependencies. Reads/writes must be usable from Go stdlib
     (`encoding/json`/`bufio`) and from existing Node tools during transition.
  2. Vendoring/approving a pure-Go SQLite driver: requires explicit
     lead/owner policy change to stdlib-only/GOPROXY=off, vendoring/footprint,
     security/dependency review; do not implement silently.
  3. cgo/system SQLite or C helper: changes `CGO_ENABLED=0`/build/runtime
     packaging and adds process/link dependency; likely negates Node-removal
     simplicity unless explicitly approved.
  4. Any hybrid/dual-read idea (e.g. keeping SQLite through a helper): explain
     why it does not reintroduce Node/startup costs or unsafe state drift.
  **Recommendation unless a spike disproves it:** choose the dependency-free
  versioned file store. The persisted data is tiny key/value JSON plus state/
  window geometry/global overrides with no relational queries; `node:sqlite`
  open/read measured ~1.4 ms and per-option fsync writes cost ~4–14 ms each,
  whereas parsing/serializing a few-KB JSON file in Go stdlib should be
  sub-millisecond and removes the native-module/build-policy issue. To decide
  empirically in the worktree: compare (a) a minimal Go-stdlib JSON-file
  read/write/fsync/atomic-replace/file-lock prototype (no deps) vs (b) a
  small vendored/cgo SQLite probe on the same temp fixtures: startup read/write
  latency, build/binary size/toolchain/dependency footprint, concurrency
  (launcher + host bridge/CLI writers), atomicity/crash/corruption recovery,
  permission/symlink safety, migration complexity, and portability/platform
  assumptions; report numbers and pick file store unless SQLite is approved by
  lead/owner and materially safer/faster. Lock concurrency explicitly (flock/
  lockfile or equivalent) and test concurrent writer cases for the file store.
  If the chosen option is not the recommended file store, stop and get
  lead/owner approval in the report before implementing risky policy changes.
- For the chosen path, preserve behavior/data:
  - one-time migration from existing `profile.db`/`global.db` to the new
    store (tool/command using existing `node:sqlite`/documented migration
    mechanism before Node launcher retirement; or approved equivalent) that
    preserves all option keys/values, state (`commands`/`bindings`/`places`/
    `roots`), window/zoom geometry, mounts-extra, schema metadata, and global
    overrides; detect/refuse unsafe/corrupt/legacy-busy stores safely; leave
    backup or atomic switch with explicit docs; idempotent if rerun; never
    silently drop unknown/hidden data.
  - keep `trich-profile` semantics/CLI (`opt set/get/delete/list`,
    `--string`/JSON parsing, state/window/profiles commands, `--global`,
    `--no-write`, profile name validation, error codes/messages safe/no value
    prints except `list`), option schema/default/type/range/enum validation,
    static/dynamic defaults and `option_meta` source/layers/shadowed/sensitive
    metadata, global/profile precedence and bridge persistence behavior.
  - security: preserve parent dir 0700/file 0600, regular-non-symlink,
    current-user ownership, group/other-writable refusal, no-create/read-only
    behavior, atomic no-partial-write/corruption handling, bounded keys/depth/
    nodes/strings, path/token/secret non-leak, and concurrent-reader safety
    suitable for launcher + host bridge saves.
  - update Node tools and Go-side reader/writer/storage library (or clearly
    define handoff to 085 if the Go wrapper is added there) so both can read
    the committed store format; add parity tests for schema/defaults/layers
    between `trich-option-schema.mjs` and Go (shared manifest or generated/
    checked fixture) to prevent drift. Keep 083 declarative init config
    integration intact; conversion should not rewrite profile stores unless
    explicit migration.
- Tests/measurements:
  - seed legacy SQLite temp fixtures with options/state/window/global values,
    run migration twice/with unsafe cases, and compare effective merged config
    + window/mount/state values before/after;
  - Go stdlib-only build test reads/writes a temp store with `CGO_ENABLED=0
    GOPROXY=off`, including missing/corrupt/permission/symlink/large-value
    cases; Node checks cover CLI behavior and no-write/no-create paths;
  - measure profile-state read/load times (and migration one-time cost if
    relevant) on synthetic fixtures; report startup impact to 085/086 without
    committing provisional artifacts as final provenance;
  - run `node --check` on touched JS, existing profile/config/native checks,
    focused Go tests, and sandboxed shell checks per repo conventions.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; do not touch personal
  init/profile files or secrets. Keep changes trich-only and compatible
  with merged 075 path-attempt policy (no app-level confinement assumptions).

## Acceptance

- Written decision compares storage options and records lead/owner approval
  requirement for any non-stdlib/CGO policy change; chosen path implemented
  with no new unapproved third-party dependency.
- Legacy temp SQLite fixtures migrate losslessly to the chosen Go-readable
  store (idempotent, safe failure modes) and all documented profile/global/
  window/state/option-layer semantics pass parity tests.
- A Go stdlib-only build can read/write the temp profile/global store without
  Node, and existing Node profile/config tools remain green and compatible
  through the transition (or are explicitly replaced/deprecated in a
  documented way coordinated with 085).
- Focused Node checks + Go tests pass; report branch/hash, files changed,
  storage schema/migration commands, measured read/write times, residual risks
  (data migration/versioning/concurrency), and exact commands.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-084"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-084-profile-store "$WT" main`
  (reuse/reset it if it already exists). Work only in `"$WT"`; never edit
  canonical `/home/matt/src/trich`, never merge/rebase main, never push.
- 083 is merged (`2734c95ec`): build on its declarative init/profile-config
  baseline. Coordinate Go files/test.sh with queued 090 logic-go harness
  conversion (088 merged baseline) and hand off Go launcher integration to 085. Serialize bench/report
  edits with merged 033/082/088/086 `148865b85` and queued 093 (092 done via 086).
- Commit trich-only changes with the task id in the commit message;
  report branch, hash, decision + files changed, exact tests/measurements, and
  residual risks to the lead.
