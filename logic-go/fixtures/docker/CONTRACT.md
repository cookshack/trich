# Docker service contract (todo 135) — host companion note for 136

`hello` with `"capabilities":["docker"]` on a host-window connection (stdio
edit/command, or socket with the runtime `host-token` as `hello.host_token`)
returns `docker_access`:

```json
{"granted":true,"actions":["list","details","cancel"],
 "stop":{"granted":false,"policy":"deferred","reason":"owner_approval_required"}}
```

`"docker"` is advertised in `capabilities` and added to
`negotiated_capabilities` only when requested and granted. Read-only/agent/
container connections get `granted:false`; ops are denied with structured
`capability_denied` (`no_mutation:true`, no `seq` bump).

Requests (`v:1`, unique envelope `id`, `op:"docker"`):

- list (default action): `{"op":"docker"}` or `{"action":"list"}`; optional
  `timeout_ms` 1..30000 (default 5000). No cached data; every call is live.
- details: `{"action":"details","container":"<id-or-ref>"}` (alias
  `container_id`; canonical `container`). Never use envelope `id` for the
  container! Strict ref: 1..64 chars `[A-Za-z0-9][A-Za-z0-9_.-]*`; anything
  else -> `invalid_container` before any runtime invocation. Optional
  `timeout_ms`.
- stop: `{"action":"stop","container":"<id-or-ref>"}` validates the ref then
  always returns deferred `capability_denied` (`capability:"docker-stop"`,
  `policy:"deferred"`, `reason:"owner_approval_required"`, `no_mutation:true`)
  until the owner/lead approves a destructive stop policy. No runtime process
  or container mutation occurs. The service argv builder contract for a future
  approved stop is exactly `["stop", "<validated-ref>"]`.
- cancel: `{"action":"cancel"}` cancels all own running requests, or target by
  `docker_id` or `request_id`; response
  `{ok:true,action:"cancel",cancelled,cancelled_count,docker_ids,no_mutation:true}`.
  The cancelled original request still settles once with
  `status:"cancelled"`, `cancelled:true`, empty `containers`/`container:null`.

Responses (all async off the serialized loop, bounded max 4 concurrent
requests; `seq` unchanged, `no_mutation:true`, `read_only:true`):

- list: `containers:[{id,name,image,image_short}]`, `count`,
  `runtime_kind:"docker"|"podman"`, `status:"ok"|"timed_out"|"cancelled"`,
  `timed_out`, `cancelled`, `truncated`, `output_truncated`, `rows_truncated`,
  `fields_truncated`, `output_bytes`, `output_limit:262144`, `rows_limit:256`,
  `timeout_ms`, `limits`. List order is runtime `ps` order.
- details: `container:{id,name,image,image_short,status,ports,created,command}`
  (or `null` with `count:0` on timeout/cancel), same metadata fields.
- Exact runtime argv (no shell, no user args/formats/filters):
  - list: `ps --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}'`
  - details: `ps --no-trunc --filter id=<ref> --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}\t{{.CreatedAt}}\t{{.Command}}'`
  - stop (future only): `stop <ref>`
- Runtime selection reuses `--opencode-runtime-kind auto|docker|podman`
  (default auto: docker then podman fallback; explicit never falls back).
  Child env is a non-secret allowlist (PATH/HOME/XDG plus Docker/Podman client
  connection vars); TRICH_*/token/secret/API-key vars are never passed.
- Runtime stderr is never returned/logged. Fields sanitize control chars and
  redact tokens/passwords/basic/bearer/URLs/absolute paths via
  `sanitizeContainerText`, and are bounded per column; stdout is capped at
  256 KiB and rows at 256.
- Errors: `invalid_request`, `invalid_container`, `not_found`,
  `capability_denied` (docker grant or deferred stop), `runtime_unavailable`,
  `docker_unavailable`, and `event_failed` on max concurrent requests. All
  errors are `no_mutation:true` with current `seq`; runtime nonzero exits do
  not echo stderr. `stop_failed` is reserved for a future approved stop path
  and is not reachable while stop is deferred.
- No view/restore/state creation: host 136 owns Docker Containers/Details
  buffers and logs; service returns data only and never persists container
  data. Samples: `logic-go/fixtures/docker/contract-samples.jsonl`.
