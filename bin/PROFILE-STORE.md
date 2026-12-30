# Native profile/global store decision + migration (todo 084)

Status: implemented on branch `agent/trich-todo-084-profile-store`; lead
decision approved the recommended dependency-free versioned file store
(stdlib-only Go, no vendored/cgo SQLite, no new third-party dependencies).
This file is the branch decision report (not `DECISIONS.md`).

## Decision

Use two small versioned JSON documents (`trich-profile-store/v1`):

- per-profile: `<profile-dir>/profile.json`
  (`schema`, `scope=profile`, `profile`, `meta`, `opt`, `state`, `window`,
  optional `legacy`)
- per-user global: `${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json`
  (`schema`, `scope=global`, `meta`, `opt`, optional `legacy`)

Both Node tools (`trich-profile-store.mjs`) and the Go stdlib-only library
(`logic-go/profile_store.go`) read/write this exact format. No Node process or
`node:sqlite` is needed by the Go side to read launch state (window/zoom,
mounts-extra, persisted options/state) or to save profile/global option
changes.

### Option comparison

| Option | Read/write cost (synthetic 200-option fixture) | Build / dependency footprint | Concurrency / crash safety | Security | Migration / portability |
| --- | --- | --- | --- | --- | --- |
| **Chosen: dependency-free versioned JSON files** | Node JSON read median **0.684 ms**; Go stdlib read benchmark **0.68–1.37 ms** (200 opts + state + window); Node atomic write **4.68 ms**; Go atomic write **8.3–11.4 ms** (lock+read+fsync+rename+dir fsync); one-time migration **19.2 ms** | **No new deps**; `CGO_ENABLED=0`, `GOPROXY=off`, `GOTOOLCHAIN=local`; existing Go service build unchanged; new code `encoding/json`, `syscall` | Explicit cross-process lock file (`profile.json.lock`, `O_CREAT|O_EXCL` + pid staleness), temp+fsync+rename+dir fsync; validated concurrent writer test (24 writes, no lost updates); atomic readers never see partial JSON | Owned/non-symlink/regular checks, profile dir/file `022` refusal, global `0700`/`0600` strictness, bounded keys/depth/nodes/strings (4 MiB doc, 256-byte key, depth 32, 100k nodes, 1 MiB string), no value echo in errors | Explicit lossless migration from legacy SQLite (`trich-profile migrate`); backup `*.db.bak`; unknown tables/columns preserved under `legacy` |
| Vendored pure-Go SQLite driver | Read ~0.4–0.7 ms class in Node probe; pure-Go driver adds its own page/locking work; not spiked because it requires a policy change | **Requires lead/owner approval** to relax stdlib-only/`GOPROXY=off`; vendored module tree, `go.sum`, dependency/security review, larger binary, license tracking | SQLite WAL/journal + busy handling well understood but adds lock/sidecar states and binary size | SQLite file permissions still need the same ownership/symlink checks; larger parser/driver attack surface | Existing `.db` opens directly, but policy/build footprint is the cost; not approved |
| cgo/system SQLite or C helper | Native C SQLite probe on the same fixture: read median **0.149 ms** (process keeps a tiny 16 KB C probe; a Go cgo build links `libsqlite3`); writes require fsync similarly | **Changes `CGO_ENABLED=0`** and build/runtime packaging: cgo toolchain, `libsqlite3` headers/lib on every build host, dynamic link dependency or helper process; negates Node-removal simplicity | Same SQLite locking; helper process adds IPC/lifecycle/startup cost and another failure mode | Adds native library/process dependency; still needs store-file safety checks | Keeps `.db` files but violates current no-cgo/no-extra-runtime-dependency policy; not approved |
| Hybrid/dual-read (Node helper or `.db` + JSON dual write) | Keeps SQLite read cost plus Node/helper startup (~35–55 ms Node launcher cost) or dual-write fsync cost | Retains Node/node:sqlite or cgo dependency, so fails the 085 Node-free goal; dual format needs reconciliation | Dual-write drift/crash between two stores is unsafe; readers can disagree unless one is strictly authoritative | Larger surface, two stores of secrets/options to protect | Transitional complexity without removing the dependency; rejected |

The JSON read is slightly slower than a raw C SQLite open/read on this small
synthetic fixture, but both are sub-millisecond to low-millisecond on a few KB
of data, while removing Node from the launch path saves the dominant ~35–55 ms
`cli_ready` startup cost (085/086) and preserves the stdlib-only/no-cgo build
policy. Writes are occasional (host exit/bridge/CLI), so the fsync cost is
acceptable and much lower than per-option transactions. Fixture numbers are
synthetic temp-fixture measurements from `trich-profile-store-check.sh` and
`go test -bench BenchmarkProfileStore`, not committed bench provenance.

## Storage schema

Strict schema `trich-profile-store/v1`; unknown root fields, wrong schema/scope,
profile mismatch, invalid meta, oversized/bad bounds, bad window fields or
invalid JSON are refused generically without echoing values.

```json
{
  "schema": "trich-profile-store/v1",
  "scope": "profile",
  "profile": "Main",
  "meta": {"schema_version": "1", "profile_name": "Main"},
  "opt": {"core.fontSize": 18, "code.mounts.extra": [{"path": "~/src"}]},
  "state": {"trich-profile-config/v1": {"commands": [], "bindings": [], "places": [], "roots": []}},
  // state holds the last evaluated init-generated commands/bindings/places/roots
  // while an init file exists; missing init ignores this state (options remain)
  "window": {"width": 1280, "height": 800, "maximized": false, "fullscreen": false},
  "legacy": {"source": "sqlite", "tables": {"urls": {"sql": "...", "columns": ["id", "url", "title"], "rows": []}}}
}
```

`global.json` is the same with `scope=global`, no `profile`/`state`/`window`,
and `meta.scope=global`. `legacy` is optional and only present when migrated
from a legacy SQLite database; it preserves non-core tables (`urls`, `visits`,
`prompts`, unknown/hidden tables) and unexpected extra columns on core tables.
All unknown legacy `meta` keys are preserved in `meta`.

Writes serialize deterministic sorted JSON, create `0600` files inside `0700`
directories, hold `<store>.lock` for the full read-modify-write cycle, write a
same-directory temp file with `O_CREAT|O_EXCL|O_NOFOLLOW`, fsync it, rename it
atomically, and fsync the directory. Read-only paths (`trich-profile-config
--no-write`, doctor/status, absent global reads) never create directories,
files, or locks.

## Migration from legacy SQLite (`profile.db`/`global.db`)

`trich-profile migrate` performs the conversion natively in Go
(`logic-go/profile_migrate.go` / `profile_migrate_sqlite.go`) using the
existing cgo `libsqlite3` wrapper (`logic-go/sqlite_store.go`); no Node process
or `node:sqlite` runtime is invoked. `bin/trich-profile-migrate.mjs` remains the
Node parity oracle / standalone fallback and synthetic measurement helper.
Normal opens refuse to shadow an un-migrated legacy database (profile or
global), and global reads warn `global_store_invalid` without using or
modifying legacy data.

Commands:

```sh
# Migrate all profiles under the profile root plus the global store:
bin/trich-profile migrate

# One profile (name or explicit dir):
bin/trich-profile migrate --profile Main
bin/trich-profile migrate --profile Main --profile-dir /path/to/profile

# Global store only (both forms):
bin/trich-profile migrate --global
bin/trich-profile --global migrate

# Machine-readable summary (paths/counts only, never option values):
bin/trich-profile migrate --json
```

Behavior:

- validates legacy directory/file ownership, non-symlink regular type, modes,
  SQLite `integrity_check`, schema version/scope/profile metadata, and JSON
  values; refuses SQLite sidecars (`-wal`/`-shm`/`-journal`, busy/incomplete),
  corrupt DBs, invalid JSON/window state, unsafe dirs/modes/symlinks, existing
  backup conflicts, and an existing corrupt JSON store;
- preserves every `opt`/`state` value, all `meta` keys, window geometry/bounds,
  mounts-extra, profile scope/name, global overrides, and unknown/extra SQLite
  tables/columns under `legacy`;
- writes `profile.json`/`global.json` atomically under the store lock first,
  then renames legacy `*.db` to `*.db.bak` (never overwrites an existing
  backup); rolls back the new JSON if backup rename fails;
- idempotent: a valid existing JSON store is never rewritten (`status:
  already_migrated`); rerunning leaves bytes/mtime and the backup intact; an
  empty tree creates nothing.

## Security and failure model

- Symlinked store/dir/lock refused without following; current-user ownership;
  profile store/dir reject group/other-writable (`022`), global store requires
  `0600` and parent `0700`; stale lock files from dead pids are broken only
  after safety checks; live lock waits with a bounded timeout (10 s generic
  "locked" error).
- Bounds: max 4 MiB document, 256-byte keys, 4096 map keys, depth 32, 100k
  nodes, 1 MiB strings; window width/height positive safe integers; errors
  never include stored option values or environment secrets.
- Node and Go share the lock protocol and strict validation, so the launcher
  (Go) and CLI/bridge (Node during transition) can safely alternate writers.
- Legacy migration only runs explicitly; no silent data drop or in-place
  rewrite; original `.db` bytes are preserved in `*.db.bak`.

## Go handoff (085) and parity

`logic-go/profile_migrate.go` (cgo SQLite reader in
`profile_migrate_sqlite.go`; refusing stub in `profile_migrate_nocgo.go`)
provides the native `MigrateProfileStore`, `MigrateProfileDir`,
`MigrateGlobalStore`, and `MigrateAllStores` entry points behind
`trich-profile migrate`. `logic-go/profile_store.go` (stdlib only) provides:
`EnsureProfileStore`, `EnsureGlobalStore`, `ReadProfileStore`,
`ReadGlobalStore`, `SaveProfileStoreDoc`, `SaveGlobalStoreDoc`, plus handle
methods (`GetOpt`/`SetOpt`/`DeleteOpt`/`ListOpt`, state, `GetWindow`/
`SetWindow`/`ClearWindow`, meta, `SetMany`) and the matching lock/atomic/bounds
implementation. `logic-go/option_schema.go` mirrors
`trich-option-schema.mjs` (`ValidateOptionValue`, `MergeOptionLayers`,
`sanitizeOptionMeta`, manifest) for Node-free effective option/`option_meta`
computation.

Parity fixtures: `logic-go/fixtures/option_schema_manifest.json`
and `option_schema_parity.json` are checked by both
`trich-option-schema-parity-check.sh` (Node) and Go tests
(`TestOptionSchemaManifestParity`, `TestOptionSchemaMergeParity`), preventing
schema/default/layer/sanitization drift. Cross-language test
`TestProfileStoreCrossLanguage` (driven by `trich-profile-store-check.sh`)
writes a store with the Node CLI, reads/updates it in Go with
`CGO_ENABLED=0 GOPROXY=off`, and reads the Go result back with Node.

Checks:

```sh
bash bin/trich-profile-check.sh
bash bin/trich-profile-config-check.sh
bash bin/trich-profile-store-check.sh
bash bin/trich-option-schema-parity-check.sh
bash bin/trich-init-declarative-check.sh
bash bin/trich-profile-mounts-check.sh
(cd logic-go && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 \
  /home/matt/tools/m2/go/bin/go test -count=1 -run \
  'TestProfileStore|TestGlobalStore|TestOptionSchema|TestValidateOptionValue' .)
```

## Residual risks / follow-ups

- `trich-profile migrate` no longer spawns Node; it requires the cgo
  `libsqlite3` build used by the other Go targets. `CGO_ENABLED=0` builds still
  compile and provide the JSON store, but migration refuses with a clear
  unavailable message rather than invoking Node. The Node migrator remains a
  parity oracle for tests/measurements.
- 086/092/093/090: measurements here are provisional synthetic fixture numbers;
  coordinate final startup/latency budgets and logic-go harness stages later.
- A single lock file protocol uses pid liveness stale cleanup; pid reuse or a
  hung writer can delay up to the 10 s timeout (bounded refusal), and NFS/
  network filesystems with unreliable `O_EXCL`/fsync are out of scope.
- Schema evolution beyond v1 must add an explicit version/migration path; old
  Node tools reject unknown future root fields/versions by design.
- Legacy backup files (`*.db.bak`) stay in profile dirs (managed by
  delete/copy expectations) for owner-controlled cleanup; they are never read
  as active state.
