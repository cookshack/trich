# M5-T1 — Live Dir filesystem watcher + workspace-confined file ops

Status: done
Owner: agent

## Goal

Close the M4 Dir gaps: live filesystem invalidation for open Dir listing views,
workspace-confined file operations through the `dir` protocol op, marks, and
`dir reveal` navigation. Filesystem/worktree behavior is truth (D19); no live
Docker/provider work here.

## File ownership (disjoint worker scope)

Edit only:
- `logic-go/dir.go`
- new `logic-go/dir_watch.go` (watch loop + change detection)
- `logic-go/service.go`, `logic-go/socket.go`, `logic-go/main.go` (watcher flag,
  fields, event-loop select, capability/status, op table already has `dir`)
- new `logic-go/dir-check.mjs` (service acceptance check)

Do not edit `logic-go/opencode.go`, `view_ops.go`, `views.go`, `attention.go`,
`restore.go`, `host-wayland/`, `m4/`, `m5/`, `logic-go/test.sh`, or the
ledger/status/decisions files; the lead integrates those.

## Protocol / interface contract

### Live watcher
- CLI: `--dir-watch-interval MS` (default `300`; `0` disables) on v1 stdio and
  socket services. Non-integer/negative exits `2`. Add the flag to usage and
  `socketServiceOptions`/`protocolRunV1` plumbing; warm activation uses the
  default unless the activation config already carries it.
- Watch every open `listing`/`dir` view's workspace-relative directory. Scan in
  the serialized service loop (ticker goroutine only signals a channel; no
  cross-goroutine state access). Compare a signature that detects create,
  delete, rename, size and content/mtime changes, including nested changes in
  the currently displayed directory only.
- On a changed tick: refresh affected Dir views preserving `sort`, `filter`,
  `marks`; preserve selection by selected path/name if it still exists else
  clamp cursor; increment `Revision`; set `listing.invalidation.mode` to
  `"watch"` (explicit `dir refresh` stays `"refresh"`); bump `seq` exactly once
  per changed tick batch; publish an update snapshot with audit
  `{source:"dir-watch", actor:"watcher"}`. No change => no seq bump/event.
- Stop cleanly on context quit/stop/SIGTERM (no goroutine/ticker leak). Watcher
  must not bypass role enforcement or expose anything outside `--work`.
- `hello.capabilities` includes `"dir-watch"`. `lifecycle action:"status"`
  includes `dir_watch` `{enabled, interval_ms, watched}` (additive).
- `dirViewState` gains unexported watch signature state only (no contract
  changes); restore rehydrates Dir views and the watcher re-establishes.

### `dir` actions (all edit role, existing `base_seq` precondition)
Paths resolve relative to the current listing directory (`d.Path`), must stay
inside the workspace after symlink/parent resolution (reject escape/root/`.`/
`..`/NUL/control/absolute), never overwrite by default; errors change nothing
and do not bump `seq`. Return existing fields (`ok`, `view`, `action`, `path`,
`view_id`) plus `target` (workspace-relative affected path) where useful.
- `create`: fields `path` or `name` (HTTP-ish: workspace-relative resolved
  against listing dir), optional `content` string; creates parent-existing new
  file (empty default) with `O_EXCL`, fail `already_exists`; refresh and select
  new entry.
- `mkdir`: same target resolution; create directory; fail `already_exists`;
  refresh/select.
- `rename`: `from` (default selected entry) and required `to`; fail
  `not_found`/`already_exists`; refresh/select renamed entry.
- `delete`: `path` (default selected entry), optional `recursive:true` bool.
  Reject root/`.`; directory non-empty without `recursive` returns `not_empty`;
  never follow a symlink out of the workspace.
- `copy`: `from` (default selected), required `to`, optional `recursive` bool
  (directories require it; files copy bytes/mode); fail destination exists.
- `mark`: toggle selected entry (or `path`) in `listing.marks` (workspace-
  relative sorted unique paths); `clear-marks` empties marks; return listing
  state; marks survive refresh/restore.
- `reveal`: `path` optional (default focused editable document path, else
  current dir). Navigate the target Dir view to parent dir for a file (or the
  dir itself), select that entry (`..` parent row when revealing a dir from
  its child), push history on navigation, refresh. Use existing
  `resolveListingTarget`; host opens a Dir view first when needed.

### Acceptance / evidence
- New `logic-go/dir-check.mjs` (stdio + socket, temporary workspace) covering:
  watcher create/modify/delete/rename with `seq`/revision/invalidation `watch`
  and update events (no event without change; disabled with `0`; cursor/sort/
  filter/marks preserved; graceful on deleted watched dir); every file op
  success + `already_exists`/`not_found`/`not_empty`/escape/root/symlink-escape
  denials, stale `base_seq` no-op, read-only role denial; `mark`/`clear-marks`;
  `reveal` from file and dir; canonical `.state`/`.frame` unchanged by Dir ops;
  no token/secret leak; clean shutdown.
- Run `node logic-go/dir-check.mjs logic-go/.build/trich-service`,
  `make -C logic-go test` (other stages remain green), and report
  commit hash, commands/evidence, and limitations.

## Evidence (2026-12-20)

Done: `dir_watch.go`/`dir.go`/`service.go`/`socket.go`/`main.go` +
`dir-check.mjs`. `make -C logic-go test` passes 16 stages including
`dir-check.mjs` (watcher create/modify/delete/rename/preserve/disabled/restore/
cleanup; ops create/mkdir/rename/delete/copy/mark/clear-marks/reveal; confinement/
conflict/role denials; canonical state/frame unchanged; token non-leak).
Merged `978504fec`.
