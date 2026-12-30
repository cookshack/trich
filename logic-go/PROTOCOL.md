# Context service protocol v1 (M3-T1 / M3-T3 / M3-T5 / M3-T6)

`trich-service` runs as a per-context, headless-capable service over line-delimited
JSON (JSONL) on stdio or on a per-context Unix stream socket. The same v1 envelope
is used on both transports (no second dialect). The service owns buffers, undo/redo,
prompt/search, echo, and the unified view/layout/domain state in one serialized
event loop; the canonical `.state`/`.frame` text and the structured `view` payload
are built from that same core state. One service process owns exactly one context
(no shared daemon).

M3-T6 extends v1 backward-compatibly with a generic surface model: editable
documents, external-stream Code/agent views, structured listing views (Dir),
pane/tab layout, semantic operations, and an opencode adapter (deterministic
fixture or live HTTP/SSE). Existing v0 `.state`/`.frame`/`.trace` contracts and
the legacy fields of v1 `view` remain unchanged. See
[Unified surfaces, layout, Code streams, and Dir](#unified-surfaces-layout-code-streams-and-dir-m3-t6).

This document is the normative protocol envelope for service, agent, and host
clients. The existing M2-T0 v0 stdio protocol remains byte-for-byte compatible
(see [Compatibility](#legacy-m2-t0-v0-compatibility)).

## Starting the service

```sh
# Protocol v1 headless context service over stdio:
trich-service --protocol stdio --protocol-version 1 \
  [--context-id ID] [--role ROLE] [--subscribe-queue N] \
  [--dir-watch-interval MS] [--file-watch-interval MS] [--profile-config FILE] \
  [--token-file PATH | --token-env VAR] [--restore-file PATH] [--no-restore] \
  [--opencode-reattach-delay MS] [--opencode-reattach-timeout MS] \
  [--opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]]

# Same v1 mode (alias):
trich-service --service stdio \
  [--context-id ID] [--role ROLE] [--subscribe-queue N] \
  [--dir-watch-interval MS] [--file-watch-interval MS] [--profile-config FILE] \
  [--token-file PATH | --token-env VAR] [--restore-file PATH] [--no-restore] \
  [--opencode-reattach-delay MS] [--opencode-reattach-timeout MS] \
  [--opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]]

# Per-context Unix socket service (v1 only):
trich-service --service socket [--runtime-dir DIR] [--socket PATH] \
  [--token-file PATH | --token-env VAR] [--context-id ID] [--role ROLE] \
  [--subscribe-queue N] [--response-queue N] [--dir-watch-interval MS] \
  [--file-watch-interval MS] \
  [--profile-config FILE] [--restore-file PATH] [--no-restore] \
  [--opencode-reattach-delay MS] [--opencode-reattach-timeout MS] \
  [--opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]]
# --protocol socket is an equivalent entry point.

# Legacy M2-T0 v0 compatibility mode (default for --protocol stdio):
trich-service --protocol stdio
trich-service --protocol stdio --protocol-version 0
```

- The service uses its process current directory as the launch cwd. Startup
  creates a Dir buffer there, and every buffer carries
  its own absolute cwd. Relative-path resolution, initial Dir, default shell
  cwd, default search root, and UI aliases use the active pane's shown view
  cwd (matching `replace:true` pane targeting even if a restored layout's
  `focus` names another view; or the launch cwd when no buffer exists); it is
  not a security allow-list. `@home`/`@samples` alias Dir views emit an empty
  `current_dir` and never inherit a previous view's cwd. Absolute path
  attempts in `open-dir`/`open-file` and other path ops are self-contained and
  do not require any current-dir base (so they work from alias/empty-base
  contexts instead of failing `no_buffer`), while syntactic 075 validation
  still applies.
  `open`/`save` and other file/Dir operations attempt absolute paths, `..`,
  and symlinks (including targets outside the launch cwd) with normal OS semantics;
  NUL/control bytes and drive-like prefixes are still rejected as invalid
  paths. OS permissions, filesystem mounts, and container mount selection
  (D25) determine whether an attempted access works.
- `--context-id` defaults to `ctx`; `--role` defaults to `edit` and must be one
  of `read-only`, `edit`, `command`. `--role` is the context's **maximum granted
  role/ceiling** (see [Roles and capability matrix](#roles-and-capability-matrix)).
- `--subscribe-queue N` sets the per-subscriber pending event mailbox bound
  (default `4`, minimum `1`).
- `--response-queue N` (socket only) sets the per-connection pending response
  writer bound (default `64`, minimum `1`).
- `--dir-watch-interval MS` (v1 stdio/socket; default `300`, `0` disables) sets
  the live Dir filesystem watcher scan interval. A single ticker goroutine
  signals the serialized loop, which scans open Dir listing views and publishes
  one coalesced update per changed tick (audit `source:"dir-watch"`,
  `actor:"watcher"`). Full subtree scans run on a background worker with
  adaptive throttling scaled by measured scan cost/entry count and an idle
  backoff (doubling per consecutive unchanged throttled scan, capped at 30 s;
  any observed change resets it); large top-level listings also get a throttled
  quick immediate-entry poll (capacity 2 s, idle cap 4 s) so nested changes stay
  visible without re-walking/stating a large listing on every tick. Watcher
  refreshes of large listings run off the service loop and coalesce per listing
  (newest observation wins; an active read is re-run once when dirtied).
  Unchanged ticks publish, log and redraw nothing. Invalid values exit `2`; v0
  and pool modes reject it. Warm activation omits the option and uses the
  default `300`.
- `--file-watch-interval MS` (v1 stdio/socket; default `750`, `0` disables)
  sets the bounded background poll interval for open editable buffer files and
  open on-disk rendered Markdown sources (see "Rendered Markdown view" below).
  Each tick stats each unique buffer path (absolute or work-relative) at most once, does
  no work when no file-backed editable buffers are open, and never scans
  recursively. `lifecycle status` reports additive
  `file_watch.stats:{scans,paths_stat,publishes,last_scan_ms}` counters for
  verifying bounded cadence/work. A stat that differs from the buffer's last open/save/save-as/
  revert baseline marks affected buffers/views/domain files with additive
  runtime metadata `modified_on_disk:true` (surfaces and `domain.files`),
  bumps `seq` once, and publishes one normal update with audit
  `source:"file-watch"`, `actor:"watcher"`; unchanged ticks publish and log
  nothing. Only transitions are logged to stderr as bounded safe lines
  `trich-slice: info file_watch event=changed|cleared buffer=<path> path=<path>`
  (no file contents/secrets/tokens). Baselines and
  `modified_on_disk` are runtime-only and never persisted in canonical
  `.state`/`.frame`/`.trace` or restore files; restore re-stats after load.
  Deleted/recreated files are handled without crashing: an external deletion
  (missing target) flags the buffer and follow-up save treats the missing disk
  file as a new file, safely recreating it without requiring `overwrite`; an
  externally recreated/changed existing file requires `overwrite:true` to
  save. Multiple buffers/views for the same path are all flagged. The flag
  clears on a successful own save (including overwrite), save-as, revert, or
  restore baseline refresh, or when a later tick observes the disk stat back
  at the exact baseline (logged as the `cleared` transition). Invalid
  values exit `2`; v0 and pool modes reject the option. Warm activation omits
  the option and uses the default `750`.
- `--profile-config FILE` (v1 stdio/socket; rejected in v0 and pool modes)
  loads a declarative profile config generated by `bin/trich-init.mjs`
  with schema `trich-init/v1` (`options`, `places`, `commands`, `bindings`,
  `roots`, `warnings`). The file must be a regular non-symlink file owned by
  the current user and not group/other writable; it is read with a size bound
  and parsed deterministically (malformed entries are skipped, paths are
  normalized/validated, duplicates resolved last-wins and arrays sorted).
  Configured roots are stored on the context service. Config values/options
  are never logged; load errors are structural and exit `2` before serving.
  Configured places/roots are default bases for initial Dir views, relative
  path resolution, search roots, aliases, and profile UI commands, not security
  boundaries: Dir `up`/parent-row and file/Dir operations attempt normal OS
  parent/absolute/`..`/symlink paths and report OS/structured errors when the
  OS denies them. Profile `options` may also carry the opt-in todo 069 symbol
  provider config described in "Opt-in LSP provider" below; options are never
  logged or included in responses/restore/cache.
- `--opencode-fixture FILE` loads a deterministic fake-opencode JSONL event
  fixture (one `{"type":"...","data":{...}}` object per line) and starts
  Code/agent external-stream views from it without a container. `--opencode-url
  URL` selects the structured HTTP/SSE adapter (Go stdlib; endpoints
  `/api/event`, `/api/agent`, `/api/model`, `/api/session`,
  `/api/session/<id>[/message|permission|form|question]`,
  `/api/session/<id>/agent`, `/api/session/<id>/model`,
  `/api/session/<id>/prompt`, `/api/session/<id>/interrupt`,
  `/api/session/<id>/permission/<req>/reply`,
  `/api/session/<id>/form/<fid>/reply|cancel`). Optional
  `--opencode-token-env VAR` reads a bearer token from the environment only; it
  is never logged or included in contracts/snapshots. The HTTP path is pending
  real-container validation (M4-T1); the fixture path is the deterministic
  headless contract. Adapter options are rejected in v0 mode.
- `--restore-file PATH` enables session restore for this context (M3-T5). If
  `PATH` exists it is validated and loaded before serving; if absent the
  service starts fresh with `PATH` configured for the command-role
  `restore-save` op. `--no-restore` skips loading `PATH` for a fresh startup
  (the file stays configured and untouched until an explicit `restore-save`,
  printing a safe `trich-slice: restore: skipped restore load (--no-restore)`
  warning; recovery for a malformed whole file). Restore loading is
  transactional: per-view/entry drift is salvaged by default (invalid listing
  views, malformed editable/external/processes/markdown/output views,
  stale/escaping listing history/marks/filter/sort/worktree/surface fields,
  missing/unsafe buffer refs, stale layout view/pane/tab/focus/current/ring
  refs and invalid domain refs are dropped or repaired to safe defaults; stale
  absolute listing paths equal to/inside the active workspace/profile root are
  normalized to canonical relative paths such as `.`, while outside-root,
  `..`, alias and symlink-unsafe paths are skipped/dropped without being
  accepted or followed; stale-view empty panes receive a valid fallback view or a fresh scratch
  view, while a canonical blank single-area layout with no view refs/focus
  (including legacy 0-tab blank files) is kept as a valid blank single implicit
  area without synthetic fallback). A successful salvage prints one bounded safe
  `trich-slice: restore: salvaged views_skipped=... views_repaired=...
  layout_repairs=... ring_refs_dropped=... domain_refs_dropped=...
  reasons=... events=...` line (fixed reason codes/counts/allowlisted view
  ids/kinds only — never raw text, tokens, secrets or untrusted paths) and is
  exposed additively as `restore_salvage` in lifecycle `status` (salvage
  events are capped at 64). Whole-file unreadable/structural failures that
  cannot be salvaged (bad/truncated/trailing JSON, unknown fields/type
  errors, unsupported schema/version, `context_id` mismatch, oversize file,
  symlink/non-regular restore path, buffer entry/path/duplicate errors,
  duplicate view ids, duplicate external session ids, invalid external row
  selection, or structural layout node/split/ratio/pane-id errors) print
  `trich-slice: restore: ...` to stderr and exit `2` without serving and
  without mutating live state. `restore-save` writes canonical relative paths
  and never persists quarantined invalid state. Restore loading is synchronous
  and builds the editable buffers/layout/focus immediately; restored
  Code/subagent views start with `external.reattach:"pending"` (no streamed
  parts) and reattach asynchronously. Restore files are written atomically
  with mode `0600` and never contain capability tokens, opencode bearer
  tokens, URLs, or streamed external parts/tool output. Ephemeral alias
  buffers/listings (`@samples`, `@home`) are omitted from restore snapshots,
  and restore loading skips alias paths and clears the runtime home root. When
  `--profile-config` activates runtime profile roots, restored
  buffers/views/domain files/listing paths and marks accept canonical
  work-root-relative safe paths with leading `..` segments that resolve inside
  an active root (e.g. `../gvm-libs/src/foo.c`), revalidated against the
  currently active roots; absolute paths outside active roots, outside-root
  escapes, control/drive syntax, and paths for roots no longer active are
  never accepted/followed and are skipped/dropped per restore salvage rules,
  and profile root config values/absolute paths are never persisted.
- Stored opencode sessions are never auto-imported as Code buffers on startup.
  Use `code-session action:"list"` / the Code Sessions history browser to see
  stored sessions and `code-session action:"attach"` to open one; restored
  session IDs still reattach on startup.
- `--opencode-reattach-delay MS` (default `0`) delays fixture reattach replay
  or HTTP restored-session discovery after startup; `--opencode-reattach-timeout MS` (default `2000`) is an
  inactivity watchdog for restored sessions and marks still-pending sessions as
  structured `reattach:"error"` attention after that much silence (for example
  an unreachable HTTP container). HTTP replay progress (each restored-session
  discovery/history page/permissions/forms/questions response) resets the
  deadline so a slow but active replay stays pending until `__reattach.done`.
  These options require
  `--restore-file` and are v1-only. On a fresh (non-restore) fixture service
  initial fixture events are applied synchronously before serving, preserving
  M3-T6 behavior; on restore they replay asynchronously and only for restored
  session refs.
- Unsupported `--protocol-version` values exit `2`; socket transport accepts
  protocol version 1 only.
- EOF on stdio exits `0` (after draining/stopping subscribers). `SIGTERM`/`SIGINT`
  on a socket service, or an authorized `quit`/`lifecycle action:quit` op,
  shuts the context down cleanly and returns `0`. Explicit `quit` on stdio also
  ends the loop cleanly.
- A socket service also writes `<runtime-dir>/service.pid` (`0600`, its own
  pid) after creating the socket; a stale regular pid file is safely
  overwritten, a non-regular path is refused (`exit 2`), and clean exit/
  SIGTERM/quit removes it only while it is still the same inode.

In v1 mode, requests are served in input order by one serialized loop, so
mutation order, `seq`, and snapshots are deterministic. A `hello` request must
succeed on that connection before any other op in v1 mode.

## Socket transport, runtime dir, and capability token (M3-T3)

`--service socket` listens on a Unix stream socket that carries exactly the v1
JSONL protocol described below, one request/event/response JSON object per line.

- `--runtime-dir DIR` creates/validates a dedicated runtime directory owned by
  the current user with mode `0700`. It must be a real directory (not a symlink)
  owned by the process uid; existing permissions are tightened to `0700`.
  If omitted, a temporary `0700` runtime dir is created under `/tmp/opencode`
  (fallback `$TMPDIR`) and removed on exit.
- The default socket path is `<runtime-dir>/context.sock`; `--socket PATH`
  overrides it. The socket file is created with mode `0600`. On startup an
  existing socket inode is probed: a live listener is refused ("socket already
  in use"), a stale dead socket is removed, and a non-socket path (file, dir,
  symlink) is never removed (startup fails with exit `2`). On clean exit the
  service unlinks the socket only if it is still the same socket inode it
  created.
- **Capability token:** per-instance secret checked server-side at `hello`
  before any context access. Sources:
  - `--token-file PATH`: read from an existing regular file; permissions must
    deny group/other access (recommended/required `0600`), non-empty token.
  - `--token-env VAR`: read from environment variable `VAR` (non-empty).
  - neither: 32 random bytes (64 hex chars) are generated and written with
    mode `0600` to `<runtime-dir>/token` (`O_EXCL`); removed on clean exit if
    still the same inode.
  The token is never written to contracts, snapshots, `state`/`frame`/`view`,
  audit fields, events, or logs; `hello` responses never echo it. Services log
  only paths (`info socket=... runtime_dir=... token_file=...`) to stderr.
- Stdio mode has no token requirement by default (local pipe compatibility);
  passing `--token-file`/`--token-env` on stdio enables the same `hello` token
  check there.
- **Multiple simultaneous clients** share the single serialized context loop
  (for example a window client, an agent, and subscribers). Each connection has
  its own `hello` state, role, response queue, subscribers, and writer:
  mutations are broadcast as `update` snapshots to every subscriber on every
  connection. Disconnecting one client detaches/closes only that client and
  removes its subscribers; the context service and other clients continue.
- **Slow/non-reading clients never block the editor loop:** each connection's
  response writer has a bounded queue (`--response-queue`, default `64`) drained
  by its own writer goroutine; overflow disconnects that slow client. Event
  snapshots use the per-subscriber bounded mailbox (`--subscribe-queue`, default
  `4`): full mailboxes drop oldest pending snapshots and keep the latest
  (complete snapshots, so coalescing loses no current state), and event writes
  have a write deadline. A slow reader can only stall/drop/disconnect itself.

## Warm standby pool (M3-T4)

`--service pool` runs a bounded, version-keyed pool of pre-spawned idle Go
standby workers for warm per-context `--service socket` starts (D5/D6/D8/D9/
D17). It is not an editor daemon: it owns no context, workspace, buffer,
token, secret, display connection, or container, and it proxies no context
traffic or state. It pre-spawns only idle one-shot worker processes and hands
one off per activation.

- **Build/version key:** the wrapper/Makefile injects
  `-ldflags "-X trich.BuildKey=v1-<hash>"` where `<hash>` is
  sha256 (24 hex chars) of the Go toolchain version, `go.mod`, and all
  non-test `*.go` sources recursively.
  `--version` prints `build_key=... protocol=1 warm_pool_protocol=1`. A raw/dev
  build without the injected key has `build_key=dev`: `--service pool` exits
  `2` (requires a version-keyed build), and `warm-launch.mjs` bypasses warm
  activation (`dev_build_bypass`) and cold-starts. Any source/toolchain change
  changes the key so old standbys/pools are never activated by a new build.
- **Pool dir / lifecycle:** `--pool-dir DIR` defaults to
  `/tmp/opencode/trich-warm-<uid>` (fallback `$TMPDIR`), validated/created
  `0700`, owned by the current uid, symlink/non-dir rejected. It holds
  `pool.sock` (`0600`), `pool.json` (`0600` metadata: protocol, build_key, pid,
  pool_dir, socket, pool_size, started_at; never secrets), and `pool.lock`
  (`flock` single-pool guard). `--pool-size N` is bounded `0..8` (default `2`).
  Startup safely replaces a stale dead pool socket, refuses a non-socket path,
  refuses a live same-key pool ("already running"), and for a live
  stale-version pool sends `shutdown`, waits for its socket to disappear, then
  takes over. `SIGTERM`/`SIGINT` or a control `shutdown` op exits `0`, kills
  only idle standbys, and removes owned `pool.sock`/`pool.json`; activated
  contexts are independent processes/sessions and survive pool shutdown.
- **Standby workers:** each standby is spawned as `<exe> --standby
  --expect-build-key <key>` in its own session with a minimal environment
  (`PATH`, `HOME`, `TMPDIR`, `LANG`, `LC_ALL` only; no display/token/opencode/
  workspace variables) and stderr `/dev/null`. Before activation it has no
  context id, workspace, buffers, runtime dir, socket, token, secrets, display
  connection, or containers; it only handshakes one JSON line on stdout and
  waits for one activation JSON line on stdin. Handshake:
  `{"type":"standby","ready":true,"protocol":1,"build_key":"...","pid":N}`
  (or `ready:false` on key mismatch; the pool kills mismatched children). Idle
  standby stdin EOF (pool crash/shutdown) exits `0`. A standby is one-shot and
  never reused. The pool refills the idle count asynchronously after an
  activation, death, or failed spawn (spawn errors log
  `trich-slice: pool: standby spawn failed: ...` and do not leak processes).
- **Activation request (pool control socket `pool.sock`, JSONL one request per
  connection):**
  ```json
  {"op":"activate","v":1,"build_key":"v1-<hash>","wait_ms":30,
   "runtime_dir":"/abs/runtime","socket":"/abs/runtime/context.sock",
   "work":"/abs/work","context_id":"ctx","role":"edit",
   "subscribe_queue":4,"response_queue":64,"token_file":"/abs/token",
   "restore_file":"/abs/restore.json","opencode_reattach_delay":0,
   "opencode_reattach_timeout":2000,
   "opencode_fixture":"/abs/fixture.jsonl","opencode_url":"http://..."}
  ```
  `build_key` must exactly match the pool's usable key (else
  `{"ok":false,"code":"version_mismatch","build_key":"<pool>",
  "pool_build_key":"<pool>"}`); `token_env`/`opencode_token_env` are rejected
  (`unsupported_option`; use cold fallback) so secrets never traverse the pool.
  `wait_ms` (0..2000) waits briefly for an in-flight refill; if none is ready it
  returns `{"ok":false,"code":"no_standby"}`. The pool sends the activation
  config to one idle standby's stdin and waits (2 s) for
  `{"type":"activate_result","ok":true,"build_key":"...","pid":N,
  "socket":"...","runtime_dir":"...","token_file":"...",
  "context_id":"...","role":"..."}` (or `ok:false` with the setup stage code
  such as `restore`, `token`, `socket`, `role`; the failed standby is reaped
  and the pool logs only `standby activation failed stage=<stage>`). On
  success the pool hands off the worker (closes control pipes, stops tracking
  it), records `activated`, refills, and responds to the control client with
  the same summary plus `"ok":true,"mode":"warm"`. The activated worker is a
  fresh isolated context service: new process/session, new
  runtime-dir/socket (`0600`)/fresh auto-generated token (`0600`; or the
  explicit `--token-file` path), fresh workspace/context id/seq/state, and the
  unchanged v1 protocol/auth/roles/subscriptions/restore/Code/Dir behavior.
  It never retains a prior context (one-shot worker). On activation failure the
  pool returns the structured error and the client falls back cold.
- **Other pool control ops:** `{"op":"status"}` returns
  `{"ok":true,"type":"pool_status","protocol":1,"build_key":"...","pid":N,
  "pool_dir":"...","socket":"...","pool_size":N,"idle":N,
  "idle_pids":[...],"spawning":N,"activated":N,"max_pool_size":8}` (no
  secrets); `{"op":"shutdown","reason":"..."}` responds
  `{"ok":true,"shutdown":true,"build_key":"..."}` then shuts the pool down as
  above (idle standbys only). Unknown/invalid requests return structured
  `unknown_op`/`invalid_request`/`invalid_json`.
- **Warm launcher (`warm-launch.mjs`):** `node logic-go/
  warm-launch.mjs --runtime-dir DIR [--context-id ID] [--role
  ROLE] [--pool-dir DIR] [--bin PATH] [--socket PATH] [--token-file PATH |
  --token-env VAR] [--restore-file PATH] [--opencode-fixture FILE |
  --opencode-url URL] [--no-warm]` tries `activate` (rejects dev build/token-env
  before connecting, and on `version_mismatch` requests stale-pool shutdown),
  then always falls back to spawning a cold detached `--service socket`
  process. It prints one JSON summary line (`ok`, `mode:"warm"|"cold"`,
  `build_key`, `pid`, `socket`, `runtime_dir`, `token_file`, `context_id`,
  `role`, `fallback_reason` on cold; token-file is a path/null, never the
  secret). Cold fallback requires `--runtime-dir` for a predictable socket.
- **Metric (D9/D12):** cold = before spawning a fresh socket service → socket
  connect + `hello` + first `view` response; warm = before sending `activate`
  on a pre-connected pool connection (idle standby pre-spawned; caller startup/
  preconnect excluded) → pool handoff + fresh context setup + context socket
  connect + `hello` + first `view` response; restore = before spawning with
  `--restore-file` → socket connect + `hello` + first restored `view` (async
  Code/agent reattach separate). `warm-check.mjs` reports 5-run cold/warm/
  restore medians/maxes separately with cold stage breakdown
  (`TRICH_STAGE_FILE`), plus memory/idle-CPU/3-job host-load/cleanup checks.
  Warm budget ≤15 ms median / ≤25 ms max; measured headless container medians
  ~2.3–6.0 ms warm (max ~6.7) vs ~5–12 ms cold vs ~5–13 ms restore first
  frame across runs; under 3 synthetic host-load jobs warm ~8.5 ms.
- **Limitations:** socket service only (stdio stays cold); token-env/
  opencode-token-env skip warm; pool is local single-user (`0700`/`0600`, no
  extra auth beyond filesystem permissions), one pool per dir, 0..8 standbys
  one-shot; activated contexts outlive the pool by design; normal pool
  shutdown/quit/SIGTERM and standby EOF exit perform cleanup (a `SIGKILL`ed
  pool cannot reap reparented standbys/zombies if PID 1 does not). No
  canonical contract, protocol version, auth/role rule, or restore schema is
  changed by warm mode.

## Envelope

Every server line in v1 is a JSON object with:

- `"v": 1` — envelope/protocol version.
- `"type": "response"` for request replies, `"type": "event"` for subscription
  events. Clients distinguish interleaved events from replies by `type`.
- `"seq"` — the context's current mutation revision at emission time. Every
  response (success or error) and every event carries it.

Requests are JSON objects with `"op"` plus op-specific fields. Optional request
fields common to all v1 ops:

- `"v": 1` — optional envelope version, validated if present (any other
  version returns `unsupported_version`).
- `"id"` — optional string or number. Responses and errors echo it verbatim
  (numeric ids remain numbers; missing/null id is returned as `null`). A
  non-string/number id returns `invalid_id`.
- `"source"` and `"actor"` — optional **untrusted audit metadata** strings
  (for example `source: "test"`, `actor: "key"`, `"window"`, `"test"`, or
  `"agent:<session>"`). Values must be strings (otherwise `invalid_audit`);
  control characters (`< 0x20`, `0x7f`) are replaced with spaces, surrounding
  whitespace is trimmed, and the value is truncated to 128 bytes at a UTF-8
  rune boundary. Audit metadata is never used for authorization, never changes
  behavior, and is never written into canonical `.state`/`.frame`/`.trace`,
  `view`, or workspace files. When present, it is emitted separately as the
  response/event `"audit"` field:
  `{"source": "...", "actor": "..."}` (fields omitted if absent).

Typed framing example: a request response and subscription events can arrive in
any interleaving order, but a reply always has `type:"response"` and the echoed
`id`, while an event has `type:"event"`, `event:"update"`, and `subscriber`.

Error response shape:

```json
{"v":1,"type":"response","id":"req-7","ok":false,"code":"conflict",
 "error":"base_seq 0 is stale; current seq is 1","seq":1, ...}
```

Success response shape:

```json
{"v":1,"type":"response","id":"req-8","ok":true,"seq":2,"view":{...}}
```

Malformed JSON or non-object requests return `ok:false` with `id:null` and the
session stays alive. Unsupported/unknown ops and failed events also stay alive.
On a socket, a failed `hello` authentication closes that connection after the
error response is written (a new connection is required); other request errors
keep the connection open.

## `seq` mutation revision

`seq` starts at `0` and increments by exactly `1` for every accepted mutating
request (`open`, `apply`, `save`, `save-as`, `revert-buffer`, `close-buffer`,
`open-file`, `focus`, `tab`, `pane`, `history`, `view-scroll`, `open-dir`, `dir`,
`goto-home`, `goto-definition` (only on successful open), `definition` with
`open:true` (only on successful open), `code-prompt`, `code-steer`, `code-interrupt`,
`code-permission`, `code-question`) and for each accepted live external adapter
or async reattach event that changes external view state. Fixture initial
events are applied before serving on a fresh (non-restore) service (so a
fixture-driven service starts at the fixture's mutation count); on a restored
service replay is asynchronous after the restored `seq` and events advance it.
`restore-save`, `subscribe`, `state`/`view`, `hello`, `lifecycle status`,
`outline`, symbol queries (`symbol-at-point`, `definition`, `references`, `workspace-symbol`,
`symbol-cancel`, cancelled/timed-out/ambiguous/failed opens), `docker`
(list/details/cancel and deferred stop; all no-mutation), and reserved probes do not change `seq`. Failed ops, `base_seq` conflicts,
unauthorized ops (`capability_denied`), read-only view rejections,
unknown/reserved ops, `hello`,
`state`, `view`, `subscribe`, `lifecycle` status, and reserved
`attach`/`detach` probes do not change `seq`. Every successful mutation
response, every `state`/`view` response, and every subscription event carries
the resulting/current `seq`; `view.seq` equals the enclosing `seq`. The same
request stream in a fresh process produces the same `seq` sequence, state,
frame, and view.

## Roles and capability matrix (M3-T3)

Roles are enforced **server-side** per connection; requested roles are not
trusted. Known roles and their order are `read-only` < `edit` < `command`.
The service's `--role` is the maximum granted role; a socket client may request
a role up to that ceiling in `hello` (default: the ceiling; agent CLI defaults
to `edit`). A stdio connection keeps M3-T1 strict role behavior: requested
`role` (or omitted) must equal the service `--role` exactly, else
`role_mismatch`.

| Capability | `read-only` | `edit` | `command` |
| --- | --- | --- | --- |
| `hello`, `state`, `view`, `subscribe` | yes | yes | yes |
| `open`, `save`, `save-as`, `revert-buffer`, `close-buffer` | denied | yes | yes |
| `apply` key/type/resize/editor command events | denied | yes | yes |
| `apply` `["inject","shell",...]` / `["inject","lsp",...]` | denied | denied | denied (default-deny; no shell/LSP/clipboard capability exists) |
| `open-file`, `focus`, `tab`, `pane`, `history`, `view-scroll` | denied | yes | yes |
| `open-dir`, `dir` (listing operations), `goto-home`, `goto-definition`, `symbol-at-point`, `definition`, `references`, `workspace-symbol`, `symbol-cancel` | denied | yes | yes |
| `outline` (read-only Outline heading/fold-service query) | yes | yes | yes |
| `man`, `man-cancel` (bounded man page read/cancel) | yes | yes | yes |
| `vc`, `vc-cancel` (bounded async Git read/cancel + apply/GitHub mutations) | yes | yes | yes |
| `code-prompt`, `code-steer`, `code-interrupt`, `code-permission`, `code-question`, `code-session`, `code-row`, `code-config`, `attention` | denied | yes | yes |
| `restore-save` | denied | denied | yes |
| `lifecycle` (`status`, `quit`) | denied | denied | yes |
| top-level `quit` | denied | denied | yes |
| `docker` (list/details/cancel; host-window `docker` capability; stop deferred) | denied | yes (host window) | yes (host window) |
| `apt` (search/info/contents/install/remove; host-window `apt` capability; fixed argv-only helpers) | denied | yes (host window) | yes (host window) |
| reserved top-level `resize`, `set-point`, `scroll`, `attach`, `detach`, `propose` | `not_implemented` | `not_implemented` | `not_implemented` |

Notes:

- Unauthorized implemented ops return structured `{"ok":false,
  "code":"capability_denied","role":"...","op":"..."}` with no mutation and no
  `seq` change. Default-deny shell/LSP/clipboard injection returns
  `capability_denied` with `capability:"shell"|"lsp"` for every role (the core's
  recorded-effect inject event remains available only to direct v0/scenario
  compatibility paths, not authorization for a real shell/LSP capability).
- M3-T6 surface/layout/Dir/Code semantic ops require the `edit` role and are
  denied to `read-only` with `capability_denied` and no `seq` bump.
  `hello.denied_capabilities` lists `["shell","lsp","clipboard"]` for all roles;
  none of these capabilities is grantable in M3-T6.
- M7 editor query-replace (`A-%`/`A-%` or command `query-replace`,
  additive in core/service): prompts `query-replace-from` then
  `query-replace-to`, then active `query-replace` match confirmation
  (`y`/`Space` replace+advance, `n`/`Delete`/`Enter` skip, `a`/`!` replace all,
  `c`/`C-g`/`Escape` cancel); literal forward matching; canonical v0 outputs
  for existing scenarios unchanged.
- M6 editor keymap (additive in v1/service): search follows
  Electron Bred `mapSearch`: printable chars append to the query, Backspace
  removes the last rune, `C-s`/`C-r` repeat forward/backward with wrap, `C-w`
  adds the next word, Enter accepts at the match, and `C-g`/Escape cancel to
  SearchOrigin. Any other key/chord/command with a normal buffer/editor/global
  binding or `C-x` prefix ends search at the current match point (prompt
  inactive `minibuffer`/empty text, additive `search-exit` effect) and executes
  normally in the same event/response with coalesced net diffs; keys with no
  binding (e.g. `C-u`) are safe consumed no-ops that leave search active and
  do not edit the prompt. The additive `search-exit` command provides the
  keep-position exit used by host-owned key/prefix dispatch. Minibuffer prompt
  editing still supports Left/Right/Home/End/Delete/Backspace/C-u/C-w and
  insertion at cursor; `A-f`/`A-b` move by Electron-style word boundaries.
  Canonical v0 scenario state/frame/trace/workspace outputs remain
  byte-identical.
- Electron-Bred edit keys/commands (additive in core/v1 service):
  `A-d`/`A-d`/`A-Delete`/`A-Delete` (`delete next word`) and
  `A-Backspace`/`A-Backspace`/`A-BS`/`A-BS` (`delete previous word`) remove
  the next/previous token span (including intervening separators) into the
  bounded kill ring and report `"clipboard":{"action":"delete-word","text":...,
  "bytes":N}`; both are no-ops at BOF/EOF and reject entries over 256 KiB
  without mutation. `A-c`/`A-c`, `A-l`/`A-l`, `A-u`/`A-u` (`capitalize word`,
  `lowercase word`, `uppercase word`) case the next CodeMirror-style
  Word/Space/Other group (with `$` grouped as Other, not Trich token word), move
  point to group end, and skip undo/dirty changes when text is unchanged.
  `A-t`/`A-t` (`transpose words`) swaps adjacent token matches around point;
  `C-x t` (`transpose chars`) swaps Unicode runes with CodeMirror line-start/
  line-end newline behavior and is a no-op at BOF/EOF or with a non-empty mark
  (an empty mark tracks the new point). `A-=`/`A-=` (`count region`) is
  non-mutating and echoes
  `Region has <lines> lines, <words> words, <characters> characters` (characters
  are Unicode runes, words are token runs, no-mark region reports 0/0/0).
  `C-A-a`/`C-A-e` (`top level start`/`top level end`) move by the parser-free
  Electron line heuristic (empty lines and lines starting with space/tab are
  clear; command args are optional clear prefixes), preserving mark and leaving
  undo/dirty unchanged. All mutating commands take one undo snapshot, map an
  active mark through the replacement, preserve UTF-8/CRLF text, and keep the
  existing read-only/Code/Dir/role `capability_denied`/`read_only_view`
  rejection with no `seq` bump. Canonical v0 existing scenario fixtures remain
  byte-identical; the canonical state printer counts Unicode line width in
  UTF-16 code units like `contracts/sexpr.mjs` so Unicode states satisfy the
  contract check too.
- Contract scenario events and trace inputs accept bare `(save)` (save current
  path) as well as `(save "<relpath>")`; `contracts/validate.mjs` enforces this
  and `contracts/validator-check.mjs` covers valid/invalid forms.
- `apply` events of type `command` are the editor's core command vocabulary
  (movement, search, prompt, set-point, undo/redo, save/open, echo, and the
  headless quit flag) and are part of the `edit` role. They are editor events,
  not context lifecycle control: `["command","quit"]` only sets the core quit
  flag and leaves the context service running; context shutdown requires the
  command-role top-level `quit` or `lifecycle action:"quit"` op.
- Additive todo 134 transient echo clearing: `key`/`type`/`command`/`save`
  apply events clear a stale prior `core.Echo` (view `echo` / `echo:` status)
  after the handler runs unless that handler explicitly sets/reasserts a result
  echo (for example save `Saved`, count region, completion `word empty`/
  `That's all`), matching Electron Bred `Mess.echoMore('')` on user input; the
  clear is a normal `echo` diff old -> `""` and command feedback stays visible
  until the next input/command. Window/read-only views keep their existing
  `read_only_view` apply rejection semantics.
- The reserved `proposal`/`role:"proposal"` path is still unimplemented.
- **Path access policy (todo 075; supersedes M5-T7/M6-T13 confinement):**
  service `open`/`open-file`/`save`/`save-as`/`save-all`/`revert-buffer` and
  `apply` open/save events, `open-dir`, all `dir` actions (including
  navigation/watch/marks/bulk/meta/link), shell cwd, `workspace-search`
  roots, `vc` path/worktree discovery (git subprocess cwd/repo discovery and
  path arguments; symlinked directories resolved for lexical repo containment,
  outside-repo targets surface structured `outside_repository`, non-git
  directories `not_repository`), and `goto-definition` tag targets attempt absolute paths, `..`,
  and symlinks (including outside launch/buffer cwd and profile roots) with normal OS
  semantics; the OS permissions, filesystem mounts, and container mount
  selection (D25) decide success or structured failure. Configured profile
  roots are default search/index bases for symbol/candidate paths and
  `root_id`/`root_path` aliases, never security allow-lists; tag/source paths
  outside active roots are attempted the same way and surface structured
  `tag_path_escapes`/`tag_unreadable`/`tag_not_found`/OS errors without content
  or secret leakage. Syntactic safety still
  rejects empty/NUL/control bytes and drive-like prefixes; existing role/
  capability checks, token/secret redaction, bounded output/process caps,
  atomic temp+fsync+rename/no-overwrite/no-partial-copy behavior, conflict/
  stale-`base_seq` checks, symlink-swap guards, and canonical relative-path
  fixtures/contracts remain. The launch/buffer cwd and profile places/roots remain
  defaults/bases, not allow-lists; `@home`/`@samples` stay bounded read-only
  aliases; `Lstat` non-following scans and Dir async/queue budgets remain.
  Restore files still persist canonical relative paths and quarantine invalid/
  escaped per-entry restore input with safe diagnostics (never accepting or
  following escapes; malformed whole files still fail structurally); canonical
  editor state/frame unchanged. Non-UTF-8 request lines return `invalid_json` without mutation;
  pipelined socket requests after an auth-failure close are ignored. TOCTOU
  between check and operation remains (stdlib slice, no openat2).

## `hello` negotiation

Request:

```json
{"v":1,"id":"h1","op":"hello","protocol":"trich-context","protocol_version":1,
 "role":"edit","token":"<capability-token>"}
```

- `protocol` is optional; if present it must be `"trich-context"` (else
  `unsupported_protocol` with `supported_protocols:["trich-context"]`).
- `protocol_version` (alias `version`) is required and must be the integer `1`.
  Other integers return `unsupported_version` with `supported_versions:[1]`
  and, for `0`, a `legacy_v0` hint pointing at `--protocol-version 0`. A
  rejected hello does not crash the process; a later valid hello on the same
  connection can succeed (socket auth failure closes that connection).
- `token` is required when token auth is enabled (always on socket; optionally
  on stdio via `--token-file`/`--token-env`). Missing/empty token returns
  `auth_required`; wrong token returns `auth_failed` using constant-time
  comparison. Both are checked before role negotiation/context access and
  include no `state`/`frame`/`view`; on socket the connection is then closed.
- `role` is optional string; known roles are `read-only`, `edit`, `command`.
  On socket a requested role above the service ceiling (or any unknown role)
  returns `role_mismatch` with the service `role` and `allowed_roles` (roles up
  to the ceiling). On stdio strict mode a mismatch returns `role_mismatch` with
  `role` equal to the service role. The negotiated role is stored on that
  connection only.

Success response:

```json
{"v":1,"type":"response","id":"h1","ok":true,"seq":0,
 "protocol":"trich-context","protocol_version":1,
 "context":{"id":"ctx","role":"edit","max_role":"edit","transport":"stdio"},
 "auth":"none",
 "allowed_roles":["read-only","edit"],
 "capabilities":["hello","state","frame","view","open","apply","save",
                 "save-as","save-all","revert-buffer","close-buffer",
                 "subscribe","base_seq","audit","seq","typed-envelope",
                 "roles","lifecycle","quit","layout","surfaces",
                 "external-stream","listing","semantic-ops","opencode-adapter",
                 "code-config","restore","attention","dir-watch","view-window-v1",
                 "view-only-events","view-range","view-point","outline","man","vc","vc-cancel",
                 "symbol-navigation","builtin-buffers","docker","apt"],
 "denied_capabilities":["shell","lsp","clipboard"],
 "docker_access":{"granted":false,"actions":["list","details","cancel"],
                  "stop":{"granted":false,"policy":"deferred",
                          "reason":"owner_approval_required"}},
 "apt_access":{"granted":false,
               "actions":["search","info","contents","install","remove"],
               "mutating_actions":["install","remove"],
               "host_window_only":true},
 "surface_kinds":["editable","external-stream","listing"],
 "view_schema":1,
 "reserved_ops":["resize","set-point","scroll","attach","detach","propose"],
 "subscribe_queue_bound":4,
 "legacy_v0":{"flag":"--protocol-version 0",
              "note":"M2-T0 legacy JSONL op requests; default for --protocol stdio"}}
```

On a socket, `context.role` is the connection's negotiated role,
`context.max_role` is the service ceiling, `context.transport` is `"socket"`,
and `auth` is `"token"`. `allowed_roles` lists roles available at the ceiling.
The token is never echoed. Any non-`hello` op before a successful hello returns
`hello_required`. `hello` additively advertises `symbol-navigation` in
`capabilities`; `symbol-lsp` is appended only when the service has an
enabled/valid LSP server config and the connection is host-authorized (stdio
host connection or socket connection that presented the service `host_token`
as `hello.host_token`). `denied_capabilities` remains
`["shell","lsp","clipboard"]`; `apply`/`inject lsp` stays default-denied. See
"Opt-in LSP provider (todo 069)" below. `hello` also advertises the additive
`builtin-buffers` capability (todo 098): `surface_kinds` includes `"builtin"`
by default (before `markdown`/`processes`); a legacy
`capabilities:["processes"]`-only hello without `"builtin-buffers"` retains the
historical ordered list so the committed processes trace fixture stays
byte-identical, and requesting `"builtin-buffers"` adds it to
`negotiated_capabilities`. See "Persistent built-in surfaces (`builtin`,
additive todo 098)" below. `hello` additionally advertises the additive
`docker` capability (todo 135), accepts `"docker"` in `capabilities`, adds
`"docker"` to `negotiated_capabilities` iff requested and granted, and always
returns additive `docker_access` (`granted`, `actions`, deferred `stop`
policy); see "Docker container service backend (`docker`, additive todo 135)"
below. `hello` likewise advertises the additive `apt` capability, accepts
`"apt"` in `capabilities`, adds it to `negotiated_capabilities` iff requested
and granted, and returns additive `apt_access`
(`granted`/`actions`/`mutating_actions`/`host_window_only`); see "Native Apt
browser service backend (`apt`, additive)" below.

## Opt-in LSP provider (todo 069)

The layered symbol resolver (`SYMBOLS.md` §3/§7) can use a configured,
host-authorized language server as tier 0 (`lsp > index > tags > fallback`).
It is disabled by default and spawns no process unless profile/service options
explicitly enable allowlisted servers (no implicit PATH discovery; no startup
or unused work; no `seq` bump for queries).

Profile config (`trich-init/v1` profile `options`) keys:

```json
{
  "options": {
    "symbols.lsp": {
      "enabled": true,
      "servers": [
        {
          "id": "clangd",
          "languages": ["c"],
          "command": "/usr/bin/clangd",
          "args": ["--log=error"],
          "roots": ["root-0"],
          "env": {"LSP_SAFE_OPTION": "value"},
          "init_timeout_ms": 5000,
          "request_timeout_ms": 2000,
          "idle_stop_ms": 60000,
          "max_rss_bytes": 536870912
        }
      ]
    },
    "symbols.providers": ["lsp", "index", "tags", "fallback"]
  }
}
```

- `symbols.lsp.enabled` (bool, default false; flat `symbols.lsp.enabled` /
  `symbols.lsp.servers` forms also accepted), `servers` (max 16; invalid/
  duplicate entries ignored, invalid command/config never spawns), global
  `init_timeout_ms` (default 5000, range 1..15000), `request_timeout_ms`
  (default 2000, range 1..10000), `idle_stop_ms` (default 60000, range
  >=1000), `max_processes` (default/cap 4), `max_rss_bytes` (default 512 MiB),
  plus per-server overrides.
- Each server has safe `id` (`provider_detail:"lsp:<id>"`), `languages`
  (normalized aliases for C/Go/JavaScript/TypeScript/Python; empty/unknown
  ignored), explicit **absolute** `command` (relative paths, shell
  interpolation/concatenation metacharacters are rejected), `args` passed as
  separate argv entries (never a shell; max 32 entries/4096 bytes each),
  optional `roots` selectors (`root-0`.., `.`/`../` aliases, or absolute active
  root paths; empty = all active roots), optional safe `env` map (max 32 safe
  non-secret keys; secret/token/password-like inherited and configured names
  are dropped; service `TRICH_*`/token/secret env filtered like shell/man).
- `symbols.providers` (or `symbols.order`) may omit tiers to disable them
  (e.g. `["index","tags"]` disables LSP); relative order remains fixed
  `lsp > index > tags > fallback`. Default (option absent) enables all four;
  invalid entries are ignored and an unusable list falls back to the default.
  Reset by deleting the option (`trich-profile opt delete symbols.providers`).
- Supported server command examples (explicit absolute paths only; only the
  mock fixture and `/usr/bin/clangd` are provisioned in this container):
  C `/usr/bin/clangd --log=error`; Go `/usr/bin/gopls` (or configured path);
  JS/TS `/usr/bin/typescript-language-server --stdio`; Python
  `/usr/bin/pyright-langserver --stdio` or `/usr/bin/pylsp`; deterministic
  tests use `/usr/local/bin/node <logic-go>/fixtures/mock-lsp/server.mjs
  --mode ok|empty|unsupported|hang|crash|deny`. The mock fixture is test-only;
  `node logic-go/lsp-real-smoke.mjs` exercises `/usr/bin/clangd`
  (Debian clangd 14.0.6 here) with the same config and is optional, not part of
  `test.sh`.
- **Authorization:** `hello` advertises `symbol-navigation` always and
  `symbol-lsp` only when configured+enabled+host-authorized. Host stdio
  connections (or stdio test services) and socket connections presenting the
  service `host_token` (`hello.host_token`) are host-authorized for
  edit/command roles. Agent/container socket connections without the host
  token get `providers[lsp]="denied/not_host_authorized"` and never spawn or
  receive LSP candidates (lower tiers still answer). `inject lsp` remains
  default-denied and `denied_capabilities` is unchanged. `source`/`actor` are
  never authorization.
- **Lifecycle:** lazy spawn on the first eligible query for matching language/
  root, cwd at the requested/active root (origin root or `root_id` filter;
  workspaceFolders advertise all server-allowed active roots as default
  searches, not access allowlists). One bounded process group per
  server/root key, max 4 processes per context, max 2 restarts/minute,
  unhealthy backoff, idle stop, RSS cap; stdout stdio JSON-RPC only (stderr
  discarded, never logged). Initialize/capabilities then request-id-based
  `textDocument/definition`, `textDocument/references` (`includeDeclaration`),
  `workspace/symbol`; versioned `didOpen`/`didChange` carry accept-time
  unsaved buffer snapshots. Timeout/crash/disconnect/initialize failure kills
  the process group and falls back within the query deadline (provider state
  `timed_out/provider_timeout` or `failed/provider_error`); cancellation sends
  `$/cancelRequest` and returns `cancelled/query_cancelled` without fallthrough;
  `symbol-cancel` never bumps `seq`. Service quit/SIGTERM gracefully sends
  `shutdown`/`exit` then kills the process group (including grandchildren)
  within bounded wait; no temp files/sockets.
- **Mapping/bounds:** response size 4 MiB, header 64 KiB, result items 512,
  name/scope bounded like §2.1; LSP SymbolKind numbers map to the §2.1 allowlist;
  range positions convert UTF-16 to 1-based line/UTF-8 rune columns using
  document text; candidates use `provider:"lsp"`, safe server id detail,
  confidence base 90 and deterministic ranking; active-root paths use safe
  work-root-relative paths, outside-root/absolute/`..`/symlink target URI
  attempts follow 075 (no app-level root confinement rejection; attempted
  relative/absolute paths returned as permitted, normal OS errors when
  denied, no secrets/content). JSON-RPC errors (including ContentModified/
  ServerCancelled), partial `{items}` results, malformed frames and truncated
  arrays fall back cleanly. Provider statuses/reasons stay within the §1.4
  tokens; responses/logs never include argv/env/stderr/query text/root
  absolute paths/secrets.
- **Observability/checks:** accepted symbol responses carry the existing
  `providers[]` states and additive limits keys `max_lsp_processes`,
  `max_lsp_servers`, `max_lsp_message_bytes`; `lifecycle status` adds safe
  `symbol_lsp:{configured,enabled,servers,processes}` counts only (no paths/
  argv/env). Stage 60 `symbol-lsp-check.mjs` covers unconfigured/lazy/perf,
  mock modes, unsaved didOpen/didChange, fallback/security/path attempts/
  env-redaction, timeout/cancel/restart/RSS/idle-stop/process-group cleanup,
  and SIGTERM; Go `lsp_test.go` covers config/validation/URI-mapping/unit and
  mock service flows.

## Symbol workspace options, cache, and omnisearch handoff (todo 070)

Symbol provider/cache options use the existing profile option layers
(`defaults < global opt < global init < profile opt < profile init`); option
values are never logged or included in lifecycle diagnostics, and deleting a
key resets to the lower layer/default.

| Option | Type/default | Behavior |
| --- | --- | --- |
| `symbols.providers` (alias `symbols.order`) | array of tier ids; default all four | Enables/disables tiers while preserving fixed relative order `lsp > index > tags > fallback`; unknown entries are ignored, invalid/unusable lists fall back to default. |
| `symbols.lsp` / flat `symbols.lsp.*` | struct / flat keys; disabled default | Opt-in host-authorized LSP server config per the section above; invalid servers are ignored without spawning; `symbols.lsp.enabled=false` or omitting `lsp` from `symbols.providers` disables the tier. |
| `symbols.cache.enabled` (or `symbols.cache: {"enabled": bool}`) | bool; default `true` | `false` keeps the live index in memory only: no cache directory creation/read/write; queries still work, stale/prune/cleanup diagnostics stay count-only. |

Cache lifecycle is lazy (no cache read/write/index work at startup, warm,
restore, or when symbols are unused). Per-context caches are SQLite databases
(`<context>.db`, schema/version/provider metadata plus one row per source file)
written with per-file upserts/deletes instead of whole-file JSON rewrites;
corrupt, version/schema-mismatched, or oversized regular cache files are
discarded without following symlinks; stale temp files (`.`-prefixed `.tmp`
older than one hour), legacy `.json` caches, and over-budget
least-recently-used context files are pruned deterministically; deleted/renamed
source entries are pruned from the index and the next cache write. `lifecycle status` exposes additive safe
`symbol_index:{active,revision,files,symbols,bytes_scanned,truncated,
cache_enabled,cache_warm,cache_removed,skipped?}` counts only (no absolute
paths, option values, source, query text, or secret/token data).

The gvmd+gvm-libs cross-repo workspace recipe (profile `root()`/declarative
`roots` via `trich-profile-config`, safe root/root-path display, cross-root
definition/references, save/restore, provider coverage/fallbacks, and the 075
security boundary) is documented in `README.md` and the multi-root fixture
`fixtures/symbols/gvmd-gvm-libs/`. The stable headless query surface,
internal `SymbolProvider`/candidate contract, and deterministic fixture
snapshot (`fixtures/symbols/gvmd-gvm-libs/expected-workspace-symbols.json`)
for a future omnisearch queue are specified in
[`OMNISEARCH-HANDOFF.md`](OMNISEARCH-HANDOFF.md); no omnisearch UI is built.

## Operations (v1)

| `op` | Required role | Mutating | Fields | Behaviour |
| --- | --- | --- | --- | --- |
| `hello` | — | no | `protocol?`, `protocol_version`, `role?`, `token?`, `capabilities?`, `view_schema?` | Negotiate v1/auth/role/capabilities/context; optional `view-window-v1`/`view-only-events`/`view_schema:2` selects negotiated windowed view v2 (legacy `view_schema:1` default). |
| `state` | read-only | no | — | Return `state` (exact canonical `.state` bytes as a string), `frame` (exact canonical `.frame` bytes), and `view`. |
| `view` | read-only | no | — | Return structured `view` snapshot only (windowed if v2 negotiated). |
| `view-range` | read-only | no | optional target (`view`/`session`/`path`/`dir`; default focused/current), `start_line?` (0-based, default 0), `count?` (default 64, capped 256) | Bounded explicit nonvisible line range for windowed hosts: returns `{ok,view_id,kind,title,start_line,lines,line_count,content_revision,limits,truncated?,truncated_lines?,truncated_window?}` with the same 256KiB/4KiB display caps; allows read-only. Shell/compile output ranges reflect the current editable output text (including user edits) via the output line cache. |
| `view-point` | read-only | no | optional target (`view`/`session`/`path`/`dir`; default focused/current), `line` (required 0-based global line, non-negative int 0..1073741824), `col?` (0-based display cell, non-negative int 0..1073741824, default 0) | Read-only click mapping for editable views and editable shell/compile output views (legacy or windowed): returns `{ok,view_id,line,col,offset,line_start,line_end,line_count,content_revision}` with exact host `offset_for_text`/`expand_line` display-cell semantics (8-column tab stops; click inside a tab stays before the tab unless `col` reaches the tab end; control/C0 and each UTF-8 rune/lead step including invalid bytes = 1 cell; past EOL clamps to `line_end`; past EOF clamps to `len(text)` matching `offset_for_text` and reports the last line). Uses the line index/`lineSlice` O(log N + line bytes) with no full-text copy/scan; never increments `seq`, mutates state/files, or publishes an event. External/listing/Markdown/builtin/processes targets return `read_only_view` with view metadata (`view_id`/`kind`/`op`/`editable:false`); missing/negative/overflow/absurd (>1073741824) params return `invalid_request`; allows read-only. Output view-point works for read-only roles and reports the transient output buffer offsets. |
| `outline` | read-only | no | optional target (`view`/`session`/`path`/`dir`; default focused/current), optional `action` (`foldable` default/only), optional `line` (0-based global line; default current point line for editable view) | Read-only Bred `ext/outline` fold-service query for an editable view (legacy or windowed): heading lines match `^(\*+)\s` (JS whitespace); a heading folds when one or more following lines occur before the next same/shallower heading (the trailing empty line from a final newline is not content). Returns `{ok,view_id,line,heading_level,foldable,line_count,content_revision}` plus, when foldable, `from_line`/`from_offset`/`to_line`/`to_offset` (heading line end through last included line end; native byte offsets, matching Bred `{from,to}` for ASCII; line numbers match Bred). `heading_level` is 0 for non-headings and still reported for unfoldable headings. Missing/negative/non-int/out-of-range `line` or unsupported `action` returns `invalid_request` (`no_mutation:true`, `line_count` for out-of-range); non-editable views return `read_only_view` metadata; allowed for read-only roles; never bumps `seq`, mutates state/files, or publishes events. |
| `man` | read-only | no | `page` (safe lowercase token string), optional `section` (1..9 with optional lowercase suffix, string or int), optional `timeout_ms` (1..30000, default 5000) | Bounded async read-only system man page render via `man -w`/`man -Tutf8 -P cat` (separate args, no shell): returns structured plain text/lines/title/section/path/sections/links plus caps/status flags (`ok:true` for ok/timed_out/cancelled); structured `invalid_request`/`not_found`/`man_ambiguous`/`man_failed` errors; never bumps `seq`, publishes events, mutates buffers/views, or persists to restore. |
| `man-cancel` | read-only | no | optional `man_id` (assigned `man-N`) or `request_id` (original request id, string or number); neither cancels all in-flight reads for this client | Cancel matching running `man` reads owned by the calling client; responds `{ok,cancelled,cancelled_count,man_ids}`; unknown explicit target returns `not_found`; the cancelled read still receives one `ok:true` response with `cancelled:true,status:"cancelled"`. |
| `docker` | edit (host-window `docker` capability) | no (read-only; stop deferred) | `action?` (`list` default, `details`, `stop`, `cancel`), `container?`/`container_id?` (strict 1..64 byte `[A-Za-z0-9][A-Za-z0-9_.-]*` ref for details/stop), `timeout_ms?` (1..30000, default 5000), `docker_id?`/`request_id?` for cancel | Additive host-window-only bounded Docker container service backend for Bred Containers/Details (companion host UI todo 136). List uses exact `ps --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}'`; details uses `ps --no-trunc --filter id=<ref> --format` seven Bred fields; stop validates ref then always returns deferred `capability_denied` (`capability:"docker-stop"`, `policy:"deferred"`, `reason:"owner_approval_required"`, `no_mutation:true`, no runtime invocation/mutation) pending owner approval; cancel kills matching running runtime process groups. No shell/no user args/formats/filters; filtered non-secret env; stdout 256 KiB/stderr 8 KiB never returned, rows <=256, columns sanitized/redacted/bounded; reuses `--opencode-runtime-kind auto|docker|podman`; structured `invalid_request`/`invalid_container`/`not_found`/`capability_denied`/`runtime_unavailable`/`docker_unavailable`/`event_failed`; async off-loop max 4 jobs; no `seq` bump/events/views/restore/state mutation; never logs/returns container rows/secrets/env/raw stderr. See "Docker container service backend (`docker`, additive todo 135)" below. |
| `apt` | edit (host-window `apt` capability) | yes (creates/reuses transient `output` view; no file/system mutation on read actions) | `action?` (`search` default, `info`, `contents`, `install`, `remove`), `term?` (search term 1..128 printable bytes for `search`), `package?` (strict 1..128 byte apt package name; alias `name`; required for info/contents/install/remove), `timeout_ms?` (1..300000, default 30000), `open_in?:"current"\|"split"` (default current), `orientation?:"vertical"\|"horizontal"` (default vertical) | Additive host-window-only Apt browser backend (native host keys/commands/open-file routing). Fixed argv-only commands, no shell: `apt-cache search <term>`, `apt-cache show <pkg>`, `dpkg --listfiles <pkg>`, `sudo -n apt-get install --yes <pkg>`, `sudo -n apt-get remove --yes <pkg>`. Creates/reuses editable transient `output` views with surfaces `apt-search`/`apt-info`/`apt-contents`/`apt-install`/`apt-remove` and titles `Apt Search Result: <term>` / `Apt Info: <pkg>` / `Apt Contents: <pkg>` / `Apt Install: <pkg>` / `Apt Remove: <pkg>` (empty output starts at point line 0; no `$` echo line), placing in the active pane or split; reuses same surface+subject idle view and rejects running duplicate `event_failed`; max 4 concurrent output jobs. Filtered non-secret child env (PATH/HOME/USER/LOGNAME/TMPDIR/TZ plus fixed `LC_ALL=C`/`LANG=C`/`DEBIAN_FRONTEND=noninteractive`/`APT_LISTCHANGES_FRONTEND=none`/`NEEDRESTART_SUSPEND=1`), 64 KiB capped output, process-group timeout/cancel/shutdown (`shell-interrupt` cancels), ANSI/control stripped and capability token redacted from apt output. Structured `invalid_request` reasons (`missing_search_term`/`empty_search_term`/`invalid_search_term`/`missing_package`/`invalid_package`/`invalid_action`), `capability_denied` (`capability:"apt"`, `reason:"capability_required"|"host_window_required"`, `no_mutation:true`), `event_failed`; no shell re-run of apt subjects (`shell-run action:"rerun"` rejects apt views); errors never bump `seq`/create views/change files; successful request bumps `seq`/publishes and returns `action`/`surface`/`view`/`view_id`/`apt` metadata. Restore preserves only apt surface identity/generic title with cleared transient output/command/no rerun. See "Native Apt browser service backend (`apt`, additive)" below. |
| `vc` | read-only (except edit/command `apply`) | yes for `apply` only | `action` (`info`/`status`/`log`/`diff`/`show`/`apply`), optional `path` (work-relative, absolute, `..`, or symlink path attempt; default active view target: editable file parent/repo, Dir listing path, Code worktree, output cwd, markdown source, else workspace root), optional `mode` (`head`/`unstaged`/`staged`, diff default `head`), optional `scope` (`file` default, `worktree`/`all`, `branch`; `commit` accepted for show; diff/show only), optional `untracked` bool (diff default true), optional `commit` (safe ref/hash, show only, default `HEAD`), optional `format` (`full` default or `one-line`, log only), optional `search` (bounded `-S` pickaxe term, 1..128 printable bytes, log only, never echoed/logged), optional `range` (safe ref or `A..B`/`A...B` range, <=128 bytes, log only; e.g. `main..HEAD`), optional `limit` (log commits 1..500; omitted = all commits up to the 500-commit/256KiB/4000-line safety cap, explicit value caps and sets `truncated` with a marker), optional `timeout_ms` (1..30000, default 5000), optional `base_seq` | Bounded async read-only VC/Git read via argv-exec `git` (no shell; filtered env; `--no-pager --no-ext-diff --no-textconv --no-color`; bounded process group). `info` returns repository branch/HEAD/upstream/detached/no_head/dirty summary, staged/unstaged/untracked/conflicted counts, and configured remote **name** only (never remote URLs/userinfo/credentials); `status` returns branch + changed files with index/worktree status codes and state (`staged`/`unstaged`/`staged+unstaged`/`untracked`/`conflicted`); `log` returns full (default) or one-line bounded commit data + pre-rendered log rows or status `no_head`: `commits[]` (`hash`, `full_hash`, `author`, `date`, `subject`, plus full-only bounded `refs`, `body_lines[]` and `body_truncated`), `log_lines[]` (`kind` in `commit-hash`/`refs`/`author`/`date`/`blank`/`subject`/`body`/`separator`/`oneline`/`truncated`, bounded `text`, `commit` index or -1), parallel `lines[]`/`line_kinds[]`, `format`, `search` bool, `range`, bounded by 500 commits, 256 KiB output, 4000 rows/512 bytes per row, 32 body lines/200 bytes each with visible truncation marker; `diff` returns bounded unified diff lines + parallel `line_kinds`, hunks with old/new ranges (`old_start`/`old_lines`/`new_start`/`new_lines`), `header`, `line`, `open_line`, `original_line`, and `action:"open-file"`, plus `binary`/`large`/`empty`/`truncated` flags and a bounded truncation marker. `scope:"file"` preserves single-file/subtree explicit behavior; `scope:"worktree"` (plain `vc equal`) diffs unstaged tracked files (worktree vs index, staged-only excluded) plus non-ignored untracked files with large-untracked skip notes and complete-file truncation; `scope:"branch"` (universal-argument equal) diffs working tree against `merge-base origin/main HEAD` with index fallback; `show` returns a bounded commit patch (`git show --no-prefix`) for `<`/`>` log navigation. Additive fields `scope`, `commit`, `commit_short`, `base`, `format`, `search`, `range`, `applied`, `reverse`, `log_lines`, `log_line_count`, `untracked_skipped`, per-hunk `path`, per-file `hunks`/`binary`/`large`, and `limits.max_tree_output_bytes`/`limits.max_untracked_bytes`/`limits.max_apply_bytes`/`limits.max_log_lines`/`limits.max_commit_body_lines`/`limits.max_search_bytes`/`limits.max_range_bytes`. `apply` is a bounded single-hunk mutation (`hunk`/`old_start`/`new_start`/`reverse`) available to edit/command roles; reconstructs a fresh diff for the path/scope, returns `already_applied` on reverse-check success, rejects `stale_hunk`/`unsaved_buffer`/`apply_failed` with `no_mutation:true`; read-only remains `capability_denied`; other mutations remain unsupported. Runs off the serialized loop with 4-job bound; structured errors `invalid_request`/`invalid_path`/`not_repository`/`outside_repository`/`not_found` (show missing commit)/`vc_failed`/`git_unavailable`/`event_failed`; git stderr/raw file contents/remote URLs/credentials/token and invalid search/range values are never logged or returned in errors; search terms are never echoed in responses or logs (only `search:true`). Never bumps `seq`, publishes events, mutates Git/buffers/views/files, or persists to restore. Read-only role allowed for read actions and denied `apply`; other mutating actions (`revert`/`stage`/`unstage`/`commit`/`reset`/`push`/`pull`/`stash`/`checkout`/`branch`/`merge`) return `capability_denied` for read-only and `unsupported` (`no_mutation:true`) for edit/command. Stale `base_seq` returns `conflict` with no job. |
| `vc` | read-only (except edit/command `apply` and GitHub mutations) | yes | `action` (`info`/`status`/`log`/`diff`/`show`/`apply`/`annotate`/`branch`/`stash`/`hub`/`prs`/`hub-json`/`prs-json`/`hub-thread-json`/`hub-pr-json`/`pr-show`/`pr-diff`/`release-show`/`issue-show`/`discussion-show`/`hub-mark-read`/`hub-mark-done`/`pr-branch`/`review-info`/`review-prepare`), optional `path` (work-relative, absolute, `..`, or symlink path attempt; default active view target: editable file parent/repo, Dir listing path, Code worktree, output cwd, markdown source, else workspace root), optional `mode` (`head`/`unstaged`/`staged`, diff default `head`), optional `scope` (`file` default, `worktree`/`all`, `branch`; `commit` accepted for show; diff/show only), optional `untracked` bool (diff default true), optional `commit` (safe ref/hash or `stash@{N}`, show/apply display only, default `HEAD`), optional GitHub params `owner_repo` (`owner/repo`), `number` (1..1e9), `branch` (<=128 bytes), `tag` (<=128 bytes), `thread_id` (`[A-Za-z0-9_-]{1,64}`), `all` bool (notifications `all` override), optional `format` (`full` default or `one-line`, log only), optional `search` (bounded `-S` pickaxe term, 1..128 printable bytes, log only, never echoed/logged), optional `range` (safe ref or `A..B`/`A...B` range, <=128 bytes, log only; e.g. `main..HEAD`), optional `limit` (log commits 1..500; omitted = all commits up to the 500-commit/256KiB/4000-line safety cap, explicit value caps and sets `truncated` with a marker), optional `timeout_ms` (1..30000, default 5000), optional `base_seq` | Bounded async read-only VC/Git read via argv-exec `git` (no shell; filtered env; `--no-pager --no-ext-diff --no-textconv --no-color`; bounded process group). `info` returns repository branch/HEAD/upstream/detached/no_head/dirty summary, staged/unstaged/untracked/conflicted counts, and configured remote **name** only (never remote URLs/userinfo/credentials); `status` returns branch + changed files with index/worktree status codes and state (`staged`/`unstaged`/`staged+unstaged`/`untracked`/`conflicted`); `log` returns full (default) or one-line bounded commit data + pre-rendered log rows or status `no_head`: `commits[]` (`hash`, `full_hash`, `author`, `date`, `subject`, plus full-only bounded `refs`, `body_lines[]` and `body_truncated`), `log_lines[]` (`kind` in `commit-hash`/`refs`/`author`/`date`/`blank`/`subject`/`body`/`separator`/`oneline`/`truncated`, bounded `text`, `commit` index or -1), parallel `lines[]`/`line_kinds[]`, `format`, `search` bool, `range`, bounded by 500 commits, 256 KiB output, 4000 rows/512 bytes per row, 32 body lines/200 bytes each with visible truncation marker; `diff` returns bounded unified diff lines + parallel `line_kinds`, hunks with old/new ranges (`old_start`/`old_lines`/`new_start`/`new_lines`), `header`, `line`, `open_line`, `original_line`, and `action:"open-file"`, plus `binary`/`large`/`empty`/`truncated` flags and a bounded truncation marker. `scope:"file"` preserves single-file/subtree explicit behavior; `scope:"worktree"` (plain `vc equal`) diffs unstaged tracked files (worktree vs index, staged-only excluded) plus non-ignored untracked files with large-untracked skip notes and complete-file truncation; `scope:"branch"` (universal-argument equal) diffs working tree against `merge-base origin/main HEAD` with index fallback; `show` returns a bounded commit patch (`git show --no-prefix`) for `<`/`>` log navigation (stash refs use `git stash show -p`). `annotate` runs `git annotate --line-porcelain` for the target file and returns bounded rendered lines (`hash author date content`). `branch` returns bounded `git branch --all` rows; `stash` returns bounded `git stash list` rows. GitHub actions return `web_rows[]` (`id,type,owner_repo,repo,number,pr_num,issue_num,tag,state,pr_state,branch,author,approved_by,reason,subject,updated,url,comments`) plus rendered lines or `text` lines for PR/release/issue/discussion/JSON views; `pr-diff` returns bounded diff lines/hunks with `scope:"pr"`; `review-info` returns branch/owner/PR data; `review-prepare` verifies/updates refs and returns the review prompt text. GitHub mutations `hub-mark-read` (PATCH), `hub-mark-done` (DELETE), `pr-branch` (fetch/checkout in `core.vc.github.pr.dirs` dir), and `review-prepare` require edit/command role (read-only `capability_denied`). GitHub token comes from profile option `core.vc.github.token`; errors/body/token/URL are never logged. Additive fields `scope`, `commit`, `commit_short`, `base`, `format`, `search`, `range`, `applied`, `reverse`, `log_lines`, `log_line_count`, `untracked_skipped`, per-hunk `path`, per-file `hunks`/`binary`/`large`, and `limits.max_tree_output_bytes`/`limits.max_untracked_bytes`/`limits.max_apply_bytes`/`limits.max_log_lines`/`limits.max_commit_body_lines`/`limits.max_search_bytes`/`limits.max_range_bytes`. `apply` is a bounded single-hunk mutation (`hunk`/`old_start`/`new_start`/`reverse`) available to edit/command roles; reconstructs a fresh diff for the path/scope, returns `already_applied` on reverse-check success, rejects `stale_hunk`/`unsaved_buffer`/`apply_failed` with `no_mutation:true`; read-only remains `capability_denied`; other mutations remain unsupported. Runs off the serialized loop with 4-job bound; structured errors `invalid_request`/`invalid_path`/`not_repository`/`outside_repository`/`not_found` (show missing commit)/`vc_failed`/`git_unavailable`/`event_failed`; git stderr/raw file contents/remote URLs/credentials/token and invalid search/range values are never logged or returned in errors; search terms are never echoed in responses or logs (only `search:true`). Never bumps `seq`, publishes events, mutates Git/buffers/views/files, or persists to restore. Read-only role allowed for read actions and denied `apply`/GitHub mutations; unsupported local mutation action names (`revert`/`stage`/`unstage`/`commit`/`reset`/`push`/`pull`/`stash`/`checkout`/`branch`/`merge`) still return `capability_denied` for read-only and `unsupported` (`no_mutation:true`) for edit/command because local mutations run through host `shell-run` (Bred parity). GitHub failure codes: `github_token`, `github_auth`, `github_not_found`, `github_http`, `github_too_large`, `github_failed`, `vc_need_dir`, `vc_dirty`, `vc_fetch_failed`, `vc_checkout_failed`. Stale `base_seq` returns `conflict` with no job. |
| `vc-cancel` | read-only | no | optional `vc_id` (assigned `vc-N`) or `request_id` (original request id, string or number); neither cancels all in-flight `vc` jobs for this client | Cancel matching running `vc` requests owned by the calling client; responds `{ok,cancelled,cancelled_count,vc_ids}`; unknown explicit target returns `not_found`; the cancelled original request still receives one `ok:true` response with `cancelled:true,status:"cancelled"` after the git process group is killed. |
| `builtin` | edit | yes (`open`/`focus`/`select`/`update`) | `action` (`open` default, `focus`, `select`, `update`); for open/focus: `surface` (canonical built-in surface token, also accepted as `builtin`), optional `open_in:"current"\|"split"`, `orientation:"vertical"\|"horizontal"`, `replace?` bool; for select: target `view` or `surface` (default focused built-in), optional bounded `cursor` (0..1000000), `selected` (<=128 bytes control-free string), `line_count` (0..1000000), `base_seq`; for update (surface `code-new` only): target `view` or focused code-new, optional `draft` (<=2048 bytes UTF-8/control-free except newline/tab), `draft_cursor` (0..2048), `focus` (`title`/`mounts`), `mount_cursor`/`mount_scroll` (0..1000000), `initial_prompt` bool, `mounts_set` bool, `mounts` (<=64 safe path strings <=1024 bytes), `agent` (<=64 control-free string), `thinking` (`mid`/`full`/`zen`), `provider`/`model` (control-free strings <=128 bytes), `variant` (control-free string <=64 bytes), `base_seq` | Additive todo 098 persistent built-in surface lifecycle op. Opens/focuses the singleton service-owned record for `surface` in `about, options, samples, man, buffers, describe, describe-command, describe-bindings, messages, vc, search, test-buf, code-sessions, attention` (`describe-buffer`/`describe-cmd` aliases normalize; `attention` is back-compat surface token for Code Overview, alias `code-overview`, title `Code Overview`) with `kind:"builtin"`, canonical title/mode `"read-only"`/restore policy metadata; re-running reuses/focuses the existing record (never duplicates) preserving live per-view selection state and per-pane scroll; `open_in:"split"` duplicates the same view ID into a new pane with independent pane scroll; `replace:true` replaces the active pane's view (keeping the previous view in the MRU ring). `code-new` is the additive multi-instance builtin surface (`New Code Session`): `open` always creates a fresh separate draft view (unique view id/current_dir), multiple live drafts coexist in ring/layout/restore/Buffers list; `update` mutates bounded draft/mount/focus/initial-prompt state (`changed:false`, no seq/publish when unchanged; invalid fields `invalid_request` no mutation). `select` updates live-only bounded cursor/selected/line_count state (`changed:false`, no seq/publish when unchanged). Returns `ok, action, surface, kind, title, mode, restore_policy, view_id, created, reused, focus, pane, builtin:{surface,mode,restore_policy,cursor,selected?,line_count?,draft?,draft_cursor?,mounts?,mounts_set?,focus?,mount_cursor?,mount_scroll?,initial_prompt?}, view`; structured errors `invalid_request`/`builtin_not_found`/`view_not_found`/`event_failed`/`conflict`/`capability_denied` with `no_mutation:true` (no seq/event on errors). Host-rendered content is never stored/returned by the service (host slice 118), except bounded code-new draft state. |
| `markdown` | edit | yes | `action` (`open` default, `render`/`view`/`rich`, `edit`, `reload`/`revert`), `path?` (open/path override), optional `open_in:"current"\|"split"`, `orientation:"vertical"\|"horizontal"`, `replace?` bool, `view?` target (edit/reload), `base_seq` | Open or operate on the additive read-only rendered Markdown view (`kind:"markdown"`, `surface:"markdown"`, `title:"Rich: <file>"`). `open` renders a markdown source path through the normal layout/tab/pane placement rules; `render`/`view`/`rich` renders the focused editable markdown buffer (using its current buffer text, including unsaved edits) into a markdown view and preserves the editable buffer/view; `edit` opens or switches to the editable source buffer for the same path (reusing an existing buffer/view and preserving unsaved edits/focus); `reload`/`revert` re-reads the source file from disk and re-renders. Uses normal path-attempt syntax policy; bounded source bytes/lines/caps with deterministic fallback (`status:"fallback"`, `reason:"too_large"`/`"binary_file"`) or `missing`/`error`; source contents are never logged or persisted in restore. Returns `ok,action,view,view_id,kind,path,title,status,reason,line_count,links,anchors,truncated`; edit returns `view_id` of the editable view plus `source_view_id`. Read-only roles are denied. |
| `markdown-link` | edit | yes (anchor/relative open) / no (external) | `view?` (default focused markdown view), `index` or `link_index` (0-based rendered link), or `line`+`col?` (0-based rendered line/display col), optional `open_in`, `orientation`, `replace?`, `base_seq` | Activate one rendered Markdown link span. `external` (`http`/`https`/`mailto`) returns `ok:true,action:"external",scheme,url,kind,...` with no `seq` bump/publish (host opens via argv-only browser path); `anchor` (`#slug`) resolves heading anchors and scrolls the view pane (`action:"anchor",anchor,target_line,scroll_y,scrolled,seq++/publish`); `file` relative links resolve inside the source directory/workspace or `@samples`, render markdown targets (`action:"open-markdown"`), open editable targets (`action:"open-file"`), and honor optional `#anchor`; absolute/`..`-escaping/control/drive targets return `link_escape`, missing targets `link_not_found`, unsupported schemes `link_unsupported`, missing anchors `anchor_not_found`, all with `no_mutation:true`, no `seq`/publish. External URLs are returned, never shell-interpolated. |
| `compare` | edit | yes (`open` creates a view; `goto` switches/focuses a source view and updates point only; `no_mutation:true` on errors/no-change) | `action?` (`open` default, `goto`); for `open`: `a?` (source view id/buffer id/name; default focused view), `b` (second text view id/buffer id/name; required), `base_seq`; for `goto`: optional `view` (compare view; default focused/active compare), `line?` (0-based compare patch row, default 0), `other?` bool (default false), `base_seq` | Native buffer comparison equivalent of Bred `js/compare.mjs` (GAP-02). `open` compares two editable/text buffers (editable documents or transient output text) with a bounded Myers line diff, context 3, jsdiff-compatible unified two-file patch lines (separator/header/hunk lines, `\ No newline at end of file` when applicable) rendered into a read-only `kind:"compare"`/`surface:"compare"` view titled `Compare: <nameA> ↔ <nameB>` with `modes:[patch,view,equal,compare]`, `a`/`b` source refs, `line_count`, `hunk_count`, `line_kinds`, `truncated`, `read_only:true`; source buffers are never mutated (text/undo/modified unchanged). Equal texts return `ok:true,identical:true,changed:false,message:"Compare: buffers are identical",no_mutation:true` with no new view/seq bump. Non-text/missing sources return structured `not_text_buffer` (`message:"Compare: not a text buffer"`) or `view_not_found` with `no_mutation:true`; oversized input/diff returns `diff_too_large`. `goto` maps a patch row to its source side/line using the nearest preceding unified hunk header (old/new starts, optional counts; `-` → A, `+`/context/header → B, Bred `linesAt` semantics), switches the active pane to the source view at that line (`other:true` focuses the next pane or splits horizontally, matching `Pane.nextOrSplit`), clamps/reveals the line, and returns `side` (`a`/`b`), 1-based source `line`, `target_view`, `target_buffer`, `pane`, `pane_count`, `focus`, `other`, `changed:true`, `view`; header/no-hunk/out-of-range rows return `ok:true,changed:false,message:"No change on this line",no_mutation:true` with no seq bump; missing source returns `view_not_found`; non-compare explicit view returns `not_compare_view`. `compare` is edit-role; compare views support focus/bury/pane split/close/history/ring and `view-range`/`view-point` read-only behavior; restore persists only source buffer names (`compare:{a,b}`) and rebuilds diff lines on load (diff text/source content never persisted). |
| `shell-open` | edit | yes (creates/focuses/restarts the singleton interactive `output`/`shell` view) | optional target (`view`/`pane`/`session`; default active view for cwd), optional `base_seq` | Additive persistent interactive Shell buffer (GAP-03 shell half; Bred `js/shell.mjs` `shell`). Opens one singleton editable transient `kind:"output"`/`surface:"shell"` view titled `Shell` with `output.interactive:true` and a live persistent `/bin/sh` process (stdin/stdout/stderr pipes, `Setpgid`, filtered `shellEnv()`, workspace-confined cwd normalized to work-root-relative when inside; cwd override field rejected). Live view reuse focuses the existing view without restart (`reused:true,started:false`); exited/restored view restarts a fresh shell clearing transient output/keeping live history (`reused:true,started:true`). Prompt line `$ ` is buffer text; point starts at end. Returns `view`, `view_id`, `shell`, `reused`, `started`. |
| `shell-input` | edit | yes (`seq++`/publish on successful input/history/clear/rerun; no mutation on errors/blank Enter) | `action?` (`enter` default / `input` / `run`, `history`, `previous`, `next`, `clear`, `rerun`), optional `view` (default focused interactive shell), optional `input` (single-line string for explicit submit, <=4096 bytes, no NUL/CR/LF), optional `direction:"previous"\|"next"` for history, optional `base_seq` | Interactive Shell input/history/clear/rerun. `enter` (with no `input`) derives the command from the current editable prompt line (must be the last prompt line; strips `$ ` and trims); explicit `input` replaces/echoes the prompt line. Empty input leaves a fresh `$ ` prompt with `submitted:false`. Submitted commands write `input+"\n"` plus a control-char-framed completion marker carrying `$?` and `$PWD`; `output.busy:true`, `command_exit_code` cleared, command echoed as `$ <cmd>` and a newline opened; streamed stdout/stderr appends into the bounded transcript (64 KiB `output_bytes`/`output_limit`, `truncated` + marker once; prompt/output commands not counted), marker bytes are never shown; marker completion sets `busy:false`, `command_exit_code`, confined `cwd` from `$PWD`, and appends a fresh `$ ` prompt at end. `history` previous/next recall newest-first commands (max 128 live-only, no consecutive duplicates) into the prompt line, restoring the typed draft on next past newest; boundary no-ops return `changed:false` no seq bump. `clear` (idle only) clears transcript/output bytes/truncation/edits/diagnostics to `$ ` keeping process/cwd/history. `rerun` (not running) restarts fresh. While busy or exited, enter/history/clear reject `event_failed` (`Command already running` / `Process has exited`) with `no_mutation:true`; typed edits into an exited interactive output also reject `Process has exited`; `shell-interrupt` sends SIGINT to the shell's descendant process group (never the shell itself), keeping the shell alive and returning prompt with the command's non-zero exit; `close-buffer`/service shutdown kills the persistent process group. Restore persists only a safe `interactive:true` marker (generic title `Shell`, no command/output/history/cwd secrets). |
| `open` | edit | yes | `path` (work-relative, absolute, `..`, or symlink path attempt), optional `base_seq` | Open/switch buffer via the same core event path as v0 `open`; attempted with normal OS semantics and syntactic validation (NUL/control/drive invalid). |
| `apply` | edit | yes | `event` (JSON event array, same mapping as v0), optional `overwrite` bool (save-invoking events only), optional `view` (shell/compile output view target; default focused view), optional `base_seq` | Apply one scenario event atomically; `inject shell/lsp` is default-denied. Focused or explicitly targeted (`view`) shell/compile output views are editable transient buffers (todo 154): key/type/command editing events use the normal editor core (motion, mark/selection, copy/cut/yank, insert/delete, indent/comment/whitespace, undo/redo) while file events (`save`/`open`/`prompt-open`, `C-x C-f`/`C-x C-s`, `["save"]`) reject with `not_file_buffer` (`editable:true`, `file:false`, `transient:true`, `no_mutation:true`) and never write files/bump `seq`; non-output `view` fields keep legacy ignored behavior. Events that invoke save (`save` event, `command` save, `C-x C-s`) use the same `file_changed_on_disk` conflict guard as `save`; `overwrite:true` opts into replacing an externally changed existing target, and non-boolean `overwrite` returns `invalid_request` with no mutation/`seq` bump. |
| `save` | edit | yes | optional `path`, optional `overwrite` bool, optional `base_seq` | Save current buffer (or to `path`) atomically as before. Before writing, compares the current target stat with the buffer baseline (established on open/save/save-as/revert/restore): if an externally changed existing target differs and `overwrite` is absent/false, rejects with `file_changed_on_disk` plus safe metadata `path`, `overwrite_required:true`, `modified_on_disk:true` and no file write/buffer mutation/`seq` bump. `overwrite:true` allows replacing the existing changed target; a missing target (external deletion) follows Electron policy as a new file and safely recreates without requiring overwrite. Invalid `overwrite` types return `invalid_request`. On success refreshes the baseline and clears `modified_on_disk` (including overwrite), so the same-process save does not flag; symlink/atomic-write/fsync guarantees are unchanged (stat failures skip the conflict path so existing structured save errors remain). A focused shell/compile output view is a transient non-file buffer: returns structured `not_file_buffer` (`view_id`/`kind`/`op`/`editable:true`/`file:false`/`transient:true`/`no_mutation:true`), no disk write/echo/`seq`/baseline; `save-all` skips output buffers (never in `core.Buffers`). |
| `save-as` | edit | yes | `path` (work-relative, absolute, `..`, or symlink path attempt), optional `overwrite` bool, optional `view` (default focused editable), optional `base_seq` | Save the target editable buffer to the attempted path atomically (temp+fsync+rename; parent must exist; existing targets require `overwrite:true` and are rejected with structured `file_exists` + `overwrite_required:true` otherwise). Updates the buffer path/title/layout/domain, clears modified and `modified_on_disk`, refreshes the file baseline to the new path, sets echo `Saved as <path>`, preserves text/point/mark/undo/redo, rejects invalid path syntax (NUL/control/drive prefix), non-regular/directory/binary targets (`invalid_request`/`event_failed`/`binary_file`/`already_open`), and lets OS permission/mount errors surface structurally, rejects non-editable/Code/Dir views with `read_only_view`; focused/targeted shell/compile output views reject with structured `not_file_buffer` (editable true/file false/transient/no_mutation) without creating/writing files or touching `seq`; returns `path`/`old_path`/`created`/`overwritten`/`echo`/`view`; works for legacy and windowed views. |
| `save-all` | edit | yes | optional `overwrite` bool, optional `base_seq` | Save every modified editable file-backed buffer in `core.Buffers` in buffer-ID order (hidden/buried buffers and buffers whose tab was closed included; deduplicated by buffer ID; `*scratch*`/non-file buffers excluded) through the normal atomic temp+fsync+rename save path. Each dirty buffer is attempted independently; card 019's disk-stat baseline guard applies per buffer and surfaces `file_changed_on_disk` with `overwrite_required:true`/`modified_on_disk:true` instead of silently overwriting unless `overwrite:true`; any failure leaves that buffer `modified:true` and reports safe bounded `name`/`path`/`view`/`code`/`error` metadata (never text/secrets). Returns top-level `ok` (false if any failed), `total`/`saved`/`failed`, `code:"save_all_failed"` + safe `error` (`N/M saves failed: names`, bounded) on failure, and nested `save_all:{total,saved,failed,saved_names,saved_views,saved_items,failures}` where every detail array is capped independently at 1024 entries and `save_all.truncated:true` is set if any array was clipped (top-level `total`/`saved`/`failed` remain complete; every dirty buffer is always attempted). Zero dirty buffers is a no-op with `ok:true,noop:true,total:0,saved:0,failed:0`, no `seq` bump and no publish. When at least one buffer is saved, failed/saved dirty flags are updated per buffer, saved views' `dirtyFrom`/baselines refresh, one `seq++`/snapshot is published (with `view`/`echo`), and the response includes `view`/`echo`; all-failed leaves files/state/`seq` unchanged. Invalid `overwrite` types return `invalid_request`; read-only roles return `capability_denied`; stale `base_seq` returns `conflict`, all with no mutation. |
| `revert-buffer` | edit | yes | optional `view` (default focused editable), optional `base_seq` | Reload the target editable buffer's file from disk without writing to disk; absolute/`..`/symlink paths are attempted with OS semantics. Preserves point/mark clamped to the new text length, resets undo/redo, clears modified and `modified_on_disk`, refreshes the file baseline from the reloaded stat, sets echo `Reverted`; rejects missing files (`file_not_found`), directories/non-regular/binary/invalid-syntax paths, non-editable/Code/Dir views (`read_only_view`), and read-only roles; focused/targeted shell/compile output views are transient non-files and reject with structured `not_file_buffer` (no disk read/write, no `seq`, no diagnostics reset; user edits remain); returns `path`/`reverted`/`changed`/`discarded_modified`/`point`/`echo`/`view`; works for legacy and windowed views. |
| `close-buffer` | edit | yes | optional target (`view`/`session`/`path`/`dir`, default focused/active view), optional `base_seq` | Trich `close buffer` for all view kinds: editable document buffers, Dir listing buffers, rendered Markdown views, persistent built-in views, Code/external session views (static and container-backed), shell/compile output views and top/processes views: for an editable target remove the buffer from `core.Buffers`, remove every editable view record for that buffer from `views`/indexes, all pane layout/history references, focus and the MRU `ring`; for a Dir listing target remove its view record from `views`/`byID`/`byDirPath`, pane layout/history references, focus, the MRU `ring` and its botched watcher state, leaving document buffers and the filesystem untouched; for a built-in target remove its `views`/`byID`/`byBuiltin`/pane/history occurrence and `ring` entry (later `builtin` open creates a fresh record/ID). All publish a normal snapshot with `seq++`. Remaining buffers keep ids/text/undo/point/modified intact. If a pane would become empty and another live view remains it takes a deterministic live fallback view in ring/stable order; the no-tab area keeps `layout.tab_bar_hidden:true` with no reserved bar row and never blanks live panes. Closing the truly last remaining buffer/view remains the safe structured `last_buffer` refusal (`no_mutation:true`, no panes blanked/bar shown); legacy canonical 0-tab blank areas restore as a blank single implicit area. Layout tree/other panes/sessions are preserved and no dangling view ids remain in layout/state/restore (`restore-save` and loaded restore validate without closed refs). Returns `ok:true, action:"close-buffer"`, `closed_view_id`, `closed_view_ids`, `closed_kind`, `closed_buffer` (buffer name or view title), `closed_buffer_id` (editable only), optional `closed_dir` (Dir only), optional `closed_builtin` (built-in surface only), optional `closed_session`/`closed_adapter`/`closed_adapter_id`/`closed_external_buffer` (Code/external only), optional `container_stopped`/`closed_container` (container-backed Code only), optional `closed_surface`/`output_terminated` (output/processes only), `focus`, `fallback_view`, `fallback_created`, `pane` and `view`. Unknown/stale targets return `view_not_found`, stale `base_seq` returns `conflict`, invalid shapes return `invalid_request` (all with `no_mutation:true` and no seq/event change); container-backed Code close preflights the shared `code-session` supervisor stop before any view/layout mutation; stop success removes all views for that external buffer/session plus dynamic adapter/container entry/secrets and publishes snapshot/seq, while supervisor failure/unavailable returns structured `supervisor_error` with `no_mutation:true` (retryable; views/layout/seq untouched); window-origin requests (`source`/`actor:"window"`) or `"async":true` detach/finalize the container view immediately and run the supervisor stop in the background, returning `container_stop:"async"`/`container_stop_pending:true` (`container_stopped:false`); static external Code views without a container remove view/index only; output close cancels the owning shell/run process and discards the transient editable output text/undo/point/mark (no file dirty prompt), and processes close stops the sampler when unreferenced; read-only roles return `capability_denied` with no mutation. Scratch/unnamed editable buffers are plain editable buffers here; host prompting for dirty file-backed buffers is a host concern. |
| `subscribe` | read-only | no | optional `since_seq` (non-negative int) | Create a subscription on this connection and receive coalesced snapshot updates. |
| `open-file` | edit | yes | `path`, optional `line`/`col` (1-based), `open_in:"current"\|"split"`, `orientation:"vertical"\|"horizontal"`, optional `create` bool, optional `base_seq` | Open/switch an editable document surface at line/col in the single area root; opening never creates a tab. `open_in:"split"` splits the active pane (orientation default `vertical`), shows the document's view in the new focused split pane (`active_pane`/`focus` = new pane, scroll 0), and leaves the source pane's view/scroll/history untouched; a newly opened document is not added to the source pane, while an already-open document's existing pane occurrences stay where they are (so the view ID may appear in multiple panes). `open_in:"current"` activates the view's existing pane when shown, otherwise replaces the active pane's current view in place (the previous view stays live in `views`/ring for MRU switching; explicit `replace:true` is the same current-pane replacement). `create:true` creates a missing file at the attempted path (`O_EXCL` 0644, parent must exist) before opening and returns `created`; default missing-file behavior is unchanged; absolute/`..`/symlink paths are attempted with OS semantics. Opening establishes (or lazily re-establishes) the editable buffer's runtime file baseline for external-change detection. |
| `focus` | edit | yes | `view` or `session` or `path` or `dir` or `pane` (optionally combined with a view target), optional `base_seq` | Focus/activate a surface (or pane's view) in the single area root. A plain `pane` focuses that pane. `pane` plus `view`/`session`/`path`/`dir` shows that view in the named pane. Without `pane`, a view target prefers the active pane when it is actively showing the view, then the first pane in layout order showing it; a detached view replaces the active pane's current view (previous view stays live in `views`/ring). |
| `tab` | edit | yes (compatibility op; unsupported result) | optional `action`, `view`/`session`/`path`/`dir`, `tab_id`, `tab_index`, `pane`, `base_seq` | **Area tabs were removed (todo 156).** The op remains in the protocol for compatibility but never executes multi-tab semantics: every request returns a structured `ok:false`, `code:"unsupported"`, `reason:"tabs_removed"`, `no_mutation:true` with no `seq` bump or publication (role/base_seq preconditions still apply: read-only is `capability_denied`, stale `base_seq` is `conflict`). There is one area root frame/pane tree with no tab bar; use the shared MRU buffer ring (`buffers`/`focus`/`open-file`/`bury`) and `pane` splits to switch/place views. Canonical `.state`/`.frame`/`.trace`/restore compatibility is retained by one implicit layout record at `layout.tabs[0]` (`id:"tab-0"`, `active_tab:"tab-0"`, `active_tab_index:0`, `tab_bar_hidden:true`), never user-visible and never multi-tab. |
| `pane` | edit | yes | `action:"split"\|"focus"\|"close"\|"max"\|"resize"`, `orientation?`, target view/session/path/dir, optional `pane`, `base_seq`; for `resize`: `split?` (deterministic split path such as `root`/`root.1`) or `pane?` with optional `orientation:"vertical"\|"horizontal"` and `edge:"left"\|"right"\|"top"\|"bottom"`, plus exactly one of `ratio` (fraction in (0,1), clamped 0.1..0.9) or `delta` (-1..1) | Pane operations act within the single area root layout. `split` operates on an explicit `pane` source (else the active pane) and duplicates the targeted view/session/path/dir (else the source pane's `View`, else empty) into a new focused pane: active pane/focus = new pane, single `view`, scroll 0, and the source pane's view/scroll/history and other panes stay untouched; source and new pane may share one view ID. `close`/`max` resolve an explicit `pane` first, else a view target via `paneForView` (active pane if showing it, then first pane in layout order); `close` removes the target/active pane leaf, collapses its parent split to the sibling (preserving a sibling split's ratio), and focuses a deterministic sibling pane (last pane rejects `last_pane` with no mutation; closed views remain detached/preserved for reopen, so closing one pane never deletes views/buffers); `max` closes all other panes preserving the target/active pane's view/scroll/history and deterministic focus (single-pane no-op; non-active target becomes active with its view focused). Wire layout keeps `kind:"pane"` leaves with `id`/`rect`/`view`/`scroll`/`viewport`/`history` and `kind:"split"` orientation (`horizontal` = panes stacked top/bottom, `vertical` = frames side-by-side); panes never carry tab fields. `resize` updates the target split's first-child ratio, recomputes pane rects (clamped to at least 2 cells per side when the split has room; default 0.5 keeps legacy 50/50 geometry), bumps `seq`/publishes with audit, returns `{ok, action:"resize", split, orientation, ratio, previous_ratio, changed}`, and is a no-op (`changed:false, no_mutation:true`) for an unchanged ratio. Split addressing is child-path indexing from the area root binary tree (`root`, `root.0`, `root.1`, ...) recomputed deterministically after split/close/max; an unknown path or pane leaf returns `split_not_found`, unknown pane `pane_not_found`, malformed/role/edge mismatches `invalid_request`, stale `base_seq` `conflict`, read-only roles `capability_denied`, all with `no_mutation:true` and no `seq` bump. New splits start at 0.5; canonical `.state`/`.frame`/`.trace` contracts are unchanged by resize. |
| `history` | edit | yes | `action:"back"\|"forward"`, optional `pane`, `base_seq` | Per-pane navigation history back/forward; explicit `pane` targets that pane, otherwise the active pane. Pane copies of a view across panes keep independent histories, scroll, and layout placement; a history step mutates only the targeted pane. |
| `view-scroll` | edit | yes | target (`pane` or `view`/`session`/`path`/`dir`), optional `x`/`y`/`dx`/`dy`, `base_seq` | Set/scroll a pane viewport (works for editable, external-stream, listing, and persistent built-in surfaces). Explicit `pane` wins; a view target resolves the active pane when showing it, then the first pane in layout order showing it, so duplicate copies do not scatter scroll into a hidden pane; response reports the targeted `pane`. Scroll clamping/reveal math uses per-pane content rows (`viewport.content_rows`; raw `viewport.rows`/`rect.rows` stay unchanged): non-Dir panes report `modeline_rows=1`/`content_rows=rows-1` and subtract fixed pane chrome (processes header rows, and one pinned footer row for shell/compile output views when at least two body rows remain); Dir panes report `modeline_rows=0`/`content_rows=rows` because the pinned path header is the top modeline-equivalent row, subtracting only the one fixed Dir path-header row, so editable/output/Dir bottom-end scroll reach the final line/entry and split panes clamp independently. Built-in views whose host-rendered line count is not known by the service preserve bounded per-pane scroll (0..1000000) until a live `builtin action:"select"` `line_count` is supplied. |
| `view-inset` | edit | no | `pane?` (default active pane), required `rows` (0..1000) | Window-owned transient bottom inset for a pane (active Code prompt/steer panel height). Subtracts `rows` from the usable transcript/table viewport for scroll clamping, follow-bottom, reveal, and windowed-v2 window ranges while raw pane geometry stays unchanged; `viewport.bottom_inset` is additive/omitted at 0 and `content_rows` keeps the raw geometry. No context `seq` bump, content mutation, audit leak, or restore persistence; clearing with `rows:0` (host prompt close/focus change/detach) restores the full viewport while preserving a scrolled-up top line or bottom-follow pin. Structured errors `invalid_request`/`pane_not_found`; response `{ok, pane, rows, changed, view}`. |
| `open-dir` | edit | yes | optional `path` (default `.`; work/profile-relative, absolute, `..`, and symlink paths attempted; bounded `@samples` and registered `@home` aliases accepted), `open_in:"current"\|"split"`, `orientation?`, `show_hidden?` bool, `show_backups?` bool, `base_seq` | Open/switch a structured Dir listing surface in the single area root/layout. `open_in:"split"` follows the same placement rule as `open-file`: split the active pane, show the Dir view in the new focused split pane (scroll 0), and leave the source pane's view/scroll/history untouched; a newly created listing is not added to the source pane, while an existing Dir view's source pane occurrence remains (so the view ID may appear in multiple panes). `open_in:"current"` activates an existing showing pane, otherwise replaces the active pane's current view in place (no tab; previous view stays live in `views`/ring); `@home` and `@samples` aliases support current only (split rejected). Ordinary paths are attempted with normal OS semantics; the active buffer cwd and profile places/roots are default bases, not allow-lists. Default `show_hidden`/`show_backups` are `false` like Electron Bred (`dir.show.hidden`/`dir.show.backups`): names starting `.` and names ending `~` are hidden from the listing/rows/cursor/selection/marks/reveal/sort/filter/watcher (listings stay entry-only with no synthetic parent row). Optional booleans on open/reopen set the listing visibility flags (and refresh/re-baseline the watcher); invalid types return `invalid_request` with no mutation or `seq` bump. Responses add `show_hidden`/`show_backups`. Large listings (>512 entries or >2 ms synchronous budget) are read by a bounded background worker; the response is only sent after the complete listing is applied atomically (never a stale/partial final listing). Large `@home` listings use the same bounded probe/worker path while preserving alias validation and fixed alias paths/titles. While that read is pending, `open-dir`/`dir`/`goto-home`/listing-targeted `close-buffer`/`restore-save` requests are queued in arrival order (non-Dir close-buffer requests continue immediately) (bound 64; overflow returns `queue_full` with `no_mutation:true`,`queue_bound:64`), while unrelated typing/Code/scroll/state/lifecycle requests continue immediately and observe `lifecycle dir_async`. |
| `dir` | edit | yes | optional `action` (`refresh`, `up`, `back`, `navigate`, `move`, `select`, `enter`, `open`, `filter`, `sort`, `show-hidden`, `show-backups`, `create`, `mkdir`, `rename`, `delete`, `copy`, `mark`, `clear-marks`, `delete-marks`, `copy-marks`, `chmod`, `touch`, `link`, `reveal`), `view?`, `pane?`, action fields (`delta`, `index`/`row`, `value`, `path`/`name`, `from`, `to`, `content`, `mode`, `target`, `link`, `dest`, `recursive`, `open_in`, `orientation`, `toggle`, `show_hidden?` bool, `show_backups?` bool), `base_seq` | Listing state op: refresh/navigate/move/select/filter/sort/open (`navigate` takes a required `path` validated through normal Dir navigation rules, pushes history when the path changes, resets cursor/title/listing like navigation, and is used by host header path links; `up` climbs to the canonical parent (including past configured roots), `@samples` remains read-only/allows only same-path `navigate`, `/` is a safe no-op); sort accepts `name`/`size`/`time` and explicit `name-asc`/`name-desc`/`size-asc`/`size-desc`/`time-asc`/`time-desc`; legacy aliases normalize like Electron Bred (`name` -> `name-asc`, `size` -> `size-asc`, `time` -> `time-desc`) and `listing.sort`/restore-save use the canonical field-direction value; `toggle:true` flips direction for same field or adopts the requested/default direction for a new field; directories and files sort as one intermingled list by field/direction with no kind grouping, equal keys tie by name ascending then path, and time uses entry mtime; visibility actions `show-hidden`/`show-backups` toggle their flag (or set it from the optional `show_hidden`/`show_backups` boolean on that request), and generic optional `show_hidden`/`show_backups` booleans set visibility alongside another action; toggling re-reads the directory, preserves selection when still visible, clamps cursor/selection safely, and re-baselines the watcher with the new flags; invalid/non-boolean flags return `invalid_request` with no mutation/`seq` bump; file ops (`create`/`mkdir`/`rename`/`delete`/`copy` with `O_EXCL`/no-overwrite, normal OS/symlink path-attempt semantics and syntactic/root rejection, `invalid_path`/`already_exists`/`not_found`/`not_empty`; child names/paths are byte-exact with no numeric coercion or leading-zero stripping so literal `02`/`002` are distinct from sibling `2`, trailing `/` is normalized only by `path.Clean`, and `already_exists` reports the exact attempted path including files/symlinks/dangling links); file-op names/paths are byte-exact: `create`/`mkdir`/`rename`/`copy`/`link` preserve leading zeros and numeric-looking names (`02` is distinct from `2`, `002`, `02.txt`) with no numeric coercion or normalization, and `already_exists` reports the exact attempted path when that path (file/dir/symlink/dangling link) exists; metadata/link ops: `chmod` (`path`/`name` or selected entry, `mode` string: 1-4 octal digits or Electron/coreutils symbolic grammar with `[ugoa]*[-+=][rwxXst]*`/class-copy clauses, process umask applied to omitted who, regular/dir target with normal symlink resolution, returns updated `mode` as 4-digit octal), `touch` (existing regular file or dir target, normal symlink resolution, sets atime/mtime to now without creating or changing content), `link` (destination `to`/`path`/`name`/`link`/`dest`/`destination`, target `target`/`from`/`source` or selected entry; creates a symlink to the attempted target, rejecting existing destination/self/invalid-syntax/control; missing targets may be linked dangling); all three are edit-role, `base_seq`-checked, refresh the listing/watcher baseline, return `target` (and `mode` for chmod / `link_target` for link), and leave files/seq unchanged on structured error (`invalid_request`/`invalid_path`/`not_found`/`already_exists`/`conflict`); large-listing `refresh`/`up`/`back`/`enter`/`open`/`reveal`/visibility refreshes use the same off-loop read and queue semantics as `open-dir`; marks (`mark`/`clear-marks`; rename remaps marks incl directory descendants, delete prunes, copy keeps source marks; hidden/backup marks stay stored but are filtered from `marks` responses/listing while hidden); bulk `delete-marks` (dirs need `recursive:true`, prevalidated) and `copy-marks` (`to` existing dir, recursive dirs, conflict/path-attempt prevalidation with no partial copies) all edit-role/no-seq-on-error; `reveal` file/dir selection in the Dir view (a filtered hidden/backup target is not selected unless its visibility flag is on). Responses keep `ok/view/action/path/view_id` and add `target`/`marks`/`mode`/`link_target`/`show_hidden`/`show_backups` where useful. |
| `goto-home` | edit | yes | optional `replace?` bool (default `true`), optional `open_in:"current"` | Register/canonicalize `$HOME` as the bounded ephemeral `@home` Dir alias and open/replace its listing (`Dir ~`). Rejects symlinked, missing, non-directory, unreadable or control-byte HOME (`dir_symlink`/`dir_missing`/`dir_not_dir`/`dir_unreadable`/`invalid_path`/`home_unavailable`) with no mutation or `seq` bump; responses contain only the fixed alias path/title and entry count, never the absolute path. `@home` listings are read/saved through bounded-root descriptors (large listings use the shared bounded probe/async worker path, so the response is sent only after the complete listing is applied and typing/lifecycle requests stay responsive while it is pending); mutating Dir ops/marks are rejected and alias buffers/listings are skipped by restore. |
| `goto-definition` | edit | yes | — (uses focused editable buffer point) | Resolve the identifier at point (`[._a-zA-Z0-9]`, or the byte just before point) using work-root `TAGS.mjs` JSON-line objects, classic `tags`, then `TAGS`; mirrors Trich's literal-first tag pattern matching (with regex fallback) and dotted `Ed.divW` heuristic, then opens the tag target at its line/column and returns `word`/`path`/`line`/`col`/`tag`/`point` plus the view snapshot. Missing tags return `missing_tag` (`Missing: <word>`), no tags file returns `no_tags` (`goto definition: no tags`), Dir/Code/non-editable targets return `not_editable`; absolute, `..`, outside-workspace and symlink tag targets are attempted with OS semantics, invalid syntax/control/drive paths are rejected (`tag_path_escapes`), unreadable/missing targets return `tag_unreadable`/`tag_not_found`, and failures never bump `seq`. |
| `definition` | edit | only when `open:true` opens a unique candidate | optional `symbol` (explicit identifier, takes precedence; no buffer needed) or position target (`view`/`path`/`line`/`col`, default focused editable buffer point), optional `path` origin/context file, `limit`/`max_results` (1..200 default 50), `timeout_ms` (1..30000 default 5000), `content_revision` (stale check for position queries), `open` bool default false, `open_in:"current"\|"split"` default current, `orientation:"vertical"\|"horizontal"` default vertical, `candidate_id` | Additive 065/066/067/069 pure symbol query: fixes the tier order `lsp > index > tags > fallback` (tier 0 opt-in host-authorized LSP provider when configured/enabled, else `unavailable/not_configured`/`denied`/`disabled`/`unsupported` with clean lower-tier fallback); the live pure-Go syntactic index provider (todo 067: C/Go/JS/TS/Python definitions/declarations/references/scopes/imports across the work root and configured profile roots, unsaved open-buffer overlays, external watcher/incremental updates, owner-only versioned content-hash cache, bounded/cancellable off-loop workers, `index_revision`) supplies candidates first, and cached async Tags++ (`TAGS.mjs`, then `tags`, then `TAGS` per active root, bounded 8 MiB, parsed index keyed by file identity/size/mtime/content hash, invalidated on change) remains the fallback for unsupported languages or no index result (off the serialized loop). Uses all tag fields (`name`/`path`/`pattern`/`kind`/`line`/`col`/`scope`/`scopeKind`/`_type`), explicit line then pattern resolution, scope/kind-aware columns with comment/string masking, deterministic candidate ids/ranks/confidence (§2/§3), and multi-root safe paths (`path`, `root_path`, `root_rel_path`, `root_id`) with import/include-aware ranking and duplicate definitions retained as ranked candidates (no silent first match). Response keeps the v1 envelope and adds `query_id` (`symbol-N` shared counter), `status` (`ok`/`no_result`/`no_word`/`ambiguous` when open-aware/`timed_out`/`cancelled`/`stale`), `candidates[]`, `candidate_count`, `truncated`, `cancelled`, `timed_out`, `stale`, `revision`, `index_revision`, `elapsed_ms`, `providers[]` (lsp/index/tags/fallback states), and `limits`. Read-only denies with `capability_denied`. Open:true opens a unique candidate (or one selected by `candidate_id`) via `open-file` semantics and bumps `seq` once; multiple distinct definitions return `ambiguous`/`opened:false`/`selected:null` with no `seq` bump; timeout/cancel/stale/no-result never open. Absolute/`..`/outside-root/symlink tag targets follow the todo 075 OS path-attempt policy; invalid syntax/control/drive paths return structured errors; query strings/symbol names/source/secrets are never logged or leaked. |
| `symbol-at-point` | edit | no | optional `view`/`path`/`line`/`col`, optional `content_revision`, `limit`/`timeout_ms` | Additive 065/066/067 read-only identifier query at point: returns additive `word`, `position` (`line`/`col` 1-based UTF-8 rune, byte `offset`), `occurrence:{kind}` (with `scope` when the live index classifies definition/declaration/reference) plus the same candidate/provider/lifecycle fields as `definition`. No identifier returns `ok:true,status:"no_word",word:""` with no provider work; stale `content_revision` returns `ok:true,status:"stale"` immediately with providers `skipped/stale_revision`; never bumps `seq` or mutates buffers/views. |
| `references` | edit | no | optional `symbol` (explicit identifier, takes precedence) or position target similar to `definition`, optional `include_declaration` bool default false, `limit`/`max_results`, `timeout_ms`, `content_revision` (stale check for position queries) | Additive 065/067/069 pure read-only reference query over the opt-in LSP provider (`used` when configured/host-authorized/supported; otherwise clean fallback) or the live pure-Go syntactic index (or bounded fallback when unavailable), scoped/import-aware ranked `candidates[]` with `role:"reference"` (declarations/definitions only with `include_declaration:true`), deterministic `query_id`/`status`/`truncated`/`cancelled`/`timed_out`/`stale`/`revision`/`index_revision`/`elapsed_ms`/`providers[]`/`limits`, plus `reference_count`, `files_scanned`, `bytes_scanned`. Tags reports `skipped/unsupported` for references; cancellation never falls through; timeouts return bounded partial candidates and never mutate `seq`/buffers. |
| `workspace-symbol` | edit | no | required `query` (trimmed non-empty, max 128 bytes; never echoed), optional `kind` (string or array of normalized kinds), `root_id` (active root id), `scope` substring filter, `limit`/`max_results`, `timeout_ms`; position/buffer fields rejected | Additive 065/067/069 bounded fuzzy/prefix symbol search across all active roots merging eligible tiers (opt-in LSP first when configured/host-authorized, then index, then cached tags; duplicate tuples keep highest tier and record `also_from`) with deterministic candidate rank/confidence/identity, `also_from` provenance on merged duplicates, limit validation/truncation, provider statuses (`partial` when a capable tier failed with candidates), and `index_revision`; returns `candidates[]`/`candidate_count` without echoing `query`; never mutates `seq`/buffers/views. |
| `symbol-cancel` | edit | no | optional `query_id` (`symbol-N`) and/or `request_id` (string or number) owned by the calling client; neither cancels all running symbol queries for that connection | Cancel matching running symbol queries (all five query ops share the counter and bound of 4); responds `{ok,cancelled,cancelled_count,query_ids}` (sorted), explicit unknown target returns `not_found`. The cancelled request still receives one full query response with `status:"cancelled",cancelled:true,candidates:[]` and no open/`seq` bump; disconnect cancels/removes owned jobs. |
| `goto-definition` (todo 066 additive) | edit | yes only on successful open | unchanged legacy shape; additive optional `open_in`, `orientation`, `candidate_id`, `timeout_ms`, `limit`/`max_results` | Adapter over the same cached async Tags++ resolver (`open:true` focused-point semantics). Accepted calls consume one shared `symbol-N` `query_id`; unambiguous single targets keep exact legacy `view`/`view_id`/`word`/`path`/`line`/`col`/`tag`/`point` fields plus additive `status:"ok"`, `candidates[]`, `provider`, `confidence`, `root_id`, `selected`, `opened:true`, `providers[]`; duplicate definitions return `ok:true,status:"ambiguous",ambiguous:true,opened:false,selected:null,word,candidates[]` with no open/`seq` bump; legacy error codes `no_word`/`no_tags`/`missing_tag`/`tag_path_escapes`/`tag_unreadable`/`tag_not_found`/`not_editable` are preserved with `query_id` and legacy fields only. Tag lookup now spans work root + configured profile roots with root-qualified safe paths (`../gvm-libs/...`), accuracy/ranking per `SYMBOLS.md`, and todo 075 path-attempt semantics. |
| `code-prompt` | edit | yes | `session?` (or focused Code view), `text`, `base_seq` | Queue a prompt through the opencode adapter (`session.prompt`, delivery `queue`). |
| `code-steer` | edit | yes | `session?`, `text`, `base_seq` | Steer/queue prompt through adapter (`session.prompt`, delivery `steer`). |
| `code-interrupt` | edit | yes | `session?`, `base_seq` | Interrupt session via adapter (`session.interrupt`). |
| `code-permission` | edit | yes | `session?`, `request_id?` (default pending), `decision:"once"\|"always"\|"reject"`, `base_seq` | Answer pending permission via adapter (`permission.reply`). |
| `code-question` | edit | yes | `session?`, `form_id?` (default pending), `answer?` object, `cancel?` bool, `base_seq` | Answer/cancel pending question via adapter (`session.form.reply`/`cancel`). |
| `code-session` | edit | yes | optional `action:"create"` (default), `title?`, `agent?` (default `planner`), optional `model`/`provider`/`provider_id`/`providerID`/`variant`, `base_seq`; or `action:"attach"` with `session` (or `session_id`), optional `adapter`/`adapter_id`, `base_seq`; or `action:"delete"` with `session` (or `session_id`), optional `adapter`/`adapter_id`, `base_seq`; or `action:"list"` with optional `show_subagents?` bool, `limit?` 1..1000 | `create` creates a native main Code session via adapter (`session.create`; HTTP `POST /api/session` with workspace/title/agent); when model fields are supplied they are validated against the adapter model catalog before create (unknown model/provider/variant return `model_not_found`/`variant_unsupported` with no create call/mutation), applied after create via `switchModel`, and returned additively as `model`/`provider`/`variant`; model selection with `container:true` returns `invalid_request`. Adopts/focuses main view, `seq++`/publish, returns `session_id/title/agent/adapter/view_id/focus`. `attach` explicitly fetches session metadata/history/permissions/forms/questions through the selected adapter (HTTP `GET /api/session/<id>` + resource GETs; fixture known events/`extraSessions`), creates or focuses one existing main Code view idempotently (`created:false` on repeat), accepts/returns additive `agent`/`model`/`provider`/`variant` (attach result is authoritative over older history), returns `session_id/title/agent/adapter/view_id/focus/attached`, and bumps `seq`/publishes with audit. `delete` removes the session through the adapter (HTTP `DELETE /api/session/<id>`; fixture known/created sessions), removes matching Code session and descendant external views from the single-area layout with deterministic history/focus fallback, bumps `seq`/publishes, returns `session_id/deleted/adapter/deleted_view_ids/focus`; unknown sessions return `session_not_found`, unsupported adapters return `unsupported`. `list` is read-only (no `seq` bump/publish): refreshes/returns bounded rows from live external views, running-adapter `ListSessions` (read-only `GET /session?limit=`, never starts a container/server), the persisted non-secret closed-session catalog (`code-sessions-catalog.sqlite` beside the context runtime/restore file, schema `trich-code-session-catalog/v1`; legacy JSON is read once and migrated), and read-only per-buffer `opencode.db` scans via the cgo `libsqlite3` store reader (schema-detect `session_v2`/`session`, first/last previews, no container/server start; backfills catalog rows), each with `id/session_id/title/agent/first_message/last_message/status/view/adapter_id/buffer_id/work/closed/running` (`running` comes from live adapters' read-only `GET /session/active`; stopped containers are never marked running from stale DB state; `list dir:` filters rows to that normalized directory; host Code Sessions browser filters by its view directory). Opening/focusing the `code-sessions` builtin also refreshes store-backed history before the snapshot. Closing a container-backed Code session writes an online-backup SQLite snapshot (keep 3, `0600`) under `<runtime>/opencode/buffers/<buffer-id>/backups/` for upgrade rollback. Closed per-buffer `attach` first checks whether that buffer container is already open: if so it attaches into the live adapter immediately (`attached:true`, no container start/`session_busy`), creating/focusing the session view and clearing the catalog closed flag. Otherwise it restarts the buffer container from the catalog spec (same buffer id/work/mounts/data dir), replies `pending:true/reopened:true/attached:false`, then replays the session via the restored HTTP attach path (`pending`→`attached`); closed `delete` optimistically removes the history row, ensures the container, deletes the session through the adapter, stops the temporary container again, and restores the catalog row on failure (`pending:true` accepted; completion is published). All actions reject invalid/oversized args, no/unavailable adapter, adapter errors, stale `base_seq` conflict and read-only with no mutation or `seq` bump. |
| `code-row` | edit | yes | optional `action:"move"|"select"|"activate"|"toggle-details"|"view-json"|"copy-markdown"` (default move), optional `session`/`view`/`row_id`/`index`/`delta`, additive `action_index` (non-negative int, `activate` only), `base_seq` | External Code row cursor/selection/activation: deterministic clamp; explicit row_id selection persists across live stream updates when present else clamps; `activate` runs selected row action (diff `open-file` exact new-file line/col; permission/question/tool-error focus fallback), and additive `action_index` selects a specific row action (currently `open-file` or `focus`; out-of-range/non-integer/negative or non-`activate` usage returns `invalid_request`, non-activatable ops return `no_row_action`, all with no mutation; omitting it preserves existing behavior byte-for-byte); `toggle-details` flips a tool head row's detail visibility (returns updated `details` state; non-tool/no-detail rows return `no_row_action`), with existing rows/selection reconciled; `no_row_action`/`row_not_found`/`no_rows` errors no mutation; read-only denied; canonical `.state`/`.frame` unchanged. `view-json` (Bred Code message context-menu View JSON) targets a rendered message-part row by `row_id` or `index`/`row`, resolves its message id and parts, encodes a pretty JSON message object (preferring the adapter's HTTP `session.message.get` via optional `MessageJSON`, falling back to local session/role/parts metadata), and opens/focuses a transient editable scratch buffer `code-msg-<id>.json` (mode `json`, same Code cwd) as the focused view; returns additive `message_id`, `json_view_id`, `json_title`, `json_bytes`; non-message rows return `no_message` no mutation, transient scratch buffers/views are excluded from restore files and save is rejected `not_file_buffer`. `copy-markdown` (Bred Code message context-menu Copy As Markdown) targets a rendered message-part row, returns the clicked message's raw Markdown/text in additive `clipboard` (`action:"copy-message"`, `text`, `bytes`) plus `message_id`/`markdown_bytes` without mutating state, `seq`, or opening/switching buffers; message text/user/reasoning parts copy their server text preserving hidden Markdown marks, other part rows fall back to the rendered head/label (empty text returns `nothing_to_copy` no mutation, >256KiB returns `invalid_request`, non-message rows return `no_message`). |
| `code-config` | edit | `list`/`status` no; `agent`/`model` yes | optional `action` (`list` default, `status`, `agent`, `model`); for `list`: `kind` (or additive aliases `item`/`catalog`: `all` default, `agents`, `providers`, `models`), optional `provider`/`provider_id`/`providerID` filter for `models`; target `session` or `view` (default focused Code view) or adapter selector `adapter`/`adapter_id`; for `agent`: `agent`; for `model`: `model`, optional `provider`/`provider_id`/`providerID`, `variant` (empty clears variant); `base_seq` required for mutating actions | Agent/provider/model catalogs, status and selection: `list` returns bounded/sanitized `agents` (`id`/`name`/`mode`/`description`/`hidden`), `providers` (`id`/`name`) and/or `models` (`id`/`model_id`/`provider_id`/`name`/`variants`/`status`/`enabled`) plus `adapter`/`adapter_id`; provider-aware pickers fetch `kind:"providers"` first and then `kind:"models", provider:<id>` lazily per selected provider so late-sorted providers are never crowded out by the bounded global model list (global models stay capped at 256, a provider-scoped list at 512); HTTP adapter uses `GET /api/agent`, `GET /api/provider`, and `GET /api/model` with `location[directory]` and existing auth/redaction/timeouts, capping counts/strings and mapping model catalog 503 to `model_unavailable`; fixture adapter returns deterministic `build`/`planner`/hidden `explore`/`general`, `openai`/`anthropic` providers, and `openai/gpt-5`, `anthropic/claude-sonnet-4` with variants. `status` resolves the target view/session (or focused Code view) and returns `view_id`, `session_id`, `agent`, `model`, `provider`, `variant`, `status`, `adapter`. `agent`/`model` validate against the catalog (provider-scoped lazy models when `provider` is named), call `switchAgent`/`switchModel` (`POST /api/session/<id>/agent` with `{agent}`, `POST /api/session/<id>/model` with `{model:{id,providerID,variant?}}`), update `externalViewState`/domain session fields, `seq++`/publish, and return the selection plus `view`; unknown/no-session/adapter-unavailable/model-unavailable/unknown variant/agent produce structured errors (`session_not_found`, `session_required`, `adapter_unavailable`, `code_unavailable`, `model_unavailable`, `model_not_found`, `variant_unsupported`, `agent_not_found`) with no mutation or `seq` bump. All actions are edit-role gated (read-only denied) and leave canonical `.state`/`.frame` unchanged. |
| `attention` | edit | `next`/`prev`/`focus` yes; `list` no | optional `action` (`next` default, `prev`, `focus`, `list`), `index?`, `id?`/`attention_id?`, `kind?`, `base_seq` | Navigate the deterministic "session waiting on the user" attention queue (permission, question, stopped tool-error, error, ready): `next`/`prev` wrap; `focus` selects by index/`attention_id`/kind; focuses the owning view/pane, increments `seq`, publishes; response includes `index`, `total`, `attention`, `focus`, `view_id`. `attention_id` accepts the stable `view|row_id` (or `view|id`) item key; focusing/selecting clears only a plain `ready` turn-end item, while permission/question/stopped tool-error/error items stay until acted on or recovered; omitting `base_seq` applies against current state (window row activation omits it) while a stale explicit `base_seq` still returns `conflict`. `list` returns `attention` array + `total` without mutation. Empty queue: `no_attention` (`list` ok empty); unmatched selection: `attention_not_found`. Envelope request `id` shares the JSON key with a target id; use `attention_id` for exact target selection (matches id or row_id). |
| `restore-save` | command | no (persistence) | — (uses `--restore-file PATH`) | Atomically write the v1 restore file (`0600`, temp+fsync+rename) with context/domain refs, editable buffers, layout/focus/history/scroll, and reconstructible external Code UI refs/state; returns `schema`/`version`/`bytes`/`buffers`/`views`; does not bump `seq`. Returns `restore_unconfigured` if started without `--restore-file`, `restore_write_failed` on I/O error, oversize payload, or duplicate/empty buffer names (never replacing the existing file with an unloadable restore). |
| `window-prompt` | edit (host-window origin only) | no (transient UI bridge) | `action` (`set`/`clear`/`list`, default `list`), `view`, `kind`, `text` (<=8192 bytes), `cursor` | Host-window-only unsent prompt-draft bridge: `set` stores one bounded draft per owner view ID (`kind` allowlisted editable prompt kinds) in service memory, `clear` removes it, `list` returns `{view,kind,text,cursor}` entries. Requires `source:"window"` and `actor:"window"`; other clients return `capability_denied` (`host_window_required`, no mutation). Draft text is never included in state/view snapshots, logs, events, or agent responses; the initial `view` response for a window client carries additive `window_prompts` when drafts exist so the host can rehydrate them. `restore-save` writes active drafts in additive restore field `window_prompts` (validated/owner-view-filtered), restore load rehydrates them, and closing the owner view clears persistence; does not bump `seq` or publish. |
| `lifecycle` | command | quit only | optional `action`: `"status"` (default) or `"quit"` | `status` returns `lifecycle:"running"`, `context_id`, `role`, `subscribers`, plus socket `clients`/`max_role`/`socket`, `dir_watch:{enabled,interval_ms,watched,stats:{full_scans,full_scan_ms,full_scan_entries,last_full_scan_ms,quick_batches,quick_checks,quick_check_ms,last_quick_check_ms}}`, `file_watch:{enabled,interval_ms,watched,modified_on_disk,stats:{scans,paths_stat,publishes,last_scan_ms}}`, additive `dir_async:{pending,queued,queue_bound,watch_refreshing}`, `restore_file`/`restore_loaded` plus additive `restore_skipped:true` (with `--no-restore`) and `restore_salvage:{views_skipped,views_repaired,layout_repairs,ring_refs_dropped,domain_refs_dropped,reasons,events}` when startup/per-view salvage ran, and `reattach_pending` when restore is configured/pending, and adapter `adapter`/`adapter_calls` when configured; configured adapters also expose sanitized diagnostics in `adapters[]` and `adapter_diagnostics` (plus `adapter_*` flattened primary fields): `state`, `last_error`, `sse_state`, `sse_reconnects` (tokens/auth headers/URL userinfo/raw secrets are redacted, never logged). `quit` responds `lifecycle:"quitting"`, `quitting:true`, then shuts the context down cleanly. |
| `quit` | command | no (lifecycle) | optional `reason` string | Respond `ok:true, quitting:true` and shut the context service down cleanly (socket removed/token cleanup, exit 0). Direct service `quit`/`lifecycle action:"quit"` stays immediate with no prompts (socket/stdio clients and tests rely on it); the user-facing safe quit/restart/close guard is a host-level flow over `domain.files`/`domain.sessions` and `save-all`. |
| `resize`, `set-point`, `scroll`, `attach`, `detach`, `propose` | — | reserved | — | Return `ok:false`, `code:"not_implemented"`, `reserved:true`, `reserved_ops:[...]`, no state change. |

Notes:

- `open`/`apply`/`save` return `{"ok":true,"seq":N,"view":{...}}` on success;
  core validation errors use `code:"event_failed"` (or `invalid_request` /
  `invalid_event` for malformed request/event shapes). `file_changed_on_disk`
  (stale save conflict) is structured with `no_mutation` semantics: no file
  write, buffer/flag mutation, or `seq` bump.
- Existing `apply` events cover window resize, `command set-point`, and
  `command quit` for headless scenario/host parity; the host client sends those
  as `source:"window"` events. Top-level `resize`/`set-point`/`scroll`/`attach`/
  `detach` remain reserved `not_implemented`; a host **attaches** by connecting,
  authenticating/role-negotiating `hello`, reading `view`, and subscribing, and
  **detaches** by closing its connection (the context survives; another host can
  attach and read current `view`). Reserved future fields remain viewport scroll
  coordinates and a review-before-apply proposal path (`role:"proposal"`).
- `lifecycle action:"quit"` or `quit` closes all client connections after
  flushing the quitting response, stops accepting, stops subscribers, removes
  the socket (and generated token/runtime dir if owned), and exits `0`.
  `SIGTERM`/`SIGINT` performs the same cleanup without an op response.
- Canonical state/frame text is produced by the same core builders as v0 and
  remains unchanged; `view` is derived from the same core state, not a second
  model.
- `attention` envelope `id` shares the JSON key with a target id: use
  `attention_id` for exact attention id/row_id selection. A top-level `id` is
  matched as a target only when it matches an entry, else `focus` falls through
  to `kind` and default index 0. `list` never mutates `seq`/focus;
  `next`/`prev`/`focus` require an entry (`no_attention`/`attention_not_found`).
- `dir reveal` paths are attempted relative to the current listing or as given
  (absolute/`..`/symlink allowed); file reveals select parent+entry (a hidden/
  backup target is only selected when its visibility flag is on), directory
  reveals navigate into it and clamp/select entry-only rows (no synthetic `..`
  parent row; hidden/backup filtering still applies to entries). `dir` file ops resolve `path`/`name`/`from`/`to`/
  `target` relative to the current listing dir or as attempted, reject invalid
  syntax (NUL/control/drive-like) and root deletion before mutating, and let OS
  permission/missing/non-directory errors surface structurally. chmod/touch
  resolve symlink targets with normal OS semantics and use descriptor-relative
  parent fds without following a swapped final symlink. `chmod` parses its
  `mode` before any filesystem mutation and never echoes raw mode text in
  errors; `link` creates a symlink to the attempted target path (relative
  targets stay relative, missing targets may be dangling).

### Single area root, split duplication, and duplicate-view targeting (todo 034/041/156)

There are no user-visible window/area tabs. The area owns one frame/pane split
tree (splits preserved: multiple panes, orientation/ratio/history/scroll/focus)
with no tab bar and no reserved tab-bar row; each pane shows exactly one view.
One view ID can still appear in multiple panes (split duplicates the current
view), and buffer switching uses the shared MRU buffer ring (`focus`,
`open-file`, `bury`, `buffers`). The wire layout keeps `kind:"pane"` leaves
carrying a single `view` plus `scroll`/`viewport`/`history`, and `kind:"split"`
nodes. **Canonical contract decision:** for `.state`/`.frame`/`.trace`/restore
schema compatibility the layout retains one implicit area layout record at
`layout.tabs[0]` (`id:"tab-0"`, `view`/`title`/`kind` metadata for the active
pane's view, `active_tab:"tab-0"`, `active_tab_index:0`,
`tab_bar_hidden:true`) and the same `root` tree mirrored at top level. That
record is never user-visible and never multi-tab; all panes start at `y:0` and
use the full content rows.

- **Placement (no tab creation):** every open/create/replace path — `open-file`,
  `open-dir`, built-ins, Markdown, Code session create/attach/subagent lanes,
  top/processes, shell/compile/runline output, restore — installs the view by
  replacing the active pane's current view in place, or into the requested
  split (`open_in:"split"`, `pane split`). The previous view stays live in
  `views`/the shared MRU ring for switching; background Code/subagent views may
  stay detached until focused via the ring/attention. No path creates a tab or
  tab bar. `open-file`/`open-dir` with `open_in:"split"` split the active pane
  and show the opened document/Dir view in the new focused pane while leaving
  the source pane untouched (an already-open view's existing pane occurrence
  remains where it is, so a view ID may appear in multiple panes).
- **Removed tab op:** `tab` remains accepted only as a structured compatibility
  error: every action returns `ok:false`, `code:"unsupported"`,
  `reason:"tabs_removed"`, `no_mutation:true` with no `seq` bump/publication
  (role/base_seq preconditions still apply). No tab ID/action/index semantics
  execute and multi-tab requests are deterministic no-ops.
- **Split placement:** `pane action:"split"` takes its source as explicit
  `pane` else the active pane and its view as an explicit
  `view`/`session`/`path`/`dir` target else the source pane's `view`; it
  duplicates that view into a new focused pane (`view`, scroll 0) leaving the
  source pane's view/scroll/history and other panes untouched (empty source
  creates an empty pane). New splits start at ratio 0.5.
- **Explicit pane wins:** wherever an op takes `pane` (`focus`, `history`,
  `view-scroll`, `pane focus/close/max/split/resize`), that pane is targeted
  directly in the single root; explicit `pane` plus a view/session/path/dir
  target on `focus` shows that view in the named pane (`view_not_found` if the
  view does not exist).
- **`paneShowingView` (active-pane preference):** active pane if it shows the
  view, else the first pane in layout order showing it, else `paneForView`.
  Used by `focus` without explicit `pane`, `attention` focus/next/prev,
  `view-scroll` with a view target, and the published surface `scroll`/
  `viewport` summary.
- **`paneForView` (active-pane fallback):** active pane if it shows the view,
  else the first pane in layout order showing it. Used by `pane close`/`max`
  with a view target, `bury`, and other view-target operations (e.g. Code
  session attach/open). `history` uses the explicit pane or active pane
  (copies across panes keep independent histories); `view-scroll` uses explicit
  pane, else `paneShowingView` for a view target, else active pane.
- **Lifecycle/restore:** `pane close` removes only the target/active pane leaf
  (existing views/buffers stay indexed/detached for reopen) and collapses its
  parent split to the sibling preserving a sibling split's ratio, focusing the
  surviving sibling's deterministic active pane when the closed pane was
  active; closing the last pane rejects `last_pane` with no mutation. `pane
  max` closes all other panes preserving the target/active pane's
  view/scroll/history and deterministic focus. Restore preserves the single
  root/split layout, duplicated pane views, per-pane history/scroll, active
  pane and focus. Legacy restore files with multiple area tabs or legacy v1
  per-pane-tab layouts migrate deterministically: the active tab's tree becomes
  the live root (active pane occurrence selected per pane), and views unique to
  other tabs/extra legacy occurrences remain live/detached in `views` and the
  shared MRU ring so no buffer is lost; tab metadata/duplicate layout is dropped
  safely and invalid/extra tab metadata is salvaged; 0-tab blank layouts
  normalize to a blank single implicit area.

### Service responsiveness under load (additive, todo 031)

- **Async large Dir reads:** small listings (<=512 entries and <=2 ms) are read
  synchronously on the serialized loop to preserve exact baseline ordering for
  existing tests. Larger listings are probed with a bounded budget and handed to
  one background worker; the request stays pending and no response/`seq`/event
  is emitted until the complete listing is available and applied atomically.
  Repeated `dir`/`open-dir`/`goto-home` navigation while a read is in flight
  queues in arrival order behind it (bounded at 64; overflow is rejected with
  `queue_full`, `no_mutation:true` and `queue_bound:64`), preserving
  stale-`base_seq`, read-only, path-attempt validation, selection/marks/history and
  response/audit semantics. Large `@home` listings (including `goto-home` and
  `open-dir @home`) use the same bounded probe/worker path and keep only the
  fixed alias path/title (never the absolute host path). Typing, Code/agent
  updates, scroll, state, view and lifecycle requests are never queued behind
  a Dir read. `lifecycle action:"status"` exposes additive
  `dir_async:{pending,queued,queue_bound,watch_refreshing}` (no paths/contents).
  Shutdown cancels the worker read and joins it; no goroutine/file descriptor
  leaks.
- **Watcher refresh off-loop:** watcher-driven listing refreshes use the same
  bounded probe/worker path; rapid changes coalesce per listing (newest wins;
  an active read is re-run once when dirtied). Adaptive full/quick scan
  throttling includes idle backoff for large unchanged trees while preserving
  nested-change detection, pane-attached scope, stale-mark pruning and one
  coalesced `source:"dir-watch"` publish per changed observation. `lifecycle`
  exposes additive watcher/file-watcher counters for boundedness/soak checks; no
  path or content values are included.
- **Large-file/stream:** no protocol change; existing windowed snapshots/
  coalesced Code updates remain bounded, and large-file open stays synchronous
  in the core (measured in `service-responsive-check.mjs`/`large-file-check.mjs`).
  Todo 049's focused check reports per-action large-Dir p50/max and concurrent
  typing/status stall, flat-root plus 40x10x100 deep-tree idle watcher soaks,
  stream CPU/RSS/publish/payload metrics, and the committed before/after
  evidence/commands in `RESPONSIVENESS.md`; `--bench` remains baseline-compatible
  without requiring 031-only `dir_async` fields.

### Edit preconditions (`base_seq`)

Any mutating op (`open`, `apply`, `save`, and every M3-T6 mutating semantic op)
accepts optional `base_seq` (a non-negative integer; malformed values return
`invalid_base_seq`). The service
checks `base_seq` against the current `seq` in the serialized loop immediately
before applying the mutation. If stale (`base_seq != seq`), it returns a
structured conflict and changes nothing (no core mutation, no `seq` bump, no
workspace write, no subscription event):

```json
{"v":1,"type":"response","id":"x","ok":false,"code":"conflict",
 "error":"base_seq 0 is stale; current seq is 1",
 "seq":1,"base_seq":0,"current_seq":1,
 "state":"(state ...)","frame":"(frame ...)","view":{...}}
```

For legacy v1 connections the conflict response includes the current canonical
`state`/`frame` and `view` at `seq` so a client can rebase/retry. For
negotiated windowed (`view_schema:2`/`view-window-v1`) or `view-only-events`
connections the conflict response omits canonical `state`/`frame` (never
materialized or transmitted), adds `state_omitted:true` and
`frame_omitted:true`, and carries only the current negotiated `view` plus
`seq`/`base_seq`/`current_seq`; this keeps conflict payloads bounded on large
files. Conflict-caused-by-stale-`base_seq` still leaves context state, files,
and `seq` unchanged. Omitting `base_seq` applies unconditionally in serialized
order. Multiple clients share this `seq`, so a stale agent or window client
conflicts identically.

## Structured `view`

`view` is the host-renderer payload; `state`/`frame` are the canonical text
contracts produced from the same core. All legacy view fields/rows below stay
present and unchanged for compatibility (they describe the core's active
editable buffer); M3-T6 adds `view_schema`, `active_view`, `views`, `layout`,
and `domain` alongside them. External/listing mutations update `seq` and the
new fields, while the canonical `.state`/`.frame` contracts remain core-editable
state (unchanged bytes).

```json
{
  "seq": 5,
  "size": {"cols": 80, "rows": 24},
  "viewport": {"cols": 80, "rows": 24, "buffer_rows": 23,
               "status_row": 23, "first_line": 0},
  "buffer": {"name": "a.txt", "id": 1, "mode": "text", "modified": false,
             "point": 11, "mark": null, "text": "alpha\nbeta\n"},
  "point": {"offset": 11, "line": 1, "col": 5},
  "cursor": {"x": 5, "y": 1},
  "scroll": {"x": 0, "y": 0},
  "rows": [
    {"row": 0, "kind": "buffer", "text": "alpha...padded to cols", "attrs": "000..."},
    {"row": 23, "kind": "status", "text": "echo: Saved...padded", "attrs": "222..."}
  ],
  "visible_lines": ["alpha", "beta", "", "..."],
  "prompt": {"active": false, "kind": "minibuffer", "text": ""},
  "echo": "Saved",
  "modified": false,
  "status": "echo: Saved"
}
```

- `rows` has one entry per frame row (padded to `cols`, with frame attrs);
  `kind` is `buffer` or `status`. `visible_lines` has raw (unpadded) buffer
  lines for the visible buffer rows.
- `buffer` is `null` when no buffer is open. `mark` is an integer or `null`.
  Additive `mark_active` (bool) reports whether the mark is the active visual
  selection; `A-w` copy clears it without removing the persistent `mark`.
- `point` is the byte offset plus 0-based codepoint line/column; `cursor` is
  the frame-clamped cell position for the same point.
- Legacy `scroll` stays `{x:0,y:0}` for the top-level buffer view unless the
  focused editable view has a pane scroll; pane scrolling uses `view-scroll`
  and is reported in `layout.root` and the surface's `scroll`/`viewport`.
  Reserved top-level `scroll` remains `not_implemented`.
- `prompt` reflects the active prompt/search or the inactive `minibuffer` kind.

### Editable region/clipboard apply responses (additive)

Editable buffer `apply` keys/commands include `C-space` (mark toggle),
`C-x o` (`open line`; command alias `open-line`: insert one `\n` at point or
replace the active selection with one `\n`, leaving point at the insertion or
selection start before the break, matching CodeMirror `splitLine`),
`A-w`/`A-w` (copy: with an active selection copies mark..point, clears visual
selection/`mark_active` while keeping the persistent mark, never edits text or
moves point; with an inactive mark still copies point..last mark; with no mark
echoes `Set a mark first` and mutates nothing), `C-w` (cut: removes the region
and clears mark/selection), `C-k` (cut line with kill-ring coalescing),
`C-y` (yank/paste: inserts and stores an inactive mark at insertion start),
`A-y`/`A-y` (yank roll), `C-x C-x` (mark exchange),
`A-d`/`A-Delete`/`A-Backspace`/`A-BS` (delete next/previous word),
`A-c`/`A-l`/`A-u` (case word), `A-t` (transpose words), `C-x t` (transpose
chars), `A-=` (count region), `C-A-a`/`C-A-e` (top level start/end), and
commands `set-mark`/`mark-set`, `unset-mark`/`mark-unset`, `mark-exchange`,
`set-selection <anchor> <point>` (additive pointer-selection command described
below), `copy`, `cut`, `cut-line`/`kill-line`, `yank`/`paste`, `yank-roll`/
`paste-roll`, `yank-text <text>` (external clipboard paste), `delete next
word`, `delete previous word`, `capitalize word`, `lowercase word`,
`uppercase word`, `transpose words`, `transpose chars`, `count region`,
`top level start`/`top level end`, `complete`. Mutation responses for
copy/cut/cut-line/delete-word add an optional bounded object
`"clipboard":{"action":"copy|cut|cut-line|delete-word","text":"...","bytes":N}`
(max 256 KiB per entry; kill ring max 32 entries / 2 MiB total). Text is never
included in the structured `view`, subscriber events, canonical state/frame,
or service logs. Code/Dir/Markdown/builtin/processes and read-only-role views
keep existing `read_only_view`/`capability_denied`; shell/compile output views
use the same editor core as transient editable buffers for edit/command roles
(todo 154, see the editable output-buffer contract below).

`["command","set-selection",anchor,point]` is additive for host pointer
gestures (drag, shift-click, double/triple-click). Both arguments must be
non-negative base-10 integers (missing arguments fail with `set-selection needs
anchor and point`; invalid/negative values fail with `set-selection offsets
must be non-negative integers`). It atomically clamps both byte offsets to the
current buffer length, sets `mark = anchor`, `point = point`, `has_mark = true`
and `mark_active = true`, and emits a `set-selection` effect
`["set-selection", buffer_name, anchor, point]` plus only the existing
`buffer.<name>.point` and `buffer.<name>.mark` result diffs. No new canonical
`.state`/`.frame`/`.trace` fields are added; existing `set-point`,
`mark-set`/`mark-unset`, `mark-exchange`, copy/cut/yank behavior is unchanged.
Go core/service and the C slice implement the same semantics and are covered by
the Go unit test plus C/Go scenario parity (`../scenarios/examples/set-selection.scn`).

## Unified surfaces, layout, Code streams, and Dir (M3-T6)

`view_schema: 1` adds generic surface entries so editable documents,
external-stream Code/agent views, and structured listing views share one
context, layout, focus, and command model. Surface taxonomy:

| `kind` | `surface` examples | `editable` | Payload / semantics |
| --- | --- | --- | --- |
| `editable` | `document` | `true` | Text buffer with `buffer`, `point`, undo/redo/save, canonical text contracts; only editable surfaces accept text edits/undo/save. |
| `external-stream` | `code-session`, `code-subagent`, tool/prompt/permission/diff/search views | `false` | Live streamed parts/rows/cells/actions, session/subagent identity, prompt/permission/question state; not undoable text. While the `code-sessions` builtin surface is open, `domain.sessions[]` also carries bounded derived `first_message`/`last_message` one-line previews (first user message, most recent user/assistant text) and additive closed catalog rows (`closed:true`, `view:""`, `status:"closed"`) for the host Code Sessions browser; omitted otherwise and never persisted to restore. |
| `listing` | `dir` | `false` | Structured rows/columns/cells/selection/marks/status/actions, cursor, sort/filter, worktree path/revision/invalidation, filesystem refresh. |
| `builtin` | `about`, `options`, `samples`, `man`, `buffers`, `describe`, `describe-command`, `describe-bindings`, `messages`, `vc`, `search`, `test-buf`, `code-sessions` (per-directory keyed; open/focus creates or reuses the view for the active buffer current dir, optional `dir` override, title `Code Sessions: <dir>`, `builtin.dir` + `current_dir`; close removes one dir view), `attention`, `code-new` (multi-instance) | `false` | Persistent read-only host-rendered built-in surface (todo 098, todo 173 `test-buf`, todo 206 `search`, Code Sessions browser `code-sessions`, Code Overview `attention` with alias `code-overview`, `code-new` persistent New Code Session drafts); service exposes safe `builtin:{surface,mode,restore_policy,cursor,selected?,line_count?}` identity/state plus bounded code-new draft fields only, no host-rendered content. Appears in `views`/`ring`/layout/restore and follows normal focus/bury/tab/split/close lifecycle. |
| `compare` | `compare` | `false` | Service-owned read-only unified patch view from the `compare` op (GAP-02): bounded patch `lines[]`/window, `line_kinds[]`, `compare:{a,b,modes,line_count,hunk_count,line_kinds,truncated,read_only}`; no editable buffer or source mutation. Restore persists only source buffer names and rebuilds the patch. |

Tool output, prompt/permission/question state, and diff/search results are
structured rows/cells/actions within external-stream surfaces (or future
external-stream surface aliases), not separate hardcoded protocol kinds; adding
one does not change layout/focus/role rules. External rows may also carry
additive optional `spans[]` (`{start,end,style}` byte offsets into `text`,
using the same bounded Markdown style tokens as rendered Markdown views),
`links[]` (`{start,end,href,kind,text}`), `code_lang`, `code_label` (right-
aligned language tag overlaid on the first code line), and
`code_block`/`block_cols`/`code_pad_cols` (row-wide alternate fill and Markdown
indent pad kept outside the fill) for styled Code assistant text and web-tool
Markdown results (Markdown tables use the same bounded `table-header`,
`table-cell`, and `table-rule` style tokens in box-drawn grid rows); rows
without
these fields keep the plain text/cells contract, and the raw message/output
remains in `external.parts[]`. Layout/workspace and context/domain
objects live in `layout` and `domain`:

```json
{
  "view_schema": 1,
  "active_view": "view-0",
  "views": [
    {
      "id": "view-0", "kind": "external-stream", "surface": "code-session",
      "title": "Code: Fix parser", "editable": false,
      "lines": ["Fix the parser bug", "..."], "line_count": 8,
      "rows": [{"row": 0, "id": "part:inbox_1", "kind": "user",
                "text": "Fix the parser bug", "cells": [...], "hit": {...}}],
      "cursor": {"kind": "none", "row": 0, "col": 0, "line": 0, "offset": 0, "x": 0, "y": 0},
      "selection": {"kind": "none", "row": 0},
      "actions": [{"op": "code-prompt", "session": "ses_main", "label": "Prompt"}],
      "scroll": {"x": 0, "y": 0},
      "viewport": {"cols": 80, "rows": 22, "first_line": 0},
      "external": {
        "adapter": "fake-opencode", "session_id": "ses_main",
        "parent_session_id": "", "lane": "main", "lane_kind": "main",
        "title": "Fix parser", "agent": "build", "model": "gpt-5",
        "provider": "openai", "variant": "medium", "status": "busy",
        "parts": [{"id": "...", "type": "user|text|reasoning|tool|error", "text": "...",
                   "tool": "read", "status": "completed", "input": {...}, "output": "..."}],
        "permissions": [...], "pending_permission": {"id": "perm_1", "action": "edit", "resources": ["parser.go"]},
        "questions": [...], "pending_question": {"id": "form_1", "title": "...", "fields": [...]},
        "prompt": {"active": true, "last": "Fix the parser bug", "queued": [], "blocked": "permission"}
      }
    }
  ],
  "layout": {
    "active_pane": "pane-0", "focus": "view-0",
    "tabs": [{"id": "tab-0", "view": "view-0", "title": "Code: Fix parser", "kind": "external-stream"}],
    "active_tab": "tab-0", "active_tab_index": 0, "tab_bar_hidden": true,
    "root": {
      "kind": "pane", "id": "pane-0",
      "rect": {"x": 0, "y": 0, "cols": 80, "rows": 23},
      "view": "view-0", "scroll": {"x": 0, "y": 0},
      "viewport": {"cols": 80, "rows": 23, "first_line": 0},
      "history": ["view-0"], "history_index": 0
    }
  },
  "domain": {
    "context": {"id": "ctx", "workspace": "workspace-0", "worktree": "workspace-0"},
    "workspace": {"id": "workspace-0", "kind": "workspace", "root": "."},
    "worktree": {"id": "workspace-0", "kind": "worktree", "root": "."},
    "sessions": [{"id": "ses_main", "parent_id": "", "lane": "main",
                  "lane_kind": "main", "agent": "build", "model": "gpt-5",
                  "provider": "openai", "variant": "medium",
                  "title": "Fix parser", "status": "busy",
                  "prompt_active": true, "view": "view-0"}],
    "files": [{"path": "parser.go", "view": "view-2", "modified": false, "editable": true}],
    "attention": [{"kind": "permission", "id": "perm_1", "session": "ses_main", "view": "view-0"}]
  }
}
```

- `views` contains every surface in creation order (`view-0`, `view-1`, ...),
  each with common fields (`id/kind/surface/title/editable/lines/line_count/
  rows/cursor/selection/actions/scroll/viewport`) plus kind-specific fields
  (`buffer`/`point`/`modified` for editable; `external` for external-stream;
  `listing` for listing; `processes` for processes/top; `markdown` for rendered
  Markdown; `builtin` for persistent built-in surfaces). Editable entries omit
  streaming `rows` when not applicable; external and Dir entries carry generic
  rows/cells/hit/actions so a renderer does not need per-kind hard-coded state.
  Built-in entries expose only safe metadata in `builtin` (`surface`, `mode:
  "read-only"`, `restore_policy`, live-only `cursor`/`selected`/`line_count`)
  and no content/lines/window payload.
- Domain files/sessions: `domain.files` lists every editable view's buffer
  (hidden/buried views and tab-closed buffers too), deduplicated by buffer ID,
  with safe `path`/`view`/`modified`/`editable` plus additive runtime
  `modified_on_disk`; `*scratch*`/non-file buffers are visible in `views` but
  excluded by the host dirty-file check. `domain.sessions` lists external
  Code/subagent sessions with additive runtime `prompt_active` (omitted when
  false; true while `prompt.active`) so hosts can treat `busy`/`running`/
  `retry`/`prompt_active` as busy; neither field is persisted in restore.
- Provider retries are transient status, not transcript: `session.retry.scheduled`
  and `session.status` `retry` update additive `external.retry_attempt` /
  `external.retry_message` (replaced in place, cleared by real transcript work,
  idle/error/interrupt, never persisted to restore). The Code tail renders one
  status line `🔁 retry N: <message>` instead of permanent `retry attempt N`
  rows.
- Host network identity is watched by the service (2s poll, non-container
  interfaces, persisted under the runtime dir). A changed fingerprint marks
  container-backed Code views `external.net_stale:true` and renders a
  `Network changed ... (interrupt to restart now)` note. A stale container's next
  `code-prompt`/`code-steer` (or `code-interrupt`) stops/removes it and starts a
  fresh container from the saved supervisor spec (data/session store preserved),
  queues the prompt, reattaches, and clears `net_stale`.
- External identity: `external.session_id`, `parent_session_id`, `lane`
  (`main`|`subagent`), `lane_kind` (`main`|`call`|`adopt`), `title`, `agent`,
  additive `model`/`provider`/`variant` (omitted when absent; populated from
  create/attach session info, `session.agent.selected`/
  `session.model.selected` events, and history metadata, with attach result
  authoritative over older history), `status`
  (`idle`|`busy`|`running`|`done`|`stopped`|`error`), streamed `parts`
  (with tool input/output/status), `permissions`/`pending_permission`,
  `questions`/`pending_question`, and `prompt` queue/blocked state. Subagent
  lanes create separate views in the single area (main takes the active pane;
  background subagent lanes stay live/detached in views/ring) and remain
  separate sessions/views.
  Tool rows render Bred-style end marks rather than a bracketed status:
  completed/done calls end with ` ✔`, error/failed calls (or an error field)
  end with ` ✘`, and pending/running/stopped calls carry no mark. Tool head
  rows omit the literal `Tool ` prefix, carry additive `tool_details:"open"|
  "closed"` when the call has detail rows, and can be toggled with `code-row`
  `action:"toggle-details"` (the host draws `▾`/`▸`/`➔` arrows and emphasises
  the leading word).
  Tool diff parts carry additive `additions`/`deletions`/`hunks` counts; diff
  lines carry an additive `line` (new-file line parsed from `@@` hunk headers)
  and per-diff-row `open-file` actions use that line. Tool-error parts
  (`status:"error"` or non-empty `error`) add a `tool-error` row/attention item.
  Folded `session.instructions` notes render a `kind:"instructions"` summary
  row (`📜 instructions updated: <up to 5 files>`) with additive
  `tool_details:"open"|"closed"` when the clipped update text is present;
  summary continuation and expanded detail rows use `kind:"note"` with
  `part:<id>:summary:<n>` / `part:<id>:detail[:<n>]` IDs. Details default
  folded, wrap at the pane width, and toggle via `code-row`
  `action:"toggle-details"` on the summary `part:<id>` row (the host draws the
  same `▾`/`▸`/`➔` arrow on the leading `📜 instructions updated` handle).
  Compaction events (`session.compaction.started`/`ended`/`failed`) update one
  replaceable part per compaction cycle so started and ended share one row.
  They render a `kind:"compaction"` summary row using Bred's clamp marker and
  phrasing (`🗜️ compacting the context`, `🗜️ context compacted`,
  `🗜️ context compaction failed`, with `(<reason>)` when present); the
  clipped ended summary or failed error becomes a folded `kind:"note"` detail
  row (`part:<id>:detail[:<n>]`) toggled by the same disclosure arrow/handle
  and default-closed `tool_details` contract as instructions notes.
- Attention: `domain.attention` entries mean a session is waiting on the user.
  Built deterministically across external views in creation order:
  permissions, questions, a stopped `tool-error` (only when a main-session
  turn ended with an unrecovered failed tool call as the latest work part),
  `error`/reattach errors, and `ready` (a main-session turn ended normally and
  is waiting for review or the next prompt). Tool failures the agent recovers
  from and historical failed tool parts are transcript rows only; subagent
  `done` does not emit `ready`. Focusing/selecting a session clears a plain
  `ready` turn-end item; pending permission/question, stopped tool-error, and
  error items are not cleared by focus and clear when the user acts
  (prompt/answer/approve), the session becomes busy again, an error/reattach
  recovers, or the owning view closes. `row_id` is `permission:<id>`,
  `question:<id>`, `part:<id>:tool-error` for stopped tool errors,
  `part:<id>` for ready/error targets (including the active chronological
  error part for reattach/execution errors), and the `attention` op navigates
  them (`next`/`prev`/`focus`/`list`); focus activates the owning view in the
  pane actively showing it (active pane first, then first showing pane in
  layout order), else the active/containing pane.
- Layout: there is one area root layout tree with no tab bar. For canonical
  compatibility `layout.tabs` always contains exactly one implicit layout
  record at index 0 (`id:"tab-0"`, `view`/`title`/`kind` metadata for the
  active pane's view), with `active_tab:"tab-0"`, `active_tab_index:0` and
  `tab_bar_hidden:true`; it is never user-visible and never multi-tab.
  `root` is the single layout tree (pane rects always start at `y:0` and use
  the full content rows; no reserved tab-bar row): either a `pane` or a
  `split` (`orientation: vertical|horizontal`, `children` with rects); panes
  carry one `view`, `scroll`, `viewport`, and `history` (never per-pane
  tabs/active_tab/tab_index). Pane rects are computed deterministically from
  the context size (content rows = size rows - 1). Additive pane viewport geometry keeps raw `viewport.rows` equal to
  `rect.rows` and adds bounded `modeline_rows` plus `content_rows`
  (partitioning raw rows, >=0): non-Dir surfaces keep `modeline_rows=1` plus
  `content_rows=rows-1` and service scroll/reveal/window row math uses content
  rows below the modeline (minus processes summary/header rows); Dir surfaces
  report `modeline_rows=0` plus `content_rows=rows` (top-line-as-modeline:
  the pinned Dir path header is the top row, with no extra modeline row above
  it) and service scroll/reveal/window math subtracts only the fixed Dir
  path-header row from raw content rows (visible listing rows = rows - 1).
  Both fields are emitted explicitly even when `modeline_rows` is 0, and
  canonical `.state`/`.frame` contracts stay unchanged. Split nodes carry an additive optional `ratio` (first-child fraction,
  bounded 0.1..0.9, default 0.5) emitted only when non-default so existing
  default snapshots remain byte-identical; `pane action:"resize"` addresses
  splits by deterministic child-path (`root`, `root.0`, `root.1`, ...). A split
  duplicates the active view into a new pane without changing the source pane,
  so one view ID may appear in multiple panes; each pane keeps its own
  scroll/history. Surface `scroll`/`viewport` report the showing occurrence
  (active pane first, then first showing pane in layout order), and restore
  preserves the single root/split layout, cross-pane duplicate view IDs, the
  implicit single tab record, active pane, focus and per-pane history/scroll.
  Legacy multi-tab restore files migrate to this single root with other-tab
  views preserved detached in the MRU ring. See "Single area root, split
  duplication, and duplicate-view targeting" above for the complete placement
  and resolution rules.
- Dir listing: `listing` carries `kind:"dir"`, `path` (work-relative or the
  absolute/`..` attempt as given), `parent` (keyboard parent-navigation target
  metadata, omitted/empty when no canonical parent), `header` (todo 116
  owner-follow-up Trich-style chrome metadata: `{icon:"dir", path,
  segments:[{label, path, kind}]}` with `kind` `root`/`segment`/`alias`; for
  ordinary listings `header.path` is the canonical absolute filesystem path
  resolved from the listing path against the launch WorkRoot base (symlinks
  resolved), and segments are the clickable root `/` (target `/`) followed by
  every absolute prefix component (`/home`, `/home/matt`, ..., full path);
  every segment target is that exact canonical absolute directory, sent via
  `dir action:"navigate"` through normal bounded Dir navigation. Bounded
  read-only `@samples`/`@home` aliases are the documented virtual-path
  exception: their absolute host roots never enter views/logs/restore, so they
  expose confined alias labels/targets (`@samples`, `@home`, `@home/<sub>`).
  Metadata is bounded (max 4096-byte path, 64 segments keeping root plus the
  deepest suffix, labels capped at 256 bytes); overlong/invalid targets are
  rejected/no-op by host/service path checks),
  `worktree`, additive
  `show_hidden`/`show_backups` booleans, sorted/filtered `entries` (`name/path/
  kind/size/mtime`, plus additive `hidden`/`backup` booleans and safe file
  metadata `mode`/`uid`/`gid`/`user`/`group`; symlinks also carry
  `link_target` and `link_broken`), `columns`,
  `cursor`, `selection`,
  `sort` (canonical `name-asc`|`name-desc`|`size-asc`|`size-desc`|`time-asc`|`time-desc`; legacy `name`/`size`/`time` inputs normalize to `name-asc`/`size-asc`/`time-desc`), `filter`, `marks`, `status`, `revision`, and
  `invalidation:{mode:"refresh"|"watch", revision}`. Hidden (dot-prefixed) and
  backup (`~`-suffixed) names are filtered by default (both flags false,
  matching Electron Bred's default `dir.show.hidden=0`/`dir.show.backups=0`);
  the filter applies consistently to entries, display rows, cursor/selection
  clamping, visible `marks`, reveal targeting, sort/filter, and watcher
  signatures/changes. Listings are entry-only: there is no synthesized `..`
  parent row and peers (`dirRowCount`/cursor/selection/windowed rows/reveal/
  restore) are zero-offset over actual entries (an empty listing renders
  `Empty directory`). `header` is host-rendered top chrome (the Dir pane's top
  modeline-equivalent row under top-line-as-modeline), never a selectable/
  markable/windowed listing row; Dir viewport geometry is `modeline_rows=0`/
  `content_rows=rows` and cursor/scroll/window bounds exclude only that fixed
  header row so visible listing rows are `rows-1` and the final entry stays
  reachable at the bottom clamp. Rows expose
  `name/kind/size` cells and actions (`dir`, `open-file`); parent navigation
  stays on keyboard/actions (`dir up`, `^`, `C-x C-j`, history `back`).
  Root/absolute path semantics: opening `/` lists the filesystem root with
  title `Dir /`, `path:"/"`, canonical `/<name>` entry and selection paths
  (never `//<name>`), omitted/empty `parent` metadata (never a synthetic
  workspace `.` parent), and no `..` parent row; `up` at `/` is a safe
  deterministic no-op refresh and `back`/history still returns between `/` and
  previously visited directories. `parent` is omitted/empty whenever a listing
  has no canonical parent (workspace base without profile roots, `/`, and
  `@samples`/`@home` roots); workspace-relative `.`/`sub` child paths keep
  their existing lexical form (`sub/name`). Absolute child joins are canonical
  for entries, selection, marks, reveal, open/enter, file operations and
  watcher updates, while OS errors for missing/non-directory/denied paths stay
  structured (no app-level workspace confinement).
  Live invalidation: the service-side watcher (M5-T1/M6-T8) scans pane-attached Dir views every
  `--dir-watch-interval` ms, detects create/delete/rename/size/content changes
  (including nested entries), refreshes entries preserving sort/filter,
  visibility flags, and selection by path (clamped if gone), prunes marks
  whose marked paths no longer exist (exact/descendant; out-of-band
  rename is delete+create so the stale old mark is pruned and the new path is
  not auto-marked), keeps valid marks sorted/unique, increments revision, sets
  `invalidation.mode:"watch"`, bumps `seq` once per changed tick, and publishes
  an update with audit `{source:"dir-watch",actor:"watcher"}`; no change emits
  nothing. On large listings, `open-dir`/`dir` navigation/refresh and
  watcher-driven refreshes do bounded synchronous probes and hand full
  directory reads to one background worker; responses still contain only the
  final authoritative listing (never a stale/partial result), preserve
  op/`seq`/audit/`base_seq` semantics, and serialize `open-dir`/`dir`/
  `close-buffer`/`restore-save` requests in arrival order while pending.
  Other requests (typing/apply, Code/agent ops, view/status) are not blocked.
  The filesystem root `/` watcher observes immediate top-level entries only
  instead of recursively scanning the entire filesystem.
  At most one large read is in flight and at most `64` directory requests may
  be parked behind it; overflow returns structured `queue_full`
  (`no_mutation:true`, `queue_bound:64`). Workers cancel/join on context stop
  and apply only results for the current path/view generation (no stale result
  overwrites a newer navigation; OS/symlink path attempts are preserved). Changes to currently filtered hidden/backup names (including nested
  names under filtered directories or directory metadata caused by filtered
  children) do not trigger watcher updates; once shown, hidden/backup changes
  are detected normally. Explicit `dir refresh`/`reveal` keep
  `invalidation.mode:"refresh"`.
  File ops (`create`, `mkdir`, `rename`, `delete`, `copy`,
  `chmod`, `touch`, `link`) and `mark`/`clear-marks`/`reveal` are edit-role
  `dir` actions with `base_seq` preconditions and no mutation on error; each
  mutating action refreshes the listing and watcher baseline, so the watcher
  does not emit a duplicate update for the action's own change. Marks/selection
  survive restore and the watcher re-establishes.
- **Read-only views:** when the focused surface is `external-stream` or
  `listing`, `apply` text/key/command events (except window-global `resize`/
  quit) and `save` return structured `{"ok":false,"code":"read_only_view",
  "view_id":..., "kind":..., "op":..., "editable":false}` with no state change,
  no file write, and no `seq` bump. `resize`/quit remain window-global.
  Unauthorized or unknown Code session ops return structured errors
  (`session_not_found`, `session_required`, `permission_not_found`,
  `question_not_found`, `adapter_error`, `code_unavailable`); `code-config`
  adds `agent_not_found`, `model_not_found`, `variant_unsupported`, and
  `model_unavailable` (model catalog 503), all with no mutation/`seq` bump.
- **Surface authority / oracle split (D19):** Electron Bred is the strict
  oracle only for text editing behavior (keymaps, commands, modes, and existing
  text-editing scenarios/contracts). It is not a UI parity contract for Code or
  Dir. For Code/agent views, opencode API/DB/events are the source of truth and
  Electron `ext/code` plus `test/code-events.mjs`/`test/fake-oc.mjs` are
  behavioral references for session/subagent/prompt/permission semantics. For
  Dir, the filesystem is the source of truth and Electron Dir UX is a reference,
  not bug-for-bug parity.
- **Adapter events and consistency:** the fixture adapter loads
  `fixtures/opencode-session.events.jsonl` (main session, subagent lane,
  prompt/tool output, permission, question) before serving; live adapter events
  are delivered through the same serialized loop, update the affected external
  view (and parent/subagent lanes/attention), increment `seq`, and publish an
  update snapshot with audit `{source:"opencode", actor:"adapter:<name>"}`.
  External Code transcript rows wrap regular `user`, `text` and `reasoning`
  message lines to the pane width (wrap width = pane columns - 3, reserving
  the host Code box inset/border/padding); wrapped continuation rows keep the
  part's `kind`/meta footer and unique `:<n>` row ids, and rebuild when the pane
  width changes. External views additively expose `last_tokens` (latest session
  `session.step.ended` token sum: input+output+reasoning+cache.read+cache.write,
  ignoring zero totals) and `context_limit` (selected model's catalog
  `limit.context`, seeded from fixture models and remembered from
  code-config catalog/model lookups) for the host under-bar token strip.
  Multiple clients (window + agent) therefore observe the same `seq`/view.
  Todo 025 coalesces publishes without losing events: adapter emits go through
  an ordered non-dropping queue; each serialized-loop turn drains at most 128
  already-queued events without blocking, applies every event in order (each
  event that changes state still increments `seq` deterministically), and
  schedules one complete snapshot publish on a ~16 ms coalescing timer
  (handled by the event-loop select, so `view-scroll`/typing/state requests are
  never stuck behind the coalescing window). The published snapshot carries
  the final applied `seq` and last changed event's audit. `__reattach.*` control
  events are publication barriers: any pending snapshot is flushed before the
  attached/error transition. Complete snapshots make coalesced intermediate
  updates safely collapsed; final state/order and deterministic `seq` are
  unchanged.
  HTTP/SSE translation follows opencode v2 events (`ext/code/event.mjs`
  references); M4-T1 validates the live path against a real local opencode
  server process and mock v2 server, with the real Docker container gap
  documented in `m4/README.md`. M6-T16 resolves `info.id` for
  info-only `session.renamed/updated` (updating existing sessions), preserves
  question option `value` (label fallback), normalizes form option `value`
  with the same label fallback (duplicate form ids no-op), sanitizes live
  permission metadata through the same bounded non-secret sanitizer as restore
  (`metadata.callID` retained live only as a duplicate of top-level `call_id`),
  and handles `session.agent.selected`/`session.model.selected` events (and
  agent/model metadata in session info/history) by updating external/domain
  selection state and publishing when changed. M6-T11 hardens the HTTP/SSE client:
  SSE backoff capped 10 s and escalates on silent 200 close, bounded error-body
  drain, JSON body-read/null rejection, credential/URL-userinfo redaction in
  errors, and duplicate discovery/restore-ref session de-dupe; structured
  `adapter_error` leaves `seq`/view/state unchanged and leaks no token/password.
- **Host client:** the C Wayland host parses `layout`/`views`/`external`/
  `listing`, renders pane rects with no tab bar (host companion 157 removes
  tab-bar rendering/commands/keys), active surface lines/cursor/focus,
  and routes focus/pane/scroll/Dir/Code semantic ops with
  `source:"window"`, `actor:"window"`, and `base_seq`. Host script steps
  (`--script`, `--ppm-step-dir`) provide deterministic headless Weston
  acceptance for Code+subagent -> file jump/edit/search/save/split -> return,
  and Dir listing -> open/edit/refresh. M4-T1 adds tool/diff `open-file`
  actions plus `code-open` (jump to the view's open-file action path/line) and
  `code-question` (form reply/cancel) script commands; `m4/`
  contains the combined fixture/acceptance/metrics/real-server smoke. M5-T3
  adds additive parsing/logs (`service_domain`, `service_attention`,
  `service_session`, listing revision/invalidation/marks, external pending
  question), a window-owned transient prompt (`info host_prompt`), native
  service-mode keys (`A-g n` attention next; `C-x n` unbound;
  `C-x d/2/3/o/b/[/]/p/v/i/C-f`, Dir/Code keys),
  `attention`/Dir-op/`open-file-new`/`code-answer`/`code-cancel-question`
  script commands, and Dir row pointer selection; `m5/` contains
  the M5 fixture/perf/gate/workflow and blockers.

### Session restore and async Code/agent reattach (M3-T5)

Split layout nodes accept an additive optional `ratio` field (finite number
0.1..0.9; omitted means 0.5). Restore validates ratio bounds/type and rejects
invalid values at load before serving; old restore files without ratios load
with 50/50 geometry, and new saves roundtrip resized ratios and rects.

M6 additions to restore (additive, schema v1 compatible): attention cursor
`attention_index`/`attention_id` optional fields restore saved position if the
item still exists else deterministic clamp; external turn-end waiting state
`awaiting` (`ready`/`tool-error`) with bounded safe `awaiting_row_id`/
`awaiting_part_id` preserves Code Overview ready/stopped-tool-error items
across restart until focused/acted on (historical reattach replay does not
clear them); restored pane scroll `y` is clamped
to current content; listing filter/marks/history/worktree are validated/
normalized; empty question/queued slices persist as `[]`; safe non-secret
permission metadata roundtrips through a bounded sanitizer (credential-like
keys/values dropped).

Restore belongs to the context/service layer, not the window process. Each
context owns one restore file (`--restore-file PATH`), one runtime dir/socket,
and one token; restoring/stopping one context never touches other context
processes, sockets, tokens, or workspaces.

**Lifecycle:**

1. Start a v1 service with `--restore-file PATH` (file absent is fresh, path
   configured). Build state through normal semantic ops (Code main/subagent
   views, editable buffers, panes/focus/history/scroll, prompt/permission
   state).
2. A command-role client calls `restore-save`. The service encodes and
   atomically replaces `PATH` (`0600`). Or start without `--restore-file` and
   `restore-save` returns `restore_unconfigured`.
3. Stop the service cleanly (`quit`/`lifecycle action:"quit"`/SIGTERM) or close
   the window. Window detach is just a socket disconnect and never stops the
   context or agent containers; in fixture/HTTP mode the external session refs
   survive independently of the context process.
4. Restart the service with the same launch cwd, `--context-id`, `--restore-file`,
   and opencode adapter. The file is validated/loaded before serving. The first
   usable frame immediately contains restored editable buffers/point/mark/
   modified text, layout tree/rects (including additive split `ratio`
   fields; old files without ratios restore at 0.5), single implicit area
   record, active pane, focus, pane scroll, and view history; Code/subagent views carry restored identity/
   placement/title/status/prompt/permission/question UI state with
   `external.reattach:"pending"` and no streamed parts.
5. OpenCode session/subagent reattach runs asynchronously without blocking the
   frame or editor mutations. Fixture mode simulates surviving sessions by
   replaying only fixture events for restored session refs after
   `--opencode-reattach-delay MS`; HTTP mode starts its SSE stream immediately
   and delays restored-session discovery/replay by the same delay, then refreshes
   from live events and `/message` history. Each live change increments `seq` and publishes update
   snapshots with audit `{source:"opencode", actor:"adapter:<name>"}`; the
   restored view stays `reattach:"pending"` while replay is in progress and
   transitions to `external.reattach:"attached"` only when replay settles
   (`__reattach.done`; HTTP discovery replay completes before live SSE).
6. Degraded HTTP SSE-only fallback (REST discovery fails for every restored
   session, but the event stream connects): unrelated live events never settle
   pending views; only a live event naming a specific pending restored session
   settles that view, and remaining pending views stay pending until their own
   event or the reattach timeout.
7. A restored session absent from the fixture or an HTTP container that stays
   silent without replay progress for `--opencode-reattach-timeout MS` transitions to
   `external.reattach:"error"` / `status:"error"` with `external.error`, a
   chronological transcript error part row in the external view, and a domain
   attention entry `{kind:"error", id:"reattach:<session>", session, view,
   action:"reattach", row_id:"part:<error-part-id>", message}`; stale pending
   permissions/questions/queued prompts are cleared. Other views, editor
   buffers, and other contexts remain usable and unblocked. If the session
   later proves reachable (late `__reattach.done`/`__reattach.live`, accepted
   prompt, busy/execution-start event, or real transcript work), the active
   error/reattach state and attention clear and the view becomes
   `reattach:"attached"`; the historical error part stays in transcript order
   above later messages.

**Restore file schema v1 (`schema:"trich-restore"`, `version:1`):**

```json
{
  "schema": "trich-restore", "version": 1, "context_id": "ctx", "seq": 42,
  "size": {"cols": 80, "rows": 12},
  "workspace": {"id": "workspace-0", "kind": "workspace", "root": "."},
  "worktree": {"id": "workspace-0", "kind": "worktree", "root": "."},
  "current_buffer": "notes.txt", "echo": "",
  "buffers": [
    {"name": "notes.txt", "point": 4, "mark": 12, "modified": true,
     "text": "line-1\nline-2\n..."}
  ],
  "views": [
    {"id": "view-0", "kind": "external-stream", "surface": "code-session",
     "title": "Code: Fix parser",
     "external": {
       "adapter": "fake-opencode", "session_id": "ses_main",
       "parent_session_id": "", "lane": "main", "lane_kind": "main",
       "title": "Fix parser", "agent": "build", "status": "busy",
       "container_ref": "fake-opencode:ses_main",
       "permissions": [{"id": "perm_1", "action": "edit",
                        "resources": ["parser.go"], "call_id": "call_2"}],
       "questions": [{"id": "form_1", "title": "Choose scope",
                      "session_id": "ses_main", "fields": []}],
       "prompt": {"active": true, "last": "Fix the parser bug",
                  "last_id": "inbox_1", "queued": [], "blocked": "permission"}
     }},
    {"id": "view-2", "kind": "editable", "surface": "document",
     "title": "notes.txt", "buffer": "notes.txt"}
  ],
  "layout": {
    "active_pane": "pane-1", "focus": "view-0",
    "tabs": [
      {"id": "tab-0", "view": "view-2", "title": "notes.txt",
       "kind": "editable", "active_pane": "pane-1", "focus": "view-0",
       "root": {"kind": "split", "orientation": "vertical",
                "ratio": 0.4,
                "rect": {"x": 0, "y": 0, "cols": 80, "rows": 12},
                "children": [
                  {"kind": "pane", "id": "pane-0",
                   "rect": {"x": 0, "y": 0, "cols": 32, "rows": 12},
                   "view": "view-2",
                   "scroll": {"x": 0, "y": 3},
                   "history": ["view-0", "view-2", "view-1", "view-2"],
                   "history_index": 3},
                  {"kind": "pane", "id": "pane-1",
                   "rect": {"x": 32, "y": 0, "cols": 48, "rows": 12},
                   "view": "view-0", "scroll": {"x": 0, "y": 0},
                   "history": ["view-0"], "history_index": 0}
                ]}}
    ],
    "active_tab": "tab-0", "active_tab_index": 0, "tab_bar_hidden": true,
    "root": {"kind": "split", "orientation": "vertical",
             "ratio": 0.4,
             "rect": {"x": 0, "y": 0, "cols": 80, "rows": 12},
             "children": [
               {"kind": "pane", "id": "pane-0",
                "rect": {"x": 0, "y": 0, "cols": 32, "rows": 12},
                "view": "view-2", "scroll": {"x": 0, "y": 3},
                "history": ["view-0", "view-2", "view-1", "view-2"],
                "history_index": 3},
               {"kind": "pane", "id": "pane-1",
                "rect": {"x": 32, "y": 0, "cols": 48, "rows": 12},
                "view": "view-0", "scroll": {"x": 0, "y": 0},
                "history": ["view-0"], "history_index": 0}
             ]}
  },
  "domain": {
    "context": {"id": "ctx", "workspace": "workspace-0", "worktree": "workspace-0"},
    "workspace": {"id": "workspace-0", "kind": "workspace", "root": "."},
    "worktree": {"id": "workspace-0", "kind": "worktree", "root": "."},
    "sessions": [{"id": "ses_main", "parent_id": "", "lane": "main",
                  "lane_kind": "main", "agent": "build", "title": "Fix parser",
                  "status": "busy", "view": "view-0",
                  "container_ref": "fake-opencode:ses_main"}],
    "files": [{"path": "notes.txt", "view": "view-2",
               "modified": true, "editable": true}]
  },
  "refs": {
    "adapter": "fake-opencode",
    "containers": [{"id": "fake-opencode:ses_main", "session": "ses_main",
                    "adapter": "fake-opencode"}],
    "agents": [{"session": "ses_main", "agent": "build",
                "container": "fake-opencode:ses_main"}]
  }
}
```

Restore file rules:

- **Editable buffers:** persisted restore names remain canonical work/profile-
  relative safe paths validated for the restore format (reject absolute paths,
  `..`, drive-like prefixes, NUL/control chars); this restore-format check is
  separate from live path access, where absolute/`..`/symlink/file attempts are
  performed with OS semantics. Buffer names must be unique; `restore-save`
  rejects a duplicate buffer name with `restore_write_failed` instead of
  writing an unloadable file, and duplicate names in an input file remain a
  fatal whole-file validation error. Additive optional `path` preserves a
  buffer's canonical workspace-relative file path when its short display
  `name` resolves elsewhere under the launch root (kept relative, never a raw
  absolute path), so a restored short name still matches/reopens its real
  file. Unmodified buffers reload from the current
  buffer/launch-cwd filesystem (filesystem is truth per D19; if the file vanished and
  persisted text exists it restores modified); modified buffers require and use
  the persisted `text` and stay `modified:true` until saved. `save-as` updates
  the persisted buffer path/title/domain; `revert-buffer` reloads disk truth
  and clears modified/undo/redo. File baselines and `modified_on_disk` are
  runtime-only and never persisted; loading a restore re-stats all restored
  editable files to recompute fresh baselines (clearing any stale on-disk flag,
  while modified restored text keeps its persisted text and a current-disk
  baseline so saving is safe when disk did not change). `point`/`mark` are
  clamped to text bounds; per-pane `scroll`/history, the single area layout
  root, active pane and focus are restored. **Canonical decision (todo 156):**
  new saves always write exactly one implicit layout record at `layout.tabs[0]`
  (`id:"tab-0"`, `active_tab:"tab-0"`, `active_tab_index:0`,
  `tab_bar_hidden:true`) mirroring the same root tree, preserving canonical
  schema/wire compatibility without any multi-tab behavior. Restore version 1
  accepts that single-record schema, legacy multi-tab layout files
  (`layout.tabs[]` with per-tab `root`) and legacy per-pane-tab layouts (pane
  nodes with `tabs`/`active_tab`/`active_tab_index`): the active tab's tree
  becomes the live single area root and all other tabs'/extra occurrences'
  views remain live as detached `views` entries in the shared MRU `ring` so no
  buffer is lost, while tab/duplicate layout metadata is dropped and invalid
  extra metadata is salvaged safely without dangling view/pane IDs. Legacy
  blank/0-tab files (blank root with no view references/focus) normalize to a
  blank single implicit area (no synthetic fallback view/tab, live detached
  views preserved). Panes always use the full content rows (`y:0`, no reserved
  tab-bar row), `layout.tab_bar_hidden:true` is always present, and socket
  startup's implicit launch-dir Dir view lives in the same no-bar area. Undo/redo stacks, the
  kill ring/clipboard/region text, and an active minibuffer prompt/search are
  transient and never persisted or logged; loading a restore clears any
  in-memory kill-ring/clipboard state so prior text cannot cross restore
  isolation.
- **External Code views:** identity (`session_id`, `parent_session_id`, `lane`,
  `lane_kind`, `agent`, additive `model`/`provider`/`variant`, `title`,
  `status`; absent model fields remain backwards-compatible on restore),
  layout placement, reconstructible
  prompt/permission/question UI state, explicit row cursor/selection
  (`row`, `row_id`, `items`; absent means default row-0 non-persistent), and
  additive turn-end waiting attention state (`awaiting` `ready`/`tool-error`,
  `awaiting_row_id`, `awaiting_part_id`; validated as safe row IDs, rejected
  without echoing values when malformed) are restored. Selection reconciles by
  saved `row_id` when present else clamps the saved index once replay settles.
  Reattach history replay does not clear restored waiting attention; attach
  settle keeps it (unless the session proves busy), and focusing a restored
  `ready` item still acknowledges it. Streamed `parts`/tool output/transcript are
  intentionally not persisted or duplicated; they repopulate on live reattach.
  `container_ref`, `buffer_id`, `buffer_work`, and `mount_refs` are bounded
  relative/identifier refs only; container passphrases, host mount paths, and
  opencode URLs/bearer tokens are never persisted. Profile config values/options/
  commands/bindings/places/roots are never persisted either.
- **Shell/compile output views:** persist only view identity (`kind:"output"`),
  surface (`shell`/`compile`), layout placement, and a generic `Shell`/`Compile`
  title. Command text, cwd, output bytes/lines, user-edited text, point/mark/
  selection, undo/redo, `edited` metadata, exit metadata, diagnostics and
  environment values are never persisted; restored output views are cleared
  empty editable transient buffers (`editable:true`, `restored:true`,
  `status:"restored"`, not running, generic title, no command/cwd/output/
  diagnostics) that cannot rerun; edits made to a restored placeholder are
  ephemeral, never resaved/persisted, never file-saveable (`not_file_buffer`),
  and never leak secrets into restore/canonical state. Stored/legacy output
  titles are normalized to the generic placeholder on load.
- **Listing/Dir views:** path/sort/filter/cursor/marks/history and additive
  `show_hidden`/`show_backups` flags (optional booleans defaulting to `false`
  when absent; non-boolean/unknown JSON values still reject the whole file
  cleanly without echoing the bad value) are restored and entries are re-read
  from the workspace filesystem. On load, a stale absolute listing path (or
  history/mark path) that equals/is inside the active workspace/profile root is
  repaired to its canonical relative path (`.` for the workspace root);
  outside-root/escaping/control/alias/symlink-unsafe paths and invalid
  history entries/marks are dropped or the listing view is skipped/quarantined
  without being read/followed. Invalid sort/filter/worktree/surface fields and
  cursor/revision fall back to safe defaults; stale listing titles are
  regenerated canonically from the repaired path. Mark paths remain stored even
  when their hidden/backup entries are currently filtered from listing state.
  When the runtime `--profile-config` is active, leading-`..` relative Dir
  paths/history/marks are accepted only when they resolve within the active
  configured roots (without persisting the profile config itself); without
  profile roots such paths are outside the workspace and skipped/dropped.
  Restored parent navigation is recomputed with normal OS parent semantics.
- **Context/domain refs:** `context_id`, workspace/worktree identifiers (root
  is workspace-relative `.`), session/agent/container identifiers only. A
  restore file whose `context_id` does not match the service `--context-id` is
  rejected, preserving per-context isolation. Future/unknown schema versions
  are rejected cleanly (`exit 2`). Mixed binary versions are limited to the
  same binary in this repo (single Go binary); the version gate is tested with
  a `version:2` restore file. Invalid domain session/file/container/agent refs
  (including dangling view refs, invalid domain file paths and invalid
  workspace/worktree id/root values) are quarantined/dropped on load with
  safe diagnostics; invalid attention cursor index/id is clamped/cleared.
  Tokens/capability secrets never appear in restore files, snapshots,
  contracts, logs, or restore-save responses. Decoded restore files are
  bounded (buffers/views/layout depth/entries) and loaded transactionally:
  whole-file structural/corruption cases are rejected without partially
  mutating a live service, per-view/entry salvage records only fixed safe
  reason codes/counts (no untrusted field values), and validation errors do
  not echo untrusted field values. A later `restore-save` after salvage writes
  a valid canonical restore file (no quarantined invalid paths/titles).
- **Compare views:** persist only view identity (`kind:"compare"`, `surface:"compare"`), layout/ring placement, and `compare:{a,b}` source buffer names. Patch lines, hunk rows, and source text are never persisted; restored compare views rebuild the diff from the restored source buffers (skipped safely when either source buffer is missing/ephemeral or the diff exceeds bounds). Output/transient sources are not restored as compare sources.
- **Built-in surface views:** persist only view identity (`kind:"builtin"`),
  canonical `surface`/`title`, layout placement/history/scroll, and a safe
  `builtin:{surface, mode:"read-only", restore_policy}` metadata object;
  `about`/`options`/`samples`/`buffers`/`describe`/`describe-command`/
  `describe-bindings`/`test-buf`/`attention` use `restore_policy:"identity"` (host rebuilds deterministic
  content) and `man`/`messages`/`vc`/`search` use `restore_policy:"cleared"`
  (transient host content never restored; Search query/results stay host-only). Host-rendered content, About version/PID/locations, Options
  bridge/config values, Messages logs, Man pages/paths, VC repository/diff/log
  content, selection/cursor/line_count, targets, tokens, and environment values
  are never persisted. Restore validates the surface allowlist, deduplicates to
  one record per surface (`seenBuiltins`), repairs invalid mode/restore_policy/
  title to canonical read-only defaults, quarantines unknown surfaces,
  malformed built-in views, built-in fields on non-built-in views, and
  duplicate surface views per salvage rules, and rejects unknown/secret JSON
  content inside the built-in metadata transactionally without echoing values.
  Restored built-in scroll is preserved (bounded 0..1000000) when line count is
  unknown; live selection/cursor/line_count reset to defaults.
- **Per-view/layout salvage:** invalid/unsafe editable/external/processes/
  markdown/builtin/output views are skipped (never accepted); malformed processes
  sort/filter/cursor/selected fields and listing fields repair to safe defaults;
  missing/unsafe buffer refs skip the referencing view. After view salvage,
  the single area root/panes/history/active pane/focus/current buffer and
  implicit tab record are repaired so no dangling `view-*`/tab/pane ids remain;
  skipped views are removed from the MRU ring and domain refs, empty panes
  receive a deterministic valid fallback view, and if no valid view remains an
  editable view for a valid restored buffer (or a fresh `*scratch*`
  buffer/view) plus a valid fallback implicit record is created (canonical
  blank layouts stay blank). Structural layout corruption (invalid node
  kind/split orientation/children/ratio or duplicate/invalid pane ids) and
  duplicate view/buffer/process-session identities remain fatal whole-file
  validation errors (`exit 2`).
- **Async reattach / update semantics:** restored Code views have
  `external.reattach:"pending"` (rows include `Reattaching <session>...`), then
  `"attached"` with live parts, or `"error"` + chronological error part/attention on failure;
  late successful attach/live activity clears the active error state and leaves
  the error part in transcript order.
  Reattach mutations advance `seq` and publish one coalesced snapshot per
  changed event to subscribers. `restore-save` itself does not change `seq`.
  Editor mutations/steering work immediately after the first restored frame;
  missing/unreachable containers never block the editor or other contexts.
- **Restore bounds note:** restore accepts >32 buffers/views dynamically up to
  the structural bounds (`restoreMaxBuffers` 4096, `restoreMaxViews` 512);
  legacy C slice parity remains constrained to its canonical <=32 fixtures.
- **Limitations:** fixture reattach is a deterministic simulation of surviving
  sessions; HTTP/SSE reattach is exercised against a mock server in
  `restore-check.mjs` and against a real local opencode v2.4.4 server process
  in `m4/real-smoke.mjs`; a real Docker container run remains an
  environment gap (M4-T1). Real container orchestration/lifetime is external to the
  Go service (containers outlive window/context restarts as deployment
  responsibility); the Dir listing watcher is refresh-only, while open
  editable files have the bounded stat-based background watcher above (no
  recursive scanning or content hashing). `restore-save` is explicit (no
  implicit save on every mutation); a service stopped dirty without
  `restore-save` restores the last saved file.

## Windowed view v2 (`view-window-v1`, `view_schema: 2`) and view-only events (M7-T16)

This is an additive, negotiated mode for host clients. Existing clients/tests
that send a legacy `hello` keep `view_schema: 1`, full `lines[]` /
`buffer.text`, `state`/`frame` on every subscription event, and byte-identical
canonical `.state`/`.frame`/`.trace` and legacy v1 wire output. `hello` now
advertises the supported capabilities `view-window-v1`, `view-only-events`,
`view-range`, and `view-point` in `capabilities` but negotiates nothing unless
requested:

- Request `"capabilities":["view-window-v1"]` and/or `"view_schema":2` selects
  `view_schema: 2` (windowed views); response echoes `view_schema: 2`,
  `negotiated_capabilities`, and `view_schema_supported:[1,2]`.
- Request `"capabilities":["view-only-events"]` (alone or with
  `view-window-v1`) makes this connection's subscriptions omit `state`/`frame`
  from update events (including the initial subscribe snapshot). Unknown
  capability strings are ignored; malformed `capabilities`/`view_schema`
  returns `invalid_request` with no state change.
- Negotiation is per connection and per subscriber. Multiple clients share one
  context; mixed legacy and v2 subscribers receive their own encoding from the
  same serialized snapshot/seq. Legacy subscribers keep the exact legacy event
  shape/bytes. Snapshots build and encode each negotiated view schema lazily and
  at most once per snapshot, independent of the last handled client (`s.cur`):
  a windowed + `view-only-events` subscriber gets only the bounded windowed
  view JSON (no legacy full rows/lines/text and no state/frame materialization),
  while any legacy subscriber (or an explicit `state`/`conflict` response)
  builds the legacy view/state/frame as before.

### Windowed entries (`view_schema: 2`)

`views[]` entries keep `id/kind/surface/title/editable/line_count/rows/cursor/
selection/actions/scroll/viewport` and kind-specific fields (`buffer`, `point`,
`modified`, `external`, `listing`), but the heavy payload is bounded:

- `lines[]` is omitted from entries and `buffer.text` is omitted from entries
  and top-level `buffer` (metadata name/id/mode/modified/point/mark remain,
  plus additive todo 149 `buffer.first_line`: the bounded UTF-8-safe document
  first line, at most 4096 bytes, emitted only in negotiated windowed views so
  the host can apply first-line mode detection without full buffer text; never
  logged and absent from legacy v1/restore files). Top-level `visible_lines`
  keeps only display-truncated viewport rows, and `rows`/external/listing rows
  are the windowed subset for active views.
- Live panes (and the focused view) carry
  `window: {start_line, lines[], line_count, content_revision,
  dirty_from_line?, truncated?, truncated_lines?, truncated_window?, limits}`.
  It is the pane's content viewport rows (minus the fixed Dir path-header row
  for Dir listings, where `modeline_rows=0`/`content_rows=rows`, or minus
  processes header rows after the one non-Dir modeline row) plus 4 lines
  overscan above/below, clamped to the line count. `start_line` is 0-based; `line_count` is the full underlying
  line count. `content_revision` is a monotonic per-view generation (>=1, never
  reused for changed content) with exact M7-T23 semantics:
  - **Editable views:** advances only when the underlying buffer's text content
    actually changes, backed by a per-buffer `textGen` counter bumped on text
    mutation (`replaceTextRange`/`setText`) and initialized on buffer creation
    (no full-text compare/scan per snapshot on large buffers). It advances
    exactly once per accepted event/snapshot that changes text: type/key
    insert/delete/replace, undo/redo when text changes, query-replace
    replace/replace-all, and newly created/opened or restored buffer content
    first observed (switching to an existing unchanged buffer does not advance
    it). It does **not** advance on cursor movement/search/prompt navigation,
    `set-point`, scroll, resize, focus/tab/pane/history/attention/dir/code
    ops, save with unchanged content, mark/echo-only, no-op `type ""`/empty
    edit, or rejected/base_seq-conflict events.
  - **External views:** advance when their own derived content/render
    generation changes: part text/tool/diff/output/input/status/error, header
    identity/title/agent/model/provider/variant/status/reattach, prompt
    active/last/queued/blocked, permissions/questions, and row
    cursor/selection state. Unrelated typing, Dir navigation, focus/tab/pane
    ops, duplicate/no-op adapter events and other seq-only changes do not
    advance it. Backed by per-part mutation/text generations + a tail/header
    key + a selection generation, so checking revisions never rescans the full
    transcript.
  - **Listing views:** advance when the listing `revision` changes (entries/
    file metadata, watcher refresh, refresh/invalidation, path navigation,
    sort/filter, show-hidden/show-backups visibility and marks); cursor/nav
    `move`/`select` changes alone do not advance it (they remain accurate in
    cursor/selection fields).
  - **Output views:** advance when their visible output lines, status/exit/
    error/truncation or diagnostics/diagnostic index change; unrelated
    operations do not advance them.
  - Legacy v1 view bytes still omit `content_revision`/`dirty_from_line` and
    remain byte-for-byte unchanged.
  - **`dirty_from_line`** (0-based) is present only on modified editable
    windows that have an edit hint. It is updated only on actual text mutation
    of an existing buffer, to the 0-based line of the mutation start offset
    (insert point line, delete start line, query-replace match start line; for
    whole-buffer undo/redo/`setText` the line of the first changed byte;
    multi-line inserts report the edit start line, not the post-edit point
    line). The existing M7-T16 line-5000 single-character edit satisfies both
    and still reports `5000`. It is never updated by cursor movement, scroll,
    focus/pane/history, mark/echo, or no-op/rejected events; it clears on
    save and whenever the buffer is no longer modified (e.g. undo back to the
    unmodified state), and is omitted when unmodified/unset (including fresh
    open/restore until the first edit). Legacy v1 view bytes omit both fields.
- Inactive/detached views (including views not currently shown in any pane) carry
  metadata/`line_count`/`content_revision` only: no `window`, no `lines[]`, no
  `rows[]`, no `buffer.text`, no Markdown `lines`/render payload, no inactive
  output `buffer`/`point`/`cursor` duplication, and no surface `actions[]` in
  negotiated windowed views. Layout/focus/domain/cursor/selection/marks and
  Code attention/session identity remain accurate for host focus/tab/pane/
  history/scroll/Code/Dir/attention actions; focusing a view restores its full
  active payload. Todo 025 serves inactive windowed external/listing/output
  entries from light cached descriptors (row counts/IDs, Dir rows, output line
  count) without building full transcript rows or copying output lines.
  Windowed `external.prompt.last`/queued prompt previews are bounded to 240
  bytes; legacy `view_schema:1` keeps full prompt text. Windowed top-level
  legacy `rows`/`visible_lines` are omitted (null) because pane `views[]`
  entries provide the windowed content; legacy `view_schema:1` keeps them.
- Todo 025 derived caches: external-stream rows are cached per part block
  keyed by per-part mutation/text generations; streaming text/reasoning delta
  bursts append only the new suffix to the cached block (sublinear in
  transcript size per coalesced batch), active views lazily materialize blocks
  and serve bounded windows/legacy flat payloads without mutating cached
  slices; aggregate materialized external rows across a context are soft-capped
  at 131072 rows and non-focused views are dropped back to light descriptors
  (line counts/IDs stay exact and rows rebuild lazily). Dir sorted/filtered
  entries and display rows are memoized per content/state key; legacy output
  `lines[]` copies are cached per output generation. Windowed
  external-stream entries omit the full streamed transcript: `external.parts`
  is emitted as an empty array (identity/status/prompt/permission/question
  metadata is unchanged) and transcript content is served through the bounded
  `window`/`rows` subset for active views; legacy `view_schema: 1` entries keep
  the full `external.parts` payload.
- Deterministic caps: `max_lines: 256`, `max_line_bytes: 4096`,
  `max_bytes: 262144` (256 KiB shared across all windows in one view snapshot,
  measured on JSON-encoded display bytes), `overscan: 4`. Long display lines
  are cut at a UTF-8 rune boundary and end with `…` (U+2026);
  `truncated:true`, `truncated_lines` (count), and `truncated_window:true`
  (cap/budget cut) are deterministic structured degrade flags, with `limits`
  always reported. The full buffer text is never truncated for editing/saving:
  subsequent edits/undo/save are byte-exact.
- Editable window extraction uses the M7-T15 per-buffer line index
  (`lineStarts`/`lineSlice`, O(rows + log N)) and point/line lookups use the
  indexed `pointLineCol` memo; no full-text split/scan is done per view row or
  snapshot. External/listing windows slice their existing in-memory rows.
- `view-range` is the explicit bounded range op for nonvisible lines (for
  host jumps/search reveal); it uses the same line truncation and 256 KiB byte
  budget, caps `count` at 256 (sets `truncated_window`), returns empty
  `lines:[]` at/beyond `line_count` without clamping the echoed `start_line`,
  and is allowed for `read-only` clients.
- `view-point` (M7-T23) maps a 0-based global `line` and 0-based display cell
  `col` (default 0) to an exact byte `offset` in editable buffer text (and
  editable shell/compile output buffer text, todo 154) without
  sending full text, using host `offset_for_text`/`expand_line` cell rules:
  tabs advance to the next multiple of 8 columns (`TAB_WIDTH=8`), a click in
  the middle of a tab stays at the tab start unless `col` reaches the tab end,
  control/C0 bytes and each `utf8CpNext` rune/lead-byte step (including invalid
  bytes) occupy 1 cell, past end-of-line clamps `offset` to `line_end`, and
  past EOF clamps `offset` to `len(text)` (matching `offset_for_text`) with the
  last line reported and `col` clamped to its display width. Response:
  `{ok,view_id,line,col,offset,line_start,line_end,line_count,
  content_revision}` with resolved/clamped `line` (last line past EOF) and
  `col` (clamped to line width; requested cell when inside a tab). Target
  resolution mirrors `view-range`; shell/compile output views use the output
  editable buffer line index; external/listing/Markdown/builtin/processes
  targets return `read_only_view` with `{view_id,kind,op,editable:false}`;
  malformed/missing/negative/overflow/absurd (`>1073741824`) parameters return
  `invalid_request`. It uses `lineStarts`/`lineSlice` O(log N + line bytes),
  never copies/scans full text, never increments `seq`, mutates state/files,
  or publishes subscriber events, and is allowed for `read-only` clients.
- `outline` (Bred `ext/outline` equivalent) exposes the pure Outline fold
  service without host folding UI: target resolution mirrors `view-range`
  (default focused editable view); `line` defaults to the buffer point line;
  heading detection and range boundaries follow Bred
  `ext/outline/outline-fold.mjs` exactly (one or more `*` followed by JS
  whitespace; deeper headings included; same/shallower stops; trailing final
  empty line excluded; no foldable range when no body lines). Range offsets are
  native byte offsets (ASCII equals Bred's UTF-16 offsets; line numbers match
  Bred for all UTF-8). It is a pure read query: no `seq` bump, no view/file
  mutation, no event/publish, no restore persistence; non-editable targets
  return `read_only_view`, and malformed/out-of-range requests return
  `invalid_request` with no mutation. Host command `outline foldable` (service
  editable surfaces) consumes this op at point and logs `outline_fold` plus a
  `Foldable: lines A-B`/`Heading (no body)`/`Not a heading` echo.

### Lazy canonical snapshots and view-only events

- With `view-only-events`, subscription events have the shape
  `{audit?, event:"update", seq, subscriber, type:"event", v:1, view}` — no
  `state`/`frame`. Canonical state/frame texts are built lazily only on an
  explicit `state` (or a legacy subscriber event / legacy conflict response
  that needs them), so a windowed view-only context doing edits does not
  rebuild or resend full-text canonical contracts.
- Canonical `state`/`frame` bytes are produced by the unchanged core builders
  and equal legacy v1 and direct scenario output byte-for-byte. A v2
  connection's explicit `state` response carries the same canonical strings
  and its windowed `view`. Conflict responses for a v2/windowed (or
  view-only-events) connection omit `state`/`frame` (with `state_omitted:true`
  and `frame_omitted:true`) and carry only the bounded current `view`, `seq`,
  `base_seq`, and `current_seq`; legacy v1 conflict responses keep their exact
  `state`/`frame`/`view` shape. Response/event key shapes, `seq`, `base_seq`
  conflict no-op, audit metadata, subscriber mailbox bounds/drops, socket
  response queue overflow, and token non-leak rules are unchanged.

### Open/restore size policy

The Go native service has no fixed 32-buffer cap: `open`/`open-file`
(current/split/create, Dir actions, agent/script requests), `close-buffer`,
bury/focus/switch and restore operate over dynamic buffer storage, so opening
33/64/128+ distinct files in one context succeeds subject to normal memory and
per-buffer text/undo budgets (the legacy C slice keeps its fixed 32-buffer
baseline for <=32 canonical fixtures). Canonical `.state` lists every open
buffer (sorted by name) without truncating at 32.

Editable `open`/`save` remain deliberately uncapped so large files stay
editable/saveable. The restore file has explicit payload caps: `restoreMaxBytes`
(16 MiB), enforced symmetrically on load and on `restore-save` (an oversized
encoding fails explicitly with `restore_write_failed` instead of writing an
unloadable file), and structural bounds `restoreMaxBuffers` (4096 decoded
buffers; rejected above with a clear `restore has too many buffers (N; max
4096)` validation error before mutation), `restoreMaxViews` (512), layout
nodes/depth/entries and list entries (4096). Validation still enforces schema,
context/workspace ids, duplicate buffer names/ids, current-buffer/ring/layout
consistency, path/control rules, no tokens/secrets, and atomic `0600` writes;
a modified buffer can therefore be openable yet too large to fit a restore
file, in which case the mismatch is explicit, not silent. Window caps do not
limit open/edit/save/restore text. Host buffer-list display rows remain
windowed/bounded independently.

### Host C client (`service-client.c/.h`)

`service_client_attach` stays the legacy v1 path used by the current
`wayland-host.c` renderer/tests (no capability request, full text/lines
parsed exactly as before). `service_client_attach_windowed(..., view_window,
view_only_events, ...)` opts in for a future renderer task. The parser accepts
`window`/`line_count`/`content_revision` metadata and stores window lines and
metadata (`has_window`, `window_start_line`, `window_line_count`,
`window_content_revision`, `window_has_dirty_from_line`,
`window_dirty_from_line`, `window_truncated`, `window_truncated_lines`,
`window_truncated_window`, `window_limit_*`) on `ServiceViewEntry` without a
full-file copy. Window parsing is length-aware and bounded (client caps 512
lines / 16 KiB per line / 256 KiB total): NUL/control bytes become spaces,
invalid UTF-8 bytes become `?`, overlong lines are cut at a UTF-8 boundary and
end with `...`, and metadata flags record degradations. Legacy entries parse
as before.

Limitations: inactive windowed Markdown entries omit their rendered line and
style payload and inactive external/listing entries omit surface `actions[]`;
the active/focused entry carries the full bounded payload. Windowed entries omit
`external.parts` (empty array; active views carry the bounded window/rows
transcript subset) while Dir listing entry metadata is still carried for
active/inactive entries
(window caps bound the line-window payload); syntax cache consumption of
`content_revision`/`dirty_from_line` is future work. `view_schema:2` windows are
driven by pane scroll (the cursor can lie outside the window until scrolled),
`view-range` is the bounded way to fetch other lines, and `view-point`
(M7-T23) is the read-only click-to-offset op for editable views.

## Subscriptions

`subscribe` creates a subscriber on the requesting connection with a
server-assigned deterministic id (`sub-0`, `sub-1`, ...) and writes events to
that connection. `since_seq` is optional and must be a non-negative integer;
`since_seq > current seq` returns `invalid_since_seq` with `current_seq` and
creates no subscriber.

- Response: `{"ok":true,"subscriber":"sub-0","seq":N,"queue_bound":K, ...}`
  (echoes `since_seq` when supplied).
- Initial snapshot:
  - omitted `since_seq`: an event snapshot at the current `seq` is queued.
  - `since_seq < current seq`: one coalesced snapshot at current `seq` is
    queued (there is no event log; the latest complete snapshot covers the
    gap).
  - `since_seq == current seq`: no initial event; the next mutation emits one.
- Every subsequent accepted mutation publishes one complete snapshot to each
  subscriber on every connection:
  `{"v":1,"type":"event","event":"update","subscriber":"sub-0","seq":N,
    "state":"...","frame":"...","view":{...},"audit":{...}}`
  (`audit` only if that mutation carried `source`/`actor`). Subscribers whose
  connection negotiated `view-only-events` (M7-T16) receive the same event
  without `state`/`frame`, with the v2 windowed `view` if `view-window-v1` was
  negotiated; legacy subscribers keep this exact shape. Exception: a
  windowed connection's `view-scroll` response already carries the
  authoritative `view`/`seq`, so that requester's own duplicate update event
  is omitted; other subscribers still receive the scroll update event.
- Legacy events carry the full `state`/`frame`/`view` snapshot at `seq`, so old
  events are safely droppable/coalescible; windowed view-only events carry the
  bounded windowed `view` plus `seq`/`subscriber`/`audit` and coalesce the same
  way.

### Slow-subscriber policy (nonblocking editor)

Each subscriber has a bounded pending mailbox (`--subscribe-queue N`, default
`4`) and its own pump goroutine. Publishing never blocks the serialized editor
loop: if the mailbox is full when a new snapshot arrives, the oldest pending
snapshot(s) are dropped (`dropped` counter increments) and the latest snapshot
is kept. The pump writes queued events to the transport; at most the bound
pending entries (plus one in-flight write) are held. Events are complete
snapshots, so dropping older ones cannot lose current state.

On stdio there is one shared stdout stream; the peer not reading stdout still
backpressures the shared pipe for responses and events alike (a transport
property); the nonblocking guarantee is that subscriber publication/mailboxing
never blocks the context loop. On the socket transport each connection has its
own writer: responses go through a bounded queue (`--response-queue`, default
`64`); overflow or write timeout closes only that slow client, subscribers have
bounded/coalescing mailboxes, and other clients/editor mutations continue
unimpeded. The policy is tested deterministically by `service_test.go`'s
`TestSlowSubscriberNonBlocking` / `TestSocketResponseQueueNonBlocking` and by
`socket-check.mjs` (paused/non-reading subscriber while 120 serialized edits
continue on another connection).

## Shell run/compile and run-this-line/region/code sources (additive)

`shell-run` (edit role, `seq++`/publish on success) runs one bounded async
`/bin/sh -c` command in the workspace and streams output into an editable
transient `output` view (todo 154; see the editable output-buffer contract
below). Fields: optional `action:"run"|"rerun"` (default `run`), optional
`surface:"shell"|"compile"` (default `shell`), `command` for explicit runs,
optional `cwd` (work-relative or absolute/`..`/symlink path attempt; default source file directory or
`.`), optional `timeout_ms` (positive int; omitted/0 means no timeout, no upper cap), and reserved response
metadata `view`/`view_id`/`shell` (kind/command/cwd/status/exit_code/running/
truncated/output_bytes/output_limit/timeout_ms/error/restored). Existing
`shell-interrupt` (`view?`) cancels a running command's process group.

Additive source modes resolve command text from the focused editable buffer
without requiring `command` (or with an explicit editable `view` target):

| `command_source` | fields | behaviour |
| --- | --- | --- |
| `command` (default when absent) | `command` required | explicit prompt/API command, unchanged |
| `line` | optional 0-based `line` (default cursor line) | runs that exact line; empty/whitespace line -> `invalid_request` with no view/seq mutation |
| `region` | optional 0-based inclusive `start_line`/`end_line`, or `line`, or buffer mark/point selection | runs the selected raw text (range lines joined with `\n`, or exact mark..point text); no selection/whitespace -> `invalid_request` |
| `code` | optional 0-based `line` + `col`, or `start_line`/`end_line`, or mark/point selection | Markdown-ish code at point: fenced block content containing the line (fences excluded) else inline backtick span at the column; a line without `col` selects fenced or first inline span on that line; a range extracts the intersecting fenced block or single-line inline span |

For an explicit `view` targeting (or focused) external-stream Code view, `line`
and `code` are also accepted and resolve from the rendered transcript instead
of an editable buffer: `line` picks the clicked transcript row (stripping the
render-only code-block padding), while `code` extracts the rendered fenced
block content containing the row (fences excluded) or the inline backtick span
at the clicked display column; raw unrendered narrow-pane Markdown fences are
also recognized. `cwd` comes from that Code view's workspace/current directory.
Code-view `region` and explicit `command` combinations remain rejected
(`read_only_view` / `invalid_request`) with no mutation, and `line`/`code`
still require a valid in-range row and non-empty result. This source path is
additive and does not make the Code view editable.

For compatibility a top-level `"source":"line"|"region"|"code"|"command"` is
also accepted when `command_source` is absent; other `source` values are the
envelope audit source and keep default command mode. Non-editable focus
(Code/Dir/output) is rejected with `read_only_view` and no mutation (even
though output views are editable transient buffers for editing, `shell-run`
source resolution still requires an editable source buffer; documents are
resolved from source buffers, not output text); unknown
view/path/bad field combos/negative or out-of-range lines/oversized or NUL
commands are `invalid_request`; read-only role is `capability_denied`. Default
default cwd is the source file's directory; rerun reuses the resolved command,
cwd, timeout, and same output view. Output view title is `Shell: <command>` (or
`Compile: ...`); command/output are never persisted to restore files and shell
env filtering/redaction/caps/timeouts/concurrency bounds are shared with the
prompt runner.

**Output placement and buffer reuse (`action:"run"`, todo 150):** a run's
output view replaces the active/focused pane's buffer in place (Bred
`shellOrSpawn1` + `Pane.setBuf`; `Shell: <command>`/`Compile: <command>` map to
Bred's `SC: <command>` title, matched internally by surface + full
`output.command` rather than by the 160-byte display title). A new output view
is installed in the current pane position without creating a tab, split, or
tab-bar state change: the implicit layout record stays `tab-0`/index 0,
`tab_bar_hidden:true`, and a split's other panes are unchanged; the previous
view remains live in `views`/`ring`/buffers so `bury`/`q`/`C-x b`/buffers/
history can return to the source editable with its text/point/modified state
intact. A blank startup pane is filled in place (no new tab/bar row). When an idle output
view with the same surface + command already exists, that record is reused
(same `view_id`, layout/ring placement revealed in the current pane, no new
view): `prepareShellView` resets command/cwd/kind/status/exit/timeout/output
bytes/truncation/error/restored/diagnostics/run state, while the previous
output is cleared and the new run starts. Restored output placeholders
(command cleared, generic `Shell`/`Compile` title) are never reused. A different
command or surface creates a separate output view and replaces the current
pane; the previous output remains live detached in `views`/`ring` (one output
buffer per surface+command, matching Bred's separate `SC:` buffers). If the
matching command is still running, `run` fails with `ok:false`,
`code:"event_failed"`, `error:"Command already running"`,
`no_mutation:true`, `view_id` and `status:"running"` (no seq/event/view/
pane/focus/output mutation); `shell-interrupt` then cancels it normally. The
running cap still bounds actual processes across all views. Explicit
`action:"rerun"` on a `view` remains unchanged: it reruns that view in place
even when another view is focused, with no duplicate side effects. Restore
keeps the existing output-view identity/surface/layout schema (generic title,
no command/output/secrets), including repeated-run reuse producing one view
record and one implicit layout record; host logs `host_runline` and
shell/compile `host_prompt_result` keep additive layout fields for pane
evidence (always `tabs:1`, `active_tab_index:0`, `tab_bar_hidden:true`).

### Editable shell/compile output buffers (todo 154 service slice; host companion 155)

Shell and compile (`scib`-equivalent) output views are regular editable
transient buffers on the service while keeping `kind:"output"` and all output
footer/exit/busy/diagnostics/rerun metadata unchanged:

- **View state (additive fields):** every `output` SurfaceView reports
  `editable:true`, `buffer` in the standard editable `viewBuffer` shape
  (`name` is the output title/placeholder, mode `text`, `point`, `mark`,
  `mark_active`, `modified:false`; legacy views include `text`, while
  windowed views omit full text and expose bounded `first_line`), `point`
  (`offset`/`line`/`col`), `cursor` with `kind:"point"`/line/col/offset/x/y,
  `selection` with `kind:"none"` (active region selection is the shared
  editable `buffer.mark`/`buffer.mark_active` pair, matching document views),
  and `modified:false`/`modified_on_disk:false`. The existing `output` object
  keeps `kind`/`command`/`cwd`/`status`/`exit_code`/`running`/`truncated`/
  `output_bytes`/`output_limit`/`timeout_ms`/`restored`/`error`/diagnostics
  and adds optional `edited:true` after user text mutation (live-only, never
  persisted, cleared by rerun/restore; it never means a file is dirty).
- **Editing/apply contract:** focused output views and explicitly targeted
  output views (`apply` optional `"view":"<output-view-id>"`) accept
  `key`/`type`/`command` apply events for `edit` and `command` roles and run
  them through the shared `SliceCore` editor on a buffer-local transient
  `Buffer` (never registered in `core.Buffers`): motion commands/keys
  (`set-point`, `set-selection`, arrows/C-f/C-b/C-p/C-n/C-a/C-e/A-f/A-b/etc.),
  mark/selection (`set-mark`, `unset-mark`, `mark-exchange`,
  `activate-mark`, `C-space`), kill/yank/clipboard (`copy`, `cut`, `cut-line`,
  `yank`, `yank-roll`, `yank-text`, `A-w`/`C-w`/`C-y`), text edits
  (`type`, insert/delete/backspace/Enter/C-j/C-x o, indent/comment/whitespace
  commands), and buffer-local `undo`/`redo` (`C-/`/`C-z`/`C-x u`/`C-x C-r`/
  `C-x C-r`/`C-x r`; core 256-entry/16 MiB undo budget). `base_seq` conflicts
  return `conflict` with no mutation; failed or over-cap edits roll back
  atomically (`event_failed`, `no_mutation:true`, no `seq`/event/line change).
  File events on output (`["save"]`, `["open",...]`, `["command","save"]`,
  `["command","open",...]`, `["command","prompt-open"]`, `C-x C-f`, `C-x C-s`)
  return structured `not_file_buffer` with `view_id`/`kind`/`op`/`editable:true`/
  `file:false`/`transient:true`/`no_mutation:true` and never write files,
  bump `seq`, or change text. Non-output views keep their existing
  `read_only_view`/`not_editable` behavior; non-output `view` fields on `apply`
  keep legacy behavior.
- **Transient non-file semantics:** `save` (focused output), `save-as`, and
  `revert-buffer` on an output view return the same structured
  `not_file_buffer` (no disk write/read, no echo, no `seq`, no diagnostics
  reset); `save-all` skips output (not in `core.Buffers`); output edits never
  set `modified:true` or open a host dirty/save/quit confirm. `close-buffer`
  on output cancels its process and discards transient text/undo/point/mark;
  bury/hidden/unfocused output views remain live and keep receiving stream
  output; split/duplicate panes share the same output view record and buffer
  text/point/mark (standard editable buffer semantics) with independent
  per-pane scroll. Canonical `.state`/`.frame`/`.trace` remain slice-core-only
  and byte-identical for unedited outputs (and never include output text,
  commands, edits, point/mark, or secrets).
- **Streaming and bounds:** incoming child output always appends at the end of
  the output buffer (`appendOutput`/`appendLine`) and preserves the user's
  point, mark, selection, text edits, and undo/redo state; user edits while a
  command runs are safe and subsequent chunks append after them. Stream bytes
  stay capped by `output_bytes`/`shellMaxOutputBytes` (64 KiB) with existing
  `truncated:true` and `[output truncated at N bytes]` marker; user edits are
  bounded by `shellMaxBufferBytes` (256 KiB) and fail closed atomically over
  cap. Undo/redo preserve streamed output appended after an edit exactly once
  (no duplication or loss across undo/redo cycles). Output views are one-shot
  `/bin/sh -c` buffers (no persistent interactive stdin/scib prompt process
  contract in this slice): editing/selecting output text never executes it,
  and host 155 maps editable keys/selection/rendering while keeping footer/
  busy/modeline/diagnostics/rerun semantics.
- **Rerun/interrupt/diagnostics:** `shell-run action:"rerun"` on an updated
  output view clears text/undo/redo/point/mark/`edited`/diagnostics, resets
  output metadata, and replays the resolved command into the same view/record;
  `shell-interrupt` cancels the process and preserves current text/edits/
  selection/point; `shell-error` next/prev/line parses the current edited
  output lines; a user text edit resets diagnostics and reparses lazily (or
  immediately if already parsed). Restored output placeholders are empty
  editable transient buffers with generic titles, no command/cwd/output/
  diagnostics, no rerun, and ephemeral non-persisted edits; restored
  text/point/mark/undo/secret values are never written back to restore files.
- **Roles/capability:** `read-only` roles are denied output `apply`, `save`,
  `save-as`, `revert-buffer`, `shell-run` and `close-buffer` with
  `capability_denied` and no mutation/`seq`; `view`, `view-range`, `view-point`
  (including click mapping on output text), `view-scroll`, `state` and
  `shell-error` reads keep their existing role rules. Redaction/secret
  filtering (075 path-attempt policy, token/env secret redaction, command/
  output non-persistence) is unchanged.

## Native indentation, comments, and whitespace commands (additive)

The editable core implements Trich-like plain editing commands through the
existing `apply` event (`["command","..."]` with optional string args), sharing
the `editing.go` mark/point region and single-step undo snapshots:

| command | args | behaviour |
| --- | --- | --- |
| `indent line` / `indent region` / `indent buffer` | optional width `1..16` or `tab`/`tabs` | prepend one indent unit (default 2 spaces) to non-blank lines; `indent region` uses mark..point when active else point line; blank lines unchanged; CRLF/UTF-8 preserved |
| `unindent line` / `unindent region` / `unindent buffer` | optional width `1..16` | remove one leading tab or up to width spaces (default 2) from non-blank lines |
| `indent rigidly` | optional space count `1..16` (default 1) | prepend N spaces to non-blank rows in region (or point line) |
| `untabify` | optional tab width `1..16` (default 8, view-point tab stops) | expand tabs on region lines (or whole buffer) at column stops |
| `comment region` / `uncomment region` / `toggle comment region` | optional action `comment`/`uncomment`/`toggle` for `comment region` | `#` shell/python/Makefile/YAML/TOML (unknown text fallback `#`), `//` C/Go/JS/TS/Rust/Java etc, `--` SQL/Lua/Haskell, `;` Lisp/asm; JSON/CSS/HTML/Markdown no-op; min non-blank indent; blank lines preserved; uncomment removes marker plus at most one space; CRLF/UTF-8 preserved |
| `flush trailing whitespace` (alias `delete trailing whitespace`) | optional `buffer`/`all` | strip trailing horizontal/Unicode whitespace before CR/EOF on mark region, point line..EOF, or whole buffer with arg; CRLF kept |
| `flush lines` / `flush lines regex` / `keep lines` / `keep lines regex` | required needle/pattern (<=1024 bytes) | remove matching lines (or keep only matching) in mark region or whole buffer; literal is case-sensitive substring, regex uses Go RE2 (invalid regex -> `event_failed` no mutation); trailing newline/CRLF preserved |
| `trim` | none | remove whitespace immediately around point on the current line |
| `sort buffer lines` | none | sort all logical lines in stable ascending bytewise UTF-8 order (CR excluded from compare, CRLF terminators kept with lines); trailing-newline state and empty/duplicate lines preserved; no-op leaves undo/modified untouched |
| `sort lines` | none | sort exact `mark`..`point` slice lines (orientation normalized; partial first/last lines not expanded), falling back to whole-buffer sort when unmarked or `mark == point`; same stable/CRLF/trailing-newline policy; point/mark map by line identity; one undo step |
| `toggle overwrite` | none | toggle the active editable buffer's transient overwrite/insert mode (`Insert` key equivalent); emits `overwrite-mode` effect + `buffer.<name>.overwrite` diff, no text/point/mark/undo/modified change; per-buffer runtime state (splits sharing a buffer share mode, newly opened/restored buffers insert), never canonical state or restore; in overwrite mode active selections are replaced by typing; overwrite typing replaces one UTF-8 code point per typed non-newline character at point and inserts at EOL/EOF/CRLF without overwriting line breaks; `type`/paste/yank multi-character text applies the same per-character rule with one undo step and `replace` effect (same-character overwrite is a text no-op while point advances); newline/auto-indent commands insert/replace normally; no buffer -> `event_failed`; read-only role `capability_denied`; focused Dir/Code/read-only `read_only_view` with no seq bump; service view metadata adds `overwrite` on view/buffer/editable surface only when active |
| `new line` (aliases `new-line`, `newline`) | none | plain `\n` (or `\r\n` when current line/buffer is CRLF), replacing an active selection; no indent/comment continuation |
| `open line` (alias `open-line`) | none | insert one `\n` at point, or replace the active selection with one `\n`, leaving point at the insertion/selection start before the inserted line break (CodeMirror `splitLine`); active mark collapses to that start, an inactive mark maps through the insert; one undo/modified/replace diff step |
| `new line and indent` | optional indent width `1..16` or `tab`/`tabs` (default 2 spaces, or one tab when the line leads with a tab) | newline plus indentation: copy current line leading whitespace; brace languages align/smart-indent using the bounded heuristic below; replaces active selection; cursor after inserted indentation |
| `insert /` | optional count `1..16` (default 1) | insert `/` at point; in JsDoc when comments-continue is on, a line matching indentation + `* ` with no `*/`/trailing text replaces that trailing space with `/` to close the block |
| `self insert and indent` | optional single char (default `}`) | insert char then reindent/dedent current line with the same indent helper (e.g. `}` on a whitespace-only line aligns with its opener) |

Keys handled by the same core: `Tab` = `indent region`, `C-x Tab` = `indent
rigidly`, `C-c ;` = `comment region`, `A-z`/`A-z` = `trim`, `Enter`/`RET`/
`Return`/`C-m` = `new line and indent`, `C-j`/`A-j`/`A-j` = `new line`,
`C-x o` = `open line`, `/`
and `}` (in the brace languages below) = `insert /` / `self insert and
indent` when typed or dispatched as a key. Every successful operation is one
undo entry mapping point and an active mark through the edit; no-op/empty-text
operations push no undo and do not mark modified. Inputs and outputs over 16
MiB fail closed (`event_failed`, no mutation). Apply on a read-only role is
`capability_denied`; focused Code/Dir/Markdown/builtin/processes views return
`read_only_view` with no seq bump; shell/compile output buffers accept these
editing commands through the transient editable output buffer path (todo 154). `scripts`/host hooks and the command table are documented in
`../host-wayland/README.md`; Go coverage lives in `editops_test.go`,
`newline_indent_test.go`, `sortlines_test.go`, and `overwrite_test.go`;
headless coverage in `test-editops.sh`, `tests/103-newline-indent.sh`,
`tests/242-sort-lines.sh`, and `tests/243-overwrite-mode.sh`; C/Go parity is
`scenarios/examples/sort-lines.scn` and
`scenarios/examples/overwrite-mode.scn` (stages 4/19).

### Newline/indent, JsDoc, and self-insert rules and limitations

- Language selection is filename-extension based: plain text (unknown or
  non-brace extensions) copies the current line's leading whitespace only.
  Brace languages are `.js .mjs .cjs .jsx .ts .tsx .mts .cts .css .scss .sass
  .less .c .h .cc .cpp .cxx .hpp .hh .hxx .m .mm .go`; they copy leading
  whitespace, add one indent unit when the text before the break has an
  unclosed `{`/`(`/`[` (nested count capped at 16), align a line beginning with
  a closing `}`/`)`/`]` to its matching opener's line, and use the innermost
  unclosed opener as context on whitespace-only lines. The default indent unit
  is two spaces unless the current line starts with a tab or the command passes
  an explicit width/`tab`/`tabs` argument. This is a bounded parser-free
  heuristic, not CodeMirror's tree-sitter/mode indentation (strings/comments
  containing braces are not parsed; language-specific continuation rules
  beyond braces/parens/brackets are not applied).
- JsDoc continuation mirrors `codemirror-continue.js` for `/**` blocks on
  brace-language files (default on; the native profile/options layer has no
  `core.comments.continue` toggle yet, so it cannot currently be disabled):
  Enter/`new line and indent` with an empty selection before the closing `*/`
  inserts newline + spaces aligned under the first `*` of the opening line + `* `,
  moves any trailing text after it, and leaves the cursor after `* `; closing
  token/end cases and non-`/**` comments fall through to normal newline+indent.
  `/` close applies when the current line is `^\s*\* $` (no `*/`, no trailing
  text) inside an unclosed or open `/**` block; it replaces the trailing space
  with `/`. Otherwise `/` inserts normally. Typed `}` uses `self insert and
  indent` only in the brace-language list above; in other files it plain-inserts.
### Local dabbrev completion (`complete` / `A-/`, additive)

The editable core implements Electron Bred's dabbrev-expand-style `complete`
command and key (`A-/`; `js/wode-complete.mjs`/`js/ed.mjs`), with no popup and
no service/protocol change (it is a normal apply key/command):

- Word extraction takes the whitespace-delimited word immediately before point
  on the current line (trimmed, UTF-8 safe; point before the first word, line
  start, or only whitespace echoes `word empty` with no mutation).
- Candidate search requires the word followed by at least one non-whitespace
  rune at a line start or after whitespace (token start; the bare word never
  matches), and inserts only the suffix. Control/NUL bytes are barriers and are
  never matched across. Deterministic phase order mirrors Electron `getRest`:
  visible lines before point (nearest backwards), visible lines after point
  (nearest forwards), remaining current buffer before/after, then other open
  buffers in stable open-buffer order. The core has no scroll offset, so the
  visible window is approximated as `rows` lines centered on point's line.
  ctags/Electron phase 7 is skipped (not supported in native). Current-buffer
  input is capped at the 16 MiB edit bound; total line bytes scanned per
  search are bounded by 4 MiB and the candidate cycle keeps at most 1024
  tried suffixes.
- Consecutive `complete`/`A-/` invocations cycle unique candidate suffixes by
  replacing only the previous inserted suffix from the original anchor/word,
  skipping duplicate suffixes. Exhaustion echoes `That's all` and leaves the
  buffer/point/undo/modified unchanged while resetting the cycle. A successful
  completion clears any stale echo (`echo` diff old -> `""`), matching Electron
  Trich's transient echo behavior; todo 134 likewise clears stale prior echo
  after any other user key/text/command/save apply unless the handler sets new
  feedback. Any other
  key, command, text/open/save event, buffer switch, or external edit/point
  change resets the cycle. Cycle state is runtime-only and never appears in
  canonical state/frame/trace or restore/protocol data.
- Each accepted insertion/cycle replacement is one normal undoable `replace`
  edit: one undo snapshot per accepted press (undo unwinds cycle steps one at
  a time to the original word), mapping an active mark, updating
  modified/text diffs/effects, and preserving read-only role/Code/Dir rejection
  (`capability_denied`/`read_only_view`, no `seq` bump). No-buffer and
  >16 MiB failures use the same edit error messages as other edit commands.
- `A-/` is completion; redo is `C-x C-r`/`C-x r` (legacy M- tokens removed).
  The host's real xkb Alt+/ token now formats as `A-/`; script/service `C-x C-r`
  remains the redo alias. C and Go baseline parity is covered by
  `scenarios/examples/dabbrev-complete.scn`; Go unit/service coverage lives in
  `dabbrev_test.go`.

## Workspace search (`workspace-search`, additive)

`workspace-search` (edit role; denied to `read-only` with `capability_denied`)
searches text files under the context workspace, or live open-buffer contents
(`scope:"buffers"`/`"lines"`, Bred search-buffers/search-lines), asynchronously.
It is read-only with respect to buffers, `seq`, subscriptions, and restore
files: success and failure never bump `seq`, never publish subscriber events,
and no query/result is added to a restore snapshot. The request is answered
with one normal `type:"response"` carrying the same `id` once the bounded
worker finishes; the serialized context loop keeps serving other requests
while it runs. Request fields:

- `query` (string) or alias `pattern` (string), required non-empty, max 1024
  bytes, no NUL. If both are supplied they must match. The query is never
  included in error text, audit fields, or service logs.
- `scope` (string, optional, default `"files"`): `"files"` searches the
  workspace walk; `"buffers"` scans every open editable buffer's live text;
  `"lines"` scans the resolved target view (optional `view`/`path`/`session`/
  `dir`, else focused/current editable view). Buffer/line searches are
  case-insensitive by default; matches add `name`, `buffer_id`, `view_id`,
  `row` (0-based), and `offset` (line-start byte offset) alongside `path`,
  `line`, `col`, `text`; `line` is 1-based.
- `recurse` (bool, optional, default `true`; file scope): `false` searches
  only files directly in the selected path (Bred non-recursive `search files`).
- `view` (string, optional): explicit target view for `scope:"lines"`.
- `path` or alias `prefix`/`subdir` (string, optional, default `.`):
  work-relative, absolute, `..`, or symlink directory path attempt; outside-
  workspace roots are attempted with normal OS semantics. Drive-like paths and
  control/NUL bytes return `invalid_path`; a missing path returns `not_found`;
  a non-directory returns `invalid_request`; OS permission denial returns a
  structured error.
- `regex` (bool, default `false`) or `mode` (`"literal"`|`"regex"`, optional):
  literal is the safe default. Regex uses Go RE2 (invalid patterns return a
  generic `invalid_request` with no pattern text).
- `case_sensitive` (bool) or `ignore_case` (bool, inverse); default
  case-sensitive (`true`). Conflicting values return `invalid_request`.
- `max_results` or alias `limit` (int, default 200, range 1..1000).
- `timeout_ms` (int, default 5000, range 1..30000).

Safety/bounds: traversal is lexical and sorted by path; directory symlinks are
never followed; file symlinks and escaping symlinks are skipped and counted
(`files_skipped_symlink`); `.git` directories are skipped; known binary
extensions and files containing NUL bytes are skipped
(`files_skipped_binary`); files larger than 1 MiB are skipped
(`files_skipped_large`); non-regular entries are skipped
(`files_skipped_other`). Per-file matches are capped at 100
(`per_file_capped`), total matches at `max_results` (`truncated`), and the
walk at 10000 files / 64 MiB scanned (`scan_truncated`). At most 4 searches
run concurrently; a fifth returns `event_failed` until one finishes. Each
opened file is opened with `O_NOFOLLOW` and must remain a regular file.
Filesystem read errors skip the entry; nothing is written.

Success response fields: `ok:true`, `search_id` (`workspace-search-N`), `path`,
`mode` (`"literal"`|`"regex"`), `case_sensitive`, `limit`, `matches[]` with
sorted deterministic entries `{path, line (1-based), col (1-based first match
byte offset), text, line_truncated?}` (one match per matching line; preview
lines capped at 4096 bytes), `match_count`, `truncated`, `per_file_capped`,
`scan_truncated`, `files_scanned`, `files_skipped_binary`,
`files_skipped_large`, `files_skipped_symlink`, `files_skipped_other`,
`bytes_scanned`, `timed_out`, `cancelled`, `status`
(`"complete"`|`"timed_out"`|`"cancelled"`), `timeout_ms`, and `limits`.
Timeout/cancel return `ok:true` with partial bounded matches and the
corresponding status flags; a malformed request or invalid regex/settings
returns `ok:false` synchronously.

`workspace-search-cancel` (edit role) cancels running searches owned by the
calling client without changing `seq`: optional `search_id` (assigned
`workspace-search-N`) or `request_id` (the original request's `id`, string or
number); with neither, it cancels all in-flight searches for that client.
Response `{ok:true, cancelled, cancelled_count, search_ids}`; an explicit
target that is not running returns `not_found`. A cancelled search's original
request still receives exactly one `ok:true` response with
`cancelled:true, status:"cancelled"`. Disconnecting a socket client cancels
and removes its searches; service shutdown cancels all workers.

`search-open` (edit role, mutating, optional `base_seq`) navigates to a search
match: `view` (or `buffer_id`) selects the target view; optional `offset` or
1-based `line`/`col` sets the point/row (editable/output point, other views
scroll to the row), and `open_in:"split"` + optional `orientation` splits the
active pane while default `current` activates/replaces in the active pane.
Response returns `ok`, `view_id`, `focus`, view, and 0-based `line`/`col`.

## Man page read (`man`, `man-cancel`, additive)

`man` (read-only, edit, and command roles allowed) reads one system manual page
asynchronously and returns bounded plain text plus structured navigation data as
a foundation for a native man viewer. It is read-only with respect to buffers,
`seq`, subscriptions, layout/views, and restore files: success and failure never
bump `seq`, never publish subscriber events, and never add page text/metadata to
a restore snapshot. The request is answered with one normal `type:"response"`
carrying the same `id` once the worker finishes; the serialized context loop
keeps serving other requests while the bounded subprocess runs.

Request fields:

- `page` (string, required): safe single lowercase token, max 64 bytes, matching
  `^[a-z0-9][a-z0-9._-]*$` (letters/digits plus internal `.`, `_`, `-`). Leading
  `-`, whitespace, shell syntax, paths, uppercase, NUL, and parentheses are
  rejected synchronously with a generic `invalid_request` (the submitted value
  is never echoed in error text, audit, or logs). No shell string is ever built:
  arguments are passed to `execve` separately and preceded by `--`.
- `section` (string or integer, optional): `1`..`9` with optional lowercase
  suffix (for example `3`, `3p`, `5`), max 8 bytes; integers must be `1`..`9`.
  Invalid sections return generic `invalid_request` with no echo.
- `timeout_ms` (int, optional, default 5000, range 1..30000): total deadline
  shared by the resolve and render phases, including process startup.

Resolution/rendering: the worker runs `man -w -a [-s SECTION] -- PAGE` to
resolve the installed source path, then `man -Tutf8 -P cat [-s SECTION] --
PAGE` to render. `man`'s environment is filtered of secret/token-like variables
(same rules as shell-run) and fixed to `LC_ALL=C`, `MANPAGER=cat`, `PAGER=cat`,
`MANWIDTH=80`, `COLUMNS=80`, `LINES=24`, `GROFF_NO_SGR=1`; `MANOPT`/`MANPAGER`/
`PAGER`/user locale overrides are removed. `GROFF_NO_SGR=1` is retained so
Debian groff/man produces deterministic backspace overstrike output
(`bold`/underline) regardless of terminal capabilities; the converter also
parses SGR sequences (including bold/italic/underline reset codes and basic
foreground colors) if present in rendered output, for example from a different
groff/man build or page color directives. Each phase runs in its own process
group (`Setpgid`) with stdout/stderr bounded buffers and is killed (process
group `SIGKILL`) on timeout, explicit cancel, client disconnect, or service
shutdown. Output is converted to valid UTF-8 plain text plus bounded sparse
style spans: ANSI/SGR escapes, backspace overstrike (bold/underline, including
bold-underline combinations), CR, and control characters are removed from the
plain text while their emphasis classes are preserved as byte-offset spans;
the plain-text conversion is checked against the legacy stripper and falls
back to unstyled text on pathological/invalid-byte input so `text`/`lines`
never change for existing consumers. `MANWIDTH=80` bounds normal layout and the
hard per-line/per-page caps below bound pathological pages. The worker returns
no response if the service is shutting down. At most 4 `man` reads run
concurrently; a fifth returns `event_failed`.

Success response fields: `ok:true`, `man_id` (`man-N`), `page`, `section`
(resolved from the source path when omitted), `title` (header title or uppercase
page), `path` (resolved source path; present only on success), `status`
(`"ok"`|`"timed_out"`|`"cancelled"`), `text` (bounded plain text, `lines` joined
with `
`), `lines[]` (bounded UTF-8 strings, unchanged plain page text),
`spans[]` (additive bounded sparse style runs `{line,start,end,style,color?}`:
0-based `line`, `start` inclusive/`end` exclusive UTF-8 byte offsets in
`lines[line]` clamped to the truncated line; uncovered bytes are implicit
normal. `style` classes: `heading` (top-level uppercase section titles),
`bold`, `italic`, `underline`, `-`-joined combinations such as
`bold-underline`/`bold-italic`, and `link` (overlaid for every `man:`/URL
reference span on the line, matching `links[].line`/`text`); `color` is an
optional basic SGR color token `black`/`red`/`green`/`yellow`/`blue`/
`magenta`/`cyan`/`white` with optional `bright-` prefix. Only non-default
runs (plus colored normal text) are emitted, capped at 32 spans per line and
4096 per page; spans carry offsets/classes only, never page text or link
strings, and exact plain `lines`/`text`, line count, width/byte truncation,
sections, and links are unchanged for old and new consumers), `sections[]`
(`{title,line,level}` top-level unindented uppercase headings such as
`NAME`/`SYNOPSIS`/`SEE ALSO`, 0-based line), `links[]`
(`{text,href,page?,section?,line}` for `name(section)` references with
`href:"man:<text>"` and allow-listed URL schemes), `truncated`,
`truncated_bytes`, `truncated_lines`, `truncated_width`, `links_truncated`,
`sections_truncated`, `spans_truncated`, `timed_out`, `cancelled`,
`timeout_ms`, `output_bytes` (UTF-8 byte length of `text`), `line_count`, and
`limits` (`max_output_bytes` 131072, `max_lines` 4000, `max_line_bytes` 240,
`max_links` 256, `max_sections` 512, `max_spans` 4096,
`max_spans_per_line` 32, `max_concurrent` 4, `max_timeout_ms` 30000). When
span caps are hit, `spans_truncated` and `truncated` are set while page text
and other fields remain bounded; style spans are never logged. Timeout and
cancel return `ok:true` with the corresponding status flags and any bounded
partial rendered text; a missing page returns `not_found`; multiple resolved
source paths without a section return `man_ambiguous` with a deduped
`sections` list in resolution order (never paths); a man spawn/resolve/render failure returns
`man_failed` with a generic message (stderr, paths, page content, environment
secrets, and capability tokens are never included). No page text or safe page
name is logged by the service.

`man-cancel` (read-only, edit, command roles) cancels running `man` reads owned
by the calling client without changing `seq`: optional `man_id` (`man-N`) or
`request_id` (original request's `id`, string or number); with neither it
cancels all in-flight reads for that client. Response
`{ok:true,cancelled,cancelled_count,man_ids}`; an explicit target that is not
running returns `not_found`. The cancelled read's original request still
receives exactly one `ok:true` response with `cancelled:true,
status:"cancelled"`. Disconnecting a socket client cancels and removes its man
jobs (deleted jobs never receive a response); service shutdown cancels all
workers and kills their process groups.

## VC/Git read and scoped hunk apply (`vc`, `vc-cancel`, additive todo 039/Bred parity)

`vc` executes bounded Git worktree queries, one scoped hunk mutation
(`apply`), and bounded GitHub hub/PRs/review operations asynchronously using
argv-only `git` or standard-library HTTP (never a shell string). Git's environment is
filtered of secret/token/credential/askpass/GIT_* overrides and fixed to
`LC_ALL=C`, `LANG=C`, `GIT_TERMINAL_PROMPT=0`, `GIT_OPTIONAL_LOCKS=0`,
`GIT_PAGER=cat`; safe global options disable paging, color, external diff,
textconv, optional locks, and fsmonitor, and every command runs in its own
process group (`Setpgid`) with bounded stdout/stderr buffers, killed by
`SIGKILL` on timeout/explicit cancel/disconnect/shutdown. Worktree discovery
(`git rev-parse --show-toplevel`) runs from the attempted path's directory
(default active view target: editable buffer file/parent, Dir listing path,
Code worktree/buffer dir, output cwd, markdown source, else launch cwd); paths
follow todo 075
(absolute, `..`, and symlink paths are attempted; symlinked parent directories
are resolved for lexical repo containment; non-git directories return
`not_repository`; paths outside the discovered repository return
`outside_repository`; syntactic NUL/control/drive paths return `invalid_path`
without echoing the path). At most 4 requests run concurrently; a fifth returns
`event_failed`.

Request fields: required `action` one of `info`, `status`, `log`, `diff`,
`show`, `apply`, `annotate`, `branch`, `stash`, `hub`, `prs`, `hub-json`,
`prs-json`, `hub-thread-json`, `hub-pr-json`, `pr-show`, `pr-diff`,
`release-show`, `issue-show`, `discussion-show`, `hub-mark-read`,
`hub-mark-done`, `pr-branch`, `review-info`, `review-prepare`; optional
`path`; optional `mode` (`head` default, `unstaged`, `staged`, diff/apply file
scope); optional `scope` (`file` default for
diff/apply; `worktree` or alias `all`; `branch`; `commit` accepted for `show`
and `apply` commit scope; scope is rejected for other actions); optional
`untracked` boolean (diff only, default true); optional `commit` safe ref/hash
or `stash@{N}` (show or apply commit scope, default `HEAD`, rejects
options/ranges `..`/NUL/control without echoing input); optional GitHub
fields `owner_repo` (`owner/repo`), `number` (0..1e9), `branch` (<=128,
control/whitespace-free), `tag` (<=128 bytes), `thread_id`
(`[A-Za-z0-9_-]{1,64}`), `all` bool (notifications all override); `apply` adds required `hunk` (0-based
hunk index within the path's diff block), optional `old_start`/`new_start`
(guards stale hunks), optional `reverse` bool; optional `format` (`full` default or
`one-line`, log only; other values/actions reject); optional `search` (`-S`
pickaxe term, log only, trimmed non-empty, 1..128 printable bytes; empty,
too-long, or control terms reject synchronously with `invalid_request` and
no job, never echoing the term); optional `range` (log only; safe ref or
`A..B`/`A...B` range, 1..128 bytes, rejects options/control/multiple ranges
without echo); optional `limit` (log 1..500; omitted means **all** commits up
to the safety cap, 0/over-cap reject; explicit limit caps returned commits and
sets `truncated`); optional `timeout_ms` (1..30000, default 5000); optional
`base_seq` (stale value returns `conflict` with no job/request). `apply` is a supported mutating action (edit/command roles only; `read-only`
returns `capability_denied`): it reconstructs the selected single-hunk patch
from a fresh git diff for that path/scope, rejects stale hunk identity
(`stale_hunk`), rejects a modified open buffer for that path (`unsaved_buffer`,
message `Please save first`), runs `git apply --reverse --check -p0` first so
an already-applied hunk returns `ok:true,status:"already_applied"` without
writing, then `git apply --check -p0` + `git apply -p0 --whitespace=nowarn` (or
reverse apply when `reverse:true`) with bounded stdin/temp-free argv git and
timeout/cancel/process-group handling; failures return `apply_failed` with
`no_mutation:true`/`applied:false`. It never bumps `seq`, publishes events,
mutates buffers/views, or persists to restore. GitHub mutations `hub-mark-read` (PATCH), `hub-mark-done` (DELETE),
`pr-branch` (bounded fetch/checkout in the `core.vc.github.pr.dirs` directory),
and `review-prepare` (fetch/default-branch update) are also edit/command-only
and return `capability_denied` for `read-only`; `pr-branch` returns
`vc_need_dir`/`vc_dirty`/`vc_fetch_failed`/`vc_checkout_failed` on refusal.
Other recognized local mutation action names (`revert`, `stage`, `unstage`,
`commit`, `reset`, `push`, `pull`, `stash`, `checkout`, `branch`, `merge`)
remain rejected synchronously: `capability_denied` for `read-only` and
`unsupported` with `no_mutation:true` for `edit`/`command` because the host
runs local Bred-parity mutations through `shell-run` output views. VC reads
never bump `seq`, publish subscriber events, mutate Git/files/buffers/views,
or persist to restore.

Common success fields: `ok:true`, `vc_id` (`vc-N`), `action`, `status`
(`ok`|`timed_out`|`cancelled`|`no_head`|`binary`|`large`|`already_applied`), `repository`,
`root`, `branch`, `head` (12-char short hash or empty), `upstream`,
`detached`, `no_head`, `dirty`, `binary`, `large`, `empty`, `truncated`,
`timed_out`, `cancelled`, `applied`, `reverse`, `timeout_ms`, `path`, `mode`, `scope`, `commit`
(full resolved commit hash for show), `commit_short`, `base` (merge-base hash
or `"index"` for branch fallback), `untracked_skipped`, `lines[]`,
`line_kinds[]`, `hunks[]`, `line_count`, `hunk_count`, `output_bytes`,
`files[]`, `file_count`, `staged_count`, `unstaged_count`, `untracked_count`,
`conflicted_count`, `commits[]`, `commit_count`, `format`, `search` (bool,
never the term), `range`, `log_lines[]`, `log_line_count`, `limit`,
`web_rows[]` (`id`, `type`, `owner_repo`, `repo`, `number`, `pr_num`,
`issue_num`, `tag`, `state`, `pr_state`, `branch`, `author`, `approved_by`,
`reason`, `subject`, `updated`, `url`, `comments`), `row_count`, and
`limits`. `remote` holds the first configured remote **name** only (sanitized
`[A-Za-z0-9._-]`; remote URLs/userinfo/credentials are never queried, returned,
or logged). `info` adds branch/HEAD/upstream/detached/no_head/dirty counts;
`status` adds `files[]` (`path`, optional `orig_path`, `index_status`,
`worktree_status`, `state` one of `staged`/`unstaged`/`staged+unstaged`/
`untracked`/`conflicted`, flags `staged`/`unstaged`/`untracked`/`conflicted`/
`deleted`/`renamed`, plus additive `hunks`/`binary`/`large` in multi-file
diffs); `log` adds `commits[]` (`hash`, `full_hash`, `author`, `date`,
`subject`; full format also bounded `refs`, `body_lines[]`, `body_truncated`),
pre-rendered `log_lines[]` (`kind`, `text`, `commit` index) with parallel
`lines[]`/`line_kinds[]`, `format` (`full` default renders `commit <hash>`,
optional `Refs:`, `Author:`, `Date:`, indented subject/body and separators;
`one-line` renders compact `<short_hash> <subject>` rows), `search` bool (for
`-S <term>` pickaxe queries; full and one-line both supported), and `range`
or empties with `status:"no_head"`. Log rows/commits are bounded by 500
commits (`max_commits`), 256 KiB output, 4000 rows (`max_log_lines`), 512
bytes/row (`max_log_line_bytes`), and 32 body lines/200 bytes each
(`max_commit_body_lines`); default logs are not implicitly capped at 20 and
explicit `limit` leaves a visible `... (log truncated)`/`kind:"truncated"`
row plus `truncated:true`, as does hitting any cap. Search terms are never
returned or logged (`search:true` only). `diff` and `show` add bounded
unified `lines[]` with parallel `line_kinds[]` (`header`/`file`/`hunk`/`add`/
`del`/`context`/`meta`/`truncated`) and `hunks[]` (`index`, `path` for
multi-file/show patches, `old_start`, `old_lines`, `new_start`, `new_lines`,
`header`, `line` 0-based result line, `open_line`, `original_line`,
`action:"open-file"`). `scope:"file"` (single-file default) keeps the existing
`head`/`unstaged`/`staged` semantics: `head` diffs working tree vs HEAD
(untracked via `git diff --no-index /dev/null`), `unstaged` worktree vs index,
`staged` index vs HEAD; binary targets return `binary:true`,
`status:"binary"`, no payload, files over 2 MiB return `large:true`,
`truncated:true`, `status:"large"`, and single-file diff caps are 256 KiB
output, 4000 lines, 512 bytes/line, 512 hunks with `... (diff truncated)`.
`scope:"worktree"` (plain `vc equal`, Bred parity): `git diff --no-prefix`
compares worktree vs index (unstaged tracked/deleted/renamed changes only;
staged-only changes are excluded) plus non-ignored untracked files diffed with
`git diff --no-index --no-prefix` (untracked files over 1 MiB are skipped with
bounded `# bred: not showing N untracked file(s) over 1 MB:` notes and
per-file size lines, count in `untracked_skipped`; `untracked:false` disables
the sweep). Multi-file diff blocks are emitted like a unified patch (`diff
--git ...` headers), per-file binary markers are preserved without raw blobs,
`files[]` lists only files actually rendered in diff blocks (skipped large
untracked files remain notes/count, not rendered file entries), and truncation
stops at a complete-file boundary with a bounded marker (`diff --git a/(diff
truncated) b/(diff truncated)` + `# bred: diff truncated at 2 MB ...` note,
appended after the cap) under caps of 2 MiB (`max_tree_output_bytes`), 4000
lines, 512 bytes/line, 512 hunks; `line_kinds` classify `---`/`+++` content
lines inside hunks as del/add (only pre-hunk block headers are file).
`scope:"branch"` (universal-argument equal): argv-only `git merge-base
origin/main HEAD` then working tree vs that base (`--no-prefix`, tracked
only); if no merge base exists it falls back to index/worktree `git diff` and
reports `base:"index"`. `show`: `commit` (default `HEAD`) must be a safe ref
(no options/ranges) and resolves commit metadata (`commit`, `commit_short`,
`commits[]` one bounded summary) before running a capped `git show --no-prefix`
patch with the same complete-file truncation; missing commit returns
`not_found` with `no_mutation:true`, invalid refs return `invalid_request`
without echoing input. `apply` returns `{ok:true,action:"apply",status,
applied,reverse,path,...}` (bounded `max_apply_bytes` 256 KiB single-hunk
patch; stale/unsaved/apply failures return structured `stale_hunk`/
`unsaved_buffer`/`apply_failed` with `no_mutation:true` and no buffer/view
change). Status files cap at 512 (raw 512 KiB); commit cap is 500 (default all
commits up to cap; explicit `limit` 1..500). Errors are structured
`invalid_request`/`invalid_path`/`not_repository`/`outside_repository`/
`not_found`/`vc_failed`/`git_unavailable`/`event_failed` with
`no_mutation:true`; git
stderr, raw file contents, commit subjects, paths, remote URLs, credentials,
and tokens are never included in errors or service logs.

`vc-cancel` mirrors `man-cancel`: optional `vc_id`/`request_id` (neither
cancels all in-flight requests for the calling client), response
`{ok,cancelled,cancelled_count,vc_ids}`, explicit unknown target `not_found`;
the original cancelled request still receives exactly one `ok:true` response
with `cancelled:true,status:"cancelled"`. Disconnect removes/cancels the
client's jobs without responses; shutdown kills all git process groups.

## Native persistent interactive Shell buffer (`shell-open`/`shell-input`, additive GAP-03 shell half)

The native equivalent of Bred's persistent interactive Shell buffer (`shell` /
Shell mode) is backed by the edit-role `shell-open` and `shell-input` ops and
the existing `shell-interrupt`/`close-buffer` lifecycle; `hello` advertises
`shell-open`, `shell-input`, and `shell-interactive` capabilities. It creates a
singleton editable transient `kind:"output"`/`surface:"shell"` view titled
`Shell` (`output.interactive:true`, existing output footer/modeline/diagnostics
shape preserved) running one persistent `/bin/sh` process per context. The
buffer holds the transcript and prompt line (`$ `); command output streams into
the same buffer within the existing 64 KiB output cap/truncation marker and
64 KiB editable-buffer bound, preserving user edits/undo. `output.running`
tracks the persistent process, `output.busy` tracks per-command execution,
`output.command_exit_code` reports the last completed command exit status, and
`output.cwd` updates from the shell's `$PWD` when inside the workspace root
(work-root-relative; outside-root cwd attempts do not escape the tracked cwd).
History is bounded (128 entries), newest-first, live-only, never serialized or
restored. Restore keeps only the safe `interactive:true` identity marker and
generic title; command text, history, output, and secrets are never persisted,
and canonical `.state`/`.frame` stay editor-core-only. The host registers
commands `shell`, `shell run`, `shell previous`, `shell next`, `shell clear`
alongside existing `rerun command`/`shell interrupt`, handles Enter,
Up/Down/A-p/A-n history, and `g` rerun-after-exit/self-insert-while-running
(Bred Shell mode). Bred `js/shell.mjs` registers `Cmd.add('shell', shell)`
without an `Em.on` default key binding; native matches that (no invented
C-c C-s binding). Script hooks: `shell open|input [text]|history
previous|next|clear|interrupt|rerun|status|wait-idle [ms]`. Host logs
`host_shell` use metadata only (never input text/output/history); `shell-input`
window requests are redacted. Coverage: `logic-go/interactive_shell_test.go` +
`shell-check.mjs` interactive section and `host-wayland/tests/239-shell-interactive.sh`.

## Native buffer comparison (`compare`, additive GAP-02)

`compare` is an edit-role semantic op implementing the native equivalent of
Bred `js/compare.mjs` (buffer comparison) without mutating source buffers. It
creates a read-only `kind:"compare"` view with a bounded unified two-file patch
(context 3; jsdiff-compatible separator/`---`/`+++`/`@@` hunk formatting and
`\ No newline at end of file` markers) for two text views/buffers (editable
documents or transient shell/compile output text). `hello` advertises the
`compare` capability and appends `compare` to `surface_kinds` before
`processes` for default/markdown-negotiated hellos (legacy
`capabilities:["processes"]`-only negotiation omits it so the committed
processes trace fixture remains byte-identical).

- `open` returns `identical:true` + `message:"Compare: buffers are identical"`
  with no new view/seq bump when texts match; otherwise it opens/replaces the
  active pane with the compare view (`title:"Compare: <nameA> ↔ <nameB>"`,
  `modes:["patch","view","equal","compare"]`, `line_count`, `hunk_count`,
  `line_kinds`, `truncated`, source refs `a`/`b`) and bumps `seq`/publishes.
- `goto` uses unified hunk headers (`@@ -old[,n] +new[,n] @@`) to map a 0-based
  patch row to A (`-` rows) or B (`+`/context/header rows) using Bred `linesAt`
  semantics, positions point at the 1-based source line, and switches/focuses
  the source view in the active pane (or next pane/horizontal split with
  `other:true`). Header/out-of-range rows report `"No change on this line"`
  with no mutation; missing/non-text sources and malformed requests are
  structured `no_mutation:true` errors.
- Inputs/diffs are bounded (`2 MiB` per source, `20000` lines/source, Myers
  edit cap, `4000` diff rows, 512-byte rows, 256 KiB output, 512 hunks) with
  deterministic `diff_too_large` refusal or trailing truncation marker.
- Compare views are read-only (`view-point` returns `read_only_view`), support
  normal focus/bury/pane/layout/ring/close/`view-range`/`view-scroll`, and
  restore rebuilds the patch from saved source buffer names only; diff/source
  content and secrets are never persisted. Host UI coverage is
  `host-wayland/tests/236-compare-buffers.sh`; Go unit coverage is
  `compare_test.go`.

## Processes / built-in `top` surface (additive, todo 059)

Authoritative contract: [`PROCESSES.md`](PROCESSES.md). This section summarizes
the additive service protocol pieces; existing view/state/frame contracts are
unchanged.

- `hello` advertises `"processes"` in `capabilities` and appends `"processes"`
  to `surface_kinds` (`editable`, `external-stream`, `listing`, `output`,
  `builtin` when advertised, `processes`). Clients may request `"processes"` in `capabilities`; the
  response adds `processes_access: {mode:"host|socket|off", granted:bool}` and
  includes `"processes"` in `negotiated_capabilities` iff requested and granted
  (host stdio is host-authorized; host socket requires the `host_token` issued
  in `RUNTIME/host-token` 0600; `--processes-access=socket` grants requesting
  edit/command connections; `off` grants nobody). Role `read-only` is always
  denied process data/ops (`capability_denied` with role/op).
- New `processes` SurfaceView kind: non-editable, singleton record per context,
  `surface:"top"`, `title:"top"`, payload under `processes` (§1.3), bounded
  row window (`overscan:4`, max 256 rows, 256 KiB; gated by the multi-line
  procps summary/column header rows `3 + cpuLines + memLines + 1`, where
  `cpuLines = show_per_cpu ? max(1, per_cpu) : 1` and
  `memLines = show_mem_lines ? 2 : 0`, excluded from selectable rows and
  scroll viewport), stable ids `<pid>:<starttime>`. Todo 120 adds procps
  summary fields (`clock_time`, `users`, `cpu.per_cpu[]`,
  `memory.buff_cache_bytes`), procps row fields (`user`, `uid`, `pr`, `ni`,
  `virt_bytes`, `shr_bytes`, `time_ticks`, default bounded/redacted `cmdline`
  + `cmdline_truncated`, `command_mode`), payload view-config `show_per_cpu`
  (default true; `1` hides per-CPU `%CpuN` lines with aggregate `%Cpu(s)`
  fallback, process `%CPU` intact) and `show_mem_lines` (default true; `m`
  toggles both `MiB Mem`/`MiB Swap` lines), and procps columns (`PID USER PR NI
  VIRT RES SHR S %CPU %MEM TIME+ COMMAND`) followed by the four attribution
  columns. The host `top` scrollbar track/thumb/arrows/hit/drag/redraw/partial
  hash spans only the scrollable table viewport below these fixed header rows
  and recomputes when the header height changes. Unauthorized connections receive the redacted
  `{kind:"processes",available:false,reason:"capability_denied|processes_disabled"}`
  placeholder and no process counts/PIDs/revision. `state`/`frame` canonical
  outputs never include process data.
- Ops: `top` (optional `open_in:"current"|"split"`, `orientation`);
  `processes` actions `sort`, `filter`, `clear-filter`, `toggle-command`
  (optional `mode:"full"|"comm"`, `toggle`; per-view command display, default
  `full`, preserved across refresh/tick/filter/sort/cursor/scroll),
  `toggle-cpu-lines`/`toggle-mem-lines` (optional `visible`/`toggle`; per-view
  `show_per_cpu`/`show_mem_lines` default true, preserved across
  refresh/tick/filter/sort/cursor/scroll, header-aware scroll clamp, restored
  default true without persistence), `move`, `select`, `scroll`, `refresh`,
  `tick` (only with `--proc-manual-tick`), `close`.
  Batch layout ops include processes panes/splits; last occurrence removal
  destroys the ephemeral process view and stops its sampler. `view-scroll` on a
  processes pane clamps to filtered row count and requires the processes
  capability. Mutating ops carry the normal `base_seq`/`seq`/audit envelope.
- Samples/refresh/tick never bump context `seq` or canonical state/frame;
  observable changes advance `processes.revision` and emit the additive
  coalesced `processes-update` event to authorized subscribers only.
- Read-only rejection: `apply` (except window-global resize/quit), `save`,
  `save-as`, `revert-buffer` on a focused/targeted processes view return
  `read_only_view`; `save-all` skips it; `close-buffer` returns
  `unsupported_view_kind`; new error codes `processes_required` and
  `row_not_found`.
- Restore v1 adds optional `restoreView.processes` (`sort`, `filter`, `cursor`,
  optional `selected_id`) config-only; rows/summary/PIDs/comm/environment/
  cmdlines/tokens are never persisted, and restored views resume default
  visibility `show_per_cpu:true`/`show_mem_lines:true` and `command_mode:"full"`. Pane `scroll` (existing layout restore
  field) persists and is clamped against the fresh filtered row count after
  restore; `selected_id` reconciles to its fresh row else saved `cursor` clamps.
  Restore reopens the top tab/tab occurrence(s) in the saved layout and
  resamples immediately (live sampler starts on load; manual mode performs the
  deterministic first sample synchronously, `state:"ok"` or structured
  `"error"`). Unavailable `/proc` on a later sample keeps last rows/summary as
  `state:"stale"` with a bounded `summary.error`; recovery returns `"ok"`.
  Restarting other contexts never touches a monitor context's service pid/
  socket/tokens/sampler/revision; stopping the monitor context itself ends its
  sampler/top like terminal top. `trich --open top` opens/focuses the top
  tab from the launcher (authenticated command-role `hello` + `top` over the
  socket, runtime/host tokens in memory only, launcher-only flag; never in
  service/host argv or logs). Service flags: `--proc-root PATH` (default
  `/proc`), `--proc-tick-ms N` (default 1000; 1..60000), `--proc-manual-tick`
  (test-only deterministic virtual clock), `--processes-access host|socket|off`.
- Options / polish (todo 064, `PROCESSES.md` §2.3): effective top options
  follow the shared schema/layers (defaults < global < global_init < profile <
  init) with validated keys `top.intervalMs` (int 100..60000, default 1000;
  explicit `--proc-tick-ms` wins), `top.sort.field` (valid processes sort key,
  default `cpu_pct`), `top.sort.direction` (dynamic enum `asc|desc`, derived
  from key when unset), `top.commandMode` (`full|comm`, default `full`;
  cmdline remains bounded/redacted), `top.showPerCpu`/`top.showMemLines`
  (bool default true), `top.hiddenColumns` (array of column-key enum, host
  visibility only; payload `columns` stays complete) and `top.units`
  (`human|bytes`, host renderer). New views use the configured defaults;
  restore's saved sort/filter/cursor overrides `top.sort.*` and display toggles
  still are not persisted. Options overlay lists/edits/resets these through the
  scope-aware profile/global bridge (enum/int/bool actions; validation rejects
  invalid values without echo; no values or process data in logs). Host top is
  processes-scoped only: expanded `top sort <key>` commands for every sort key
  share the service `sort` action with `s m`/`s p`, `M`/`P` and header clicks
  (no new global or conflicting `s` chords), and the filter prompt keeps a
  bounded Up/Down history (persisted per profile in `<profile-dir>/hist.json`;
  history-store logs carry counts only, text redacted in prompt logs).
  Default interval/update/frame/editor-RTT/parallel-load numbers live in
  `bench/results/top-bench.json` + `bench/LATENCY.md`.
- `/proc/<pid>/environ` is never opened. Todo 120 supersedes v1 cmdline-off:
  `/proc/<pid>/cmdline` is read bounded (`processesMaxCmdlineBytes+1` bytes) by
  default and rendered redacted (`PROCESSES.md` §6.2: NUL split/join, control/
  invalid UTF-8 sanitize, UTF-8 boundary truncation + `cmdline_truncated`,
  secret flag/token/JWT/hex/base64/URL-userinfo values -> `[redacted]`, raw
  cmdlines never logged/persisted; missing/empty falls back to `comm`).
  Follow-up `M`/`P`/`1`/`m` keys and toggles never alter sampling, read
  `/environ`, or persist/log process rows/secrets.
  Host-scoped `top toggle command` is bound to `c`, `top toggle cpu lines` to
  `1`, and `top toggle mem lines` to `m` in processes mode only (no new global
  default binding); uppercase `M`/`P` direct sorts map to `top sort mem`/`top
  sort cpu` on the same surface (describe-key aliases; `s m`/`s p` intact);
  script `top-toggle-command [full|comm]`.
  Restored views resume default `full` display without persisting cmdline
  text or `command_mode`; bounded uid/user lookup reads `/proc/<pid>/status`
  `Uid:` plus capped `/etc/passwd` (never secrets/utmp/environ/arbitrary files).

## Persistent built-in surfaces (`builtin`, additive todo 098)

`kind:"builtin"` is the service-owned persistent view record for the
pane-filling built-in surfaces previously represented only as host specials
(host UI/render/routing follows in card 118). The service owns identity,
kind/surface/title/mode metadata, MRU `ring` membership, layout/tab/split/
bury/close/restore policy and bounded live selection state; host-rendered
content (About version/PID/locations, Options config bridge, Man/VC async
reads, Messages log, Buffers/Describe rows, Samples catalog) stays host-side
per record and is never stored, logged, or persisted by the service.
`test-buf` (todo 173) is the native owner-facing rich rendering/widget smoke
surface equivalent to Bred's Test Buffer; the host registers the `test buf`
command (no default key binding, Bred command name `test buffer` is
intentionally native `test buf`) which opens/focuses this singleton surface,
while service clients can open it directly with `builtin surface:"test-buf"`.
Its host-rendered synthetic content is deterministic and read-only, so it uses
the `identity` restore policy like About/Samples/Buffers.
`search` (todo 206) is the pane-local built-in buffer for async workspace
search results (`search files`/`search lines`/`search buffers`); its
query/result content is host-rendered only and never stored, logged, or
restored, so it uses the `cleared` restore policy like Man/Messages/VC.

| `surface` (canonical) | aliases | canonical `title` | restore policy |
| --- | --- | --- | --- |
| `about` | — | `About` | `identity` |
| `options` | — | `Options` | `identity` |
| `samples` | — | `Samples` | `identity` |
| `man` | — | `Man` | `cleared` |
| `buffers` | — | `Buffers` | `identity` |
| `describe` | `describe-buffer` | `Describe Buffer` | `identity` |
| `describe-command` | `describe-cmd` | `Describe Cmd` | `identity` |
| `describe-bindings` | — | `Key Bindings` | `identity` |
| `messages` | — | `Messages` | `cleared` |
| `vc` | — | `VC` | `cleared` |
| `search` | — | `Search` | `cleared` |
| `test-buf` | — | `Test Buf` | `identity` |
| `code-sessions` | — | `Code Sessions` | `identity` |
| `code-new` | — | `New Code Session` | `identity` (multi-instance drafts) |

Every surface except `code-new` is a singleton live record per context for its stable identity
(`view-N` retained across bury/replace/pane close and restore); re-running
`builtin action:"open"|"focus"` reuses/focuses the existing record instead of
duplicating, preserves per-view live `cursor`/`selected`/`line_count` state and
per-pane scroll, and moves it to the front of the shared MRU `ring` (the same
order used by `bury`/`focus`/`top`). Opening/creating the first built-in in a
blank area replaces the blank pane in place in the single implicit area (no new
tab/bar row); `open_in:"split"` duplicates the same view ID into a new focused
pane with independent per-pane scroll and history; `replace:true` replaces the
active pane's view while the previous view stays live in the ring. Replacing a
pane with a file/Dir/view does not destroy a built-in record, and burying the
replacement returns to the previous built-in via normal ring order. Removed
`tab` ops are structured unsupported no-ops and never remove ring entries;
`pane` close/max/focus and close/bury/switch of other views likewise keep
built-in records; `close-buffer`
supports `kind:"builtin"` with normal teardown of record/indexes/pane/history/
ring (later open makes a fresh record/ID). Built-ins are non-editable: `save`,
`save-as`, `revert-buffer` return `read_only_view`, `save-all` skips them
without `seq` change, and read-only clients cannot use `builtin` (edit role).
Built-in views add no editable core buffer, so canonical `.state`/`.frame`/`.trace`
and existing v0/v1 fixtures are byte-identical.

`builtin` op (edit role; see operations table) rejects malformed/unknown
surfaces with `invalid_request` + `supported`, missing selection targets with
`builtin_not_found`/`view_not_found`, stale `base_seq` with `conflict`, and
read-only roles with `capability_denied` (`no_mutation:true`, no `seq`/event).
Live selection is bounded (`cursor`/`line_count` 0..1000000, `selected` <=128
bytes control-free UTF-8); `select` with unchanged values returns
`changed:false` with no `seq` bump/publication. Selection/cursor/line_count
are live-only and never persisted to restore or logs. `samples-open` remains
the existing bounded Dir listing opener (`@samples` alias, restore-excluded);
`builtin surface:"samples"` is the persistent host-rendered Samples surface.

Restore v1 adds optional `restoreView.builtin:{surface, mode:"read-only",
restore_policy, draft?, draft_cursor?, mounts?, mounts_set?, focus?,
mount_cursor?, mount_scroll?, initial_prompt?}` for `kind:"builtin"` (draft
fields only for `code-new`; bounded validated text/paths, no candidate list/
selection path/env/token fields). Load canonicalizes title/surface/mode/policy, keeps only one record
per surface, preserves pane scroll (bounded 0..1000000 when line count is
unknown), resets live cursor/selection to defaults, salvages invalid surfaces/
duplicates/malformed views/wrong-kind fields with fixed reason codes, and
rejects unknown/secret fields inside `builtin` transactionally without echo.

## Cuts list (`cuts`, `insert-cut`, additive GAP-09)

The native Cuts view is a host-local read-only pane overlay backed by the
existing shared `SliceCore` kill ring (no second ring is created):

- `cuts` (edit/command roles; non-mutating, no `seq` bump/publish) returns a
  bounded newest-first snapshot:
  `{ok,cuts:[{index,text,bytes,truncated}],cut_count,total_bytes,max_entries,
  max_entry_bytes,max_bytes,preview_bytes}`. `index` is the kill-ring index
  (0 = newest); `text` is a UTF-8-safe preview capped at 2048 bytes while
  `bytes` is the full entry length; the ring limits remain 32 entries / 256 KiB
  per entry / 2 MiB total. Cut text is never logged, audited, or persisted in
  canonical state/frame/restore.
- `insert-cut` (edit/command roles; mutating) takes a non-negative integer
  `index` and inserts the complete kill-ring entry at point in the focused
  editable buffer with normal undo/modified/point/view semantics, `seq` bump
  and publish. It does not add to, reorder, or otherwise mutate the kill ring.
  Malformed/missing indexes return `invalid_request`; out-of-range/empty rings
  return `cut_not_found` (`index`, `cut_count`, `no_mutation:true`); non-editable
  focused views return `read_only_view`; stale `base_seq` returns `conflict`.
  Read-only roles are denied `capability_denied` with no mutation.
- Host command/keymap: `cuts` (`C-c C-r`) opens/reuses the `Cuts` overlay
  (newest first), `g`/`refresh` re-fetches the ring, Up/Down select, `Enter`
  or clicking any visible block row/line buries Cuts and inserts that cut,
  `q`/Escape close; an empty/absent selection reports `Missing cut` with no
  mutation. Each cut renders as a bounded Bred-like multi-line block
  (monospace, top padding row, `status_bg`/`--clr-fill` bottom separator,
  8-column tab stops, preserved newlines/empty lines) with at most 12 display
  lines / 192 bytes per line / 2048 scanned preview bytes and explicit ellipsis
  markers on source, line, or line-count truncation. Scrolling is in visual
  block rows (scrollbar/hit geometry matches the rendered rows); pointer hit
  regions cover every visible line/padding row of each block, exclude the
  scrollbar strip, and target the block's ring index. Additive non-content log
  `cuts_item_lines index=<i> lines=<n>` accompanies `cuts_item`.

## Trich attribution overlay (additive, todo 062)

See `PROCESSES.md` §1.5 (authoritative). `processes` rows add a `trich` object
(`kind:"service|host|container|agent|other"`, optional safe `profile`,
`context`, `container`, `session`; unknown PIDs -> `"other"`), four appended
sortable columns (`profile`,`context`,`kind`,`ref`), filter matching those
fields plus existing comm/numeric PID, and additive
`summary.attribution:{kinds,profiles,metadata}` counts (no paths). Best-effort
metadata comes from `--attrib-root PATH` (socket services default to the parent
of their runtime dir; never `/`) reading only owner-only, non-symlink,
current-user-owned whitelisted runtime/container metadata (`service.pid`,
path-only `service.argv` context id, `profile-config.json` profile, optional
`host.pid`, per-buffer opencode `server.json` safe identifiers) and per-PID
`/proc/<pid>/cgroup` from `--proc-root`; tokens/host tokens/passwords/auth
files/logs/restore/env/cmdline/arbitrary files are never opened. Missing,
unsafe, symlinked or loose-mode metadata is skipped as counts only with no
errors or leaks. Role/visibility redaction is unchanged (no attribution data
in unauthorized placeholders, canonical state/frame, logs, traces or restore).
Host `top` additively renders the trailing attribution columns (after the
procps 12-column table, visible when pane width allows) and the compact
attribution count part of the status line, and exposes `top sort
kind|profile|context|ref` processes-scoped commands; filters use the existing
top filter prompt/script path.

## Process row detail overlay and safe actions (additive, todo 063)

Authoritative contract: [`PROCESSES.md`](PROCESSES.md) §1.6/§2.2. Granted
`processes` payloads add `detail` for the selected row: `row_id`, `pid`,
`ppid`, `comm`, `state`, `threads`, `cpu_pct`, `cpu_pct_ready`, `rss_bytes`,
`mem_pct`, `starttime`, `age_seconds`, bounded `children` (`<=32` with
`children_truncated`), and the existing safe `trich` attribution. `detail` is
derived from the bounded sample rows/summary/attribution (no extra procfs
reads; `environ`/fds never opened and detail does not add/duplicate cmdline),
is `null` when no row is selected, and is excluded from redacted placeholders
and every persisted/canonical artifact.

- **Capability:** `hello` advertises `"process-actions"` and accepts it in
  `capabilities` separately from `"processes"`. Response adds
  `process_actions_access:{granted:bool}` and includes `"process-actions"` in
  `negotiated_capabilities` iff requested and granted. Grant requires role
  `edit`/`command`, access mode not `off`, and host-window authorization
  (stdio, or socket with the `RUNTIME/host-token` `host_token`). The
  `processes` view capability, including `--processes-access=socket`, never
  grants `process-actions`; read-only/agent/container roles are denied.
- **Approved actions:** `processes action:"focus-session"` focuses an existing
  Code session/view in this instance mapped by the selected row's safe
  attribution ref (`buffer_id`/`session_id`), using normal `base_seq`/`seq++`/
  snapshot/publish; `processes action:"open-log"` returns bounded read-only own
  log-view metadata (`mode:"host-local"`, `sources`, `bounded:true`,
  `no_mutation:true`, no contents/tokens/paths) while the host renders an
  ephemeral bounded/redacted in-memory `service.log`/`host.log` overlay. Both
  require `process-actions` plus process view grant and accept optional target
  `row_id` (or paired `pid`+`starttime`; omitted means current selection);
  selected `pid+starttime` is revalidated immediately before acting and
  own-instance scope is enforced. Copy PID/detail text is an immediate
  host-local clipboard action with no service mutation/confirmation.
- **Structured denials/no-ops:** denied capability -> `capability_denied`
  (`capability:"process-actions"`, no `seq` bump); other-instance row ->
  `action_out_of_scope` (`policy:"own_instance_only"`);
  vanished/reused/selection-changed/stale target -> `stale_row`
  (`reason`); missing mapped existing session -> `session_not_found`;
  destructive/deferred names (`stop`,`restart`,`signal`,`kill`,`renice`,
  `attach`, etc.) -> `unsupported` (`policy:"deferred"`,
  `reason:"destructive_action_deferred"`). All errors are `no_mutation:true`
  and no destructive code path exists.
- **Confirmation/audit:** non-copy actions use the host y/n/Cancel prompt with
  bounded ephemeral target info (`pid`/`comm`/kind/profile/context); No/Cancel
  is a no-op. Additive safe logs record action/result/source/actor/target
  attribution kind/profile/context/decision/reason/`no_mutation` only — never
  PID/comm/cmdline/env/raw paths/log contents/tokens/secrets.

## Docker container service backend (`docker`, additive todo 135)

The additive `docker` op is the host-window-only service backend for Bred's
Docker Containers/Details commands (host UI/views/commands are companion todo
136). The service executes only three fixed argv shapes with **no shell**, no
user-supplied docker flags/filters/format strings, and returns sanitized,
bounded data only; it never creates views, mutates canonical state/frame,
advances `seq`, or persists container data to restore files/logs. Contract
samples for host 136 live in `fixtures/docker/contract-samples.jsonl` and
`fixtures/docker/CONTRACT.md`.

- **Capability/roles:** `hello` advertises `"docker"`, accepts it in
  `capabilities`, and returns `docker_access:{granted,actions:["list","details",
  "cancel"],stop:{granted:false,policy:"deferred",reason:
  "owner_approval_required"}}`; `"docker"` enters `negotiated_capabilities`
  iff requested and granted. Grant requires role `edit`/`command` **and**
  host-window authorization (stdio, or socket connection that presented the
  `RUNTIME/host-token` as `hello.host_token`), identical to the 058/063
  security boundary. `read-only`, agent/container and non-host socket clients
  are denied with structured `capability_denied`
  (`capability:"docker"` or generic role/op denial; `no_mutation:true`, no
  `seq` bump). `hello` on a non-host socket reports
  `reason:"host_window_required"`; a host stdio client that did not request
  `"docker"` reports `reason:"capability_required"`.
- **Actions:**
  - `list` (default when `action` is omitted/null): requests
    `<runtime> ps --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}'`.
    Response `containers:[{id,name,image,image_short}]` in runtime `ps` order
    (deterministic for the same runtime output), bounded to 256 rows. Optional
    `timeout_ms` 1..30000 (default 5000). Every call is live (no cache).
  - `details`: requires `container` (canonical; alias `container_id`; never the
    envelope `id`) — a strict 1..64 byte ref matching
    `[A-Za-z0-9][A-Za-z0-9_.-]*` (leading `-`, whitespace, control bytes,
    shell metacharacters, `/`, over-long and empty refs are
    `invalid_container` before any runtime invocation). Requests
    `<runtime> ps --no-trunc --filter id=<ref> --format
    '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}\t{{.CreatedAt}}\t{{.Command}}'`.
    Response `container:{id,name,image,image_short,status,ports,created,command}`
    (first row sorted by id then name if ambiguous); empty runtime result is
    structured `not_found`. Optional `timeout_ms`.
  - `stop`: requires the same validated `container` ref, then always returns
    structured deferred `capability_denied` (`capability:"docker-stop"`,
    `policy:"deferred"`, `reason:"owner_approval_required"`,
    `stop_enabled:false`, `read_only:true`, `no_mutation:true`, no `seq`
    bump); no runtime process is started and no container/state is mutated.
    The future owner-approved argv contract is exactly `["stop", "<ref>"]`;
    `stop_failed` is reserved for that gated path and is unreachable while
    stop is deferred.
  - `cancel`: optional `docker_id` and/or `request_id` (string or number);
    omitted cancels all own running docker requests. Response
    `{ok:true,action:"cancel",cancelled,cancelled_count,docker_ids,
    no_mutation:true}`; the cancelled original request still settles once with
    `status:"cancelled"`, `cancelled:true`, empty containers / `container:null`.
    Unknown target -> `not_found`.
- **Async/bounds/errors:** list/details run asynchronously off the serialized
  loop (max 4 concurrent requests; 5th -> `event_failed`,
  `reason:"max_concurrent"`, no mutation). Each response carries `docker_id`,
  `runtime_kind` (`docker`|`podman`), `status` (`ok`|`timed_out`|`cancelled`),
  `timed_out`, `cancelled`, `no_mutation:true`, `read_only:true`, `truncated`,
  `output_truncated`, `rows_truncated`, `fields_truncated`, `output_bytes`,
  `output_limit` (262144), `rows_limit` (256), `timeout_ms` and `limits`.
  Runtime selection reuses `--opencode-runtime-kind auto|docker|podman`
  (default `auto`: docker then podman fallback; explicit kind never falls
  back). Missing runtime -> `runtime_unavailable` (`runtime_not_found` with
  configured `runtime_kind`); selected runtime failure/start failure/daemon
  connection failure -> `docker_unavailable` (`runtime_start_failed`,
  `daemon_unavailable`, or `runtime_command_failed`). Runtime stdout is capped
  at 256 KiB (incomplete trailing line dropped; `output_truncated`), stderr is
  capped at 8 KiB and **never returned or logged**; runtime nonzero exits
  return generic messages without stderr/path/secret echo. Timeout/cancel/
  shutdown kill the runtime process group (`Setpgid` + `SIGKILL` to `-pid`);
  timed-out/cancelled list/details settle with status flags and empty result.
  Fields are sanitized with control-byte/whitespace normalization and
  `sanitizeContainerText` redaction (passwords/tokens/basic/bearer/URLs/
  absolute paths -> `[redacted]`/`[url]`/`[path]`) and bounded per column
  (id 64, name 128, image 256, status 128, ports 512, created 128, command 512
  bytes; `fields_truncated`).
- **Environment/redaction/no-leak:** the runtime child receives only a small
  non-secret allowlist (`PATH`, `HOME`, `USER`, `LOGNAME`, `TMPDIR`, locale/
  `TZ`/`NO_COLOR`, `XDG_*`, Docker/Podman client connection vars such as
  `DOCKER_HOST`/`DOCKER_CONFIG`/`DOCKER_CONTEXT`/`CONTAINER_HOST`); `TRICH_*`,
  tokens, secrets, passwords, API keys and all other service env values are
  never passed. Service logs never contain container rows, ids, commands,
  runtime stderr, env values or tokens; canonical state/frame/trace and
  restore files never contain container data. Reuses existing
  `--opencode-runtime-kind` flags (no new service flag).
- **Coverage:** `docker_test.go` (targeted fake-runtime fixtures) and
  `docker-check.mjs` stage 61 cover exact argv, filtered env, injection
  denial, sanitization/redaction, caps/truncation, timeout/cancel/process
  group cleanup, unavailable/fallback, capability/role denials, deferred stop,
  no mutation and secret/log non-leak.


## Native Apt browser service backend (`apt`, additive)

The additive `apt` op backs the native host Apt browser matching Bred
`js/apt.mjs` user-visible behavior without exposing a shell:

- **Capability/roles:** `hello` advertises `"apt"`, accepts `"apt"` in
  `capabilities`, adds it to `negotiated_capabilities` iff requested and
  granted, and always returns `apt_access:{granted,actions:["search","info",
  "contents","install","remove"],mutating_actions:["install","remove"],
  host_window_only:true}`. Grant requires edit/command role and a host-window
  connection (stdio, or socket that presented the service `host_token` as
  `hello.host_token`); read-only roles/agents/containers are denied
  (`capability_denied`, `capability:"apt"`, `no_mutation:true`, no `seq`).
  `install`/`remove` are host-window system mutations via fixed argv
  `sudo -n apt-get install|remove --yes <pkg>` with no shell and filtered env;
  host launch uses the default edit-role window connection with the instance
  host token.
- **Actions/fields:** `action` defaults to `search`; supported actions are
  `search` (`term` required, trimmed non-empty printable <=128 bytes, no
  leading `-`/NUL/control), `info` (`apt-cache show`), `contents`
  (`dpkg --listfiles`), `install`/`remove` (`sudo -n apt-get ... --yes`);
  package actions accept `package` (or alias `name`), strict
  `[A-Za-z0-9][A-Za-z0-9+._:-]{0,127}` with no `..`. Optional `timeout_ms`
  (1..300000, default 30000), `open_in:"current"|"split"` (default current),
  `orientation:"vertical"|"horizontal"` (default vertical). Missing/empty/
  invalid terms or packages return structured `invalid_request` with reasons
  `missing_search_term`/`empty_search_term`/`invalid_search_term`/
  `missing_package`/`invalid_package`/`invalid_action`, no view/seq change.
- **Output views:** Each request creates/reuses an editable transient
  `output` view (`surface` one of `apt-search`/`apt-info`/`apt-contents`/
  `apt-install`/`apt-remove`, title `Apt Search Result: <term>` / `Apt Info:
  <pkg>` / `Apt Contents: <pkg>` / `Apt Install: <pkg>` / `Apt Remove: <pkg>`),
  placed in the active pane or a new split (`open_in:"split"` focuses the new
  pane and leaves the source pane intact). Output starts empty at point line 0
  (Bred `afterEndPoint`-style, no echoed command line); same surface+subject
  idle view is reused, a running duplicate returns `event_failed` "Command
  already running", and at most 4 output jobs run concurrently. Successful
  requests `seq++`/publish and return `ok/action/surface/view/view_id/apt`;
  canonical `.state`/`.frame` remain core-buffer-only and unchanged.
- **Bounds/security:** argv-only fixed executables (no shell, no user flags/
  formats), filtered non-secret child env (PATH/HOME/USER/LOGNAME/TMPDIR/TZ
  plus fixed `LC_ALL=C`, `LANG=C`, `DEBIAN_FRONTEND=noninteractive`,
  `APT_LISTCHANGES_FRONTEND=none`, `NEEDRESTART_SUSPEND=1`), 64 KiB output cap,
  process-group timeout/cancel (`shell-interrupt`/`close-buffer`/shutdown),
  ANSI/control stripped and auth token redacted from apt output chunks.
  `shell-run action:"rerun"` rejects apt views so subjects are never
  re-executed through `/bin/sh`. Restore preserves apt output-view
  surface/identity with generic title only, clearing command/output/text and
  rejecting rerun. No secrets/tokens/raw env are persisted or logged.
- **Coverage:** `logic-go/apt_test.go` covers capability/role matrix,
  missing/empty/invalid inputs, exact fixed argv + filtered env (fake
  `apt-cache`/`dpkg`/`sudo`), output view reuse/split placement, titles/
  surfaces/point, timeout/cancel/concurrency/duplicate conflicts, ANSI/token
  sanitization, shell-run rerun rejection, canonical stability and
  restore-clears-transient-output.

## Rendered Markdown view (`markdown`, `markdown-link`, additive todo 076)

`kind:"markdown"` is an additive non-editable structured view inside the normal
single-area/pane/split/layout/ring/restore taxonomy; `hello` advertises
`"markdown"`/`"markdown-link"` capabilities and appends `"markdown"` to
`surface_kinds` before `processes` (legacy `capabilities:["processes"]`-only
negotiation without `"markdown"` retains the historical ordered list so the
committed processes trace fixture stays byte-identical). It owns no core buffer, so canonical `.state`/`.frame`/`.trace`
for existing editable/Dir/Code fixtures are byte-identical; `state` still emits
only the core state while `view` carries the rendered view entry. Markdown
views may be opened multiple times for different sources, split/tabbed/focused/
closed/history-navigated like other views, and `close-buffer` supports them
(`closed_kind:"markdown"`, optional `closed_markdown` source path).

- **Opening/routing:** `Dir` `open` (Enter) on `.md`/`.markdown`/`.mdown`/
  `.mkd` (case-insensitive, workspace or `@samples`) opens a rendered view in the
  current pane or split (`open_in`/`orientation`/`replace`), while `Dir`
  `open` with `editable:true` (host `e`) opens the editable source and leaves
  non-markdown behavior unchanged. `open-file` keeps existing editable-buffer
  semantics (so editor/agent/script callers keep raw markdown buffers);
  `markdown action:"open"` is the explicit render-open form. Rendering from an
  existing editable markdown buffer (`markdown action:
  "render"|"view"|"rich"`) parses the current buffer text (including unsaved
  edits), stores a runtime preview flag, and never loses the editable buffer;
  `markdown action:"edit"` / host `e` opens or reuses that editable buffer/view.
- **Rendered view fields:** top-level `lines` are the rendered plain display
  lines (`line_count`, `content_revision`); the additive `markdown` object
  carries `source_path`, `source_name`, `status` (`ok`/`fallback`/`missing`/
  `error`), `reason` (`too_large`, `binary_file`, `file_not_found`,
  `invalid_path`, `unreadable`, ...), `read_only:true`, `revision`,
  `line_count`, bounded `spans[]` (`{line,start,end,style}` byte offsets over
  `lines`; style tokens include `h1`..`h6`, `bold`, `italic`, `strike`, `code`,
  `code-block`, `link`, `quote`, `list-marker`, `task-done`, `task-todo`,
  `table-header`, `table-cell`, `table-rule`, `rule`, `html`, `math`, `image`, `fallback`),
  additive `line_scales[]` aligned with `lines` (default 1.0; heading levels
  use Trich-like sizes 2.0/1.75/1.5/1.25/1.125/1.0625; headings wrap using
  width/scale base columns and trailing spacer rows reserve the extra glyph
  height), `links[]` (`{line,start,end,text,href,kind,anchor?}` with `kind` `external`/
  `anchor`/`file`/`unsupported`/`invalid`), `anchors[]`/`headings[]`
  (`{id,line,level,text}`/`{level,line,text,anchor}`), `code_blocks[]`
  (`{start_line,end_line,lang}` 0-based half-open rendered-line ranges), and
  truncation flags (`truncated`, `truncated_lines`, `spans_truncated`,
  `links_truncated`, `anchors_truncated`) plus `limits`. Additive runtime-only
  stale-source metadata (omitted when clean): top-level
  `ServiceViewEntry.modified_on_disk:true` plus `markdown.modified_on_disk:true`,
  `markdown.disk_status` (`changed`/`deleted`/`recreated`) and
  `markdown.disk_reason` (`source_changed`/`file_not_found`/`source_recreated`);
  the same top-level `modified_on_disk` field contract is used by editable
  buffers so host clients can show the modified-on-disk prompt for both.
  Existing fixture entries without `markdown` are unchanged (field omitted).
- **Parser/rendering:** stdlib Go parser in `markdown_parse.go` supports ATX and
  setext headings h1-h6, paragraphs, soft/hard line breaks, emphasis/strong/
  strike, inline code, fenced and indented code blocks (info/lang), blockquotes,
  nested ordered/unordered lists with ordered `start`, GFM task items, tables
  with header/alignment/body cells, rules, inline/reference-free links and
  images/alt text, angle/bare autolinks, raw HTML kept literal/muted (never
  executed), backslash escapes/entities, and optional `\(...\)`/`\[...\]`/
  `$$...$$` math pass-through. Rendering wraps to the pane content width
  (20..240 columns; scaled heading lines wrap using width/scale columns and
  emit trailing spacer rows for their larger glyphs). Markdown tables render
  as box-drawn monospace grids (`┌─┬─┐`, `│`, `├─┼─┤`, `└─┴─┘`) with column
  alignment, header/body style spans (`table-header`/`table-cell`) and border
  `table-rule` spans, inline formatting/links/code fills, word wrapping to
  fitted column widths, and horizontal overflow (scrollable) when unbreakable
  min-content words or many columns exceed the pane width (Code transcript/
  tool Markdown uses strict-fit shrinking + hard token wraps because those
  rows are horizontally anchored); ragged
  header/delimiter column counts keep the header column count with missing
  alignments left-aligned. Code and table overflow stays horizontally
  scrollable. Caps: source bytes 256 KiB, source lines 4000, rendered lines
  3000, line bytes 512, spans 4096 (64/line), links 512, anchors/headings 512,
  code blocks 128, table cells 128/table, rows 128/table and nesting depth 12;
  binary or oversized files render a safe bounded fallback message/plain
  preview without raw binary content.
- **Read-only:** `apply` (except window-global resize/quit), `save`, `save-as`,
  `revert-buffer` (unless the target is the markdown view; see below), typing
  keys and undo never mutate a focused rendered markdown view and return
  `read_only_view` with `{view_id,kind,op,editable:false}` and no `seq` bump.
  `view-range` returns bounded rendered lines; `view-point` on markdown returns
  `read_only_view`. Edits/saves happen in the source editable buffer opened by
  `e`/`edit`.
- **Refresh/watch and revert (modified on disk):** `markdown action:"reload"|"revert"`
  and `revert-buffer` targeted at the markdown view explicitly re-read the source
  from disk, re-render, refresh the stat baseline, clear `modified_on_disk`
  (response additive `modified_on_disk:false`; top-level view field omitted when
  clean), bump `revision`/`content_revision`/`seq`, and publish; missing sources
  become the safe `status:"missing"`/`reason:"file_not_found"` fallback and
  binary/oversized sources become bounded `fallback`/`binary_file`/`too_large`
  statuses/reasons without exposing raw contents; markdown views never write to
  the source. When `--file-watch-interval` is enabled (default 750 ms, `0`
  disables), the bounded file watcher ticker also stats open on-disk markdown
  source paths and **never silently auto-reloads** changed/deleted/recreated
  sources: while the disk stat differs from the rendered snapshot baseline it
  keeps the previously rendered `lines`/`status`/`reason`/`revision`/
  `content_revision` visible/authoritative (no content/revision bump) and sets
  additive `modified_on_disk:true` on the view entry plus
  `markdown.modified_on_disk:true`/`disk_status`/`disk_reason`
  (`deleted`/`file_not_found`, `recreated`/`source_recreated`,
  `changed`/`source_changed`), advancing `seq` and publishing one normal
  watcher update. The flag clears only by a successful explicit
  reload/revert/revert-buffer, or when a later tick observes the disk stat back
  at the exact rendered snapshot baseline (additive `event=cleared`
  transition, no content/revision bump); repeated unchanged/flagged ticks
  publish and log nothing. Transition-only safe stderr logs are bounded to
  `trich-slice: info markdown_watch event=modified|cleared|reloaded
  view=... path=... status=... reason=...` (escaped/truncated path, no source
  content/secrets/tokens). From-buffer previews are left untouched until
  explicit reload/edit. Baselines and `modified_on_disk`/`disk_*` metadata are
  runtime-only and never persisted; restore re-renders from the current source
  path with a fresh baseline.
- **Restore:** optional additive `restoreView.markdown {source_path}` stores only
  the validated relative workspace/profile-root source path; raw source/rendered
  contents, absolute paths, and `@samples` alias markdown views are omitted
  (mirroring existing alias buffers/listings). On load the view is recreated
  with its tab/pane/split/focus/history/scroll, re-rendered from the current
  source, or rendered as a safe `status:"missing"`/fallback if the source is
  missing/changed/binary/oversized; invalid/escaping markdown paths fail restore
  validation.
- **Links/anchors:** heading anchors use GitHub-style lowercase slugs with
  duplicate `-1`/`-2` suffixes; `#anchor` jumps within the rendered document
  (and acts as the follow-up scroll for `file#anchor` markdown targets). External
  `http`/`https`/`mailto` activation is a structured response only; the host
  uses an argv-only `xdg-open` (no shell) and logs only scheme/ok/reason.
  Relative links are confined to the source root/workspace (or `@samples`
  alias) — escaping/broken/invalid links are structured no-ops with safe error
  text. `raw`-style agent coverage: rendered `lines`/`spans`/`links` are
  available in `view`/`view-range`; raw source text is reached by existing
  editable-buffer ops after `markdown action:"edit"` or opening the markdown path
  as an editable buffer via `open-file`/Dir `e` (no new raw schema).

## Error codes

`invalid_json`, `invalid_request`, `invalid_id`, `invalid_audit`,
`invalid_base_seq`, `invalid_event`, `invalid_since_seq`, `hello_required`,
`auth_required`, `auth_failed`, `unsupported_protocol`, `unsupported_version`,
`role_mismatch`, `capability_denied`, `unknown_op`, `event_failed`, `conflict`,
`not_implemented`, `read_only_view`, `view_not_found`, `pane_not_found`,
`split_not_found`, `listing_required`, `session_not_found`, `session_required`,
`permission_not_found`, `question_not_found`, `code_unavailable`,
`adapter_error`, `restore_unconfigured`, `restore_write_failed`,
`no_attention`, `attention_not_found`, `invalid_path`, `already_exists`,
`not_found`, `not_empty`, `file_exists`, `binary_file`, `already_open`,
`file_not_found`, `man_ambiguous`, `man_failed`, `processes_required`,
`invalid_container`, `runtime_unavailable`, `docker_unavailable`, `stop_failed`,
`row_not_found`, `stale_row`, `action_out_of_scope`, `not_repository`, `outside_repository`, `git_unavailable`,
`link_escape`, `link_not_found`, `link_unsupported`, `anchor_not_found`,
`cut_not_found`, `vc_failed`, `unsupported`, `github_token`, `github_auth`,
`github_not_found`, `github_http`, `github_too_large`, `github_failed`,
`vc_need_dir`, `vc_dirty`, `vc_fetch_failed`, `vc_checkout_failed`.

Responses always include `ok`, and errors include `code` and a human-readable
`error`; `seq` is always the current revision.

## Legacy M2-T0 v0 compatibility

The M2-T0 protocol (`--protocol stdio`, default, and explicit
`--protocol-version 0`) is unchanged byte-for-byte: requests are legacy `op`
objects (`open`, `apply`, `save`, `state`) with legacy responses
(`{"ok":true}` / `{"ok":false,"error":"..."}` / `{"ok":true,"state":"...","frame":"..."}`),
no `v`/`type`/`id`/`seq` envelope, and no hello requirement. It remains the
compatibility mode for existing scenario/bake-off harnesses (`logic-go/test.sh`
raw transcript parity and `m2/bakeoff.mjs`). A v1 connection does not silently
mix v0 ops: use `--protocol-version 0` (or omit the flag) for legacy clients
and `--protocol-version 1` / `--service stdio` for v1 clients. Socket transport
is v1-only; legacy v0 stays stdio.

## Example v1 session

```jsonl
{"v":1,"id":"h1","op":"hello","protocol":"trich-context","protocol_version":1,"role":"edit"}
{"v":1,"id":"o1","op":"open","path":"a.txt","base_seq":0,"source":"test","actor":"agent:ses_1"}
{"v":1,"id":"s1","op":"subscribe","since_seq":1}
{"v":1,"id":"a1","op":"apply","event":["key","A->"],"base_seq":0}
{"v":1,"id":"a2","op":"apply","event":["key","A->"],"base_seq":1}
{"v":1,"id":"st","op":"state"}
```

`a1` returns a `conflict` with the current `seq`/`state`/`frame`/`view` and
changes nothing; `a2` succeeds and produces both a response and an `update`
event for `sub-0` at `seq:2`. The `o1` response carries `audit` separately;
`state`/`frame` bytes are identical to the v0 direct scenario for the same
event sequence.

On a socket the same session adds `"token":"<token>"` to `hello`; a read-only
hello can request `role:"read-only"` and is rejected for `open`/`apply`/`save`,
`lifecycle`, and `quit` with `capability_denied` without changing `seq`.
