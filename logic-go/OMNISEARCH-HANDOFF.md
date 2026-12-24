# Omnisearch handoff — stable symbol/workspace provider surface (todo 070)

Status: handoff contract for a future omnisearch queue (files/symbols/commands/
sessions). No omnisearch UI is built by todo 070. The normative symbol
contract remains [`SYMBOLS.md`](SYMBOLS.md) (§1, §2.1, §3, §8); this file turns
its omnisearch section into a concrete integration contract with exact
queries, fields, fixtures, and headless verification commands.

## Query surface (service protocol v1, headless)

A future omnisearch provider/queue can call `workspace-symbol` over the
existing service protocol (stdio or socket) with `edit` role. No host window,
host token, LSP server, or UI is required. `read-only` is denied every symbol
op. The call is a pure query: it never bumps `seq`, mutates views/buffers/
layout/restore, writes files, or publishes subscriber events.

Request:

```json
{
  "v": 1,
  "id": "omni-1",
  "op": "workspace-symbol",
  "query": "gvmd_callback",
  "kind": ["function", "declaration"],
  "root_id": "root-1",
  "scope": "gvm",
  "limit": 50,
  "timeout_ms": 5000,
  "source": "omnisearch",
  "actor": "queue"
}
```

Only `query` is required (trimmed non-empty, max 128 bytes, never echoed in
responses/errors/logs). Optional fields: `kind` (string or array of normalized
kinds per `SYMBOLS.md` §2.1), `root_id` (one active root id), `scope` substring
filter, `limit` / `max_results` (1..200, default 50), `timeout_ms` (1..30000,
default 5000), `source` / `actor` (untrusted audit metadata). Position/buffer
fields (`view`/`line`/`col`/`path`/`symbol`/`content_revision`/`open`/
`open_in`/`orientation`/`candidate_id`) are rejected with `invalid_request`.
Cancellation uses the existing `symbol-cancel` op with `request_id` (or
`query_id`); the cancelled query still receives exactly one response with
`status:"cancelled"`.

Response envelope: normal v1 `{v:1,type:"response",id,ok,seq}` plus the common
`SYMBOLS.md` §1.4 fields: `op`, `query_id` (`symbol-N`), `status` (`ok`,
`no_result`, `partial`, `timed_out`, `cancelled`, `stale`), `candidates[]`,
`candidate_count`, `truncated`, `cancelled`, `timed_out`, `stale`,
`revision:null`, `index_revision`, `elapsed_ms`, `providers[]`, `limits`, and
optional `audit`. `providers[]` is always ordered `lsp`, `index`, `tags`,
`fallback` with safe `state`/`reason`/`candidates` counts and optional
`elapsed_ms` (never argv/env/stderr/paths/query text).

Candidate identity and merge fields are stable (`SYMBOLS.md` §2.1/§3.4/§3.5):
`id` (`cand-<16 hex>`), `name`, `kind`, `role`, `scope`, `scope_kind`,
`root_id`, `root_path`, `path`, `root_rel_path`, `line`, `col` (1-based line
and UTF-8 rune column), optional `end_line`/`end_col`, `provider`
(`lsp`/`index`/`tags`/`fallback`), optional `provider_detail`, `confidence`
(`0.01..1.00`), `rank` (1-based contiguous), `buffer`, and optional
`also_from` (sorted provider ids merged into a duplicate tuple). A future
omnisearch adapter can merge these with its own files/commands/sessions
results by preserving these fields and using `id` as the opaque symbol-item
identity; it must not require symbol-schema changes. Any later additive field
must be opt-in and backward compatible.

Provider order and option layers remain owned by the existing symbol
configuration (`symbols.providers`/`symbols.order`, `symbols.lsp` per
`PROTOCOL.md` / `SYMBOLS.md` §3/§7, `symbols.cache.enabled`); omnisearch must
not invent a parallel provider list or bypass host-authorized LSP default
deny. A headless client without host authorization sees
`providers[lsp]="denied/not_host_authorized"` when an LSP server is configured
and never causes a spawn; lower tiers (`index`/`tags`) still answer.

## Internal Go provider API

For an in-process omnisearch provider, the resolver contract in `SYMBOLS.md`
§3.3 is the stable seam:

- `SymbolProvider` interface: `ID() string` (`lsp`/`index`/`tags`/`fallback`),
  `Tier() int` (0..3), `Status`, `Definition`, `References`,
  `WorkspaceSymbols`.
- `symbolQueryCtx`: accept-time snapshot (`roots`, buffer text/point/path/
  content revision, index generation, deadline, cancellation/stop channels,
  bounded logging hooks) and `symbolQueryCtx.tierEnabled(id)` for configured
  tier enable/disable.
- Resolver result/candidate types (`symbolQueryResult`/`SymbolCandidate`):
  deterministic rank/confidence/identity, bounded/truncated status, provider
  provenance and lifecycle statuses. Query execution runs off the serialized
  service loop on bounded workers; no provider writes except the owner-only
  symbol cache/LSP protocol.

The provider-neutral implementation lives in `logic-go/symbols.go`,
`symbol_index*.go`, and `lsp_*.go`; all layers are pure Go stdlib
(`CGO_ENABLED=0`) and never require Node, network, syntax archive, or LSP for
basic navigation.

## Fixture contract (reproducible multi-root symbols)

Normative fixture: `logic-go/fixtures/symbols/gvmd-gvm-libs/` with
`gvmd/` (work root `root-0`, root_path `.`) and `gvm-libs/` (configured
profile root `root-1`, root_path `../gvm-libs`), including C headers/sources,
duplicate symbol names, `TAGS.mjs` fallback files, and the deterministic
expected snapshot:

`logic-go/fixtures/symbols/gvmd-gvm-libs/expected-workspace-symbols.json`
(schema `trich-symbol-workspace-fixture-v1`; normalized candidates excluding
`elapsed_ms` and query-id/envelope fields).

Expected normalized queries (work root `gvmd`, configured root
`../gvm-libs`):

| Query | Stable behavior |
| --- | --- |
| `"foo"` | ranked definition `../gvm-libs/src/foo.c` then declaration `../gvm-libs/include/gvm/base/foo.h` (provider `index`, `also_from:["tags"]`) |
| `"dup_fn"` | local `src/local.c` definition first, local declaration, cross-root `../gvm-libs/src/dup.c` definition, then non-deduplicated tag rows (never silently collapsed across roots) |
| `"gvmd_callback"` | root-0 definition `src/callback.c`, declaration `include/gvmd/callback.h`, then tag rows; cross-root include/import resolution exercised by `gvm-libs/src/callback.c` origin |

The fixture is deterministic for identical snapshots/roots/options:
normalized candidate JSON (ids/ranks/confidences/order/provenance) and
`query_id` sequence are byte-identical across fresh contexts; timing fields
(`elapsed_ms`) are excluded from comparisons. `logic-go/symbol-index-check.mjs`
(stage 58) runs headlessly against the fixture and compares the three
workspace-symbol queries to the expected snapshot (in addition to the full
definition/references/overlay/watcher/cache/security coverage).

Headless reproduction commands (no host/Wayland/UI):

```sh
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
node logic-go/symbol-index-check.mjs logic-go/.build/trich-service
node agent-cli/symbols-demo.mjs
```

Either command drives the real service against a temporary copy of the
fixture with profile roots and asserts structured JSON candidates,
provider/status/rank/confidence fields, no query/symbol/path/secret leak, and
clean exit. A future omnisearch queue can run the same service protocol
through `agent-cli/agent-cli.mjs` (`workspace-symbol` semantic command) or a
direct stdio/socket client.

## Security boundary and non-goals

- Active profile roots are default search/index bases, not security
  allow-lists; live path attempts follow todo 075 (OS/mounts decide). Symbol
  responses use safe work-root-relative paths (`../gvm-libs/...`) for
  active-root targets; outside-root attempts return attempted paths only with
  bounded error metadata and never content/secrets.
- LSP remains opt-in, server-allowlisted, and host-authorized; omnisearch must
  not expose LSP candidates/spawns to agent/container clients. `inject lsp` is
  still default-denied; `denied_capabilities` is unchanged.
- No raw query text, symbol name, source/comments/literals, environment, argv,
  stderr, cache paths, tokens/secrets, or option values appear in symbol
  logs/errors/audit/cache/restore; `symbol_index`/`symbol_lsp` lifecycle
  diagnostics are count-only.
- Non-goals for this handoff: omnisearch UI/UX, file/command/session provider
  implementation, unified ranking across non-symbol result types, and any
  symbol op/schema change beyond the existing additive contract.
