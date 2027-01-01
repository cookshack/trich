# Layered symbol navigation and multi-root workspace — normative contract (todo 065)

Status: normative contract, owner-approved hybrid D with pragmatic staging
(2026-12-22; contract consistency cleanup by todo 081). Applies to todos
066-070. `PROTOCOL.md` and `README.md` may
summarize or link this file; where a summary and this file disagree, this file
is authoritative for symbol navigation until the additive protocol/code merge
makes the corresponding `PROTOCOL.md` entry authoritative. Existing
`goto-definition` behavior in `PROTOCOL.md` remains the compatibility baseline.

This contract defines one provider-neutral symbol resolver, one multi-root
workspace model over profile `roots`, the host candidate/picker UX, query
lifecycle/cache rules, the v1 engine decision, the opt-in LSP security
boundary, and the stable query surface handed to a later omnisearch card.

No source changes are made by todo 065. Todos 066-070 implement this contract
additively; no new runtime dependency is required for basic navigation.

**Implementation status (todo 067/068, 2026-12-24):** the live syntactic index
provider is implemented with pure-Go option 1 (§6): stdlib-only lexers and
lightweight C/Go/JS/TS/Python extraction, bounded worker/build sync, unsaved
buffer overlays, external watcher/incremental updates, owner-only versioned
cache, and `references`/`workspace-symbol` service ops; no cgo, helper
process, or `syntax/` change was needed (`CGO_ENABLED=0` kept).
Cached Tags++ remains the fallback for unsupported languages/no index result.
**Implementation status (todo 069, 2026-12-24):** the opt-in host-authorized
`lsp` provider is implemented in `lsp_config.go`/`lsp_client.go`/
`lsp_provider.go`: profile options `symbols.lsp` (`enabled` false by default,
`servers[]` with safe `id`, normalized languages C/Go/JS/TS/Python, explicit
absolute `command` without shell interpolation/PATH discovery, separate argv
`args`, optional root allowlist, bounded safe `env` allowlist, init/request/
idle timeouts, `max_rss_bytes`) and `symbols.providers` (fixed relative order
`lsp > index > tags > fallback`; omitting a tier disables it). Host stdio
connections and socket connections presenting the service `host_token` are
authorized (`symbol-lsp` advertised in hello only when configured+authorized;
`symbol-navigation` advertised always; `denied_capabilities` unchanged);
agent/container socket connections and all unconfigured/disabled servers get
`denied/not_host_authorized`, `unavailable/not_configured`, or
`unavailable/disabled` and never spawn. Lazy per-query spawn with bounded
process group, JSON-RPC initialize/capabilities/definition/references/
workspace-symbol, versioned `didOpen`/`didChange` unsaved overlays, request
ids/cancel/timeout, crash/timeout/backoff/idle-stop/shutdown cleanup, result/
message/memory/process caps, and 075 path-attempt URI mapping are covered by
`fixtures/mock-lsp/server.mjs`, Go `lsp_test.go`, and `symbol-lsp-check.mjs`
(stage 60); optional real-server smoke uses `lsp-real-smoke.mjs` with
`/usr/bin/clangd`. Lifecycle status exposes safe `symbol_lsp` counts only.

Todo 068 implements the host symbol UX around the existing `A-g d` (`goto
definition`) key plus the `workspace symbols`/`find references` commands
(candidate preview, cross-root replace/split open with history back, async
workspace-symbol prompt and bounded references list with cancel/stale/timeout
no-op handling; `workspace symbols`/`find references` are unbound by default
and available via `A-x`/command/script/profile, per owner direction
2026-12-24 not to add new default `A-g` bindings),
the agent-cli semantic commands, and the gvmd+gvm-libs multi-root recipe;
service `definition`/`goto-definition` current-placement opens now use
`open-file` replace semantics for origin history, and restore validation
accepts active-profile-root leading-`..` safe paths while still rejecting
absolute/outside/path-syntax violations.
**Implementation status (todo 070, 2026-12-25):** symbol-navigation polish,
workspace configuration docs, bench evidence, and omnisearch handoff are
complete: additive `symbols.cache.enabled` option (default true; false keeps
the index in memory only and never creates/reads/writes the cache directory),
bounded stale-temp cleanup and corrupt/oversized cache-file removal with
safe count-only `lifecycle status` `symbol_index` diagnostics (`active`,
`revision`, `files`, `symbols`, `bytes_scanned`, `truncated`, `cache_enabled`,
`cache_warm`, `cache_removed`, `skipped` counts; no paths/options/query text);
goto-picker/workspace-symbol/references overlays truncate titles/input/rows at
UTF-8 rune boundaries with `...` using live font/scale geometry, keep
pointer/keyboard select/activate parity, expose in-flight `searching` no-op
messages, and render under light/modern themes and font zoom
(`host-wayland/tests/164-symbol-polish.sh`); reproducible symbol bench
artifacts/docs live under `bench/symbol-bench.mjs`, `bench/SYMBOL-NAV.md`, and
`bench/results/symbol-bench.json`; the stable omnisearch API/provider/fixture
contract is in [`OMNISEARCH-HANDOFF.md`](OMNISEARCH-HANDOFF.md), and
`symbol-index-check.mjs` (stage 58) now also verifies the fixture's
`expected-workspace-symbols.json` snapshot (`symbols-omnisearch-fixture`) and
cache-disable/lifecycle behavior. The shared option schema
(`bin/trich-option-schema.mjs`/`option_schema.go`) is owned by parallel card
064/lead; exact symbol option schema/default/type proposals are reported there
rather than edited here.

---

## 0. Scope, terms, and staging

- **Context / workspace root**: the context service's launch cwd (process
  current directory at startup), canonicalized as `root-0`.
- **Active roots**: `root-0` plus the configured profile `roots` (from
  `trich-init/v1` `root()`/derived command/place roots) that are safe,
  normalized directories and pass the root validation in §4.
- **Symbol query**: a read-only provider query over the active roots and open
  buffer overlays. Symbol queries never change `seq`, buffers, views, layout,
  focus, buffer text/point/mark/modified flags or undo/redo stacks, files,
  restore state, canonical `.state`/`.frame`/`.trace`, or subscriber events.
- **Open**: the mutating action of `definition` with `open:true` or legacy
  `goto-definition` that opens/focuses an editable buffer at a candidate per
  `open-file` semantics and bumps `seq` exactly once. Opening never edits
  buffer text or creates/clears an undo step; ambiguous, stale, cancelled,
  timed-out, and failed outcomes never open or touch undo/redo.
- **Tier**: one provider family in the fixed order `lsp` (0) > `index` (1) >
  `tags` (2) > `fallback` (3).
- **Staging**: 066 implements the cached async `tags` provider, multi-root
  path policy/representation (075), candidate model, legacy `goto-definition` mapping, and
  host picker. 067 implements the pure-Go live `index` provider,
  `references`/`workspace-symbol`, unsaved overlay, watcher/cache. 068
  implements host workspace-symbol/references UX, jump history, agent-cli
  commands, and the gvmd+gvm-libs recipe. 069 implements the opt-in host-only
  `lsp` provider. 070 polishes, benches, documents, and provides the
  omnisearch handoff. Every stage keeps the envelope and candidate schema in
  this file stable.

---

## 1. Operations, envelope, roles, and audit

### 1.1 Protocol v1 operations

The new symbol ops below are **additive v1 ops** and are available in the v1
server (`--service stdio|socket`, `--protocol-version 1`); existing legacy
`goto-definition` gains the additive behavior/fields in §1.5 without changing
its compatibility baseline. Legacy v0 protocol is unchanged and gets no
symbol ops.

| Operation | Role | Mutates `seq` | Purpose |
| --- | --- | --- | --- |
| `symbol-at-point` | `edit` | no | Read/token at the focused editable buffer point (or an explicit editable target/position) and return its definition candidates without opening. |
| `definition` | `edit` | only when `open:true` succeeds | Resolve definition/declaration candidates; by default a pure query; optionally open one selected/unique candidate. |
| `references` | `edit` | no | Return bounded, ranked reference occurrences of a symbol across active roots. |
| `workspace-symbol` | `edit` | no | Bounded symbol search across active roots, suitable for host/agent/omnisearch. |
| `symbol-cancel` | `edit` | no | Cancel running symbol query jobs owned by the calling connection. |
| `goto-definition` (existing) | `edit` | yes on opened target | Legacy compatibility adapter over `definition` + open (§1.5). |

`read-only` is denied every symbol op, including `symbol-cancel`, with
`{"ok":false,"code":"capability_denied","role":"read-only","op":"<op>"}` and
no job, provider work, `seq` bump, buffer/text/point/modified change, or
undo/redo change. `edit` and `command` connections may use base symbol ops
subject to normal LSP tier capability gating (§7); the host window and agent
clients (agent-cli defaults to `edit`) use the same ops. Only successful
`definition open:true`/legacy open mutates layout/focus/`seq` via `open-file`
semantics and never edits text or undo/redo state.
Authorization is server-side connection role/capability only; request
`source`/`actor` strings are **never** authorization.

### 1.2 Common request fields

Common to all new symbol ops:

- `v` (optional, must be `1` if present), `id` (optional string/number echoed
  verbatim), `source`, `actor` (optional untrusted audit strings, normalized
  and bounded exactly as in `PROTOCOL.md`).
- `timeout_ms` (optional integer, default `5000`, range `1..30000`, inclusive;
  a total wall deadline for the query, including provider timeouts/fallback).
- `limit` (optional integer, default `50`, range `1..200`; alias
  `max_results` with the same validation and conflict rule as
  `workspace-search`: supplying both with different values is
  `invalid_request`).
- `content_revision` (optional non-negative integer): validated as an integer
  for all new symbol ops, but only meaningful/consulted when a position-based
  query (`symbol-at-point`, or `definition`/`references` with no `symbol`)
  targets a resolved editable buffer. At accept time, before any snapshot or
  provider work, if supplied on such a query and not equal to the target
  editable buffer's current `content_revision` (the service's current
  monotonic content revision for that buffer), the query completes immediately
  with `ok:true,status:"stale",stale:true,revision:<current>,candidates:[],
  candidate_count:0,truncated:false,cancelled:false,timed_out:false,
  elapsed_ms:0`, and `providers[]` entries all `skipped` with reason
  `stale_revision`; there is no provider invocation, no provider job, no open,
  and no `seq` bump (the stale response still consumes one shared `query_id`
  per §1.3; op-specific result fields such as `word`/`position`/`occurrence`
  are omitted, and `definition open:true` returns `opened:false,selected:null`
  with no `view`/`view_id` per §1.4). If equal, the query captures that
  revision in its accept-time snapshot and later edits do not make it stale
  or change its result (§1.3).
  On explicit-symbol queries, `workspace-symbol`, or position-based disk-only
  targets with no editable buffer revision, `content_revision` is ignored (no
  stale check; `revision:null`).
- Target fields:
  - `view` (optional string; editable view id or `path` selector; default the
    focused editable view). Non-editable, missing, or Dir/Code/Man/processes
    targets return `read_only_view` / `not_editable` / `view_not_found` with
    no job and no `seq` change, matching existing semantic-op conventions.
  - `line`, `col` (optional 1-based integers for position-based ops; if
    omitted the target buffer's current point is used; if one is given the
    other defaults to `1`; out-of-range is clamped to buffer/line bounds like
    `open-file`/`goto-line`; non-integer or negative is `invalid_request`).
  - `symbol` (optional string, max 256 bytes, no NUL/control; trimmed; must
    match the identifier grammar `[._a-zA-Z0-9]+`; for explicit-symbol
    `definition`/`references`). Exactly one of position or `symbol` is used:
    if `symbol` is present it takes precedence and no buffer is required;
    if absent the editable buffer point/path position is used.
  - `path` (optional file path: a work-root-relative safe path, or an
    absolute/`..`/symlink path attempt resolved with normal OS semantics per
    §4.2/075; for explicit-symbol queries it is the origin/context file used
    for import/scope/same-root ranking, and for position-based queries with no
    `view` it supplies the file to read from an open buffer overlay or disk).
    Syntax-invalid paths return `invalid_path`; missing/unreadable paths
    return `not_found`/`invalid_path` with safe error metadata that never
    echoes the rejected value or leaks content/secrets; active-root response
    paths are normalized to safe work-root-relative `path`, while outside-root
    attempts follow §4.2/075.
- Unsafe/oversized strings, conflicting aliases, control characters, and
  invalid types return synchronous `invalid_request`/`invalid_path` with a
  generic message that does not echo the value.

`symbol-at-point` request fields are the position/target fields and common
fields above (no `open`). `definition` adds `open` (bool, default `false`),
`open_in` (`"current"|"split"`, default `"current"`), `orientation`
(`"vertical"|"horizontal"`, default `"vertical"`), and `candidate_id` (string,
optional; selects a candidate returned by a prior/current query for open or
selection). `references` adds `include_declaration` (bool, default `false`)
and accepts position or explicit `symbol`. `workspace-symbol` requires `query`
(string, trimmed non-empty, max 128 bytes, no NUL/control; never echoed in
errors/logs) and accepts optional `kind` (string or array of strings; each
normalized per §2), `root_id` (string; restrict to one active root),
`scope` (optional substring filter), and `limit`/`timeout_ms` only (no
position/buffer fields; supplying position fields is `invalid_request`).

### 1.3 Query ids, async execution, concurrency, and cancellation

- Each accepted query op call gets a context-unique `query_id`:
  `symbol-<N>` where `N` starts at 1 and increments by exactly 1 for every
  accepted query call. The authoritative query-op list sharing this counter is
  the four new query ops `symbol-at-point`, `definition`, `references`,
  `workspace-symbol`, plus legacy `goto-definition` (which consumes one shared
  id for its underlying open-aware `definition` resolution, never a second
  id; §1.5). Cancelled/timed-out/failed/stale/no_word/ambiguous query
  completions and legacy-error completions still consume their id, and ids
  are never reused. Synchronous pre-accept rejections that never become a
  query (`invalid_request`, `invalid_path`, `capability_denied`,
  `read_only_view`, `not_editable`, `view_not_found`, path `not_found`, or
  concurrency-limit `event_failed`) allocate no `query_id` and consume no
  counter value. `symbol-cancel` and non-symbol ops are not assigned a
  `query_id` and never consume the counter.
- Every accepted query is answered with **exactly one** normal
  `type:"response"` carrying the original `id` when the job finishes (or when
  it completes immediately for local/stale/no-word cases).
  The serialized service loop only validates, resolves target/revision,
  snapshots buffer point/text for accepted position queries, assigns
  `query_id`, registers any running job, and dispatches work; immediate
  no-word/stale-revision responses skip provider dispatch. Tag parsing/loading, index build/lookup, fallback scans,
  and LSP I/O run on bounded workers off the serialized loop; the loop keeps
  serving input/editor/state requests while they run. Completion is delivered
  through the service event queue with a job-identity check exactly like
  `workspace-search`/`man`.
- At most **4** symbol query jobs run concurrently per context (`max_concurrent
  = 4`), counting all five accepted query ops (§1.3 list, including legacy
  `goto-definition`) that require provider/worker execution; immediate
  stale/no-word/local completions consume their `query_id` but do not occupy a
  concurrency slot. A fifth running query returns synchronous `event_failed`
  with `{"limit":"symbol_queries","max_concurrent":4}` and no `seq` bump.
  Index build/refresh workers are bounded separately (default 2 workers per
  context; §5) and are coalesced/lazily started.
- Accept-time snapshot and revision rule: at accept, the service resolves the
  target and applies the `content_revision` equality check in §1.2. On
  mismatch it returns `stale` immediately with `revision` equal to the target
  buffer's current revision at accept and no provider work. When the check
  passes (or no `content_revision` was supplied), a position/buffer-derived
  query captures the target editable buffer's current text snapshot, point,
  path, and `content_revision` at accept time; that captured revision is the
  query's `revision`. The query never reads later edits: edits made after
  accept do not make the job stale and do not change its result. Every query
  response (not the `symbol-cancel` ack) includes `revision` and
  `index_revision` (current context symbol-index generation; `0` if no index
  provider is active/loaded):
  `revision` is the target buffer content revision captured at accept for
  position/buffer-derived queries (and, for a `stale` response, the current
  accept-time revision that failed the equality check), or `null` for
  explicit-symbol, workspace-symbol, and disk-only position queries with no
  editable buffer revision.
- `symbol-cancel` fields: optional `query_id` (`symbol-N`) and/or
  `request_id` (original request `id`, string or number); both may be given
  and must match the same job; with neither it cancels all running symbol
  queries owned by the calling connection. It only matches jobs owned by that
  client. Response:
  `{"ok":true,"cancelled":true|false,"cancelled_count":N,"query_ids":[...]}`
  (sorted); an explicit target that is not a running query owned by this
  client returns `not_found`. It never bumps `seq`.
- A cancelled query's original request still receives exactly one full §1.4
  query response with `ok:true,status:"cancelled",cancelled:true,
  query_id:<id>,candidates:[],candidate_count:0,stale:false,timed_out:false`
  (and `opened:false,selected:null` for open-aware requests), with providers
  recorded `cancelled/query_cancelled` and no open/`seq` bump. If a worker
  finishes just before the cancel is processed, the queued completion adopts
  cancellation (exactly like `workspace-search`): no open, no `seq` bump.
  Disconnecting a socket client cancels and removes its symbol jobs (removed
  jobs receive no further response); context shutdown cancels all workers.
  Cancellation never falls through to lower provider tiers.
- Provider timeout/crash/unavailability is **not** a query cancellation:
  the resolver falls back to lower tiers within the remaining query deadline
  (§3) and returns `status:"timed_out"` only if the whole query deadline
  expires before a result is available. A timed-out query returns `ok:true`
  with `timed_out:true`, `status:"timed_out"`, whatever bounded partial
  candidates completed (possibly empty; `truncated:true` when partial), and
  never auto-opens.

### 1.4 Response envelope and additive fields

Every query-op symbol response keeps the normal v1 envelope (`v:1,
type:"response",id,ok,seq`) and includes additive fields:

- Always on accepted/completed query-op responses (all four new query ops and
  accepted legacy `goto-definition`): `ok`, `op`, `query_id`, `status`,
  `candidates` (array, possibly empty), `candidate_count` (length of returned
  candidates), `truncated` (bool), `cancelled` (bool), `timed_out` (bool),
  `stale` (bool; always present, `true` only for a stale response and `false`
  otherwise), `revision` (integer or `null` per §1.2/§1.3), `index_revision`
  (integer), `elapsed_ms` (integer wall ms of worker work, deterministic only
  for assertions that allow tolerance; not part of canonical traces),
  `providers[]`, `limits`, and `audit` when `source`/`actor` were supplied.
  `limits` is an object with integer keys `max_candidates` (equal to the
  effective `limit`), `max_candidate_count` (200), `max_concurrent` (4),
  `max_timeout_ms` (30000), and provider caps from §3/§5; it never includes
  paths or query text. The `symbol-cancel` response is not a query-op response
  and returns exactly §1.3's `{"ok":true,"cancelled":bool,
  "cancelled_count":N,"query_ids":[...]}` plus `audit` when supplied (no
  `query_id`, `status`, `candidates`, `candidate_count`, `providers[]`,
  `revision`, or `limits` fields). Synchronous pre-accept error responses use
  the existing error envelope/codes with no `query_id`; accepted legacy
  error responses keep their existing legacy error fields and add `query_id`
  only (§1.5), not the candidate/status envelope fields.
- `status` is one of: `"ok"` (≥1 candidate), `"no_result"` (no candidates,
  no error), `"no_word"` (no identifier at point), `"ambiguous"` (more than
  one distinct candidate for an open-aware request; pure queries may also
  report `"ok"` with multiple candidates—`definition` with `open:true` and
  legacy `goto-definition` report `"ambiguous"`), `"timed_out"`,
  `"cancelled"`, `"stale"`, or `"partial"` (some tiers failed and lower tiers
  produced a result; candidates are valid). Invalid request/role/escape
  failures are `ok:false` with existing error codes
  (`invalid_request`,`invalid_path`,`capability_denied`,`read_only_view`,
  `not_editable`,`view_not_found`,`not_found`,`event_failed`).
- `providers[]` is always present and ordered `lsp`, `index`, `tags`,
  `fallback`. Each entry:
  `{"id":"lsp"|"index"|"tags"|"fallback","tier":0..3,"state":"used"|"empty"|"skipped"|"unavailable"|"denied"|"unsupported"|"timed_out"|"failed"|"cancelled","reason":"<machine token>","candidates":N}`
  plus optional `"elapsed_ms":N` when measured, with deterministic
  states/reasons: `skipped/higher_tier`, `skipped/stale_revision`,
  `skipped/query_too_short`, `skipped/unsupported`, `skipped/buffer_unnamed`,
  `empty/no_result`, `unavailable/not_configured`, `unavailable/disabled`,
  `unavailable/no_index`, `unavailable/no_tags`,
  `denied/not_host_authorized`, `unsupported/language`,
  `timed_out/provider_timeout`, `timed_out/index_timeout`,
  `failed/provider_error`, `failed/invalid_tags`, `used/ok`,
  `cancelled/query_cancelled`. `providers[]` never contains stderr,
  environment, absolute paths, query text, or server argv.

`symbol-at-point` adds: `word` (legacy `[._a-zA-Z0-9]` identifier at point;
empty when none), `position` `{line (1-based),col (1-based UTF-8 rune column),
offset (byte offset)}`, and `occurrence` `{kind}` with optional `scope` when
the target index/tier can classify the occurrence. It returns definition/declaration
`candidates` for `word` without opening. No identifier gives
`ok:true,status:"no_word",word:"",candidates:[]` (never an error for the new
op; legacy `goto-definition` keeps the `no_word` error).

`definition` response adds: `candidates[]`; when `open:true`, `opened`
(bool), `selected` (the chosen candidate or `null`; `null` on every no-open
outcome), `view`/`view_id` only on successful open, and `open_in`/`orientation`
echoes of the effective values. `definition` with `open:true` that returns
`ambiguous`, `no_result`, `no_word`, `stale`, `cancelled`, or `timed_out`
therefore has `opened:false,selected:null` and no `view`/`view_id`.
`references` returns `candidates[]`
with `role:"reference"` (plus definitions/declarations only when
`include_declaration:true`), `reference_count` (same as `candidate_count`),
and `files_scanned`/`bytes_scanned` counters when the index/fallback tier was
used. `workspace-symbol` returns `candidates[]` plus `query` is never echoed;
`candidate_count` is bounded by `limit`.

### 1.5 `definition` open behavior, `seq`, and legacy `goto-definition`

- `definition` with `open:false` (default) is a pure query: never opens,
  never changes focus/views/history/buffers/text/point/modified/undo/redo,
  never bumps `seq`, never publishes an event. `status` is
  `"ok"`/`"no_result"`/`"no_word"`/
  `"timed_out"`/`"cancelled"`/`"stale"`/`"partial"` (multiple candidates are
  returned sorted with `"ok"`; pure queries never report `"ambiguous"`).
- `definition` with `open:true`:
  - If there is exactly one **distinct** candidate location
    (`root_id,path,line,col,name`) or `candidate_id` names one returned
    candidate (and it is not cancelled/timed_out/stale), open it through the
    existing `open-file` semantics (`open_in`/`orientation`; line/col target)
    in one atomic mutation, set `opened:true,selected:<candidate>`, include
    `view`/`view_id`, bump `seq` by exactly 1, publish one normal snapshot,
    and return the result. `open_in:"current"` follows `open-file` current
    placement (activate the view in the active pane or replace/append the
    active-pane tab without splitting); `open_in:"split"` follows `open-file`
    split placement (split the active pane with `orientation`, default
    `vertical`, place the target view as the sole/active tab of the new
    focused pane, leave the source pane's tabs/active tab untouched, and keep
    any existing source-pane occurrence of an already-open view). The target's
    `path` is the safe work-root-relative path from §4.
  - If there are multiple distinct candidates and no `candidate_id`, do not
    silently pick the first: return `ok:true,status:"ambiguous",
    ambiguous:true,opened:false,selected:null,candidates:[...]` with no open
    and no `seq` bump. If `candidate_id` is unknown/not in the result set:
    `invalid_request` with no open/`seq` bump.
  - If no candidate: return `ok:true,status:"no_result"` (or `"no_word"` for
    no identifier), `opened:false`, no `seq` bump. Open failures use the
    existing structured open/open-file error codes with no `seq` bump.
  - Multiple candidates that resolve to the exact same `root_id,path,line,col`
    and name are deduped by §3; if only role differs at the same location,
    prefer `definition` over `declaration` and treat the result as unique.
- **Legacy `goto-definition`** is an adapter over the same resolver with
  `open:true`, `open_in:"current"`, focused editable buffer point, and legacy
  error/response compatibility:
  - Request shape is unchanged (`{}` fields optional; existing clients sending
    no fields keep working). It accepts additive optional `open_in`,
    `orientation`, `candidate_id`, `timeout_ms`, `limit` like `definition`;
    it does not accept `content_revision` in v1 and snapshots the focused
    editable buffer point at accept like the existing op.
  - Query identity/counter: every accepted `goto-definition` call consumes
    exactly one `symbol-<N>` from the same per-context shared counter as the
    four new query ops (§1.3) and returns that id as additive `query_id` on
    its response (success, ambiguous, cancelled, timed_out, no_result, and
    legacy error responses alike). It is one query with one id: the adapter's
    underlying open-aware `definition` resolution never allocates a second id.
    Cancelled/timed-out/failed calls and legacy-error completions (`no_word`,
    `no_tags`, `missing_tag`, `tag_path_escapes`, `tag_unreadable`,
    `tag_not_found`) consume and never reuse their id exactly like new-query
    failures, and those accepted legacy error responses keep their existing
    legacy error fields and add `query_id` only; synchronous pre-accept
    rejections that allocate no query id for new ops (`invalid_request`,
    `invalid_path`, `capability_denied`, `not_editable`, `view_not_found`,
    concurrency-limit `event_failed`) also return no `query_id` and consume
    no counter value. Successful open uses its id and bumps `seq` once;
    ambiguous/error/cancelled/timed-out outcomes never bump `seq`.
  - Non-editable/Dir/Code targets keep `not_editable` (with `view_id`/`kind`
    extras where the existing handler supplied them); no word keeps `no_word`;
    no candidates with no tag source in any active root keeps `no_tags`;
    no candidates with at least one tag source present keeps `missing_tag`
    and message `Missing: <word>`; invalid-syntax tag targets keep
    `tag_path_escapes`, and missing/unreadable/unavailable targets keep
    `tag_unreadable`/`tag_not_found`. Absolute/`..`/outside-root/symlink tag
    targets are attempted per §4.2/075 instead of rejected by a root
    allow-list. Errors never bump `seq`, never open on failure, and never leak
    content/secrets.
  - Unambiguous result (and any candidate found by a higher tier such as the
    live index or LSP) opens the target exactly as before, bumps `seq` once,
    publishes one snapshot, and returns the **exact existing legacy fields**:
    `ok:true`, `view`, `view_id`, `word`, `path`, `line`, `col`,
    `tag:{"name","path","line","col"}`, and `point:{"offset","line","col"}`
    when a focused editable buffer exists. For non-tags providers `tag`
    carries the resolved candidate's name/path/line/col for legacy consumers.
    Additive fields (`query_id`, `status:"ok"`, `candidates[]`, `provider`,
    `confidence`, `root_id`, `selected`, `opened:true`, `providers[]`) are
    included without changing the legacy field names/types/semantics.
  - Ambiguous result: do **not** silently open the first tag. Return
    `ok:true,status:"ambiguous",ambiguous:true,opened:false,word:<word>,
    candidates:[...]` (additive `query_id`, `providers[]`) with no `view` target change
    and no `seq` bump. The host picker selects a candidate and opens it via
    `definition` `open:true,candidate_id` or `open-file` (§2). Existing
    single-target scripts/callers therefore see the same fields and behavior.
  - `goto-definition` retains its mutating-op classification in `PROTOCOL.md`
    (`seq` bumps only on successful open), while pure queries never bump
    `seq` and never publish events.

### 1.6 Audit and logging boundary

- `source`/`actor` audit metadata is echoed as the existing separate `audit`
  object on symbol responses; it is untrusted and never affects
  authorization, ranking, paths, or canonical state. `symbol-cancel` echoes
  its own audit on the cancel response; the cancelled job's original response
  keeps that job's audit.
- Service logs and error text never include query strings, symbol names,
  candidate/source text, buffer contents, environment variables, tokens,
  LSP stderr/argv, or absolute paths. Safe structured diagnostic logs (if
  added) contain only op, status, provider states/counts, `root_id`, and safe
  work-root-relative paths. Legacy host `host_goto`/`host_goto_definition`
  lines for `A-g d` keep their existing bounded `word`/safe-relative `path`
  fields for test/UX compatibility, with no text/snippets/secrets; new
  workspace-symbol/references/picker logs keep bounded safe relative paths
  and row/selection indices only (no query text). No secret leaks. Absolute
  paths are never emitted for active-root targets, root config, environment
  values, server argv/cwd, or cache/restore data; the only permitted absolute
  path in a response/error is an outside-root tag/file attempt explicitly
  supplied as an absolute path and echoed with bounded error metadata per
  §4.2/075 (never content/secrets or unrelated absolute paths).

---

## 2. Candidate model and host UX contract

### 2.1 Candidate object

Every returned result (definition/declaration candidates, reference
occurrences, workspace-symbol rows) uses this **candidate** shape:

```json
{
  "id": "cand-0123456789abcdef",
  "name": "gvm_foo",
  "kind": "function",
  "role": "definition",
  "scope": "gvm",
  "scope_kind": "namespace",
  "root_id": "root-1",
  "root_path": "../gvm-libs",
  "path": "../gvm-libs/src/foo.c",
  "root_rel_path": "src/foo.c",
  "line": 42,
  "col": 5,
  "end_line": 42,
  "end_col": 12,
  "provider": "index",
  "provider_detail": "index:c",
  "confidence": 0.89,
  "rank": 1,
  "buffer": false
}
```

Field rules:

- `id`: deterministic opaque string `"cand-" + first 16 lowercase hex chars of
  SHA-256 over the UTF-8 string
  `trich-symbol-candidate-v1\0<provider>\0<root_id>\0<path>\0<line>\0<col>\0<name>\0<role>\0<kind>\0<scope>`
  using the safe `path`, never an absolute path. Stable across identical
  results and restarts; used by `definition`/picker selection. The hash input
  is versioned; changing it is a contract version change.
- `name`: symbol name, bounded 256 bytes, valid UTF-8, no control/NUL. For
  reference candidates it is the referenced identifier as written.
- `kind`: normalized lower-case token from the allowlist: `function`,
  `method`, `macro`, `type`, `struct`, `union`, `enum`, `class`, `interface`,
  `typedef`, `variable`, `constant`, `field`, `property`, `member`,
  `parameter`, `module`, `package`, `namespace`, `label`, `unknown`.
  Provider-specific kind aliases map deterministically (`func`/`fn`/`def`
  -> `function`, `var` -> `variable`, `const` -> `constant`, other provider
  aliases map deterministically into the allowlist); unknown raw kinds map to
  `unknown` and may include bounded safe `native_kind` (max 64 bytes).
- `role`: `"definition"|"declaration"|"reference"`. Definition queries return
  definition/declaration roles (a `declaration` is a prototype/header
  declaration/forward declaration; a `definition` is the implementation/
  initializer). Reference queries return `"reference"` (plus declaration/
  definition when `include_declaration:true`). If a provider cannot
  distinguish, it reports `"definition"` only when the occurrence has an
  implementation/initializer/body; a bare prototype is `"declaration"`.
- `scope`: safe qualified container/namespace/class/package name or empty
  string, max 256 bytes, no control/NUL; `scope_kind` is the same normalized
  kind allowlist for the container or empty. Providers never put file
  contents/comments/literals here.
- `root_id`: `"root-0"` for the context work root; other configured roots are
  `"root-1"`, `"root-2"`, ... in ascending canonical absolute path order per
  context (§4). Opaque/safe, never an absolute path.
- `root_path`: root's safe work-root-relative alias: `"."` for `root-0`,
  otherwise POSIX relative path from the work root such as `"../gvm-libs"`
  (may contain leading `../` only; never absolute/drive/control). This is the
  stable root alias in v1 (no separate user-configurable alias field is added
  to profile config).
- `path`: for indexed candidates under active roots, the candidate file's
  safe work-root-relative POSIX path per §4, e.g. `"src/foo.c"` for the work
  root or `"../gvm-libs/src/foo.c"` for a dependency root. This relative path
  is used for active-root candidates in responses, views, restore, and safe
  logs. Live path attempts outside active roots (absolute/`..`/symlink) follow
  §4.2/075 with normal OS semantics and may return the attempted path; syntax-
  invalid paths (drive-like/control/NUL) are rejected before candidate
  creation.
- `root_rel_path`: the same file relative to its owning root (`"src/foo.c"`),
  safe, no leading `..`; supplied for provider/omnisearch use and never used
  as the open/path key.
- `line`: 1-based line number; `col`: 1-based UTF-8 rune column of the first
  rune of the symbol name at the target line (matching existing
  `goto-definition`/`open-file` line/col convention). `end_line`/`end_col`
  optional 1-based range end when a provider has it; if present it must be
  consistent (`end_line >= line`, same-line `end_col >= col`).
- `provider`: `"lsp"|"index"|"tags"|"fallback"`; `provider_detail` optional
  safe detail (`"lsp:<server-id>"` where server id is profile-configured safe
  id, `"index:c"`/`"index:go"`/`"index:js"`/`"index:python"`,
  `"tags:TAGS.mjs"`/`"tags:tags"`/`"tags:TAGS"`, `"fallback:text"`).
- `confidence`: number in `[0.01, 1.00]` rounded to two decimal places
  (computed in integer hundredths per §3). Higher is stronger; used as a
  deterministic tie component, not a substitute for rank.
- `rank`: 1-based integer position in the returned `candidates` array
  (`1..candidate_count`), contiguous, ascending; sorted by §3.5. `rank` is
  recalculated after merge/dedupe/limit; it never has gaps.
- `buffer`: bool, default `false`; `true` when the candidate/occurrence came
  from an open editable buffer overlay (including unsaved edits) rather than
  only disk. The `path` still names the buffer's file path; an unnamed
  scratch buffer cannot produce cross-root path candidates and returns
  `no_result` with the buffer/index provider recorded `skipped/buffer_unnamed`
  if symbol queries are attempted.
- `also_from` (optional array of provider-id strings from
  `"lsp"|"index"|"tags"|"fallback"`, sorted in tier order): present only on a
  merged `workspace-symbol` candidate that deduped identical tuples from more
  than one provider tier; lists the non-kept provider ids (bounded, no
  paths/secrets), while `provider`/`provider_detail` remain the kept
  highest-priority provider (§3.4).
- `native_kind` (optional, bounded safe raw kind alias per above). `signature`
  is **not part of v1**: candidate objects never emit a `signature` field
  (v1 omits signatures entirely to avoid content/comment/string-literal leaks;
  no signature, body, comments, doc strings, source lines, literals, or file
  contents are included in candidates). 066-070 must not add `signature`;
  adding it later is a contract version change.

### 2.2 Column accuracy rules

Candidate columns must target the symbol name, not merely the first substring
match:

1. If a provider supplies an explicit valid 1-based `col` (LSP range start,
   index token range, `TAGS.mjs` optional `col` field, or classic extension
   field when present), use it (clamped/validated to the target line; invalid
   col is ignored for rule 2 rather than failing the candidate).
2. Else if the provider has scope/kind/line (`TAGS.mjs` `scope`/`scopeKind`/
   `kind`/`_type`, classic tags line/pattern plus index parse), resolve the
   target line using explicit `line` when present and valid, else the
   literal-first tag pattern match with regex fallback exactly as current
   `goto-definition` does (pattern must match; no match/target unavailable is
   `tag_not_found` for tags). On the target line, choose the declaration/
   definition occurrence using parsed/scope-aware information:
   - if `scope` is present, prefer an occurrence whose containing scope token
     matches `scope` on that line or whose qualified name ends with
     `.scope`/`::scope`;
   - prefer the occurrence adjacent to the kind's declaration keyword/pattern
     (e.g. C `#define NAME`, `struct NAME`, function return-type/name
     position; Go `func`/`type`/`var`/`const`; JS `function`/`class`;
     Python `def`/`class`) and not inside a comment/string when the provider
     parses or masks comments/strings;
   - otherwise choose the first word-boundary occurrence of `name` (boundary
     bytes are `[A-Za-z0-9_]`; `.`/`-` are separators for this check) in the
     token stream excluding comments/strings where feasible, falling back to
     the existing boundary/first-substring fallback only if no token match
     exists.
3. If no parser/scope info is available (classic tags or fallback), use the
   boundary-aware scan on the resolved line (existing `tagNameColumn`
   behavior) and skip comments/strings where the fallback scanner masks them;
   never simply `strings.Index(line, name)` when that match is a substring of
   a larger identifier or inside a comment/token when a later boundary match
   exists. For a simple legacy line where the name begins the line and there
   is one boundary occurrence, the result equals the current legacy column
   (preserving existing `goto_test.go` expectations).
4. Columns are UTF-8 rune counts starting at 1, matching `pointLineCol`/
   `tagNameColumn`; byte offsets are converted only from the parsed token.
5. Target lines resolved by pattern/line are read with the existing bounded
   size rules (4 MiB source cap) and the todo 075 path policy: absolute paths,
   `..`, outside-root and symlink targets are attempted with normal OS
   semantics; an invalid syntax/control/drive-like target is
   `tag_path_escapes`, missing/unreadable/too-large/non-regular targets are
   `tag_unreadable`/`tag_not_found`, and failures never leak content.

### 2.3 Ranking, ambiguity, and no silent first match

- All query ops return `candidates[]` sorted by §3.5. `definition`/`goto-
  definition` never silently open the first candidate when more than one
  distinct candidate exists; they return the ranked list (`status:
  "ambiguous"` for open-aware calls) so the host/agent can choose.
- `limit` truncates the returned candidate list after deterministic sorting;
  `truncated:true` and `candidate_count == limit` when more existed. Sorting
  and dedupe happen before truncation so truncation is deterministic.
- A single candidate (or several candidates collapsing to the same
  `root_id,path,line,col,name` per §3.4) is unambiguous; `goto-definition`
  and `definition` `open:true` open it directly, preserving legacy behavior.

### 2.4 Host picker, commands, keys, and activation contract

Todo 066/068 implement this host contract over the additive service fields;
the existing `A-g d` (`goto definition`) key/command remains unchanged.

- **Commands and keys** (global host window, registered in the command table,
  command palette, and describe-key; no collision with existing `A-g e/h/d/l`
  or Dir/list bindings):
  - `goto definition` / `A-g d`: existing command/key; now consumes
    candidates. Exactly one candidate opens directly (legacy behavior, no
    picker). Multiple candidates open the picker overlay.
  - `workspace symbols` (unbound by default; command/`A-x`/profile/script):
    opens a bounded workspace-symbol query prompt/overlay (query typed per
    keystroke, coalesced/cancellable, async). It is not a default `A-g s`
    binding (owner direction 2026-12-24: keep the `A-g` namespace free for
    owner init bindings; existing core `A-g d`/`A-g e`/`A-g h`/`A-g l` stay).
    An unbound `A-g s` sequence shrugs with no symbol UI; an owner
    profile/init binding for `A-g s` wins and dispatches normally.
  - `find references` (unbound by default; command/`A-x`/profile/script): runs
    a bounded references query for the symbol at point (or the selected/prompted
    symbol) and opens the bounded results list overlay. It is not a default
    `A-g r` binding; an unbound `A-g r` sequence shrugs with no symbol UI and
    an owner profile/init binding for `A-g r` wins and dispatches normally.
- **Picker/list rows**: bounded overlay showing at most 12 visible rows
  (scrollable in the bounded candidate/list layout), each row displays
  `name`, `kind`, `role` (`def`/`decl`/`ref`), `scope` (if non-empty),
  `root_path`-qualified safe path (`path`), `line`, and `provider`; columns
  truncate at rune boundaries with the existing host truncation/ellipsis
  convention; no absolute path, source line, or secret is displayed. Rows are
  in `rank` order; initial selection is rank 1.
- **Picker activation/cancel**: `Up`/`Down` (and `PgUp`/`PgDn`/`Home`/`End`
  consistent with existing lists), `Enter` activates the selected candidate
  via `definition` `open:true,candidate_id` (or host `open-file` with the
  candidate's safe `path`/`line`/`col`), opening in the current focused pane
  as existing `A-g d`; `Esc`/`C-g` cancels the picker with no open and no
  service `seq` bump; mouse click selects, double-click/Enter activates;
  keyboard and pointer share the same row index. Picker close/cancel never
  leaves a stale overlay; typing while the query is running filters/reissues
  the query (debounced/coalesced; older query cancelled or ignored by
  `content_revision`/`query_id`).
- **Single candidate**: direct open, no transient picker (existing UX).
- **Ambiguous result from `goto-definition`**: host sees `status:"ambiguous",
  opened:false,candidates[]` and shows the picker; it does not synthesize a
  failure/yell. Timeout/cancel/stale shows a bounded no-op message (for
  example `goto definition: timed out` / `goto definition: cancelled`) and
  never opens or partially jumps on timed-out/cancelled/stale results.
- **Jump history/cross-root**: opening a target in another root uses the same
  view/history/split semantics as existing `open-file`; history back returns
  to the origin view/pane. Opening a dependency-root path follows §4
  path-policy/save/restore rules; views/titles show the safe active-root
  `path` (e.g. `../gvm-libs/src/foo.c`) or, for outside-root attempts, the
  attempted path from todo 075.
- **Workspace symbols / find references**: workspace-symbol prompt supports
  editing the filter text, async coalesced refresh, bounded rows with
  kind/scope/root-relative path/line/provider; Enter jumps, Esc cancels,
  stale/cancel/timeout no-op with safe message. Find references uses a
  bounded results list (not an editable buffer) with the same selection/
  activation/cancel semantics; list result activation opens the target and
  updates history.
- **Headless script hooks** (for deterministic tests in 066/068/070): host
  `--script` / test-script steps can execute `goto definition`, `workspace
  symbols`, `find references`, select picker/list row by 1-based index or
  `candidate_id`, move up/down, activate (`Enter`), cancel (`Esc`/`C-g`), and
  capture bounded host log lines (`host_goto`, `host_picker*`,
  `host_workspace_symbol*`, `host_references*`) plus PPM/frame assertions.
  Scripts never need to read absolute paths or service internals.

---

## 3. Layered resolver and provider contract

### 3.1 Provider order and tier selection

Tiers are evaluated in the fixed order:

1. **LSP** (`lsp`, tier 0): configured host-authorized language server
   (§7); precise definitions/references/workspace symbols for its language.
2. **Live syntactic index** (`index`, tier 1): per-context pure-Go index of
   active roots/open buffers (§5/§6); definitions, declarations, references,
   scopes, imports/includes.
3. **TAGS/tags import** (`tags`, tier 2): cached parsed `TAGS.mjs`, classic
   `tags`, `TAGS` from each active root, preserving Trich fields/pattern rules.
4. **Bounded textual/heuristic fallback** (`fallback`, tier 3): bounded
   workspace-search-style identifier scan/heuristic over eligible files in
   active roots, low confidence.

Tier selection by op:

- `symbol-at-point` / `definition`: evaluate tiers in descending order.
  A tier that is ineligible/unavailable/denied/unsupported/timed_out/failed
  or yields zero candidates is skipped with its `providers[]` state/reason;
  the **first tier that yields at least one valid candidate** supplies the
  candidate set and lower tiers are recorded `skipped/higher_tier` (lower-tier
  work is not started). An explicit tier list is not configurable in v1; the
  fixed order above is normative (069/070 may add enable/disable options that
  preserve this relative order and default behavior).
- `references`: LSP if supported, otherwise index; if neither yields
  references, the bounded fallback scan runs (tags contributes no references
  and is reported `skipped/unsupported`). Same first-productive-tier rule.
- `workspace-symbol`: merge candidates from **all enabled, eligible tiers**
  (LSP when authorized/configured, index, tags, fallback subject to its
  minimum query length) because no single lower tier is complete across
  languages/roots; merge/dedupe/rank by §3.4/§3.5 with provider tier as the
  primary ordering key. Timeout/failure in one tier never suppresses
  candidates from other tiers; `status:"partial"` if any eligible tier
  failed/timed out and candidates exist.
- **Provider options (todo 069/070):** tier enable/disable via profile option
  `symbols.providers` (or alias `symbols.order`) preserves the fixed relative
  order `lsp > index > tags > fallback`; omit a tier to disable it (default
  enables all four; invalid entries are ignored, and an unusable list falls
  back to the all-enabled default). Delete/reset the option (`trich-profile
  opt delete`) to restore defaults. `symbols.lsp` config is opt-in per §7.
- **Cache option (todo 070):** `symbols.cache.enabled` (bool, default true;
  object form `symbols.cache: {"enabled": false}` also accepted, flat form
  wins) disables persistent cache read/write; the index remains in memory
  only and never creates the cache directory. Cache lifecycle remains lazy;
  cleanup (`cache_removed`/prune) never logs paths/values.
- `symbol-at-point` returns the definition candidates from the same selection
  plus the occurrence classification.

Lower-tier fallback must never mask a user-visible failure: provider errors
are status metadata, not request errors. A cancelled query does not fall
through. A whole-query timeout returns partial results as §1.3.

### 3.2 Provider capability/fallback conditions

Each provider reports `available`, `language_supported`, and query support
(`definition`, `references`, `workspace_symbol`). Fallback conditions are
normative:

| Condition | Provider state/reason | Resolver behavior |
| --- | --- | --- |
| No LSP configured/server for language | `lsp: unavailable/not_configured` or `unsupported/language` | continue to index |
| Connection not host-authorized for LSP | `lsp: denied/not_host_authorized` | **never spawn**; continue to index |
| LSP disabled by option/default | `lsp: unavailable/disabled` | continue to index |
| LSP initialize/request timeout | `lsp: timed_out/provider_timeout` | kill/cancel request; continue lower tiers within remaining deadline |
| LSP crash/disconnect/error/empty | `lsp: failed/provider_error` or `empty/no_result` | mark unhealthy/backoff; continue lower tiers |
| LSP language/capability unsupported | `lsp: unsupported/language` | continue to index |
| Index disabled/not built/missing/unsupported language | `index: unavailable/disabled`, `unavailable/no_index`, or `unsupported/language` | continue to tags |
| Index timeout/cancel | `index: timed_out/index_timeout` or `cancelled/query_cancelled` | timeout may continue lower tiers if deadline remains; cancel returns cancelled |
| No tags file in any root / malformed tags | `tags: unavailable/no_tags` or `failed/invalid_tags` | continue to fallback for definition/workspace-symbol; references skip tags |
| Tags no match | `tags: empty/no_result` | continue to fallback |
| Fallback disabled/language unsupported/query too short | `fallback: unavailable/disabled`, `unsupported/language`, or `skipped/query_too_short` | return `no_result` (or `partial` if another tier failed in merged `workspace-symbol`) |
| Any provider error with other candidates from workspace merge | `providers[]` state | `status:"partial"` (candidates still valid) |

Fallback scan rules: uses the same regular-file/no-symlink/skip rules and
caps as `workspace-search` (max 10,000 files, 64 MiB scanned, 1 MiB per file,
skip `.git` and binary/NUL/large files, directory symlinks never followed),
bounded by the query deadline/cancel, ordered by root then lexical path.
Skipping directory symlinks is bulk search/index-scope hygiene, not a live
path-access rejection; direct path attempts follow §4.2/075. Definition/
symbol-at-point fallback checks the current file/imported files first
(including a query `path` outside active roots when attempted per §4.2/075),
then active roots; references/workspace-symbol uses identifier boundary
matching (`name`) and requires `query` length ≥2 for `workspace-symbol`
fallback (shorter queries are `skipped/query_too_short`).
Fallback candidates have `provider:"fallback"`, `provider_detail:
"fallback:text"`, base confidence 0.30 (§3.5), and never claim
declaration/definition precision beyond heuristic role inference.

### 3.3 Provider interface (Go-internal, provider-neutral)

Providers implement a shared internal interface (names illustrative but
semantics normative for 066-069):

```go
type SymbolProvider interface {
    ID() string        // "lsp"|"index"|"tags"|"fallback"
    Tier() int         // 0..3
    Status(ctx QueryCtx, q SymbolQuery) ProviderStatus
    Definition(ctx QueryCtx, q SymbolQuery) ([]Candidate, error)
    References(ctx QueryCtx, q SymbolQuery) ([]Candidate, error)
    WorkspaceSymbols(ctx QueryCtx, q SymbolQuery) ([]Candidate, error)
}
```

`QueryCtx` carries cancellation, a monotonic deadline, the accept-time
snapshot (buffer text/point/path/content_revision, active roots/root ids,
index generation), and bounded logging hooks; providers never touch the
serialized service loop, never write files (except §5 cache/LSP protocol),
and return candidates containing only the §2.1 fields. Tier results are
deterministic for identical snapshots/fixtures: no map-iteration order leaks
into sorting, timestamps are excluded from candidate identity/rank/confidence,
and `elapsed_ms` is excluded from deterministic trace comparisons.

### 3.4 Merge, dedupe, and provenance

- Within a tier (multiple roots/files/providers of the same family), collect
  all candidates, validate paths (§4), clamp/drop malformed entries, then
  dedupe.
- Candidate identity for dedupe: exact tuple
  `(name, role, root_id, path, line, col, kind)` where `role` and `kind`
  equality are exact after normalization; two occurrences at the same
  location/name/role are one candidate. If the same tuple appears from
  multiple providers within a merged `workspace-symbol` result, keep the
  candidate from the highest-priority provider tier (`lsp` > `index` >
  `tags` > `fallback`) and record additional provider ids in optional
  `also_from` (array sorted in tier order, bounded, no paths/secrets).
  Definition vs declaration at the same location are distinct roles (kept for
  definition queries; a `definition` candidate is preferred/ordered before a
  `declaration` at the same location when collapsing for open uniqueness per
  §1.5).
- Two declarations/definitions of the same name at different files/lines are
  distinct candidates and are never collapsed across roots or files.
  Duplicate/ambiguous names across roots remain visible.
- Provider provenance is always the kept candidate's `provider`/
  `provider_detail`; `providers[]` reports tier-level status/candidate
  counts.

### 3.5 Ranking and confidence (deterministic total order)

Compute a rank feature record for each candidate relative to the query
origin (origin file/root/scope/import graph). Sort with this exact
lexicographic key (all comparisons deterministic; style: lower/wins or
descending as noted):

1. **Provider tier** ascending (`lsp=0`, `index=1`, `tags=2`, `fallback=3`).
2. **Import/include match** descending: direct resolved import/include target
   (`2`), transitive import/include path (`1`), none (`0`). For definition/
   reference queries, resolution uses the origin file's imports/includes and
   package/build config across active roots (§4/§5). For workspace-symbol
   with no origin file, `0`.
3. **Same file** descending (`1` if candidate path == origin file path,
   else `0`).
4. **Scope match** descending: exact query/enclosing scope match (`2`),
   enclosing/prefix scope match (`1`), none/empty (`0`).
5. **Same root**: primary `1` if candidate `root_id == origin_root_id` else
   `0`, sorted descending; when equal, prefer work root (`root-0`) over other
   roots with secondary key `0` for root-0 and `1` for other roots, sorted
   ascending. When origin is a dependency-root buffer, that dependency root
   is the origin root and ranks above other roots for local/same-root results.
6. **Role** descending: for `definition`, `symbol-at-point`, and
   `workspace-symbol` queries, `definition` (`2`) > `declaration` (`1`) >
   `reference` (`0`). For `references` queries, `reference` has role rank `1`
   both with `include_declaration:false` (where every candidate is
   `reference`, so role does not reorder) and with
   `include_declaration:true`, where included `declaration`/`definition`
   candidates have role rank `0` so references sort before
   declarations/definitions at equal other keys.
7. **Kind match** descending (`1` if candidate kind matches syntactic
   context expected kind/call/type/macro heuristic, else `0`; uncertain
   context is `0`).
8. **Path proximity** descending: longer shared directory prefix between
   origin file and candidate path (depth of shared path segments, then
   shorter relative path length, then lexical `path` ascending, `root_id`
   ascending). For no origin: relative path depth from root (shallower
   first), lexical path, root_id.
9. **Confidence** descending (derived below).
10. **Name** byte-lexicographic ascending, then `path` ascending, `root_id`
    ascending, `line` ascending, `col` ascending, `id` ascending.

Confidence is computed in integer hundredths, clamped to `[1,100]`, reported
as `hundredths/100` with two decimals:

```
base = lsp:90, index:75, tags:55, fallback:30
boost = (direct import 8, transitive import 4)
      + (same file 6)
      + (exact scope 4, enclosing/prefix 2)
      + (same root 3)
      + (definition role 2)
      + (kind match 2)
confidence_hundredths = clamp(base + sum(boost), 1, 100)
```

No other boost/penalty is applied in v1; ties break by the remaining sort
keys, never by map order.

### 3.6 Deterministic fixtures and mock providers

- Provider unit tests register deterministic in-memory fixture providers for
  each tier/state (used/empty/unavailable/denied/unsupported/timed_out/
  failed/cancelled) and assert order/merge/dedupe/rank/confidence/fallback
  transitions without real servers/binaries.
- Fixture trees live under
  `logic-go/fixtures/symbols/` (gvmd+gvm-libs tree, small
  C/Go/JS/Python language trees, classic tags and `TAGS.mjs`, duplicate/scope
  cases, perf fixture generator) and mock LSP is a self-contained stdio
  JSON-RPC script under `fixtures/mock-lsp/` (Node, test-only; no runtime
  dependency of the service). Mock modes: `ok`, `empty`, `unsupported`,
  `hang`, `crash`, `deny` selected by fixture argument/env; `hang` is used
  for timeout/fallback tests and `crash` simulates process death/disconnect.
- Basic navigation with `logic-go` and **no** syntax archive, no LSP server,
  no node, no network, no cache, and no external binary must work for tags
  and fallback (and for the pure-Go index). Fixtures are deterministic:
  same tree/snapshot/query produces byte-identical normalized candidate JSON
  (excluding `elapsed_ms`) and same `query_id` sequence in a fresh context.

---

## 4. Multi-root workspace model

### 4.1 Active roots and root identity

- The context work root (service process current directory) is canonicalized with
  `resolveCanonicalAllowMissing` (existing `dir_place.go` rules) and is
  `root_id:"root-0"`, `root_path:"."`.
- Configured profile `roots` (from `ProfileConfig.Roots`, produced by
  `trich-init/v1` `root()` plus derived command/place roots) are reused
  directly as the additional workspace roots (default search/index scopes,
  not access allow-lists) for symbol indexing, tag loading, imports/includes,
  path representation, buffers, watchers, restore, and logs. No new parallel
  root list/schema is introduced in v1.
- Root validation (per profile/service startup and again before any index/tag
  load):
  - each configured root must be an absolute, cleaned path (existing
    `normalizeProfileConfigPath` rules), not `/`, max 4096 bytes, no
    NUL/control, no drive-like prefix, and must exist as a directory readable
    by the service;
  - a root whose path itself is a symlink (or any configured root component
    resolves through a symlink that escapes the validated root) is rejected
    per profile-config/symlink-root rules: it is not added to active roots,
    produces a safe warning/status (`root_rejected`/`dir_symlink` in config
    status only, never an absolute path in logs/errors), and does not abort
    the context or other roots;
  - roots are deduped by canonical path. A configured root equal to the work
    root is merged into `root-0`. If a configured root contains the work root
    (e.g. work root `~/fresh/main/gvmd`, configured root `~/fresh/main`), it
    remains an additional root and contributes files outside nested roots; a
    file belongs to the **deepest active root containing it** (same
    `dirRootBoundary` rule). If configured roots overlap/nest, the deepest
    root's boundary owns file access and the file is indexed once.
  - active roots are ordered `root-0` first, then additional roots sorted by
    canonical absolute path ascending, assigned `root-1..root-N`. `root_path`
    is computed with `filepath.Rel(workAbs, rootAbs)` and normalized to POSIX
    `/` (e.g. `../gvm-libs`, `../shared/gvm-libs`, `subroot`); `".."` only
    leading segments allowed; never absolute.
- Root identity is observable only as `root_id`/`root_path` (safe aliases);
  absolute root paths never appear in responses, views, restore, audit,
  errors, logs, or cache content. Persisted cache uses a hashed root key
  (§5.3), not the raw path.

### 4.2 Path representation and access policy (todo 075; implemented by 037/066)

Symbol candidates, cache entries, and persisted restore state use
work-root-relative safe paths for files under active roots per §2.1:

- Grammar: non-empty UTF-8 string ≤4096 bytes, no NUL/control bytes, no
  leading `/`, no drive-like `X:` prefix, POSIX `/`; normalized segments;
  leading `..` segments are allowed when profile roots are active and the
  normalized path resolves inside an active root; no `..` after a normal
  segment (same `dirRelPathSegmentsValid` rule); `.` only for the work root
  itself.
- Active roots (the launch cwd plus configured profile roots) are default
  search/index/index-root scopes and bases for relative candidate paths, not
  security allow-lists (todo 075 supersedes earlier workspace-confinement
  wording; 037/066 implement the attempt policy below). Live file/Dir access
  follows the todo 075 path policy:
  `open`/`open-file`/`save`/`save-as`/`revert-buffer`, tag targets, and other
  file/Dir operations attempt absolute paths, `..`, symlink components/roots,
  and targets outside active roots with normal OS semantics; OS permissions,
  filesystem mounts, and container mount selection (D25) decide success or
  structured failure. Invalid syntax (empty/NUL/control/drive-like) is
  rejected with `invalid_path`/`tag_path_escapes`; missing/unreadable/
  non-regular targets surface `tag_unreadable`/`tag_not_found`/`event_failed`
  and are never partially opened or written.
- Configured profile-root validation (§4.1) still normalizes/rejects invalid
  root config entries (including symlinked roots as config inputs); this is
  configuration validation, not a confinement rejection of live path
  attempts, which may follow symlinks and resolve outside active roots.
- Responses/views/titles/errors/logs use `path` (e.g.
  `../gvm-libs/src/foo.c` or `src/foo.c`) or `root_path` plus
  `root_rel_path` for active-root targets. Outside-root tag/file attempts
  return the attempted path (including absolute when given) with bounded
  error metadata and no content/secret leakage. Restore files persist only
  canonical relative paths and never persist profile root config values/
  absolute paths; restore loading revalidates each path against the currently
  active profile roots using the restore-format rules (separate from live
  path access) and rejects/drops escaped or no-longer-active-root paths with
  the existing structured restore failure behavior (never silently maps to a
  different absolute root).
- **Edit/save/restore across dependency roots:** when profile roots are active,
  `open`, `open-file`, `save`, `save-as`, `revert-buffer`, `close-buffer`,
  `dir` file operations, file baselines/watchers, and restore paths accept
  work-root-relative paths (including leading `..` segments that resolve
  inside an active configured root), while absolute/outside-root/symlink paths
  are attempted per the todo 075 OS path policy. A dependency-root buffer has
  the same edit/save/conflict/baseline/dirty/undo/restore behavior as a
  work-root buffer; buffer identity and watcher/file baselines are keyed by
  owning-root identity plus `root_rel_path` (not merely the relative string),
  so two roots with the same `root_rel_path` never alias. Atomics/
  no-overwrite/conflict/symlink-swap guards remain; no app-level root-escape
  rejection is applied, symlinked profile-root config entries follow §4.1
  validation, and `restore-save` persists canonical relative paths for
  in-root buffers (no profile config/root abs paths).

### 4.3 Root precedence, imports/includes, and duplicate names across roots

- Root precedence for local/same-root ranking: origin file's root first
  (`same-root/local`), then work root `root-0` as the local workspace root,
  then other dependency roots in `root_id` order. For a buffer in a
  dependency root, that dependency root is the origin/local root, enabling
  gvm-libs -> gvmd jumps.
- Import/include resolution runs across all active roots:
  - C: `#include "x"` resolves relative to the including file's directory
    first, then the including file's root `include/` and root directory, then
    `include/` and root directories of other active roots (origin root, then
    work root, then remaining roots in `root_id` order); `#include <x>`
    searches root `include/`/root directories in that order. If a bounded
    `compile_commands.json` in the origin root lists `-I` directories that
    resolve inside active roots, those include directories are consulted
    before the default root `include/` paths (v1 multi-root resolution scope;
    outside-root include search is not part of the index scope, not an app
    path-access denial). In the primary work-root `gvmd` fixture this resolves
    gvmd `#include <gvm/base/foo.h>` to
    `../gvm-libs/include/gvm/base/foo.h` and gvm-libs
    `#include <gvmd/callback.h>` to `include/gvmd/callback.h`; under the
    symmetric work-root `gvm-libs` fixture they resolve to
    `include/gvm/base/foo.h` and `../gvmd/include/gvmd/callback.h`
    respectively (§4.4 table).
  - Go: `go.mod` in a root gives module path; imports matching an active
    root's module path resolve to that root's package directory; relative
    testing imports resolve within the root. Go standard library is outside
    active roots and not indexed.
  - JS/TS: relative specifiers resolve from the importing file; package/root
    specifiers resolve to files/directories under an active root per
    `package.json` (`main`/`exports` if present) or root directory
    conventions; `node_modules` is skipped by index rules.
  - Python: module/package imports resolve relative to the importing file's
    root and package directories across active roots (`__init__.py`/module
    file); standard library/installed site-packages are out of scope.
  - Build/package config files read for resolution (`go.mod`, `package.json`,
    `pyproject.toml`, bounded `compile_commands.json -I`) are read bounded
    (≤1 MiB each), never executed, malformed config is ignored with safe
    provider status, and any config path outside active roots is ignored.
  - Editable open buffers shadow disk for import targets (an unsaved
    `foo.h` in a buffer resolves like the disk file with `buffer:true`).
- Tags discovery per active root: at the top level of each active root check
  `TAGS.mjs`, then `tags`, then `TAGS` (same order/precedence as current
  `findWorkspaceTagSource`); load the first existing regular file per root
  (bounded 8 MiB, normal OS symlink semantics under todo 075). Multiple roots
  may each contribute a tag source; candidates are tagged with that root's
  `root_id`/`root_path` and in-root candidate paths are normalized to the
  work-root-relative safe path (§4.2). Tags paths are interpreted relative to
  their owning root first; a `..` path to another active root is rewritten to
  the safe work-root-relative path. Absolute, outside-root, and symlink tag
  paths are attempted with normal OS semantics rather than rejected by a
  root allow-list; only invalid syntax/control/drive-like paths return
  `tag_path_escapes`, and missing/unreadable targets return
  `tag_unreadable`/`tag_not_found`. No recursive tag discovery in v1.
- Duplicate names across roots:
  - Every occurrence in every active root remains a distinct candidate
    (never overwritten by map key or first-root wins).
  - Ranking (§3.5) prefers import/include-resolved files, same file/scope,
    same/origin root, definition vs declaration, kind, and proximity.
  - When ties remain or both roots contain plausible definitions, the result
    is multiple ranked candidates; host shows the picker and open-aware ops
    return `ambiguous` rather than silently picking an arbitrary first root.

### 4.4 Normalized gvmd + gvm-libs fixture scenario (normative)

Fixture tree: `logic-go/fixtures/symbols/gvmd-gvm-libs/` with:

```text
gvmd/                              (context launch cwd / root-0, root_path ".")
  TAGS.mjs                         (JSON-line tags, includes duplicate names from both roots)
  include/local_dup.h              (declaration: int dup_fn(int);)
  include/gvmd/callback.h          (declaration: void gvmd_callback(void);)
  src/local.c                      (definition: int dup_fn(int x) { ... })
  src/callback.c                   (definition: void gvmd_callback(void) { ... })
  src/main.c                       (#include <gvm/base/foo.h>; calls foo(), dup_fn())
gvm-libs/                          (configured profile root / root-1, root_path "../gvm-libs")
  TAGS.mjs                         (duplicate name/scope/kind/line/col entries)
  include/gvm/base/foo.h           (declaration: int foo(int);)
  src/foo.c                        (definition: int foo(int x) { ... })
  src/dup.c                        (definition: int dup_fn(int x) { ... } <= duplicate name in dependency root)
  src/callback.c                   (#include <gvmd/callback.h>; void use(void){ gvmd_callback(); })
```

A context launched in `.../gvmd` (process cwd) with profile config containing
`root()` for `.../gvm-libs` (and the equivalent variant where the configured
root is the parent `.../` containing both `gvmd` and `gvm-libs`), plus the
symmetric work-root variant launched in `.../gvm-libs` with configured root
`.../gvmd`, must (all candidate paths are safe work-root-relative paths per
§2.1/§4.2, never fixture-root-prefixed; items 1-2 examples use the work root
`gvmd` with configured root `.../gvm-libs` variant, and item 3's parent-root
note gives the root metadata differences for that variant):

1. On `foo` at the `foo()` call in fixture file `gvmd/src/main.c` (with work
   root `gvmd` and configured root `.../gvm-libs`: safe origin path
   `src/main.c`, `root_id:"root-0"`, `root_path:"."`): resolve candidates for
   `foo` including the declaration
   `../gvm-libs/include/gvm/base/foo.h` and definition
   `../gvm-libs/src/foo.c`, both `root_id:"root-1"`,
   `root_path:"../gvm-libs"`; rank the definition above the declaration and
   open it at the definition line/col with safe path `../gvm-libs/src/foo.c`.
   With work root `gvm-libs`, the same candidates have safe paths
   `include/gvm/base/foo.h` and `src/foo.c`, both `root_id:"root-0"`,
   `root_path:"."`.
2. On `dup_fn` at fixture `gvmd/src/main.c`: with work root `gvmd` and
   configured root `.../gvm-libs`, return
   both `src/local.c` (origin root/local, import match; `root_id:"root-0"`,
   `root_path:"."`) and `../gvm-libs/src/dup.c` (`root_id:"root-1"`,
   `root_path:"../gvm-libs"`) as separate ranked candidates; local gvmd
   definition ranks first; the second is visible for the picker; no silent
   collapse across roots. With work root `gvm-libs` and configured root
   `.../gvmd`, the same candidates have safe paths `../gvmd/src/local.c`
   (`root_id:"root-1"`, `root_path:"../gvmd"`) and `src/dup.c`
   (`root_id:"root-0"`, `root_path:"."`), with origin-root/local `src/dup.c`
   ranking first.
3. On `gvmd_callback` at the call in fixture file `gvm-libs/src/callback.c`
   (which contains `#include <gvmd/callback.h>`), resolution and candidate
   metadata follow the work-root variant table (include resolution per §4.3;
   safe paths per §2.1/§4.2; root ids/aliases per §4.1):

   | Work root (launch cwd) | Origin file (`root_id` / `root_path` / `path`) | Include `<gvmd/callback.h>` resolves to (`root_id` / `root_path` / `path`) | Definition candidate (`root_id` / `root_path` / `path` / `root_rel_path`) | Expected open/save/restore path |
   | --- | --- | --- | --- | --- |
   | `gvmd` (`root-0`, `.`) | `root-1` / `../gvm-libs` / `../gvm-libs/src/callback.c` | `root-0` / `.` / `include/gvmd/callback.h` | `root-0` / `.` / `src/callback.c` / `src/callback.c` | `src/callback.c` |
   | `gvm-libs` (`root-0`, `.`) | `root-0` / `.` / `src/callback.c` | `root-1` / `../gvmd` / `../gvmd/include/gvmd/callback.h` | `root-1` / `../gvmd` / `../gvmd/src/callback.c` / `src/callback.c` | `../gvmd/src/callback.c` |

   Both directions open/edit/save/restore using the exact safe path in the
   last column (or the origin's safe path when editing the originating
   dependency-root buffer), with no absolute path or wrong-work-root prefix;
   restore persists that canonical work-root-relative path and revalidates it
   against active roots on load per §4.2. In the parent-root variant
   (launched in `.../gvmd`, configured root `.../`, the directory containing both
   `gvmd` and `gvm-libs`), active roots are `root-0` (`gvmd`, `.`) and
   `root-1` (`..`, with `root_rel_path` including `gvm-libs/...`), but the
   `gvmd` work-root row's safe paths remain `../gvm-libs/src/callback.c` for
   the origin, `include/gvmd/callback.h` for the include, and `src/callback.c`
   for the definition/open/save/restore because gvmd files still belong to
   deepest root `root-0` and gvm-libs files belong to `root-1`.
4. Tags-only fallback (without index/LSP) returns the duplicate tag entries
   per root as ranked candidates, consumes `scope`/`scopeKind`/`kind`/
   `_type` and explicit `line`/`col` fields when present, and computes
   accurate columns for pattern/line-only entries; duplicate ambiguity opens
   the picker (not first-match).

---

## 5. Index/provider lifecycle, cache, and bounds

### 5.1 Lazy per-context lifecycle

- A context starts with no index, no parsed tag cache, no LSP process, and no
  cache read: `symbols` state is empty. Service startup, warm-pool creation,
  restore-save/load, and normal editing do not build an index, parse tags,
  read the symbol cache, start syntax helpers, or spawn LSP servers unless a
  symbol query that needs that tier is accepted (or LSP explicitly selected
  for an eligible query). This preserves D12 startup/warm/restore budgets and
  ensures zero symbol CPU/RSS when unused.
- On first accepted query that reaches the index tier (or first explicit
  workspace-symbol/references query with index enabled), create the
  per-context index lazily on a bounded worker. Tags are lazily parsed per
  active root on first tags-tier query and cached by file identity/stat/hash.
- State is per context, keyed by context id/root config generation; no
  cross-context sharing except the on-disk cache (content-addressed, safe
  paths only). Context shutdown/quit cancels/stops workers, closes watchers,
  flushes/closes cache, stops LSP process groups, and emits no orphan
  processes/threads.

### 5.2 Index content and incremental updates

- Indexed languages v1: C (priority gvmd/gvm-libs), Go, JavaScript/
  TypeScript (best-effort; TS grammar absent so identifier-aware lexer), and
  Python (§6). Other languages rely on tags/fallback.
- Per-file entry: `root_id`, safe `path`, `root_rel_path`, language, content
  SHA-256, size, mtime_ns, parse provider/version, plus symbols (name, kind,
  role definition/declaration, scope/container/scope_kind, line/col range),
  reference occurrences (name/line/col/scope/range), imports/includes/module
  specifiers, and file-local skip/truncation flags. No source text, comments,
  or string literals are retained in the index or persisted cache.
- Discovery/walk: active roots in `root_id` order, lexical path order within
  each root; skip `.git`, `node_modules`, `vendor`, `third_party`, `dist`,
  `build`, `target`, `.cache`, `.venv`, `venv`, `__pycache__`, symlinks
  (counted/skipped; never followed), non-regular entries, known binary
  extensions/NUL files, and files >4 MiB (`symbolsMaxFileBytes = 4 MiB`,
  same as existing source cap). Bounds: `max_files = 10000`,
  `max_symbols = 250000`, `max_scan_bytes = 64 MiB`,
  `max_index_memory_estimate = 64 MiB` (estimate 128 B per symbol/ref plus
  name/path/scope bytes). Truncation is deterministic in walk order;
  `index_truncated:true`/`limits` reported via provider status and
  workspace-symbol limits, never a crash.
- Updates:
  - **Buffer edit**: open editable buffer text is parsed/scheduled off-loop
    as edits change; unsaved text is an overlay shadowing disk immediately
    for queries (accept-time snapshot). Unsaved buffer changes that move a
    definition/reference are visible on the next query without saving;
    reverting to disk/close removes the overlay and restores disk symbols.
  - **Save/save-as/revert**: refresh that file's entry and baseline;
    save-as removes the old path entry and adds the new path entry;
    buffer dirty flag/baseline semantics unchanged.
  - **External watcher**: extend existing file watcher/page-attached watch
    scope (or an index-specific root watcher only while the index is active)
    to active roots; coalesce/debounce events (default 100 ms, bounded);
    create/modify reparse only that file; delete/rename remove/prune that
    path and its references/edges deterministically; rename is
    delete-old+create-new if the watcher reports both, or resolved by stat.
    Watcher scans are bounded and idle when no index is active; no
    background churn/build cost when symbols are unused.
  - Open modified buffers keep their overlay when the disk file changes
    externally until user reverts/closes (existing modified-on-disk semantics
    preserved); unmodified open buffers refresh from disk/watcher.
- Index generation `index_revision` starts at 0 and increments by 1 on each
  committed index mutation (build complete commit, incremental file update,
  overlay update, prune, cache load). Queries capture and report
  `index_revision`; response stale handling is per §1.2/1.3. Retrieval is
  scope/import-aware using the same ranking model in §3.5; duplicate names
  across roots remain distinct.

### 5.3 Persistent cache

- Location: per-user owner-only cache directory outside workspace, restore,
  and service state snapshots:
  `$XDG_CACHE_HOME/trich/symbols/` (fallback `$HOME/.cache/trich/symbols/`).
  Directory mode `0700`, files `0600`, SQLITE_OPEN_NOFOLLOW + inode/owner/mode
  revalidation, no symlink/hardlink following; the cache is one SQLite
  database per canonical root set with sidecar-free rollback journaling,
  shared across contexts/profiles/work-root aliases, written transactionally
  in place (bounded 1000 ms busy retry for concurrent contexts). File names
  are hashes (`<root-set-key>.db`) where the key = first 32 hex chars of
  SHA-256 over `"trich-symbol-cache-roots-v1\0" + schema + version +
  payload_version + provider_version + sorted hashed root keys` (no raw
  absolute path in filename/content). Legacy per-context
  (`trich-symbol-cache-context-v1`) databases are read once and migrated to
  the shared DB then safely removed. The symbol cache is an ephemeral
  rebuildable cache, so its SQLite open uses `synchronous=OFF` (not the
  durable session catalog's `synchronous=FULL`); crash-partial/corrupt cache
  files (plus safe sibling journals) are discarded and rebuilt cold without
  affecting navigation.
- Format: versioned SQLite (`meta(key,value)` rows `schema` =
  `"trich-symbol-cache"`, `version` = `2`, `provider_version` `"..."`; one
  `files` row per source path keyed by `(root_key, rel_path)` with compact
  columnar hot metadata `language`, `parser_version`, `content_sha256`,
  `root_path`, `path`, `size`, `mtime_ns`, `truncated` and a compact
  deterministic binary `payload` blob for symbols/references/imports/scopes).
  Warm load reads rows via a bulk SQLite prepared projection and decodes the
  compact payload without JSON overhead; unchanged warm-cache materialization
  does not rewrite the database, and dirty flushes upsert/delete only changed
  keys. Each entry includes `root_key` (16-hex SHA-256 of
  `"trich-symbol-root-v1\0"+canonical root abs path`, never raw path),
  `root_path`, safe `path`, `root_rel_path`, language, `size`, `mtime_ns`,
  `content_sha256` (hex), provider/parser version, and the symbol/reference/
  import records described in §5.2 (no source text/comments/literals/absolute
  paths/tokens/secrets). The cache contains no query/result history, no
  restore/state data, no profile options, and no environment values.
- Bounds/invalidation: max 16 MiB per root-set cache file and max 64 MiB
  total cache directory; entries beyond bounds are dropped deterministically
  (least-recently-used by mtime then lexical key) or the cache write is
  skipped with safe status. Cache key/version includes the top-level `schema`
  (`"trich-symbol-cache"`) and `version` (`2`) plus `provider_version` and
  per-language parser version.
  Any version/schema mismatch or corrupted/unparseable file discards the
  cache and rebuilds cold (never fails a query). Entries are validated
  against the active-root safe-path cache format/roots; unsafe/absolute/
  unknown-root cache entries are dropped (cache format validation, separate
  from live path access in §4.2). On stat mismatch (size/mtime) rehash content; if
  `content_sha256` matches update metadata without reparse (mtime-only
  change); if content hash changed reparse and replace. Invalidation on
  content hash, provider version, root-set/context key change, or watcher/
  save update; stale deleted/renamed entries are pruned. Cache is optional
  (config disable falls back to in-memory only) and failure to read/write is
  silent to navigation (cold fallback), with no query/secret/path in logs.
- Cache lifecycle: loaded lazily only when index tier initializes; flushed
  on shutdown/cleanup and at most on bounded dirty checkpoints; temporary
  files cleaned; never read during restore, never included in restore-save,
  and never containing secrets/absolute paths/query text. Todo 070 owns
  stale/prune diagnostics/options and bench numbers: `symbols.cache.enabled`
  (see §3.1) disables the cache entirely; corrupt/version-mismatched/
  oversized regular cache files are removed without following symlinks;
  stale temp files older than one hour and over-budget least-recently-used
  context files are removed deterministically before writing; deleted/
  renamed entries are pruned from the in-memory index and next cache write.
  `lifecycle status` exposes safe additive `symbol_index` counts/flags only
  (`active`, `revision`, `files`, `symbols`, `bytes_scanned`, `truncated`,
  `cache_enabled`, `cache_warm`, `cache_removed`, optional `skipped` reason
  counts) — never absolute paths, option values, query text, or source.

### 5.4 Memory/process/cleanup bounds

- Per-context index worker count default 2 (bounded, coalescing), tag parse
  workers bounded, query max 4 (§1.3); no unbounded goroutine accumulation.
- Index/tag/cache memory estimated and capped (64 MiB index estimate, tags
  parse up to 8 MiB source per root, cache per §5.3); large fixture tests
  assert caps/truncation/deterministic skip counters.
- Shutdown/quit/disconnect: cancel all query/index jobs, stop watchers, join
  workers within bounded wait, close/flush cache, kill LSP process groups
  (§7); release files/fds; verify no orphan processes/threads/temp files in
  acceptance.

---

## 6. Engine feasibility decision and language scope

Current facts: `syntax/` is a pinned C tree-sitter static library
with host-side C API/highlight bridge; `logic-go/` is Go stdlib
(`CGO_ENABLED=0`) with a host-only syntax archive linked into the C host, not
into logic-go. The live symbol index must preserve startup/warm/restore
budgets, host rebuild/build budgets, deterministic tests, no new mandatory
runtime dependency, and `CGO_ENABLED=0` unless explicitly approved.

Acceptable options for the live index:

1. **Pure-Go stdlib syntactic scanner/indexer (selected for 067 v1, no
   approval required):** implement tokenizer/lightweight declaration/scope/
   import extraction in `logic-go` for C, Go, JS/TS, Python (or a vendored
   deterministic pure-Go generated parser if it remains stdlib-only,
   offline, reproducible, and inside the same logic-go build keys). No cgo,
   no new process, no new binary/dependency; deterministic fixtures; build
   key rebuilds/startup unaffected except normal Go source changes. This is
   the normative v1 engine for 067.
2. **Bounded C helper linked via cgo using the pinned syntax archive
   (requires explicit lead/owner approval before changing `CGO_ENABLED`):**
   if option 1's language quality is insufficient, 067 may propose cgo
   linking with additive symbol-query C API in `syntax/`; approval is
   required before any `CGO_ENABLED` change/process-model change. If
   approved, it must preserve D12 startup/warm/restore/rebuild budgets and
   D22 syntax acceptance/SHA/build/size budgets, keep tests deterministic,
   and keep basic navigation working when the archive path is absent.
3. **Bounded C helper process reusing the pinned syntax archive (requires
   explicit lead/owner approval for the new process model):** only if
   approved after measuring; lazy-spawned only on index-tier use, no startup
   cost when unused, optional with automatic pure-Go/tags fallback when the
   helper is absent, bounded env/cwd/process-group/timeouts/cancel/RSS,
   helper binary built/cached by existing make/freshness rules, no new
   mandatory runtime dependency. Never replace the default path without
   explicit approval.

Changing `CGO_ENABLED`, adding a helper process, or linking/loading C syntax
code into logic-go is **not allowed** by 066-069 without explicit lead/owner
approval recorded in `DECISIONS.md`. Any additive symbol-query support added
to `syntax/` must keep pinned vendor files byte-identical, keep
`host_bridge`/syntax acceptance and SHA/build gates intact, and update
`NOTICE.md`/checks as required. Pure-Go option 1 keeps `CGO_ENABLED=0` and
does not touch `syntax/`.

Language scope for v1 index: priority **C** (gvmd/gvm-libs: functions,
macros, structs/unions/enums/typedefs, variables/fields, prototypes vs
definitions, `#include`), then **Go** (package/import/type/const/var/func/
method/receiver/scope), **JavaScript/TypeScript** (best-effort: functions/
classes/methods/vars/imports/exports/JSX-ish identifiers; no full TS
grammar), **Python** (defs/classes/assignments/imports/package scopes). All
other languages fall back to the tags provider and bounded textual/heuristic
fallback; basic navigation must work for them with tags alone.

---

## 7. LSP boundary (opt-in provider, 069)

- **Host-authorized only, configured/allowlisted servers:** LSP provider is
  disabled by default and spawns no process unless profile/service config
  explicitly enables/allowlists one or more servers for active roots/
  languages (e.g. `symbols.lsp.enabled=true` and `servers[]` with safe `id`,
  language(s), explicit command, args, allowlisted roots, bounded env
  allowlist/timeouts; profile option storage layers per 044/045). No implicit
  PATH discovery: command must be an explicit configured path/allowlist entry;
  relative/shell interpolation/command concatenation is rejected; args passed
  as separate argv entries, never via a shell. Unknown/unconfigured servers
  never spawn.
- **Default-deny for agent/container clients:** base symbol queries remain
  available to `edit`-role connections (agent clients) using lower tiers;
  the `lsp` tier is a separate server-side host-window capability
  (`symbol-lsp`/host credential established at hello/connection by the
  service, never derived from untrusted `source`/`actor`). Agent/container
  connections without host-window authorization get
  `providers[lsp]="denied/not_host_authorized"` and never cause a spawn or
  see LSP-derived candidates. `inject lsp` remains default-denied in the
  existing capability matrix; this provider is outbound service-side only.
  Hello capabilities may additively advertise `symbol-navigation` and, only
  when authorized/configured, `symbol-lsp`; existing `denied_capabilities`
  (`shell`,`lsp`,`clipboard`) semantics are unchanged.
- **Path/environment bounds:** spawned server cwd is an active root;
  environment is filtered of secret/token-like variables (same rules as
  shell/man safety) plus bounded per-server allowlisted env; `initialize`
  rootUri/workspaceFolders advertise the active roots as default search
  bases, not as an access allow-list. LSP target paths follow §4.2/075: paths
  outside active roots, absolute paths, `..`, and symlinks are attempted with
  normal OS semantics when opened/saved (no app-level confinement rejection);
  invalid syntax/control/drive-like paths are rejected/ignored, and no
  secrets/content are returned for failed attempts. Server config may
  reference configured roots; isolation still comes from OS permissions,
  container mounts, and the filtered environment. LSP output is bounded
  (result count/size/string lengths), parsed defensively, and mapped to §2.1
  candidates with provider `"lsp"` and safe relative paths for active-root
  entries (or the attempted path for outside-root targets).
- **Lifecycle/fallback:** lazy spawn on first eligible host-authorized query
  for matching language/root; one bounded process group per server; default
  initialize timeout 5000 ms (range 1..15000), request timeout 2000 ms (range
  1..10000, bounded by query deadline), idle stop 60000 ms (>=1000), max 4
  server processes per context, max 2 restarts/minute; textDocument
  didOpen/didChange carries unsaved buffer snapshots with content revision
  for overlay accuracy (bounded). Timeout/crash/disconnect/initialize failure
  cancels/kill process group, marks server unhealthy/backoff, returns
  provider `timed_out`/`failed`, and falls back to index/tags/fallback within
  the remaining query deadline; never hangs or fails the query. Service
  exit/quit gracefully `shutdown`/`exit` then kills the process group within
  bounded wait; no orphan processes, temp files, or sockets. Tests use the
  deterministic mock LSP (§3.6) and optional documented real-server smoke;
  diagnostics/logs never include env/token/argv/stderr/query text/absolute
  paths; frames/responses/audit expose safe relative paths/status for
  active-root targets and only §4.2/075-permitted attempted paths for
  outside-root attempts, never root config/env/argv/stderr/secret data.
- **Provider-neutral stability:** host/agent ops, candidate fields, provider
  statuses, and picker semantics do not change when 069 lands; LSP is just
  tier 0 in §3, and absence/denial/timeout produces the same response shapes
  with lower-tier candidates or `no_result` statuses.

---

## 8. Omnisearch handoff

No omnisearch UI is built in 065. A later omnisearch card consumes this
stable surface without reopening symbol ops/fixtures:

- **Query surface:** protocol op `workspace-symbol` (and agent-cli semantic
  wrapper in 068) with request `{"op":"workspace-symbol","query":<string>}`
  plus optional fields `kind` (string or array of strings), `root_id`
  (string), `scope` (string), `limit` (integer 1..200, default 50),
  `timeout_ms` (integer 1..30000, default 5000), `source` (string), and
  `actor` (string); optional `symbol-cancel` using `request_id`. Response is
  the common §1.4 envelope with `candidates[]` in §2.1 shape (sorted rank,
  bounded/truncated flags,
  providers[], `revision:null`, `index_revision`). Omnisearch calls this
  headlessly (no host window requirement) with `edit` role; results are
  read-only and never mutate `seq`/views/restore.
- **Internal provider API:** the §3.3 `SymbolProvider` interface plus the
  resolver's query result type are stable for Go consumers; a future
  omnisearch provider can call the resolver/index/tags providers directly
  with the same `QueryCtx`/candidate contract, or call `workspace-symbol` over
  the service. File/command/session providers remain separate; omnisearch
  merges their results with symbol candidates using the stable candidate
  identity/fields (`id`,`name`,`kind`,`path`,`line`,`col`,`provider`,
  `confidence`,`rank`) and must not require symbol-schema changes.
- **Fixture contract:** `fixtures/symbols/gvmd-gvm-libs/` plus deterministic
  expected snapshot `fixtures/symbols/gvmd-gvm-libs/expected-workspace-
  symbols.json` (normalized candidate JSON excluding `elapsed_ms`/query_id
  envelope) gives omnisearch a reproducible multi-root symbol fixture to
  combine with its existing files/commands/sessions fixtures. Query examples:
  `query:"gvmd_callback"` returns the cross-root candidate in
  `../gvmd/...` or local safe path depending on context work root;
  `query:"dup_fn"` returns both roots ranked; `query:"foo"` returns
  declaration/definition candidates with provider/provenance. No new
  `workspace-symbol` field or op is reserved for omnisearch beyond this
  contract; any future additive field is opt-in and backward compatible.
  **Todo 070 handoff:** the concrete integration contract (request/response
  fields, headless/agent-cli usage, internal Go provider seam, fixture
  snapshot verification, security boundary, non-goals) lives in
  [`OMNISEARCH-HANDOFF.md`](OMNISEARCH-HANDOFF.md); stage-58
  `symbol-index-check.mjs` compares the expected snapshot headlessly and
  `symbols-demo.mjs` proves the agent-cli wrapper.

---

## 9. Acceptance scenarios, checks, and performance gates

### 9.1 Deterministic fixtures and trace/check names

- New fixture/check artifacts: all fixture/check paths in this section that
  do not already exist on main are required deliverables created by 066-070,
  not references to existing files: the `logic-go/fixtures/symbols/`
  trees (including `gvmd-gvm-libs/` per §4.4, `languages/{c,go,js,py}/`,
  `classic-tags/`, and the `perf/` generator), `fixtures/mock-lsp/` (stdio
  mock server with ok/empty/unsupported/hang/crash/deny modes),
  `fixtures/symbols/gvmd-gvm-libs/expected-workspace-symbols.json` (§8),
  `fixtures/symbols-trace.jsonl`, `logic-go/symbols-check.mjs`, and
  `logic-go/symbols_*_test.go` are created/extended by 066-070 as their
  stages require. `logic-go/test.sh` already exists and gets the new
  layered-symbol stage wired to run `symbols-check.mjs` against the built Go
  binary; `agent-cli/semantic-demo.mjs` already exists and 068 extends it or
  adds `agent-cli/symbols-demo.mjs`.
- Service fixtures: `logic-go/fixtures/symbols/gvmd-gvm-libs/`
  (normative tree in §4.4, both work-root variants + `TAGS.mjs`/classic
  tags), `fixtures/symbols/languages/{c,go,js,py}/`, `fixtures/symbols/
  classic-tags/`, `fixtures/symbols/perf/` (generator for large deterministic
  fixtures), `fixtures/mock-lsp/` (stdio mock server with ok/empty/
  unsupported/hang/crash/deny modes), and `fixtures/symbols-trace.jsonl`
  (deterministic request/response/event trace for the service scenarios).
- Service check: `logic-go/symbols-check.mjs` (owned/extended by
  066-070; Go unit tests in `logic-go/symbols_*_test.go`), registered in
  `logic-go/test.sh` as the new layered-symbol stage and wired to run
  `symbols-check.mjs` against the built Go binary; deterministic comparison
  uses normalized candidate JSON (stable `id`/`rank`/`confidence`/sorted
  order; `elapsed_ms` excluded). Check step names (printed on success):
  `symbols-multiroot-gvmd-gvm-libs`, `symbols-ambiguous-picker`,
  `symbols-tags-stale-index`, `symbols-unsaved-buffer`,
  `symbols-references-workspace`, `symbols-lsp-fallback`,
  `symbols-security-role`, `symbols-legacy-goto`, `symbols-perf`,
  `symbols-cache-warm`; todo 067/070 `symbol-index-check.mjs` stage 58 adds
  `symbols-omnisearch-fixture` and `symbols-cache-disable-lifecycle`, and
  `symbol-lsp-check.mjs` stage 60 adds the LSP fallback/perf steps.
- Host checks: implemented as `host-wayland/tests/136-goto-picker.sh` (task
  066: `A-g d` single/ambiguous picker, selection/cancel, legacy log lines,
  safe paths, script steps), `host-wayland/tests/141-symbol-ux.sh` (task 068:
  `workspace symbols` and `find references` unbound default commands via
  A-x/script/profile, filter/select/jump/history, cross-root open/save/restore,
  role denial, no-secret/no-absolute-path assertions, PPM/frame checks), and
  `host-wayland/tests/164-symbol-polish.sh` (task 070: long name/path
  rune-boundary truncation, pointer/keyboard parity, in-flight searching and
  references timeout messages, light-theme/font-zoom overlays, clean headers,
  PPM and non-leak); all use headless Weston fixture service/profile config
  and pass twice through the host runner.
- Agent-cli checks/demos: extend `agent-cli/semantic-demo.mjs` or add
  `agent-cli/symbols-demo.mjs` (068) for symbol-at-point/definition/
  references/workspace-symbol/cancel structured responses and role/LSP
  denial; no absolute paths/secrets.

### 9.2 Required scenarios

1. **Multi-root gvmd+gvm-libs** (§4.4): gvmd <-> gvm-libs jumps in both
   directions; duplicate `dup_fn` candidates across roots; include/import
   resolution and tagging paths; open/edit/save/revert/restore across roots
   with safe relative paths; no absolute path in frames/logs/restore.
2. **Ambiguous candidates picker**: duplicate names produce multiple ranked
   candidates; `goto-definition` returns `ok:true,status:"ambiguous",
   opened:false` with no `seq`/open; `definition open:true` without
   `candidate_id` same; picker shows bounded rows with name/kind/scope/root-
   relative path/line/provider; Enter/click opens selected candidate (one
   `seq` bump, view/history correct), Esc/C-g cancels with no mutation;
   single candidate opens directly without picker.
3. **Stale TAGS -> live index update**: cached tag provider loaded; then live
   index/unsaved edit/save changes a definition/target; next query uses the
   fresh index/overlay (not stale tag line/col), `index_revision` advances,
   old cached parse invalidated; TAGS-only fallback still works when index
   disabled; file rewrite/delete/rename updates candidates and prunes old
   entries.
4. **Unsaved-buffer definition**: edit an open buffer without saving to move/
   add a definition/reference; `definition`/`references`/`symbol-at-point`
   see the unsaved location with `buffer:true` and correct `revision`;
   revert/close restores disk result; no file write on query.
5. **References and workspace-symbol**: bounded ranked references across
   roots with `include_declaration` behavior and caps/timeouts/cancel;
   workspace-symbol prefix/fuzzy/kind/root filters, limit/truncation,
   deterministic rank/confidence, provider merge/partial status, omnisearch
   expected snapshot match.
6. **LSP unavailable/timeout/crash/deny fallback**: unconfigured/disabled,
   agent-denied (no spawn), mock `empty`/`unsupported`/`hang`/`crash` all
   fall back to index/tags/fallback within deadline with provider statuses;
   no hang/orphan process; query timeout returns `timed_out` partial/empty
   without auto-open; cancel returns `cancelled` one response.
7. **Security/path/role/no-secret tests**: read-only denied all symbol ops
   (`capability_denied`, no job/seq); edit/command allowed; source/actor
   untrusted and echoed only; symlink profile-root config rejected (§4.1);
   absolute/`..`/symlink/outside-root tag/target attempts succeed where OS
   permits and return structured OS errors (not app confinement strings) when
   denied; drive/NUL/control syntax-invalid paths rejected; cache/restore
   format escapes rejected; no secret/content leak in logs/errors/audit/
   restore/frames/cache; query strings/symbol names/source tokens/decoy
   secrets/capability tokens never in logs/errors/audit/restore/frames/cache;
   LSP env/args/stderr/token non-leak; no query/secret content in service
   logs.
8. **Legacy compatibility**: existing `goto-definition` success fields
   exactly `ok/view/view_id/word/path/line/col/tag/point` for unambiguous
   tags; existing error codes `no_word`/`no_tags`/`missing_tag`/
   `tag_path_escapes`/`tag_unreadable`/`tag_not_found`/`not_editable`;
   failures no `seq` bump; `A-g d` host logs/paths unchanged for single-target
   tags; existing protocol/contracts/oracle fixtures byte-identical.
9. **Cache/lifecycle**: no symbol work/cache read/LSP spawn at startup/warm/
   restore when unused; lazy build; persisted cache round-trip warm load,
   version mismatch/corruption cold rebuild, owner-only 0600/0700, bounded
   size/prune, no absolute paths/secrets/restore data; shutdown cleans
   workers/cache/temp/LSP processes; watcher incremental updates.

### 9.3 Performance budgets and required measured numbers

Budgets are gates for the deterministic fixtures/checks (shared-host wall
timings allow 2x headroom on CPU-contended runs; report actual measured
numbers in 066/067/070 reports and bench artifacts, with provenance, no
absolute paths/tokens/query content):

| Metric | Budget / requirement |
| --- | --- |
| Startup/warm/restore with symbols unused | Zero index/tag/cache/LSP work; D12 budgets unchanged (cold ≤50 ms median/≤80 ms max, warm ≤15 ms median/≤25 ms max, restore first frame ≤100 ms), no regression beyond shared-host variance. |
| Serialized service loop | Symbol query accept/validation ≤5 ms; editor/state requests remain responsive while 4 symbol queries/index build/fallback/LSP run (no loop blockage; existing responsiveness gates). |
| Tag provider cold parse/load (066 fixture, up to 8 MiB tag file) | ≤500 ms off-loop; warm definition query p50 ≤10 ms, p95 ≤20 ms, max ≤100 ms; invalidation stat/hash on changed file ≤150 ms; no full re-read/parse per query. |
| Live index cold build (067 perf fixture: ≤1000 files/32 MiB source, generated deterministically) | ≤5 s wall, index estimate ≤64 MiB, peak RSS delta reported; warm in-memory definition query p50 ≤10 ms/p95 ≤50 ms/max ≤250 ms; references/workspace-symbol p50 ≤50 ms/p95 ≤250 ms/max ≤1000 ms (within default timeout; bounded caps). |
| Incremental updates | Single-file edit/save reparse p95 ≤50 ms; watcher batch update ≤100 ms for ≤10 files; index memory/RSS bounded under editing soak. |
| Persisted cache | Warm load of cold-build fixture ≤500 ms (vs cold build measured); cache file ≤16 MiB; corruption/version mismatch cold rebuild ≤cold budget. |
| Fallback/workspace-symbol caps | Timeout honored within request `timeout_ms` + bounded cleanup (≤100 ms overhead); 5th concurrent query rejects `event_failed` ≤5 ms; cancel response ≤100 ms and no stale completion. |
| LSP fallback | Unconfigured/denied spawn cost 0; timeout/crash fallback returns within query deadline + bounded kill (≤100 ms) and no orphan processes; idle/startup cost 0. |
| Memory/threads | No symbol work when unused; active index/tag/LSP memory within caps; shutdown/restart cycles restore thread/process counts and bounded RSS (no unbounded growth/orphans). |

Requirements for the implementing cards: 066 reports cold tag index load,
warm query latency, invalidation cost, and large-signature perf vs the
current per-request parse; 067 reports cold index build, warm cache/startup
load, definition/references/workspace-symbol p50/max, incremental update,
RSS/CPU idle and while editing; 069 reports LSP spawn/query/fallback/cleanup
numbers; 070 commits reproducible bench artifacts following existing bench
conventions and records measured numbers without absolute paths or secrets.
All performance/time measurements are excluded from deterministic trace
comparisons; deterministic traces compare only normalized semantic fields
(ids, names, kinds, roles, scopes, root ids/paths, safe paths, lines, cols,
providers/statuses, ranks/confidences, query_id sequence, seq/opened/view
metadata).
