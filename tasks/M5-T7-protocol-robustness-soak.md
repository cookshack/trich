# M5-T7 — Protocol robustness, security, and watcher soak gate

Status: done
Owner: agent

## Goal

Add an adversarial/soak acceptance layer for the Go context service beyond the
happy-path M3/M4/M5 checks: malformed inputs, role/auth bypass attempts,
concurrent clients, watcher bursts, restore corruption, and secret non-leak.
Fix real bugs found without changing canonical v0 behavior or weakening
existing gates.

## File ownership (disjoint worker scope)

Edit only:
- new `logic-go/robustness-check.mjs`
- `logic-go/*.go` only where a real bug is exposed and fixed
- this card (append Evidence only)

Do not edit `logic-go/test.sh`, `logic-go/PROTOCOL.md`, `host-wayland/`,
`m4/`, `m5/`, `LEDGER.md`, `STATUS.md`, `DECISIONS.md`, or READMEs; the lead
integrates docs/test stage.

## Deliverables

New `logic-go/robustness-check.mjs` (Node, stdlib only, style matching
`dir-check.mjs`/`socket-check.mjs`) taking the service binary path arg like
other checks, using temp workspace/runtime, covering at least:

- **Protocol/input resilience (stdio + socket):** malformed JSON lines,
  non-object/missing fields/wrong types, unknown `v`/op, missing/invalid
  `base_seq`, unknown view/pane/id, invalid dir action/path/name, NUL/control/
  `.`/`..`/absolute/long paths: structured errors, process/connection stays
  healthy and usable for a subsequent valid request, `seq`/state/files
  unchanged on error, no crash/panic.
- **Auth/roles:** socket rejects missing/wrong token and pre-auth op; read-only
  client cannot mutate (open/apply/save/open-file/dir/attention/code ops),
  rejected with no seq/state/file change; forbidden/reserved ops (shell/LSP/
  clipboard/proposal) default-deny; token never appears in state/view/audit/
  logs/restore/errors.
- **Concurrency/backpressure:** multiple socket clients broadcast/conflict
  behavior; a slow/non-reading subscriber does not block a fast editor/other
  client; concurrent/rapid requests stay consistent (monotonic seq, no race
  panics); SIGTERM/quit cleans up socket/runtime children (no leftover
  processes/goroutine symptoms).
- **Watcher soak:** with `--dir-watch-interval 25/50`, burst create/modify/
  rename/delete within/across ticks coalesces to sane updates (not one per op
  when same tick), no-change tick does not bump seq, marks/selection survive,
  deleted watched dir is graceful, disabled `0` emits nothing, clean stop.
- **Dir/file safety:** symlink file/dir escape, symlink parent, root/workspace
  delete rejection, copy/rename cycles/symlink targets, invalid UTF-8/NUL,
  no write on any error; marks paths normalized/confined.
- **Restore/security:** truncated/corrupt/wrong-schema/wrong-context restore
  JSON, workspace escapes/absolute/traversal paths are rejected or safely
  ignored without crashing/serving outside work; restore/state/view never
  contain tokens/credentials/URL passwords; canonical `.state`/`.frame`
  parity still clean.

Assertions must check behavior, not just "returns some error". Keep runtime
modest (no long sleeps; overall check should finish in a few seconds). If a
real bug is found in `logic-go/*.go`, fix it minimally with a comment/clear
invariant, keep all existing tests passing, and call out the fix in Evidence.
Do not modify canonical v0 outputs or existing fixture expectations.

## Acceptance / evidence

- `node logic-go/robustness-check.mjs logic-go/.build/trich-service` PASS.
- `make -C logic-go test` all 16 existing stages PASS (build via
  `PATH=/home/matt/tools/m2/go/bin:$PATH`).
- Append `## Evidence (2026-12-20)` to this card: commit hash, exact commands,
  PASS summary, bugs found/fixed (if any), and limitations.

## Evidence (2026-12-20)

Commit hashes on `agent/trich-m5t7`:
- `c62c21ddc` — add lead-assigned `logic-go/hardening-check.mjs`
  (WIP check; card's deliverable prose names `robustness-check.mjs`, but the
  lead assignment/file scope explicitly specified `hardening-check.mjs`).
- `02a7ee3b0` — harden service paths/auth pipelines/watcher/restore and verify
  adversarial soak.

Files changed (all inside allowed scope):
- `logic-go/hardening-check.mjs` (new; Node stdlib only)
- `logic-go/service.go`
- `logic-go/socket.go`
- `logic-go/dir_watch.go`
- `logic-go/restore.go`
- `tasks/M5-T7-protocol-robustness-soak.md` (this Evidence append)

Exact commands (verification):
```
export PATH=/home/matt/tools/m2/go/bin:$PATH
make -C logic-go build
node logic-go/hardening-check.mjs logic-go/.build/trich-service
make -C logic-go test
```

PASS summary:
- `make -C logic-go build`: PASS.
- `node logic-go/hardening-check.mjs logic-go/.build/trich-service`:
  PASS in ~2.2–2.4 s (3 consecutive runs, ~2.3 s each), covering:
  - stdio + socket malformed/truncated/oversized/garbage JSON, invalid
    envelope/v/op/id/audit/base_seq/args, invalid UTF-8/NUL/control/long strings,
    unknown views/panes/sessions/dir actions/paths: structured errors with no
    seq/state/file mutation and subsequent valid request usable.
  - socket missing/wrong/wrong-type token rejected pre-auth and closed,
    pipelined post-auth-failure lines never executed, pre-hello ops denied,
    valid hello after non-auth errors works; read-only denied every mutating
    and lifecycle/quit/restore/attention/code/dir op with no seq/file/event
    change; reserved/forbidden shell/LSP/clipboard/proposal default-deny;
    capability token absent from responses/events/state/view/audit/errors/
    restore file/service logs.
  - stale `base_seq` conflicts (including snapshot + no-write), simultaneous
    conflicting edits (one winner, one conflict, no corruption), sequential
    multi-client monotonic seq, 80+30 pipelined request storm (~30 ms),
    slow/non-reading subscriber not blocking writers (120 edits ~50 ms,
    coalesced snapshots), disconnect cleanup/reconnect/edit, clean quit.
  - watcher soak with `--dir-watch-interval 50` (stdio) and `25` (socket):
    no-change ticks quiet, burst create/modify/rename/delete after a tick
    coalesces to exactly one seq bump, marks/selection preserved, watched dir
    delete/recreate graceful, symlink loops/outside links not followed/leaked,
    watched dir replaced by outside symlink yields empty safe listing and
    refresh rejection, disabled `0` emits nothing, clean quit/SIGTERM cleanup.
  - dir/file security: symlink parent/target escapes for create/mkdir/rename/
    copy/delete/mark/reveal/open/open-file/save, root/`.`/`..`/absolute/
    control/NUL/long names, copy/rename cycles, recursive copy/delete symlink
    targets, invalid UTF-8 raw line rejection, marks normalized/confined,
    canonical state/frame unchanged and no write on any error.
  - restore adversarial: truncated/corrupt/wrong-schema/version/context-id/
    types/refs rejected exit 2 with `trich-slice: restore:`; workspace escape,
    absolute/parent/NUL, symlink buffer/listing/history/marks rejected without
    serving outside work; symlink restore path refused; valid restore still
    loads marks/buffer and remains usable; capability token, opencode token-env
    secret, and URL password absent from restore/state/view/events/logs.
- `make -C logic-go test`: PASS all 16 existing stages (Go unit
  tests, C parity, v0 protocol parity, v1 protocol, socket, agent CLI, unified,
  restore, warm pool, Dir, Code UX).

Real bugs found and fixed (minimal, no canonical v0/fixture changes):
1. `service.go`: v1 request lines with invalid UTF-8 bytes were accepted by the
   custom JSON parser, allowing invalid-byte filenames (e.g. dir create).
   Reject non-UTF-8 lines as `invalid_json` before parsing.
2. `service.go`: v1 `open`/`open-file`/`save` (direct and `apply` open/save
   events/commands) followed symlinks outside `--work`, and NUL/control bytes
   in a save path could reach the core writer. Added workspace path confinement
   (resolving every existing component) and control-char rejection, plus
   preflight confinement for `open-dir` and `dir` open/enter/back listing paths
   so symlink-swapped listings cannot leak entries.
3. `socket.go`: after a failed hello auth (graceful close pending) or
   response-queue overflow/close, already-pipelined jobs from that connection
   could still be executed by the serialized loop (e.g. wrong-token hello
   followed by valid hello + open in one write could mutate seq/files). Gate
   queued jobs with `socketIO.isClosingOrClosed()`.
4. `dir_watch.go`: watcher refresh used `os.Stat` + direct `readDirEntries`, so
   replacing a watched directory with a symlink to an outside directory made
   the watcher serve outside entries. Root signature now uses `os.Lstat` and
   refresh only lists after `dirConfine` accepts the path (escape -> empty).
5. `restore.go`: restore listing `marks` were not validated at all (accepted
   traversal/absolute/NUL/symlink paths), and buffer/listing/history/domain
   paths were only lexically checked, so symlink escapes could read/serve
   outside files or directory listings on restore. Added `restoreConfinePath`
   and normalized/confined mark/history/listing/buffer/domain validation;
   escapes now fail load with exit 2, no workspace/outside writes.

Limitations / remaining risks:
- Adversarial/soak runtime is deliberately modest (~2.3 s); no multi-second
  soak loop or extreme recursive-JSON stack-depth test (json.go out of scope).
- Watcher burst coalescing is timing-window based (burst issued immediately
  after a watched tick event at intervals 25/50 ms), not a mock clock.
- Live opencode container reattach/error redaction is covered by existing
  restore/warm checks; this check uses an unreachable URL + token-env only to
  assert secret/URL-password non-leak in restore/state/view/logs.
- Changes are committed on `agent/trich-m5t7` only; not pushed/merged (per
  worker instructions).
