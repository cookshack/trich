# M7-T27 — Tree-sitter host bridge module (async window jobs, stale/revision, palette) in syntax lib

Status: done
Owner: agent

## Goal

Build the host-facing bridge inside `syntax/` so M7-T18 host-wayland
wiring stays focused on render/event-loop integration (and can wait for the
companion host-feedback branch to free `wayland-host.c`). The bridge wraps
`trich_syntax` into an async, bounded, revision/window-aware syntax service
host renderer can poll, with deterministic fallback to M7-T13 lexical/plain.

## File ownership

Edit only `syntax/**` and append Evidence to this card. Do NOT edit
host-wayland/logic-go/bin/m5/syntax-pilot/root docs/LEDGER/STATUS/PROTOCOL/
DECISIONS. Never push. M7-T26 production library is merged on main.

## Requirements

- Add `syntax/host_bridge.{h,c}` (name may be `host_syntax` if
  cleaner) + build integration in `syntax/Makefile` into
  `libtrich_syntax.a` (or separate `libtrich_host_syntax.a` documented; host must
  link cleanly with no shared tree-sitter lib).
- API design for host renderer (document exact invariants):
  - lifecycle/create/destroy (thread-safe separate instances; destroy cancels
    and joins worker with no leak); config: language allowlist (`go`,`json`,`c`
    only initial per D22), small-document sync/async threshold, window max
    lines/bytes/line bytes, parse/query timeout ms, queue/coalesce semantics.
  - request/update: host submits `{doc_key/view id, language or filename hint,
    content_revision, global_start_line, lines[]/text bytes, full_doc?}` for
    active window (or small full document); coalesce rapid updates to latest;
    stale revision results dropped deterministically; theme-independent.
  - async worker: never block first frame on large parse; parse/query on worker
    with timeout/cancel; result poll/take returns ready spans for exact
    doc_key+revision+global line range or pending/stale, plus error/degrade
    reason; spans map snippet/window byte offsets back to global line numbers
    and per-line byte ranges/classes matching `trich_syntax` dense normalized
    output; line-content/window boundary/truncated-line behavior documented;
    unsupported/oversize/timeout/error yields fallback state (host keeps M7-T13
    lexical/plain, no partial corrupt spans). 10MB window snippet must not
    parse full file; never parse large doc synchronously.
  - palette: expose 14-class Solarized dark/light RGB lookup (from
    palette/solarized_tokens.json or C table kept in sync/tested), including
    font style flag for italic comment if useful; host palettes map to these;
    diff classic treatment stays host/M7-T13 (not token palette).
  - status/introspection struct for host `host_syntax` log: engine=syntax|fallback/lexical,
    parser status/state/reason, spans, ms, cache hit/stale, revision/window.
- Tests/checks: extend/add `host_bridge_check.sh` (or Makefile target) run from
  `syntax_check.sh`: small full-doc Go/JSON/C valid/broken/random/invalid
  UTF-8/CRLF/long-line; windowed snippet spans with global start_line mapping;
  revision change/stale drop; rapid request coalescing; worker timeout/cancel;
  destroy during pending; concurrent two bridge instances; repeated cycles RSS
  stability; 1MB/10MB window timing/RSS no synchronous full parse; deterministic
  SHA256 repeats; palette JSON/C table parity + contrast check; existing
  M7-T26 `syntax_check.sh` still PASS.
- Update `syntax/README.md` with bridge API, host event-loop
  integration outline (poll/timeout, redraw, dirty/revision invalidation,
  windowed vs legacy text source, fallback to M7-T13 lexical, theme recolor
  from cached spans), metrics/limits.
- Keep `syntax-pilot/` untouched; no host-wayland edits (M7-T18 next).

## Acceptance

Clean build `make -C syntax clean && make -C syntax -j1`
PASS; `syntax/syntax_check.sh` + new bridge check PASS; report
branch+commits, commands/results, API summary, timings/RSS, files changed,
limitations. No host wiring; M7-T18 consumes this bridge after merge.

## Evidence

(appended by worker)

### Evidence (2026-12-20)

Branch `agent/trich-m7t27`; implementation commit `d701d9177` (`M7-T27: add
async host syntax bridge module, palette and checks`) + this Evidence append on
the same branch. Worktree:
`/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t27`.
No host-wayland/logic-go/bin/m5/syntax-pilot/root docs/LEDGER/STATUS/PROTOCOL/
DECISIONS edits; never pushed.

Files changed (all under `syntax/`):
- new `host_bridge.h`, `host_bridge.c` — host-facing async window/revision
  bridge + 14-class Solarized palette table.
- new `engine/trich_syntax_internal.h` — archive-private external-cancel helper.
- changed `engine/trich_syntax.c` — add internal external-cancel setter and call
  `ts_parser_reset` after an aborted/timed-out parse (tree-sitter otherwise
  resumes the cancelled parse on the next document; caught by rapid
  coalesce/cancel bridge tests).
- new `engine/host_bridge_test.c` — bridge unit tests, `--bench`, `--palette`,
  `--dump`.
- new `host_bridge_check.sh` — bridge unit/bench/palette/SHA check.
- changed `Makefile` — `host_bridge.o` in `libtrich_syntax.a` (6 objects) +
  `host_bridge_test`/`host-bridge-test`/`host-bridge-bench` targets.
- changed `syntax_check.sh` — archive count 6 + `host_bridge.o`, runs
  `host_bridge_check.sh`.
- changed `README.md` — bridge API/invariants, host event-loop outline,
  metrics/limits, build/test integration.

Commands/results (worktree root):
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C syntax clean &&
  make -C syntax -j1` — PASS, no warnings; `build/libtrich_syntax.a`
  objects: `tree-sitter.o go_parser.o json_parser.o c_parser.o trich_syntax.o
  host_bridge.o`.
- `./syntax/syntax_check.sh` — PASS (rc=0); all existing M7-T26
  vendor/SHA/parity (18 fixtures byte-identical)/engine self-test/bench checks
  PASS; host bridge check PASS; no shared tree-sitter link.
- `./syntax/host_bridge_check.sh` — PASS; unit tests PASS
  (full-doc Go/JSON/C valid + broken Go/JSON/C + random 4 KiB + invalid UTF-8 +
  CRLF + 20 KiB long line + empty/newlines, windowed global mapping 2:6 and
  clipped line, caps fallback, language allowlist/unsupported, revision stale
  drop, cache hit, sync/async threshold, rapid coalesce, timeout/cancel/destroy
  pending, 3 concurrent bridges, 64-cycle RSS); palette JSON/C parity + WCAG
  contrast >=3.5 + pairwise distance >=20 PASS; deterministic dump SHA-256
  repeats PASS (e.g. `small_go` 44 spans
  `c43c6cdaad4121fcd78a19960daf5a1df487c78fb38937e05abbf12073f17472`,
  `small_json` 28 spans, `small_c` 70 spans, `multiline` 70 spans,
  `crlf` 17 spans, `invalid_utf8` 17 spans, `random_4kb` 555 spans,
  `longline` 10 spans, `window_go` 3 spans, `window_multiline` 8 spans).

API summary (`host_bridge.h`):
- `trich_host_new/free/set_config`, `trich_host_config_init` defaults: allowlist
  go/json/c; `small_doc_max_bytes=256 KiB`, `sync_max_bytes=16 KiB`,
  `window_max_lines=1024`, `window_max_bytes=512 KiB`,
  `window_max_line_bytes=64 KiB`, `timeout_ms=100`, `coalesce_latest=1`;
  destroy cancels/joins worker with no leaked thread.
- `trich_host_submit` request `{doc_key, language/filename hint,
  content_revision, 0-based global_start_line, lines[]/text bytes, full_doc}`;
  small docs <= sync threshold parse synchronously only when worker idle, larger
  always async; coalesces latest/cancels old; single-entry READY cache.
- `trich_host_poll`/`trich_host_take` exact doc_key+revision+global range:
  READY (dense per-line line-relative spans mapped to 0-based global line +
  snippet_line + class; recovered broken syntax READY with root_has_error=1),
  FALLBACK (0 spans, reason/error, host keeps M7-T13 lexical/plain), PENDING,
  STALE, NONE, ERROR. `trich_host_cancel`, `trich_host_wait`,
  `trich_host_get_status` introspection (engine/state/parser_state/reason/spans/
  timings/cache_hit/stale/seq/revision/window/counters).
- `trich_host_palette_get(dark|light)` 14-class RGB + comment italic flag +
  backgrounds, parity-tested against `palette/solarized_tokens.json`; classic
  diff treatment left host/M7-T13.

Measurements (shared container, `--bench` within full syntax_check run):
- 1 MB doc window (`[34993,35057)`, 952 B snippet): request 0.008 ms, total
  3.200 ms (parse 2.837 ms), 392 spans, RSS 2,904 → 3,864 KiB peak (+960 KiB).
- 10 MB doc window (`[330459,330523)`, 1,042 B snippet): request 0.005 ms,
  total 3.082 ms (parse 2.723 ms), 402 spans, RSS 12,952 → 13,636 KiB peak
  (+684 KiB); full document never passed/parsed.
- `full_doc=1` 10 MB: FALLBACK `full_doc_over_threshold` in 7.852 ms, 0 spans;
  1 MB in 0.989 ms.
- 256 KiB async window timeout (`timeout_ms=0.1`): FALLBACK `parse_timeout`
  in 2.435 ms; running cancel: FALLBACK `cancelled` in 0.307 ms; destroy during
  pending 4 cycles worst 0.113 ms, threads 1→1.
- 64 bridge create/request/destroy cycles: RSS 7,808 → 7,808 KiB, threads
  1→1; 3 concurrent bridges × 20 iterations deterministic.

Limitations: one bridge serves one active doc/view (latest wins; use one bridge
per buffer); intermediate coalesced revisions never produce spans; window
snippets are independent parses (no cross-window grammar state seed — host
overscan/lexical fallback covers it); over-cap/stale/timeout/unsupported never
return partial spans (FALLBACK 0 spans); cache stores only READY results; no
host pixel/first-frame/theme rendering validation here (M7-T18 next).
