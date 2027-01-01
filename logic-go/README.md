# Go logic backend (M2-T2 / M3-T1 / M3-T3 / M3-T4 / M3-T5 / M3-T6)

Native-next logic layer implemented in Go (standard library only, no module
downloads, no cgo). It is a drop-in parity implementation of the C slice
baseline (`slice/`): same event semantics, same canonical
`.state`/`.frame`/`.trace` bytes, same saved files, same line-delimited JSON
stdio protocol (`M2-T0`), and same CLI/scenario interface. M3-T1 adds the
headless per-context service mode and protocol v1 envelope (see
[`PROTOCOL.md`](PROTOCOL.md)); M3-T3 adds the per-context Unix socket transport,
per-instance capability token, server-side role enforcement, multiple clients,
and explicit lifecycle/quit while keeping the same v1 protocol and the legacy
v0 behavior unchanged. M3-T6 adds the unified surface/layout/domain model to
the same v1 `view` (editable documents, external-stream Code/subagent views,
Dir listing views), semantic focus/tab/pane/history/scroll/open-file/Dir/Code
operations, and a headless opencode adapter (deterministic fixture plus a
stdlib HTTP/SSE opencode v2 path validated against a real local `opencode serve`
process in `m4/real-smoke.mjs`; Docker agent-container run remains
an environment gap documented in `m4/README.md`). M3-T5 adds context
session restore (`--restore-file`, command-role `restore-save`, versioned
`trich-restore` v1 JSON, atomic `0600` writes with no tokens/secrets) covering
editable buffers/layout/focus/history/scroll plus external-stream Code/subagent
identity/UI refs, with a restored first frame that serves editor/layout
immediately and asynchronously reattaches surviving opencode sessions
(fixture replay or HTTP/SSE events, structured error attention on
missing/unreachable containers). M3-T4 adds a version-keyed bounded standby
worker pool for warm per-context socket startup, preserving per-context
process isolation and the cold path. The C slice remains the v0 reference
baseline and is aligned with the todo 075 path-attempt policy while existing
canonical relative-path fixtures stay unchanged.

## Files

- `go.mod` — local module `trich`, Go stdlib only.
- `profile_store.go` / `option_schema.go` — stdlib-only versioned JSON
  profile/global store (`trich-profile-store/v1`, lock+atomic writes, safety
  bounds) and shared option schema/layer merge mirrors of
  `bin/trich-option-schema.mjs` (including additive `core.theme.palette`
  `solarized|modern|gruvbox|catppuccin|nord|tokyo|kanagawa|everforest` metadata alongside legacy `core.theme.mode`); parity
  fixtures under `fixtures/option_schema_*`
  and tests (`profile_store_test.go`, `option_schema_test.go`) support the
  085 Node-free launcher. See `../bin/PROFILE-STORE.md`.
- `cmd/logic-go/` + `internal/launcher/` — todo 085 stdlib-only Go launcher
  replacing the retired JS `bin/trich` orchestrator on the daily path.
  Ports CLI/modes/help/version, profile/global store reads/writes and option
  layers, declarative `init.json` loader/security/path/roots/warnings,
  optional global declarative init (`~/.config/trich/init.json`)
  evaluation/layering (defaults < global opt < global init < profile opt <
  profile init; invalid/unsafe global init or directory fails launch/restart
  with warning `global_init_invalid`, while doctor/status report it read-only;
  no persistence; recomputed each launch), deterministic `profile-config.json` generation,
  mounts validation, Wayland/
  build freshness, service preflight/reuse/start/restart/stop, host spawn and
  window-state bridge, restore/script/exit handling, signals/cleanup/redaction,
  and `TRICH_NATIVE_TIMING=1` stages. `cmd/trich` is a tiny entrypoint;
  `launcher_export.go` exports the shared option-meta sanitizer bridge. The
  daily `../bin/trich` is a thin POSIX `exec`/freshness wrapper around
  `.build/trich` and never invokes Node. Published immutable build generations
  under `.build/trich-generations/<id>/` (atomic `active`/`previous` pointers,
  written only after launcher+service+host validate) let launch/restart use the
  previous complete pair during merges or in-progress builds instead of failing
  on source-mtime staleness; `internal/launcher/generation.go` resolves and
  validates them, and `../bin/trich-merge-build` stages via Make `OUT_DIR`/`BIN`.
  The host receives `TRICH_BUILD_GENERATION_ID`/`TRICH_BUILD_GENERATION_ROOT`
  from the launcher (`hostEnv`) so it can poll `active` and show the titlebar
  "new build ready" dot left of the controls; clicking it requests Restart.
 It loads only declarative `init.json`
  (legacy `init.mjs` is ignored as nonexistent), and `--version`
  prints `trich build_key=... protocol=1`. Launcher tests
  (`internal/launcher/*_test.go`) cover args/validation/redaction, init/store/
  security errors, freshness decisions, service/host arg construction, signal/
  cleanup, JS reference profile-config byte parity (absent, owner-shape, large
  200-option fixtures), ignored-`init.mjs`/no-Node regression, and wrapper
  freshness/stdin/exit/signal behavior with a failing fake `node`.
  Global declarative init tests (`global_init_test.go`) cover four-layer
  option precedence and metadata source/shadowing/sensitive redaction,
  commands/bindings/places/roots merge semantics, missing-init profile
  inheritance with mounts/zoom, invalid/unsafe/symlink/missing evaluation and
  launch-fail-closed warnings, profile-store no-persist and zero-write steady
  state, diagnostics/status JSON+human counts, and bridge inherited-value
  isolation.
  `logs`/`logs -f` use bounded reverse-chunk tail scanning, with tests covering
  large logs/bounded allocation, trailing/no-trailing newline, empty/fewer/zero
  lines, non-UTF8 bytes, append, truncation, and rotation. See
  `../bin/README.md` for CLI/timing/migration details.

### Package layout (incremental build)

- Root directory `logic-go/` is Go package `logic` (the service/editor core and
  protocol handlers); all existing root `*.go` files remain here.
- `cmd/trich-service/main.go` — thin `package main` CLI entry point. It parses
  flags, installs the HTTP/SSE adapter constructors, and calls the service
  package. The binary still builds to `.build/trich-service`.
- `cmd/trich-dev/main.go` + `trich_dev*.go` — Go port of the former Node
  `bin/trich-dev.mjs` `status`/`watch` CLI (digest, `--check`, manifest/bench/
  scenario parsing, read-only opencode SQLite session watch/stale
  classification, JSON/text output, and typed read-only store queries), built
  to `.build/trich-dev` and exec'd by the POSIX `../bin/trich-dev` freshness
  wrapper with no Node runtime. `../bin/trich-dev.mjs` remains as the parity
  reference; `CGO_ENABLED=0` builds keep status/check and report watch
  unavailable.
- `cmd/trich-mounts/main.go` + `internal/mountscli/` — Go port of
  `bin/trich-mounts.mjs` (candidates/references/mounts/args, JSON schema
  `trich-mounts/v1`, human renderers, extras/selection inputs and env,
  path/auth safety, strict regular/owned/non-symlink/non-hardlinked file
  validation, default data-dir/version resolution), built to
  `.build/trich-mounts` and exec'd by the POSIX `../bin/trich-mounts`
  freshness wrapper with no Node runtime. `../bin/trich-mounts.mjs` remains
  the parity reference/oracle.
- `cmd/trich-session/main.go` + `internal/launcher/session_cli.go` — Go port of
  the former Node `bin/trich-session.mjs` command-role session control CLI
  (`status|save|save-restore|quit`, protocol v1 over the per-context Unix
  socket, runtime/socket/token-file/token-env safety validation, redaction,
  timeout/cleanup semantics, JSON/human output and exit codes 0/2/3/5), built
  to `.build/trich-session` and exec'd by the POSIX `../bin/trich-session`
  freshness wrapper with no Node runtime. `../bin/trich-session.mjs` remains
  as the parity reference; `session_cli_test.go` covers protocol/output/
  timeout/token-refusal regressions and `bin/trich-session-check.sh` covers the
  live service end-to-end path.
- `cmd/trich-serve/main.go` + `internal/trichserve/` — Go port of
  `bin/trich-serve.mjs` host-display runner daemon (start/stop/status/logs/
  foreground verbs, detached/foreground lifecycle, state/socket paths and
  `0700`/`0600` modes, plain-text HTTP API over the Unix socket, job
  dirs/logs/`meta.json`/`stages.json`/`bench.json`, fixed `make`/`trich-host`
  spawning with serialized jobs and process-group timeouts, path confinement,
  PPM/stage checks, and token-free output). `/startup` uses in-process Go
  `internal/benchstartup` (native cold startup marker/warmup/runs/stats/JSON)
  and `/scenario` uses in-process Go `internal/trichcontract check` (sexpr/
  validate/canonical check matching `contracts/trich-contract.mjs` on fixtures),
  so jobs spawn no Node; `../bin/trich-serve.mjs` remains the parity reference/
  oracle. Built to `.build/trich-serve` and exec'd by the POSIX
  `../bin/trich-serve` freshness wrapper with no Node server runtime.
  `internal/trichserve/serve_test.go` covers wayland detection, path
  confinement, PPM/stage parsing, CLI status/logs/stop, HTTP validation, the
  in-process job lifecycle, and a fake-node job lifecycle. `bin/trich-nodefree-check.sh`
  covers the daily Node-free host proof.
- `cmd/trich-init/main.go` + `internal/launcher/init_cli.go`/`init_json.go` —
  Go port of the Node `bin/trich-init.mjs` declarative `init.json` CLI
  (options, profile/profile-dir/init resolution, input validation/path
  expansion/roots/warnings/stable JSON/human output/errors/exit codes),
  built to `.build/trich-init` and exec'd by the POSIX `../bin/trich-init`
  freshness wrapper with no Node runtime. `../bin/trich-init.mjs` remains the
  parity oracle; the loader shares the launcher's init/profile-config config
  implementation.
- `cmd/trich-contexts/main.go` + `internal/contextscli/` — Go port of the Node
  `bin/trich-contexts.mjs` read-only host inventory CLI (bounded symlink-safe
  runtime scanning, live/stale/stopped/invalid classification and `/proc` pid/
  socket verification, deterministic human/`trich-contexts/v1` JSON output,
  token/secret non-leak and URL redaction, managed profile-config/mounts
  metadata-only diagnostics, and opencode buffer/legacy mount/privacy summary
  fields), built to `.build/trich-contexts` and exec'd by the POSIX
  `../bin/trich-contexts` freshness wrapper with no Node runtime.
  `../bin/trich-contexts.mjs` remains the parity reference/oracle;
  `contexts_test.go` covers byte-identical Go/Node parity across fixtures and
  error cases, and `../bin/trich-contexts-check.sh` is the end-to-end check.
- `cmd/trich-build/main.go` + `internal/buildcli/` — Go port of the Node
  `bin/trich-build.mjs` build/check helper (Makefile-derived service/host
  freshness, wildcard/`WAYLAND_PROTOCOLS_DIR` expansion, missing/unreadable
  input diagnostics, host `--version` service build_key, build command
  environment/failure tail/redaction, `trich-build/v1` JSON and exit codes),
  built to `.build/trich-build` and exec'd by the POSIX `../bin/trich-build`
  freshness wrapper with no Node runtime. `../bin/trich-build.mjs` remains the
  parity reference/oracle; `build_test.go` covers byte-identical Go/Node parity
  on isolated roots and error/tooling cases, and `../bin/trich-build-check.sh`
  covers real builds and wrapper no-Node behavior.
- `cmd/trich-opencode/main.go` + `opencode_cli_*.go` — Go-native container
  supervisor CLI replacing the Node `bin/trich-opencode.mjs` on the production
  path (top-level/buffer `run`/`ensure`/`resume`/`restart`/`candidates`/`prune`/
  `status`/`stop`/`stop-all`/`logs`, all service fallback actions, compact
  names/labels, safety/redaction parity), built to `.build/trich-opencode` and
  exec'd by the POSIX `../bin/trich-opencode` freshness wrapper; `.mjs` remains
  the parity oracle only. `bin/trich-opencode-check.sh` all 33 sections PASS
  and `per-buffer-container-check.mjs` PASS.
- `sqlite_store_cache.go` + `session_catalog_sqlite.go` — persisted per-store
  `opencode.db`/`-wal` fingerprints and sanitized session rows in catalog
  schema v2 (`store_scans`) so unchanged Code Session stores skip rescanning
  across service restarts; bounded/owned/no-symlink/0600 checks and v1
  migration. `opencode_seed.go`/`opencode_seed_sqlite.go` seed restored Code
  transcripts from local `opencode.db` (bounded read) before HTTP/SSE history
  reconciles without duplicates. `workspace_search_fts_sqlite.go` and
  `workspace_search_warm.go` provide the FTS5 trigram workspace-search fast
  path (subdir/shallow/ASCII-CI, background warm, conservative regex literal
  candidate narrowing). `session_search.go`/`session_search_fts_sqlite.go`
  implement `code-session action:"search"` with a per-context FTS5 transcript
  index (`code-session-search-fts.sqlite`). Catalog saves are coalesced
  asynchronously off the service loop (`session_catalog.go`/`service.go`) with
  synchronous flush on restore-save/shutdown; persisted scan rows load lazily
  only for matching store fingerprints. Shared root-set symbol cache files
  (`$XDG_CACHE_HOME/trich/symbols/<root-set-key>.db`) are documented in
  `SYMBOLS.md`.
- `internal/benchstartup/` — in-process Go native cold-startup benchmark
  (`marker/warmup/runs/stats/JSON`) used by `trich-serve /startup`.
- `internal/trichcontract/` — Go sexpr/validator/canonical `check` for
  `trich-contract` state/frame/trace/scenario files used by `trich-serve
  /scenario` (`.mjs` stays dev/oracle reference).
- `internal/ocmodel/` — shared opencode adapter model types, errors, constants,
  and small parsing/redaction/URL helpers used by both the service package and
  the HTTP adapter.
- `internal/opencodehttp/` — the stdlib opencode v2 HTTP/SSE adapter
  (`opencode_http.go` + its adapter tests). It imports `internal/ocmodel` and
  never the service package; the entry point wires it through
  `logic.SetHTTPAdapterConstructors`, so a change here rebuilds only this
  package and the thin command (the representative `build-loop.mjs` anchor).
- Build keys and freshness walk all `*.go` files recursively (Makefile,
  `trich-service`, launcher `serviceBinaryRebuild`, and the POSIX
  `../bin/trich-contexts`/`../bin/trich-build` freshness wrappers), so edits
  under `cmd/` or `internal/` invalidate binaries/warm pools. The `.mjs`
  reference/oracles remain for parity tests only and are not invoked by the
  wrappers.
- `core.go` — slice core: buffers, point/mark, insert/delete, movement,
  undo/redo, search, minibuffer prompt, save/open, resize/inject/quit,
  resolved command/effect/diff records, filesystem/path safety helpers.
- `editing.go` — bounded kill ring and editable region helpers: mark
  set/unset/toggle/exchange, region copy/cut, kill-line coalescing,
  yank/yank-roll/yank-text (external clipboard) with single-step undo/redo and
  clipboard payload reporting; `editing_test.go` covers these paths, byte-exact
  save, bounded ring memory, and service clipboard response payloads.
- `editkeys.go` — Electron-Bred edit keys/commands over editable buffers:
  next/previous word deletion into the bounded kill ring with `delete-word`
  clipboard reporting, Word/Space/Other case transforms, word/char
  transposition, non-mutating count-region echo (lines/words/runes), and
  parser-free top-level start/end line heuristics, and local dabbrev
  completion (`complete`/`A-/`, bounded/scoped/redacted cycling with
  `word empty`/`That's all` echo and no token leaks); single-step undo/redo,
  mark mapping, UTF-8/CRLF preservation, oversized-word rejection, and
  read-only/Code/Dir gating; `editkeys_test.go` covers unit + service
  legacy/windowed paths and `dabbrev_test.go` covers completion phases,
  cycling/exhaustion, NUL/UTF-8 hazards, other-buffer order, undo/mark, and
  service gating.
- `outline.go` — Bred `ext/outline` native fold service: read-only
  `outline` protocol op (`action:"foldable"`, optional target and 0-based
  `line`/point default) with exact Bred heading regex/fold-range algorithm
  (stops at same/shallower heading, ignores trailing final empty line, native
  byte offsets, line numbers matching Bred), no `seq`/mutation/publish,
  `read_only_view` for non-editable targets, allowed for read-only roles;
  `outline_test.go` covers all Bred `test/outline-fold.mjs` cases plus edge/
  CRLF/UTF-8/service legacy/windowed/validation/role cases and the host
  Outline mode/heading decorators live in `host-wayland/host_render.c`
  (`SYN_LANG_OUTLINE`, `outline mode` command in `host_commands.c`).
- `editops.go` — Trich-like native editing commands over editable buffers:
  indent/unindent line/region/buffer, rigid indent, untabify, comment/uncomment/
  toggle region by file extension, flush trailing whitespace, flush/keep lines
  (literal/regex), trim, `sort buffer lines`/`sort lines`, `new line`,
  `new line and indent`, `insert /`, and `self insert and indent` (JsDoc
  continuation/close and brace-language reindent heuristics); single-step undo,
  mark/point mapping, CRLF/UTF-8 preservation, 16 MiB bounds, read-only/Code/Dir
  safety; `editops_test.go`, `newline_indent_test.go`, and `sortlines_test.go`
  cover unit + service legacy/windowed paths.
- `core.go` overwrite mode (GAP-07): `toggle overwrite` command and `Insert`
  key toggle a per-buffer transient overwrite flag; typing replaces one UTF-8
  code point per typed non-newline character at point with EOL/EOF/CRLF insert
  fallback, selection replacement, newline/auto-indent preservation, multi-
  char `type`/paste per-character behavior, one undo step per event, mark/point
  mapping, and same-character no-op safety. State is not canonical/restored;
  service view metadata exposes `overwrite` only when active. Coverage:
  `overwrite_test.go`, C/Go parity `scenarios/examples/overwrite-mode.scn`,
  and host `host-wayland/tests/243-overwrite-mode.sh`.
- `sexpr.go` — S-expression parser and canonical v0 printer (72-column wrap
  heuristic, escaping) matching `contracts/sexpr.mjs` and the C
  slice byte-for-byte on ASCII fixtures; Unicode wrap width counts UTF-16
  code units like the JS contract so Unicode states also pass contract checks.
- `scenario.go` — v0 scenario runner, fixtures/events/expectations, canonical
  state/frame/trace emitters, error reporting.
- `json.go` — line-protocol JSON parser/encoder with the same error messages
  and escaping as the C protocol.
- `protocol.go` — legacy M2-T0 `--protocol stdio` v0 request handling
  (`open`/`apply`/`save`/`state`), structured errors without exiting, EOF
  exits 0.
- `service.go` — M3-T1/M3-T3 headless context service (`--protocol-version 1`
  / `--service stdio|socket`): JSONL v1 envelope, per-connection `hello`
  token/role negotiation, `seq`, `base_seq` conflicts, structured `view`,
  separate audit metadata, bounded/coalescing subscriptions, role capability
  checks, implemented `lifecycle`/`quit`, reserved ops. Todo 025 adds the
  ordered non-dropping external-event queue with bounded nonblocking batching
  (128 events / 16 ms deferred coalescing timer in the event loop), one
  coalesced snapshot publish per batch (per-event
  `seq` increments preserved; `__reattach.*` controls are publish barriers),
  per-schema lazy snapshot view building independent of the last handled
  client, and per-view accurate `content_revision` tracking.
- `viewcache.go` — todo 025 per-view derived caches (never mutating shared
  cached slices): external-stream per-part row blocks with light count/ID
  descriptors, lazy block materialization, incremental suffix append for
  streaming text/reasoning deltas, Bred-style `session.instructions` notes
  (folded `📜 instructions updated: <up to 5 files>` summary with pane-width
  wrapped summary/continuation rows and a tool-style disclosure toggle for the
  200-rune clipped update text; silent on delta-only updates), folded
  `session.compaction` notes (`🗜️` clamp marker, one replaceable part per
  cycle, default-closed clipped summary/error detail rows toggled by the same
  disclosure handle), cached flat
  legacy rows/lines and surface
  actions; Dir sorted/filtered entry and row caches keyed by render state
  (revision/path/sort/filter/visibility/parent); output cached lines snapshot;
  aggregate materialized row soft cap (131072) with non-focused eviction and
  lazy rebuild; light row-id/cursor/selection lookup for inactive windowed
  tabs. `snapshot_hotpath_test.go` covers incremental-vs-fresh byte parity,
  revision stability/invalidation, coalesced burst publish/loss-free final
  text, per-subscriber schema building, inactive light descriptors/cache drop,
  and Dir/output cache reuse; `snapshot-hotpath-check.mjs` is the end-to-end
  long-transcript burst/typing/Dir check and metrics bench.
- `man.go` — bounded async read-only `man`/`man-cancel` ops: safe lowercase
  page token and section validation without shell/option injection, `man -w -a`
  resolution (ambiguous multi-section structured error without path leakage) and
  `man -Tutf8 -P cat` rendering in a bounded process group, filtered environment,
  plain UTF-8 conversion (ANSI/overstrike stripped), output bytes/line/width/
  link/section caps, deterministic title/sections/links parsing, timeout/cancel/
  disconnect/shutdown process-group kill, 4-worker bound, read-only role allowed,
  no seq/view/restore persistence or page/secret logging; `man_test.go` and
  `man-check.mjs` cover installed pages, missing/unsafe/ambiguous, timeout/
  cancel/bounds, caps, no-secret/path leakage, restore parity, disconnect and
  socket delivery.
- `markdown_parse.go` / `markdown.go` — todo 076 service-owned rendered
  Markdown surface (`kind:"markdown"`, `surface:"markdown"`, read-only):
  stdlib-only bounded GFM/CommonMark block/inline parser + width-aware layout
  renderer (h1-h6/setext headings, paragraphs, soft/hard breaks, emphasis/
  strong/strike, inline/fenced/indented code with info/lang, blockquotes,
  nested ordered/unordered lists with ordered `start`, GFM task items, aligned
  tables with header/body, rules, links/images/autolinks, literal/muted raw
  HTML, escapes/entities, optional math pass-through, deterministic caps) with
  sparse byte-offset style spans (`h1..h6`/`bold`/`italic`/`strike`/`code`/
  `code-block`/`link`/`quote`/`list-marker`/`task-*`/`table-*`/`rule`/`html`/
  `math`/`image`/`fallback`), link spans (external/anchor/file/escape),
  heading anchors/slugs, additive `line_scales[]` aligned with rendered lines
  (Trich-like heading sizes h1 2.0 / h2 1.75 / h3 1.5 / h4 1.25 / h5 1.125 /
  h6 1.0625 relative to body; headings wrap against width/scale columns and
  reserve spacer grid rows for their larger glyphs), and half-open code-block
  line ranges. Ops
  `markdown` (`open`/`render`/`view`/`rich`/`edit`/`reload`/`revert`) and
  `markdown-link` (`external` structured, `anchor` scroll, relative markdown
  render or editable open, safe `link_escape`/`link_not_found` errors);
  marks views read-only for apply/save/undo and returns `read_only_view`,
  routes Dir Enter/markdown `open` to rendered views while `Dir`
  `editable:true`/host `e` and ordinary `open-file` keep editable source buffers, reuses the source
  buffer/view across `e`/render preserving unsaved edits, refreshes via
  explicit reload/revert (and `revert-buffer` targeted at the markdown view)
  while the bounded file-watch ticker only marks additive runtime
  `modified_on_disk:true` (with `markdown` `disk_status`/`disk_reason`
  `changed`/`deleted`/`recreated`) and keeps stale rendered content visible/authoritative
  until explicit reload/revert or a stat baseline match (transition-only
  safe `markdown_watch` stderr logs, no auto-reload/churn; from-buffer
  previews untouched), restores only the validated relative source path
  (alias/no-raw-content policy; missing/binary/oversized fallback), keeps
  canonical `.state`/`.frame`/`.trace` unchanged, and adds
  `view-range`/`view-point`/`close-buffer`/`focus`/`path` targeting support;
  `markdown_test.go` (stage 59) covers every block/inline feature,
  alignment/caps/determinism, markup safety, link/anchor/escape/missing/role
  behavior, Dir e/Enter and open-file routing, watch modified-on-disk
  changed/deleted/recreated/no-churn/baseline-match lifecycle, explicit
  reload/revert/binary/oversized/from-buffer cases, restore path-only
  persistence (runtime flag not persisted)/load/missing fallback and no
  secret/content leak.
- `vc.go` — todo 039 bounded async read-only `vc`/`vc-cancel` ops: argv-only
  `git` subprocess execution (no shell interpolation, filtered environment,
  no prompts/ext-diff/textconv, bounded process group with timeout/cancel/
  disconnect/shutdown kill), worktree discovery from focused editable file or
  workspace root following todo 075 path-attempt policy (absolute/`..`/
  symlink attempts with normal OS/git semantics, symlinked directories
  resolved for repo containment, non-git `not_repository`, outside repo
  `outside_repository`), branch/HEAD/upstream/detached/no_head/dirty summary
  and configured remote name only (never URLs/credentials), status files with
  staged/unstaged/untracked/conflicted states, bounded commit log summaries,
  bounded unified diff (`head`/`unstaged`/`staged` modes) with hunk old/new
  ranges and open-source line actions, binary/large/cap/truncation markers,
  4-job bound, read-only role allowed for reads with mutating actions
  denied/`unsupported` (`no_mutation:true`), stale `base_seq` conflict with no
  job, no seq/view/restore mutation, and no raw diff content/stderr/secret/
  token logging; `vc_test.go` and `vc-check.mjs` cover fixture repos, caps,
  binary/large, empty repo/non-git/path attempts, timeout/cancel/concurrency,
  roles, restore parity, socket delivery and disconnect cleanup.
- `workspace_search.go` — bounded async `workspace-search` op (literal default,
  regex opt-in, optional path/prefix/subdir, case sensitivity, 200 default/1000
  max results, 100 per-file cap, 1 MiB file skip, NUL/extension binary skip,
  outside/`..`/symlink directory-root attempts (file symlinks skipped in walk),
  timeout/cancel, 4-worker bound, edit-role
  gated, no seq/state/restore persistence, no query in errors/logs) and
  `workspace-search-cancel`; `workspace_search_test.go` covers matches, caps,
  skips, concurrency/cancel/timeout/read-only, ordering, and restore parity.
  Search results are displayed by the host in the persistent built-in
  `search` surface (`builtin surface:"search"`, title `Search`, `cleared`
  restore policy; query/result content is host-only and never persisted).
- `saveas.go` — editable-buffer `save-as` (path-attempt syntax validation;
  absolute/`..`/symlink/outside-workspace paths attempted with OS semantics,
  atomic temp+fsync+rename create/replace, overwrite-required `file_exists`,
  binary guard, title/path/echo update preserving content/point/undo) and
  `revert-buffer` (reload from disk without writes, dirty flag/echo update,
  point/mark clamp, undo/redo reset, missing/binary/invalid-syntax errors) with
  read-only/Code/Dir rejection and legacy/windowed view support.
- `saveall.go` — edit-role `save-all` op for the host safe-quit guard: saves
  every modified file-backed editable buffer in buffer-ID order (hidden/
  buried/tab-closed buffers included, deduplicated by buffer ID, `*scratch*`
  excluded) through the normal `save.go` atomic/fsync path;
  per-buffer card-019 conflict guard (`file_changed_on_disk` +
  `overwrite_required`/`modified_on_disk` unless `overwrite:true`), attempts
  all buffers (not capped at 32) and reports safe failure names/codes while
  leaving failed buffers dirty, returns complete top-level counts + nested
  `save_all` details (each detail array capped at 1024 with explicit
  `truncated:true` when clipped), treats
  zero-dirty as a no-op, bumps `seq`/publishes once when anything was saved,
  and leaves state/seq unchanged on all-failed or errors. `saveall_test.go`
  covers hidden/clean/scratch handling, conflict/partial/all-fail/overwrite,
  outside path attempts/symlink/read-only, seq/publish, and restore compatibility.
- `file_watch.go` — bounded open editable buffer file watcher and save conflict
  guard: per-buffer stat baseline refresh on open/save/save-as/revert/
  restore (absolute, relative, `..`, and symlink paths), unique-path poll scan (`--file-watch-interval`, default 750 ms,
  `0` disables) publishing runtime-only additive `modified_on_disk` on views/
  `domain.files` with audit `source:"file-watch"` and transition-only safe
  stderr logs, deleted/recreated/multi-buffer same-path handling, and
  `file_changed_on_disk` guard on `save`/save-invoking `apply` events unless
  `overwrite:true` (no write/mutation/seq bump; missing disk file recreates as
  new file; flag clears on own save/save-as/revert/restore refresh or when the
  disk stat returns to the exact baseline). `file_watch_test.go` covers clean/dirty
  external change, own save/save-as/revert clearing, re-flagging/deletion/
  recreation, shared-path buffers, stale/overwrite/invalid-overwrite saves,
  disabled interval/open-buffer scope, restore old/new compatibility, canonical
  state/frame unchanged, and symlink-swap conflict/overwrite behavior. Todo 031 adds additive
  `lifecycle file_watch.stats:{scans,paths_stat,publishes,last_scan_ms}`
  counters for boundedness/idle-soak checks; poll work stays one unique-path
  stat per open file-backed buffer per tick.
- `socket.go` — M3-T3 Unix stream socket transport: 0700 runtime dir/0600
  socket validation and safe stale cleanup, per-instance token file/env/auto
  generation (0600), per-connection bounded response writer and reader jobs in
  the single serialized context loop, SIGTERM/quit cleanup, disconnect
  survival; also pumps M3-T6 live adapter events through the serialized loop.
- `views.go` — M3-T6 generic surface model: editable/external-stream/listing
  surfaces, single area root with one split tree of single-view panes and no
  user-visible tabs (todo 156), rects/viewports/history/focus, workspace and
  context/domain objects (sessions/files/attention), deterministic builders.
  There are no window/area tabs: one frame/pane split tree, each pane shows one
  view, and the shared MRU buffer ring is the switcher. For canonical
  `.state`/`.frame`/`.trace`/restore compatibility the layout keeps exactly one
  implicit record at `layout.tabs[0]` (`id:"tab-0"`,
  `active_tab:"tab-0"`, `active_tab_index:0`, `tab_bar_hidden:true`) mirrored
  with the same `root`; it is never user-visible/multi-tab and panes always
  start at `y:0` with no reserved tab-bar row. Panes carry only
  `view`/scroll/viewport/history; every open/create/replace path installs the
  view by replacing the active pane or an explicit split, never creating a
  tab, and `pane action:"split"` duplicates the targeted/active view into a
  new focused pane leaving the source pane untouched.
  `open-file`/`open-dir` `open_in:"split"` split the active pane and put only
  the opened view in the new pane (a new document/listing is not added to the
  source pane; an already-open view's existing occurrence remains, so duplicates
  can share one view ID). Explicit `pane` wins; duplicate view IDs resolve via
  `paneShowingView` (active pane showing, else first pane in layout order) for
  focus/attention/view-scroll and `paneForView` for pane close/max and other
  view-target ops; history is per-pane (explicit pane or active). Surface
  scroll/viewport publication uses the showing occurrence; restore preserves
  the single root/split layout, cross-pane duplicates, per-pane history/scroll,
  active pane/focus and migrates legacy multi-tab/0-tab files to the single
  root while keeping other-tab views live in the ring.
  Additive per-pane viewport geometry keeps raw `viewport.rows`/`rect.rows`
  unchanged and reports bounded `modeline_rows`/`content_rows`: non-Dir
  surfaces use `modeline_rows=1`/`content_rows=rows-1` (todo 127), while Dir
  panes use top-line-as-modeline `modeline_rows=0`/`content_rows=rows` (todo
  130) with the host-owned path header as the top row; Dir scroll/reveal/
  window math subtracts only that fixed path-header row so visible listing
  rows are `rows-1` and the final entry is reachable at the bottom clamp.
  `pane_content_rows_test.go` covers editable/Dir/split/detached/blank
  windowed geometry and bottom-end clamps; `dir-latency-check.mjs` and
  `windowed-view-check.mjs` cover Dir reveal/bottom/window contract parity.
  `split_parity_test.go`, `add_tab_test.go`, `area_tabs_test.go`,
  `tab_close_test.go` and `duplicate-view-check.mjs` cover the single-root
  no-tab model, removed `tab` op structured unsupported no-ops, no new tab on
  all open paths, ring switching/bury/close-buffer fallbacks, split/duplicate
  targeting, pane close/max, read-only/stale no-mutation, canonical single
  implicit record round-trips, legacy multi-tab migration preserving other-tab
  views in the ring and legacy 0-tab blank normalization; `PROTOCOL.md` has
  the full contract and explicit canonical decision.
  `domain.files` deduplicates multiple views of one editable buffer (hidden/
  buried views still included) and `domain.sessions` carries additive runtime
  `prompt_active` for busy-agent detection; neither changes canonical
  `.state`/`.frame` or restore persistence.
  Todo 025 makes windowed inactive external/listing/output entries use cached
  light counts/selection without building rows/lines; active external views
  serve bounded row/line windows lazily from the cache and legacy views reuse
  cached flat rows/lines/copies.
- `dir.go` — M3-T6 Dir listing state/rows/cells/actions, sort/filter/cursor/
  selection/marks/status/revision/invalidation and `open-dir`/`dir` handlers
  (refresh reads the filesystem; refresh is the invalidation path), including
  the bounded `@home` runtime alias and canonical root/absolute Dir paths.
  Dir sort matches Electron Bred: directories and files are one intermingled
  list by the requested field/direction (no dirs-first grouping; equal
  size/mtime keys tie by entry name ascending then path), legacy aliases
  normalize to canonical `name`->`name-asc`, `size`->`size-asc`,
  `time`->`time-desc` in `listing.sort`/restore-save, and `toggle:true` flips
  direction for the same field or adopts the requested/default direction for
  a new field.
  Listings are entry-only (no synthetic `../` parent row): rows/cursor/
  selection/windowed ranges/reveal/restore are zero-offset over real entries;
  `listing.header` exposes bounded Trich-style clickable path segment metadata:
  for workspace-relative/absolute/root Dir listings `header.path` is the
  canonical absolute filesystem path and segments are root `/` plus every
  absolute prefix with exact absolute targets; bounded `@samples`/`@home`
  aliases keep confined virtual alias paths/targets so absolute host roots are
  never exposed (redaction), and `dir action:"navigate"` navigates the current
  buffer to any segment target (validated like normal Dir navigation, history/
  title/cursor update, samples alias same-path only); keyboard/actions keep
  parent navigation (`^`/`up`, `C-x C-j`, `back`). `/` lists `Dir /` with
  canonical `/<name>` entry/selection paths, omitted/empty parent metadata,
  safe no-op `up` at `/`, and working `/` ↔ child `back` history; canonical
  joins cover marks/reveal/open/enter/file ops/watcher updates while
  workspace-relative `.`/`sub` paths keep their existing lexical form;
  Dir panes report `modeline_rows=0`/`content_rows=rows` (top-line-as-
  modeline, todo 130): the pinned path header is the top line and only that
  row is removed from listing scroll/reveal/window math, leaving `rows-1`
  visible listing rows. `dir_root_test.go`/`dir_header_test.go` cover root
  canonical helpers/header absolute metadata/bounds/alias-redaction/
  navigation/clear-marks/reveal/marks and structured OS errors, and
  `path-access-check.mjs` covers root/absolute protocol navigation, read-only
  denial, absolute watcher and token non-leak. `dir_sort_test.go` and
  `dir-sort-check.mjs` cover the intermingled comparator/tie-break, canonical
  legacy normalization, toggle and restore/watcher sort contract. Derived sorted/filtered entries, lookup
  maps/counts and full rows are cached per actual content/derivation generation
  so cursor/marks/revision changes never rebuild them; windowed v2 active
  listings build only viewport-window rows lazily and bound `listing.entries`
  to the aligned window subset with additive `entries_total`/`entries_start`/
  `entries_hidden`/`entries_backup`/kind counts (legacy v1 stays full and
  byte-compatible). `dir-latency-check.mjs` covers 5k-entry windowed payload
  bounds, watcher/cache invalidation, selection metadata and navigation timing.
  Todo 031 adds `dir_async.go` (`dir.go`/`dir_place.go`/`fileops_confine.go`):
  bounded synchronous directory probe (512 entries/2 ms) then one background
  worker for large listings; `open-dir`/`dir`/`goto-home` navigation ops plus
  `close-buffer`/`restore-save` queue in arrival order behind one pending read
  (bound 64, `queue_full` no-mutation overflow), while typing/Code/scroll/
  state/lifecycle stay responsive. Large `@home` listings use the same bounded
  probe/worker path (including `goto-home`/`open-dir @home`/refresh/reveal/
  visibility) with fixed alias paths and no absolute-home leakage. `lifecycle`
  exposes additive `dir_async:{pending,queued,queue_bound,watch_refreshing}`;
  worker cancellation and close cleanup are joined; `fstatatNoFollow` avoids
  per-entry openat/fstat and per-entry buffer allocation in the listing hot
  path. `dir-latency-check.mjs` and `service-responsive-check.mjs` cover
  large-tree nav/queue/watcher/stream/large-file responsiveness; canonical/
  legacy payload parity is covered by the suite checks (`protocol-v1-check.mjs`,
  `dir-latency-check.mjs`, `windowed-view-check.mjs`).
- `dir_watch.go` / `file_watch.go` — todo 031 adds async/coalesced large-listing
  watcher refreshes, throttled quick top-level polls (2 s cap, 4 s idle backoff)
  and full-scan idle backoff (30 s cap) for unchanged large/deep trees with
  change-triggered reset, plus additive watcher/file-watcher `stats` in
  `lifecycle` (`full_scans`/`quick_checks`/timings/entries, file `scans`/
  `paths_stat`/`publishes`/`last_scan_ms`). Pane-attached scope, nested-change
  detection, coalesced one-publish updates, stale-mark pruning and
  `file_changed_on_disk` semantics are unchanged; unchanged/idle ticks publish
  and log nothing.
- `service-responsive-check.mjs` — todo 031/049 focused concurrent-load check:
  large 5k+ Dir open/up/back/refresh/move/select per-action p50/max and
  concurrent typing/status loop-stall samples, async open-dir while typing a
  live editable buffer and streaming Code SSE deltas, additive `lifecycle`
  `dir_async` pending/queued fields, bounded window payloads, deterministic
  queued-move/final state, idle watcher no-churn soaks on both the large flat
  root and a 40x10x100 deep tree with scan/CPU/RSS/publish-count bounds and
  file-watcher cadence bounds, stream CPU/RSS/publish/payload metrics,
  large-file open stall, and secret/work-path non-leak; `--bench` reports
  metrics without new-assertion gates and is baseline-compatible (does not
  require 031-only `dir_async` fields). The before/after measurement protocol
  and results live in `RESPONSIVENESS.md`.
- `home.go` — runtime HOME alias for `goto-home` (`A-g h`): canonicalizes
  HOME (rejecting symlinks/missing/non-dirs/control bytes), exposes it only as
  `@home` with Dir `~` titles/paths, and keeps it ephemeral/absent from
  restore while reusing the bounded-root file/list/save helpers. Large HOME
  listings use the bounded probe/async worker path from `goto-home`, `open-dir
  @home`, refresh, reveal and visibility toggles; `TestDirAsyncLargeHomeOpenRefreshResponsiveAndConfined`
  covers pending typing/status responsiveness, final listing correctness,
  alias validation/non-leak and clean worker shutdown.
- `goto_definition.go` — Trich-like `goto-definition` (`A-g d`) adapter and
  `TAGS.mjs`/classic `tags`/`TAGS` parsers (all tag fields: name/path/pattern/
  kind/line/col/scope/scopeKind/_type/role/end range) with bounded 8 MiB tag
  and 4 MiB source reads, literal-first pattern matching with regex fallback,
  dotted-name fallback heuristic, and todo 075 path-attempt semantics (absolute/
  `..`/symlink/outside-root tag targets succeed when the OS permits; invalid
  syntax is `tag_path_escapes`; unreadable/missing targets are structured
  errors).
- `symbols.go` — todo 066 layered symbol provider contract and cached async
  Tags++ provider: active-root discovery (`root-0` work root + validated
  configured profile roots sorted by canonical path, root-qualified safe
  paths), per-context parsed tag cache keyed by file identity/stat/size/mtime/
  content hash with invalidation and warm hits, dependency/include-aware
  multi-root candidate ranking/dedupe/confidence/candidate ids, scope/kind/
  comment-aware column resolution, async `definition`/`symbol-at-point`/
  `symbol-cancel` handlers with shared `symbol-N` query ids, cancellation,
  timeout, concurrency bound 4, `content_revision` stale checks, structured
  provider statuses/limits, and additive legacy `goto-definition` mapping
  (exact legacy fields on unambiguous open; `status:"ambiguous"` with ranked
  candidates and no `seq` bump on duplicates). Queries run on bounded workers
  off the serialized loop; tag parsing/index lookup never blocks editor input.
- `symbols_test.go` — Go tests for tag fields/scope-kind/columns/classic tags,
  multi-root gvmd+gvm-libs definition/declaration ranking and candidate_id
  selection, cross-root include resolution, large tag cache cold/warm/
  invalidation performance, outside-root/absolute/`..`/symlink attempts and
  OS/structured errors, role denial, token/secret non-leak, legacy parity,
  ambiguity, async cancel/timeout/concurrency/stale behavior.
- `symbol-index-parse.go`, `symbol-index-parse-{c,go,javascript,py}.go`,
  `symbol-index.go`, `symbol-index-query.go`, `symbol-index-origin.go`,
  `symbol-index-service.go` — todo 067 pure-Go stdlib live syntactic index
  provider (SYMBOLS.md §5/§6 option 1; no cgo, helper process, syntax archive
  link, or new runtime dependency): deterministic lexers + C/Go/JS/TS/Python
  declaration/prototype/macro/field/parameter/scope/import/reference
  extraction with comment/string masking; multi-root discovery with skip
  rules/caps, incremental per-file disk stat/hash updates and pruning,
  unsaved open-buffer overlay shadowing/revert/close, watcher coalescing,
  scope/import/same-file/root-aware ranking, bounded/cancellable definition/
  references/workspace-symbol query workers, and owner-only `0700`/`0600`
  hashed per-context cache under `$XDG_CACHE_HOME/trich/symbols` (versioned
  schema/provider/parser keys, atomic temp+fsync+rename, 16 MiB file/64 MiB
  directory bounds, corruption/version fallback cold rebuild, never in
  restore/state, no absolute paths/source/secrets; todo 070 adds additive
  `symbols.cache.enabled` disable (in-memory only, no cache dir), bounded
  stale-temp cleanup/oversized corrupt file removal, and safe count-only
  `symbol_index` lifecycle status).
- `symbol-index_test.go` — todo 067/070 Go tests: C/Go/JS/Python parser/scope/
  import/reference fixtures, multi-root gvmd+gvm-libs ranking, duplicate names,
  scope/shadowing, unsaved overlay/revert/close, external create/modify/
  rename/delete and skip rules, references/workspace-symbol filters/limits/
  truncation, parent-root variant, outside-root/absolute/`..` attempts,
  unnamed-buffer handling, role denial, cache warm load/corruption/version
  mismatch/owner-only permissions, cache-disable/lifecycle/cleanup counts,
  TAGS fallback, cancel/timeout/cold-build perf.
- `symbol-index-check.mjs` — stage 58 service check against the built binary:
  live index multi-root jumps, omnisearch fixture expected-workspace-symbols
  snapshot (`symbols-omnisearch-fixture`), unsaved buffer overlay/reload,
  references/workspace-symbol filters/limits, external watcher incremental
  updates, vendor/binary/large skip rules, TAGS fallback, outside-path/secret/
  role denial, cold/warm/incremental/cache-warm perf and RSS metrics,
  corruption rebuild, cache-disable/lifecycle (`symbols-cache-disable-lifecycle`),
  timeout/cancel/concurrency, and clean shutdown.
- `lsp_config.go` / `lsp_client.go` / `lsp_provider.go` — todo 069 opt-in
  host-authorized LSP tier: profile option parsing (`symbols.lsp` enabled/
  servers/id/timeouts/RSS/roots/safe env; `symbols.providers` tier enable/
  disable subset preserving `lsp > index > tags > fallback`), explicit
  absolute command/argv validation and PATH/shell-injection rejection, filtered
  env, lazy per-root process group spawn with JSON-RPC framing bounds,
  initialize/capabilities/definition/references/workspace-symbol, versioned
  didOpen/didChange unsaved snapshots, request ids/cancel/timeout, crash/
  timeout/backoff/restart-cap/RSS/idle-stop, graceful shutdown+SIGKILL group
  cleanup, URI/path mapping under 075 attempt policy, candidate mapping/enrich/
  ranking/provenance, host-token/stdio authorization and hello `symbol-lsp`
  capability, lifecycle status counts; todo 070 adds profile option
  `symbols.cache.enabled` (bool default true), safe `symbol_index` lifecycle
  counts, cache stale/prune cleanup, and option/default/reset coverage in
  `lsp_test.go`/`symbol_index_test.go`; `lsp_test.go` Go unit/mock service
  tests.
- `fixtures/mock-lsp/server.mjs` — test-only deterministic stdio JSON-RPC mock
  LSP fixture (`ok`/`empty`/`unsupported`/`hang`/`crash`/`deny`, optional
  pid/child-pid/env-out/stderr harness) documented in `fixtures/mock-lsp/README.md`.
- `symbol-lsp-check.mjs` — stage 60 service check against the built binary:
  unconfigured/lazy-startup/perf, configured host mock definition/references/
  workspace-symbol merge/dedupe/`also_from`, unsaved didOpen/didChange overlay,
  empty/unsupported/deny/crash/hang/missing-command fallback timings, whole-
  query timeout/cancel, restart/backoff cap, RSS cap, idle stop, outside-root/
  symlink/absolute path attempts, agent socket default-deny (no spawn),
  configured host socket `host_token` allowed, env/stderr/token/secret/path
  redaction, process-group/SIGTERM cleanup, and measured latency metrics.
- `lsp-real-smoke.mjs` — optional documented real-server smoke using
  `/usr/bin/clangd` (Debian clangd 14.0.6 present here): `node
  logic-go/lsp-real-smoke.mjs` (not wired into `test.sh`).
- `symbols-check.mjs` — stage 56 service check against the built binary:
  multi-root gvmd+gvm-libs, ambiguous picker candidates, stale tag invalidation,
  read-only role denial, legacy goto parity, and large-file cold/warm/
  invalidation timing.
- `goto_test.go` — Go service tests for `@home` browse/open/edit/save/restore
  plus outside-path attempts, invalid HOME rejection, `TAGS.mjs` and classic
  `TAGS` lookup, dotted-name resolution, missing/no-tags/no-word/Dir errors,
  and outside/absolute/symlink tag target attempts.
- `dir_file_ops.go` — `dir` metadata/link actions on path attempts (including
  absolute/`..`/symlink/outside-workspace targets): `chmod` (1-4 digit octal
  plus Electron/coreutils symbolic grammar with umask/class copy/X/s/t
  semantics), `touch` (existing file/dir atime+mtime now), and `link` (symlink
  creation to attempted target) through descriptor-relative fds with structured
  errors and no mutation on failure.
- `dir_file_ops_test.go` — chmod grammar table and Go service tests for
  chmod/touch/link success/modes/errors/OS-denied invalid paths/stale
  base_seq/read-only/token non-echo.
- `opencode.go` — M3-T6/M4-T1 opencode adapter interface, deterministic fake
  fixture adapter and v2 event translation (sessions/subagents/text/reasoning/
  tools/inbox/permission/question/form/errors) into external views/rows/actions;
  M4-T1 extracts tool file path/line and renders diff rows (`diff-add`/`diff-del`/
  `diff-context`) with `open-file` row/surface actions. Todo 025 tracks per-part
  mutation/text generations and tool-file population only for touched parts so
  external row caches are invalidated per actual content change. Subagent tool
  calls render Bred's `Task: <desc> (<agent> agent)` line with lane-state mark
  mirrored from child status updates (`◌`/`✔`/`✘`/`▪`), seed the child's first
  user prompt from the tool `prompt` input without duplicating later inbox
  delivery, and retain tool names across progress/success/failed events that
  omit `name` (`subagent_rows_test.go`).
- `internal/opencodehttp/opencode_http.go` — M3-T6/M4-T1 stdlib opencode v2 HTTP/SSE adapter:
  `GET /api/event` SSE, `GET /api/session` discovery + `/message` history
  (paginated via `limit=200` + opaque `cursor.next` up to 64 pages/12,800
  messages, deduped by id, so sessions over 100 messages keep every prompt and
  reply across reattach/restart), `POST /api/session/<id>/prompt` (`delivery:"queue"|"steer"`),
  `/interrupt`, `/permission/<rid>/reply` (`{decision}`), `/form/<fid>/reply`
  and `DELETE /form/<fid>`, `/question/<rid>/reply|reject`; Basic/Bearer/raw
  auth from `--opencode-token-env` only; fresh workspace discovery and async
  restored-session reattach. Start/StartRestored best-effort fetch the model
  catalog and emit internal `adapter.model_limits` so live Code views learn
  `limit.context` up front (Code under-bar context % works before opening the
  model picker); a cold/empty catalog is retried with bounded backoff and
  later session events trigger another pass, and the service updates existing
  views in place when the event arrives. Picker/config `ListModels` keeps its
  256-row bound, while context-limit harvesting reads the full sanitized
  response (real catalogs can put ollama/goat models past index 256).
  History replay also emits `session.step.ended` for assistant messages that
  carry `tokens`, so existing/restored Code views show usage and context %
  before a new message is sent. Validated against real opencode v2.4.4 local
  server process (`m4/real-smoke.mjs`) and mock v2 server
  (`m4/check.mjs`); real Docker container gap documented in
  `m4/README.md`.
- `view_ops.go` — M3-T6 semantic op handlers (`open-file`, `focus` including
  explicit `pane` + view targeting, compatibility `tab` op returning structured
  `unsupported`/`reason:"tabs_removed"`/`no_mutation:true` for every action
  with no seq bump/publication after normal role/base_seq preconditions, no
  multi-tab semantics; `tab_close_test.go`/`add_tab_test.go` cover this plus the
  single-root no-bar layout and startup Dir), view-scroll targeting the pane
  showing the view in the single root (Code external-stream panes pin/follow
  the transcript end while at bottom, unpin when scrolled up, re-pin at the end,
  and prompt/steer jumps to the end; newly shown Code views start pinned while
  restored panes keep their saved scroll while external history reattach is
  pending and seed the pin from the real transcript once it attaches), `history` per pane,
  `close-buffer` (Trich `close buffer`: remove an editable buffer and all of
  its views, or a Dir listing view and its path/watch indexes, plus pane
  layouts/history, focus and MRU ring entries; other live views get
  deterministic ring/stable fallback without blanking panes, while closing the
  truly last remaining buffer/view keeps the safe `last_buffer` refusal;
  legacy blank 0-tab restore areas normalize to the blank implicit single area;
  structured `unsupported_view_kind` no-op for Code/output/special views and
  `view_not_found`/`conflict` no-mutation errors; `close_buffer_test.go` covers
  inactive/multi-view/split/last-buffer and Dir/last-Dir behavior,
  other-buffer preservation, restore round-trip, errors, non-editable and
  read-only safety), `pane`, `history`, `view-scroll`, Code prompt/steer/
  interrupt/permission/question adapter forwarding) and non-editable
  `read_only_view` guards.
- `warm.go` — M3-T4 warm start: build/version key (`BuildKey`, injected by
  wrapper/Makefile `-ldflags -X trich.BuildKey=v1-<hash>`), bounded version-keyed
  standby pool (`--service pool`, pool control Unix socket, one-shot standby
  handshake/activation, stale/mismatched pool/socket cleanup, per-context
  activation handoff with fresh runtime dir/token/socket/workspace/state),
  `service.pid` safe cleanup, and optional `TRICH_STAGE_FILE` startup stage marks
  for breakdown benchmarking.
- `restore.go` — M3-T5 restore schema/loader/atomic writer (`trich-restore`
  v1; todo 068 profile-root-aware restore accepts canonical work-root-relative
  leading-`..` safe paths inside active profile roots and revalidates them on
  load without persisting root config/absolute paths), todo 111 per-view/entry
  transactional salvage (stale absolute listing paths inside workspace/profile
  roots repaired to canonical relative paths; outside/escaping/alias/symlink
  paths and invalid views skipped/dropped without acceptance/following;
  malformed listing/processes fields repaired to safe defaults; layout/panes/
  implicit tab record/focus/current-buffer/ring/domain refs repaired with
  deterministic fallback view/implicit record; safe bounded `restore_salvage`
  diagnostics; whole-file structural failures still exit `2`; `--no-restore`
  fresh-start recovery), canonical single implicit area layout record
  (`layout.tabs[0]` only, `active_tab_index:0`, `tab_bar_hidden:true`) plus
  deterministic migration of legacy multi-tab `layout.tabs[]`/per-pane-tab
  files to the single root (other-tab views preserved detached in the ring) and
  legacy 0-tab blank normalization, editable buffer/layout/focus/history/scroll +
  external refs/UI state restore/validation, context/domain identifier refs,
  `restore-save` handler, and asynchronous reattach control (fixture replay filtering, pending/
  attached/error transitions, timeout/unreachable attention).
- `fixtures/opencode-session.events.jsonl` — deterministic fake-opencode
  event fixture: main Code session, subagent lane, prompts/tool output,
  permission request, question form.
- `cmd/trich-service/main.go` — CLI (`run`, `--protocol stdio|socket [--protocol-version 0|1]`,
  `--service stdio|socket|pool`, `--runtime-dir`, `--socket`, `--pool-dir`,
  `--pool-size`, `--token-file`, `--token-env`, `--role`,
  `--subscribe-queue`, `--response-queue`, `--opencode-fixture`,
  `--opencode-url`, `--opencode-token-env`,
  `--version`, `--help`; internal `--standby`) and usage/exit codes.
- `PROTOCOL.md` — exact v1 envelope/ops/view/subscription/audit spec and
  legacy compatibility notes.
- `PROCESSES.md` — normative contract for the built-in `top` process monitor
  (`processes` surface kind, `top`/`processes` ops, deterministic sampling
  lifecycle, host-window visibility/redaction boundary, fixture procfs layout,
  restore rules, additive trich attribution overlay §1.5, read-only row detail
  overlay §1.6, host-window-only safe actions/capability §2.2, and acceptance
  scenarios; todo 058/062/063).
- `processes.go` / `attribution.go` / `process_detail.go` /
  `process_actions.go` — `top` surface state, bounded procfs sampler, safe
  read-only row detail payload, host-window-only `process-actions` capability
  and owner-approved safe actions (focus existing own Code view/open bounded
  own log metadata) plus structured denials/stale/out-of-scope/unsupported
  checks; no destructive process-control code path. The read-only safe-metadata
  trich attribution reader covers services, host windows, container/cgroup,
  agent/session refs; unknown PIDs fall back to `other`; owner-only/non-symlink
  metadata whitelist only.
- `SYMBOLS.md` — normative contract for layered symbol navigation
  (`symbol-at-point`/`definition`/`references`/`workspace-symbol`/
  `symbol-cancel`), multi-root profile-root workspace, providers/cache,
  pure-Go v1 engine decision, host-authorized LSP boundary, omnisearch
  handoff, and acceptance scenarios (todo 065; updated by 067/068/069/070).
- `OMNISEARCH-HANDOFF.md` — todo 070 concrete omnisearch handoff: stable
  headless query surface/fields, internal `SymbolProvider` seam, deterministic
  gvmd+gvm-libs fixture snapshot contract, reproduction commands, security
  boundary and non-goals (no omnisearch UI).
- `trich-service` — executable wrapper that runs `go build` on demand (when
  the binary is missing or sources are newer) and executes the binary.
- `Makefile` — `build`, `test`, `clean` targets (builds the service, launcher,
  profile CLI helpers and host CLIs including `trich-contexts`/`trich-build`).
- `protocol-check.mjs` — legacy v0 protocol-session checks for
  `open-edit-save` and `search-forward` (direct-vs-protocol canonical
  state/frame, workspace bytes, point, error probes, contract check).
- `protocol-v1-check.mjs` — M3-T1 v1 checks: hello/version negotiation, id
  echo, seq monotonicity, `base_seq` conflict no-op, subscribe
  `since_seq`/coalescing, audit isolation, legacy v0 compatibility, and
  canonical `.state`/`.frame` byte-parity vs the C baseline.
- `warm-launch.mjs` — M3-T4 warm launcher/pool client module + CLI: connects to
  a pool control socket, sends `activate` with the build key and context
  paths (never tokens/secrets), bypasses stale/mismatched/empty/failed pools,
  and falls back to a cold detached `--service socket` spawn; prints one JSON
  summary `{mode:"warm"|"cold", socket, runtime_dir, token_file, pid, ...}`.
- `warm-check.mjs` — M3-T4 checks + bench: warm activation from standby,
  two-context isolation, version-key mismatch bypass/stale cleanup/dev bypass,
  empty/missing/crash/standby-failure/token-env cold fallback, cleanup/no leaks,
  context survival across pool exit, memory/idle-CPU/host-load checks, and
  5-run cold/warm/restore medians + cold stage breakdown.
- `service_test.go`, `socket_test.go`, `warm_test.go`, `saveas_test.go`,
  `file_watch_test.go` — Go unit tests: deterministic slow-subscriber
  nonblocking with injectable blocking transport/queue bound, view-row parity
  with frame, audit sanitization, bounded socket response queue
  nonblocking/overflow, role matrix, warm build-key usability/mismatch/
  token-env rejection, minimal standby env, save-as/revert-buffer new/
  overwrite/path-attempt/binary/role/Code/Dir/reload/point/undo/missing-file/
  legacy+windowed coverage, and open-file watcher/save-conflict guard
  baseline/flag/overwrite/restore/symlink coverage.
- `socket-check.mjs` — M3-T3 socket checks: 0700/0600 modes, missing/wrong
  token rejection + close, read-only/edit/command capability matrix and
  default-deny shell/LSP/inject, path-access attempts (outside/absolute/`..`/
  symlink allowed with OS errors; syntax-invalid rejected), multi-client
  broadcast + window/agent conflict no-op, slow paused subscriber coalescing,
  disconnect survival/reconnect, role ceiling, explicit `lifecycle`
  quit/`quit`, SIGTERM cleanup, stale/non-socket safe handling, token never in
  logs/state/frame/view.
- `unified-check.mjs` — M3-T6 deterministic stdio + socket checks: fixture
  Code/subagent identity/status/parts/tool output/prompt/permission/question,
  generic rows/cells/actions, single-area layout/focus/pane split/history/scroll
  including removed tab no-ops and duplicate split retention with surface/scroll targeting,
  Code -> file@line -> edit/search/save -> split -> return, external/listing
  read-only rejections (`read_only_view`), Code semantic ops through the
  adapter, role/capability denials, Dir list/move/select/enter/up/back/filter/
  sort/open + external create/delete/change refresh, multi-client consistent
  `seq`/events, detach survival, lifecycle adapter status/quit cleanup, token
  leak check, and canonical state/frame contract validation.
- `restore-check.mjs` — M3-T5 restore/reattach checks: save/load schema, atomic
  `0600` file, deterministic saves, no token/secret leak, whole-file malformed
  restore rejection (`exit 2`), per-view/entry salvage E2E (synthetic stale
  absolute listing view + valid editable buffer over socket ready, safe
  diagnostic/status, canonical resave/reload, `--no-restore` recovery of bad
  whole file), modified/unsaved buffer + point/mark/scroll + split
  pane/tab/focus/history restore including duplicated split view/active-pane/
  focus preservation, restored first frame before async Code
  reattach, subscriber update/`seq`/audit, main+subagent live reattach,
  early steering + editor open/edit/save, after-attach steering/file
  open/edit/search/save + contracts, missing fixture session + unreachable HTTP
  error attention, mock HTTP/SSE reattach + steering, multi-client roles/auth,
  4-context isolation + context-id/schema-version gates, and 5-run medians for
  restore first frame, Code attach/reattach, usable agent context and
  open/edit file.
- `opencode-code-config-check.mjs` — M8-T23 `code-config` checks: fixture
  agent/model catalogs, `build`/`planner`/model/variant switches, selected
  event state updates, per-session isolation, validation/no-mutation errors,
  create-with-model sequencing (validated before create; default `agent:"planner"`
  unchanged; container+model rejected), restore present/absent additive fields,
  role/no-adapter/no-session gating, and mock opencode v2 HTTP checks for exact
  `GET /api/agent`/`GET /api/model` paths/query/auth, `POST
  /api/session/<id>/agent|model` bodies, variants parsing, 400/404/503
  structured errors, and token redaction/non-leak (with `code_config_test.go`
  unit coverage for catalog bounds/sanitization, fixture switches/events,
  attach metadata/history, HTTP paths/bodies/auth/errors/timeouts/redaction).
- `man-check.mjs` — focused `man`/`man-cancel` service checks via stdio and
  Unix socket with real and fake `man`: installed page read-only allowed,
  plain text/sections/links, seq/view/restore untouched, missing/unsafe/
  ambiguous structured errors with no paths, caps/timeout/cancel/disconnect
  cleanup, filtered env and no secret leakage.
- `vc-check.mjs` — todo 039 focused VC/Git service checks via stdio and Unix
  socket with real git fixture repositories and a fake slow git wrapper:
  read-only `vc` info/status/log/diff allowed, branch/HEAD/upstream/remote-name
  summary without URLs/credentials, hunk/open_line fields, staged/unstaged/
  untracked/binary/empty-repo/non-git/absolute/nested path attempts, caps and
  bounded output, read-only mutation denial plus edit-role `unsupported`
  no-mutation, stale `base_seq` conflict, invalid request/path errors without
  input echo, timeout/cancel/concurrency/disconnect cleanup, token/secret/
  stderr non-leak and service survival after client disconnect.
- `dir-fileops-check.mjs` — stdio/socket Dir chmod/touch/link checks: mode
  success/denials, watcher baseline/status interaction, stale `base_seq`
  no-op, symlink/path/control/missing errors, read-only role denial, canonical
  state/frame unchanged, and no capability-token/secret leaks/cleanup.
- `editkeys-check.mjs` — Electron-Bred edit keys/commands checks: stdio v1
  key + command flows for `A-d`/`A-Delete`/`A-Backspace`/`A-BS`/`A-c`/`A-l`/
  `A-u`/`A-t`/`C-x t`/`A-=`/`C-A-a`/`C-A-e`, bounded `delete-word` clipboard
  payloads, UTF-8 byte offsets/mark mapping, undo/redo/dirty/save, count/top
  non-mutation, windowed `content_revision` stability, read-only role and Dir
  `read_only_view` no-`seq`-bump denials, agent-cli semantic edit-key commands
  and validation, canonical contract checks, and C baseline byte parity on
  existing fixtures.
- `shell-check.mjs` — native shell command in buffer/compile runner, persistent interactive shell (`shell-open`/`shell-input`) and
  run-this-line/region/code source checks (bounded async output/exit/caps/
  timeout/cwd, mark/range/fenced/inline sources, read-only denial, editable
  transient shell/compile output buffers with point/mark/apply/undo/view-point/
  not_file_buffer save denials and rerun reset, restore and secret non-leak,
  windowed/legacy views, agent-cli pass-through; Go unit tests in
  `shell_test.go`/`interactive_shell_test.go`/`runline_test.go`/
  `output_buffers_test.go`).
- `oracle-flow.mjs` — oracle-bridge-equivalent field checks for the three
  recorded M0-T1 flows (`open-edit-save`, `search-forward`,
  `open-file-prompt`).
- `test.sh` — full verification: build wrapper, Go unit tests, compile C
  baseline into a temp dir, scenario byte-parity + contract checks, failure
  parity, legacy v0 and v1 protocol sessions/raw transcript parity, oracle
  flows, temp-workspace cleanup, agent CLI demos, M3-T6 unified checks, M3-T5
  restore checks, and M3-T4 warm standby/isolation/fallback/cleanup/metrics
  checks, plus todo 039 `vc-check.mjs` VC/Git read-service checks (stage 57) and
todo 067 `symbol-index-check.mjs` live pure-Go symbol index checks (stage 58),
and todo 069 `symbol-lsp-check.mjs` opt-in LSP provider mock/security/fallback/
lifecycle/perf checks (stage 60; optional `lsp-real-smoke.mjs` with clangd).

### Todo 070 symbol navigation quickstart, workspace recipe, options, and security

**Options/config (existing profile option layers).** Static option layers are
`defaults < global opt < global init < profile opt < profile init`; explicit
CLI flags still win, and deleting a key with `trich-profile opt delete KEY`
resets to the lower layer/default. Symbol options are accepted in
`profile-config.json` `options` and the profile/global opt stores:

```sh
# Provider enable/order (default all four; fixed relative order preserved)
trich-profile --profile Work opt set symbols.providers '["lsp","index","tags","fallback"]'
trich-profile --profile Work opt set symbols.providers '["index","tags"]'  # disable lsp/fallback
trich-profile --profile Work opt delete symbols.providers                 # reset defaults

# Persistent index cache (default true; false = in-memory only, no cache dir)
trich-profile --profile Work opt set symbols.cache.enabled false
trich-profile --profile Work opt delete symbols.cache.enabled

# Opt-in LSP server config (disabled/no spawn unless explicit + host-authorized)
trich-profile --profile Work opt set symbols.lsp.enabled true
trich-profile --profile Work opt set symbols.lsp.servers \
  '[{"id":"clangd","languages":["c"],"command":"/usr/bin/clangd","args":["--log=error"],"idle_stop_ms":60000}]'
```

`symbols.providers` (alias `symbols.order`) only enables/disables tiers while
keeping the normative `lsp > index > tags > fallback` order; unknown entries
are ignored and an unusable list falls back to the all-enabled default.
`symbols.lsp`/flat `symbols.lsp.*` validation is in `lsp_config.go`
(`symbols.lsp.enabled` default false, max 16 safe servers, explicit absolute
command, argv-only args, safe env allowlist, bounded timeouts/RSS; invalid
entries never spawn). `symbols.cache.enabled` (or
`symbols.cache: {"enabled": bool}`; flat wins) disables cache read/write and
directory creation, keeping the index in memory only. Note: the shared option
schema (`bin/trich-option-schema.mjs`/`option_schema.go`, owned by the parallel
option/top card/lead) does not yet list symbol keys; until those entries land,
unknown keys remain allowed and preserved by `trich-profile`, while the Go
parser validates/defaults them safely. Proposed schema entries to add there:
`symbols.cache.enabled` (`bool`, static default `true`, source
`logic-go/lsp_config.go`), `symbols.providers` (`array`, static default
`["lsp","index","tags","fallback"]`, source `logic-go/lsp_config.go`),
`symbols.lsp.enabled` (`bool`, default `false`, `dynamic: true`, source
`logic-go/lsp_config.go`; dynamic so the default is not materialized and
lifecycle `configured` stays false unless configured), and optional
`symbols.lsp` (`struct`, no static default, source `logic-go/lsp_config.go`)
for top-level shape validation; keep server/tier details validated by the Go
parser/unknown-key preservation.
Index limits (`max_files`/`max_symbols`/64 MiB estimate/16 MiB file/64 MiB
dir cache) and the v1 language scope remain contract-fixed in `SYMBOLS.md`
§5/§6 (no unapproved overrides); provider-tier disable covers the approved
index/tags/fallback enable/disable knob. Cache stale/prune/cleanup behavior:
per-context SQLite cache DBs (`<context>.db`, meta + per-file rows, incremental
upserts/deletes) replace the legacy whole-file JSON cache; corrupt/version-
mismatched/oversized regular cache files and legacy `.json` caches are removed
safely (no symlink follow), stale temp files (>1 h) and over-budget LRU context
files are pruned deterministically, deleted/renamed entries are pruned from the
index and next cache write. `lifecycle action:"status"` exposes additive safe
`symbol_index:{active,revision,files,symbols,bytes_scanned,truncated,
cache_enabled,cache_warm,cache_removed,skipped?}` counts only — no absolute
paths, option values, query text, or source/secrets.

**Profile roots workflow for gvmd + gvm-libs (cross-repo navigation).**
1. Create a profile declarative `init.json` (preferred; parsed as JSON, no
   Node) in the profile dir:

   ```json
   {"schema":"trich-init-input/v1","roots":["/abs/path/to/gvm-libs"]}
   ```

   A profile binding for `C-c w` -> `workspace symbols` / `C-c f` ->
   `find references` can be added in `bindings` if desired.
2. Generate the effective service/host config:
   `node bin/trich-profile-config.mjs --profile Main --profile-dir DIR --json`
   (or `trich-profile-config --profile Main --profile-dir DIR --json`) and pass
   the resulting `trich-init/v1` JSON via `--profile-config FILE` to both the
   context service and `trich-host` (the launcher does this automatically for
   the active profile).
3. Launch/open the context with work root `.../gvmd`. Active roots display as
   `root-0` / `root_path "."` (gvm-libs root is `root-1` /
   `root_path "../gvm-libs"`); candidate/open/save/restore titles and paths are
   safe work-root-relative paths (`../gvm-libs/src/foo.c`, never absolute root
   paths). The `gvmd_gvm-libs` fixture reproduces this layout
   (`logic-go/fixtures/symbols/gvmd-gvm-libs/`).
4. Use `A-g d` / `goto definition` on `foo` in `src/main.c` (cross-root
   `../gvm-libs/src/foo.c` definition, declaration `../gvm-libs/include/gvm/base/foo.h`),
   `workspace symbols` (`A-x`/command/script/profile, unbound by default) for
   `foo`/`dup_fn` (duplicate candidates across both roots, picker/preview),
   and `find references` (`include_declaration` toggle) for `foo`; open/edit/
   save across roots, `history back` returns to the origin view; `restore-save`
   persists canonical safe relative paths and `--restore-file` revalidates
   them against active profile roots. Service/agent headless equivalents:
   `definition`/`references`/`workspace-symbol`/`symbol-at-point` ops and
   `agent-cli/symbols-demo.mjs`.

**Provider coverage, fallbacks, determinism, and security boundary.** Tiers
run in fixed order `lsp` (opt-in host-authorized) > `index` (pure-Go stdlib
live syntactic index: C, Go, JS/TS best-effort, Python; unsaved overlays,
incremental watcher updates, owner-only cache) > `tags` (cached multi-root
`TAGS.mjs`/`tags`/`TAGS`) > `fallback` (bounded textual scan tier; v1 keeps
the built-in fallback tier disabled and reports `unavailable/disabled`).
Unsupported languages/no-index results fall through to cached tags; provider
errors/timeouts/crashes fall back within the query deadline with safe
`providers[]` statuses (`partial` when a merged source failed), while
cancellation never falls through. Candidates are deterministically ranked/
deduped with `also_from` provenance and stable content-derived ids; identical
snapshots/fixtures produce byte-identical normalized candidate JSON and
`query_id` sequences (`elapsed_ms` excluded from comparisons). Active/profile
roots are default search/index bases, not security allow-lists: live path
attempts follow todo 075 (OS permissions, mounts, and container mount policy
decide; invalid syntax/control/drive paths rejected; normal OS errors returned
without content/secrets). Responses/views/restore/logs/cache use safe
work-root-relative paths and never include absolute roots, option values,
queries, source text/comments/literals, tokens/secrets, or LSP
argv/env/stderr; LSP remains disabled by default and host-authorized only
(agent/container clients get `denied/not_host_authorized`, never spawn); no
index/cache/LSP work occurs at startup/warm/restore when symbols are unused.
`trich-profile` option stores are owner-only (`0600`/`0700`) and never store
secrets. See `PROTOCOL.md` for option/lifecycle details,
`host-wayland/README.md` for host keys/commands/recipe, and
`OMNISEARCH-HANDOFF.md` for the stable omnisearch handoff surface.

**Bench evidence.** Reproducible path/token-free numbers and provenance live
in `bench/SYMBOL-NAV.md` and `bench/results/symbol-bench.json`; generate with
`node bench/symbol-bench.mjs --json bench/results/symbol-bench.json` and
validate with `node bench/check-symbol-provenance.mjs` (see the bench doc for
exact fixture/provenance/command details).

### Todo 069 opt-in LSP provider measured numbers (this worktree, shared host)

`make -C logic-go test` historical measurement (full 60/60 stages, `--jobs 6`
at the time; direct default is now `--jobs 3`, todo 113)
measured `symbol-lsp-check.mjs`: unconfigured hello 4 ms / query 10 ms; lazy
configured hello 5 ms (no spawn until first symbol query); first LSP spawn+
definition 71 ms; warm mock definition p50 6 ms / max 10 ms; fallback empty
107 ms, unsupported 84 ms, deny 94 ms, crash-init 100 ms, crash-request 862 ms,
hang-init 707 ms, hang-request 588 ms, missing explicit command 16 ms;
whole-query timeout 122 ms; cancel 121 ms; restart/backoff cap spawns=3
(initial + 2 restarts); RSS-cap fallback, idle stop (1 s), process-group
grandchild cleanup, agent socket no-spawn denial, host-token socket allow and
SIGTERM cleanup all PASS; no leftover processes/temp dirs. Optional real-server
smoke `node logic-go/lsp-real-smoke.mjs` PASS with
`/usr/bin/clangd` (Debian clangd 14.0.6, definition 142 ms, provider
`used/ok`, 1 candidate). Full `make test` timing in that run: 60/60 stages
PASS, total wall 31.85 s (slowest existing stages 53/53 13.6 s, 38/40 12.5 s,
2/40 Go shards 9.7 s, 36/40 9.0 s, 60/60 7.8 s). Numbers exclude
`elapsed_ms` from deterministic comparisons and carry no paths/secrets.

## Toolchain / build

Go 1.27.5 is provisioned at `/home/matt/tools/m2/go/bin/go` (not on PATH by
default). The wrapper and Makefile default to it; override with `GO=...`.

```sh
make -C logic-go build
logic-go/trich-service --help

# or explicitly:
GO=/path/to/go make -C logic-go build
```

`make -C logic-go build` builds every command (including `trich-opencode`)
in one `go build -o $(OUT_DIR) ./cmd/...` grouped-target invocation.

`go build` uses `GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1` (small cgo
`libsqlite3` wrapper for read-only opencode session-store listing/backup) and writes the
service binary to `logic-go/.build/trich-service`, the Go
launcher binary to `logic-go/.build/trich` (both gitignored) and the other
host CLI binaries under `logic-go/.build/` (including `trich-contexts` and
`trich-build`) from `./cmd/trich-service`, `./cmd/trich`, and the remaining
`./cmd/*` entrypoints. No network access or
downloaded modules are required. The daily `bin/trich` POSIX
wrapper execs the prebuilt launcher directly when fresh and rebuilds it (same
build key flags) only when missing or older than launcher sources/Makefile.
Both the wrapper and Makefile inject the build/version key
`-X trich.BuildKey=v1-<hash>` where `<hash>` is sha256 of the
Go toolchain version, `go.mod`, and all non-test `*.go` sources recursively
(24 hex chars); `trich-service --version` prints `build_key=... protocol=1
warm_pool_protocol=1`. A raw `go build ./cmd/trich-service` without the
wrapper/Makefile keeps the default `build_key=dev`, which refuses to run a
warm pool and bypasses warm standbys (cold).

## CLI

```
trich-service run <scenario.scn> [--state PATH] [--frame PATH] [--trace PATH]
trich-service --protocol stdio [--protocol-version 0|1]
              [--context-id ID] [--role ROLE] [--subscribe-queue N]
              [--token-file PATH | --token-env VAR] [--restore-file PATH] [--no-restore]
              [--opencode-reattach-delay MS] [--opencode-reattach-timeout MS]
              [--opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]]
trich-service --service stdio [--context-id ID] [--role ROLE]
              [--subscribe-queue N] [--token-file PATH | --token-env VAR]
              [--restore-file PATH] [--no-restore] [--opencode-reattach-delay MS]
              [--opencode-reattach-timeout MS]
              [--proc-root PATH] [--attrib-root PATH] [--proc-tick-ms N]
              [--proc-manual-tick] [--processes-access host|socket|off]
              [--opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]]
trich-service --service socket [--runtime-dir DIR] [--socket PATH]
              [--token-file PATH | --token-env VAR] [--context-id ID]
              [--role ROLE] [--subscribe-queue N] [--response-queue N]
              [--restore-file PATH] [--no-restore] [--opencode-reattach-delay MS]
              [--opencode-reattach-timeout MS]
              [--proc-root PATH] [--attrib-root PATH] [--proc-tick-ms N]
              [--proc-manual-tick] [--processes-access host|socket|off]
              [--opencode-fixture FILE | --opencode-url URL [--opencode-token-env VAR]]
              [--opencode-supervisor PATH] [--opencode-runtime-kind auto|docker|podman]
              [--opencode-image NAME] [--opencode-mounts-extra FILE]
              [--opencode-container-timeout-ms N] [--opencode-mounts-fixture FILE]
trich-service --service pool [--pool-dir DIR] [--pool-size N]
trich-service --version
trich-service --help
```

- The process current directory is the fixture/save workspace (there is no
  workspace flag; saved files stay in the launch cwd).
- Outputs default to `./<scenario-name>.{state,frame,trace}`; exit status is
  `0` pass, `1` scenario/expectation/parse failure, `2` CLI usage.
- Legacy protocol v0 (default for `--protocol stdio`, or
  `--protocol-version 0`): one JSON request per line on stdin, one JSON
  response per line on stdout (flushed), EOF exits `0`. Per-request/malformed
  errors return `{"ok":false,"error":"..."}` and keep the session alive;
  `open`/`apply`/`save`/`state` are the M2-T0 ops.
- Context service protocol v1 (`--protocol-version 1` or `--service stdio`):
  typed JSONL envelope with `hello` negotiation, request `id` echo, per-context
  `seq`, structured `view` + canonical state/frame, `base_seq` conflicts,
  separate `source`/`actor` audit metadata, and coalescing `subscribe`. See
  [`PROTOCOL.md`](PROTOCOL.md).
- Socket service (`--service socket`, or `--protocol socket`): same v1 JSONL on
  a Unix stream socket. `--runtime-dir DIR` is created/validated `0700`; the
  socket defaults to `DIR/context.sock` and is `0600`. With no token option a
  32-byte token is generated at `DIR/token` (`0600`), removed on clean exit;
  `--token-file`/`--token-env` supply an existing token (file mode must be
  `0600`). Clients send `"token"` in `hello`; `--role` is the service maximum
  role (`read-only` < `edit` < `command`). Read-only may read/subscribe; edit
  may open/apply editor events/save; command also has `lifecycle`/`quit`;
  shell/LSP inject events are default-denied; reserved ops return
  `not_implemented`. One process = one context; multiple connections share the
  serialized loop, receive broadcast subscription updates, and detach without
  killing the context. Slow clients have bounded per-connection queues and are
  coalesced/disconnected, never blocking the editor. `SIGTERM` or a
  command-role `quit`/`lifecycle action:"quit"` cleans up and exits 0.
- Restore/session persistence (`--restore-file PATH`, v1 only): loads and
  validates a `trich-restore` v1 file before serving (absent = fresh context
  with the path configured); recoverable per-view/entry drift is salvaged by
  default with safe `trich-slice: restore: salvaged ...` logs and additive
  `restore_salvage` lifecycle status (stale absolute listing paths inside the
  workspace/profile root repaired to canonical relative paths; outside/
  escaping/alias/symlink paths and malformed views skipped/dropped; fields/
  layout/panes/implicit-tab/focus/ring/domain refs repaired with fallback
  view/implicit record),
  while whole-file corrupt/structural failures still exit `2` with
  `trich-slice: restore: ...`. `--no-restore` starts fresh without loading or
  touching the restore file (the launcher prints a recovery hint on fatal
  restore exit). The command-role `restore-save` op atomically
  writes the file (`0600`) with canonical relative paths and editable buffers (including modified text),
  layout/rects/focus/history/scroll, external Code/subagent refs + reconstructible
  prompt/permission/question state, and context/workspace/worktree refs
  (identifiers only; no tokens/opencode bearer tokens/URLs/parts). Restored
  first frames serve editor/layout immediately; Code views start
  `reattach:"pending"` and reattach asynchronously (fixture replay after
  `--opencode-reattach-delay`, or HTTP/SSE live events) with update events/`seq`;
  missing/unreachable sessions become structured `reattach:"error"` attention
  with a chronological transcript error part; late attach/live activity clears
  the active error/attention without blocking the editor or other contexts.
- Persistent built-in pane surfaces (todo 098, additive `builtin` op): About,
  Options, Samples, Man, Buffers list, Describe Buffer, Describe Cmd, Messages,
  VC and Test Buf are service-owned non-editable `kind:"builtin"` view records with
  canonical surface/title/read-only metadata, singleton reuse/focus semantics,
  per-view live selection and independent per-pane scroll, normal MRU ring/
  bury/replace/split/close-buffer lifecycle (removed tab ops are no-ops), and `hello`
  `builtin-buffers` capability (`surface_kinds` includes `builtin` by default
  and before markdown/processes; legacy processes-only hello/trace fixtures
  stay byte-identical). The service stores only safe identity/restore-policy
  metadata (host renders all content: About/Options/Man/VC/Messages/etc. per
  card 118); restore persists canonical `kind:"builtin"` identity/layout/ring/
  scroll with `identity` vs `cleared` policies, never content/selection/paths/
  secrets, repairs invalid metadata, quarantines wrong-kind/unknown/duplicate
  built-in entries, and rejects unknown secret fields transactionally.
  `builtin_views_test.go` covers metadata/ring/reuse/per-pane state/About->
  Dir->bury/close/role/conflict/restore salvage/round-trip/no-leak; canonical
  `.state`/`.frame`/`.trace` and existing v0/v1 fixtures are unchanged.
- Persistent New Code Session buffers (`code-new`, 2026-12-29): additive
  multi-instance `kind:"builtin"` surface `code-new` (`New Code Session`) with
  bounded draft/mount/focus/initial-prompt/agent/thinking/provider/model/variant
  state (`builtin action:"update"`, restore `restoreBuiltin` fields), multiple live drafts per
  context/dir, normal
  ring/layout/restore/Buffers list/close-buffer lifecycle, and safe restore
  revalidation (no candidate list/secrets persisted). Host renders/edits the
  focused draft in-pane like Search/Dir; `C-g`/Escape never discard, successful
  submit consumes only that draft.
- Native `Test Buf` rendering-test surface (todo 173, builtin surface
  `test-buf`): the native equivalent of Bred's Test Buffer, registered as a
  read-only persistent built-in with canonical title `Test Buf` and
  `identity` restore policy (deterministic host-rendered synthetic content,
  no service-side content/state persistence). The host exposes command
  `test buf` ("Open Test Buf rendering test buffer" — Bred's `test buffer`
  command name is intentionally native `test buf`; no default `A-g` key
  binding) which opens/focuses the singleton surface; service clients can use
  `builtin surface:"test-buf"` directly with normal buffer-ring/bury/close/
  restore lifecycle. Rich widgets, palette swatches, interactions and
  host command registration live in the host slice; the service slice only
  adds the canonical surface metadata/validation/docs/tests.
- Built-in `top`/processes surface (todo 059, contract
  [`PROCESSES.md`](PROCESSES.md)): `--proc-root PATH` selects a read-only procfs
  fixture root (default `/proc`), `--proc-tick-ms N` the sampling interval
  (default 1000, 1..60000), `--proc-manual-tick` enables deterministic manual
  `processes action:"tick"` stepping for tests, and `--processes-access
  host|socket|off` selects per-connection visibility (host stdio plus
  `host_token` for sockets by default). The context service owns one background
  sampler per processes view; `top` opens/focuses the singleton surface and
  `processes` drives sort/filter/cursor/scroll/refresh/tick/close (see
  `PROTOCOL.md` and `processes-check.mjs`). Todo 120 adds the owner-liked
  procps-like multi-line summary (`top - HH:MM:SS up ..., users, load average`,
  `Tasks:`, per-CPU `%CpuN`, `MiB Mem`/`MiB Swap`, compact state/attribution
  line) and procps table columns (`PID USER PR NI VIRT RES SHR S %CPU %MEM
  TIME+ COMMAND` followed by trailing attribution columns), with header rows
  excluded from selection/scroll/viewport geometry. Owner follow-up 2026-12-24:
  per-view `show_per_cpu`/`show_mem_lines` (default true) toggle the per-CPU
  `%CpuN` lines (`1`, aggregate `%Cpu(s)` fallback kept) and both `MiB Mem`/
  `MiB Swap` lines (`m`) via `processes action:"toggle-cpu-lines"`/
  `"toggle-mem-lines"`; header-aware table rows/scroll clamps and host scrollbar
  geometry adapt to the current header height, and direct uppercase `M`/`P`
  sort by `mem_pct`/`cpu_pct` while merged `s m`/`s p` chords remain intact.
  `/proc/<pid>/environ` is
  never read; `/proc/<pid>/cmdline` is read bounded (`processesMaxCmdlineBytes+1`)
  and rendered redacted by default (`command_mode:"full"`; `c` /
  `processes action:"toggle-command"` toggles to short `comm` and back);
  secret flags/values/JWT/hex/base64/URL-userinfo are `[redacted]`, raw
  cmdlines/environ/process rows never appear in logs, state/frame, restore,
  trace or bench, and restored views resume default full mode without persisted
  cmdline/display state. `summary.clock_time` is sample-relative deterministic;
  `summary.users` counts distinct real uids from bounded `/proc/<pid>/status`
  `Uid:` with capped `/etc/passwd` account lookup (no secret/login files).
  The `trich` launcher forwards `--proc-root`/`--proc-tick-ms` only when
  explicitly supplied (when starting a new service, matching reuse checks);
  `--proc-manual-tick`/`--processes-access` remain direct service/test flags.
  In socket `host` access mode the launcher passes `RUNTIME/host-token`
  (0600, redacted from logs/argv rendering) only to the window host; the
  host sends it as `host_token` with the `processes` hello capability, and no
  agent/container client receives it or the process table by default.
  Trich attribution overlay (todo 062, contract §1.5): `--attrib-root PATH`
  selects a read-only metadata root (runtime dir or owner-only parent; socket
  services default to the parent of their runtime dir, never `/`). The
  attribution reader opens only whitelisted owner-only non-symlink metadata
  (`service.pid`, path-only `service.argv` context id, `profile-config.json`
  profile name, optional `host.pid`, opencode `server.json` safe container/
  buffer/workspace ids) plus optional per-PID `/proc/<pid>/cgroup` for
  containers/agents; tokens, host tokens, passwords/auth files, logs, restore,
  env/cmdline and arbitrary files are never opened. Rows gain an additive
  `trich:{kind,profile?,context?,container?,session?}` object (unknown ->
  `other`) and four appended sortable/filterable columns (`profile`, `context`,
  `kind`, `ref`); `summary.attribution` reports per-kind and per-profile counts
  plus safe metadata counts. Host `top` renders the columns/summary and exposes
  `top sort kind|profile|context|ref`; missing/unsafe/symlink metadata is
  skipped without errors/leaks and the 058 role/visibility redaction boundary
  is unchanged. Real-host smoke: point `--attrib-root` at the checkout
  `out` profile runtime parent (or run with a socket runtime in
  that parent); fixture coverage lives in `processes-check.mjs` and
  `attribution_test.go`.
  Restore/reattach (todo 061): a monitor trich is an ordinary profile/context
  with its own runtime and `top` open; closing/reopening its window reattaches
  to the same live sampler, and restarting other trichs never touches its
  pid/socket/tokens/revisions. `restore-save` persists only the top view
  layout/tab and config (`sort`, `filter`, `cursor`, optional `selected_id`,
  pane `scroll`), never rows/summary/PIDs/comm/cmdlines/environment/tokens;
  restore reopens the top tab with saved scroll/cursor clamped and resamples
  immediately (live sampler starts on load; manual mode samples synchronously),
  while unreadable `/proc` yields structured `error` (no prior sample) or
  `stale` (retains last rows/error code). `trich --open top` is the small
  launcher convenience that opens/focuses the top tab over the existing service
  socket before the host attaches (launcher-only, validated), and
  `./bin/trich-processes-durability-check.sh` exercises the
  editor-restart/monitor-survival/window-reattach/restore-restart workflow.
  Stopping/restarting the monitor trich itself ends top in that trich (same as
  killing terminal top); surviving *other* trichs is the requirement.
  Row detail overlay + owner-approved safe actions (todo 063, `PROCESSES.md`
  §1.6/§2.2, `process_actions_test.go`): granted `processes` payloads add a
  bounded `detail` object for the selected row (pid/ppid/state/threads/CPU/RSS/
  %MEM/starttime/age/children<=32/trich attribution; derived from current sample
  rows only, cmdline/environ/fds never read, never persisted, redacted
  placeholders omit it). A separate host-window-only `process-actions`
  capability is advertised/requested in `hello` and granted only for edit/
  command host-window connections (stdio or socket + `host_token`); the
  `processes` view capability and `--processes-access=socket` never grant
  actions and read-only/agent/container roles are denied. Approved safe actions
  only: host-local copy PID/detail text; `processes action:"focus-session"`
  (existing own-instance Code session/view mapped by safe attribution session
  ref, normal seq/base_seq snapshot); `processes action:"open-log"` (bounded
  read-only own `service.log`/`host.log` view metadata; host renders ephemeral
  bounded/redacted in-memory overlay, no log contents persisted/logged).
  Revalidates selected `pid+starttime`, denies other-instance rows
  (`action_out_of_scope`) and stale/vanished/reused rows (`stale_row`) with
  `no_mutation:true`. Destructive/deferred requests (`stop`/`restart`/`signal`/
  `kill`/`renice`/`attach`/etc.) return structured `unsupported`
  (`policy:"deferred"`, `no_mutation:true`); no process-control/signal code path
  exists. Audit logs carry only action/result/source/actor/target kind/profile/
  context/decision/reason (no PID/comm/cmdline/env/paths/log contents/tokens).
  Top polish/options/evidence (todo 064, `PROCESSES.md` §2.3):
  `process_top_options_test.go` proves top.* schema validation/clamping
  (`top.intervalMs` 100..60000, sort key/direction enum, command mode
  full/comm, per-CPU/mem bools, hiddenColumns item enum, units human/bytes),
  layer defaults/precedence, service application to new views, explicit
  `--proc-tick-ms` precedence, invalid-option fallback and profile-config
  parsing without value leaks. The Options overlay lists/edits/resets top.*
  through the existing scope-aware layers/bridge; `top.hiddenColumns` and
  `top.units` apply live in the host renderer while service-consumed options
  apply when the profile config is next generated. Host `top` keeps the
  existing `s m`/`s p`, `M`/`P`, header-click sort parity, adds
  processes-scoped `top sort <key>` commands for every sort key without new
  conflicting `s` chords, and adds bounded filter prompt history
  (Up/Down/A-p/A-n; C-p/C-n move the prompt point; persisted per profile in
  `<profile-dir>/hist.json` as `histories.top`, history-store logs carry counts
  only, redacted in prompt logs).
  `tests/163-top-options-polish.sh` covers those paths/PPM/dynamic header
  geometry/no-leak, and `bench/top-bench.mjs` records monitor idle CPU/RSS at
  default interval, update/frame cost, editor RTT with top open and sampling
  under parallel load in `bench/results/top-bench.json` (`bench/LATENCY.md`).

## Warm start (M3-T4)

**Cold baseline measured first** (`warm-check.mjs`, 8-CPU container headless,
5 runs, final run): socket cold spawn→socket connect = 3.4–4.6 ms median,
of which spawn→Go `main` (exec + runtime/package init) = 2.9–3.4 ms, `main`→
socket listener = 0.5–0.9 ms, socket→ready = ~0.1 ms, socket→hello +
hello→first `view` = ~1.2–1.5 ms; total cold spawn→hello+first view =
5.4–6.4 ms median. Stdio cold spawn→first view baseline was ~3.2 ms median
(Go 1.27.5, same container). The dominant cold cost is spawning/initializing
the Go runtime; shared immutable cache/preload has nothing material to preload
for this stdlib-only headless service (no font/glyph tables or parsed logic),
so the minimal effective mechanism is a **bounded version-keyed pool of
pre-spawned idle Go standby processes** (D8 explicitly allows this for Go's
inability to fork safely).

**Version key.** Wrapper/Makefile hash toolchain + `go.mod` + all non-test
sources recursively into `-ldflags "-X trich.BuildKey=v1-<24hex>"`;
`--version` exposes it. A dev / raw `go build ./cmd/trich-service` has
`build_key=dev`: `--service pool` refuses (exit 2) and
`warm-launch.mjs` bypasses warm standsbys (`dev_build_bypass`) and cold-starts.

**Pool and standby isolation (D5/D6/D8/D17).**
`trich-service --service pool [--pool-dir DIR] [--pool-size N]` runs one
bounded pool per user pool dir (`default /tmp/opencode/trich-warm-<uid>`,
0700; control socket `pool.sock` 0600, `pool.lock`, `pool.json`; default size
2, max 8). Each standby is a one-shot process in its own session, minimal
environment (`PATH`, `HOME`, `TMPDIR`, `LANG`, `LC_ALL` only — no display,
token, opencode, or workspace variables), started with only
`--standby --expect-build-key <key>`: before activation it has no context id,
workspace, buffers, runtime dir, socket, token, secrets, display connection, or
containers. A standby is never reused: on activation the pool hands one off to
a fresh isolated `--service socket` context with the requested new
context-id/workspace/runtime-dir/socket and a freshly generated token
(`0600`, or explicit `--token-file` path; token values are never sent through
the pool), initializes a fresh core/state/seq, and stops tracking it. The
activated context is its own process/session and survives pool shutdown
(`SIGTERM`/normal pool exit kills only idle standbys); it is stopped by its own
`quit`/`SIGTERM` lifecycle. No shared mutable context/buffers/secrets/display/
containers and no shared editor daemon: the pool owns only idle standby
processes. Tokens/secrets never appear in pool logs, pool status/metadata,
contracts, state/frame/view, or restore files. The activate request carries
only paths/config, never token values; `--token-env` and
`--opencode-token-env` are rejected for warm activation (`unsupported_option`)
and fall back cold.

**Version mismatch / stale cleanup / fallback.** Pool status and activation
check `build_key`; a mismatched client is rejected (`version_mismatch`),
sends a best-effort `shutdown` to the stale pool (which kills only idle
standbys and exits cleanly), and cold-starts. A new-version pool starting on a
dir with a live stale-version pool requests that pool's shutdown, waits for its
socket to go away, then takes over; stale dead pool sockets are safely replaced
and a non-socket path is never removed. Standby handshakes verify the child's
build key and kill mismatched children. Pool crash (`SIGKILL`) causes idle
standbys to exit on stdin EOF (no live leaked standbys), and the next launch
sees `pool_unavailable`/stale socket and cold-starts; `no_standby` (empty pool),
standby setup failure (e.g. malformed restore: structured error, standby
reaped, pool refills), missing pool, and mismatched dev builds all fall back to
the unchanged cold path. Each standalone socket service writes `<runtime-dir>/
service.pid` (`0600`); a stale regular pid file is safely overwritten, a
non-regular path is refused, and clean exit/SIGTERM/quit removes socket, token,
pid file, and temp runtime dir only when still the same inode.

**CLI helper / activation protocol.** `node logic-go/warm-launch.mjs
--runtime-dir DIR --context-id ID --role command [--pool-dir DIR]
[--bin PATH]` (or `--no-warm`) prints one JSON summary line for warm or cold
fallback; the pool control socket protocol is documented in
[`PROTOCOL.md`](PROTOCOL.md#warm-standby-pool-m3-t4). A real host/client
should keep a pool control connection or speak that protocol directly; the
Node helper is also the scriptable CLI/demo.

**Metric definition (D9/D12) and measured numbers.** All three are measured
separately with 5 runs each (`node logic-go/warm-check.mjs
logic-go/.build/trich-service`), fresh state per run:
- **cold**: just before spawning a fresh `--service socket` process → Unix
  socket connect (listening) + `hello` + first structured `view` response.
  Includes client connect/hello/view RTT. Breakdown separately via optional
  `TRICH_STAGE_FILE` stage marks (`main`, `work`, `runtime_dir`, `token`,
  `socket`, `ready`, `hello`, `view`).
- **warm**: just before sending `activate` on a pre-connected pool control
  connection (idle standby already pre-spawned; caller/preconnect excluded) →
  pool handoff + fresh runtime dir/token/socket/context state + context socket
  connect + `hello` + first `view` response. Includes all pool/standby IPC and
  context setup, excludes caller process startup and context teardown.
- **restore**: just before spawning a fresh `--service socket --restore-file`
  process → socket connect + `hello` + first restored `view` response (restored
  editor buffer/layout/frame; async Code/agent reattach measured separately in
  `restore-check.mjs`).

Measured runs in this headless container (8 CPUs, 2026-12-19; host contention
moves absolute numbers, so ranges across runs are shown): one representative
5-run series gave cold median **5.37 ms** / max **6.15 ms** (spawn→socket
3.80 ms median; spawn→main 2.92 ms; main→socket 0.48 ms; socket→hello
0.62 ms; hello→view 0.41 ms), warm median **2.29 ms** / max **2.44 ms**
(activate 1.09 ms, post-activate connect+hello+view 1.19 ms), restore first
frame median **4.98 ms** / max **5.95 ms**; an unloaded series gave cold
4.96/5.08 ms, warm 2.30/2.81 ms, restore 4.99/5.17 ms; a later full `test.sh`
run on a busier host gave cold 12.00/13.18 ms (spawn→main 6.77 ms),
warm 6.03/6.68 ms, restore 13.27/14.03 ms. Across all observed runs warm was
well inside **≤15 ms median / ≤25 ms max**; cold path and restore are
preserved/reported separately. Under 3 synthetic nice-10 CPU/memory jobs,
2 warm activations measured ~8.5–8.7 ms median/max (inside ≤25 ms max). Pool with
`--pool-size 2` idle aggregate RSS (pool + 2 standbys) ~22 MiB, idle CPU 0%
over a 200 ms sample; cleanup tests show no live leaked standby/context
processes (pool+standby processes are ~7–8 MiB RSS each; pool size is bounded
0..8). `warm-check.mjs` asserts the warm/restore budgets, memory/idle/load
bounds, isolation, fallback, and leak cleanup in `test.sh` stage 14.

**Limitations (M3-T4).** Warm activation targets the per-context socket
service; stdio remains the cold path (first view ~3.2 ms baseline, unchanged).
`--token-env`/`--opencode-token-env` warm activations are unsupported and cold
fall back so secrets never enter pool state. Standby pool is single-user local
(`0700` dir / `0600` socket, no extra pool auth beyond filesystem permissions);
one pool per pool dir; default 2/max 8 standbys; each standby is one-shot.
Activated contexts intentionally survive pool shutdown (D17); a pool killed
with `SIGKILL` cannot reap reparented standbys/contexts that later exit if PID
1 does not reap (they are not live processes; normal SIGTERM/quit cleanup and
standby EOF exit are verified). Pool does not own or proxy context traffic or
state (controls only idle standby processes); real window/container wiring of
the pool control protocol is M4 host/deployment work. Tokens remain per-context
files/`--token-file` paths only; no token ever traverses the pool.

## Tests

```sh
logic-go/test.sh
# optional per-stage timing JSON:
logic-go/test.sh --json /tmp/opencode/logic-go-timing.json
# or env TRICH_LOGIC_TEST_JSON=/path.json, or:
make -C logic-go test
```

`test.sh` keeps all 61 stages (including todo 059/062 `processes-check.mjs` attribution/security checks, todo 135 `docker-check.mjs`, and later provider checks) and assertion coverage identical and prints a
timing summary on stderr (total wall ms, stage count, slowest 5 stages) and,
with `--json PATH` (or `TRICH_LOGIC_TEST_JSON`), writes path-free
`trich-logic-go-test/v1` timing JSON:
`total_wall_ms`, `counts {total,pass,fail,unrun}`,
`stages [{id,name,status,wall_ms}]`, and `slowest`. Timing is observational
only (no wall-clock assertions). A full run acquires
`bin/with-heavy-lock` once at entry; nested invocations inherit
`TRICH_HEAVY_LOCK_HELD=1` and skip re-locking.

`--jobs N` (or env `TRICH_LOGIC_TEST_JOBS`, default 3, validated 1..8) runs
independent Node/Go checks concurrently; explicit `--jobs 1` preserves the
serial stage order. `--retry N` (env `TRICH_LOGIC_TEST_RETRY`, default 2,
validated 0..10; 0 disables) and `--retry-stages LIST` (env
`TRICH_LOGIC_TEST_RETRY_STAGES`, default `17 25 53 54 60`) apply an explicit
reported retry policy only to the identified timing-sensitive stages: only
ordinary stage failures are retried, deterministic failures still exit
non-zero after all reported attempts, combined stage logs keep explicit
attempt headers and
the failed first attempt, stderr prints `test.sh: RETRY ... attempts= retries=
first_status= first_exit= first_wall_ms= outcome=`, and timing JSON rows carry
`attempts`/`retries`/`retried: true`/`first_attempt {status,exit_code,wall_ms}`
with top-level `retried`/`retried_stages` when retries occurred. In parallel mode stages 1, 3, 26 and 42 run as the bounded
prerequisite phase, then stage 2 and the remaining stages run longest-first
with stage 14 (`# serial:14` warm standby) run alone after the pool so its
25 ms host-load bound is deterministic (stages consuming the C baseline use
stage 3's `TRICH_C_BIN`). Every other stage owns per-stage
temp dirs/fixtures/sockets and runs under the bounded scheduler with clear
per-stage log/failure attribution. Per-stage timing rows remain complete (61
rows on PASS), and `unrun` reports skipped
stages on failure. Test scripts were also hardened against event-loop idle
timers/cleanup races (`raceTimeout` clears shutdown deadlines) and the 1MiB
long-line fixture builds its text linearly; no assertion or fixture bytes
changed. Deep persistent/in-process architecture conversion remains phase-3
cards 089-091.

Direct runner concurrency/flake policy (todo 113): `test.sh`/`make -C
logic-go test` defaults to `--jobs 3` (was 6) so direct full runs do not
oversubscribe timing-sensitive stages under sibling work, and adds an explicit
reported retry policy for identified timing-sensitive stages (default
`--retry 2`, stages `17 25 53 54 60`; disable with `--retry 0`/
`TRICH_LOGIC_TEST_RETRY=0`, override stages with `--retry-stages`/
`TRICH_LOGIC_TEST_RETRY_STAGES`). Explicit `--jobs N`/`TRICH_LOGIC_TEST_JOBS`,
`--fast`, `--only`, `--list`, timing JSON and all stage selections/counts are
unchanged (61 stages including stage 61 docker). No assertions were removed
or relaxed and no hidden skips/retries exist: every retry reports its first
failure and attempt/retry counts/outcome on stderr and in JSON/logs, and a
deterministic failure still fails after all attempts. Under heavy sibling load
prefer `--jobs 1`–`2`, `--retry 0` for raw unmasked measurement, or the shared
`bench/test-gate.mjs --full` orchestrator (explicit `--logic-jobs 3`, host 4,
one outer heavy lock). Evidence (2026-12-25, branch base `023a6b9`, shared
8-vCPU container, ambient loadavg ~4–13 from other worktrees): focused timing
stages `--only 17,25,53,54,60 --retry 0` passed 2/2 at `--jobs 6` and 2/2 at
`--jobs 3`; full `make test --retry 0` under heavy ambient load failed at
stage 38/53 (`dir-latency-check` windowed 5k nav refresh / service-responsive
Dir back p50+max timing bounds) at both jobs 6 and 3, while focused
`--only 38,53` at jobs 3 passed 2/2 with the default reported retry policy
enabled. Direct full `make -C logic-go test` with the default policy passed
61/61 (jobs=3, 51,596 ms, loadavg 7.03->5.55; JSON
`/tmp/opencode/113-logic-default-r1.json`) and exercised the reported path:
stage 60/60 (todo 069 LSP) failed attempt 1 in 492 ms (`mock LSP child still
alive after group kill`), retried once, and passed attempt 2 in 6,764 ms total
with `test.sh: RETRY ... attempts=2 retries=1 ... outcome=pass`, the failed
attempt kept under explicit headers in the combined stage log, and JSON
`retried_stages:["60/60"]` / `first_attempt` retained. Exact logs/JSON are
under `/tmp/opencode/113-*.log|json`; lead-integrated summary/caveats live in
`bench/TEST-TIERS.md` ("Direct runner concurrency defaults and timing-flake
policy (todo 113)").

`test.sh` runs Go unit tests (`service_test.go`, `socket_test.go`), compiles the C baseline from
`slice/*.c` into its temp directory (no writes under `slice/`),
and compares:

- `open-edit-save.scn`, `host-wayland/search-forward.scn`,
  `examples/events-all.scn`, `examples/newline-indent.scn`, and
  `examples/dabbrev-complete.scn`: exit code/stdout/stderr, canonical
  `.state`/`.frame`/`.trace`, saved workspace files, and
  `trich-contract.mjs check` on all emitted files.
- Malformed scenario failure parity (`malformed/bad.scn`,
  `malformed/bad-syntax.state`).
- Legacy v0 protocol sessions and a raw 35-response JSONL transcript
  (including invalid JSON/op/event proof lines) byte-identical to the C
  baseline.
- v1 context-service checks (`protocol-v1-check.mjs`): hello/version
  negotiation, id echo, seq monotonicity, `base_seq` conflict no-op (no
  workspace write), subscribe `since_seq`/coalescing/events, audit isolation,
  deterministic fresh clients, legacy v0 compatibility, and canonical v1
  `.state`/`.frame` byte-identical to C baseline direct scenarios plus
  contract checks.
- M3-T3 socket checks (`socket-check.mjs`): runtime/socket/token modes,
  missing/wrong token errors + closed connection, role matrix and
  `capability_denied` no-op, path-access attempts/OS errors, multi-client broadcast/conflict,
  paused slow subscriber coalescing while 120 edits complete, disconnect
  survival/reconnect, role ceiling, lifecycle quit/SIGTERM cleanup, stale
  socket/non-socket safety, token leak check, and service start/hello timing.
- Agent CLI socket demo (`../agent-cli/socket-demo.mjs`): headless agent CLI
  edit/search/save over the socket with contract check, wrong token/role
  denial, separate window connection conflict/re-read/retry, stale-save
  no-write, and command lifecycle status/quit cleanup.
- M3-T6 unified checks (`unified-check.mjs`): fixture Code/subagent/permission/
  question surfaces, layout/focus/tab/split/history/scroll, Code->file jump/
  edit/search/save/return, external/listing read-only rejection, Dir listing
  navigation/filter/sort/open and external-change refresh, Code semantic ops
  through the adapter, role denials, multi-client `seq`/event consistency,
  detach survival, token leak checks, and canonical contract validation.
- M3-T4 warm checks (`warm-check.mjs`): warm activation from a standby with
  fresh token/socket/runtime/context, two-context isolation (workspace/view/
  token/seq/cross-auth), version-key mismatch bypass + old standby cleanup +
  cold fallback, dev-build pool refusal/bypass, new pool takeover of stale
  pool, stale socket/non-socket safety, empty/missing/crash/token-env/
  standby-failure cold fallbacks, cleanup/no leaked live processes, activated
  context survival across pool SIGTERM, tokens absent from pool logs/state/
  frame/view/restore, memory/idle-CPU/3-job host-load checks, and 5-run
  cold/warm/restore medians + cold stage breakdown.
- M3-T5 restore/reattach checks (`restore-check.mjs`): schema/validation/
  malformed rejection/no-token checks, modified/unsaved buffer/point/mark/
  scroll/layout/focus/history restore, first-frame-before-reattach, live
  Code/subagent reattach events/`seq`, early steering + file edit/search/save,
  missing/unreachable container error attention, mock HTTP/SSE reattach,
  multi-client socket roles/auth, 4-context isolation/context-id/schema-version
  gates, canonical contract validation, and restore/reattach timing medians.
- Go unit tests `split_parity_test.go`: duplicate-view scroll/focus/history/
  pane-close/surface-publication targeting and restore round-trip in the single
  area root; `history_split_restore_test.go`: Code split keeps the transcript
  rows and bottom-follow pin across vertical/horizontal duplicated panes, and a
  restored pending Code view keeps its saved pane scroll until reattach settles;
  `internal/opencodehttp` `TestHTTPAdapterHistoryPagination` covers
  cursor-paged `/message` history with limit=200, dedupe and terminal page;
  `TestHTTPAdapterHistoryPartOrdinalsMatchLiveTypes` pins per-type
  text/reasoning ordinals in replayed history so replaying an active/attached
  session reuses live `msg:text:0`/`msg:reason:0` part ids instead of
  appending a duplicate assistant response (`code_history_ordinal_test.go`
  covers the live+replay merge).
- Go unit tests `add_tab_test.go`/`area_tabs_test.go`/`tab_close_test.go`:
  removed area-tab op structured unsupported no-ops/malformed/stale/read-only
  no-mutation, single implicit layout record and always no-bar `y:0` geometry,
  no new tab on open-file/open-dir/builtin/markdown/Code/shell paths, current
  pane replace vs explicit split, ring switching/bury/close-buffer fallbacks,
  startup Dir/split/pane max, canonical single-record round-trip, deterministic
  legacy multi-tab and v1 single-pane/split per-pane-tab migration preserving
  other-tab views in views/ring, and legacy 0-tab blank normalization (no
  synthetic fallback).
- `duplicate-view-check.mjs` focused duplicate-view matrix over split panes:
  focus, removed tab no-ops, per-pane history, view-scroll, pane
  close/max collapse/focus with no view/buffer loss, attention focus, and
  restore round-trip preserving duplicated layout/focus/history/scroll.
- `code-ux-check.mjs` duplicate-view attention/close targeting across split
  panes and after pane collapse.
- Go unit test `TestSlowSubscriberNonBlocking`: injectable blocking transport
  + queue bound `2` proves mutation responses continue while a subscriber
  pump is blocked, pending stays bounded/coalesces latest, and the latest
  snapshot is delivered after release.
- Oracle flows (`open-edit-save`, `search-forward`, `open-file-prompt`) against
  recorded fixture fields, keeping canonical relative-path fixtures unchanged
  (the Electron `../work/prompt.txt` fixture maps to `prompt.txt`).
- Temporary workspaces are removed after scenario/protocol runs.

## Coverage and limitations

All documented slice events/keys/commands are implemented with C parity:
`open`, `key`, `type`, `save` (optional path), `resize`, `inject`
(shell/LSP recorded as effect only), `command` (`save`, `open`, movement
commands, `set-point`, `undo`, `redo`, `insert`, `newline`, `insert-tab`,
`delete-backward`, `delete-char`, `new line`, `new line and indent`,
`insert /`, `self insert and indent`, `delete next word`, `delete previous word`,
`capitalize word`, `lowercase word`, `uppercase word`, `transpose words`,
`transpose chars`, `count region`, `top level start`, `top level end`,
`search`, `search-exit`, `prompt-open`, `set-mark`, `echo`, `quit`), `C-x`
prefix (`C-s`, `C-f`, `u`, `C-r`/`r`, `C-t`, `C-c`), control/meta keys (`A-d`,
`A-Delete`, `A-Backspace`, `A-c`, `A-l`, `A-u`, `A-t`, `A-=`, `C-A-a`,
`C-A-e`, `C-j`, `A-j`), Home/End, Left/Right/Up/Down arrow aliases,
Backspace/Delete/Enter/Tab, `C-s` search (search-local printable
append, Backspace, `C-w` add-word, `C-s`/`C-r` repeat, Enter accept,
`C-g`/Escape cancel; Bred-parity case-insensitive literal matching with no
wrap, and an empty `C-s`/`C-r` repeat recalls the last completed query saved
on accept/keep-point exit and skips a forward match at the origin; any other
bound key/prefix/command ends search at the match point and executes
normally in one response, while unbound keys such as `C-u` are safe consumed
no-ops that leave search active and do not edit the prompt), `C-/`/`C-z`
undo, `C-x C-r` redo, `A-/` local dabbrev completion
(`complete`), printable literal insertion, and `set-mark`. Completion searches visible
lines around point (approximated from core rows), remaining current buffer,
then other open buffers in stable order; bounded by 16 MiB edit/4 MiB scan
caps, skips ctags, cycles unique suffixes, echoes `word empty`/`That's all`,
clears stale echo on a successful completion, and keeps runtime-only state
(not serialized/restored). Todo 134 also clears stale prior `core.Echo` after
any user key/type/command/save apply that does not explicitly set/reassert a
result echo (with one `echo` state diff), matching Bred's `Mess.echoMore`
input clearing while preserving `Saved`/count/completion feedback until the
next input/command; canonical v0 open-edit-save trace bytes stay unchanged.

M3-T6 scope/limitations: one generic surface model (editable documents,
external-stream Code/agent views, listing/Dir) shares one context, layout,
focus, protocol and role matrix; canonical `.state`/`.frame`/`.trace` remain
editable-core contracts and keep their exact bytes, while external/listing
mutations change `seq`/`view`. The deterministic headless adapter is the
fake-opencode fixture (`fixtures/opencode-session.events.jsonl`, plus the
combined M4 fixture in `m4/fixtures/`); the stdlib HTTP/SSE v2
adapter is validated against a real local opencode server process and mock
server (M4-T1; real Docker container gap remains).
Dir uses explicit `dir refresh` as the invalidation path (no live fs watcher);
rows are flat text/cells/actions, not a full file-manager UI; only one Dir
listing per normalized relative path, no rename/copy/delete ops yet. External
views reject text edits/undo/save with `read_only_view`; shell/LSP/clipboard
remain default-denied for all roles. D19 oracle split: Electron Bred is the
strict oracle only for text editing behavior/keymaps/commands/modes/contracts;
opencode API/DB/events (with `ext/code` and `test/code-events.mjs`/
`test/fake-oc.mjs` references) are truth for Code UX; the filesystem is truth
for Dir (Electron Dir UX is a reference, not bug-for-bug parity).

M3-T5 scope/limitations: restore is explicit via `restore-save` (no implicit
save on every mutation or on quit; a dirty stopped service returns to the last
saved restore file). The file covers editable buffers (unmodified reload from
workspace filesystem; modified text persisted, point/mark clamped; pane
scroll/layout/focus/history), listing path state refreshed from disk, and
external Code/subagent identity/placement/title/status + reconstructible
prompt/permission/question UI state (streamed parts/tool output are not
persisted and repopulate on reattach). Undo/redo stacks, active minibuffer
prompt/search, live fs watcher, and real opencode container orchestration are
out of scope/unchanged. Fixture reattach deterministically simulates
surviving sessions; HTTP/SSE reattach is tested against a mock server and a
real local opencode v2.4.4 server process (M4-T1; real Docker container gap
remains). Mixed binary versions are limited to
the same Go binary in this repo; restore schema future versions are rejected
(`version:2` gate tested). Evidence (`restore-check.mjs`, 8-CPU container
headless, 5 runs, 2026-12-19 final run): restore first usable frame median
**15 ms** (max 17; includes service spawn+socket+hello+first view), view RTT
median 3 ms, Code main/subagent attach/full reattach median **239 ms** (with a
200 ms deliberate fixture reattach delay), usable agent context median
**245 ms** (attached + successful steer), open/edit/search/save file from
restored context median **7 ms**. An earlier unloaded run measured 6/214/216/3
ms; both are well inside the ≤100 ms first-frame and ≤2 s full-reattach
budgets. Cold M1 unchanged; warm M3-T4 is implemented and measured separately
(see [Warm start](#warm-start-m3-t4), kept separate per D9/D12); host headless
restore attach `stage service_attach` ~2 ms / `ready` ~8 ms in the same run
(service restore owns state).

M3-T3 scope/limitations: one context per service process (no shared daemon);
container runtime-dir bind-mount wiring is deployment work outside this task;
tokens are per-instance shared secrets (roles are negotiated per connection up
to the service ceiling, not separate per-role tokens); no TLS/peer credentials
(Unix socket file modes `0700` dir/`0600` socket plus token are the boundary);
no event log (`subscribe` returns latest complete snapshot at current seq,
coalescing/dropping older updates); top-level `resize`, `set-point`, `scroll`,
`attach`, `detach`, `propose` remain reserved/`not_implemented` (hosts attach
by connect+hello+view+subscribe, detach by disconnect, and send resize/set-point/
key/text/quit via `apply` events with `source:"window"`); shell/LSP/clipboard
are default-denied (no capability); `apply` core `command` events are
edit-level editor actions, while context lifecycle `lifecycle`/`quit` require
`command`; audit metadata is sanitized untrusted metadata, never authorization;
on stdio if the peer stops reading stdout the shared pipe backpressures output,
while socket connections are isolated with bounded response/event queues and
slow-client disconnect/coalescing. Warm standby/template is M3-T4 (see
[Warm start](#warm-start-m3-t4)) and session restore is M3-T5 (see
[`PROTOCOL.md`](PROTOCOL.md#session-restore-and-async-codeagent-reattach-m3-t5)).

The editable text core inherits the C slice's canonical contract limitations
(one canonical buffer view in `.state`/`.frame`, single-file text buffers,
byte-offset positions with UTF-8 codepoint movement, case-sensitive forward
search, no selections/kill-ring/wide-character display widths, injected
shell/LSP payloads recorded as effects only, minimal frame grid; deliberate C
quirks preserved for byte parity). M3-T6's multi-surface/multi-pane model lives
in the v1 `view`/layout/domain payload and semantic ops; canonical v0 contracts
remain the single-file editable oracle by design (D19). Native Go service
buffer storage is dynamic with no 32-buffer cap (open/open-file/Dir/script,
close/bury/switch, canonical state listing, restore up to `restoreMaxBuffers`
4096 / `restoreMaxViews` 512; save-all arrays capped at 1024 with explicit
`save_all.truncated:true`); the legacy C slice keeps its fixed 32-buffer
baseline and <=32 canonical fixtures stay byte-identical. Restore still has
the documented `restoreMaxBytes` (16 MiB) payload cap and atomic `0600`
validation; host buffer-list display remains windowed/bounded separately.

Session scope/attach/diagnostics note: stored sessions are never auto-imported
as Code buffers on startup (there is no import-limit flag). Explicit restored
sessions and `code-session` actions `"attach"`/`"list"` remain unconditional.
`attach` fetches metadata/history/permissions/forms/questions, creates or
focuses one Code view idempotently (fixture known events/`extraSessions`
included), and honors selector/role/base_seq checks with no mutation on
structured errors. `lifecycle status` exposes per-adapter sanitized diagnostics
(`state`, `last_error`, SSE state/reconnects) with tokens/auth headers/URL
userinfo/raw secrets redacted; covered by `opencode-session-scope-check.mjs`.
Closed-session
history adds read-only `code-session action:"list"` plus a non-secret
`code-sessions-catalog.sqlite` (schema `trich-code-session-catalog/v1`, next to
the runtime/restore file; legacy `code-sessions-catalog.json` is read once and
migrated on next write) that lets `attach` restart a stopped per-buffer container
and replay the session and lets `delete` follow bred's ensure→delete→stop flow
when the container was closed; covered by `per-buffer-container-check.mjs` and
`code-session-check.mjs`.

Code agent/model selection note (M8-T23): the additive `code-config` op lists
adapter agents/providers/models (`list` with `kind` `all`/`agents`/`providers`/`models`,
with optional `provider` filter for lazy per-provider models), returns
per-session selection `status`, and switches the focused/explicit session via
`agent`/`model` actions; `code-session create` accepts optional
`model`/`provider`/`variant` validated before create and applied after create,
while default `agent:"planner"` (Bred `code.agent` default) stays unchanged. External/domain views and
restore files carry additive `model`/`provider`/`variant` fields (omitted when
absent), updated from create/attach/session info/history and
`session.agent.selected`/`session.model.selected` events; HTTP uses
`GET /api/agent`, `GET /api/provider`, `GET /api/model`,
`POST /api/session/<id>/agent|model` with existing auth/redaction/path-attempt/bounds
and model-catalog 503 mapped to `model_unavailable`. Chat buffers fetch the
provider catalog then the selected provider's models on demand, so providers
whose models sort past the bounded global 256-entry model list (for example
`ollama`/`goat`) remain selectable. Covered by `opencode-code-config-check.mjs`
and `code_config_test.go`.

### Per-buffer Code containers and mount selection (todo 048)

Normal Code creates use a Trich-style per-buffer opencode container by default
when a container supervisor helper is available and no static adapter/selector
is explicitly configured; the older static `--opencode-url` / fixture /
manifest adapters remain the explicit manual/test fallback and keep precedence.

- **Supervisor resolution** (`container_supervisor.go`): an explicit
  `--opencode-supervisor PATH` wins, then `TRICH_OPENCODE_SUPERVISOR`, then
  default discovery from the service executable: `../bin/trich-opencode` and
  the repo-layout `../../bin/trich-opencode` sibling (so
  `logic-go/.build/trich-service` finds `bin/trich-opencode`),
  finally `trich-opencode` on `PATH`. Candidates are validated with `lstat`:
  symlinks, non-regular files, and non-executable files are refused. A broken
  or missing default helper sets `configured=true` (supervisor unavailable), so
  `code-session create` returns structured `supervisor_unavailable` with no
  view/state mutation instead of silently falling back to a static/no-adapter
  path or no-mutation-free behavior. Supervisor invocations use bounded
  request/response sizes and redact URLs, absolute paths, passwords, tokens,
  auth headers, and Basic/Bearer credentials from surfaced errors; the
  supervisor request schema is `trich-opencode-buffer-request/v1` with
  `ensure`/`resume`/`stop`/`status`/`logs`/`candidates` actions. `--opencode-runtime-kind
  auto|docker|podman`, `--opencode-image NAME` (default `trich-code`),
  `--opencode-mounts-extra FILE`, and `--opencode-container-timeout-ms N`
  (default 120000) configure helper args; runtime dir comes from
  `TRICH_OPENCODE_RUNTIME` or the repo `out/session` default.
  `--opencode-mounts-fixture FILE` supplies deterministic `code-mounts`
  candidates for tests without Docker or a real helper.
- **`code-mounts` read-only op** (`container_manager.go`): returns
  `{ok, work, candidates:[{path,label,ro,value}], defaults:[paths]}` plus
  additive `create_mode` (`container`|`static`|`unavailable`) and `container`
  boolean so hosts know whether a create will use the per-buffer container
  path. `value` and `ro` come from the service's in-process Go mount candidate
  resolver (matching `trich-mounts`; no Node helper spawn) and
  `trich-opencode` metadata
  (missing `value` defaults to 1); the default selection is candidates with
  `value != 0` excluding the workspace. The op is bounded, read-only, and
  performs no state mutation; logs stay bounded and do not include candidate
  paths or secrets.
- **`code-session create` container selection**: with explicit
  `container:true` (or with no adapter selector, no static adapter, and an
  available supervisor), the service creates a dynamic per-buffer adapter
  `buf-<id>` and calls supervisor `ensure` with `work`, `--selected <JSON
  paths>`, `--extra-json` when configured, and unique `buffer_id` /
  `workspace_id` / `context_id`. Explicit `container:true` is refused with
  `supervisor_unavailable` when no supervisor is available (no mutation).
  `mounts` omitted/null selects Trich defaults (above); explicit `mounts: []`
  selects none; an explicit subset (paths or `{path}` objects) must match the
  current server candidate list exactly and keeps server `ro` metadata (forged
  request `ro` values are ignored). Mount refs (`l:<label>` or
  `h:<sha256-prefix>`) are stored for restore/resume; resume resolves refs
  against fresh candidates and reports missing/ambiguous/foreign references as
  structured errors/attention rather than silently changing mounts. Fresh
  container adapters never auto-import shared sessions. Static-adapter creates
  also validate and accept the host's `work`
  hint (the shared static adapter has one workspace, so the view inherits the
  active cwd; `buffer_id`/`mounts` still require per-buffer container create).
  Container creates accept optional `model`/`provider`/`variant`:
  the pending view carries the requested selection, and after the container
  session is created the service applies it with `SwitchModel` (the live
  opencode `/api/model` snapshot may still be empty at container startup, so
  container creates do not pre-validate against `ListModels`; opencode
  resolves the selection once its catalog settles). Prompt/steer submitted
  while a container create is still pending are queued and flushed after the
  session is created; the pending placeholder immediately shows `status:"busy"`,
  `prompt.active:true`, `prompt.last` and a rendered pending user message
  (`pending-prompt`/`pending-prompt:meta` rows, Bred optimistic send) so the
  host Code under-bar shows the busy wave and the submitted prompt/message
  right away instead of idle `OK` and an empty transcript (code-prompt keeps
  delivery `queue` until the session exists); session events for the
  not-yet-registered id are suppressed so the create cannot spawn a duplicate
  Code view. D18 quit
  leaves containers stopped/cleaned by the supervisor lifecycle as covered by
  `per-buffer-container-check.mjs`.
- **Docs/tests**: `container_mount_test.go` and
  `per-buffer-container-check.mjs` cover default `../../bin` discovery,
  explicit/env precedence, symlink/invalid refusal, `value` 0/1 defaults,
  omitted-vs-empty-vs-subset mounts, forged-ro rejection, restore/resume refs,
  and secret/URL/path non-leak. Real Docker/provider end-to-end validation
  remains M5-T5 owner/host blocked; deterministic checks use a fake supervisor
  and mock opencode HTTP/SSE server.

### Docker container service backend (todo 135)

Additive host-window `docker` op for Bred's Docker Containers/Details commands
(host UI/views/commands are companion todo 136; contract note
`fixtures/docker/CONTRACT.md` and JSON samples
`fixtures/docker/contract-samples.jsonl`). `hello` advertises `"docker"` and
grants `docker_access` only for edit/command host-window connections (stdio or
socket with `RUNTIME/host-token` as `hello.host_token`); read-only/agent/
container clients are denied. Actions: `list` (default; exact Bred
`ps --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}'`),
`details` (`container`/`container_id` strict `[A-Za-z0-9][A-Za-z0-9_.-]*` ref,
`ps --no-trunc --filter id=<ref> --format` seven Bred detail fields), `cancel`
(`docker_id`/`request_id` or all own), and `stop` (validated ref then
structured deferred `capability_denied` with `policy:"deferred"`,
`reason:"owner_approval_required"`, no runtime process or mutation until the
owner/lead approves destructive stop). No shell and no user-supplied docker
args/filters/formats; reuses `--opencode-runtime-kind auto|docker|podman`
(default auto docker->podman fallback, explicit no fallback). Runtime child
env is a non-secret allowlist; stdout/stderr capped (256 KiB / 8 KiB, stderr
never returned/logged); rows <=256; fields sanitized/redacted
(`sanitizeContainerText`) and column-bounded; process-group kill on
timeout/cancel/shutdown; max 4 concurrent async requests; structured errors
`invalid_request`/`invalid_container`/`not_found`/`capability_denied`/
`runtime_unavailable`/`docker_unavailable`/`event_failed` with no `seq` bump,
no view/restore/state mutation, and no secret/env/raw-stderr leak. Covered by
`docker_test.go` (fake-runtime fixture tests) and `docker-check.mjs` (stage
61). `stop_failed` is reserved for a future approved stop path.

### Native Apt browser service backend (`apt`, additive)

Additive host-window `apt` op backing the native host Apt browser (Bred
`js/apt.mjs` behavior): `hello` advertises `"apt"` and returns
`apt_access:{granted,actions:["search","info","contents","install","remove"],
mutating_actions:["install","remove"],host_window_only:true}` only for
edit/command host-window connections (stdio, or socket with the instance host
token as `hello.host_token`); read-only/agent/container clients are denied
`capability_denied` with `no_mutation:true`. Actions run fixed argv-only
commands with no shell and a filtered non-secret env (`LC_ALL=C`, `LANG=C`,
`DEBIAN_FRONTEND=noninteractive`, etc; `PATH` preserved for helper lookup):
`search` -> `apt-cache search <term>`, `info` -> `apt-cache show <pkg>`,
`contents` -> `dpkg --listfiles <pkg>`, `install`/`remove` ->
`sudo -n apt-get install|remove --yes <pkg>`. Terms/packages are strictly
validated (non-empty printable term <=128 bytes no leading `-`;
`[A-Za-z0-9][A-Za-z0-9+._:-]{0,127}` package no `..`); missing/empty/invalid
inputs return structured `invalid_request` with reasons
`missing_search_term`/`empty_search_term`/`invalid_search_term`/
`missing_package`/`invalid_package`/`invalid_action` and no view/seq mutation.

Requests create/reuse editable transient `output` views with surfaces
`apt-search`/`apt-info`/`apt-contents`/`apt-install`/`apt-remove` and titles
`Apt Search Result: <term>` / `Apt Info: <pkg>` / `Apt Contents: <pkg>` /
`Apt Install: <pkg>` / `Apt Remove: <pkg>` (empty output at point line 0, no
echoed `$` line; same surface+subject idle view reuse; running duplicate
`event_failed`; max 4 concurrent output jobs; `open_in:"split"` places in a
new focused pane preserving the source pane). Output is capped at 64 KiB,
process-group killed on timeout/cancel/shutdown (`shell-interrupt` cancels),
ANSI/control-stripped and auth-token-redacted; `shell-run action:"rerun"`
rejects apt views. Successful requests bump `seq`/publish and return
`action/surface/view/view_id/apt`; canonical `.state`/`.frame` remain
unchanged. Restore keeps apt surface/title identity only and clears transient
output/command. Covered by `apt_test.go` (capability/role matrix, validation,
exact argv + env fixtures, reuse/split, timeout/cancel/concurrency,
sanitization, rerun rejection, restore and token/non-leak checks).

## Full non-interactive shell/compile output (PTY + ANSI spool)

Non-interactive shell/compile (`scib`-equivalent) output views are read-only
transient file-backed logs (`editable:false`) rendered from a 0600 temp spool
file indexed by line, so full output beyond the old 64 KiB transcript cap is
available through windowed reads/`view-range`/`view-point` with a 64 MiB
disk-budget guard (`output_limit`). `/bin/sh -c` runs on a private 80x24 PTY;
output passes through a basic incremental ANSI control renderer (CR/BS/TAB,
CSI cursor/erase/insert/delete; SGR plain), and edit-role `shell-stdin` writes
raw bytes (<=4096) to running command stdin. Host typing/Enter/Tab/Backspace/
arrows route to the PTY while focused/running with Emacs-style `C-q` quoted
insert (`C-q C-c`/`C-q C-d` send 0x03/0x04; plain `C-c`/`C-d` bindings stay).
Spool files are removed on close/rerun/shutdown and never persisted/logged;
interactive Shell and Apt retain their editable 64 KiB buffers. Coverage:
`shell-check.mjs`, `shell_test.go` (`TestShellFullOutputSpool`,
`TestShellRunPTYStdinAndControlBytes`), `host-wayland/tests/192-output-editable.sh`.

## Test runtime phase-2 results (todo 088 / 093)

Phase-2 runtime results (todo 088; full evidence, commands and load context in
`bench/LATENCY.md`, "Todo 088 phase-2 test-runtime evidence"):
all 54 stages PASS, fail=0, unrun=0 with complete numeric-order timing rows.
088 measurements: serial warm 76.4 s (cold 107.3 s) → jobs=3 46.1 s; review on
`31be3e45a`: jobs=3 59.7 s (slowest Go unit tests 16.2 s, service
responsiveness 11.5 s, Dir latency 7.8 s, agent-cli socket 5.4 s, large-file
5.0 s). Clean-tree re-verification on `391eee083`: serial 144.2 s (CPU 108% of
one core) → jobs=3 76.8 s (CPU 123%). Stages 1–3 remain serial prerequisites;
10/19 are global-scan barriers; 13/14/37/38/53 stay serial for deterministic
timing/soak assertions; the remaining 44 run in the bounded batch with private
temp dirs/sockets. Timing JSON remains `trich-logic-go-test/v1`; no wall-clock
gates added.

## Test harness, tiers, concurrency and coverage (todo 090)

`test.sh` defaults to bounded `--jobs 3` (range 1..8; `--jobs 1` preserves the
full serial order), supports `--fast` (27-stage documented worker subset),
`--only LIST` (stage numbers/ranges), `--list` (lock-free stage/tier manifest)
and `--json PATH`. Real runs still acquire the outer `with-heavy-lock`;
help/list/argument validation do not. Timing JSON keeps
`trich-logic-go-test/v1` and all 61 full-run rows, adding `mode`, `jobs`,
`selected_count`; full `--fast`/`--only` runs report `unrun` as selected-total
minus rows.

Stage 2 caches `.build/logic-go.test` (plus a content-keyed shared binary
cache fallback), runs root tests in up to `min(jobs+3, 8)` balanced shards
with bounded shard parallelism (`-test.parallel=2` when `jobs>1`, overrideable
via `TRICH_LOGIC_TEST_SHARD_PARALLEL`; timing-aware assignment after a
successful run with round-robin fallback), surfaces failure names/logs (plus
`./cmd/... ./internal/...` concurrently), and never runs one aggregate hidden
`go test`. Serial/parallel-aware test weights come from per-test timings
saved in `.build/logic-go.test.times.json`. 156 independent
tests are marked `t.Parallel()` where safe; `# serial:14` warm-check runs after
the pool so its 25 ms host-load bound is deterministic. Stage 3's C baseline
is shared via `TRICH_C_BIN`; large Dir fixtures use hardlinks and independent
soaks/large-file cases overlap without changing assertions.

M7-T4 query-replace is now an in-process Go suite (`query_replace_test.go`),
M7-T9 pane resize runs the in-process `pane_resize_acceptance_test.go` group,
the todo 055 duplicate-view matrix runs `duplicate_view_matrix_test.go`, and
the regular save audit runs the existing in-process Go
save/saveas/saveall/restore groups; all other stages retain their
process/socket/stdio/CLI/HTTP/C-parity/timing assertions. The complete
60-stage coverage matrix, conversion notes, parallel-load robustness notes and
measured timings live in [`TEST-COVERAGE.md`](TEST-COVERAGE.md). Measured in
this worktree under the heavy lock: full `--jobs 6` **19.7 s** (historical
54/54 serial-before measurement; from 162.8 s serial), fast **7.4 s** (26/26),
`--jobs 8` 20.7 s; rebased full gate 24.3 s; residual bottlenecks are stages
53/38/36/2/11. Further Node-check conversions remain for follow-up. Direct
runner default is now `--jobs 3` (todo 113); the explicit jobs-6 figures above
are retained as historical measurements, not the current default.

### Unified fast/full test gate (todo 091)

The test-harness contract above is consumed by
`bench/test-gate.mjs` (`--fast` runs `test.sh --fast --jobs 3`;
`--full` runs all 61 stages with `--jobs 3` concurrently with host-wayland
at `--host-jobs 4` and m5/check). `test.sh --list` feeds coverage parity (`bench/test-coverage.mjs` /
`bench/test-tiers.json` / `bench/TEST-TIERS.md`); all 61 stages remain mapped,
fast is a documented 27-stage subset, and no assertions were removed. Lock
policy/coverage counts/runbook are in `bench/TEST-TIERS.md` and
`bench/README.md`.
